package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// webPlayerJS is BadgARR's script for Silo's web player (webplayer/
// webplayer.js): Roger Ebert's icon on Silo's ratings row, the Reception
// look when it is chosen, and the poster badge images above a title's ratings.
//
//go:embed webplayer/webplayer.js
var webPlayerJS string

// Roger Ebert's icons, up from 3 stars of 4 and down below. Official: a
// solid gold thumb, in rogerebert.com's gold, on a black badge with a gold
// ring (its own outline thumb was too thin to see at icon size).
// Alternative: MDBList's thumbs up (mdblist.com/static/ratings/), and the
// same turned over. The website's Rating Icons page uses the same files.
var (
	//go:embed web/src/assets/ratings/rogerebert-up.svg
	ebertUp []byte
	//go:embed web/src/assets/ratings/rogerebert-down.svg
	ebertDown []byte
	//go:embed web/src/assets/ratings/rogerebert-mdblist-up.png
	ebertAltUp []byte
	//go:embed web/src/assets/ratings/rogerebert-mdblist-down.png
	ebertAltDown []byte
)

func dataURI(mime string, b []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// webPlayerCall runs the web player script with the saved settings. settings
// and onSilo are JavaScript expressions.
func webPlayerCall(ri RatingIcons, settings, onSilo string) string {
	look := "row"
	if ri.Look == "reception" {
		look = "reception"
	}
	opts, _ := json.Marshal(map[string]any{
		"look":        look,
		"titleBadges": ri.TitleBadges != "off",
		"icons": map[string]string{
			"rogerebert_up": dataURI("image/svg+xml", ebertUp), "rogerebert_down": dataURI("image/svg+xml", ebertDown),
			"rogerebert_mdblist_up": dataURI("image/png", ebertAltUp), "rogerebert_mdblist_down": dataURI("image/png", ebertAltDown),
		},
	})
	return "(" + strings.TrimSpace(webPlayerJS) + ")(" + settings + ", " + onSilo + ", " + string(opts) + ");\n"
}
