package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
)

// Pack patterns come from strangers, and a regex can take very long on one
// release name. Each pattern has its own time limit, every request has one
// budget shared by all the patterns it runs, and only a few requests run
// patterns at the same time, so a hostile pack cannot keep the server busy.
const (
	// patternBudget is the total matching time of one request.
	patternBudget = 10 * time.Second
	// patternWait is how long a request waits for a free pattern slot.
	patternWait = 10 * time.Second
)

var (
	errPatternBudget = errors.New("this pack's rules take too long to test: one of its patterns is too complex")
	errPatternsBusy  = errors.New("Badgarr is busy testing other packs; try again in a moment")
)

func init() {
	// regexp2 checks its time limits on a clock that ticks every 100 ms by
	// default, which would let each 25 ms limit run for up to 225 ms.
	regexp2.SetTimeoutCheckPeriod(10 * time.Millisecond)
}

// patternRunner hands out the server's pattern slots.
type patternRunner struct {
	budget, wait time.Duration
	slots        chan struct{}
}

// newPatternRunner leaves one core free for everything else.
func newPatternRunner() *patternRunner {
	return &patternRunner{budget: patternBudget, wait: patternWait, slots: make(chan struct{}, max(1, runtime.NumCPU()-1))}
}

// run calls f in a free slot with a context that ends when the budget is
// spent or the request ends. f must check it before every match.
func (p *patternRunner) run(ctx context.Context, f func(context.Context) error) error {
	t := time.NewTimer(p.wait)
	defer t.Stop()
	select {
	case p.slots <- struct{}{}:
	case <-t.C:
		return errPatternsBusy
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-p.slots }()
	ctx, cancel := context.WithTimeout(ctx, p.budget)
	defer cancel()
	return f(ctx)
}

// matchWithin runs one match unless the request's budget is spent. A match
// that hits its own time limit counts as no match.
func matchWithin(ctx context.Context, re *regexp2.Regexp, s string) (bool, error) {
	if ctx.Err() != nil {
		return false, errPatternBudget
	}
	ok, err := re.MatchString(s)
	return err == nil && ok, nil
}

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

	// rows is BuildMapping's answer for this pack, once one request has
	// worked it out within its budget; it goes when the pack leaves the
	// cache. Only read, never changed, once set.
	mapMu  sync.Mutex
	rows   []Row
	mapped bool
}

// mapping is the pack's mapping, worked out by build (with the caller's
// budget) the first time and kept after that. A failed build is not kept.
func (cp *compiledPack) mapping(build func() ([]Row, error)) ([]Row, error) {
	cp.mapMu.Lock()
	rows, ok := cp.rows, cp.mapped
	cp.mapMu.Unlock()
	if ok {
		return rows, nil
	}
	rows, err := build()
	if err != nil {
		return nil, err
	}
	cp.mapMu.Lock()
	cp.rows, cp.mapped = rows, true
	cp.mapMu.Unlock()
	return rows, nil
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
// in pack order (the order Nuvio shows them). It stops with
// errPatternBudget when ctx ends.
func (cp *compiledPack) Match(ctx context.Context, name string) ([]int, error) {
	out := []int{}
	for i, re := range cp.res {
		if re == nil || !cp.Pack.Filters[i].Enabled() {
			continue
		}
		ok, err := matchWithin(ctx, re, name)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, i)
		}
	}
	return out, nil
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
