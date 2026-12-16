// Command silo-plugin-nuvio-badges is a Silo plugin that imports badge packs
// from nuviobadges.com (Nuvio badge JSON) into Silo's Poster badges.
package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/proto"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/httproute"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimedefault"
)

// version is set at build time: -ldflags "-X main.version=1.2.3".
var version string

//go:embed manifest.json
var manifestJSON []byte

//go:embed web/index.html
var indexHTML []byte

const defaultServerURL = "http://127.0.0.1:8090"

type settings struct {
	APIKey    string
	ServerURL string
	// BadgarrLink is the secret sync link from a Badgarr website.
	BadgarrLink string
}

type runtimeServer struct {
	runtimedefault.Server
	manifest *pluginv1.PluginManifest

	mu     sync.RWMutex
	cfg    settings
	syncer *Syncer
}

func (s *runtimeServer) badgarrLink() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.BadgarrLink
}

func (s *runtimeServer) GetManifest(context.Context, *pluginv1.GetManifestRequest) (*pluginv1.GetManifestResponse, error) {
	return &pluginv1.GetManifestResponse{Manifest: s.manifest}, nil
}

// Configure receives the admin's saved settings. The API key is a secret:
// it is kept in memory only.
func (s *runtimeServer) Configure(_ context.Context, req *pluginv1.ConfigureRequest) (*pluginv1.ConfigureResponse, error) {
	var cfg settings
	for _, entry := range req.GetConfig() {
		if entry.GetValue() == nil {
			continue
		}
		fields := entry.GetValue().GetFields()
		switch entry.GetKey() {
		case "silo":
			cfg.APIKey = strings.TrimSpace(fields["api_key"].GetStringValue())
			cfg.ServerURL = strings.TrimRight(strings.TrimSpace(fields["server_url"].GetStringValue()), "/")
		case "badgarr":
			cfg.BadgarrLink = strings.TrimSpace(fields["link"].GetStringValue())
		}
	}
	s.mu.Lock()
	changed := s.cfg != cfg
	s.cfg = cfg
	syncer := s.syncer
	s.mu.Unlock()
	if changed && syncer != nil {
		syncer.Kick(false)
	}
	return &pluginv1.ConfigureResponse{}, nil
}

func (s *runtimeServer) siloClient(ctx context.Context) *SiloClient {
	s.mu.RLock()
	cfg := s.cfg
	s.mu.RUnlock()
	base := cfg.ServerURL
	if base == "" {
		if host := sdkruntime.Host(); host != nil {
			hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if info, err := host.GetHostInfo(hctx); err == nil {
				base = firstNonEmpty(info.InternalBaseURL, info.PublicBaseURL)
			}
			cancel()
		}
	}
	if base == "" {
		base = defaultServerURL
	}
	return &SiloClient{BaseURL: strings.TrimRight(base, "/"), APIKey: cfg.APIKey, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type routesServer struct {
	pluginv1.UnimplementedHttpRoutesServer
	rt     *runtimeServer
	jobs   *jobStore
	shelf  *Shelf
	sync   *Syncer
	logger hclog.Logger
}

// lockedPaths change which badges Silo shows; Badgarr's lock blocks them.
var lockedPaths = map[string]bool{"/api/apply": true, "/api/use": true, "/api/delete": true, "/api/cleanup": true}

func jsonResponse(status int, v any) *pluginv1.HandleHTTPResponse {
	body, _ := json.Marshal(v)
	return &pluginv1.HandleHTTPResponse{
		StatusCode: int32(status),
		Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:       body,
	}
}

func errorResponse(status int, err error) *pluginv1.HandleHTTPResponse {
	return jsonResponse(status, map[string]string{"error": err.Error()})
}

func (r *routesServer) Handle(ctx context.Context, req *pluginv1.HandleHTTPRequest) (*pluginv1.HandleHTTPResponse, error) {
	// The host already enforces "access": "admin"; check again so a host
	// misconfiguration never exposes the admin key's powers.
	viewer, ok := httproute.ViewerOf(req)
	if !ok || !viewer.Admin {
		return errorResponse(http.StatusForbidden, fmt.Errorf("administrators only")), nil
	}
	path := req.GetPath()
	if req.GetMethod() == http.MethodPost && lockedPaths[path] && r.sync != nil && r.sync.Locked(ctx) {
		return errorResponse(http.StatusLocked, fmt.Errorf("Badgarr manages this server's badges, so they are changed there. To change them here, turn off \"Lock badges in Silo\" for this server in Badgarr")), nil
	}
	switch {
	case req.GetMethod() == http.MethodGet && (path == "/" || path == ""):
		return &pluginv1.HandleHTTPResponse{
			StatusCode: http.StatusOK,
			Headers: map[string]string{
				"Content-Type":  "text/html; charset=utf-8",
				"Cache-Control": "no-store",
			},
			Body: indexHTML,
		}, nil
	case req.GetMethod() == http.MethodGet && path == "/api/status":
		return r.status(ctx), nil
	case req.GetMethod() == http.MethodGet && path == "/api/badgarr":
		if r.sync == nil {
			return jsonResponse(http.StatusOK, SyncStatus{}), nil
		}
		return jsonResponse(http.StatusOK, r.sync.Status(ctx)), nil
	case req.GetMethod() == http.MethodPost && path == "/api/badgarr/sync":
		if r.sync == nil || r.rt.badgarrLink() == "" {
			return errorResponse(http.StatusPreconditionFailed, fmt.Errorf("paste a Badgarr sync link in this plug-in's settings first")), nil
		}
		r.sync.Kick(true)
		return jsonResponse(http.StatusAccepted, map[string]string{"message": "Syncing with Badgarr…"}), nil
	case req.GetMethod() == http.MethodGet && path == "/api/packs":
		refresh := false
		if q := req.GetQuery(); q != nil {
			if v, ok := q.GetFields()["refresh"]; ok {
				refresh = queryString(v) != ""
			}
		}
		cat, err := LoadCatalog(ctx, refresh)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, cat), nil
	case req.GetMethod() == http.MethodGet && path == "/api/targets":
		return jsonResponse(http.StatusOK, map[string]any{"targets": Targets, "badges": BadgeLabels}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/preview":
		return r.preview(ctx, req.GetBody()), nil
	case req.GetMethod() == http.MethodGet && path == "/api/settings":
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			return ReadBadgeSettings(c, client)
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/settings":
		var body struct {
			Level float64 `json:"level"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err)), nil
		}
		if r.jobs.running() {
			return errorResponse(http.StatusConflict, fmt.Errorf("another job is running; try again when it finishes")), nil
		}
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			saved, err := SaveBadgeSize(c, client, body.Level)
			if err != nil {
				return nil, err
			}
			out := SizeResult{BadgeSettings: saved}
			current, err := currentImageScale(c, client)
			if err != nil || math.Abs(current-saved.ImageScale) < 0.02 {
				return out, nil
			}
			// The artwork scale changed: redraw the imported badge images.
			job := &Job{ID: newJobID(), State: "running", Started: time.Now(), Log: []string{}}
			r.jobs.add(job)
			go func(scale float64) {
				jctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				runRescale(jctx, client, job, scale)
			}(saved.ImageScale)
			out.Job = job.ID
			return out, nil
		}), nil
	case req.GetMethod() == http.MethodGet && path == "/api/ratings":
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			return ReadRatings(c, client)
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/ratings":
		var body struct {
			Ratings []RatingState `json:"ratings"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err)), nil
		}
		if r.jobs.running() {
			return errorResponse(http.StatusConflict, fmt.Errorf("another job is running; try again when it finishes")), nil
		}
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			msg, err := SaveRatings(c, client, body.Ratings)
			if err != nil {
				return nil, err
			}
			return map[string]string{"message": msg}, nil
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/use":
		var body struct {
			Uses         []Use `json:"uses"`
			FillCombined bool  `json:"fillCombined"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err)), nil
		}
		if r.jobs.running() {
			return errorResponse(http.StatusConflict, fmt.Errorf("a job is running; try again when it finishes")), nil
		}
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			msg, err := ApplyImages(c, client, body.Uses, body.FillCombined)
			if err != nil {
				return nil, err
			}
			return map[string]string{"message": msg}, nil
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/cleanup":
		if r.jobs.running() {
			return errorResponse(http.StatusConflict, fmt.Errorf("a job is running; try again when it finishes")), nil
		}
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			refs, err := UnusedImages(c, client)
			if err != nil {
				return nil, err
			}
			if len(refs) == 0 {
				return map[string]string{"message": "Every imported image is in use; nothing to free."}, nil
			}
			msg, err := DeleteImages(c, client, refs)
			if err != nil {
				return nil, err
			}
			return map[string]string{"message": msg}, nil
		}), nil
	case req.GetMethod() == http.MethodGet && path == "/api/shelf":
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		entries, err := r.shelf.List(cctx)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, map[string]any{"packs": entries}), nil
	case req.GetMethod() == http.MethodGet && strings.HasPrefix(path, "/api/shelf/"):
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		recipe, err := r.shelf.Get(cctx, strings.TrimPrefix(path, "/api/shelf/"))
		if err != nil {
			return errorResponse(http.StatusNotFound, err), nil
		}
		return jsonResponse(http.StatusOK, recipe), nil
	case req.GetMethod() == http.MethodPost && path == "/api/shelf-forget":
		var body struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil || body.ID == "" {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request")), nil
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := r.shelf.Forget(cctx, body.ID); err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, map[string]string{"message": "Forgotten."}), nil
	case req.GetMethod() == http.MethodGet && path == "/api/favorites":
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		list, err := r.shelf.Favorites(cctx)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, map[string]any{"favorites": list}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/favorite":
		var body struct {
			Pack string `json:"pack"`
			On   bool   `json:"on"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil || body.Pack == "" {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request")), nil
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		list, err := r.shelf.SetFavorite(cctx, body.Pack, body.On)
		if err != nil {
			return errorResponse(http.StatusBadGateway, err), nil
		}
		return jsonResponse(http.StatusOK, map[string]any{"favorites": list}), nil
	case req.GetMethod() == http.MethodGet && path == "/api/library":
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			return ListLibrary(c, client, r.shelf)
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/delete":
		var body struct {
			Refs []string `json:"refs"`
		}
		if err := json.Unmarshal(req.GetBody(), &body); err != nil {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err)), nil
		}
		if r.jobs.running() {
			return errorResponse(http.StatusConflict, fmt.Errorf("an import is running; delete once it finishes")), nil
		}
		return r.withClient(ctx, func(c context.Context, client *SiloClient) (any, error) {
			msg, err := DeleteImages(c, client, body.Refs)
			if err != nil {
				return nil, err
			}
			return map[string]string{"message": msg}, nil
		}), nil
	case req.GetMethod() == http.MethodPost && path == "/api/image":
		return r.image(ctx, req.GetBody()), nil
	case req.GetMethod() == http.MethodPost && path == "/api/apply":
		return r.apply(ctx, req.GetBody()), nil
	case req.GetMethod() == http.MethodGet && strings.HasPrefix(path, "/api/jobs/"):
		job := r.jobs.get(strings.TrimPrefix(path, "/api/jobs/"))
		if job == nil {
			return errorResponse(http.StatusNotFound, fmt.Errorf("no such import (the plugin may have restarted)")), nil
		}
		return &pluginv1.HandleHTTPResponse{
			StatusCode: http.StatusOK,
			Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
			Body:       job.snapshot(),
		}, nil
	}
	return errorResponse(http.StatusNotFound, fmt.Errorf("not found")), nil
}

// queryString reads a query value the host sent as a string or a list.
func queryString(v interface {
	GetStringValue() string
}) string {
	return v.GetStringValue()
}

func (r *routesServer) status(ctx context.Context) *pluginv1.HandleHTTPResponse {
	client := r.rt.siloClient(ctx)
	out := map[string]any{"server": client.BaseURL, "configured": client.APIKey != "", "version": r.rt.manifest.GetVersion()}
	if client.APIKey == "" {
		out["ok"] = false
		out["message"] = "Add an administrator API key in this plugin's settings (Admin > Plugins > Badgarr)."
		return jsonResponse(http.StatusOK, out)
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cfg, err := client.OverlayConfig(cctx)
	if err != nil {
		out["ok"] = false
		out["message"] = err.Error()
		return jsonResponse(http.StatusOK, out)
	}
	if _, _, err := client.StoredCardOverlays(cctx); err != nil {
		out["ok"] = false
		out["message"] = "The API key cannot read admin settings; it must belong to an administrator. " + err.Error()
		return jsonResponse(http.StatusOK, out)
	}
	out["ok"] = cfg.ImageUploadsAvailable
	out["images"] = len(cfg.Images)
	out["imageLimit"] = maxLibrarySize
	if !cfg.ImageUploadsAvailable {
		out["message"] = "This Silo server has no storage for badge images, so packs cannot be imported."
	}
	return jsonResponse(http.StatusOK, out)
}

type previewRequest struct {
	URL  string `json:"url"`
	JSON string `json:"json"`
	Name string `json:"name"`
}

func (r *routesServer) preview(ctx context.Context, body []byte) *pluginv1.HandleHTTPResponse {
	var req previewRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err))
	}
	data := []byte(req.JSON)
	if strings.TrimSpace(req.JSON) == "" {
		if strings.TrimSpace(req.URL) == "" {
			return errorResponse(http.StatusBadRequest, fmt.Errorf("give a pack URL or paste its JSON"))
		}
		fetched, err := fetchURL(ctx, req.URL, 16<<20)
		if err != nil {
			return errorResponse(http.StatusBadGateway, fmt.Errorf("cannot download the pack: %w", err))
		}
		data = fetched
	}
	pack, err := ParsePack(data)
	if err != nil {
		return errorResponse(http.StatusUnprocessableEntity, err)
	}
	rows := BuildMapping(pack)
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Status]++
	}
	return jsonResponse(http.StatusOK, map[string]any{"name": req.Name, "rows": rows, "counts": counts})
}

// withClient runs fn against Silo with the configured API key and answers
// its result as JSON.
func (r *routesServer) withClient(ctx context.Context, fn func(context.Context, *SiloClient) (any, error)) *pluginv1.HandleHTTPResponse {
	client := r.rt.siloClient(ctx)
	if client.APIKey == "" {
		return errorResponse(http.StatusPreconditionFailed, fmt.Errorf("add an administrator API key in this plugin's settings first"))
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := fn(cctx, client)
	if err != nil {
		return errorResponse(http.StatusBadGateway, err)
	}
	return jsonResponse(http.StatusOK, out)
}

// image downloads one badge image for the page, which renders SVG badges to
// PNG itself. Going through the plugin avoids the browser's cross-site rules.
func (r *routesServer) image(ctx context.Context, body []byte) *pluginv1.HandleHTTPResponse {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err))
	}
	data, err := loadImage(ctx, req.URL)
	if err != nil {
		return errorResponse(http.StatusBadGateway, fmt.Errorf("cannot download the image: %w", err))
	}
	contentType := http.DetectContentType(data)
	if looksLikeSVG(data) {
		contentType = "image/svg+xml"
	}
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":  contentType,
			"Cache-Control": "no-store",
		},
		Body: data,
	}
}

func (r *routesServer) apply(ctx context.Context, body []byte) *pluginv1.HandleHTTPResponse {
	var req ApplyRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return errorResponse(http.StatusBadRequest, fmt.Errorf("bad request: %w", err))
	}
	if err := req.validate(); err != nil {
		return errorResponse(http.StatusUnprocessableEntity, err)
	}
	if r.jobs.running() {
		return errorResponse(http.StatusConflict, fmt.Errorf("an import is already running"))
	}
	client := r.rt.siloClient(ctx)
	if client.APIKey == "" {
		return errorResponse(http.StatusPreconditionFailed, fmt.Errorf("add an administrator API key in this plugin's settings first"))
	}
	job := &Job{ID: newJobID(), State: "running", Started: time.Now(), Log: []string{}}
	r.jobs.add(job)
	go func() {
		jctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		runApply(jctx, client, req, job, r.shelf)
		r.logger.Info("nuvio badge import finished", "job", job.ID, "state", job.State)
	}()
	return jsonResponse(http.StatusAccepted, map[string]string{"job": job.ID})
}

func main() {
	logger := hclog.New(&hclog.LoggerOptions{Name: "nuvio-badges"})
	manifest, err := loadManifest()
	if err != nil {
		fmt.Fprintf(os.Stderr, "load manifest: %v\n", err)
		os.Exit(1)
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
	rt := &runtimeServer{manifest: manifest}
	jobs := &jobStore{jobs: map[string]*Job{}}
	syncer := newSyncer(rt, jobs, hostStore{}, logger)
	rt.syncer = syncer
	go syncer.Run(context.Background())
	sdkruntime.Serve(sdkruntime.ServeConfig{
		Logger: logger,
		Servers: sdkruntime.CapabilityServers{
			Runtime:    rt,
			HttpRoutes: &routesServer{rt: rt, jobs: jobs, shelf: &Shelf{store: hostStore{}}, sync: syncer, logger: logger},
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
