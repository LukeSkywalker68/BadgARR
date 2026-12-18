package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// webPlayerJS is BadgARR's script for Silo's web player (webplayer/
// webplayer.js): Roger Ebert's icon on Silo's ratings row, and the Reception
// look when it is chosen.
//
//go:embed webplayer/webplayer.js
var webPlayerJS string

// Roger Ebert's icons: MDBList's thumbs up (mdblist.com/static/ratings/), and
// the same turned over for a thumbs down. The website's Rating Icons page
// uses the same files.
var (
	//go:embed web/src/assets/ratings/rogerebert-up.png
	ebertUp []byte
	//go:embed web/src/assets/ratings/rogerebert-down.png
	ebertDown []byte
)

func pngURI(b []byte) string { return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b) }

// webPlayerCall runs the web player script with the saved settings. settings
// and onSilo are JavaScript expressions.
func webPlayerCall(ri RatingIcons, settings, onSilo string) string {
	look := "row"
	if ri.Look == "reception" {
		look = "reception"
	}
	opts, _ := json.Marshal(map[string]any{
		"look":  look,
		"icons": map[string]string{"rogerebert_up": pngURI(ebertUp), "rogerebert_down": pngURI(ebertDown)},
	})
	return "(" + strings.TrimSpace(webPlayerJS) + ")(" + settings + ", " + onSilo + ", " + string(opts) + ");\n"
}
