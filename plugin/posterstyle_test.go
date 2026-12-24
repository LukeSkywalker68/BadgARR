package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

const customStyle = `{"version":4,"preset":"minimal","style":{"size":1.2,"shape":"pill","background":"#262632e6","borderWidth":2,"fontWeight":700,"shadow":false},` +
	`"order":[],"items":{"rating_imdb":{"enabled":true,"position":"right-edge","accentColor":"#ffcc00"},"rating_rt":{"enabled":true,"position":"right-edge"}}}`

// The poster badge style is what an admin chose in Silo: it reaches the
// plug-in's page and goes to the website with the samples. A field Silo
// does not document (a weight of 700) is left out, the rest stays.
func TestPosterStyle(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey, silo.stored = "k", customStyle
	silo.poster, _ = base64.StdEncoding.DecodeString(strings.TrimPrefix(testPNG(t, color.RGBA{10, 20, 30, 255}), "data:image/png;base64,"))
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "assignments": []any{}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	rt.syncer.collect = CollectSamples
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")

	const want = `{"preset":"minimal","shape":"pill","background":"#262632e6","borderWidth":2,"shadow":false,"accents":{"rating_imdb":"#ffcc00"}}`
	_, cur := call(t, rt, http.MethodGet, "/api/current", nil)
	data, _ := json.Marshal(cur["style"])
	var page badgekit.PosterStyle
	_ = json.Unmarshal(data, &page)
	if got, _ := json.Marshal(page); string(got) != want {
		t.Errorf("the page:\n got %s\nwant %s", got, want)
	}

	sent := func() (style *badgekit.PosterStyle) {
		site.lock(func() { style = site.style })
		return style
	}
	idle := func() bool {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return !rt.syncer.sampling
	}
	rt.syncer.SyncOnce(context.Background(), false)
	eventually(t, "the style", func() bool { return sent() != nil && idle() })
	if got, _ := json.Marshal(sent()); string(got) != want {
		t.Errorf("the website:\n got %s\nwant %s", got, want)
	}

	// A plug-in just updated to send it does so at its next check, though
	// it sent samples not long ago.
	site.lock(func() { site.style = nil })
	rt.syncer.mu.Lock()
	rt.syncer.st.StyleSent = time.Time{}
	rt.syncer.mu.Unlock()
	rt.syncer.SyncOnce(context.Background(), false)
	eventually(t, "the style after an update", func() bool { return sent() != nil && idle() })
}

// Without Silo's answer there is no style to send.
func TestReadPosterStyleFailures(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	srv := httptest.NewServer(silo.handler())
	defer srv.Close()
	read := func(url string) *badgekit.PosterStyle {
		rt, _ := newTestRuntime(t, url)
		configure(t, rt, "k", "")
		return ReadPosterStyle(context.Background(), rt.siloClient(context.Background()))
	}
	if st := read(srv.URL); st == nil || st.Preset != "classic" {
		t.Errorf("nothing stored is Silo's default: %+v", st)
	}
	silo.mu.Lock()
	silo.stored = "not json"
	silo.mu.Unlock()
	if st := read(srv.URL); st != nil {
		t.Errorf("unreadable settings: %+v", st)
	}
	if st := read(ppClosedURL()); st != nil {
		t.Errorf("no Silo: %+v", st)
	}
}
