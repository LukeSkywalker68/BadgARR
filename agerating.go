package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
)

// The official age rating marks, from age-rating-kit (web/src/assets/
// agerating/NOTICE): one SVG per rating, and boards.json, which groups the
// rating systems by the country whose ratings Silo shows. Silo sends a
// title's age rating as text ("PG-13", "16"...), which means a different
// thing from one country to the next, so a user picks the board.
//
//go:embed web/src/assets/agerating/boards.json web/src/assets/agerating/*/*.svg
var ageRatingFS embed.FS

const ageRatingDir = "web/src/assets/agerating"

type ageBoard struct {
	ID      string      `json:"id"`
	Country string      `json:"country"`
	Sample  string      `json:"sample"`
	Credit  string      `json:"credit"`
	Systems []ageSystem `json:"systems"`
}

type ageSystem struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Aliases []string  `json:"aliases"`
	Codes   []ageCode `json:"codes"`
}

type ageCode struct {
	Code        string   `json:"code"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Aliases     []string `json:"aliases"`
	// Ratio is the width of the mark itself over its height, when the file
	// has more beside it: the MPA's files put a dark ® to the right of the
	// white box, which the web player crops off (object-fit) on Silo's dark
	// page. The files stay as they are.
	Ratio float64 `json:"ratio,omitempty"`
}

// defaultAgeBoard is the board for settings saved before there was a choice:
// Silo's own US ratings (MPA for films, TV Parental Guidelines for shows).
const defaultAgeBoard = "us"

var ageBoards = mustAgeBoards()

func mustAgeBoards() map[string]ageBoard {
	b, err := ageRatingFS.ReadFile(ageRatingDir + "/boards.json")
	if err != nil {
		panic(err)
	}
	var doc struct {
		Boards []ageBoard `json:"boards"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		panic(fmt.Errorf("age rating boards: %w", err))
	}
	out := map[string]ageBoard{}
	for _, bd := range doc.Boards {
		out[bd.ID] = bd
	}
	return out
}

// ageMark is one rating's mark as the web player script takes it: the SVG
// as a data: URI and the names Silo may show for it.
type ageMark struct {
	Src     string   `json:"src"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Ratio   float64  `json:"ratio,omitempty"`
}

// ageMarks are the marks of a board for the web player script: the marks,
// the prefixes Silo may put before a rating ("FSK 16", "BR-14") and the
// credit the board asks for. nil for an unknown board.
func ageMarks(board string) map[string]any {
	bd, ok := ageBoards[board]
	if !ok {
		return nil
	}
	prefixes := []string{bd.ID, "rated"}
	var marks []ageMark
	for _, s := range bd.Systems {
		prefixes = append(prefixes, s.ID, s.Name)
		prefixes = append(prefixes, s.Aliases...)
		for _, c := range s.Codes {
			svg, err := ageRatingFS.ReadFile(path.Join(ageRatingDir, s.ID, c.Code+".svg"))
			if err != nil {
				continue
			}
			title := s.Name + " " + c.Label
			if c.Description != "" {
				title += ": " + c.Description
			}
			marks = append(marks, ageMark{
				Src: dataURI("image/svg+xml", svg), Label: c.Label, Title: title,
				Aliases: append([]string{c.Code}, c.Aliases...), Ratio: c.Ratio,
			})
		}
	}
	return map[string]any{"board": bd.ID, "credit": bd.Credit, "prefixes": prefixes, "marks": marks}
}
