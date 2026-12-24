package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type fakeMailer struct {
	mu   sync.Mutex
	sent map[string]string
	// messages are the other emails: "to: subject", then the lines.
	messages []string
	broken   bool
}

func (m *fakeMailer) SendMessage(_ context.Context, to, subject string, lines []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.broken {
		return errors.New("relay down")
	}
	m.messages = append(m.messages, to+": "+subject+"\n"+strings.Join(lines, "\n"))
	return nil
}

func (m *fakeMailer) last() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.messages) == 0 {
		return ""
	}
	return m.messages[len(m.messages)-1]
}

func (m *fakeMailer) SendCode(_ context.Context, to, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[to] = code
	return nil
}

func (m *fakeMailer) code(to string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sent[to]
}

const testPack = `{"groups":[{"id":"res","name":"Resolution"},{"id":"hdr","name":"HDR"}],
"filters":[
 {"id":"4k","groupId":"res","name":"4K","pattern":"(?i)\\b(2160p|4k|uhd)\\b","imageURL":"https://example.com/4k.png"},
 {"id":"1080","groupId":"res","name":"1080p","pattern":"(?i)\\b1080p\\b"},
 {"id":"dv","groupId":"hdr","name":"DV","pattern":"(?i)\\b(dv|dovi)\\b(?!.*hdr10)","imageURL":"https://example.com/dv.png"},
 {"id":"off","groupId":"hdr","name":"Off","pattern":"(?i)hdr","isEnabled":false}]}`

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	pack   *httptest.Server
	mail   *fakeMailer
	client *http.Client
	app    *App
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	pack := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(testPack)) }))
	t.Cleanup(pack.Close)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	base, _ := url.Parse("http://localhost:7979")
	cfg := &Config{BaseURL: base, Signups: "closed", AllowedEmails: map[string]bool{"friend@x.test": true}, AllowPrivateFetch: true}
	app := NewApp(cfg, store)
	mail := &fakeMailer{sent: map[string]string{}}
	app.mailer = mail
	srv := httptest.NewServer(app.Routes())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, pack: pack, mail: mail, client: newClient(), app: app}
}

func newClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar}
}

func (h *harness) do(c *http.Client, method, path, body string, header bool) (int, map[string]any) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if header {
		req.Header.Set("X-Badgarr", "1")
	}
	resp, err := c.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (h *harness) signIn(c *http.Client, email string) int {
	h.t.Helper()
	if st, _ := h.do(c, "POST", "/auth/email/start", `{"email":"`+email+`"}`, true); st != 200 {
		h.t.Fatalf("start sign-in: %d", st)
	}
	code := h.mail.code(email)
	if code == "" {
		return 0
	}
	st, _ := h.do(c, "POST", "/auth/email/verify", `{"email":"`+email+`","code":"`+code+`"}`, true)
	return st
}

func TestEmailSignInAndSignups(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	// A wrong code is refused.
	h.do(owner, "POST", "/auth/email/start", `{"email":"Owner@X.test"}`, true)
	if st, _ := h.do(owner, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"000000"}`, true); st != 401 && h.mail.code("owner@x.test") != "000000" {
		t.Fatalf("wrong code: status %d", st)
	}
	if st := h.signIn(owner, "owner@x.test"); st != 200 {
		t.Fatalf("first account sign-in: %d", st)
	}
	_, me := h.do(owner, "GET", "/api/me", "", false)
	u, _ := me["user"].(map[string]any)
	if u == nil || u["email"] != "owner@x.test" || u["isAdmin"] != true {
		t.Fatalf("me = %v", me)
	}
	// Sign-ups are closed: a stranger gets no code, an allowed address does.
	if st := h.signIn(newClient(), "stranger@x.test"); st != 0 {
		t.Fatalf("stranger got a code (status %d)", st)
	}
	friend := newClient()
	if st := h.signIn(friend, "friend@x.test"); st != 200 {
		t.Fatalf("allowed address: %d", st)
	}
	_, me = h.do(friend, "GET", "/api/me", "", false)
	if u, _ := me["user"].(map[string]any); u == nil || u["isAdmin"] != false {
		t.Fatalf("friend = %v", me)
	}
	// Sign out ends the session.
	h.do(friend, "POST", "/auth/logout", "", true)
	if _, me = h.do(friend, "GET", "/api/me", "", false); me["user"] != nil {
		t.Fatalf("still signed in after logout: %v", me)
	}
}

func TestCodeAttemptsAndRateLimit(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.do(c, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true)
	good := h.mail.code("owner@x.test")
	bad := "111111"
	if good == bad {
		bad = "222222"
	}
	for i := 0; i < codeAttempts; i++ {
		h.do(c, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"`+bad+`"}`, true)
	}
	if st, _ := h.do(c, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"`+good+`"}`, true); st != 401 {
		t.Fatalf("code still works after %d wrong guesses: %d", codeAttempts, st)
	}
	for i := 0; i < codesPerWindow-1; i++ {
		h.do(c, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true)
	}
	if st, _ := h.do(c, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true); st != 429 {
		t.Fatalf("code flood not limited: %d", st)
	}
}

func TestCSRFAndFavorites(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	if st, _ := h.do(c, "GET", "/api/favorites", "", false); st != 401 {
		t.Fatalf("favorites without sign-in: %d", st)
	}
	h.signIn(c, "owner@x.test")
	if st, _ := h.do(c, "POST", "/api/favorites", `{"pack":"https://a/p.json","on":true}`, false); st != 403 {
		t.Fatalf("POST without X-Badgarr: %d", st)
	}
	_, out := h.do(c, "POST", "/api/favorites", `{"pack":"https://a/p.json","on":true}`, true)
	if list, _ := out["favorites"].([]any); len(list) != 1 || list[0] != "https://a/p.json" {
		t.Fatalf("favorites = %v", out)
	}
	_, out = h.do(c, "POST", "/api/favorites", `{"pack":"https://a/p.json","on":false}`, true)
	if list, _ := out["favorites"].([]any); len(list) != 0 {
		t.Fatalf("after unstar = %v", out)
	}
}

func TestPackAndLiveTest(t *testing.T) {
	h := newHarness(t)
	anon := newClient()
	// Packs that are not in the catalog need a signed-in user.
	if st, _ := h.do(anon, "GET", "/api/pack?url="+url.QueryEscape(h.pack.URL+"/p.json"), "", false); st != 401 {
		t.Fatalf("anonymous custom pack: %d", st)
	}
	c := newClient()
	h.signIn(c, "owner@x.test")
	st, out := h.do(c, "GET", "/api/pack?url="+url.QueryEscape(h.pack.URL+"/p.json"), "", false)
	if st != 200 || len(out["filters"].([]any)) != 4 {
		t.Fatalf("pack: %d %v", st, out)
	}
	body := `{"url":"` + h.pack.URL + `/p.json","names":["Movie.2019.2160p.UHD.BluRay.DV.TrueHD-GRP","Show.S01E01.1080p.WEB-DL.HDR-GRP","Movie.2160p.DV.HDR10-GRP"]}`
	st, out = h.do(c, "POST", "/api/test", body, true)
	if st != 200 {
		t.Fatalf("test: %d %v", st, out)
	}
	got, _ := json.Marshal(out["matches"])
	// 4K+DV; 1080p (the disabled HDR badge never shows); 4K only (DV pattern excludes HDR10).
	if want := `[[0,2],[1],[0]]`; string(got) != want {
		t.Fatalf("matches = %s, want %s", got, want)
	}
	if out["kinds"] != nil {
		t.Errorf("kinds nobody asked for: %v", out["kinds"])
	}
	// With kinds, also which of Silo's badges the matches are: 1080p has no
	// image, so it is none.
	_, out = h.do(c, "POST", "/api/test", strings.Replace(body, `"names"`, `"kinds":true,"names"`, 1), true)
	if got, _ := json.Marshal(out["kinds"]); string(got) != `{"0":"resolution","2":"hdr"}` {
		t.Errorf("kinds = %s", got)
	}
}

func TestBadgeKinds(t *testing.T) {
	rows := []Row{
		{Targets: []string{"audio|Dolby Atmos"}, Candidates: []string{"audio_channels|7.1", "audio|Dolby Atmos"}},
		{Candidates: []string{"hdr|DV"}}, // another badge got the value
		{},                               // nothing Silo has a badge for
	}
	got := badgeKinds(rows, [][]int{{0, 2}, {1, 0, 7}})
	if want := map[int]string{0: "audio", 1: "hdr"}; !maps.Equal(got, want) {
		t.Errorf("kinds = %v, want %v", got, want)
	}
}

func TestPrivateAddressesBlocked(t *testing.T) {
	f := NewFetcher(false)
	if _, err := f.Get(context.Background(), "http://127.0.0.1:1/x.json", 1024); err != errPrivate {
		t.Fatalf("loopback fetch: %v", err)
	}
	for _, s := range []string{"10.0.0.1", "192.168.1.5", "172.16.0.1", "169.254.169.254", "100.100.1.1", "::1", "fd00::1", "0.0.0.0"} {
		if publicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as public", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "185.199.108.133", "2606:4700::1111"} {
		if !publicIP(netip.MustParseAddr(s)) {
			t.Errorf("%s counted as private", s)
		}
	}
}

func TestCleanURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/a/b/blob/main/badges.json": "https://raw.githubusercontent.com/a/b/main/badges.json",
		" https://x.com/p.json#frag ":                  "https://x.com/p.json",
		"https://raw.githubusercontent.com/a/b/main/x": "https://raw.githubusercontent.com/a/b/main/x",
	} {
		if got, err := cleanURL(in); err != nil || got != want {
			t.Errorf("cleanURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"ftp://x/y", "javascript:alert(1)", "https://user:pw@x.com/p.json", "/relative"} {
		if _, err := cleanURL(bad); err == nil {
			t.Errorf("cleanURL(%q) accepted", bad)
		}
	}
}

func TestParsePacksScript(t *testing.T) {
	cat, err := parsePacksScript([]byte(`window.NUVIO_PACKS = {"packs":[{"id":"a","name":"A","url":"https://x/a.json","badges":3,"groups":2}],"collections":[{"id":"c","name":"C"}]};`))
	if err != nil || len(cat.Packs) != 1 || cat.Packs[0].Groups != 2 || cat.Collections[0].Name != "C" {
		t.Fatalf("catalog = %+v, %v", cat, err)
	}
}
