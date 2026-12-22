package main

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Checking one title's extra ratings (Rating Icons page, admins): MDBList's
// and Trakt's own answers, asked afresh, next to the ones BadgARR kept and
// what it now answers Silo for the title, so a missing score can be traced
// to where it is lost. The fresh answers replace the kept ones, so Silo gets
// them the next time it asks for the title.

// checkPart is one service's side of a check.
type checkPart struct {
	// Asked is false when the service was not asked (Trakt without a
	// client ID).
	Asked   bool                            `json:"asked"`
	Error   string                          `json:"error,omitempty"`
	Sources map[string]badgekit.RatingScore `json:"sources"`
	// Kept is the answer BadgARR had kept for the title before the check.
	Kept   map[string]badgekit.RatingScore `json:"kept,omitempty"`
	KeptAt *time.Time                      `json:"keptAt,omitempty"`
}

type ratingsCheck struct {
	Kind     string    `json:"kind"`
	Provider string    `json:"provider"` // imdb or tmdb: the ID it was looked up by
	ID       string    `json:"id"`
	MDBList  checkPart `json:"mdblist"`
	Trakt    checkPart `json:"trakt"`
	// Silo is what BadgARR answers Silo for the title after the check.
	Silo map[string]badgekit.RatingScore `json:"silo"`
}

// checkTitle reads the title a check is for: an IMDb ID (tt0111161), or a
// TMDB ID (278, or tmdb:278).
func checkTitle(kind, id string) (badgekit.RatingsLookup, bool) {
	it := badgekit.RatingsLookup{Kind: kind}
	id = strings.TrimSpace(id)
	switch {
	case imdbIDPattern.MatchString(id):
		it.IMDb = id
	case tmdbIDPattern.MatchString(strings.TrimPrefix(strings.ToLower(id), "tmdb:")):
		it.TMDB = strings.TrimPrefix(strings.ToLower(id), "tmdb:")
	default:
		return it, false
	}
	_, _, ok := lookupID(it)
	return it, ok
}

// POST /api/rating-icons/check {kind, id} (admins)
func (a *App) checkRatings(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, errors.New("only an admin can check the extra ratings"))
		return
	}
	x := a.ratingsLookup(r.Context())
	if x == nil {
		writeError(w, http.StatusConflict, errors.New("extra ratings are off: add an MDBList key under Connections first"))
		return
	}
	var req struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	it, ok := checkTitle(req.Kind, req.ID)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, errors.New("pick Movie or Show and give an IMDb ID (tt0111161) or a TMDB ID (278)"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, x.check(ctx, it))
}

// check asks MDBList and Trakt afresh about one title (lookupID must
// accept it).
func (x *extraRatings) check(ctx context.Context, it badgekit.RatingsLookup) ratingsCheck {
	provider, id, _ := lookupID(it)
	key, mkey := cacheKey(it.Kind, provider, id), mdblistKey(it.Kind, provider, id)
	out := ratingsCheck{Kind: it.Kind, Provider: provider, ID: id}
	kept := func(p *checkPart, table, key string) {
		if src, at, ok := x.cachedEntry(ctx, table, key); ok {
			p.Kept, p.KeptAt = src, &at
		}
	}

	kept(&out.MDBList, "extra_ratings", mkey)
	out.MDBList.Asked = true
	mdb := out.MDBList.Kept
	if found, err := x.mdblist(ctx, it.Kind, provider, []string{id}); err != nil {
		out.MDBList.Error = err.Error()
	} else {
		mdb = found[id]
		if mdb == nil {
			mdb = map[string]badgekit.RatingScore{}
		}
		out.MDBList.Sources = mdb
		x.keep(ctx, "extra_ratings", mkey, mdb)
	}

	var trakt map[string]badgekit.RatingScore
	if x.traktID == "" {
		out.Trakt.Error = "Trakt is not connected (Settings › Connections), so Trakt's score comes from MDBList's copy"
	} else {
		kept(&out.Trakt, "trakt_ratings", key)
		trakt = out.Trakt.Kept
		out.Trakt.Asked = true
		rs, found, err := x.trakt(ctx, it.Kind, provider, id)
		if err != nil {
			x.traktFailed(err)
			out.Trakt.Error = err.Error()
		} else {
			x.traktWorked()
			trakt = map[string]badgekit.RatingScore{}
			if found {
				trakt["trakt"] = rs
			}
			out.Trakt.Sources = trakt
			x.keep(ctx, "trakt_ratings", key, trakt)
		}
	}

	// What Lookup answers now: MDBList's sources, with Trakt's own score in
	// place of MDBList's copy when Trakt gave one.
	out.Silo = maps.Clone(mdb)
	if out.Silo == nil {
		out.Silo = map[string]badgekit.RatingScore{}
	}
	if rs, ok := trakt["trakt"]; ok {
		out.Silo["trakt"] = rs
	}
	return out
}
