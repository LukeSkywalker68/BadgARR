package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config comes from environment variables (see .env.example).
type Config struct {
	Listen string // BADGARR_LISTEN, default ":7979"
	// BaseURL (BADGARR_BASE_URL, optional) is a fixed address people open,
	// such as https://badges.example.com. nil: links use the address each
	// request came in on (see App.base).
	BaseURL *url.URL
	DataDir string // BADGARR_DATA, default "/data" (database lives here)

	// Who may create an account. "closed" (default): only the first account
	// and the addresses in AllowedEmails. "open": anyone.
	Signups       string
	AllowedEmails map[string]bool

	GitHubID, GitHubSecret string
	GoogleID, GoogleSecret string

	// Single sign-on with an OpenID Connect provider (oidc.go):
	// BADGARR_OIDC_ISSUER (the provider's address, whose
	// /.well-known/openid-configuration BadgARR reads),
	// BADGARR_OIDC_CLIENT_ID and BADGARR_OIDC_CLIENT_SECRET (none for a
	// public client), BADGARR_OIDC_NAME (the button's name, "single
	// sign-on" by default), BADGARR_OIDC_SCOPES ("openid email profile").
	// OIDCTrustEmail (BADGARR_OIDC_TRUST_EMAIL=1) accepts addresses the
	// provider marks as not verified.
	OIDCIssuer               *url.URL
	OIDCClientID, OIDCSecret string
	OIDCName, OIDCScopes     string
	OIDCTrustEmail           bool

	SMTPHost, SMTPUser, SMTPPass, SMTPFrom string
	SMTPPort                               int
	// SMTPAllowPlaintext (SMTP_ALLOW_PLAINTEXT=1) sends codes through a
	// relay that offers no STARTTLS. Off: such a relay is refused unless it
	// is on this machine (localhost).
	SMTPAllowPlaintext bool

	// TrustProxy (BADGARR_TRUST_PROXY=1) takes the caller's address from
	// X-Forwarded-For or CF-Connecting-IP, but only on connections from
	// TrustedProxies. Empty TrustedProxies (BADGARR_TRUSTED_PROXIES unset)
	// means loopback and private addresses (a proxy or tunnel next to
	// Badgarr).
	TrustProxy     bool
	TrustedProxies []netip.Prefix

	// AllowPrivateFetch lets the server download packs from private network
	// addresses. Off by default so a public Badgarr cannot be used to reach
	// machines behind it.
	AllowPrivateFetch bool
	// TMDBKey (optional) finds posters for typed file names and the built-in
	// samples; posters from Silo need no key.
	TMDBKey string

	// SiloURL (BADGARR_SILO_URL, optional) is Silo's address as BadgARR
	// reaches it, such as http://host.docker.internal:8080. Set, BadgARR also
	// serves Silo's web player on SiloProxyListen with the rating icons added
	// (siloproxy.go). nil: no proxy.
	SiloURL         *url.URL
	SiloProxyListen string // BADGARR_SILO_PROXY_LISTEN, default ":7980"
	// SiloProxyURL (BADGARR_SILO_PROXY_URL, optional) is the proxy's address
	// as people open it, for the Rating Icons page. nil: this site's address
	// with the proxy's port.
	SiloProxyURL *url.URL

	// MDBListKey (MDBLIST_API_KEY, optional) turns on extra ratings:
	// IMDb, Rotten Tomatoes, Metacritic, Letterboxd, Trakt and Roger Ebert scores for the plug-in's
	// ratings provider (extraratings.go). TraktClientID (TRAKT_CLIENT_ID,
	// optional) takes Trakt's figure from Trakt itself.
	MDBListKey    string
	TraktClientID string
}

// parseAddress reads an http or https address with no query or fragment,
// for the setting name.
func parseAddress(name, raw string) (*url.URL, error) {
	raw = strings.TrimRight(raw, "/")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(raw, "?#") {
		return nil, fmt.Errorf("%s must be a full address like http://silo:8080, got %q", name, raw)
	}
	return u, nil
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func LoadConfig() (*Config, error) {
	c := &Config{
		Listen:             env("BADGARR_LISTEN", ":7979"),
		DataDir:            env("BADGARR_DATA", "/data"),
		Signups:            strings.ToLower(env("BADGARR_SIGNUPS", "closed")),
		AllowedEmails:      map[string]bool{},
		GitHubID:           env("GITHUB_CLIENT_ID", ""),
		GitHubSecret:       env("GITHUB_CLIENT_SECRET", ""),
		GoogleID:           env("GOOGLE_CLIENT_ID", ""),
		GoogleSecret:       env("GOOGLE_CLIENT_SECRET", ""),
		SMTPHost:           env("SMTP_HOST", ""),
		SMTPUser:           env("SMTP_USER", ""),
		SMTPPass:           env("SMTP_PASSWORD", ""),
		SMTPFrom:           env("SMTP_FROM", ""),
		SMTPAllowPlaintext: env("SMTP_ALLOW_PLAINTEXT", "") == "1",
		TrustProxy:         env("BADGARR_TRUST_PROXY", "") == "1",
		AllowPrivateFetch:  env("BADGARR_ALLOW_PRIVATE_FETCH", "") == "1",
		TMDBKey:            env("TMDB_API_KEY", ""),
		SiloProxyListen:    env("BADGARR_SILO_PROXY_LISTEN", ":7980"),
		MDBListKey:         env("MDBLIST_API_KEY", ""),
		TraktClientID:      env("TRAKT_CLIENT_ID", ""),
		OIDCClientID:       env("BADGARR_OIDC_CLIENT_ID", ""),
		OIDCSecret:         env("BADGARR_OIDC_CLIENT_SECRET", ""),
		OIDCName:           env("BADGARR_OIDC_NAME", "single sign-on"),
		OIDCScopes:         env("BADGARR_OIDC_SCOPES", "openid email profile"),
		OIDCTrustEmail:     env("BADGARR_OIDC_TRUST_EMAIL", "") == "1",
	}
	if raw := env("BADGARR_OIDC_ISSUER", ""); raw != "" {
		u, err := parseAddress("BADGARR_OIDC_ISSUER", raw)
		if err != nil {
			return nil, err
		}
		if c.OIDCClientID == "" {
			return nil, fmt.Errorf("BADGARR_OIDC_ISSUER is set but BADGARR_OIDC_CLIENT_ID is not: set the client id your provider gave BadgARR")
		}
		if !strings.Contains(" "+c.OIDCScopes+" ", " openid ") {
			return nil, fmt.Errorf("BADGARR_OIDC_SCOPES must include openid, got %q", c.OIDCScopes)
		}
		c.OIDCIssuer = u
	}
	for name, dst := range map[string]**url.URL{"BADGARR_SILO_URL": &c.SiloURL, "BADGARR_SILO_PROXY_URL": &c.SiloProxyURL} {
		if raw := env(name, ""); raw != "" {
			u, err := parseAddress(name, raw)
			if err != nil {
				return nil, err
			}
			*dst = u
		}
	}
	if base := strings.TrimRight(env("BADGARR_BASE_URL", ""), "/"); base != "" {
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("BADGARR_BASE_URL must be a full address like https://badges.example.com (or left out), got %q", base)
		}
		if strings.ContainsAny(base, "?#") {
			// Links are made by adding a path to the address; after a ? or #
			// that path would never reach Badgarr.
			return nil, fmt.Errorf("BADGARR_BASE_URL must not contain ? or #: use only the address, like https://badges.example.com, got %q", base)
		}
		c.BaseURL = u
	}
	for _, s := range strings.Split(env("BADGARR_TRUSTED_PROXIES", ""), ",") {
		if s = strings.TrimSpace(s); s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				return nil, fmt.Errorf("BADGARR_TRUSTED_PROXIES must be addresses or ranges like 172.17.0.0/16, separated by commas; %q is neither", s)
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		c.TrustedProxies = append(c.TrustedProxies, p.Masked())
	}
	if c.Signups != "open" && c.Signups != "closed" {
		return nil, fmt.Errorf("BADGARR_SIGNUPS must be open or closed, got %q", c.Signups)
	}
	for _, e := range strings.Split(env("BADGARR_ALLOWED_EMAILS", ""), ",") {
		if e = normEmail(e); e != "" {
			c.AllowedEmails[e] = true
		}
	}
	port, err := strconv.Atoi(env("SMTP_PORT", "587"))
	if err != nil {
		return nil, fmt.Errorf("SMTP_PORT must be a number")
	}
	c.SMTPPort = port
	if c.SMTPFrom == "" {
		c.SMTPFrom = c.SMTPUser
	}
	return c, nil
}

func (c *Config) HasGitHub() bool { return c.GitHubID != "" && c.GitHubSecret != "" }
func (c *Config) HasGoogle() bool { return c.GoogleID != "" && c.GoogleSecret != "" }
func (c *Config) HasOIDC() bool   { return c.OIDCIssuer != nil && c.OIDCClientID != "" }
func (c *Config) HasSMTP() bool   { return c.SMTPHost != "" && c.SMTPFrom != "" }

func normEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 254 || strings.Count(s, "@") != 1 || strings.HasPrefix(s, "@") || strings.HasSuffix(s, "@") || strings.ContainsAny(s, " \t\r\n<>,;\"") {
		return ""
	}
	return s
}
