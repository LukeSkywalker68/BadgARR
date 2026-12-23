package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Invitations (Settings › Invitations, admins) and signing up with one.
//
// An invitation is a code that a number of people can use, or a link for one
// person, which works for a week and, when it was emailed, only for that
// address. Signing up takes a username, an email address, a password and an
// invitation (none while sign-ups are open, or for the very first account);
// the account is made once the 6-digit code sent to the address is entered,
// and only then does the invitation count as used.

const invitesSchema = `
CREATE TABLE IF NOT EXISTS invites (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  secret TEXT NOT NULL UNIQUE,
  code TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  admin INTEGER NOT NULL DEFAULT 0,
  max_uses INTEGER NOT NULL,
  uses INTEGER NOT NULL DEFAULT 0,
  active INTEGER NOT NULL DEFAULT 1,
  created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS invite_uses (
  invite_id INTEGER NOT NULL REFERENCES invites(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  used_at INTEGER NOT NULL,
  PRIMARY KEY (invite_id, user_id)
);
CREATE TABLE IF NOT EXISTS signups (
  token_hash TEXT PRIMARY KEY,
  email TEXT NOT NULL,
  username TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  invite_id INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);`

const (
	inviteCode = "code" // several people, no end date
	inviteLink = "link" // one person, for inviteTTL

	inviteTTL     = 7 * 24 * time.Hour
	maxInviteUses = 1000
	maxInvites    = 500
	maxNote       = 500 // characters
	maxLabel      = 60
	// signupTTL is a little longer than the code's, so a code that still
	// works finds its sign-up.
	signupTTL = codeTTL + 5*time.Minute
)

// Invite is an invitation. A link's token is kept as a hash only, so its
// address is shown once, when it is made; a code is meant to be shared and
// can be looked up again.
type Invite struct {
	ID      int64      `json:"id"`
	Kind    string     `json:"kind"`
	Code    string     `json:"code,omitempty"`
	Label   string     `json:"label,omitempty"`
	Note    string     `json:"note,omitempty"`
	Email   string     `json:"email,omitempty"`
	Admin   bool       `json:"admin"`
	MaxUses int        `json:"maxUses"`
	Uses    int        `json:"uses"`
	Status  string     `json:"status"` // active, off, used or expired
	Created time.Time  `json:"created"`
	Expires *time.Time `json:"expires,omitempty"`
	By      string     `json:"by,omitempty"`
	People  []string   `json:"people"` // who signed up with it

	active  bool
	expires int64
}

func (i *Invite) setStatus(now time.Time) {
	switch {
	case i.Uses >= i.MaxUses:
		i.Status = "used"
	case i.expires > 0 && i.expires <= now.Unix():
		i.Status = "expired"
	case !i.active:
		i.Status = "off"
	default:
		i.Status = "active"
	}
}

// problem says why an invitation cannot be used, or nil.
func (i *Invite) problem(email string) error {
	switch {
	case i.Status == "used":
		return errors.New("this invitation has been used already; ask for a new one")
	case i.Status == "expired":
		return errors.New("this invitation has expired; ask for a new one")
	case i.Status != "active":
		return errInviteUnknown
	case i.Email != "" && email != "" && i.Email != email:
		return errors.New("this invitation is for another email address")
	}
	return nil
}

var (
	errInviteUnknown = errors.New("this invite code is not valid; check it, or ask for a new one")
	errInviteLink    = errors.New("this link does not work any more; ask for a new one, or enter an invite code")
	errInviteNeeded  = errors.New("enter your invite code: this BadgARR takes new accounts by invitation")
	errInviteTaken   = errors.New("there is an invitation with this code already; pick another")
	errInvitesFull   = fmt.Errorf("there are %d invitations already; delete old ones first", maxInvites)
	errInviteGone    = errors.New("this invitation can no longer be used; ask for a new one")
	errHasAccount    = errors.New("this email address has an account already; sign in instead")
	inviteCodeForm   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{5,63}$`)
)

// inviteSecrets are the hashes a typed code or a link's token may have. A
// code counts the same in capitals and small letters.
func inviteSecrets(typed string) (code, link string) {
	typed = strings.TrimSpace(typed)
	return hashToken("code:" + strings.ToUpper(typed)), hashToken("link:" + typed)
}

// ---------- store

const inviteCols = "i.id, i.kind, i.code, i.label, i.note, i.email, i.admin, i.max_uses, i.uses, i.active, i.created_at, i.expires_at, COALESCE(NULLIF(u.username, ''), NULLIF(u.name, ''), '')"

func scanInvite(row interface{ Scan(...any) error }) (*Invite, error) {
	i := Invite{People: []string{}}
	var created int64
	err := row.Scan(&i.ID, &i.Kind, &i.Code, &i.Label, &i.Note, &i.Email, &i.Admin, &i.MaxUses, &i.Uses, &i.active, &created, &i.expires, &i.By)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	i.Created = time.Unix(created, 0)
	if i.expires > 0 {
		t := time.Unix(i.expires, 0)
		i.Expires = &t
	}
	i.setStatus(time.Now())
	return &i, nil
}

// InviteBySecret finds the invitation with a code or a link's token.
func (s *Store) InviteBySecret(ctx context.Context, typed string) (*Invite, error) {
	code, link := inviteSecrets(typed)
	return scanInvite(s.db.QueryRowContext(ctx, "SELECT "+inviteCols+" FROM invites i LEFT JOIN users u ON u.id = i.created_by WHERE i.secret IN (?, ?)", code, link)) // NOSONAR: built only from constants; values go in as ? parameters
}

func (s *Store) inviteByID(ctx context.Context, id int64) (*Invite, error) {
	return scanInvite(s.db.QueryRowContext(ctx, "SELECT "+inviteCols+" FROM invites i LEFT JOIN users u ON u.id = i.created_by WHERE i.id = ?", id)) // NOSONAR: built only from constants; values go in as ? parameters
}

// Invites are all invitations, the newest first, with who used them.
func (s *Store) Invites(ctx context.Context) ([]*Invite, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+inviteCols+" FROM invites i LEFT JOIN users u ON u.id = i.created_by ORDER BY i.id DESC") // NOSONAR: built only from constants
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Invite{}
	byID := map[int64]*Invite{}
	for rows.Next() {
		i, err := scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
		byID[i.ID] = i
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // the store has one connection
	used, err := s.db.QueryContext(ctx, `SELECT x.invite_id, COALESCE(NULLIF(u.username, ''), u.email) FROM invite_uses x JOIN users u ON u.id = x.user_id ORDER BY x.used_at`)
	if err != nil {
		return nil, err
	}
	defer used.Close()
	for used.Next() {
		var id int64
		var who string
		if err := used.Scan(&id, &who); err != nil {
			return nil, err
		}
		if i := byID[id]; i != nil {
			i.People = append(i.People, who)
		}
	}
	return out, used.Err()
}

// AddInvite keeps a new invitation under its secret (inviteSecrets).
func (s *Store) AddInvite(ctx context.Context, i *Invite, secret string, by int64) (*Invite, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM invites").Scan(&n); err != nil {
		return nil, err
	}
	if n >= maxInvites {
		return nil, errInvitesFull
	}
	expires := int64(0)
	if i.Expires != nil {
		expires = i.Expires.Unix()
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO invites (kind, secret, code, label, note, email, admin, max_uses, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, i.Kind, secret, i.Code, i.Label, i.Note, i.Email, i.Admin, i.MaxUses, by, time.Now().Unix(), expires)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errInviteTaken
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.inviteByID(ctx, id)
}

func (s *Store) changeInvite(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetInviteActive turns an invitation off, or on again.
func (s *Store) SetInviteActive(ctx context.Context, id int64, on bool) error {
	return s.changeInvite(ctx, "UPDATE invites SET active = ? WHERE id = ?", on, id)
}

// DeleteInvite removes an invitation; the accounts made with it stay.
func (s *Store) DeleteInvite(ctx context.Context, id int64) error {
	return s.changeInvite(ctx, "DELETE FROM invites WHERE id = ?", id)
}

// signup is a sign-up waiting for the code sent to its email address.
type signup struct {
	email, username, passwordHash string
	inviteID                      int64 // 0: without an invitation
}

func (s *Store) AddSignup(ctx context.Context, tokenHash string, p signup) error {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `INSERT INTO signups (token_hash, email, username, password_hash, invite_id, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		tokenHash, p.email, p.username, p.passwordHash, p.inviteID, now.Unix(), now.Add(signupTTL).Unix())
	return err
}

// SignupEmail is the address of a waiting sign-up.
func (s *Store) SignupEmail(ctx context.Context, tokenHash string) (string, error) {
	var email string
	err := s.db.QueryRowContext(ctx, `SELECT email FROM signups WHERE token_hash = ? AND expires_at > ?`, tokenHash, time.Now().Unix()).Scan(&email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return email, err
}

// FinishSignup makes the account of a sign-up whose address is confirmed,
// and counts its invitation as used, both or neither: of two people with the
// last use of a code, one gets in. open says whether sign-ups need no
// invitation; the very first account never does, and is the admin.
func (s *Store) FinishSignup(ctx context.Context, tokenHash string, open bool) (*User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	var p signup
	err = tx.QueryRowContext(ctx, `SELECT email, username, password_hash, invite_id FROM signups WHERE token_hash = ? AND expires_at > ?`, tokenHash, now).
		Scan(&p.email, &p.username, &p.passwordHash, &p.inviteID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var users int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		return nil, err
	}
	admin := users == 0
	if p.inviteID != 0 {
		// The invitation as it is now: used up, off or gone meanwhile?
		var makesAdmin bool
		err := tx.QueryRowContext(ctx, `UPDATE invites SET uses = uses + 1 WHERE id = ? AND active = 1 AND uses < max_uses AND (expires_at = 0 OR expires_at > ?) RETURNING admin`, p.inviteID, now).Scan(&makesAdmin)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errInviteGone
		}
		if err != nil {
			return nil, err
		}
		admin = admin || makesAdmin
	} else if users > 0 && !open {
		return nil, errInviteNeeded
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO users (email, username, is_admin, created_at) VALUES (?, ?, ?, ?)`, p.email, p.username, admin, now)
	if err != nil {
		switch {
		case !strings.Contains(err.Error(), "UNIQUE"):
			return nil, err
		case strings.Contains(err.Error(), "username"):
			return nil, errUsernameTaken
		}
		return nil, errHasAccount
	}
	id, _ := res.LastInsertId()
	if _, err := tx.ExecContext(ctx, `INSERT INTO passwords (user_id, hash, updated_at) VALUES (?, ?, ?)`, id, p.passwordHash, now); err != nil {
		return nil, err
	}
	if p.inviteID != 0 {
		if _, err := tx.ExecContext(ctx, `INSERT INTO invite_uses (invite_id, user_id, used_at) VALUES (?, ?, ?)`, p.inviteID, id, now); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM signups WHERE email = ?`, p.email); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.UserByID(ctx, id)
}

// ---------- signing up

// inviteOnly says whether a new account needs an invitation: sign-ups are
// closed and the server has its first account.
func (a *App) inviteOnly(ctx context.Context) bool {
	if a.cfg.Signups == "open" {
		return false
	}
	n, err := a.store.CountUsers(ctx)
	return err != nil || n > 0
}

// writeFieldError is writeError for one field of a form.
func writeFieldError(w http.ResponseWriter, field string, err error) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error(), "field": field})
}

var errTooMany = errors.New("too many attempts; wait a few minutes")

// POST /auth/invite {invite}: what the sign-up page shows for a link.
func (a *App) invitePage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Invite string `json:"invite"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errTooMany)
		return
	}
	i, err := a.usableInvite(r.Context(), body.Invite, "")
	if err != nil {
		if errors.Is(err, inviteProblem{errInviteUnknown}) { // nobody typed this one
			err = inviteProblem{errInviteLink}
		}
		writeInviteError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": i.Kind, "by": i.By, "note": i.Note, "email": i.Email, "admin": i.Admin})
}

type inviteProblem struct{ error }

// usableInvite finds the invitation typed, if email may use it.
func (a *App) usableInvite(ctx context.Context, typed, email string) (*Invite, error) {
	i, err := a.store.InviteBySecret(ctx, typed)
	if errors.Is(err, ErrNotFound) {
		return nil, inviteProblem{errInviteUnknown}
	}
	if err != nil {
		return nil, err
	}
	if err := i.problem(email); err != nil {
		return nil, inviteProblem{err}
	}
	return i, nil
}

func writeInviteError(w http.ResponseWriter, err error) {
	if p, ok := err.(inviteProblem); ok {
		writeFieldError(w, "invite", p.error)
		return
	}
	writeError(w, http.StatusInternalServerError, err)
}

// POST /auth/signup/start {username, email, password, invite}: checks the
// form and sends the code that confirms the address. The answer's signup
// goes back with the code: a code only finishes the sign-up it was sent for,
// so nobody can put their own password on someone else's sign-up.
func (a *App) signupStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
		Invite   string `json:"invite"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errTooMany)
		return
	}
	ctx := r.Context()
	username, email := normUsername(body.Username), normEmail(body.Email)
	if username == "" {
		writeFieldError(w, "username", errors.New("a username is 3 to 30 letters, digits, dots, dashes or underscores, starting with a letter or digit"))
		return
	}
	if email == "" {
		writeFieldError(w, "email", errors.New("enter a valid email address"))
		return
	}
	if p := passwordProblem(body.Password, &User{Email: email, Username: username}); p != "" {
		writeFieldError(w, "password", errors.New(p))
		return
	}
	p := signup{email: email, username: username}
	if strings.TrimSpace(body.Invite) != "" {
		i, err := a.usableInvite(ctx, body.Invite, email)
		if err != nil {
			writeInviteError(w, err)
			return
		}
		p.inviteID = i.ID
	} else if a.inviteOnly(ctx) {
		writeFieldError(w, "invite", errInviteNeeded)
		return
	}
	if _, err := a.store.UserByUsername(ctx, username); err == nil {
		writeFieldError(w, "username", errUsernameTaken)
		return
	} else if !errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if n, err := a.store.RecentCodes(ctx, email, time.Now().Add(-codeWindow)); err != nil {
		codeNotSent(w, err)
		return
	} else if n >= codesPerWindow {
		writeError(w, http.StatusTooManyRequests, errors.New("a code was sent several times already; wait 15 minutes or use the last code"))
		return
	}
	hash, err := hashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	p.passwordHash = hash
	token := randomToken()
	// The same answer whether or not the address has an account: only its
	// owner learns that, by email.
	ok := map[string]string{"signup": token, "email": email, "message": "A 6-digit code is on its way to " + email + ". It works for 10 minutes."}
	if _, err := a.store.UserByEmail(ctx, email); err == nil {
		if err := a.store.AddCode(ctx, email, "none:"+randomToken(), codeTTL); err != nil {
			codeNotSent(w, err)
			return
		}
		if err := a.sendMessage(ctx, email, "You already have a Badgarr account", []string{
			"Someone, probably you, tried to sign up for Badgarr with this email address.",
			"It has an account already, so none was made. Sign in with it instead: with your",
			"password, or with a code sent to this address.",
			"",
			"If it was not you, ignore this email.",
		}); err != nil {
			slog.Error("sending the note about an existing account", "err", err)
		}
		writeJSON(w, http.StatusOK, ok)
		return
	} else if !errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	code := sixDigits()
	if err := a.store.AddSignup(ctx, hashToken(token), p); err != nil {
		codeNotSent(w, err)
		return
	}
	if err := a.store.AddCode(ctx, email, signupCodeHash(email, token, code), codeTTL); err != nil {
		codeNotSent(w, err)
		return
	}
	m := a.mail()
	send := m.SendCode
	if s, ok := m.(signupMailer); ok {
		send = s.SendSignupCode
	}
	if err := send(ctx, email, code); err != nil {
		slog.Error("sending a sign-up code", "err", err)
		writeError(w, http.StatusBadGateway, errors.New("the email with your code could not be sent; tell the owner of this BadgARR"))
		return
	}
	writeJSON(w, http.StatusOK, ok)
}

// signupCodeHash binds a code to its sign-up. It never matches a sign-in
// code's (codeHash), so neither kind works in place of the other.
func signupCodeHash(email, token, code string) string {
	return codeHash(email, "signup\x00"+token+"\x00"+code)
}

// POST /auth/signup/verify {signup, code}: makes the account and signs in.
func (a *App) signupVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Signup string `json:"signup"`
		Code   string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if len(body.Code) != 6 {
		writeError(w, http.StatusBadRequest, errors.New("enter the 6-digit code from the email"))
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errTooMany)
		return
	}
	ctx := r.Context()
	wrong := errors.New("that code is wrong or has expired")
	email, err := a.store.SignupEmail(ctx, hashToken(body.Signup))
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusUnauthorized, wrong)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	ok, err := a.store.UseCode(ctx, email, signupCodeHash(email, body.Signup, body.Code), codeAttempts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, wrong)
		return
	}
	u, err := a.store.FinishSignup(ctx, hashToken(body.Signup), a.cfg.Signups == "open")
	if err != nil {
		status := http.StatusInternalServerError
		for _, known := range []error{errUsernameTaken, errHasAccount, errInviteNeeded, errInviteGone} {
			if errors.Is(err, known) { // taken or used up while the code was on its way
				status = http.StatusConflict
			}
		}
		writeError(w, status, err)
		return
	}
	slog.Info("account created", "user", u.ID, "provider", "sign-up", "admin", u.IsAdmin)
	if err := a.startSession(w, r, u); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

// sendMessage emails a plain text message.
func (a *App) sendMessage(ctx context.Context, to, subject string, lines []string) error {
	m, ok := a.mail().(messenger)
	if !ok {
		return errors.New("no mail server is set up")
	}
	return m.SendMessage(ctx, to, subject, lines)
}

// ---------- Settings › Invitations

// GET /api/invites
func (a *App) listInvites(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "see invitations") {
		return
	}
	list, err := a.store.Invites(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list, "canEmail": a.conf().HasSMTP(), "open": a.cfg.Signups == "open"})
}

// plainText is one line, or with lines several, of what an admin typed,
// without control characters.
func plainText(s string, lines bool) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r == '\n' && lines {
			return r
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// POST /api/invites: a code {kind: "code", code, label, maxUses}, or a link
// {kind: "link", email, note, admin, send}. A link's address is only in this
// answer; send emails it to the address too.
func (a *App) addInvite(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "invite people") {
		return
	}
	var body struct {
		Kind    string `json:"kind"`
		Code    string `json:"code"`
		Label   string `json:"label"`
		MaxUses int    `json:"maxUses"`
		Email   string `json:"email"`
		Note    string `json:"note"`
		Admin   bool   `json:"admin"`
		Send    bool   `json:"send"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	i := &Invite{Kind: body.Kind}
	var secret, token string
	switch body.Kind {
	case inviteCode:
		i.Code, i.Label, i.MaxUses = strings.TrimSpace(body.Code), plainText(body.Label, false), body.MaxUses
		if !inviteCodeForm.MatchString(i.Code) {
			writeFieldError(w, "code", errors.New("a code is 6 to 64 letters, digits, dashes or underscores"))
			return
		}
		if utf8.RuneCountInString(i.Label) > maxLabel {
			writeFieldError(w, "label", fmt.Errorf("a label may be up to %d characters", maxLabel))
			return
		}
		if i.MaxUses < 1 || i.MaxUses > maxInviteUses {
			writeFieldError(w, "maxUses", fmt.Errorf("enter how many people may use it, from 1 to %d", maxInviteUses))
			return
		}
		secret, _ = inviteSecrets(i.Code)
	case inviteLink:
		if strings.TrimSpace(body.Email) != "" || body.Send {
			if i.Email = normEmail(body.Email); i.Email == "" {
				writeFieldError(w, "email", errors.New("enter a valid email address"))
				return
			}
			if _, err := a.store.UserByEmail(r.Context(), i.Email); err == nil {
				writeFieldError(w, "email", errors.New("this person has an account already"))
				return
			}
		}
		if body.Send && !a.conf().HasSMTP() {
			writeFieldError(w, "email", errors.New("BadgARR has no mail server yet: set one up under Settings › Connections › Email, or create a link"))
			return
		}
		i.Note, i.Admin, i.MaxUses = plainText(body.Note, true), body.Admin, 1
		if utf8.RuneCountInString(i.Note) > maxNote {
			writeFieldError(w, "note", fmt.Errorf("a note may be up to %d characters", maxNote))
			return
		}
		expires := time.Now().Add(inviteTTL)
		i.Expires = &expires
		token = randomToken()
		_, secret = inviteSecrets(token)
	default:
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	made, err := a.store.AddInvite(r.Context(), i, secret, u.ID)
	if errors.Is(err, errInviteTaken) {
		writeFieldError(w, "code", err)
		return
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, errInvitesFull) {
			status = http.StatusConflict
		}
		writeError(w, status, err)
		return
	}
	slog.Info("invitation made", "by", u.ID, "kind", made.Kind, "admin", made.Admin, "emailed", body.Send)
	out := map[string]any{"invite": made}
	if token != "" {
		link := a.link(r, "/#/signup?invite="+token)
		out["link"] = link
		if body.Send {
			if err := a.sendMessage(r.Context(), made.Email, "You are invited to Badgarr", inviteMail(made, link)); err != nil {
				slog.Error("sending an invitation", "err", err)
				out["problem"] = "The email could not be sent; check Settings › Connections › Email. The invitation works: copy the link and send it yourself."
			} else {
				out["sent"] = true
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func inviteMail(i *Invite, link string) []string {
	from := "You are invited to Badgarr."
	if i.By != "" {
		from = i.By + " invites you to Badgarr."
	}
	out := []string{from, "Badgarr puts badges on the posters of a Silo media server."}
	if i.Note != "" {
		out = append(append(out, ""), strings.Split(i.Note, "\n")...)
	}
	return append(out, "", "Make your account here:", "", "    "+link, "", "The link works once, for "+strconv.Itoa(int(inviteTTL.Hours()/24))+" days, with this email address.")
}

func inviteID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

func (a *App) answerInvite(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, errors.New("this invitation is gone"))
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// PUT /api/invites/{id} {active}
func (a *App) setInvite(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "change invitations") {
		return
	}
	var body struct {
		Active bool `json:"active"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	a.answerInvite(w, a.store.SetInviteActive(r.Context(), inviteID(r), body.Active))
}

// DELETE /api/invites/{id}
func (a *App) deleteInvite(w http.ResponseWriter, r *http.Request, u *User) {
	if onlyAdmin(w, u, "delete invitations") {
		a.answerInvite(w, a.store.DeleteInvite(r.Context(), inviteID(r)))
	}
}
