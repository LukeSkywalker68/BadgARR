package badgekit

import "testing"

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
	// An episode is its series, season and number, whatever the file.
	e1 := Sample{Kind: "episode", Title: "Pilot", Series: "MobLand", Season: 1, Episode: 1, FileName: "x.mkv"}
	e2 := e1
	e2.FileName = "y.mkv"
	e3 := e1
	e3.Series = "Other"
	if e1.Key() != e2.Key() || e1.Key() == e3.Key() {
		t.Errorf("episodes: %q %q %q", e1.Key(), e2.Key(), e3.Key())
	}
	// Two servers name one episode differently: still one.
	e4 := e1
	e4.Title = "Episode 1"
	if e1.Key() != e4.Key() {
		t.Errorf("one episode, two titles: %q and %q", e1.Key(), e4.Key())
	}
	// Without both numbers the title still tells episodes apart.
	s1 := Sample{Kind: "episode", Title: "Special A", Series: "MobLand", Season: 0, Episode: 1}
	s2 := s1
	s2.Title = "Special B"
	n1 := Sample{Kind: "episode", Title: "Part A", Series: "MobLand", Season: 1}
	n2 := n1
	n2.Title = "Part B"
	if s1.Key() == s2.Key() || n1.Key() == n2.Key() {
		t.Errorf("unnumbered episodes merged: %q %q", s1.Key(), n1.Key())
	}
}
