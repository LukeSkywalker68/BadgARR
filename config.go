package main

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config comes from environment variables (see .env.example).
type Config struct {
	Listen  string   // BADGARR_LISTEN, default ":7979"
	BaseURL *url.URL // BADGARR_BASE_URL, the address people open, e.g. http://192.168.1.10:7979
	DataDir string   // BADGARR_DATA, default "/data" (database lives here)

	// Who may create an account. "closed" (default): only the first account
	// and the addresses in AllowedEmails. "open": anyone.
	Signups       string
	AllowedEmails map[string]bool

	GitHubID, GitHubSecret string
	GoogleID, GoogleSecret string

	SMTPHost, SMTPUser, SMTPPass, SMTPFrom string
	SMTPPort                               int

	// AllowPrivateFetch lets the server download packs from private network
	// addresses. Off by default so a public Badgarr cannot be used to reach
	// machines behind it.
	AllowPrivateFetch bool
	// TMDBKey (optional) finds posters for typed file names and the built-in
	// samples; posters from Silo need no key.
	TMDBKey string
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func LoadConfig() (*Config, error) {
	c := &Config{
		Listen:            env("BADGARR_LISTEN", ":7979"),
		DataDir:           env("BADGARR_DATA", "/data"),
		Signups:           strings.ToLower(env("BADGARR_SIGNUPS", "closed")),
		AllowedEmails:     map[string]bool{},
		GitHubID:          env("GITHUB_CLIENT_ID", ""),
		GitHubSecret:      env("GITHUB_CLIENT_SECRET", ""),
		GoogleID:          env("GOOGLE_CLIENT_ID", ""),
		GoogleSecret:      env("GOOGLE_CLIENT_SECRET", ""),
		SMTPHost:          env("SMTP_HOST", ""),
		SMTPUser:          env("SMTP_USER", ""),
		SMTPPass:          env("SMTP_PASSWORD", ""),
		SMTPFrom:          env("SMTP_FROM", ""),
		AllowPrivateFetch: env("BADGARR_ALLOW_PRIVATE_FETCH", "") == "1",
		TMDBKey:           env("TMDB_API_KEY", ""),
	}
	base := strings.TrimRight(env("BADGARR_BASE_URL", "http://localhost:7979"), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("BADGARR_BASE_URL must be a full address like http://192.168.1.10:7979, got %q", base)
	}
	c.BaseURL = u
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

func (c *Config) Secure() bool { return c.BaseURL.Scheme == "https" }

func (c *Config) URL(path string) string { return c.BaseURL.String() + path }

func (c *Config) HasGitHub() bool { return c.GitHubID != "" && c.GitHubSecret != "" }
func (c *Config) HasGoogle() bool { return c.GoogleID != "" && c.GoogleSecret != "" }
func (c *Config) HasSMTP() bool   { return c.SMTPHost != "" && c.SMTPFrom != "" }

func normEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) > 254 || strings.Count(s, "@") != 1 || strings.HasPrefix(s, "@") || strings.HasSuffix(s, "@") || strings.ContainsAny(s, " \t\r\n<>,;\"") {
		return ""
	}
	return s
}
