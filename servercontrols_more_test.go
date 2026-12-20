package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// What the preview says for each kind of change.
func TestPreviewOf(t *testing.T) {
	v := &Server{ID: 3, Name: "Den", Guard: true}
	if pv := previewOf(v, nil, nil); pv.Images != 0 || pv.First {
		t.Errorf("nothing to send: %+v", pv)
	}
	now := appliedOf(&badgekit.SyncPayload{
		Profile: &badgekit.SyncProfile{Name: "P"},
		Apply: &badgekit.Apply{
			Assignments: []badgekit.Assignment{
				{Target: "studio|A24", ImageURL: "https://example.com/a24.png"},
				{Target: "studio|HBO", ImageURL: "https://example.com/hbo-new.png"},
				{Target: "network|Netflix", ImageURL: "https://example.com/n.png"},
				{Target: "studio|Hidden", Blank: true},
			},
			Positions: map[string]string{"studio": "top-left"},
			BadgeOn:   map[string]bool{"studio": true, "network": false},
			BadgeSize: 3,
			Ratings:   []badgekit.RatingSetting{{ID: "rating_imdb", Enabled: true}},
		},
	})
	if now == nil || now.Profile != "P" || len(now.Images) != 3 || now.Ratings == "" {
		t.Fatalf("applied: %+v", now)
	}
	if pv := previewOf(v, nil, now); !pv.First || pv.Images != 3 {
		t.Errorf("first sync: %+v", pv)
	}
	before := &appliedState{
		Images:    map[string]string{"studio|HBO": "old", "studio|Gone": "x", "network|Netflix": now.Images["network|Netflix"]},
		Positions: map[string]string{"studio": "bottom-left"},
		BadgeOn:   map[string]bool{"studio": false, "network": true},
		Size:      2,
		Order:     []string{"network", "studio"},
	}
	pv := previewOf(v, before, now)
	if !slices.Equal(pv.Added, []string{badgekit.BadgeLabels["studio"] + ": A24"}) || !slices.Equal(pv.Changed, []string{badgekit.BadgeLabels["studio"] + ": HBO"}) ||
		len(pv.Removed) != 1 || len(pv.Moved) != 1 || !strings.HasSuffix(pv.Moved[0], "→ top-left") || !pv.Order ||
		!slices.Equal(pv.On, []string{badgekit.BadgeLabels["studio"]}) || !slices.Equal(pv.Off, []string{badgekit.BadgeLabels["network"]}) ||
		!slices.Equal(pv.Size, []float64{2, 3}) || !pv.Ratings {
		t.Errorf("changes: %+v", pv)
	}
	if appliedOf(nil) != nil || appliedOf(&badgekit.SyncPayload{}) != nil {
		t.Error("a payload without a profile applies something")
	}
	if l := valueLabel("mystery|x"); l != "mystery: x" {
		t.Errorf("an unknown badge's label: %q", l)
	}
}

// Server controls, Apply anyway and the preview refuse what does not fit.
func TestServerControlsRefusals(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	_, prof := h.do(c, "POST", "/api/profiles", `{"name":"P","data":{"assignments":[]}}`, true)
	_, bare := h.do(c, "POST", "/api/servers", `{"name":"Bare"}`, true)
	bareID := bare["server"].(map[string]any)["id"]
	h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":"Den","profileId":%v}`, prof["id"]), true)
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"PUT", "/api/servers/x/controls", `{}`, 400},
		{"PUT", fmt.Sprintf("/api/servers/%v/controls", bareID), `{"paused":`, 400},
		{"PUT", "/api/servers/9999/controls", `{"paused":true}`, 404},
		{"POST", "/api/servers/x/approve", "", 400},
		{"POST", "/api/servers/9999/approve", "", 404},
		{"POST", fmt.Sprintf("/api/servers/%v/approve", bareID), "", 409},
		{"GET", "/api/profiles/x/preview", "", 400},
		{"GET", "/api/profiles/9999/preview", "", 404},
	} {
		if st, out := h.do(c, tc.method, tc.path, tc.body, true); st != tc.want {
			t.Errorf("%s %s: %d %v, want %d", tc.method, tc.path, st, out, tc.want)
		}
	}
	// The preview for chosen servers, even one using another profile.
	st, pv := h.do(c, "GET", fmt.Sprintf("/api/profiles/%v/preview?servers=%v,x", prof["id"], bareID), "", false)
	list, _ := pv["servers"].([]any)
	if st != 200 || len(list) != 1 || list[0].(map[string]any)["server"] != "Bare" || list[0].(map[string]any)["first"] != true {
		t.Errorf("chosen servers: %d %v", st, pv)
	}
}
