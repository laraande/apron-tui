package ui

// The key dispatch: a key press looked up in the binding table
// (bindings.go) and the action it names done. keys.go is another thing:
// the `keys` diagnostic command.

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
)

// key handles a key press through the binding table.
func (m *Shell) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if !m.droppedAt.IsZero() && m.clock().Sub(m.droppedAt) < settleTime {
		switch k {
		case "y", "Y", "n", "N", "esc", "enter", "ctrl+j":
			// Aimed at the paste question that just closed (dropPaste):
			// not typed into the room's input. Ctrl+J is a Return sent
			// as \n, or the \n of a \r\n one, which the question took
			// as an answer too (confirmKey).
			return nil
		}
	}
	// M4.2b1, B22: a key meant for the question about a file that closed by
	// itself does nothing.
	if m.within(m.attachGone, settleTime) {
		switch k {
		case "y", "Y", "n", "N", "enter", "ctrl+j", "ctrl+c":
			return nil
		}
	}
	if k == "backspace" || k == "ctrl+h" {
		m.backBefore, m.backAt = m.backAt, m.clock() // M4.2b1, B13
	}
	m.afterCR, m.justCR = m.justCR, false
	// M4.1d2, B2: any key ends the wait after Ctrl+X.
	waiting := !m.editorWait.IsZero() && m.within(m.editorWait, noticeFor)
	m.editorWait = time.Time{}
	// Every Return marks its press, in any mode and on the welcome screen,
	// so that a \n right after it is the same press, not a line
	// break wherever it lands (docs/DESIGN.md §8.3). Also with keyboard
	// enhancements, where Ctrl+J is an escape sequence and a bare \n can
	// only be a terminal's \r\n (found by the M2.3c hand check in rex).
	// The \n that selection mode remaps to enter below is no \r: it is
	// not marked. Alt+Enter (a real one, or Esc then Return typed
	// quickly) is ESC and a \r: marked too. Bubble Tea takes the \n only
	// after this Update and the frame built after it, which a room switch
	// may make longer than crlfWindow on the Pi: View marks the time
	// again once that frame is built (found by the second code review).
	switch {
	case k == "enter" || k == "alt+enter":
		m.lastEnter, m.justCR, m.crFrame = m.clock(), true, true
		m.markCR()
	case k == "ctrl+j" && m.afterCR && m.clock().Sub(m.lastEnter) < crlfWindow:
		return nil // the \n of a \r\n
	}
	// M4.1d1, B9: within killHold of a Ctrl+K that deleted, another does
	// nothing: no switcher opens and no other text is deleted. It starts the
	// wait again and keeps the bar's words and an open list; any other key,
	// a paste, a click or the wheel ends it.
	if !m.killedAt.IsZero() {
		if lookup(k, modeInput, false) == actDeleteToEnd && m.within(m.killedAt, killHold) && m.enterWaits() {
			return m.holdKill()
		}
		m.killedAt = time.Time{}
	}
	// M4.4a2, B3: any other key ends the member list's wait on Enter.
	if !m.isReturn(k) && k != "alt+enter" {
		m.members.held = time.Time{}
	}
	// M4.1e2, B10: another Enter within enterAgain of one that chose a menu
	// row does nothing, wherever it lands; any other key, a paste, a click
	// or the wheel ends that.
	if !m.menuEnter.IsZero() {
		if box := m.enterAfterBox(k); (box || m.isReturn(k) || k == "alt+enter") && m.within(m.menuEnter, enterAgain) {
			m.menuEnter = m.clock()
			if box {
				m.boxEnter()
			}
			return nil
		}
		m.menuEnter = time.Time{}
	}
	// M4.1e2, B4: keys meant for a menu that closed by itself do nothing in
	// MESSAGES; the first other one ends that.
	if m.menuJustGone() && meantForMenu(k) {
		return nil
	}
	// M4.2a9, B10: nor does a Ctrl+C meant as the no to `Try again`'s
	// question that closed by itself; the bar keeps its words.
	if k == "ctrl+c" && m.within(m.askGone, settleTime) {
		return nil
	}
	m.menuGone = time.Time{}
	// M4.4a2, B10: so too for a person's menu, in the list or the room
	// under it; a question on top has its keys all the same.
	if m.within(m.memberGone, settleTime) && m.top() != modeConfirm {
		if meantForMenu(k) {
			return nil
		}
		m.memberGone = time.Time{}
	}
	// M4.1a2, B8: a Return just after a command ran, or the line ended,
	// does nothing where it would open, unfold, send or sign in.
	if (k == "enter" || k == "ctrl+j" && !m.enhanced) && m.within(m.ranAt, settleTime) && m.enterWaits() {
		return nil
	}
	// M4.1d2, B17: so too a Return meant for the editor that just ended, in
	// any mode.
	if m.strayReturn(k) {
		m.strayAt = m.clock()
		return nil
	}
	// M3.10a3, B12, and M4.1e2, B10: a held Enter that followed an Apron link
	// or came to MESSAGES does nothing there, and keeps the bar's text; any
	// other key ends that.
	if m.heldAfterLink(k) {
		return nil
	}
	// B11: the wait for a link's message ends at a key, but for the Enter
	// that reads again (M3.10j1, B6; M4.1e3, B14) and a refusal's keys,
	// which do nothing but close its box.
	if m.keepsMsgWait(k) || m.boxTakes(k) {
		m.goEnter = time.Time{}
	} else {
		m.inputAfterLink(k)
	}
	// A notice goes at the next key (slice M2.2h3); on the welcome screen
	// too. The \n dropped above is no key of its own: what the
	// Return said stays.
	if !m.boxInBar() {
		m.notice = nil // else it waits under the refusal's title
	}
	// M4.5b, B6: the first key that the bar showed the test's result to
	// takes it, but for one that is the refusal box's.
	if m.resultSeen && !m.boxTakes(k) {
		m.endTest()
	}
	if m.welcome && m.top() != modeConfirm {
		// No help here: the welcome screen's few keys are on it
		// (docs/DESIGN.md §8.3). Its question (N79) has the keys first.
		return m.welcomeKey(msg, k)
	}
	if m.top() == modeConfirm {
		// Over a menu too: Ctrl+C's question (slice M2.3b2).
		return m.confirmKey(msg, k)
	}
	if m.menu != nil {
		// The menu is the topmost popup: it has the keys, and Esc closes
		// it (docs/DESIGN.md §8.2).
		return m.menuKey(k)
	}
	if m.msgMenu != nil {
		return m.msgMenuKey(k) // M4.1e2
	}
	if m.boxKey(k) {
		return nil // a refusal, under no completion list
	}
	if waiting && m.top() == modeInput {
		if cmd, done := m.editorKey(msg, k); done {
			return cmd
		}
	}
	switch m.top() {
	case modeHelp:
		return m.helpKey(msg, k)
	case modeSwitch:
		return m.switchKey(msg, k)
	case modeHistory:
		return m.historyKey(msg, k)
	case modePrefs:
		return m.prefsKey(msg, k)
	case modeServer:
		return m.serverKey(msg, k)
	case modeView:
		return m.viewKey(msg, k)
	case modeReact:
		return m.reactKey(msg, k)
	case modeMembers:
		return m.membersKey(msg, k)
	}
	if m.top() == modeSelection {
		switch {
		case k == "ctrl+j" && !m.enhanced && m.returnLF():
			// Return, where it sends \n: Enter on a gap or older row
			// (slice M2.4a2 B4; found by its code review).
			k = "enter"
		}
	}
	if m.top() == modeInput {
		// The completion popup, when shown, has its keys before the
		// table (slice M3.1c1, B5–B9).
		shown := m.compShown()
		if cmd, ok := m.compKey(msg, k); ok {
			return cmd
		}
		if shown && len(m.refusals.list) > 0 && (k == "enter" || k == "ctrl+j" && !m.enhanced) {
			// An Enter the list lets through, meant for the box under it:
			// it closes the list alone.
			m.comp.closed = true
			m.boxEnter()
			m.closePath()
			return nil
		}
	}
	a := lookup(k, m.top(), len(m.draft) == 0)
	if a == 0 && m.top() == modeInput && msg.Mod&tea.ModAlt != 0 {
		// One without a binding (V-UX-8).
		return m.escThenKey(msg)
	}
	if a == 0 {
		// A key without a binding types its text in the input.
		if m.top() == modeInput && msg.Text != "" {
			return m.typeIn(msg.Text)
		}
		return nil
	}
	if !rowOf(a).works {
		// Its slice is not in yet (docs/PLAN.md); the help does not list it.
		return nil
	}
	cmd, _ := m.do(a, k, msg)
	return cmd
}

// enterWaits reports a mode where Enter waits after a command ran (M4.1a2,
// B8): not one the command opened, such as the help.
func (m *Shell) enterWaits() bool {
	switch m.top() {
	case modeInput, modeSelection, modeRooms:
		return !m.welcome && !m.menuOpen()
	}
	return false
}

// escThenKey is Alt+key in the input as Esc, then the key: Esc then a
// key, typed quickly through a multiplexer, arrives as Alt+key
// (docs/DESIGN.md §8.2, V-UX-8). Where the Esc stays in the input, one
// of M4.1b's or M4.1d1's keys, or Ctrl+X or Ctrl+G (M4.1d2), then does
// nothing (B7, B16 and B3; spentByEsc).
func (m *Shell) escThenKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.boxKey("esc") {
		// The Esc is the refusal's: the key follows one that stayed in the
		// input.
		plain := withoutAlt(msg)
		if m.spentByEsc(plain) {
			return nil
		}
		return m.key(plain)
	}
	if m.slash != nil {
		// M4.1a2, B22: the line ends, and the key does nothing where it
		// began, so that it costs no unsent message.
		m.escSlash()
		return nil
	}
	m.escape()
	if it := m.selItem(); msg.String() == "alt+d" && (m.selOut() != nil || it != nil && it.uploadGoes()) {
		// A shell's "delete the word" must not cost an unsent message
		// (M4.1a1, B21).
		return nil
	}
	plain := withoutAlt(msg)
	if m.spentByEsc(plain) {
		return nil // M4.1b, B7; M4.1d1, B16
	}
	return m.key(plain)
}

// withoutAlt is Alt+key as the key alone, with its text.
func withoutAlt(msg tea.KeyPressMsg) tea.KeyPressMsg {
	plain := msg
	plain.Mod &^= tea.ModAlt
	if plain.Text == "" && plain.Mod == 0 && unicode.IsPrint(plain.Code) {
		plain.Text = string(plain.Code)
	}
	return plain
}

// do runs action a, pressed as key k, and reports whether the shell
// handles a: exactly the rows marked works (TestHelpListsWorkingBindings).
func (m *Shell) do(a action, k string, msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch a {
	case actSwitcher, actNextRoom, actPrevRoom, actRoomByNumber, actNextUnread, actRooms,
		actCursorUp, actCursorDown, actCursorFirst, actCursorLast, actCursorGo, actCursorBack:
		// The user moves, or goes to choose a room: a server /add-server
		// added no longer takes the view (B8). A key that moves nothing
		// (a number with no row, a heading, the room in view) does not.
		// /join's follow ends only with the view's move (goTo; M3.1d4 B3,
		// B5).
		cur, cursor, head, top := m.cur, m.cursor, m.cursorHead, m.top()
		defer func() {
			moved := top == modeRooms && (m.cursor != cursor || m.cursorHead != head)
			if moved || m.cur != cur || m.top() != top {
				m.following = false
			}
		}()
	}
	if cmd, done := m.peekKey(a); done {
		return cmd, true
	}
	switch a {
	case actQuit:
		// With posts in the outbox it asks first (outbox.go).
		return m.quit(), true
	case actSend:
		return m.keyEnter(), true
	case actNewline:
		return m.keyNewline(k), true
	case actLeft:
		m.left()
	case actRight:
		m.right()
	case actLineUp:
		m.upDown(-1)
	case actLineDown:
		m.upDown(1)
	case actDeleteToStart:
		m.deleteToStart()
	case actDeleteToEnd:
		return m.deleteToEnd(k, msg), true
	case actPutBack:
		return m.putBack(), true
	case actUndo:
		return m.undoKey(), true
	case actDraftEditor:
		if k == "ctrl+x" {
			return m.editorPrefix(), true
		}
		return m.openDraftEditor(), true
	case actLineStart, actLineEnd, actRowStart, actRowEnd, actWordLeft, actWordRight:
		m.moveDraft(a)
	case actDeleteWord, actDeleteAfter:
		m.deleteKeyed(a, k)
	case actCommandLine:
		return m.openSlash(), true
	case actSetReturn, actAddServer, actNick, actJoin, actRefresh, actCreate, actCreatePrivate, actThread, actLeave, actRename, actTopic, actInvite, actRemove, actUpload, actNotifyTest, actMembers:
		// A command (/set return, /add-server, /nick, /join, /refresh, /create,
		// /create-private, /thread, /leave, /rename, /topic, /invite, /remove, /upload,
		// /members), run from the input
		// (input.go).
	case actComplete:
		return m.compTab(), true
	case actCompleteMove, actCompleteChoose, actCompleteClose:
		// The popup's keys (compKey); nothing elsewhere.
	case actRedraw:
		return tea.ClearScreen, true
	case actHelp:
		m.openHelp()
	case actPrefs:
		return m.openPrefs(), true
	case actPrefsEdit:
		return m.editPrefs(), true
	case actPrefsReload:
		return m.reloadPrefs(false), true
	case actServerPanel:
		m.openServer()
	case actServerStep:
		// Tab and Shift+Tab in the panel (serverKey); nothing elsewhere.
	case actView:
		return m.openView(false, false), true
	case actPause:
		return m.openPause(), true
	case actMute:
		return m.openMute(), true
	case actStatus:
		return m.openStatus(), true
	case actSwitcher:
		m.openSwitcher()
	case actNextUnread:
		if k == "n" && m.justClosed() {
			return nil, true // meant for what closed (M4.1a1, B22)
		}
		return m.nextUnread(), true
	case actNextRoom:
		m.step(1)
		m.cursorFollows()
	case actPrevRoom:
		m.step(-1)
		m.cursorFollows()
	case actRoomByNumber:
		// 1–9 in selection mode and the sidebar, Alt+1–Alt+9: the first
		// nine rows.
		if k == "" {
			break
		}
		if m.top() == modeRooms && m.cursorHead {
			// A heading is not a room (the M2.2h5 mockup).
			return m.say("s sets your status here", stFaint), true
		}
		for i := range m.order {
			if n := int(k[len(k)-1]) - '0'; m.numberOf(i) == n {
				// The mode stays; from the cursor, selection mode, as its
				// Enter (M2.4h B1).
				m.cursorGo(m.order[i].ref)
			}
		}
	case actSelect:
		if k == "esc" {
			m.escape()
		} else {
			if k == "up" {
				if cmd, ok := m.upEdit(); ok {
					return cmd, true // up_edits_last (M3.5a3, B10)
				}
			}
			m.enterSelect() // Up in an empty input (decision 1)
			if k == "up" {
				m.upToNeedy()
			}
		}
	case actScrollUp, actScrollDown, actPageUp, actPageDown, actTop, actBottom:
		m.scrollKey(a, k)
	case actBack:
		if k == "esc" {
			m.escape()
		} else {
			m.toInput()
		}
	case actRooms, actCursorUp, actCursorDown, actCursorFirst, actCursorLast, actCursorGo, actCursorBack:
		return m.cursorKey(a), true
	case actCancelReply:
		// Esc's own step (escape): the table row is for the help.
		m.dropReply()
	case actReconnect:
		m.reconnectNow() // silent when no server waits (B10 of M2.4d)
	case actMouse:
		return m.toggleMouse(), true // mouse.go, slice M2.4g B4
	case actDeleteBack:
		if cmd, ok := m.takeOff(); ok {
			return cmd, true // M4.2b1, B13
		}
		m.deleteBack()
		m.userEmptiedSlash()
	case actHistory:
		m.openHistory()
	default:
		return m.doRow(a)
	}
	return nil, true
}

// scrollKey is do for the keys that scroll the pane, pressed as key k.
func (m *Shell) scrollKey(a action, k string) {
	if m.top() == modeHelp {
		// Under the help the selection must stay where it was (the
		// code review), from whatever mode it was opened: it covers
		// the pane, and a scroll there would move the selection, ask
		// for pages unseen, or push selection mode over the help. In
		// ROOMS itself they scroll the pane, the cursor staying on
		// its row.
		return
	}
	if k == "down" && m.top() == modeSelection && m.onNewest() {
		// Down on the newest goes back to the input; j and the wheel
		// stay (M4.1a1, B9).
		m.toInput()
		return
	}
	// Shift+Up/Down and PgUp/PgDn work in the input too: they enter
	// selection mode first.
	if !m.selecting() && !m.inRooms() {
		m.enterSelect()
		if k == "shift+up" || k == "shift+down" {
			return // on the newest message, as Up (found by the code review)
		}
	}
	m.scroll(a)
}

// doRow is do for the actions on the selected row (offers.go), c in the
// sidebar cursor among them. Retry, move and mark read have no letter
// outside the message menu (M4.1e3, B8); the menu and Enter run them.
func (m *Shell) doRow(a action) (tea.Cmd, bool) {
	switch a {
	case actLoad:
		return m.enterRow(false), true
	case actMarkRead:
		// Mark read on a gap, older or failure row (slice M2.4b, B4); on
		// any other row it does nothing.
		it, cmd := m.allowed(actMarkRead)
		if it != nil {
			cmd = m.markRead(false)
		}
		return cmd, true
	case actRetry:
		return m.retrySelected(), true
	case actReply:
		return m.replyKey(), true
	case actCopy:
		return m.copyKey(), true // copy.go, slice M3.10a1
	case actCopyLink:
		return m.linkKey(), true // copy.go, slice M3.10b
	case actLinks:
		return m.openLinks(), true // links.go, slice M3.10a2
	case actPreview:
		return m.previewKey(), true // previews.go, slice M3.12c2
	case actDelete:
		return m.deleteKey(), true // your message (M3.5a3)
	case actMove:
		return m.moveKey(), true // any message (M3.5a4)
	case actThreadFrom:
		return m.threadKey(), true // any message (M3.7a2)
	case actReact:
		return m.reactOpen(), true // any message (M3.6a2)
	case actEditPost:
		return m.editKey(), true // your message (M3.5a2), or an unsent one

	default:
		// Every other action arrives with its slice (docs/PLAN.md).
		return nil, false
	}
}

// escape is the one rule for Esc (docs/DESIGN.md §8.2), in order:
//  1. close the topmost overlay, popup, or confirm: the completion
//     popup, over the input, the text kept (M3.1c1); the help, whose
//     filter is cleared first; the Preferences (M2.2h1); the switcher, at once, also with text typed
//     (agreed on the M2.2c mockup); the input history's popup, the draft
//     as it was (M2.3e); the server panel (M2.4e1); confirm, as its no
//     (slice M2.3c); the view overlay (M2.4f2); the
//     member list (M4.4a3);
//  2. otherwise cancel a reply, an edit or a thread's title and restore
//     the draft (M3);
//  3. otherwise, from the input, enter selection mode;
//  4. in selection mode, return to the input; in the sidebar cursor
//     too, without switching (agreed on the M2.2d4 mockup).
//
// Esc never discards typed text, but for the text of the edit or the
// thread's title it cancels (rule 2), or of the command line it ends
// (M4.1a2, B4).
func (m *Shell) escape() {
	switch m.top() {
	case modeHelp:
		if m.filtering || len(m.filter) > 0 {
			m.filter, m.filtering, m.helpScroll = nil, false, 0
		} else {
			m.pop()
		}
	case modeSwitch, modePrefs, modeHistory, modeServer, modeView, modeMembers:
		m.pop()
	case modeConfirm:
		m.answer(false)
	case modeInput:
		if m.slash != nil {
			// M4.1a2, B4: one Esc ends the line; a list of `@`, `#` or `:`
			// words closes first.
			if m.compShown() && m.compSet().kind != kindCommand {
				m.comp.closed = true
				return
			}
			m.escSlash()
			return
		}
		if m.compShown() {
			m.comp.closed = true // rule 1: the popup first (M3.1c1, B7)
			return
		}
		if m.cancelEdit() {
			return // rule 2: the edit ends, the draft comes back (M3.5a2, B6)
		}
		if m.dropReply() {
			return // rule 2: the reply goes, the text stays (M3.4a1, B4)
		}
		m.enterSelect()
	case modeSelection, modeRooms:
		m.toInput()
	}
}

// toInput leaves selection mode, and the sidebar cursor over it, for the
// input.
func (m *Shell) toInput() {
	for m.top() == modeRooms || m.top() == modeSelection {
		m.pop()
	}
}

// markCR notes a Return or Alt+Enter: in legacy mode it is a \r, which
// ends the /set return lf hint (docs/DESIGN.md §8.3, "The hint").
// With keyboard enhancements Return is no \r and marks nothing.
func (m *Shell) markCR() {
	if !m.enhanced {
		m.sawCR, m.lfHint = true, false
	}
}

// welcomeSignIn runs the sign-in (signin.go) to the address typed, if it
// works; the line under the field already says why one does not.
func (m *Shell) welcomeSignIn() tea.Cmd {
	if a, err := addr.Normalize(strings.TrimSpace(string(m.addr))); err == nil {
		return m.signIn(-1, a)
	}
	return nil
}

// welcomeKey handles the welcome screen's keys: the address field. Esc does
// nothing: there is nothing to select (agreed on the M2.2b mockup).
func (m *Shell) welcomeKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	switch k {
	case "ctrl+c":
		return m.endNow()
	case "ctrl+l":
		return tea.ClearScreen
	case "enter", "alt+enter":
		// Alt+Enter is Esc then Return (docs/DESIGN.md §8.3), and Esc
		// does nothing here: it signs in as Return does. key marked
		// either as a \r, whether or not a sign-in starts.
		return m.welcomeSignIn()
	case "ctrl+j":
		// key dropped the \n of a \r\n.
		if !m.enhanced && m.returnLF() {
			// return_key = "lf": the \n is Return, but no \r (§8.3), so
			// it leaves the /set return lf hint's state alone.
			return m.welcomeSignIn()
		}
	case "backspace", "ctrl+h":
		if n := len(m.addr); n > 0 {
			m.addr = m.addr[:n-1]
		}
		m.welcomeSays = nil
	default:
		if msg.Text != "" && k != "esc" {
			m.addr = append(m.addr, []rune(msg.Text)...)
			m.addr = m.addr[:min(len(m.addr), maxAddress)]
			m.welcomeSays = nil
		}
	}
	return nil
}
