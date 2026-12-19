package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- single sign-on (OpenID Connect)

// fakeIdP is an OpenID Connect provider for the tests: discovery, token
// (client_secret_basic, PKCE) and userinfo.
type fakeIdP struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	codes  map[string]string // code → PKCE challenge
	claims map[string]any
	basic  int // token requests with Basic credentials
}

func newFakeIdP(t *testing.T) *fakeIdP {
	f := &fakeIdP{t: t, codes: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	base := f.srv.URL
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		json.NewEncoder(w).Encode(map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/token",
			"userinfo_endpoint": base + "/userinfo", "token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"}})
	case "/token":
		r.ParseForm()
		id, secret, ok := r.BasicAuth()
		if !ok || id != "bg" || secret != "s3cret" || r.Form.Get("client_secret") != "" {
			w.WriteHeader(401)
			return
		}
		f.basic++
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		want, found := f.codes[r.Form.Get("code")]
		delete(f.codes, r.Form.Get("code"))
		if !found || base64.RawURLEncoding.EncodeToString(sum[:]) != want {
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "at-1", "token_type": "Bearer"})
	case "/userinfo":
		if r.Header.Get("Authorization") != "Bearer at-1" {
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(f.claims)
	default:
		w.WriteHeader(404)
	}
}

// approve plays the person signing in at the provider.
func (f *fakeIdP) approve(location string) string {
	f.t.Helper()
	l, _ := url.Parse(location)
	q := l.Query()
	if l.Scheme+"://"+l.Host != f.srv.URL || l.Path != "/authorize" || q.Get("client_id") != "bg" || q.Get("scope") != "openid email profile" || q.Get("code_challenge_method") != "S256" {
		f.t.Fatalf("authorize request: %s", location)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	code := fmt.Sprintf("c%d", len(f.codes)+1)
	f.codes[code] = q.Get("code_challenge")
	return q.Get("redirect_uri") + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

func (f *fakeIdP) setClaims(c map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claims = c
}

func oidcHarness(t *testing.T) (*harness, *fakeIdP) {
	idp := newFakeIdP(t)
	h := newHarness(t)
	h.app.cfg.BaseURL = nil
	h.app.cfg.OIDCIssuer, _ = url.Parse(idp.srv.URL)
	h.app.cfg.OIDCClientID, h.app.cfg.OIDCSecret = "bg", "s3cret"
	h.app.cfg.OIDCName, h.app.cfg.OIDCScopes = "Authentik", "openid email profile"
	return h, idp
}

func (h *harness) oidcSignIn(idp *fakeIdP, c *http.Client) string {
	h.t.Helper()
	start, _ := h.redirect(c, h.srv.URL+"/auth/oidc/start")
	end, _ := h.redirect(c, idp.approve(start))
	return end
}

func TestOIDCSignIn(t *testing.T) {
	h, idp := oidcHarness(t)
	_, me := h.do(newClient(), "GET", "/api/me", "", false)
	if si, _ := me["signIn"].(map[string]any); si["oidc"] != "Authentik" {
		t.Fatalf("signIn = %v", me["signIn"])
	}
	// The first account, made by single sign-on, is the admin.
	idp.setClaims(map[string]any{"sub": "u-1", "email": "Owner@X.test", "email_verified": true, "preferred_username": "owner"})
	owner := browser()
	if msg := signInError(t, h.oidcSignIn(idp, owner)); msg != "" {
		t.Fatalf("sign-in refused: %s", msg)
	}
	u := h.me(owner)
	if u == nil || u["email"] != "owner@x.test" || u["isAdmin"] != true || u["name"] != "owner" {
		t.Fatalf("me = %v", u)
	}
	if idp.basic != 1 {
		t.Fatalf("token requests with Basic credentials: %d", idp.basic)
	}
	// The identity is linked under the issuer: a changed address still finds it.
	idp.setClaims(map[string]any{"sub": "u-1", "email": "new@x.test", "email_verified": "true"})
	again := browser()
	if msg := signInError(t, h.oidcSignIn(idp, again)); msg != "" || h.me(again)["email"] != "owner@x.test" {
		t.Fatalf("second sign-in: %q, %v", msg, h.me(again))
	}
	// An address the provider has not verified does not reach an account…
	idp.setClaims(map[string]any{"sub": "u-2", "email": "owner@x.test", "email_verified": false})
	if msg := signInError(t, h.oidcSignIn(idp, browser())); !strings.Contains(msg, "not verified") {
		t.Fatalf("unverified address: %q", msg)
	}
	// …unless the admin trusts the provider's addresses.
	h.app.cfg.OIDCTrustEmail = true
	trusted := browser()
	if msg := signInError(t, h.oidcSignIn(idp, trusted)); msg != "" || h.me(trusted)["email"] != "owner@x.test" {
		t.Fatalf("trusted address: %q", msg)
	}
	// Sign-ups stay closed for strangers.
	idp.setClaims(map[string]any{"sub": "u-3", "email": "stranger@x.test"})
	if msg := signInError(t, h.oidcSignIn(idp, browser())); !strings.Contains(msg, "not taking new accounts") {
		t.Fatalf("stranger: %q", msg)
	}
	// A provider that cannot be reached: a message, not a crash.
	h.app.oidc = oidcCache{}
	h.app.cfg.OIDCIssuer, _ = url.Parse("http://127.0.0.1:1")
	loc, _ := h.redirect(browser(), h.srv.URL+"/auth/oidc/start")
	if msg := signInError(t, loc); !strings.Contains(msg, "could not be reached") {
		t.Fatalf("unreachable: %q", msg)
	}
}

func TestOIDCConfig(t *testing.T) {
	t.Setenv("BADGARR_OIDC_ISSUER", "https://auth.example.com/application/o/badgarr/")
	if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "CLIENT_ID") {
		t.Fatalf("issuer without client id: %v", err)
	}
	t.Setenv("BADGARR_OIDC_CLIENT_ID", "x")
	c, err := LoadConfig()
	if err != nil || !c.HasOIDC() || c.OIDCName != "single sign-on" {
		t.Fatalf("config: %v %+v", err, c)
	}
	t.Setenv("BADGARR_OIDC_SCOPES", "email profile")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("scopes without openid accepted")
	}
}

// ---------- two-step sign-in

func TestTOTP(t *testing.T) {
	// RFC 6238, appendix B (SHA-1): 94287082 at 59 s; 6 digits are 287082.
	secret := []byte("12345678901234567890")
	if got := totpCode(secret, 59/30); got != "287082" {
		t.Fatalf("totp = %s", got)
	}
	if got := totpCode(secret, 1111111109/30); got != "081804" {
		t.Fatalf("totp = %s", got)
	}
	b := b32.EncodeToString(secret)
	now := time.Unix(1111111109, 0)
	if totpMatch(b, "081804", now, 0) == 0 || totpMatch(b, "081804", now, 1111111109/30) != 0 || totpMatch(b, "000000", now, 0) != 0 {
		t.Fatal("totpMatch")
	}
	// The neighbouring steps count (a clock a little off), the next but one not.
	if totpMatch(b, totpCode(secret, 1111111109/30+1), now, 0) == 0 || totpMatch(b, totpCode(secret, 1111111109/30+2), now, 0) != 0 {
		t.Fatal("window")
	}
	if c := newRecoveryCode(); len(c) != 9 || c[4] != '-' || normCode(strings.ToUpper(c)) != strings.ReplaceAll(c, "-", "") {
		t.Fatalf("recovery code %q", c)
	}
}

func TestTwoStepSignIn(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	if st := h.signIn(c, "owner@x.test"); st != 200 {
		t.Fatal(st)
	}
	st, setup := h.do(c, "POST", "/api/account/two-step/setup", "", true)
	secret := strings.ReplaceAll(fmt.Sprint(setup["secret"]), " ", "")
	if st != 200 || len(secret) != 32 || !strings.HasPrefix(fmt.Sprint(setup["uri"]), "otpauth://totp/BadgARR:owner@x.test?") || !strings.HasPrefix(fmt.Sprint(setup["qr"]), "<svg") {
		t.Fatalf("setup: %d %v", st, setup)
	}
	key, _ := b32.DecodeString(secret)
	step := time.Now().Unix() / totpPeriod
	if st, _ := h.do(c, "POST", "/api/account/two-step/enable", `{"code":"000000"}`, true); st != 422 {
		t.Fatalf("wrong first code: %d", st)
	}
	st, on := h.do(c, "POST", "/api/account/two-step/enable", `{"code":"`+totpCode(key, step)+`"}`, true)
	codes, _ := on["recoveryCodes"].([]any)
	if st != 200 || len(codes) != 10 {
		t.Fatalf("enable: %d %v", st, on)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/setup", "", true); st != 409 {
		t.Fatalf("setup while on: %d", st)
	}
	// Signing in now stops after the email code.
	b := newClient()
	h.do(b, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true)
	st, out := h.do(b, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"`+h.mail.code("owner@x.test")+`"}`, true)
	if st != 200 || out["twoStep"] != true || h.me(b) != nil {
		t.Fatalf("verify with two-step: %d %v %v", st, out, h.me(b))
	}
	if st, _ := h.do(b, "POST", "/auth/two-step", `{"code":"`+totpCode(key, step)+`"}`, true); st != 401 {
		t.Fatalf("code used to turn it on, again: %d", st)
	}
	if st, _ := h.do(b, "POST", "/auth/two-step", `{"code":"`+totpCode(key, step+1)+`"}`, true); st != 200 || h.me(b) == nil {
		t.Fatalf("app code: %d", st)
	}
	// A recovery code, once; written with capitals and without the dash.
	rc := strings.ToUpper(strings.ReplaceAll(fmt.Sprint(codes[3]), "-", ""))
	for i, want := range []int{200, 401} {
		d := newClient()
		h.do(d, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true)
		h.do(d, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"`+h.mail.code("owner@x.test")+`"}`, true)
		if st, out := h.do(d, "POST", "/auth/two-step", `{"code":"`+rc+`"}`, true); st != want || (i == 0 && !strings.Contains(fmt.Sprint(out["message"]), "9 left")) {
			t.Fatalf("recovery code, try %d: %d %v", i, st, out)
		}
	}
	// Five wrong codes end a half-finished sign-in.
	h.app.ipLimit = newRateLimiter(100, time.Minute)
	e := newClient()
	h.do(e, "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true)
	h.do(e, "POST", "/auth/email/verify", `{"email":"owner@x.test","code":"`+h.mail.code("owner@x.test")+`"}`, true)
	for i := 0; i < twoStepAttempts; i++ {
		h.do(e, "POST", "/auth/two-step", `{"code":"111111"}`, true)
	}
	if st, out := h.do(e, "POST", "/auth/two-step", `{"code":"`+fmt.Sprint(codes[0])+`"}`, true); st != 401 || !strings.Contains(fmt.Sprint(out["error"]), "start again") {
		t.Fatalf("after five wrong codes: %d %v", st, out)
	}
	// No pending sign-in: nothing to finish.
	if st, _ := h.do(newClient(), "POST", "/auth/two-step", `{"code":"123456"}`, true); st != 401 {
		t.Fatalf("no cookie: %d", st)
	}
	// Turning it off takes a code.
	if st, _ := h.do(c, "POST", "/api/account/two-step/disable", `{"code":"999999"}`, true); st != 422 {
		t.Fatalf("off with a wrong code: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/disable", `{"code":"`+fmt.Sprint(codes[1])+`"}`, true); st != 200 {
		t.Fatalf("off: %d", st)
	}
	if st := h.signIn(newClient(), "owner@x.test"); st != 200 {
		t.Fatalf("sign-in after off: %d", st)
	}
}

// ---------- passwords

func TestPasswordHash(t *testing.T) {
	h, err := hashPassword("correct horse battery")
	if err != nil || !strings.HasPrefix(h, "pbkdf2-sha256$600000$") || !checkPassword(h, "correct horse battery") || checkPassword(h, "correct horse batterY") {
		t.Fatalf("hash %q %v", h, err)
	}
	h2, _ := hashPassword("correct horse battery")
	if h == h2 {
		t.Fatal("no salt")
	}
	for _, bad := range []string{"", "x$y", "pbkdf2-sha256$10$AA$AA", "pbkdf2-sha256$600000$!!$AA"} {
		if checkPassword(bad, "x") {
			t.Fatalf("%q accepted", bad)
		}
	}
	u := &User{Email: "a@x.test", Username: "alice_1"}
	for pw, ok := range map[string]bool{"short": false, "          ": false, "ALICE_1": false, "a@x.test": false, "a long enough phrase": true} {
		if (passwordProblem(pw, u) == "") != ok {
			t.Fatalf("%q: %q", pw, passwordProblem(pw, u))
		}
	}
}

func TestPasswordSignIn(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	if st := h.signIn(c, "owner@x.test"); st != 200 {
		t.Fatal(st)
	}
	h.do(c, "PUT", "/api/account", `{"name":"","username":"owner"}`, true)
	other := newClient()
	h.signIn(other, "owner@x.test")
	// A fresh sign-in sets a password without one; other browsers sign out.
	if st, out := h.do(c, "PUT", "/api/account/password", `{"password":"short"}`, true); st != 422 {
		t.Fatalf("short: %d %v", st, out)
	}
	if st, out := h.do(c, "PUT", "/api/account/password", `{"password":"plum night orchid"}`, true); st != 200 || !strings.Contains(fmt.Sprint(out["message"]), "1 other") {
		t.Fatalf("set: %d %v", st, out)
	}
	if h.me(other) != nil {
		t.Fatal("other browser still signed in")
	}
	// Sign in with the username or the address.
	for _, login := range []string{"OWNER", "owner@x.test"} {
		b := newClient()
		if st, out := h.do(b, "POST", "/auth/password", `{"login":"`+login+`","password":"plum night orchid"}`, true); st != 200 || h.me(b) == nil {
			t.Fatalf("%s: %d %v", login, st, out)
		}
	}
	// Wrong password, unknown account, account without a password: the same answer.
	var msgs []string
	for _, body := range []string{`{"login":"owner","password":"plum night orchiD"}`, `{"login":"nobody@x.test","password":"plum night orchid"}`, `{"login":"ghost","password":"plum night orchid"}`} {
		st, out := h.do(newClient(), "POST", "/auth/password", body, true)
		if st != 401 {
			t.Fatalf("%s: %d", body, st)
		}
		msgs = append(msgs, fmt.Sprint(out["error"]))
	}
	if msgs[0] != msgs[1] || msgs[1] != msgs[2] {
		t.Fatalf("answers differ: %q", msgs)
	}
	// Changing it later needs the current one.
	h.app.store.db.Exec(`UPDATE sessions SET created_at = created_at - 3600`)
	if _, out := h.do(c, "GET", "/api/account/password", "", false); out["set"] != true || out["needsCurrent"] != true {
		t.Fatalf("state: %v", out)
	}
	if st, _ := h.do(c, "PUT", "/api/account/password", `{"current":"wrong one here","password":"another long phrase"}`, true); st != 422 {
		t.Fatalf("change with a wrong current: %d", st)
	}
	if st, _ := h.do(c, "PUT", "/api/account/password", `{"current":"plum night orchid","password":"another long phrase"}`, true); st != 200 {
		t.Fatalf("change: %d", st)
	}
	// Ten tries per account, then a wait (from any address).
	h.app.ipLimit = newRateLimiter(1000, time.Minute)
	last := 0
	for i := 0; i < 12; i++ {
		last, _ = h.do(newClient(), "POST", "/auth/password", `{"login":"owner","password":"guess number `+fmt.Sprint(i)+`"}`, true)
	}
	if last != 429 {
		t.Fatalf("after 12 guesses: %d", last)
	}
	h.app.passwordLimit = newRateLimiter(10, time.Minute)
	// Remove it.
	if st, _ := h.do(c, "POST", "/api/account/password/remove", `{"current":"another long phrase"}`, true); st != 200 {
		t.Fatalf("remove: %d", st)
	}
	if st, _ := h.do(newClient(), "POST", "/auth/password", `{"login":"owner","password":"another long phrase"}`, true); st != 401 {
		t.Fatalf("after removing: %d", st)
	}
}

// ---------- backups

func TestBackupsAndRestore(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	if st, _ := h.do(friend, "POST", "/api/backups", "", true); st != 403 {
		t.Fatalf("member makes a backup: %d", st)
	}
	h.do(owner, "POST", "/api/favorites", `{"pack":"https://example.com/a.json","on":true}`, true)
	st, made := h.do(owner, "POST", "/api/backups", "", true)
	name := fmt.Sprint(made["name"])
	if st != 200 || !backupName.MatchString(name) {
		t.Fatalf("make: %d %v", st, made)
	}
	// Changes after the backup: another favorite, and the friend's account goes.
	h.do(owner, "POST", "/api/favorites", `{"pack":"https://example.com/b.json","on":true}`, true)
	h.app.store.db.Exec(`DELETE FROM users WHERE email = 'friend@x.test'`)
	late := newClient()
	h.app.cfg.AllowedEmails["late@x.test"] = true
	h.signIn(late, "late@x.test") // gets id 2, the friend's old one: its session must not become the friend's
	st, out := h.do(owner, "POST", "/api/backups/"+name+"/restore", "", true)
	if st != 200 || out["signedIn"] != true || !strings.Contains(fmt.Sprint(out["safety"]), "-safety.db") {
		t.Fatalf("restore: %d %v", st, out)
	}
	_, favs := h.do(owner, "GET", "/api/favorites", "", false)
	if f, _ := favs["favorites"].([]any); len(f) != 1 {
		t.Fatalf("favorites after restore: %v", favs)
	}
	// The friend is back but signed out (their session ended with the
	// account); the late account is gone, and so is its session.
	if h.me(friend) != nil || h.me(late) != nil || h.me(owner) == nil {
		t.Fatalf("sessions after restore: friend %v late %v owner %v", h.me(friend), h.me(late), h.me(owner))
	}
	if _, err := h.app.store.UserByEmail(context.Background(), "friend@x.test"); err != nil {
		t.Fatal("friend not restored")
	}
	// An upload: the safety copy, which has both favorites.
	_, list := h.do(owner, "GET", "/api/backups", "", false)
	bs, _ := list["backups"].([]any)
	if len(bs) != 2 {
		t.Fatalf("backups: %v", list)
	}
	data, err := os.ReadFile(filepath.Join(h.app.store.backupDir(), fmt.Sprint(out["safety"])))
	if err != nil {
		t.Fatal(err)
	}
	if st, out := h.upload(owner, data); st != 200 {
		t.Fatalf("upload: %d %v", st, out)
	}
	_, favs = h.do(owner, "GET", "/api/favorites", "", false)
	if f, _ := favs["favorites"].([]any); len(f) != 2 {
		t.Fatalf("favorites after the upload: %v", favs)
	}
	// Refused: not a database, a damaged one, no admin; nothing changes.
	if st, out := h.upload(owner, []byte("hello")); st != 422 || !strings.Contains(fmt.Sprint(out["error"]), "not a BadgARR backup") {
		t.Fatalf("text: %d %v", st, out)
	}
	if st, _ := h.upload(owner, append(append([]byte{}, data[:len(data)/2]...), bytes.Repeat([]byte{0xff}, 4096)...)); st != 422 {
		t.Fatalf("damaged: %d", st)
	}
	_, favs = h.do(owner, "GET", "/api/favorites", "", false)
	if f, _ := favs["favorites"].([]any); len(f) != 2 {
		t.Fatalf("favorites after refusals: %v", favs)
	}
	// Names never reach outside the folder.
	for _, p := range []string{"/api/backups/..%2Fbadgarr.db", "/api/backups/badgarr.db", "/api/backups/badgarr-20260101-000000-auto.db"} {
		if st, _ := h.do(owner, "GET", p, "", false); st != 404 {
			t.Fatalf("GET %s: %d", p, st)
		}
	}
	// Download.
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/backups/"+name, nil)
	resp, err := owner.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.HasPrefix(body, sqliteHeader) || !strings.Contains(resp.Header.Get("Content-Disposition"), name) {
		t.Fatalf("download: %d %q", resp.StatusCode, resp.Header.Get("Content-Disposition"))
	}
	// Settings, and pruning nightly copies.
	if st, _ := h.do(owner, "PUT", "/api/backups/settings", `{"nightly":true,"keep":5}`, true); st != 422 {
		t.Fatalf("keep 5: %d", st)
	}
	for i := 0; i < 5; i++ {
		os.WriteFile(filepath.Join(h.app.store.backupDir(), fmt.Sprintf("badgarr-2026010%d-030000-auto.db", i+1)), data, 0o600)
	}
	if st, _ := h.do(owner, "PUT", "/api/backups/settings", `{"nightly":false,"keep":3}`, true); st != 200 {
		t.Fatalf("settings: %d", st)
	}
	_, list = h.do(owner, "GET", "/api/backups", "", false)
	auto := 0
	for _, b := range list["backups"].([]any) {
		if b.(map[string]any)["kind"] == "auto" {
			auto++
		}
	}
	if auto != 3 || list["nightly"] != false {
		t.Fatalf("after pruning: %d nightly, %v", auto, list["nightly"])
	}
	if st, _ := h.do(owner, "DELETE", "/api/backups/"+name, "", true); st != 200 {
		t.Fatalf("delete: %d", st)
	}
}

func (h *harness) upload(c *http.Client, data []byte) (int, map[string]any) {
	h.t.Helper()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/backups/restore", bytes.NewReader(data))
	req.Header.Set("X-Badgarr", "1")
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestNightlyDue(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local); return v }
	list := []Backup{{Kind: "manual", At: at("2026-12-20 10:00")}, {Kind: "auto", At: at("2026-12-19 03:05")}}
	for now, want := range map[string]bool{"2026-12-19 12:00": false, "2026-12-20 02:00": false, "2026-12-20 03:10": true, "2026-12-21 03:06": true} {
		if got := nightlyDue(list, at(now)); got != want {
			t.Fatalf("%s: %v", now, got)
		}
	}
	if !nightlyDue(nil, at("2026-12-20 12:00")) {
		t.Fatal("none yet")
	}
}

// A stolen, older session cannot add a password or an authenticator app.
func TestSignInChangesNeedFreshSession(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.app.store.db.Exec(`UPDATE sessions SET created_at = created_at - 3600`)
	if st, _ := h.do(c, "PUT", "/api/account/password", `{"password":"a long enough phrase"}`, true); st != 403 {
		t.Fatalf("first password from an old session: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/setup", "", true); st != 403 {
		t.Fatalf("two-step setup from an old session: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/enable", `{"code":"123456"}`, true); st != 403 {
		t.Fatalf("two-step enable from an old session: %d", st)
	}
	if _, out := h.do(c, "GET", "/api/account/two-step", "", false); out["needsFresh"] != true {
		t.Fatalf("state: %v", out)
	}
	// Signing in again makes it possible.
	if st := h.signIn(c, "owner@x.test"); st != 200 {
		t.Fatal(st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/setup", "", true); st != 200 {
		t.Fatalf("setup after signing in again: %d", st)
	}
}
