package badgekit

import (
	"fmt"
	"strings"
	"time"
)

// What the website and the plug-in say to each other. The plug-in always
// calls the website, never the other way round, so the website needs no
// access to Silo. docs/connect.md describes the flows.

// Assignment puts one badge image on one Silo badge value (badge|key).
type Assignment struct {
	Target   string `json:"target"`
	Name     string `json:"name"`
	ImageURL string `json:"imageURL"`
	// ImageData is a PNG data: URI the browser rendered from an SVG badge:
	// Silo takes PNG, JPEG and WebP only.
	ImageData string `json:"imageData,omitempty"`
	// Plate is the badge's own plate in its pack, drawn behind a bare logo
	// when the profile's Look asks for the pack's colours.
	Plate *Plate `json:"plate,omitempty"`
}

// ArtKey names the badge image an assignment uploads: the same image with
// another plate is another upload.
func (a Assignment) ArtKey() string {
	if a.Plate == nil {
		return a.ImageURL
	}
	return a.ImageURL + "|" + a.Plate.Fill + "|" + a.Plate.Border + "|" + a.Plate.Style
}

// RatingSetting is one rating badge as a profile wants it.
type RatingSetting struct {
	ID       string `json:"id"` // rating_imdb, rating_tmdb, rating_rt, rating_rt_audience
	Enabled  bool   `json:"enabled"`
	Position string `json:"position,omitempty"` // "" means the badge's default
	// Logo is a Kometa logo key from RatingBadges, "" for Silo's own source
	// mark, or KeepLogo to leave the image Silo has.
	Logo string `json:"logo"`
}

// Apply is what a profile asks Silo to show.
type Apply struct {
	PackName    string       `json:"packName"`
	Source      string       `json:"source,omitempty"`
	Assignments []Assignment `json:"assignments"`
	// ReplaceExisting clears the existing value images of every badge the
	// profile touches, so images from an earlier pack do not linger.
	ReplaceExisting bool `json:"replaceExisting"`
	// EnableBadges turns on badges that receive images.
	EnableBadges bool `json:"enableBadges"`
	// FillCombined gives "DV HDR10", "DV HDR10+" and "DV HLG" the DV image
	// when the pack has no dedicated combined badge.
	FillCombined bool `json:"fillCombined"`
	// BadgeSize is the size level (MinLevel to MaxLevel); 0 leaves Silo's
	// badge size as it is. Older plug-ins ignore it.
	BadgeSize float64 `json:"badgeSize,omitempty"`
	// Ratings sets Silo's rating badges; nil leaves them as they are. Older
	// plug-ins ignore it.
	Ratings []RatingSetting `json:"ratings,omitempty"`
	// Positions places badges (badge id -> one of Positions); badges not
	// named keep their place. Older plug-ins ignore it.
	Positions map[string]string `json:"positions,omitempty"`
	// Look draws every badge image the standard way (RenderBadge); nil
	// uploads images as they are, trimmed. Older plug-ins ignore it.
	Look *Look `json:"look,omitempty"`
	// SiloStyle sets the style of Silo's own text badges; nil leaves it.
	SiloStyle *SiloStyle `json:"siloStyle,omitempty"`
}

// SiloStyle is the look of Silo's own text badges (Admin › Server ›
// Appearance › Poster badges). "" leaves a field as Silo has it, "default"
// clears it so the preset decides.
type SiloStyle struct {
	Preset  string `json:"preset,omitempty"`  // minimal, classic, vibrant, pill, square, plate, band
	Shape   string `json:"shape,omitempty"`   // default, pill, rounded, square
	Weight  string `json:"weight,omitempty"`  // default, regular, semibold, extrabold
	Letters string `json:"letters,omitempty"` // default, capitals, written
	Shadow  string `json:"shadow,omitempty"`  // default, on, off
	Fill    string `json:"fill,omitempty"`    // default or #RRGGBBAA
	Text    string `json:"text,omitempty"`    // default or #RRGGBBAA
	Border  string `json:"border,omitempty"`  // default, none, subtle, strong
}

// SiloStyleChoices are the named values of each SiloStyle field; fill and
// text also take #RRGGBBAA colours.
var SiloStyleChoices = map[string][]string{
	"preset":  {"minimal", "classic", "vibrant", "pill", "square", "plate", "band"},
	"shape":   {"default", "pill", "rounded", "square"},
	"weight":  {"default", "regular", "semibold", "extrabold"},
	"letters": {"default", "capitals", "written"},
	"shadow":  {"default", "on", "off"},
	"fill":    {"default"},
	"text":    {"default"},
	"border":  {"default", "none", "subtle", "strong"},
}

// Check reports a SiloStyle field with an unknown value.
func (s SiloStyle) Check() error {
	for field, v := range map[string]string{"preset": s.Preset, "shape": s.Shape, "weight": s.Weight, "letters": s.Letters,
		"shadow": s.Shadow, "fill": s.Fill, "text": s.Text, "border": s.Border} {
		if v == "" {
			continue
		}
		ok := false
		for _, c := range SiloStyleChoices[field] {
			ok = ok || c == v
		}
		if !ok && (field == "fill" || field == "text") {
			ok = len(v) == 9 && v[0] == '#' && isHex(v[1:])
		}
		if !ok {
			return fmt.Errorf("Silo badge style: unknown %s %q", field, v)
		}
	}
	return nil
}

func isHex(s string) bool {
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// SyncFormat is the version of SyncPayload; new fields keep it.
const SyncFormat = 1

// SyncTokenPrefix starts every sync token.
const SyncTokenPrefix = "bgr_"

// SyncPayload is what GET /sync/{token} answers.
type SyncPayload struct {
	Format       int          `json:"format"`
	Badgarr      string       `json:"badgarr"` // website version
	URL          string       `json:"url"`     // website address
	Server       string       `json:"server"`  // the server's name on the website
	Locked       bool         `json:"locked"`  // remove imported images no badge uses
	CheckSeconds int          `json:"checkSeconds"`
	Profile      *SyncProfile `json:"profile"`
	Apply        *Apply       `json:"apply"` // nil: no profile chosen
	Revision     string       `json:"revision"`
}

// SyncProfile names the profile a server follows.
type SyncProfile struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Updated time.Time `json:"updated"`
}

// SyncReport is what the plug-in posts to /sync/{token}/report.
type SyncReport struct {
	OK       bool      `json:"ok"`
	Message  string    `json:"message"`
	Revision string    `json:"revision"`
	Applied  int       `json:"applied"`
	Plugin   string    `json:"plugin"`
	At       time.Time `json:"at"`
}

// Pairing: the plug-in asks the website for a code, a person approves it on
// the website, and the plug-in collects its sync link. Like Silo's own
// device sign-in, the code is eight digits shown as 1234-5678.

// PairStartRequest is the body of POST /pair/start.
type PairStartRequest struct {
	Name   string `json:"name"`   // suggested server name, such as Silo's own
	Plugin string `json:"plugin"` // plug-in version
	Silo   string `json:"silo,omitempty"`
}

// PairStart answers POST /pair/start.
type PairStart struct {
	DeviceCode string    `json:"deviceCode"` // secret the plug-in polls with
	UserCode   string    `json:"userCode"`   // 1234-5678
	VerifyURL  string    `json:"verifyUrl"`  // website page with the code filled in
	ExpiresAt  time.Time `json:"expiresAt"`
	Interval   int       `json:"interval"` // seconds between polls
}

// PairPollRequest is the body of POST /pair/poll.
type PairPollRequest struct {
	DeviceCode string `json:"deviceCode"`
}

// Pairing states.
const (
	PairPending  = "pending"
	PairApproved = "approved" // the answer carries the link, once
	PairDenied   = "denied"
	PairExpired  = "expired"
	PairConsumed = "consumed" // the link was collected already
)

// PairPoll answers POST /pair/poll.
type PairPoll struct {
	Status  string `json:"status"`
	Link    string `json:"link,omitempty"` // the sync link, when approved
	Server  string `json:"server,omitempty"`
	Profile string `json:"profile,omitempty"`
}
