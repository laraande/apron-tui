package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The member list on screen (docs/DESIGN.md §8.9; slice M4.4a3, brief
// docs/briefs/M4.4a3.md, the mockup docs/mockups/m4.4-members.html): a mode
// on the stack that shows the people of the room in view, which /members
// opens. The session makes the list (client.MemberList); here it is named
// the room, drawn and scrolled, with a cursor on a person that stays with
// them when the list changes, and it takes taps and the wheel (slice
// M4.4a6, docs/briefs/M4.4a6.md).

const (
	membersBoxMax = 66      // B3: the box is at most this wide
	memberPrefix  = 4       // the cursor's two cells, the mark and a space
	memberGap     = 2       // between a row's left and right (B9)
	memberNameMin = 6       // the cells a cut name keeps at least (B9)
	memberWordMax = 16      // N203: a role or a status is cut to this (B8)
	membersTall   = 1 << 20 // the box is as tall as there is room (B3)
)

// The values of membersView.row that are no row of the page (M4.4a6, B7,
// B9).
const (
	memberRowNone = -1 // the cursor is out of view
	memberRowBack = -2 // it was, and its person is back after a list with nobody
)

// membersView is the member list while it is open.
type membersView struct {
	ref  roomRef
	open bool               // it was opened, until it is let go
	list *client.MemberList // nil until one is told (B16)
	top  int                // the first row shown (B10)
	// The cursor (M4.4a6): cur is its number among the people, who its
	// person's user_id, never drawn, and you whether that is you, or was
	// when the cursor came to them (setCursor). Until moved it is on the
	// first person (B2). row is the row of the page it is kept on (B7). All
	// of these stay through a list with nobody (B9); had, whether the last
	// list told had people, turns false with it.
	cur        int
	who        string
	you, moved bool
	row        int
	had        bool
	// rows is the index of the list's people and headings, made when a
	// list is told or the layout changes, and at each person's row in it:
	// they hold no server text.
	rows    []memberRow
	at      []int
	built   bool
	compact bool
	due     time.Time   // the countdown's tick on its way (B14)
	menu    *memberMenu // of a person, while it is open (membermenu.go)
	// held is the Enter that ran /members, or one since that did no more
	// than bring a person into view: another within enterAgain does
	// nothing (M4.4a2, B3).
	held time.Time
	// cleaned counts the people drawn, the menu's title too, and sought the
	// passes that look for the cursor's person, for the test that bounds the
	// work.
	cleaned, sought int
}

// people is the list's people, none while nothing is told or it asks. They
// are shared with the session: read only.
func (v *membersView) people() []client.ListedMember {
	if v.list == nil || v.list.Asking {
		return nil
	}
	return v.list.People
}

// setCursor puts the cursor on person i of the list. On the person it was on
// already it stays on you, also once another account signed in: when the
// earlier one goes, it goes to the new one (B7).
func (v *membersView) setCursor(i int) {
	p := &v.people()[i]
	v.you = p.You || v.you && v.who == p.UserID
	v.cur, v.who = i, p.UserID
}

// follow puts the cursor in a list just told (M4.4a6): on the first person
// until it was moved (B2); else on its person, found by the ID, else by You
// if it was on you (B7), in one pass. A person who is gone leaves it to the
// one with their number (B8), and after a list with nobody to the first, as
// at the opening (B9).
func (v *membersView) follow() {
	p := v.people()
	had := v.had
	v.had = len(p) > 0
	switch {
	case len(p) == 0:
		return
	case !v.moved:
		v.setCursor(0)
		return
	}
	v.sought++
	at, me := -1, -1
	for i := range p {
		if p[i].UserID == v.who {
			at = i
			break
		}
		if p[i].You {
			me = i
		}
	}
	if at < 0 && v.you {
		at = me
	}
	switch {
	case at >= 0:
		if !had && v.row == memberRowNone {
			v.row = memberRowBack
		}
	case had:
		at = min(v.cur, len(p)-1)
	default:
		at, v.moved = 0, false
	}
	v.setCursor(at)
}

// memberRow is one row of the index: a person of the list, a group's
// heading or the blank row before one.
type memberRow struct {
	kind   memberRowKind
	person int // in list.People; in a heading, how many the group has
	group  client.MemberGroup
}

type memberRowKind uint8

const (
	memberPerson memberRowKind = iota
	memberHeading
	memberBlank
	memberWroteHeading // `Wrote here`, in place of the groups (B13)
)

// memberTickMsg redraws a retry_after's countdown.
type memberTickMsg struct{ at time.Time }

// membersOpen reports the list on the mode stack.
func (m *Shell) membersOpen() bool { return slices.Contains(m.stack, modeMembers) }

// membersLine is /members (B1, B2): a local command, never sent (N116).
func (m *Shell) membersLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/members takes nothing after it", stWarn)
	}
	if s := m.current(); s != nil {
		switch gateStateOf(s, m.showMembers != nil) {
		case gsSignedOut, gsEnded, gsNotConnected:
			return m.notSignedIn(s)
		}
	}
	if m.viewRoom(m.cur) == nil {
		return m.say("no room here", stWarn)
	}
	m.remember(text)
	m.clearText()
	m.inTop = 0
	// B16: no list yet.
	m.members = membersView{ref: m.cur, open: true, row: memberRowNone, held: m.clock()}
	m.pressed = nil // M4.4a6, B15
	m.push(modeMembers)
	return nil
}

// closeMembers takes the list off the mode stack, also from under a
// question (B11).
func (m *Shell) closeMembers() {
	m.stack = slices.DeleteFunc(m.stack, func(md mode) bool { return md == modeMembers })
}

// endMembers is the end of the list by a session of server i (B11): signed
// out, closed or replaced.
func (m *Shell) endMembers(i int) {
	if m.members.ref.srv == i {
		m.listGone()
	}
}

// settleMembers closes the list once another room is in view, or none (B11).
func (m *Shell) settleMembers() {
	if m.membersOpen() && (m.cur != m.members.ref || m.viewRoom(m.cur) == nil) {
		m.listGone()
	}
}

// nameMembers names to server i's session the room whose people the screen
// wants, "" for none.
func (m *Shell) nameMembers(i int, room string) {
	switch s := &m.servers[i]; {
	case m.showMembers != nil:
		m.showMembers(i, room)
	case s.session != nil:
		s.session.ShowMembers(room)
	}
}

// handMembers hands each server's session the room of the open list, when
// that changed (B16): once at the opening, and "" however it was closed. What
// was shown is let go here too: a list can be large.
func (m *Shell) handMembers() {
	open := m.membersOpen()
	if !open {
		if m.members.open {
			// M4.4a6, B15, B16: however it closed, a press made on it ends
			// no tap, and the rest of a wheel's swing is dropped.
			m.pressed = nil
			m.holdWheel()
		}
		m.members = membersView{}
	}
	for i := range m.servers {
		s := &m.servers[i]
		want := ""
		if open && m.members.ref.srv == i {
			want = m.members.ref.id
		}
		if s.membersNamed != want {
			s.membersNamed = want
			m.nameMembers(i, want)
		}
	}
}

// membersTold takes server i's list, when it is of the room the open list
// shows (B16).
func (m *Shell) membersTold(i int, ev client.MemberList) {
	v := &m.members
	if !m.membersOpen() || v.ref.srv != i || v.ref.id != ev.RoomID {
		return
	}
	v.list, v.built = &ev, false
	v.follow()
	// M4.4a2, B10: the menu's person is not in the list.
	if p := v.people(); v.menu != nil && (len(p) == 0 || p[v.cur].UserID != v.menu.p.UserID) {
		m.dropMemberMenu()
	}
}

// membersContent is the list as laid out on a screen: the rows before the
// index's, the index, and the rows after it.
type membersContent struct {
	g    helpGeom
	head []line
	body []memberRow
	at   []int // each person's row in body
	tail []line
}

func (c membersContent) total() int  { return len(c.head) + len(c.body) + len(c.tail) }
func (c membersContent) page() int   { return max(c.g.rows-1, 0) } // under the title (B3)
func (c membersContent) maxTop() int { return max(c.total()-c.page(), 0) }

// rowOf is the row of person i among all the list's rows.
func (c membersContent) rowOf(i int) int { return len(c.head) + c.at[i] }

// clampTop is top, no less than the first row and no more than the last
// that fills the page.
func (c membersContent) clampTop(top int) int { return max(min(top, c.maxTop()), 0) }

// reveal is the first row shown that has person i in view, scrolled from
// top as little as that takes; the first person with as many of the rows
// before them as fit, the last with as many after; and, reached upward,
// the first of a group with its heading, on a page of more than 4 rows
// (M4.4a6, B5).
func (c membersContent) reveal(i, top int, up bool) int {
	r, page := c.rowOf(i), c.page()
	switch i {
	case 0:
		return c.clampTop(r - page + 1)
	case len(c.at) - 1:
		return c.clampTop(r)
	}
	top = min(max(top, r-page+1), r)
	if up && page > 4 && r == top && c.body[c.at[i]-1].kind == memberHeading {
		top--
	}
	return c.clampTop(top)
}

// membersLayout is the list on a w × h screen, its box as tall as there is
// room whatever it holds (B3).
func (m *Shell) membersLayout(w, h int) membersContent {
	c := membersContent{g: overlayGeom(w, h, membersBoxMax, func(int) int { return membersTall })}
	inner := c.g.inner
	v := &m.members
	compact := m.compact()
	// note adds text, wrapped under the two cells the rows keep.
	note := func(to []line, text string, st style) []line {
		for _, t := range wrapSafe(sanitize.Line(text), max(inner-2, 1)) {
			to = append(to, line{glyph("  ", stPlain), sp(t, st)})
		}
		return to
	}
	l := v.list
	if l == nil || l.Asking { // B12
		text := "asking for the people here" + m.glyphs().ell
		if v.ref.srv >= len(m.servers) || m.servers[v.ref.srv].state != client.Live {
			text = "not connected: asks once it is"
		}
		c.head = note(c.head, text, stFaint)
		return c
	}
	c.body = v.index(compact)
	c.at = v.at
	if l.Source == client.MembersWrote { // B13
		st := stFaint
		if l.Failed != client.MembersOK {
			st = stWarn
		}
		c.head = note(c.head, m.membersWhy(l), st)
		if !compact {
			c.head = append(c.head, line{})
		}
		return c
	}
	if l.Held == 0 && l.Total == 0 {
		c.head = note(c.head, "nobody is in this room", stFaint)
	}
	if rest := l.Total - l.Held; rest > 0 { // B5
		if !compact && len(c.head)+len(c.body) > 0 {
			c.tail = append(c.tail, line{})
		}
		are := " more are not in this list"
		if rest == 1 {
			are = " more is not in this list"
		}
		c.tail = note(c.tail, strconv.Itoa(rest)+are, stFaint)
	}
	return c
}

// index is the rows of the list's headings and people (B5), with a blank
// row between groups but on a compact screen.
func (v *membersView) index(compact bool) []memberRow {
	if v.built && v.compact == compact {
		return v.rows
	}
	v.built, v.compact = true, compact
	people := v.list.People
	v.rows, v.at = v.rows[:0], v.at[:0]
	wrote := v.list.Source == client.MembersWrote
	if wrote {
		v.rows = append(v.rows, memberRow{kind: memberWroteHeading, person: len(people)})
	}
	// Where nobody's status is known there is no group.
	known := !wrote && slices.ContainsFunc(people, func(p client.ListedMember) bool { return p.StatusKnown })
	head := -1 // the heading of the group being counted
	for i := range people {
		if g := people[i].Group; known && (head < 0 || v.rows[head].group != g) {
			if head >= 0 && !compact {
				v.rows = append(v.rows, memberRow{kind: memberBlank})
			}
			head = len(v.rows)
			v.rows = append(v.rows, memberRow{kind: memberHeading, group: g})
		}
		if head >= 0 {
			v.rows[head].person++
		}
		v.at = append(v.at, len(v.rows))
		v.rows = append(v.rows, memberRow{kind: memberPerson, person: i})
	}
	return v.rows
}

// membersFailure is why the ask failed (B14).
func (m *Shell) membersFailure(l *client.MemberList) string {
	switch l.Failed {
	case client.MembersRefused:
		if l.Err != nil {
			return m.errText(l.Err, 0)
		}
		return "refused"
	case client.MembersWait:
		if l.RetryAt.After(m.clock()) {
			return m.waitsText(l.RetryAt)
		}
		return "the server asked to wait"
	case client.MembersNoAnswer:
		return "no answer"
	case client.MembersUnreadable:
		return "the server's answer can't be read"
	case client.MembersNotNamed:
		return "the server doesn't list this room"
	case client.MembersNotSent:
		return "the server left out the people"
	case client.MembersLost:
		return "the connection was lost twice"
	}
	return ""
}

// retryMembers reports that r asks again (B15): after a failure, but not
// while a retry_after's wait runs.
func (m *Shell) retryMembers() bool {
	l := m.members.list
	return l != nil && !l.Asking && l.Source == client.MembersWrote && l.Failed != client.MembersOK &&
		(l.Failed != client.MembersWait || !l.RetryAt.After(m.clock()))
}

// membersWhy is the rows above those who wrote (B13, B14, B15).
func (m *Shell) membersWhy(l *client.MemberList) string {
	if l.Failed == client.MembersOK {
		return "This server sent no list of people."
	}
	text := "No list: " + m.membersFailure(l)
	if m.retryMembers() {
		text += m.glyphs().sep + "r tries again"
	}
	return text
}

// membersTop is the first row shown of layout c, the one drawn (M4.4a6):
// the top until the cursor is moved (B2); then the one that keeps the
// cursor's person on their row of the page, as near as the list's ends let
// it (B7); and with the cursor out of view, or nobody in the list, the
// first row by its number, unless B6 asks for the person in view.
func (m *Shell) membersTop(c membersContent) int {
	v := &m.members
	top, n := c.clampTop(v.top), len(v.people())
	switch {
	case n == 0:
		return top
	case !v.moved:
		return 0
	}
	r, page := c.rowOf(v.cur), c.page()
	switch {
	case v.row >= 0:
		return c.clampTop(r - min(v.row, page-1))
	case v.row == memberRowBack: // B9
		switch v.cur {
		case 0:
			return 0
		case n - 1:
			return c.maxTop()
		}
		return c.clampTop(r - page + 1)
	case r >= top+page && v.cur > 0, r < top && v.cur < n-1: // B6
		return c.reveal(v.cur, top, false)
	}
	return top
}

// setMembersTop scrolls layout c to top and notes the cursor's row of the
// page (M4.4a6, B7).
func (m *Shell) setMembersTop(c membersContent, top int) {
	v := &m.members
	v.top = top
	if len(v.people()) == 0 {
		if v.row >= 0 {
			v.row = min(v.row, c.page()-1)
		}
		return
	}
	v.row = memberRowNone
	if r := c.rowOf(v.cur); v.moved && r >= top && r < top+c.page() {
		v.row = r - top
	}
}

// membersSmall reports a terminal too small to draw the list: its cursor
// and rows are left as they are (M4.4a6, B17).
func (m *Shell) membersSmall() bool { return m.width < minWidth || m.height < minHeight }

// placeMembers keeps the open list's first row and the cursor's row as they
// are drawn, after each update (M4.4a6, B7): a list told, the reason's rows
// and a resize all move them.
func (m *Shell) placeMembers() {
	if !m.membersOpen() || m.membersSmall() {
		return
	}
	c := m.membersLayout(m.width, m.height)
	m.setMembersTop(c, m.membersTop(c))
}

// moveMembers is a key of M4.4a6, B4: by rows, 1 for j and k and a page
// for Space and b; to the first or last person with end set. With nobody in
// the list it scrolls.
func (m *Shell) moveMembers(c membersContent, rows int, end bool) {
	v := &m.members
	top, n, page := m.membersTop(c), len(v.people()), c.page()
	if n == 0 {
		m.setMembersTop(c, c.clampTop(top+rows))
		return
	}
	v.moved = true // B3
	// ends is the first person and the top, or the last and the end.
	ends := func() {
		if rows < 0 {
			v.setCursor(0)
			top = 0
		} else {
			v.setCursor(n - 1)
			top = c.maxTop()
		}
	}
	step := 1
	if rows < 0 {
		step = -1
	}
	switch r := c.rowOf(v.cur); {
	case end:
		ends()
	case rows > 0 && r >= top+page: // out of view, and this goes its way
		top = min(top+rows, r-page+1)
	case rows < 0 && r < top:
		top = max(top+rows, r)
	case rows == step: // j, k
		if i := v.cur + step; i >= 0 && i < n {
			v.setCursor(i)
			top = c.reveal(i, top, step < 0)
		} else {
			top = c.clampTop(top + step)
		}
	default: // a page: the person a page of rows on, or the nearest past it
		i := v.cur
		for i >= 0 && i < n && (c.rowOf(i)-r-rows)*step < 0 {
			i += step
		}
		if i < 0 || i >= n {
			ends()
		} else {
			v.setCursor(i)
			top = c.reveal(i, c.clampTop(top+rows), step < 0)
		}
	}
	m.setMembersTop(c, top)
}

// membersWheel is a wheel event of rows rows (M4.4a6, B12): the cursor
// stays on its person while they are in view, else it goes to the nearest
// one in view, and with none to the first when the page is before the
// people, the last when it is after.
func (m *Shell) membersWheel(rows int) {
	c := m.membersLayout(m.width, m.height)
	v := &m.members
	top, n := c.clampTop(m.membersTop(c)+rows), len(v.people())
	if n > 0 {
		v.moved = true // B3
		i, end := v.cur, top+c.page()
		for i < n-1 && c.rowOf(i) < top {
			i++
		}
		for i > 0 && c.rowOf(i) >= end {
			i--
		}
		switch r := c.rowOf(i); {
		case r >= top && r < end:
			v.setCursor(i)
		case end <= c.rowOf(0):
			v.setCursor(0)
		case top > c.rowOf(n-1):
			v.setCursor(n - 1)
		}
	}
	m.setMembersTop(c, top)
}

// memberAt is the person in row row of layout c, if that row is one's.
func (c membersContent) memberAt(row int) (int, bool) {
	i := row - len(c.head)
	if i < 0 || i >= len(c.body) || c.body[i].kind != memberPerson {
		return 0, false
	}
	return c.body[i].person, true
}

// membersTarget is what cell x, y of the open list holds (M4.4a6, B13, B14):
// a person's row, any cell of it inside the box; `× close` or the cell at
// either side of it; or nothing, also while the mouse is off, so that a
// press made then ends no tap once it is on (B11, B15).
func (m *Shell) membersTarget(x, y int) tapTarget {
	if m.mouseOff {
		return tapTarget{}
	}
	c := m.membersLayout(m.width, m.height)
	g := c.g
	left, right := 0, m.width
	if g.framed {
		left, right = g.x+1, g.x+g.bw-1
	}
	if x < left || x >= right {
		return tapTarget{}
	}
	switch {
	case y == g.row0:
		end := g.col + g.inner // the cell after the title
		if x >= end-sanitize.StringWidth(m.closeLabel())-1 && x <= end {
			return tapTarget{region: "close"}
		}
	case y > g.row0 && y < g.row0+g.rows:
		if i, ok := c.memberAt(m.membersTop(c) + y - g.row0 - 1); ok {
			return tapTarget{region: "member", who: m.members.people()[i].UserID}
		}
	}
	return tapTarget{}
}

// selectMember is a tap on the row of who (M4.4a6, B13): the cursor goes
// there, and the list does not scroll.
func (m *Shell) selectMember(who string) {
	c := m.membersLayout(m.width, m.height)
	v := &m.members
	top := m.membersTop(c)
	for row := top; row < top+c.page(); row++ {
		if i, ok := c.memberAt(row); ok && v.people()[i].UserID == who {
			v.setCursor(i)
			v.moved = true // B3
			m.setMembersTop(c, top)
			return
		}
	}
}

// membersKey handles a key while the list is open (B10): the cursor's keys
// (M4.4a6, B4), Enter and c (M4.4a2, B1, B15), r, q and Esc; Ctrl+O and
// Ctrl+K swap it for the switcher; Ctrl+C, Ctrl+L and Ctrl+T work as
// anywhere; every other key does nothing. With a person's menu open the
// keys are the menu's (memberMenuKey).
func (m *Shell) membersKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	enter := m.isReturn(k)
	if enter && m.within(m.members.held, enterAgain) {
		m.members.held = m.clock() // M4.4a2, B3: a held Enter
		return nil
	}
	if m.members.menu != nil {
		return m.memberMenuKey(msg, k) // M4.4a2, B8
	}
	if enter || k == "c" {
		return m.actOnMember(enter) // M4.4a2, B1, B15
	}
	c := m.membersLayout(m.width, m.height)
	page := max(c.page(), 1)
	rows, end := 0, false
	switch a := lookupAnywhere(k); a {
	case 0:
		switch k {
		case "esc", "q":
			m.pop()
		case "r":
			if m.retryMembers() {
				m.nameMembers(m.members.ref.srv, m.members.ref.id)
			}
		case "j", "down":
			rows = 1
		case "k", "up":
			rows = -1
		case "space":
			rows = page
		case "b":
			rows = -page
		case "g":
			rows, end = -c.total(), true
		case "G":
			rows, end = c.total(), true
		}
	case actScrollUp, actScrollDown, actPageUp, actPageDown:
		rows = map[action]int{actScrollUp: -1, actScrollDown: 1, actPageUp: -page, actPageDown: page}[a]
	case actSwitcher:
		// Through do, as the server panel does.
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
	case actQuit, actRedraw, actReconnect:
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if rows != 0 && !m.membersSmall() { // B17
		m.moveMembers(c, rows, end)
	}
	return nil
}

// membersHints is the status bar's hint (B10; M4.4a6, B10).
func (m *Shell) membersHints() []string {
	g := m.glyphs()
	closing := "Esc close"
	if m.retryMembers() {
		return []string{"r try again" + g.sep + closing, closing}
	}
	if len(m.members.people()) > 0 {
		// M4.4a2, B16.
		return []string{"Enter menu" + g.sep + "c copy ID" + g.sep + closing, "Enter menu" + g.sep + closing, closing}
	}
	if c := m.membersLayout(m.width, m.height); c.maxTop() > 0 {
		return []string{"j/k scroll" + g.sep + closing, closing}
	}
	return []string{closing}
}

// membersTick asks for the next second of a retry_after's countdown while
// the list shows it, or, scrolled past it, for the wait's end, when r is
// offered (B14, B15).
func (m *Shell) membersTick() tea.Cmd {
	v := &m.members
	now := m.clock()
	if !m.ticking || !m.membersOpen() || v.list == nil || v.list.Failed != client.MembersWait || !v.list.RetryAt.After(now) {
		return nil
	}
	d := v.list.RetryAt.Sub(now)
	if c := m.membersLayout(m.width, m.height); m.membersTop(c) < len(c.head) {
		// At the next whole second before the end, as connTick's.
		if d %= time.Second; d == 0 {
			d = time.Second
		}
	}
	at := now.Add(d)
	if !v.due.IsZero() && !v.due.After(at) {
		return nil
	}
	v.due = at
	return tea.Tick(d, func(time.Time) tea.Msg { return memberTickMsg{at} })
}

// overlayMembers draws the list over the shell's lines (B3): the title and
// the rows from where it is scrolled.
func (m *Shell) overlayMembers(out []line, w, h int) {
	c := m.membersLayout(w, h)
	inner := c.g.inner
	top := m.membersTop(c)
	cur := -1 // the cursor's row
	if len(m.members.people()) > 0 {
		cur = c.rowOf(m.members.cur)
	}
	blk := []line{m.membersTitle(inner, top, c.maxTop())}
	for i := top; i < top+c.page(); i++ {
		var l line
		switch head, body := len(c.head), len(c.body); {
		case i < head:
			l = c.head[i]
		case i < head+body:
			l = m.memberRowLine(c.body[i-head], inner)
		case i < c.total():
			l = c.tail[i-head-body]
		}
		l = l.fit(inner)
		if i == cur {
			l = m.cursorLine(l)
		}
		blk = append(blk, l)
	}
	for len(blk) < c.g.rows {
		blk = append(blk, line{}.fit(inner))
	}
	m.drawOverlay(out, w, c.g, blk[:max(c.g.rows, 0)])
}

// cursorLine is a person's row l under the cursor (M4.4a6, B1): the mark in
// its first two cells, the whole row in reverse video, and `you` still the
// one bold part of it.
func (m *Shell) cursorLine(l line) line {
	l[0] = glyph(m.glyphs().sel, stPlain)
	for i := range l {
		if l[i].st == stYou {
			l[i].st = stCurBold
		} else {
			l[i].st = stChosen
		}
	}
	return l
}

// closeLabel is what closes the list at a tap (M4.4a6, B14).
func (m *Shell) closeLabel() string {
	if m.opts.ASCII {
		return "x close"
	}
	return "× close"
}

// membersTitle is the first row (B4): the room's name and how many people
// it has, and on the right whether there is more above or below, then,
// while apron-tui has the mouse, `× close`.
func (m *Shell) membersTitle(w, top, maxTop int) line {
	up, down := "↑", "↓"
	if m.opts.ASCII {
		up, down = "^", "v"
	}
	var arrows string
	if top > 0 {
		arrows = up
	}
	if top < maxTop {
		arrows += down
	}
	row := sideRow{ref: m.members.ref}
	if k := m.index(row.ref); k >= 0 {
		row = m.order[k]
	}
	var count string
	if l := m.members.list; l != nil && !l.Asking && l.Source != client.MembersWrote {
		n := strconv.Itoa(l.Held) + " people"
		switch {
		case l.Total > l.Held:
			n = strconv.Itoa(l.Held) + " of " + strconv.Itoa(l.Total)
		case l.Held == 1:
			n = "1 person"
		}
		count = m.glyphs().sep + n
	}
	name, ell := m.fullName(row), m.glyphs().ell
	num := sanitize.Line(count)
	var more string
	if arrows != "" {
		more = arrows + " more"
	}
	right := more
	// room is what the name and the number have beside r.
	room := func(r string) int {
		if r == "" {
			return w
		}
		return w - sanitize.StringWidth(r) - 1
	}
	if !m.mouseOff {
		// M4.4a6, B14: `× close` is whole. For it the name is cut, then the
		// word `more` goes, then the name to 1 cell, then the arrows, then
		// the number is cut.
		closer := m.closeLabel()
		with := func(s string) string {
			if s == "" {
				return closer
			}
			return s + "  " + closer
		}
		least := num.Width() + min(memberNameMin, name.Width())
		switch {
		case room(with(more)) >= least:
			right = with(more)
		case room(with(arrows)) > num.Width():
			right = with(arrows)
		default:
			right = closer
		}
	}
	name = cutCells(name, max(room(right)-num.Width(), 1), ell)
	if !m.mouseOff {
		num = cutCells(num, max(room(right)-name.Width(), 0), ell)
	}
	head := line{sp(name, stBold)}
	if count != "" {
		head = append(head, sp(num, stFaint))
	}
	if right == "" {
		return head.fit(w)
	}
	return append(head.fit(max(room(right), 0)), glyph(" ", stPlain), glyph(right, stFaint)).fit(w)
}

// memberRowLine is a row of the index at width w.
func (m *Shell) memberRowLine(r memberRow, w int) line {
	switch r.kind {
	case memberBlank:
		return line{}
	case memberHeading, memberWroteHeading:
		name := "Wrote here"
		if r.kind == memberHeading {
			name = [...]string{client.MembersHere: "Here now", client.MembersOther: "Other", client.MembersOffline: "Offline"}[r.group]
		}
		return line{glyph("  ", stPlain), glyph(name+m.glyphs().sep+strconv.Itoa(r.person), stBold)}
	}
	l := m.members.list
	return m.rosterLine(&l.People[r.person], l.Source == client.MembersWrote, w)
}

// memberMark is the status' mark (B6).
func (m *Shell) memberMark(p *client.ListedMember) (string, style) {
	marks := [...]string{"●", "◐", "■", "○", "·"}
	if m.opts.ASCII {
		marks = [...]string{"+", "~", "!", "-", "."}
	}
	if p.StatusKnown {
		switch p.Status {
		case client.StatusOnline:
			return marks[0], stGood
		case "idle":
			return marks[1], stWarn
		case client.StatusDND:
			return marks[2], stRole
		case "offline":
			return marks[3], stFaint
		case client.StatusInvisible:
			if p.You {
				return marks[3], stFaint
			}
		}
	}
	return marks[4], stFaint
}

// memberWord is the status' word (B6, B7, B8); the zero Safe for none.
func (m *Shell) memberWord(p *client.ListedMember) sanitize.Safe {
	if !p.StatusKnown {
		return sanitize.Safe{}
	}
	switch {
	case p.Status == client.StatusOnline || p.Status == "idle" || p.Status == client.StatusDND,
		p.Status == client.StatusInvisible && p.You:
		return sanitize.Line(p.Status)
	case p.Status == "offline":
		if p.Seen.IsZero() {
			return sanitize.Line("offline")
		}
		return sanitize.Line("seen " + m.seenText(p.Seen))
	case p.Status == "":
		return sanitize.Line("no status")
	}
	st := cutCells(sanitize.Ident(p.Status), memberWordMax, m.glyphs().ell).String()
	if st == "" {
		st = "?"
	}
	return sanitize.Line("unknown: " + st)
}

// seenText is when someone was last seen (B7), in the local zone.
func (m *Shell) seenText(t time.Time) string {
	t, now := t.In(m.zone()), m.clock().In(m.zone())
	switch {
	case sameDay(t, now):
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2 2006")
}

// rosterLine is a person's row at width w (B6, B8, B9).
func (m *Shell) rosterLine(p *client.ListedMember, wrote bool, w int) line {
	m.members.cleaned++
	ell := m.glyphs().ell
	sep := m.glyphs().sep
	avail := max(w-memberPrefix, 0)
	mark, markSt := m.memberMark(p)
	if wrote {
		mark = " "
	}
	name := sanitize.Ident(p.Name)
	at := sanitize.Line("@" + memberID(p).String())
	idMark := ""
	if p.LookAlike {
		idMark = m.idMark()
	}
	var roles []string
	for _, r := range p.Roles {
		if t := cutCells(sanitize.Ident(r), memberWordMax, ell); t.Width() > 0 {
			roles = append(roles, t.String())
		}
	}
	word := m.memberWord(p)
	// right is `you` if it is set, the roles and the word. `you` is bold,
	// which no role is, so that a role `you` does not pass for it (B6).
	right := func(you bool, roles string, word sanitize.Safe) line {
		var out line
		if you {
			out = append(out, glyph("you", stYou))
		}
		if roles != "" {
			out = append(out, glyph(roles, stRole))
		}
		if word.Width() > 0 {
			if len(out) > 0 {
				out = append(out, glyph(sep, stFaint))
			}
			out = append(out, sp(word, stFaint))
		}
		return out
	}
	// room is what the left may take beside r.
	room := func(r line) int {
		if len(r) == 0 {
			return avail
		}
		return avail - memberGap - r.width()
	}
	nameSt := stPlain
	if !wrote && p.Group == client.MembersOffline {
		nameSt = stFaint
	}
	row := func(left, r line) line {
		out := line{glyph("  ", stPlain), glyph(mark, markSt), glyph(" ", stPlain)}.cat(left)
		if len(r) == 0 {
			return out.fit(w)
		}
		return out.fit(w - r.width()).cat(r)
	}
	all := strings.Join(roles, sep)
	if p.You && all != "" {
		all = sep + all
	}
	full, noRoles, none := right(p.You, all, word), right(false, "", word), line(nil)
	named := name.Width() > 0
	idPart := func(id sanitize.Safe) line {
		return line{glyph(" (", stFaint), sp(id, stFaint), glyph(idMark+")", stFaint)}
	}
	switch {
	case !named: // B8: the ID stands for the name, once
		left := line{sp(at, nameSt), glyph(idMark, stFaint)}
		for _, r := range []line{full, noRoles, none} {
			if left.width() <= room(r) {
				return row(left, r)
			}
		}
		cut := cutCells(at, avail-sanitize.StringWidth(idMark), ell)
		return row(line{sp(cut, nameSt), glyph(idMark, stFaint)}, none)
	case needsID(p, name): // B9
		tail := idPart(at)
		left := line{sp(name, nameSt)}.cat(tail)
		for _, r := range []line{full, noRoles, none} {
			if left.width() <= room(r) {
				return row(left, r)
			}
		}
		n := cutCells(name, max(memberNameMin, avail-tail.width()), ell)
		if n.Width()+tail.width() > avail {
			tail = idPart(cutCells(at, avail-n.Width()-idPart(sanitize.Safe{}).width(), ell))
		}
		return row(line{sp(n, nameSt)}.cat(tail), none)
	}
	if left := (line{sp(name, nameSt)}).cat(idPart(at)); left.width() <= room(full) {
		return row(left, full)
	}
	if name.Width() <= room(full) {
		return row(line{sp(name, nameSt)}, full)
	}
	fewer := full
	switch {
	case p.You && len(roles) > 0:
		fewer = right(true, " +"+strconv.Itoa(len(roles)), word)
	case len(roles) > 1:
		fewer = right(false, roles[0]+" +"+strconv.Itoa(len(roles)-1), word)
	}
	for _, r := range []line{fewer, noRoles} {
		if n := room(r); n >= min(memberNameMin, name.Width()) {
			return row(line{sp(cutCells(name, n, ell), nameSt)}, r)
		}
	}
	return row(line{sp(cutCells(name, avail, ell), nameSt)}, none)
}
