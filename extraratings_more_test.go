package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// What MDBList and Trakt may answer besides ratings, and what BadgARR makes
// of it.
func TestRatingSitesAnswers(t *testing.T) {
	var status int
	var body string
	var header http.Header
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer site.Close()
	oldM, oldT := mdblistAPI, traktAPI
	mdblistAPI, traktAPI = site.URL, site.URL
	defer func() { mdblistAPI, traktAPI = oldM, oldT }()
	x := newExtraRatings(&Config{MDBListKey: "k", TraktClientID: "t"}, nil)
	x.http = &http.Client{Timeout: 5 * time.Second}
	ctx := context.Background()
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{502, "", "MDBList answered 502"},
		{200, "not json", "could not be read"},
		{200, strings.Repeat("x", maxMDBListAnswer+1), "could not be read"},
	} {
		status, body, header = c.status, c.body, nil
		if _, err := x.mdblist(ctx, "movie", "imdb", []string{"tt0111161"}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("MDBList %d %.20q: %v", c.status, c.body, err)
		}
	}
	status, body = 200, `[{"ids":{"imdb":""},"ratings":[]}]`
	if got, err := x.mdblist(ctx, "movie", "imdb", []string{"tt0111161"}); err != nil || len(got) != 0 {
		t.Errorf("an item without an id: %v %v", got, err)
	}
	// Trakt: its rate limit with Retry-After, another error.
	status, body, header = 429, "", http.Header{"Retry-After": {"120"}}
	_, _, err := x.trakt(ctx, "movie", "imdb", "tt0111161")
	var te *traktError
	if !errors.As(err, &te) || te.pause != 2*time.Minute {
		t.Errorf("Trakt 429: %v", err)
	}
	status, header = 500, nil
	if _, _, err := x.trakt(ctx, "movie", "imdb", "tt0111161"); err == nil || !strings.Contains(err.Error(), "Trakt answered 500") {
		t.Errorf("Trakt 500: %v", err)
	}
	// Neither answers.
	site.Close()
	if _, err := x.mdblist(ctx, "movie", "imdb", []string{"tt0111161"}); err == nil || !strings.Contains(err.Error(), "MDBList did not answer") || strings.Contains(err.Error(), "apikey") {
		t.Errorf("MDBList gone: %v", err)
	}
	if _, _, err := x.trakt(ctx, "movie", "imdb", "tt0111161"); err == nil || !strings.Contains(err.Error(), "Trakt did not answer") {
		t.Errorf("Trakt gone: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := x.mdblist(cancelled, "movie", "imdb", []string{"tt0111161"}); !errors.Is(err, context.Canceled) {
		t.Errorf("MDBList, cancelled: %v", err)
	}
	if _, _, err := x.trakt(cancelled, "movie", "imdb", "tt0111161"); !errors.Is(err, context.Canceled) {
		t.Errorf("Trakt, cancelled: %v", err)
	}
}
