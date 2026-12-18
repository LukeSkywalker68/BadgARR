package badgekit

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
)

// Hidden values: Silo draws its text badge for a value without an image
// and has no setting to draw nothing instead. A profile that shows a badge
// only for the values it has images for ("Hide values without an image")
// gives the badge's other common values this image: a transparent strip
// so narrow that Silo draws nothing visible in its place.

// BlankName is the name the blank image takes in Silo's image library.
const BlankName = "hidden value"

// BlankPNG is the blank image: 2 by 120 transparent pixels.
var BlankPNG = func() []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 120))); err != nil {
		panic(err)
	}
	return b.Bytes()
}()

// BlankDataURI is BlankPNG as an address, for a Blank assignment's ImageURL.
var BlankDataURI = "data:image/png;base64," + base64.StdEncoding.EncodeToString(BlankPNG)

// HiddenValues are the assignments that hide the values of badge the
// profile has no image for: the library's most common first, while the
// badge has room (MaxValueImages). have names the values with an image.
func HiddenValues(badge string, lib []LibraryValue, have map[string]bool) []Assignment {
	room := MaxValueImages - len(have)
	var out []Assignment
	for _, v := range lib {
		if room <= 0 {
			break
		}
		if have[v.Key] || !ValidOpenKey(v.Key) {
			continue
		}
		out = append(out, Assignment{Target: badge + "|" + v.Key, Name: BlankName, ImageURL: BlankDataURI, Blank: true})
		room--
	}
	return out
}
