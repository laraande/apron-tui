package client

import (
	"maps"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The read cursor the session sends (§4.6; docs/DESIGN.md §4.5; slice
// M3.8a2, docs/briefs/M3.8a2.md): what you read here goes to the server as
// activity {room_id, read_message_id}. Only a read is sent (B1): the UI's
// Read, a mark read, or the saved cursor where the server reports an older
// one (cursor.go; B6). A read waits while it cannot go, and the newest one
// goes.

// Pacing of B2: the first read of a room goes at once, then at most one
// per room per cursorEvery, and in all rooms together at most cursorBurst.
const (
	cursorEvery = time.Second
	cursorBurst = 20
)

// Why a cursor is sent (cursor-sent in reads.log).
const (
	cursorView   = "view"
	cursorMark   = "mark"
	cursorBehind = "behind"
)

// cursorSend is what the session keeps of the cursor it sends for a room,
// for a room the store holds only (B11).
type cursorSend struct {
	// read is the newest message read here by viewing or a mark.
	read store.LogID
	// view, mark and behind are unsent positions, 0 for none: a read by
	// viewing, a mark read, and the saved cursor the server is behind of.
	// They wait for different things (B5).
	view, mark, behind store.LogID
	// conn is the greatest id written on this connection, 0 for none, and
	// at when (B2, B7).
	conn store.LogID
	at   time.Time
	// top is the greatest id written on any connection: a read never goes
	// below it (§4.6), but the saved cursor may, where the server reports
	// an older one (B6, B9).
	top store.LogID
	// unsure is an id sent as it was, not held, as in a thread not opened:
	// it may name no message, which the server refuses without a word (B7).
	// Once the room has loaded, settleSent decides whether it counts as
	// sent, or conn and top go back to sureConn and sureTop, what they were
	// before it. 0 for none.
	unsure, sureConn, sureTop store.LogID
	// covered is the saved cursor while it is a position a mark only
	// covered, which is not sent in this run (markHeld), and before what
	// was saved then. 0 for none.
	covered, before store.LogID
	// why and id are the last cursor-not-sent line, so that a read held
	// for one reason writes one (B14).
	why string
	id  store.LogID
}

// cursorSends is the sessionState's part for the cursors it sends.
type cursorSends struct {
	rooms map[string]*cursorSend
	// pending names the rooms with an unsent position, so that a turn
	// looks at those only.
	pending map[string]bool
	// block is cursorBlock's answer when the pending rooms were last
	// walked, and changed whether one was added since: while the same
	// block lasts, a turn walks none.
	block   string
	changed bool
	// sent are the times of the writes within the last cursorEvery, in all
	// rooms (B2).
	sent []time.Time
}

// cursorDueMsg: a read that waited for its second, or for the end of an
// id-less retry_after, may go (the step after the turn sends it).
type cursorDueMsg struct{}

// cursorRoom reports whether a cursor may be kept for room: the store
// holds it and, on a server with rooms, you have joined it (B1, N182).
func (st *sessionState) cursorRoom(room string) bool {
	if st.store == nil || room == "" {
		return false
	}
	_, held := st.store.Room(room)
	return held && (st.noRooms || st.store.Joined(room))
}

func (st *sessionState) sendOf(room string) *cursorSend {
	c := st.send.rooms[room]
	if c == nil {
		if st.send.rooms == nil {
			st.send.rooms, st.send.pending = map[string]*cursorSend{}, map[string]bool{}
		}
		c = &cursorSend{}
		st.send.rooms[room] = c
	}
	return c
}

// cursorRead notes that you read room up to id here, why cursorView or
// cursorMark (B1). A view of a message read before adds nothing: what was
// sent once is sent again only when the server is behind (B6); a mark
// does (B8). A room not joined is told only once the session is Live
// (sendCursors): while it lists, no room may be joined yet.
func (st *sessionState) cursorRead(room string, id store.LogID, why string) {
	if id <= 0 || room == "" || st.store == nil {
		return
	}
	if _, held := st.store.Room(room); !held {
		return
	}
	c := st.sendOf(room)
	switch {
	case why == cursorMark:
		c.mark = max(c.mark, id)
	case id > c.read:
		c.view = id
	default:
		return
	}
	c.read = max(c.read, id)
	st.pend(room)
}

// pend notes that room has an unsent position.
func (st *sessionState) pend(room string) {
	st.send.pending[room], st.send.changed = true, true
}

// notLoaded reports whether room is one whose history could be loaded and
// is not, as a thread not opened: it may hold no message, or only a few
// older ones, so what is held says nothing of what was read (B8, B9).
func (st *sessionState) notLoaded(room string) bool {
	return st.tracks[room] == nil && !st.noHistory && !st.noRooms
}

// markHeld sends and saves id, the newest message held in room (0 for
// none), for a mark read (B8). In a room not loaded the newest position
// known is saved instead, which the mark covers, so that the room opens as
// read, also after a restart; in this run that position is not sent.
func (st *sessionState) markHeld(room string, id store.LogID) {
	if st.onlyRead(room) {
		return
	}
	st.cursorRead(room, id, cursorMark)
	covered := id
	if st.notLoaded(room) {
		covered = max(covered, st.threadNewest[room])
		if rs := st.reads[room]; rs != nil {
			covered = max(covered, rs.r)
		}
	}
	before := st.savedOwn(room)
	was := st.savedRead(room)
	st.saveRead(room, covered)
	if _, held := st.store.Room(room); held && covered > id && st.savedRead(room) > was {
		c := st.sendOf(room)
		c.covered, c.before = covered, before
	}
}

// savedOwn is the room's saved cursor as what you read: the one before it
// where a mark only covered it in this run (markHeld).
func (st *sessionState) savedOwn(room string) store.LogID {
	saved := st.savedRead(room)
	if c := st.send.rooms[room]; c != nil && c.covered > 0 && c.covered == saved {
		return c.before
	}
	return saved
}

// settleSent decides an id sent while it was unsure, once room has loaded:
// where the room does not hold it and its newest message lies below it, it
// named no message and does not count as sent (B7).
func (st *sessionState) settleSent(room string, c *cursorSend) {
	if c.unsure == 0 || st.notLoaded(room) || st.loadingRoom(room) || st.failedRoom(room) {
		return
	}
	m, ok := st.store.Message(c.unsure)
	held, newest := ok && m.RoomID == room, st.store.Newest(room)
	if !held && newest == 0 {
		return // nothing to send in its place yet
	}
	if !held && newest < c.unsure {
		if c.conn == c.unsure {
			c.conn = c.sureConn
		}
		if c.top == c.unsure {
			c.top = c.sureTop
		}
	}
	c.unsure, c.sureConn, c.sureTop = 0, 0, 0
}

// wrote notes that id was written for a read of the room, at now; unsure
// as cursorSend says.
func (c *cursorSend) wrote(id store.LogID, now time.Time, unsure bool) {
	if unsure {
		// One sent on an earlier connection and not decided yet keeps what
		// was before it.
		if c.conn != c.unsure {
			c.sureConn = c.conn
		}
		if c.top != c.unsure {
			c.sureTop = c.top
		}
		c.unsure = id
	}
	c.conn, c.at, c.top, c.why, c.id = id, now, max(c.top, id), "", 0
}

// serverHas takes the server's cursor id for room: an unsent position at
// or below it is dropped (B7); and when what you read here, or what is
// saved, is newer, that is unsent again (B6), unless it was written on
// this connection (B7).
func (st *sessionState) serverHas(room string, id store.LogID) {
	if st.send.pending[room] {
		st.dropSent(room, st.send.rooms[room], id)
	}
	var read, conn store.LogID
	if c := st.send.rooms[room]; c != nil {
		if id >= c.unsure {
			c.unsure, c.sureConn, c.sureTop = 0, 0, 0 // the server took it
		}
		st.settleSent(room, c)
		read, conn = c.read, c.conn
		if id >= c.covered {
			c.covered, c.before = 0, 0 // read elsewhere up to it
		}
	}
	if mine := max(read, st.savedOwn(room)); mine > id && mine > conn && st.cursorRoom(room) {
		c := st.sendOf(room)
		c.behind = max(c.behind, mine)
		st.pend(room)
	}
}

// dropSent drops the unsent positions at or below has, which the server
// is known to have (B7), and logs the newest of them.
func (st *sessionState) dropSent(room string, c *cursorSend, has store.LogID) {
	var dropped store.LogID
	for _, p := range []*store.LogID{&c.view, &c.mark, &c.behind} {
		if *p > 0 && *p <= has {
			dropped, *p = max(dropped, *p), 0
		}
	}
	if dropped > 0 {
		st.cursorNotSent(room, c, dropped, "already-there")
	}
	if c.newest() == 0 {
		delete(st.send.pending, room)
	}
}

// newest is the newest unsent position; 0 for none.
func (c *cursorSend) newest() store.LogID { return max(c.view, c.mark, c.behind) }

// cursorNotSent writes the line for a read that waits or is dropped, once
// per read and reason (B14).
func (st *sessionState) cursorNotSent(room string, c *cursorSend, id store.LogID, reason string) {
	if c.why == reason && c.id == id {
		return
	}
	c.why, c.id = reason, id
	st.note("cursor-not-sent", "room", room, "id", id, "reason", reason)
}

// forgetSend forgets what is unsent and sent of room, with its R (B11).
func (st *sessionState) forgetSend(room string) {
	delete(st.send.rooms, room)
	delete(st.send.pending, room)
}

// cursorConnEnded forgets what belongs to the connection that ended: what
// was written on it, and the pacing.
func (st *sessionState) cursorConnEnded() {
	st.cursorNewID()
	for _, c := range st.send.rooms {
		c.at = time.Time{}
	}
	st.send.sent = nil
}

// cursorNewID forgets what was written on this connection, as the server
// may not have it for a new user_id of the same account (B11, N70). The
// pacing stays.
func (st *sessionState) cursorNewID() {
	for _, c := range st.send.rooms {
		c.conn = 0 // unsure stays, and sureConn is not used at another conn
	}
}

// cursorQuit logs what a quit leaves unsent: the next start sends it
// where the server is behind (B12).
func (st *sessionState) cursorQuit(reason string) {
	for _, room := range slices.Sorted(maps.Keys(st.send.pending)) {
		c := st.send.rooms[room]
		st.cursorNotSent(room, c, c.newest(), reason)
	}
}

// cursorBlock is why nothing can be sent on the connection l, nil between
// connections; "" when it can (B3, B4, B10; N185: invisible).
func (l *loop) cursorBlock() string {
	switch {
	case l == nil || l.state != Live:
		return "not-live"
	case !l.server.HasCapability("activity"):
		return "no-activity"
	case !l.readCursors:
		return "read-cursors-off"
	case l.invisible():
		return "invisible"
	case l.retryLeft() > 0:
		return "retry-after"
	}
	return ""
}

// invisible reports whether your chosen status is invisible, or invisible
// was asked for and neither that request nor a newer one is answered
// (B4). An unknown status is not.
// N185: whose part it is to hold such a cursor back is open.
func (l *loop) invisible() bool {
	for _, r := range l.statusReqs {
		if r.asked == StatusInvisible && r.n > l.statusAnswered {
			return true
		}
	}
	return l.st.statusKnown && l.st.status == StatusInvisible
}

// failedRoom and loadingRoom say what a read of room waits for (B5):
// "failed" is what lower asks.
func (st *sessionState) failedRoom(room string) bool {
	t := st.tracks[room]
	return t != nil && t.phase == PhaseFailed || st.store.Mode(room) == store.Failed
}

func (st *sessionState) loadingRoom(room string) bool {
	t := st.tracks[room]
	return t != nil && (t.phase == PhasePending || t.phase == PhaseRecovering)
}

// cursorID is the message of room to send for a read up to id (B9): id
// itself, unless it moved to another room since (the newest held here
// below it, 0 for none) or it is not held and above all that is held (the
// newest held). In a room not loaded an id not held goes as it is.
func (st *sessionState) cursorID(room string, id store.LogID) store.LogID {
	if m, ok := st.store.Message(id); ok {
		if m.RoomID == room {
			return id
		}
		return st.store.NewestAt(room, id)
	}
	if st.notLoaded(room) {
		return id
	}
	if n := st.store.Newest(room); n > 0 && id > n {
		return n
	}
	return id
}

// viewFirst is rooms, sorted, with view first where it is among them.
func viewFirst(rooms []string, view string) []string {
	if i := slices.Index(rooms, view); i > 0 {
		rooms = slices.Insert(slices.Delete(rooms, i, i+1), 0, view)
	}
	return rooms
}

// sendCursors writes the unsent cursors that can go now, the room in view
// first, then by room id (B2), and returns when a waiting one may go; zero
// for no such time. l is nil between connections.
func (s *Session) sendCursors(st *sessionState, l *loop) (next time.Time) {
	if len(st.send.pending) == 0 || st.store == nil || l != nil && l.cursorDead {
		return next
	}
	later := func(t time.Time) {
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	block := l.cursorBlock()
	if block == "retry-after" {
		later(l.retryAt.Add(l.retry))
	}
	if block != "" && block == st.send.block && !st.send.changed {
		return next // each has its line already
	}
	st.send.block, st.send.changed = block, false
	if s := st.send.sent; block == "" && len(s) >= cursorBurst && s[0].Add(cursorEvery).After(time.Now()) {
		return s[0].Add(cursorEvery) // none can go before
	}
	// The room in view is read once: the UI may change it meanwhile.
	for _, room := range viewFirst(slices.Sorted(maps.Keys(st.send.pending)), s.watched()) {
		c := st.send.rooms[room]
		// Not Live: the listing may not have named the room as joined yet.
		if block != "not-live" && !st.cursorRoom(room) {
			st.forgetSend(room)
			continue
		}
		st.settleSent(room, c)
		has := c.conn
		if c.unsure > 0 && has == c.unsure {
			has = c.sureConn
		}
		if sc := st.cursors[room]; sc != nil && !sc.lastVoid {
			has = max(has, sc.last) // B7; not one dropped at a restarted log
		}
		st.dropSent(room, c, has)
		id := c.newest()
		if id == 0 {
			continue
		}
		if block != "" {
			st.cursorNotSent(room, c, id, block)
			continue
		}
		// B5: a mark goes whatever the room's history does.
		why, due := cursorMark, c.mark
		failed := st.failedRoom(room)
		if !failed && c.view > due {
			why, due = cursorView, c.view
		}
		// resend: the server is behind and the saved cursor may go, so what
		// goes may be below what was sent before (B6), whichever read of
		// the room it goes with.
		resend := c.behind > 0 && !failed && !st.loadingRoom(room)
		if resend && c.behind > due {
			why, due = cursorBehind, c.behind
		}
		if due == 0 {
			if failed {
				st.cursorNotSent(room, c, id, "failed-room")
			}
			continue
		}
		now := time.Now()
		if t := c.at.Add(cursorEvery); !c.at.IsZero() && t.After(now) {
			later(t)
			continue
		}
		st.send.sent = slices.DeleteFunc(st.send.sent, func(t time.Time) bool { return !t.Add(cursorEvery).After(now) })
		if len(st.send.sent) >= cursorBurst {
			later(st.send.sent[0].Add(cursorEvery))
			continue
		}
		x := st.cursorID(room, due)
		if resend && x < c.top {
			why = cursorBehind
		}
		if x > 0 && x <= c.unsure && x > has && (!resend || x <= c.conn) {
			// B7: whether it is newer than what the server took is not known
			// before the room has loaded.
			if failed {
				st.cursorNotSent(room, c, x, "failed-room")
			}
			continue
		}
		done := []*store.LogID{&c.view, &c.mark, &c.behind}
		switch {
		case x == 0:
			st.cursorNotSent(room, c, due, "moved-away")
		case x <= has:
			st.cursorNotSent(room, c, x, "already-there")
		case !resend && x < c.top: // §4.6: only forward
			st.cursorNotSent(room, c, x, "already-there")
			done = done[:2] // the server is behind all the same (B6)
		default:
			err := l.notify(proto.MethodActivity, proto.ReadCursor{RoomID: room, ReadMessageID: x.String()})
			if err != nil {
				// Not sent: it goes on the next connection (B6). This one
				// is going.
				l.s.log.Debug("activity write failed", "err", err.Error())
				st.cursorNotSent(room, c, x, "write-failed")
				l.cursorDead = true
				return time.Time{}
			}
			st.note("cursor-sent", "room", room, "id", x, "why", why)
			_, held := st.store.Message(x)
			if !held {
				done = done[2:] // a read below it waits until it is decided
			}
			c.wrote(x, now, !held)
			st.send.sent = append(st.send.sent, now)
		}
		for _, p := range done {
			if *p <= due {
				*p = 0
			}
		}
		if c.newest() == 0 {
			delete(st.send.pending, room)
		} else {
			later(c.at.Add(cursorEvery))
		}
	}
	return next
}

// cursorStep runs after syncUnread in each turn of the loop: it sends what
// can go and arms the timer for what waits for a time.
func (l *loop) cursorStep() {
	next := l.s.sendCursors(l.st, l)
	if l.cursorDue != nil {
		if next.Equal(l.cursorAt) {
			return // armed for it already
		}
		l.cursorDue.Stop()
		l.cursorDue = nil
	}
	l.cursorAt = next
	if next.IsZero() {
		return
	}
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.cursorDue = time.AfterFunc(max(time.Until(next), 0), func() { h.post(cursorDueMsg{}) })
}
