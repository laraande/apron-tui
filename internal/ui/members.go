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
// the room, drawn and scrolled.

const (
	membersBoxMax = 66      // B3: the box is at most this wide
	memberPrefix  = 4       // the cursor's two cells (M4.4a6), the mark and a space
	memberGap     = 2       // between a row's left and right (B9)
	memberNameMin = 6       // the cells a cut name keeps at least (B9)
	memberWordMax = 16      // N203: a role or a status is cut to this (B8)
	membersTall   = 1 << 20 // the box is as tall as there is room (B3)
)

// membersView is the member list while it is open.
type membersView struct {
	ref  roomRef
	list *client.MemberList // nil until one is told (B16)
	top  int                // the first row shown (B10)
	// rows is the index of the list's people and headings, made when a
	// list is told or the layout changes: it holds no server text.
	rows    []memberRow
	built   bool
	compact bool
	due     time.Time // the countdown's tick on its way (B14)
	// cleaned counts the people drawn, for the test that bounds the work.
	cleaned int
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
	m.members = membersView{ref: m.cur} // B16: no list yet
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
		m.closeMembers()
	}
}

// settleMembers closes the list once another room is in view, or none (B11).
func (m *Shell) settleMembers() {
	if m.membersOpen() && (m.cur != m.members.ref || m.viewRoom(m.cur) == nil) {
		m.closeMembers()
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
	// B10: the first row stays by its number, or the last that fills the page.
	c := m.membersLayout(m.width, m.height)
	v.top = min(v.top, c.maxTop())
}

// membersContent is the list as laid out on a screen: the rows before the
// index's, the index, and the rows after it.
type membersContent struct {
	g    helpGeom
	head []line
	body []memberRow
	tail []line
}

func (c membersContent) total() int  { return len(c.head) + len(c.body) + len(c.tail) }
func (c membersContent) page() int   { return max(c.g.rows-1, 0) } // under the title (B3)
func (c membersContent) maxTop() int { return max(c.total()-c.page(), 0) }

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
	v.rows = v.rows[:0]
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

// membersKey handles a key while the list is open (B10): the scroll keys,
// r, q and Esc; Ctrl+O and Ctrl+K swap it for the switcher; Ctrl+C, Ctrl+L
// and Ctrl+T work as anywhere; every other key does nothing.
func (m *Shell) membersKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	c := m.membersLayout(m.width, m.height)
	page := max(c.page(), 1)
	scroll := 0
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
			scroll = 1
		case "k", "up":
			scroll = -1
		case "space":
			scroll = page
		case "b":
			scroll = -page
		case "g":
			scroll = -c.total()
		case "G":
			scroll = c.total()
		}
	case actScrollUp, actScrollDown, actPageUp, actPageDown:
		scroll = map[action]int{actScrollUp: -1, actScrollDown: 1, actPageUp: -page, actPageDown: page}[a]
	case actSwitcher:
		// Through do, as the server panel does.
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
	case actQuit, actRedraw, actReconnect:
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if scroll != 0 {
		m.members.top = max(min(min(m.members.top, c.maxTop())+scroll, c.maxTop()), 0)
	}
	return nil
}

// membersHints is the status bar's hint (B10).
func (m *Shell) membersHints() []string {
	g := m.glyphs()
	closing := "Esc close"
	if m.retryMembers() {
		return []string{"r try again" + g.sep + closing, closing}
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
	if c := m.membersLayout(m.width, m.height); min(v.top, c.maxTop()) < len(c.head) {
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
	top := min(m.members.top, c.maxTop())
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
		blk = append(blk, l.fit(inner))
	}
	for len(blk) < c.g.rows {
		blk = append(blk, line{}.fit(inner))
	}
	m.drawOverlay(out, w, c.g, blk[:max(c.g.rows, 0)])
}

// membersTitle is the first row (B4): the room's name and how many people
// it has, and on the right whether there is more above or below.
func (m *Shell) membersTitle(w, top, maxTop int) line {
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
	row := sideRow{ref: m.members.ref}
	if k := m.index(row.ref); k >= 0 {
		row = m.order[k]
	}
	var count line
	if l := m.members.list; l != nil && !l.Asking && l.Source != client.MembersWrote {
		n := strconv.Itoa(l.Held) + " people"
		switch {
		case l.Total > l.Held:
			n = strconv.Itoa(l.Held) + " of " + strconv.Itoa(l.Total)
		case l.Held == 1:
			n = "1 person"
		}
		count = line{glyph(m.glyphs().sep+n, stFaint)}
	}
	right := sanitize.Line(more)
	room := w
	if more != "" {
		room -= right.Width() + 1
	}
	name := cutCells(m.fullName(row), max(room-count.width(), 1), m.glyphs().ell)
	head := append(line{sp(name, stBold)}, count...)
	if more == "" {
		return head.fit(w)
	}
	return append(head.fit(max(room, 0)), glyph(" ", stPlain), sp(right, stFaint)).fit(w)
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
	id := sanitize.Ident(p.UserID).String()
	if id == "" {
		id = "?"
	}
	at := sanitize.Line("@" + id)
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
	case p.NameShared || p.LookAlike || passesForOther(name, p.UserID) || strings.HasPrefix(p.UserID, "~"):
		// B9: the ID is needed; also for a name that could pass for
		// something else, and a system identity's (shownAuthor).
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
