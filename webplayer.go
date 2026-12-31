package main

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// webPlayerJS is BadgARR's script for Silo's web player (webplayer/
// webplayer.js): Roger Ebert's icon on Silo's ratings row, the Reception
// look when it is chosen, and the title page badges: the poster badge images
// above a title's ratings, and the year, age rating and runtime as badges.
//
//go:embed webplayer/webplayer.js
var webPlayerJS string

// christmasJS puts lights, snow and red buttons on Silo's web player, and a
// Santa hat on Play, or New Year's gold and fireworks instead, between two days
// of the year (webplayer/christmas.js).
//
//go:embed webplayer/christmas.js
var christmasJS string

// newYearJS is New Year's welcome screen, which christmas.js shows.
//
//go:embed webplayer/newyear.js
var newYearJS string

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

// badgeSize is the title page badges' height in Silo's chip heights; 1 for
// settings saved before there was a choice.
func badgeSize(k float64) float64 {
	if k < 0.8 || k > 2 {
		return 1
	}
	return k
}

// chipSize is the year, age rating and runtime badges' height in Silo's chip
// heights: the badge row's when it was never set on its own.
func chipSize(ri RatingIcons) float64 {
	if ri.ChipSize < 0.8 || ri.ChipSize > 2 {
		return badgeSize(ri.BadgeSize)
	}
	return ri.ChipSize
}

// pageOnly are the badges the title pages show though they are off on
// posters (RatingIcons.PageOnly); never nil, so the script gets a list.
func pageOnly(ri RatingIcons) []string {
	out := []string{}
	for _, b := range ri.PageOnly {
		if b == "studio" || b == "network" {
			out = append(out, b)
		}
	}
	return out
}

// webPlayerCall runs the web player script with the saved settings. settings
// and onSilo are JavaScript expressions; marksBase is where the age rating
// marks' files are (ageMarks), and proxied says
// the page comes through BadgARR's Silo proxy, where the script can ask for
// the rank charts and a title's review pages.
func webPlayerCall(ri RatingIcons, settings, onSilo, marksBase string, proxied bool) string {
	look := "row"
	if ri.Look == "reception" {
		look = "reception"
	}
	opts := map[string]any{
		"look":        look,
		"titleBadges": ri.TitleBadges != "off",
		"badgeSize":   badgeSize(ri.BadgeSize),
		"chipSize":    chipSize(ri),
		"pageOnly":    pageOnly(ri),
		"metaColors":  ri.MetaColors,
		"icons": map[string]string{
			"rogerebert_up": dataURI("image/svg+xml", ebertUp), "rogerebert_down": dataURI("image/svg+xml", ebertDown),
			"rogerebert_mdblist_up": dataURI("image/png", ebertAltUp), "rogerebert_mdblist_down": dataURI("image/png", ebertAltDown),
		},
	}
	if ri.BigPoster {
		opts["bigPoster"] = true
	}
	// Every board's official marks, only where the badges show.
	if ri.TitleBadges != "off" {
		if marks := ageMarks(ri.AgeBoard, marksBase); marks != nil {
			opts["ageMarks"] = marks
		}
	}
	if proxied && look == "reception" {
		opts["pages"] = proxyPagesPath
		// The browser keeps the charts for an hour; naming them in the
		// address makes a newly chosen one show at once.
		if names := ri.rankNames(); len(names) > 0 {
			opts["ranks"] = proxyRanksPath + "?show=" + strings.Join(names, ",")
		}
	}
	b, _ := json.Marshal(opts)
	call := "(" + strings.TrimSpace(webPlayerJS) + ")(" + settings + ", " + onSilo + ", " + string(b) + ");\n"
	if ri.Christmas {
		days, _ := json.Marshal(map[string]string{"from": ri.ChristmasFrom, "to": ri.ChristmasTo})
		call += "(" + strings.TrimSpace(christmasJS) + ")(" + onSilo + ", " + string(days) + ", " + strings.TrimSpace(newYearJS) + ");\n"
	}
	return call
}
