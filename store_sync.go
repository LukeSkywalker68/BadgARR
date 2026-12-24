package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"time"
)

// Profiles (a badge setup for Silo) and servers (a Silo server that pulls a
// profile through its secret sync link).

const syncSchema = `
CREATE TABLE IF NOT EXISTS profiles (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  pack_url TEXT NOT NULL DEFAULT '',
  pack_name TEXT NOT NULL DEFAULT '',
  data TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS profiles_user ON profiles(user_id);
CREATE TABLE IF NOT EXISTS servers (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  profile_id INTEGER REFERENCES profiles(id) ON DELETE SET NULL,
  locked INTEGER NOT NULL DEFAULT 1,
  last_seen_at INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  report TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS servers_user ON servers(user_id);
`

// ProfileData is what a profile sends to Silo.
type ProfileData struct {
	Assignments     []Assignment `json:"assignments"`
	EnableBadges    bool         `json:"enableBadges"`
	ReplaceExisting bool         `json:"replaceExisting"`
	FillCombined    bool         `json:"fillCombined"`
	// BadgeSize is the size level for Silo (0.45 to 2); 0 leaves Silo's
	// badge size as it is.
	BadgeSize float64 `json:"badgeSize"`
	// ManageRatings makes Ratings Silo's rating badges; off leaves them.
	ManageRatings bool            `json:"manageRatings"`
	Ratings       []RatingSetting `json:"ratings"`
	// Positions moves badges (badge id -> top-left, left-edge, …).
	Positions map[string]string `json:"positions,omitempty"`
	// Look draws every badge image the standard way (FR Glass size, plates
	// behind bare logos); nil sends images as they are.
	Look *badgekit.Look `json:"look,omitempty"`
	// ImageOnly are the open badges shown only for the values with an
	// image: the library's other common values get an invisible one
	// (badgekit.HiddenValues), as Silo would draw their text.
	ImageOnly []string `json:"imageOnly,omitempty"`
	// BadgeOn turns badges on or off in Silo (badge id -> on); a badge not
	// named is turned on when it gets an image (EnableBadges).
	BadgeOn map[string]bool `json:"badgeOn,omitempty"`
	// Order ranks the badges that share a place, top to bottom (badge and
	// rating badge ids); empty leaves Silo's order.
	Order []string `json:"order,omitempty"`
}

type Profile struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	PackURL  string      `json:"packUrl"`
	PackName string      `json:"packName"`
	Data     ProfileData `json:"data"`
	Updated  time.Time   `json:"updated"`
	Created  time.Time   `json:"created"`
}

// ProfileSummary is a profile as lists show it.
type ProfileSummary struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	PackURL  string    `json:"packUrl"`
	PackName string    `json:"packName"`
	Badges   int       `json:"badges"`
	Servers  int       `json:"servers"`
	Updated  time.Time `json:"updated"`
	// Look is how the profile draws its badges; nil leaves them as they are.
	Look *badgekit.Look `json:"look,omitempty"`
}

type Server struct {
	ID        int64       `json:"id"`
	Name      string      `json:"name"`
	ProfileID *int64      `json:"profileId"`
	Locked    bool        `json:"locked"`
	LastSeen  *time.Time  `json:"lastSeen,omitempty"`
	Report    *SyncReport `json:"report,omitempty"`
	Created   time.Time   `json:"created"`
	// Pending says Silo has not applied the server's current setup yet.
	Pending bool `json:"pending"`
	// Paused, CheckSeconds and Guard are the server's own controls
	// (servercontrols.go); CheckSeconds 0 is the default.
	Paused       bool `json:"paused"`
	CheckSeconds int  `json:"checkSeconds"`
	Guard        bool `json:"guard"`
	// guardOK is the profile version the user let past the guard; applied
	// is what the plug-in last applied, for the Sync now preview.
	guardOK, applied string
	userID           int64
	// tokenHash is the hash of the sync link that found the server
	// (ServerByToken); writes made for that link are bound to it.
	tokenHash string
}

var (
	errNoProfile       = errors.New("no such profile")
	errTooManyProfiles = fmt.Errorf("you have %d profiles, the most Badgarr keeps; delete one first", maxProfiles)
)

// SetServersProfile puts one of the user's profiles on some of the user's
// servers, all of them or none: errNoProfile or ErrNotFound (a server)
// leave every server as it was.
func (s *Store) SetServersProfile(ctx context.Context, userID, profileID int64, serverIDs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM profiles WHERE id = ? AND user_id = ?`, profileID, userID).Scan(&n); err != nil {
		return err
	}
	if n != 1 {
		return errNoProfile
	}
	for _, id := range serverIDs {
		res, err := tx.ExecContext(ctx, `UPDATE servers SET profile_id = ? WHERE id = ? AND user_id = ?`, profileID, id, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

func unix(t int64) time.Time { return time.Unix(t, 0).UTC() }

func (s *Store) Profiles(ctx context.Context, userID int64) ([]ProfileSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.name, p.pack_url, p.pack_name, p.data, p.updated_at,
		(SELECT COUNT(*) FROM servers v WHERE v.profile_id = p.id)
		FROM profiles p WHERE p.user_id = ? ORDER BY p.updated_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProfileSummary{}
	for rows.Next() {
		var p ProfileSummary
		var data string
		var updated int64
		if err := rows.Scan(&p.ID, &p.Name, &p.PackURL, &p.PackName, &data, &updated, &p.Servers); err != nil {
			return nil, err
		}
		var d ProfileData
		_ = json.Unmarshal([]byte(data), &d)
		p.Badges, p.Look = len(d.Assignments), d.Look
		p.Updated = unix(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Profile(ctx context.Context, userID, id int64) (*Profile, error) {
	var p Profile
	var data string
	var updated, created int64
	err := s.db.QueryRowContext(ctx, `SELECT id, name, pack_url, pack_name, data, updated_at, created_at FROM profiles WHERE id = ? AND user_id = ?`, id, userID).
		Scan(&p.ID, &p.Name, &p.PackURL, &p.PackName, &data, &updated, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(data), &p.Data); err != nil {
		return nil, err
	}
	p.Updated, p.Created = unix(updated), unix(created)
	return &p, nil
}

func (s *Store) CountProfiles(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM profiles WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func (s *Store) SaveProfile(ctx context.Context, userID int64, p *Profile) error {
	data, err := json.Marshal(p.Data)
	if err != nil {
		return err
	}
	now := time.Now()
	if p.ID == 0 {
		// The limit is checked by the insert itself, so two saves at once
		// cannot pass it together.
		res, err := s.db.ExecContext(ctx, `INSERT INTO profiles (user_id, name, pack_url, pack_name, data, updated_at, created_at)
			SELECT ?, ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM profiles WHERE user_id = ?) < ?`,
			userID, p.Name, p.PackURL, p.PackName, string(data), now.Unix(), now.Unix(), userID, maxProfiles)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errTooManyProfiles
		}
		p.ID, _ = res.LastInsertId()
		p.Created = unix(now.Unix())
	} else {
		// The version this save replaces goes to the profile's history, both
		// or neither.
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		old := Profile{ID: p.ID}
		var was string
		var updated, created int64
		err = tx.QueryRowContext(ctx, `SELECT name, pack_url, pack_name, data, updated_at, created_at FROM profiles WHERE id = ? AND user_id = ?`, p.ID, userID).
			Scan(&old.Name, &old.PackURL, &old.PackName, &was, &updated, &created)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if old.Name != p.Name || old.PackURL != p.PackURL || old.PackName != p.PackName || was != string(data) {
			old.Updated = unix(updated)
			if err := keepVersion(ctx, tx, &old, was); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE profiles SET name = ?, pack_url = ?, pack_name = ?, data = ?, updated_at = ? WHERE id = ?`,
			p.Name, p.PackURL, p.PackName, string(data), now.Unix(), p.ID); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		p.Created = unix(created) // the stored one, whatever the request said
	}
	p.Updated = unix(now.Unix())
	return nil
}

func (s *Store) DeleteProfile(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM profiles WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const serverCols = `id, user_id, name, profile_id, locked, last_seen_at, report, created_at, paused, check_seconds, guard, guard_ok, applied`

func scanServer(row interface{ Scan(...any) error }) (*Server, error) {
	var v Server
	var profile sql.NullInt64
	var locked int
	var seen, created int64
	var report string
	var paused, guard int
	if err := row.Scan(&v.ID, &v.userID, &v.Name, &profile, &locked, &seen, &report, &created, &paused, &v.CheckSeconds, &guard, &v.guardOK, &v.applied); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if profile.Valid {
		id := profile.Int64
		v.ProfileID = &id
	}
	v.Locked = locked == 1
	v.Paused, v.Guard = paused == 1, guard == 1
	if seen > 0 {
		t := unix(seen)
		v.LastSeen = &t
	}
	if report != "" {
		var r SyncReport
		if json.Unmarshal([]byte(report), &r) == nil {
			v.Report = &r
		}
	}
	v.Created = unix(created)
	return &v, nil
}

func (s *Store) Servers(ctx context.Context, userID int64) ([]*Server, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serverCols+` FROM servers WHERE user_id = ? ORDER BY created_at`, userID) // NOSONAR: built only from constants; values go in as ? parameters
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Server{}
	for rows.Next() {
		v, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Server(ctx context.Context, userID, id int64) (*Server, error) {
	return scanServer(s.db.QueryRowContext(ctx, `SELECT `+serverCols+` FROM servers WHERE id = ? AND user_id = ?`, id, userID)) // NOSONAR: built only from constants; values go in as ? parameters
}

func (s *Store) ServerByToken(ctx context.Context, tokenHash string) (*Server, error) {
	v, err := scanServer(s.db.QueryRowContext(ctx, `SELECT `+serverCols+` FROM servers WHERE token_hash = ?`, tokenHash)) // NOSONAR: built only from constants; values go in as ? parameters
	if v != nil {
		v.tokenHash = tokenHash
	}
	return v, err
}

func (s *Store) CountServers(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

// ownsProfile is true when id is nil or one of the user's profiles.
func (s *Store) ownsProfile(ctx context.Context, userID int64, id *int64) bool {
	if id == nil {
		return true
	}
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM profiles WHERE id = ? AND user_id = ?`, *id, userID).Scan(&n)
	return n == 1
}

// CreateServer adds a server, or answers errTooManyServer when the user has
// maxServers already (checked by the insert itself).
func (s *Store) CreateServer(ctx context.Context, userID int64, name, tokenHash string, profileID *int64, locked bool) (*Server, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO servers (user_id, name, token_hash, profile_id, locked, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM servers WHERE user_id = ?) < ?`,
		userID, name, tokenHash, profileID, boolInt(locked), time.Now().Unix(), userID, maxServers)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, errTooManyServer
	}
	id, _ := res.LastInsertId()
	return s.Server(ctx, userID, id)
}

func (s *Store) UpdateServer(ctx context.Context, userID, id int64, name string, profileID *int64, locked bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE servers SET name = ?, profile_id = ?, locked = ? WHERE id = ? AND user_id = ?`,
		name, profileID, boolInt(locked), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetServerToken gives a server a new link made by hand. A pairing approved
// for that server but not collected yet is turned down in the same step,
// so it cannot replace the new link later.
func (s *Store) SetServerToken(ctx context.Context, userID, id int64, tokenHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE servers SET token_hash = ?, last_seen_at = 0, report = '' WHERE id = ? AND user_id = ?`, tokenHash, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pairings SET status = ? WHERE server_id = ? AND status = ?`, badgekit.PairDenied, id, badgekit.PairApproved); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteServer(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM servers WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// The writes a sync link makes name the link's hash as well as the server:
// a request let in just before the link was replaced writes nothing (and
// gets ErrNotFound), so the old link cannot speak for the new one.

func (s *Store) TouchServer(ctx context.Context, v *Server, ip string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE servers SET last_seen_at = ?, last_ip = ? WHERE id = ? AND token_hash = ?`, time.Now().Unix(), ip, v.ID, v.tokenHash)
	return err
}

func (s *Store) SetServerReport(ctx context.Context, v *Server, r SyncReport) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE servers SET report = ?, last_seen_at = ? WHERE id = ? AND token_hash = ?`, string(data), time.Now().Unix(), v.ID, v.tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
