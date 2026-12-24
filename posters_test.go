package main

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// tinyPNG is a 1x1 PNG.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func TestSamplesApplyAndPending(t *testing.T) {
	h := newHarness(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")
	_, prof := h.do(owner, "POST", "/api/profiles", `{"name":"Prism","data":{"assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"}]}}`, true)
	_, prof2 := h.do(owner, "POST", "/api/profiles", `{"name":"Glass","data":{"assignments":[]}}`, true)
	pid, pid2 := int64(prof["id"].(float64)), int64(prof2["id"].(float64))
	_, srv := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Living room","profileId":%d,"locked":true}`, pid), true)
	sid := int64(srv["server"].(map[string]any)["id"].(float64))
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)

	// The plug-in reports and sends samples; one has no usable poster. It
	// fetched as a current plug-in, so it reports a current version.
	_, _, payload := syncGet(t, link, "")
	rev := payload["revision"].(string)
	post := func(path, body string) int {
		resp, err := http.Post(link+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if st := post("/report", `{"ok":true,"message":"Applied.","revision":"`+rev+`","plugin":"0.9.21"}`); st != 200 {
		t.Fatalf("report: %d", st)
	}
	poster := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	body := `{"items":[
	 {"title":"Heat","year":1995,"kind":"movie","fileName":"Heat.1995.2160p.UHD.BluRay.REMUX.DV.mkv","poster":"` + poster + `","badges":{"resolution":"4K"},"ratings":{"rating_imdb":8.3,"rating_nope":5}},
	 {"title":"Bad","kind":"movie","fileName":"x","poster":"data:image/png;base64,bm90IGFuIGltYWdl"},
	 {"title":"Pilot","kind":"episode","series":"MobLand","season":1,"episode":2,"fileName":"MobLand.S01E02","poster":"` + poster + `"},
	 {"title":"The Next One","kind":"episode","series":"MobLand","season":1,"episode":1,"fileName":"MobLand.S01E01","poster":"` + poster + `"},
	 {"title":"Heat","year":1995,"kind":"movie","fileName":"Heat.1995.1080p.BluRay.mkv","poster":"` + poster + `","badges":{"resolution":"1080p"}}]}`
	if st := post("/samples", body); st != 200 {
		t.Fatalf("samples: %d", st)
	}
	if st := post("/samples", `{"items":[]}`+strings.Repeat(" ", 10)); st != 200 {
		t.Fatalf("empty samples: %d", st)
	}
	if st := post("/samples", body); st != 200 {
		t.Fatalf("samples again: %d", st)
	}
	_, list := h.do(owner, "GET", "/api/posters", "", false)
	posters := list["posters"].([]any)
	if len(posters) != 2 {
		t.Fatalf("posters: %v", list)
	}
	if show := posters[1].(map[string]any); show["series"] != "MobLand" || show["fileName"] != "MobLand.S01E02" {
		t.Errorf("a show is there once, by its newest episode: %v", show)
	}
	heat := posters[0].(map[string]any)
	if heat["title"] != "Heat" || heat["server"] != "Living room" || heat["fileName"] != "Heat.1995.2160p.UHD.BluRay.REMUX.DV.mkv" ||
		len(heat["ratings"].(map[string]any)) != 1 || heat["image"] != fmt.Sprintf("/api/posters/%d/0", sid) {
		t.Fatalf("heat: %v", heat)
	}
	resp, err := owner.Get(h.srv.URL + heat["image"].(string))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || len(img) != len(tinyPNG) {
		t.Fatalf("poster image: %d %s %d", resp.StatusCode, resp.Header.Get("Content-Type"), len(img))
	}
	if resp, _ := other.Get(h.srv.URL + heat["image"].(string)); resp.StatusCode != 404 {
		t.Fatalf("someone else's poster: %d", resp.StatusCode)
	}
	if _, l := h.do(other, "GET", "/api/posters", "", false); len(l["posters"].([]any)) != 0 {
		t.Fatalf("someone else's posters: %v", l)
	}

	// The report matches the setup: not pending. Apply another profile:
	// pending until the plug-in reports that revision.
	_, servers := h.do(owner, "GET", "/api/servers", "", false)
	if servers["servers"].([]any)[0].(map[string]any)["pending"] != false || servers["checkSeconds"].(float64) != 60 {
		t.Fatalf("servers: %v", servers)
	}
	if st, _ := h.do(other, "POST", fmt.Sprintf("/api/profiles/%d/apply", pid2), fmt.Sprintf(`{"serverIds":[%d]}`, sid), true); st != 404 {
		t.Fatalf("someone else applied: %d", st)
	}
	if st, _ := h.do(owner, "POST", fmt.Sprintf("/api/profiles/%d/apply", pid2), `{"serverIds":[]}`, true); st != 422 {
		t.Fatalf("apply to nothing: %d", st)
	}
	st, ap := h.do(owner, "POST", fmt.Sprintf("/api/profiles/%d/apply", pid2), fmt.Sprintf(`{"serverIds":[%d]}`, sid), true)
	if st != 200 || !strings.Contains(ap["message"].(string), "Living room") {
		t.Fatalf("apply: %d %v", st, ap)
	}
	v := ap["servers"].([]any)[0].(map[string]any)
	if v["profileId"].(float64) != float64(pid2) || v["pending"] != true {
		t.Fatalf("after apply: %v", v)
	}
	_, _, payload = syncGet(t, link, "")
	if payload["profile"].(map[string]any)["name"] != "Glass" {
		t.Fatalf("payload after apply: %v", payload["profile"])
	}
}

func TestParseRelease(t *testing.T) {
	cases := map[string][3]any{
		"Avengers.Endgame.2019.2160p.UHD.BluRay.REMUX.DV.HDR10.TrueHD.Atmos.7.1-FraMeSToR": {"Avengers Endgame", 2019, "movie"},
		"MobLand.S01E02.1080p.NF.WEB-DL.DDP5.1.Atmos.H.264-NTb":                            {"MobLand", 0, "tv"},
		"Godzilla.Minus.One.2023.1080p.BluRay.x264.DTS-HD.MA.5.1-GROUP.mkv":                {"Godzilla Minus One", 2023, "movie"},
		"Blade Runner 2049 (2017) 2160p":                                                   {"Blade Runner 2049", 2017, "movie"},
		"Blade.Runner.2049.2017.2160p.UHD.BluRay":                                          {"Blade Runner 2049", 2017, "movie"},
		"1917.2019.1080p":                {"1917", 2019, "movie"},
		"Some Movie 1080p WEB-DL":        {"Some Movie", 0, "movie"},
		"The.Office.US.2005.S02E01.720p": {"The Office US", 0, "tv"},
	}
	for in, want := range cases {
		title, year, kind := parseRelease(in)
		if title != want[0] || year != want[1] || kind != want[2] {
			t.Errorf("%q: got %q %d %q", in, title, year, kind)
		}
	}
}

func TestPosterLookup(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	if st, _ := h.do(c, "GET", "/api/poster-lookup?q=Heat.1995.mkv", "", false); st != 501 {
		t.Fatalf("lookup without a key: %d", st)
	}
	calls := 0
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		q := r.URL.Query()
		if r.URL.Path != "/search/movie" || q.Get("api_key") != "k3y" || q.Get("query") != "Heat" || q.Get("year") != "1995" {
			http.Error(w, "bad", 400)
			return
		}
		io.WriteString(w, `{"results":[{"title":"Heat","release_date":"1995-12-15","poster_path":"/abc.jpg"}]}`)
	}))
	defer tmdb.Close()
	h.app.cfg.TMDBKey = "k3y"
	h.app.posters.base = tmdb.URL
	for range 2 {
		st, out := h.do(c, "GET", "/api/poster-lookup?q=Heat.1995.2160p.BluRay.mkv", "", false)
		if st != 200 || out["image"] != "https://image.tmdb.org/t/p/w342/abc.jpg" || out["year"].(float64) != 1995 {
			t.Fatalf("lookup: %d %v", st, out)
		}
	}
	if calls != 1 {
		t.Fatalf("TMDB called %d times; the second lookup should come from the cache", calls)
	}
	if _, me := h.do(c, "GET", "/api/me", "", false); me["posterLookup"] != true {
		t.Fatalf("me: %v", me)
	}
}
