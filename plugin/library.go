package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Library values: the most common age ratings, languages, studios and
// networks on this server's titles go to BadgARR with the poster samples,
// so its profile page lists the server's own studios and networks for their
// badges. Silo counts them itself (searchCatalogFacet with no search text
// gives the most common values). A studio or network also gets the TMDB ID
// of a recent title that has it first, as Silo's badge shows the first one;
// BadgARR finds the company's logo through it.

const (
	libraryValues = badgekit.MaxValueImages // values asked per badge
	libraryPages  = 5                       // catalog pages read for TMDB IDs
	libraryPage   = 100
)

// libraryFacets are the open badges and the facet and media type Silo
// counts them by.
var libraryFacets = []struct{ badge, facet, kind string }{
	{"content_rating", "content_rating", "video"},
	{"original_language", "original_language", "video"},
	{"studio", "studio", "movie"},
	{"network", "network", "series"},
}

// facetValues are a facet's most common values with their title counts.
func (c *SiloClient) facetValues(ctx context.Context, facet, kind string) ([]badgekit.LibraryValue, error) {
	q := url.Values{"facet": {facet}, "type": {kind}, "limit": {strconv.Itoa(libraryValues)}}
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/catalog/filters/search?"+q.Encode(), nil, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	var out struct {
		Values []struct {
			Value string `json:"value"`
			Count int    `json:"count"`
		} `json:"values"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	vals := make([]badgekit.LibraryValue, 0, len(out.Values))
	for _, v := range out.Values {
		if badgekit.ValidOpenKey(v.Value) && v.Count > 0 {
			vals = append(vals, badgekit.LibraryValue{Key: v.Value, Count: v.Count})
		}
	}
	return vals, nil
}

// CollectLibrary reads the library values. A badge Silo gives no values
// for (an older Silo, an empty library) is left out.
func CollectLibrary(ctx context.Context, c *SiloClient) map[string][]badgekit.LibraryValue {
	out := map[string][]badgekit.LibraryValue{}
	for _, f := range libraryFacets {
		if ctx.Err() != nil {
			break
		}
		if vals, err := c.facetValues(ctx, f.facet, f.kind); err == nil && len(vals) > 0 {
			out[f.badge] = vals
		}
	}
	c.exampleIDs(ctx, "movie", out["studio"])
	c.exampleIDs(ctx, "series", out["network"])
	return out
}

// exampleIDs gives each value the TMDB ID of the newest title of kind that
// has it first, from the newest few hundred titles.
func (c *SiloClient) exampleIDs(ctx context.Context, kind string, vals []badgekit.LibraryValue) {
	want := map[string]int{}
	for i, v := range vals {
		want[v.Key] = i
	}
	cursor := ""
	for page := 0; page < libraryPages && len(want) > 0 && ctx.Err() == nil; page++ {
		q := url.Values{"type": {kind}, "sort": {"-added_at"}, "limit": {strconv.Itoa(libraryPage)}, "image_size": {"small"}, "skip_total": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/catalog?"+q.Encode(), nil, "", nil)
		if err != nil || resp.StatusCode != http.StatusOK {
			return
		}
		var pg struct {
			Items []struct {
				Studios  []string `json:"studios"`
				Networks []string `json:"networks"`
				TMDB     string   `json:"tmdb_id"`
			} `json:"items"`
			Page struct {
				Next    string `json:"next_cursor"`
				HasMore bool   `json:"has_more"`
			} `json:"page"`
		}
		if json.Unmarshal(data, &pg) != nil {
			return
		}
		for _, it := range pg.Items {
			names := it.Studios
			if kind == "series" {
				names = it.Networks
			}
			if len(names) == 0 || it.TMDB == "" {
				continue
			}
			if i, ok := want[names[0]]; ok {
				vals[i].TMDB = it.TMDB
				delete(want, names[0])
			}
		}
		if !pg.Page.HasMore || pg.Page.Next == "" {
			return
		}
		cursor = pg.Page.Next
	}
}
