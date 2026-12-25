package ui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Enter on an Apron link, or on a `#room_id`, to a room not known (slice
// M3.10j2, brief docs/briefs/M3.10j2.md; spec 4.2.1, docs/DESIGN.md §9.3
// "Apron links"): the link's server is asked about that one ID
// (client.Session.AskRoom), the links view stays, and once the room is known
// it opens to read as a known one does. Nothing is joined or copied.

// roomAsk is the ask under way: from the Enter until its outcome is shown or
// a key cancels it.
type roomAsk struct {
	ref     roomRef
	sel     int    // the link's place in the view
	message string // the message the link names, "" for none
	n       uint64 // its number, which its outcome carries
	// done is the outcome told while the server's rooms load: shown once
	// it is live (B7).
	done *client.RoomAsked
}

// askNameW is how many cells of a room's ID the ask's texts show (B13).
const askNameW = 24

// askName is the room of id in the ask's texts: the name a room without a
// title has everywhere (room.label), so that an ID's invisible or
// blank-looking characters can't set its words apart as the client's own.
func (m *Shell) askName(id string) string {
	n := (&room{id: id}).label(m.glyphs(), false).String()
	return "#" + cutCells(sanitize.Ident(strings.TrimPrefix(n, "#")), askNameW, m.glyphs().ell).String()
}

// askText is what the status bar says while the ask runs (B2, B4).
func (m *Shell) askText() sanitize.Safe {
	return sanitize.Line("asking about " + m.askName(m.roomAsk.ref.id) + m.glyphs().ell)
}

// asked1 reports the ask running for the link selected in the view.
func (m *Shell) asked1() bool {
	return m.roomAsk != nil && m.links != nil && m.roomAsk.sel == m.links.sel
}

// askEnter reports the key k an Enter in the view on the link asked about,
// which changes nothing (B3).
func (m *Shell) askEnter(k string) bool {
	enter := k == "enter" || k == "ctrl+j" && !m.enhanced && m.returnLF()
	return enter && m.top() == modeView && m.asked1()
}

// cancelAsk ends the ask with no text; an Enter right after asks again (B3).
func (m *Shell) cancelAsk() {
	if m.roomAsk == nil {
		return
	}
	m.roomAsk = nil
	if s := m.links; s != nil {
		s.entered, s.said = false, nil
	}
}

// linkSay says text in the view, in the warning color; a repeated Enter
// keeps it.
func (m *Shell) linkSay(text string) tea.Cmd {
	cmd := m.say(text, stWarn)
	if m.links != nil {
		m.links.said = m.notice
	}
	return cmd
}

// cantOpen ends the ask, if any, saying why the room of id did not open (B8).
func (m *Shell) cantOpen(id, why string) tea.Cmd {
	m.roomAsk = nil
	return m.linkSay("can't open " + m.askName(id) + ": " + why)
}

// waitsText is what a retry_after's wait says, with the time left (B10):
// `30s`, `1m 20s`, `1h 00m`.
func (m *Shell) waitsText(until time.Time) string {
	return "the server asks to wait " + m.afterWords(max(until.Sub(m.clock()), time.Second))
}

// enterAsk is Enter on a link to the room ref, not known, of a live server
// with rooms (B2, B5, B10).
func (m *Shell) enterAsk(ref roomRef, message string) tea.Cmd {
	s := &m.servers[ref.srv]
	switch {
	case s.askWaitTo.After(m.clock()):
		return m.linkSay(m.waitsText(s.askWaitTo))
	case len(ref.id) > client.MaxRoomAskID:
		return m.cantOpen(ref.id, "its ID is too long")
	}
	m.askN++
	if !m.sendAsk(ref, m.askN) {
		return m.cantOpen(ref.id, "too busy"+m.glyphs().sep+"Enter tries again")
	}
	m.roomAsk = &roomAsk{ref: ref, sel: m.links.sel, message: message, n: m.askN}
	return nil
}

// sendAsk asks the server of ref about its room; false when the session's
// queue is full.
func (m *Shell) sendAsk(ref roomRef, n uint64) bool {
	switch s := &m.servers[ref.srv]; {
	case m.askRoom != nil:
		return m.askRoom(ref.srv, ref.id, n)
	case s.session != nil:
		return s.session.AskRoom(ref.id, n)
	}
	return true // no session to ask
}

// roomAsked takes the outcome of an ask of server i: a wait it asked for is
// noted whoever still waits (B10), and the outcome of the ask under way is
// kept for settleAsk. One of an earlier ask is not this one's (B6).
func (m *Shell) roomAsked(i int, ev client.RoomAsked) {
	if ev.RetryIn > 0 {
		m.servers[i].askWaitTo = m.clock().Add(ev.RetryIn)
	}
	if a := m.roomAsk; a != nil && a.ref.srv == i && a.n == ev.Ask {
		a.done = &ev
	}
}

// settleAsk ends the ask once it has an outcome to show (B7, B8): whatever
// made the room a row or known opens it, the latter once the server is live,
// and a failure is said. Update calls it after every message.
func (m *Shell) settleAsk() tea.Cmd {
	a := m.roomAsk
	if a == nil {
		return nil
	}
	if m.links == nil {
		m.roomAsk = nil
		return nil
	}
	if m.top() != modeView {
		return nil
	}
	if m.roomOf(a.ref) != nil {
		return m.openAsked(apronGo)
	}
	s := &m.servers[a.ref.srv]
	done := a.done
	switch {
	case done != nil && done.Outcome == client.AskLost:
		return m.cantOpen(a.ref.id, lostText)
	case s.state != client.Live:
		return nil
	case done != nil && done.Outcome == client.AskJoined:
		return m.cantOpen(a.ref.id, "you are in it, but it is not listed yet")
	case s.learned.rooms[a.ref.id] != nil:
		return m.openAsked(apronRead)
	case done == nil:
		return nil
	case done.RetryIn > 0:
		m.roomAsk = nil
		return m.linkSay(m.waitsText(s.askWaitTo))
	}
	why := "the server's answer can't be read" + m.glyphs().sep + "Enter tries again"
	switch done.Outcome {
	case client.AskNotListed:
		why = "the server doesn't list it"
	case client.AskNoAnswer:
		why = "no answer" + m.glyphs().sep + "Enter tries again"
	case client.AskRefused:
		why = m.errWords(done.Err)
	}
	return m.cantOpen(a.ref.id, why)
}

// openAsked closes the view and shows the asked room, as an Enter on a link
// to it does now (B2). You asked for it with a key, so it is chosen, as a
// followed /join's is (B7).
func (m *Shell) openAsked(where apronCase) tea.Cmd {
	a := m.roomAsk
	m.roomAsk = nil
	cmd := m.goApron(where, a.ref, a.message)
	m.chosen, m.openedNow = true, true
	return cmd
}

const lostText = "the connection was lost"

// endAsk ends the ask about a room of server i, saying why (B8, B9).
func (m *Shell) endAsk(i int, why string) tea.Cmd {
	if m.roomAsk == nil || m.roomAsk.ref.srv != i {
		return nil
	}
	return m.cantOpen(m.roomAsk.ref.id, why)
}

// joinSaid runs once /join lines of server i ended, their text said over the
// notice was. With ends, what ended them ends the ask too: it goes here with
// nothing said, before its own end or its AskLost comes, so that only the
// /join's text stays (B14). A repeated Enter puts back that text, not an
// earlier one of the view that it covered.
func (m *Shell) joinSaid(i int, was *barNotice, ends bool) {
	gone := ends && m.roomAsk != nil && m.roomAsk.ref.srv == i
	if gone {
		m.roomAsk = nil
	}
	if s := m.links; s != nil && (gone || s.said != nil && s.said == was) {
		s.said = m.notice
	}
}

// The ends of the ask by the causes of a session's change (sessionwaits.go).

func (m *Shell) loseAsk(i int) tea.Cmd { return m.endAsk(i, lostText) }

func (m *Shell) signOutAsk(i int) tea.Cmd {
	m.servers[i].askWaitTo = time.Time{}
	return m.endAsk(i, m.servers[i].name().String()+" is not signed in")
}

func (m *Shell) otherAccountAsk(i int) tea.Cmd {
	m.servers[i].askWaitTo = time.Time{}
	return m.endAsk(i, accountChanged)
}

func (m *Shell) replaceAsk(i int) tea.Cmd {
	m.servers[i].askWaitTo = time.Time{}
	return m.endAsk(i, lostText)
}
