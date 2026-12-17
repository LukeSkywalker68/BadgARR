package badgekit

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

// bombPNG is a real 1 × 1 PNG whose header claims w × h pixels, as a
// "decompression bomb" does.
func bombPNG(w, h uint32) []byte {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:], w)
	binary.BigEndian.PutUint32(b[20:], h)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29])) // the IHDR chunk's checksum
	return b
}

func TestDecodeImageSize(t *testing.T) {
	if _, _, err := DecodeImage(bombPNG(1, 1)); err != nil {
		t.Fatalf("a 1 × 1 PNG: %v", err)
	}
	for _, s := range [][2]uint32{{50000, 50000}, {MaxImageSide + 1, 10}, {8000, 8000}} {
		if _, _, err := DecodeImage(bombPNG(s[0], s[1])); err == nil || !strings.Contains(err.Error(), "too large") {
			t.Errorf("%d × %d: %v", s[0], s[1], err)
		}
	}
	if _, err := RenderBadge(bombPNG(50000, 50000), nil, Look{}, 1); err == nil {
		t.Error("RenderBadge drew a 50000 × 50000 image")
	}
}
