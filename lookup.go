package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Poster lookup (optional, with TMDB_API_KEY): the live preview shows a real
// poster for a sample release or a typed file name. Posters from Silo come
// through the plug-in instead and need no key.

type posterFound struct {
	Image string `json:"image"`
	Title string `json:"title"`
	Year  int    `json:"year,omitempty"`
	Kind  string `json:"kind"`
}

type posterCache struct {
	mu   sync.Mutex
	m    map[string]posterCacheEntry
	http *http.Client
	base string // https://api.themoviedb.org/3 (a var for tests)
}

type posterCacheEntry struct {
	found *posterFound
	at    time.Time
}

var (
	reEpisode = regexp.MustCompile(`(?i)^(.*?)[ ._-]+s(\d{1,2})e(\d{1,3})`)
	reQuality = regexp.MustCompile(`(?i)^(.+?)[ ._-]+(2160p|1080p|720p|480p|4k|uhd|bluray|blu-ray|web-?dl|webrip|hdtv|remux|x26[45]|h\.?26[45])`)
	reExt     = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|m4v|ts|mov)$`)
)

// parseRelease reads a title, a year and movie or tv from a release name.
func parseRelease(name string) (title string, year int, kind string) {
	name = reExt.ReplaceAllString(strings.TrimSpace(name), "")
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.NewReplacer(".", " ", "_", " ").Replace(s)), " ")
	}
	// lastYear finds the last year in s ("Blade Runner 2049 (2017)" is 2017)
	// and the text before it. Each candidate is checked on its own, so two
	// years in a row share the separator between them (Blade.Runner.2049.2017).
	lastYear := func(s string) (string, int) {
		for i := len(s) - 4; i >= 2; i-- {
			if !strings.ContainsRune(" ._([-", rune(s[i-1])) || (i+4 < len(s) && !strings.ContainsRune(" ._)]-", rune(s[i+4]))) {
				continue
			}
			if c := s[i : i+4]; (c[:2] == "19" || c[:2] == "20") && c[2] >= '0' && c[2] <= '9' && c[3] >= '0' && c[3] <= '9' {
				y, _ := strconv.Atoi(c)
				return s[:i-1], y
			}
		}
		return s, 0
	}
	if m := reEpisode.FindStringSubmatch(name); m != nil {
		t, _ := lastYear(m[1])
		return clean(t), 0, "tv"
	}
	if t, y := lastYear(name); y > 0 {
		return clean(strings.TrimRight(t, " ._([-")), y, "movie"
	}
	if m := reQuality.FindStringSubmatch(name); m != nil {
		return clean(m[1]), 0, "movie"
	}
	return clean(name), 0, "movie"
}

func (a *App) tmdb(ctx context.Context, kind, title string, year int) (*posterFound, error) {
	q := url.Values{"query": {title}, "include_adult": {"false"}}
	if year > 0 {
		if kind == "tv" {
			q.Set("first_air_date_year", strconv.Itoa(year))
		} else {
			q.Set("year", strconv.Itoa(year))
		}
	}
	key := a.tmdbKey(ctx)
	bearer := strings.Count(key, ".") == 2 && len(key) > 60 // an API Read Access Token
	if !bearer {
		q.Set("api_key", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.posters.base+"/search/"+kind+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := a.posters.http.Do(req)
	if err != nil {
		return nil, errors.New("TMDB did not answer")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errors.New("TMDB refused its key (Settings › Connections, or TMDB_API_KEY in Docker)")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("TMDB answered %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			PosterPath   string `json:"poster_path"`
			Title        string `json:"title"`
			Name         string `json:"name"`
			ReleaseDate  string `json:"release_date"`
			FirstAirDate string `json:"first_air_date"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return nil, err
	}
	for _, r := range out.Results {
		if r.PosterPath == "" || !strings.HasPrefix(r.PosterPath, "/") {
			continue
		}
		f := &posterFound{Image: "https://image.tmdb.org/t/p/w342/" + url.PathEscape(strings.TrimPrefix(r.PosterPath, "/")), Title: r.Title, Kind: kind}
		if f.Title == "" {
			f.Title = r.Name
		}
		date := r.ReleaseDate + r.FirstAirDate
		if len(date) >= 4 {
			f.Year, _ = strconv.Atoi(date[:4])
		}
		return f, nil
	}
	return nil, nil
}

// GET /api/poster-lookup?q=<release name>
func (a *App) posterLookup(w http.ResponseWriter, r *http.Request, u *User) {
	if a.tmdbKey(r.Context()) == "" {
		writeError(w, http.StatusNotImplemented, errors.New("no poster service is set up: an admin adds a TMDB key under Settings › Connections (or TMDB_API_KEY in Docker)"))
		return
	}
	title, year, kind := parseRelease(r.URL.Query().Get("q"))
	if title == "" || len(title) > 200 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("no title in that name"))
		return
	}
	key := fmt.Sprintf("%s|%s|%d", kind, strings.ToLower(title), year)
	c := a.posters
	c.mu.Lock()
	if e, ok := c.m[key]; ok && time.Since(e.at) < 24*time.Hour {
		c.mu.Unlock()
		if e.found == nil {
			writeError(w, http.StatusNotFound, errors.New("no poster found"))
			return
		}
		writeJSON(w, http.StatusOK, e.found)
		return
	}
	c.mu.Unlock()
	if !a.ipLimit.Allow(fmt.Sprintf("poster:%d", u.ID)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many lookups; try again in a few minutes"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	found, err := a.tmdb(ctx, kind, title, year)
	if err == nil && found == nil && year > 0 {
		found, err = a.tmdb(ctx, kind, title, 0)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	c.mu.Lock()
	if len(c.m) > 1000 {
		c.m = map[string]posterCacheEntry{}
	}
	c.m[key] = posterCacheEntry{found: found, at: time.Now()}
	c.mu.Unlock()
	if found == nil {
		writeError(w, http.StatusNotFound, errors.New("no poster found"))
		return
	}
	writeJSON(w, http.StatusOK, found)
}
