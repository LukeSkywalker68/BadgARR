package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// A check asks MDBList and Trakt afresh, shows what was kept before, and
// replaces it, so a kept answer without Trakt's score no longer hides one.
func TestRatingsCheck(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	x := newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "trakt-id"}, store)
	movie := badgekit.RatingsLookup{Kind: "movie", IMDb: "tt0111161"}
	key := cacheKey("movie", "imdb", "tt0111161")
	// Kept from an earlier lookup: MDBList without its Trakt copy, and Trakt
	// with no score.
	x.keep(t.Context(), "extra_ratings", mdblistKey("movie", "imdb", "tt0111161"), map[string]badgekit.RatingScore{"metacritic": {Score: 80}})
	x.keep(t.Context(), "trakt_ratings", key, map[string]badgekit.RatingScore{})
	if got := x.Lookup(t.Context(), []badgekit.RatingsLookup{movie}); got[0].Sources["trakt"].Score != 0 {
		t.Fatalf("kept answers: %+v", got)
	}

	c := x.check(t.Context(), movie)
	if c.Provider != "imdb" || c.ID != "tt0111161" || !c.MDBList.Asked || !c.Trakt.Asked || c.MDBList.Error != "" || c.Trakt.Error != "" {
		t.Fatalf("check: %+v", c)
	}
	if c.MDBList.Kept["metacritic"].Score != 80 || c.MDBList.KeptAt == nil || c.Trakt.Kept == nil || len(c.Trakt.Kept) != 0 || c.Trakt.KeptAt == nil {
		t.Errorf("kept before: %+v %+v", c.MDBList, c.Trakt)
	}
	if c.MDBList.Sources["trakt"].Score != 87 || c.MDBList.Sources["metacritic"].Score != 82 {
		t.Errorf("MDBList afresh: %+v", c.MDBList.Sources)
	}
	if c.Trakt.Sources["trakt"] != (badgekit.RatingScore{Score: 89.4, Votes: 81000}) {
		t.Errorf("Trakt afresh: %+v", c.Trakt.Sources)
	}
	if c.Silo["trakt"].Score != 89.4 || c.Silo["metacritic"].Score != 82 || c.Silo["imdb"].Score != 93 || c.Silo["rt_critic"].Score != 89 || c.Silo["rt_audience"].Score != 98 {
		t.Errorf("what Silo gets: %+v", c.Silo)
	}
	m, tr := sites.calls()
	if got := x.Lookup(t.Context(), []badgekit.RatingsLookup{movie}); got[0].Sources["trakt"].Score != 89.4 {
		t.Errorf("after the check, Silo still gets %+v", got[0].Sources)
	}
	if m2, tr2 := sites.calls(); m2 != m || tr2 != tr {
		t.Error("the lookup after a check asked the services again")
	}

	// A title Trakt does not rate: no error, no score.
	none := x.check(t.Context(), badgekit.RatingsLookup{Kind: "movie", IMDb: "tt0000001"})
	if none.Trakt.Error != "" || len(none.Trakt.Sources) != 0 || none.Trakt.Sources == nil || len(none.Silo) != 0 {
		t.Errorf("unrated title: %+v", none)
	}

	// Without a client ID Trakt is not asked, and MDBList's copy is what
	// Silo gets.
	plain := newExtraRatings(&Config{MDBListKey: "mdb-key"}, store)
	p := plain.check(t.Context(), badgekit.RatingsLookup{Kind: "show", TMDB: "1399"})
	if p.Trakt.Asked || !strings.Contains(p.Trakt.Error, "Trakt is not connected") || p.Silo["trakt"].Score != 90 || p.Provider != "tmdb" {
		t.Errorf("without a client ID: %+v", p)
	}

	// A refused client ID is reported, and what was kept still counts.
	refused := newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "wrong"}, store)
	r := refused.check(t.Context(), movie)
	if !strings.Contains(r.Trakt.Error, "refused") || r.Silo["trakt"].Score != 89.4 || !strings.Contains(refused.traktStatus(), "refused") {
		t.Errorf("refused: %+v %q", r, refused.traktStatus())
	}

	for _, c := range []struct {
		kind, id string
		ok       bool
	}{{"movie", "tt0111161", true}, {"show", " 1399 ", true}, {"show", "tmdb:1399", true}, {"movie", "TMDB:278", true},
		{"movie", "tt1", false}, {"episode", "tt0111161", false}, {"movie", "abc", false}, {"movie", "", false}} {
		if _, ok := checkTitle(c.kind, c.id); ok != c.ok {
			t.Errorf("checkTitle(%q, %q) = %v", c.kind, c.id, ok)
		}
	}
}

// The check is for admins, needs extra ratings on, and says what is wrong
// with a title it cannot look up. Each request from Silo is logged.
func TestRatingsCheckRoute(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	h := newHarness(t)
	owner, member := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(member, "friend@x.test")
	one := `{"kind":"movie","id":"tt0111161"}`
	if st, _ := h.do(owner, "POST", "/api/rating-icons/check", one, true); st != http.StatusConflict {
		t.Errorf("without a key: %d", st)
	}
	h.app.ratings = newExtraRatings(&Config{MDBListKey: "mdb-key", TraktClientID: "trakt-id"}, h.app.store)
	if st, _ := h.do(member, "POST", "/api/rating-icons/check", one, true); st != http.StatusForbidden {
		t.Errorf("a member checked: %d", st)
	}
	if st, _ := h.do(owner, "POST", "/api/rating-icons/check", `{"kind":"movie","id":"Shawshank"}`, true); st != http.StatusUnprocessableEntity {
		t.Errorf("a name instead of an ID: %d", st)
	}
	st, got := h.do(owner, "POST", "/api/rating-icons/check", one, true)
	if st != 200 || fmt.Sprint(got["silo"].(map[string]any)["trakt"].(map[string]any)["score"]) != "89.4" {
		t.Fatalf("check: %d %v", st, got)
	}

	old := slog.Default()
	slog.SetDefault(slog.New(newRingHandler(slog.NewTextHandler(io.Discard, nil), siteLogs)))
	defer slog.SetDefault(old)
	_, srv := h.do(owner, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	resp, err := http.Post(link+"/ratings", "application/json", strings.NewReader(`{"items":[{"kind":"movie","imdb":"tt0111161"},{"kind":"movie","imdb":"tt0000001"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var line string
	for _, e := range siteLogs.All() {
		if strings.Contains(e.Msg, "extra ratings: Silo asked") && strings.Contains(e.Msg, "server=Den") {
			line = e.Msg
		}
	}
	for _, want := range []string{"titles=2", "trakt=1", "metacritic=1", "no_scores=1", "failed=0", "mdblist_kept=1", "mdblist_asked=1", "trakt_kept=1", "trakt_asked=1", "trakt_no_score=1"} {
		if !strings.Contains(line, want) {
			t.Errorf("log line lacks %s: %q", want, line)
		}
	}
}

// Answers kept before BadgARR gave Silo IMDb and Rotten Tomatoes lack them,
// so they are not read: the title is looked up once more.
func TestExtraRatingsOldKeptAnswers(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	x := newExtraRatings(&Config{MDBListKey: "mdb-key"}, store)
	x.keep(t.Context(), "extra_ratings", cacheKey("movie", "imdb", "tt0111161"), map[string]badgekit.RatingScore{"metacritic": {Score: 80}})
	got := x.Lookup(t.Context(), []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt0111161"}})
	if m, _ := sites.calls(); m != 1 || got[0].Sources["imdb"].Score != 93 || got[0].Sources["rt_critic"].Score != 89 {
		t.Errorf("old answer read (%d MDBList calls): %+v", m, got[0].Sources)
	}
	x.Lookup(t.Context(), []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt0111161"}})
	if m, _ := sites.calls(); m != 1 {
		t.Errorf("the new answer was not kept: %d MDBList calls", m)
	}
}
