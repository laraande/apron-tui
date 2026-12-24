package client

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/laraande/apron-tui/internal/store"
)

// The saved positions (docs/DESIGN.md §6.2; the M2 design review's
// decision 1, D-M1): the session is their one owner. It reads each room's
// saved read cursor where the room's R starts (savedStart, N96), saves
// what a Read reads up to, what a mark covers (markHeld: a message held,
// not always R) and the server's cursor (cursor.go), forgets it when the
// room's log starts over (N3), and copies the entry for the same account
// under a new user_id (docs/DESIGN.md §5.7 step 1, N70). The UI saves only its room current (active_room), and gets each
// room's saved cursor, for its divider, in the Unread event (Unread.Saved).

// Saved is a server's saved positions by user_id (state.json,
// docs/DESIGN.md §6.2), which the session owns. The caller does the
// locking and the writes; each call only changes what it holds, and must
// not block. The session calls it from its own goroutine.
type Saved interface {
	// Reads is each room's saved read cursor for user, by room_id; a copy.
	// The session calls it at each sign-in and change of identity, only
	// with the signed-in user_id, before it saves anything under it but
	// CopyUser's copy: the UI's state takes that user as the live one
	// (N139).
	Reads(user string) map[string]store.LogID
	// SetRead saves a room's read cursor; 0 forgets it.
	SetRead(user, room string, r store.LogID)
	// Checkpoints is each room's saved checkpoint C (T for a thread) for
	// user, by room_id; a copy. The session reads a thread's T from it
	// (threadpos.go); it never resumes a room from a C (docs/DESIGN.md
	// §6.2).
	Checkpoints(user string) map[string]store.LogID
	// SetCheckpoint saves a room's checkpoint C (T for a thread); 0
	// forgets it, and its read cursor stays (M3.1a, B1).
	SetCheckpoint(user, room string, c store.LogID)
	// CopyUser gives user to a copy of the entry of user from, when to
	// has none (docs/DESIGN.md §5.7 step 1).
	CopyUser(from, to string)
}

// savedState is what the session holds of the saved read cursors: those
// of the current user_id (savedFor), as saved, by the last run or this
// one. Kept in step with the store, whose only writer of cursors the
// session is, so that the Unread events need no call to it; but a
// same-account change whose new user_id had an entry already keeps the
// old one's cursors here only (N70), and a process that writes nothing
// keeps this run's here (and in the store's memory, when it has one),
// never in the file (N101).
type savedState struct {
	// saved is Config.Saved; nil saves nothing.
	saved Saved
	// noSave: the identity is a guest that is new on each connection,
	// whose cursors no later run could use (as tail, N68).
	noSave bool
	// savedFor is the user_id savedReads holds the cursors of;
	// savedReads those cursors.
	savedFor   string
	savedReads map[string]store.LogID
	// savedCPs are the checkpoints of savedFor in the same way: as saved,
	// raised by this run's (M3.1a, B1).
	savedCPs map[string]store.LogID
	// ctx is the session's (Run's): once it is done nothing is saved or
	// forgotten, as moved reports nothing (I3; M3.1a, B1).
	ctx context.Context
	// restarted holds the rooms whose log started over in this process,
	// which never take a saved cursor again (N96, N3), each with the log
	// epoch it took then (epoch.go).
	restarted map[string]uint64
	// acctEpoch is the log epoch of the current account (epoch.go; 0
	// until first needed).
	acctEpoch uint64
	// formerIDs are the earlier user_ids of the current account (N70),
	// whose Reads the UI may still make; kept across reconnects as the
	// same user_id, cleared by a change to another account.
	formerIDs map[string]bool
}

// readsAs reports whether a Read made as user is the current account's.
func (st *sessionState) readsAs(user string) bool {
	return user == st.userID || st.formerIDs[user]
}

// saving reports whether the session saves the current user's cursors.
func (st *sessionState) saving() bool {
	return st.saved != nil && st.userID != "" && !st.noSave
}

// loadSaved takes the current user's saved cursors at a sign-in or a
// change of identity (prev is the user_id before; same: the same account
// under a new one, N70). The cursors of this run stay, whether saved or
// not (found by the code and spec reviews of M2.2f3: a process that saves
// nothing lost them at each reconnect), for the same user_id or the same
// account.
func (st *sessionState) loadSaved(prev string, same bool) {
	switch {
	case same && prev != "":
		if st.formerIDs == nil {
			st.formerIDs = map[string]bool{}
		}
		st.formerIDs[prev] = true
	case prev != st.userID:
		st.formerIDs = nil
	}
	if st.saved == nil || st.userID == "" {
		st.savedFor, st.savedReads, st.savedCPs = st.userID, nil, nil
		return
	}
	freshCP := st.saved.Checkpoints(st.userID)
	if freshCP == nil {
		freshCP = map[string]store.LogID{}
	}
	if prev == st.userID || same {
		for room, id := range st.savedCPs {
			freshCP[room] = max(freshCP[room], id)
		}
	}
	fresh := st.saved.Reads(st.userID)
	if fresh == nil {
		fresh = map[string]store.LogID{}
	}
	if prev == st.userID || same {
		for room, id := range st.savedReads {
			fresh[room] = max(fresh[room], id)
		}
	}
	st.savedFor, st.savedReads, st.savedCPs = st.userID, fresh, freshCP
	for _, room := range slices.Sorted(maps.Keys(fresh)) {
		st.note("saved", "room", room, "r", fresh[room])
	}
}

// savedRead is the room's saved read cursor for the current user_id; 0
// for none.
func (st *sessionState) savedRead(room string) store.LogID {
	if st.savedFor != st.userID {
		return 0
	}
	return st.savedReads[room]
}

// saveRead saves that the room is read up to id, when that is past what
// is saved: what the last run read to, or this run. A Read the UI makes
// as the room's newest message is drawn saves it, though R is there
// already, as what a room holds at start (N96; found by the hand check of
// M2.2f3: such a room was never saved). A guest that is new on each
// connection keeps it for this connection only (noSave). A session with
// no store (Config.Saved nil, as tail) keeps none: this run's cursor is
// at or above R, where the divider goes without one. The UI's session
// always has one, which writes nothing in a process without state.json
// (N101).
func (st *sessionState) saveRead(room string, id store.LogID) {
	if room == "" || id <= 0 || st.saved == nil || st.userID == "" || st.savedRead(room) >= id {
		return
	}
	if st.savedFor != st.userID {
		st.savedFor, st.savedReads = st.userID, nil
	}
	if st.savedReads == nil {
		st.savedReads = map[string]store.LogID{}
	}
	st.savedReads[room] = id
	if st.saving() {
		st.note("state-save", "room", room, "r", id)
		st.saved.SetRead(st.userID, room, id)
	}
}

// savedCP is the room's saved checkpoint (T for a thread) for the current
// user_id; 0 for none.
func (st *sessionState) savedCP(room string) store.LogID {
	if st.savedFor != st.userID {
		return 0
	}
	return st.savedCPs[room]
}

// saveCheckpoint saves the room's checkpoint c (a thread's T): it moves
// forward as the room's tip does, and a thread's T is never lowered (the
// caller passes the greater). A guest that is new on each connection
// keeps it for this connection only (noSave); a session with no store
// keeps none (M3.1a, B1).
func (st *sessionState) saveCheckpoint(room string, c store.LogID) {
	if room == "" || c <= 0 || st.saved == nil || st.userID == "" || st.savedCP(room) == c || st.ended() {
		return
	}
	if st.savedFor != st.userID {
		st.savedFor, st.savedReads, st.savedCPs = st.userID, nil, nil
	}
	if st.savedCPs == nil {
		st.savedCPs = map[string]store.LogID{}
	}
	st.savedCPs[room] = c
	if st.saving() {
		st.note("state-save", "room", room, "c", c)
		st.saved.SetCheckpoint(st.userID, room, c)
	}
}

// ended reports whether the session's context is done: no checkpoint is
// saved or forgotten after it (I3; M3.1a, B1). The Reads taken are saved
// all the same (saveTaken).
func (st *sessionState) ended() bool {
	return st.ctx != nil && st.ctx.Err() != nil
}

// forgetCheckpoint forgets the room's saved checkpoint, as the room is
// left or no listing names it any more; its read cursor stays (B1).
func (st *sessionState) forgetCheckpoint(room string) {
	delete(st.threadNewest, room)
	if _, ok := st.savedCPs[room]; !ok || st.savedFor != st.userID || st.ended() {
		return
	}
	delete(st.savedCPs, room)
	st.note("state-forget", "room", room, "c", true)
	if st.saving() {
		st.saved.SetCheckpoint(st.userID, room, 0)
	}
}

// forgetSaved forgets a room's saved cursor when its log started over
// (N3): the new log's ids would not pass it (found by the code review of
// M2.2f3).
func (st *sessionState) forgetSaved(room string) {
	if _, ok := st.savedReads[room]; !ok || st.savedFor != st.userID {
		return
	}
	delete(st.savedReads, room)
	st.note("state-forget", "room", room)
	if st.saving() {
		st.saved.SetRead(st.userID, room, 0)
	}
}

// copySaved is docs/DESIGN.md §5.7 step 1 for the same account under a
// new user_id (N70): the new one takes the old one's entry when it has
// none, before the change is told, so that the new user's rooms start
// from it (this removed N132) and the UI finds its room current.
func (st *sessionState) copySaved(prev, user string) {
	if st.saved != nil && !st.noSave && prev != "" && user != "" {
		st.saved.CopyUser(prev, user)
	}
}

// saveTaken saves the Reads not applied yet as the session ends: one made
// just before the program quits is saved all the same, as when the UI
// saved it.
func (s *Session) saveTaken(st *sessionState) {
	reads := s.takeReads()
	for _, k := range sortedReads(reads) {
		st.applyRead(k, reads[k])
	}
}

// sortedReads is the Reads taken, by room, so that they apply in the same
// order each time.
func sortedReads(reads map[readKey]readAsk) []readKey {
	return slices.SortedFunc(maps.Keys(reads), func(a, b readKey) int {
		return cmp.Or(cmp.Compare(a.room, b.room), cmp.Compare(a.user, b.user))
	})
}

// applyRead applies a Read the UI made (Session.Read): R moves to its id
// and is saved. It is dropped when made as another account (readsAs) or at
// an epoch that is not the room's current one (epoch.go): the UI drew its
// message from the log before a restart or the account before a change
// (N3; docs/DESIGN.md §4.5), and the new log's ids would not mean the
// same. Elsewhere the newest message drawn may have moved to
// another room before the Read applies, and the Read still holds (found by
// the re-check).
func (st *sessionState) applyRead(k readKey, a readAsk) {
	if !st.readsAs(k.user) || a.epoch != st.epoch(k.room) || st.onlyRead(k.room) {
		return
	}
	id := a.id
	room := k.room
	if rs := st.reads[room]; rs != nil && id > rs.r {
		st.note("r-read", "room", room, "from", rs.r, "to", id)
		rs.userRead(id)
	}
	st.saveRead(room, id)
	st.cursorRead(room, id, cursorView) // M3.8a2 B1
}
