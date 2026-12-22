package titlelogo

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"
)

func pic(t *testing.T, w, h int, c color.Color) *Pic {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		img.Set(i%w, i/w, c)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	p, err := Open(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

var (
	red  = color.RGBA{255, 0, 0, 255}
	blue = color.RGBA{0, 0, 255, 255}
)

func names(ids string) []Badge {
	var out []Badge
	for _, id := range strings.Fields(ids) {
		out = append(out, Badge{ID: id, Text: "100%"})
	}
	return out
}

func compose(t *testing.T, logo *Pic, l Layout, rows ...Row) (image.Image, []string) {
	t.Helper()
	b, ids, err := Compose(logo, rows, l)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img, ids
}

// box is where a colour is in a picture.
func box(img image.Image, c color.RGBA) image.Rectangle {
	var out image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r, g, bl, a := img.At(x, y).RGBA(); uint8(r>>8) == c.R && uint8(g>>8) == c.G && uint8(bl>>8) == c.B && uint8(a>>8) == c.A {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

func TestOpen(t *testing.T) {
	if p, err := Open([]byte(`<svg viewBox="0 0 40 10"/>`)); err != nil || p.aspect != 4 || p.Blank() {
		t.Errorf("an SVG: %+v, %v", p, err)
	}
	for _, bad := range []string{"", "hello", "<html></html>", "\x89PNG\r\n\x1a\nxx"} {
		if _, err := Open([]byte(bad)); err == nil {
			t.Errorf("%q opens", bad)
		}
	}
	if p := pic(t, 2, 120, color.Transparent); !p.Blank() {
		t.Error("BadgARR's invisible picture isn't blank")
	}
	if p := pic(t, 20, 120, red); p.Blank() {
		t.Error("a narrow picture is blank")
	}
	var big bytes.Buffer
	if err := png.Encode(&big, image.NewRGBA(image.Rect(0, 0, 900, 300))); err != nil {
		t.Fatal(err)
	}
	p, err := OpenIcon(big.Bytes())
	if err != nil || p.img.Bounds().Dy() != maxIconSide || p.img.Bounds().Dx() != 3*maxIconSide || p.aspect != 3 {
		t.Errorf("a large icon is kept as %v, %v", p.img.Bounds(), err)
	}
	if _, err := OpenIcon([]byte("no")); err == nil {
		t.Error("a bad icon opens")
	}
}

func TestCompose(t *testing.T) {
	logo := pic(t, 400, 100, red)
	rows := []Row{
		{Badges: []Badge{{ID: "year", Chip: ChipYear, Text: "2025"}, {ID: "age", Icon: pic(t, 60, 40, blue)}}, Gap: 0.4},
		{Badges: names("a b c"), Gap: 0.5},
		{Badges: []Badge{{ID: "d", Name: "Site", Text: "80", Box: color.NRGBA{0, 200, 0, 255}, Note: "Popular"}}},
	}
	// A phone: three rows in the middle below the logo.
	img, ids := compose(t, logo, Phone, rows...)
	if got := strings.Join(ids, " "); got != "year age a b c d" {
		t.Errorf("a phone shows %s", got)
	}
	b := img.Bounds()
	if b.Dy() != 372 || b.Dx() > 1023 {
		t.Errorf("a phone's picture is %v", b)
	}
	at := box(img, red)
	if left, right := at.Min.X, b.Dx()-at.Max.X; left-right > 3 || right-left > 3 || at.Dy() < 120 || at.Max.Y > 132 {
		t.Errorf("the logo is at %v of %v", at, b)
	}
	if mark := box(img, blue); mark.Dy() < 50 || mark.Dy() > 54 || mark.Min.Y < at.Max.Y {
		t.Errorf("the mark is at %v, the logo at %v", mark, at)
	}
	if green := box(img, color.RGBA{0, 200, 0, 255}); green.Empty() || green.Min.Y < box(img, blue).Max.Y {
		t.Errorf("the coloured score is at %v", green)
	}
	// A TV: two rows, all at the left.
	img, ids = compose(t, logo, TV, rows...)
	if got := strings.Join(ids, " "); got != "year age a b c" {
		t.Errorf("a TV shows %s", got)
	}
	if at := box(img, red); at.Min.X != 8 || img.Bounds().Dy() != 336 {
		t.Errorf("a TV's logo is at %v of %v", at, img.Bounds())
	}
}

func TestComposeTallLogos(t *testing.T) {
	rows := []Row{{Badges: names("a")}, {Badges: names("b")}, {Badges: names("c")}}
	for _, c := range []struct {
		w, h int
		want string
	}{{400, 100, "a b c"}, {200, 100, "a b"}, {100, 100, "a"}, {50, 100, "a"}, {4000, 100, "a b c"}} {
		img, ids := compose(t, pic(t, c.w, c.h, red), Phone, rows...)
		if got := strings.Join(ids, " "); got != c.want {
			t.Errorf("%dx%d: rows %s, want %s", c.w, c.h, got, c.want)
		}
		at := box(img, red)
		if got, want := float64(at.Dx())/float64(at.Dy()), float64(c.w)/float64(c.h); got < want*0.8 || got > want*1.25 {
			t.Errorf("%dx%d: the logo is drawn %v", c.w, c.h, at)
		}
	}
}

func TestComposeFits(t *testing.T) {
	logo := pic(t, 400, 100, red)
	many := names("a b c d e f g h i j")
	// Without room, the last ones go...
	img, ids := compose(t, logo, Phone, Row{Badges: many, Gap: 0.5})
	if len(ids) < 4 || len(ids) > 8 || ids[0] != "a" || img.Bounds().Dx() > 1023 {
		t.Errorf("one row: %v, %v wide", ids, img.Bounds().Dx())
	}
	// ...unless the last one stays...
	_, last := compose(t, logo, Phone, Row{Badges: many, Gap: 0.5, Last: true})
	if len(last) != len(ids) || last[0] != "a" || last[len(last)-1] != "j" {
		t.Errorf("with the last one kept: %v", last)
	}
	// ...or they go on in the next row, before its own.
	_, both := compose(t, logo, Phone, Row{Badges: many, Gap: 0.5, Spill: true}, Row{Badges: names("k"), Gap: 0.5})
	if got := strings.Join(both, ""); got != "abcdefghijk" {
		t.Errorf("in two rows: %v", both)
	}
	// A badge that is too wide on its own is drawn smaller.
	_, ids = compose(t, logo, Phone, Row{Badges: []Badge{{ID: "long", Text: strings.Repeat("W", 60)}}})
	if !slices.Equal(ids, []string{"long"}) {
		t.Errorf("a long one: %v", ids)
	}
	// A wide picture doesn't take the whole row.
	wide := Badge{ID: "wide", Icon: pic(t, 1200, 100, blue)}
	img, _ = compose(t, logo, Phone, Row{Badges: []Badge{wide}})
	if at := box(img, blue); at.Dx() > 270 || at.Dx() < 230 {
		t.Errorf("a wide picture is drawn %v", at)
	}
}

func TestComposeParts(t *testing.T) {
	logo := pic(t, 400, 100, red)
	half, err := Open([]byte(`<svg viewBox="0 0 20 10"><rect width="10" height="10" fill="#00f"/><rect x="10" width="10" height="10" fill="#0f0"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	half.Ratio = 1
	img, _ := compose(t, logo, Phone, Row{Badges: []Badge{{ID: "cut", Icon: half}}})
	if at := box(img, blue); at.Dx() < 52 || !box(img, color.RGBA{0, 255, 0, 255}).Empty() {
		t.Errorf("only the left part should show: %v", at)
	}
	line, err := Open([]byte(`<svg viewBox="0 0 10 10"><rect x="4" y="4" width="2" height="2"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	line.Plate = true
	img, _ = compose(t, logo, Phone, Row{Badges: []Badge{{ID: "plate", Icon: line}}})
	if at := box(img, color.RGBA{255, 255, 255, 255}); at.Dx() < 50 || at.Dx() > 56 {
		t.Errorf("the white backing: %v", at)
	}
	broken := &Pic{svg: []byte("<svg"), aspect: 1}
	for name, c := range map[string]struct {
		logo *Pic
		rows []Row
	}{
		"no logo":        {nil, []Row{{Badges: names("a")}}},
		"no rows":        {logo, nil},
		"empty badges":   {logo, []Row{{Badges: []Badge{{ID: "x"}}}, {}}},
		"a broken logo":  {broken, []Row{{Badges: names("a")}}},
		"a broken badge": {logo, []Row{{Badges: []Badge{{ID: "x", Icon: broken}}}}},
	} {
		if _, _, err := Compose(c.logo, c.rows, Phone); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func BenchmarkCompose(b *testing.B) {
	logo, _ := Open([]byte(`<svg viewBox="0 0 400 100"><rect width="400" height="100" fill="red"/></svg>`))
	for b.Loop() {
		if _, _, err := Compose(logo, []Row{{Badges: names("a b c")}, {Badges: names("d e f")}, {Badges: names("g h")}}, Phone); err != nil {
			b.Fatal(fmt.Sprint(err))
		}
	}
}
