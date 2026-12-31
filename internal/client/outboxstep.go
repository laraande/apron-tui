package client

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// outboxDueMsg: an outbox mark or a retry_after wait is due. gen is the
// arming it belongs to (loop.obGen).
type outboxDueMsg struct{ gen uint64 }

// outboxStep runs after each step of the loop: it notes the marks that
// passed, writes the heads that can go, arms the timer for the next mark,
// and reports a change.
func (l *loop) outboxStep() {
	ob := &l.s.ob
	now := time.Now()
	waiting := false
	ob.mu.Lock()
	for _, e := range ob.entries {
		if e.state != Sending {
			continue
		}
		if !e.noReply && now.Sub(e.written) >= NoReplyAfter {
			e.noReply, ob.dirty = true, true
		}
		if !e.stalled && now.Sub(e.written) >= StalledAfter {
			e.stalled, ob.dirty = true, true
		}
		// F8 (fix-stalled-command-no-row): a frame or pong since the
		// write says the server was heard since then (docs/DESIGN.md
		// §5.2 step 3) and has not answered; with none, the link may
		// have died silently, and the entry waits for the dead-link
		// check, to be sent again with its id within ResendWindow of
		// the write (§1.2, N4).
		if e.stalled && !e.heard {
			ob.waitHeard.Store(true)
			if l.lastHeard().After(e.heardAt) {
				e.heard, ob.dirty = true, true
			} else {
				waiting = true
			}
		}
	}
	for _, e := range ob.entries {
		if !e.retryAt.IsZero() && !e.retryAt.After(now) {
			e.retryAt, ob.dirty = time.Time{}, true // the wait is over
		}
	}
	if l.joinsDue(now) {
		waiting = true
	}
	l.idleJoins()
	if !waiting {
		ob.waitHeard.Store(false)
	}
	todo := l.writable(now)
	joins := l.joinSends
	l.joinSends = nil
	forget := ob.forget
	ob.forget = nil
	ob.mu.Unlock()
	for _, id := range forget {
		l.forgetRequest(id)
	}
	for _, room := range joins {
		l.sendJoin(room)
	}
	for _, e := range todo {
		l.write(e)
	}
	l.armOutbox(now)
	l.s.emitOutbox(l, l.emit)
}

// An outcome is what step found for a queue's head; writable applies it.
type outcomeKind uint8

const (
	// proceed: inside the step only: this step found nothing, the next one
	// looks at the entry.
	outProceed outcomeKind = iota
	// skip: the queue waits.
	outSkip
	// done: the entry is removed, after its holdsEnd (nothing sent,
	// nothing reported but what the write says); the next entry is its
	// queue's head.
	outDone
	// fail: the entry fails with cause, and with maybe set if maybe.
	outFail
	// endUnwritten: never written to a server without its capability: the
	// entry ends as an error result (endWithout; tooOld says which words).
	outEndUnwritten
	// again: the entry was made an unconfirmed one (a stalled save's
	// rewrite on a newer snapshot): the same queue is looked at again.
	outAgain
	// send: the entry is written now.
	outSend
	// join: room_join is sent for its room.
	outJoin
	// noRooms: its join can't be sent on this server.
	outNoRooms
)

type outcome struct {
	kind   outcomeKind
	cause  FailCause
	maybe  bool
	tooOld bool
	limit  error // FileRefused's
	place  int   // FileRefused's file
}

func failure(cause FailCause, maybe bool) outcome {
	return outcome{kind: outFail, cause: cause, maybe: maybe}
}

// writable returns the entries to write now: each queue's head, when the
// connection is live and the room is ready, and a stalled head that a retry
// asked to write again. A write that sets state is checked first
// (docs/DESIGN.md §5.4): one that already holds is done, one changed
// meanwhile fails, and a queued one is built from the current state. It
// only applies what step finds for each head. ob.mu held.
func (l *loop) writable(now time.Time) []*entry {
	if l.state != Live {
		return nil
	}
	ob := &l.s.ob
	var todo []*entry
	seen := map[string]bool{}
	for i := 0; i < len(ob.entries); i++ {
		e := ob.entries[i]
		q := e.queue()
		if e.free() {
			continue // no queue's head (F4)
		}
		if seen[q] {
			continue
		}
		seen[q] = true
		o := l.step(e, now)
		if o.kind == outFail && e.cleanup() {
			// M4.2a8, B10: a cleanup that can't go is removed, and never
			// fails: nothing is said and nothing waits behind it.
			o.kind = outDone
			if e.state == Sending {
				ob.forget = append(ob.forget, e.reqID)
			}
		}
		switch o.kind {
		case outSend:
			todo = append(todo, e)
		case outJoin:
			j := ob.join(q)
			j.reqID, j.sent, j.until = cmp.Or(j.again, proto.NewRequestID()), now, time.Time{}
			j.again, j.joined = "", false
			l.joinSends = append(l.joinSends, q)
			ob.dirty = true
		case outNoRooms:
			ob.joinRefused(q, &proto.Error{Message: ErrNoRooms}, time.Time{})
			i-- // the queue's head is another now
			seen[q] = false
		case outFail:
			e.state, e.fail = Failed, &Failure{Cause: o.cause, Limit: o.limit, Place: o.place}
			e.maybe = e.maybe || o.maybe
			ob.dirty = true
			switch {
			case e.dropsNow():
				ob.end(e)
				ob.entries = slices.Delete(ob.entries, i, i+1)
				i-- // the entry behind it is its queue's head now
				seen[q] = false
			case e.free():
				seen[q] = false
			}
		case outDone, outEndUnwritten:
			if o.kind == outDone {
				ob.holdsEnd(e)
			} else {
				ob.endWithout(e, o.tooOld)
			}
			ob.entries = slices.Delete(ob.entries, i, i+1)
			ob.dirty = true
			i-- // the entry behind it is its queue's head now
			seen[q] = false
		case outAgain:
			i--
			seen[q] = false
		}
	}
	return todo
}

// step is docs/DESIGN.md §5.4 for the head e of its queue, in named steps.
// A step may change what only the step reads (held, late, built,
// builtFrom, outdated), and what writing e needs: stepRebuild's new id (reqID,
// prevIDs, §1.2), which the replies match on. The entry's failure and
// removal are writable's; its state too, but for stepRewrite, which makes a
// stalled save unconfirmed again (outAgain), and on the N146 failure sets
// pending and reports the stalled send's end.
func (l *loop) step(e *entry, now time.Time) outcome {
	switch e.state {
	case Queued, Unconfirmed:
		for _, s := range queuedSteps {
			if o := s(l, e, now); o.kind != outProceed {
				return o
			}
		}
	case Sending:
		return l.stepRewrite(e)
	}
	return outcome{kind: outSkip}
}

// queuedSteps are the steps of a queued or unconfirmed head, in §5.4's
// order.
var queuedSteps = [...]func(*loop, *entry, time.Time) outcome{
	(*loop).stepReady, (*loop).stepCapability, (*loop).stepJoin, (*loop).stepCleanup, (*loop).stepSetsState, (*loop).stepHold,
	(*loop).stepCheck, (*loop).stepExpire, (*loop).stepRebuild, (*loop).stepBuild,
}

// stepReady: no retry_after wait runs, the room is ready, and so is the
// room a save's message is in now, and it is made as the user signed in
// now. A wait for one of the two rooms while the other's recovery failed
// counts for the 60 s as stepHold's does.
func (l *loop) stepReady(e *entry, now time.Time) outcome {
	if e.retryAt.After(now) || e.user != l.s.ob.user {
		return outcome{kind: outSkip}
	}
	if room, _ := stateRoomOf(e, l.st); !l.ready(e.queue()) || !l.ready(room) {
		if l.behindDrop(e) {
			e.held = e.state == Unconfirmed
		}
		return outcome{kind: outSkip}
	}
	return outcome{}
}

// behindDrop reports an entry whose state the store may hold as it was
// before the drop: the recovery of its queue's room failed, or that of the
// room its message is in now (N143).
func (l *loop) behindDrop(e *entry) bool {
	room, _ := stateRoomOf(e, l.st)
	return l.writePhase(e.queue()) == PhaseFailed || l.writePhase(room) == PhaseFailed
}

// writePhase is the room's phase for its writes: a room open to read is not
// joined, so they go as a direct room's, a join of it too (slice M3.10h B8;
// found by the code review).
func (l *loop) writePhase(room string) Phase {
	if t := l.tracked(room); t != nil && t.readOnly {
		return PhaseDirect
	}
	return l.phase(room)
}

// stepCapability (N146): never written to a connection without the
// capability (§4 names only the fallback: no commands; one default room,
// which no join or leave names).
func (l *loop) stepCapability(e *entry, _ time.Time) outcome {
	if len(e.files) > 0 {
		return l.stepFile(e)
	}
	if !l.lacks(e) {
		return outcome{}
	}
	if w, ok := opt[lossyWrite](e.w); ok {
		return w.lost(l, e)
	}
	if e.pending || !e.written.IsZero() {
		// Written on an earlier connection with no answer: it may have run,
		// so it fails as an entry that says so (N4), and the user decides.
		// Also one whose first write is still pending on this connection:
		// it may be answered, so it is not ended as never written.
		return failure(e.noCapability(), true)
	}
	// Never written: it ends as an error result (slice M3.1b2, B8;
	// M3.1d1); the entry behind it is the head now.
	return outcome{kind: outEndUnwritten, tooOld: l.tooOld(e) && l.server.HasCapability(e.capability())}
}

// stepFile is what a post with files is looked at for before each write of
// it, ahead of the join of one that joins first, so that nobody joins a room
// for a post that then fails (slice M4.2a2, B5 and B6). It fails as an entry
// that stays, also when never written. The limits are not looked at for one
// with a write under its current id that got no answer and may have run: it
// goes with its id, so that the result it may already have comes (§1.2).
func (l *loop) stepFile(e *entry) outcome {
	ran := len(e.noAnswer) > 0
	if l.lacks(e) {
		return failure(NoUploads, ran) // N146
	}
	if slices.Contains(e.noAnswer, e.reqID) {
		return outcome{}
	}
	// M4.2b2, B3: every file, and the first that does not fit fails the post.
	for i, f := range e.post.Files {
		if err := l.uploadLimits.Check(f.Type, f.Size); err != nil {
			o := failure(FileRefused, ran) // N106
			o.limit, o.place = err, i
			return o
		}
	}
	return outcome{}
}

// stepSetsState: a post and a creating write are written as they are; only
// a write that sets state goes through the steps below.
func (l *loop) stepSetsState(e *entry, _ time.Time) outcome {
	if !e.intent() {
		return outcome{kind: outSend}
	}
	return outcome{}
}

// stepHold (N143): a join or leave is no exception to hold: its check
// reads only the sidebar rows, no history (M3.1d1, B1); nor are the room
// writes' (M3.2a1, B4): a change's reads the room's record, an add or
// remove's nothing. Another write's check would read the state from before
// the drop, also when only the room its message moved to failed. It waits,
// and holds its queue, until a recovery completes. An unconfirmed one that
// waits past the 60 s expires then, unless its check finds it done or
// changed (N4; found by the re-check of the fixes).
func (l *loop) stepHold(e *entry, _ time.Time) outcome {
	if !readsNoHistory(e.w) && l.behindDrop(e) {
		e.held = e.state == Unconfirmed
		return outcome{kind: outSkip}
	}
	return outcome{}
}

// stepCheck is steps 1 and 2 of §5.4. Step 1: done; nothing sent, nothing
// reported (V-P-6) but what the write says (holdsEnd). The entry behind it
// is its queue's head now.
func (l *loop) stepCheck(e *entry, now time.Time) outcome {
	if e.held && e.elapsed(now) > ResendWindow {
		e.late = true
	}
	switch e.w.check(l.st) {
	case holds:
		return outcome{kind: outDone}
	case unavailable:
		// B5: not sent, never built from the base.
		return failure(Unavailable, e.ran())
	case behind:
		// N179: not sent.
		return failure(SetBehind, e.ran())
	case changed:
		// Step 2: not sent (again). Written before, it may have been
		// applied before the change.
		if countsRuns(e.w) {
			return failure(Changed, e.ran())
		}
		return failure(Changed, !e.written.IsZero())
	}
	return outcome{}
}

// stepExpire is step 3's 60 s rule (N4), which the sign-in left to the
// check: neither done nor changed, and too late to send again.
func (l *loop) stepExpire(e *entry, _ time.Time) outcome {
	if !e.late {
		return outcome{}
	}
	e.late = false
	return failure(Expired, true)
}

// stepRebuild: a save written and not confirmed, whose message has a newer
// snapshot than the one it was built from: its old params would undo that
// change (§4.4: a save replaces every client field), so N141's kept params
// do not hold for it. Built again, it is a new operation (§1.2): a new id.
// Applied before, its check above found it done (found by the code and spec
// reviews).
func (l *loop) stepRebuild(e *entry, _ time.Time) outcome {
	if e.built != nil && latestOf(e.w, l.st) > e.builtFrom {
		e.prevIDs = append(e.prevIDs, e.reqID)
		e.reqID = proto.NewRequestID()
		e.built = nil
	}
	return outcome{}
}

// stepBuild is step 3, once per id: N141: kept across a retry_after wait.
// Built from the current state under this id. Written again with the same
// id (unconfirmed, after a retry_after) it goes unchanged (§1.2); a retry
// of a failed one gives it a new id and builds it again.
func (l *loop) stepBuild(e *entry, _ time.Time) outcome {
	if e.built == nil {
		e.built = e.w.build(l.st)
		e.builtFrom, e.outdated = latestOf(e.w, l.st), false
		if _, err := proto.EncodeRequest(e.reqID, e.w.method(), e.built); err != nil {
			// P-m8: too large to write; the user decides. Its params go, so
			// that it is built and measured again before any write (found
			// by the second code review).
			e.built = nil
			return failure(TooLarge, false)
		}
	}
	return outcome{kind: outSend}
}

// stepRewrite is a stalled head that a retry asked to write again (the §5.4
// table's sending row), unchecked.
func (l *loop) stepRewrite(e *entry) outcome {
	// Never as another user than it was made as (§1.2): a retry just
	// before an identity change does not count.
	if !e.rewrite || e.user != l.s.ob.user {
		return outcome{kind: outSkip}
	}
	if l.lacks(e) {
		// N146: a retry of a stalled command, join, leave, room write or save
		// (B6), after a server frame dropped its capability (§3.1 replaces
		// the last): not written again. It was written, so it may have run
		// (N4). A save sets no pending call: its late answer ends it as any
		// other write's does.
		_, e.pending = e.w.(endingWrite)
		e.sendEnded()
		return failure(e.noCapability(), true)
	}
	room, moving := stateRoomOf(e, l.st)
	if e.built != nil && (e.outdated || latestOf(e.w, l.st) > e.builtFrom) {
		if moving && (!l.ready(e.queue()) || !l.ready(room) || l.behindDrop(e)) {
			// A save could not be checked now: its queue's room or its
			// message's has yet to recover. It stays written, so that an
			// error reply still ends it (replyError drops one for an
			// unconfirmed entry), and is looked at again once both are
			// ready: also when the message is no longer held by then, its
			// room left, so that its old params are never written.
			// The wait counts for the 60 s as stepHold's does.
			e.outdated, e.held = true, e.held || l.behindDrop(e)
			return outcome{kind: outSkip}
		}
		// A retry of a stalled save whose message has a newer snapshot than
		// the one it was built from: its old params would undo that change
		// (§4.4), so it is no rewrite. Taken as an unconfirmed write, it is
		// checked, and built again under a new id, as one is above (found
		// by the second code review).
		e.state, e.rewrite, e.noReply, e.stalled, e.heard = Unconfirmed, false, false, false, false
		return outcome{kind: outAgain}
	}
	return outcome{kind: outSend}
}

// ran reports an entry with a write that may have run: one not answered
// retry_after, which did not run (N113).
func (e *entry) ran() bool { return e.writes > e.notRun }

// capability is the capability e's write is never written without (§4;
// N146): command for a command, rooms for a join, leave or room write,
// edit for a save (B6), embed:upload for a post with a file; "" for any
// other entry.
func (e *entry) capability() string {
	if len(e.files) > 0 {
		return "embed:upload"
	}
	if w, ok := opt[capableWrite](e.w); ok {
		return w.capability()
	}
	return ""
}

// lacks reports an entry whose capability the connection's server frame
// lacks (N146).
func (l *loop) lacks(e *entry) bool {
	c := e.capability()
	return c != "" && (l.server == nil || !l.server.HasCapability(c)) || l.tooOld(e)
}

// tooOld reports a room change or an add or remove whose connection's
// server frame says an apron below its version (N158, B9; HISTORY.md: v10
// made room_set merge, v7 gave room_join and room_leave a user_id). A
// create is written whatever the version.
func (l *loop) tooOld(e *entry) bool {
	w, ok := opt[versionedWrite](e.w)
	if !ok {
		return false
	}
	min := w.minApron()
	return min > 0 && l.server != nil && l.server.Apron < min
}

// noCapability is the failure of an entry that lacks its capability after
// a write that may have run (N146): NoEdit for a save (B6),
// NoRoomsCapability for a join, leave or room write, NoCommands for a
// command; NoUploads for a post with a file.
func (e *entry) noCapability() FailCause {
	switch e.capability() {
	case "embed:upload":
		return NoUploads
	case "edit":
		return NoEdit
	case "rooms":
		return NoRoomsCapability
	}
	return NoCommands
}

// ended reports e's command, join, leave or room write as ended by err,
// the client's own error for a connection without its capability
// (endWithout): never nil, and never a result, which resultEnd reports.
// ob.mu held.
func (ob *outbox) ended(e *entry, err *proto.Error) {
	if w, ok := e.w.(endingWrite); ok {
		w.errorEnd(ob, e, err)
	}
}

// holdsEnd ends e, whose check found it done, as its write says. ob.mu
// held.
func (ob *outbox) holdsEnd(e *entry) {
	if w, ok := opt[holdingWrite](e.w); ok {
		w.holdsEnd(ob, e)
	}
}

// endWithout ends e, never written, with the client's own error for a
// server without its capability (N146).
func (ob *outbox) endWithout(e *entry, tooOld bool) {
	msg := ErrNoCommands
	switch {
	case tooOld:
		msg = ErrOldServer
	case e.capability() == "rooms":
		msg = ErrNoRooms
	}
	ob.ended(e, &proto.Error{Message: msg})
}

// ready reports a room whose posts may be written: one that is not
// tracked or is open to read (writePhase), or whose recovery completed or
// failed. A queued post waits for
// the recovery so that it follows what the room missed; an unconfirmed
// one, so that the recovered room may show whether it went through
// (docs/DESIGN.md §5.4). A failed recovery does not hold posts: the 60 s
// rule already bounds a resend (agreed for M2.3b1). A write that sets
// state waits there all the same, and the posts behind it (writable,
// N143). A post without room_id needs only a live connection.
func (l *loop) ready(room string) bool {
	switch l.writePhase(room) {
	case PhaseDirect, PhaseLive, PhaseFailed:
		return true
	}
	return false
}

// write writes one entry. The lock is not held during the write.
func (l *loop) write(e *entry) {
	ob := &l.s.ob
	ob.mu.Lock()
	if ob.find(e.key) != e {
		// Discarded after it was picked, while another post was being
		// written (found by the re-check of the review fixes).
		ob.mu.Unlock()
		return
	}
	prev, id, method, params := e.state, e.reqID, e.method(), any(e.params)
	if e.w != nil {
		params = e.built
	}
	e.state, e.rewrite = Sending, false
	e.sent(id) // before the write: it may be discarded meanwhile
	ob.mu.Unlock()

	_, err := l.request(id, method, params)

	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.dirty = true
	switch {
	case err == nil:
		now := time.Now()
		e.written, e.writtenWall, e.heardAt = now, now.Round(0), l.lastHeard()
		e.writes++
		e.joinDue = false
		e.noReply, e.stalled, e.heard, e.retryAt, e.rewrite, e.late, e.held, e.pending = false, false, false, time.Time{}, false, false, false, false
	case errors.Is(err, proto.ErrClosed):
		// Never written: it is as it was, and goes on the next connection.
		e.answered(id)
		e.state = prev
		if e.intent() && e.written.IsZero() {
			// No server saw this id: built again from the state then
			// (§5.4 step 3).
			e.built = nil
		}
		if prev == Sending {
			e.state = Unconfirmed // a rewrite of a post written before
		}
	default:
		// The write failed part way, or timed out: the server may have
		// read it. The connection is going (wire.errWrite).
		l.s.log.Debug("outbox write failed", "method", method, "err", err.Error())
		now := time.Now()
		e.state, e.written, e.writtenWall = Unconfirmed, now, now.Round(0)
		e.writes++
		e.joinDue = false
	}
}

// armOutbox arms the timer for the next mark: NoReplyAfter, StalledAfter,
// or the end of a retry_after wait or of a write's wait for its room's row
// (rowBy). now is the time the step decided with: a wait that ended since,
// while it wrote, is due at once. The step after that has a later now, for
// which the wait is over, so it is not armed again.
func (l *loop) armOutbox(now time.Time) {
	ob := &l.s.ob
	var next time.Time
	note := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	ob.mu.Lock()
	for _, e := range ob.entries {
		switch {
		case e.state == Sending && !e.noReply:
			note(e.written.Add(NoReplyAfter))
		case e.state == Sending && !e.stalled:
			note(e.written.Add(StalledAfter))
		case (e.state == Queued || e.state == Unconfirmed) && e.retryAt.After(now):
			// Unconfirmed: failed as another user's in the wait, and back.
			note(e.retryAt)
		}
	}
	if l.state == Live {
		for _, e := range ob.entries {
			if due := l.rowBy(e); due.After(now) {
				note(due)
			}
		}
	}
	for _, j := range ob.joins {
		if due := j.sent.Add(StalledAfter); j.reqID != "" && due.After(now) {
			note(due)
		}
	}
	ob.mu.Unlock()
	if l.obDue != nil && next.Equal(l.obAt) {
		return // armed for it already
	}
	if l.obDue != nil {
		l.obDue.Stop()
		l.obDue = nil
	}
	l.obGen++
	l.obAt = next
	if next.IsZero() {
		return
	}
	h, gen := handler{ch: l.msgs, done: l.ctx.Done()}, l.obGen
	l.obDue = time.AfterFunc(max(time.Until(next), 0), func() { h.post(outboxDueMsg{gen}) })
}

// outboxDue takes a due message: only the latest arming's ends the timer.
func (l *loop) outboxDue(m outboxDueMsg) {
	if m.gen == l.obGen {
		l.obDue, l.obAt = nil, time.Time{}
	}
}
