package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

func TestEbertURL(t *testing.T) {
	const at = "https://www.rogerebert.com/reviews/"
	for name, want := range map[string]string{
		"resident-evil-zach-cregger-movie-review-2026": at + "resident-evil-zach-cregger-movie-review-2026",
		"/reviews/heat-1995":                           at + "heat-1995",
		"reviews/great-movie-heat-1995/":               at + "great-movie-heat-1995",
		"https://www.rogerebert.com/reviews/heat-1995": at + "heat-1995",
		"": "", "/reviews/": "", "..": "", "../../evil": "", "a/b": "", "x?y=1": "", "x\"><script>": "",
		"https://evil.example/reviews/heat-1995": "", "//evil.example": "", "javascript:alert(1)": "",
	} {
		if got := ebertURL(name); got != want {
			t.Errorf("ebertURL(%q) = %q, want %q", name, got, want)
		}
	}
}

// A Roger Ebert score opens the review itself: as MDBList named it with the
// score, else as Wikidata does, else MDBList is asked for that title.
func TestEbertReviews(t *testing.T) {
	h := newHarness(t)
	var asked atomic.Int64
	var down atomic.Bool
	mdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var body struct{ IDs []string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		var items []string
		for _, id := range body.IDs {
			page := map[string]string{"tt0113277": `"heat-1995"`, "tt0111161": `"/reviews/great-movie-shawshank"`, "tt0000404": `null`, "tt0000405": `42`, "tt0000406": `"../../evil"`}[id]
			if page != "" {
				items = append(items, `{"ids":{"imdb":"`+id+`","tmdb":1},"ratings":[{"source":"imdb","value":8,"score":80,"url":42},{"source":"rogerebert","value":3.5,"score":null,"url":`+page+`}]}`)
			}
		}
		_, _ = io.WriteString(w, "["+strings.Join(items, ",")+"]")
	}))
	defer mdb.Close()
	wiki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		re := ""
		if strings.Contains(r.URL.Query().Get("query"), `"tt0068646"`) {
			re = `"re":{"value":"the-godfather-1972"}`
		}
		_, _ = io.WriteString(w, `{"results":{"bindings":[{`+re+`}]}}`)
	}))
	defer wiki.Close()
	oldMDB, oldWiki := mdblistAPI, wikidataAPI
	mdblistAPI, wikidataAPI = mdb.URL, wiki.URL
	defer func() { mdblistAPI, wikidataAPI = oldMDB, oldWiki }()
	x := newExtraRatings(&Config{MDBListKey: "mdb-key"}, h.app.store)
	h.app.ratings = x
	silo := httptest.NewServer(http.NotFoundHandler())
	defer silo.Close()
	h.app.cfg.SiloURL, _ = url.Parse(silo.URL)
	proxy := httptest.NewServer(h.app.SiloProxy())
	defer proxy.Close()
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	if st, got := h.do(owner, "PUT", "/api/rating-icons", `{"icons":{"look":"reception"}}`, true); st != 200 {
		t.Fatalf("save: %d %v", st, got)
	}

	// Silo's own question: the scores stay whole (a page can be a number),
	// and the review is kept with them.
	res := x.Lookup(t.Context(), []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt0113277"}})
	if res[0].Error != "" || res[0].Sources["rogerebert"].Score != 87.5 || res[0].Sources["imdb"].Score != 80 {
		t.Fatalf("scores: %+v", res[0])
	}

	check := func(name, query, want, keep string, asks int64) {
		t.Helper()
		before := asked.Load()
		resp, body := getPage(t, proxy.URL+proxyPagesPath+"?imdb="+query, false)
		var got reviewPages
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.Ebert != want {
			t.Errorf("%s: %s (%v), want %q", name, body, err, want)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != keep {
			t.Errorf("%s: Cache-Control %q, want %q", name, cc, keep)
		}
		if n := asked.Load() - before; n != asks {
			t.Errorf("%s: MDBList asked %d times, want %d", name, n, asks)
		}
	}
	const at, day = "https://www.rogerebert.com/reviews/", "private, max-age=86400"
	check("kept with the score", "tt0113277&ebert=movie", at+"heat-1995", day, 0)
	check("no Roger Ebert score", "tt0111161", "", "no-store", 0)
	check("an odd kind", "tt0111161&ebert=person", "", "no-store", 0)
	check("Wikidata's", "tt0068646&ebert=movie", at+"the-godfather-1972", day, 0)
	check("asked for", "tt0111161&ebert=movie", at+"great-movie-shawshank", day, 1)
	check("asked for once", "tt0111161&ebert=movie", at+"great-movie-shawshank", day, 0)
	for _, id := range []string{"tt0000404", "tt0000405", "tt0000406", "tt0000407"} {
		check("no page", id+"&ebert=movie", "", "no-store", 1)
		check("no page, once", id+"&ebert=movie", "", "no-store", 0)
	}

	// MDBList down: a search for now, and asked again later.
	down.Store(true)
	check("down", "tt0111161&ebert=show", "", "no-store", 1)
	down.Store(false)
	// The day's share is spent: MDBList's limit is left for the scores.
	x.reviewMu.Lock()
	x.reviewAsks = reviewAsksADay
	x.reviewMu.Unlock()
	check("share spent", "tt0111161&ebert=show", "", "no-store", 0)
	x.reviewMu.Lock()
	x.reviewDay = "2026-01-01"
	x.reviewMu.Unlock()
	check("a new day", "tt0111161&ebert=show", at+"great-movie-shawshank", day, 1)

	// MDBList lets answers be kept for 7 days.
	if _, err := h.app.store.db.ExecContext(t.Context(), `UPDATE extra_ratings SET fetched_at = ?`, time.Now().Add(-8*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	check("last week's", "tt0113277&ebert=movie", at+"heat-1995", day, 1)
}
