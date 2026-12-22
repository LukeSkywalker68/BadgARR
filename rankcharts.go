package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Rank charts: a title's place on IMDb's popularity chart ("#13 Popular",
// with the places it moved), on JustWatch's streaming charts ("#28
// Streaming") and among MDBList's most voted, for the web player's Reception
// look. All are official MDBList lists, asked with the MDBList key the extra
// ratings use and kept in memory; the web player gets the ranks only, from
// the Silo proxy, never the key.

// rankLists are the charts by the name the web player knows them by, and
// MDBList's name for the list. "popular" is the one MDBList describes as
// "powered by recent vote movement". (MDBList's /justwatch/streaming-charts
// is the live chart of one country, but ends at 20 titles.)
var rankLists = map[string]string{"popular": "moviemeter", "streaming": "justwatch-streaming-charts", "voted": "popular"}

const (
	rankChartSize  = 100            // MDBList's charts are about this long
	rankChartFor   = 12 * time.Hour // MDBList renews them a few times a day
	rankChartRetry = 30 * time.Minute
)

// titleRank is a title's place and how many places it climbed (negative:
// fell) since the chart before.
type titleRank [2]int

// rankChart is one chart: "movie" and "show", then the title's IMDb and
// TMDB IDs, as Silo may have either.
type rankChart map[string]map[string]titleRank

type chartCache struct {
	asking sync.Mutex // held while MDBList is asked
	mu     sync.Mutex
	chart  rankChart
	at     time.Time // when chart was fetched
	next   time.Time // when to ask again
}

func (c *chartCache) now() (chart rankChart, due bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) > ratingsCacheFor {
		c.chart = nil
	}
	return c.chart, !time.Now().Before(c.next)
}

func (c *chartCache) set(chart rankChart, next time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if chart != nil {
		c.chart, c.at = chart, time.Now()
	}
	c.next = next
}

// rankCharts answers the named charts (rankLists); one MDBList did not give
// is missing.
func (x *extraRatings) rankCharts(ctx context.Context, names []string) map[string]rankChart {
	out := map[string]rankChart{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, name := range names {
		if rankLists[name] == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c := x.rankChart(ctx, name); c != nil {
				mu.Lock()
				out[name] = c
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out
}

// rankChart is one chart, from memory while it is fresh. One request asks
// MDBList; the others get the older chart meanwhile, or wait for the first.
func (x *extraRatings) rankChart(ctx context.Context, name string) rankChart {
	x.chartsMu.Lock()
	c := x.charts[name]
	if c == nil {
		c = &chartCache{}
		if x.charts == nil {
			x.charts = map[string]*chartCache{}
		}
		x.charts[name] = c
	}
	x.chartsMu.Unlock()

	chart, due := c.now()
	if !due {
		return chart
	}
	if chart == nil {
		c.asking.Lock()
	} else if !c.asking.TryLock() {
		return chart
	}
	defer c.asking.Unlock()
	if chart, due = c.now(); !due {
		return chart
	}
	// Not cut short when the page that asked is closed: the next one needs it too.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	fresh, err := x.fetchChart(ctx, rankLists[name])
	if err != nil {
		next := time.Now().Add(rankChartRetry)
		if until := x.blocked(); until.After(next) {
			next = until
		}
		c.set(nil, next)
		slog.Warn("rank charts: no answer; asking again later", "chart", name, "err", err)
		return chart
	}
	c.set(fresh, time.Now().Add(rankChartFor))
	return fresh
}

// fetchChart asks MDBList for an official list's movies and shows.
func (x *extraRatings) fetchChart(ctx context.Context, slug string) (rankChart, error) {
	out := rankChart{}
	for _, kind := range []string{"movie", "show"} {
		endpoint := mdblistAPI + "/lists/official/" + slug + "/items?mediatype=" + kind + "&limit=" + strconv.Itoa(rankChartSize) + "&apikey=" + url.QueryEscape(x.key)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, errors.New("bad address") // without the address, which holds the key
		}
		data, err := x.askMDBList(req)
		if err != nil {
			return nil, err
		}
		var list struct {
			Movies []chartItem `json:"movies"`
			Shows  []chartItem `json:"shows"`
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, &ratingsError{"", "MDBList's chart could not be read"}
		}
		if kind == "movie" {
			out[kind] = ranksOf(list.Movies)
		} else {
			out[kind] = ranksOf(list.Shows)
		}
	}
	return out, nil
}

// chartItem is the part of an official list's title used here.
type chartItem struct {
	TMDB   json.RawMessage `json:"id"` // a number
	IMDb   string          `json:"imdb_id"`
	Rank   *int            `json:"rank"`
	Change *int            `json:"rank_change"`
}

// ranksOf numbers a chart's titles. Some of MDBList's lists count from 0.
func ranksOf(items []chartItem) map[string]titleRank {
	first := 1
	for _, it := range items {
		if it.Rank != nil && *it.Rank == 0 {
			first = 0
		}
	}
	out := map[string]titleRank{}
	for i, it := range items {
		r := titleRank{i + 1}
		if it.Rank != nil {
			r[0] = *it.Rank + 1 - first
		}
		if it.Change != nil {
			r[1] = *it.Change
		}
		if r[0] < 1 || r[0] > rankChartSize {
			continue
		}
		if imdbIDPattern.MatchString(it.IMDb) {
			out[it.IMDb] = r
		}
		if id := strings.Trim(string(it.TMDB), `"`); tmdbIDPattern.MatchString(id) {
			out[id] = r
		}
	}
	return out
}

// rankNames are the charts the saved rating icons show: Reception only.
func (ri RatingIcons) rankNames() []string {
	var out []string
	if ri.Look == "reception" {
		if ri.PopularRank {
			out = append(out, "popular")
		}
		if ri.StreamingRank {
			out = append(out, "streaming")
		}
		if ri.VotedRank {
			out = append(out, "voted")
		}
	}
	return out
}

// GET /__badgarr/ranks.json (proxy): the charts the web player shows.
func (a *App) proxyRanks(w http.ResponseWriter, r *http.Request) {
	out, keep := map[string]rankChart{}, "no-store"
	saved, err := a.store.OwnerRatingIcons(r.Context())
	if err != nil && !errors.Is(err, ErrNotFound) {
		slog.Warn("silo proxy: rating icons", "err", err)
		writeError(w, http.StatusInternalServerError, errors.New("BadgARR could not read the rating icons"))
		return
	}
	if saved != nil {
		if names := saved.Icons.rankNames(); len(names) > 0 {
			if x := a.ratingsLookup(r.Context()); x != nil && x.key != "" {
				if out = x.rankCharts(r.Context(), names); len(out) == len(names) {
					keep = "private, max-age=3600"
				}
			}
		}
	}
	writeKeptJSON(w, out, keep)
}

// writeKeptJSON answers JSON the browser may keep (keep is its
// Cache-Control); writeJSON's answers are never kept.
func writeKeptJSON(w http.ResponseWriter, v any, keep string) {
	b, err := json.Marshal(v)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", keep)
	_, _ = w.Write(b)
}
