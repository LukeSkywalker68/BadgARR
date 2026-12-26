package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The Silo proxy (optional: Silo's address on Settings › Connections, or
// BADGARR_SILO_URL): BadgARR serves Silo's web
// player on a port of its own. Every request goes to Silo as it is (sign-in,
// live updates, video), and Silo's page gets two scripts: the admin's rating
// icon settings and the Silo Rating Icons userscript. People who open Silo
// there see the rating icons with nothing installed in their browser.
//
// Silo's page allows scripts from its own address only (script-src 'self');
// the proxy serves both scripts from that address, so they run without any
// change to Silo's security headers.

const (
	proxyPrefix         = "/__badgarr/"
	proxySettingsPath   = proxyPrefix + "rating-icons-settings.js"
	proxyUserscriptPath = proxyPrefix + "silo-rating-icons.js"
	// proxyMarksPath is where the age rating marks' files are (serveAgeMark).
	proxyMarksPath = proxyPrefix + "age-marks/"
	// proxyRanksPath is where the web player asks for the rank charts (proxyRanks).
	proxyRanksPath = proxyPrefix + "ranks.json"
	// proxyPagesPath is where it asks for a title's review pages (proxyPages).
	proxyPagesPath = proxyPrefix + "pages.json"
	maxProxyPage   = 4 << 20 // a page larger than this passes through without the scripts
	maxUserscript  = 2 << 20
	// proxyLoopHeader marks requests the proxy sends on. One that comes back
	// to the proxy means Silo's address points at the proxy itself.
	proxyLoopHeader = "X-Badgarr-Silo-Proxy"
)

// userscriptURL is the Silo Rating Icons userscript at the commit BadgARR's
// icons come from (a var for tests).
var userscriptURL = strings.TrimSuffix(badgekit.RatingIconsDir, "icons/") + "silo-rating-icons.user.js"

// userscriptCache keeps the downloaded userscript: its commit is fixed, so
// one copy serves until BadgARR restarts. A failed download is tried again
// after a minute.
type userscriptCache struct {
	mu    sync.Mutex
	body  []byte
	tried time.Time
	http  *http.Client
}

func (c *userscriptCache) get(ctx context.Context) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.body != nil {
		return c.body, nil
	}
	if time.Since(c.tried) < time.Minute {
		return nil, errors.New("Silo Rating Icons could not be downloaded; BadgARR tries again in a minute")
	}
	c.tried = time.Now()
	// Not cut short when the visitor who asked leaves: that is no failure, and
	// the next page needs it too. The client's own timeout ends it.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodGet, userscriptURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading Silo Rating Icons: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUserscript+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxUserscript || !bytes.Contains(body, []byte("==UserScript==")) {
		return nil, errors.New("downloading Silo Rating Icons: not the userscript")
	}
	c.body = body
	return body, nil
}

// SiloProxy is the proxy's handler.
func (a *App) SiloProxy() http.Handler {
	rp := &httputil.ReverseProxy{
		Transport: siloTransport(func() bool { return a.siteSaved("silo") }),
		Rewrite: func(pr *httputil.ProxyRequest) {
			// Read for each request, as an admin can change it on the website.
			if target := a.conf().SiloURL; target != nil {
				pr.SetURL(target)
			}
			// Behind a trusted proxy (such as Nginx Proxy Manager), keep what it
			// says about the visitor: their address, and the scheme and host
			// they opened. From anyone else such claims are dropped, the same
			// rule as for BadgARR's own pages (App.base).
			trusted := a.trustedProxy(peerIP(pr.In))
			if trusted {
				pr.Out.Header["X-Forwarded-For"] = append([]string(nil), pr.In.Header["X-Forwarded-For"]...)
			} else {
				pr.Out.Header.Del("X-Real-Ip")
			}
			pr.SetXForwarded()
			if trusted {
				if p := strings.ToLower(firstValue(pr.In.Header.Get("X-Forwarded-Proto"))); p == "http" || p == "https" {
					pr.Out.Header.Set("X-Forwarded-Proto", p)
				}
				if h := firstValue(pr.In.Header.Get("X-Forwarded-Host")); validHost(h) {
					pr.Out.Header.Set("X-Forwarded-Host", h)
				}
			}
			pr.Out.Header.Set(proxyLoopHeader, "1")
			// Silo sees the address people opened, so the links it makes
			// and its origin checks stay on the proxy.
			pr.Out.Host = pr.In.Host
			if isPageRequest(pr.In) || appTitleOf(pr.In.Context()) != nil {
				// Without the browser's Accept-Encoding, Go's transport asks
				// for gzip itself and unpacks the page, so the scripts can be added.
				pr.Out.Header.Del("Accept-Encoding")
			}
			if appTitleOf(pr.In.Context()) != nil {
				// The answer is made anew each time, never "not modified".
				pr.Out.Header.Del("If-None-Match")
				pr.Out.Header.Del("If-Modified-Since")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.Request != nil {
				if t := appTitleOf(resp.Request.Context()); t != nil {
					return a.addAppLogo(resp, t)
				}
			}
			return a.addScripts(resp)
		},
		FlushInterval: -1, // live updates and video go out as they arrive
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) {
				slog.Warn("silo proxy: Silo did not answer", "err", err)
			}
			http.Error(w, "Silo did not answer. Check Silo's address in BadgARR's Settings › Connections (BADGARR_SILO_URL in Docker).", http.StatusBadGateway)
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+proxySettingsPath, a.proxySettings)
	mux.HandleFunc("GET "+proxyUserscriptPath, a.proxyUserscript)
	mux.HandleFunc("GET "+proxyMarksPath+"{system}/{file}", serveAgeMark)
	mux.HandleFunc("GET "+proxyRanksPath, a.proxyRanks)
	mux.HandleFunc("GET "+proxyPagesPath, a.proxyPages)
	mux.HandleFunc("GET "+proxyLogoPath+"{file}", a.proxyLogo)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(proxyLoopHeader) != "" {
			http.Error(w, "Silo's address in BadgARR (Settings › Connections, or BADGARR_SILO_URL in Docker) points at BadgARR's own Silo proxy. Set it to Silo's own address, such as http://host.docker.internal:8090 (Silo's port, not 7980).", http.StatusLoopDetected)
			return
		}
		if a.conf().SiloURL == nil { // removed a moment ago (followSiloProxy)
			http.Error(w, "BadgARR has no address for Silo.", http.StatusServiceUnavailable)
			return
		}
		if t := a.appRequest(r); t != nil {
			r = r.WithContext(context.WithValue(r.Context(), appTitleKey{}, t))
		}
		rp.ServeHTTP(w, r)
	}))
	return mux
}

// siloTransport reaches Silo as Go's default transport does. While guarded,
// it refuses link-local addresses also when a name leads to one
// (noMetadataHost): the address was typed on the website, not in Docker.
func siloTransport(guarded func() bool) *http.Transport {
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if ap, err := netip.ParseAddrPort(address); err == nil && linkLocal(ap.Addr()) && guarded() {
			return errors.New("that is a link-local address")
		}
		return nil
	}}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = d.DialContext
	return t
}

// siloListener runs the Silo proxy's own port, which is open only while
// Silo's address is set.
type siloListener struct {
	mu   sync.Mutex
	errc chan<- error // where a listener that stops by itself reports; nil: BadgARR is not serving
	srv  *http.Server
}

// followSiloProxy opens or closes the proxy's port to match the settings in use.
func (a *App) followSiloProxy() error {
	l := &a.siloListen
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.errc == nil {
		return nil
	}
	silo := a.conf().SiloURL
	switch {
	case silo != nil && l.srv == nil:
		ln, err := net.Listen("tcp", a.cfg.SiloProxyListen)
		if err != nil {
			return fmt.Errorf("silo proxy: %w", err)
		}
		// No write timeout, as it carries video.
		srv := &http.Server{Handler: a.SiloProxy(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
		l.srv = srv
		errc := l.errc
		go func() {
			if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
				errc <- fmt.Errorf("silo proxy: %w", err)
			}
		}()
		slog.Info("Silo proxy is running", "listen", a.cfg.SiloProxyListen, "silo", silo.String())
	case silo == nil && l.srv != nil:
		_ = l.srv.Close()
		l.srv = nil
		slog.Info("Silo proxy stopped: Silo's address was removed")
	}
	if _, port, err := net.SplitHostPort(a.cfg.SiloProxyListen); err == nil && silo != nil && silo.Port() == port {
		slog.Warn("Silo's address uses the Silo proxy's own port: set it to Silo's port (Silo's default is 8090)", "silo", silo.String())
	}
	return nil
}

// stopSiloProxy ends the proxy when BadgARR stops.
func (a *App) stopSiloProxy(ctx context.Context) {
	l := &a.siloListen
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.errc = nil; l.srv != nil {
		_ = l.srv.Shutdown(ctx)
		l.srv = nil
	}
}

// isPageRequest says whether a request loads a page (not data or media).
func isPageRequest(r *http.Request) bool {
	if r.Method != http.MethodGet {
		return false
	}
	return r.Header.Get("Sec-Fetch-Dest") == "document" || strings.Contains(r.Header.Get("Accept"), "text/html")
}

// addScripts puts the two scripts at the top of Silo's page. Anything else
// passes through untouched.
func (a *App) addScripts(resp *http.Response) error {
	if resp.Request == nil || !isPageRequest(resp.Request) || resp.StatusCode != http.StatusOK ||
		!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") || resp.Header.Get("Content-Encoding") != "" {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProxyPage+1))
	if err != nil {
		return err
	}
	if len(body) > maxProxyPage {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return nil
	}
	_ = resp.Body.Close()
	page := withScripts(body, a.proxyTags(resp.Request.Context()))
	resp.Body = io.NopCloser(bytes.NewReader(page))
	resp.ContentLength = int64(len(page))
	resp.Header.Set("Content-Length", strconv.Itoa(len(page)))
	// The page differs from Silo's, so Silo's validators no longer name it.
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
	// It names the scripts' versions, which the browser keeps for good: it
	// checks the page each time, so a save shows on the next page load.
	resp.Header.Set("Cache-Control", "no-cache")
	return nil
}

// proxyTags are the two scripts for Silo's page. Each address names its
// version, so the browser keeps the scripts without asking again on every
// page (a round trip each) until a save or a new BadgARR changes them.
func (a *App) proxyTags(ctx context.Context) []byte {
	settings := proxySettingsPath
	if js, err := a.proxySettingsScript(ctx); err == nil && js != nil {
		settings += "?v=" + js.version
	}
	return []byte(`<script src="` + settings + `"></script><script src="` + proxyUserscriptPath + "?v=" + userscriptVersion() + `"></script>`)
}

// withScripts adds the scripts right after <head>, before Silo's own, so the
// userscript watches Silo's requests from the start, as its document-start
// setting asks. A page with no <head> is left as it is.
func withScripts(page, tags []byte) []byte {
	lower := bytes.ToLower(page)
	for i := 0; ; {
		j := bytes.Index(lower[i:], []byte("<head"))
		if j < 0 {
			return page
		}
		at := i + j + len("<head")
		if at < len(page) && (page[at] == '>' || page[at] == ' ' || page[at] == '\t' || page[at] == '\n' || page[at] == '\r') {
			end := bytes.IndexByte(page[at:], '>')
			if end < 0 {
				return page
			}
			cut := at + end + 1
			out := make([]byte, 0, len(page)+len(tags))
			out = append(out, page[:cut]...)
			out = append(out, tags...)
			return append(out, page[cut:]...)
		}
		i = at // <header> or the like: look further
	}
}

// OwnerRatingIcons are the rating icons the proxy shows: the newest an admin saved.
func (s *Store) OwnerRatingIcons(ctx context.Context) (*savedIcons, error) {
	return scanIcons(s.db.QueryRowContext(ctx, `SELECT r.data, r.token, r.updated_at FROM rating_icons r
		JOIN users u ON u.id = r.user_id WHERE u.is_admin = 1 ORDER BY r.updated_at DESC LIMIT 1`))
}

// GET /__badgarr/rating-icons-settings.js (proxy): writes the admin's
// settings into Silo Rating Icons' storage before it reads them, once per
// save, so changes made in its own panel stay until the next save.
func (a *App) proxySettings(w http.ResponseWriter, r *http.Request) {
	js, err := a.proxySettingsScript(r.Context())
	if err != nil {
		slog.Warn("silo proxy: rating icons", "err", err)
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "/* BadgARR could not read the rating icons. */", http.StatusInternalServerError)
		return
	}
	if js == nil {
		h := w.Header()
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "/* BadgARR: no rating icons saved yet; Silo Rating Icons uses its own settings. */\n")
		return
	}
	keep := "private, no-cache"
	if r.URL.Query().Get("v") == js.version {
		keep = "private, max-age=31536000, immutable"
	}
	serveScript(w, r, js, keep)
}

// proxySettingsScript is the settings script for the rating icons an admin
// saved last, built once per save; nil when none are saved.
func (a *App) proxySettingsScript(ctx context.Context) (*builtScript, error) {
	saved, err := a.store.OwnerRatingIcons(ctx)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key := "proxy|" + saved.Token + "|" + strconv.FormatInt(saved.Updated.UnixNano(), 10)
	return a.scripts.get(key, func() (string, error) { return settingsScript(saved) })
}

// builtScript is a script as served: its text, gzipped once, and its
// version (the ETag, and the ?v= of a versioned address).
type builtScript struct {
	js, gz  []byte
	version string
}

func newBuiltScript(js string) *builtScript {
	sum := sha256.Sum256([]byte(js))
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = io.WriteString(zw, js)
	_ = zw.Close()
	return &builtScript{js: []byte(js), gz: buf.Bytes(), version: hex.EncodeToString(sum[:12])}
}

// scriptCache keeps the scripts built last, by what they are built from
// (whose settings, saved when, for which address), so a page load builds
// nothing: the settings script carries every age rating's index and is
// rebuilt only after a save.
type scriptCache struct {
	mu    sync.Mutex
	byKey map[string]*builtScript
}

// maxCachedScripts bounds the cache: add-ons of many users, each saved many
// times, start it afresh.
const maxCachedScripts = 64

func (c *scriptCache) get(key string, build func() (string, error)) (*builtScript, error) {
	c.mu.Lock()
	js, ok := c.byKey[key]
	c.mu.Unlock()
	if ok {
		return js, nil
	}
	text, err := build()
	if err != nil {
		return nil, err
	}
	js = newBuiltScript(text)
	c.mu.Lock()
	if c.byKey == nil || len(c.byKey) >= maxCachedScripts {
		c.byKey = map[string]*builtScript{}
	}
	c.byKey[key] = js
	c.mu.Unlock()
	return js, nil
}

// serveScript answers a built script: 304 while the browser's copy is
// current, and gzip when the browser takes it. keep is its Cache-Control.
func serveScript(w http.ResponseWriter, r *http.Request, js *builtScript, keep string) {
	h := w.Header()
	tag := `"` + js.version + `"`
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", keep)
	h.Set("ETag", tag)
	h.Add("Vary", "Accept-Encoding")
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := js.js
	if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = js.gz
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// settingsScript stores the settings the way BadgARR's add-on does.
func settingsScript(saved *savedIcons) (string, error) {
	settings, err := jsonForScript(saved.Icons.userscriptSettings())
	if err != nil {
		return "", err
	}
	rev := strconv.FormatInt(saved.Updated.UnixMilli(), 10)
	return `// BadgARR: the rating icons chosen on BadgARR's Rating Icons page.
(function () {
  "use strict";
  var KEY = "silo-rating-icons:settings";
  var APPLIED = "badgarr-rating-icons:applied";
  var VERSION = "` + rev + `";
  var SETTINGS = ` + settings + `;
  try {
    if (localStorage.getItem(APPLIED) !== VERSION) {
      localStorage.setItem(KEY, JSON.stringify(SETTINGS));
      localStorage.setItem(APPLIED, VERSION);
    }
  } catch (e) {
    /* storage blocked */
  }
` + webPlayerCall(saved.Icons, "SETTINGS", "true", proxyMarksPath, true) + `})();
`, nil
}

// GET /__badgarr/silo-rating-icons.js (proxy): the Silo Rating Icons
// userscript (MIT, github.com/jonatronnn/silo-rating-icons), as published.
// Its commit is fixed, so under its version (?v=) the browser keeps it.
func (a *App) proxyUserscript(w http.ResponseWriter, r *http.Request) {
	body, err := a.userscript.get(r.Context())
	if err != nil {
		slog.Warn("silo proxy: userscript", "err", err)
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "/* "+strings.ReplaceAll(err.Error(), "*/", "")+" */", http.StatusBadGateway)
		return
	}
	js, _ := a.scripts.get("userscript|"+userscriptURL, func() (string, error) { return userscriptNotice() + string(body), nil })
	keep := "public, max-age=3600"
	if r.URL.Query().Get("v") == userscriptVersion() {
		keep = "public, max-age=31536000, immutable"
	}
	serveScript(w, r, js, keep)
}

// userscriptVersion names the userscript as the proxy serves it: its commit
// (userscriptURL) and the licence put before it.
func userscriptVersion() string {
	sum := sha256.Sum256([]byte(userscriptURL + "\n" + userscriptNotice()))
	return hex.EncodeToString(sum[:6])
}

// userscriptNotice is the userscript's copyright and MIT licence, which the
// file itself names only as "@license MIT": the proxy hands it on with it.
func userscriptNotice() string {
	var b strings.Builder
	b.WriteString("/*!\n * Silo Rating Icons (https://github.com/jonatronnn/silo-rating-icons), served by\n * BadgARR's Silo proxy as published, under its licence:\n *\n")
	for _, line := range strings.Split(strings.ReplaceAll(badgekit.SiloRatingIconsLicense(), "*/", "* /"), "\n") {
		b.WriteString(strings.TrimRight(" * "+line, " ") + "\n")
	}
	b.WriteString(" */\n")
	return b.String()
}

// proxyAddress is the proxy's address for the Rating Icons page: the one
// set, or this site's with the proxy's port. "" when there is no proxy.
func (a *App) proxyAddress(r *http.Request) string {
	c := a.conf()
	if c.SiloURL == nil {
		return ""
	}
	if c.SiloProxyURL != nil {
		return c.SiloProxyURL.String()
	}
	base, err := url.Parse(a.base(r))
	if err != nil {
		return ""
	}
	_, port, err := net.SplitHostPort(a.cfg.SiloProxyListen)
	if err != nil || port == "" {
		return ""
	}
	return base.Scheme + "://" + net.JoinHostPort(base.Hostname(), port)
}

// jsonForScript writes a value for a script: Go escapes <, > and & and the
// two line separators, so it cannot end the script early.
func jsonForScript(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
