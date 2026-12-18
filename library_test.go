package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Library values reach the profile page, open badge values save, and an
// older plug-in gets only the badges it knows.
func TestLibraryValuesAndOpenBadges(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	st, prof := h.do(owner, "POST", "/api/profiles", `{"name":"Prism","data":{"assignments":[
	  {"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"},
	  {"target":"studio|Marvel Studios","name":"Marvel","imageURL":"https://example.com/marvel.png"},
	  {"target":"show_status|Ended","name":"Ended","imageURL":"https://example.com/ended.png"}],
	  "positions":{"studio":"bottom-right","resolution":"top-left"}}}`, true)
	if st != 200 {
		t.Fatalf("profile with open values: %d %v", st, prof)
	}
	for _, bad := range []string{`studio|`, `studio| Marvel`, `year|2024`, `show_status|Paused`} {
		if st, _ := h.do(owner, "POST", "/api/profiles", `{"name":"Bad","data":{"assignments":[{"target":"`+bad+`","name":"x","imageURL":"https://example.com/x.png"}]}}`, true); st != 422 {
			t.Errorf("%q accepted: %d", bad, st)
		}
	}
	pid := int64(prof["id"].(float64))
	_, srv := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Living room","profileId":%d}`, pid), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)

	get := func(agent string) map[string]any {
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("User-Agent", agent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var p map[string]any
		json.NewDecoder(resp.Body).Decode(&p)
		return p
	}
	targets := func(p map[string]any) string {
		var out []string
		for _, a := range p["apply"].(map[string]any)["assignments"].([]any) {
			out = append(out, a.(map[string]any)["target"].(string))
		}
		return strings.Join(out, ",")
	}
	cur, old := get("silo-plugin-badgarr/0.9.15"), get("silo-plugin-badgarr/0.9.14")
	if targets(cur) != "resolution|2160p,studio|Marvel Studios,show_status|Ended" {
		t.Errorf("current plug-in: %s", targets(cur))
	}
	if targets(old) != "resolution|2160p" || fmt.Sprint(old["apply"].(map[string]any)["positions"]) != "map[resolution:top-left]" {
		t.Errorf("0.9.14 plug-in: %s %v", targets(old), old["apply"])
	}
	if cur["revision"] == old["revision"] {
		t.Error("an updated plug-in would not apply the new badges: same revision")
	}

	// The plug-in sends its library values (two reports: samples, then only values).
	post := func(body string) int {
		resp, err := http.Post(link+"/samples", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode
	}
	if st := post(`{"items":[],"library":{"studio":[{"key":"Marvel Studios","count":23,"tmdb":"299536"},{"key":" bad","count":1},{"key":"A24","count":5,"tmdb":"x1"}],
	  "network":[{"key":"HBO","count":9,"tmdb":"1398"}],"year":[{"key":"2024","count":3}]}}`); st != 200 {
		t.Fatalf("library: %d", st)
	}
	_, lib := h.do(owner, "GET", "/api/library", "", false)
	got := fmt.Sprint(lib["values"])
	if got != "map[network:[map[count:9 key:HBO tmdb:1398]] studio:[map[count:23 key:Marvel Studios tmdb:299536] map[count:5 key:A24]]]" {
		t.Errorf("library values: %s", got)
	}
	_, kit := h.do(owner, "GET", "/api/targets", "", false)
	if open := kit["open"].(map[string]any); open["studio"] != true || open["show_status"] != nil {
		t.Errorf("kit open badges: %v", open)
	}
}

func TestLegacyPlugin(t *testing.T) {
	for v, want := range map[string]bool{
		"silo-plugin-badgarr/0.9.14": true, "0.9.14": true, "v0.8.3": true, "0.9.15": false, "0.9.15-rc1": false,
		"0.10.0": false, "1.0.0": false, "0.1.0": false, "silo-plugin-badgarr/0.1.0": false, "0.8.0": true, "": false, "dev": false, "silo-plugin-badgarr/": false, "Go-http-client/1.1": false,
	} {
		if got := legacyPlugin(v); got != want {
			t.Errorf("legacyPlugin(%q) = %v", v, got)
		}
	}
}

func TestLogoLookup(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	if st, _ := h.do(c, "GET", "/api/logo?badge=studio&name=A24", "", false); st != 501 {
		t.Fatalf("logo without a key: %d", st)
	}
	var calls []string
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if r.URL.Query().Get("api_key") != "k3y" {
			http.Error(w, "bad", 401)
			return
		}
		switch r.URL.Path {
		case "/tv/1398":
			io.WriteString(w, `{"networks":[{"name":"HBO","logo_path":"/hbo.png"}]}`)
		case "/movie/299536":
			io.WriteString(w, `{"production_companies":[{"name":"Marvel Studios","logo_path":"/marvel.png"},{"name":"Other","logo_path":"/o.png"}]}`)
		case "/search/company":
			if r.URL.Query().Get("query") == "A24" {
				io.WriteString(w, `{"results":[{"name":"A24 Films","logo_path":"/no.png"},{"name":"A24","logo_path":"/a24.png"}]}`)
				return
			}
			io.WriteString(w, `{"results":[{"name":"Evil","logo_path":"/../x.png"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdb.Close()
	h.app.cfg.TMDBKey = "k3y"
	h.app.posters.base = tmdb.URL
	for _, tc := range []struct{ q, want string }{
		{"badge=network&name=HBO&tmdb=1398", "https://image.tmdb.org/t/p/w500/hbo.png"},
		{"badge=studio&name=Marvel%20Studios&tmdb=299536", "https://image.tmdb.org/t/p/w500/marvel.png"},
		{"badge=studio&name=A24", "https://image.tmdb.org/t/p/w500/a24.png"},
		{"badge=studio&name=A24", "https://image.tmdb.org/t/p/w500/a24.png"}, // from the cache
	} {
		if st, out := h.do(c, "GET", "/api/logo?"+tc.q, "", false); st != 200 || out["image"] != tc.want {
			t.Errorf("%s: %d %v", tc.q, st, out)
		}
	}
	if len(calls) != 3 {
		t.Errorf("TMDB calls %v; the repeated lookup should come from the cache", calls)
	}
	for q, want := range map[string]int{
		"badge=network&name=Nope&tmdb=1": 404, "badge=studio&name=Evil": 404, "badge=year&name=2024": 400,
		"badge=studio&name=A24&tmdb=abc": 400, "badge=studio&name=": 400,
	} {
		if st, _ := h.do(c, "GET", "/api/logo?"+q, "", false); st != want {
			t.Errorf("%s: %d, want %d", q, st, want)
		}
	}
}
