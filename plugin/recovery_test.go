package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// How a sync gets over what went wrong: a website that did not answer, a
// full image library, a rating logo that is gone, a guard that must count
// the images people see.

func recoverySetup(t *testing.T, apply map[string]any) (*runtimeServer, *fakeSilo, *fakeSite) {
	silo, _, srv := ppFakeSilo(t)
	site := newFakeSite(t)
	site.apply = apply
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	return rt, silo, site
}

// A sync asked for while BadgARR does not answer is still due after it.
func TestForcedSyncStaysDue(t *testing.T) {
	ctx := context.Background()
	old, _, oldSrv := ppFakeSilo(t)
	silo, _, newSrv := ppFakeSilo(t)
	site := newFakeSite(t)
	site.apply = onePNGProfile(t)
	var down atomic.Bool
	web := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		site.serve(w, r)
	})
	rt, _ := newTestRuntime(t, "")
	connect := func(url string) {
		configureSetup(t, rt, map[string]any{"badgarr_key": web.URL + "/sync/bgr_good", "silo_api_key": "k", "server_url": url})
		rt.syncer.SyncOnce(ctx, rt.syncer.takeKick())
	}
	connect(oldSrv.URL)
	down.Store(true)
	connect(newSrv.URL) // another Silo, while BadgARR is down
	down.Store(false)
	rt.syncer.SyncOnce(ctx, rt.syncer.takeKick())
	if old.counts().uploads != 1 || silo.counts().uploads != 1 {
		t.Errorf("%d and %d uploads: the new Silo never got the profile", old.counts().uploads, silo.counts().uploads)
	}
}

// A failure after the uploads waits with the next try, not uploading the
// profile again at every check.
func TestLateFailureWaits(t *testing.T) {
	gone := ppServe(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	dir := badgekit.KometaRatingDir
	badgekit.KometaRatingDir = gone.URL + "/"
	t.Cleanup(func() { badgekit.KometaRatingDir = dir })
	apply := onePNGProfile(t)
	apply["ratings"] = []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "IMDb"}}
	rt, silo, _ := recoverySetup(t, apply)
	for range 3 {
		rt.syncer.SyncOnce(context.Background(), false)
	}
	if n := silo.counts().uploads; n != 1 {
		t.Errorf("%d uploads in 3 checks, want 1", n)
	}
}

// A library full of images no badge shows is cleared although the sync
// failed on it, so the next one goes through.
func TestFullLibraryIsCleared(t *testing.T) {
	ctx := context.Background()
	silo := newFakeSilo()
	silo.apiKey = "k"
	for i := range maxLibrarySize {
		ref := fmt.Sprintf("old-%d.webp", i)
		silo.images[ref], silo.names[ref] = []byte("x"), fmt.Sprintf("BadgARR Old: %d", i)
	}
	h := silo.handler()
	srv := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		full := false
		silo.lock(func() { full = len(silo.images) >= maxLibrarySize })
		if full && r.Method == http.MethodPost && r.URL.Path == "/api/v2/admin/overlay-images" {
			ppReply(w, http.StatusConflict, map[string]any{"detail": "the badge image library is full"})
			return
		}
		h.ServeHTTP(w, r)
	})
	site := newFakeSite(t)
	site.locked, site.apply = true, onePNGProfile(t)
	rt, _ := newTestRuntime(t, srv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	for range 2 {
		rt.syncer.update(func(st *SyncStatus) { st.RetryAt = time.Time{} })
		rt.syncer.SyncOnce(ctx, false)
	}
	if st := rt.syncer.Status(ctx); !st.OK || len(silo.images) != 1 {
		t.Errorf("%d images left: %s", len(silo.images), st.Message)
	}
}

// Replacing removes an earlier pack's images from the badges the new one
// has none for, too, but not images somebody else put there.
func TestReplacingClearsOtherBadges(t *testing.T) {
	ctx := context.Background()
	png := testPNG(t, color.RGBA{200, 9, 9, 255})
	rt, silo, site := recoverySetup(t, map[string]any{"packName": "Old", "replaceExisting": true, "assignments": []badgekit.Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://example.com/4k.svg", ImageData: png},
		{Target: "edition|IMAX", Name: "IMAX", ImageURL: "https://example.com/imax.svg", ImageData: png}}})
	rt.syncer.SyncOnce(ctx, false)
	silo.lock(func() {
		silo.images["mine.webp"], silo.names["mine.webp"] = []byte("x"), "My own"
		silo.stored = strings.Replace(silo.stored, `"IMAX":`, `"Remastered":"mine.webp","IMAX":`, 1)
	})
	next := onePNGProfile(t)
	next["replaceExisting"] = true
	site.lock(func() { site.revision, site.apply = "r2", next })
	rt.syncer.SyncOnce(ctx, false)
	item, _ := silo.doc(t)["items"].(map[string]any)["edition"].(map[string]any)
	if images := fmt.Sprint(item["valueImages"]); images != "map[Remastered:mine.webp]" {
		t.Errorf("edition images: %s", images)
	}
}

// The removal guard counts the images people see, not the blank ones that
// hide a value.
func TestGuardCountsNoBlanks(t *testing.T) {
	var real, blank []string
	for i := range 20 {
		if i < 12 {
			real = append(real, fmt.Sprintf(`"S%d":"ref%d"`, i, i))
		}
		blank = append(blank, fmt.Sprintf(`"N%d":"blank"`, i))
	}
	stored := `{"version":2,"items":{"studio":{"valueImages":{` + strings.Join(real, ",") + `}},"network":{"valueImages":{` + strings.Join(blank, ",") + `}}}}`
	merge := func(images int, hide bool) error {
		req := ApplyRequest{Apply: badgekit.Apply{ReplaceExisting: true, Guard: 0.5}, blankRefs: map[string]bool{"blank": true}}
		refs := map[string]string{"blank": "blank"}
		for i := range images {
			url := fmt.Sprintf("https://x/%d.png", i)
			req.Assignments = append(req.Assignments, badgekit.Assignment{Target: fmt.Sprintf("studio|S%d", i), ImageURL: url})
			refs[url] = fmt.Sprintf("ref%d", i)
		}
		for i := range 20 {
			if hide {
				req.Assignments = append(req.Assignments, badgekit.Assignment{Target: fmt.Sprintf("network|N%d", i), Name: badgekit.BlankName, Blank: true})
			}
		}
		_, err := mergeDocument(stored, req, refs)
		return err
	}
	var held *heldError
	if err := merge(12, false); err != nil {
		t.Errorf("held back though no image goes: %v", err)
	}
	if err := merge(1, true); !errors.As(err, &held) {
		t.Errorf("11 of 12 images go, and the guard says %v", err)
	}
}

// A report about many failed images is cut, as the website refuses a large
// one and nobody would learn why the sync failed.
func TestReportIsCut(t *testing.T) {
	rt, _, site := recoverySetup(t, onePNGProfile(t))
	rt.syncer.SyncOnce(context.Background(), false)
	rt.syncer.mu.Lock()
	f := fence{gen: rt.syncer.gen, link: site.srv.URL + "/sync/bgr_good", cfg: rt.syncer.settingsID()}
	rt.syncer.mu.Unlock()
	rt.syncer.report(context.Background(), f, false, strings.Repeat("é", 20000), "r1", 0)
	if got := site.lastReport(t).Message; got != strings.Repeat("é", maxReportMsg) {
		t.Errorf("%d bytes sent", len(got))
	}
}
