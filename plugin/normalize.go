package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // register decoders for image.Decode
	_ "image/jpeg"
	"image/png"
	"math"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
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
	badgeMargin    = 6   // px; the same thin transparent margin on every badge (4% of 150)
)

// Image scale limits (badgekit.MinImageScale to MaxImageScale): 1 fills
// Silo's badge height; smaller values shrink the artwork inside it, for
// badge sizes below the 75% Silo itself allows.
const (
	minImageScale = badgekit.MinImageScale
	maxImageScale = badgekit.MaxImageScale
)

// normalizeBadge trims img to its visible content and scales it to fill
// standardHeight (narrower only when the badge is wider than Silo's 600px
// storage limit allows).
func normalizeBadge(data []byte) ([]byte, error) {
	return normalizeBadgeScaled(data, maxImageScale)
}

// normalizeBadgeScaled is normalizeBadge with the artwork drawn at scale of
// the full badge height, centred in a canvas of the standard height. Silo
// draws every image badge at one height, so a smaller scale shows a smaller
// badge.
func normalizeBadgeScaled(data []byte, scale float64) ([]byte, error) {
	if scale < minImageScale || scale > maxImageScale || math.IsNaN(scale) {
		return nil, fmt.Errorf("image scale %.2f is outside %.2f to %.2f", scale, minImageScale, maxImageScale)
	}
	src, _, err := badgekit.DecodeImage(data)
	if err != nil {
		return nil, fmt.Errorf("unreadable image: %w", err)
	}
	box := contentBounds(src)
	if box.Empty() {
		return nil, fmt.Errorf("the image is empty")
	}
	w, h := box.Dx(), box.Dy()
	margin := badgeMargin
	full := standardHeight - 2*margin
	contentH := int(float64(full)*scale + 0.5)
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
	canvasH := contentH + 2*margin
	if scale < maxImageScale {
		canvasH = standardHeight // keep the full height so Silo shrinks the artwork
	}
	top := (canvasH - contentH) / 2
	dst := image.NewNRGBA(image.Rect(0, 0, contentW+2*margin, canvasH))
	target := image.Rect(margin, top, margin+contentW, top+contentH)
	draw.CatmullRom.Scale(dst, target, src, box, draw.Src, nil)
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// measureImageScale reads back the scale a badge image was made with: its
// artwork height against the full height. Images Silo stored are WebP.
func measureImageScale(data []byte) (float64, error) {
	img, _, err := badgekit.DecodeImage(data)
	if err != nil {
		return 0, fmt.Errorf("unreadable image: %w", err)
	}
	box, found, _ := alphaBounds(img)
	if !found {
		return 0, fmt.Errorf("the image is empty")
	}
	// Two layouts. normalizeBadgeScaled leaves a badgeMargin of transparent
	// columns left and right and draws the artwork at scale of the height
	// inside the same margin top and bottom; a badge capped at Silo's
	// width is only as tall as its artwork plus that margin.
	// badgekit.RenderBadge has no margin: its artwork fills the height at
	// scale 1 and shrinks proportionally, centred, below.
	b := img.Bounds()
	left, right := box.Min.X-b.Min.X, b.Max.X-box.Max.X
	near := func(n int) bool { return n >= badgeMargin-2 && n <= badgeMargin+2 }
	full := float64(b.Dy())
	if near(left) && near(right) && b.Dy() <= standardHeight {
		full -= 2 * badgeMargin
	}
	scale := float64(box.Dy()) / full
	scale = float64(int(scale*20+0.5)) / 20 // to the nearest 5%
	if scale > maxImageScale {
		scale = maxImageScale
	}
	if scale < minImageScale {
		scale = minImageScale
	}
	return scale, nil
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
