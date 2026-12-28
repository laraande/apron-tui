package render

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// cardParts is what a card's first row holds, for the checks below.
func cardParts(c Card, o Options) (row string, rows []Line) {
	rows = Body(Message{Cards: []Card{c}}, o)
	return rows[0].Text(), rows
}

// M3.12a C5 (B5): at every width the first row is one row within the
// width; the type goes before the title is cut; the hint, or `uploading…`,
// is there whenever 4 cells are left for the title beside it.
func TestCardWidthProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := []string{"a", "demo", "日本語", "👩\u200d💻", " ", ".", "verylongwordwithoutanybreak", "é", "-"}
	pick := func(n int) string {
		var b strings.Builder
		for range n {
			b.WriteString(words[r.IntN(len(words))])
		}
		return b.String()
	}
	for i := range 4000 {
		o := Options{Width: 8 + i%113, ASCII: i%2 == 0}
		c := Card{Title: sanitize.Ident("f" + pick(r.IntN(14))), Pending: i%3 == 0}
		if i%4 != 0 {
			c.Type = sanitize.Ident("video/" + pick(r.IntN(6)))
		}
		if i%5 == 0 {
			c.Desc = sanitize.LineCells("d"+pick(r.IntN(30)), 1024)
		}
		// M3.12c2, B11: the hint of the previews, on a finished file.
		if !c.Pending {
			c.Preview = []string{"", "p: preview", "p: close", "p: try again"}[r.IntN(4)]
		}
		row, rows := cardParts(c, o)
		g := o.glyphs()
		want := 1
		if c.Desc.String() != "" {
			want = 2
		}
		if len(rows) != want {
			t.Fatalf("width %d: %d rows for %+v", o.Width, len(rows), c)
		}
		for _, l := range rows {
			if l.Width() > o.width() {
				t.Fatalf("width %d: %d cells: %q", o.Width, l.Width(), l.Text())
			}
		}
		hint := cardHint
		if c.Pending {
			hint = g.uploading
		}
		room := o.width() - sanitize.StringWidth(g.gutter) - sanitize.StringWidth(g.file)
		tw, full := sanitize.StringWidth(c.Title.String()), true // full: with `o: link`, or no hint of the previews
		if c.Preview != "" {
			// `o: link` goes before the title is cut, and only then.
			if both := c.Preview + g.cardSep + cardHint; tw+2+sanitize.StringWidth(both) <= room {
				hint = both
			} else {
				hint = c.Preview
			}
		}
		tail := 2 + sanitize.StringWidth(hint)
		if c.Preview != "" && hint == c.Preview {
			full = false
		}
		if wantHint := tw+tail <= room || room-tail >= cardTitleMin; wantHint != strings.HasSuffix(row, "  "+hint) {
			t.Fatalf("width %d, room %d, title %d cells: hint %v, want %v: %q", o.Width, room, tw, !wantHint, wantHint, row)
		}
		whole := strings.Contains(row, g.file+c.Title.String())
		typed := c.Type.String() != "" && strings.Contains(row, g.cardSep+c.Type.String())
		if typed && !whole {
			t.Fatalf("width %d: the type beside a cut title: %q", o.Width, row)
		}
		if fits := tw+sanitize.StringWidth(g.cardSep+c.Type.String())+tail <= room && full; c.Type.String() != "" && fits != typed {
			t.Fatalf("width %d: type %v, want %v: %q", o.Width, typed, fits, row)
		}
	}
}

// M3.12a C10 (B10): the view's card has no hint and cuts nothing.
func TestCardView(t *testing.T) {
	c := Card{Title: sanitize.Ident("a long title of a file that has to wrap"), Type: sanitize.Ident("video/mp4"),
		Desc: sanitize.IdentCells(strings.Repeat("words ", 400)+"END", 1024)}
	for _, pending := range []bool{false, true} {
		c.Pending = pending
		var b []string
		for _, l := range View(Message{Cards: []Card{c}}, Options{Width: 20}) {
			if l.Width() > 20 {
				t.Errorf("too wide: %q", l.Text())
			}
			b = append(b, strings.TrimSpace(l.Text()))
		}
		all := strings.Join(b, " ")
		if !strings.Contains(all, "a long title of a file that has to wrap · video/mp4") ||
			strings.Contains(all, "o: link") || strings.Contains(all, "uploading…") != pending {
			t.Errorf("pending %v: %q", pending, all)
		}
		// The description is over 1024 cells: cut, whatever wraps it.
		if strings.Contains(all, "END") || !strings.HasSuffix(all, "…") {
			t.Errorf("description not cut: %q", all)
		}
	}
}

// M3.12a (B10): the glyph stays beside a name with no place to break.
func TestCardViewLongName(t *testing.T) {
	name := "Screenshot_20261226_091500_com_example_application"
	var got []string
	for _, l := range View(Message{Cards: []Card{{Title: sanitize.Ident(name)}}}, Options{Width: 44}) {
		got = append(got, l.Text())
	}
	if want := []string{"▤ " + name[:42], name[42:]}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// M3.12a (B10): over random cards and widths, the view's rows stay within
// the width and lose nothing, and the glyph is not alone on its row where
// there is room beside it.
func TestCardViewProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	words := []string{"a", "demo", "日本語", "👩\u200d💻", " ", ".", "verylongwordwithoutanybreak", "é", "-", "_"}
	pick := func(n int) string {
		var b strings.Builder
		for range n {
			b.WriteString(words[r.IntN(len(words))])
		}
		return b.String()
	}
	bare := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	for i := range 4000 {
		o := Options{Width: 8 + i%113, ASCII: i%2 == 0}
		g := o.glyphs()
		c := Card{Title: sanitize.Ident(pick(1+r.IntN(14)) + "f"), Pending: i%3 == 0}
		want := g.file + c.Title.String()
		if i%4 != 0 {
			c.Type = sanitize.Ident("video/" + pick(r.IntN(6)))
			want += g.cardSep + c.Type.String()
		}
		if c.Pending {
			want += g.uploading
		}
		if i%5 != 0 {
			c.Desc = sanitize.LineCells("d"+pick(r.IntN(60)), 1024)
			want += c.Desc.String()
		}
		var got strings.Builder
		lines := View(Message{Cards: []Card{c}}, o)
		for _, l := range lines {
			if l.Width() > o.width() {
				t.Fatalf("width %d: %d cells: %q", o.Width, l.Width(), l.Text())
			}
			got.WriteString(l.Text())
		}
		if bare(got.String()) != bare(want) {
			t.Fatalf("width %d: got %q, want %q", o.Width, bare(got.String()), bare(want))
		}
		if o.width()-sanitize.StringWidth(g.file) >= minContent && strings.TrimSpace(lines[0].Text()) == strings.TrimSpace(g.file) {
			t.Fatalf("width %d: the glyph is alone on its row: %q", o.Width, c.Title)
		}
	}
}

// M3.12a C17 (B5, B6): in the pane a card is at most two rows, whatever
// the size of its strings.
func TestCardRows(t *testing.T) {
	long := strings.Repeat("x y ", 1<<16)
	c := Card{Title: sanitize.Ident(long), Type: sanitize.Ident(long), Desc: sanitize.IdentCells(long, 1024)}
	for _, w := range []int{8, 44, 100, 2000} {
		if n := len(Body(Message{Cards: []Card{c}}, Options{Width: w})); n != 2 {
			t.Errorf("width %d: %d rows", w, n)
		}
	}
}

// M3.12a C7 (B7): cards and labels keep their order, after the text; a
// card's description is dim and under its title.
func TestCardOrder(t *testing.T) {
	m := Message{Text: "hello", Labels: []sanitize.Safe{sanitize.Ident("image: a"), sanitize.Ident("image: b")},
		Cards: []Card{
			{Title: sanitize.Ident("one")},
			{Title: sanitize.Ident("two"), Desc: sanitize.Ident("about two"), After: 1},
			{Title: sanitize.Ident("three"), After: 2},
		}}
	var got []string
	for _, l := range Body(m, Options{Width: 40}) {
		got = append(got, l.Text())
	}
	want := []string{"▏ hello", "▏ ▤ one  o: link", "▏ [image: a]", "▏ ▤ two  o: link", "▏   about two", "▏ [image: b]", "▏ ▤ three  o: link"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// M3.12c2 C13 (B11): the first row by width, from all of it to the title
// alone, with each hint: the type goes first, then `o: link`, then the
// title is cut, and the hint goes where fewer than 4 cells are left.
func TestCardPreviewHintByWidth(t *testing.T) {
	const name, typ = "photo-of-the-lab.png", "image/png"
	for _, ascii := range []bool{false, true} {
		o := Options{ASCII: ascii}
		g := o.glyphs()
		for _, hint := range []string{"p: preview", "p: close", "p: try again"} {
			head := g.gutter + g.file
			both := "  " + hint + g.cardSep + cardHint
			one := "  " + hint
			width := func(s string) int { return sanitize.StringWidth(s) }
			full := width(head + name + g.cardSep + typ + both)
			for w := full + 2; w >= width(head)+1; w-- {
				o.Width = w
				row, _ := cardParts(Card{Title: sanitize.Ident(name), Type: sanitize.Ident(typ), Preview: hint}, o)
				room := w - width(head)
				var want string
				switch {
				case w >= full:
					want = head + name + g.cardSep + typ + both
				case room >= width(name+both):
					want = head + name + both
				case room >= width(name+one):
					want = head + name + one
				case room-width(one) >= cardTitleMin:
					if !strings.HasSuffix(row, one) || !strings.Contains(row, g.ellipsis) {
						t.Errorf("ascii %v, %d, %q: %q, want a cut title and the hint", ascii, w, hint, row)
					}
					continue
				default:
					if strings.Contains(row, hint) || strings.Contains(row, cardHint) {
						t.Errorf("ascii %v, %d, %q: %q, want the title alone", ascii, w, hint, row)
					}
					continue
				}
				if row != want {
					t.Errorf("ascii %v, %d, %q: %q, want %q", ascii, w, hint, row, want)
				}
			}
		}
	}
}

// M3.12c3 (B3): for each of these cards at each width, the cells a CardSpan names
// hold the hint as the first row draws it, and it names none where the row
// draws none.
func TestCardHintCells(t *testing.T) {
	titles := []string{"a", "report.pdf", "写真の名前", "p: preview", strings.Repeat("long name ", 12), "e\u0301 👩‍👩‍👧"}
	for _, title := range titles {
		for _, typ := range []string{"", "image/png"} {
			for w := 8; w <= 100; w++ {
				for _, hint := range []string{"p: preview", "p: close", "p: try again"} {
					var cards []CardSpan
					o := Options{Width: w, Cards: &cards}
					lines := Body(Message{Cards: []Card{{Title: sanitize.Ident(title), Type: sanitize.Ident(typ), Preview: hint}}}, o)
					s := cards[0]
					row := lines[s.Start].Text()
					if s.Hint == "" {
						if s.From != 0 || s.To != 0 || strings.Contains(row, "  "+hint) {
							t.Errorf("%q at %d: no cells for %q", title, w, row)
						}
						continue
					}
					if got := ansi.Cut(row, s.From, s.To); got != hint || s.Hint != hint {
						t.Errorf("%q at %d: cells %d to %d hold %q of %q", title, w, s.From, s.To, got, row)
					}
				}
			}
		}
	}
}
