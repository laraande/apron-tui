package client

import "slices"

// What a failure does with its entry (fix-refused-actions-end, F1 to F3). An
// action (a move, a deletion but a cleanup, a reaction) that failed ends
// there; an edit keeps its row and holds nothing; any other write stays and
// holds its queue (docs/DESIGN.md §5.4).

// failEnd is what a write does when it fails.
type failEnd uint8

const (
	// failHolds: it stays failed and holds its queue: a post, a command,
	// and any write without failEndWrite.
	failHolds failEnd = iota
	// failDrops: an action: it ends (F1), unless it may have been done (F2).
	failDrops
	// failFrees: an edit: it stays failed and holds nothing (F3), unless it
	// may have been saved or its join was refused.
	failFrees
)

// failEndWrite is a write whose failure does not just hold its queue.
type failEndWrite interface{ failEnd() failEnd }

func (e *entry) failEnd() failEnd {
	if w, ok := opt[failEndWrite](e.w); ok {
		return w.failEnd()
	}
	return failHolds
}

// endsAction reports a failure with cause that ends an action (F1, F2):
// maybe: a write of it may have run.
func endsAction(cause FailCause, maybe bool) bool {
	switch cause {
	case Rejected, TooLarge, RateLimited:
		return true // they are answers
	case Expired, InvalidReply:
		return false
	}
	return !maybe
}

// dropsNow reports a failed action that ends.
func (e *entry) dropsNow() bool {
	return e.state == Failed && e.failEnd() == failDrops && endsAction(e.fail.Cause, e.maybe)
}

// free reports a failed edit that holds nothing (F3). One failed as another
// user's over a failure of its own is judged by that one.
func (e *entry) free() bool {
	if e.state != Failed || e.failEnd() != failFrees {
		return false
	}
	cause, maybe := e.fail.Cause, e.maybe
	if cause == OtherUser && e.own != nil {
		cause, maybe = e.own.Cause, e.ownMaybe
	}
	return cause != JoinRefused && endsAction(cause, maybe)
}

// end reports the action e, which the caller removes, as ended (F1): the
// next OutboxChanged holds it once. ob.mu held.
func (ob *outbox) end(e *entry) {
	ob.refused = append(ob.refused, e.view(false))
	if e.openWrite() {
		ob.forget = append(ob.forget, e.reqID) // its answer no longer matters
	}
	ob.dirty = true
}

// dropFailed removes the failed entries that never stay: the actions that
// ended (F1), each reported, and the cleanups (B10 of M4.2a8). ob.mu held.
func (ob *outbox) dropFailed() {
	ob.entries = slices.DeleteFunc(ob.entries, func(e *entry) bool {
		if !e.dropsNow() {
			return false
		}
		ob.end(e)
		return true
	})
	ob.dropCleanups()
}

// toEnd puts the entries es at the end of the outbox, in their order: an
// edit that held nothing and is queued again goes behind what was made
// since, so that no two writes of a queue are in flight (F4). ob.mu held.
func (ob *outbox) toEnd(es []*entry) {
	if len(es) == 0 {
		return
	}
	ob.entries = append(slices.DeleteFunc(ob.entries, func(e *entry) bool { return slices.Contains(es, e) }), es...)
}
