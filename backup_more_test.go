package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Only an admin manages backups; unknown names are not found.
func TestBackupsAdminOnly(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	// No backups folder yet: an empty list.
	if st, out := h.do(owner, "GET", "/api/backups", "", false); st != 200 || len(out["backups"].([]any)) != 0 {
		t.Fatalf("empty list: %d %v", st, out)
	}
	_, made := h.do(owner, "POST", "/api/backups", "", true)
	name := fmt.Sprint(made["name"])
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/api/backups", ""},
		{"PUT", "/api/backups/settings", `{"nightly":true,"keep":7}`},
		{"GET", "/api/backups/" + name, ""},
		{"DELETE", "/api/backups/" + name, ""},
		{"POST", "/api/backups/" + name + "/restore", ""},
	} {
		if st, _ := h.do(friend, c.method, c.path, c.body, true); st != 403 {
			t.Errorf("member %s %s: %d", c.method, c.path, st)
		}
	}
	missing := "badgarr-20200101-000000-manual.db"
	if st, _ := h.do(owner, "DELETE", "/api/backups/"+missing, "", true); st != 404 {
		t.Errorf("delete a missing backup: %d", st)
	}
	if st, _ := h.do(owner, "POST", "/api/backups/"+missing+"/restore", "", true); st != 404 {
		t.Errorf("restore a missing backup: %d", st)
	}
	// Files in the folder that are no backup, or no real date, are left out.
	dir := h.app.store.backupDir()
	os.Mkdir(filepath.Join(dir, "badgarr-20200102-000000-manual.db"), 0o700)
	os.WriteFile(filepath.Join(dir, "badgarr-20201340-000000-manual.db"), []byte("x"), 0o600)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600)
	list, err := h.app.store.Backups()
	if err != nil || len(list) != 1 || list[0].Name != name {
		t.Errorf("list with other files: %v %v", err, list)
	}
}

// Uploads that are no BadgARR backup, have no admin, or whose data does not
// fit together are refused, the last after a safety copy.
func TestRestoreRefusals(t *testing.T) {
	h := newHarness(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	_, made := h.do(owner, "POST", "/api/backups", "", true)
	good, err := os.ReadFile(filepath.Join(h.app.store.backupDir(), fmt.Sprint(made["name"])))
	if err != nil {
		t.Fatal(err)
	}
	edit := func(stmts ...string) []byte {
		t.Helper()
		p := filepath.Join(t.TempDir(), "b.db")
		if err := os.WriteFile(p, good, 0o600); err != nil {
			t.Fatal(err)
		}
		db, err := sql.Open("sqlite", "file:"+p)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range stmts {
			if _, err := db.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		db.Close()
		b, _ := os.ReadFile(p)
		return b
	}
	// Another SQLite database.
	other := filepath.Join(t.TempDir(), "other.db")
	db, _ := sql.Open("sqlite", "file:"+other)
	db.Exec(`CREATE TABLE notes (x TEXT)`)
	db.Close()
	data, _ := os.ReadFile(other)
	if st, out := h.upload(owner, data); st != 422 || !strings.Contains(fmt.Sprint(out["error"]), "no BadgARR accounts") {
		t.Errorf("another database: %d %v", st, out)
	}
	if st, out := h.upload(owner, edit(`UPDATE users SET is_admin = 0`)); st != 422 || !strings.Contains(fmt.Sprint(out["error"]), "no admin account") {
		t.Errorf("no admin: %d %v", st, out)
	}
	broken := edit(`PRAGMA foreign_keys = OFF`, `INSERT INTO favorites (user_id, pack, created_at) VALUES (999, 'https://example.com/x.json', 1)`)
	st, out := h.upload(owner, broken)
	if msg := fmt.Sprint(out["error"]); st != 422 || !strings.Contains(msg, "does not fit together") || !strings.Contains(msg, "a safety copy was saved as") {
		t.Errorf("broken references: %d %v", st, out)
	}
	if h.me(owner) == nil {
		t.Error("a refused restore signed the admin out")
	}
	// A file over the limit is not staged.
	if _, err := h.app.store.stageCopy(strings.NewReader("12345"), 3); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("over the limit: %v", err)
	}
}

// The nightly copy's parts: on by default and off when turned off, the
// number kept, and pruning the oldest; the watch stops with its context.
func TestNightlyBackupParts(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if !h.app.backupsNightly(ctx) || h.app.backupKeep(ctx) != backupKeepDef {
		t.Fatalf("defaults: nightly %v, keep %d", h.app.backupsNightly(ctx), h.app.backupKeep(ctx))
	}
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	if st, _ := h.do(owner, "PUT", "/api/backups/settings", `{"nightly":false,"keep":3}`, true); st != 200 {
		t.Fatalf("settings: %d", st)
	}
	if h.app.backupsNightly(ctx) || h.app.backupKeep(ctx) != 3 {
		t.Errorf("after settings: nightly %v, keep %d", h.app.backupsNightly(ctx), h.app.backupKeep(ctx))
	}
	// A kept number no longer offered falls back to the default.
	h.app.store.SetAppSetting(ctx, backupKeepKey, "4")
	if h.app.backupKeep(ctx) != backupKeepDef {
		t.Errorf("an old kept number: %d", h.app.backupKeep(ctx))
	}
	for i := 0; i < 4; i++ {
		b, err := h.app.store.MakeBackup(ctx, "auto")
		if err != nil {
			t.Fatal(err)
		}
		// One second apart, as their names have seconds.
		old := filepath.Join(h.app.store.backupDir(), b.Name)
		at := time.Now().Add(-time.Duration(i+1) * time.Hour)
		os.Rename(old, filepath.Join(h.app.store.backupDir(), "badgarr-"+at.Format("20060102-150405")+"-auto.db"))
	}
	h.app.store.PruneBackups(2)
	if list, _ := h.app.store.Backups(); len(list) != 2 {
		t.Errorf("after pruning to 2: %d", len(list))
	}
	stopped := make(chan struct{})
	cctx, cancel := context.WithCancel(ctx)
	go func() { h.app.watchBackups(cctx); close(stopped) }()
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("watchBackups did not stop")
	}
}
