package badgekit

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// bareLogo is white lettering-like bars on transparency, with a margin.
func bareLogo() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := 20; y < 60; y++ {
		for x := 10; x < 110; x++ {
			if (x/10)%2 == 0 {
				img.Set(x, y, color.NRGBA{255, 255, 255, 255})
			}
		}
	}
	return img
}

// platedBadge is a full plate with lighter lettering, like FR Glass.
func platedBadge() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 400, 150))
	for y := 0; y < 150; y++ {
		for x := 0; x < 400; x++ {
			img.Set(x, y, color.NRGBA{30, 30, 40, 250})
		}
	}
	return img
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestRenderBadge(t *testing.T) {
	plate := &Plate{Fill: "#000000", Border: "#FFD500", Style: "bordered"}
	out, err := RenderBadge(pngOf(t, bareLogo()), plate, Look{Standard: true, Plate: "pack"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, out)
	if img.Bounds().Dy() != ArtHeight {
		t.Fatalf("height %d", img.Bounds().Dy())
	}
	// The plate fills the badge: an opaque black middle edge, a gold ring.
	if _, _, _, a := img.At(img.Bounds().Dx()/2, 3).RGBA(); a>>8 < 200 {
		t.Errorf("no plate at the top edge (alpha %d)", a>>8)
	}
	if r, g, b, _ := img.At(img.Bounds().Dx()/2, 1).RGBA(); r>>8 < 200 || g>>8 < 170 || b>>8 > 60 {
		t.Errorf("border not gold: %d %d %d", r>>8, g>>8, b>>8)
	}
	// The logo is FR Glass size: 58% of the height.
	box, _ := visibleBox(decode(t, mustRender(t, bareLogo(), nil, Look{Standard: true, Plate: "none"})))
	if h := box.Dy(); h < 88 || h > 98 {
		t.Errorf("logo height %d, want about %d", h, 93)
	}
	// A badge with its own plate is only scaled.
	own := decode(t, mustRender(t, platedBadge(), plate, Look{Standard: true, Plate: "pack"}))
	if own.Bounds().Dy() != ArtHeight || own.Bounds().Dx() < 420 || own.Bounds().Dx() > 430 {
		t.Errorf("own plate drawn as %v", own.Bounds())
	}
	if r, _, _, _ := own.At(200, 1).RGBA(); r>>8 > 60 {
		t.Errorf("own plate got a border")
	}
	// Smaller sizes keep the canvas.
	small := decode(t, mustRenderScale(t, bareLogo(), plate, Look{Standard: true}, 0.6))
	if small.Bounds().Dy() != ArtHeight {
		t.Errorf("scaled canvas %v", small.Bounds())
	}
	if _, _, _, a := small.At(small.Bounds().Dx()/2, 5).RGBA(); a != 0 {
		t.Errorf("scaled badge not shrunk inside the canvas")
	}
	// Write samples for a look by eye: BADGARR_RENDER_DIR=/tmp/x go test.
	if dir := os.Getenv("BADGARR_RENDER_DIR"); dir != "" {
		for name, file := range map[string]string{"ks4k": "ks-4k.png", "fr4k": "4k.png", "ksdv": "ks-dv.png"} {
			data, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil {
				continue
			}
			for _, lk := range []Look{{Standard: true, Plate: "pack"}, {Standard: true, Plate: "glass", Shape: "pill"}, {Standard: true, Plate: "none"}, {Standard: true, Plate: "black", Border: "strong", Shape: "square"}} {
				out, err := RenderBadge(data, plate, lk, 1)
				if err != nil {
					t.Fatal(err)
				}
				os.WriteFile(filepath.Join(dir, "out-"+name+"-"+lk.Plate+lk.Border+lk.Shape+".png"), out, 0o644)
			}
		}
	}
}

func mustRender(t *testing.T, img image.Image, p *Plate, l Look) []byte {
	return mustRenderScale(t, img, p, l, 1)
}

func mustRenderScale(t *testing.T, img image.Image, p *Plate, l Look, s float64) []byte {
	t.Helper()
	out, err := RenderBadge(pngOf(t, img), p, l, s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A preview is the same picture as the file the plug-in uploads, only packed
// quickly. That file stays packed as it is: Silo knows an image by its bytes
// and keeps 256, so another packing would upload every synced badge again.
func TestPreviewBadge(t *testing.T) {
	plate := &Plate{Fill: "#80000000", Border: "#FFD500", Style: "bordered"}
	look := Look{Standard: true, Plate: "pack", Shape: "pill"}
	for name, src := range map[string]image.Image{"bare logo": bareLogo(), "own plate": platedBadge()} {
		file := mustRender(t, src, plate, look)
		preview, err := PreviewBadge(pngOf(t, src), plate, look)
		if err != nil {
			t.Fatal(name, err)
		}
		drawn := decode(t, file)
		if !reflect.DeepEqual(drawn, decode(t, preview)) {
			t.Errorf("%s: the preview is another picture than the one Silo gets", name)
		}
		var again bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&again, drawn); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(file, again.Bytes()) {
			t.Errorf("%s: the file for Silo is no longer packed the same way", name)
		}
	}
	if _, err := PreviewBadge([]byte("no picture"), plate, look); err == nil {
		t.Error("a preview of something that is no picture")
	}
}

func TestParseColorAndLook(t *testing.T) {
	if c, ok := ParseColor("#20FFD500"); !ok || c != (color.NRGBA{0xFF, 0xD5, 0x00, 0x20}) {
		t.Errorf("#AARRGGBB: %v %v", c, ok)
	}
	if c, ok := ParseColor("#176BE8"); !ok || c.A != 255 || c.B != 0xE8 {
		t.Errorf("#RRGGBB: %v", c)
	}
	if _, ok := ParseColor("nope"); ok {
		t.Error("bad colour accepted")
	}
	if (Look{Plate: "neon"}).Check() == nil || (Look{Plate: "glass", Border: "strong", Shape: "pill"}).Check() != nil {
		t.Error("Look.Check")
	}
}

// A badge wider than 8:1 is narrowed to 8:1 but keeps the standard height,
// so it lines up with the other badges.
func TestVeryWideBadgeKeepsStandardHeight(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1000, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 1000; x++ {
			src.Set(x, y, color.NRGBA{200, 30, 30, 255})
		}
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(mustRender(t, src, nil, Look{})))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Height != ArtHeight || cfg.Width > 8*ArtHeight {
		t.Errorf("rendered %d×%d, want height %d and width at most %d", cfg.Width, cfg.Height, ArtHeight, 8*ArtHeight)
	}
}
