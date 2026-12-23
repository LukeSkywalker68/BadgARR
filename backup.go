package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Backups: copies of BadgARR's database in BADGARR_DATA/backups. One is
// made each night (and soon after the first start), the newest few are
// kept, and an admin can make one, download it, delete it or restore one
// (stored or uploaded). Before a restore, BadgARR saves a safety copy.

const (
	backupDirName   = "backups"
	backupNightly   = "backups.nightly" // "off" turns the nightly copy off
	backupKeepKey   = "backups.keep"
	backupKeepDef   = 7
	backupHour      = 3 // the nightly copy is made from 03:00, local time
	maxRestoreBytes = 1 << 30
	// restoreTime is how long an upload to restore may take: a big
	// database over a slow link.
	restoreTime = 30 * time.Minute
)

var backupKeepChoices = map[int]bool{3: true, 7: true, 14: true, 30: true}

// backupName: badgarr-20261220-031500-auto.db; the kind is auto (nightly),
// manual or safety (made before a restore).
var backupName = regexp.MustCompile(`^badgarr-(\d{8}-\d{6})(?:-\d+)?-(auto|manual|safety)\.db$`)

// backupTables are not restored: who is signed in now, and sign-ins under
// way, stay as they are (sessions of people the backup does not have, or
// has under another address, end).
var backupSkip = map[string]bool{"sessions": true, "email_codes": true, "two_step_pending": true, "signups": true}

type Backup struct {
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	Size int64     `json:"size"`
	At   time.Time `json:"at"`
}

// backupMu keeps two backups or restores from running at once.
var backupMu sync.Mutex

func (s *Store) backupDir() string { return filepath.Join(s.dir, backupDirName) }

// Backups lists the backups, newest first.
func (s *Store) Backups() ([]Backup, error) {
	entries, err := os.ReadDir(s.backupDir())
	if errors.Is(err, os.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range entries {
		m := backupName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		at, err := time.ParseInLocation("20060102-150405", m[1], time.Local)
		if err != nil {
			continue
		}
		out = append(out, Backup{Name: e.Name(), Kind: m[2], Size: info.Size(), At: at})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].At.After(out[j].At) || (out[i].At.Equal(out[j].At) && out[i].Name > out[j].Name)
	})
	return out, nil
}

// MakeBackup copies the database into the backups folder.
func (s *Store) MakeBackup(ctx context.Context, kind string) (Backup, error) {
	backupMu.Lock()
	defer backupMu.Unlock()
	return s.makeBackup(ctx, kind)
}

func (s *Store) makeBackup(ctx context.Context, kind string) (Backup, error) {
	if err := os.MkdirAll(s.backupDir(), 0o700); err != nil {
		return Backup{}, err
	}
	now := time.Now()
	name := fmt.Sprintf("badgarr-%s-%s.db", now.Format("20060102-150405"), kind)
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(s.backupDir(), name)); errors.Is(err, os.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("badgarr-%s-%d-%s.db", now.Format("20060102-150405"), i, kind)
	}
	final := filepath.Join(s.backupDir(), name)
	part := final + ".part"
	_ = os.Remove(part)
	// VACUUM INTO writes a consistent, compact copy while BadgARR runs.
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, part); err != nil {
		_ = os.Remove(part)
		return Backup{}, fmt.Errorf("copying the database: %w", err)
	}
	if err := os.Chmod(part, 0o600); err != nil {
		_ = os.Remove(part)
		return Backup{}, err
	}
	if err := os.Rename(part, final); err != nil {
		_ = os.Remove(part)
		return Backup{}, err
	}
	info, err := os.Stat(final)
	if err != nil {
		return Backup{}, err
	}
	return Backup{Name: name, Kind: kind, Size: info.Size(), At: now}, nil
}

// PruneBackups keeps the newest keep nightly copies; manual and safety
// copies stay until someone deletes them.
func (s *Store) PruneBackups(keep int) {
	list, err := s.Backups()
	if err != nil {
		return
	}
	n := 0
	for _, b := range list {
		if b.Kind != "auto" {
			continue
		}
		if n++; n > keep {
			_ = os.Remove(filepath.Join(s.backupDir(), b.Name))
		}
	}
}

// backupPath is the file for a name from a request, or "" for a name
// that is not a backup's: a name never reaches outside the folder.
func (s *Store) backupPath(name string) string {
	if !backupName.MatchString(name) {
		return ""
	}
	p := filepath.Join(s.backupDir(), name)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func (a *App) backupKeep(ctx context.Context) int {
	v, _ := a.store.AppSetting(ctx, backupKeepKey)
	if n, err := strconv.Atoi(v); err == nil && backupKeepChoices[n] {
		return n
	}
	return backupKeepDef
}

func (a *App) backupsNightly(ctx context.Context) bool {
	v, _ := a.store.AppSetting(ctx, backupNightly)
	return v != "off"
}

// nightlyDue says whether the nightly copy should be made now: from 03:00
// when the last one is a day old, at once when there is none, or when the
// last one is two days old (BADGARR was off at night).
func nightlyDue(list []Backup, now time.Time) bool {
	var last time.Time
	for _, b := range list {
		if b.Kind == "auto" {
			last = b.At
			break
		}
	}
	if last.IsZero() {
		return true
	}
	age := now.Sub(last)
	return age >= 48*time.Hour || (age >= 20*time.Hour && now.Hour() >= backupHour)
}

// watchBackups makes the nightly copy, checking every 15 minutes.
func (a *App) watchBackups(ctx context.Context) {
	check := func() {
		if !a.backupsNightly(ctx) {
			return
		}
		list, err := a.store.Backups()
		if err != nil || !nightlyDue(list, time.Now()) {
			return
		}
		b, err := a.store.MakeBackup(ctx, "auto")
		if err != nil {
			slog.Error("nightly backup", "err", err)
			return
		}
		a.store.PruneBackups(a.backupKeep(ctx))
		slog.Info("backup made", "file", b.Name, "size", b.Size)
	}
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	// A minute after starting, so the first start is not slowed down.
	first := time.NewTimer(time.Minute)
	defer first.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
			check()
		case <-t.C:
			check()
		}
	}
}

// ---------- restoring

var sqliteHeader = []byte("SQLite format 3\x00")

// checkBackupFile opens a copy of a backup, makes sure it is a sound
// BadgARR database, and brings it to this version's tables and columns.
func checkBackupFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	head := make([]byte, len(sqliteHeader))
	_, err = io.ReadFull(f, head)
	f.Close()
	if err != nil || !bytes.Equal(head, sqliteHeader) {
		return errors.New("that file is not a BadgARR backup (not an SQLite database)")
	}
	// trusted_schema off: views and triggers in the file run no functions.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=trusted_schema(0)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var ok string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&ok); err != nil || ok != "ok" {
		return errors.New("that backup is damaged (the database's integrity check failed)")
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('users', 'favorites')`).Scan(&n); err != nil || n != 2 {
		return errors.New("that file is not a BadgARR backup (it has no BadgARR accounts)")
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin = 1`).Scan(&n); err != nil || n == 0 {
		return errors.New("that backup has no admin account, so nobody could manage BadgARR after restoring it")
	}
	return prepare(db)
}

// tableColumns lists a table's columns in schema ("main" or "bak").
func tableColumns(ctx context.Context, conn *sql.Conn, schemaName, table string) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT name FROM pragma_table_info(?, ?)`, table, schemaName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// restoreFrom replaces the data with a checked backup's (see
// checkBackupFile), in one transaction: every table but backupSkip is
// emptied and filled from the backup. Sessions stay only for people the
// backup has under the same account and address.
func (s *Store) restoreFrom(ctx context.Context, path string) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Cleanup runs even when the request is cancelled.
	cleanup := context.WithoutCancel(ctx)
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer conn.ExecContext(cleanup, `PRAGMA foreign_keys = ON`)
	// The backup's own views and triggers run no functions.
	if _, err := conn.ExecContext(ctx, `PRAGMA trusted_schema = OFF`); err != nil {
		return err
	}
	defer conn.ExecContext(cleanup, `PRAGMA trusted_schema = ON`)
	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS bak`, path); err != nil {
		return fmt.Errorf("opening the backup: %w", err)
	}
	defer conn.ExecContext(cleanup, `DETACH DATABASE bak`)
	var tables []string
	rows, err := conn.QueryContext(ctx, `SELECT name FROM main.sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return err
		}
		tables = append(tables, t)
	}
	rows.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			conn.ExecContext(cleanup, `ROLLBACK`)
		}
	}()
	// Who each session belongs to now, to keep it only where the backup
	// has the same person.
	if _, err := conn.ExecContext(ctx, `CREATE TEMP TABLE keep_sessions AS SELECT s.token_hash AS token_hash, s.user_id AS user_id, u.email AS email FROM main.sessions s JOIN main.users u ON u.id = s.user_id`); err != nil {
		return err
	}
	for _, t := range tables {
		if backupSkip[t] {
			continue
		}
		mine, err := tableColumns(ctx, conn, "main", t)
		if err != nil {
			return err
		}
		theirs, err := tableColumns(ctx, conn, "bak", t)
		if err != nil {
			return err
		}
		var cols []string
		for _, c := range mine {
			if slices.Contains(theirs, c) {
				cols = append(cols, quoteIdent(c))
			}
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM main.`+quoteIdent(t)); err != nil { // NOSONAR: a table of BadgARR's own database, quoted
			return fmt.Errorf("emptying %s: %w", t, err)
		}
		if len(cols) == 0 {
			continue
		}
		list := strings.Join(cols, ", ")
		if _, err := conn.ExecContext(ctx, `INSERT INTO main.`+quoteIdent(t)+` (`+list+`) SELECT `+list+` FROM bak.`+quoteIdent(t)); err != nil { // NOSONAR: BadgARR's own table and column names, quoted
			return fmt.Errorf("restoring %s: %w", t, err)
		}
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM main.sessions WHERE NOT EXISTS (
		SELECT 1 FROM temp.keep_sessions k JOIN main.users u ON u.id = k.user_id AND u.email = k.email
		WHERE k.token_hash = sessions.token_hash)`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM main.two_step_pending`); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `DROP TABLE temp.keep_sessions`); err != nil {
		return err
	}
	var bad int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&bad); err != nil {
		return err
	}
	if bad > 0 {
		return fmt.Errorf("the backup's data does not fit together (%d broken references)", bad)
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return err
	}
	done = true
	return nil
}

// Restore checks the backup at path (a copy BadgARR may change), saves a
// safety copy of the data as it is, then restores the backup.
func (s *Store) Restore(ctx context.Context, path string) (Backup, error) {
	backupMu.Lock()
	defer backupMu.Unlock()
	if err := checkBackupFile(path); err != nil {
		return Backup{}, err
	}
	safety, err := s.makeBackup(ctx, "safety")
	if err != nil {
		return Backup{}, fmt.Errorf("saving a safety copy first: %w", err)
	}
	if err := s.restoreFrom(ctx, path); err != nil {
		return safety, err
	}
	return safety, nil
}

// stageCopy copies src (or the request body) to a new file in the data
// folder, for checking and restoring without touching the original.
func (s *Store) stageCopy(src io.Reader, limit int64) (string, error) {
	f, err := os.CreateTemp(s.dir, ".restore-*.db")
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(src, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = fmt.Errorf("that file is larger than %d MB", limit>>20)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func removeStaged(path string) {
	for _, p := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		_ = os.Remove(p)
	}
}

// ---------- handlers (admins only)

func onlyAdmin(w http.ResponseWriter, u *User, what string) bool {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, errors.New("only an admin can "+what))
		return false
	}
	return true
}

// GET /api/backups
func (a *App) listBackups(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "see backups") {
		return
	}
	list, err := a.store.Backups()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backups": list, "nightly": a.backupsNightly(r.Context()), "keep": a.backupKeep(r.Context()),
		"folder": filepath.Join(a.cfg.DataDir, backupDirName),
	})
}

// POST /api/backups: make one now.
func (a *App) makeBackup(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "make backups") {
		return
	}
	b, err := a.store.MakeBackup(r.Context(), "manual")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	slog.Info("backup made", "file", b.Name, "size", b.Size, "by", u.ID)
	writeJSON(w, http.StatusOK, b)
}

// PUT /api/backups/settings {nightly, keep}
func (a *App) setBackupSettings(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "change backups") {
		return
	}
	var body struct {
		Nightly bool `json:"nightly"`
		Keep    int  `json:"keep"`
	}
	if err := readJSON(r, &body); err != nil || !backupKeepChoices[body.Keep] {
		writeError(w, http.StatusUnprocessableEntity, errors.New("keep 3, 7, 14 or 30 nightly backups"))
		return
	}
	nightly := "on"
	if !body.Nightly {
		nightly = "off"
	}
	ctx := r.Context()
	if err := a.store.SetAppSetting(ctx, backupNightly, nightly); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if err := a.store.SetAppSetting(ctx, backupKeepKey, strconv.Itoa(body.Keep)); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.store.PruneBackups(body.Keep)
	writeJSON(w, http.StatusOK, map[string]string{"message": "Saved."})
}

// GET /api/backups/{name}: download.
func (a *App) downloadBackup(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "download backups") {
		return
	}
	p := a.store.backupPath(r.PathValue("name"))
	if p == "" {
		writeError(w, http.StatusNotFound, errors.New("no such backup"))
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(restoreTime))
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(p)+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, p)
}

// DELETE /api/backups/{name}
func (a *App) deleteBackup(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "delete backups") {
		return
	}
	p := a.store.backupPath(r.PathValue("name"))
	if p == "" {
		writeError(w, http.StatusNotFound, errors.New("no such backup"))
		return
	}
	if err := os.Remove(p); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Deleted."})
}

// POST /api/backups/{name}/restore, or POST /api/backups/restore with the
// file as the body (an upload).
func (a *App) restoreBackup(w http.ResponseWriter, r *http.Request, u *User) {
	if !onlyAdmin(w, u, "restore backups") {
		return
	}
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(restoreTime))
	_ = rc.SetWriteDeadline(time.Now().Add(restoreTime))
	var src io.Reader
	from := "an uploaded file"
	if name := r.PathValue("name"); name != "" {
		p := a.store.backupPath(name)
		if p == "" {
			writeError(w, http.StatusNotFound, errors.New("no such backup"))
			return
		}
		f, err := os.Open(p)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		defer f.Close()
		src, from = f, name
	} else {
		src = r.Body
	}
	staged, err := a.store.stageCopy(src, maxRestoreBytes)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	defer removeStaged(staged)
	ctx := context.WithoutCancel(r.Context()) // once started, a restore finishes
	safety, err := a.store.Restore(ctx, staged)
	if err != nil {
		slog.Error("restore", "from", from, "err", err)
		msg := err.Error()
		if safety.Name != "" {
			msg += " Nothing was changed; a safety copy was saved as " + safety.Name + "."
		}
		writeError(w, http.StatusUnprocessableEntity, errors.New(msg))
		return
	}
	a.providerStatus.Clear()
	// The settings saved on the website are the backup's now.
	if err := a.siteChanged(ctx); err != nil {
		slog.Error("silo proxy", "err", err)
	}
	slog.Warn("backup restored", "from", from, "safety", safety.Name, "by", u.ID)
	_, err = a.store.UserByID(ctx, u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"message":  "Restored. The data as it was before is saved as " + safety.Name + ".",
		"safety":   safety.Name,
		"signedIn": err == nil && a.currentUser(r) != nil,
	})
}
