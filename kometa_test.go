package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The names of Kometa's logos (web/src/site/maker/kometaNames.ts, written by
// web/scripts/kometa-names.mjs) name one commit, and each set's names are
// sorted, unique and plain file names, so every address the page makes
// from them (kometa.ts) is one that commit has.
func TestKometaNames(t *testing.T) {
	b, err := os.ReadFile("web/src/site/maker/kometaNames.ts")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !regexp.MustCompile(`export const KOMETA_COMMIT = "[0-9a-f]{40}";`).MatchString(src) {
		t.Error("no commit")
	}
	for _, set := range []string{"streaming", "network", "studio"} {
		m := regexp.MustCompile(`(?s)\n  ` + set + `: \[\n(.*?)\n  \],`).FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("no %s set", set)
		}
		var names []string
		for _, line := range strings.Split(m[1], "\n") {
			name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), `"`), `",`)
			if name == "" || strings.ContainsAny(name, "/\\\"\x00\n") {
				t.Errorf("%s: odd name %q", set, line)
			}
			names = append(names, name)
		}
		if len(names) < 20 || !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
			t.Errorf("%s: %d names, sorted %v", set, len(names), slices.IsSorted(names))
		}
	}
	// The addresses come from that commit only.
	page, err := os.ReadFile("web/src/site/maker/kometa.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "Default-Images/${KOMETA_COMMIT}/") || regexp.MustCompile(`Default-Images/[0-9a-f]{7,40}`).Match(page) {
		t.Error("kometa.ts does not build its addresses from KOMETA_COMMIT")
	}
}
