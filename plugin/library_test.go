package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-hclog"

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

// A Silo that wants a viewer profile on its catalog (422 "The X-Profile-Id
// header is required"): with an API key, which names none, the plug-in
// acts as the primary profile, or one without a PIN when the primary has
// one, and remembers it.
func TestCatalogNeedsProfile(t *testing.T) {
	for _, tc := range []struct {
		name, key, profiles, want string
	}{
		{"primary", "key-a", `[{"id":"p1","is_primary":true,"has_pin":false},{"id":"p2"}]`, "p1"},
		{"primary has a PIN", "key-b", `{"items":[{"id":7,"is_primary":true,"has_pin":true},{"id":9,"has_pin":false}]}`, "9"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The acting profile is remembered per key for the whole
			// process: start without it, so a repeated run counts again.
			actingProfiles.Clear()
			t.Cleanup(actingProfiles.Clear)
			var profileCalls, refused int
			var used []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+tc.key {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if r.URL.Path == "/api/v2/profiles" {
					profileCalls++
					if r.Header.Get("X-Profile-Id") != "" {
						http.Error(w, "profiles take no profile", 400)
						return
					}
					io.WriteString(w, tc.profiles)
					return
				}
				p := r.Header.Get("X-Profile-Id")
				if p == "" {
					refused++
					w.WriteHeader(http.StatusUnprocessableEntity)
					io.WriteString(w, `{"title":"Unprocessable Entity","status":422,"detail":"The X-Profile-Id header is required."}`)
					return
				}
				used = append(used, p)
				switch r.URL.Path {
				case "/api/v2/catalog/filters/search":
					io.WriteString(w, `{"values":[{"value":"HBO","count":3}]}`)
				case "/api/v2/catalog":
					io.WriteString(w, `{"items":[{"networks":["HBO"],"tmdb_id":"1398"}],"page":{"has_more":false}}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			c := &SiloClient{BaseURL: srv.URL, Creds: APIKey(tc.key), HTTP: &http.Client{Timeout: 5 * time.Second}}
			lib := CollectLibrary(context.Background(), c)
			if fmt.Sprint(lib["network"]) != "[{HBO 3 1398}]" {
				t.Fatalf("library: %v", lib)
			}
			if profileCalls != 1 || refused != 1 {
				t.Errorf("profiles listed %d times, %d requests refused: the profile should be found once and kept", profileCalls, refused)
			}
			for _, p := range used {
				if p != tc.want {
					t.Fatalf("acted as %v, want %s", used, tc.want)
				}
			}
		})
	}
}

// A profile turns badges on or off; its switch wins over EnableBadges, and
// a badge Silo has no entry for gets one in its default place.
func TestMergeBadgeOn(t *testing.T) {
	stored := `{"version":2,"preset":"pill","order":[],"items":{"hdr":{"enabled":true,"position":"top-left"},"request_status":{"enabled":true,"position":"top-left"}}}`
	req := ApplyRequest{Apply: badgekit.Apply{
		Assignments:  []badgekit.Assignment{{Target: "hdr|DV", Name: "DV", ImageURL: "https://x/dv.png"}},
		EnableBadges: true,
		BadgeOn:      map[string]bool{"hdr": false, "year": true, "request_status": false, "rating_nope": true},
	}}
	out, err := mergeDocument(stored, req, map[string]string{"https://x/dv.png": "dv.webp"})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Items map[string]struct {
			Enabled  bool   `json:"enabled"`
			Position string `json:"position"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out.encoded), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Items["hdr"].Enabled || doc.Items["request_status"].Enabled {
		t.Errorf("turned off badges are on: %+v", doc.Items)
	}
	if y := doc.Items["year"]; !y.Enabled || y.Position != "bottom-left" {
		t.Errorf("year: %+v", y)
	}
	if _, ok := doc.Items["rating_nope"]; ok {
		t.Error("an unknown badge was written")
	}
	if !strings.Contains(out.summary, "Turned: HDR / Dolby Vision off, Request status off, Year on.") {
		t.Errorf("summary: %q", out.summary)
	}
}

// The profile's badge order goes first in Silo's order list; what the list
// had that the profile does not name follows, in its order.
func TestMergeOrder(t *testing.T) {
	stored := `{"version":2,"preset":"pill","order":["multi_sub","audio","resolution"],"items":{"audio":{"enabled":true,"position":"top-left"},"resolution":{"enabled":true,"position":"top-left"}}}`
	req := ApplyRequest{Apply: badgekit.Apply{
		Order: []string{"audio", "rating_imdb", "resolution", "nope", "audio"},
	}}
	out, err := mergeDocument(stored, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Order []string `json:"order"`
	}
	if err := json.Unmarshal([]byte(out.encoded), &doc); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(doc.Order, ","); got != "audio,rating_imdb,resolution,multi_sub" {
		t.Errorf("order: %s", got)
	}
	if !strings.Contains(out.summary, "Badge order: set as the profile has it.") {
		t.Errorf("summary: %q", out.summary)
	}
	// The same order again changes nothing; none leaves Silo's.
	d := map[string]any{"order": []any{"audio", "rating_imdb", "resolution", "multi_sub"}}
	if setOrder(d, []string{"audio", "rating_imdb"}) || setOrder(d, nil) {
		t.Errorf("an order already there was set again: %v", d["order"])
	}
	if !setOrder(d, []string{"resolution"}) || fmt.Sprint(d["order"]) != "[resolution audio rating_imdb multi_sub]" {
		t.Errorf("moved resolution up: %v", d["order"])
	}
}

// The plug-in's log lines are kept from Info up and sent to its BadgARR.
func TestPluginLogs(t *testing.T) {
	ring := badgekit.NewLogRing(10)
	sink := ringSink{ring}
	sink.Accept("badgarr", hclog.Debug, "not kept")
	sink.Accept("badgarr", hclog.Info, "badgarr profile applied", "profile", "FR Neon", "assignments", 58)
	sink.Accept("badgarr", hclog.Warn, "no poster samples for BadgARR", "error", "Silo answered 422: the X-Profile-Id header is required")
	all := ring.All()
	if len(all) != 2 || all[0].Msg != `badgarr profile applied profile="FR Neon" assignments=58` || all[1].Level != "warn" {
		t.Fatalf("ring: %+v", all)
	}
	var got badgekit.LogReport
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sync/bgr_x/logs" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"message":"Thanks."}`)
	}))
	defer site.Close()
	s := &Syncer{http: &http.Client{Timeout: 5 * time.Second}}
	if err := s.sendLogs(context.Background(), site.URL+"/sync/bgr_x", all); err != nil || len(got.Entries) != 2 {
		t.Fatalf("send: %v %+v", err, got)
	}
	var se *statusError
	if err := s.sendLogs(context.Background(), site.URL+"/sync/bgr_gone", all); !errors.As(err, &se) || se.code != http.StatusNotFound {
		t.Errorf("an older BadgARR: %v", err)
	}
}

// The removal guard holds back a sync that would remove more than the
// share it is given of Silo's badge images, from 10 images up.
func TestRemovalGuard(t *testing.T) {
	vi := map[string]any{}
	for i := range 12 {
		vi[fmt.Sprintf("S%d", i)] = fmt.Sprintf("ref%d", i)
	}
	doc, _ := json.Marshal(map[string]any{"version": 2, "preset": "pill", "order": []any{},
		"items": map[string]any{"studio": map[string]any{"enabled": true, "position": "bottom-right", "valueImages": vi}}})
	keepTwo := []badgekit.Assignment{{Target: "studio|S0", Name: "S0", ImageURL: "https://x/0.png"}, {Target: "studio|S1", Name: "S1", ImageURL: "https://x/1.png"}}
	refs := map[string]string{"https://x/0.png": "ref0", "https://x/1.png": "ref1"}
	req := ApplyRequest{Apply: badgekit.Apply{Assignments: keepTwo, ReplaceExisting: true, Guard: 0.5}}
	_, err := mergeDocument(string(doc), req, refs)
	var held *heldError
	if !errors.As(err, &held) || held.removed != 10 || held.total != 12 {
		t.Fatalf("10 of 12 removed: %v", err)
	}
	req.Guard = 0
	if _, err := mergeDocument(string(doc), req, refs); err != nil {
		t.Errorf("without the guard: %v", err)
	}
	// Keeping most of them passes.
	var most []badgekit.Assignment
	for i := range 9 {
		most = append(most, badgekit.Assignment{Target: fmt.Sprintf("studio|S%d", i), Name: "s", ImageURL: fmt.Sprintf("https://x/%d.png", i)})
		refs[fmt.Sprintf("https://x/%d.png", i)] = fmt.Sprintf("ref%d", i)
	}
	if _, err := mergeDocument(string(doc), ApplyRequest{Apply: badgekit.Apply{Assignments: most, ReplaceExisting: true, Guard: 0.5}}, refs); err != nil {
		t.Errorf("3 of 12 removed: %v", err)
	}
}
