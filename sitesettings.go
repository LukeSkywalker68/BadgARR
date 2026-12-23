package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

// Site settings: what an admin sets up on Settings › Connections instead of
// in Docker's environment: BadgARR's own address, Silo's, the mail server
// and the sign-in providers. Each is a group, kept as one JSON value in the
// database (app_settings), so also in the backups. A saved group is used
// instead of Docker's as a whole, so one group never mixes the two;
// removing it goes back to Docker's. Its password or client secret is never
// sent to a browser.

// siteFields are a group's fields; each group uses some of them.
type siteFields struct {
	URL       string `json:"url,omitempty"`       // address, silo
	PlayerURL string `json:"playerUrl,omitempty"` // silo: the web player's address as people open it

	Host      string `json:"host,omitempty"` // smtp
	Port      int    `json:"port,omitempty"`
	User      string `json:"user,omitempty"`
	From      string `json:"from,omitempty"`
	Plaintext bool   `json:"plaintext,omitempty"`

	ClientID   string `json:"clientId,omitempty"` // google, github, oidc
	Issuer     string `json:"issuer,omitempty"`
	Name       string `json:"name,omitempty"`
	Scopes     string `json:"scopes,omitempty"`
	TrustEmail bool   `json:"trustEmail,omitempty"`
	NoSecret   bool   `json:"noSecret,omitempty"` // oidc: a public client

	// Secret is the mail server's password or the provider's client secret.
	Secret string `json:"secret,omitempty"`
}

// texts are the fields a person types.
func (f *siteFields) texts() []*string {
	return []*string{&f.URL, &f.PlayerURL, &f.Host, &f.User, &f.From, &f.ClientID, &f.Issuer, &f.Name, &f.Scopes, &f.Secret}
}

const maxSiteField = 1000

// tidy trims the fields and refuses what no setting holds: control
// characters (a line break in a mail header) and very long text.
func (f *siteFields) tidy() error {
	for _, s := range f.texts() {
		*s = strings.TrimSpace(*s)
		if len(*s) > maxSiteField || strings.IndexFunc(*s, unicode.IsControl) >= 0 {
			return errors.New("one of the fields is too long or has a line break in it")
		}
	}
	return nil
}

type siteGroup struct {
	ID, Name string
	env      string // the Docker setting that does the same
	// on says whether a config has the group set up.
	on func(c *Config) bool
	// read is a config's fields, for the page's form; apply checks the
	// fields and puts them in a config, all of the group's.
	read  func(c *Config) siteFields
	apply func(c *Config, f siteFields) error
	// sameTarget says whether a kept secret still goes where it was meant
	// for. A changed address needs it typed again: whoever changes the
	// address could otherwise have the secret sent to themselves.
	sameTarget func(was, now siteFields) bool
}

func (g siteGroup) setting() string { return "site." + g.ID }

var siteGroups = []siteGroup{
	{ID: "address", Name: "BadgARR's address", env: "BADGARR_BASE_URL",
		on:   func(c *Config) bool { return c.BaseURL != nil },
		read: func(c *Config) siteFields { return siteFields{URL: urlText(c.BaseURL)} },
		apply: func(c *Config, f siteFields) error {
			u, err := siteAddress("BadgARR's address", f.URL)
			if err != nil {
				return err
			}
			c.BaseURL = u
			return nil
		}},
	{ID: "silo", Name: "Silo's address", env: "BADGARR_SILO_URL",
		on: func(c *Config) bool { return c.SiloURL != nil },
		read: func(c *Config) siteFields {
			return siteFields{URL: urlText(c.SiloURL), PlayerURL: urlText(c.SiloProxyURL)}
		},
		apply: func(c *Config, f siteFields) error {
			u, err := siteAddress("Silo's address", f.URL)
			if err == nil {
				err = carriesSecrets("Silo's address", u)
			}
			if err != nil {
				return err
			}
			var player *url.URL
			if f.PlayerURL != "" {
				if player, err = siteAddress("the web player's address", f.PlayerURL); err != nil {
					return err
				}
			}
			c.SiloURL, c.SiloProxyURL = u, player
			return nil
		}},
	{ID: "smtp", Name: "Email", env: "SMTP_HOST",
		on: (*Config).HasSMTP,
		read: func(c *Config) siteFields {
			f := siteFields{Host: c.SMTPHost, Port: c.SMTPPort, User: c.SMTPUser, From: c.SMTPFrom, Plaintext: c.SMTPAllowPlaintext, Secret: c.SMTPPass}
			if f.Port == 0 {
				f.Port = 587
			}
			return f
		},
		apply: applySMTP,
		sameTarget: func(was, now siteFields) bool {
			return strings.EqualFold(was.Host, now.Host) && was.Port == now.Port && was.User == now.User && (was.Plaintext || !now.Plaintext)
		}},
	{ID: "google", Name: "Google", env: "GOOGLE_CLIENT_ID",
		on:   (*Config).HasGoogle,
		read: func(c *Config) siteFields { return siteFields{ClientID: c.GoogleID, Secret: c.GoogleSecret} },
		apply: func(c *Config, f siteFields) error {
			if !strings.HasSuffix(f.ClientID, ".apps.googleusercontent.com") {
				return errors.New("that is not a Google client ID: it ends in .apps.googleusercontent.com")
			}
			if f.Secret == "" {
				return errors.New("enter the client secret Google gave with the client ID")
			}
			c.GoogleID, c.GoogleSecret = f.ClientID, f.Secret
			return nil
		},
		sameTarget: sameClient},
	{ID: "github", Name: "GitHub", env: "GITHUB_CLIENT_ID",
		on:   (*Config).HasGitHub,
		read: func(c *Config) siteFields { return siteFields{ClientID: c.GitHubID, Secret: c.GitHubSecret} },
		apply: func(c *Config, f siteFields) error {
			if f.ClientID == "" || strings.ContainsAny(f.ClientID, " @/") {
				return errors.New("enter the client ID of your GitHub OAuth app")
			}
			if f.Secret == "" {
				return errors.New("enter a client secret of your GitHub OAuth app")
			}
			c.GitHubID, c.GitHubSecret = f.ClientID, f.Secret
			return nil
		},
		sameTarget: sameClient},
	{ID: "oidc", Name: "Single sign-on", env: "BADGARR_OIDC_ISSUER",
		on: (*Config).HasOIDC,
		read: func(c *Config) siteFields {
			return siteFields{Issuer: urlText(c.OIDCIssuer), ClientID: c.OIDCClientID, Secret: c.OIDCSecret, Name: c.OIDCName,
				Scopes: c.OIDCScopes, TrustEmail: c.OIDCTrustEmail, NoSecret: c.HasOIDC() && c.OIDCSecret == ""}
		},
		apply: applyOIDC,
		sameTarget: func(was, now siteFields) bool {
			return strings.TrimRight(was.Issuer, "/") == strings.TrimRight(now.Issuer, "/") && was.ClientID == now.ClientID
		}},
}

func sameClient(was, now siteFields) bool { return was.ClientID == now.ClientID }

func siteGroupByID(id string) (siteGroup, bool) {
	i := slices.IndexFunc(siteGroups, func(g siteGroup) bool { return g.ID == id })
	if i < 0 {
		return siteGroup{}, false
	}
	return siteGroups[i], true
}

func urlText(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

// siteAddress reads an address typed on the page. Without http:// or
// https:// it is https, or http on the home network (silo:8080).
func siteAddress(name, raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("enter %s", name)
	}
	if !strings.Contains(raw, "://") {
		scheme := "https://"
		if u, err := url.Parse("http://" + raw); err == nil && homeNetworkHost(u.Hostname()) { // NOSONAR: only to read the host's name
			scheme = "http://" // NOSONAR: only on the home network, where servers rarely have a certificate
		}
		raw = scheme + raw
	}
	u, err := parseAddress(name, raw)
	if err != nil {
		return nil, err
	}
	if u.User != nil {
		return nil, fmt.Errorf("%s must not have a user name or password in it", name)
	}
	if !validHost(u.Host) {
		return nil, fmt.Errorf("%s must be a full address like https://badges.example.com, got %q", name, raw)
	}
	return u, noMetadataHost(name, u.Hostname())
}

// carriesSecrets refuses plain http for an address on the internet:
// passwords or client secrets go there.
func carriesSecrets(name string, u *url.URL) error {
	if u.Scheme == "http" && !homeNetworkHost(u.Hostname()) {
		return fmt.Errorf("use the https address for %s: plain http is only for an address on your own network", name)
	}
	return nil
}

// noMetadataHost refuses link-local addresses, where cloud servers answer
// with their own credentials: nothing BadgARR connects to lives there.
func noMetadataHost(name, host string) error {
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if (err == nil && linkLocal(ip)) || strings.EqualFold(strings.TrimSuffix(host, "."), "metadata.google.internal") {
		return fmt.Errorf("%s cannot be a link-local address", name)
	}
	return nil
}

func linkLocal(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
}

func applySMTP(c *Config, f siteFields) error {
	if f.Host == "" || !validHost(f.Host) || strings.Contains(f.Host, ":") {
		return errors.New("enter the mail server's name, such as smtp.gmail.com, without a port")
	}
	if err := noMetadataHost("the mail server", f.Host); err != nil {
		return err
	}
	if f.Port == 0 {
		f.Port = 587
	}
	if f.Port < 1 || f.Port > 65535 {
		return errors.New("the port must be a number from 1 to 65535 (usually 587 or 465)")
	}
	from := f.From
	if from == "" {
		from = f.User
	}
	if from = normEmail(from); from == "" {
		return errors.New("enter the address the emails come from, such as badgarr@example.com")
	}
	if f.User == "" {
		f.Secret = "" // no sign-in, so no password
	} else if f.Secret == "" {
		return errors.New("enter the mail server's password (for Gmail, an app password)")
	}
	c.SMTPHost, c.SMTPPort, c.SMTPUser, c.SMTPPass, c.SMTPFrom, c.SMTPAllowPlaintext = f.Host, f.Port, f.User, f.Secret, from, f.Plaintext
	return nil
}

func applyOIDC(c *Config, f siteFields) error {
	u, err := siteAddress("the provider's address (issuer)", f.Issuer)
	if err == nil {
		err = carriesSecrets("the provider", u)
	}
	if err != nil {
		return err
	}
	if f.ClientID == "" {
		return errors.New("enter the client ID your provider gave BadgARR")
	}
	if f.NoSecret {
		f.Secret = ""
	} else if f.Secret == "" {
		return errors.New("enter the client secret your provider gave BadgARR, or tick that it has none")
	}
	if f.Name == "" {
		f.Name = "single sign-on"
	}
	if len([]rune(f.Name)) > 40 {
		return errors.New("the button's name is longer than 40 characters")
	}
	if f.Scopes = strings.Join(strings.Fields(f.Scopes), " "); f.Scopes == "" {
		f.Scopes = "openid email profile"
	}
	if !strings.Contains(" "+f.Scopes+" ", " openid ") {
		return errors.New("the scopes must include openid")
	}
	c.OIDCIssuer, c.OIDCClientID, c.OIDCSecret = u, f.ClientID, f.Secret
	c.OIDCName, c.OIDCScopes, c.OIDCTrustEmail = f.Name, f.Scopes, f.TrustEmail
	return nil
}

// ---------- the settings in use

// siteConfig is the config in use while groups are saved on the website:
// Docker's with the saved groups in place of its own.
type siteConfig struct {
	cfg   *Config
	saved map[string]bool // group id
}

type siteSettings struct {
	inUse  atomic.Pointer[siteConfig] // nil: nothing is saved
	saving sync.Mutex
}

// conf is the config in use: Docker's, with what an admin saved on the
// website. a.cfg is Docker's alone.
func (a *App) conf() *Config {
	if s := a.site.inUse.Load(); s != nil {
		return s.cfg
	}
	return a.cfg
}

// siteSaved says whether a group's settings come from the website.
func (a *App) siteSaved(group string) bool {
	s := a.site.inUse.Load()
	return s != nil && s.saved[group]
}

// loadSite reads the saved groups: at start, after a change and after a
// restore. A group that does not read (an edited database) is left out, so
// it never keeps BadgARR from starting.
func (a *App) loadSite(ctx context.Context) {
	cfg, saved := *a.cfg, map[string]bool{}
	for _, g := range siteGroups {
		raw, err := a.store.AppSetting(ctx, g.setting())
		if err != nil {
			slog.Error("reading a setting saved on the website", "setting", g.ID, "err", err)
			continue
		}
		if raw == "" {
			continue
		}
		var f siteFields
		if err = json.Unmarshal([]byte(raw), &f); err == nil {
			err = g.apply(&cfg, f)
		}
		if err != nil {
			slog.Warn("a setting saved on the website is not used", "setting", g.ID, "err", err)
			continue
		}
		saved[g.ID] = true
	}
	if len(saved) == 0 {
		a.site.inUse.Store(nil)
		return
	}
	a.site.inUse.Store(&siteConfig{cfg: &cfg, saved: saved})
}

// siteChanged puts a change to the saved groups to use.
func (a *App) siteChanged(ctx context.Context) error {
	a.loadSite(ctx)
	a.oidc.forget()
	return a.followSiloProxy()
}

// mail is how sign-in codes go out: through the mail server in use, else
// to the log.
func (a *App) mail() Mailer {
	s := a.site.inUse.Load()
	if s == nil {
		return a.mailer
	}
	if m, ok := a.mailer.(smtpMailer); ok {
		m.cfg = s.cfg
		return m
	}
	if s.saved["smtp"] {
		return smtpMailer{cfg: s.cfg}
	}
	return a.mailer
}

// ---------- the website's API

// siteState is one group on Settings › Connections.
type siteState struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Env  string `json:"env"`
	// From is where the settings in use come from: badgarr (saved on the
	// website), docker or "" (not set up). Docker: Docker sets it too.
	From   string     `json:"from"`
	Docker bool       `json:"docker"`
	Fields siteFields `json:"fields"`
	// SecretSet: there is a password or client secret; never which.
	SecretSet bool `json:"secretSet"`
	// Callback is the address to register with a sign-in provider.
	Callback string `json:"callback,omitempty"`
}

func (a *App) siteState(r *http.Request, g siteGroup) siteState {
	c := a.conf()
	st := siteState{ID: g.ID, Name: g.Name, Env: g.env, Docker: g.on(a.cfg), Fields: g.read(c)}
	switch {
	case a.siteSaved(g.ID):
		st.From = "badgarr"
	case st.Docker:
		st.From = "docker"
	}
	st.SecretSet, st.Fields.Secret = st.Fields.Secret != "", ""
	switch g.ID {
	case "google", "github", "oidc":
		st.Callback = a.callbackURL(r, g.ID)
	}
	return st
}

// GET /api/site (admins): the groups, without their secrets.
func (a *App) listSite(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "see BadgARR's settings") {
		return
	}
	out := make([]siteState, 0, len(siteGroups))
	for _, g := range siteGroups {
		out = append(out, a.siteState(r, g))
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out, "player": a.proxyAddress(r)})
}

// siteTestTime bounds the check a save makes, inside the server's 90
// seconds to answer.
const siteTestTime = 60 * time.Second

func (a *App) siteGroupFor(w http.ResponseWriter, r *http.Request, u *User) (siteGroup, bool) {
	if !onlyAdmin(w, u, "change BadgARR's settings") {
		return siteGroup{}, false
	}
	g, ok := siteGroupByID(r.PathValue("group"))
	if !ok {
		writeError(w, http.StatusNotFound, errors.New("no such setting"))
	}
	return g, ok
}

// PUT /api/site/{group} (admins): checks the settings by using them, then
// saves them. Settings that do not work are not saved, so a typing mistake
// in the mail server never locks anyone out.
func (a *App) saveSite(w http.ResponseWriter, r *http.Request, u *User) {
	g, ok := a.siteGroupFor(w, r, u)
	if !ok {
		return
	}
	var f siteFields
	if err := readJSON(r, &f); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	bad := func(err error) { writeError(w, http.StatusUnprocessableEntity, errors.New(sentenceCase(err.Error()))) }
	if err := f.tidy(); err != nil {
		bad(err)
		return
	}
	a.site.saving.Lock()
	defer a.site.saving.Unlock()
	was := g.read(a.conf())
	if f.Secret == "" && !f.NoSecret && was.Secret != "" && g.sameTarget != nil {
		if !g.sameTarget(was, f) {
			bad(errors.New("type the password or client secret again: the saved one belongs to the settings you changed"))
			return
		}
		f.Secret = was.Secret
	}
	trial := *a.conf()
	if err := g.apply(&trial, f); err != nil {
		bad(err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), siteTestTime)
	defer cancel()
	note, warn, err := a.testSite(ctx, r, g, &trial, u)
	if err != nil {
		bad(fmt.Errorf("not saved: %w", err))
		return
	}
	clean := g.read(&trial) // as apply tidied it
	raw, err := json.Marshal(clean)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	ctx = context.WithoutCancel(r.Context())
	if err := a.store.SetAppSetting(ctx, g.setting(), string(raw)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("a setting was saved on the website", "setting", g.ID, "by", u.ID)
	msg := g.Name + " saved."
	if err := a.siteChanged(ctx); err != nil {
		slog.Error("silo proxy", "err", err)
		note, warn = "The Silo proxy could not start: "+err.Error()+".", true
	}
	if note != "" {
		msg += " " + note
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "warn": warn, "group": a.siteState(r, g)})
}

// DELETE /api/site/{group} (admins): forgets the saved settings, so
// Docker's are used again, if any.
func (a *App) removeSite(w http.ResponseWriter, r *http.Request, u *User) {
	g, ok := a.siteGroupFor(w, r, u)
	if !ok {
		return
	}
	a.site.saving.Lock()
	defer a.site.saving.Unlock()
	ctx := context.WithoutCancel(r.Context())
	if err := a.store.SetAppSetting(ctx, g.setting(), ""); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("a setting saved on the website was removed", "setting", g.ID, "by", u.ID)
	if err := a.siteChanged(ctx); err != nil {
		slog.Error("silo proxy", "err", err)
	}
	msg := g.Name + " removed."
	if g.on(a.cfg) {
		msg += " BadgARR uses Docker's settings again."
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "group": a.siteState(r, g)})
}

// POST /api/site/{group}/test (admins): checks the settings in use.
func (a *App) checkSite(w http.ResponseWriter, r *http.Request, u *User) {
	g, ok := a.siteGroupFor(w, r, u)
	if !ok {
		return
	}
	res := connectionTest{At: time.Now().UTC()}
	if !g.on(a.conf()) {
		res.Message = g.Name + " is not set up."
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), siteTestTime)
		defer cancel()
		note, warn, err := a.testSite(ctx, r, g, a.conf(), u)
		if res.OK, res.Warn, res.Message = err == nil, warn, note; err != nil {
			res.Message = sentenceCase(err.Error()) + "."
		} else if note == "" {
			res.Message = "It works."
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// sentenceCase starts a message with a capital letter.
func sentenceCase(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// testSite uses a group's settings once: a test email to the admin, a
// question to Silo or to the sign-in provider. note is what to tell the
// admin when they work, and warn that something in it needs a look.
func (a *App) testSite(ctx context.Context, r *http.Request, g siteGroup, c *Config, u *User) (note string, warn bool, err error) {
	switch g.ID {
	case "address":
		return "Links, sign-ins and the plug-in's page use " + c.BaseURL.String() + ".", false, nil
	case "silo":
		return a.testSiloAddress(ctx, c)
	case "smtp":
		m := smtpMailer{cfg: c}
		if err := m.send(ctx, u.Email, "BadgARR can send email", []string{
			"This is a test from BadgARR: sign-in codes will arrive like this email.", "", signature(c),
		}); err != nil {
			return "", false, fmt.Errorf("the test email could not be sent: %w", err)
		}
		return "A test email is on its way to " + u.Email + ".", false, nil
	case "oidc":
		doc, err := fetchDiscovery(ctx, c.OIDCIssuer)
		if err != nil {
			return "", false, err
		}
		p := oidcProviderFrom(c, doc)
		if err := checkClient(ctx, p, a.callbackURL(r, g.ID)); err != nil {
			return "", false, err
		}
		if named := strings.TrimRight(doc.Issuer, "/"); named != strings.TrimRight(c.OIDCIssuer.String(), "/") {
			warn = true
			note = " It calls itself " + named + ", which is not the address you entered; check that it is the right one."
		}
		return "The provider answered." + note, warn, nil
	case "google", "github":
		p := googleOAuth(c)
		if g.ID == "github" {
			p = githubOAuth(c)
		}
		if err := checkClient(ctx, p, a.callbackURL(r, g.ID)); err != nil {
			return "", false, err
		}
		return g.Name + " accepts the client ID and secret.", false, nil
	}
	return "", false, nil
}

// testSiloAddress asks Silo's public server document at the address. An
// address that does not answer, or is BadgARR's own Silo proxy, is an
// error; one that answers like no Silo is a note, as an older Silo may
// have no such document.
func (a *App) testSiloAddress(ctx context.Context, c *Config) (note string, warn bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	base := strings.TrimRight(c.SiloURL.String(), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v2/system/info", nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(proxyLoopHeader, "1")
	resp, err := (&http.Client{Transport: siloTransport(func() bool { return true })}).Do(req)
	if err != nil {
		return "", false, fmt.Errorf("could not reach Silo at %s: %s", base, plainNetError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusLoopDetected {
		return "", false, errors.New("that is BadgARR's own Silo proxy: use Silo's own address and port, such as http://silo:8080")
	}
	var doc struct {
		APIMajor int `json:"api_major"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(data, &doc) != nil || doc.APIMajor == 0 {
		return "Something answers at " + base + ", but not like Silo: check that the web player opens.", true, nil
	}
	return "Silo answered.", false, nil
}

// ---------- badgarr settings-reset

// settingsResetCommand is "badgarr settings-reset [group]", for an admin to
// run (docker exec) when a setting saved on the website keeps them out,
// such as a wrong address: BadgARR goes back to Docker's settings.
func settingsResetCommand(args []string) error {
	groups := siteGroups
	if len(args) == 1 {
		g, ok := siteGroupByID(args[0])
		if !ok {
			var ids []string
			for _, g := range siteGroups {
				ids = append(ids, g.ID)
			}
			return fmt.Errorf("no setting %q: use one of %s, or none for all", args[0], strings.Join(ids, ", "))
		}
		groups = []siteGroup{g}
	}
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
	was := map[string]bool{}
	for _, g := range groups {
		raw, err := store.AppSetting(ctx, g.setting())
		if err != nil {
			return err
		}
		if raw == "" {
			continue
		}
		if err := store.SetAppSetting(ctx, g.setting(), ""); err != nil {
			return err
		}
		was[g.Name] = true
	}
	if len(was) == 0 {
		fmt.Println("Nothing to reset: no such setting was saved on the website.")
		return nil
	}
	fmt.Printf("Removed: %s. Restart BadgARR (docker restart badgarr) to use Docker's settings again.\n", strings.Join(slices.Sorted(maps.Keys(was)), ", "))
	return nil
}
