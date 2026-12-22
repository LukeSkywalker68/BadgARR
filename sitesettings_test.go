package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// siteSave saves a group as an admin does; the answer's message, or its error.
func (h *harness) siteSave(c *http.Client, group string, fields map[string]any) (int, string) {
	h.t.Helper()
	b, _ := json.Marshal(fields)
	st, out := h.do(c, "PUT", "/api/site/"+group, string(b), true)
	if st == 200 {
		return st, fmt.Sprint(out["message"])
	}
	return st, fmt.Sprint(out["error"])
}

func (h *harness) siteGet(c *http.Client, group string) map[string]any {
	h.t.Helper()
	_, out := h.do(c, "GET", "/api/site", "", false)
	list, _ := out["groups"].([]any)
	for _, g := range list {
		if m := g.(map[string]any); m["id"] == group {
			return m
		}
	}
	h.t.Fatalf("no group %s in %v", group, out)
	return nil
}

func TestSiteSettingsAdminsOnly(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	for _, c := range []struct {
		who                *http.Client
		method, path, body string
		want               int
	}{
		{newClient(), "GET", "/api/site", "", 401},
		{friend, "GET", "/api/site", "", 403},
		{friend, "PUT", "/api/site/address", `{"url":"https://evil.example"}`, 403},
		{friend, "DELETE", "/api/site/address", "", 403},
		{friend, "POST", "/api/site/address/test", "", 403},
		{owner, "PUT", "/api/site/nope", `{}`, 404},
		{owner, "DELETE", "/api/site/nope", "", 404},
		{owner, "POST", "/api/site/nope/test", "", 404},
		{owner, "PUT", "/api/site/address", `{"url":`, 400},
		{owner, "PUT", "/api/site/address", `{"url":""}`, 422},
		{owner, "PUT", "/api/site/address", `{"url":"https://a.example/\nx"}`, 422},
		{owner, "PUT", "/api/site/address", `{"url":"` + strings.Repeat("a", 1100) + `"}`, 422},
	} {
		if st, out := h.do(c.who, c.method, c.path, c.body, true); st != c.want {
			t.Errorf("%s %s %.40s: %d %v, want %d", c.method, c.path, c.body, st, out, c.want)
		}
	}
	if h.app.site.inUse.Load() != nil {
		t.Error("a refused change was used")
	}
	if _, out := h.do(owner, "POST", "/api/site/google/test", "", true); out["ok"] != false || out["message"] != "Google is not set up." {
		t.Errorf("testing what is not set up: %v", out)
	}
}

// The address saved on the website is used at once for links, the sign-in
// callbacks and the plug-in, which hears it although its profile did not
// change; it stays after a restart, and removing it goes back to Docker's.
func TestSiteAddress(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, srv := h.do(c, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	st, etag, first := syncGet(t, link, "")
	if st != 200 || first["url"] != "http://localhost:7979" {
		t.Fatalf("sync: %d %v", st, first)
	}
	if st, _, _ := syncGet(t, link, etag); st != 304 {
		t.Fatalf("nothing changed: %d", st)
	}
	if g := h.siteGet(c, "address"); g["from"] != "docker" || g["docker"] != true || g["fields"].(map[string]any)["url"] != "http://localhost:7979" {
		t.Errorf("Docker's address: %v", g)
	}

	if st, msg := h.siteSave(c, "address", map[string]any{"url": " badges.example.com/ "}); st != 200 || !strings.Contains(msg, "https://badges.example.com.") {
		t.Fatalf("save: %d %s", st, msg)
	}
	if st, etag2, p := syncGet(t, link, etag); st != 200 || etag2 != etag || p["url"] != "https://badges.example.com" {
		t.Errorf("the plug-in does not hear the new address: %d %v", st, p["url"])
	}
	if st, _, _ := syncGet(t, link, etag); st != 304 {
		t.Errorf("the plug-in hears it again: %d", st)
	}
	if g := h.siteGet(c, "google"); g["callback"] != "https://badges.example.com/auth/google/callback" {
		t.Errorf("callback: %v", g["callback"])
	}
	again := NewApp(h.app.cfg, h.app.store) // a restart
	if got := urlText(again.conf().BaseURL); got != "https://badges.example.com" || !again.siteSaved("address") {
		t.Errorf("after a restart: %q", got)
	}
	if got := urlText(h.app.cfg.BaseURL); got != "http://localhost:7979" {
		t.Errorf("Docker's own setting changed: %q", got)
	}

	st, out := h.do(c, "DELETE", "/api/site/address", "", true)
	if st != 200 || !strings.Contains(fmt.Sprint(out["message"]), "uses Docker's settings again") || h.app.base(httptest.NewRequest("GET", "/", nil)) != "http://localhost:7979" {
		t.Errorf("remove: %d %v", st, out)
	}
	if h.app.site.inUse.Load() != nil {
		t.Error("the website's settings are still in use")
	}
}

func TestSiteAddressParsing(t *testing.T) {
	for raw, want := range map[string]string{
		"https://badges.example.com": "https://badges.example.com", "badges.example.com": "https://badges.example.com",
		"silo:8080": "http://silo:8080", "192.168.1.4:7979": "http://192.168.1.4:7979", "https://example.com/badgarr/": "https://example.com/badgarr",
	} {
		if u, err := siteAddress("it", raw); err != nil || u.String() != want {
			t.Errorf("%s: %v %v", raw, u, err)
		}
	}
	for _, raw := range []string{"", "ftp://x.example", "https://user:pw@x.example", "https://x.example/?a=1", "https://x.example/#a", "https://", "https://x y.example",
		"http://169.254.169.254", "169.254.169.254:80", "http://[fe80::1]:80", "http://[::ffff:169.254.169.254]", "http://metadata.google.internal"} {
		if u, err := siteAddress("it", raw); err == nil {
			t.Errorf("%s was accepted: %v", raw, u)
		}
	}
}

// The mail server is saved only when it takes a test email, its password
// never comes back, and a kept password never goes to another server.
func TestSiteEmail(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	relay, got := fakeRelay(t, false)
	host, port, _ := net.SplitHostPort(relay)
	n, _ := strconv.Atoi(port)

	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	for name, f := range map[string]map[string]any{
		"no server":        {"from": "badgarr@x.test"},
		"port in the name": {"host": relay, "from": "badgarr@x.test"},
		"link-local":       {"host": "169.254.169.254", "from": "badgarr@x.test"},
		"bad port":         {"host": host, "port": 70000, "from": "badgarr@x.test"},
		"no from":          {"host": host, "port": n},
		"header":           {"host": host, "port": n, "from": "a@x.test\r\nBcc: b@x.test"},
		"no password":      {"host": host, "port": n, "user": "me", "from": "badgarr@x.test"},
		"dead server":      {"host": host, "port": dead, "from": "badgarr@x.test"},
	} {
		if st, msg := h.siteSave(c, "smtp", f); st != 422 {
			t.Errorf("%s: %d %s", name, st, msg)
		}
	}
	if h.app.conf().HasSMTP() || len(got()) != 0 {
		t.Fatalf("a refused mail server is used: %v", got())
	}

	st, msg := h.siteSave(c, "smtp", map[string]any{"host": host, "port": n, "from": "BadgARR@x.test"})
	if st != 200 || !strings.Contains(msg, "owner@x.test") || !strings.Contains(strings.Join(got(), " "), "DATA") {
		t.Fatalf("save: %d %s, relay %v", st, msg, got())
	}
	if m, ok := h.app.mail().(smtpMailer); !ok || m.cfg.SMTPFrom != "badgarr@x.test" {
		t.Fatalf("mailer: %T", h.app.mail())
	}
	if _, me := h.do(c, "GET", "/api/me", "", false); me["emailByLog"] != false {
		t.Error("the page still says codes go to the log")
	}
	before := len(got())
	if st, _ := h.do(newClient(), "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true); st != 200 || len(got()) == before {
		t.Errorf("a sign-in code did not go to the saved server: %d", st)
	}
	if _, out := h.do(c, "POST", "/api/site/smtp/test", "", true); out["ok"] != true {
		t.Errorf("test: %v", out)
	}

	// The password: kept for the same server and user, asked for again else.
	cfg := *h.app.cfg
	cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPFrom = "smtp.example.com", 587, "me", "hunter2", "me@x.test"
	g, _ := siteGroupByID("smtp")
	was := g.read(&cfg)
	for name, change := range map[string]func(f *siteFields){
		"host": func(f *siteFields) { f.Host = "evil.example" }, "port": func(f *siteFields) { f.Port = 25 },
		"user": func(f *siteFields) { f.User = "you" }, "plaintext": func(f *siteFields) { f.Plaintext = true },
	} {
		now := was
		if change(&now); g.sameTarget(was, now) {
			t.Errorf("the password is kept after a change of %s", name)
		}
	}
	now := was
	if now.From = "other@x.test"; !g.sameTarget(was, now) {
		t.Error("a new sender asks for the password")
	}
	h.app.cfg.SMTPHost, h.app.cfg.SMTPPort, h.app.cfg.SMTPUser, h.app.cfg.SMTPPass, h.app.cfg.SMTPFrom = cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUser, cfg.SMTPPass, cfg.SMTPFrom
	h.do(c, "DELETE", "/api/site/smtp", "", true)
	s := h.siteGet(c, "smtp")
	if s["from"] != "docker" || s["secretSet"] != true || strings.Contains(fmt.Sprint(s), "hunter2") {
		t.Errorf("Docker's mail server on the page: %v", s)
	}
	if st, msg := h.siteSave(c, "smtp", map[string]any{"host": host, "port": n, "user": "me", "from": "me@x.test"}); st != 422 || !strings.Contains(msg, "again") {
		t.Errorf("Docker's password would go to another server: %d %s", st, msg)
	}
}

// Docker's mailer keeps its server but signs with the address in use.
func TestSiteMailerKeepsDocker(t *testing.T) {
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	a := NewApp(&Config{SMTPHost: "mail.example.test", SMTPFrom: "a@x.test"}, store)
	store.SetAppSetting(ctx, "site.address", `{"url":"https://badges.example.com"}`)
	a.loadSite(ctx)
	if m := a.mail().(smtpMailer); m.cfg.SMTPHost != "mail.example.test" || signature(m.cfg) != "Badgarr — https://badges.example.com" {
		t.Errorf("mailer: %+v", m.cfg)
	}
	// Settings that do not read are left out.
	store.SetAppSetting(ctx, "site.address", `{"url":"ftp://x"}`)
	store.SetAppSetting(ctx, "site.silo", `not json`)
	store.SetAppSetting(ctx, "site.github", `{"clientId":"id","secret":"s"}`)
	a.loadSite(ctx)
	if c := a.conf(); c.BaseURL != nil || c.SiloURL != nil || !c.HasGitHub() || a.siteSaved("address") {
		t.Errorf("bad saved settings: %+v", c)
	}
}

func TestSiteGoogleAndGitHub(t *testing.T) {
	f := newFakeOAuth(t)
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	for _, p := range []string{"google", "github"} {
		id, secret := fakeClients[p][0], fakeClients[p][1]
		if st, msg := h.siteSave(owner, p, map[string]any{"clientId": id, "secret": "wrong"}); st != 422 || !strings.Contains(msg, "does not accept the client ID and secret") {
			t.Errorf("%s with a wrong secret: %d %s", p, st, msg)
		}
		if st, msg := h.siteSave(owner, p, map[string]any{"clientId": id}); st != 422 || !strings.Contains(msg, "secret") {
			t.Errorf("%s without a secret: %d %s", p, st, msg)
		}
		if st, _ := h.siteSave(owner, p, map[string]any{"clientId": "a b", "secret": "x"}); st != 422 {
			t.Errorf("%s with a bad client id: %d", p, st)
		}
		if st, msg := h.siteSave(owner, p, map[string]any{"clientId": id, "secret": secret}); st != 200 {
			t.Fatalf("%s: %d %s", p, st, msg)
		}
		if g := h.siteGet(owner, p); g["from"] != "badgarr" || g["secretSet"] != true || strings.Contains(fmt.Sprint(g), secret) {
			t.Errorf("%s on the page: %v", p, g)
		}
		// The same client keeps its secret; another needs its own.
		if st, msg := h.siteSave(owner, p, map[string]any{"clientId": id}); st != 200 {
			t.Errorf("%s saved again: %d %s", p, st, msg)
		}
		if st, _ := h.siteSave(owner, p, map[string]any{"clientId": "x" + id}); st != 422 {
			t.Errorf("%s: another client keeps the secret: %d", p, st)
		}
	}
	_, me := h.do(newClient(), "GET", "/api/me", "", false)
	if si := me["signIn"].(map[string]any); si["google"] != true || si["github"] != true {
		t.Errorf("sign-in page: %v", si)
	}
	h.app.cfg.BaseURL = nil
	h.app.loadSite(t.Context())
	f.set(func(f *fakeOAuth) {
		f.googleUser = map[string]any{"sub": "g-1", "email": "friend@x.test", "email_verified": true}
	})
	if msg := signInError(t, h.oauthSignIn(f, browser(), "google")); msg != "" {
		t.Errorf("signing in with the saved Google client: %s", msg)
	}
	f.set(func(f *fakeOAuth) { f.tokenDown = true })
	if _, out := h.do(owner, "POST", "/api/site/google/test", "", true); out["ok"] != false {
		t.Errorf("Google down: %v", out)
	}
}

func TestSiteOIDC(t *testing.T) {
	idp := newFakeIdP(t)
	h := newHarness(t)
	h.app.cfg.BaseURL = nil
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	good := func() map[string]any {
		return map[string]any{"issuer": idp.srv.URL, "clientId": "bg", "secret": "s3cret", "name": "Authentik"}
	}
	for name, f := range map[string]func(m map[string]any){
		"no issuer":        func(m map[string]any) { m["issuer"] = "" },
		"plain http":       func(m map[string]any) { m["issuer"] = "http://sso.example.com" },
		"not there":        func(m map[string]any) { m["issuer"] = "http://127.0.0.1:1" },
		"no client":        func(m map[string]any) { m["clientId"] = "" },
		"no secret":        func(m map[string]any) { m["secret"] = "" },
		"wrong secret":     func(m map[string]any) { m["secret"] = "nope" },
		"without openid":   func(m map[string]any) { m["scopes"] = "email" },
		"a very long name": func(m map[string]any) { m["name"] = strings.Repeat("n", 41) },
	} {
		m := good()
		f(m)
		if st, msg := h.siteSave(owner, "oidc", m); st != 422 {
			t.Errorf("%s: %d %s", name, st, msg)
		}
	}
	if h.app.conf().HasOIDC() {
		t.Fatal("refused single sign-on settings are used")
	}
	if st, msg := h.siteSave(owner, "oidc", good()); st != 200 {
		t.Fatalf("save: %d %s", st, msg)
	}
	g := h.siteGet(owner, "oidc")
	if fl := g["fields"].(map[string]any); g["callback"] != h.srv.URL+"/auth/oidc/callback" || fl["scopes"] != "openid email profile" || fl["secret"] != nil || g["secretSet"] != true {
		t.Errorf("on the page: %v", g)
	}
	idp.setClaims(map[string]any{"sub": "u-1", "email": "friend@x.test", "email_verified": true})
	if msg := signInError(t, h.oidcSignIn(idp, browser())); msg != "" {
		t.Errorf("sign-in: %s", msg)
	}
	// A public client drops the secret; another provider is asked anew and
	// never gets the first one's secret.
	other := newFakeIdP(t)
	m := good()
	m["issuer"], m["secret"] = other.srv.URL, ""
	if st, msg := h.siteSave(owner, "oidc", m); st != 422 || !strings.Contains(msg, "again") {
		t.Errorf("another provider gets the secret: %d %s", st, msg)
	}
	m["secret"] = "s3cret"
	if st, msg := h.siteSave(owner, "oidc", m); st != 200 {
		t.Fatalf("another provider: %d %s", st, msg)
	}
	if p, err := h.app.provider(t.Context(), "oidc"); err != nil || p.ident != "oidc:"+other.srv.URL || p.tokenURL != other.srv.URL+"/token" {
		t.Errorf("the first provider is still used: %+v %v", p, err)
	}
	trial := *h.app.cfg
	if err := applyOIDC(&trial, siteFields{Issuer: "sso.example.com", ClientID: "bg", Secret: "x", NoSecret: true}); err != nil || trial.OIDCSecret != "" || trial.OIDCName != "single sign-on" {
		t.Errorf("a public client: %v %q", err, trial.OIDCSecret)
	}
}

// Silo's address opens the Silo proxy without a restart, a new one is used
// at once, and removing it closes the port.
func TestSiteSiloProxy(t *testing.T) {
	silo := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2/system/info" {
				io.WriteString(w, `{"server_version":"1","api_major":2}`)
				return
			}
			io.WriteString(w, name)
		}))
		t.Cleanup(s.Close)
		return s
	}
	one, two := silo("one"), silo("two")
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.app.cfg.SiloProxyListen = freeAddr(t)
	h.app.siloListen.errc = make(chan error, 1)
	proxied := func() string {
		cl := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
		resp, err := cl.Get("http://" + h.app.cfg.SiloProxyListen + "/x")
		if err != nil {
			return "closed"
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	for _, bad := range []string{"", "http://silo.example.com", "http://127.0.0.1:1", "http://169.254.169.254"} {
		if st, msg := h.siteSave(c, "silo", map[string]any{"url": bad}); st != 422 {
			t.Errorf("%q: %d %s", bad, st, msg)
		}
	}
	if got := proxied(); got != "closed" {
		t.Fatalf("the proxy runs without an address: %s", got)
	}
	if st, msg := h.siteSave(c, "silo", map[string]any{"url": one.URL, "playerUrl": "silo.example.com"}); st != 200 || !strings.Contains(msg, "Silo answered.") {
		t.Fatalf("save: %d %s", st, msg)
	}
	if got := proxied(); got != "one" {
		t.Errorf("proxy: %s", got)
	}
	if got := h.app.proxyAddress(httptest.NewRequest("GET", "/", nil)); got != "https://silo.example.com" {
		t.Errorf("the web player's address: %s", got)
	}
	if st, msg := h.siteSave(c, "silo", map[string]any{"url": "http://" + h.app.cfg.SiloProxyListen}); st != 422 || !strings.Contains(msg, "own Silo proxy") {
		t.Errorf("the proxy as Silo: %d %s", st, msg)
	}
	h.siteSave(c, "silo", map[string]any{"url": two.URL})
	if got := proxied(); got != "two" {
		t.Errorf("after a new address: %s", got)
	}
	if st, msg := h.siteSave(c, "silo", map[string]any{"url": h.pack.URL}); st != 200 || !strings.Contains(msg, "not like Silo") {
		t.Errorf("something else: %d %s", st, msg)
	}
	if _, out := h.do(c, "POST", "/api/site/silo/test", "", true); out["ok"] != true || out["warn"] != true {
		t.Errorf("something else, tested: %v", out)
	}
	h.do(c, "DELETE", "/api/site/silo", "", true)
	if got := proxied(); got != "closed" {
		t.Errorf("after removing it: %s", got)
	}

	// A port another program uses is said, and stops nothing.
	ln, err := net.Listen("tcp", h.app.cfg.SiloProxyListen)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if st, msg := h.siteSave(c, "silo", map[string]any{"url": one.URL}); st != 200 || !strings.Contains(msg, "could not start") {
		t.Errorf("a port in use: %d %s", st, msg)
	}
	h.app.stopSiloProxy(t.Context())
}

// Only an address typed on the website is kept off link-local addresses,
// also when a name leads there.
func TestSiloTransportGuard(t *testing.T) {
	for guarded, want := range map[bool]bool{true: true, false: false} {
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://169.254.1.1:9/", nil)
		_, err := (&http.Client{Transport: siloTransport(func() bool { return guarded })}).Do(req)
		cancel()
		if err == nil || strings.Contains(err.Error(), "link-local") != want {
			t.Errorf("guarded %v: %v", guarded, err)
		}
	}
}

func TestSettingsReset(t *testing.T) {
	h := newHarness(t)
	ctx := t.Context()
	h.app.store.SetAppSetting(ctx, "site.address", `{"url":"https://wrong.example"}`)
	h.app.store.SetAppSetting(ctx, "site.github", `{"clientId":"id","secret":"s"}`)
	t.Setenv("BADGARR_DATA", h.app.store.dir)
	if err := settingsResetCommand([]string{"nope"}); err == nil || !strings.Contains(err.Error(), "address, silo, smtp") {
		t.Errorf("an unknown setting: %v", err)
	}
	if err := settingsResetCommand([]string{"address"}); err != nil {
		t.Fatal(err)
	}
	h.app.loadSite(ctx)
	if h.app.siteSaved("address") || !h.app.siteSaved("github") {
		t.Error("the wrong settings were reset")
	}
	if err := settingsResetCommand(nil); err != nil {
		t.Fatal(err)
	}
	if h.app.loadSite(ctx); h.app.site.inUse.Load() != nil {
		t.Error("settings are left")
	}
	if err := settingsResetCommand(nil); err != nil {
		t.Errorf("nothing to reset: %v", err)
	}
}

// A restore brings back the settings the backup has.
func TestRestoreBringsSiteSettings(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.siteSave(c, "address", map[string]any{"url": "https://one.example"})
	b, err := h.app.store.makeBackup(t.Context(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	h.siteSave(c, "address", map[string]any{"url": "https://two.example"})
	if st, out := h.do(c, "POST", "/api/backups/"+b.Name+"/restore", "", true); st != 200 {
		t.Fatalf("restore: %d %v", st, out)
	}
	if got := urlText(h.app.conf().BaseURL); got != "https://one.example" {
		t.Errorf("after the restore: %s", got)
	}
}
