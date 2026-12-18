package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Rating badges. Silo has four rating badges; each can show an uploaded
// image in place of its source mark, beside the score
// (docs/architecture/card-overlays.md). The logos are Silo Rating Icons' and
// Kometa's (internal/badgekit): PNG logos are downloaded when a profile asks
// for them, and SVG logos arrive as the PNG the website's browser drew.

// validateRatings checks a profile's rating badges: known badges, once
// each, known positions, a logo that is one of the badge's logos, ""
// (Silo's own source mark) or badgekit.KeepLogo, and a drawn logo that is a
// PNG.
func validateRatings(list []badgekit.RatingSetting) error {
	if len(list) > len(badgekit.RatingBadges) {
		return errors.New("too many rating badges")
	}
	seen := map[string]bool{}
	for _, st := range list {
		b, ok := badgekit.RatingBadgeByID(st.ID)
		if !ok || seen[st.ID] {
			return fmt.Errorf("unknown rating badge %q", st.ID)
		}
		seen[st.ID] = true
		if st.Position != "" && !badgekit.RatingPositions[st.Position] {
			return fmt.Errorf("%s: unknown position %q", b.Label, st.Position)
		}
		if st.Logo != "" && st.Logo != badgekit.KeepLogo && !b.HasLogo(st.Logo) {
			return fmt.Errorf("%s: unknown logo %q", b.Label, st.Logo)
		}
		if st.ImageData != "" && !strings.HasPrefix(st.ImageData, "data:image/png;base64,") {
			return fmt.Errorf("%s: the drawn logo is not a PNG", b.Label)
		}
	}
	return nil
}

// SaveRatings uploads the chosen logos and writes the rating badges
// into the server-wide Poster badges. Rating badges the list leaves out
// stay as they are.
func SaveRatings(ctx context.Context, client *SiloClient, want []badgekit.RatingSetting) (string, error) {
	if err := validateRatings(want); err != nil {
		return "", err
	}
	logoRefs := map[string]string{} // logo key -> ref
	for _, st := range want {
		if !st.Enabled || st.Logo == "" || st.Logo == badgekit.KeepLogo || logoRefs[st.Logo] != "" {
			continue
		}
		b, _ := badgekit.RatingBadgeByID(st.ID)
		logo, _ := b.Logo(st.Logo)
		data, err := ratingLogoData(ctx, logo, st.ImageData)
		if err != nil {
			return "", err
		}
		trimmed, err := normalizeBadge(data)
		if err != nil {
			return "", fmt.Errorf("the %s: %w", logoLabel(logo.Name), err)
		}
		ref, err := client.UploadImage(ctx, imageNamePrefix+logo.Pack()+": "+logo.Key, logo.Key+".png", "image/png", trimmed)
		if err != nil {
			return "", fmt.Errorf("uploading the %s: %w", logoLabel(logo.Name), err)
		}
		logoRefs[st.Logo] = ref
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
	for _, st := range want {
		b, _ := badgekit.RatingBadgeByID(st.ID)
		item, _ := items[st.ID].(map[string]any)
		if item == nil {
			item = map[string]any{}
		}
		item["enabled"] = st.Enabled
		pos := st.Position
		if pos == "" {
			pos = b.DefaultPosition
		}
		item["position"] = pos
		if st.Enabled {
			if ref := logoRefs[st.Logo]; ref != "" {
				item["image"] = ref
			} else if st.Logo == "" {
				delete(item, "image") // Silo's own source mark
			} // KeepLogo: the current image stays
		}
		items[st.ID] = item
	}
	encoded, err := encodeDocument(doc)
	if err != nil {
		return "", err
	}
	if err := client.SaveCardOverlays(ctx, encoded, etag); err != nil {
		return "", err
	}
	return ratingsSummary(items), nil
}

// ratingLogoData is a logo's picture: the PNG the website's browser drew of
// an SVG logo (drawn), or the logo downloaded from its source.
func ratingLogoData(ctx context.Context, logo badgekit.RatingLogo, drawn string) ([]byte, error) {
	if logo.SVG {
		if drawn == "" {
			return nil, fmt.Errorf("the %s has not been drawn yet: open the profile on the BadgARR website and save it again", logoLabel(logo.Name))
		}
		data, err := decodeDataURI(drawn)
		if err != nil {
			return nil, fmt.Errorf("the %s: %w", logoLabel(logo.Name), err)
		}
		return data, nil
	}
	data, err := fetchURL(ctx, logo.Source(), maxImageBytes)
	if err != nil {
		return nil, fmt.Errorf("cannot download the %s from %s: %w", logoLabel(logo.Name), logo.From(), err)
	}
	return data, nil
}

// ratingsSummary says which rating badges the saved document shows,
// including those the profile left as they were.
func ratingsSummary(items map[string]any) string {
	var shown []string
	for _, b := range badgekit.RatingBadges {
		if item, _ := items[b.ID].(map[string]any); item != nil && item["enabled"] == true {
			shown = append(shown, b.Label)
		}
	}
	if len(shown) == 0 {
		return "Rating badges: turned off."
	}
	return fmt.Sprintf("Rating badges: showing %s.", joinList(shown))
}

func joinList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	out := ""
	for i, s := range items {
		switch {
		case i == 0:
			out = s
		case i == len(items)-1:
			out += " and " + s
		default:
			out += ", " + s
		}
	}
	return out
}

// logoLabel names a rating logo in messages: "Tomato logo", "Star logo".
// Names that already end in "logo" or "icon" ("IMDb logo", "TMDB icon")
// are kept as they are, so a message never says "logo logo".
func logoLabel(name string) string {
	lower := strings.ToLower(name)
	for _, word := range []string{"logo", "icon"} {
		if lower == word || strings.HasSuffix(lower, " "+word) {
			return name
		}
	}
	return name + " logo"
}
