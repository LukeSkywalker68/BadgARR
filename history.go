package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// A profile's history (its History tab): each save that changes a profile
// keeps the version it replaces. A person can compare a kept version with
// the profile as it is, go back to it, or keep it as a profile of its own.
//
//	GET  /api/profiles/{id}/versions                    the versions, newest first, and what each changed
//	GET  /api/profiles/{id}/versions/{version}          one version, and what going back to it changes
//	POST /api/profiles/{id}/versions/{version}/restore  goes back to it

const historySchema = `
CREATE TABLE IF NOT EXISTS profile_versions (
  id INTEGER PRIMARY KEY,
  profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  pack_url TEXT NOT NULL,
  pack_name TEXT NOT NULL,
  data TEXT NOT NULL,
  saved_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS profile_versions_profile ON profile_versions(profile_id);
CREATE TABLE IF NOT EXISTS profile_images (
  profile_id INTEGER NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
  hash TEXT NOT NULL,
  data TEXT NOT NULL,
  PRIMARY KEY (profile_id, hash)
);
`

const (
	// keptVersions is how many earlier versions a profile keeps.
	keptVersions = 30
	// maxHistoryBytes is how much a profile's earlier versions may take,
	// their images included. The oldest go first; one is always kept.
	maxHistoryBytes = 24 << 20
	// imageRef stands in a kept version for an image, before its hash.
	imageRef = "img:"
)

var imageRefs = regexp.MustCompile(`"` + imageRef + `([0-9a-f]{64})"`)

// ---------- images, kept once

// packImages takes the images a profile carries itself (made badges, the
// drawings of SVG ones) and made badges' settings out of its data and puts
// their hashes there: versions of a profile share most of them.
func packImages(d ProfileData) (ProfileData, map[string]string) {
	images := map[string]string{}
	ref := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		h := hex.EncodeToString(sum[:])
		images[h] = s
		return imageRef + h
	}
	d.Assignments = slices.Clone(d.Assignments)
	for i := range d.Assignments {
		as := &d.Assignments[i]
		if strings.HasPrefix(as.ImageURL, "data:") {
			as.ImageURL = ref(as.ImageURL)
		}
		if as.ImageData != "" {
			as.ImageData = ref(as.ImageData)
		}
		if len(as.Design) > 0 {
			as.Design = json.RawMessage(strconv.Quote(ref(string(as.Design))))
		}
	}
	d.Ratings = slices.Clone(d.Ratings)
	for i := range d.Ratings {
		if st := &d.Ratings[i]; st.ImageData != "" {
			st.ImageData = ref(st.ImageData)
		}
	}
	return d, images
}

// unpackImages puts a packed version's images back.
func unpackImages(d *ProfileData, image func(hash string) (string, error)) error {
	var failed error
	back := func(s string) string {
		hash, ok := strings.CutPrefix(s, imageRef)
		if !ok || failed != nil {
			return s
		}
		data, err := image(hash)
		if err != nil {
			failed = err
		}
		return data
	}
	for i := range d.Assignments {
		as := &d.Assignments[i]
		as.ImageURL, as.ImageData = back(as.ImageURL), back(as.ImageData)
		var design string
		if json.Unmarshal(as.Design, &design) == nil {
			as.Design = json.RawMessage(back(design))
		}
	}
	for i := range d.Ratings {
		d.Ratings[i].ImageData = back(d.Ratings[i].ImageData)
	}
	return failed
}

// ---------- the store

// keepVersion keeps a profile as it is stored, before a save replaces it.
func keepVersion(ctx context.Context, tx *sql.Tx, old *Profile, data string) error {
	if err := json.Unmarshal([]byte(data), &old.Data); err != nil {
		// Unreadable data was no profile anybody could go back to.
		slog.Warn("profiles: the version before a save was not kept", "profile", old.ID, "err", err)
		return nil
	}
	packed, images := packImages(old.Data)
	b, err := json.Marshal(packed)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO profile_versions (profile_id, name, pack_url, pack_name, data, saved_at) VALUES (?, ?, ?, ?, ?, ?)`,
		old.ID, old.Name, old.PackURL, old.PackName, string(b), old.Updated.Unix()); err != nil {
		return err
	}
	for hash, img := range images {
		if _, err := tx.ExecContext(ctx, `INSERT INTO profile_images (profile_id, hash, data) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, old.ID, hash, img); err != nil {
			return err
		}
	}
	return pruneVersions(ctx, tx, old.ID)
}

// pruneVersions drops the versions past keptVersions or maxHistoryBytes,
// the oldest first, and the images only they had.
func pruneVersions(ctx context.Context, tx *sql.Tx, profileID int64) error {
	sizes := map[string]int{}
	rows, err := tx.QueryContext(ctx, `SELECT hash, length(data) FROM profile_images WHERE profile_id = ?`, profileID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var hash string
		var n int
		if err := rows.Scan(&hash, &n); err != nil {
			return err
		}
		sizes[hash] = n
	}
	if err := rows.Err(); err != nil {
		return err
	}
	versions, err := tx.QueryContext(ctx, `SELECT id, data FROM profile_versions WHERE profile_id = ? ORDER BY id DESC`, profileID)
	if err != nil {
		return err
	}
	defer versions.Close()
	used := map[string]bool{}
	var drop []int64
	for n, total := 0, 0; versions.Next(); n++ {
		var id int64
		var data string
		if err := versions.Scan(&id, &data); err != nil {
			return err
		}
		size := len(data)
		var fresh []string
		for _, m := range imageRefs.FindAllStringSubmatch(data, -1) {
			if !used[m[1]] && !slices.Contains(fresh, m[1]) {
				fresh = append(fresh, m[1])
				size += sizes[m[1]]
			}
		}
		if len(drop) > 0 || n >= keptVersions || n > 0 && total+size > maxHistoryBytes {
			drop = append(drop, id)
			continue
		}
		total += size
		for _, hash := range fresh {
			used[hash] = true
		}
	}
	if err := versions.Err(); err != nil {
		return err
	}
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM profile_versions WHERE id = ?`, id); err != nil {
			return err
		}
	}
	for hash := range sizes {
		if used[hash] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM profile_images WHERE profile_id = ? AND hash = ?`, profileID, hash); err != nil {
			return err
		}
	}
	return nil
}

// keptVersion is an earlier version of a profile: version is its own
// number, ID the profile's, Updated when it was saved, and its images are
// packed. The profile as it is now has version 0.
type keptVersion struct {
	version int64
	Profile
}

// The queries for a user's kept versions: all of a profile's, or one.
const (
	versionsSQL = `SELECT v.id, v.profile_id, v.name, v.pack_url, v.pack_name, v.data, v.saved_at, p.created_at
		FROM profile_versions v JOIN profiles p ON p.id = v.profile_id WHERE v.profile_id = ? AND p.user_id = ?`
	allVersionsSQL = versionsSQL + ` ORDER BY v.id DESC`
	oneVersionSQL  = versionsSQL + ` AND v.id = ?`
)

func scanVersion(row interface{ Scan(...any) error }) (*keptVersion, error) {
	var v keptVersion
	var data string
	var saved, created int64
	if err := row.Scan(&v.version, &v.ID, &v.Name, &v.PackURL, &v.PackName, &data, &saved, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal([]byte(data), &v.Data); err != nil {
		return nil, err
	}
	v.Updated, v.Created = unix(saved), unix(created)
	return &v, nil
}

// ProfileVersions are a profile's earlier versions, newest first.
func (s *Store) ProfileVersions(ctx context.Context, userID, profileID int64) ([]*keptVersion, error) {
	rows, err := s.db.QueryContext(ctx, allVersionsSQL, profileID, userID) // NOSONAR: built only from constants; values go in as ? parameters
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*keptVersion
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ProfileVersion is one earlier version of a profile, its images packed.
func (s *Store) ProfileVersion(ctx context.Context, userID, profileID, version int64) (*keptVersion, error) {
	return scanVersion(s.db.QueryRowContext(ctx, oneVersionSQL, profileID, userID, version)) // NOSONAR: built only from constants; values go in as ? parameters
}

// unpackVersion puts a kept version's images back.
func (s *Store) unpackVersion(ctx context.Context, v *keptVersion) error {
	return unpackImages(&v.Data, func(hash string) (string, error) {
		var data string
		err := s.db.QueryRowContext(ctx, `SELECT data FROM profile_images WHERE profile_id = ? AND hash = ?`, v.ID, hash).Scan(&data)
		return data, err
	})
}

// ---------- what changed

// settingChange is one of a profile's settings in two versions.
type settingChange struct {
	What string `json:"what"`
	From string `json:"from"`
	To   string `json:"to"`
	say  string // the change in a few words, for the list of versions
}

// profileChanges is what differs between two versions of a profile: the
// badge values (as targets) whose image was added, replaced or removed, and
// the settings.
type profileChanges struct {
	Added    []string        `json:"added"`
	Replaced []string        `json:"replaced"`
	Removed  []string        `json:"removed"`
	Other    []settingChange `json:"other"`
}

// sameBadge says whether two assignments show the same badge. The drawing
// of an SVG badge does not count, as each browser draws it a little
// differently, nor does a plate that one of them does not name.
func sameBadge(a, b Assignment) bool {
	return a.ImageURL == b.ImageURL && (a.Plate == nil || b.Plate == nil || *a.Plate == *b.Plate)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func sizeText(level float64) string {
	if level == 0 {
		return "Silo's own"
	}
	return fmt.Sprintf("%.0f%%", math.Round(level*100))
}

func placeText(pos string) string { return strings.ReplaceAll(pos, "-", " ") }

// orderText names the first badges of a profile's badge order.
func orderText(order []string) string {
	if len(order) == 0 {
		return "Silo's order"
	}
	var names []string
	for _, id := range order[:min(3, len(order))] {
		name := BadgeLabels[id]
		if b, ok := badgekit.RatingBadgeByID(id); ok {
			name = b.Label
		}
		names = append(names, name)
	}
	if len(order) > len(names) {
		names = append(names, "…")
	}
	return strings.Join(names, ", ")
}

func lookText(l *badgekit.Look) string {
	if l == nil || !l.Standard {
		return "as in the pack"
	}
	parts := []string{"one size"}
	for _, p := range [][2]string{{l.Plate, " plate"}, {l.Border, " border"}, {l.Shape, ""}} {
		if p[0] != "" {
			parts = append(parts, p[0]+p[1])
		}
	}
	return strings.Join(parts, ", ")
}

// switchText is whether a badge is on in Silo in a profile's BadgeOn.
func switchText(on map[string]bool, badge string) string {
	if v, ok := on[badge]; ok {
		return onOff(v)
	}
	return "follows its images"
}

// sortedUnion is the keys of both maps, in order.
func sortedUnion[V any](a, b map[string]V) []string {
	keys := maps.Clone(a)
	if keys == nil {
		keys = map[string]V{}
	}
	maps.Copy(keys, b)
	return sortedKeys(keys)
}

// compareProfiles is what differs in version to, seen from version from.
func compareProfiles(from, to *Profile) profileChanges {
	c := profileChanges{Added: []string{}, Replaced: []string{}, Removed: []string{}, Other: []settingChange{}}
	index := func(list []Assignment) map[string]Assignment {
		m := make(map[string]Assignment, len(list))
		for _, as := range list {
			m[as.Target] = as
		}
		return m
	}
	was, is := index(from.Data.Assignments), index(to.Data.Assignments)
	for _, t := range sortedUnion(was, is) {
		a, before := was[t]
		b, after := is[t]
		switch {
		case !before:
			c.Added = append(c.Added, t)
		case !after:
			c.Removed = append(c.Removed, t)
		case !sameBadge(a, b):
			c.Replaced = append(c.Replaced, t)
		}
	}

	set := func(what, a, b, say string) {
		if a != b {
			c.Other = append(c.Other, settingChange{What: what, From: a, To: b, say: say})
		}
	}
	a, b := &from.Data, &to.Data
	set("Name", from.Name, to.Name, fmt.Sprintf("Renamed to “%s”", to.Name))
	if from.PackURL != to.PackURL {
		set("Pack", from.PackName, to.PackName, "From another pack")
	}
	set("Badge size", sizeText(a.BadgeSize), sizeText(b.BadgeSize), "Badge size set to "+sizeText(b.BadgeSize))
	places, placed := placesShown(a.Positions), placesShown(b.Positions)
	for _, badge := range sortedUnion(places, placed) {
		label := BadgeLabels[badge]
		set("Place of "+label, placeText(places[badge]), placeText(placed[badge]), label+" moved to the "+placeText(placed[badge]))
	}
	if !slices.Equal(a.Order, b.Order) {
		c.Other = append(c.Other, settingChange{What: "Badge order", From: orderText(a.Order), To: orderText(b.Order), say: "Badge order changed"})
	}
	for _, badge := range sortedUnion(a.BadgeOn, b.BadgeOn) {
		label, now := BadgeLabels[badge], switchText(b.BadgeOn, badge)
		say := label + " turned " + now
		if _, chosen := b.BadgeOn[badge]; !chosen {
			say = label + " " + now
		}
		set(label+" in Silo", switchText(a.BadgeOn, badge), now, say)
	}
	for _, badge := range slices.Sorted(maps.Keys(badgekit.OpenBadges)) {
		hides := func(d *ProfileData) string {
			if slices.Contains(d.ImageOnly, badge) {
				return "hidden"
			}
			return "shown as text"
		}
		set(BadgeLabels[badge]+" values without an image", hides(a), hides(b), BadgeLabels[badge]+" values without an image "+hides(b))
	}
	set("Badge look", lookText(a.Look), lookText(b.Look), "Badge look changed")
	set("Turn on badges that get an image", onOff(a.EnableBadges), onOff(b.EnableBadges), "Options changed")
	set("Remove images from earlier packs", onOff(a.ReplaceExisting), onOff(b.ReplaceExisting), "Options changed")
	set("Dolby Vision badge for DV + HDR10", onOff(a.FillCombined), onOff(b.FillCombined), "Options changed")
	set("Rating badges set by this profile", onOff(a.ManageRatings), onOff(b.ManageRatings), "Rating badges changed")
	if a.ManageRatings && b.ManageRatings && !reflect.DeepEqual(a.Ratings, b.Ratings) {
		c.Other = append(c.Other, settingChange{What: "Rating badges", From: "one set", To: "another set", say: "Rating badges changed"})
	}
	return c
}

// words is the change in a line: "Studio and Network: 52 badges changed ·
// Badge size set to 90%".
func (c profileChanges) words() string {
	var parts []string
	if n := len(c.Added) + len(c.Replaced) + len(c.Removed); n > 0 {
		kinds := map[string]int{}
		for _, t := range slices.Concat(c.Added, c.Replaced, c.Removed) {
			badge, _, _ := strings.Cut(t, "|")
			kinds[BadgeLabels[badge]]++
		}
		// The badges with the most changes first.
		names := slices.SortedFunc(maps.Keys(kinds), func(a, b string) int {
			if kinds[a] != kinds[b] {
				return kinds[b] - kinds[a]
			}
			return strings.Compare(a, b)
		})
		what := names[0]
		switch {
		case len(names) == 2:
			what += " and " + names[1]
		case len(names) > 2:
			what += fmt.Sprintf(", %s and %d more", names[1], len(names)-2)
		}
		done := "changed"
		switch n {
		case len(c.Added):
			done = "added"
		case len(c.Replaced):
			done = "replaced"
		case len(c.Removed):
			done = "removed"
		}
		noun := "badges"
		if n == 1 {
			noun = "badge"
		}
		parts = append(parts, fmt.Sprintf("%s: %d %s %s", what, n, noun, done))
	}
	for _, o := range c.Other {
		if !slices.Contains(parts, o.say) {
			parts = append(parts, o.say)
		}
	}
	switch {
	case len(parts) == 0:
		return "Small changes"
	case len(parts) > 2:
		return fmt.Sprintf("%s · %s and %d more", parts[0], parts[1], len(parts)-2)
	}
	return strings.Join(parts, " · ")
}

// ---------- the API

// versionRow is a version in the list; id 0 is the profile as it is now.
type versionRow struct {
	ID       int64     `json:"id"`
	Saved    time.Time `json:"saved"`
	What     string    `json:"what"`
	Badges   int       `json:"badges"`
	Added    int       `json:"added"`
	Replaced int       `json:"replaced"`
	Removed  int       `json:"removed"`
	// BackTo is when the older version was saved that this one equals:
	// somebody went back to it.
	BackTo *time.Time `json:"backTo,omitempty"`
}

// sameVersion says whether two packed versions hold the same.
func sameVersion(a, b *Profile) bool {
	return a.Name == b.Name && a.PackURL == b.PackURL && a.PackName == b.PackName && reflect.DeepEqual(a.Data, b.Data)
}

// versionRows describes a profile's versions, newest first: each by what it
// changed from the one before it.
func versionRows(list []*keptVersion) []versionRow {
	out := make([]versionRow, len(list))
	for i, v := range list {
		row := versionRow{ID: v.version, Saved: v.Updated, Badges: len(v.Data.Assignments)}
		if i+1 < len(list) {
			c := compareProfiles(&list[i+1].Profile, &v.Profile)
			row.What, row.Added, row.Replaced, row.Removed = c.words(), len(c.Added), len(c.Replaced), len(c.Removed)
			for _, older := range list[i+1:] {
				if sameVersion(&older.Profile, &v.Profile) {
					row.BackTo = &older.Updated
					break
				}
			}
		} else {
			row.What = "The oldest version kept"
			if len(list) == 1 {
				row.What = "The profile as it is now"
			}
			if v.Updated.Equal(v.Created) {
				row.What = "Made"
				if v.PackName != "" {
					row.What = "Made from " + v.PackName
				}
			}
		}
		out[i] = row
	}
	return out
}

// versionOf reads the profile and version a request names; it has answered
// the request when it returns nil.
func (a *App) versionOf(w http.ResponseWriter, r *http.Request, u *User) *keptVersion {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return nil
	}
	version, err := strconv.ParseInt(r.PathValue("version"), 10, 64)
	if err != nil || version <= 0 {
		writeError(w, http.StatusBadRequest, errors.New("bad id"))
		return nil
	}
	v, err := a.store.ProfileVersion(r.Context(), u.ID, id, version)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("this version is no longer kept"))
		return nil
	}
	if err != nil {
		versionNotRead(w, u, err)
		return nil
	}
	return v
}

// versionNotRead answers a request the database failed: 500 in plain
// words, the database's own in BadgARR's log.
func versionNotRead(w http.ResponseWriter, u *User, err error) {
	slog.Error("profiles: history not read", "user", u.ID, "err", err)
	writeError(w, http.StatusInternalServerError, plainError("BadgARR could not read the profile's history; try again in a moment"))
}

// currentVersion is the profile as it is now, packed like a kept version.
func (a *App) currentVersion(ctx context.Context, userID, id int64) (*keptVersion, error) {
	p, err := a.store.Profile(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	p.Data, _ = packImages(p.Data)
	return &keptVersion{Profile: *p}, nil
}

// GET /api/profiles/{id}/versions
func (a *App) listVersions(w http.ResponseWriter, r *http.Request, u *User) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, err := a.currentVersion(r.Context(), u.ID, id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, errors.New("no such profile"))
		return
	}
	if err != nil {
		versionNotRead(w, u, err)
		return
	}
	list, err := a.store.ProfileVersions(r.Context(), u.ID, id)
	if err != nil {
		versionNotRead(w, u, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versionRows(append([]*keptVersion{now}, list...)), "keep": keptVersions})
}

// GET /api/profiles/{id}/versions/{version}: the version as a profile, and
// what going back to it changes.
func (a *App) getVersion(w http.ResponseWriter, r *http.Request, u *User) {
	v := a.versionOf(w, r, u)
	if v == nil {
		return
	}
	now, err := a.currentVersion(r.Context(), u.ID, v.ID)
	if err != nil {
		versionNotRead(w, u, err)
		return
	}
	changes := compareProfiles(&now.Profile, &v.Profile)
	if err := a.store.unpackVersion(r.Context(), v); err != nil {
		versionNotRead(w, u, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profile": v.Profile, "changes": changes})
}

// POST /api/profiles/{id}/versions/{version}/restore: the profile becomes
// what it was in that version. This is a save like any other: the profile
// as it is now is kept too, and Silo servers using it apply it.
func (a *App) restoreVersion(w http.ResponseWriter, r *http.Request, u *User) {
	v := a.versionOf(w, r, u)
	if v == nil {
		return
	}
	if err := a.store.unpackVersion(r.Context(), v); err != nil {
		versionNotRead(w, u, err)
		return
	}
	p := v.Profile
	// It was a good profile when it was saved; a newer BadgARR may ask more.
	if err := validateProfile(&p); err != nil {
		writeError(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err := a.store.SaveProfile(r.Context(), u.ID, &p); err != nil {
		profileNotSaved(w, u, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "The profile is back to that version."})
}
