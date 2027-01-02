package ui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Slice M2.3c, paste (docs/DESIGN.md §8.2 Confirm, §8.3 "Paste"; the
// decisions agreed on the M2.3c mockup, docs/mockups/m2.3c-paste.html): a
// paste only inserts (one that is the path of a file attaches it, slice
// M4.2b1, attach.go), and one of more than pasteAsk lines asks first
// whether to wrap it in a code block (2A y puts it in the input, 3A a
// backtick fence). The question is in the status bar (option A, agreed
// 2026-12-09, in place of the mockup's 1A, a row over the input). A paste
// without bracketed paste reaches the shell as one through pasteTap
// (paste_tap.go).

// pasteAsk: a paste of more lines than this asks (docs/DESIGN.md §8.3).
const pasteAsk = 20

// confirmState is the open question of confirm mode (docs/DESIGN.md §8.2):
// in the status bar, in place of its left part (option A, agreed
// 2026-12-09); y answers yes, n, Esc and Enter no. A paste asks, and
// Ctrl+C with posts in the outbox (outbox.go).
type confirmState struct {
	// question is what the status bar asks, the count worked in: "paste
	// 21 lines as a code block? y/N"; short is the same question for a
	// narrow status bar: "paste as a code block? y/N".
	question, short string
	// narrow is short cut to w cells, for a bar where short is not whole;
	// nil: such a bar cuts short at its end.
	narrow  func(w int) string
	yes, no func() tea.Cmd
	// quit: Ctrl+C's question; a second Ctrl+C quits.
	quit bool
	// anyNo: any key but y answers no, Esc and Ctrl+C too (slice M3.1d2,
	// B4: the /leave question).
	anyNo bool
	// paste is the text that waits for the answer, shown dim in the
	// input at the cursor meanwhile; nil for a question about something
	// else.
	paste []rune
	// room is the room a paste was made in; its question closes when the
	// view leaves it (dropPaste). Zero for a placeholder pane, until the
	// view moves to a room, which it then takes (dropPaste).
	room roomRef
	// pasteOf is the paste question a quit question lies over; dropped
	// says that paste's room went, so no does not bring it back.
	pasteOf *confirmState
	dropped bool
	// shown is the input as drawn while it asks: the draft with the paste
	// in it, made once for the draft named by shownFor.
	shown    []rune
	shownFor inputKey
	// settle: the question ignores keys for settleTime after opened, so
	// that a key typed before it showed does not answer it (B8, N79).
	settle bool
	opened time.Time
	// fromList: asked from the member list, or while it was open (M4.4a2,
	// B3).
	fromList bool
}

// settleTime is how long a settling question ignores keys (B8, N79).
const settleTime = 500 * time.Millisecond

// discardWait is how long d leaves an unsent row alone after the selection
// came to it by itself, or after a question closed: longer than settleTime,
// since a held key's first repeat comes 500 to 660 ms after the press on
// many keyboards, and must not drop a second message (M4.1a1, B20, B22).
const discardWait = time.Second

// paste handles a paste into the input (UX-9): it inserts the text,
// whatever it ends with, and never sends; more than pasteAsk lines ask
// first.
func (m *Shell) paste(s string) tea.Cmd {
	text := cleanTyped(s)
	if m.titling() {
		return m.insert(text) // M3.7a2, B5: one line, so no code block to ask about
	}
	body := strings.TrimRight(text, "\n")
	if lines := strings.Count(body, "\n") + 1; body != "" && lines > pasteAsk {
		m.ask(&confirmState{
			question: fmt.Sprintf("paste %d lines as a code block? y/N", lines),
			short:    "paste as a code block? y/N",
			// The paste goes in later: it opens the completion popup on
			// no word it starts (slice M3.1c2, B1).
			yes:   func() tea.Cmd { m.compPasted(); return m.insertBlock(body) },
			no:    func() tea.Cmd { m.compPasted(); return m.insert(text) },
			paste: []rune(body),
			room:  m.cur,
		})
		return nil
	}
	return m.insert(text)
}

// dropPaste closes a paste question whose room is no longer the one in
// view (left, removed by the server, or gone with its server's rooms at a
// sign-out): the paste is dropped, nothing is inserted anywhere, and the
// status bar says so. A quit question over such a paste stays, without
// the paste's preview, and its no does not bring the paste back
// (docs/DESIGN.md §8.3). Brief fix-room-change-draft, F3.
func (m *Shell) dropPaste() tea.Cmd {
	c := m.confirm
	if c == nil || c.paste == nil || c.room == m.cur {
		return nil
	}
	if c.room.id == "" {
		// Made in a placeholder pane: it takes the room the view moves
		// to, as the draft does (swapDraft, F2), and counts as choosing
		// it, as a paste that asks there would (F1), so the room stays
		// in view while it asks and the question closes when it goes.
		if m.viewRoom(m.cur) != nil {
			c.room = m.cur
			if c.pasteOf != nil {
				c.pasteOf.room = m.cur
			}
			m.moved = true
		}
		return nil
	}
	return m.closePaste("its room is gone")
}

// closePaste closes the question for a large paste, and drops the paste;
// why says the reason in the status bar.
func (m *Shell) closePaste(why string) tea.Cmd {
	c := m.confirm
	if c == nil || c.paste == nil {
		return nil
	}
	if c.quit {
		if c.pasteOf != nil {
			c.pasteOf.dropped = true
		}
		c.paste, c.shown = nil, nil
	} else {
		m.confirm = nil
		if m.top() == modeConfirm {
			m.pop()
		}
		m.nextAsk()
		m.droppedAt = m.clock()
		m.closedAt = m.droppedAt // M4.1a1, B22
	}
	return m.say("paste dropped: "+why, stPlain)
}

// ask opens confirm mode with question c.
func (m *Shell) ask(c *confirmState) {
	c.opened = m.clock()
	c.fromList = c.fromList || m.membersOpen()
	m.confirm = c
	m.push(modeConfirm)
}

// confirmKey answers the open question: y yes; n, Esc and Enter no, as
// the capital N says (and \n where return_key = "lf" makes it Return);
// Ctrl+C quits, as everywhere (docs/DESIGN.md §8.2).
// Other keys do nothing, so that typing does not answer it. An anyNo
// question (/leave's, slice M3.1d2, B4) is the exception: any key but y
// answers no, Ctrl+C included; a \n that is no Return does nothing there
// too.
func (m *Shell) confirmKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if c := m.confirm; c != nil && c.settle && k != "ctrl+c" && m.clock().Sub(c.opened) < settleTime {
		return nil // B8: too early to be an answer to it; Ctrl+C is none
	}
	lfReturn := !m.enhanced && m.returnLF()
	// M4.4a2, B3: an Enter that answers a question asked from the member
	// list, or with it open, holds off the next one, wherever it lands.
	if c := m.confirm; c != nil && (k == "enter" || k == "ctrl+j" && lfReturn) && (c.fromList || m.membersOpen()) {
		m.menuEnter = m.clock()
	}
	if c := m.confirm; c != nil && c.anyNo && k != "y" && k != "Y" {
		if k == "ctrl+j" && !lfReturn {
			// The \n of a \r\n that came after crlfWindow (key): the
			// Return that asked, not an answer (found by the code
			// review).
			return nil
		}
		return m.answer(false)
	}
	switch k {
	case "y", "Y":
		return m.answer(true)
	case "enter":
		return m.answer(false)
	case "ctrl+j":
		// A \n right after a \r was dropped in key (found by the M2.3f
		// code review).
		if lfReturn {
			return m.answer(false) // Return, where it sends \n
		}
	case "n", "N", "esc":
		return m.answer(false)
	case "ctrl+c":
		cmd, _ := m.do(actQuit, k, msg)
		return cmd
	}
	return nil
}

// answer closes the question and does what the answer says.
func (m *Shell) answer(yes bool) tea.Cmd {
	c := m.confirm
	m.confirm = nil
	if m.top() == modeConfirm {
		m.pop()
	}
	if c == nil {
		return nil
	}
	m.closedAt = m.clock() // M4.1a1, B22
	var cmd tea.Cmd
	if yes {
		cmd = c.yes()
	} else {
		cmd = c.no()
	}
	m.nextAsk() // N79: the next listed server, one question at a time
	return cmd
}

// insertBlock puts body into the input as a fenced code block, on lines of
// its own, with the cursor after the closing fence (decisions 2A, 3A). When
// the draft cannot hold it all, the end of the text is left out, never the
// closing fence.
func (m *Shell) insertBlock(body string) tea.Cmd {
	if m.titling() {
		// M3.7a2, B5: asked before the title came into view: no fence.
		return m.insert(body)
	}
	fence := codeFence(body)
	p := m.pos()
	before, after := "", ""
	if p > 0 && m.draft[p-1] != '\n' {
		before = "\n"
	}
	if p < len(m.draft) && m.draft[p] != '\n' {
		after = "\n"
	}
	head, tail := before+fence+"\n", "\n"+fence+after
	text := []rune(body)
	room := maxDraft - len(m.draft) - len([]rune(head)) - len([]rune(tail))
	if room < 1 {
		// No room for the fences and any text: as much as fits, plainly,
		// and the status bar says the rest was left out (found by the
		// M2.3c code review).
		return m.insert(body)
	}
	var cmd tea.Cmd
	if len(text) > room {
		text = text[:room]
		cmd = m.sayErr(fmt.Sprintf("the input holds at most %d KiB: the rest was left out", maxDraft/1024))
	}
	m.insert(head + string(text) + tail)
	if after != "" {
		m.setPos(m.pos() - 1) // after the fence, before the line break
	}
	return cmd
}

// codeFence is a backtick fence for body: one longer than the longest run
// of backticks in it, and at least three, so that no line of the paste
// closes the block early (CommonMark, fenced code blocks).
func codeFence(body string) string {
	run, longest := 0, 0
	for _, r := range body {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(3, longest+1))
}

// inputText is the input as drawn: the draft, and the cursor as runes
// after it; while a paste asks, the draft with the paste in it at the
// cursor, the cursor at the paste's start (so its first lines show), and
// where the paste is in it, to draw it dim. Otherwise from and to are 0.
func (m *Shell) inputText() (d []rune, back, from, to int) {
	c := m.confirm
	if c == nil || c.paste == nil || m.top() != modeConfirm {
		return m.draft, m.back, 0, 0
	}
	p := m.pos()
	k := inputKey{first(m.draft), len(m.draft), m.back, 0}
	if c.shown == nil || c.shownFor != k {
		s := make([]rune, 0, len(m.draft)+len(c.paste))
		c.shown = append(append(append(s, m.draft[:p]...), c.paste...), m.draft[p:]...)
		c.shownFor = k
	}
	return c.shown, len(c.shown) - p, p, p + len(c.paste)
}
