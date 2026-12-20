package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The library values of all a user's servers: counts added up, the first
// TMDB ID kept, most titles first, at most MaxLibraryValues per badge; a
// stored library that does not read is skipped.
func TestLibraryMerged(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	send := func(name string, lib map[string][]badgekit.LibraryValue) {
		t.Helper()
		_, srv := h.do(c, "POST", "/api/servers", `{"name":"`+name+`"}`, true)
		link := strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
		body, _ := json.Marshal(badgekit.SamplesReport{Library: lib})
		resp, err := http.Post(link+"/samples", "application/json", strings.NewReader(string(body)))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("library from %s: %v %v", name, err, resp)
		}
		resp.Body.Close()
	}
	many := []badgekit.LibraryValue{}
	for i := 0; i < badgekit.MaxLibraryValues; i++ {
		many = append(many, badgekit.LibraryValue{Key: fmt.Sprintf("Studio %02d", i), Count: 1})
	}
	send("Den", map[string][]badgekit.LibraryValue{"studio": append([]badgekit.LibraryValue{{Key: "A24", Count: 3}, {Key: "HBO", Count: 3}}, many...)})
	send("Kitchen", map[string][]badgekit.LibraryValue{"studio": {{Key: "A24", Count: 2, TMDB: "41077"}, {Key: "Zeta", Count: 9}}})
	_, out := h.do(c, "GET", "/api/library", "", false)
	studios, _ := out["values"].(map[string]any)["studio"].([]any)
	if len(studios) != badgekit.MaxLibraryValues {
		t.Fatalf("%d studios", len(studios))
	}
	first := func(i int) map[string]any { return studios[i].(map[string]any) }
	if first(0)["key"] != "Zeta" || first(1)["key"] != "A24" || first(1)["count"] != float64(5) || first(1)["tmdb"] != "41077" || first(2)["key"] != "HBO" {
		t.Errorf("merged: %v %v %v", first(0), first(1), first(2))
	}
	// A stored library that does not read is skipped; a server without one has none.
	h.app.store.db.Exec(`UPDATE server_library SET data = 'not json' WHERE server_id = (SELECT id FROM servers WHERE name = 'Den')`)
	_, out = h.do(c, "GET", "/api/library", "", false)
	if studios, _ := out["values"].(map[string]any)["studio"].([]any); len(studios) != 2 {
		t.Errorf("with one unreadable library: %v", studios)
	}
	var den int64
	h.app.store.db.QueryRow(`SELECT id FROM servers WHERE name = 'Den'`).Scan(&den)
	if lib, err := h.app.store.ServerLibrary(context.Background(), den); err != nil || len(lib) != 0 {
		t.Errorf("an unreadable library: %v %v", lib, err)
	}
	if lib, err := h.app.store.ServerLibrary(context.Background(), 9999); err != nil || len(lib) != 0 {
		t.Errorf("no library: %v %v", lib, err)
	}
	// Samples to an unknown link, or that do not read.
	resp, _ := http.Post(h.srv.URL+"/sync/bgr_unknown/samples", "application/json", strings.NewReader(`{"items":[]}`))
	if resp.StatusCode != 404 {
		t.Errorf("an unknown link: %d", resp.StatusCode)
	}
	resp.Body.Close()
}
