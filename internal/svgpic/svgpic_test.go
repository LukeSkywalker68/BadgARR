package svgpic

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const head = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 40 40">`

func drawn(t *testing.T, body string) *image.RGBA {
	t.Helper()
	c, err := Draw([]byte(head+body+`</svg>`), 40, 40, 1)
	if err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return c.Image()
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return math.Abs(float64(x)-float64(y)) <= 3 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

var (
	none  = color.RGBA{}
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 128, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
	black = color.RGBA{0, 0, 0, 255}
	white = color.RGBA{255, 255, 255, 255}
)

func TestDraw(t *testing.T) {
	var pic bytes.Buffer
	one := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		one.Set(i%2, i/2, blue)
	}
	if err := png.Encode(&pic, one); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(pic.Bytes())
	type at struct {
		x, y int
		want color.RGBA
	}
	for _, c := range []struct {
		name, body string
		at         []at
	}{
		{"rect", `<rect x="10" y="10" width="20" height="20" fill="red"/>`, []at{{20, 20, red}, {5, 20, none}, {10, 10, red}, {30, 20, none}}},
		{"round corners", `<rect width="40" height="40" rx="20" fill="#f00"/>`, []at{{20, 20, red}, {1, 1, none}, {39, 39, none}}},
		{"one radius for both", `<rect width="40" height="40" ry="20" fill="#f00"/>`, []at{{20, 1, red}, {1, 1, none}}},
		{"circle", `<circle cx="20" cy="20" r="10" fill="rgb(255,0,0)"/>`, []at{{20, 20, red}, {20, 11, red}, {12, 12, none}}},
		{"ellipse in percent", `<ellipse cx="50%" cy="50%" rx="25%" ry="10%" fill="rgb(100%,0%,0%)"/>`, []at{{20, 20, red}, {12, 20, red}, {20, 14, none}}},
		{"polygon", `<polygon points="0,0 40,0 0,40" fill="red"/>`, []at{{5, 5, red}, {35, 35, none}}},
		{"a line has no inside", `<line x1="0" y1="20" x2="40" y2="20" stroke="red" stroke-width="4"/>`, []at{{20, 19, red}, {20, 21, red}, {20, 25, none}}},
		{"black without a fill", `<path d="M0 0H40V40H0z"/>`, []at{{20, 20, black}}},
		{"no fill", `<path d="M0 0H40V40H0z" fill="none"/>`, []at{{20, 20, none}}},
		{"nonzero", `<path fill="red" d="M0 0h40v40h-40zM10 10h20v20h-20z"/>`, []at{{20, 20, red}}},
		{"evenodd", `<path fill="red" fill-rule="evenodd" d="M0 0h40v40h-40zM10 10h20v20h-20z"/>`, []at{{20, 20, none}, {5, 5, red}}},
		{"numbers run together", `<path fill="red" d="M10-0l.5.5L30 0 30 40-0 40z"/>`, []at{{20, 20, red}}},
		{"arcs, their flags run together", `<path fill="red" d="M10 20a10 10 0 0110-10 10 10 0 11-10 10z"/>`, []at{{20, 20, red}, {28, 20, red}, {3, 20, none}}},
		{"an arc too small to reach is enlarged", `<path fill="red" d="M10 20A1 1 0 0 1 30 20z"/>`, []at{{20, 12, red}, {20, 25, none}}},
		{"curves", `<path fill="red" d="M0 40C0 0 40 0 40 40z"/><path fill="blue" d="M0 0Q20 20 40 0z"/>`, []at{{20, 30, red}, {20, 5, blue}, {2, 15, none}}},
		{"smooth curves", `<path fill="red" d="M0 20C0 10 20 10 20 20S40 30 40 20V40H0z"/><path fill="blue" d="M0 5Q10 15 20 5T40 5V0H0z"/>`, []at{{10, 15, red}, {30, 22, none}, {10, 8, blue}, {30, 3, none}}},
		{"square ends", `<path stroke="red" stroke-width="10" stroke-linecap="square" d="M10 20h20"/>`, []at{{6, 20, red}, {6, 16, red}, {33, 23, red}}},
		{"round ends", `<path stroke="red" stroke-width="10" stroke-linecap="round" d="M10 20h20"/>`, []at{{6, 20, red}, {5, 15, none}}},
		{"flat ends", `<path stroke="red" stroke-width="10" d="M10 20h20"/>`, []at{{6, 20, none}, {11, 20, red}}},
		{"a dot", `<path stroke="red" stroke-width="10" stroke-linecap="round" d="M20 20h0"/><path stroke="blue" stroke-width="6" stroke-linecap="square" d="M5 5h0"/><path stroke="blue" stroke-width="6" d="M35 5h0"/>`, []at{{20, 20, red}, {5, 5, blue}, {35, 5, none}}},
		{"sharp corner", `<path stroke="red" stroke-width="10" fill="none" d="M10 35V10H35"/>`, []at{{6, 6, red}, {20, 20, none}}},
		{"cut corner", `<path stroke="red" stroke-width="10" stroke-linejoin="bevel" fill="none" d="M10 35V10H35"/>`, []at{{5, 5, none}, {9, 9, red}}},
		{"round corner", `<path stroke="red" stroke-width="10" stroke-linejoin="round" fill="none" d="M10 35V10H35"/>`, []at{{5, 5, none}, {7, 7, red}}},
		{"a corner over the limit is cut", `<path stroke="red" stroke-width="10" stroke-miterlimit="1" fill="none" d="M10 35V10H35"/>`, []at{{5, 5, none}}},
		{"no stroke width", `<path stroke="red" stroke-width="0" fill="none" d="M0 20h40"/>`, []at{{20, 20, none}}},
		{"a line as wide at every size", `<g transform="scale(10)"><path stroke="red" stroke-width="4" vector-effect="non-scaling-stroke" d="M0 2h4"/></g>`, []at{{20, 19, red}, {20, 25, none}}},
		{"transforms", `<g transform="translate(20 20) rotate(90) scale(2,1)"><rect width="5" height="5" fill="red"/></g>`, []at{{17, 25, red}, {17, 32, none}, {23, 23, none}}},
		{"matrix, skews and turning around a point", `<rect transform="matrix(1 0 0 1 10 0)" width="5" height="5" fill="red"/><rect transform="rotate(180 20 20)" width="5" height="5" fill="blue"/><rect transform="skewX(45)" y="10" width="5" height="5" fill="green"/><rect transform="skewY(45)" x="20" width="5" height="5" fill="green"/>`, []at{{12, 2, red}, {2, 2, none}, {38, 38, blue}, {14, 12, green}, {22, 24, green}}},
		{"style sheet", `<style><![CDATA[/* a note */ @import url(x.css); .a, #b{fill:red} rect{fill:blue} @media print{.a{fill:green}} g .a{fill:green} *{stroke:none} ]]></style><rect class="z a" width="20" height="20"/><rect id="b" x="20" width="20" height="20"/><rect y="20" width="20" height="20"/><rect class="a" style="fill:green !important" x="20" y="20" width="20" height="20"/>`,
			[]at{{5, 5, red}, {25, 5, red}, {5, 25, blue}, {25, 25, green}}},
		{"see-through", `<g opacity=".5"><rect width="30" height="40" fill="red"/><rect x="10" width="30" height="40" fill="red"/></g>`, []at{{5, 5, color.RGBA{128, 0, 0, 128}}, {20, 20, color.RGBA{128, 0, 0, 128}}}},
		{"see-through fill", `<rect width="40" height="40" fill="red" fill-opacity="50%"/>`, []at{{5, 5, color.RGBA{128, 0, 0, 128}}}},
		{"hidden", `<rect width="20" height="40" display="none"/><g visibility="hidden"><rect x="20" width="10" height="40"/><rect x="30" width="10" height="40" visibility="visible"/></g><g opacity="0"><rect width="9" height="9"/></g>`, []at{{5, 5, none}, {25, 5, none}, {35, 5, black}}},
		{"current colour", `<g color="blue" fill="currentColor"><rect width="40" height="40"/></g>`, []at{{5, 5, blue}}},
		{"short and long colours", `<rect width="10" height="40" fill="#00f8"/><rect x="10" width="10" height="40" fill="#0000ffff"/><rect x="20" width="10" height="40" fill="rgba(0, 0, 255, 1)"/><rect x="30" width="10" height="40" fill="transparent"/>`, []at{{5, 5, color.RGBA{0, 0, 136, 136}}, {15, 5, blue}, {25, 5, blue}, {35, 5, none}}},
		{"oklch", `<rect width="40" height="40" fill="oklch(49% .217 289)"/>`, []at{{5, 5, color.RGBA{103, 54, 206, 255}}}},
		{"an unknown colour keeps the one before", `<g fill="red"><rect width="40" height="40" fill="what"/></g>`, []at{{5, 5, red}}},
		{"gradient", `<defs><linearGradient id="g"><stop offset="0" stop-color="red"/><stop offset="100%" style="stop-color:#00f"/></linearGradient></defs><rect width="40" height="40" fill="url(#g)"/>`, []at{{0, 20, color.RGBA{252, 0, 3, 255}}, {20, 20, color.RGBA{126, 0, 129, 255}}, {39, 20, color.RGBA{3, 0, 252, 255}}}},
		{"gradient in the drawing's units, linked", `<linearGradient id="s"><stop stop-color="red"/><stop offset=".5" stop-color="red"/><stop offset=".5" stop-color="blue"/><stop offset="1" stop-color="blue" stop-opacity="1"/></linearGradient><linearGradient id="g" xlink:href="#s" gradientUnits="userSpaceOnUse" x1="0" y1="0" x2="0" y2="20" gradientTransform="translate(0 10)"/><rect width="40" height="40" fill="url('#g')"/>`, []at{{20, 2, red}, {20, 15, red}, {20, 26, blue}, {20, 39, blue}}},
		{"radial gradient", `<radialGradient id="g"><stop stop-color="red"/><stop offset=".5" stop-color="red"/><stop offset=".5" stop-color="blue"/></radialGradient><rect width="40" height="40" fill="url(#g)"/>`, []at{{20, 20, red}, {20, 12, red}, {20, 5, blue}, {0, 0, blue}}},
		{"radial gradient off centre", `<radialGradient id="g" fx="10%" fy="50%"><stop stop-color="red"/><stop offset=".5" stop-color="red"/><stop offset=".5" stop-color="blue"/></radialGradient><rect width="40" height="40" fill="url(#g)"/>`, []at{{5, 20, red}, {20, 20, red}, {30, 20, blue}}},
		{"gradients that repeat", `<linearGradient id="a" spreadMethod="repeat" x2=".5"><stop stop-color="red"/><stop offset=".5" stop-color="red"/><stop offset=".5" stop-color="blue"/></linearGradient><linearGradient id="b" spreadMethod="reflect" x2=".5"><stop stop-color="red"/><stop offset=".5" stop-color="red"/><stop offset=".5" stop-color="blue"/></linearGradient><rect width="40" height="20" fill="url(#a)"/><rect y="20" width="40" height="20" fill="url(#b)"/>`, []at{{5, 5, red}, {15, 5, blue}, {25, 5, red}, {35, 5, blue}, {25, 25, blue}, {35, 25, red}}},
		{"gradients with little to go on", `<linearGradient id="a"/><linearGradient id="b"><stop stop-color="red"/></linearGradient><linearGradient id="c" x2="0"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient><radialGradient id="d" r="0"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></radialGradient><rect width="10" height="40" fill="url(#a)"/><rect x="10" width="10" height="40" fill="url(#b)"/><rect x="20" width="10" height="40" fill="url(#c)"/><rect x="30" width="5" height="40" fill="url(#d)"/><rect x="35" width="5" height="40" fill="url(#none) red"/>`, []at{{5, 5, none}, {15, 5, red}, {25, 5, blue}, {32, 5, blue}, {37, 5, red}}},
		{"clip", `<clipPath id="c"><rect width="20" height="40"/><circle cx="30" cy="20" r="5"/></clipPath><g clip-path="url(#c)"><rect width="40" height="40" fill="red"/></g>`, []at{{5, 5, red}, {30, 20, red}, {30, 5, none}}},
		{"clip by box", `<clipPath id="c" clipPathUnits="objectBoundingBox"><rect width=".5" height="1"/></clipPath><rect x="20" width="20" height="40" fill="red" clip-path="url(#c)"/>`, []at{{25, 5, red}, {35, 5, none}}},
		{"a clip cut by another, with use", `<rect id="r" width="20" height="40"/><clipPath id="d"><rect width="40" height="20"/></clipPath><clipPath id="c" clip-path="url(#d)"><use xlink:href="#r" x="10"/></clipPath><rect width="40" height="40" fill="red" clip-path="url(#c)"/>`, []at{{5, 5, black}, {25, 5, red}, {25, 30, none}}},
		{"mask", `<mask id="m"><rect width="20" height="40" fill="white"/><rect x="20" width="10" height="40" fill="#808080"/></mask><rect width="40" height="40" fill="red" mask="url(#m)"/>`, []at{{5, 5, red}, {25, 5, color.RGBA{128, 0, 0, 128}}, {35, 5, none}}},
		{"mask by alpha", `<mask id="m" mask-type="alpha"><rect width="20" height="40"/></mask><rect width="40" height="40" fill="red" mask="url(#m)"/>`, []at{{5, 5, red}, {35, 5, none}}},
		{"use", `<defs><rect id="r" width="10" height="10" fill="red"/></defs><use href="#r" x="20" y="20"/><use href="#nothing"/>`, []at{{5, 5, none}, {25, 25, red}}},
		{"symbol", `<symbol id="s" viewBox="0 0 10 10"><rect width="10" height="10" fill="red"/></symbol><use href="#s" x="20" width="20" height="20"/>`, []at{{5, 5, none}, {38, 18, red}, {30, 25, none}}},
		{"svg inside", `<svg x="20" y="20" width="20" height="20" viewBox="0 0 1 1"><rect width="1" height="1" fill="red"/></svg><svg x="5" y="5"><rect width="5" height="5" fill="blue"/></svg>`, []at{{25, 25, red}, {15, 15, none}, {7, 7, blue}}},
		{"picture", `<image width="40" height="20" xlink:href="data:image/png;base64,` + data + `"/>`, []at{{20, 10, blue}, {5, 10, none}, {20, 30, none}}},
		{"pictures that can't be", `<image width="40" height="40" href="https://example.com/a.png"/><image width="40" height="40" href="data:image/png;base64,AAAA"/><image width="40" height="40" href="data:image/png;base64,***"/>`, []at{{20, 20, none}}},
		{"nothing for what it doesn't know", `<foreignObject width="40" height="40"><rect width="40" height="40"/></foreignObject><script>x</script><what/>`, []at{{20, 20, none}}},
	} {
		img := drawn(t, c.body)
		for _, p := range c.at {
			if got := img.RGBAAt(p.x, p.y); !near(got, p.want) {
				t.Errorf("%s: (%d,%d) is %v, want %v", c.name, p.x, p.y, got, p.want)
			}
		}
	}
}

// ink is the box of what is drawn.
func ink(img *image.RGBA) image.Rectangle {
	var out image.Rectangle
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.RGBAAt(x, y).A > 100 {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

func TestWords(t *testing.T) {
	left := ink(drawn(t, `<text x="4" y="30" font-size="20">H</text>`))
	if left.Min.X < 4 || left.Min.X > 7 || left.Max.Y != 30 || left.Dy() < 13 || left.Dy() > 16 {
		t.Errorf("H at the left: %v", left)
	}
	bold := ink(drawn(t, `<text x="4" y="30" font-size="20" font-weight="bold">H</text>`))
	if bold.Dx() < left.Dx() {
		t.Errorf("bold H is narrower: %v, %v", bold, left)
	}
	mid := ink(drawn(t, `<text x="20" y="30" font-size="20" text-anchor="middle">H</text>`))
	if c := mid.Min.X + mid.Max.X; c < 39 || c > 41 {
		t.Errorf("H in the middle: %v", mid)
	}
	if end := ink(drawn(t, `<text x="40" y="30" font-size="20" style="text-anchor:end">H</text>`)); end.Max.X > 40 || end.Max.X < 36 {
		t.Errorf("H at the end: %v", end)
	}
	if two := ink(drawn(t, `<text x="20" y="15" font-size="14" text-anchor="middle">H<tspan x="20" dy="1.2em">H</tspan></text>`)); two.Dy() < 25 || two.Min.X < 10 || two.Max.X > 30 {
		t.Errorf("two lines: %v", two)
	}
	if wide := ink(drawn(t, `<text x="0" y="30" font-size="14" textLength="38">HH</text>`)); wide.Dx() < 32 {
		t.Errorf("stretched: %v", wide)
	}
	if gone := ink(drawn(t, `<text x="4" y="30" visibility="hidden">H</text><text x="4" y="30">漢</text>`)); !gone.Empty() {
		t.Errorf("hidden or missing letters are drawn: %v", gone)
	}
	// "A B" as wide as its letters and space, on one line or with a tspan.
	a := ink(drawn(t, `<text y="30">A B</text>`))
	b := ink(drawn(t, "<text y=\"30\">A\n <tspan>B</tspan></text>"))
	if a != b {
		t.Errorf("spaces: %v, %v", a, b)
	}
}

func TestTextWidth(t *testing.T) {
	s, w := Text("2024–2026", 0, 0, 100, true)
	if _, y0, x1, y1 := s.Bounds(); w < 450 || w > 620 || x1 > w || math.Abs(-y0-100*CapHeight) > 3 || y1 > 3 {
		t.Errorf("2024–2026: %v wide, from %v to %v, %v", w, y0, y1, x1)
	}
	if s, _ := Text("O", math.NaN(), 0, 10, false); len(s) != 0 {
		t.Error("a letter nowhere is drawn")
	}
	// Space goes between the letters only.
	_, tight := Spaced("ABC", 0, 0, 100, true, 0)
	if _, wide := Spaced("ABC", 0, 0, 100, true, 0.1); math.Abs(wide-tight-20) > 1e-6 {
		t.Errorf("spaced: %v, then %v", tight, wide)
	}
	// The bold letters of more languages come from a second file.
	o, w0 := Text("o", 0, 0, 100, true)
	if long, w1 := Text("ō", 0, 0, 100, true); len(long) != len(o)+1 || math.Abs(w0-w1) > 3 {
		t.Errorf("ō: %d parts, %v wide; o: %d, %v", len(long), w1, len(o), w0)
	}
	for s, want := range map[string]bool{"Kakegurui — 2°": true, "Shōgun Łódź Čapek": true, "": true, "賭": false, "Брат": false, "a★": false} {
		if HasBold(s) != want {
			t.Errorf("the bold font has %q: %v", s, !want)
		}
	}
}

func TestSizeAndPlace(t *testing.T) {
	for in, want := range map[string][2]float64{
		`<svg viewBox="0 0 30 20"/>`:                           {30, 20},
		`<svg width="2in" height="48pt"/>`:                     {192, 64},
		`<svg width="100%" height="1em" viewBox="1,2,30,20"/>`: {30, 20},
	} {
		if w, h, err := Size([]byte(in)); err != nil || math.Abs(w-want[0]) > 1e-9 || math.Abs(h-want[1]) > 1e-9 {
			t.Errorf("%s: %v x %v, %v", in, w, h, err)
		}
	}
	for aspect, want := range map[string]image.Rectangle{
		"":               image.Rect(10, 0, 30, 20),
		"xMinYMin meet":  image.Rect(0, 0, 20, 20),
		"xMaxYMax":       image.Rect(20, 0, 40, 20),
		"none":           image.Rect(0, 0, 40, 20),
		"xMidYMid slice": image.Rect(0, 0, 40, 20),
	} {
		c, err := Draw([]byte(`<svg viewBox="5 5 10 10" preserveAspectRatio="`+aspect+`"><rect x="5" y="5" width="10" height="10"/></svg>`), 40, 20, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got := ink(c.Image()); got != want {
			t.Errorf("%q: drawn at %v, want %v", aspect, got, want)
		}
	}
}

func TestDrawRefuses(t *testing.T) {
	// A fraction of the real limit: under the race detector the full one
	// takes most of a minute.
	defer func(old int) { maxWork = old }(maxWork)
	maxWork /= 50
	deep := strings.Repeat("<g>", 300) + strings.Repeat("</g>", 300)
	// Each level draws the one before ten times over.
	var laughs strings.Builder
	laughs.WriteString(`<g id="l0"><rect width="40" height="40"/></g>`)
	for i := 1; i < 12; i++ {
		fmt.Fprintf(&laughs, `<g id="l%d">%s</g>`, i, strings.Repeat(fmt.Sprintf(`<use href="#l%d"/>`, i-1), 10))
	}
	for name, in := range map[string]string{
		"nothing":      "",
		"not SVG":      "<html><svg/></html>",
		"a PNG":        "\x89PNG\r\n\x1a\n",
		"no size":      `<svg width="100%"/>`,
		"too deep":     head + deep + "</svg>",
		"in a circle":  head + `<g id="a"><use href="#a"/></g></svg>`,
		"copies":       head + laughs.String() + "</svg>",
		"clips itself": head + `<clipPath id="c" clip-path="url(#c)"><rect width="9" height="9"/></clipPath><rect width="9" height="9" clip-path="url(#c)"/></svg>`,
	} {
		if _, err := Draw([]byte(in), 40, 40, 1); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Draw(make([]byte, maxBytes+1), 40, 40, 1); err == nil {
		t.Error("a file too big: no error")
	}
	for _, side := range [][2]int{{0, 10}, {10, 0}, {maxSide + 1, 10}} {
		if _, err := Draw([]byte(head+"</svg>"), side[0], side[1], 1); err == nil {
			t.Errorf("%v: no error", side)
		}
	}
	// Half a file, bad numbers: what can be drawn is, and nothing panics.
	for _, body := range []string{`<path d="M0 0L10"/>`, `<path d="10 10"/>`, `<path d="M1e999 0L10 10z"/>`, `<path d="M0 0A"/>`, `<rect width="1e300" height="1e300"/>`, `<rect transform="scale(0)" width="9" height="9" stroke="red" vector-effect="non-scaling-stroke"/>`, `<rect width="9" height="9" transform="scale(1e9)"/>`, `<polygon points="1"/>`, `<circle r="-1"/>`, `<rect style="fill" width="4" height="4"/>`, `<style>.a{fill:red</style>`, `<style>/* {</style>`} {
		drawn(t, body)
	}
}

// Every age-rating mark BadgARR has draws, and not as an empty picture.
func TestDrawAgeMarks(t *testing.T) {
	files, err := filepath.Glob("../../web/src/assets/agerating/*/*.svg")
	if err != nil || len(files) < 200 {
		t.Fatalf("%d marks found: %v", len(files), err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		w, h, err := Size(b)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		c, err := Draw(b, int(math.Round(w/h*54)), 54, 3)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if box := ink(c.Image()); box.Dy() < 45 {
			t.Errorf("%s: only %v is drawn", f, box)
		}
	}
}

func TestCanvas(t *testing.T) {
	c := NewCanvas(40, 40)
	c.Fill(RoundRect(10, 10, 20, 20, 5), color.NRGBA{255, 0, 0, 255})
	c.DrawImage(image.NewUniform(blue), 0, 0, 5, 5) // without an end: left out
	pic := image.NewRGBA(image.Rect(3, 3, 7, 7))
	for i := range 16 {
		pic.Set(3+i%4, 3+i/4, white)
	}
	c.DrawImage(pic, 0, 30, 10, 10)
	img := c.Image()
	for _, p := range []struct {
		x, y int
		want color.RGBA
	}{{20, 20, red}, {10, 10, none}, {5, 5, none}, {5, 35, white}} {
		if got := img.RGBAAt(p.x, p.y); !near(got, p.want) && p.want != none || p.want == none && got.A > 90 {
			t.Errorf("(%d,%d) is %v, want %v", p.x, p.y, got, p.want)
		}
	}
	shade := c.Shadow(4, 2, 0.5).Image()
	if in, edge, far := shade.RGBAAt(20, 22), shade.RGBAAt(20, 32), shade.RGBAAt(38, 5); in.A < 110 || in.A > 130 || edge.A < 20 || edge.A > 100 || far.A != 0 || in.R != 0 {
		t.Errorf("shadow: %v inside, %v at the edge, %v far away", in, edge, far)
	}
	c.Draw(NewCanvas(3, 3), 1) // another size: left out
	under := NewCanvas(40, 40)
	under.Draw(c, 0.5)
	if got := under.Image().RGBAAt(20, 20); !near(got, color.RGBA{128, 0, 0, 128}) {
		t.Errorf("half of red is %v", got)
	}
}
