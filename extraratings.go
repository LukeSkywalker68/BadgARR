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

// Extra ratings (optional, MDBLIST_API_KEY): IMDb, Rotten Tomatoes (critics
// and audience), Metacritic, Letterboxd, Trakt and Roger Ebert scores for the
// plug-in's ratings provider in Silo. The
// Docker owner sets the MDBList key (and, for current Trakt figures,
// TRAKT_CLIENT_ID); the keys stay in this container. The plug-in asks
// through its sync link (POST /sync/{token}/ratings) and gets one answer per
// title on Silo's 0-100 scale.
//
// MDBList's free terms cover personal use: your own key for your own
// self-hosted servers. So only Silo servers that belong to an admin of this
// BadgARR are served, and answers are kept for 7 days, as MDBList allows.
//
// Trakt's own answers are kept apart from MDBList's (trakt_ratings), so a
// TRAKT_CLIENT_ID set later reaches titles already looked up without asking
// MDBList again.

const extraRatingsSchema = `
CREATE TABLE IF NOT EXISTS extra_ratings (
  key TEXT PRIMARY KEY,
  data TEXT NOT NULL,
  fetched_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS trakt_ratings (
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

// mdblistSources are the MDBList sources BadgARR gives Silo, by the ID Silo
// knows each one by (Silo's MDBList plug-in reads the same names).
var mdblistSources = map[string]string{
	"metacritic": "metacritic", "letterboxd": "letterboxd", "trakt": "trakt", "rogerebert": "rogerebert",
	"imdb": "imdb", "tomatoes": "rt_critic",
	"popcorn": "rt_audience", "audience": "rt_audience", "tomatoesaudience": "rt_audience",
}

// toHundred turns a source's own figure into Silo's 0-100 scale, for when
// MDBList sends no 0-100 score of its own (by Silo's ID).
var toHundred = map[string]float64{"metacritic": 1, "letterboxd": 20, "trakt": 1, "rogerebert": 25, "imdb": 10, "rt_critic": 1, "rt_audience": 1}

// extraRatings looks scores up and keeps them.
type extraRatings struct {
	key, traktID string
	http         *http.Client
	store        *Store

	mu           sync.Mutex
	blockedUntil time.Time // MDBList's limit is spent until then
	warned       time.Time // when the spent quota was last logged
	traktUntil   time.Time // Trakt is not asked until then (refused ID, spent limit)
	traktProblem string    // Trakt's last failure, for the Rating Icons page
	traktAt      time.Time // when it happened
	traktWarned  time.Time // when a Trakt failure was last logged

	chartsMu sync.Mutex
	charts   map[string]*chartCache // rankcharts.go

	pagesMu   sync.Mutex // mdblistpages.go
	pagesDay  string     // the day (UTC) pagesAsks counts
	pagesAsks int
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

// mdblistKey is the key of MDBList's kept answer for a title. Answers kept
// before BadgARR gave Silo IMDb and Rotten Tomatoes scores lack them, so
// they are not read: each title is looked up once more.
func mdblistKey(kind, provider, id string) string { return "v2:" + cacheKey(kind, provider, id) }

// lookupStats counts where a lookup's answers came from, for the log.
type lookupStats struct {
	mdblistKept, mdblistAsked                     int
	traktKept, traktAsked, traktFailed, traktNone int
}

// Lookup answers each title: from the cache, else from MDBList (and Trakt).
// A failure is reported per title, so the cached ones still get answers.
func (x *extraRatings) Lookup(ctx context.Context, items []badgekit.RatingsLookup) []badgekit.RatingsResult {
	out, _ := x.lookup(ctx, items)
	return out
}

func (x *extraRatings) lookup(ctx context.Context, items []badgekit.RatingsLookup) ([]badgekit.RatingsResult, lookupStats) {
	var st lookupStats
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
		if src, ok := x.cached(ctx, "extra_ratings", mdblistKey(it.Kind, provider, id)); ok {
			out[i].Sources = src
			st.mdblistKept++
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
		st.mdblistAsked += len(want)
		if err != nil {
			for _, i := range list {
				out[i].Error = codeOf(err)
			}
			continue
		}
		for _, i := range list {
			src := found[ids[i]]
			if src == nil {
				src = map[string]badgekit.RatingScore{}
			}
			x.keep(ctx, "extra_ratings", mdblistKey(g.kind, g.provider, ids[i]), src)
			out[i].Sources = src
		}
	}
	if x.traktID != "" {
		x.addTrakt(ctx, items, out, &st)
	}
	return out, st
}

// ---------- the cache

// ratingsSQL are the queries of the two caches: extra_ratings for MDBList's
// answers, trakt_ratings for Trakt's own.
var ratingsSQL = map[string]struct{ get, put string }{
	"extra_ratings": {
		`SELECT data, fetched_at FROM extra_ratings WHERE key = ?`,
		`INSERT INTO extra_ratings (key, data, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at`,
	},
	"trakt_ratings": {
		`SELECT data, fetched_at FROM trakt_ratings WHERE key = ?`,
		`INSERT INTO trakt_ratings (key, data, fetched_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET data = excluded.data, fetched_at = excluded.fetched_at`,
	},
}

// cached reads a kept answer from one of the caches (ratingsSQL).
func (x *extraRatings) cached(ctx context.Context, table, key string) (map[string]badgekit.RatingScore, bool) {
	src, _, ok := x.cachedEntry(ctx, table, key)
	return src, ok
}

// cachedEntry is a kept answer and when it was kept.
func (x *extraRatings) cachedEntry(ctx context.Context, table, key string) (map[string]badgekit.RatingScore, time.Time, bool) {
	q, ok := ratingsSQL[table]
	if !ok {
		return nil, time.Time{}, false
	}
	var data string
	var at int64
	err := x.store.db.QueryRowContext(ctx, q.get, key).Scan(&data, &at)
	if err != nil || time.Since(time.Unix(at, 0)) > ratingsCacheFor {
		return nil, time.Time{}, false
	}
	out := map[string]badgekit.RatingScore{}
	if json.Unmarshal([]byte(data), &out) != nil {
		return nil, time.Time{}, false
	}
	return out, time.Unix(at, 0).UTC(), true
}

func (x *extraRatings) keep(ctx context.Context, table, key string, src map[string]badgekit.RatingScore) {
	q, ok := ratingsSQL[table]
	data, err := json.Marshal(src)
	if !ok || err != nil {
		return
	}
	if _, err := x.store.db.ExecContext(ctx, q.put, key, string(data), time.Now().Unix()); err != nil {
		slog.Warn("extra ratings: cache", "err", err)
	}
}

// CleanupRatings drops answers older than MDBList lets them be kept.
func (s *Store) CleanupRatings(ctx context.Context) {
	old := time.Now().Add(-ratingsCacheFor).Unix()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM extra_ratings WHERE fetched_at < ?`, old)
	_, _ = s.db.ExecContext(ctx, `DELETE FROM trakt_ratings WHERE fetched_at < ?`, old)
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
		// The title's page there: a name, a path or, for some, a number.
		URL json.RawMessage `json:"url"`
	} `json:"ratings"`
}

// mdblist looks titles up in one batch, by ID: the sources each one has.
// A title MDBList does not know is missing from the map.
func (x *extraRatings) mdblist(ctx context.Context, kind, provider string, ids []string) (map[string]map[string]badgekit.RatingScore, error) {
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
	data, err := x.askMDBList(req)
	if err != nil {
		return nil, err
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
		var pages reviewPages
		for _, r := range it.Ratings {
			id, wanted := mdblistSources[strings.ToLower(strings.TrimSpace(r.Source))]
			if !wanted {
				continue
			}
			if _, have := src[id]; have {
				continue // the first of MDBList's names for it (popcorn, audience)
			}
			if score, ok := hundredScore(id, r.Score, r.Value); ok {
				rs := badgekit.RatingScore{Score: score}
				if r.Votes != nil && *r.Votes > 0 {
					rs.Votes = int64(*r.Votes)
				}
				src[id] = rs
			}
			pages = pages.or(pageNamed(id, kind, r.URL))
		}
		if pages != (reviewPages{}) && imdbIDPattern.MatchString(it.IDs.IMDb) {
			x.keepPages(ctx, kind, it.IDs.IMDb, pages)
		}
		out[id] = src
	}
	return out, nil
}

// askMDBList sends a request to MDBList, unless its limit is spent, and
// answers the body of a 200.
func (x *extraRatings) askMDBList(req *http.Request) ([]byte, error) {
	if until := x.blocked(); !until.IsZero() {
		return nil, &ratingsError{badgekit.RatingsQuota, "MDBList's limit is spent until " + until.UTC().Format(time.RFC3339)}
	}
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := x.http.Do(req)
	if err != nil {
		if ctx := req.Context(); ctx.Err() != nil {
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
		return nil, &ratingsError{badgekit.RatingsKey, "MDBList refused the API key (Settings › Connections, or MDBLIST_API_KEY in Docker)"}
	case resp.StatusCode != http.StatusOK:
		return nil, &ratingsError{badgekit.RatingsDown, "MDBList answered " + resp.Status}
	}
	return data, nil
}

// hundredScore is a source's score (by Silo's ID) on the 0-100 scale:
// MDBList's own when it sends one, else the source's figure converted. Only
// the sources BadgARR gives Silo count.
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

// addTrakt puts Trakt's own rating in place of MDBList's copy, which Trakt
// no longer updates: from the kept answers, else from Trakt. A failure keeps
// MDBList's figure and is not kept, so the next lookup asks again; a title
// Trakt does not rate is kept as such.
func (x *extraRatings) addTrakt(ctx context.Context, items []badgekit.RatingsLookup, out []badgekit.RatingsResult, st *lookupStats) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	slots := make(chan struct{}, traktParallel)
	put := func(i int, src map[string]badgekit.RatingScore) {
		rs, ok := src["trakt"]
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if out[i].Sources == nil {
			out[i].Sources = map[string]badgekit.RatingScore{}
		}
		out[i].Sources["trakt"] = rs
	}
	for i, it := range items {
		if out[i].Error != "" {
			continue
		}
		provider, id, _ := lookupID(it)
		key := cacheKey(it.Kind, provider, id)
		if src, ok := x.cached(ctx, "trakt_ratings", key); ok {
			st.traktKept++
			put(i, src)
			continue
		}
		if !x.traktOpen() {
			mu.Lock()
			st.traktFailed++
			mu.Unlock()
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func(i int, kind, provider, id, key string) {
			defer wg.Done()
			defer func() { <-slots }()
			rs, ok, err := x.trakt(ctx, kind, provider, id)
			mu.Lock()
			st.traktAsked++
			if err != nil {
				st.traktFailed++
			} else if !ok {
				st.traktNone++
			}
			mu.Unlock()
			if err != nil {
				x.traktFailed(err)
				return
			}
			src := map[string]badgekit.RatingScore{}
			if ok {
				src["trakt"] = rs
			}
			x.traktWorked()
			x.keep(ctx, "trakt_ratings", key, src)
			put(i, src)
		}(i, it.Kind, provider, id, key)
	}
	wg.Wait()
}

// traktOpen says whether Trakt may be asked now.
func (x *extraRatings) traktOpen() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return !time.Now().Before(x.traktUntil)
}

// traktFailed notes a failure for the Rating Icons page and the log (at
// most hourly). A refused client ID or a spent limit stops the asking for a
// while; other failures only cost that title its fresh figure.
func (x *extraRatings) traktFailed(err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	var te *traktError
	if errors.As(err, &te) && te.pause > 0 {
		x.traktUntil = time.Now().Add(te.pause)
	}
	x.traktProblem, x.traktAt = err.Error(), time.Now()
	if time.Since(x.traktWarned) > time.Hour {
		x.traktWarned = time.Now()
		slog.Warn("extra ratings: Trakt", "err", err)
	}
}

func (x *extraRatings) traktWorked() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.traktProblem = ""
}

// traktStatus is Trakt's last failure, if it was in the last day.
func (x *extraRatings) traktStatus() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.traktProblem == "" || time.Since(x.traktAt) > 24*time.Hour {
		return ""
	}
	return x.traktProblem
}

// traktError is an answer from Trakt that stops the asking for pause.
type traktError struct {
	msg   string
	pause time.Duration
}

func (e *traktError) Error() string { return e.msg }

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
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, errors.New("Trakt did not answer")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return false, &traktError{"Trakt refused the client ID (Settings › Connections, or TRAKT_CLIENT_ID in Docker): " + resp.Status, time.Hour}
	case resp.StatusCode == http.StatusTooManyRequests:
		pause := time.Minute
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			pause = time.Duration(s) * time.Second
		}
		return false, &traktError{"Trakt's rate limit is spent", pause}
	case resp.StatusCode != http.StatusOK:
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
	x := a.ratingsLookup(r.Context())
	if x == nil {
		refuse(http.StatusServiceUnavailable, badgekit.RatingsOff, "Extra ratings are off on this BadgARR: its admin adds an MDBList key under Settings › Connections (or MDBLIST_API_KEY in Docker) to turn them on.")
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
	results, st := x.lookup(r.Context(), req.Items)
	logRatingsRequest(v.Name, results, st, x.traktID != "")
	writeJSON(w, http.StatusOK, badgekit.RatingsResponse{Results: results})
}

// logRatingsRequest notes each time Silo asks for extra ratings (the Logs
// page and Docker's log): how many titles, how many got each score, and
// where the answers came from, so a missing score can be traced.
func logRatingsRequest(server string, results []badgekit.RatingsResult, st lookupStats, trakt bool) {
	count := map[string]int{}
	failed, none := 0, 0
	for _, res := range results {
		switch {
		case res.Error != "":
			failed++
		case len(res.Sources) == 0:
			none++
		}
		for src := range res.Sources {
			count[src]++
		}
	}
	args := []any{"server", server, "titles", len(results),
		"trakt", count["trakt"], "metacritic", count["metacritic"], "letterboxd", count["letterboxd"], "rogerebert", count["rogerebert"],
		"no_scores", none, "failed", failed, "mdblist_kept", st.mdblistKept, "mdblist_asked", st.mdblistAsked}
	if trakt {
		args = append(args, "trakt_kept", st.traktKept, "trakt_asked", st.traktAsked, "trakt_no_score", st.traktNone, "trakt_failed", st.traktFailed)
	}
	slog.Info("extra ratings: Silo asked", args...)
}

// ratingsStatus says on the Rating Icons page whether extra ratings are on
// and whether they serve this user's servers.
type ratingsStatus struct {
	On    bool `json:"on"`
	Trakt bool `json:"trakt"`
	Mine  bool `json:"mine"`
	// TraktProblem is Trakt's last failure in the last day, for admins.
	TraktProblem string `json:"traktProblem,omitempty"`
}

func (a *App) ratingsStatusFor(ctx context.Context, u *User) ratingsStatus {
	x := a.ratingsLookup(ctx)
	if x == nil {
		return ratingsStatus{}
	}
	st := ratingsStatus{On: true, Trakt: x.traktID != "", Mine: u.IsAdmin}
	if u.IsAdmin && st.Trakt {
		st.TraktProblem = x.traktStatus()
	}
	return st
}
