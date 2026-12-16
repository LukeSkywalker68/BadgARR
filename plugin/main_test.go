package main

import (
	"encoding/json"
	"os"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
)

func TestManifestLoads(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.GetHttpRoutes()) == 0 {
		t.Fatal("manifest declares no HTTP routes")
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
	if got.GetPluginId() != "community.nuvio-badges" || got.GetChecksum() != "" {
		t.Fatalf("decoded manifest: id %q checksum %q", got.GetPluginId(), got.GetChecksum())
	}
	if len(got.GetHttpRoutes()) != len(m.GetHttpRoutes()) || len(got.GetGlobalConfigSchema()) != 2 || got.GetGlobalConfigSchema()[1].GetKey() != "badgarr" {
		t.Fatalf("routes or config schema lost in the catalog manifest")
	}
	if c := got.GetGlobalConfigSchema()[0].GetAdminForm().GetFields()[0].GetControl(); c != pluginv1.AdminFormControl_ADMIN_FORM_CONTROL_PASSWORD {
		t.Fatalf("api_key control = %v", c)
	}
}

func TestMappingOfRealPack(t *testing.T) {
	data, err := os.ReadFile("testdata/sample-pack.json")
	if err != nil {
		t.Fatal(err)
	}
	pack, err := ParsePack(data)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{} // target -> badge name
	for _, row := range BuildMapping(pack) {
		for _, target := range row.Targets {
			if prev, ok := got[target]; ok {
				t.Errorf("%s claimed by both %q and %q", target, prev, row.Name)
			}
			got[target] = row.Name
		}
	}
	want := map[string]string{
		"resolution|2160p":    "4K",
		"resolution|1080p":    "1080p",
		"release_type|REMUX":  "Remux",
		"release_type|BluRay": "BluRay",
		"hdr|DV":              "Dolby Vision",
		"hdr|HDR10+":          "HDR10+",
		"hdr|HDR10":           "HDR10",
		"hdr|HDR":             "HDR",
		"audio|Atmos":         "Atmos",
		"audio|TrueHD":        "TrueHD",
		"audio|DTS-HD":        "DTS-HD MA",
		"audio|DTS":           "DTS",
		"audio|EAC3":          "DD+",
		"audio|AC3":           "DD",
		"audio_channels|7.1":  "7.1",
		"audio_channels|5.1":  "5.1",
		"video_codec|H.265":   "x265",
		"video_codec|H.264":   "x264",
		"edition|IMAX":        "IMAX",
		"edition|IMAX Enhanced": "IMAX Enhanced",
	}
	for target, name := range want {
		if got[target] != name {
			t.Errorf("%s: got %q, want %q", target, got[target], name)
		}
	}
	for _, row := range BuildMapping(pack) {
		if row.Name == "Netflix" && row.Status != StatusUnmapped {
			t.Errorf("Netflix should be unmapped, got %s %v", row.Status, row.Targets)
		}
	}
}

func TestMergeKeepsUnknownFields(t *testing.T) {
	stored := `{"version":2,"preset":"pill","order":["hdr"],"items":{"hdr":{"enabled":false,"position":"bottom-right","valueImages":{"HLG":"old.webp"}},"year":{"enabled":true,"position":"bottom-left"}},"style":{"size":1.2}}`
	req := ApplyRequest{
		Assignments:  []Assignment{{Target: "hdr|DV", ImageURL: "https://x/dv.png"}, {Target: "resolution|2160p", ImageURL: "https://x/4k.png"}},
		EnableBadges: true, FillCombined: true, ReplaceExisting: false,
	}
	out, err := mergeDocument(stored, req, map[string]string{"https://x/dv.png": "dv.webp", "https://x/4k.png": "4k.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out.encoded), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["preset"] != "pill" || doc["style"] == nil {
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

func TestParsePacksScript(t *testing.T) {
	cat, err := parsePacksScript([]byte(`// x
window.NUVIO_PACKS = {"packs":[{"id":"a","name":"A","url":"https://x/a.json","badges":3}]};`))
	if err != nil || len(cat.Packs) != 1 || cat.Packs[0].URL != "https://x/a.json" {
		t.Fatalf("parsePacksScript: %v %+v", err, cat)
	}
}
