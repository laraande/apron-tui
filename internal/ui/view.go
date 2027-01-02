package ui

import (
	"net/url"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Sizes of docs/DESIGN.md §8.1.
const (
	minWidth     = 30 // narrower: "terminal too small"
	minHeight    = 4  // shorter: "terminal too small"
	fullHeight   = 8  // from here, the room header and the rule; below, the compact layout
	fullWidth    = 90 // from here, the full sidebar
	narrowWidth  = 60 // from here, the narrow sidebar; below, none
	sidebarFull  = 24
	sidebarSmall = 14
	welcomeWidth = 64 // the welcome screen's text is at most this wide
)

// compact reports the compact layout of 4 to 7 rows: no room header and
// no rule (§8.1). The one place that decides it.
func (m *Shell) compact() bool { return m.height < fullHeight }

// ruleRows is the rows the rule above the input takes: one, none in the
// compact layout.
func (m *Shell) ruleRows() int {
	if m.compact() {
		return 0
	}
	return 1
}

func (m *Shell) View() tea.View {
	if m.crFrame {
		// The frame after a \r: a \n of the same read comes after it,
		// so crlfWindow counts from its end (keymap.go). Only this
		// frame: a later one (a record came) moves nothing.
		defer func() { m.lastEnter, m.crFrame = m.clock(), false }()
	}
	lines, cursor := m.lines()
	m.linkFrame(lines)                                // on the finished rows, overlays and all (M3.10l)
	pictures := m.images(lines)                       // likewise (M3.12c2, B15)
	pictures = append(pictures, m.pictureImages()...) // M3.12e1, M3.12e2: the view's picture
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l.styled(m.opts.NoColor, m.grapheme))
	}
	v := tea.NewView(b.String())
	v.Images = pictures
	v.AltScreen = true
	v.WindowTitle = m.windowTitle()
	v.Cursor = cursor
	// FocusIn and FocusOut, for the attended rule (docs/DESIGN.md §4.5).
	v.ReportFocus = true
	// Taps and the wheel while capture is on (mouse.go, slice M2.4g).
	v.MouseMode = m.mouseMode()
	// The record of what is unread (record.go); nil until the terminal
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
	case modeServer:
		m.overlayServer(out, w, h)
		cur = nil
	case modeView:
		m.overlayView(out, w, h)
		cur = nil
	case modeReact:
		cur = m.overlayReact(out, w, h)
	case modeMembers:
		m.overlayMembers(out, w, h)
		cur = nil
	}
	if m.boxDrawn() {
		m.overlayRefusal(out, w) // under the completion list
	}
	if m.compShown() {
		m.overlayComplete(out, w, h) // over the input, under a menu (M3.1c1)
	}
	if m.menu != nil {
		m.overlayMenu(out, w, h)
		cur = nil
	}
	if m.msgMenu != nil {
		m.overlayMsgMenu(out, w, h)
		cur = nil
	}
	m.overlayMemberMenu(out, w, h) // under a question, as the list
	if m.asking() {
		cur = nil
	}
	return out, cur
}

// shellLines draws sidebar | pane, a rule, the input, and the status bar
// (§8.1; the rules are the M2.2b mockup's option A).
func (m *Shell) shellLines(w, h int) ([]line, *tea.Cursor) {
	g := m.glyphs()
	side := sidebarWidth(w)
	in, cx, cy := m.inputLines(w, h)
	bar := m.replyBarHeight()
	rule := m.ruleRows()
	// The rule, the reply bar, the attached file, the input, the status bar.
	body := h - 1 - rule - len(in) - bar - m.attachHeight()
	var out []line
	pw, ph := m.paneSize()
	pane := m.paneLines(pw, ph)
	for range body - len(pane) - b2i(side == 0 && !m.compact()) {
		pane = append(pane, line{}.fit(pw)) // the rows the reaction picker draws over
	}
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
		// No sidebar: a one-line header names where the pane is (§8.1);
		// the compact layout has none.
		if !m.compact() {
			out = append(out, m.header(w).fit(w))
		}
		out = append(out, pane...)
	}
	switch {
	case rule == 0:
		// The compact layout has no rule: the count is on the status bar.
	case side > 0:
		out = append(out, append(line{glyph(strings.Repeat(g.hrule, side)+g.tee+strings.Repeat(g.hrule, rest), stFaint)}, tail...).fit(w))
	default:
		out = append(out, append(line{glyph(strings.Repeat(g.hrule, rest+1), stFaint)}, tail...).fit(w))
	}
	if bar > 0 {
		switch {
		case m.slash != nil:
			out = append(out, m.slashBar(w)) // M4.1a2, B10
		case m.openLineShown() && !m.replying() && !m.asideOpen():
			out = append(out, m.openLine(w)) // M3.10i, B10
		case m.editing():
			out = append(out, m.editBar(w)) // M3.5a2, B4
		case m.titling():
			out = append(out, m.threadBar(w)) // M3.7a2, B4
		default:
			out = append(out, m.replyBar(w)) // M3.4a1, B6
		}
	}
	if m.attachShown() {
		out = append(out, m.attachRows(w)...) // M4.2b1, B10; M4.2b5, B11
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

// nameWithHost is s's name for a message that names one server among
// others (the "already listed" notice), in at most cells cells: a title
// that shows is followed by the host in parentheses (§3.1: the address is
// shown with the title; N78: the host, with a port that is not the
// default, not the whole address, so two titled servers on one host under
// different paths read alike, as in the header); an untitled server's name
// is its address already, the host not written twice (nameIn). The host is
// the part that tells servers apart, so the title gives way first: one that
// does not fit whole is cut, and left out where fewer than minTitle cells
// are left for it. Only a host that does not fit alone is cut, from the
// left.
func (s server) nameWithHost(cells int) sanitize.Safe {
	if !s.titled() {
		return s.nameIn(cells)
	}
	name := s.name()
	host := cutLeft(s.host(), maxHost)
	room := cells - host.Width() - len(" ()")
	switch {
	case name.Width() <= room:
	case room >= minTitle:
		// Fit pads where a wide character does not fit its last cell.
		name = sanitize.Line(strings.TrimRight(sanitize.Fit(name, room).String(), " "))
	default:
		return cutLeft(s.host(), cells)
	}
	return sanitize.Line(name.String() + " (" + host.String() + ")")
}

// minHost is the fewest cells the "already listed" notice cuts a host to
// (a shorter host is whole): in less room the bar cuts the end of the
// notice's words.
const minHost = 8

// listedNotice is the "already listed" notice of s for room cells: the server's
// name gives way to the words (nameWithHost), but for minHost cells of the
// host.
func (s server) listedNotice(room int) sanitize.Safe {
	const words = " is already listed"
	name := s.nameWithHost(min(room, sanitize.MaxLineWidth) - len(words))
	if least := cutLeft(s.host(), minHost); name.Width() < least.Width() {
		name = least
	}
	return sanitize.Line(name.String() + words)
}

// label is s's address as people read it, raw: drawn only through
// sanitize. The path is escaped, as the web client's URL.pathname is: a
// look-alike letter or a control shows as %XX, never as what it imitates.
// An address that does not parse is shown whole but for its query, which
// may carry a secret (slice M2.4e1, B3).
func (s server) label() string {
	if u, err := url.Parse(s.addr); err == nil && u.Host != "" {
		return u.Host + strings.TrimRight(u.EscapedPath(), "/")
	}
	return addr.Label(s.addr)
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
// can copy. Drawn only through cutLeft. An address that does not parse
// is shown whole but for its query, as label does.
func (s server) host() string {
	if u, err := url.Parse(s.addr); err == nil && u.Host != "" {
		return u.Host
	}
	return addr.Label(s.addr)
}

// current is the server the status bar and the header are about: the
// current room's, else the first (currentIndex).
func (m *Shell) current() *server {
	if len(m.servers) == 0 {
		return nil
	}
	return &m.servers[m.currentIndex()]
}

// currentIndex is the index of the server current returns: the current
// room's, else 0. The status bar's notice hints use it (slice M2.4e2, B8).
func (m *Shell) currentIndex() int {
	if m.viewRoom(m.cur) != nil {
		return m.cur.srv
	}
	return 0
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
		if hint := glyph(g.sep+"Ctrl+O rooms", stFaint); l.width()+hint.text.Width() <= w {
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

// minTitle is the fewest cells of a title the header, and the "already
// listed" notice (nameWithHost), keep beside a host.
const minTitle = 8

// cutLeft is raw, cleaned as an identifier, in at most cells cells: whole,
// or its end after a …. A host's end (its registrable domain) is the part a
// copycat cannot share, so it is the part kept (N78), however long the host
// (Ident would cut it at 64 cells, from the end).
func cutLeft(raw string, cells int) sanitize.Safe { return cutLeftWith(raw, cells, "\u2026") }

// cutLeftWith is cutLeft with ell, a mark of ours, in place of the ….
func cutLeftWith(raw string, cells int, ell string) sanitize.Safe {
	if cells <= 0 {
		return sanitize.Safe{}
	}
	if whole := sanitize.IdentTail(raw, maxHost); whole.Width() <= cells {
		return whole
	}
	// Room for ell: a … is 1 cell, or 2 with RUNEWIDTH_EASTASIAN.
	room := cells - sanitize.StringWidth(ell)
	if room < 0 {
		return sanitize.Safe{}
	}
	return sanitize.Line(ell + sanitize.IdentTail(raw, room).String())
}

// maxHost bounds an address's cells for cutLeft: a DNS name has at most
// 253 bytes, and a path for the label is cut long before this.
const maxHost = 1 << 12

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
	switch norm, err := addr.Normalize(typed); {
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
	case addr.IsInsecure(norm):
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
