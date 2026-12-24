package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

// GET /api/me
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	c := a.conf()
	writeJSON(w, http.StatusOK, map[string]any{
		"user":    userOf(r),
		"version": version,
		"signIn": map[string]any{
			"github": c.HasGitHub(),
			"google": c.HasGoogle(),
			"email":  true,
			"oidc":   oidcName(c),
		},
		"emailByLog":   !c.HasSMTP(),
		"posterLookup": a.tmdbKey(r.Context()) != "",
		"signups":      a.cfg.Signups,
		"inviteOnly":   a.inviteOnly(r.Context()),
		"passwordMin":  pwMin,
	})
}

// GET /api/packs[?refresh=1]: the nuviobadges.com pack list. Anyone may
// browse it; only an admin may force a refresh.
func (a *App) listPacks(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	refresh := r.URL.Query().Get("refresh") == "1" && u != nil && u.IsAdmin
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	cat, err := a.catalog.Get(ctx, refresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

// mayOpen says whether this request may download a pack address: catalog
// packs for anyone, any other address only when signed in.
func (a *App) mayOpen(r *http.Request, packURL string) error {
	if userOf(r) != nil {
		return nil
	}
	clean, err := cleanURL(packURL)
	if err != nil {
		return err
	}
	if a.catalog.Has(r.Context(), clean, packURL) {
		return nil
	}
	return errors.New("sign in to open packs that are not listed on nuviobadges.com")
}

type packResponse struct {
	URL     string        `json:"url"`
	Groups  []NuvioGroup  `json:"groups"`
	Filters []NuvioFilter `json:"filters"`
	Broken  []string      `json:"broken,omitempty"`
}

// GET /api/pack?url=...
func (a *App) getPack(w http.ResponseWriter, r *http.Request) {
	packURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if err := a.mayOpen(r, packURL); err != nil {
		writeError(w, http.StatusUnauthorized, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	cp, err := a.packs.Get(ctx, packURL)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	// A pack shared as a bare list of filters has no groups: send [] rather
	// than null.
	groups := cp.Pack.Groups
	if groups == nil {
		groups = []NuvioGroup{}
	}
	writeJSON(w, http.StatusOK, packResponse{URL: packURL, Groups: groups, Filters: cp.Pack.Filters, Broken: cp.Broken})
}

// POST /api/test {url, names: [...], kinds?} → {matches: [[badge index...], ...]}
// and, with kinds, {kinds: {badge index: Silo badge id}} of the matches: where
// on a poster each goes.
// runs the pack's patterns against release names, the way Nuvio does.
func (a *App) testPack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL   string   `json:"url"`
		Names []string `json:"names"`
		Kinds bool     `json:"kinds"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(body.Names) == 0 || len(body.Names) > 8 {
		writeError(w, http.StatusBadRequest, errors.New("send 1 to 8 release names"))
		return
	}
	if err := a.mayOpen(r, body.URL); err != nil {
		writeError(w, http.StatusUnauthorized, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	cp, err := a.packs.Get(ctx, body.URL)
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	out := make([][]int, len(body.Names))
	if err := a.patterns.run(r.Context(), func(ctx context.Context) error {
		for i, n := range body.Names {
			if len(n) > 400 {
				n = n[:400]
			}
			m, err := cp.Match(ctx, n)
			if err != nil {
				return err
			}
			out[i] = m
		}
		return nil
	}); err != nil {
		writePatternError(w, err)
		return
	}
	answer := map[string]any{"matches": out}
	if body.Kinds {
		// Without them (the patterns are busy) the matches still count.
		if rows, err := a.packRows(r.Context(), cp); err == nil {
			answer["kinds"] = badgeKinds(rows, out)
		}
	}
	writeJSON(w, http.StatusOK, answer)
}

// badgeKinds says which of Silo's badges each matching badge is one of: by
// the value it is mapped to, else the first one its pattern matches. A badge
// for something Silo has no badge for (a debrid service) is left out.
func badgeKinds(rows []Row, matches [][]int) map[int]string {
	kinds := map[int]string{}
	for _, i := range slices.Concat(matches...) {
		if i >= len(rows) {
			continue
		}
		if t := slices.Concat(rows[i].Targets, rows[i].Candidates); len(t) > 0 {
			kinds[i], _, _ = strings.Cut(t[0], "|")
		}
	}
	return kinds
}

// writePatternError answers a request whose pack patterns did not finish.
func writePatternError(w http.ResponseWriter, err error) {
	if errors.Is(err, errPatternBudget) {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	w.Header().Set("Retry-After", "10")
	writeError(w, http.StatusServiceUnavailable, errPatternsBusy)
}

// GET /api/favorites
func (a *App) getFavorites(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Favorites(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"favorites": list})
}

// POST /api/favorites {pack, on}
func (a *App) setFavorite(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Pack string `json:"pack"`
		On   bool   `json:"on"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	body.Pack = strings.TrimSpace(body.Pack)
	if body.Pack == "" || len(body.Pack) > 2048 {
		writeError(w, http.StatusBadRequest, errors.New("no pack named"))
		return
	}
	if err := a.store.SetFavorite(r.Context(), u.ID, body.Pack, body.On); errors.Is(err, errTooManyFavorites) {
		writeError(w, http.StatusBadRequest, err)
		return
	} else if err != nil {
		// The database's own words stay in BadgARR's log.
		slog.Error("favorites: not saved", "user", u.ID, "err", err)
		writeError(w, http.StatusInternalServerError, plainError("BadgARR could not save the favorite; try again in a moment"))
		return
	}
	a.getFavorites(w, r, u)
}

// oidcName is the single sign-on button's name, or "" when it is not set up.
func oidcName(c *Config) string {
	if !c.HasOIDC() {
		return ""
	}
	return c.OIDCName
}
