package main

import (
	_ "embed"
	"strings"
)

// receptionJS is the Reception look for Silo's web player (webplayer/
// reception.js): a function of the saved settings and whether the page is
// known to be Silo.
//
//go:embed webplayer/reception.js
var receptionJS string

// receptionCall runs the Reception look when the settings ask for it, and
// is empty otherwise. settings and onSilo are JavaScript expressions.
func receptionCall(ri RatingIcons, settings, onSilo string) string {
	if ri.Look != "reception" {
		return ""
	}
	return "(" + strings.TrimSpace(receptionJS) + ")(" + settings + ", " + onSilo + ");\n"
}
