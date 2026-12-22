package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Sign-in with GitHub, Google and single sign-on (OpenID Connect): the
// OAuth 2 authorization code flow, with a state cookie and PKCE.

type oauthProvider struct {
	name, authURL, tokenURL string
	clientID, secret        string
	scope                   string
	// ident names the provider in linked identities: its name, or for
	// single sign-on the issuer too, so another issuer's accounts never
	// match.
	ident string
	// basic sends the client's id and secret as HTTP Basic credentials
	// (client_secret_basic) instead of in the form.
	basic   bool
	profile func(ctx context.Context, token string) (subject, email, name, avatar string, err error)
}

const stateCookie = "badgarr_oauth"

var oauthHTTP = &http.Client{Timeout: 20 * time.Second}

// errNoProvider: that sign-in method is not set up here.
var errNoProvider = errors.New("that sign-in method is not set up on this server")

func (a *App) provider(ctx context.Context, name string) (*oauthProvider, error) {
	c := a.conf()
	switch name {
	case "github":
		if !c.HasGitHub() {
			return nil, errNoProvider
		}
		return githubOAuth(c), nil
	case "google":
		if !c.HasGoogle() {
			return nil, errNoProvider
		}
		return googleOAuth(c), nil
	case "oidc":
		if !c.HasOIDC() {
			return nil, errNoProvider
		}
		return a.oidcProvider(ctx, c)
	}
	return nil, errNoProvider
}

func githubOAuth(c *Config) *oauthProvider {
	return &oauthProvider{
		name: "github", ident: "github", authURL: "https://github.com/login/oauth/authorize", tokenURL: "https://github.com/login/oauth/access_token",
		clientID: c.GitHubID, secret: c.GitHubSecret, scope: "read:user user:email", profile: githubProfile,
	}
}

func googleOAuth(c *Config) *oauthProvider {
	return &oauthProvider{
		name: "google", ident: "google", authURL: "https://accounts.google.com/o/oauth2/v2/auth", tokenURL: "https://oauth2.googleapis.com/token",
		clientID: c.GoogleID, secret: c.GoogleSecret, scope: "openid email profile", profile: googleProfile,
	}
}

// callbackURL is where GitHub or Google send the browser back to. It must
// be the same on the way out and back, and registered with the provider.
func (a *App) callbackURL(r *http.Request, p string) string {
	return a.link(r, "/auth/"+p+"/callback")
}

// GET /auth/{provider}/start
func (a *App) oauthStart(w http.ResponseWriter, r *http.Request) {
	p, err := a.provider(r.Context(), r.PathValue("provider"))
	if err != nil {
		http.Redirect(w, r, "/#/signin?error="+url.QueryEscape(err.Error()), http.StatusFound)
		return
	}
	state, verifier := randomToken(), randomToken()
	http.SetCookie(w, &http.Cookie{ // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
		Name: stateCookie, Value: p.name + "." + state + "." + verifier, Path: "/auth/", HttpOnly: true,
		Secure: a.secure(r), SameSite: http.SameSiteLaxMode, MaxAge: 600,
	})
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {p.clientID},
		"redirect_uri":          {a.callbackURL(r, p.name)},
		"scope":                 {p.scope},
		"state":                 {state},
		"response_type":         {"code"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
	}
	if p.name == "google" {
		q.Set("prompt", "select_account")
	}
	http.Redirect(w, r, p.authURL+"?"+q.Encode(), http.StatusFound)
}

// GET /auth/{provider}/callback
func (a *App) oauthCallback(w http.ResponseWriter, r *http.Request) {
	fail := func(msg string) {
		http.Redirect(w, r, "/#/signin?error="+url.QueryEscape(msg), http.StatusFound)
	}
	p, err := a.provider(r.Context(), r.PathValue("provider"))
	if err != nil {
		fail(err.Error())
		return
	}
	c, err := r.Cookie(stateCookie)
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: "", Path: "/auth/", MaxAge: -1, HttpOnly: true, Secure: a.secure(r), SameSite: http.SameSiteLaxMode}) // NOSONAR: Secure follows the address in use (a.secure); BadgARR also runs on plain http at home
	if err != nil {
		fail("the sign-in took too long or cookies are blocked; try again")
		return
	}
	parts := strings.Split(c.Value, ".")
	state := r.URL.Query().Get("state")
	if len(parts) != 3 || parts[0] != p.name || state == "" || subtle.ConstantTimeCompare([]byte(parts[1]), []byte(state)) != 1 {
		fail("the sign-in could not be verified; try again")
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		fail("sign-in was cancelled")
		return
	}
	code := r.URL.Query().Get("code")
	if code == "" {
		fail("the sign-in returned no code")
		return
	}
	ctx := r.Context()
	token, err := exchangeCode(ctx, p, code, parts[2], a.callbackURL(r, p.name))
	if err != nil {
		slog.Warn("oauth exchange", "provider", p.name, "err", err)
		fail("the sign-in could not be completed; try again")
		return
	}
	subject, email, name, avatar, err := p.profile(ctx, token)
	if err != nil {
		slog.Warn("oauth profile", "provider", p.name, "err", err)
		fail(err.Error())
		return
	}
	u, err := a.signIn(ctx, p.ident, subject, email, name, avatar)
	if err != nil {
		fail(err.Error())
		return
	}
	twoStep, err := a.finishSignIn(w, r, u)
	if err != nil {
		fail("could not start the session")
		return
	}
	if twoStep {
		http.Redirect(w, r, "/#/signin?step=two-step", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/#/", http.StatusFound)
}

// tokenRequest asks a provider to exchange a sign-in's code.
func tokenRequest(ctx context.Context, p *oauthProvider, code, verifier, redirect string) (*http.Request, error) {
	form := url.Values{
		"client_id": {p.clientID}, "code": {code},
		"redirect_uri": {redirect}, "grant_type": {"authorization_code"}, "code_verifier": {verifier},
	}
	if p.secret != "" && !p.basic {
		form.Set("client_secret", p.secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	if p.secret != "" && p.basic {
		// RFC 6749 2.3.1: the id and secret are form-encoded first.
		req.SetBasicAuth(url.QueryEscape(p.clientID), url.QueryEscape(p.secret))
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return req, nil
}

func errClientRefused(host string) error {
	return fmt.Errorf("%s does not accept the client ID and secret; copy both again", host)
}

// checkClient tells a wrong client id or secret from right ones without
// anybody signing in: it asks the provider to exchange a made-up code. A
// provider that knows the client refuses the code; one that does not
// refuses the client.
func checkClient(ctx context.Context, p *oauthProvider, redirect string) error {
	req, err := tokenRequest(ctx, p, "badgarr-setup-check", randomToken(), redirect)
	if err != nil {
		return err
	}
	resp, err := oauthHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach %s: %s", req.URL.Host, plainNetError(err))
	}
	defer resp.Body.Close()
	var out struct {
		Error string `json:"error"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = json.Unmarshal(data, &out)
	switch out.Error {
	case "invalid_client", "unauthorized_client", "incorrect_client_credentials":
		return errClientRefused(req.URL.Host)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return errClientRefused(req.URL.Host)
	}
	if p.name == "github" && resp.StatusCode == http.StatusNotFound {
		return errors.New("GitHub knows no OAuth app with that client ID")
	}
	if resp.StatusCode >= 500 {
		return fmt.Errorf("%s answered %d; try again in a moment", req.URL.Host, resp.StatusCode)
	}
	return nil
}

func exchangeCode(ctx context.Context, p *oauthProvider, code, verifier, redirect string) (string, error) {
	req, err := tokenRequest(ctx, p, code, verifier, redirect)
	if err != nil {
		return "", err
	}
	var out struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	if err := doJSON(req, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("no access token (%s)", out.Error)
	}
	return out.AccessToken, nil
}

func doJSON(req *http.Request, v any) error {
	resp, err := oauthHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s answered %d", req.URL.Host, resp.StatusCode)
	}
	return json.Unmarshal(data, v)
}

func bearerGet(ctx context.Context, rawURL, token string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Badgarr")
	return doJSON(req, v)
}

func githubProfile(ctx context.Context, token string) (string, string, string, string, error) {
	var u struct {
		ID     int64  `json:"id"`
		Login  string `json:"login"`
		Name   string `json:"name"`
		Avatar string `json:"avatar_url"`
	}
	if err := bearerGet(ctx, "https://api.github.com/user", token, &u); err != nil || u.ID == 0 {
		return "", "", "", "", errors.New("could not read your GitHub profile")
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := bearerGet(ctx, "https://api.github.com/user/emails", token, &emails); err != nil {
		return "", "", "", "", errors.New("could not read your GitHub email address")
	}
	email := ""
	for _, e := range emails {
		if e.Verified && (e.Primary || email == "") {
			email = e.Email
		}
	}
	if email == "" {
		return "", "", "", "", errors.New("your GitHub account has no verified email address")
	}
	name := u.Name
	if name == "" {
		name = u.Login
	}
	return strconv.FormatInt(u.ID, 10), email, name, u.Avatar, nil
}

func googleProfile(ctx context.Context, token string) (string, string, string, string, error) {
	var u struct {
		Sub      string `json:"sub"`
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
		Name     string `json:"name"`
		Picture  string `json:"picture"`
	}
	if err := bearerGet(ctx, "https://openidconnect.googleapis.com/v1/userinfo", token, &u); err != nil || u.Sub == "" {
		return "", "", "", "", errors.New("could not read your Google profile")
	}
	if !u.Verified {
		return "", "", "", "", errors.New("your Google email address is not verified")
	}
	return u.Sub, u.Email, u.Name, u.Picture, nil
}
