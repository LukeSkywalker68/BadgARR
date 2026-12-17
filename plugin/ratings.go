package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// Rating badges, in the style of Kometa's rating overlays. Silo has four
// rating badges; each can show an uploaded image in place of its source
// mark, beside the score (docs/architecture/card-overlays.md). The logos are
// Kometa's, downloaded when a profile asks for them (internal/badgekit).

// validateRatings checks a profile's rating badges: known badges, once
// each, known positions, and a logo that is one of the badge's Kometa
// logos, "" (Silo's own source mark) or badgekit.KeepLogo.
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
	}
	return nil
}

// SaveRatings uploads the chosen Kometa logos and writes the rating badges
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
		var logo badgekit.RatingLogo
		for _, l := range b.Logos {
			if l.Key == st.Logo {
				logo = l
			}
		}
		data, err := fetchURL(ctx, badgekit.LogoURL(logo.Key), maxImageBytes)
		if err != nil {
			return "", fmt.Errorf("cannot download the %s from Kometa: %w", logoLabel(logo.Name), err)
		}
		trimmed, err := normalizeBadge(data)
		if err != nil {
			return "", fmt.Errorf("the %s: %w", logoLabel(logo.Name), err)
		}
		ref, err := client.UploadImage(ctx, imageNamePrefix+badgekit.RatingsPack+": "+logo.Key, logo.Key+".png", "image/png", trimmed)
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
// Some names already end in "logo" ("IMDb logo"); those are kept as they
// are, so a message never says "logo logo".
func logoLabel(name string) string {
	if strings.EqualFold(name, "logo") || strings.HasSuffix(strings.ToLower(name), " logo") {
		return name
	}
	return name + " logo"
}
