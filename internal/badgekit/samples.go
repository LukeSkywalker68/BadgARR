package badgekit

// Poster samples: a few recent titles from Silo's library that the plug-in
// sends to the website (POST /sync/{token}/samples), so the website's live
// preview can show real posters and file names from that server.

import (
	"fmt"
	"strings"
)

const (
	MaxSamples      = 12
	MaxSamplePoster = 200 << 10 // bytes of one poster image
	MaxSamplesBody  = 4 << 20
)

// Sample is one title from Silo.
type Sample struct {
	Title    string `json:"title"`
	Year     int    `json:"year,omitempty"`
	Kind     string `json:"kind"` // movie or episode
	Series   string `json:"series,omitempty"`
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	FileName string `json:"fileName"` // the file's name, or one made from its badge values
	// Poster is a data: URI (JPEG, PNG or WebP) of the poster, about 300px wide.
	Poster string `json:"poster,omitempty"`
	// Badges are Silo's badge values for the file (overlay_summary), such as
	// resolution 2160p or hdr DV.
	Badges map[string]string `json:"badges,omitempty"`
	// Ratings are the title's scores, by rating badge id (rating_imdb, …).
	Ratings map[string]float64 `json:"ratings,omitempty"`
}

// Key names the title a sample shows, so one title is shown once even when
// Silo lists it twice (two files of a movie, or two servers sending it). A
// movie or series without a year adds its file name: two different films
// called the same, with no year to tell them apart, stay two. An episode
// is its series: all of a show's episodes have the show's poster, and a new
// season would fill the list with it.
func (s Sample) Key() string {
	if series := strings.TrimSpace(s.Series); s.Kind == "episode" && series != "" {
		return "episode|" + strings.ToLower(series)
	}
	k := fmt.Sprintf("%s|%s|%d|%d|%d", s.Kind, strings.TrimSpace(s.Title), s.Year, s.Season, s.Episode)
	if s.Year == 0 && s.Kind != "episode" {
		k += "|" + s.FileName
	}
	return strings.ToLower(k)
}

// SamplesReport is the body of POST /sync/{token}/samples.
type SamplesReport struct {
	Items []Sample `json:"items"`
	// Library holds the server's most common values of the open badges
	// (OpenBadges), most titles first; plug-ins before 0.9.15 send none.
	Library map[string][]LibraryValue `json:"library,omitempty"`
	// Style is how this Silo draws the badges it makes itself, for the
	// previews; plug-ins before 0.9.33 send none.
	Style *PosterStyle `json:"style,omitempty"`
}

// LibraryValue is one value of an open badge on a server's titles: how many
// titles have it and, for a studio or network, a title's TMDB ID with it as
// its first one, which leads to that company's logo.
type LibraryValue struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	TMDB  string `json:"tmdb,omitempty"`
}

// MaxLibraryValues is the most values a report holds per badge.
const MaxLibraryValues = 40

// MaxValueImages is the most value images Silo keeps per badge
// (valueImages maxProperties in card-overlays.json).
const MaxValueImages = 32

// CleanLibrary keeps the usable part of a report's library: open badges,
// valid keys once each, at most MaxLibraryValues per badge, TMDB IDs that
// are numbers.
func CleanLibrary(in map[string][]LibraryValue) map[string][]LibraryValue {
	out := map[string][]LibraryValue{}
	for badge, vals := range in {
		if !OpenBadges[badge] {
			continue
		}
		seen := map[string]bool{}
		for _, v := range vals {
			if len(out[badge]) >= MaxLibraryValues {
				break
			}
			if !ValidOpenKey(v.Key) || seen[v.Key] || v.Count < 0 {
				continue
			}
			seen[v.Key] = true
			if !tmdbID(v.TMDB) {
				v.TMDB = ""
			}
			out[badge] = append(out[badge], v)
		}
	}
	return out
}

func tmdbID(s string) bool {
	if s == "" || len(s) > 10 || s[0] == '0' {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
