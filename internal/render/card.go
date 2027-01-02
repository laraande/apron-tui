package render

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Card is an embed drawn as a card in place of its label (design §8.10): a
// shared file, an `upload` (§4.8.4; slice M3.12a, docs/briefs/M3.12a.md),
// or, with Other, any other but an `append` (slice M4.6a,
// docs/briefs/M4.6a.md).
type Card struct {
	// Other is a card of an embed that is no file: its title is followed by
	// Kind, Host and, with Link, the hint `o: link`, each after two blanks
	// (M4.6a, B4). Kind is "" where its name is left out (B5), Host where
	// the card shows none (B6). The fields below about a file stay unset.
	Other      bool
	Kind, Host sanitize.Safe
	Link       bool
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
	// cardGap stands before each piece after the title of a card that is no
	// file's: a title holds no two blanks in a row, nor do stand-ins draw it
	// with two (internal/ui, standInTitle). Some fonts may draw as nothing a
	// character that sanitize.Ident keeps, such as U+1D159: there only the
	// title's bold tells its end from a host (M4.6a, B4).
	cardGap = "  "
	// cardTitleMin is the fewest cells the title is left with beside the
	// hint; with fewer the hint goes (B5).
	cardTitleMin = 4
	// cardIndent puts the description under the title (B6).
	cardIndent = "  "
	// cardHostIndent puts the kind's name and the host, where they have rows
	// of their own, further in than any row of the title or the description
	// (M4.6a, B11).
	cardHostIndent = "    "
)

// cardLines are c's rows behind gutter. With no gutter (View) there is no
// hint, since `o` does nothing there, and nothing is cut: title and
// description wrap (B10). Otherwise the card is one row, and a second for
// a description, whatever the size of its strings. The CardSpan says where
// the first row has the hint of the previews, its Start and End unset.
func cardLines(c Card, o Options, gutter []span) ([]Line, CardSpan) {
	g := o.glyphs()
	view := gutter == nil
	if c.Other {
		return otherLines(c, o, gutter), CardSpan{}
	}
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
	return cardRows(c, o, gutter, []span{{g.file, attrMark}, {title, attrBold}, {typ, attrMark}, {tail, attrMark}}, nil), hint
}

// cardRows are the rows of a card whose first row is first, its glyph and
// title before the rest, and c's description below it. In the text view,
// below is what stands between the two on rows of its own, nil for nothing.
func cardRows(c Card, o Options, gutter, first, below []span) []Line {
	g := o.glyphs()
	view := gutter == nil
	first = slices.DeleteFunc(first, func(s span) bool { return s.text == "" })
	var out []Line
	if view {
		// The glyph goes with the title's start: as text, the space after
		// it would be the one place to break before a long name.
		var glyph []span
		if o.width()-spansWidth(first[:1]) >= minContent {
			glyph, first = first[:1], first[1:]
		}
		out = wrap(first, o.width(), glyph, nil, wordWrap)
	} else {
		out = []Line{cut(Line{spans: append(clone(gutter), first...)}, o.width(), g.ellipsis)}
	}
	indent := append(clone(gutter), span{cardIndent, 0})
	if len(below) > 0 {
		in := append(clone(gutter), span{cardHostIndent, 0})
		out = append(out, wrap(below, o.width(), in, in, wordWrap)...)
	}
	desc := c.Desc.String()
	if strings.TrimSpace(desc) == "" {
		return out
	}
	if view {
		rows := wrap([]span{{desc, attrMark}}, o.width(), indent, indent, wordWrap)
		if c.Other {
			rows = trimBlankStarts(rows, len(indent))
		}
		return append(out, rows...)
	}
	row := Line{spans: append(indent, span{desc, attrMark})}
	return append(out, cut(row, o.width(), g.ellipsis))
}

// trimBlankStarts is rows without the clusters that draw as blanks at the
// start of their text, which is after the first pre spans, and without a row
// of nothing else. A description keeps the characters that draw nothing inside
// a word, and a blank with a mark on it, whose stand-in is two blanks: where a
// row breaks before one, its text would stand as far in as a host (M4.6a, B11).
func trimBlankStarts(rows []Line, pre int) []Line {
	return slices.DeleteFunc(rows, func(l Line) bool {
		for i := pre; i < len(l.spans); i++ {
			cut := 0
			sanitize.Clusters(l.spans[i].text, func(c string, _ int) bool {
				if !startsBlank(c) {
					return false
				}
				cut += len(c)
				return true
			})
			l.spans[i].text = l.spans[i].text[cut:]
			if l.spans[i].text != "" {
				return false
			}
		}
		return true
	})
}

// startsBlank reports whether the first character of the cluster c draws
// nothing: one that an identity field drops or takes for white space, or a
// blank of a script's own (the null notehead and two Egyptian ones).
func startsBlank(c string) bool {
	r, _ := utf8.DecodeRuneInString(c)
	return r == '\U0001D159' || r == '\U00013441' || r == '\U00013442' ||
		sanitize.Ident(string(r)+"x").String() == "x"
}

// otherLines are the rows of a card that is no file's. With no gutter (View)
// there is no hint and the host is whole; where not all of it fits in one
// row, the kind's name and the host start a row of their own, indented by
// cardHostIndent on each of its rows, so that no row of the title or of the
// description stands where they do (M4.6a, B11).
func otherLines(c Card, o Options, gutter []span) []Line {
	g := o.glyphs()
	title, kind, host, hint := c.Title.String(), c.Kind.String(), c.Host.String(), ""
	if c.Link && gutter != nil {
		hint = cardHint
	}
	if gutter != nil {
		title, kind, host, hint = fitOther(title, kind, host, hint, o.width()-spansWidth(gutter)-sanitize.StringWidth(g.card), g.ellipsis)
	}
	gap := func(s string) string {
		if s == "" {
			return ""
		}
		return cardGap + s
	}
	first := []span{{g.card, attrMark}, {title, attrBold}}
	rest := []span{{gap(kind), attrMark}, {gap(host), attrMark}, {gap(hint), attrMark}}
	if gutter == nil && kind+host != "" && spansWidth(first)+spansWidth(rest) > o.width() {
		return cardRows(c, o, gutter, first, []span{{strings.TrimPrefix(gap(kind)+gap(host), cardGap), attrMark}})
	}
	return cardRows(c, o, gutter, append(first, rest...), nil)
}

// fitOther fits the pieces of a card that is no file's to room cells, each
// but the title after cardGap (M4.6a, B7): the kind's name goes first; then
// the title is cut, to no fewer than cardTitleMin cells; then the hint goes,
// and the title gets the cells it can use; then the host loses its port, as a
// long one would hide the name; then the name is cut at its start, since its
// end says whose it is. A title of under cardTitleMin cells is
// never cut beside a host. Where the host has no room for the ellipsis and
// one cell of it beside cardTitleMin cells of title, the title stands alone.
// host is ASCII (sanitize.Link.Host).
func fitOther(title, kind, host, hint string, room int, ellipsis string) (string, string, string, string) {
	tw := sanitize.StringWidth(title)
	// floor is the fewest cells the title is cut to.
	floor := min(tw, cardTitleMin)
	width := func(s string) int {
		if s == "" {
			return 0
		}
		return len(cardGap) + sanitize.StringWidth(s)
	}
	cutTitle := func(cells int) string {
		if tw <= cells {
			return title
		}
		return cut(Line{spans: []span{{title, attrBold}}}, max(cells, 0), ellipsis).Text()
	}
	if tw+width(kind)+width(host)+width(hint) <= room {
		return title, kind, host, hint
	}
	if avail := room - width(host) - width(hint); avail >= floor {
		return cutTitle(avail), "", host, hint
	}
	if avail := room - width(host); avail >= floor {
		return cutTitle(avail), "", host, ""
	}
	// The host does not fit whole beside floor cells of title.
	host = hostName(host)
	if avail := room - width(host); avail >= floor {
		return cutTitle(avail), "", host, ""
	}
	ell := sanitize.StringWidth(ellipsis)
	if host != "" && room-floor-len(cardGap) >= ell+1 {
		t := cutTitle(floor)
		cells := room - sanitize.StringWidth(t) - len(cardGap)
		if len(host) > cells {
			host = ellipsis + host[len(host)-(cells-ell):]
		}
		return t, "", host, ""
	}
	return cutTitle(room), "", "", ""
}

// hostName is host (sanitize.Link.Host) without its port; an IPv6 address
// stands in brackets.
func hostName(host string) string {
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.HasSuffix(host, "]") {
		return host[:i]
	}
	return host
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
