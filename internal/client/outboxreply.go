package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// outboxReply takes the reply to an outbox entry; false when id is no
// entry's.
func (l *loop) outboxReply(id string, res jsontext.Value, err error) bool {
	var after func()
	ok := l.outboxReplyLocked(id, res, err, &after)
	if after != nil {
		after() // the events of a result, never sent under the lock
	}
	return ok
}

// outboxReplyLocked is outboxReply under the outbox's lock; after is set
// to what to do once it is released.
func (l *loop) outboxReplyLocked(id string, res jsontext.Value, err error, after *func()) bool {
	ob := &l.s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	i := slices.IndexFunc(ob.entries, func(e *entry) bool { return e.reqID == id })
	prev := i < 0
	if prev {
		i = slices.IndexFunc(ob.entries, func(e *entry) bool { return slices.Contains(e.prevIDs, id) })
	}
	if i < 0 {
		return false
	}
	e := ob.entries[i]
	if pe := (*proto.Error)(nil); errors.As(err, &pe) && e.answered(id) {
		ob.dirty = true // also when the error changes nothing else
	}
	if err == nil {
		if prev && e.state == Sending {
			ob.forget = append(ob.forget, e.reqID) // its answer no longer matters
		}
		if e.ownJoin() && e.user == ob.user {
			l.ownJoined(e.queue())
		}
		if e.w != nil {
			*after = l.writeResult(e, res)
		} else {
			l.postResult(e, res)
		}
		ob.entries = slices.Delete(ob.entries, i, i+1)
	} else if !l.replyError(i, e, prev, err) {
		return true
	} else {
		ob.dropFailed() // F1; M4.2a8, B10
	}
	if e.ownJoin() && e.user == ob.user && !e.retryAt.IsZero() {
		ob.join(e.queue()).until = e.retryAt // the join a write sends waits too
	}
	e.sendEnded()
	ob.dirty = true
	return true
}

// writeResult ends write e with its result: done, as a post below. Its
// result is the write's (endingWrite); the slice that adds the write
// reports what it needs. It returns what to do once the lock is released.
// ob.mu held.
func (l *loop) writeResult(e *entry, res jsontext.Value) func() {
	if w, ok := e.w.(endingWrite); ok {
		return w.resultEnd(l, e, res)
	}
	return nil
}

// postResult ends post e with its result: posted, whatever state the entry
// was in meanwhile (failed by an identity change, say), also under an id a
// retry replaced: its broadcast is the message (§1), if it comes (N115).
// ob.mu held.
func (l *loop) postResult(e *entry, res jsontext.Value) {
	ob := &l.s.ob
	var r struct {
		MessageID string `json:"message_id"`
	}
	_ = proto.Unmarshal(res, &r) // best effort: a body of the wrong shape leaves the id empty
	msgID, perr := proto.ParseLogID(r.MessageID)
	if perr != nil {
		r.MessageID = "" // §2.1: a message_id is a log_id
	}
	done := Confirmed{Key: e.key, Post: e.view(false).Post, MessageID: r.MessageID, Resent: e.writes > 1, User: e.user}
	if perr == nil {
		// Delivered: a snapshot only embedded in a reply is no row of
		// the room (N25), so the post would show nowhere.
		m, ok := l.st.store.Message(msgID)
		done.Held = ok && m.Delivered
	}
	ob.confirmed = append(ob.confirmed, done)
	if len(e.files) > 0 {
		l.startUpload(e, r.MessageID, res) // B7: also in any state, under any id
	}
}

// replyError takes the error err to entry i, e, under the id a retry
// replaced if prev. It reports false when the error changes nothing. ob.mu held.
func (l *loop) replyError(i int, e *entry, prev bool, err error) bool {
	ob := &l.s.ob
	var pe *proto.Error
	w, ending := e.w.(endingWrite)
	switch {
	case ending && (!prev || answersReplaced(e.w)) && e.pending && e.state != Sending && errors.As(err, &pe):
		// N146: the late error of a write that failed as NoCommands or
		// NoRoomsCapability on this connection, failed still or queued
		// again by a retry the loop has not stepped yet: the command, join,
		// leave or room write is done, with its error (B6). A join, leave
		// or room write also under an id a retry replaced: it gets a new id
		// (§5.4), and the pending call is the only one this connection can
		// answer. A retry as another user clears pending (the call was the old
		// user's), so that user's error does not end the new user's entry
		// (found by the second code review and its re-check). A command gets
		// a new id only for another user.
		w.errorEnd(ob, e, pe)
		ob.entries = slices.Delete(ob.entries, i, i+1)
	case prev, e.state != Sending:
		// An error for an id a retry replaced, or for an entry the user or an
		// identity change already dealt with.
		return false
	case errors.Is(err, proto.ErrInvalidReply):
		// Found by the code review: a request written once has no call left
		// to answer it. One written twice may get its other reply (N198).
		e.state, e.fail, e.maybe = Failed, &Failure{Cause: InvalidReply}, true
		if e.user != ob.user {
			// N114: in flight across an identity change, as a refusal is:
			// a retry would send it as the new user, so it says whose it
			// is, and its own failure is kept for when its user is back.
			ob.otherUser(e, e.sameAccount)
		}
	case !errors.As(err, &pe):
		// Lost with the connection: the disconnect marks it.
		return false
	case e.user != ob.user && (pe.Code == proto.CodeRetryAfter || !ending):
		l.refusedAfterIdentityChange(e, pe)
	case pe.Code == proto.CodeRetryAfter:
		retryAfter(e, pe)
	case ending:
		// Any other error ends a command, name write, join or leave, or
		// room write; no failed entry, the UI shows the error. `unsupported`
		// among them, and it is never sent again (N126).
		w.errorEnd(ob, e, pe)
		ob.entries = slices.Delete(ob.entries, i, i+1)
	default:
		e.state, e.fail = Failed, refused(pe)
		e.notExecuted()
	}
	return true
}

// refusedAfterIdentityChange: e was written before an identity change; it
// waited for its answer. A refusal is its own failure, kept for when its
// user is back, so the refused post is not written again with its id
// (found by the code review of fix/failed-post-resent). Which user the
// server ran it as is open (N114): taken as its own user's. A retry_after
// is none: it counts and holds as one before the change (retryAfter, N113),
// for when its user is back. A refusal other than retry_after of a write that ends on
// an error is not this case: it ends as for its own user, so it is not
// written again when its user is back (found by the re-check of
// fix/failed-post-resent). ob.mu held.
func (l *loop) refusedAfterIdentityChange(e *entry, pe *proto.Error) {
	if pe.Code == proto.CodeRetryAfter {
		retryAfter(e, pe)
	} else {
		e.state, e.fail = Failed, refused(pe)
		if e.failEnd() == failDrops {
			return // F2: it ends with its refusal, not as another user's
		}
		e.notExecuted()
	}
	l.s.ob.otherUser(e, e.sameAccount)
}

// retryAfter takes a retry_after answer pe to e as not executed (N113):
// wait, then the same id and params. An earlier write of it with no answer
// may have run: the entry is marked (maybe). Not by ran, which counts a
// write that was refused and sent again by a retry.
func retryAfter(e *entry, pe *proto.Error) {
	e.maybe = e.maybe || e.mayHaveRun()
	over := e.retries.note(MaxRetryAfters)
	e.notRun++
	e.state, e.retryAt = Queued, time.Now().Add(clampedWait(pe))
	e.held = false // not executed, so nothing of it expires (stepRewrite may have set it)
	if over {
		// The third fails it; its delay is kept, and a retry waits it out
		// (agreed for M2.3b1, after the spec review).
		e.state, e.fail = Failed, &Failure{Cause: RateLimited, Err: pe}
	}
}

// notExecuted counts the refused write of an edit as one that did not run,
// as a retry_after's is (N113), so that a later failure of it does not say it
// may have been saved (F3).
func (e *entry) notExecuted() {
	if e.failEnd() == failFrees {
		e.notRun++
	}
}

// refused is the failure of a post the server answered with pe: too large,
// or else rejected.
func refused(pe *proto.Error) *Failure {
	if pe.Code == proto.CodeTooLarge {
		return &Failure{Cause: TooLarge, Err: pe}
	}
	return &Failure{Cause: Rejected, Err: pe}
}

// endsOnError reports a write that any error answer ends, with no failed
// entry: a command, a name write, a join or leave, a room write (an
// endingWrite). Kept only for a test,
// TestN114_RefusedWriteInFlightEndsAcrossIdentityChange: no other code
// calls it, and the replies assert endingWrite.
func endsOnError(w write) bool {
	_, ok := w.(endingWrite)
	return ok
}
