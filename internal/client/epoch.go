package client

import "sync/atomic"

// The log epoch (N3; docs/DESIGN.md §4.5): what tells a Read, a ReadEdited
// or a mark the UI made from drawn messages that the log or the account
// they came from has gone. A room's epoch is the larger of the account's
// epoch and the room's restart epoch, both from one counter that only
// grows, starting at 1: 0 means none and never matches. The counter is the
// process's, not the session's: the UI may still hold the views and Unreads
// of a session before (a sign-in again, a connection made again after one
// ended for good), and a new session's epochs must not meet them (found by
// the code and spec reviews of this fix).
//
// It changes only when a room's log starts over (restartRead: that room's
// restart epoch), when the connection changes to another account
// (resetReads: the account's, so every room's) and with a new session
// (its account epoch is taken anew, epochOf). A settle, a join, a leave
// and rejoin, an eviction, a reconnect as the same user_id, a same-account
// change of user_id (N70) and the loss of history keep it: message ids
// mean the same through them (§2.1: one increasing sequence per server;
// §2.2: a message_id never changes). It travels on Unread and on RoomView,
// the view whose message ids the UI reads from, which may come later than
// the Unread that brings a new epoch.

// epochSeq is the process's counter of log epochs.
var epochSeq atomic.Uint64

// nextEpoch takes a new epoch from the counter.
func (st *sessionState) nextEpoch() uint64 {
	return epochSeq.Add(1)
}

// epochOf is the account's epoch, taken on first use.
func (st *sessionState) epochOf() uint64 {
	if st.acctEpoch == 0 {
		st.acctEpoch = st.nextEpoch()
	}
	return st.acctEpoch
}

// epoch is the room's log epoch.
func (st *sessionState) epoch(room string) uint64 {
	return max(st.epochOf(), st.restarted[room])
}
