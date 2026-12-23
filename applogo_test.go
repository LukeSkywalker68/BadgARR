package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/titlelogo"
)

func flatPNG(w, h int, c color.Color) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// appSilo is a Silo with one film: it notes each request's sign-in.
type appSilo struct {
	mu    sync.Mutex
	item  string
	kind  string // of the item's answer
	seen  map[string][]http.Header
	logo  func(w http.ResponseWriter, r *http.Request)
	prefs string // of the profile
	down  bool   // the badge settings
}

func (s *appSilo) asked(path string) []http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.seen[path]
}

func (s *appSilo) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func (s *appSilo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.seen[r.URL.Path] = append(s.seen[r.URL.Path], r.Header.Clone())
	item, kind, logo, prefs, down := s.item, s.kind, s.logo, s.prefs, s.down
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch p := r.URL.Path; {
	case strings.HasPrefix(p, "/api/v2/catalog/items/"):
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("ETag", `"silo"`)
		_, _ = io.WriteString(w, item)
	case p == "/api/v2/settings/overlay-config" && !down:
		_, _ = io.WriteString(w, `{"defaults":"{\"items\":{\"resolution\":{\"enabled\":true,\"valueImages\":{\"2160p\":\"r4k.png\"}}}}","images":[{"ref":"r4k.png"},{"ref":"mine.png"}]}`)
	case p == "/api/v2/settings/values/effective" && !down:
		_, _ = io.WriteString(w, prefs)
	case strings.HasPrefix(p, "/api/v2/overlay-images/"):
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(flatPNG(240, 120, color.NRGBA{0, 0, 255, 255}))
	case p == "/api/v2/artwork/logo":
		logo(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type appHarness struct {
	*harness
	silo  *appSilo
	proxy string
	owner *http.Client
	web   *struct {
		sync.Mutex
		asked []string
		fail  bool
	}
}

const appIcons = `{"icons":{"scale":2,"posters":false,"app":true}}`

func newAppHarness(t *testing.T) *appHarness {
	t.Helper()
	h := &appHarness{harness: newHarness(t), silo: &appSilo{seen: map[string][]http.Header{}, kind: "application/json; charset=utf-8", prefs: `{"items":[]}`}, web: &struct {
		sync.Mutex
		asked []string
		fail  bool
	}{}}
	h.silo.item = strings.Replace(appFilm, `"/logo"`, `"/api/v2/artwork/logo?sig=1"`, 1)
	h.silo.logo = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(flatPNG(800, 200, color.NRGBA{255, 0, 0, 255}))
	}
	silo := httptest.NewServer(h.silo)
	t.Cleanup(silo.Close)
	h.app.cfg.SiloURL, _ = url.Parse(silo.URL)
	h.app.cfg.SiloProxyListen = ":7980"
	h.app.appLogos.wait = appDrawFor // drawing is slow under the race detector
	h.app.appLogos.web = func(_ context.Context, address string, _ int64) ([]byte, error) {
		h.web.Lock()
		defer h.web.Unlock()
		h.web.asked = append(h.web.asked, address)
		if h.web.fail {
			return nil, errors.New("down")
		}
		return flatPNG(40, 40, color.NRGBA{0, 255, 0, 255}), nil
	}
	proxy := httptest.NewServer(h.app.SiloProxy())
	t.Cleanup(proxy.Close)
	h.proxy = proxy.URL
	h.owner = newClient()
	h.signIn(h.owner, "friend@x.test")
	return h
}

func (h *appHarness) save(body string) {
	h.t.Helper()
	if st, out := h.do(h.owner, "PUT", "/api/rating-icons", body, true); st != 200 {
		h.t.Fatalf("saving the icons: %d %v", st, out)
	}
}

var phoneApp = map[string]string{"X-Silo-Client-Family": "mobile", "X-Silo-Device-Platform": "iOS", "Authorization": "Bearer secret", "X-Profile-Id": "p1", "If-None-Match": `"silo"`, "Accept-Encoding": "gzip"}

func (h *appHarness) get(path string, headers map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	req, _ := http.NewRequest("GET", h.proxy+path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

// title opens a title in an app: its details, and the drawn logo's address
// ("" when the details are Silo's own).
func (h *appHarness) title(headers map[string]string) (item map[string]any, logo string) {
	h.t.Helper()
	resp, b := h.get("/api/v2/catalog/items/abc", headers)
	if resp.StatusCode != 200 || json.Unmarshal(b, &item) != nil || resp.ContentLength >= 0 && resp.ContentLength != int64(len(b)) {
		h.t.Fatalf("the title: %d %d %s", resp.StatusCode, resp.ContentLength, b)
	}
	logo, _ = item["logo_url"].(string)
	if !strings.HasPrefix(logo, proxyLogoPath) {
		h.silo.mu.Lock()
		same := string(b) == h.silo.item
		h.silo.mu.Unlock()
		if !same || resp.Header.Get("ETag") != `"silo"` {
			h.t.Fatalf("neither drawn nor Silo's own: %s", b)
		}
		return item, ""
	}
	if resp.Header.Get("ETag") != "" {
		h.t.Error("the changed details have Silo's ETag")
	}
	return item, logo
}

func TestAppLogo(t *testing.T) {
	h := newAppHarness(t)
	// Off until an admin turns it on.
	h.save(`{"icons":{"scale":2,"posters":false}}`)
	if _, logo := h.title(phoneApp); logo != "" {
		t.Fatal("the badges are on by default")
	}
	h.save(appIcons)
	item, logo := h.title(phoneApp)
	if logo == "" {
		t.Fatal("no badges")
	}
	// What is on the picture isn't there as text too; the rest is.
	if _, ok := item["year"]; ok || item["content_rating"] != nil || fmt.Sprint(item["ratings"]) != "[]" {
		t.Errorf("shown twice: %v %v %v", item["year"], item["content_rating"], item["ratings"])
	}
	if item["title"] != "A Film" || item["imdb_id"] != "tt0000007" || item["rating_sources"] == nil || item["tmdb_id"] != 7.0 {
		t.Errorf("the rest changed: %v", item)
	}
	resp, b := h.get(logo, nil)
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("the picture: %d %v %v", resp.StatusCode, resp.Header, err)
	}
	var red, green, blue int
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			switch r, g, bl, _ := img.At(x, y).RGBA(); [3]uint32{r >> 8, g >> 8, bl >> 8} {
			case [3]uint32{255, 0, 0}:
				red++
			case [3]uint32{0, 255, 0}:
				green++
			case [3]uint32{0, 0, 255}:
				blue++
			}
		}
	}
	if red < 10000 || green < 3000 || blue < 1500 {
		t.Errorf("logo %d, icons %d, the 4K badge %d", red, green, blue)
	}
	// Silo's settings are asked for with the app's own sign-in; pictures without.
	for path, signed := range map[string]bool{"/api/v2/settings/overlay-config": true, "/api/v2/settings/values/effective": true, "/api/v2/artwork/logo": false, "/api/v2/overlay-images/r4k.png": false} {
		got := h.silo.asked(path)
		if len(got) != 1 || (got[0].Get("Authorization") == "Bearer secret") != signed || (got[0].Get("X-Profile-Id") == "p1") != signed || got[0].Get("If-None-Match") != "" {
			t.Errorf("%s: %v", path, got)
		}
	}
	// Again: from memory, though Silo signs the logo's address anew.
	h.silo.set(func() { h.silo.item = strings.Replace(h.silo.item, "sig=1", "sig=2", 1) })
	if _, again := h.title(phoneApp); again != logo || len(h.silo.asked("/api/v2/artwork/logo")) != 1 {
		t.Errorf("drawn anew: %s, %s", logo, again)
	}
	// A TV has its own layout, a browser Silo's own details, as has whoever asks for something else.
	tv := map[string]string{"X-Silo-Device-Platform": "roku", "Authorization": "Bearer secret"}
	if _, other := h.title(tv); other == "" || other == logo {
		t.Errorf("a TV's picture: %q", other)
	}
	if _, web := h.title(map[string]string{"X-Silo-Client-Family": "web", "X-Silo-Device-Platform": "iOS Web", "Authorization": "Bearer secret"}); web != "" {
		t.Error("a browser got the badges")
	}
	if _, none := h.title(map[string]string{"Authorization": "Bearer secret"}); none != "" {
		t.Error("an unknown program got the badges")
	}
	if resp, _ := h.get("/api/v2/catalog/items/abc", map[string]string{"X-Silo-Client-Family": "mobile"}); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a sign-in: %d", resp.StatusCode)
	}
	// A forgotten picture is not "not found": the apps remember that.
	if resp, _ := h.get(proxyLogoPath+"0123.png", nil); resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("a forgotten picture: %d %v", resp.StatusCode, resp.Header)
	}
}

// A tall logo keeps its scores: they stand below it on a phone, else beside it.
func TestAppLogoTall(t *testing.T) {
	h := newAppHarness(t)
	h.save(appIcons)
	h.silo.set(func() {
		h.silo.logo = func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(flatPNG(500, 460, color.NRGBA{255, 0, 0, 255}))
		}
	})
	for _, app := range []map[string]string{phoneApp, {"X-Silo-Client-Family": "desktop", "Authorization": "Bearer secret"}, {"X-Silo-Client-Family": "tv", "Authorization": "Bearer secret"}} {
		item, logo := h.title(app)
		if logo == "" || item["year"] != nil || fmt.Sprint(item["ratings"]) != "[]" {
			t.Errorf("%s: %q, year %v, scores %v", app["X-Silo-Client-Family"], logo, item["year"], item["ratings"])
		}
	}
}

// A title without a logo gets its name in type.
func TestAppLogoName(t *testing.T) {
	h := newAppHarness(t)
	h.save(appIcons)
	film := h.silo.item
	named := func(name, logo string) {
		h.silo.set(func() {
			h.silo.item = strings.NewReplacer(`"/api/v2/artwork/logo?sig=1"`, logo, "A Film", name).Replace(film)
		})
	}
	seen := map[string]string{}
	for _, name := range []string{"Kakegurui: The Movie", "Shōgun"} {
		for _, none := range []string{`""`, `null`} {
			named(name, none)
			item, logo := h.title(phoneApp)
			if logo == "" || item["title"] != name || item["year"] != nil || item["content_rating"] != nil || fmt.Sprint(item["ratings"]) != "[]" {
				t.Errorf("%s: %q, %v", name, logo, item)
			}
			if resp, b := h.get(logo, nil); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || len(b) < 1000 {
				t.Errorf("%s: the picture: %d, %d bytes", name, resp.StatusCode, len(b))
			}
			if seen[logo] != "" && seen[logo] != name {
				t.Errorf("%s has the picture of %s", name, seen[logo])
			}
			seen[logo] = name
		}
	}
	if len(seen) != 2 || len(h.silo.asked("/api/v2/artwork/logo")) != 0 {
		t.Errorf("%d pictures for two names, %d logos asked for", len(seen), len(h.silo.asked("/api/v2/artwork/logo")))
	}
	// Once Silo has a logo, that is on it.
	named("Shōgun", `"/api/v2/artwork/logo?sig=1"`)
	if _, logo := h.title(phoneApp); logo == "" || seen[logo] != "" || len(h.silo.asked("/api/v2/artwork/logo")) != 1 {
		t.Errorf("with a logo: %q", logo)
	}
}

func TestAppLogoOwnSettings(t *testing.T) {
	h := newAppHarness(t)
	h.save(`{"icons":{"scale":2,"posters":false,"app":true,"appBadges":["resolution"]}}`)
	h.silo.prefs = `{"items":[{"key":"ui.card_overlays","source":"profile","value":{"items":{"resolution":{"enabled":true,"valueImages":{"2160p":"mine.png"}}}}}]}`
	item, logo := h.title(phoneApp)
	if logo == "" || len(h.silo.asked("/api/v2/overlay-images/mine.png")) != 1 || len(h.silo.asked("/api/v2/overlay-images/r4k.png")) != 0 {
		t.Errorf("the profile's own badges: %q", logo)
	}
	// Nothing about the year, age rating or scores is on it, so they stay.
	if item["year"] != 2026.0 || item["content_rating"] != "PG-13" || len(item["ratings"].([]any)) != 2 {
		t.Errorf("text that is not on the picture went: %v", item)
	}
}

func TestAppLogoLeavesAlone(t *testing.T) {
	h := newAppHarness(t)
	h.save(appIcons)
	film, good := h.silo.item, h.silo.logo
	for name, c := range map[string]func(){
		"an episode": func() { h.silo.item = strings.Replace(film, `"movie"`, `"episode"`, 1) },
		"no logo and no name": func() {
			h.silo.item = strings.NewReplacer(`"/api/v2/artwork/logo?sig=1"`, `""`, "A Film", "").Replace(film)
		},
		"no logo and a name in other letters": func() {
			h.silo.item = strings.NewReplacer(`"/api/v2/artwork/logo?sig=1"`, `null`, "A Film", "賭ケグルイ").Replace(film)
		},
		"not JSON":                   func() { h.silo.kind = "text/plain" },
		"nothing to show":            func() { h.silo.item = `{"type":"movie","logo_url":"/api/v2/artwork/logo"}` },
		"details that are too large": func() { h.silo.item = `{"type":"movie","x":"` + strings.Repeat("x", maxAppItem) + `"}` },
		"a logo that is gone":        func() { h.silo.logo = func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) } },
		"a logo that is no picture": func() {
			h.silo.logo = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }
		},
		"a logo that is too large": func() {
			h.silo.logo = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, maxAppLogo+1)) }
		},
		"a logo that leads in circles": func() {
			h.silo.logo = func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/api/v2/artwork/logo", http.StatusFound) // itself
			}
		},
		"a logo's odd address": func() { h.silo.item = strings.Replace(film, `"/api/v2/artwork/logo?sig=1"`, `"http://[x"`, 1) },
	} {
		h.silo.set(func() { h.silo.item, h.silo.logo, h.silo.kind = film, good, "application/json"; c() })
		resp, b := h.get("/api/v2/catalog/items/abc", phoneApp)
		if want := h.silo.item; resp.StatusCode != 200 || string(b) != want || resp.Header.Get("ETag") != `"silo"` {
			t.Errorf("%s: %d, %d of %d bytes", name, resp.StatusCode, len(b), len(want))
		}
	}
	// It works again right away.
	h.silo.set(func() { h.silo.item, h.silo.logo, h.silo.kind = film, good, "application/json" })
	if _, logo := h.title(phoneApp); logo == "" {
		t.Error("no badges after the failures")
	}
}

func TestAppLogoWithout(t *testing.T) {
	h := newAppHarness(t)
	h.save(appIcons)
	// Icons that can't be had become names; Silo's badge settings, no images.
	h.web.fail, h.silo.down = true, true
	// The logo is in the file storage, which is asked without a sign-in.
	var logo string
	h.silo.item = strings.Replace(h.silo.item, `"/api/v2/artwork/logo?sig=1"`, `"https://files.example/logo.png?sig=1"`, 1)
	old := h.app.appLogos.web
	h.app.appLogos.web = func(ctx context.Context, address string, limit int64) ([]byte, error) {
		if strings.HasPrefix(address, "https://files.example/") {
			return flatPNG(800, 200, color.White), nil
		}
		return old(ctx, address, limit)
	}
	if _, logo = h.title(phoneApp); logo == "" {
		t.Fatal("no badges without the icons")
	}
	asked := len(h.web.asked)
	if _, again := h.title(phoneApp); again != logo || len(h.web.asked) != asked {
		t.Errorf("the icons are tried on every visit: %d, then %d", asked, len(h.web.asked))
	}
	for _, p := range h.app.appLogos.drawn {
		if left := time.Until(p.until); left > appRetryFor {
			t.Errorf("a picture without its icons is kept for %v", left)
		}
	}
	// Silo's own name in the address is Silo itself.
	h.silo.set(func() {
		h.silo.item = strings.Replace(h.silo.item, "https://files.example/logo.png", h.app.cfg.SiloURL.String()+"/api/v2/artwork/logo", 1)
	})
	if _, own := h.title(phoneApp); own == "" || len(h.silo.asked("/api/v2/artwork/logo")) != 1 {
		t.Errorf("Silo's own address: %q", own)
	}
}

func TestAppLogoSlow(t *testing.T) {
	h := newAppHarness(t)
	h.save(appIcons)
	h.app.appLogos.wait = 300 * time.Millisecond
	free, good := make(chan struct{}), h.silo.logo
	h.silo.logo = func(w http.ResponseWriter, r *http.Request) { <-free; good(w, r) }
	start := time.Now()
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if resp, b := h.get("/api/v2/catalog/items/abc", phoneApp); resp.StatusCode != 200 || string(b) != h.silo.item {
				t.Errorf("while drawing: %d %s", resp.StatusCode, b)
			}
		})
	}
	wg.Wait()
	if took := time.Since(start); took < 300*time.Millisecond || took > appDrawFor/2 {
		t.Errorf("the app waited %v", took)
	}
	close(free)
	for range 100 {
		if _, logo := h.title(phoneApp); logo != "" {
			if n := len(h.silo.asked("/api/v2/artwork/logo")); n != 1 {
				t.Errorf("%d drawings for one picture", n)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the drawing isn't there for the next visit")
}

func TestAppLayout(t *testing.T) {
	left := titlelogo.Phone
	left.Left = true
	for _, c := range []struct {
		family, platform string
		want             *titlelogo.Layout
	}{
		{"mobile", "iOS", &titlelogo.Phone}, {"mobile", "android", &titlelogo.Phone}, {"tablet", "android", &titlelogo.Phone}, {"tablet", "iOS", &left}, {"desktop", "macOS", &titlelogo.Mac}, {"", "macos", &titlelogo.Mac},
		{"tv", "tvOS", &titlelogo.TV}, {"tv", "android-tv", &titlelogo.TV}, {"", "Roku", &titlelogo.TV}, {"", "android", &titlelogo.Phone}, {"web", "iOS Web", nil}, {"", "", nil}, {"", "windows", nil},
	} {
		h := http.Header{}
		h.Set("X-Silo-Client-Family", c.family)
		h.Set("X-Silo-Device-Platform", c.platform)
		if got, ok := appLayout(h); ok != (c.want != nil) || ok && got != *c.want {
			t.Errorf("%s %s: %+v %v", c.family, c.platform, got, ok)
		}
	}
}

func TestAppLogosForget(t *testing.T) {
	l := newAppLogos(nil, func() bool { return false })
	big := make([]byte, appLogoBytes/4)
	for i := range 6 {
		l.keep(fmt.Sprint("key", i), &appPicture{name: fmt.Sprint(i), data: big, until: time.Now().Add(time.Hour)})
		l.mu.Lock()
		l.served["0"].used = time.Now().Add(time.Minute) // looked at all the time
		l.mu.Unlock()
	}
	if len(l.served) != 4 || len(l.drawn) != 4 || l.bytes != appLogoBytes || l.served["0"] == nil || l.served["5"] == nil || l.served["1"] != nil {
		t.Errorf("%d pictures, %d keys, %d bytes", len(l.served), len(l.drawn), l.bytes)
	}
	// The same picture for two keys counts once.
	l.keep("other", &appPicture{name: "5", data: big})
	if l.bytes != appLogoBytes || len(l.drawn) != 5 {
		t.Errorf("counted twice: %d, %d keys", l.bytes, len(l.drawn))
	}
	// A drawing that stopped is no picture for those who waited.
	start, end := make(chan struct{}), make(chan struct{})
	go func() {
		_, _ = l.picture(context.Background(), "x", func() (*appPicture, error) { close(start); <-end; return nil, errors.New("no") })
	}()
	<-start
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.picture(ctx, "x", nil); err == nil {
		t.Error("waited on after giving up")
	}
	time.AfterFunc(20*time.Millisecond, func() { close(end) })
	if _, err := l.picture(context.Background(), "x", func() (*appPicture, error) { return nil, errors.New("no") }); err == nil {
		t.Error("a failed drawing is a picture")
	}
}

func TestAppPreview(t *testing.T) {
	h := newAppHarness(t)
	ask := func(c *http.Client, body string) (int, string, image.Config) {
		req, _ := http.NewRequest("POST", h.srv.URL+"/api/rating-icons/app-preview", strings.NewReader(body))
		req.Header.Set("X-Badgarr", "1")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		cfg, _ := png.DecodeConfig(bytes.NewReader(b))
		return resp.StatusCode, string(b), cfg
	}
	seen := map[string]bool{}
	for _, body := range []string{`{}`, `{"series":true}`, `{"screen":"mac"}`, `{"screen":"tv"}`, `{"screen":"tv","series":true}`, `{"icons":{"scale":2,"appBadges":["year"]}}`} {
		st, pic, cfg := ask(h.owner, body)
		if st != 200 || cfg.Width < 300 || cfg.Height < 200 || seen[pic] {
			t.Errorf("%s: %d, %dx%d", body, st, cfg.Width, cfg.Height)
		}
		seen[pic] = true
	}
	for _, body := range []string{`no`, `{"icons":{"scale":2,"appBadges":[]}}`, `{"icons":{"scale":2,"appBadges":["runtime"]}}`} {
		if st, out, _ := ask(h.owner, body); st != 400 || !strings.Contains(out, "error") {
			t.Errorf("%s: %d %s", body, st, out)
		}
	}
	if st, _, _ := ask(newClient(), `{}`); st != 401 {
		t.Errorf("signed out: %d", st)
	}
	if len(h.silo.asked("/api/v2/artwork/logo")) != 0 {
		t.Error("the preview asked Silo")
	}
}

func TestAppRankCharts(t *testing.T) {
	h := newAppHarness(t)
	ri := defaultRatingIcons()
	ctx := context.Background()
	if c := h.app.appRankCharts(ctx, ri); c != nil {
		t.Errorf("charts without MDBList: %v", c)
	}
	free := make(chan struct{})
	mdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-free
		_, _ = io.WriteString(w, `{}`)
	}))
	defer mdb.Close()
	old := mdblistAPI
	mdblistAPI = mdb.URL
	h.app.ratings = newExtraRatings(&Config{MDBListKey: "k"}, h.app.store)
	// MDBList takes too long: the title goes without its places.
	start := time.Now()
	if c := h.app.appRankCharts(ctx, ri); c != nil || time.Since(start) > appChartWait+appDrawFor/2 {
		t.Errorf("waited %v for %v", time.Since(start), c)
	}
	close(free)
	for range 100 {
		if c := h.app.appRankCharts(ctx, ri); c != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mdblistAPI = old
	ri.AppBadges = []string{"year"}
	if c := h.app.appRankCharts(ctx, ri); c != nil {
		t.Errorf("charts nobody asked for: %v", c)
	}
}

func TestAppSiloAddressGone(t *testing.T) {
	h := newAppHarness(t)
	h.app.cfg.SiloURL = nil
	ctx, req := context.Background(), httptest.NewRequest("GET", "/api/v2/catalog/items/abc", nil)
	if _, err := h.app.askSilo(ctx, req, "/x", ""); err == nil {
		t.Error("asked no Silo")
	}
	if _, err := h.app.siloLogo(ctx, req, "/logo"); err == nil {
		t.Error("a logo from no Silo")
	}
	for _, src := range []string{"silo:a.png", "own:nothing", "mark:nothing", "ftp:x", ""} {
		if _, err := h.app.appIconFile(ctx, src); err == nil {
			t.Errorf("%q is a picture", src)
		}
	}
}
