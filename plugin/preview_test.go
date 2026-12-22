package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/LukeSkywalker68/BadgARR/internal/badgekit"
)

func TestShownAddress(t *testing.T) {
	for raw, want := range map[string][2]string{
		"https://badgarr.example.com":      {"https://badgarr.example.com", "badgarr.example.com"},
		"https://example.com:8443/badges/": {"https://example.com:8443/badges/", "example.com:8443/badges"},
		"http://badgarr:7979":              {"http://badgarr:7979", "badgarr:7979"},
		"http://192.168.1.5:7979":          {"http://192.168.1.5:7979", ""},
		"http://100.101.102.103:7979":      {"http://100.101.102.103:7979", ""},
		"http://[fd00::5]:7979":            {"http://[fd00::5]:7979", ""},
		"http://203.0.113.9:7979":          {"", ""},
		"http://[2001:db8::9]:7979":        {"", ""},
		"http://[::ffff:203.0.113.9]":      {"", ""},
		"javascript:alert(1)":              {"", ""},
		"":                                 {"", ""},
	} {
		if link, name := shownAddress(raw); link != want[0] || name != want[1] {
			t.Errorf("%q: link %q name %q, want %q", raw, link, name, want)
		}
	}
}

func TestSiteErrHidesTheAddress(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(203, 0, 113, 9), Port: 7979}, Err: &os.SyscallError{Syscall: "connect", Err: errors.New("connection refused")}}
	err := siteErr(&url.Error{Op: "Get", URL: "http://203.0.113.9:7979/sync/bgr_secret", Err: refused})
	if err.Error() != "dial: connect: connection refused" {
		t.Errorf("siteErr: %q", err)
	}
	if plain := errors.New("no route"); siteErr(plain) != plain {
		t.Error("another error changed")
	}
}

// The status never carries the host's public IP address.
func TestStatusHidesIPAddress(t *testing.T) {
	silo := httptest.NewServer(newFakeSilo().handler())
	defer silo.Close()
	site := newFakeSite(t)
	site.apply = map[string]any{"packName": "Prism", "assignments": []any{}}
	rt, _ := newTestRuntime(t, silo.URL)
	configure(t, rt, "k", site.srv.URL+"/sync/bgr_good")
	rt.syncer.SyncOnce(context.Background(), false)
	if st := rt.syncer.Status(context.Background()); st.BadgarrURL != "http://badgarr.test" || st.BadgarrName != "badgarr.test" {
		t.Fatalf("named address: %q %q", st.BadgarrURL, st.BadgarrName)
	}
	rt.syncer.update(func(st *SyncStatus) { st.BadgarrURL = "http://203.0.113.9:7979" })
	resp, _ := call(t, rt, http.MethodGet, "/api/status", nil)
	if strings.Contains(string(resp.GetBody()), "203.0.113.9") {
		t.Errorf("the page gets the address: %s", resp.GetBody())
	}
}

func TestPreviewDress(t *testing.T) {
	png, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(testPNG(t, color.RGBA{10, 20, 30, 255}), "data:image/png;base64,"))
	detail := `{"content_id":"series:x","type":"series","title":"Harbor","content_rating":"TV-MA","original_language":"ko","runtime":52,
		"countries":["KR"],"season_count":2,"episode_count":16,"studios":["Studio A","B"],"networks":["Netflix"],"show_status":"Returning Series",
		"rating_sources":[{"source":"imdb","score":84,"votes":1200},{"source":"metacritic","score":71},{"source":"trakt","score":0}]}`
	silo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v2/catalog" && r.URL.Query().Get("type") == "series":
			_, _ = w.Write([]byte(`{"items":[{"content_id":"series:x","type":"series","title":"Harbor","year":2024,"poster_url":"/p.png","content_rating":"TV-MA",
				"overlay_summary":{"resolution":"2160p","hdr":"DV","audio":"Atmos"},"rating_imdb":8.1,"rating_tmdb":7.9,"rating_rt_critic":93}]}`))
		case r.URL.Path == "/api/v2/catalog":
			_, _ = w.Write([]byte(`{"items":[]}`))
		case r.URL.Path == "/api/v2/catalog/items/series:x" && detail != "":
			_, _ = w.Write([]byte(detail))
		case r.URL.Path == "/p.png":
			_, _ = w.Write(png)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer silo.Close()
	var asked badgekit.PlayerRequest
	answer := `{"saved":true,"icons":{"look":"reception"},"age":{"src":"data:image/svg+xml;base64,AA==","label":"19","title":"KMRB 19"}}`
	status := http.StatusOK
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/sync/bgr_good/player" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&asked)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer site.Close()
	rt, _ := newTestRuntime(t, silo.URL)
	configure(t, rt, "k", site.URL+"/sync/bgr_good")
	preview := func() previewPoster {
		t.Helper()
		query, _ := structpb.NewStruct(map[string]any{})
		resp, err := rt.routes().Handle(context.Background(), &pluginv1.HandleHTTPRequest{Method: "GET", Path: "/api/poster", Query: query, Headers: adminHeaders})
		var p previewPoster
		if err != nil || resp.GetStatusCode() != http.StatusOK || json.Unmarshal(resp.GetBody(), &p) != nil {
			t.Fatalf("poster: %v %d %s", err, resp.GetStatusCode(), resp.GetBody())
		}
		return p
	}

	p := preview()
	if p.Rating != "TV-MA" || p.Runtime != 52 || p.Seasons != 2 || p.Episodes != 16 || p.IconsDir != badgekit.RatingIconsDir {
		t.Errorf("the title's page: %+v", p)
	}
	for id, want := range map[string]string{"resolution": "2160p", "resolution_hdr": "2160p DV", "resolution_hdr_audio": "2160p DV Atmos", "studio": "Studio A",
		"network": "Netflix", "show_status": "Returning", "content_rating": "TV-MA", "original_language": "ko"} {
		if p.Badges[id] != want {
			t.Errorf("badge %s: %q, want %q", id, p.Badges[id], want)
		}
	}
	// The title's own scores win over the card's; one with no score is left out.
	if len(p.Scores) != 4 || p.Scores["imdb"].Score != 84 || p.Scores["imdb"].Votes != 1200 || p.Scores["tmdb"].Score != 79 || p.Scores["rt_critic"].Score != 93 || p.Scores["metacritic"].Score != 71 {
		t.Errorf("scores: %+v", p.Scores)
	}
	if asked.Rating != "TV-MA" || asked.Language != "ko" || len(asked.Countries) != 1 || p.Player == nil || !p.Player.Saved || p.Player.Age == nil {
		t.Errorf("asked %+v, look %+v", asked, p.Player)
	}

	// A picture from anywhere else is not shown.
	answer = strings.Replace(answer, "data:image/svg+xml;base64,AA==", "https://elsewhere.example/x.svg", 1)
	if p = preview(); p.Player == nil || p.Player.Age != nil {
		t.Errorf("a mark from elsewhere: %+v", p.Player)
	}
	// Without the title's page or BadgARR's answer: what the card has.
	detail, status = "", http.StatusNotFound
	if p = preview(); p.Player != nil || p.Rating != "TV-MA" || p.Runtime != 0 || p.Scores["imdb"].Score != 81 {
		t.Errorf("the card alone: %+v", p)
	}
}

func TestShowStatus(t *testing.T) {
	for in, want := range map[string]string{"Continuing": "Returning", "ended": "Ended", "Canceled": "Cancelled", "planned": "Upcoming", "Pilot ": "Pilot", "": ""} {
		if got := showStatus(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
