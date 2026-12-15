package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
)

// A Nuvio badge pack (https://nuviobadges.com/json-format.html): groups plus
// filters, where every filter is one badge with a regex that is matched
// against a stream's release name.

type NuvioPack struct {
	Groups  []NuvioGroup  `json:"groups"`
	Filters []NuvioFilter `json:"filters"`
}

type NuvioGroup struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color,omitempty"`
	BorderColor string `json:"borderColor,omitempty"`
}

type NuvioFilter struct {
	ID          string `json:"id"`
	GroupID     string `json:"groupId"`
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	ImageURL    string `json:"imageURL,omitempty"`
	TagColor    string `json:"tagColor,omitempty"`
	BorderColor string `json:"borderColor,omitempty"`
	TextColor   string `json:"textColor,omitempty"`
	TagStyle    string `json:"tagStyle,omitempty"`
	IsEnabled   *bool  `json:"isEnabled,omitempty"`
}

func (f NuvioFilter) Enabled() bool { return f.IsEnabled == nil || *f.IsEnabled }

// ParsePack decodes a Nuvio badge file. A bare list of filters is accepted
// too, since some packs are shared that way.
func ParsePack(data []byte) (*NuvioPack, error) {
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	var pack NuvioPack
	if err := json.Unmarshal(data, &pack); err == nil && len(pack.Filters) > 0 {
		return &pack, nil
	}
	var filters []NuvioFilter
	if err := json.Unmarshal(data, &filters); err == nil && len(filters) > 0 {
		return &NuvioPack{Filters: filters}, nil
	}
	return nil, errors.New("not a Nuvio badge file: expected a JSON object with a \"filters\" list")
}

// compiledPack is a pack with its patterns compiled once.
type compiledPack struct {
	Pack    *NuvioPack
	res     []*regexp2.Regexp
	Broken  []string // ids of badges whose pattern does not compile
	fetched time.Time
}

func compilePack(p *NuvioPack) *compiledPack {
	cp := &compiledPack{Pack: p, res: make([]*regexp2.Regexp, len(p.Filters)), fetched: time.Now()}
	for i, f := range p.Filters {
		if strings.TrimSpace(f.Pattern) == "" {
			continue
		}
		// Nuvio's patterns are Java-style (inline flags, lookarounds);
		// regexp2's default syntax covers them.
		re, err := regexp2.Compile(f.Pattern, regexp2.None)
		if err != nil {
			cp.Broken = append(cp.Broken, f.ID)
			continue
		}
		re.MatchTimeout = 25 * time.Millisecond
		cp.res[i] = re
	}
	return cp
}

// Match lists the indexes of the enabled badges whose pattern matches name,
// in pack order (the order Nuvio shows them).
func (cp *compiledPack) Match(name string) []int {
	out := []int{}
	for i, re := range cp.res {
		if re == nil || !cp.Pack.Filters[i].Enabled() {
			continue
		}
		if ok, err := re.MatchString(name); err == nil && ok {
			out = append(out, i)
		}
	}
	return out
}

// PackCache keeps recently opened packs, compiled, for an hour.
type PackCache struct {
	fetch *Fetcher
	mu    sync.Mutex
	packs map[string]*compiledPack
}

const (
	packMaxAge   = time.Hour
	packMaxBytes = 8 << 20
	packCacheMax = 64
)

func (c *PackCache) Get(ctx context.Context, rawURL string) (*compiledPack, error) {
	u, err := cleanURL(rawURL)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if cp, ok := c.packs[u]; ok && time.Since(cp.fetched) < packMaxAge {
		c.mu.Unlock()
		return cp, nil
	}
	c.mu.Unlock()
	data, err := c.fetch.Get(ctx, u, packMaxBytes)
	if err != nil {
		return nil, err
	}
	p, err := ParsePack(data)
	if err != nil {
		return nil, err
	}
	if len(p.Filters) > 2000 {
		return nil, fmt.Errorf("the pack has %d badges; at most 2000 are supported", len(p.Filters))
	}
	cp := compilePack(p)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.packs == nil {
		c.packs = map[string]*compiledPack{}
	}
	if len(c.packs) >= packCacheMax { // drop the oldest
		var oldK string
		var oldT time.Time
		for k, v := range c.packs {
			if oldK == "" || v.fetched.Before(oldT) {
				oldK, oldT = k, v.fetched
			}
		}
		delete(c.packs, oldK)
	}
	c.packs[u] = cp
	return cp, nil
}
