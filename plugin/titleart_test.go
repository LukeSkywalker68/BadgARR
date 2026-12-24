package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// A title's artwork and the pictures Silo's apps show for it: the page loads
// all of it through the plug-in, and BadgARR draws with Silo's images.
func TestTitleArt(t *testing.T) {
	pic := ppPNGBytes(t)
	var mu sync.Mutex
	var asked []string
	silo := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.RequestURI())
		mu.Unlock()
		switch p := r.URL.Path; {
		case p == "/api/v2/catalog" && r.URL.Query().Get("type") == "movie":
			ppReply(w, 200, map[string]any{"items": []map[string]any{{"content_id": "movie:heat", "type": "movie", "title": "Heat", "year": 1995, "poster_url": "/art/poster"}}})
		case p == "/api/v2/catalog":
			ppReply(w, 200, map[string]any{"items": []any{}})
		case p == "/api/v2/catalog/items/movie:heat":
			ppReply(w, 200, map[string]any{"type": "movie", "title": "Heat", "year": 1995, "overview": "A thief and a detective.", "cast": []map[string]any{{"name": "An actor"}}, "genres": []string{"Crime"}, "studios": []string{"Regency"},
				"backdrop_url": "/art/backdrop", "logo_url": "/art/logo"})
		case p == "/api/v2/admin/settings":
			ppReply(w, 200, map[string]string{cardOverlaysKey: `{"items":{}}`})
		case p == "/art/backdrop", p == "/art/logo", p == "/art/poster", p == "/api/v2/overlay-images/r4k.png":
			_, _ = w.Write(pic)
		default:
			w.WriteHeader(404)
		}
	})
	var requests []badgekit.AppRequest
	answer := func(req badgekit.AppRequest) (int, string) {
		if req.Images == nil {
			return 200, `{"on":true,"need":["r4k.png","gone.png"]}`
		}
		return 200, `{"on":true,"pictures":{"phone":"data:image/png;base64,AAAA","tv":"https://example.com/x.png"}}`
	}
	site := ppServe(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sync/bgr_good/app" {
			w.WriteHeader(404)
			return
		}
		var req badgekit.AppRequest
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		requests = append(requests, req)
		code, out := answer(req)
		mu.Unlock()
		w.WriteHeader(code)
		_, _ = io.WriteString(w, out)
	})
	rt, _ := newTestRuntime(t, silo.URL)
	configure(t, rt, "k", "")
	_, title := call(t, rt, "GET", "/api/poster", nil)
	id := int(title["id"].(float64))
	if title["backdrop"] != fmt.Sprintf("api/title-art/%d-backdrop", id) || title["logo"] != fmt.Sprintf("api/title-art/%d-logo", id) ||
		title["overview"] != "A thief and a detective." || title["studio"] != "Regency" || fmt.Sprint(title["genres"]) != "[Crime]" {
		t.Fatalf("title: %v", title)
	}
	for _, kind := range []string{"backdrop", "logo"} {
		resp, _ := call(t, rt, "GET", fmt.Sprintf("/api/title-art/%d-%s", id, kind), nil)
		if resp.GetStatusCode() != 200 || resp.GetHeaders()["Content-Type"] != "image/png" || len(resp.GetBody()) != len(pic) {
			t.Errorf("%s: %d %v", kind, resp.GetStatusCode(), resp.GetHeaders())
		}
	}
	for _, name := range []string{"x-logo", fmt.Sprintf("%d-poster", id), fmt.Sprintf("%d", id), fmt.Sprintf("%d-logo", id+posterSlots), "-5-logo"} {
		if resp, _ := call(t, rt, "GET", "/api/title-art/"+name, nil); resp.GetStatusCode() != 404 {
			t.Errorf("%s: %d", name, resp.GetStatusCode())
		}
	}

	pictures := fmt.Sprintf("/api/app-pictures/%d", id)
	if resp, out := call(t, rt, "GET", pictures, nil); resp.GetStatusCode() != 502 || !strings.Contains(fmt.Sprint(out["error"]), "Pair the plug-in") {
		t.Errorf("not paired: %d %v", resp.GetStatusCode(), out)
	}
	configure(t, rt, "k", site.URL+"/sync/bgr_good") // forgets the titles of the settings before
	if resp, _ := call(t, rt, "GET", pictures, nil); resp.GetStatusCode() != 502 {
		t.Errorf("an old title: %d", resp.GetStatusCode())
	}
	_, title = call(t, rt, "GET", "/api/poster", nil)
	id = int(title["id"].(float64))
	pictures = fmt.Sprintf("/api/app-pictures/%d", id)
	resp, out := call(t, rt, "GET", pictures, nil)
	if got, _ := json.Marshal(out); resp.GetStatusCode() != 200 || string(got) != `{"on":true,"pictures":{"phone":"data:image/png;base64,AAAA"}}` {
		t.Fatalf("pictures: %d %s", resp.GetStatusCode(), got)
	}
	mu.Lock()
	first, second := requests[0], requests[1]
	mu.Unlock()
	if first.Images != nil || first.Logo != "" || !strings.Contains(first.Title, `"year":1995`) || strings.Contains(first.Title, "actor") || first.Overlays != `{"items":{}}` {
		t.Errorf("the first question: %+v", first)
	}
	if len(second.Images) != 1 || !strings.HasPrefix(second.Images["r4k.png"], "data:image/png;base64,") || !strings.HasPrefix(second.Logo, "data:image/png;base64,") {
		t.Errorf("the second question: %d images, logo %.30q", len(second.Images), second.Logo)
	}

	// Off on BadgARR, an older website, and an answer that does not read.
	set := func(code int, body string) {
		mu.Lock()
		defer mu.Unlock()
		requests, answer = nil, func(badgekit.AppRequest) (int, string) { return code, body }
	}
	set(200, `{"on":false}`)
	if resp, out := call(t, rt, "GET", pictures, nil); resp.GetStatusCode() != 200 || out["on"] != false || len(requests) != 1 {
		t.Errorf("off: %d %v after %d questions", resp.GetStatusCode(), out, len(requests))
	}
	for _, tc := range []struct {
		code       int
		body, want string
	}{{404, ``, "needs the BadgARR website of this plug-in's version"}, {500, ``, "BadgARR answered 500"}, {200, `x`, "could not be read"}} {
		set(tc.code, tc.body)
		if resp, out := call(t, rt, "GET", pictures, nil); resp.GetStatusCode() != 502 || !strings.Contains(fmt.Sprint(out["error"]), tc.want) {
			t.Errorf("%d %q: %d %v", tc.code, tc.body, resp.GetStatusCode(), out)
		}
	}
	for _, path := range []string{"/api/app-pictures/x", fmt.Sprintf("/api/app-pictures/%d", id+posterSlots)} {
		if resp, _ := call(t, rt, "GET", path, nil); resp.GetStatusCode() < 400 {
			t.Errorf("%s: %d", path, resp.GetStatusCode())
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(asked, " "), "/api/v2/catalog/items/movie:heat?image_size=medium&backdrop_width=1280") {
		t.Errorf("artwork sizes: %v", asked)
	}
}
