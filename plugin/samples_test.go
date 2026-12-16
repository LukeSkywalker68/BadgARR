package main

import (
	"context"
	"encoding/base64"
	"image/color"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPosterSamples(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	png := testPNG(t, color.RGBA{10, 20, 30, 255})
	silo.poster, _ = base64.StdEncoding.DecodeString(strings.TrimPrefix(png, "data:image/png;base64,"))
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "assignments": []any{}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	rt.syncer.collect = CollectSamples
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")

	rt.syncer.SyncOnce(context.Background(), false)
	var got int
	eventually(t, "the samples", func() bool {
		site.lock(func() { got = len(site.samples) })
		return got > 0
	})
	site.lock(func() {
		if len(site.samples) != 3 {
			t.Fatalf("samples: %+v", site.samples)
		}
		heat, alien, ep := site.samples[0], site.samples[1], site.samples[2]
		if heat.Title != "Heat" || heat.Year != 1995 || !strings.HasPrefix(heat.FileName, "Heat.1995.2160p.UHD.BluRay.REMUX") ||
			!strings.HasPrefix(heat.Poster, "data:image/png;base64,") || heat.Badges["hdr"] != "Dolby Vision" ||
			heat.Ratings["rating_imdb"] != 8.3 || heat.Ratings["rating_rt"] != 87 {
			t.Errorf("heat: %+v", heat)
		}
		// Silo showed no file name: one is made from the badge values.
		if alien.FileName != "Alien.1979.1080p.DTS-HD.MA.5.1.x264" {
			t.Errorf("alien file name %q", alien.FileName)
		}
		if ep.Kind != "episode" || ep.Series != "MobLand" || ep.Season != 1 || ep.Episode != 2 || ep.FileName != "MobLand.S01E02" {
			t.Errorf("episode: %+v", ep)
		}
	})

	// Not again until samplesEvery has passed, unless forced.
	site.lock(func() { site.samples = nil })
	rt.syncer.SyncOnce(context.Background(), false)
	rt.syncer.mu.Lock()
	sampling := rt.syncer.sampling
	rt.syncer.mu.Unlock()
	site.lock(func() { got = len(site.samples) })
	if sampling || got != 0 {
		t.Fatalf("samples sent again within %v", samplesEvery)
	}
	rt.syncer.SyncOnce(context.Background(), true)
	eventually(t, "forced samples", func() bool {
		site.lock(func() { got = len(site.samples) })
		return got == 3
	})
}

func TestPreviewPoster(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	rt, _ := newTestRuntime(t, siloSrv.URL)
	if resp, _ := call(t, rt, "GET", "/api/poster", nil); resp.GetStatusCode() != 412 {
		t.Fatalf("poster without Silo: %d", resp.GetStatusCode())
	}
	configure(t, rt, "k", "")
	seen := map[string]bool{}
	for range 20 {
		resp, out := call(t, rt, "GET", "/api/poster", nil)
		if resp.GetStatusCode() != 200 {
			t.Fatalf("poster: %d %s", resp.GetStatusCode(), resp.GetBody())
		}
		seen[out["title"].(string)] = true
		// Silo's own poster paths stay relative: the page is on Silo's origin.
		if img := out["image"].(string); !strings.HasPrefix(img, "/posters/") {
			t.Fatalf("image %q", img)
		}
		if out["title"] == "Heat" && (out["badges"].(map[string]any)["resolution"] != "4K" || out["ratings"].(map[string]any)["rating_imdb"] != 8.3) {
			t.Fatalf("heat: %v", out)
		}
	}
	if !seen["Heat"] || !seen["Alien"] || seen["No poster"] {
		t.Fatalf("titles seen: %v", seen)
	}
	if got := pageImage("http://127.0.0.1:8090", "http://127.0.0.1:8090/api/v2/item-posters/x?sig=1"); got != "/api/v2/item-posters/x?sig=1" {
		t.Errorf("internal address kept: %q", got)
	}
	if got := pageImage("http://127.0.0.1:8090", "https://cdn.example/p.jpg"); got != "https://cdn.example/p.jpg" {
		t.Errorf("CDN address: %q", got)
	}
}
