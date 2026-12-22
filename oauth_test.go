package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeOAuth plays GitHub and Google in the sign-in tests. Badgarr's sign-in
// client is pointed at it, so oauth.go runs unchanged, with the providers'
// real addresses, and no request leaves the test. Like the real providers,
// it gives out a code only for an approved start, takes each code once, and
// checks the client secret, the redirect address and the PKCE verifier.
type fakeOAuth struct {
	t  *testing.T
	mu sync.Mutex
	n  int

	codes  map[string]*fakeGrant // code → what the start asked for
	tokens map[string]string     // access token → provider

	githubUser   map[string]any
	githubEmails []map[string]any
	githubStatus int // answer to /user when not 0 (a revoked token, say)
	googleUser   map[string]any
	tokenDown    bool // the token endpoint answers 500
}

type fakeGrant struct {
	provider, redirect, challenge string
	used                          bool
}

var fakeClients = map[string][2]string{"github": {"gh-id", "gh-secret"}, "google": {"g-id.apps.googleusercontent.com", "g-secret"}}

func newFakeOAuth(t *testing.T) *fakeOAuth {
	f := &fakeOAuth{t: t, codes: map[string]*fakeGrant{}, tokens: map[string]string{}}
	old := oauthHTTP
	oauthHTTP = &http.Client{Transport: f, Timeout: 5 * time.Second}
	t.Cleanup(func() { oauthHTTP = old })
	return f
}

func (f *fakeOAuth) set(fn func(f *fakeOAuth)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeOAuth) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	f.serve(rec, r)
	resp := rec.Result()
	resp.Request = r
	return resp, nil
}

func (f *fakeOAuth) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Host + r.URL.Path {
	case "github.com/login/oauth/access_token":
		f.token(w, r, "github")
	case "oauth2.googleapis.com/token":
		f.token(w, r, "google")
	case "api.github.com/user":
		if f.bearer(w, r, "github") {
			if f.githubStatus != 0 {
				w.WriteHeader(f.githubStatus)
				return
			}
			json.NewEncoder(w).Encode(f.githubUser)
		}
	case "api.github.com/user/emails":
		if f.bearer(w, r, "github") {
			json.NewEncoder(w).Encode(f.githubEmails)
		}
	case "openidconnect.googleapis.com/v1/userinfo":
		if f.bearer(w, r, "google") {
			json.NewEncoder(w).Encode(f.googleUser)
		}
	default:
		f.t.Errorf("sign-in called an unexpected address: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusBadGateway)
	}
}

func (f *fakeOAuth) token(w http.ResponseWriter, r *http.Request, provider string) {
	if f.tokenDown {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	refuse := func(why string) {
		f.t.Logf("fake %s refused the code: %s", provider, why)
		if provider == "google" { // Google answers 400, GitHub 200 with an error
			w.WriteHeader(http.StatusBadRequest)
		}
		json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
	}
	if r.Method != http.MethodPost || r.ParseForm() != nil {
		refuse("not a form POST")
		return
	}
	q := r.PostForm
	g := f.codes[q.Get("code")]
	sum := sha256.Sum256([]byte(q.Get("code_verifier")))
	client := fakeClients[provider]
	switch {
	case q.Get("client_id") != client[0] || q.Get("client_secret") != client[1]:
		code := "incorrect_client_credentials" // GitHub: a 200
		if provider == "google" {
			code = "invalid_client"
			w.WriteHeader(http.StatusUnauthorized)
		}
		json.NewEncoder(w).Encode(map[string]string{"error": code})
	case g == nil || g.provider != provider:
		refuse("unknown code")
	case g.used:
		refuse("code used before")
	case q.Get("grant_type") != "authorization_code":
		refuse("grant_type " + q.Get("grant_type"))
	case q.Get("redirect_uri") != g.redirect:
		refuse("redirect_uri " + q.Get("redirect_uri") + " is not " + g.redirect)
	case base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge:
		refuse("the PKCE verifier does not match the challenge")
	default:
		g.used = true
		f.n++
		tok := fmt.Sprintf("tok-%s-%d", provider, f.n)
		f.tokens[tok] = provider
		json.NewEncoder(w).Encode(map[string]string{"access_token": tok, "token_type": "bearer"})
	}
}

func (f *fakeOAuth) bearer(w http.ResponseWriter, r *http.Request, provider string) bool {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || f.tokens[tok] != provider {
		w.WriteHeader(http.StatusUnauthorized)
		return false
	}
	return true
}

// approve is the person pressing Authorize at GitHub or Google: it reads
// Badgarr's redirect to the provider and answers with the address the
// browser is sent back to.
func (f *fakeOAuth) approve(provider, location string) string {
	f.t.Helper()
	u, q := f.authorize(provider, location)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	code := fmt.Sprintf("code-%d", f.n)
	f.codes[code] = &fakeGrant{provider: provider, redirect: q.Get("redirect_uri"), challenge: q.Get("code_challenge")}
	return u + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

// deny is the person pressing Cancel.
func (f *fakeOAuth) deny(provider, location string) string {
	f.t.Helper()
	u, q := f.authorize(provider, location)
	return u + "?" + url.Values{"error": {"access_denied"}, "state": {q.Get("state")}}.Encode()
}

func (f *fakeOAuth) authorize(provider, location string) (string, url.Values) {
	f.t.Helper()
	want := map[string]string{"github": "https://github.com/login/oauth/authorize", "google": "https://accounts.google.com/o/oauth2/v2/auth"}[provider]
	l, err := url.Parse(location)
	if err != nil || l.Scheme+"://"+l.Host+l.Path != want {
		f.t.Fatalf("start sent the browser to %q, want %s", location, want)
	}
	q := l.Query()
	if q.Get("client_id") != fakeClients[provider][0] || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
		len(q.Get("code_challenge")) != 43 || q.Get("state") == "" || q.Get("redirect_uri") == "" {
		f.t.Fatalf("authorize request: %v", q)
	}
	return q.Get("redirect_uri"), q
}

// browser keeps cookies and, like a test should, stops at every redirect.
func browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (h *harness) redirect(c *http.Client, rawURL string) (string, *http.Response) {
	h.t.Helper()
	resp, err := c.Get(rawURL)
	if err != nil {
		h.t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		h.t.Fatalf("GET %s: status %d, want a redirect", rawURL, resp.StatusCode)
	}
	return resp.Header.Get("Location"), resp
}

// oauthSignIn goes through the whole sign-in: start, approve, come back.
// It returns where Badgarr sends the browser at the end.
func (h *harness) oauthSignIn(f *fakeOAuth, c *http.Client, provider string) string {
	h.t.Helper()
	start, _ := h.redirect(c, h.srv.URL+"/auth/"+provider+"/start")
	end, _ := h.redirect(c, f.approve(provider, start))
	return end
}

// signInError is the message on the sign-in page, or "" when the browser
// went to the app (signed in).
func signInError(t *testing.T, location string) string {
	t.Helper()
	if location == "/#/" {
		return ""
	}
	msg, ok := strings.CutPrefix(location, "/#/signin?error=")
	if !ok {
		t.Fatalf("sent to %q, want /#/ or the sign-in page", location)
	}
	msg, _ = url.QueryUnescape(msg)
	return msg
}

func (h *harness) me(c *http.Client) map[string]any {
	h.t.Helper()
	_, out := h.do(c, "GET", "/api/me", "", false)
	u, _ := out["user"].(map[string]any)
	return u
}

func oauthHarness(t *testing.T) (*harness, *fakeOAuth) {
	f := newFakeOAuth(t)
	h := newHarness(t)
	// Links on the address the browser used (here the test server), as on
	// a server without BADGARR_BASE_URL.
	h.app.cfg.BaseURL = nil
	h.app.cfg.GitHubID, h.app.cfg.GitHubSecret = fakeClients["github"][0], fakeClients["github"][1]
	h.app.cfg.GoogleID, h.app.cfg.GoogleSecret = fakeClients["google"][0], fakeClients["google"][1]
	return h, f
}

func TestOAuthNotSetUp(t *testing.T) {
	newFakeOAuth(t)
	h := newHarness(t)
	c := browser()
	for _, path := range []string{"/auth/github/start", "/auth/google/start", "/auth/github/callback?code=x&state=y", "/auth/gitlab/start"} {
		loc, _ := h.redirect(c, h.srv.URL+path)
		if msg := signInError(t, loc); msg != "that sign-in method is not set up on this server" {
			t.Errorf("%s: %q", path, msg)
		}
	}
}

func TestOAuthGitHubSignIn(t *testing.T) {
	h, f := oauthHarness(t)
	f.set(func(f *fakeOAuth) {
		f.githubUser = map[string]any{"id": 42, "login": "octocat", "name": "", "avatar_url": "https://avatars.example/42"}
		// The primary verified address wins; unverified ones never count.
		f.githubEmails = []map[string]any{
			{"email": "other@x.test", "verified": true, "primary": false},
			{"email": "unverified@x.test", "verified": false, "primary": true},
			{"email": "Owner@X.test", "verified": true, "primary": true},
		}
	})
	c := browser()

	// The start sends the browser to GitHub with PKCE, a state and the
	// callback on the address the browser used.
	start, resp := h.redirect(c, h.srv.URL+"/auth/github/start")
	l, _ := url.Parse(start)
	if q := l.Query(); q.Get("redirect_uri") != h.srv.URL+"/auth/github/callback" || q.Get("scope") != "read:user user:email" || q.Has("prompt") {
		t.Fatalf("GitHub authorize request: %v", q)
	}
	var state *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == stateCookie {
			state = ck
		}
	}
	if state == nil || !state.HttpOnly || state.Path != "/auth/" || state.SameSite != http.SameSiteLaxMode || state.Secure || state.MaxAge != 600 {
		t.Fatalf("state cookie = %+v", state)
	}
	if strings.Contains(state.Value, l.Query().Get("code_challenge")) {
		t.Fatal("the state cookie holds the challenge, not the verifier")
	}

	// GitHub approves; Badgarr exchanges the code and signs the person in.
	callback := f.approve("github", start)
	end, resp := h.redirect(c, callback)
	if msg := signInError(t, end); msg != "" {
		t.Fatalf("GitHub sign-in failed: %s", msg)
	}
	var session *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == sessionCookie {
			session = ck
		}
	}
	if session == nil || !session.HttpOnly || session.Secure {
		t.Fatalf("session cookie = %+v", session)
	}
	u := h.me(c)
	if u == nil || u["email"] != "owner@x.test" || u["name"] != "octocat" || u["avatar"] != "https://avatars.example/42" || u["isAdmin"] != true {
		t.Fatalf("signed in as %v", u)
	}
	ownerID := u["id"]

	// The way back works once: the state cookie is gone and the code is used.
	if msg := signInError(t, func() string { l, _ := h.redirect(c, callback); return l }()); !strings.Contains(msg, "took too long or cookies are blocked") {
		t.Errorf("replayed callback: %q", msg)
	}

	// Next time GitHub's account is found by its id, even with other
	// addresses on it now.
	f.set(func(f *fakeOAuth) {
		f.githubEmails = []map[string]any{{"email": "new@x.test", "verified": true, "primary": true}}
		f.githubUser["name"] = "Mona"
	})
	c2 := browser()
	if msg := signInError(t, h.oauthSignIn(f, c2, "github")); msg != "" {
		t.Fatalf("second GitHub sign-in: %s", msg)
	}
	if u := h.me(c2); u["id"] != ownerID || u["email"] != "owner@x.test" || u["name"] != "octocat" {
		t.Errorf("second sign-in landed on %v, want the owner (name kept)", u)
	}
}

func TestOAuthGoogleSignInAndSignups(t *testing.T) {
	h, f := oauthHarness(t)
	owner := browser()
	if st := h.signIn(owner, "owner@x.test"); st != 200 {
		t.Fatalf("owner sign-in: %d", st)
	}
	ownerID := h.me(owner)["id"]
	google := func(sub, email string, verified bool) {
		f.set(func(f *fakeOAuth) {
			f.googleUser = map[string]any{"sub": sub, "email": email, "email_verified": verified, "name": "Name of " + sub, "picture": "https://pics.example/" + sub}
		})
	}

	// Google's start asks which account to use.
	start, _ := h.redirect(browser(), h.srv.URL+"/auth/google/start")
	if l, _ := url.Parse(start); l.Query().Get("prompt") != "select_account" || l.Query().Get("scope") != "openid email profile" ||
		l.Query().Get("redirect_uri") != h.srv.URL+"/auth/google/callback" {
		t.Fatalf("Google authorize request: %v", l.Query())
	}

	// Sign-ups are closed: a stranger is turned away, an allowed address
	// gets an account that is not an admin.
	google("g-stranger", "stranger@x.test", true)
	if msg := signInError(t, h.oauthSignIn(f, browser(), "google")); msg != errSignupsClosed.Error() {
		t.Errorf("stranger: %q", msg)
	}
	google("g-friend", "friend@x.test", true)
	friend := browser()
	if msg := signInError(t, h.oauthSignIn(f, friend, "google")); msg != "" {
		t.Fatalf("allowed address: %s", msg)
	}
	if u := h.me(friend); u["email"] != "friend@x.test" || u["isAdmin"] != false || u["name"] != "Name of g-friend" {
		t.Errorf("friend = %v", u)
	}

	// A Google account with the owner's verified address joins the owner's
	// account, which emails codes to that same address.
	google("g-owner", "OWNER@x.test", true)
	c := browser()
	if msg := signInError(t, h.oauthSignIn(f, c, "google")); msg != "" {
		t.Fatalf("owner by Google: %s", msg)
	}
	if u := h.me(c); u["id"] != ownerID || u["isAdmin"] != true {
		t.Errorf("owner by Google landed on %v", u)
	}

	// An unverified Google address is never used.
	google("g-owner2", "owner@x.test", false)
	if msg := signInError(t, h.oauthSignIn(f, browser(), "google")); msg != "your Google email address is not verified" {
		t.Errorf("unverified Google address: %q", msg)
	}
}

func TestOAuthRefusals(t *testing.T) {
	h, f := oauthHarness(t)
	f.set(func(f *fakeOAuth) {
		f.githubUser = map[string]any{"id": 7, "login": "seven"}
		f.githubEmails = []map[string]any{{"email": "seven@x.test", "verified": false, "primary": true}}
	})
	fail := func(name, location, want string) {
		t.Helper()
		if msg := signInError(t, location); !strings.Contains(msg, want) {
			t.Errorf("%s: message %q, want %q", name, msg, want)
		}
	}
	back := func(c *http.Client, u string) string { l, _ := h.redirect(c, u); return l }

	fail("no verified GitHub address", h.oauthSignIn(f, browser(), "github"), "your GitHub account has no verified email address")

	f.set(func(f *fakeOAuth) { f.githubStatus = http.StatusUnauthorized })
	fail("GitHub profile refused", h.oauthSignIn(f, browser(), "github"), "could not read your GitHub profile")
	f.set(func(f *fakeOAuth) { f.githubStatus = 0 })

	// The person presses Cancel at GitHub.
	c := browser()
	start, _ := h.redirect(c, h.srv.URL+"/auth/github/start")
	fail("cancelled", back(c, f.deny("github", start)), "sign-in was cancelled")

	// Back without a code.
	c = browser()
	start, _ = h.redirect(c, h.srv.URL+"/auth/github/start")
	u, q := f.authorize("github", start)
	fail("no code", back(c, u+"?state="+url.QueryEscape(q.Get("state"))), "the sign-in returned no code")

	// A state that is not this browser's: a sign-in someone else started.
	c = browser()
	start, _ = h.redirect(c, h.srv.URL+"/auth/github/start")
	cb, _ := url.Parse(f.approve("github", start))
	cq := cb.Query()
	cq.Set("state", "someone-elses-state")
	cb.RawQuery = cq.Encode()
	fail("wrong state", back(c, cb.String()), "could not be verified")

	// GitHub's state brought to Google's callback.
	c = browser()
	start, _ = h.redirect(c, h.srv.URL+"/auth/github/start")
	_, q = f.authorize("github", start)
	fail("other provider's state", back(c, h.srv.URL+"/auth/google/callback?code=x&state="+url.QueryEscape(q.Get("state"))), "could not be verified")

	// No state cookie at all (cookies blocked, or more than 10 minutes).
	fail("no cookie", back(browser(), h.srv.URL+"/auth/github/callback?code=x&state=y"), "took too long or cookies are blocked")

	// A stolen code: approved in one browser, brought back in another with
	// that browser's own state. PKCE stops it: the other browser's verifier
	// does not match the challenge the code was given for.
	victim, attacker := browser(), browser()
	vStart, _ := h.redirect(victim, h.srv.URL+"/auth/github/start")
	stolen, _ := url.Parse(f.approve("github", vStart))
	aStart, _ := h.redirect(attacker, h.srv.URL+"/auth/github/start")
	_, aq := f.authorize("github", aStart)
	sq := stolen.Query()
	sq.Set("state", aq.Get("state"))
	stolen.RawQuery = sq.Encode()
	fail("stolen code", back(attacker, stolen.String()), "could not be completed")
	if u := h.me(attacker); u != nil {
		t.Errorf("stolen code signed in as %v", u)
	}

	// Google's token endpoint is down.
	f.set(func(f *fakeOAuth) {
		f.tokenDown = true
		f.googleUser = map[string]any{"sub": "g-1", "email": "friend@x.test", "email_verified": true}
	})
	fail("token endpoint down", h.oauthSignIn(f, browser(), "google"), "could not be completed")
}

// With BADGARR_BASE_URL set, the callback is always that address, which is
// the one registered with GitHub and Google, and the cookies are Secure.
func TestOAuthFixedAddress(t *testing.T) {
	h, _ := oauthHarness(t)
	h.app.cfg.BaseURL, _ = url.Parse("https://badges.example.com")
	start, resp := h.redirect(browser(), h.srv.URL+"/auth/github/start")
	if l, _ := url.Parse(start); l.Query().Get("redirect_uri") != "https://badges.example.com/auth/github/callback" {
		t.Fatalf("redirect_uri = %q", l.Query().Get("redirect_uri"))
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == stateCookie && !ck.Secure {
			t.Errorf("state cookie not Secure on an https address: %+v", ck)
		}
	}
}
