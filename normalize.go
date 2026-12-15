package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // register decoders for image.Decode
	_ "image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Silo draws every image badge at one fixed height (scaled by the badge
// size setting) with the width following the image. Packs leave different
// amounts of empty border around their artwork, so the same height shows
// badges that look larger or smaller. normalizeBadge trims that border and
// scales every badge to the same height, so the artwork always fills it.
const (
	standardHeight = 150 // px; Silo stores images within 600x300
	maxStoredWidth = 600
	alphaThreshold = 8   // pixels at or below this alpha count as empty
	colorTolerance = 14  // per channel, for trimming a solid background
	maxTrimShare   = 0.9 // never trim away more than this share of a side
	marginShare    = 0.04 // the same thin transparent margin on every badge
)

// normalizeBadge returns a PNG of img trimmed to its visible content and
// scaled to standardHeight (narrower only when the badge is wider than
// Silo's 600px storage limit allows).
func normalizeBadge(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unreadable image: %w", err)
	}
	box := contentBounds(src)
	if box.Empty() {
		return nil, fmt.Errorf("the image is empty")
	}
	w, h := box.Dx(), box.Dy()
	margin := int(float64(standardHeight)*marginShare + 0.5)
	contentH := standardHeight - 2*margin
	contentW := int(float64(w)*float64(contentH)/float64(h) + 0.5)
	if contentW+2*margin > maxStoredWidth {
		contentW = maxStoredWidth - 2*margin
		contentH = int(float64(h)*float64(contentW)/float64(w) + 0.5)
	}
	if contentW < 1 {
		contentW = 1
	}
	if contentH < 1 {
		contentH = 1
	}
	dst := image.NewNRGBA(image.Rect(0, 0, contentW+2*margin, contentH+2*margin))
	target := image.Rect(margin, margin, margin+contentW, margin+contentH)
	draw.CatmullRom.Scale(dst, target, src, box, draw.Src, nil)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// contentBounds is the smallest rectangle holding the visible artwork: the
// non-transparent pixels, or for an opaque image, everything that differs
// from a solid border colour.
func contentBounds(img image.Image) image.Rectangle {
	b := img.Bounds()
	if box, found, opaque := alphaBounds(img); found && !opaque {
		return limitTrim(b, box)
	} else if !found {
		return image.Rectangle{}
	}
	// Fully opaque (JPEG, or a PNG with a painted background): trim rows and
	// columns that match the corner colour.
	bg := img.At(b.Min.X, b.Min.Y)
	differs := func(x, y int) bool { return !near(img.At(x, y), bg) }
	box := image.Rectangle{Min: b.Max, Max: b.Min}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if differs(x, y) {
				box = box.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if box.Empty() {
		return b // a single solid colour: keep it as is
	}
	return limitTrim(b, box)
}

// alphaBounds finds the non-transparent pixels. found is false for a fully
// transparent image; opaque is true when no pixel is transparent at all.
func alphaBounds(img image.Image) (box image.Rectangle, found, opaque bool) {
	b := img.Bounds()
	box = image.Rectangle{Min: b.Max, Max: b.Min}
	opaque = true
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a>>8 <= alphaThreshold {
				opaque = false
				continue
			}
			if a>>8 < 250 {
				opaque = false
			}
			if x < box.Min.X {
				box.Min.X = x
			}
			if y < box.Min.Y {
				box.Min.Y = y
			}
			if x+1 > box.Max.X {
				box.Max.X = x + 1
			}
			if y+1 > box.Max.Y {
				box.Max.Y = y + 1
			}
		}
	}
	return box, !box.Empty(), opaque
}

// limitTrim keeps a stray speck from collapsing the badge: when trimming
// would remove more than maxTrimShare of a side, that side is kept whole.
func limitTrim(full, box image.Rectangle) image.Rectangle {
	if float64(box.Dx()) < float64(full.Dx())*(1-maxTrimShare) {
		box.Min.X, box.Max.X = full.Min.X, full.Max.X
	}
	if float64(box.Dy()) < float64(full.Dy())*(1-maxTrimShare) {
		box.Min.Y, box.Max.Y = full.Min.Y, full.Max.Y
	}
	return box
}

func near(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	d := func(x, y uint32) bool {
		x, y = x>>8, y>>8
		if x > y {
			return x-y <= colorTolerance
		}
		return y-x <= colorTolerance
	}
	return d(ar, br) && d(ag, bg) && d(ab, bb) && d(aa, ba)
}
