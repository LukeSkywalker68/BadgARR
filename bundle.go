package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// The support bundle (Logs › Support bundle): one .zip for a bug report.
// It is meant to be shared, so beyond what the Logs page hides (keys,
// sign-in codes, sync links, the name part of email addresses) it hides
// addresses too: IP addresses, the hosts in links, and server names.

const maxBundleBody = 256 << 10

var (
	bundleIP   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	bundleHost = regexp.MustCompile(`(?i)\b(https?|wss?)://[^/\s"'<>]+`)
)

// shareable is s with secrets and addresses hidden.
func shareable(s string) string {
	s = badgekit.Redact(s)
	s = bundleHost.ReplaceAllString(s, "$1://…")
	return bundleIP.ReplaceAllStringFunc(s, func(ip string) string {
		if strings.HasPrefix(ip, "127.") {
			return ip
		}
		return "…"
	})
}

type bundleFailure struct {
	Time   string `json:"time"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Status int    `json:"status"`
	Note   string `json:"note"`
}

// POST /api/logs/bundle: {"browser": [failed requests]} → a .zip.
func (a *App) supportBundle(w http.ResponseWriter, r *http.Request, u *User) {
	var body struct {
		Browser []bundleFailure `json:"browser"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBundleBody)).Decode(&body); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, fmt.Errorf("bad request"))
		return
	}
	ctx := r.Context()
	servers, err := a.store.Servers(ctx, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.markPending(ctx, servers)
	summaries, err := a.store.Profiles(ctx, u.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	since := a.logsSince(ctx)
	now := time.Now().UTC()

	// Servers as "Silo server 1", in the order the user has them.
	name := map[int64]string{}
	for i, v := range servers {
		name[v.ID] = fmt.Sprintf("Silo server %d", i+1)
	}
	type serverOut struct {
		Name     string     `json:"name"`
		Profile  string     `json:"profile,omitempty"`
		Locked   bool       `json:"locked"`
		LastSeen *time.Time `json:"lastSeen,omitempty"`
		Pending  bool       `json:"pending"`
		Plugin   string     `json:"plugin,omitempty"`
		Report   any        `json:"report,omitempty"`
	}
	profileName := map[int64]string{}
	for _, p := range summaries {
		profileName[p.ID] = p.Name
	}
	var serversOut []serverOut
	var logs strings.Builder
	fmt.Fprintf(&logs, "BadgARR %s logs, %s\nKept for %d days. Keys, sign-in codes, sync links, email names and addresses are hidden.\n\n", version, now.Format(time.RFC3339), a.logKeepDays(ctx))
	for _, v := range servers {
		so := serverOut{Name: name[v.ID], Locked: v.Locked, LastSeen: v.LastSeen, Pending: v.Pending}
		if v.ProfileID != nil {
			so.Profile = profileName[*v.ProfileID]
		}
		if v.Report != nil {
			so.Plugin = v.Report.Plugin
			so.Report = map[string]any{"ok": v.Report.OK, "at": v.Report.At, "applied": v.Report.Applied, "revision": v.Report.Revision, "message": shareable(v.Report.Message)}
		}
		serversOut = append(serversOut, so)
		entries, err := a.store.ServerLogs(ctx, v.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		fmt.Fprintf(&logs, "== %s (plug-in %s)\n", name[v.ID], so.Plugin)
		for _, e := range keptSince(entries, since) {
			fmt.Fprintf(&logs, "%s  %-5s  %s\n", e.Time.UTC().Format(time.RFC3339), strings.ToUpper(e.Level), shareable(e.Msg))
		}
		logs.WriteString("\n")
	}
	if u.IsAdmin {
		logs.WriteString("== This BadgARR\n")
		for _, e := range keptSince(siteLogs.All(), since) {
			fmt.Fprintf(&logs, "%s  %-5s  %s\n", e.Time.UTC().Format(time.RFC3339), strings.ToUpper(e.Level), shareable(e.Msg))
		}
	}

	// Profiles: what they set, without their images.
	var profilesOut []map[string]any
	for _, s := range summaries {
		p, err := a.store.Profile(ctx, u.ID, s.ID)
		if err != nil {
			continue
		}
		perBadge := map[string]int{}
		made := 0
		for _, as := range p.Data.Assignments {
			badge, _, _ := strings.Cut(as.Target, "|")
			perBadge[badge]++
			if strings.HasPrefix(as.ImageURL, "data:") {
				made++
			}
		}
		profilesOut = append(profilesOut, map[string]any{
			"name": p.Name, "pack": p.PackName, "values": len(p.Data.Assignments), "valuesPerBadge": perBadge, "madeOrDrawn": made,
			"badgeSize": p.Data.BadgeSize, "enableBadges": p.Data.EnableBadges, "replaceExisting": p.Data.ReplaceExisting,
			"positions": p.Data.Positions, "order": p.Data.Order, "badgeOn": p.Data.BadgeOn, "imageOnly": p.Data.ImageOnly,
			"look": p.Data.Look, "manageRatings": p.Data.ManageRatings, "updated": p.Updated,
		})
	}
	sort.Slice(profilesOut, func(i, j int) bool { return fmt.Sprint(profilesOut[i]["name"]) < fmt.Sprint(profilesOut[j]["name"]) })

	browser := make([]bundleFailure, 0, len(body.Browser))
	for _, f := range body.Browser {
		if len(browser) == 50 {
			break
		}
		browser = append(browser, bundleFailure{Time: cut(f.Time, 40), Method: cut(f.Method, 10), Path: shareable(cut(f.Path, 300)), Status: f.Status, Note: shareable(cut(f.Note, 500))})
	}
	role := "member"
	if u.IsAdmin {
		role = "admin"
	}
	c := a.conf()
	hasKey := func(id string) bool { k, _ := a.providerKey(ctx, id); return k != "" }
	about := map[string]any{
		"badgarr": version, "go": runtime.Version(), "platform": runtime.GOOS + "/" + runtime.GOARCH, "made": now, "role": role,
		"logKeepDays": a.logKeepDays(ctx), "servers": len(servers), "profiles": len(summaries),
		// Which optional settings are on; never their values.
		"settings": map[string]any{
			"BADGARR_BASE_URL": c.BaseURL != nil, "BADGARR_SILO_URL": c.SiloURL != nil, "BADGARR_SIGNUPS": c.Signups,
			"SMTP": c.HasSMTP(), "google": c.HasGoogle(), "github": c.HasGitHub(), "oidc": c.HasOIDC(), "MDBLIST_API_KEY": hasKey("mdblist"), "TRAKT_CLIENT_ID": hasKey("trakt"), "TMDB_API_KEY": hasKey("tmdb"),
		},
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="badgarr-support-%s.zip"`, now.Format("20060102-1504")))
	w.Header().Set("Cache-Control", "no-store")
	z := zip.NewWriter(w)
	file := func(name string, write func(io.Writer) error) {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err == nil {
			_ = write(f)
		}
	}
	asJSON := func(v any) func(io.Writer) error {
		return func(f io.Writer) error {
			e := json.NewEncoder(f)
			e.SetIndent("", "  ")
			return e.Encode(v)
		}
	}
	file("README.txt", func(f io.Writer) error {
		_, err := io.WriteString(f, "BadgARR support bundle\n\n"+
			"about.json     BadgARR's version, platform, and which optional settings are on (never their values)\n"+
			"servers.json   your Silo servers (named Silo server 1, 2, ...), their plug-in and last report\n"+
			"profiles.json  what your profiles set, without their images\n"+
			"logs.txt       the Logs page's lines\n"+
			"browser.json   the requests that failed in the browser that made this bundle\n\n"+
			"Keys, sign-in codes, sync links, the name part of email addresses, IP addresses and the hosts in links are hidden.\n")
		return err
	})
	file("about.json", asJSON(about))
	file("servers.json", asJSON(serversOut))
	file("profiles.json", asJSON(profilesOut))
	file("logs.txt", func(f io.Writer) error { _, err := io.WriteString(f, logs.String()); return err })
	file("browser.json", asJSON(browser))
	_ = z.Close()
}
