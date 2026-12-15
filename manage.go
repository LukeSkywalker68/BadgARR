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
)

// Badge size limits from card-overlays.json (style.size).
const (
	minBadgeSize = 0.75
	maxBadgeSize = 2.0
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
		Size: size, Preset: preset, MinSize: minBadgeSize, MaxSize: maxBadgeSize, ValueImages: count,
		Metrics: map[string]float64{"fontSize": m[0], "paddingBlock": m[1]},
	}
}

// ReadBadgeSettings returns the size and preset of the server-wide default.
func ReadBadgeSettings(ctx context.Context, client *SiloClient) (BadgeSettings, error) {
	stored, _, err := client.StoredCardOverlays(ctx)
	if err != nil {
		return BadgeSettings{}, err
	}
	doc, err := decodeDocument(stored)
	if err != nil {
		return BadgeSettings{}, err
	}
	return badgeSettingsOf(doc), nil
}

// SaveBadgeSize sets style.size on the server-wide default; it scales every
// badge, image badges included.
func SaveBadgeSize(ctx context.Context, client *SiloClient, size float64) (BadgeSettings, error) {
	if math.IsNaN(size) || size < minBadgeSize || size > maxBadgeSize {
		return BadgeSettings{}, fmt.Errorf("badge size must be between %.0f%% and %.0f%%", minBadgeSize*100, maxBadgeSize*100)
	}
	size = math.Round(size*100) / 100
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
	return badgeSettingsOf(doc), nil
}

// LibraryImage is one image of Silo's badge library this plugin imported.
type LibraryImage struct {
	Ref    string   `json:"ref"`
	Name   string   `json:"name"`
	Badge  string   `json:"badge"` // the badge's own name, from the image label
	URL    string   `json:"url"`
	UsedBy []string `json:"usedBy"` // "Resolution: 2160p", …
}

// LibraryPack groups imported images by the pack they came from.
type LibraryPack struct {
	Name   string         `json:"name"`
	Images []LibraryImage `json:"images"`
}

type libraryResponse struct {
	Packs      []LibraryPack `json:"packs"`
	Total      int           `json:"total"`
	LibraryMax int           `json:"libraryMax"`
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
		p.Images = append(p.Images, LibraryImage{Ref: img.Ref, Name: img.Name, Badge: badge, URL: imageURL, UsedBy: usedBy})
	}
	out := &libraryResponse{Packs: []LibraryPack{}, Total: len(cfg.Images), LibraryMax: maxLibrarySize}
	for _, name := range order {
		out.Packs = append(out.Packs, *byPack[name])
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
