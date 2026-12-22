// Command notices writes BadgARR's third-party notices
// (internal/badgekit/THIRD_PARTY_NOTICES.txt): the licence files of every Go
// module built into the website and the Silo plug-in, of Go itself, of the
// JavaScript packages in their web pages, of the font the website draws with,
// and of the userscript the Silo proxy serves. Run it from the repository's root after changing
// dependencies, with web/node_modules installed (npm ci):
//
//	go run ./internal/notices -w
//
// Without -w it only checks the file; a test does the same in CI.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"github.com/LukeSkywalker68/BadgARR/internal/svgpic"
)

// noticesFile is where the notices live, so both binaries can embed them.
const noticesFile = "internal/badgekit/THIRD_PARTY_NOTICES.txt"

// What each binary is built for: the website's Docker image, and the
// plug-in's release binaries (plugin/Makefile's PLATFORMS).
var (
	websiteTargets = []string{"linux/amd64", "linux/arm64"}
	pluginTargets  = []string{"darwin/arm64", "freebsd/amd64", "freebsd/arm64", "linux/amd64", "linux/arm64"}
)

// The places a component ships in.
const (
	inWebsite = "website"
	inPlugin  = "Silo plug-in"
	inPages   = "web pages"
	inProxy   = "served by the Silo proxy"
)

// licenceName matches a licence or notice file at a package's root.
var licenceName = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents|unlicense)([._-].*)?$`)

type component struct {
	name, version string
	where         map[string]bool
	licence       string // its licence files, one after another
}

func main() {
	write := flag.Bool("w", false, "write the notices (else only check them)")
	root := flag.String("root", ".", "the repository's root")
	flag.Parse()
	text, err := generate(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
	file := filepath.Join(*root, noticesFile)
	if *write {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "notices:", err)
			os.Exit(1)
		}
		return
	}
	if old, err := os.ReadFile(file); err != nil || string(old) != text {
		fmt.Fprintln(os.Stderr, "notices: "+noticesFile+" is out of date; run go run ./internal/notices -w")
		os.Exit(1)
	}
}

// generate writes the notices for the repository at root.
func generate(root string) (string, error) {
	comps := map[string]*component{}
	add := func(name, version, where, licence string) {
		c := comps[name]
		if c == nil {
			c = &component{name: name, version: version, where: map[string]bool{}, licence: licence}
			comps[name] = c
		}
		c.where[where] = true
	}

	// Go itself, in both binaries.
	goroot, err := goEnv(root, "GOROOT")
	if err != nil {
		return "", err
	}
	goLicence, err := licenceText(goroot)
	if err != nil {
		return "", fmt.Errorf("Go: %w", err)
	}
	add("Go standard library (go.dev)", "", inWebsite, goLicence)
	add("Go standard library (go.dev)", "", inPlugin, goLicence)

	// The Go modules each binary links, on every platform it is built for.
	for _, b := range []struct {
		pkg, where string
		targets    []string
	}{{".", inWebsite, websiteTargets}, {"./plugin", inPlugin, pluginTargets}} {
		for _, target := range b.targets {
			mods, err := goModules(root, b.pkg, target)
			if err != nil {
				return "", err
			}
			for _, m := range mods {
				text, err := licenceText(m.dir)
				if err != nil {
					return "", fmt.Errorf("%s: %w", m.path, err)
				}
				add(m.path, m.version, b.where, text)
			}
		}
	}

	// The JavaScript packages the web pages bundle (website and plug-in page).
	pkgs, err := npmPackages(filepath.Join(root, "web"))
	if err != nil {
		return "", err
	}
	for _, p := range pkgs {
		add(p.name, p.version, inPages, p.licence)
	}

	// The Silo Rating Icons userscript, which the Silo proxy serves.
	add("Silo Rating Icons (github.com/jonatronnn/silo-rating-icons)", badgekit.SiloRatingIconsCommit(), inProxy, badgekit.SiloRatingIconsLicense())

	// The font the website draws the badges for Silo's apps with.
	add("Inter font, Medium and Bold (github.com/rsms/inter)", "", inWebsite, tidy(svgpic.FontLicense))

	return render(comps), nil
}

type goModule struct{ path, version, dir string }

// goModules lists the modules (not this one) the package links on target.
func goModules(root, pkg, target string) ([]goModule, error) {
	goos, goarch, _ := strings.Cut(target, "/")
	// -e: a missing embedded web build (no npm run build yet) is no matter here.
	// "go" is the developer's own toolchain from PATH: this tool runs only on
	// their machine and in CI, and is built into neither BadgARR nor the plug-in.
	cmd := exec.Command("go", "list", "-e", "-deps", "-f", `{{with .Module}}{{if not .Main}}{{.Path}}	{{.Version}}	{{.Dir}}{{end}}{{end}}`, pkg) // NOSONAR: developer tool, see above
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list %s for %s: %v: %s", pkg, target, err, strings.TrimSpace(stderr.String()))
	}
	seen := map[string]bool{}
	var mods []goModule
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		if f[2] == "" {
			return nil, fmt.Errorf("%s is not downloaded; run go mod download", f[0])
		}
		mods = append(mods, goModule{path: f[0], version: f[1], dir: f[2]})
	}
	return mods, nil
}

func goEnv(root, name string) (string, error) {
	cmd := exec.Command("go", "env", name) // NOSONAR: the developer's own Go from PATH, as in goModules
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go env %s: %w", name, err)
	}
	return strings.TrimSpace(string(out)), nil
}

type npmPackage struct{ name, version, licence string }

// npmPackages are the packages web/package-lock.json installs for the pages
// (not the build tools), with their licence files from web/node_modules.
func npmPackages(web string) ([]npmPackage, error) {
	b, err := os.ReadFile(filepath.Join(web, "package-lock.json"))
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]struct {
			Version     string `json:"version"`
			Dev         bool   `json:"dev"`
			DevOptional bool   `json:"devOptional"`
			Licence     string `json:"license"`
			Link        bool   `json:"link"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, fmt.Errorf("web/package-lock.json: %w", err)
	}
	if _, err := os.Stat(filepath.Join(web, "node_modules")); err != nil {
		return nil, errors.New("web/node_modules is missing; run npm ci in web first")
	}
	var out []npmPackage
	for key, p := range lock.Packages {
		if !strings.HasPrefix(key, "node_modules/") || p.Dev || p.DevOptional || p.Link {
			continue
		}
		name := key[strings.LastIndex(key, "node_modules/")+len("node_modules/"):]
		text, err := licenceText(filepath.Join(web, filepath.FromSlash(key)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out = append(out, npmPackage{name: name, version: p.Version, licence: text})
	}
	return out, nil
}

// licenceText is a package's licence and notice files, one after another.
func licenceText(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && licenceName.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return "", errors.New("no licence file")
	}
	sort.Strings(names)
	var parts []string
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return "", err
		}
		body := tidy(string(b))
		if len(names) > 1 {
			body = "[" + n + "]\n" + body
		}
		parts = append(parts, body)
	}
	return strings.Join(parts, "\n\n"), nil
}

// tidy evens out a licence text's line ends.
func tidy(text string) string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n")), "\n") {
		lines = append(lines, strings.TrimRight(l, " \t"))
	}
	return strings.Join(lines, "\n")
}

// render groups the components that share a licence text, each text once.
func render(comps map[string]*component) string {
	byText := map[string][]*component{}
	for _, c := range comps {
		byText[c.licence] = append(byText[c.licence], c)
	}
	var groups [][]*component
	for _, list := range byText {
		slices.SortFunc(list, func(a, b *component) int { return strings.Compare(a.name, b.name) })
		groups = append(groups, list)
	}
	slices.SortFunc(groups, func(a, b []*component) int { return strings.Compare(a[0].name, b[0].name) })

	var b strings.Builder
	b.WriteString(`BadgARR third-party notices
===========================

BadgARR is under the MIT License (see LICENSE). Its website (the Docker
image), its Silo plug-in and their web pages include the software below, and
the Silo proxy serves the Silo Rating Icons userscript. Each keeps its own
licence, given here in full; every component lists where it ships.

The age rating marks, the rating logos, the Silo icon and the ported code
are credited in the README's Acknowledgments and in
web/src/assets/agerating/NOTICE.

This file is written by "go run ./internal/notices -w"; do not edit it.
`)
	const rule = "\n" + "--------------------------------------------------------------------------------" + "\n\n"
	for _, list := range groups {
		b.WriteString(rule)
		for _, c := range list {
			b.WriteString(c.name)
			if c.version != "" {
				b.WriteString(" " + c.version)
			}
			var where []string
			for _, w := range []string{inWebsite, inPlugin, inPages, inProxy} {
				if c.where[w] {
					where = append(where, w)
				}
			}
			b.WriteString(" (" + strings.Join(where, ", ") + ")\n")
		}
		b.WriteString("\n" + list[0].licence + "\n")
	}
	return b.String()
}
