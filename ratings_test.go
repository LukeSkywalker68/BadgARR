package main

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

// An SVG rating logo is saved with the PNG the browser drew of it, since
// Silo takes no SVG; the other logos carry no drawing.
func TestValidateRatingIcons(t *testing.T) {
	drawn := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	svg := func(enabled bool, data string) []RatingSetting {
		return []RatingSetting{{ID: "rating_imdb", Enabled: enabled, Logo: "IMDb-Official", ImageData: data}}
	}

	// Setting Silo's rating badges with an undrawn SVG logo is refused...
	if err := validateRatings(svg(true, ""), true); err == nil || !strings.Contains(err.Error(), "save the profile again") {
		t.Errorf("undrawn SVG logo: %v", err)
	}
	// ...but not while the badge is off, or the profile leaves Silo's
	// rating badges as they are.
	if err := validateRatings(svg(false, ""), true); err != nil {
		t.Errorf("badge off: %v", err)
	}
	if err := validateRatings(svg(true, ""), false); err != nil {
		t.Errorf("ratings not managed: %v", err)
	}
	// A drawing must be a real PNG of a size the plug-in can draw.
	for _, bad := range []string{"data:image/png;base64,bm90IGEgcG5n", "data:image/svg+xml;base64,PHN2Zy8+", "https://example.com/imdb.png"} {
		if err := validateRatings(svg(true, bad), true); err == nil || !strings.Contains(err.Error(), "must be a PNG") {
			t.Errorf("drawing %q: %v", bad, err)
		}
	}

	list := []RatingSetting{
		{ID: "rating_imdb", Enabled: true, Logo: "IMDb-Official", ImageData: drawn},
		{ID: "rating_tmdb", Enabled: true, Logo: "TMDb", ImageData: drawn},      // Kometa's PNG
		{ID: "rating_rt", Enabled: true, Logo: "RT-Official", ImageData: drawn}, // a PNG icon
		{ID: "rating_rt_audience", Enabled: true, Logo: "", ImageData: drawn},   // Silo's own mark
	}
	if err := validateRatings(list, true); err != nil {
		t.Fatal(err)
	}
	if list[0].ImageData != drawn {
		t.Error("the SVG logo lost its drawing")
	}
	for _, st := range list[1:] {
		if st.ImageData != "" {
			t.Errorf("%s kept a drawing its logo does not need", st.ID)
		}
	}
}

// The drawing travels with the profile to the plug-in.
func TestRatingIconDrawingSyncs(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	drawn := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	undrawn := `{"name":"Icons","data":{"manageRatings":true,"ratings":[{"id":"rating_tmdb","enabled":true,"logo":"TMDB-Official"}]}}`
	if st, _ := h.do(owner, "POST", "/api/profiles", undrawn, true); st != 422 {
		t.Fatalf("undrawn SVG logo accepted: %d", st)
	}
	body := `{"name":"Icons","data":{"manageRatings":true,"ratings":[{"id":"rating_tmdb","enabled":true,"logo":"TMDB-Official","imageData":"` + drawn + `"}]}}`
	st, prof := h.do(owner, "POST", "/api/profiles", body, true)
	if st != 200 {
		t.Fatalf("create profile: %d %v", st, prof)
	}
	st, out := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Silo","profileId":%d}`, int64(prof["id"].(float64))), true)
	if st != 200 {
		t.Fatalf("create server: %d %v", st, out)
	}
	link := strings.Replace(out["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	st, _, p := syncGet(t, link, "")
	if st != 200 {
		t.Fatalf("sync: %d", st)
	}
	ratings := p["apply"].(map[string]any)["ratings"].([]any)
	if len(ratings) != 1 || ratings[0].(map[string]any)["imageData"] != drawn {
		t.Fatalf("ratings = %v", ratings)
	}
}
