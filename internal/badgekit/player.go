package badgekit

import "encoding/json"

// The web player preview on the plug-in's page: how BadgARR dresses a
// title's page in Silo's web player. The choices (Rating Icons) are the
// website's, so the plug-in posts what decides a title's age rating mark to
// its sync link + "/player" and gets the look back.

// PlayerRequest is what the look depends on for one title: its age rating
// as Silo has it, and the language and countries that pick between boards
// sharing a rating. It may be empty.
type PlayerRequest struct {
	Rating    string   `json:"rating,omitempty"`
	Language  string   `json:"language,omitempty"`
	Countries []string `json:"countries,omitempty"`
}

// PlayerLook is the look: the user's Rating Icons (the website's defaults
// until they save some) and the title's official age rating mark, if any.
type PlayerLook struct {
	Saved bool            `json:"saved"`
	Icons json.RawMessage `json:"icons"`
	Age   *AgeRatingMark  `json:"age,omitempty"`
}

// AgeRatingMark is a rating's official mark, its file as a data: URI.
// Ratio and Plate are how to draw it (agerating.go on the website).
type AgeRatingMark struct {
	Src   string  `json:"src"`
	Label string  `json:"label"`
	Title string  `json:"title"`
	Ratio float64 `json:"ratio,omitempty"`
	Plate bool    `json:"plate,omitempty"`
}
