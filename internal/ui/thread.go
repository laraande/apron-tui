package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /thread (slice M3.7a1, docs/briefs/M3.7a1.md; docs/DESIGN.md §8.15 and
// §8.7; spec 4.2.4): a thread of the room in view, made through the outbox
// as /create's room is (client.Session.CreateRoom with a Parent), in the
// parent's queue behind its unsent posts. From Enter on it is /create's
// code: the follow that opens it, N124's check and the end texts
// (create.go).

// threadTitle is the title /thread takes (B1): the rest of the line after
// word, spaces at either end dropped, through sanitize.Outgoing; a leading
// # stays. "" for none.
func threadTitle(text, word string) string {
	return strings.TrimSpace(sanitize.Outgoing(strings.TrimPrefix(strings.TrimSpace(text), word)))
}

// threadParent is the parent of a thread started in room r of server i
// (B2), and whether to ask for it as private (B3). From a room with no
// parent, r itself. From a thread, up to the first room with no parent, so
// the new thread is its sibling and never a thread of a thread; a parent
// not held (not joined) ends the walk and its ID is sent, for the server to
// judge; where the parents make a cycle, r's direct parent. private: r, or
// any held room on the way up to the parent, is private.
//
// N80: the spec does not say whether a thread may have a thread as its
// parent; apron-tui makes none where it holds the rooms to know.
func (m *Shell) threadParent(i int, r *room) (parent string, private bool) {
	if r.parent == "" {
		return r.id, r.private
	}
	private = r.private
	seen := map[string]bool{r.id: true}
	for id := r.parent; ; {
		if seen[id] {
			d := m.roomOf(roomRef{i, r.parent})
			return r.parent, r.private || d != nil && d.private
		}
		seen[id] = true
		p := m.roomOf(roomRef{i, id})
		if p == nil {
			return id, private
		}
		private = private || p.private
		if p.parent == "" {
			return id, private
		}
		id = p.parent
	}
}

// threadName is the name of a new thread titled title under parent, as the
// sidebar's full name will draw it (B5), with no lock on the thread itself:
// the server has not said yet that it is private. A parent not held shows
// its ID.
func (m *Shell) threadName(i int, parent, title string) sanitize.Safe {
	g := m.glyphs()
	p := sanitize.Ident(parent)
	if r := m.roomOf(roomRef{i, parent}); r != nil {
		p = r.label(g, false)
	}
	return threadUnder(g, p, newThreadLabel(g, title))
}

// newThreadLabel is the label of a public thread titled title, with no
// room_id to fall back on: empty for a title that draws as nothing there
// (only lock or muted marks, or invisible characters).
func newThreadLabel(g glyphs, title string) sanitize.Safe {
	t := room{title: title}
	return t.label(g, true)
}

// threadLine is /thread (B4), through the gates in order.
func (m *Shell) threadLine(text string, f []string) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	title := threadTitle(text, word)
	if newThreadLabel(m.glyphs(), title).Width() == 0 { // B1: also one that draws as nothing
		return m.say(word+" <title>", stWarn)
	}
	r := m.roomOf(m.cur)
	if !ok || r == nil {
		return m.say("no room to start a thread in", stWarn)
	}
	s := &m.servers[i]
	if m.refused(s, gaCreate) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	parent, private := m.threadParent(i, r)
	n := client.NewRoom{Parent: parent, Private: private, RoomFields: client.RoomFields{Title: &title}}
	note := cmdNote{room: m.threadName(i, parent, title), create: true, private: private, thread: true}
	return m.queueCreate(i, n, note, text)
}
