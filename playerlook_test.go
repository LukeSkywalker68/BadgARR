package main

import (
	"encoding/json"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

func TestTitleAgeMark(t *testing.T) {
	for _, c := range []struct {
		name, board string
		title       badgekit.PlayerRequest
		want        string // the mark's label; "" for none
	}{
		{"a film's rating", "", badgekit.PlayerRequest{Rating: "PG-13"}, "PG-13"},
		{"a board's name before it", "", badgekit.PlayerRequest{Rating: "FSK 16"}, "16"},
		{"no board's name", "", badgekit.PlayerRequest{Rating: "Rated R"}, "R"},
		{"19 on a Filipino film", "", badgekit.PlayerRequest{Rating: "19", Countries: []string{"PH"}}, "R-18"},
		{"19 on a Korean one, by its language", "", badgekit.PlayerRequest{Rating: "19", Language: "ko"}, "19"},
		{"not rated", "", badgekit.PlayerRequest{Rating: "NR"}, "NR"},
		{"a rating no board has", "", badgekit.PlayerRequest{Rating: "Zebra"}, ""},
		{"none", "", badgekit.PlayerRequest{}, ""},
	} {
		got := ""
		if m := titleAgeMark(c.board, c.title); m != nil {
			got = m.Label
			if !strings.HasPrefix(m.Src, "data:image/") || m.Title == "" {
				t.Errorf("%s: the mark has no picture or title: %.40q %q", c.name, m.Src, m.Title)
			}
		}
		if got != c.want {
			t.Errorf("%s: mark %q, want %q", c.name, got, c.want)
		}
	}
}

// TestAgeIndexMatchesWebPlayer runs the web player script's own functions
// on the same marks and titles: the preview must show what the player shows.
func TestAgeIndexMatchesWebPlayer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from, to := strings.Index(webPlayerJS, "  function ageKey(t) {"), strings.Index(webPlayerJS, "  function chipIcon(kind) {")
	if from < 0 || to < from {
		t.Fatal("webplayer.js: ageKey to chipIcon not found")
	}
	type title struct {
		Rating    string   `json:"rating"`
		Lang      string   `json:"lang"`
		Countries []string `json:"countries"`
	}
	texts := []string{"", "NR", "Unrated", "19", "FSK 16", "FSK16", "BR-14", "Rated R", "UK 15", "us tv-ma", "Livre", "tous publics", "R 18+", "Rated 19", "MTRCB SPG"}
	for _, b := range ageBoards {
		for _, s := range b.Systems {
			for _, c := range s.Codes {
				texts = append(texts, c.Label, strings.ToUpper(c.Code), s.Name+" "+c.Label, b.ID+"-"+c.Label)
				texts = append(append(texts, c.Aliases...), c.HomeAliases...)
			}
		}
	}
	var titles []title
	for _, x := range texts {
		for _, p := range []title{{}, {Countries: []string{"PH"}}, {Lang: "ko"}, {Lang: "tr", Countries: []string{"DE", "UK"}}, {Lang: "pt"}, {Countries: []string{"JP", "FR"}, Lang: "en"}} {
			p.Rating = x
			titles = append(titles, p)
		}
	}
	for _, first := range []string{"us", "ph", "de"} {
		in, err := json.Marshal(map[string]any{"marks": ageMarks(first, "/age-marks/"), "titles": titles})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "-e", "var AGE;\n"+webPlayerJS[from:to]+`
			var input = JSON.parse(require("fs").readFileSync(0, "utf8"));
			AGE = ageIndex(input.marks);
			console.log(JSON.stringify(input.titles.map(function (t) {
				var m = ageMark(t.rating, { lang: t.lang, countries: t.countries || [] });
				return m ? m.board + " " + m.src.split("?")[0].replace("/age-marks/", "") : "";
			})));`)
		cmd.Stdin = strings.NewReader(string(in))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("node: %v", err)
		}
		var want []string
		if err := json.Unmarshal(out, &want); err != nil || len(want) != len(titles) {
			t.Fatalf("node answered %.200s (%v)", out, err)
		}
		x, found := newAgeIndex(first), 0
		for i, p := range titles {
			got := ""
			if m := x.mark(p.Rating, badgekit.PlayerRequest{Rating: p.Rating, Language: p.Lang, Countries: p.Countries}); m != nil {
				name, _, _ := strings.Cut(m.Src, "?")
				got = m.Board + " " + name
				found++
			}
			if got != want[i] {
				t.Errorf("%s first, %+v: %q, the web player shows %q", first, p, got, want[i])
			}
		}
		if found < len(titles)/2 {
			t.Errorf("%s first: only %d of %d titles have a mark", first, found, len(titles))
		}
	}
}

func TestSyncPlayer(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, made := h.do(c, "POST", "/api/servers", `{"name":"Silo"}`, true)
	link := strings.Replace(made["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	ask := func(link, title string) (int, badgekit.PlayerLook, RatingIcons) {
		t.Helper()
		resp, err := http.Post(link+"/player", "application/json", strings.NewReader(title))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var look badgekit.PlayerLook
		var icons RatingIcons
		if resp.StatusCode == http.StatusOK {
			if err := json.NewDecoder(resp.Body).Decode(&look); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(look.Icons, &icons); err != nil {
				t.Fatal(err)
			}
		}
		return resp.StatusCode, look, icons
	}
	save := func(ri RatingIcons) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"icons": ri})
		if status, out := h.do(c, "PUT", "/api/rating-icons", string(body), true); status != http.StatusOK {
			t.Fatalf("saving rating icons: %d %v", status, out)
		}
	}
	// Before Rating Icons are saved: the defaults, with the title's mark.
	status, look, icons := ask(link, `{"rating":"TV-MA"}`)
	if status != http.StatusOK || look.Saved || icons.Look != "row" || look.Age == nil || look.Age.Label != "TV-MA" {
		t.Fatalf("defaults: %d saved %v look %q age %+v", status, look.Saved, icons.Look, look.Age)
	}
	set := defaultRatingIcons()
	set.Look, set.AddonSites, set.Modes["trakt"] = "reception", []string{"https://silo.example.com"}, "hide"
	save(set)
	status, look, icons = ask(link, `{"rating":"Zebra"}`)
	if status != http.StatusOK || !look.Saved || icons.Look != "reception" || icons.Modes["trakt"] != "hide" || look.Age != nil {
		t.Fatalf("saved: %d saved %v %+v age %+v", status, look.Saved, icons, look.Age)
	}
	if len(icons.AddonSites) != 0 || len(icons.Drawn) != 0 {
		t.Errorf("more than the player's look was sent: %+v", icons)
	}
	// With the title page badges off, Silo's own age rating shows.
	set.TitleBadges = "off"
	save(set)
	if _, look, _ = ask(link, `{"rating":"PG-13"}`); look.Age != nil {
		t.Errorf("a mark with the title badges off: %+v", look.Age)
	}
	if status, _, _ = ask(link, `"no title"`); status != http.StatusBadRequest {
		t.Errorf("a bad request answered %d", status)
	}
	if status, _, _ = ask(link[:len(link)-3]+"zzz", `{}`); status != http.StatusNotFound {
		t.Errorf("an unknown link answered %d", status)
	}
}

// TestAdviceAge reads Silo's chip for the age a service suggests, and leaves
// every other chip alone: only that one has a hover text.
func TestAdviceAge(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs node")
	}
	from, to := strings.Index(webPlayerJS, "  function adviceAge("), strings.Index(webPlayerJS, "  function chipIcon(kind) {")
	if from < 0 || to < from {
		t.Fatal("webplayer.js: adviceAge not found")
	}
	cases := []struct{ Text, Hover, Want string }{
		{"Common Sense 11+", "Common Sense suggests age 11 and up.", "11+"},
		{"MDBList 8+", "MDBList suggests age 8 and up.", "8+"},
		{"13+", "Suggested for ages 13 and up.", "13+"},
		{"Common Sense 16+", "Common Sense empfiehlt ein Alter ab 16 Jahren.", "16+"},
		{"19+", "", ""}, // an age rating
		{"Common Sense 11+", "", ""},
		{"PG-13", "", ""},
		{"2024", "", ""},
		{"1h 55m", "", ""},
		{"1h 55m", "Runtime", ""},
		{"Suggested", "A chip Silo may add", ""},
	}
	in, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-e", webPlayerJS[from:to]+`
		console.log(JSON.stringify(JSON.parse(require("fs").readFileSync(0, "utf8")).map(function (c) { return adviceAge(c.Text, c.Hover); })));`)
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
		if got[i] != c.Want {
			t.Errorf("%q (hover %q): %q, want %q", c.Text, c.Hover, got[i], c.Want)
		}
	}
}
