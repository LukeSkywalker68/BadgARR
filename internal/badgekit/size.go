package badgekit

import "math"

// Badge size. A profile picks a size level from 45% to 200%. From 75% up the
// level is Silo's own style.size (card-overlays.json allows 0.75 to 2);
// below that Silo stays at 75% and the imported badge images are redrawn
// with their artwork smaller (Silo's own text badges stay at 75%).
const (
	MinLevel      = 0.45
	MaxLevel      = 2.0
	MinStyleSize  = 0.75
	MinImageScale = 0.4
	MaxImageScale = 1.0
)

// SizeSteps are the named sizes the pages offer.
var SizeSteps = []struct {
	Level float64 `json:"level"`
	Label string  `json:"label"`
}{
	{0.45, "XX small"}, {0.6, "Extra small"}, {0.75, "Small"}, {1, "Default"},
	{1.25, "Large"}, {1.5, "Extra large"}, {2, "XX large"},
}

// SizeFor splits a size level into Silo's style.size and the artwork scale
// of the imported badge images.
func SizeFor(level float64) (styleSize, imageScale float64) {
	styleSize = math.Max(MinStyleSize, level)
	imageScale = math.Min(MaxImageScale, level/MinStyleSize)
	return math.Round(styleSize*100) / 100, math.Round(imageScale*100) / 100
}

// ValidLevel reports whether level is a size a profile may ask for.
func ValidLevel(level float64) bool {
	return !math.IsNaN(level) && level >= MinLevel && level <= MaxLevel
}

// PresetMetrics mirror Silo's web/src/lib/overlays/presets.ts: font size and
// vertical padding at the 185-unit reference card width. An image badge is
// drawn (fontSize + 2*paddingBlock) * 1.6 * size tall.
var PresetMetrics = map[string][2]float64{
	"minimal": {9, 0},
	"classic": {10, 2},
	"vibrant": {10, 2},
	"pill":    {10, 4},
	"square":  {9, 2},
	"plate":   {12, 4},
	"band":    {12.5, 1},
}
