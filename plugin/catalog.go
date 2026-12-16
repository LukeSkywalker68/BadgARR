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

// CatalogPack is one pack listed on nuviobadges.com. The site generates
// data/packs.js (window.NUVIO_PACKS = {...}) from the packs it indexes; each
// pack's JSON stays on its creator's own host.
type CatalogPack struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Creator    string   `json:"creator"`
	Collection string   `json:"collection"`
	URL        string   `json:"url"`
	Note       string   `json:"note,omitempty"`
	Background string   `json:"bg,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Animated   bool     `json:"animated,omitempty"`
	Badges     int      `json:"badges"`
	GroupNames []string `json:"groupNames,omitempty"`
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
	Source      string         `json:"source"`
}

type catalogGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	catalogMu    sync.Mutex
	catalogCache *Catalog
	packsScript  = regexp.MustCompile(`src="(data/packs\.js[^"]*)"`)
)

// LoadCatalog returns the nuviobadges.com pack list, cached for an hour.
func LoadCatalog(ctx context.Context, refresh bool) (*Catalog, error) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if !refresh && catalogCache != nil && time.Since(catalogCache.FetchedAt) < catalogMaxAge {
		return catalogCache, nil
	}
	scriptURL := nuvioSite + "data/packs.js"
	if home, err := fetchURL(ctx, nuvioSite, 2<<20); err == nil {
		if m := packsScript.FindSubmatch(home); m != nil {
			scriptURL = nuvioSite + string(m[1])
		}
	}
	data, err := fetchURL(ctx, scriptURL, 16<<20)
	if err != nil {
		if catalogCache != nil {
			return catalogCache, nil
		}
		return nil, fmt.Errorf("cannot load the pack list from nuviobadges.com: %w", err)
	}
	cat, err := parsePacksScript(data)
	if err != nil {
		if catalogCache != nil {
			return catalogCache, nil
		}
		return nil, err
	}
	cat.FetchedAt = time.Now()
	cat.Source = scriptURL
	catalogCache = cat
	return cat, nil
}

// parsePacksScript reads "window.NUVIO_PACKS = {...};".
func parsePacksScript(data []byte) (*Catalog, error) {
	s := string(data)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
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
