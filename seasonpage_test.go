package main

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestShownItem runs the web player script's own functions on a series page
// the way Silo has it since December 2026: a season opens on the series'
// page, at the season's address, and Silo does not ask for the season.
func TestShownItem(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	script := `var BADGES = true, items = new Map(), seriesOf = new Map(), shown = null, loading = false, path = "/", got = [];
		function badgeValues() { return {}; } function versionList() { return []; } function schedule() {}
		Object.defineProperty(globalThis, "location", { value: { get pathname() { return path; } } });
		globalThis.document = { querySelector: function (q) { if (q !== "[inert] .detail-hero-facts") throw new Error(q); return loading ? {} : null; } };
		`
	for _, part := range [][2]string{
		{"  var ITEM_URL = ", "  var BADGES_KEY = "},
		{"  function read(", "  function hookFetch("},
		{"  function currentId(", "  // The title page's score row"},
	} {
		from, to := strings.Index(webPlayerJS, part[0]), strings.Index(webPlayerJS, part[1])
		if from < 0 || to < from {
			t.Fatalf("webplayer.js: %q not found", part[0])
		}
		script += webPlayerJS[from:to]
	}
	script += `
		function answer(url, body) { var what = read(url, "GET"); if (what) took(what, body); }
		function see(id, busy) {
			path = id ? "/item/" + id : "/"; loading = !!busy;
			var it = shownItem();
			got.push(it.data ? it.id + " " + it.data.title : "nothing");
		}
		see("got");
		answer("/api/v2/catalog/items/got?libraryId=2", { type: "series", content_id: "got", title: "Game of Thrones" });
		answer("https://silo.example.com/api/v2/catalog/series/got/seasons?libraryId=2", { items: [{ content_id: "s1" }, { content_id: "s2" }, null, {}] });
		answer("/api/v2/catalog/series/got/seasons/1/episodes", { items: [{ content_id: "e1" }] });
		see("got"); see("s2"); see("s1");
		see("e1", true); // Silo keeps the series up while the episode loads
		answer("/api/v2/catalog/items/e1", { type: "episode", title: "Winter Is Coming" });
		see("e1"); see("s1");
		see("film"); // another page, still loading: nothing of the one before
		answer("/api/v2/catalog/items/film", { type: "movie", title: "A film" });
		see("film");
		see(""); see("other", true); // from another part of Silo
		// The page loaded at a season's address: Silo asks for the season, then its series.
		answer("/api/v2/catalog/items/x1", { type: "season", series_id: "x", title: "Season 1" });
		see("x1");
		answer("/api/v2/catalog/items/x", { type: "series", title: "Another series" });
		see("x1");
		console.log(JSON.stringify(got));`
	out, err := exec.Command(node, "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%.800s", err, out)
	}
	var got []string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("node answered %.200s (%v)", out, err)
	}
	const series = "got Game of Thrones"
	want := []string{"nothing", series, series, series, series, "e1 Winter Is Coming", series,
		"nothing", "film A film", "nothing", "nothing", "x1 Season 1", "x Another series"}
	if !slices.Equal(got, want) {
		t.Errorf("shown:\n got %q\nwant %q", got, want)
	}
}
