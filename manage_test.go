package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRemoveRefsAndUsage(t *testing.T) {
	doc, err := decodeDocument(`{"version":2,"preset":"pill","order":[],"items":{"hdr":{"enabled":true,"position":"top-left","image":"x.webp","valueImages":{"DV":"x.webp","HLG":"y.webp"}},"resolution":{"enabled":true,"position":"top-left","valueImages":{"2160p":"x.webp"}}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if got := usage(doc)["x.webp"]; len(got) != 3 {
		t.Fatalf("usage of x.webp: %v", got)
	}
	if n := removeRefs(doc, map[string]bool{"x.webp": true}); n != 3 {
		t.Fatalf("removed %d, want 3", n)
	}
	items := doc["items"].(map[string]any)
	hdr := items["hdr"].(map[string]any)
	if _, ok := hdr["image"]; ok {
		t.Error("hdr icon image kept")
	}
	if vi := hdr["valueImages"].(map[string]any); len(vi) != 1 || vi["HLG"] != "y.webp" {
		t.Errorf("hdr valueImages: %v", vi)
	}
	if _, ok := items["resolution"].(map[string]any)["valueImages"]; ok {
		t.Error("empty valueImages not dropped")
	}
}

func TestSplitImageName(t *testing.T) {
	cases := map[string][3]string{
		"Nuvio Shamil Badges SVG: Dolby VISION": {"Shamil Badges SVG", "Dolby VISION", "ok"},
		"Nuvio 4K":                              {"", "4K", "ok"},
		"My own logo":                           {"", "", ""},
	}
	for name, want := range cases {
		pack, badge, ok := splitImageName(name)
		if pack != want[0] || badge != want[1] || ok != (want[2] == "ok") {
			t.Errorf("%q: got %q %q %v", name, pack, badge, ok)
		}
	}
}

// SaveBadgeSize must keep the rest of the document and send If-Match.
func TestSaveBadgeSize(t *testing.T) {
	stored := `{"version":2,"preset":"classic","order":[],"items":{"year":{"enabled":true,"position":"bottom-left"}},"style":{"shape":"pill"}}`
	var saved string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e1"`)
			_ = json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: stored})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			if r.Header.Get("If-Match") != `"e1"` {
				w.WriteHeader(http.StatusPreconditionRequired)
				return
			}
			body, _ := io.ReadAll(r.Body)
			var v struct{ Value string }
			_ = json.Unmarshal(body, &v)
			saved = v.Value
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	client := &SiloClient{BaseURL: srv.URL, APIKey: "k", HTTP: &http.Client{Timeout: 5 * time.Second}}
	if _, err := SaveBadgeSize(context.Background(), client, 3); err == nil {
		t.Fatal("size 300% accepted")
	}
	got, err := SaveBadgeSize(context.Background(), client, 1.5)
	if err != nil {
		t.Fatal(err)
	}
	if got.Size != 1.5 {
		t.Fatalf("size %v", got.Size)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(saved), &doc); err != nil {
		t.Fatal(err)
	}
	style := doc["style"].(map[string]any)
	if style["size"] != 1.5 || style["shape"] != "pill" || doc["items"].(map[string]any)["year"] == nil {
		t.Fatalf("saved document: %s", saved)
	}
}
