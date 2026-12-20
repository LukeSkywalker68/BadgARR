package main

import (
	"flag"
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

// The command checks the notices without changing them.
func TestMainChecks(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, "web", "node_modules")); err != nil {
		t.Skip("web/node_modules is not installed (npm ci in web)")
	}
	before, _ := os.ReadFile(filepath.Join(root, noticesFile))
	old, oldFlags := os.Args, flag.CommandLine
	defer func() { os.Args, flag.CommandLine = old, oldFlags }()
	// main defines its flags: on a fresh set, so the test can run again.
	os.Args, flag.CommandLine = []string{"notices", "-root", root}, flag.NewFlagSet("notices", flag.ExitOnError)
	main() // exits on a difference
	after, _ := os.ReadFile(filepath.Join(root, noticesFile))
	if string(before) != string(after) {
		t.Error("checking changed the file")
	}
}

// The generator stops with a reason when a dependency cannot be read.
func TestGenerateFailures(t *testing.T) {
	// Not a Go module: go list fails.
	if _, err := generate(t.TempDir()); err == nil {
		t.Error("a folder without Go code gave notices")
	}
	web := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(web, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := npmPackages(web); err == nil {
		t.Error("no package-lock.json was accepted")
	}
	write("package-lock.json", "{not json")
	if _, err := npmPackages(web); err == nil || !strings.Contains(err.Error(), "package-lock.json") {
		t.Errorf("an unreadable lock: %v", err)
	}
	write("package-lock.json", `{"packages":{"":{},"node_modules/lib":{"version":"1.0.0"},"node_modules/tool":{"version":"2.0.0","dev":true}}}`)
	if _, err := npmPackages(web); err == nil || !strings.Contains(err.Error(), "npm ci") {
		t.Errorf("no node_modules: %v", err)
	}
	write("node_modules/lib/index.js", "")
	if _, err := npmPackages(web); err == nil || !strings.Contains(err.Error(), "lib: no licence file") {
		t.Errorf("a package without a licence: %v", err)
	}
	write("node_modules/lib/LICENSE", "MIT")
	got, err := npmPackages(web)
	if err != nil || len(got) != 1 || got[0].name != "lib" || got[0].licence != "MIT" {
		t.Errorf("one package (the build tool left out): %v %+v", err, got)
	}
	if _, err := licenceText(filepath.Join(web, "missing")); err == nil {
		t.Error("a missing folder was read")
	}
}
