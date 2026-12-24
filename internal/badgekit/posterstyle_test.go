package badgekit

import (
	"encoding/json"
	"testing"
)

// Clean keeps what Silo documents and drops the rest, field by field.
func TestPosterStyleClean(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"empty", `{}`, `{"preset":"classic"}`},
		{"all of it", `{"preset":"minimal","shape":"pill","background":"#262632E6","textColor":"#ffffff","borderColor":"#ffffff33","borderWidth":0,"fontWeight":"extrabold","uppercase":false,"shadow":true,"accents":{"rating_imdb":"#f5c518","resolution":"#AABBCC"}}`,
			`{"preset":"minimal","shape":"pill","background":"#262632E6","textColor":"#ffffff","borderColor":"#ffffff33","borderWidth":0,"fontWeight":"extrabold","uppercase":false,"shadow":true,"accents":{"rating_imdb":"#f5c518","resolution":"#AABBCC"}}`},
		{"unknown names", `{"preset":"neon","shape":"star","fontWeight":"900","borderWidth":4}`, `{"preset":"classic"}`},
		{"not colours", `{"preset":"pill","background":"url(https://example.com/x)","textColor":"#ffffff00","borderColor":"#fff"}`, `{"preset":"pill"}`},
		{"unknown badges", `{"preset":"pill","accents":{"nope":"#f5c518","rating_tmdb":"red"}}`, `{"preset":"pill"}`},
	} {
		var p PosterStyle
		if err := json.Unmarshal([]byte(tc.in), &p); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got, _ := json.Marshal(p.Clean()); string(got) != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}
