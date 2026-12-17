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
// with a season and an episode number is those, not its display title, so
// two servers that name it differently ("Pilot", "Episode 1") show it once.
func (s Sample) Key() string {
	title := strings.TrimSpace(s.Title)
	if s.Kind == "episode" && s.Season > 0 && s.Episode > 0 {
		title = ""
	}
	k := fmt.Sprintf("%s|%s|%d|%s|%d|%d", s.Kind, title, s.Year, strings.TrimSpace(s.Series), s.Season, s.Episode)
	if s.Year == 0 && s.Kind != "episode" {
		k += "|" + s.FileName
	}
	return strings.ToLower(k)
}

// SamplesReport is the body of POST /sync/{token}/samples.
type SamplesReport struct {
	Items []Sample `json:"items"`
}
