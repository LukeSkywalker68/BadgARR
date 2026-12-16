package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-hclog"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
)

// fakeSilo keeps an image library and the Poster badges setting.
type fakeSilo struct {
	mu      sync.Mutex
	images  map[string][]byte
	names   map[string]string
	stored  string
	uploads int
}

func (f *fakeSilo) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/api/v2/settings/overlay-config":
			list := []OverlayImage{}
			for ref, name := range f.names {
				list = append(list, OverlayImage{Ref: ref, Name: name})
			}
			json.NewEncoder(w).Encode(map[string]any{"image_uploads_available": true, "images": list})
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
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(OverlayImage{Ref: ref})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/overlay-images/"):
			w.Write(f.images[strings.TrimPrefix(r.URL.Path, "/api/v2/overlay-images/")])
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/v2/admin/overlay-images/"):
			ref := strings.TrimPrefix(r.URL.Path, "/api/v2/admin/overlay-images/")
			delete(f.images, ref)
			delete(f.names, ref)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e"`)
			json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: f.stored})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			var v struct{ Value string }
			json.NewDecoder(r.Body).Decode(&v)
			f.stored = v.Value
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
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

func TestBadgarrSync(t *testing.T) {
	silo := &fakeSilo{images: map[string][]byte{}, names: map[string]string{}}
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()

	red, blue := testPNG(t, color.RGBA{255, 0, 0, 255}), testPNG(t, color.RGBA{0, 0, 255, 255})
	var mu sync.Mutex
	revision, locked := "r1", true
	assignments := []Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: red},
		{Target: "hdr|DV", Name: "DV", ImageURL: "https://example.com/dv.svg", ImageData: blue},
	}
	var reports []map[string]any
	badgarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sync/bgr_good":
			if r.Header.Get("If-None-Match") == `"`+revision+`"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{
				"format": 1, "badgarr": "0.2.0", "url": "http://badgarr.test", "server": "Living room", "locked": locked, "checkSeconds": 600,
				"profile": map[string]any{"id": 1, "name": "Prism"}, "revision": revision,
				"apply": map[string]any{"packName": "Prism", "assignments": assignments, "replaceExisting": true, "enableBadges": true, "fillCombined": true},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/sync/bgr_good/report":
			var rep map[string]any
			json.NewDecoder(r.Body).Decode(&rep)
			reports = append(reports, rep)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer badgarr.Close()

	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	m.Version = "0.9.0"
	rt := &runtimeServer{manifest: m, cfg: settings{APIKey: "k", ServerURL: siloSrv.URL, BadgarrLink: badgarr.URL + "/sync/bgr_good"}}
	jobs := &jobStore{jobs: map[string]*Job{}}
	syncer := newSyncer(rt, jobs, &memStore{m: map[string][]byte{}}, hclog.NewNullLogger())
	routes := &routesServer{rt: rt, jobs: jobs, sync: syncer, logger: hclog.NewNullLogger()}
	ctx := context.Background()

	// First sync applies the profile and reports back.
	syncer.SyncOnce(ctx, false)
	st := syncer.Status(ctx)
	if !st.OK || st.Revision != "r1" || st.Profile != "Prism" || !st.Locked {
		t.Fatalf("after first sync: %+v", st)
	}
	var doc map[string]any
	json.Unmarshal([]byte(silo.stored), &doc)
	items := doc["items"].(map[string]any)
	res := items["resolution"].(map[string]any)["valueImages"].(map[string]any)
	hdr := items["hdr"].(map[string]any)["valueImages"].(map[string]any)
	if res["2160p"] == nil || hdr["DV"] == nil || hdr["DV HDR10"] != hdr["DV"] {
		t.Fatalf("poster badges: %s", silo.stored)
	}
	if len(reports) != 1 || reports[0]["ok"] != true || reports[0]["plugin"] != "0.9.0" || reports[0]["applied"] != float64(2) {
		t.Fatalf("reports: %v", reports)
	}
	uploads := silo.uploads

	// Nothing changed: no upload, no new report.
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); !st.OK || !strings.Contains(st.Message, "Up to date") || silo.uploads != uploads || len(reports) != 1 {
		t.Fatalf("unchanged sync: %+v uploads %d reports %d", st, silo.uploads, len(reports))
	}

	// Locked: the page cannot change badges.
	req := &pluginv1.HandleHTTPRequest{Method: "POST", Path: "/api/apply", Headers: map[string]string{"X-Silo-User-Id": "1", "X-Silo-User-Role": "admin"}, Body: []byte(`{}`)}
	resp, _ := routes.Handle(ctx, req)
	if resp.GetStatusCode() != http.StatusLocked {
		t.Fatalf("apply while locked: %d %s", resp.GetStatusCode(), resp.GetBody())
	}

	// A new revision swaps the 4K badge; the unused red image is removed.
	mu.Lock()
	revision = "r2"
	assignments = assignments[1:]
	assignments = append(assignments, Assignment{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k-b.svg", ImageData: blue})
	mu.Unlock()
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); !st.OK || st.Revision != "r2" {
		t.Fatalf("after second sync: %+v", st)
	}
	if len(silo.images) != 1 {
		t.Fatalf("library after cleanup has %d images, want 1", len(silo.images))
	}

	// Unlocked: the page works again.
	mu.Lock()
	revision, locked = "r3", false
	mu.Unlock()
	syncer.SyncOnce(ctx, false)
	resp, _ = routes.Handle(ctx, req)
	if resp.GetStatusCode() == http.StatusLocked {
		t.Fatal("apply still locked after Badgarr unlocked the server")
	}

	// A link Badgarr no longer knows is reported clearly.
	rt.cfg.BadgarrLink = badgarr.URL + "/sync/bgr_gone"
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "does not know this sync link") || st.Revision != "" {
		t.Fatalf("unknown link: %+v", st)
	}
	rt.cfg.BadgarrLink = "https://example.com/not-a-link"
	syncer.SyncOnce(ctx, false)
	if st := syncer.Status(ctx); st.OK || !strings.Contains(st.Message, "not a sync link") {
		t.Fatalf("bad link: %+v", st)
	}
}
