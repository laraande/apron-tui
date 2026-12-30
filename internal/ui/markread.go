package ui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Marking read on purpose (docs/DESIGN.md §4.5; slice M2.4b, brief
// docs/briefs/M2.4b.md): the menu's `Mark read past them` on a selected gap,
// older or failure row, and /read, mark the current room read to its newest
// loaded message (M4.1e3, B8: no key does; a failure row that Enter tries
// again opens no menu, so there only /read does, B13); /read all marks every
// room of the current room's server. The session moves each R (client.Session.MarkRead),
// sends the counts, and answers with the rooms it changed: the shell saves
// their R and says what happened.
// It works whether or not the terminal is attended: it was asked for.

// markAsk is the MarkRead the status bar waits on: the latest one.
type markAsk struct {
	id  uint64
	srv int
	all bool
}

// markCheck is why the current room cannot be marked read, "" when it
// can: no room open (the welcome screen, a sign-in row, a server's own
// row, B6), or a server with no session to ask, signed out or closed (B12,
// N79's word).
func (m *Shell) markCheck(all bool) string {
	switch {
	case m.roomOf(m.cur) == nil && !(all && m.reading()):
		// M3.10i B8: /read all needs no joined room.
		return "no room open"
	case m.refused(&m.servers[m.cur.srv], gaMarkRead):
		return "not connected"
	}
	return ""
}

// markRead asks the current room's session to mark the room read, or
// with all every room of its server (B5, B6). An ask the session drops
// is not waited on: the status bar still answers the last one queued
// (B12), but it says at once that the dropped one was not marked: too
// busy, mark it again.
func (m *Shell) markRead(all bool) tea.Cmd {
	if why := m.markCheck(all); why != "" {
		return m.say(why, stPlain)
	}
	i := m.cur.srv
	m.markSeq++
	a := client.MarkAsk{ID: m.markSeq, Room: m.cur.id, All: all, User: m.servers[i].youID}
	// N3: the epoch of the view the pane shows, the last Unread's before it
	// has one.
	if m.reading() {
		a.Room = "" // all: no room of its own (M3.10i B8)
	} else if p := m.panes[m.cur]; p != nil && p.view != nil {
		a.Epoch = p.view.Epoch
	} else {
		a.Epoch = m.roomOf(m.cur).read.epoch
	}
	var queued bool
	if m.markHook != nil {
		queued = m.markHook(i, a)
	} else {
		queued = m.servers[i].session.MarkRead(a)
	}
	if queued {
		m.marking = markAsk{id: a.ID, srv: i, all: all}
		return nil
	}
	// B12: m.marking keeps the last ask queued, whose answer replaces this.
	if all {
		return m.say("not marked: too busy; mark them again", stPlain)
	}
	return m.say("not marked: too busy; mark it again", stPlain)
}

// markedEvent applies server i's answer to a MarkRead: the session saved
// each room marked to state.json (B8), and the answer to the latest ask
// is said in the status bar: `marked read`, `marked read: N rooms on
// <server>` with the server named as its heading names it, or `nothing
// unread` when no room showed a mark (B5, B6; K2 of PR #206's code review:
// a room whose R moved only past posts of yours is saved, not counted).
func (m *Shell) markedEvent(i int, ev client.Marked) tea.Cmd {
	s := &m.servers[i]
	if m.marking.id == 0 || m.marking.id != ev.ID || m.marking.srv != i {
		return nil
	}
	ask := m.marking
	m.marking = markAsk{}
	if ev.Dropped {
		// N3: the room's log started over, or the account changed, before
		// the session applied the ask.
		if ask.all {
			return m.say("not marked: the rooms changed; mark them again", stPlain)
		}
		return m.say("not marked: the room changed; mark it again", stPlain)
	}
	n := 0 // the rooms the UI lists that showed a mark (K2): the session may hold an R for another
	for room := range ev.Cleared {
		if s.rooms[room] != nil {
			n++
		}
	}
	switch {
	case n == 0:
		return m.say("nothing unread", stPlain)
	case !ask.all:
		return m.say("marked read", stPlain)
	}
	rooms := " rooms on "
	if n == 1 {
		rooms = " room on "
	}
	return m.say("marked read: "+strconv.Itoa(n)+rooms+s.nameIn(sanitize.MaxIdentWidth).String(), stPlain)
}

// markLine runs /read and /read all (B6, B7): local commands, never sent
// as a command. Any other line whose first word is /read warns, and the
// draft stays, as for /set.
func (m *Shell) markLine(text string, f []string) tea.Cmd {
	all := len(f) == 2 && f[1] == "all"
	if len(f) != 1 && !all {
		return m.say("/read or /read all", stWarn)
	}
	if why := m.markCheck(all); why != "" {
		return m.say(why, stPlain) // the draft stays, unsaved (B12)
	}
	m.remember(text) // it ran: saved (history.go, B1)
	m.clearText()
	m.inTop = 0
	return m.markRead(all)
}

// selMarkable reports whether the selected item is a row that can be marked
// read past (B4): a gap, older or failure row, in any state (loadable,
// loading, failed, waiting, not available). Its menu does it, but for a
// failure row that Enter tries again: that opens no menu, so there only /read
// marks past it (M4.1e3, B13).
func (m *Shell) selMarkable() bool {
	items := m.items()
	if m.reading() || !m.selecting() || !m.pv.hasSel || len(items) == 0 {
		return false
	}
	it := &items[index(items, m.pv.sel)]
	if it.key != m.pv.sel || it.local == nil {
		return false
	}
	k := it.local.kind
	return k == store.RowGap || k == store.RowOlder || k == store.RowFailure
}
