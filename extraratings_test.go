package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// fakeRatingSites answers like MDBList's batch lookup and Trakt's ratings.
type fakeRatingSites struct {
	mu      sync.Mutex
	mdblist []string // "provider/kind ids"
	trakt   []string
	mode    string // "", "quota" or "key"
}

func (f *fakeRatingSites) servers(t *testing.T) (mdb, trakt *httptest.Server) {
	mdb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "mdb-key" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			IDs []json.RawMessage `json:"ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.mdblist = append(f.mdblist, fmt.Sprintf("%s %s", strings.Trim(r.URL.Path, "/"), body.IDs))
		mode := f.mode
		f.mu.Unlock()
		switch mode {
		case "quota":
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"Daily API limit exceeded!"}`)
			return
		case "key":
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var items []string
		for _, raw := range body.IDs {
			switch strings.Trim(string(raw), `"`) {
			case "tt0111161":
				items = append(items, `{"ids":{"imdb":"tt0111161","tmdb":278},"ratings":[
				  {"source":"imdb","value":9.3,"score":93,"votes":3000000},
				  {"source":"metacritic","value":82,"score":82,"votes":25},
				  {"source":"letterboxd","value":4.5,"score":null,"votes":900000},
				  {"source":"trakt","value":87,"score":87,"votes":70000},
				  {"source":"rogerebert","value":3.5,"score":null},
				  {"source":"tomatoes","value":89,"score":89},
				  {"source":"popcorn","value":98,"score":null,"votes":250000},
				  {"source":"audience","value":12,"score":12},
				  {"source":"myanimelist","value":9,"score":90}]}`)
			case "1399":
				items = append(items, `{"ids":{"imdb":"tt0944947","tmdb":1399},"ratings":[{"source":"metacritic","value":null,"score":null},{"source":"trakt","value":90,"score":90}]}`)
			}
		}
		_, _ = io.WriteString(w, "["+strings.Join(items, ",")+"]")
	}))
	trakt = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("trakt-api-key") != "trakt-id" || r.Header.Get("trakt-api-version") != "2" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.mu.Lock()
		f.trakt = append(f.trakt, r.URL.RequestURI())
		f.mu.Unlock()
		switch r.URL.RequestURI() {
		case "/movies/tt0111161/ratings":
			_, _ = io.WriteString(w, `{"rating":8.94,"votes":81000}`)
		case "/search/tmdb/1399?type=show":
			_, _ = io.WriteString(w, `[{"type":"show","show":{"ids":{"trakt":1390}}}]`)
		case "/shows/1390/ratings":
			_, _ = io.WriteString(w, `{"rating":9.1,"votes":120000}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mdb.Close)
	t.Cleanup(trakt.Close)
	oldM, oldT := mdblistAPI, traktAPI
	mdblistAPI, traktAPI = mdb.URL, trakt.URL
	t.Cleanup(func() { mdblistAPI, traktAPI = oldM, oldT })
	return mdb, trakt
}

func (f *fakeRatingSites) calls() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.mdblist), len(f.trakt)
}

func TestExtraRatingsLookup(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	x := newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "trakt-id"}, store)
	items := []badgekit.RatingsLookup{
		{Kind: "movie", IMDb: "tt0111161", TMDB: "278"},
		{Kind: "show", TMDB: "1399"},
		{Kind: "movie", IMDb: "tt9999999"}, // MDBList does not know it
		{Kind: "episode", IMDb: "tt0111161"},
		{Kind: "movie", IMDb: "nm0000151"},
	}
	got := x.Lookup(t.Context(), items)

	shawshank := got[0].Sources
	want := map[string]badgekit.RatingScore{
		"imdb":        {Score: 93, Votes: 3000000},
		"rt_critic":   {Score: 89},                // MDBList's "tomatoes"
		"rt_audience": {Score: 98, Votes: 250000}, // its "popcorn", the first of its names
		"metacritic":  {Score: 82, Votes: 25},
		"letterboxd":  {Score: 90, Votes: 900000},  // 4.5 of 5, converted
		"trakt":       {Score: 89.4, Votes: 81000}, // Trakt's own figure, not MDBList's copy
		"rogerebert":  {Score: 87.5},               // 3.5 of 4
	}
	if fmt.Sprint(shawshank) != fmt.Sprint(want) || got[0].Error != "" {
		t.Errorf("movie: %v %q", shawshank, got[0].Error)
	}
	if s := got[1].Sources; len(s) != 1 || s["trakt"].Score != 91 || got[1].Error != "" {
		t.Errorf("show by TMDB: %v %q", s, got[1].Error)
	}
	if got[2].Sources == nil || len(got[2].Sources) != 0 || got[2].Error != "" {
		t.Errorf("unknown title should be an empty answer: %+v", got[2])
	}
	if got[3].Error != badgekit.RatingsBad || got[4].Error != badgekit.RatingsBad {
		t.Errorf("unusable lookups: %+v %+v", got[3], got[4])
	}
	m, tr := sites.calls()
	// Trakt: the movie, the show's search and ratings, and the title MDBList
	// does not know (Trakt may).
	if m != 2 || tr != 4 {
		t.Errorf("MDBList calls %d (one per kind and provider), Trakt calls %d", m, tr)
	}

	// Answers are kept: asking again calls nobody.
	again := x.Lookup(t.Context(), items[:3])
	if m2, tr2 := sites.calls(); m2 != m || tr2 != tr || fmt.Sprint(again[0].Sources) != fmt.Sprint(want) || again[2].Sources == nil {
		t.Errorf("cache missed: %d %d %+v", m2, tr2, again)
	}

	// A spent quota: new titles wait, kept ones still answer, and MDBList
	// is not asked again until the limit resets.
	sites.mu.Lock()
	sites.mode = "quota"
	sites.mu.Unlock()
	fresh := []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt0068646"}, {Kind: "movie", IMDb: "tt0111161"}}
	got = x.Lookup(t.Context(), fresh)
	if got[0].Error != badgekit.RatingsQuota || got[1].Error != "" || len(got[1].Sources) != 7 {
		t.Errorf("quota: %+v", got)
	}
	before, _ := sites.calls()
	if got = x.Lookup(t.Context(), fresh[:1]); got[0].Error != badgekit.RatingsQuota {
		t.Errorf("blocked: %+v", got)
	}
	if after, _ := sites.calls(); after != before {
		t.Error("MDBList was asked again while its limit was spent")
	}

	// A refused key.
	x2 := newExtraRatings(&Config{MDBListKey: "wrong"}, store)
	if got = x2.Lookup(t.Context(), fresh[:1]); got[0].Error != badgekit.RatingsKey {
		t.Errorf("refused key: %+v", got)
	}
	if newExtraRatings(&Config{}, store) != nil {
		t.Error("extra ratings on without a key")
	}
}

// A TRAKT_CLIENT_ID set after titles were looked up reaches them without
// asking MDBList again; a refused one is reported and pauses the asking.
func TestExtraRatingsTraktLater(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	items := []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt0111161"}, {Kind: "show", TMDB: "1399"}}

	before := newExtraRatings(&Config{MDBListKey: "mdb-key"}, store)
	got := before.Lookup(t.Context(), items)
	if got[0].Sources["trakt"].Score != 87 || got[1].Sources["trakt"].Score != 90 {
		t.Fatalf("without a client ID, MDBList's copy: %+v", got)
	}

	// A refused client ID: MDBList's copy stays, the problem is reported,
	// and Trakt is not asked again for a while.
	refused := newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "wrong"}, store)
	got = refused.Lookup(t.Context(), items)
	if got[0].Sources["trakt"].Score != 87 || !strings.Contains(refused.traktStatus(), "TRAKT_CLIENT_ID") {
		t.Errorf("refused ID: %+v %q", got, refused.traktStatus())
	}
	_, tr := sites.calls()
	refused.Lookup(t.Context(), items)
	if _, tr2 := sites.calls(); tr2 != tr {
		t.Error("Trakt was asked again right after refusing the client ID")
	}

	after := newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "trakt-id"}, store)
	m, _ := sites.calls()
	got = after.Lookup(t.Context(), items)
	if got[0].Sources["trakt"] != (badgekit.RatingScore{Score: 89.4, Votes: 81000}) || got[1].Sources["trakt"].Score != 91 {
		t.Errorf("with a client ID set later, Trakt's own: %+v", got)
	}
	if got[0].Sources["metacritic"].Score != 82 {
		t.Errorf("MDBList's other scores lost: %+v", got[0].Sources)
	}
	m2, tr2 := sites.calls()
	if m2 != m {
		t.Errorf("MDBList asked again (%d calls), its answers were kept", m2-m)
	}
	after.Lookup(t.Context(), items)
	if m3, tr3 := sites.calls(); m3 != m2 || tr3 != tr2 {
		t.Error("Trakt's answers were not kept")
	}
	if after.traktStatus() != "" {
		t.Errorf("problem reported after Trakt answered: %q", after.traktStatus())
	}
}

func TestHundredScore(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		source       string
		score, value *float64
		want         float64
		ok           bool
	}{
		{"metacritic", f(84), f(84), 84, true},
		{"letterboxd", nil, f(3.9), 78, true},
		{"rogerebert", nil, f(2.5), 62.5, true},
		{"trakt", nil, f(7.9), 79, true}, // a 0-10 figure
		{"trakt", nil, f(79), 79, true},
		{"imdb", f(90), nil, 90, true},
		{"imdb", nil, f(7.1), 71, true}, // out of 10
		{"rt_critic", nil, f(89), 89, true},
		{"rt_audience", f(75), f(75), 75, true},
		{"tomatoes", f(89), nil, 0, false},    // MDBList's name: mapped before
		{"myanimelist", f(90), nil, 0, false}, // not given to Silo
		{"metacritic", nil, nil, 0, false},
		{"metacritic", f(0), nil, 0, false},
		{"metacritic", f(140), nil, 0, false},
	} {
		got, ok := hundredScore(c.source, c.score, c.value)
		if got != c.want || ok != c.ok {
			t.Errorf("%s %v %v: %v %v", c.source, c.score, c.value, got, ok)
		}
	}
}

// The plug-in's route: off without a key, admins' servers only, and one
// answer per title.
func TestSyncRatingsRoute(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	h := newHarness(t)
	owner, member := newClient(), newClient()
	h.signIn(owner, "owner@x.test") // the first account is the admin
	h.signIn(member, "friend@x.test")
	link := func(c *http.Client) string {
		_, out := h.do(c, "POST", "/api/servers", `{"name":"Silo"}`, true)
		return strings.Replace(out["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	}
	ownerLink, memberLink := link(owner), link(member)
	post := func(l, body string) (int, map[string]any) {
		resp, err := http.Post(l+"/ratings", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	one := `{"items":[{"kind":"movie","imdb":"tt0111161"}]}`

	if st, out := post(ownerLink, one); st != http.StatusServiceUnavailable || out["code"] != badgekit.RatingsOff {
		t.Fatalf("no key: %d %v", st, out)
	}
	if _, got := h.do(owner, "GET", "/api/rating-icons", "", false); got["scores"].(map[string]any)["on"] != false {
		t.Errorf("status without a key: %v", got["scores"])
	}

	h.app.ratings = newExtraRatings(&Config{MDBListKey: "mdb-key"}, h.app.store)
	st, out := post(ownerLink, one)
	if st != 200 {
		t.Fatalf("owner: %d %v", st, out)
	}
	res := out["results"].([]any)[0].(map[string]any)["sources"].(map[string]any)
	if res["metacritic"].(map[string]any)["score"] != 82.0 {
		t.Errorf("owner results: %v", out)
	}
	if st, out := post(memberLink, one); st != http.StatusServiceUnavailable || out["code"] != badgekit.RatingsOff {
		t.Errorf("a member's server was served: %d %v", st, out)
	}
	if st, _ := post(ownerLink, `{"items":[]}`); st != http.StatusBadRequest {
		t.Errorf("empty request: %d", st)
	}
	many := `{"items":[` + strings.TrimSuffix(strings.Repeat(`{"kind":"movie","imdb":"tt0111161"},`, badgekit.MaxRatingsLookups+1), ",") + `]}`
	if st, _ := post(ownerLink, many); st != http.StatusBadRequest {
		t.Errorf("too many titles: %d", st)
	}
	if st, _ := post(h.srv.URL+"/sync/bgr_wrong", one); st != http.StatusNotFound {
		t.Errorf("wrong link: %d", st)
	}
	_, got := h.do(owner, "GET", "/api/rating-icons", "", false)
	if s := got["scores"].(map[string]any); s["on"] != true || s["mine"] != true || s["trakt"] != false {
		t.Errorf("owner status: %v", s)
	}
	if _, got = h.do(member, "GET", "/api/rating-icons", "", false); got["scores"].(map[string]any)["mine"] != false {
		t.Errorf("member status: %v", got["scores"])
	}
}

// Lookup is lookup without where the answers came from.
func (x *extraRatings) Lookup(ctx context.Context, items []badgekit.RatingsLookup) []badgekit.RatingsResult {
	out, _ := x.lookup(ctx, items)
	return out
}
