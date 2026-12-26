package client

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Slots is how many rooms recover at once (docs/DESIGN.md §6.4).
const Slots = 4

// PageLimit is the limit of each history request (docs/DESIGN.md §6.4).
const PageLimit = 200

// MinPageLimit is the least limit that halving reaches (N13,
// docs/DESIGN.md §6.5).
const MinPageLimit = 10

// N65: a retry_after wait up to ShortWait keeps the room buffering; a
// longer one shows its live records meanwhile. After MaxWaits replies in a
// row without a completion the room fails.
const (
	ShortWait = 5 * time.Second
	MaxWaits  = 3
)

// recovery is one room's Recover on one connection.
type recovery struct {
	room string
	// buf holds the live message and reaction records that arrived while
	// the room was pending or recovering, in arrival order.
	buf []buffered
	// bytes is the raw size of buf, counted in sessionState.buffered.
	bytes int
	// top is the greatest log_id of a live record of the room counted
	// while buffering, including the room records and memberships that
	// applied at once (docs/DESIGN.md §6.3): C reaches it at completion.
	top store.LogID

	h      store.LogID // H, fixed once Recover starts
	lo     store.LogID // the new tip's lo, when the room had no tip
	newest bool        // the request is the newest page (step 4)
	// historyCall is its request. During a short retry_after wait
	// (waiting) the room gave up its slot, and asks again with req, and
	// the same id (§1.2), when the wait is over (docs/DESIGN.md §6.5,
	// N65).
	historyCall
	queued bool // in loop.queue
	resend bool // started again after a wait: send req, do not start over
	slot   bool // holds one of the Slots

	replied  bool        // a valid history reply came to this recovery (N13)
	restarts int         // buffer overflows on this connection (V-P-4)
	low      store.LogID // the least log_id buffered since the last overflow
	pages    int         // forward pages of this run, for the cap (I2c)
	gap      bool        // the cap was reached: the newest page is a new segment
	// refloored: a read asked for the newest page once more, since the
	// floor rose after a reply was made (readPage).
	refloored bool
	// cap is Config.PageCap of the room when this run started: 20 for the
	// room in view then, 5 for others (B5, decision 3); 0 for none.
	cap int
}

// Messages into the loop for recoveries.
type (
	historyTimeoutMsg struct {
		rec *recovery
		id  string
		n   int // the send it guards (historyCall.sends)
	}
	retryWaitMsg struct{ rec *recovery }
	// delayOverMsg ends a long retry_after wait of a failed room (N65).
	delayOverMsg struct {
		room string
		t    *track
	}
)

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
	l.forgetRoom(rep.Dropped, rep.DroppedRowless)
	if len(rep.Dropped) > 0 {
		l.markPeople() // a dropped room takes its member list; a trim none
	}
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
// was too large. One at MinPageLimit marks the room tooLarge, whether or
// not other requests were pending: the room fails with TooLargeReason,
// reported at once, and only Retry asks again (P-m8). An innocent room
// that shared the connection fails too; the retry key brings it back.
// The rule is nextLimit's, by halveAfter, which holdLoads uses for page
// loads too, and halveLate for a request that timed out on the connection
// and has no reply yet (N13).
func (l *loop) halve(r *recovery) {
	t := l.st.tracks[r.room]
	if t == nil || t.rec != r {
		return
	}
	if l.halveAfter(r.room, r.req.Limit) {
		t.tooLarge = true
		l.failWith(r, RoomRecovery{RoomID: r.room, Phase: PhaseFailed, Reason: TooLargeReason, NoRetry: true})
	}
}

// nextLimit is the one halving rule (N13, docs/DESIGN.md §6.5), for a
// history request sent with limit sent and pending when the connection
// closed on a frame above the read limit: the next request asks for half
// as many records, down to MinPageLimit. A request already at
// MinPageLimit reports giveUp: its record may be larger than the client
// accepts. A room's requests (halveAfter) and the probe (halveProbe)
// both use it; each logs its own line.
func nextLimit(sent int) (next int, giveUp bool) {
	if sent <= MinPageLimit {
		return sent, true
	}
	return max(sent/2, MinPageLimit), false
}

// halveAfter applies nextLimit to a history request of the room, a
// recovery's (halve) or a page load's (holdLoads). It halves the room's
// limit; a request already at MinPageLimit leaves the limit as it is and
// reports true: the caller gives it up with TooLargeReason, asked again
// by hand only. Callers: halve, holdLoads and halveLate (a request that
// timed out on the connection counts as pending).
func (l *loop) halveAfter(room string, sent int) (tooLarge bool) {
	next, giveUp := nextLimit(sent)
	if giveUp {
		l.s.log.Info("history record too large", "room_id", room, "limit", sent)
		return true
	}
	l.st.setLimit(room, next)
	l.s.log.Info("history limit halved", "room_id", room, "limit", next)
	return false
}

// setLimit sets the room's limit, halved by nextLimit from that of a
// request pending at a close on an oversized frame (N13). Limits change
// only when a connection ends, so every request of the room pending at
// the close was sent with the same limit: a recovery and a page load of
// the room both pending halve it once.
func (st *sessionState) setLimit(room string, next int) {
	if st.limits == nil {
		st.limits = map[string]int{}
	}
	st.limits[room] = next
}

// limit is the limit of the room's next history request, a recovery's or
// a page load's: PageLimit until a close on an oversized frame halves it,
// then the halved limit until the process ends (N13, B7).
func (st *sessionState) limit(room string) int {
	if n := st.limits[room]; n > 0 {
		return n
	}
	return PageLimit
}

// Retry runs the recovery of a failed room again, from its unchanged C
// (docs/DESIGN.md §6.5, the R key). It does nothing for a room in another
// phase, or between connections: a reconnect recovers every room. The room
// open to read is asked to be read again instead, as ReadRoom does. It never
// blocks: it answers false when 16 commands already wait and nothing was
// queued, and the user presses the key again.
func (s *Session) Retry(room string) bool {
	select {
	case s.cmds <- func(l *loop) {
		// The room open to read is read again (M3.10h).
		if room != "" && s.st != nil && s.st.reading == room {
			s.askRead(l, room)
			return
		}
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
		return true
	default:
		return false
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
	// at start (docs/DESIGN.md §8.4; slice M2.2f3).
	if w := l.s.watched(); w != "" {
		if k := slices.Index(l.queue, w); k > 0 {
			l.queue = slices.Insert(slices.Delete(l.queue, k, k+1), 0, w)
		}
	}
	defer l.sendHeld() // B3, B4: loads held for a slot
	for l.running+l.filling() < Slots && len(l.queue) > 0 && l.state != Closed {
		id := l.queue[0]
		t := l.st.tracks[id]
		if t == nil || t.rec == nil || !t.rec.queued {
			l.queue = l.queue[1:]
			continue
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
}

// tip returns the room's newest segment.
func (l *loop) tip(room string) (store.Segment, bool) {
	segs := l.store.Segments(room)
	if len(segs) == 0 {
		return store.Segment{}, false
	}
	return segs[len(segs)-1], true
}

// anotherLog reports that a room record's head h, below the position c, is
// another log's (N3), and not a stale one: no record counted for the room
// on this connection, seen the greatest, reaches c (N165). A recovery and
// the join of a room read ask it.
func anotherLog(h, seen, c store.LogID) bool { return h < c && seen < c }

// recover is Recover(room) of docs/DESIGN.md §6.4, steps 1 to 4; the
// replies continue it in page.
func (l *loop) recover(t *track, r *recovery) {
	if t.readOnly {
		l.readRecover(t, r)
		return
	}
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
	// A minH below C is no overflow's: it reaches C or more (V-P-4), so
	// a waiting room's dropped record that lies below C does not stop it.
	if ok && framed && anotherLog(r.h, t.minH, tip.Hi) {
		l.store.ResetRoom(room)
		l.st.restartRead(room)          // another log: R was the old one's
		l.st.dropLoad(l, room, t)       // B3: its rows went
		l.dropLateOf(room, true, false) // N13: of the old log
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
		l.send(r, proto.History{RoomID: r.room, Before: r.h.String(), Limit: l.st.limit(r.room)})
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
	l.send(r, proto.History{RoomID: r.room, After: after.String(), Before: r.h.String(), Limit: l.st.limit(r.room)})
}

// send writes a history request; a reply or a timeout continues. A
// repeat after retry_after keeps the id (§1.2).
func (l *loop) send(r *recovery, req proto.History) {
	r.req = req
	if !r.write(l, func(id string, n int) any { return historyTimeoutMsg{r, id, n} }) {
		// The connection is going; its end returns the room to pending.
		return
	}
	l.byReq[r.reqID] = r
}

// stopRequest forgets the recovery's request in flight, its timer, and its
// slot.
func (l *loop) stopRequest(r *recovery) {
	if id := l.stopRequestKeep(r); id != "" {
		l.forgetRequest(id)
	}
}

// stopRequestKeep is stopRequest without forgetting the id at the proto
// layer, which it returns: a timed-out request stays a suspect (noteLate).
func (l *loop) stopRequestKeep(r *recovery) string {
	r.stopTimer()
	id := r.reqID
	if id != "" {
		delete(l.byReq, id)
		r.reqID = ""
	}
	r.queued = false
	l.release(r)
	return id
}

// current reports whether r is still its room's running recovery.
func (l *loop) current(r *recovery) bool {
	t := l.st.tracks[r.room]
	return t != nil && t.rec == r && t.phase == PhaseRecovering
}

// historyTimeout: no reply within ReadTimeout fails the room (P-m3). A
// timeout of an earlier send is ignored (historyCall.guards).
func (l *loop) historyTimeout(m historyTimeoutMsg) {
	if !m.rec.guards(m.id, m.n) || !l.current(m.rec) {
		return
	}
	sent := m.rec.req.Limit
	// N13: its reply may still come, and above the read limit: it stays a
	// suspect until the reply or the close.
	if id := l.stopRequestKeep(m.rec); id != "" {
		l.noteLate(id, m.rec.room, sent, false, 0, false)
	}
	l.fail(m.rec, "no reply to a history request")
}

// historyReply continues a recovery with the reply to its request.
func (l *loop) historyReply(r *recovery, res jsontext.Value, err error) {
	r.stopTimer()
	delete(l.byReq, r.reqID)
	reqID := r.reqID
	r.reqID = ""
	if !l.current(r) {
		return
	}
	c := classifyHistory(r.req, res, err)
	t := l.st.tracks[r.room]
	switch {
	case c.kind == historyRetry:
		l.retryAfter(r, reqID, c.wait)
	case c.kind == historyFailed && t.readOnly:
		l.readRefused(t, r, c.reason, c.message)
	case c.kind == historyFailed:
		reason := c.reason
		if c.message != "" {
			reason += ": " + c.message
		}
		l.release(r)
		l.fail(r, reason)
	case t.readOnly:
		l.readPage(t, r, &c.res, c.page)
	default:
		l.page(r, &c.res, c.page)
	}
}

// N65: a retry_after reply to a history request. A short wait keeps the
// room buffering and asks again with the same request; a long one shows
// the room's live records meanwhile (the room is failed with a "delayed"
// reason) and runs Recover again when it is over. After MaxWaits replies
// in a row the room fails.
func (l *loop) retryAfter(r *recovery, reqID string, d time.Duration) {
	t := l.st.tracks[r.room]
	if t.waits.note(MaxWaits + 1) {
		t.waits = 0
		l.fail(r, fmt.Sprintf("the server asked to wait %d times in a row", MaxWaits+1))
		return
	}
	t.delayUntil = time.Now().Add(d)
	if d > ShortWait {
		room := r.room
		l.failWith(r, RoomRecovery{RoomID: room, Phase: PhaseFailed,
			Reason: "history delayed by the server", RetryIn: d})
		t.delayed = true
		l.armDelay(room, t, d)
		return
	}
	// The slot goes to another room meanwhile.
	l.release(r)
	r.waitFor(l, d, reqID, retryWaitMsg{r})
	l.pump()
}

// delayOver ends a long retry_after wait: a room still failed recovers.
func (l *loop) delayOver(m delayOverMsg) {
	if m.t.delay == nil || l.st.tracks[m.room] != m.t {
		return
	}
	m.t.delay = nil
	// Pending: a room joined during a short wait (endReadJoined).
	if m.t.phase == PhaseFailed || m.t.phase == PhasePending {
		if m.t.readOnly {
			l.store.SetFailed(m.room, false)
			l.emit(RoomReading{RoomID: m.room, State: ReadReading})
		}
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

// page applies one valid page, p from res and r.req (classifyHistory),
// and takes the next step (docs/DESIGN.md §6.4 steps 3 and 4).
func (l *loop) page(r *recovery, res *proto.HistoryResult, p store.Page) {
	t := l.st.tracks[r.room]
	r.replied = true // N13: a valid reply, within the read limit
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
	// ValidatePage passed on this res and req (classifyHistory), so
	// ApplyHistoryWith cannot fail.
	_, _, _ = l.store.ApplyHistoryWith(res, r.req, l.applyMessage)
	if len(res.Memberships.V) > 0 {
		l.markPeople()
	}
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
		l.send(r, proto.History{RoomID: r.room, Before: r.h.String(), Limit: l.st.limit(r.room)})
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
	l.noteLiveTop(room, r.top) // N165: what the buffer counted floors a later H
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
	// N13: the recovery got a history reply on this connection and
	// completed, so a request of the room that timed out was not the
	// oversized reply: it is no suspect. A completion without any reply
	// (a head at C, a floor past H) retried nothing.
	if r.replied {
		l.dropLateOf(room, true, false)
	}
	wasFailed := t.failed
	t.phase, t.tipped, t.rec, t.failed, t.waits, t.delayed, t.retried = PhaseLive, true, nil, false, 0, false, false
	t.minH, t.dropLo = 0, 0
	l.store.SetRecovering(room, false)
	l.store.SetFailed(room, false)
	// F3: the recovery loaded what was missing. N155: unless a frame
	// during it reported a head past C (below): the records between were
	// neither delivered nor loaded, so P stays until that recovery
	// completes.
	tip, tipped := l.tip(room)
	again := tipped && l.heads[room] > tip.Hi
	if !again {
		l.store.ClearMissing(room)
	}
	l.moved(room)
	if wasFailed {
		l.emit(RoomRecovery{RoomID: room, Phase: PhaseLive})
	}
	l.st.side.recovered(room)
	l.sendRooms()
	l.emit(RoomRecovered{RoomID: room})
	l.startFill(t, r)
	// A frame during the recovery reported a head past C: the records
	// between were not delivered live. Recover again; a page load waits
	// for that recovery (B3, found by the code review).
	if again {
		l.enqueue(room)
	}
	// pump starts the next recoveries, then sends a load asked meanwhile
	// (B3) or step 7 (sendHeld).
	l.pump()
}

// moved saves the room's C when it changed (Saved.SetCheckpoint, a
// thread's T; M3.1a B1), and reports it (Config.Checkpoints). A room
// without a tip reports nothing: a saved value that lags is safe (I3).
//
// Once the session's context is done, emit may have dropped a
// MessageApplied, so nothing is reported: a checkpoint must never pass a
// record that was not delivered (I3).
func (l *loop) moved(room string) {
	t := l.tracked(room)
	if t == nil || t.readOnly || l.ctx.Err() != nil {
		return
	}
	tip, ok := l.tip(room)
	if !ok || tip.Hi == t.reported {
		return
	}
	t.reported = tip.Hi
	c := tip.Hi
	if l.st.parent(room) != "" {
		c = max(c, l.st.savedCP(room)) // a thread's T never goes back
	}
	l.st.saveCheckpoint(room, c)
	if l.st.known != nil {
		l.knownOf(l.st.userID)[room] = tip.Hi
	}
	if l.s.cfg.Checkpoints {
		l.emit(CheckpointMoved{UserID: l.st.userID, RoomID: room, C: tip.Hi})
	}
}

// Reasons of RoomRecovery failures that tests and callers may compare.
const (
	// OverflowReason: a fourth buffer overflow (docs/DESIGN.md §6.3).
	OverflowReason = "too many changes arrive to catch up"
	// TooLargeReason: a request at MinPageLimit was pending, or had timed
	// out on that connection with no reply yet, when the connection closed
	// on a frame above the read limit (N13, P-m8). The
	// close does not say whose reply it was: the room's record may be too
	// large, or another request's was, and Retry asks again.
	TooLargeReason = "a history page was too large for this client"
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
	l.release(r)
	l.applyBuffer(r, 0)
	t.phase, t.rec = PhaseFailed, nil
	l.reportFailed(r.room, t, ev)
	l.pump()
}

// reportFailed marks the room failed and reports ev, once until a recovery
// completes; the row is marked each time, since a row that became tracked
// again dropped its marks. failWith and halveLate (a timed-out request at a close on an
// oversized frame, N13) share it; it leaves the phase and the recovery to
// the caller.
func (l *loop) reportFailed(room string, t *track, ev RoomRecovery) {
	if t.readOnly {
		l.readFailed(room, t, ev.Reason, "", ev.RetryIn)
		return
	}
	again := t.failed && !t.retried
	t.failed, t.retried = true, false
	l.store.SetRecovering(room, false)
	l.store.SetFailed(room, true)
	l.s.log.Info("recovery failed", "room_id", room, "reason", ev.Reason)
	l.st.side.recoveryFailed(room)
	l.sendRooms()
	if !again || ev.NoRetry || (t.delayed && ev.RetryIn == 0) {
		// Reported once until a recovery completes; each room record frame
		// tries again, and a repeat goes to the debug log only. A failure
		// after a reported delay is reported too.
		l.emit(ev)
	}
	if ev.RetryIn == 0 {
		t.delayed = false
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
		case l.st.wasRead(id):
			l.readFloor(id)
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
