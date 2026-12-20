package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Profiles past Silo's limits are refused with the limit named.
func TestProfileLimits(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	assign := func(n int, badge func(i int) string) string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf(`{"target":"%s|V%d","name":"V%d","imageURL":"https://example.com/%d.png"}`, badge(i), i, i, i))
		}
		return strings.Join(out, ",")
	}
	studio := func(int) string { return "studio" }
	most := len(BadgeLabels) * badgekit.MaxValueImages
	order := make([]string, badgekit.MaxOrder+1)
	for i := range order {
		order[i] = `"studio"`
	}
	for body, want := range map[string]string{
		`{"name":"P","data":{"assignments":[` + assign(badgekit.MaxValueImages+1, studio) + `]}}`: "Studio has 33 images and Silo keeps 32 a badge: set 1 of them back",
		`{"name":"P","data":{"assignments":[` + assign(most+1, studio) + `]}}`:                    fmt.Sprintf("at most %d badge values", most),
		`{"name":"P","data":{"assignments":[],"order":[` + strings.Join(order, ",") + `]}}`:       "the badge order names",
	} {
		if st, out := h.do(c, "POST", "/api/profiles", body, true); st != 422 || !strings.Contains(fmt.Sprint(out["error"]), want) {
			t.Errorf("%s: %d %v", want, st, out)
		}
	}
	// No more servers than allowed; a report that does not fit is refused.
	var link string
	for i := 0; i < maxServers; i++ {
		_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"S%d"}`, i), true)
		if i == 0 {
			link = strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
		}
	}
	if st, out := h.do(c, "POST", "/api/servers", `{"name":"One more"}`, true); st != 409 || !strings.Contains(fmt.Sprint(out["error"]), "the most Badgarr keeps") {
		t.Errorf("one server too many: %d %v", st, out)
	}
	resp, _ := http.Post(link+"/report", "application/json", strings.NewReader(`{"ok":true,"revision":"`+strings.Repeat("r", 65)+`"}`))
	if resp.StatusCode != 400 {
		t.Errorf("a long revision: %d", resp.StatusCode)
	}
	resp.Body.Close()
	// Log lines past the most kept: the newest stay.
	var entries []badgekit.LogEntry
	for i := 0; i < badgekit.MaxLogEntries+5; i++ {
		entries = append(entries, badgekit.LogEntry{Time: time.Now(), Level: "info", Msg: fmt.Sprintf("line %d", i)})
	}
	body, _ := json.Marshal(badgekit.LogReport{Entries: entries})
	resp, _ = http.Post(link+"/logs", "application/json", strings.NewReader(string(body)))
	resp.Body.Close()
	_, got := h.do(c, "GET", "/api/logs", "", false)
	for _, s := range got["servers"].([]any) {
		e, _ := s.(map[string]any)["entries"].([]any)
		if len(e) == 0 {
			continue
		}
		if len(e) != badgekit.MaxLogEntries || e[len(e)-1].(map[string]any)["msg"] != fmt.Sprintf("line %d", badgekit.MaxLogEntries+4) {
			t.Errorf("kept %d lines, last %v", len(e), e[len(e)-1])
		}
	}
	// The rating icons: bad JSON, and the add-on over its limit.
	if st, _ := h.do(c, "PUT", "/api/rating-icons", `{"icons":`, true); st != 400 {
		t.Errorf("rating icons with bad JSON: %d", st)
	}
	h.app.syncLimit = newRateLimiter(0, time.Minute)
	resp, _ = http.Get(h.srv.URL + "/rating-icons/bri_x.user.js")
	if resp.StatusCode != 429 {
		t.Errorf("the add-on over its limit: %d", resp.StatusCode)
	}
	resp.Body.Close()
}
