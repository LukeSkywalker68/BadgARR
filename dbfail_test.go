package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// When the database cannot be read or written, each request answers with
// an error (500, or what the page expects) instead of a wrong answer or a
// crash. One table is broken at a time, after signing in.
func TestDatabaseFailures(t *testing.T) {
	for _, tc := range []struct {
		drop, method, path, body string
		sync                     bool // path follows the server's sync link
		want                     int
	}{
		{"alert_channels", "GET", "/api/alerts", "", false, 500},
		{"alert_prefs", "GET", "/api/alerts", "", false, 500},
		{"alert_prefs", "PUT", "/api/alerts/prefs", `{"quietMinutes":10}`, false, 500},
		{"alert_channels", "POST", "/api/alerts/channels/1/test", "", false, 500},
		{"alert_channels", "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"https://hook.example"}}`, false, 409},
		{"two_step", "GET", "/api/account/two-step", "", false, 500},
		{"two_step", "POST", "/api/account/two-step/enable", `{"code":"123456"}`, false, 500},
		{"passwords", "GET", "/api/account/password", "", false, 500},
		{"passwords", "PUT", "/api/account/password", `{"password":"a long passphrase"}`, false, 500},
		{"server_library", "GET", "/api/library", "", false, 500},
		{"server_samples", "POST", "/samples", `{"items":[]}`, true, 500},
		{"server_library", "POST", "/samples", `{"items":[],"library":{"studio":[{"key":"A24","count":1}]}}`, true, 500},
		{"server_style", "POST", "/samples", `{"items":[],"style":{"preset":"pill"}}`, true, 500},
		{"server_style", "GET", "/api/posters", "", false, 500},
		{"server_logs", "GET", "/api/logs", "", false, 500},
		{"server_logs", "POST", "/logs", `{"entries":[{"level":"info","msg":"x"}]}`, true, 500},
		{"server_logs", "POST", "/api/logs/bundle", `{"browser":[]}`, false, 500},
		{"pairings", "POST", "/pair/start", `{"name":"Den","plugin":"0.9.23"}`, false, 500},
		{"pairings", "POST", "/pair/poll", `{"deviceCode":"bgp_x"}`, false, 500},
		{"app_settings", "PUT", "/api/backups/settings", `{"nightly":true,"keep":7}`, false, 500},
		{"app_settings", "PUT", "/api/connections/mdblist", `{"key":"abc"}`, false, 500},
		{"rating_icons", "GET", "/api/rating-icons", "", false, 500},
		{"favorites", "GET", "/api/favorites", "", false, 500},
		{"profiles", "GET", "/api/profiles", "", false, 500},
		{"server_samples", "GET", "/api/posters", "", false, 500},
		{"servers", "GET", "/api/servers", "", false, 500},
		{"servers", "PUT", "/api/servers/1/controls", `{"paused":true}`, false, 500},
		{"two_step", "POST", "/api/account/two-step/disable", `{"code":"123456"}`, false, 500},
		{"two_step", "POST", "/api/account/two-step/recovery", `{"code":"123456"}`, false, 500},
		{"server_alerts", "GET", "/api/servers", "", false, 200},
		{"server_logs", "PUT", "/api/logs/settings", `{"keepDays":7}`, false, 200},
		{"app_settings", "PUT", "/api/logs/settings", `{"keepDays":7}`, false, 500},
		{"app_settings", "GET", "/api/backups", "", false, 200},
		{"rating_icons", "PUT", "/api/rating-icons", `{"icons":{"scale":2,"posters":false}}`, false, 500},
		{"rating_icons", "POST", "/api/rating-icons/addon", "", false, 500},
		{"passwords", "POST", "/api/account/password/remove", `{"current":"x"}`, false, 500},
		{"recovery_codes", "POST", "/api/account/two-step/disable", `{"code":"abcd-efgh"}`, false, 422},
	} {
		t.Run(tc.drop+" "+tc.method+" "+tc.path, func(t *testing.T) {
			h := newHarness(t)
			c := newClient()
			h.signIn(c, "owner@x.test")
			h.app.store.db.Exec(`INSERT INTO alert_channels (user_id, kind, config, created_at) VALUES (1, 'webhook', '{"url":"https://hook.example"}', 1)`)
			_, srv := h.do(c, "POST", "/api/servers", `{"name":"Den"}`, true)
			link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
			if _, err := h.app.store.db.Exec(`DROP TABLE ` + tc.drop); err != nil {
				t.Fatal(err)
			}
			if tc.sync {
				resp, err := http.Post(link+tc.path, "application/json", strings.NewReader(tc.body))
				if err != nil {
					t.Fatal(err)
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != tc.want {
					t.Errorf("%d, want %d", resp.StatusCode, tc.want)
				}
				return
			}
			st, out := h.do(c, tc.method, tc.path, tc.body, true)
			if st != tc.want {
				t.Errorf("%d %v, want %d", st, out, tc.want)
			}
			// A 500 answer never shows the database's words.
			if msg, _ := out["error"].(string); st == 500 && (strings.Contains(msg, "SQL") || strings.Contains(msg, "no such table")) {
				t.Errorf("the answer shows the database's error: %q", msg)
			}
		})
	}
}

// Adding a favorite: a database failure answers 500 without the
// database's words; the limit of favorites stays a plain refusal.
func TestFavoriteFailures(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	for i := 0; i < maxFavorites; i++ {
		h.app.store.db.Exec(`INSERT INTO favorites (user_id, pack, created_at) VALUES (1, ?, 1)`, "https://example.com/"+strconv.Itoa(i)+".json")
	}
	if st, out := h.do(c, "POST", "/api/favorites", `{"pack":"https://example.com/one-more.json","on":true}`, true); st != 400 || out["error"] != "at most 1000 favorites" {
		t.Errorf("over the limit: %d %v", st, out)
	}
	h.app.store.db.Exec(`DROP TABLE favorites`)
	st, out := h.do(c, "POST", "/api/favorites", `{"pack":"https://example.com/a.json","on":true}`, true)
	if msg := out["error"].(string); st != 500 || strings.Contains(msg, "SQL") || strings.Contains(msg, "table") || !strings.Contains(msg, "could not save the favorite") {
		t.Errorf("database failure: %d %v", st, out)
	}
}

// Saving a profile: a database failure answers 500 in plain words, never
// "you have 50 profiles"; having 50 still says so.
func TestProfileSaveFailures(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	for i := 0; i < maxProfiles; i++ {
		h.app.store.db.Exec(`INSERT INTO profiles (user_id, name, pack_url, pack_name, data, updated_at, created_at) VALUES (1, ?, '', '', '{}', 1, 1)`, "P"+strconv.Itoa(i))
	}
	body := `{"name":"One more","data":{"assignments":[]}}`
	if st, out := h.do(c, "POST", "/api/profiles", body, true); st != 409 || !strings.Contains(out["error"].(string), "you have 50 profiles") {
		t.Errorf("at the limit: %d %v", st, out)
	}
	h.app.store.db.Exec(`DROP TABLE profiles`)
	for _, path := range []string{"/api/profiles", "/api/profiles/1"} {
		method := "POST"
		if path != "/api/profiles" {
			method = "PUT"
		}
		st, out := h.do(c, method, path, body, true)
		if msg, _ := out["error"].(string); st != 500 || strings.Contains(msg, "SQL") || strings.Contains(msg, "50 profiles") || !strings.Contains(msg, "could not save the profile") {
			t.Errorf("%s %s with the database failing: %d %v", method, path, st, out)
		}
	}
}

// Sending a sign-in code: a database failure answers 500 in plain words,
// never "sent several times"; too many codes still says so.
func TestEmailCodeFailures(t *testing.T) {
	h := newHarness(t)
	h.app.ipLimit = newRateLimiter(1000, time.Minute)
	for i := 0; i < codesPerWindow; i++ {
		if st, _ := h.do(newClient(), "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true); st != 200 {
			t.Fatalf("code %d: %d", i+1, st)
		}
	}
	if st, out := h.do(newClient(), "POST", "/auth/email/start", `{"email":"owner@x.test"}`, true); st != 429 || !strings.Contains(out["error"].(string), "sent several times") {
		t.Errorf("one code too many: %d %v", st, out)
	}
	h.app.store.db.Exec(`DROP TABLE email_codes`)
	for _, email := range []string{"friend@x.test", "nobody@x.test"} {
		st, out := h.do(newClient(), "POST", "/auth/email/start", `{"email":"`+email+`"}`, true)
		if msg, _ := out["error"].(string); st != 500 || strings.Contains(msg, "SQL") || strings.Contains(msg, "several times") || !strings.Contains(msg, "could not send a sign-in code") {
			t.Errorf("%s with the database failing: %d %v", email, st, out)
		}
	}
}

// Removing a server or making its new link: a database failure answers 500
// in plain words, never "no such server"; an unknown server still is one.
func TestServerChangeFailures(t *testing.T) {
	for _, tc := range []struct {
		drop, method, path, want string
	}{
		{"servers", "DELETE", "/api/servers/1", "could not remove the server"},
		{"servers", "POST", "/api/servers/1/link", "could not make a new link for the server"},
		{"pairings", "POST", "/api/servers/1/link", "could not make a new link for the server"},
	} {
		h := newHarness(t)
		c := newClient()
		h.signIn(c, "owner@x.test")
		h.do(c, "POST", "/api/servers", `{"name":"Den"}`, true)
		for _, missing := range []string{"/api/servers/99", "/api/servers/99/link"} {
			method := "DELETE"
			if strings.HasSuffix(missing, "/link") {
				method = "POST"
			}
			if st, out := h.do(c, method, missing, "", true); st != 404 || out["error"] != "no such server" {
				t.Errorf("%s %s: %d %v", method, missing, st, out)
			}
		}
		h.app.store.db.Exec(`DROP TABLE ` + tc.drop)
		st, out := h.do(c, tc.method, tc.path, "", true)
		if msg, _ := out["error"].(string); st != 500 || strings.Contains(msg, "SQL") || strings.Contains(msg, "no such server") || !strings.Contains(msg, tc.want) {
			t.Errorf("%s %s without %s: %d %v", tc.method, tc.path, tc.drop, st, out)
		}
	}
}

// A 500 answer shows a plain message unless its words were written for the
// page; other answers show theirs. The log names the request without the
// secrets its address may hold.
func TestWriteErrorPlain(t *testing.T) {
	answer := func(status int, err error) string {
		w := httptest.NewRecorder()
		writeError(&requestWriter{ResponseWriter: w, req: "GET /api/x"}, status, err)
		var out map[string]string
		json.NewDecoder(w.Body).Decode(&out)
		if w.Code != status {
			t.Errorf("status %d, want %d", w.Code, status)
		}
		return out["error"]
	}
	if got := answer(500, errors.New("SQL logic error: no such table: x")); got != errSomethingWrong.Error() {
		t.Errorf("raw 500: %q", got)
	}
	if got := answer(500, fmt.Errorf("saving: %w", plainError("BadgARR could not save it"))); got != "saving: BadgARR could not save it" {
		t.Errorf("a 500 written for the page: %q", got)
	}
	if got := answer(404, errors.New("no such server")); got != "no such server" {
		t.Errorf("404: %q", got)
	}
	for path, want := range map[string]string{
		"/sync/bgr_abcdefghijklmnop/report":    "POST /sync/…/report",
		"/rating-icons/bri_abc.user.js":        "POST /rating-icons/…",
		"/api/servers/3/link":                  "POST /api/servers/3/link",
		"/x/" + strings.Repeat("a", 30) + "/y": "POST /x/…/y",
	} {
		if got := requestLabel(httptest.NewRequest("POST", path, nil)); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
