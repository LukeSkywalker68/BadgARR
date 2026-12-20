package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runMain runs the plug-in's main with args and returns what it printed.
func runMain(t *testing.T, args ...string) string {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	oldArgs, oldOut := os.Args, os.Stdout
	defer func() { os.Args, os.Stdout = oldArgs, oldOut }()
	os.Args, os.Stdout = append([]string{"plugin"}, args...), out
	main()
	out.Close()
	b, _ := os.ReadFile(out.Name())
	return string(b)
}

// "licenses" prints the notices; "catalog-manifest" the manifest as a Silo
// repository index carries it.
func TestMainCommands(t *testing.T) {
	if got := runMain(t, "licenses"); !strings.HasPrefix(got, "BadgARR third-party notices") || !strings.Contains(got, "github.com/Silo-Server/silo-plugin-sdk") {
		t.Errorf("licenses: %.200s", got)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(runMain(t, "catalog-manifest")), &m); err != nil || m["plugin_id"] != "community.badgarr" {
		t.Errorf("catalog-manifest: %v %v", err, m["plugin_id"])
	}
}
