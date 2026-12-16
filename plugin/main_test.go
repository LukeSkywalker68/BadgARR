package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

func TestManifestLoads(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if m.GetPluginId() != "community.badgarr" || m.GetPresentation().GetDisplayName() != "BadgARR" {
		t.Fatalf("id %q name %q", m.GetPluginId(), m.GetPresentation().GetDisplayName())
	}
	// Exactly the routes of docs/connect.md.
	want := []string{
		"GET /", "GET /assets/*", "GET /api/status", "GET /api/current", "GET /api/poster", "GET /api/poster-image/*", "GET /api/badge-image/*",
		"POST /api/silo/connect", "POST /api/silo/cancel", "POST /api/silo/disconnect",
		"POST /api/badgarr/pair", "POST /api/badgarr/pair/cancel", "POST /api/badgarr/unlink",
		"POST /api/badgarr/sync", "GET /api/jobs/*",
	}
	var got []string
	ids := map[string]bool{}
	for _, r := range m.GetHttpRoutes() {
		got = append(got, r.GetMethod()+" "+r.GetPath())
		if ids[r.GetId()] {
			t.Errorf("route id %q twice", r.GetId())
		}
		ids[r.GetId()] = true
		if r.GetAccess() != "admin" {
			t.Errorf("%s %s access %q", r.GetMethod(), r.GetPath(), r.GetAccess())
		}
		if r.GetPath() == "/" && (!r.GetNavigable() || r.GetNavigationLabel() != "BadgARR") {
			t.Errorf("page route: %v", r)
		}
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("routes:\n got %v\nwant %v", got, want)
	}
}

// Silo decodes repository indexes with encoding/json into
// *pluginv1.PluginManifest (internal/plugins/catalog_service.go), so the
// catalog manifest must survive exactly that.
func TestCatalogManifestDecodesLikeSilo(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	m.Checksum = "abc"
	data, err := catalogManifestJSON(m)
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Plugins []struct {
			Manifest *pluginv1.PluginManifest `json:"manifest"`
		} `json:"plugins"`
	}
	raw := []byte(`{"plugins":[{"manifest":` + string(data) + `}]}`)
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatalf("Silo could not decode the catalog manifest: %v\n%s", err, data)
	}
	got := index.Plugins[0].Manifest
	if got.GetPluginId() != "community.badgarr" || got.GetChecksum() != "" {
		t.Fatalf("decoded manifest: id %q checksum %q", got.GetPluginId(), got.GetChecksum())
	}
	schema := got.GetGlobalConfigSchema()
	// One optional form: the two keys (secrets) and the Silo address.
	if len(got.GetHttpRoutes()) != len(m.GetHttpRoutes()) || len(schema) != 1 || schema[0].GetKey() != "setup" || schema[0].GetRequired() {
		t.Fatalf("routes or config schema lost in the catalog manifest")
	}
	fields := schema[0].GetAdminForm().GetFields()
	if len(fields) != 3 || fields[0].GetKey() != "badgarr_key" || !fields[0].GetSecret() || fields[1].GetKey() != "silo_api_key" || !fields[1].GetSecret() ||
		fields[2].GetKey() != "server_url" || fields[2].GetControl() != pluginv1.AdminFormControl_ADMIN_FORM_CONTROL_TEXT {
		t.Fatalf("settings fields: %v", fields)
	}
	if u := got.GetCapabilities()[0].GetIconUrl(); !strings.HasSuffix(u, "/BadgARR/main/plugin/assets/logo.png") {
		t.Fatalf("icon_url %q", u)
	}
}

func TestMergeKeepsUnknownFields(t *testing.T) {
	stored := `{"version":2,"preset":"pill","order":["hdr"],"items":{"hdr":{"enabled":false,"position":"bottom-right","valueImages":{"HLG":"old.webp"}},"year":{"enabled":true,"position":"bottom-left"}},"style":{"size":1.2}}`
	req := ApplyRequest{Apply: badgekit.Apply{
		Assignments:  []badgekit.Assignment{{Target: "hdr|DV", ImageURL: "https://x/dv.png"}, {Target: "resolution|2160p", ImageURL: "https://x/4k.png"}},
		EnableBadges: true, FillCombined: true, ReplaceExisting: false,
	}}
	out, err := mergeDocument(stored, req, map[string]string{"https://x/dv.png": "dv.webp", "https://x/4k.png": "4k.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out.encoded), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["preset"] != "pill" || doc["style"].(map[string]any)["size"] != 1.2 {
		t.Fatalf("lost stored fields: %s", out.encoded)
	}
	items := doc["items"].(map[string]any)
	hdr := items["hdr"].(map[string]any)
	vi := hdr["valueImages"].(map[string]any)
	if hdr["position"] != "bottom-right" || hdr["enabled"] != true {
		t.Errorf("hdr item: %v", hdr)
	}
	for _, k := range []string{"DV", "DV HDR10", "DV HDR10+", "DV HLG"} {
		if vi[k] != "dv.webp" {
			t.Errorf("valueImages[%s] = %v", k, vi[k])
		}
	}
	if vi["HLG"] != "old.webp" {
		t.Errorf("existing HLG image dropped")
	}
	if items["resolution"].(map[string]any)["position"] != "top-left" {
		t.Errorf("new resolution item lacks default position")
	}
	if _, ok := items["year"]; !ok {
		t.Errorf("untouched badge dropped")
	}
}

// The style size goes in the same write; 1 removes it and keeps the rest.
func TestMergeStyleSize(t *testing.T) {
	stored := `{"version":2,"preset":"classic","order":[],"items":{},"style":{"size":1.2,"shape":"pill"}}`
	for _, c := range []struct {
		level float64
		want  any
	}{{1.5, 1.5}, {0.6, 0.75}, {1, nil}} {
		style, scale := badgekit.SizeFor(c.level)
		req := ApplyRequest{Apply: badgekit.Apply{BadgeSize: c.level}, StyleSize: style, ImageScale: scale}
		out, err := mergeDocument(stored, req, nil)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		_ = json.Unmarshal([]byte(out.encoded), &doc)
		st := doc["style"].(map[string]any)
		if st["size"] != c.want || st["shape"] != "pill" {
			t.Errorf("level %v: style %v", c.level, st)
		}
		if !strings.Contains(out.summary, "Badge size") {
			t.Errorf("level %v: summary %q", c.level, out.summary)
		}
	}
	doc, _ := decodeDocument(`{"style":{"size":1.3}}`)
	setStyleSize(doc, 1)
	if _, ok := doc["style"]; ok {
		t.Errorf("empty style kept: %v", doc)
	}
}

func TestServeAsset(t *testing.T) {
	fsys := fstest.MapFS{
		"ui/assets/app-1.js":     {Data: []byte("x")},
		"ui/assets/app-1.css":    {Data: []byte("x")},
		"ui/assets/f/a.woff2":    {Data: []byte("x")},
		"ui/assets/logo.svg":     {Data: []byte("<svg/>")},
		"ui/assets/app-1.js.map": {Data: []byte("{}")},
		"ui/plugin.html":         {Data: []byte("<html>")},
	}
	for name, want := range map[string]string{
		"app-1.js": "text/javascript; charset=utf-8", "app-1.css": "text/css; charset=utf-8",
		"f/a.woff2": "font/woff2", "logo.svg": "image/svg+xml", "app-1.js.map": "application/json; charset=utf-8",
	} {
		resp := serveAsset(fsys, "ui/assets", name)
		if resp.GetStatusCode() != http.StatusOK || resp.GetHeaders()["Content-Type"] != want || resp.GetHeaders()["Cache-Control"] != "public, max-age=31536000, immutable" {
			t.Errorf("%s: %d %v", name, resp.GetStatusCode(), resp.GetHeaders())
		}
	}
	for _, name := range []string{"", "../plugin.html", "f/../../plugin.html", "missing.js", "f", "./app-1.js", `f\a.woff2`} {
		if resp := serveAsset(fsys, "ui/assets", name); resp.GetStatusCode() != http.StatusNotFound {
			t.Errorf("%q answered %d", name, resp.GetStatusCode())
		}
	}
	page := pageResponse()
	if page.GetStatusCode() != http.StatusOK || page.GetHeaders()["Content-Type"] != "text/html; charset=utf-8" || page.GetHeaders()["Cache-Control"] != "no-store" {
		t.Fatalf("page: %d %v", page.GetStatusCode(), page.GetHeaders())
	}
}

func TestMergeMovesBadges(t *testing.T) {
	stored := `{"version":2,"preset":"classic","order":[],"items":{"hdr":{"enabled":true,"position":"top-left"},"audio":{"enabled":true,"position":"top-left"}}}`
	req := ApplyRequest{Apply: badgekit.Apply{
		Assignments: []badgekit.Assignment{{Target: "resolution|2160p", ImageURL: "https://x/4k.png"}},
		Positions:   map[string]string{"hdr": "bottom-right", "resolution": "left-edge", "audio": "middle", "edition": "right-edge"},
	}}
	out, err := mergeDocument(stored, req, map[string]string{"https://x/4k.png": "4k.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(out.encoded), &doc)
	items := doc["items"].(map[string]any)
	pos := func(b string) any {
		if it, ok := items[b].(map[string]any); ok {
			return it["position"]
		}
		return nil
	}
	// hdr moves; the new resolution item takes its place; an unknown place
	// is ignored; a badge Silo has no entry for is left alone.
	if pos("hdr") != "bottom-right" || pos("resolution") != "left-edge" || pos("audio") != "top-left" || pos("edition") != nil {
		t.Fatalf("positions: %v", items)
	}
	if !strings.Contains(out.summary, "Moved: ") {
		t.Errorf("summary: %s", out.summary)
	}
}

func TestMergeSiloStyle(t *testing.T) {
	stored := `{"version":2,"preset":"classic","order":[],"items":{},"style":{"size":1.25,"shape":"pill","uppercase":true,"borderWidth":2,"borderColor":"#FFFFFFD9"}}`
	req := ApplyRequest{Apply: badgekit.Apply{SiloStyle: &badgekit.SiloStyle{
		Preset: "vibrant", Shape: "rounded", Weight: "extrabold", Letters: "default", Shadow: "on", Fill: "#000000FF", Border: "none",
	}}}
	out, err := mergeDocument(stored, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal([]byte(out.encoded), &doc)
	st := doc["style"].(map[string]any)
	if doc["preset"] != "vibrant" || st["shape"] != "rounded" || st["fontWeight"] != "extrabold" || st["shadow"] != true ||
		st["background"] != "#000000FF" || st["borderWidth"] != 0.0 || st["borderColor"] != nil || st["uppercase"] != nil || st["size"] != 1.25 {
		t.Fatalf("style: %v preset %v", st, doc["preset"])
	}
	if !strings.Contains(out.summary, "Silo's text badges: look vibrant") {
		t.Errorf("summary: %s", out.summary)
	}
}
