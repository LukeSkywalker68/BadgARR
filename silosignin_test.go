package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSiloAuth answers Silo's sign-in, profile, API key and plug-in calls.
type fakeSiloAuth struct {
	srv       *httptest.Server
	mu        sync.Mutex
	approved  bool
	consumed  bool
	role      string
	noPlugin  bool
	failSave  bool
	loggedOut []string
	profiles  []string // X-Profile-Id on admin calls
	saved     map[string]any
	deleted   []string
	// Failure modes (silosignin_more_test.go).
	startStatus int    // the code start answers this status
	badStart    bool   // the code start answers no usable code
	pollStatus  string // the poll answers this status
	pollCode    int    // the poll answers this HTTP status
	noTokens    bool   // an approval comes without a session
	loginStatus int    // the password sign-in answers this status
	noToken     bool   // the password sign-in answers no session
	mustChange  bool   // the account must change its password
	mainPin     bool   // the main profile has a PIN
	keyStatus   int    // making an API key answers this status
	pluginsCode int    // listing plug-ins answers this status
	pluginOff   bool   // the BadgARR plug-in is turned off
	paged       bool   // the plug-in list comes in two pages
	cancels     int
	notJSON     bool // every answer is a web page
}

func newFakeSiloAuth(t *testing.T) *fakeSiloAuth {
	f := &fakeSiloAuth{role: "admin"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeSiloAuth) tokens(access string) map[string]any {
	return map[string]any{"access_token": access, "refresh_token": "refresh", "expires_in": 900,
		"user": map[string]any{"username": "admin", "role": f.role, "password_change_required": false}}
}

func (f *fakeSiloAuth) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	answer := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if v != nil {
			json.NewEncoder(w).Encode(v)
		}
	}
	var body map[string]any
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		json.Unmarshal(b, &body)
	}
	if f.notJSON {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html>not Silo</html>")
		return
	}
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	admin := strings.HasPrefix(r.URL.Path, "/api/v2/admin/") || r.URL.Path == "/api/v2/api-keys"
	if admin {
		if auth == "" {
			answer(401, map[string]any{"detail": "Sign in first."})
			return
		}
		f.profiles = append(f.profiles, r.Header.Get("X-Profile-Id"))
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/device/start" && f.startStatus != 0:
		answer(f.startStatus, map[string]any{"title": "Not here"})
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/device/start" && f.badStart:
		answer(200, map[string]any{"device_code": "dev-secret", "user_code": "12"})
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/device/start":
		answer(200, map[string]any{"device_code": "dev-secret", "user_code": "4821-7730", "verification_uri": f.srv.URL + "/activate",
			"verification_uri_complete": f.srv.URL + "/activate?code=48217730", "expires_in": 900, "interval": 5})
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/device/poll":
		switch {
		case body["device_code"] != "dev-secret":
			answer(404, map[string]any{"detail": "No such request."})
		case f.pollCode != 0:
			answer(f.pollCode, map[string]any{"detail": strings.Repeat("Silo is restarting. ", 20)})
		case f.pollStatus != "":
			answer(200, map[string]any{"status": f.pollStatus})
		case f.approved && f.noTokens:
			answer(200, map[string]any{"status": "approved"})
		case f.consumed:
			answer(200, map[string]any{"status": "consumed"})
		case f.approved:
			f.consumed = true
			answer(200, map[string]any{"status": "approved", "tokens": f.tokens("access-code")})
		default:
			answer(200, map[string]any{"status": "pending", "poll_after": 5, "opened": true})
		}
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/device/cancel":
		f.cancels++
		answer(204, nil)
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/login":
		if f.loginStatus != 0 {
			answer(f.loginStatus, map[string]any{"detail": "No."})
			return
		}
		if body["username"] != "admin" || body["password"] != "right-pass" {
			answer(401, map[string]any{"detail": "Invalid credentials."})
			return
		}
		if f.noToken {
			answer(200, map[string]any{})
			return
		}
		tok := f.tokens("access-password")
		tok["user"].(map[string]any)["password_change_required"] = f.mustChange
		answer(200, tok)
	case r.Method == "POST" && r.URL.Path == "/api/v2/auth/logout":
		f.loggedOut = append(f.loggedOut, auth)
		answer(204, nil)
	case r.Method == "GET" && r.URL.Path == "/api/v2/profiles":
		answer(200, map[string]any{"items": []any{map[string]any{"id": "kid", "is_primary": false, "has_pin": true}, map[string]any{"id": "main", "is_primary": true, "has_pin": f.mainPin}}})
	case r.Method == "GET" && r.URL.Path == "/api/v2/admin/plugins/installations":
		if f.pluginsCode != 0 {
			answer(f.pluginsCode, map[string]any{"detail": "No."})
			return
		}
		items := []any{map[string]any{"id": "other", "plugin_id": "community.other", "enabled": true}}
		if f.paged && r.URL.Query().Get("cursor") == "" {
			answer(200, map[string]any{"items": items, "page": map[string]any{"has_more": true, "next_cursor": "p2"}})
			return
		}
		if !f.noPlugin {
			items = append(items, map[string]any{"id": "inst-7", "plugin_id": pluginID, "enabled": !f.pluginOff, "version": "0.9.23"})
		}
		answer(200, map[string]any{"items": items, "page": map[string]any{"has_more": false}})
	case r.Method == "POST" && r.URL.Path == "/api/v2/api-keys" && f.keyStatus != 0:
		answer(f.keyStatus, map[string]any{"detail": "No keys for you."})
	case r.Method == "POST" && r.URL.Path == "/api/v2/api-keys":
		answer(201, map[string]any{"id": "key-1", "key": "sa_plugin_key", "label": body["label"]})
	case r.Method == "DELETE" && r.URL.Path == "/api/v2/api-keys/key-1":
		f.deleted = append(f.deleted, "key-1")
		answer(204, nil)
	case r.Method == "PUT" && r.URL.Path == "/api/v2/admin/plugins/installations/inst-7/config":
		if f.failSave {
			answer(422, map[string]any{"detail": "The plug-in refused the settings."})
			return
		}
		f.saved = body
		answer(204, nil)
	default:
		answer(404, map[string]any{"detail": "Not found."})
	}
}

// clear puts the fake Silo's answers back to a working Silo.
func (f *fakeSiloAuth) clear() {
	f.approved, f.consumed, f.role, f.noPlugin, f.failSave = false, false, "admin", false, false
	f.startStatus, f.badStart, f.pollStatus, f.pollCode, f.noTokens = 0, false, "", 0, false
	f.loginStatus, f.noToken, f.mustChange, f.mainPin = 0, false, false, false
	f.keyStatus, f.pluginsCode, f.pluginOff, f.paged, f.notJSON, f.cancels = 0, 0, false, false, false, 0
}

// set changes the fake Silo's answers.
func (f *fakeSiloAuth) set(change func(f *fakeSiloAuth)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (h *harness) servers(c *http.Client) []any {
	h.t.Helper()
	_, out := h.do(c, "GET", "/api/servers", "", true)
	list, _ := out["servers"].([]any)
	return list
}

func TestSiloSignInWithCode(t *testing.T) {
	h := newHarness(t)
	silo := newFakeSiloAuth(t)
	owner, other := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")

	st, start := h.do(owner, "POST", "/api/silo/signin/code", `{"silo":"`+silo.srv.URL+`","name":"Living room","locked":true}`, true)
	if st != 200 || start["userCode"] != "4821 7730" || start["verifyUrl"] != silo.srv.URL+"/activate?code=48217730" || !strings.HasPrefix(start["qr"].(string), "<svg") {
		t.Fatalf("start: %d %v", st, start)
	}
	id := start["id"].(string)
	poll := func(c *http.Client) map[string]any {
		t.Helper()
		// Silo asks for a few seconds between polls: skip the wait.
		h.app.siloSignIns.mu.Lock()
		for _, p := range h.app.siloSignIns.pending {
			p.next = time.Time{}
		}
		h.app.siloSignIns.mu.Unlock()
		st, out := h.do(c, "POST", "/api/silo/signin/poll", `{"id":"`+id+`"}`, true)
		if st != 200 {
			t.Fatalf("poll: %d %v", st, out)
		}
		return out
	}
	if out := poll(owner); out["status"] != "pending" || out["opened"] != true {
		t.Fatalf("pending: %v", out)
	}
	// Another BadgARR user cannot read or finish it.
	if out := poll(other); out["status"] != "expired" {
		t.Fatalf("someone else's sign-in: %v", out)
	}
	silo.set(func(f *fakeSiloAuth) { f.approved = true })
	out := poll(owner)
	if out["status"] != "connected" {
		t.Fatalf("approved: %v", out)
	}
	if list := h.servers(owner); len(list) != 1 || list[0].(map[string]any)["name"] != "Living room" {
		t.Fatalf("servers: %v", list)
	}
	silo.mu.Lock()
	saved, profiles, loggedOut := silo.saved, append([]string(nil), silo.profiles...), append([]string(nil), silo.loggedOut...)
	silo.mu.Unlock()
	value, _ := saved["value"].(map[string]any)
	if saved["key"] != "setup" || value["silo_api_key"] != "sa_plugin_key" || !strings.HasPrefix(value["badgarr_key"].(string), "http://localhost:7979/sync/") || len(value) != 2 {
		t.Fatalf("plug-in settings: %v", saved)
	}
	// The BadgARR key works: the plug-in can sync with it.
	link := value["badgarr_key"].(string)
	resp, err := http.Get(h.srv.URL + strings.TrimPrefix(link, "http://localhost:7979"))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("sync with the new key: %v %v", err, resp)
	}
	resp.Body.Close()
	for _, p := range profiles {
		if p != "main" {
			t.Fatalf("admin calls not made as the primary profile: %v", profiles)
		}
	}
	if len(loggedOut) != 1 || loggedOut[0] != "access-code" {
		t.Fatalf("not signed out of Silo: %v", loggedOut)
	}
	// The sign-in is over.
}

func TestSiloSignInWithPassword(t *testing.T) {
	h := newHarness(t)
	silo := newFakeSiloAuth(t)
	owner := newClient()
	h.signIn(owner, "owner@x.test")
	form := func(password string) string {
		return `{"silo":"` + silo.srv.URL + `","name":"Den","username":"admin","password":"` + password + `"}`
	}
	if st, out := h.do(owner, "POST", "/api/silo/signin/password", form("wrong"), true); st != 422 || !strings.Contains(out["error"].(string), "not accepted") {
		t.Fatalf("wrong password: %d %v", st, out)
	}
	// Not installed: nothing is made, and BadgARR signs out.
	silo.set(func(f *fakeSiloAuth) { f.noPlugin = true })
	if st, out := h.do(owner, "POST", "/api/silo/signin/password", form("right-pass"), true); st != 422 || !strings.Contains(out["error"].(string), "not installed") || !strings.Contains(out["error"].(string), repositoryURL) {
		t.Fatalf("no plug-in: %d %v", st, out)
	}
	// The plug-in refuses its settings: the server and the API key are undone.
	silo.set(func(f *fakeSiloAuth) { f.noPlugin, f.failSave = false, true })
	if st, out := h.do(owner, "POST", "/api/silo/signin/password", form("right-pass"), true); st != 422 || !strings.Contains(out["error"].(string), "refused the settings") {
		t.Fatalf("save refused: %d %v", st, out)
	}
	silo.set(func(f *fakeSiloAuth) {
		if len(f.deleted) != 1 {
			t.Errorf("the API key was not deleted: %v", f.deleted)
		}
		f.failSave, f.role = false, "user"
	})
	if len(h.servers(owner)) != 0 {
		t.Fatalf("server left behind: %v", h.servers(owner))
	}
	// Not an administrator.
	if st, out := h.do(owner, "POST", "/api/silo/signin/password", form("right-pass"), true); st != 422 || !strings.Contains(out["error"].(string), "not an administrator") {
		t.Fatalf("not admin: %d %v", st, out)
	}
	silo.set(func(f *fakeSiloAuth) { f.role = "admin" })
	if st, out := h.do(owner, "POST", "/api/silo/signin/password", form("right-pass"), true); st != 200 || out["status"] != "connected" {
		t.Fatalf("password: %d %v", st, out)
	}
	silo.set(func(f *fakeSiloAuth) {
		if len(f.loggedOut) != 4 {
			t.Errorf("sign-outs: %v", f.loggedOut)
		}
	})
	if len(h.servers(owner)) != 1 {
		t.Fatalf("servers %v", h.servers(owner))
	}
	// The browser header guards it like every other change.
	if st, _ := h.do(owner, "POST", "/api/silo/signin/password", form("right-pass"), false); st == 200 {
		t.Fatal("sign-in without the BadgARR header")
	}
}

func TestSiloBase(t *testing.T) {
	for in, want := range map[string]string{
		"https://silo.example.com/": "https://silo.example.com",
		"silo.example.com":          "https://silo.example.com",
		"http://silo:8080":          "http://silo:8080",
		"http://192.168.1.20:8090/": "http://192.168.1.20:8090",
		"http://nas.local:8090":     "http://nas.local:8090",
		"https://example.com/silo/": "https://example.com/silo",
		"http://silo.example.com":   "",
		"http://8.8.8.8":            "",
		"ftp://silo.example.com":    "",
		"https://u:p@silo.example":  "",
		"https://silo.example/?a=b": "",
		"":                          "",
	} {
		got, err := siloBase(in)
		if want == "" && err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
		if want != "" && (err != nil || got != want) {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
}
