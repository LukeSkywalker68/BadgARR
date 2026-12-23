package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"github.com/LukeSkywalker68/BadgARR/internal/titlelogo"
)

// What the badges below a title's logo in Silo's apps show (applogo.go draws
// them and hands them over). The choices are the web player's: the same
// scores, icons and rules (webplayer.js), and the images the user's profile
// gives Silo's poster badges. A change there belongs here too.

// The badges to choose from, in the order the apps show them: the title's
// facts, its scores and its places on the charts.
var (
	appFacts  = []string{"year", "age", "episodes", "resolution", "hdr", "audio", "audio_channels", "video_codec", "container", "release_type", "edition", "studio"}
	appScores = []string{"imdb", "tmdb", "rt_critic", "rt_audience", "metacritic", "letterboxd", "trakt", "rogerebert", "tvdb"}
	appRanks  = []string{"popular", "streaming", "voted"}
)

// appMore are the badges that are off to start with.
var appMore = []string{"audio", "audio_channels", "video_codec", "container", "release_type", "edition", "tvdb", "voted"}

func allAppBadges() []string { return slices.Concat(appFacts, appScores, appRanks) }

func defaultAppBadges() []string {
	return slices.DeleteFunc(allAppBadges(), func(b string) bool { return slices.Contains(appMore, b) })
}

// checkAppBadges puts the badges chosen in the apps' order, each once; nil
// (settings from before there was a choice) is the ones to start with.
func checkAppBadges(chosen []string) ([]string, error) {
	if chosen == nil {
		return defaultAppBadges(), nil
	}
	all := allAppBadges()
	for _, b := range chosen {
		if !slices.Contains(all, b) {
			return nil, fmt.Errorf("unknown badge %q for Silo's apps", b)
		}
	}
	return slices.DeleteFunc(all, func(b string) bool { return !slices.Contains(chosen, b) }), nil
}

// siloTitle is the part of a title's details in Silo the badges need.
type siloTitle struct {
	Type         string          `json:"type"`
	Title        string          `json:"title"`
	LogoURL      string          `json:"logo_url"`
	IMDb         string          `json:"imdb_id"`
	TMDB         json.RawMessage `json:"tmdb_id"` // text or a number
	Year         float64         `json:"year"`
	FirstAired   string          `json:"first_air_date"`
	LastAired    string          `json:"last_air_date"`
	Episodes     float64         `json:"episode_count"`
	Rating       string          `json:"content_rating"`
	Language     string          `json:"original_language"`
	Countries    []string        `json:"countries"`
	Studios      []string        `json:"studios"`
	Networks     []string        `json:"networks"`
	Overlay      siloOverlay     `json:"overlay_summary"`
	Versions     []siloVersion   `json:"versions"`
	Ratings      []siloScore     `json:"ratings"`
	RatingValues []siloScore     `json:"rating_sources"`
}

type siloOverlay struct {
	Resolution  string `json:"resolution"`
	HDR         string `json:"hdr"`
	Audio       string `json:"audio"`
	Channels    string `json:"audio_channels"`
	Codec       string `json:"video_codec"`
	Container   string `json:"container"`
	ReleaseType string `json:"release_type"`
	Edition     string `json:"edition"`
}

type siloScore struct {
	Source string  `json:"source"`
	Score  float64 `json:"score"` // of 100
	Votes  float64 `json:"votes"`
}

func (t *siloTitle) tv() bool { return t.Type == "series" }

// parseSiloTitle reads a title's details. A field of another kind than
// expected is left empty.
func parseSiloTitle(body []byte) (*siloTitle, error) {
	var t siloTitle
	var kind *json.UnmarshalTypeError
	if err := json.Unmarshal(body, &t); err != nil && !errors.As(err, &kind) {
		return nil, err
	}
	return &t, nil
}

// overlayDoc is Silo's poster badge settings (an overlay document): each
// badge's switch and the image of each of its values.
type overlayDoc struct {
	items map[string]overlayEntry
	known map[string]bool // the image library's; nil: not told
}

type overlayEntry struct {
	Enabled     bool           `json:"enabled"`
	ValueImages map[string]any `json:"valueImages"`
}

// parseOverlayDoc reads a document, stored as JSON text or as an object.
func parseOverlayDoc(raw json.RawMessage) *overlayDoc {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var doc struct {
		Items map[string]json.RawMessage `json:"items"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Items == nil {
		return nil
	}
	out := &overlayDoc{items: map[string]overlayEntry{}}
	for id, raw := range doc.Items {
		var e overlayEntry
		if json.Unmarshal(raw, &e) == nil && e.ValueImages != nil {
			out.items[id] = e
		}
	}
	return out
}

// overlayRef is a name in Silo's image library.
var overlayRef = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,127}$`)

// image is the image a badge has for a value: "" for none.
func (d *overlayDoc) image(badge, value string) string {
	if d == nil || value == "" {
		return ""
	}
	images := d.items[badge].ValueImages
	ref, ok := images[value].(string)
	if !ok {
		keys := make([]string, 0, len(images))
		for k := range images {
			if strings.EqualFold(k, value) {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		if len(keys) > 0 {
			ref, _ = images[keys[0]].(string)
		}
	}
	if !overlayRef.MatchString(ref) || d.known != nil && !d.known[ref] {
		return ""
	}
	return ref
}

func (d *overlayDoc) on(badge string) bool { return d != nil && d.items[badge].Enabled }

// appBadge is a badge to draw: what it says, and where its picture is
// ("silo:" a poster badge image, "mark:" an age rating mark, "own:" BadgARR's,
// or an address). Other is the picture to use when that one can't be had.
type appBadge struct {
	ID, Pic, Other   string
	Size, Ratio      float64
	Plate            bool
	Name, Text, Note string
	Box              color.NRGBA
	Chip             string
}

type appRow struct {
	Badges []appBadge
	Gap    float64
	Last   bool
	Spill  bool
}

// mustSeeDir is where Metacritic has its award badges.
const mustSeeDir = "https://www.metacritic.com/a/neutron/nodev4/images/logos/badge/"

const (
	mdblistIcon   = "https://mdblist.com/static/mdblist.png"
	justwatchIcon = "https://mdblist.com/static/justwatch.png"
)

// ownPictures are BadgARR's own icons ("own:").
var ownPictures = map[string][]byte{
	"rogerebert-up": ebertUp, "rogerebert-down": ebertDown, "rogerebert-mdblist-up": ebertAltUp, "rogerebert-mdblist-down": ebertAltDown,
}

// appRows are the rows below a title's logo: its facts, its main scores, and
// the other scores with its places on the charts.
func appRows(ri RatingIcons, t *siloTitle, doc *overlayDoc, charts map[string]rankChart) []appRow {
	facts := appFactBadges(ri, t, doc)
	scores := appScoreBadges(ri, t)
	first := min(len(scores), 5)
	rows := []appRow{
		{Badges: facts, Gap: 0.36, Last: len(facts) > 0 && facts[len(facts)-1].ID == "studio"},
		{Badges: scores[:first], Gap: 0.5, Spill: true},
		{Badges: append(slices.Clone(scores[first:]), appRankBadges(ri, t, charts)...), Gap: 0.5, Spill: true},
	}
	return slices.DeleteFunc(rows, func(r appRow) bool { return len(r.Badges) == 0 })
}

func (ri RatingIcons) appShows(badge string) bool { return slices.Contains(ri.AppBadges, badge) }

func appFactBadges(ri RatingIcons, t *siloTitle, doc *overlayDoc) []appBadge {
	var out []appBadge
	if y := t.years(); y != "" && ri.appShows("year") {
		out = append(out, appBadge{ID: "year", Chip: titlelogo.ChipYear, Text: y})
	}
	if ri.appShows("age") {
		// The official mark, else the profile's image, else Silo's own text.
		if m := ageIndexFor(ri.AgeBoard).mark(t.Rating, badgekit.PlayerRequest{Rating: t.Rating, Language: t.Language, Countries: t.Countries}); m != nil {
			name, _, _ := strings.Cut(m.Src, "?")
			b := appBadge{ID: "age", Pic: "mark:" + name, Plate: m.Plate}
			if m.Ratio >= 0.3 && m.Ratio <= 6 {
				b.Ratio = m.Ratio
			}
			out = append(out, b)
		} else if ref := doc.image("content_rating", strings.TrimSpace(t.Rating)); ref != "" && doc.on("content_rating") {
			out = append(out, appBadge{ID: "age", Pic: "silo:" + ref})
		}
	}
	if n := int(t.Episodes); t.tv() && n > 0 && ri.appShows("episodes") {
		word := " EPISODES"
		if n == 1 {
			word = " EPISODE"
		}
		out = append(out, appBadge{ID: "episodes", Chip: titlelogo.ChipEpisodes, Text: strconv.Itoa(n) + word})
	}
	return append(out, appImageBadges(ri, t, doc)...)
}

// years is the title's year, or a series' first and last.
func (t *siloTitle) years() string {
	year := func(date string) string {
		if len(date) >= 4 {
			if n, err := strconv.Atoi(date[:4]); err == nil && n > 1800 {
				return date[:4]
			}
		}
		return ""
	}
	first := ""
	if t.Year > 1800 && t.Year < 10000 {
		first = strconv.Itoa(int(t.Year))
	}
	if !t.tv() {
		return first
	}
	if y := year(t.FirstAired); y != "" {
		first = y
	}
	if last := year(t.LastAired); first != "" && last != "" && last != first {
		return first + "\u2013" + last
	}
	return first
}

// appImageBadges are the poster badges with an image for this title: its
// quality, then its studio or network.
func appImageBadges(ri RatingIcons, t *siloTitle, doc *overlayDoc) []appBadge {
	if doc == nil {
		return nil
	}
	o, looks := t.quality()
	joined := func(list ...string) string {
		return strings.Join(slices.DeleteFunc(list, func(s string) bool { return s == "" }), " ")
	}
	firstOf := func(list []string) string {
		for _, s := range list {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
		}
		return ""
	}
	var out []appBadge
	seen := map[string]bool{}
	// All the values, or none when one has no image: a lone "4K" would be
	// wrong for the 1080p version.
	add := func(id, badge string, values ...string) bool {
		refs := make([]string, len(values))
		for i, v := range values {
			if refs[i] = doc.image(badge, v); refs[i] == "" {
				return false
			}
		}
		for _, ref := range refs {
			if !seen[ref] {
				seen[ref] = true
				out = append(out, appBadge{ID: id, Pic: "silo:" + ref})
			}
		}
		return true
	}
	each := func(value func(siloOverlay) string) []string {
		values := make([]string, len(looks))
		for i, l := range looks {
			values[i] = value(l)
		}
		return values
	}
	resolutions := each(func(l siloOverlay) string { return strings.TrimSpace(l.Resolution) })
	known := !slices.Contains(resolutions, "")
	// A combined badge that is on stands for its parts, as on posters.
	done := map[string]bool{}
	for _, c := range []struct {
		badge  string
		values []string
		parts  []string
	}{
		{"resolution_hdr_audio", each(func(l siloOverlay) string { return joined(l.Resolution, l.HDR, l.Audio) }), []string{"resolution", "hdr", "audio"}},
		{"resolution_hdr", each(func(l siloOverlay) string { return joined(l.Resolution, l.HDR) }), []string{"resolution", "hdr"}},
	} {
		if len(done) == 0 && known && ri.appShows("resolution") && doc.on(c.badge) && add("resolution", c.badge, c.values...) {
			for _, p := range c.parts {
				done[p] = true
			}
		}
	}
	if !done["resolution"] && ri.appShows("resolution") {
		add("resolution", "resolution", resolutions...)
	}
	for _, b := range [][2]string{{"hdr", o.HDR}, {"audio", o.Audio}, {"audio_channels", o.Channels}, {"video_codec", o.Codec},
		{"container", o.Container}, {"release_type", o.ReleaseType}, {"edition", o.Edition}} {
		if !done[b[0]] && ri.appShows(b[0]) {
			add(b[0], b[0], strings.TrimSpace(b[1]))
		}
	}
	if ri.appShows("studio") {
		// A series shows its network, a film its studio; the other one when
		// there is no logo for it.
		who := [][2]string{{"studio", firstOf(t.Studios)}, {"network", firstOf(t.Networks)}}
		if t.tv() {
			slices.Reverse(who)
		}
		_ = add("studio", who[0][0], who[0][1]) || add("studio", who[1][0], who[1][1])
	}
	return out
}

// appMarks are the names that stand for an icon.
var appMarks = map[string]string{
	"imdb": "IMDb", "tmdb": "TMDB", "rt_critic": "RT", "rt_audience": "RT Audience", "metacritic": "Metacritic",
	"letterboxd": "Letterboxd", "trakt": "Trakt", "tvdb": "TVDB", "rogerebert": "Roger Ebert",
}

func appScoreBadges(ri RatingIcons, t *siloTitle) []appBadge {
	scores := map[string]siloScore{}
	for _, list := range [][]siloScore{t.Ratings, t.RatingValues} { // the second has the votes too
		for _, s := range list {
			scores[s.Source] = s
		}
	}
	var out []appBadge
	for _, src := range appScores {
		s := scores[src]
		mode := ri.Modes[src]
		if mode == "hide" || !ri.appShows(src) || !(s.Score > 0 && s.Score <= 100) {
			continue
		}
		b := appBadge{ID: src, Name: appMarks[src], Text: scoreShown(src, s.Score), Size: ri.appIconSize(src)}
		if mode != "text" {
			b.Pic, b.Other = scoreIcon(ri, s, t.tv())
		}
		if src == "metacritic" && ri.MetaColors {
			b.Box = metaColor(s.Score)
		}
		out = append(out, b)
	}
	return out
}

// appIconSize is an icon's height as a share of the row's: the size chosen
// for the web player, which here can only make it smaller.
func (ri RatingIcons) appIconSize(source string) float64 {
	key, def := source, 1.0
	if ri.Modes[source] == "mdblist" {
		key += "@alt"
	} else if d, ok := map[string]float64{"imdb": 0.9, "tmdb": 0.9, "letterboxd": 0.8}[source]; ok {
		def = d
	}
	if k := ri.Scales[key]; k > 0 {
		def = k
	}
	return min(max(def, 0.6), 1)
}

// scoreShown is a score on its site's own scale.
func scoreShown(source string, score float64) string {
	switch source {
	case "imdb", "tvdb":
		return strconv.FormatFloat(score/10, 'f', 1, 64)
	case "letterboxd":
		return strconv.FormatFloat(score/20, 'f', 1, 64)
	case "rogerebert":
		return strconv.FormatFloat(score/25, 'f', 1, 64)
	case "rt_critic", "rt_audience", "trakt":
		return strconv.Itoa(int(math.Round(score))) + "%"
	}
	return strconv.Itoa(int(math.Round(score)))
}

// metaColor is Metacritic's green, yellow or red for a Metascore.
func metaColor(score float64) color.NRGBA {
	switch v := math.Round(score); {
	case v >= 61:
		return color.NRGBA{0, 0xce, 0x7a, 255}
	case v >= 40:
		return color.NRGBA{0xff, 0xbd, 0x3f, 255}
	}
	return color.NRGBA{0xff, 0x68, 0x74, 255}
}

// scoreIcon is the icon of a score, as the web player picks it, and another
// one for when it can't be had.
func scoreIcon(ri RatingIcons, s siloScore, tv bool) (pic, other string) {
	alt := ri.Modes[s.Source] == "mdblist"
	dir := func(official, mdblist string) string {
		if alt {
			return badgekit.RatingIconsDir + "mdblist/" + mdblist
		}
		return badgekit.RatingIconsDir + official
	}
	switch s.Source {
	case "rt_critic":
		need := 80.0
		if tv {
			need = 20
		}
		switch {
		case ri.CertifiedFresh && s.Score >= float64(ri.CertifiedFreshAt) && s.Votes >= need:
			return dir("rt_certified.svg", "certified-fresh.svg"), ""
		case s.Score >= 60:
			return dir("rt_fresh.png", "rotten-tomatoes.svg"), ""
		}
		return dir("rt_rotten.png", "rotten.svg"), ""
	case "rt_audience":
		switch {
		case ri.VerifiedHot && s.Score >= float64(ri.VerifiedHotAt) && !tv && s.Votes >= 500:
			return dir("rt_verified_hot.svg", "popcorn-hot.svg"), ""
		case s.Score >= 60:
			return dir("rt_audience_fresh.svg", "popcorn.svg"), ""
		}
		return badgekit.RatingIconsDir + "rt_audience_rotten.svg", ""
	case "metacritic":
		if ri.MustSee && s.Score >= float64(ri.MustSeeAt) {
			if tv {
				return mustSeeDir + "must-watch.svg", badgekit.RatingIconsDir + "metacritic_must_watch.png"
			}
			return mustSeeDir + "must-see.svg", badgekit.RatingIconsDir + "metacritic_must_see.png"
		}
	case "letterboxd":
		return dir("letterboxd.png", "letterboxd.svg"), ""
	case "rogerebert":
		name := "rogerebert-"
		if alt {
			name += "mdblist-"
		}
		if s.Score >= 75 {
			return "own:" + name + "up", ""
		}
		return "own:" + name + "down", ""
	}
	return dir(s.Source+".svg", s.Source+".svg"), ""
}

// appCharts are the rank charts the apps' badges need.
func (ri RatingIcons) appCharts() []string {
	return slices.DeleteFunc(slices.Clone(appRanks), func(c string) bool {
		return !ri.appShows(c) || c == "popular" && ri.Modes["imdb"] == "hide"
	})
}

func appRankBadges(ri RatingIcons, t *siloTitle, charts map[string]rankChart) []appBadge {
	kind := "movie"
	if t.tv() {
		kind = "show"
	}
	var out []appBadge
	for _, name := range ri.appCharts() {
		places := charts[name][kind]
		r, ok := places[t.IMDb]
		if !ok || t.IMDb == "" {
			r = places[strings.Trim(string(t.TMDB), `"`)]
		}
		if r[0] <= 0 {
			continue
		}
		b := appBadge{ID: name, Text: "#" + strconv.Itoa(r[0])}
		switch name {
		case "popular":
			b.Name, b.Note, b.Size = "IMDb", "Popular", ri.appIconSize("imdb")
			if ri.Modes["imdb"] == "mdblist" {
				b.Pic = badgekit.RatingIconsDir + "mdblist/imdb.svg"
			} else if ri.Modes["imdb"] != "text" {
				b.Pic = badgekit.RatingIconsDir + "imdb.svg"
			}
		case "streaming":
			b.Name, b.Note, b.Pic = "JustWatch", "Streaming", justwatchIcon
		default:
			b.Name, b.Note, b.Pic = "MDBList", "Most voted", mdblistIcon
		}
		out = append(out, b)
	}
	return out
}

// ageIndexFor is newAgeIndex, made once for each country.
func ageIndexFor(board string) *ageIndex {
	if x, ok := ageIndexes.Load(board); ok {
		return x.(*ageIndex)
	}
	if _, ok := ageBoards[board]; !ok {
		board = defaultAgeBoard
	}
	x, _ := ageIndexes.LoadOrStore(board, newAgeIndex(board))
	return x.(*ageIndex)
}

var ageIndexes sync.Map
