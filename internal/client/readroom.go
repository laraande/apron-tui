package client

import (
	"maps"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Reading a room or thread without joining it (§4.3; docs/DESIGN.md §6.4
// "Reading without joining"; slice M3.10h, docs/briefs/M3.10h.md). One
// room per session is open to read, the watched one (sessionState.reading):
// its track is marked readOnly, and it uses the recovery for its pages
// (request slots, waits, the halving) and the page loads. It buffers
// nothing, and only a page of history moves its position C. A room not
// open keeps what was loaded, with no track. Every function here runs on
// the session loop, or between connections with no loop.

// ReadState says how a read of a room not joined goes (RoomReading).
type ReadState int

const (
	// ReadReading: a read runs, or waits a short time for the server.
	ReadReading ReadState = iota
	// ReadUpToDate: a read completed.
	ReadUpToDate
	// ReadFailed: the read failed, or the server asked to wait longer
	// than ShortWait (RetryIn). What was loaded stays.
	ReadFailed
	// ReadUnavailable: the server has no history or no rooms, or refused
	// the room list: nothing is sent.
	ReadUnavailable
)

// RoomReading reports how the read of a room not joined goes
// (Session.ReadRoom).
type RoomReading struct {
	RoomID string
	State  ReadState
	// Reason says why it failed; it may quote server values. Message is
	// the server's message of a refusal. Both are raw server text, not
	// screen-safe: the UI passes them through internal/sanitize before
	// display (§3.5.2, §5.4).
	Reason  string
	Message string
	// RetryIn: the server asked to wait; the read goes on by itself when
	// it ends.
	RetryIn time.Duration
	// Newer: with ReadUpToDate, the read brought a message newer than any
	// held when it began (slice M3.10i, B13: `nothing new` otherwise).
	Newer bool
}

func (RoomReading) event() {}

// peek is what is kept of a room that was read, apart from its records:
// the server's wait and the count of its retry_after replies in a row,
// which last while another room is watched (N65).
type peek struct {
	until     time.Time
	waits     waitCount
	loadWaits waitCount
}

// ReadRoom opens room, not joined, to read, or reads it again: the newest
// page of its history, or what is newer than what is held (§4.3), with no
// room_join. N199: whether the server answers for a room not joined is
// open: it is asked, and any refusal fails the read (readRefused). It does
// nothing unless room is the watched one (Watch) and
// not joined. Made while the connection is not live, it runs once it is.
// RoomReading says how it goes. It never blocks: it answers false when 16
// commands already wait and nothing was queued.
func (s *Session) ReadRoom(room string) bool {
	select {
	case s.cmds <- func(l *loop) { s.askRead(l, room) }:
		return true
	default:
		return false
	}
}

// askRead is ReadRoom on the loop; l is nil between connections.
func (s *Session) askRead(l *loop, room string) {
	st := s.st
	if st == nil {
		return
	}
	s.dropStaleRead(l)
	if !proto.ValidOpaqueID(room) || room != s.watched() {
		return
	}
	// Not live: kept, and judged once the room list is in.
	live := l != nil && l.state == Live
	if live && l.listed && l.store.Joined(room) {
		return
	}
	st.reading = room
	st.open(room)
	if live {
		l.runRead(true)
	} else if t := st.tracks[room]; t != nil && t.readOnly {
		t.tooLarge = false // N13: this ask is kept, and tries once more
	}
}

// dropStaleRead ends the read of a room that is not the watched one any
// more. What was loaded stays.
func (s *Session) dropStaleRead(l *loop) {
	st := s.st
	if st == nil || st.reading == "" || st.reading == s.watched() {
		return
	}
	room := st.reading
	st.reading = ""
	st.closeRead(l, room)
}

// onlyRead reports a room only read (wasRead) where the server lists
// rooms: it has no unread count and no bell, and nothing of it is saved or
// sent. On a server without rooms, or with its list refused, no room is
// joined and every delivery counts as ever (§3.4; found by the spec review
// and the second code review).
func (st *sessionState) onlyRead(room string) bool {
	return !st.noRooms && !st.noList && st.wasRead(room)
}

// wasRead reports a room that is not joined and is read, or holds history
// that a read fetched: a listing keeps it, and its floor and head are the
// read's. An ask alone does not make it one: before the listing, a room
// still held as joined is the listing's to reset (found by the spec
// review).
func (st *sessionState) wasRead(room string) bool {
	if room == "" || st.store == nil || st.peeks[room] == nil || st.store.Joined(room) {
		return false
	}
	t := st.tracks[room]
	return t != nil && t.readOnly || len(st.store.Segments(room)) > 0
}

// readTop is the position of a room only read, 0 for none.
func (st *sessionState) readTop(room string) store.LogID {
	if !st.wasRead(room) {
		return 0
	}
	if segs := st.store.Segments(room); len(segs) > 0 {
		return segs[len(segs)-1].Hi
	}
	return 0
}

// listedAgain forgets the read cursors that rooms only read took while the
// server had no rooms or refused the list: they count nothing now.
func (l *loop) listedAgain() {
	l.st.noList = false
	for room := range l.st.peeks {
		if l.st.reads[room] != nil && l.st.onlyRead(room) {
			l.st.forgetRead(room, "read-without-joining")
		}
	}
}

func (st *sessionState) peekOf(room string) *peek {
	p := st.peeks[room]
	if p == nil {
		if st.peeks == nil {
			st.peeks = map[string]*peek{}
		}
		p = &peek{}
		st.peeks[room] = p
	}
	return p
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// closeRead is dropReadTrack, and lets what waits for its slot go on.
func (st *sessionState) closeRead(l *loop, room string) {
	st.dropReadTrack(l, room)
	if l != nil {
		l.pump()
	}
}

// dropReadTrack drops the track of a room open to read: its request and
// page load go, its wait and counts are kept.
func (st *sessionState) dropReadTrack(l *loop, room string) {
	t := st.tracks[room]
	if t == nil || !t.readOnly {
		return
	}
	p := st.peekOf(room)
	p.until, p.waits, p.loadWaits = later(t.delayUntil, t.loadUntil), t.waits, t.loadWaits
	if l != nil {
		l.untrack(room, true)
	} else {
		st.dropLoad(nil, room, t)
		delete(st.tracks, room)
		st.store.SetTracked(room, false)
		st.store.SetRecovering(room, false)
	}
	st.store.SetFailed(room, false)
	st.applyFloor(room)
}

// applyFloor cuts a room only read at its floor. One past its position
// clears it, with the discarded row (§4.3.5): it reports that. A floor
// that comes while a read runs waits for the read (readFloor), so every end
// of a read calls it.
func (st *sessionState) applyFloor(room string) (cleared bool) {
	ri, _ := st.store.Room(room)
	if ri.Floor == 0 {
		return false
	}
	segs := st.store.Segments(room)
	cleared = len(segs) > 0 && ri.Floor > segs[len(segs)-1].Hi+1
	st.store.Trim(room, ri.Floor)
	if cleared {
		st.store.MarkDiscarded(room)
		st.noteCleared(room, "floor-past-checkpoint")
	}
	return cleared
}

// forgetPeeks forgets what was read, at a change to another account. A
// room still open to read is read again after the new account's listing.
func (l *loop) forgetPeeks() {
	for _, room := range slices.Sorted(maps.Keys(l.st.peeks)) {
		l.st.closeRead(l, room)
		if !l.store.Joined(room) {
			l.store.ResetRoom(room)
		}
	}
	clear(l.st.peeks)
	clear(l.st.readAt)
}

// dropReadWaits drops the server's waits and their counts: the connection
// ended, or your user_id changed.
func (st *sessionState) dropReadWaits() {
	for _, p := range st.peeks {
		*p = peek{}
	}
	for _, t := range st.tracks {
		if !t.readOnly {
			continue
		}
		t.waits, t.loadWaits = 0, 0
		t.delayUntil, t.loadUntil = time.Time{}, time.Time{}
		if t.delay != nil {
			t.delay.Stop()
			t.delay = nil
		}
		if t.untilTimer != nil {
			t.untilTimer.Stop()
			t.untilTimer = nil
		}
	}
}

// runRead reads the open room, on a live connection with its room list:
// asked by ReadRoom or Retry (asked), or after a listing.
func (l *loop) runRead(asked bool) {
	room := l.st.reading
	if room == "" || l.state != Live || l.server == nil {
		return
	}
	if !l.server.HasCapability("history") || !l.server.HasCapability("rooms") || !l.listed {
		l.st.closeRead(l, room)
		l.emit(RoomReading{RoomID: room, State: ReadUnavailable})
		return
	}
	if l.store.Joined(room) {
		l.st.reading = ""
		l.st.closeRead(l, room)
		return
	}
	// A thread read counts as opened when it is joined, also after a leave
	// or another account forgot that (trackable; found by the code review).
	l.st.open(room)
	t := l.st.tracks[room]
	if t != nil && !t.readOnly {
		l.untrack(room, true)
		t = nil
	}
	if t == nil {
		p := l.st.peekOf(room)
		t = &track{readOnly: true, waits: p.waits, loadWaits: p.loadWaits, delayUntil: p.until, loadUntil: p.until}
		l.st.tracks[room] = t
		l.store.SetTracked(room, true)
		l.st.forgetRead(room, "read-without-joining")
	} else {
		switch {
		case t.delay != nil: // the server's wait runs out first
			return
		case asked && t.rec != nil: // a read runs
			return
		case !asked && t.tooLarge: // N13: asked again by an ask only
			return
		case t.rec != nil:
			l.stopRead(t)
		}
		if t.load != nil && !t.load.held() {
			t.again = true // one history request at a time
			return
		}
		if asked {
			t.tooLarge = false
		}
	}
	l.beginRead(room, t)
}

// stopRead stops the read's request, running or queued.
func (l *loop) stopRead(t *track) {
	r := t.rec
	l.stopRequest(r)
	l.queue = slices.DeleteFunc(l.queue, func(id string) bool { return id == r.room })
	t.rec = nil
}

// beginRead starts a read of the open room, after the server's wait when
// one runs (N65).
func (l *loop) beginRead(room string, t *track) {
	t.again = false
	if !t.counting {
		// Kept through a restart of the same read.
		t.counting, t.readFrom = true, l.store.Newest(room)
	}
	l.store.SetFailed(room, false)
	if d := time.Until(later(t.delayUntil, t.loadUntil)); d > 0 {
		l.armDelay(room, t, d)
		if d > ShortWait {
			t.phase, t.delayed = PhaseFailed, true
			l.readFailed(room, t, "history delayed by the server", "", d)
			return
		}
		t.phase = PhasePending
		l.emit(RoomReading{RoomID: room, State: ReadReading})
		return
	}
	t.phase = PhaseDirect
	l.emit(RoomReading{RoomID: room, State: ReadReading})
	l.enqueue(room)
	l.pump()
}

// armDelay holds the room's recovery or read back for d.
func (l *loop) armDelay(room string, t *track, d time.Duration) {
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	if t.delay != nil {
		t.delay.Stop()
	}
	t.delayUntil = time.Now().Add(d)
	t.delay = time.AfterFunc(d, func() { h.post(delayOverMsg{room, t}) })
}

// readFailed marks the open room failed and reports it, each time (a
// read's failure is reported also when it repeats the last one).
func (l *loop) readFailed(room string, t *track, reason, message string, retryIn time.Duration) {
	t.failed, t.counting = true, false
	l.store.SetRecovering(room, false)
	l.store.SetFailed(room, true)
	l.st.applyFloor(room)
	l.s.log.Info("read failed", "room_id", room, "reason", reason)
	l.emit(RoomReading{RoomID: room, State: ReadFailed, Reason: reason, Message: message, RetryIn: retryIn})
}

// readRefused ends a read on an error or an invalid page. N199: a private
// room and an unknown one look alike, so the server's message is told as is.
func (l *loop) readRefused(t *track, r *recovery, reason, message string) {
	l.release(r)
	t.phase, t.rec = PhaseFailed, nil
	l.readFailed(r.room, t, reason, message, 0)
	l.pump()
}

// readRecover is recover for a room open to read: forward from C + 1, or
// the newest page when it holds nothing. No request has a before: the
// head is the reply's latest_log_id (§4.3.2), never a room record's,
// which for a thread may be old (§4.2.3).
func (l *loop) readRecover(t *track, r *recovery) {
	room := r.room
	t.phase = PhaseRecovering
	l.store.SetRecovering(room, true)
	r.pages, r.cap = 0, 0
	if cp := l.s.cfg.PageCap; cp != nil {
		r.cap = max(cp(room), 0)
	}
	l.st.applyFloor(room)
	tip, ok := l.tip(room)
	if !ok {
		l.readNewest(r)
		return
	}
	r.newest = false
	l.send(r, proto.History{RoomID: room, After: (tip.Hi + 1).String(), Limit: l.st.limit(room)})
}

func (l *loop) readNewest(r *recovery) {
	r.newest = true
	l.send(r, proto.History{RoomID: r.room, Limit: l.st.limit(r.room)})
}

// restartLog clears a room read whose head is below its position: another
// log (N3). t is nil for one not open.
func (l *loop) restartLog(room string, t *track) {
	l.store.ResetRoom(room)
	l.st.restartRead(room)
	delete(l.liveTop, room) // the old log's
	if t != nil {
		t.readFrom = 0 // every message of the new log is new
		l.st.dropLoad(l, room, t)
	}
	l.dropLateOf(room, true, false)
	l.emit(RoomRestarted{RoomID: room})
}

// readPage applies one valid page of a read, and takes the next step.
func (l *loop) readPage(t *track, r *recovery, res *proto.HistoryResult, p store.Page) {
	room := r.room
	r.replied = true // N13; N65: the waits count until the read completes
	tip, ok := l.tip(room)
	if ok && p.Latest < tip.Hi {
		l.restartLog(room, t)
		l.readNewest(r)
		return
	}
	if !r.newest {
		after, _ := proto.ParseLogID(r.req.After)
		if p.Bound > after {
			// Overtaken: the history from after on was discarded.
			l.store.RaiseFloor(room, p.Bound)
			l.st.applyFloor(room)
			l.readNewest(r)
			return
		}
	}
	// ValidatePage passed (classifyHistory), so this cannot fail.
	_, _, _ = l.store.ApplyHistoryWith(res, r.req, l.applyMessage)
	if len(res.Memberships.V) > 0 {
		l.markPeople()
	}
	l.resendPeople(roomIDs(res.Memberships.V))
	ri, _ := l.store.Room(room)
	switch {
	case r.newest:
		lo := max(ri.Floor, 1)
		if p.More {
			lo = p.First
		}
		l.store.Cover(room, lo, max(p.Latest, lo-1))
		if ok && ri.Floor > tip.Hi+1 {
			// Only after the cap: the discarded row takes the older
			// segment's place, and its gap's.
			l.store.Trim(room, ri.Floor)
			l.store.MarkDiscarded(room)
			l.st.noteCleared(room, "floor-past-checkpoint")
		}
	case !p.More:
		l.store.Cover(room, tip.Hi+1, p.Latest)
	default:
		l.store.Cover(room, tip.Hi+1, p.Last)
		r.pages++
		if r.cap > 0 && r.pages >= r.cap {
			// The newest page becomes a new segment, a gap between.
			l.readNewest(r)
			return
		}
		l.send(r, proto.History{RoomID: room, After: (p.Last + 1).String(), Limit: l.st.limit(room)})
		return
	}
	if ri.Floor > p.Latest+1 {
		// The floor rose after the server made this reply: the newest page
		// is loaded now. Once a read, for a server whose replies stay below
		// the floor its room record gave (found by the code review).
		l.st.applyFloor(room)
		if !r.refloored {
			r.refloored = true
			l.readNewest(r)
			return
		}
	}
	l.readDone(t, r)
}

func (l *loop) readDone(t *track, r *recovery) {
	room := r.room
	l.release(r)
	if ri, _ := l.store.Room(room); ri.Floor > 0 {
		l.store.Trim(room, ri.Floor)
		if _, ok := l.tip(room); !ok {
			l.store.Cover(room, ri.Floor, ri.Floor-1)
		}
	}
	l.dropLateOf(room, true, false) // N13
	t.phase, t.tipped, t.rec, t.failed, t.waits, t.delayed = PhaseLive, true, nil, false, 0, false
	t.delayUntil = time.Time{}
	l.store.SetRecovering(room, false)
	l.store.SetFailed(room, false)
	l.store.ClearMissing(room)
	newer := l.store.Newest(room) > t.readFrom
	t.counting = false
	l.emit(RoomReading{RoomID: room, State: ReadUpToDate, Newer: newer})
	l.floors()
	l.nextLoad(room)
	l.pump()
}

// readFloor is floors for a room only read. While its read runs, that
// read finds the floor, or its end does (applyFloor).
func (l *loop) readFloor(room string) {
	t := l.tracked(room)
	if t != nil && t.rec != nil {
		return
	}
	if !l.st.applyFloor(room) {
		return
	}
	// B14: an open room loads the newest page, one that had failed too; a
	// read still waiting finds the cleared room by itself, and a room too
	// large is asked only by an ask (B15).
	if t != nil && (t.phase == PhaseLive || t.phase == PhaseFailed && t.delay == nil && !t.tooLarge) {
		t.delayUntil = later(t.delayUntil, t.loadUntil)
		l.st.dropLoad(l, room, t)
		l.beginRead(room, t)
	}
}

// afterLoad starts the read asked while a page load ran.
func (l *loop) afterLoad(room string) {
	t := l.tracked(room)
	if t == nil || !t.readOnly || !t.again || t.load != nil && !t.load.held() {
		return
	}
	t.again = false
	l.runRead(true)
}

// endReadJoined ends the read of a room that is joined now, from here or
// another client, before the listing or room_update tracks it: what was
// loaded stays, and its recovery pages forward from the position. The read
// cursor starts there (sessionState.readAt, settle). A page load in flight
// is held, and asked again after the recovery; the server's wait holds the
// recovery back (N65; joinWaits).
func (l *loop) endReadJoined(room string) {
	st := l.st
	t, p := st.tracks[room], st.peeks[room]
	if st.reading == room {
		st.reading = ""
	}
	if p == nil && (t == nil || !t.readOnly) {
		return // nothing was read
	}
	var until time.Time
	var waits waitCount
	if p != nil {
		until, waits = p.until, p.waits
		delete(st.peeks, room)
	}
	if t != nil && t.readOnly {
		until, waits = later(t.delayUntil, t.loadUntil), t.waits
	}
	tip, tipped := l.tip(room)
	if h, framed := l.heads[room]; tipped && framed && anotherLog(h, l.liveTop[room], tip.Hi) {
		// The joined record names another log (N3): the room starts over
		// now, and counts as one with nothing loaded (B1; found by the code
		// review: a long wait let R start at the old position). What this
		// connection counted still floors its recovery's H (N165).
		top := l.liveTop[room]
		l.restartLog(room, t)
		l.noteLiveTop(room, top)
		tipped = false
	} else if c := st.cursors[room]; tipped && c != nil {
		// A restart while it was only read is over: a cursor that comes from
		// now on is the new log's (B14 of M3.8a1; found by the code review).
		c.void = false
	}
	if tipped && tip.Hi > 0 {
		if st.readAt == nil {
			st.readAt = map[string]store.LogID{}
		}
		st.readAt[room] = tip.Hi
	}
	if t != nil && t.readOnly {
		if t.rec != nil {
			l.stopRead(t)
		}
		if t.delay != nil {
			t.delay.Stop()
			t.delay = nil
		}
		if t.load != nil && !t.load.held() {
			l.stopLoad(t.load)
		}
		l.dropLateOf(room, true, true)
		t.readOnly, t.again, t.tooLarge, t.failed, t.delayed = false, false, false, false, false
		t.phase, t.tipped = PhaseDirect, tipped
		l.store.SetRecovering(room, false)
		l.store.SetFailed(room, false)
	}
	if d := time.Until(until); d > 0 {
		if t == nil {
			t = &track{tipped: tipped}
			st.tracks[room] = t
		}
		t.waits = waits
		l.armDelay(room, t, d)
	}
}

// joinWaits reports the rooms joined during a wait longer than ShortWait:
// they show their live records meanwhile (N65). It runs once their rows
// are in the sidebar.
func (l *loop) joinWaits(rooms []string) {
	for _, room := range rooms {
		t := l.tracked(room)
		if t == nil || t.delay == nil || t.phase != PhasePending {
			continue
		}
		if d := time.Until(t.delayUntil); d > ShortWait {
			l.takeBuffer(t.rec)
			t.phase, t.delayed, t.rec = PhaseFailed, true, nil
			l.reportFailed(room, t, RoomRecovery{RoomID: room, Phase: PhaseFailed,
				Reason: "history delayed by the server", RetryIn: d})
		}
	}
}
