package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// decodeDocument parses the stored Poster badges document, or starts the
// minimal valid one when none is stored.
func decodeDocument(stored string) (map[string]any, error) {
	doc := map[string]any{}
	if s := strings.TrimSpace(stored); s != "" && s != "null" {
		if err := json.Unmarshal([]byte(s), &doc); err != nil {
			return nil, fmt.Errorf("the stored Poster badges setting is not valid JSON: %w", err)
		}
	}
	if _, ok := doc["version"]; !ok {
		doc["version"] = 2
	}
	if _, ok := doc["preset"]; !ok {
		doc["preset"] = "classic"
	}
	if _, ok := doc["order"]; !ok {
		doc["order"] = []any{}
	}
	if _, ok := doc["items"].(map[string]any); !ok {
		doc["items"] = map[string]any{}
	}
	return doc, nil
}

func encodeDocument(doc map[string]any) (string, error) {
	data, err := json.Marshal(doc)
	return string(data), err
}

// BadgeSettings is the size and preset of the server-wide default.
type BadgeSettings struct {
	// Level is the size the pages show (0.45 to 2): Silo's own style.size
	// from 0.75 up, and below that 0.75 with the artwork drawn smaller.
	Level       float64            `json:"level"`
	ImageScale  float64            `json:"imageScale"`
	Size        float64            `json:"size"`
	Preset      string             `json:"preset"`
	Metrics     map[string]float64 `json:"metrics"` // fontSize, paddingBlock of the preset
	MinSize     float64            `json:"minSize"`
	MaxSize     float64            `json:"maxSize"`
	ValueImages int                `json:"valueImages"`
}

// posterStyleOf reads how Silo draws its own badges from the settings: the
// preset, the style on top of it and the colours of single badges.
func posterStyleOf(doc map[string]any) badgekit.PosterStyle {
	var out badgekit.PosterStyle
	if style, ok := doc["style"].(map[string]any); ok {
		// A field that is not as Silo documents it is left out.
		if data, err := json.Marshal(style); err == nil {
			_ = json.Unmarshal(data, &out)
		}
	}
	out.Preset, _ = doc["preset"].(string)
	out.Accents = map[string]string{}
	items, _ := doc["items"].(map[string]any)
	for id, raw := range items {
		if item, ok := raw.(map[string]any); ok {
			out.Accents[id], _ = item["accentColor"].(string)
		}
	}
	return out.Clean()
}

// ReadPosterStyle is how Silo draws its own badges now; nil when it cannot
// be read.
func ReadPosterStyle(ctx context.Context, client *SiloClient) *badgekit.PosterStyle {
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return nil
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return nil
	}
	out := posterStyleOf(doc)
	return &out
}

func badgeSettingsOf(doc map[string]any) BadgeSettings {
	size := 1.0
	if style, ok := doc["style"].(map[string]any); ok {
		if v, ok := style["size"].(float64); ok && v > 0 {
			size = v
		}
	}
	preset, _ := doc["preset"].(string)
	m, ok := badgekit.PresetMetrics[preset]
	if !ok {
		m = badgekit.PresetMetrics["classic"]
	}
	count := 0
	if items, ok := doc["items"].(map[string]any); ok {
		for _, raw := range items {
			if item, ok := raw.(map[string]any); ok {
				if vi, ok := item["valueImages"].(map[string]any); ok {
					count += len(vi)
				}
			}
		}
	}
	return BadgeSettings{
		Level: size, ImageScale: 1, MinSize: badgekit.MinLevel, MaxSize: badgekit.MaxLevel,
		Size: size, Preset: preset, ValueImages: count,
		Metrics: map[string]float64{"fontSize": m[0], "paddingBlock": m[1]},
	}
}

// withScale completes settings with the scale the imported images were
// drawn at: below 1, the level is Silo's stored size times that scale (75%
// times it, as the plug-in sets sizes below 75%).
func (bs *BadgeSettings) withScale(scale float64) {
	if scale <= 0 {
		return
	}
	bs.ImageScale = scale
	if scale < badgekit.MaxImageScale {
		bs.Level = math.Round(bs.Size*scale*100) / 100
	}
}

// ReadBadgeSettings returns the size and preset of the server-wide default,
// and the scale the imported badge images were drawn at.
func ReadBadgeSettings(ctx context.Context, client *SiloClient) (BadgeSettings, error) {
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return BadgeSettings{}, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return BadgeSettings{}, err
	}
	out := badgeSettingsOf(doc)
	if scale, err := currentImageScale(ctx, client); err == nil {
		out.withScale(scale)
	}
	return out, nil
}

// rescalable lists the imported badge images whose artwork the size setting
// shrinks: every pack except the rating logos, which sit beside a score.
func rescalable(images []OverlayImage) []OverlayImage {
	var out []OverlayImage
	for _, img := range images {
		if pack, _, ok := splitImageName(img.Name); ok && !badgekit.IsRatingsPack(pack) {
			out = append(out, img)
		}
	}
	return out
}

// drawnScales is the artwork scale of each badge image this plug-in
// uploaded, by ref. A ref names the stored bytes, so an image's scale never
// changes. The Syncer keeps them in instance state (scalesKey); measuring
// (measureImageScale) is the fallback for images uploaded before that.
var drawnScales = struct {
	sync.Mutex
	m map[string]float64
}{m: map[string]float64{}}

// recordedScale is the scale ref was uploaded at, if the plug-in knows it.
func recordedScale(ref string) (float64, bool) {
	drawnScales.Lock()
	defer drawnScales.Unlock()
	s, ok := drawnScales.m[ref]
	return s, ok
}

// recordScales remembers the scales of uploaded images (ref -> scale).
func recordScales(add map[string]float64) {
	drawnScales.Lock()
	defer drawnScales.Unlock()
	for ref, s := range add {
		if s >= minImageScale && s <= maxImageScale {
			drawnScales.m[ref] = s
		}
	}
}

// keptScales forgets the scales of images outside keep (nil keeps all) and
// returns a copy of the rest, to save.
func keptScales(keep map[string]bool) map[string]float64 {
	drawnScales.Lock()
	defer drawnScales.Unlock()
	out := map[string]float64{}
	for ref, s := range drawnScales.m {
		if keep != nil && !keep[ref] {
			delete(drawnScales.m, ref)
			continue
		}
		out[ref] = s
	}
	return out
}

// valueImageRefs is every image ref a badge value of doc shows.
func valueImageRefs(doc map[string]any) map[string]bool {
	out := map[string]bool{}
	items, _ := doc["items"].(map[string]any)
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		vi, _ := item["valueImages"].(map[string]any)
		for _, r := range vi {
			if ref, ok := r.(string); ok && ref != "" {
				out[ref] = true
			}
		}
	}
	return out
}

// currentImageScale is the scale the badge images Silo shows now were drawn
// at (docImageScale); 1 when it shows none of this plug-in's.
func currentImageScale(ctx context.Context, client *SiloClient) (float64, error) {
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return 0, err
	}
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return 0, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return 0, err
	}
	scale, _ := docImageScale(ctx, client, cfg.Images, doc)
	return scale, nil
}

// maxMeasured is how many images docImageScale downloads to measure.
const maxMeasured = 6

// docImageScale is the most common artwork scale of the imported images
// doc's badge values show (a very wide badge alone can read low), and how
// many images voted. Images in the library that no badge shows do not
// count. A scale the plug-in recorded at upload wins; other images are
// measured, up to maxMeasured. No image: 1.
func docImageScale(ctx context.Context, client *SiloClient, images []OverlayImage, doc map[string]any) (float64, int) {
	shown := valueImageRefs(doc)
	var refs []string
	for _, img := range rescalable(images) {
		if shown[img.Ref] {
			refs = append(refs, img.Ref)
		}
	}
	sort.Strings(refs)
	votes := map[float64]int{}
	best, bestVotes, total, measured := badgekit.MaxImageScale, 0, 0, 0
	for _, ref := range refs {
		scale, ok := recordedScale(ref)
		if !ok {
			if measured >= maxMeasured {
				continue
			}
			measured++
			data, err := client.DownloadImage(ctx, ref)
			if err != nil {
				continue
			}
			if scale, err = measureImageScale(data); err != nil {
				continue
			}
		}
		total++
		votes[scale]++
		if votes[scale] > bestVotes || (votes[scale] == bestVotes && scale < best) {
			best, bestVotes = scale, votes[scale]
		}
	}
	return best, total
}

// LibraryImage is one image of Silo's badge library this plug-in imported.
type LibraryImage struct {
	Ref    string   `json:"ref"`
	Name   string   `json:"name"`
	Badge  string   `json:"badge"` // the badge's own name, from the image label
	URL    string   `json:"url"`
	UsedBy []string `json:"usedBy"` // "Resolution: 2160p", …
	// Target is the Silo badge value (badge|key) that shows the image, or
	// "" when none does.
	Target string `json:"target"`
}

// LibraryPack groups imported images by the pack they came from.
type LibraryPack struct {
	Name   string         `json:"name"`
	Images []LibraryImage `json:"images"`
	Used   int            `json:"used"` // images shown by at least one badge
}

type libraryResponse struct {
	Packs      []LibraryPack `json:"packs"`
	Total      int           `json:"total"`
	LibraryMax int           `json:"libraryMax"`
	Unused     int           `json:"unused"` // imported images no badge shows
}

// splitImageName reads "BadgARR <pack>: <badge>" or "BadgARR <badge>", and
// the same names of the old Nuvio Badges plug-in ("Nuvio …"). Imports
// before pack names existed have no pack.
func splitImageName(name string) (pack, badge string, ok bool) {
	rest, found := strings.CutPrefix(name, imageNamePrefix)
	if !found {
		if rest, found = strings.CutPrefix(name, legacyImagePrefix); !found {
			return "", "", false
		}
	}
	if p, b, has := strings.Cut(rest, ": "); has {
		return p, b, true
	}
	return "", rest, true
}

// usage maps each image ref to the badge values that show it.
func usage(doc map[string]any) map[string][]string {
	out := map[string][]string{}
	items, _ := doc["items"].(map[string]any)
	for badge, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		label := badgekit.BadgeLabels[badge]
		if label == "" {
			label = badge
		}
		if ref, ok := item["image"].(string); ok {
			out[ref] = append(out[ref], label+": icon")
		}
		if vi, ok := item["valueImages"].(map[string]any); ok {
			for key, r := range vi {
				if ref, ok := r.(string); ok {
					out[ref] = append(out[ref], label+": "+key)
				}
			}
		}
	}
	for ref := range out {
		sort.Strings(out[ref])
	}
	return out
}

// ListLibrary returns the images this plug-in imported, grouped by pack.
func ListLibrary(ctx context.Context, client *SiloClient) (*libraryResponse, error) {
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return nil, err
	}
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return nil, err
	}
	used := usage(doc)
	shownAt := valueTargets(doc)
	byPack := map[string]*LibraryPack{}
	var order []string
	for _, img := range cfg.Images {
		pack, badge, ok := splitImageName(img.Name)
		if !ok {
			continue
		}
		if pack == "" {
			pack = "Earlier imports"
		}
		p := byPack[pack]
		if p == nil {
			p = &LibraryPack{Name: pack}
			byPack[pack] = p
			order = append(order, pack)
		}
		imageURL := img.URL
		if imageURL == "" {
			imageURL = "/api/v2/overlay-images/" + url.PathEscape(img.Ref)
		}
		usedBy := used[img.Ref]
		if usedBy == nil {
			usedBy = []string{}
		}
		p.Images = append(p.Images, LibraryImage{Ref: img.Ref, Name: img.Name, Badge: badge, URL: imageURL, UsedBy: usedBy, Target: shownAt[img.Ref]})
		if len(usedBy) > 0 {
			p.Used++
		}
	}
	out := &libraryResponse{Packs: []LibraryPack{}, Total: len(cfg.Images), LibraryMax: maxLibrarySize}
	for _, name := range order {
		p := byPack[name]
		out.Unused += len(p.Images) - p.Used
		out.Packs = append(out.Packs, *p)
	}
	return out, nil
}

// removeRefs drops every use of refs from the document and reports how many
// badge values lost their image.
func removeRefs(doc map[string]any, refs map[string]bool) int {
	removed := 0
	items, _ := doc["items"].(map[string]any)
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if ref, ok := item["image"].(string); ok && refs[ref] {
			delete(item, "image")
			removed++
		}
		if vi, ok := item["valueImages"].(map[string]any); ok {
			for key, r := range vi {
				if ref, ok := r.(string); ok && refs[ref] {
					delete(vi, key)
					removed++
				}
			}
			if len(vi) == 0 {
				delete(item, "valueImages")
			}
		}
	}
	return removed
}

// DeleteImages takes refs out of the server-wide default first, so no badge
// points at a missing image, then deletes them from Silo's image library.
func DeleteImages(ctx context.Context, client *SiloClient, refs []string) (string, error) {
	if len(refs) == 0 {
		return "", errors.New("nothing selected to delete")
	}
	set := map[string]bool{}
	for _, r := range refs {
		set[r] = true
	}
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return "", err
	}
	// Only images this plug-in imported may be deleted.
	known := map[string]bool{}
	for _, img := range cfg.Images {
		if _, _, ok := splitImageName(img.Name); ok {
			known[img.Ref] = true
		}
	}
	for r := range set {
		if !known[r] {
			return "", fmt.Errorf("image %s is not one this plug-in imported", r)
		}
	}

	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return "", err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return "", err
	}
	cleared := removeRefs(doc, set)
	if cleared > 0 {
		encoded, err := encodeDocument(doc)
		if err != nil {
			return "", err
		}
		if err := client.SaveCardOverlays(ctx, encoded, etag); err != nil {
			return "", err
		}
	}
	deleted, failed := 0, []string{}
	for r := range set {
		if err := client.DeleteImage(ctx, r); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		deleted++
	}
	msg := fmt.Sprintf("Deleted %s", plural(deleted, "image"))
	if cleared > 0 {
		msg += fmt.Sprintf(" and removed %s from the Poster badges", plural(cleared, "badge value"))
	}
	msg += "."
	if len(failed) > 0 {
		return msg, fmt.Errorf("%s %d could not be deleted: %s", msg, len(failed), failed[0])
	}
	return msg, nil
}

// DeleteImage removes one image from Silo's badge library. An image that is
// already gone counts as deleted.
func (c *SiloClient) DeleteImage(ctx context.Context, ref string) error {
	resp, data, err := c.do(ctx, http.MethodDelete, "/api/v2/admin/overlay-images/"+url.PathEscape(ref), nil, "", nil)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return &apiError{resp.StatusCode, string(data)}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// DownloadImage reads one image's stored bytes back from Silo.
func (c *SiloClient) DownloadImage(ctx context.Context, ref string) ([]byte, error) {
	resp, data, err := c.do(ctx, http.MethodGet, "/api/v2/overlay-images/"+url.PathEscape(ref), nil, "", map[string]string{"Accept": "image/webp,image/*;q=0.9,*/*;q=0.5"})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &apiError{resp.StatusCode, string(data)}
	}
	return data, nil
}

// UnusedImages lists the imported images no badge shows. Silo shows one
// image per badge value, so a later profile's images replace an earlier
// one's and leave those unused.
func UnusedImages(ctx context.Context, client *SiloClient) ([]string, error) {
	lib, err := ListLibrary(ctx, client)
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, p := range lib.Packs {
		for _, img := range p.Images {
			if len(img.UsedBy) == 0 {
				refs = append(refs, img.Ref)
			}
		}
	}
	return refs, nil
}

// valueTargets maps each image ref to the first badge value that shows it.
func valueTargets(doc map[string]any) map[string]string {
	out := map[string]string{}
	items, _ := doc["items"].(map[string]any)
	badges := make([]string, 0, len(items))
	for b := range items {
		badges = append(badges, b)
	}
	sort.Strings(badges)
	for _, badge := range badges {
		item, _ := items[badge].(map[string]any)
		vi, _ := item["valueImages"].(map[string]any)
		keys := make([]string, 0, len(vi))
		for k := range vi {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if ref, ok := vi[key].(string); ok && out[ref] == "" {
				if _, known := badgekit.FindTarget(badge + "|" + key); known {
					out[ref] = badge + "|" + key
				}
			}
		}
	}
	return out
}

// Current is what Silo shows now (GET /api/current, docs/connect.md).
type Current struct {
	Preset     string             `json:"preset"`
	Level      float64            `json:"level"`
	Size       float64            `json:"size"`
	ImageScale float64            `json:"imageScale"`
	Metrics    map[string]float64 `json:"metrics"`
	// Style is how Silo draws the badges it makes itself (ratings, values
	// without an image).
	Style      badgekit.PosterStyle `json:"style"`
	Badges     []CurrentBadge       `json:"badges"`
	Ratings    []CurrentRating      `json:"ratings"`
	Images     int                  `json:"images"`
	ImageLimit int                  `json:"imageLimit"`
}

// CurrentBadge is one poster badge and the values that have an image.
type CurrentBadge struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Enabled  bool           `json:"enabled"`
	Position string         `json:"position"`
	Values   []CurrentValue `json:"values"`
}

// CurrentValue is one badge value's image.
type CurrentValue struct {
	Key   string `json:"key"`
	Image string `json:"image"` // relative to the page
}

// CurrentRating is one rating badge; Image is "" for Silo's own mark.
type CurrentRating struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Enabled  bool   `json:"enabled"`
	Position string `json:"position"`
	Image    string `json:"image"`
}

// badgeImagePath is where the page loads a library image, relative to it.
func badgeImagePath(ref string) string { return "api/badge-image/" + url.PathEscape(ref) }

// badgeIDs is every badge of internal/badgekit, BadgeOrder first.
func badgeIDs() []string {
	ids := append([]string{}, badgekit.BadgeOrder...)
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	var rest []string
	for id := range badgekit.BadgeLabels {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(ids, rest...)
}

// ReadCurrent reads the Poster badges Silo shows now.
func ReadCurrent(ctx context.Context, client *SiloClient) (*Current, error) {
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return nil, err
	}
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return nil, err
	}
	bs := badgeSettingsOf(doc)
	scale, _ := docImageScale(ctx, client, cfg.Images, doc)
	bs.withScale(scale)
	known := map[string]bool{}
	for _, img := range cfg.Images {
		known[img.Ref] = true
	}
	items := doc["items"].(map[string]any)
	out := &Current{
		Preset: bs.Preset, Level: bs.Level, Size: bs.Size, ImageScale: bs.ImageScale, Metrics: bs.Metrics,
		Style:  posterStyleOf(doc),
		Badges: []CurrentBadge{}, Ratings: []CurrentRating{},
		Images: len(cfg.Images), ImageLimit: maxLibrarySize,
	}
	for _, id := range badgeIDs() {
		b := CurrentBadge{ID: id, Label: badgekit.BadgeLabels[id], Position: badgekit.DefaultPositions[id], Values: []CurrentValue{}}
		if b.Label == "" {
			b.Label = id
		}
		item, _ := items[id].(map[string]any)
		b.Enabled, _ = item["enabled"].(bool)
		if p, ok := item["position"].(string); ok && p != "" {
			b.Position = p
		}
		vi, _ := item["valueImages"].(map[string]any)
		done := map[string]bool{}
		add := func(key string) {
			if ref, ok := vi[key].(string); ok && ref != "" && known[ref] && !done[key] {
				b.Values = append(b.Values, CurrentValue{Key: key, Image: badgeImagePath(ref)})
			}
			done[key] = true
		}
		for _, tg := range badgekit.Targets {
			if tg.Badge == id {
				add(tg.Key)
			}
		}
		var other []string
		for key := range vi {
			if !done[key] {
				other = append(other, key)
			}
		}
		sort.Strings(other)
		for _, key := range other {
			add(key)
		}
		out.Badges = append(out.Badges, b)
	}
	for _, rb := range badgekit.RatingBadges {
		r := CurrentRating{ID: rb.ID, Label: rb.Label, Position: rb.DefaultPosition}
		item, _ := items[rb.ID].(map[string]any)
		r.Enabled, _ = item["enabled"].(bool)
		if p, ok := item["position"].(string); ok && badgekit.RatingPositions[p] {
			r.Position = p
		}
		if ref, ok := item["image"].(string); ok && ref != "" && known[ref] {
			r.Image = badgeImagePath(ref)
		}
		out.Ratings = append(out.Ratings, r)
	}
	return out, nil
}
