package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Signing in to Silo from the website (Connections › Add a Silo server ›
// Sign in to Silo), the way Silo's own apps and Moonfin do: an eight-digit
// code approved on Silo's /activate page, or the Silo account's username
// and password. With that session the website does what "Set up once" asks
// of the admin by hand: it adds the server here with its BadgARR key, makes
// a Silo API key for the plug-in, writes both into the BadgARR plug-in's
// settings in Silo, and signs out. BadgARR keeps nothing of Silo's: the
// session lives only for these calls, and the password only for the login.
//
// Silo's API: docs/auth-api.md, docs/api-keys-api.md and docs/admin-api.md
// in github.com/Silo-Server/silo-server.

// pluginID is the BadgARR plug-in's id in Silo.
const pluginID = "community.badgarr"

// siloSignInFor is how long a code sign-in waits for its approval at most;
// Silo's own codes live 15 minutes.
const siloSignInFor = 15 * time.Minute

// siloPending is a code sign-in waiting for its approval in Silo.
type siloPending struct {
	user       int64
	base       string
	deviceCode string
	server     serverBody
	expires    time.Time
	next       time.Time // Silo's poll_after
	busy       bool
}

type siloSignIns struct {
	mu      sync.Mutex
	pending map[string]*siloPending
}

func (s *siloSignIns) add(p *siloPending) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending == nil {
		s.pending = map[string]*siloPending{}
	}
	now := time.Now()
	mine := 0
	for id, q := range s.pending {
		if now.After(q.expires) {
			delete(s.pending, id)
		} else if q.user == p.user {
			mine++
		}
	}
	if mine >= 3 {
		return "", errors.New("three Silo sign-ins are already waiting: finish or cancel one first")
	}
	id := randomToken()
	s.pending[id] = p
	return id, nil
}

// take marks a waiting sign-in as being polled, so two polls never finish
// it twice; done gives it back (or forgets it).
func (s *siloSignIns) take(id string, user int64) (*siloPending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending[id]
	if p == nil || p.user != user {
		return nil, errors.New("this sign-in is over: get a new code")
	}
	if time.Now().After(p.expires) {
		delete(s.pending, id)
		return nil, errors.New("the code expired: get a new one")
	}
	if p.busy {
		return nil, nil
	}
	p.busy = true
	return p, nil
}

func (s *siloSignIns) done(id string, forget bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.pending[id]; p != nil {
		p.busy = false
		if forget {
			delete(s.pending, id)
		}
	}
}

// siloBase checks a Silo address: http or https, no user, query or
// fragment; the answer has no trailing slash.
func siloBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter your Silo's address, such as https://silo.example.com")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("that is not a Silo address: use one like https://silo.example.com")
	}
	// Plain http only inside the home network: a sign-in carries a password
	// or a session, which must not cross the internet unencrypted.
	if u.Scheme == "http" && !homeNetworkHost(u.Hostname()) {
		return "", errors.New("use your Silo's https address: plain http is only for an address on your own network")
	}
	return strings.TrimRight(u.Scheme+"://"+u.Host+u.EscapedPath(), "/"), nil
}

// homeNetworkHost says a host name is on the home network: a private or loopback
// address, a name without a dot (a Docker service such as silo) or a
// .local, .lan, .home.arpa or .internal name.
func homeNetworkHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return !publicIP(ip)
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !strings.Contains(host, ".") {
		return true
	}
	for _, s := range []string{".local", ".lan", ".home.arpa", ".internal"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

// siloAPI calls one Silo with a session (or none, for the sign-in calls).
type siloAPI struct {
	base    string
	client  *http.Client
	token   string
	profile string
}

// siloError is Silo's problem answer, in a sentence for the page.
type siloError struct {
	status int
	detail string
}

func (e *siloError) Error() string {
	if e.detail != "" {
		return "answer from Silo: " + e.detail
	}
	return fmt.Sprintf("unexpected answer from Silo (status %d)", e.status)
}

func siloStatus(err error) int {
	var se *siloError
	if errors.As(err, &se) {
		return se.status
	}
	return 0
}

func (c *siloAPI) call(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.profile != "" {
		req.Header.Set("X-Profile-Id", c.profile)
	}
	req.Header.Set("X-Silo-Device-Name", "BadgARR")
	req.Header.Set("X-Silo-Device-Platform", "Web")
	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach Silo at %s: %s", c.base, plainNetError(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("could not read Silo's answer: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var p struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
		}
		_ = json.Unmarshal(data, &p)
		detail := strings.TrimSpace(p.Detail)
		if detail == "" {
			detail = strings.TrimSpace(p.Title)
		}
		if len(detail) > 200 {
			detail = detail[:200] + "…"
		}
		return &siloError{status: resp.StatusCode, detail: detail}
	}
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("that address does not answer like Silo (%s)", c.base)
		}
	}
	return nil
}

// plainNetError says why an address could not be reached, without Go's
// wording around it.
func plainNetError(err error) string {
	switch {
	case errors.Is(err, errPrivate):
		return "it is on a private network, which only an administrator of this BadgARR may use"
	case errors.Is(err, context.DeadlineExceeded):
		return "it did not answer in time"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "its name was not found"
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return "the connection was refused or dropped"
	}
	return "the request failed"
}

// siloTokens is the session a sign-in gives.
type siloTokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         struct {
		Username               string `json:"username"`
		Role                   string `json:"role"`
		PasswordChangeRequired bool   `json:"password_change_required"`
	} `json:"user"`
}

// siloClient is how a user reaches their Silo: an admin's may be on the
// private network, a member's only where BadgARR's own fetches may go.
func (a *App) siloClient(ctx context.Context, userID int64) *http.Client {
	return a.alertClient(ctx, userID)
}

type siloSignInBody struct {
	Silo      string `json:"silo"`
	Name      string `json:"name"`
	ProfileID *int64 `json:"profileId"`
	Locked    bool   `json:"locked"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	ID        string `json:"id"`
}

// readSiloSignIn reads and checks the form shared by both ways to sign in.
func (a *App) readSiloSignIn(w http.ResponseWriter, r *http.Request, u *User) (*siloSignInBody, string, bool) {
	var b siloSignInBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return nil, "", false
	}
	base, err := siloBase(b.Silo)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return nil, "", false
	}
	sb := serverBody{Name: b.Name, ProfileID: b.ProfileID, Locked: b.Locked}
	if err := a.checkServerBody(r, u, &sb); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return nil, "", false
	}
	b.Name = sb.Name
	if n, err := a.store.CountServers(r.Context(), u.ID); err != nil || n >= maxServers {
		writeError(w, http.StatusConflict, errTooManyServer)
		return nil, "", false
	}
	if !a.ipLimit.Allow(a.rateKey(r)) || !a.passwordLimit.Allow(fmt.Sprintf("silo:%d", u.ID)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many Silo sign-ins: wait a few minutes"))
		return nil, "", false
	}
	return &b, base, true
}

// POST /api/silo/signin/code {silo, name, profileId, locked}: a code to
// approve in Silo, with the address to approve it at and its QR code.
func (a *App) siloSignInCode(w http.ResponseWriter, r *http.Request, u *User) {
	b, base, ok := a.readSiloSignIn(w, r, u)
	if !ok {
		return
	}
	c := &siloAPI{base: base, client: a.siloClient(r.Context(), u.ID)}
	var start struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	err := c.call(r.Context(), http.MethodPost, "/api/v2/auth/device/start", map[string]string{"device_name": "BadgARR", "device_platform": "Web"}, &start)
	if siloStatus(err) == http.StatusNotFound {
		err = errors.New("this Silo has no sign-in with a code: update Silo, or sign in with your password")
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, start.UserCode)
	if start.DeviceCode == "" || len(digits) != 8 {
		writeError(w, http.StatusBadGateway, errors.New("that address does not answer like Silo"))
		return
	}
	// The approval page: Silo's own link when it is a web address, else the
	// address BadgARR used.
	verify := start.VerificationURIComplete
	if v, err := url.Parse(verify); err != nil || (v.Scheme != "https" && v.Scheme != "http") || v.Host == "" {
		verify = base + "/activate?code=" + digits
	}
	life := time.Duration(start.ExpiresIn) * time.Second
	if life <= 0 || life > siloSignInFor {
		life = siloSignInFor
	}
	interval := min(max(start.Interval, 2), 15)
	p := &siloPending{user: u.ID, base: base, deviceCode: start.DeviceCode, server: serverBody{Name: b.Name, ProfileID: b.ProfileID, Locked: b.Locked},
		expires: time.Now().Add(life), next: time.Now().Add(time.Duration(interval) * time.Second)}
	id, err := a.siloSignIns.add(p)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	qr, err := qrSVG(verify)
	if err != nil {
		qr = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": id, "userCode": digits[:4] + " " + digits[4:], "verifyUrl": verify, "qr": qr,
		"expiresAt": p.expires.UTC(), "interval": interval,
	})
}

// POST /api/silo/signin/poll {id}: whether the code was approved; once it
// is, BadgARR sets the plug-in up and answers {status: "connected", server}.
func (a *App) siloSignInPoll(w http.ResponseWriter, r *http.Request, u *User) {
	var b siloSignInBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.siloSignIns.take(b.ID, u.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired", "message": sentenceOf(err)})
		return
	}
	if p == nil || time.Now().Before(p.next) {
		if p != nil {
			a.siloSignIns.done(b.ID, false)
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending"})
		return
	}
	forget := true
	defer func() { a.siloSignIns.done(b.ID, forget) }()
	c := &siloAPI{base: p.base, client: a.siloClient(r.Context(), u.ID)}
	var poll struct {
		Status    string      `json:"status"`
		PollAfter int         `json:"poll_after"`
		Opened    bool        `json:"opened"`
		Tokens    *siloTokens `json:"tokens"`
	}
	err = c.call(r.Context(), http.MethodPost, "/api/v2/auth/device/poll", map[string]string{"device_code": p.deviceCode}, &poll)
	switch {
	case siloStatus(err) == http.StatusNotFound:
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired", "message": "The code expired: get a new one."})
		return
	case err != nil:
		// Silo may be restarting: try again at the next poll.
		forget = false
		p.next = time.Now().Add(5 * time.Second)
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "message": sentenceOf(err)})
		return
	}
	switch poll.Status {
	case "pending":
		forget = false
		p.next = time.Now().Add(time.Duration(min(max(poll.PollAfter, 2), 15)) * time.Second)
		writeJSON(w, http.StatusOK, map[string]any{"status": "pending", "opened": poll.Opened})
	case "approved":
		if poll.Tokens == nil || poll.Tokens.AccessToken == "" {
			writeError(w, http.StatusBadGateway, errors.New("the code was approved, but Silo sent no sign-in: get a new code"))
			return
		}
		a.finishSiloSignIn(w, r, u, p.base, p.server, poll.Tokens)
	case "denied":
		writeJSON(w, http.StatusOK, map[string]any{"status": "denied", "message": "The code was denied in Silo."})
	case "consumed", "canceled":
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired", "message": "This code was already used or canceled: get a new one."})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"status": "expired", "message": "The code expired: get a new one."})
	}
}

// POST /api/silo/signin/cancel {id}: stops waiting for a code.
func (a *App) siloSignInCancel(w http.ResponseWriter, r *http.Request, u *User) {
	var b siloSignInBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p, err := a.siloSignIns.take(b.ID, u.ID)
	if err == nil && p != nil {
		c := &siloAPI{base: p.base, client: a.siloClient(r.Context(), u.ID)}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		_ = c.call(ctx, http.MethodPost, "/api/v2/auth/device/cancel", map[string]string{"device_code": p.deviceCode}, nil)
		cancel()
		a.siloSignIns.done(b.ID, true)
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// POST /api/silo/signin/password {silo, username, password, name,
// profileId, locked}: signs in with the Silo account's password and sets
// the plug-in up at once. The password goes to Silo only.
func (a *App) siloSignInPassword(w http.ResponseWriter, r *http.Request, u *User) {
	b, base, ok := a.readSiloSignIn(w, r, u)
	if !ok {
		return
	}
	if strings.TrimSpace(b.Username) == "" || b.Password == "" {
		writeError(w, http.StatusUnprocessableEntity, errors.New("enter your Silo username and password"))
		return
	}
	c := &siloAPI{base: base, client: a.siloClient(r.Context(), u.ID)}
	var t siloTokens
	err := c.call(r.Context(), http.MethodPost, "/api/v2/auth/login", map[string]string{"username": strings.TrimSpace(b.Username), "password": b.Password}, &t)
	b.Password = ""
	switch siloStatus(err) {
	case 0:
	case http.StatusUnauthorized, http.StatusForbidden:
		writeError(w, http.StatusUnprocessableEntity, errors.New("that Silo username and password were not accepted"))
		return
	case http.StatusTooManyRequests:
		writeError(w, http.StatusTooManyRequests, errors.New("too many tries: Silo has paused sign-ins for this account, wait a few minutes"))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err)
		return
	}
	if t.AccessToken == "" {
		writeError(w, http.StatusBadGateway, errors.New("that address does not answer like Silo"))
		return
	}
	a.finishSiloSignIn(w, r, u, base, serverBody{Name: b.Name, ProfileID: b.ProfileID, Locked: b.Locked}, &t)
}

// finishSiloSignIn sets the plug-in up with the session, then signs out.
func (a *App) finishSiloSignIn(w http.ResponseWriter, r *http.Request, u *User, base string, sb serverBody, t *siloTokens) {
	c := &siloAPI{base: base, client: a.siloClient(r.Context(), u.ID), token: t.AccessToken}
	defer func() {
		// Sign out even when the browser has gone: the session is not kept.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		_ = c.call(ctx, http.MethodPost, "/api/v2/auth/logout", nil, nil)
	}()
	ctx := r.Context()
	v, err := a.setUpPlugin(ctx, r, u, c, sb, t)
	if err != nil {
		slog.Info("silo sign-in: not set up", "user", u.ID, "err", err)
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	slog.Info("silo sign-in: plug-in set up", "user", u.ID, "server", v.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "connected", "server": v,
		"message": fmt.Sprintf("Connected %s. The BadgARR plug-in syncs within a minute.", v.Name),
	})
}

// setUpPlugin writes a new BadgARR key and a new Silo API key into the
// BadgARR plug-in's settings in Silo ("Set up once"). Nothing is left
// behind when a step fails.
func (a *App) setUpPlugin(ctx context.Context, r *http.Request, u *User, c *siloAPI, sb serverBody, t *siloTokens) (*Server, error) {
	if t.User.PasswordChangeRequired {
		return nil, errors.New("this Silo account must change its password first: sign in to Silo, change it, then try again")
	}
	if t.User.Role != "" && t.User.Role != "admin" {
		return nil, errors.New("this Silo account is not an administrator: sign in with an administrator's account")
	}
	// Admin calls act through the account's primary profile.
	var profiles struct {
		Items []struct {
			ID        string `json:"id"`
			IsPrimary bool   `json:"is_primary"`
			HasPin    bool   `json:"has_pin"`
		} `json:"items"`
	}
	if err := c.call(ctx, http.MethodGet, "/api/v2/profiles", nil, &profiles); err == nil {
		for _, p := range profiles.Items {
			if p.IsPrimary {
				if p.HasPin {
					return nil, errors.New("the Silo account's main profile has a PIN, which BadgARR cannot enter: remove the PIN, or use Add a server with a key")
				}
				c.profile = p.ID
			}
		}
	}
	inst, err := c.findPlugin(ctx)
	if err != nil {
		return nil, err
	}
	token := badgekit.SyncTokenPrefix + randomToken()
	v, err := a.store.CreateServer(ctx, u.ID, sb.Name, hashToken(token), sb.ProfileID, sb.Locked)
	if err != nil {
		return nil, err
	}
	undo := func() {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = a.store.DeleteServer(dctx, u.ID, v.ID)
	}
	var key struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	label := "BadgARR plug-in (" + v.Name + ")"
	if err := c.call(ctx, http.MethodPost, "/api/v2/api-keys", map[string]any{"label": label}, &key); err != nil || key.Key == "" {
		undo()
		if err == nil || siloStatus(err) == http.StatusForbidden {
			return nil, errors.New("this Silo account may not make an API key for the plug-in: use an administrator's account, or Add a server with a key")
		}
		return nil, err
	}
	write := map[string]any{"key": "setup", "value": map[string]any{"badgarr_key": a.syncLink(r, token), "silo_api_key": key.Key}}
	if err := c.call(ctx, http.MethodPut, "/api/v2/admin/plugins/installations/"+url.PathEscape(inst)+"/config", write, nil); err != nil {
		undo()
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		_ = c.call(dctx, http.MethodDelete, "/api/v2/api-keys/"+url.PathEscape(key.ID), nil, nil)
		cancel()
		return nil, fmt.Errorf("could not save the plug-in's settings in Silo: %w", err)
	}
	return v, nil
}

// findPlugin is the BadgARR plug-in's installation id in Silo.
func (c *siloAPI) findPlugin(ctx context.Context) (string, error) {
	cursor := ""
	for page := 0; page < 20; page++ {
		path := "/api/v2/admin/plugins/installations?limit=100"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		var list struct {
			Items []struct {
				ID       string `json:"id"`
				PluginID string `json:"plugin_id"`
				Enabled  bool   `json:"enabled"`
			} `json:"items"`
			Page struct {
				HasMore    bool   `json:"has_more"`
				NextCursor string `json:"next_cursor"`
			} `json:"page"`
		}
		err := c.call(ctx, http.MethodGet, path, nil, &list)
		if s := siloStatus(err); s == http.StatusForbidden || s == http.StatusUnauthorized {
			return "", errors.New("this Silo account cannot manage plug-ins: sign in with an administrator's account")
		}
		if err != nil {
			return "", err
		}
		for _, it := range list.Items {
			if it.PluginID == pluginID {
				if !it.Enabled {
					return "", errors.New("the BadgARR plug-in is turned off in Silo: turn it on under Admin › Plugins, then try again")
				}
				return it.ID, nil
			}
		}
		if !list.Page.HasMore || list.Page.NextCursor == "" {
			break
		}
		cursor = list.Page.NextCursor
	}
	return "", errors.New("the BadgARR plug-in is not installed in this Silo: in Silo, open Admin › Plugins › Repositories, add " + repositoryURL + ", install BadgARR, then try again")
}

// repositoryURL is the plug-in's Silo repository.
const repositoryURL = "https://raw.githubusercontent.com/LukeSkywalker68/BadgARR/main/repository.json"

// sentenceOf is an error as a sentence for the page.
func sentenceOf(err error) string {
	s := strings.TrimSpace(err.Error())
	if s == "" {
		return ""
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
