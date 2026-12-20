package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http/httptest"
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
	if b := ageMarks("xx")["boards"].([]ageBoardInfo); len(b) != len(ageBoards) || b[0].ID != "us" {
		t.Errorf("an unknown first country: %v", b)
	}
}

func TestAgeRatingSettings(t *testing.T) {
	ri := RatingIcons{}
	if err := ri.check(); err != nil || ri.AgeBoard != "us" {
		t.Fatalf("defaults: %v %q", err, ri.AgeBoard)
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
	// Every board's marks, the US first for settings saved before the choice.
	boardIDs := func(am map[string]any) []string {
		var ids []string
		for _, b := range am["boards"].([]any) {
			ids = append(ids, b.(map[string]any)["id"].(string))
		}
		return ids
	}
	o := opts(RatingIcons{TitleBadges: "on"})
	am, _ := o["ageMarks"].(map[string]any)
	if am == nil {
		t.Fatalf("no marks: %v", o)
	}
	if ids := boardIDs(am); len(ids) != len(ageBoards) || ids[0] != "us" {
		t.Fatalf("boards: %v", ids)
	}
	marks, _ := am["marks"].([]any)
	var pg13, r13 map[string]any
	for _, m := range marks {
		mm := m.(map[string]any)
		switch {
		case mm["label"] == "PG-13" && mm["board"] == "us":
			pg13 = mm
		case mm["label"] == "R-13" && mm["board"] == "ph":
			r13 = mm
		}
	}
	if pg13 == nil || !strings.HasPrefix(pg13["src"].(string), "data:image/svg+xml;base64,") || !strings.Contains(pg13["title"].(string), "MPA") {
		t.Errorf("PG-13: %v", pg13)
	}
	if r13 == nil || !strings.Contains(r13["title"].(string), "MTRCB") {
		t.Errorf("R-13: %v", r13)
	}
	br := opts(RatingIcons{AgeBoard: "br"})["ageMarks"].(map[string]any)
	first := br["boards"].([]any)[0].(map[string]any)
	if first["id"] != "br" || !strings.Contains(first["credit"].(string), "ClassInd") || len(boardIDs(br)) != len(ageBoards) {
		t.Errorf("Brazil first: %v", first)
	}
	if _, ok := opts(RatingIcons{TitleBadges: "off"})["ageMarks"]; ok {
		t.Error("marks sent with the title page badges off")
	}
}

// The script with every mark is kept by the browser: checked again, 304
// while unchanged, and gzipped.
func TestServeScript(t *testing.T) {
	js := strings.Repeat("var a = 1;\n", 2000)
	get := func(h map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/x.js", nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		serveScript(w, r, js)
		return w
	}
	plain := get(nil)
	tag := plain.Header().Get("ETag")
	if plain.Code != 200 || plain.Body.String() != js || tag == "" || plain.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("plain: %d %q %v", plain.Code, tag, plain.Header())
	}
	zipped := get(map[string]string{"Accept-Encoding": "gzip, br"})
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil || zipped.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %v %v", err, zipped.Header())
	}
	if b, _ := io.ReadAll(zr); string(b) != js || zipped.Body.Len() > len(js)/5 {
		t.Fatalf("gzip body: %d bytes", zipped.Body.Len())
	}
	if again := get(map[string]string{"If-None-Match": tag}); again.Code != 304 || again.Body.Len() != 0 {
		t.Fatalf("unchanged: %d", again.Code)
	}
	if other := get(map[string]string{"If-None-Match": `"old"`}); other.Code != 200 {
		t.Fatalf("changed: %d", other.Code)
	}
}
