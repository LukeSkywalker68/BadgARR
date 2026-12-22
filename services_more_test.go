package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	pngenc "image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Settings › Connections: each service's Test asks it once with the key
// in use, and says what it answered.
func TestConnectionTests(t *testing.T) {
	sites := &fakeRatingSites{}
	sites.servers(t)
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/configuration" || r.URL.Query().Get("api_key") != "tmdb-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"images":{}}`)
	}))
	defer tmdb.Close()
	h := newHarness(t)
	h.app.posters.base = tmdb.URL
	owner, friend := newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	test := func(id string) (bool, string) {
		t.Helper()
		st, out := h.do(owner, "POST", "/api/connections/"+id+"/test", "", true)
		if st != 200 {
			t.Fatalf("test %s: %d %v", id, st, out)
		}
		return out["ok"] == true, fmt.Sprint(out["message"])
	}
	setKey := func(id, key string) {
		t.Helper()
		if st, out := h.do(owner, "PUT", "/api/connections/"+id, `{"key":"`+key+`"}`, true); st != 200 {
			t.Fatalf("set %s: %d %v", id, st, out)
		}
	}
	if ok, msg := test("mdblist"); ok || msg != "No key is set." {
		t.Errorf("no key: %v %q", ok, msg)
	}
	for _, c := range []struct{ id, good, bad, okMsg, badMsg string }{
		{"mdblist", "mdb-key", "nope", "MDBList answered", "MDBList refused"},
		{"trakt", "trakt-id", "nope", "Trakt answered with a score: 89/100 from 81000 votes", "Trakt refused"},
		{"tmdb", "tmdb-key", "nope", "TMDB answered", "TMDB refused"},
	} {
		setKey(c.id, c.good)
		if ok, msg := test(c.id); !ok || !strings.Contains(msg, c.okMsg) {
			t.Errorf("%s with its key: %v %q", c.id, ok, msg)
		}
		setKey(c.id, c.bad)
		if ok, msg := test(c.id); ok || !strings.Contains(msg, c.badMsg) {
			t.Errorf("%s with a wrong key: %v %q", c.id, ok, msg)
		}
	}
	// The page shows the last test.
	if _, out := h.do(owner, "GET", "/api/connections", "", false); !strings.Contains(fmt.Sprint(out), "TMDB refused") {
		t.Errorf("last test not shown: %v", out)
	}
	for _, c := range []struct {
		who    *http.Client
		method string
		path   string
		body   string
		want   int
	}{
		{friend, "POST", "/api/connections/mdblist/test", "", 403},
		{owner, "POST", "/api/connections/nope/test", "", 404},
		{owner, "PUT", "/api/connections/mdblist", `{"key":`, 400},
	} {
		if st, _ := h.do(c.who, c.method, c.path, c.body, true); st != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, st, c.want)
		}
	}
	// A key saved here wins over one in Docker's settings.
	h.app.cfg.MDBListKey = "from-docker"
	if _, out := h.do(owner, "PUT", "/api/connections/mdblist", `{"key":"mdb-key"}`, true); !strings.Contains(fmt.Sprint(out["message"]), "used instead of Docker's MDBLIST_API_KEY") {
		t.Errorf("Docker's key: %v", out)
	}
}

// BadgARR's own log lines: groups, attributes, levels and quoting.
func TestRingHandler(t *testing.T) {
	ring := badgekit.NewLogRing(10)
	log := slog.New(newRingHandler(slog.NewTextHandler(io.Discard, nil), ring))
	log.WithGroup("silo").WithGroup("proxy").With("addr", "two words").Error("boom", "n", 1)
	log.With("x", "y").Warn("careful")
	got := ring.All()
	if len(got) != 2 || got[0].Level != "error" || got[0].Msg != `boom silo.proxy.addr="two words" silo.proxy.n=1` || got[1].Level != "warn" || got[1].Msg != "careful x=y" {
		t.Errorf("entries: %+v", got)
	}
}

// The support bundle describes servers with a profile and a report, and
// the profiles themselves, without their images.
func TestBundleWithProfile(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	var png bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	made := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png.Bytes())
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"Living","data":{"assignments":[{"target":"studio|A24","name":"A24","imageURL":"`+made+`"},{"target":"studio|HBO","name":"HBO","imageURL":"https://example.com/hbo.png"}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%v}`, prof["id"]), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	resp, _ := http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":false,"message":"Silo at http://10.0.0.5:8090 said no","revision":"r1","plugin":"0.9.23"}`))
	resp.Body.Close()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/logs/bundle", strings.NewReader(`{"browser":[]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Badgarr", "1")
	resp, err := c.Do(req)
	if err != nil || resp.StatusCode != 200 {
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
	if s := files["servers.json"]; !strings.Contains(s, `"profile": "Living"`) || !strings.Contains(s, `"plugin": "0.9.23"`) || !strings.Contains(s, "Silo at http://… said no") || strings.Contains(s, "10.0.0.5") {
		t.Errorf("servers: %s", s)
	}
	if p := files["profiles.json"]; !strings.Contains(p, `"madeOrDrawn": 1`) || !strings.Contains(p, `"studio": 2`) || strings.Contains(p, "iVBOR") {
		t.Errorf("profiles: %s", p)
	}
	if st, _ := h.do(c, "POST", "/api/logs/bundle", `{"browser":`, true); st != 400 {
		t.Errorf("bundle with bad JSON: %d", st)
	}
	if got := shareable("from 127.0.0.1 and 10.1.2.3"); got != "from 127.0.0.1 and …" {
		t.Errorf("shareable: %q", got)
	}
	// Logs to an unknown sync link go nowhere.
	resp, _ = http.Post(h.srv.URL+"/sync/bgr_unknown/logs", "application/json", strings.NewReader(`{"entries":[]}`))
	if resp.StatusCode != 404 {
		t.Errorf("logs for an unknown link: %d", resp.StatusCode)
	}
	resp.Body.Close()
}

// Sending a code fails clearly: no connection, no TLS on port 465, or a
// relay that cannot sign in.
func TestSMTPFailures(t *testing.T) {
	base, _ := url.Parse("http://localhost:7979")
	addr, _ := fakeRelay(t, false)
	dialTo := func(to string) func(ctx context.Context, _ string) (net.Conn, error) {
		return func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", to)
		}
	}
	// Nothing listens.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	m := smtpMailer{cfg: &Config{BaseURL: base, SMTPHost: "localhost", SMTPPort: 587, SMTPFrom: "b@x.test"}, dial: dialTo(closed)}
	if err := m.SendCode(context.Background(), "o@x.test", "1"); err == nil || !strings.Contains(err.Error(), "connecting to") {
		t.Errorf("no relay: %v", err)
	}
	// Port 465 is TLS from the start: a plain relay fails the handshake.
	m = smtpMailer{cfg: &Config{BaseURL: base, SMTPHost: "localhost", SMTPPort: 465, SMTPFrom: "b@x.test"}, dial: dialTo(addr)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.SendCode(ctx, "o@x.test", "1"); err == nil || !strings.Contains(err.Error(), "connecting to") {
		t.Errorf("TLS on a plain relay: %v", err)
	}
	// A relay without AUTH, with a user set.
	m = smtpMailer{cfg: &Config{BaseURL: base, SMTPHost: "localhost", SMTPPort: 587, SMTPFrom: "b@x.test", SMTPUser: "u", SMTPPass: "p"}, dial: dialTo(addr)}
	if err := m.SendCode(context.Background(), "o@x.test", "1"); err == nil || !strings.Contains(err.Error(), "SMTP sign-in") {
		t.Errorf("no AUTH: %v", err)
	}
	// The real dialer, to nothing.
	m = smtpMailer{cfg: &Config{BaseURL: base, SMTPHost: "127.0.0.1", SMTPPort: 1, SMTPFrom: "b@x.test"}}
	if err := m.SendCode(context.Background(), "o@x.test", "1"); err == nil || !errors.Is(err, err) {
		t.Errorf("port 1: %v", err)
	}
}
