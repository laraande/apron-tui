package ui

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Terminal links (OSC 8; docs/DESIGN.md §9.3, slice M3.10l, brief
// docs/briefs/M3.10l.md): a web address drawn in a message, or listed in the
// `o` view, is a link the terminal opens. Which runs are links follows from
// the frame's rows and the setting alone: nothing here says what was scrolled
// or covered.

// maxTermLink is the longest address that is made a link: each row it takes
// repeats all of it (B5).
const maxTermLink = 2048

// linkOverhead is at least what a run's link takes beside its address: the
// two OSC 8 sequences and the id. A frame's links take at most
// maxTermLink+linkOverhead bytes for each of its rows (linkFrame).
const linkOverhead = 40

// linkAt is where a drawn address starts on the screen, and what it is: what
// keeps its id while nothing moves (B6).
type linkAt struct {
	row, col int
	url      string
}

// termLinks is the ids of the links of the frame drawn last, and the number
// the latest new one took.
type termLinks struct {
	ids  map[linkAt]uint64
	last uint64
}

// drawnLink is a drawn address as a frame shows it: the text of its runs in
// the order of the rows, where the first is, and the runs.
type drawnLink struct {
	at   linkAt
	text strings.Builder
	runs []*seg
}

// linkFrame makes each address that the finished rows show whole a terminal
// link, by setting osc on its runs (B1, B3): one that is scrolled out in
// part, folded, cut or covered does not spell its address, and is left as it
// is. It copies a row before it changes it.
//
// Each run repeats the whole address, and a table can have one on a row for
// each of its columns. So a frame has a budget, what a piece of one longest
// address on each row takes; an address that no longer fits in it, from the
// top down, stays text.
func (m *Shell) linkFrame(rows []line) {
	if m.opts.LinksOff {
		m.termLinks.ids = nil
		return
	}
	found := map[*sanitize.Link]*drawnLink{}
	var order []*drawnLink
	for y := range rows {
		if !slices.ContainsFunc(rows[y], func(s seg) bool { return s.link != nil }) {
			continue
		}
		rows[y] = slices.Clone(rows[y])
		x := 0
		for i := range rows[y] {
			s := &rows[y][i]
			if s.link != nil && s.text.String() != "" {
				d := found[s.link]
				if d == nil {
					d = &drawnLink{at: linkAt{row: y, col: x}}
					found[s.link] = d
					order = append(order, d)
				}
				d.text.WriteString(s.text.String())
				d.runs = append(d.runs, s)
			}
			x += s.text.Width()
		}
	}
	ids := map[linkAt]uint64{}
	left := len(rows) * (maxTermLink + linkOverhead)
	for _, d := range order {
		l := *d.runs[0].link
		if !termLinkable(l) || d.text.String() != l.Text().String() {
			continue
		}
		cost := len(d.runs) * (d.text.Len() + linkOverhead)
		if cost > left {
			continue
		}
		left -= cost
		d.at.url = d.text.String()
		id, ok := m.termLinks.ids[d.at]
		if !ok {
			m.termLinks.last++
			id = m.termLinks.last
		}
		ids[d.at] = id
		for _, s := range d.runs {
			s.osc = id
		}
	}
	m.termLinks.ids = ids
}

// termLinkable reports whether l may be written as a terminal link: one that
// Enter in the `o` view may open in a browser (B1), at most maxTermLink bytes
// (B5), and, as the terminal is given its bytes, an http or https address of
// printable ASCII and no space.
func termLinkable(l sanitize.Link) bool {
	t := l.Text().String()
	if !mayOpen(l) || len(t) > maxTermLink ||
		!strings.HasPrefix(t, "http://") && !strings.HasPrefix(t, "https://") {
		return false
	}
	for i := range len(t) {
		if t[i] < 0x21 || t[i] > 0x7e {
			return false
		}
	}
	return true
}
