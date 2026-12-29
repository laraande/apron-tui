package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Move a message (docs/DESIGN.md §8.2, §8.6; slice M3.5a4, brief
// docs/briefs/M3.5a4.md): `M` in selection mode opens the room switcher as
// a picker, `Move to <query>`, over the joined rooms and threads of the
// message's server but its own room; Enter hands the move to the session's
// MoveMessage, and a dim `moving to #ops…` row stays under the message
// until it leaves the room (delete.go's row, with its own words). The
// server decides who may move what (N175): its refusal is the failure row.

// moveState is the open picker: the message `M` was pressed on, as it was
// then (B4), the room it was in and the account it was pressed as.
type moveState struct {
	from roomRef
	base store.Message
	you  writer
}

// picking reports the switcher open as a move's picker, on top or under a
// question that keeps it drawn (found in the code review).
func (m *Shell) picking() bool {
	return m.move != nil && slices.Contains(m.stack, modeSwitch)
}

// moveRefusal is why `M` does not open the picker for the message of item
// it (B1), "" when it may: the first match wins.
func (m *Shell) moveRefusal(it *item) string {
	if it.row.Msg.Deleted {
		// N171: a save never brings a tombstone back.
		return "can't move a deleted message"
	}
	s := m.current()
	switch {
	case s == nil || !s.hasStatusKnown: // no server frame yet
		return "not connected yet"
	case !s.has("edit"):
		return "this server doesn't allow moving"
	case m.edit != nil && m.edit.base.ID == it.row.Msg.ID:
		return "finish or Esc the edit first"
	}
	id := it.row.Msg.ID
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveEdit) {
		if e.State != client.Failed {
			return "still saving your edit"
		}
	}
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveDelete) {
		if e.State != client.Failed {
			return "still deleting this message"
		}
	}
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveMove) {
		if e.State != client.Failed {
			return "still moving this message"
		}
	}
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveDelete) {
		if e.MayBePosted {
			// As `e`'s refusal (M3.5a3, B11).
			return "may be deleted already — d on the row under it discards the delete"
		}
	}
	if len(m.moveStops(m.cur, nil)) == 0 {
		return "no other room to move to"
	}
	return ""
}

// moveKey is `M` on the selected item (B1): it opens the picker, or says
// why not, or does nothing on the rows that are no message.
func (m *Shell) moveKey() tea.Cmd {
	it := m.selItem()
	if it == nil {
		return nil
	}
	if o := it.out; o != nil {
		if o.sent || o.e.Save == nil && isCommandEntry(o.e) {
			return nil
		}
		return m.say("not sent"+m.glyphs().dash+"d discards it", stWarn)
	}
	if !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 {
		return nil
	}
	if why := m.moveRefusal(it); why != "" {
		return m.say(why, stWarn)
	}
	m.push(modeSwitch)
	m.move = &moveState{from: m.cur, base: it.row.Msg, you: m.writerIn(m.cur)}
	m.query, m.switchKeyed, m.switchSeen = nil, false, false
	return nil
}

// moveStops are the picker's stops (B3) for the query q, from room from:
// the joined rooms and threads of its server, but itself (§4.4: the
// destination is a room of the same server the caller can see).
func (m *Shell) moveStops(from roomRef, q []rune) []match {
	var out []match
	for _, mt := range m.switchJoined(q) {
		if r := mt.row.ref; r.srv == from.srv && r != from {
			out = append(out, mt)
		}
	}
	return out
}

// moveList is the picker's list: the stops, or `no room matches`.
func (m *Shell) moveList() (stops []match, items []swItem) {
	stops = m.moveStops(m.move.from, []rune(strings.ToLower(string(m.query))))
	for _, mt := range stops {
		items = append(items, swItem{kind: itStop, mt: mt})
	}
	if len(stops) == 0 {
		items = append(items, swItem{kind: itNoMatch})
	}
	return stops, items
}

// moveEnter is Enter in the picker on stop mt (B4): the checks again, in
// order, then the move of the message `M` was pressed on, after its failed
// moves are discarded (B5).
func (m *Shell) moveEnter(mt match) tea.Cmd {
	st := m.move
	m.move = nil
	return m.moveNow(st.from, st.base, st.you, mt.row.ref.id, m.fullName(mt.row).String())
}

func (m *Shell) moveNow(ref roomRef, base store.Message, you writer, dest, name string) tea.Cmd {
	i := ref.srv
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing moved")
	}
	s := &m.servers[i]
	if cur := m.heldMessage(ref, base.ID); cur != nil {
		if cur.Deleted { // N171, as at `M`
			return m.say("can't move a deleted message", stWarn)
		}
		base = *cur
	}
	switch {
	case base.Deleted:
		return m.say("can't move a deleted message", stWarn)
	case !m.sameWriter(ref, you):
		return m.say("nothing sent: you are signed in as another account now", stPlain)
	case !s.has("edit"):
		return m.say("this server doesn't allow moving", stWarn)
	case m.refused(s, gaMoveSave):
		// Signed out, ended or not connected: the gate table's row for a
		// write (gate.go).
		return m.sayErr(s.name().String() + " is not signed in: nothing moved")
	}
	// B5: a failed move of the message goes first; a failed edit or delete
	// stays.
	for _, e := range m.saveEntries(i, base.ID, client.SaveMove) {
		if e.State != client.Failed {
			continue
		}
		if _, ok := m.discardPost(i, e.Key); ok {
			m.dropOut(i, e.Key)
		}
	}
	var key uint64
	var err error
	if m.moveSave != nil {
		key, err = m.moveSave(i, base, dest)
	} else {
		key, err = s.session.MoveMessage(base, dest)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not moved: " + err.Error())
	}
	if s.saveBases == nil {
		s.saveBases = map[uint64]store.Message{}
	}
	if s.saveMoves == nil {
		s.saveMoves = map[uint64]string{}
	}
	s.saveBases[key] = base // its text, if the room's view lacks the message (B8)
	s.saveMoves[key] = name // as the picker named it (B6)
	return nil
}

// moveName is the destination of move e of server i, as the picker named
// it when it was chosen (B6); the room's ID where this run did not.
func (m *Shell) moveName(i int, e client.OutboxEntry) string {
	if n, ok := m.servers[i].saveMoves[e.Key]; ok {
		return n
	}
	return sanitize.Ident(e.Save.Room).String()
}

// movedNote is a move that is done: its entry left the outbox without
// failing (B9).
type movedNote struct {
	ref  roomRef // the room it was in
	id   store.LogID
	name string // the destination's, as chosen
	kept string // the room's own name, for the warning
	due  time.Time
}

// movedTick is due a moment after a move is done whose message the view
// still holds: its snapshot may not have come yet.
type movedTick struct{ at time.Time }

// movedGrace is how long a done move may wait for its message's new
// snapshot before the bar warns (B9, N176).
const movedGrace = 2 * time.Second

// movesDone are the moves of server i that left its outbox in the last
// event without failing (B9), prev being the outbox before it. The shell's
// own discard has dropped its entry from prev already, and one an earlier
// event brought back is in discarded.
func (m *Shell) movesDone(i int, prev []client.OutboxEntry) []movedNote {
	s := &m.servers[i]
	var out []movedNote
	for _, e := range prev {
		if e.Save == nil || e.Save.Kind != client.SaveMove || e.State == client.Failed || s.discarded[e.Key] {
			continue
		}
		if slices.ContainsFunc(s.outbox, func(d client.OutboxEntry) bool { return d.Key == e.Key }) {
			continue
		}
		ref := m.postRoom(i, entryRoom(e))
		kept := sanitize.Ident(ref.id).String()
		if row, ok := m.rowOfRef(ref); ok {
			kept = m.fullName(row).String()
		}
		out = append(out, movedNote{ref: ref, id: e.Save.Message, name: m.moveName(i, e), kept: kept})
	}
	return out
}

// movedStart takes the done moves ns: the bar says each is moved when its
// room's view lacks the message, else when its own grace is over
// (movedSettle).
func (m *Shell) movedStart(ns []movedNote) tea.Cmd {
	if len(ns) == 0 {
		return nil
	}
	now := m.clock()
	due := now.Add(movedGrace)
	for k := range ns {
		ns[k].due = due
	}
	m.movedWait = append(m.movedWait, ns...)
	cmd := m.movedSettle(now)
	if !slices.ContainsFunc(m.movedWait, func(n movedNote) bool { return n.due.Equal(due) }) {
		return cmd
	}
	return tea.Batch(cmd, tea.Tick(movedGrace, func(time.Time) tea.Msg { return movedTick{at: due} }))
}

// movedSettle says, at time now, what became of the waiting moves: the
// message left its room's view (`moved to #ops`, dim), or, its grace over,
// is still there (`not moved`, a warning, N176). The others wait. A room
// no longer watched keeps the view it had, so its moves say `moved to`:
// the server answered, and only the watched room's view can tell (found
// in the spec review; N176). With several at once, a warning stands over
// a `moved to` (found in the code review).
func (m *Shell) movedSettle(now time.Time) tea.Cmd {
	moved, warn := "", ""
	wait := m.movedWait[:0:0]
	for _, n := range m.movedWait {
		held := m.heldMessage(n.ref, n.id)
		watched := n.ref == m.cur && m.servers[n.ref.srv].watching == n.ref.id
		switch {
		case held == nil || held.Deleted || !watched:
			moved = "moved to " + n.name
		case !now.Before(n.due):
			warn = "not moved: the server kept the message in " + n.kept
		default:
			wait = append(wait, n)
		}
	}
	m.movedWait = wait
	switch {
	case warn != "":
		return m.say(warn, stWarn)
	case moved != "":
		return m.say(moved, stFaint)
	}
	return nil
}
