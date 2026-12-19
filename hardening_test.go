package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// evilPattern backtracks without end on any release name and never matches.
const evilPattern = `(\w+\W?)*$!`

func evilPack(n int) *NuvioPack {
	p := &NuvioPack{}
	for i := 0; i < n; i++ {
		p.Filters = append(p.Filters, NuvioFilter{ID: fmt.Sprint("e", i), Name: fmt.Sprint("Evil ", i), Pattern: evilPattern, ImageURL: "https://example.com/e.png"})
	}
	return p
}

func TestPatternBudgetStopsTheWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	rows, err := BuildMapping(ctx, evilPack(20))
	if !errors.Is(err, errPatternBudget) || rows != nil {
		t.Fatalf("BuildMapping = %v, %v; want errPatternBudget", rows, err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("BuildMapping ran %v past a 300ms budget", d)
	}

	cp := compilePack(evilPack(200))
	ctx2, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	start = time.Now()
	if _, err := cp.Match(ctx2, strings.Repeat("a", 400)); !errors.Is(err, errPatternBudget) {
		t.Fatalf("Match = %v; want errPatternBudget", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Match ran %v past a 300ms budget", d)
	}

	// No budget left: nothing runs.
	done, stop := context.WithCancel(context.Background())
	stop()
	if _, err := compilePack(evilPack(1)).Match(done, "x"); !errors.Is(err, errPatternBudget) {
		t.Fatalf("Match after the budget: %v", err)
	}
}

func TestPatternRequestsAnswerInTime(t *testing.T) {
	h := newHarness(t)
	data, _ := json.Marshal(evilPack(30))
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(evil.Close)
	h.app.patterns.budget = 300 * time.Millisecond
	c := newClient()
	h.signIn(c, "owner@x.test")

	start := time.Now()
	st, out := h.do(c, "POST", "/api/mapping", `{"url":"`+evil.URL+`/evil.json"}`, true)
	if st != 422 || !strings.Contains(fmt.Sprint(out["error"]), "too long") {
		t.Fatalf("mapping of an evil pack: %d %v", st, out)
	}
	names := `"` + strings.Repeat("a", 400) + `"`
	st, out = h.do(c, "POST", "/api/test", `{"url":"`+evil.URL+`/evil.json","names":[`+names+`,`+names+`]}`, true)
	if st != 422 {
		t.Fatalf("live test of an evil pack: %d %v", st, out)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("two requests took %v with a 300ms budget each", d)
	}
	// Every slot taken: a request waits, then hears that Badgarr is busy.
	h.app.patterns.wait = 50 * time.Millisecond
	for range cap(h.app.patterns.slots) {
		h.app.patterns.slots <- struct{}{}
	}
	if st, _ := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true); st != 503 {
		t.Fatalf("mapping while busy: %d", st)
	}
	for range cap(h.app.patterns.slots) {
		<-h.app.patterns.slots
	}
	if st, _ := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true); st != 200 {
		t.Fatalf("mapping after the slots came free: %d", st)
	}
}

func TestCombinedBadgeFoundByName(t *testing.T) {
	rows, err := BuildMapping(context.Background(), &NuvioPack{Filters: []NuvioFilter{
		{ID: "dv", Name: "DV", Pattern: `(?i)\b(dv|dovi)\b`, ImageURL: "https://example.com/dv.png"},
		{ID: "combo", Name: "DV HDR10", Pattern: `(`, ImageURL: "https://example.com/dvhdr10.png"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(rows[1].Targets); got != "[hdr|DV HDR10]" || rows[1].Status != StatusMapped {
		t.Fatalf("DV HDR10 with a broken pattern: %s %s", got, rows[1].Status)
	}
}

func TestClientIP(t *testing.T) {
	cfg := &Config{}
	a := &App{cfg: cfg}
	ask := func(remote string, header map[string][]string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for k, vs := range header {
			for _, v := range vs {
				r.Header.Add(k, v)
			}
		}
		return a.clientIP(r)
	}
	xff := func(v ...string) map[string][]string { return map[string][]string{"X-Forwarded-For": v} }
	if got := ask("127.0.0.1:5000", xff("9.9.9.9")); got != "127.0.0.1" {
		t.Errorf("proxy trust off: %s", got)
	}
	cfg.TrustProxy = true
	for _, c := range []struct {
		remote string
		header map[string][]string
		want   string
	}{
		{"203.0.113.9:5000", xff("9.9.9.9"), "203.0.113.9"}, // a stranger cannot pick its address
		{"203.0.113.9:5000", map[string][]string{"Cf-Connecting-Ip": {"9.9.9.9"}}, "203.0.113.9"},
		{"127.0.0.1:5000", xff("1.1.1.1, 9.9.9.9"), "9.9.9.9"},    // the proxy's own entry is the last
		{"172.18.0.2:5000", xff("1.1.1.1", "8.8.4.4"), "8.8.4.4"}, // several header lines
		{"[fd00::2]:5000", xff("2001:db8::7"), "2001:db8::7"},
		{"10.0.0.3:5000", map[string][]string{"Cf-Connecting-Ip": {"8.8.8.8"}}, "8.8.8.8"},
		{"10.0.0.3:5000", map[string][]string{"Cf-Connecting-Ip": {"8.8.8.8"}, "X-Forwarded-For": {"7.7.7.7"}}, "7.7.7.7"},
		{"10.0.0.3:5000", xff("not an address"), "10.0.0.3"},
		{"10.0.0.3:5000", xff("[2001:db8::7]:443"), "2001:db8::7"},
		{"[::ffff:192.168.1.4]:5000", xff("5.5.5.5"), "5.5.5.5"},
	} {
		if got := ask(c.remote, c.header); got != c.want {
			t.Errorf("%s %v: got %s, want %s", c.remote, c.header, got, c.want)
		}
	}
	// A list replaces the default, and hops through listed proxies are skipped.
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	if got := ask("10.0.0.3:5000", xff("9.9.9.9")); got != "10.0.0.3" {
		t.Errorf("private peer outside the list: %s", got)
	}
	if got := ask("198.51.100.7:5000", xff("6.6.6.6, 7.7.7.7, 198.51.100.8")); got != "7.7.7.7" {
		t.Errorf("listed proxy chain: %s", got)
	}
}

func TestRateLimiterForgetsOneAtATime(t *testing.T) {
	l := newRateLimiter(1, time.Minute)
	l.max = 3
	for _, k := range []string{"a", "b", "c"} {
		if !l.Allow(k) {
			t.Fatalf("%s refused", k)
		}
	}
	if l.Allow("a") {
		t.Fatal("a allowed twice")
	}
	// Full: d pushes out b, the caller seen least recently, and only b.
	if !l.Allow("d") {
		t.Fatal("d refused")
	}
	if l.Allow("a") || l.Allow("c") {
		t.Fatal("a newcomer reset other callers' limits")
	}
	if !l.Allow("b") {
		t.Fatal("b was not the one forgotten")
	}

	// Callers whose window has passed are forgotten first.
	l = newRateLimiter(1, 20*time.Millisecond)
	l.Allow("old")
	time.Sleep(30 * time.Millisecond)
	l.Allow("new")
	if len(l.keys) != 1 || l.order.Len() != 1 {
		t.Fatalf("expired caller kept: %d keys", len(l.keys))
	}
}

// fakeRelay is an SMTP server on loopback; starttls says whether it offers
// STARTTLS (it never completes one).
func fakeRelay(t *testing.T, starttls bool) (addr string, got func() []string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	var mu sync.Mutex
	var cmds []string
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				rd := bufio.NewReader(conn)
				fmt.Fprint(conn, "220 fake ESMTP\r\n")
				data := false
				for {
					line, err := rd.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimRight(line, "\r\n")
					if data {
						if line == "." {
							data = false
							fmt.Fprint(conn, "250 queued\r\n")
						}
						continue
					}
					mu.Lock()
					cmds = append(cmds, strings.Fields(line + " x")[0])
					mu.Unlock()
					switch strings.ToUpper(strings.Fields(line + " x")[0]) {
					case "EHLO":
						if starttls {
							fmt.Fprint(conn, "250-fake\r\n250 STARTTLS\r\n")
						} else {
							fmt.Fprint(conn, "250-fake\r\n250 8BITMIME\r\n")
						}
					case "STARTTLS":
						fmt.Fprint(conn, "454 not today\r\n")
					case "DATA":
						data = true
						fmt.Fprint(conn, "354 go on\r\n")
					case "QUIT":
						fmt.Fprint(conn, "221 bye\r\n")
						return
					default:
						fmt.Fprint(conn, "250 ok\r\n")
					}
				}
			}()
		}
	}()
	return ln.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, cmds...)
	}
}

func TestSMTPNeedsSTARTTLS(t *testing.T) {
	base, _ := url.Parse("http://localhost:7979")
	send := func(host string, allowPlain, starttls bool) ([]string, error) {
		addr, got := fakeRelay(t, starttls)
		cfg := &Config{BaseURL: base, SMTPHost: host, SMTPPort: 587, SMTPFrom: "badgarr@x.test", SMTPAllowPlaintext: allowPlain}
		m := smtpMailer{cfg: cfg, dial: func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", addr)
		}}
		err := m.SendCode(context.Background(), "owner@x.test", "123456")
		return got(), err
	}
	// A relay on another machine without STARTTLS: refused before MAIL FROM.
	cmds, err := send("mail.example.test", false, false)
	if !errors.Is(err, errPlainSMTP) || strings.Contains(strings.Join(cmds, " "), "MAIL") {
		t.Fatalf("plaintext relay: %v, commands %v", err, cmds)
	}
	// Allowed on purpose, or a relay on this machine: sent.
	for _, c := range []struct {
		host  string
		allow bool
	}{{"mail.example.test", true}, {"localhost", false}, {"127.0.0.1", false}} {
		if cmds, err := send(c.host, c.allow, false); err != nil || !strings.Contains(strings.Join(cmds, " "), "DATA") {
			t.Errorf("%s (allow %v): %v, commands %v", c.host, c.allow, err, cmds)
		}
	}
	// A failed STARTTLS is never followed by plaintext.
	if cmds, err := send("mail.example.test", true, true); err == nil || strings.Contains(strings.Join(cmds, " "), "MAIL") {
		t.Fatalf("failed STARTTLS: %v, commands %v", err, cmds)
	}
}

func TestCatalogBacksOff(t *testing.T) {
	var hits, failing atomic.Int32
	release := make(chan struct{})
	var slow atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/data/packs.js" {
			io.WriteString(w, `<script src="data/packs.js?v=1"></script>`)
			return
		}
		hits.Add(1)
		if slow.Load() {
			<-release
		}
		if failing.Load() == 1 {
			http.Error(w, "down", 503)
			return
		}
		io.WriteString(w, `window.NUVIO_PACKS = {"packs":[{"id":"a","name":"A","url":"https://x/a.json"}]};`)
	}))
	t.Cleanup(srv.Close)
	c := &CatalogCache{fetch: NewFetcher(true), site: srv.URL + "/"}
	ctx := context.Background()
	wait := func() {
		c.mu.Lock()
		done := c.running
		c.mu.Unlock()
		if done != nil {
			<-done
		}
	}
	if !c.Has(ctx, "https://nope", "https://x/a.json") || hits.Load() != 1 {
		t.Fatalf("first load: %d hits", hits.Load())
	}

	// Expired, and nuviobadges.com is slow: callers get the old list at once,
	// and only one refresh runs.
	c.mu.Lock()
	c.cur.FetchedAt = time.Now().Add(-2 * catalogMaxAge)
	c.mu.Unlock()
	slow.Store(true)
	failing.Store(1)
	start := time.Now()
	for range 20 {
		if cat, err := c.Get(ctx, false); err != nil || len(cat.Packs) != 1 {
			t.Fatalf("stale list not served: %v", err)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("callers waited %v for a refresh", d)
	}
	close(release)
	wait()
	if hits.Load() != 2 {
		t.Fatalf("%d refreshes for 20 callers", hits.Load()-1)
	}
	// The refresh failed: no new try during the back-off.
	for range 10 {
		if !c.Has(ctx, "https://x/a.json") {
			t.Fatal("old list lost after a failed refresh")
		}
	}
	wait()
	if hits.Load() != 2 {
		t.Fatalf("refreshed during the back-off: %d hits", hits.Load())
	}
	// After the back-off, a refresh runs again.
	failing.Store(0)
	slow.Store(false)
	c.mu.Lock()
	c.retryAt = time.Now().Add(-time.Second)
	c.mu.Unlock()
	c.Get(ctx, false)
	wait()
	if hits.Load() != 3 {
		t.Fatalf("no refresh after the back-off: %d hits", hits.Load())
	}
	if cat, _ := c.Get(ctx, false); time.Since(cat.FetchedAt) > time.Minute {
		t.Fatal("new list not published")
	}
}

func TestCatalogFirstLoadFailure(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "down", 503)
	}))
	t.Cleanup(srv.Close)
	c := &CatalogCache{fetch: NewFetcher(true), site: srv.URL + "/"}
	if _, err := c.Get(context.Background(), false); err == nil {
		t.Fatal("no error without a list")
	}
	n := hits.Load()
	if c.Has(context.Background(), "https://x/a.json") || hits.Load() != n {
		t.Fatalf("retried at once: %d hits, then %d", n, hits.Load())
	}
}

func TestSignInQuotaSameForEveryAddress(t *testing.T) {
	h := newHarness(t)
	h.signIn(newClient(), "owner@x.test") // sign-ups are closed from now on
	statuses := func(email string) []int {
		var out []int
		for range codesPerWindow + 1 {
			st, _ := h.do(newClient(), "POST", "/auth/email/start", `{"email":"`+email+`"}`, true)
			out = append(out, st)
		}
		return out
	}
	known, unknown := statuses("friend@x.test"), statuses("stranger@x.test")
	if fmt.Sprint(known) != fmt.Sprint(unknown) || known[codesPerWindow] != 429 {
		t.Fatalf("allowed address %v, unknown address %v", known, unknown)
	}
	if h.mail.code("stranger@x.test") != "" {
		t.Fatal("an unknown address got a code")
	}
}

func TestApprovalIsAllOrNothing(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	_, start := h.do(newClient(), "POST", "/pair/start", `{"name":"Den"}`, false)
	code := start["userCode"].(string)
	if st, _ := h.do(owner, "POST", "/api/pair/approve", `{"code":"`+code+`","serverId":-1}`, true); st != 400 {
		t.Fatalf("negative server id: %d", st)
	}
	// Denied meanwhile: the approval creates no server.
	ctx := context.Background()
	p, err := h.app.store.PairingByCode(ctx, hashToken(strings.ReplaceAll(code, "-", "")))
	if err != nil {
		t.Fatal(err)
	}
	if err := h.app.store.DecidePairing(ctx, p.id, 1, 0, badgekit.PairDenied); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.store.ApprovePairing(ctx, p.id, 1, 0, serverBody{Name: "Den"}); !errors.Is(err, errPairingTaken) {
		t.Fatalf("approval after a denial: %v", err)
	}
	if n, _ := h.app.store.CountServers(ctx, 1); n != 0 {
		t.Fatalf("%d servers left behind", n)
	}
}

func TestApplyProfileAllOrNothing(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, p1 := h.do(c, "POST", "/api/profiles", `{"name":"One","data":{"assignments":[]}}`, true)
	_, p2 := h.do(c, "POST", "/api/profiles", `{"name":"Two","data":{"assignments":[]}}`, true)
	pid1, pid2 := int64(p1["id"].(float64)), int64(p2["id"].(float64))
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, pid1), true)
	sid := int64(srv["server"].(map[string]any)["id"].(float64))
	if st, _ := h.do(c, "POST", fmt.Sprintf("/api/profiles/%d/apply", pid2), fmt.Sprintf(`{"serverIds":[%d,%d]}`, sid, sid+100), true); st != 404 {
		t.Fatalf("apply with a missing server: %d", st)
	}
	if v, _ := h.app.store.Server(context.Background(), 1, sid); v == nil || *v.ProfileID != pid1 {
		t.Fatalf("first server changed although the second was missing: %+v", v)
	}
}

func TestFailedReportStaysPendingAndPosterRevalidates(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, prof := h.do(c, "POST", "/api/profiles", `{"name":"One","data":{"assignments":[]}}`, true)
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, int64(prof["id"].(float64))), true)
	sid := int64(srv["server"].(map[string]any)["id"].(float64))
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	post := func(path, body string) {
		resp, err := http.Post(link+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	pending := func() any {
		_, out := h.do(c, "GET", "/api/servers", "", false)
		return out["servers"].([]any)[0].(map[string]any)["pending"]
	}
	post("/report", `{"ok":false,"message":"Silo said no.","revision":"`+payload["revision"].(string)+`"}`)
	if pending() != true {
		t.Fatal("a failed apply of the current setup is not pending")
	}
	post("/report", `{"ok":true,"message":"Applied.","revision":"`+payload["revision"].(string)+`"}`)
	if pending() != false {
		t.Fatal("still pending after a good report")
	}

	poster := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	post("/samples", `{"items":[{"title":"Heat","year":1995,"kind":"movie","fileName":"Heat.mkv","poster":"`+poster+`"}]}`)
	resp, err := c.Get(fmt.Sprintf("%s/api/posters/%d/0", h.srv.URL, sid))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	etag := resp.Header.Get("ETag")
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "private, no-cache" || etag == "" {
		t.Fatalf("poster: %d %q %q", resp.StatusCode, resp.Header.Get("Cache-Control"), etag)
	}
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/posters/%d/0", h.srv.URL, sid), nil)
	req.Header.Set("If-None-Match", etag)
	if resp, err := c.Do(req); err != nil || resp.StatusCode != 304 {
		t.Fatalf("revalidation: %v %v", resp, err)
	}
	// Signed out, the browser's copy cannot be revalidated.
	h.do(c, "POST", "/auth/logout", "", true)
	if resp, err := c.Do(req); err != nil || resp.StatusCode != 401 {
		t.Fatalf("after sign-out: %v %v", resp, err)
	}
}

func TestConfigChecks(t *testing.T) {
	for _, base := range []string{"http://host:7979/#/profiles", "http://host:7979/?x=1", "http://host:7979?"} {
		t.Setenv("BADGARR_BASE_URL", base)
		if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "?") {
			t.Errorf("%s accepted: %v", base, err)
		}
	}
	t.Setenv("BADGARR_BASE_URL", "https://badges.example.com/")
	t.Setenv("BADGARR_TRUST_PROXY", "1")
	t.Setenv("BADGARR_TRUSTED_PROXIES", "172.16.0.0/12, 10.1.2.3 ,fd00::/8")
	t.Setenv("SMTP_ALLOW_PLAINTEXT", "1")
	c, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !c.TrustProxy || !c.SMTPAllowPlaintext || fmt.Sprint(c.TrustedProxies) != "[172.16.0.0/12 10.1.2.3/32 fd00::/8]" || c.BaseURL.String() != "https://badges.example.com" {
		t.Fatalf("config = %+v", c)
	}
	t.Setenv("BADGARR_TRUSTED_PROXIES", "proxy.local")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("a host name accepted as a trusted proxy")
	}
}

// serverLink makes a server through the API and answers its id and its
// sync link on the test server.
func serverLink(t *testing.T, h *harness, c *http.Client, body string) (int64, string) {
	t.Helper()
	st, srv := h.do(c, "POST", "/api/servers", body, true)
	if st != 200 {
		t.Fatalf("create server: %d %v", st, srv)
	}
	return int64(srv["server"].(map[string]any)["id"].(float64)), strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
}

func TestNewLinkFencesOldWork(t *testing.T) {
	h := newHarness(t)
	owner, plugin := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	sid, _ := serverLink(t, h, owner, `{"name":"Den"}`)
	poll := func(device string) map[string]any {
		_, out := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"`+device+`"}`, false)
		return out
	}
	newLink := func() string {
		_, out := h.do(owner, "POST", fmt.Sprintf("/api/servers/%d/link", sid), "", true)
		return strings.Replace(out["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	}
	pairFor := func() string {
		_, start := h.do(plugin, "POST", "/pair/start", `{"name":"Den"}`, false)
		if st, out := h.do(owner, "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","serverId":%d}`, start["userCode"], sid), true); st != 200 {
			t.Fatalf("approve: %d %v", st, out)
		}
		return start["deviceCode"].(string)
	}

	// An approval not collected yet is turned down by a new link made by
	// hand, so it cannot replace that link later.
	device := pairFor()
	link := newLink()
	if got := poll(device); got["status"] != "denied" || got["link"] != nil {
		t.Fatalf("approval after a manual link: %v", got)
	}
	if st, _, _ := syncGet(t, link, ""); st != 200 {
		t.Fatalf("manual link stopped working: %d", st)
	}

	// A collected link is not handed out again once a newer link exists.
	device = pairFor()
	if got := poll(device); got["status"] != "approved" {
		t.Fatalf("collect: %v", got)
	}
	link = newLink()
	if got := poll(device); got["status"] != "consumed" {
		t.Fatalf("recollect after a manual link: %v", got)
	}

	// A request let in by the old link writes nothing after the change.
	ctx := context.Background()
	old, err := h.app.store.ServerByToken(ctx, hashToken(link[strings.LastIndex(link, "/")+1:]))
	if err != nil {
		t.Fatal(err)
	}
	newLink()
	if err := h.app.store.SetServerReport(ctx, old, SyncReport{OK: true, Message: "old"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("report through a replaced link: %v", err)
	}
	if err := h.app.store.SetSamples(ctx, old, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("samples through a replaced link: %v", err)
	}
	h.app.store.TouchServer(ctx, old, "203.0.113.1")
	if v, _ := h.app.store.Server(ctx, 1, sid); v.LastSeen != nil || v.Report != nil {
		t.Fatalf("replaced link still wrote: %+v", v)
	}
	if n, _ := h.app.store.Samples(ctx, 1); len(n) != 0 {
		t.Fatalf("samples kept: %v", n)
	}
}

func TestRenameReachesThePlugin(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	sid, link := serverLink(t, h, c, `{"name":"Den"}`)
	_, etag, _ := syncGet(t, link, "")
	if st, _, _ := syncGet(t, link, etag); st != 304 {
		t.Fatalf("unchanged: %d", st)
	}
	h.do(c, "PUT", fmt.Sprintf("/api/servers/%d", sid), `{"name":"Living room"}`, true)
	st, etag2, payload := syncGet(t, link, etag)
	if st != 200 || payload["server"] != "Living room" || etag2 == etag {
		t.Fatalf("after a rename: %d %v", st, payload["server"])
	}
	if st, _, _ := syncGet(t, link, etag2); st != 304 {
		t.Fatalf("after the new name was fetched: %d", st)
	}
}

func TestConvertedPNGIsChecked(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	profile := func(data string) int {
		st, _ := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[{"target":"hdr|DV","name":"DV","imageURL":"https://example.com/dv.svg","imageData":"`+data+`"}]}}`, true)
		return st
	}
	if st := profile("data:image/png;base64,iVBORw0KGgo="); st != 422 {
		t.Fatalf("PNG signature only: %d", st)
	}
	if st := profile("data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)); st != 200 {
		t.Fatalf("real PNG: %d", st)
	}
}

// A save sends only the images that changed: the others come as keepImage
// and are taken from the stored profile, for the same badge value.
func TestSaveKeepsImages(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[`+
		`{"target":"hdr|DV","name":"DV","imageURL":"https://example.com/dv.svg","imageData":"`+png+`"},`+
		`{"target":"studio|A24","name":"A24","imageURL":"`+png+`","design":{"txt":"A24"}}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	url := fmt.Sprintf("/api/profiles/%v", prof["id"])
	keep := `{"name":"P2","data":{"order":["hdr","studio"],"assignments":[` +
		`{"target":"hdr|DV","name":"DV","imageURL":"https://example.com/dv.svg","imageData":"badgarr:keep"},` +
		`{"target":"studio|A24","name":"A24","imageURL":"badgarr:keep","design":"badgarr:keep"}]}}`
	if st, got := h.do(c, "PUT", url, keep, true); st != 200 {
		t.Fatalf("save with kept images: %d %v", st, got)
	}
	_, got := h.do(c, "GET", url, "", false)
	as := got["data"].(map[string]any)["assignments"].([]any)
	dv, a24 := as[0].(map[string]any), as[1].(map[string]any)
	if got["name"] != "P2" || dv["imageData"] != png || a24["imageURL"] != png || fmt.Sprint(a24["design"]) != "map[txt:A24]" {
		t.Errorf("kept images: %v", as)
	}
	// A value the stored profile has no image for cannot keep one.
	gone := `{"name":"P2","data":{"assignments":[{"target":"studio|Neon","name":"Neon","imageURL":"badgarr:keep"}]}}`
	if st, _ := h.do(c, "PUT", url, gone, true); st != 422 {
		t.Errorf("keeping an image that was never saved: %d", st)
	}
	// A new profile has nothing to keep.
	if st, _ := h.do(c, "POST", "/api/profiles", `{"name":"N","data":{"assignments":[{"target":"studio|A24","name":"A24","imageURL":"badgarr:keep"}]}}`, true); st != 422 {
		t.Errorf("a new profile kept an image: %d", st)
	}
}

func TestLimitsHoldUnderRaces(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	ctx := context.Background()
	for i := 0; i < maxProfiles-1; i++ {
		if err := h.app.store.SaveProfile(ctx, 1, &Profile{Name: fmt.Sprint("p", i)}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < maxServers-1; i++ {
		if _, err := h.app.store.CreateServer(ctx, 1, fmt.Sprint("s", i), hashToken(randomToken()), nil, false); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			h.do(c, "POST", "/api/profiles", `{"name":"Racer","data":{"assignments":[]}}`, true)
		}()
		go func() {
			defer wg.Done()
			h.do(c, "POST", "/api/servers", `{"name":"Racer"}`, true)
		}()
	}
	wg.Wait()
	if n, _ := h.app.store.CountProfiles(ctx, 1); n != maxProfiles {
		t.Fatalf("%d profiles", n)
	}
	if n, _ := h.app.store.CountServers(ctx, 1); n != maxServers {
		t.Fatalf("%d servers", n)
	}
	// The store refuses on its own too, past the handlers' early check.
	if err := h.app.store.SaveProfile(ctx, 1, &Profile{Name: "one more"}); !errors.Is(err, errTooManyProfiles) {
		t.Fatalf("profile past the limit: %v", err)
	}
	if _, err := h.app.store.CreateServer(ctx, 1, "one more", hashToken(randomToken()), nil, false); !errors.Is(err, errTooManyServer) {
		t.Fatalf("server past the limit: %v", err)
	}
}

func TestFirstAccountAdmission(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	// Two first sign-ins at once on a closed server: one account only.
	var made atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.CreateUser(ctx, fmt.Sprintf("u%d@x.test", i), "", "", false); err == nil {
				made.Add(1)
			} else if !errors.Is(err, errSignupsClosed) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if made.Load() != 1 {
		t.Fatalf("%d accounts made with sign-ups closed", made.Load())
	}
	if u, err := store.CreateUser(ctx, "friend@x.test", "", "", true); err != nil || u.IsAdmin {
		t.Fatalf("allowed address: %+v %v", u, err)
	}
}

func TestRateKeyIPv6Block(t *testing.T) {
	for in, want := range map[string]string{
		"2001:db8:1:2:aaaa::1":  "2001:db8:1:2::/64",
		"2001:db8:1:2:bbbb::99": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":       "2001:db8:1:3::/64",
		"203.0.113.7":           "203.0.113.7",
		"not an address":        "not an address",
	} {
		if got := limitKey(in); got != want {
			t.Errorf("limitKey(%q) = %q, want %q", in, got, want)
		}
	}
	a := &App{cfg: &Config{}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[2001:db8:1:2:cccc::5]:4000"
	if got := a.rateKey(r); got != "2001:db8:1:2::/64" {
		t.Errorf("rateKey = %q", got)
	}
	if got := a.clientIP(r); got != "2001:db8:1:2:cccc::5" {
		t.Errorf("clientIP changed: %q", got)
	}
}

func TestMappingIsKeptWithThePack(t *testing.T) {
	cp := compilePack(&NuvioPack{Filters: []NuvioFilter{{ID: "4k", Name: "4K", Pattern: `(?i)\b2160p\b`, ImageURL: "https://example.com/4k.png"}}})
	builds := 0
	build := func() ([]Row, error) {
		builds++
		return BuildMapping(context.Background(), cp.Pack)
	}
	if _, err := cp.mapping(func() ([]Row, error) { builds++; return nil, errPatternBudget }); !errors.Is(err, errPatternBudget) {
		t.Fatalf("failed build: %v", err)
	}
	a, _ := cp.mapping(build)
	b, _ := cp.mapping(build)
	if builds != 2 || fmt.Sprint(a) != fmt.Sprint(b) || fmt.Sprint(a[0].Targets) != "[resolution|2160p]" {
		t.Fatalf("%d builds (a failed one is not kept), rows %v", builds, a)
	}

	// Through the API: a kept mapping needs no pattern slot.
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	if st, _ := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true); st != 200 {
		t.Fatalf("first mapping: %d", st)
	}
	h.app.patterns.wait = 50 * time.Millisecond
	for range cap(h.app.patterns.slots) {
		h.app.patterns.slots <- struct{}{}
	}
	defer func() {
		for range cap(h.app.patterns.slots) {
			<-h.app.patterns.slots
		}
	}()
	if st, _ := h.do(c, "POST", "/api/mapping", `{"url":"`+h.pack.URL+`"}`, true); st != 200 {
		t.Fatalf("kept mapping while busy: %d", st)
	}
}

func TestProfileUpdateKeepsCreated(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, p := h.do(c, "POST", "/api/profiles", `{"name":"One","data":{"assignments":[]}}`, true)
	created := p["created"]
	st, up := h.do(c, "PUT", fmt.Sprintf("/api/profiles/%d", int64(p["id"].(float64))), `{"name":"Renamed","data":{"assignments":[]}}`, true)
	if st != 200 || up["created"] != created || up["name"] != "Renamed" {
		t.Fatalf("update answer: %d created %v, want %v", st, up["created"], created)
	}
}
