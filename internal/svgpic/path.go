package svgpic

import (
	"math"
	"strconv"
)

// line is a subpath: its points, and whether it was closed.
type line struct {
	pts    []Point
	closed bool
}

func fillOf(lines []line) Shape {
	var out Shape
	for _, l := range lines {
		if len(l.pts) > 2 {
			out = append(out, l.pts)
		}
	}
	return out
}

// numbers reads the numbers of a list ("10-5.5.2 3,4").
type numbers struct {
	s string
	i int
}

func (n *numbers) space() {
	for n.i < len(n.s) {
		switch n.s[n.i] {
		case ' ', '\t', '\n', '\r', '\f', ',':
			n.i++
		default:
			return
		}
	}
}

func (n *numbers) next() (float64, bool) {
	n.space()
	from := n.i
	digits := func() bool {
		at := n.i
		for n.i < len(n.s) && n.s[n.i] >= '0' && n.s[n.i] <= '9' {
			n.i++
		}
		return n.i > at
	}
	if n.i < len(n.s) && (n.s[n.i] == '+' || n.s[n.i] == '-') {
		n.i++
	}
	any := digits()
	if n.i < len(n.s) && n.s[n.i] == '.' {
		n.i++
		any = digits() || any
	}
	if !any {
		n.i = from
		return 0, false
	}
	if end := n.i; n.i < len(n.s) && (n.s[n.i] == 'e' || n.s[n.i] == 'E') {
		n.i++
		if n.i < len(n.s) && (n.s[n.i] == '+' || n.s[n.i] == '-') {
			n.i++
		}
		if !digits() { // "2em": the number ends before the e
			n.i = end
		}
	}
	v, err := strconv.ParseFloat(n.s[from:n.i], 64)
	return v, err == nil
}

// flag reads an arc's flag, which may stand right before the next number.
func (n *numbers) flag() (bool, bool) {
	n.space()
	if n.i < len(n.s) && (n.s[n.i] == '0' || n.s[n.i] == '1') {
		n.i++
		return n.s[n.i-1] == '1', true
	}
	return false, false
}

func numberList(s string) []float64 {
	n := numbers{s: s}
	var out []float64
	for {
		v, ok := n.next()
		if !ok {
			return out
		}
		out = append(out, v)
	}
}

// pathNumbers is how many numbers each path command takes.
var pathNumbers = map[byte]int{'m': 2, 'l': 2, 'h': 1, 'v': 1, 'c': 6, 's': 4, 'q': 4, 't': 2, 'a': 7, 'z': 0}

// parsePath reads path data into straight pieces, fine enough at scale
// pixels to a unit. Like a browser, it keeps what comes before an error.
func parsePath(d string, scale float64) []line {
	var out []line
	var cur line
	var at, start, ctrl Point // ctrl: the last control point, for s and t
	var last byte
	end := func(closed bool) {
		if len(cur.pts) > 0 {
			cur.closed = closed
			out = append(out, cur)
		}
		cur = line{}
	}
	to := func(p Point) {
		if len(cur.pts) == 0 {
			cur.pts = append(cur.pts, at)
		}
		cur.pts = append(cur.pts, p)
		at = p
	}
	cubic := func(a, b, p Point) {
		from := at
		n := curveSteps(dist(from, a)+dist(a, b)+dist(b, p), scale)
		for i := 1; i <= n; i++ {
			t := float64(i) / float64(n)
			u := 1 - t
			to(Point{
				u*u*u*from.X + 3*u*u*t*a.X + 3*u*t*t*b.X + t*t*t*p.X,
				u*u*u*from.Y + 3*u*u*t*a.Y + 3*u*t*t*b.Y + t*t*t*p.Y,
			})
		}
	}
	quad := func(a, p Point) {
		from := at
		cubic(Point{from.X + (a.X-from.X)*2/3, from.Y + (a.Y-from.Y)*2/3}, Point{p.X + (a.X-p.X)*2/3, p.Y + (a.Y-p.Y)*2/3}, p)
	}
	n := numbers{s: d}
	var cmd byte
	for {
		n.space()
		if n.i >= len(n.s) {
			break
		}
		if c := n.s[n.i]; c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			cmd = c
			n.i++
		} else if cmd == 0 || cmd|0x20 == 'z' {
			break
		}
		var v [7]float64
		count, known := pathNumbers[cmd|0x20]
		ok := known
		for i := 0; i < count && ok; i++ {
			if cmd|0x20 == 'a' && (i == 3 || i == 4) {
				var f bool
				if f, ok = n.flag(); f {
					v[i] = 1
				}
			} else {
				v[i], ok = n.next()
			}
		}
		if !ok {
			break
		}
		rel := Point{}
		if cmd >= 'a' {
			rel = at
		}
		pt := func(i int) Point { return Point{v[i] + rel.X, v[i+1] + rel.Y} }
		// The control point mirrored, when the last command was of its kind.
		mirror := func(kinds string) Point {
			for i := range len(kinds) {
				if last == kinds[i] {
					return Point{2*at.X - ctrl.X, 2*at.Y - ctrl.Y}
				}
			}
			return at
		}
		switch cmd | 0x20 {
		case 'm':
			end(false)
			at = pt(0)
			start = at
			cur.pts = append(cur.pts, at)
			cmd-- // more points are lines: M to L, m to l
		case 'l':
			to(pt(0))
		case 'h':
			to(Point{v[0] + rel.X, at.Y})
		case 'v':
			to(Point{at.X, v[0] + rel.Y})
		case 'c':
			b := pt(2)
			cubic(pt(0), b, pt(4))
			ctrl = b
		case 's':
			a, b := mirror("cs"), pt(0)
			cubic(a, b, pt(2))
			ctrl = b
		case 'q':
			a := pt(0)
			quad(a, pt(2))
			ctrl = a
		case 't':
			a := mirror("qt")
			quad(a, pt(0))
			ctrl = a
		case 'a':
			arc(at, v[0], v[1], v[2], v[3] != 0, v[4] != 0, pt(5), scale, to)
		case 'z':
			end(true)
			at = start
		}
		if last = cmd | 0x20; last == 'l' && len(cur.pts) == 1 {
			last = 'm'
		}
	}
	end(false)
	return out
}

func dist(a, b Point) float64 { return math.Hypot(a.X-b.X, a.Y-b.Y) }

// arc draws an elliptical arc (SVG 1.1, F.6.5: end points to centre).
func arc(from Point, rx, ry, turn float64, large, sweep bool, p Point, scale float64, to func(Point)) {
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || from == p {
		to(p)
		return
	}
	sin, cos := math.Sincos(turn * math.Pi / 180)
	dx, dy := (from.X-p.X)/2, (from.Y-p.Y)/2
	x, y := cos*dx+sin*dy, -sin*dx+cos*dy
	if k := x*x/(rx*rx) + y*y/(ry*ry); k > 1 { // too small to reach: enlarged
		rx, ry = rx*math.Sqrt(k), ry*math.Sqrt(k)
	}
	f := math.Sqrt(math.Max(0, (rx*rx*ry*ry-rx*rx*y*y-ry*ry*x*x)/(rx*rx*y*y+ry*ry*x*x)))
	if large == sweep {
		f = -f
	}
	cx, cy := f*rx*y/ry, -f*ry*x/rx
	a := math.Atan2((y-cy)/ry, (x-cx)/rx)
	d := math.Atan2((-y-cy)/ry, (-x-cx)/rx) - a
	if sweep && d < 0 {
		d += 2 * math.Pi
	} else if !sweep && d > 0 {
		d -= 2 * math.Pi
	}
	mx, my := (from.X+p.X)/2, (from.Y+p.Y)/2
	n := curveSteps(math.Abs(d)*math.Max(rx, ry), scale)
	for i := 1; i < n; i++ {
		s, c := math.Sincos(a + d*float64(i)/float64(n))
		ex, ey := cx+rx*c, cy+ry*s
		to(Point{mx + cos*ex - sin*ey, my + sin*ex + cos*ey})
	}
	to(p)
}

// strokeOf is the outline of lines drawn with a pen: a shape for each piece,
// joint and end, all turned the same way so that they fill as one.
func strokeOf(lines []line, width float64, linecap, join string, limit, scale float64) Shape {
	r := width / 2
	if !(r > 0) {
		return nil
	}
	var out Shape
	add := func(pts ...Point) {
		area := 0.0
		for i, a := range pts {
			b := pts[(i+1)%len(pts)]
			area += a.X*b.Y - b.X*a.Y
		}
		if area < 0 {
			for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
				pts[i], pts[j] = pts[j], pts[i]
			}
		}
		out = append(out, pts)
	}
	dot := func(p Point) { add(ellipse(p.X, p.Y, r, r, scale)[0]...) }
	for _, l := range lines {
		pts := l.pts[:0:0]
		for _, p := range l.pts {
			if len(pts) == 0 || dist(pts[len(pts)-1], p) > 1e-9 {
				pts = append(pts, p)
			}
		}
		if l.closed && len(pts) > 1 && dist(pts[0], pts[len(pts)-1]) <= 1e-9 {
			pts = pts[:len(pts)-1]
		}
		if len(pts) == 1 {
			switch p := pts[0]; linecap {
			case "round":
				dot(p)
			case "square":
				add(Point{p.X - r, p.Y - r}, Point{p.X + r, p.Y - r}, Point{p.X + r, p.Y + r}, Point{p.X - r, p.Y + r})
			}
			continue
		}
		n := len(pts) - 1
		if l.closed {
			n = len(pts)
		}
		dir := make([]Point, n) // each piece's direction
		for i := range dir {
			a, b := pts[i], pts[(i+1)%len(pts)]
			d := dist(a, b)
			dir[i] = Point{(b.X - a.X) / d, (b.Y - a.Y) / d}
		}
		for i, d := range dir {
			a, b := pts[i], pts[(i+1)%len(pts)]
			if !l.closed && linecap == "square" {
				if i == 0 {
					a = Point{a.X - d.X*r, a.Y - d.Y*r}
				}
				if i == n-1 {
					b = Point{b.X + d.X*r, b.Y + d.Y*r}
				}
			}
			nx, ny := -d.Y*r, d.X*r
			add(Point{a.X + nx, a.Y + ny}, Point{b.X + nx, b.Y + ny}, Point{b.X - nx, b.Y - ny}, Point{a.X - nx, a.Y - ny})
			// The joint with the next piece.
			if i == n-1 && !l.closed {
				continue
			}
			e, p := dir[(i+1)%n], pts[(i+1)%len(pts)]
			turn := d.X*e.Y - d.Y*e.X
			if math.Abs(turn) < 1e-9 && d.X*e.X+d.Y*e.Y > 0 {
				continue
			}
			if join == "round" {
				dot(p)
				continue
			}
			side := -r // the outer side of the turn
			if turn < 0 {
				side = r
			}
			q0, q1 := Point{p.X - d.Y*side, p.Y + d.X*side}, Point{p.X - e.Y*side, p.Y + e.X*side}
			half := math.Sqrt(math.Max(0, (1+d.X*e.X+d.Y*e.Y)/2)) // the cosine of half the turn
			if join != "bevel" && half > 1e-6 && 1/half <= limit {
				mid := Point{(q0.X+q1.X)/2 - p.X, (q0.Y+q1.Y)/2 - p.Y}
				k := 1 / (half * half)
				add(p, q0, Point{p.X + mid.X*k, p.Y + mid.Y*k}, q1)
			} else {
				add(p, q0, q1)
			}
		}
		if !l.closed && linecap == "round" {
			dot(pts[0])
			dot(pts[len(pts)-1])
		}
	}
	return out
}
