package main

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestBaseFromRequest(t *testing.T) {
	a := &App{cfg: &Config{Listen: ":7979"}}
	req := func(host, peer string, header ...string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host, r.RemoteAddr = host, peer
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		return r
	}
	proxied := []string{"X-Forwarded-Proto", "https", "X-Forwarded-Host", "badges.example.com"}
	cases := []struct {
		name string
		r    *http.Request
		want string
	}{
		{"opened by IP and port", req("192.168.1.10:7979", "192.168.1.20:50000"), "http://192.168.1.10:7979"},
		{"opened by name", req("badgarr.lan:7979", "203.0.113.7:50000"), "http://badgarr.lan:7979"},
		{"IPv6", req("[fd00::10]:7979", "[fd00::20]:50000"), "http://[fd00::10]:7979"},
		{"proxy on the Docker network", req("badgarr:7979", "172.18.0.5:40000", proxied...), "https://badges.example.com"},
		{"proxy that keeps the Host", req("badges.example.com", "127.0.0.1:40000", "X-Forwarded-Proto", "https, http"), "https://badges.example.com"},
		{"forwarded headers from the internet are ignored", req("203.0.113.1:7979", "198.51.100.9:50000", proxied...), "http://203.0.113.1:7979"},
		{"a made-up forwarded host is ignored", req("192.168.1.10:7979", "10.0.0.2:40000", "X-Forwarded-Host", "evil.example/x@y"), "http://192.168.1.10:7979"},
		{"a made-up Host is not used", req("evil.example/phish?", "192.168.1.20:50000"), "http://localhost:7979"},
		{"a user name in Host is not used", req("me@evil.example", "192.168.1.20:50000"), "http://localhost:7979"},
		{"no Host at all", req("", "192.168.1.20:50000"), "http://localhost:7979"},
		{"a bad port", req("host:http", "192.168.1.20:50000"), "http://localhost:7979"},
	}
	for _, c := range cases {
		if got := a.base(c.r); got != c.want {
			t.Errorf("%s: base = %q, want %q", c.name, got, c.want)
		}
	}
	r := req("badges.example.com", "198.51.100.9:50000")
	r.TLS = &tls.ConnectionState{}
	if got := a.base(r); got != "https://badges.example.com" || !a.secure(r) {
		t.Errorf("TLS: base = %q, secure = %v", got, a.secure(r))
	}
	// A trusted-proxy list narrows who may set the forwarded headers.
	a.cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}
	if got := a.base(req("badgarr:7979", "172.18.0.5:40000", proxied...)); got != "http://badgarr:7979" {
		t.Errorf("proxy outside BADGARR_TRUSTED_PROXIES believed: %q", got)
	}
	if got := a.base(req("badgarr:7979", "10.9.1.1:40000", proxied...)); got != "https://badges.example.com" {
		t.Errorf("proxy in BADGARR_TRUSTED_PROXIES not believed: %q", got)
	}
	// A fixed BADGARR_BASE_URL wins over everything.
	a.cfg.BaseURL, _ = url.Parse("https://fixed.example.com")
	if got := a.base(req("192.168.1.10:7979", "10.9.1.1:40000", proxied...)); got != "https://fixed.example.com" {
		t.Errorf("fixed address: %q", got)
	}
}

func TestLinksWithoutBaseURL(t *testing.T) {
	t.Setenv("BADGARR_BASE_URL", "")
	if c, err := LoadConfig(); err != nil || c.BaseURL != nil {
		t.Fatalf("unset BADGARR_BASE_URL: %v %v", c, err)
	}
	if got := signature(&Config{}); got != "Badgarr" {
		t.Errorf("email without a fixed address names one: %q", got)
	}

	h := newHarness(t)
	h.app.cfg.BaseURL = nil
	base := h.srv.URL // http://127.0.0.1:port, as the test client opened it
	owner := newClient()
	if st := h.signIn(owner, "owner@x.test"); st != 200 {
		t.Fatalf("sign-in: %d", st)
	}
	st, srv := h.do(owner, "POST", "/api/servers", `{"name":"Den"}`, true)
	link, _ := srv["link"].(string)
	if st != 200 && st != 201 || !strings.HasPrefix(link, base+"/sync/") {
		t.Fatalf("new server link = %q (status %d), want it on %s", link, st, base)
	}
	if _, list := h.do(owner, "GET", "/api/servers", "", false); list["secure"] != false {
		t.Errorf("plain http reported as secure: %v", list["secure"])
	}
	resp, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var p SyncPayload
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil || p.URL != base {
		t.Fatalf("sync payload url = %q (%v), want %q", p.URL, err, base)
	}
	_, start := h.do(newClient(), "POST", "/pair/start", `{"name":"Den"}`, false)
	if v, _ := start["verifyUrl"].(string); !strings.HasPrefix(v, base+"/#/pair?code=") {
		t.Fatalf("pairing page = %q, want it on %s", v, base)
	}
}
