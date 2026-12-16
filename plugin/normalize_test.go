package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// badge draws a w x h solid block inside a canvas with the given border.
func badge(t *testing.T, w, h, border int, bg color.Color, asJPEG bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w+2*border, h+2*border))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.Set(x, y, bg)
		}
	}
	for y := border; y < border+h; y++ {
		for x := border; x < border+w; x++ {
			img.Set(x, y, color.NRGBA{200, 30, 30, 255})
		}
	}
	var buf bytes.Buffer
	var err error
	if asJPEG {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 100})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// filled returns the output size and whether the artwork touches every edge.
func filled(t *testing.T, data []byte) (int, int, bool) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	m := badgeMargin
	edge := func(x, y int) bool { _, _, _, a := img.At(x, y).RGBA(); return a>>8 > 128 }
	inside := edge(b.Dx()/2, m+1) && edge(b.Dx()/2, b.Dy()-m-2) && edge(m+1, b.Dy()/2) && edge(b.Dx()-m-2, b.Dy()/2)
	outside := !edge(b.Dx()/2, 0) && !edge(0, b.Dy()/2)
	return b.Dx(), b.Dy(), inside && outside
}

func TestNormalizeBadgeEvensOutBorders(t *testing.T) {
	transparent := color.NRGBA{0, 0, 0, 0}
	tight, err := normalizeBadge(badge(t, 300, 80, 0, transparent, false))
	if err != nil {
		t.Fatal(err)
	}
	padded, err := normalizeBadge(badge(t, 300, 80, 40, transparent, false))
	if err != nil {
		t.Fatal(err)
	}
	tw, th, tok := filled(t, tight)
	pw, ph, pok := filled(t, padded)
	if th != standardHeight || ph != standardHeight || tw != pw {
		t.Fatalf("sizes differ: tight %dx%d, padded %dx%d", tw, th, pw, ph)
	}
	if !tok || !pok {
		t.Fatal("artwork does not reach the edges after trimming")
	}
}

func TestNormalizeBadgeTrimsSolidBackground(t *testing.T) {
	out, err := normalizeBadge(badge(t, 200, 100, 30, color.White, true))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if h != standardHeight || w < 280 || w > 300 {
		t.Fatalf("got %dx%d, want about 288x150", w, h)
	}
}

func TestNormalizeBadgeCapsWidth(t *testing.T) {
	out, err := normalizeBadge(badge(t, 1000, 100, 0, color.Transparent, false))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	if img.Bounds().Dx() != maxStoredWidth || img.Bounds().Dy() < 60 || img.Bounds().Dy() > 72 {
		t.Fatalf("got %v", img.Bounds())
	}
}

// A small image that claims a huge size is refused before it is decoded,
// both when it is normalized and when a GIF is turned into a PNG.
func TestHugeImagesRefused(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	bomb := buf.Bytes()
	binary.BigEndian.PutUint32(bomb[16:], 50000)
	binary.BigEndian.PutUint32(bomb[20:], 50000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	if _, err := normalizeBadge(bomb); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("normalizeBadge: %v", err)
	}
	if _, err := measureImageScale(bomb); err == nil {
		t.Error("measureImageScale read a 50000 × 50000 image")
	}
	gif := []byte("GIF89a\x50\xc3\x50\xc3\x00\x00\x00;")
	if _, _, err := prepareImage(gif); err == nil {
		t.Error("prepareImage took a GIF that claims 50000 × 50000")
	}
}
