package badgekit

import "regexp"

// PosterStyle is how Silo draws the poster badges it makes itself: the
// ratings with their scores, and a value without an image. An admin picks
// it in Silo (preset and style of the poster badge settings); BadgARR only
// reads it, so its previews show those badges as Silo's posters do. An
// empty field keeps the preset's own value.
type PosterStyle struct {
	Preset      string `json:"preset"`
	Shape       string `json:"shape,omitempty"`       // pill, rounded or square
	Background  string `json:"background,omitempty"`  // #RRGGBBAA
	TextColor   string `json:"textColor,omitempty"`   // #RRGGBB
	BorderColor string `json:"borderColor,omitempty"` // #RRGGBBAA
	BorderWidth *int   `json:"borderWidth,omitempty"` // 0 to 3
	FontWeight  string `json:"fontWeight,omitempty"`  // regular, semibold or extrabold
	Uppercase   *bool  `json:"uppercase,omitempty"`
	Shadow      *bool  `json:"shadow,omitempty"`
	// Accents are the colours an admin gave badges, by badge id.
	Accents map[string]string `json:"accents,omitempty"`
}

var (
	rgbColor  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	rgbaColor = regexp.MustCompile(`^#[0-9a-fA-F]{8}$`)
)

// Clean keeps what a preview can draw: known names, colours that are
// colours, badges that exist. Without a known preset it is Silo's own
// default, classic.
func (p PosterStyle) Clean() PosterStyle {
	if _, ok := PresetMetrics[p.Preset]; !ok {
		p.Preset = "classic"
	}
	switch p.Shape {
	case "pill", "rounded", "square":
	default:
		p.Shape = ""
	}
	switch p.FontWeight {
	case "regular", "semibold", "extrabold":
	default:
		p.FontWeight = ""
	}
	for _, c := range []struct {
		value *string
		ok    *regexp.Regexp
	}{{&p.Background, rgbaColor}, {&p.TextColor, rgbColor}, {&p.BorderColor, rgbaColor}} {
		if !c.ok.MatchString(*c.value) {
			*c.value = ""
		}
	}
	if p.BorderWidth != nil && (*p.BorderWidth < 0 || *p.BorderWidth > 3) {
		p.BorderWidth = nil
	}
	var accents map[string]string
	for id, c := range p.Accents {
		if OrderID(id) && rgbColor.MatchString(c) {
			if accents == nil {
				accents = map[string]string{}
			}
			accents[id] = c
		}
	}
	p.Accents = accents
	return p
}
