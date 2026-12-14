package client

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Per-room recovery (docs/DESIGN.md §6, §4.3.5): phases, buffers, and
// Recover, driven by the session loop. Every function here runs on the
// loop goroutine.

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

// Slots is how many rooms recover at once (docs/DESIGN.md §6.4).
const Slots = 4

// PageLimit is the limit of each history request (docs/DESIGN.md §6.4).
const PageLimit = 200

// MinPageLimit is the least limit that halving reaches (N13,
// docs/DESIGN.md §6.5).
const MinPageLimit = 10

// BufferMax is the most records a room's buffer holds. One more drops the
// buffer and restarts the recovery; the recovery fails after MaxRestarts
// restarts (docs/DESIGN.md §6.3, V-P-4).
const (
	BufferMax   = 10000
	MaxRestarts = 3
)

// N65: a retry_after wait up to ShortWait keeps the room buffering; a
// longer one shows its live records meanwhile. After MaxWaits replies in a
// row without a completion the room fails.
const (
	ShortWait = 5 * time.Second
	MaxWaits  = 3
)

// track is what the session keeps about a tracked room across
// connections.
type track struct {
	phase Phase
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
	// reported even when it repeats one (the R key waits for a result,
	// found in the M2.2e reviews).
	retried bool
	// delay runs Recover again when a long retry_after wait is over; while
	// it runs, frames and Retry do not (N65).
	delay *time.Timer
	// waits counts the retry_after replies on this connection since the
	// last completion (N65).
	waits int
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
	// limit is the limit of the room's history requests until a recovery
	// completes; 0 is PageLimit. It halves when the connection closes on
	// an oversized frame while one of them is pending (N13).
	limit int
	// tooLarge: that happened at MinPageLimit. The room stays failed and is
	// not requested again on its own, across reconnects; Retry clears it
	// (N13, P-m8).
	tooLarge bool

	// The room's page load (paging.go): asked, held or in flight (B3, B6);
	// the last one that failed, for the RoomView (B1); the retry_after
	// replies in a row to its loads (B2). Its limit is the session's
	// (sessionState.loadLimits): it outlasts the track.
	load      *pageLoad
	loadFail  *PageLoad
	loadWaits int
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
	// loadTooLarge: a load of the room failed at MinPageLimit on a record
	// above the read limit (B7, N13). Step 7 does not run until a load of
	// the room applies: on its own, it would close every connection.
	loadTooLarge bool
}

// recovery is one room's Recover on one connection.
type recovery struct {
	room string
	// buf holds the live message and reaction records that arrived while
	// the room was pending or recovering, in arrival order.
	buf []buffered
	// top is the greatest log_id of a live record of the room counted
	// while buffering, including the room records and memberships that
	// applied at once (docs/DESIGN.md §6.3): C reaches it at completion.
	top store.LogID

	h      store.LogID // H, fixed once Recover starts
	lo     store.LogID // the new tip's lo, when the room had no tip
	newest bool        // the request is the newest page (step 4)
	req    proto.History
	reqID  string
	timer  *time.Timer
	queued bool // in loop.queue
	// waiting: a short retry_after wait; the room gave up its slot and
	// asks again with req, and the same id (§1.2), when the wait is over
	// (docs/DESIGN.md §6.5, N65).
	waiting bool
	lastID  string // the id of the request a retry_after answered
	resend  bool   // started again after a wait: send req, do not start over
	slot    bool   // holds one of the Slots

	restarts int         // buffer overflows on this connection (V-P-4)
	low      store.LogID // the least log_id buffered since the last overflow
	pages    int         // forward pages of this run, for the cap (I2c)
	gap      bool        // the cap was reached: the newest page is a new segment
	// cap is Config.PageCap of the room when this run started: 20 for the
	// room in view then, 5 for others (B5, decision 3); 0 for none.
	cap int
}

type buffered struct {
	reactions bool // a reactions record; else a message
	lg        store.LogID
	raw       jsontext.Value
}

// Messages into the loop for recoveries.
type (
	historyTimeoutMsg struct {
		rec *recovery
		id  string
	}
	retryWaitMsg struct{ rec *recovery }
	// delayOverMsg ends a long retry_after wait of a failed room (N65).
	delayOverMsg struct {
		room string
		t    *track
	}
)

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

// buffering returns the room's recovery when its live records buffer
// (pending or recovering), else nil.
func (l *loop) buffering(room string) *recovery {
	t := l.tracked(room)
	if t == nil || (t.phase != PhasePending && t.phase != PhaseRecovering) {
		return nil
	}
	if t.rec == nil {
		t.rec = &recovery{room: room}
	}
	return t.rec
}

// beginBuffering runs when auth is written: every tracked room waits for
// its recovery, and buffers from now on (§4.3.5 step 1, docs/DESIGN.md
// §6.3).
func (l *loop) beginBuffering() {
	// One auth per connection: a second sign-in on the same connection
	// (M2.3) must not replace a recovery that holds a slot.
	for id, t := range l.st.tracks {
		if t.tooLarge {
			// N13: not requested on its own; its live records apply.
			t.phase, t.rec = PhaseFailed, nil
			continue
		}
		t.phase = PhasePending
		t.rec = &recovery{room: id}
	}
}

// endConnection runs when a connection ends: recoveries stop, their
// buffers go, and every tracked room is pending (docs/DESIGN.md §6.5
// "Disconnect during recovery"). C is unchanged.
func (l *loop) endConnection() {
	tooBig := errors.Is(l.cause, websocket.ErrMessageTooBig)
	// Every request pending at the close is a suspect, page loads too.
	pending := len(l.byReq) + len(l.pageReq)
	if tooBig {
		for _, id := range sortedKeys(l.byReq) {
			l.halve(l.byReq[id], pending)
		}
	}
	for id, t := range l.st.tracks {
		if t.rec != nil && t.rec.timer != nil {
			t.rec.timer.Stop()
		}
		if t.delay != nil {
			t.delay.Stop()
			t.delay = nil
		}
		t.rec, t.seen, t.waits, t.minH, t.dropLo = nil, 0, 0, 0, 0
		t.phase = PhasePending
		if t.tooLarge {
			t.phase = PhaseFailed // N13: not recovered on its own
		}
		if l.store != nil {
			l.store.SetRecovering(id, false)
		}
	}
	l.queue, l.running = nil, 0
	clear(l.byReq)
	l.holdLoads(tooBig, pending)
}

// evict enforces the store's limits after each frame (docs/DESIGN.md
// §4.6), once the frame's records are applied and covered: every handler
// covers a page in the same step that applies it. Records past the budget
// that cannot go without breaking I1 stay; the debug log says so once
// (N38). The watched room is the store's room in view (syncStoreView).
// It reports whether it trimmed or dropped anything.
func (l *loop) evict() bool {
	if l.store == nil {
		return false
	}
	l.syncLoading()
	rep := l.store.Evict()
	if len(rep.Trimmed) > 0 || len(rep.Dropped) > 0 {
		l.s.log.Debug("evicted", "trimmed", len(rep.Trimmed), "dropped", len(rep.Dropped))
	}
	if rep.Over != l.st.over {
		l.st.over = rep.Over
		l.s.log.Info("memory budget", "over", rep.Over)
	}
	return len(rep.Trimmed) > 0 || len(rep.Dropped) > 0
}

// halve runs for each history request pending when the connection closed
// on a frame above the read limit (N13, docs/DESIGN.md §6.5): the room's
// next requests ask for half as many records, down to MinPageLimit. Every
// pending request is a suspect, since the close does not say which reply
// was too large. One at MinPageLimit marks the room tooLarge: a single
// record is larger than ReadLimit (P-m8).
//
// Since every pending request is a suspect, a room at MinPageLimit
// recovers alone (pump): it is marked only when its request was the only
// one pending, so a room that shared the connection with the oversized
// reply is not. The failure is reported at once, also when the room had
// failed before for another reason: the room is no longer retried.
func (l *loop) halve(r *recovery, pending int) {
	t := l.st.tracks[r.room]
	if t == nil || t.rec != r {
		return
	}
	if r.req.Limit <= MinPageLimit {
		if pending > 1 {
			return // stays at MinPageLimit, and recovers alone next time
		}
		t.tooLarge = true
		l.s.log.Info("history record too large", "room_id", r.room, "limit", r.req.Limit)
		l.failWith(r, RoomRecovery{RoomID: r.room, Phase: PhaseFailed, Reason: TooLargeReason, NoRetry: true})
		return
	}
	t.limit = max(r.req.Limit/2, MinPageLimit)
	l.s.log.Info("history limit halved", "room_id", r.room, "limit", t.limit)
}

// pageLimit is the limit of the room's next history request.
func pageLimit(t *track) int {
	if t != nil && t.limit > 0 {
		return t.limit
	}
	return PageLimit
}

// isThread reports whether the room's record has a parent_room_id.
func (l *loop) isThread(room string) bool {
	ri, ok := l.store.Room(room)
	if !ok || ri.Record == nil {
		return false
	}
	var r struct {
		Parent string `json:"parent_room_id"`
	}
	_ = proto.Unmarshal(ri.Record, &r) // best effort: a record of the wrong shape leaves the field empty
	return r.Parent != ""
}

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
	if room == "" || l.st.opened[room] {
		return
	}
	l.st.open(room)
	if l.server == nil || !l.listed || !l.store.Joined(room) || !l.isThread(room) {
		return
	}
	if t := l.st.tracks[room]; t != nil && t.phase != PhaseDirect {
		return
	}
	// N91: H is the greater of the listing's latest_log_id and the
	// newest record that came live while it was direct: messages in a
	// thread move no latest_log_id (§4.2.3). From the listing's H alone,
	// C would stay behind what is shown, and the next live record would
	// cover records eviction dropped (found by the code and spec reviews).
	if ri, _ := l.store.Room(room); ri.Head > l.heads[room] {
		l.heads[room] = ri.Head
	}
	l.trackJoined(room)
	// The sidebar shows … while it loads (found by the code review).
	l.emit(RoomsUpdated{Updated: []Room{l.roomOf(room, nil)}})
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
		t = &track{tipped: tipped}
		l.st.tracks[room] = t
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
	if r := t.rec; r != nil {
		l.stopRequest(r)
		if apply {
			l.applyBuffer(r, 0)
		}
	}
	if t.delay != nil {
		t.delay.Stop()
	}
	l.st.dropLoad(l, t) // B3
	delete(l.st.tracks, room)
	l.queue = slices.DeleteFunc(l.queue, func(id string) bool { return id == room })
	l.store.SetTracked(room, false)
	l.store.SetRecovering(room, false)
}

// trackListed runs after a full room listing: joined top-level rooms are
// tracked and recover, in room_id order; a tracked room that is not
// joined now goes (docs/DESIGN.md §6.4).
func (l *loop) trackListed(joined map[string]bool) {
	for _, id := range sortedKeys(l.st.tracks) {
		if !joined[id] {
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
	for _, id := range sortedKeys(joined) {
		l.st.noteListed(id)
		l.st.markRecord(id) // N96: first seen at this listing, or kept
		if l.st.readsListed && !l.isThread(id) {
			// N96: joined since the last listing, as while disconnected.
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

// Retry runs the recovery of a failed room again, from its unchanged C
// (docs/DESIGN.md §6.5, the R key). It does nothing for a room in another
// phase, or between connections: a reconnect recovers every room. It never
// blocks: a Retry made while 16 commands wait is dropped, and the user
// presses the key again.
func (s *Session) Retry(room string) {
	select {
	case s.cmds <- func(l *loop) {
		// enqueue holds a room the server asked to wait (N65).
		// Not before this connection's listing: the auth result and the
		// listing start the recoveries (beginBuffering, trackListed).
		if l != nil && l.listed && l.phase(room) == PhaseFailed {
			l.st.tracks[room].tooLarge = false
			l.st.tracks[room].retried = true
			l.enqueue(room)
			l.pump()
		}
	}:
	default:
	}
}

// enqueue puts a room in line for a slot. It buffers from now on. A room
// whose recovery runs, or waits for a retry_after, is not queued again
// (§4.3.5: a frame during a recovery never starts another).
func (l *loop) enqueue(room string) {
	t := l.st.tracks[room]
	// A room the server asked to wait recovers when the wait is over
	// (N65): delayOver clears delay first.
	if t == nil || t.phase == PhaseRecovering || t.delay != nil || t.tooLarge {
		return
	}
	if t.rec == nil {
		t.rec = &recovery{room: room}
	}
	if t.rec.queued {
		return
	}
	t.phase = PhasePending
	t.rec.queued = true
	l.queue = append(l.queue, room)
}

// pump starts recoveries while slots are free. A recovery that completes
// at once calls pump again; that call returns, and the outer loop goes
// on, so the stack does not grow with the number of rooms.
func (l *loop) pump() {
	if l.pumping {
		return
	}
	l.pumping = true
	defer func() { l.pumping = false }()
	// The room the UI shows goes first, as the last run's room restored
	// at start (docs/DESIGN.md §8.4; slice M2.2f3); but not one that must
	// run alone (N13), which every room behind it would wait for (found by
	// the code review).
	if w := l.s.watched(); w != "" {
		if k := slices.Index(l.queue, w); k > 0 && (l.st.tracks[w] == nil || pageLimit(l.st.tracks[w]) != MinPageLimit) {
			l.queue = slices.Insert(slices.Delete(l.queue, k, k+1), 0, w)
		}
	}
	defer l.sendHeld() // B3, B4: loads held while a recovery ran alone
	for l.running+l.filling() < Slots && len(l.queue) > 0 && l.state != Closed && l.alone == nil && l.aloneLoad == nil {
		id := l.queue[0]
		t := l.st.tracks[id]
		if t == nil || t.rec == nil || !t.rec.queued {
			l.queue = l.queue[1:]
			continue
		}
		if pageLimit(t) == MinPageLimit {
			// N13: a suspect of an oversized reply at the least limit runs
			// alone, so that a close names it: after the running rooms and
			// the page loads in flight (found by the code review).
			if l.running > 0 || l.paging() {
				return
			}
			l.alone = t.rec
		}
		l.queue = l.queue[1:]
		r := t.rec
		r.queued = false
		r.slot = true
		l.running++
		if r.resend {
			r.resend = false
			l.send(r, r.req)
			continue
		}
		l.recover(t, r)
	}
}

// release gives the recovery's slot back.
func (l *loop) release(r *recovery) {
	if r.slot {
		r.slot = false
		l.running--
	}
	if l.alone == r {
		l.alone = nil
	}
}

// tip returns the room's newest segment.
func (l *loop) tip(room string) (store.Segment, bool) {
	segs := l.store.Segments(room)
	if len(segs) == 0 {
		return store.Segment{}, false
	}
	return segs[len(segs)-1], true
}

// recover is Recover(room) of docs/DESIGN.md §6.4, steps 1 to 4; the
// replies continue it in page.
func (l *loop) recover(t *track, r *recovery) {
	room := r.room
	t.phase = PhaseRecovering
	l.store.SetRecovering(room, true)
	// Live records applied while the room was failed count, as buffered
	// ones do: every record above the frame's H arrived live since.
	r.top = max(r.top, t.seen)
	t.seen = 0
	r.pages, r.gap, r.cap = 0, false, 0
	if cp := l.s.cfg.PageCap; cp != nil {
		// B5: fixed when the run starts; watching the room later does
		// not change it.
		r.cap = max(cp(room), 0)
	}
	ri, _ := l.store.Room(room)
	// H: the latest_log_id of the newest room record frame on this
	// connection; without one, the head (§4.3.5 step 2). A latest_log_id
	// from an earlier frame may lie below C, which live records moved.
	var framed bool
	r.h, framed = l.heads[room]
	if !framed {
		r.h = ri.Head
	}
	f := ri.Floor
	tip, ok := l.tip(room)
	// Step 1 (N3): a frame's head below C is another log. The room starts
	// over as a new one.
	// After an overflow H is the head (V-P-4), and forward pages may have
	// moved C past the frame's H (I2d): the check would reset a room that
	// is fine. It applies only to an H that a frame gave.
	if ok && framed && t.minH == 0 && r.h < tip.Hi {
		l.store.ResetRoom(room)
		l.st.restartRead(room) // another log: R was the old one's
		l.st.dropLoad(l, t)    // B3: its rows went
		t.tipped = false
		ok = false
		l.emit(RoomRestarted{RoomID: room})
	}
	// V-P-4: H reaches every record a full buffer dropped, so the pages
	// bring them back. Raised after step 1, which compares the frame's H.
	r.h = max(r.h, t.minH)
	// Step 2: history between C and F was discarded (§4.3.5).
	if ok && f > tip.Hi+1 {
		l.store.Trim(room, f)
		l.store.MarkDiscarded(room)
		l.st.noteCleared(room, "floor-past-checkpoint")
		ok = false
	}
	switch {
	case ok && tip.Hi < r.h:
		// Step 3: forward from C + 1 to H.
		l.forward(r, max(tip.Hi+1, f))
	case ok:
		l.complete(t, r)
	default:
		l.fromNothing(t, r)
	}
}

// fromNothing starts a room without a tip, by the start mode (step 4).
func (l *loop) fromNothing(t *track, r *recovery) {
	ri, _ := l.store.Room(r.room)
	f := ri.Floor
	mode := l.s.cfg.Start
	if t.tipped {
		mode = l.s.cfg.Rebuild
	}
	switch {
	case f > r.h:
		r.lo = f // nothing retrievable (history_log_id null)
		l.complete(t, r)
	case r.h == 0:
		// No head is known: nothing to ask for. The tip is empty until a
		// live record or a frame gives one.
		r.lo = 1
		l.complete(t, r)
	case mode == StartAtHead && t.dropLo > 0 && t.dropLo <= r.h:
		// V-P-4: the records a full buffer dropped came after the start;
		// they are paged forward, as they would have applied.
		r.lo = t.dropLo
		l.forward(r, r.lo)
	case mode == StartAtHead:
		r.lo = r.h + 1 // N63
		l.complete(t, r)
	case mode == StartFromFloor:
		r.lo = max(f, 1)
		l.forward(r, r.lo)
	default:
		r.newest = true
		l.send(r, proto.History{RoomID: r.room, Before: r.h.String(), Limit: pageLimit(t)})
	}
}

// forward requests the next forward page, or completes when after is
// past H.
func (l *loop) forward(r *recovery, after store.LogID) {
	if after > r.h {
		l.complete(l.st.tracks[r.room], r)
		return
	}
	r.newest = false
	l.send(r, proto.History{RoomID: r.room, After: after.String(), Before: r.h.String(), Limit: pageLimit(l.st.tracks[r.room])})
}

// send writes a history request; a reply or a timeout continues.
func (l *loop) send(r *recovery, req proto.History) {
	r.req = req
	// A repeat after retry_after keeps the id (§1.2).
	id := r.lastID
	r.lastID = ""
	call, err := l.request(id, proto.MethodHistory, req)
	if err != nil {
		// The connection is going; its end returns the room to pending.
		return
	}
	r.reqID = call.ID
	l.byReq[call.ID] = r
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	id = call.ID
	r.timer = time.AfterFunc(ReadTimeout, func() { h.post(historyTimeoutMsg{r, id}) })
}

// stopRequest forgets the recovery's request in flight, its timer, and its
// slot.
func (l *loop) stopRequest(r *recovery) {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if r.reqID != "" {
		delete(l.byReq, r.reqID)
		l.conn.Forget(r.reqID)
		r.reqID = ""
	}
	r.queued = false
	l.release(r)
}

// current reports whether r is still its room's running recovery.
func (l *loop) current(r *recovery) bool {
	t := l.st.tracks[r.room]
	return t != nil && t.rec == r && t.phase == PhaseRecovering
}

// historyTimeout: no reply within ReadTimeout fails the room (P-m3).
func (l *loop) historyTimeout(m historyTimeoutMsg) {
	if m.rec.reqID != m.id || !l.current(m.rec) {
		return
	}
	l.stopRequest(m.rec)
	l.fail(m.rec, "no reply to a history request")
}

// historyReply continues a recovery with the reply to its request.
func (l *loop) historyReply(r *recovery, res jsontext.Value, err error) {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	delete(l.byReq, r.reqID)
	reqID := r.reqID
	r.reqID = ""
	if !l.current(r) {
		return
	}
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) && pe.Code == proto.CodeRetryAfter {
			d, _ := pe.RetryAfter()
			l.retryAfter(r, reqID, ClampRetryAfter(d))
			return
		}
		reason := "a history request failed"
		if pe != nil {
			reason = "the server refused a history request"
			if pe.Message != "" {
				reason += ": " + pe.Message
			}
		}
		l.release(r)
		l.fail(r, reason)
		return
	}
	hr, derr := proto.DecodeResult[proto.HistoryResult](res)
	if derr != nil {
		l.release(r)
		l.fail(r, "invalid history page")
		return
	}
	l.page(r, &hr)
}

// N65: a retry_after reply to a history request. A short wait keeps the
// room buffering and asks again with the same request; a long one shows
// the room's live records meanwhile (the room is failed with a "delayed"
// reason) and runs Recover again when it is over. After MaxWaits replies
// in a row the room fails.
func (l *loop) retryAfter(r *recovery, reqID string, d time.Duration) {
	t := l.st.tracks[r.room]
	t.waits++
	if t.waits > MaxWaits {
		t.waits = 0
		l.fail(r, fmt.Sprintf("the server asked to wait %d times in a row", MaxWaits+1))
		return
	}
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	if d > ShortWait {
		room := r.room
		l.failWith(r, RoomRecovery{RoomID: room, Phase: PhaseFailed,
			Reason: "history delayed by the server", RetryIn: d})
		t.delayed = true
		if t.delay != nil {
			t.delay.Stop()
		}
		t.delay = time.AfterFunc(d, func() { h.post(delayOverMsg{room, t}) })
		return
	}
	// The slot goes to another room meanwhile.
	l.release(r)
	r.waiting, r.lastID = true, reqID
	r.timer = time.AfterFunc(d, func() { h.post(retryWaitMsg{r}) })
	l.pump()
}

// delayOver ends a long retry_after wait: a room still failed recovers.
func (l *loop) delayOver(m delayOverMsg) {
	if m.t.delay == nil || l.st.tracks[m.room] != m.t {
		return
	}
	m.t.delay = nil
	if m.t.phase == PhaseFailed {
		l.enqueue(m.room)
		l.pump()
	}
}

// retryWait ends a retry_after wait: the room asks again when a slot is
// free, ahead of rooms that did not start yet.
func (l *loop) retryWait(m retryWaitMsg) {
	r := m.rec
	t := l.st.tracks[r.room]
	if t == nil || t.rec != r || !r.waiting {
		return
	}
	r.timer = nil
	// An overflow during the wait cleared lastID: the room starts over
	// with a new request, now that the wait is over (V-P-4).
	r.waiting, r.resend, r.queued = false, r.lastID != "", true
	l.queue = append([]string{r.room}, l.queue...)
	l.pump()
}

// page applies one valid page and takes the next step (docs/DESIGN.md
// §6.4 steps 3 and 4).
func (l *loop) page(r *recovery, res *proto.HistoryResult) {
	t := l.st.tracks[r.room]
	p, err := store.ValidatePage(res, r.req)
	if err != nil {
		l.release(r)
		l.fail(r, err.Error())
		return
	}
	if !r.newest {
		after, _ := proto.ParseLogID(r.req.After)
		if p.Bound > after {
			// Overtaken (step 3): the history from after on was discarded.
			// The page is ignored; the room is cleared and starts again.
			l.store.RaiseFloor(r.room, p.Bound)
			l.store.Trim(r.room, p.Bound)
			l.store.MarkDiscarded(r.room)
			l.st.noteCleared(r.room, "overtaken")
			l.fromNothing(t, r)
			return
		}
	}
	// ValidatePage passed on this res and req above, so ApplyHistoryWith
	// cannot fail.
	_, _, _ = l.store.ApplyHistoryWith(res, r.req, l.applyMessage)
	l.floors()
	// N85: memberships in history (a reconnect's catch-up) change who a
	// room is named after (found by the code review).
	l.resendPeople(roomIDs(res.Memberships.V))
	if r.newest {
		ri, _ := l.store.Room(r.room)
		if p.More {
			r.lo = p.First
		} else {
			r.lo = max(ri.Floor, 1) // also for an empty slice
		}
		l.complete(t, r)
		return
	}
	if !p.More {
		// The last forward page counts against the cap too, which step 7
		// shares (B4; found by the code review).
		r.pages++
		l.complete(t, r)
		return
	}
	// N67, I2d (G5): C moves to the page's last_log_id. Every record of the
	// slice [after, last] is applied: §4.3.2, the slice runs forward
	// without a hole and its bounds are taken before compaction. So I1
	// holds up to it; a run that ends now resumes from the next page.
	lo := r.lo
	if tip, ok := l.tip(r.room); ok {
		lo = tip.Hi + 1
	}
	l.store.Cover(r.room, lo, p.Last)
	l.moved(r.room)
	r.pages++
	if r.cap > 0 && r.pages >= r.cap {
		// I2c (decision 3): the forward fill ends at this page's
		// last_log_id, which C reached (I2d). The newest page becomes a
		// new tip [lo, H], and C reaches H at completion (step 5). A gap
		// lies between the two segments until the UI loads it.
		r.newest, r.gap = true, true
		l.send(r, proto.History{RoomID: r.room, Before: r.h.String(), Limit: pageLimit(t)})
		return
	}
	// §4.3.2: the next position comes from last_log_id, never from a
	// record.
	l.forward(r, p.Last+1)
}

// complete is step 5 and 6: the buffer applies, C becomes the greatest
// of H and the buffered log_ids, and the room is live.
func (l *loop) complete(t *track, r *recovery) {
	room := r.room
	l.release(r)
	// §4.3.5 step 2, N15: only buffered records above H apply. The pages
	// brought the rest, and eviction may have trimmed them since: applying
	// them again would deliver them twice, below every segment.
	l.applyBuffer(r, r.h)
	c := max(r.h, r.top)
	if tip, ok := l.tip(room); ok && !r.gap {
		c = max(c, tip.Hi)
		l.store.Cover(room, tip.Hi+1, c)
	} else {
		lo := max(r.lo, 1)
		if c >= lo || c+1 == lo {
			l.store.Cover(room, lo, c)
		} else {
			// F above H + 1: an empty tip at F.
			l.store.Cover(room, lo, lo-1)
		}
	}
	// Step 6 (N5): records below a floor that grew meanwhile go. A floor
	// past C (a frame during the recovery) leaves an empty tip at F, so
	// live records keep moving C.
	ri, _ := l.store.Room(room)
	if ri.Floor > 0 {
		l.store.Trim(room, ri.Floor)
		if _, ok := l.tip(room); !ok {
			l.store.Cover(room, ri.Floor, ri.Floor-1)
		}
	}
	wasFailed := t.failed
	t.phase, t.tipped, t.rec, t.failed, t.waits, t.delayed, t.retried = PhaseLive, true, nil, false, 0, false, false
	t.minH, t.dropLo, t.limit = 0, 0, 0
	l.store.SetRecovering(room, false)
	l.store.SetFailed(room, false)
	l.moved(room)
	if wasFailed {
		l.emit(RoomRecovery{RoomID: room, Phase: PhaseLive})
	}
	l.emit(RoomRecovered{RoomID: room})
	l.startFill(t, r)
	// A frame during the recovery reported a head past C: the records
	// between were not delivered live. Recover again; a page load waits
	// for that recovery (B3, found by the code review).
	if tip, ok := l.tip(room); ok && l.heads[room] > tip.Hi {
		l.enqueue(room)
	}
	// pump starts the next recoveries, then sends a load asked meanwhile
	// (B3) or step 7 (sendHeld), unless a recovery runs alone (N13).
	l.pump()
}

// moved reports the room's C when it changed (Config.Checkpoints). A
// room without a tip reports nothing: a saved value that lags is safe
// (I3).
//
// Once the session's context is done, emit may have dropped a
// MessageApplied, so nothing is reported: a checkpoint must never pass a
// record that was not delivered (I3).
func (l *loop) moved(room string) {
	t := l.tracked(room)
	if t == nil || l.ctx.Err() != nil {
		return
	}
	tip, ok := l.tip(room)
	if !ok || tip.Hi == t.reported {
		return
	}
	t.reported = tip.Hi
	if l.st.known != nil {
		l.knownOf(l.st.userID)[room] = tip.Hi
	}
	if l.s.cfg.Checkpoints {
		l.emit(CheckpointMoved{UserID: l.st.userID, RoomID: room, C: tip.Hi})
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
	// A room left already forgot its R (leftRead); one a full listing
	// no longer names gets here first (§4.2.1).
	l.st.forgetRead(room, "not-listed")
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
	if l.s.cfg.Positions == nil && !l.s.cfg.Checkpoints {
		return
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
		l.store.Cover(id, c0+1, c0)
		// tipped: history discarded past C0 rebuilds from the floor
		// (Config.Rebuild), as after any clear.
		l.st.tracks[id] = &track{phase: PhasePending, tipped: true, reported: c0, rec: &recovery{room: id}}
		l.store.SetTracked(id, true)
	}
}

// Reasons of RoomRecovery failures that tests and callers may compare.
const (
	// OverflowReason: a fourth buffer overflow (docs/DESIGN.md §6.3).
	OverflowReason = "too many changes arrive to catch up"
	// TooLargeReason: a page at MinPageLimit was above the read limit
	// (N13, P-m8).
	TooLargeReason = "a history record is too large for this client"
)

// fail is the failure outcome of docs/DESIGN.md §6.5: the buffer applies,
// C stays, and the room is failed until a frame, Retry, or a reconnect
// runs Recover again.
func (l *loop) fail(r *recovery, reason string) {
	l.failWith(r, RoomRecovery{RoomID: r.room, Phase: PhaseFailed, Reason: reason})
}

// failWith fails the room and reports ev, once until a recovery completes.
func (l *loop) failWith(r *recovery, ev RoomRecovery) {
	t := l.st.tracks[r.room]
	reason := ev.Reason
	l.release(r)
	l.applyBuffer(r, 0)
	again := t.failed && !t.retried
	t.phase, t.rec, t.failed, t.retried = PhaseFailed, nil, true, false
	l.store.SetRecovering(r.room, false)
	l.store.SetFailed(r.room, true)
	l.s.log.Info("recovery failed", "room_id", r.room, "reason", reason)
	if !again || ev.NoRetry || (t.delayed && ev.RetryIn == 0) {
		// Reported once until a recovery completes; each room record frame
		// tries again, and a repeat goes to the debug log only. A failure
		// after a reported delay is reported too.
		l.emit(ev)
	}
	if ev.RetryIn == 0 {
		t.delayed = false
	}
	l.pump()
}

// applyBuffer applies the buffered records in arrival order, except the
// message and reaction records at or below upTo (0: none). Records below
// the floor are dropped by the store (N5, N15).
func (l *loop) applyBuffer(r *recovery, upTo store.LogID) {
	buf := r.buf
	r.buf = nil
	for _, b := range buf {
		if b.lg > 0 && b.lg <= upTo {
			continue
		}
		if b.reactions {
			l.store.ApplyReactions(b.raw)
		} else {
			l.applyMessage(b.raw)
		}
	}
	l.floors()
}

// counted notes a live record of the room at lg: in phase live it moves C
// (I2b); while buffering it raises the C that completion reaches.
func (l *loop) counted(room string, lg store.LogID) {
	t := l.tracked(room)
	if t == nil || lg == 0 {
		return
	}
	switch t.phase {
	case PhaseLive:
		if tip, ok := l.tip(room); ok && lg > tip.Hi {
			l.store.Cover(room, tip.Hi+1, lg)
			l.moved(room)
		}
	case PhasePending, PhaseRecovering:
		if r := l.buffering(room); r != nil {
			r.top = max(r.top, lg)
		}
	case PhaseFailed:
		t.seen = max(t.seen, lg)
	}
}

// floors trims each room whose floor rose (N5). A live room whose floor
// passed C + 1 lost history it had not seen: it is cleared and recovers
// again (§4.3.5 last paragraph). A buffering room trims when its recovery
// completes.
func (l *loop) floors() {
	for _, id := range l.store.FloorsRaised() {
		ri, _ := l.store.Room(id)
		t := l.tracked(id)
		switch {
		case t != nil && (t.phase == PhasePending || t.phase == PhaseRecovering):
		case t != nil && t.phase == PhaseLive:
			// A room frame cannot get here with F > C + 1: its F is at most
			// latest + 1, and a head above C already started a recovery. A
			// server-wide floor can (a history page without room_id, N6).
			if tip, ok := l.tip(id); ok && ri.Floor > tip.Hi+1 {
				l.store.Trim(id, ri.Floor)
				l.store.MarkDiscarded(id)
				l.st.noteCleared(id, "floor-past-checkpoint")
				l.enqueue(id)
				continue
			}
			l.store.Trim(id, ri.Floor)
		default:
			l.store.Trim(id, ri.Floor)
		}
	}
	l.pump()
}

// liveMessage routes a message notification with a message_id: buffered
// when its room buffers, else applied. Its log_id counts for its room and,
// for a move, for the room it left (docs/DESIGN.md §6.3).
func (l *loop) liveMessage(m *proto.Message, raw jsontext.Value) {
	lg, _ := proto.ParseLogID(m.LogID)
	moved := m.PrevRoomID != "" && m.PrevRoomID != m.RoomID
	r := l.buffering(m.RoomID)
	if r != nil {
		r.buf = append(r.buf, buffered{lg: lg, raw: raw})
		r.noteLow(lg)
		if moved {
			// N66: the move counts for the room it left too, which may be
			// live: it applies now, or that room's C passes a record it
			// does not hold. The buffered copy applies again as a no-op.
			l.applyMessage(raw)
		}
	} else {
		l.liveApply(m, raw)
	}
	l.counted(m.RoomID, lg)
	if moved {
		l.counted(m.PrevRoomID, lg)
	}
	if r != nil && len(r.buf) > BufferMax {
		l.overflow(r)
	}
}

// liveReactions routes a reactions notification (§4.7).
func (l *loop) liveReactions(raw jsontext.Value) {
	var h struct {
		LogID  string `json:"log_id"`
		RoomID string `json:"room_id"`
	}
	if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil {
		return
	}
	lg, _ := proto.ParseLogID(h.LogID)
	r := l.buffering(h.RoomID)
	if r != nil {
		r.buf = append(r.buf, buffered{reactions: true, lg: lg, raw: raw})
		r.noteLow(lg)
	} else {
		l.store.ApplyReactions(raw)
	}
	l.counted(h.RoomID, lg)
	if r != nil && len(r.buf) > BufferMax {
		l.overflow(r)
	}
}

// noteLow keeps the least log_id buffered since the last overflow.
func (r *recovery) noteLow(lg store.LogID) {
	if lg > 0 && (r.low == 0 || lg < r.low) {
		r.low = lg
	}
}

// overflow drops a buffer past BufferMax records and restarts the room's
// recovery from its unchanged C, with H at or above every dropped record
// (docs/DESIGN.md §6.3, V-P-4): r.top counted them, also the dropped ones.
// The room stays buffering, so C cannot pass them before the pages bring
// them back. The fourth overflow fails the recovery; a failed room
// buffers nothing.
func (l *loop) overflow(r *recovery) {
	t := l.st.tracks[r.room]
	t.minH = max(t.minH, r.top)
	if r.low > 0 && (t.dropLo == 0 || r.low < t.dropLo) {
		t.dropLo = r.low
	}
	r.low = 0
	r.restarts++
	if r.restarts > MaxRestarts {
		l.stopRequest(r)
		r.waiting, r.resend, r.lastID = false, false, ""
		// docs/DESIGN.md §6.5: the buffer applies, and C stays.
		l.fail(r, OverflowReason)
		return
	}
	r.buf = nil
	l.s.log.Info("recovery restarted", "room_id", r.room, "reason", "buffer full", "restarts", r.restarts)
	if r.waiting {
		// The server asked to wait (N65): the restart waits too. Its
		// request is new, so it does not repeat the old id (§1.2).
		r.lastID = ""
		return
	}
	if t.phase != PhaseRecovering {
		return // pending: its recovery starts later, with H >= minH
	}
	l.stopRequest(r)
	r.resend, r.lastID = false, ""
	r.queued = true
	l.queue = append([]string{r.room}, l.queue...)
	l.pump()
}

// noteHeads remembers the latest_log_id of each room record in a frame of
// this connection: the H of a recovery (§4.3.5 step 2).
func (l *loop) noteHeads(recs []jsontext.Value) {
	for _, raw := range recs {
		var h struct {
			RoomID string `json:"room_id"`
			Latest string `json:"latest_log_id"`
		}
		if proto.Unmarshal(raw, &h) != nil {
			continue
		}
		if lg, err := proto.ParseLogID(h.Latest); err == nil && lg > 0 {
			l.heads[h.RoomID] = lg
		}
	}
}

// untrackAll stops tracking every room, applying their buffers: the
// connection went live without a listing or without history.
func (l *loop) untrackAll() {
	for _, id := range sortedKeys(l.st.tracks) {
		l.untrack(id, true)
	}
}

// liveRoomUpdate applies a room_update (§4.2.3). Its room records and
// memberships apply at once in every phase: nothing a recovery does undoes
// them (ResetRoom and Trim keep records and member state), so buffering
// them would change nothing; their log_ids count as buffered ones
// (docs/DESIGN.md §6.3). Then: joined rooms are tracked, left ones go
// (P-m9), and a room record frame that reports a head above C starts a
// recovery, compared after the frame's own records counted (V-P-7).
func (l *loop) liveRoomUpdate(u proto.RoomUpdate) {
	l.store.ApplyRoomUpdate(u)
	// N136: the joined rooms' members merge before the frame's users.
	renamed := slices.Concat(l.noteMembers(u.Joined), l.noteNames(u.Users), l.noteJoiners(u.Memberships))
	l.capUsers()
	l.noteHeads(slices.Concat(u.Joined, u.Updated))
	recs := slices.Concat(u.Joined, u.Updated, u.Memberships)
	for _, raw := range recs {
		var h struct {
			LogID  string `json:"log_id"`
			RoomID string `json:"room_id"`
		}
		if proto.Unmarshal(raw, &h) == nil {
			lg, _ := proto.ParseLogID(h.LogID)
			l.counted(h.RoomID, lg)
		}
	}
	left := roomIDs(u.Left)
	for _, id := range left {
		// docs/DESIGN.md §6.4 "Leaving": stop the recovery, drop the
		// buffer, and forget its messages, segments, and C; a later join
		// starts as a new room.
		tracked := l.tracked(id) != nil
		// R goes with the room, tracked or not (found by the code
		// review): a later join counts all it holds.
		l.st.leftRead(id, "left") // §4.2.3
		l.untrack(id, false)
		l.store.ResetRoom(id)
		delete(l.heads, id)
		if tracked {
			l.forget(id)
		}
	}
	for _, id := range roomIDs(u.Updated) {
		// A thread made while running comes as updated (§4.2.3): its
		// title, parent and head, as a listing logs them.
		if !slices.Contains(left, id) {
			l.st.noteListed(id)
			l.st.markRecord(id) // N96: a thread made while running
		}
	}
	if l.listed {
		for _, id := range roomIDs(u.Joined) {
			// N39: a room in both joined and left is left.
			if !slices.Contains(left, id) {
				l.st.noteListed(id)
				l.st.markRecord(id) // N96
				if l.st.readsListed && !l.isThread(id) {
					// N96: all it holds is unread. A thread is read as
					// before: it recovers when you open it.
					l.st.joinedRead(id)
				}
				l.st.listed(id)
				l.trackJoined(id)
			}
		}
	}
	// After the tracking above, so each room's Tracked is current.
	ev := RoomsUpdated{Joined: l.roomsOf(u.Joined, left...), Updated: l.roomsOf(u.Updated, left...), Left: left}
	// N85: a membership, or a new name in users, changes the name of a
	// room named after its people.
	sent := roomIDs(slices.Concat(u.Joined, u.Updated, u.Left))
	for _, id := range slices.Concat(roomIDs(u.Memberships), renamed) {
		if !slices.Contains(sent, id) {
			if r := l.roomOf(id, nil); namedByPeople(r) {
				ev.Updated = append(ev.Updated, r)
				sent = append(sent, id)
			}
		}
	}
	if len(ev.Joined)+len(ev.Updated)+len(ev.Left) > 0 {
		l.emit(ev)
	}
	for _, id := range roomIDs(slices.Concat(u.Joined, u.Updated)) {
		t := l.tracked(id)
		if t == nil {
			continue
		}
		switch t.phase {
		case PhaseFailed:
			// docs/DESIGN.md §6.5: the next room record frame runs Recover,
			// unless the server asked to wait (enqueue, N65).
			l.enqueue(id)
		case PhaseLive:
			if tip, ok := l.tip(id); ok && l.heads[id] > tip.Hi {
				// Live delivery missed something.
				l.enqueue(id)
			}
		}
	}
	l.floors()
}

// roomIDs returns the valid room_id of each object of list.
func roomIDs(list []jsontext.Value) []string {
	var out []string
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) {
			out = append(out, h.RoomID)
		}
	}
	return out
}
