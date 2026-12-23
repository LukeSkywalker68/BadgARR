// Package titlelogo draws the picture BadgARR gives Silo's apps for a title's
// logo: the logo itself with rows of badges and scores below it, or beside it.
// A title without a logo has its name in type there (Name).
//
// The apps fit a logo into a box of their own (Layout), so the picture has
// that box's proportions: the more rows, the smaller the logo. Compose keeps
// the title readable: a tall logo gets fewer rows, or has them at its side.
package titlelogo

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
	"github.com/LukeSkywalker68/BadgARR/internal/svgpic"
)

// Pic is a picture to put on the logo: an SVG drawing, or pixels. In place of
// the logo itself it can be a name.
type Pic struct {
	svg    []byte
	img    image.Image
	name   *name
	aspect float64 // width over height

	// Ratio shows only the picture's left part, this many times as wide as
	// it is tall (0: all of it): an age mark without the ® beside it.
	Ratio float64
	// Plate puts a round white backing behind a black line drawing.
	Plate bool
}

// Open reads a picture: SVG, PNG, JPEG, WebP or GIF.
func Open(b []byte) (*Pic, error) {
	if img, _, err := badgekit.DecodeImage(b); err == nil {
		r := img.Bounds()
		return &Pic{img: img, aspect: float64(r.Dx()) / float64(r.Dy())}, nil
	} else if !errors.Is(err, image.ErrFormat) {
		return nil, err
	}
	w, h, err := svgpic.Size(b)
	if err != nil {
		return nil, err
	}
	return &Pic{svg: b, aspect: w / h}, nil
}

// maxIconSide is how tall a small picture is kept: enough for every layout.
const maxIconSide = 128

// OpenIcon reads a small picture and keeps it no larger than a row needs.
func OpenIcon(b []byte) (*Pic, error) {
	p, err := Open(b)
	if err != nil || p.img == nil || p.Blank() || p.img.Bounds().Dy() <= maxIconSide {
		return p, err
	}
	c := svgpic.NewCanvas(min(max(int(maxIconSide*p.aspect+0.5), 1), 8*maxIconSide), maxIconSide)
	c.DrawImage(p.img, 0, 0, float64(c.W), float64(c.H))
	p.img = c.Image()
	return p, nil
}

// Blank says whether this is BadgARR's invisible picture (2 by 120 pixels),
// which hides a value on posters.
func (p *Pic) Blank() bool {
	if p.img == nil {
		return false
	}
	b := p.img.Bounds()
	return b.Dx() <= 4 && b.Dy() >= b.Dx()*20
}

func (p *Pic) shown() float64 {
	if p.Ratio > 0 && p.Ratio < p.aspect {
		return p.Ratio
	}
	return p.aspect
}

// draw draws the picture h pixels tall on c.
func (p *Pic) draw(c *svgpic.Canvas, x, y, h, density float64) error {
	w := p.aspect * h
	if p.Plate {
		c.Fill(svgpic.RoundRect(x, y, p.shown()*h, h, h/2), color.NRGBA{255, 255, 255, 255})
	}
	img := p.img
	if img == nil {
		// Drawn at its own whole size in pixels, then put in place.
		drawn, err := svgpic.Draw(p.svg, max(int(w+0.5), 1), max(int(h+0.5), 1), density)
		if err != nil {
			return err
		}
		img = drawn.Image()
	}
	if s := p.shown(); s < p.aspect {
		b := img.Bounds()
		b.Max.X = b.Min.X + max(int(float64(b.Dy())*s+0.5), 1)
		part := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(part, part.Bounds(), img, b.Min, draw.Src)
		img, w = part, s*h
	}
	if p.img == nil {
		// To whole pixels, so that it stays sharp.
		b := img.Bounds()
		c.DrawImage(img, math.Round(x), math.Round(y), float64(b.Dx()), float64(b.Dy()))
		return nil
	}
	c.DrawImage(img, x, y, w, h)
	return nil
}

// Badge is one item of a row: a picture, words, or both.
type Badge struct {
	ID string // Compose gives back those it drew
	// Icon and its height, as a share of the row's (1 when 0).
	Icon *Pic
	Size float64
	// Name stands for an icon; Text is the score, or a chip's words; Note is
	// a small word after it.
	Name, Text, Note string
	// Box is the colour behind Text, as Metacritic's scores have it.
	Box color.NRGBA
	// Chip draws Text in a frame, with the icon of that name (chipIcons).
	Chip string
}

// Chip names.
const (
	ChipYear     = "year"
	ChipEpisodes = "episodes"
)

// Row is a row of badges, the most important first: those that don't fit are
// left out from the end. Gap is the space between two, as a share of the
// row's height. Last keeps the final badge (a studio's logo) and leaves out
// the ones before it instead. Spill puts what doesn't fit at the start of the
// next row; beside a logo, the last one's makes more rows while there is room.
// Neighbours with the same ID (a title's resolutions) are left out together,
// and stay instead of the Last one.
type Row struct {
	Badges []Badge
	Gap    float64
	Last   bool
	Spill  bool
}

// Layout is the space an app has for a title's logo.
type Layout struct {
	W, H    float64 // the space, in the app's units
	Density float64 // pixels to a unit
	Rows    int     // at most this many rows
	RowH    float64
	Space   float64 // between rows
	Left    bool    // lined up at the left, else in the middle
	Logo    float64 // how wide a logo must stay, else it is a tall one
	Name    float64 // the largest letters of a name in place of a logo
	// A tall logo has at most Beside rows, at its side. Where that is 0 it has
	// them below as well: at most Below, with only Close between them.
	Beside, Below int
	Close         float64
}

// The apps' layouts: phones and tablets, Macs, and TVs. A Mac gives a logo
// less space than a phone, so it has fewer rows, not smaller ones. Taller ones
// would leave out the last of the five main scores. Below a phone's tall logo
// are the facts and those five. A phone's page has the title over the middle
// of the artwork, so a name there is about as large as the app's own.
var (
	Phone = Layout{W: 337, H: 120, Density: 3, Rows: 3, RowH: 18, Space: 8, Logo: 100, Name: 34, Below: 2, Close: 6}
	Mac   = Layout{W: 320, H: 110, Density: 3, Rows: 2, RowH: 18, Space: 8, Left: true, Logo: 100, Name: 40, Beside: 3}
	TV    = Layout{W: 325, H: 80, Density: 4, Rows: 2, RowH: 14.5, Space: 6.5, Left: true, Logo: 88, Name: 32, Beside: 4}
)

var (
	white    = color.NRGBA{255, 255, 255, 255}
	soft     = color.NRGBA{212, 212, 216, 255}
	dark     = color.NRGBA{38, 38, 38, 255}
	chipFill = color.NRGBA{22, 27, 26, 255}
	chipLine = color.NRGBA{220, 230, 226, 107}
)

// chipIcons are the web player's (webplayer.js, CHIP_ICONS).
var chipIcons = map[string]*Pic{
	ChipYear:     mustIcon(`<rect x="3.5" y="5" width="17" height="15.5" rx="2.5"/><path d="M3.5 10h17M8 3v4M16 3v4"/>`),
	ChipEpisodes: mustIcon(`<rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M10 9.2v5.6l4.6-2.8z"/>`),
}

func mustIcon(shapes string) *Pic {
	p, err := Open([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="none" stroke="#8fd3b5" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</g></svg>`))
	if err != nil {
		panic(err)
	}
	return p
}

// Sizes, as shares of a row's height.
const (
	textSize  = 0.89
	noteSize  = 0.72
	boxSize   = 0.78
	chipSize  = 0.6
	iconGap   = 0.28
	maxAspect = 4.7 // a wider picture gets less tall
	minShrink = 0.86
)

// piece is a part of a badge with its place in the row, in row heights.
type piece struct {
	x, w float64
	draw func(c *svgpic.Canvas, x, y, h, density float64) error
}

// pieces lays a badge out: its parts and its width, in row heights.
func (b *Badge) pieces() ([]piece, float64) {
	var out []piece
	at := 0.0
	add := func(gap, w float64, draw func(c *svgpic.Canvas, x, y, h, density float64) error) {
		if len(out) > 0 {
			at += gap
		}
		out = append(out, piece{at, w, draw})
		at += w
	}
	words := func(gap float64, s string, size float64, bold bool, col color.NRGBA) {
		_, w := svgpic.Text(s, 0, 0, size, bold)
		add(gap, w, func(c *svgpic.Canvas, x, y, h, _ float64) error {
			shape, _ := svgpic.Text(s, x, y+h/2+size*h*svgpic.CapHeight/2, size*h, bold)
			c.Fill(shape, col)
			return nil
		})
	}
	if b.Chip != "" {
		const side = 0.36
		icon := chipIcons[b.Chip]
		_, w := svgpic.Text(b.Text, 0, 0, chipSize, true)
		tw := side + w + side
		if icon != nil {
			tw += 0.56 + 0.26
		}
		add(0, tw, func(c *svgpic.Canvas, x, y, h, density float64) error {
			line := 0.075 * h
			c.Fill(svgpic.RoundRect(x, y, tw*h, h, 0.22*h), chipFill)
			frame := svgpic.RoundRect(x, y, tw*h, h, 0.22*h)
			inner := svgpic.RoundRect(x+line, y+line, tw*h-2*line, h-2*line, 0.22*h-line)
			for _, p := range inner { // the other way round: a hole
				for i, j := 0, len(p)-1; i < j; i, j = i+1, j-1 {
					p[i], p[j] = p[j], p[i]
				}
			}
			c.Fill(append(frame, inner...), chipLine)
			tx := x + side*h
			if icon != nil {
				if err := icon.draw(c, tx, y+h*0.22, h*0.56, density); err != nil {
					return err
				}
				tx += (0.56 + 0.26) * h
			}
			shape, _ := svgpic.Text(b.Text, tx, y+h/2+chipSize*h*svgpic.CapHeight/2, chipSize*h, true)
			c.Fill(shape, white)
			return nil
		})
		return out, at
	}
	switch {
	case b.Icon != nil:
		size := b.Size
		if size == 0 {
			size = 1
		}
		size = min(size, maxAspect/b.Icon.shown())
		add(0, b.Icon.shown()*size, func(c *svgpic.Canvas, x, y, h, density float64) error {
			return b.Icon.draw(c, x, y+h*(1-size)/2, h*size, density)
		})
	case b.Name != "":
		words(0, b.Name, noteSize, true, soft)
	}
	switch {
	case b.Text == "":
	case b.Box.A > 0:
		const side = 0.24
		_, w := svgpic.Text(b.Text, 0, 0, boxSize, true)
		add(iconGap, w+2*side, func(c *svgpic.Canvas, x, y, h, _ float64) error {
			c.Fill(svgpic.RoundRect(x, y, (w+2*side)*h, h, 0.17*h), b.Box)
			shape, _ := svgpic.Text(b.Text, x+side*h, y+h/2+boxSize*h*svgpic.CapHeight/2, boxSize*h, true)
			c.Fill(shape, dark)
			return nil
		})
	default:
		words(iconGap, b.Text, textSize, true, white)
	}
	if b.Note != "" {
		words(iconGap, b.Note, noteSize, false, soft)
	}
	return out, at
}

// fitted is a row's badges that fit in width, laid out, its width and height.
type fitted struct {
	ids    []string
	rest   []Badge // what didn't fit
	pieces []piece
	w, h   float64
}

func (r Row) fit(width, h float64) fitted {
	list := append([]Badge(nil), r.Badges...)
	var rest []Badge
	for len(list) > 0 {
		out := fitted{h: h, rest: rest}
		at := 0.0
		for i := range list {
			ps, w := list[i].pieces()
			if len(ps) == 0 {
				continue
			}
			if len(out.pieces) > 0 {
				at += r.Gap
			}
			for _, p := range ps {
				p.x += at
				out.pieces = append(out.pieces, p)
			}
			at += w
			out.ids = append(out.ids, list[i].ID)
		}
		if at == 0 {
			return fitted{}
		}
		// A little too wide: a little smaller. More than that: one less.
		k := min(1, width/(at*h))
		if k >= minShrink || len(list) == 1 {
			out.h = h * k
			out.w = at * out.h
			return out
		}
		end := len(list) - 1 // the last to go
		if r.Last {
			end--
		}
		from := end // the first
		for from > 0 && list[from-1].ID == list[end].ID {
			from--
		}
		if r.Last && from < end {
			r.Last = false
			end = len(list) - 1
			from = end
		}
		rest = append(append([]Badge(nil), list[from:end+1]...), rest...)
		list = append(list[:from], list[end+1:]...)
	}
	return fitted{}
}

// fitRows are the first rows that fit in width, at most most. What a row with
// Spill has no room for goes on in the next one, also after the last.
func fitRows(rows []Row, width, h float64, most int) []fitted {
	var out []fitted
	var over []Badge
	for i := 0; len(out) < most && (i < len(rows) || len(over) > 0); i++ {
		r := rows[min(i, len(rows)-1)]
		if i >= len(rows) {
			r.Badges = nil
		}
		r.Badges = append(over, r.Badges...)
		f := r.fit(width, h)
		if over = nil; r.Spill {
			over = f.rest
		}
		if len(f.pieces) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// within is the largest size a picture has in w by h.
func within(aspect, w, h float64) (float64, float64) {
	if h*aspect > w {
		return w, w / aspect
	}
	return h * aspect, h
}

// Next to a tall logo: its largest share of the space's width, and the gap.
const (
	besideLogo = 0.42
	besideGap  = 14
)

// Compose draws the logo with the rows below it, as a PNG, and says which
// badges it drew. Below a tall logo there is less room, or it would get too
// small: it has fewer rows, or takes the whole height with the rows to its right.
// A name is set as large as the space allows, and never beside the rows.
func Compose(logo *Pic, rows []Row, l Layout) (data []byte, drawn []string, err error) {
	fits := fitRows(rows, l.W, l.RowH, min(l.Rows, len(rows)))
	if logo == nil || logo.name == nil && logo.aspect <= 0 || len(fits) == 0 {
		return nil, nil, errors.New("nothing to draw")
	}
	step := l.RowH + l.Space
	left := l.H - float64(len(fits))*step // for the logo
	var words typeset
	if logo.name != nil {
		if words, err = logo.name.fit(l, left); err != nil {
			return nil, nil, err
		}
		// A long name is small above three rows: two may make it larger.
		if len(fits) > 2 && words.size < easyName*l.H {
			if more, err := logo.name.fit(l, left+step); err == nil && more.size > words.size {
				words, left, fits = more, left+step, fits[:len(fits)-1]
			}
		}
	}
	lw, lh := within(logo.aspect, l.W, left)
	tall := len(fits) > 1 && lw < l.Logo && logo.name == nil
	beside := tall && l.Beside > 0
	switch {
	case logo.name != nil:
		lw, lh = words.w, words.h
	case beside:
		lw, lh = within(logo.aspect, besideLogo*l.W, l.H)
		fits = fitRows(rows, l.W-lw-besideGap, l.RowH, l.Beside)
	case tall:
		fits = fits[:min(l.Below, len(fits))]
		l.Space = l.Close
		step = l.RowH + l.Space
		left = l.H - float64(len(fits))*step
		lw, lh = within(logo.aspect, l.W, left)
	}
	wide := 0.0
	for _, f := range fits {
		wide = max(wide, f.w)
	}

	// The picture is as tall as the app's space, and as wide as what is in it.
	const edge = 2 // for the shadow
	width := max(lw, wide)
	if beside {
		width = lw + besideGap + wide
	}
	d := l.Density
	pw, ph := int(math.Ceil((width+2*edge)*d)), int(math.Round((l.H+2*edge)*d))
	place := func(w float64) float64 {
		if l.Left {
			return edge * d
		}
		return (float64(pw) - w*d) / 2
	}
	// The logo ends where its space does, right above the first row.
	logoX, logoY := place(lw), (edge+left-lh)*d
	y := edge + left + l.Space
	if beside { // each in the middle of the height
		logoX, logoY = edge*d, (edge+(l.H-lh)/2)*d
		y = edge + (l.H-float64(len(fits))*step+l.Space)/2
	}
	badges := svgpic.NewCanvas(pw, ph)
	for _, f := range fits {
		x, h := place(f.w), f.h*d
		if beside {
			x = (edge + lw + besideGap) * d
		}
		top := y*d + (l.RowH-f.h)*d/2
		for _, p := range f.pieces {
			if err := p.draw(badges, x+p.x*h, top, h, d); err != nil {
				return nil, nil, err
			}
		}
		drawn = append(drawn, f.ids...)
		y += step
	}
	if logo.name != nil { // with the badges' shadow
		words.draw(badges, logoX, logoY, d, l.Left)
	}
	page := svgpic.NewCanvas(pw, ph)
	page.Draw(badges.Shadow(2.4*d, int(0.7*d), 0.75), 1)
	page.Draw(badges, 1)
	if logo.name == nil {
		if err := logo.draw(page, logoX, logoY, lh*d, d); err != nil {
			return nil, nil, err
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, page.Image()); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), drawn, nil
}
