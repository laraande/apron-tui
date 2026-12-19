package client

import (
	"slices"

	"github.com/laraande/apron-tui/internal/store"
)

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
	// row and older name a page load's row, to tell its failure from
	// another row's.
	row   store.LogID
	older bool
}

// noteLate keeps the timed-out request id as a suspect. Past MaxLate the
// oldest is forgotten (F6).
func (l *loop) noteLate(id, room string, sent int, load bool, row store.LogID, older bool) {
	if l.late == nil {
		l.late = map[string]lateReq{}
	}
	if _, ok := l.late[id]; !ok {
		l.lateIDs = append(l.lateIDs, id)
	}
	l.late[id] = lateReq{room, sent, load, row, older}
	for len(l.lateIDs) > MaxLate {
		old := l.lateIDs[0]
		l.lateIDs = l.lateIDs[1:]
		delete(l.late, old)
		l.forgetRequest(old)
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
	l.forgetRequest(id)
}

// dropLateOf forgets the room's suspects: its recoveries' and, with loads,
// its page loads', when the room is untracked, reset or left, or the
// account changed (they are no longer a suspect: the request was
// forgotten for another reason than its timeout).
func (l *loop) dropLateOf(room string, recoveries, loads bool) {
	l.dropLateIf(room, func(r lateReq) bool { return r.load && loads || !r.load && recoveries })
}

// dropLateIf forgets the room's suspects that match.
func (l *loop) dropLateIf(room string, match func(lateReq) bool) {
	if len(l.lateIDs) == 0 {
		return // the common case, for each of many tracked rooms
	}
	var drop []string
	for _, id := range l.lateIDs {
		if r := l.late[id]; r.room == room && match(r) {
			drop = append(drop, id)
		}
	}
	for _, id := range drop {
		l.dropLate(id)
	}
}

// forgetRequests forgets what the rooms' requests of the previous identity
// left: the recoveries' requests that timed out (N13) are no suspect for
// the new one, and with loads (another account) the page loads, their
// failures and step 7 go (B3). authResult and changeIdentity both call it.
func (l *loop) forgetRequests(loads bool) {
	for id, t := range l.st.tracks {
		if loads {
			l.st.dropLoad(l, id, t)
		}
		l.dropLateOf(id, true, false)
	}
}

// halveLate runs at a close on an oversized frame: every timed-out request
// still a suspect halves its room's limit by the one rule (halveAfter), as
// if it were pending. At MinPageLimit a recovery's marks the room too
// large and reports it once, as halve does (reportFailed); a page load's
// sets loadTooLarge and fails the load as holdLoads does: the room's held
// load that timed out, or its failure still showing "no reply" (N13).
func (l *loop) halveLate() {
	for _, id := range slices.Clone(l.lateIDs) {
		r := l.late[id]
		t := l.st.tracks[r.room]
		if t == nil || !l.halveAfter(r.room, r.sent) {
			continue
		}
		if r.load {
			t.loadTooLarge = true
			switch p := t.load; {
			case p != nil && p.held() && p.row == r.row && p.older == r.older:
				// Held while its room was not live: sent again at the next
				// connection, it could close every one.
				l.failLoad(t, p, PageLoad{Reason: TooLargeReason})
			case t.loadFail != nil && t.loadFail.Row == r.row && t.loadFail.Older == r.older:
				t.loadFail.Reason = TooLargeReason
			}
			continue
		}
		if t.tooLarge {
			continue // reported by the pending request's halve
		}
		t.tooLarge = true
		l.reportFailed(r.room, t, RoomRecovery{RoomID: r.room, Phase: PhaseFailed, Reason: TooLargeReason, NoRetry: true})
	}
}
