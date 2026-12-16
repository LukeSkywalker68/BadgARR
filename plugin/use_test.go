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

func TestGuessTarget(t *testing.T) {
	cases := map[string]string{
		"4K UHD":      "resolution|2160p",
		"4K":     "resolution|2160p",
		"HEVC":   "video_codec|H.265",
		"Dolby Atmos": "audio|Atmos",
		"Netflix": "",
	}
	for name, want := range cases {
		if got := guessTarget(name); got != want {
			t.Errorf("guessTarget(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestApplyImages(t *testing.T) {
	stored := `{"version":2,"preset":"classic","order":[],"items":{"resolution":{"enabled":false,"position":"bottom-left","valueImages":{"2160p":"old.webp","1080p":"keep.webp"}}}}`
	var saved string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/settings/overlay-config":
			_, _ = w.Write([]byte(`{"image_uploads_available":true,"images":[{"ref":"new4k.webp","name":"Nuvio FR: 4K"},{"ref":"dv.webp","name":"Nuvio FR: DV"},{"ref":"own.webp","name":"My logo"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/admin/settings":
			w.Header().Set("ETag", `"e"`)
			_ = json.NewEncoder(w).Encode(map[string]string{cardOverlaysKey: stored})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v2/admin/settings/"):
			body, _ := io.ReadAll(r.Body)
			var v struct{ Value string }
			_ = json.Unmarshal(body, &v)
			saved = v.Value
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	client := &SiloClient{BaseURL: srv.URL, APIKey: "k", HTTP: &http.Client{Timeout: 5 * time.Second}}
	ctx := context.Background()

	if _, err := ApplyImages(ctx, client, []Use{{Ref: "own.webp", Target: "hdr|DV"}}, false); err == nil {
		t.Fatal("an image the plugin did not import was accepted")
	}
	msg, err := ApplyImages(ctx, client, []Use{{Ref: "new4k.webp", Target: "resolution|2160p"}, {Ref: "dv.webp", Target: "hdr|DV"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(saved), &doc)
	items := doc["items"].(map[string]any)
	res := items["resolution"].(map[string]any)
	vi := res["valueImages"].(map[string]any)
	if vi["2160p"] != "new4k.webp" || vi["1080p"] != "keep.webp" || res["enabled"] != true || res["position"] != "bottom-left" {
		t.Errorf("resolution: %v", res)
	}
	hdr := items["hdr"].(map[string]any)["valueImages"].(map[string]any)
	if hdr["DV"] != "dv.webp" || hdr["DV HDR10"] != "dv.webp" {
		t.Errorf("hdr: %v", hdr)
	}
	if !strings.Contains(msg, "5 badge values") {
		t.Errorf("message %q", msg)
	}
}

func TestValueTargets(t *testing.T) {
	doc, _ := decodeDocument(`{"items":{"hdr":{"valueImages":{"DV":"a","HLG":"b"}},"resolution":{"valueImages":{"2160p":"a"}}}}`)
	got := valueTargets(doc)
	if got["a"] != "hdr|DV" || got["b"] != "hdr|HLG" {
		t.Fatalf("%v", got)
	}
}
