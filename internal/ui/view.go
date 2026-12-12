package ui

import (
	"net/url"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Sizes of docs/DESIGN.md §8.1.
const (
	minWidth     = 30 // narrower: "terminal too small"
	minHeight    = 8
	fullWidth    = 90 // from here, the full sidebar
	narrowWidth  = 60 // from here, the narrow sidebar; below, none
	sidebarFull  = 24
	sidebarSmall = 14
	welcomeWidth = 64 // the welcome screen's text is at most this wide
)

// glyphs are the shell's own marks; ASCII mode replaces them (§8.1).
type glyphs struct {
	vrule, hrule, tee, prompt, sep string
	tl, tr, bl, br                 string // the help box's corners
	// The rooms (slice M2.2c): a private room's lock, a thread's arrow
	// under its room, between a room and its thread, the switcher's
	// chosen row, and a count not yet known.
	lock, thread, sub, sel, ell string
	// The pane (slice M2.2d): the selected message's mark and the
	// newer-messages arrow, which the sidebar's rooms-cut-off rows share
	// with their up arrow (slice M2.2d4); the key hints' arrows.
	mark, down, up string
	left, right    string
	// The unread mark (slice M2.2f1).
	dot string
	// A setting a reload changed, in the Preferences (slice M2.2h2).
	applied string
	// A muted room's mark in the sidebar (slice M2.2h3).
	muted string
	// The status in effect in the status menu (slice M2.2h5).
	chosen string
	// The outbox's rows (slice M2.3b2): the gutter of a post that waits
	// and of one that failed, and the dash of `rate limited — …`.
	pend, fail, dash string
	// A text of more lines in the input history (slice M2.3e): "↵ +2
	// lines"; in ASCII "+2 lines".
	ret string
}

var (
	unicodeShell = glyphs{vrule: "│", hrule: "─", tee: "┴", prompt: "› ", sep: " · ", tl: "┌", tr: "┐", bl: "└", br: "┘",
		lock: "\U0001F512 ", thread: " ↳ ", sub: " › ", sel: "▶ ", ell: "…", mark: "▶ ", down: "↓ ", up: "↑ ", left: "←", right: "→", dot: "●", applied: "✓ ", muted: "\U0001F515 ", chosen: "●", pend: "┆", fail: "✗", dash: " — ", ret: "↵"}
	asciiShell = glyphs{vrule: "|", hrule: "-", tee: "+", prompt: "> ", sep: " - ", tl: "+", tr: "+", bl: "+", br: "+",
		lock: "[p] ", thread: " -> ", sub: " > ", sel: "> ", ell: "...", mark: "* ", down: "v ", up: "^ ", left: "<-", right: "->", dot: "o", applied: "* ", muted: "[m] ", chosen: "*", pend: ".", fail: "!", dash: " - "}
)

func (m *Shell) glyphs() glyphs {
	if m.opts.ASCII {
		return asciiShell
	}
	return unicodeShell
}

// style is how a seg is drawn.
type style uint8

const (
	stPlain style = iota
	stBold
	stFaint
	badgeInput  // the INSERT badge
	badgeSelect // the SELECT badge
	badgeHelp   // the HELP badge
	badgeSwitch // the SWITCH badge
	badgeRooms  // the ROOMS badge (slice M2.2d4)
	stCurrent   // the current room's row in the sidebar: reverse video
	stMatch     // a letter the switcher's query matched: bold, underlined
	stChosen    // the switcher's row with the ▶: reverse video
	stChosenMatch
	// The message pane (pane.go).
	stAuthor0 // an author's name: bold, in one of five colors (authorStyle)
	stAuthor1
	stAuthor2
	stAuthor3
	stAuthor4
	stNotice  // a notice's sender ID: bold, in the notice color
	stMark    // the selected message's gutter mark, with a tint: bold
	stMarkRev // the same without color or a tint: bold, reverse video
	stNewer   // the newer-messages row: reverse video
	// The sidebar cursor (slice M2.2d4).
	stCursorCur // its ▶ on the current room's row: bold, reverse video
	// The pane's state rows (slice M2.2e).
	stWarn // the failure and removed-account rows: the warning color
	// Unread marks (slice M2.2f1).
	stMention     // a mention count: bold, in the mention color (yellow)
	stCurBold     // a mark or name on the current room's row: bold, reverse video
	stDivider     // the divider's rule: red
	stDividerText // the divider's words: bold, red
	// The Preferences (slice M2.2h1).
	badgePrefs // the PREFS badge
	stError    // a config.toml that would not load: red
	stApplied  // a setting a reload changed, and its notice: bold, green (slice M2.2h2)
	// Confirm mode (slice M2.3c).
	stAsk // the question: bold, in the warning color
	// The outbox's rows (slice M2.3b2).
	stFailed // a failed post's words, mark and count: bold, red
)

// seg is a run of text in one style. Its text is sanitize.Safe text or one
// of the shell's own glyphs, so the only escape sequences on screen are the
// shell's SGR (docs/DESIGN.md §9.1).
type seg struct {
	text sanitize.Safe
	st   style
	// A run of a rendered message line (pane.go) carries render's style in
	// place of st; gutter marks the gutter column, where the selection
	// mark goes.
	rendered bool
	sgr      ansi.Style
	gutter   bool
	// bg tints the run: the selected message (docs/DESIGN.md §8.6). nil
	// for none.
	bg ansi.Color
}

// with is s with text t.
func (s seg) with(t sanitize.Safe) seg {
	s.text = t
	return s
}

// line is one screen row.
type line []seg

func sp(s sanitize.Safe, st style) seg { return seg{text: s, st: st} }
func glyph(s string, st style) seg     { return seg{text: sanitize.Line(s), st: st} }

func (l line) width() int {
	w := 0
	for _, s := range l {
		w += s.text.Width()
	}
	return w
}

// fit cuts l to w cells, ending a cut in …, and pads it to exactly w.
// Cutting goes through sanitize.Fit, by grapheme cluster, so a cluster the
// terminal measures differently cannot move a rule (§9.1).
func (l line) fit(w int) line {
	var out line
	used := 0
	for _, s := range l {
		sw := s.text.Width()
		if used+sw > w {
			out = append(out, s.with(sanitize.Fit(s.text, w-used)))
			return out
		}
		out = append(out, s)
		used += sw
	}
	if used < w {
		out = append(out, glyph(strings.Repeat(" ", w-used), stPlain))
	}
	return out
}

// styled is the line with the shell's SGR sequences. Without grapheme
// mode each cluster the renderer would measure differently from the layout
// is drawn as a stand-in of the same width (standIns).
func (l line) styled(noColor, grapheme bool) string {
	var b strings.Builder
	for _, s := range l {
		t := s.text
		if !grapheme {
			t = sanitize.StandIns(t, wcAlike)
		}
		st := styleOf(s.st, noColor)
		if s.rendered {
			st = s.sgr
		}
		if s.bg != nil {
			st = st.BackgroundColor(s.bg)
		} else if !s.rendered && s.st == stPlain {
			b.WriteString(t.String())
			continue
		}
		b.WriteString(st.Styled(t.String()))
	}
	return b.String()
}

// wcAlike reports whether a cluster measures the same by code point, as
// Bubble Tea's renderer and the terminal do without Unicode mode 2027, as
// by the client's table; a flag never does (rex draws one 4 cells wide
// there, the renderer counts 2).
func wcAlike(c string) bool {
	for _, r := range c {
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			return false
		}
	}
	return ansi.StringWidthWc(c) == sanitize.ClusterWidth(c)
}

// styleOf maps a style to SGR, in the terminal's own 16-color palette, so
// it follows the user's light or dark scheme. Without color the badge is
// reverse video (agreed on the M2.2b mockup).
func styleOf(st style, noColor bool) ansi.Style {
	var a ansi.Style
	switch st {
	case stBold:
		return a.Bold()
	case stFaint:
		return a.Faint()
	case stCurrent, stChosen:
		return a.Reverse(true)
	case stMatch:
		return a.Bold().Underline(true)
	case stChosenMatch:
		return a.Reverse(true).Bold().Underline(true)
	case stAuthor0, stAuthor1, stAuthor2, stAuthor3, stAuthor4, stNotice:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(paneColors[st-stAuthor0])
	case stMark:
		return a.Bold()
	case stMarkRev, stCursorCur, stCurBold:
		return a.Bold().Reverse(true)
	case stMention, stAsk:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Yellow)
	case stDivider, stDividerText:
		if st == stDividerText {
			a = a.Bold()
		}
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stNewer:
		return a.Reverse(true)
	case stWarn:
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Yellow)
	case stError:
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stFailed:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Red)
	case stApplied:
		a = a.Bold()
		if noColor {
			return a
		}
		return a.ForegroundColor(ansi.Green)
	case badgeInput, badgeSelect, badgeHelp, badgeSwitch, badgeRooms, badgePrefs:
		a = a.Bold()
		if noColor {
			return a.Reverse(true)
		}
		bg := ansi.Blue
		switch st {
		case badgeSelect:
			bg = ansi.Yellow
		case badgeHelp:
			bg = ansi.Magenta
		case badgeSwitch:
			bg = ansi.Green
		case badgeRooms:
			bg = ansi.Cyan
		case badgePrefs:
			bg = ansi.White
		}
		return a.BackgroundColor(bg).ForegroundColor(ansi.Black)
	}
	return a
}

// paneColors are the authors' five colors and the notices' (M2.2d mockup),
// from the terminal's palette.
var paneColors = [...]ansi.BasicColor{ansi.Blue, ansi.Magenta, ansi.Yellow, ansi.Green, ansi.Red, ansi.Cyan}

func (m *Shell) View() tea.View {
	lines, cursor := m.lines()
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.styled(m.opts.NoColor, m.grapheme))
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	v.WindowTitle = "apron-tui" // fixed: never server data (§8.1)
	v.Cursor = cursor
	// FocusIn and FocusOut, for the attended rule (docs/DESIGN.md §4.5).
	v.ReportFocus = true
	// The record of what is unread (status.go); nil until the terminal
	// answered the query.
	v.ProgramStatus = m.record.shown
	return v
}

// lines draws the screen at the current size, and says where the cursor
// goes (nil: hidden).
func (m *Shell) lines() ([]line, *tea.Cursor) {
	w, h := m.width, m.height
	if w < minWidth || h < minHeight {
		// One line until the terminal grows (§8.1).
		l := line{glyph("apron-tui: terminal too small", stPlain)}
		if w < l.width() {
			l = line{glyph("terminal too small", stPlain)}
		}
		return []line{l.fit(max(w, 0))}, nil
	}
	if m.welcome {
		return m.welcomeLines(w, h)
	}
	out, cur := m.shellLines(w, h)
	top := m.top()
	if m.asking() && len(m.stack) > 1 {
		// A question over an overlay keeps it drawn: the badge names it
		// (found in the spec review). Its keys wait, so no cursor.
		top = m.stack[len(m.stack)-2]
	}
	switch top {
	case modeHelp:
		cur = m.overlayHelp(out, w, h)
	case modeSwitch:
		cur = m.overlaySwitch(out, w, h)
	case modeHistory:
		cur = m.overlayHistory(out, w, h)
	case modePrefs:
		m.overlayPrefs(out, w, h)
		cur = nil
	}
	if m.menu != nil {
		m.overlayMenu(out, w, h)
		cur = nil
	}
	if m.asking() {
		cur = nil
	}
	return out, cur
}

// sidebarWidth is the sidebar's width at terminal width w; 0 for none.
func sidebarWidth(w int) int {
	switch {
	case w >= fullWidth:
		return sidebarFull
	case w >= narrowWidth:
		return sidebarSmall
	}
	return 0
}

// shellLines draws sidebar | pane, a rule, the input, and the status bar
// (§8.1; the rules are the M2.2b mockup's option A).
func (m *Shell) shellLines(w, h int) ([]line, *tea.Cursor) {
	g := m.glyphs()
	side := sidebarWidth(w)
	in, cx, cy := m.inputLines(w, h)
	body := h - 2 - len(in) // the rule, the input, the status bar
	var out []line
	pw, ph := m.paneSize()
	pane := m.paneLines(pw, ph)
	// The rule; on it, at the right, the input's rows out of view
	// (slice M2.3a, decision 2A).
	more := m.inputMore(w, h)
	mw := sanitize.Line(more).Width()
	tail := line{}
	if mw > 0 && mw+2 < w-side-1 {
		tail = line{glyph(more, stWarn), glyph(strings.Repeat(g.hrule, 2), stFaint)}
	}
	rest := max(w-side-1-tail.width(), 0)
	if side > 0 {
		sl := m.sidebar(side, body)
		for i := range body {
			out = append(out, append(append(sl[i], glyph(g.vrule, stFaint), glyph(" ", stPlain)), pane[i]...).fit(w))
		}
	} else {
		// No sidebar: a one-line header names where the pane is (§8.1).
		out = append(out, m.header(w).fit(w))
		out = append(out, pane...)
	}
	if side > 0 {
		out = append(out, append(line{glyph(strings.Repeat(g.hrule, side)+g.tee+strings.Repeat(g.hrule, rest), stFaint)}, tail...).fit(w))
	} else {
		out = append(out, append(line{glyph(strings.Repeat(g.hrule, rest+1), stFaint)}, tail...).fit(w))
	}
	out = append(out, in...)
	out = append(out, m.status(w))
	var cur *tea.Cursor
	if m.top() == modeInput {
		cur = tea.NewCursor(cx, h-1-len(in)+cy)
	}
	return out, cur
}

// name is how server s is named (N78, as the web client does): its title,
// or else its address as people read it, the host and path without the
// scheme or a trailing / (servers can share a host under different paths).
func (s server) name() sanitize.Safe {
	if s.titled() {
		return sanitize.Ident(s.title)
	}
	return sanitize.Ident(s.label())
}

// label is s's address as people read it, raw: drawn only through
// sanitize. The path is escaped, as the web client's URL.pathname is: a
// look-alike letter or a control shows as %XX, never as what it imitates.
func (s server) label() string {
	if u, err := url.Parse(s.addr); err == nil && u.Host != "" {
		return u.Host + strings.TrimRight(u.EscapedPath(), "/")
	}
	return s.addr
}

// nameIn is s's name in at most cells cells: a title cut at its end; an
// untitled server's host and path when they fit, else its host alone, cut
// from the left so that its end shows (N78).
func (s server) nameIn(cells int) sanitize.Safe {
	if s.titled() {
		t := sanitize.Ident(s.title)
		return sanitize.Fit(t, min(cells, t.Width()))
	}
	if l := sanitize.IdentTail(s.label(), maxHost); l.Width() <= cells {
		return l
	}
	return cutLeft(s.host(), cells)
}

// titled reports whether the server has a title that shows: one of only
// controls does not, and then its address (host and path) is its name, and
// the host is not drawn twice.
func (s server) titled() bool { return sanitize.Ident(s.title).Width() > 0 }

// host is the host of s's address, raw, with a port that is not the
// default (the address is normalized): shown with a title, which a server
// can copy. Drawn only through cutLeft.
func (s server) host() string {
	if u, err := url.Parse(s.addr); err == nil && u.Host != "" {
		return u.Host
	}
	return s.addr
}

// sidebar draws n rows of width w: each server's name, its host under a
// title (N78), "signed out" for a server without an account, and its
// rooms (slice M2.2c, docs/DESIGN.md §8.4). It keeps its focus row in view,
// the cursor's in ROOMS and the current room otherwise, moving from
// m.sideTop only as far as needed, with "↑ N more"/"↓ N more" rows where
// rooms are cut off (sideWindow). The last column is left blank, before
// the rule.
func (m *Shell) sidebar(w, n int) []line {
	g := m.glyphs()
	rows, room, focus := m.sideRows(w)
	// m.sideTop is where settleRooms left it; the window is worked out
	// again here, so drawing never moves it.
	first, up, down := sideWindow(room, n, focus, m.sideTop)
	more := func(arrow string, k int) line {
		return line{glyph(arrow+strconv.Itoa(k)+" more", stFaint)}
	}
	out := make([]line, n)
	for i := range out {
		var l line
		switch {
		case i == 0 && up:
			l = more(g.up, countRooms(room, 0, first+1))
		case i == n-1 && down:
			l = more(g.down, countRooms(room, first+n-1, len(room)))
		case first+i < len(rows):
			l = rows[first+i]
		}
		out[i] = l.fit(w - 1).append(glyph(" ", stPlain))
	}
	return out
}

// sideRows is the sidebar at width w before it is cut to the screen: its
// rows, which of them are rooms, and the focus row, the cursor's in ROOMS
// and else the current room's (-1: none).
func (m *Shell) sideRows(w int) (rows []line, room []bool, focus int) {
	focus = -1
	want := m.cur
	if m.inRooms() {
		want = m.cursor
	}
	head := m.inRooms() && m.cursorHead // the focus is a heading (M2.2h5)
	add := func(l line, isRoom bool) {
		rows = append(rows, l)
		room = append(room, isRoom)
	}
	k := 0 // the next row of m.order
	for i, s := range m.servers {
		if i > 0 {
			add(line{}, false)
		}
		if head && want.srv == i {
			focus = len(rows)
		}
		// Your status after the host, or after an untitled server's name
		// (slice M2.2h5, decision 3A).
		add(m.headRow(i, w-1), false)
		if s.titled() {
			// N78: always, as the web client does; cut from the left.
			add(m.hostRow(&m.servers[i], w-1), false)
		}
		switch {
		case s.problem != "":
			// The reason is in the status bar; a row for it in the pane
			// comes with the pane's state rows (M2.2e).
			add(line{glyph("not connected", stFaint)}, false)
		case s.lastErr != "" && &m.servers[i] != m.current():
			// N93: a server error with no room to show it in yet; the
			// current server's is in the status bar.
			add(line{sp(sanitize.Fit(sanitize.Line(s.lastErr), w-1), stFaint)}, false)
		case s.askInsecure:
			// N79: the status bar asks.
			add(line{glyph("not connected", stFaint)}, false)
		case s.signedOut:
			// Enter on the heading signs in (docs/DESIGN.md §7.1): the
			// longest hint that fits whole, only where Enter does it (the
			// cursor on the heading, or the empty input with no room). In
			// the input, Enter sends the draft.
			t := "signed out"
			hints := []string{"Enter to sign in", "Enter"}
			if !(head && m.cursor.srv == i) && !m.enterSignsIn(i) {
				hints = nil
			}
			for _, h := range hints {
				if l := t + m.glyphs().sep + h; sanitize.Line(l).Width() <= w-1 {
					t = l
					break
				}
			}
			add(line{glyph(t, stFaint)}, false)
		}
		for ; k < len(m.order) && m.order[k].ref.srv == i; k++ {
			if !head && m.order[k].ref == want {
				focus = len(rows)
			}
			add(m.roomRow(k, w-1), true)
		}
	}
	return rows, room, focus
}

// sideShape is sideRows without drawing: which rows are rooms, and the
// focus row. settleRooms runs it after every message, so it draws nothing
// and reuses buf (found by the spec review: drawing every row there cost
// 1.5 ms an event with 500 rooms). TestSideShapeMatchesRows keeps the two
// in step.
func (m *Shell) sideShape(buf []bool) (room []bool, focus int) {
	room, focus = buf[:0], -1
	want := m.cur
	if m.inRooms() {
		want = m.cursor
	}
	head := m.inRooms() && m.cursorHead
	k := 0
	for i, s := range m.servers {
		if i > 0 {
			room = append(room, false)
		}
		if head && want.srv == i {
			focus = len(room)
		}
		room = append(room, false)
		if s.titled() {
			room = append(room, false)
		}
		if s.problem != "" || (s.lastErr != "" && &m.servers[i] != m.current()) || s.askInsecure || s.signedOut {
			room = append(room, false)
		}
		for ; k < len(m.order) && m.order[k].ref.srv == i; k++ {
			if !head && m.order[k].ref == want {
				focus = len(room)
			}
			room = append(room, true)
		}
	}
	return room, focus
}

// roomRow draws row k of the order in w cells: its number (the first nine
// rows), a thread's arrow, the room's label, and … at the end until it has
// recovered once. The current room is in reverse video. The sidebar
// cursor's row has ▶ (ASCII *) in place of its number and, with color, a
// tint (the M2.2d4 mockup's decision 1).
func (m *Shell) roomRow(k, w int) line {
	g := m.glyphs()
	row := m.order[k]
	r := m.roomOf(row.ref)
	num := "  "
	if n := numberAt(k); n > 0 {
		num = string(rune('0'+n)) + " "
	}
	isCursor := m.cursorOn(row.ref)
	head := line{glyph(num, stFaint)}
	if isCursor {
		head = line{glyph(g.mark, stMark)}
	}
	if row.thread {
		head = append(head, glyph(g.thread, stFaint))
	}
	cur := row.ref == m.cur
	// The mark at the row's end, after a space, and the name bold while
	// the room has unread messages (the M2.2f mockup's decision 1A).
	var tail line
	if mk, ok := m.mark(r, cur); ok {
		tail = line{mk}
	}
	name := stPlain
	if r.unreadName() {
		name = stBold
	}
	// Muted (the M2.2h3 mockup's decision 4A): 🔕 before the name, after
	// a lock, as 🔒 (ASCII [m]), and the row dim; a thread muted with its
	// room is dim without a mark of its own (N104). Unread marks stay at
	// the end: mentions still ring there.
	label := r.label(g, row.thread)
	now := m.clock()
	sc := m.servers[row.ref.srv].scopes[row.ref.id]
	if sc.MutedAt(now) {
		name = stFaint
		if ownMute(r, sc, now) {
			label = sanitize.Ident(g.muted + label.String())
			if r.private {
				// After the lock; the name as label has it, its marks
				// stripped or its room_id (found by the code review).
				label = sanitize.Ident(g.lock + g.muted + strings.TrimPrefix(r.label(g, row.thread).String(), g.lock))
			}
		}
	}
	room := max(w-head.width()-tail.width(), 0)
	l := head.cat(line{sp(label, name)}.fit(room)).cat(tail).fit(w)
	switch {
	case cur:
		// Reverse video; what is bold stays bold in it, so the mark does
		// not vanish into the bar.
		for i := range l {
			if l[i].st == stBold || l[i].st == stCurBold {
				l[i].st = stCurBold
			} else {
				l[i].st = stCurrent
			}
		}
		if isCursor {
			l[0].st = stCursorCur
		}
	case isCursor:
		if tint := m.tint(); tint != nil {
			for i := range l {
				l[i].bg = tint
			}
		}
	}
	return l
}

func (l line) append(s seg) line { return append(l, s) }

// current is the server the status bar and the header are about: the
// current room's, else the first.
func (m *Shell) current() *server {
	if len(m.servers) == 0 {
		return nil
	}
	if m.roomOf(m.cur) != nil {
		return &m.servers[m.cur.srv]
	}
	return &m.servers[0]
}

// header is the room header of the layout without a sidebar: the current
// room and its server, and the switcher's key where it fits whole; without
// a room, the current server.
func (m *Shell) header(w int) line {
	s := m.current()
	if s == nil {
		return line{}
	}
	if row, ok := m.rowOfRef(m.cur); ok {
		g := m.glyphs()
		sep := glyph(g.sep, stFaint)
		name := m.fullName(row)
		// Unread elsewhere in place of the hint (docs/DESIGN.md §8.1, the
		// M2.2f mockup): "· 2 unread elsewhere (1)", or "· 2 unread" where
		// that does not fit; the server's title gives way first.
		if n, men := m.elsewhere(); n > 0 {
			var tail line
			for _, words := range []string{" unread elsewhere", " unread"} {
				tail = line{sep, glyph(strconv.Itoa(n)+words, stBold)}
				if men > 0 {
					tail = append(tail, glyph(" ("+strconv.Itoa(men)+")", stMention))
				}
				if name.Width()+sep.text.Width()+minTitle+tail.width() <= w {
					break
				}
			}
			if name.Width()+sep.text.Width()+minTitle+tail.width() > w {
				// The title goes before the count is cut (found by the
				// code review).
				return append(line{sp(name, stBold)}, tail...)
			}
			room := w - name.Width() - sep.text.Width() - tail.width()
			return append(line{sp(name, stBold), sep, sp(s.nameIn(room), stFaint)}, tail...)
		}
		l := line{sp(name, stBold), sep, sp(s.nameIn(max(w-name.Width()-sep.text.Width(), minTitle)), stFaint)}
		if hint := glyph(g.sep+"Ctrl+K rooms", stFaint); l.width()+hint.text.Width() <= w {
			l = append(l, hint)
		}
		return l
	}
	if !s.titled() {
		return line{sp(s.nameIn(w), stBold)}
	}
	// N78: the host has the room first, cut from the left; the title takes
	// the rest, at least minTitle cells of it.
	sep := glyph(m.glyphs().sep, stFaint)
	avail := w - sep.text.Width()
	host := cutLeft(s.host(), avail-min(s.name().Width(), minTitle))
	return line{sp(s.nameIn(avail-host.Width()), stBold), sep, sp(host, stFaint)}
}

// minTitle is the fewest cells of a title the header keeps beside a host.
const minTitle = 8

// cutLeft is raw, cleaned as an identifier, in at most cells cells: whole,
// or its end after a …. A host's end (its registrable domain) is the part a
// copycat cannot share, so it is the part kept (N78), however long the host
// (Ident would cut it at 64 cells, from the end).
func cutLeft(raw string, cells int) sanitize.Safe {
	if cells <= 0 {
		return sanitize.Safe{}
	}
	if whole := sanitize.IdentTail(raw, maxHost); whole.Width() <= cells {
		return whole
	}
	return sanitize.Line("\u2026" + sanitize.IdentTail(raw, cells-1).String())
}

// maxHost bounds an address's cells for cutLeft: a DNS name has at most
// 253 bytes, and a path for the label is cut long before this.
const maxHost = 1 << 12

// status draws the status bar: the badge (always leftmost), then by
// priority the connection state and the server, and the key hint on the
// right. What does not fit is dropped from the right; the hint goes first
// (§8.1). The outbox's count is with the pause (slice M2.3a); the typing
// line comes later (M3).
func (m *Shell) status(w int) line {
	g := m.glyphs()
	top := m.top()
	if top == modeConfirm && len(m.stack) > 1 {
		// Confirm has the badge of the mode below it (docs/DESIGN.md §8.2).
		top = m.stack[len(m.stack)-2]
	}
	st := badgeInput
	switch top {
	case modeSelection:
		st = badgeSelect
	case modeHelp:
		st = badgeHelp
	case modeSwitch, modeHistory:
		// The input history's popup is the switcher's box (slice M2.3e).
		st = badgeSwitch
	case modeRooms:
		st = badgeRooms
	case modePrefs:
		st = badgePrefs
	}
	badge := glyph(" "+top.badge()+" ", st)
	if m.asking() {
		return m.askStatus(w, badge)
	}
	var items []sanitize.Safe
	var hint string
	var hints []string                                               // in place of hint: the first that fits
	var reason sanitize.Safe                                         // why the server is not connected (N79)
	itemSt := stPlain                                                // the held hint's style (B9); a notice has its own
	held := false                                                    // the held hint is in items[0] (N120, B9)
	heldShort := sanitize.Line("not loaded above" + g.sep + "/read") // its short form
	if m.welcome {
		items = append(items, sanitize.Line("no servers"))
		hint = "Ctrl+C quits"
	} else {
		if s := m.current(); s != nil {
			// At most Ident's 64 cells; an untitled server's host keeps its
			// end there too (N78).
			items = append(items, sanitize.Line(stateText(*s)), s.nameIn(sanitize.MaxIdentWidth))
			if s.guest {
				// D§5.1: next to the title while the account is a guest
				// without a token.
				items = append(items, sanitize.Line("guest (new identity)"))
			}
			reason = sanitize.Line(s.problem)
			if s.problem == "" {
				// N93: until it is placed in a room; N79's reason first.
				reason = sanitize.Line(s.lastErr)
			}
		}
		hint = "Esc select" + g.sep + "Ctrl+C quits"
		rooms := len(m.order) > 0
		if rooms {
			hint = "Esc select" + g.sep + "Ctrl+K rooms"
		}
		switch {
		case top == modeSwitch:
			hint = "Enter go" + g.sep + "Esc close"
		case top == modeHistory:
			// B9, as the switcher's (slice M2.3e).
			hint = "Enter use" + g.sep + "Esc close"
		case top == modeSelection:
			// The M2.2d mockup's hints, longest first.
			// ← rooms came with the sidebar cursor (M2.2d4); under 60
			// columns ← opens the switcher, so the hint stands there too.
			// Without rooms ← does nothing, and the hint goes (the code
			// review).
			left := ""
			if rooms {
				left = g.left + " rooms" + g.sep
			}
			hints = []string{
				"j/k move" + g.sep + "g/G ends" + g.sep + "Space/b page" + g.sep + left + "? help" + g.sep + "i back",
				"j/k move" + g.sep + left + "? help" + g.sep + "i back",
				"? help" + g.sep + "i back",
			}
			if m.selRetry() {
				// The M2.2e mockup: R first while a row that offers it is
				// selected.
				hints = []string{"R retry" + g.sep + "j/k move" + g.sep + "i back", "R retry" + g.sep + "i back", "R retry"}
			}
			if o := m.selOut(); o != nil {
				// An outbox row: its keys (the M2.3b2 mockup's decision 2B).
				hints = []string{o.keys, o.short}
			}
		case top == modeRooms:
			// The M2.2d4 mockup's hints, longest first; m where the
			// cursor's server takes mutes (slice M2.2h3).
			mute := ""
			if c := m.cursor; c.srv >= 0 && c.srv < len(m.servers) && m.servers[c.srv].mutes() {
				mute = "m mute" + g.sep
				if m.cursorHead {
					// On a heading (slice M2.2h5).
					mute = "s status" + g.sep
				}
			}
			goHint := "Enter go" + g.sep
			if m.cursorHead {
				goHint = ""
			}
			hints = []string{
				"j/k move" + g.sep + goHint + mute + g.right + " messages" + g.sep + "? help" + g.sep + "i back",
				"j/k move" + g.sep + goHint + mute + "i back",
				mute + "i back",
				"i back",
			}
		case top == modeHelp && m.filtering:
			hint = "Enter keep" + g.sep + "Esc clear"
		case top == modeHelp && len(m.filter) > 0:
			hint = "Esc clear" + g.sep + "q close"
		case top == modePrefs:
			hints = []string{"p pause" + g.sep + "Esc close", "Esc close"}
		case top == modeHelp:
			hint = "Esc close"
		}
		if m.menu != nil {
			hints = []string{"Esc back"}
		}
		if n := m.notice; n != nil {
			// In place of the state and the server's name (the M2.2h3
			// mockup); the reason waits.
			items, reason = []sanitize.Safe{n.text}, sanitize.Safe{}
		} else if m.heldHint(top) {
			// N120, B9 (slice M2.4b): why the room is not read, in the
			// notice's place; a notice and away or idle take it.
			// Its short form under 60 columns, or where the long one
			// does not fit (below, once the pause's width is known).
			text := "unread messages above are not loaded" + g.sep + "/read marks this room read"
			if w < 60 {
				text = heldShort.String()
			}
			items, reason, itemSt = []sanitize.Safe{sanitize.Line(text)}, sanitize.Safe{}, stWarn
			held = true
		}
	}
	// The pause (the M2.2h3 mockup's decision 7A): after the state and the
	// name, never dropped before them; a notice is cut first.
	var paused line
	if !m.welcome {
		// With dnd before it (slice M2.2h5, decision 6A), and the outbox's
		// count before both (slice M2.3b2, decision 3A).
		paused = m.countLine()
		if q := m.quietText(); q != "" {
			if len(paused) > 0 {
				paused = append(paused, glyph(g.sep, stFaint))
			}
			paused = append(paused, glyph(q, stWarn))
		}
	}
	sepW0 := sanitize.Line(g.sep).Width()
	pausedW := 0
	if len(paused) > 0 {
		pausedW = sepW0 + paused.width()
	}
	if n := m.notice; (n != nil || itemSt != stPlain) && !m.welcome {
		room := w - badge.text.Width() - 1 - pausedW
		if n == nil && items[0].Width() > room {
			items[0] = heldShort
		}
		if items[0].Width() > room {
			items[0] = sanitize.Fit(items[0], max(room, 0))
		}
	}
	hintSt := stFaint
	if a := m.away(); a != "" && !m.welcome {
		// Not attended (the M2.2f mockup's decision 3A), in every mode.
		hints, hintSt = []string{a + g.sep + "not marking read" + g.sep + "any key", a + g.sep + "any key", a}, stWarn
	}
	switch {
	case m.welcome:
	case m.lfHint && top == modeInput && m.menu == nil:
		// A lone \n made a line break (docs/DESIGN.md §8.3; decision 3A).
		hints, hintSt = []string{"Return made a new line? /set return lf", "/set return lf"}, stWarn
	case top == modeInput && m.menu == nil && m.outAttention():
		// A post of this room failed or has no reply for 30 s: Up
		// reaches it first (the M2.3b2 mockup's decision 2B).
		hints, hintSt = []string{g.up + "retry or discard"}, stWarn
	}
	sepW := sanitize.Line(g.sep).Width()
	need := func(n int, withHint bool) int {
		t := badge.text.Width() + pausedW
		for i, it := range items[:n] {
			t += it.Width()
			if i == 0 {
				t++
			} else {
				t += sepW
			}
		}
		if withHint {
			t += 2 + sanitize.Line(hint).Width()
		}
		return t
	}
	if hints == nil {
		hints = []string{hint}
	}
	n, withHint := len(items), false
	fitHint := func() {
		for _, h := range hints {
			hint = h
			if need(n, true)+reasonWidth(reason, sepW) <= w {
				withHint = true
				break
			}
		}
	}
	fitHint()
	if held && !withHint && (hintSt == stWarn || top == modeSelection) && items[0].Width() > heldShort.Width() {
		// A warning, or the selected row's keys, is worth more than the
		// held hint's long form: the short one leaves it room (K1 of PR
		// #206's code review).
		items[0] = heldShort
		fitHint()
	}
	for n > 0 && need(n, false) > w {
		n--
	}
	l := line{badge}
	for i, it := range items[:n] {
		if i == 0 {
			l = append(l, glyph(" ", stPlain))
		} else {
			l = append(l, glyph(g.sep, stFaint))
		}
		st := itemSt
		if m.notice != nil && !m.welcome {
			st = m.notice.st
		}
		l = append(l, sp(it, st))
	}
	if len(paused) > 0 && l.width()+pausedW <= w {
		sep := glyph(g.sep, stFaint)
		if len(l) == 1 {
			sep = glyph(" ", stPlain)
		}
		l = append(append(l, sep), paused...)
	}
	// The reason comes last, cut to the room left: it can be long (a path),
	// and must not push the state and the name out.
	if left := w - l.width() - sepW; reason.Width() > 0 && n == len(items) && left >= minReason {
		l = append(l, glyph(g.sep, stFaint), sp(sanitize.Fit(reason, min(left, reason.Width())), stPlain))
	}
	if withHint {
		gap := w - l.width() - sanitize.Line(hint).Width()
		l = append(l, glyph(strings.Repeat(" ", max(gap, 1)), stPlain), glyph(hint, hintSt))
	}
	return l.fit(w)
}

// heldHint reports whether the status bar says why the room in view is
// not read (N120, B9): it is held back with its newest message drawn, in
// the input or selection mode (an overlay has hints of its own), and the
// terminal attended: away and idle take its place. So does the server's
// state while it is not live: the hint would hide the state, the name and
// the reason for as long as the room stays held (the interim answer,
// docs/BACKLOG.md "The held hint while not connected").
func (m *Shell) heldHint(top mode) bool {
	s := m.current()
	return (top == modeInput || top == modeSelection) && m.menu == nil &&
		m.away() == "" && s != nil && stateText(*s) == client.Live.String() &&
		m.heldInView()
}

// askStatus is the status bar while a question is open (option A, agreed
// 2026-12-09, in place of the M2.3c mockup's row over the input): the
// badge of the mode below, the question in place of everything else on
// the left (the state, the name, the count, the pause), bold in the
// warning color, and its keys on the right. What does not fit goes in
// this order: the keys (the question ends with y/N), the question's long
// form for its short one (`, 1 may still post`, `21 lines`), then the
// badge. A notice meanwhile (a paste left out), or else the away hint
// (the M2.2f mockup's decision 3A, in every mode), takes the keys' place
// and is worth more than them: the short question is tried with it
// before it goes.
func (m *Shell) askStatus(w int, badge seg) line {
	g := m.glyphs()
	c := m.confirm
	short := c.short
	if short == "" {
		short = c.question
	}
	var says []seg // in place of the keys: a notice, or the away hint, longest first
	if n := m.notice; n != nil {
		says = []seg{sp(n.text, n.st)}
	} else if a := m.away(); a != "" {
		for _, h := range []string{a + g.sep + "not marking read" + g.sep + "any key", a + g.sep + "any key", a} {
			says = append(says, glyph(h, stWarn))
		}
	}
	type try struct {
		q     string
		right *seg
	}
	var tries []try
	if len(says) == 0 {
		keys := glyph("y yes"+g.sep+"n no", stFaint)
		tries = []try{{c.question, &keys}, {c.question, nil}, {short, nil}}
	} else {
		for _, q := range []string{c.question, short} {
			for i := range says {
				tries = append(tries, try{q, &says[i]})
			}
		}
		tries = append(tries, try{c.question, nil}, try{short, nil})
	}
	for _, t := range tries {
		l := line{badge, glyph(" ", stPlain), glyph(t.q, stAsk)}
		if t.right == nil {
			if l.width() <= w {
				return l.fit(w)
			}
			continue
		}
		if gap := w - l.width() - t.right.text.Width(); gap >= 2 {
			return append(l, glyph(strings.Repeat(" ", gap), stPlain), *t.right).fit(w)
		}
	}
	return line{glyph(" ", stPlain), glyph(short, stAsk)}.fit(w)
}

// minReason is the fewest cells worth showing of a reason in the status
// bar.
const minReason = 12

// reasonWidth is the width the reason adds to the status bar, separator
// included.
func reasonWidth(r sanitize.Safe, sepW int) int {
	if r.Width() == 0 {
		return 0
	}
	return sepW + r.Width()
}

// stateText is a server's connection state in words; the reason for "not
// connected" is the status bar's last item.
func stateText(s server) string {
	switch {
	case s.problem != "" || s.askInsecure:
		return "not connected"
	case s.signedOut:
		return "signed out"
	case s.session == nil || s.state == client.Idle:
		// Before the session's first state: it is about to connect.
		return client.Connecting.String()
	}
	return s.state.String()
}

// welcomeLines draws the welcome screen (docs/DESIGN.md §7.1; the M2.2b
// mockup's option A): short paragraphs at the top left, at most 64
// columns wide, the address field, and a line under it saying where the
// address connects, or why it cannot.
func (m *Shell) welcomeLines(w, h int) ([]line, *tea.Cursor) {
	g := m.glyphs()
	tw := min(w-2, welcomeWidth)
	var rows []line
	para := func(s string, st style) {
		for _, l := range wrap(s, tw) {
			rows = append(rows, line{glyph(l, st)})
		}
	}
	rows = append(rows, line{}, line{glyph("apron-tui", stBold)}, line{})
	para("No servers yet. Type the address of an Apron server and press Enter to sign in.", stPlain)
	rows = append(rows, line{})
	para("An address looks like wss://chat.example/ws. A host name works too: chat.example becomes wss://chat.example/.", stFaint)
	rows = append(rows, line{})
	label := glyph("Address "+g.prompt, stBold)
	lw := label.text.Width()
	a := sanitize.Tail(string(m.addr), tw-lw-1)
	fieldRow := len(rows)
	rows = append(rows, line{label, sp(a, stPlain)})
	indent := glyph(strings.Repeat(" ", lw), stPlain)
	under := func(s string, st style) {
		for _, l := range wrap(s, tw-lw) {
			rows = append(rows, line{indent, glyph(l, st)})
		}
	}
	typed := strings.TrimSpace(string(m.addr))
	switch norm, err := auth.Normalize(typed); {
	case typed == "":
		under("for example chat.example", stFaint)
	case err != nil:
		under("not an address: "+err.Error(), stFaint)
	case len(m.welcomeSays) > 0:
		// After a sign-in from here (signin.go): why not, then its notes.
		for k, s := range m.welcomeSays {
			st := stWarn
			if k > 0 || s == "sign-in cancelled" {
				st = stPlain
			}
			under(sanitize.Line(s).String(), st)
		}
	case auth.IsInsecure(norm):
		// N79: the sign-in asks first.
		under("connects to "+norm+", not encrypted", stWarn)
	default:
		under("connects to "+norm, stFaint)
	}
	rows = append(rows, line{})
	para("Signing in shows a link to open in a browser, on this machine or another one.", stFaint)

	out := make([]line, 0, h)
	for i := 0; i < h-1; i++ {
		var l line
		if i < len(rows) {
			l = append(line{glyph(" ", stPlain)}, rows[i]...)
		}
		out = append(out, l.fit(w))
	}
	out = append(out, m.status(w))
	if fieldRow >= h-1 {
		return out, nil
	}
	return out, tea.NewCursor(1+lw+a.Width(), fieldRow)
}
