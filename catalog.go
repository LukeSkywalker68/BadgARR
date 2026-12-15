package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	nuvioSite     = "https://nuviobadges.com/"
	catalogMaxAge = time.Hour
)

// CatalogPack is one pack listed on nuviobadges.com. The site publishes
// data/packs.js (window.NUVIO_PACKS = {...}); each pack's JSON and images
// stay on its creator's own host, and Badgarr links to them there.
type CatalogPack struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Creator    string   `json:"creator"`
	CreatorURL string   `json:"creatorUrl,omitempty"`
	Collection string   `json:"collection"`
	URL        string   `json:"url"`
	Note       string   `json:"note,omitempty"`
	Background string   `json:"bg,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Animated   bool     `json:"animated,omitempty"`
	Badges     int      `json:"badges"`
	GroupNames []string `json:"groupNames,omitempty"`
	Groups     int      `json:"groups,omitempty"`
	Popularity float64  `json:"popularity,omitempty"`
	Preview    []struct {
		Name  string `json:"n"`
		Image string `json:"i"`
	} `json:"preview,omitempty"`
}

type Catalog struct {
	GeneratedAt string         `json:"generatedAt"`
	Packs       []CatalogPack  `json:"packs"`
	Collections []catalogGroup `json:"collections"`
	FetchedAt   time.Time      `json:"fetchedAt"`
}

type catalogGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type CatalogCache struct {
	fetch *Fetcher
	mu    sync.Mutex
	cur   *Catalog
}

var packsScript = regexp.MustCompile(`src="(data/packs\.js[^"]*)"`)

// Get returns the pack list, cached for an hour. On a failed refresh the
// last good list is kept.
func (c *CatalogCache) Get(ctx context.Context, refresh bool) (*Catalog, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && c.cur != nil && time.Since(c.cur.FetchedAt) < catalogMaxAge {
		return c.cur, nil
	}
	scriptURL := nuvioSite + "data/packs.js"
	if home, err := c.fetch.Get(ctx, nuvioSite, 2<<20); err == nil {
		if m := packsScript.FindSubmatch(home); m != nil {
			scriptURL = nuvioSite + string(m[1])
		}
	}
	data, err := c.fetch.Get(ctx, scriptURL, 16<<20)
	if err == nil {
		var cat *Catalog
		if cat, err = parsePacksScript(data); err == nil {
			cat.FetchedAt = time.Now()
			c.cur = cat
			return cat, nil
		}
	}
	if c.cur != nil {
		return c.cur, nil
	}
	return nil, fmt.Errorf("cannot load the pack list from nuviobadges.com: %w", err)
}

// Has says whether a pack address is listed in the catalog.
func (c *CatalogCache) Has(ctx context.Context, packURL string) bool {
	cat, err := c.Get(ctx, false)
	if err != nil {
		return false
	}
	for _, p := range cat.Packs {
		if p.URL == packURL {
			return true
		}
	}
	return false
}

// parsePacksScript reads "window.NUVIO_PACKS = {...};".
func parsePacksScript(data []byte) (*Catalog, error) {
	s := string(data)
	start, end := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("the nuviobadges.com pack list has an unexpected format")
	}
	var cat Catalog
	if err := json.Unmarshal([]byte(s[start:end+1]), &cat); err != nil {
		return nil, fmt.Errorf("reading the nuviobadges.com pack list: %w", err)
	}
	for i := range cat.Packs {
		if len(cat.Packs[i].Preview) > 14 {
			cat.Packs[i].Preview = cat.Packs[i].Preview[:14]
		}
	}
	return &cat, nil
}
