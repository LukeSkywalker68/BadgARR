package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const siloPage = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Silo</title><script type="module" src="/assets/app.js"></script></head><body><header>Silo</header></body></html>`
const siloCSP = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'"

// fakeSilo answers like Silo's web server and remembers what it was sent.
type fakeSilo struct {
	mu       sync.Mutex
	host     string
	encoding string
	forward  string
}

func (f *fakeSilo) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.host, f.encoding, f.forward = r.Host, r.Header.Get("Accept-Encoding"), r.Header.Get("X-Forwarded-For")
		f.mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/me":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"<head>not a page</head>"}`)
		case "/gz":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = io.WriteString(zw, siloPage)
			_ = zw.Close()
		case "/big":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><head></head><body>"+strings.Repeat("x", maxProxyPage)+"</body></html>")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", siloCSP)
			w.Header().Set("ETag", `"silo"`)
			_, _ = io.WriteString(w, siloPage)
		}
	})
}

func getPage(t *testing.T, url string, page bool) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if page {
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		req.Header.Set("Sec-Fetch-Dest", "document")
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultTransport.RoundTrip(req) // no automatic gzip handling
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r io.Reader = resp.Body
	// BadgARR's own scripts come gzipped; Silo's pages as Silo sent them.
	if resp.Header.Get("Content-Encoding") == "gzip" && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	}
	body, _ := io.ReadAll(r)
	return resp, string(body)
}

func TestWithScripts(t *testing.T) {
	tags := `<script src="` + proxySettingsPath + `"></script><script src="` + proxyUserscriptPath + `"></script>`
	for in, want := range map[string]string{
		`<html><head><title>x</title></head></html>`:           `<html><head>` + tags + `<title>x</title></head></html>`,
		`<HTML><HEAD lang="en"><title>x</title></HEAD></HTML>`: `<HTML><HEAD lang="en">` + tags + `<title>x</title></HEAD></HTML>`,
		`<html><header>a</header><head><b></head></html>`:      `<html><header>a</header><head>` + tags + `<b></head></html>`,
		`<html><body>no head</body></html>`:                    `<html><body>no head</body></html>`,
		`<head`:                                                `<head`,
	} {
		if got := string(withScripts([]byte(in), []byte(tags))); got != want {
			t.Errorf("withScripts(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestSiloProxy(t *testing.T) {
	h := newHarness(t)
	silo := &fakeSilo{}
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	scripts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/silo-rating-icons.user.js" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, "// ==UserScript==\n// @name Silo Rating Icons\n// ==/UserScript==\nconsole.log('rating icons');\n")
	}))
	defer scripts.Close()
	old := userscriptURL
	userscriptURL = scripts.URL + "/silo-rating-icons.user.js"
	defer func() { userscriptURL = old }()
	h.app.cfg.SiloURL, _ = url.Parse(siloSrv.URL)
	h.app.cfg.SiloProxyListen = ":7980"
	proxy := httptest.NewServer(h.app.SiloProxy())
	defer proxy.Close()
	proxyHost := strings.TrimPrefix(proxy.URL, "http://")

	// Silo's page gets the two scripts first in <head>, with Silo's own
	// security headers kept.
	// The userscript's address names its commit; the settings' has no
	// version until an admin saves some.
	resp, body := getPage(t, proxy.URL+"/movies/42", true)
	if resp.StatusCode != 200 || !strings.Contains(body, `<head><script src="/__badgarr/rating-icons-settings.js"></script><script src="/__badgarr/silo-rating-icons.js?v=`+userscriptVersion()+`"></script><meta charset`) {
		t.Fatalf("page: %d %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Content-Security-Policy") != siloCSP || resp.Header.Get("ETag") != "" || resp.ContentLength != int64(len(body)) ||
		resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("headers: %v (length %d of %d)", resp.Header, resp.ContentLength, len(body))
	}
	silo.mu.Lock()
	if silo.host != proxyHost || silo.forward == "" {
		t.Errorf("Silo was sent host %q (want %q), X-Forwarded-For %q", silo.host, proxyHost, silo.forward)
	}
	silo.mu.Unlock()

	// Everything else passes through as Silo sent it.
	resp, body = getPage(t, proxy.URL+"/api/v2/me", false)
	if body != `{"name":"<head>not a page</head>"}` || resp.Header.Get("Content-Type") != "application/json" {
		t.Errorf("api: %s", body)
	}
	silo.mu.Lock()
	if silo.encoding != "gzip" {
		t.Errorf("an API request lost its Accept-Encoding: %q", silo.encoding)
	}
	silo.mu.Unlock()
	// A page Silo compresses still gets the scripts (the proxy unpacks it)...
	resp, body = getPage(t, proxy.URL+"/gz", true)
	if resp.Header.Get("Content-Encoding") != "" || !strings.Contains(body, "<head><script src=\"/__badgarr/") {
		t.Errorf("compressed page: %v %s", resp.Header, body)
	}
	// ...while other compressed responses pass through as they are.
	resp, body = getPage(t, proxy.URL+"/gz", false)
	zr, err := gzip.NewReader(strings.NewReader(body))
	if err != nil || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("a compressed response was changed: %v", err)
	}
	if plain, _ := io.ReadAll(zr); string(plain) != siloPage {
		t.Errorf("compressed response: %s", plain)
	}
	if _, body = getPage(t, proxy.URL+"/big", true); strings.Contains(body, "__badgarr") || len(body) < maxProxyPage {
		t.Errorf("a page over the limit was changed or cut (%d bytes)", len(body))
	}

	// The settings script: nothing until an admin saves rating icons.
	_, js := getPage(t, proxy.URL+proxySettingsPath, false)
	if !strings.Contains(js, "no rating icons saved yet") {
		t.Errorf("settings before saving: %s", js)
	}
	owner, member := newClient(), newClient()
	h.signIn(owner, "owner@x.test") // the first account is the admin
	h.signIn(member, "friend@x.test")
	if st, _ := h.do(member, "PUT", "/api/rating-icons", `{"icons":{"scale":3,"posters":false}}`, true); st != 200 {
		t.Fatalf("member save: %d", st)
	}
	if _, js = getPage(t, proxy.URL+proxySettingsPath, false); !strings.Contains(js, "no rating icons saved yet") {
		t.Errorf("a member's icons reached the proxy: %s", js)
	}
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"scale":2,"posters":false,"modes":{"tvdb":"hide"},"top250":true}}`, true); st != 200 {
		t.Fatalf("owner save: %d", st)
	}
	resp, js = getPage(t, proxy.URL+proxySettingsPath, false)
	for _, want := range []string{`"silo-rating-icons:settings"`, `"scale":2`, `"tvdb":"hide"`, `"top250":true`} {
		if !strings.Contains(js, want) {
			t.Errorf("settings script lacks %s: %s", want, js)
		}
	}
	// At its plain address it is checked on every use...
	if resp.Header.Get("Cache-Control") != "private, no-cache" || resp.Header.Get("ETag") == "" || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("settings headers: %v", resp.Header)
	}
	// ...while Silo's page names its version, which the browser keeps for
	// good: a page load asks nothing more, and a save changes the address.
	versioned := regexp.MustCompile(`<script src="(/__badgarr/rating-icons-settings\.js\?v=[0-9a-f]{24})">`)
	_, body = getPage(t, proxy.URL+"/movies/42", true)
	m := versioned.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no versioned settings script: %s", body)
	}
	resp, js2 := getPage(t, proxy.URL+m[1], false)
	if js2 != js || resp.Header.Get("Cache-Control") != "private, max-age=31536000, immutable" || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("versioned settings: %v", resp.Header)
	}
	// It names the age rating marks' files, which the proxy serves, and
	// carries none of them.
	if !strings.Contains(js, `"src":"/__badgarr/age-marks/mpa/pg-13.svg?v=`) || len(js) > 300<<10 {
		t.Errorf("settings script: %d KB", len(js)>>10)
	}
	name, f, _ := ageMarkFile("mpa", "pg-13")
	if resp, body := getPage(t, proxy.URL+proxyMarksPath+name+"?v="+f.version, false); resp.StatusCode != 200 || body != string(f.body) ||
		resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("a mark through the proxy: %d %v", resp.StatusCode, resp.Header)
	}
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"scale":2.5,"posters":false}}`, true); st != 200 {
		t.Fatalf("owner save: %d", st)
	}
	if _, body = getPage(t, proxy.URL+"/movies/42", true); versioned.FindStringSubmatch(body) == nil || versioned.FindStringSubmatch(body)[1] == m[1] {
		t.Errorf("a save kept the settings' address: %s", body)
	}

	// The Rating Icons page tells each user the proxy's address and whose icons it shows.
	_, got := h.do(owner, "GET", "/api/rating-icons", "", false)
	if got["proxy"] != "http://localhost:7980" || got["proxyMine"] != true {
		t.Errorf("owner: proxy %v, mine %v", got["proxy"], got["proxyMine"])
	}
	if _, got = h.do(member, "GET", "/api/rating-icons", "", false); got["proxyMine"] != false {
		t.Errorf("member: mine %v", got["proxyMine"])
	}
	h.app.cfg.SiloProxyURL, _ = url.Parse("https://silo.example.com")
	if _, got = h.do(owner, "GET", "/api/rating-icons", "", false); got["proxy"] != "https://silo.example.com" {
		t.Errorf("set address: %v", got["proxy"])
	}

	// The userscript, downloaded once; a failed download is not retried at once.
	resp, js = getPage(t, proxy.URL+proxyUserscriptPath, false)
	if resp.StatusCode != 200 || !strings.Contains(js, "console.log('rating icons')") || resp.Header.Get("Cache-Control") != "public, max-age=3600" {
		t.Errorf("userscript: %d %s %v", resp.StatusCode, js, resp.Header)
	}
	// It comes with its copyright and licence, which the file names only.
	if !strings.HasPrefix(js, "/*!\n * Silo Rating Icons (https://github.com/jonatronnn/silo-rating-icons)") || !strings.Contains(js, " * Copyright (c) 2026 jonatronnn\n") ||
		!strings.Contains(js, " * Permission is hereby granted") || strings.Index(js, " */\n") > strings.Index(js, "// ==UserScript==") {
		t.Errorf("userscript notice: %.400s", js)
	}
	if resp, _ = getPage(t, proxy.URL+proxyUserscriptPath+"?v="+userscriptVersion(), false); resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("versioned userscript: %v", resp.Header)
	}
	fresh := &userscriptCache{http: http.DefaultClient}
	userscriptURL = scripts.URL + "/missing.user.js"
	if _, err := fresh.get(t.Context()); err == nil {
		t.Error("a missing userscript was accepted")
	}
	userscriptURL = scripts.URL + "/silo-rating-icons.user.js"
	if _, err := fresh.get(t.Context()); err == nil || !strings.Contains(err.Error(), "tries again in a minute") {
		t.Errorf("retried at once: %v", err)
	}

	// Silo down: a clear error.
	siloSrv.Close()
	if resp, body = getPage(t, proxy.URL+"/", true); resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "BADGARR_SILO_URL") {
		t.Errorf("Silo down: %d %s", resp.StatusCode, body)
	}
}

// A visitor who leaves while the userscript downloads does not stop it: the
// next page has the icons at once, not after a minute.
func TestUserscriptVisitorLeaves(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	var downloads atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if downloads.Add(1) == 1 {
			close(started)
			<-finish
		}
		_, _ = io.WriteString(w, "// ==UserScript==\n// ==/UserScript==\n")
	}))
	defer source.Close()
	old := userscriptURL
	userscriptURL = source.URL + "/silo-rating-icons.user.js"
	defer func() { userscriptURL = old }()

	cache := &userscriptCache{http: http.DefaultClient}
	visitor, leave := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() {
		_, err := cache.get(visitor)
		first <- err
	}()
	<-started
	leave()
	time.Sleep(50 * time.Millisecond) // a request that heeds the visitor ends here
	close(finish)
	if err := <-first; err != nil {
		t.Errorf("the download stopped with its visitor: %v", err)
	}
	if body, err := cache.get(t.Context()); err != nil || !strings.Contains(string(body), "==UserScript==") {
		t.Errorf("the next page: %q %v", body, err)
	}
	if n := downloads.Load(); n != 1 {
		t.Errorf("downloaded %d times", n)
	}
}

// When BadgARR cannot download the userscript or read the rating icons,
// the proxy says so in a script the browser never keeps, and Silo's page
// still loads, naming no settings version.
func TestSiloProxyErrors(t *testing.T) {
	h := newHarness(t)
	silo := &fakeSilo{}
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	old := userscriptURL
	userscriptURL = missing.URL + "/silo-rating-icons.user.js"
	defer func() { userscriptURL = old }()
	h.app.cfg.SiloURL, _ = url.Parse(siloSrv.URL)
	proxy := httptest.NewServer(h.app.SiloProxy())
	defer proxy.Close()

	resp, js := getPage(t, proxy.URL+proxyUserscriptPath+"?v="+userscriptVersion(), false)
	if resp.StatusCode != http.StatusBadGateway || resp.Header.Get("Cache-Control") != "no-store" ||
		!strings.HasPrefix(js, "/* downloading Silo Rating Icons: 404") {
		t.Errorf("userscript download failed: %d %v %q", resp.StatusCode, resp.Header, js)
	}

	h.app.store.Close() // reading the rating icons now fails
	resp, js = getPage(t, proxy.URL+proxySettingsPath, false)
	if resp.StatusCode != http.StatusInternalServerError || resp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(js, "could not read the rating icons") {
		t.Errorf("rating icons unreadable: %d %v %q", resp.StatusCode, resp.Header, js)
	}
	resp, body := getPage(t, proxy.URL+"/movies/42", true)
	if resp.StatusCode != 200 || !strings.Contains(body, `<head><script src="/__badgarr/rating-icons-settings.js"></script><script src="/__badgarr/silo-rating-icons.js?v=`) {
		t.Errorf("page with the rating icons unreadable: %d %s", resp.StatusCode, body)
	}
}

// Behind a trusted proxy (Nginx Proxy Manager, say) Silo still learns that
// the visitor came over https to the address they opened; from an
// untrusted caller such claims are dropped.
func TestSiloProxyForwarded(t *testing.T) {
	h := newHarness(t)
	var got http.Header
	var mu sync.Mutex
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = r.Header.Clone()
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
	}))
	defer silo.Close()
	h.app.cfg.SiloURL, _ = url.Parse(silo.URL)
	proxy := httptest.NewServer(h.app.SiloProxy())
	defer proxy.Close()
	ask := func() http.Header {
		req, _ := http.NewRequest("GET", proxy.URL+"/api/v2/me", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "silo-icons.example.com")
		req.Header.Set("X-Real-Ip", "203.0.113.9")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		mu.Lock()
		defer mu.Unlock()
		return got
	}

	// The test client is on loopback, which BadgARR trusts by default.
	f := ask()
	if f.Get("X-Forwarded-Proto") != "https" || f.Get("X-Forwarded-Host") != "silo-icons.example.com" ||
		f.Get("X-Forwarded-For") != "203.0.113.9, 127.0.0.1" || f.Get("X-Real-Ip") != "203.0.113.9" {
		t.Errorf("trusted: %v", f)
	}

	// With other trusted proxies named, loopback is a stranger.
	h.app.cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.9.9.9/32")}
	f = ask()
	if f.Get("X-Forwarded-Proto") != "http" || strings.Contains(f.Get("X-Forwarded-For"), "203.0.113.9") ||
		f.Get("X-Real-Ip") != "" || f.Get("X-Forwarded-Host") == "silo-icons.example.com" {
		t.Errorf("untrusted: %v", f)
	}
}

// A proxy pointed at itself answers at once with what to fix, rather than
// calling itself until something gives out.
func TestSiloProxyLoop(t *testing.T) {
	h := newHarness(t)
	proxy := httptest.NewUnstartedServer(nil)
	h.app.cfg.SiloURL, _ = url.Parse("http://" + proxy.Listener.Addr().String())
	proxy.Config.Handler = h.app.SiloProxy()
	proxy.Start()
	defer proxy.Close()
	resp, body := getPage(t, proxy.URL+"/", true)
	if resp.StatusCode != http.StatusLoopDetected || !strings.Contains(body, "Silo's own address") {
		t.Fatalf("loop: %d %s", resp.StatusCode, body)
	}
}

func TestSiloProxyConfig(t *testing.T) {
	t.Setenv("BADGARR_SILO_URL", "http://host.docker.internal:8080/")
	c, err := LoadConfig()
	if err != nil || c.SiloURL.String() != "http://host.docker.internal:8080" || c.SiloProxyListen != ":7980" || c.SiloProxyURL != nil {
		t.Fatalf("config: %+v %v", c, err)
	}
	for _, bad := range []string{"silo:8080", "ftp://silo", "http://silo/?x=1"} {
		t.Setenv("BADGARR_SILO_URL", bad)
		if _, err := LoadConfig(); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	t.Setenv("BADGARR_SILO_URL", "")
	if c, err := LoadConfig(); err != nil || c.SiloURL != nil {
		t.Errorf("unset: %v %v", c.SiloURL, err)
	}
	if !bytes.Contains([]byte(proxySettingsPath+proxyUserscriptPath), []byte(proxyPrefix)) {
		t.Error("scripts outside the proxy's own path")
	}
}
