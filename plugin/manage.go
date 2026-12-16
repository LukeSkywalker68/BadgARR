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
	"time"
)

// Badge size limits from card-overlays.json (style.size). Sizes below
// minBadgeSize (down to minLevel) shrink the artwork inside the images.
const (
	minBadgeSize = 0.75
	maxBadgeSize = 2.0
	minLevel     = 0.45 // XX small: 75% with the artwork at 60%
)

// presetMetrics mirror web/src/lib/overlays/presets.ts: font size and
// vertical padding at the 185-unit reference card width. An image badge is
// drawn (fontSize + 2*paddingBlock) * 1.6 * size tall.
var presetMetrics = map[string][2]float64{
	"minimal": {9, 0},
	"classic": {10, 2},
	"vibrant": {10, 2},
	"pill":    {10, 4},
	"square":  {9, 2},
	"plate":   {12, 4},
	"band":    {12.5, 1},
}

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

// BadgeSettings is what the size control reads and writes.
type BadgeSettings struct {
	// Level is the size the page shows (0.45 to 2): Silo's own style.size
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

func badgeSettingsOf(doc map[string]any) BadgeSettings {
	size := 1.0
	if style, ok := doc["style"].(map[string]any); ok {
		if v, ok := style["size"].(float64); ok && v > 0 {
			size = v
		}
	}
	preset, _ := doc["preset"].(string)
	m, ok := presetMetrics[preset]
	if !ok {
		m = presetMetrics["classic"]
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
		Level: size, ImageScale: 1, MinSize: minLevel, MaxSize: maxBadgeSize,
		Size: size, Preset: preset, ValueImages: count,
		Metrics: map[string]float64{"fontSize": m[0], "paddingBlock": m[1]},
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
		out.ImageScale = scale
		if scale < maxImageScale {
			out.Level = math.Round(minBadgeSize*scale*100) / 100
		}
	}
	return out, nil
}

// rescalable lists the imported badge images whose artwork the size setting
// shrinks: every pack except the rating logos, which sit beside a score.
func rescalable(images []OverlayImage) []OverlayImage {
	var out []OverlayImage
	for _, img := range images {
		if pack, _, ok := splitImageName(img.Name); ok && pack != ratingsPack {
			out = append(out, img)
		}
	}
	return out
}

// currentImageScale measures a few imported images and returns the most
// common scale (a very wide badge alone can read low).
func currentImageScale(ctx context.Context, client *SiloClient) (float64, error) {
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return 0, err
	}
	imgs := rescalable(cfg.Images)
	if len(imgs) == 0 {
		return maxImageScale, nil
	}
	if len(imgs) > 6 {
		imgs = imgs[:6]
	}
	votes := map[float64]int{}
	best, bestVotes := maxImageScale, 0
	for _, img := range imgs {
		data, err := client.DownloadImage(ctx, img.Ref)
		if err != nil {
			continue
		}
		scale, err := measureImageScale(data)
		if err != nil {
			continue
		}
		votes[scale]++
		if votes[scale] > bestVotes || (votes[scale] == bestVotes && scale < best) {
			best, bestVotes = scale, votes[scale]
		}
	}
	return best, nil
}

// SizeResult is the answer to a size change: the new settings, and the job
// that redraws the badge images when the artwork scale changed.
type SizeResult struct {
	BadgeSettings
	Job string `json:"job,omitempty"`
}

// sizeFor splits a size level into Silo's style.size and the artwork scale.
func sizeFor(level float64) (styleSize, imageScale float64) {
	styleSize = math.Max(minBadgeSize, level)
	imageScale = math.Min(maxImageScale, level/minBadgeSize)
	return math.Round(styleSize*100) / 100, math.Round(imageScale*100) / 100
}

// SaveBadgeSize sets style.size on the server-wide default; it scales every
// badge, image badges included.
func SaveBadgeSize(ctx context.Context, client *SiloClient, level float64) (BadgeSettings, error) {
	if math.IsNaN(level) || level < minLevel || level > maxBadgeSize {
		return BadgeSettings{}, fmt.Errorf("badge size must be between %.0f%% and %.0f%%", minLevel*100, maxBadgeSize*100)
	}
	size, scale := sizeFor(level)
	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return BadgeSettings{}, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return BadgeSettings{}, err
	}
	style, _ := doc["style"].(map[string]any)
	if style == nil {
		style = map[string]any{}
	}
	if size == 1 {
		delete(style, "size") // absent means the preset's own size
	} else {
		style["size"] = size
	}
	if len(style) == 0 {
		delete(doc, "style")
	} else {
		doc["style"] = style
	}
	encoded, err := encodeDocument(doc)
	if err != nil {
		return BadgeSettings{}, err
	}
	if err := client.SaveCardOverlays(ctx, encoded, etag); err != nil {
		return BadgeSettings{}, err
	}
	out := badgeSettingsOf(doc)
	out.ImageScale = scale
	out.Level = math.Round(level*100) / 100
	return out, nil
}

// LibraryImage is one image of Silo's badge library this plugin imported.
type LibraryImage struct {
	Ref    string   `json:"ref"`
	Name   string   `json:"name"`
	Badge  string   `json:"badge"` // the badge's own name, from the image label
	URL    string   `json:"url"`
	UsedBy []string `json:"usedBy"` // "Resolution: 2160p", …
	// Target is the Silo badge value (badge|key) the image belongs to: where
	// it is shown now, else its saved pack's mapping, else a guess from its
	// name. Empty when unknown.
	Target string `json:"target"`
}

// LibraryPack groups imported images by the pack they came from.
type LibraryPack struct {
	Name   string         `json:"name"`
	Images []LibraryImage `json:"images"`
	Used   int            `json:"used"`  // images shown by at least one badge
	Saved  bool           `json:"saved"` // kept under Saved packs
	ID     string         `json:"id"`    // saved pack id, when Saved
}

type libraryResponse struct {
	Packs      []LibraryPack `json:"packs"`
	Total      int           `json:"total"`
	LibraryMax int           `json:"libraryMax"`
	Unused     int           `json:"unused"` // imported images no badge shows
}

// splitImageName reads "Nuvio <pack>: <badge>" or "Nuvio <badge>". Imports
// before pack names existed have no pack.
func splitImageName(name string) (pack, badge string, ok bool) {
	rest, found := strings.CutPrefix(name, imageNamePrefix)
	if !found {
		return "", "", false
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
		label := BadgeLabels[badge]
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

// ListLibrary returns the images this plugin imported, grouped by pack.
func ListLibrary(ctx context.Context, client *SiloClient, shelf *Shelf) (*libraryResponse, error) {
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
	recipes := map[string]map[string]string{} // pack id -> badge name -> target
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
		target := shownAt[img.Ref]
		if target == "" && shelf != nil {
			id := packID(pack)
			names, ok := recipes[id]
			if !ok {
				names = map[string]string{}
				if r, err := shelf.Get(ctx, id); err == nil {
					for _, a := range r.Assignments {
						names[strings.TrimSpace(a.Name)] = a.Target
					}
				}
				recipes[id] = names
			}
			target = names[strings.TrimSpace(badge)]
		}
		if target == "" && pack != ratingsPack {
			target = guessTarget(badge)
		}
		p.Images = append(p.Images, LibraryImage{Ref: img.Ref, Name: img.Name, Badge: badge, URL: imageURL, UsedBy: usedBy, Target: target})
		if len(usedBy) > 0 {
			p.Used++
		}
	}
	saved := map[string]bool{}
	if shelf != nil {
		if entries, err := shelf.List(ctx); err == nil {
			for _, e := range entries {
				saved[e.ID] = true
			}
		}
	}
	out := &libraryResponse{Packs: []LibraryPack{}, Total: len(cfg.Images), LibraryMax: maxLibrarySize}
	for _, name := range order {
		p := byPack[name]
		if id := packID(p.Name); saved[id] {
			p.Saved, p.ID = true, id
		}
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
	// Only images this plugin imported may be deleted from here.
	known := map[string]bool{}
	for _, img := range cfg.Images {
		if _, _, ok := splitImageName(img.Name); ok {
			known[img.Ref] = true
		}
	}
	for r := range set {
		if !known[r] {
			return "", fmt.Errorf("image %s is not one this plugin imported", r)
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
	msg := fmt.Sprintf("Deleted %s and removed %s from the Poster badges.", plural(deleted, "image"), plural(cleared, "badge value"))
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

// replaceRefs points every use of an old ref at its replacement.
func replaceRefs(doc map[string]any, swap map[string]string) int {
	changed := 0
	items, _ := doc["items"].(map[string]any)
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if ref, ok := item["image"].(string); ok && swap[ref] != "" {
			item["image"] = swap[ref]
			changed++
		}
		if vi, ok := item["valueImages"].(map[string]any); ok {
			for key, r := range vi {
				if ref, ok := r.(string); ok && swap[ref] != "" {
					vi[key] = swap[ref]
					changed++
				}
			}
		}
	}
	return changed
}

// runRescale redraws every image this plugin imported (rating logos aside)
// trimmed and at scale, swaps the new images into the Poster badges, and
// deletes the old ones.
func runRescale(ctx context.Context, client *SiloClient, job *Job, scale float64) {
	finish := func(state, summary string, err error) {
		job.mu.Lock()
		job.State = state
		job.Summary = summary
		if err != nil {
			job.Error = err.Error()
		}
		job.Finished = time.Now()
		job.mu.Unlock()
	}
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		finish("failed", "", err)
		return
	}
	mine := rescalable(cfg.Images)
	job.mu.Lock()
	job.Total = len(mine)
	job.mu.Unlock()
	if len(mine) == 0 {
		finish("done", "Saved. There are no imported badge images to resize.", nil)
		return
	}

	swap := map[string]string{}
	for _, img := range mine {
		if ctx.Err() != nil {
			break
		}
		newRef, err := func() (string, error) {
			data, err := client.DownloadImage(ctx, img.Ref)
			if err != nil {
				return "", err
			}
			out, err := normalizeBadgeScaled(data, scale)
			if err != nil {
				return "", err
			}
			return client.UploadImage(ctx, img.Name, "badge.png", "image/png", out)
		}()
		job.mu.Lock()
		job.Uploaded++
		job.mu.Unlock()
		if err != nil {
			_, badge, _ := splitImageName(img.Name)
			job.logf("Skipped %s: %v", badge, err)
			var apiErr *apiError
			if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
				job.logf("Silo's image library is full; save the size again after deleting a pack to do the rest.")
				break
			}
			continue
		}
		if newRef != img.Ref {
			swap[img.Ref] = newRef
		}
	}
	if len(swap) == 0 {
		finish("done", "Saved. The badge images were already this size.", nil)
		return
	}

	stored, etag, err := client.StoredCardOverlays(ctx)
	if err != nil {
		finish("failed", "", err)
		return
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		finish("failed", "", err)
		return
	}
	changed := replaceRefs(doc, swap)
	if changed > 0 {
		encoded, err := encodeDocument(doc)
		if err == nil {
			err = client.SaveCardOverlays(ctx, encoded, etag)
		}
		if err != nil {
			finish("failed", "", err)
			return
		}
	}
	for old := range swap {
		if err := client.DeleteImage(ctx, old); err != nil {
			job.logf("Could not delete the old copy %s: %v", old, err)
		}
	}
	finish("done", fmt.Sprintf("Saved. Redrew %s; %s in the Poster badges now use them.", plural(len(swap), "badge image"), plural(changed, "badge value")), nil)
}

// UnusedImages lists the imported images no badge shows. Silo shows one
// image per badge value, so a later pack's images replace an earlier one's
// and leave those unused.
func UnusedImages(ctx context.Context, client *SiloClient) ([]string, error) {
	lib, err := ListLibrary(ctx, client, nil)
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
				if _, known := targetByID[badge+"|"+key]; known {
					out[ref] = badge + "|" + key
				}
			}
		}
	}
	return out
}

// guessTarget finds the Silo value a badge name means, such as "4K UHD" for
// resolution 2160p, from the same aliases the import uses.
func guessTarget(name string) string {
	n := normalizeName(name)
	if n == "" {
		return ""
	}
	for _, tg := range Targets {
		if len(tg.Parts) > 0 {
			continue
		}
		for _, a := range tg.Aliases {
			if n == a {
				return tg.ID()
			}
		}
	}
	return ""
}

// Use puts one library image on one Silo badge value.
type Use struct {
	Ref    string `json:"ref"`
	Target string `json:"target"`
}

// ApplyImages puts imported images on badge values in the server-wide
// Poster badges, replacing the image each value showed before. Nothing is
// uploaded: the images are already in Silo's library.
func ApplyImages(ctx context.Context, client *SiloClient, uses []Use, fillCombined bool) (string, error) {
	if len(uses) == 0 {
		return "", errors.New("select at least one badge and give it a Silo badge value")
	}
	cfg, err := client.OverlayConfig(ctx)
	if err != nil {
		return "", err
	}
	mine := map[string]bool{}
	for _, img := range cfg.Images {
		if _, _, ok := splitImageName(img.Name); ok {
			mine[img.Ref] = true
		}
	}
	assigned := map[string]string{} // target -> ref
	for _, u := range uses {
		if _, ok := targetByID[u.Target]; !ok {
			return "", fmt.Errorf("unknown Silo badge value %q", u.Target)
		}
		if !mine[u.Ref] {
			return "", fmt.Errorf("image %s is not one this plugin imported", u.Ref)
		}
		assigned[u.Target] = u.Ref
	}
	if fillCombined {
		for _, tg := range Targets {
			if len(tg.Parts) == 0 {
				continue
			}
			if ref, ok := assigned[tg.Badge+"|"+tg.Parts[0]]; ok && assigned[tg.ID()] == "" {
				assigned[tg.ID()] = ref
			}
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
	items := doc["items"].(map[string]any)
	for id, ref := range assigned {
		tg := targetByID[id]
		item, _ := items[tg.Badge].(map[string]any)
		if item == nil {
			pos := DefaultPositions[tg.Badge]
			if pos == "" {
				pos = "top-left"
			}
			item = map[string]any{"position": pos}
		}
		item["enabled"] = true
		vi, _ := item["valueImages"].(map[string]any)
		if vi == nil {
			vi = map[string]any{}
		}
		vi[tg.Key] = ref
		if len(vi) > maxValueImages {
			return "", fmt.Errorf("%s would have %d value images; Silo allows %d", tg.Badge, len(vi), maxValueImages)
		}
		item["valueImages"] = vi
		items[tg.Badge] = item
	}
	encoded, err := encodeDocument(doc)
	if err != nil {
		return "", err
	}
	if err := client.SaveCardOverlays(ctx, encoded, etag); err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved. %s now on posters.", plural(len(assigned), "badge value")), nil
}
