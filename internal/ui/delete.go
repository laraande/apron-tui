package ui

import (
	"errors"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Delete your message (docs/DESIGN.md §8.2, §8.6; slice M3.5a3, brief
// docs/briefs/M3.5a3.md): `d` in selection mode on your own message asks
// `Delete this message? y/N` in the status bar; `y` hands the delete to
// the session's DeleteMessage, and a dim `deleting…` row stays under the
// message until its tombstone arrives. Nothing brings a tombstone back
// (N171), so `d discard` before the delete is written is the only undo.

// deleteAsk is the question (B3): the same text at every width.
const deleteAsk = "Delete this message? y/N"

// deleteRefusal is why `d` does not ask about the message of item it (B1),
// "" when it may: the first match wins; and whether that is for good
// (M4.1e2, B7). It checks a message row; the others are deleteKey's.
func (m *Shell) deleteRefusal(it *item) (string, sorting) {
	if it.row.Msg.Deleted {
		return "already deleted", forGood
	}
	if it.userID == "" || it.userID != m.youIn(m.cur) {
		// N175: your own messages only; the server's denied is the other
		// path.
		return "can't delete someone else's message", forGood
	}
	s := m.current()
	switch {
	case s == nil || !s.hasStatusKnown: // no server frame yet
		return "not connected yet", forNow
	case !s.has("edit"):
		return "this server doesn't allow deleting", forGood
	case m.edit != nil && m.edit.base.ID == it.row.Msg.ID:
		return "finish or Esc the edit first", forNow
	}
	id := it.row.Msg.ID
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveEdit) {
		if e.State != client.Failed {
			return "still saving your edit", forNow
		}
	}
	for _, e := range m.saveEntries(m.cur.srv, id, client.SaveDelete) {
		if e.State != client.Failed {
			return "still deleting this message", forNow
		}
	}
	return "", unsorted
}

// within reports whether t is just now: less than wait ago.
func (m *Shell) within(t time.Time, wait time.Duration) bool {
	return !t.IsZero() && m.clock().Sub(t) < wait
}

// justClosed reports that a question closed just now, the reaction picker or
// a message's menu by itself, or that a command ran, for n (M4.1a1, B22); d
// on an unsent row waits longer (discardWait).
func (m *Shell) justClosed() bool { return m.within(m.closedAt, settleTime) }

// discardHeld reports a `d` on an unsent row, a failed upload's or a running
// one's that is not to discard or cancel it: the selection came there by
// itself, or something closed, less than discardWait ago (M4.1a1, B20, B22;
// M4.2a7, B9; M4.2a3, B4). The time starts again, so that a d held down drops
// one row, unless a repeat comes discardWait after the last (B20).
func (m *Shell) discardHeld() bool {
	if !m.within(m.closedAt, discardWait) && (m.cameSel != m.pv.sel || !m.within(m.cameAt, discardWait)) {
		return false
	}
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	return true
}

// deleteKey is `d` on the selected item (B1): it asks, or says why not, or
// drops an unsent row or a failed upload's, or cancels a running write
// (M4.2a3), or does nothing on the rows that are no message.
func (m *Shell) deleteKey() tea.Cmd {
	it, cmd := m.allowed(actDelete)
	if it == nil {
		return cmd
	}
	if w := it.write; w != nil {
		return m.cancelKey(w)
	}
	if f := it.lost; f != nil {
		if m.discardHeld() {
			return nil
		}
		return m.discardFailed(f)
	}
	if o := m.selOut(); o != nil {
		// d discards an unsent row at once (M4.1a1, B11), when it is the
		// one the user chose (B20) and the key was not meant for what just
		// closed (B22).
		if m.discardHeld() {
			return nil
		}
		return m.discardRow(o)
	}
	// B4: the message asked about, and the account asked for, wherever the
	// view is by then.
	ref, base := m.cur, it.row.Msg
	you := m.writerIn(ref)
	yes := func() tea.Cmd { return m.deleteNow(ref, base, you) }
	if m.reading() {
		// M3.10k2, B1, B3, B6: in a room open to read one question asks for
		// the deletion and the join.
		if m.asksJoin(ref) {
			m.askJoin(ref, joinDelete, gaDeleteSave, yes)
			return nil
		}
		name := m.roomName(ref.srv, ref.id)
		yes = func() tea.Cmd { return m.deleteAsked(ref, base, you, name) }
	}
	m.ask(&confirmState{
		question: deleteAsk,
		anyNo:    true,
		yes:      yes,
		no:       func() tea.Cmd { return m.say(joinDelete.no, stPlain) },
	})
	return nil
}

// deleteAsked is `y` at deleteAsk asked in the room ref, open to read, while
// a join of it was on its way or confirmed (M3.10k2, B3): if a join would
// now have to be asked for, its question follows.
func (m *Shell) deleteAsked(ref roomRef, base store.Message, you writer, name sanitize.Safe) tea.Cmd {
	gone := func() tea.Cmd { return m.say("nothing sent: "+name.String()+" is no longer open", stPlain) }
	switch {
	case !m.sameWriter(ref, you) || m.youIn(ref) != you.view:
		return m.say("nothing sent: you are signed in as another account now", stPlain)
	case m.peeking(ref):
		if cmd, no := m.joinRefusal(ref, gaDeleteSave); no {
			return cmd
		}
	case m.roomOf(ref) == nil:
		return gone()
	}
	if m.cur != ref {
		return gone()
	}
	if cur := m.heldMessage(ref, base.ID); cur != nil && cur.Deleted {
		return m.say("already deleted", stWarn)
	}
	if m.asksJoin(ref) {
		m.askJoin(ref, joinDelete, gaDeleteSave, func() tea.Cmd { return m.deleteNow(ref, base, you) })
		return nil
	}
	return m.deleteNow(ref, base, you)
}

// heldMessage is the room's current snapshot of message id; nil when the
// view lacks it.
func (m *Shell) heldMessage(ref roomRef, id store.LogID) *store.Message {
	if r := m.heldRow(ref, id); r != nil {
		return &r.Msg
	}
	return nil
}

// deleteNow is `y` (B2, B4): the checks again, in order, then the delete
// of base after the message's failed saves are discarded.
func (m *Shell) deleteNow(ref roomRef, base store.Message, you writer) tea.Cmd {
	i := ref.srv
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing deleted")
	}
	s := &m.servers[i]
	if cur := m.heldMessage(ref, base.ID); cur != nil {
		if cur.Deleted {
			return m.say("already deleted", stWarn)
		}
		base = *cur
	}
	switch {
	case !m.sameWriter(ref, you) || m.youIn(ref) != you.view:
		// Stricter than sameWriter: a view that only caught up with a new
		// user_id refuses too. Logged records keep the old one (§3.3.3), so
		// the message is no longer yours to `d` (deleteRefusal).
		return m.say("nothing sent: you are signed in as another account now", stPlain)
	case !s.has("edit"):
		return m.say("this server doesn't allow deleting", stWarn)
	case m.refused(s, gaDeleteSave):
		// Signed out (a rejected token keeps the session), ended or not
		// connected: the gate table's row for a write (gate.go).
		return m.sayErr(s.name().String() + " is not signed in: nothing deleted")
	}
	// B2: a failed save of the message goes first; a failed move too
	// (M3.5a4), or the delete would wait behind it.
	for _, e := range m.saveEntries(i, base.ID, client.SaveEdit, client.SaveDelete, client.SaveMove) {
		if e.State != client.Failed {
			continue
		}
		if _, ok := m.discardPost(i, e.Key); ok {
			m.dropOut(i, e.Key)
		}
	}
	joins := m.peeking(ref)
	var key uint64
	var err error
	switch {
	case joins && m.deleteJoin != nil:
		key, err = m.deleteJoin(i, base)
	case joins && s.session != nil:
		key, err = s.session.DeleteMessageJoining(base)
	case m.deleteSave != nil:
		key, err = m.deleteSave(i, base)
	default:
		key, err = s.session.DeleteMessage(base)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not deleted: " + err.Error())
	}
	if s.saveBases == nil {
		s.saveBases = map[uint64]store.Message{}
	}
	if joins {
		m.noteJoinName(i, base.RoomID)
		m.noteAgreed(i, key, base.RoomID)
	}
	s.saveBases[key] = base // its text, if the room's view lacks the message (B7)
	return nil
}

// deleteBody is the text of delete key's message, as its bottom row draws
// it (B7): decoded from its base once and kept beside it, not on every
// build of the rows (a record may be as large as the read limit). An
// empty message when the base is not known.
func (m *Shell) deleteBody(i int, key uint64) *proto.Message {
	s := &m.servers[i]
	if pm, ok := s.saveBodies[key]; ok {
		return pm
	}
	b, ok := s.saveBases[key]
	if !ok {
		return &proto.Message{}
	}
	pm := &proto.Message{}
	_ = proto.Unmarshal(b.Raw, pm) // best effort: the fields it holds
	if s.saveBodies == nil {
		s.saveBodies = map[uint64]*proto.Message{}
	}
	s.saveBodies[key] = pm
	return pm
}

// retryBlocked reports whether a retry of entry e of server i would also send
// again a failed delete, move or reaction made as another user than you
// now. RetrySend sends every failed entry of a queue again, as you (a retry
// of a held entry acts on its queue's head), and a delete can't be taken back
// (B4's re-check refuses the same at `y`); a reaction would go out as yours
// (M3.6a2, B7). No failed or held row of that queue offers a retry until that
// entry is discarded.
// In a room open to read a move or a command ahead of e blocks it too: it
// would act on that one, which is not sent without joining (M3.10k1, B15;
// M3.10k2, B14). An edit that holds nothing is retried alone, and nothing
// blocks it.
func (m *Shell) retryBlocked(i int, e client.OutboxEntry) bool {
	if e.HoldsNothing {
		return false
	}
	return m.otherBlocks(i, e) || m.aheadBlocks(i, e)
}

// aheadBlocks is retryBlocked's move or command ahead of e in a room open
// to read.
func (m *Shell) aheadBlocks(i int, e client.OutboxEntry) bool {
	if e.State != client.Failed && !e.Held {
		return false
	}
	q := entryRoom(e)
	if !m.peeking(roomRef{i, q}) {
		return false
	}
	for _, d := range m.servers[i].outbox {
		if d.Key == e.Key {
			break
		}
		if !joinable(d) && entryRoom(d) == q {
			return true
		}
	}
	return false
}

// otherBlocks is retryBlocked's failed delete, move or reaction of e's
// queue that was made as another user.
func (m *Shell) otherBlocks(i int, e client.OutboxEntry) bool {
	if e.State != client.Failed && !e.Held {
		return false
	}
	s := &m.servers[i]
	q := entryRoom(e)
	for _, d := range s.outbox {
		never := d.React != nil || d.Save != nil && (d.Save.Kind == client.SaveDelete || d.Save.Kind == client.SaveMove)
		if never && d.State == client.Failed &&
			d.Failure != nil && d.Failure.Cause == client.OtherUser && d.Failure.MadeAs != s.youID &&
			entryRoom(d) == q {
			return true
		}
	}
	return false
}

// doing is what the row of save e of server i says is being done.
func (m *Shell) doing(i int, e client.OutboxEntry) string {
	switch e.Save.Kind {
	case client.SaveDelete:
		return "deleting"
	case client.SaveMove:
		return "moving to " + m.moveName(i, e) // M3.5a4, B6
	}
	return "saving"
}

// deleteRowOf is the row of a delete, entry e of server i (B5-B7), as
// saveRowOf gives an edit's: its words, style and the keys it offers. It
// never offers `e`: a delete has no text to edit. A move's row (M3.5a4,
// B6-B8) is the same with its own words.
func (m *Shell) deleteRowOf(i int, e client.OutboxEntry, now time.Time, o outRow) outRow {
	g := m.glyphs()
	s := &m.servers[i]
	waiting := e.RetryAt.After(now)
	// B7: at the room's bottom it draws the message's text. Set whether or
	// not the view holds the message, so that a row kept by syncOut's stamp
	// has it when the message leaves the view; outItems draws it only at
	// the bottom.
	o.body = m.deleteBody(i, e.Key)
	switch {
	case e.State == client.Failed:
		o.st, o.attention = stFailed, true
		o.words = m.failWords(e)
		cause := client.FailCause(0)
		if f := e.Failure; f != nil {
			cause = f.Cause
		}
		// Made as another user than you now, or in the queue of one: a
		// retry would delete that user's message as you (retryBlocked), so
		// `d` discard only.
		other := m.retryBlocked(i, e)
		move := e.Save.Kind == client.SaveMove
		if move && cause == client.Changed {
			// M3.5a4, B7: a move changes meanwhile only into a tombstone
			// (N171).
			o.words = "failed: deleted meanwhile"
		}
		if cause == client.JoinRefused {
			o.words = m.saveFailWords(i, e) // M3.10k2, B11
		}
		switch {
		case cause == client.NoEdit || cause == client.Unavailable || other || move && cause == client.Changed:
			o.offer(g.sep, discardKey)
			// M4.1e4, B9: the queue's refusal is for now, but for a
			// delete or move itself made as another user.
			own := cause == client.OtherUser && e.Failure.MadeAs != s.youID
			o.blocked = other && !own && cause != client.NoEdit && cause != client.Unavailable &&
				!(move && cause == client.Changed)
		default:
			o.retry = true
			if waiting {
				o.offer(g.sep, discardKey, rowKey{"R", m.untilWords(e.RetryAt, now)})
			} else {
				o.offer(g.sep, retryKey, discardKey)
			}
		}
	case e.Joining:
		o.words = "joining " + m.joinedName(i, entryRoom(e)).String() + g.ell // M3.10k2, B13
		o.offer(g.sep, discardKey)
	case waiting:
		o.words, o.st = "rate limited"+g.dash+"sending again "+m.untilWords(e.RetryAt, now), stWarn
		o.offer(g.sep, discardKey)
	case e.Held:
		o.words = m.doing(i, e) + ": " + o.waits
		o.offer(g.sep, discardKey)
	case e.Stalled:
		// M4.2a8, B10: the status bar says nothing of a cleanup.
		o.words, o.st, o.retry, o.attention = m.doing(i, e)+": no reply yet", stWarn, true, !e.Save.Cleanup
		o.offer(g.sep, retryKey, discardKey)
	default:
		o.words = m.doing(i, e) + g.ell
		if e.State == client.Queued && s.state != client.Live && s.state != client.Listing {
			o.words += " (offline)"
		}
		o.offer(g.sep, discardKey)
	}
	if held, _ := m.saveMsg(i, e); !held {
		// B7: at the room's bottom, d discard is its only key, whatever
		// its words.
		o.retry, o.blocked = false, false
		o.offer(g.sep, discardKey)
	}
	return o
}
