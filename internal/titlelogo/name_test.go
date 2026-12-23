package titlelogo

import (
	"errors"
	"strings"
	"testing"
)

func set(t *testing.T, title string, l Layout, h float64) typeset {
	t.Helper()
	p, err := Name(title)
	if err != nil {
		t.Fatalf("%s: %v", title, err)
	}
	s, err := p.name.fit(l, h)
	if err != nil {
		t.Fatalf("%s: %v", title, err)
	}
	if s.w > l.W || s.h > h || s.size < leastName*l.H || s.size > l.Name || s.small < leastSub*l.H {
		t.Errorf("%s: %+v in %v by %v", title, s, l.W, h)
	}
	return s
}

func TestName(t *testing.T) {
	const room = 42 // above a phone's three rows
	for title, want := range map[string]string{
		"Up":                                "Up|",
		"Kakegurui: The Movie":              "Kakegurui|THE MOVIE",
		"  Shōgun\u200b ":                   "Shōgun|",
		"M:I":                               "M:I|",
		"Everything Everywhere All at Once": "Everything Everywhere All at Once|",
		"The Assassination of Jesse James by the Coward Robert Ford": "The Assassination of Jesse/James by the Coward Robert Ford|",
		"Borat Subsequent Moviefilm: Delivery of Prodigious Bribe to American Regime for Make Benefit Once Glorious Nation of Kazakhstan": "Borat Subsequent Moviefilm|" +
			"DELIVERY OF PRODIGIOUS BRIBE TO AMERICAN REGIME FOR/MAKE BENEFIT ONCE GLORIOUS NATION OF KAZAKHSTAN",
	} {
		s := set(t, title, Phone, room)
		if got := strings.Join(s.main, "/") + "|" + strings.Join(s.sub, "/"); got != want {
			t.Errorf("%s is set as %s", title, got)
		}
	}
	if short, long := set(t, "Up", Phone, room), set(t, "The Lord of the Rings", Phone, room); short.size <= long.size {
		t.Errorf("a short name is no larger: %v, %v", short.size, long.size)
	}

	// Too long even in the smallest letters: cut short, the second part first.
	words := strings.Repeat("Wonderful ", 30)
	if s := set(t, "Story: "+words, Phone, room); s.main[0] != "Story" || !strings.HasSuffix(s.sub[len(s.sub)-1], "WONDERFUL…") {
		t.Errorf("a long second part: %q, %q", s.main, s.sub)
	}
	if s := set(t, words, Phone, room); !strings.HasSuffix(s.main[len(s.main)-1], "Wonderful…") {
		t.Errorf("a long name: %q", s.main)
	}
	if s := set(t, "Story: "+strings.Repeat("x", 90), Phone, room); len(s.sub) != 0 || s.main[0] != "Story" {
		t.Errorf("a second part of one long word: %q, %q", s.main, s.sub)
	}
	p, err := Name(strings.Repeat("x", 90))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compose(p, []Row{{Badges: names("a")}}, Phone); err == nil {
		t.Error("a word wider than the space is drawn")
	}

	for _, title := range []string{"", " ", "\u200b", ": A Second Part", strings.Repeat("Wonderful ", 90)} {
		if _, err := Name(title); err == nil {
			t.Errorf("%q has a name", title)
		}
	}
	for _, title := range []string{"賭ケグルイ", "기생충", "Брат", "Alice in Borderland: 今際の国", "Love★Com"} {
		if _, err := Name(title); !errors.Is(err, ErrLetters) {
			t.Errorf("%s: %v", title, err)
		}
	}
}

// A name stands above the rows, however short it is, in the badges' line.
func TestComposeName(t *testing.T) {
	rows := []Row{{Badges: []Badge{{ID: "a", Icon: pic(t, 60, 40, blue)}}}, {Badges: names("b")}, {Badges: names("c")}}
	for screen, l := range map[string]Layout{"phone": Phone, "tv": TV} {
		up, err := Name("Up")
		if err != nil {
			t.Fatal(err)
		}
		img, ids := compose(t, up, l, rows...)
		if want := "a b c"[:2*l.Rows-1]; strings.Join(ids, " ") != want {
			t.Errorf("%s: shows %v", screen, ids)
		}
		mark, b := box(img, blue), img.Bounds()
		above := 0 // white points above the first row
		for y := range mark.Min.Y {
			for x := range b.Dx() {
				if r, _, _, a := img.At(x, y).RGBA(); r == 0xffff && a == 0xffff {
					above++
				}
			}
		}
		if b.Dy() != int((l.H+4)*l.Density) || above < 1500 {
			t.Errorf("%s: %v, the name has %d points above %v", screen, b, above, mark)
		}
	}
	// A long name takes a row's space when that makes it larger.
	long, err := Name("Night of the Day of the Dawn of the Son of the Bride of the Return of the Revenge of the Terror")
	if err != nil {
		t.Fatal(err)
	}
	if _, ids := compose(t, long, Phone, rows...); strings.Join(ids, " ") != "a b" {
		t.Errorf("below a long name: %v", ids)
	}
}
