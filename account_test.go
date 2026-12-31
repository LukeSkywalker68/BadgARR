package main

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Settings › Security: the signed-in browsers, signing one out, and
// signing out everywhere else.
func TestSessions(t *testing.T) {
	h := newHarness(t)
	laptop, phone := newClient(), newClient()
	h.signIn(laptop, "owner@x.test")
	h.signIn(phone, "owner@x.test")
	st, got := h.do(laptop, "GET", "/api/sessions", "", false)
	list := got["sessions"].([]any)
	if st != 200 || len(list) != 2 || list[0].(map[string]any)["current"] != true || list[1].(map[string]any)["current"] != false {
		t.Fatalf("sessions: %d %v", st, got)
	}
	mine, other := list[0].(map[string]any)["id"].(string), list[1].(map[string]any)["id"].(string)
	if len(other) != sessionIDLen {
		t.Errorf("session id %q", other)
	}
	if st, _ := h.do(laptop, "DELETE", "/api/sessions/"+mine, "", true); st != 409 {
		t.Errorf("signing this browser out from the list: %d", st)
	}
	if st, _ := h.do(laptop, "DELETE", "/api/sessions/"+other, "", true); st != 200 {
		t.Fatalf("sign the phone out: %d", st)
	}
	if _, me := h.do(phone, "GET", "/api/me", "", false); me["user"] != nil {
		t.Errorf("the phone is still signed in: %v", me["user"])
	}
	// Someone else cannot end this user's sessions.
	stranger := newClient()
	h.signIn(stranger, "friend@x.test")
	if st, _ := h.do(stranger, "DELETE", "/api/sessions/"+mine, "", true); st != 404 {
		t.Errorf("someone else ended a session: %d", st)
	}
	h.signIn(phone, "owner@x.test")
	if _, got := h.do(laptop, "POST", "/api/sessions/others/sign-out", "", true); got["message"] != "Signed out 1 other browser." {
		t.Errorf("sign out others: %v", got)
	}
	if _, me := h.do(laptop, "GET", "/api/me", "", false); me["user"] == nil {
		t.Error("this browser was signed out too")
	}
}

func TestBrowserName(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36":       "Chrome on macOS",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605": "Safari on iPhone",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36 Edg/131.0":   "Edge on Windows",
		"Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                  "Firefox on Linux",
		"": "A browser",
	} {
		if got := browserName(ua); got != want {
			t.Errorf("browserName(%q) = %q, want %q", ua, got, want)
		}
	}
}

// A database from before sessions noted their browser gets the columns.
func TestMigrateOldSessions(t *testing.T) {
	dir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "badgarr.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE users (id INTEGER PRIMARY KEY, email TEXT NOT NULL UNIQUE, name TEXT NOT NULL DEFAULT '', avatar TEXT NOT NULL DEFAULT '', is_admin INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
		CREATE TABLE sessions (token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, expires_at INTEGER NOT NULL, created_at INTEGER NOT NULL);
		INSERT INTO users (id, email, created_at) VALUES (1, 'a@x.test', 1);
		INSERT INTO sessions VALUES ('old', 1, 9999999999, 1);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err := s.Sessions(t.Context(), 1)
	if err != nil || len(list) != 1 || list[0].Browser != "A browser" || !list[0].LastSeen.Equal(time.Unix(1, 0).UTC()) {
		t.Fatalf("old session after the migration: %v %+v", err, list)
	}
}

// How long log lines are kept (admins), and the support bundle.
func TestLogKeepAndBundle(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test") // the first account is the admin
	h.signIn(friend, "friend@x.test")
	if st, _ := h.do(friend, "PUT", "/api/logs/settings", `{"keepDays":7}`, true); st != 403 {
		t.Errorf("a member set log keeping: %d", st)
	}
	if st, _ := h.do(owner, "PUT", "/api/logs/settings", `{"keepDays":5}`, true); st != 422 {
		t.Errorf("5 days accepted: %d", st)
	}
	if st, _ := h.do(owner, "PUT", "/api/logs/settings", `{"keepDays":7}`, true); st != 200 {
		t.Fatalf("keep 7 days: %d", st)
	}
	_, srv := h.do(owner, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	old := time.Now().AddDate(0, 0, -10).UTC().Format(time.RFC3339)
	body := `{"entries":[{"time":"` + old + `","level":"info","msg":"ten days ago"},
	  {"level":"error","msg":"cannot reach Silo at http://192.168.1.20:8080/api and silo.example.com via https://silo.example.com/x"}]}`
	resp, err := http.Post(link+"/logs", "application/json", strings.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("logs: %v %v", err, resp)
	}
	resp.Body.Close()
	_, got := h.do(owner, "GET", "/api/logs", "", false)
	entries := got["servers"].([]any)[0].(map[string]any)["entries"].([]any)
	if got["keepDays"] != float64(7) || len(entries) != 1 {
		t.Errorf("kept lines: %v %v", got["keepDays"], entries)
	}

	req, _ := http.NewRequest("POST", h.srv.URL+"/api/logs/bundle", strings.NewReader(`{"browser":[{"time":"t","method":"PUT","path":"/api/profiles/3","status":0,"note":"No answer from https://badgarr.example.com"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Badgarr", "1")
	resp, err = owner.Do(req)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("bundle: %v %v", err, resp)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}
	for _, name := range []string{"README.txt", "about.json", "servers.json", "profiles.json", "logs.txt", "browser.json"} {
		if _, ok := files[name]; !ok {
			t.Errorf("the bundle lacks %s", name)
		}
	}
	all := strings.Join([]string{files["logs.txt"], files["servers.json"], files["browser.json"], files["about.json"]}, "\n")
	for _, secret := range []string{"192.168.1.20", "https://silo.example.com", "badgarr.example.com", "Den", "bgr_", "owner@"} {
		if strings.Contains(all, secret) {
			t.Errorf("the bundle shows %q", secret)
		}
	}
	if !strings.Contains(files["logs.txt"], "cannot reach Silo at http://…/api") || !strings.Contains(files["servers.json"], "Silo server 1") || strings.Contains(files["logs.txt"], "ten days ago") {
		t.Errorf("bundle logs: %s\nservers: %s", files["logs.txt"], files["servers.json"])
	}
	var about map[string]any
	if json.Unmarshal([]byte(files["about.json"]), &about) != nil || about["role"] != "admin" {
		t.Errorf("about: %s", files["about.json"])
	}
}

// A username: set on Settings › Account, unique whatever the case, and
// signs in like the email (the code goes to the account's email).
func TestUsername(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	if st, got := h.do(owner, "PUT", "/api/account", `{"name":"  Luke   S ","username":"Luke_68"}`, true); st != 200 || got["user"].(map[string]any)["username"] != "Luke_68" || got["user"].(map[string]any)["name"] != "Luke S" {
		t.Fatalf("set username: %d %v", st, got)
	}
	if st, _ := h.do(friend, "PUT", "/api/account", `{"username":"luke_68"}`, true); st != 409 {
		t.Errorf("a taken username (other case): %d", st)
	}
	for _, bad := range []string{"ab", "-luke", "has space", "way_too_long_for_a_username_here"} {
		if st, _ := h.do(friend, "PUT", "/api/account", `{"username":"`+bad+`"}`, true); st != 422 {
			t.Errorf("username %q: %d", bad, st)
		}
	}
	if _, me := h.do(owner, "GET", "/api/me", "", false); me["user"].(map[string]any)["username"] != "Luke_68" {
		t.Errorf("me: %v", me["user"])
	}
	// Sign in on a new browser by username, any case.
	fresh := newClient()
	delete(h.mail.sent, "owner@x.test")
	if st, got := h.do(fresh, "POST", "/auth/email/start", `{"email":"LUKE_68"}`, true); st != 200 || !strings.Contains(got["message"].(string), "username") {
		t.Fatalf("start by username: %d %v", st, got)
	}
	code := h.mail.code("owner@x.test")
	if code == "" {
		t.Fatal("no code went to the account's email")
	}
	if st, _ := h.do(fresh, "POST", "/auth/email/verify", `{"email":"luke_68","code":"`+code+`"}`, true); st != 200 {
		t.Fatalf("verify by username: %d", st)
	}
	if _, me := h.do(fresh, "GET", "/api/me", "", false); me["user"] == nil || me["user"].(map[string]any)["email"] != "owner@x.test" {
		t.Errorf("signed in as: %v", me["user"])
	}
	// An unknown username answers the same and sends nothing.
	before := len(h.mail.sent)
	if st, _ := h.do(newClient(), "POST", "/auth/email/start", `{"email":"nobody_here"}`, true); st != 200 || len(h.mail.sent) != before {
		t.Errorf("unknown username: %d, %d mails", st, len(h.mail.sent)-before)
	}
	// Removing it.
	if st, got := h.do(owner, "PUT", "/api/account", `{"name":"Luke S","username":""}`, true); st != 200 || got["user"].(map[string]any)["username"] != nil {
		t.Errorf("remove username: %d %v", st, got)
	}
}

// Connections: admins enter a service's key on the website; Docker's wins;
// a key is never sent back, only its last characters to admins.
func TestConnections(t *testing.T) {
	h := newHarness(t)
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	if st, _ := h.do(friend, "PUT", "/api/connections/tmdb", `{"key":"abc12345xyz"}`, true); st != 403 {
		t.Errorf("a member set a key: %d", st)
	}
	if st, _ := h.do(owner, "PUT", "/api/connections/tmdb", `{"key":"bad key with spaces"}`, true); st != 422 {
		t.Errorf("a key with spaces: %d", st)
	}
	if st, _ := h.do(owner, "PUT", "/api/connections/nope", `{"key":"x"}`, true); st != 404 {
		t.Errorf("an unknown service: %d", st)
	}
	if st, _ := h.do(owner, "PUT", "/api/connections/tmdb", `{"key":"abc12345xyz"}`, true); st != 200 {
		t.Fatalf("set the TMDB key: %d", st)
	}
	state := func(c *http.Client) map[string]map[string]any {
		_, got := h.do(c, "GET", "/api/connections", "", false)
		out := map[string]map[string]any{}
		for _, p := range got["providers"].([]any) {
			m := p.(map[string]any)
			out[m["id"].(string)] = m
		}
		return out
	}
	if s := state(owner); s["tmdb"]["from"] != "badgarr" || s["tmdb"]["hint"] != "…5xyz" || s["mdblist"]["from"] != "" {
		t.Errorf("admin view: %v", s)
	}
	if s := state(friend); s["tmdb"]["from"] != "badgarr" || s["tmdb"]["hint"] != nil {
		t.Errorf("member view: %v", s)
	}
	if h.app.tmdbKey(t.Context()) != "abc12345xyz" {
		t.Error("the key entered is not used")
	}
	// The website's key wins over Docker's, which is used once it is removed.
	h.app.cfg.TMDBKey = "from-docker"
	if s := state(owner)["tmdb"]; h.app.tmdbKey(t.Context()) != "abc12345xyz" || s["from"] != "badgarr" || s["docker"] != true {
		t.Errorf("Docker's key wins: %v", s)
	}
	if _, out := h.do(owner, "PUT", "/api/connections/tmdb", `{"key":""}`, true); !strings.Contains(fmt.Sprint(out["message"]), "uses Docker's TMDB_API_KEY again") {
		t.Errorf("removing the key: %v", out)
	}
	if h.app.tmdbKey(t.Context()) != "from-docker" || state(owner)["tmdb"]["from"] != "docker" {
		t.Error("Docker's key is not used after the website's was removed")
	}
	// Docker's lookup, made at start, gives way to a key entered here.
	h.app.ratings = newExtraRatings(&Config{MDBListKey: "docker-mdb"}, h.app.store)
	h.do(owner, "PUT", "/api/connections/trakt", `{"key":"trakt-here"}`, true)
	h.app.cfg.MDBListKey = "docker-mdb"
	if x := h.app.ratingsLookup(t.Context()); x == nil || x == h.app.ratings || x.key != "docker-mdb" || x.traktID != "trakt-here" {
		t.Errorf("a Trakt key from the website with Docker's MDBList key: %+v", x)
	}
	h.do(owner, "PUT", "/api/connections/trakt", `{"key":""}`, true)
	if h.app.ratingsLookup(t.Context()) != h.app.ratings {
		t.Error("Docker's lookup is not used without a key from the website")
	}
	h.app.ratings, h.app.cfg.MDBListKey = nil, ""
	// An MDBList key turns extra ratings on without a restart.
	if h.app.ratingsLookup(t.Context()) != nil {
		t.Fatal("extra ratings on without an MDBList key")
	}
	h.do(owner, "PUT", "/api/connections/mdblist", `{"key":"mdb12345"}`, true)
	if x := h.app.ratingsLookup(t.Context()); x == nil || x.key != "mdb12345" {
		t.Errorf("extra ratings after the key: %v", x)
	}
	if st, _ := h.do(owner, "PUT", "/api/connections/mdblist", `{"key":""}`, true); st != 200 || h.app.ratingsLookup(t.Context()) != nil {
		t.Error("removing the key leaves extra ratings on")
	}
}

// A server's controls: pause, check interval and the removal guard, which
// go to the plug-in in the sync payload; Apply anyway lets the current
// profile past the guard; the preview compares with what was applied.
func TestServerControlsAndPreview(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	list := func(n int) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(`{"target":"studio|S%d","name":"S%d","imageURL":"https://example.com/%d.png"}`, i, i, i))
		}
		return strings.Join(out, ",")
	}
	_, prof := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[`+list(12)+`],"positions":{"studio":"bottom-left"}}}`, true)
	pid := prof["id"]
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%v}`, pid), true)
	sid := srv["server"].(map[string]any)["id"]
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	if payload["checkSeconds"] != float64(60) || payload["paused"] != nil || payload["apply"].(map[string]any)["guard"] != 0.5 {
		t.Fatalf("defaults: %v %v %v", payload["checkSeconds"], payload["paused"], payload["apply"].(map[string]any)["guard"])
	}
	// The plug-in reports success: that becomes what the preview compares with.
	report := func(rev string) {
		resp, err := http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":true,"message":"Applied.","revision":"`+rev+`","plugin":"0.9.23"}`))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("report: %v %v", err, resp)
		}
		resp.Body.Close()
	}
	report(payload["revision"].(string))
	url := fmt.Sprintf("/api/profiles/%v", pid)
	if st, _ := h.do(c, "PUT", url, `{"name":"P","data":{"assignments":[`+list(3)+`],"positions":{"studio":"top-left"}}}`, true); st != 200 {
		t.Fatal("save")
	}
	_, pv := h.do(c, "GET", url+"/preview", "", false)
	s0 := pv["servers"].([]any)[0].(map[string]any)
	if s0["first"] != false || len(s0["removed"].([]any)) != 9 || s0["held"] != true || len(s0["moved"].([]any)) != 1 {
		t.Errorf("preview: %v", s0)
	}
	// Apply anyway: no guard for this version of the profile.
	if st, _ := h.do(c, "POST", fmt.Sprintf("/api/servers/%v/approve", sid), "", true); st != 200 {
		t.Fatal("approve")
	}
	if _, _, p := syncGet(t, link, ""); p["apply"].(map[string]any)["guard"] != nil {
		t.Errorf("guard after Apply anyway: %v", p["apply"].(map[string]any)["guard"])
	}
	// Pause, check every 5 minutes, guard off.
	if st, got := h.do(c, "PUT", fmt.Sprintf("/api/servers/%v/controls", sid), `{"paused":true,"checkSeconds":300,"guard":false}`, true); st != 200 || got["server"].(map[string]any)["paused"] != true {
		t.Fatalf("controls: %d %v", st, got)
	}
	if st, _ := h.do(c, "PUT", fmt.Sprintf("/api/servers/%v/controls", sid), `{"checkSeconds":7}`, true); st != 422 {
		t.Errorf("7 seconds accepted: %d", st)
	}
	if _, _, p := syncGet(t, link, ""); p["paused"] != true || p["checkSeconds"] != float64(300) || p["apply"].(map[string]any)["guard"] != nil {
		t.Errorf("payload after controls: %v %v %v", p["paused"], p["checkSeconds"], p["apply"].(map[string]any)["guard"])
	}
	// What is saved during a pause gets to Silo after it, and the preview
	// still names it until then.
	control := func(body string) {
		if st, _ := h.do(c, "PUT", fmt.Sprintf("/api/servers/%v/controls", sid), body, true); st != 200 {
			t.Fatalf("controls %s: %d", body, st)
		}
	}
	control(`{"paused":true,"guard":false}`)
	h.do(c, "PUT", url, `{"name":"P","data":{"assignments":[`+list(5)+`],"positions":{"studio":"top-left"}}}`, true)
	_, etag, paused := syncGet(t, link, "")
	report(paused["revision"].(string))
	control(`{"paused":false,"guard":false}`)
	if st, _, _ := syncGet(t, link, etag); st != 200 {
		t.Errorf("after the pause: %d, so the save never gets to Silo", st)
	}
	_, pv = h.do(c, "GET", url+"/preview", "", false)
	if s0 := pv["servers"].([]any)[0].(map[string]any); len(s0["removed"].([]any)) != 7 {
		t.Errorf("a paused report counted as applied: %v", s0)
	}
	_, etag, _ = syncGet(t, link, "")
	control(`{"checkSeconds":900,"guard":false}`)
	if st, _, _ := syncGet(t, link, etag); st != 200 {
		t.Errorf("another check interval: %d, so the plug-in never hears of it", st)
	}
}
