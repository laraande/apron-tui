package render

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Card is a shared file, an `upload` embed (§4.8.4), drawn in place of its
// label (design §8.10; slice M3.12a, docs/briefs/M3.12a.md).
type Card struct {
	// Title is what the file is called, never empty (B2). Type is its
	// media type, "" for none (B3). Desc is its description, "" for none.
	Title, Type, Desc sanitize.Safe
	// Pending is a file with no address yet: `uploading…` stands where
	// the hint `o: link` is (B4).
	Pending bool
	// After is the number of Message.Labels drawn before the card.
	After int
	// Preview is the hint that names the key for the image previews of the
	// card's message, `p: preview` and the like, "" for none (M3.12c2,
	// docs/briefs/M3.12c2.md, B1, B11). A pending card shows none, and nor
	// does View.
	Preview string
	// Why says why the card's picture did not load by itself, `large` and
	// the like, after Preview and never without it (M4.3a, B17). It goes
	// before the title is cut.
	Why string
}

// CardSpan is the rows of one card in the lines Body returns: from Start up
// to End, its description's row included (M3.12c2, B13).
type CardSpan struct {
	Start, End int
	// Hint is Card.Preview where the card's first row draws it, in the
	// cells from From up to To of that line, the gutter's included; all
	// three are zero where it draws none (M3.12c3,
	// docs/briefs/M3.12c3.md, B3).
	Hint     string
	From, To int
}

const (
	// cardHint names the key that lists a finished file's address.
	cardHint = "o: link"
	// cardTitleMin is the fewest cells the title is left with beside the
	// hint; with fewer the hint goes (B5).
	cardTitleMin = 4
	// cardIndent puts the description under the title (B6).
	cardIndent = "  "
)

// cardLines are c's rows behind gutter. With no gutter (View) there is no
// hint, since `o` does nothing there, and nothing is cut: title and
// description wrap (B10). Otherwise the card is one row, and a second for
// a description, whatever the size of its strings. The CardSpan says where
// the first row has the hint of the previews, its Start and End unset.
func cardLines(c Card, o Options, gutter []span) ([]Line, CardSpan) {
	g := o.glyphs()
	view := gutter == nil
	title := c.Title.String()
	var typ, tail, pv, bare string
	if t := c.Type.String(); t != "" {
		typ = g.cardSep + t
	}
	switch {
	case c.Pending:
		tail = "  " + g.uploading
	case !view:
		tail = "  " + cardHint
		if c.Preview != "" {
			bare = "  " + c.Preview
			pv = bare
			if c.Why != "" {
				pv += g.cardSep + c.Why
			}
			tail = pv + g.cardSep + cardHint
		}
	}
	var hint CardSpan
	if !view {
		title, typ, tail = fitCard(title, typ, tail, pv, bare, o, gutter)
		// M3.12c3, B3: fitCard drops the hint whole or keeps it at tail's
		// start. M4.3a, B17: the reason is part of it for a tap.
		words := strings.TrimPrefix(pv, "  ")
		if pv != "" && !strings.HasPrefix(tail, pv) {
			words = c.Preview
		}
		if pv != "" && strings.HasPrefix(tail, bare) {
			from := spansWidth(gutter) + sanitize.StringWidth(g.file) +
				sanitize.StringWidth(title) + sanitize.StringWidth(typ) + len("  ")
			if to := from + sanitize.StringWidth(words); to <= o.width() {
				hint = CardSpan{Hint: words, From: from, To: to}
			}
		}
	}
	first := slices.DeleteFunc([]span{{g.file, attrMark}, {title, attrBold}, {typ, attrMark}, {tail, attrMark}},
		func(s span) bool { return s.text == "" })
	var out []Line
	if view {
		// The glyph goes with the title's start: as text, the space after
		// it would be the one place to break before a long name.
		var glyph []span
		if o.width()-sanitize.StringWidth(g.file) >= minContent {
			glyph, first = first[:1], first[1:]
		}
		out = wrap(first, o.width(), glyph, nil, wordWrap)
	} else {
		out = []Line{cut(Line{spans: append(clone(gutter), first...)}, o.width(), g.ellipsis)}
	}
	desc := c.Desc.String()
	if strings.TrimSpace(desc) == "" {
		return out, hint
	}
	indent := append(clone(gutter), span{cardIndent, 0})
	if view {
		return append(out, wrap([]span{{desc, attrMark}}, o.width(), indent, indent, wordWrap)...), hint
	}
	row := Line{spans: append(indent, span{desc, attrMark})}
	return append(out, cut(row, o.width(), g.ellipsis)), hint
}

// fitCard fits the first row's pieces to the width: the type goes first,
// then the title is cut; the hint stays unless it would leave the title
// fewer than cardTitleMin cells (B5). With pv, the hint of the previews
// alone, `o: link` goes before the title is cut, and pv where it would
// leave the title under cardTitleMin cells (M3.12c2, B11). pv may end in a
// reason, which goes after `o: link` and before the title is cut, leaving
// bare (M4.3a, B17).
func fitCard(title, typ, tail, pv, bare string, o Options, gutter []span) (string, string, string) {
	g := o.glyphs()
	room := o.width() - spansWidth(gutter) - sanitize.StringWidth(g.file)
	tw, tailW := sanitize.StringWidth(title), sanitize.StringWidth(tail)
	if tw+sanitize.StringWidth(typ)+tailW <= room {
		return title, typ, tail
	}
	if tw+tailW <= room {
		return title, "", tail
	}
	if pv != "" {
		tail, tailW = pv, sanitize.StringWidth(pv)
		if tw+tailW <= room {
			return title, "", tail
		}
		tail, tailW = bare, sanitize.StringWidth(bare)
		if tw+tailW <= room {
			return title, "", tail
		}
	}
	if room-tailW >= cardTitleMin {
		room -= tailW
	} else {
		tail = ""
	}
	l := cut(Line{spans: []span{{title, attrBold}}}, max(room, 0), g.ellipsis)
	return l.Text(), "", tail
}
