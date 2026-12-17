package main

import (
	"context"
	"image/color"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// One of two badge images cannot be uploaded: the badge value it was for
// keeps its old image although the profile replaces existing images, the
// sync reports a failure without marking the revision applied, an
// unchanged profile waits for the retry, and the retry applies it.
func TestPartialUploadKeepsOldImageAndRetries(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.stored = `{"version":2,"preset":"classic","order":[],"items":{"hdr":{"enabled":true,"position":"top-left","valueImages":{"DV":"old-dv.webp","HDR10":"old-hdr10.webp","HLG":"old-hlg.webp"}}}}`
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	dv := badgekit.Assignment{Target: "hdr|DV", Name: "DV", ImageURL: "https://example.com/dv.svg", ImageData: testPNG(t, color.RGBA{0, 0, 255, 255})}
	broken := badgekit.Assignment{Target: "hdr|HDR10", Name: "HDR10", ImageURL: "https://example.com/hdr10.svg", ImageData: "data:image/png;base64,!!!"}
	site.apply = map[string]any{"packName": "Prism", "replaceExisting": true, "enableBadges": true,
		"assignments": []badgekit.Assignment{dv, broken}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	syncer := rt.syncer
	ctx := context.Background()
	hdrImages := func() map[string]any {
		return silo.doc(t)["items"].(map[string]any)["hdr"].(map[string]any)["valueImages"].(map[string]any)
	}

	syncer.SyncOnce(ctx, false)
	st := syncer.Status(ctx)
	if st.OK || st.Revision != "" || !strings.Contains(st.Message, "could not be uploaded") || !strings.Contains(st.Message, "HDR10: ") {
		t.Fatalf("after a partial apply: %+v", st)
	}
	vi := hdrImages()
	if vi["DV"] == nil || vi["DV"] == "old-dv.webp" || vi["HDR10"] != "old-hdr10.webp" || vi["HLG"] != nil {
		t.Fatalf("hdr images: %v", vi)
	}
	if rep := site.lastReport(t); rep.OK || rep.Revision != "r1" || rep.Applied != 1 || !strings.Contains(rep.Message, "HDR10") {
		t.Fatalf("report: %+v", rep)
	}
	syncer.mu.Lock()
	failed, retries, retryAt := syncer.st.Failed, syncer.st.Retries, syncer.st.RetryAt
	syncer.mu.Unlock()
	if failed != "r1" || retries != 1 || time.Until(retryAt) <= 0 {
		t.Fatalf("retry state: %q %d %v", failed, retries, retryAt)
	}

	// Before the retry is due, an unchanged profile uploads nothing and
	// the failure stays shown.
	uploads, reports := silo.counts().uploads, 0
	site.lock(func() { reports = len(site.reports) })
	syncer.SyncOnce(ctx, false)
	st = syncer.Status(ctx)
	site.lock(func() {
		if len(site.reports) != reports {
			t.Errorf("reported again while waiting")
		}
	})
	if st.OK || !strings.Contains(st.Message, "could not be uploaded") || silo.counts().uploads != uploads {
		t.Fatalf("waiting for the retry: %+v uploads %d", st, silo.counts().uploads)
	}

	// When it is due, the same revision is applied again; this time the
	// image is fine.
	fixed := broken
	fixed.ImageData = testPNG(t, color.RGBA{0, 255, 0, 255})
	site.lock(func() { site.apply["assignments"] = []badgekit.Assignment{dv, fixed} })
	syncer.update(func(st *SyncStatus) { st.RetryAt = time.Now().Add(-time.Second) })
	syncer.SyncOnce(ctx, false)
	st = syncer.Status(ctx)
	if !st.OK || st.Revision != "r1" {
		t.Fatalf("after the retry: %+v", st)
	}
	if vi := hdrImages(); vi["HDR10"] == nil || vi["HDR10"] == "old-hdr10.webp" {
		t.Fatalf("hdr images after the retry: %v", vi)
	}
	syncer.mu.Lock()
	failed, retries = syncer.st.Failed, syncer.st.Retries
	syncer.mu.Unlock()
	if failed != "" || retries != 0 {
		t.Fatalf("retry state after success: %q %d", failed, retries)
	}
	if rep := site.lastReport(t); !rep.OK || rep.Revision != "r1" || rep.Applied != 2 {
		t.Fatalf("report after the retry: %+v", rep)
	}
}

func TestRetryDelay(t *testing.T) {
	for n, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 6: 30 * time.Minute, 50: 30 * time.Minute} {
		if got := retryDelay(n); got != want {
			t.Errorf("retryDelay(%d) = %v, want %v", n, got, want)
		}
	}
}

// A profile that only places badges moves them, uploading nothing.
func TestPositionOnlyProfile(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	silo.stored = `{"version":2,"preset":"classic","order":[],"items":{"hdr":{"enabled":true,"position":"top-left","valueImages":{"DV":"dv.webp"}}}}`
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Places", "assignments": []any{}, "positions": map[string]string{"hdr": "bottom-right"}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	ctx := context.Background()

	rt.syncer.SyncOnce(ctx, false)
	st := rt.syncer.Status(ctx)
	if !st.OK || st.Revision != "r1" || !strings.Contains(st.Message, "Moved: HDR") {
		t.Fatalf("position only: %+v", st)
	}
	hdr := silo.doc(t)["items"].(map[string]any)["hdr"].(map[string]any)
	if hdr["position"] != "bottom-right" || hdr["valueImages"].(map[string]any)["DV"] != "dv.webp" || silo.counts().uploads != 0 {
		t.Fatalf("hdr item: %v uploads %d", hdr, silo.counts().uploads)
	}
}

// A forced kick is not lost to a plain one that is already waiting.
func TestKickKeepsForce(t *testing.T) {
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	s := rt.syncer
	s.Kick(false)
	s.Kick(true)
	if len(s.kick) != 1 || !s.takeKick() {
		t.Fatal("forced kick lost")
	}
	<-s.kick
	s.Kick(false)
	if len(s.kick) != 1 || s.takeKick() {
		t.Fatal("plain kick forced")
	}
}

func TestPlainHTTPWarning(t *testing.T) {
	for link, want := range map[string]bool{
		"http://badgarr.lan/sync/bgr_x":      true,
		"http://192.168.1.20:8080/sync/bgr_": true,
		"https://badgarr.example/sync/bgr_x": false,
		"http://127.0.0.1:8080/sync/bgr_x":   false,
		"http://localhost/sync/bgr_x":        false,
		"http://badgarr.localhost/sync/bgr_": false,
		"http://[::1]:8080/sync/bgr_x":       false,
	} {
		if got := insecureLink(link); got != want {
			t.Errorf("insecureLink(%q) = %v", link, got)
		}
	}
	rt, _ := newTestRuntime(t, "http://127.0.0.1:1")
	configure(t, rt, "", "http://badgarr.lan/sync/bgr_x")
	if st := rt.syncer.Status(context.Background()); st.Warning != plainHTTPWarning {
		t.Fatalf("warning: %q", st.Warning)
	}
	configure(t, rt, "", "https://badgarr.example/sync/bgr_x")
	if st := rt.syncer.Status(context.Background()); st.Warning != "" {
		t.Fatalf("warning for https: %q", st.Warning)
	}
}
