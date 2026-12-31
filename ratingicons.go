package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Rating icons: one set per user, for every Silo server they connect. It
// has two halves:
//   - Silo's poster rating badges (IMDb, TMDB, Rotten Tomatoes critics and
//     audience), which the plug-in sets in every Silo app. They replace a
//     profile's own rating badges once the user saves this page.
//   - The settings of the Silo Rating Icons userscript
//     (github.com/jonatronnn/silo-rating-icons) for the web player: every
//     source, the optional badges and the sizes. A small userscript BadgARR
//     serves (the add-on) copies them into the userscript's storage on Silo.

const ratingIconsSchema = `
CREATE TABLE IF NOT EXISTS rating_icons (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  token TEXT NOT NULL UNIQUE,
  updated_at INTEGER NOT NULL
);
`

// iconSources are the userscript's sources, in its panel's order, then Roger
// Ebert, whose icon BadgARR's own web player script draws (webplayer.go).
var iconSources = []string{"imdb", "tmdb", "rt_critic", "rt_audience", "metacritic", "letterboxd", "trakt", "tvdb", "rogerebert"}

// iconModes are the userscript's choices for a source: its official logo,
// the alternative (mdblist.com) icon, plain text, or nothing.
var iconModes = map[string]bool{"logo": true, "mdblist": true, "text": true, "hide": true}

// posterSources are the sources Silo's posters can show, with their rating
// badge and the prefix of their Silo Rating Icons logos (internal/badgekit).
var posterSources = []struct{ badge, source, prefix string }{
	{"rating_imdb", "imdb", "IMDb"},
	{"rating_tmdb", "tmdb", "TMDB"},
	{"rating_rt", "rt_critic", "RT"},
	{"rating_rt_audience", "rt_audience", "Popcorn"},
}

// RatingIcons is a user's rating icons. The first fields are the
// userscript's settings, under its own names, so the add-on can pass them
// on as they are.
type RatingIcons struct {
	Scale            float64            `json:"scale"`  // overall icon size, 0.8 to 3 times the text
	Modes            map[string]string  `json:"modes"`  // source -> logo, mdblist, text or hide
	Scales           map[string]float64 `json:"scales"` // source, source@alt or top250 -> 0.3 to 3
	CertifiedFresh   bool               `json:"certifiedFresh"`
	CertifiedFreshAt int                `json:"certifiedFreshAt"`
	VerifiedHot      bool               `json:"verifiedHot"`
	VerifiedHotAt    int                `json:"verifiedHotAt"`
	MustSee          bool               `json:"mustSee"`
	MustSeeAt        int                `json:"mustSeeAt"`
	Top250           bool               `json:"top250"`
	Top250Style      string             `json:"top250Style"` // icon or badge
	// PopularRank, StreamingRank and VotedRank show a title's place on IMDb's
	// popularity chart, on JustWatch's streaming charts and among MDBList's
	// most voted, in the Reception look (rankcharts.go).
	PopularRank   bool `json:"popularRank"`
	StreamingRank bool `json:"streamingRank"`
	VotedRank     bool `json:"votedRank"`
	// MetaColors puts the Metascore in Metacritic's green, yellow or red box
	// in the Reception look.
	MetaColors bool `json:"metaColors"`
	// Look is how the web player's title pages show the ratings: "row" (Silo's
	// own row) or "reception" (a Reception block like MDBList's: big scores
	// with their scale and vote counts; reception.js).
	Look string `json:"look"`
	// TitleBadges shows badges on the web player's title pages: the poster
	// badge images Silo has for the title right above its ratings, and the
	// year, age rating, runtime and a series' season and episode counts as
	// badges on Silo's chip line: "on" (the default) or "off".
	TitleBadges string `json:"titleBadges"`
	// PageOnly are the badges (studio, network) shown on the web player's
	// title pages only: the sync turns them off on posters, so Silo draws
	// no text for a value without an image, and the title pages' badge row
	// still shows their images.
	PageOnly []string `json:"pageOnly,omitempty"`
	// BadgeSize is the badge row's height in Silo's chip heights, 0.8 to 2
	// (1 when unset: as tall as Silo's chips).
	BadgeSize float64 `json:"badgeSize"`
	// ChipSize is the year, age rating and runtime badges' height on Silo's
	// chip line, the same way (the badge row's size when unset, as they
	// shared it before).
	ChipSize float64 `json:"chipSize"`
	// AgeBoard is the country put first for age ratings (agerating.go): "us"
	// by default. The age rating badge shows the official mark of whichever
	// country's board has the rating; one several boards share (16, PG)
	// goes to the title's production country, then its original language,
	// then this one. A rating with no mark shows the image of the profile's
	// Age rating badge when that badge is on, else Silo's own chip.
	AgeBoard string `json:"ageBoard"`
	// AddonSites are the Silo addresses the add-on runs on ("https://silo.
	// example.com"). With none it runs on every site and starts only where
	// a page shows itself to be Silo.
	AddonSites []string `json:"addonSites,omitempty"`

	// BigPoster shows the poster on the web player's movie pages larger, up to
	// 320 pixels wide instead of Silo's 220; off by default.
	BigPoster bool `json:"bigPoster"`

	// Christmas puts lights, snow and red buttons on Silo's web player, and
	// snow and a Santa hat on Play (webplayer/christmas.js), from one day of
	// the year to another ("12-01", "01-06"), both included; from New Year's
	// Eve through January gold and fireworks instead. Off by default.
	Christmas     bool   `json:"christmas"`
	ChristmasFrom string `json:"christmasFrom"`
	ChristmasTo   string `json:"christmasTo"`

	// App puts badges and scores below the title's logo in Silo's own apps,
	// through the Silo proxy (applogo.go); off by default. AppBadges are the
	// ones to show (appbadges.go), in the order the apps show them.
	App       bool     `json:"app"`
	AppBadges []string `json:"appBadges"`

	// Posters sets Silo's poster rating badges; off leaves them as they are.
	Posters   bool              `json:"posters"`
	Positions map[string]string `json:"positions"` // rating badge id -> position
	// Drawn holds the PNG (a data: URI) the browser drew of each SVG logo the
	// posters use, by logo key: Silo takes no SVG.
	Drawn map[string]string `json:"drawn"`
}

// userscriptSettings are the fields the userscript stores.
func (ri RatingIcons) userscriptSettings() map[string]any {
	return map[string]any{
		"scale": ri.Scale, "modes": ri.Modes, "scales": ri.Scales,
		"certifiedFresh": ri.CertifiedFresh, "certifiedFreshAt": ri.CertifiedFreshAt,
		"verifiedHot": ri.VerifiedHot, "verifiedHotAt": ri.VerifiedHotAt,
		"mustSee": ri.MustSee, "mustSeeAt": ri.MustSeeAt,
		"top250": ri.Top250, "top250Style": ri.Top250Style,
	}
}

// defaultRatingIcons are the userscript's own defaults, with Silo's poster
// rating badges left alone.
func defaultRatingIcons() RatingIcons {
	modes := map[string]string{}
	for _, s := range iconSources {
		modes[s] = "logo"
	}
	return RatingIcons{
		Scale: 1.5, Modes: modes, Scales: map[string]float64{},
		CertifiedFreshAt: 75, VerifiedHotAt: 90, MustSeeAt: 81, Top250Style: "icon", Look: "row", TitleBadges: "on", BadgeSize: 1, ChipSize: 1,
		PopularRank: true, StreamingRank: true, VotedRank: true, MetaColors: true,
		AgeBoard:      defaultAgeBoard,
		ChristmasFrom: christmasFrom, ChristmasTo: christmasTo,
		AppBadges: defaultAppBadges(),
		Positions: map[string]string{}, Drawn: map[string]string{},
	}
}

// The days the Christmas look starts and ends when none are chosen.
const (
	christmasFrom = "12-01"
	christmasTo   = "01-06"
)

// dayOfYear checks a day like "12-01"; "" is def. 29 February is one.
func dayOfYear(v, def string) (string, error) {
	if v == "" {
		return def, nil
	}
	if d, err := time.Parse(time.DateOnly, "2024-"+v); err != nil || d.Format("01-02") != v {
		return "", fmt.Errorf("%q is not a day of the year, like 12-01", v)
	}
	return v, nil
}

// roundTo rounds v to a multiple of step, kept to two decimals so the
// numbers stay clean in JSON.
func roundTo(v, step float64) float64 { return math.Round(math.Round(v/step)*step*100) / 100 }

// posterLogo is the logo key a source's mode puts on Silo's posters: "" for
// Silo's own text mark, and hidden says the badge is off.
func (ri RatingIcons) posterLogo(source, prefix string) (key string, hidden bool) {
	switch ri.Modes[source] {
	case "hide":
		return "", true
	case "text":
		return "", false
	case "mdblist":
		return prefix + "-Alt", false
	default:
		return prefix + "-Official", false
	}
}

// check fills in defaults and refuses values the userscript or Silo would not take.
func (ri *RatingIcons) check() error {
	def := defaultRatingIcons()
	if ri.Scale == 0 {
		ri.Scale = def.Scale
	}
	if ri.Scale < 0.8 || ri.Scale > 3 {
		return errors.New("the icon size must be between 0.8x and 3x")
	}
	ri.Scale = roundTo(ri.Scale, 0.05)
	known := map[string]bool{}
	for _, s := range iconSources {
		known[s] = true
	}
	if ri.Modes == nil {
		ri.Modes = map[string]string{}
	}
	for k, v := range ri.Modes {
		if !known[k] || !iconModes[v] {
			return fmt.Errorf("unknown rating icon choice %q for %q", v, k)
		}
	}
	for _, s := range iconSources {
		if ri.Modes[s] == "" {
			ri.Modes[s] = "logo"
		}
	}
	if ri.Scales == nil {
		ri.Scales = map[string]float64{}
	}
	for k, v := range ri.Scales {
		src, alt := strings.CutSuffix(k, "@alt")
		if !(known[src] || (k == "top250" && !alt)) {
			return fmt.Errorf("unknown rating icon %q", k)
		}
		if v < 0.3 || v > 3 {
			return fmt.Errorf("the size of %s must be between 0.3x and 3x", k)
		}
		ri.Scales[k] = roundTo(v, 0.05)
	}
	for _, at := range []int{ri.CertifiedFreshAt, ri.VerifiedHotAt, ri.MustSeeAt} {
		if at < 0 || at > 100 {
			return errors.New("a badge's score must be between 0 and 100")
		}
	}
	if ri.Top250Style == "" {
		ri.Top250Style = "icon"
	}
	if ri.Top250Style != "icon" && ri.Top250Style != "badge" {
		return errors.New("the Top 250 look must be icon or badge")
	}
	if ri.Look == "" {
		ri.Look = "row"
	}
	if ri.Look != "row" && ri.Look != "reception" {
		return errors.New("the ratings look must be row or reception")
	}
	if ri.TitleBadges == "" {
		ri.TitleBadges = "on"
	}
	if ri.TitleBadges != "on" && ri.TitleBadges != "off" {
		return errors.New("the title page badges must be on or off")
	}
	var only []string
	for _, b := range ri.PageOnly {
		if b != "studio" && b != "network" {
			return fmt.Errorf("only Studio and Network can be on title pages only, not %q", b)
		}
		if !slices.Contains(only, b) {
			only = append(only, b)
		}
	}
	slices.Sort(only)
	ri.PageOnly = only
	if ri.BadgeSize == 0 {
		ri.BadgeSize = 1
	}
	if ri.BadgeSize < 0.8 || ri.BadgeSize > 2 {
		return errors.New("the badge row size must be between 0.8x and 2x")
	}
	ri.BadgeSize = roundTo(ri.BadgeSize, 0.05)
	if ri.ChipSize == 0 {
		ri.ChipSize = ri.BadgeSize
	}
	if ri.ChipSize < 0.8 || ri.ChipSize > 2 {
		return errors.New("the year, rating and runtime size must be between 0.8x and 2x")
	}
	ri.ChipSize = roundTo(ri.ChipSize, 0.05)
	if ri.AgeBoard == "" {
		ri.AgeBoard = defaultAgeBoard
	}
	if _, ok := ageBoards[ri.AgeBoard]; !ok {
		return fmt.Errorf("unknown age rating country %q", ri.AgeBoard)
	}
	sites, err := addonSites(ri.AddonSites)
	if err != nil {
		return err
	}
	ri.AddonSites = sites
	if ri.ChristmasFrom, err = dayOfYear(ri.ChristmasFrom, christmasFrom); err != nil {
		return err
	}
	if ri.ChristmasTo, err = dayOfYear(ri.ChristmasTo, christmasTo); err != nil {
		return err
	}
	if ri.AppBadges, err = checkAppBadges(ri.AppBadges); err != nil {
		return err
	}
	if ri.App && len(ri.AppBadges) == 0 {
		return errors.New("pick at least one badge for Silo's apps, or turn them off there")
	}
	if ri.Positions == nil {
		ri.Positions = map[string]string{}
	}
	for id, pos := range ri.Positions {
		if _, ok := badgekit.RatingBadgeByID(id); !ok || !badgekit.RatingPositions[pos] {
			return fmt.Errorf("unknown place %q for %q", pos, id)
		}
	}
	// Keep the drawings the posters use; each must be a real PNG.
	drawn := map[string]string{}
	for _, ps := range posterSources {
		key, hidden := ri.posterLogo(ps.source, ps.prefix)
		b, _ := badgekit.RatingBadgeByID(ps.badge)
		logo, ok := b.Logo(key)
		if hidden || !ok || !logo.SVG {
			continue
		}
		data := ri.Drawn[key]
		if data == "" {
			if ri.Posters {
				return fmt.Errorf("%s: the %s is an SVG, which your browser draws as PNG when it saves; save again on the BadgARR website", b.Label, logo.Name)
			}
			continue
		}
		if _, ok := madePNG(data); !ok {
			return fmt.Errorf("%s: the drawn logo must be a PNG under 2 MiB and at most %d pixels on a side", b.Label, badgekit.MaxImageSide)
		}
		drawn[key] = data
	}
	ri.Drawn = drawn
	return nil
}

// posterRatings are Silo's poster rating badges as the plug-in sets them.
func (ri RatingIcons) posterRatings() []RatingSetting {
	out := make([]RatingSetting, 0, len(posterSources))
	for _, ps := range posterSources {
		key, hidden := ri.posterLogo(ps.source, ps.prefix)
		st := RatingSetting{ID: ps.badge, Enabled: !hidden, Position: ri.Positions[ps.badge], Logo: key}
		if b, ok := badgekit.RatingBadgeByID(ps.badge); ok {
			if logo, ok := b.Logo(key); ok && logo.SVG {
				st.ImageData = ri.Drawn[key]
			}
		}
		out = append(out, st)
	}
	return out
}

// fromProfileRatings starts rating icons from a profile's rating badges, so
// a user who set them there keeps them.
func fromProfileRatings(list []RatingSetting) RatingIcons {
	ri := defaultRatingIcons()
	ri.Posters = true
	for _, st := range list {
		for _, ps := range posterSources {
			if st.ID != ps.badge {
				continue
			}
			switch {
			case !st.Enabled:
				ri.Modes[ps.source] = "hide"
			case st.Logo == "":
				ri.Modes[ps.source] = "text"
			case strings.HasSuffix(st.Logo, "-Alt"):
				ri.Modes[ps.source] = "mdblist"
			default:
				ri.Modes[ps.source] = "logo" // the official logo, or one of Kometa's
			}
			if st.Logo != "" && strings.HasPrefix(st.Logo, ps.prefix+"-") && st.ImageData != "" {
				ri.Drawn[st.Logo] = st.ImageData
			}
			if st.Position != "" {
				ri.Positions[ps.badge] = st.Position
			}
		}
	}
	return ri
}

// ---------- storage

type savedIcons struct {
	Icons   RatingIcons
	Token   string
	Updated time.Time
}

func scanIcons(row *sql.Row) (*savedIcons, error) {
	var data, token string
	var updated int64
	if err := row.Scan(&data, &token, &updated); errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	out := &savedIcons{Icons: defaultRatingIcons(), Token: token, Updated: time.UnixMilli(updated).UTC()}
	if err := json.Unmarshal([]byte(data), &out.Icons); err != nil {
		return nil, err
	}
	return out, nil
}

// RatingIcons are a user's saved rating icons: ErrNotFound before the first save.
func (s *Store) RatingIcons(ctx context.Context, userID int64) (*savedIcons, error) {
	return scanIcons(s.db.QueryRowContext(ctx, `SELECT data, token, updated_at FROM rating_icons WHERE user_id = ?`, userID))
}

// RatingIconsByToken finds the rating icons an add-on link names.
func (s *Store) RatingIconsByToken(ctx context.Context, token string) (*savedIcons, error) {
	return scanIcons(s.db.QueryRowContext(ctx, `SELECT data, token, updated_at FROM rating_icons WHERE token = ?`, token))
}

// SaveRatingIcons keeps a user's rating icons; the add-on link stays.
func (s *Store) SaveRatingIcons(ctx context.Context, userID int64, ri RatingIcons) error {
	data, err := json.Marshal(ri)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO rating_icons (user_id, data, token, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`,
		userID, string(data), ratingIconsTokenPrefix+randomToken(), time.Now().UnixMilli())
	return err
}

// NewRatingIconsToken replaces the add-on link, so the old one stops working.
func (s *Store) NewRatingIconsToken(ctx context.Context, userID int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE rating_icons SET token = ? WHERE user_id = ?`, ratingIconsTokenPrefix+randomToken(), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const ratingIconsTokenPrefix = "bri_"

// ---------- the website's API

type ratingIconsResponse struct {
	Icons   RatingIcons `json:"icons"`
	Saved   bool        `json:"saved"`
	Addon   string      `json:"addon,omitempty"` // the add-on's address, once saved
	Updated *time.Time  `json:"updated,omitempty"`
	// Dir is where the icons are, for the page's previews.
	Dir string `json:"dir"`
	// Proxy is the address of BadgARR's Silo proxy, when it is set up;
	// ProxyMine says whether it shows this user's icons (it shows the newest
	// an admin saved).
	Proxy     string `json:"proxy,omitempty"`
	ProxyMine bool   `json:"proxyMine"`
	// Scores says whether this BadgARR looks up extra ratings (an MDBList
	// key in its Docker settings) and whether for this user's servers.
	Scores ratingsStatus `json:"scores"`
}

func (a *App) ratingIconsFor(ctx context.Context, r *http.Request, u *User) (*ratingIconsResponse, error) {
	out := &ratingIconsResponse{Dir: badgekit.RatingIconsDir, Proxy: a.proxyAddress(r), Scores: a.ratingsStatusFor(r.Context(), u)}
	if out.Proxy != "" {
		if owner, err := a.store.OwnerRatingIcons(ctx); err == nil {
			mine, err := a.store.RatingIcons(ctx, u.ID)
			out.ProxyMine = err == nil && mine.Token == owner.Token
		} else {
			out.ProxyMine = u.IsAdmin
		}
	}
	saved, err := a.store.RatingIcons(ctx, u.ID)
	switch {
	case err == nil:
		out.Icons, out.Saved, out.Updated = saved.Icons, true, &saved.Updated
		out.Addon = a.link(r, "/rating-icons/"+saved.Token+".user.js")
		return out, nil
	case !errors.Is(err, ErrNotFound):
		return nil, err
	}
	// Not saved yet: start from the newest profile that sets Silo's rating badges.
	out.Icons = defaultRatingIcons()
	list, err := a.store.Profiles(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	for _, ps := range list {
		p, err := a.store.Profile(ctx, u.ID, ps.ID)
		if err == nil && p.Data.ManageRatings && len(p.Data.Ratings) > 0 {
			out.Icons = fromProfileRatings(p.Data.Ratings)
			break
		}
	}
	return out, nil
}

// GET /api/rating-icons
func (a *App) getRatingIcons(w http.ResponseWriter, r *http.Request, u *User) {
	out, err := a.ratingIconsFor(r.Context(), r, u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// maxRatingIconsBody fits four drawn logos.
const maxRatingIconsBody = 4*maxImageData + 64<<10

// PUT /api/rating-icons {icons}
func (a *App) saveRatingIcons(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Icons RatingIcons `json:"icons"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxRatingIconsBody)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	if err := body.Icons.check(); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := a.store.SaveRatingIcons(r.Context(), u.ID, body.Icons); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.getRatingIcons(w, r, u)
}

// POST /api/rating-icons/addon: a new add-on address.
func (a *App) newRatingIconsAddon(w http.ResponseWriter, r *http.Request, u *User) {
	if err := a.store.NewRatingIconsToken(r.Context(), u.ID); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("save your rating icons first"))
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.getRatingIcons(w, r, u)
}

// ---------- the add-on

// GET /rating-icons/{file}: the add-on, a userscript that copies the user's
// settings into Silo Rating Icons on Silo pages. Tampermonkey installs it
// from this address and checks it for updates, so it carries no cookie: the
// random part of the address is its key.
func (a *App) ratingIconsAddon(w http.ResponseWriter, r *http.Request) {
	if !a.syncLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many requests; try again in a few minutes"))
		return
	}
	token, ok := strings.CutSuffix(r.PathValue("file"), ".user.js")
	if !ok || !strings.HasPrefix(token, ratingIconsTokenPrefix) || len(token) > 100 {
		writeError(w, http.StatusNotFound, errors.New("no such add-on"))
		return
	}
	saved, err := a.store.RatingIconsByToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such add-on: install it again from BadgARR's Rating Icons page"))
		return
	}
	self, marks := a.link(r, "/rating-icons/"+token+".user.js"), a.link(r, "/age-marks/")
	key := "addon|" + token + "|" + strconv.FormatInt(saved.Updated.UnixNano(), 10) + "|" + self
	script, err := a.scripts.get(key, func() (string, error) { return ratingIconsScript(saved, self, marks) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	serveScript(w, r, script, "private, no-cache")
}

// ratingIconsScript writes the add-on. Its version changes with every save,
// so Tampermonkey's update check picks up new settings. On a Silo page it
// writes the settings into Silo Rating Icons' storage once per version, so
// changes made in that script's own panel stay until the next save here.
// It also runs BadgARR's web player script (Roger Ebert's icon, and the
// Reception look when it is chosen).
func ratingIconsScript(saved *savedIcons, self, marksBase string) (string, error) {
	settings, err := json.Marshal(saved.Icons.userscriptSettings()) // HTML-safe escaping, and only checked values
	if err != nil {
		return "", err
	}
	rev := strconv.FormatInt(saved.Updated.UnixMilli(), 10)
	return `// ==UserScript==
// @name         BadgARR rating icons
// @namespace    badgarr-rating-icons
// @version      1.0.` + rev + `
// @description  Loads the rating icons you chose on BadgARR into Silo Rating Icons, in Silo's web player.
` + addonMatches(saved.Icons.AddonSites) + `// @run-at       document-start
// @grant        none
// @updateURL    ` + self + `
// @downloadURL  ` + self + `
// ==/UserScript==
// Needs Silo Rating Icons (github.com/jonatronnn/silo-rating-icons). Change
// these settings on BadgARR's Rating Icons page; Tampermonkey fetches them.
(function () {
  "use strict";
  var KEY = "silo-rating-icons:settings";
  var APPLIED = "badgarr-rating-icons:applied";
  var SEEN = "badgarr-rating-icons:silo";
  var VERSION = "` + rev + `";
  var SETTINGS = ` + string(settings) + `;
  function apply() {
    try {
      if (localStorage.getItem(APPLIED) === VERSION) return;
      localStorage.setItem(KEY, JSON.stringify(SETTINGS));
      localStorage.setItem(APPLIED, VERSION);
    } catch (e) {
      /* storage blocked */
    }
  }
  // The Silo web client stamps its theme on <html>; Silo Rating Icons checks the same.
  function isSilo() {
    return document.documentElement.getAttribute("data-theme") === "midnight-cinema" || /^Silo\b/.test(document.title);
  }
  // On a page already known to be Silo, write before Silo Rating Icons reads.
  try {
    if (localStorage.getItem(SEEN) === "1") apply();
  } catch (e) {
    /* storage blocked */
  }
  function check() {
    if (!isSilo()) return;
    try {
      localStorage.setItem(SEEN, "1");
    } catch (e) {
      /* storage blocked */
    }
    apply();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", check, { once: true });
  else check();
` + addonWebPlayer(saved.Icons, marksBase) + `})();
`, nil
}

// addonWebPlayer starts BadgARR's web player script in the add-on: at once on
// a page known to be Silo, else once the page shows itself to be Silo.
func addonWebPlayer(ri RatingIcons, marksBase string) string {
	call := webPlayerCall(ri, "SETTINGS", "seen", marksBase, false)
	return `  var seen = false;
  try {
    seen = localStorage.getItem(SEEN) === "1";
  } catch (e) {
    /* storage blocked */
  }
  ` + call
}

// maxAddonSites bounds the Silo addresses the add-on runs on.
const maxAddonSites = 5

// addonSites checks the Silo addresses for the add-on and keeps each as
// scheme://host[:port], once.
func addonSites(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, raw := range in {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(u.Host, "*/ ") {
			return nil, fmt.Errorf("%q is not a Silo address: use one like https://silo.example.com", raw)
		}
		site := u.Scheme + "://" + strings.ToLower(u.Host)
		if !seen[site] {
			seen[site] = true
			out = append(out, site)
		}
	}
	if len(out) > maxAddonSites {
		return nil, fmt.Errorf("the add-on takes up to %d Silo addresses", maxAddonSites)
	}
	return out, nil
}

// addonMatches are the add-on's @match lines: its Silo addresses, else
// every site. A pattern's host matches any port; one with the port is
// added for browsers that ask for it.
func addonMatches(sites []string) string {
	if len(sites) == 0 {
		return "// @match        http://*/*\n// @match        https://*/*\n"
	}
	var b strings.Builder
	for _, site := range sites {
		u, err := url.Parse(site)
		if err != nil {
			continue
		}
		host := u.Hostname()
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		b.WriteString("// @match        " + u.Scheme + "://" + host + "/*\n")
		if u.Port() != "" {
			b.WriteString("// @match        " + u.Scheme + "://" + host + ":" + u.Port() + "/*\n")
		}
	}
	return b.String()
}
