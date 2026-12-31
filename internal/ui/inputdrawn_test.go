package ui

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// drawnText is the text row r draws.
func drawnText(r inputRow) string {
	var b strings.Builder
	for _, s := range dimRange(r, 0, 0, nil) {
		b.WriteString(s.text.String())
	}
	return b.String()
}

// Characters that are not drawn join what is around them, a mark with no
// base after one gets a ◌, and a loaded tab counts from where they leave
// it: at each place the cursor can stand, its cell is the expected one (F1,
// F3), and a tap on a drawn cell gives the first rune of what is there.
func TestInputDrawnJoins(t *testing.T) {
	for name, c := range map[string]struct {
		s     string
		width int // the cells of the row
		cells []int
	}{
		"flags, U+FEFF":          {"\U0001F1FA\uFEFF\U0001F1F8x", 3, []int{0, 0, 0, 2, 3}},
		"flags, a mark":          {"\U0001F1FA\u06dd\U0001F1F8x", 3, []int{0, 0, 2, 3}},
		"emoji, U+FEFF":          {"\U0001F468\u200d\uFEFF\U0001F469x", 3, []int{0, 0, 0, 2, 3}},
		"emoji, a mark":          {"\U0001F468\u200d\u06dd\U0001F469x", 3, []int{0, 0, 2, 3}},
		"no base after a mark":   {"a\u06dd\u0301b", 3, []int{0, 1, 2, 3}},
		"no base after U+FEFF":   {"a\uFEFF\u0301b", 3, []int{0, 1, 1, 2, 3}},
		"a mark on U+2028":       {"a\u2028\u0301b", 3, []int{0, 1, 1, 2, 3}},
		"a mark, then a tab":     {"\u06dd1\tx", 5, []int{0, 1, 4, 5}},
		"U+2028, then a tab":     {"x\u2028\ty", 5, []int{0, 1, 2, 4, 5}},
		"U+0D4E before a tab":    {"a\u0d4e\tb", 5, []int{0, 1, 1, 4, 5}},
		"U+0D4E before two tabs": {"a\u0d4e\t\tb", 9, []int{0, 1, 1, 4, 8, 9}},
		"U+0D4E at the end":      {"a\u0d4e", 1, []int{0, 1, 1}},
		"ZWJ at the end":         {"a\u200d", 1, []int{0, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			m := NewShell(oneServer(), Options{})
			m.draft = []rune(c.s) // as an edit loads it, tabs and all
			bounds := m.bounds()
			var cells []int
			for _, pos := range bounds {
				rows, cr, cc := inputLayout(m.draft, pos, 40)
				if len(rows) != 1 || cr != 0 {
					t.Fatalf("%d rows", len(rows))
				}
				cells = append(cells, cc)
			}
			if !slices.Equal(cells, c.cells) {
				t.Errorf("cursor cells %v, want %v", cells, c.cells)
			}
			rows, _, _ := inputLayout(m.draft, 0, 40)
			if n := dimRange(rows[0], 0, 0, nil).width(); n != c.width {
				t.Errorf("draws %d cells (%q), want %d", n, drawnText(rows[0]), c.width)
			}
			for i, pos := range bounds[:len(bounds)-1] {
				if c.cells[i+1] == c.cells[i] {
					continue // nothing drawn here
				}
				first := slices.Index(c.cells, c.cells[i])
				if got := rowPlace(rows, 0, c.cells[i]); got != bounds[first] && got != pos {
					t.Errorf("tap on cell %d: rune %d, want %d", c.cells[i], got, bounds[first])
				}
			}
		})
	}
}

// F2, F3: the draft keeps the marks, U+2028 and U+FEFF, which are sent as
// typed; the cursor's places, Backspace and Delete are by its clusters.
func TestInputMarksStayInDraft(t *testing.T) {
	const s = "a\u06dd1\u2028b\uFEFFc"
	m, out := inputShell(Options{}, 100, 30)
	m.insert(s)
	if got, want := m.bounds(), []int{0, 1, 3, 4, 5, 6, 7}; !slices.Equal(got, want) {
		t.Errorf("bounds %v, want %v", got, want)
	}
	keys(m, "enter")
	if len(out.posts) != 1 || out.posts[0].Text != s {
		t.Fatalf("sent %+v, want %q", out.posts, s)
	}
	for _, c := range []struct {
		key, want string
		pos       int
	}{
		{"backspace", "a\u2028b", 3},
		{"delete", "a\u2028b", 1},
		{"backspace", "a\u06dd1b", 4},
		{"delete", "a\u06dd1b", 3},
	} {
		m, _ := inputShell(Options{}, 100, 30)
		m.insert("a\u06dd1\u2028b")
		m.setPos(c.pos)
		press41(m, c.key)
		if got := string(m.draft); got != c.want {
			t.Errorf("%s at %d: %q, want %q", c.key, c.pos, got, c.want)
		}
	}
}

// F4: a U+2028 that does not fit starts the next row, where it takes a cell;
// a space there is left undrawn.
func TestInputLineSeparatorAtRowEnd(t *testing.T) {
	for _, c := range []struct {
		s    string
		rows []string
	}{
		{"abcd\u2028e", []string{"abcd", "\u2028e"}},
		{"abcd\u2029", []string{"abcd", "\u2029"}},
		{"a bc\u2028d", []string{"a bc", "\u2028d"}},
		{"abc\u2028d", []string{"abc\u2028", "d"}},
		{"abcd e", []string{"abcd ", "e"}},
		{"abcd\u06dd e", []string{"abcd\u06dd ", "e"}}, // the space bar's, one character with the mark
		{"abc\u06dd e", []string{"abc\u06dd ", "e"}},
	} {
		if got := rowTexts(c.s, 4); !slices.Equal(got, c.rows) {
			t.Errorf("%q: rows %q, want %q", c.s, got, c.rows)
		}
	}
	rows, cr, cc := inputLayout([]rune("abcd\u2028e"), 5, 4)
	if cr != 1 || cc != 1 || rows[1].hidden != 0 {
		t.Errorf("after U+2028: %d,%d", cr, cc)
	}
}

// Flags that a U+FEFF pairs anew are one piece: a style that starts inside
// it does not draw its halves apart, and a row's end (rowEnds) is before it.
func TestInputPieceNotSplit(t *testing.T) {
	const flag = "\U0001F1FA\uFEFF\U0001F1F8"
	r := inputRow{text: flag + "x"}
	for _, l := range []line{dimRange(r, 2, 3, nil), dimRange(r, 0, 0, []runSpan{{2, 4}})} {
		if n := l.width(); n != 3 {
			t.Errorf("styled inside the piece: %d cells, want 3", n)
		}
	}
	rows, _, _ := inputLayout([]rune("ab"+flag+"cd"), -1, 4)
	if _, end := rowEnds(rows, 0); len(rows) != 2 || end != 2 {
		t.Errorf("rows %d, the first ends at %d, want 2", len(rows), end)
	}
}

// F3: in flags that a U+FEFF pairs anew, the cursor shows at the flag it is
// in, a tap on a flag gives the first place that shows there, and End on a
// row that goes on stops at the last one; so also for other pieces.
func TestInputPlacesInPiece(t *testing.T) {
	const ri = "\U0001F1FA"
	flags := []rune(ri + "\uFEFF" + strings.Repeat(ri, 12))
	var cells, taps []int
	m := NewShell(oneServer(), Options{})
	m.draft = flags
	for _, p := range m.bounds() {
		_, _, cc := inputLayout(flags, p, 40)
		cells = append(cells, cc)
	}
	if want := []int{0, 0, 0, 2, 4, 6, 8, 10, 14}; !slices.Equal(cells, want) {
		t.Errorf("cursor cells %v, want %v", cells, want)
	}
	rows, _, _ := inputLayout(flags, -1, 40)
	for x := 0; x < 14; x += 2 {
		taps = append(taps, rowPlace(rows, 0, x))
	}
	if want := []int{0, 4, 6, 8, 10, 12, 12}; !slices.Equal(taps, want) { // no place shows at the last letter
		t.Errorf("taps %v, want %v", taps, want)
	}
	rows, _, _ = inputLayout(flags, -1, 10)
	if _, end := rowEnds(rows, 0); len(rows) != 2 || end <= rows[0].off+2 {
		t.Errorf("%d rows, End of the first at %d", len(rows), end)
	}
	for _, s := range []string{
		string(flags),
		"ab " + string(flags) + "\u06dd" + strings.Repeat(ri, 9) + " cd",
		"a\uFEFF" + ri + "\uFEFF" + strings.Repeat(ri+ri+"\uFEFF", 9),
		strings.Repeat("\U0001F468\u200d\uFEFF", 9) + "ab",
		strings.Repeat("\u0d4e\uFEFF", 9) + string(flags),
		"aa b\uFEFF\u0d4e\u0d4e\u200d\uFEFF\u2028cd", // Line drops the letters at the row's end
	} {
		m.draft = []rune(s)
		for w := 2; w < 40; w++ {
			rows, _, _ := inputLayout(m.draft, -1, w)
			for k := range rows {
				if err := placesAsDrawn(m.draft, m.bounds(), rows, k, w); err != "" {
					t.Fatalf("%q at %d: %s", s, w, err)
				}
			}
		}
	}
}

// A character not drawn among the spaces that do not fit stays there with
// them: it starts no row, and neither do the spaces after it (M4.1c, B2).
func TestInputUndrawnAmongSpaces(t *testing.T) {
	for _, c := range []struct {
		s      string
		rows   []string
		hidden int
	}{
		{"abcd  \uFEFF  ef", []string{"abcd  \uFEFF  ", "ef"}, 7},
		{"abcd \uFEFF", []string{"abcd \uFEFF"}, 4},
		{"abcd \uFEFFef", []string{"abcd \uFEFF", "ef"}, 4},
		{"abcd \u200bef", []string{"abcd ", "\u200bef"}, 1}, // drawn, of no cells
	} {
		rows, _, _ := inputLayout([]rune(c.s), -1, 4)
		if got := rowTexts(c.s, 4); !slices.Equal(got, c.rows) || rows[0].hidden != c.hidden {
			t.Errorf("%q: rows %q, %d hidden, want %q, %d", c.s, got, rows[0].hidden, c.rows, c.hidden)
		}
	}
}

// F5: the work stays a few measures of each character for drafts of marks,
// also in a wide row, and where a cluster drawn as one, or a run of flags,
// is as long as the draft (a letter such as U+0D4E joins what follows).
func TestInputLayoutWorkMarks(t *testing.T) {
	const n = 64 << 10
	const ri = "\U0001F1FA"
	for name, d := range map[string]string{
		"marks":            strings.Repeat("\u06dd1", n),
		"separators":       strings.Repeat("ab\u2028", n),
		"flags apart":      strings.Repeat(ri+"\uFEFF", n),
		"one piece":        "\U0001F468" + strings.Repeat("\u200d\uFEFF\U0001F468", n),
		"trailing":         strings.Repeat("\u0d4e\uFEFF", n),
		"flags anew":       strings.Repeat(ri+"\uFEFF"+strings.Repeat(ri, 63), n/32),
		"one run of flags": ri + "\uFEFF" + strings.Repeat(ri, n),
		"letters, flags":   strings.Repeat("\u0d4e\uFEFF", n) + ri + "\uFEFF" + strings.Repeat(ri, 501),
		"spaces, undrawn":  "ab" + strings.Repeat(" \uFEFF", n),
	} {
		for _, w := range []int{2, 40, 200, 500} {
			_, _, _, measured := measuredLayout([]rune(d), 0, w)
			if c := utf8.RuneCountInString(d); measured > 4*c {
				t.Errorf("%s at %d: %d measures of %d characters", name, w, measured, c)
			}
		}
	}
}

// F1: every rune, at a row's start, inside it and at its end, is measured
// as it is drawn.
func TestInputMeasuresEveryRuneAsDrawn(t *testing.T) {
	bad := 0
	for r := rune(0); r <= unicode.MaxRune && bad < 10; r++ {
		// A draft holds no line break inside a row and no control (a row's
		// Line would read an escape sequence).
		if !utf8.ValidRune(r) || (unicode.IsControl(r) && r != '\t') {
			continue
		}
		s := []rune{r, 'a', r, '1', r}
		rows, cr, cc := inputLayout(s, len(s), 80)
		if n := dimRange(rows[0], 0, 0, nil).width(); len(rows) != 1 || cr != 0 || cc != n {
			t.Errorf("%U: cursor at %d, drawn %d cells (%q)", r, cc, n, drawnText(rows[0]))
			bad++
		}
	}
}

// F1: a mention after a mark is drawn in its style, and the completion list
// stands at the drawn column, as if the mark were not there.
func TestInputMentionAndListAfterMark(t *testing.T) {
	type drawn struct {
		text string
		st   style
	}
	look := func(s string) (segs []drawn, col, cursor int) {
		m, _, _ := mentionShell(Options{}, 100, 30, "bob")
		m.insert(s)
		lines, cc, _ := m.inputLines(100, 30)
		for _, g := range lines[0] {
			segs = append(segs, drawn{g.text.String(), g.st})
		}
		g, _, ok := m.compPlace(m.compSet(), 100, 30)
		if !ok {
			t.Fatalf("%q: no list", s)
		}
		return segs, g.x, cc
	}
	for _, c := range []struct{ marked, plain string }{
		{"ab\u06dd12 @bob @b", "ab12 @bob @b"},
		{"ab\u2028cd @bob\uFEFF @b", "ab cd @bob @b"},
		{"ab \u06dd@bob @b", "ab @bob @b"}, // one character with the @
	} {
		segs, col, cc := look(c.marked)
		wantSegs, wantCol, wantCC := look(c.plain)
		if !slices.ContainsFunc(segs, func(d drawn) bool { return d.st == stPing && d.text == "@bob" }) {
			t.Errorf("%q: no mention in %v", c.marked, segs)
		}
		if col != wantCol || cc != wantCC {
			t.Errorf("%q: list at %d, cursor %d; without the marks %d, %d (%v, %v)", c.marked, col, cc, wantCol, wantCC, segs, wantSegs)
		}
	}
}

// F1: a run of flags that a character not drawn pairs anew breaks onto
// further rows, all of it in view, whatever is around it.
func TestInputFlagsPairedAnewWrap(t *testing.T) {
	const ri = "\U0001F1FA"
	for name, s := range map[string]string{
		"even":       ri + "\uFEFF" + strings.Repeat(ri, 12),
		"odd":        ri + "\uFEFF" + strings.Repeat(ri, 13),
		"a mark":     ri + "\u06dd" + strings.Repeat(ri, 12),
		"text first": "abc " + ri + "\uFEFF" + strings.Repeat(ri, 12) + " de",
		"twice":      ri + "\uFEFF" + strings.Repeat(ri, 13) + "\uFEFF" + strings.Repeat(ri, 15) + "x",
	} {
		for _, w := range []int{4, 5, 10, 11} {
			d := []rune(s)
			rows, _, _ := inputLayout(d, -1, w)
			if err := wholeRows(rows, d); err != "" {
				t.Fatalf("%s at %d: %s", name, w, err)
			}
			for _, r := range rows {
				if n := dimRange(r, 0, 0, nil).width(); n > w {
					t.Errorf("%s at %d: row %q draws %d cells", name, w, r.text, n)
				}
			}
			m := NewShell(oneServer(), Options{})
			m.draft = d
			bounds := m.bounds()
			for k, r := range rows {
				if !slices.Contains(bounds, r.off) {
					t.Errorf("%s at %d: row %d starts inside a character, at %d", name, w, k, r.off)
				}
				if _, cr, cc := inputLayout(d, r.off, w); cr != k || cc != 0 {
					t.Errorf("%s at %d: the start of row %d shows at %d,%d", name, w, k, cr, cc)
				}
			}
		}
	}
}

// F1: the flag letter after a run cut into rows stays off the run's last
// row, though it has room: there the two would pair.
func TestInputFlagAfterCutRun(t *testing.T) {
	const ri = "\U0001F1FA"
	s := ri + "\uFEFF" + strings.Repeat(ri, 7) + "\uFEFF" + ri
	want := []string{ri + "\uFEFF" + strings.Repeat(ri, 4), strings.Repeat(ri, 3), "\uFEFF" + ri}
	if got := rowTexts(s, 6); !slices.Equal(got, want) {
		t.Errorf("rows %+q, want %+q", got, want)
	}
}

// F1: a letter that joins the space after it (U+0D4E), before a loaded tab:
// between two tabs, and where a style's edge is at the tab.
func TestInputLetterBeforeTab(t *testing.T) {
	for s, want := range map[string]int{"\t\u0d4e\ty": 9, "a\u0d4e\tb": 5, "\t\u0d4e\t\u0d4e\ty": 13,
		"a\u0d4e\uFEFF\u06dd\tb": 5} {
		d := []rune(s)
		rows, _, cc := inputLayout(d, len(d), 40)
		if n := dimRange(rows[0], 0, 0, nil).width(); n != want || cc != want {
			t.Errorf("%q: draws %d cells, cursor %d, want %d", s, n, cc, want)
		}
		for i := range d {
			if n := dimRange(rows[0], i, len(d), nil).width(); n != want {
				t.Errorf("%q faint from %d: %d cells, want %d", s, i, n, want)
			}
		}
	}
}

// F1: marks past the most that are drawn on one base take no cells.
func TestInputMeasuresManyMarks(t *testing.T) {
	bad := 0
	for r := rune(0); r <= unicode.MaxRune && bad < 10; r++ {
		if !unicode.Is(unicode.M, r) {
			continue
		}
		for _, base := range []string{"a", "\u4e2d", "\u1000", "\uFEFF"} {
			d := []rune(base + strings.Repeat(string(r), 40) + "b")
			rows, _, cc := inputLayout(d, len(d), 200)
			if n := dimRange(rows[0], 0, 0, nil).width(); cc != n {
				t.Errorf("%q and 40 of %U: cursor at %d, drawn %d cells", base, r, cc, n)
				bad++
			}
		}
	}
}

// On a full row that ends in a character not drawn, End stops before the
// last one drawn; on a row with room, before the one not drawn.
func TestInputEndBeforeDrawn(t *testing.T) {
	for _, c := range []struct {
		s          string
		w, end, at int
	}{
		{"abcd\uFEFFef", 4, 3, 3},
		{"abcd\u200bef", 4, 3, 3},
		{"abc\u200bdefg", 5, 3, 3},
		{"abcd ef", 4, 4, 3},
	} {
		rows, _, _ := inputLayout([]rune(c.s), -1, c.w)
		if _, end := rowEnds(rows, 0); end != c.end {
			t.Errorf("%q: End at %d, want %d", c.s, end, c.end)
		}
		if got := rowPlace(rows, 0, c.w+3); got != c.end {
			t.Errorf("%q: a tap past the text at %d, want %d", c.s, got, c.end)
		}
		if _, cr, cc := inputLayout([]rune(c.s), c.end, c.w); cr != 0 || cc != c.at {
			t.Errorf("%q: End shows at %d,%d, want 0,%d", c.s, cr, cc, c.at)
		}
	}
}
