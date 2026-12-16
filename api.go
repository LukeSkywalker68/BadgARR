package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
)

// GET /api/me
func (a *App) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"user":    userOf(r),
		"version": version,
		"signIn": map[string]bool{
			"github": a.cfg.HasGitHub(),
			"google": a.cfg.HasGoogle(),
			"email":  true,
		},
		"emailByLog":   !a.cfg.HasSMTP(),
		"posterLookup": a.cfg.TMDBKey != "",
		"signups":      a.cfg.Signups,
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
	if a.catalog.Has(r.Context(), clean) || a.catalog.Has(r.Context(), packURL) {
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
	writeJSON(w, http.StatusOK, packResponse{URL: packURL, Groups: cp.Pack.Groups, Filters: cp.Pack.Filters, Broken: cp.Broken})
}

// POST /api/test {url, names: [...]} → {matches: [[badge index...], ...]}
// runs the pack's patterns against release names, the way Nuvio does.
func (a *App) testPack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL   string   `json:"url"`
		Names []string `json:"names"`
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
	for i, n := range body.Names {
		if len(n) > 400 {
			n = n[:400]
		}
		out[i] = cp.Match(n)
	}
	writeJSON(w, http.StatusOK, map[string]any{"matches": out})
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
	if err := a.store.SetFavorite(r.Context(), u.ID, body.Pack, body.On); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	a.getFavorites(w, r, u)
}
