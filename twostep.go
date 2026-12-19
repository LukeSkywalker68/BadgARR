package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // NOSONAR: TOTP (RFC 6238) as authenticator apps use it is HMAC-SHA1
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"
)

// Two-step sign-in: after the email code (or GitHub, Google, single
// sign-on), a 6-digit code from an authenticator app (TOTP, RFC 6238), or
// one of ten single-use recovery codes.

const twoStepSchema = `
CREATE TABLE IF NOT EXISTS two_step (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  secret TEXT NOT NULL,
  enabled_at INTEGER NOT NULL DEFAULT 0,
  last_step INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS recovery_codes (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash TEXT NOT NULL,
  used_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, code_hash)
);
CREATE TABLE IF NOT EXISTS two_step_pending (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  attempts INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER NOT NULL
);`

const (
	twoStepCookie   = "badgarr_two_step"
	twoStepTTL      = 10 * time.Minute
	twoStepAttempts = 5
	totpPeriod      = 30
	recoveryCount   = 10
	// recoveryAlphabet leaves out letters and digits that look alike.
	recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// totpCode is the 6-digit code for a time step.
func totpCode(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// totpMatch finds the step a code belongs to: the current one or either
// neighbour (a clock a little off), and only steps after the last used
// one, so a code works once. 0: no match.
func totpMatch(secretB32, code string, now time.Time, lastStep int64) int64 {
	secret, err := b32.DecodeString(secretB32)
	if err != nil || len(code) != 6 {
		return 0
	}
	cur := now.Unix() / totpPeriod
	for _, step := range []int64{cur - 1, cur, cur + 1} {
		if step > lastStep && subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			return step
		}
	}
	return 0
}

func newRecoveryCode() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = recoveryAlphabet[int(b[i])%len(recoveryAlphabet)]
	}
	return string(b[:4]) + "-" + string(b[4:])
}

// normCode keeps the letters and digits of a typed code, lower case.
func normCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func recoveryHash(userID int64, code string) string {
	return hashToken(strconv.FormatInt(userID, 10) + "\x00" + normCode(code))
}

// ---------- store

type twoStepState struct {
	Secret    string
	Enabled   bool
	EnabledAt time.Time
	LastStep  int64
}

func (s *Store) TwoStep(ctx context.Context, userID int64) (*twoStepState, error) {
	var t twoStepState
	var enabled int64
	err := s.db.QueryRowContext(ctx, `SELECT secret, enabled_at, last_step FROM two_step WHERE user_id = ?`, userID).Scan(&t.Secret, &enabled, &t.LastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.Enabled = enabled > 0
	if t.Enabled {
		t.EnabledAt = time.Unix(enabled, 0)
	}
	return &t, nil
}

// TwoStepOn says whether the account needs the second step to sign in.
func (s *Store) TwoStepOn(ctx context.Context, userID int64) (bool, error) {
	t, err := s.TwoStep(ctx, userID)
	return t != nil && t.Enabled, err
}

// StartTwoStep keeps a new secret, not in use until EnableTwoStep.
func (s *Store) StartTwoStep(ctx context.Context, userID int64, secret string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO two_step (user_id, secret, enabled_at, last_step, created_at) VALUES (?, ?, 0, 0, ?)
		ON CONFLICT(user_id) DO UPDATE SET secret = excluded.secret, enabled_at = 0, last_step = 0, created_at = excluded.created_at
		WHERE two_step.enabled_at = 0`, userID, secret, time.Now().Unix())
	return err
}

// useStep records a code's step: false if another request used it (or a
// later one) first.
func (s *Store) useStep(ctx context.Context, userID, step int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE two_step SET last_step = ? WHERE user_id = ? AND last_step < ?`, step, userID, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// EnableTwoStep turns the second step on and replaces the recovery codes.
func (s *Store) EnableTwoStep(ctx context.Context, userID int64, codes []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE two_step SET enabled_at = ? WHERE user_id = ? AND enabled_at = 0`, time.Now().Unix(), userID); err != nil {
		return err
	}
	if err := setRecoveryCodes(ctx, tx, userID, codes); err != nil {
		return err
	}
	return tx.Commit()
}

func setRecoveryCodes(ctx context.Context, tx *sql.Tx, userID int64, codes []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, c := range codes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, userID, recoveryHash(userID, c)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) NewRecoveryCodes(ctx context.Context, userID int64, codes []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := setRecoveryCodes(ctx, tx, userID, codes); err != nil {
		return err
	}
	return tx.Commit()
}

// UseRecoveryCode spends a recovery code: false if it is not one of the
// account's unused codes.
func (s *Store) UseRecoveryCode(ctx context.Context, userID int64, code string) (bool, error) {
	if len(normCode(code)) != 8 {
		return false, nil
	}
	res, err := s.db.ExecContext(ctx, `UPDATE recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at = 0`, time.Now().Unix(), userID, recoveryHash(userID, code))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) RecoveryLeft(ctx context.Context, userID int64) int {
	var n int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM recovery_codes WHERE user_id = ? AND used_at = 0`, userID).Scan(&n)
	return n
}

// TurnOffTwoStep removes the second step and its recovery codes.
func (s *Store) TurnOffTwoStep(ctx context.Context, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM two_step WHERE user_id = ?`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AddTwoStepPending(ctx context.Context, hash string, userID int64) error {
	now := time.Now()
	_, _ = s.db.ExecContext(ctx, `DELETE FROM two_step_pending WHERE expires_at <= ?`, now.Unix())
	_, err := s.db.ExecContext(ctx, `INSERT INTO two_step_pending (token_hash, user_id, expires_at) VALUES (?, ?, ?)`, hash, userID, now.Add(twoStepTTL).Unix())
	return err
}

// TwoStepPending is the account a half-finished sign-in belongs to,
// counting this attempt; 0 when it is unknown, expired or out of tries.
func (s *Store) TwoStepPending(ctx context.Context, hash string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE two_step_pending SET attempts = attempts + 1 WHERE token_hash = ? AND expires_at > ? AND attempts < ?`, hash, time.Now().Unix(), twoStepAttempts)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, nil
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `SELECT user_id FROM two_step_pending WHERE token_hash = ?`, hash).Scan(&id)
	return id, err
}

func (s *Store) DeleteTwoStepPending(ctx context.Context, hash string) {
	_, _ = s.db.ExecContext(ctx, `DELETE FROM two_step_pending WHERE token_hash = ?`, hash)
}

// ---------- checking a code

// checkSecondStep accepts an authenticator code or an unused recovery
// code. recovery: a recovery code was spent.
func (a *App) checkSecondStep(ctx context.Context, userID int64, code string) (ok, recovery bool, err error) {
	t, err := a.store.TwoStep(ctx, userID)
	if err != nil || t == nil || !t.Enabled {
		return false, false, err
	}
	if c := normCode(code); len(c) == 6 {
		step := totpMatch(t.Secret, c, time.Now(), t.LastStep)
		if step == 0 {
			return false, false, nil
		}
		ok, err := a.store.useStep(ctx, userID, step)
		return ok, false, err
	}
	ok, err = a.store.UseRecoveryCode(ctx, userID, code)
	return ok, ok, err
}

// finishSignIn signs a verified person in, or, when their account has the
// second step on, starts it: twoStep true, and the browser gets a cookie
// for POST /auth/two-step.
func (a *App) finishSignIn(w http.ResponseWriter, r *http.Request, u *User) (twoStep bool, err error) {
	on, err := a.store.TwoStepOn(r.Context(), u.ID)
	if err != nil {
		return false, err
	}
	if !on {
		return false, a.startSession(w, r, u)
	}
	token := randomToken()
	if err := a.store.AddTwoStepPending(r.Context(), hashToken(token), u.ID); err != nil {
		return false, err
	}
	http.SetCookie(w, &http.Cookie{ // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
		Name: twoStepCookie, Value: token, Path: "/auth/", HttpOnly: true, Secure: a.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(twoStepTTL.Seconds()),
	})
	return true, nil
}

// POST /auth/two-step {code}: the second step of a sign-in.
func (a *App) twoStepVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many sign-in attempts; wait a few minutes"))
		return
	}
	c, err := r.Cookie(twoStepCookie)
	if err != nil || c.Value == "" {
		writeError(w, http.StatusUnauthorized, errors.New("the sign-in took too long; start again"))
		return
	}
	ctx := r.Context()
	hash := hashToken(c.Value)
	userID, err := a.store.TwoStepPending(ctx, hash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if userID == 0 {
		a.clearTwoStepCookie(w, r)
		writeError(w, http.StatusUnauthorized, errors.New("the sign-in took too long or had too many wrong codes; start again"))
		return
	}
	ok, recovery, err := a.checkSecondStep(ctx, userID, body.Code)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, errors.New("that code is wrong or was used already"))
		return
	}
	a.store.DeleteTwoStepPending(ctx, hash)
	a.clearTwoStepCookie(w, r)
	u, err := a.store.UserByID(ctx, userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, errors.New("start again"))
		return
	}
	if err := a.startSession(w, r, u); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"user": u}
	if recovery {
		left := a.store.RecoveryLeft(ctx, u.ID)
		slog.Info("recovery code used", "user", u.ID, "left", left)
		out["message"] = fmt.Sprintf("You used a recovery code; %d left. Make new ones in Settings › Security.", left)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) clearTwoStepCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: twoStepCookie, Value: "", Path: "/auth/", MaxAge: -1, HttpOnly: true, Secure: a.secure(r), SameSite: http.SameSiteLaxMode}) // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
}

// ---------- Settings › Security

// GET /api/account/two-step
func (a *App) getTwoStep(w http.ResponseWriter, r *http.Request, u *User) {
	t, err := a.store.TwoStep(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := map[string]any{"enabled": t != nil && t.Enabled, "needsFresh": !a.freshSignIn(r)}
	if t != nil && t.Enabled {
		out["enabledAt"] = t.EnabledAt
		out["recoveryLeft"] = a.store.RecoveryLeft(r.Context(), u.ID)
	}
	writeJSON(w, http.StatusOK, out)
}

// qrSVG draws text as a QR code.
func qrSVG(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	n := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

// POST /api/account/two-step/setup: a new secret to add to an
// authenticator app (as a QR code or typed), in use once confirmed.
func (a *App) setupTwoStep(w http.ResponseWriter, r *http.Request, u *User) {
	ctx := r.Context()
	// Else a stolen session could put its own app on the account and keep
	// the owner out.
	if !a.freshSignIn(r) {
		writeError(w, http.StatusForbidden, errNotFresh)
		return
	}
	if on, err := a.store.TwoStepOn(ctx, u.ID); err != nil || on {
		writeError(w, http.StatusConflict, errors.New("two-step sign-in is on already; turn it off first to use another app"))
		return
	}
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	secret := b32.EncodeToString(raw)
	if err := a.store.StartTwoStep(ctx, u.ID, secret); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	label := u.Email
	if u.Username != "" {
		label = u.Username
	}
	q := url.Values{"secret": {secret}, "issuer": {"BadgARR"}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {strconv.Itoa(totpPeriod)}}
	uri := "otpauth://totp/" + url.PathEscape("BadgARR:"+label) + "?" + q.Encode()
	svg, err := qrSVG(uri)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// Grouped in fours, for typing.
	var groups []string
	for i := 0; i < len(secret); i += 4 {
		groups = append(groups, secret[i:min(i+4, len(secret))])
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": strings.Join(groups, " "), "uri": uri, "qr": svg})
}

func newRecoveryCodes() []string {
	codes := make([]string, recoveryCount)
	for i := range codes {
		codes[i] = newRecoveryCode()
	}
	return codes
}

// POST /api/account/two-step/enable {code}: the app's first code turns it
// on; the answer has the recovery codes, shown this once.
func (a *App) enableTwoStep(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many attempts; wait a few minutes"))
		return
	}
	ctx := r.Context()
	if !a.freshSignIn(r) {
		writeError(w, http.StatusForbidden, errNotFresh)
		return
	}
	t, err := a.store.TwoStep(ctx, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if t == nil || t.Enabled {
		writeError(w, http.StatusConflict, errors.New("start again: press Set up two-step sign-in"))
		return
	}
	step := totpMatch(t.Secret, normCode(body.Code), time.Now(), t.LastStep)
	if step == 0 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("that code does not match; check the app shows BadgARR and that this device's clock is right"))
		return
	}
	if ok, err := a.store.useStep(ctx, u.ID, step); err != nil || !ok {
		writeError(w, http.StatusUnprocessableEntity, errors.New("that code was used already; wait for the next one"))
		return
	}
	codes := newRecoveryCodes()
	if err := a.store.EnableTwoStep(ctx, u.ID, codes); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("two-step sign-in on", "user", u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

// secondStepFor checks a code from the signed-in person for a change to
// their second step, with the same limits as signing in.
func (a *App) secondStepFor(w http.ResponseWriter, r *http.Request, u *User) bool {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return false
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many attempts; wait a few minutes"))
		return false
	}
	ok, _, err := a.checkSecondStep(r.Context(), u.ID, body.Code)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return false
	}
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, errors.New("that code is wrong or was used already"))
		return false
	}
	return true
}

// POST /api/account/two-step/disable {code}
func (a *App) disableTwoStep(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.secondStepFor(w, r, u) {
		return
	}
	if err := a.store.TurnOffTwoStep(r.Context(), u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("two-step sign-in off", "user", u.ID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Two-step sign-in is off."})
}

// POST /api/account/two-step/recovery {code}: ten new recovery codes; the
// old ones stop working.
func (a *App) newRecovery(w http.ResponseWriter, r *http.Request, u *User) {
	if !a.secondStepFor(w, r, u) {
		return
	}
	codes := newRecoveryCodes()
	if err := a.store.NewRecoveryCodes(r.Context(), u.ID, codes); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

// twoStepOffCommand is "badgarr two-step-off <email or username>", for an
// admin to run (docker exec) when someone lost both their app and their
// recovery codes.
func twoStepOffCommand(who string) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	store, err := OpenStore(cfg.DataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx := context.Background()
	var u *User
	if e := normEmail(who); e != "" {
		u, err = store.UserByEmail(ctx, e)
	} else {
		u, err = store.UserByUsername(ctx, who)
	}
	if err != nil {
		return fmt.Errorf("no account %q", who)
	}
	if err := store.TurnOffTwoStep(ctx, u.ID); err != nil {
		return err
	}
	fmt.Printf("Two-step sign-in is off for account %d. They sign in as before, without the app code, and can set it up again in Settings › Security.\n", u.ID)
	return nil
}
