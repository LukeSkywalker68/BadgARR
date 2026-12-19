package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Single sign-on with any OpenID Connect provider (Authentik, Authelia,
// Pocket ID, Keycloak, Zitadel…), set up with BADGARR_OIDC_* (config.go).
// BadgARR reads the provider's discovery document, signs in with the
// authorization code flow (oauth.go) and takes the person from the
// userinfo endpoint.

const oidcDiscoveryFor = time.Hour

type oidcDiscovery struct {
	Issuer      string   `json:"issuer"`
	Auth        string   `json:"authorization_endpoint"`
	Token       string   `json:"token_endpoint"`
	UserInfo    string   `json:"userinfo_endpoint"`
	AuthMethods []string `json:"token_endpoint_auth_methods_supported"`
}

type oidcCache struct {
	mu  sync.Mutex
	doc *oidcDiscovery
	at  time.Time
}

var errOIDCUnreachable = errors.New("the single sign-on provider could not be reached; try again, or sign in with an email code")

// discover reads (and keeps for an hour) the provider's discovery document.
func (a *App) discover(ctx context.Context) (*oidcDiscovery, error) {
	c := &a.oidc
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.doc != nil && time.Since(c.at) < oidcDiscoveryFor {
		return c.doc, nil
	}
	issuer := strings.TrimRight(a.cfg.OIDCIssuer.String(), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, issuer+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	var doc oidcDiscovery
	if err := doJSON(req, &doc); err != nil {
		slog.Warn("single sign-on discovery", "issuer", issuer, "err", err)
		return nil, errOIDCUnreachable
	}
	for _, u := range []string{doc.Auth, doc.Token, doc.UserInfo} {
		if _, err := parseAddress("endpoint", u); err != nil {
			slog.Warn("single sign-on discovery: missing or bad endpoint", "issuer", issuer, "endpoint", u)
			return nil, errors.New("the single sign-on provider's settings are incomplete (no authorization, token or userinfo address)")
		}
	}
	if strings.TrimRight(doc.Issuer, "/") != issuer {
		slog.Warn("single sign-on: the provider names another issuer than BADGARR_OIDC_ISSUER; check the address", "configured", issuer, "provider", doc.Issuer)
	}
	c.doc, c.at = &doc, time.Now()
	return c.doc, nil
}

func (a *App) oidcProvider(ctx context.Context) (*oauthProvider, error) {
	doc, err := a.discover(ctx)
	if err != nil {
		return nil, err
	}
	// client_secret_basic is the default when the provider lists none.
	basic := len(doc.AuthMethods) == 0 || slices.Contains(doc.AuthMethods, "client_secret_basic")
	userinfo, trust := doc.UserInfo, a.cfg.OIDCTrustEmail
	return &oauthProvider{
		name: "oidc", ident: "oidc:" + strings.TrimRight(a.cfg.OIDCIssuer.String(), "/"),
		authURL: doc.Auth, tokenURL: doc.Token, basic: basic,
		clientID: a.cfg.OIDCClientID, secret: a.cfg.OIDCSecret, scope: a.cfg.OIDCScopes,
		profile: func(ctx context.Context, token string) (string, string, string, string, error) {
			return oidcProfile(ctx, userinfo, token, trust)
		},
	}, nil
}

// verifiedClaim reads email_verified, which some providers send as a
// string. ok false: the provider did not say.
func verifiedClaim(raw json.RawMessage) (verified, ok bool) {
	switch strings.Trim(strings.ToLower(string(raw)), `"`) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func oidcProfile(ctx context.Context, userinfo, token string, trustEmail bool) (string, string, string, string, error) {
	var u struct {
		Sub      string          `json:"sub"`
		Email    string          `json:"email"`
		Verified json.RawMessage `json:"email_verified"`
		Name     string          `json:"name"`
		Username string          `json:"preferred_username"`
		Picture  string          `json:"picture"`
	}
	if err := bearerGet(ctx, userinfo, token, &u); err != nil || u.Sub == "" {
		return "", "", "", "", errors.New("could not read your profile from the single sign-on provider")
	}
	// An address the provider says it has not verified could be anyone's,
	// so it does not sign in to the account with that address, unless the
	// admin trusts the provider's addresses (BADGARR_OIDC_TRUST_EMAIL=1).
	if v, said := verifiedClaim(u.Verified); said && !v && !trustEmail {
		return "", "", "", "", errors.New("your single sign-on provider says your email address is not verified. Verify it there; or, if you run that provider and trust its addresses, set BADGARR_OIDC_TRUST_EMAIL=1 on BadgARR")
	}
	name := u.Name
	if name == "" {
		name = u.Username
	}
	if !strings.HasPrefix(u.Picture, "https://") {
		u.Picture = ""
	}
	return u.Sub, u.Email, name, u.Picture, nil
}
