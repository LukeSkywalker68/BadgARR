package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Password sign-in and Settings › Security refuse what does not fit, and a
// password sign-in stops for two-step sign-in when it is on.
func TestPasswordRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.app.store.db.Exec(`UPDATE users SET username = 'luke' WHERE email = 'owner@x.test'`)
	u := &User{Email: "owner@x.test", Username: "luke"}
	for pw, want := range map[string]string{
		"short":                      "at least",
		strings.Repeat("x", pwMax+1): "at most",
		strings.Repeat(" ", 20):      "more than spaces",
		"OWNER@x.test":               "other than your email",
		"Luke":                       "",
	} {
		got := passwordProblem(pw, u)
		if want == "" && len(pw) >= pwMin {
			continue
		}
		if !strings.Contains(got, want) {
			t.Errorf("%q: %q", pw, got)
		}
	}
	if got := passwordProblem("LUKE-luke-luke", &User{Email: "a@b.c", Username: "luke-luke-luke"}); got == "" {
		t.Error("the username as a password was accepted")
	}
	for body, want := range map[string]int{
		`{"login":`:                                   400,
		`{"login":"owner@x.test","password":""}`:      400,
		`{"login":"","password":"a long passphrase"}`: 400,
	} {
		if st, _ := h.do(newClient(), "POST", "/auth/password", body, true); st != want {
			t.Errorf("sign in with %s: %d, want %d", body, st, want)
		}
	}
	for _, c2 := range []struct{ method, path, body string }{
		{"PUT", "/api/account/password", `{"password":`},
		{"POST", "/api/account/password/remove", `{"current":`},
		{"PUT", "/api/account", `{"name":`},
	} {
		if st, _ := h.do(c, c2.method, c2.path, c2.body, true); st != 400 {
			t.Errorf("%s %s with bad JSON: %d", c2.method, c2.path, st)
		}
	}
	if st, _ := h.do(c, "PUT", "/api/account", `{"name":"`+strings.Repeat("n", 61)+`"}`, true); st != 422 {
		t.Errorf("a 61-character name: %d", st)
	}
	// A password, then two-step sign-in: the password sign-in stops there.
	if st, out := h.do(c, "PUT", "/api/account/password", `{"password":"a long passphrase"}`, true); st != 200 {
		t.Fatalf("set: %d %v", st, out)
	}
	_, setup := h.do(c, "POST", "/api/account/two-step/setup", "", true)
	key, _ := b32.DecodeString(strings.ReplaceAll(fmt.Sprint(setup["secret"]), " ", ""))
	h.do(c, "POST", "/api/account/two-step/enable", `{"code":"`+totpCode(key, time.Now().Unix()/totpPeriod)+`"}`, true)
	b := newClient()
	if st, out := h.do(b, "POST", "/auth/password", `{"login":"luke","password":"a long passphrase"}`, true); st != 200 || out["twoStep"] != true || h.me(b) != nil {
		t.Errorf("password sign-in with two-step on: %d %v", st, out)
	}
	// Changing it from an older sign-in: the current one, within the limits.
	h.app.store.db.Exec(`UPDATE sessions SET created_at = created_at - 3600`)
	if st, _ := h.do(c, "PUT", "/api/account/password", `{"current":"wrong one here","password":"another passphrase"}`, true); st != 422 {
		t.Errorf("a wrong current password: %d", st)
	}
	h.app.ipLimit = newRateLimiter(0, time.Minute)
	if st, _ := h.do(c, "PUT", "/api/account/password", `{"current":"a long passphrase","password":"another passphrase"}`, true); st != 429 {
		t.Errorf("over the limit: %d", st)
	}
	if st, _ := h.do(newClient(), "POST", "/auth/password", `{"login":"luke","password":"a long passphrase"}`, true); st != 429 {
		t.Errorf("sign-in over the limit: %d", st)
	}
}

// Other browsers signed out, counted; long text cut on a whole character.
func TestSignOutOthersCount(t *testing.T) {
	h := newHarness(t)
	main := newClient()
	h.signIn(main, "owner@x.test")
	for i := 0; i < 2; i++ {
		h.signIn(newClient(), "owner@x.test")
	}
	if st, out := h.do(main, "POST", "/api/sessions/others/sign-out", "", true); st != 200 || out["message"] != "Signed out 2 other browsers." {
		t.Errorf("two others: %d %v", st, out)
	}
	if st, _ := h.do(main, "DELETE", "/api/sessions/x", "", true); st != 404 {
		t.Errorf("an unknown session: %d", st)
	}
	if got := cut("héllo", 2); got != "h" || !utf8.ValidString(got) {
		t.Errorf("cut: %q", got)
	}
}
