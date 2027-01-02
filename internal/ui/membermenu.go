package ui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The menu of a person in the member list (slice M4.4a2, brief
// docs/briefs/M4.4a2.md; docs/DESIGN.md §8.9): Enter on the person under
// the cursor, or a tap on them once selected, opens a box at their row with
// what can be done with them. `c` in the list copies their ID with no menu.

// memberMenu is the open menu: of one person, as listed when it opened.
type memberMenu struct {
	p    client.ListedMember // raw server text: sanitize before drawing
	you  writer              // who you were (B10)
	rows []memberMenuRow     // those of the opening (B4)
	sel  int
}

// memberAct is what a row of the menu does.
type memberAct uint8

const (
	memberMention memberAct = iota
	memberCopy
)

// memberMenuRow is a row: lead, then tail, which is cut where the row is
// too wide, then mark, which is not; and its letter, "" for none.
type memberMenuRow struct {
	act    memberAct
	lead   string
	tail   sanitize.Safe
	mark   string
	letter string
}

// memberID is p's user_id as the list draws it.
func memberID(p *client.ListedMember) sanitize.Safe {
	if id := sanitize.Ident(p.UserID); id.Width() > 0 {
		return id
	}
	return sanitize.Line("?")
}

// needsID reports that the list and the menu's title always show p's ID
// after name, p's name as drawn (M4.4a3, B9): it is shared, marked or a
// system identity's, or the name could pass for something else
// (shownAuthor).
func needsID(p *client.ListedMember, name sanitize.Safe) bool {
	return p.NameShared || p.LookAlike || passesForOther(name, p.UserID) || strings.HasPrefix(p.UserID, "~")
}

// memberTitle names p as the list does, in at most room cells (B6): the
// name, with (@id) where the list always shows the ID, and the ID alone
// where there is no name. The name is cut to nameMax and an ID after it to
// idMax; where the room is too small the name gives way before the ID, and
// the mark stays whole.
func (m *Shell) memberTitle(p *client.ListedMember, room, nameMax, idMax int) sanitize.Safe {
	m.members.cleaned++
	ell := m.glyphs().ell
	mark := ""
	if p.LookAlike {
		mark = m.idMark()
	}
	markW := sanitize.StringWidth(mark)
	name := sanitize.Ident(p.Name)
	if name.Width() == 0 {
		at := sanitize.Line("@" + memberID(p).String())
		return sanitize.Line(cutCells(at, max(min(nameMax, room-markW), 0), ell).String() + mark)
	}
	shows := needsID(p, name)
	name = cutCells(name, nameMax, ell)
	if !shows {
		return cutCells(name, room, ell)
	}
	id := cutCells(memberID(p), idMax, ell)
	around := len(" (@)") + markW
	n := cutCells(name, max(memberNameMin, room-around-id.Width()), ell)
	if n.Width()+around+id.Width() > room {
		id = cutCells(id, max(room-n.Width()-around, 0), ell)
	}
	return cutCells(sanitize.Line(n.String()+" (@"+id.String()+mark+")"), room, ell)
}

// memberIDShown is p's ID as the texts after the menu show it (B15):
// foundID.words cuts it to a room, its mark after it, also the list's own.
func (m *Shell) memberIDShown(p *client.ListedMember) foundID {
	f := m.foundIDOf(p.UserID, p.UserID)
	if f.t.Width() == 0 {
		f.t = memberID(p)
		f.cs, f.ws = idClusters(f.t)
	}
	if p.LookAlike {
		f.mark = m.idMark()
	}
	return f
}

// actOnMember is Enter (enter) or c in the list (B1, B15): on the person
// under the cursor, who is first brought into view where they are out of
// it (B2). Not on a screen too small to draw.
func (m *Shell) actOnMember(enter bool) tea.Cmd {
	v := &m.members
	if m.membersSmall() || len(v.people()) == 0 {
		return nil
	}
	c := m.membersLayout(m.width, m.height)
	top, r := m.membersTop(c), c.rowOf(v.cur)
	v.moved = true // B2
	if r < top || r >= top+c.page() {
		m.setMembersTop(c, c.reveal(v.cur, top, r < top))
		if enter {
			v.held = m.clock() // B3
		}
		return nil
	}
	m.setMembersTop(c, top)
	if enter {
		m.openMemberMenu()
		return nil
	}
	return m.copyMemberID(&v.people()[v.cur])
}

// openMemberMenu opens the menu on the person under the cursor (B1, B4).
func (m *Shell) openMemberMenu() {
	v := &m.members
	p := v.people()[v.cur]
	v.menu = &memberMenu{p: p, you: m.writerIn(v.ref), rows: m.memberMenuRows(&p)}
}

// memberIsYou reports that p, of the open list, is you.
func (m *Shell) memberIsYou(p *client.ListedMember) bool {
	return p.You || p.UserID == m.servers[m.members.ref.srv].youID
}

// memberMenuRows are the menu's rows for p, in B4's order.
func (m *Shell) memberMenuRows(p *client.ListedMember) []memberMenuRow {
	v := &m.members
	var rows []memberMenuRow
	you := m.memberIsYou(p)
	// B5: in a joined room's own list everyone else can be mentioned; else
	// only whom a message in the room would mention.
	if !you && !strings.HasPrefix(p.UserID, "~") &&
		(v.list.Source == client.MembersListed || m.memberOf(v.ref.srv, v.ref.id)(p.UserID)) {
		rows = append(rows, memberMenuRow{act: memberMention, lead: "Mention in your message"})
	}
	mark := ""
	if p.LookAlike {
		mark = m.idMark()
	}
	return append(rows, memberMenuRow{act: memberCopy, lead: "Copy @", tail: memberID(p), mark: mark, letter: "c"})
}

// dropMemberMenu closes the menu by itself, saying nothing: the keys meant
// for it and the taps then do nothing for a while (B10).
func (m *Shell) dropMemberMenu() {
	if m.members.menu != nil {
		m.members.menu = nil
		m.memberGone = m.clock()
	}
}

// listGone closes the list by itself (B10, B11): under a menu as the menu
// closes; else an Enter in the room waits as after a command.
func (m *Shell) listGone() {
	if !m.membersOpen() {
		return
	}
	if m.members.menu != nil {
		m.dropMemberMenu()
	} else {
		m.ranAt = m.clock()
	}
	m.closeMembers()
}

// checkMemberMenu closes the menu once you are signed in as another user
// (B10).
func (m *Shell) checkMemberMenu() {
	if v := &m.members; v.menu != nil && !m.sameWriter(v.ref, v.menu.you) {
		m.dropMemberMenu()
	}
}

// memberMenuKey handles a key while the menu is open (B8).
func (m *Shell) memberMenuKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	v := &m.members
	mm := v.menu
	switch a := lookupAnywhere(k); {
	case a == actSwitcher:
		v.menu = nil
		m.pop()
		cmd, _ := m.do(a, k, msg)
		return cmd
	case a == actQuit || a == actRedraw || a == actReconnect:
		cmd, _ := m.do(a, k, msg)
		return cmd
	}
	if m.isReturn(k) {
		k = "enter" // also where Return sends \n
	} else if k == "ctrl+j" {
		return nil
	}
	if utf8.RuneCountInString(k) == 1 {
		k = string(unicode.ToLower([]rune(k)[0])) // a phone capitalizes by itself
	}
	if m.membersSmall() && k != "esc" && k != "q" {
		return nil
	}
	switch k {
	case "esc", "q":
		v.menu = nil
	case "down", "j", "ctrl+n":
		mm.sel = min(mm.sel+1, len(mm.rows)-1)
	case "up", "k", "ctrl+p":
		mm.sel = max(mm.sel-1, 0)
	case "enter":
		m.menuEnter = m.clock() // B3
		return m.chooseMember(mm.sel)
	case "c", "y":
		return m.chooseMember(slices.IndexFunc(mm.rows, func(r memberMenuRow) bool { return r.act == memberCopy }))
	default:
		if len(k) == 1 && k[0] >= '1' && int(k[0]-'1') < len(mm.rows) {
			return m.chooseMember(int(k[0] - '1'))
		}
	}
	return nil
}

// chooseMember closes the menu and does what row n says.
func (m *Shell) chooseMember(n int) tea.Cmd {
	mm := m.members.menu
	row, p := mm.rows[n], mm.p
	m.members.menu = nil
	m.notice = nil // as at a key
	switch row.act {
	case memberMention:
		return m.mentionMember(&p)
	}
	return m.copyMemberID(&p)
}

// mentionMember puts @ and p's user_id at the cursor of the room's draft,
// with the spaces around it (B12), and goes to the input. Where it can't,
// nothing changes but the bar's words (B13, B14).
func (m *Shell) mentionMember(p *client.ListedMember) tea.Cmd {
	switch {
	case m.titling():
		return m.say("finish or Esc the thread title first", stWarn)
	case !sanitize.IdentUnchanged(p.UserID):
		return m.sayErr("this ID holds characters that cannot be typed safely; not inserted")
	case !render.IsA3ID(p.UserID):
		return m.sayErr("this user's ID cannot be written as @id; not inserted")
	}
	at := m.pos()
	add := []rune("@" + p.UserID)
	if at > 0 && !unicode.IsSpace(m.draft[at-1]) && m.draft[at-1] != '(' {
		add = append([]rune{' '}, add...)
	}
	past := 0 // the white space that follows already
	if at < len(m.draft) && unicode.IsSpace(m.draft[at]) {
		past = 1
	} else {
		add = append(add, ' ')
	}
	if len(m.draft)+len(add) > maxDraft {
		return m.sayErr("the input is full; not inserted")
	}
	m.closeMembers()
	m.closePath()
	m.toInput()
	m.change(undoOwn, at, at, add)
	m.pick(p.UserID) // B23
	m.setPos(at + len(add) + past)
	m.wrote = true
	m.compUntyped() // it opens no completion list
	// It counts as typing: the room is your choice, and a follow ends.
	if m.roomOf(m.cur) != nil {
		m.moved = true
	}
	m.userMoved()
	return nil
}

// copyMemberID puts @ and p's whole user_id on the clipboard (B15).
func (m *Shell) copyMemberID(p *client.ListedMember) tea.Cmd {
	if !sanitize.IdentUnchanged(p.UserID) {
		return m.sayErr("this ID holds characters that cannot be typed safely; not copied")
	}
	seq, err := notify.Sequence("@" + p.UserID)
	if err != nil {
		return m.say("too large to copy", stWarn)
	}
	shown := m.memberIDShown(p)
	said := m.say("copied @"+shown.words(memberIDCut), stPlain)
	m.notice.narrow = func(room int) sanitize.Safe {
		room -= sanitize.StringWidth("copied @" + shown.mark)
		if room < sanitize.StringWidth(m.glyphs().ell)+2 {
			// No room for a start of the ID, as beside the outbox's count or
			// the pause: that is worth more than the mark. cutNotice cuts the
			// words, and its … shows that they are.
			room = memberIDCut
		}
		return sanitize.Line("copied @" + shown.words(room))
	}
	return tea.Batch(tea.Raw(seq), said)
}

// memberMenuPlace is where the menu's box goes on a w × h screen (B7):
// under the person's row, else above it, else at the bottom above the
// status bar, two cells in from the list's left edge; as msgMenuPlace.
func (m *Shell) memberMenuPlace(w, h int) (b box, top, k int) {
	v := &m.members
	mm := v.menu
	c := m.membersLayout(w, h)
	left, lw := 0, w
	if c.g.framed {
		left, lw = c.g.x, c.g.bw
	}
	from, r := m.membersTop(c), 0
	if len(v.people()) > 0 {
		r = c.rowOf(v.cur)
	}
	ry := c.g.row0 + 1 + r - from
	avail := max(h-1, 0)
	return menuBox(left+2, max(min(msgMenuWidth, lw-4), 0), len(mm.rows), mm.sel, avail, func(bh int) (int, bool) {
		switch {
		case r < from || r >= from+c.page():
		case ry+1+bh <= avail:
			return ry + 1, true
		case ry-bh >= 0:
			return ry - bh, true
		}
		return 0, false
	})
}

// memberMenuLine is row r, inner cells wide.
func (m *Shell) memberMenuLine(r memberMenuRow, chosen bool, inner int) line {
	tail := 1
	if r.letter != "" {
		tail += len(r.letter) + 1
	}
	room := inner - 3 - tail - sanitize.StringWidth(r.lead) - sanitize.StringWidth(r.mark)
	words := r.lead + cutCells(r.tail, max(room, 0), m.glyphs().ell).String() + r.mark
	return m.msgMenuLine(msgRow{words: words, letter: r.letter}, chosen, inner)
}

// overlayMemberMenu draws the menu over the list (B6, B7). Not on a screen
// too small to draw.
func (m *Shell) overlayMemberMenu(out []line, w, h int) {
	mm := m.members.menu
	if mm == nil || m.membersSmall() {
		return
	}
	b, top, k := m.memberMenuPlace(w, h)
	title := func(room int) sanitize.Safe { return m.memberTitle(&mm.p, room, membersTall, membersTall) }
	m.drawMenu(out, w, h, b, top, k, len(mm.rows), title, func(i, inner int) line {
		return m.memberMenuLine(mm.rows[i], i == mm.sel, inner)
	})
}

// memberMenuTarget is what cell x, y holds with the menu open (B9): a row,
// the box's border, or what is outside the box, `× close` too.
func (m *Shell) memberMenuTarget(x, y int) tapTarget {
	if m.mouseOff {
		return tapTarget{}
	}
	mm := m.members.menu
	b, top, k := m.memberMenuPlace(m.width, m.height)
	t := tapTarget{region: "memberout", mmenu: mm}
	switch i := boxCell(b, top, k, len(mm.rows), m.height-1, x, y); i {
	case menuOutside:
	case menuBorder:
		t.region = "memberborder"
	default:
		t.region, t.row = "memberrow", i
	}
	return t
}

// tapMemberMenu is a tap while the menu is open (B9).
func (m *Shell) tapMemberMenu(t tapTarget) tea.Cmd {
	if m.members.menu == nil || t.mmenu != m.members.menu {
		return nil
	}
	switch t.region {
	case "memberrow":
		return m.chooseMember(t.row)
	case "memberout":
		m.members.menu = nil
	}
	return nil
}
