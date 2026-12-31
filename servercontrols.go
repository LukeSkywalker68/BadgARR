package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// A Silo server's own controls (Connections › the server): pause syncing,
// how often its plug-in checks, and the removal guard; and the Sync now
// preview, which compares a profile with what the server applied last.

// checkChoices are the check intervals a server may have, in seconds.
var checkChoices = map[int]bool{60: true, 300: true, 900: true, 3600: true}

// guardShare is the share of Silo's badge images a sync may remove before
// the guard holds it back.
const guardShare = 0.5

// guardFrom is how many badge images Silo must show for the guard to count.
const guardFrom = 10

func (s *Store) SetServerControls(ctx context.Context, userID, id int64, paused bool, checkSeconds int, guard bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE servers SET paused = ?, check_seconds = ?, guard = ? WHERE id = ? AND user_id = ?`,
		boolInt(paused), checkSeconds, boolInt(guard), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetServerGuardOK(ctx context.Context, userID, id int64, version string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE servers SET guard_ok = ? WHERE id = ? AND user_id = ?`, version, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetServerApplied keeps what a server's plug-in applied, while that sync
// link is the server's.
func (s *Store) SetServerApplied(ctx context.Context, v *Server, applied string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE servers SET applied = ? WHERE id = ? AND token_hash = ?`, applied, v.ID, v.tokenHash)
	return err
}

// profileVersion names one saved state of a profile.
func profileVersion(p *Profile) string { return fmt.Sprintf("%d:%d", p.ID, p.Updated.Unix()) }

// checkSecondsOf is how often a server's plug-in checks.
func checkSecondsOf(v *Server) int {
	if checkChoices[v.CheckSeconds] {
		return v.CheckSeconds
	}
	return syncCheckSeconds
}

// guardFor is the guard a server's payload carries: none once the user
// let this version of the profile past it.
func guardFor(v *Server, p *Profile) float64 {
	if !v.Guard || v.guardOK == profileVersion(p) {
		return 0
	}
	return guardShare
}

// PUT /api/servers/{id}/controls: {"paused", "checkSeconds", "guard"}.
func (a *App) setServerControls(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var b struct {
		Paused       bool `json:"paused"`
		CheckSeconds int  `json:"checkSeconds"`
		Guard        bool `json:"guard"`
	}
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if b.CheckSeconds != 0 && !checkChoices[b.CheckSeconds] {
		writeError(w, http.StatusUnprocessableEntity, errors.New("check every 1, 5, 15 or 60 minutes"))
		return
	}
	if err := a.store.SetServerControls(r.Context(), u.ID, id, b.Paused, b.CheckSeconds, b.Guard); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	v, err := a.store.Server(r.Context(), u.ID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.markPending(r.Context(), []*Server{v})
	writeJSON(w, http.StatusOK, map[string]any{"server": v})
}

// POST /api/servers/{id}/approve: lets the server's current profile past
// the removal guard (Apply anyway); a later change to the profile is
// guarded again.
func (a *App) approveServerSync(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	v, err := a.store.Server(r.Context(), u.ID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	}
	if v.ProfileID == nil {
		writeError(w, http.StatusConflict, errors.New("this server has no profile"))
		return
	}
	p, err := a.store.Profile(r.Context(), u.ID, *v.ProfileID)
	if err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	if err := a.store.SetServerGuardOK(r.Context(), u.ID, id, profileVersion(p)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": fmt.Sprintf("%s applies %q at its next check, removals and all.", v.Name, p.Name)})
}

// ---------- what a server applied, and the preview

// appliedState is the part of a payload the preview compares: each badge
// value's image (as a short hash), places, order, switches, size, ratings.
type appliedState struct {
	Images    map[string]string `json:"images"`
	Positions map[string]string `json:"positions,omitempty"`
	Order     []string          `json:"order,omitempty"`
	BadgeOn   map[string]bool   `json:"badgeOn,omitempty"`
	Size      float64           `json:"size,omitempty"`
	Ratings   string            `json:"ratings,omitempty"`
	Profile   string            `json:"profile,omitempty"`
}

func appliedOf(p *SyncPayload) *appliedState {
	if p == nil || p.Apply == nil {
		return nil
	}
	st := &appliedState{Images: map[string]string{}, Positions: p.Apply.Positions, Order: p.Apply.Order, BadgeOn: p.Apply.BadgeOn, Size: p.Apply.BadgeSize}
	for _, as := range p.Apply.Assignments {
		if as.Blank {
			continue // hides a value: not a badge Silo shows
		}
		h := sha256.Sum256([]byte(as.ImageURL + "\x00" + as.ImageData))
		st.Images[as.Target] = hex.EncodeToString(h[:6])
	}
	if p.Apply.Ratings != nil {
		b, _ := json.Marshal(p.Apply.Ratings)
		h := sha256.Sum256(b)
		st.Ratings = hex.EncodeToString(h[:6])
	}
	if p.Profile != nil {
		st.Profile = p.Profile.Name
	}
	return st
}

// keepApplied notes what a plug-in applied when it reports success on the
// server's current payload.
func (a *App) keepApplied(ctx context.Context, v *Server, rep SyncReport) {
	if !rep.OK || v.Paused { // a paused plug-in reports success, but applies nothing
		return
	}
	p, err := a.buildPayload(ctx, v, rep.Plugin)
	if err != nil || p.Revision != rep.Revision {
		return
	}
	if st := appliedOf(p); st != nil {
		if b, err := json.Marshal(st); err == nil {
			_ = a.store.SetServerApplied(ctx, v, string(b))
		}
	}
}

// syncPreview is what Sync now would change on one server.
type syncPreview struct {
	Server  string    `json:"server"`
	ID      int64     `json:"id"`
	First   bool      `json:"first"` // nothing applied yet (or before 0.9.23)
	Images  int       `json:"images"`
	Added   []string  `json:"added"`
	Removed []string  `json:"removed"`
	Changed []string  `json:"changed"`
	Moved   []string  `json:"moved"`
	Order   bool      `json:"order"`
	On      []string  `json:"on"`
	Off     []string  `json:"off"`
	Size    []float64 `json:"size,omitempty"`
	Ratings bool      `json:"ratings"`
	Paused  bool      `json:"paused"`
	// Held: the removal guard would hold this sync back.
	Held  bool `json:"held"`
	Guard bool `json:"guard"`
}

func valueLabel(target string) string {
	badge, key, _ := strings.Cut(target, "|")
	label := badgekit.BadgeLabels[badge]
	if label == "" {
		label = badge
	}
	return label + ": " + key
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func previewOf(v *Server, before *appliedState, now *appliedState) syncPreview {
	pv := syncPreview{Server: v.Name, ID: v.ID, Paused: v.Paused, Guard: v.Guard,
		Added: []string{}, Removed: []string{}, Changed: []string{}, Moved: []string{}, On: []string{}, Off: []string{}}
	if now == nil {
		return pv
	}
	pv.Images = len(now.Images)
	if before == nil {
		pv.First = true
		return pv
	}
	for _, t := range sortedKeys(now.Images) {
		old, ok := before.Images[t]
		switch {
		case !ok:
			pv.Added = append(pv.Added, valueLabel(t))
		case old != now.Images[t]:
			pv.Changed = append(pv.Changed, valueLabel(t))
		}
	}
	for _, t := range sortedKeys(before.Images) {
		if _, ok := now.Images[t]; !ok {
			pv.Removed = append(pv.Removed, valueLabel(t))
		}
	}
	for _, b := range sortedKeys(now.Positions) {
		if old := before.Positions[b]; old != "" && old != now.Positions[b] {
			pv.Moved = append(pv.Moved, badgekit.BadgeLabels[b]+" → "+now.Positions[b])
		}
	}
	pv.Order = strings.Join(before.Order, ",") != strings.Join(now.Order, ",")
	for _, b := range sortedKeys(now.BadgeOn) {
		if was, ok := before.BadgeOn[b]; !ok || was != now.BadgeOn[b] {
			if now.BadgeOn[b] {
				pv.On = append(pv.On, badgekit.BadgeLabels[b])
			} else {
				pv.Off = append(pv.Off, badgekit.BadgeLabels[b])
			}
		}
	}
	if before.Size != now.Size {
		pv.Size = []float64{before.Size, now.Size}
	}
	pv.Ratings = before.Ratings != now.Ratings
	total := len(before.Images)
	pv.Held = v.Guard && total >= guardFrom && float64(len(pv.Removed)) > guardShare*float64(total)
	return pv
}

// GET /api/profiles/{id}/preview?servers=1,2: what sending this profile to
// those servers (default: the ones using it) would change in Silo,
// compared with what each applied last.
func (a *App) previewProfile(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if _, err := a.store.Profile(r.Context(), u.ID, id); err != nil {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	want := map[int64]bool{}
	for _, s := range strings.Split(r.URL.Query().Get("servers"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
			want[n] = true
		}
	}
	list, err := a.store.Servers(r.Context(), u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	out := []syncPreview{}
	for _, v := range list {
		if len(want) > 0 && !want[v.ID] || len(want) == 0 && (v.ProfileID == nil || *v.ProfileID != id) {
			continue
		}
		plugin := ""
		if v.Report != nil {
			plugin = v.Report.Plugin
		}
		as := *v
		as.ProfileID = &id
		p, err := a.buildPayload(r.Context(), &as, plugin)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		var before *appliedState
		if v.applied != "" {
			var st appliedState
			if json.Unmarshal([]byte(v.applied), &st) == nil {
				before = &st
			}
		}
		out = append(out, previewOf(v, before, appliedOf(p)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": out, "at": time.Now().UTC()})
}
