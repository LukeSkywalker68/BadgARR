package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// POST /sync/{token}/player: how this server's web player dresses a title
// (badgekit.PlayerLook), for the preview on the plug-in's page in Silo.
func (a *App) syncPlayer(w http.ResponseWriter, r *http.Request) {
	v := a.serverForLimit(w, r, a.ratingsLimit)
	if v == nil {
		return
	}
	var req badgekit.PlayerRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("send the title's age rating, language and countries"))
		return
	}
	out := badgekit.PlayerLook{}
	icons := defaultRatingIcons()
	saved, err := a.store.RatingIcons(r.Context(), v.userID)
	switch {
	case err == nil:
		icons, out.Saved = saved.Icons, true
	case !errors.Is(err, ErrNotFound):
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// The posters' half, the add-on's sites and the apps are not the player's look.
	icons.Drawn, icons.Positions, icons.AddonSites, icons.AppBadges = nil, nil, nil, nil
	if out.Icons, err = json.Marshal(icons); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if icons.TitleBadges != "off" {
		out.Age = titleAgeMark(icons.AgeBoard, req)
	}
	writeJSON(w, http.StatusOK, out)
}

// titleAgeMark is the official mark the web player shows for a title.
func titleAgeMark(board string, t badgekit.PlayerRequest) *badgekit.AgeRatingMark {
	m := newAgeIndex(board).mark(t.Rating, t)
	if m == nil {
		return nil
	}
	name, _, _ := strings.Cut(m.Src, "?")
	f, ok := ageFiles[name]
	if !ok {
		return nil
	}
	return &badgekit.AgeRatingMark{Src: dataURI(f.typ, f.body), Label: m.Label, Title: m.Title, Ratio: m.Ratio, Plate: m.Plate}
}

// ageIndex finds a rating's mark the way the web player script does
// (webplayer.js, ageIndex and ageMark), from the same marks: a change there
// belongs here too (TestAgeIndexMatchesWebPlayer runs both).
type ageIndex struct {
	byKey, homeByKey map[string][]*ageMark // each rating name's marks, one per board, in the boards' order
	languages        map[string][]string   // board -> its titles' languages
	prefixes         []agePrefix           // names that may stand before a rating, the longest first
	nearest          map[string]string
}

type agePrefix struct{ name, board string }

var (
	ageSpaces    = regexp.MustCompile(`\s+`)
	ageSeparator = regexp.MustCompile(`[_/]+`)
	ageAfterName = regexp.MustCompile(`^[\s:-]+`)
)

// ageKey is a rating's name for comparing: no accents, no case, spaces for
// _ and /.
func ageKey(t string) string {
	t = strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36f {
			return -1
		}
		return r
	}, norm.NFD.String(t))
	return ageSpaces.ReplaceAllString(ageSeparator.ReplaceAllString(strings.ToLower(strings.TrimSpace(t)), " "), " ")
}

func newAgeIndex(first string) *ageIndex {
	x := &ageIndex{byKey: map[string][]*ageMark{}, homeByKey: map[string][]*ageMark{}, languages: map[string][]string{}, nearest: map[string]string{}}
	all := ageMarks(first, "")
	boards, _ := all["boards"].([]ageBoardInfo)
	marks, _ := all["marks"].([]ageMark)
	for _, b := range boards {
		for _, l := range b.Languages {
			x.languages[b.ID] = append(x.languages[b.ID], ageKey(l))
		}
		for _, p := range b.Prefixes {
			if p = ageKey(p); p != "" {
				x.prefixes = append(x.prefixes, agePrefix{p, b.ID})
			}
		}
	}
	x.prefixes = append(x.prefixes, agePrefix{"rated", ""}) // "Rated R" names no board
	slices.SortStableFunc(x.prefixes, func(p, q agePrefix) int { return len([]rune(q.name)) - len([]rune(p.name)) })
	add := func(to map[string][]*ageMark, m *ageMark, name string) {
		k := ageKey(name)
		if k != "" && !slices.ContainsFunc(to[k], func(o *ageMark) bool { return o.Board == m.Board }) {
			to[k] = append(to[k], m) // the marks come board by board, in order
		}
	}
	for i := range marks {
		m := &marks[i]
		home := map[string]bool{}
		for _, n := range m.Home {
			home[ageKey(n)] = true
		}
		for _, n := range append([]string{m.Label}, m.Aliases...) {
			if !home[ageKey(n)] {
				add(x.byKey, m, n)
			}
		}
		for _, n := range m.Home {
			add(x.homeByKey, m, n)
		}
		if m.Adult {
			add(x.byKey, m, "@adult")
		}
	}
	for from, to := range ageNearest {
		x.nearest[ageKey(from)] = ageKey(to)
	}
	return x
}

func (x *ageIndex) mark(text string, t badgekit.PlayerRequest) *ageMark {
	k, lang := ageKey(text), ageKey(t.Language)
	if k == "" {
		return nil
	}
	countries := make([]string, len(t.Countries))
	for i, c := range t.Countries {
		if countries[i] = ageKey(c); countries[i] == "uk" {
			countries[i] = "gb"
		}
	}
	speaks := func(m *ageMark) bool { return lang != "" && slices.Contains(x.languages[m.Board], lang) }
	var marks []*ageMark
	for _, m := range x.homeByKey[k] {
		if slices.Contains(countries, m.Board) || speaks(m) {
			marks = append(marks, m)
		}
	}
	if len(marks) == 0 {
		marks = x.byKey[k]
	}
	for _, p := range x.prefixes {
		if len(marks) > 0 {
			break
		}
		rest, ok := strings.CutPrefix(k, p.name)
		if !ok || rest == "" {
			continue
		}
		// A separator after the name, or a number right after it ("FSK16").
		last := p.name[len(p.name)-1]
		if !ageAfterName.MatchString(rest) && !(rest[0] >= '0' && rest[0] <= '9' && last >= 'a' && last <= 'z') {
			continue
		}
		for _, m := range x.byKey[ageAfterName.ReplaceAllString(rest, "")] {
			if p.board == "" || m.Board == p.board {
				marks = append(marks, m)
			}
		}
	}
	if len(marks) == 0 {
		// No board has this rating for the title: its nearest common one, once.
		near := x.nearest[k]
		if _, chain := x.nearest[near]; near == "" || chain {
			return nil
		}
		return x.mark(near, t)
	}
	for _, c := range countries {
		for _, m := range marks {
			if m.Board == c {
				return m
			}
		}
	}
	if i := slices.IndexFunc(marks, speaks); i >= 0 {
		return marks[i]
	}
	return marks[0]
}
