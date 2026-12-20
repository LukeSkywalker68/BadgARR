package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// The official age rating marks, from age-rating-kit and Wikimedia Commons
// (web/src/assets/agerating/NOTICE): one SVG per rating (a small PNG where
// the Commons SVG is too heavy to carry), and boards.json,
// which groups the rating systems by country. Silo sends a title's age
// rating as text ("PG-13", "16"...), and a library mixes countries, so the
// web player gets every board's marks: a rating several boards share goes
// to the title's production country, then its original language, then the
// country the user puts first.
//
//go:embed web/src/assets/agerating/boards.json web/src/assets/agerating/*/*.svg web/src/assets/agerating/*/*.png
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
	// HomeAliases are names that mean the rating only on the board's own
	// titles, made in its country or in one of its languages: Silo shows
	// some Filipino films as "19", which is no MTRCB rating but means R-18
	// there, and no other country's rating.
	HomeAliases []string `json:"homeAliases,omitempty"`
	// Credit names the mark's author and licence when its licence asks for
	// it (CC BY-SA): the web player shows it with the mark.
	Credit string `json:"credit,omitempty"`
	// Ratio is the width of the mark itself over its height, when the file
	// has more beside it: the MPA's files put a dark ® to the right of the
	// white box, which the web player crops off (object-fit) on Silo's dark
	// page. The files stay as they are.
	Ratio float64 `json:"ratio,omitempty"`
	// Plate puts a round white backing behind a mark drawn in black line
	// art on a clear background (Turkey's), which Silo's dark page would
	// hide. The mark itself is not changed.
	Plate bool `json:"plate,omitempty"`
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
// as a data: URI and the names Silo may show for it, everywhere (Aliases)
// or only on the board's own titles (Home).
type ageMark struct {
	Board   string   `json:"board"`
	Src     string   `json:"src"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Home    []string `json:"home,omitempty"`
	Ratio   float64  `json:"ratio,omitempty"`
	Plate   bool     `json:"plate,omitempty"`
}

// ageMarkFile is a rating's mark as a data: URI: its SVG, else its PNG.
func ageMarkFile(system, code string) (string, error) {
	base := path.Join(ageRatingDir, system, code)
	if svg, err := ageRatingFS.ReadFile(base + ".svg"); err == nil {
		return svgDataURI(svg), nil
	}
	png, err := ageRatingFS.ReadFile(base + ".png")
	if err != nil {
		return "", err
	}
	return dataURI("image/png", png), nil
}

// svgDataURI is an SVG as a data: URI of its text, percent-encoding only
// what a URI cannot hold: unlike base64, the text still gzips well, and the
// web player's script carries every country's marks. An SVG in an <img>
// runs nothing.
func svgDataURI(svg []byte) string {
	const prefix = "data:image/svg+xml,"
	var b strings.Builder
	b.WriteString(prefix)
	space := false
	for _, c := range bytes.TrimSpace(svg) {
		// Runs of white space are one space to SVG.
		if c == ' ' || c == '\n' || c == '\r' || c == '\t' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		if c < 0x20 || c >= 0x7f || strings.IndexByte("%#<>\"'`{}|\\^[]", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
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
				src, err := ageMarkFile(s.ID, c.Code)
				if err != nil {
					continue
				}
				title := s.Name + " " + c.Label
				if c.Description != "" {
					title += ": " + c.Description
				}
				if c.Credit != "" {
					title += " (" + c.Credit + ")"
				}
				marks = append(marks, ageMark{
					Board: bd.ID, Src: src, Label: c.Label, Title: title,
					Aliases: append([]string{c.Code}, c.Aliases...), Home: c.HomeAliases, Ratio: c.Ratio, Plate: c.Plate,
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
