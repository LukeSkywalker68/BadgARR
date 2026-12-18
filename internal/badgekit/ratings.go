package badgekit

import (
	"net/url"
	"strings"
)

// Rating badges. Silo has four rating badges (IMDb, TMDB, Rotten Tomatoes
// critics and audience); each can show an uploaded image in place of its
// source mark, beside the score (docs/architecture/card-overlays.md). Silo
// has no poster badge for other sources such as Metacritic, Letterboxd or
// Trakt: those show on its title pages only.
//
// The logos are downloaded when a profile asks for them, never bundled:
//   - Silo Rating Icons (github.com/jonatronnn/silo-rating-icons): each
//     site's official logo, and the alternative icons mdblist.com uses. Most
//     are SVG, which Silo does not take, so the browser draws them as PNG
//     and sends the PNG with the profile (RatingSetting.ImageData).
//   - Kometa's rating overlays
//     (https://kometa.wiki/en/latest/defaults/overlays/ratings/), PNG.

// RatingsPack and RatingIconsPack are the pack names rating logos are
// uploaded under: Kometa's, and Silo Rating Icons'.
const (
	RatingsPack     = "Kometa ratings"
	RatingIconsPack = "Silo Rating Icons"
)

// IsRatingsPack says whether an uploaded image's pack holds rating logos,
// which sit beside a score and keep their size.
func IsRatingsPack(pack string) bool { return pack == RatingsPack || pack == RatingIconsPack }

// KometaRatingDir is where Kometa keeps its rating logos (a var for tests).
var KometaRatingDir = "https://raw.githubusercontent.com/Kometa-Team/Kometa/master/defaults/overlays/images/rating/"

// RatingIconsDir is where Silo Rating Icons keeps its logos, at a fixed
// commit so that a later change there cannot swap a logo unseen (a var for
// tests).
var RatingIconsDir = "https://raw.githubusercontent.com/jonatronnn/silo-rating-icons/fc430771274e937af0ffca567f33b6f56b719dc4/icons/"

// The logo sets, as the website labels them.
const (
	SetOfficial    = "Official"
	SetAlternative = "Alternative"
	SetKometa      = "Kometa"
)

// RatingLogo is one logo a rating badge can show.
type RatingLogo struct {
	Key  string `json:"key"` // unique per badge; also names the uploaded image
	Name string `json:"name"`
	URL  string `json:"url"`
	Set  string `json:"set"`
	// SVG logos reach the plug-in as the PNG the browser drew of them
	// (RatingSetting.ImageData): Silo takes PNG, JPEG and WebP only.
	SVG  bool   `json:"svg,omitempty"`
	file string // under RatingIconsDir; "" for Kometa's logos
}

func kometaLogo(key, name string) RatingLogo {
	return RatingLogo{Key: key, Name: name, URL: LogoURL(key), Set: SetKometa}
}

func iconLogo(key, name, set, file string) RatingLogo {
	return RatingLogo{Key: key, Name: name, URL: RatingIconsDir + file, Set: set, SVG: strings.HasSuffix(file, ".svg"), file: file}
}

// LogoURL is the download address of a Kometa logo, read when it is needed.
func LogoURL(key string) string { return KometaRatingDir + url.PathEscape(key) + ".png" }

// Source is the logo's download address, read when it is needed.
func (l RatingLogo) Source() string {
	if l.file != "" {
		return RatingIconsDir + l.file
	}
	return LogoURL(l.Key)
}

// Pack is the pack name the logo is uploaded under.
func (l RatingLogo) Pack() string {
	if l.file != "" {
		return RatingIconsPack
	}
	return RatingsPack
}

// From names the logo's source in messages.
func (l RatingLogo) From() string {
	if l.file != "" {
		return "Silo Rating Icons"
	}
	return "Kometa"
}

// RatingBadge is one of Silo's rating badges and the logos offered for it.
type RatingBadge struct {
	ID              string       `json:"id"`
	Label           string       `json:"label"`
	DefaultPosition string       `json:"defaultPosition"`
	Logos           []RatingLogo `json:"logos"` // the first is the default
}

// RatingBadges are Silo's rating badge ids (card-overlays.json) and their
// logos: the official one first, then the alternative icon, then Kometa's.
var RatingBadges = []RatingBadge{
	{ID: "rating_imdb", Label: "IMDb", DefaultPosition: "left-edge", Logos: []RatingLogo{
		iconLogo("IMDb-Official", "IMDb logo", SetOfficial, "imdb.svg"),
		iconLogo("IMDb-Alt", "IMDb icon", SetAlternative, "mdblist/imdb.svg"),
		kometaLogo("IMDb", "IMDb logo"), kometaLogo("Star", "Star"),
	}},
	{ID: "rating_tmdb", Label: "TMDB", DefaultPosition: "left-edge", Logos: []RatingLogo{
		iconLogo("TMDB-Official", "TMDB logo", SetOfficial, "tmdb.svg"),
		iconLogo("TMDB-Alt", "TMDB icon", SetAlternative, "mdblist/tmdb.svg"),
		kometaLogo("TMDb", "TMDB logo"), kometaLogo("Star", "Star"),
	}},
	{ID: "rating_rt", Label: "Rotten Tomatoes (critics)", DefaultPosition: "left-edge", Logos: []RatingLogo{
		iconLogo("RT-Official", "Fresh tomato", SetOfficial, "rt_fresh.png"),
		iconLogo("RT-Alt", "Tomato icon", SetAlternative, "mdblist/rotten-tomatoes.svg"),
		kometaLogo("RT-Crit-Fresh", "Tomato"), kometaLogo("RT-Crit-Direct", "Tomato with RT"),
		kometaLogo("CriticFresh", "Green clipboard"), kometaLogo("Critic", "Critic speech bubble"),
	}},
	{ID: "rating_rt_audience", Label: "Rotten Tomatoes (audience)", DefaultPosition: "left-edge", Logos: []RatingLogo{
		iconLogo("Popcorn-Official", "Popcorn bucket", SetOfficial, "rt_audience_fresh.svg"),
		iconLogo("Popcorn-Alt", "Popcorn icon", SetAlternative, "mdblist/popcorn.svg"),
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

// Logo finds one of b's logos by its key.
func (b RatingBadge) Logo(key string) (RatingLogo, bool) {
	for _, l := range b.Logos {
		if l.Key == key {
			return l, true
		}
	}
	return RatingLogo{}, false
}

// HasLogo says whether key is one of b's logos.
func (b RatingBadge) HasLogo(key string) bool {
	_, ok := b.Logo(key)
	return ok
}
