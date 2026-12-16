package main

import (
	"context"
	"fmt"
	"net/url"
	"sort"
)

// Rating badges, in the style of Kometa's rating overlays
// (https://kometa.wiki/en/latest/defaults/overlays/ratings/). Silo has four
// rating badges; each can show an uploaded image in place of its source
// mark, beside the score (docs/architecture/card-overlays.md). The logos are
// Kometa's (defaults/overlays/images/rating), downloaded from Kometa's
// GitHub when an administrator applies them.
const ratingsPack = "Kometa ratings"

// kometaRatingDir is where Kometa keeps its rating logos (a var for tests).
var kometaRatingDir = "https://raw.githubusercontent.com/Kometa-Team/Kometa/master/defaults/overlays/images/rating/"

// RatingLogo is one of Kometa's logo files.
type RatingLogo struct {
	Key  string `json:"key"` // file name without .png
	Name string `json:"name"`
	URL  string `json:"url"`
}

func kometaLogo(key, name string) RatingLogo {
	return RatingLogo{Key: key, Name: name, URL: kometaRatingDir + url.PathEscape(key) + ".png"}
}

// logoURL is the download address of a logo, read when it is needed.
func logoURL(key string) string { return kometaRatingDir + url.PathEscape(key) + ".png" }

// RatingBadge is one of Silo's rating badges and the logos offered for it.
type RatingBadge struct {
	ID              string       `json:"id"`
	Label           string       `json:"label"`
	DefaultPosition string       `json:"defaultPosition"`
	Logos           []RatingLogo `json:"logos"` // the first is the default
}

// RatingBadges are Silo's rating badge ids (card-overlays.json) and
// matching Kometa logos.
var RatingBadges = []RatingBadge{
	{ID: "rating_imdb", Label: "IMDb", DefaultPosition: "left-edge", Logos: []RatingLogo{
		kometaLogo("IMDb", "IMDb logo"), kometaLogo("Star", "Star"),
	}},
	{ID: "rating_tmdb", Label: "TMDB", DefaultPosition: "left-edge", Logos: []RatingLogo{
		kometaLogo("TMDb", "TMDB logo"), kometaLogo("Star", "Star"),
	}},
	{ID: "rating_rt", Label: "Rotten Tomatoes (critics)", DefaultPosition: "left-edge", Logos: []RatingLogo{
		kometaLogo("RT-Crit-Fresh", "Tomato"), kometaLogo("RT-Crit-Direct", "Tomato with RT"),
		kometaLogo("CriticFresh", "Green clipboard"), kometaLogo("Critic", "Critic speech bubble"),
	}},
	{ID: "rating_rt_audience", Label: "Rotten Tomatoes (audience)", DefaultPosition: "left-edge", Logos: []RatingLogo{
		kometaLogo("RT-Aud-Fresh", "Popcorn"), kometaLogo("RT-Aud-Direct", "Popcorn with RT"),
		kometaLogo("AudienceFresh", "Green audience"), kometaLogo("Audience", "Audience"),
	}},
}

// keepLogo leaves a rating badge's current image as it is.
const keepLogo = "custom"

// ratingPositions are the places Silo draws a badge.
var ratingPositions = map[string]bool{"top-left": true, "bottom-left": true, "bottom-right": true, "left-edge": true, "right-edge": true}

// RatingState is a rating badge as the page shows and edits it.
type RatingState struct {
	ID       string `json:"id"`
	Enabled  bool   `json:"enabled"`
	Position string `json:"position"`
	// Logo is a Kometa logo key, "" for Silo's own source mark, or
	// keepLogo for an image the administrator set some other way.
	Logo     string `json:"logo"`
	ImageURL string `json:"imageURL,omitempty"` // current image in Silo's library
}

type ratingsResponse struct {
	Badges []RatingBadge `json:"badges"`
	State  []RatingState `json:"state"`
}

func ratingBadge(id string) (RatingBadge, bool) {
	for _, b := range RatingBadges {
		if b.ID == id {
			return b, true
		}
	}
	return RatingBadge{}, false
}

// ReadRatings returns the rating badges' current settings.
func ReadRatings(ctx context.Context, client *SiloClient) (*ratingsResponse, error) {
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
	names := map[string]OverlayImage{}
	for _, img := range cfg.Images {
		names[img.Ref] = img
	}
	items, _ := doc["items"].(map[string]any)
	out := &ratingsResponse{Badges: RatingBadges}
	for _, b := range RatingBadges {
		st := RatingState{ID: b.ID, Position: b.DefaultPosition}
		if item, ok := items[b.ID].(map[string]any); ok {
			st.Enabled, _ = item["enabled"].(bool)
			if p, ok := item["position"].(string); ok && ratingPositions[p] {
				st.Position = p
			}
			if ref, ok := item["image"].(string); ok {
				if img, ok := names[ref]; ok {
					st.ImageURL = img.URL
					if st.ImageURL == "" {
						st.ImageURL = "/api/v2/overlay-images/" + url.PathEscape(ref)
					}
					// The upload is named "Nuvio Kometa ratings: <logo key>".
					if pack, key, ok := splitImageName(img.Name); ok && pack == ratingsPack {
						st.Logo = key
					} else {
						st.Logo = keepLogo
					}
				}
			}
		}
		out.State = append(out.State, st)
	}
	return out, nil
}

// SaveRatings uploads the chosen Kometa logos and writes the rating badges
// into the server-wide Poster badges.
func SaveRatings(ctx context.Context, client *SiloClient, want []RatingState) (string, error) {
	logoRefs := map[string]string{} // logo key -> ref
	for _, st := range want {
		b, ok := ratingBadge(st.ID)
		if !ok {
			return "", fmt.Errorf("unknown rating badge %q", st.ID)
		}
		if st.Position != "" && !ratingPositions[st.Position] {
			return "", fmt.Errorf("unknown position %q", st.Position)
		}
		if st.Logo == "" || st.Logo == keepLogo || logoRefs[st.Logo] != "" {
			continue
		}
		var logo *RatingLogo
		for i := range b.Logos {
			if b.Logos[i].Key == st.Logo {
				logo = &b.Logos[i]
			}
		}
		if logo == nil {
			return "", fmt.Errorf("unknown logo %q for %s", st.Logo, b.Label)
		}
		if !st.Enabled {
			continue
		}
		data, err := fetchURL(ctx, logoURL(logo.Key), maxImageBytes)
		if err != nil {
			return "", fmt.Errorf("cannot download the %s logo from Kometa: %w", logo.Name, err)
		}
		trimmed, err := normalizeBadge(data)
		if err != nil {
			return "", fmt.Errorf("the %s logo: %w", logo.Name, err)
		}
		ref, err := client.UploadImage(ctx, imageNamePrefix+ratingsPack+": "+logo.Key, logo.Key+".png", "image/png", trimmed)
		if err != nil {
			return "", fmt.Errorf("uploading the %s logo: %w", logo.Name, err)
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
	var shown []string
	for _, st := range want {
		b, _ := ratingBadge(st.ID)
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
			} // keepLogo: the current image stays
			shown = append(shown, b.Label)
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
	sort.Strings(shown)
	if len(shown) == 0 {
		return "Saved. Rating badges are turned off.", nil
	}
	return fmt.Sprintf("Saved. Showing %s ratings on posters.", joinList(shown)), nil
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
