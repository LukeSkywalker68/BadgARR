package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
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

	// The website has the samples; the job may still be finishing.
	eventually(t, "the sample job to end", func() bool {
		rt.syncer.mu.Lock()
		defer rt.syncer.mu.Unlock()
		return !rt.syncer.sampling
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
	png := testPNG(t, color.RGBA{10, 20, 30, 255})
	silo.poster, _ = base64.StdEncoding.DecodeString(strings.TrimPrefix(png, "data:image/png;base64,"))
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	rt, _ := newTestRuntime(t, siloSrv.URL)
	if resp, _ := call(t, rt, "GET", "/api/poster", nil); resp.GetStatusCode() != 412 {
		t.Fatalf("poster without Silo: %d", resp.GetStatusCode())
	}
	configure(t, rt, "k", "")
	allowed := map[string]bool{"Heat": true, "Alien": true, "Pilot": true}
	prev := ""
	for range 20 {
		query, _ := structpb.NewStruct(map[string]any{"skip": prev})
		resp, err := rt.routes().Handle(context.Background(), &pluginv1.HandleHTTPRequest{Method: "GET", Path: "/api/poster", Query: query, Headers: adminHeaders})
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.Unmarshal(resp.GetBody(), &out)
		if resp.GetStatusCode() != 200 {
			t.Fatalf("poster: %d %s", resp.GetStatusCode(), resp.GetBody())
		}
		title := out["title"].(string)
		if !allowed[title] || (prev != "" && title == prev) {
			t.Fatalf("title %q after %q", title, prev)
		}
		prev = title
		// The page loads the poster through the plug-in.
		img := out["image"].(string)
		if !strings.HasPrefix(img, "api/poster-image/") {
			t.Fatalf("image %q", img)
		}
		got, _ := call(t, rt, "GET", "/"+strings.SplitN(img, "?", 2)[0], nil)
		if got.GetStatusCode() != 200 || got.GetHeaders()["Content-Type"] != "image/png" || len(got.GetBody()) != len(silo.poster) {
			t.Fatalf("poster image: %d %v %d", got.GetStatusCode(), got.GetHeaders(), len(got.GetBody()))
		}
		if out["title"] == "Heat" && (out["badges"].(map[string]any)["resolution"] != "4K" || out["ratings"].(map[string]any)["rating_imdb"] != 8.3) {
			t.Fatalf("heat: %v", out)
		}
	}
	// The pool holds every title with a poster, once, and none without.
	rt.posters.mu.Lock()
	var pool []string
	for _, cd := range rt.posters.cards {
		pool = append(pool, cd.Title)
	}
	rt.posters.mu.Unlock()
	sort.Strings(pool)
	if strings.Join(pool, ",") != "Alien,Heat,Pilot" {
		t.Fatalf("pool: %v", pool)
	}
	if resp, _ := call(t, rt, "GET", "/api/poster-image/99", nil); resp.GetStatusCode() != 404 {
		t.Fatalf("unknown poster: %d", resp.GetStatusCode())
	}
}

// stripes is a bare logo: white bars on transparency.
func stripes(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 90, 40))
	for y := 8; y < 32; y++ {
		for x := 5; x < 85; x++ {
			if (x/6)%2 == 0 {
				img.Set(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestApplyLook(t *testing.T) {
	silo := newFakeSilo()
	silo.apiKey = "k"
	siloSrv := httptest.NewServer(silo.handler())
	defer siloSrv.Close()
	site := newFakeSite(t)
	logo := stripes(t)
	gold := &badgekit.Plate{Fill: "#000000", Border: "#FFD500", Style: "bordered"}
	blue := &badgekit.Plate{Fill: "#000000", Border: "#176BE8", Style: "bordered"}
	site.apply = map[string]any{"packName": "Studio", "replaceExisting": true, "enableBadges": true,
		"look": badgekit.Look{Standard: true, Plate: "pack", Shape: "rounded"},
		"assignments": []badgekit.Assignment{
			{Target: "resolution|2160p", Name: "4K", ImageURL: "https://x/logo.png", ImageData: logo, Plate: gold},
			{Target: "resolution|1080p", Name: "1080p", ImageURL: "https://x/logo.png", ImageData: logo, Plate: blue},
			{Target: "hdr|DV", Name: "DV", ImageURL: "https://x/logo.png", ImageData: logo, Plate: gold},
			// A badge made on the website: the image is its own address.
			{Target: "hdr|DV HLG", Name: "DV+HLG", ImageURL: logo, Design: []byte(`{"txt":"DV+HLG"}`)},
		}}
	rt, _ := newTestRuntime(t, siloSrv.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	rt.syncer.SyncOnce(context.Background(), false)
	if st := rt.syncer.Status(context.Background()); !st.OK {
		t.Fatalf("sync: %+v", st)
	}
	// One logo, two plates, and the made badge: three uploads, each the
	// standard height.
	silo.lock(func() {
		if silo.uploads != 3 || len(silo.images) != 3 {
			t.Fatalf("uploads %d, images %d", silo.uploads, len(silo.images))
		}
		for ref, data := range silo.images {
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil || img.Bounds().Dy() != badgekit.ArtHeight {
				t.Fatalf("image %s: %v %v", ref, err, img.Bounds())
			}
		}
	})
	items := silo.doc(t)["items"].(map[string]any)
	res := items["resolution"].(map[string]any)["valueImages"].(map[string]any)
	hdr := items["hdr"].(map[string]any)["valueImages"].(map[string]any)
	if res["2160p"] == res["1080p"] || res["2160p"] != hdr["DV"] || hdr["DV HLG"] == nil || hdr["DV HLG"] == hdr["DV"] {
		t.Fatalf("refs: %v %v", res, hdr)
	}
}

// A season added at once does not fill the samples: each show is there
// once, by its newest episode, and movies take the places left.
func TestSamplesShowsOnce(t *testing.T) {
	poster, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(testPNG(t, color.RGBA{10, 20, 30, 255}), "data:image/png;base64,"))
	var asked atomic.Int32
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/posters/") {
			asked.Add(1)
			if strings.Contains(r.URL.Path, "broken") {
				http.Error(w, "gone", http.StatusNotFound)
				return
			}
			w.Write(poster)
			return
		}
		items := []map[string]any{}
		switch r.URL.Query().Get("type") {
		case "movie":
			for i := range 15 {
				items = append(items, map[string]any{"content_id": fmt.Sprint("m", i), "type": "movie", "title": fmt.Sprint("Film ", i), "year": 2000 + i, "poster_url": "/posters/film.png"})
			}
		case "episode":
			for _, show := range []string{"Broken", "Long", "Short"} {
				for ep := 20; ep > 0; ep-- {
					items = append(items, map[string]any{"content_id": fmt.Sprint(show, ep), "type": "episode", "title": fmt.Sprint("Part ", ep), "series_title": show,
						"season_number": 1, "episode_number": ep, "series_poster_url": "/posters/" + strings.ToLower(show) + ".png"})
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	defer silo.Close()
	got, err := CollectSamples(context.Background(), &SiloClient{BaseURL: silo.URL, Creds: APIKey("k"), HTTP: silo.Client()})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		if s.Kind == "episode" {
			names = append(names, fmt.Sprintf("%s %d", s.Series, s.Episode))
		} else {
			names = append(names, s.Title)
		}
	}
	want := "Film 0, Film 1, Film 2, Film 3, Film 4, Film 5, Film 6, Long 20, Short 20, Film 7, Film 8, Film 9"
	if list := strings.Join(names, ", "); list != want {
		t.Errorf("samples:\n%s\nwant\n%s", list, want)
	}
	// One request for each poster: a show whose poster fails is not tried
	// again for every episode.
	if n := asked.Load(); n != 13 {
		t.Errorf("%d posters asked for, want 13", n)
	}
}
