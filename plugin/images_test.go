package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"testing"
)

func TestPrepareImage(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 4, 2), color.Palette{color.Transparent, color.White})
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	out, ext, err := prepareImage(gifBuf.Bytes())
	if err != nil || ext != ".png" {
		t.Fatalf("gif: ext %q err %v", ext, err)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Fatalf("gif was not converted to PNG: %v", err)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="5"><text>DV</text></svg>`)
	if _, _, err := prepareImage(svg); !errors.Is(err, errNeedsBrowserConversion) {
		t.Fatalf("svg: got %v", err)
	}

	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes())
	data, err := decodeDataURI(uri)
	if err != nil {
		t.Fatal(err)
	}
	if _, ext, err := prepareImage(data); err != nil || ext != ".png" {
		t.Fatalf("png data uri: ext %q err %v", ext, err)
	}

	if !isSVGURL("https://raw.githubusercontent.com/a/b/main/svg/video_dolby-vision.svg?v=6") || isSVGURL("https://x/y.png") {
		t.Fatal("isSVGURL")
	}
}
