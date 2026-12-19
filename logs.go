package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The Logs page: this BadgARR's own recent log lines (its admins only),
// and the lines each plug-in sends about its server (its owner), so a
// problem shows without docker logs. Both are cleaned of secrets
// (badgekit.Redact): no sign-in codes, keys, sync links or email names.

const logsSchema = `
CREATE TABLE IF NOT EXISTS server_logs (
  server_id INTEGER PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
  data TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);
`

// siteLogs are this BadgARR's own recent lines (in memory, since its
// start); main logs through newRingHandler into it.
var siteLogs = badgekit.NewLogRing(500)

// ringHandler writes records as base does and keeps a copy of those from
// Info up in ring.
type ringHandler struct {
	base  slog.Handler
	ring  *badgekit.LogRing
	attrs []slog.Attr
	group string
}

func newRingHandler(base slog.Handler, ring *badgekit.LogRing) slog.Handler {
	return &ringHandler{base: base, ring: ring}
}

func (h *ringHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.base.Enabled(ctx, l) }

func (h *ringHandler) Handle(ctx context.Context, r slog.Record) error {
	err := h.base.Handle(ctx, r)
	if r.Level < slog.LevelInfo {
		return err
	}
	var b strings.Builder
	b.WriteString(r.Message)
	write := func(a slog.Attr) bool {
		key := a.Key
		if h.group != "" {
			key = h.group + "." + key
		}
		v := a.Value.Resolve().String()
		if strings.ContainsAny(v, " \t\"=") {
			v = strconv.Quote(v)
		}
		fmt.Fprintf(&b, " %s=%s", key, v)
		return true
	}
	for _, a := range h.attrs {
		write(a)
	}
	r.Attrs(write)
	level := "info"
	switch {
	case r.Level >= slog.LevelError:
		level = "error"
	case r.Level >= slog.LevelWarn:
		level = "warn"
	}
	h.ring.Add(badgekit.LogEntry{Time: r.Time, Level: level, Msg: b.String()})
	return err
}

func (h *ringHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return &ringHandler{base: h.base.WithAttrs(as), ring: h.ring, attrs: append(append([]slog.Attr{}, h.attrs...), as...), group: h.group}
}

func (h *ringHandler) WithGroup(name string) slog.Handler {
	g := name
	if h.group != "" {
		g = h.group + "." + name
	}
	return &ringHandler{base: h.base.WithGroup(name), ring: h.ring, attrs: h.attrs, group: g}
}

// AddServerLogs keeps the lines a server's plug-in sent after the ones it
// has (the newest badgekit.MaxLogEntries): ErrNotFound when that sync
// link was replaced meanwhile.
func (s *Store) AddServerLogs(ctx context.Context, v *Server, add []badgekit.LogEntry, since time.Time) error {
	list, err := s.ServerLogs(ctx, v.ID)
	if err != nil {
		return err
	}
	list = keptSince(append(list, add...), since)
	if len(list) > badgekit.MaxLogEntries {
		list = list[len(list)-badgekit.MaxLogEntries:]
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO server_logs (server_id, data, updated_at)
		SELECT ?, ?, ? WHERE EXISTS (SELECT 1 FROM servers WHERE id = ? AND token_hash = ?)
		ON CONFLICT(server_id) DO UPDATE SET data = excluded.data, updated_at = excluded.updated_at`, v.ID, string(data), time.Now().Unix(), v.ID, v.tokenHash)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ServerLogs is the lines a server's plug-in sent, oldest first.
func (s *Store) ServerLogs(ctx context.Context, serverID int64) ([]badgekit.LogEntry, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT data FROM server_logs WHERE server_id = ?`, serverID).Scan(&data)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var list []badgekit.LogEntry
	if json.Unmarshal([]byte(data), &list) != nil {
		return nil, nil
	}
	return list, nil
}

// POST /sync/{token}/logs: lines the plug-in logged since its last report.
func (a *App) syncLogs(w http.ResponseWriter, r *http.Request) {
	v := a.serverFor(w, r)
	if v == nil {
		return
	}
	var rep badgekit.LogReport
	if err := json.NewDecoder(io.LimitReader(r.Body, badgekit.MaxLogsBody)).Decode(&rep); err != nil {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	if len(rep.Entries) > badgekit.MaxLogEntries {
		rep.Entries = rep.Entries[len(rep.Entries)-badgekit.MaxLogEntries:]
	}
	now := time.Now()
	list := make([]badgekit.LogEntry, 0, len(rep.Entries))
	for _, e := range rep.Entries {
		if e = badgekit.CleanLogEntry(e, now); e.Msg != "" {
			list = append(list, e)
		}
	}
	if err := a.store.AddServerLogs(r.Context(), v, list, a.logsSince(r.Context())); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errLinkInvalid)
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Thanks.", "kept": len(list)})
}

// serverLogs is one server's part of the Logs page.
type serverLogs struct {
	ID       int64               `json:"id"`
	Name     string              `json:"name"`
	LastSeen *time.Time          `json:"lastSeen,omitempty"`
	Report   *SyncReport         `json:"report,omitempty"`
	Entries  []badgekit.LogEntry `json:"entries"`
}

// GET /api/logs: the user's servers with their plug-in's lines, and (for
// admins) this BadgARR's own.
func (a *App) getLogs(w http.ResponseWriter, r *http.Request, u *User) {
	list, err := a.store.Servers(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	since := a.logsSince(r.Context())
	out := map[string]any{"version": version, "keepDays": a.logKeepDays(r.Context())}
	servers := make([]serverLogs, 0, len(list))
	for _, v := range list {
		entries, err := a.store.ServerLogs(r.Context(), v.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		servers = append(servers, serverLogs{ID: v.ID, Name: v.Name, LastSeen: v.LastSeen, Report: v.Report, Entries: keptSince(entries, since)})
	}
	out["servers"] = servers
	if u.IsAdmin {
		out["site"] = keptSince(siteLogs.All(), since)
	}
	writeJSON(w, http.StatusOK, out)
}

// How long log lines are kept: an admin's choice on the Logs page.
const logKeepKey = "logs.keepDays"

var logKeepChoices = map[int]bool{1: true, 7: true, 30: true, 90: true, 365: true}

const defaultLogKeepDays = 30

func (a *App) logKeepDays(ctx context.Context) int {
	v, err := a.store.AppSetting(ctx, logKeepKey)
	if n, _ := strconv.Atoi(v); err == nil && logKeepChoices[n] {
		return n
	}
	return defaultLogKeepDays
}

func (a *App) logsSince(ctx context.Context) time.Time {
	return time.Now().AddDate(0, 0, -a.logKeepDays(ctx))
}

// keptSince drops the lines older than since; never nil.
func keptSince(list []badgekit.LogEntry, since time.Time) []badgekit.LogEntry {
	out := make([]badgekit.LogEntry, 0, len(list))
	for _, e := range list {
		if !e.Time.Before(since) {
			out = append(out, e)
		}
	}
	return out
}

// PUT /api/logs/settings (admins): {"keepDays": 1, 7, 30, 90 or 365}.
func (a *App) setLogSettings(w http.ResponseWriter, r *http.Request, u *User) {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, errors.New("only an admin can change how long logs are kept"))
		return
	}
	var body struct {
		KeepDays int `json:"keepDays"`
	}
	if err := readJSON(r, &body); err != nil || !logKeepChoices[body.KeepDays] {
		writeError(w, http.StatusUnprocessableEntity, errors.New("keep log lines for 1, 7, 30, 90 or 365 days"))
		return
	}
	if err := a.store.SetAppSetting(r.Context(), logKeepKey, strconv.Itoa(body.KeepDays)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keepDays": body.KeepDays})
}
