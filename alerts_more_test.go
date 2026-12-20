package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// roundTrip answers every request itself, so no alert leaves the test.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Each kind of channel sends its own format; a failure says why.
func TestSendAlertKinds(t *testing.T) {
	var got *http.Request
	var body string
	status := 200
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		got = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}}, nil
	})}
	problem := alert{Event: "failed", Title: "BadgARR: a sync failed", Message: "Silo said no", Server: "Den", Problem: true}
	send := func(kind string, c alertConfig) error {
		return sendAlert(context.Background(), client, &alertChannel{Kind: kind, config: c}, problem)
	}
	if err := send("pushover", alertConfig{Token: "apptoken", User: "userkey"}); err != nil {
		t.Fatal(err)
	}
	form, _ := url.ParseQuery(body)
	if got.URL.Host != "api.pushover.net" || form.Get("priority") != "1" || form.Get("user") != "userkey" || form.Get("message") != "Silo said no" {
		t.Errorf("pushover: %s %v", got.URL, form)
	}
	if err := send("discord", alertConfig{URL: "https://discord.example/api/webhooks/1/x"}); err != nil || !strings.Contains(body, `"content":"**BadgARR: a sync failed**\nSilo said no"`) || !strings.Contains(body, `"parse":[]`) {
		t.Errorf("discord: %v %s", err, body)
	}
	if err := send("healthchecks", alertConfig{URL: "https://hc.example/ping/abc"}); err != nil || got.URL.Path != "/ping/abc/fail" {
		t.Errorf("healthchecks: %v %s", err, got.URL)
	}
	ok := problem
	ok.Problem = false
	if err := sendAlert(context.Background(), client, &alertChannel{Kind: "healthchecks", config: alertConfig{URL: "https://hc.example/ping/abc"}}, ok); err != nil || got.URL.Path != "/ping/abc" {
		t.Errorf("healthchecks, all well: %v %s", err, got.URL)
	}
	if err := send("sms", alertConfig{}); err == nil {
		t.Error("an unknown kind was sent")
	}
	status = 500
	if err := send("discord", alertConfig{URL: "https://discord.example/x"}); err == nil || !strings.Contains(err.Error(), "answered 500") {
		t.Errorf("a refused alert: %v", err)
	}
	broken := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") })}
	if err := sendAlert(context.Background(), broken, &alertChannel{Kind: "webhook", config: alertConfig{URL: "https://x.example"}}, problem); err == nil {
		t.Error("an unreachable channel reported no error")
	}
	if l := channelLabel("pushover", alertConfig{User: "abcd1234"}); l != "user …1234" {
		t.Errorf("pushover label: %q", l)
	}
	// Settings each kind takes.
	if c, err := checkAlertConfig("ntfy", alertConfig{Topic: "badgarr"}); err != nil || c.URL != "https://ntfy.sh" {
		t.Errorf("ntfy by default: %v %v", c, err)
	}
	if _, err := checkAlertConfig("ntfy", alertConfig{Topic: "badgarr", Token: "has space"}); err == nil {
		t.Error("an ntfy token with a space was accepted")
	}
	if c, err := checkAlertConfig("pushover", alertConfig{Token: "app", User: "user"}); err != nil || c.User != "user" {
		t.Errorf("pushover: %v %v", c, err)
	}
}

// Channels: removed, limited to ten, tests that fail say so.
func TestAlertChannels(t *testing.T) {
	h := newHarness(t)
	c, other := newClient(), newClient()
	h.signIn(c, "owner@x.test")
	h.signIn(other, "friend@x.test")
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	if st, _ := h.do(c, "POST", "/api/alerts/channels", `{"kind":`, true); st != 400 {
		t.Errorf("bad JSON: %d", st)
	}
	_, ch := h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+down.URL+`"}}`, true)
	id := fmtAny(ch["id"])
	if st, out := h.do(c, "POST", "/api/alerts/channels/"+id+"/test", "", true); st != 502 || !strings.Contains(fmt.Sprint(out["error"]), "did not go through") {
		t.Errorf("a failing test: %d %v", st, out)
	}
	for path, want := range map[string]int{"/api/alerts/channels/x/test": 400, "/api/alerts/channels/999/test": 404} {
		if st, _ := h.do(c, "POST", path, "", true); st != want {
			t.Errorf("POST %s: %d, want %d", path, st, want)
		}
	}
	// Someone else cannot remove it; a bad or unknown id is refused.
	for path, want := range map[string]int{"/api/alerts/channels/" + id: 404, "/api/alerts/channels/x": 400} {
		if st, _ := h.do(other, "DELETE", path, "", true); st != want {
			t.Errorf("DELETE %s by another: %d, want %d", path, st, want)
		}
	}
	if st, _ := h.do(c, "DELETE", "/api/alerts/channels/"+id, "", true); st != 200 {
		t.Errorf("delete: %d", st)
	}
	if st, _ := h.do(c, "DELETE", "/api/alerts/channels/"+id, "", true); st != 404 {
		t.Errorf("delete again: %d", st)
	}
	for i := 0; i < maxAlertChannels; i++ {
		h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"https://hook.example/`+fmt.Sprint(i)+`"}}`, true)
	}
	if st, out := h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"https://hook.example/x"}}`, true); st != 409 || !strings.Contains(fmt.Sprint(out["error"]), "up to 10") {
		t.Errorf("an eleventh channel: %d %v", st, out)
	}
	if st, _ := h.do(c, "PUT", "/api/alerts/prefs", `{"quiet":`, true); st != 400 {
		t.Errorf("prefs with bad JSON: %d", st)
	}
	// Saved settings with a quiet time no longer offered fall back.
	uid := int64(h.me(c)["id"].(float64))
	h.app.store.db.Exec(`INSERT OR REPLACE INTO alert_prefs (user_id, data) VALUES (?, '{"quietMinutes":7,"quiet":true}')`, uid)
	if p, err := h.app.store.AlertPrefs(context.Background(), uid); err != nil || p.QuietMinutes != defaultAlertPrefs.QuietMinutes {
		t.Errorf("an old quiet time: %v %v", p, err)
	}
	// The watch stops with its context.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { h.app.watchAlerts(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("watchAlerts did not stop")
	}
}

// A sync held back by the removal guard and an older plug-in each alert
// once; a channel that cannot be reached is logged and the others still
// get it; a good report clears the failure.
func TestAlertsHeldAndUpdate(t *testing.T) {
	old := version
	version = "v9.9.9"
	defer func() { version = old }()
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	got := make(chan string, 10)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
	}))
	defer hook.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+gone.URL+`"}}`, true)
	h.do(c, "POST", "/api/alerts/channels", `{"kind":"webhook","config":{"url":"`+hook.URL+`"}}`, true)
	if st, _ := h.do(c, "PUT", "/api/alerts/prefs", `{"quietMinutes":10,"failed":true,"update":true}`, true); st != 200 {
		t.Fatal(st)
	}
	_, srv := h.do(c, "POST", "/api/servers", `{"name":"Den"}`, true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	report := func(body string) {
		resp, err := http.Post(link+"/report", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	report(`{"ok":false,"held":true,"message":"Held back by the removal guard","revision":"r1","plugin":"0.9.23"}`)
	h.app.checkAlerts(t.Context(), time.Now())
	var sent []string
	for len(got) > 0 {
		sent = append(sent, <-got)
	}
	all := strings.Join(sent, "\n")
	if len(sent) != 2 || !strings.Contains(all, `"event":"held"`) || !strings.Contains(all, `"event":"update"`) || !strings.Contains(all, "9.9.9 is out") {
		t.Fatalf("alerts: %v", sent)
	}
	// Again: nothing new.
	h.app.checkAlerts(t.Context(), time.Now())
	if len(got) != 0 {
		t.Errorf("alerted twice: %v", <-got)
	}
	// A good report clears the failure, so the next one alerts again.
	report(`{"ok":true,"message":"Applied.","revision":"r2","plugin":"0.9.23"}`)
	h.app.checkAlerts(t.Context(), time.Now())
	report(`{"ok":false,"message":"Silo said no","revision":"r2","plugin":"0.9.23"}`)
	h.app.checkAlerts(t.Context(), time.Now())
	if len(got) != 1 || !strings.Contains(<-got, `"event":"failed"`) {
		t.Error("a failure after a good sync did not alert")
	}
}
