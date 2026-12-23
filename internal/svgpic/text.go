package svgpic

import (
	_ "embed"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The badges' lettering is Inter (SIL Open Font License, font/LICENSE.txt),
// which BadgARR's website uses too: its Latin letters, medium and bold, and
// the bold ones of more languages in Latin script (ō, č, ł), from the
// @fontsource/inter package, unpacked from WOFF to TTF.
var (
	//go:embed font/inter-latin-500.ttf
	interMedium []byte
	//go:embed font/inter-latin-700.ttf
	interBold []byte
	//go:embed font/inter-latin-ext-700.ttf
	interBoldMore []byte
	//go:embed font/LICENSE.txt
	FontLicense string
)

// fonts are the medium and the bold files; the first with a letter draws it.
var fonts = sync.OnceValue(func() [2][]*sfnt.Font {
	var out [2][]*sfnt.Font
	for i, files := range [][][]byte{{interMedium}, {interBold, interBoldMore}} {
		for _, b := range files {
			f, err := sfnt.Parse(b)
			if err != nil {
				panic(err) // built in, and tested
			}
			out[i] = append(out[i], f)
		}
	}
	return out
})

// letter finds a letter in the medium or bold font; nil when it lacks it.
func letter(buf *sfnt.Buffer, r rune, bold bool) (*sfnt.Font, sfnt.GlyphIndex) {
	files := fonts()[0]
	if bold {
		files = fonts()[1]
	}
	for _, f := range files {
		if g, err := f.GlyphIndex(buf, r); err == nil && g != 0 {
			return f, g
		}
	}
	return nil, 0
}

// HasBold says whether the bold font has every letter of s.
func HasBold(s string) bool {
	var buf sfnt.Buffer
	for _, r := range s {
		if f, _ := letter(&buf, r, true); f == nil {
			return false
		}
	}
	return true
}

// CapHeight is how tall Inter's capitals and digits are, for a size of 1.
const CapHeight = 0.727

// Text is a line of text as a shape, its baseline starting at (x, y), and its
// width. A letter the font lacks is left out.
func Text(s string, x, y, size float64, bold bool) (Shape, float64) {
	return Spaced(s, x, y, size, bold, 0)
}

// Spaced is Text with more space between the letters (a share of size), or
// less.
func Spaced(s string, x, y, size float64, bold bool, space float64) (Shape, float64) {
	var buf sfnt.Buffer
	var out Shape
	at, end := x, x
	for _, r := range s {
		f, g := letter(&buf, r, bold)
		if f == nil {
			continue
		}
		em := fixed.Int26_6(f.UnitsPerEm()) << 6
		k := size / float64(f.UnitsPerEm()) / 64
		segs, err := f.LoadGlyph(&buf, g, em, nil)
		if err != nil {
			continue
		}
		out = append(out, glyph(segs, at, y, k)...)
		if adv, err := f.GlyphAdvance(&buf, g, em, font.HintingNone); err == nil {
			at += float64(adv) * k
		}
		end = at
		at += space * size
	}
	return out, end - x
}

func glyph(segs sfnt.Segments, x, y, k float64) Shape {
	var out Shape
	var cur []Point
	pt := func(p fixed.Point26_6) Point { return Point{x + float64(p.X)*k, y + float64(p.Y)*k} }
	for _, s := range segs {
		switch s.Op {
		case sfnt.SegmentOpMoveTo:
			if len(cur) > 2 {
				out = append(out, cur)
			}
			cur = []Point{pt(s.Args[0])}
		case sfnt.SegmentOpLineTo:
			cur = append(cur, pt(s.Args[0]))
		case sfnt.SegmentOpQuadTo:
			a, c, b := cur[len(cur)-1], pt(s.Args[0]), pt(s.Args[1])
			n := curveSteps(dist(a, c)+dist(c, b), 1)
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				cur = append(cur, Point{u*u*a.X + 2*u*t*c.X + t*t*b.X, u*u*a.Y + 2*u*t*c.Y + t*t*b.Y})
			}
		case sfnt.SegmentOpCubeTo:
			a, c, d, b := cur[len(cur)-1], pt(s.Args[0]), pt(s.Args[1]), pt(s.Args[2])
			n := curveSteps(dist(a, c)+dist(c, d)+dist(d, b), 1)
			for i := 1; i <= n; i++ {
				t := float64(i) / float64(n)
				u := 1 - t
				cur = append(cur, Point{
					u*u*u*a.X + 3*u*u*t*c.X + 3*u*t*t*d.X + t*t*t*b.X,
					u*u*u*a.Y + 3*u*u*t*c.Y + 3*u*t*t*d.Y + t*t*t*b.Y,
				})
			}
		}
	}
	if len(cur) > 2 {
		out = append(out, cur)
	}
	if math.IsNaN(x + y + k) {
		return nil
	}
	return out
}
