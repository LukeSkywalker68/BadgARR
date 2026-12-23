package titlelogo

import (
	"errors"
	"image/color"
	"math"
	"strings"
	"unicode"

	"github.com/LukeSkywalker68/BadgARR/internal/svgpic"
)

// name is a title's name set in type, for a title without a logo. It looks
// as in Silo's apps: what follows a colon is below, smaller, in capitals.
type name struct{ main, sub phrase }

// ErrLetters is Name's error for a title in letters the font lacks.
var ErrLetters = errors.New("the title has letters BadgARR's font lacks")

// maxTitle is in bytes; TMDB's longest titles have about 250.
const maxTitle = 800

// Name is a title's name in place of a logo.
func Name(title string) (*Pic, error) {
	if len(title) > maxTitle {
		return nil, errors.New("the title is too long")
	}
	// Marks for the direction of writing and the like can't be seen.
	title = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, title)
	main, sub, _ := strings.Cut(strings.TrimSpace(title), ": ")
	n := &name{main: newPhrase(strings.Fields(main), mainSpace), sub: newPhrase(strings.Fields(strings.ToUpper(sub)), subSpace)}
	if len(n.main.words) == 0 {
		return nil, errors.New("the title has no name")
	}
	for _, w := range append(append([]string(nil), n.main.words...), n.sub.words...) {
		if !svgpic.HasBold(w) {
			return nil, ErrLetters
		}
	}
	return &Pic{name: n}, nil
}

// Sizes of a name: shares of the layout's height for the letters, of their
// own size for the rest.
const (
	easyName  = 0.15 // smaller ones are worth a row of badges
	leastName = 0.1  // the smallest: a name that is still too long is cut short
	leastSub  = 0.08
	subShare  = 0.4 // of the main letters' size
	mainSpace = -0.015
	subSpace  = 0.1
	mainLines = 3
	subLines  = 2
)

// phrase is words of one size, measured for a size of 1.
type phrase struct {
	words      []string
	widths     []float64
	gap        float64 // between two words
	space      float64 // more between letters
	rise, fall float64 // the most above and below the baseline
}

func newPhrase(words []string, space float64) phrase {
	p := phrase{words: words, space: space}
	size := func(s string) float64 {
		_, w := svgpic.Spaced(s, 0, 0, 1, true, space)
		return w
	}
	p.gap = size("n n") - 2*size("n")
	for _, w := range words {
		p.widths = append(p.widths, size(w))
		shape, _ := svgpic.Spaced(w, 0, 0, 1, true, space)
		_, top, _, bottom := shape.Bounds()
		p.rise, p.fall = max(p.rise, -top), max(p.fall, bottom)
	}
	return p
}

// pitch is from one line to the next.
func (p phrase) pitch() float64 { return max(1.1, p.rise+p.fall+0.1) }

// lines breaks the words into n lines, the longest as short as can be, and
// says how long that is.
func (p phrase) lines(n int) ([]string, float64) {
	count := len(p.words)
	// long[k][i]: the longest line with the first i words on k+1 lines;
	// from[k][i]: the first word of the last of them.
	long, from := make([][]float64, n), make([][]int, n)
	for k := range n {
		long[k], from[k] = make([]float64, count+1), make([]int, count+1)
		for i := k + 1; i <= count; i++ {
			long[k][i] = math.Inf(1)
			w := -p.gap
			for j := i - 1; j >= k; j-- {
				w += p.widths[j] + p.gap
				most := w
				if k > 0 {
					most = max(w, long[k-1][j])
				} else if j > 0 {
					continue // one line has all the words
				}
				if most < long[k][i] {
					long[k][i], from[k][i] = most, j
				}
			}
		}
	}
	out := make([]string, n)
	end := count
	for k := n - 1; k >= 0; k-- {
		out[k] = strings.Join(p.words[from[k][end]:end], " ")
		end = from[k][end]
	}
	return out, long[n-1][count]
}

// typeset is a name laid out: its lines, sizes and the space it takes.
type typeset struct {
	main, sub       []string
	size, small     float64
	w, h            float64
	name            *name
	first, subFirst float64 // the first lines' baselines, from the top
}

// fit lays the name out in the layout's width and h, as large as it can be.
func (n *name) fit(l Layout, h float64) (typeset, error) {
	for n != nil {
		var best typeset
		for a := 1; a <= min(mainLines, len(n.main.words)); a++ {
			main, mainWide := n.main.lines(a)
			for b := min(1, len(n.sub.words)); b <= min(subLines, len(n.sub.words)); b++ {
				t := typeset{main: main, name: n}
				subWide := 0.0
				if b > 0 {
					t.sub, subWide = n.sub.lines(b)
				}
				for t.size = l.Name; t.size >= leastName*l.H && t.size > best.size; t.size -= l.H / 240 {
					t.small = max(subShare*t.size, leastSub*l.H)
					t.measure(mainWide, subWide)
					if t.w <= l.W && t.h <= h {
						best = t
						break
					}
				}
			}
		}
		if best.size > 0 {
			return best, nil
		}
		n = n.shorter()
	}
	return typeset{}, errors.New("the title is too long")
}

func (t *typeset) measure(mainWide, subWide float64) {
	m, s := t.name.main, t.name.sub
	t.w = mainWide * t.size
	t.first = m.rise * t.size
	last := t.first + float64(len(t.main)-1)*m.pitch()*t.size
	t.h = last + m.fall*t.size
	if len(t.sub) > 0 {
		t.w = max(t.w, subWide*t.small)
		t.subFirst = last + max(m.fall+0.14, 0.34)*t.size + s.rise*t.small
		t.h = t.subFirst + (float64(len(t.sub)-1)*s.pitch()+s.fall)*t.small
	}
}

// shorter is the name without its last word; nil when there is only one.
func (n *name) shorter() *name {
	cut := func(p phrase) phrase {
		words := append([]string(nil), p.words[:len(p.words)-1]...)
		last := &words[len(words)-1]
		*last = strings.TrimRight(*last, ",.;:-–—&") + "…"
		return newPhrase(words, p.space)
	}
	switch {
	case len(n.sub.words) > 1:
		return &name{n.main, cut(n.sub)}
	case len(n.sub.words) == 1:
		return &name{main: n.main}
	case len(n.main.words) > 1:
		return &name{main: cut(n.main)}
	}
	return nil
}

// draw puts the name on c, its top left corner at (x, y) in pixels.
func (t *typeset) draw(c *svgpic.Canvas, x, y, density float64, left bool) {
	set := func(p phrase, lines []string, size, first float64, col color.NRGBA) {
		for i, s := range lines {
			_, w := svgpic.Spaced(s, 0, 0, size, true, p.space)
			at := x
			if !left {
				at += (t.w - w) / 2 * density
			}
			shape, _ := svgpic.Spaced(s, at, y+(first+float64(i)*p.pitch()*size)*density, size*density, true, p.space)
			c.Fill(shape, col)
		}
	}
	set(t.name.main, t.main, t.size, t.first, white)
	set(t.name.sub, t.sub, t.small, t.subFirst, color.NRGBA{236, 236, 240, 255})
}
