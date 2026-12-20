package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
)

// The official age rating marks, from age-rating-kit and Wikimedia Commons
// (web/src/assets/agerating/NOTICE): one SVG per rating, and boards.json,
// which groups the rating systems by country. Silo sends a title's age
// rating as text ("PG-13", "16"...), and a library mixes countries, so the
// web player gets every board's marks: a rating several boards share goes
// to the title's production country, then its original language, then the
// country the user puts first.
//
//go:embed web/src/assets/agerating/boards.json web/src/assets/agerating/*/*.svg
var ageRatingFS embed.FS

const ageRatingDir = "web/src/assets/agerating"

type ageBoard struct {
	ID      string `json:"id"` // the country's ISO 3166-1 code, as Silo's production countries
	Country string `json:"country"`
	Sample  string `json:"sample"`
	Credit  string `json:"credit"`
	// Languages are the original languages (ISO 639) of the country's own
	// titles, which pick between boards sharing a rating such as 16.
	Languages []string    `json:"languages"`
	Systems   []ageSystem `json:"systems"`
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

// defaultAgeBoard is the country first by default: Silo's own US ratings
// (MPA for films, TV Parental Guidelines for shows).
const defaultAgeBoard = "us"

// ageBoards are the boards by id; ageBoardOrder lists them as boards.json
// does.
var ageBoards, ageBoardOrder = mustAgeBoards()

func mustAgeBoards() (map[string]ageBoard, []string) {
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
	var order []string
	for _, bd := range doc.Boards {
		out[bd.ID] = bd
		order = append(order, bd.ID)
	}
	return out, order
}

// ageMark is one rating's mark as the web player script takes it: the SVG
// as a data: URI and the names Silo may show for it.
type ageMark struct {
	Board   string   `json:"board"`
	Src     string   `json:"src"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Ratio   float64  `json:"ratio,omitempty"`
}

// ageBoardInfo is a board as the web player script takes it: the prefixes
// Silo may put before one of its ratings ("FSK 16", "BR-14"), the languages
// of its country's titles and the credit it asks for.
type ageBoardInfo struct {
	ID        string   `json:"id"`
	Credit    string   `json:"credit,omitempty"`
	Prefixes  []string `json:"prefixes"`
	Languages []string `json:"languages"`
}

// ageMarks are every board's marks for the web player script, the board
// first that settles a rating shared by boards when the title does not;
// an unknown or empty one is the US.
func ageMarks(first string) map[string]any {
	if _, ok := ageBoards[first]; !ok {
		first = defaultAgeBoard
	}
	boards := []string{first}
	for _, id := range ageBoardOrder {
		if id != first {
			boards = append(boards, id)
		}
	}
	var infos []ageBoardInfo
	var marks []ageMark
	for _, id := range boards {
		bd, ok := ageBoards[id]
		if !ok {
			continue
		}
		info := ageBoardInfo{ID: bd.ID, Credit: bd.Credit, Prefixes: []string{bd.ID}, Languages: bd.Languages}
		for _, s := range bd.Systems {
			info.Prefixes = append(info.Prefixes, s.ID, s.Name)
			info.Prefixes = append(info.Prefixes, s.Aliases...)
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
					Board: bd.ID, Src: dataURI("image/svg+xml", svg), Label: c.Label, Title: title,
					Aliases: append([]string{c.Code}, c.Aliases...), Ratio: c.Ratio,
				})
			}
		}
		infos = append(infos, info)
	}
	if len(infos) == 0 {
		return nil
	}
	return map[string]any{"boards": infos, "marks": marks}
}
