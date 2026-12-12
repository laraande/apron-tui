package client

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Page loads after a recovery (docs/DESIGN.md §6.4 LoadOlder, LoadNewer,
// LoadGap; slice M2.4a1): one page per call, at most one load per room
// (B6). Every function here runs on the session loop, or between
// connections with no loop.

// Side is where a gap row is loaded from (docs/DESIGN.md §6.4, V-UX-5).
type Side int

const (
	// FromAbove: reading down to the gap row, the default for Enter:
	// LoadNewer of the segment above it, whose rows continue above the
	// gap row.
	FromAbove Side = iota
	// FromBelow: scrolling up into the gap row: LoadOlder of the segment
	// below it, whose rows grow on top of it, below the gap row.
	FromBelow
)

// PageLoad is the watched room's page load in its RoomView: one in flight
// (or waiting for the room to be live, B3), or the last one, which failed
// (B1). The UI words it (slice M2.4a2). An ask held during the server's
// wait after a load of the room failed on retry_after is a load, not
// Failed, whose RetryAt is when it is sent (M2.4a2 B8).
type PageLoad struct {
	// Row is the row the load is for: a gap row's From, or 0 for the
	// older row.
	Row store.LogID
	// Older: the load pages backward (LoadOlder); else forward
	// (LoadNewer).
	Older bool
	// Failed: the load failed and nothing changed (B1); the next ask of
	// the row tries again. Reason says why, as a recovery's failures do;
	// Message is the server's message, if any; RetryIn is the wait of a
	// retry_after longer than ShortWait, or of the fourth in a row (B2).
	// Message is server text, and
	// Reason may quote server values: neither is screen-safe, so the UI
	// passes both through internal/sanitize before display (§3.5.2, §5.4).
	Failed  bool
	Reason  string
	Message string
	RetryIn time.Duration
	// RetryAt is when the wait of RetryIn ends; zero once it is over. Until
	// then an ask of the room's rows is held and sent when it ends (B2,
	// N65): on a load that is not Failed, that ask (M2.4a2 B8). Between
	// connections nothing zeroes it: a RetryAt in the past is a wait that
	// is over.
	RetryAt time.Time
}

// pageLoad is one room's page load, asked or running.
type pageLoad struct {
	room  string
	older bool
	// seg names the segment it loads from: older, its Lo; newer, its Hi.
	seg store.LogID
	row store.LogID // the row: a gap's From, 0 for the older row
	// auto: a page of step 7 (track.fill), not asked by the UI.
	auto bool

	req     proto.History
	reqID   string // "" while held
	lastID  string // the id a retry_after answered: sent again (§1.2)
	timer   *time.Timer
	waiting bool // a short retry_after wait runs (B2)
	// sends counts the writes of the request: a timeout names the one it
	// guards, since a retry_after sends again with the same id (§1.2).
	sends int
}

// held reports a load that waits to be sent (B3).
func (p *pageLoad) held() bool { return p.reqID == "" && !p.waiting }

type (
	pageTimeoutMsg struct {
		p  *pageLoad
		id string
		n  int // the send it guards (pageLoad.sends); 0 for none
	}
	pageWaitMsg struct{ p *pageLoad }
	// pageUntilMsg: the wait of a load that failed on retry_after is over
	// (B2, N65).
	pageUntilMsg struct {
		room string
		at   time.Time
	}
)

// LoadOlder loads one page older than the room's segment that starts at
// lo, 0 for the oldest segment (scrolling to the top) (docs/DESIGN.md
// §6.4). It does nothing on a room that is not tracked, whose start is
// reached, past CanLoadOlder, or while a load of the room runs (B6). It
// never blocks: an ask made while 16 commands wait is dropped, and the UI
// asks again.
func (s *Session) LoadOlder(room string, lo store.LogID) {
	s.askLoad(room, func(segs []store.Segment) (int, bool) {
		if lo == 0 {
			return 0, len(segs) > 0
		}
		return segIndex(segs, func(g store.Segment) bool { return g.Lo == lo })
	}, true)
}

// LoadNewer loads one page forward from the room's segment that ends at
// hi, toward the next newer segment (docs/DESIGN.md §6.4). The tip has
// none: it does nothing for it.
func (s *Session) LoadNewer(room string, hi store.LogID) {
	s.askLoad(room, func(segs []store.Segment) (int, bool) {
		return segIndex(segs, func(g store.Segment) bool { return g.Hi == hi })
	}, false)
}

// LoadGap loads one page of the gap row whose From is from, from the side
// the user came (docs/DESIGN.md §6.4 LoadGap, V-UX-5).
func (s *Session) LoadGap(room string, from store.LogID, side Side) {
	s.askLoad(room, func(segs []store.Segment) (int, bool) {
		i, ok := segIndex(segs, func(g store.Segment) bool { return g.Hi+1 == from })
		if !ok || i+1 >= len(segs) {
			return 0, false
		}
		if side == FromBelow {
			return i + 1, true
		}
		return i, true
	}, side == FromBelow)
}

func segIndex(segs []store.Segment, f func(store.Segment) bool) (int, bool) {
	for i, g := range segs {
		if f(g) {
			return i, true
		}
	}
	return 0, false
}

// askLoad runs an ask on the loop, or between connections, where it is
// held (B3).
func (s *Session) askLoad(room string, pick func([]store.Segment) (int, bool), older bool) {
	select {
	case s.cmds <- func(l *loop) {
		st := s.st
		if st == nil || st.store == nil {
			return
		}
		t := st.tracks[room]
		if t == nil || t.load != nil && !t.load.held() {
			return // not tracked; or one in flight (B6)
		}
		i, ok := pick(st.store.Segments(room))
		if !ok {
			return
		}
		p, ok := st.loadAt(room, i, older)
		if !ok {
			return
		}
		// A newer ask replaces the held one (B3): it holds no request.
		// During the wait of a load that failed on retry_after, it is held
		// until the wait ends, and the view shows it, with RetryAt, in
		// place of the failure (B2, N65; M2.4a2 B8).
		t.load = p
		if !st.loadWaiting(t, time.Now()) {
			t.loadFail = nil
		}
		if l != nil {
			l.nextLoad(room)
		}
	}:
	default:
	}
}

// loadAt makes the load of segment i of the room, or false when it has
// none: a newer load needs a next segment; an older one a start not
// reached, and CanLoadOlder (docs/DESIGN.md §4.6).
func (st *sessionState) loadAt(room string, i int, older bool) (*pageLoad, bool) {
	segs := st.store.Segments(room)
	if i < 0 || i >= len(segs) {
		return nil, false
	}
	p := &pageLoad{room: room, older: older}
	if !older {
		if i+1 >= len(segs) {
			return nil, false
		}
		p.seg, p.row = segs[i].Hi, segs[i].Hi+1
		return p, true
	}
	ri, _ := st.store.Room(room)
	if segs[i].Lo <= max(ri.Floor, 1) || !st.store.CanLoadOlder(room) {
		return nil, false
	}
	p.seg = segs[i].Lo
	if i > 0 {
		p.row = segs[i-1].Hi + 1
	}
	return p, true
}

// again is p made again from the room's segments now, or false when its
// segment or its row is gone (B3).
func (st *sessionState) again(p *pageLoad) (*pageLoad, bool) {
	segs := st.store.Segments(p.room)
	i, ok := segIndex(segs, func(g store.Segment) bool {
		if p.older {
			return g.Lo == p.seg
		}
		return g.Hi == p.seg
	})
	if !ok {
		return nil, false
	}
	q, ok := st.loadAt(p.room, i, p.older)
	if !ok || q.row != p.row {
		return nil, false
	}
	q.auto = p.auto
	return q, true
}

// sendLoad writes the load's history request; a reply or a timeout
// continues (loadReply, loadTimeout).
func (l *loop) sendLoad(t *track, p *pageLoad) {
	q, ok := l.st.again(p)
	if !ok {
		t.load = nil
		return
	}
	p.seg, p.row = q.seg, q.row
	lim := l.st.loadLimit(p.room)
	if lim <= MinPageLimit {
		l.aloneLoad = p // N13: mayPage let it go alone
	}
	if p.older {
		p.req = proto.History{RoomID: p.room, Before: (p.seg - 1).String(), Limit: lim}
	} else {
		segs := l.store.Segments(p.room)
		i, _ := segIndex(segs, func(g store.Segment) bool { return g.Hi == p.seg })
		p.req = proto.History{RoomID: p.room, After: (p.seg + 1).String(), Before: (segs[i+1].Lo - 1).String(), Limit: lim}
	}
	l.writeLoad(p)
}

// loadLimit is the limit of the room's next page load (B7): PageLimit
// until a close on an oversized frame halves it, then the halved limit
// until the process ends (N13).
func (st *sessionState) loadLimit(room string) int {
	if n := st.loadLimits[room]; n > 0 {
		return n
	}
	return PageLimit
}

// writeLoad writes p.req, with the id a retry_after answered (§1.2).
func (l *loop) writeLoad(p *pageLoad) {
	id := p.lastID
	p.lastID = ""
	call, err := l.request(id, proto.MethodHistory, p.req)
	if err != nil {
		return // the connection is going: its end holds the load (B3)
	}
	p.reqID = call.ID
	p.sends++
	if l.pageReq == nil {
		l.pageReq = map[string]*pageLoad{}
	}
	l.pageReq[call.ID] = p
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	id, n := call.ID, p.sends
	p.timer = time.AfterFunc(ReadTimeout, func() { h.post(pageTimeoutMsg{p, id, n}) })
}

// stopLoad forgets the load's request in flight, its timer, and its wait.
func (l *loop) stopLoad(p *pageLoad) {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if l != nil {
		if p.reqID != "" {
			delete(l.pageReq, p.reqID)
			l.conn.Forget(p.reqID)
		}
		if l.aloneLoad == p {
			l.aloneLoad = nil // a short retry_after wait sets it again
		}
	}
	p.reqID, p.waiting, p.lastID = "", false, ""
}

// dropLoad drops the room's load, held or running, its failure, and its
// fill: the room was left or reset, history went, or the account changed
// (B3). What its loads learned goes too, the retry_after replies in a row
// and the too-large mark (B2, B7): they were of the log or the account it
// had (found by the code review). The halved limit stays: it lasts for the
// room until the process ends (B7, N13).
func (st *sessionState) dropLoad(l *loop, t *track) {
	if t.load != nil {
		if l != nil {
			l.stopLoad(t.load)
		} else if t.load.timer != nil {
			t.load.timer.Stop()
		}
	}
	t.load, t.fill, t.loadFail = nil, 0, nil
	t.loadWaits, t.loadTooLarge = 0, false
	t.loadUntil = time.Time{} // B2: B3's drops apply to the wait's held ask
	if t.untilTimer != nil {
		t.untilTimer.Stop()
		t.untilTimer = nil
	}
}

// loadWaiting reports whether the wait of a load of t that failed on
// retry_after runs at now (B2, N65). A wait that is over is forgotten,
// and the failure's RetryAt zeroed: the view shows the wait over.
// N119: the wait is the room's alone; another room's page is asked for at
// once.
func (st *sessionState) loadWaiting(t *track, now time.Time) bool {
	if t.loadUntil.IsZero() {
		return false
	}
	if now.Before(t.loadUntil) {
		return true
	}
	t.loadUntil = time.Time{}
	if t.untilTimer != nil {
		t.untilTimer.Stop()
		t.untilTimer = nil
	}
	if t.loadFail != nil {
		f := *t.loadFail // the view may hold the old one
		f.RetryAt = time.Time{}
		t.loadFail = &f
	}
	return false
}

// armUntil ends the room's retry_after wait on this loop: nextLoad then
// sends what was asked meanwhile (B2, N65). A connection that ends drops
// the timer's message; the next one arms it again (nextLoad).
func (l *loop) armUntil(room string, t *track) {
	if t.untilTimer != nil {
		t.untilTimer.Stop()
	}
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	m := pageUntilMsg{room, t.loadUntil}
	t.untilTimer = time.AfterFunc(time.Until(t.loadUntil), func() { h.post(m) })
}

// loadUntilOver: the room's retry_after wait is over (B2, N65).
func (l *loop) loadUntilOver(m pageUntilMsg) {
	t := l.st.tracks[m.room]
	if t == nil || !t.loadUntil.Equal(m.at) {
		return // dropped, or another wait
	}
	t.untilTimer = nil
	l.st.loadWaiting(t, m.at)
	l.nextLoad(m.room)
}

// nextLoad runs when the room is live and its last load ended: the held
// load is sent (B3); with none, the next page of step 7 (B4). Either
// waits while mayPage says no; sendHeld sends it later.
func (l *loop) nextLoad(room string) {
	t := l.st.tracks[room]
	if t == nil || t.phase != PhaseLive {
		return
	}
	if t.load != nil && !t.load.held() {
		return
	}
	if l.st.loadWaiting(t, time.Now()) {
		// B2, N65: the held ask, or step 7, goes when the server's wait
		// ends.
		l.armUntil(room, t)
		return
	}
	if t.load != nil {
		if !t.load.auto {
			// The ask held through a wait goes now: as an ask outside a wait
			// does (askLoad), it tries the row again, and its failure goes
			// (B1; found by the code and spec reviews).
			t.loadFail = nil
		}
		if _, ok := l.st.again(t.load); ok {
			if l.mayPage(t, t.load) {
				l.sendLoad(t, t.load)
			}
			return
		}
		// Its segment or row went (B3): step 7 runs as with none (found
		// by the code review).
		t.load = nil
	}
	l.fillStep(room, t)
}

// mayPage reports whether page load p of t may be sent now. N13: while a
// recovery or a page load at MinPageLimit runs alone, no other is: every
// request pending at a close on an oversized frame is a suspect, and the
// lone one must be named (docs/DESIGN.md §6.5; found by the code and spec
// reviews). A load at MinPageLimit itself waits until nothing else is
// pending (B7, as a recovery at it does).
func (l *loop) mayPage(t *track, p *pageLoad) bool {
	if l.alone != nil || l.aloneLoad != nil && l.aloneLoad != p {
		return false
	}
	if l.aloneLoad != p && l.st.loadLimit(p.room) <= MinPageLimit {
		return l.running == 0 && len(l.byReq) == 0 && !l.paging()
	}
	if p.auto {
		// Step 7 is part of Recover, which runs for at most Slots rooms
		// at a time (docs/DESIGN.md §6.4): a page of it takes a slot,
		// after the rooms that wait to recover (found by the code and
		// spec reviews).
		return len(l.queue) == 0 && l.running+l.filling() < Slots
	}
	return true
}

// filling counts the pages of step 7 in flight or in a short retry_after
// wait: each takes one of the Slots (mayPage, pump).
func (l *loop) filling() int {
	n := 0
	for _, t := range l.st.tracks {
		if t.load != nil && t.load.auto && !t.load.held() {
			n++
		}
	}
	return n
}

// paging reports a page load in flight or in a short retry_after wait: a
// recovery that must run alone waits for it (pump).
func (l *loop) paging() bool {
	if len(l.pageReq) > 0 {
		return true
	}
	for _, t := range l.st.tracks {
		if t.load != nil && t.load.waiting {
			return true
		}
	}
	return false
}

// sendHeld sends what mayPage held back: each live room's held load, or
// the next page of its step 7, in room_id order. pump runs it once the
// recoveries it can start are started.
func (l *loop) sendHeld() {
	for _, id := range sortedKeys(l.st.tracks) {
		if t := l.st.tracks[id]; t.load != nil && t.load.held() || t.load == nil && t.fill > 0 {
			l.nextLoad(id)
		}
	}
}

// startFill sets up step 7 after recovery r completed, "fill for unread
// counts" (docs/DESIGN.md §6.4 step 7, §4.5; B4): the tip pages older
// until it reaches the target or F, so that the unread count is exact.
// Its pages count against the cap of the recovery, with its forward pages:
// fewer than cap pages in all. Without a cap (tail) or a target, it does
// not run.
func (l *loop) startFill(t *track, r *recovery) {
	t.fill, t.fillTo = 0, 0
	target, ok := l.fillTarget(r.room)
	if !ok || r.cap <= r.pages || t.loadTooLarge {
		return
	}
	t.fill, t.fillTo = r.cap-r.pages, target
}

// fillTarget is where step 7 pages back to (B4): R + 1 for a room whose
// read cursor is known; 1 for a room joined while running, whose every
// message counts (N96); else C0 + 1 of a saved checkpoint
// (Config.Positions). With none of these, what the room holds after its
// first recovery is read (N96), and nothing needs filling.
func (l *loop) fillTarget(room string) (store.LogID, bool) {
	if rs := l.st.reads[room]; rs != nil && !rs.direct {
		return rs.r + 1, true
	}
	if l.st.joined[room] {
		return 1, true
	}
	if c0 := l.s.cfg.Positions[l.st.userID][room]; c0 > 0 {
		return c0 + 1, true
	}
	return 0, false
}

// fillStep sends the next page of step 7: LoadOlder of the tip while its
// lo is above max(target, F) and the store can hold more (CanLoadOlder).
// It ends the fill otherwise, and when a segment lies below the tip: step
// 7 never pages into a gap a capped recovery left, and the count stays a
// lower bound until the user loads it (B4, decision 3, V-P-5).
func (l *loop) fillStep(room string, t *track) {
	if t.fill <= 0 {
		return
	}
	segs := l.store.Segments(room)
	ri, _ := l.store.Room(room)
	if len(segs) != 1 || segs[0].Lo <= max(t.fillTo, ri.Floor) {
		t.fill = 0
		return
	}
	p, ok := l.st.loadAt(room, 0, true)
	if !ok {
		t.fill = 0
		return
	}
	p.auto = true
	if !l.mayPage(t, p) {
		return // sendHeld sends it
	}
	t.fill--
	t.load = p
	l.sendLoad(t, p)
}

// loadTimeout: no reply within ReadTimeout fails the load (B1), or holds
// it while its room recovers, as a reply then would (B3). A timeout
// of an earlier send, posted as its reply came, names the same id after a
// retry_after, but not the same send (found by the spec review).
func (l *loop) loadTimeout(m pageTimeoutMsg) {
	if m.p.reqID != m.id || m.n != m.p.sends {
		return
	}
	t := l.st.tracks[m.p.room]
	l.stopLoad(m.p)
	if t == nil || t.load != m.p {
		return
	}
	if t.phase != PhaseLive {
		// A recovery started while the load ran: as for a reply then
		// (loadReply), the load is held, or dropped for a page of step 7
		// (B3, docs/DESIGN.md §6.5; found by the spec review).
		if m.p.auto {
			t.load = nil
		}
		l.pump()
		return
	}
	l.failLoad(t, m.p, PageLoad{Reason: "no reply to a history request"})
}

// loadWait ends a short retry_after wait: the same request goes again,
// with the same id (B2, §1.2), once the room is live.
func (l *loop) loadWait(m pageWaitMsg) {
	p := m.p
	t := l.st.tracks[p.room]
	if t == nil || t.load != p || !p.waiting {
		return
	}
	p.timer, p.waiting = nil, false
	if t.phase != PhaseLive || !l.mayPage(t, p) {
		p.lastID = "" // held: sent anew once live (B3), or by sendHeld
		if p.auto && t.phase != PhaseLive {
			// A recovery started during the wait: a page of step 7 goes,
			// the recovery running its own, as in loadReply (docs/DESIGN.md
			// §6.5; found by the code review).
			t.load = nil
		}
		if l.aloneLoad == p {
			l.aloneLoad = nil
		}
		// Held, it no longer takes a slot (filling): what waits for one
		// goes on (found by the code review).
		l.pump()
		return
	}
	if _, ok := l.st.again(p); !ok {
		if l.aloneLoad == p {
			l.aloneLoad = nil
		}
		t.load = nil
		l.pump()
		return
	}
	l.writeLoad(p)
}

// loadReply continues a load with the reply to its request.
func (l *loop) loadReply(p *pageLoad, res jsontext.Value, err error) {
	reqID := p.reqID
	l.stopLoad(p)
	t := l.st.tracks[p.room]
	if t == nil || t.load != p {
		return
	}
	if t.phase != PhaseLive {
		// A recovery started while the load ran (a frame reported a head
		// past C): loads run only while the room is live (docs/DESIGN.md
		// §6.4, B3). The reply is not applied; the load is held, to be
		// sent again once the room is live, and a page of step 7 goes, the
		// recovery running its own (found by the code review).
		if p.auto {
			t.load = nil
		}
		l.pump()
		return
	}
	if err != nil {
		var pe *proto.Error
		if errors.As(err, &pe) && pe.Code == proto.CodeRetryAfter {
			d, _ := pe.RetryAfter()
			l.loadRetryAfter(t, p, reqID, ClampRetryAfter(d))
			return
		}
		f := PageLoad{Reason: "a history request failed"}
		if pe != nil {
			f.Reason, f.Message = "the server refused a history request", pe.Message
		}
		l.failLoad(t, p, f)
		return
	}
	hr, derr := proto.DecodeResult[proto.HistoryResult](res)
	if derr != nil {
		l.failLoad(t, p, PageLoad{Reason: "invalid history page"})
		return
	}
	pg, verr := store.ValidatePage(&hr, p.req) // docs/DESIGN.md §6.5
	if verr != nil {
		l.failLoad(t, p, PageLoad{Reason: verr.Error()})
		return
	}
	// B7, N13: the halved limit stays for the room until the process ends.
	t.load, t.loadWaits, t.loadTooLarge = nil, 0, false
	if t.loadFail != nil && t.loadFail.Row == p.row {
		// B1: the row loaded, a page of step 7 too: its failure is over
		// (found by the code and spec reviews).
		t.loadFail = nil
	}
	if _, ok := l.st.again(p); !ok {
		// Its segment changed meanwhile (a recovery's trim or reset): the
		// page would cover what it does not continue.
		l.pump()
		return
	}
	l.applyLoad(p, &hr, pg)
	l.pump()
}

// applyLoad applies a valid page of p and records its coverage
// (docs/DESIGN.md §6.4 LoadOlder, LoadNewer), before Evict runs (§4.6).
func (l *loop) applyLoad(p *pageLoad, res *proto.HistoryResult, pg store.Page) {
	room := p.room
	after, _ := proto.ParseLogID(p.req.After)
	before, _ := proto.ParseLogID(p.req.Before)
	if !p.older && pg.Bound > after {
		// Overtaken, as in step 3: the history from after on was
		// discarded. The page is ignored and the room is trimmed at the
		// bound (floors), with the discarded row; a tip the floor passed
		// is cleared and recovers again.
		l.store.RaiseFloor(room, pg.Bound)
		l.store.MarkDiscarded(room)
		l.st.noteCleared(room, "overtaken")
		l.floors()
		return
	}
	// ValidatePage passed on this res and req (loadReply), so
	// ApplyHistoryWith cannot fail.
	_, _, _ = l.store.ApplyHistoryWith(res, p.req, l.applyMessage)
	// N85: memberships change who a room is named after.
	l.resendPeople(roomIDs(res.Memberships.V))
	ri, _ := l.store.Room(room)
	if p.older {
		// I1: the slice runs back from before without a hole (§4.3.2);
		// with more: false, or reaching F, nothing older is retained.
		lo := max(ri.Floor, 1)
		if pg.More && pg.First > lo {
			lo = pg.First
		}
		if lo <= before {
			l.store.Cover(room, lo, before)
		}
	} else {
		hi := before
		if pg.More {
			hi = pg.Last
		}
		l.store.Cover(room, after, hi) // touching the next, they merge (UX-8)
	}
	l.floors()
}

// loadRetryAfter: B2, as N65 for a recovery. A wait up to ShortWait asks
// again with the same request and id; a longer one, or the fourth reply
// in a row for the room's loads, fails the load with the wait.
func (l *loop) loadRetryAfter(t *track, p *pageLoad, reqID string, d time.Duration) {
	t.loadWaits++
	if t.loadWaits > MaxWaits {
		t.loadWaits = 0
		l.failLoad(t, p, PageLoad{Reason: fmt.Sprintf("the server asked to wait %d times in a row", MaxWaits+1), RetryIn: d})
		return
	}
	if d > ShortWait {
		l.failLoad(t, p, PageLoad{Reason: "history delayed by the server", RetryIn: d})
		return
	}
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	p.waiting, p.lastID = true, reqID
	if p.req.Limit <= MinPageLimit {
		l.aloneLoad = p // N13: it still runs alone through the wait
	}
	p.timer = time.AfterFunc(d, func() { h.post(pageWaitMsg{p}) })
}

// failLoad is B1: the room stays live, nothing shown changes, C stays, and
// the RoomView carries the failure until the row is asked again. A page of
// step 7 stops the fill and is only logged: nobody asked for it.
func (l *loop) failLoad(t *track, p *pageLoad, f PageLoad) {
	l.stopLoad(p)
	t.load = nil
	if f.RetryIn == 0 {
		// B2: a reply that is not a retry_after (an error, an invalid
		// page), or none, ends the retry_after replies in a row; a long
		// wait is one of them (found by the code review).
		t.loadWaits = 0
	}
	l.s.log.Info("page load failed", "room_id", p.room, "reason", f.Reason)
	if f.RetryIn > 0 {
		// B2, N65: the room remembers when the server's wait ends; an ask
		// before then is held and sent when it ends.
		t.loadUntil = time.Now().Add(f.RetryIn)
		f.RetryAt = t.loadUntil
		l.armUntil(p.room, t)
	}
	if p.auto {
		// Its slot is free: what waits for one goes on (found by the code
		// review).
		t.fill = 0
	} else {
		f.Row, f.Older, f.Failed = p.row, p.older, true
		t.loadFail = &f
	}
	l.pump()
}

// holdLoads runs when a connection ends: each load in flight or waiting is
// held, to be sent once its room is live again (B3); after a close on an
// oversized frame its room's load limit halves first (B7, N13). A page of
// step 7 goes: the next recovery runs its own.
func (l *loop) holdLoads(tooBig bool, pending int) {
	for _, id := range sortedKeys(l.st.tracks) {
		t := l.st.tracks[id]
		p := t.load
		if p == nil {
			continue
		}
		sent := p.reqID != ""
		l.stopLoad(p)
		if tooBig && sent {
			if p.req.Limit <= MinPageLimit && pending <= 1 {
				// One record is larger than the client accepts: held, it
				// would close every connection.
				l.s.log.Info("history record too large", "room_id", id, "limit", p.req.Limit)
				t.loadTooLarge = true // N13: step 7 does not ask for it again
				l.failLoad(t, p, PageLoad{Reason: TooLargeReason})
				continue
			}
			if l.st.loadLimits == nil {
				l.st.loadLimits = map[string]int{}
			}
			l.st.loadLimits[id] = max(p.req.Limit/2, MinPageLimit)
			l.s.log.Info("page load limit halved", "room_id", id, "limit", l.st.loadLimits[id])
		}
		if p.auto {
			t.load, t.fill = nil, 0
		}
	}
	clear(l.pageReq)
}

// syncLoading tells the store whether a page load of the room in view
// runs, sent or in a short retry_after wait, before each Evict: its middle
// trim waits meanwhile, as for a recovery (SetRecovering), since a cut in
// the segment a load extends would break it (N92, slice M2.4c B9). A load
// held is not running; only the room in view is ever trimmed in the
// middle.
func (l *loop) syncLoading() {
	if room := l.store.ViewRoom(); room != "" {
		t := l.st.tracks[room]
		l.store.SetLoading(room, t != nil && t.load != nil && !t.load.held())
	}
}

// loadView is the room's PageLoad for its RoomView, when its row is among
// rows: a load whose row went shows nothing. During the wait of a load
// that failed on retry_after, the user's or step 7's, an ask held until
// the wait ends shows as that load with RetryAt, not Failed, rather than
// an earlier failure (slice M2.4a2 B8, C4/P2); with none held, the
// failure shows, with when the wait ends (B2, N65). It only reads: ending
// the wait here would forget it before its timer's message is handled,
// and the ask held until then would never be sent (found by the code
// review).
func (st *sessionState) loadView(room string, rows []ViewRow) *PageLoad {
	t := st.tracks[room]
	if t == nil {
		return nil
	}
	waiting := !t.loadUntil.IsZero() && time.Now().Before(t.loadUntil)
	var vs []PageLoad
	if t.load != nil {
		v := PageLoad{Row: t.load.row, Older: t.load.older}
		if waiting && t.load.held() {
			v.RetryAt = t.loadUntil // B8: sent when the server's wait ends
		}
		vs = append(vs, v)
	}
	if t.loadFail != nil {
		f := *t.loadFail
		if !waiting {
			f.RetryAt = time.Time{} // the wait is over
		}
		vs = append(vs, f)
	}
	for _, v := range vs {
		for _, r := range rows {
			if v.Row == 0 && r.Kind == store.RowOlder || v.Row != 0 && r.Kind == store.RowGap && r.From == v.Row {
				return &v
			}
		}
	}
	return nil
}
