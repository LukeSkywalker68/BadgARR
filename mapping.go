package main

// Mapping of Nuvio badges to Silo poster-badge values. Copied from the
// Badgarr Silo plug-in (nuvio.go) so both sides map packs the same way.

import (
	"context"
	"fmt"
	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/dlclark/regexp2"
)

// Mapping status values shown in the UI.
const (
	StatusMapped     = "mapped"     // assigned to one or more Silo values
	StatusSuperseded = "superseded" // matched, but a more specific badge won
	StatusUnmapped   = "unmapped"   // no Silo value matches (streaming service, language, ...)
	StatusTextOnly   = "text-only"  // no image: Silo draws its own text badge
	StatusDisabled   = "disabled"   // isEnabled false in the pack
)

// Row is one Nuvio badge and what the plugin proposes to do with it.
type Row struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Group      string   `json:"group"`
	ImageURL   string   `json:"imageURL"`
	Status     string   `json:"status"`
	Targets    []string `json:"targets"`    // proposed target ids (badge|key)
	Candidates []string `json:"candidates"` // every target the badge's regex matched
	Note       string   `json:"note,omitempty"`
	// Plate is the badge's own plate colours in the pack.
	Plate *badgekit.Plate `json:"plate,omitempty"`
}

type filterInfo struct {
	index   int
	filter  NuvioFilter
	matches map[string]bool // regex hits (non-combined targets only)
	comboOK map[string]bool // combined targets matched by a dedicated combined badge
	names   map[string]bool // name alias hits
	regexOK bool
}

const sampleTemplate = "Some.Movie.2024.%s-GRP"

// matchSample runs a Nuvio pattern (Java-style regex: lookarounds, inline
// flags) against one synthetic release name. It stops with errPatternBudget
// when ctx ends.
func matchSample(ctx context.Context, re *regexp2.Regexp, token string) (bool, error) {
	if re == nil {
		return false, nil
	}
	for _, s := range []string{fmt.Sprintf(sampleTemplate, token), "Some Movie 2024 " + strings.ReplaceAll(token, ".", " ") + " GRP"} {
		ok, err := matchWithin(ctx, re, s)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

func compilePattern(pattern string) *regexp2.Regexp {
	if strings.TrimSpace(pattern) == "" {
		return nil
	}
	// Java's (?U) and possessive quantifiers are rare in packs; regexp2's
	// default (.NET) syntax covers the rest, including lookbehind.
	re, err := regexp2.Compile(pattern, regexp2.None)
	if err != nil {
		return nil
	}
	re.MatchTimeout = 50 * time.Millisecond
	return re
}

func normalizeName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// BuildMapping proposes a Silo target for every badge in pack. For each Silo
// value it picks the most specific Nuvio badge whose regex matches that
// value's sample release names (fewest other matches first, then a matching
// name, then pack order). Badges whose regex cannot run fall back to name
// matching. All pattern matching shares ctx: when it ends, BuildMapping
// stops and answers errPatternBudget.
func BuildMapping(ctx context.Context, pack *NuvioPack) ([]Row, error) {
	groupNames := map[string]string{}
	for _, g := range pack.Groups {
		groupNames[g.ID] = g.Name
	}

	infos := make([]*filterInfo, 0, len(pack.Filters))
	rows := make([]Row, len(pack.Filters))
	for i, f := range pack.Filters {
		group := groupNames[f.GroupID]
		if group == "" {
			group = f.GroupID
		}
		rows[i] = Row{ID: f.ID, Name: f.Name, Group: group, ImageURL: strings.TrimSpace(f.ImageURL), Targets: []string{}, Candidates: []string{}}
		if f.TagColor != "" || f.BorderColor != "" || f.TagStyle != "" {
			rows[i].Plate = &badgekit.Plate{Fill: f.TagColor, Border: f.BorderColor, Style: f.TagStyle}
		}
		if rows[i].ImageURL == "" {
			rows[i].Status = StatusTextOnly
			continue
		}
		if f.IsEnabled != nil && !*f.IsEnabled {
			rows[i].Status = StatusDisabled
			continue
		}
		info := &filterInfo{index: i, filter: f, matches: map[string]bool{}, comboOK: map[string]bool{}, names: map[string]bool{}}
		re := compilePattern(f.Pattern)
		info.regexOK = re != nil
		name := normalizeName(f.Name)
		for _, tg := range Targets {
			for _, a := range targetAliases(tg) {
				if name == a || (tg.RequireName && strings.Contains(name, a)) {
					info.names[tg.ID()] = true
				}
			}
			if len(tg.Parts) > 0 || (tg.RequireName && !info.names[tg.ID()]) {
				continue
			}
			for _, s := range tg.Samples {
				ok, err := matchSample(ctx, re, s)
				if err != nil {
					return nil, err
				}
				if ok {
					info.matches[tg.ID()] = true
					break
				}
			}
		}
		// A combined badge (e.g. "DV HDR10") matches the combined sample but
		// neither part on its own.
		for _, tg := range Targets {
			if len(tg.Parts) == 0 {
				continue
			}
			hit := false
			for _, s := range tg.Samples {
				ok, err := matchSample(ctx, re, s)
				if err != nil {
					return nil, err
				}
				if ok {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
			partHit := false
			for _, p := range tg.Parts {
				if info.matches[tg.Badge+"|"+p] {
					partHit = true
				}
			}
			if !partHit {
				info.comboOK[tg.ID()] = true
			}
		}
		infos = append(infos, info)
		rows[i].Status = StatusUnmapped
	}

	chosen := map[string]*filterInfo{}
	for _, tg := range Targets {
		if len(tg.Parts) > 0 {
			continue
		}
		var best *filterInfo
		better := func(a, b *filterInfo) bool { // is a better than b for tg
			if b == nil {
				return true
			}
			la, lb := len(a.matches), len(b.matches)
			if la != lb {
				return la < lb
			}
			na, nb := a.names[tg.ID()], b.names[tg.ID()]
			if na != nb {
				return na
			}
			return a.index < b.index
		}
		for _, info := range infos {
			if info.matches[tg.ID()] && better(info, best) {
				best = info
			}
		}
		if best == nil {
			// Name fallback: only badges whose regex did not match anything
			// else (or could not run) may claim a value by name.
			for _, info := range infos {
				if info.names[tg.ID()] && len(info.matches) == 0 && better(info, best) {
					best = info
				}
			}
		}
		if best != nil {
			chosen[tg.ID()] = best
		}
	}
	for _, tg := range Targets {
		if len(tg.Parts) == 0 {
			continue
		}
		var best *filterInfo
		for _, info := range infos {
			if info.comboOK[tg.ID()] || (info.names[tg.ID()] && len(info.matches) == 0) {
				if best == nil || info.index < best.index {
					best = info
				}
			}
		}
		if best != nil {
			chosen[tg.ID()] = best
		}
		// Otherwise the apply step reuses the first part's image.
	}

	for _, info := range infos {
		row := &rows[info.index]
		for id := range info.matches {
			row.Candidates = append(row.Candidates, id)
		}
		for id := range info.comboOK {
			row.Candidates = append(row.Candidates, id)
		}
		for id := range info.names {
			if !info.matches[id] && !info.comboOK[id] {
				row.Candidates = append(row.Candidates, id)
			}
		}
		sort.Strings(row.Candidates)
	}
	for _, tg := range Targets {
		if info, ok := chosen[tg.ID()]; ok {
			rows[info.index].Targets = append(rows[info.index].Targets, tg.ID())
		}
	}
	for _, info := range infos {
		row := &rows[info.index]
		switch {
		case len(row.Targets) > 0:
			row.Status = StatusMapped
			if !info.regexOK {
				row.Note = "matched by name; the badge's regex could not be read"
			}
		case len(row.Candidates) > 0:
			row.Status = StatusSuperseded
			row.Note = "a more specific badge in this pack covers the same value"
		default:
			row.Status = StatusUnmapped
		}
	}
	return rows, nil
}

// targetAliases are the normalized badge names that mean tg. A combined
// value ("DV HDR10") has no aliases of its own, so its name is used: a
// badge called "DV HDR10" whose regex cannot run still finds it by name.
func targetAliases(tg Target) []string {
	if len(tg.Aliases) == 0 && len(tg.Parts) > 0 {
		return []string{normalizeName(tg.Key)}
	}
	return tg.Aliases
}

// ---------- library values (studios and networks)

// platformAliases are other names a service goes by in TMDB's networks and
// companies, by normalized pack badge name.
var platformAliases = map[string][]string{
	"primevideo":       {"amazonprimevideo", "amazon", "amazonvideo"},
	"appletv+":         {"appletv"},
	"max":              {"hbo"},
	"hbomax":           {"hbo"},
	"paramount+":       {"paramountplus"},
	"peacock":          {"peacockpremium"},
	"discovery+":       {"discoveryplus"},
	"youtube":          {"youtubepremium", "youtubered"},
	"freevee":          {"amazonfreevee", "imdbtv"},
	"jiohotstar":       {"hotstar", "disney+hotstar"},
	"criterionchannel": {"thecriterionchannel"},
	"rakutentv":        {"rakuten"},
	"plutotv":          {"pluto"},
}

// packNames are the normalized names a pack badge stands for: its name
// without "(Logo)" and the like, each of "Max / HBO Max", and their aliases.
func packNames(name string) []string {
	if i := strings.LastIndex(name, "("); i > 0 && strings.HasSuffix(strings.TrimSpace(name), ")") {
		name = name[:i]
	}
	var out []string
	for _, part := range strings.Split(name, "/") {
		if n := normalizeName(part); n != "" {
			out = append(out, n)
			out = append(out, platformAliases[n]...)
		}
	}
	return out
}

// MatchLibrary links a pack's badges to the studios and networks of the
// user's libraries by name, which a release name's pattern cannot do: a
// "Netflix" badge goes on the Network value Netflix. An enabled badge the
// pack's patterns left without a value takes the value (the first one for
// each value); a badge the pack turns off is offered for it. rows is not
// changed: the cached mapping serves everyone.
func MatchLibrary(rows []Row, lib map[string][]badgekit.LibraryValue) []Row {
	byName := map[string][]string{} // normalized value -> target ids
	for _, badge := range []string{"network", "studio"} {
		for _, v := range lib[badge] {
			n := normalizeName(v.Key)
			byName[n] = append(byName[n], badge+"|"+v.Key)
		}
	}
	if len(byName) == 0 {
		return rows
	}
	out := make([]Row, len(rows))
	taken := map[string]bool{}
	for i, row := range rows {
		out[i] = row
		if row.ImageURL == "" || (row.Status != StatusUnmapped && row.Status != StatusDisabled) {
			continue
		}
		var ids []string
		seen := map[string]bool{}
		for _, n := range packNames(row.Name) {
			for _, id := range byName[n] {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 0 {
			continue
		}
		out[i].Candidates = append(append([]string{}, row.Candidates...), ids...)
		if row.Status != StatusUnmapped {
			continue
		}
		targets := append([]string{}, row.Targets...)
		for _, id := range ids {
			if !taken[id] {
				taken[id] = true
				targets = append(targets, id)
			}
		}
		if len(targets) > 0 {
			out[i].Targets, out[i].Status, out[i].Note = targets, StatusMapped, "matched by name to your library's "+strings.SplitN(targets[0], "|", 2)[0]
		}
	}
	return out
}
