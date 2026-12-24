package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Poster samples from Silo: the plug-in posts a few recent titles (poster,
// file name, badge values) to its sync link; the live preview shows them.

const samplesSchema = `
CREATE TABLE IF NOT EXISTS server_samples (
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS server_library (
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS server_style (
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
`

// SetLibrary keeps the library values a server's sync link sent (its most
// common age ratings, languages, studios and networks): ErrNotFound when
// that link was replaced meanwhile.
func (s *Store) SetLibrary(ctx context.Context, v *Server, lib map[string][]badgekit.LibraryValue) error {
	data, err := json.Marshal(lib)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO server_library (server_id, data, updated_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM servers WHERE id = ? AND token_hash = ?)
		ON CONFLICT(server_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, v.ID, string(data), time.Now().Unix(), v.ID, v.tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Library is the library values of all a user's servers together: counts
// added up, the first TMDB ID kept, most titles first.
func (s *Store) Library(ctx context.Context, userID int64) (map[string][]badgekit.LibraryValue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT x.data FROM server_library x JOIN servers v ON v.id = x.server_id
		WHERE v.user_id = ? ORDER BY x.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	merged := map[string]map[string]*badgekit.LibraryValue{}
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var lib map[string][]badgekit.LibraryValue
		if json.Unmarshal([]byte(data), &lib) != nil {
			continue
		}
		for badge, vals := range badgekit.CleanLibrary(lib) {
			if merged[badge] == nil {
				merged[badge] = map[string]*badgekit.LibraryValue{}
			}
			for _, lv := range vals {
				if m := merged[badge][lv.Key]; m != nil {
					m.Count += lv.Count
					if m.TMDB == "" {
						m.TMDB = lv.TMDB
					}
				} else {
					c := lv
					merged[badge][lv.Key] = &c
				}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string][]badgekit.LibraryValue{}
	for badge, m := range merged {
		list := make([]badgekit.LibraryValue, 0, len(m))
		for _, lv := range m {
			list = append(list, *lv)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Count != list[j].Count {
				return list[i].Count > list[j].Count
			}
			return list[i].Key < list[j].Key
		})
		if len(list) > badgekit.MaxLibraryValues {
			list = list[:badgekit.MaxLibraryValues]
		}
		out[badge] = list
	}
	return out, nil
}

// ServerLibrary is the library values one server sent (none yet: empty).
func (s *Store) ServerLibrary(ctx context.Context, serverID int64) (map[string][]badgekit.LibraryValue, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM server_library WHERE server_id = ?`, serverID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string][]badgekit.LibraryValue{}, nil
	}
	if err != nil {
		return nil, err
	}
	var lib map[string][]badgekit.LibraryValue
	if json.Unmarshal([]byte(data), &lib) != nil {
		return map[string][]badgekit.LibraryValue{}, nil
	}
	return badgekit.CleanLibrary(lib), nil
}

// GET /api/library: the library values of the user's Silo servers.
func (a *App) getLibrary(w http.ResponseWriter, r *http.Request, u *User) {
	lib, err := a.store.Library(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"values": lib})
}

// SetSamples keeps the samples a server's sync link sent: ErrNotFound when
// that link was replaced meanwhile (nothing is written).
func (s *Store) SetSamples(ctx context.Context, v *Server, items []badgekit.Sample) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO server_samples (server_id, data, updated_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM servers WHERE id = ? AND token_hash = ?)
		ON CONFLICT(server_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, v.ID, string(data), time.Now().Unix(), v.ID, v.tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPosterStyle keeps how a server's Silo draws its own poster badges:
// ErrNotFound when the sync link that sent it was replaced meanwhile.
func (s *Store) SetPosterStyle(ctx context.Context, v *Server, style badgekit.PosterStyle) error {
	data, err := json.Marshal(style)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO server_style (server_id, data, updated_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM servers WHERE id = ? AND token_hash = ?)
		ON CONFLICT(server_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, v.ID, string(data), time.Now().Unix(), v.ID, v.tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// serverSamples are one server's samples, and how its Silo draws its own
// poster badges when its plug-in said so.
type serverSamples struct {
	ServerID int64
	Server   string
	Items    []badgekit.Sample
	Style    *badgekit.PosterStyle
}

// Samples lists the samples of a user's servers, newest server first.
func (s *Store) Samples(ctx context.Context, userID int64) ([]serverSamples, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.id, v.name, x.data, COALESCE(y.data, '') FROM server_samples x JOIN servers v ON v.id = x.server_id
		LEFT JOIN server_style y ON y.server_id = v.id WHERE v.user_id = ? ORDER BY x.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []serverSamples
	for rows.Next() {
		var ss serverSamples
		var data, style string
		if err := rows.Scan(&ss.ServerID, &ss.Server, &data, &style); err != nil {
			return nil, err
		}
		if style != "" && json.Unmarshal([]byte(style), &ss.Style) != nil {
			ss.Style = nil
		}
		if json.Unmarshal([]byte(data), &ss.Items) == nil {
			out = append(out, ss)
		}
	}
	return out, rows.Err()
}

func (s *Store) Sample(ctx context.Context, userID, serverID int64, index int) (*badgekit.Sample, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT x.data FROM server_samples x JOIN servers v ON v.id = x.server_id WHERE v.user_id = ? AND v.id = ?`, userID, serverID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var items []badgekit.Sample
	if err := json.Unmarshal([]byte(data), &items); err != nil || index < 0 || index >= len(items) {
		return nil, ErrNotFound
	}
	return &items[index], nil
}

// posterBytes decodes a sample's data: URI poster.
func posterBytes(uri string) (string, []byte, bool) {
	for _, ct := range []string{"image/jpeg", "image/png", "image/webp"} {
		if rest, ok := strings.CutPrefix(uri, "data:"+ct+";base64,"); ok {
			data, err := base64.StdEncoding.DecodeString(rest)
			if err != nil || len(data) > badgekit.MaxSamplePoster || http.DetectContentType(data) != ct {
				return "", nil, false
			}
			return ct, data, true
		}
	}
	return "", nil, false
}

// checkSamples tidies what a plug-in sent; samples without a usable poster
// are dropped.
func checkSamples(in []badgekit.Sample) []badgekit.Sample {
	out := []badgekit.Sample{}
	for _, s := range in {
		if len(out) >= badgekit.MaxSamples {
			break
		}
		if _, _, ok := posterBytes(s.Poster); !ok {
			continue
		}
		s.Title, s.Series, s.FileName = cleanText(s.Title, 200), cleanText(s.Series, 200), cleanText(s.FileName, 300)
		if s.Kind != "episode" {
			s.Kind = "movie"
		}
		if s.Title == "" && s.Series == "" {
			continue
		}
		badges := map[string]string{}
		for k, v := range s.Badges {
			if len(badges) < 16 && len(k) <= 40 {
				badges[k] = cleanText(v, 60)
			}
		}
		s.Badges = badges
		ratings := map[string]float64{}
		for k, v := range s.Ratings {
			if _, ok := badgekit.RatingBadgeByID(k); ok && v >= 0 && v <= 100 {
				ratings[k] = v
			}
		}
		s.Ratings = ratings
		out = append(out, s)
	}
	return out
}

// POST /sync/{token}/samples
func (a *App) syncSamples(w http.ResponseWriter, r *http.Request) {
	v := a.serverFor(w, r)
	if v == nil {
		return
	}
	var rep badgekit.SamplesReport
	if err := json.NewDecoder(io.LimitReader(r.Body, badgekit.MaxSamplesBody)).Decode(&rep); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	items := checkSamples(rep.Items)
	// A report with library values but no samples (the plug-in found no
	// posters this time) keeps the samples there are.
	if len(items) > 0 || rep.Library == nil {
		if err := a.store.SetSamples(r.Context(), v, items); errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, errLinkInvalid)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	if rep.Library != nil {
		if err := a.store.SetLibrary(r.Context(), v, badgekit.CleanLibrary(rep.Library)); errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, errLinkInvalid)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	if rep.Style != nil {
		if err := a.store.SetPosterStyle(r.Context(), v, rep.Style.Clean()); errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, errLinkInvalid)
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Thanks.", "kept": len(items)})
}

// posterItem is a sample as the live preview lists it.
type posterItem struct {
	ID       string             `json:"id"`
	Server   string             `json:"server"`
	Title    string             `json:"title"`
	Year     int                `json:"year,omitempty"`
	Kind     string             `json:"kind"`
	Series   string             `json:"series,omitempty"`
	Season   int                `json:"season,omitempty"`
	Episode  int                `json:"episode,omitempty"`
	FileName string             `json:"fileName"`
	Image    string             `json:"image"`
	Badges   map[string]string  `json:"badges,omitempty"`
	Ratings  map[string]float64 `json:"ratings,omitempty"`
	// Style is how this Silo draws its own badges on the poster.
	Style *badgekit.PosterStyle `json:"style,omitempty"`
}

// GET /api/posters: the posters the user's Silo servers sent.
func (a *App) listPosters(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Samples(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := []posterItem{}
	seen := map[string]bool{}
	for _, ss := range list {
		for i, s := range ss.Items {
			if seen[s.Key()] {
				continue
			}
			seen[s.Key()] = true
			out = append(out, posterItem{
				ID: fmt.Sprintf("%d-%d", ss.ServerID, i), Server: ss.Server, Title: s.Title, Year: s.Year, Kind: s.Kind,
				Series: s.Series, Season: s.Season, Episode: s.Episode, FileName: s.FileName,
				Image: fmt.Sprintf("/api/posters/%d/%d", ss.ServerID, i), Badges: s.Badges, Ratings: s.Ratings, Style: ss.Style,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"posters": out})
}

// GET /api/posters/{server}/{index}: one poster image.
func (a *App) posterImage(w http.ResponseWriter, r *http.Request, u *User) {
	sid, err1 := strconv.ParseInt(r.PathValue("server"), 10, 64)
	idx, err2 := strconv.Atoi(r.PathValue("index"))
	if err1 != nil || err2 != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	s, err := a.store.Sample(r.Context(), u.ID, sid, idx)
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such poster"))
		return
	}
	ct, data, ok := posterBytes(s.Poster)
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such poster"))
		return
	}
	// The browser keeps the image but asks every time, so a signed-out
	// browser cannot show it and a new sample at the same index replaces
	// it; an unchanged image costs a 304.
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", ct)
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Write(data)
}
