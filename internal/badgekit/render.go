package badgekit

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // decoders for badge images
	"image/png"
	"math"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Badge art: every badge image goes to Silo at one standard size, so badges
// from different creators look alike next to each other. The baseline is
// the FR Glass pack, whose badges are a plate 309 px tall with the lettering
// about 58% of that height.
//
// A badge whose image carries its own plate (FR Glass, Xperience, …) is only
// scaled to the standard height. A bare logo on a transparent background
// (Kingsize and other Fusion packs, which expect the app to draw the plate)
// gets a plate drawn behind it: the pack's own colours (tagColor,
// borderColor, tagStyle), or a look the profile chooses. Silo itself draws
// nothing around a value image (card-overlays.md, "Uploaded images").

// Look is how BadgARR draws each badge image for Silo.
type Look struct {
	// Standard draws every badge at one size, with FR Glass proportions.
	Standard bool `json:"standard"`
	// Plate is drawn behind logos that have none: pack (the pack's own
	// colours), glass, black, white or none.
	Plate string `json:"plate,omitempty"`
	// Border is pack, none, subtle or strong.
	Border string `json:"border,omitempty"`
	// Shape is rounded, pill or square.
	Shape string `json:"shape,omitempty"`
}

// Plate is a badge's own plate in its pack (Nuvio's tag colours).
type Plate struct {
	Fill   string `json:"fill,omitempty"`   // tagColor, #RRGGBB or #AARRGGBB
	Border string `json:"border,omitempty"` // borderColor
	Style  string `json:"style,omitempty"`  // tagStyle: filled, bordered, filled and bordered
}

// LookChoices are the values each Look field takes.
var LookChoices = map[string][]string{
	"plate":  {"pack", "glass", "black", "white", "none"},
	"border": {"pack", "none", "subtle", "strong"},
	"shape":  {"rounded", "pill", "square"},
}

// Check reports a Look field with an unknown value.
func (l Look) Check() error {
	for field, v := range map[string]string{"plate": l.Plate, "border": l.Border, "shape": l.Shape} {
		if v == "" {
			continue
		}
		ok := false
		for _, c := range LookChoices[field] {
			ok = ok || c == v
		}
		if !ok {
			return fmt.Errorf("badge look: unknown %s %q", field, v)
		}
	}
	return nil
}

const (
	// ArtHeight is the height of every rendered badge, in pixels.
	ArtHeight = 160
	// logoShare is the logo's height in a drawn plate (FR Glass: ~58%).
	logoShare = 0.58
	// padShare is the space each side of the logo, in plate heights.
	padShare = 0.28
	// ownPlateCover: an image whose visible box is this full is a badge
	// with its own plate, not a bare logo.
	ownPlateCover = 0.80
)

// ParseColor reads #RGB, #RRGGBB or Nuvio's #AARRGGBB.
func ParseColor(s string) (color.NRGBA, bool) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return color.NRGBA{}, false
	}
	switch len(h) {
	case 6:
		return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}, true
	case 8:
		return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), uint8(v >> 24)}, true
	}
	return color.NRGBA{}, false
}

// RenderBadge draws one badge image the standard way and answers the PNG the
// plug-in uploads. scale (0.4 to 1, 0 means 1) shrinks the badge inside the
// same canvas height, for badge sizes below Silo's own minimum.
//
// Silo knows an image by its bytes and keeps 256. Packed any other way, the
// same badges would be new images to it: every synced profile would be
// uploaded again, next to the images it has. So the packing stays as it is.
func RenderBadge(data []byte, plate *Plate, look Look, scale float64) ([]byte, error) {
	return renderBadge(data, plate, look, scale, png.BestCompression)
}

// PreviewBadge draws the same picture for BadgARR's own pages, packed
// quickly: RenderBadge takes about twelve times as long, for a file a
// seventh smaller.
func PreviewBadge(data []byte, plate *Plate, look Look) ([]byte, error) {
	return renderBadge(data, plate, look, 1, png.BestSpeed)
}

func renderBadge(data []byte, plate *Plate, look Look, scale float64, packing png.CompressionLevel) ([]byte, error) {
	src, _, err := DecodeImage(data)
	if err != nil {
		return nil, fmt.Errorf("not a usable PNG, JPEG or WebP image: %w", err)
	}
	box, cover := visibleBox(src)
	if box.Empty() {
		return nil, errors.New("the image is empty")
	}
	if scale <= 0 || scale > 1 {
		scale = 1
	}
	var out *image.RGBA
	if cover >= ownPlateCover || look.Plate == "none" && look.Border != "strong" && look.Border != "subtle" {
		out = drawOwnPlate(src, box, cover >= ownPlateCover)
	} else {
		out = drawWithPlate(src, box, plate, look)
	}
	if scale < 1 {
		out = shrink(out, scale)
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: packing}).Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// visibleBox is the box of pixels that show, and how full of opaque pixels
// it is.
func visibleBox(img image.Image) (image.Rectangle, float64) {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a>>8 > 12 {
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX {
		return image.Rectangle{}, 0
	}
	box := image.Rect(minX, minY, maxX+1, maxY+1)
	opaque := 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a>>8 > 128 {
				opaque++
			}
		}
	}
	return box, float64(opaque) / float64(box.Dx()*box.Dy())
}

// scaledTo draws src's box at height h.
func scaledTo(src image.Image, box image.Rectangle, h int) *image.RGBA {
	w := max(1, int(math.Round(float64(box.Dx())*float64(h)/float64(box.Dy()))))
	if w > 8*h { // a very wide logo stays readable
		w = 8 * h
		h = max(1, int(math.Round(float64(box.Dy())*float64(w)/float64(box.Dx()))))
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, box, draw.Src, nil)
	return dst
}

// drawOwnPlate scales a badge that has its own plate to the standard
// height. A bare logo with no plate (look "none") is drawn at the size it
// would have inside a plate, on a transparent canvas of the same height.
func drawOwnPlate(src image.Image, box image.Rectangle, own bool) *image.RGBA {
	if own {
		art := scaledTo(src, box, ArtHeight)
		if art.Bounds().Dy() == ArtHeight {
			return art
		}
		// A very wide badge was narrowed to 8:1 and so came out shorter:
		// centre it on a canvas of the standard height, like the others.
		out := image.NewRGBA(image.Rect(0, 0, art.Bounds().Dx(), ArtHeight))
		at := image.Pt(0, (ArtHeight-art.Bounds().Dy())/2)
		draw.Draw(out, art.Bounds().Add(at), art, image.Point{}, draw.Over)
		return out
	}
	logo := scaledTo(src, box, int(math.Round(ArtHeight*logoShare)))
	pad := int(math.Round(ArtHeight * padShare / 2))
	out := image.NewRGBA(image.Rect(0, 0, logo.Bounds().Dx()+2*pad, ArtHeight))
	at := image.Pt(pad, (ArtHeight-logo.Bounds().Dy())/2)
	draw.Draw(out, logo.Bounds().Add(at), logo, image.Point{}, draw.Over)
	return out
}

// plateColors picks the fill and border of a drawn plate.
func plateColors(plate *Plate, look Look) (fill, border color.NRGBA, borderWidth float64) {
	var packFill, packBorder color.NRGBA
	packBordered := false
	if plate != nil {
		packFill, _ = ParseColor(plate.Fill)
		packBorder, _ = ParseColor(plate.Border)
		packBordered = strings.Contains(strings.ToLower(plate.Style), "border")
	}
	switch look.Plate {
	case "", "pack":
		fill = packFill
		if plate == nil || plate.Fill == "" {
			fill = color.NRGBA{18, 18, 26, 190} // no colours in the pack: dark glass
		}
	case "glass":
		fill = color.NRGBA{18, 18, 26, 190}
	case "black":
		fill = color.NRGBA{0, 0, 0, 255}
	case "white":
		fill = color.NRGBA{255, 255, 255, 255}
	}
	h := float64(ArtHeight)
	switch look.Border {
	case "", "pack":
		if packBordered && packBorder.A > 0 {
			border, borderWidth = packBorder, h*0.035
		} else if look.Plate == "glass" || (look.Plate == "" || look.Plate == "pack") && (plate == nil || plate.Fill == "") {
			border, borderWidth = color.NRGBA{255, 255, 255, 60}, h*0.02
		}
	case "subtle":
		border, borderWidth = color.NRGBA{255, 255, 255, 70}, h*0.02
		if packBorder.A > 0 && packBordered {
			border = color.NRGBA{packBorder.R, packBorder.G, packBorder.B, 140}
		}
	case "strong":
		border, borderWidth = color.NRGBA{255, 255, 255, 230}, h*0.05
		if packBorder.A > 0 && packBordered {
			border = packBorder
		}
	}
	return fill, border, borderWidth
}

// drawWithPlate puts a bare logo on a plate of the standard height.
func drawWithPlate(src image.Image, box image.Rectangle, plate *Plate, look Look) *image.RGBA {
	h := ArtHeight
	logo := scaledTo(src, box, int(math.Round(float64(h)*logoShare)))
	pad := int(math.Round(float64(h) * padShare))
	w := max(h, logo.Bounds().Dx()+2*pad)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	fill, border, bw := plateColors(plate, look)
	radius := float64(h) * 0.2
	switch look.Shape {
	case "pill":
		radius = float64(h) / 2
	case "square":
		radius = float64(h) * 0.06
	}
	paintPlate(out, fill, border, bw, radius)
	at := image.Pt((w-logo.Bounds().Dx())/2, (h-logo.Bounds().Dy())/2)
	draw.Draw(out, logo.Bounds().Add(at), logo, image.Point{}, draw.Over)
	return out
}

// roundedCover is how much of the pixel at (px, py) lies inside the rounded
// rectangle (x0, y0)-(x1, y1) of corner radius r: an analytic signed
// distance, one pixel of anti-aliasing.
func roundedCover(px, py, x0, y0, x1, y1, r float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hx, hy := (x1-x0)/2, (y1-y0)/2
	r = math.Min(r, math.Min(hx, hy))
	qx, qy := math.Abs(px-cx)-(hx-r), math.Abs(py-cy)-(hy-r)
	d := math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
	return math.Max(0, math.Min(1, 0.5-d))
}

// paintPlate fills the canvas with a rounded plate and its border ring.
func paintPlate(dst *image.RGBA, fill, border color.NRGBA, bw, radius float64) {
	b := dst.Bounds()
	W, H := float64(b.Dx()), float64(b.Dy())
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			outer := roundedCover(px, py, 0, 0, W, H, radius)
			if outer == 0 {
				continue
			}
			inner := outer
			if bw > 0 {
				inner = roundedCover(px, py, bw, bw, W-bw, H-bw, math.Max(0, radius-bw))
			}
			c := over(color.NRGBA{}, fill, inner)
			if bw > 0 {
				c = over(c, border, outer-inner)
			}
			dst.SetRGBA(x, y, premultiply(c))
		}
	}
}

// over lays src, at coverage k, over dst (both non-premultiplied).
func over(dst, src color.NRGBA, k float64) color.NRGBA {
	sa := float64(src.A) / 255 * k
	da := float64(dst.A) / 255
	oa := sa + da*(1-sa)
	if oa <= 0 {
		return color.NRGBA{}
	}
	mix := func(s, d uint8) uint8 {
		return uint8(math.Round((float64(s)*sa + float64(d)*da*(1-sa)) / oa))
	}
	return color.NRGBA{mix(src.R, dst.R), mix(src.G, dst.G), mix(src.B, dst.B), uint8(math.Round(oa * 255))}
}

func premultiply(c color.NRGBA) color.RGBA {
	r, g, b, a := c.RGBA()
	return color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
}

// shrink draws img smaller, centred in a canvas of the same height.
func shrink(img *image.RGBA, scale float64) *image.RGBA {
	b := img.Bounds()
	w, h := max(1, int(math.Round(float64(b.Dx())*scale))), max(1, int(math.Round(float64(b.Dy())*scale)))
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	at := image.Rect((b.Dx()-w)/2, (b.Dy()-h)/2, (b.Dx()-w)/2+w, (b.Dy()-h)/2+h)
	xdraw.CatmullRom.Scale(out, at, img, b, draw.Over, nil)
	return out
}
