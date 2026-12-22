package main

import (
	"encoding/json"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// shown writes rows down: "year=2025 age=mark:mpa/pg-13.svg | imdb=8.5".
func shown(rows []appRow) string {
	var out []string
	for _, r := range rows {
		var line []string
		for _, b := range r.Badges {
			what := strings.TrimPrefix(b.Pic, badgekit.RatingIconsDir)
			if b.Text != "" {
				what = b.Text
			}
			line = append(line, b.ID+"="+what)
		}
		out = append(out, strings.Join(line, " "))
	}
	return strings.Join(out, " | ")
}

const appFilm = `{
	"type": "movie", "title": "A Film", "logo_url": "/logo", "imdb_id": "tt0000007", "tmdb_id": 7, "year": 2026, "episode_count": 0,
	"content_rating": "PG-13", "countries": ["US"], "original_language": "en", "studios": ["Marvel Studios", "Other"], "networks": [],
	"overlay_summary": {"resolution": "2160p", "hdr": "DV HDR10+", "audio": "Atmos", "audio_channels": "7.1", "video_codec": "H.265", "container": "MKV", "release_type": "BluRay", "edition": ""},
	"ratings": [{"source": "imdb", "name": "IMDb", "score": 78}, {"source": "tmdb", "score": 84}],
	"rating_sources": [{"source": "imdb", "score": 78, "votes": 1000}, {"source": "rt_critic", "score": 90, "votes": 300}, {"source": "rt_audience", "score": 97, "votes": 9000},
		{"source": "metacritic", "score": 66}, {"source": "letterboxd", "score": 80}, {"source": "trakt", "score": 85}, {"source": "rogerebert", "score": 62.5}, {"source": "tvdb", "score": 70}]
}`

const appSeries = `{
	"type": "series", "logo_url": "/logo", "imdb_id": "tt0000008", "tmdb_id": "8", "year": 2024, "first_air_date": "2024-12-05", "last_air_date": "2026-02-01",
	"episode_count": 12, "content_rating": "TV-MA", "studios": ["Sister"], "networks": ["Netflix"], "overlay_summary": null,
	"rating_sources": [{"source": "imdb", "score": 72}, {"source": "metacritic", "score": 90}, {"source": "trakt", "score": 0}]
}`

func film(t *testing.T, body string) *siloTitle {
	t.Helper()
	out, err := parseSiloTitle([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// images is a poster badge document: badge -> value -> ref.
func images(on bool, entries map[string]map[string]any) *overlayDoc {
	out := &overlayDoc{items: map[string]overlayEntry{}}
	for badge, values := range entries {
		out.items[badge] = overlayEntry{Enabled: on, ValueImages: values}
	}
	return out
}

func TestAppRows(t *testing.T) {
	doc := images(false, map[string]map[string]any{
		"resolution": {"2160P": "r4k"}, "hdr": {"DV HDR10+": "dv"}, "audio": {"Atmos": "atmos"}, "studio": {"Marvel Studios": "marvel"},
		"network": {"Netflix": "netflix"}, "resolution_hdr": {"2160p DV HDR10+": "both"}, "video_codec": {"H.265": "hevc"},
	})
	charts := map[string]rankChart{
		"popular": {"movie": {"tt0000007": {13, -4}}, "show": {"8": {35, 0}}}, "streaming": {"movie": {"7": {28, 0}}, "show": {"tt0000008": {36, 0}}},
		"voted": {"movie": {"tt0000007": {6, 0}}},
	}
	ri := defaultRatingIcons()
	for _, c := range []struct {
		name, body string
		ri         func(*RatingIcons)
		doc        *overlayDoc
		want       string
	}{
		// The layouts agreed on: a film's with the quality badges, a series' without.
		{"a film", appFilm, nil, doc, "year=2026 age=mark:mpa/pg-13.svg resolution=silo:r4k hdr=silo:dv studio=silo:marvel | imdb=7.8 tmdb=84 rt_critic=90% rt_audience=97% metacritic=66 | " +
			"letterboxd=4.0 trakt=85% rogerebert=2.5 popular=#13 streaming=#28"},
		{"a series", appSeries, nil, doc, "year=2024–2026 age=mark:tv-pg/tv-ma.svg episodes=12 EPISODES studio=silo:netflix | imdb=7.2 metacritic=90 | popular=#35 streaming=#36"},
		{"no poster badges", appFilm, nil, nil, "year=2026 age=mark:mpa/pg-13.svg | imdb=7.8 tmdb=84 rt_critic=90% rt_audience=97% metacritic=66 | letterboxd=4.0 trakt=85% rogerebert=2.5 popular=#13 streaming=#28"},
		{"all of them", appFilm, func(ri *RatingIcons) { ri.AppBadges = allAppBadges() }, doc,
			"year=2026 age=mark:mpa/pg-13.svg resolution=silo:r4k hdr=silo:dv audio=silo:atmos video_codec=silo:hevc studio=silo:marvel | imdb=7.8 tmdb=84 rt_critic=90% rt_audience=97% metacritic=66 | " +
				"letterboxd=4.0 trakt=85% rogerebert=2.5 tvdb=7.0 popular=#13 streaming=#28 voted=#6"},
		{"a few", appFilm, func(ri *RatingIcons) { ri.AppBadges = []string{"trakt", "studio"} }, doc, "studio=silo:marvel | trakt=85%"},
		{"hidden on the web player", appFilm, func(ri *RatingIcons) {
			ri.AppBadges = []string{"imdb", "tmdb", "popular", "streaming"}
			ri.Modes["imdb"] = "hide"
		}, doc, "tmdb=84 | streaming=#28"},
		{"a combined badge that is on", appFilm, func(ri *RatingIcons) { ri.AppBadges = []string{"resolution", "hdr", "audio"} },
			images(true, map[string]map[string]any{"resolution_hdr": {"2160p DV HDR10+": "both"}, "resolution": {"2160p": "r4k"}, "hdr": {"DV HDR10+": "dv"}, "audio": {"Atmos": "atmos"}}), "resolution=silo:both audio=silo:atmos"},
		{"one image twice", appFilm, func(ri *RatingIcons) { ri.AppBadges = []string{"resolution", "hdr"} },
			images(true, map[string]map[string]any{"resolution": {"2160p": "same"}, "hdr": {"DV HDR10+": "same"}}), "resolution=silo:same"},
		{"a series without its network's logo", appSeries, func(ri *RatingIcons) { ri.AppBadges = []string{"studio"} },
			images(true, map[string]map[string]any{"studio": {"Sister": "sister"}, "network": {"Netflix": 5}}), "studio=silo:sister"},
		{"not in the library", appFilm, func(ri *RatingIcons) { ri.AppBadges = []string{"hdr", "resolution"} },
			&overlayDoc{items: doc.items, known: map[string]bool{"dv": true}}, "hdr=silo:dv"},
		{"nothing known", `{"type":"movie","logo_url":"/logo","year":"?","ratings":null}`, nil, doc, ""},
	} {
		ri := ri
		ri.Modes = map[string]string{}
		ri.Scales = map[string]float64{}
		if c.ri != nil {
			c.ri(&ri)
		}
		if got := shown(appRows(ri, film(t, c.body), c.doc, charts)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	if _, err := parseSiloTitle([]byte("no")); err == nil {
		t.Error("no title, no error")
	}
}

func TestAppYearsAndEpisodes(t *testing.T) {
	for body, want := range map[string]string{
		`{"type":"movie","year":1999,"last_air_date":"2005-01-01"}`:                                   "year=1999",
		`{"type":"series","first_air_date":"2024-01-01","last_air_date":"2024-12-01"}`:                "year=2024",
		`{"type":"series","year":2020,"last_air_date":"2023-12-01","episode_count":1}`:                "year=2020–2023 episodes=1 EPISODE",
		`{"type":"series","first_air_date":"soon","last_air_date":"2023-12-01","episode_count":1234}`: "episodes=1234 EPISODES",
	} {
		if got := shown(appRows(defaultRatingIcons(), film(t, body), nil, nil)); got != want {
			t.Errorf("%s: %s, want %s", body, got, want)
		}
	}
}

func TestAppAgeRating(t *testing.T) {
	doc := images(true, map[string]map[string]any{"content_rating": {"XYZ": "own"}})
	rating := func(body string, doc *overlayDoc) appBadge {
		ri := defaultRatingIcons()
		ri.AppBadges = []string{"age"}
		rows := appRows(ri, film(t, body), doc, nil)
		if len(rows) == 0 {
			return appBadge{}
		}
		return rows[0].Badges[0]
	}
	if b := rating(`{"type":"movie","content_rating":"PG-13"}`, nil); b.Ratio <= 0 {
		t.Errorf("the MPA's mark has its ®: %+v", b)
	}
	// 16 is Germany's on a German title, whatever country is first.
	if b := rating(`{"type":"movie","content_rating":"16","countries":["DE"]}`, nil); b.Pic != "mark:fsk/16.svg" {
		t.Errorf("16 in Germany: %+v", b)
	}
	if b := rating(`{"type":"movie","content_rating":"xyz"}`, doc); b.Pic != "silo:own" {
		t.Errorf("a rating without a mark: %+v", b)
	}
	doc.items["content_rating"] = overlayEntry{ValueImages: doc.items["content_rating"].ValueImages}
	if b := rating(`{"type":"movie","content_rating":"xyz"}`, doc); b.Pic != "" {
		t.Errorf("a rating whose badge is off: %+v", b)
	}
	if x := ageIndexFor("nowhere"); x.mark("PG-13", badgekit.PlayerRequest{}) == nil {
		t.Error("an unknown country has no marks")
	}
}

func TestAppScoreIcons(t *testing.T) {
	ri := defaultRatingIcons()
	ri.CertifiedFresh, ri.VerifiedHot, ri.MustSee = true, true, true
	for _, c := range []struct {
		mode   string
		s      siloScore
		tv     bool
		want   string
		spare  string
		scored string
	}{
		{"logo", siloScore{"rt_critic", 90, 80}, false, "rt_certified.svg", "", "90%"},
		{"logo", siloScore{"rt_critic", 90, 79}, false, "rt_fresh.png", "", "90%"},
		{"mdblist", siloScore{"rt_critic", 90, 20}, true, "mdblist/certified-fresh.svg", "", "90%"},
		{"mdblist", siloScore{"rt_critic", 60, 0}, true, "mdblist/rotten-tomatoes.svg", "", "60%"},
		{"logo", siloScore{"rt_critic", 59, 0}, true, "rt_rotten.png", "", "59%"},
		{"logo", siloScore{"rt_audience", 95, 500}, false, "rt_verified_hot.svg", "", "95%"},
		{"logo", siloScore{"rt_audience", 95, 500}, true, "rt_audience_fresh.svg", "", "95%"},
		{"mdblist", siloScore{"rt_audience", 40, 500}, true, "rt_audience_rotten.svg", "", "40%"},
		{"logo", siloScore{"metacritic", 81, 0}, false, mustSeeDir + "must-see.svg", "metacritic_must_see.png", "81"},
		{"logo", siloScore{"metacritic", 81, 0}, true, mustSeeDir + "must-watch.svg", "metacritic_must_watch.png", "81"},
		{"mdblist", siloScore{"metacritic", 80, 0}, true, "mdblist/metacritic.svg", "", "80"},
		{"logo", siloScore{"letterboxd", 82, 0}, false, "letterboxd.png", "", "4.1"},
		{"mdblist", siloScore{"letterboxd", 82, 0}, false, "mdblist/letterboxd.svg", "", "4.1"},
		{"logo", siloScore{"rogerebert", 75, 0}, false, "own:rogerebert-up", "", "3.0"},
		{"mdblist", siloScore{"rogerebert", 50, 0}, false, "own:rogerebert-mdblist-down", "", "2.0"},
		{"logo", siloScore{"tmdb", 81.6, 0}, false, "tmdb.svg", "", "82"},
		{"logo", siloScore{"tvdb", 84, 0}, false, "tvdb.svg", "", "8.4"},
	} {
		ri.Modes[c.s.Source] = c.mode
		pic, spare := scoreIcon(ri, c.s, c.tv)
		short := func(s string) string { return strings.TrimPrefix(s, badgekit.RatingIconsDir) }
		if short(pic) != c.want || short(spare) != c.spare || scoreShown(c.s.Source, c.s.Score) != c.scored {
			t.Errorf("%s %+v: %s, %s, %s", c.mode, c.s, short(pic), short(spare), scoreShown(c.s.Source, c.s.Score))
		}
		if own, ok := strings.CutPrefix(pic, "own:"); ok && ownPictures[own] == nil {
			t.Errorf("there is no %s", own)
		}
	}
	for score, want := range map[float64]color.NRGBA{61: {0, 0xce, 0x7a, 255}, 40: {0xff, 0xbd, 0x3f, 255}, 39: {0xff, 0x68, 0x74, 255}} {
		if got := metaColor(score); got != want {
			t.Errorf("a Metascore of %v is %v", score, got)
		}
	}
	ri.Modes["imdb"], ri.Scales = "mdblist", map[string]float64{"imdb": 0.3, "imdb@alt": 2, "tmdb": 0.3}
	if a, b, c := ri.appIconSize("imdb"), ri.appIconSize("tmdb"), ri.appIconSize("letterboxd"); a != 1 || b != 0.6 || c != 1 {
		t.Errorf("icon sizes: %v, %v, %v", a, b, c)
	}
	ri.Modes["imdb"], ri.AppBadges = "mdblist", []string{"popular"}
	charts := map[string]rankChart{"popular": {"movie": {"tt1": {1, 0}}}}
	if b := appRankBadges(ri, &siloTitle{Type: "movie", IMDb: "tt1"}, charts); len(b) != 1 || !strings.HasSuffix(b[0].Pic, "mdblist/imdb.svg") {
		t.Errorf("the alternative icon on the chart: %+v", b)
	}
	ri.Modes["imdb"] = "text"
	if b := appRankBadges(ri, &siloTitle{Type: "movie", IMDb: "tt1"}, charts); len(b) != 1 || b[0].Pic != "" || b[0].Name != "IMDb" {
		t.Errorf("text on the chart: %+v", b)
	}
}

func TestCheckAppBadges(t *testing.T) {
	if got, err := checkAppBadges(nil); err != nil || !slices.Equal(got, defaultAppBadges()) || slices.Contains(got, "audio") || !slices.Contains(got, "rogerebert") {
		t.Errorf("without a choice: %v, %v", got, err)
	}
	if got, err := checkAppBadges([]string{"trakt", "year", "trakt"}); err != nil || !slices.Equal(got, []string{"year", "trakt"}) {
		t.Errorf("in order, each once: %v, %v", got, err)
	}
	if _, err := checkAppBadges([]string{"runtime"}); err == nil {
		t.Error("an unknown badge is taken")
	}
	ri := defaultRatingIcons()
	ri.App, ri.AppBadges = true, []string{}
	if err := ri.check(); err == nil {
		t.Error("the apps are on without a badge")
	}
	if ri.App = false; ri.check() != nil {
		t.Error("off, no badge is needed")
	}
	// Saved before the apps had badges: off, with the ones to start with.
	old := defaultRatingIcons()
	if err := json.Unmarshal([]byte(`{"scale":2}`), &old); err != nil || old.App || !slices.Equal(old.AppBadges, defaultAppBadges()) {
		t.Errorf("older settings: %v %v, %v", old.App, old.AppBadges, err)
	}
}

func TestParseOverlayDoc(t *testing.T) {
	const doc = `{"items":{"hdr":{"enabled":true,"valueImages":{"DV":"dv.webp","HLG":7,"SDR":"../x"}},"audio":{"enabled":true},"bad":5}}`
	asText, _ := json.Marshal(doc)
	for _, raw := range []string{doc, string(asText)} {
		d := parseOverlayDoc(json.RawMessage(raw))
		if d == nil || !d.on("hdr") || d.on("audio") || d.image("hdr", "dv") != "dv.webp" || d.image("hdr", "HLG") != "" || d.image("hdr", "SDR") != "" || d.image("audio", "x") != "" || d.image("hdr", "") != "" {
			t.Errorf("%s: %+v", raw, d)
		}
	}
	for _, raw := range []string{``, `null`, `5`, `"x"`, `{}`} {
		if d := parseOverlayDoc(json.RawMessage(raw)); d != nil {
			t.Errorf("%q: %+v", raw, d)
		}
	}
	var none *overlayDoc
	if none.on("hdr") || none.image("hdr", "DV") != "" {
		t.Error("no document has badges")
	}
}
