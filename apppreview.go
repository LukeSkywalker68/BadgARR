package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"github.com/LukeSkywalker68/BadgARR/internal/titlelogo"
)

// The pictures Silo's apps show (applogo.go), drawn for the previews: on the
// Rating Icons page for a made-up title with the user's own badge images, on
// the plug-in's page in Silo for a title of that Silo.

// appLayouts are the screens a preview can be for.
var appLayouts = map[string]titlelogo.Layout{"phone": titlelogo.Phone, "mac": titlelogo.Mac, "tv": titlelogo.TV}

// ---------- on the Rating Icons page

// sampleOverlays has an image for each of the made-up titles' values: a
// plain badge with these words, for a user without a profile.
var sampleOverlays = map[string][2]string{ // badge -> value, words
	"resolution": {"2160p", "4K"}, "hdr": {"DV", "DOLBY VISION"}, "audio": {"Atmos", "ATMOS"}, "audio_channels": {"7.1", "7.1"},
	"video_codec": {"H.265", "HEVC"}, "container": {"MKV", "MKV"}, "release_type": {"BluRay", "BLU-RAY"}, "edition": {"IMAX", "IMAX"},
	"studio": {"Studio", "STUDIO"}, "network": {"Network", "NETWORK"},
}

const sampleOverlayPic = "silo:sample-"

// sampleTitle is a made-up film or series, its logo and its places on the charts.
func sampleTitle(tv bool) (*siloTitle, *overlayDoc, map[string]rankChart, []byte) {
	score := func(src string, v, votes float64) siloScore { return siloScore{src, v, votes} }
	t := &siloTitle{
		Type: "movie", IMDb: "tt0000001", Year: 2025, Rating: "PG-13", Studios: []string{"Studio"}, Countries: []string{"US"},
		Overlay: siloOverlay{Resolution: "2160p", HDR: "DV", Audio: "Atmos", Channels: "7.1", Codec: "H.265", Container: "MKV", ReleaseType: "BluRay", Edition: "IMAX"},
		RatingValues: []siloScore{score("imdb", 85, 412000), score("tmdb", 82, 3900), score("rt_critic", 93, 286), score("rt_audience", 95, 2500), score("metacritic", 84, 52),
			score("letterboxd", 84, 304400), score("trakt", 86, 1800), score("rogerebert", 87.5, 0), score("tvdb", 84, 0)},
	}
	name, wide := "NORTHERN LIGHTS", 860
	if tv {
		t.Type, t.Rating, t.Episodes, t.FirstAired, t.LastAired, t.Networks = "series", "TV-MA", 12, "2024-01-01", "2026-01-01", []string{"Network"}
		t.RatingValues = slices.DeleteFunc(t.RatingValues, func(s siloScore) bool { return s.Source == "letterboxd" || s.Source == "rogerebert" })
		t.Overlay = siloOverlay{}
		name, wide = "PAPER MOON", 600
	}
	doc := &overlayDoc{items: map[string]overlayEntry{}}
	for badge, v := range sampleOverlays {
		doc.items[badge] = overlayEntry{Enabled: true, ValueImages: map[string]any{v[0]: strings.TrimPrefix(sampleOverlayPic, "silo:") + badge}}
	}
	place := func(n int) rankChart {
		return rankChart{"movie": {t.IMDb: {n}}, "show": {t.IMDb: {n}}}
	}
	logo := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d 78"><text x="%d" y="76" text-anchor="middle" font-size="104" font-weight="700" textLength="%d" fill="#fff">%s</text></svg>`, wide, wide/2, wide-6, name)
	return t, doc, map[string]rankChart{"popular": place(13), "streaming": place(28), "voted": place(6)}, []byte(logo)
}

// POST /api/rating-icons/app-preview {icons, screen, series}: a made-up
// title's logo with the badges as chosen, saved or not.
func (a *App) appPreview(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Icons  RatingIcons `json:"icons"`
		Screen string      `json:"screen"` // phone, mac or tv
		Series bool        `json:"series"`
	}
	in.Icons = defaultRatingIcons()
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	ri := in.Icons
	ri.App, ri.Posters, ri.Drawn = true, false, nil // the posters' logos don't matter here
	if err := ri.check(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.artLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errArtBusy)
		return
	}
	layout, ok := appLayouts[in.Screen]
	if !ok {
		layout = titlelogo.Phone
	}
	ctx, cancel := context.WithTimeout(r.Context(), appDrawFor)
	defer cancel()
	title, doc, charts, logo := sampleTitle(in.Series)
	p := a.sampleProfile(ctx, u)
	if p != nil {
		doc = profileOverlays(p.Data, title)
	}
	rows := appRows(ri, title, doc, charts)
	var given map[string]*titlelogo.Pic
	if p != nil {
		ip := a.rateKey(r)
		given = a.profilePictures(ctx, p.Data, rows, func() bool { return a.artLimit.Allow(ip) })
	} else {
		sampleChips(rows)
	}
	drawn, missing := a.appPictures(ctx, rows, given)
	pic, err := titlelogo.Open(logo)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	out, err := a.drawPreview(ctx, pic, drawn, layout, missing)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	_, _ = w.Write(out)
}

// sampleChips puts the words on the made-up title's badges.
func sampleChips(rows []appRow) {
	for _, row := range rows {
		for i := range row.Badges {
			if badge, ok := strings.CutPrefix(row.Badges[i].Pic, sampleOverlayPic); ok {
				row.Badges[i] = appBadge{ID: row.Badges[i].ID, Chip: "image", Text: sampleOverlays[badge][1]}
			}
		}
	}
}

// drawPreview draws a picture in its turn, as a page's other drawings.
func (a *App) drawPreview(ctx context.Context, logo *titlelogo.Pic, rows []titlelogo.Row, l titlelogo.Layout, missing bool) ([]byte, error) {
	select {
	case a.art.draws <- struct{}{}:
		defer func() { <-a.art.draws }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p, err := composeLogo(logo, rows, l, missing)
	if err != nil {
		return nil, err
	}
	return p.data, nil
}

// sampleProfile is the profile whose images a preview shows: the first
// server's, else the newest; nil for a user without one.
func (a *App) sampleProfile(ctx context.Context, u *User) *Profile {
	var id int64
	if servers, err := a.store.Servers(ctx, u.ID); err == nil {
		for _, v := range servers {
			if v.ProfileID != nil {
				id = *v.ProfileID
				break
			}
		}
	}
	if id == 0 {
		if list, err := a.store.Profiles(ctx, u.ID); err == nil && len(list) > 0 {
			id = list[0].ID
		}
	}
	if id == 0 {
		return nil
	}
	p, err := a.store.Profile(ctx, u.ID, id)
	if err != nil {
		slog.Warn("silo apps: the preview goes without the profile's images", "err", err)
		return nil
	}
	return p
}

const profileOverlayPic = "silo:profile-"

// profileOverlays is the poster badge settings Silo has with a profile, each
// image named by its place in the profile. The made-up title gets a studio
// and a network the profile has a logo for.
func profileOverlays(d ProfileData, t *siloTitle) *overlayDoc {
	doc := &overlayDoc{items: map[string]overlayEntry{}}
	for i, as := range d.Assignments {
		badge, value, _ := strings.Cut(as.Target, "|")
		if as.Blank || value == "" {
			continue
		}
		e, ok := doc.items[badge]
		if !ok {
			on, set := d.BadgeOn[badge]
			e = overlayEntry{Enabled: on || !set, ValueImages: map[string]any{}}
			doc.items[badge] = e
			switch badge {
			case "studio":
				t.Studios = []string{value}
			case "network":
				t.Networks = []string{value}
			}
		}
		e.ValueImages[value] = strings.TrimPrefix(profileOverlayPic, "silo:") + strconv.Itoa(i)
	}
	return doc
}

// profilePictures are the profile's images on the rows, as Silo gets them.
func (a *App) profilePictures(ctx context.Context, d ProfileData, rows []appRow, allow func() bool) map[string]*titlelogo.Pic {
	out := map[string]*titlelogo.Pic{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, row := range rows {
		for _, b := range row.Badges {
			n, ok := strings.CutPrefix(b.Pic, profileOverlayPic)
			i, err := strconv.Atoi(n)
			if !ok || err != nil || i < 0 || i >= len(d.Assignments) {
				continue
			}
			wg.Go(func() {
				var pic *titlelogo.Pic
				raw, err := a.assignedArt(ctx, d.Assignments[i], d.Look, allow)
				if err == nil {
					pic, err = titlelogo.OpenIcon(raw)
				}
				if err != nil {
					slog.Debug("silo apps: a badge is missing on the preview", "badge", d.Assignments[i].Target, "err", err)
					pic = nil
				}
				mu.Lock()
				defer mu.Unlock()
				out[b.Pic] = pic
			})
		}
	}
	wg.Wait()
	return out
}

// ---------- on the plug-in's page in Silo

// maxGivenPics is the most images a plug-in sends for a title.
const maxGivenPics = 60

// POST /sync/{token}/app: the pictures Silo's apps show for one of this
// server's titles (badgekit.AppRequest).
func (a *App) syncApp(w http.ResponseWriter, r *http.Request) {
	v := a.serverForLimit(w, r, a.ratingsLimit)
	if v == nil {
		return
	}
	var req badgekit.AppRequest
	if json.NewDecoder(io.LimitReader(r.Body, badgekit.MaxAppRequest)).Decode(&req) != nil || len(req.Screens) > len(appLayouts) || len(req.Images) > maxGivenPics {
		writeError(w, http.StatusBadRequest, errors.New("send the title's details, the poster badge settings and the screens"))
		return
	}
	for _, s := range req.Screens {
		if _, ok := appLayouts[s]; !ok {
			writeError(w, http.StatusBadRequest, fmt.Errorf("unknown screen %q", s))
			return
		}
	}
	title, err := parseSiloTitle([]byte(req.Title))
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("the title's details can't be read"))
		return
	}
	saved, err := a.store.RatingIcons(r.Context(), v.userID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err != nil || !saved.Icons.App || title.Type != "movie" && title.Type != "series" {
		writeJSON(w, http.StatusOK, badgekit.AppPictures{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), appDrawFor)
	defer cancel()
	out := badgekit.AppPictures{On: true}
	rows := appRows(saved.Icons, title, parseOverlayDoc(json.RawMessage(req.Overlays)), a.appRankCharts(ctx, saved.Icons))
	if req.Images == nil {
		out.Need = siloImages(rows)
	} else {
		out.Pictures = a.titlePictures(ctx, title, rows, req)
	}
	writeJSON(w, http.StatusOK, out)
}

// siloImages are the names of the images on the rows that Silo has.
func siloImages(rows []appRow) []string {
	out := []string{}
	for _, row := range rows {
		for _, b := range row.Badges {
			if ref, ok := strings.CutPrefix(b.Pic, "silo:"); ok && !slices.Contains(out, ref) {
				out = append(out, ref)
			}
		}
	}
	return out[:min(len(out), maxGivenPics)]
}

// titlePictures draws a title's picture for each screen, with the images the
// plug-in sent; none when the apps would keep Silo's own.
func (a *App) titlePictures(ctx context.Context, title *siloTitle, rows []appRow, req badgekit.AppRequest) map[string]string {
	if len(rows) == 0 {
		return nil
	}
	var logo *titlelogo.Pic
	b, err := dataBytes(req.Logo)
	if err == nil {
		logo, err = titlelogo.Open(b)
	}
	if err != nil {
		if logo, err = titlelogo.Name(title.Title); err != nil {
			return nil
		}
	}
	given := map[string]*titlelogo.Pic{}
	for _, ref := range siloImages(rows) {
		given["silo:"+ref] = nil // not asked of Silo: the plug-in did
		if b, err := dataBytes(req.Images[ref]); err == nil {
			given["silo:"+ref], _ = titlelogo.OpenIcon(b)
		}
	}
	drawn, missing := a.appPictures(ctx, rows, given)
	out := map[string]string{}
	for _, s := range req.Screens {
		p, err := a.drawPreview(ctx, logo, drawn, appLayouts[s], missing)
		if err != nil {
			slog.Debug("silo apps: no picture for the plug-in's page", "screen", s, "err", err)
			continue
		}
		out[s] = dataURI("image/png", p)
	}
	return out
}

// dataBytes is a data: URI's file.
func dataBytes(uri string) ([]byte, error) {
	head, body, ok := strings.Cut(uri, ",")
	if !ok || !strings.HasPrefix(head, "data:image/") || !strings.HasSuffix(head, ";base64") {
		return nil, errors.New("not an image")
	}
	return base64.StdEncoding.DecodeString(body)
}
