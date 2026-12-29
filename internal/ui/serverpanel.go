package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The server panel (docs/DESIGN.md §8.13; slice M2.4e1, brief
// docs/briefs/M2.4e1.md, the M2.4e mockup): a mode on the stack that shows
// one server's top and its log (serverlog.go) in the Preferences' box
// (B3). F3 opens it anywhere, S in selection mode and the sidebar cursor
// (B1); Tab and Shift+Tab move between the servers, and it scrolls as one
// page whose first row stays put (B2). It opens at the log's end, and
// follows new entries there; scrolled up, it keeps its lines (B10).

const (
	panelLabel  = 14 // the top's label column, its gap included (B4)
	panelNarrow = 50 // under this many columns inside: labels above values, `n/N` (B3, B4)
	logTimeW    = 10 // an entry's `15:04:05` and two spaces (B5)
)

// panelPos is where the panel is scrolled: at the log's end, which it
// follows; or with row (a row of the top, seq < 0) or row off of the log
// entry seq (logEntry.seq) first on the page, so that the same lines stay
// while entries come and go (B10; a welcome's removal, slice M2.4e2 B3).
type panelPos struct {
	end      bool
	row      int
	seq, off int
}

// panelRef is what a row of the panel's page shows: a row of the top
// (seq -1), or row off of log entry seq: its text rows from off 0, and its
// day separator, when it has one, at off -1, so that a text row's off is
// the same whether the separator is drawn or not (B10: when the ring
// drops the entry before it, the oldest entry keeps a separator only if
// it is not today's).
type panelRef struct{ seq, off int }

// openServer opens the panel (B1): in the sidebar cursor on the server of
// the row under it, a heading or a room; otherwise on the current room's
// server, or with no current room the first server. With no server it
// opens nothing. It takes that server's notice out of the status bar
// (slice M2.4e2, B6), as Tab and Shift+Tab onto a server do.
func (m *Shell) openServer() {
	if len(m.servers) == 0 {
		return
	}
	i := 0
	switch {
	case m.top() == modeRooms && m.cursor.srv >= 0 && m.cursor.srv < len(m.servers):
		i = m.cursor.srv
	case m.viewRoom(m.cur) != nil:
		i = m.cur.srv
	}
	m.push(modeServer)
	m.panelSrv, m.panelPos = i, panelPos{end: true}
	m.clearNote(i) // slice M2.4e2, B6
}

// logCommandLine is /log (slice M3.10b, B8, B10): a local command, never sent
// (N116). It opens the panel as F3 does, saved to the input history and the
// draft cleared; Esc goes back to the input. With a word after it, it says
// it takes none, and the draft is kept.
func (m *Shell) logCommandLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/log takes nothing after it", stWarn)
	}
	m.remember(text)
	m.draft, m.back, m.inTop = nil, 0, 0
	m.openServer()
	return nil
}

// barServer is the server the status bar shows: the panel's while it is
// open (B3), else the current one.
func (m *Shell) barServer() *server {
	for _, md := range m.stack {
		if md == modeServer && m.panelSrv < len(m.servers) {
			return &m.servers[m.panelSrv]
		}
	}
	return m.current()
}

// serverKey handles a key while the panel is open (B2): Tab and
// Shift+Tab move between the servers, wrapping, each at its log's end;
// the scroll keys scroll it, never the pane under it; Esc or q closes it.
// F1, F2, F3, the room keys, , and S do nothing; Ctrl+O swaps it for the
// switcher, as in the Preferences; Ctrl+C, Ctrl+L and Ctrl+T work as
// anywhere, and Ctrl+Y does nothing: capture is off while it is open
// (slice M2.4g, B5).
func (m *Shell) serverKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if lookup(k, modeServer, false) == actServerStep {
		if n := len(m.servers); n > 1 {
			step := map[string]int{"tab": 1, "shift+tab": n - 1}[k]
			m.panelSrv, m.panelPos = (m.panelSrv+step)%n, panelPos{end: true}
			m.clearNote(m.panelSrv) // slice M2.4e2, B6
		}
		return nil
	}
	g, rows, refs := m.panelLayout(m.width, m.height)
	page, _ := overlayList(g.rows)
	page = max(page, 1)
	scroll := 0
	switch a := lookupAnywhere(k); a {
	case 0, actHelp, actPrefs, actServerPanel, actNextRoom, actPrevRoom, actRoomByNumber, actNextUnread, actMouse:
		// Rooms do not change behind it; no overlay opens over it.
		// Capture is off while it is open, and Ctrl+Y does nothing
		// (slice M2.4g, B5).
	case actScrollUp, actScrollDown, actPageUp, actPageDown:
		scroll = map[action]int{actScrollUp: -1, actScrollDown: 1, actPageUp: -page, actPageDown: page}[a]
	case actSwitcher:
		// Through do, so that it ends the /add-server follow (B8).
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
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		scroll = 1
	case "k", "up":
		scroll = -1
	case "space":
		scroll = page
	case "b":
		scroll = -page
	case "g":
		scroll = -1 << 30
	case "G":
		m.panelPos = panelPos{end: true}
		return nil
	}
	if scroll != 0 {
		body, _ := overlayList(g.rows)
		maxTop := max(len(rows)-body, 0)
		top := m.panelTop(refs, maxTop)
		m.setPanelTop(max(min(top+scroll, maxTop), 0), refs, maxTop)
	}
	return nil
}

// panelTop is the page's first row, for refs and the furthest it scrolls:
// maxTop at the end; else the row it keeps, or, once the entry it kept is
// gone (the ring dropped it, or a welcome replaced it, slice M2.4e2 B3),
// the first row of the next entry.
func (m *Shell) panelTop(refs []panelRef, maxTop int) int {
	p := m.panelPos
	if p.end {
		return maxTop
	}
	if p.seq < 0 {
		return min(p.row, maxTop)
	}
	top, next := -1, -1
	for i, r := range refs {
		if r.seq < p.seq {
			continue
		}
		if r.seq > p.seq {
			next = i
			break
		}
		if top < 0 || r.off <= p.off {
			top = i
		}
	}
	if top < 0 {
		top = next
	}
	if top < 0 {
		top = maxTop
	}
	return min(top, maxTop)
}

// setPanelTop keeps top as the page's first row: at the end when it is
// maxTop.
func (m *Shell) setPanelTop(top int, refs []panelRef, maxTop int) {
	m.panelPos = panelPos{end: top >= maxTop, row: top, seq: -1}
	if top < len(refs) {
		m.panelPos.seq, m.panelPos.off = refs[top].seq, refs[top].off
	}
}

func (m *Shell) panelGeom(w, h int) helpGeom {
	g, _, _ := m.panelLayout(w, h)
	return g
}

// panelLayout is the panel's box at w × h and its page's rows at the box's
// width, built once (the code review's C8: the box's height needs the
// rows, and building them is the panel's cost per draw on the Pi).
func (m *Shell) panelLayout(w, h int) (helpGeom, []line, []panelRef) {
	var rows []line
	var refs []panelRef
	built := -1
	g := overlayGeom(w, h, prefsBoxMax, func(inner int) int {
		rows, refs = m.panelRows(inner)
		built = inner
		return len(rows) + 3 // the first row, a blank row, the page, the keys
	})
	if built != g.inner {
		rows, refs = m.panelRows(g.inner)
	}
	return g, rows, refs
}

// overlayServer draws the panel over the shell's lines (B3): its first
// row, a blank row where there is room for it (overlayList), the page
// from where it is scrolled, and the keys.
func (m *Shell) overlayServer(out []line, w, h int) {
	g, rows, refs := m.panelLayout(w, h)
	page, blank := overlayList(g.rows)
	maxTop := max(len(rows)-page, 0)
	top := m.panelTop(refs, maxTop)
	blk := []line{m.panelHead(g.inner, top, maxTop)}
	if blank {
		blk = append(blk, line{}.fit(g.inner))
	}
	for i := range page {
		var l line
		if top+i < len(rows) {
			l = rows[top+i]
		}
		blk = append(blk, l.fit(g.inner))
	}
	blk = append(blk, m.panelKeys(g.inner))
	for len(blk) < g.rows {
		blk = append(blk, line{}.fit(g.inner))
	}
	m.drawOverlay(out, w, g, blk[:g.rows])
}

// panelHead is the panel's first row (B3): the server's name, its state
// as the status bar names it, and with more than one server which one it
// is; on the right whether there is more above or below.
func (m *Shell) panelHead(w, top, maxTop int) line {
	gl := m.glyphs()
	up, down := "↑", "↓"
	if m.opts.ASCII {
		up, down = "^", "v"
	}
	var more string
	switch {
	case top > 0 && top < maxTop:
		more = up + down + " more"
	case top > 0:
		more = up + " more"
	case top < maxTop:
		more = down + " more"
	}
	s := m.servers[m.panelSrv]
	state, _ := m.stateWords(s)
	tail := line{glyph(gl.sep, stFaint), glyph(state, stPlain)}
	if n := len(m.servers); n > 1 {
		which := "server " + strconv.Itoa(m.panelSrv+1) + " of " + strconv.Itoa(n)
		if w < panelNarrow {
			which = strconv.Itoa(m.panelSrv+1) + "/" + strconv.Itoa(n)
		}
		tail = append(tail, glyph(gl.sep, stFaint), glyph(which, stFaint))
	}
	room := w
	if more != "" {
		room -= len([]rune(more)) + 1
	}
	head := line{sp(s.nameIn(max(room-tail.width(), 1)), stBold)}.cat(tail).fit(max(room, 0))
	if more != "" {
		head = append(head, glyph(" ", stPlain), glyph(more, stFaint))
	}
	return head.fit(w)
}

// panelKeys is the panel's last row, dim: B3's text, with one server too
// (the code and spec reviews' C3, P2). Where it does not fit it drops
// whole keys from its start, as the Preferences' footer does, so that
// `Esc close` stays (the code review's C9); `Esc close` alone is cut.
func (m *Shell) panelKeys(w int) line {
	sep := m.glyphs().sep
	keys := []string{"j/k scroll", "g top", "G end", "Tab next", "Esc close"}
	for len(keys) > 1 && sanitize.StringWidth(strings.Join(keys, sep)) > w {
		keys = keys[1:]
	}
	return line{glyph(strings.Join(keys, sep), stFaint)}.fit(w)
}

// panelRows is the panel's page at width w (B3, B4, B5): the top, a blank
// row, a bold `Log` row, then each log entry as its local time, dim, and
// its text wrapped under the text's first column, with the message
// pane's day separator before an entry of another local day than the one
// before it. refs says what each row shows. The top's rows are Address,
// Title, Description, Protocol, State, Account, Capabilities and Files
// (slice M2.4e3, brief docs/briefs/M2.4e3.md, B1): Description only when
// the latest server frame's renders to text, Files only when the state
// directory is known.
func (m *Shell) panelRows(w int) ([]line, []panelRef) {
	s := &m.servers[m.panelSrv]
	var rows []line
	var refs []panelRef
	add := func(l line, r panelRef) {
		rows, refs = append(rows, l.fit(w)), append(refs, r)
	}
	top := panelRef{seq: -1}
	field := func(label string, value sanitize.Safe, st style) {
		if w < panelNarrow {
			add(line{glyph(label, stFaint)}, top)
			for _, v := range wrapSafe(value, w-2) {
				add(line{glyph("  ", stPlain), sp(v, st)}, top)
			}
			return
		}
		for i, v := range wrapSafe(value, w-panelLabel) {
			lead := ""
			if i == 0 {
				lead = label
			}
			add(line{glyph(lead+strings.Repeat(" ", panelLabel-len(lead)), stFaint), sp(v, st)}, top)
		}
	}
	notYet := sanitize.Line("not yet")
	valueW := w - panelLabel
	if w < panelNarrow {
		valueW = w - 2
	}
	field("Address", s.shownAddr(), stPlain)
	switch title := sanitize.Ident(s.title); {
	case !s.hasStatusKnown:
		field("Title", notYet, stFaint)
	case title.Width() == 0:
		// `none`, dim (the user, 2026-12-13); the first row names the
		// address, as §3.1 asks.
		field("Title", sanitize.Line("none"), stFaint)
	default:
		field("Title", title, stPlain)
	}
	// B2: the description as CommonMark, beside its label or under it.
	for k, l := range m.descLines(s, valueW) {
		switch {
		case w < panelNarrow && k == 0:
			add(line{glyph("Description", stFaint)}, top)
			fallthrough
		case w < panelNarrow:
			// render.Markdown draws at least 8 cells wide: a line wider
			// than the value column goes on under itself, never cut.
			for _, r := range l.split(valueW) {
				add(line{glyph("  ", stPlain)}.cat(r), top)
			}
		default:
			lead := ""
			if k == 0 {
				lead = "Description"
			}
			add(line{glyph(lead+strings.Repeat(" ", panelLabel-len(lead)), stFaint)}.cat(l), top)
		}
	}
	if s.hasStatusKnown {
		proto := "apron " + strconv.Itoa(s.apron)
		if agent := sanitize.Ident(s.agent).String(); agent != "" {
			proto += " (" + agent + ")"
		}
		field("Protocol", sanitize.Line(proto), stPlain)
	} else {
		field("Protocol", notYet, stFaint)
	}
	state := stateText(*s)
	switch {
	case state == client.Live.String() && !s.liveAt.IsZero():
		state = "live since " + m.panelStamp(s.liveAt)
	case !s.liveEnd.IsZero() && !s.conn.liveConn:
		// When the live connection ended, not when it began.
		state += m.glyphs().sep + "last live " + m.panelStamp(s.liveEnd)
	}
	field("State", sanitize.Line(state), stPlain)
	switch a := s.acct; {
	case s.signedOut:
		field("Account", sanitize.Line("signed out"), stFaint)
	case !a.known:
		field("Account", notYet, stFaint)
	default:
		field("Account", m.accountText(a), stPlain)
	}
	switch caps := capsShown(s.caps); {
	case !s.hasStatusKnown:
		field("Capabilities", notYet, stFaint)
	case len(s.caps) == 0:
		field("Capabilities", sanitize.Line("none"), stFaint)
	default:
		// Each name is sanitized already; sanitize.Block keeps the
		// joined list whole where sanitize.Line would cut it at
		// sanitize.MaxLineWidth (the M2.4e3 pr-ready code review).
		field("Capabilities", sanitize.Block(strings.Join(caps, ", ")), stPlain)
	}
	if s.files != "" {
		field("Files", sanitize.Line(s.files), stPlain) // B5
	}
	add(line{}, top)
	add(line{glyph("Log", stBold)}, top)
	now := m.clock()
	textW := max(w-logTimeW, 1)
	for j, e := range s.log.entries {
		seq := e.seq
		at := e.at.In(m.zone())
		// A separator between days, and before the first entry when it
		// is not today's, as the message pane draws them.
		if j > 0 && !sameDay(at, s.log.entries[j-1].at.In(m.zone())) || j == 0 && !sameDay(at, now.In(m.zone())) {
			add(m.daySep(at, now, w), panelRef{seq, -1})
		}
		for k, t := range wrapSafe(e.text, textW) {
			lead := glyph(strings.Repeat(" ", logTimeW), stPlain)
			if k == 0 {
				lead = glyph(at.Format("15:04:05")+"  ", stFaint)
			}
			add(line{lead, sp(t, e.st)}, panelRef{seq, k})
		}
		// M3.1b4, B6: a command's answer, under its line, indented by two
		// cells, rows of the same entry (so the panel keeps its place by
		// the same seq).
		off := len(wrapSafe(e.text, textW))
		for _, u := range e.under {
			for _, t := range wrapSafe(u.text, max(textW-2, 1)) {
				add(line{glyph(strings.Repeat(" ", logTimeW+2), stPlain), sp(t, u.st)}, panelRef{seq, off})
				off++
			}
		}
	}
	return rows, refs
}

// account is a server's latest sign-in in this run (B4): the stored
// account's scheme, the user_id (raw), and whether it is a guest without
// a token, new on each connection; known once there was one, and until
// the server signs out (the shell then clears it).
type account struct {
	scheme, id       string
	tokenless, known bool
}

// accountText is the Account row's value (B4): `token · @alice`, or
// `guest · @guest_1`, with ` · new each connection` for a guest without
// a token; a user_id with nothing visible shows as `?`. Never a name or
// a token.
func (m *Shell) accountText(a account) sanitize.Safe {
	sep := m.glyphs().sep
	text := "@" + sanitize.Name("", a.id).String()
	if scheme := sanitize.Ident(a.scheme).String(); scheme != "" {
		text = scheme + sep + text
	}
	if a.tokenless {
		text += sep + "new each connection"
	}
	return sanitize.Line(text)
}

// capsShown is a server frame's capabilities as the panel and its log
// show them (B3, B6): each through sanitize.Ident, once, sorted; one
// with nothing visible shows as `?`, as sanitize.Name shows an invisible
// user_id, so that a frame listing only such names does not read as
// listing none (the M2.4e3 code review, C1).
func capsShown(caps []string) []string {
	var out []string
	for _, c := range caps {
		out = append(out, sanitize.Name("", c).String())
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// descCache is a server's description as last drawn (B2): its lines for
// the text and the width they were rendered at; renders counts the
// renders, for the tests.
type descCache struct {
	text    string
	w       int
	lines   []line
	renders int
}

// descLines is s's description rendered as CommonMark at width w through
// render.Markdown (B2), from the cache while the text and the width are
// the same; none when it renders to no text, or the latest server frame
// has none.
func (m *Shell) descLines(s *server, w int) []line {
	if s.desc == "" {
		return nil
	}
	c := &s.descR
	if c.renders == 0 || c.text != s.desc || c.w != w {
		c.text, c.w, c.lines = s.desc, w, nil
		for _, l := range render.Markdown(s.desc, m.renderOpts(w)) {
			c.lines = append(c.lines, fromRender(l, m.opts.NoColor, nil)) // no links here (M3.10l, B2)
		}
		c.renders++
	}
	return c.lines
}

// wrapSafe wraps t to lines of at most w cells as wrapWords does: at its
// spaces, a word wider than w broken between its clusters; only a single
// cluster wider than w makes a line wider than w, alone on it.
func wrapSafe(t sanitize.Safe, w int) []sanitize.Safe {
	var out []sanitize.Safe
	for _, l := range wrapWords(t.String(), w) {
		out = append(out, sanitize.Line(l))
	}
	return out
}

// split is l in rows of at most w cells (w below 1 counts as 1), broken
// between its clusters with each segment's style kept, a wide cluster
// whole on the next row; only a single cluster wider than w makes a row
// wider than w, alone on it. Trailing rows of spaces alone are left out.
func (l line) split(w int) []line {
	w = max(w, 1)
	var out []line
	var cur line
	n := 0
	for _, s := range l {
		var b strings.Builder
		flush := func() {
			if b.Len() > 0 {
				// A run of whole clusters of safe text is safe text.
				cur = append(cur, s.with(sanitize.Line(b.String())))
				b.Reset()
			}
		}
		sanitize.Clusters(s.text.String(), func(c string, cw int) bool {
			if n > 0 && n+cw > w {
				flush()
				out, cur, n = append(out, cur), nil, 0
			}
			b.WriteString(c)
			n += cw
			return true
		})
		flush()
	}
	out = append(out, cur)
	for len(out) > 1 && blank(out[len(out)-1]) {
		out = out[:len(out)-1]
	}
	return out
}

// blank says whether l has nothing but spaces.
func blank(l line) bool {
	for _, s := range l {
		if strings.TrimSpace(s.text.String()) != "" {
			return false
		}
	}
	return true
}

// panelStamp is a time of the panel's top: `15:04:05` today, with the
// day before it on another day (`Mon 7 Dec 15:04:05`), so that a
// connection live since an earlier day does not read as today's.
func (m *Shell) panelStamp(t time.Time) string {
	t = t.In(m.zone())
	if sameDay(t, m.clock().In(m.zone())) {
		return t.Format("15:04:05")
	}
	return t.Format("Mon 2 Jan 15:04:05")
}
