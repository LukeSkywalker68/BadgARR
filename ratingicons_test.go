package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRatingIconsCheck(t *testing.T) {
	drawn := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)

	ri := RatingIcons{}
	if err := ri.check(); err != nil {
		t.Fatal(err)
	}
	if ri.Scale != 1.5 || ri.Top250Style != "icon" || ri.Look != "row" || len(ri.Modes) != len(iconSources) || ri.Modes["tvdb"] != "logo" {
		t.Errorf("defaults not filled in: %+v", ri)
	}

	for name, bad := range map[string]RatingIcons{
		"scale":        {Scale: 5},
		"source":       {Modes: map[string]string{"netflix": "logo"}},
		"mode":         {Modes: map[string]string{"imdb": "sparkly"}},
		"size key":     {Scales: map[string]float64{"top250@alt": 1}},
		"size":         {Scales: map[string]float64{"imdb": 4}},
		"threshold":    {MustSeeAt: 120},
		"top250 look":  {Top250Style: "big"},
		"ratings look": {Look: "grid"},
		"position":     {Positions: map[string]string{"rating_imdb": "middle"}},
		"position id":  {Positions: map[string]string{"rating_nope": "left-edge"}},
		"undrawn logo": {Posters: true},
		"drawing":      {Posters: true, Modes: map[string]string{"imdb": "text", "tmdb": "text", "rt_audience": "text"}, Drawn: map[string]string{}},
		"not a png":    {Drawn: map[string]string{"IMDb-Official": "data:image/png;base64,bm90"}},
	} {
		if name == "drawing" {
			// rt_critic's official logo is a PNG: nothing to draw, so this one is fine.
			if err := bad.check(); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err := bad.check(); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// The posters keep only the drawings they use.
	ri = RatingIcons{
		Posters: true,
		Modes:   map[string]string{"imdb": "logo", "tmdb": "mdblist", "rt_critic": "logo", "rt_audience": "hide"},
		Scales:  map[string]float64{"imdb": 0.93, "letterboxd@alt": 1.2, "top250": 2},
		Drawn:   map[string]string{"IMDb-Official": drawn, "TMDB-Alt": drawn, "Popcorn-Official": drawn, "IMDb-Alt": drawn},
	}
	if err := ri.check(); err != nil {
		t.Fatal(err)
	}
	if len(ri.Drawn) != 2 || ri.Drawn["IMDb-Official"] == "" || ri.Drawn["TMDB-Alt"] == "" {
		t.Errorf("drawn = %v", keys(ri.Drawn))
	}
	if ri.Scales["imdb"] != 0.95 {
		t.Errorf("sizes are not rounded: %v", ri.Scales["imdb"])
	}

	got := ri.posterRatings()
	want := []RatingSetting{
		{ID: "rating_imdb", Enabled: true, Logo: "IMDb-Official", ImageData: drawn},
		{ID: "rating_tmdb", Enabled: true, Logo: "TMDB-Alt", ImageData: drawn},
		{ID: "rating_rt", Enabled: true, Logo: "RT-Official"},
		{ID: "rating_rt_audience", Enabled: false},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("posterRatings\n got %v\nwant %v", got, want)
	}
	if err := validateRatings(got, true); err != nil {
		t.Errorf("the posters' settings are not ones a profile accepts: %v", err)
	}
}

// BadgARR's web player script goes into both scripts, with the chosen look
// and Roger Ebert's icons.
func TestWebPlayerScripts(t *testing.T) {
	for _, look := range []string{"row", "reception"} {
		ri := RatingIcons{Look: look}
		if err := ri.check(); err != nil {
			t.Fatal(err)
		}
		if ri.Modes["rogerebert"] != "logo" {
			t.Errorf("Roger Ebert's default: %q", ri.Modes["rogerebert"])
		}
		saved := &savedIcons{Icons: ri}
		addon, err := ratingIconsScript(saved, "https://badgarr.example/rating-icons/bri_x.user.js", "https://badgarr.example/age-marks/")
		if err != nil {
			t.Fatal(err)
		}
		proxy, err := settingsScript(saved)
		if err != nil {
			t.Fatal(err)
		}
		for name, js := range map[string]string{"add-on": addon, "proxy": proxy} {
			for _, want := range []string{"function badgarrWebPlayer", `"look":"` + look + `"`, `"rogerebert_up":"data:image/svg+xml;base64,PHN2Zy`,
				`"rogerebert_down":"data:image/svg+xml;base64,PHN2Zy`, `"rogerebert_mdblist_up":"data:image/png;base64,iVBOR`, `"rogerebert_mdblist_down":"data:image/png;base64,iVBOR`} {
				if !strings.Contains(js, want) {
					t.Errorf("%s with look %q lacks %s", name, look, want)
				}
			}
		}
		if !strings.Contains(addon, "(SETTINGS, seen, {") || !strings.Contains(proxy, "(SETTINGS, true, {") {
			t.Errorf("the web player is not started with the settings")
		}
		if ri.TitleBadges != "on" || !strings.Contains(proxy, `"titleBadges":true`) || ri.BadgeSize != 1 || !strings.Contains(proxy, `"badgeSize":1`) {
			t.Errorf("title page badges are not on, as tall as Silo's chips, by default: %q %v", ri.TitleBadges, ri.BadgeSize)
		}
	}
	off := RatingIcons{TitleBadges: "off"}
	if err := off.check(); err != nil {
		t.Fatal(err)
	}
	if js := webPlayerCall(off, "SETTINGS", "true", proxyMarksPath, true); !strings.Contains(js, `"titleBadges":false`) || !strings.Contains(js, "/api/v2/settings/overlay-config") {
		t.Errorf("title page badges turned off: %s", js[len(js)-300:])
	}
	if err := (&RatingIcons{TitleBadges: "maybe"}).check(); err == nil {
		t.Error("an unknown title badges value was accepted")
	}
	big := RatingIcons{BadgeSize: 1.42}
	if err := big.check(); err != nil || big.BadgeSize != 1.4 || !strings.Contains(webPlayerCall(big, "S", "true", proxyMarksPath, true), `"badgeSize":1.4`) {
		t.Errorf("badge size 1.42: %v %v", err, big.BadgeSize)
	}
	if err := (&RatingIcons{BadgeSize: 2.5}).check(); err == nil {
		t.Error("a badge size of 2.5x was accepted")
	}
	if js := webPlayerCall(RatingIcons{}, "S", "true", proxyMarksPath, true); !strings.Contains(js, `"badgeSize":1`) || !strings.Contains(js, `"chipSize":1`) {
		t.Error("settings saved before the badge sizes do not get 1x")
	}
	// The year, rating and runtime size: the row's when never set apart.
	shared := RatingIcons{BadgeSize: 1.3}
	if err := shared.check(); err != nil || shared.ChipSize != 1.3 {
		t.Errorf("chip size from the row's: %v %v", err, shared.ChipSize)
	}
	apart := RatingIcons{BadgeSize: 1.3, ChipSize: 0.9}
	if err := apart.check(); err != nil || !strings.Contains(webPlayerCall(apart, "S", "true", proxyMarksPath, true), `"chipSize":0.9`) {
		t.Errorf("chip size apart: %v", err)
	}
	if js := webPlayerCall(RatingIcons{BadgeSize: 1.2}, "S", "true", proxyMarksPath, true); !strings.Contains(js, `"chipSize":1.2`) {
		t.Error("an unset chip size does not follow the row's")
	}
	if err := (&RatingIcons{ChipSize: 2.5}).check(); err == nil {
		t.Error("a chip size of 2.5x was accepted")
	}
	if err := (&RatingIcons{Modes: map[string]string{"rogerebert": "text"}}).check(); err != nil {
		t.Errorf("Roger Ebert as text: %v", err)
	}
	// Studio and Network on title pages only reach the web player.
	if js := webPlayerCall(RatingIcons{}, "S", "true", proxyMarksPath, true); !strings.Contains(js, `"pageOnly":[]`) {
		t.Error("no title-page-only badges is not an empty list")
	}
	po := RatingIcons{PageOnly: []string{"network", "studio", "network"}}
	if err := po.check(); err != nil || fmt.Sprint(po.PageOnly) != "[network studio]" || !strings.Contains(webPlayerCall(po, "S", "true", proxyMarksPath, true), `"pageOnly":["network","studio"]`) {
		t.Errorf("title pages only: %v %v", err, po.PageOnly)
	}
	if err := (&RatingIcons{PageOnly: []string{"hdr"}}).check(); err == nil {
		t.Error("HDR on title pages only was accepted")
	}
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestFromProfileRatings(t *testing.T) {
	ri := fromProfileRatings([]RatingSetting{
		{ID: "rating_imdb", Enabled: true, Logo: "IMDb", Position: "right-edge"}, // a Kometa logo
		{ID: "rating_tmdb", Enabled: true, Logo: "TMDB-Alt", ImageData: "data:x"},
		{ID: "rating_rt", Enabled: true, Logo: ""},
		{ID: "rating_rt_audience", Enabled: false},
	})
	if !ri.Posters || ri.Modes["imdb"] != "logo" || ri.Modes["tmdb"] != "mdblist" || ri.Modes["rt_critic"] != "text" || ri.Modes["rt_audience"] != "hide" {
		t.Errorf("modes = %v", ri.Modes)
	}
	if ri.Positions["rating_imdb"] != "right-edge" || ri.Drawn["TMDB-Alt"] != "data:x" || ri.Modes["metacritic"] != "logo" {
		t.Errorf("carried over: %+v", ri)
	}
}

// The page's API, the add-on and the sync link working together.
func TestRatingIconsFlow(t *testing.T) {
	h := newHarness(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")
	drawn := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)

	// A profile that sets the rating badges, used by a server.
	prof := `{"name":"Mine","data":{"manageRatings":true,"ratings":[{"id":"rating_imdb","enabled":true,"logo":"IMDb","position":"right-edge"},{"id":"rating_rt","enabled":false}]}}`
	st, p := h.do(owner, "POST", "/api/profiles", prof, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, p)
	}
	st, out := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Silo","profileId":%d}`, int64(p["id"].(float64))), true)
	if st != 200 {
		t.Fatalf("server: %d %v", st, out)
	}
	link := strings.Replace(out["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, before := syncGet(t, link, "")
	if r := before["apply"].(map[string]any)["ratings"].([]any); len(r) != 2 {
		t.Fatalf("the profile's own ratings: %v", r)
	}

	// Before the first save the page starts from that profile.
	st, got := h.do(owner, "GET", "/api/rating-icons", "", false)
	icons := got["icons"].(map[string]any)
	if st != 200 || got["saved"] != false || got["addon"] != nil || icons["posters"] != true || icons["positions"].(map[string]any)["rating_imdb"] != "right-edge" ||
		icons["modes"].(map[string]any)["rt_critic"] != "hide" || !strings.Contains(got["dir"].(string), "silo-rating-icons") {
		t.Fatalf("unsaved: %d %v", st, got)
	}

	// An undrawn SVG logo on the posters is refused.
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"posters":true}}`, true); st != 422 {
		t.Fatalf("undrawn logo saved: %d", st)
	}
	body := `{"icons":{"scale":2,"posters":true,"modes":{"tmdb":"text","rt_critic":"hide","rt_audience":"mdblist","trakt":"hide"},
	  "scales":{"letterboxd":0.8},"certifiedFresh":true,"top250":true,"top250Style":"badge",
	  "positions":{"rating_imdb":"bottom-left"},"drawn":{"IMDb-Official":"` + drawn + `","Popcorn-Alt":"` + drawn + `"}}}`
	st, got = h.do(owner, "PUT", "/api/rating-icons", body, true)
	if st != 200 || got["saved"] != true {
		t.Fatalf("save: %d %v", st, got)
	}
	addon, _ := got["addon"].(string)
	if !strings.Contains(addon, "/rating-icons/bri_") || !strings.HasSuffix(addon, ".user.js") {
		t.Fatalf("addon = %q", addon)
	}

	// The sync link now carries the page's poster badges, not the profile's.
	_, _, after := syncGet(t, link, "")
	ratings := after["apply"].(map[string]any)["ratings"].([]any)
	if len(ratings) != 4 || after["revision"] == before["revision"] {
		t.Fatalf("ratings = %v", ratings)
	}
	imdb, rt, aud := ratings[0].(map[string]any), ratings[2].(map[string]any), ratings[3].(map[string]any)
	if imdb["logo"] != "IMDb-Official" || imdb["imageData"] != drawn || imdb["position"] != "bottom-left" || rt["enabled"] != false || aud["logo"] != "Popcorn-Alt" {
		t.Fatalf("ratings = %v", ratings)
	}

	// The add-on carries the web player's settings, and nobody else's link works.
	addonURL := strings.Replace(addon, "http://localhost:7979", h.srv.URL, 1)
	script := fetchText(t, addonURL, 200)
	for _, want := range []string{"@updateURL    " + addon, `"silo-rating-icons:settings"`, `"scale":2`, `"rt_critic":"hide"`, `"letterboxd":0.8`, `"top250Style":"badge"`, `"certifiedFresh":true`} {
		if !strings.Contains(script, want) {
			t.Errorf("add-on lacks %q", want)
		}
	}
	if strings.Contains(script, `"drawn"`) || strings.Contains(script, base64.StdEncoding.EncodeToString(tinyPNG)) {
		t.Error("the add-on carries the posters' drawings")
	}
	for _, bad := range []string{"/rating-icons/bri_nope.user.js", "/rating-icons/x.js", "/rating-icons/" + strings.TrimSuffix(addon[strings.LastIndex(addon, "/")+1:], ".user.js")} {
		fetchText(t, h.srv.URL+bad, 404)
	}
	if st, got := h.do(other, "GET", "/api/rating-icons", "", false); st != 200 || got["saved"] != false {
		t.Fatalf("another user sees these icons: %d %v", st, got)
	}

	// A new link retires the old one.
	if st, _ := h.do(other, "POST", "/api/rating-icons/addon", "", true); st != 404 {
		t.Fatalf("new link before saving: %d", st)
	}
	st, got = h.do(owner, "POST", "/api/rating-icons/addon", "", true)
	if st != 200 || got["addon"] == addon {
		t.Fatalf("new link: %d %v", st, got)
	}
	fetchText(t, addonURL, 404)

	// Posters off leaves Silo's rating badges alone, whatever the profile says.
	off := `{"icons":{"posters":false}}`
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", off, true); st != 200 {
		t.Fatalf("posters off: %d", st)
	}
	_, _, last := syncGet(t, link, "")
	if _, ok := last["apply"].(map[string]any)["ratings"]; ok {
		t.Fatalf("ratings sent with posters off: %v", last["apply"])
	}
}

func fetchText(t *testing.T, url string, want int) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("GET %s: %d, want %d: %s", url, resp.StatusCode, want, body)
	}
	if want == 200 && !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("content type %q", resp.Header.Get("Content-Type"))
	}
	return string(body)
}

// The add-on runs only on the Silo addresses saved for it, else on every
// site, and loads the age rating marks from BadgARR's address.
func TestAddonSites(t *testing.T) {
	ri := RatingIcons{AddonSites: []string{" https://Silo.Example.com/ ", "http://192.168.1.5:8090", "https://silo.example.com", ""}}
	if err := ri.check(); err != nil || strings.Join(ri.AddonSites, " ") != "https://silo.example.com http://192.168.1.5:8090" {
		t.Fatalf("sites: %v %q", err, ri.AddonSites)
	}
	for _, bad := range []string{"silo.example.com", "ftp://silo.example.com", "https://silo.example.com/web", "https://user@silo.example.com", "https://silo.example.com/?a=1", "https://*.example.com", "javascript:alert(1)"} {
		if err := (&RatingIcons{AddonSites: []string{bad}}).check(); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := (&RatingIcons{AddonSites: []string{"https://a.x", "https://b.x", "https://c.x", "https://d.x", "https://e.x", "https://f.x"}}).check(); err == nil {
		t.Error("six addresses were accepted")
	}
	addon, err := ratingIconsScript(&savedIcons{Icons: ri}, "https://badgarr.example/rating-icons/bri_x.user.js", "https://badgarr.example/age-marks/")
	if err != nil {
		t.Fatal(err)
	}
	head := addon[:strings.Index(addon, "// ==/UserScript==")]
	for _, want := range []string{"// @match        https://silo.example.com/*\n", "// @match        http://192.168.1.5/*\n", "// @match        http://192.168.1.5:8090/*\n"} {
		if !strings.Contains(head, want) {
			t.Errorf("the add-on lacks %q:\n%s", want, head)
		}
	}
	if strings.Contains(head, "http://*/*") || !strings.Contains(addon, `"src":"https://badgarr.example/age-marks/mpa/pg-13.svg?v=`) || len(addon) > 300<<10 {
		t.Errorf("the add-on runs everywhere or carries the marks (%d KB)", len(addon)>>10)
	}
	// An IPv6 address: its host in brackets, with and without the port.
	v6 := RatingIcons{AddonSites: []string{"http://[FD00::5]:8090"}}
	if err := v6.check(); err != nil || strings.Join(v6.AddonSites, " ") != "http://[fd00::5]:8090" {
		t.Fatalf("IPv6: %v %q", err, v6.AddonSites)
	}
	if m := addonMatches(v6.AddonSites); m != "// @match        http://[fd00::5]/*\n// @match        http://[fd00::5]:8090/*\n" {
		t.Errorf("IPv6 matches:\n%s", m)
	}
	// An address that no longer reads as one is left out.
	if m := addonMatches([]string{"http://[bad", "https://silo.example.com"}); m != "// @match        https://silo.example.com/*\n" {
		t.Errorf("a bad stored address:\n%s", m)
	}
	everywhere, _ := ratingIconsScript(&savedIcons{Icons: RatingIcons{}}, "https://badgarr.example/rating-icons/bri_x.user.js", "https://badgarr.example/age-marks/")
	if !strings.Contains(everywhere, "// @match        http://*/*\n// @match        https://*/*\n") {
		t.Error("with no address the add-on does not run on every site")
	}
}
