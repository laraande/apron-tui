package client

import "time"

// outboxLost runs when the connection ended: what was written and not
// answered becomes unconfirmed (docs/DESIGN.md §5.5).
func (s *Session) outboxLost() {
	ob := &s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.lostJoins()
	for _, e := range ob.entries {
		e.pending = false // the call went with the connection
		if e.connEnded() {
			ob.dirty = true
		}
		if e.state == Sending {
			e.state = Unconfirmed
			e.sendEnded()
			ob.dirty = true
		}
	}
}

// outboxSignedIn runs at each sign-in as user (docs/DESIGN.md §5.4): an
// entry made before the first sign-in takes it; one made as another user
// fails, as does an unconfirmed one written more than ResendWindow ago
// (N4). The rest are written once their rooms are ready.
func (l *loop) outboxSignedIn(user string) {
	ob := &l.s.ob
	now := time.Now()
	ob.mu.Lock()
	defer ob.mu.Unlock()
	if ob.user != user {
		ob.dropJoins()
	}
	ob.user = user
	var back []*entry
	for _, e := range ob.entries {
		free := e.free()
		switch {
		case e.user == "":
			e.user = user // agreed for M2.3b1: it was never written
		case e.user != user:
			ob.otherUser(e, false)
		case ob.back(e) && e.state == Queued:
			// Back, never written: it goes once its room is ready. Back and
			// unconfirmed falls through to the 60 s rule below.
		case e.state == Unconfirmed && e.elapsed(now) > ResendWindow:
			// N4: the server may have forgotten the id by now.
			ob.expire(e)
		}
		if free && e.state != Failed {
			back = append(back, e)
		}
	}
	ob.toEnd(back) // F4
	ob.dropFailed()
}

// elapsed is the time since e was written, by the monotonic clock or the
// wall clock, whichever is longer: the monotonic one stops while the
// machine sleeps, and an hour asleep must not read as 5 s (N4; found by
// the spec review).
func (e *entry) elapsed(now time.Time) time.Duration {
	return max(now.Sub(e.written), now.Round(0).Sub(e.writtenWall))
}

// outboxIdentity is step 2 of docs/DESIGN.md §5.7: the connection acts as
// user from now on, and every entry of another identity fails. same: the
// same account under a new user_id (§3.3.3 old; N114). A post in flight
// waits for its answer (found by the code review): failed now, a retry
// could post it a second time as the new user.
func (l *loop) outboxIdentity(user string, same bool) {
	ob := &l.s.ob
	ob.mu.Lock()
	defer ob.mu.Unlock()
	if ob.user != user {
		ob.dropJoins()
		if l.st != nil {
			clear(l.st.joinAnsweredRooms)
		}
	}
	ob.user = user
	now := time.Now()
	var back []*entry
	for _, e := range ob.entries {
		free := e.free()
		switch {
		case e.user != user && e.state == Sending:
			// It waits for its answer (above); no rewrite as the new user.
			e.rewrite, e.sameAccount = false, same
		case e.user != user:
			ob.otherUser(e, same)
		case e.user == user && ob.back(e) && e.state == Unconfirmed && e.elapsed(now) > ResendWindow:
			ob.expire(e) // N4
		}
		if free && e.state != Failed {
			back = append(back, e)
		}
	}
	ob.toEnd(back) // F4
	ob.dropFailed()
}

// expire applies the 60 s rule (N4) to an unconfirmed entry written too
// long ago: it fails as Expired. A write that sets state is only marked:
// the rule is step 3 of docs/DESIGN.md §5.4, after the check, which runs
// once its room is ready (writable), so that one already done is not shown
// as failed. ob.mu held.
func (ob *outbox) expire(e *entry) {
	if e.intent() {
		e.late = true
		return
	}
	e.state, e.fail, e.maybe = Failed, &Failure{Cause: Expired}, true
	ob.dirty = true
}

// back returns an entry failed as another user's to where it was, now that
// its user is signed in again (agreed in the M2.3b1 spec review): queued
// when it was never written, else unconfirmed, for the 60 s rule to
// decide. An entry that had failed for its own user is failed again with
// that failure (and its maybe), and stays failed until a retry. It reports
// whether the entry is back in the queue (queued or unconfirmed), not
// whether it changed: a restored failure reports false. ob.mu held.
func (ob *outbox) back(e *entry) bool {
	if e.state != Failed || e.fail == nil || e.fail.Cause != OtherUser {
		return false
	}
	if e.own != nil {
		e.fail, e.maybe = e.own, e.ownMaybe
		e.own, e.ownMaybe, ob.dirty = nil, false, true
		return false
	}
	e.state, e.fail, ob.dirty = Queued, nil, true
	if !e.written.IsZero() {
		e.state = Unconfirmed
	}
	return true
}

// otherUser fails e as made by another user than ob.user. It may have been
// posted when it was written since it was last queued and one of its writes
// may have run: one answered retry_after did not (N113). ran alone is not
// enough: a post's counts outlive a retry, written does not. ob.mu held.
func (ob *outbox) otherUser(e *entry, same bool) {
	if e.fail != nil && e.fail.Cause == OtherUser && e.fail.Now == ob.user {
		return
	}
	if e.state == Failed && e.fail != nil && e.fail.Cause != OtherUser {
		e.own, e.ownMaybe = e.fail, e.maybe
	}
	e.state, e.fail = Failed, &Failure{Cause: OtherUser, MadeAs: e.user, Now: ob.user, SameAccount: same}
	e.maybe = e.maybe || !e.written.IsZero() && e.ran()
	// A retry_after wait is kept: if its user comes back, it still holds
	// (found by the re-check of the review fixes).
	e.sendEnded()
	ob.dirty = true
}

// sendEnded clears what describes a write in flight, when a Sending entry
// ends (answered, failed, lost, or another user's).
func (e *entry) sendEnded() {
	e.noReply, e.stalled, e.heard, e.rewrite = false, false, false, false
}
