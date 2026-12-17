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
	site  string // nuvioSite; another address in tests

	mu      sync.Mutex
	cur     *Catalog
	running chan struct{} // closed when the refresh under way ends; nil when none
	retryAt time.Time     // after a failed refresh, no new try before this
	lastErr error         // why the last refresh failed
}

const (
	// catalogRetry: after a failed refresh the last good list is served
	// this long before nuviobadges.com is asked again.
	catalogRetry = 5 * time.Minute
	// catalogFirstRetry is the same wait while there is no list at all yet.
	catalogFirstRetry = 30 * time.Second
	// catalogFetchTime bounds one refresh (the page and the pack list).
	catalogFetchTime = 45 * time.Second
)

var packsScript = regexp.MustCompile(`src="(data/packs\.js[^"]*)"`)

// Get returns the pack list, cached for an hour. One refresh runs at a time,
// in the background: while it runs, and for catalogRetry after it failed,
// callers get the last good list without waiting. Only a caller with no
// list yet, or an admin forcing a refresh, waits for it.
func (c *CatalogCache) Get(ctx context.Context, refresh bool) (*Catalog, error) {
	c.mu.Lock()
	cur := c.cur
	if !refresh && cur != nil && time.Since(cur.FetchedAt) < catalogMaxAge {
		c.mu.Unlock()
		return cur, nil
	}
	if !refresh && c.running == nil && time.Now().Before(c.retryAt) {
		err := c.lastErr
		c.mu.Unlock()
		if cur != nil {
			return cur, nil
		}
		return nil, err
	}
	done := c.running
	if done == nil {
		done = make(chan struct{})
		c.running = done
		go c.refresh(done)
	}
	c.mu.Unlock()
	if cur != nil && !refresh {
		return cur, nil
	}
	select {
	case <-done:
	case <-ctx.Done():
		if cur != nil {
			return cur, nil
		}
		return nil, fmt.Errorf("cannot load the pack list from nuviobadges.com: %w", ctx.Err())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur == nil {
		return nil, c.lastErr
	}
	return c.cur, nil
}

// refresh downloads the pack list and publishes it, or records the failure.
func (c *CatalogCache) refresh(done chan struct{}) {
	ctx, cancel := context.WithTimeout(context.Background(), catalogFetchTime)
	defer cancel()
	cat, err := c.download(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.cur, c.retryAt, c.lastErr = cat, time.Time{}, nil
	} else {
		wait := catalogRetry
		if c.cur == nil {
			wait = catalogFirstRetry
		}
		c.retryAt = time.Now().Add(wait)
		c.lastErr = fmt.Errorf("cannot load the pack list from nuviobadges.com: %w", err)
	}
	c.running = nil
	close(done)
}

func (c *CatalogCache) download(ctx context.Context) (*Catalog, error) {
	site := c.site
	if site == "" {
		site = nuvioSite
	}
	scriptURL := site + "data/packs.js"
	if home, err := c.fetch.Get(ctx, site, 2<<20); err == nil {
		if m := packsScript.FindSubmatch(home); m != nil {
			scriptURL = site + string(m[1])
		}
	}
	data, err := c.fetch.Get(ctx, scriptURL, 16<<20)
	if err != nil {
		return nil, err
	}
	cat, err := parsePacksScript(data)
	if err != nil {
		return nil, err
	}
	cat.FetchedAt = time.Now()
	return cat, nil
}

// Has says whether any of the pack addresses is listed in the catalog.
func (c *CatalogCache) Has(ctx context.Context, packURLs ...string) bool {
	cat, err := c.Get(ctx, false)
	if err != nil {
		return false
	}
	for _, p := range cat.Packs {
		for _, u := range packURLs {
			if p.URL == u {
				return true
			}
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
