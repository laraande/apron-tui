package client

import (
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Tracked rooms (docs/DESIGN.md §6, §4.3.5): which rooms are tracked, their
// phases, and the saved positions they start from. The buffers are in
// live.go, the recovery in recover.go. Every function here runs on the loop
// goroutine.

// Phase is what a room does with a live record (docs/DESIGN.md §6.3).
type Phase int

const (
	// PhaseDirect: not tracked; live records apply at once. The default.
	PhaseDirect Phase = iota
	// PhasePending: tracked, waiting for a recovery; live records buffer.
	PhasePending
	// PhaseRecovering: Recover runs; live records buffer.
	PhaseRecovering
	// PhaseLive: recovered on this connection; live records apply and
	// move C (I2b).
	PhaseLive
	// PhaseFailed: the last recovery failed; live records apply, C stays.
	PhaseFailed
)

func (p Phase) String() string {
	return [...]string{"direct", "pending", "recovering", "live", "failed"}[p]
}

// StartMode is where a recovery starts for a room without a tip
// (docs/DESIGN.md §6.4 step 4).
type StartMode int

const (
	// StartNewest loads the newest page, older pages on demand
	// (docs/DESIGN.md §6.4 step 4). The interactive client.
	StartNewest StartMode = iota
	// StartAtHead takes the room's head as its position, with no request:
	// the tip [H+1, H]. Only what comes after it is shown. tail without a
	// saved position (N63).
	StartAtHead
	// StartFromFloor pages forward from the floor F to H: every retained
	// record (the fixtures' recovery profile; tail after a clear, N20,
	// docs/DESIGN.md §6.8).
	StartFromFloor
)

// track is what the session keeps about a tracked room across
// connections.
type track struct {
	phase Phase
	// readOnly: the room is not joined and is open to read (readroom.go):
	// it buffers nothing and only a page of history moves its C. again:
	// a read asked while a page load ran starts when that ends.
	readOnly, again bool
	// readFrom is the newest message_id held when the running read began,
	// while counting (RoomReading.Newer).
	counting bool
	readFrom store.LogID
	// delayUntil is when delay, or a short retry_after wait, ends (N65); of
	// a room open to read, a page load's short wait too.
	delayUntil time.Time
	// tipped: the room had a tip once in this process. A room without a
	// tip now was cleared, and recovers with Config.Rebuild.
	tipped bool
	// rec is the room's recovery on the current connection, while it is
	// pending or recovering; nil otherwise.
	rec *recovery
	// failed: the last recovery failed and none has completed since. The
	// store's failed flag can be cleared by a reset meanwhile.
	failed bool
	// retried (N95): Session.Retry started the running recovery; its failure is
	// reported even when it repeats one (a retry waits for its result,
	// found in the M2.2e reviews).
	retried bool
	// delay runs Recover again when a long retry_after wait is over; while
	// it runs, frames and Retry do not (N65).
	delay *time.Timer
	// waits counts the retry_after replies on this connection since the
	// last completion (N65).
	waits waitCount
	// delayed: the last report was a long wait (RetryIn); a failure after
	// it is reported, since the wait promised a catch-up.
	delayed bool
	// seen is the greatest log_id of a live record counted while failed on
	// this connection: a retry's C reaches it, as a buffer's top does.
	seen store.LogID
	// reported is the C last reported in CheckpointMoved.
	reported store.LogID
	// minH is the least H of the next recovery on this connection: the
	// greatest log_id of the records a full buffer dropped (V-P-4). The
	// new pages bring them back, and C cannot pass them.
	minH store.LogID
	// dropLo is the least log_id a full buffer dropped on this connection:
	// a room without a tip that starts from its head pages forward from
	// it, so the dropped records still come (V-P-4).
	dropLo store.LogID
	// tooLarge: a recovery of the room was pending, or had timed out on
	// that connection with no reply (halveLate), at MinPageLimit when the
	// connection closed on an oversized frame. The room stays failed
	// and is not requested again on its own, across reconnects; Retry
	// clears it (N13, P-m8).
	tooLarge bool

	// The room's page load (paging.go): asked, held or in flight (B3, B6);
	// the last one that failed, for the RoomView (B1); the retry_after
	// replies in a row to its loads (B2). Its limit is the room's
	// (sessionState.limits), as its recoveries' is: it outlasts the track.
	load      *pageLoad
	loadFail  *PageLoad
	loadWaits waitCount
	// loadUntil is when the wait of a load that failed on retry_after ends
	// (B2, N65): an ask before then is held and sent when it ends. Zero when
	// none runs. untilTimer ends it on this connection's loop.
	loadUntil  time.Time
	untilTimer *time.Timer
	// fill is how many more pages step 7 loads (B4), what is left of the
	// last recovery's cap; 0 when it does not run. fillTo is its target:
	// the tip pages older while its lo is above max(fillTo, F).
	fill   int
	fillTo store.LogID
	// loadTooLarge: a load of the room was pending, or had timed out on
	// that connection with no reply (halveLate), at MinPageLimit when the
	// connection closed on an oversized frame (B7, N13). Step 7 does
	// not run until a load of the room applies: on its own, it could
	// close every connection.
	loadTooLarge bool
}

// tracked reports the room's track, or nil for a direct room.
func (l *loop) tracked(room string) *track {
	if room == "" {
		return nil
	}
	return l.st.tracks[room]
}

// phase is the room's phase; PhaseDirect when it has none.
func (l *loop) phase(room string) Phase {
	if t := l.tracked(room); t != nil {
		return t.phase
	}
	return PhaseDirect
}

// isThread reports whether the room's record has a parent_room_id.
func (l *loop) isThread(room string) bool { return l.st.parent(room) != "" }

// trackable: the server has history and the room is a joined top-level
// room, or a joined thread the UI opened (docs/DESIGN.md §6.3). Other
// threads stay direct.
func (l *loop) trackable(room string) bool {
	return l.server.HasCapability("history") && proto.ValidOpaqueID(room) &&
		(l.s.cfg.OpenThreads || l.st.opened[room] || room == l.s.watched() || !l.isThread(room))
}

// open notes that the UI opened room, for the rest of the process.
func (st *sessionState) open(room string) {
	if room == "" {
		return
	}
	if st.opened == nil {
		st.opened = map[string]bool{}
	}
	st.opened[room] = true
}

// openWatched opens the room the UI watches: a joined thread that was
// direct starts its recovery now (§4.3.5 "a thread loads when the user
// opens it"; found by hand on #60: a thread showed no messages). Before
// this connection's listing, the listing tracks it.
func (l *loop) openWatched() {
	room := l.s.watched()
	if room != "" && !l.adopt(room) { // a joined room with no row gets one
		l.watchRelist(room) // or that room again, when the store dropped it
	}
	if room == "" || l.st.opened[room] {
		return
	}
	l.st.open(room)
	// No room is tracked before it has a row: a thread that waits for its
	// parent's relist (adopt) is tracked when the parent settles.
	if l.server == nil || !l.listed || !l.store.Joined(room) || !l.isThread(room) || l.st.side.rows[room] == nil {
		return
	}
	if t := l.st.tracks[room]; t != nil && t.phase != PhaseDirect {
		return
	}
	// N91: trackJoined raises H to the newest record that came live
	// while it was direct (liveTop): messages in a thread move no
	// latest_log_id (§4.2.3). From the listing's H alone, C would stay
	// behind what is shown, and the next live record would cover records
	// eviction dropped (found by the code and spec reviews).
	l.trackJoined(room)
	// The sidebar shows … while it loads (found by the code review).
	l.st.side.update(nil, []Room{l.roomOf(room, nil)}, nil)
	l.sendRooms()
	l.pump()
}

// trackJoined starts tracking a joined room: it waits for a recovery.
func (l *loop) trackJoined(room string) {
	if !l.trackable(room) {
		// A room tracked before, on a server that has no history now: it
		// must not stay pending, buffering what never applies.
		l.untrack(room, true)
		return
	}
	if room == l.s.watched() {
		// Tracked because the pane shows it: opened from now on (N91).
		l.st.open(room)
	}
	t := l.st.tracks[room]
	if t == nil {
		// A room that holds a tip, as one seeded and then untracked on a
		// connection that went live without a listing, was tipped: history
		// discarded past it rebuilds (Config.Rebuild).
		_, tipped := l.tip(room)
		if c0, ok := l.seedAt(room); ok && !tipped {
			// a room the store dropped has no tip, but a saved
			// checkpoint: it starts from it as seed does, not at its head.
			l.seedRoom(room, c0)
			t = l.st.tracks[room]
		} else {
			t = &track{tipped: tipped}
			l.st.tracks[room] = t
		}
	}
	// N91: H is at least the newest record that came live on this
	// connection while the room had no tracking (a rowless room, a thread
	// waiting for its parent's relist); the listing's latest_log_id does
	// not cover it. A floor on H after step 1, as minH is, not a frame's H:
	// a store head from an earlier connection would hide a reset (N3).
	t.minH = max(t.minH, l.liveTop[room])
	if lg := l.waitTop[room]; lg > 0 {
		// what the room dropped while it waited is paged back: H
		// reaches it, as after a full buffer (V-P-4), and a tip-less
		// start pages forward from the least of them.
		t.minH = max(t.minH, lg)
		if lo := l.waitLo[room]; lo > 0 && (t.dropLo == 0 || lo < t.dropLo) {
			t.dropLo = lo
		}
		delete(l.waitTop, room)
		delete(l.waitLo, room)
	}
	if t.tooLarge {
		// N13: failed until Retry; reported when it was marked (halve).
		t.phase = PhaseFailed
		l.store.SetTracked(room, true)
		l.store.SetFailed(room, true)
		return
	}
	if t.phase == PhaseDirect {
		t.phase = PhasePending
	}
	if t.phase == PhasePending || t.phase == PhaseFailed {
		l.store.SetTracked(room, true)
		l.enqueue(room)
	}
	if t.phase == PhaseLive {
		// A listing again on this connection (docs/DESIGN.md §5.6) that
		// reports a head past C: live delivery missed something.
		if tip, ok := l.tip(room); ok && l.heads[room] > tip.Hi {
			l.enqueue(room)
		}
	}
}

// untrack stops tracking a room: its recovery stops and its buffer goes.
// With apply, the buffer is applied first (a room that is merely not
// joined now); without, it is dropped (a room the user left, P-m9).
func (l *loop) untrack(room string, apply bool) {
	t := l.st.tracks[room]
	if t == nil {
		return
	}
	l.dropLateOf(room, true, false) // N13: forgotten, no suspect
	if r := t.rec; r != nil {
		l.stopRequest(r)
		if apply {
			l.applyBuffer(r, 0)
			l.noteLiveTop(room, r.top) // N165
		} else if l.hasPosition(room) {
			// the room waits now; what its buffer held is paged back.
			lo := r.low
			if lo == 0 || t.dropLo > 0 && t.dropLo < lo {
				lo = t.dropLo
			}
			l.noteWaitDrop(room, max(r.top, t.minH), lo)
		}
		l.takeBuffer(r)
	}
	// What the room missed is known from its track alone (a recovery not
	// done, minH, a buffer dropped before), so no live mark made until now
	// counts any more (snapshotCurrent). Other rooms' marks go too: only one
	// that is not tracked needs them.
	l.st.liveEra++
	if t.delay != nil {
		t.delay.Stop()
	}
	l.st.dropLoad(l, room, t) // B3
	delete(l.st.tracks, room)
	l.queue = slices.DeleteFunc(l.queue, func(id string) bool { return id == room })
	l.store.SetTracked(room, false)
	l.store.SetRecovering(room, false)
}

// trackListed runs after a full room listing: joined top-level rooms are
// tracked and recover, in room_id order; a tracked room that is not
// joined now goes (docs/DESIGN.md §6.4). joined is every room the listing
// names; kept those that got a row, the only ones tracked; firstListed
// says which of them the session had dropped: a joined
// room past the limit is not tracked, and stays joined (applyList untracked
// it, keeping what it holds).
func (l *loop) trackListed(joined, kept map[string]bool, firstListed func(string) bool) {
	for _, id := range sortedKeys(l.st.tracks) {
		if !joined[id] && !l.st.tracks[id].readOnly {
			// The listing reset it (docs/DESIGN.md §5.7 step 4): its
			// buffer goes with it, as when leaving (P-m9). A room seeded
			// from a saved position (G7) loses its tip here too.
			l.untrack(id, false)
			l.store.ResetRoom(id)
			l.forget(id)
		}
	}
	for id := range l.st.listedRooms {
		if !joined[id] {
			l.st.leftRead(id, "not-listed") // §4.2.1
		}
	}
	// M3.1a B1: a saved checkpoint of a room left while the program was
	// closed, which no listing of this process named (found by the spec
	// review).
	for _, id := range sortedKeys(l.st.savedCPs) {
		if !joined[id] {
			l.st.forgetCheckpoint(id)
		}
	}
	if l.s.cfg.Positions != nil {
		// the position of a room the listing does not name goes, a
		// waiting room's too, so the saved set stays within what the
		// server lists.
		for _, id := range sortedKeys(l.knownOf(l.st.userID)) {
			if !joined[id] {
				l.forget(id)
			}
		}
	}
	for _, id := range sortedKeys(joined) {
		// every joined room the listing names, with a row or not, so
		// that a room a later listing keeps is not taken as joined while
		// running (N96).
		l.st.noteListed(id)
		l.st.markRecord(id) // N96: first seen at this listing, or kept
		if !kept[id] {
			l.st.listed(id)
			continue
		}
		if l.st.readsListed && !l.isThread(id) && !firstListed(id) {
			// N96: joined since the last listing, as while disconnected. A
			// dropped room is no join: it reads as first listed.
			l.st.joinedRead(id)
		}
		l.st.listed(id)
		l.trackJoined(id)
	}
	l.st.readsListed = true
	l.pump()
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// untrackAll stops tracking every room, applying their buffers: the
// connection went live without a listing or without history.
func (l *loop) untrackAll() {
	for _, id := range sortedKeys(l.st.tracks) {
		if l.st.tracks[id].readOnly {
			l.st.dropReadTrack(l, id) // keeps the server's wait (M3.10h B9)
			continue
		}
		l.untrack(id, true)
	}
}

// knownOf returns the user's latest positions, starting from the saved
// ones (Config.Positions).
func (l *loop) knownOf(user string) map[string]proto.LogID {
	k := l.st.known[user]
	if k == nil {
		k = map[string]proto.LogID{}
		for id, c := range l.s.cfg.Positions[user] {
			k[id] = c
		}
		l.st.known[user] = k
	}
	return k
}

// forget reports that the room's position is gone: the user left it, or
// it is not joined now.
func (l *loop) forget(room string) {
	// A room left or reset is opened again by watching it (N91).
	delete(l.st.opened, room)
	delete(l.waitTop, room)
	delete(l.waitLo, room)
	delete(l.liveTop, room)
	// A room left already forgot its R (leftRead); one a full listing
	// no longer names gets here first (§4.2.1).
	l.st.forgetRead(room, "not-listed")
	l.st.forgetCheckpoint(room) // M3.1a B1; never after the context ends (I3)
	if l.st.known != nil {
		delete(l.knownOf(l.st.userID), room)
	}
	if l.s.cfg.Checkpoints && l.ctx.Err() == nil {
		l.emit(CheckpointMoved{UserID: l.st.userID, RoomID: room})
	}
}

// seed gives each room of the signed-in user with a saved checkpoint C0
// (Config.Positions) an empty tip [C0+1, C0], and tracks it from the auth
// result on (G7): its live records buffer, so none prints ahead of the
// catch-up, and its recovery pages forward from C0+1 (docs/DESIGN.md
// §6.2, §6.4 step 3). The empty tip says nothing about records up to C0,
// so I1 holds. Step 1 (N3) and step 2 then apply to C0 as to any C.
//
// C0 is the latest position of the user in this process (known): a room
// still tracked for the same user keeps its own C. After a change of
// identity, a room tracked for the previous user starts again from the new
// user's position, since the previous one's C says nothing of what the new
// user was shown.
func (l *loop) seed() {
	if l.s.cfg.Positions == nil {
		return // D-m3: reporting C seeds nothing; only Positions does
	}
	if l.st.known == nil {
		l.st.known = map[string]map[string]proto.LogID{}
	}
	user := l.st.userID
	pos := l.knownOf(user)
	if len(pos) == 0 || !l.server.HasCapability("history") {
		return
	}
	for _, id := range sortedKeys(pos) {
		c0 := pos[id]
		if !proto.ValidOpaqueID(id) || c0 < 1 || c0 > proto.MaxLogID {
			continue
		}
		tip, tipped := l.tip(id)
		if l.st.tracks[id] != nil || tipped {
			// A tip already at C0, as after a user_id change of the same
			// account (N70), is that position: the room keeps its rows.
			if !l.newIdentity || tipped && tip.Hi == c0 {
				continue
			}
			l.untrack(id, false)
			l.store.ResetRoom(id)
		}
		l.seedRoom(id, c0)
	}
}

// seedRoom gives a room an empty tip [C0+1, C0] and a pending track that
// reports C0 (G7): its recovery pages forward from C0+1, and C is never
// saved past a record not delivered (I3).
func (l *loop) seedRoom(id string, c0 proto.LogID) {
	l.store.Cover(id, c0+1, c0)
	// tipped: history discarded past C0 rebuilds from the floor
	// (Config.Rebuild), as after any clear.
	l.st.tracks[id] = &track{phase: PhasePending, tipped: true, reported: c0, rec: &recovery{room: id}}
	l.store.SetTracked(id, true)
}

// seedAt is the saved checkpoint C0 of room for the signed-in user, when
// seed would take it: Config.Positions, history, a valid position.
func (l *loop) seedAt(room string) (proto.LogID, bool) {
	if l.s.cfg.Positions == nil || !l.server.HasCapability("history") {
		return 0, false
	}
	if l.st.known == nil {
		l.st.known = map[string]map[string]proto.LogID{}
	}
	c0 := l.knownOf(l.st.userID)[room]
	return c0, proto.ValidOpaqueID(room) && c0 >= 1 && c0 <= proto.MaxLogID
}

// waiting reports a joined room that waits for a row: it has none, no track
// and a saved position (Config.Positions, tail --resume). Its live
// messages are neither applied nor reported, and its position stays: when
// it gets a row it recovers from C0+1 and prints every record once
// (docs/DESIGN.md §6.4 "A joined room with no row"). A room with no
// position prints live and saves nothing.
func (l *loop) waiting(room string) bool {
	if l.s.cfg.Positions == nil || room == "" || l.st.tracks[room] != nil || l.st.side.rows[room] != nil {
		return false
	}
	if _, ok := l.seedAt(room); !ok {
		return false
	}
	return l.st.joinedNoRow(room)
}

// noteWaitDrop keeps the greatest log_id a waiting room dropped, and the
// least (lo, 0 when unknown).
func (l *loop) noteWaitDrop(room string, lg, lo store.LogID) {
	if lg == 0 {
		return
	}
	if l.waitTop == nil {
		l.waitTop, l.waitLo = map[string]store.LogID{}, map[string]store.LogID{}
	}
	l.waitTop[room] = max(l.waitTop[room], lg)
	if lo > 0 && (l.waitLo[room] == 0 || lo < l.waitLo[room]) {
		l.waitLo[room] = lo
	}
}

// hasPosition reports a saved position of room for the signed-in user
// (seedAt), false without Config.Positions.
func (l *loop) hasPosition(room string) bool {
	_, ok := l.seedAt(room)
	return ok
}
