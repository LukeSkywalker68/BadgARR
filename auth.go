package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"time"
)

const (
	sessionCookie  = "badgarr_session"
	sessionTTL     = 30 * 24 * time.Hour
	codeTTL        = 10 * time.Minute
	codeAttempts   = 5
	codesPerWindow = 3
	codeWindow     = 15 * time.Minute
)

type ctxKey int

const userKey ctxKey = 1

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func sixDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

// codeHash binds a code to its address so equal codes for two addresses
// never collide.
func codeHash(email, code string) string { return hashToken(email + "\x00" + code) }

// startSession signs a user in on this browser.
func (a *App) startSession(w http.ResponseWriter, r *http.Request, u *User) error {
	token := randomToken()
	if err := a.store.CreateSessionFor(r.Context(), hashToken(token), u.ID, sessionTTL, r.UserAgent()); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{ // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: a.secure(r),
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionTTL.Seconds()),
	})
	return nil
}

func (a *App) currentUser(r *http.Request) *User {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	hash := hashToken(c.Value)
	u, err := a.store.SessionUser(r.Context(), hash)
	if err != nil {
		return nil
	}
	_ = a.store.SessionSeen(r.Context(), hash) // for Settings › Security; at most every few minutes
	return u
}

// withUser puts the signed-in user (if any) on the request.
func (a *App) withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := a.currentUser(r); u != nil {
			r = r.WithContext(context.WithValue(r.Context(), userKey, u))
		}
		next.ServeHTTP(w, r)
	})
}

func userOf(r *http.Request) *User {
	u, _ := r.Context().Value(userKey).(*User)
	return u
}

// requireUser answers 401 unless someone is signed in.
func requireUser(h func(http.ResponseWriter, *http.Request, *User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := userOf(r)
		if u == nil {
			writeError(w, http.StatusUnauthorized, errors.New("sign in first"))
			return
		}
		h(w, r, u)
	}
}

// csrf guards every state-changing request: the page's own fetch calls add
// the X-Badgarr header, which a form or link on another site cannot send
// without a CORS preflight Badgarr never approves.
func csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions:
		case strings.HasPrefix(r.URL.Path, "/sync/") || strings.HasPrefix(r.URL.Path, "/pair/"):
			// Sync and pairing calls come from the plug-in with a secret,
			// never with a browser's cookies, so there is nothing to forge.
		default:
			if r.Header.Get("X-Badgarr") != "1" {
				writeError(w, http.StatusForbidden, errors.New("request blocked: missing X-Badgarr header"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// mayJoin says whether this address may make an account once the server
// has its first one.
func (a *App) mayJoin(email string) bool {
	return a.cfg.Signups == "open" || a.cfg.AllowedEmails[email]
}

// mayCreate says whether a new account may be made for this address.
func (a *App) mayCreate(ctx context.Context, email string) bool {
	if a.mayJoin(email) {
		return true
	}
	n, err := a.store.CountUsers(ctx)
	return err == nil && n == 0 // the very first account sets the server up
}

// signIn finds or creates the account for a verified identity.
func (a *App) signIn(ctx context.Context, provider, subject, email, name, avatar string) (*User, error) {
	if subject != "" {
		if u, err := a.store.UserByIdentity(ctx, provider, subject); err == nil {
			a.store.UpdateProfile(ctx, u.ID, name, avatar)
			return u, nil
		}
	}
	email = normEmail(email)
	if email == "" {
		return nil, errors.New("your account has no verified email address")
	}
	u, err := a.store.UserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		// The sign-up rule is checked inside CreateUser, with the count.
		u, err = a.store.CreateUser(ctx, email, name, avatar, a.mayJoin(email))
		if err == nil {
			slog.Info("account created", "user", u.ID, "provider", provider, "admin", u.IsAdmin)
		}
	}
	if err != nil {
		return nil, err
	}
	if subject != "" {
		if err := a.store.LinkIdentity(ctx, provider, subject, u.ID); err != nil {
			return nil, err
		}
	}
	a.store.UpdateProfile(ctx, u.ID, name, avatar)
	return u, nil
}

// POST /auth/email/start {email}
// codeNotSent answers a sign-in code the database could not keep: 500 in
// plain words, the same for every address, the database's own in the log.
func codeNotSent(w http.ResponseWriter, err error) {
	slog.Error("sign-in code: not kept", "err", err)
	writeError(w, http.StatusInternalServerError, plainError("BadgARR could not send a sign-in code; try again in a moment"))
}

func (a *App) emailStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many sign-in attempts; wait a few minutes"))
		return
	}
	ctx := r.Context()
	email, byName := a.signInEmail(ctx, body.Email)
	if email == "" {
		writeError(w, http.StatusBadRequest, errors.New("enter a valid email address or username"))
		return
	}
	// The same answers whether or not the address has an account, so the
	// form cannot be used to find out who uses this server: every address
	// has the same quota, and an address that cannot sign in records an
	// unusable code instead of getting an email.
	ok := map[string]string{"message": "If this address can sign in, a 6-digit code is on its way. It works for 10 minutes."}
	if byName {
		ok["message"] = "If this username can sign in, a 6-digit code is on its way to its account's email. It works for 10 minutes."
	}
	if n, err := a.store.RecentCodes(ctx, email, time.Now().Add(-codeWindow)); err != nil {
		codeNotSent(w, err)
		return
	} else if n >= codesPerWindow {
		writeError(w, http.StatusTooManyRequests, errors.New("a code was sent several times already; wait 15 minutes or use the last code"))
		return
	}
	_, err := a.store.UserByEmail(ctx, email)
	// A username never makes an account: only an address can.
	if errors.Is(err, ErrNotFound) && (byName || !a.mayCreate(ctx, email)) {
		// A real code hash is 64 hex digits; this one matches no code.
		if err := a.store.AddCode(ctx, email, "none:"+randomToken(), codeTTL); err != nil {
			codeNotSent(w, err)
			return
		}
		writeJSON(w, http.StatusOK, ok)
		return
	}
	code := sixDigits()
	if err := a.store.AddCode(ctx, email, codeHash(email, code), codeTTL); err != nil {
		codeNotSent(w, err)
		return
	}
	if err := a.mailer.SendCode(ctx, email, code); err != nil {
		slog.Error("sending sign-in code", "err", err)
		writeError(w, http.StatusBadGateway, errors.New("the sign-in email could not be sent; check the SMTP settings"))
		return
	}
	writeJSON(w, http.StatusOK, ok)
}

// POST /auth/email/verify {email, code}
func (a *App) emailVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	email, _ := a.signInEmail(r.Context(), body.Email)
	if email == "" || len(body.Code) != 6 {
		writeError(w, http.StatusBadRequest, errors.New("enter the 6-digit code from the email"))
		return
	}
	if !a.ipLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many sign-in attempts; wait a few minutes"))
		return
	}
	ok, err := a.store.UseCode(r.Context(), email, codeHash(email, body.Code), codeAttempts)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, errors.New("that code is wrong or has expired"))
		return
	}
	u, err := a.signIn(r.Context(), "email", "", email, "", "")
	if err != nil {
		writeError(w, http.StatusForbidden, err)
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

// POST /auth/logout
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.store.DeleteSession(r.Context(), hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure(r), SameSite: http.SameSiteLaxMode}) // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
	writeJSON(w, http.StatusOK, map[string]string{"message": "Signed out."})
}
