package main

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"testing"
)

// Every board's marks are there, are SVG and run nothing.
func TestAgeBoards(t *testing.T) {
	if len(ageBoards) < 12 {
		t.Fatalf("%d age rating boards", len(ageBoards))
	}
	us, ok := ageBoards[defaultAgeBoard]
	if !ok || len(us.Systems) != 2 || us.Systems[0].ID != "mpa" || us.Systems[1].ID != "tv-pg" {
		t.Fatalf("the US board: %+v", us)
	}
	for id, b := range ageBoards {
		found := false
		for _, s := range b.Systems {
			if len(s.Codes) == 0 {
				t.Errorf("%s/%s has no ratings", id, s.ID)
			}
			for _, c := range s.Codes {
				found = found || c.Code == b.Sample
				svg, err := ageRatingFS.ReadFile(path.Join(ageRatingDir, s.ID, c.Code+".svg"))
				if err != nil {
					t.Errorf("%s: %v", id, err)
					continue
				}
				low := bytes.ToLower(svg)
				if !bytes.Contains(low, []byte("<svg")) {
					t.Errorf("%s/%s is not an SVG", s.ID, c.Code)
				}
				for _, bad := range []string{"<script", "javascript:", "onload=", "onerror=", "<foreignobject", `href="http`} {
					if bytes.Contains(low, []byte(bad)) {
						t.Errorf("%s/%s has %s", s.ID, c.Code, bad)
					}
				}
			}
		}
		if !found {
			t.Errorf("%s: the sample %q is not one of its ratings", id, b.Sample)
		}
	}
	if ageMarks("xx") != nil {
		t.Error("an unknown board has marks")
	}
}

func TestAgeRatingSettings(t *testing.T) {
	ri := RatingIcons{}
	if err := ri.check(); err != nil || ri.AgeRatings != "official" || ri.AgeBoard != "us" {
		t.Fatalf("defaults: %v %q %q", err, ri.AgeRatings, ri.AgeBoard)
	}
	if err := (&RatingIcons{AgeRatings: "drawn"}).check(); err == nil {
		t.Error("an unknown age rating look was accepted")
	}
	if err := (&RatingIcons{AgeBoard: "zz"}).check(); err == nil {
		t.Error("an unknown board was accepted")
	}
	opts := func(ri RatingIcons) map[string]any {
		js := webPlayerCall(ri, "S", "true")
		i := strings.LastIndex(js, ", {")
		var o map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSuffix(js[i+2:], ");\n")), &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	// Settings saved before the choice: the US marks.
	o := opts(RatingIcons{TitleBadges: "on"})
	am, _ := o["ageMarks"].(map[string]any)
	if am == nil || am["board"] != "us" {
		t.Fatalf("no US marks: %v", o["ageMarks"])
	}
	marks, _ := am["marks"].([]any)
	var pg13 map[string]any
	for _, m := range marks {
		if mm := m.(map[string]any); mm["label"] == "PG-13" {
			pg13 = mm
		}
	}
	if pg13 == nil || !strings.HasPrefix(pg13["src"].(string), "data:image/svg+xml;base64,") || !strings.Contains(pg13["title"].(string), "MPA") {
		t.Errorf("PG-13: %v", pg13)
	}
	br := opts(RatingIcons{AgeBoard: "br"})["ageMarks"].(map[string]any)
	if br["board"] != "br" || !strings.Contains(br["credit"].(string), "ClassInd") {
		t.Errorf("Brazil: %v %v", br["board"], br["credit"])
	}
	if _, ok := opts(RatingIcons{AgeRatings: "profile"})["ageMarks"]; ok {
		t.Error("marks sent for the profile's images")
	}
	if _, ok := opts(RatingIcons{TitleBadges: "off"})["ageMarks"]; ok {
		t.Error("marks sent with the title page badges off")
	}
}
