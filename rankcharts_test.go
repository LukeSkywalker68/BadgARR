package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCharts is MDBList's official lists: moviemeter counts from 1, popular
// from 0, as the real ones do.
type fakeCharts struct {
	mu    sync.Mutex
	asked []string
	mode  string // "", "quota", "down" or "odd"
}

func (f *fakeCharts) set(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
}

func (f *fakeCharts) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func (f *fakeCharts) serve(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path+" "+q.Get("mediatype"))
		mode := f.mode
		f.mu.Unlock()
		switch {
		case q.Get("apikey") != "mdb-key" || q.Get("limit") != "100":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case mode == "quota":
			w.Header().Set("Retry-After", "7200")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		case mode == "down":
			w.WriteHeader(http.StatusBadGateway)
			return
		case mode == "odd":
			_, _ = io.WriteString(w, `[]`)
			return
		}
		_, _ = io.WriteString(w, map[string]string{
			"/lists/official/moviemeter/items movie":                 `{"movies":[{"id":949,"imdb_id":"tt0113277","rank":13,"rank_change":-4},{"id":278,"imdb_id":"tt0111161","rank":1,"rank_change":23},{"id":5,"imdb_id":"tt0000005","rank":101}],"shows":[]}`,
			"/lists/official/moviemeter/items show":                  `{"movies":[],"shows":[{"id":1398,"imdb_id":"tt0141842","rank":2,"rank_change":null}]}`,
			"/lists/official/justwatch-streaming-charts/items movie": `{"movies":[{"id":949,"imdb_id":"tt0113277","rank":28,"rank_change":-2}],"shows":[]}`,
			"/lists/official/justwatch-streaming-charts/items show":  `{"movies":[],"shows":[]}`,
			"/lists/official/popular/items movie":                    `{"movies":[{"id":278,"imdb_id":"tt0111161","rank":0,"rank_change":0},{"id":949,"imdb_id":"<b>","rank":5,"rank_change":2}],"shows":[]}`,
			"/lists/official/popular/items show":                     `{"movies":[],"shows":[{"id":1399,"imdb_id":"tt0944947"}]}`,
		}[r.URL.Path+" "+q.Get("mediatype")])
	}))
	t.Cleanup(srv.Close)
	old := mdblistAPI
	mdblistAPI = srv.URL
	t.Cleanup(func() { mdblistAPI = old })
}

func TestRankCharts(t *testing.T) {
	f := &fakeCharts{}
	f.serve(t)
	x := newExtraRatings(&Config{MDBListKey: "mdb-key"}, nil)
	both := []string{"popular", "voted", "streaming", "no such chart"}
	// Several pages at once: MDBList is asked once for each list.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { x.rankCharts(t.Context(), both) })
	}
	wg.Wait()
	got := x.rankCharts(t.Context(), both)
	if n := f.count(); n != 6 || len(got) != 3 {
		t.Fatalf("asked %d times (%v), got %v", n, f.asked, got)
	}
	for _, c := range []struct {
		chart, kind, id string
		want            titleRank
	}{
		{"popular", "movie", "tt0113277", titleRank{13, -4}},
		{"popular", "movie", "949", titleRank{13, -4}},
		{"popular", "movie", "tt0111161", titleRank{1, 23}},
		{"popular", "show", "tt0141842", titleRank{2, 0}},
		{"popular", "movie", "tt0000005", titleRank{}}, // beyond the top 100
		{"streaming", "movie", "tt0113277", titleRank{28, -2}},
		{"voted", "movie", "tt0111161", titleRank{1, 0}},
		{"voted", "movie", "949", titleRank{6, 2}},
		{"voted", "movie", "<b>", titleRank{}},
		{"voted", "show", "tt0944947", titleRank{1, 0}}, // no rank: its place in the list
	} {
		if r := got[c.chart][c.kind][c.id]; r != c.want {
			t.Errorf("%s %s %s = %v, want %v", c.chart, c.kind, c.id, r, c.want)
		}
	}

	// A chart due again that MDBList does not give stays as it was, and
	// MDBList is left alone for a while.
	c := x.charts["popular"]
	due := func() {
		c.mu.Lock()
		c.next = time.Now().Add(-time.Second)
		c.mu.Unlock()
	}
	for _, mode := range []string{"down", "odd"} {
		f.set(mode)
		due()
		before := f.count()
		for range 2 {
			if r := x.rankCharts(t.Context(), both[:1])["popular"]["movie"]["tt0113277"]; r != (titleRank{13, -4}) {
				t.Errorf("%s: the older chart is gone: %v", mode, r)
			}
		}
		if n := f.count() - before; n != 1 {
			t.Errorf("%s: asked %d times", mode, n)
		}
	}
	// A spent limit: not asked again before MDBList says.
	f.set("quota")
	due()
	x.rankCharts(t.Context(), both[:1])
	if wait := time.Until(c.next); wait < 110*time.Minute {
		t.Errorf("after a spent limit it asks again in %v", wait)
	}
	// MDBList lets answers be kept for 7 days.
	c.mu.Lock()
	c.at = time.Now().Add(-8 * 24 * time.Hour)
	c.mu.Unlock()
	if r := x.rankCharts(t.Context(), both[:1]); len(r) != 0 {
		t.Errorf("a chart of last week: %v", r)
	}
}

// The Silo proxy gives the web player the charts and review pages the saved
// look shows, and never the MDBList key.
func TestProxyRanksAndPages(t *testing.T) {
	h := newHarness(t)
	f := &fakeCharts{}
	f.serve(t)
	wd := &fakeWikidata{}
	wd.serve(t)
	h.app.ratings = newExtraRatings(&Config{MDBListKey: "mdb-key"}, h.app.store)
	silo := httptest.NewServer(http.NotFoundHandler())
	defer silo.Close()
	h.app.cfg.SiloURL, _ = url.Parse(silo.URL)
	proxy := httptest.NewServer(h.app.SiloProxy())
	defer proxy.Close()
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	pages := proxy.URL + proxyPagesPath + "?imdb="

	// Nothing saved: nothing asked.
	if _, body := getPage(t, proxy.URL+proxyRanksPath, false); strings.TrimSpace(body) != "{}" {
		t.Errorf("before a save: %s", body)
	}
	if _, body := getPage(t, pages+"tt0113277", false); strings.TrimSpace(body) != "{}" {
		t.Errorf("pages before a save: %s", body)
	}
	save := func(icons string) {
		t.Helper()
		if st, got := h.do(owner, "PUT", "/api/rating-icons", `{"icons":`+icons+`}`, true); st != 200 {
			t.Fatalf("save: %d %v", st, got)
		}
	}
	save(`{"look":"row","popularRank":true,"votedRank":true}`)
	resp, body := getPage(t, proxy.URL+proxyRanksPath, false)
	_, js := getPage(t, proxy.URL+proxySettingsPath, false)
	if strings.TrimSpace(body) != "{}" || resp.Header.Get("Cache-Control") != "no-store" || strings.Contains(js, proxyRanksPath) || strings.Contains(js, proxyPagesPath) {
		t.Errorf("Silo's own row: %v %s", resp.Header, body)
	}
	if n := f.count() + wd.count(); n != 0 {
		t.Errorf("asked %d times for nothing", n)
	}

	save(`{"look":"reception","popularRank":true,"votedRank":true}`)
	resp, body = getPage(t, proxy.URL+proxyRanksPath, false)
	var got map[string]rankChart
	if err := json.Unmarshal([]byte(body), &got); err != nil || got["popular"]["movie"]["tt0113277"] != (titleRank{13, -4}) || got["voted"]["movie"]["949"] != (titleRank{6, 2}) {
		t.Errorf("both charts: %v %s", err, body)
	}
	_, js = getPage(t, proxy.URL+proxySettingsPath, false)
	if resp.Header.Get("Cache-Control") != "private, max-age=3600" || !strings.Contains(js, `"ranks":"`+proxyRanksPath+`?show=popular,voted"`) || !strings.Contains(js, `"pages":"`+proxyPagesPath+`"`) ||
		strings.Contains(js+body, "mdb-key") {
		t.Errorf("headers or script: %v", resp.Header)
	}
	save(`{"look":"reception","streamingRank":true}`)
	if _, body = getPage(t, proxy.URL+proxyRanksPath, false); strings.TrimSpace(body) != `{"streaming":{"movie":{"949":[28,-2],"tt0113277":[28,-2]},"show":{}}}` {
		t.Errorf("streaming only: %s", body)
	}
	save(`{"look":"reception","votedRank":true}`)
	if _, body = getPage(t, proxy.URL+proxyRanksPath, false); strings.Contains(body, `"popular"`) || !strings.Contains(body, `"voted"`) {
		t.Errorf("most voted only: %s", body)
	}

	// The title's own pages, once from Wikidata.
	for range 2 {
		resp, body = getPage(t, pages+"tt0113277", false)
		if strings.TrimSpace(body) != `{"rt":"https://www.rottentomatoes.com/m/heat_1995","metacritic":"https://www.metacritic.com/movie/heat/"}` || resp.Header.Get("Cache-Control") != "private, max-age=86400" {
			t.Errorf("pages: %v %s", resp.Header, body)
		}
	}
	if n := wd.count(); n != 1 {
		t.Errorf("Wikidata asked %d times", n)
	}
	// Names that are no page names, and IDs that are none.
	if _, body = getPage(t, pages+"tt0000666", false); strings.TrimSpace(body) != "{}" {
		t.Errorf("odd page names: %s", body)
	}
	if resp, _ = getPage(t, pages+url.QueryEscape(`tt1" . ?x ?y ?z`), false); resp.StatusCode != http.StatusBadRequest || wd.count() != 2 {
		t.Errorf("no IMDb ID: %d", resp.StatusCode)
	}
	// Wikidata down: no pages, and it is left alone for the time it asks.
	for _, id := range []string{"tt0000503", "tt0111161"} {
		if _, body = getPage(t, pages+id, false); strings.TrimSpace(body) != "{}" {
			t.Errorf("while down: %s", body)
		}
	}
	if n := wd.count(); n != 3 || time.Until(h.app.pages.paused) < 50*time.Minute {
		t.Errorf("asked %d times, paused until %v", n, h.app.pages.paused)
	}
	if _, body = getPage(t, pages+"tt0113277", false); !strings.Contains(body, "heat_1995") {
		t.Errorf("a kept title while Wikidata is down: %s", body)
	}
}

// fakeWikidata answers the query service's questions about three titles.
type fakeWikidata struct {
	mu sync.Mutex
	n  int
}

func (f *fakeWikidata) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.n
}

func (f *fakeWikidata) serve(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.n++
		f.mu.Unlock()
		q := r.URL.Query().Get("query")
		answer := func(rt, mc string) {
			b, _ := json.Marshal(map[string]any{"results": map[string]any{"bindings": []any{map[string]any{"rt": map[string]string{"value": rt}, "mc": map[string]string{"value": mc}}}}})
			_, _ = w.Write(b)
		}
		switch {
		case strings.Contains(q, `"tt0113277"`):
			answer("m/heat_1995", "movie/heat")
		case strings.Contains(q, `"tt0000666"`):
			answer("../../evil", "movie/x?y=//evil.example")
		default:
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	t.Cleanup(srv.Close)
	old := wikidataAPI
	wikidataAPI = srv.URL
	t.Cleanup(func() { wikidataAPI = old })
}
