// Command plugin is BadgARR's Silo plug-in. It signs in to Silo, pairs
// with a BadgARR website, applies the profile the website chooses to Silo's
// Poster badges (images, badge size, rating badges) and shows what Silo
// shows now. docs/connect.md describes the flows and the page's API.
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	goruntime "runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/httproute"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimedefault"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version string

//go:embed manifest.json
var manifestJSON []byte

const (
	defaultServerURL = "http://127.0.0.1:8090"
	// checkCacheFor reuses a Silo check while the page polls Status.
	checkCacheFor = 5 * time.Second
	hostInfoFor   = time.Minute
)

// statusBudget bounds the Silo check behind GET /api/status, so the page
// answers quickly even when Silo is down (a var for tests).
var statusBudget = 5 * time.Second

// settings are what the admin set once in the plug-in's settings. With
// both keys set the plug-in needs no sign-in and no pairing.
type settings struct {
	// ServerURL is Silo's address, when the host's own is not reachable.
	ServerURL string
	// APIKey is an administrator API key made in Silo; it replaces Connect
	// to Silo.
	APIKey string
	// Link is the BadgARR key (a sync link) from the website; it replaces
	// pairing.
	Link string
	// AllowPrivateImages lets badge images come from private network
	// addresses (allowPrivateImages).
	AllowPrivateImages bool
}

type runtimeServer struct {
	runtimedefault.Server
	manifest *pluginv1.PluginManifest
	logger   hclog.Logger
	siloHTTP *http.Client
	jobs     *jobStore
	auth     *siloAuth
	syncer   *Syncer
	pair     *pairer
	// testCreds stand in for the sign-in in tests.
	testCreds Credentials
	// posters are recent titles for the page's preview.
	posters posterPool

	mu  sync.RWMutex
	cfg settings

	// hostInfoFn reads Silo's host info (tests replace it).
	hostInfoFn func(context.Context) (*runtimehost.HostInfo, error)
	hostMu     sync.Mutex
	host       *runtimehost.HostInfo
	hostAt     time.Time

	checkMu sync.Mutex
	check   siloCheck

	// configured is set once the host has sent the settings.
	configured bool

	// warnedHTTP is the plain-http Silo address last logged, so each is
	// logged once.
	warnMu     sync.Mutex
	warnedHTTP string
}

type siloCheck struct {
	key    string
	at     time.Time
	ok     bool
	msg    string
	images int
}

func newRuntime(manifest *pluginv1.PluginManifest, store stateStore, logger hclog.Logger) *runtimeServer {
	rt := &runtimeServer{manifest: manifest, logger: logger, siloHTTP: &http.Client{Timeout: 60 * time.Second}, jobs: newJobStore()}
	rt.auth = newSiloAuth(store, logger)
	rt.syncer = newSyncer(rt, rt.jobs, store, logger)
	rt.pair = newPairer(rt, logger, func(ctx context.Context, link pairedLink) error {
		err := rt.syncer.SetPaired(ctx, link)
		rt.syncer.Kick(true)
		return err
	})
	rt.auth.onConnected = func() {
		rt.invalidate()
		// A new sign-in may be to another Silo: it gets the profile even when
		// BadgARR's revision is unchanged.
		rt.syncer.Kick(true)
	}
	return rt
}

func (s *runtimeServer) routes() *routesServer {
	return &routesServer{rt: s, jobs: s.jobs, sync: s.syncer, pair: s.pair, logger: s.logger}
}

func (s *runtimeServer) settings() settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *runtimeServer) settingsLink() string { return s.settings().Link }

func (s *runtimeServer) GetManifest(context.Context, *pluginv1.GetManifestRequest) (*pluginv1.GetManifestResponse, error) {
	return &pluginv1.GetManifestResponse{Manifest: s.manifest}, nil
}

// Configure receives the admin's saved settings. Secrets are kept in memory
// only.
func (s *runtimeServer) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg settings
	for _, entry := range req.GetConfig() {
		if entry.GetValue() == nil {
			continue
		}
		fields := entry.GetValue().GetFields()
		str := func(k string) string { return strings.TrimSpace(fields[k].GetStringValue()) }
		switch entry.GetKey() {
		case "setup":
			cfg.Link, cfg.APIKey = firstNonEmpty(str("badgarr_key"), cfg.Link), firstNonEmpty(str("silo_api_key"), cfg.APIKey)
			cfg.ServerURL = firstNonEmpty(strings.TrimRight(str("server_url"), "/"), cfg.ServerURL)
			cfg.AllowPrivateImages = cfg.AllowPrivateImages || fields["allow_private_images"].GetBoolValue()
		case "silo": // 0.3 to 0.4
			cfg.APIKey = firstNonEmpty(cfg.APIKey, str("api_key"))
			cfg.ServerURL = firstNonEmpty(cfg.ServerURL, strings.TrimRight(str("server_url"), "/"))
		case "badgarr": // 0.3 to 0.4
			cfg.Link = firstNonEmpty(cfg.Link, str("link"))
		}
	}
	s.mu.Lock()
	old, first := s.cfg, !s.configured
	changed := old != cfg
	s.cfg, s.configured = cfg, true
	syncer := s.syncer
	s.mu.Unlock()
	setAllowPrivateImages(cfg.AllowPrivateImages)
	if changed {
		s.invalidate()
		if syncer != nil {
			// Another Silo address, Silo API key or BadgARR key may mean
			// another Silo: apply the profile even when BadgARR's revision is
			// unchanged. The settings the host sends at start-up do not.
			retarget := old.ServerURL != cfg.ServerURL || old.APIKey != cfg.APIKey || old.Link != cfg.Link
			syncer.Kick(retarget && !first)
		}
	}
	return &pluginv1.ConfigureResponse{}, nil
}

// hostInfo is Silo's host info, read at most once a minute; nil when the
// host has not connected.
func (s *runtimeServer) hostInfo(ctx context.Context) *runtimehost.HostInfo {
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	if s.host != nil && time.Since(s.hostAt) < hostInfoFor {
		return s.host
	}
	read := s.hostInfoFn
	if read == nil {
		host := sdkruntime.Host()
		if host == nil {
			return nil
		}
		read = host.GetHostInfo
	}
	hctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	info, err := read(hctx)
	if err != nil || info == nil {
		return s.host // the last one, if any
	}
	s.host, s.hostAt = info, time.Now()
	return info
}

func (s *runtimeServer) siloClient(ctx context.Context) *SiloClient {
	cfg := s.settings()
	base, known := cfg.ServerURL, true
	if base == "" {
		if info := s.hostInfo(ctx); info != nil {
			base = firstNonEmpty(info.InternalBaseURL, info.PublicBaseURL)
		}
	}
	if base == "" {
		// Only a guess until the host answers: a session saved without its
		// address does not adopt it.
		base, known = defaultServerURL, false
	}
	c := &SiloClient{BaseURL: strings.TrimRight(base, "/"), HTTP: s.siloHTTP}
	s.logPlainHTTP(c.BaseURL)
	switch {
	case s.testCreds != nil:
		c.Creds = s.testCreds
	case cfg.APIKey != "":
		c.Creds = APIKey(cfg.APIKey)
	case s.auth.usableAt(ctx, c.BaseURL, known):
		c.Creds = s.auth
	}
	return c
}

// plainRemoteHTTP says whether base is a plain-http address on another
// machine, where Silo credentials cross the network unencrypted.
func plainRemoteHTTP(base string) bool {
	u, err := url.Parse(base)
	return err == nil && strings.EqualFold(u.Scheme, "http") && u.Host != "" && !isLoopbackHost(strings.ToLower(u.Hostname()))
}

// siloHTTPWarning is shown with the Silo status while plainRemoteHTTP.
func siloHTTPWarning(base string) string {
	return "Silo's address (" + base + ") uses plain http and is not on this machine, so the plug-in's Silo API key or sign-in travels unencrypted. Use an https address, or Silo's address on this machine (such as " + defaultServerURL + ")."
}

// logPlainHTTP logs siloHTTPWarning once per address.
func (s *runtimeServer) logPlainHTTP(base string) {
	if !plainRemoteHTTP(base) {
		return
	}
	s.warnMu.Lock()
	defer s.warnMu.Unlock()
	if s.warnedHTTP == base {
		return
	}
	s.warnedHTTP = base
	s.logger.Warn("silo address uses plain http on another machine; credentials are sent unencrypted", "address", base)
}

// notConnectedMessage says why client has no credentials.
func (s *runtimeServer) notConnectedMessage(ctx context.Context, client *SiloClient) string {
	if at := s.auth.signedInAt(ctx, client.BaseURL); at != "" {
		return "The plug-in signed in to Silo at " + at + ", but Silo's address is now " + client.BaseURL + ". Press Connect to Silo to sign in again."
	}
	if msg := s.auth.Ended(); msg != "" {
		return msg
	}
	return notConnected
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// invalidate drops what the plug-in keeps about the Silo connection: the
// cached Silo check and the preview's poster pool, so another Silo's
// titles are not shown after the connection changes.
func (s *runtimeServer) invalidate() {
	s.checkMu.Lock()
	s.check = siloCheck{}
	s.checkMu.Unlock()
	s.posters.mu.Lock()
	s.posters.at, s.posters.cards, s.posters.images = time.Time{}, nil, nil
	s.posters.mu.Unlock()
}

// pairedNotSavedWarning is Status.badgarr.warning while the paired link is
// kept in memory only.
const pairedNotSavedWarning = "The paired link is not saved in Silo's storage yet, so the plug-in would lose it if it restarted now. It tries again at every sync; if this stays, unpair and pair again."

// pairedNotSaved says whether the paired link lives in memory only because
// Silo's storage refused it (Syncer.savePaired tries again at every sync).
func (s *Syncer) pairedNotSaved() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paired != nil && s.pairedDirty
}

// Status is GET /api/status (docs/connect.md).
type Status struct {
	Version string        `json:"version"`
	Silo    SiloStatus    `json:"silo"`
	Badgarr BadgarrStatus `json:"badgarr"`
}

// SiloStatus is Status.silo.
type SiloStatus struct {
	Method     string        `json:"method"` // session, apikey or ""
	OK         bool          `json:"ok"`
	Account    string        `json:"account"`
	Server     string        `json:"server"`
	Message    string        `json:"message"`
	Images     int           `json:"images"`
	ImageLimit int           `json:"imageLimit"`
	Connect    *ConnectState `json:"connect"`
}

const notConnected = "Not connected to Silo yet. Press Connect to Silo, then approve the code in Silo."

func (s *runtimeServer) siloStatus(ctx context.Context) SiloStatus {
	cctx, cancel := context.WithTimeout(ctx, statusBudget)
	defer cancel()
	client := s.siloClient(cctx)
	out := SiloStatus{Method: client.Method(), Server: client.BaseURL, ImageLimit: maxLibrarySize, Connect: s.auth.ConnectState()}
	if out.Method == "session" {
		if sess := s.auth.session(cctx); sess != nil {
			out.Account = sess.Account
		}
	}
	if !client.HasCredentials() {
		out.Message = s.notConnectedMessage(ctx, client)
		if plainRemoteHTTP(client.BaseURL) {
			// First, so the page shows it next to Connect to Silo.
			out.Message = siloHTTPWarning(client.BaseURL) + " " + out.Message
		}
		return out
	}
	key := out.Method + "|" + out.Server
	s.checkMu.Lock()
	c := s.check
	s.checkMu.Unlock()
	if c.key != key || time.Since(c.at) > checkCacheFor {
		c = siloCheck{key: key, at: time.Now()}
		c.ok, c.msg, c.images = checkSilo(cctx, client)
		s.checkMu.Lock()
		s.check = c
		s.checkMu.Unlock()
	}
	out.OK, out.Message, out.Images = c.ok, c.msg, c.images
	if out.Method == "session" && !s.auth.Connected(cctx) {
		// Silo ended the sign-in during the check.
		out.Method, out.Account, out.OK = "", "", false
	}
	if plainRemoteHTTP(client.BaseURL) {
		out.Message = strings.TrimSpace(out.Message + " " + siloHTTPWarning(client.BaseURL))
	}
	return out
}

// checkSilo reads what the plug-in needs: the badge image library and the
// admin settings (which only an administrator may read).
func checkSilo(ctx context.Context, client *SiloClient) (bool, string, int) {
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return false, siloProblem(err, client.Method()), 0
	}
	if _, _, err := client.StoredCardOverlays(ctx); err != nil {
		return false, siloProblem(err, client.Method()), len(cfg.Images)
	}
	if !cfg.ImageUploadsAvailable {
		return false, "This Silo server has no storage for badge images, so the plug-in cannot upload badges.", len(cfg.Images)
	}
	return true, "", len(cfg.Images)
}

// siloProblem says in plain words why a Silo call failed.
func siloProblem(err error, method string) string {
	switch statusOf(err) {
	case http.StatusUnauthorized:
		if method == "apikey" {
			return "Silo refused the Silo API key in the plug-in's settings. Check it, or clear it and press Connect to Silo."
		}
		return "Silo refused the plug-in's sign-in. Press Connect to Silo to sign in again."
	case http.StatusForbidden:
		if method == "apikey" {
			return "Silo refused the Silo API key in the plug-in's settings: it must belong to an administrator."
		}
		return "Silo refused the plug-in: the account that approved the sign-in must be an administrator. Disconnect, then connect again and approve with an administrator account."
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Silo did not answer in time."
	}
	return sentence(err.Error())
}

// sentence starts msg with a capital letter and ends it with a full stop.
func sentence(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return msg
	}
	r, n := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[n:]
	if !strings.HasSuffix(msg, ".") && !strings.HasSuffix(msg, "!") && !strings.HasSuffix(msg, "?") && !strings.HasSuffix(msg, "…") {
		msg += "."
	}
	return msg
}

type routesServer struct {
	pluginv1.UnimplementedHttpRoutesServer
	rt     *runtimeServer
	jobs   *jobStore
	sync   *Syncer
	pair   *pairer
	logger hclog.Logger
}

var errNotFound = errors.New("not found")

func jsonResponse(status int, v any) *pluginv1.HandleHTTPResponse {
	body, _ := json.Marshal(v)
	return &pluginv1.HandleHTTPResponse{
		StatusCode: int32(status),
		Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:       body,
	}
}

func errorResponse(status int, err error) *pluginv1.HandleHTTPResponse {
	return jsonResponse(status, map[string]string{"error": sentence(err.Error())})
}

// pictureResponse is a title's picture, which the browser keeps a while.
func pictureResponse(data []byte, contentType string) *pluginv1.HandleHTTPResponse {
	return &pluginv1.HandleHTTPResponse{StatusCode: http.StatusOK, Body: data, Headers: map[string]string{
		"Content-Type": contentType, "Cache-Control": "private, max-age=600", "X-Content-Type-Options": "nosniff",
	}}
}

func message(msg string) map[string]string { return map[string]string{"message": msg} }

func (r *routesServer) Handle(ctx context.Context, req *pluginv1.HandleHTTPRequest) (*pluginv1.HandleHTTPResponse, error) {
	// The host already enforces "access": "admin"; check again so a host
	// misconfiguration never exposes the plug-in's Silo powers.
	viewer, ok := httproute.ViewerOf(req)
	if !ok || !viewer.Admin {
		return errorResponse(http.StatusForbidden, errors.New("administrators only")), nil
	}
	method, path := req.GetMethod(), req.GetPath()
	get, post := method == http.MethodGet, method == http.MethodPost
	switch {
	case get && (path == "/" || path == ""):
		return pageResponse(), nil
	case get && strings.HasPrefix(path, "/assets/"):
		return assetResponse(strings.TrimPrefix(path, "/assets/")), nil
	case get && path == "/licenses":
		return noticesResponse(), nil
	case get && path == "/api/status":
		b := r.sync.Status(ctx)
		b.Pair = r.pair.State()
		if b.Source == sourcePaired && r.sync.pairedNotSaved() {
			b.Warning = strings.TrimSpace(b.Warning + " " + pairedNotSavedWarning)
		}
		return jsonResponse(http.StatusOK, Status{Version: r.rt.manifest.GetVersion(), Silo: r.rt.siloStatus(ctx), Badgarr: b}), nil
	case get && path == "/api/current":
		return r.current(ctx), nil
	case get && strings.HasPrefix(path, "/api/poster-image/"):
		i, err := strconv.Atoi(strings.TrimPrefix(path, "/api/poster-image/"))
		if err != nil {
			return errorResponse(http.StatusNotFound, errors.New("no such poster")), nil
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, ct, err := r.rt.posters.Image(cctx, r.rt.siloClient(ctx), i)
		if err != nil {
			return errorResponse(http.StatusNotFound, err), nil
		}
		return pictureResponse(data, ct), nil
	case get && strings.HasPrefix(path, "/api/title-art/"):
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		data, ct, err := r.rt.posters.Art(cctx, r.rt.siloClient(ctx), strings.TrimPrefix(path, "/api/title-art/"))
		if err != nil {
			return errorResponse(http.StatusNotFound, err), nil
		}
		return pictureResponse(data, ct), nil
	case get && strings.HasPrefix(path, "/api/app-pictures/"):
		n, err := strconv.Atoi(strings.TrimPrefix(path, "/api/app-pictures/"))
		if err != nil {
			return errorResponse(http.StatusNotFound, errNoTitle), nil
		}
		cctx, cancel := context.WithTimeout(ctx, appPicturesFor)
		defer cancel()
		pics, err := r.sync.AppPictures(cctx, r.rt.siloClient(ctx), &r.rt.posters, n)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, pics), nil
	case get && path == "/api/poster":
		client := r.rt.siloClient(ctx)
		if !client.HasCredentials() {
			return errorResponse(http.StatusPreconditionFailed, errNotConnected), nil
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		p, err := r.rt.posters.Random(cctx, client, req.GetQuery().GetFields()["skip"].GetStringValue())
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		p.dress(cctx, client, r.sync, &r.rt.posters)
		return jsonResponse(http.StatusOK, p), nil
	case get && strings.HasPrefix(path, "/api/badge-image/"):
		return r.badgeImage(ctx, strings.TrimPrefix(path, "/api/badge-image/")), nil
	case post && path == "/api/silo/connect":
		st, err := r.rt.auth.Connect(ctx, r.rt.siloClient(ctx))
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		r.rt.invalidate()
		return jsonResponse(http.StatusOK, connectAnswer{UserCode: st.UserCode, Code: st.Code, ActivatePath: st.ActivatePath, ExpiresAt: st.ExpiresAt}), nil
	case post && path == "/api/silo/cancel":
		r.rt.auth.Cancel(ctx)
		return jsonResponse(http.StatusOK, message("Sign-in canceled.")), nil
	case post && path == "/api/silo/disconnect":
		err := r.rt.auth.Disconnect(ctx, r.rt.siloClient(ctx))
		r.rt.invalidate()
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, message("Disconnected from Silo.")), nil
	case post && path == "/api/badgarr/pair":
		var body struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil {
			return errorResponse(http.StatusBadRequest, errors.New("bad request: send {\"url\": \"https://…\"}")), nil
		}
		if _, err := normalizeWebsiteURL(body.URL); err != nil {
			return errorResponse(http.StatusBadRequest, err), nil
		}
		st, err := r.pair.Start(ctx, body.URL)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, pairAnswer{UserCode: st.UserCode, VerifyURL: st.VerifyURL, ExpiresAt: st.ExpiresAt}), nil
	case post && path == "/api/badgarr/pair/cancel":
		r.pair.Cancel()
		return jsonResponse(http.StatusOK, message("Pairing canceled.")), nil
	case post && path == "/api/badgarr/unlink":
		if err := r.sync.Unlink(ctx); errors.Is(err, errLinkInSettings) {
			return errorResponse(http.StatusConflict, err), nil
		} else if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, message("Unlinked from BadgARR. Silo keeps the badges it shows now.")), nil
	case post && path == "/api/badgarr/sync":
		if link, _ := r.sync.link(ctx); link == "" {
			return errorResponse(http.StatusPreconditionFailed, errors.New("pair the plug-in with BadgARR first, or set the BadgARR key in its settings")), nil
		}
		r.sync.Kick(true)
		return jsonResponse(http.StatusAccepted, message("Checking BadgARR now…")), nil
	case get && strings.HasPrefix(path, "/api/jobs/"):
		job := r.jobs.get(strings.TrimPrefix(path, "/api/jobs/"))
		if job == nil {
			return errorResponse(http.StatusNotFound, errors.New("no such sync job (the plug-in may have restarted)")), nil
		}
		return &pluginv1.HandleHTTPResponse{
			StatusCode: http.StatusOK,
			Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
			Body:       job.snapshot(),
		}, nil
	}
	return errorResponse(http.StatusNotFound, errNotFound), nil
}

// connectAnswer answers POST /api/silo/connect.
type connectAnswer struct {
	UserCode     string    `json:"userCode"`
	Code         string    `json:"code"`
	ActivatePath string    `json:"activatePath"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

// pairAnswer answers POST /api/badgarr/pair.
type pairAnswer struct {
	UserCode  string    `json:"userCode"`
	VerifyURL string    `json:"verifyUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// connected returns a client that can call Silo, or the 412 to answer.
func (r *routesServer) connected(ctx context.Context) (*SiloClient, *pluginv1.HandleHTTPResponse) {
	client := r.rt.siloClient(ctx)
	if client.HasCredentials() {
		return client, nil
	}
	return nil, errorResponse(http.StatusPreconditionFailed, errors.New(r.rt.notConnectedMessage(ctx, client)))
}

func (r *routesServer) current(ctx context.Context) *pluginv1.HandleHTTPResponse {
	client, refused := r.connected(ctx)
	if refused != nil {
		return refused
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cur, err := ReadCurrent(cctx, client)
	if err != nil {
		return errorResponse(http.StatusPreconditionFailed, errors.New(siloProblem(err, client.Method())))
	}
	return jsonResponse(http.StatusOK, cur)
}

// badgeImage passes one image of Silo's badge library to the page.
func (r *routesServer) badgeImage(ctx context.Context, ref string) *pluginv1.HandleHTTPResponse {
	if u, err := url.PathUnescape(ref); err == nil {
		ref = u
	}
	if ref == "" || len(ref) > 256 || strings.ContainsAny(ref, "/\\") || ref == "." || ref == ".." {
		return errorResponse(http.StatusNotFound, errNotFound)
	}
	client, refused := r.connected(ctx)
	if refused != nil {
		return refused
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, err := client.DownloadImage(cctx, ref)
	if statusOf(err) == http.StatusNotFound {
		return errorResponse(http.StatusNotFound, errors.New("Silo has no such badge image"))
	}
	if err != nil {
		return errorResponse(http.StatusBadGateway, errors.New(siloProblem(err, client.Method())))
	}
	contentType := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(contentType, "image/webp"), strings.HasPrefix(contentType, "image/png"), strings.HasPrefix(contentType, "image/jpeg"):
	default:
		return errorResponse(http.StatusBadGateway, errors.New("Silo sent something that is not a badge image"))
	}
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":           contentType,
			"Cache-Control":          "private, max-age=3600",
			"X-Content-Type-Options": "nosniff",
		},
		Body: data,
	}
}

func main() {
	// The log lines also go to BadgARR's Logs page (logs.go).
	logRing := badgekit.NewLogRing(badgekit.MaxLogEntries)
	logger := hclog.NewInterceptLogger(&hclog.LoggerOptions{Name: "badgarr"})
	logger.RegisterSink(ringSink{logRing})
	manifest, err := loadManifest()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load manifest: %v\n", err)
		os.Exit(1)
	}
	// "licenses" prints the licences of the software built into the plug-in.
	if len(os.Args) > 1 && os.Args[1] == "licenses" {
		_, _ = os.Stdout.WriteString(badgekit.ThirdPartyNotices)
		return
	}
	// "catalog-manifest" prints the manifest the way a Silo plugin repository
	// index carries it. Silo decodes indexes with encoding/json, so enums
	// must be numbers, not protojson names; the release workflow uses this.
	if len(os.Args) > 1 && os.Args[1] == "catalog-manifest" {
		out, err := catalogManifestJSON(manifest)
		if err != nil {
			fmt.Fprintf(os.Stderr, "catalog manifest: %v\n", err)
			os.Exit(1)
		}
		os.Stdout.Write(out)
		return
	}
	rt := newRuntime(manifest, hostStore{}, logger)
	rt.syncer.logs = logRing
	go rt.syncer.Run(context.Background())
	sdkruntime.Serve(sdkruntime.ServeConfig{
		Logger: logger,
		Servers: sdkruntime.CapabilityServers{
			Runtime:          rt,
			HttpRoutes:       rt.routes(),
			MetadataProvider: newRatingsServer(rt),
		},
	})
}

func loadManifest() (*pluginv1.PluginManifest, error) {
	manifest, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		return nil, fmt.Errorf("load embedded manifest: %w", err)
	}
	if version != "" {
		manifest.Version = strings.TrimPrefix(version, "v")
	}
	executablePath, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve executable path: %w", err)
	}
	binaryData, err := os.ReadFile(executablePath)
	if err != nil {
		return nil, fmt.Errorf("read executable %q: %w", executablePath, err)
	}
	checksum := sha256.Sum256(binaryData)
	manifest.Checksum = hex.EncodeToString(checksum[:])
	if len(manifest.GetSupportedPlatforms()) == 0 {
		manifest.SupportedPlatforms = []*pluginv1.SupportedPlatform{{Os: goruntime.GOOS, Arch: goruntime.GOARCH}}
	}
	return manifest, nil
}

// catalogManifestJSON encodes manifest with encoding/json, the decoder Silo
// uses for repository indexes. The per-binary checksum is left out: the
// index lists one checksum per platform instead.
func catalogManifestJSON(manifest *pluginv1.PluginManifest) ([]byte, error) {
	copied := proto.Clone(manifest).(*pluginv1.PluginManifest)
	copied.Checksum = ""
	return json.Marshal(copied)
}
