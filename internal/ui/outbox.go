package ui

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The outbox's rows (docs/DESIGN.md §5.4; slice M2.3b2, the agreed options
// of docs/mockups/m2.3b2-outbox.html): each post that waits is a row at
// the bottom of its room, after the last message, in the order sent. Its
// header has your name and, where a message has its time, the state's
// words (decision 1A); its text is behind a gutter of its own, ┆ (ASCII
// .) while it waits and ✗ (ASCII !) once it failed. A waiting row is dim;
// a failed one has its words in red and its text at full strength. In
// selection mode Enter retries it or opens its menu (rowmenu.go), d discards
// and e edits it, and the status bar lists what the selected row offers
// (decision 2B). A post that got its result while the store lacks its
// message stays as a sent row until the message arrives (decision 5A, N115).
// The rows are not stored and do not count as unread.

// postBase puts the outbox's rows after every other item of a room: past
// the failure notice at lastKey, whose n counts the client's notices.
const postBase = 1 << 40

// stateSub is where the subs of the state rows after a message start
// (pane.go's viewItems), so that a save's row, sub 1 plus its key, comes
// right under its message, before them (M3.5a2, B10).
const stateSub = 1 << 30

// outRow is an outbox row of a pane: a post that waits, or one that was
// posted and whose message the room lacks (sent).
type outRow struct {
	e    client.OutboxEntry
	sent bool
	// id is a sent row's message_id, and room where that message is now,
	// for the link to it (M3.10b).
	id   store.LogID
	room string
	// words are the header's, in style st; keys are what the row offers
	// ("" for none), which a save's words name.
	words string
	st    style
	keys  string
	// rowKeys are the keys of keys, for what the row offers (offers.go).
	rowKeys []rowKey
	// What a retry, d and e do on it; attention: failed, or no reply for 30 s
	// (the input's `↑ retry or discard`).
	retry, discard, edit, attention bool
	// blocked: a retry is refused for the row's queue only, so it stays in the
	// menu and choosing it says why (M4.1e4, B9).
	blocked bool
	// under: a save's row drawn as one dim row under its message (M3.5a2,
	// B10), the view holding the message; a save whose message the view
	// lacks is drawn as an unsent post's row (B12).
	under bool
	// reply is what the post replies to (M3.4a1, B9), nil for none and
	// for a command.
	reply *replyDraft
	// files are the files a post carries, in order (M4.2a4, B16; M4.2b3, B8).
	files []client.PostFile
	// body is what the row draws as its text, when entryMessage's is not:
	// a delete's at the room's bottom draws the message's own (M3.5a3,
	// B7).
	body *proto.Message
	// waits are a held row's words, `waiting for …` ("" for one not held);
	// above: they are `the message above`.
	waits string
	above bool
}

// sentNote is a post that was posted while its room lacked the message
// (N115): its row stays until the message is in the room's view.
type sentNote struct {
	key  itemKey
	at   time.Time
	id   store.LogID
	room string // the room the message is in now (outMessage)
	text string
	form string // the post's format, as it was sent
	// reply is what it replied to (M3.4a1, B9); nil for none.
	reply *replyDraft
	// files are the message's files, in order (M4.2a4, B16; M4.2b3, B8).
	files []client.PostFile
}

// postFile is the first file of a post, nil for none. A post may hold several
// (M4.2b5); `e` opens each again from uploadNote.paths (editAttached).
func postFile(p client.Post) *client.PostFile {
	if len(p.Files) == 0 {
		return nil
	}
	return &p.Files[0]
}

// maxSent bounds the sent rows a room keeps.
const maxSent = 50

// outboxEvent applies server i's outbox: its entries are the rows, and a
// confirmed post whose message the store lacked becomes a sent row
// (N115).
func (m *Shell) outboxEvent(i int, ev client.OutboxChanged) tea.Cmd {
	s := &m.servers[i]
	prev := s.outbox
	s.outbox, s.due = ev.Entries, ev.Due
	unsaid := len(m.unsaid)
	m.uploadEvent(i, ev) // M4.2a4, B18, B19
	s.agreedSeen(ev)
	s.noteNeedy(m.clock())
	for _, e := range ev.Ended {
		m.refusedAction(i, e) // before their bases and names are pruned
	}
	moved := m.movesDone(i, prev, ev.Ended) // as above
	for k := range s.discarded {
		if !slices.ContainsFunc(s.outbox, func(e client.OutboxEntry) bool { return e.Key == k }) {
			delete(s.discarded, k)
		}
	}
	m.pruneSaveBases(i, prev)
	maps.DeleteFunc(s.homes, func(id store.LogID, _ string) bool { return !m.aboutMine(i, id) })
	cmds := m.commandsFailed(i, prev)
	cmds = append(cmds, m.movedStart(moved))
	for _, d := range ev.Commands {
		cmds = append(cmds, m.commandDone(i, d))
	}
	for _, d := range ev.Names {
		cmds = append(cmds, m.nameDone(i, d))
	}
	for _, d := range ev.Memberships {
		cmds = append(cmds, m.membershipDone(i, d))
	}
	for _, d := range ev.Members {
		cmds = append(cmds, m.memberDone(i, d))
	}
	for _, d := range ev.RoomSets {
		cmds = append(cmds, m.roomSetDone(i, d))
	}
	for _, f := range ev.JoinsFailed {
		cmds = append(cmds, m.joinWriteFailed(i, f))
	}
	m.joinOutbox(i, ev.Memberships, ev.RoomSets)
	for _, c := range ev.Confirmed {
		id, err := proto.ParseLogID(c.MessageID)
		if c.Held || err != nil || (c.User != "" && c.User != s.youID) {
			// A late answer for a user signed out since: that user's
			// message, not one to show as this user's.
			continue
		}
		ref := roomRef{i, c.Post.RoomID}
		if m.viewRoom(ref) == nil {
			// N117: a post to no room (the server's default) or to a room
			// gone since has no pane whose view would clear the row.
			continue
		}
		p := m.paneOf(ref)
		m.seq++
		// Keyed by its message_id: the row sorts where the message will.
		p.sent = append(p.sent, sentNote{key: itemKey{id, m.seq, 0}, at: m.clock(), id: id, room: ref.id, text: c.Post.Text, form: c.Post.Format,
			reply: m.entryReply(i, client.OutboxEntry{Key: c.Key, Post: c.Post}), files: c.Post.Files})
		if len(p.sent) > maxSent {
			p.sent = p.sent[1:]
		}
		p.dirty = true
	}
	m.pruneReplies(i) // after the sent rows took their copies
	if c := m.confirm; c != nil && c.quit {
		// Ctrl+C's question says the counts as they are now; with nothing
		// left unsent and no write running it has nothing to ask.
		if n, _, _, _ := m.unsent(); n == 0 && m.uploading() == 0 {
			// M4.2a7, B13: the question doesn't go without a word.
			for k := unsaid; k < len(m.unsaid); k++ {
				m.unsaid[k].forced = true
			}
			return tea.Batch(append(cmds, m.answer(false))...)
		}
		c.question, c.short = m.quitQuestion()
	}
	return tea.Batch(cmds...) // Update asks for outTick
}

// outTickMsg redraws the rows that count down a retry_after wait, or say how
// much of a file is sent.
type outTickMsg struct{}

// outTick asks for a redraw in a second while a post of the current room
// waits out a retry_after (its row counts down), or a write of it runs or waits
// (M4.2a6, B11); nil otherwise, or while one is asked for already.
func (m *Shell) outTick() tea.Cmd {
	if m.outTicking {
		return nil
	}
	now := m.clock()
	waits := slices.ContainsFunc(m.postsAt(m.cur), func(e client.OutboxEntry) bool { return e.RetryAt.After(now) })
	if !waits && len(m.writesIn(m.cur)) == 0 {
		return nil
	}
	m.outTicking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return outTickMsg{} })
}

// unsent counts the posts in the outboxes of every server, failed ones
// too: the status bar's `3 unsent`, and what Ctrl+C asks about.
func (m *Shell) unsent() (n, failed, written int, noReply bool) {
	for _, s := range m.servers {
		for _, e := range s.outbox {
			if isCleanup(e) {
				continue // M4.2a8, B10
			}
			n++
			switch e.State {
			case client.Failed:
				failed++
			case client.Sending, client.Unconfirmed:
				// Written with no answer: it may still be posted.
				written++
			}
			noReply = noReply || e.NoReply
		}
	}
	return n, failed, written, noReply
}

// countLine is the status bar's count (decision 3A): `3 unsent · 1
// failed`, failed in red, and `no reply` while a post has waited 6 s for
// its answer (V-UX-12); nil for none. Failed counts the failed uploads' rows
// too, which unsent does not (M4.2a7, B14).
func (m *Shell) countLine() line {
	n, failed, _, noReply := m.unsent()
	failed += len(m.failed)
	sep := glyph(m.glyphs().sep, stFaint)
	var l line
	add := func(s seg) {
		if len(l) > 0 {
			l = append(l, sep)
		}
		l = append(l, s)
	}
	if n > 0 {
		add(glyph(fmt.Sprint(n)+" unsent", stPlain))
	}
	if failed > 0 {
		add(glyph(fmt.Sprint(failed)+" failed", stFailed))
	}
	if noReply {
		add(glyph("no reply", stWarn))
	}
	return l
}

// firstRoom is server i's first room in the sidebar.
func (m *Shell) firstRoom(i int) (roomRef, bool) {
	for _, r := range m.order {
		if r.ref.srv == i && !r.open {
			return r.ref, true
		}
	}
	return roomRef{}, false
}

// postRoom is the pane a post of server i to room shows in: the room's;
// for a room that is gone, or a post without a room, the server's first
// room (a server without rooms has the one it learned); with none, the
// server's own placeholder pane.
func (m *Shell) postRoom(i int, room string) roomRef {
	if r := (roomRef{i, room}); m.viewRoom(r) != nil {
		return r
	}
	if r, ok := m.firstRoom(i); ok {
		return r
	}
	return roomRef{i, ""}
}

// isCommandEntry reports an entry that is a command (slice M3.1b2).
func isCommandEntry(e client.OutboxEntry) bool { return e.Method == proto.MethodCommand }

// entryRoom is the room an entry is for: a post's or a command's.
func entryRoom(e client.OutboxEntry) string {
	if e.Save != nil {
		return e.Save.From // the queue the save waits in (M3.5a2, B12)
	}
	if e.React != nil {
		return e.React.Room // the queue the reaction waits in (M3.6a2, B8)
	}
	if isLeaveEntry(e) || isJoinEntry(e) || isRoomSetEntry(e) || isMemberEntry(e) {
		return e.Room
	}
	if isCommandEntry(e) {
		return e.Command.RoomID
	}
	return e.Post.RoomID
}

// aboutID is the message a save or a reaction is about; 0 for another
// entry.
func aboutID(e client.OutboxEntry) store.LogID {
	switch {
	case e.Save != nil:
		return e.Save.Message
	case e.React != nil:
		return e.React.Message
	}
	return 0
}

// aboutMine reports whether message id of server i has a save or a reaction
// of yours in the outbox, a save the outbox has not shown yet, or an edit
// that is open, here or in another room's draft.
func (m *Shell) aboutMine(i int, id store.LogID) bool {
	s := &m.servers[i]
	if slices.ContainsFunc(s.outbox, func(e client.OutboxEntry) bool { return aboutID(e) == id }) {
		return true
	}
	for _, b := range s.saveBases {
		if b.ID == id {
			return true
		}
	}
	if m.edit != nil && m.draftAt.srv == i && m.edit.base.ID == id {
		return true
	}
	for ref, d := range m.drafts {
		if ref.srv == i && d.edit != nil && d.edit.base.ID == id {
			return true
		}
	}
	return false
}

// outMessage keeps the room that a message of server i with a row of yours
// is in now (a sent row's in its note, another's in homes): the session
// reports each snapshot that wins, live or from the history of a reconnect.
// With no such row left it drops the room in homes: that one is old now.
func (m *Shell) outMessage(i int, ev client.MessageApplied) {
	id, err := proto.ParseLogID(ev.Message.MessageID)
	if err != nil {
		return // a notice
	}
	for ref, p := range m.panes {
		for k := range p.sent {
			if n := &p.sent[k]; ref.srv == i && n.id == id {
				n.room, p.dirty = ev.Message.RoomID, true
			}
		}
	}
	s := &m.servers[i]
	if !m.aboutMine(i, id) {
		delete(s.homes, id)
		return
	}
	if s.homes == nil {
		s.homes = map[store.LogID]string{}
	}
	s.homes[id] = ev.Message.RoomID
}

// messageRoom is the room the message of e, a save or a reaction of server
// i, is in: where it went since (homes), else where it was when you made e.
func (m *Shell) messageRoom(i int, e client.OutboxEntry) string {
	if room, ok := m.servers[i].homes[aboutID(e)]; ok {
		return room
	}
	return entryRoom(e)
}

// entryMessage is what an entry's row draws as its text: a post as
// markdown as it will be posted, a command's line as typed.
func entryMessage(e client.OutboxEntry) proto.Message {
	if e.React != nil {
		return postMessage("", "plain") // a reaction has no text (M3.6a2)
	}
	if e.Save != nil {
		return postMessage(e.Save.Text, "markdown") // a save's, as an edit sets it (B12)
	}
	if isCommandEntry(e) {
		return postMessage(e.Command.Text, "plain")
	}
	return postMessage(e.Post.Text, e.Post.Format)
}

// postsAt are the outbox entries that show in ref's pane, in the order
// sent. A command with no room has no row (B9), nor has a name write
// (slice M3.1b3, B1), a leave (slice M3.1d2, B3), a join (M3.1d3, B7), or
// a room_set, add or remove (M3.2a2, B10), but a new thread that waits. Nor
// has one that closedWaiting reports.
func (m *Shell) postsAt(ref roomRef) []client.OutboxEntry {
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return nil
	}
	var out []client.OutboxEntry
	for _, e := range m.servers[ref.srv].outbox {
		if m.rowIn(ref, e) {
			out = append(out, e)
		}
	}
	return out
}

// rowIn reports that entry e of ref's server has a row in ref's pane: see
// postsAt. A new thread has one once noteWaiting gave it.
func (m *Shell) rowIn(ref roomRef, e client.OutboxEntry) bool {
	if isNickEntry(e) || isLeaveEntry(e) || isJoinEntry(e) || isMemberEntry(e) || isCommandEntry(e) && e.Command.RoomID == "" {
		return false
	}
	if isRoomSetEntry(e) && !(isThreadEntry(e) && m.servers[ref.srv].cmds[e.Key].rowed) {
		return false
	}
	return m.postRoom(ref.srv, m.rowRoom(ref.srv, e)) == ref && !m.closedWaiting(ref.srv, e)
}

// noteNeedy records each command that failed, or had no reply for 30 s: it
// needs you, and from then on has a row wherever postRoom puts it, so that a
// retry does not take the row away from under the selection. And each new
// thread that waits (noteWaiting); it runs at each outbox event and at each
// change of the server's state.
func (s *server) noteNeedy(now time.Time) {
	for _, e := range s.outbox {
		s.noteWaiting(e, now)
		if n, ok := s.cmds[e.Key]; ok && (e.State == client.Failed || e.Stalled) {
			n.needed = true
			s.cmds[e.Key] = n
		}
	}
}

// rowRoom is the room whose pane has the row of e, of server i (postRoom says
// which has it once that room is gone): the room e is for, but for a new
// thread made under a room neither joined nor open to read, the room it was
// typed in.
func (m *Shell) rowRoom(i int, e client.OutboxEntry) string {
	room := entryRoom(e)
	if n := m.servers[i].cmds[e.Key]; isThreadEntry(e) && n.from != "" && m.viewRoom(roomRef{i, room}) == nil {
		return n.from
	}
	return room
}

// closedWaiting reports e, of server i, a command sent from a room open to
// read that is closed now (not joined either) and that has never needed you:
// no other room shows it, where it would read as typed there. So too a new
// thread typed in such a room, whether or not it needs you: it ends by itself.
func (m *Shell) closedWaiting(i int, e client.OutboxEntry) bool {
	// M3.10k1, B12: a write that joins first shows in its own room alone.
	if e.Joins && m.viewRoom(roomRef{i, entryRoom(e)}) == nil {
		return true
	}
	n := m.servers[i].cmds[e.Key]
	return (!n.needed || isThreadEntry(e)) && m.openRoomClosed(i, n, m.rowRoom(i, e))
}

// openRoomClosed reports that the command n notes, of server i to room, was
// sent from a room open to read that is closed now and not joined.
func (m *Shell) openRoomClosed(i int, n cmdNote, room string) bool {
	return n.open && m.viewRoom(roomRef{i, room}) == nil
}

// bottomPostsAt are postsAt's entries whose rows are at the room's bottom,
// where Up reaches them first: all but the saves and reactions
// drawn under their messages (M3.5a2, B10, B12; M3.6a2, B6).
func (m *Shell) bottomPostsAt(ref roomRef) []client.OutboxEntry {
	var out []client.OutboxEntry
	for _, e := range m.postsAt(ref) {
		if !m.underMessage(ref.srv, e) {
			out = append(out, e)
		}
	}
	return out
}

// underMessage reports a save or a reaction of server i drawn under its
// message (M3.5a2, B10; M3.6a2, B6).
func (m *Shell) underMessage(i int, e client.OutboxEntry) bool {
	if e.Save != nil {
		held, _ := m.saveMsg(i, e)
		return held
	}
	return e.React != nil && m.reactHeld(i, e)
}

// syncOut gives ref's pane its outbox rows as of now, and marks it to be
// built again when what they draw changed: their state, their words
// (a wait counts down), their keys, or whether a retry is offered or refused
// for now, which no word or key of the row need say (M4.1e4, B9).
func (m *Shell) syncOut(ref roomRef, p *paneData) {
	now := m.clock()
	var outs []outRow
	var b strings.Builder
	for _, e := range m.postsAt(ref) {
		o := m.outRowOf(ref.srv, e, now)
		outs = append(outs, o)
		fmt.Fprintf(&b, "%d\x00%s\x00%d\x00%s\x00%t %t\n", e.Key, o.words, o.st, o.keys, o.retry, o.blocked)
	}
	if stamp := b.String(); stamp != p.outStamp {
		p.outs, p.outStamp, p.dirty = outs, stamp, true
	}
}

// rowKey is a key an unsent row offers: the key, and what it does there.
// The key is given apart from the words, so that a key is never
// read out of the words (M4.1a1, B1).
type rowKey struct{ key, does string }

// The keys an unsent row offers. "R" only names the retry: no key is bound to
// it, and Enter and the menu run it (M4.1e4; M4.1e3, B8). Its `send as @you`
// and `in 5 s` are made where they are offered.
var (
	retryKey      = rowKey{"R", "retry"}
	retryAboveKey = rowKey{"R", "retry the one above"}
	retryWaitKey  = rowKey{"R", "retry the one it waits for"}
	discardKey    = rowKey{"d", "discard"}
	editKeyName   = rowKey{"e", "edit"}
	editAgainKey  = rowKey{"e", "edit again"}
)

// offer makes keys the row's: o.keys as `R retry · d discard` (R as above),
// sep between them.
func (o *outRow) offer(sep string, keys ...rowKey) {
	o.keys, o.rowKeys = "", nil
	o.alsoOffer(sep, keys...)
}

// alsoOffer adds keys after those the row offers already.
func (o *outRow) alsoOffer(sep string, keys ...rowKey) {
	o.rowKeys = append(o.rowKeys, keys...)
	for _, k := range keys {
		if o.keys != "" {
			o.keys += sep
		}
		o.keys += k.key + " " + k.does
	}
}

// outRowOf is entry e's row of server i at now: the words of DESIGN §5.4,
// and the keys the mockup's smaller choices give each state.
func (m *Shell) outRowOf(i int, e client.OutboxEntry, now time.Time) outRow {
	o := m.entryRow(i, e, now)
	if isThreadEntry(e) {
		m.threadRow(&o)
	}
	// M3.10k1, B15; M3.10k2, B14: a move or a command left in a room open to
	// read offers only d.
	if !joinable(e) && m.peeking(m.postRoom(i, entryRoom(e))) {
		o.retry, o.edit, o.blocked = false, false, false
		o.offer(m.glyphs().sep, discardKey)
	}
	return o
}

// holderRetry is the key that retries what a held row waits for.
func (o *outRow) holderRetry() rowKey {
	if o.above {
		return retryAboveKey
	}
	return retryWaitKey
}

// joinable reports an entry a retry can send in a room not joined, joining
// first: no move and no command.
func joinable(e client.OutboxEntry) bool {
	return !isCommandEntry(e) && (e.Save == nil || e.Save.Kind != client.SaveMove)
}

// entryRow is outRowOf but for where the row is.
func (m *Shell) entryRow(i int, e client.OutboxEntry, now time.Time) outRow {
	g := m.glyphs()
	s := &m.servers[i]
	// A held entry with no holder reads as one not held.
	d, held := m.holderOf(i, e)
	e.Held = held
	o := outRow{e: e, st: stFaint, discard: true}
	if held {
		o.waits, o.above = m.waitsFor(i, d, e)
	}
	if e.Save != nil {
		return m.saveRowOf(i, e, now, o)
	}
	if e.React != nil {
		return m.reactRowOf(i, e, now, o) // M3.6a2, B6-B8
	}
	if !isCommandEntry(e) {
		o.reply = m.entryReply(i, e) // B9: a post's row quotes its target, a command's none
		o.files = e.Post.Files       // M4.2a4, B16
	}
	waiting := e.RetryAt.After(now)
	switch {
	case e.State == client.Failed:
		o.words, o.st = m.failWords(e), stFailed
		if f := e.Failure; f != nil && f.Cause == client.JoinRefused {
			o.words = "could not join " + m.joinedName(i, entryRoom(e)).String() + ": " + m.joinWhy(f.Err) // B10
		}
		o.retry, o.edit, o.attention = true, true, true
		r, other := retryKey, false
		if f := e.Failure; f != nil && f.Cause == client.OtherUser && s.youID != "" && f.MadeAs != s.youID {
			// §1.2: a new operation, as the user signed in now; a wait
			// for the old user's retry_after does not apply to it.
			r, other = rowKey{"R", "send as @" + sanitize.Ident(s.youID).String()}, true
		}
		switch {
		case m.retryBlocked(i, e):
			o.retry, o.blocked = false, true
			o.offer(g.sep, discardKey, editKeyName)
		case waiting && !other:
			// N113: a retry waits out the third retry_after's delay.
			o.offer(g.sep, discardKey, editKeyName, rowKey{"R", m.untilWords(e.RetryAt, now)})
		default:
			o.offer(g.sep, r, discardKey, editKeyName)
		}
	case e.Joining:
		// M3.10k1, B14.
		o.words = "joining " + m.joinedName(i, entryRoom(e)).String() + g.ell
		o.offer(g.sep, discardKey)
	case waiting:
		// N113: the row of DESIGN §5.4; a retry is not offered meanwhile.
		o.words, o.st, o.edit = "rate limited"+g.dash+"sending again "+m.untilWords(e.RetryAt, now), stWarn, true
		o.offer(g.sep, discardKey, editKeyName)
	case e.Held:
		// V-UX-7: a retry acts on the head of the queue.
		o.words, o.retry, o.edit = o.waits, true, true
		o.offer(g.sep, o.holderRetry(), discardKey, editKeyName)
		if m.retryBlocked(i, e) {
			o.retry, o.blocked = false, true
			o.offer(g.sep, discardKey, editKeyName)
		}
	case e.State == client.Queued:
		o.words, o.edit = "queued", true
		if s.state != client.Live && s.state != client.Listing {
			o.words = "queued (offline)"
		}
		if e.MayBePosted {
			// N4: sent again after a failure that may have posted it.
			o.words += g.dash + "it may have " + m.did(e) + " already"
		}
		o.offer(g.sep, discardKey, editKeyName)
	case e.Stalled:
		o.words, o.st, o.retry, o.attention = "no reply yet", stWarn, true, true
		o.offer(g.sep, retryKey, discardKey)
	default:
		// Sending or unconfirmed: written, no answer yet. e is not offered:
		// it may still be posted (d first).
		o.words = "sending" + g.ell
		if isThreadEntry(e) {
			o.words = "creating" + g.ell
		}
		o.offer(g.sep, discardKey)
	}
	return o
}

// failWords say why a post failed, for its row (the mockup's smaller
// choices). The server's message is server text (serverText); a code
// this client does not know is given as a number (item 30).
func (m *Shell) failWords(e client.OutboxEntry) string {
	f := e.Failure
	if f == nil {
		return "failed"
	}
	written := !e.Written.IsZero()
	switch f.Cause {
	case client.TooLarge:
		return "failed: too large for the server"
	case client.RateLimited:
		return "failed: rate limited three times in a row"
	case client.Expired:
		// N4: written, and the next sign-in came too late to send it
		// again safely.
		return "may not have been sent: no answer before the connection dropped"
	case client.InvalidReply:
		return "may not have been sent: the server's answer was not understood"
	case client.Changed:
		return "failed: changed meanwhile"
	case client.NoUploads:
		// M4.2a4, B17 (N146).
		w := "failed: this server doesn't take files now"
		if e.MayBePosted {
			w += "; it may have " + m.did(e) + " already"
		}
		return w
	case client.FileRefused:
		// M4.2a4, B17 (N106).
		// M4.2b3, B9: of several files, the first that does not fit is named.
		name := ""
		if files := e.Post.Files; len(files) > 1 && f.Place >= 0 && f.Place < len(files) {
			name = m.cutCells(uploadName(files[f.Place].Name), maxNameCells) + ": "
		}
		w := "failed: " + name + "the server doesn't take this type of file now"
		var large *proto.UploadTooLargeError
		if errors.As(f.Limit, &large) {
			w = "failed: " + name + "too large for the server now, at most " + fileSize(large.Max, true)
		}
		if e.MayBePosted {
			w += "; it may have " + m.did(e) + " already"
		}
		return w
	case client.Unavailable:
		// M3.5a2, B11: the session no longer holds the message.
		return "failed: the message is no longer loaded"
	case client.NoEdit:
		// M3.5a2, B11: the server's frame lacks edit now; written on an
		// earlier connection, it may have been saved.
		w := "failed: this server doesn't allow editing now"
		if e.Save != nil && e.Save.Kind == client.SaveDelete {
			w = "failed: this server doesn't allow deleting now" // M3.5a3, B6
		}
		if e.Save != nil && e.Save.Kind == client.SaveMove {
			w = "failed: this server doesn't allow moving now" // M3.5a4, B7
		}
		if e.MayBePosted {
			w += "; it may have " + m.did(e) + " already"
		}
		return w
	case client.SetCut:
		// M3.6a2, B7.
		return "can't react: this message has more reactions than the client keeps"
	case client.SetBehind:
		// N179: written before, it may have been applied.
		w := reactBehind
		if e.MayBePosted {
			w += "; it may have " + m.did(e) + " already"
		}
		return w
	case client.NoReactions:
		// M3.6a2, B7: written on an earlier connection, it may have been
		// applied.
		w := "failed: this server doesn't allow reactions now"
		if e.MayBePosted {
			w += "; it may have " + m.did(e) + " already"
		}
		return w
	case client.NoCommands:
		// B8: written on an earlier connection, which may have run it.
		return "failed: this server has no commands now; it may have " + m.did(e) + " already"
	case client.NoRoomsCapability:
		// N146: a leave written on an earlier connection, which may have
		// run it (slice M3.1d2, B7; found by the second code review).
		return "failed: this server has no rooms now; it may have " + m.did(e) + " already"
	case client.OtherUser:
		// N4, N114: one written under the old user_id may have been
		// posted; one never written was not.
		lead := "failed: "
		if written {
			lead = "may not have been sent: "
		}
		if f.SameAccount {
			return lead + "your account's user id changed"
		}
		return lead + "signed in as another user"
	}
	if f.Err == nil {
		return "failed"
	}
	msg := m.serverText(f.Err.Message)
	if n := f.Err.Name(); n != "" {
		return "failed: " + msg + " (" + n + ")"
	}
	return fmt.Sprintf("failed: %s (error %d)", msg, f.Err.Code)
}

// outItems are p's outbox rows as items: the sent rows where they were
// posted, the waiting ones after everything. A sent row goes once its
// message is in the view.
func (p *paneData) outItems() []item {
	var items []item
	if len(p.sent) > 0 && p.view != nil {
		have := map[store.LogID]bool{}
		for _, r := range p.view.Rows {
			if r.Kind == store.RowMessage {
				have[r.Msg.ID] = true
			}
		}
		p.sent = slices.DeleteFunc(p.sent, func(s sentNote) bool { return have[s.id] })
	}
	for _, s := range p.sent {
		items = append(items, item{key: s.key, at: s.at, out: &outRow{sent: true, id: s.id, room: s.room, st: stFaint, files: s.files}, m: postMessage(s.text, s.form), reply: s.reply})
	}
	for k := range p.outs {
		o := &p.outs[k]
		key := bottomRow(entryAt(o.e.Key))
		o.under = false
		if sv := o.e.Save; sv != nil {
			if _, ok := p.parsed[sv.Message]; ok {
				// M3.5a2, B10: under its message; B12 otherwise.
				o.under = true
				key = underRow(sv.Message, entryAt(o.e.Key))
			}
		}
		if r := o.e.React; r != nil {
			if _, ok := p.parsed[r.Message]; ok {
				// M3.6a2, B6: under its message; B8 otherwise.
				o.under = true
				key = underRow(r.Message, entryAt(o.e.Key))
			}
		}
		msg := entryMessage(o.e)
		if o.body != nil && !o.under {
			msg = *o.body
		}
		items = append(items, item{key: key, at: o.e.Written, out: o, m: msg, reply: o.reply})
	}
	return items
}

// postMessage is a post's text as render draws a message.
func postMessage(text, format string) proto.Message {
	return proto.Message{Body: &proto.Body{Text: proto.Some(text), Format: proto.Some(format)}}
}

// outLines draws an outbox row at width w (decision 1A): the header, your
// name and the state's words where a message has its time; then the text,
// rendered as it will be posted, behind the row's own gutter mark. A sent
// row has the ordinary gutter and its text at full strength.
func (m *Shell) outLines(p *paneData, it *item, w int) []line {
	o := it.out
	g := m.glyphs()
	s := &m.servers[m.cur.srv]
	if o.under {
		// M3.5a2, B10, B11: one row under the message, no header, no text.
		ws := wrapWords(o.words, max(w-2, 1))
		var out []line
		for _, l := range ws {
			out = append(out, line{glyph("  ", stPlain), glyph(l, o.st)})
		}
		return out
	}
	name, by := sanitize.Line("you"), s.youID
	if f := o.e.Failure; f != nil && f.Cause == client.OtherUser && f.MadeAs != "" {
		// Made as the user before: named by its user_id, the only name
		// kept of it.
		name, by = sanitize.Ident(f.MadeAs), f.MadeAs
	} else if s.youID != "" {
		// N86: named and counted as the pane names your delivered rows.
		name = p.authorIn(&proto.User{UserID: s.youID, Name: proto.Some(s.youName)}, w, 0, g.ell)
	}
	nameSt := stFaint
	if o.sent || o.e.State == client.Failed {
		nameSt = authorStyle(by)
	}
	words := o.words
	if o.sent {
		words = "sent" + g.sep + "it shows here when the room reloads"
	}
	ws := wrapFirst(words, max(w-name.Width()-2, 1), max(w-3, 1))
	out := []line{{sp(name, nameSt), glyph("  ", stPlain), glyph(ws[0], o.st)}}
	for _, l := range ws[1:] {
		out = append(out, line{glyph("   ", stPlain), glyph(l, o.st)})
	}
	mark, markSt := g.pend, stFaint
	if o.e.State == client.Failed {
		mark, markSt = g.fail, stFailed
	}
	if o.e.React != nil {
		return out // a reaction has no text to draw (M3.6a2, B8)
	}
	var body []render.Line
	// M4.2a4, B16: a file without a caption has no text to draw, but its
	// reply's quote, the body's first line (M4.2a9, B15).
	switch text, _ := bodyText(it.m.Body); {
	case len(o.files) == 0 || text != "":
		body = m.body(p, it, w)
	case it.reply != nil:
		body = m.body(p, it, w)
		body = body[:min(1, len(body))]
	}
	for _, rl := range body {
		l := fromRender(rl, m.opts.NoColor, p.bodies[it.key].addrs)
		if !o.sent {
			for j, sg := range l {
				switch {
				case sg.gutter:
					t := strings.Replace(sg.text.String(), m.gutterGlyph(), mark, 1)
					l[j] = seg{text: sanitize.Line(t), st: markSt, gutter: true}
				case o.e.State != client.Failed:
					l[j].sgr = sg.sgr.Faint()
				}
			}
		}
		out = append(out, l)
	}
	if len(o.files) > 0 {
		// Behind the row's mark, as the caption; a sent row's behind the
		// ordinary gutter.
		gutter, gst, fst := mark, markSt, stPlain
		if o.sent {
			gutter, gst = m.gutterGlyph(), stFaint
		} else if o.e.State != client.Failed {
			fst = stFaint
		}
		for k := range o.files { // M4.2b3, B8: a line for each
			out = append(out, line{{text: sanitize.Line(gutter + " "), st: gst, gutter: true},
				{text: m.fileRow(&o.files[k], max(w-2, 1)), st: fst}})
		}
	}
	return out
}

// wrapFirst wraps s as wrapWords does: the first line to w1 cells, the
// others to w2. A first word too wide for w1 that fits w2 starts the
// second line whole, leaving the first empty, rather than being broken.
func wrapFirst(s string, w1, w2 int) []string {
	if fs := strings.Fields(s); len(fs) > 0 {
		if n := sanitize.StringWidth(fs[0]); n > max(w1, 1) && n <= max(w2, 1) {
			return append([]string{""}, wrapWords(s, w2)...)
		}
	}
	first := wrapWords(s, w1)
	if len(first) == 1 {
		return first
	}
	rest := strings.TrimSpace(strings.TrimPrefix(strings.Join(strings.Fields(s), " "), first[0]))
	return append([]string{first[0]}, wrapWords(rest, w2)...)
}

// selOut is the selected outbox row in selection mode; nil for none.
func (m *Shell) selOut() *outRow {
	items := m.items()
	if !m.selecting() || !m.pv.hasSel || len(items) == 0 {
		return nil
	}
	it := &items[index(items, m.pv.sel)]
	if it.key != m.pv.sel || it.out == nil || it.out.sent {
		return nil
	}
	return it.out
}

// outRetryable reports whether a post of the current room that needs you
// offers a retry.
func (m *Shell) outRetryable() bool {
	now := m.clock()
	return slices.ContainsFunc(m.bottomPostsAt(m.cur), func(e client.OutboxEntry) bool {
		o := m.outRowOf(m.cur.srv, e, now)
		return o.attention && o.retry
	})
}

// outAttention reports whether a post of the current room needs you:
// failed, or no reply for 30 s (decision 2B's `↑ retry or discard`). A
// save or a reaction drawn under its message is not one Up reaches
// (M3.5a2, M3.6a2).
func (m *Shell) outAttention() bool {
	now := m.clock()
	for _, e := range m.bottomPostsAt(m.cur) {
		if m.outRowOf(m.cur.srv, e, now).attention {
			return true
		}
	}
	return false
}

// retryPost is the retry of a selected outbox row (docs/DESIGN.md §5.4): the
// session retries the room's failed posts, or the head the row waits
// behind, or writes a stalled one again with its id.
func (m *Shell) retryPost(o *outRow) tea.Cmd {
	if !o.retry {
		return nil
	}
	i := m.cur.srv
	// The session ended or signed out: nothing is retried, the row keeps
	// offering the retry and the offer says why (retryRefusal).
	if m.refused(&m.servers[i], gaRetryPost) {
		return nil
	}
	joins := m.reading() // M3.10k1, B15: a retry there joins first
	// M4.1e4, B17: the retry says which user the screen knows, and which
	// failed entries it showed as made as another.
	as, sent := client.RetryFor{User: m.servers[i].youID, Others: m.queueOthers(i, o.e)}, true
	switch {
	case joins && m.retryJoin != nil:
		sent = m.retryJoin(i, o.e.Key, as)
	case joins && m.servers[i].session != nil:
		sent = m.servers[i].session.RetryJoining(o.e.Key, as)
	case m.retrySend != nil:
		sent = m.retrySend(i, o.e.Key, as)
	case m.servers[i].session != nil:
		sent = m.servers[i].session.RetrySend(o.e.Key, as)
	}
	if !sent {
		return m.say("not sent: you are signed in as another account now", stPlain)
	}
	if joins {
		m.noteJoinName(i, entryRoom(o.e))
		// M3.10k3, B3: the failed ones wait again from this press.
		for _, e := range m.servers[i].outbox {
			if e.State == client.Failed && entryRoom(e) == entryRoom(o.e) && joinable(e) {
				m.noteAgreed(i, e.Key, entryRoom(e))
			}
		}
	}
	return nil
}

// discardPost takes a post out of server i's outbox.
func (m *Shell) discardPost(i int, key uint64) (client.OutboxEntry, bool) {
	switch {
	case m.discard != nil:
		return m.discard(i, key)
	case m.servers[i].session != nil:
		return m.servers[i].session.DiscardSend(key)
	}
	return client.OutboxEntry{}, false
}

// mayWords say what may still happen, or may have happened, to entry e, of
// any kind, once d or e ended it: `it may still run` for one written with
// no answer, `it may have run` for one that may have been carried out
// before (N4); "" for one that was not. They say nothing of N145's holds.
func (m *Shell) mayWords(e client.OutboxEntry) string {
	switch {
	case e.State == client.Sending || e.State == client.Unconfirmed:
		return "it may still " + m.do1(e)
	case e.MayBePosted:
		return "it may have " + m.did(e)
	}
	return ""
}

// holdLink is what the end of entry e of server i by d, e or a drop does to
// the link from notices to commands: when e is a command whose answer may
// still come on this connection (OpenWrite), no notice of its room, or with
// no room, is linked until the server answers a later one (commandDone) or
// the connection ends (sessionWaits). Any other leaves a hold as it is
// (N145).
func (m *Shell) holdLink(i int, e client.OutboxEntry) {
	if !isCommandEntry(e) || !e.OpenWrite {
		return
	}
	s, room := &m.servers[i], e.Command.RoomID
	if room == "" {
		s.roomlessHeld = true
		return
	}
	if s.roomHeld == nil {
		s.roomHeld = map[string]uint64{}
	}
	s.roomHeld[room] = max(s.roomHeld[room], e.Key)
}

// dropHolds ends N145's holds of server i: its connection ended, or a new
// session takes its place, and no late answer comes.
func (m *Shell) dropHolds(i int) {
	m.servers[i].roomlessHeld, m.servers[i].roomHeld = false, nil
}

// discardRow is d on an unsent row: the post goes at once, without asking
// (the mockup's smaller choices), and the status bar says so until the next
// key; one written with no answer may still be posted.
func (m *Shell) discardRow(o *outRow) tea.Cmd {
	e, ok := m.discardPost(m.cur.srv, o.e.Key)
	if !ok {
		return nil
	}
	words := "discarded"
	if may := m.mayWords(e); may != "" {
		words += "; " + may
	}
	if isThreadEntry(e) {
		m.joinFailed(m.cur.srv, e.Key) // nothing waits for its room to open
	}
	m.logEnded(m.cur.srv, e, m.glyphs().dash+words)
	m.holdLink(m.cur.srv, e)
	m.dropOut(m.cur.srv, e.Key)
	return m.say(words, stWarn)
}

// editRow is e: the post leaves the outbox and its text goes into the
// input, before the draft there with a line break between, so that
// nothing is lost; the input takes the keys. Not offered on a post that
// was written and has no answer: it may still arrive.
func (m *Shell) editRow(o *outRow) tea.Cmd {
	if !o.edit {
		return nil
	}
	if m.edit != nil || m.slash != nil {
		return m.editBusy() // one edit at a time (M3.5a2)
	}
	if o.e.Save != nil {
		return m.saveAgain(o.e, nil) // M3.5a2, B11, B12
	}
	if postFile(o.e.Post) != nil && !isCommandEntry(o.e) {
		if n := m.uploadNotes[replyCopyKey{m.cur.srv, o.e.Key}]; n != nil && len(n.paths) > 0 {
			return m.editAttached(o, n) // M4.2b1, B20
		}
	}
	// S-M11: text back into the input goes through Block.
	var back []rune
	if isCommandEntry(o.e) {
		back = cleanDraftText(o.e.Command.Text) // as typed (B3)
	} else if f := postFile(o.e.Post); f != nil {
		// M4.2a4, B16: the typed /upload line; of the first file only, as
		// postFile says.
		line := "/upload " + f.Name
		if n := m.uploadNotes[replyCopyKey{m.cur.srv, o.e.Key}]; n != nil {
			line = n.lines[0]
		}
		back = cleanDraftText(line)
	} else {
		// Cleaned first, so that no character it removes hides the /.
		back = []rune(typedPost(string(cleanDraftText(o.e.Post.Text))))
	}
	join := back
	if len(m.draft) > 0 {
		join = append(append(slices.Clip(back), '\n'), m.draft...)
	}
	if len(join) > maxDraft {
		return m.sayErr("no room in the input for it: d discards it")
	}
	e, ok := m.discardPost(m.cur.srv, o.e.Key)
	if !ok {
		return nil
	}
	end, may := "back in the input", m.mayWords(e)
	if may != "" {
		end += "; " + may
	}
	m.logEnded(m.cur.srv, e, m.glyphs().dash+end)
	m.holdLink(m.cur.srv, e)
	m.dropOut(m.cur.srv, e.Key)
	m.restoreDraft(m.with(join))
	m.inTop = 0
	m.setPos(len(back))
	m.replyFromEntry(o.e) // B12: the draft replies to it again
	m.toInput()
	if e.State == client.Sending || e.State == client.Unconfirmed {
		// Written since the row was drawn: the call is forgotten, and the
		// server may still post it.
		return m.say(end+": check the room before sending it again", stWarn)
	}
	if may != "" {
		// N4: the failure left it unknown whether the room has it.
		return m.say(may+": check the room before sending it again", stWarn)
	}
	return nil
}

// logEnded adds the log entry of entry e of server i, when d or e ends it
// (slice M3.1b4, B2): faint, with end after ` — `, and the answer it had
// so far; a post and a name write get none (B3, B4). What comes later for
// its key is ignored: its note is gone with dropOut.
func (m *Shell) logEnded(i int, e client.OutboxEntry, end string) {
	if isCommandEntry(e) {
		m.logCommand(i, m.servers[i].cmds[e.Key], e.Command, end, stFaint)
	}
}

// did and do1 are the words of what may have happened to an entry: a
// post's `been posted` and `post`, a command's `run` (B3), a leave's
// `left` (slice M3.1d2, B7), a join's `joined` (M3.1d3, B9), a create's
// `been created` (M3.2a2, B10), a change's `changed` (M3.2a3, B12), an
// add's `been added` and a remove's `been removed` (M3.2a4, B10), and a
// reaction's the same (M3.6a2, B6).
func (m *Shell) did(e client.OutboxEntry) string {
	if r := e.React; r != nil {
		if len(r.Adds) == 0 && len(r.Removes) > 0 {
			return "been removed" // M3.6a2, B6
		}
		return "been added"
	}
	if e.Save != nil {
		if e.Save.Kind == client.SaveDelete {
			return "deleted" // M3.5a3, B6
		}
		if e.Save.Kind == client.SaveMove {
			return "moved" // M3.5a4, B7
		}
		return "saved" // M3.5a2, B11
	}
	if isCommandEntry(e) {
		return "run"
	}
	if isLeaveEntry(e) {
		return "left"
	}
	if isJoinEntry(e) {
		return "joined"
	}
	if isCreateEntry(e) {
		return "been created"
	}
	if isChangeEntry(e) {
		return "changed" // M3.2a3, B12
	}
	if isMemberEntry(e) {
		// M3.2a4, B10.
		if e.Method == proto.MethodRoomJoin {
			return "been added"
		}
		return "been removed"
	}
	return "been posted"
}

func (m *Shell) do1(e client.OutboxEntry) string {
	if r := e.React; r != nil {
		if len(r.Adds) == 0 && len(r.Removes) > 0 {
			return "be removed" // M3.6a2, B6
		}
		return "be added"
	}
	if e.Save != nil {
		if e.Save.Kind == client.SaveDelete {
			return "be deleted" // M3.5a3, B6
		}
		if e.Save.Kind == client.SaveMove {
			return "be moved" // M3.5a4, B7
		}
		return "be saved" // M3.5a2, B11
	}
	if isCommandEntry(e) {
		return "run"
	}
	if isCreateEntry(e) {
		return "be created"
	}
	return "be posted"
}

// pruneSaveBases drops the bases of server i's saves that left its
// outbox, prev before the outbox's last event. A save's base goes once
// an event lacks its entry and was sent after the save: the entry was
// in prev, or the event holds a later entry (keys only grow), so a save
// the dirty flag merged away between two events goes too. One the
// outbox has not shown yet, under an event sent before the save, stays.
func (m *Shell) pruneSaveBases(i int, prev []client.OutboxEntry) {
	s := &m.servers[i]
	has := func(o []client.OutboxEntry, k uint64) bool {
		return slices.ContainsFunc(o, func(e client.OutboxEntry) bool { return e.Key == k })
	}
	var last uint64
	for _, e := range s.outbox {
		last = max(last, e.Key)
	}
	for k := range s.saveBases {
		if !has(s.outbox, k) && (k < last || has(prev, k)) {
			delete(s.saveBases, k)
		}
	}
	for k := range s.saveBodies {
		if _, ok := s.saveBases[k]; !ok {
			delete(s.saveBodies, k)
		}
	}
	for k := range s.saveMoves {
		if _, ok := s.saveBases[k]; !ok {
			delete(s.saveMoves, k)
		}
	}
}

// dropOut takes an entry out of server i's outbox as the shell holds it,
// until the session's next OutboxChanged says the same.
func (m *Shell) dropOut(i int, key uint64) {
	s := &m.servers[i]
	s.outbox = slices.DeleteFunc(slices.Clone(s.outbox), func(e client.OutboxEntry) bool { return e.Key == key })
	delete(s.cmds, key) // a command's note goes with it
	delete(s.agreed, key)
	delete(s.saveBases, key)
	delete(s.saveBodies, key)
	delete(s.saveMoves, key)
	if s.discarded == nil {
		s.discarded = map[uint64]bool{}
	}
	s.discarded[key] = true
}

// quit is Ctrl+C: with posts in any outbox it asks first (decision 4A), in
// the status bar (option A, agreed 2026-12-09): `quit and drop 2 unsent,
// 1 may still post? y/N`; a second Ctrl+C quits. A question open before it (a
// paste) comes back on no. key drops one just after `Try again`'s question
// closed by itself (M4.2a9, B10).
func (m *Shell) quit() tea.Cmd {
	n, _, _, _ := m.unsent()
	if n == 0 && m.uploading() == 0 || (m.confirm != nil && m.confirm.quit) {
		return m.endNow()
	}
	prev := m.confirm
	q := &confirmState{quit: true,
		yes: m.endNow,
		no: func() tea.Cmd {
			if prev != nil && !prev.dropped {
				m.ask(prev)
			}
			return nil
		}}
	q.question, q.short = m.quitQuestion()
	if prev != nil {
		// The paste that waits stays in the input, so the pane does not
		// move (found in the code review).
		q.paste, q.room, q.pasteOf = prev.paste, prev.room, prev
		q.fromList = prev.fromList
	}
	q.fromList = q.fromList || m.membersOpen()
	if prev != nil && m.top() == modeConfirm {
		m.confirm = q
		return nil
	}
	m.ask(q)
	return nil
}

// quitQuestion is Ctrl+C's question with the count as it is now, and the
// short one, without what may still post, for a narrow status bar.
func (m *Shell) quitQuestion() (question, short string) {
	n, _, written, _ := m.unsent()
	if u := m.uploading(); u > 0 {
		// M4.2a4, B19.
		stop := "stop 1 upload"
		if u > 1 {
			stop = fmt.Sprintf("stop %d uploads", u)
		}
		if n == 0 {
			short = "quit and " + stop + "? y/N"
			return short, short
		}
		short = fmt.Sprintf("quit, drop %d, %s? y/N", n, stop)
		may := ""
		if written > 0 {
			may = fmt.Sprintf(" (%d may still post)", written)
		}
		return fmt.Sprintf("quit, drop %d unsent%s and %s? y/N", n, may, stop), short
	}
	short = fmt.Sprintf("quit and drop %d unsent? y/N", n)
	if written > 0 {
		return fmt.Sprintf("quit and drop %d unsent, %d may still post? y/N", n, written), short
	}
	return short, short
}
