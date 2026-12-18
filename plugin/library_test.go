package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

// CollectLibrary reads the most common values from Silo's facets and the
// TMDB ID of a title that has each studio or network first.
func TestCollectLibrary(t *testing.T) {
	var cursors []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" && r.Header.Get("X-Api-Key") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v2/catalog/filters/search":
			if q.Get("limit") != "32" || q.Get("q") != "" {
				http.Error(w, "bad", 400)
				return
			}
			switch q.Get("facet") + "/" + q.Get("type") {
			case "studio/movie":
				io.WriteString(w, `{"matches":[],"values":[{"value":"Marvel Studios","count":23},{"value":"A24","count":5},{"value":" bad","count":2}]}`)
			case "network/series":
				io.WriteString(w, `{"matches":[],"values":[{"value":"HBO","count":9}]}`)
			case "original_language/video":
				io.WriteString(w, `{"matches":[],"values":[{"value":"en","count":120},{"value":"ja","count":8}]}`)
			default:
				http.Error(w, "unknown facet", 422) // an older Silo: left out
			}
		case "/api/v2/catalog":
			cursors = append(cursors, q.Get("type")+":"+q.Get("cursor"))
			switch q.Get("type") + ":" + q.Get("cursor") {
			case "movie:":
				io.WriteString(w, `{"items":[{"studios":["Other"],"tmdb_id":"1"},{"studios":["A24","Marvel Studios"],"tmdb_id":"2"}],"page":{"next_cursor":"p2","has_more":true}}`)
			case "movie:p2":
				io.WriteString(w, `{"items":[{"studios":["Marvel Studios"],"tmdb_id":"299536"},{"studios":["Marvel Studios"],"tmdb_id":"3"}],"page":{"next_cursor":"p3","has_more":true}}`)
			case "series:":
				io.WriteString(w, `{"items":[{"networks":["HBO","Max"],"tmdb_id":"1398"}],"page":{"has_more":false}}`)
			default:
				http.Error(w, "too far", 400)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &SiloClient{BaseURL: srv.URL, Creds: APIKey("k"), HTTP: &http.Client{Timeout: 5 * time.Second}}
	got := fmt.Sprint(CollectLibrary(context.Background(), c))
	want := "map[network:[{HBO 9 1398}] original_language:[{en 120 } {ja 8 }] studio:[{Marvel Studios 23 299536} {A24 5 2}]]"
	if got != want {
		t.Errorf("library:\n got %s\nwant %s", got, want)
	}
	// Reading stops once every studio has a title: page 3 is never asked.
	if fmt.Sprint(cursors) != "[movie: movie:p2 series:]" {
		t.Errorf("catalog pages read: %v", cursors)
	}
}

// Hidden values: the blank goes on the values the profile hides, a value
// it no longer hides gets Silo's text badge back, and the summary names
// only the values with an image.
func TestMergeHiddenValues(t *testing.T) {
	stored := `{"version":2,"preset":"pill","order":[],"items":{"network":{"enabled":true,"position":"bottom-right","valueImages":{"Hulu":"blank.webp","Netflix":"old.webp"}},
	  "studio":{"enabled":true,"position":"bottom-right","valueImages":{"A24":"blank.webp","Marvel Studios":"marvel.webp"}}}}`
	blank := badgekit.Assignment{Target: "network|HBO", Name: badgekit.BlankName, ImageURL: badgekit.BlankDataURI, Blank: true}
	req := ApplyRequest{Apply: badgekit.Apply{
		Assignments:  []badgekit.Assignment{{Target: "network|Netflix", Name: "Netflix", ImageURL: "https://x/netflix.png"}, blank},
		EnableBadges: true,
	}, blankRefs: map[string]bool{"blank.webp": true}}
	out, err := mergeDocument(stored, req, map[string]string{"https://x/netflix.png": "netflix.webp", uploadKey(blank): "blank.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Items map[string]struct {
			ValueImages map[string]string `json:"valueImages"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.encoded), &doc); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(doc.Items["network"].ValueImages); got != "map[HBO:blank.webp Netflix:netflix.webp]" {
		t.Errorf("network: %s (Hulu is no longer hidden)", got)
	}
	if got := fmt.Sprint(doc.Items["studio"].ValueImages); got != "map[Marvel Studios:marvel.webp]" {
		t.Errorf("studio: %s", got)
	}
	if !strings.Contains(out.summary, "Badge images: 1 badge value.") || !strings.Contains(out.summary, "Network: Netflix (1 more hidden: no image)") {
		t.Errorf("summary: %q", out.summary)
	}
	if uploadKey(blank) != "blank" || uploadKey(badgekit.Assignment{Target: "network|Hulu", Blank: true, ImageURL: badgekit.BlankDataURI}) != "blank" {
		t.Error("blanks are not one upload")
	}
}
