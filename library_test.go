package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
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
	// An older plug-in gets the places of the badges it knows only.
	oldPlaces := old["apply"].(map[string]any)["positions"].(map[string]any)
	if targets(old) != "resolution|2160p" || oldPlaces["resolution"] != "top-left" || oldPlaces["studio"] != nil || oldPlaces["show_status"] != nil {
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

func TestMatchLibrary(t *testing.T) {
	rows := []Row{
		{Name: "Netflix", ImageURL: "https://x/netflix.png", Status: StatusUnmapped},
		{Name: "Netflix (Logo)", ImageURL: "https://x/logo-netflix.png", Status: StatusDisabled},
		{Name: "Max / HBO Max", ImageURL: "https://x/max.png", Status: StatusUnmapped},
		{Name: "Apple TV+", ImageURL: "https://x/atv.png", Status: StatusUnmapped},
		{Name: "4K", ImageURL: "https://x/4k.png", Status: StatusMapped, Targets: []string{"resolution|2160p"}},
		{Name: "Netflix again", ImageURL: "", Status: StatusTextOnly},
	}
	lib := map[string][]badgekit.LibraryValue{
		"network": {{Key: "Netflix"}, {Key: "HBO"}, {Key: "Apple TV"}, {Key: "Hulu"}},
		"studio":  {{Key: "Netflix"}},
	}
	got := MatchLibrary(rows, lib)
	show := func(r Row) string { return fmt.Sprint(r.Status, r.Targets, r.Candidates) }
	for i, want := range []string{
		"mapped[network|Netflix studio|Netflix] [network|Netflix studio|Netflix]",
		"disabled[] [network|Netflix studio|Netflix]", // offered, not chosen
		"mapped[network|HBO] [network|HBO]",
		"mapped[network|Apple TV] [network|Apple TV]",
		"mapped[resolution|2160p] []",
		"text-only[] []",
	} {
		if show(got[i]) != want {
			t.Errorf("row %d %q: %s, want %s", i, got[i].Name, show(got[i]), want)
		}
	}
	if rows[0].Status != StatusUnmapped || len(rows[0].Targets) != 0 {
		t.Error("the cached rows were changed")
	}
}

// A profile that hides values without an image sends blanks for the
// server's other common values, to plug-ins that know them (0.9.16).
func TestHiddenValues(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	st, prof := h.do(owner, "POST", "/api/profiles", `{"name":"Neon","data":{"assignments":[
	  {"target":"network|Netflix","name":"Netflix","imageURL":"https://example.com/netflix.png"}],"imageOnly":["network"]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	if st, _ := h.do(owner, "POST", "/api/profiles", `{"name":"Bad","data":{"assignments":[],"imageOnly":["resolution"]}}`, true); st != 422 {
		t.Errorf("imageOnly on a listed badge accepted: %d", st)
	}
	_, srv := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, int64(prof["id"].(float64))), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	resp, err := http.Post(link+"/samples", "application/json", strings.NewReader(`{"items":[],"library":{"network":[{"key":"Netflix","count":9},{"key":"HBO","count":7},{"key":"Hulu","count":2}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	get := func(agent string) (out []string) {
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("User-Agent", agent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var p struct {
			Apply struct {
				Assignments []Assignment `json:"assignments"`
			} `json:"apply"`
		}
		json.NewDecoder(resp.Body).Decode(&p)
		for _, a := range p.Apply.Assignments {
			out = append(out, fmt.Sprintf("%s:%v", a.Target, a.Blank && a.ImageURL == badgekit.BlankDataURI))
		}
		return out
	}
	if got := fmt.Sprint(get("silo-plugin-badgarr/0.9.16")); got != "[network|Netflix:false network|HBO:true network|Hulu:true]" {
		t.Errorf("0.9.16: %s", got)
	}
	if got := fmt.Sprint(get("silo-plugin-badgarr/0.9.15")); got != "[network|Netflix:false]" {
		t.Errorf("0.9.15 (no blanks): %s", got)
	}
	for v, want := range map[string]bool{"0.9.15": true, "0.9.16": false, "0.10.0": false, "1.0.0": false, "0.1.0": false, "x": false} {
		if pluginBefore(v, 0, 9, 16) != want {
			t.Errorf("pluginBefore(%s, 0.9.16) = %v", v, !want)
		}
	}
}

// A profile's data can come as one JSON string (dataJSON), which keeps a
// save under a web firewall's argument limit (CrowdSec AppSec counts each
// JSON field), as well as an object.
func TestProfileDataJSON(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	var list []string
	for i := range 150 {
		list = append(list, fmt.Sprintf(`{"target":"studio|Studio %d","name":"S%d","imageURL":"https://example.com/%d.png","design":{"txt":"S","t2":"","sz":120,"font":"Inter","pic":""}}`, i, i, i))
	}
	data := `{"assignments":[` + strings.Join(list[:32], ",") + `],"imageOnly":["studio"],"enableBadges":true}`
	quoted, _ := json.Marshal(data)
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"Big","packUrl":"","packName":"","dataJSON":`+string(quoted)+`}`, true)
	if st != 200 {
		t.Fatalf("create with dataJSON: %d %v", st, prof)
	}
	id := int64(prof["id"].(float64))
	_, got := h.do(c, "GET", fmt.Sprintf("/api/profiles/%d", id), "", false)
	d := got["data"].(map[string]any)
	if n := len(d["assignments"].([]any)); n != 32 || fmt.Sprint(d["imageOnly"]) != "[studio]" || d["enableBadges"] != true {
		t.Errorf("saved data: %d assignments, %v", n, d)
	}
	// The object form still works, and replaces the data.
	if st, _ := h.do(c, "PUT", fmt.Sprintf("/api/profiles/%d", id), `{"name":"Big","data":{"assignments":[`+list[0]+`]}}`, true); st != 200 {
		t.Errorf("update with data: %d", st)
	}
	_, got = h.do(c, "GET", fmt.Sprintf("/api/profiles/%d", id), "", false)
	if n := len(got["data"].(map[string]any)["assignments"].([]any)); n != 1 {
		t.Errorf("after the object form: %d assignments", n)
	}
	for _, bad := range []string{`"{"`, `"[]"`, `42`} {
		if st, _ := h.do(c, "PUT", fmt.Sprintf("/api/profiles/%d", id), `{"name":"Big","dataJSON":`+bad+`}`, true); st != 400 {
			t.Errorf("dataJSON %s: %d, want 400", bad, st)
		}
	}
}

// A profile's on and off switches are checked and reach plug-ins.
func TestBadgeOnSwitches(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	if st, _ := h.do(c, "POST", "/api/profiles", `{"name":"Bad","data":{"assignments":[],"badgeOn":{"nope":true}}}`, true); st != 422 {
		t.Errorf("unknown badge accepted: %d", st)
	}
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"Switches","data":{"assignments":[],"badgeOn":{"year":true,"hdr":false}}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, int64(prof["id"].(float64))), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	get := func(agent string) any {
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("User-Agent", agent)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var p map[string]any
		json.NewDecoder(resp.Body).Decode(&p)
		return p["apply"].(map[string]any)["badgeOn"]
	}
	if got := fmt.Sprint(get("silo-plugin-badgarr/0.9.20")); got != "map[hdr:false year:true]" {
		t.Errorf("0.9.20: %s", got)
	}
	if got := get("silo-plugin-badgarr/0.9.14"); got != nil {
		t.Errorf("0.9.14 got switches: %v", got)
	}
	_, kit := h.do(c, "GET", "/api/targets", "", false)
	if fmt.Sprint(kit["switches"]) != "[resolution_hdr resolution_hdr_audio multi_audio multi_sub year runtime advisory_age request_status availability]" {
		t.Errorf("kit switches: %v", kit["switches"])
	}
}

// The Logs page: a plug-in's lines reach its owner, this BadgARR's own
// lines reach admins only, and secrets never show.
func TestLogsPage(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test") // the first account is the admin
	h.signIn(friend, "friend@x.test")
	_, srv := h.do(owner, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	post := func(body string) int {
		resp, err := http.Post(link+"/logs", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if st := post(`{"entries":[{"time":"2026-12-19T01:00:00Z","level":"warn","msg":"no poster samples for BadgARR: error=\"Silo answered 422\""},
	  {"time":"2026-12-19T01:01:00Z","level":"info","msg":"sync link http://x/sync/bgr_secretTOKEN123 apikey=abc"}]}`); st != 200 {
		t.Fatalf("logs: %d", st)
	}
	if st := post(`{"entries":[{"level":"error","msg":"apply failed"}]}`); st != 200 {
		t.Fatalf("logs again: %d", st)
	}
	if st := post(`not json`); st != 400 {
		t.Errorf("bad body: %d", st)
	}
	// This BadgARR's own line, with a sign-in code in it.
	_ = newRingHandler(slog.NewTextHandler(io.Discard, nil), siteLogs).Handle(context.Background(), slog.NewRecord(time.Now(), slog.LevelDebug, "debug lines are not kept", 0))
	slog.New(newRingHandler(slog.NewTextHandler(io.Discard, nil), siteLogs)).Warn("no SMTP server set", "to", "someone@example.com", "code", "654321")

	st, got := h.do(owner, "GET", "/api/logs", "", false)
	if st != 200 {
		t.Fatalf("logs page: %d", st)
	}
	servers := got["servers"].([]any)
	entries := servers[0].(map[string]any)["entries"].([]any)
	var msgs []string
	for _, e := range entries {
		msgs = append(msgs, e.(map[string]any)["level"].(string)+": "+e.(map[string]any)["msg"].(string))
	}
	all := strings.Join(msgs, " | ")
	if len(entries) != 3 || !strings.Contains(all, "warn: no poster samples") || !strings.Contains(all, "error: apply failed") ||
		strings.Contains(all, "secretTOKEN") || strings.Contains(all, "apikey=abc") {
		t.Errorf("server lines: %s", all)
	}
	site, ok := got["site"].([]any)
	if !ok {
		t.Fatal("the admin sees no site lines")
	}
	var siteText []string
	for _, e := range site {
		siteText = append(siteText, e.(map[string]any)["msg"].(string))
	}
	joined := strings.Join(siteText, " | ")
	if strings.Contains(joined, "654321") || strings.Contains(joined, "someone@") || !strings.Contains(joined, "no SMTP server set") || strings.Contains(joined, "debug lines") {
		t.Errorf("site lines show a secret or lack the line: %s", joined)
	}
	if _, got := h.do(friend, "GET", "/api/logs", "", false); got["site"] != nil || len(got["servers"].([]any)) != 0 {
		t.Errorf("another user sees: %v", got)
	}
}

// Studio or Network on title pages only (Rating Icons page): the sync turns
// it off on posters, without invisible images, and leaves the profile's own
// switches as they are; with the title page badges hidden it changes nothing.
func TestPageOnlyBadges(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	st, prof := h.do(owner, "POST", "/api/profiles", `{"name":"Logos","data":{"assignments":[
	  {"target":"network|Netflix","name":"Netflix","imageURL":"https://example.com/netflix.png"},
	  {"target":"studio|A24","name":"A24","imageURL":"https://example.com/a24.png"}],"imageOnly":["network","studio"],"badgeOn":{"studio":true}}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(owner, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%d}`, int64(prof["id"].(float64))), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	resp, err := http.Post(link+"/samples", "application/json", strings.NewReader(`{"items":[],"library":{"network":[{"key":"Netflix","count":9},{"key":"HBO","count":7}],"studio":[{"key":"A24","count":5},{"key":"Neon","count":3}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	get := func() (on map[string]bool, blanks []string) {
		req, _ := http.NewRequest("GET", link, nil)
		req.Header.Set("User-Agent", "silo-plugin-badgarr/0.9.16")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var p struct {
			Apply struct {
				Assignments []Assignment    `json:"assignments"`
				BadgeOn     map[string]bool `json:"badgeOn"`
			} `json:"apply"`
		}
		json.NewDecoder(resp.Body).Decode(&p)
		for _, a := range p.Apply.Assignments {
			if a.Blank {
				blanks = append(blanks, a.Target)
			}
		}
		return p.Apply.BadgeOn, blanks
	}
	if on, blanks := get(); fmt.Sprint(on) != "map[studio:true]" || fmt.Sprint(blanks) != "[network|HBO studio|Neon]" {
		t.Errorf("before: %v %v", on, blanks)
	}
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"pageOnly":["studio","network","studio"]}}`, true); st != 200 {
		t.Fatalf("save rating icons: %d", st)
	}
	if on, blanks := get(); fmt.Sprint(on) != "map[network:false studio:false]" || len(blanks) != 0 {
		t.Errorf("title pages only: %v %v", on, blanks)
	}
	_, got := h.do(owner, "GET", "/api/rating-icons", "", false)
	if po := got["icons"].(map[string]any)["pageOnly"]; fmt.Sprint(po) != "[network studio]" {
		t.Errorf("saved pageOnly: %v", po)
	}
	_, p := h.do(owner, "GET", fmt.Sprintf("/api/profiles/%d", int64(prof["id"].(float64))), "", false)
	if on := p["data"].(map[string]any)["badgeOn"]; fmt.Sprint(on) != "map[studio:true]" {
		t.Errorf("the profile's own switches changed: %v", on)
	}
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"pageOnly":["network"],"titleBadges":"off"}}`, true); st != 200 {
		t.Fatalf("save rating icons: %d", st)
	}
	if on, blanks := get(); fmt.Sprint(on) != "map[studio:true]" || fmt.Sprint(blanks) != "[network|HBO studio|Neon]" {
		t.Errorf("title page badges hidden: %v %v", on, blanks)
	}
	if st, _ := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"pageOnly":["resolution"]}}`, true); st != 422 {
		t.Errorf("resolution on title pages only accepted: %d", st)
	}
}
