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
// (B1). The UI words it (slice M2.4a2).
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
}

// held reports a load that waits to be sent (B3).
func (p *pageLoad) held() bool { return p.reqID == "" && !p.waiting }

type (
	pageTimeoutMsg struct {
		p  *pageLoad
		id string
	}
	pageWaitMsg struct{ p *pageLoad }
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
		t.load, t.loadFail = p, nil
		if l != nil && t.phase == PhaseLive {
			l.sendLoad(t, p)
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
	lim := PageLimit
	if t.loadLimit > 0 {
		lim = t.loadLimit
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

// writeLoad writes p.req, with the id a retry_after answered (§1.2).
func (l *loop) writeLoad(p *pageLoad) {
	id := p.lastID
	p.lastID = ""
	call, err := l.request(id, proto.MethodHistory, p.req)
	if err != nil {
		return // the connection is going: its end holds the load (B3)
	}
	p.reqID = call.ID
	if l.pageReq == nil {
		l.pageReq = map[string]*pageLoad{}
	}
	l.pageReq[call.ID] = p
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	id = call.ID
	p.timer = time.AfterFunc(ReadTimeout, func() { h.post(pageTimeoutMsg{p, id}) })
}

// stopLoad forgets the load's request in flight, its timer, and its wait.
func (l *loop) stopLoad(p *pageLoad) {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.reqID != "" && l != nil {
		delete(l.pageReq, p.reqID)
		l.conn.Forget(p.reqID)
	}
	p.reqID, p.waiting, p.lastID = "", false, ""
}

// dropLoad drops the room's load, held or running, its failure, and its
// fill: the room was left or reset, history went, or the account changed
// (B3).
func (st *sessionState) dropLoad(l *loop, t *track) {
	if t.load != nil {
		if l != nil {
			l.stopLoad(t.load)
		} else if t.load.timer != nil {
			t.load.timer.Stop()
		}
	}
	t.load, t.fill, t.loadFail = nil, 0, nil
}

// nextLoad runs when the room is live and its last load ended: the held
// load is sent (B3).
func (l *loop) nextLoad(room string) {
	t := l.st.tracks[room]
	if t == nil || t.phase != PhaseLive {
		return
	}
	if t.load != nil && t.load.held() {
		l.sendLoad(t, t.load)
	}
}

// loadTimeout: no reply within ReadTimeout fails the load (B1).
func (l *loop) loadTimeout(m pageTimeoutMsg) {
	if m.p.reqID != m.id {
		return
	}
	t := l.st.tracks[m.p.room]
	l.stopLoad(m.p)
	if t != nil && t.load == m.p {
		l.failLoad(t, m.p, PageLoad{Reason: "no reply to a history request"})
	}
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
	if t.phase != PhaseLive {
		p.lastID = "" // held: sent anew once live (B3)
		return
	}
	if _, ok := l.st.again(p); !ok {
		t.load = nil
		l.nextLoad(p.room)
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
	t.load, t.loadWaits, t.loadLimit = nil, 0, 0
	if _, ok := l.st.again(p); !ok {
		// Its segment changed meanwhile (a recovery's trim or reset): the
		// page would cover what it does not continue.
		l.nextLoad(p.room)
		return
	}
	l.applyLoad(p, &hr, pg)
	l.nextLoad(p.room)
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
	p.timer = time.AfterFunc(d, func() { h.post(pageWaitMsg{p}) })
}

// failLoad is B1: the room stays live, nothing shown changes, C stays, and
// the RoomView carries the failure until the row is asked again. A page of
// step 7 stops the fill and is only logged: nobody asked for it.
func (l *loop) failLoad(t *track, p *pageLoad, f PageLoad) {
	l.stopLoad(p)
	t.load = nil
	l.s.log.Info("page load failed", "room_id", p.room, "reason", f.Reason)
	if p.auto {
		t.fill = 0
		return
	}
	f.Row, f.Older, f.Failed = p.row, p.older, true
	t.loadFail = &f
	l.nextLoad(p.room)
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
				l.failLoad(t, p, PageLoad{Reason: TooLargeReason})
				continue
			}
			t.loadLimit = max(p.req.Limit/2, MinPageLimit)
			l.s.log.Info("page load limit halved", "room_id", id, "limit", t.loadLimit)
		}
		if p.auto {
			t.load, t.fill = nil, 0
		}
	}
	clear(l.pageReq)
}

// loadView is the room's PageLoad for its RoomView, when its row is among
// rows: a load whose row went shows nothing.
func (st *sessionState) loadView(room string, rows []ViewRow) *PageLoad {
	t := st.tracks[room]
	if t == nil {
		return nil
	}
	var v PageLoad
	switch {
	case t.load != nil:
		v = PageLoad{Row: t.load.row, Older: t.load.older}
	case t.loadFail != nil:
		v = *t.loadFail
	default:
		return nil
	}
	for _, r := range rows {
		if v.Row == 0 && r.Kind == store.RowOlder || v.Row != 0 && r.Kind == store.RowGap && r.From == v.Row {
			return &v
		}
	}
	return nil
}
