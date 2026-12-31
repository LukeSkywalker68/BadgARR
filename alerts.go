package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Alerts (Settings › Alerts): each user's channels (ntfy, Pushover,
// Discord, a webhook, Healthchecks) and which of their Silo servers'
// troubles reach them: a server that stops checking in, a sync that fails
// or is held back, a server that is back, a plug-in update.

const alertsSchema = `
CREATE TABLE IF NOT EXISTS alert_channels (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,
  config TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS alert_channels_user ON alert_channels(user_id);
CREATE TABLE IF NOT EXISTS alert_prefs (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  data TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS server_alerts (
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  data TEXT NOT NULL
);`

const maxAlertChannels = 10

// alertConfig is a channel's settings; which fields count depends on the kind.
type alertConfig struct {
	URL   string `json:"url,omitempty"`   // ntfy server, Discord or webhook address, Healthchecks ping
	Topic string `json:"topic,omitempty"` // ntfy
	Token string `json:"token,omitempty"` // ntfy access token, Pushover app token
	User  string `json:"user,omitempty"`  // Pushover user key
}

type alertChannel struct {
	ID     int64       `json:"id"`
	Kind   string      `json:"kind"`
	Label  string      `json:"label"`
	config alertConfig // never sent to a browser
	userID int64
}

// alertPrefs: which events alert, and after how long a quiet server counts.
type alertPrefs struct {
	QuietMinutes int  `json:"quietMinutes"`
	Quiet        bool `json:"quiet"`
	Failed       bool `json:"failed"`
	Back         bool `json:"back"`
	Update       bool `json:"update"`
}

var defaultAlertPrefs = alertPrefs{QuietMinutes: 10, Quiet: true, Failed: true, Back: true}

var quietChoices = map[int]bool{5: true, 10: true, 30: true, 60: true}

var (
	ntfyTopic  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	alertToken = regexp.MustCompile(`^[\x21-\x7e]{1,200}$`)
)

// checkAlertConfig cleans a channel's settings for its kind.
func checkAlertConfig(kind string, c alertConfig) (alertConfig, error) {
	web := func(raw, what string) (string, error) {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(raw) > 500 {
			return "", fmt.Errorf("%s is not a web address", what)
		}
		u.Fragment = ""
		return strings.TrimRight(u.String(), "/"), nil
	}
	var out alertConfig
	var err error
	switch kind {
	case "ntfy":
		if c.URL == "" {
			c.URL = "https://ntfy.sh"
		}
		if out.URL, err = web(c.URL, "the ntfy server"); err != nil {
			return out, err
		}
		if !ntfyTopic.MatchString(c.Topic) {
			return out, errors.New("an ntfy topic is 1 to 64 letters, digits, dashes or underscores")
		}
		out.Topic = c.Topic
		if c.Token != "" && !alertToken.MatchString(c.Token) {
			return out, errors.New("that ntfy access token has spaces or odd characters")
		}
		out.Token = c.Token
	case "pushover":
		if !alertToken.MatchString(c.Token) || !alertToken.MatchString(c.User) || len(c.Token) > 60 || len(c.User) > 60 {
			return out, errors.New("Pushover needs your user key and an application token")
		}
		out.Token, out.User = c.Token, c.User
	case "discord", "webhook", "healthchecks":
		if out.URL, err = web(c.URL, "the address"); err != nil {
			return out, err
		}
	default:
		return out, errors.New("unknown kind of channel")
	}
	return out, nil
}

// channelLabel names a channel without its secrets.
func channelLabel(kind string, c alertConfig) string {
	host := func(raw string) string {
		if u, err := url.Parse(raw); err == nil {
			return u.Host
		}
		return ""
	}
	switch kind {
	case "ntfy":
		return host(c.URL) + "/" + c.Topic
	case "pushover":
		return "user …" + c.User[max(0, len(c.User)-4):]
	default:
		return host(c.URL)
	}
}

// ---------- store

func (s *Store) AlertChannels(ctx context.Context, userID int64) ([]*alertChannel, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, kind, config FROM alert_channels WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*alertChannel{}
	for rows.Next() {
		var ch alertChannel
		var cfg string
		if err := rows.Scan(&ch.ID, &ch.userID, &ch.Kind, &cfg); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(cfg), &ch.config)
		ch.Label = channelLabel(ch.Kind, ch.config)
		out = append(out, &ch)
	}
	return out, rows.Err()
}

func (s *Store) AddAlertChannel(ctx context.Context, userID int64, kind string, c alertConfig) (int64, error) {
	data, _ := json.Marshal(c)
	res, err := s.db.ExecContext(ctx, `INSERT INTO alert_channels (user_id, kind, config, created_at)
		SELECT ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM alert_channels WHERE user_id = ?) < ?`, userID, kind, string(data), time.Now().Unix(), userID, maxAlertChannels)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, fmt.Errorf("up to %d channels", maxAlertChannels)
	}
	return res.LastInsertId()
}

func (s *Store) DeleteAlertChannel(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_channels WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AlertPrefs(ctx context.Context, userID int64) (alertPrefs, error) {
	p := defaultAlertPrefs
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM alert_prefs WHERE user_id = ?`, userID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(data), &p)
	if !quietChoices[p.QuietMinutes] {
		p.QuietMinutes = defaultAlertPrefs.QuietMinutes
	}
	return p, nil
}

func (s *Store) SetAlertPrefs(ctx context.Context, userID int64, p alertPrefs) error {
	data, _ := json.Marshal(p)
	_, err := s.db.ExecContext(ctx, `INSERT INTO alert_prefs (user_id, data) VALUES (?, ?)
		ON CONFLICT(user_id) DO UPDATE SET data = excluded.data`, userID, string(data))
	return err
}

// serverAlertState is what was already said about a server.
type serverAlertState struct {
	Quiet     bool   `json:"quiet,omitempty"`     // "stopped checking in" was sent
	FailedRev string `json:"failedRev,omitempty"` // the failed sync it was sent for
	Update    string `json:"update,omitempty"`    // the BadgARR version an update note was sent for
}

func (s *Store) serverAlertState(ctx context.Context, serverID int64) serverAlertState {
	var st serverAlertState
	var data string
	if s.db.QueryRowContext(ctx, `SELECT data FROM server_alerts WHERE server_id = ?`, serverID).Scan(&data) == nil {
		_ = json.Unmarshal([]byte(data), &st)
	}
	return st
}

func (s *Store) setServerAlertState(ctx context.Context, serverID int64, st serverAlertState) error {
	data, _ := json.Marshal(st)
	_, err := s.db.ExecContext(ctx, `INSERT INTO server_alerts (server_id, data) VALUES (?, ?)
		ON CONFLICT(server_id) DO UPDATE SET data = excluded.data`, serverID, string(data))
	return err
}

// AllServers is every server of every user, for the alert watch.
func (s *Store) AllServers(ctx context.Context) ([]*Server, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+serverCols+` FROM servers ORDER BY id`) // NOSONAR: built only from constants
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Server
	for rows.Next() {
		v, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---------- sending

// alert is one message.
type alert struct {
	Event   string // quiet, back, failed, held, update, test
	Title   string
	Message string
	Server  string
	Problem bool
}

// alertClient is how a user's channels are reached: an admin's may be on
// the private network (a home ntfy); a member's only where BadgARR's own
// fetches may go (BADGARR_ALLOW_PRIVATE_FETCH).
type alertClients struct {
	once    sync.Once
	private *http.Client
}

func (a *App) alertClient(ctx context.Context, userID int64) *http.Client {
	if admin, err := a.store.UserIsAdmin(ctx, userID); err == nil && admin {
		a.alertHTTP.once.Do(func() { a.alertHTTP.private = NewFetcher(true).client })
		return a.alertHTTP.private
	}
	return a.fetch.client
}

func sendAlert(ctx context.Context, client *http.Client, ch *alertChannel, m alert) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	c := ch.config
	var req *http.Request
	var err error
	post := func(addr, ctype string, body []byte) {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, addr, bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", ctype)
		}
	}
	switch ch.Kind {
	case "ntfy":
		post(c.URL+"/"+c.Topic, "text/plain; charset=utf-8", []byte(m.Message))
		if err == nil {
			req.Header.Set("Title", m.Title)
			if m.Problem {
				req.Header.Set("Priority", "high")
				req.Header.Set("Tags", "warning")
			} else {
				req.Header.Set("Tags", "white_check_mark")
			}
			if c.Token != "" {
				req.Header.Set("Authorization", "Bearer "+c.Token)
			}
		}
	case "pushover":
		form := url.Values{"token": {c.Token}, "user": {c.User}, "title": {m.Title}, "message": {m.Message}}
		if m.Problem {
			form.Set("priority", "1")
		}
		post("https://api.pushover.net/1/messages.json", "application/x-www-form-urlencoded", []byte(form.Encode()))
	case "discord":
		body, _ := json.Marshal(map[string]any{"content": "**" + m.Title + "**\n" + m.Message, "allowed_mentions": map[string]any{"parse": []string{}}})
		post(c.URL, "application/json", body)
	case "webhook":
		body, _ := json.Marshal(map[string]any{"event": m.Event, "title": m.Title, "message": m.Message, "server": m.Server, "problem": m.Problem, "at": time.Now().UTC()})
		post(c.URL, "application/json", body)
	case "healthchecks":
		addr := c.URL
		if m.Problem {
			addr += "/fail"
		}
		post(addr, "text/plain; charset=utf-8", []byte(m.Title+"\n"+m.Message))
	default:
		return errors.New("unknown kind of channel")
	}
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "BadgARR/"+version)
	resp, err := client.Do(req)
	if err != nil {
		plain := errors.New(plainNetError(err)) // without the address, which can hold the channel's secret
		if errors.Is(err, errPrivate) {
			return alertRefused{plain}
		}
		return plain
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("%s answered %d", ch.Kind, resp.StatusCode)
		if resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return alertRefused{err}
		}
		return err
	}
	return nil
}

// alertRefused is a failure that trying again does not change.
type alertRefused struct{ error }

// notify sends m to every channel of a user; failures are logged. It is not
// done while no channel took it and one may take it later.
func (a *App) notify(ctx context.Context, userID int64, m alert) (done bool) {
	chans, err := a.store.AlertChannels(ctx, userID)
	if err != nil {
		return false
	}
	client := a.alertClient(ctx, userID)
	sent, later := false, false
	for _, ch := range chans {
		err := sendAlert(ctx, client, ch, m)
		if err == nil {
			sent = true
			continue
		}
		slog.Warn("alert not sent", "kind", ch.Kind, "channel", ch.Label, "err", err)
		if _, refused := err.(alertRefused); !refused {
			later = true
		}
	}
	return sent || !later
}

// ---------- the watch

// watchAlerts looks at every server once a minute and alerts once per
// trouble (and once when it is over). One that could not be sent is tried
// again the next minute.
func (a *App) watchAlerts(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.checkAlerts(ctx, time.Now())
		}
	}
}

func (a *App) checkAlerts(ctx context.Context, now time.Time) {
	servers, err := a.store.AllServers(ctx)
	if err != nil {
		return
	}
	prefs := map[int64]alertPrefs{}
	hasChannels := map[int64]bool{}
	for _, v := range servers {
		uid := v.userID
		if _, ok := prefs[uid]; !ok {
			prefs[uid], _ = a.store.AlertPrefs(ctx, uid)
			chans, _ := a.store.AlertChannels(ctx, uid)
			hasChannels[uid] = len(chans) > 0
		}
		if !hasChannels[uid] {
			continue
		}
		p := prefs[uid]
		st := a.store.serverAlertState(ctx, v.ID)
		was := st
		if v.LastSeen != nil {
			since := now.Sub(*v.LastSeen)
			// Quiet counts from when the next check was due, and not while BadgARR itself was off.
			wait := time.Duration(checkSecondsOf(v))*time.Second + time.Duration(p.QuietMinutes)*time.Minute
			quiet := !v.Paused && since > wait
			switch {
			case quiet && !st.Quiet && now.Sub(a.started) > wait:
				st.Quiet = !p.Quiet || a.notify(ctx, uid, alert{Event: "quiet", Server: v.Name, Problem: true,
					Title:   "BadgARR: " + v.Name + " stopped checking in",
					Message: fmt.Sprintf("Its BadgARR plug-in has not checked in for %d minutes (last at %s UTC). Is Silo running, and can it reach BadgARR?", int(since.Minutes()), v.LastSeen.UTC().Format("Jan 2, 15:04"))})
			case !quiet && st.Quiet:
				st.Quiet = p.Back && !a.notify(ctx, uid, alert{Event: "back", Server: v.Name, Title: "BadgARR: " + v.Name + " is back", Message: "Its BadgARR plug-in checks in again."})
			}
		}
		if r := v.Report; r != nil && !r.OK && r.Revision != st.FailedRev {
			title, event := "BadgARR: a sync failed on "+v.Name, "failed"
			if r.Held {
				title, event = "BadgARR: a sync was held back on "+v.Name, "held"
			}
			if !p.Failed || a.notify(ctx, uid, alert{Event: event, Server: v.Name, Problem: true, Title: title, Message: cut(badgekit.Redact(r.Message), 900)}) {
				st.FailedRev = r.Revision
			}
		} else if r != nil && r.OK {
			st.FailedRev = ""
		}
		if r := v.Report; r != nil && p.Update && r.Plugin != "" && st.Update != version && pluginOlder(r.Plugin, version) {
			if a.notify(ctx, uid, alert{Event: "update", Server: v.Name, Title: "BadgARR: plug-in update for " + v.Name,
				Message: fmt.Sprintf("It runs the BadgARR plug-in %s; %s is out. Silo updates it by itself when Update automatically is on.", r.Plugin, strings.TrimPrefix(version, "v"))}) {
				st.Update = version
			}
		}
		if st != was {
			_ = a.store.setServerAlertState(ctx, v.ID, st)
		}
	}
}

// pluginOlder says whether plug-in version p is older than BadgARR's
// release version v; false for builds without a release version.
func pluginOlder(p, v string) bool {
	parse := func(s string) ([3]int, bool) {
		var n [3]int
		s = strings.TrimPrefix(s, "v")
		if _, err := fmt.Sscanf(s, "%d.%d.%d", &n[0], &n[1], &n[2]); err != nil {
			return n, false
		}
		return n, true
	}
	a, ok1 := parse(p)
	b, ok2 := parse(v)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// ---------- API

// GET /api/alerts: the user's channels (without secrets) and settings.
func (a *App) getAlerts(w http.ResponseWriter, r *http.Request, u *User) {
	chans, err := a.store.AlertChannels(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	prefs, err := a.store.AlertPrefs(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"channels": chans, "prefs": prefs})
}

// POST /api/alerts/channels: {"kind", "config": {...}}.
func (a *App) addAlertChannel(w http.ResponseWriter, r *http.Request, u *User) {
	var b struct {
		Kind   string      `json:"kind"`
		Config alertConfig `json:"config"`
	}
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	c, err := checkAlertConfig(b.Kind, b.Config)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	id, err := a.store.AddAlertChannel(r.Context(), u.ID, b.Kind, c)
	if err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "kind": b.Kind, "label": channelLabel(b.Kind, c)})
}

func (a *App) deleteAlertChannel(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.store.DeleteAlertChannel(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such channel"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Removed."})
}

// POST /api/alerts/channels/{id}/test: one test message.
func (a *App) testAlertChannel(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	chans, err := a.store.AlertChannels(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, ch := range chans {
		if ch.ID == id {
			if err := sendAlert(r.Context(), a.alertClient(r.Context(), u.ID), ch, alert{Event: "test", Title: "BadgARR test", Message: "Alerts from BadgARR reach you here."}); err != nil {
				writeError(w, http.StatusBadGateway, fmt.Errorf("the test did not go through: %v", err))
				return
			}
			writeJSON(w, http.StatusOK, map[string]string{"message": "Test sent to " + ch.Label + "."})
			return
		}
	}
	writeError(w, http.StatusNotFound, errors.New("no such channel"))
}

// PUT /api/alerts/prefs.
func (a *App) setAlertPrefs(w http.ResponseWriter, r *http.Request, u *User) {
	var p alertPrefs
	if err := readJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !quietChoices[p.QuietMinutes] {
		writeError(w, http.StatusUnprocessableEntity, errors.New("a quiet server counts after 5, 10, 30 or 60 minutes"))
		return
	}
	if err := a.store.SetAlertPrefs(r.Context(), u.ID, p); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"prefs": p})
}
