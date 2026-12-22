package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Connections: the services BadgARR gets ratings and logos from. An admin
// enters a key on Settings › Connections, kept in BadgARR's database and
// never sent back to a browser; without one, a key set in Docker (the
// environment) is used.

type provider struct {
	ID, Name, Env, Role string
	setting             string
	maxLen              int
}

var providers = []provider{
	{ID: "mdblist", Name: "MDBList", Env: "MDBLIST_API_KEY", setting: "provider.mdblist.key", maxLen: 100,
		Role: "Gives Silo the IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores (extra ratings), and the web player's vote counts."},
	{ID: "trakt", Name: "Trakt", Env: "TRAKT_CLIENT_ID", setting: "provider.trakt.clientId", maxLen: 100,
		Role: "Takes Trakt's own score from Trakt instead of MDBList's copy. Needs MDBList."},
	{ID: "tmdb", Name: "TMDB", Env: "TMDB_API_KEY", setting: "provider.tmdb.key", maxLen: 400,
		Role: "Studio and network logos for your profiles, and posters for typed file names and the samples."},
}

func providerByID(id string) (provider, bool) {
	for _, p := range providers {
		if p.ID == id {
			return p, true
		}
	}
	return provider{}, false
}

func (a *App) envKey(id string) string {
	switch id {
	case "mdblist":
		return a.cfg.MDBListKey
	case "trakt":
		return a.cfg.TraktClientID
	case "tmdb":
		return a.cfg.TMDBKey
	}
	return ""
}

// providerKey is the key in use for a service, and where it comes from:
// "badgarr" (entered on the Connections page), "docker" or "" (none).
func (a *App) providerKey(ctx context.Context, id string) (key, from string) {
	if p, ok := providerByID(id); ok {
		if k, err := a.store.AppSetting(ctx, p.setting); err == nil && k != "" {
			return k, "badgarr"
		}
	}
	if k := a.envKey(id); k != "" {
		return k, "docker"
	}
	return "", ""
}

func (a *App) tmdbKey(ctx context.Context) string {
	k, _ := a.providerKey(ctx, "tmdb")
	return k
}

// ratingsLookup is the extra ratings lookup for the keys in use: the one
// made at start from Docker's keys, or one for the keys entered on the
// website (made again when they change). nil when there is no MDBList key.
func (a *App) ratingsLookup(ctx context.Context) *extraRatings {
	key, from := a.providerKey(ctx, "mdblist")
	trakt, traktFrom := a.providerKey(ctx, "trakt")
	if a.ratings != nil && from != "badgarr" && traktFrom != "badgarr" {
		return a.ratings
	}
	if key == "" {
		return nil
	}
	a.keyedMu.Lock()
	defer a.keyedMu.Unlock()
	if x := a.keyedRatings; x != nil && x.key == key && x.traktID == trakt {
		return x
	}
	a.keyedRatings = newExtraRatings(&Config{MDBListKey: key, TraktClientID: trakt}, a.store)
	return a.keyedRatings
}

// keyedLookups holds the lookup made for keys entered on the website.
type keyedLookups struct {
	keyedMu      sync.Mutex
	keyedRatings *extraRatings
}

// providerState is one service on the Connections page.
type providerState struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	Env  string `json:"env"`
	// From is where the key in use comes from: badgarr, docker or "".
	// Docker: Docker sets one too, used when the website's is removed.
	From   string `json:"from"`
	Docker bool   `json:"docker"`
	// Hint is the key's last characters, for admins, so they can tell keys
	// apart; never the key.
	Hint   string `json:"hint,omitempty"`
	Status any    `json:"status,omitempty"`
}

// GET /api/connections: the services and whether each is set.
func (a *App) listConnections(w http.ResponseWriter, r *http.Request, u *User) {
	out := make([]providerState, 0, len(providers))
	for _, p := range providers {
		key, from := a.providerKey(r.Context(), p.ID)
		st := providerState{ID: p.ID, Name: p.Name, Role: p.Role, Env: p.Env, From: from, Docker: a.envKey(p.ID) != ""}
		if u.IsAdmin && len(key) >= 8 {
			st.Hint = "…" + key[len(key)-4:]
		}
		if v, ok := a.providerStatus.Load(p.ID); ok && u.IsAdmin {
			st.Status = v
		}
		out = append(out, st)
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": out, "canEdit": u.IsAdmin})
}

// PUT /api/connections/{id} (admins): {"key": "..."}; "" removes it.
func (a *App) setConnection(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, errors.New("only an admin can change BadgARR's connections"))
		return
	}
	p, ok := providerByID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such service"))
		return
	}
	var body struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	key := strings.TrimSpace(body.Key)
	if len(key) > p.maxLen || strings.IndexFunc(key, func(c rune) bool { return c > unicode.MaxASCII || unicode.IsSpace(c) || !unicode.IsPrint(c) }) >= 0 {
		writeError(w, http.StatusUnprocessableEntity, fmt.Errorf("that does not look like a %s key", p.Name))
		return
	}
	if err := a.store.SetAppSetting(r.Context(), p.setting, key); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.providerStatus.Delete(p.ID)
	slog.Info("a service key was changed on the website", "service", p.ID, "removed", key == "", "by", u.ID)
	msg, docker := p.Name+" key saved.", a.envKey(p.ID) != ""
	switch {
	case key == "" && docker:
		msg = p.Name + " key removed. BadgARR uses Docker's " + p.Env + " again."
	case key == "":
		msg = p.Name + " key removed."
	case docker:
		msg += " It is used instead of Docker's " + p.Env + "."
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

// connectionTest is a service's answer to a test, kept for the page.
type connectionTest struct {
	OK      bool      `json:"ok"`
	Warn    bool      `json:"warn,omitempty"` // it works, but the message needs a look
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

// POST /api/connections/{id}/test (admins): asks the service once with
// the key in use.
func (a *App) testConnection(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, errors.New("only an admin can test BadgARR's connections"))
		return
	}
	p, ok := providerByID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such service"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	key, _ := a.providerKey(ctx, p.ID)
	res := connectionTest{At: time.Now().UTC()}
	switch {
	case key == "":
		res.Message = "No key is set."
	case p.ID == "mdblist":
		x := newExtraRatings(&Config{MDBListKey: key}, a.store)
		x.http = a.fetchClient(30 * time.Second)
		if _, err := x.mdblist(ctx, "movie", "imdb", []string{"tt0111161"}); err != nil {
			res.Message = "MDBList refused or did not answer: " + err.Error()
		} else {
			res.OK, res.Message = true, "MDBList answered with ratings."
		}
	case p.ID == "trakt":
		x := newExtraRatings(&Config{MDBListKey: "-", TraktClientID: key}, a.store)
		x.http = a.fetchClient(30 * time.Second)
		// The Shawshank Redemption: a title Trakt always rates.
		if rs, found, err := x.trakt(ctx, "movie", "imdb", "tt0111161"); err != nil {
			res.Message = "Trakt refused or did not answer: " + err.Error()
		} else if !found {
			res.Message = "Trakt answered, but with no score for The Shawshank Redemption (tt0111161), which it rates."
		} else {
			res.OK, res.Message = true, fmt.Sprintf("Trakt answered with a score: %.0f/100 from %d votes for The Shawshank Redemption.", rs.Score, rs.Votes)
		}
	case p.ID == "tmdb":
		var cfg struct {
			Images any `json:"images"`
		}
		if err := a.tmdbGetWith(ctx, key, "/configuration", nil, &cfg); err != nil {
			res.Message = "TMDB refused or did not answer: " + err.Error()
		} else {
			res.OK, res.Message = true, "TMDB answered."
		}
	}
	a.providerStatus.Store(p.ID, res)
	writeJSON(w, http.StatusOK, res)
}

// fetchClient is a plain client for a service's public API.
func (a *App) fetchClient(timeout time.Duration) *http.Client { return &http.Client{Timeout: timeout} }
