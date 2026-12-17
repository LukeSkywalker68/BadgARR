package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
)

// Silo sign-in (docs/connect.md §1). The plug-in signs in the way Silo's TV
// apps do: it asks for a device code, an administrator approves it on Silo's
// /activate page, and the plug-in keeps the token pair in its private
// instance state.

const (
	deviceName     = "BadgARR plug-in"
	devicePlatform = "silo-plugin"
	// refreshMargin renews the access token this long before it expires.
	refreshMargin = 2 * time.Minute
	// failedShown keeps a failed sign-in in Status this long.
	failedShown = 10 * time.Minute
	defaultPoll = 2 * time.Second
)

// Connect states, as Status reports them.
const (
	statePending = "pending"
	stateOpened  = "opened"
	stateDenied  = "denied"
	stateExpired = "expired"
	stateFailed  = "failed"
)

// SiloSession is the plug-in's own Silo sign-in.
type SiloSession struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	Expires      time.Time `json:"expires,omitzero"` // zero: unknown
	Account      string    `json:"account,omitempty"`
	ProfileID    string    `json:"profileId,omitempty"`
	Since        time.Time `json:"since,omitzero"`   // signed in
	Renewed      time.Time `json:"renewed,omitzero"` // token pair issued
	// Server is the Silo address the session was issued by. Its tokens go
	// to that Silo only: after the address changes, the plug-in must sign
	// in again. Empty in sessions older versions saved; such a session
	// adopts the first address the plug-in is sure of (usableAt).
	Server string `json:"server,omitempty"`
}

// errOtherSilo refuses to send a session to a Silo that did not issue it.
var errOtherSilo = errors.New("the plug-in signed in to Silo at another address; press Connect to Silo to sign in again")

// due says whether the access token should be renewed now: shortly before
// it expires (a quarter of its lifetime, at most refreshMargin).
func (s *SiloSession) due() bool {
	if s.Expires.IsZero() || s.RefreshToken == "" {
		return false
	}
	margin := refreshMargin
	if !s.Renewed.IsZero() {
		margin = min(margin, s.Expires.Sub(s.Renewed)/4)
	}
	return !time.Now().Before(s.Expires.Add(-margin))
}

// ConnectState is a Silo sign-in that is waiting or just failed.
type ConnectState struct {
	UserCode     string    `json:"userCode"`
	Code         string    `json:"code"`
	ActivatePath string    `json:"activatePath"`
	ExpiresAt    time.Time `json:"expiresAt"`
	State        string    `json:"state"`
	Message      string    `json:"message"`
}

type connectRun struct {
	state      ConnectState
	deviceCode string
	client     *SiloClient
	cancel     context.CancelFunc
	finished   time.Time
}

// errPrimaryPIN is the plain refusal when the account's main profile is
// locked with a PIN: a sign-in cannot act as it without the PIN.
var errPrimaryPIN = errors.New("Silo's main profile has a PIN, so the plug-in cannot act as it; set a Silo API key in the plug-in's settings, or remove the PIN from the main profile in Silo")

// sessionEnded is the message once Silo refused to renew the sign-in.
const sessionEnded = "Silo ended the plug-in's sign-in (it was signed out or expired). Press Connect to Silo to sign in again."

// siloAuth keeps the sign-in and runs the device sign-in. It is the
// Credentials of a client while a session is stored.
type siloAuth struct {
	store       stateStore
	logger      hclog.Logger
	pollMin     time.Duration // shortest wait between polls (tests shorten it)
	onConnected func()

	mu      sync.Mutex
	sess    *SiloSession
	loaded  bool
	ended   string // why the last session ended, until a new sign-in
	connect *connectRun

	refreshMu sync.Mutex // refresh tokens rotate: one refresh at a time
}

func newSiloAuth(store stateStore, logger hclog.Logger) *siloAuth {
	return &siloAuth{store: store, logger: logger, pollMin: defaultPoll}
}

func (a *siloAuth) loadLocked(ctx context.Context) {
	if a.loaded {
		return
	}
	var s SiloSession
	found, err := readJSON(ctx, a.store, siloSessionKey, &s)
	if err != nil {
		return // storage not ready yet; try again later
	}
	a.loaded = true
	if found && s.AccessToken != "" {
		a.sess = &s
	}
}

// session returns a copy of the stored session, or nil.
func (a *siloAuth) session(ctx context.Context) *SiloSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loadLocked(ctx)
	if a.sess == nil {
		return nil
	}
	s := *a.sess
	return &s
}

// Connected says whether a session is stored.
func (a *siloAuth) Connected(ctx context.Context) bool {
	return a != nil && a.session(ctx) != nil
}

// usableAt says whether the stored session may be sent to the Silo at
// base: the Silo that issued it. A session saved without its address (by
// an older version) takes base as its address when adopt is set, so an
// upgrade keeps the sign-in; without adopt it is used as before.
func (a *siloAuth) usableAt(ctx context.Context, base string, adopt bool) bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loadLocked(ctx)
	if a.sess == nil {
		return false
	}
	if a.sess.Server != "" {
		return sameSilo(a.sess.Server, base)
	}
	if adopt {
		s := *a.sess
		s.Server = base
		a.sess = &s
		if err := writeJSON(ctx, a.store, siloSessionKey, a.sess); err != nil {
			a.logger.Warn("silo sign-in address not saved", "error", err)
		}
	}
	return true
}

// signedInAt is the address of a stored session that belongs to another
// Silo than base, or "".
func (a *siloAuth) signedInAt(ctx context.Context, base string) string {
	if s := a.session(ctx); s != nil && s.Server != "" && !sameSilo(s.Server, base) {
		return s.Server
	}
	return ""
}

// sendableTo says whether s may go to c's Silo (see usableAt).
func (s *SiloSession) sendableTo(c *SiloClient) bool {
	return s.Server == "" || sameSilo(s.Server, c.BaseURL)
}

// sameSilo says whether two Silo addresses name the same server: the same
// scheme, host, port and path. Two loopback hosts (127.0.0.1, localhost,
// ::1) count as the same host, since both are this machine.
func sameSilo(a, b string) bool {
	ua, errA := url.Parse(strings.TrimSpace(a))
	ub, errB := url.Parse(strings.TrimSpace(b))
	if errA != nil || errB != nil || ua.Host == "" || ub.Host == "" {
		return false
	}
	if !strings.EqualFold(ua.Scheme, ub.Scheme) || strings.TrimRight(ua.Path, "/") != strings.TrimRight(ub.Path, "/") {
		return false
	}
	if portOf(ua) != portOf(ub) {
		return false
	}
	ha, hb := strings.ToLower(ua.Hostname()), strings.ToLower(ub.Hostname())
	return ha == hb || (isLoopbackHost(ha) && isLoopbackHost(hb))
}

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// isLoopbackHost says whether host (lower case, no brackets) is this
// machine.
func isLoopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// Ended is why the last session ended, or "".
func (a *siloAuth) Ended() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ended
}

// update changes the stored session and saves it. The write happens under
// the lock so a slower write never stores an older token pair.
func (a *siloAuth) update(ctx context.Context, fn func(s *SiloSession) *SiloSession) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.loadLocked(ctx)
	var cur *SiloSession
	if a.sess != nil {
		c := *a.sess
		cur = &c
	}
	a.sess = fn(cur)
	a.loaded = true
	var err error
	if a.sess == nil {
		err = forget(ctx, a.store, siloSessionKey)
	} else {
		a.ended = ""
		err = writeJSON(ctx, a.store, siloSessionKey, a.sess)
	}
	if err != nil {
		a.logger.Warn("silo sign-in not saved", "error", err)
	}
}

// end forgets the session and says why (shown until a new sign-in).
func (a *siloAuth) end(ctx context.Context, why string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sess, a.loaded, a.ended = nil, true, why
	if err := forget(ctx, a.store, siloSessionKey); err != nil {
		a.logger.Warn("ended silo sign-in not forgotten", "error", err)
	}
}

// Method implements Credentials.
func (a *siloAuth) Method() string { return "session" }

// Token implements Credentials: the access token, renewed shortly before it
// expires, and the profile the session acts as.
func (a *siloAuth) Token(ctx context.Context, c *SiloClient) (string, string, error) {
	s := a.session(ctx)
	if s == nil {
		if why := a.Ended(); why != "" {
			return "", "", errors.New(why)
		}
		return "", "", errNotConnected
	}
	if !s.sendableTo(c) {
		return "", "", errOtherSilo
	}
	if s.due() {
		if err := a.refresh(ctx, c, s.AccessToken); err != nil {
			// A token that has not expired yet still works.
			if errors.Is(err, errSessionEnded) || !time.Now().Before(s.Expires) {
				return "", "", err
			}
		}
		if s = a.session(ctx); s == nil {
			return "", "", errors.New(sessionEnded)
		}
	}
	return s.AccessToken, s.ProfileID, nil
}

// Unauthorized implements Credentials: one refresh after a 401.
func (a *siloAuth) Unauthorized(ctx context.Context, c *SiloClient, token string) (bool, error) {
	if err := a.refresh(ctx, c, token); err != nil {
		return false, err
	}
	return true, nil
}

// Forbidden implements Credentials. Admin routes act as the account's
// primary profile; a request refused without it is tried again naming it.
func (a *siloAuth) Forbidden(ctx context.Context, c *SiloClient, sent string) (string, error) {
	profiles, err := c.Profiles(ctx)
	if err != nil {
		a.logger.Warn("cannot list Silo profiles", "error", err)
		return "", nil
	}
	for _, p := range profiles {
		if !p.IsPrimary {
			continue
		}
		id := string(p.ID)
		if id == "" || id == sent {
			return "", nil
		}
		if p.HasPIN {
			return "", errPrimaryPIN
		}
		a.update(ctx, func(s *SiloSession) *SiloSession {
			if s != nil {
				s.ProfileID = id
			}
			return s
		})
		return id, nil
	}
	return "", nil
}

var errSessionEnded = errors.New(sessionEnded)

// refresh renews the token pair, unless another refresh already replaced
// used. Refresh tokens rotate, so a refresh is never cut short: when ctx
// ends first, it finishes (and saves the new pair) in the background.
func (a *siloAuth) refresh(ctx context.Context, c *SiloClient, used string) error {
	done := make(chan error, 1)
	go func() { done <- a.refreshNow(context.WithoutCancel(ctx), c, used) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return errors.New("Silo did not renew the plug-in's sign-in in time; it tries again shortly")
	}
}

// refreshNow does the refresh; one at a time.
func (a *siloAuth) refreshNow(ctx context.Context, c *SiloClient, used string) error {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	s := a.session(ctx)
	if s == nil {
		return errSessionEnded
	}
	if s.AccessToken != used {
		return nil // renewed meanwhile
	}
	if !s.sendableTo(c) {
		return errOtherSilo // never hand the refresh token to another Silo
	}
	if s.RefreshToken == "" {
		a.end(ctx, sessionEnded)
		return errSessionEnded
	}
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, data, err := c.public(rctx, "/api/v2/auth/refresh", map[string]string{"refresh_token": s.RefreshToken})
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated:
	case http.StatusUnauthorized:
		a.logger.Info("silo ended the plug-in's session")
		a.end(ctx, sessionEnded)
		return errSessionEnded
	case http.StatusServiceUnavailable, http.StatusTooManyRequests:
		return errors.New("Silo could not renew the plug-in's sign-in just now; it tries again shortly")
	default:
		return &apiError{resp.StatusCode, string(data)}
	}
	var t struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(data, &t); err != nil || t.AccessToken == "" {
		return errors.New("Silo renewed the plug-in's sign-in without a token")
	}
	a.update(ctx, func(cur *SiloSession) *SiloSession {
		if cur == nil {
			cur = s
		}
		cur.AccessToken = t.AccessToken
		if t.RefreshToken != "" {
			cur.RefreshToken = t.RefreshToken
		}
		cur.Expires, cur.Renewed = expiry(t.ExpiresIn), time.Now()
		return cur
	})
	return nil
}

func expiry(seconds int) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(seconds) * time.Second)
}

// ConnectState returns the sign-in that is waiting or just failed, or nil.
func (a *siloAuth) ConnectState() *ConnectState {
	a.mu.Lock()
	defer a.mu.Unlock()
	run := a.connect
	if run == nil {
		return nil
	}
	if !run.finished.IsZero() && time.Since(run.finished) > failedShown {
		return nil
	}
	st := run.state
	return &st
}

func (run *connectRun) waiting() bool {
	return run.finished.IsZero() && time.Now().Before(run.state.ExpiresAt)
}

// deviceStart is Silo's answer to POST /api/v2/auth/device/start.
type deviceStart struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresAt               string `json:"expires_at"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

// devicePoll is Silo's answer to POST /api/v2/auth/device/poll.
type devicePoll struct {
	Status    string `json:"status"`
	PollAfter int    `json:"poll_after"`
	Opened    bool   `json:"opened"`
	ExpiresAt string `json:"expires_at"`
	Tokens    *struct {
		AccessToken  string         `json:"access_token"`
		RefreshToken string         `json:"refresh_token"`
		ExpiresIn    int            `json:"expires_in"`
		User         map[string]any `json:"user"`
	} `json:"tokens"`
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

func digitsOf(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// accountName is the account's name for the page: username, name or
// display name, whichever Silo sends first.
func accountName(user map[string]any) string {
	for _, k := range []string{"username", "name", "display_name"} {
		if s, ok := user[k].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// Connect starts a device sign-in on c's Silo and polls it in the
// background. A sign-in that is still waiting is returned as it is.
func (a *siloAuth) Connect(ctx context.Context, c *SiloClient) (ConnectState, error) {
	a.mu.Lock()
	if run := a.connect; run != nil && run.waiting() && run.client.BaseURL == c.BaseURL {
		st := run.state
		a.mu.Unlock()
		return st, nil
	}
	a.mu.Unlock()

	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, data, err := c.public(sctx, "/api/v2/auth/device/start", map[string]string{"device_name": deviceName, "device_platform": devicePlatform})
	if err != nil {
		return ConnectState{}, err
	}
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return ConnectState{}, errors.New("this Silo server does not offer device sign-in; update Silo to a version that does")
	case resp.StatusCode == http.StatusTooManyRequests:
		return ConnectState{}, errors.New("Silo is limiting sign-ins right now; try again in a minute")
	default:
		return ConnectState{}, fmt.Errorf("Silo did not start a sign-in: %w", &apiError{resp.StatusCode, string(data)})
	}
	var start deviceStart
	if err := json.Unmarshal(data, &start); err != nil || start.DeviceCode == "" || start.UserCode == "" {
		return ConnectState{}, errors.New("Silo started a sign-in without a code; try again")
	}
	code := digitsOf(start.UserCode)
	expires := parseTime(start.ExpiresAt)
	if expires.IsZero() {
		expires = expiry(start.ExpiresIn)
	}
	if expires.IsZero() {
		expires = time.Now().Add(15 * time.Minute)
	}
	runCtx, stop := context.WithCancel(context.Background())
	run := &connectRun{
		state: ConnectState{
			UserCode: start.UserCode, Code: code, ActivatePath: "/activate?code=" + code,
			ExpiresAt: expires, State: statePending,
		},
		deviceCode: start.DeviceCode,
		client:     c,
		cancel:     stop,
	}
	a.mu.Lock()
	old := a.connect
	a.connect = run
	a.mu.Unlock()
	if old != nil {
		old.cancel()
	}
	st := run.state
	go a.poll(runCtx, run, time.Duration(start.Interval)*time.Second)
	return st, nil
}

// finish ends run: with state "" the run is forgotten (signed in or
// canceled), else it stays in Status with its message.
func (a *siloAuth) finish(run *connectRun, state, msg string) {
	run.cancel()
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.connect != run {
		return
	}
	if state == "" {
		a.connect = nil
		return
	}
	run.state.State, run.state.Message, run.finished = state, msg, time.Now()
}

func (a *siloAuth) setRunState(run *connectRun, state string, expires time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.connect != run || !run.finished.IsZero() {
		return
	}
	run.state.State = state
	run.state.Message = ""
	if state == stateOpened {
		run.state.Message = "Someone opened the code in Silo; approve it there to finish."
	}
	if !expires.IsZero() {
		run.state.ExpiresAt = expires
	}
}

func (a *siloAuth) wait(interval time.Duration) time.Duration {
	if interval < a.pollMin {
		return a.pollMin
	}
	return interval
}

func (a *siloAuth) poll(ctx context.Context, run *connectRun, interval time.Duration) {
	wait := a.wait(interval)
	a.mu.Lock()
	deadline := run.state.ExpiresAt
	a.mu.Unlock()
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if time.Now().After(deadline) {
			a.finish(run, stateExpired, "The code expired before anyone approved it. Press Connect to Silo to get a new one.")
			return
		}
		pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		resp, data, err := run.client.public(pctx, "/api/v2/auth/device/poll", map[string]string{"device_code": run.deviceCode})
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			continue // Silo is unreachable for a moment; keep trying until the code expires
		}
		switch resp.StatusCode {
		case http.StatusOK:
		case http.StatusTooManyRequests:
			wait = a.wait(max(2*wait, retryAfter(resp.Header.Get("Retry-After"), 1)))
			continue
		case http.StatusNotFound:
			a.finish(run, stateFailed, "Silo no longer knows this sign-in. Press Connect to Silo to start again.")
			return
		case http.StatusForbidden:
			a.finish(run, stateFailed, "Silo refused the sign-in: "+problemText(string(data)))
			return
		default:
			continue // 503 and the like: try again
		}
		var p devicePoll
		if err := json.Unmarshal(data, &p); err != nil {
			continue
		}
		if p.PollAfter > 0 {
			wait = a.wait(time.Duration(p.PollAfter) * time.Second)
		}
		switch p.Status {
		case "pending":
			if t := parseTime(p.ExpiresAt); !t.IsZero() {
				deadline = t
			}
			state := statePending
			if p.Opened {
				state = stateOpened
			}
			a.setRunState(run, state, parseTime(p.ExpiresAt))
		case "approved":
			if p.Tokens == nil || p.Tokens.AccessToken == "" {
				a.finish(run, stateFailed, "Silo approved the sign-in but sent no tokens. Press Connect to Silo to try again.")
				return
			}
			s := &SiloSession{
				AccessToken: p.Tokens.AccessToken, RefreshToken: p.Tokens.RefreshToken,
				Expires: expiry(p.Tokens.ExpiresIn), Account: accountName(p.Tokens.User),
				Since: time.Now(), Renewed: time.Now(), Server: run.client.BaseURL,
			}
			a.signedIn(run, s)
			return
		case "denied":
			a.finish(run, stateDenied, "The sign-in was denied in Silo. Press Connect to Silo to try again.")
			return
		case "expired":
			a.finish(run, stateExpired, "The code expired before anyone approved it. Press Connect to Silo to get a new one.")
			return
		case "consumed":
			a.finish(run, stateFailed, "Silo already handed out this sign-in. Press Connect to Silo to start again.")
			return
		case "canceled":
			a.finish(run, stateFailed, "The sign-in was canceled in Silo. Press Connect to Silo to start again.")
			return
		}
	}
}

// signedIn stores the new session and ends run in one step, so Status
// never shows both or neither.
func (a *siloAuth) signedIn(run *connectRun, s *SiloSession) {
	wctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	a.mu.Lock()
	a.sess, a.loaded, a.ended = s, true, ""
	if a.connect == run {
		a.connect = nil
	}
	err := writeJSON(wctx, a.store, siloSessionKey, s)
	a.mu.Unlock()
	run.cancel()
	if err != nil {
		a.logger.Warn("silo sign-in not saved", "error", err)
	}
	a.logger.Info("signed in to Silo", "account", s.Account)
	if a.onConnected != nil {
		a.onConnected()
	}
}

// Cancel stops a sign-in that is waiting and withdraws it in Silo.
func (a *siloAuth) Cancel(ctx context.Context) {
	a.mu.Lock()
	run := a.connect
	a.connect = nil
	waiting := run != nil && run.finished.IsZero()
	a.mu.Unlock()
	if run == nil {
		return
	}
	run.cancel()
	if waiting {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, _, _ = run.client.public(cctx, "/api/v2/auth/device/cancel", map[string]string{"device_code": run.deviceCode})
	}
}

// Disconnect forgets the sign-in, signing out of Silo on the way when it
// can. The sign-out goes to the Silo that issued the session, never to
// another address.
func (a *siloAuth) Disconnect(ctx context.Context, c *SiloClient) {
	a.Cancel(ctx)
	if s := a.session(ctx); s != nil && c != nil {
		if !s.sendableTo(c) {
			c = &SiloClient{BaseURL: strings.TrimRight(s.Server, "/"), HTTP: c.HTTP}
		}
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		// Silo's logout takes no body: the bearer names the session to end.
		_, _, _ = c.raw(lctx, http.MethodPost, "/api/v2/auth/logout", nil, map[string]string{
			"Authorization": "Bearer " + s.AccessToken,
		})
		cancel()
	}
	a.end(ctx, "")
}
