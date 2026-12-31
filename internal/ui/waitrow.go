package ui

import (
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// What waits behind another write says so and names it, and a new thread
// that waits has a row (docs/DESIGN.md §5.4; docs/mockups/refusal-notice.html,
// steps 8 to 10; brief docs/briefs/fix-waiting-rows-say-why.md).

// holderOf is the holder of entry e of server i: the first entry of its
// queue before it that holds something. There is none for an entry not held,
// nor where that first one is itself held: the holder has just been
// discarded, and the session's next event says what holds now. A name write
// and a create with no parent are in queues of their own, never a room's. The
// scan ends at the holder.
func (m *Shell) holderOf(i int, e client.OutboxEntry) (client.OutboxEntry, bool) {
	if !e.Held {
		return client.OutboxEntry{}, false
	}
	q := entryRoom(e)
	for _, d := range m.servers[i].outbox {
		if d.Key == e.Key {
			break
		}
		if isNickEntry(d) || isCreateEntry(d) && d.Room == "" || entryRoom(d) != q || d.HoldsNothing {
			continue
		}
		return d, !d.Held
	}
	return client.OutboxEntry{}, false
}

// heldWords name holder d of server i, after `waiting for `; above: it is a
// message of yours, which may be `the message above`. A write of no other
// kind is a message; a /join is no holder: what is behind it has the join's
// retry_after instead.
func (m *Shell) heldWords(i int, d client.OutboxEntry) (words string, above bool) {
	switch {
	case d.React != nil:
		return "a reaction", false
	case d.Save != nil && d.Save.Kind == client.SaveMove:
		return "the move to " + m.moveName(i, d), false
	case d.Save != nil && d.Save.Kind == client.SaveDelete:
		return "a deletion", false
	case d.Save != nil:
		return "an edit", false
	case isCommandEntry(d):
		return "your command", false
	case isCreateEntry(d):
		return "a new thread", false
	case isChangeEntry(d) && d.Fields.Title != nil:
		return "your /rename", false
	case isChangeEntry(d):
		return "your /topic", false
	case isMemberEntry(d) && d.Method == proto.MethodRoomJoin:
		return "your /invite", false
	case isMemberEntry(d):
		return "your /remove", false
	case isLeaveEntry(d):
		return "your /leave", false
	}
	if f := d.Failure; f != nil && f.Cause == client.OtherUser && f.MadeAs != "" && f.MadeAs != m.servers[i].youID {
		return "an unsent message", false
	}
	return "your unsent message", true
}

// waitsFor are the words of entry e of server i held by d, and whether they
// are `the message above`: e's row is at its room's bottom, and d is drawn
// as the unsent row right before it.
func (m *Shell) waitsFor(i int, d, e client.OutboxEntry) (string, bool) {
	name, msg := m.heldWords(i, d)
	if msg && m.rightAbove(i, d, e) {
		return "waiting for the message above", true
	}
	return "waiting for " + name, false
}

// rightAbove reports that d's row is the unsent row right before e's, both
// at the bottom of the pane e's is in: rows are drawn in the order of their
// keys. A failed or running upload's row between them is no entry, and does
// not count. The scan ends at the first row between them.
func (m *Shell) rightAbove(i int, d, e client.OutboxEntry) bool {
	ref := m.postRoom(i, m.rowRoom(i, e))
	atBottom := func(x client.OutboxEntry) bool { return m.rowIn(ref, x) && !m.underMessage(i, x) }
	if d.Key >= e.Key || !atBottom(d) || !atBottom(e) {
		return false
	}
	return !slices.ContainsFunc(m.servers[i].outbox, func(x client.OutboxEntry) bool {
		return x.Key > d.Key && x.Key < e.Key && atBottom(x)
	})
}

// isThreadEntry reports a new thread: a create with a parent. One with none
// has no row.
func isThreadEntry(e client.OutboxEntry) bool { return isCreateEntry(e) && e.Room != "" }

// noteWaiting gives thread e its row, from when it is held, waits out a
// retry_after, or is queued or unconfirmed while the connection is down: it
// keeps it until it leaves the outbox, so that the row doesn't come and go.
func (s *server) noteWaiting(e client.OutboxEntry, now time.Time) {
	n, ok := s.cmds[e.Key]
	if !ok || !isThreadEntry(e) {
		return
	}
	down := s.state != client.Live && s.state != client.Listing
	if e.Held || e.RetryAt.After(now) || down && (e.State == client.Queued || e.State == client.Unconfirmed) {
		n.rowed = true
		s.cmds[e.Key] = n
	}
}

// threadTitleOf is the title of the new thread e, on one line.
func threadTitleOf(e client.OutboxEntry) string {
	if e.Fields.Title == nil {
		return ""
	}
	return sanitize.Line(*e.Fields.Title).String()
}

// threadRow makes o the row of the new thread it is of: its title as plain
// text, and `d discard` alone in every state (no retry, no edit, and the
// input's hint says nothing of it).
func (m *Shell) threadRow(o *outRow) {
	g := m.glyphs()
	body := postMessage(strings.TrimLeft(g.thread, " ")+"new thread: "+threadTitleOf(o.e), "plain")
	o.body = &body
	o.retry, o.edit, o.blocked, o.attention = false, false, false, false
	o.offer(g.sep, discardKey)
}

// upToNeedy ends Up in an empty input: where it selected a waiting thread's
// row and another row needs you, the selection goes on to the newest that
// does, as the input's `↑ retry or discard` hint promises; on the thread's,
// `d` would drop the thread. For Up alone: a tap, the wheel, Shift+Up, PgUp
// and Esc start at the newest row, and never move the view to another.
func (m *Shell) upToNeedy() {
	if o := m.selOut(); o == nil || !isThreadEntry(o.e) {
		return
	}
	items := m.items()
	for k := len(items) - 1; k >= 0; k-- {
		if o := items[k].out; o != nil && !o.sent && !o.under && o.attention {
			m.pv.sel = items[k].key
			m.settle()
			return
		}
	}
}
