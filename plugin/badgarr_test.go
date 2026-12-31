package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtimehost"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// memStore is instance state in memory, with the host's limits.
type memStore struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (s *memStore) Read(_ context.Context, key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	return v, ok, nil
}

func (s *memStore) Write(_ context.Context, key string, value []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(value) > 256<<10 || len(s.m) >= 256 && s.m[key] == nil {
		return context.DeadlineExceeded
	}
	s.m[key] = append([]byte(nil), value...)
	return nil
}

func (s *memStore) get(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.m[key])
}

// fakeSilo keeps an image library and the Poster badges setting, and signs
// devices in like Silo's device login.
type fakeSilo struct {
	mu      sync.Mutex
	images  map[string][]byte
	names   map[string]string
	stored  string
	uploads int

	apiKey       string
	access       map[string]bool
	refresh      map[string]bool
	seq          int
	starts       int
	refreshes    int
	device       *fakeDevice
	needProfile  bool // admin routes need X-Profile-Id 7 (the primary profile)
	poster       []byte
	primaryPIN   bool
	profileCalls int
	lastAuth     string
	lastProfile  string
	logouts      int
}

type fakeDevice struct {
	code   string
	status string
	opened bool
}

func newFakeSilo() *fakeSilo {
	return &fakeSilo{images: map[string][]byte{}, names: map[string]string{}, access: map[string]bool{}, refresh: map[string]bool{}}
}

func (f *fakeSilo) lock(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// issue makes a new token pair; f.mu is held.
func (f *fakeSilo) issue() map[string]any {
	f.seq++
	a, r := fmt.Sprintf("access-%d", f.seq), fmt.Sprintf("refresh-%d", f.seq)
	f.access[a], f.refresh[r] = true, true
	return map[string]any{"access_token": a, "refresh_token": r, "expires_in": 3600}
}

func (f *fakeSilo) setDevice(status string) { f.lock(func() { f.device.status = status }) }

// siloCounts is what the fake Silo saw, read under its lock.
type siloCounts struct {
	starts, refreshes, logouts, profileCalls, uploads int
	lastAuth, lastProfile, device                     string
}

func (f *fakeSilo) counts() siloCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := siloCounts{starts: f.starts, refreshes: f.refreshes, logouts: f.logouts, profileCalls: f.profileCalls,
		uploads: f.uploads, lastAuth: f.lastAuth, lastProfile: f.lastProfile}
	if f.device != nil {
		c.device = f.device.status
	}
	return c
}

func (f *fakeSilo) doc(t *testing.T) map[string]any {
	t.Helper()
	var doc map[string]any
	f.lock(func() { _ = json.Unmarshal([]byte(f.stored), &doc) })
	if doc == nil {
		t.Fatal("no Poster badges document stored")
	}
	return doc
}

func (f *fakeSilo) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		reply := func(status int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(v)
		}
		problem := func(status int, detail string) {
			reply(status, map[string]any{"status": status, "title": http.StatusText(status), "detail": detail})
		}
		if strings.HasPrefix(r.URL.Path, "/api/v2/auth/") {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			switch r.URL.Path {
			case "/api/v2/auth/device/start":
				if body["device_name"] != "BadgARR plug-in" || body["device_platform"] != "silo-plugin" {
					problem(422, "unexpected device")
					return
				}
				f.starts++
				f.device = &fakeDevice{code: fmt.Sprintf("dc-%d", f.starts), status: "pending"}
				reply(http.StatusCreated, map[string]any{
					"device_code": f.device.code, "user_code": "4821-7730", "match_code": "warm pony",
					"verification_uri": "http://silo.internal/activate", "verification_uri_complete": "http://silo.internal/activate?code=48217730",
					"expires_at": time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339Nano), "expires_in": 900, "interval": 0,
				})
			case "/api/v2/auth/device/poll":
				d := f.device
				if d == nil || body["device_code"] != d.code {
					problem(404, "unknown device code")
					return
				}
				out := map[string]any{"status": d.status, "poll_after": 0, "opened": d.opened}
				switch d.status {
				case "pending":
					out["expires_at"] = time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339Nano)
					d.opened = true
				case "approved":
					tokens := f.issue()
					tokens["user"] = map[string]any{"id": "1", "username": "admin", "display_name": "The Admin"}
					out["tokens"] = tokens
					d.status = "consumed"
				}
				reply(http.StatusOK, out)
			case "/api/v2/auth/device/cancel":
				if f.device != nil && body["device_code"] == f.device.code {
					f.device.status = "canceled"
				}
				reply(http.StatusOK, map[string]any{"status": "canceled"})
			case "/api/v2/auth/refresh":
				f.refreshes++
				if !f.refresh[body["refresh_token"]] {
					problem(401, "session_expired")
					return
				}
				delete(f.refresh, body["refresh_token"])
				reply(http.StatusOK, f.issue())
			case "/api/v2/auth/logout":
				f.logouts++
				delete(f.access, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
				delete(f.refresh, body["refresh_token"])
				w.WriteHeader(http.StatusNoContent)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}

		if strings.HasPrefix(r.URL.Path, "/posters/") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(f.poster)
			return
		}
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || (token != f.apiKey && !f.access[token]) {
			problem(401, "invalid_token")
			return
		}
		f.lastAuth, f.lastProfile = token, r.Header.Get("X-Profile-Id")
		if r.URL.Path == "/api/v2/profiles" {
			f.profileCalls++
			reply(http.StatusOK, map[string]any{"items": []map[string]any{
				{"id": "8", "name": "Kid", "has_pin": false, "is_primary": false},
				{"id": 7, "name": "Owner", "has_pin": f.primaryPIN, "is_primary": true},
			}})
			return
		}
		if f.needProfile && token != f.apiKey && strings.HasPrefix(r.URL.Path, "/api/v2/admin/") && r.Header.Get("X-Profile-Id") != "7" {
			problem(403, "main_profile_required")
			return
		}
		switch {
		case r.URL.Path == "/api/v2/settings/overlay-config":
			list := []OverlayImage{}
			for ref, name := range f.names {
				list = append(list, OverlayImage{Ref: ref, Name: name})
			}
			sort.Slice(list, func(i, j int) bool { return list[i].Ref < list[j].Ref })
			reply(http.StatusOK, map[string]any{"image_uploads_available": true, "images": list})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/admin/overlay-images":
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				w.WriteHeader(400)
				return
			}
			file, _, _ := r.FormFile("file")
			data, _ := io.ReadAll(file)
			sum := sha256.Sum256(data)
			ref := hex.EncodeToString(sum[:6]) + ".png"
			f.images[ref], f.names[ref] = data, r.FormValue("name")
			f.uploads++
			reply(http.StatusCreated, OverlayImage{Ref: ref})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/overlay-images/"):
			data, ok := f.images[strings.TrimPrefix(r.URL.Path, "/api/v2/overlay-images/")]
			if !ok {
				problem(404, "no such image")
				return
			}
			_, _ = w.Write(data)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v2/admin/overlay-images/"):
			ref := strings.TrimPrefix(r.URL.Path, "/api/v2/admin/overlay-images/")
			delete(f.images, ref)
			delete(f.names, ref)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/catalog":
			q := r.URL.Query()
			if q.Get("sort") != "-added_at" || q.Get("image_size") != "small" {
				problem(422, "unexpected query")
				return
			}
			items := []map[string]any{}
			if q.Get("type") == "movie" {
				items = append(items,
					map[string]any{"content_id": "movie:heat-1995", "type": "movie", "title": "Heat", "year": 1995, "poster_url": "/posters/heat.png",
						"overlay_summary": map[string]any{"resolution": "4K", "hdr": "Dolby Vision", "multi_audio": true}, "rating_imdb": 8.3, "rating_rt_critic": 87},
					// A second file of the same movie: the samples show the title once.
					map[string]any{"content_id": "movie:heat-1995-hd", "type": "movie", "title": "Heat", "year": 1995, "poster_url": "/posters/heat.png",
						"overlay_summary": map[string]any{"resolution": "1080p"}},
					map[string]any{"content_id": "movie:no-poster", "type": "movie", "title": "No poster"},
					map[string]any{"content_id": "movie:alien-1979", "type": "movie", "title": "Alien", "year": 1979, "poster_url": "/posters/alien.png",
						"overlay_summary": map[string]any{"resolution": "1080p", "audio": "DTS-HD MA", "audio_channels": "5.1", "video_codec": "H.264"}})
			} else {
				items = append(items, map[string]any{"content_id": "episode:x", "type": "episode", "title": "Pilot", "series_title": "MobLand",
					"season_number": 1, "episode_number": 2, "poster_url": "/posters/still.png", "series_poster_url": "/posters/mobland.png"})
			}
			reply(http.StatusOK, map[string]any{"items": items})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/catalog/items/"):
			if strings.Contains(r.URL.Path, "heat") {
				reply(http.StatusOK, map[string]any{"versions": []map[string]any{{"file_name": "Heat.1995.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.Atmos.7.1-GRP.mkv"}}})
				return
			}
			reply(http.StatusOK, map[string]any{"versions": []map[string]any{{"id": "v1"}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e"`)
			reply(http.StatusOK, map[string]string{cardOverlaysKey: f.stored})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			var v struct{ Value string }
			_ = json.NewDecoder(r.Body).Decode(&v)
			f.stored = v.Value
			reply(http.StatusOK, map[string]any{})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

// fakeSite is a BadgARR website: pairing and a sync link.
type fakeSite struct {
	mu        sync.Mutex
	srv       *httptest.Server
	start     badgekit.PairStartRequest
	pair      string // pending, approved, denied
	collected bool
	revision  string
	locked    bool
	apply     map[string]any
	fetches   map[string]int
	reports   []badgekit.SyncReport
	samples   []badgekit.Sample
	style     *badgekit.PosterStyle
	logs      []badgekit.LogEntry
	logsCode  int // the logs endpoint answers this status (0: 200)
	paused    bool
}

func newFakeSite(t *testing.T) *fakeSite {
	s := &fakeSite{pair: "pending", revision: "r1", fetches: map[string]int{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeSite) lock(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *fakeSite) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/pair/start":
		_ = json.NewDecoder(r.Body).Decode(&s.start)
		reply(http.StatusCreated, badgekit.PairStart{
			DeviceCode: "pdc", UserCode: "1234-5678", VerifyURL: s.srv.URL + "/#/pair?code=12345678",
			ExpiresAt: time.Now().Add(15 * time.Minute), Interval: 0,
		})
	case r.Method == http.MethodPost && r.URL.Path == "/pair/poll":
		var body badgekit.PairPollRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case body.DeviceCode != "pdc":
			reply(http.StatusNotFound, map[string]string{"error": "unknown code"})
		case s.pair == badgekit.PairApproved && s.collected:
			reply(http.StatusOK, badgekit.PairPoll{Status: badgekit.PairConsumed})
		case s.pair == badgekit.PairApproved:
			s.collected = true
			reply(http.StatusOK, badgekit.PairPoll{Status: badgekit.PairApproved, Link: s.srv.URL + "/sync/bgr_good", Server: "Living room", Profile: "Prism"})
		default:
			reply(http.StatusOK, badgekit.PairPoll{Status: s.pair})
		}
	case r.Method == http.MethodGet && (r.URL.Path == "/sync/bgr_good" || r.URL.Path == "/sync/bgr_other"):
		s.fetches[r.URL.Path]++
		if r.Header.Get("If-None-Match") == `"`+s.revision+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		server := "Living room"
		if r.URL.Path == "/sync/bgr_other" {
			server = "Kitchen"
		}
		w.Header().Set("ETag", `"`+s.revision+`"`)
		reply(http.StatusOK, map[string]any{
			"format": 1, "badgarr": "0.2.0", "url": "http://badgarr.test", "server": server, "locked": s.locked, "checkSeconds": 600, "paused": s.paused,
			"profile": map[string]any{"id": 1, "name": "Prism"}, "revision": s.revision, "apply": s.apply,
		})
	case r.Method == http.MethodPost && r.URL.Path == "/sync/bgr_good/logs":
		if s.logsCode != 0 {
			w.WriteHeader(s.logsCode)
			return
		}
		var rep badgekit.LogReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		s.logs = append(s.logs, rep.Entries...)
		reply(http.StatusOK, map[string]string{"message": "Thanks."})
	case r.Method == http.MethodPost && r.URL.Path == "/sync/bgr_good/samples":
		var rep badgekit.SamplesReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		s.samples, s.style = rep.Items, rep.Style
		reply(http.StatusOK, map[string]string{"message": "Thanks."})
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sync/") && strings.HasSuffix(r.URL.Path, "/report"):
		var rep badgekit.SyncReport
		_ = json.NewDecoder(r.Body).Decode(&rep)
		s.reports = append(s.reports, rep)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *fakeSite) lastReport(t *testing.T) badgekit.SyncReport {
	t.Helper()
	var rep badgekit.SyncReport
	s.lock(func() {
		if len(s.reports) == 0 {
			t.Fatal("no report")
		}
		rep = s.reports[len(s.reports)-1]
	})
	return rep
}

func testPNG(t *testing.T, c color.Color) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 60, 20))
	for x := 5; x < 55; x++ {
		for y := 4; y < 16; y++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// newTestRuntime wires the plug-in like main does, against siloURL, with
// fast polling.
func newTestRuntime(t *testing.T, siloURL string) (*runtimeServer, *memStore) {
	t.Helper()
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	m.Version = "0.9.0"
	store := &memStore{m: map[string][]byte{}}
	rt := newRuntime(m, store, hclog.NewNullLogger())
	rt.auth.pollMin = 5 * time.Millisecond
	rt.pair.pollMin = 5 * time.Millisecond
	rt.syncer.collect = nil // TestPosterSamples turns them on
	rt.hostInfoFn = func(context.Context) (*runtimehost.HostInfo, error) {
		return &runtimehost.HostInfo{InternalBaseURL: siloURL, PublicBaseURL: "https://silo.example/", HostName: "Living room Silo", HostRole: "api"}, nil
	}
	return rt, store
}

// configure saves the plug-in's settings as an admin would: the Silo API
// key and the BadgARR key of "Set up once".
func configure(t *testing.T, rt *runtimeServer, apiKey, link string) {
	t.Helper()
	setup, _ := structpb.NewStruct(map[string]any{"badgarr_key": link, "silo_api_key": apiKey, "server_url": ""})
	if _, err := rt.Configure(context.Background(), &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup", Value: setup}}}); err != nil {
		t.Fatal(err)
	}
}

// configureLegacy saves the settings 0.3 and 0.4 had: an API key in "silo"
// and a sync link in "badgarr".
func configureLegacy(t *testing.T, rt *runtimeServer, apiKey, link string) {
	t.Helper()
	silo, _ := structpb.NewStruct(map[string]any{"api_key": apiKey, "server_url": ""})
	bg, _ := structpb.NewStruct(map[string]any{"link": link})
	if _, err := rt.Configure(context.Background(), &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "silo", Value: silo}, {Key: "badgarr", Value: bg}}}); err != nil {
		t.Fatal(err)
	}
}

var adminHeaders = map[string]string{"X-Silo-User-Id": "1", "X-Silo-User-Role": "admin"}

// call sends one request to the page's API and decodes a JSON object answer.
func call(t *testing.T, rt *runtimeServer, method, path string, body any) (*pluginv1.HandleHTTPResponse, map[string]any) {
	t.Helper()
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	resp, err := rt.routes().Handle(context.Background(), &pluginv1.HandleHTTPRequest{Method: method, Path: path, Headers: adminHeaders, Body: data})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(resp.GetBody(), &out)
	return resp, out
}

func status(t *testing.T, rt *runtimeServer) (silo, badgarr map[string]any) {
	t.Helper()
	resp, out := call(t, rt, http.MethodGet, "/api/status", nil)
	if resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("status: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if out["version"] != "0.9.0" {
		t.Fatalf("version %v", out["version"])
	}
	return out["silo"].(map[string]any), out["badgarr"].(map[string]any)
}

func keysOf(m map[string]any) string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ",")
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// signIn runs Connect to Silo and approves it in the fake Silo.
func signIn(t *testing.T, rt *runtimeServer, silo *fakeSilo) {
	t.Helper()
	if resp, _ := call(t, rt, http.MethodPost, "/api/silo/connect", nil); resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("connect: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	silo.setDevice("approved")
	eventually(t, "the sign-in", func() bool { return rt.auth.Connected(context.Background()) })
}

const (
	siloKeys    = "account,connect,imageLimit,images,message,method,ok,server"
	badgarrKeys = "badgarrName,badgarrUrl,every,job,lastApplied,lastCheck,linked,locked,message,nextCheck,ok,pair,profile,revision,running,server,source,warning"
)

func TestSiloDeviceSignIn(t *testing.T) {
	silo := newFakeSilo()
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, store := newTestRuntime(t, srv.URL)
	ctx := context.Background()

	sl, bg := status(t, rt)
	if keysOf(sl) != siloKeys || keysOf(bg) != badgarrKeys {
		t.Fatalf("status keys:\n%s\n%s", keysOf(sl), keysOf(bg))
	}
	if sl["method"] != "" || sl["ok"] != false || sl["connect"] != nil || sl["message"] != notConnected || sl["server"] != srv.URL || sl["imageLimit"] != float64(256) {
		t.Fatalf("not connected: %v", sl)
	}
	if bg["linked"] != false || bg["source"] != "" || bg["pair"] != nil || bg["lastCheck"] != nil || bg["every"] != float64(600) {
		t.Fatalf("not linked: %v", bg)
	}
	if resp, out := call(t, rt, http.MethodGet, "/api/current", nil); resp.GetStatusCode() != http.StatusPreconditionFailed || out["error"] == nil {
		t.Fatalf("current without credentials: %d %s", resp.GetStatusCode(), resp.GetBody())
	}

	resp, out := call(t, rt, http.MethodPost, "/api/silo/connect", nil)
	if resp.GetStatusCode() != http.StatusOK || keysOf(out) != "activatePath,code,expiresAt,userCode" ||
		out["userCode"] != "4821-7730" || out["code"] != "48217730" || out["activatePath"] != "/activate?code=48217730" {
		t.Fatalf("connect: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if exp, err := time.Parse(time.RFC3339Nano, out["expiresAt"].(string)); err != nil || time.Until(exp) < 10*time.Minute {
		t.Fatalf("expiresAt %v", out["expiresAt"])
	}
	// A second press while the code waits shows the same code.
	if _, again := call(t, rt, http.MethodPost, "/api/silo/connect", nil); again["code"] != "48217730" || silo.counts().starts != 1 {
		t.Fatalf("second connect started another sign-in: %v (%d starts)", again, silo.counts().starts)
	}
	eventually(t, "opened", func() bool { c := rt.auth.ConnectState(); return c != nil && c.State == stateOpened })
	sl, _ = status(t, rt)
	conn, _ := sl["connect"].(map[string]any)
	if keysOf(conn) != "activatePath,code,expiresAt,message,state,userCode" || conn["state"] != "opened" || conn["code"] != "48217730" {
		t.Fatalf("connect state: %v", sl["connect"])
	}

	silo.setDevice("approved")
	eventually(t, "the sign-in", func() bool { return rt.auth.Connected(ctx) })
	var sess SiloSession
	if err := json.Unmarshal([]byte(store.get(siloSessionKey)), &sess); err != nil {
		t.Fatal(err)
	}
	if sess.AccessToken != "access-1" || sess.RefreshToken != "refresh-1" || sess.Account != "admin" || time.Until(sess.Expires) < 50*time.Minute {
		t.Fatalf("stored session: %+v", sess)
	}
	sl, _ = status(t, rt)
	if sl["method"] != "session" || sl["ok"] != true || sl["account"] != "admin" || sl["connect"] != nil || sl["message"] != "" {
		t.Fatalf("signed in: %v", sl)
	}
	if silo.counts().lastAuth != "access-1" {
		t.Fatalf("Silo saw bearer %q", silo.counts().lastAuth)
	}

	// Silo refuses the access token: one refresh, then the call goes on.
	client := rt.siloClient(ctx)
	silo.lock(func() { delete(silo.access, "access-1") })
	if _, _, err := client.StoredCardOverlays(ctx); err != nil {
		t.Fatal(err)
	}
	if silo.counts().refreshes != 1 || silo.counts().lastAuth != "access-2" {
		t.Fatalf("after a 401: %d refreshes, bearer %q", silo.counts().refreshes, silo.counts().lastAuth)
	}
	if s := store.get(siloSessionKey); !strings.Contains(s, "access-2") || !strings.Contains(s, "refresh-2") {
		t.Fatalf("rotated pair not saved: %s", s)
	}

	// Shortly before expiry the token is renewed first, once for many calls.
	rt.auth.update(ctx, func(s *SiloSession) *SiloSession { s.Expires = time.Now().Add(-time.Second); return s })
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.OverlayConfig(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if silo.counts().refreshes != 2 || silo.counts().lastAuth != "access-3" {
		t.Fatalf("after expiry: %d refreshes, bearer %q", silo.counts().refreshes, silo.counts().lastAuth)
	}

	// Disconnect signs out and forgets the session.
	if resp, _ := call(t, rt, http.MethodPost, "/api/silo/disconnect", nil); resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("disconnect: %d", resp.GetStatusCode())
	}
	if silo.counts().logouts != 1 || store.get(siloSessionKey) != "{}" || rt.auth.Connected(ctx) {
		t.Fatalf("after disconnect: %d logouts, stored %q", silo.counts().logouts, store.get(siloSessionKey))
	}
	if sl, _ = status(t, rt); sl["method"] != "" || sl["message"] != notConnected {
		t.Fatalf("disconnected: %v", sl)
	}

	// Silo ends a session: the refresh is refused, so the plug-in says to
	// connect again.
	rt.auth.update(ctx, func(*SiloSession) *SiloSession {
		return &SiloSession{AccessToken: "revoked", RefreshToken: "revoked", Expires: time.Now().Add(time.Hour)}
	})
	resp, out = call(t, rt, http.MethodGet, "/api/current", nil)
	if resp.GetStatusCode() != http.StatusPreconditionFailed || out["error"] != sessionEnded {
		t.Fatalf("ended session: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if sl, _ = status(t, rt); sl["method"] != "" || sl["message"] != sessionEnded || store.get(siloSessionKey) != "{}" {
		t.Fatalf("after the session ended: %v", sl)
	}

	// Cancel withdraws a waiting sign-in; a denial is reported.
	call(t, rt, http.MethodPost, "/api/silo/connect", nil)
	call(t, rt, http.MethodPost, "/api/silo/cancel", nil)
	if rt.auth.ConnectState() != nil || silo.counts().device != "canceled" {
		t.Fatalf("cancel: %v %s", rt.auth.ConnectState(), silo.counts().device)
	}
	call(t, rt, http.MethodPost, "/api/silo/connect", nil)
	silo.setDevice("denied")
	eventually(t, "the denial", func() bool { c := rt.auth.ConnectState(); return c != nil && c.State == stateDenied })
	if sl, _ = status(t, rt); sl["connect"].(map[string]any)["message"] == "" {
		t.Fatalf("denied without a message: %v", sl["connect"])
	}
}

// Admin routes act as the primary profile: a 403 without X-Profile-Id is
// retried once naming it, and the profile is remembered.
func TestPrimaryProfileRetry(t *testing.T) {
	silo := newFakeSilo()
	silo.needProfile = true
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, store := newTestRuntime(t, srv.URL)
	signIn(t, rt, silo)

	if sl, _ := status(t, rt); sl["ok"] != true {
		t.Fatalf("status: %v", sl)
	}
	if silo.counts().profileCalls != 1 || silo.counts().lastProfile != "7" || !strings.Contains(store.get(siloSessionKey), `"profileId":"7"`) {
		t.Fatalf("profile lookups %d, last profile %q, stored %s", silo.counts().profileCalls, silo.counts().lastProfile, store.get(siloSessionKey))
	}
	rt.invalidate()
	if sl, _ := status(t, rt); sl["ok"] != true || silo.counts().profileCalls != 1 {
		t.Fatalf("profile looked up again: %v (%d)", sl, silo.counts().profileCalls)
	}
}

func TestPrimaryProfileWithPIN(t *testing.T) {
	silo := newFakeSilo()
	silo.needProfile, silo.primaryPIN = true, true
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, _ := newTestRuntime(t, srv.URL)
	signIn(t, rt, silo)

	want := "Silo's main profile has a PIN, so the plug-in cannot act as it; set a Silo API key in the plug-in's settings, or remove the PIN from the main profile in Silo."
	if sl, _ := status(t, rt); sl["ok"] != false || sl["message"] != want {
		t.Fatalf("status: %v", sl)
	}
	if resp, out := call(t, rt, http.MethodGet, "/api/current", nil); resp.GetStatusCode() != http.StatusPreconditionFailed || out["error"] != want {
		t.Fatalf("current: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	// A Silo API key in the settings takes precedence over the sign-in.
	silo.lock(func() { silo.apiKey = "key" })
	configure(t, rt, "key", "")
	if sl, _ := status(t, rt); sl["method"] != "apikey" || sl["ok"] != true || sl["account"] != "" {
		t.Fatalf("with an API key: %v", sl)
	}
}

func TestPairingAndLinks(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "key"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "replaceExisting": true, "enableBadges": true,
		"assignments": []badgekit.Assignment{{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: testPNG(t, color.RGBA{255, 0, 0, 255})}}}
	rt, store := newTestRuntime(t, srv.URL)
	configure(t, rt, "key", "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go rt.syncer.Run(ctx)

	if resp, _ := call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": "ftp://x"}); resp.GetStatusCode() != http.StatusBadRequest {
		t.Fatalf("ftp address accepted: %d", resp.GetStatusCode())
	}
	if resp, _ := call(t, rt, http.MethodPost, "/api/badgarr/sync", nil); resp.GetStatusCode() != http.StatusPreconditionFailed {
		t.Fatalf("sync without a link: %d", resp.GetStatusCode())
	}
	resp, out := call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": " " + site.srv.URL + "/?utm=1#/servers "})
	if resp.GetStatusCode() != http.StatusOK || keysOf(out) != "expiresAt,userCode,verifyUrl" || out["userCode"] != "1234-5678" || out["verifyUrl"] != site.srv.URL+"/#/pair?code=12345678" {
		t.Fatalf("pair: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	site.lock(func() {
		if site.start.Name != "Living room Silo" || site.start.Plugin != "0.9.0" || site.start.Silo != "https://silo.example" {
			t.Errorf("pair/start body: %+v", site.start)
		}
	})
	_, bg := status(t, rt)
	pair, _ := bg["pair"].(map[string]any)
	if keysOf(pair) != "badgarrUrl,expiresAt,message,state,userCode,verifyUrl" || pair["state"] != "pending" || pair["badgarrUrl"] != site.srv.URL || bg["linked"] != false {
		t.Fatalf("pending pairing: %v", bg)
	}

	site.lock(func() { site.pair = badgekit.PairApproved })
	eventually(t, "the paired link", func() bool { return strings.Contains(store.get(pairedLinkKey), "/sync/bgr_good") })
	eventually(t, "the first sync", func() bool { site.mu.Lock(); defer site.mu.Unlock(); return len(site.reports) > 0 })
	if rep := site.lastReport(t); !rep.OK || rep.Revision != "r1" || rep.Applied != 1 || rep.Plugin != "0.9.0" {
		t.Fatalf("report: %+v", rep)
	}
	// The pairing ends just after it queues the sync, so wait for both.
	eventually(t, "the sync to finish", func() bool {
		_, bg := status(t, rt)
		return bg["running"] == false && bg["revision"] == "r1" && bg["pair"] == nil
	})
	_, bg = status(t, rt)
	if bg["linked"] != true || bg["source"] != "paired" || bg["server"] != "Living room" || bg["profile"] != "Prism" || bg["ok"] != true ||
		bg["pair"] != nil || bg["badgarrUrl"] != "http://badgarr.test" || bg["lastApplied"] == nil || bg["job"] == "" {
		t.Fatalf("after pairing: %v", bg)
	}
	if vi := silo.doc(t)["items"].(map[string]any)["resolution"].(map[string]any)["valueImages"].(map[string]any); vi["2160p"] == nil {
		t.Fatalf("profile not applied: %v", vi)
	}
	resp, out = call(t, rt, http.MethodGet, "/api/jobs/"+bg["job"].(string), nil)
	if resp.GetStatusCode() != http.StatusOK || out["state"] != "done" || !strings.Contains(out["summary"].(string), "Applied") {
		t.Fatalf("job: %s", resp.GetBody())
	}

	// Sync now checks again.
	if resp, _ := call(t, rt, http.MethodPost, "/api/badgarr/sync", nil); resp.GetStatusCode() != http.StatusAccepted {
		t.Fatalf("sync now: %d", resp.GetStatusCode())
	}
	eventually(t, "sync now", func() bool { site.mu.Lock(); defer site.mu.Unlock(); return site.fetches["/sync/bgr_good"] >= 2 })

	// The BadgARR key in the settings takes precedence, and cannot be
	// unpaired here.
	configure(t, rt, "key", site.srv.URL+"/sync/bgr_other")
	eventually(t, "the BadgARR key", func() bool { _, bg := status(t, rt); return bg["server"] == "Kitchen" && bg["running"] == false })
	if _, bg = status(t, rt); bg["source"] != "settings" {
		t.Fatalf("settings key: %v", bg)
	}
	resp, out = call(t, rt, http.MethodPost, "/api/badgarr/unlink", nil)
	if resp.GetStatusCode() != http.StatusConflict || !strings.Contains(out["error"].(string), "settings") {
		t.Fatalf("unpair with a key in the settings: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	// The settings of 0.3 and 0.4 still work.
	configure(t, rt, "", "")
	configureLegacy(t, rt, "key", site.srv.URL+"/sync/bgr_other")
	if sl, bg := status(t, rt); bg["source"] != "settings" || sl["method"] != "apikey" {
		t.Fatalf("old settings: %v %v", sl, bg)
	}
	// Without a key the paired link is back; unpairing forgets it.
	configureLegacy(t, rt, "key", "")
	if _, bg = status(t, rt); bg["source"] != "paired" {
		t.Fatalf("paired link not back: %v", bg)
	}
	if resp, _ := call(t, rt, http.MethodPost, "/api/badgarr/unlink", nil); resp.GetStatusCode() != http.StatusOK {
		t.Fatalf("unlink: %d", resp.GetStatusCode())
	}
	if _, bg = status(t, rt); bg["linked"] != false || bg["source"] != "" || bg["server"] != "" || store.get(pairedLinkKey) != "{}" {
		t.Fatalf("after unlink: %v, stored %q", bg, store.get(pairedLinkKey))
	}

	// A denied pairing is reported; cancel forgets a waiting one.
	site.lock(func() { site.pair = badgekit.PairDenied })
	call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": site.srv.URL})
	eventually(t, "the denial", func() bool { p := rt.pair.State(); return p != nil && p.State == stateDenied })
	site.lock(func() { site.pair = badgekit.PairPending })
	call(t, rt, http.MethodPost, "/api/badgarr/pair", map[string]string{"url": site.srv.URL})
	call(t, rt, http.MethodPost, "/api/badgarr/pair/cancel", nil)
	if p := rt.pair.State(); p != nil {
		t.Fatalf("pairing after cancel: %+v", p)
	}
}

func TestNormalizeWebsiteURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://badgarr.example.com/":        "https://badgarr.example.com",
		"badgarr.example.com":                 "https://badgarr.example.com",
		"http://10.0.0.2:8080/#/servers":      "http://10.0.0.2:8080",
		"https://x.example/badgarr/?a=1#frag": "https://x.example/badgarr",
		"HTTPS://X.example":                   "https://X.example",
	} {
		if got, err := normalizeWebsiteURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "ftp://x", "https://", "mailto:a@b"} {
		if _, err := normalizeWebsiteURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

// The original flow with an API key and a link in the settings: apply,
// report, 304 while nothing changed, clean up on a locked server.
func TestBadgarrSync(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	red, blue := testPNG(t, color.RGBA{255, 0, 0, 255}), testPNG(t, color.RGBA{0, 0, 255, 255})
	assignments := []badgekit.Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: red},
		{Target: "hdr|DV", Name: "DV", ImageURL: "https://example.com/dv.svg", ImageData: blue},
	}
	site.locked = true
	site.apply = map[string]any{"packName": "Prism", "assignments": assignments, "replaceExisting": true, "enableBadges": true, "fillCombined": true}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	syncer := rt.syncer
	ctx := context.Background()

	// First sync applies the profile and reports back.
	syncer.SyncOnce(ctx, false)
	st := syncer.Status(ctx)
	if !st.OK || st.Revision != "r1" || st.Profile != "Prism" || !st.Locked || st.Source != "settings" {
		t.Fatalf("after first sync: %+v", st)
	}
	items := silo.doc(t)["items"].(map[string]any)
	res := items["resolution"].(map[string]any)["valueImages"].(map[string]any)
	hdr := items["hdr"].(map[string]any)["valueImages"].(map[string]any)
	if res["2160p"] == nil || hdr["DV"] == nil || hdr["DV HDR10"] != hdr["DV"] {
		t.Fatalf("poster badges: %v", items)
	}
	if rep := site.lastReport(t); !rep.OK || rep.Plugin != "0.9.0" || rep.Applied != 2 || rep.At.IsZero() {
		t.Fatalf("report: %+v", rep)
	}
	for _, name := range silo.names {
		if !strings.HasPrefix(name, "BadgARR Prism: ") {
			t.Fatalf("uploaded as %q", name)
		}
	}
	uploads := silo.counts().uploads

	// Nothing changed: no upload, no new report.
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); !st.OK || st.Message != "Up to date." || silo.counts().uploads != uploads || len(site.reports) != 1 {
		t.Fatalf("unchanged sync: %+v uploads %d reports %d", st, silo.counts().uploads, len(site.reports))
	}

	// A new revision swaps the 4K badge; the unused red image is removed.
	site.lock(func() {
		site.revision = "r2"
		site.apply["assignments"] = []badgekit.Assignment{assignments[1], {Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k-b.svg", ImageData: blue}}
	})
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); !st.OK || st.Revision != "r2" {
		t.Fatalf("after second sync: %+v", st)
	}
	if len(silo.images) != 1 {
		t.Fatalf("library after cleanup has %d images, want 1", len(silo.images))
	}
	if rep := site.lastReport(t); !strings.Contains(rep.Message, "Cleared old images") {
		t.Fatalf("report: %q", rep.Message)
	}

	// A link BadgARR no longer knows is reported clearly.
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_gone")
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "does not know the BadgARR key") || st.Revision != "" {
		t.Fatalf("unknown link: %+v", st)
	}
	configure(t, rt, "k", "https://example.com/not-a-link")
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "not one BadgARR made") {
		t.Fatalf("bad link: %+v", st)
	}

	// Without Silo credentials the sync says what to do.
	configure(t, rt, "", site.srv.URL+"/sync/bgr_good")
	syncer.SyncOnce(ctx, true)
	if st := syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "Connect to Silo") {
		t.Fatalf("without credentials: %+v", st)
	}
}

// A profile's badge size goes in the same write as its images, which are
// drawn at the matching scale; its rating badges follow.
func TestApplySizeAndRatings(t *testing.T) {
	logo := pngLogo(t)
	kometa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/IMDb.png" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(logo)
	}))
	defer kometa.Close()
	old := badgekit.KometaRatingDir
	badgekit.KometaRatingDir = kometa.URL + "/"
	defer func() { badgekit.KometaRatingDir = old }()

	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.stored = `{"version":2,"preset":"pill","order":[],"items":{},"style":{"shape":"pill"}}`
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{
		"packName": "Prism", "replaceExisting": true, "enableBadges": true, "badgeSize": 0.6,
		"assignments": []badgekit.Assignment{{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: testPNG(t, color.RGBA{255, 0, 0, 255})}},
		"ratings": []badgekit.RatingSetting{
			{ID: "rating_imdb", Enabled: true, Logo: "IMDb"},
			{ID: "rating_tmdb", Enabled: true, Position: "right-edge", Logo: ""},
		},
	}
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	ctx := context.Background()

	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); !st.OK {
		t.Fatalf("sync: %+v", st)
	}
	doc := silo.doc(t)
	style := doc["style"].(map[string]any)
	if style["size"] != 0.75 || style["shape"] != "pill" {
		t.Fatalf("style: %v", style)
	}
	items := doc["items"].(map[string]any)
	ref := items["resolution"].(map[string]any)["valueImages"].(map[string]any)["2160p"].(string)
	if scale, err := measureImageScale(silo.images[ref]); err != nil || scale != 0.8 {
		t.Fatalf("badge drawn at %v (%v), want 0.8", scale, err)
	}
	imdb, tmdb := items["rating_imdb"].(map[string]any), items["rating_tmdb"].(map[string]any)
	if imdb["enabled"] != true || imdb["position"] != "left-edge" || silo.names[imdb["image"].(string)] != "BadgARR Kometa ratings: IMDb" {
		t.Fatalf("imdb: %v", imdb)
	}
	if _, ok := tmdb["image"]; ok || tmdb["position"] != "right-edge" || tmdb["enabled"] != true {
		t.Fatalf("tmdb: %v", tmdb)
	}
	rep := site.lastReport(t)
	for _, want := range []string{"Applied \"Prism\"", "Badge images: 1 badge value", "Badge size: 60%", "Rating badges: showing IMDb and TMDB"} {
		if !strings.Contains(rep.Message, want) {
			t.Errorf("report lacks %q:\n%s", want, rep.Message)
		}
	}

	// What Silo shows now.
	resp, cur := call(t, rt, http.MethodGet, "/api/current", nil)
	if resp.GetStatusCode() != http.StatusOK || keysOf(cur) != "badges,imageLimit,imageScale,images,level,metrics,preset,ratings,size,style" {
		t.Fatalf("current: %d %s", resp.GetStatusCode(), resp.GetBody())
	}
	if cur["preset"] != "pill" || cur["size"] != 0.75 || cur["imageScale"] != 0.8 || cur["level"] != 0.6 || cur["images"] != float64(2) || cur["imageLimit"] != float64(256) {
		t.Fatalf("current: %s", resp.GetBody())
	}
	if m := cur["metrics"].(map[string]any); m["fontSize"] != float64(10) || m["paddingBlock"] != float64(4) {
		t.Fatalf("metrics: %v", m)
	}
	if st := cur["style"].(map[string]any); st["preset"] != "pill" || st["shape"] != "pill" {
		t.Fatalf("style: %v", st)
	}
	badges := cur["badges"].([]any)
	if len(badges) != len(badgekit.BadgeLabels) { // every badge, the switch-only ones too
		t.Fatalf("%d badges", len(badges))
	}
	first := badges[0].(map[string]any)
	if keysOf(first) != "enabled,id,label,position,values" || first["id"] != "resolution" || first["label"] != "Resolution" || first["enabled"] != true || first["position"] != "top-left" {
		t.Fatalf("first badge: %v", first)
	}
	values := first["values"].([]any)
	if len(values) != 1 || values[0].(map[string]any)["key"] != "2160p" || values[0].(map[string]any)["image"] != "api/badge-image/"+ref {
		t.Fatalf("values: %v", values)
	}
	if hdr := badges[1].(map[string]any); hdr["id"] != "hdr" || hdr["enabled"] != false || len(hdr["values"].([]any)) != 0 {
		t.Fatalf("hdr: %v", hdr)
	}
	ratings := cur["ratings"].([]any)
	r0, r1 := ratings[0].(map[string]any), ratings[1].(map[string]any)
	if len(ratings) != 4 || keysOf(r0) != "enabled,id,image,label,position" || r0["id"] != "rating_imdb" || r0["image"] != "api/badge-image/"+imdb["image"].(string) || r1["image"] != "" || r1["position"] != "right-edge" {
		t.Fatalf("ratings: %v", ratings)
	}

	// The page loads library images through the plug-in.
	img, _ := call(t, rt, http.MethodGet, "/api/badge-image/"+ref, nil)
	if img.GetStatusCode() != http.StatusOK || img.GetHeaders()["Content-Type"] != "image/png" || img.GetHeaders()["Cache-Control"] != "private, max-age=3600" ||
		img.GetHeaders()["X-Content-Type-Options"] != "nosniff" || !bytes.Equal(img.GetBody(), silo.images[ref]) {
		t.Fatalf("badge image: %d %v", img.GetStatusCode(), img.GetHeaders())
	}
	if resp, _ := call(t, rt, http.MethodGet, "/api/badge-image/missing.webp", nil); resp.GetStatusCode() != http.StatusNotFound {
		t.Fatalf("missing image: %d", resp.GetStatusCode())
	}

	// A size alone still applies, keeping the images.
	uploads := silo.counts().uploads
	site.lock(func() {
		site.revision = "r2"
		site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 1.5}
	})
	rt.syncer.SyncOnce(ctx, false)
	doc = silo.doc(t)
	if st := rt.syncer.Status(ctx); !st.OK || doc["style"].(map[string]any)["size"] != 1.5 || silo.counts().uploads != uploads {
		t.Fatalf("size only: %+v %v", st, doc["style"])
	}
	if doc["items"].(map[string]any)["resolution"].(map[string]any)["valueImages"].(map[string]any)["2160p"] != ref {
		t.Fatal("size only changed the images")
	}
	if rep := site.lastReport(t); !rep.OK || !strings.Contains(rep.Message, "Badge size: 150%") {
		t.Fatalf("report: %+v", rep)
	}

	// A size out of range changes nothing.
	site.lock(func() {
		site.revision = "r3"
		site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 3}
	})
	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "badge size must be between 45% and 200%") || silo.doc(t)["style"].(map[string]any)["size"] != 1.5 {
		t.Fatalf("bad size: %+v", st)
	}
}

// Status answers quickly while Silo hangs.
func TestStatusWhenSiloHangs(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	old := statusBudget
	statusBudget = 200 * time.Millisecond
	defer func() { statusBudget = old }()
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "key", "")

	start := time.Now()
	sl, _ := status(t, rt)
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("status took %v", took)
	}
	if sl["ok"] != false || sl["method"] != "apikey" || !strings.Contains(sl["message"].(string), "did not answer in time") {
		t.Fatalf("status: %v", sl)
	}
}

// update changes the stored session and saves it. The write happens under
// the lock so a slower write never stores an older token pair.
func (a *siloAuth) update(ctx context.Context, fn func(s *SiloSession) *SiloSession) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loadLocked(ctx)
	var cur *SiloSession
	if a.sess != nil {
		c := *a.sess
		cur = &c
	}
	a.sess = fn(cur)
	a.loaded = true
	if a.sess != nil {
		a.ended = ""
	}
	if err := a.saveLocked(ctx); err != nil {
		a.logger.Warn("silo sign-in not saved; trying again at the next use", "error", err)
	}
}
