package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/coder/websocket"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// BufferMax is the most records a room's buffer holds. One more drops the
// buffer and restarts the recovery; the recovery fails after MaxRestarts
// restarts (docs/DESIGN.md §6.3, V-P-4). The raw records in all recovery
// buffers of one session take at most BufferBytesMax together (§4.6): past
// it the buffer that holds the most overflows the same way.
const (
	BufferMax      = 10000
	BufferBytesMax = 64 << 20
	MaxRestarts    = 3
)

type buffered struct {
	reactions bool // a reactions record; else a message
	lg        store.LogID
	raw       jsontext.Value
}

// buffering returns the room's recovery when its live records buffer
// (pending or recovering), else nil.
func (l *loop) buffering(room string) *recovery {
	t := l.tracked(room)
	if t == nil || t.readOnly || (t.phase != PhasePending && t.phase != PhaseRecovering) {
		return nil
	}
	if t.rec == nil {
		t.rec = &recovery{room: room}
	}
	return t.rec
}

// buffer adds a live record to the recovery's buffer, and counts its bytes.
func (l *loop) buffer(r *recovery, b buffered) {
	r.buf = append(r.buf, b)
	r.bytes += len(b.raw)
	l.st.buffered += len(b.raw)
	r.noteLow(b.lg)
}

// takeBuffer empties the recovery's buffer and returns what it held. Every
// buffer ends here, applied or dropped, so that its bytes stop counting. r
// may be nil.
func (l *loop) takeBuffer(r *recovery) []buffered {
	if r == nil {
		return nil
	}
	buf := r.buf
	l.st.buffered -= r.bytes
	r.buf, r.bytes = nil, 0
	return buf
}

// bound enforces both limits after r took a record: the count of its own
// buffer first, then the bytes of all buffers together. The room that
// holds the most overflows then, whichever room the record is for; one is
// enough, since it holds at least as much as the record that came.
func (l *loop) bound(r *recovery) {
	if len(r.buf) > BufferMax {
		l.overflow(r)
	}
	if l.st.buffered > BufferBytesMax {
		l.overflow(l.largestBuffer())
	}
}

// largestBuffer is the recovery whose buffer holds the most bytes; of two
// that hold the same, the one with the lower room id. It walks the rooms,
// so only an overflow asks, never a record under the bound.
func (l *loop) largestBuffer() *recovery {
	var most *recovery
	for _, t := range l.st.tracks {
		l.st.bufferWalk++
		if r := t.rec; r != nil && (most == nil || r.bytes > most.bytes || r.bytes == most.bytes && r.room < most.room) {
			most = r
		}
	}
	return most
}

// beginBuffering runs when auth is written: every tracked room waits for
// its recovery, and buffers from now on (§4.3.5 step 1, docs/DESIGN.md
// §6.3).
func (l *loop) beginBuffering() {
	// One auth per connection: a second sign-in on the same connection
	// (M2.3) must not replace a recovery that holds a slot.
	for id, t := range l.st.tracks {
		if t.readOnly {
			continue // it buffers nothing: read again after the listing
		}
		if t.tooLarge {
			// N13: not requested on its own; its live records apply.
			l.takeBuffer(t.rec)
			t.phase, t.rec = PhaseFailed, nil
			continue
		}
		l.takeBuffer(t.rec)
		t.phase = PhasePending
		t.rec = &recovery{room: id}
	}
}

// endConnection runs when a connection ends: recoveries stop, their
// buffers go, and every tracked room is pending (docs/DESIGN.md §6.5
// "Disconnect during recovery"). C is unchanged.
func (l *loop) endConnection() {
	l.st.reactSent = nil // N178: the list of my sets ends with the connection (B7)
	clear(l.st.joinAnsweredRooms)
	tooBig := errors.Is(l.cause, websocket.ErrMessageTooBig)
	// Every request pending at the close is a suspect, page loads too.
	if tooBig {
		if l.probeID != "" || l.probeLateID != "" {
			l.halveProbe()
		}
		for _, id := range sortedKeys(l.byReq) {
			l.halve(l.byReq[id])
		}
		l.halveLate() // N13: requests that timed out on this connection
		l.askTooBig()
	}
	for id, t := range l.st.tracks {
		if t.rec != nil {
			t.rec.stopTimer()
		}
		l.takeBuffer(t.rec)
		if t.delay != nil {
			t.delay.Stop()
			t.delay = nil
		}
		t.rec, t.seen, t.waits, t.minH, t.dropLo = nil, 0, 0, 0, 0
		t.again = false
		t.phase = PhasePending
		if t.tooLarge {
			t.phase = PhaseFailed // N13: not recovered on its own
		}
		if l.store != nil {
			l.store.SetRecovering(id, false)
		}
	}
	l.st.dropReadWaits()
	l.queue, l.running = nil, 0
	clear(l.byReq)
	l.holdLoads(tooBig)
}

// applyBuffer applies the buffered records in arrival order, except the
// message and reaction records at or below upTo (0: none). Records below
// the floor are dropped by the store (N5, N15).
func (l *loop) applyBuffer(r *recovery, upTo store.LogID) {
	for _, b := range l.takeBuffer(r) {
		if b.lg > 0 && b.lg <= upTo {
			continue
		}
		if b.reactions {
			l.applyReactions(b.raw)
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
	if lg > 0 && room != "" && (t == nil || t.readOnly || t.phase == PhaseDirect || t.phase == PhaseLive) {
		// no recovery buffers it: a later trackJoined floors H at it (N91).
		l.noteLiveTop(room, lg)
	}
	if t == nil || t.readOnly || lg == 0 {
		return // of a room only read, only a page of history moves C (M3.10h)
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

// liveMessage routes a message notification with a message_id: buffered
// when its room buffers, else applied. Its log_id counts for its room and,
// for a move, for the room it left (docs/DESIGN.md §6.3).
func (l *loop) liveMessage(m *proto.Message, raw jsontext.Value) {
	lg, _ := proto.ParseLogID(m.LogID)
	moved := m.PrevRoomID != "" && m.PrevRoomID != m.RoomID
	r := l.buffering(m.RoomID)
	if r != nil {
		l.buffer(r, buffered{lg: lg, raw: raw})
		if moved {
			// N66: the move counts for the room it left too, which may be
			// live: it applies now, or that room's C passes a record it
			// does not hold. The buffered copy applies again as a no-op.
			l.applyDecoded(m, raw)
		}
	} else {
		l.liveApply(m, raw)
	}
	l.counted(m.RoomID, lg)
	if moved {
		l.counted(m.PrevRoomID, lg)
	}
	switch {
	case m.Transient():
	case m.From != nil && l.st.readsAs(m.From.UserID):
		l.st.ownThreadPos(m.RoomID, lg) // M3.1a B3: your own is no news
	default:
		l.st.noteThreadPos(m.RoomID, lg) // M3.1a B3: not your own message
	}
	if r != nil {
		l.bound(r)
	}
}

// reactor is the user_id of the one reaction set a live reactions record
// carries (§4.7: live broadcasts carry one element), or "" when it holds
// another number of sets or does not decode. It decodes apart from the
// record's routing, so a malformed `from` changes only whether the record
// is your own, never whether it is applied.
func reactor(raw jsontext.Value) string {
	var x struct {
		Reactions []struct {
			From struct {
				UserID string `json:"user_id"`
			} `json:"from"`
		} `json:"reactions"`
	}
	if proto.Unmarshal(raw, &x) != nil || len(x.Reactions) != 1 {
		return ""
	}
	return x.Reactions[0].From.UserID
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
	if l.waiting(h.RoomID) {
		l.noteWaitDrop(h.RoomID, lg, lg)
		return
	}
	r := l.buffering(h.RoomID)
	if r != nil {
		l.buffer(r, buffered{reactions: true, lg: lg, raw: raw})
	} else {
		l.applyReactions(raw)
	}
	l.counted(h.RoomID, lg)
	// N140: every live record past T is news, a reactions record too,
	// except your own: a live broadcast carries one element, its acting
	// user (§4.7).
	if u := reactor(raw); u != "" && l.st.readsAs(u) {
		l.st.ownThreadPos(h.RoomID, lg)
	} else {
		l.st.noteThreadPos(h.RoomID, lg)
	}
	if r != nil {
		l.bound(r)
	}
}

// noteLow keeps the least log_id buffered since the last overflow.
func (r *recovery) noteLow(lg store.LogID) {
	if lg > 0 && (r.low == 0 || lg < r.low) {
		r.low = lg
	}
}

// overflow drops a buffer past BufferMax records, or the largest one past
// BufferBytesMax, and restarts the room's recovery from its unchanged C,
// with H at or above every dropped record (docs/DESIGN.md §6.3, V-P-4):
// r.top counted them, also the dropped ones. The room stays buffering, so C
// cannot pass them before the pages bring them back. The fourth overflow
// fails the recovery; a failed room buffers nothing.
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
	l.takeBuffer(r)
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
func (l *loop) noteHeads(recs []jsontext.Value, greatest bool) {
	for _, raw := range recs {
		var h struct {
			RoomID string `json:"room_id"`
			Latest string `json:"latest_log_id"`
		}
		if proto.Unmarshal(raw, &h) != nil {
			continue
		}
		// A room only read takes no head from an updated record, which
		// for a thread may be old (§4.2.3; M3.10h).
		if !greatest && l.st.wasRead(h.RoomID) {
			continue
		}
		if lg, err := proto.ParseLogID(h.Latest); err == nil && lg > 0 {
			l.heads[h.RoomID] = lg
			l.st.headThreadPos(h.RoomID, lg, greatest) // M3.1a B3, N3
		}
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
	ended := l.endReused(u.Memberships)
	if l.store.ApplyRoomUpdate(u) {
		l.markPeople()
	} else if len(u.Joined)+len(u.Updated)+len(u.Memberships) > 0 {
		// The store compares the count of one ID; the total of the member
		// list is over all IDs of an account, and a count or a list given
		// again as it was moves its base (N35, M4.4a4 B6).
		l.st.members.changes++
	}
	// N136: the joined rooms' members merge before the frame's users.
	name, was := l.yourName()
	renamed := slices.Concat(l.noteMembers(u.Joined), l.noteNames(u.Users), l.noteJoiners(u.Memberships), l.peopleRooms(ended))
	l.noteYou(name, was)
	l.capUsers()
	l.noteHeads(u.Joined, true)
	l.noteHeads(u.Updated, false)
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
	// M3.10h: a room joined now ends its read, once the frame's records
	// counted (N165); a left one is forgotten.
	leftNow := roomIDs(u.Left)
	var joinedNow []string
	for _, id := range roomIDs(u.Joined) {
		if !slices.Contains(leftNow, id) { // N39
			l.endReadJoined(id)
			joinedNow = append(joinedNow, id)
		}
	}
	// N140: a membership record (a join or leave) past T is news.
	for _, raw := range u.Memberships {
		var h struct {
			LogID  string `json:"log_id"`
			RoomID string `json:"room_id"`
		}
		if proto.Unmarshal(raw, &h) == nil {
			lg, _ := proto.ParseLogID(h.LogID)
			l.st.noteThreadPos(h.RoomID, lg)
		}
	}
	left := roomIDs(u.Left)
	// a joined room past the room limit gets no row and is not
	// tracked: it stays joined in the store, and its messages apply as
	// those of a room outside the sidebar. A room this session joined and
	// the watched room always get a row; a thread only with its
	// parent.
	refused := l.st.side.admit(l.roomsOf(u.Joined, left...), left, l.s.watched(), l.st.joinedNoRow)
	skip := slices.Clone(left)
	var noRow []string
	for _, id := range roomIDs(u.Joined) {
		if refused[id] {
			skip = append(skip, id)
			noRow = append(noRow, id)
		}
	}
	for _, id := range noRow {
		l.store.SetRowless(id, true)
	}
	skipSet := make(map[string]bool, len(skip))
	for _, id := range skip {
		skipSet[id] = true
	}
	leftSet := make(map[string]bool, len(left))
	for _, id := range left {
		leftSet[id] = true
	}
	for _, id := range roomIDs(u.Joined) {
		if !skipSet[id] {
			l.store.SetRowless(id, false)
		}
	}
	// B5: a room without a row is joined, so not one the server
	// still offers.
	l.st.side.offerGone(noRow...)
	for _, id := range left {
		// docs/DESIGN.md §6.4 "Leaving": stop the recovery, drop the
		// buffer, and forget its messages, segments, and C; a later join
		// starts as a new room.
		// R goes with the room, tracked or not (found by the code
		// review): a later join counts all it holds.
		l.st.leftRead(id, "left") // §4.2.3
		delete(l.st.peeks, id)
		delete(l.st.joinAnsweredRooms, id)
		l.st.side.undrop(id) // left, so not a joined room with no row
		l.untrack(id, false)
		l.store.ResetRoom(id)
		delete(l.heads, id)
		// an untracked room forgets its known position too, so a
		// rejoin starts as a new room.
		l.forget(id)
	}
	for _, id := range roomIDs(u.Updated) {
		// A thread made while running comes as updated (§4.2.3): its
		// title, parent and head, as a listing logs them.
		if !leftSet[id] {
			l.st.noteListed(id)
			l.st.markRecord(id) // N96: a thread made while running
		}
	}
	if l.listed {
		for _, id := range roomIDs(u.Joined) {
			// N39: a room in both joined and left is left.
			if !skipSet[id] {
				l.st.noteListed(id)
				l.st.markRecord(id) // N96
				if l.st.readsListed && !l.isThread(id) && !l.st.wasDropped(id) {
					// N96: all it holds is unread. A thread is read as
					// before: it recovers when you open it. A room the store
					// dropped is no join.
					l.st.joinedRead(id)
				}
				l.st.side.undrop(id) // it has a row now
				l.st.listed(id)
				l.trackJoined(id)
			}
		}
	}
	// After the tracking above, so each room's Tracked is current. N39: a
	// room in both joined and left is left.
	joined, updated := l.roomsOf(u.Joined, skip...), l.roomsOf(u.Updated, left...)
	// N85: a membership, or a new name in users, changes the name of a
	// room named after its people.
	sent := roomIDs(slices.Concat(u.Joined, u.Updated, u.Left))
	for _, id := range slices.Concat(roomIDs(u.Memberships), renamed) {
		if !slices.Contains(sent, id) {
			if r := l.roomOf(id, nil); namedByPeople(r) {
				updated = append(updated, r)
				sent = append(sent, id)
			}
		}
	}
	for _, id := range noRow {
		// A room read before the join, and refused a row: not tracked.
		l.untrack(id, true)
	}
	l.st.side.update(joined, updated, left)
	l.sendRooms()
	l.joinWaits(joinedNow)
	l.tellRenamed(u.Updated, left) // M3.10e B12
	for _, r := range joined {
		// your own or the watched thread brings its parent, which the
		// private-parent checks read.
		// (a one-room relist asked for the parent already: relistJoined)
		if r.Parent != "" && l.st.side.force == "" && l.st.side.exempt(r.ID, l.s.watched()) && l.st.side.rows[r.Parent] == nil {
			l.adoptParent("", r.Parent, r.ID)
		}
	}
	for _, id := range roomIDs(slices.Concat(u.Joined, u.Updated)) {
		t := l.tracked(id)
		if t == nil || t.readOnly { // read again only when asked (M3.10h)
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
	if slices.Contains(left, l.st.reading) {
		l.runRead(false) // still open: read as new
	}
}

// noteLiveTop raises liveTop for a joined room, or one read without joining,
// to lg, a record this connection counted for it (N91, N165).
func (l *loop) noteLiveTop(room string, lg store.LogID) {
	if lg == 0 || !l.store.Joined(room) && !l.st.wasRead(room) {
		return
	}
	if l.liveTop == nil {
		l.liveTop = map[string]store.LogID{}
	}
	l.liveTop[room] = max(l.liveTop[room], lg)
}
