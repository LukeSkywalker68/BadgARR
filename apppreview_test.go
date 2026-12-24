package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// preview asks for the made-up title's picture and answers its size and bytes.
func (h *appHarness) preview(body string) []byte {
	h.t.Helper()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/rating-icons/app-preview", strings.NewReader(body))
	req.Header.Set("X-Badgarr", "1")
	resp, err := h.owner.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		h.t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
	}
	return b
}

// has says whether a picture has a pixel of a colour.
func has(t *testing.T, pic []byte, want color.NRGBA) bool {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(pic))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if color.NRGBAModel.Convert(img.At(x, y)) == want {
				return true
			}
		}
	}
	return false
}

// The made-up title has the images of the user's own profile: the one their
// server follows, and only for the values it has one for.
func TestAppPreviewOwnImages(t *testing.T) {
	h := newAppHarness(t)
	pink, teal := color.NRGBA{255, 0, 200, 255}, color.NRGBA{0, 190, 180, 255}
	profile := func(name string, c color.Color, more string) int64 {
		uri := dataURI("image/png", flatPNG(240, 120, c))
		_, p := h.do(h.owner, "POST", "/api/profiles", fmt.Sprintf(`{"name":%q,"data":{%s"assignments":[
			{"target":"resolution|2160p","name":"4K","imageURL":%q},{"target":"studio|Aurora","name":"Aurora","imageURL":%q},
			{"target":"audio|Atmos","name":"Atmos","imageURL":%q,"blank":true}]}}`, name, more, uri, uri, uri), true)
		return int64(p["id"].(float64))
	}
	const ask = `{"icons":{"scale":1.5,"appBadges":["resolution","hdr","audio"]}}`
	chips := h.preview(ask) // no profile: the words on plain chips
	first := profile("Pink", pink, "")
	own := h.preview(ask)
	if bytes.Equal(chips, own) || !has(t, own, pink) {
		t.Error("the newest profile's image is not on it")
	}
	h.app.store.db.Exec(`UPDATE profiles SET updated_at = updated_at - 60`)
	profile("Teal", teal, `"look":{"standard":true,"plate":"none","border":"none"},`)
	if pic := h.preview(ask); !has(t, pic, teal) || has(t, pic, pink) {
		t.Error("the look's drawing of the newest profile is not on it")
	}
	h.do(h.owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, first), true)
	if pic := h.preview(ask); !has(t, pic, pink) || has(t, pic, teal) {
		t.Error("the server's profile comes first")
	}
	// A studio the profile has a logo for; without an image a value shows nothing.
	if pic := h.preview(`{"icons":{"scale":1.5,"appBadges":["studio"]}}`); !has(t, pic, pink) {
		t.Error("no studio logo")
	}
	if a, b := h.preview(`{"icons":{"scale":1.5,"appBadges":["year","hdr","audio"]}}`), h.preview(`{"icons":{"scale":1.5,"appBadges":["year"]}}`); !bytes.Equal(a, b) {
		t.Error("values without an image, or with the invisible one, show something")
	}
	h.app.store.db.Exec(`UPDATE profiles SET data = 'x'`)
	if pic := h.preview(ask); has(t, pic, pink) {
		t.Error("an unreadable profile")
	}
}

const syncAppTitle = `{"type":"movie","title":"Heat","logo_url":"/logo?sig=1","imdb_id":"tt0113277","year":1995,"content_rating":"R",
 "overlay_summary":{"resolution":"2160p","hdr":"DV"},"rating_sources":[{"source":"imdb","score":83,"votes":700000}]}`

// The plug-in's page: BadgARR says which of Silo's images it takes, then
// draws the title for each screen without asking Silo itself.
func TestSyncApp(t *testing.T) {
	h := newAppHarness(t)
	_, srv := h.do(h.owner, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	ask := func(body string) (int, badgekit.AppPictures) {
		t.Helper()
		resp, err := http.Post(link+"/app", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out badgekit.AppPictures
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	request := func(more string) string {
		doc, _ := json.Marshal(`{"items":{"resolution":{"enabled":true,"valueImages":{"2160p":"r4k.png"}},"hdr":{"enabled":true,"valueImages":{"DV":"dv.png"}}}}`)
		return fmt.Sprintf(`{"screens":["phone","tv"],"title":%q,"overlays":%s%s}`, strings.ReplaceAll(syncAppTitle, "\n", ""), doc, more)
	}
	if st, out := ask(request("")); st != 200 || out.On || out.Need != nil {
		t.Fatalf("nothing saved: %d %+v", st, out)
	}
	h.save(`{"icons":{"scale":1.5,"app":true,"appBadges":["year","resolution","hdr","imdb"]}}`)
	if st, out := ask(request("")); st != 200 || !out.On || !slices.Equal(out.Need, []string{"r4k.png", "dv.png"}) || out.Pictures != nil {
		t.Fatalf("which images: %d %+v", st, out)
	}
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	pics := fmt.Sprintf(`,"images":{"r4k.png":%q}`, dataURI("image/png", flatPNG(240, 120, blue)))
	draw := func(more string) map[string][]byte {
		t.Helper()
		st, out := ask(request(more))
		if st != 200 || !out.On || len(out.Pictures) != 2 {
			t.Fatalf("pictures: %d %+v", st, out)
		}
		got := map[string][]byte{}
		for s, uri := range out.Pictures {
			got[s], _ = dataBytes(uri)
		}
		return got
	}
	withLogo := draw(pics + fmt.Sprintf(`,"logo":%q`, dataURI("image/png", flatPNG(800, 200, red))))
	named := draw(pics)
	for _, s := range []string{"phone", "tv"} {
		if !has(t, withLogo[s], red) || !has(t, withLogo[s], blue) {
			t.Errorf("%s: the logo or the badge is missing", s)
		}
		if has(t, named[s], red) || !has(t, named[s], blue) {
			t.Errorf("%s: a name in type goes in a missing logo's place", s)
		}
	}
	if len(h.silo.asked("/api/v2/overlay-images/dv.png"))+len(h.silo.asked("/api/v2/artwork/logo")) != 0 {
		t.Error("BadgARR asked Silo for what the plug-in sends")
	}

	// What the apps leave as it is has no picture; a wrong request is refused.
	for what, body := range map[string]string{
		"an episode":      `{"screens":["phone"],"title":"{\"type\":\"episode\",\"year\":1995}","images":{}}`,
		"nothing to show": `{"screens":["phone"],"title":"{\"type\":\"movie\",\"title\":\"Heat\"}","images":{}}`,
		"no letters":      `{"screens":["phone"],"title":"{\"type\":\"movie\",\"title\":\"東京物語\",\"year\":1953}","images":{}}`,
	} {
		if st, out := ask(body); st != 200 || out.Pictures != nil {
			t.Errorf("%s: %d %+v", what, st, out)
		}
	}
	for what, body := range map[string]string{"no JSON": `x`, "a screen there is not": `{"screens":["watch"],"title":"{}"}`, "no title": `{"screens":["phone"]}`} {
		if st, _ := ask(body); st != 400 {
			t.Errorf("%s: %d", what, st)
		}
	}
	h.app.store.db.Exec(`DROP TABLE rating_icons`)
	if st, _ := ask(request("")); st != 500 {
		t.Errorf("without the database: %d", st)
	}
}
