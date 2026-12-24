package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store is Badgarr's SQLite database (BADGARR_DATA/badgarr.db).
type Store struct {
	db  *sql.DB
	dir string // the data folder; backups go in its backups folder
}

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	// Username (optional, unique whatever the case) shows instead of the
	// email, and signs in like the email.
	Username string    `json:"username,omitempty"`
	Name     string    `json:"name"`
	Avatar   string    `json:"avatar,omitempty"`
	IsAdmin  bool      `json:"isAdmin"`
	Created  time.Time `json:"created"`
}

var ErrNotFound = errors.New("not found")

const schema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL DEFAULT '',
  avatar TEXT NOT NULL DEFAULT '',
  is_admin INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS identities (
  provider TEXT NOT NULL,
  subject TEXT NOT NULL,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (provider, subject)
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS email_codes (
  id INTEGER PRIMARY KEY,
  email TEXT NOT NULL,
  code_hash TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS email_codes_email ON email_codes(email);
CREATE TABLE IF NOT EXISTS favorites (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  pack TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, pack)
);
`

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating the data folder %s: %w", dir, err)
	}
	dsn := "file:" + filepath.Join(dir, "badgarr.db") + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite writes one at a time; one connection avoids "database is locked".
	db.SetMaxOpenConns(1)
	if err := prepare(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, dir: dir}, nil
}

// prepare makes every table and adds the columns newer versions use; a
// backup being restored goes through it too.
func prepare(db *sql.DB) error {
	if _, err := db.Exec(schema + syncSchema + pairSchema + samplesSchema + ratingIconsSchema + extraRatingsSchema + logsSchema + appSettingsSchema + alertsSchema + twoStepSchema + passwordSchema + invitesSchema + historySchema); err != nil { // NOSONAR: the schema is constant
		return fmt.Errorf("preparing the database: %w", err)
	}
	if err := migrate(db); err != nil {
		return fmt.Errorf("updating the database: %w", err)
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var admin int
	var created int64
	var username sql.NullString
	if err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Avatar, &admin, &created, &username); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.IsAdmin = admin == 1
	u.Username = username.String
	u.Created = time.Unix(created, 0)
	return &u, nil
}

// UserByID is the account with that id.
func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", id))
}

const userCols = "id, email, name, avatar, is_admin, created_at, username"

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE email = ?", email))
}

func (s *Store) UserByIdentity(ctx context.Context, provider, subject string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT u."+"id, u.email, u.name, u.avatar, u.is_admin, u.created_at, u.username FROM users u JOIN identities i ON i.user_id = u.id WHERE i.provider = ? AND i.subject = ?", provider, subject))
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n)
	return n, err
}

// errSignupsClosed: the server takes no new accounts for this address.
var errSignupsClosed = errors.New("this Badgarr server is not taking new accounts; ask its owner for an invitation")

// CreateUser adds an account. The first account on a server is its admin;
// after it, an account is made only when mayJoin (sign-ups open, or an
// allowed address), else errSignupsClosed. Counting and adding happen in
// one transaction, so two first sign-ins cannot both get in.
func (s *Store) CreateUser(ctx context.Context, email, name, avatar string, mayJoin bool) (*User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 && !mayJoin {
		return nil, errSignupsClosed
	}
	admin := 0
	if n == 0 {
		admin = 1
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO users (email, name, avatar, is_admin, created_at) VALUES (?, ?, ?, ?, ?)", email, name, avatar, admin, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users WHERE id = ?", id))
}

// UpdateProfile fills in a name or picture the account does not have yet.
func (s *Store) UpdateProfile(ctx context.Context, id int64, name, avatar string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE users SET name = CASE WHEN name = '' THEN ? ELSE name END, avatar = CASE WHEN ? != '' THEN ? ELSE avatar END WHERE id = ?", name, avatar, avatar, id)
	return err
}

func (s *Store) LinkIdentity(ctx context.Context, provider, subject string, userID int64) error {
	_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO identities (provider, subject, user_id) VALUES (?, ?, ?)", provider, subject, userID)
	return err
}

func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, ttl time.Duration) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)", tokenHash, userID, now.Add(ttl).Unix(), now.Unix())
	return err
}

func (s *Store) SessionUser(ctx context.Context, tokenHash string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT u.id, u.email, u.name, u.avatar, u.is_admin, u.created_at, u.username FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > ?", tokenHash, time.Now().Unix()))
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = ?", tokenHash)
	return err
}

// RecentCodes counts sign-in codes sent to an address since a time.
func (s *Store) RecentCodes(ctx context.Context, email string, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM email_codes WHERE email = ? AND created_at > ?", email, since.Unix()).Scan(&n)
	return n, err
}

func (s *Store) AddCode(ctx context.Context, email, codeHash string, ttl time.Duration) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, "INSERT INTO email_codes (email, code_hash, expires_at, created_at) VALUES (?, ?, ?, ?)", email, codeHash, now.Add(ttl).Unix(), now.Unix())
	return err
}

// UseCode checks a sign-in code. Each code allows maxAttempts wrong guesses
// across all of an address's live codes; a right code is used up.
func (s *Store) UseCode(ctx context.Context, email, codeHash string, maxAttempts int) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM email_codes WHERE email = ? AND code_hash = ? AND expires_at > ? AND attempts < ? ORDER BY id DESC LIMIT 1", email, codeHash, now, maxAttempts).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx, "UPDATE email_codes SET attempts = attempts + 1 WHERE email = ? AND expires_at > ?", email, now); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM email_codes WHERE email = ?", email); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Cleanup removes expired sessions and codes.
func (s *Store) Cleanup(ctx context.Context) {
	now := time.Now().Unix()
	s.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", now)
	s.db.ExecContext(ctx, "DELETE FROM email_codes WHERE expires_at <= ?", now-86400)
	s.db.ExecContext(ctx, "DELETE FROM signups WHERE expires_at <= ?", now)
	s.CleanupPairings(ctx)
	s.CleanupRatings(ctx)
}

func (s *Store) Favorites(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT pack FROM favorites WHERE user_id = ? ORDER BY created_at", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// maxFavorites bounds one account's favorite packs.
const maxFavorites = 1000

// errTooManyFavorites: the account has as many favorites as it may.
var errTooManyFavorites = fmt.Errorf("at most %d favorites", maxFavorites)

func (s *Store) SetFavorite(ctx context.Context, userID int64, pack string, on bool) error {
	if on {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM favorites WHERE user_id = ?", userID).Scan(&n); err != nil {
			return err
		}
		if n >= maxFavorites {
			return errTooManyFavorites
		}
		_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO favorites (user_id, pack, created_at) VALUES (?, ?, ?)", userID, pack, time.Now().Unix())
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM favorites WHERE user_id = ? AND pack = ?", userID, pack)
	return err
}
