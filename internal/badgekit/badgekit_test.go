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
