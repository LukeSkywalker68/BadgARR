package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// TestMetascoreColor runs the web player script's own metaClass at the edges
// of Metacritic's colours for movies and TV.
func TestMetascoreColor(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from, to := strings.Index(webPlayerJS, "  function metaClass("), strings.Index(webPlayerJS, "  function votesText(")
	if from < 0 || to < from {
		t.Fatal("webplayer.js: metaClass not found")
	}
	out, err := exec.Command(node, "-e", webPlayerJS[from:to]+`console.log([100, 61, 60.5, 60, 40, 39, 1].map(metaClass).join("|"))`).Output()
	const green, yellow, red = "bgr-meta", "bgr-meta bgr-meta-mixed", "bgr-meta bgr-meta-low"
	if want := strings.Join([]string{green, green, green, yellow, yellow, red, red}, "|"); err != nil || strings.TrimSpace(string(out)) != want {
		t.Errorf("colours: %v\n got %s\nwant %s", err, out, want)
	}
	on, off := defaultRatingIcons(), defaultRatingIcons()
	off.MetaColors = false
	if !strings.Contains(webPlayerCall(on, "S", "true", proxyMarksPath, true), `"metaColors":true`) || !strings.Contains(webPlayerCall(off, "S", "true", proxyMarksPath, true), `"metaColors":false`) {
		t.Error("the switch does not reach the web player")
	}
}

// TestReviewMinimums runs the web player script's own iconFor: Rotten
// Tomatoes' awards need the score and enough reviews.
func TestReviewMinimums(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from, to := strings.Index(webPlayerJS, "  function iconFor("), strings.Index(webPlayerJS, "  function icon(")
	if from < 0 || to < from {
		t.Fatal("webplayer.js: iconFor not found")
	}
	for _, c := range []struct{ args, want string }{
		{`on, "rt_critic", 75, 80, false`, "rt_certified"},
		{`on, "rt_critic", 74, 300, false`, "rt_fresh"},
		{`on, "rt_critic", 93, 79, false`, "rt_fresh"},
		{`on, "rt_critic", 93, 0, false`, "rt_fresh"},
		{`on, "rt_critic", 92, 20, true`, "rt_certified"},
		{`on, "rt_critic", 92, 19, true`, "rt_fresh"},
		{`on, "rt_critic", 59, 300, false`, "rt_rotten"},
		{`{}, "rt_critic", 93, 300, false`, "rt_fresh"},
		{`on, "rt_audience", 90, 500, false`, "rt_verified_hot"},
		{`on, "rt_audience", 95, 499, false`, "rt_audience_fresh"},
		{`on, "rt_audience", 95, 2500, true`, "rt_audience_fresh"},
		{`on, "rt_audience", 49, 2500, false`, "rt_audience_rotten"},
		{`{}, "rt_audience", 95, 2500, false`, "rt_audience_fresh"},
		{`on, "imdb", 95, 2500, false`, "imdb"},
	} {
		out, err := exec.Command(node, "-e", `var FRESH_AT = 60, on = {certifiedFresh: true, certifiedFreshAt: 75, verifiedHot: true, verifiedHotAt: 90};`+
			webPlayerJS[from:to]+`console.log(iconFor(`+c.args+`))`).Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != c.want {
			t.Errorf("iconFor(%s) = %q, want %q (%v)", c.args, got, c.want, err)
		}
	}
}

// TestMarkHeights runs the web player script's own markHeight: the awards,
// which have words in them, are taller than the plain icons, each times its
// source's own size.
func TestMarkHeights(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	js := `var FRESH_AT = 60, DEFAULT_SCALES = {tmdb: 0.9}, ICONS = {imdb: 1, tmdb: 1, rt_critic: 1, rt_audience: 1, metacritic: 1};
		var s = {certifiedFresh: true, certifiedFreshAt: 75, verifiedHot: true, verifiedHotAt: 90, mustSee: true, mustSeeAt: 81, scales: {"imdb@alt": 1.6, metacritic: 1.5}};
		var h = function (source, mode, score, votes, tv, plain) { return +markHeight(s, {source: source, mode: mode, score: score, votes: votes}, !!tv, !plain).toFixed(2); };
	`
	for _, name := range []string{"scaleOf", "iconFor", "mustSee", "markHeight"} {
		from := strings.Index(webPlayerJS, "  function "+name+"(")
		if from < 0 {
			t.Fatalf("webplayer.js: %s not found", name)
		}
		js += webPlayerJS[from : from+strings.Index(webPlayerJS[from:], "\n  }\n")+5]
	}
	for call, want := range map[string]string{
		`h("rt_critic", "logo", 94, 519)`:          "28",   // Certified Fresh
		`h("rt_critic", "mdblist", 94, 519)`:       "28",   // its other picture
		`h("rt_critic", "logo", 94, 12)`:           "14",   // too few reviews: a plain tomato
		`h("rt_critic", "logo", 94, 40, true)`:     "28",   // enough for a series
		`h("rt_audience", "logo", 96, 25000)`:      "28",   // Verified Hot
		`h("rt_audience", "logo", 85, 25000)`:      "14",   // plain popcorn
		`h("metacritic", "logo", 88, 63)`:          "36",   // Must-See, at the source's 1.5
		`h("metacritic", "logo", 60, 63)`:          "21",   // its plain icon
		`h("imdb", "mdblist", 83, 9)`:              "22.4", // a source's own size
		`h("tmdb", "logo", 80, 9)`:                 "12.6",
		`h("rt_critic", "text", 94, 519)`:          "14", // no picture
		`h("rt_critic", "logo", 94, 519, 0, true)`: "14", // no Silo Rating Icons
	} {
		out, err := exec.Command(node, "-e", js+"console.log("+call+")").Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", call, got, want, err)
		}
	}
}

// TestRowFit runs the web player script's own rowFit: a long row of ratings
// gets smaller gaps first, then smaller ratings, and wraps when neither is
// enough.
func TestRowFit(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from := strings.Index(webPlayerJS, "  function rowFit(")
	if from < 0 {
		t.Fatal("webplayer.js: rowFit not found")
	}
	js := webPlayerJS[from:from+strings.Index(webPlayerJS[from:], "\n  }\n")+5] + `
		var fit = function (n, room, width) { var f = rowFit(n, room, function (size) { return width * size; }); return f.gap + " " + f.size; };
	`
	for call, want := range map[string]string{
		`fit(8, 768, 583)`: "26 1",      // room to spare
		`fit(3, 768, 200)`: "26 1",      // never wider gaps
		`fit(8, 768, 606)`: "23.1 1",    // a little too long
		`fit(8, 768, 656)`: "16 1",      // the smallest gap
		`fit(9, 768, 665)`: "17.8 0.94", // then smaller ratings
		`fit(9, 768, 750)`: "16.3 0.85", // as small as they get
		`fit(9, 768, 760)`: "26 1",      // too long: it wraps, at its own size
		`fit(8, 342, 606)`: "26 1",      // a phone
		`fit(1, 100, 150)`: "26 1",
		`fit(0, 768, 0)`:   "26 1",
	} {
		out, err := exec.Command(node, "-e", js+"console.log("+call+")").Output()
		if got := strings.TrimSpace(string(out)); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", call, got, want, err)
		}
	}
}

// TestReviewLinks runs the web player script's own reviewLink: a score opens
// the title's page on its review site, or that site's search for the title.
func TestReviewLinks(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from, to := strings.Index(webPlayerJS, "  function reviewLink("), strings.Index(webPlayerJS, "  // linked is a link")
	if from < 0 || to < from {
		t.Fatal("webplayer.js: reviewLink not found")
	}
	type title struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		IMDb  string `json:"imdbId"`
		TMDB  string `json:"tmdbId"`
		TVDB  string `json:"tvdbId"`
	}
	film := title{"movie", "Heat", "tt0113277", "949", "329"}
	show := title{"series", "The Family", "tt0141842", "1398", "75299"}
	bare := title{Kind: "movie", Title: "AC/DC: Q&A #1?"}
	episode := title{"episode", "The Family", "tt0705282", "62085", "123"}
	odd := title{"movie", "", `tt1"><script>`, "1/../2", "x"}
	cases := []struct {
		Source string `json:"source"`
		Title  title  `json:"title"`
		want   string
	}{
		{"imdb", film, "https://www.imdb.com/title/tt0113277/"},
		{"tmdb", film, "https://www.themoviedb.org/movie/949"},
		{"tvdb", film, "https://www.thetvdb.com/dereferrer/movie/329"},
		{"trakt", film, "https://app.trakt.tv/movies/tt0113277?mode=movie"},
		{"trakt", title{Kind: "movie", TMDB: "949"}, "https://trakt.tv/search/tmdb/949?id_type=movie"},
		{"letterboxd", film, "https://letterboxd.com/imdb/tt0113277/"},
		{"letterboxd", title{Kind: "movie", TMDB: "949"}, "https://letterboxd.com/tmdb/949/"},
		{"rt_critic", film, "https://www.rottentomatoes.com/search?search=Heat"},
		{"rt_audience", film, "https://www.rottentomatoes.com/search?search=Heat"},
		{"metacritic", film, "https://www.metacritic.com/search/Heat/?page=1&category=2"},
		{"rogerebert", film, "https://www.rogerebert.com/search?q=Heat"},
		{"tmdb", show, "https://www.themoviedb.org/tv/1398"},
		{"tvdb", show, "https://www.thetvdb.com/dereferrer/series/75299"},
		{"trakt", show, "https://app.trakt.tv/shows/tt0141842?mode=show"},
		{"metacritic", show, "https://www.metacritic.com/search/The%20Family/?page=1&category=1"},
		// A series' TMDB number is another film's on Letterboxd.
		{"letterboxd", title{Kind: "series", Title: "The Family", TMDB: "1398"}, "https://letterboxd.com/search/The%20Family/"},
		// Without IDs, a search; the title cannot change the address.
		{"imdb", bare, "https://www.imdb.com/find/?s=tt&q=AC%20DC%3A%20Q%26A%20%231%3F"},
		{"metacritic", bare, "https://www.metacritic.com/search/AC%20DC%3A%20Q%26A%20%231%3F/?page=1&category=2"},
		// An episode's own IDs, where a site takes them.
		{"imdb", episode, "https://www.imdb.com/title/tt0705282/"},
		{"trakt", episode, "https://trakt.tv/search/imdb/tt0705282"},
		{"tmdb", episode, "https://www.themoviedb.org/search/tv?query=The%20Family"},
		// JustWatch and MDBList, beside their ranks.
		{"justwatch", film, "https://www.justwatch.com/us/search?q=Heat"},
		{"mdblist", film, "https://mdblist.com/movie/tt0113277"},
		{"mdblist", show, "https://mdblist.com/show/tt0141842"},
		{"mdblist", episode, ""},
		// Nothing to go by, or a source BadgARR does not know: no link.
		{"imdb", odd, ""}, {"tmdb", odd, ""}, {"tvdb", odd, ""}, {"trakt", odd, ""}, {"letterboxd", odd, ""}, {"metacritic", odd, ""},
		{"elsewhere", film, ""},
		{"rt_critic", title{Title: "\ufffd"}, "https://www.rottentomatoes.com/search?search=%EF%BF%BD"},
	}
	own := `{rt: "https://www.rottentomatoes.com/m/heat_1995", metacritic: "https://www.metacritic.com/movie/heat/", ebert: "https://www.rogerebert.com/reviews/heat-1995"}`
	in, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", webPlayerJS[from:to]+`
		// The title's own pages, where BadgARR found them.
		var film = { kind: "movie", title: "Heat", imdbId: "tt0113277", tmdbId: "", tvdbId: "" }, own = `+own+`;
		if (reviewLink("rt_critic", film, false, own) !== own.rt || reviewLink("rt_audience", film, false, own) !== own.rt ||
			reviewLink("metacritic", film, false, own) !== own.metacritic || reviewLink("rogerebert", film, false, own) !== own.ebert || !/search/.test(reviewLink("rt_critic", film, false, {}))) process.exit(3);
		console.log(JSON.stringify(JSON.parse(require("fs").readFileSync(0, "utf8")).map(function (c) {
			return reviewLink(c.source, c.title, /series|episode/.test(c.title.kind));
		})));`)
	cmd.Stdin = strings.NewReader(string(in))
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil || len(got) != len(cases) {
		t.Fatalf("node answered %.200s (%v)", out, err)
	}
	for i, c := range cases {
		if got[i] != c.want {
			t.Errorf("%s for %+v:\n got %q\nwant %q", c.Source, c.Title, got[i], c.want)
		}
	}
}
