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
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

func TestSizeFor(t *testing.T) {
	cases := []struct{ level, style, scale float64 }{
		{0.45, 0.75, 0.6}, {0.6, 0.75, 0.8}, {0.75, 0.75, 1}, {1, 1, 1}, {1.5, 1.5, 1}, {2, 2, 1},
	}
	for _, c := range cases {
		style, scale := badgekit.SizeFor(c.level)
		if style != c.style || scale != c.scale {
			t.Errorf("SizeFor(%v) = %v, %v; want %v, %v", c.level, style, scale, c.style, c.scale)
		}
	}
}

func TestScaledBadgeRoundTrip(t *testing.T) {
	src := badge(t, 300, 80, 20, color.NRGBA{0, 0, 0, 0}, false)
	for _, scale := range []float64{1, 0.8, 0.6} {
		out, err := normalizeBadgeScaled(src, scale)
		if err != nil {
			t.Fatal(err)
		}
		img, _ := png.Decode(bytes.NewReader(out))
		if scale < 1 && img.Bounds().Dy() != standardHeight {
			t.Fatalf("scale %v: height %d", scale, img.Bounds().Dy())
		}
		got, err := measureImageScale(out)
		if err != nil || got != scale {
			t.Fatalf("scale %v measured as %v (%v)", scale, got, err)
		}
	}
	if _, err := normalizeBadgeScaled(src, 0.2); err == nil {
		t.Fatal("scale 0.2 accepted")
	}
}

func pngLogo(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	for y := 4; y < 36; y++ {
		for x := 4; x < 76; x++ {
			img.Set(x, y, color.NRGBA{240, 200, 0, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// SaveRatings downloads the chosen logo, uploads it, and writes the rating
// badges while keeping an administrator's own image and everything else.
func TestSaveRatings(t *testing.T) {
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

	stored := `{"version":2,"preset":"classic","order":[],"items":{"rating_tmdb":{"enabled":true,"position":"right-edge","image":"mine.webp"},"year":{"enabled":true,"position":"bottom-left"}}}`
	var saved, uploadedName string
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/admin/overlay-images":
			_ = r.ParseMultipartForm(1 << 20)
			uploadedName = r.FormValue("name")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"ref":"imdb.webp"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e"`)
			_ = json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: stored})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			body, _ := io.ReadAll(r.Body)
			var v struct{ Value string }
			_ = json.Unmarshal(body, &v)
			saved = v.Value
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer silo.Close()
	client := &SiloClient{BaseURL: silo.URL, Creds: APIKey("k"), HTTP: &http.Client{Timeout: 5 * time.Second}}

	bad := [][]badgekit.RatingSetting{
		{{ID: "rating_nope", Enabled: true}},
		{{ID: "rating_imdb", Enabled: true, Position: "middle"}},
		{{ID: "rating_imdb", Enabled: true, Logo: "TMDb"}},
		{{ID: "rating_imdb"}, {ID: "rating_imdb"}},
	}
	for _, list := range bad {
		if _, err := SaveRatings(context.Background(), client, list); err == nil {
			t.Errorf("accepted %+v", list)
		}
	}
	if saved != "" {
		t.Fatal("an invalid list changed Silo")
	}

	msg, err := SaveRatings(context.Background(), client, []badgekit.RatingSetting{
		{ID: "rating_imdb", Enabled: true, Position: "left-edge", Logo: "IMDb"},
		{ID: "rating_tmdb", Enabled: true, Position: "right-edge", Logo: badgekit.KeepLogo},
		{ID: "rating_rt", Enabled: false, Position: "left-edge", Logo: "RT-Crit-Fresh"},
		{ID: "rating_rt_audience", Enabled: true, Position: "bottom-left", Logo: ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if uploadedName != "BadgARR Kometa ratings: IMDb" {
		t.Errorf("uploaded as %q", uploadedName)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(saved), &doc); err != nil {
		t.Fatal(err)
	}
	items := doc["items"].(map[string]any)
	get := func(id string) map[string]any { return items[id].(map[string]any) }
	if get("rating_imdb")["image"] != "imdb.webp" || get("rating_imdb")["enabled"] != true {
		t.Errorf("imdb: %v", get("rating_imdb"))
	}
	if get("rating_tmdb")["image"] != "mine.webp" {
		t.Errorf("tmdb lost the admin's own image: %v", get("rating_tmdb"))
	}
	if get("rating_rt")["enabled"] != false {
		t.Errorf("rt: %v", get("rating_rt"))
	}
	if _, ok := get("rating_rt_audience")["image"]; ok || get("rating_rt_audience")["position"] != "bottom-left" {
		t.Errorf("rt audience: %v", get("rating_rt_audience"))
	}
	if items["year"] == nil {
		t.Error("untouched badge dropped")
	}
	if !strings.Contains(msg, "IMDb") {
		t.Errorf("message %q", msg)
	}
}

// Silo Rating Icons' logos: a PNG logo is downloaded from the pinned icons
// address, an SVG logo arrives as the PNG the website's browser drew, and
// both are uploaded under their own pack, which the size setting leaves
// alone.
func TestSaveRatingIcons(t *testing.T) {
	ctx := context.Background()
	logo := pngLogo(t)
	var asked []string
	missing := false
	icons := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if missing || r.URL.Path != "/rt_fresh.png" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(logo)
	}))
	defer icons.Close()
	old := badgekit.RatingIconsDir
	badgekit.RatingIconsDir = icons.URL + "/"
	defer func() { badgekit.RatingIconsDir = old }()

	var uploaded []string
	saved := ""
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/admin/overlay-images":
			_ = r.ParseMultipartForm(1 << 20)
			uploaded = append(uploaded, r.FormValue("name"))
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"ref":"ref%d.webp"}`, len(uploaded))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e"`)
			_ = json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: `{"version":2,"items":{}}`})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			body, _ := io.ReadAll(r.Body)
			var v struct{ Value string }
			_ = json.Unmarshal(body, &v)
			saved = v.Value
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer silo.Close()
	client := &SiloClient{BaseURL: silo.URL, Creds: APIKey("k"), HTTP: &http.Client{Timeout: 5 * time.Second}}
	drawn := "data:image/png;base64," + base64.StdEncoding.EncodeToString(logo)

	// An undrawn SVG logo, a drawing that is not a PNG, or a PNG logo that
	// cannot be downloaded changes nothing.
	for _, c := range []struct {
		list []badgekit.RatingSetting
		err  string
	}{
		{[]badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "IMDb-Official"}}, "the IMDb logo has not been drawn yet: open the profile on the BadgARR website and save it again"},
		{[]badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true, Logo: "IMDb-Official", ImageData: "data:image/svg+xml;base64,PHN2Zy8+"}}, "IMDb: the drawn logo is not a PNG"},
		{[]badgekit.RatingSetting{{ID: "rating_tmdb", Enabled: true, Logo: "TMDB-Alt", ImageData: "data:image/png;base64,%%%"}}, "the TMDB icon: unreadable inline image"},
	} {
		if _, err := SaveRatings(ctx, client, c.list); err == nil || !strings.Contains(err.Error(), c.err) {
			t.Errorf("%+v: %v", c.list, err)
		}
	}
	missing = true
	if _, err := SaveRatings(ctx, client, []badgekit.RatingSetting{{ID: "rating_rt", Enabled: true, Logo: "RT-Official"}}); err == nil ||
		!strings.Contains(err.Error(), "cannot download the Fresh tomato logo from Silo Rating Icons") {
		t.Errorf("missing icon: %v", err)
	}
	missing = false
	if saved != "" || len(uploaded) != 0 {
		t.Fatalf("a refused list changed Silo: %q %v", saved, uploaded)
	}

	asked = nil
	msg, err := SaveRatings(ctx, client, []badgekit.RatingSetting{
		{ID: "rating_imdb", Enabled: true, Logo: "IMDb-Official", ImageData: drawn},
		{ID: "rating_rt", Enabled: true, Logo: "RT-Official"},
		{ID: "rating_rt_audience", Enabled: true, Position: "right-edge", Logo: "Popcorn-Alt", ImageData: drawn},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"BadgARR Silo Rating Icons: IMDb-Official", "BadgARR Silo Rating Icons: RT-Official", "BadgARR Silo Rating Icons: Popcorn-Alt"}
	if strings.Join(uploaded, "|") != strings.Join(want, "|") {
		t.Errorf("uploaded %q", uploaded)
	}
	if strings.Join(asked, "|") != "/rt_fresh.png" {
		t.Errorf("downloaded %q; only the PNG logo should be", asked)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(saved), &doc); err != nil {
		t.Fatal(err)
	}
	items := doc["items"].(map[string]any)
	for id, ref := range map[string]string{"rating_imdb": "ref1.webp", "rating_rt": "ref2.webp", "rating_rt_audience": "ref3.webp"} {
		if item := items[id].(map[string]any); item["image"] != ref || item["enabled"] != true {
			t.Errorf("%s: %v", id, item)
		}
	}
	if !strings.Contains(msg, "IMDb") {
		t.Errorf("message %q", msg)
	}

	// The size setting shrinks pack badges, never rating logos.
	got := rescalable([]OverlayImage{{Name: "BadgARR Silo Rating Icons: IMDb-Official"}, {Name: "BadgARR Kometa ratings: IMDb"}, {Name: "BadgARR FR Glass: 4K"}})
	if len(got) != 1 || got[0].Name != "BadgARR FR Glass: 4K" {
		t.Errorf("rescalable = %v", got)
	}
}
