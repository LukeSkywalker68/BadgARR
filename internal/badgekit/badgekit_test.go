package badgekit

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestSizeFor(t *testing.T) {
	cases := []struct{ level, style, scale float64 }{
		{0.45, 0.75, 0.6}, {0.6, 0.75, 0.8}, {0.75, 0.75, 1}, {1, 1, 1}, {1.25, 1.25, 1}, {2, 2, 1},
	}
	for _, c := range cases {
		if s, i := SizeFor(c.level); s != c.style || i != c.scale {
			t.Errorf("SizeFor(%v) = %v, %v; want %v, %v", c.level, s, i, c.style, c.scale)
		}
	}
	for _, step := range SizeSteps {
		if !ValidLevel(step.Level) {
			t.Errorf("size step %s (%v) is out of range", step.Label, step.Level)
		}
	}
	if ValidLevel(0.4) || ValidLevel(2.1) || ValidLevel(0) {
		t.Error("ValidLevel accepts a level out of range")
	}
}

func TestTargetsAndRatings(t *testing.T) {
	if len(TargetByID) != len(Targets) {
		t.Fatalf("duplicate target ids: %d ids for %d targets", len(TargetByID), len(Targets))
	}
	ordered := map[string]bool{}
	for _, b := range BadgeOrder {
		ordered[b] = true
	}
	for _, tg := range Targets {
		if !ordered[tg.Badge] || BadgeLabels[tg.Badge] == "" {
			t.Errorf("badge %q is missing from BadgeOrder or BadgeLabels", tg.Badge)
		}
	}
	for _, b := range RatingBadges {
		if !RatingPositions[b.DefaultPosition] || len(b.Logos) == 0 || !b.HasLogo(b.Logos[0].Key) {
			t.Errorf("rating badge %s is not complete", b.ID)
		}
		if got, ok := RatingBadgeByID(b.ID); !ok || got.Label != b.Label {
			t.Errorf("RatingBadgeByID(%s)", b.ID)
		}
		if b.Logos[0].Set != SetOfficial {
			t.Errorf("%s: the default logo is %s's, not the official one", b.ID, b.Logos[0].Set)
		}
		keys := map[string]bool{}
		for _, l := range b.Logos {
			if keys[l.Key] || l.Name == "" {
				t.Errorf("%s: logo %q repeated or unnamed", b.ID, l.Key)
			}
			keys[l.Key] = true
			if l.SVG != strings.HasSuffix(l.URL, ".svg") || l.URL != l.Source() {
				t.Errorf("%s: logo %q: svg %v, url %s, source %s", b.ID, l.Key, l.SVG, l.URL, l.Source())
			}
			switch l.Set {
			case SetKometa:
				if l.Pack() != RatingsPack || l.From() != "Kometa" || !strings.HasPrefix(l.URL, KometaRatingDir) {
					t.Errorf("%s: Kometa logo %q", b.ID, l.Key)
				}
			case SetOfficial, SetAlternative:
				if l.Pack() != RatingIconsPack || l.From() != "Silo Rating Icons" || !strings.HasPrefix(l.URL, RatingIconsDir) {
					t.Errorf("%s: icon %q", b.ID, l.Key)
				}
			default:
				t.Errorf("%s: logo %q in unknown set %q", b.ID, l.Key, l.Set)
			}
		}
	}
	// The icons come from one fixed commit, so a change there cannot swap a
	// logo unseen, and a test may point the address elsewhere.
	if !regexp.MustCompile(`/silo-rating-icons/[0-9a-f]{40}/icons/$`).MatchString(RatingIconsDir) {
		t.Errorf("RatingIconsDir is not pinned to a commit: %s", RatingIconsDir)
	}
	old := RatingIconsDir
	RatingIconsDir = "https://example.test/"
	defer func() { RatingIconsDir = old }()
	if l, _ := RatingBadges[0].Logo("IMDb-Official"); l.Source() != "https://example.test/imdb.svg" {
		t.Errorf("Source() = %s", l.Source())
	}
	if _, ok := RatingBadges[0].Logo("nope"); ok {
		t.Error("Logo found an unknown key")
	}
	if !IsRatingsPack(RatingsPack) || !IsRatingsPack(RatingIconsPack) || IsRatingsPack("FR Glass") {
		t.Error("IsRatingsPack")
	}
}

func TestSampleKey(t *testing.T) {
	// Two files of one movie are one title.
	uhd := Sample{Kind: "movie", Title: "Heat", Year: 1995, FileName: "Heat.1995.2160p.mkv"}
	hd := Sample{Kind: "movie", Title: " heat ", Year: 1995, FileName: "Heat.1995.1080p.mkv"}
	if uhd.Key() != hd.Key() {
		t.Errorf("one movie, two files: %q and %q", uhd.Key(), hd.Key())
	}
	// Two films of the same name with no year stay two.
	a := Sample{Kind: "movie", Title: "Halloween", FileName: "Halloween.1978.mkv"}
	b := Sample{Kind: "movie", Title: "Halloween", FileName: "Halloween.2018.mkv"}
	if a.Key() == b.Key() {
		t.Errorf("year-less films merged: %q", a.Key())
	}
	// All episodes of a show are the show, specials included.
	pilot := Sample{Kind: "episode", Title: "Pilot", Year: 2025, Series: "MobLand", Season: 1, Episode: 1, FileName: "x.mkv"}
	for _, same := range []Sample{
		{Kind: "episode", Title: "Episode 2", Year: 2026, Series: " mobland ", Season: 2, Episode: 2, FileName: "y.mkv"},
		{Kind: "episode", Title: "Special", Series: "MobLand"},
	} {
		if pilot.Key() != same.Key() {
			t.Errorf("one show: %q and %q", pilot.Key(), same.Key())
		}
	}
	other := pilot
	other.Series = "Other"
	film := Sample{Kind: "movie", Title: "MobLand", Year: 2025}
	if pilot.Key() == other.Key() || pilot.Key() == film.Key() {
		t.Errorf("merged with the show: %q %q", other.Key(), film.Key())
	}
	// Episodes that name no show stay apart.
	a1, a2 := Sample{Kind: "episode", Title: "Pilot", Season: 1, Episode: 1}, Sample{Kind: "episode", Title: "Pilot", Season: 1, Episode: 2}
	if a1.Key() == a2.Key() {
		t.Errorf("episodes of no show merged: %q", a1.Key())
	}
}

func TestOpenBadgeValues(t *testing.T) {
	for id, want := range map[string]bool{
		"resolution|2160p": true, "show_status|Ended": true, "original_language|ja": true,
		"studio|Marvel Studios": true, "network|HBO": true, "content_rating|12A": true, "original_language|fil": true,
		"resolution|9000p": false, "show_status|Paused": false, "studio|": false, "studio| Marvel": false,
		"studio|a|b": false, "year|2024": false, "studio|line\nbreak": false, "studio": false,
		"studio|" + strings.Repeat("x", 65): false, "studio|" + strings.Repeat("é", 64): true,
	} {
		if _, ok := FindTarget(id); ok != want {
			t.Errorf("FindTarget(%q) = %v", id, ok)
		}
	}
	if tg, _ := FindTarget("studio|A24"); tg.Badge != "studio" || tg.Key != "A24" || tg.ID() != "studio|A24" {
		t.Errorf("open target: %+v", tg)
	}
	if _, ok := TargetByID["original_language|en"]; !ok {
		t.Error("listed languages are not targets")
	}
	for _, b := range BadgeOrder {
		if BadgeLabels[b] == "" || DefaultPositions[b] == "" {
			t.Errorf("badge %s has no label or place", b)
		}
	}
	lib := CleanLibrary(map[string][]LibraryValue{
		"studio": {{Key: "A24", Count: 3, TMDB: "12"}, {Key: "A24", Count: 1}, {Key: "", Count: 1}, {Key: "X", Count: 2, TMDB: "01"}},
		"year":   {{Key: "2024", Count: 1}},
	})
	if fmt.Sprint(lib) != "map[studio:[{A24 3 12} {X 2 }]]" {
		t.Errorf("CleanLibrary: %v", lib)
	}
}
