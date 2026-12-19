package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The signed-in browsers of an account (Settings › Security), and the
// site's own settings that admins change on the website.

const appSettingsSchema = `
CREATE TABLE IF NOT EXISTS app_settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);`

// migrations add the columns later versions need to tables an earlier
// version made; each runs once, when its column is missing.
var migrations = []struct{ table, column, alter string }{
	{"sessions", "user_agent", "ALTER TABLE sessions ADD COLUMN user_agent TEXT NOT NULL DEFAULT ''"},
	{"sessions", "last_seen", "ALTER TABLE sessions ADD COLUMN last_seen INTEGER NOT NULL DEFAULT 0"},
	{"users", "username", "ALTER TABLE users ADD COLUMN username TEXT"},
	{"servers", "paused", "ALTER TABLE servers ADD COLUMN paused INTEGER NOT NULL DEFAULT 0"},
	{"servers", "check_seconds", "ALTER TABLE servers ADD COLUMN check_seconds INTEGER NOT NULL DEFAULT 0"},
	{"servers", "guard", "ALTER TABLE servers ADD COLUMN guard INTEGER NOT NULL DEFAULT 1"},
	{"servers", "guard_ok", "ALTER TABLE servers ADD COLUMN guard_ok TEXT NOT NULL DEFAULT ''"},
	{"servers", "applied", "ALTER TABLE servers ADD COLUMN applied TEXT NOT NULL DEFAULT ''"},
}

// afterMigrations run every start, once the columns exist.
const afterMigrations = `
CREATE UNIQUE INDEX IF NOT EXISTS users_username ON users(username COLLATE NOCASE);`

func migrate(db *sql.DB) error {
	for _, m := range migrations {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, m.table, m.column).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			if _, err := db.Exec(m.alter); err != nil { // NOSONAR: a constant statement from the list above
				return err
			}
		}
	}
	_, err := db.Exec(afterMigrations)
	return err
}

// AppSetting is a site setting, "" when it was never set.
func (s *Store) AppSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (s *Store) SetAppSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, time.Now().Unix())
	return err
}

// ---------- sessions

const (
	maxUserAgent = 300
	// sessionSeenEvery is how often a session's last activity is written:
	// not at every request.
	sessionSeenEvery = 5 * time.Minute
	// sessionIDLen is how much of a session's token hash names it on the
	// page: enough to tell sessions apart, never the token.
	sessionIDLen = 16
)

// CreateSessionFor starts a session and notes the browser it is for.
func (s *Store) CreateSessionFor(ctx context.Context, tokenHash string, userID int64, ttl time.Duration, userAgent string) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at, created_at, user_agent, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
		tokenHash, userID, now.Add(ttl).Unix(), now.Unix(), cut(userAgent, maxUserAgent), now.Unix())
	return err
}

// SessionSeen notes that a session was used, at most every sessionSeenEvery.
func (s *Store) SessionSeen(ctx context.Context, tokenHash string) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen = ? WHERE token_hash = ? AND last_seen < ?`,
		now.Unix(), tokenHash, now.Add(-sessionSeenEvery).Unix())
	return err
}

// Session is one signed-in browser.
type Session struct {
	ID       string    `json:"id"`
	Browser  string    `json:"browser"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"`
	Current  bool      `json:"current"`
	hash     string
}

func (s *Store) Sessions(ctx context.Context, userID int64) ([]*Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT token_hash, user_agent, created_at, last_seen FROM sessions
		WHERE user_id = ? AND expires_at > ? ORDER BY last_seen DESC, created_at DESC`, userID, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		var hash, agent string
		var created, seen int64
		if err := rows.Scan(&hash, &agent, &created, &seen); err != nil {
			return nil, err
		}
		if seen == 0 {
			seen = created
		}
		out = append(out, &Session{ID: hash[:min(len(hash), sessionIDLen)], Browser: browserName(agent),
			Created: time.Unix(created, 0).UTC(), LastSeen: time.Unix(seen, 0).UTC(), hash: hash})
	}
	return out, rows.Err()
}

// DeleteSessionByID signs one of a user's sessions out.
func (s *Store) DeleteSessionByID(ctx context.Context, userID int64, id string) error {
	if len(id) != sessionIDLen {
		return ErrNotFound
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND substr(token_hash, 1, ?) = ?`, userID, sessionIDLen, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteOtherSessions signs a user out everywhere but this session.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keepHash string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token_hash <> ?`, userID, keepHash)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// browserName is a short name for a User-Agent: "Chrome on macOS".
func browserName(ua string) string {
	if ua == "" {
		return "A browser"
	}
	browser := "A browser"
	for _, b := range []struct{ token, name string }{
		{"Edg/", "Edge"}, {"OPR/", "Opera"}, {"Vivaldi", "Vivaldi"}, {"Firefox/", "Firefox"}, {"FxiOS", "Firefox"},
		{"CriOS", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}, {"curl/", "curl"},
	} {
		if strings.Contains(ua, b.token) {
			browser = b.name
			break
		}
	}
	system := ""
	for _, o := range []struct{ token, name string }{
		{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"},
		{"Mac OS X", "macOS"}, {"Macintosh", "macOS"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"},
	} {
		if strings.Contains(ua, o.token) {
			system = o.name
			break
		}
	}
	if system == "" {
		return browser
	}
	return browser + " on " + system
}

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func (a *App) sessionHash(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return hashToken(c.Value)
}

// GET /api/sessions: the user's signed-in browsers, this one first.
func (a *App) listSessions(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Sessions(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	mine := a.sessionHash(r)
	out := make([]*Session, 0, len(list))
	for _, s := range list {
		s.Current = s.hash == mine
		if s.Current {
			out = append([]*Session{s}, out...)
		} else {
			out = append(out, s)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": out})
}

// DELETE /api/sessions/{id}: signs that browser out (this one: use Sign out).
func (a *App) deleteSession(w http.ResponseWriter, r *http.Request, u *User) {
	id := r.PathValue("id")
	if mine := a.sessionHash(r); len(mine) >= sessionIDLen && mine[:sessionIDLen] == id {
		writeError(w, http.StatusConflict, errors.New("that is this browser: use Sign out"))
		return
	}
	if err := a.store.DeleteSessionByID(r.Context(), u.ID, id); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such session (it may have ended already)"))
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Signed out."})
}

// POST /api/sessions/others/sign-out: every browser but this one.
func (a *App) signOutOthers(w http.ResponseWriter, r *http.Request, u *User) {
	n, err := a.store.DeleteOtherSessions(r.Context(), u.ID, a.sessionHash(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	msg := "No other browser was signed in."
	if n == 1 {
		msg = "Signed out 1 other browser."
	} else if n > 1 {
		msg = "Signed out " + strconv.FormatInt(n, 10) + " other browsers."
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

// ---------- username and name

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{2,29}$`)

// normUsername is s as a username, or "" when it cannot be one.
func normUsername(s string) string {
	s = strings.TrimSpace(s)
	if !usernamePattern.MatchString(s) {
		return ""
	}
	return s
}

var errUsernameTaken = errors.New("that username is taken")

func (s *Store) UserByUsername(ctx context.Context, name string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE username = ? COLLATE NOCASE", name))
}

// SetNames sets a user's display name and username ("" removes it).
func (s *Store) SetNames(ctx context.Context, userID int64, name, username string) error {
	var un any
	if username != "" {
		un = username
	}
	_, err := s.db.ExecContext(ctx, `UPDATE users SET name = ?, username = ? WHERE id = ?`, name, un, userID)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return errUsernameTaken
	}
	return err
}

// signInEmail is the address a sign-in form's "email or username" names:
// the address itself, else the email of the account with that username,
// else a stand-in no code is ever sent to, so the form answers the same
// whether or not the username exists. byName says a username was typed.
func (a *App) signInEmail(ctx context.Context, typed string) (email string, byName bool) {
	if e := normEmail(typed); e != "" {
		return e, false
	}
	name := normUsername(typed)
	if name == "" {
		return "", false
	}
	if u, err := a.store.UserByUsername(ctx, name); err == nil {
		return u.Email, true
	}
	return "username+" + strings.ToLower(name) + "@username.invalid", true
}

// PUT /api/account: {"name": ..., "username": ...}.
func (a *App) updateAccount(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name := strings.Join(strings.Fields(body.Name), " ")
	if utf8.RuneCountInString(name) > 60 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("a name may be up to 60 characters"))
		return
	}
	username := strings.TrimSpace(body.Username)
	if username != "" && normUsername(username) == "" {
		writeError(w, http.StatusUnprocessableEntity, errors.New("a username is 3 to 30 letters, digits, dots, dashes or underscores, starting with a letter or digit"))
		return
	}
	if err := a.store.SetNames(r.Context(), u.ID, name, username); errors.Is(err, errUsernameTaken) {
		writeError(w, http.StatusConflict, err)
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	nu, err := a.store.UserByID(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": nu, "message": "Saved."})
}
