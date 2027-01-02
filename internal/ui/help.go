package ui

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The help overlay (docs/DESIGN.md §8.2, §8.3; slice M2.2g, the M2.2g
// mockup's options): a mode on the stack, opened by ? in selection mode or
// F1, that lists the keys that work now. It is built from the binding
// table's rows marked works, so a key shows in it once its slice wires it
// up, and never before (TestHelpListsWorkingBindings). Keys the server
// does not support are left out, not greyed (changed 2026-12-03); no key
// depends on the server yet. Esc, q, ? or Ctrl+/ closes it.

const (
	helpBoxMax  = 60 // the box is at most this wide, borders included
	maxFilter   = 64 // runes of the filter; a name is far shorter
	helpKeysMin = 8  // the key column is at least this wide
	helpMinRows = 3  // the fewest list rows the box keeps
)

// helpEntry is one row of the list: keys and what they do.
type helpEntry struct {
	keys []binding
	name string
	find string // the row's (bindings.go)
	wrap bool   // the name is wrapped, not cut (M4.1d1, B20)
}

// helpGroup is a heading and its entries.
type helpGroup struct {
	title   string
	entries []helpEntry
}

// helpGroups lists the working rows of the binding table, grouped by where
// their keys work (the mockup's decision 2): anywhere, while typing, in
// the completion popup (M3.1c1), in selection mode, in the sidebar cursor (M2.2d4), in the Preferences
// (M2.2h2), in the server panel (M2.4e1), then commands once they
// exist. In the table's order.
func helpGroups() []helpGroup { return helpGroupsFor(func(string) bool { return true }) }

// helpGroupsFor is helpGroups with the entries that need a capability
// (a row's capHelp) listed for those has accepts (M3.5a2, B14).
func helpGroupsFor(has func(string) bool) []helpGroup {
	groups := []helpGroup{{title: anywhereTitle}, {title: "Writing"}, {title: "Command list (/)"}, {title: "Messages (Esc)"}, {title: "Sidebar (Left)"}, {title: "Preferences (F2)"}, {title: "Server panel (F3)"}, {title: "Commands"}}
	for _, r := range bindings {
		if !r.works {
			continue
		}
		by := map[scope][]binding{}
		for _, b := range r.keys {
			by[b.scope] = append(by[b.scope], b)
		}
		name := r.helpText()
		add := func(g int, keys []binding, name string) {
			if len(keys) > 0 {
				groups[g].entries = append(groups[g].entries, helpEntry{keys: keys, name: name, find: r.find, wrap: r.wrap})
			}
		}
		add(0, by[anywhere], name)
		add(1, by[inInput], name)
		add(1, by[emptyInput], name+", input empty")
		add(1, by[inReply], name)
		add(2, by[inComplete], name)
		if !r.capOnly {
			add(3, by[inSelection], name)
		}
		if r.capHelp != "" && has(r.cap) {
			add(3, by[inSelection], r.capHelp)
		}
		add(4, by[inRooms], name)
		add(5, by[inPrefs], name)
		add(6, by[inServer], name)
		if r.run != nil {
			// Commands with their own text (commandText, as in the
			// popup) are entries of their own, after the ones with the
			// row's.
			var cs []binding
			for _, c := range r.commands {
				if r.commandText(c) == name {
					cs = append(cs, always(c, anywhere))
				}
			}
			add(7, cs, name)
			for _, c := range r.commands {
				if t := r.commandText(c); t != name {
					add(7, []binding{always(c, anywhere)}, t)
				}
			}
		}
	}
	// An entry of extras only goes last in its group: the keys that always
	// arrive come first (F1 after Ctrl+C, as on the mockup).
	for i := range groups {
		slices.SortStableFunc(groups[i].entries, func(a, b helpEntry) int { return cmp.Compare(onlyExtras(a), onlyExtras(b)) })
	}
	return groups
}

// onlyExtras is 1 for an entry whose keys are all extras, else 0.
func onlyExtras(e helpEntry) int {
	for _, b := range e.keys {
		if !b.extra {
			return 0
		}
	}
	return 1
}

// helpKeyName is how the help names a key.
func helpKeyName(k string, ascii bool) string {
	switch k {
	case "ctrl+x":
		// Its row's first key is two (M4.1d2, B15).
		return "Ctrl+X Ctrl+E"
	case "up":
		if ascii {
			return "Up"
		}
		return "↑"
	case "down":
		if ascii {
			return "Down"
		}
		return "↓"
	case "left":
		if ascii {
			return "Left"
		}
		return "←"
	case "right":
		if ascii {
			return "Right"
		}
		return "→"
	case "esc":
		return "Esc"
	case "enter":
		return "Enter"
	case "backspace":
		return "Backspace"
	case "space":
		return "Space"
	case "tab":
		return "Tab"
	case "pgup":
		return "PgUp"
	case "pgdown":
		return "PgDn"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "delete":
		return "Delete"
	}
	if len(k) >= 2 && k[0] == 'f' && k[1] >= '1' && k[1] <= '9' {
		return "F" + k[1:]
	}
	var parts []string
	for _, p := range strings.Split(k, "+") {
		switch p {
		case "ctrl", "alt", "shift":
			parts = append(parts, strings.ToUpper(p[:1])+p[1:])
		default:
			if len(parts) > 0 && len(p) == 1 {
				p = strings.ToUpper(p) // Ctrl+C
			} else if len(parts) > 0 {
				p = helpKeyName(p, ascii)
			}
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "+")
}

// shownKeys is keys as the help draws them: the nine room numbers as one
// key, 1-9 and Alt+1-9, without the two keys that are another key of the
// row to the user, sent as some terminals do: Ctrl+_ (Ctrl+/) and
// Ctrl+Alt+H (Alt+Backspace).
func shownKeys(keys []binding) []binding {
	var out []binding
	for i := 0; i < len(keys); i++ {
		b := keys[i]
		if b.key == "ctrl+_" || b.key == "ctrl+alt+h" {
			continue
		}
		if p, ok := strings.CutSuffix(b.key, "1"); ok && i+8 < len(keys) && keys[i+8].key == p+"9" {
			b.key = p + "1-9"
			i += 8
		}
		out = append(out, b)
	}
	return out
}

// helpMatches reports whether an entry matches the filter f (lower case):
// part of its name, of its row's find or of a key's label.
func helpMatches(e helpEntry, f string, ascii bool) bool {
	if f == "" || strings.Contains(strings.ToLower(e.name), f) || strings.Contains(e.find, f) {
		return true
	}
	for _, b := range slices.Concat(e.keys, shownKeys(e.keys)) {
		// The drawn name, and the words for it: "up" finds ↑ as well.
		for _, n := range []string{helpKeyName(b.key, ascii), helpKeyName(b.key, true), b.key} {
			if strings.Contains(strings.ToLower(n), f) {
				return true
			}
		}
	}
	return false
}

// anywhereTitle is the help's first group: the keys that hold anywhere.
const anywhereTitle = "Anywhere"

// anywhereNote is the dim note under the Anywhere group: which of its keys
// need Esc first, out of a menu, the switcher, the input history or
// another overlay (the help, the Preferences, the server panel, the view,
// the member list),
// and the two more the view ignores (its agreed keys, slice M2.4f2 B8).
func anywhereNote(ascii bool) string {
	dash := "–"
	if ascii {
		dash = "-"
	}
	arrows := helpKeyName("up", ascii) + "/" + helpKeyName("down", ascii)
	return "In a menu, the switcher, the input history or another overlay, Esc first for F1" + dash + "F3, Ctrl+/, Ctrl+N/P, Alt+A, Alt+1" + dash + "9, Alt+" + arrows + ", PgUp/PgDn and Shift+" + arrows + "; in the view also Ctrl+O and Ctrl+K."
}

// linkNote is the dim note under the group that lists `o`, while terminal
// links are on (M3.10l, B10).
const linkNote = "Cmd-click or tap a web address to open it"

// listsLinks reports whether e is `o`'s entry.
func listsLinks(e helpEntry) bool {
	return slices.ContainsFunc(e.keys, func(b binding) bool { return b.scope == inSelection && b.key == "o" })
}

// helpHeadings reports whether the list has headings and blank rows. With
// room for fewer than two rows of the list (a screen of 4 or 5 rows), the
// keys are listed alone: a heading and a blank row would take the rows
// there are, and no key would show. The box form always has room, so the
// whole screen's rows above the status bar, less the title, the blank row
// and the footer, decide it.
func (m *Shell) helpHeadings() bool { return m.height-1-3 >= 2 }

// aboutTitle and versionLabel are the list's last group: not keys, so not
// in helpGroups.
const (
	aboutTitle   = "About"
	versionLabel = "Version"
)

// aboutRows draws the last group, this build's version, for a width of w:
// whole, wrapped beside its label, since a bug report needs all of it. None
// when the version is not known or the filter f (lower case) is not part of
// its label or the heading. The text is not searched: a commit's letters and
// its day's digits would answer a search for a key.
func (m *Shell) aboutRows(w int, f string) []line {
	v := sanitize.Line(m.opts.Version).String()
	if v == "" || !strings.Contains(strings.ToLower(aboutTitle+"\n"+versionLabel), f) {
		return nil
	}
	var out []line
	if m.helpHeadings() {
		out = append(out, line{glyph(aboutTitle, stBold)})
	}
	label := "  " + versionLabel + "  "
	for _, s := range wrapWords(v, max(w-len(label), 1)) {
		out = append(out, line{glyph(label, stPlain), glyph(s, stPlain)})
		label = strings.Repeat(" ", len(label))
	}
	return out
}

// helpRows draws the list, without title and footer, for a width of w.
func (m *Shell) helpRows(w int) []line {
	ascii := m.opts.ASCII
	f := strings.ToLower(string(m.filter))
	keysText := func(e helpEntry) string {
		var ks []string
		for _, b := range shownKeys(e.keys) {
			ks = append(ks, helpKeyName(b.key, ascii))
		}
		return strings.Join(ks, ", ")
	}
	var groups []helpGroup
	keyW := helpKeysMin
	extras := false
	s := m.current()
	has := func(c string) bool { return s != nil && s.has(c) }
	for _, g := range helpGroupsFor(has) {
		var es []helpEntry
		for _, e := range g.entries {
			if helpMatches(e, f, ascii) {
				es = append(es, e)
				keyW = max(keyW, sanitize.Line(keysText(e)).Width())
				for _, b := range e.keys {
					extras = extras || b.extra
				}
			}
		}
		if len(es) > 0 {
			groups = append(groups, helpGroup{g.title, es})
		}
	}
	keyW = min(keyW, w/2)
	var out []line
	for _, g := range groups {
		if m.helpHeadings() {
			if len(out) > 0 {
				out = append(out, line{})
			}
			out = append(out, line{glyph(g.title, stBold)})
		}
		for _, e := range g.entries {
			l := line{glyph("  ", stPlain)}
			for i, b := range shownKeys(e.keys) {
				if i > 0 {
					l = append(l, glyph(", ", stFaint))
				}
				st := stBold
				if b.extra {
					st = stFaint // the mockup's decision 3: listed, dimmed
				}
				l = append(l, glyph(helpKeyName(b.key, ascii), st))
			}
			// An arrow in an entry's words is named as the keys are.
			name := strings.ReplaceAll(e.name, "↓", helpKeyName("down", ascii))
			l = append(l, glyph(strings.Repeat(" ", max(2+keyW-l.width()+2, 2)), stPlain))
			if !e.wrap {
				out = append(out, append(l, glyph(name, stPlain)))
				continue
			}
			// The rest of a wrapped name goes on under its start.
			at := l.width()
			for _, s := range wrapWords(name, max(w-at, 1)) {
				out = append(out, append(l, glyph(s, stPlain)))
				l = line{glyph(strings.Repeat(" ", at), stPlain)}
			}
		}
		if !m.opts.LinksOff && slices.ContainsFunc(g.entries, listsLinks) {
			for _, s := range wrapWords(linkNote, max(w-2, 1)) {
				out = append(out, line{glyph("  "+s, stFaint)})
			}
		}
		if g.title == anywhereTitle {
			// The Anywhere keys that a menu, the switcher, the input
			// history and the other overlays ignore, or give another
			// use (helpKey, menuKey, historyKey, switchKey, prefsKey,
			// serverKey, viewKey, membersKey): the help lists only what works
			// (fix-help-keys-anywhere-screens).
			for _, s := range wrapWords(anywhereNote(ascii), max(w-2, 1)) {
				out = append(out, line{glyph("  "+s, stFaint)})
			}
		}
	}
	about := m.aboutRows(w, f)
	if len(groups) == 0 && len(about) == 0 {
		// The filter is the user's text: drawn through sanitize.
		out = append(out, line{glyph("  no key matches ", stFaint), sp(sanitize.Line(string(m.filter)), stFaint)})
	}
	if extras {
		out = append(out, line{}, line{glyph("  dim: if your terminal sends it", stFaint)})
	}
	if len(about) > 0 {
		if m.helpHeadings() && len(out) > 0 {
			out = append(out, line{})
		}
		out = append(out, about...)
	}
	for i := range out {
		out[i] = out[i].fit(w)
	}
	return out
}

// helpGeom is where the help goes on a w × h screen (the mockup's
// decision 1): a box over the screen, or under 60 columns the whole
// screen above the status bar. inner is the list's width, rows the help's
// height inside the box (title, list, footer), col and row0 the
// content's first cell, and box the box's place and size with its
// borders.
type helpGeom struct {
	framed                 bool // a box, else the whole screen
	box                         // the box with its borders
	inner, rows, col, row0 int  // the content: width, height, first cell
}

func (m *Shell) helpGeom(w, h int) helpGeom {
	return overlayGeom(w, h, helpBoxMax, func(inner int) int {
		return len(m.helpRows(inner)) + 3 // title, a blank row, the list, the footer
	})
}

// overlayGeom is where an overlay goes on a w × h screen: a box at most
// boxMax wide, as tall as want(inner) rows of content need, or, under 60
// columns or with too few rows, the whole screen above the status bar.
// The help and the Preferences (prefs.go) share it.
func overlayGeom(w, h, boxMax int, want func(inner int) int) helpGeom {
	avail := h - 1 // above the status bar
	// The box takes two rows of margin and two of border; with fewer than
	// helpMinRows rows of the list left in it, the whole screen shows more.
	if w < narrowWidth || avail-4-3 < helpMinRows {
		return helpGeom{inner: w - 2, rows: avail, col: 1, row0: 0}
	}
	bw := min(w-6, boxMax)
	inner := bw - 4
	bh := min(avail-2, want(inner)+2)
	g := helpGeom{framed: true, inner: inner, rows: bh - 2}
	g.box = box{x: (w - bw) / 2, y: (avail - bh) / 2, bw: bw, bh: bh}
	g.col, g.row0 = g.x+2, g.y+1
	return g
}

// helpMaxScroll is how far the list scrolls at the current size.
func (m *Shell) helpMaxScroll() int {
	g := m.helpGeom(m.width, m.height)
	return max(len(m.helpRows(g.inner))-m.helpBody(g), 0)
}

// helpBlock draws the help's content: the title (with a mark when the list
// scrolls), a blank row, the visible rows, and the footer.
func (m *Shell) helpBlock(g helpGeom) []line {
	rows := m.helpRows(g.inner)
	body, blank := overlayList(g.rows)
	maxTop := max(len(rows)-body, 0)
	top := min(m.helpScroll, maxTop)
	return append(overlayBody("Help", rows, top, body, blank, g.inner, m.opts.ASCII), m.helpFooter(g.inner, maxTop > 0))
}

// helpBody is the list rows the help shows (overlayList).
func (m *Shell) helpBody(g helpGeom) int {
	body, _ := overlayList(g.rows)
	return body
}

// overlayList is the rows of its list an overlay of rows rows of content
// (a title, a blank row, the list, a footer) shows, and whether it keeps
// the blank row: with no room for a list row (3 rows, a 4-row screen) the
// blank row gives way to one (fix-short-screen-compact-layout, F5).
func overlayList(rows int) (body int, blank bool) {
	if rows-3 >= 1 {
		return rows - 3, true
	}
	return max(rows-2, 0), false
}

// overlayBody is an overlay's title, with a mark when its list scrolls, a
// blank row where blank says (overlayList), and body rows of the list from
// top, at width w.
func overlayBody(name string, rows []line, top, body int, blank bool, w int, ascii bool) []line {
	maxTop := max(len(rows)-body, 0)
	var more string
	switch {
	case top > 0 && top < maxTop:
		more = "↑↓ more"
		if ascii {
			more = "^v more"
		}
	case top < maxTop:
		more = "↓ more"
		if ascii {
			more = "v more"
		}
	case top > 0:
		more = "↑ above"
		if ascii {
			more = "^ above"
		}
	}
	title := line{glyph(name, stBold)}
	if more != "" {
		title = append(title, glyph(strings.Repeat(" ", max(w-len([]rune(name))-len([]rune(more)), 1)), stPlain), glyph(more, stFaint))
	}
	out := []line{title.fit(w)}
	if blank {
		out = append(out, line{}.fit(w))
	}
	for i := range body {
		var l line
		if top+i < len(rows) {
			l = rows[top+i]
		}
		out = append(out, l.fit(w))
	}
	return out
}

// helpFooter is the help's last row: the filter being typed, the filter in
// use, or what the keys do.
func (m *Shell) helpFooter(w int, scrolls bool) line {
	sep := glyph(m.glyphs().sep, stFaint)
	switch {
	case m.filtering:
		l, _ := m.filterTyped(w)
		return l
	case len(m.filter) > 0:
		// As when it is typed: the end of a long filter shows, and the
		// keys only when the whole filter fits before them.
		label := glyph("filter: ", stFaint)
		keys := line{sep, glyph("/ change", stFaint), sep, glyph("Esc clear", stFaint)}
		f := sanitize.Tail(string(m.filter), max(w-label.text.Width(), 0))
		l := line{label, sp(f, stBold)}
		if l.width()+keys.width() <= w {
			l = append(l, keys...)
		}
		return l.fit(w)
	}
	l := line{glyph("/ filter", stFaint), sep}
	end := glyph("Esc or q close", stFaint)
	// The scroll keys only when the close keys still fit after them.
	if scroll := glyph("j/k scroll", stFaint); scrolls && l.width()+scroll.text.Width()+sep.text.Width()+end.text.Width() <= w {
		l = append(l, scroll, sep)
	}
	return append(l, end).fit(w)
}

// overlayHelp draws the help over the shell's lines (all but the status
// bar), and returns where the cursor goes: in the footer while a filter
// is typed, else hidden.
func (m *Shell) overlayHelp(out []line, w, h int) *tea.Cursor {
	g := m.helpGeom(w, h)
	m.drawOverlay(out, w, g, m.helpBlock(g))
	if !m.filtering {
		return nil
	}
	_, x := m.filterTyped(g.inner)
	return tea.NewCursor(g.col+x, g.row0+g.rows-1)
}

// filterTyped is the footer while a filter is typed, w wide, and the
// column of the cursor in it: "filter: " and the text, as when the filter
// is kept, so it never reads as a slash command. What Enter and Esc do is
// in the status bar below. The text keeps a cell for the cursor.
func (m *Shell) filterTyped(w int) (line, int) {
	label := glyph("filter: ", stFaint)
	f := sanitize.Tail(string(m.filter), max(w-label.text.Width()-1, 0))
	l := line{label, sp(f, stBold)}
	return l.fit(w), l.width()
}

// drawOverlay draws an overlay's content blk over the shell's lines, in a
// box or across the screen, as g says.
func (m *Shell) drawOverlay(out []line, w int, g helpGeom, blk []line) {
	if !g.framed {
		drawFull(out, w, g.rows, blk)
		return
	}
	m.drawBox(out, w, g.box, boxFrame{st: stPlain, pad: " "}, blk[:min(len(blk), g.rows)])
}

func (l line) cat(o line) line { return append(append(line{}, l...), o...) }

// take is the first n cells of l, without a … (the box covers the rest);
// a wide cluster cut in two is replaced by a space. It pads to n.
func (l line) take(n int) line {
	var out line
	for _, s := range l {
		if n <= 0 {
			break
		}
		sw := s.text.Width()
		if sw <= n {
			out = append(out, s)
			n -= sw
			continue
		}
		var b strings.Builder
		sanitize.Clusters(s.text.String(), func(c string, cw int) bool {
			if cw > n {
				return false
			}
			b.WriteString(c)
			n -= cw
			return true
		})
		// A prefix of safe text by whole clusters is safe text.
		out = append(out, s.with(sanitize.Line(b.String())))
		break
	}
	return out.fit(out.width() + max(n, 0))
}

// drop is l without its first n cells; a wide cluster cut in two is
// replaced by a space.
func (l line) drop(n int) line {
	var out line
	for _, s := range l {
		sw := s.text.Width()
		switch {
		case n >= sw:
			n -= sw
		case n > 0:
			t := sanitize.Tail(s.text.String(), sw-n)
			out = append(out, glyph(strings.Repeat(" ", sw-n-t.Width()), stPlain), s.with(t))
			n = 0
		default:
			out = append(out, s)
		}
	}
	return out
}

// openHelp pushes the help with an empty filter, scrolled to the top.
func (m *Shell) openHelp() {
	m.push(modeHelp)
	m.filter, m.filtering, m.helpScroll = nil, false, 0
}

// helpKey handles a key while the help is open. Ctrl+C, Ctrl+L and Ctrl+T
// work as anywhere; F1 does nothing (agreed on the
// mockup); ? and Ctrl+/ close it (M4.1a1, B13).
func (m *Shell) helpKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch a := lookupAnywhere(k); a {
	case 0, actHelp, actPrefs, actServerPanel, actNextRoom, actPrevRoom, actRoomByNumber, actNextUnread:
		// Rooms do not change behind the help, and no overlay opens over
		// it. Ctrl+/ closes it, also while a filter is typed (M4.1a1, B13).
		if k == "ctrl+/" || k == "ctrl+_" {
			m.pop()
			return nil
		}
	case actSwitcher:
		// The switcher takes the help's place: after Enter the room is
		// in view (the M2.2c code review). Through do, so that it ends
		// the /add-server follow as Ctrl+O from the input does (B8).
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
	default:
		if rowOf(a).works {
			cmd, _ := m.do(a, k, msg)
			return cmd
		}
	}
	switch k {
	case "esc":
		m.escape()
		return nil
	case "down":
		m.helpScroll = min(m.helpScroll+1, m.helpMaxScroll())
		return nil
	case "up":
		m.helpScroll = max(min(m.helpScroll, m.helpMaxScroll())-1, 0)
		return nil
	}
	if m.filtering {
		switch k {
		case "enter":
			m.filtering = false
		case "backspace", "ctrl+h":
			if n := len(m.filter); n > 0 {
				m.filter = m.filter[:n-1]
			}
			m.helpScroll = 0
		default:
			if msg.Text != "" {
				m.addFilter(msg.Text)
			}
		}
		return nil
	}
	switch k {
	case "q", "?":
		m.pop()
	case "/":
		m.filtering = true
	case "j":
		m.helpScroll = min(m.helpScroll+1, m.helpMaxScroll())
	case "k":
		m.helpScroll = max(min(m.helpScroll, m.helpMaxScroll())-1, 0)
	}
	return nil
}

// addFilter adds typed or pasted text to the filter: its first line, up
// to maxFilter runes.
func (m *Shell) addFilter(s string) {
	s, _, _ = strings.Cut(strings.ReplaceAll(s, "\r", "\n"), "\n")
	m.filter = append(m.filter, []rune(s)...)
	m.filter = m.filter[:min(len(m.filter), maxFilter)]
	m.helpScroll = 0
}
