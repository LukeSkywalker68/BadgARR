package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Alerts: channels, the test button, and the watch alerting once per
// trouble (and when it is over).
func TestAlerts(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	var mu sync.Mutex
	var got []string
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, r.URL.Path+" | "+r.Header.Get("Title")+" | "+string(b))
		mu.Unlock()
	}))
	defer hook.Close()
	sent := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
	for _, bad := range []string{`{"kind":"ntfy","config":{"topic":"has space"}}`, `{"kind":"pushover","config":{"user":"u"}}`, `{"kind":"webhook","config":{"url":"ftp://x"}}`, `{"kind":"sms"}`} {
		if st, _ := h.do(c, "POST", "/api/alerts/channels", bad, true); st != 422 {
			t.Errorf("channel %s: %d", bad, st)
		}
	}
	st, ch := h.do(c, "POST", "/api/alerts/channels", `{"kind":"ntfy","config":{"url":"`+hook.URL+`","topic":"badgarr","token":"tk_secret123"}}`, true)
	if st != 200 || !strings.HasSuffix(ch["label"].(string), "/badgarr") {
		t.Fatalf("ntfy channel: %d %v", st, ch)
	}
	h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+hook.URL+`/hook"}}`, true)
	_, list := h.do(c, "GET", "/api/alerts", "", false)
	if raw := strings.Join(strings.Fields(strings.ReplaceAll(fmtAny(list), "\n", " ")), " "); strings.Contains(raw, "tk_secret123") || len(list["channels"].([]any)) != 2 {
		t.Errorf("alerts list shows a secret or lacks a channel: %v", list)
	}
	if st, _ := h.do(c, "POST", "/api/alerts/channels/"+fmtAny(ch["id"])+"/test", "", true); st != 200 {
		t.Fatalf("test: %d", st)
	}
	if s := sent(); len(s) != 1 || !strings.HasPrefix(s[0], "/badgarr | BadgARR test") {
		t.Errorf("test sent: %v", s)
	}
	if st, _ := h.do(c, "PUT", "/api/alerts/prefs", `{"quietMinutes":7,"quiet":true}`, true); st != 422 {
		t.Errorf("7 minutes accepted: %d", st)
	}

	_, srv := h.do(c, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	syncGet(t, link, "") // checks in now
	now := time.Now()
	h.app.checkAlerts(t.Context(), now.Add(2*time.Minute))
	if s := sent(); len(s) != 0 {
		t.Errorf("alerts for a server that checks in: %v", s)
	}
	h.app.checkAlerts(t.Context(), now.Add(20*time.Minute))
	if s := sent(); len(s) != 2 || !strings.Contains(s[0], "Den stopped checking in") {
		t.Errorf("quiet: %v", s)
	}
	h.app.checkAlerts(t.Context(), now.Add(21*time.Minute))
	if s := sent(); len(s) != 0 {
		t.Errorf("quiet alerted twice: %v", s)
	}
	syncGet(t, link, "")
	h.app.checkAlerts(t.Context(), time.Now())
	if s := sent(); len(s) != 2 || !strings.Contains(s[0], "Den is back") {
		t.Errorf("back: %v", s)
	}
	// A failed sync alerts once per failure.
	resp, _ := http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":false,"message":"Silo refused the API key","revision":"r1","plugin":"0.9.23"}`))
	resp.Body.Close()
	h.app.checkAlerts(t.Context(), time.Now())
	h.app.checkAlerts(t.Context(), time.Now())
	if s := sent(); len(s) != 2 || !strings.Contains(s[0], "a sync failed on Den") || !strings.Contains(s[0], "Silo refused the API key") {
		t.Errorf("failed: %v", s)
	}
	// Turned off: nothing.
	h.do(c, "PUT", "/api/alerts/prefs", `{"quietMinutes":10,"quiet":false,"failed":false,"back":false}`, true)
	resp, _ = http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":false,"message":"again","revision":"r2","plugin":"0.9.23"}`))
	resp.Body.Close()
	h.app.checkAlerts(t.Context(), time.Now())
	if s := sent(); len(s) != 0 {
		t.Errorf("alerts after turning them off: %v", s)
	}
}

// A server that checks every 15 minutes is not quiet in between, and one
// BadgARR could not hear while it was off gets its time to check in.
func TestAlertsWaitForTheNextCheck(t *testing.T) {
	h := newHarness(t)
	h.signIn(h.client, "owner@x.test")
	n := 0
	hook := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { n++ }))
	defer hook.Close()
	h.do(h.client, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+hook.URL+`"}}`, true)
	_, srv := h.do(h.client, "POST", "/api/servers", `{"name":"Den"}`, true)
	h.do(h.client, "PUT", "/api/servers/1/controls", `{"checkSeconds":900}`, true)
	syncGet(t, strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1), "")
	at := func(minutes int) int {
		h.app.checkAlerts(t.Context(), time.Now().Add(time.Duration(minutes)*time.Minute))
		return n
	}
	if at(11) != 0 || at(24) != 0 || at(26) != 1 {
		t.Errorf("%d alerts, want one, after 25 minutes", n)
	}
	n = 0
	h.app.store.db.Exec(`DELETE FROM server_alerts`)
	h.app.store.db.Exec(`UPDATE servers SET last_seen_at = ?`, time.Now().Add(-3*time.Hour).Unix())
	if at(1) != 0 || at(26) != 1 {
		t.Errorf("%d alerts after BadgARR was off, want one, 25 minutes after its start", n)
	}
}

// An alert its channel could not take is sent again later; one it refused is not.
func TestAlertsAreSentAgain(t *testing.T) {
	h := newHarness(t)
	h.signIn(h.client, "owner@x.test")
	answer, asked := 503, 0
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(answer)
	}))
	defer hook.Close()
	h.do(h.client, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+hook.URL+`"}}`, true)
	_, srv := h.do(h.client, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	tries := func(revision string, code int) int {
		resp, err := http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":false,"message":"x","revision":"`+revision+`","plugin":"0.9.42"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		answer, asked = code, 0
		for range 3 {
			h.app.checkAlerts(t.Context(), time.Now())
		}
		return asked
	}
	if n := tries("r1", 503); n != 3 {
		t.Errorf("asked %d times while the channel is down, want 3", n)
	}
	if n := tries("r1", 200); n != 1 {
		t.Errorf("asked %d times once it is back, want 1", n)
	}
	if n := tries("r2", 404); n != 1 {
		t.Errorf("asked %d times though it refused, want 1", n)
	}
}

// A webhook's address is its secret: a failure names no address.
func TestAlertFailureHidesTheAddress(t *testing.T) {
	ch := &alertChannel{Kind: "discord", config: alertConfig{URL: "http://127.0.0.1:1/api/webhooks/1/hidden"}}
	if err := sendAlert(t.Context(), http.DefaultClient, ch, alert{Title: "x"}); err == nil || strings.Contains(err.Error(), "hidden") {
		t.Errorf("the failure says %v", err)
	}
}

func TestPluginOlder(t *testing.T) {
	for _, c := range []struct {
		p, v string
		want bool
	}{{"0.9.21", "v0.9.22", true}, {"0.9.22", "v0.9.22", false}, {"0.10.0", "v0.9.22", false}, {"0.9.21", "dev", false}, {"0.1.0-dev", "v0.9.22", true}} {
		if got := pluginOlder(c.p, c.v); got != c.want {
			t.Errorf("pluginOlder(%q, %q) = %v", c.p, c.v, got)
		}
	}
}

func fmtAny(v any) string {
	if x, ok := v.(float64); ok {
		return strconv.FormatInt(int64(x), 10)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
