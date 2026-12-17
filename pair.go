package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"encoding/json"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Pairing: the plug-in in Silo asks for a code (POST /pair/start), a person
// approves it here while signed in, and the plug-in collects its sync link
// (POST /pair/poll). It works like Silo's own device sign-in, so nobody
// copies a secret link by hand. docs/connect.md describes it.

const (
	pairLifetime   = 15 * time.Minute
	pairCollectFor = 10 * time.Minute // an approval waits this long past expiry
	pairInterval   = 5
	pairBody       = 4 << 10
	pairDevicePre  = "bgp_"
	// pairRecallFor: a plug-in whose collect answer was lost gets the same
	// link again when it polls within this time.
	pairRecallFor = 2 * time.Minute
)

// pairRecall lets a plug-in collect its link again for a short while, for
// when the answer to its collect was lost on the way. Nothing secret is
// stored: the link's token is an HMAC of the plug-in's device code (which
// only the plug-in has; the database keeps its hash) under a key that
// lives in memory and is new at every start. So the same device code gives
// the same link again, and a restart simply ends the recall window.
type pairRecall struct {
	key [32]byte
	mu  sync.Mutex
	at  map[string]time.Time // device hash -> when its link was collected
}

func newPairRecall() *pairRecall {
	r := &pairRecall{at: map[string]time.Time{}}
	if _, err := rand.Read(r.key[:]); err != nil {
		panic(err)
	}
	return r
}

// token is the sync token a device code collects.
func (r *pairRecall) token(device string) string {
	m := hmac.New(sha256.New, r.key[:])
	m.Write([]byte("badgarr sync link\x00" + device))
	return badgekit.SyncTokenPrefix + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (r *pairRecall) remember(deviceHash string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	for k, t := range r.at {
		if now.Sub(t) >= pairRecallFor {
			delete(r.at, k)
		}
	}
	r.at[deviceHash] = now
}

func (r *pairRecall) recent(deviceHash string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.at[deviceHash]
	return ok && time.Since(t) < pairRecallFor
}

const pairSchema = `
CREATE TABLE IF NOT EXISTS pairings (
  id INTEGER PRIMARY KEY,
  device_hash TEXT NOT NULL UNIQUE,
  code_hash TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  plugin TEXT NOT NULL DEFAULT '',
  silo TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
  server_id INTEGER REFERENCES servers(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
`

// Pairing is one request, as the approval page shows it.
type Pairing struct {
	id        int64
	userID    int64
	serverID  int64
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Plugin    string    `json:"plugin"`
	Silo      string    `json:"silo"`
	IP        string    `json:"ip"`
	Status    string    `json:"status"`
	Requested time.Time `json:"requested"`
	Expires   time.Time `json:"expires"`
}

// eightDigits draws a user code.
func eightDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(100_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%08d", n.Int64())
}

// codeDigits keeps the digits of a typed code ("1234 5678", "1234-5678").
func codeDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func showCode(digits string) string {
	if len(digits) != 8 {
		return digits
	}
	return digits[:4] + "-" + digits[4:]
}

// maskIP hides the last part of an address: 203.0.113.x.
func maskIP(ip string) string {
	if i := strings.LastIndexAny(ip, ".:"); i > 0 {
		return ip[:i+1] + "x"
	}
	return ip
}

func (s *Store) StartPairing(ctx context.Context, deviceHash, codeHash, name, plugin, silo, ip string) (time.Time, error) {
	now := time.Now()
	expires := now.Add(pairLifetime)
	_, err := s.db.ExecContext(ctx, `INSERT INTO pairings (device_hash, code_hash, name, plugin, silo, ip, status, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		deviceHash, codeHash, name, plugin, silo, ip, badgekit.PairPending, now.Unix(), expires.Unix())
	return expires, err
}

const pairCols = `id, COALESCE(user_id, 0), COALESCE(server_id, 0), name, plugin, silo, ip, status, created_at, expires_at`

func scanPairing(row interface{ Scan(...any) error }) (*Pairing, error) {
	var p Pairing
	var created, expires int64
	err := row.Scan(&p.id, &p.userID, &p.serverID, &p.Name, &p.Plugin, &p.Silo, &p.IP, &p.Status, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Requested, p.Expires = unix(created), unix(expires)
	if p.Status == badgekit.PairPending && time.Now().After(p.Expires) {
		p.Status = badgekit.PairExpired
	}
	return &p, nil
}

func (s *Store) PairingByCode(ctx context.Context, codeHash string) (*Pairing, error) {
	return scanPairing(s.db.QueryRowContext(ctx, `SELECT `+pairCols+` FROM pairings WHERE code_hash = ?`, codeHash)) // NOSONAR: built only from constants; values go in as ? parameters
}

func (s *Store) PairingByDevice(ctx context.Context, deviceHash string) (*Pairing, error) {
	return scanPairing(s.db.QueryRowContext(ctx, `SELECT `+pairCols+` FROM pairings WHERE device_hash = ?`, deviceHash)) // NOSONAR: built only from constants; values go in as ? parameters
}

// DecidePairing approves (serverID > 0) or denies a pending request.
func (s *Store) DecidePairing(ctx context.Context, id, userID, serverID int64, status string) error {
	var server any
	if serverID > 0 {
		server = serverID
	}
	res, err := s.db.ExecContext(ctx, `UPDATE pairings SET status = ?, user_id = ?, server_id = ? WHERE id = ? AND status = ? AND expires_at > ?`,
		status, userID, server, id, badgekit.PairPending, time.Now().Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errPairingTaken
	}
	return nil
}

var (
	errPairingTaken  = errors.New("this code was already used, or it expired: start again in Silo")
	errTooManyServer = fmt.Errorf("you have %d Silo servers, the most BadgARR keeps", maxServers)
)

// ApprovePairing approves a pending request in one step with its server:
// serverID > 0 updates that server of the user's, 0 creates one (its real
// link is made when the plug-in collects). If the request was decided or
// expired meanwhile (errPairingTaken), the server is not created or
// changed. ErrNotFound: no such server.
func (s *Store) ApprovePairing(ctx context.Context, pairingID, userID, serverID int64, b serverBody) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if serverID > 0 {
		res, err := tx.ExecContext(ctx, `UPDATE servers SET name = ?, profile_id = ?, locked = ? WHERE id = ? AND user_id = ?`,
			b.Name, b.ProfileID, boolInt(b.Locked), serverID, userID)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, ErrNotFound
		}
	} else {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM servers WHERE user_id = ?`, userID).Scan(&n); err != nil {
			return 0, err
		}
		if n >= maxServers {
			return 0, errTooManyServer
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO servers (user_id, name, token_hash, profile_id, locked, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			userID, b.Name, hashToken(randomToken()), b.ProfileID, boolInt(b.Locked), time.Now().Unix())
		if err != nil {
			return 0, err
		}
		serverID, _ = res.LastInsertId()
	}
	res, err := tx.ExecContext(ctx, `UPDATE pairings SET status = ?, user_id = ?, server_id = ? WHERE id = ? AND status = ? AND expires_at > ?`,
		badgekit.PairApproved, userID, serverID, pairingID, badgekit.PairPending, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, errPairingTaken
	}
	return serverID, tx.Commit()
}

// CollectPairing hands an approved request's server a new sync token, once.
func (s *Store) CollectPairing(ctx context.Context, p *Pairing, tokenHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE pairings SET status = ? WHERE id = ? AND status = ?`, badgekit.PairConsumed, p.id, badgekit.PairApproved)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	res, err = tx.ExecContext(ctx, `UPDATE servers SET token_hash = ?, last_seen_at = 0, report = '' WHERE id = ? AND user_id = ?`, tokenHash, p.serverID, p.userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// CleanupPairings forgets requests a day after they expired.
func (s *Store) CleanupPairings(ctx context.Context) {
	s.db.ExecContext(ctx, `DELETE FROM pairings WHERE expires_at <= ?`, time.Now().Add(-24*time.Hour).Unix())
}

// ---------- the plug-in's side (no browser, no cookies)

func readSmallJSON(r *http.Request, v any) error {
	data, err := io.ReadAll(io.LimitReader(r.Body, pairBody+1))
	if err != nil || len(data) > pairBody {
		return errors.New("bad request")
	}
	if err := json.Unmarshal(data, v); err != nil {
		return errors.New("bad request")
	}
	return nil
}

func cleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

// POST /pair/start
func (a *App) pairStart(w http.ResponseWriter, r *http.Request) {
	if !a.pairLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many pairing requests; try again in a few minutes"))
		return
	}
	var req badgekit.PairStartRequest
	if err := readSmallJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	name := cleanText(req.Name, 60)
	if name == "" {
		name = "Silo"
	}
	silo := cleanText(req.Silo, 200)
	if u, err := url.Parse(silo); silo != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
		silo = ""
	}
	device := pairDevicePre + randomToken()
	for range 5 {
		code := eightDigits()
		expires, err := a.store.StartPairing(r.Context(), hashToken(device), hashToken(code), name, cleanText(req.Plugin, 40), silo, a.clientIP(r))
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			continue // that code is taken; draw again
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		writeJSON(w, http.StatusCreated, badgekit.PairStart{
			DeviceCode: device, UserCode: showCode(code), VerifyURL: a.link(r, "/#/pair?code="+code),
			ExpiresAt: expires.UTC(), Interval: pairInterval,
		})
		return
	}
	writeError(w, http.StatusServiceUnavailable, errors.New("no free code; try again"))
}

// POST /pair/poll
func (a *App) pairPoll(w http.ResponseWriter, r *http.Request) {
	if !a.pollLimit.Allow(a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("polling too fast; slow down"))
		return
	}
	var req badgekit.PairPollRequest
	if err := readSmallJSON(r, &req); err != nil || !strings.HasPrefix(req.DeviceCode, pairDevicePre) || len(req.DeviceCode) > 100 {
		writeError(w, http.StatusBadRequest, errors.New("bad request"))
		return
	}
	p, err := a.store.PairingByDevice(r.Context(), hashToken(req.DeviceCode))
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("unknown pairing request: start again"))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	deviceHash := hashToken(req.DeviceCode)
	token := a.recall.token(req.DeviceCode)
	if p.Status == badgekit.PairConsumed && a.recollect(r.Context(), deviceHash, token, p) {
		a.pairAnswer(w, r, p, token)
		return
	}
	if p.Status != badgekit.PairApproved {
		writeJSON(w, http.StatusOK, badgekit.PairPoll{Status: p.Status})
		return
	}
	if time.Now().After(p.Expires.Add(pairCollectFor)) {
		writeJSON(w, http.StatusOK, badgekit.PairPoll{Status: badgekit.PairExpired})
		return
	}
	if err := a.store.CollectPairing(r.Context(), p, hashToken(token)); errors.Is(err, ErrNotFound) {
		if a.recollect(r.Context(), deviceHash, token, p) { // a second poll at the same moment
			a.pairAnswer(w, r, p, token)
			return
		}
		writeJSON(w, http.StatusOK, badgekit.PairPoll{Status: badgekit.PairConsumed})
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.recall.remember(deviceHash)
	a.pairAnswer(w, r, p, token)
}

// recollect says whether this device collected its link moments ago and
// that link is still the server's (no new link or pairing since).
func (a *App) recollect(ctx context.Context, deviceHash, token string, p *Pairing) bool {
	if !a.recall.recent(deviceHash) {
		return false
	}
	v, err := a.store.ServerByToken(ctx, hashToken(token))
	return err == nil && v.ID == p.serverID && v.userID == p.userID
}

// pairAnswer hands the plug-in its link, with the server's and profile's
// names.
func (a *App) pairAnswer(w http.ResponseWriter, r *http.Request, p *Pairing, token string) {
	out := badgekit.PairPoll{Status: badgekit.PairApproved, Link: a.syncLink(r, token)}
	if v, err := a.store.Server(r.Context(), p.userID, p.serverID); err == nil {
		out.Server = v.Name
		if v.ProfileID != nil {
			if prof, err := a.store.Profile(r.Context(), p.userID, *v.ProfileID); err == nil {
				out.Profile = prof.Name
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- the approval page (signed in)

func (a *App) pairingFor(w http.ResponseWriter, r *http.Request, code string) *Pairing {
	if !a.ipLimit.Allow("pair:" + a.rateKey(r)) {
		writeError(w, http.StatusTooManyRequests, errors.New("too many tries; wait a few minutes"))
		return nil
	}
	digits := codeDigits(code)
	if len(digits) != 8 {
		writeError(w, http.StatusUnprocessableEntity, errors.New("the code has eight digits, such as 1234-5678"))
		return nil
	}
	p, err := a.store.PairingByCode(r.Context(), hashToken(digits))
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no Silo server is waiting with this code: check it, or start again in Silo"))
		return nil
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return nil
	}
	p.Code = showCode(digits)
	p.IP = maskIP(p.IP)
	return p
}

// GET /api/pair?code=
func (a *App) getPairing(w http.ResponseWriter, r *http.Request, u *User) {
	p := a.pairingFor(w, r, r.URL.Query().Get("code"))
	if p == nil {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

type approveBody struct {
	Code      string `json:"code"`
	ServerID  int64  `json:"serverId"`
	Name      string `json:"name"`
	ProfileID *int64 `json:"profileId"`
	Locked    bool   `json:"locked"`
}

// POST /api/pair/approve: links the request to a new server, or gives an
// existing server a new link (its old link stops once the plug-in collects).
func (a *App) approvePairing(w http.ResponseWriter, r *http.Request, u *User) {
	var b approveBody
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if b.ServerID < 0 {
		writeError(w, http.StatusBadRequest, errors.New("bad server id"))
		return
	}
	p := a.pairingFor(w, r, b.Code)
	if p == nil {
		return
	}
	if p.Status != badgekit.PairPending {
		writeError(w, http.StatusConflict, errors.New("this code was already used, or it expired: start again in Silo"))
		return
	}
	sb := serverBody{Name: b.Name, ProfileID: b.ProfileID, Locked: b.Locked}
	if strings.TrimSpace(sb.Name) == "" {
		sb.Name = p.Name
	}
	if err := a.checkServerBody(r, u, &sb); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	// One transaction: a request denied or expired meanwhile leaves no new
	// server behind and no changed one.
	id, err := a.store.ApprovePairing(r.Context(), p.id, u.ID, b.ServerID, sb)
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, errors.New("no such server"))
		return
	case errors.Is(err, errPairingTaken), errors.Is(err, errTooManyServer):
		writeError(w, http.StatusConflict, err)
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	v, err := a.store.Server(r.Context(), u.ID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": v, "message": "Approved. Silo picks up the link within a few seconds."})
}

// POST /api/pair/deny
func (a *App) denyPairing(w http.ResponseWriter, r *http.Request, u *User) {
	var b struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	p := a.pairingFor(w, r, b.Code)
	if p == nil {
		return
	}
	if err := a.store.DecidePairing(r.Context(), p.id, u.ID, 0, badgekit.PairDenied); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Denied. That Silo server is not connected."})
}
