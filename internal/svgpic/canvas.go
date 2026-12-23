// Package svgpic draws vector pictures as pixels: the SVG logos and marks
// BadgARR shows (Draw), and shapes and text (Canvas) for the pictures it puts
// on the title pages of Silo's apps, which take no SVG.
//
// It knows the parts of SVG such logos use: shapes, paths, strokes,
// gradients, clips, masks, simple style sheets, embedded pictures and plain
// text. It loads nothing from anywhere and runs nothing.
package svgpic

import (
	"image"
	"image/color"
	"math"
	"slices"

	xdraw "golang.org/x/image/draw"
)

// Point is a place on a canvas or in a drawing.
type Point struct{ X, Y float64 }

// Shape is a set of closed outlines, filled together.
type Shape [][]Point

// Canvas is a picture being drawn: premultiplied colours, 0 to 1.
type Canvas struct {
	W, H int
	pix  []float32 // r, g, b, a
}

// NewCanvas is an empty (clear) canvas.
func NewCanvas(w, h int) *Canvas {
	w, h = max(w, 1), max(h, 1)
	return &Canvas{W: w, H: h, pix: make([]float32, w*h*4)}
}

// Image is the canvas as an image.
func (c *Canvas) Image() *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, c.W, c.H))
	for i, v := range c.pix {
		out.Pix[i] = uint8(min(max(v, 0), 1)*255 + 0.5)
	}
	return out
}

// painter gives a pixel's colour, premultiplied.
type painter interface{ at(x, y int) [4]float32 }

type solid [4]float32

func (s solid) at(int, int) [4]float32 { return s }

func premultiplied(c color.NRGBA, opacity float64) solid {
	a := float64(c.A) / 255 * opacity
	return solid{float32(float64(c.R) / 255 * a), float32(float64(c.G) / 255 * a), float32(float64(c.B) / 255 * a), float32(a)}
}

// Fill paints a shape in one colour. Parts of it that overlap are painted once.
func (c *Canvas) Fill(s Shape, col color.NRGBA) { c.fill(s, false, premultiplied(col, 1)) }

func (c *Canvas) fill(s Shape, evenOdd bool, p painter) {
	cover(s, c.W, c.H, evenOdd, func(y, x int, k float32) {
		i := (y*c.W + x) * 4
		over(c.pix[i:i+4:i+4], p.at(x, y), k)
	})
}

// over lays src, at coverage k, on dst.
func over(dst []float32, src [4]float32, k float32) {
	left := 1 - src[3]*k
	for i := range src {
		dst[i] = src[i]*k + dst[i]*left
	}
}

// Draw lays another canvas over this one, k (0 to 1) see-through.
func (c *Canvas) Draw(o *Canvas, k float64) {
	if o.W != c.W || o.H != c.H {
		return
	}
	for i := 0; i < len(o.pix); i += 4 {
		if o.pix[i+3] > 0 {
			over(c.pix[i:i+4:i+4], [4]float32(o.pix[i:i+4]), float32(k))
		}
	}
}

// DrawImage lays an image on the canvas, scaled into a box.
func (c *Canvas) DrawImage(img image.Image, x, y, w, h float64) {
	b := img.Bounds()
	if b.Empty() || b.Dx() > maxSide || b.Dy() > maxSide || !(w > 0 && h > 0) {
		return
	}
	c.drawImage(img, matrix{w / float64(b.Dx()), 0, 0, h / float64(b.Dy()), x, y}, 1)
}

// drawImage lays an image on the canvas; m places its pixels.
func (c *Canvas) drawImage(img image.Image, m matrix, opacity float64) {
	b := img.Bounds()
	// Only the part of the canvas it covers.
	var box image.Rectangle
	for i, p := range []Point{{0, 0}, {float64(b.Dx()), 0}, {0, float64(b.Dy())}, {float64(b.Dx()), float64(b.Dy())}} {
		q := m.apply(p)
		if !(math.Abs(q.X) < 1e6 && math.Abs(q.Y) < 1e6) {
			return
		}
		r := image.Rect(int(math.Floor(q.X))-1, int(math.Floor(q.Y))-1, int(math.Ceil(q.X))+1, int(math.Ceil(q.Y))+1)
		if i == 0 {
			box = r
		} else {
			box = box.Union(r)
		}
	}
	if box = box.Intersect(image.Rect(0, 0, c.W, c.H)); box.Empty() {
		return
	}
	layer := image.NewRGBA(box)
	at := m.mul(matrix{1, 0, 0, 1, -float64(b.Min.X), -float64(b.Min.Y)})
	xdraw.CatmullRom.Transform(layer, [6]float64{at[0], at[2], at[4], at[1], at[3], at[5]}, img, b, xdraw.Src, nil)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			p := layer.RGBAAt(x, y)
			if p.A == 0 {
				continue
			}
			i := (y*c.W + x) * 4
			over(c.pix[i:i+4:i+4], [4]float32{float32(p.R) / 255, float32(p.G) / 255, float32(p.B) / 255, float32(p.A) / 255}, float32(opacity))
		}
	}
}

// Shadow is a soft black shadow of what is on the canvas, as a canvas of its
// own: blurred over about radius pixels and moved down by dy.
func (c *Canvas) Shadow(radius float64, dy int, strength float64) *Canvas {
	alpha := make([]float32, c.W*c.H)
	for i := range alpha {
		if y := i/c.W - dy; y >= 0 && y < c.H {
			alpha[i] = c.pix[(y*c.W+i%c.W)*4+3]
		}
	}
	// Three box blurs look like a soft (Gaussian) one.
	r := max(1, int(math.Round(radius/2)))
	for range 3 {
		alpha = boxBlur(alpha, c.W, c.H, r)
	}
	out := NewCanvas(c.W, c.H)
	for i, a := range alpha {
		out.pix[i*4+3] = float32(min(float64(a)*strength, 1))
	}
	return out
}

func boxBlur(in []float32, w, h, r int) []float32 {
	pass := func(in []float32, n, lines, step, next int) []float32 {
		out := make([]float32, len(in))
		size := float32(2*r + 1)
		for l := range lines {
			var sum float32
			at := func(i int) float32 {
				if i < 0 || i >= n {
					return 0
				}
				return in[l*next+i*step]
			}
			for i := -r; i <= r; i++ {
				sum += at(i)
			}
			for i := range n {
				out[l*next+i*step] = max(sum, 0) / size
				sum += at(i+r+1) - at(i-r)
			}
		}
		return out
	}
	return pass(pass(in, w, h, 1, w), h, w, w, 1)
}

// sub is how many lines a row of pixels is sampled at.
const sub = 8

type crossing struct {
	x   float64
	dir int
}

// cover calls paint for each pixel a shape covers and how much of it: exact
// along a line, sampled at sub lines a row.
func cover(s Shape, w, h int, evenOdd bool, paint func(y, x int, k float32)) {
	_, y0, _, y1 := s.Bounds()
	if !(y0 < float64(h) && y1 > 0) {
		return
	}
	top, bottom := int(max(y0, 0)), int(min(y1, float64(h-1)))
	lines := make([][]crossing, (bottom-top+1)*sub)
	for _, poly := range s {
		for i, a := range poly {
			b := poly[(i+1)%len(poly)]
			dir := 1
			if a.Y > b.Y {
				a, b, dir = b, a, -1
			}
			if !(a.Y < b.Y) || math.IsInf(b.Y-a.Y, 0) || math.IsNaN(a.X+b.X) || math.IsInf(a.X+b.X, 0) {
				continue
			}
			// The sample lines at top + (n+0.5)/sub inside [a.Y, b.Y).
			from := int(max(0, math.Ceil((a.Y-float64(top))*sub-0.5)))
			to := int(min(float64(len(lines)), math.Ceil((b.Y-float64(top))*sub-0.5))) - 1
			slope := (b.X - a.X) / (b.Y - a.Y)
			for n := from; n <= to; n++ {
				y := float64(top) + (float64(n)+0.5)/sub
				lines[n] = append(lines[n], crossing{a.X + (y-a.Y)*slope, dir})
			}
		}
	}
	row := make([]float32, w)
	for y := top; y <= bottom; y++ {
		clear(row)
		for _, line := range lines[(y-top)*sub : (y-top+1)*sub] {
			slices.SortFunc(line, func(a, b crossing) int {
				switch {
				case a.x < b.x:
					return -1
				case a.x > b.x:
					return 1
				}
				return 0
			})
			wind := 0
			for i, c := range line {
				in := wind != 0 && (!evenOdd || wind&1 != 0)
				if in {
					span(row, line[i-1].x, c.x)
				}
				wind += c.dir
			}
		}
		for x, k := range row {
			if k > 0.002 {
				paint(y, x, min(k, 1))
			}
		}
	}
}

// span adds one sample line's stretch from a to b to a row's coverage.
func span(row []float32, a, b float64) {
	a, b = max(a, 0), min(b, float64(len(row)))
	if a >= b {
		return
	}
	i, j := int(a), int(b)
	if i == j {
		row[i] += float32((b - a) / sub)
		return
	}
	row[i] += float32((float64(i+1) - a) / sub)
	for x := i + 1; x < j; x++ {
		row[x] += 1.0 / sub
	}
	if j < len(row) {
		row[j] += float32((b - float64(j)) / sub)
	}
}

// RoundRect is a rectangle with round corners.
func RoundRect(x, y, w, h, r float64) Shape { return roundRect(x, y, w, h, r, r, 1) }

func roundRect(x, y, w, h, rx, ry, scale float64) Shape {
	rx, ry = min(max(rx, 0), w/2), min(max(ry, 0), h/2)
	if rx == 0 || ry == 0 {
		return Shape{{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}}
	}
	n := curveSteps(math.Max(rx, ry)*math.Pi/2, scale)
	var out []Point
	for q, c := range []Point{{x + w - rx, y + ry}, {x + w - rx, y + h - ry}, {x + rx, y + h - ry}, {x + rx, y + ry}} {
		for i := 0; i <= n; i++ {
			sin, cos := math.Sincos(math.Pi/2*float64(q-1) + math.Pi/2*float64(i)/float64(n))
			out = append(out, Point{c.X + rx*cos, c.Y + ry*sin})
		}
	}
	return Shape{out}
}

func ellipse(cx, cy, rx, ry, scale float64) Shape {
	n := 4 * curveSteps(math.Max(rx, ry)*math.Pi/2, scale)
	out := make([]Point, n)
	for i := range out {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		out[i] = Point{cx + rx*cos, cy + ry*sin}
	}
	return Shape{out}
}

// curveSteps is how many straight pieces draw a curve of a length, at scale
// pixels to a unit.
func curveSteps(length, scale float64) int {
	n := math.Sqrt(length*scale) * 1.5
	if !(n < 120) {
		return 120
	}
	return max(int(n)+2, 4)
}

// matrix is SVG's a, b, c, d, e, f.
type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) apply(p Point) Point {
	return Point{m[0]*p.X + m[2]*p.Y + m[4], m[1]*p.X + m[3]*p.Y + m[5]}
}

// mul is m after n: n is applied first.
func (m matrix) mul(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

func (m matrix) invert() (matrix, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return identity, false
	}
	return matrix{
		m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det,
	}, true
}

// scale is how much m enlarges, on average.
func (m matrix) scale() float64 { return math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2])) }

func (s Shape) transform(m matrix) Shape {
	out := make(Shape, len(s))
	for i, poly := range s {
		out[i] = make([]Point, len(poly))
		for j, p := range poly {
			out[i][j] = m.apply(p)
		}
	}
	return out
}

// Bounds is the space a shape takes (infinite, inside out, when it is empty).
func (s Shape) Bounds() (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, poly := range s {
		for _, p := range poly {
			x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
		}
	}
	return
}
