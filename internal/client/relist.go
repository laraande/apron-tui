package client

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The relist of one dropped room (docs/DESIGN.md §5.3, §6.4; spec 4.2.1's
// room_id filter): a joined room the store dropped past the room limit
// keeps no record, so a Watch, your own join, or the parent of an own or
// watched thread asks the server for that one room: room_list {room_id,
// members: true}, no filter. The connection stays Live, the outbox keeps
// writing, and the listing, the other rooms and their read state are not
// touched: the room's record is applied as a room_update of that one room
// would be, forced past the limit as a watched or own room is. No outcome
// ends the connection. Every function here runs on the loop goroutine.

const (
	// relistSlots is how many one-room relists are in flight at once; the
	// rest wait in a first-in queue of at most relistQueueMax rooms.
	relistSlots    = 4
	relistQueueMax = 64
	// relistSteps is how many parent steps one ask may take: a thread
	// whose parent is dropped asks for the parent first, and so on up.
	relistSteps = 8
	// relistWaiterMax is how many rooms wait on one pending relist, and
	// relistHeldMax how many held replies wait on all of them: a server
	// that answers a thread with a new parent each time cannot grow them.
	// relistHeldBytesMax bounds the raw size of the held records together:
	// a frame may carry up to ReadLimit. Past any of the three, the thread
	// is applied alone, forced, as a failed parent step does.
	relistWaiterMax    = 64
	relistHeldMax      = 256
	relistHeldBytesMax = 16 << 20
)

// relistParams are the params of a one-room relist. Fixed order, so a
// retry repeats the bytes (spec 1.2).
type relistParams struct {
	RoomID  string `json:"room_id"`
	Members bool   `json:"members"`
}

// relistReq is one room's relist: queued, in flight, or waiting to be
// sent again.
type relistReq struct {
	room string
	// origin is the room the user asked for: a parent step keeps it, so a
	// give-up names it (a request nobody asked for has none: Debug only).
	origin string
	id     string // the request id, kept by the second try (spec 1.2); "" before the first send
	steps  int    // parent steps from the room the user asked for
	sent   int    // tries written: 1, then 2 after a retry
	timer  *time.Timer
	gen    int  // counts the timer's armings, so that a stale timeout is told apart
	retry  bool // waits for the retry wait to end, then sends again
	// waiters are what happens when this room settles: a room that waits
	// for it as its parent.
	waiters []relistWaiter
}

// relistWaiter is a room that waits for the parent a relist asks for: a
// joined thread with no row that adopt then gives one, or the reply for a
// thread that is applied then (held).
type relistWaiter struct {
	room   string
	origin string // the ask the room belongs to
	steps  int    // the room's own parent steps
	held   *relistHeld
}

// key is the room the waiter stands for, and whether it is a held record.
func (w relistWaiter) key() [2]string {
	if w.held != nil {
		return [2]string{w.held.room, "held"}
	}
	return [2]string{w.room, ""}
}

// relistHeld is the record of a thread whose parent has no row yet: applied
// after the parent settles, its own waiters after it. The reply's users
// were applied at once.
type relistHeld struct {
	room string
	rec  jsontext.Value
	then []relistWaiter
}

// relistState is what the loop keeps of its connection's relists.
type relistState struct {
	byRoom map[string]*relistReq // queued or in flight
	byID   map[string]*relistReq // in flight, or waiting to be sent again
	queue  []*relistReq
	// off: unsupported or denied came: no more relists on this connection.
	off bool
	// waitEnd is when the latest retry wait ends: nothing is sent before.
	waitEnd time.Time
	wake    *time.Timer
	// manyTold: a reply that named other rooms was logged. capTold: so was
	// the end of asking at the cap of relisted.
	manyTold, capTold bool
	// held counts the held replies of every pending request, heldBytes
	// their records' raw size.
	held, heldBytes int
}

// adoptCtx is what adopt hands to adoptParent: the room the user asked for
// and the parent steps already taken, so the bound of relistSteps holds
// along a chain of parents the store holds.
type adoptCtx struct {
	origin string
	steps  int
}

type (
	// relistTimeoutMsg ends the wait for a relist's reply.
	relistTimeoutMsg struct {
		r   *relistReq
		gen int
	}
	// relistWakeMsg ends a retry wait.
	relistWakeMsg struct{}
)

// relistOK reports whether a one-room relist may be asked now: the store
// and a listing on this connection, `rooms`, and no refusal.
func (l *loop) relistOK() bool {
	return l.store != nil && l.listed && l.server != nil && l.server.HasCapability("rooms") && !l.rl.off
}

// askRelist asks for room's record once, at most once per room until a
// full listing comes: a frame or a join repeated for a dropped room is a
// cost a server could drive. fresh: a new Watch asks again. It reports
// whether a request for room is pending after it.
func (l *loop) askRelist(room string, fresh bool) bool {
	return l.relistAsk(room, room, 0, fresh, nil)
}

// relistAsk is askRelist with the steps already taken and a waiter for the
// room's settling.
func (l *loop) relistAsk(room, origin string, steps int, fresh bool, w *relistWaiter) bool {
	if !l.relistOK() || !proto.ValidOpaqueID(room) {
		return false
	}
	rs := &l.rl
	if r := rs.byRoom[room]; r != nil {
		return l.relistWait(r, w)
	}
	if !fresh && l.relisted[room] {
		return false
	}
	if !fresh && len(l.relisted) >= l.st.side.limit()+droppedExtra {
		// relisted is bounded: a server that changes a thread's parent in
		// every frame cannot grow it.
		if !rs.capTold {
			rs.capTold = true
			l.s.log.Debug("one-room relist not asked: too many rooms asked since the listing", "limit", l.st.side.limit()+droppedExtra)
		}
		return false
	}
	if steps > relistSteps {
		l.relistWarn(origin, "gave up asking the server for the parents of "+origin)
		return false
	}
	if len(rs.queue) >= relistQueueMax {
		l.s.log.Debug("one-room relist dropped: too many wait", "limit", relistQueueMax)
		return false
	}
	r := &relistReq{room: room, origin: origin, steps: steps}
	if !l.relistWait(r, w) {
		return false
	}
	if rs.byRoom == nil {
		rs.byRoom, rs.byID = map[string]*relistReq{}, map[string]*relistReq{}
	}
	if l.relisted == nil {
		l.relisted = map[string]bool{}
	}
	l.relisted[room] = true
	rs.byRoom[room] = r
	rs.queue = append(rs.queue, r)
	l.relistPump()
	return true
}

// relistWait lets w wait for r: one waiter per room, at most relistWaiterMax
// on a request and relistHeldMax held replies, relistHeldBytesMax bytes of
// them, in all. false when it cannot.
func (l *loop) relistWait(r *relistReq, w *relistWaiter) bool {
	if w == nil {
		return true
	}
	for _, o := range r.waiters {
		if o.key() == w.key() {
			if w.held != nil {
				l.relistMergeHeld(o.held, w.held, false)
			}
			return true // one per room
		}
	}
	if len(r.waiters) >= relistWaiterMax {
		return false
	}
	if w.held != nil {
		if l.rl.held >= relistHeldMax || l.rl.heldBytes+len(w.held.rec) > relistHeldBytesMax {
			return false
		}
		l.rl.held++
		l.rl.heldBytes += len(w.held.rec)
	}
	r.waiters = append(r.waiters, *w)
	return true
}

// relistMergeHeld folds the held record n of a room into the one o already
// waits with: the newer record replaces the older, unless that would pass
// relistHeldBytesMax (n was not counted yet: counted false), and what waits
// behind either waits behind the one kept, a nested record of a room both
// hold merged the same way. rl.held and rl.heldBytes stay exact: what
// is dropped is released.
func (l *loop) relistMergeHeld(o, n *relistHeld, counted bool) {
	rs := &l.rl
	switch {
	case counted:
		// both counted: one of the two records goes, the newer stays.
		rs.heldBytes = max(rs.heldBytes-len(o.rec), 0)
		rs.held = max(rs.held-1, 0)
		o.rec = n.rec
	case rs.heldBytes+len(n.rec)-len(o.rec) <= relistHeldBytesMax:
		rs.heldBytes += len(n.rec) - len(o.rec)
		o.rec = n.rec
	}
	for _, x := range n.then {
		i := slices.IndexFunc(o.then, func(y relistWaiter) bool { return y.key() == x.key() })
		switch {
		case i < 0:
			o.then = append(o.then, x)
		case x.held != nil:
			l.relistMergeHeld(o.then[i].held, x.held, true)
		}
	}
}

// relistWarn says that asking for what the user asked for failed: a Warning
// naming that room, or a Debug line for a request nobody asked for.
func (l *loop) relistWarn(origin, text string) {
	if origin == "" {
		l.s.log.Debug("one-room relist failed", "reason", text)
		return
	}
	l.emit(Warning{Text: text})
}

// relistPump sends the queued relists while there are free slots, once the
// connection is Live and no retry wait runs.
func (l *loop) relistPump() {
	rs := &l.rl
	if len(rs.queue) == 0 && len(rs.byID) == 0 {
		return
	}
	if !l.relistOK() {
		l.forgetRelists()
		return
	}
	if l.state != Live || time.Now().Before(rs.waitEnd) {
		return
	}
	for len(rs.byID) < relistSlots && len(rs.queue) > 0 {
		r := rs.queue[0]
		rs.queue = rs.queue[1:]
		l.relistSend(r)
	}
}

// relistSend writes r's request: a new id for the first try, the same one
// for the second (spec 1.2).
func (l *loop) relistSend(r *relistReq) {
	call, err := l.request(r.id, proto.MethodRoomList, relistParams{RoomID: r.room, Members: true})
	if err != nil {
		// The write failed: the connection is going, and its end says so.
		l.s.log.Debug("one-room relist not written", "err", err.Error())
		l.relistDone(r)
		return
	}
	r.id, r.retry = call.ID, false
	r.sent++
	l.rl.byID[r.id] = r
	r.gen++
	gen := r.gen
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	r.timer = time.AfterFunc(NotJoinedTimeout, func() { h.post(relistTimeoutMsg{r, gen}) })
}

// relistDone takes r off the pending ones. The room stays in relisted.
func (l *loop) relistDone(r *relistReq) {
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	if l.rl.byRoom[r.room] == r {
		delete(l.rl.byRoom, r.room)
	}
	if r.id != "" && l.rl.byID[r.id] == r {
		delete(l.rl.byID, r.id)
	}
}

// forgetRelists forgets every relist: the queue, the requests in flight and
// the timers; a late reply is dropped. A full listing supersedes them, as
// does the loss of `rooms`.
func (l *loop) forgetRelists() {
	rs := &l.rl
	for _, r := range rs.byRoom {
		if r.timer != nil {
			r.timer.Stop()
		}
	}
	for id, r := range rs.byID {
		if r.timer != nil {
			r.timer.Stop()
		}
		if l.conn != nil {
			l.conn.Forget(id)
		}
	}
	if rs.wake != nil {
		rs.wake.Stop()
		rs.wake = nil
	}
	rs.byRoom, rs.byID, rs.queue, rs.waitEnd = nil, nil, nil, time.Time{}
	rs.held, rs.heldBytes, rs.capTold = 0, 0, false
}

// takeWaiters takes what waits on every pending request but except.
func (l *loop) takeWaiters(except *relistReq) []relistWaiter {
	rs := &l.rl
	var ws []relistWaiter
	for _, room := range sortedKeys(rs.byRoom) {
		if r := rs.byRoom[room]; r != nil && r != except {
			ws = append(ws, r.waiters...)
			r.waiters = nil
		}
	}
	return ws
}

// abandonRelists ends every relist when no full listing supersedes them (no
// more relists, or the connection is not Live): the records held for
// threads are applied alone, then the rest is forgotten. A full listing
// names every room and drops them (forgetRelists).
func (l *loop) abandonRelists() {
	ws := l.takeWaiters(nil)
	l.forgetRelists()
	l.relistSettle(ws)
}

// stopRelists stops the timers of a connection that ends.
func (l *loop) stopRelists() {
	for _, r := range l.rl.byID {
		if r.timer != nil {
			r.timer.Stop()
		}
	}
	if l.rl.wake != nil {
		l.rl.wake.Stop()
	}
}

// relistTimeout ends the wait for a reply: one more try after the clamped
// minimum wait, with the same id; the second timeout gives up.
func (l *loop) relistTimeout(m relistTimeoutMsg) {
	r := m.r
	if l.rl.byID[r.id] != r || r.gen != m.gen || r.retry {
		return
	}
	l.relistRetry(r, MinRetryAfter, "no reply from the server")
}

// relistRetry schedules the second try after d, or gives up when it was the
// second. No relist of any room goes out until the wait is over.
func (l *loop) relistRetry(r *relistReq, d time.Duration, why string) {
	if r.sent >= 2 {
		l.relistGiveUp(r, why)
		return
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.retry = true
	l.rl.byID[r.id] = r
	rs := &l.rl
	if end := time.Now().Add(d); end.After(rs.waitEnd) {
		rs.waitEnd = end
	}
	if rs.wake != nil {
		rs.wake.Stop()
	}
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	rs.wake = time.AfterFunc(max(time.Until(rs.waitEnd), 0), func() { h.post(relistWakeMsg{}) })
}

// relistWake ends the retry wait: each request that waits for it is sent
// again with its id, then the queue goes on.
func (l *loop) relistWake() {
	rs := &l.rl
	rs.wake = nil
	if time.Now().Before(rs.waitEnd) {
		return
	}
	rs.waitEnd = time.Time{}
	if l.state != Live {
		l.abandonRelists()
		return
	}
	for _, id := range sortedKeys(rs.byID) {
		if r := rs.byID[id]; r != nil && r.retry {
			if !l.relistOK() {
				l.forgetRelists()
				return
			}
			l.relistSend(r)
		}
	}
	l.relistPump()
}

// relistReply handles the reply to a one-room relist; false when id is not
// one. No outcome ends the connection.
func (l *loop) relistReply(id string, res jsontext.Value, err error) bool {
	r := l.rl.byID[id]
	if r == nil || id == "" {
		return false
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.retry = false // an answer during the wait ends it for this room
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		switch pe.Code {
		case proto.CodeRetryAfter:
			l.relistRetry(r, clampedWait(pe), errMessage(pe))
			return true
		case proto.CodeUnsupported, proto.CodeDenied:
			// §1.1: after denied nothing is asked again; unsupported says
			// the server has no filter to give.
			l.rl.off = true
			ws := l.takeWaiters(r) // the others' held threads are applied alone
			l.relistGiveUp(r, errMessage(pe))
			l.forgetRelists()
			l.relistSettle(ws)
		case proto.CodeInvalidParams:
			// Spec 4.2.1: a room the user cannot see; spec 1.1 also uses
			// the code for a rejected value, so the room is given up on,
			// not forgotten: its position and read cursor stay.
			l.relistGiveUp(r, errMessage(pe))
		default:
			l.relistGiveUp(r, errMessage(pe))
		}
	case err != nil:
		l.relistGiveUp(r, "the reply is invalid")
	default:
		l.relistResult(r, res)
	}
	return true
}

// relistResult reads the one record the reply names for r's room. Of the
// reply only that record counts: a server that ignores the filter and names
// other rooms is not taken as a full listing (N164).
func (l *loop) relistResult(r *relistReq, res jsontext.Value) {
	if res.Kind() != '{' {
		l.relistGiveUp(r, "the reply is invalid")
		return
	}
	rl, err := proto.DecodeResult[proto.RoomListResult](res)
	if err != nil {
		l.relistGiveUp(r, "the reply is invalid")
		return
	}
	var joined, notJoined jsontext.Value
	other := false
	pick := func(list []jsontext.Value, into *jsontext.Value) {
		for _, raw := range list {
			var h struct {
				RoomID string `json:"room_id"`
			}
			if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil {
				continue
			}
			switch {
			case h.RoomID != r.room:
				other = true
			case *into == nil:
				*into = raw
			}
		}
	}
	pick(rl.Joined, &joined)
	pick(rl.NotJoined, &notJoined)
	if other && !l.rl.manyTold {
		l.rl.manyTold = true
		l.s.log.Debug("one-room relist: the reply names other rooms; only the asked room is read")
	}
	switch {
	case joined != nil:
		l.relistJoined(r, joined, rl.Users)
	default:
		l.relistGone(r, notJoined)
	}
}

// relistJoined applies the asked room's record. A thread whose parent has
// no row waits for its parent first: a parent the store holds joined is
// adopted, one it does not hold is asked for the same way.
func (l *loop) relistJoined(r *relistReq, rec jsontext.Value, users []jsontext.Value) {
	var h struct {
		LogID  jsontext.Value `json:"log_id"`
		Parent string         `json:"parent_room_id"`
	}
	_ = proto.Unmarshal(rec, &h) // best effort: the store checks the record
	if h.LogID != nil && h.LogID.Kind() != 'n' {
		var s string
		if proto.Unmarshal(h.LogID, &s) != nil || s == "" {
			l.relistGiveUp(r, "the record is invalid")
			return
		}
		if _, err := proto.ParseLogID(s); err != nil {
			l.relistGiveUp(r, "the record is invalid")
			return
		}
	}
	l.relistDone(r)
	if p := h.Parent; p != "" && p != r.room && l.st.side.rows[p] == nil {
		w := relistWaiter{held: &relistHeld{room: r.room, rec: rec, then: r.waiters}}
		if l.store.Joined(p) {
			l.adoptWith(r.origin, r.steps+1, p)
			// the parent waits for its own parent's relist: the thread
			// waits behind it, and is not applied before it.
			if l.st.side.rows[p] == nil && l.store.Joined(p) && l.relistWaitBehind(p, &w) {
				l.noteUsers(users)
				return
			}
		} else if _, held := l.store.Room(p); !held {
			if l.relistAsk(p, r.origin, r.steps+1, false, &w) {
				l.noteUsers(users) // the record alone is held
				return             // applied when the parent settles
			}
		}
	}
	l.relistApply(r.room, rec, users)
	l.relistSettle(r.waiters)
}

// noteUsers applies the users of a reply whose record is held.
func (l *loop) noteUsers(users []jsontext.Value) {
	if len(users) > 0 {
		l.liveRoomUpdate(proto.RoomUpdate{Users: users})
	}
}

// relistWaitBehind makes w wait behind the room's waiter on a pending
// request, so it settles after the room has its row. false when no request
// holds one.
func (l *loop) relistWaitBehind(room string, w *relistWaiter) bool {
	for _, id := range sortedKeys(l.rl.byRoom) {
		q := l.rl.byRoom[id]
		for _, o := range q.waiters {
			if o.held == nil && o.room == room {
				return l.relistWait(q, w)
			}
		}
	}
	return false
}

// relistApply applies the record of a joined room as a room_update of that
// one room, which the limit does not refuse: nothing of a listing changes.
func (l *loop) relistApply(room string, rec jsontext.Value, users []jsontext.Value) {
	sb := &l.st.side
	sb.force = room
	defer func() { sb.force = "" }()
	l.liveRoomUpdate(proto.RoomUpdate{Joined: []jsontext.Value{rec}, Users: users})
}

// relistGone settles a room the server no longer shows as joined: not_joined
// (its record is stored) or in neither array. It is
// forgotten as a left room is, and a watched or own room says so.
func (l *loop) relistGone(r *relistReq, notJoined jsontext.Value) {
	l.relistDone(r)
	if notJoined != nil {
		l.store.ApplyRoomList(proto.RoomListResult{NotJoined: []jsontext.Value{notJoined}})
	}
	// the record is built by the JSON encoder: a valid opaque id may hold
	// runes strconv.Quote writes as escapes JSON lacks (U+F0000).
	left, err := json.Marshal(struct {
		RoomID string `json:"room_id"`
	}{r.room})
	if err == nil {
		l.liveRoomUpdate(proto.RoomUpdate{Left: []jsontext.Value{left}})
	}
	if r.steps == 0 {
		l.relistWarn(r.origin, r.room+" is no longer joined on the server")
	}
	l.relistSettle(r.waiters)
	l.relistPump()
}

// relistGiveUp ends r without an answer for its room: one Warning with the
// server's words, no more tries. relisted keeps the room.
func (l *loop) relistGiveUp(r *relistReq, why string) {
	l.relistDone(r)
	if l.conn != nil && r.id != "" {
		l.conn.Forget(r.id)
	}
	text := "could not get " + r.origin + " from the server"
	if r.room != r.origin {
		text = "could not get " + r.origin + " from the server (its parent " + r.room + ")"
	}
	if why != "" {
		text += ": " + why
	}
	l.relistWarn(r.origin, text)
	l.relistSettle(r.waiters)
	l.relistPump()
}

// relistSettle runs what waited for a room: the replies held for its threads
// are applied, the threads held in the store adopted.
func (l *loop) relistSettle(ws []relistWaiter) {
	for _, w := range ws {
		if w.held != nil {
			l.rl.held = max(l.rl.held-1, 0)
			l.rl.heldBytes = max(l.rl.heldBytes-len(w.held.rec), 0)
			l.relistApply(w.held.room, w.held.rec, nil)
			l.relistSettle(w.held.then)
		} else if w.room != "" {
			l.adoptWith(w.origin, w.steps, w.room)
		}
	}
	l.sendRooms()
	l.relistPump()
}
