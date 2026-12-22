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
// which BadgARR's website uses too: its Latin letters, medium and bold, from
// the @fontsource/inter package, unpacked from WOFF to TTF.
var (
	//go:embed font/inter-latin-500.ttf
	interMedium []byte
	//go:embed font/inter-latin-700.ttf
	interBold []byte
	//go:embed font/LICENSE.txt
	FontLicense string
)

var fonts = sync.OnceValue(func() [2]*sfnt.Font {
	var out [2]*sfnt.Font
	for i, b := range [][]byte{interMedium, interBold} {
		f, err := sfnt.Parse(b)
		if err != nil {
			panic(err) // built in, and tested
		}
		out[i] = f
	}
	return out
})

// CapHeight is how tall Inter's capitals and digits are, for a size of 1.
const CapHeight = 0.727

// Text is a line of text as a shape, its baseline starting at (x, y), and its
// width. A letter the font lacks is left out.
func Text(s string, x, y, size float64, bold bool) (Shape, float64) {
	f := fonts()[0]
	if bold {
		f = fonts()[1]
	}
	var buf sfnt.Buffer
	em := fixed.Int26_6(f.UnitsPerEm()) << 6
	k := size / float64(f.UnitsPerEm()) / 64
	var out Shape
	at := x
	for _, r := range s {
		g, err := f.GlyphIndex(&buf, r)
		if err != nil || g == 0 {
			continue
		}
		segs, err := f.LoadGlyph(&buf, g, em, nil)
		if err != nil {
			continue
		}
		out = append(out, glyph(segs, at, y, k)...)
		if adv, err := f.GlyphAdvance(&buf, g, em, font.HintingNone); err == nil {
			at += float64(adv) * k
		}
	}
	return out, at - x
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
