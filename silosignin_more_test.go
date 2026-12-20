package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// startCode starts a sign-in with a code and returns its id.
func startCode(t *testing.T, h *harness, c *http.Client, silo *fakeSiloAuth) string {
	t.Helper()
	st, out := h.do(c, "POST", "/api/silo/signin/code", `{"silo":"`+silo.srv.URL+`","name":"Den"}`, true)
	if st != 200 {
		t.Fatalf("start: %d %v", st, out)
	}
	return out["id"].(string)
}

// pollNow polls a sign-in at once, skipping Silo's wait.
func pollNow(t *testing.T, h *harness, c *http.Client, id string) (int, map[string]any) {
	t.Helper()
	h.app.siloSignIns.mu.Lock()
	for _, p := range h.app.siloSignIns.pending {
		p.next = time.Time{}
	}
	h.app.siloSignIns.mu.Unlock()
	return h.do(c, "POST", "/api/silo/signin/poll", `{"id":"`+id+`"}`, true)
}

// Every answer Silo may give while a code waits.
func TestSiloSignInCodeAnswers(t *testing.T) {
	h := newHarness(t)
	// Many sign-ins in one test: the limits are not what it tests.
	h.app.ipLimit, h.app.passwordLimit = newRateLimiter(1000, time.Minute), newRateLimiter(1000, time.Minute)
	silo := newFakeSiloAuth(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	for _, tc := range []struct {
		set    func(f *fakeSiloAuth)
		status int
		want   string
	}{
		{func(f *fakeSiloAuth) { f.pollStatus = "denied" }, 200, "denied"},
		{func(f *fakeSiloAuth) { f.pollStatus = "canceled" }, 200, "already used or canceled"},
		{func(f *fakeSiloAuth) { f.pollStatus = "mystery" }, 200, "The code expired"},
		{func(f *fakeSiloAuth) { f.pollCode = 503 }, 200, "Silo is restarting"},
		{func(f *fakeSiloAuth) { f.approved, f.noTokens = true, true }, 502, "sent no sign-in"},
	} {
		silo.set((*fakeSiloAuth).clear)
		id := startCode(t, h, c, silo)
		silo.set(tc.set)
		st, out := pollNow(t, h, c, id)
		if st != tc.status || !strings.Contains(fmt.Sprint(out), tc.want) {
			t.Errorf("%s: %d %v", tc.want, st, out)
		}
		h.do(c, "POST", "/api/silo/signin/cancel", `{"id":"`+id+`"}`, true)
	}
	// A poll before Silo's wait is over is still pending.
	silo.set((*fakeSiloAuth).clear)
	id := startCode(t, h, c, silo)
	if st, out := h.do(c, "POST", "/api/silo/signin/poll", `{"id":"`+id+`"}`, true); st != 200 || out["status"] != "pending" {
		t.Errorf("early poll: %d %v", st, out)
	}
	// Cancelling tells Silo and ends it.
	if st, _ := h.do(c, "POST", "/api/silo/signin/cancel", `{"id":`, true); st != 400 {
		t.Errorf("cancel with bad JSON: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/silo/signin/cancel", `{"id":"`+id+`"}`, true); st != 200 {
		t.Errorf("cancel: %d", st)
	}
	silo.set(func(f *fakeSiloAuth) {
		if f.cancels != 1 {
			t.Errorf("Silo was told %d times", f.cancels)
		}
	})
	if _, out := pollNow(t, h, c, id); out["status"] != "expired" {
		t.Errorf("after cancel: %v", out)
	}
	// An expired code.
	id = startCode(t, h, c, silo)
	h.app.siloSignIns.mu.Lock()
	h.app.siloSignIns.pending[id].expires = time.Now().Add(-time.Second)
	h.app.siloSignIns.mu.Unlock()
	if _, out := pollNow(t, h, c, id); out["status"] != "expired" || !strings.Contains(fmt.Sprint(out["message"]), "expired") {
		t.Errorf("expired: %v", out)
	}
	// No more than three waiting at once.
	for i := 0; i < 3; i++ {
		startCode(t, h, c, silo)
	}
	if st, out := h.do(c, "POST", "/api/silo/signin/code", `{"silo":"`+silo.srv.URL+`","name":"Den"}`, true); st != 409 || !strings.Contains(fmt.Sprint(out["error"]), "three Silo sign-ins") {
		t.Errorf("a fourth: %d %v", st, out)
	}
	if st, _ := h.do(c, "POST", "/api/silo/signin/poll", `{"id":`, true); st != 400 {
		t.Errorf("poll with bad JSON: %d", st)
	}
}

// A Silo that cannot sign in with a code, or does not answer like Silo.
func TestSiloSignInCodeRefused(t *testing.T) {
	h := newHarness(t)
	silo := newFakeSiloAuth(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	form := `{"silo":"` + silo.srv.URL + `","name":"Den"}`
	for _, tc := range []struct {
		set  func(f *fakeSiloAuth)
		want string
	}{
		{func(f *fakeSiloAuth) { f.startStatus = 404 }, "no sign-in with a code"},
		{func(f *fakeSiloAuth) { f.startStatus = 500 }, "answer from Silo: Not here"},
		{func(f *fakeSiloAuth) { f.badStart = true }, "does not answer like Silo"},
		{func(f *fakeSiloAuth) { f.notJSON = true }, "does not answer like Silo"},
	} {
		silo.set((*fakeSiloAuth).clear)
		silo.set(tc.set)
		if st, out := h.do(c, "POST", "/api/silo/signin/code", form, true); st != 502 || !strings.Contains(fmt.Sprint(out["error"]), tc.want) {
			t.Errorf("%s: %d %v", tc.want, st, out)
		}
	}
	// The form: bad JSON, no Silo address, no name, too fast.
	for body, want := range map[string]int{`{"silo":`: 400, `{"silo":"ftp://x","name":"Den"}`: 422, `{"silo":"` + silo.srv.URL + `","name":" "}`: 422} {
		if st, _ := h.do(c, "POST", "/api/silo/signin/code", body, true); st != want {
			t.Errorf("%s: %d, want %d", body, st, want)
		}
	}
	h.app.ipLimit = newRateLimiter(0, time.Minute)
	if st, _ := h.do(c, "POST", "/api/silo/signin/code", form, true); st != 429 {
		t.Errorf("over the limit: %d", st)
	}
	// Silo gone.
	silo.srv.Close()
	h.app.ipLimit = newRateLimiter(100, time.Minute)
	if st, out := h.do(c, "POST", "/api/silo/signin/code", form, true); st != 502 || !strings.Contains(fmt.Sprint(out["error"]), "could not reach Silo") {
		t.Errorf("Silo gone: %d %v", st, out)
	}
}

// Signing in with a password: each way Silo or the account can say no.
func TestSiloSignInPasswordRefused(t *testing.T) {
	h := newHarness(t)
	// Many sign-ins in one test: the limits are not what it tests.
	h.app.ipLimit, h.app.passwordLimit = newRateLimiter(1000, time.Minute), newRateLimiter(1000, time.Minute)
	silo := newFakeSiloAuth(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	form := `{"silo":"` + silo.srv.URL + `","name":"Den","username":"admin","password":"right-pass"}`
	if st, _ := h.do(c, "POST", "/api/silo/signin/password", `{"silo":"`+silo.srv.URL+`","name":"Den","username":" ","password":"x"}`, true); st != 422 {
		t.Errorf("no username: %d", st)
	}
	for _, tc := range []struct {
		set    func(f *fakeSiloAuth)
		status int
		want   string
	}{
		{func(f *fakeSiloAuth) { f.loginStatus = 429 }, 429, "paused sign-ins"},
		{func(f *fakeSiloAuth) { f.loginStatus = 500 }, 502, "answer from Silo"},
		{func(f *fakeSiloAuth) { f.noToken = true }, 502, "does not answer like Silo"},
		{func(f *fakeSiloAuth) { f.mustChange = true }, 422, "must change its password"},
		{func(f *fakeSiloAuth) { f.mainPin = true }, 422, "has a PIN"},
		{func(f *fakeSiloAuth) { f.pluginsCode = 403 }, 422, "cannot manage plug-ins"},
		{func(f *fakeSiloAuth) { f.pluginsCode = 500 }, 422, "answer from Silo"},
		{func(f *fakeSiloAuth) { f.pluginOff = true }, 422, "turned off in Silo"},
		{func(f *fakeSiloAuth) { f.keyStatus = 403 }, 422, "may not make an API key"},
		{func(f *fakeSiloAuth) { f.keyStatus = 500 }, 422, "No keys for you"},
	} {
		silo.set((*fakeSiloAuth).clear)
		silo.set(tc.set)
		if st, out := h.do(c, "POST", "/api/silo/signin/password", form, true); st != tc.status || !strings.Contains(fmt.Sprint(out["error"]), tc.want) {
			t.Errorf("%s: %d %v", tc.want, st, out)
		}
	}
	if n := len(h.servers(c)); n != 0 {
		t.Fatalf("%d servers left behind", n)
	}
	// The plug-in on the list's second page is found.
	silo.set(func(f *fakeSiloAuth) { f.clear(); f.paged = true })
	if st, out := h.do(c, "POST", "/api/silo/signin/password", form, true); st != 200 || out["status"] != "connected" {
		t.Errorf("second page: %d %v", st, out)
	}
	// No more servers than allowed.
	for i := 0; i < maxServers; i++ {
		h.app.store.CreateServer(context.Background(), int64(h.me(c)["id"].(float64)), fmt.Sprintf("S%d", i), fmt.Sprintf("h%d", i), nil, false)
	}
	if st, _ := h.do(c, "POST", "/api/silo/signin/password", form, true); st != 409 {
		t.Errorf("too many servers: %d", st)
	}
}

// Why an address could not be reached, in plain words.
func TestPlainNetError(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("x: %w", errPrivate):                      "private network",
		context.DeadlineExceeded:                             "did not answer in time",
		&net.DNSError{Err: "no such host"}:                   "name was not found",
		&net.OpError{Op: "dial", Err: errors.New("refused")}: "refused or dropped",
		errors.New("odd"):                                    "the request failed",
	} {
		if got := plainNetError(err); !strings.Contains(got, want) {
			t.Errorf("%v: %q", err, got)
		}
	}
	if got := (&siloError{status: 418}).Error(); got != "unexpected answer from Silo (status 418)" {
		t.Errorf("no detail: %q", got)
	}
}
