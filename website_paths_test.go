package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Website paths the other tests do not reach: refusals (bad ids, unreadable
// bodies, someone else's things), the limits on the plug-in's endpoints, the
// optional services (the nuviobadges.com pack list, TMDB) on local stand-ins,
// and storage failures. Every server here is an httptest server on loopback.

// wpCheck makes a browser request (with the X-Badgarr header) and checks its
// status; an error answer must carry a message for the page to show.
func wpCheck(t *testing.T, h *harness, c *http.Client, what, method, path, body string, want int) map[string]any {
	t.Helper()
	st, out := h.do(c, method, path, body, true)
	if st != want {
		t.Errorf("%s: %s %s answered %d, want %d (%v)", what, method, path, st, want, out)
		return out
	}
	if msg, _ := out["error"].(string); want >= 400 && msg == "" {
		t.Errorf("%s: error answer %d without a message: %v", what, st, out)
	}
	return out
}

// wpRaw makes a request and answers the status, the headers and the body.
func wpRaw(t *testing.T, c *http.Client, method, rawURL, body string, header map[string]string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, rawURL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, data
}

// wpPost posts to a plug-in endpoint: no cookies, no browser header.
func wpPost(t *testing.T, rawURL, body string) (int, map[string]any) {
	t.Helper()
	st, _, data := wpRaw(t, http.DefaultClient, "POST", rawURL, body, map[string]string{"Content-Type": "application/json"})
	var out map[string]any
	json.Unmarshal(data, &out)
	return st, out
}

// wpExec changes the test database directly, for a state the API cannot
// reach within a test (an expired request, a failing table).
func wpExec(t *testing.T, h *harness, query string, args ...any) {
	t.Helper()
	if _, err := h.app.store.db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func wpCount(t *testing.T, h *harness, query string, args ...any) int {
	t.Helper()
	var n int
	if err := h.app.store.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func wpID(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

// wpUserID is the signed-in user's id, as /api/me shows it.
func wpUserID(t *testing.T, h *harness, c *http.Client) int64 {
	t.Helper()
	_, me := h.do(c, "GET", "/api/me", "", false)
	u, _ := me["user"].(map[string]any)
	if u == nil {
		t.Fatalf("not signed in: %v", me)
	}
	return wpID(u["id"])
}

// wpPNG is a w×h PNG in one colour.
func wpPNG(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}

// wpBrokenMailer stands for an SMTP relay that refuses every message.
type wpBrokenMailer struct{}

func (wpBrokenMailer) SendCode(context.Context, string, string) error {
	return errors.New("relay refused the message")
}

// ---------- the process: health check, web files, set-up

func TestHealthcheckCommand(t *testing.T) {
	h := newHarness(t)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(h.srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	// The default form ":port" is checked on loopback.
	t.Setenv("BADGARR_LISTEN", ":"+port)
	if got := healthcheck(); got != 0 {
		t.Fatalf("healthy server: exit %d", got)
	}
	sick := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "starting", http.StatusServiceUnavailable)
	}))
	defer sick.Close()
	t.Setenv("BADGARR_LISTEN", strings.TrimPrefix(sick.URL, "http://"))
	if got := healthcheck(); got != 1 {
		t.Fatalf("server answering 503: exit %d", got)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	t.Setenv("BADGARR_LISTEN", closed)
	if got := healthcheck(); got != 1 {
		t.Fatalf("nothing listening: exit %d", got)
	}
}

func TestWebAppFilesAndHeaders(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	st, hdr, body := wpRaw(t, c, "GET", h.srv.URL+"/healthz", "", nil)
	if st != 200 || string(body) != "ok" {
		t.Fatalf("healthz: %d %q", st, body)
	}
	if hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Referrer-Policy") != "no-referrer" ||
		!strings.Contains(hdr.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("security headers: %v", hdr)
	}

	static, err := fs.Sub(webFS, "web/dist")
	if err != nil {
		t.Fatal(err)
	}
	tags := assetTags(static)
	// The page is checked on every visit, so a new release never runs old
	// scripts; an unchanged page costs a 304.
	st, hdr, body = wpRaw(t, c, "GET", h.srv.URL+"/", "", nil)
	if st != 200 || hdr.Get("Cache-Control") != "no-cache" || tags["index.html"] == "" || hdr.Get("ETag") != tags["index.html"] || !bytes.Contains(body, []byte("<")) {
		t.Fatalf("index: %d cache %q etag %q (want %q)", st, hdr.Get("Cache-Control"), hdr.Get("ETag"), tags["index.html"])
	}
	if st, _, _ := wpRaw(t, c, "GET", h.srv.URL+"/", "", map[string]string{"If-None-Match": tags["index.html"]}); st != 304 {
		t.Fatalf("unchanged index: %d, want 304", st)
	}
	// Built files carry a content hash in their name: kept for a year.
	var asset string
	fs.WalkDir(static, "assets", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && asset == "" {
			asset = p
		}
		return nil
	})
	if asset != "" {
		st, hdr, _ := wpRaw(t, c, "GET", h.srv.URL+"/"+asset, "", nil)
		if st != 200 || hdr.Get("Cache-Control") != "public, max-age=31536000, immutable" || hdr.Get("ETag") != tags[asset] {
			t.Fatalf("asset %s: %d cache %q etag %q", asset, st, hdr.Get("Cache-Control"), hdr.Get("ETag"))
		}
	}
	if st, _, _ := wpRaw(t, c, "GET", h.srv.URL+"/no-such-file.txt", "", nil); st != 404 {
		t.Fatalf("missing file: %d", st)
	}
}

func TestNewAppChoosesMailer(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, ok := NewApp(&Config{}, store).mailer.(logMailer); !ok {
		t.Fatal("without SMTP the codes should go to the log")
	}
	cfg := &Config{SMTPHost: "mail.example.test", SMTPFrom: "badgarr@example.test", SMTPPort: 587}
	if m, ok := NewApp(cfg, store).mailer.(smtpMailer); !ok || m.cfg != cfg {
		t.Fatalf("with SMTP set: mailer %T", NewApp(cfg, store).mailer)
	}
	// The log mailer writes the code where the owner can read it.
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	if err := (logMailer{}).SendCode(context.Background(), "owner@x.test", "424242"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "424242") || !strings.Contains(buf.String(), "owner@x.test") {
		t.Fatalf("log: %q", buf.String())
	}
}

func TestOpenStoreFailures(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(filepath.Join(file, "data")); err == nil || !strings.Contains(err.Error(), "creating the data folder") {
		t.Fatalf("data folder under a file: %v", err)
	}
	bad := filepath.Join(dir, "bad")
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "badgarr.db"), bytes.Repeat([]byte("not a database "), 512), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(bad); err == nil || !strings.Contains(err.Error(), "preparing the database") {
		t.Fatalf("a file that is not a database: %v", err)
	}
}

func TestClientIPWithoutForwardedAddress(t *testing.T) {
	a := &App{cfg: &Config{TrustProxy: true}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.5:4000"
	// A trusted proxy that names no caller: the proxy is counted.
	if got := a.clientIP(r); got != "10.0.0.5" {
		t.Fatalf("no forwarding headers: %q", got)
	}
	r.Header.Set("CF-Connecting-IP", "not an address")
	if got := a.clientIP(r); got != "10.0.0.5" {
		t.Fatalf("unreadable CF-Connecting-IP: %q", got)
	}
	// An unreadable peer is never a trusted proxy.
	r.RemoteAddr = "garbage"
	if a.trustedProxy("garbage") || a.clientIP(r) != "garbage" {
		t.Fatalf("unreadable peer: trusted %v, ip %q", a.trustedProxy("garbage"), a.clientIP(r))
	}
}

// ---------- sign-in

func TestEmailSignInRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	for _, tc := range []struct{ what, path, body string }{
		{"unreadable start", "/auth/email/start", `{`},
		{"no address", "/auth/email/start", `{"email":""}`},
		{"not an address or username", "/auth/email/start", `{"email":"owner x.test"}`},
		{"two at signs", "/auth/email/start", `{"email":"a@b@x.test"}`},
		{"unreadable verify", "/auth/email/verify", `[`},
		{"short code", "/auth/email/verify", `{"email":"owner@x.test","code":"123"}`},
		{"not an address on verify", "/auth/email/verify", `{"email":"no body","code":"123456"}`},
	} {
		wpCheck(t, h, c, tc.what, "POST", tc.path, tc.body, 400)
	}
	if n := wpCount(t, h, "SELECT COUNT(*) FROM email_codes"); n != 0 || h.mail.code("owner@x.test") != "" {
		t.Fatalf("refused requests recorded %d codes", n)
	}
	// Too many tries from one address, for codes and for guesses alike.
	h.app.ipLimit = newRateLimiter(1, time.Hour)
	wpCheck(t, h, c, "first start", "POST", "/auth/email/start", `{"email":"owner@x.test"}`, 200)
	wpCheck(t, h, c, "second start", "POST", "/auth/email/start", `{"email":"owner@x.test"}`, 429)
	wpCheck(t, h, c, "guess", "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"000000"}`, 429)
}

func TestSignInCodeEmailFails(t *testing.T) {
	h := newHarness(t)
	h.app.mailer = wpBrokenMailer{}
	c := newClient()
	out := wpCheck(t, h, c, "relay refuses", "POST", "/auth/email/start", `{"email":"owner@x.test"}`, 502)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "SMTP") {
		t.Fatalf("message: %q", msg)
	}
	if _, me := h.do(c, "GET", "/api/me", "", false); me["user"] != nil {
		t.Fatalf("signed in without a code: %v", me)
	}
}

func TestSignUpsCloseBeforeTheCodeIsUsed(t *testing.T) {
	h := newHarness(t)
	stranger, owner := newClient(), newClient()
	// The first address may set the server up, so it gets a real code...
	wpCheck(t, h, stranger, "first address", "POST", "/auth/email/start", `{"email":"stranger@x.test"}`, 200)
	code := h.mail.code("stranger@x.test")
	if code == "" {
		t.Fatal("no code for the first address")
	}
	// ...but someone else finishes first, and sign-ups are closed.
	if st := h.signIn(owner, "owner@x.test"); st != 200 {
		t.Fatalf("owner: %d", st)
	}
	out := wpCheck(t, h, stranger, "late first address", "POST", "/auth/email/verify", `{"email":"stranger@x.test","code":"`+code+`"}`, 403)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "not taking new accounts") {
		t.Fatalf("message: %q", msg)
	}
	if _, me := h.do(stranger, "GET", "/api/me", "", false); me["user"] != nil {
		t.Fatalf("stranger signed in: %v", me)
	}
	if n := wpCount(t, h, "SELECT COUNT(*) FROM users"); n != 1 {
		t.Fatalf("%d accounts", n)
	}
}

func TestSignInNeedsAVerifiedEmail(t *testing.T) {
	h := newHarness(t)
	for _, email := range []string{"", "  ", "no-at-sign"} {
		if u, err := h.app.signIn(context.Background(), "github", "", email, "Name", ""); err == nil {
			t.Errorf("email %q signed in as %+v", email, u)
		}
	}
	if n := wpCount(t, h, "SELECT COUNT(*) FROM users"); n != 0 {
		t.Fatalf("%d accounts made", n)
	}
}

func TestSignInStorageFailures(t *testing.T) {
	h := newHarness(t)
	h.signIn(newClient(), "owner@x.test") // sign-ups are closed from here on
	failOn := func(name, event, table string) func() {
		wpExec(t, h, fmt.Sprintf(`CREATE TRIGGER %s BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'disk is full'); END`, name, event, table))
		return func() { wpExec(t, h, "DROP TRIGGER "+name) }
	}
	c := newClient()
	// A code that cannot be recorded is not sent, for an allowed address and
	// for an unknown one alike.
	undo := failOn("no_codes", "INSERT", "email_codes")
	wpCheck(t, h, c, "allowed address", "POST", "/auth/email/start", `{"email":"friend@x.test"}`, 500)
	wpCheck(t, h, c, "unknown address", "POST", "/auth/email/start", `{"email":"stranger@x.test"}`, 500)
	undo()
	if h.mail.code("friend@x.test") != "" {
		t.Fatal("a code was sent that was never recorded")
	}
	wpCheck(t, h, c, "start", "POST", "/auth/email/start", `{"email":"friend@x.test"}`, 200)
	verify := `{"email":"friend@x.test","code":"` + h.mail.code("friend@x.test") + `"}`
	// A code that cannot be used up signs nobody in.
	undo = failOn("keep_codes", "DELETE", "email_codes")
	wpCheck(t, h, c, "code not used up", "POST", "/auth/email/verify", verify, 500)
	undo()
	// A session that cannot be stored: no cookie either.
	undo = failOn("no_sessions", "INSERT", "sessions")
	st, hdr, _ := wpRaw(t, c, "POST", h.srv.URL+"/auth/email/verify", verify, map[string]string{"X-Badgarr": "1", "Content-Type": "application/json"})
	undo()
	if st != 500 || hdr.Get("Set-Cookie") != "" {
		t.Fatalf("session not stored: %d, cookie %q", st, hdr.Get("Set-Cookie"))
	}
	if _, me := h.do(c, "GET", "/api/me", "", false); me["user"] != nil {
		t.Fatalf("signed in without a session: %v", me)
	}
}

// ---------- packs and favorites

func TestPackCatalogEndpoint(t *testing.T) {
	h := newHarness(t)
	listed := h.pack.URL + "/listed.json"
	var hits atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/data/packs.js" {
			io.WriteString(w, `<html><script src="data/packs.js?v=7"></script></html>`)
			return
		}
		hits.Add(1)
		fmt.Fprintf(w, `window.NUVIO_PACKS = {"generatedAt":"today","packs":[{"id":"t","name":"Test pack","url":%q,"badges":4,"groups":2}],"collections":[{"id":"c","name":"All"}]};`, listed)
	}))
	t.Cleanup(site.Close)
	h.app.catalog.site = site.URL + "/"

	anon := newClient()
	cat := wpCheck(t, h, anon, "pack list", "GET", "/api/packs", "", 200)
	packs, _ := cat["packs"].([]any)
	if len(packs) != 1 || packs[0].(map[string]any)["url"] != listed || hits.Load() != 1 {
		t.Fatalf("catalog: %v (%d loads)", cat, hits.Load())
	}
	// A listed pack opens and runs without an account; others need one.
	pack := wpCheck(t, h, anon, "listed pack", "GET", "/api/pack?url="+url.QueryEscape(listed), "", 200)
	if f, _ := pack["filters"].([]any); len(f) != 4 {
		t.Fatalf("listed pack: %v", pack)
	}
	out := wpCheck(t, h, anon, "test a listed pack", "POST", "/api/test", `{"url":"`+listed+`","names":["Movie.2160p.DV"]}`, 200)
	if got, _ := json.Marshal(out["matches"]); string(got) != `[[0,2]]` {
		t.Fatalf("matches: %s", got)
	}
	wpCheck(t, h, anon, "unlisted pack", "GET", "/api/pack?url="+url.QueryEscape(h.pack.URL+"/other.json"), "", 401)
	wpCheck(t, h, anon, "not a web address", "GET", "/api/pack?url="+url.QueryEscape("ftp://x/p.json"), "", 401)
	wpCheck(t, h, anon, "test an unlisted pack", "POST", "/api/test", `{"url":"`+h.pack.URL+`/other.json","names":["x"]}`, 401)

	// Only an admin makes the list load again.
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test") // the first account is the admin
	h.signIn(friend, "friend@x.test")
	wpCheck(t, h, anon, "anonymous refresh", "GET", "/api/packs?refresh=1", "", 200)
	wpCheck(t, h, friend, "member refresh", "GET", "/api/packs?refresh=1", "", 200)
	if hits.Load() != 1 {
		t.Fatalf("a non-admin reloaded the list: %d loads", hits.Load())
	}
	wpCheck(t, h, owner, "admin refresh", "GET", "/api/packs?refresh=1", "", 200)
	if hits.Load() != 2 {
		t.Fatalf("admin refresh: %d loads", hits.Load())
	}
}

func TestPackCatalogUnavailable(t *testing.T) {
	h := newHarness(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	h.app.catalog.site = down.URL + "/"
	anon := newClient()
	out := wpCheck(t, h, anon, "catalog down", "GET", "/api/packs", "", 502)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "nuviobadges.com") {
		t.Fatalf("message: %q", msg)
	}
	// With no list to check against, only signed-in people open packs.
	wpCheck(t, h, anon, "pack without a list", "GET", "/api/pack?url="+url.QueryEscape(h.pack.URL+"/p.json"), "", 401)
}

func TestPackDownloadFailures(t *testing.T) {
	h := newHarness(t)
	gone := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gone.Close)
	c := newClient()
	h.signIn(c, "owner@x.test")
	missing := gone.URL + "/pack.json"
	wpCheck(t, h, c, "missing pack", "GET", "/api/pack?url="+url.QueryEscape(missing), "", 502)
	wpCheck(t, h, c, "test a missing pack", "POST", "/api/test", `{"url":"`+missing+`","names":["A.2160p"]}`, 502)
	wpCheck(t, h, c, "map a missing pack", "POST", "/api/mapping", `{"url":"`+missing+`"}`, 502)
	wpCheck(t, h, c, "unreadable mapping", "POST", "/api/mapping", `{"url":`, 400)
	wpCheck(t, h, c, "unreadable test", "POST", "/api/test", `{"url":`, 400)
	wpCheck(t, h, c, "no names", "POST", "/api/test", `{"url":"`+h.pack.URL+`","names":[]}`, 400)
	wpCheck(t, h, c, "nine names", "POST", "/api/test", `{"url":"`+h.pack.URL+`","names":["a","b","c","d","e","f","g","h","i"]}`, 400)
	// Only the first 400 characters of a name are matched.
	long := strings.Repeat("x", 396) + ".2160p"
	out := wpCheck(t, h, c, "long name", "POST", "/api/test", `{"url":"`+h.pack.URL+`","names":["Movie.2160p","`+long+`"]}`, 200)
	m, _ := out["matches"].([]any)
	if len(m) != 2 {
		t.Fatalf("matches: %v", out)
	}
	first, _ := m[0].([]any)
	second, _ := m[1].([]any)
	if len(first) != 1 || len(second) != 0 {
		t.Fatalf("matches: %v; the 4K tag past 400 characters should not count", m)
	}
}

func TestFavoriteRefusalsAndLimit(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	uid := wpUserID(t, h, c)
	for _, tc := range []struct{ what, body string }{
		{"unreadable", `{`},
		{"blank pack", `{"pack":"   ","on":true}`},
		{"pack address too long", `{"pack":"https://x/` + strings.Repeat("a", 2048) + `","on":true}`},
	} {
		wpCheck(t, h, c, tc.what, "POST", "/api/favorites", tc.body, 400)
	}
	wpExec(t, h, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
		INSERT INTO favorites (user_id, pack, created_at) SELECT ?, 'https://example.com/' || i || '.json', i FROM n`, uid)
	out := wpCheck(t, h, c, "favorite 1001", "POST", "/api/favorites", `{"pack":"https://example.com/new.json","on":true}`, 400)
	if msg, _ := out["error"].(string); !strings.Contains(msg, "1000") {
		t.Fatalf("message: %q", msg)
	}
	// Taking one off still works, and makes room.
	out = wpCheck(t, h, c, "unstar", "POST", "/api/favorites", `{"pack":"https://example.com/1.json","on":false}`, 200)
	if list, _ := out["favorites"].([]any); len(list) != 999 {
		t.Fatalf("after unstar: %d favorites", len(list))
	}
	out = wpCheck(t, h, c, "star again", "POST", "/api/favorites", `{"pack":"https://example.com/new.json","on":true}`, 200)
	if list, _ := out["favorites"].([]any); len(list) != 1000 || list[999] != "https://example.com/new.json" {
		t.Fatalf("after starring: %d favorites", len(list))
	}
}

// ---------- targets, images and profiles

func TestTargetsForAnyone(t *testing.T) {
	h := newHarness(t)
	out := wpCheck(t, h, newClient(), "targets", "GET", "/api/targets", "", 200)
	targets, _ := out["targets"].([]any)
	if len(targets) != len(Targets) {
		t.Fatalf("%d targets, want %d", len(targets), len(Targets))
	}
	first, _ := targets[0].(map[string]any)
	if first["badge"] != Targets[0].Badge || first["key"] != Targets[0].Key {
		t.Fatalf("first target: %v", first)
	}
	for _, k := range []string{"badges", "order", "ratings", "positions", "defaultPositions", "sizes", "minStyleSize", "presetMetrics", "cornerLimit", "railLimit", "lookChoices"} {
		if out[k] == nil {
			t.Errorf("no %s in %v", k, out)
		}
	}
	if out["minLevel"] != badgekit.MinLevel || out["maxLevel"] != badgekit.MaxLevel {
		t.Fatalf("levels: %v %v", out["minLevel"], out["maxLevel"])
	}
}

func TestBadgeImageProxy(t *testing.T) {
	h := newHarness(t)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/badge.svg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, svg)
	}))
	t.Cleanup(src.Close)
	path := "/api/image?url=" + url.QueryEscape(src.URL+"/badge.svg")
	wpCheck(t, h, newClient(), "signed out", "GET", path, "", 401)
	c := newClient()
	h.signIn(c, "owner@x.test")
	// Served as bytes to draw, never as a page of this site.
	st, hdr, body := wpRaw(t, c, "GET", h.srv.URL+path, "", nil)
	if st != 200 || string(body) != svg || hdr.Get("Content-Type") != "application/octet-stream" ||
		hdr.Get("Content-Security-Policy") != "sandbox; default-src 'none'" || hdr.Get("Content-Disposition") != "attachment" ||
		hdr.Get("Cache-Control") != "private, max-age=3600" {
		t.Fatalf("image: %d %q %v", st, body, hdr)
	}
	wpCheck(t, h, c, "missing image", "GET", "/api/image?url="+url.QueryEscape(src.URL+"/nope.png"), "", 502)
	wpCheck(t, h, c, "not a web address", "GET", "/api/image?url="+url.QueryEscape("javascript:alert(1)"), "", 502)
}

func TestProfileListAndOwnership(t *testing.T) {
	h := newHarness(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")
	p1 := wpCheck(t, h, owner, "profile with two badges", "POST", "/api/profiles", `{"name":"Two badges","packUrl":"https://example.com/p.json","packName":"P",
	 "data":{"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"},
	  {"target":"hdr|DV","name":"DV","imageURL":"https://example.com/dv.png"}]}}`, 200)
	p2 := wpCheck(t, h, owner, "empty profile", "POST", "/api/profiles", `{"name":"Empty","data":{"assignments":[]}}`, 200)
	pid1, pid2 := wpID(p1["id"]), wpID(p2["id"])
	serverLink(t, h, owner, fmt.Sprintf(`{"name":"Den","profileId":%d}`, pid1))
	serverLink(t, h, owner, fmt.Sprintf(`{"name":"Loft","profileId":%d}`, pid1))

	// The list is a summary: badge and server counts, no profile data.
	out := wpCheck(t, h, owner, "list", "GET", "/api/profiles", "", 200)
	byID := map[int64]map[string]any{}
	list, _ := out["profiles"].([]any)
	for _, p := range list {
		m := p.(map[string]any)
		byID[wpID(m["id"])] = m
	}
	if len(list) != 2 || byID[pid1]["badges"] != 2.0 || byID[pid1]["servers"] != 2.0 || byID[pid1]["packUrl"] != "https://example.com/p.json" ||
		byID[pid2]["badges"] != 0.0 || byID[pid2]["servers"] != 0.0 || byID[pid1]["data"] != nil {
		t.Fatalf("profiles: %v", out)
	}
	// Someone else's list is empty: [] rather than null.
	out = wpCheck(t, h, other, "other's list", "GET", "/api/profiles", "", 200)
	if l, ok := out["profiles"].([]any); !ok || len(l) != 0 {
		t.Fatalf("other's profiles: %v", out)
	}
	// The owner reads a profile in full.
	got := wpCheck(t, h, owner, "read", "GET", fmt.Sprintf("/api/profiles/%d", pid1), "", 200)
	if got["name"] != "Two badges" || len(got["data"].(map[string]any)["assignments"].([]any)) != 2 {
		t.Fatalf("profile: %v", got)
	}
	// Someone else's profile cannot be read, changed or deleted.
	wpCheck(t, h, other, "other reads", "GET", fmt.Sprintf("/api/profiles/%d", pid1), "", 404)
	wpCheck(t, h, other, "other changes", "PUT", fmt.Sprintf("/api/profiles/%d", pid1), `{"name":"Mine now","data":{}}`, 404)
	wpCheck(t, h, other, "other deletes", "DELETE", fmt.Sprintf("/api/profiles/%d", pid1), "", 404)
	if got := wpCheck(t, h, owner, "read again", "GET", fmt.Sprintf("/api/profiles/%d", pid1), "", 200); got["name"] != "Two badges" {
		t.Fatalf("profile changed by someone else: %v", got)
	}
	// Ids that are not ids.
	for _, id := range []string{"abc", "0", "-3", "99999999999999999999999"} {
		p := "/api/profiles/" + id
		wpCheck(t, h, owner, "read "+id, "GET", p, "", 400)
		wpCheck(t, h, owner, "change "+id, "PUT", p, `{"name":"X","data":{}}`, 400)
		wpCheck(t, h, owner, "delete "+id, "DELETE", p, "", 400)
		wpCheck(t, h, owner, "apply "+id, "POST", p+"/apply", `{"serverIds":[1]}`, 400)
	}
	wpCheck(t, h, owner, "read missing", "GET", "/api/profiles/999999", "", 404)
	wpCheck(t, h, owner, "delete missing", "DELETE", "/api/profiles/999999", "", 404)
	wpCheck(t, h, owner, "unreadable change", "PUT", fmt.Sprintf("/api/profiles/%d", pid2), `{`, 400)
	wpCheck(t, h, owner, "unreadable new profile", "POST", "/api/profiles", `not json`, 400)
	// Deleting deletes.
	if out := wpCheck(t, h, owner, "delete", "DELETE", fmt.Sprintf("/api/profiles/%d", pid2), "", 200); out["message"] != "Deleted." {
		t.Fatalf("delete: %v", out)
	}
	wpCheck(t, h, owner, "read deleted", "GET", fmt.Sprintf("/api/profiles/%d", pid2), "", 404)
}

func TestProfileValidation(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	one := func(extra string) string {
		return `{"name":"P","data":{"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"` + extra + `}]}}`
	}
	many := make([]string, len(Targets)+1)
	for i := range many {
		many[i] = `{}`
	}
	ratings := make([]string, len(badgekit.RatingBadges)+1)
	for i := range ratings {
		ratings[i] = `{"id":"rating_imdb"}`
	}
	for _, tc := range []struct {
		what, body string
		want       int
	}{
		{"blank name", `{"name":"   ","data":{}}`, 422},
		{"name over 80 characters", `{"name":"` + strings.Repeat("é", 81) + `","data":{}}`, 422},
		{"pack address too long", `{"name":"P","packUrl":"https://example.com/` + strings.Repeat("a", 2048) + `","data":{}}`, 422},
		{"pack name too long", `{"name":"P","packName":"` + strings.Repeat("n", 201) + `","data":{}}`, 422},
		{"more images than Silo values", `{"name":"P","data":{"assignments":[` + strings.Join(many, ",") + `]}}`, 422},
		{"two images for one value", `{"name":"P","data":{"assignments":[{"target":"resolution|2160p","name":"A","imageURL":"https://example.com/a.png"},{"target":"resolution|2160p","name":"B","imageURL":"https://example.com/b.png"}]}}`, 422},
		{"image address not on the web", `{"name":"P","data":{"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"ftp://example.com/4k.png"}]}}`, 422},
		{"image address too long", `{"name":"P","data":{"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/` + strings.Repeat("a", 2048) + `"}]}}`, 422},
		{"unknown plate style", one(`,"plate":{"style":"` + strings.Repeat("s", 41) + `"}`), 422},
		{"unknown plate border colour", one(`,"plate":{"border":"#GGGGGG"}`), 422},
		{"too many rating badges", `{"name":"P","data":{"ratings":[` + strings.Join(ratings, ",") + `]}}`, 422},
		{"unreadable", `{"name":`, 400},
	} {
		wpCheck(t, h, c, tc.what, "POST", "/api/profiles", tc.body, tc.want)
	}
	if n := wpCount(t, h, "SELECT COUNT(*) FROM profiles"); n != 0 {
		t.Fatalf("%d refused profiles saved", n)
	}
	// A long badge name is cut to 120 characters, not refused.
	out := wpCheck(t, h, c, "long badge name", "POST", "/api/profiles",
		`{"name":"P","data":{"assignments":[{"target":"resolution|2160p","name":"`+strings.Repeat("ü", 130)+`","imageURL":"https://example.com/4k.png"}]}}`, 200)
	as, _ := out["data"].(map[string]any)["assignments"].([]any)
	if len(as) != 1 || utf8.RuneCountInString(as[0].(map[string]any)["name"].(string)) != 120 {
		t.Fatalf("assignments: %v", as)
	}
}

func TestProfileWithoutImagesSyncsAnEmptyList(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	p := wpCheck(t, h, c, "ratings-only profile", "POST", "/api/profiles", `{"name":"Ratings only","data":{"manageRatings":true,"ratings":[{"id":"rating_imdb","enabled":true}]}}`, 200)
	_, link := serverLink(t, h, c, fmt.Sprintf(`{"name":"Den","profileId":%d}`, wpID(p["id"])))
	st, _, payload := syncGet(t, link, "")
	apply, _ := payload["apply"].(map[string]any)
	if st != 200 || apply == nil {
		t.Fatalf("sync: %d %v", st, payload)
	}
	// The plug-in gets an empty list of images, never null.
	if as, ok := apply["assignments"].([]any); !ok || len(as) != 0 {
		t.Fatalf("assignments: %#v", apply["assignments"])
	}
	if r, _ := apply["ratings"].([]any); len(r) != 1 {
		t.Fatalf("ratings: %v", apply["ratings"])
	}
}

func TestCorruptProfileData(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	p := wpCheck(t, h, c, "profile", "POST", "/api/profiles", `{"name":"P","data":{"assignments":[]}}`, 200)
	pid := wpID(p["id"])
	_, link := serverLink(t, h, c, fmt.Sprintf(`{"name":"Den","profileId":%d}`, pid))
	wpExec(t, h, `UPDATE profiles SET data = '{not json' WHERE id = ?`, pid)
	wpCheck(t, h, c, "read unreadable profile", "GET", fmt.Sprintf("/api/profiles/%d", pid), "", 500)
	// The list still shows it, so it can be deleted.
	out := wpCheck(t, h, c, "list", "GET", "/api/profiles", "", 200)
	if l, _ := out["profiles"].([]any); len(l) != 1 || l[0].(map[string]any)["badges"] != 0.0 {
		t.Fatalf("list: %v", out)
	}
	// The plug-in hears of a failure rather than getting an empty setup.
	if st, _, p := syncGet(t, link, ""); st != 500 {
		t.Fatalf("sync of an unreadable profile: %d %v", st, p)
	}
	wpCheck(t, h, c, "delete", "DELETE", fmt.Sprintf("/api/profiles/%d", pid), "", 200)
	if st, _, p := syncGet(t, link, ""); st != 200 || p["profile"] != nil {
		t.Fatalf("sync after delete: %d %v", st, p)
	}
}

// ---------- servers and the sync link

func TestServerRefusalsAndIsolation(t *testing.T) {
	h := newHarness(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")
	mine, _ := serverLink(t, h, owner, `{"name":"Den"}`)
	theirs, theirLink := serverLink(t, h, other, `{"name":"Theirs"}`)
	tp := wpCheck(t, h, other, "their profile", "POST", "/api/profiles", `{"name":"Their profile","data":{}}`, 200)
	mineP, theirsP := fmt.Sprintf("/api/servers/%d", mine), fmt.Sprintf("/api/servers/%d", theirs)
	long := strings.Repeat("é", 61)
	for _, tc := range []struct {
		what, method, path, body string
		want                     int
	}{
		{"rename: id not a number", "PUT", "/api/servers/abc", `{"name":"X"}`, 400},
		{"rename: id zero", "PUT", "/api/servers/0", `{"name":"X"}`, 400},
		{"rename: unreadable", "PUT", mineP, `{`, 400},
		{"rename: blank name", "PUT", mineP, `{"name":"  "}`, 422},
		{"rename: name over 60 characters", "PUT", mineP, `{"name":"` + long + `"}`, 422},
		{"rename: someone else's profile", "PUT", mineP, fmt.Sprintf(`{"name":"Den","profileId":%d}`, wpID(tp["id"])), 422},
		{"rename: someone else's server", "PUT", theirsP, `{"name":"Hijacked"}`, 404},
		{"rename: no such server", "PUT", "/api/servers/999999", `{"name":"X"}`, 404},
		{"new link: bad id", "POST", "/api/servers/abc/link", "", 400},
		{"new link: someone else's server", "POST", theirsP + "/link", "", 404},
		{"remove: bad id", "DELETE", "/api/servers/-1", "", 400},
		{"remove: someone else's server", "DELETE", theirsP, "", 404},
		{"create: unreadable", "POST", "/api/servers", `{"name":`, 400},
		{"create: name over 60 characters", "POST", "/api/servers", `{"name":"` + long + `"}`, 422},
	} {
		wpCheck(t, h, owner, tc.what, tc.method, tc.path, tc.body, tc.want)
	}
	// Their server is untouched and its link still works.
	if st, _, p := syncGet(t, theirLink, ""); st != 200 || p["server"] != "Theirs" {
		t.Fatalf("their server: %d %v", st, p)
	}
	_, list := h.do(other, "GET", "/api/servers", "", false)
	if l, _ := list["servers"].([]any); len(l) != 1 || l[0].(map[string]any)["name"] != "Theirs" {
		t.Fatalf("their servers: %v", list)
	}
	// The name limit counts characters, not bytes.
	out := wpCheck(t, h, owner, "rename to 60 characters", "PUT", mineP, `{"name":"`+strings.Repeat("é", 60)+`","locked":true}`, 200)
	if v, _ := out["server"].(map[string]any); v["name"] != strings.Repeat("é", 60) || v["locked"] != true {
		t.Fatalf("renamed: %v", out)
	}
	wpCheck(t, h, owner, "remove", "DELETE", mineP, "", 200)
	wpCheck(t, h, owner, "remove again", "DELETE", mineP, "", 404)
	wpCheck(t, h, owner, "new link for a removed server", "POST", mineP+"/link", "", 404)
	wpCheck(t, h, owner, "rename a removed server", "PUT", mineP, `{"name":"Den"}`, 404)
}

func TestApplyProfileRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	p := wpCheck(t, h, c, "profile", "POST", "/api/profiles", `{"name":"P","data":{}}`, 200)
	pid := wpID(p["id"])
	sid, _ := serverLink(t, h, c, `{"name":"Den"}`)
	ids := strings.TrimSuffix(strings.Repeat(fmt.Sprint(sid)+",", maxServers+1), ",")
	apply := fmt.Sprintf("/api/profiles/%d/apply", pid)
	wpCheck(t, h, c, "unreadable", "POST", apply, `{`, 400)
	wpCheck(t, h, c, "too many servers", "POST", apply, `{"serverIds":[`+ids+`]}`, 422)
	wpCheck(t, h, c, "no such profile", "POST", "/api/profiles/999999/apply", fmt.Sprintf(`{"serverIds":[%d]}`, sid), 404)
	if v, err := h.app.store.Server(context.Background(), wpUserID(t, h, c), sid); err != nil || v.ProfileID != nil {
		t.Fatalf("server changed by refused applies: %+v %v", v, err)
	}
}

func TestSyncLinkRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, link := serverLink(t, h, c, `{"name":"Den"}`)
	if st, _, _ := syncGet(t, h.srv.URL+"/sync/not-a-link", ""); st != 404 {
		t.Fatalf("link without the prefix: %d", st)
	}
	if st, _, _ := syncGet(t, h.srv.URL+"/sync/bgr_"+strings.Repeat("a", 120), ""); st != 404 {
		t.Fatalf("overlong link: %d", st)
	}
	for _, tc := range []struct {
		what, url, body string
		want            int
	}{
		{"wrong link", h.srv.URL + "/sync/bgr_wrong/report", `{"ok":true}`, 404},
		{"unreadable", link + "/report", `{`, 400},
		{"revision too long", link + "/report", `{"ok":true,"revision":"` + strings.Repeat("r", 65) + `"}`, 400},
		{"plug-in version too long", link + "/report", `{"ok":true,"plugin":"` + strings.Repeat("9", 41) + `"}`, 400},
	} {
		if st, out := wpPost(t, tc.url, tc.body); st != tc.want || out["error"] == nil {
			t.Errorf("%s: %d %v, want %d", tc.what, st, out, tc.want)
		}
	}
	_, out := h.do(c, "GET", "/api/servers", "", false)
	if v := out["servers"].([]any)[0].(map[string]any); v["report"] != nil || v["lastSeen"] != nil {
		t.Fatalf("a refused report was kept: %v", v)
	}
	// A long message is cut, not refused.
	if st, out := wpPost(t, link+"/report", `{"ok":false,"message":"`+strings.Repeat("ä", 2100)+`"}`); st != 200 || out["message"] != "Thanks." {
		t.Fatalf("long message: %d %v", st, out)
	}
	_, out = h.do(c, "GET", "/api/servers", "", false)
	rep, _ := out["servers"].([]any)[0].(map[string]any)["report"].(map[string]any)
	if msg, _ := rep["message"].(string); utf8.RuneCountInString(msg) != 2000 || rep["ok"] != false {
		t.Fatalf("report: %d characters, %v", utf8.RuneCountInString(msg), rep["ok"])
	}
}

func TestSyncLinkRateLimit(t *testing.T) {
	h := newHarness(t)
	h.app.syncLimit = newRateLimiter(2, time.Hour)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, link := serverLink(t, h, c, `{"name":"Den"}`)
	if st, _, _ := syncGet(t, link, ""); st != 200 {
		t.Fatalf("first sync: %d", st)
	}
	// Wrong links count too, so links cannot be guessed at speed.
	if st, _, _ := syncGet(t, h.srv.URL+"/sync/bgr_guess", ""); st != 404 {
		t.Fatalf("guess: %d", st)
	}
	if st, _, out := syncGet(t, link, ""); st != 429 || out["error"] == nil {
		t.Fatalf("over the limit: %d %v", st, out)
	}
	if st, _ := wpPost(t, link+"/report", `{"ok":true}`); st != 429 {
		t.Fatalf("report over the limit: %d", st)
	}
}

// ---------- pairing

func TestPairingRequestRefusals(t *testing.T) {
	h := newHarness(t)
	plugin, owner, other := newClient(), newClient(), newClient()
	wpCheck(t, h, plugin, "oversized start", "POST", "/pair/start", `{"name":"`+strings.Repeat("x", 5000)+`"}`, 400)
	wpCheck(t, h, plugin, "unreadable start", "POST", "/pair/start", `not json`, 400)
	// Names are tidied; a Silo address that is not a web address is dropped.
	start := wpCheck(t, h, plugin, "start", "POST", "/pair/start",
		`{"name":"  Den\u0007\u001b `+strings.Repeat("é", 70)+`","plugin":"0.9.9","silo":"javascript:alert(1)"}`, 201)
	device, _ := start["deviceCode"].(string)
	code, _ := start["userCode"].(string)
	digits := strings.ReplaceAll(code, "-", "")
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")
	req := wpCheck(t, h, owner, "look up", "GET", "/api/pair?code="+url.QueryEscape(code), "", 200)
	name, _ := req["name"].(string)
	if !strings.HasPrefix(name, "Den") || strings.ContainsAny(name, "\x07\x1b") || utf8.RuneCountInString(name) != 60 || req["silo"] != "" || req["plugin"] != "0.9.9" {
		t.Fatalf("request: %v", req)
	}
	for _, body := range []string{`{`, `{"deviceCode":"nope"}`, `{"deviceCode":"bgp_` + strings.Repeat("a", 120) + `"}`} {
		wpCheck(t, h, plugin, "poll "+body[:min(len(body), 20)], "POST", "/pair/poll", body, 400)
	}
	unknown := "11112222"
	if digits == unknown {
		unknown = "22221111"
	}
	wpCheck(t, h, owner, "approve unreadable", "POST", "/api/pair/approve", `{`, 400)
	wpCheck(t, h, owner, "approve short code", "POST", "/api/pair/approve", `{"code":"12"}`, 422)
	wpCheck(t, h, owner, "approve unknown code", "POST", "/api/pair/approve", `{"code":"`+unknown+`"}`, 404)
	wpCheck(t, h, owner, "deny unreadable", "POST", "/api/pair/deny", `{`, 400)
	wpCheck(t, h, owner, "deny short code", "POST", "/api/pair/deny", `{"code":"1"}`, 422)
	wpCheck(t, h, owner, "deny unknown code", "POST", "/api/pair/deny", `{"code":"`+unknown+`"}`, 404)
	wpCheck(t, h, owner, "look up unknown code", "GET", "/api/pair?code="+unknown, "", 404)

	// Approving for someone else's server changes nothing.
	theirs, theirLink := serverLink(t, h, other, `{"name":"Theirs"}`)
	wpCheck(t, h, owner, "approve for their server", "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","serverId":%d}`, digits, theirs), 404)
	if req := wpCheck(t, h, owner, "look up again", "GET", "/api/pair?code="+digits, "", 200); req["status"] != "pending" {
		t.Fatalf("after a refused approval: %v", req)
	}
	if st, _, p := syncGet(t, theirLink, ""); st != 200 || p["server"] != "Theirs" {
		t.Fatalf("their server: %d %v", st, p)
	}
	// A request is decided once.
	wpCheck(t, h, owner, "deny", "POST", "/api/pair/deny", `{"code":"`+digits+`"}`, 200)
	wpCheck(t, h, owner, "deny again", "POST", "/api/pair/deny", `{"code":"`+digits+`"}`, 409)
	if _, p := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"`+device+`"}`, false); p["status"] != "denied" {
		t.Fatalf("poll after deny: %v", p)
	}
}

func TestPairingRateLimits(t *testing.T) {
	h := newHarness(t)
	h.app.pairLimit = newRateLimiter(1, time.Hour)
	h.app.pollLimit = newRateLimiter(1, time.Hour)
	plugin, owner := newClient(), newClient()
	start := wpCheck(t, h, plugin, "start", "POST", "/pair/start", `{"name":"Den"}`, 201)
	wpCheck(t, h, plugin, "second start", "POST", "/pair/start", `{"name":"Den"}`, 429)
	poll := `{"deviceCode":"` + start["deviceCode"].(string) + `"}`
	wpCheck(t, h, plugin, "poll", "POST", "/pair/poll", poll, 200)
	wpCheck(t, h, plugin, "fast poll", "POST", "/pair/poll", poll, 429)
	// Codes typed on the approval page are limited per address too.
	h.signIn(owner, "owner@x.test")
	h.app.ipLimit = newRateLimiter(1, time.Hour)
	code := start["userCode"].(string)
	wpCheck(t, h, owner, "look up", "GET", "/api/pair?code="+code, "", 200)
	wpCheck(t, h, owner, "look up again", "GET", "/api/pair?code="+code, "", 429)
	wpCheck(t, h, owner, "approve", "POST", "/api/pair/approve", `{"code":"`+code+`"}`, 429)
	if n := wpCount(t, h, "SELECT COUNT(*) FROM servers"); n != 0 {
		t.Fatalf("%d servers made past the limit", n)
	}
}

func TestPairingExpiry(t *testing.T) {
	h := newHarness(t)
	plugin, owner := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	startPair := func() (device, code string) {
		start := wpCheck(t, h, plugin, "start", "POST", "/pair/start", `{"name":"Den"}`, 201)
		return start["deviceCode"].(string), strings.ReplaceAll(start["userCode"].(string), "-", "")
	}
	poll := func(device string) map[string]any {
		return wpCheck(t, h, plugin, "poll", "POST", "/pair/poll", `{"deviceCode":"`+device+`"}`, 200)
	}
	// A request nobody approved in time.
	device, code := startPair()
	wpExec(t, h, `UPDATE pairings SET expires_at = ? WHERE device_hash = ?`, time.Now().Add(-time.Minute).Unix(), hashToken(device))
	if req := wpCheck(t, h, owner, "look up", "GET", "/api/pair?code="+code, "", 200); req["status"] != "expired" {
		t.Fatalf("expired request shows %v", req["status"])
	}
	if p := poll(device); p["status"] != "expired" {
		t.Fatalf("poll: %v", p)
	}
	wpCheck(t, h, owner, "approve expired", "POST", "/api/pair/approve", `{"code":"`+code+`"}`, 409)
	wpCheck(t, h, owner, "deny expired", "POST", "/api/pair/deny", `{"code":"`+code+`"}`, 409)
	if n := wpCount(t, h, "SELECT COUNT(*) FROM servers"); n != 0 {
		t.Fatalf("%d servers made for an expired request", n)
	}
	// An approval the plug-in did not collect in time is not handed out.
	device, code = startPair()
	wpCheck(t, h, owner, "approve", "POST", "/api/pair/approve", `{"code":"`+code+`"}`, 200)
	wpExec(t, h, `UPDATE pairings SET expires_at = ? WHERE device_hash = ?`, time.Now().Add(-pairCollectFor-time.Minute).Unix(), hashToken(device))
	if p := poll(device); p["status"] != "expired" || p["link"] != nil {
		t.Fatalf("late collect: %v", p)
	}
	_, out := h.do(owner, "GET", "/api/servers", "", false)
	if l, _ := out["servers"].([]any); len(l) != 1 || l[0].(map[string]any)["lastSeen"] != nil {
		t.Fatalf("servers: %v", out)
	}
}

func TestPairingWithAFullAccount(t *testing.T) {
	h := newHarness(t)
	plugin, owner := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	uid := wpUserID(t, h, owner)
	ctx := context.Background()
	var first int64
	for i := range maxServers {
		v, err := h.app.store.CreateServer(ctx, uid, fmt.Sprint("s", i), hashToken(randomToken()), nil, false)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = v.ID
		}
	}
	start := wpCheck(t, h, plugin, "start", "POST", "/pair/start", `{"name":"Den"}`, 201)
	code := start["userCode"].(string)
	out := wpCheck(t, h, owner, "approve a new server", "POST", "/api/pair/approve", `{"code":"`+code+`"}`, 409)
	if msg, _ := out["error"].(string); !strings.Contains(msg, fmt.Sprint(maxServers)) {
		t.Fatalf("message: %q", msg)
	}
	if n, _ := h.app.store.CountServers(ctx, uid); n != maxServers {
		t.Fatalf("%d servers", n)
	}
	if req := wpCheck(t, h, owner, "look up", "GET", "/api/pair?code="+code, "", 200); req["status"] != "pending" {
		t.Fatalf("after a refused approval: %v", req)
	}
	// An existing server can still be paired again.
	out = wpCheck(t, h, owner, "approve for an existing server", "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","serverId":%d,"name":"Den"}`, code, first), 200)
	if v, _ := out["server"].(map[string]any); wpID(v["id"]) != first || v["name"] != "Den" {
		t.Fatalf("approved: %v", out)
	}
}

func TestPairingStoreSteps(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	uid := wpUserID(t, h, c)
	ctx := context.Background()
	s := h.app.store
	v, err := s.CreateServer(ctx, uid, "Den", hashToken(randomToken()), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	device := hashToken("bgp_test-device")
	if _, err := s.StartPairing(ctx, device, hashToken("12345678"), "Den", "1.0.0", "", "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	p, err := s.PairingByDevice(ctx, device)
	if err != nil {
		t.Fatal(err)
	}
	// A pending request has nothing to collect.
	if err := s.CollectPairing(ctx, p, hashToken("bgr_early")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("collect before approval: %v", err)
	}
	// Approved for an existing server in one step, and decided once only.
	if err := s.DecidePairing(ctx, p.id, uid, v.ID, badgekit.PairApproved); err != nil {
		t.Fatal(err)
	}
	if err := s.DecidePairing(ctx, p.id, uid, 0, badgekit.PairDenied); !errors.Is(err, errPairingTaken) {
		t.Fatalf("second decision: %v", err)
	}
	if p, err = s.PairingByDevice(ctx, device); err != nil || p.Status != badgekit.PairApproved || p.serverID != v.ID || p.userID != uid {
		t.Fatalf("approved request: %+v %v", p, err)
	}
	// The link is handed out once.
	if err := s.CollectPairing(ctx, p, hashToken("bgr_first")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ServerByToken(ctx, hashToken("bgr_first")); err != nil || got.ID != v.ID {
		t.Fatalf("collected link: %+v %v", got, err)
	}
	if err := s.CollectPairing(ctx, p, hashToken("bgr_second")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second collect: %v", err)
	}
	if _, err := s.ServerByToken(ctx, hashToken("bgr_second")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second link works: %v", err)
	}
}

func TestPairCodeHelpers(t *testing.T) {
	for in, want := range map[string]string{"12345678": "1234-5678", "123": "123", "": ""} {
		if got := showCode(in); got != want {
			t.Errorf("showCode(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"203.0.113.7": "203.0.113.x", "2001:db8::7": "2001:db8::x", "unknown": "unknown", "": ""} {
		if got := maskIP(in); got != want {
			t.Errorf("maskIP(%q) = %q, want %q", in, got, want)
		}
	}
	if got := codeDigits(" 1234 - 5678 "); got != "12345678" {
		t.Errorf("codeDigits = %q", got)
	}
	if got := cleanText("  a\tb\x7fc  ", 10); got != "abc" {
		t.Errorf("cleanText control characters: %q", got)
	}
	if got := cleanText("héllo wörld", 5); got != "héllo" {
		t.Errorf("cleanText cut: %q", got)
	}
}

func TestCleanupForgetsOldRecords(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	uid := wpUserID(t, h, c)
	ctx := context.Background()
	s := h.app.store
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.CreateSessionFor(ctx, hashToken("expired"), uid, -time.Hour, ""))
	must(s.CreateSessionFor(ctx, hashToken("live"), uid, time.Hour, ""))
	must(s.AddCode(ctx, "old@x.test", "h-old", -48*time.Hour))
	must(s.AddCode(ctx, "recent@x.test", "h-recent", -time.Minute))
	_, err := s.StartPairing(ctx, hashToken("bgp_old"), hashToken("00000001"), "Old", "", "", "")
	must(err)
	_, err = s.StartPairing(ctx, hashToken("bgp_new"), hashToken("00000002"), "New", "", "", "")
	must(err)
	wpExec(t, h, `UPDATE pairings SET expires_at = ? WHERE device_hash = ?`, time.Now().Add(-25*time.Hour).Unix(), hashToken("bgp_old"))
	s.Cleanup(ctx)
	for _, tc := range []struct {
		what, query, arg string
		want             int
	}{
		{"expired session", "SELECT COUNT(*) FROM sessions WHERE token_hash = ?", hashToken("expired"), 0},
		{"live session", "SELECT COUNT(*) FROM sessions WHERE token_hash = ?", hashToken("live"), 1},
		{"code expired two days ago", "SELECT COUNT(*) FROM email_codes WHERE email = ?", "old@x.test", 0},
		// Kept for a day: it still counts towards the address's quota.
		{"code expired a minute ago", "SELECT COUNT(*) FROM email_codes WHERE email = ?", "recent@x.test", 1},
		{"request expired yesterday", "SELECT COUNT(*) FROM pairings WHERE device_hash = ?", hashToken("bgp_old"), 0},
		{"open request", "SELECT COUNT(*) FROM pairings WHERE device_hash = ?", hashToken("bgp_new"), 1},
	} {
		if n := wpCount(t, h, tc.query, tc.arg); n != tc.want {
			t.Errorf("%s: %d rows, want %d", tc.what, n, tc.want)
		}
	}
	if _, me := h.do(c, "GET", "/api/me", "", false); me["user"] == nil {
		t.Fatal("the browser's own session was removed")
	}
}

// ---------- posters, poster lookup and badge art

func TestPosterLookupThroughTMDB(t *testing.T) {
	h := newHarness(t)
	const bearerKey = "header." + "pppppppppppppppppppppppppppppppppppppppppppppppppppppppppppppp" + ".signature"
	var calls atomic.Int32
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		if auth := r.Header.Get("Authorization"); auth != "" {
			if auth != "Bearer "+bearerKey || q.Has("api_key") {
				http.Error(w, "bad auth", http.StatusBadRequest)
				return
			}
		} else if q.Get("api_key") != "k3y" {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		switch q.Get("query") {
		case "Heat":
			if q.Has("year") { // nothing listed under that year
				io.WriteString(w, `{"results":[]}`)
				return
			}
			io.WriteString(w, `{"results":[{"title":"Heat","release_date":"1995-12-15","poster_path":"/heat.jpg"}]}`)
		case "MobLand":
			if r.URL.Path != "/search/tv" {
				http.Error(w, "wrong kind", http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"results":[{"name":"MobLand","first_air_date":"2025-03-30","poster_path":"/mob land.jpg"}]}`)
		case "Nothing":
			io.WriteString(w, `{"results":[{"title":"No poster","poster_path":""},{"title":"Odd","poster_path":"odd.jpg"}]}`)
		case "Refused":
			http.Error(w, "invalid key", http.StatusUnauthorized)
		case "Broken":
			http.Error(w, "oops", http.StatusInternalServerError)
		case "Garbled":
			io.WriteString(w, `not json`)
		case "Token":
			io.WriteString(w, `{"results":[{"title":"Token","release_date":"2001","poster_path":"/t.jpg"}]}`)
		default:
			io.WriteString(w, `{"results":[]}`)
		}
	}))
	t.Cleanup(tmdb.Close)
	h.app.cfg.TMDBKey = "k3y"
	h.app.posters.base = tmdb.URL
	c := newClient()
	h.signIn(c, "owner@x.test")
	lookup := func(what, q string, want int) map[string]any {
		t.Helper()
		return wpCheck(t, h, c, what, "GET", "/api/poster-lookup?q="+url.QueryEscape(q), "", want)
	}

	// Nothing under the year: asked again without it.
	if out := lookup("movie", "Heat.1995.2160p.mkv", 200); out["title"] != "Heat" || out["year"] != 1995.0 || out["kind"] != "movie" || calls.Load() != 2 {
		t.Fatalf("movie: %v (%d calls)", out, calls.Load())
	}
	// Series are searched as tv and named by their name.
	if out := lookup("series", "MobLand.S01E02.1080p.WEB-DL", 200); out["title"] != "MobLand" || out["year"] != 2025.0 || out["kind"] != "tv" ||
		out["image"] != "https://image.tmdb.org/t/p/w342/mob%20land.jpg" {
		t.Fatalf("series: %v", out)
	}
	// Results without a usable poster are skipped; "none" is remembered.
	lookup("no poster", "Nothing", 404)
	n := calls.Load()
	lookup("no poster again", "Nothing", 404)
	if calls.Load() != n {
		t.Fatal("a known miss asked TMDB again")
	}
	lookup("no title", "", 422)
	lookup("title too long", strings.Repeat("a", 201), 422)
	if out := lookup("key refused", "Refused", 502); !strings.Contains(fmt.Sprint(out["error"]), "refused") {
		t.Fatalf("refused: %v", out)
	}
	if out := lookup("TMDB fails", "Broken", 502); !strings.Contains(fmt.Sprint(out["error"]), "500") {
		t.Fatalf("broken: %v", out)
	}
	lookup("unreadable answer", "Garbled", 502)
	// An API Read Access Token goes in the Authorization header instead.
	h.app.cfg.TMDBKey = bearerKey
	if out := lookup("bearer token", "Token", 200); out["title"] != "Token" {
		t.Fatalf("token: %v", out)
	}
	h.app.cfg.TMDBKey = "k3y"
	h.app.posters.base = "http://[::1"
	lookup("unusable TMDB address", "Address", 502)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	h.app.posters.base = gone.URL
	if out := lookup("TMDB down", "Down", 502); !strings.Contains(fmt.Sprint(out["error"]), "did not answer") {
		t.Fatalf("down: %v", out)
	}
	h.app.posters.base = tmdb.URL
	// Out of lookups: known answers still come from the cache.
	h.app.ipLimit = newRateLimiter(0, time.Minute)
	lookup("over the limit", "Limited", 429)
	lookup("cached while limited", "Heat.1995.2160p.mkv", 200)
	// A full cache starts over.
	h.app.ipLimit = newRateLimiter(100, time.Minute)
	h.app.posters.mu.Lock()
	for i := range 1001 {
		h.app.posters.m[fmt.Sprint("movie|filler ", i, "|0")] = posterCacheEntry{at: time.Now()}
	}
	h.app.posters.mu.Unlock()
	lookup("fresh title", "Fresh", 404)
	h.app.posters.mu.Lock()
	size := len(h.app.posters.m)
	h.app.posters.mu.Unlock()
	if size != 1 {
		t.Fatalf("cache holds %d entries after starting over", size)
	}
}

func TestPosterSampleRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	sid, link := serverLink(t, h, c, `{"name":"Den"}`)
	poster := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	if st, _ := wpPost(t, link+"/samples", `{`); st != 400 {
		t.Fatalf("unreadable samples: %d", st)
	}
	if st, _ := wpPost(t, h.srv.URL+"/sync/bgr_wrong/samples", `{"items":[]}`); st != 404 {
		t.Fatalf("samples on a wrong link: %d", st)
	}
	// Samples without a title or a usable poster are dropped, and at most
	// MaxSamples are kept.
	items := []string{
		`{"title":"","series":"","kind":"movie","fileName":"x.mkv","poster":"` + poster + `"}`,
		`{"title":"Linked","kind":"movie","fileName":"y.mkv","poster":"https://example.com/p.png"}`,
	}
	for i := range badgekit.MaxSamples + 2 {
		items = append(items, fmt.Sprintf(`{"title":"Film %d","year":%d,"kind":"odd","fileName":"f%d.mkv","poster":%q}`, i, 2000+i, i, poster))
	}
	if st, out := wpPost(t, link+"/samples", `{"items":[`+strings.Join(items, ",")+`]}`); st != 200 || out["kept"] != float64(badgekit.MaxSamples) {
		t.Fatalf("samples: %d %v", st, out)
	}
	out := wpCheck(t, h, c, "posters", "GET", "/api/posters", "", 200)
	list, _ := out["posters"].([]any)
	if len(list) != badgekit.MaxSamples || list[0].(map[string]any)["title"] != "Film 0" || list[0].(map[string]any)["kind"] != "movie" {
		t.Fatalf("posters: %v", out)
	}
	for _, tc := range []struct {
		what, path string
		want       int
	}{
		{"server not a number", "/api/posters/x/0", 400},
		{"index not a number", fmt.Sprintf("/api/posters/%d/y", sid), 400},
		{"index past the list", fmt.Sprintf("/api/posters/%d/%d", sid, badgekit.MaxSamples), 404},
		{"negative index", fmt.Sprintf("/api/posters/%d/-1", sid), 404},
	} {
		wpCheck(t, h, c, tc.what, "GET", tc.path, "", tc.want)
	}
	// A stored poster that no longer decodes is not served.
	wpExec(t, h, `UPDATE server_samples SET data = ? WHERE server_id = ?`, `[{"title":"Broken","kind":"movie","fileName":"b.mkv","poster":"data:image/png;base64,!!"}]`, sid)
	wpCheck(t, h, c, "undecodable poster", "GET", fmt.Sprintf("/api/posters/%d/0", sid), "", 404)
	wpExec(t, h, `UPDATE server_samples SET data = 'not json' WHERE server_id = ?`, sid)
	if out := wpCheck(t, h, c, "unreadable samples", "GET", "/api/posters", "", 200); len(out["posters"].([]any)) != 0 {
		t.Fatalf("posters from unreadable samples: %v", out)
	}
	wpCheck(t, h, c, "poster from unreadable samples", "GET", fmt.Sprintf("/api/posters/%d/0", sid), "", 404)
}

func TestBadgeArtRefusals(t *testing.T) {
	h := newHarness(t)
	opaque := wpPNG(40, 20, color.NRGBA{255, 255, 255, 255})
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok.png" {
			w.Write(opaque)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(src.Close)
	anon := newClient()
	art := func(what string, q url.Values, want int) {
		t.Helper()
		if st, _, body := wpRaw(t, anon, "GET", h.srv.URL+"/api/badge-art?"+q.Encode(), "", nil); st != want {
			t.Errorf("%s: %d %s, want %d", what, st, body, want)
		}
	}
	art("no image", url.Values{}, 400)
	art("not a web address", url.Values{"u": {"ftp://x/a.png"}}, 400)
	art("address too long", url.Values{"u": {"https://example.com/" + strings.Repeat("a", 2048)}}, 400)
	art("unknown shape", url.Values{"u": {src.URL + "/ok.png"}, "shape": {"star"}}, 400)
	art("missing image", url.Values{"u": {src.URL + "/missing.png"}}, 422)
	art("drawn", url.Values{"u": {src.URL + "/ok.png"}}, 200)

	c := newClient()
	h.signIn(c, "owner@x.test")
	uri := func(b []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b) }
	made := func(what, body string, want int) {
		t.Helper()
		st, _, data := wpRaw(t, c, "POST", h.srv.URL+"/api/badge-art", body, map[string]string{"X-Badgarr": "1", "Content-Type": "application/json"})
		if st != want {
			t.Errorf("%s: %d %s, want %d", what, st, data, want)
		}
	}
	made("unreadable", `{`, 400)
	made("unknown look", `{"image":"`+uri(opaque)+`","look":{"plate":"neon"}}`, 400)
	made("unknown fill colour", `{"image":"`+uri(opaque)+`","plate":{"fill":"blue"}}`, 400)
	made("unknown border colour", `{"image":"`+uri(opaque)+`","plate":{"border":"#GGGGGG"}}`, 400)
	made("nothing visible", `{"image":"`+uri(wpPNG(20, 20, color.NRGBA{}))+`"}`, 422)
	made("drawn", `{"image":"`+uri(opaque)+`"}`, 200)

	// Out of drawings: new ones wait, drawn ones are still served.
	h.app.artLimit = newRateLimiter(0, time.Minute)
	art("drawn before", url.Values{"u": {src.URL + "/ok.png"}}, 200)
	art("new drawing", url.Values{"u": {src.URL + "/ok.png"}, "shape": {"pill"}}, 429)
	made("drawn before", `{"image":"`+uri(opaque)+`"}`, 200)
	made("new drawing", `{"image":"`+uri(opaque)+`","look":{"shape":"pill"}}`, 429)
}

func TestArtCacheSharesAndForgets(t *testing.T) {
	c := newArtCache()
	// A failed drawing is not kept: the next request draws again.
	fails := 0
	for range 2 {
		if _, err := c.get("broken", func() ([]byte, error) { fails++; return nil, errArtBusy }); !errors.Is(err, errArtBusy) {
			t.Fatalf("failed drawing: %v", err)
		}
	}
	if fails != 2 {
		t.Fatalf("%d drawings for two requests after a failure", fails)
	}
	// Requests for a badge being drawn share that drawing.
	release := make(chan struct{})
	var draws atomic.Int32
	render := func() ([]byte, error) {
		draws.Add(1)
		<-release
		return []byte("png"), nil
	}
	var wg sync.WaitGroup
	got := make([][]byte, 2)
	wg.Add(2)
	go func() { defer wg.Done(); got[0], _ = c.get("shared", render) }()
	for {
		c.mu.Lock()
		_, running := c.inflight["shared"]
		c.mu.Unlock()
		if running {
			break
		}
		runtime.Gosched()
	}
	go func() { defer wg.Done(); got[1], _ = c.get("shared", render) }()
	time.Sleep(20 * time.Millisecond) // let the second request find the drawing under way
	close(release)
	wg.Wait()
	if draws.Load() != 1 || string(got[0]) != "png" || string(got[1]) != "png" {
		t.Fatalf("%d drawings, results %q %q", draws.Load(), got[0], got[1])
	}
	// A full cache starts over rather than grow.
	c.get("big", func() ([]byte, error) { return make([]byte, artCacheBytes), nil })
	c.get("small", func() ([]byte, error) { return []byte("x"), nil })
	c.mu.Lock()
	_, kept := c.m["big"]
	size := c.bytes
	c.mu.Unlock()
	if kept || size != 1 {
		t.Fatalf("after filling up: big kept %v, %d bytes", kept, size)
	}
}

// ---------- storage failures answer an error, never a partial success

func TestDatabaseReadFailures(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	p := wpCheck(t, h, c, "profile", "POST", "/api/profiles", `{"name":"P","data":{}}`, 200)
	pid := wpID(p["id"])
	sid, _ := serverLink(t, h, c, `{"name":"Den"}`)

	wpExec(t, h, "ALTER TABLE favorites RENAME TO favorites_gone")
	wpCheck(t, h, c, "favorites", "GET", "/api/favorites", "", 500)

	wpExec(t, h, "ALTER TABLE profiles RENAME TO profiles_gone")
	wpCheck(t, h, c, "profile list", "GET", "/api/profiles", "", 500)
	wpCheck(t, h, c, "profile", "GET", fmt.Sprintf("/api/profiles/%d", pid), "", 500)
	wpCheck(t, h, c, "profile change", "PUT", fmt.Sprintf("/api/profiles/%d", pid), `{"name":"P2","data":{}}`, 500)
	wpCheck(t, h, c, "apply", "POST", fmt.Sprintf("/api/profiles/%d/apply", pid), fmt.Sprintf(`{"serverIds":[%d]}`, sid), 500)

	wpExec(t, h, "ALTER TABLE servers RENAME TO servers_gone")
	wpCheck(t, h, c, "server list", "GET", "/api/servers", "", 500)
}
