package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// How a server's Silo draws its own badges comes with the posters it sent,
// cleaned; a report without it, as from an older plug-in, keeps it.
func TestPosterStyle(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	poster := "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)
	link := func(name string) string {
		_, srv := h.do(c, "POST", "/api/servers", fmt.Sprintf(`{"name":%q}`, name), true)
		return strings.Replace(srv["link"].(string), "http://localhost:7979", h.srv.URL, 1)
	}
	send := func(link, title, more string) {
		t.Helper()
		body := fmt.Sprintf(`{"items":[{"title":%q,"year":2025,"kind":"movie","fileName":"x","poster":%q}]%s}`, title, poster, more)
		resp, err := http.Post(link+"/samples", "application/json", strings.NewReader(body))
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("samples: %v %v", err, resp)
		}
		resp.Body.Close()
	}
	styleOf := func(title string) map[string]any {
		t.Helper()
		_, out := h.do(c, "GET", "/api/posters", "", false)
		for _, p := range out["posters"].([]any) {
			if p := p.(map[string]any); p["title"] == title {
				style, _ := p["style"].(map[string]any)
				return style
			}
		}
		t.Fatalf("no poster %s: %v", title, out)
		return nil
	}

	den, kitchen := link("Den"), link("Kitchen")
	send(den, "Heat", `,"style":{"preset":"minimal","shape":"pill","background":"#262632e6","textColor":"red","accents":{"rating_imdb":"#f5c518","nope":"#ffffff"}}`)
	send(kitchen, "Alien", "")
	if st := styleOf("Heat"); fmt.Sprint(st) != "map[accents:map[rating_imdb:#f5c518] background:#262632e6 preset:minimal shape:pill]" {
		t.Errorf("Den: %v", st)
	}
	if st := styleOf("Alien"); st != nil {
		t.Errorf("Kitchen sent none: %v", st)
	}
	send(den, "Heat", "")
	if st := styleOf("Heat"); st["preset"] != "minimal" {
		t.Errorf("kept: %v", st)
	}
	send(den, "Heat", `,"style":{"preset":"plate"}`)
	if st := styleOf("Heat"); fmt.Sprint(st) != "map[preset:plate]" {
		t.Errorf("changed: %v", st)
	}

	// One that does not read leaves the poster without it.
	h.app.store.db.Exec(`UPDATE server_style SET data = 'not json'`)
	if st := styleOf("Heat"); st != nil {
		t.Errorf("unreadable: %v", st)
	}
	// It goes with its server.
	h.do(c, "DELETE", "/api/servers/1", "", true)
	var n int
	if h.app.store.db.QueryRow(`SELECT count(*) FROM server_style`).Scan(&n); n != 0 {
		t.Errorf("%d styles left after the server was deleted", n)
	}
}
