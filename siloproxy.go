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
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The Silo proxy (optional, BADGARR_SILO_URL): BadgARR serves Silo's web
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
	maxProxyPage        = 4 << 20 // a page larger than this passes through without the scripts
	maxUserscript       = 2 << 20
	// proxyLoopHeader marks requests the proxy sends on. One that comes back
	// to the proxy means BADGARR_SILO_URL points at the proxy itself.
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userscriptURL, nil)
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
	target := a.cfg.SiloURL
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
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
			if isPageRequest(pr.In) {
				// Without the browser's Accept-Encoding, Go's transport asks
				// for gzip itself and unpacks the page, so the scripts can be added.
				pr.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: addScripts,
		FlushInterval:  -1, // live updates and video go out as they arrive
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if !errors.Is(err, context.Canceled) {
				slog.Warn("silo proxy: Silo did not answer", "err", err)
			}
			http.Error(w, "Silo did not answer. Check BADGARR_SILO_URL in BadgARR's settings.", http.StatusBadGateway)
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+proxySettingsPath, a.proxySettings)
	mux.HandleFunc("GET "+proxyUserscriptPath, a.proxyUserscript)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(proxyLoopHeader) != "" {
			http.Error(w, "BADGARR_SILO_URL points at BadgARR's own Silo proxy. Set it to Silo's own address, such as http://host.docker.internal:8090 (Silo's port, not 7980).", http.StatusLoopDetected)
			return
		}
		rp.ServeHTTP(w, r)
	}))
	return mux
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
func addScripts(resp *http.Response) error {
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
	page := withScripts(body)
	resp.Body = io.NopCloser(bytes.NewReader(page))
	resp.ContentLength = int64(len(page))
	resp.Header.Set("Content-Length", strconv.Itoa(len(page)))
	// The page differs from Silo's, so Silo's validators no longer name it.
	resp.Header.Del("ETag")
	resp.Header.Del("Last-Modified")
	return nil
}

// withScripts adds the scripts right after <head>, before Silo's own, so the
// userscript watches Silo's requests from the start, as its document-start
// setting asks. A page with no <head> is left as it is.
func withScripts(page []byte) []byte {
	tags := []byte(`<script src="` + proxySettingsPath + `"></script><script src="` + proxyUserscriptPath + `"></script>`)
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
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	saved, err := a.store.OwnerRatingIcons(r.Context())
	if errors.Is(err, ErrNotFound) {
		_, _ = io.WriteString(w, "/* BadgARR: no rating icons saved yet; Silo Rating Icons uses its own settings. */\n")
		return
	}
	if err != nil {
		slog.Warn("silo proxy: rating icons", "err", err)
		http.Error(w, "/* BadgARR could not read the rating icons. */", http.StatusInternalServerError)
		return
	}
	js, err := settingsScript(saved)
	if err != nil {
		http.Error(w, "/* BadgARR could not write the rating icons. */", http.StatusInternalServerError)
		return
	}
	serveScript(w, r, js)
}

// serveScript answers a script the browser keeps and checks again on every
// page (it carries every age rating mark, some 650 KB): 304 while it is
// unchanged, and gzip when the browser takes it.
func serveScript(w http.ResponseWriter, r *http.Request, js string) {
	h := w.Header()
	sum := sha256.Sum256([]byte(js))
	tag := `"` + hex.EncodeToString(sum[:12]) + `"`
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", tag)
	h.Add("Vary", "Accept-Encoding")
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		_, _ = io.WriteString(w, js)
		return
	}
	h.Set("Content-Encoding", "gzip")
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = io.WriteString(gz, js)
	_ = gz.Close()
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
` + webPlayerCall(saved.Icons, "SETTINGS", "true") + `})();
`, nil
}

// GET /__badgarr/silo-rating-icons.js (proxy): the Silo Rating Icons
// userscript (MIT, github.com/jonatronnn/silo-rating-icons), as published.
func (a *App) proxyUserscript(w http.ResponseWriter, r *http.Request) {
	body, err := a.userscript.get(r.Context())
	if err != nil {
		slog.Warn("silo proxy: userscript", "err", err)
		http.Error(w, "/* "+strings.ReplaceAll(err.Error(), "*/", "")+" */", http.StatusBadGateway)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/javascript; charset=utf-8")
	h.Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(body)
}

// proxyAddress is the proxy's address for the Rating Icons page: the one
// set, or this site's with the proxy's port. "" when there is no proxy.
func (a *App) proxyAddress(r *http.Request) string {
	if a.cfg.SiloURL == nil {
		return ""
	}
	if a.cfg.SiloProxyURL != nil {
		return a.cfg.SiloProxyURL.String()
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
