package ui

import (
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The input's rows (slice M4.1c, docs/briefs/M4.1c.md): a line breaks
// between words, as the message pane breaks it.

// rowTexts are the texts of the rows of draft at width w, the cursor
// nowhere.
func rowTexts(draft string, w int) []string {
	rows, _, _ := inputLayout([]rune(draft), -1, w)
	var out []string
	for _, r := range rows {
		out = append(out, r.text)
	}
	return out
}

// C1 (B1).
func TestInputBreaksBetweenWords(t *testing.T) {
	for _, c := range []struct {
		draft string
		w     int
		rows  []string
	}{
		{"hello world", 8, []string{"hello ", "world"}},
		{"one two three", 8, []string{"one two ", "three"}},
		{"abcdefghij", 4, []string{"abcd", "efgh", "ij"}},
		{"ab cdefghijk", 6, []string{"ab ", "cdefgh", "ijk"}},
		{"well-known thing", 8, []string{"well-", "known ", "thing"}},
		{"ab 中中中", 6, []string{"ab 中", "中中"}},
		{"see (this)", 8, []string{"see ", "(this)"}},
		{"ab\tcd ef", 8, []string{"ab\tcd ", "ef"}},
		{"abc\tdefg", 6, []string{"abc\t", "defg"}},
		// A loaded tab that does not fit goes alone: the word stays (B2).
		{"ab cdefgh\tx", 10, []string{"ab cdefgh", "\tx"}},
		{"ab cdefgh\tx", 9, []string{"ab cdefgh", "\tx"}},
		{"ab cd    \tx", 6, []string{"ab cd    ", "\tx"}},
		{"one two\nthree", 5, []string{"one ", "two", "three", ""}},
	} {
		got := rowTexts(c.draft, c.w)
		if c.draft == "one two\nthree" {
			// "three" fills its row: the empty one is the cursor's alone.
			c.rows = c.rows[:3]
		}
		if !slices.Equal(got, c.rows) {
			t.Errorf("%q at %d: %q, want %q", c.draft, c.w, got, c.rows)
		}
	}
}

// C2 (B1): the rows start where the pane's lines do for the text they draw,
// for text without tabs, marks that have no base, flags paired anew, a
// character drawn as a space that is not the space bar's (U+2028, a mark on
// a space), or one dropped at a line's end.
func FuzzInputBreaksAsPane(f *testing.F) {
	for _, s := range []string{"", "hello world", "a  b   c", "      x", "well-known thing, (see) $(1) 100% ok?", "中文 中文中文 abc", "abc !\nx - 1", "e\u0301e\u0301 \u200bx", "👨‍👩‍👧 👨‍👩‍👧", "abcd  \uFEFF  ef"} {
		f.Add(s, uint8(0))
		f.Add(s, uint8(4))
	}
	f.Fuzz(func(t *testing.T, s string, w uint8) {
		width := int(w)%60 + 4
		s = strings.ReplaceAll(cleanTyped(s), "\t", " ")
		bare := false
		sanitize.Clusters(s, func(c string, _ int) bool {
			var marks sanitize.MarkRun
			bare = bare || c != "\n" && based(c, &marks) != c
			return true
		})
		if bare {
			t.Skip("a mark with no base")
		}
		var drawn []string
		for l := range strings.SplitSeq(s, "\n") {
			n := 0
			sanitize.Clusters(l, func(string, int) bool { n++; return true })
			units, from := inputUnits(l), 0
			if len(units) != n {
				t.Skip("clusters drawn as one")
			}
			for _, u := range units {
				if !u.space && strings.HasPrefix(lineDrawn(l[from:u.end]), " ") {
					t.Skip("drawn as a space")
				}
				from = u.end
			}
			if sanitize.LineTrim(lineDrawn(l)) != lineDrawn(l) {
				t.Skip("dropped at the end")
			}
			drawn = append(drawn, lineDrawn(l))
		}
		var got []string
		for _, r := range rowTexts(s, width) {
			got = append(got, strings.TrimRight(lineDrawn(r), " "))
		}
		var want []string
		for _, l := range render.PlainLines(strings.Join(drawn, "\n"), width) {
			want = append(want, strings.TrimRight(l, " "))
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%q at %d: input %q, pane %q", s, width, got, want)
		}
	})
}

// C3 (B2).
func TestInputSpacesAtBreak(t *testing.T) {
	for _, c := range []struct {
		draft  string
		w      int
		rows   []string
		hidden []int
	}{
		{"abcd efgh", 4, []string{"abcd ", "efgh"}, []int{1, 0}},
		{"ab    cd", 4, []string{"ab    ", "cd"}, []int{2, 0}},
		{"abc def", 4, []string{"abc ", "def"}, []int{0, 0}},
		{"      x", 4, []string{"      ", "x"}, []int{2, 0}},
		{"abcde !x", 5, []string{"abcde ", "!x"}, []int{1, 0}},
		{"ab cdef !x", 7, []string{"ab ", "cdef !x"}, []int{0, 0}},
	} {
		rows, _, _ := inputLayout([]rune(c.draft), -1, c.w)
		var got []string
		var hidden []int
		for _, r := range rows {
			got, hidden = append(got, r.text), append(hidden, r.hidden)
			if n := dimRange(r, 0, 0, nil).width(); n > c.w {
				t.Errorf("%q: row %q draws %d cells at %d", c.draft, r.text, n, c.w)
			}
		}
		if !slices.Equal(got, c.rows) || !slices.Equal(hidden, c.hidden) || strings.Join(got, "") != c.draft {
			t.Errorf("%q at %d: %q hidden %v, want %q %v", c.draft, c.w, got, hidden, c.rows, c.hidden)
		}
	}
	// On the screen, 42 cells of text: no `…`.
	m, _ := inputShell(Options{}, 44, 26)
	m.replaceText([]rune(strings.Repeat("a", 42) + "     " + strings.Repeat("b", 42) + " c"))
	screen := strings.Split(plainScreen(m), "\n")
	in := screen[len(screen)-4 : len(screen)-1]
	want := []string{"› " + strings.Repeat("a", 42), "  " + strings.Repeat("b", 42), "  c"}
	for i, l := range in {
		if strings.TrimRight(l, " ") != want[i] {
			t.Errorf("row %d: %q, want %q", i, l, want[i])
		}
	}
	checkGrid(t, m, 44, 26)
}

// C5 (B3).
func TestInputCursorAtBreak(t *testing.T) {
	for _, c := range []struct {
		draft          string
		pos, w, cr, cc int
	}{
		{"abcd efgh", 3, 4, 0, 3},
		{"abcd efgh", 4, 4, 0, 3}, // before the space that is not drawn
		{"abcd efgh", 5, 4, 1, 0},
		{"abc def", 3, 4, 0, 3}, // before a space that is drawn
		{"abc def", 4, 4, 1, 0},
		{"ab    cd", 2, 4, 0, 2},
		{"ab    cd", 3, 4, 0, 3},
		{"ab    cd", 4, 4, 0, 3},
		{"ab    cd", 5, 4, 0, 3},
		{"ab    cd", 6, 4, 1, 0},
		{"abcd ", 4, 4, 0, 3},
		{"abcd ", 5, 4, 1, 0},
		{"ab    ", 6, 4, 1, 0},
		{"abc ", 4, 4, 1, 0},
		{"ab ", 3, 4, 0, 3},
		{"abcd \nx", 5, 4, 1, 0},
	} {
		_, cr, cc := inputLayout([]rune(c.draft), c.pos, c.w)
		if cr != c.cr || cc != c.cc {
			t.Errorf("%q at %d, w %d: (%d,%d), want (%d,%d)", c.draft, c.pos, c.w, cr, cc, c.cr, c.cc)
		}
	}
	// Typed a key at a time over the edge, the cursor never goes up.
	for _, s := range []string{"abcde fgh", "abcd efgh ij", "aa bb-1 cc", "abcde !x", "ab    cdefghijklmn op", "see (this) $(1) now", "中中 中中中 a"} {
		for w := 3; w <= 10; w++ {
			last := 0
			rs := []rune(s)
			for n := 1; n <= len(rs); n++ {
				_, cr, _ := inputLayout(rs[:n], n, w)
				if cr < last {
					t.Errorf("%q at %d: up from row %d to %d", string(rs[:n]), w, last, cr)
				}
				last = cr
			}
		}
	}
}

// C6: a paste that asks is dim, and a mention in its style, on both sides
// of a break.
func TestInputStylesAcrossBreak(t *testing.T) {
	rows, _, _ := inputLayout([]rune("abcd    efgh"), -1, 6)
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	styled := func(r inputRow, from, to int, spans []runSpan) (out []string) {
		for _, s := range dimRange(r, from, to, spans) {
			switch s.st {
			case stFaint:
				out = append(out, "faint:"+s.text.String())
			case stPing:
				out = append(out, "ping:"+s.text.String())
			default:
				out = append(out, s.text.String())
			}
		}
		return out
	}
	for _, c := range []struct {
		from, to int
		spans    []runSpan
		first    []string
		second   []string
	}{
		{2, 10, nil, []string{"ab", "faint:cd  "}, []string{"faint:ef", "gh"}},
		{0, 0, []runSpan{{2, 10}}, []string{"ab", "ping:cd  "}, []string{"ping:ef", "gh"}},
	} {
		a, b := styled(rows[0], c.from, c.to, c.spans), styled(rows[1], c.from, c.to, c.spans)
		if !slices.Equal(a, c.first) || !slices.Equal(b, c.second) {
			t.Errorf("faint %d..%d spans %v: %q, %q", c.from, c.to, c.spans, a, b)
		}
	}
}

// C7: a long draft is laid out measuring each cluster a few times, whatever
// its text, and a row's undrawn spaces cost its drawing nothing.
func TestInputLayoutWork(t *testing.T) {
	const n = 256 << 10
	for name, d := range map[string]string{
		"words":          strings.Repeat("word ", n/5),
		"no spaces":      strings.Repeat("a", n),
		"all spaces":     strings.Repeat(" ", n),
		"words of a row": strings.Repeat(strings.Repeat("a", 39)+" ", n/40),
		"words past one": strings.Repeat(strings.Repeat("a", 30)+" ", n/31),
		"tabs":           strings.Repeat("abcdefg\t", n/8),
		"periods":        "a." + strings.Repeat(" ", n),
	} {
		_, _, _, measured := measuredLayout([]rune(d), 0, 40)
		if c := utf8.RuneCountInString(d); measured > 3*c {
			t.Errorf("%s: %d measures of %d characters", name, measured, c)
		}
	}
	rows, _, _ := inputLayout([]rune("ab"+strings.Repeat(" ", n)), 0, 40)
	if len(rows) != 1 || rows[0].hidden != n-38 {
		t.Fatalf("%d rows, %d hidden", len(rows), rows[0].hidden)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 10 {
		dimRange(rows[0], 0, 0, nil)
	}
	runtime.ReadMemStats(&after)
	if got := (after.TotalAlloc - before.TotalAlloc) / 10; got > 16<<10 {
		t.Errorf("drawing the row allocates %d bytes", got)
	}
}

// C8 (B4): at 40 columns a row holds 38 cells.
func TestRowEndKeysAtBreak(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, c := range []struct {
		name, text     string
		pos, home, end int
	}{
		{"a space", a(30) + " " + a(20), 5, 0, 30},
		{"the row under it", a(30) + " " + a(20), 40, 31, 51},
		{"several", a(36) + "     " + a(5), 5, 0, 40},
		{"under several", a(36) + "     " + a(5), 43, 41, 46},
		{"a word split", a(10) + " " + a(50), 20, 11, 48},
		{"its rest", a(10) + " " + a(50), 55, 49, 61},
	} {
		m, _ := inputShell(Options{}, 40, 30)
		m.replaceText([]rune(c.text))
		for key, want := range map[string]int{"home": c.home, "end": c.end} {
			m.setPos(c.pos)
			row := cursorRow(m)
			press41(m, key)
			if m.pos() != want || cursorRow(m) != row {
				t.Errorf("%s: %s at %d: %d on row %d, want %d on row %d", c.name, key, c.pos, m.pos(), cursorRow(m), want, row)
			}
		}
	}
}
