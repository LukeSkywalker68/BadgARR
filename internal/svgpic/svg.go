package svgpic

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

// Limits on a drawing, whoever made it.
const (
	maxBytes = 4 << 20
	maxNodes = 20000
	maxDepth = 60
	maxSide  = 4096 // a canvas side
)

// maxWork is about how many pixels and points a drawing may go through: under
// a second's work. A variable for the tests.
var maxWork = 400 << 20

var errTooMuch = errors.New("the drawing is too big or too complex")

// node is an element, or text (tag "").
type node struct {
	tag  string
	attr map[string]string
	kids []*node
	text string
}

type rule struct {
	kind  byte // '*', 't' (tag), '.' (class) or '#'
	name  string
	props map[string]string
}

type doc struct {
	root  *node
	ids   map[string]*node
	rules []rule
	view  [4]float64 // x, y, width and height, in the drawing's units

	density float64
	work    int
}

func parse(b []byte) (*doc, error) {
	if len(b) > maxBytes {
		return nil, errTooMuch
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	g := &doc{ids: map[string]*node{}}
	var open []*node
	count := 0
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("not an SVG picture: %w", err)
		}
		if count++; count > maxNodes*4 {
			return nil, errTooMuch
		}
		switch t := t.(type) {
		case xml.StartElement:
			n := &node{tag: t.Name.Local, attr: make(map[string]string, len(t.Attr))}
			for _, a := range t.Attr {
				n.attr[a.Name.Local] = strings.TrimSpace(a.Value)
			}
			if g.root == nil {
				if n.tag != "svg" {
					return nil, errors.New("not an SVG picture")
				}
				g.root = n
			} else if len(open) > 0 {
				up := open[len(open)-1]
				up.kids = append(up.kids, n)
			}
			if id := n.attr["id"]; id != "" && g.ids[id] == nil {
				g.ids[id] = n
			}
			if open = append(open, n); len(open) > maxDepth*4 {
				return nil, errTooMuch
			}
		case xml.EndElement:
			if len(open) > 0 {
				if n := open[len(open)-1]; n.tag == "style" {
					g.rules = append(g.rules, parseCSS(n.content())...)
				}
				open = open[:len(open)-1]
			}
		case xml.CharData:
			if len(open) > 0 {
				up := open[len(open)-1]
				up.kids = append(up.kids, &node{text: string(t)})
			}
		}
	}
	if g.root == nil {
		return nil, errors.New("not an SVG picture")
	}
	order := map[byte]int{'*': 0, 't': 1, '.': 2, '#': 3}
	slices.SortStableFunc(g.rules, func(a, b rule) int { return order[a.kind] - order[b.kind] })

	w, wok := length(g.root.attr["width"], 0, 16)
	h, hok := length(g.root.attr["height"], 0, 16)
	if v := numberList(g.root.attr["viewBox"]); len(v) == 4 && v[2] > 0 && v[3] > 0 {
		g.view = [4]float64(v)
	} else if wok && hok && w > 0 && h > 0 {
		g.view = [4]float64{0, 0, w, h}
	} else {
		return nil, errors.New("the drawing doesn't say how big it is")
	}
	return g, nil
}

func (n *node) content() string {
	var b strings.Builder
	for _, k := range n.kids {
		b.WriteString(k.text)
	}
	return b.String()
}

// Size is how wide and tall an SVG picture is, in its own units.
func Size(b []byte) (w, h float64, err error) {
	g, err := parse(b)
	if err != nil {
		return 0, 0, err
	}
	return g.view[2], g.view[3], nil
}

// Draw draws an SVG picture w by h pixels, keeping its proportions. density is
// how many pixels one of the screen's units has (3 on most phones), for lines
// that keep their width at every size.
func Draw(b []byte, w, h int, density float64) (*Canvas, error) {
	if w < 1 || h < 1 || w > maxSide || h > maxSide {
		return nil, errTooMuch
	}
	g, err := parse(b)
	if err != nil {
		return nil, err
	}
	g.density = density
	c := NewCanvas(w, h)
	st := style{
		fill: paint{color: color.NRGBA{A: 255}, on: true}, fillOpacity: 1, strokeOpacity: 1, strokeWidth: 1,
		miter: 4, color: color.NRGBA{A: 255}, fontSize: 16,
	}
	m := fit(g.view, 0, 0, float64(w), float64(h), g.root.attr["preserveAspectRatio"])
	if err := g.draw(c, g.root, m, st, 0); err != nil {
		return nil, err
	}
	return c, nil
}

// fit places a view box in a box, whole and centred unless the drawing says otherwise.
func fit(view [4]float64, x, y, w, h float64, aspect string) matrix {
	sx, sy := w/view[2], h/view[3]
	if strings.HasPrefix(aspect, "none") {
		return matrix{sx, 0, 0, sy, x - view[0]*sx, y - view[1]*sy}
	}
	k := min(sx, sy)
	if strings.Contains(aspect, "slice") {
		k = max(sx, sy)
	}
	at := func(axis string) float64 {
		switch {
		case strings.Contains(aspect, axis+"Min"):
			return 0
		case strings.Contains(aspect, axis+"Max"):
			return 1
		}
		return 0.5
	}
	return matrix{k, 0, 0, k, x + (w-view[2]*k)*at("x") - view[0]*k, y + (h-view[3]*k)*at("Y") - view[1]*k}
}

// paint is a fill or stroke: a colour, or a gradient's id.
type paint struct {
	on    bool
	color color.NRGBA
	ref   string
}

// style is what an element passes on to those inside it.
type style struct {
	fill, stroke               paint
	fillOpacity, strokeOpacity float64
	evenOdd, clipEvenOdd       bool
	strokeWidth, miter         float64
	cap, join                  string
	color                      color.NRGBA
	fontSize                   float64
	bold, hidden               bool
	anchor                     string
}

// props are an element's own style properties: attributes, then the style
// sheet's rules, then its style attribute.
func (g *doc) props(n *node) map[string]string {
	p := make(map[string]string, len(n.attr))
	for k, v := range n.attr {
		p[k] = v
	}
	classes := strings.Fields(n.attr["class"])
	for _, r := range g.rules {
		if r.kind == '*' || r.kind == 't' && r.name == n.tag || r.kind == '#' && r.name == n.attr["id"] || r.kind == '.' && slices.Contains(classes, r.name) {
			for k, v := range r.props {
				p[k] = v
			}
		}
	}
	for k, v := range declarations(n.attr["style"]) {
		p[k] = v
	}
	return p
}

func declarations(s string) map[string]string {
	out := map[string]string{}
	for _, d := range strings.Split(s, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok {
			v, _, _ = strings.Cut(v, "!important")
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return out
}

// parseCSS reads a style sheet's plain rules: tags, classes and ids. What it
// doesn't know (@media, nested selectors) is left out.
func parseCSS(s string) []rule {
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			break
		}
		j := strings.Index(s[i+2:], "*/")
		if j < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + " " + s[i+2+j+2:]
	}
	var out []rule
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			return out
		}
		head := strings.TrimSpace(s[:i])
		depth, j := 1, i+1
		for ; j < len(s) && depth > 0; j++ {
			switch s[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
		}
		body := strings.TrimSuffix(s[i+1:j], "}")
		s = s[j:]
		if k := strings.LastIndexByte(head, ';'); k >= 0 { // "@import ...;" before the rule
			head = strings.TrimSpace(head[k+1:])
		}
		if strings.HasPrefix(head, "@") {
			continue
		}
		props := declarations(body)
		for _, sel := range strings.Split(head, ",") {
			sel = strings.TrimSpace(sel)
			if sel == "" || strings.ContainsAny(sel[1:], " .#>+~:[*") {
				continue
			}
			switch sel[0] {
			case '*':
				out = append(out, rule{'*', "", props})
			case '.', '#':
				out = append(out, rule{sel[0], sel[1:], props})
			default:
				out = append(out, rule{'t', sel, props})
			}
		}
	}
}

// inherit is st with an element's own properties.
func (st style) inherit(p map[string]string) style {
	if v := p["color"]; v != "" {
		if c, ok := parseColor(v, st.color); ok {
			st.color = c
		}
	}
	setPaint := func(to *paint, v string) {
		if v == "" || v == "inherit" {
			return
		}
		if ref, rest, ok := urlRef(v); ok {
			*to = paint{on: true, ref: ref}
			to.color, _ = parseColor(rest, st.color) // clear without a fallback
			return
		}
		if v == "none" {
			*to = paint{}
		} else if c, ok := parseColor(v, st.color); ok {
			*to = paint{on: true, color: c}
		}
	}
	setPaint(&st.fill, p["fill"])
	setPaint(&st.stroke, p["stroke"])
	part := func(to *float64, v string) {
		if f, ok := fraction(v); ok {
			*to = f
		}
	}
	part(&st.fillOpacity, p["fill-opacity"])
	part(&st.strokeOpacity, p["stroke-opacity"])
	if v := p["font-size"]; v != "" {
		if f, ok := length(v, st.fontSize, st.fontSize); ok {
			st.fontSize = f
		}
	}
	if f, ok := length(p["stroke-width"], 0, st.fontSize); ok && f >= 0 {
		st.strokeWidth = f
	}
	if f, ok := length(p["stroke-miterlimit"], 0, 0); ok && f >= 1 {
		st.miter = f
	}
	word := func(to *string, v string) {
		if v != "" && v != "inherit" {
			*to = v
		}
	}
	word(&st.cap, p["stroke-linecap"])
	word(&st.join, p["stroke-linejoin"])
	word(&st.anchor, p["text-anchor"])
	yes := func(to *bool, v, on string) {
		if v != "" && v != "inherit" {
			*to = v == on
		}
	}
	yes(&st.evenOdd, p["fill-rule"], "evenodd")
	yes(&st.clipEvenOdd, p["clip-rule"], "evenodd")
	if v := p["visibility"]; v != "" && v != "inherit" {
		st.hidden = v != "visible"
	}
	switch v := p["font-weight"]; v {
	case "", "inherit":
	case "bold", "bolder":
		st.bold = true
	default:
		f, _ := strconv.Atoi(v)
		st.bold = f >= 600
	}
	return st
}

// urlRef takes "url(#id) rest" apart.
func urlRef(v string) (id, rest string, ok bool) {
	if !strings.HasPrefix(v, "url(") {
		return "", "", false
	}
	in, rest, ok := strings.Cut(v[4:], ")")
	if !ok {
		return "", "", false
	}
	return strings.TrimPrefix(strings.Trim(in, " \"'"), "#"), strings.TrimSpace(rest), true
}

func fraction(v string) (float64, bool) {
	if v == "" {
		return 0, false
	}
	k := 1.0
	if strings.HasSuffix(v, "%") {
		v, k = strings.TrimSuffix(v, "%"), 0.01
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	return min(max(f*k, 0), 1), true
}

var units = map[string]float64{"": 1, "px": 1, "pt": 4.0 / 3, "pc": 16, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4}

// length reads a length; whole is what 100% stands for.
func length(v string, whole, em float64) (float64, bool) {
	n := numbers{s: v}
	f, ok := n.next()
	if !ok || math.Abs(f) > 1e9 {
		return 0, false
	}
	switch unit := strings.TrimSpace(v[n.i:]); unit {
	case "%":
		return f / 100 * whole, whole > 0
	case "em":
		return f * em, true
	case "ex":
		return f * em / 2, true
	default:
		k, ok := units[unit]
		return f * k, ok
	}
}

func parseColor(v string, current color.NRGBA) (color.NRGBA, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	switch {
	case v == "currentcolor":
		return current, true
	case v == "transparent":
		return color.NRGBA{}, true
	case strings.HasPrefix(v, "#"):
		h := v[1:]
		if len(h) == 3 || len(h) == 4 {
			var b strings.Builder
			for i := range len(h) {
				b.WriteByte(h[i])
				b.WriteByte(h[i])
			}
			h = b.String()
		}
		if len(h) == 6 {
			h += "ff"
		}
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil || len(h) != 8 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{uint8(n >> 24), uint8(n >> 16), uint8(n >> 8), uint8(n)}, true
	case strings.HasPrefix(v, "rgb"):
		_, in, _ := strings.Cut(strings.TrimSuffix(v, ")"), "(")
		f := strings.FieldsFunc(in, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(f) != 3 && len(f) != 4 {
			return color.NRGBA{}, false
		}
		out := [4]uint8{3: 255}
		for i, s := range f {
			x, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
			if err != nil {
				return color.NRGBA{}, false
			}
			if strings.HasSuffix(s, "%") {
				x *= 2.55
			} else if i == 3 {
				x *= 255
			}
			out[i] = uint8(min(max(x, 0), 255) + 0.5)
		}
		return color.NRGBA{out[0], out[1], out[2], out[3]}, true
	case strings.HasPrefix(v, "oklch("):
		return oklch(v[6:])
	}
	if c, ok := colornames.Map[v]; ok {
		return color.NRGBA(c), true // all solid
	}
	return color.NRGBA{}, false
}

// oklch reads CSS's oklch(lightness chroma hue / alpha), as Trakt's logo has it.
func oklch(in string) (color.NRGBA, bool) {
	f := strings.FieldsFunc(strings.TrimSuffix(in, ")"), func(r rune) bool { return r == ' ' || r == '/' })
	if len(f) != 3 && len(f) != 4 {
		return color.NRGBA{}, false
	}
	v := [4]float64{3: 1}
	for i, s := range f {
		x, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(s, "deg"), "%"), 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return color.NRGBA{}, false
		}
		if strings.HasSuffix(s, "%") {
			if x /= 100; i == 1 {
				x *= 0.4
			}
		}
		v[i] = x
	}
	sin, cos := math.Sincos(v[2] * math.Pi / 180)
	a, b := v[1]*cos, v[1]*sin
	l := math.Pow(v[0]+0.3963377774*a+0.2158037573*b, 3)
	m := math.Pow(v[0]-0.1055613458*a-0.0638541728*b, 3)
	s := math.Pow(v[0]-0.0894841775*a-1.2914855480*b, 3)
	part := func(x float64) uint8 { // linear light to sRGB
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		return uint8(min(max(x, 0), 1)*255 + 0.5)
	}
	return color.NRGBA{
		part(4.0767416621*l - 3.3077115913*m + 0.2309699292*s),
		part(-1.2684380046*l + 2.6097574011*m - 0.3413193965*s),
		part(-0.0041960863*l - 0.7034186147*m + 1.7076147010*s),
		uint8(min(max(v[3], 0), 1)*255 + 0.5),
	}, true
}

func parseTransform(v string) matrix {
	m := identity
	for v != "" {
		name, rest, ok := strings.Cut(v, "(")
		if !ok {
			return m
		}
		in, next, ok := strings.Cut(rest, ")")
		if !ok {
			return m
		}
		v = next
		a := numberList(in)
		n := len(a)
		a = append(a, make([]float64, 6)...)
		switch t := strings.Trim(name, " ,\t\r\n"); {
		case t == "matrix" && n == 6:
			m = m.mul(matrix(a[:6]))
		case t == "translate" && n > 0:
			m = m.mul(matrix{1, 0, 0, 1, a[0], a[1]})
		case t == "scale" && n > 0:
			if n == 1 {
				a[1] = a[0]
			}
			m = m.mul(matrix{a[0], 0, 0, a[1], 0, 0})
		case t == "rotate" && n > 0:
			sin, cos := math.Sincos(a[0] * math.Pi / 180)
			m = m.mul(matrix{1, 0, 0, 1, a[1], a[2]}).mul(matrix{cos, sin, -sin, cos, 0, 0}).mul(matrix{1, 0, 0, 1, -a[1], -a[2]})
		case t == "skewX" && n > 0:
			m = m.mul(matrix{1, 0, math.Tan(a[0] * math.Pi / 180), 1, 0, 0})
		case t == "skewY" && n > 0:
			m = m.mul(matrix{1, math.Tan(a[0] * math.Pi / 180), 0, 1, 0, 0})
		}
	}
	return m
}

func (g *doc) spend(n int) error {
	if g.work += n; g.work > maxWork {
		return errTooMuch
	}
	return nil
}

// num is a length attribute; axis says what its percentages are of.
func (g *doc) num(n *node, name string, axis byte, st style, def float64) float64 {
	whole := math.Hypot(g.view[2], g.view[3]) / math.Sqrt2
	switch axis {
	case 'x':
		whole = g.view[2]
	case 'y':
		whole = g.view[3]
	}
	if f, ok := length(n.attr[name], whole, st.fontSize); ok {
		return f
	}
	return def
}

// draw draws an element and those inside it.
func (g *doc) draw(c *Canvas, n *node, m matrix, st style, depth int) error {
	switch n.tag {
	case "svg", "g", "a", "switch", "use", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "image", "text":
	default:
		return nil
	}
	if depth > maxDepth {
		return errTooMuch
	}
	p := g.props(n)
	if p["display"] == "none" {
		return nil
	}
	if err := g.spend(4096); err != nil {
		return err
	}
	st = st.inherit(p)
	if t := p["transform"]; t != "" && depth > 0 {
		m = m.mul(parseTransform(t))
	}
	opacity := 1.0
	if f, ok := fraction(p["opacity"]); ok {
		opacity = f
	}
	clip, _, _ := urlRef(p["clip-path"])
	mask, _, _ := urlRef(p["mask"])
	if opacity == 0 {
		return nil
	}
	if opacity == 1 && clip == "" && mask == "" {
		return g.paint(c, n, m, st, depth)
	}
	// Drawn on its own first, then laid down cut and see-through.
	if err := g.spend(c.W * c.H * 2); err != nil {
		return err
	}
	layer := NewCanvas(c.W, c.H)
	if err := g.paint(layer, n, m, st, depth); err != nil {
		return err
	}
	if cut := g.ids[clip]; cut != nil && cut.tag == "clipPath" {
		keep := make([]float32, c.W*c.H)
		if err := g.clip(keep, c.W, c.H, cut, g.units(n, cut, "clipPathUnits", m, st), depth+1); err != nil {
			return err
		}
		layer.keep(keep)
	}
	if cut := g.ids[mask]; cut != nil && cut.tag == "mask" {
		on := NewCanvas(c.W, c.H)
		plain := style{fill: paint{color: color.NRGBA{A: 255}, on: true}, fillOpacity: 1, strokeOpacity: 1, strokeWidth: 1, miter: 4, color: color.NRGBA{A: 255}, fontSize: 16}
		pm := g.props(cut)
		plain = plain.inherit(pm)
		for _, k := range cut.kids {
			if err := g.draw(on, k, g.units(n, cut, "maskContentUnits", m, st), plain, depth+1); err != nil {
				return err
			}
		}
		keep := make([]float32, c.W*c.H)
		for i := range keep {
			px := on.pix[i*4 : i*4+4]
			if keep[i] = 0.2125*px[0] + 0.7154*px[1] + 0.0721*px[2]; pm["mask-type"] == "alpha" {
				keep[i] = px[3]
			}
		}
		layer.keep(keep)
	}
	c.Draw(layer, opacity)
	return nil
}

// keep multiplies the canvas by a coverage.
func (c *Canvas) keep(k []float32) {
	for i, v := range k {
		for j := range 4 {
			c.pix[i*4+j] *= v
		}
	}
}

// units is the matrix for what a clip or mask holds: the element's own, or
// its bounding box when the clip says so.
func (g *doc) units(n, cut *node, attr string, m matrix, st style) matrix {
	if cut.attr[attr] != "objectBoundingBox" {
		return m
	}
	x0, y0, x1, y1 := g.outline(n, st).Bounds()
	if !(x1 > x0 && y1 > y0) {
		return m
	}
	return m.mul(matrix{x1 - x0, 0, 0, y1 - y0, x0, y0})
}

// outline is an element's shape in its own units, those inside it included.
func (g *doc) outline(n *node, st style) Shape {
	var out Shape
	var walk func(n *node, m matrix, depth int)
	walk = func(n *node, m matrix, depth int) {
		if depth > maxDepth || g.spend(4096) != nil {
			return
		}
		out = append(out, fillOf(g.lines(n, st, 1)).transform(m)...)
		for _, k := range n.kids {
			switch k.tag {
			case "g", "a", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon":
				walk(k, m.mul(parseTransform(g.props(k)["transform"])), depth+1)
			}
		}
	}
	walk(n, identity, 0)
	return out
}

// clip adds what a clip path's shapes cover to keep.
func (g *doc) clip(keep []float32, w, h int, cut *node, m matrix, depth int) error {
	if depth > maxDepth {
		return errTooMuch
	}
	p := g.props(cut)
	m = m.mul(parseTransform(p["transform"]))
	base := style{fontSize: 16}.inherit(p)
	var add func(n *node, m matrix, st style, depth int) error
	add = func(n *node, m matrix, st style, depth int) error {
		if depth > maxDepth {
			return errTooMuch
		}
		p := g.props(n)
		if p["display"] == "none" {
			return nil
		}
		st = st.inherit(p)
		m = m.mul(parseTransform(p["transform"]))
		if n.tag == "use" {
			if to := g.ids[strings.TrimPrefix(n.attr["href"], "#")]; to != nil && to.tag != "use" {
				return add(to, m.mul(matrix{1, 0, 0, 1, g.num(n, "x", 'x', st, 0), g.num(n, "y", 'y', st, 0)}), st, depth+1)
			}
			return nil
		}
		s := fillOf(g.lines(n, st, m.scale())).transform(m)
		if err := g.spend(w*h/4 + points(s)); err != nil {
			return err
		}
		cover(s, w, h, st.clipEvenOdd, func(y, x int, k float32) {
			i := y*w + x
			keep[i] += k * (1 - keep[i])
		})
		return nil
	}
	for _, k := range cut.kids {
		if err := add(k, m, base, depth+1); err != nil {
			return err
		}
	}
	// A clip path may be cut by another one.
	if ref, _, _ := urlRef(p["clip-path"]); g.ids[ref] != nil && g.ids[ref].tag == "clipPath" {
		if err := g.spend(w * h); err != nil {
			return err
		}
		more := make([]float32, w*h)
		if err := g.clip(more, w, h, g.ids[ref], m, depth+1); err != nil {
			return err
		}
		for i, v := range more {
			keep[i] *= v
		}
	}
	return nil
}

func points(s Shape) int {
	n := 0
	for _, p := range s {
		n += len(p)
	}
	return n * 16
}

// lines are the outlines of a shape element, in its own units; scale is how
// many pixels one of them has.
func (g *doc) lines(n *node, st style, scale float64) []line {
	num := func(name string, axis byte) float64 { return g.num(n, name, axis, st, 0) }
	closed := func(s Shape) []line {
		out := make([]line, len(s))
		for i, p := range s {
			out[i] = line{p, true}
		}
		return out
	}
	switch n.tag {
	case "path":
		return parsePath(n.attr["d"], scale)
	case "rect":
		w, h := num("width", 'x'), num("height", 'y')
		if w <= 0 || h <= 0 {
			return nil
		}
		rx, ry := g.num(n, "rx", 'x', st, -1), g.num(n, "ry", 'y', st, -1)
		if rx < 0 {
			rx = ry
		}
		if ry < 0 {
			ry = rx
		}
		return closed(roundRect(num("x", 'x'), num("y", 'y'), w, h, rx, ry, scale))
	case "circle":
		if r := num("r", 'd'); r > 0 {
			return closed(ellipse(num("cx", 'x'), num("cy", 'y'), r, r, scale))
		}
	case "ellipse":
		if rx, ry := num("rx", 'x'), num("ry", 'y'); rx > 0 && ry > 0 {
			return closed(ellipse(num("cx", 'x'), num("cy", 'y'), rx, ry, scale))
		}
	case "line":
		return []line{{pts: []Point{{num("x1", 'x'), num("y1", 'y')}, {num("x2", 'x'), num("y2", 'y')}}}}
	case "polyline", "polygon":
		v := numberList(n.attr["points"])
		var pts []Point
		for i := 0; i+1 < len(v); i += 2 {
			pts = append(pts, Point{v[i], v[i+1]})
		}
		if len(pts) > 1 {
			return []line{{pts, n.tag == "polygon"}}
		}
	}
	return nil
}

// paint draws an element itself, its clip and opacity aside.
func (g *doc) paint(c *Canvas, n *node, m matrix, st style, depth int) error {
	switch n.tag {
	case "svg", "g", "a", "switch":
		if n.tag == "svg" && depth > 0 {
			m = g.nested(n, n, m, st)
		}
		for _, k := range n.kids {
			if err := g.draw(c, k, m, st, depth+1); err != nil {
				return err
			}
		}
		return nil
	case "use":
		to := g.ids[strings.TrimPrefix(n.attr["href"], "#")]
		if to == nil {
			return nil
		}
		m = m.mul(matrix{1, 0, 0, 1, g.num(n, "x", 'x', st, 0), g.num(n, "y", 'y', st, 0)})
		if to.tag != "symbol" {
			return g.draw(c, to, m, st, depth+1)
		}
		st = st.inherit(g.props(to))
		m = g.nested(to, n, m, st)
		for _, k := range to.kids {
			if err := g.draw(c, k, m, st, depth+1); err != nil {
				return err
			}
		}
		return nil
	case "image":
		return g.image(c, n, m, st)
	case "text":
		return g.words(c, n, m, st)
	}
	if st.hidden {
		return nil
	}
	lines := g.lines(n, st, m.scale())
	if len(lines) == 0 {
		return nil
	}
	shape := fillOf(lines)
	if err := g.fill(c, shape, shape, m, st.fill, st.fillOpacity, st.evenOdd); err != nil {
		return err
	}
	if !st.stroke.on || st.strokeWidth == 0 {
		return nil
	}
	if g.props(n)["vector-effect"] == "non-scaling-stroke" {
		// Its width is the screen's, whatever the drawing's size.
		on := make([]line, len(lines))
		for i, l := range lines {
			on[i] = line{Shape{l.pts}.transform(m)[0], l.closed}
		}
		back, ok := m.invert()
		if !ok {
			return nil
		}
		pen := strokeOf(on, st.strokeWidth*g.density, st.cap, st.join, st.miter, 1).transform(back)
		return g.fill(c, pen, shape, m, st.stroke, st.strokeOpacity, false)
	}
	return g.fill(c, strokeOf(lines, st.strokeWidth, st.cap, st.join, st.miter, m.scale()), shape, m, st.stroke, st.strokeOpacity, false)
}

// nested places what an inner svg or a symbol holds; at has its place and size.
func (g *doc) nested(n, at *node, m matrix, st style) matrix {
	x, y := 0.0, 0.0
	if n == at {
		x, y = g.num(at, "x", 'x', st, 0), g.num(at, "y", 'y', st, 0)
	}
	v := numberList(n.attr["viewBox"])
	if len(v) != 4 || !(v[2] > 0 && v[3] > 0) {
		return m.mul(matrix{1, 0, 0, 1, x, y})
	}
	size := func(name string, axis byte, whole float64) float64 {
		return g.num(at, name, axis, st, g.num(n, name, axis, st, whole))
	}
	return m.mul(fit([4]float64(v), x, y, size("width", 'x', g.view[2]), size("height", 'y', g.view[3]), n.attr["preserveAspectRatio"]))
}

// fill paints a shape (in the element's units) with a colour or gradient; box
// is what the gradient's bounding box is taken from.
func (g *doc) fill(c *Canvas, s, box Shape, m matrix, p paint, opacity float64, evenOdd bool) error {
	if !p.on || len(s) == 0 || opacity == 0 {
		return nil
	}
	s = s.transform(m)
	if err := g.spend(points(s) + c.W*c.H/8); err != nil {
		return err
	}
	var with painter = premultiplied(p.color, opacity)
	if p.ref != "" {
		if gr := g.gradient(p.ref, box, m, opacity); gr != nil {
			with = gr
		}
	} else if p.color.A == 0 {
		return nil
	}
	c.fill(s, evenOdd, with)
	return nil
}

// gradient colours pixels: 256 steps along a line or out of a circle.
type gradient struct {
	steps      [256][4]float32
	back       matrix // from pixels to the gradient's units
	radial     bool
	a, b       Point // a line's ends; or the focus and the centre
	r          float64
	spread     string
	along, sum float64
}

func (g *doc) gradient(ref string, box Shape, m matrix, opacity float64) painter {
	// A gradient takes what it doesn't say itself from the one it links to.
	var chain []*node
	for n := g.ids[ref]; n != nil && len(chain) < 8; n = g.ids[strings.TrimPrefix(n.attr["href"], "#")] {
		if n.tag != "linearGradient" && n.tag != "radialGradient" {
			break
		}
		chain = append(chain, n)
	}
	if len(chain) == 0 {
		return nil
	}
	attr := func(name string) string {
		for _, n := range chain {
			if v := n.attr[name]; v != "" {
				return v
			}
		}
		return ""
	}
	type stop struct {
		at float64
		c  color.NRGBA
	}
	var stops []stop
	for _, n := range chain {
		for _, k := range n.kids {
			if k.tag != "stop" {
				continue
			}
			p := g.props(k)
			at, _ := fraction(p["offset"])
			c, ok := parseColor(p["stop-color"], color.NRGBA{A: 255})
			if !ok {
				c = color.NRGBA{A: 255}
			}
			if o, ok := fraction(p["stop-opacity"]); ok {
				c.A = uint8(float64(c.A)*o + 0.5)
			}
			if len(stops) > 0 {
				at = max(at, stops[len(stops)-1].at)
			}
			stops = append(stops, stop{at, c})
		}
		if len(stops) > 0 {
			break
		}
	}
	if len(stops) == 0 {
		return solid{}
	}
	if len(stops) == 1 {
		return premultiplied(stops[0].c, opacity)
	}
	out := &gradient{spread: attr("spreadMethod"), radial: chain[0].tag == "radialGradient"}
	for i, s := 0, 0; i < len(out.steps); i++ {
		t := float64(i) / float64(len(out.steps)-1)
		for s < len(stops)-1 && stops[s+1].at < t {
			s++
		}
		a, b := stops[s], stops[min(s+1, len(stops)-1)]
		k := 0.0
		if b.at > a.at {
			k = min(max((t-a.at)/(b.at-a.at), 0), 1)
		} else if t >= b.at {
			k = 1
		}
		mix := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*k + 0.5) }
		out.steps[i] = premultiplied(color.NRGBA{mix(a.c.R, b.c.R), mix(a.c.G, b.c.G), mix(a.c.B, b.c.B), mix(a.c.A, b.c.A)}, opacity)
	}
	last := premultiplied(stops[len(stops)-1].c, opacity)

	boxed := attr("gradientUnits") != "userSpaceOnUse"
	num := func(name, def string, axis byte) float64 {
		v := attr(name)
		if v == "" {
			v = def
		}
		whole := 1.0
		if !boxed {
			whole = g.num(&node{attr: map[string]string{"v": "100%"}}, "v", axis, style{}, 1)
		}
		f, _ := length(v, whole, 16)
		return f
	}
	if boxed {
		x0, y0, x1, y1 := box.Bounds()
		if !(x1 > x0 && y1 > y0) {
			return last
		}
		m = m.mul(matrix{x1 - x0, 0, 0, y1 - y0, x0, y0})
	}
	m = m.mul(parseTransform(attr("gradientTransform")))
	var ok bool
	if out.back, ok = m.invert(); !ok {
		return last
	}
	if out.radial {
		out.b = Point{num("cx", "50%", 'x'), num("cy", "50%", 'y')}
		out.r = num("r", "50%", 'd')
		out.a = out.b
		if attr("fx") != "" {
			out.a.X = num("fx", "", 'x')
		}
		if attr("fy") != "" {
			out.a.Y = num("fy", "", 'y')
		}
		if out.r <= 0 {
			return last
		}
		if d := dist(out.a, out.b); d > out.r*0.999 { // the focus stays inside the circle
			k := out.r * 0.999 / d
			out.a = Point{out.b.X + (out.a.X-out.b.X)*k, out.b.Y + (out.a.Y-out.b.Y)*k}
		}
		return out
	}
	out.a = Point{num("x1", "0%", 'x'), num("y1", "0%", 'y')}
	out.b = Point{num("x2", "100%", 'x'), num("y2", "0%", 'y')}
	if out.sum = (out.b.X-out.a.X)*(out.b.X-out.a.X) + (out.b.Y-out.a.Y)*(out.b.Y-out.a.Y); out.sum == 0 {
		return last
	}
	return out
}

func (g *gradient) at(x, y int) [4]float32 {
	p := g.back.apply(Point{float64(x) + 0.5, float64(y) + 0.5})
	var t float64
	dx, dy := p.X-g.a.X, p.Y-g.a.Y
	if g.radial {
		// How far out p is, from the focus to the circle's edge.
		ex, ey := g.a.X-g.b.X, g.a.Y-g.b.Y
		a := dx*dx + dy*dy
		if a > 0 {
			b, c := dx*ex+dy*ey, ex*ex+ey*ey-g.r*g.r
			t = a / (-b + math.Sqrt(math.Max(0, b*b-a*c)))
		}
	} else {
		t = (dx*(g.b.X-g.a.X) + dy*(g.b.Y-g.a.Y)) / g.sum
	}
	switch g.spread {
	case "repeat":
		t -= math.Floor(t)
	case "reflect":
		if t = math.Mod(math.Abs(t), 2); t > 1 {
			t = 2 - t
		}
	}
	return g.steps[int(min(max(t, 0), 1)*float64(len(g.steps)-1)+0.5)]
}

// image draws a picture that is inside the drawing itself. Others aren't loaded.
func (g *doc) image(c *Canvas, n *node, m matrix, st style) error {
	head, data, ok := strings.Cut(n.attr["href"], ",")
	if !ok || st.hidden || !strings.HasPrefix(head, "data:image/") || !strings.HasSuffix(head, ";base64") {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, data))
	if err != nil {
		return nil
	}
	var img image.Image
	size, read := png.DecodeConfig, png.Decode
	if bytes.HasPrefix(b, []byte{0xff, 0xd8}) {
		size, read = jpeg.DecodeConfig, jpeg.Decode
	}
	cfg, err := size(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil
	}
	if cfg.Width > maxSide || cfg.Height > maxSide || g.spend(cfg.Width*cfg.Height) != nil {
		return errTooMuch
	}
	if img, err = read(bytes.NewReader(b)); err != nil {
		return nil
	}
	w, h := float64(cfg.Width), float64(cfg.Height)
	bw, bh := g.num(n, "width", 'x', st, w), g.num(n, "height", 'y', st, h)
	if bw <= 0 || bh <= 0 {
		return nil
	}
	at := fit([4]float64{0, 0, w, h}, g.num(n, "x", 'x', st, 0), g.num(n, "y", 'y', st, 0), bw, bh, n.attr["preserveAspectRatio"])
	c.drawImage(img, m.mul(at), 1)
	return nil
}

// words draws plain text: lines placed by x and y, moved by dx and dy, in
// Inter whatever font the drawing names.
func (g *doc) words(c *Canvas, n *node, m matrix, st style) error {
	type piece struct {
		s     Shape
		style style
	}
	var chunk []piece
	var at Point // where the next letter goes
	from := 0.0  // where the chunk started
	anchor := st.anchor
	flush := func() error {
		move := 0.0
		switch width := at.X - from; anchor {
		case "middle":
			move = -width / 2
		case "end":
			move = -width
		}
		for _, p := range chunk {
			s := p.s.transform(matrix{1, 0, 0, 1, move, 0})
			if err := g.fill(c, s, s, m, p.style.fill, p.style.fillOpacity, false); err != nil {
				return err
			}
		}
		chunk = nil
		return nil
	}
	var walk func(n *node, st style, depth int) error
	walk = func(n *node, st style, depth int) error {
		if depth > maxDepth {
			return errTooMuch
		}
		x, xok := length(n.attr["x"], g.view[2], st.fontSize)
		y, yok := length(n.attr["y"], g.view[3], st.fontSize)
		if !xok && n.attr["x"] != "" { // a list: its first
			if v := numberList(n.attr["x"]); len(v) > 0 {
				x, xok = v[0], true
			}
		}
		if xok || yok {
			if err := flush(); err != nil {
				return err
			}
			if xok {
				at.X = x
			}
			if yok {
				at.Y = y
			}
			from, anchor = at.X, st.anchor
		}
		at.X += g.num(n, "dx", 'x', st, 0)
		at.Y += g.num(n, "dy", 'y', st, 0)
		squeeze := 1.0
		if want := g.num(n, "textLength", 'x', st, 0); want > 0 {
			if _, w := Text(strings.TrimSpace(n.content()), 0, 0, st.fontSize, st.bold); w > 0 {
				squeeze = want / w
			}
		}
		for i, k := range n.kids {
			if k.tag != "" {
				if p := g.props(k); k.tag == "tspan" && p["display"] != "none" {
					if err := walk(k, st.inherit(p), depth+1); err != nil {
						return err
					}
				}
				continue
			}
			s := strings.Join(strings.Fields(k.text), " ")
			if s == "" {
				continue
			}
			if i > 0 && strings.TrimLeft(k.text, " \t\r\n") != k.text {
				s = " " + s
			}
			if i < len(n.kids)-1 && strings.TrimRight(k.text, " \t\r\n") != k.text {
				s += " "
			}
			shape, w := Text(s, 0, 0, st.fontSize, st.bold)
			if !st.hidden {
				chunk = append(chunk, piece{shape.transform(matrix{squeeze, 0, 0, 1, at.X, at.Y}), st})
			}
			at.X += w * squeeze
		}
		return nil
	}
	if err := walk(n, st, 0); err != nil {
		return err
	}
	return flush()
}
