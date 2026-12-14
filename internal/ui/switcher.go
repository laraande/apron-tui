package ui

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The room switcher (docs/DESIGN.md §8.2, §8.4; slice M2.2c, the mockup's
// agreed options): a mode on the stack, opened by Ctrl+K, that lists the
// joined rooms and goes to one. Typing filters them; Up/Down and
// Ctrl+P/Ctrl+N move the ▶; Enter goes; Esc closes at once, also with
// text typed, and so does Ctrl+K. A box near the top; under 60 columns the
// whole screen above the status bar.

const (
	switchBoxMax  = 60 // the box is at most this wide, borders included
	switchRowsMax = 10 // the most rooms the box lists
	maxQuery      = 64 // runes of the query; a name is at most 64 cells
)

// match is one room of the list, with the clusters of its name and which
// of them the query matched.
type match struct {
	row      sideRow
	clusters []string
	hit      []bool
	score    int
}

// shortest finds the query q in clusters cs, its letters in order, case
// ignored, where the first letter and the last are the fewest cells apart
// (docs/DESIGN.md §8.4); at holds each cluster's first cell and the end.
// It returns which clusters matched, the span in cells, and the first
// cell; nil when q is not in cs.
func shortest(cs []string, at []int, q []rune) (hit []bool, span, first int) {
	is := func(k, j int) bool {
		r, _ := utf8.DecodeRuneInString(strings.ToLower(cs[k]))
		return r == q[j]
	}
	best, bestEnd := -1, -1
	for s := range cs {
		if !is(s, 0) {
			continue
		}
		j, e := 1, s
		for k := s + 1; k < len(cs) && j < len(q); k++ {
			if is(k, j) {
				j, e = j+1, k
			}
		}
		if j < len(q) {
			break // no later start can match all of q either
		}
		if best < 0 || at[e+1]-at[s] < at[bestEnd+1]-at[best] {
			best, bestEnd = s, e
		}
	}
	if best < 0 {
		return nil, 0, 0
	}
	hit = make([]bool, len(cs))
	j := 0
	for k := best; k <= bestEnd; k++ {
		if j < len(q) && is(k, j) {
			hit[k] = true
			j++
		}
	}
	return hit, at[bestEnd+1] - at[best], at[best]
}

// matches lists the rooms for the query. With nothing typed: the room
// before the current one, then the others visited, most recent first, then
// the rest in sidebar order, the current room last (Ctrl+K Enter flips
// between two rooms). With a query: the rooms whose name holds its letters
// in order, case ignored; the fewer cells between the first and last
// letter, and the earlier the first, the better; ties in sidebar order.
func (m *Shell) matches() []match {
	q := []rune(strings.ToLower(string(m.query)))
	var out []match
	if len(q) == 0 {
		seen := map[roomRef]bool{m.cur: true}
		add := func(ref roomRef) {
			if row, ok := m.rowOfRef(ref); ok && !seen[ref] {
				seen[ref] = true
				out = append(out, match{row: row})
			}
		}
		for _, ref := range m.recent {
			add(ref)
		}
		for _, row := range m.order {
			add(row.ref)
		}
		if row, ok := m.rowOfRef(m.cur); ok {
			out = append(out, match{row: row})
		}
		return out
	}
	for i, row := range m.order {
		var cs []string
		var at []int // the cell each cluster starts at, and the end
		cell := 0
		sanitize.Clusters(m.fullName(row).String(), func(c string, w int) bool {
			cs = append(cs, c)
			at = append(at, cell)
			cell += w
			return true
		})
		at = append(at, cell)
		hit, span, first := shortest(cs, at, q)
		if hit == nil {
			continue
		}
		out = append(out, match{row: row, clusters: cs, hit: hit, score: (span*1024+first)*len(m.order) + i})
	}
	slices.SortStableFunc(out, func(a, b match) int { return cmp.Compare(a.score, b.score) })
	return out
}

// openSwitcher pushes the switcher with an empty query.
func (m *Shell) openSwitcher() {
	m.push(modeSwitch)
	m.query, m.switchSel = nil, 0
}

// switchKey handles a key while the switcher is open. Ctrl+C, Ctrl+L,
// Ctrl+T and Ctrl+Y (slice M2.4g) work as anywhere (Ctrl+C always quits,
// docs/DESIGN.md §8.2).
func (m *Shell) switchKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch k {
	case "esc", "ctrl+k":
		// Esc rule 1; Ctrl+K closes the switcher too (§8.2).
		m.pop()
		return nil
	case "enter":
		if ms := m.matches(); len(ms) > 0 {
			m.pop()
			ref := ms[min(m.switchSel, len(ms)-1)].row.ref
			// A switch keeps the mode it came from (M2.4h B1): opened over
			// the cursor, the room opens in selection mode as the cursor's
			// Enter; by Left in its place under 60 columns, or from
			// selection mode, it stays there; from the input, there.
			m.cursorGo(ref)
		}
		return nil
	case "down", "ctrl+n":
		m.switchSel = min(m.switchSel+1, max(len(m.matches())-1, 0))
		return nil
	case "up", "ctrl+p":
		m.switchSel = max(m.switchSel-1, 0)
		return nil
	case "backspace", "ctrl+h":
		if n := len(m.query); n > 0 {
			m.query = m.query[:n-1]
		}
		m.switchSel = 0
		return nil
	}
	switch a := lookupAnywhere(k); a {
	case actQuit, actRedraw, actReconnect, actMouse:
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if msg.Text != "" && msg.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0 {
		m.addQuery(msg.Text)
	}
	return nil
}

// addQuery adds typed or pasted text to the query: its first line, up to
// maxQuery runes.
func (m *Shell) addQuery(s string) {
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r", "\n"), "\n")
	m.query = append(m.query, []rune(s)...)
	m.query = m.query[:min(len(m.query), maxQuery)]
	m.switchSel = 0
}

// switchGeom is where the switcher goes on a w × h screen: a box near the
// top, or under 60 columns (or with too few rows for a box) the whole
// screen above the status bar.
type switchGeom struct {
	box               bool
	left, top, bw, bh int // the box with its borders
	inner, list       int // the content's width; rows of the list
	col, row0         int // the content's first cell
}

func (m *Shell) switchGeom(w, h int) switchGeom { return popupGeom(w, h, len(m.order), 0) }

// popupGeom is the switcher's box for a list of n rows, and the input
// history's (history_popup.go), which has extra rows after its list.
func popupGeom(w, h, n, extra int) switchGeom {
	avail := h - 1 // above the status bar
	if w < narrowWidth || avail < 2+2+1+2+extra {
		return switchGeom{inner: w - 2, list: max(avail-2-extra, 0), col: 1}
	}
	bw := min(w-6, switchBoxMax)
	list := min(switchRowsMax, avail-6-extra, max(n, 1))
	g := switchGeom{box: true, bw: bw, bh: list + 4 + extra, inner: bw - 4, list: list}
	g.left = (w - bw) / 2
	g.top = (avail - g.bh) / 3
	g.col, g.row0 = g.left+2, g.top+1
	return g
}

// switchRows draws the switcher's content: the query, a rule, and the list
// rows, scrolled so that the ▶ is in view.
func (m *Shell) switchRows(g switchGeom) []line {
	gl := m.glyphs()
	w := g.inner
	q := sanitize.Tail(string(m.query), w-len("Go to ")-1)
	out := []line{line{glyph("Go to ", stBold), sp(q, stPlain)}.fit(w), {glyph(strings.Repeat(gl.hrule, w), stFaint)}}
	ms := m.matches()
	m.switchSel = min(m.switchSel, max(len(ms)-1, 0))
	first := max(0, m.switchSel-g.list+1)
	for i := range g.list {
		var l line
		switch j := first + i; {
		case j < len(ms):
			l = m.switchRow(ms[j], w, j == m.switchSel)
		case i == 0 && len(m.order) == 0:
			l = line{glyph("  no rooms yet", stFaint)}
		case i == 0:
			// The query is the user's text: drawn through sanitize.
			l = line{glyph("  no room matches ", stFaint), sp(sanitize.Line(string(m.query)), stFaint)}
		}
		out = append(out, l.fit(w))
	}
	return out
}

// switchRow draws one room of the list: the ▶ on the chosen one, the
// name with the matched letters underlined, and, with more than one
// server, the server at the end.
func (m *Shell) switchRow(mt match, w int, chosen bool) line {
	gl := m.glyphs()
	plain, hit := stPlain, stMatch
	if chosen {
		plain, hit = stChosen, stChosenMatch
	}
	mark := "  "
	if chosen {
		mark = gl.sel
	}
	var tag line
	if len(m.servers) > 1 {
		s := m.servers[mt.row.ref.srv]
		tag = line{glyph("  ", plain), sp(s.nameIn(min(w/3, 20)), stFaint)}
		if chosen {
			tag[1].st = stChosen
		}
	}
	name := line{glyph(mark, plain)}
	if mt.clusters == nil {
		name = append(name, sp(m.fullName(mt.row), plain))
	} else {
		// Runs of clusters with one style; whole clusters of safe text are
		// safe text.
		var b strings.Builder
		on := false
		flush := func() {
			if b.Len() > 0 {
				st := plain
				if on {
					st = hit
				}
				name = append(name, sp(sanitize.Line(b.String()), st))
				b.Reset()
			}
		}
		for k, c := range mt.clusters {
			if mt.hit[k] != on {
				flush()
				on = mt.hit[k]
			}
			b.WriteString(c)
		}
		flush()
	}
	// The sidebar's mark (the M2.2f mockup), before the server tag.
	if r := m.roomOf(mt.row.ref); r != nil {
		if mk, ok := m.mark(r, false); ok {
			if chosen && mk.st != stMention {
				mk.st = stChosen
			}
			tag = append(line{mk}, tag...)
		}
	}
	room := w - tag.width()
	name = name.fit(room)
	if chosen {
		name[len(name)-1].st = restyle(name[len(name)-1].st)
	}
	return name.cat(tag)
}

// restyle keeps a padding segment in the chosen row's reverse video.
func restyle(st style) style {
	if st == stPlain {
		return stChosen
	}
	return st
}

// overlaySwitch draws the switcher over the shell's lines (all but the
// status bar), and returns the cursor's place: at the end of the query.
func (m *Shell) overlaySwitch(out []line, w, h int) *tea.Cursor {
	g := m.switchGeom(w, h)
	m.drawPopup(out, w, h, g, m.switchRows(g))
	q := sanitize.Tail(string(m.query), g.inner-len("Go to ")-1)
	return tea.NewCursor(g.col+len("Go to ")+q.Width(), g.row0)
}

// drawPopup draws blk in the switcher's box g, or over the whole screen
// above the status bar.
func (m *Shell) drawPopup(out []line, w, h int, g switchGeom, blk []line) {
	gl := m.glyphs()
	if !g.box {
		for i := range h - 1 {
			var l line
			if i < len(blk) {
				l = blk[i]
			}
			out[i] = append(line{glyph(" ", stPlain)}, l...).fit(w)
		}
	} else {
		over := func(i int, mid line) {
			out[i] = out[i].take(g.left).cat(mid).cat(out[i].drop(g.left + g.bw)).fit(w)
		}
		over(g.top, line{glyph(gl.tl+strings.Repeat(gl.hrule, g.bw-2)+gl.tr, stPlain)})
		for i, l := range blk {
			over(g.top+1+i, line{glyph(gl.vrule+" ", stPlain)}.cat(l).cat(line{glyph(" "+gl.vrule, stPlain)}))
		}
		over(g.top+g.bh-1, line{glyph(gl.bl+strings.Repeat(gl.hrule, g.bw-2)+gl.br, stPlain)})
	}
}
