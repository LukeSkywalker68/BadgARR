package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// uploadGate holds Silo image uploads until released (or the request
// ends), and counts writes of the Poster badges.
type uploadGate struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
	freed   sync.Once
	puts    atomic.Int32
}

// newUploadGate makes a gate; open it before closing its server.
func newUploadGate() *uploadGate {
	return &uploadGate{started: make(chan struct{}), release: make(chan struct{})}
}

func (g *uploadGate) open() { g.freed.Do(func() { close(g.release) }) }

func (g *uploadGate) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/") {
			g.puts.Add(1)
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v2/admin/overlay-images" {
			// Read the body first: only then does the server notice a
			// client that gives up.
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			g.once.Do(func() { close(g.started) })
			select {
			case <-g.release:
			case <-r.Context().Done():
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func waitClosed(t *testing.T, what string, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func onePNGProfile(t *testing.T) map[string]any {
	return map[string]any{"packName": "Prism", "assignments": []badgekit.Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: testPNG(t, color.RGBA{9, 99, 199, 255})},
	}}
}

// Unpairing while a sync uploads stops it before it writes anything to
// Silo or the website, without waiting for the upload.
func TestUnlinkStopsARunningSync(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	gate := newUploadGate()
	siloSrv := httptest.NewServer(gate.wrap(silo.handler()))
	defer siloSrv.Close()
	defer gate.open()
	site := newFakeSite(t)
	site.apply = onePNGProfile(t)
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", "")
	ctx := context.Background()
	if err := rt.syncer.SetPaired(ctx, pairedLink{Link: site.srv.URL + "/sync/bgr_good", URL: site.srv.URL, Profile: "Prism"}); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	go func() { defer close(done); rt.syncer.SyncOnce(ctx, false) }()
	waitClosed(t, "the upload", gate.started)
	start := time.Now()
	if err := rt.syncer.Unlink(ctx); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("Unlink took %v", took)
	}
	waitClosed(t, "the sync to stop", done)
	if n := gate.puts.Load(); n != 0 {
		t.Fatalf("the stopped sync wrote the Poster badges %d times", n)
	}
	site.lock(func() {
		if len(site.reports) != 0 {
			t.Errorf("the stopped sync reported: %+v", site.reports)
		}
	})
	if st := rt.syncer.Status(ctx); st.Linked || st.Running || st.Revision != "" {
		t.Fatalf("after unlink: %+v", st)
	}
}

// New settings while a sync runs stop it before its next write; the next
// check applies the profile.
func TestSettingsChangeStopsARunningSync(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	gate := newUploadGate()
	siloSrv := httptest.NewServer(gate.wrap(silo.handler()))
	defer siloSrv.Close()
	defer gate.open()
	site := newFakeSite(t)
	site.apply = onePNGProfile(t)
	rt, _ := newTestRuntime(t, siloSrv.URL)
	link := site.srv.URL + "/sync/bgr_good"
	configure(t, rt, "k", link)
	ctx := context.Background()

	done := make(chan struct{})
	go func() { defer close(done); rt.syncer.SyncOnce(ctx, false) }()
	waitClosed(t, "the upload", gate.started)
	setup, _ := structpb.NewStruct(map[string]any{"badgarr_key": link, "silo_api_key": "k", "server_url": siloSrv.URL})
	if _, err := rt.Configure(ctx, &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup", Value: setup}}}); err != nil {
		t.Fatal(err)
	}
	gate.open()
	waitClosed(t, "the sync to stop", done)
	if n := gate.puts.Load(); n != 0 {
		t.Fatalf("the stopped sync wrote the Poster badges %d times", n)
	}
	site.lock(func() {
		if len(site.reports) != 0 {
			t.Errorf("the stopped sync reported: %+v", site.reports)
		}
	})
	if st := rt.syncer.Status(ctx); st.Running || st.Revision != "" {
		t.Fatalf("after the settings changed: %+v", st)
	}

	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); !st.OK || st.Revision != "r1" || gate.puts.Load() != 1 {
		t.Fatalf("next check: %+v puts %d", st, gate.puts.Load())
	}
	if rep := site.lastReport(t); !rep.OK || rep.Revision != "r1" {
		t.Fatalf("report: %+v", rep)
	}
}

// A report the website did not take is sent again at the next check, even
// when nothing changed; one it refuses for good is dropped.
func TestReportResentUntilTaken(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 1.25}
	var answer atomic.Int32 // the status reports get; 0: the fake website's
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := answer.Load(); code != 0 && strings.HasSuffix(r.URL.Path, "/report") {
			w.WriteHeader(int(code))
			return
		}
		site.serve(w, r)
	}))
	defer web.Close()
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", web.URL+"/sync/bgr_good")
	ctx := context.Background()
	pending := func() *badgekit.SyncReport {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return rt.syncer.st.PendingReport
	}
	reports := func() (n int) {
		site.lock(func() { n = len(site.reports) })
		return n
	}

	answer.Store(http.StatusInternalServerError)
	rt.syncer.SyncOnce(ctx, false)
	if p := pending(); p == nil || !p.OK || p.Revision != "r1" || reports() != 0 {
		t.Fatalf("after a failed report: %+v, %d taken", p, reports())
	}

	answer.Store(0)
	rt.syncer.SyncOnce(ctx, false) // 304: nothing to apply, the report goes again
	if st := rt.syncer.Status(ctx); st.Message != "Up to date." {
		t.Fatalf("second check: %+v", st)
	}
	if p := pending(); p != nil || reports() != 1 {
		t.Fatalf("after the resend: %+v, %d taken", p, reports())
	}
	if rep := site.lastReport(t); !rep.OK || rep.Revision != "r1" {
		t.Fatalf("resent report: %+v", rep)
	}

	site.lock(func() { site.revision = "r2" })
	answer.Store(http.StatusBadRequest)
	rt.syncer.SyncOnce(ctx, false)
	if p := pending(); p != nil {
		t.Fatalf("a refused report stays pending: %+v", p)
	}
}

// writeFailStore is instance state whose writes can fail.
type writeFailStore struct {
	stateStore
	fail atomic.Bool
}

func (s *writeFailStore) Write(ctx context.Context, key string, value []byte) error {
	if s.fail.Load() {
		return errors.New("storage is down")
	}
	return s.stateStore.Write(ctx, key, value)
}

// When forgetting the link fails, it is not loaded back, and the Run loop
// saves the unlink while no link is in use.
func TestForgetRetriedWithoutALink(t *testing.T) {
	rt, store := newTestRuntime(t, "http://127.0.0.1:1")
	fs := &writeFailStore{stateStore: store}
	rt.syncer.store = fs
	ctx := context.Background()
	if err := rt.syncer.SetPaired(ctx, pairedLink{Link: "https://badgarr.example/sync/bgr_x", URL: "https://badgarr.example"}); err != nil {
		t.Fatal(err)
	}
	fs.fail.Store(true)
	if err := rt.syncer.Unlink(ctx); err == nil || !strings.Contains(err.Error(), "keeps trying") {
		t.Fatalf("unlink: %v", err)
	}
	if !strings.Contains(store.get(pairedLinkKey), "bgr_x") {
		t.Fatalf("stored link: %q", store.get(pairedLinkKey))
	}
	rt.syncer.mu.Lock()
	rt.syncer.loaded = false // as after storage was not ready
	rt.syncer.mu.Unlock()
	if link, _ := rt.syncer.link(ctx); link != "" {
		t.Fatalf("the forgotten link came back: %q", link)
	}

	rt.syncer.idle(ctx) // still failing: kept for later
	fs.fail.Store(false)
	rt.syncer.idle(ctx)
	if got := store.get(pairedLinkKey); got != "{}" {
		t.Fatalf("stored link after the retry: %q", got)
	}
}

// Once the website says no profile is chosen, the profile pairing named is
// no longer shown.
func TestNoProfileClearsPairingProfile(t *testing.T) {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sync/bgr_none":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"format": 1, "server": "Den", "url": "http://badgarr.test", "checkSeconds": 60,
				"profile": nil, "apply": nil, "revision": "n1"})
		case r.Method == http.MethodPost && r.URL.Path == "/sync/bgr_none/report":
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer web.Close()
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	ctx := context.Background()
	if err := rt.syncer.SetPaired(ctx, pairedLink{Link: web.URL + "/sync/bgr_none", URL: web.URL, Server: "Den", Profile: "Prism"}); err != nil {
		t.Fatal(err)
	}
	if st := rt.syncer.Status(ctx); st.Profile != "Prism" {
		t.Fatalf("before the first check: %+v", st)
	}
	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); st.Profile != "" || !strings.Contains(st.Message, "no profile chosen") {
		t.Fatalf("after the website answered: %+v", st)
	}
}

// Both layouts read back at the scale they were drawn at: a standard
// (RenderBadge) badge, and a plain one capped at Silo's width.
func TestMeasureEachLayout(t *testing.T) {
	src := badge(t, 300, 80, 20, color.NRGBA{0, 0, 0, 0}, false)
	for _, scale := range []float64{1, 0.8, 0.6} {
		out, err := badgekit.RenderBadge(src, nil, badgekit.Look{Standard: true}, scale)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := measureImageScale(out); err != nil || got != scale {
			t.Errorf("standard badge at %v measured as %v (%v)", scale, got, err)
		}
	}
	wide := badge(t, 1200, 40, 0, color.NRGBA{0, 0, 0, 0}, false)
	out, err := normalizeBadgeScaled(wide, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := measureImageScale(out); err != nil || got != 1 {
		t.Errorf("width-capped badge measured as %v (%v)", got, err)
	}
}

func TestLevelUsesStoredSize(t *testing.T) {
	for stored, want := range map[string]float64{`{"style":{"size":1.5}}`: 1.2, `{"style":{"size":0.75}}`: 0.6, `{}`: 0.8} {
		doc, _ := decodeDocument(stored)
		bs := badgeSettingsOf(doc)
		bs.withScale(0.8)
		if bs.Level != want {
			t.Errorf("%s: level %v, want %v", stored, bs.Level, want)
		}
	}
}

// Only images a badge shows count, and a scale recorded at upload wins
// over measuring.
func TestImageScaleOfShownImages(t *testing.T) {
	src := badge(t, 120, 40, 0, color.NRGBA{0, 0, 0, 0}, false)
	small, _ := normalizeBadgeScaled(src, 0.8)
	full, _ := normalizeBadgeScaled(src, 1)
	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.images["scale-test-a.png"], silo.names["scale-test-a.png"] = small, "BadgARR P: A"
	silo.images["scale-test-b.png"], silo.names["scale-test-b.png"] = full, "BadgARR P: B"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	client := &SiloClient{BaseURL: srv.URL, Creds: APIKey("k"), HTTP: &http.Client{Timeout: 5 * time.Second}}
	ctx := context.Background()
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		drawnScales.Lock()
		delete(drawnScales.m, "scale-test-a.png")
		drawnScales.Unlock()
	})

	onlyB, _ := decodeDocument(`{"items":{"resolution":{"enabled":true,"position":"top-left","valueImages":{"2160p":"scale-test-b.png"}}}}`)
	if scale, n := docImageScale(ctx, client, cfg.Images, onlyB); scale != 1 || n != 1 {
		t.Fatalf("only B shown: %v from %d", scale, n)
	}
	none, _ := decodeDocument(`{}`)
	if scale, n := docImageScale(ctx, client, cfg.Images, none); scale != 1 || n != 0 {
		t.Fatalf("none shown: %v from %d", scale, n)
	}
	both, _ := decodeDocument(`{"items":{"resolution":{"valueImages":{"2160p":"scale-test-b.png","1080p":"scale-test-a.png"}}}}`)
	if scale, _ := docImageScale(ctx, client, cfg.Images, both); scale != 0.8 {
		t.Fatalf("both shown, measured: %v", scale)
	}
	recordScales(map[string]float64{"scale-test-a.png": 0.6})
	if scale, _ := docImageScale(ctx, client, cfg.Images, both); scale != 0.6 {
		t.Fatalf("both shown, A recorded at 0.6: %v", scale)
	}
}

// The scale an apply drew its images at is saved, read back after a
// restart, and shown by ReadCurrent.
func TestAppliedScaleIsKept(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	site := newFakeSite(t)
	site.apply = onePNGProfile(t)
	site.apply["badgeSize"] = 0.6
	rt, store := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	ctx := context.Background()
	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); !st.OK {
		t.Fatalf("sync: %+v", st)
	}
	ref := silo.doc(t)["items"].(map[string]any)["resolution"].(map[string]any)["valueImages"].(map[string]any)["2160p"].(string)
	var saved map[string]float64
	if err := json.Unmarshal([]byte(store.get(scalesKey)), &saved); err != nil || saved[ref] != 0.8 {
		t.Fatalf("saved scales: %q (%v)", store.get(scalesKey), err)
	}
	cur, err := ReadCurrent(ctx, rt.siloClient(ctx))
	if err != nil || cur.ImageScale != 0.8 || cur.Level != 0.6 {
		t.Fatalf("current: %+v (%v)", cur, err)
	}

	drawnScales.Lock()
	delete(drawnScales.m, ref)
	drawnScales.Unlock()
	rt2, _ := newTestRuntime(t, srv.URL)
	rt2.syncer.store = store
	rt2.syncer.load(ctx)
	if scale, ok := recordedScale(ref); !ok || scale != 0.8 {
		t.Fatalf("scale after a restart: %v %v", scale, ok)
	}
}

// A size without badge images says when the images Silo shows keep
// another artwork scale, and only then.
func TestSizeOnlySaysArtworkKeepsItsScale(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	site := newFakeSite(t)
	site.apply = onePNGProfile(t)
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	ctx := context.Background()
	rt.syncer.SyncOnce(ctx, false)

	site.lock(func() {
		site.revision = "r2"
		site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 0.6}
	})
	rt.syncer.SyncOnce(ctx, false)
	st := rt.syncer.Status(ctx)
	if !st.OK || !strings.Contains(st.Message, "Badge size: 60% (Silo at 75%).") || !strings.Contains(st.Message, "keep their artwork at 100%") {
		t.Fatalf("size 60%%: %+v", st)
	}

	site.lock(func() {
		site.revision = "r3"
		site.apply = map[string]any{"packName": "Prism", "assignments": []any{}, "badgeSize": 1.5}
	})
	rt.syncer.SyncOnce(ctx, false)
	if st := rt.syncer.Status(ctx); !st.OK || strings.Contains(st.Message, "keep their artwork") {
		t.Fatalf("size 150%%: %+v", st)
	}
}

// One address rendered two ways is two uploads; rendered one way, one.
func TestUploadKeyIncludesRendering(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	site := newFakeSite(t)
	red, blue := testPNG(t, color.RGBA{250, 10, 10, 255}), testPNG(t, color.RGBA{10, 10, 250, 255})
	two := func(a, b string) map[string]any {
		return map[string]any{"packName": "Prism", "assignments": []badgekit.Assignment{
			{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/res.svg", ImageData: a},
			{Target: "resolution|1080p", Name: "1080p", ImageURL: "https://example.com/res.svg", ImageData: b},
		}}
	}
	site.apply = two(red, blue)
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	ctx := context.Background()
	values := func() map[string]any {
		return silo.doc(t)["items"].(map[string]any)["resolution"].(map[string]any)["valueImages"].(map[string]any)
	}

	rt.syncer.SyncOnce(ctx, false)
	if vi := values(); silo.counts().uploads != 2 || vi["2160p"] == nil || vi["2160p"] == vi["1080p"] {
		t.Fatalf("two renderings: %d uploads, %v", silo.counts().uploads, vi)
	}
	rt.syncer.SyncOnce(ctx, false) // unchanged: nothing uploaded again
	if n := silo.counts().uploads; n != 2 {
		t.Fatalf("unchanged profile uploaded again: %d", n)
	}
	site.lock(func() {
		site.revision = "r2"
		site.apply = two(red, red)
	})
	rt.syncer.SyncOnce(ctx, false)
	if vi := values(); silo.counts().uploads != 3 || vi["2160p"] != vi["1080p"] {
		t.Fatalf("one rendering: %d uploads, %v", silo.counts().uploads, vi)
	}
}

// A preview poster's number names its pool: after the pool is refreshed,
// an old number shows no poster rather than another title's.
func TestPosterNumberNamesItsPool(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.poster = []byte("\x89PNG\r\n\x1a\nposter")
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", "")
	ctx := context.Background()
	client := rt.siloClient(ctx)
	number := func(p *previewPoster) int {
		n, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(p.Image, "api/poster-image/"), "?", 2)[0])
		if err != nil {
			t.Fatalf("image %q", p.Image)
		}
		return n
	}
	first, err := rt.posters.Random(ctx, client, "")
	if err != nil {
		t.Fatal(err)
	}
	old := number(first)
	if _, _, err := rt.posters.Image(ctx, client, old); err != nil {
		t.Fatalf("current poster: %v", err)
	}
	rt.posters.mu.Lock()
	rt.posters.at = time.Time{} // expired: the next Random refreshes it
	rt.posters.mu.Unlock()
	second, err := rt.posters.Random(ctx, client, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.posters.Image(ctx, client, old); err == nil {
		t.Fatal("a number from the earlier pool still names a poster")
	}
	if resp, _ := call(t, rt, http.MethodGet, "/api/poster-image/"+strconv.Itoa(old), nil); resp.GetStatusCode() != http.StatusNotFound {
		t.Fatalf("old poster route: %d", resp.GetStatusCode())
	}
	if _, _, err := rt.posters.Image(ctx, client, number(second)); err != nil {
		t.Fatalf("new poster: %v", err)
	}
}
