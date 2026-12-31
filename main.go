// Command badgarr is the BadgARR website: browse and test Nuvio badge packs,
// build badge profiles, and serve them to the BadgARR plug-in in Silo.
package main

import (
	"container/list"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version = "dev"

// webFS is the React web UI, built into web/dist by `npm run build` in web/.
//
//go:embed all:web/dist
var webFS embed.FS

type App struct {
	started time.Time
	cfg     *Config
	store   *Store
	mailer  Mailer
	fetch   *Fetcher
	catalog *CatalogCache
	packs   *PackCache
	ipLimit *rateLimiter
	// passwordLimit counts password sign-ins per account, from anywhere.
	passwordLimit *rateLimiter
	// syncLimit counts sync-link calls per address, wrong links included.
	syncLimit *rateLimiter
	// pairLimit and pollLimit count pairing calls from plug-ins per address.
	pairLimit *rateLimiter
	pollLimit *rateLimiter
	posters   *posterCache
	logos     logoCache // studio and network logos (logos.go)
	// userscript is Silo Rating Icons for the Silo proxy (siloproxy.go).
	userscript *userscriptCache
	// scripts are the web player scripts as built last (siloproxy.go).
	scripts scriptCache
	// appLogos are the title logos with badges for Silo's apps (applogo.go).
	appLogos *appLogos
	// ratings looks up extra ratings (extraratings.go); nil without an
	// MDBList key.
	ratings      *extraRatings
	ratingsLimit *rateLimiter
	// pagesLimit counts the web player's review page lookups per address (reviewpages.go).
	pagesLimit *rateLimiter
	pages      *pageLookup
	// keyedLookups: extra ratings for the keys entered on Connections;
	// providerStatus: each service's last test there.
	keyedLookups
	providerStatus sync.Map
	// alertHTTP reaches admins' alert channels, which may be on the home
	// network (alerts.go).
	alertHTTP alertClients
	art       *artCache
	artLimit  *rateLimiter
	// site: what an admin set up on the website instead of in Docker
	// (sitesettings.go); siloListen: the Silo proxy's port, which follows it.
	site       siteSettings
	siloListen siloListener
	// oidc keeps the single sign-on provider's discovery document.
	oidc oidcCache
	// siloSignIns are code sign-ins to Silo waiting for their approval
	// (silosignin.go).
	siloSignIns siloSignIns
	// patterns limits the work of running pack patterns.
	patterns *patternRunner
	// toldURL is the website address each server's plug-in heard last
	// (server id -> address; syncGet).
	toldURL sync.Map
	// recall lets a plug-in collect its pairing link again for a moment.
	recall *pairRecall
}

func main() {
	slog.SetDefault(slog.New(newRingHandler(slog.NewTextHandler(os.Stdout, nil), siteLogs)))
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "two-step-off" {
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: badgarr two-step-off <email or username>")
			os.Exit(2)
		}
		if err := twoStepOffCommand(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "settings-reset" {
		if len(os.Args) > 3 {
			fmt.Fprintln(os.Stderr, "usage: badgarr settings-reset [address|silo|smtp|google|github|oidc]")
			os.Exit(2)
		}
		if err := settingsResetCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("badgarr stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	store, err := OpenStore(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	app := NewApp(cfg, store)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				store.Cleanup(ctx)
			}
		}
	}()
	go app.watchAlerts(ctx)
	go app.watchBackups(ctx)
	use := app.conf()
	signIn := []string{"email code"}
	if use.HasGitHub() {
		signIn = append(signIn, "GitHub")
	}
	if use.HasGoogle() {
		signIn = append(signIn, "Google")
	}
	if use.HasOIDC() {
		signIn = append(signIn, "single sign-on ("+use.OIDCName+")")
		cb := "<this site's address>/auth/oidc/callback"
		if use.BaseURL != nil {
			cb = strings.TrimRight(use.BaseURL.String(), "/") + "/auth/oidc/callback"
		}
		slog.Info("single sign-on", "issuer", use.OIDCIssuer.String(), "redirectURI", cb)
	}
	address := "the one each browser uses (no address set)"
	if use.BaseURL != nil {
		address = use.BaseURL.String()
	}
	slog.Info("Badgarr is running", "version", version, "listen", cfg.Listen, "address", address, "signIn", strings.Join(signIn, ", "), "signups", cfg.Signups, "email", map[bool]string{true: "SMTP", false: "codes go to this log"}[use.HasSMTP()])
	errc := make(chan error, 2)
	go func() { errc <- srv.ListenAndServe() }()
	// The Silo proxy, when Silo's address is set. Its port must open when
	// Docker sets the address; one from the website never stops BadgARR,
	// where the admin can change it.
	app.siloListen.errc = errc
	if err := app.followSiloProxy(); err != nil {
		if cfg.SiloURL != nil {
			return err
		}
		slog.Error("the Silo proxy could not start", "err", err)
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		app.stopSiloProxy(sctx)
		return srv.Shutdown(sctx)
	}
}

func NewApp(cfg *Config, store *Store) *App {
	f := NewFetcher(cfg.AllowPrivateFetch)
	var m Mailer = logMailer{}
	if cfg.HasSMTP() {
		m = smtpMailer{cfg: cfg}
	}
	a := &App{
		started: time.Now(), cfg: cfg, store: store, mailer: m, fetch: f,
		catalog:       &CatalogCache{fetch: f},
		packs:         &PackCache{fetch: f},
		ipLimit:       newRateLimiter(20, 10*time.Minute),
		passwordLimit: newRateLimiter(10, 15*time.Minute),
		syncLimit:     newRateLimiter(150, 10*time.Minute),
		pairLimit:     newRateLimiter(10, 10*time.Minute),
		pollLimit:     newRateLimiter(400, 10*time.Minute),
		art:           newArtCache(),
		artLimit:      newRateLimiter(1500, 10*time.Minute),
		patterns:      newPatternRunner(),
		recall:        newPairRecall(),
		posters:       &posterCache{m: map[string]posterCacheEntry{}, http: &http.Client{Timeout: 15 * time.Second}, base: "https://api.themoviedb.org/3"},
		userscript:    &userscriptCache{http: &http.Client{Timeout: 20 * time.Second}},
		ratings:       newExtraRatings(cfg, store),
		// Silo's bulk pass asks for 100 titles at a time, and matches and
		// refreshes one at a time.
		ratingsLimit: newRateLimiter(1200, 10*time.Minute),
		pagesLimit:   newRateLimiter(300, 10*time.Minute),
		pages:        newPageLookup(),
	}
	a.loadSite(context.Background())
	a.appLogos = newAppLogos(f.Get, func() bool { return a.siteSaved("silo") })
	return a
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web/dist")
	files := http.FileServerFS(static)
	tags := assetTags(static)
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			// Built files carry a content hash in their name.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			// Browsers check every time and get a 304 while the file is
			// unchanged, so a new release never runs old scripts.
			w.Header().Set("Cache-Control", "no-cache")
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		if tag, ok := tags[name]; ok {
			w.Header().Set("ETag", tag)
		}
		files.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })

	mux.HandleFunc("GET /auth/{provider}/start", a.oauthStart)
	mux.HandleFunc("GET /auth/{provider}/callback", a.oauthCallback)
	mux.HandleFunc("POST /auth/email/start", a.emailStart)
	mux.HandleFunc("POST /auth/email/verify", a.emailVerify)
	mux.HandleFunc("POST /auth/logout", a.logout)
	mux.HandleFunc("POST /auth/two-step", a.twoStepVerify)
	mux.HandleFunc("POST /auth/password", a.passwordSignIn)
	mux.HandleFunc("POST /auth/invite", a.invitePage)
	mux.HandleFunc("POST /auth/signup/start", a.signupStart)
	mux.HandleFunc("POST /auth/signup/verify", a.signupVerify)

	mux.HandleFunc("GET /api/me", a.me)
	mux.HandleFunc("GET /api/packs", a.listPacks)
	mux.HandleFunc("GET /api/pack", a.getPack)
	mux.HandleFunc("POST /api/test", a.testPack)
	mux.HandleFunc("GET /api/favorites", requireUser(a.getFavorites))
	mux.HandleFunc("POST /api/favorites", requireUser(a.setFavorite))

	mux.HandleFunc("GET /api/targets", a.getTargets)
	mux.HandleFunc("POST /api/mapping", requireUser(a.mapping))
	mux.HandleFunc("GET /api/image", requireUser(a.image))
	mux.HandleFunc("GET /api/badge-art", a.badgeArt)
	mux.HandleFunc("POST /api/badge-art", requireUser(a.madeArt))
	mux.HandleFunc("GET /api/profiles", requireUser(a.listProfiles))
	mux.HandleFunc("POST /api/profiles", requireUser(a.saveProfile))
	mux.HandleFunc("GET /api/profiles/{id}", requireUser(a.getProfile))
	mux.HandleFunc("PUT /api/profiles/{id}", requireUser(a.saveProfile))
	mux.HandleFunc("DELETE /api/profiles/{id}", requireUser(a.deleteProfile))
	mux.HandleFunc("PUT /api/logs/settings", requireUser(a.setLogSettings))
	mux.HandleFunc("POST /api/logs/bundle", requireUser(a.supportBundle))
	mux.HandleFunc("PUT /api/account", requireUser(a.updateAccount))
	mux.HandleFunc("GET /api/account/password", requireUser(a.getPassword))
	mux.HandleFunc("PUT /api/account/password", requireUser(a.setPassword))
	mux.HandleFunc("POST /api/account/password/remove", requireUser(a.removePassword))
	mux.HandleFunc("GET /api/account/two-step", requireUser(a.getTwoStep))
	mux.HandleFunc("POST /api/account/two-step/setup", requireUser(a.setupTwoStep))
	mux.HandleFunc("POST /api/account/two-step/enable", requireUser(a.enableTwoStep))
	mux.HandleFunc("POST /api/account/two-step/disable", requireUser(a.disableTwoStep))
	mux.HandleFunc("POST /api/account/two-step/recovery", requireUser(a.newRecovery))
	mux.HandleFunc("GET /api/invites", requireUser(a.listInvites))
	mux.HandleFunc("POST /api/invites", requireUser(a.addInvite))
	mux.HandleFunc("PUT /api/invites/{id}", requireUser(a.setInvite))
	mux.HandleFunc("DELETE /api/invites/{id}", requireUser(a.deleteInvite))
	mux.HandleFunc("GET /api/backups", requireUser(a.listBackups))
	mux.HandleFunc("POST /api/backups", requireUser(a.makeBackup))
	mux.HandleFunc("PUT /api/backups/settings", requireUser(a.setBackupSettings))
	mux.HandleFunc("POST /api/backups/restore", requireUser(a.restoreBackup))
	mux.HandleFunc("GET /api/backups/{name}", requireUser(a.downloadBackup))
	mux.HandleFunc("DELETE /api/backups/{name}", requireUser(a.deleteBackup))
	mux.HandleFunc("POST /api/backups/{name}/restore", requireUser(a.restoreBackup))
	mux.HandleFunc("GET /api/alerts", requireUser(a.getAlerts))
	mux.HandleFunc("POST /api/alerts/channels", requireUser(a.addAlertChannel))
	mux.HandleFunc("DELETE /api/alerts/channels/{id}", requireUser(a.deleteAlertChannel))
	mux.HandleFunc("POST /api/alerts/channels/{id}/test", requireUser(a.testAlertChannel))
	mux.HandleFunc("PUT /api/alerts/prefs", requireUser(a.setAlertPrefs))
	mux.HandleFunc("PUT /api/servers/{id}/controls", requireUser(a.setServerControls))
	mux.HandleFunc("POST /api/servers/{id}/approve", requireUser(a.approveServerSync))
	mux.HandleFunc("GET /api/profiles/{id}/preview", requireUser(a.previewProfile))
	mux.HandleFunc("GET /api/profiles/{id}/versions", requireUser(a.listVersions))
	mux.HandleFunc("GET /api/profiles/{id}/versions/{version}", requireUser(a.getVersion))
	mux.HandleFunc("POST /api/profiles/{id}/versions/{version}/restore", requireUser(a.restoreVersion))
	mux.HandleFunc("GET /api/connections", requireUser(a.listConnections))
	mux.HandleFunc("PUT /api/connections/{id}", requireUser(a.setConnection))
	mux.HandleFunc("POST /api/connections/{id}/test", requireUser(a.testConnection))
	mux.HandleFunc("GET /api/site", requireUser(a.listSite))
	mux.HandleFunc("PUT /api/site/{group}", requireUser(a.saveSite))
	mux.HandleFunc("DELETE /api/site/{group}", requireUser(a.removeSite))
	mux.HandleFunc("POST /api/site/{group}/test", requireUser(a.checkSite))
	mux.HandleFunc("GET /api/sessions", requireUser(a.listSessions))
	mux.HandleFunc("DELETE /api/sessions/{id}", requireUser(a.deleteSession))
	mux.HandleFunc("POST /api/sessions/others/sign-out", requireUser(a.signOutOthers))
	mux.HandleFunc("GET /api/servers", requireUser(a.listServers))
	mux.HandleFunc("POST /api/servers", requireUser(a.createServer))
	mux.HandleFunc("PUT /api/servers/{id}", requireUser(a.updateServer))
	mux.HandleFunc("POST /api/servers/{id}/link", requireUser(a.newServerLink))
	mux.HandleFunc("DELETE /api/servers/{id}", requireUser(a.deleteServer))
	mux.HandleFunc("GET /api/pair", requireUser(a.getPairing))
	mux.HandleFunc("GET /api/posters", requireUser(a.listPosters))
	mux.HandleFunc("GET /api/library", requireUser(a.getLibrary))
	mux.HandleFunc("GET /api/logs", requireUser(a.getLogs))
	mux.HandleFunc("GET /api/logo", requireUser(a.logo))
	mux.HandleFunc("GET /api/rating-icons", requireUser(a.getRatingIcons))
	mux.HandleFunc("PUT /api/rating-icons", requireUser(a.saveRatingIcons))
	mux.HandleFunc("POST /api/rating-icons/addon", requireUser(a.newRatingIconsAddon))
	mux.HandleFunc("POST /api/rating-icons/check", requireUser(a.checkRatings))
	mux.HandleFunc("POST /api/rating-icons/app-preview", requireUser(a.appPreview))
	mux.HandleFunc("GET /api/poster-lookup", requireUser(a.posterLookup))
	mux.HandleFunc("GET /api/posters/{server}/{index}", requireUser(a.posterImage))
	mux.HandleFunc("POST /api/profiles/{id}/apply", requireUser(a.applyProfile))
	mux.HandleFunc("POST /api/pair/approve", requireUser(a.approvePairing))
	mux.HandleFunc("POST /api/pair/deny", requireUser(a.denyPairing))
	mux.HandleFunc("POST /api/silo/signin/code", requireUser(a.siloSignInCode))
	mux.HandleFunc("POST /api/silo/signin/poll", requireUser(a.siloSignInPoll))
	mux.HandleFunc("POST /api/silo/signin/cancel", requireUser(a.siloSignInCancel))
	mux.HandleFunc("POST /api/silo/signin/password", requireUser(a.siloSignInPassword))

	// The Badgarr plug-in in Silo: the secret link is the only credential.
	mux.HandleFunc("GET /sync/{token}", a.syncGet)
	mux.HandleFunc("POST /sync/{token}/report", a.syncReport)
	mux.HandleFunc("POST /sync/{token}/samples", a.syncSamples)
	mux.HandleFunc("POST /sync/{token}/logs", a.syncLogs)
	mux.HandleFunc("POST /sync/{token}/ratings", a.syncRatings)
	mux.HandleFunc("POST /sync/{token}/player", a.syncPlayer)
	mux.HandleFunc("POST /sync/{token}/app", a.syncApp)
	mux.HandleFunc("GET /rating-icons/{file}", a.ratingIconsAddon)
	// The age rating marks for the add-on, which loads them on Silo's page.
	mux.HandleFunc("GET /age-marks/{system}/{file}", serveAgeMark)
	// The licences of the software in BadgARR (the footer links them).
	mux.HandleFunc("GET /third-party-notices.txt", serveNotices)
	mux.HandleFunc("POST /pair/start", a.pairStart)
	mux.HandleFunc("POST /pair/poll", a.pairPoll)
	return securityHeaders(csrf(a.withUser(mux)))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Pack images live on their creators' hosts, so images may come
		// from anywhere; everything else stays on this site.
		h.Set("Content-Security-Policy", "default-src 'self'; img-src * data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(&requestWriter{ResponseWriter: w, req: requestLabel(r)}, r)
	})
}

// requestWriter carries the request it answers, so a failure's log line
// (writeError) can name it.
type requestWriter struct {
	http.ResponseWriter
	req string
}

// Unwrap lets http.ResponseController reach the connection's writer.
func (w *requestWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// requestLabel names a request for the log without the secrets some
// addresses hold (sync links, add-on and pairing tokens): a part of the
// path that looks like one is left out.
func requestLabel(r *http.Request) string {
	parts := strings.Split(r.URL.Path, "/")
	for i, p := range parts {
		if len(p) > 24 || strings.HasPrefix(p, badgekit.SyncTokenPrefix) || strings.HasPrefix(p, "bri_") || strings.HasPrefix(p, "bgp_") {
			parts[i] = "…"
		}
	}
	return r.Method + " " + strings.Join(parts, "/")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// pageError is an error whose words are written for the page: a 500
// answer shows them as they are.
type pageError struct{ msg string }

func (e pageError) Error() string { return e.msg }

// plainError is a message for the page, also on a 500 answer.
func plainError(msg string) error { return pageError{msg} }

// errSomethingWrong is what a 500 answer says when its error was not
// written for the page: a database's or the system's own words stay in
// BadgARR's log.
var errSomethingWrong = plainError("Something went wrong in BadgARR; try again in a moment. The details are in BadgARR's log (Logs).")

// writeError answers with an error. A 500 answer never shows an error's
// own words unless they are written for the page (plainError): they go to
// the log with the request instead.
func writeError(w http.ResponseWriter, status int, err error) {
	var pe pageError
	if status == http.StatusInternalServerError && !errors.As(err, &pe) {
		req := ""
		if rw, ok := w.(*requestWriter); ok {
			req = rw.req
		}
		slog.Error("request failed", "request", req, "err", err)
		err = errSomethingWrong
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(v); err != nil {
		return errors.New("bad request")
	}
	return nil
}

// clientIP is the caller's address, which the rate limits count by. Behind
// a proxy or Cloudflare Tunnel set BADGARR_TRUST_PROXY=1 so the forwarded
// address is used; it is believed only on connections from a trusted proxy,
// so callers that reach Badgarr directly cannot pick their own address.
func (a *App) clientIP(r *http.Request) string {
	peer := peerIP(r)
	if !a.cfg.TrustProxy || !a.trustedProxy(peer) {
		return peer
	}
	if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
		// Proxies add the address they saw at the end, so the right end is
		// the one a trusted proxy wrote; anything left of it came from the
		// caller. With BADGARR_TRUSTED_PROXIES set, hops through proxies on
		// that list (a CDN in front of nginx) are skipped too.
		hops := strings.Split(strings.Join(xff, ","), ",")
		for i := len(hops) - 1; i >= 0; i-- {
			ip, ok := parseHop(hops[i])
			if !ok {
				return peer // unreadable: count the proxy, not a made-up value
			}
			if i > 0 && len(a.cfg.TrustedProxies) > 0 && a.trustedProxy(ip) {
				continue
			}
			return ip
		}
	}
	if ip, ok := parseHop(r.Header.Get("CF-Connecting-IP")); ok {
		return ip
	}
	return peer
}

// rateKey is who a rate limit counts: the caller's address, or for IPv6 its
// /64, since one connection usually gets a whole /64 to pick addresses from.
func (a *App) rateKey(r *http.Request) string { return limitKey(a.clientIP(r)) }

func limitKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.Is6() || addr.Is4In6() {
		return ip
	}
	return netip.PrefixFrom(addr.WithZone(""), 64).Masked().String()
}

// trustedProxy says whether ip may set forwarding headers: an address in
// BADGARR_TRUSTED_PROXIES, or by default a loopback or private address.
func (a *App) trustedProxy(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if len(a.cfg.TrustedProxies) == 0 {
		return addr.IsLoopback() || addr.IsPrivate()
	}
	for _, p := range a.cfg.TrustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// parseHop reads one forwarded address ("203.0.113.7", "[2001:db8::1]:443").
func parseHop(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Unmap().String(), true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr().Unmap().String(), true
	}
	return "", false
}

// limiterMaxKeys bounds how many addresses a rate limiter remembers.
const limiterMaxKeys = 10000

// rateLimiter allows n requests per window from one address. It remembers
// at most max addresses: when full it forgets the one least recently seen
// (callers whose window has passed go first), never everyone at once.
type rateLimiter struct {
	n      int
	window time.Duration
	max    int
	mu     sync.Mutex
	keys   map[string]*list.Element
	order  *list.List // of *limiterEntry, most recently seen first
}

type limiterEntry struct {
	key  string
	hits []time.Time
}

func newRateLimiter(n int, window time.Duration) *rateLimiter {
	return &rateLimiter{n: n, window: window, max: limiterMaxKeys, keys: map[string]*list.Element{}, order: list.New()}
}

func (l *rateLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// Forget callers whose last request is out of the window: they sit at
	// the back, so this stops at the first one still counting.
	for el := l.order.Back(); el != nil; el = l.order.Back() {
		e := el.Value.(*limiterEntry)
		if len(e.hits) > 0 && now.Sub(e.hits[len(e.hits)-1]) < l.window {
			break
		}
		l.order.Remove(el)
		delete(l.keys, e.key)
	}
	el, ok := l.keys[key]
	if !ok {
		if l.order.Len() >= l.max {
			old := l.order.Back()
			l.order.Remove(old)
			delete(l.keys, old.Value.(*limiterEntry).key)
		}
		el = l.order.PushFront(&limiterEntry{key: key})
		l.keys[key] = el
	}
	l.order.MoveToFront(el)
	e := el.Value.(*limiterEntry)
	keep := e.hits[:0]
	for _, t := range e.hits {
		if now.Sub(t) < l.window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= l.n {
		e.hits = keep
		return false
	}
	e.hits = append(keep, now)
	return true
}

func healthcheck() int {
	addr := env("BADGARR_LISTEN", ":7979")
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz") // NOSONAR: a health check of this server on loopback, which speaks plain http
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// assetTags gives each embedded web file an ETag made from its content.
func assetTags(fsys fs.FS) map[string]string {
	tags := map[string]string{}
	fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(fsys, path)
		if err != nil {
			return nil
		}
		sum := sha256.Sum256(b)
		tags[path] = `"` + hex.EncodeToString(sum[:8]) + `"`
		return nil
	})
	return tags
}
