package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
