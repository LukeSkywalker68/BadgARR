package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every board's marks are there, are SVG that runs and loads nothing, or PNG.
func TestAgeBoards(t *testing.T) {
	if len(ageBoards) < 12 {
		t.Fatalf("%d age rating boards", len(ageBoards))
	}
	us, ok := ageBoards[defaultAgeBoard]
	if !ok || len(us.Systems) != 3 || us.Systems[0].ID != "mpa" || us.Systems[1].ID != "tv-pg" || us.Systems[2].ID != "nr" {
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
					png, perr := ageRatingFS.ReadFile(path.Join(ageRatingDir, s.ID, c.Code+".png"))
					if perr != nil || !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
						t.Errorf("%s/%s: no SVG or PNG mark: %v", s.ID, c.Code, err)
					}
					continue
				}
				low := bytes.ToLower(svg)
				if !bytes.Contains(low, []byte("<svg")) {
					t.Errorf("%s/%s is not an SVG", s.ID, c.Code)
				}
				for _, bad := range []string{"<script", "javascript:", "onload=", "onerror=", "<foreignobject", `href="http`, "@import"} {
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
	if b := ageMarks("xx", proxyMarksPath)["boards"].([]ageBoardInfo); len(b) != len(ageBoards) || b[0].ID != "us" {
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
		js := webPlayerCall(ri, "S", "true", proxyMarksPath, true)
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
	var pg13, r13, r18, kr19 map[string]any
	var home []string
	for _, m := range marks {
		mm := m.(map[string]any)
		switch {
		case mm["label"] == "PG-13" && mm["board"] == "us":
			pg13 = mm
		case mm["label"] == "R-13" && mm["board"] == "ph":
			r13 = mm
		case mm["label"] == "R-18" && mm["board"] == "ph":
			r18 = mm
		case mm["label"] == "19" && mm["board"] == "kr":
			kr19 = mm
		}
		if h, ok := mm["home"].([]any); ok {
			for _, n := range h {
				home = append(home, mm["board"].(string)+" "+mm["label"].(string)+" "+n.(string))
			}
		}
	}
	// "19" means R-18 on Filipino titles only, so it is no name for it
	// everywhere, and nothing else has home-only names.
	// 19 is a name for KMRB 19 on Korean titles and for R-18 on Filipino
	// ones; elsewhere it is read as 18 (nearest).
	slices.Sort(home)
	if r18 == nil || strings.Join(home, ", ") != "kr 19 19, kr 19 19+, ph R-18 19, ph R-18 19+" {
		t.Errorf("home-only names: %v", home)
	}
	if r18 != nil && slices.Contains(r18["aliases"].([]any), any("19")) {
		t.Errorf("19 is a name for R-18 everywhere: %v", r18["aliases"])
	}
	// The script names the marks' files, which the browser loads when a
	// title shows them; it carries none of them.
	if pg13 == nil || !regexp.MustCompile(`^/__badgarr/age-marks/mpa/pg-13\.svg\?v=[0-9a-f]{12}$`).MatchString(pg13["src"].(string)) || !strings.Contains(pg13["title"].(string), "MPA") {
		t.Errorf("PG-13: %v", pg13)
	}
	if r13 == nil || !strings.Contains(r13["title"].(string), "MTRCB") {
		t.Errorf("R-13: %v", r13)
	}
	// The Wikimedia Commons boards: an SVG or a PNG mark, Turkey's on a white
	// backing, Thailand's cropped to its icon, and credit where the licence
	// asks for it.
	byKey := map[string]map[string]any{}
	for _, m := range marks {
		mm := m.(map[string]any)
		byKey[mm["board"].(string)+" "+mm["label"].(string)] = mm
	}
	if len(ageBoards) < 40 {
		t.Errorf("%d boards", len(ageBoards))
	}
	for key, want := range map[string]string{"in UA": "/__badgarr/age-marks/cbfc/ua.svg?v=", "dk 11": "/__badgarr/age-marks/medieradet/11.png?v=", "tr 13+": "", "th 18+": "", "hk IIB": ""} {
		m := byKey[key]
		if m == nil || !strings.HasPrefix(m["src"].(string), want) {
			t.Errorf("%s: %v", key, m)
		}
	}
	if m := byKey["tr 13+"]; m != nil && m["plate"] != true {
		t.Errorf("Turkey's marks have no backing: %v", m["plate"])
	}
	if m := byKey["th 18+"]; m != nil && m["ratio"] == nil {
		t.Error("Thailand's marks are not cropped")
	}
	if m := byKey["hk IIB"]; m != nil && !strings.Contains(m["title"].(string), "CC BY-SA") {
		t.Errorf("Hong Kong's credit: %v", m["title"])
	}
	// South Korea's adult rating, by its number or its Korean name.
	if kr19 == nil || !strings.Contains(kr19["title"].(string), "KMRB") || !slices.Contains(kr19["aliases"].([]any), any("청소년관람불가")) || slices.Contains(kr19["aliases"].([]any), any("19+")) {
		t.Errorf("KMRB 19: %v", kr19)
	}
	br := opts(RatingIcons{AgeBoard: "br"})["ageMarks"].(map[string]any)
	first := br["boards"].([]any)[0].(map[string]any)
	if first["id"] != "br" || !strings.Contains(first["credit"].(string), "ClassInd") || len(boardIDs(br)) != len(ageBoards) {
		t.Errorf("Brazil first: %v", first)
	}
	if _, ok := opts(RatingIcons{TitleBadges: "off"})["ageMarks"]; ok {
		t.Error("marks sent with the title page badges off")
	}
	// 19 where no board has it for a title reads as the country's adult
	// rating: one per board at most, NC-17 for the US, South Korea's own 19.
	if near, _ := am["nearest"].(map[string]any); near["19"] != "@adult" || near["19+"] != "@adult" {
		t.Errorf("nearest: %v", am["nearest"])
	}
	adult := map[string]string{}
	for _, m := range marks {
		mm := m.(map[string]any)
		if mm["adult"] == true {
			if prev, ok := adult[mm["board"].(string)]; ok {
				t.Errorf("%s has two adult ratings: %s and %s", mm["board"], prev, mm["label"])
			}
			adult[mm["board"].(string)] = mm["label"].(string)
		}
	}
	for board, want := range map[string]string{"us": "NC-17", "kr": "19", "gb": "18", "jp": "R18+", "ph": "R-18", "ca": "R", "in": "A"} {
		if adult[board] != want {
			t.Errorf("%s's adult rating: %q, want %q", board, adult[board], want)
		}
	}
	if len(adult) < 35 {
		t.Errorf("%d boards with an adult rating", len(adult))
	}
	if m := byKey["us NR"]; m == nil || !strings.HasPrefix(m["src"].(string), "/__badgarr/age-marks/nr/nr.svg?v=") || !slices.Contains(m["aliases"].([]any), any("not rated")) {
		t.Errorf("NR: %v", m)
	}
	// The script holds the marks' index only, not their files.
	if js := webPlayerCall(RatingIcons{TitleBadges: "on"}, "S", "true", proxyMarksPath, true); len(js) > 300<<10 || strings.Contains(js, "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAH") {
		t.Errorf("the web player script is %d KB", len(js)>>10)
	}
}

// A mark's file: kept for a year under its current version, checked again
// otherwise, and nothing but the marks.
func TestServeAgeMark(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+proxyMarksPath+"{system}/{file}", serveAgeMark)
	name, f, ok := ageMarkFile("mpa", "pg-13")
	if !ok || name != "mpa/pg-13.svg" {
		t.Fatalf("PG-13: %q %v", name, ok)
	}
	get := func(target string, h map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", target, nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	w := get(proxyMarksPath+name+"?v="+f.version, nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !bytes.Equal(w.Body.Bytes(), f.body) ||
		w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("PG-13: %d %v", w.Code, w.Header())
	}
	if old := get(proxyMarksPath+name+"?v=0123456789ab", nil); old.Code != 200 || old.Header().Get("Cache-Control") != "public, no-cache" {
		t.Errorf("another version: %d %v", old.Code, old.Header())
	}
	if again := get(proxyMarksPath+name, map[string]string{"If-None-Match": w.Header().Get("ETag")}); again.Code != 304 || again.Body.Len() != 0 {
		t.Errorf("unchanged: %d", again.Code)
	}
	if png := get(proxyMarksPath+"medieradet/11.png", nil); png.Code != 200 || png.Header().Get("Content-Type") != "image/png" {
		t.Errorf("a PNG mark: %d %v", png.Code, png.Header())
	}
	for _, bad := range []string{"mpa/x.svg", "mpa/pg-13.png", "..%2fboards.json/x", "mpa/..%2f..%2fagerating.go", "boards.json/x"} {
		if w := get(proxyMarksPath+bad, nil); w.Code != 404 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
}

// A built script is checked again or kept as asked, 304 while unchanged,
// and gzipped once.
func TestServeScript(t *testing.T) {
	js := newBuiltScript(strings.Repeat("var a = 1;\n", 2000))
	get := func(h map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/x.js", nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		serveScript(w, r, js, "private, no-cache")
		return w
	}
	plain := get(nil)
	tag := plain.Header().Get("ETag")
	if plain.Code != 200 || plain.Body.String() != string(js.js) || tag != `"`+js.version+`"` || plain.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("plain: %d %q %v", plain.Code, tag, plain.Header())
	}
	zipped := get(map[string]string{"Accept-Encoding": "gzip, br"})
	zr, err := gzip.NewReader(zipped.Body)
	if err != nil || zipped.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip: %v %v", err, zipped.Header())
	}
	if b, _ := io.ReadAll(zr); string(b) != string(js.js) || len(js.gz) > len(js.js)/5 {
		t.Fatalf("gzip body: %d bytes", len(js.gz))
	}
	if again := get(map[string]string{"If-None-Match": tag}); again.Code != 304 || again.Body.Len() != 0 {
		t.Fatalf("unchanged: %d", again.Code)
	}
	if other := get(map[string]string{"If-None-Match": `"old"`}); other.Code != 200 {
		t.Fatalf("changed: %d", other.Code)
	}
	// Built once per key.
	var c scriptCache
	builds := 0
	build := func() (string, error) { builds++; return "x", nil }
	a, _ := c.get("k", build)
	b, _ := c.get("k", build)
	if builds != 1 || a != b {
		t.Errorf("%d builds", builds)
	}
	// A build that fails is not kept: the next request tries again.
	if _, err := c.get("bad", func() (string, error) { return "", errors.New("no settings") }); err == nil {
		t.Error("a failed build was served")
	}
	if _, kept := c.byKey["bad"]; kept {
		t.Error("a failed build was kept")
	}
}

// The website shows the licences of what it and the plug-in include.
func TestServeNotices(t *testing.T) {
	h := newHarness(t)
	resp, err := http.Get(h.srv.URL + "/third-party-notices.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || !strings.HasPrefix(string(body), "BadgARR third-party notices") ||
		!strings.Contains(string(body), "modernc.org/sqlite") {
		t.Errorf("notices: %d %v", resp.StatusCode, resp.Header)
	}
}
