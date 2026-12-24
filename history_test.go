package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// madeImage is a made badge's image, as the pages send it.
func madeImage(shade uint8) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(wpPNG(40, 20, color.NRGBA{shade, 90, 200, 255}))
}

// profileJSON is a profile as a page saves it.
func profileJSON(t *testing.T, name string, d ProfileData) string {
	t.Helper()
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"name": name, "packUrl": "https://packs.example/p.json", "packName": "Test Pack", "dataJSON": string(b)})
	return string(body)
}

// versions is a profile's history as the page gets it, newest first.
func (h *harness) versions(c *http.Client, id int) []map[string]any {
	h.t.Helper()
	st, out := h.do(c, "GET", fmt.Sprintf("/api/profiles/%d/versions", id), "", false)
	if st != 200 {
		h.t.Fatalf("history: %d %v", st, out)
	}
	var list []map[string]any
	for _, v := range out["versions"].([]any) {
		list = append(list, v.(map[string]any))
	}
	return list
}

func whats(list []map[string]any) []string {
	var out []string
	for _, v := range list {
		out = append(out, v["what"].(string))
	}
	return out
}

func texts(v any) []string {
	out := []string{}
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

// Every save that changes a profile keeps the version it replaces, with
// what each changed; going back brings one back whole, and is a save too.
func TestProfileHistory(t *testing.T) {
	h := newHarness(t)
	c := newClient()
	h.signIn(c, "owner@x.test")
	red, blue := madeImage(200), madeImage(20)
	defer func() {
		// The list of profiles has each one's badge look, for the start page.
		_, out := h.do(c, "GET", "/api/profiles", "", false)
		if look, _ := out["profiles"].([]any)[0].(map[string]any)["look"].(map[string]any); look["plate"] != "pack" {
			t.Errorf("the look in the list of profiles: %v", out)
		}
	}()
	first := ProfileData{BadgeSize: 1, EnableBadges: true, Look: &badgekit.Look{Standard: true, Plate: "pack"}, Assignments: []Assignment{
		{Target: "resolution|2160p", Name: "4K", ImageURL: "https://packs.example/4k.png"},
		{Target: "studio|A24", Name: "A24", ImageURL: red, Design: json.RawMessage(`{"txt": "A24", "pic": "<b>"}`), Plate: &badgekit.Plate{Fill: "#112233"}},
		{Target: "studio|Netflix", Name: "Netflix", ImageURL: "https://packs.example/n.svg", ImageData: blue},
	}}
	st, made := h.do(c, "POST", "/api/profiles", profileJSON(t, "Mine", first), true)
	if st != 200 {
		t.Fatalf("make: %d %v", st, made)
	}
	if got := whats(h.versions(c, 1)); !slices.Equal(got, []string{"Made from Test Pack"}) {
		t.Fatalf("a new profile's history: %q", got)
	}
	save := func(name string, d ProfileData) {
		t.Helper()
		if st, out := h.do(c, "PUT", "/api/profiles/1", profileJSON(t, name, d), true); st != 200 {
			t.Fatalf("save: %d %v", st, out)
		}
	}
	// Saved again as it is: nothing to keep.
	save("Mine", first)
	if n := len(h.versions(c, 1)); n != 1 {
		t.Fatalf("a save without a change: %d versions, want 1", n)
	}

	second := first
	second.Assignments = []Assignment{first.Assignments[0], {Target: "studio|A24", Name: "A24", ImageURL: blue}, {Target: "network|HBO", Name: "HBO", ImageURL: red}}
	save("Mine", second)
	third := second
	third.BadgeSize, third.Positions, third.BadgeOn = 0.9, map[string]string{"audio": "bottom-left"}, map[string]bool{"year": true}
	save("Renamed", third)

	list := h.versions(c, 1)
	want := []string{"Renamed to “Renamed” · Badge size set to 90% and 2 more", "Studio and Network: 3 badges changed", "Made from Test Pack"}
	if got := whats(list); !slices.Equal(got, want) {
		t.Fatalf("history:\n%q\nwant\n%q", got, want)
	}
	if r := list[1]; r["added"] != 1.0 || r["replaced"] != 1.0 || r["removed"] != 1.0 || r["badges"] != 3.0 || list[0]["id"] != 0.0 {
		t.Errorf("counts: %v", list)
	}

	// The first version, as going back would show it.
	path := fmt.Sprintf("/api/profiles/1/versions/%.0f", list[2]["id"])
	st, out := h.do(c, "GET", path, "", false)
	if st != 200 {
		t.Fatalf("a version: %d %v", st, out)
	}
	ch := out["changes"].(map[string]any)
	if a, r, d := texts(ch["added"]), texts(ch["replaced"]), texts(ch["removed"]); !slices.Equal(a, []string{"studio|Netflix"}) || !slices.Equal(r, []string{"studio|A24"}) || !slices.Equal(d, []string{"network|HBO"}) {
		t.Errorf("going back changes: +%v ~%v -%v", a, r, d)
	}
	var other []string
	for _, o := range ch["other"].([]any) {
		m := o.(map[string]any)
		other = append(other, fmt.Sprintf("%s: %s > %s", m["what"], m["from"], m["to"]))
	}
	if want := []string{"Name: Renamed > Mine", "Badge size: 90% > 100%", "Place of Audio format: bottom left > " + placeText(placesShown(nil)["audio"]), "Year in Silo: on > follows its images"}; !slices.Equal(other, want) {
		t.Errorf("settings:\n%q\nwant\n%q", other, want)
	}

	if st, out := h.do(c, "POST", path+"/restore", "", true); st != 200 {
		t.Fatalf("going back: %d %v", st, out)
	}
	back, err := h.app.store.Profile(context.Background(), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	a24 := back.Data.Assignments[1]
	if back.Name != "Mine" || back.Data.BadgeSize != 1 || a24.ImageURL != red || !strings.Contains(string(a24.Design), `"txt":"A24"`) || *a24.Plate != (badgekit.Plate{Fill: "#112233"}) || back.Data.Assignments[2].ImageData != blue {
		t.Errorf("back to the first version: %+v", back)
	}
	list = h.versions(c, 1)
	if len(list) != 4 || list[0]["backTo"] == nil || list[1]["backTo"] != nil || list[1]["what"] != want[0] {
		t.Errorf("history after going back: %v", list)
	}
}

// What a version changed, in words.
func TestProfileChangeWords(t *testing.T) {
	pic := func(target, url string) Assignment { return Assignment{Target: target, ImageURL: url} }
	base := Profile{Name: "P", PackURL: "https://a.example", PackName: "A", Data: ProfileData{Assignments: []Assignment{pic("studio|A24", "https://x/1"), pic("audio|Atmos", "https://x/2")}}}
	change := func(f func(p *Profile)) string {
		p := base
		p.Data.Assignments = slices.Clone(base.Data.Assignments)
		f(&p)
		return compareProfiles(&base, &p).words()
	}
	for want, f := range map[string]func(p *Profile){
		"Small changes": func(p *Profile) {
			// Another name, and a plate the older version did not name.
			p.Data.Assignments[0].Name, p.Data.Assignments[0].Plate = "Other", &badgekit.Plate{Fill: "#000000"}
		},
		"Studio: 1 badge removed":        func(p *Profile) { p.Data.Assignments = p.Data.Assignments[1:] },
		"Audio format: 1 badge replaced": func(p *Profile) { p.Data.Assignments[1].ImageURL = "https://x/3" },
		"Network: 2 badges added": func(p *Profile) {
			p.Data.Assignments = append(p.Data.Assignments, pic("network|HBO", "https://x/4"), pic("network|BBC", "https://x/5"))
		},
		"From another pack":                     func(p *Profile) { p.PackURL, p.PackName = "https://b.example", "B" },
		"Badge size set to 110%":                func(p *Profile) { p.Data.BadgeSize = 1.1 },
		"Badge order changed":                   func(p *Profile) { p.Data.Order = []string{"audio", "rating_imdb", "studio", "network"} },
		"Audio format turned off":               func(p *Profile) { p.Data.BadgeOn = map[string]bool{"audio": false} },
		"Badge look changed":                    func(p *Profile) { p.Data.Look = &badgekit.Look{Standard: true, Shape: "pill"} },
		"Options changed":                       func(p *Profile) { p.Data.EnableBadges, p.Data.FillCombined = true, true },
		"Rating badges changed":                 func(p *Profile) { p.Data.ManageRatings = true },
		"Audio format moved to the right edge":  func(p *Profile) { p.Data.Positions = map[string]string{"audio": "right-edge"} },
		"Studio values without an image hidden": func(p *Profile) { p.Data.ImageOnly = []string{"studio"} },
	} {
		if got := change(f); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	three := change(func(p *Profile) {
		p.Data.Assignments = []Assignment{pic("network|HBO", "https://x/4"), pic("network|BBC", "https://x/5"), pic("resolution|2160p", "https://x/6")}
	})
	if !strings.HasPrefix(three, "Network, Audio format and 2 more: 5 badges changed") {
		t.Errorf("many kinds: %q", three)
	}
	managed := func(logo string) *Profile {
		return &Profile{Data: ProfileData{ManageRatings: true, Ratings: []RatingSetting{{ID: "rating_imdb", Logo: logo}}, Order: []string{"audio", "rating_imdb", "studio", "network"}}}
	}
	if got := compareProfiles(managed("a"), managed("b")).words(); got != "Rating badges changed" {
		t.Errorf("rating badges: %q", got)
	}
	if got := orderText(managed("a").Data.Order); got != "Audio format, IMDb, Studio, …" {
		t.Errorf("order: %q", got)
	}
}

// A profile keeps its newest versions, up to a size, and each image once;
// they go with the profile.
func TestProfileHistoryLimits(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "owner@x.test", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	count := func(table string) (n int) {
		t.Helper()
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	p := &Profile{Name: "P", Data: ProfileData{Assignments: []Assignment{{Target: "studio|A24", ImageURL: "data:same"}, {Target: "studio|B", ImageURL: "data:0"}},
		Ratings: []RatingSetting{{ID: "rating_imdb", ImageData: "data:drawn"}, {ID: "rating_tmdb"}}}}
	save := func(image string) {
		t.Helper()
		p.Data.Assignments = slices.Clone(p.Data.Assignments)
		p.Data.Assignments[1].ImageURL = image
		if err := s.SaveProfile(ctx, u.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	for i := range keptVersions + 5 {
		save(fmt.Sprintf("data:%d", i))
	}
	list, err := s.ProfileVersions(ctx, u.ID, p.ID)
	if err != nil || len(list) != keptVersions {
		t.Fatalf("%d versions (%v), want %d", len(list), err, keptVersions)
	}
	if n := count("profile_images"); n != keptVersions+2 {
		t.Errorf("%d images kept, want one for each version and the two shared ones", n)
	}
	if err := s.unpackVersion(ctx, list[0]); err != nil || list[0].Data.Assignments[1].ImageURL != fmt.Sprintf("data:%d", keptVersions+3) || list[0].Data.Assignments[0].ImageURL != "data:same" || list[0].Data.Ratings[0].ImageData != "data:drawn" {
		t.Errorf("the newest version: %+v (%v)", list[0].Data, err)
	}

	// Two big versions do not fit together: only the newer stays, and even
	// one that is too big by itself does.
	big := func(c string) string { return "data:" + strings.Repeat(c, maxHistoryBytes*2/3) }
	save(big("a"))
	save(big("b"))
	if n := count("profile_versions"); n < 2 {
		t.Errorf("one big version pushed out all others: %d", n)
	}
	save("data:last")
	if list, _ := s.ProfileVersions(ctx, u.ID, p.ID); len(list) != 1 {
		t.Errorf("%d versions with two big ones, want the newest only", len(list))
	}

	// Somebody else sees none of it.
	if list, err := s.ProfileVersions(ctx, u.ID+1, p.ID); err != nil || len(list) != 0 {
		t.Errorf("another account's history: %v %v", list, err)
	}
	if err := s.DeleteProfile(ctx, u.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	if v, i := count("profile_versions"), count("profile_images"); v != 0 || i != 0 {
		t.Errorf("after deleting the profile: %d versions, %d images", v, i)
	}
}

// Requests that name no version, somebody else's, or meet a broken database.
func TestProfileHistoryRefusals(t *testing.T) {
	h := newHarness(t)
	c, friend := newClient(), newClient()
	h.signIn(c, "owner@x.test")
	h.signIn(friend, "friend@x.test")
	d := ProfileData{Assignments: []Assignment{{Target: "studio|A24", Name: "A24", ImageURL: madeImage(1)}}}
	h.do(c, "POST", "/api/profiles", profileJSON(t, "One", d), true)
	if st, out := h.do(c, "PUT", "/api/profiles/1", profileJSON(t, "Two", ProfileData{}), true); st != 200 {
		t.Fatalf("save: %d %v", st, out)
	}
	ask := func(c *http.Client, method, path string, want int) string {
		t.Helper()
		st, out := h.do(c, method, path, "", true)
		if st != want {
			t.Errorf("%s %s: %d %v, want %d", method, path, st, out, want)
		}
		text, _ := out["error"].(string)
		return text
	}
	ask(friend, "GET", "/api/profiles/1/versions", 404)
	ask(friend, "GET", "/api/profiles/1/versions/1", 404)
	ask(friend, "POST", "/api/profiles/1/versions/1/restore", 404)
	ask(newClient(), "GET", "/api/profiles/1/versions", 401)
	ask(c, "GET", "/api/profiles/x/versions", 400)
	ask(c, "GET", "/api/profiles/x/versions/1", 400)
	ask(c, "GET", "/api/profiles/1/versions/0", 400)
	ask(c, "GET", "/api/profiles/1/versions/9", 404)
	ask(c, "GET", "/api/profiles/2/versions/1", 404)

	db := h.app.store.db
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// A version this BadgARR would not save any more.
	exec(`INSERT INTO profile_versions (profile_id, name, pack_url, pack_name, data, saved_at) VALUES (1, '', '', '', '{}', 1)`)
	if text := ask(c, "POST", "/api/profiles/1/versions/2/restore", 422); !strings.Contains(text, "name") {
		t.Errorf("refused with %q", text)
	}
	// Its images are gone.
	exec(`DELETE FROM profile_images`)
	ask(c, "GET", "/api/profiles/1/versions/1", 500)
	if text := ask(c, "POST", "/api/profiles/1/versions/1/restore", 500); !strings.Contains(text, "history") || strings.Contains(text, "sql") {
		t.Errorf("a broken version: %q", text)
	}
	// Unreadable versions, and a profile whose stored data is no profile.
	exec(`UPDATE profile_versions SET data = 'x' WHERE id = 1`)
	ask(c, "GET", "/api/profiles/1/versions/1", 500)
	ask(c, "GET", "/api/profiles/1/versions", 500)
	exec(`DELETE FROM profile_versions`)
	exec(`UPDATE profiles SET data = 'x'`)
	ask(c, "GET", "/api/profiles/1/versions", 500)
	if st, out := h.do(c, "PUT", "/api/profiles/1", profileJSON(t, "Three", ProfileData{}), true); st != 200 {
		t.Errorf("saving over unreadable data: %d %v", st, out)
	}
	if n := len(h.versions(c, 1)); n != 1 {
		t.Errorf("unreadable data was kept as a version: %d", n)
	}
	// No history, no save: the profile stays as it was.
	exec(`DROP TABLE profile_images`)
	if st, _ := h.do(c, "PUT", "/api/profiles/1", profileJSON(t, "Four", d), true); st != 500 {
		t.Errorf("a save whose history fails: %d, want 500", st)
	}
	if p, err := h.app.store.Profile(context.Background(), 1, 1); err != nil || p.Name != "Three" {
		t.Errorf("after the failed save: %+v %v", p, err)
	}
	exec(`DROP TABLE profile_versions`)
	ask(c, "GET", "/api/profiles/1/versions", 500)
}

// A backup brings a profile's history back with it.
func TestProfileHistoryInBackups(t *testing.T) {
	s, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	u, _ := s.CreateUser(ctx, "owner@x.test", "", "", true)
	p := &Profile{Name: "Before", Data: ProfileData{Assignments: []Assignment{{Target: "studio|A24", ImageURL: "data:a"}}}}
	for _, name := range []string{"Before", "After"} {
		p.Name = name
		if err := s.SaveProfile(ctx, u.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	b, err := s.MakeBackup(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProfile(ctx, u.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(s.dir, backupDirName, b.Name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	copied, err := s.stageCopy(f, maxRestoreBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, copied); err != nil {
		t.Fatal(err)
	}
	list, err := s.ProfileVersions(ctx, u.ID, p.ID)
	if err != nil || len(list) != 1 || list[0].Name != "Before" || time.Since(list[0].Updated) > time.Minute {
		t.Fatalf("history after restoring: %+v %v", list, err)
	}
	if err := s.unpackVersion(ctx, list[0]); err != nil || list[0].Data.Assignments[0].ImageURL != "data:a" {
		t.Errorf("its image: %+v %v", list[0].Data, err)
	}
}
