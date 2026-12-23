package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

const goodPassword = "a long passphrase"

// invited is a server with its admin signed in, and a mail server set up.
func invited(t *testing.T) (*harness, *http.Client) {
	t.Helper()
	h := newHarness(t)
	h.app.cfg.SMTPHost, h.app.cfg.SMTPFrom = "mail.x.test", "badgarr@x.test"
	owner := newClient()
	if st := h.signIn(owner, "owner@x.test"); st != 200 {
		t.Fatalf("the owner's sign-in: %d", st)
	}
	h.do(owner, "PUT", "/api/account", `{"name":"","username":"owner"}`, true)
	return h, owner
}

// calm lets a test make more requests than one address may.
func (h *harness) calm() { h.app.ipLimit = newRateLimiter(100000, time.Minute) }

func (h *harness) invite(c *http.Client, body string) map[string]any {
	h.t.Helper()
	st, out := h.do(c, "POST", "/api/invites", body, true)
	if st != 200 {
		h.t.Fatalf("invite %s: %d %v", body, st, out)
	}
	return out
}

// token is the invitation in a link.
func token(t *testing.T, out map[string]any) string {
	t.Helper()
	link, _ := out["link"].(string)
	_, tok, ok := strings.Cut(link, "/#/signup?invite=")
	if !ok || !strings.HasPrefix(link, "http://localhost:7979/#/") || len(tok) < 40 {
		t.Fatalf("link = %q", link)
	}
	return tok
}

func signupBody(name, email, invite string) string {
	return fmt.Sprintf(`{"username":%q,"email":%q,"password":%q,"invite":%q}`, name, email, goodPassword, invite)
}

// signUp goes all the way: the form, then the code from the email.
func (h *harness) signUp(c *http.Client, name, email, invite string) (int, map[string]any) {
	h.t.Helper()
	st, out := h.do(c, "POST", "/auth/signup/start", signupBody(name, email, invite), true)
	if st != 200 {
		return st, out
	}
	return h.do(c, "POST", "/auth/signup/verify", fmt.Sprintf(`{"signup":%q,"code":%q}`, out["signup"], h.mail.code(normEmail(email))), true)
}

func (h *harness) invites(c *http.Client) []map[string]any {
	h.t.Helper()
	st, out := h.do(c, "GET", "/api/invites", "", false)
	if st != 200 {
		h.t.Fatalf("list: %d %v", st, out)
	}
	var list []map[string]any
	for _, i := range out["invites"].([]any) {
		list = append(list, i.(map[string]any))
	}
	return list
}

func TestInviteCode(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	if _, me := h.do(newClient(), "GET", "/api/me", "", false); me["inviteOnly"] != true || me["passwordMin"] != float64(pwMin) {
		t.Fatalf("me = %v", me)
	}
	h.invite(owner, `{"kind":"code","code":"2BC2413CAD3F4780","label":"Beta testers","maxUses":2}`)
	// Someone signs up, typing it in small letters.
	ana := newClient()
	st, out := h.signUp(ana, "ana", "Ana@X.test", " 2bc2413cad3f4780 ")
	if st != 200 {
		t.Fatalf("sign-up: %d %v", st, out)
	}
	_, me := h.do(ana, "GET", "/api/me", "", false)
	u, _ := me["user"].(map[string]any)
	if u == nil || u["email"] != "ana@x.test" || u["username"] != "ana" || u["isAdmin"] != false {
		t.Fatalf("signed up as %v", me["user"])
	}
	// The password works from another browser.
	if st, _ := h.do(newClient(), "POST", "/auth/password", `{"login":"ana","password":"`+goodPassword+`"}`, true); st != 200 {
		t.Errorf("signing in with the new password: %d", st)
	}
	if st, _ := h.signUp(newClient(), "ben", "ben@x.test", "2BC2413CAD3F4780"); st != 200 {
		t.Fatalf("the second use: %d", st)
	}
	if st, out := h.signUp(newClient(), "cat", "cat@x.test", "2BC2413CAD3F4780"); st != 422 || out["field"] != "invite" || !strings.Contains(out["error"].(string), "used already") {
		t.Errorf("a third use of two: %d %v", st, out)
	}
	i := h.invites(owner)[0]
	if i["code"] != "2BC2413CAD3F4780" || i["label"] != "Beta testers" || i["uses"] != 2.0 || i["status"] != "used" || i["by"] != "owner" || fmt.Sprint(i["people"]) != "[ana ben]" {
		t.Errorf("the list: %v", i)
	}
}

func TestInviteLink(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	// Emailed: with the note and the link, for that address only.
	out := h.invite(owner, `{"kind":"link","email":"Dan@X.test","note":"Hey,\r\nset yourself up\u0007 whenever.","send":true}`)
	tok := token(t, out)
	if out["sent"] != true || out["problem"] != nil {
		t.Errorf("sent: %v", out)
	}
	if m := h.mail.last(); !strings.HasPrefix(m, "dan@x.test: You are invited to Badgarr\nowner invites you") || !strings.Contains(m, "Hey,\nset yourself up  whenever.") || !strings.Contains(m, "    "+out["link"].(string)+"\n") {
		t.Errorf("the email:\n%s", m)
	}
	// Its address is not kept, only a hash.
	var n int
	if err := h.app.store.db.QueryRow(`SELECT COUNT(*) FROM invites WHERE secret LIKE '%'||?||'%' OR code != ''`, tok).Scan(&n); err != nil || n != 0 {
		t.Errorf("the link's token is in the database: %d, %v", n, err)
	}
	// The sign-up page.
	st, page := h.do(newClient(), "POST", "/auth/invite", `{"invite":"`+tok+`"}`, true)
	if st != 200 || page["by"] != "owner" || page["email"] != "dan@x.test" || page["kind"] != "link" || page["note"] != "Hey,\nset yourself up  whenever." || page["admin"] != false {
		t.Errorf("the invitation's page: %d %v", st, page)
	}
	if st, out := h.signUp(newClient(), "eve", "eve@x.test", tok); st != 422 || !strings.Contains(out["error"].(string), "another email address") {
		t.Errorf("someone else's link: %d %v", st, out)
	}
	if st, out := h.signUp(newClient(), "dan", "dan@x.test", tok); st != 200 {
		t.Fatalf("sign-up: %d %v", st, out)
	}
	if st, _ := h.signUp(newClient(), "dan2", "dan2@x.test", tok); st != 422 {
		t.Errorf("a second use of a link: %d", st)
	}
	// An admin's, without an address.
	tok = token(t, h.invite(owner, `{"kind":"link","admin":true}`))
	fay := newClient()
	if st, out := h.signUp(fay, "fay", "fay@x.test", tok); st != 200 {
		t.Fatalf("an admin's sign-up: %d %v", st, out)
	}
	if st, _ := h.do(fay, "GET", "/api/invites", "", false); st != 200 {
		t.Errorf("fay is no admin: %d", st)
	}
	// After a week it is over.
	tok = token(t, h.invite(owner, `{"kind":"link"}`))
	if _, err := h.app.store.db.Exec(`UPDATE invites SET expires_at = ? WHERE uses = 0`, time.Now().Unix()-1); err != nil {
		t.Fatal(err)
	}
	if st, out := h.do(newClient(), "POST", "/auth/invite", `{"invite":"`+tok+`"}`, true); st != 422 || !strings.Contains(out["error"].(string), "expired") {
		t.Errorf("an old link: %d %v", st, out)
	}
	if i := h.invites(owner)[0]; i["status"] != "expired" {
		t.Errorf("the old link is %v", i["status"])
	}
	// The mail server is down: the link is there to send by hand.
	h.mail.broken = true
	if out := h.invite(owner, `{"kind":"link","email":"gus@x.test","send":true}`); out["sent"] != nil || out["problem"] == nil || token(t, out) == "" {
		t.Errorf("a failed email: %v", out)
	}
}

func TestInviteOffAndDeleted(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	i := h.invite(owner, `{"kind":"code","code":"friends-2026","maxUses":5}`)["invite"].(map[string]any)
	path := fmt.Sprintf("/api/invites/%v", i["id"])
	if st, _ := h.do(owner, "PUT", path, `{"active":false}`, true); st != 200 {
		t.Fatalf("off: %d", st)
	}
	if st, _ := h.signUp(newClient(), "ana", "ana@x.test", "friends-2026"); st != 422 {
		t.Errorf("a code that is off: %d", st)
	}
	if got := h.invites(owner)[0]["status"]; got != "off" {
		t.Errorf("status %v", got)
	}
	h.do(owner, "PUT", path, `{"active":true}`, true)
	ana := newClient()
	if st, _ := h.signUp(ana, "ana", "ana@x.test", "friends-2026"); st != 200 {
		t.Errorf("on again: %d", st)
	}
	// Turned off between the form and the code: no account.
	c := newClient()
	_, out := h.do(c, "POST", "/auth/signup/start", signupBody("ben", "ben@x.test", "friends-2026"), true)
	h.do(owner, "PUT", path, `{"active":false}`, true)
	if st, res := h.do(c, "POST", "/auth/signup/verify", fmt.Sprintf(`{"signup":%q,"code":%q}`, out["signup"], h.mail.code("ben@x.test")), true); st != 409 || !strings.Contains(res["error"].(string), "no longer be used") {
		t.Errorf("off meanwhile: %d %v", st, res)
	}
	if _, err := h.app.store.UserByEmail(context.Background(), "ben@x.test"); err == nil {
		t.Error("an account was made all the same")
	}
	// Deleted: gone from the list; the account stays.
	if st, _ := h.do(owner, "DELETE", path, "", true); st != 200 || len(h.invites(owner)) != 0 {
		t.Errorf("deleting: %d", st)
	}
	if st, _ := h.do(ana, "GET", "/api/favorites", "", false); st != 200 {
		t.Errorf("ana after the code is gone: %d", st)
	}
	if st, out := h.do(newClient(), "POST", "/auth/invite", `{"invite":"friends-2026"}`, true); st != 422 || !strings.Contains(out["error"].(string), "this link") {
		t.Errorf("a link that is gone: %d %v", st, out)
	}
	for _, m := range []string{"PUT", "DELETE"} {
		if st, _ := h.do(owner, m, path, `{"active":true}`, true); st != 404 {
			t.Errorf("%s on what is gone: %d", m, st)
		}
	}
}

// The code in the email finishes the sign-up it was sent for, and nothing else.
func TestSignupVerify(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	h.invite(owner, `{"kind":"code","code":"friends-2026","maxUses":50}`)
	verify := func(c *http.Client, signup any, code string) int {
		st, _ := h.do(c, "POST", "/auth/signup/verify", fmt.Sprintf(`{"signup":%q,"code":%q}`, signup, code), true)
		return st
	}
	// Nobody is in before the code: not with the password, nor on the list.
	ana := newClient()
	_, first := h.do(ana, "POST", "/auth/signup/start", signupBody("ana", "ana@x.test", "friends-2026"), true)
	code := h.mail.code("ana@x.test")
	if st, _ := h.do(newClient(), "POST", "/auth/password", `{"login":"ana@x.test","password":"`+goodPassword+`"}`, true); st != 401 {
		t.Errorf("signing in unconfirmed: %d", st)
	}
	if i := h.invites(owner)[0]; i["uses"] != 0.0 {
		t.Errorf("used before it is confirmed: %v", i["uses"])
	}
	// The code is no sign-in code, and belongs to this sign-up.
	if st, _ := h.do(newClient(), "POST", "/auth/email/verify", `{"email":"ana@x.test","code":"`+code+`"}`, true); st != 401 {
		t.Errorf("a sign-up code signs in: %d", st)
	}
	mal := newClient() // tries to put another password on ana's address
	_, second := h.do(mal, "POST", "/auth/signup/start", strings.Replace(signupBody("mal", "ana@x.test", "friends-2026"), goodPassword, "mallory's password", 1), true)
	if st := verify(mal, second["signup"], code); st != 401 {
		t.Errorf("another sign-up's code: %d", st)
	}
	if st := verify(ana, "nothing", code); st != 401 {
		t.Errorf("no such sign-up: %d", st)
	}
	for _, bad := range []string{"", "12345", "1234567"} {
		if st := verify(ana, first["signup"], bad); st != 400 {
			t.Errorf("code %q: %d", bad, st)
		}
	}
	if st := verify(ana, first["signup"], code); st != 200 {
		t.Fatalf("the right one: %d", st)
	}
	if st := verify(ana, first["signup"], code); st != 401 {
		t.Errorf("the same code again: %d", st)
	}
	// An address with an account: the same answer, no code, a note by email.
	before := h.mail.code("ana@x.test")
	st, out := h.do(newClient(), "POST", "/auth/signup/start", signupBody("ana3", "owner@x.test", "friends-2026"), true)
	if st != 200 || out["signup"] == nil || h.mail.code("ana@x.test") != before || !strings.HasPrefix(h.mail.last(), "owner@x.test: You already have") {
		t.Errorf("an address in use: %d %v; %q", st, out, h.mail.last())
	}
	// Taken between the form and the code.
	b, c := newClient(), newClient()
	_, sb := h.do(b, "POST", "/auth/signup/start", signupBody("Same", "b@x.test", "friends-2026"), true)
	_, sc := h.do(c, "POST", "/auth/signup/start", signupBody("same", "c@x.test", "friends-2026"), true)
	if st := verify(b, sb["signup"], h.mail.code("b@x.test")); st != 200 {
		t.Fatalf("b: %d", st)
	}
	uses := h.invites(owner)[0]["uses"]
	if st := verify(c, sc["signup"], h.mail.code("c@x.test")); st != 409 || h.invites(owner)[0]["uses"] != uses {
		t.Errorf("a name taken meanwhile: %d, uses %v then %v", st, uses, h.invites(owner)[0]["uses"])
	}
	// Too late.
	_, late := h.do(c, "POST", "/auth/signup/start", signupBody("late", "late@x.test", "friends-2026"), true)
	if _, err := h.app.store.db.Exec(`UPDATE signups SET expires_at = 1`); err != nil {
		t.Fatal(err)
	}
	if st := verify(c, late["signup"], h.mail.code("late@x.test")); st != 401 {
		t.Errorf("an old sign-up: %d", st)
	}
	h.app.store.Cleanup(context.Background())
	var n int
	if err := h.app.store.db.QueryRow(`SELECT COUNT(*) FROM signups`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d old sign-ups are kept, %v", n, err)
	}
}

func TestSignupForm(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	h.invite(owner, `{"kind":"code","code":"friends-2026","maxUses":50}`)
	for field, body := range map[string]string{
		"username": signupBody("a", "a@x.test", "friends-2026"),
		"email":    signupBody("ana", "not an address", "friends-2026"),
		"password": strings.Replace(signupBody("ana", "a@x.test", "friends-2026"), goodPassword, "short", 1),
		"invite":   signupBody("ana", "a@x.test", "wrong-code"),
	} {
		if st, out := h.do(newClient(), "POST", "/auth/signup/start", body, true); st != 422 || out["field"] != field || out["error"] == "" {
			t.Errorf("%s: %d %v", field, st, out)
		}
	}
	if st, out := h.do(newClient(), "POST", "/auth/signup/start", signupBody("OWNER", "a@x.test", "friends-2026"), true); st != 422 || out["error"] != errUsernameTaken.Error() {
		t.Errorf("a name in use: %d %v", st, out)
	}
	// Without an invitation nobody learns which names or addresses are in use.
	for _, body := range []string{signupBody("owner", "a@x.test", ""), signupBody("ana", "owner@x.test", ""), signupBody("ana", "friend@x.test", " ")} {
		if st, out := h.do(newClient(), "POST", "/auth/signup/start", body, true); st != 422 || out["field"] != "invite" || out["error"] != errInviteNeeded.Error() {
			t.Errorf("no invitation, %s: %d %v", body, st, out)
		}
	}
	for _, p := range []string{"/auth/signup/start", "/auth/signup/verify", "/auth/invite"} {
		if st, _ := h.do(newClient(), "POST", p, "no", true); st != 400 {
			t.Errorf("%s with nonsense: %d", p, st)
		}
		if st, _ := h.do(newClient(), "POST", p, "{}", false); st != 403 {
			t.Errorf("%s from another site: %d", p, st)
		}
	}
	// Guessing is slow, and an address gets few codes.
	for i := 0; i < codesPerWindow; i++ {
		h.do(newClient(), "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026"), true)
	}
	if st, _ := h.do(newClient(), "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026"), true); st != 429 {
		t.Errorf("code flood: %d", st)
	}
	h.app.ipLimit = newRateLimiter(1, time.Hour)
	h.do(newClient(), "POST", "/auth/invite", `{"invite":"guess-1"}`, true)
	for _, p := range []string{"/auth/invite", "/auth/signup/start", "/auth/signup/verify"} {
		if st, _ := h.do(newClient(), "POST", p, `{"code":"123456"}`, true); st != 429 {
			t.Errorf("%s: guess on guess: %d", p, st)
		}
	}
}

// Sign-ups without an invitation: when they are open, and for the first
// account, which is the admin.
func TestSignupOpen(t *testing.T) {
	h := newHarness(t)
	h.calm()
	if _, me := h.do(newClient(), "GET", "/api/me", "", false); me["inviteOnly"] != false {
		t.Errorf("before the first account: %v", me["inviteOnly"])
	}
	first := newClient()
	if st, out := h.signUp(first, "first", "first@x.test", ""); st != 200 || out["user"].(map[string]any)["isAdmin"] != true {
		t.Fatalf("the first account: %d %v", st, out)
	}
	if st, _ := h.signUp(newClient(), "next", "next@x.test", ""); st != 422 {
		t.Errorf("the next, while closed: %d", st)
	}
	h.app.cfg.Signups = "open"
	if st, out := h.signUp(newClient(), "next", "next@x.test", ""); st != 200 || out["user"].(map[string]any)["isAdmin"] != false {
		t.Errorf("the next, while open: %d %v", st, out)
	}
	if st, _ := h.signUp(newClient(), "third", "third@x.test", "no-such-code"); st != 422 {
		t.Errorf("a wrong code while open: %d", st)
	}
	// Two first accounts at once: one is the admin, the other needs an invitation.
	h2 := newHarness(t)
	a, b := newClient(), newClient()
	_, sa := h2.do(a, "POST", "/auth/signup/start", signupBody("aaa", "a@x.test", ""), true)
	_, sb := h2.do(b, "POST", "/auth/signup/start", signupBody("bbb", "b@x.test", ""), true)
	h2.do(a, "POST", "/auth/signup/verify", fmt.Sprintf(`{"signup":%q,"code":%q}`, sa["signup"], h2.mail.code("a@x.test")), true)
	if st, _ := h2.do(b, "POST", "/auth/signup/verify", fmt.Sprintf(`{"signup":%q,"code":%q}`, sb["signup"], h2.mail.code("b@x.test")), true); st != 409 {
		t.Errorf("the second first account: %d", st)
	}
}

func TestInviteAdmins(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	friend := newClient()
	h.signIn(friend, "friend@x.test")
	for _, r := range [][3]string{{"GET", "/api/invites", ""}, {"POST", "/api/invites", `{"kind":"link","admin":true}`}, {"PUT", "/api/invites/1", `{"active":true}`}, {"DELETE", "/api/invites/1", ""}} {
		if st, _ := h.do(friend, r[0], r[1], r[2], true); st != 403 {
			t.Errorf("a member's %s: %d", r[0], st)
		}
		if st, _ := h.do(newClient(), r[0], r[1], r[2], true); st != 401 {
			t.Errorf("nobody's %s: %d", r[0], st)
		}
	}
	long := strings.Repeat("x", maxNote+1)
	h.invite(owner, `{"kind":"code","code":"Twice-Used","maxUses":1}`)
	for body, field := range map[string]string{
		`{"kind":"code","code":"abc","maxUses":1}`:                                        "code",
		`{"kind":"code","code":"with spaces","maxUses":1}`:                                "code",
		`{"kind":"code","code":"TWICE-used","maxUses":1}`:                                 "code",
		`{"kind":"code","code":"abcdef","maxUses":0}`:                                     "maxUses",
		`{"kind":"code","code":"abcdef","maxUses":1001}`:                                  "maxUses",
		`{"kind":"code","code":"abcdef","maxUses":1,"label":"` + long[:maxLabel+1] + `"}`: "label",
		`{"kind":"link","note":"` + long + `"}`:                                           "note",
		`{"kind":"link","email":"nope"}`:                                                  "email",
		`{"kind":"link","send":true}`:                                                     "email",
		`{"kind":"link","email":"friend@x.test","send":true}`:                             "email",
	} {
		if st, out := h.do(owner, "POST", "/api/invites", body, true); st != 422 || out["field"] != field {
			t.Errorf("%.60s: %d %v", body, st, out)
		}
	}
	for _, body := range []string{"no", `{"kind":"other"}`} {
		if st, _ := h.do(owner, "POST", "/api/invites", body, true); st != 400 {
			t.Errorf("%s: %d", body, st)
		}
	}
	if st, _ := h.do(owner, "PUT", "/api/invites/1", "no", true); st != 400 {
		t.Errorf("PUT nonsense: %d", st)
	}
	// Without a mail server only the link can be had.
	h.app.cfg.SMTPHost = ""
	if st, out := h.do(owner, "POST", "/api/invites", `{"kind":"link","email":"new@x.test","send":true}`, true); st != 422 || !strings.Contains(out["error"].(string), "no mail server") {
		t.Errorf("email without a server: %d %v", st, out)
	}
	if _, out := h.do(owner, "GET", "/api/invites", "", false); out["canEmail"] != false {
		t.Errorf("canEmail = %v", out["canEmail"])
	}
	// Not without end.
	if _, err := h.app.store.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO invites (kind, secret, max_uses, created_at) SELECT 'link', 's' || i, 1, 1 FROM n`, maxInvites); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.do(owner, "POST", "/api/invites", `{"kind":"link"}`, true); st != 409 {
		t.Errorf("one too many: %d", st)
	}
	// The one who invited can go; the invitation stays.
	if _, err := h.app.store.db.Exec(`DELETE FROM users WHERE email = 'owner@x.test'`); err != nil {
		t.Fatal(err)
	}
	if i, err := h.app.store.InviteBySecret(context.Background(), "twice-used"); err != nil || i.By != "" {
		t.Errorf("without its maker: %+v, %v", i, err)
	}
}

func TestInviteDatabaseFailures(t *testing.T) {
	for _, tc := range []struct{ drop, method, path, body string }{
		{"invites", "GET", "/api/invites", ""},
		{"invite_uses", "GET", "/api/invites", ""},
		{"invites", "POST", "/api/invites", `{"kind":"link"}`},
		{"invites", "PUT", "/api/invites/1", `{"active":true}`},
		{"invites", "POST", "/auth/invite", `{"invite":"friends-2026"}`},
		{"invites", "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026")},
		{"email_codes", "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026")},
		{"signups", "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026")},
		{"signups", "POST", "/auth/signup/verify", `{"signup":"x","code":"123456"}`},
		{"passwords", "POST", "/auth/signup/verify", ""},
		{"invite_uses", "POST", "/auth/signup/verify", ""},
	} {
		h, owner := invited(t)
		h.calm()
		h.invite(owner, `{"kind":"code","code":"friends-2026","maxUses":5}`)
		c, body := owner, tc.body
		if strings.HasPrefix(tc.path, "/auth/") {
			c = newClient()
		}
		if body == "" && tc.method == "POST" {
			_, out := h.do(c, "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026"), true)
			body = fmt.Sprintf(`{"signup":%q,"code":%q}`, out["signup"], h.mail.code("a@x.test"))
		}
		if _, err := h.app.store.db.Exec(`PRAGMA foreign_keys = OFF; DROP TABLE ` + tc.drop); err != nil {
			t.Fatal(err)
		}
		st, out := h.do(c, tc.method, tc.path, body, true)
		if msg, _ := out["error"].(string); st != 500 || strings.Contains(msg, "SQL") || strings.Contains(msg, tc.drop) {
			t.Errorf("%s %s without %s: %d %v", tc.method, tc.path, tc.drop, st, out)
		}
	}
}

type codeOnlyMailer struct{}

func (codeOnlyMailer) SendCode(context.Context, string, string) error {
	return fmt.Errorf("relay down")
}

func TestSignupMail(t *testing.T) {
	h, owner := invited(t)
	h.calm()
	h.invite(owner, `{"kind":"code","code":"friends-2026","maxUses":5}`)
	h.app.mailer = codeOnlyMailer{}
	if st, _ := h.do(newClient(), "POST", "/auth/signup/start", signupBody("ana", "a@x.test", "friends-2026"), true); st != 502 {
		t.Errorf("a code that cannot be sent: %d", st)
	}
	// An address with an account answers alike when its note cannot be sent.
	if st, _ := h.do(newClient(), "POST", "/auth/signup/start", signupBody("ana", "owner@x.test", "friends-2026"), true); st != 200 {
		t.Errorf("a note that cannot be sent: %d", st)
	}
	if err := (logMailer{}).SendMessage(context.Background(), "a@x.test", "Subject", []string{"secret link"}); err != nil {
		t.Error(err)
	}
	// By SMTP, with Badgarr's signature.
	addr, got := fakeRelay(t, false)
	m := smtpMailer{cfg: &Config{SMTPHost: "localhost", SMTPPort: 587, SMTPFrom: "badgarr@x.test"}, dial: func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
	if err := m.SendMessage(context.Background(), "a@x.test", "You are invited to Badgarr", []string{"hello"}); err != nil || !strings.Contains(strings.Join(got(), " "), "DATA") {
		t.Errorf("by SMTP: %v, %v", err, got())
	}
	before := len(got())
	if err := m.SendSignupCode(context.Background(), "a@x.test", "123456"); err != nil || !strings.Contains(strings.Join(got()[before:], " "), "DATA") {
		t.Errorf("a sign-up code by SMTP: %v, %v", err, got())
	}
	// Signing up gets the email for new accounts, not the one for signing in.
	sm := &signupOnlyMailer{fakeMailer: fakeMailer{sent: map[string]string{}}}
	h.app.mailer = sm
	if st, _ := h.do(newClient(), "POST", "/auth/signup/start", signupBody("bea", "bea@x.test", "friends-2026"), true); st != 200 || sm.to != "bea@x.test" || sm.code("bea@x.test") != "" {
		t.Errorf("the email of a sign-up: %d, to %q", st, sm.to)
	}
}

// signupOnlyMailer notes who gets the email for new accounts.
type signupOnlyMailer struct {
	fakeMailer
	to string
}

func (m *signupOnlyMailer) SendSignupCode(_ context.Context, to, _ string) error {
	m.to = to
	return nil
}
