package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// The switch sends the script with its days, to the proxy and the add-on
// alike; off, neither has any of it.
func TestChristmasScript(t *testing.T) {
	ri := defaultRatingIcons()
	if err := ri.check(); err != nil || ri.Christmas {
		t.Fatalf("off to start with: %v %v", ri.Christmas, err)
	}
	saved := &savedIcons{Icons: ri}
	scripts := func() map[string]string {
		t.Helper()
		proxy, err := settingsScript(saved)
		if err != nil {
			t.Fatal(err)
		}
		addon, err := ratingIconsScript(saved, "https://badgarr.example/rating-icons/bri_x.user.js", "https://badgarr.example/age-marks/")
		if err != nil {
			t.Fatal(err)
		}
		return map[string]string{"proxy": proxy, "add-on": addon}
	}
	for name, js := range scripts() {
		if strings.Contains(js, "badgarrChristmas") {
			t.Errorf("%s: the script is there though it is off", name)
		}
	}
	saved.Icons.Christmas, saved.Icons.ChristmasFrom, saved.Icons.ChristmasTo = true, "", "12-26"
	if err := saved.Icons.check(); err != nil {
		t.Fatal(err)
	}
	node, noNode := exec.LookPath("node")
	for name, js := range scripts() {
		known := map[string]string{"proxy": "true", "add-on": "seen"}[name]
		if !strings.Contains(js, `)(`+known+`, {"from":"12-01","to":"12-26"}, `) {
			t.Errorf("%s: called without its days", name)
		}
		if noNode == nil {
			cmd := exec.Command(node, "--check", "-")
			cmd.Stdin = strings.NewReader(js)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%s does not parse: %.300s", name, out)
			}
		}
	}
}

// The large poster is a rule in the web player script, only when chosen.
func TestBigPoster(t *testing.T) {
	ri := defaultRatingIcons()
	if call := webPlayerCall(ri, "null", "true", "", true); ri.BigPoster || strings.Contains(call, `"bigPoster"`) {
		t.Error("large to start with")
	}
	ri.BigPoster = true
	if call := webPlayerCall(ri, "null", "true", "", true); !strings.Contains(call, `"bigPoster":true`) {
		t.Error("chosen, but the script is not told")
	}
}

func TestChristmasDays(t *testing.T) {
	for in, want := range map[string]string{"": "12-01", "02-29": "02-29", "12-24": "12-24", "02-30": "bad", "13-01": "bad", "1-6": "bad", "12-01\"": "bad", "24 Dec": "bad"} {
		ri := defaultRatingIcons()
		ri.ChristmasFrom = in
		if err := ri.check(); (err != nil) != (want == "bad") || err == nil && ri.ChristmasFrom != want {
			t.Errorf("from %q: %q %v, want %s", in, ri.ChristmasFrom, err, want)
		}
		ri = defaultRatingIcons()
		ri.ChristmasTo = in
		if err := ri.check(); (err != nil) != (want == "bad") {
			t.Errorf("until %q: %v", in, err)
		}
	}
}

// Both days count, and a season may go over New Year, whose days have their own look.
func TestChristmasSeason(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node.js")
	}
	from, to := strings.Index(christmasJS, "function inSeason("), strings.Index(christmasJS, "function isSilo(")
	if from < 0 || to < from {
		t.Fatal("christmas.js: inSeason not found")
	}
	cases := []struct {
		From, To, Day string
		Want          bool
	}{
		{"12-01", "01-06", "2026-11-30", false}, {"12-01", "01-06", "2026-12-01", true}, {"12-01", "01-06", "2026-12-31", true},
		{"12-01", "01-06", "2027-01-01", true}, {"12-01", "01-06", "2027-01-06", true}, {"12-01", "01-06", "2027-01-07", false},
		{"12-20", "12-26", "2026-12-26", true}, {"12-20", "12-26", "2026-12-27", false}, {"12-20", "12-26", "2026-12-19", false},
		{"12-25", "12-25", "2026-12-25", true}, {"12-25", "12-25", "2026-12-24", false},
	}
	for day, want := range map[string]bool{"2026-12-30": false, "2026-12-31": true, "2027-01-01": true, "2027-01-31": true, "2027-02-01": false} {
		out, err := exec.Command(node, "-e", christmasJS[from:to]+`console.log(isNewYear(new Date("`+day+`T23:30:00")))`).Output()
		if got := strings.TrimSpace(string(out)); err != nil || (got == "true") != want {
			t.Errorf("New Year on %s: %s %v", day, got, err)
		}
	}
	in, _ := json.Marshal(cases)
	cmd := exec.Command(node, "-e", christmasJS[from:to]+`
		var cases = JSON.parse(require("fs").readFileSync(0, "utf8"));
		console.log(JSON.stringify(cases.map(function (c) { return inSeason(c.From, c.To, new Date(c.Day + "T23:30:00")); })));`)
	cmd.Stdin = strings.NewReader(string(in))
	out, err := cmd.Output()
	var got []bool
	if err != nil || json.Unmarshal(out, &got) != nil || len(got) != len(cases) {
		t.Fatalf("node answered %.200s (%v)", out, err)
	}
	for i, c := range cases {
		if got[i] != c.Want {
			t.Errorf("%s from %s until %s: %v", c.Day, c.From, c.To, got[i])
		}
	}
}
