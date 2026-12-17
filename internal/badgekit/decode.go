package badgekit

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif" // decoders for badge images (png, jpeg and webp: render.go)
)

// A small file can claim a huge picture (a "decompression bomb"): decoding
// it would take gigabytes of memory. Badge images are checked against these
// limits from their header, before they are decoded.
const (
	MaxImageSide   = 8192     // pixels, either way
	MaxImagePixels = 16 << 20 // pixels in all, about 64 MB decoded
)

// CheckImageSize says whether a picture of w × h pixels may be decoded.
func CheckImageSize(w, h int) error {
	if w <= 0 || h <= 0 || w > MaxImageSide || h > MaxImageSide || w*h > MaxImagePixels {
		return fmt.Errorf("the image is too large (%d × %d pixels; at most %d on a side and %d million in all)", w, h, MaxImageSide, MaxImagePixels>>20)
	}
	return nil
}

// DecodeImage decodes a badge image (the first frame of a GIF) after
// reading its size from its header and checking it.
func DecodeImage(data []byte) (image.Image, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	if err := CheckImageSize(cfg.Width, cfg.Height); err != nil {
		return nil, format, err
	}
	return image.Decode(bytes.NewReader(data))
}
