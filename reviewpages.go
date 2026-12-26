package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Review pages: a title's own pages on Rotten Tomatoes, Metacritic and
// RogerEbert.com, for the links on the web player's Reception look. None of
// them has an address by IMDb ID, and guessed page names open the wrong
// title for remakes, so they come from MDBList, which names the pages its
// scores are from (mdblistpages.go), and, where it names none, from Wikidata,
// which lists them by IMDb ID (public domain data, no key). BadgARR asks
// Wikidata once per title and keeps the answer in memory. A title without a
// page keeps the link to the site's search.

const (
	pagesFor     = 30 * 24 * time.Hour
	noPagesFor   = 24 * time.Hour // a new title gets its pages there within days
	pagesPause   = 5 * time.Minute
	maxPagesKept = 5000
)

// wikidataAPI is Wikidata's query service (a var for tests).
var wikidataAPI = "https://query.wikidata.org/sparql"

// The page names Wikidata (P1258, P1712 and P6932) and MDBList have: only
// these shapes go in a link. MDBList's are paths ("/m/heat_1995"), without
// the kind for Metacritic ("/heat").
var (
	rtPage         = regexp.MustCompile(`^(?:https?://(?:www\.)?rottentomatoes\.com)?/?((?:m|tv)/[A-Za-z0-9_-]{1,150})/?$`)
	metacriticPage = regexp.MustCompile(`^(?:https?://(?:www\.)?metacritic\.com)?/?(?:(movie|tv)/)?([a-z0-9!+_-]{1,150})/?$`)
	ebertReview    = regexp.MustCompile(`^(?:https?://(?:www\.)?rogerebert\.com)?/?(?:reviews/)?([A-Za-z0-9][A-Za-z0-9._~-]{1,200})/?$`)
)

// rtURL is the address of a named Rotten Tomatoes page, "" when the name is
// none.
func rtURL(name string) string {
	m := rtPage.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	return "https://www.rottentomatoes.com/" + m[1]
}

// metacriticURL is the address of a named Metacritic page; kind (movie or
// show) is for a name without its own, "" when there must be one.
func metacriticURL(name, kind string) string {
	m := metacriticPage.FindStringSubmatch(name)
	if m == nil || m[2] == "movie" || m[2] == "tv" {
		return ""
	}
	part := m[1]
	if part == "" {
		part = map[string]string{"movie": "movie", "show": "tv"}[kind]
	}
	if part == "" {
		return ""
	}
	return "https://www.metacritic.com/" + part + "/" + m[2] + "/"
}

// ebertURL is the address of a named review by Roger Ebert, "" when the name
// is none.
func ebertURL(name string) string {
	m := ebertReview.FindStringSubmatch(name)
	if m == nil || m[1] == "reviews" {
		return ""
	}
	return "https://www.rogerebert.com/reviews/" + m[1]
}

// reviewPages are a title's pages; "" where there is none.
type reviewPages struct {
	RT         string `json:"rt,omitempty"`
	Metacritic string `json:"metacritic,omitempty"`
	Ebert      string `json:"ebert,omitempty"`
}

// or fills the pages p lacks from others.
func (p reviewPages) or(others reviewPages) reviewPages {
	return reviewPages{cmp.Or(p.RT, others.RT), cmp.Or(p.Metacritic, others.Metacritic), cmp.Or(p.Ebert, others.Ebert)}
}

// lacks says whether one of the sites asked for has no page.
func (p reviewPages) lacks(sites []string) bool {
	have := map[string]string{"rt": p.RT, "metacritic": p.Metacritic, "ebert": p.Ebert}
	return slices.ContainsFunc(sites, func(site string) bool {
		page, known := have[site]
		return known && page == ""
	})
}

type keptPages struct {
	pages reviewPages
	until time.Time
}

// pageLookup asks Wikidata, one title at a time.
type pageLookup struct {
	http   *http.Client
	asking sync.Mutex

	mu     sync.Mutex
	kept   map[string]keptPages
	paused time.Time // Wikidata is not asked until then
}

func newPageLookup() *pageLookup {
	return &pageLookup{http: &http.Client{Timeout: 8 * time.Second}, kept: map[string]keptPages{}}
}

// have is a kept answer; ok also when Wikidata may not be asked now.
func (p *pageLookup) have(imdb string) (pages reviewPages, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if k, found := p.kept[imdb]; found && time.Now().Before(k.until) {
		return k.pages, true
	}
	return reviewPages{}, time.Now().Before(p.paused)
}

func (p *pageLookup) lookup(ctx context.Context, imdb string) reviewPages {
	if pages, ok := p.have(imdb); ok {
		return pages
	}
	p.asking.Lock()
	defer p.asking.Unlock()
	if pages, ok := p.have(imdb); ok || ctx.Err() != nil {
		return pages
	}
	pages, wait, err := p.ask(ctx, imdb)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			p.paused = time.Now().Add(max(wait, pagesPause))
			slog.Warn("review pages: Wikidata did not answer; the links open a search for now", "err", err)
		}
		return reviewPages{}
	}
	if len(p.kept) >= maxPagesKept {
		p.kept = map[string]keptPages{}
	}
	keep := pagesFor
	if pages.RT == "" || pages.Metacritic == "" {
		keep = noPagesFor
	}
	p.kept[imdb] = keptPages{pages, time.Now().Add(keep)}
	return pages
}

// ask gets a title's pages from Wikidata; wait is how long it asks to be
// left alone. imdb is an ID imdbIDPattern takes, so it is safe in the query.
func (p *pageLookup) ask(ctx context.Context, imdb string) (pages reviewPages, wait time.Duration, err error) {
	query := `SELECT ?rt ?mc ?re WHERE { ?t wdt:P345 "` + imdb + `" . OPTIONAL { ?t wdt:P1258 ?rt } OPTIONAL { ?t wdt:P1712 ?mc } OPTIONAL { ?t wdt:P6932 ?re } } LIMIT 20`
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wikidataAPI+"?query="+url.QueryEscape(query), nil)
	if err != nil {
		return pages, 0, err
	}
	req.Header.Set("Accept", "application/sparql-results+json")
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := p.http.Do(req)
	if err != nil {
		return pages, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = min(time.Duration(s)*time.Second, 24*time.Hour)
		}
		return pages, wait, errors.New("it answered " + resp.Status)
	}
	var out struct {
		Results struct {
			Bindings []struct {
				RT, MC, RE struct{ Value string }
			} `json:"bindings"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return pages, 0, errors.New("its answer could not be read")
	}
	for _, b := range out.Results.Bindings {
		pages = pages.or(reviewPages{rtURL(b.RT.Value), metacriticURL(b.MC.Value, ""), ebertURL(b.RE.Value)})
	}
	return pages, 0, nil
}

// GET /__badgarr/pages.json?imdb=tt…&kind=movie&want=rt,metacritic,ebert
// (proxy): a title's review pages, for the Reception look. kind is movie or
// show; want names the sites the title has a score from.
func (a *App) proxyPages(w http.ResponseWriter, r *http.Request) {
	imdb := r.URL.Query().Get("imdb")
	if !imdbIDPattern.MatchString(imdb) {
		writeError(w, http.StatusBadRequest, errors.New("send an IMDb ID"))
		return
	}
	if !a.pagesLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many requests; try again in a few minutes"))
		return
	}
	saved, err := a.store.OwnerRatingIcons(r.Context())
	if err != nil || saved.Icons.Look != "reception" {
		writeJSON(w, http.StatusOK, reviewPages{})
		return
	}
	want := []string{"rt", "metacritic"}
	if sites := r.URL.Query().Get("want"); sites != "" {
		want = strings.Split(sites, ",")
	}
	var x *extraRatings
	kind := r.URL.Query().Get("kind")
	if kind == "movie" || kind == "show" {
		x = a.ratingsLookup(r.Context())
	}
	var pages reviewPages
	sure, named := true, false
	if x != nil {
		pages, named = x.namedPages(r.Context(), kind, imdb)
	}
	if pages.lacks(want) {
		pages = pages.or(a.pages.lookup(r.Context(), imdb))
	}
	if x != nil && !named && pages.lacks(want) {
		var asked reviewPages
		asked, sure = x.askPages(r.Context(), kind, imdb)
		pages = asked.or(pages)
	}
	keep := "no-store"
	if sure && pages != (reviewPages{}) {
		keep = "private, max-age=86400"
	}
	writeKeptJSON(w, pages, keep)
}
