package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The completion popup (docs/DESIGN.md §8.2, §8.3, §8.8; slice M3.1c1,
// docs/briefs/M3.1c1.md, the M3.1c mockup): a list right above the input
// that completes the word at the cursor. This slice has its first
// source: `/` at the start of the draft, with the commands apron-tui
// runs itself. It is not a mode: the badge stays INSERT, and the popup
// is shown while the draft's text up to the cursor starts a listed name
// (compState) and Esc has not closed it (B7). compKey, called before
// the binding table, has its keys (B5–B9). Every row is apron-tui's own
// text: no server bytes are drawn here (c2 has the first).

const (
	compRowsMax = 8  // the most rows the popup lists (B12)
	compBoxMax  = 60 // the box is at most this wide, borders included
	compColMax  = 26 // the name column is at most this wide
)

// completion is the popup's state: closed by Esc (or by a key that
// closes it) until the word ends (B7), the row with the ▶, and the text
// it was last worked out for, so that typing puts the ▶ on the first row
// again.
type completion struct {
	closed bool
	sel    int
	prefix string
}

// compRow is one row of the list: a name and its help text.
type compRow struct {
	name, desc string
}

// compCommands are the rows of `/`: one for each slash command of a
// working row of the binding table that apron-tui runs itself, in the
// help's order, each with the help's text (B2). /members does not work,
// and /upload and /notify have no row (M4).
func compCommands() []compRow {
	var out []compRow
	for _, r := range bindings {
		if !r.works || r.run == nil {
			continue
		}
		for _, c := range r.commands {
			out = append(out, compRow{c, r.helpText()})
		}
	}
	return out
}

// compState is the word at the cursor: the text from the `/` to the
// cursor and the rows that start with it (B3), and whether the draft is
// one that B1 opens the popup for, with or without a row. A draft that
// does not start with a single `/`, that holds a line break, or whose
// cursor stands on the `/` or before it is not; nor is a later word
// that no listed name starts (B4).
func (m *Shell) compState() (prefix string, rows []compRow, ok bool) {
	d := m.draft
	p := m.pos()
	if !isCommand(string(d)) || p < 1 {
		return "", nil, false
	}
	for _, r := range d {
		if r == '\n' {
			return "", nil, false
		}
	}
	prefix = string(d[:p])
	for _, r := range compCommands() {
		if strings.HasPrefix(r.name, prefix) {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 && strings.Contains(prefix, " ") {
		return "", nil, false
	}
	return prefix, rows, true
}

// compSync follows the draft after each update: the ▶ goes back to the
// first row when the word changed, and the popup closed by Esc or by a
// choice starts afresh once the draft is no word of its kind (B7).
func (m *Shell) compSync() {
	prefix, _, ok := m.compState()
	switch {
	case !ok:
		m.comp = completion{}
	case prefix != m.comp.prefix:
		m.comp.sel, m.comp.prefix = 0, prefix
	}
}

// compInput reports whether the input has the keys: INSERT, not the
// welcome screen or a menu, also under a question, which has its keys
// first (B10).
func (m *Shell) compInput() bool {
	if m.welcome || m.menu != nil {
		return false
	}
	if m.top() == modeConfirm {
		return len(m.stack) > 1 && m.stack[len(m.stack)-2] == modeInput
	}
	return m.top() == modeInput
}

// compShown reports whether the popup is drawn now (B1, B3, B7).
func (m *Shell) compShown() bool {
	if !m.compInput() || m.comp.closed {
		return false
	}
	_, rows, ok := m.compState()
	return ok && len(rows) > 0
}

// compTab is Tab with the popup closed (B6): on a word it would open
// for, it opens it, also after Esc; elsewhere nothing.
func (m *Shell) compTab() {
	if _, rows, ok := m.compState(); ok && len(rows) > 0 {
		m.comp.closed = false
	}
}

// compKey handles key k while the popup is shown (B5–B9); it reports
// whether it did. A key it does not take goes on to the table, and the
// popup follows the draft.
func (m *Shell) compKey(msg tea.KeyPressMsg, k string) (tea.Cmd, bool) {
	m.compSync()
	if !m.compShown() {
		return nil, false
	}
	prefix, rows, _ := m.compState()
	n := len(rows)
	sel := min(m.comp.sel, n-1)
	if k == "ctrl+j" && !m.enhanced {
		// Without keyboard enhancements a \n is Return where it sends
		// one (return_key lf, or a terminal not yet set), and a typed
		// Ctrl+J runs a one-line command anyway (keyNewline): Enter, as
		// in selection mode (found by the code and spec reviews).
		k = "enter"
	}
	switch k {
	case "up", "ctrl+p", "shift+tab":
		m.comp.sel = (sel + n - 1) % n
		return nil, true
	case "down", "ctrl+n", "tab":
		m.comp.sel = (sel + 1) % n
		return nil, true
	case "esc":
		m.comp.closed = true // the text stays (DESIGN §8.2, rule 1)
		return nil, true
	case "enter":
		if rows[sel].name == prefix {
			return nil, false // typed in full: Enter sends, as with no popup
		}
		m.compChoose(rows[sel].name)
		// Held closed (B7), so that the next Enter sends what was
		// chosen: `/read ` would list /read all (found by the code
		// review). Tab opens it again (B6).
		m.comp.closed = true
		return nil, true
	case "left", "right", "ctrl+u", "ctrl+j", "alt+enter", "shift+enter",
		"ctrl+k", "f1", "f2", "f3", "shift+up", "shift+down", "pgup", "pgdown":
		// B8, B9: it closes, and the key does what it does from the
		// input.
		m.comp.closed = true
		return nil, false
	}
	if msg.Mod&tea.ModAlt != 0 && lookup(k, modeInput, len(m.draft) == 0) == 0 {
		// An Alt+key with no binding is Esc, then the key (DESIGN §8.2,
		// V-UX-8): the popup closes and the key types.
		m.comp.closed = true
		return m.key(withoutAlt(msg)), true
	}
	return nil, false
}

// compChoose puts name, and one space, in place of the text from the
// `/` to the cursor; the cursor goes after the space, the text after it
// stays (B5). The draft is a new array (insert's rule).
func (m *Shell) compChoose(name string) {
	p := m.pos()
	add := []rune(name + " ")
	if len(m.draft)-p+len(add) > maxDraft {
		return
	}
	d := make([]rune, 0, len(add)+len(m.draft)-p)
	d = append(append(d, add...), m.draft[p:]...)
	m.draft = d
	m.setPos(len(add))
}

// compLayout is where the popup goes on a w × h screen: the box with its
// borders, its left cell and the rule it stands on, the rows it lists
// and the first of them; ok is false when it has no room.
type compLayout struct {
	x, bw, bottom int
	list, first   int
	colW          int
}

// compBox places the popup (B12): its bottom edge on the rule above the
// input, its left edge at the column col of the `/`, moved left to fit
// and never over the sidebar; at most 60 columns, narrower when its rows
// are, the whole width under 60 columns; at most 8 rows, fewer where the
// pane is shorter, scrolled to keep the ▶ in view. rule is the rule's
// row among the w × h lines.
func compBox(rows []compRow, sel, col, w, side, rule int) (g compLayout, ok bool) {
	minX := 0
	avail := rule - 1 // the room header takes a row without a sidebar
	if side > 0 {
		minX = side + 2 // the pane's first cell
		avail = rule
	}
	// The bottom border sits on the rule, so only the top one takes a row.
	g.list = min(compRowsMax, len(rows), avail-1)
	if g.list < 1 || len(rows) == 0 {
		return g, false
	}
	descW := 0
	for _, r := range rows {
		g.colW = min(max(g.colW, sanitize.Line(r.name).Width()), compColMax)
		descW = max(descW, sanitize.Line(r.desc).Width())
	}
	natural := max(24, 2+g.colW+2+descW+1) + 2
	g.bw = min(natural, compBoxMax, w-minX)
	if w < narrowWidth {
		g.bw = w
	}
	g.x = max(minX, min(col, w-g.bw))
	g.bottom = rule
	g.first = max(0, min(sel, len(rows)-1)-g.list+1)
	return g, true
}

// overlayComplete draws the popup over the shell's lines.
func (m *Shell) overlayComplete(out []line, w, h int) {
	_, rows, _ := m.compState()
	gl := m.glyphs()
	rule := len(out) - 2 - m.inputHeight()
	pw := sanitize.Line(gl.prompt).Width()
	g, ok := compBox(rows, m.comp.sel, pw, w, sidebarWidth(w), rule)
	if !ok {
		return
	}
	sel := min(m.comp.sel, len(rows)-1)
	inner := g.bw - 2
	over := func(i int, mid line) {
		if i >= 0 && i < len(out) {
			out[i] = out[i].take(g.x).cat(mid).cat(out[i].drop(g.x + g.bw)).fit(w)
		}
	}
	faint := func(s string) line { return line{glyph(s, stFaint)} }

	head, tail := gl.tl+gl.hrule+" commands ", " Esc close "+gl.hrule+gl.tr
	fill := max(g.bw-sanitize.Line(head).Width()-sanitize.Line(tail).Width(), 0)
	top := g.bottom - g.list - 1
	over(top, faint(head+strings.Repeat(gl.hrule, fill)+tail))

	for i := range g.list {
		j := g.first + i
		plain, name := stPlain, stBold
		mark := "  "
		if j == sel {
			plain, name, mark = stChosen, stChosen, gl.sel
		}
		r := rows[j]
		l := line{glyph(mark, plain), sp(sanitize.Line(r.name), name)}
		if pad := g.colW - sanitize.Line(r.name).Width(); pad > 0 {
			l = append(l, glyph(strings.Repeat(" ", pad), plain))
		}
		desc := stFaint
		if j == sel {
			desc = stChosen
		}
		l = append(l, glyph("  ", plain), sp(sanitize.Line(r.desc), desc)).fit(inner)
		if j == sel {
			l[len(l)-1].st = restyle(l[len(l)-1].st)
		}
		over(top+1+i, line{glyph(gl.vrule, stFaint)}.cat(l).cat(faint(gl.vrule)))
	}

	more := ""
	if len(rows) > g.list {
		dash := "–"
		if m.opts.ASCII {
			dash = "-"
		}
		more = " " + strconv.Itoa(g.first+1) + dash + strconv.Itoa(g.first+g.list) + " of " + strconv.Itoa(len(rows)) + " "
	}
	over(g.bottom, faint(gl.bl+strings.Repeat(gl.hrule, max(g.bw-3-sanitize.Line(more).Width(), 0))+more+gl.hrule+gl.br))
}
