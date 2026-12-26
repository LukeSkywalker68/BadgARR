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

func TestScorePageURLs(t *testing.T) {
	const rt, mc = "https://www.rottentomatoes.com/", "https://www.metacritic.com/"
	for name, want := range map[string]string{
		"/m/the_cat_in_the_hat": rt + "m/the_cat_in_the_hat", "m/heat_1995": rt + "m/heat_1995", "/tv/from/": rt + "tv/from",
		"https://www.rottentomatoes.com/m/heat_1995": rt + "m/heat_1995",
		"": "", "/m/": "", "heat_1995": "", "/m/../x": "", "/m/a/b": "", "/celebrity/x": "", "https://evil.example/m/x": "", "//evil.example/m/x": "", "/m/x?y": "",
	} {
		if got := rtURL(name); got != want {
			t.Errorf("rtURL(%q) = %q, want %q", name, got, want)
		}
	}
	for _, c := range []struct{ name, kind, want string }{
		{"/the-cat-in-the-hat-2026", "movie", mc + "movie/the-cat-in-the-hat-2026/"},
		{"/from", "show", mc + "tv/from/"},
		{"1917", "movie", mc + "movie/1917/"},
		{"movie/heat", "", mc + "movie/heat/"},
		{"/tv/from/", "movie", mc + "tv/from/"},
		{"https://www.metacritic.com/movie/heat/", "movie", mc + "movie/heat/"},
		{"/heat", "", ""}, {"", "movie", ""}, {"/movie/", "movie", ""}, {"tv", "show", ""}, {"../x", "movie", ""}, {"a/b", "movie", ""}, {"https://evil.example/heat", "movie", ""}, {"x\"><script>", "movie", ""},
	} {
		if got := metacriticURL(c.name, c.kind); got != c.want {
			t.Errorf("metacriticURL(%q, %q) = %q, want %q", c.name, c.kind, got, c.want)
		}
	}
}

// A score opens the title's own page: as MDBList named it with the score,
// else as Wikidata does, else MDBList is asked for that title.
func TestMDBListPages(t *testing.T) {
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
			if id == "tt2321555" {
				items = append(items, `{"ids":{"imdb":"tt2321555","tmdb":2},"ratings":[{"source":"tomatoes","value":49,"score":49,"url":"/m/the_cat_in_the_hat"},{"source":"popcorn","value":87,"score":87,"url":null},{"source":"metacritic","value":47,"score":47,"url":"/the-cat-in-the-hat-2026"}]}`)
			}
			page := map[string]string{"tt0113277": `"heat-1995"`, "tt0111161": `"/reviews/great-movie-shawshank"`, "tt0000404": `null`, "tt0000405": `42`, "tt0000406": `"../../evil"`}[id]
			if page != "" {
				items = append(items, `{"ids":{"imdb":"`+id+`","tmdb":1},"ratings":[{"source":"imdb","value":8,"score":80,"url":42},{"source":"rogerebert","value":3.5,"score":null,"url":`+page+`}]}`)
			}
		}
		_, _ = io.WriteString(w, "["+strings.Join(items, ",")+"]")
	}))
	defer mdb.Close()
	var wikiDown atomic.Bool
	wiki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wikiDown.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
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
	check("kept with the score", "tt0113277&kind=movie&want=ebert", at+"heat-1995", day, 0)
	check("no Roger Ebert score", "tt0111161", "", "no-store", 0)
	check("an odd kind", "tt0111161&kind=person&want=ebert", "", "no-store", 0)
	check("Wikidata's", "tt0068646&kind=movie&want=ebert", at+"the-godfather-1972", day, 0)
	check("asked for", "tt0111161&kind=movie&want=ebert", at+"great-movie-shawshank", day, 1)
	check("asked for once", "tt0111161&kind=movie&want=ebert", at+"great-movie-shawshank", day, 0)
	for _, id := range []string{"tt0000404", "tt0000405", "tt0000406", "tt0000407"} {
		check("no page", id+"&kind=movie&want=ebert", "", "no-store", 1)
		check("no page, once", id+"&kind=movie&want=ebert", "", "no-store", 0)
	}

	// MDBList down: a search for now, and asked again later.
	down.Store(true)
	check("down", "tt0111161&kind=show&want=ebert", "", "no-store", 1)
	down.Store(false)
	// The day's share is spent: MDBList's limit is left for the scores.
	x.pagesMu.Lock()
	x.pagesAsks = pagesAsksADay
	x.pagesMu.Unlock()
	check("share spent", "tt0111161&kind=show&want=ebert", "", "no-store", 0)
	x.pagesMu.Lock()
	x.pagesDay = "2026-01-01"
	x.pagesMu.Unlock()
	check("a new day", "tt0111161&kind=show&want=ebert", at+"great-movie-shawshank", day, 1)

	// MDBList lets answers be kept for 7 days.
	if _, err := h.app.store.db.ExecContext(t.Context(), `UPDATE extra_ratings SET fetched_at = ?`, time.Now().Add(-8*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	check("last week's", "tt0113277&kind=movie&want=ebert", at+"heat-1995", day, 1)

	// Rotten Tomatoes and Metacritic, also while Wikidata refuses BadgARR:
	// one question for a title, then from its own store.
	wikiDown.Store(true)
	h.app.pages = newPageLookup()
	const pages = `{"rt":"https://www.rottentomatoes.com/m/the_cat_in_the_hat","metacritic":"https://www.metacritic.com/movie/the-cat-in-the-hat-2026/"}`
	for i, asks := range []int64{1, 0} {
		before := asked.Load()
		resp, body := getPage(t, proxy.URL+proxyPagesPath+"?imdb=tt2321555&kind=movie&want=rt,metacritic", false)
		if strings.TrimSpace(body) != pages || resp.Header.Get("Cache-Control") != day || asked.Load()-before != asks {
			t.Errorf("pages, time %d: %s %q, asked %d times", i+1, body, resp.Header.Get("Cache-Control"), asked.Load()-before)
		}
	}
	// Named with the scores: nothing more is asked, and not of Wikidata.
	if _, err := h.app.store.db.ExecContext(t.Context(), `DELETE FROM extra_ratings`); err != nil {
		t.Fatal(err)
	}
	h.app.pages = newPageLookup()
	if res := x.Lookup(t.Context(), []badgekit.RatingsLookup{{Kind: "movie", IMDb: "tt2321555"}}); res[0].Sources["metacritic"].Score != 47 || res[0].Sources["rt_audience"].Score != 87 {
		t.Fatalf("scores: %+v", res[0])
	}
	before := asked.Load()
	if _, body := getPage(t, proxy.URL+proxyPagesPath+"?imdb=tt2321555&kind=movie&want=rt,metacritic,ebert", false); strings.TrimSpace(body) != pages || asked.Load() != before {
		t.Errorf("named with the scores: %s, asked %d times", body, asked.Load()-before)
	}
	if h.app.pages.paused.IsZero() {
		t.Error("Wikidata was not asked for the review MDBList does not name")
	}
	h.app.pages = newPageLookup()
	if getPage(t, proxy.URL+proxyPagesPath+"?imdb=tt2321555&kind=movie&want=rt,metacritic", false); !h.app.pages.paused.IsZero() {
		t.Error("Wikidata was asked for pages MDBList names")
	}
}
