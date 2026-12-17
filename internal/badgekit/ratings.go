package badgekit

import "net/url"

// Rating badges, in the style of Kometa's rating overlays
// (https://kometa.wiki/en/latest/defaults/overlays/ratings/). Silo has four
// rating badges; each can show an uploaded image in place of its source
// mark, beside the score (docs/architecture/card-overlays.md). The logos are
// Kometa's (defaults/overlays/images/rating), downloaded from Kometa's
// GitHub when a profile asks for them.

// RatingsPack is the pack name the rating logos are uploaded under.
const RatingsPack = "Kometa ratings"

// KometaRatingDir is where Kometa keeps its rating logos (a var for tests).
var KometaRatingDir = "https://raw.githubusercontent.com/Kometa-Team/Kometa/master/defaults/overlays/images/rating/"

// RatingLogo is one of Kometa's logo files.
type RatingLogo struct {
	Key  string `json:"key"` // file name without .png
	Name string `json:"name"`
	URL  string `json:"url"`
}

func kometaLogo(key, name string) RatingLogo {
	return RatingLogo{Key: key, Name: name, URL: LogoURL(key)}
}

// LogoURL is the download address of a logo, read when it is needed.
func LogoURL(key string) string { return KometaRatingDir + url.PathEscape(key) + ".png" }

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

// KeepLogo leaves a rating badge's current image as it is.
const KeepLogo = "custom"

// Positions are the places Silo draws a badge, and their labels.
var Positions = []struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}{
	{"top-left", "Top left"}, {"bottom-left", "Bottom left"}, {"bottom-right", "Bottom right"},
	{"left-edge", "Left edge"}, {"right-edge", "Right edge"},
}

// CornerLimit and RailLimit are how many badges Silo draws in a corner and
// on an edge rail; the rest are dropped (card-overlays.md, "Positions").
const (
	CornerLimit = 3
	RailLimit   = 4
)

// RatingPositions are the positions a rating badge may take.
var RatingPositions = func() map[string]bool {
	m := map[string]bool{}
	for _, p := range Positions {
		m[p.ID] = true
	}
	return m
}()

// RatingBadgeByID finds a rating badge.
func RatingBadgeByID(id string) (RatingBadge, bool) {
	for _, b := range RatingBadges {
		if b.ID == id {
			return b, true
		}
	}
	return RatingBadge{}, false
}

// HasLogo says whether key is one of b's logos.
func (b RatingBadge) HasLogo(key string) bool {
	for _, l := range b.Logos {
		if l.Key == key {
			return true
		}
	}
	return false
}
