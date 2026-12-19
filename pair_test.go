package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPairing(t *testing.T) {
	h := newHarness(t)
	owner, other, plugin := newClient(), newClient(), newClient()
	h.signIn(owner, "owner@x.test")
	h.signIn(other, "friend@x.test")

	st, prof := h.do(owner, "POST", "/api/profiles", `{"name":"Prism","data":{"badgeSize":0.6,"manageRatings":true,
	  "ratings":[{"id":"rating_imdb","enabled":true,"logo":"IMDb"},{"id":"rating_rt","enabled":false,"logo":""}],
	  "assignments":[{"target":"resolution|2160p","name":"4K","imageURL":"https://example.com/4k.png"}]}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	pid := int64(prof["id"].(float64))
	for _, bad := range []string{`"badgeSize":3`, `"ratings":[{"id":"rating_nope","enabled":true}]`, `"ratings":[{"id":"rating_imdb","logo":"Nope"}]`, `"ratings":[{"id":"rating_imdb","position":"middle"}]`} {
		if st, _ := h.do(owner, "POST", "/api/profiles", `{"name":"Bad","data":{`+bad+`,"assignments":[]}}`, true); st != 422 {
			t.Errorf("profile with %s accepted: %d", bad, st)
		}
	}

	// The plug-in starts without cookies or the browser header.
	st, start := h.do(plugin, "POST", "/pair/start", `{"name":"Living room Silo","plugin":"0.3.0","silo":"https://silo.example"}`, false)
	if st != 201 {
		t.Fatalf("pair start: %d %v", st, start)
	}
	device, userCode := start["deviceCode"].(string), start["userCode"].(string)
	digits := strings.ReplaceAll(userCode, "-", "")
	if len(digits) != 8 || start["verifyUrl"] != "http://localhost:7979/#/pair?code="+digits || start["interval"].(float64) != 5 {
		t.Fatalf("pair start answer: %v", start)
	}
	poll := func() map[string]any {
		st, out := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"`+device+`"}`, false)
		if st != 200 {
			t.Fatalf("poll: %d %v", st, out)
		}
		return out
	}
	if p := poll(); p["status"] != "pending" || p["link"] != nil {
		t.Fatalf("poll before approval: %v", p)
	}
	if st, _ := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"bgp_nope"}`, false); st != 404 {
		t.Fatalf("unknown device code: %d", st)
	}

	// The approval page.
	if st, _ := h.do(plugin, "GET", "/api/pair?code="+digits, "", false); st != 401 {
		t.Fatalf("lookup without sign-in: %d", st)
	}
	st, req := h.do(owner, "GET", "/api/pair?code="+userCode, "", false)
	if st != 200 || req["name"] != "Living room Silo" || req["status"] != "pending" || req["silo"] != "https://silo.example" || !strings.HasSuffix(req["ip"].(string), "x") {
		t.Fatalf("lookup: %d %v", st, req)
	}
	if st, _ := h.do(owner, "GET", "/api/pair?code=12", "", false); st != 422 {
		t.Fatalf("short code: %d", st)
	}
	if st, _ := h.do(other, "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","profileId":%d}`, digits, pid), true); st != 422 {
		t.Fatalf("approve with someone else's profile: %d", st)
	}
	st, ap := h.do(owner, "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","profileId":%d,"locked":true}`, digits, pid), true)
	if st != 200 {
		t.Fatalf("approve: %d %v", st, ap)
	}
	if st, _ := h.do(owner, "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s"}`, digits), true); st != 409 {
		t.Fatalf("second approval: %d", st)
	}

	// The plug-in collects its link once.
	got := poll()
	link, _ := got["link"].(string)
	if got["status"] != "approved" || !strings.HasPrefix(link, "http://localhost:7979/sync/bgr_") || got["server"] != "Living room Silo" || got["profile"] != "Prism" {
		t.Fatalf("collect: %v", got)
	}
	// The answer may have been lost: the same device code gets the same
	// link again for a short while, and only then hears "consumed".
	if again := poll(); again["status"] != "approved" || again["link"] != link {
		t.Fatalf("second collect within the recall window: %v", again)
	}
	h.app.recall.mu.Lock()
	for k := range h.app.recall.at {
		h.app.recall.at[k] = time.Now().Add(-pairRecallFor)
	}
	h.app.recall.mu.Unlock()
	if again := poll(); again["status"] != "consumed" || again["link"] != nil {
		t.Fatalf("collect after the recall window: %v", again)
	}
	link = strings.Replace(link, "http://localhost:7979", h.srv.URL, 1)
	st, _, payload := syncGet(t, link, "")
	if st != 200 {
		t.Fatalf("sync with the paired link: %d", st)
	}
	apply := payload["apply"].(map[string]any)
	if apply["badgeSize"] != 0.6 || len(apply["ratings"].([]any)) != 2 || payload["server"] != "Living room Silo" || payload["locked"] != true {
		t.Fatalf("payload: %v", payload)
	}

	// Pairing an existing server gives it a new link; the old one stops
	// only once the plug-in collects the new one.
	serverID := int64(ap["server"].(map[string]any)["id"].(float64))
	_, start2 := h.do(plugin, "POST", "/pair/start", `{"name":"Again"}`, false)
	code2 := strings.ReplaceAll(start2["userCode"].(string), "-", "")
	if st, out := h.do(owner, "POST", "/api/pair/approve", fmt.Sprintf(`{"code":"%s","serverId":%d,"name":"Living room","profileId":%d,"locked":false}`, code2, serverID, pid), true); st != 200 {
		t.Fatalf("approve for an existing server: %d %v", st, out)
	}
	if st, _, _ := syncGet(t, link, ""); st != 200 {
		t.Fatalf("old link stopped before collection: %d", st)
	}
	_, got2 := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"`+start2["deviceCode"].(string)+`"}`, false)
	if got2["status"] != "approved" || got2["server"] != "Living room" {
		t.Fatalf("collect for an existing server: %v", got2)
	}
	if st, _, _ := syncGet(t, link, ""); st != 404 {
		t.Fatalf("old link still works: %d", st)
	}
	_, list := h.do(owner, "GET", "/api/servers", "", false)
	if n := len(list["servers"].([]any)); n != 1 {
		t.Fatalf("servers after re-pairing: %d", n)
	}

	// Denying.
	_, start3 := h.do(plugin, "POST", "/pair/start", `{}`, false)
	code3 := start3["userCode"].(string)
	if st, _ := h.do(owner, "POST", "/api/pair/deny", `{"code":"`+code3+`"}`, true); st != 200 {
		t.Fatalf("deny: %d", st)
	}
	_, got3 := h.do(plugin, "POST", "/pair/poll", `{"deviceCode":"`+start3["deviceCode"].(string)+`"}`, false)
	if got3["status"] != "denied" {
		t.Fatalf("after deny: %v", got3)
	}
	if st, _ := h.do(owner, "POST", "/api/pair/approve", `{"code":"`+code3+`"}`, true); st != 409 {
		t.Fatalf("approve after deny: %d", st)
	}
}

func TestProfilePositions(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	for _, bad := range []string{`{"nope":"top-left"}`, `{"hdr":"top-right"}`} {
		if st, _ := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[],"positions":`+bad+`}}`, true); st != 422 {
			t.Errorf("positions %s accepted: %d", bad, st)
		}
	}
	st, prof := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[],"positions":{"hdr":"bottom-right","audio":"left-edge"}}}`, true)
	if st != 200 {
		t.Fatalf("profile: %d %v", st, prof)
	}
	_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"S","profileId":%v}`, prof["id"]), true)
	link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	_, _, payload := syncGet(t, link, "")
	p := payload["apply"].(map[string]any)["positions"].(map[string]any)
	if p["hdr"] != "bottom-right" || p["audio"] != "left-edge" {
		t.Fatalf("payload positions: %v", p)
	}
	// A badge the profile never moved goes where the profile page shows it
	// (its default), so one Silo kept elsewhere moves there too. The on-or-off
	// badges have no place on the page and are left as Silo has them.
	if p["audio_channels"] != "top-left" || p["container"] != "bottom-left" || p["studio"] != "bottom-right" || p["show_status"] != "right-edge" {
		t.Errorf("default places not sent: %v", p)
	}
	if _, ok := p["year"]; ok {
		t.Errorf("an on-or-off badge got a place: %v", p["year"])
	}

	// The badge order: known badges and rating badges, each once.
	for _, bad := range []string{`["nope"]`, `["audio","audio"]`} {
		if st, _ := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[],"order":`+bad+`}}`, true); st != 422 {
			t.Errorf("order %s accepted: %d", bad, st)
		}
	}
	if st, _ := h.do(c, "PUT", fmt.Sprintf("/api/profiles/%v", prof["id"]), `{"name":"P","data":{"assignments":[],"order":["audio","rating_imdb","resolution"]}}`, true); st != 200 {
		t.Fatalf("profile with an order: %d", st)
	}
	_, _, payload = syncGet(t, link, "")
	if got := fmt.Sprint(payload["apply"].(map[string]any)["order"]); got != "[audio rating_imdb resolution]" {
		t.Errorf("payload order: %s", got)
	}
}
