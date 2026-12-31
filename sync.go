package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"io"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Profiles, Silo servers and the sync link the Badgarr plug-in pulls.

const (
	maxProfiles    = 50
	maxServers     = 20
	maxProfileBody = 12 << 20
	maxImageData   = 2 << 20 // one rendered PNG, as a data: URI
	maxDesign      = 8 << 10 // a made badge's maker settings
	maxReportBody  = 16 << 10
	// profileUploadTime is how long a profile save may take to arrive: a
	// profile with many made badges is megabytes, which a slow upload
	// through a proxy takes far longer than the server's 30 seconds to send.
	profileUploadTime = 5 * time.Minute
	// keepImage, as an assignment's imageURL, imageData or design, keeps
	// what the stored profile has for that badge value, so a save sends
	// only the images that changed.
	keepImage = "badgarr:keep"
	// syncCheckSeconds is how often plug-ins check: a 304 while nothing
	// changed, so a change reaches Silo within a minute.
	syncCheckSeconds = 60
)

// ---------- targets and mapping

// GET /api/targets: the Silo badge values a profile can give an image.
func (a *App) getTargets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"targets": Targets, "badges": BadgeLabels, "order": badgekit.BadgeOrder,
		"ratings": badgekit.RatingBadges, "positions": badgekit.Positions, "defaultPositions": DefaultPositions,
		"sizes": badgekit.SizeSteps, "minLevel": badgekit.MinLevel, "maxLevel": badgekit.MaxLevel,
		"minStyleSize": badgekit.MinStyleSize, "presetMetrics": badgekit.PresetMetrics,
		"cornerLimit": badgekit.CornerLimit, "railLimit": badgekit.RailLimit,
		"lookChoices": badgekit.LookChoices,
		"open":        badgekit.OpenBadges, "languages": badgekit.Languages, "maxValueImages": badgekit.MaxValueImages,
		"switches": badgekit.SwitchBadges,
	})
}

// POST /api/mapping {url}: the plug-in's automatic mapping of a pack.
func (a *App) mapping(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	cp, err := a.packs.Get(ctx, body.URL)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	rows, err := a.packRows(r.Context(), cp)
	if err != nil {
		writePatternError(w, err)
		return
	}
	// Streaming services and studios match the user's own library by name.
	if lib, err := a.store.Library(r.Context(), u.ID); err == nil {
		rows = MatchLibrary(rows, lib)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows})
}

// packRows is a pack's mapping, made once for as long as the pack is kept.
func (a *App) packRows(ctx context.Context, cp *compiledPack) ([]Row, error) {
	return cp.mapping(func() (rows []Row, err error) {
		err = a.patterns.run(ctx, func(ctx context.Context) (err error) {
			rows, err = BuildMapping(ctx, cp.Pack)
			return err
		})
		return rows, err
	})
}

// GET /api/image?url=: a badge image, so the page can draw SVG badges to
// PNG (its connect-src is 'self'). Served as plain bytes, never as a page.
func (a *App) image(w http.ResponseWriter, r *http.Request, u *User) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	data, err := a.fetch.Get(ctx, r.URL.Query().Get("url"), 4<<20)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	h.Set("Content-Disposition", "attachment")
	h.Set("Cache-Control", "private, max-age=3600")
	w.Write(data)
}

// ---------- profiles

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("bad id")
	}
	return id, nil
}

func (a *App) listProfiles(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Profiles(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": list})
}

func (a *App) getProfile(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.store.Profile(r.Context(), u.ID, id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// validateProfile checks a profile a browser sent and tidies it.
func validateProfile(p *Profile) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New("give the profile a name")
	}
	if len([]rune(p.Name)) > 80 {
		return errors.New("the profile name is longer than 80 characters")
	}
	p.PackURL = strings.TrimSpace(p.PackURL)
	if len(p.PackURL) > 2048 || len(p.PackName) > 200 {
		return errors.New("the pack address is too long")
	}
	if most := len(BadgeLabels) * badgekit.MaxValueImages; len(p.Data.Assignments) > most {
		return fmt.Errorf("a profile can give at most %d badge values an image", most)
	}
	seen := map[string]bool{}
	perBadge := map[string]int{}
	for i := range p.Data.Assignments {
		as := &p.Data.Assignments[i]
		tg, ok := badgekit.FindTarget(as.Target)
		if !ok {
			return fmt.Errorf("unknown Silo badge value %q", as.Target)
		}
		if seen[as.Target] {
			return fmt.Errorf("%s has two images", as.Target)
		}
		seen[as.Target] = true
		perBadge[tg.Badge]++
		as.Name = strings.TrimSpace(as.Name)
		if len([]rune(as.Name)) > 120 {
			as.Name = string([]rune(as.Name)[:120])
		}
		if strings.HasPrefix(as.ImageURL, "data:") {
			// A badge made on the website: the image is its own address.
			if _, ok := madePNG(as.ImageURL); !ok {
				return fmt.Errorf("badge %q: a made badge must be a PNG under 2 MiB and at most %d pixels on a side", as.Name, badgekit.MaxImageSide)
			}
			as.ImageData = ""
		} else if _, err := cleanURL(as.ImageURL); err != nil || len(as.ImageURL) > 2048 {
			return fmt.Errorf("badge %q has no usable image address", as.Name)
		}
		if as.ImageData != "" {
			// The same check as a made badge: a real PNG, not just its
			// prefix, of a size the plug-in can draw.
			if _, ok := madePNG(as.ImageData); !ok {
				return fmt.Errorf("badge %q: the converted image must be a PNG under 2 MiB and at most %d pixels on a side", as.Name, badgekit.MaxImageSide)
			}
		}
		if len(as.Design) > 0 && (len(as.Design) > maxDesign || !json.Valid(as.Design) || as.Design[0] != '{') {
			return fmt.Errorf("badge %q: unreadable badge design", as.Name)
		}
	}
	for _, badge := range slices.Sorted(maps.Keys(perBadge)) {
		if n := perBadge[badge]; n > badgekit.MaxValueImages {
			name := BadgeLabels[badge]
			if name == "" {
				name = badge
			}
			extra := n - badgekit.MaxValueImages
			return fmt.Errorf("%s has %d images and Silo keeps %d a badge: set %d of them back to Silo's own text badge", name, n, badgekit.MaxValueImages, extra)
		}
	}
	if d := &p.Data; d.BadgeSize != 0 {
		if !badgekit.ValidLevel(d.BadgeSize) {
			return fmt.Errorf("the badge size must be between %.0f%% and %.0f%%", badgekit.MinLevel*100, badgekit.MaxLevel*100)
		}
		d.BadgeSize = math.Round(d.BadgeSize*100) / 100
	}
	if l := p.Data.Look; l != nil {
		if err := l.Check(); err != nil {
			return err
		}
	}
	for _, as := range p.Data.Assignments {
		if pl := as.Plate; pl != nil {
			for _, c := range []string{pl.Fill, pl.Border} {
				if _, ok := badgekit.ParseColor(c); c != "" && !ok {
					return fmt.Errorf("badge %q: unknown colour %q", as.Name, c)
				}
			}
			if len(pl.Style) > 40 {
				return fmt.Errorf("badge %q: unknown plate style", as.Name)
			}
		}
	}
	seenOnly := map[string]bool{}
	for _, badge := range p.Data.ImageOnly {
		if !badgekit.OpenBadges[badge] || seenOnly[badge] {
			return fmt.Errorf("%q cannot hide its values without an image", badge)
		}
		seenOnly[badge] = true
	}
	for badge, pos := range p.Data.Positions {
		if BadgeLabels[badge] == "" {
			return fmt.Errorf("unknown badge %q", badge)
		}
		if !badgekit.RatingPositions[pos] {
			return fmt.Errorf("%s: unknown position %q", BadgeLabels[badge], pos)
		}
	}
	if len(p.Data.Order) > badgekit.MaxOrder {
		return fmt.Errorf("the badge order names %d badges; Silo takes %d", len(p.Data.Order), badgekit.MaxOrder)
	}
	inOrder := map[string]bool{}
	for _, id := range p.Data.Order {
		if !badgekit.OrderID(id) || inOrder[id] {
			return fmt.Errorf("the badge order has an unknown or repeated badge %q", id)
		}
		inOrder[id] = true
	}
	for badge := range p.Data.BadgeOn {
		if BadgeLabels[badge] == "" {
			return fmt.Errorf("unknown badge %q", badge)
		}
	}
	return validateRatings(p.Data.Ratings, p.Data.ManageRatings)
}

// validateRatings checks a profile's rating badges. An SVG logo needs the
// PNG the browser drew of it, which Silo can take, when the profile sets
// Silo's rating badges (managed); other logos carry no drawing.
func validateRatings(list []RatingSetting, managed bool) error {
	if len(list) > len(badgekit.RatingBadges) {
		return errors.New("too many rating badges")
	}
	seen := map[string]bool{}
	for i := range list {
		st := &list[i]
		b, ok := badgekit.RatingBadgeByID(st.ID)
		if !ok || seen[st.ID] {
			return fmt.Errorf("unknown rating badge %q", st.ID)
		}
		seen[st.ID] = true
		if st.Position != "" && !badgekit.RatingPositions[st.Position] {
			return fmt.Errorf("%s: unknown position %q", b.Label, st.Position)
		}
		logo, known := b.Logo(st.Logo)
		if st.Logo != "" && st.Logo != badgekit.KeepLogo && !known {
			return fmt.Errorf("%s: unknown logo %q", b.Label, st.Logo)
		}
		switch {
		case !logo.SVG:
			st.ImageData = ""
		case st.ImageData != "":
			if _, ok := madePNG(st.ImageData); !ok {
				return fmt.Errorf("%s: the drawn logo must be a PNG under 2 MiB and at most %d pixels on a side", b.Label, badgekit.MaxImageSide)
			}
		case managed && st.Enabled:
			return fmt.Errorf("%s: the %s is an SVG, which your browser draws as PNG when it saves the profile; save the profile again on the BadgARR website", b.Label, logo.Name)
		}
	}
	return nil
}

// profileBody is a profile as the pages send it: its data as an object, or
// as one JSON string (dataJSON). The pages send the string: a web firewall
// in front of BadgARR, such as CrowdSec's AppSec, counts every field of a
// JSON body as an argument and refuses a request with more than about a
// thousand (too_many_args), which a profile with many made badges passes.
type profileBody struct {
	Profile
	DataJSON *string `json:"dataJSON"`
}

var keepDesign = []byte(`"` + keepImage + `"`)

// keepsImages says whether a save leaves any image as it was saved.
func keepsImages(list []Assignment) bool {
	for _, as := range list {
		if as.ImageURL == keepImage || as.ImageData == keepImage || string(as.Design) == string(keepDesign) {
			return true
		}
	}
	return false
}

// keepImages puts back the images (and made badges' settings) a save left
// as they were saved: the stored profile's, for the same badge value.
func keepImages(d *ProfileData, stored ProfileData) error {
	was := make(map[string]Assignment, len(stored.Assignments))
	for _, as := range stored.Assignments {
		was[as.Target] = as
	}
	gone := func(as *Assignment) error {
		return fmt.Errorf("%s: the image it had when the page loaded is no longer saved (changed in another tab?); reload the page and save again", as.Name)
	}
	for i := range d.Assignments {
		as := &d.Assignments[i]
		old, ok := was[as.Target]
		if as.ImageURL == keepImage {
			if !ok || old.ImageURL == "" {
				return gone(as)
			}
			as.ImageURL = old.ImageURL
		}
		if as.ImageData == keepImage {
			if !ok || old.ImageData == "" {
				return gone(as)
			}
			as.ImageData = old.ImageData
		}
		if string(as.Design) == string(keepDesign) {
			if !ok || len(old.Design) == 0 {
				return gone(as)
			}
			as.Design = old.Design
		}
	}
	return nil
}

func (a *App) saveProfile(w http.ResponseWriter, r *http.Request, u *User) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(profileUploadTime))
	_ = rc.SetWriteDeadline(time.Now().Add(profileUploadTime + time.Minute))
	var body profileBody
	dec := json.NewDecoder(io.LimitReader(r.Body, maxProfileBody))
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request (a profile may be up to 12 MiB)"))
		return
	}
	p := body.Profile
	if body.DataJSON != nil {
		p.Data = ProfileData{}
		if err := json.Unmarshal([]byte(*body.DataJSON), &p.Data); err != nil {
			writeError(w, http.StatusBadRequest, errors.New("bad request: unreadable profile data"))
			return
		}
	}
	p.ID = 0
	if r.PathValue("id") != "" {
		id, err := pathID(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		p.ID = id
	} else if n, err := a.store.CountProfiles(r.Context(), u.ID); err != nil {
		profileNotSaved(w, u, err)
		return
	} else if n >= maxProfiles {
		writeError(w, http.StatusConflict, errTooManyProfiles)
		return
	}
	if p.ID != 0 && keepsImages(p.Data.Assignments) {
		stored, err := a.store.Profile(r.Context(), u.ID, p.ID)
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, errors.New("no such profile"))
			return
		}
		if err != nil {
			profileNotSaved(w, u, err)
			return
		}
		if err := keepImages(&p.Data, stored.Data); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err)
			return
		}
	}
	if err := validateProfile(&p); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	err := a.store.SaveProfile(r.Context(), u.ID, &p)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	if errors.Is(err, errTooManyProfiles) {
		writeError(w, http.StatusConflict, err)
		return
	}
	if err != nil {
		profileNotSaved(w, u, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// profileNotSaved answers a save the database failed: 500 in plain words,
// the database's own in BadgARR's log.
func profileNotSaved(w http.ResponseWriter, u *User, err error) {
	slog.Error("profiles: not saved", "user", u.ID, "err", err)
	writeError(w, http.StatusInternalServerError, plainError("BadgARR could not save the profile; try again in a moment"))
}

func (a *App) deleteProfile(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.store.DeleteProfile(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Deleted."})
}

// ---------- servers

type serverBody struct {
	Name      string `json:"name"`
	ProfileID *int64 `json:"profileId"`
	Locked    bool   `json:"locked"`
}

func (a *App) checkServerBody(r *http.Request, u *User, b *serverBody) error {
	b.Name = strings.TrimSpace(b.Name)
	if b.Name == "" {
		return errors.New("give the server a name, such as Living room")
	}
	if len([]rune(b.Name)) > 60 {
		return errors.New("the server name is longer than 60 characters")
	}
	if !a.store.ownsProfile(r.Context(), u.ID, b.ProfileID) {
		return errors.New("no such profile")
	}
	return nil
}

// syncLink is the link the plug-in syncs through, on the address this
// request came in on (or BADGARR_BASE_URL).
func (a *App) syncLink(r *http.Request, token string) string { return a.link(r, "/sync/"+token) }

func (a *App) listServers(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Servers(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.markPending(r.Context(), list)
	writeJSON(w, http.StatusOK, map[string]any{"servers": list, "checkSeconds": syncCheckSeconds, "secure": a.secure(r)})
}

// markPending flags servers whose plug-in has not applied their current
// setup: the last report names another revision, or says applying the
// current one failed (the plug-in tries it again).
func (a *App) markPending(ctx context.Context, list []*Server) {
	for _, v := range list {
		if v.LastSeen == nil {
			continue
		}
		plugin := ""
		if v.Report != nil {
			plugin = v.Report.Plugin
		}
		p, err := a.buildPayload(ctx, v, plugin)
		if err == nil && (v.Report == nil || v.Report.Revision != p.Revision || !v.Report.OK) {
			v.Pending = true
		}
	}
}

// POST /api/profiles/{id}/apply {serverIds}: the profile goes on those
// servers; their plug-ins apply it at their next check (within a minute).
func (a *App) applyProfile(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var b struct {
		ServerIDs []int64 `json:"serverIds"`
	}
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(b.ServerIDs) == 0 || len(b.ServerIDs) > maxServers {
		writeError(w, http.StatusUnprocessableEntity, errors.New("pick at least one Silo server"))
		return
	}
	// All the servers or none: one that is gone (or not the user's) stops
	// the whole change.
	switch err := a.store.SetServersProfile(r.Context(), u.ID, id, b.ServerIDs); {
	case errors.Is(err, errNoProfile):
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, errors.New("no such server; nothing was changed"))
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	list, err := a.store.Servers(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	picked := map[int64]bool{}
	for _, sid := range b.ServerIDs {
		picked[sid] = true
	}
	var names []string
	for _, v := range list {
		if picked[v.ID] {
			names = append(names, v.Name)
		}
	}
	a.markPending(r.Context(), list)
	writeJSON(w, http.StatusOK, map[string]any{
		"servers": list,
		"message": fmt.Sprintf("Sent to %s. Silo applies it within a minute.", strings.Join(names, ", ")),
	})
}

// POST /api/servers: the answer carries the sync link, the only time it is
// shown; Badgarr keeps only its hash.
func (a *App) createServer(w http.ResponseWriter, r *http.Request, u *User) {
	var b serverBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.checkServerBody(r, u, &b); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if n, err := a.store.CountServers(r.Context(), u.ID); err != nil || n >= maxServers {
		writeError(w, http.StatusConflict, fmt.Errorf("you have %d Silo servers, the most Badgarr keeps", maxServers))
		return
	}
	token := badgekit.SyncTokenPrefix + randomToken()
	v, err := a.store.CreateServer(r.Context(), u.ID, b.Name, hashToken(token), b.ProfileID, b.Locked)
	if errors.Is(err, errTooManyServer) {
		writeError(w, http.StatusConflict, fmt.Errorf("you have %d Silo servers, the most Badgarr keeps", maxServers))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": v, "link": a.syncLink(r, token)})
}

func (a *App) updateServer(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var b serverBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.checkServerBody(r, u, &b); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := a.store.UpdateServer(r.Context(), u.ID, id, b.Name, b.ProfileID, b.Locked); err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	}
	v, err := a.store.Server(r.Context(), u.ID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": v})
}

// POST /api/servers/{id}/link: a new sync link; the old one stops working.
func (a *App) newServerLink(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	token := badgekit.SyncTokenPrefix + randomToken()
	if err := a.store.SetServerToken(r.Context(), u.ID, id, hashToken(token)); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	} else if err != nil {
		serverNotChanged(w, u, "make a new link for the server", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"link": a.syncLink(r, token)})
}

func (a *App) deleteServer(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.store.DeleteServer(r.Context(), u.ID, id); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	} else if err != nil {
		serverNotChanged(w, u, "remove the server", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Removed. Its sync link no longer works."})
}

// serverNotChanged answers a change to a server the database failed: 500
// in plain words ("BadgARR could not <what>"), the database's own in the log.
func serverNotChanged(w http.ResponseWriter, u *User, what string, err error) {
	slog.Error("servers: not changed", "user", u.ID, "what", what, "err", err)
	writeError(w, http.StatusInternalServerError, plainError("BadgARR could not "+what+"; try again in a moment"))
}

// ---------- the sync link (used by the plug-in, not by browsers)

// serverFor finds the server a sync link names. Every failure looks the
// same, and each try counts against the caller's address.
func (a *App) serverFor(w http.ResponseWriter, r *http.Request) *Server {
	return a.serverForLimit(w, r, a.syncLimit)
}

// serverForLimit is serverFor with its own limit, for routes that are called
// far more often than the sync itself.
func (a *App) serverForLimit(w http.ResponseWriter, r *http.Request, limit *rateLimiter) *Server {
	if !limit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many requests; try again in a few minutes"))
		return nil
	}
	token := r.PathValue("token")
	if !strings.HasPrefix(token, badgekit.SyncTokenPrefix) || len(token) > 100 {
		writeError(w, http.StatusNotFound, errors.New("this sync link is not valid: make a new one in Badgarr"))
		return nil
	}
	v, err := a.store.ServerByToken(r.Context(), hashToken(token))
	if err != nil {
		writeError(w, http.StatusNotFound, errLinkInvalid)
		return nil
	}
	return v
}

var errLinkInvalid = errors.New("this sync link is not valid: make a new one in Badgarr")

// buildPayload is what a server's plug-in gets. A plug-in older than the
// badges a profile gives images (plugin: its User-Agent or version) gets
// the ones it knows only, as it would refuse the whole profile.
func (a *App) buildPayload(ctx context.Context, v *Server, plugin string) (*SyncPayload, error) {
	out := &SyncPayload{Format: badgekit.SyncFormat, Badgarr: version, Server: v.Name, Locked: v.Locked, CheckSeconds: checkSecondsOf(v), Paused: v.Paused}
	if v.ProfileID != nil {
		p, err := a.store.Profile(ctx, v.userID, *v.ProfileID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if p != nil {
			out.Profile = &badgekit.SyncProfile{ID: p.ID, Name: p.Name, Updated: p.Updated}
			out.Apply = &SyncApply{
				PackName: p.Name, Source: p.PackURL, Assignments: p.Data.Assignments,
				ReplaceExisting: p.Data.ReplaceExisting, EnableBadges: p.Data.EnableBadges, FillCombined: p.Data.FillCombined,
				BadgeSize: p.Data.BadgeSize, Positions: placesShown(p.Data.Positions),
				Look: p.Data.Look, BadgeOn: p.Data.BadgeOn, Order: p.Data.Order, Guard: guardFor(v, p),
			}
			if p.Data.ManageRatings {
				out.Apply.Ratings = append([]RatingSetting{}, p.Data.Ratings...)
			}
			// Saved rating icons are one set for all the user's servers and
			// take the place of the profile's own rating badges.
			var pageOnly []string
			if icons, err := a.store.RatingIcons(ctx, v.userID); err == nil {
				out.Apply.Ratings = nil
				if icons.Icons.Posters {
					out.Apply.Ratings = icons.Icons.posterRatings()
				}
				if icons.Icons.TitleBadges != "off" {
					pageOnly = icons.Icons.PageOnly
				}
			} else if !errors.Is(err, ErrNotFound) {
				return nil, err
			}
			if out.Apply.Assignments == nil {
				out.Apply.Assignments = []Assignment{}
			}
			if legacyPlugin(plugin) {
				out.Apply.Assignments, out.Apply.Positions = legacyOnly(out.Apply.Assignments, out.Apply.Positions)
				out.Apply.BadgeOn = nil // plug-ins before 0.9.15 know none of it
				out.Apply.Order = nil
			} else {
				// Studio and Network on title pages only (Rating Icons page):
				// off on posters, so Silo draws no text for them, and with no
				// invisible images (nothing to hide); the web player's title
				// pages still show their images.
				imageOnly := p.Data.ImageOnly
				if len(pageOnly) > 0 {
					on := maps.Clone(out.Apply.BadgeOn)
					if on == nil {
						on = map[string]bool{}
					}
					for _, b := range pageOnly {
						on[b] = false
					}
					out.Apply.BadgeOn = on
					imageOnly = slices.DeleteFunc(slices.Clone(imageOnly), func(b string) bool { return slices.Contains(pageOnly, b) })
				}
				if len(imageOnly) > 0 && !pluginBefore(plugin, 0, 9, 16) {
					hidden, err := a.hiddenValues(ctx, v, imageOnly, out.Apply.Assignments)
					if err != nil {
						return nil, err
					}
					out.Apply.Assignments = append(append([]Assignment{}, out.Apply.Assignments...), hidden...)
				}
			}
		}
	}
	// The revision covers what Silo should show, so the plug-in applies
	// only when something changed.
	sum := sha256.New()
	// The server's name is in it too, so a renamed server's plug-in
	// fetches the new name (and applies the unchanged setup once more).
	parts := []any{out.Locked, out.Profile, out.Apply, out.Server}
	// Only when changed, so the other servers' revisions stay as they are:
	// else what was saved during a pause never gets to Silo after it.
	if out.Paused || out.CheckSeconds != syncCheckSeconds {
		parts = append(parts, out.Paused, out.CheckSeconds)
	}
	json.NewEncoder(sum).Encode(parts)
	out.Revision = hex.EncodeToString(sum.Sum(nil))[:32]
	return out, nil
}

// GET /sync/{token}
func (a *App) syncGet(w http.ResponseWriter, r *http.Request) {
	v := a.serverFor(w, r)
	if v == nil {
		return
	}
	_ = a.store.TouchServer(r.Context(), v, a.clientIP(r))
	p, err := a.buildPayload(r.Context(), v, r.UserAgent())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// The website's address as the plug-in reached it. It is not part of
	// the revision, so reaching Badgarr another way applies nothing again.
	p.URL = a.base(r)
	etag := `"` + p.Revision + `"`
	w.Header().Set("ETag", etag)
	// "Not modified" carries no address, so a plug-in that has not heard
	// the one set since (Settings › Connections, or since BadgARR started)
	// gets the full answer once: the same revision, which it does not
	// apply again.
	told, _ := a.toldURL.Load(v.ID)
	news := a.conf().BaseURL != nil && told != p.URL
	if r.Header.Get("If-None-Match") == etag && !news {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	a.toldURL.Store(v.ID, p.URL)
	writeJSON(w, http.StatusOK, p)
}

// POST /sync/{token}/report: how the last sync went.
func (a *App) syncReport(w http.ResponseWriter, r *http.Request) {
	v := a.serverFor(w, r)
	if v == nil {
		return
	}
	var rep SyncReport
	if err := json.NewDecoder(io.LimitReader(r.Body, maxReportBody)).Decode(&rep); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	if r := []rune(rep.Message); len(r) > 2000 {
		rep.Message = string(r[:2000])
	}
	if len(rep.Revision) > 64 || len(rep.Plugin) > 40 {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	rep.At = time.Now().UTC()
	if err := a.store.SetServerReport(r.Context(), v, rep); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errLinkInvalid)
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.keepApplied(r.Context(), v, rep)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Thanks."})
}

// legacyPlugin says whether a plug-in (its User-Agent,
// "silo-plugin-badgarr/0.9.14", or its version) is older than 0.9.15, the
// first that knows the badges beyond badgekit.LegacyBadges. An unknown one
// counts as current, and so does 0.1.0, the manifest's own version, which a
// plug-in built without a release version reports.
func legacyPlugin(plugin string) bool { return pluginBefore(plugin, 0, 9, 15) }

// pluginBefore says whether a plug-in (its User-Agent or version) is older
// than major.minor.patch. An unknown one counts as current, and so does
// 0.1.0, the manifest's own version, which a plug-in built without a
// release version reports.
func pluginBefore(plugin string, major, minor, patch int) bool {
	v := strings.TrimPrefix(strings.TrimPrefix(plugin, "silo-plugin-badgarr/"), "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 3 || v == "0.1.0" {
		return false
	}
	p, _, _ := strings.Cut(parts[2], "-")
	n := [3]int{}
	for i, s := range []string{parts[0], parts[1], p} {
		x, err := strconv.Atoi(s)
		if err != nil {
			return false
		}
		n[i] = x
	}
	want := [3]int{major, minor, patch}
	for i := range n {
		if n[i] != want[i] {
			return n[i] < want[i]
		}
	}
	return false
}

// hiddenValues are the blank assignments that hide a server's common
// values without an image of the badges a profile shows only with images
// (plug-in 0.9.16 and later). The server's own library values are used,
// else those of all the user's servers.
func (a *App) hiddenValues(ctx context.Context, v *Server, badges []string, list []Assignment) ([]Assignment, error) {
	lib, err := a.store.ServerLibrary(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	if len(lib) == 0 {
		if lib, err = a.store.Library(ctx, v.userID); err != nil {
			return nil, err
		}
	}
	var out []Assignment
	for _, badge := range badges {
		have := map[string]bool{}
		for _, as := range list {
			if tg, ok := badgekit.FindTarget(as.Target); ok && tg.Badge == badge {
				have[tg.Key] = true
			}
		}
		out = append(out, badgekit.HiddenValues(badge, lib[badge], have)...)
	}
	return out, nil
}

// legacyOnly keeps the assignments and positions of the badges older
// plug-ins know.
// placesShown is the place the profile page shows for each badge with a
// Place choice (every badge but the on-or-off ones): the profile's own, or
// else the default the page shows. Sent whole, so Silo puts each badge where
// the page says, even one Silo kept somewhere else (from an earlier profile,
// or set in Silo itself) that the profile never moved. The plug-in moves
// only the badges Silo has an entry for.
func placesShown(chosen map[string]string) map[string]string {
	switchOnly := map[string]bool{}
	for _, b := range badgekit.SwitchBadges {
		switchOnly[b] = true
	}
	out := make(map[string]string, len(BadgeLabels))
	for badge := range BadgeLabels {
		if switchOnly[badge] {
			continue
		}
		pos := DefaultPositions[badge]
		if pos == "" {
			pos = "top-left" // the profile page's own default
		}
		out[badge] = pos
	}
	for badge, pos := range chosen {
		out[badge] = pos
	}
	return out
}

func legacyOnly(list []Assignment, positions map[string]string) ([]Assignment, map[string]string) {
	out := make([]Assignment, 0, len(list))
	for _, as := range list {
		if tg, ok := badgekit.FindTarget(as.Target); ok && badgekit.LegacyBadges[tg.Badge] {
			out = append(out, as)
		}
	}
	var pos map[string]string
	if positions != nil {
		pos = map[string]string{}
		for badge, at := range positions {
			if badgekit.LegacyBadges[badge] {
				pos[badge] = at
			}
		}
	}
	return out, pos
}
