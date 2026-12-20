package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The notices in the repository are those of today's dependencies: after
// changing any, run go run ./internal/notices -w. Needs web/node_modules
// (npm ci), as CI has before its tests.
func TestNoticesCurrent(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "web", "node_modules")); err != nil {
		t.Skip("web/node_modules is not installed (npm ci in web)")
	}
	text, err := generate(root)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(filepath.Join(root, noticesFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != text {
		t.Fatal(noticesFile + " is out of date: run go run ./internal/notices -w")
	}
	// What the binaries carry: Silo's SDK and gRPC in full (Apache-2.0),
	// HashiCorp's plug-in library (MPL-2.0), Go's own licence, React, and the
	// userscript the Silo proxy serves.
	for _, want := range []string{
		"github.com/Silo-Server/silo-plugin-sdk v0.40.0 (Silo plug-in)", "Apache License\n                           Version 2.0",
		"github.com/hashicorp/go-plugin", "Mozilla Public License", "Go standard library (go.dev) (website, Silo plug-in)",
		"modernc.org/sqlite", "react 19", "(served by the Silo proxy)", "Copyright (c) 2026 jonatronnn",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the notices lack %q", want)
		}
	}
}

// A package's licence files, in order; one without any is refused.
func TestLicenceText(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"LICENSE": "MIT  \r\nCopyright x\r\n", "NOTICE.txt": "Notice\n", "README.md": "no", "licensing.go": "no"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := licenceText(dir)
	if err != nil || got != "[LICENSE]\nMIT\nCopyright x\n\n[NOTICE.txt]\nNotice" {
		t.Fatalf("%v %q", err, got)
	}
	if _, err := licenceText(t.TempDir()); err == nil {
		t.Error("a package without a licence was accepted")
	}
	if _, err := npmPackages(t.TempDir()); err == nil {
		t.Error("no package-lock.json was accepted")
	}
}

// Components with the same licence share one copy of it.
func TestRender(t *testing.T) {
	out := render(map[string]*component{
		"b": {name: "b", version: "v2", where: map[string]bool{inPlugin: true}, licence: "MIT"},
		"a": {name: "a", version: "v1", where: map[string]bool{inWebsite: true, inPlugin: true}, licence: "MIT"},
		"c": {name: "c", where: map[string]bool{inPages: true}, licence: "OFL"},
	})
	if strings.Count(out, "\nMIT\n") != 1 || !strings.Contains(out, "a v1 (website, Silo plug-in)\nb v2 (Silo plug-in)\n\nMIT\n") || !strings.Contains(out, "c (web pages)\n\nOFL\n") {
		t.Errorf("render:\n%s", out)
	}
}
