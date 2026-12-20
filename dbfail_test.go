package main

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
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
			if st, out := h.do(c, tc.method, tc.path, tc.body, true); st != tc.want {
				t.Errorf("%d %v, want %d", st, out, tc.want)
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
