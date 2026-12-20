package main

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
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
	// Adult marks the board's adult rating (18, R18+, NC-17, or its own 19):
	// a rating no board has for a title, such as 19, shows as it (nearest).
	Adult bool `json:"adult,omitempty"`
	// Plate puts a round white backing behind a mark drawn in black line
	// art on a clear background (Turkey's), which Silo's dark page would
	// hide. The mark itself is not changed.
	Plate bool `json:"plate,omitempty"`
}

// defaultAgeBoard is the country first by default: Silo's own US ratings
// (MPA for films, TV Parental Guidelines for shows).
const defaultAgeBoard = "us"

// ageBoards are the boards by id; ageBoardOrder lists them as boards.json
// does. ageNearest reads a rating no board has for the title (19, which
// is South Korea's and, on Filipino titles, R-18) as another: "@adult" is
// the adult rating of the title's own country (the codes marked adult).
var ageBoards, ageBoardOrder, ageNearest = mustAgeBoards()

func mustAgeBoards() (map[string]ageBoard, []string, map[string]string) {
	b, err := ageRatingFS.ReadFile(ageRatingDir + "/boards.json")
	if err != nil {
		panic(err)
	}
	var doc struct {
		Nearest map[string]string `json:"nearest"`
		Boards  []ageBoard        `json:"boards"`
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
	for from, to := range doc.Nearest {
		if _, chain := doc.Nearest[to]; chain || from == to {
			panic(fmt.Errorf("age rating boards: nearest %q to %q leads on", from, to))
		}
	}
	return out, order, doc.Nearest
}

// ageMark is one rating's mark as the web player script takes it: the
// address of its file (ageFiles) and the names Silo may show for it,
// everywhere (Aliases) or only on the board's own titles (Home).
type ageMark struct {
	Board   string   `json:"board"`
	Src     string   `json:"src"`
	Label   string   `json:"label"`
	Title   string   `json:"title"`
	Aliases []string `json:"aliases"`
	Home    []string `json:"home,omitempty"`
	Ratio   float64  `json:"ratio,omitempty"`
	Plate   bool     `json:"plate,omitempty"`
	Adult   bool     `json:"adult,omitempty"`
}

// ageFile is a mark's file as served (serveAgeMark): the browser keeps it
// for a year under an address that carries its version.
type ageFile struct {
	body    []byte
	typ     string
	version string // a short hash of the file
}

// ageFiles are the marks' files by name ("mpa/pg-13.svg"): each rating's
// SVG, else its PNG.
var ageFiles = mustAgeFiles()

func mustAgeFiles() map[string]ageFile {
	out := map[string]ageFile{}
	for ext, typ := range map[string]string{"svg": "image/svg+xml", "png": "image/png"} {
		names, err := fs.Glob(ageRatingFS, ageRatingDir+"/*/*."+ext)
		if err != nil {
			panic(err)
		}
		for _, name := range names {
			b, err := ageRatingFS.ReadFile(name)
			if err != nil {
				panic(err)
			}
			sum := sha256.Sum256(b)
			out[strings.TrimPrefix(name, ageRatingDir+"/")] = ageFile{body: b, typ: typ, version: hex.EncodeToString(sum[:6])}
		}
	}
	return out
}

// ageMarkFile is a rating's mark: its file's name and version.
func ageMarkFile(system, code string) (string, ageFile, bool) {
	for _, ext := range []string{".svg", ".png"} {
		name := system + "/" + code + ext
		if f, ok := ageFiles[name]; ok {
			return name, f, true
		}
	}
	return "", ageFile{}, false
}

// serveAgeMark answers GET .../age-marks/{system}/{file}: a mark's file,
// kept for a year when its address names the current version (?v=, as
// ageMarks writes it). Only the files ageFiles lists are served.
func serveAgeMark(w http.ResponseWriter, r *http.Request) {
	f, ok := ageFiles[r.PathValue("system")+"/"+r.PathValue("file")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.typ)
	h.Set("X-Content-Type-Options", "nosniff")
	// An SVG opened on its own runs nothing and loads nothing.
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	tag := `"` + f.version + `"`
	h.Set("ETag", tag)
	if r.URL.Query().Get("v") == f.version {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "public, no-cache")
	}
	if inm := r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(f.body)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(f.body)
	}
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
// an unknown or empty one is the US. base is where the browser gets the
// files (serveAgeMark): the Silo proxy's own address, or BadgARR's for the
// add-on. The script carries only their addresses, so a title page loads
// just the mark it shows, once.
func ageMarks(first, base string) map[string]any {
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
				name, f, ok := ageMarkFile(s.ID, c.Code)
				if !ok {
					continue
				}
				src := base + name + "?v=" + f.version
				title := s.Name + " " + c.Label
				if c.Description != "" {
					title += ": " + c.Description
				}
				if c.Credit != "" {
					title += " (" + c.Credit + ")"
				}
				marks = append(marks, ageMark{
					Board: bd.ID, Src: src, Label: c.Label, Title: title,
					Aliases: append([]string{c.Code}, c.Aliases...), Home: c.HomeAliases, Ratio: c.Ratio, Plate: c.Plate, Adult: c.Adult,
				})
			}
		}
		infos = append(infos, info)
	}
	if len(infos) == 0 {
		return nil
	}
	return map[string]any{"boards": infos, "marks": marks, "nearest": ageNearest}
}
