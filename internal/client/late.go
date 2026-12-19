package client

import "slices"

// MaxLate bounds the timed-out room requests kept on a connection (N13,
// docs/DESIGN.md §6.5): a server that never replies cannot grow them.
const MaxLate = 64

// lateReq is a room's history request that timed out on this connection
// and whose reply has not come (N13). It stays a suspect at a close on an
// oversized frame, as a pending one is: a slow link can reach the read
// limit only after ReadTimeout. Not forgotten at the proto layer, so its
// reply reaches loop.reply, which ends the suspicion and drops it.
type lateReq struct {
	room string
	sent int  // the limit it was sent with
	load bool // a page load's; a recovery's otherwise
}

// noteLate keeps the timed-out request id as a suspect. Past MaxLate the
// oldest is forgotten (F6).
func (l *loop) noteLate(id, room string, sent int, load bool) {
	if l.late == nil {
		l.late = map[string]lateReq{}
	}
	if _, ok := l.late[id]; !ok {
		l.lateIDs = append(l.lateIDs, id)
	}
	l.late[id] = lateReq{room, sent, load}
	for len(l.lateIDs) > MaxLate {
		old := l.lateIDs[0]
		l.lateIDs = l.lateIDs[1:]
		delete(l.late, old)
		l.conn.Forget(old)
	}
}

// lateReply ends the suspicion of a timed-out request whose reply came, and
// reports whether id was one. The reply is within the read limit, since it
// arrived; it is dropped.
func (l *loop) lateReply(id string) bool {
	if _, ok := l.late[id]; !ok {
		return false
	}
	l.dropLate(id)
	l.s.log.Debug("late reply to a history request dropped")
	return true
}

// dropLate forgets a suspect, also at the proto layer.
func (l *loop) dropLate(id string) {
	delete(l.late, id)
	l.lateIDs = slices.DeleteFunc(l.lateIDs, func(s string) bool { return s == id })
	l.conn.Forget(id)
}

// dropLateOf forgets the room's suspects: its recoveries' and, with loads,
// its page loads', when the room is untracked, reset or left, or the
// account changed (they are no longer a suspect: the request was
// forgotten for another reason than its timeout).
func (l *loop) dropLateOf(room string, recoveries, loads bool) {
	for _, id := range slices.Clone(l.lateIDs) {
		if r := l.late[id]; r.room == room && (r.load && loads || !r.load && recoveries) {
			l.dropLate(id)
		}
	}
}

// halveLate runs at a close on an oversized frame: every timed-out request
// still a suspect halves its room's limit by the one rule (halveAfter), as
// if it were pending. At MinPageLimit a recovery's marks the room too
// large and reports it once, as halve does; a page load's sets
// loadTooLarge and the load's failure reads TooLargeReason (N13).
func (l *loop) halveLate() {
	for _, id := range slices.Clone(l.lateIDs) {
		r := l.late[id]
		t := l.st.tracks[r.room]
		if t == nil || !l.halveAfter(r.room, r.sent) {
			continue
		}
		if r.load {
			t.loadTooLarge = true
			if t.loadFail != nil {
				t.loadFail.Reason = TooLargeReason
			}
			continue
		}
		if t.tooLarge {
			continue // reported by the pending request's halve
		}
		t.tooLarge, t.failed = true, true
		if l.store != nil {
			l.store.SetFailed(r.room, true)
		}
		l.st.side.recoveryFailed(r.room)
		l.sendRooms()
		l.emit(RoomRecovery{RoomID: r.room, Phase: PhaseFailed, Reason: TooLargeReason, NoRetry: true})
	}
}
