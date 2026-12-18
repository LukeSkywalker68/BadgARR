package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Extra ratings (optional, MDBLIST_API_KEY): Metacritic, Letterboxd, Trakt
// and Roger Ebert scores for the plug-in's ratings provider in Silo. The
// Docker owner sets the MDBList key (and, for current Trakt figures,
// TRAKT_CLIENT_ID); the keys stay in this container. The plug-in asks
// through its sync link (POST /sync/{token}/ratings) and gets one answer per
// title on Silo's 0-100 scale.
//
// MDBList's free terms cover personal use: your own key for your own
// self-hosted servers. So only Silo servers that belong to an admin of this
// BadgARR are served, and answers are kept for 7 days, as MDBList allows.

const extraRatingsSchema = `
CREATE TABLE IF NOT EXISTS extra_ratings (
  key TEXT PRIMARY KEY,
  data TEXT NOT NULL,
  fetched_at INTEGER NOT NULL
);
`

const (
	ratingsCacheFor  = 7 * 24 * time.Hour
	maxMDBListAnswer = 32 << 20 // 100 full media items
	traktParallel    = 4
)

// The services' addresses (vars for tests).
var (
	mdblistAPI = "https://api.mdblist.com"
	traktAPI   = "https://api.trakt.tv"
)

var (
	imdbIDPattern = regexp.MustCompile(`^tt\d{5,10}$`)
	tmdbIDPattern = regexp.MustCompile(`^[1-9]\d{0,9}$`)
)

// toHundred turns a source's own figure into Silo's 0-100 scale, for when
// MDBList sends no 0-100 score of its own.
var toHundred = map[string]float64{"metacritic": 1, "letterboxd": 20, "trakt": 1, "rogerebert": 25}

// extraRatings looks scores up and keeps them.
type extraRatings struct {
	key, traktID string
	http         *http.Client
	store        *Store

	mu           sync.Mutex
	blockedUntil time.Time // MDBList's limit is spent until then
	warned       time.Time // when the spent quota was last logged
}

func newExtraRatings(cfg *Config, store *Store) *extraRatings {
	if cfg.MDBListKey == "" {
		return nil
	}
	return &extraRatings{key: cfg.MDBListKey, traktID: cfg.TraktClientID, store: store, http: &http.Client{Timeout: 45 * time.Second}}
}

// ratingsError is a lookup failure with its code (badgekit.Ratings*).
type ratingsError struct{ code, msg string }

func (e *ratingsError) Error() string { return e.msg }

func codeOf(err error) string {
	var re *ratingsError
	if errors.As(err, &re) {
		return re.code
	}
	return badgekit.RatingsDown
}

// lookupID is the ID a title is looked up by: IMDb when Silo has it (MDBList
// and Trakt both take it directly), else TMDB.
func lookupID(it badgekit.RatingsLookup) (provider, id string, ok bool) {
	if it.Kind != "movie" && it.Kind != "show" {
		return "", "", false
	}
	if imdbIDPattern.MatchString(it.IMDb) {
		return "imdb", it.IMDb, true
	}
	if tmdbIDPattern.MatchString(it.TMDB) {
		return "tmdb", it.TMDB, true
	}
	return "", "", false
}

func cacheKey(kind, provider, id string) string { return kind + ":" + provider + ":" + id }

// Lookup answers each title: from the cache, else from MDBList (and Trakt).
// A failure is reported per title, so the cached ones still get answers.
func (x *extraRatings) Lookup(ctx context.Context, items []badgekit.RatingsLookup) []badgekit.RatingsResult {
	out := make([]badgekit.RatingsResult, len(items))
	type group struct{ kind, provider string }
	groups := map[group][]int{}
	ids := make([]string, len(items))
	for i, it := range items {
		provider, id, ok := lookupID(it)
		if !ok {
			out[i].Error = badgekit.RatingsBad
			continue
		}
		ids[i] = id
		if src, ok := x.cached(ctx, cacheKey(it.Kind, provider, id)); ok {
			out[i].Sources = src
			continue
		}
		g := group{it.Kind, provider}
		groups[g] = append(groups[g], i)
	}
	for g, list := range groups {
		want := make([]string, 0, len(list))
		for _, i := range list {
			want = append(want, ids[i])
		}
		found, err := x.mdblist(ctx, g.kind, g.provider, want)
		if err != nil {
			for _, i := range list {
				out[i].Error = codeOf(err)
			}
			continue
		}
		answers := make([]map[string]badgekit.RatingScore, len(list))
		for n, i := range list {
			answers[n] = found[ids[i]]
			if answers[n] == nil {
				answers[n] = map[string]badgekit.RatingScore{}
			}
		}
		if x.traktID != "" {
			x.addTrakt(ctx, g.kind, g.provider, list, ids, answers)
		}
		for n, i := range list {
			out[i].Sources = answers[n]
			x.keep(ctx, cacheKey(g.kind, g.provider, ids[i]), answers[n])
		}
	}
	return out
}

// ---------- the cache

func (x *extraRatings) cached(ctx context.Context, key string) (map[string]badgekit.RatingScore, bool) {
	var data string
	var at int64
	err := x.store.db.QueryRowContext(ctx, `SELECT data, fetched_at FROM extra_ratings WHERE key = ?`, key).Scan(&data, &at)
	if err != nil || time.Since(time.Unix(at, 0)) > ratingsCacheFor {
		return nil, false
	}
	out := map[string]badgekit.RatingScore{}
	if json.Unmarshal([]byte(data), &out) != nil {
		return nil, false
	}
	return out, true
}

func (x *extraRatings) keep(ctx context.Context, key string, src map[string]badgekit.RatingScore) {
	data, err := json.Marshal(src)
	if err != nil {
		return
	}
	if _, err := x.store.db.ExecContext(ctx, `INSERT INTO extra_ratings (key, data, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at`, key, string(data), time.Now().Unix()); err != nil {
		slog.Warn("extra ratings: cache", "err", err)
	}
}

// CleanupRatings drops answers older than MDBList lets them be kept.
func (s *Store) CleanupRatings(ctx context.Context) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM extra_ratings WHERE fetched_at < ?`, time.Now().Add(-ratingsCacheFor).Unix())
}

// ---------- MDBList

// mdblistItem is the part of an MDBList media item used here.
type mdblistItem struct {
	IDs struct {
		IMDb string          `json:"imdb"`
		TMDB json.RawMessage `json:"tmdb"` // a number, sometimes a string
	} `json:"ids"`
	Ratings []struct {
		Source string   `json:"source"`
		Value  *float64 `json:"value"`
		Score  *float64 `json:"score"`
		Votes  *float64 `json:"votes"`
	} `json:"ratings"`
}

// mdblist looks titles up in one batch, by ID: the sources each one has.
// A title MDBList does not know is missing from the map.
func (x *extraRatings) mdblist(ctx context.Context, kind, provider string, ids []string) (map[string]map[string]badgekit.RatingScore, error) {
	if until := x.blocked(); !until.IsZero() {
		return nil, &ratingsError{badgekit.RatingsQuota, "MDBList's limit is spent until " + until.UTC().Format(time.RFC3339)}
	}
	list := make([]any, 0, len(ids))
	for _, id := range ids {
		if provider == "tmdb" {
			n, _ := strconv.ParseInt(id, 10, 64)
			list = append(list, n)
		} else {
			list = append(list, id)
		}
	}
	body, _ := json.Marshal(map[string]any{"ids": list})
	endpoint := fmt.Sprintf("%s/%s/%s/?apikey=%s", mdblistAPI, provider, kind, url.QueryEscape(x.key))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := x.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &ratingsError{badgekit.RatingsDown, "MDBList did not answer"} // without the address, which holds the key
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMDBListAnswer+1))
	if err != nil || len(data) > maxMDBListAnswer {
		return nil, &ratingsError{badgekit.RatingsDown, "MDBList's answer could not be read"}
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		x.block(resp.Header, data)
		return nil, &ratingsError{badgekit.RatingsQuota, "MDBList's limit is spent"}
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, &ratingsError{badgekit.RatingsKey, "MDBList refused the API key (MDBLIST_API_KEY)"}
	case resp.StatusCode != http.StatusOK:
		return nil, &ratingsError{badgekit.RatingsDown, "MDBList answered " + resp.Status}
	}
	var items []mdblistItem
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, &ratingsError{badgekit.RatingsDown, "MDBList's answer could not be read"}
	}
	out := map[string]map[string]badgekit.RatingScore{}
	for _, it := range items {
		id := it.IDs.IMDb
		if provider == "tmdb" {
			id = strings.Trim(string(it.IDs.TMDB), `"`)
		}
		if id == "" {
			continue
		}
		src := map[string]badgekit.RatingScore{}
		for _, r := range it.Ratings {
			if score, ok := hundredScore(r.Source, r.Score, r.Value); ok {
				rs := badgekit.RatingScore{Score: score}
				if r.Votes != nil && *r.Votes > 0 {
					rs.Votes = int64(*r.Votes)
				}
				src[r.Source] = rs
			}
		}
		out[id] = src
	}
	return out, nil
}

// hundredScore is a source's score on the 0-100 scale: MDBList's own when
// it sends one, else the source's figure converted. Only the sources
// BadgARR declares to Silo count.
func hundredScore(source string, score, value *float64) (float64, bool) {
	k, wanted := toHundred[source]
	if !wanted {
		return 0, false
	}
	var v float64
	switch {
	case score != nil:
		v = *score
	case value != nil:
		v = *value * k
		if source == "trakt" && *value <= 10 {
			v = *value * 10
		}
	default:
		return 0, false
	}
	if math.IsNaN(v) || v <= 0 || v > 100 {
		return 0, false
	}
	return math.Round(v*10) / 10, true
}

// block remembers a spent limit: until MDBList's Retry-After, or for the
// daily one until its reset at midnight UTC.
func (x *extraRatings) block(h http.Header, body []byte) {
	until := time.Now().Add(time.Minute)
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s > 0 {
		until = time.Now().Add(time.Duration(s) * time.Second)
	} else if r, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && r > 0 {
		until = time.Unix(r, 0)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.blockedUntil = until
	if time.Since(x.warned) > time.Hour {
		x.warned = time.Now()
		slog.Warn("extra ratings: MDBList's limit is spent; Silo asks again later", "until", until.UTC().Format(time.RFC3339), "daily", bytes.Contains(body, []byte("Daily")))
	}
}

func (x *extraRatings) blocked() time.Time {
	x.mu.Lock()
	defer x.mu.Unlock()
	if time.Now().Before(x.blockedUntil) {
		return x.blockedUntil
	}
	return time.Time{}
}

// ---------- Trakt

// addTrakt replaces MDBList's copy of Trakt's rating, which Trakt no longer
// updates, with Trakt's own. A failure keeps MDBList's figure.
func (x *extraRatings) addTrakt(ctx context.Context, kind, provider string, list []int, ids []string, answers []map[string]badgekit.RatingScore) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, traktParallel)
	for n, i := range list {
		wg.Add(1)
		slots <- struct{}{}
		go func(n int, id string) {
			defer wg.Done()
			defer func() { <-slots }()
			rs, ok, err := x.trakt(ctx, kind, provider, id)
			if err != nil {
				slog.Debug("extra ratings: Trakt", "err", err)
				return
			}
			if ok {
				mu.Lock()
				answers[n]["trakt"] = rs
				mu.Unlock()
			}
		}(n, ids[i])
	}
	wg.Wait()
}

// trakt is Trakt's community rating of a title: by IMDb ID, or by the Trakt
// ID its TMDB ID leads to.
func (x *extraRatings) trakt(ctx context.Context, kind, provider, id string) (badgekit.RatingScore, bool, error) {
	plural := kind + "s"
	if provider == "tmdb" {
		// Each hit is {"type": "show", "show": {"ids": {...}}}.
		var found []map[string]json.RawMessage
		ok, err := x.traktGet(ctx, "/search/tmdb/"+id+"?type="+kind, &found)
		if err != nil || !ok {
			return badgekit.RatingScore{}, false, err
		}
		id = ""
		for _, f := range found {
			var hit struct {
				IDs struct {
					Trakt int64 `json:"trakt"`
				} `json:"ids"`
			}
			if json.Unmarshal(f[kind], &hit) == nil && hit.IDs.Trakt > 0 {
				id = strconv.FormatInt(hit.IDs.Trakt, 10)
				break
			}
		}
		if id == "" {
			return badgekit.RatingScore{}, false, nil
		}
	}
	var r struct {
		Rating float64 `json:"rating"`
		Votes  int64   `json:"votes"`
	}
	ok, err := x.traktGet(ctx, "/"+plural+"/"+url.PathEscape(id)+"/ratings", &r)
	if err != nil || !ok || r.Votes <= 0 || r.Rating <= 0 || r.Rating > 10 {
		return badgekit.RatingScore{}, false, err
	}
	return badgekit.RatingScore{Score: math.Round(r.Rating*100) / 10, Votes: r.Votes}, true, nil
}

// traktGet reads one Trakt answer: false when Trakt does not know the title.
func (x *extraRatings) traktGet(ctx context.Context, path string, into any) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, traktAPI+path, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("trakt-api-key", x.traktID)
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := x.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("Trakt answered %s", resp.Status)
	}
	return true, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into)
}

// ---------- the sync link

// UserIsAdmin says whether a user is an admin of this BadgARR.
func (s *Store) UserIsAdmin(ctx context.Context, id int64) (bool, error) {
	var admin bool
	err := s.db.QueryRowContext(ctx, `SELECT is_admin FROM users WHERE id = ?`, id).Scan(&admin)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return admin, err
}

// POST /sync/{token}/ratings (the plug-in's ratings provider)
func (a *App) syncRatings(w http.ResponseWriter, r *http.Request) {
	v := a.serverForLimit(w, r, a.ratingsLimit)
	if v == nil {
		return
	}
	refuse := func(status int, code, msg string) {
		writeJSON(w, status, map[string]string{"error": msg, "code": code})
	}
	if a.ratings == nil {
		refuse(http.StatusServiceUnavailable, badgekit.RatingsOff, "Extra ratings are off on this BadgARR: its owner sets MDBLIST_API_KEY to turn them on.")
		return
	}
	admin, err := a.store.UserIsAdmin(r.Context(), v.userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !admin {
		refuse(http.StatusServiceUnavailable, badgekit.RatingsOff, "On this BadgARR, extra ratings serve its admins' Silo servers only.")
		return
	}
	var req badgekit.RatingsRequest
	if err := readJSON(r, &req); err != nil || len(req.Items) == 0 || len(req.Items) > badgekit.MaxRatingsLookups {
		writeError(w, http.StatusBadRequest, fmt.Errorf("send 1 to %d titles", badgekit.MaxRatingsLookups))
		return
	}
	writeJSON(w, http.StatusOK, badgekit.RatingsResponse{Results: a.ratings.Lookup(r.Context(), req.Items)})
}

// ratingsStatus says on the Rating Icons page whether extra ratings are on
// and whether they serve this user's servers.
type ratingsStatus struct {
	On    bool `json:"on"`
	Trakt bool `json:"trakt"`
	Mine  bool `json:"mine"`
}

func (a *App) ratingsStatusFor(u *User) ratingsStatus {
	if a.ratings == nil {
		return ratingsStatus{}
	}
	return ratingsStatus{On: true, Trakt: a.ratings.traktID != "", Mine: u.IsAdmin}
}
