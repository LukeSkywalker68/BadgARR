package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Studio and network logos (optional, with TMDB_API_KEY): the profile page
// draws the badge of a studio or network from the company's logo on TMDB.
// The plug-in sends, with each studio and network of the library, the TMDB
// ID of a title that has it first (badgekit.LibraryValue); that title's
// details name its companies with their logos. A studio with no such title
// is looked up by name. Only the logo's address is kept; the page loads the
// image through /api/image, and the badge made from it is the admin's to use.

// logoCache keeps answers (a logo address, or none) for a day.
type logoCache struct {
	mu sync.Mutex
	m  map[string]logoEntry
}

type logoEntry struct {
	image string
	at    time.Time
}

const logoCacheFor = 24 * time.Hour

var errTMDBNotFound = errors.New("TMDB does not know it")

// tmdbGet reads one TMDB answer into into, with the TMDB key in use.
func (a *App) tmdbGet(ctx context.Context, path string, q url.Values, into any) error {
	return a.tmdbGetWith(ctx, a.tmdbKey(ctx), path, q, into)
}

func (a *App) tmdbGetWith(ctx context.Context, key, path string, q url.Values, into any) error {
	if q == nil {
		q = url.Values{}
	}
	bearer := strings.Count(key, ".") == 2 && len(key) > 60 // an API Read Access Token
	if !bearer {
		q.Set("api_key", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.posters.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := a.posters.http.Do(req)
	if err != nil {
		return errors.New("TMDB did not answer") // without the address, which may hold the key
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errTMDBNotFound
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("TMDB refused its key (Settings › Connections, or TMDB_API_KEY in Docker)")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("TMDB answered %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(into)
}

// tmdbCompany is a production company or network as TMDB lists it.
type tmdbCompany struct {
	Name     string `json:"name"`
	LogoPath string `json:"logo_path"`
}

// logoOf is the logo address of the company called name in list.
func logoOf(list []tmdbCompany, name string) string {
	for _, c := range list {
		p := strings.TrimPrefix(c.LogoPath, "/")
		if strings.EqualFold(strings.TrimSpace(c.Name), name) && p != "" && !strings.ContainsAny(p, "/\\?#") && p != ".." {
			return "https://image.tmdb.org/t/p/w500/" + url.PathEscape(p)
		}
	}
	return ""
}

// findLogo finds the logo of a studio or network: through the title with
// TMDB ID id, else (a studio) by name.
func (a *App) findLogo(ctx context.Context, badge, name, id string) (string, error) {
	if id != "" {
		path, field := "/movie/"+id, "production_companies"
		if badge == "network" {
			path, field = "/tv/"+id, "networks"
		}
		var d map[string]json.RawMessage
		err := a.tmdbGet(ctx, path, nil, &d)
		if err != nil && !errors.Is(err, errTMDBNotFound) {
			return "", err
		}
		var list []tmdbCompany
		if err == nil && json.Unmarshal(d[field], &list) == nil {
			if image := logoOf(list, name); image != "" {
				return image, nil
			}
		}
	}
	if badge != "studio" {
		return "", nil
	}
	var s struct {
		Results []tmdbCompany `json:"results"`
	}
	if err := a.tmdbGet(ctx, "/search/company", url.Values{"query": {name}}, &s); err != nil && !errors.Is(err, errTMDBNotFound) {
		return "", err
	}
	return logoOf(s.Results, name), nil
}

// GET /api/logo?badge=studio|network&name=…&tmdb=…: {"image": address}.
func (a *App) logo(w http.ResponseWriter, r *http.Request, u *User) {
	if a.tmdbKey(r.Context()) == "" {
		writeError(w, http.StatusNotImplemented, errors.New("no logo service is set up: an admin adds a TMDB key under Settings › Connections (or TMDB_API_KEY in Docker)"))
		return
	}
	q := r.URL.Query()
	badge, name, id := q.Get("badge"), q.Get("name"), q.Get("tmdb")
	if (badge != "studio" && badge != "network") || !badgekit.ValidOpenKey(name) || (id != "" && !tmdbIDPattern.MatchString(id)) {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	key := badge + "|" + strings.ToLower(name) + "|" + id
	c := &a.logos
	c.mu.Lock()
	e, ok := c.m[key]
	c.mu.Unlock()
	if !ok || time.Since(e.at) > logoCacheFor {
		image, err := a.findLogo(r.Context(), badge, name, id)
		if err != nil {
			writeError(w, http.StatusBadGateway, err)
			return
		}
		e = logoEntry{image: image, at: time.Now()}
		c.mu.Lock()
		if c.m == nil || len(c.m) > 5000 {
			c.m = map[string]logoEntry{}
		}
		c.m[key] = e
		c.mu.Unlock()
	}
	if e.image == "" {
		writeError(w, http.StatusNotFound, errors.New("no logo found"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"image": e.image})
}
