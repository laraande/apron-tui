package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The mouse (docs/DESIGN.md §8.1 "Mouse", decision D2; slice M2.4g,
// docs/briefs/M2.4g.md): capture is on by default (config.toml's mouse),
// and /mouse turns it off and on until apron-tui quits, so that the
// terminal's own text selection works. The welcome screen, which has no
// commands, leaves it to the terminal (M4.1d1, B19). The view overlay and
// the server panel turn it off while they are open: they hold text worth
// copying. The view's picture takes it back while it has something to move
// over (M3.12e2, docs/briefs/M3.12e2.md, B8). The member list keeps it, as
// the room does (M4.4a6, docs/briefs/M4.4a6.md, B11): a tap there selects a
// person or, on `× close`, closes it, and the wheel scrolls it (B12 to B16).
//
// The wheel (B1) acts as k or j in selection mode, wherever the pointer is;
// with a message's menu open it moves the choice, and a tap is the menu's
// (M4.1e2, docs/briefs/M4.1e2.md, B11). A tap (B8) is a release of the left
// button, with no movement since its press, in the cell of the press: on a
// sidebar room it switches there, on a heading it puts the cursor there
// (B6); on a pane row it selects (a gap or older row asks for its page,
// B2), a second tap acts as Enter, the reactions open the view at who
// reacted (B3), a quote goes to the quoted message, the hint `p: preview`
// and the like of a file card acts as p there (slice M3.12c3,
// docs/briefs/M3.12c3.md), the newer row acts as G; a tap on the input goes
// back to it, the cursor at the tapped cell (slice M4.1c,
// docs/briefs/M4.1c.md, B7, B8). Hit tests read the rows shellLines draws (sideLayout,
// paneWindow; DESIGN §8.1: no second layout). A tap acts only when the cell
// still holds what the press found there (tapTarget: the same message and
// part, the hint in the same words, newer row, sidebar room or server
// heading); anything else that moved in between is not acted on, but on the
// input, where the tap then only goes back to it (M4.1c, B8). Taps and
// the wheel do nothing where B7 says (mouseTakes), and the pane takes
// neither while it has no room or is still loading (paneIdle).

// mousePress is the left button's press a tap may end, kept from the press to
// its release (B8). It keeps what the cell held (tapTarget, F1 of
// fix/tap-moved-row): the release acts only when the cell still holds it, so
// a row of anything else that moved in under the finger is not acted on.
type mousePress struct {
	x, y  int
	moved bool // the pointer left the cell since the press
	what  tapTarget
	// noPlace: the press came right after a message's menu closed by itself,
	// and was meant for it: on the input it places no cursor (M4.1c, B8).
	noPlace bool
	// early: the press came before a refusal's box could be meant.
	early bool
}

// tapTarget is what a cell holds, read from the layout the rows are drawn
// from (sideLayout, paneWindow): a pane row's item and part, the newer row,
// a sidebar room or a server heading, the input, or nothing. It is the one
// hit test: the press records it and the release acts on it (tap). A pane
// row and the newer row keep the room in view too: item keys are only
// unique in one room (every room's older row has the same key), and a room
// listed between the press and the release can take the view (DESIGN §8.4).
type tapTarget struct {
	// region is "input", "room", "head", "pane", "newer", or "" for nothing;
	// with a message's menu open "menurow", "menuborder" or "menuout", what
	// is outside its box; in the member list "member" or "close", and with
	// a person's menu open "memberrow", "memberborder" or "memberout".
	region string
	who    string  // member: the person's user_id, never drawn
	srv    int     // room, head: the server
	room   string  // room: the room's id
	pane   roomRef // pane, newer: the room in view
	key    itemKey // pane: the item
	part   part    // pane: the item's row
	// hint is the words of a file card's preview hint where the cell is one
	// of its own (M3.12c3, B3): the release acts only on the same words, on
	// whichever card of the message (B4). In a message's menu it is the
	// row's words.
	hint string
	// menu, row and act: with a message's menu open, the menu and its row
	// (M4.1e2, B11).
	menu *msgMenu
	// mmenu: a person's menu, with row (M4.4a2, B9).
	mmenu *memberMenu
	row   int
	act   action
	// input: the draft, its room, the text's width, the first row and the
	// number of rows in view, and the rune of the draft the cell stands for
	// (M4.1c, B7, B8). pane holds the room.
	draft                   *rune
	runes, w, top, rows, at int
}

// tapTarget reads what cell x, y holds now (B8): the input's rows; a
// sidebar room, or a heading for the heading, its host and its state row;
// a pane row of an item the selection stops on, or the newer row. The
// rule, the status bar, the narrow layout's header, the sidebar's rule and
// the space after it, the more rows, blank rows and the rows of no item
// hold nothing, and so does the pane while it has no room or is still
// loading (B7), and every cell while taps do nothing (mouseTakes).
func (m *Shell) tapTarget(x, y int) tapTarget {
	if !m.mouseTakes() {
		return tapTarget{}
	}
	if m.msgMenu != nil {
		return m.msgMenuTarget(x, y)
	}
	if m.top() == modeMembers {
		if m.members.menu != nil {
			return m.memberMenuTarget(x, y)
		}
		return m.membersTarget(x, y)
	}
	if _, n := m.paneRoom(); m.boxHeight(n) > 0 {
		if b := m.boxAt(m.boxHeight(n) - 2); x >= b.x && x < b.x+b.bw && y >= b.y && y < b.y+b.bh {
			return tapTarget{region: "refusal", row: int(m.refusals.list[0].id)}
		}
	}
	body := m.bodyHeight()
	switch {
	case y >= body+m.ruleRows()+m.replyBarHeight()+m.attachHeight() && y < m.height-1:
		return m.inputTarget(x, y-(body+m.ruleRows()+m.replyBarHeight()+m.attachHeight()))
	case y >= body:
		return tapTarget{} // the rule, the bars over the input and the status bar
	}
	side := sidebarWidth(m.width)
	switch {
	case side > 0 && x < side:
		return m.sideTarget(side, y)
	case side > 0 && x < side+2:
		return tapTarget{}
	case side == 0 && y == 0 && !m.compact():
		return tapTarget{}
	case m.paneIdle():
		return tapTarget{}
	case side == 0 && !m.compact():
		y-- // under the header
	}
	if side > 0 {
		x -= side + 2
	}
	return m.paneTarget(x, y)
}

// inputTarget is what cell x of the input's row y in view holds (M4.1c,
// B7): the place before the character drawn there; on the prompt or the
// indent under it the row's start, and past the row's text where End goes.
// It reads the rows inputLines draws (inputShape).
func (m *Shell) inputTarget(x, y int) tapTarget {
	rows, _, _, top := m.inputShape(m.width, m.height)
	n := min(len(rows), inputMax(m.height))
	if y >= n {
		return tapTarget{}
	}
	pw := sanitize.Line(m.glyphs().prompt).Width()
	return tapTarget{region: "input", pane: m.draftAt, draft: first(m.draft), runes: len(m.draft),
		w: m.width - pw, top: top, rows: n, at: rowPlace(rows, top+y, x-pw)}
}

// tapInput goes back to the input and puts the cursor at rune at of the
// draft (M4.1c, B7): in the draft in view now, so where the return opens a
// room that /join waits for, the draft left keeps it. It never opens a
// completion list (B10), but one that the return itself would show, the
// cursor still in its word, shows.
func (m *Shell) tapInput(at int) {
	returning := m.top() != modeInput
	m.closePath() // M4.2a5, B4: a tap that places the cursor closes it
	m.toInput()
	shown := m.compShown() // by the return alone, the cursor where it was
	m.setPos(at)
	c, s := m.comp, m.compSet()
	m.comp.jumped = !returning || !shown || s.kind != c.kind || s.start != c.start
}

// sideTarget is what row y of a sidebar side wide holds, read from the rows
// sidebar draws (sideLayout, sideWindow).
func (m *Shell) sideTarget(side, y int) tapTarget {
	n := m.bodyHeight()
	_, room, at, focus := m.sideLayout(side)
	first, up, down := sideWindow(room, n, focus, m.sideTop)
	if (y == 0 && up) || (y == n-1 && down) || first+y >= len(at) {
		return tapTarget{}
	}
	switch a := at[first+y]; {
	case a.srv < 0:
		return tapTarget{}
	case a.k >= 0:
		ref := m.order[a.k].ref
		return tapTarget{region: "room", srv: ref.srv, room: ref.id}
	default:
		return tapTarget{region: "head", srv: a.srv}
	}
}

// paneTarget is what cell x of row y of the pane holds, read from the rows
// paneLines draws (paneWindow). A day separator, the divider, a blank row and a
// state row the selection does not stop on hold nothing.
func (m *Shell) paneTarget(x, y int) tapTarget {
	w, n := m.paneSize()
	c, top, pad, newer := m.paneWindow(w, n)
	r := top + y - pad
	switch {
	case y >= n:
		return tapTarget{} // beside a refusal's box
	case y == n-1 && newer > 0:
		return tapTarget{region: "newer", pane: m.cur}
	case y < pad || r >= len(c.rows) || c.rows[r].item < 0:
		return tapTarget{}
	}
	items := m.items()
	if k := c.rows[r].item; k < len(items) && items[k].selectable() {
		t := tapTarget{region: "pane", pane: m.cur, key: items[k].key, part: c.rows[r].part}
		if h := c.rows[r].hint; x >= h.From && x < h.To {
			t.hint = h.Hint
		}
		return t
	}
	return tapTarget{}
}

// mouse handles a mouse message: the wheel at once, a tap at its
// release. Taps and the wheel go to apron-tui only while capturing; a
// terminal may still send one after capture went off.
func (m *Shell) mouse(msg tea.MouseMsg) tea.Cmd {
	mo := msg.Mouse()
	plain := mo.Mod&(tea.ModShift|tea.ModCtrl|tea.ModAlt) == 0
	switch msg.(type) {
	case tea.MouseClickMsg:
		m.pressed, m.wheelHeld = nil, false
		// A press in the view is not noted: its release after the view
		// closed is no tap in the room (M3.12e2, B9).
		if mo.Button == tea.MouseLeft && plain && !slices.Contains(m.stack, modeView) {
			t := m.tapTarget(mo.X, mo.Y)
			if m.menuJustGone() && (t.region == "pane" || t.region == "newer") {
				break // M4.1e2, B4: meant for a row of the menu
			}
			if m.within(m.memberGone, settleTime) && t.region != "close" {
				break // M4.4a2, B10: so too
			}
			m.pressed = &mousePress{x: mo.X, y: mo.Y, what: t, noPlace: m.menuJustGone(), early: m.boxEarly()}
		}
	case tea.MouseMotionMsg:
		if p := m.pressed; p != nil && (mo.X != p.x || mo.Y != p.y) {
			p.moved = true
		}
	case tea.MouseReleaseMsg:
		// The release's button is not always known (X10 reports none):
		// the press says which it was.
		p := m.pressed
		m.pressed = nil
		if p != nil && !p.moved && mo.X == p.x && mo.Y == p.y && plain && m.capturing() && m.mouseTakes() {
			// F2: the cell must still hold what the press found.
			t := m.tapTarget(mo.X, mo.Y)
			switch {
			case t.region == "refusal" && (p.early || m.boxEarly()):
				// The box came to show under the finger.
			case t.region == "input" && p.what.region == "input" && (p.noPlace || t != p.what):
				// M4.1c, B8: back to the input, the cursor not placed.
				m.toInput()
			case t == p.what:
				return m.tap(t)
			}
		}
	case tea.MouseWheelMsg:
		switch {
		case m.dropsWheel():
		case slices.Contains(m.stack, modeView):
			if plain && m.top() == modeView && m.capturing() {
				m.pictureWheel(mo.Button)
			}
		case plain && m.capturing() && m.mouseTakes():
			switch mo.Button {
			case tea.MouseWheelUp:
				m.wheel(actScrollUp)
			case tea.MouseWheelDown:
				m.wheel(actScrollDown)
			}
		}
	}
	return nil
}

// pictureWheel is a wheel event on a picture that moves: as a key (M3.12e2,
// B9).
func (m *Shell) pictureWheel(b tea.MouseButton) {
	switch b {
	case tea.MouseWheelUp:
		m.movePicture(0, -2)
	case tea.MouseWheelDown:
		m.movePicture(0, 2)
	case tea.MouseWheelLeft:
		m.movePicture(-4, 0)
	case tea.MouseWheelRight:
		m.movePicture(4, 0)
	}
}

// wheelRest is how long the wheel must be still before the room takes it
// again (M3.12e2, B15).
const wheelRest = 300 * time.Millisecond

// holdWheel has the room drop wheel events until wheelRest passed with none,
// or a key or a click came: what is left of a trackpad's swing over a
// picture (M3.12e2, B15) or the member list (M4.4a6, B16), closed since, does
// not move the room's selection.
func (m *Shell) holdWheel() { m.wheelHeld, m.wheelAt = true, m.clock() }

// dropsWheel reports whether holdWheel still holds for a wheel event now.
func (m *Shell) dropsWheel() bool {
	now := m.clock()
	if !m.wheelHeld || now.Sub(m.wheelAt) >= wheelRest {
		m.wheelHeld = false
		return false
	}
	m.wheelAt = now
	return true
}

// mouseTakes reports whether taps and the wheel do anything now (B7): not
// on the welcome screen, a terminal too small to draw, while a question
// is open, or while an overlay or a mute, pause or status menu is open;
// only in WRITE, MESSAGES and ROOMS, where a message's menu takes them
// (M4.1e2, B11), and in the member list (M4.4a6, B11). On a pane with no room or still loading, only the pane
// ignores them (wheel, tap): taps on the sidebar and the input work.
// Nor while the completion popup is shown (slice M3.1c1, B11).
func (m *Shell) mouseTakes() bool {
	if m.welcome || m.width < minWidth || m.height < minHeight || m.menu != nil || m.asking() || m.compShown() {
		return false
	}
	switch m.top() {
	case modeInput, modeSelection, modeRooms, modeMembers:
		return true
	}
	return false
}

// paneIdle reports whether the pane has no room or is still loading: its
// rows take no taps and the wheel does nothing (B7).
func (m *Shell) paneIdle() bool {
	return !m.hasPane() || m.loadingPane()
}

// wheel is one wheel event (B1): in a message's menu it moves the choice,
// so in a person's menu; in the member list it scrolls (membersWheel);
// else a in selection mode, with all that a key does there; from the input
// it enters selection mode on the newest message and moves no further, as
// Shift+Up does; from the sidebar cursor it leaves the cursor for selection
// mode, then moves.
// Leaving the cursor is the user moving, as its Right is: a server
// /add-server added no longer takes the view (B8 of M2.3f; do). On a pane
// with no room or still loading (B7) it does nothing; in a loaded room with
// no rows it still enters selection mode, as Shift+Up does.
func (m *Shell) wheel(a action) {
	if mn := m.msgMenu; mn != nil {
		// M4.1e2, B11: the wheel moves the choice, a row a step.
		mn.held = time.Time{} // M4.1e4, B6: as another key
		if a == actScrollUp {
			mn.sel = max(mn.sel-1, 0)
		} else {
			mn.sel = min(mn.sel+1, len(mn.rows)-1)
		}
		return
	}
	if mm := m.members.menu; mm != nil && m.top() == modeMembers {
		// M4.4a2, B9: the wheel moves the choice, a row a step.
		if a == actScrollUp {
			mm.sel = max(mm.sel-1, 0)
		} else {
			mm.sel = min(mm.sel+1, len(mm.rows)-1)
		}
		return
	}
	if m.top() == modeMembers {
		rows := 2 // M4.4a6, B12
		if a == actScrollUp {
			rows = -2
		}
		m.membersWheel(rows)
		return
	}
	if m.paneIdle() {
		return // nothing to select
	}
	switch m.top() {
	case modeInput:
		m.enterSelect()
		return
	case modeRooms:
		m.pop() // the cursor's Right: the selection where it was
		m.following = false
	}
	m.scroll(a)
}

// tap acts on what the tapped cell holds (B8; tapTarget): the input's
// rows go back to the input and place the cursor (tapInput); a sidebar room and heading and a pane row as
// tapSide and tapPane say; a message's menu as tapMenu; a refusal's box
// closes; in the member list a person is selected (selectMember), the
// cursor's gets their menu, and `× close` closes it; a person's menu as
// tapMemberMenu; anything else does nothing.
func (m *Shell) tap(t tapTarget) tea.Cmd {
	switch t.region {
	case "input":
		m.tapInput(t.at)
		return nil
	case "room", "head":
		return m.tapSide(t)
	case "pane", "newer":
		return m.tapPane(t)
	case "menurow", "menuborder", "menuout":
		return m.tapMenu(t)
	case "refusal":
		m.closeBox()
	case "member":
		// M4.4a2, B1: a tap on the cursor's person opens their menu.
		again := t.who == m.members.who
		m.selectMember(t.who)
		if again {
			m.openMemberMenu()
		}
	case "memberrow", "memberborder", "memberout":
		return m.tapMemberMenu(t)
	case "close":
		m.pop()
	}
	return nil
}

// tapSide is a tap on a sidebar room or heading (B6): a room switches to
// it, keeping the mode (cursorGo: from the cursor, selection mode), and is
// the user moving when it changed the room or the mode, as the keys (do): a
// server /add-server added no longer takes the view (B8 of M2.3f); a tap on
// the room in view from the input or selection mode changes nothing and
// keeps it, as that room's number key does; a heading, its host or its
// state row puts the cursor on the heading, and a second tap there acts as
// the cursor's Enter; with no room listed on any server a heading tap does
// nothing (the cursor cannot open).
func (m *Shell) tapSide(t tapTarget) tea.Cmd {
	switch {
	case t.region == "room":
		cur, top := m.cur, m.top()
		m.cursorGo(roomRef{srv: t.srv, id: t.room})
		if m.cur != cur || m.top() != top {
			// From the cursor also on the room already open (goTo keeps
			// it): leaving the cursor is the user moving, as in do.
			m.following = false
		}
		return nil
	case m.top() == modeRooms && m.cursorHead && m.cursor.srv == t.srv:
		return m.cursorKey(actCursorGo)
	case len(m.order) == 0:
		// B6: the cursor cannot open with no room listed (settleRooms, as
		// h), so the mode stays, and the input's Enter signs in as the
		// pane says.
		return nil
	}
	// The cursor sits over selection mode, as Left puts it there.
	if m.top() == modeInput {
		m.enterSelect()
	}
	if m.top() != modeRooms {
		m.push(modeRooms)
	}
	m.cursor, m.cursorHead = roomRef{srv: t.srv}, true
	m.following = false // the user moved (B8 of M2.4e1, as the keys)
	return nil
}

// tapPane is a tap on a pane row or the newer row. From the sidebar cursor
// it leaves the cursor first, as from selection mode (B8), and as the
// cursor's Right that is the user moving: a server /add-server added no
// longer takes the view (B8 of M2.3f; do). The newer row acts as G; a
// message's reactions select it and open the view at who reacted (B3); a
// reply's quote goes to the quoted message (B8); a card's preview hint
// selects the message and does what p does (M3.12c3, B1), also at the
// first tap and never as Enter (B2); any other row or cell of an item
// selects it (tapSelect).
func (m *Shell) tapPane(t tapTarget) tea.Cmd {
	if m.top() == modeRooms {
		m.pop() // the cursor's Right: selection mode under it
		m.following = false
	}
	if t.region == "newer" {
		// G: the newest message.
		if !m.selecting() {
			m.enterSelect()
		}
		m.scroll(actBottom)
		return nil
	}
	items := m.items()
	k := index(items, t.key) // the target's item: the release found it
	if t.hint != "" {
		m.tapSelect(k, false)
		return m.previewKey()
	}
	switch t.part {
	case partQuote:
		it := &items[k]
		want := itemKey{id: store.LogID(it.row.Msg.ReplyTo)}
		if q := index(items, want); items[q].key == want {
			m.tapSelect(q, false)
			return nil
		}
		// N25: a target held only as an embedded snapshot, or in another
		// room, is no row of the pane: the reply is selected, no page asked.
		text := "quoted message not loaded"
		// M3.7a4, B9: one held in another room that is held says where.
		if t := it.row.Reply; t != nil && !t.Deleted && t.RoomID != m.cur.id && m.roomOf(roomRef{m.cur.srv, t.RoomID}) != nil {
			text = "quoted message is in " + m.roomName(m.cur.srv, t.RoomID).String()
		}
		m.tapSelect(k, false)
		return m.say(text, stPlain)
	case partReactions:
		m.tapSelect(k, false)
		return m.openView(true, false) // M4.1e3, B2: always the text
	}
	return m.tapSelect(k, true)
}

// tapSelect selects item k, entering selection mode from the input, and
// counts as the user's move (B8; M2.4h's moved). A gap or older row asks
// for its page, as moving onto it does (B2): from below when the selection
// was below it or there was none, from above when it was above. With
// enter set, a tap on the selected item acts as Enter. An item the
// selection does not stop on (a state row other than a failure, gap or
// older row) is left alone.
func (m *Shell) tapSelect(k int, enter bool) tea.Cmd {
	items := m.items()
	if k < 0 || k >= len(items) || !items[k].selectable() {
		return nil
	}
	key := items[k].key
	was, had := m.pv.sel, m.selecting() && m.pv.hasSel
	if had && was == key {
		if enter {
			return m.enterRow(true)
		}
		return nil
	}
	m.letGo() // M3.4a2 B7: a tap that selects is a move
	if !m.selecting() {
		// B8: the row under the finger is selected where it was drawn.
		// enterSelect moves a pane held where open put it to the bottom
		// when it has posts of yours unsent, so the view it had is kept
		// (found by the code review: a second tap hit another row).
		anchor, delta, anchored := m.pv.anchor, m.pv.delta, m.pv.anchored
		m.enterSelect()
		if anchored {
			m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.bottom = anchor, delta, true, false
		}
		items = m.items()
		k = index(items, key)
	}
	m.pv.sel, m.pv.hasSel, m.pv.moved = key, true, true
	// B2: as k from below, as j from above.
	m.pv.up = !had || key.cmp(was) < 0
	m.pv.side = client.FromAbove
	if m.pv.up {
		m.pv.side = client.FromBelow
	}
	m.pv.ahead.pend = aheadMove
	if it := &items[k]; it.loadable() {
		m.forget(it.local)
		m.askPage(it.local, m.pv.side)
		m.keepUp(it.local)
	}
	return nil
}

// loadingPane reports whether the pane shows `loading…` alone: the room's
// view is still loading and holds no rows, and no post of yours waits
// in it.
func (m *Shell) loadingPane() bool {
	p := m.panes[m.cur]
	if m.openEmpty() {
		return len(m.items()) == 0 // M3.10i
	}
	return p != nil && p.view != nil && p.view.Mode == store.Loading && len(p.view.Rows) == 0 && len(m.postsAt(m.cur)) == 0 &&
		len(m.writeRows(m.cur)) == 0 && len(m.failsAt(m.cur)) == 0
}

// capturing reports whether the View asks for mouse events: the session's
// setting, unless the welcome screen is up, which has no /mouse (M4.1d1,
// B19), the server panel is on the stack, or the view overlay with anything
// but a shown picture that moves (M3.12e2, B8).
func (m *Shell) capturing() bool {
	return !m.mouseOff && !m.welcome && !slices.Contains(m.stack, modeServer) &&
		(!slices.Contains(m.stack, modeView) || m.pictureMoves())
}

// mouseMode is the View's mouse mode (capturing).
func (m *Shell) mouseMode() tea.MouseMode {
	if m.capturing() {
		return tea.MouseModeCellMotion
	}
	return tea.MouseModeNone
}

// toggleMouse is /mouse (B4): capture off or on for the session, never
// written to config.toml, and a notice that says which.
func (m *Shell) toggleMouse() tea.Cmd {
	m.mouseOff = !m.mouseOff
	if m.mouseOff {
		return m.say("mouse off"+m.glyphs().sep+"/mouse turns it back on", stPlain)
	}
	return m.say("mouse on", stPlain)
}

// mouseLine is /mouse (B4): a local command, never sent as a command, now
// or after M3 (N116). It toggles, saved to the input
// history and the draft cleared; with a word after it, it says it takes
// none, and changes nothing.
func (m *Shell) mouseLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/mouse takes nothing after it", stWarn)
	}
	m.remember(text) // it ran: saved (history.go, B1 of M2.3e)
	m.clearText()
	m.inTop = 0
	return m.toggleMouse()
}

// mouseHint is what the mode's longest hint ends with in WRITE, MESSAGES
// and ROOMS (B5): how to select text while capture is on, and that it is
// off while it is off. Where `/` opens no command line, in WRITE with text
// in the draft and elsewhere while an edit, a title or the command line is
// open, /mouse is not named (M4.1d1, B18).
func (m *Shell) mouseHint() string {
	g := m.glyphs()
	noLine := m.slash != nil || m.edit != nil
	if m.top() == modeInput {
		noLine = len(m.draft) > 0
	}
	switch {
	case noLine && m.mouseOff:
		return g.sep + "mouse off"
	case noLine:
		return ""
	case m.mouseOff:
		return g.sep + "mouse off" + g.sep + "/mouse"
	}
	return g.sep + "/mouse select text"
}
