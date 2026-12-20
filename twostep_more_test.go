package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Settings › Security shows the state, makes new recovery codes (the old
// ones stop working), and refuses what does not fit.
func TestTwoStepSettings(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.app.store.db.Exec(`UPDATE users SET username = 'luke' WHERE email = 'owner@x.test'`)
	if st, out := h.do(c, "GET", "/api/account/two-step", "", false); st != 200 || out["enabled"] != false {
		t.Fatalf("off: %d %v", st, out)
	}
	// Turning it on without setting it up first, or with bad JSON.
	if st, _ := h.do(c, "POST", "/api/account/two-step/enable", `{"code":"123456"}`, true); st != 409 {
		t.Errorf("enable before setup: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/enable", `{"code":`, true); st != 400 {
		t.Errorf("enable with bad JSON: %d", st)
	}
	st, setup := h.do(c, "POST", "/api/account/two-step/setup", "", true)
	if st != 200 || !strings.HasPrefix(fmt.Sprint(setup["uri"]), "otpauth://totp/BadgARR:luke?") {
		t.Fatalf("setup names the username: %d %v", st, setup["uri"])
	}
	key, _ := b32.DecodeString(strings.ReplaceAll(fmt.Sprint(setup["secret"]), " ", ""))
	step := time.Now().Unix() / totpPeriod
	_, on := h.do(c, "POST", "/api/account/two-step/enable", `{"code":"`+totpCode(key, step)+`"}`, true)
	codes, _ := on["recoveryCodes"].([]any)
	if len(codes) != 10 {
		t.Fatalf("enable: %v", on)
	}
	if st, out := h.do(c, "GET", "/api/account/two-step", "", false); st != 200 || out["enabled"] != true || out["recoveryLeft"] != float64(10) || out["enabledAt"] == nil {
		t.Fatalf("on: %d %v", st, out)
	}
	// New recovery codes take a code; the old ones stop working.
	if st, _ := h.do(c, "POST", "/api/account/two-step/recovery", `{"code":"000000"}`, true); st != 422 {
		t.Errorf("new codes with a wrong code: %d", st)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/recovery", `{"code":`, true); st != 400 {
		t.Errorf("new codes with bad JSON: %d", st)
	}
	st, fresh := h.do(c, "POST", "/api/account/two-step/recovery", `{"code":"`+fmt.Sprint(codes[0])+`"}`, true)
	newCodes, _ := fresh["recoveryCodes"].([]any)
	if st != 200 || len(newCodes) != 10 || newCodes[0] == codes[0] {
		t.Fatalf("new codes: %d %v", st, fresh)
	}
	if st, _ := h.do(c, "POST", "/api/account/two-step/disable", `{"code":"`+fmt.Sprint(codes[1])+`"}`, true); st != 422 {
		t.Errorf("an old recovery code still works: %d", st)
	}
	if st, out := h.do(c, "GET", "/api/account/two-step", "", false); st != 200 || out["recoveryLeft"] != float64(10) {
		t.Errorf("after new codes: %v", out)
	}
	// Too many attempts: each step is refused with 429.
	h.app.ipLimit = newRateLimiter(0, time.Minute)
	for _, c2 := range []struct{ path, body string }{
		{"/api/account/two-step/recovery", `{"code":"000000"}`},
		{"/api/account/two-step/enable", `{"code":"000000"}`},
	} {
		if st, _ := h.do(c, "POST", c2.path, c2.body, true); st != 429 {
			t.Errorf("%s over the limit: %d", c2.path, st)
		}
	}
	if st, _ := h.do(newClient(), "POST", "/auth/two-step", `{"code":"000000"}`, true); st != 429 {
		t.Errorf("sign-in code over the limit: %d", st)
	}
	if st, _ := h.do(newClient(), "POST", "/auth/two-step", `{"code":`, true); st != 400 {
		t.Errorf("sign-in code with bad JSON: %d", st)
	}
}

// "badgarr two-step-off" lets a locked-out person in again, by email or
// username.
func TestTwoStepOffCommand(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	h.app.store.db.Exec(`UPDATE users SET username = 'luke' WHERE email = 'owner@x.test'`)
	_, setup := h.do(c, "POST", "/api/account/two-step/setup", "", true)
	key, _ := b32.DecodeString(strings.ReplaceAll(fmt.Sprint(setup["secret"]), " ", ""))
	h.do(c, "POST", "/api/account/two-step/enable", `{"code":"`+totpCode(key, time.Now().Unix()/totpPeriod)+`"}`, true)
	ctx := context.Background()
	u, _ := h.app.store.UserByEmail(ctx, "owner@x.test")
	if on, _ := h.app.store.TwoStepOn(ctx, u.ID); !on {
		t.Fatal("two-step is not on")
	}
	t.Setenv("BADGARR_DATA", h.app.store.dir)
	if err := twoStepOffCommand("nobody@x.test"); err == nil || !strings.Contains(err.Error(), "no account") {
		t.Errorf("an unknown account: %v", err)
	}
	if err := twoStepOffCommand("luke"); err != nil {
		t.Fatal(err)
	}
	if on, _ := h.app.store.TwoStepOn(ctx, u.ID); on {
		t.Error("two-step is still on")
	}
	if err := twoStepOffCommand("Owner@X.test"); err != nil {
		t.Errorf("by email: %v", err)
	}
}
