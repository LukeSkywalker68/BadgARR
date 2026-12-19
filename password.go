package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Password sign-in: an optional password, set in Settings › Security, that
// signs in with the email address or username, as the email code does
// (two-step sign-in still follows when it is on). Passwords are kept only
// as PBKDF2-SHA256 hashes (600,000 rounds, OWASP's figure), each with its
// own salt.

const passwordSchema = `
CREATE TABLE IF NOT EXISTS passwords (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  hash TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);`

const (
	pwRounds = 600_000
	pwMin    = 10
	pwMax    = 200
	// pwFresh: a sign-in this recent may set or remove the password
	// without the current one (forgot it: sign in with an email code).
	pwFresh = 15 * time.Minute
)

// hashPassword makes "pbkdf2-sha256$rounds$salt$hash".
func hashPassword(pw string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, pwRounds, 32)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return "pbkdf2-sha256$" + strconv.Itoa(pwRounds) + "$" + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

// checkPassword says whether pw matches a stored hash.
func checkPassword(stored, pw string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 100_000 || rounds > 10_000_000 {
		return false
	}
	enc := base64.RawStdEncoding
	salt, err1 := enc.DecodeString(parts[2])
	want, err2 := enc.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, rounds, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// decoyHash is checked for a sign-in to an account with no password, so
// it takes as long as a real one and the time tells nothing.
var decoyHash = sync.OnceValue(func() string {
	h, err := hashPassword(randomToken())
	if err != nil {
		panic(err)
	}
	return h
})

// passwordProblem says what is wrong with a new password, or "".
func passwordProblem(pw string, u *User) string {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < pwMin:
		return fmt.Sprintf("Use at least %d characters.", pwMin)
	case len(pw) > pwMax:
		return fmt.Sprintf("Use at most %d characters.", pwMax)
	case strings.TrimSpace(pw) == "":
		return "Use more than spaces."
	}
	low := strings.ToLower(pw)
	if low == strings.ToLower(u.Email) || (u.Username != "" && low == strings.ToLower(u.Username)) {
		return "Use something other than your email or username."
	}
	return ""
}

// ---------- store

func (s *Store) PasswordHash(ctx context.Context, userID int64) (string, time.Time, error) {
	var h string
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT hash, updated_at FROM passwords WHERE user_id = ?`, userID).Scan(&h, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	return h, time.Unix(at, 0), err
}

func (s *Store) SetPassword(ctx context.Context, userID int64, hash string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO passwords (user_id, hash, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET hash = excluded.hash, updated_at = excluded.updated_at`, userID, hash, time.Now().Unix())
	return err
}

func (s *Store) RemovePassword(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM passwords WHERE user_id = ?`, userID)
	return err
}

// SessionStarted is when this browser's sign-in happened.
func (s *Store) SessionStarted(ctx context.Context, tokenHash string) (time.Time, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT created_at FROM sessions WHERE token_hash = ?`, tokenHash).Scan(&at)
	return time.Unix(at, 0), err
}

// ---------- signing in

// POST /auth/password {login, password}: login is the email address or the
// username. Never makes an account.
func (a *App) passwordSignIn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if body.Password == "" || len(body.Password) > pwMax {
		writeError(w, http.StatusBadRequest, errors.New("enter your password"))
		return
	}
	ctx := r.Context()
	email, _ := a.signInEmail(ctx, body.Login)
	if email == "" {
		writeError(w, http.StatusBadRequest, errors.New("enter your email address or username"))
		return
	}
	// Per address and per account: guessing is slow from many addresses too.
	if !a.ipLimit.Allow(a.rateKey(r)) || !a.passwordLimit.Allow(email) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many sign-in attempts; wait 15 minutes, or sign in with an email code"))
		return
	}
	wrong := errors.New("that email or username and password do not match")
	u, err := a.store.UserByEmail(ctx, email)
	hash := ""
	if err == nil {
		hash, _, err = a.store.PasswordHash(ctx, u.ID)
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if hash == "" {
		checkPassword(decoyHash(), body.Password)
		writeError(w, http.StatusUnauthorized, wrong)
		return
	}
	if !checkPassword(hash, body.Password) {
		slog.Info("wrong password", "user", u.ID)
		writeError(w, http.StatusUnauthorized, wrong)
		return
	}
	twoStep, err := a.finishSignIn(w, r, u)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if twoStep {
		writeJSON(w, http.StatusOK, map[string]any{"twoStep": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

// ---------- Settings › Security

// errNotFresh: a change to how the account signs in needs a recent sign-in.
var errNotFresh = errors.New("for your safety, this needs a recent sign-in: sign out, sign in again, and do it within 15 minutes")

// freshSignIn says whether this browser signed in in the last pwFresh.
func (a *App) freshSignIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	at, err := a.store.SessionStarted(r.Context(), hashToken(c.Value))
	return err == nil && time.Since(at) < pwFresh
}

// GET /api/account/password
func (a *App) getPassword(w http.ResponseWriter, r *http.Request, u *User) {
	h, at, err := a.store.PasswordHash(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	fresh := a.freshSignIn(r)
	out := map[string]any{"set": h != "", "needsCurrent": h != "" && !fresh, "needsFresh": h == "" && !fresh, "min": pwMin}
	if h != "" {
		out["updatedAt"] = at
	}
	writeJSON(w, http.StatusOK, out)
}

// mayChangePassword checks the current password, unless there is none yet
// or this browser signed in moments ago.
func (a *App) mayChangePassword(w http.ResponseWriter, r *http.Request, u *User, current string) bool {
	h, _, err := a.store.PasswordHash(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return false
	}
	if a.freshSignIn(r) {
		return true
	}
	if h == "" {
		// A first password needs a recent sign-in too: else a stolen
		// session could add one and sign everyone else out.
		writeError(w, http.StatusForbidden, errNotFresh)
		return false
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many attempts; wait a few minutes"))
		return false
	}
	if current == "" || len(current) > pwMax || !checkPassword(h, current) {
		writeError(w, http.StatusUnprocessableEntity, errors.New("your current password is wrong. Forgot it? Sign out, sign in with an email code, and set a new one within 15 minutes"))
		return false
	}
	return true
}

// PUT /api/account/password {current, password}: set or change it. Other
// browsers are signed out.
func (a *App) setPassword(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if p := passwordProblem(body.Password, u); p != "" {
		writeError(w, http.StatusUnprocessableEntity, errors.New(p))
		return
	}
	if !a.mayChangePassword(w, r, u, body.Current) {
		return
	}
	h, err := hashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	ctx := r.Context()
	if err := a.store.SetPassword(ctx, u.ID, h); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	n := int64(0)
	if c, err := r.Cookie(sessionCookie); err == nil {
		n, _ = a.store.DeleteOtherSessions(ctx, u.ID, hashToken(c.Value))
	}
	slog.Info("password set", "user", u.ID, "signedOut", n)
	msg := "Password saved. Sign in with your email or username and this password."
	if n > 0 {
		msg += fmt.Sprintf(" Your %d other signed-in %s signed out.", n, map[bool]string{true: "browser was", false: "browsers were"}[n == 1])
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": msg})
}

// POST /api/account/password/remove {current}
func (a *App) removePassword(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Current string `json:"current"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.mayChangePassword(w, r, u, body.Current) {
		return
	}
	if err := a.store.RemovePassword(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("password removed", "user", u.ID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Password removed. Sign in with an email code."})
}
