package main

import (
	"testing"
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

// Images of the old Nuvio Badges plug-in must still be found and cleaned.
func TestSplitImageName(t *testing.T) {
	cases := map[string][3]string{
		"BadgARR Prism: Dolby VISION":           {"Prism", "Dolby VISION", "ok"},
		"BadgARR 4K":                            {"", "4K", "ok"},
		"Nuvio Shamil Badges SVG: Dolby VISION": {"Shamil Badges SVG", "Dolby VISION", "ok"},
		"Nuvio 4K":                              {"", "4K", "ok"},
		"My own logo":                           {"", "", ""},
		"Badgarr 4K":                            {"", "", ""},
	}
	for name, want := range cases {
		pack, badge, ok := splitImageName(name)
		if pack != want[0] || badge != want[1] || ok != (want[2] == "ok") {
			t.Errorf("%q: got %q %q %v", name, pack, badge, ok)
		}
	}
}
