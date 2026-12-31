package client

import (
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// A post or a reaction that joins first (slice M3.10k1,
// docs/briefs/M3.10k1.md; spec 4.2.2: a post to a room not joined is not
// delivered back to its author), and since slice M3.10k2 an edit, a
// deletion or a new thread (docs/briefs/M3.10k2.md). The outbox sends room_join at the write's
// turn, when it is its queue's head on a live connection, and writes it only
// once the room is joined. The join is no entry of the outbox: a refused one
// must not leave the queue and let the post go. One join serves every write
// that waits for the room. All of it runs on the loop but ob.mu's fields,
// which Session methods read under the lock.

// joinsFirstWrite is a write that, as a post, may join its room first when
// joinsFirst says so. joinFailed counts it in done and says what a refused
// join does with it.
type joinsFirstWrite interface {
	joinsFirst() bool
	joinFailed(done *JoinFailed) joinEnd
}

// joinEnd is what a refused join does with a write that waited for it.
type joinEnd uint8

const (
	// joinFails: it fails as a post does: an edit, a deletion or a reaction,
	// the last two of which then end (F6).
	joinFails joinEnd = iota
	// joinEnds: it ends with the join's error: a new thread.
	joinEnds
)

// ownJoinWrite is a write that is a join of yours when joinsRoom: /join.
type ownJoinWrite interface{ joinsRoom() bool }

// joinsFirst reports the entries that can join first: a post, a reaction,
// an edit, a deletion and a new thread.
func (e *entry) joinsFirst() bool {
	if e.w == nil {
		return true
	}
	w, ok := opt[joinsFirstWrite](e.w)
	return ok && w.joinsFirst()
}

// ownJoin reports an entry that is a /join of yours.
func (e *entry) ownJoin() bool {
	w, ok := opt[ownJoinWrite](e.w)
	return ok && w.joinsRoom()
}

// roomJoin is the join of one room that a write waits for.
type roomJoin struct {
	// reqID is the room_join that waits for its answer; "" for none.
	reqID string
	sent  time.Time
	// heardAt is the wire's lastHeard when it was written, as an entry's.
	heardAt time.Time
	// until is when the server's wait ends (retry_after).
	until   time.Time
	retries waitCount
	// again is the id its next room_join takes, that of the one a server's
	// wait or a lost connection ended (§1.2, N113); "" for a new one.
	again string
	// joined: the room was joined another way while reqID is out, so no
	// write waits for its answer (B3).
	joined bool
}

// JoinFailed is a join for a write that failed: refused, or unanswered for
// StalledAfter. The posts and edits it failed are entries with cause
// JoinRefused; the deletions and reactions it ended are in Ended, but one
// that may have been done stays as such an entry, and the new threads it
// ended are in RoomSets.
type JoinFailed struct {
	Room string
	// Err is the server's error, or the client's own for a connection
	// without rooms; nil for no reply. Its message is server text:
	// sanitize it before display.
	Err *proto.Error
	// Reactions counts the reactions dropped, Creates the new threads
	// ended; Post, Edit and Delete report a post, an edit or a deletion
	// failed.
	Reactions, Creates int
	Post, Edit, Delete bool
}

// ReactJoining is React for a room that is not joined: it joins it first.
func (s *Session) ReactJoining(message proto.LogID, room string, adds, removes []string) (uint64, error) {
	return s.react(message, room, adds, removes, true)
}

// EditMessageJoining, DeleteMessageJoining and CreateRoomJoining are
// EditMessage, DeleteMessage and CreateRoom (of a thread) for a room that
// is not joined: it is joined first (slice M3.10k2).
func (s *Session) EditMessageJoining(base store.Message, text string, mentions *[]string) (uint64, error) {
	return s.editMessage(base, text, mentions, true)
}

// DeleteMessageJoining is DeleteMessage, joining the message's room first.
func (s *Session) DeleteMessageJoining(base store.Message) (uint64, error) {
	return s.deleteMessage(base, true)
}

// CreateRoomJoining is CreateRoom of a thread, joining its parent first.
func (s *Session) CreateRoomJoining(n NewRoom) (uint64, error) {
	return s.createRoom(n, true)
}

// RetryJoining is RetrySend of an entry of a room not joined: each failed
// post, reaction, edit and deletion of its queue that it queues again joins
// first. A move or a command stays as it is, also at the queue's head
// (slice M3.10k1, B15; M3.10k2, B14).
func (s *Session) RetryJoining(key uint64, pressedFor ...RetryFor) bool {
	return s.retry(key, true, pressedFor)
}

// join is room's join state, made on first use. ob.mu held.
func (ob *outbox) join(room string) *roomJoin {
	j := ob.joins[room]
	if j == nil {
		if ob.joins == nil {
			ob.joins = map[string]*roomJoin{}
		}
		j = &roomJoin{}
		ob.joins[room] = j
	}
	return j
}

// dropJoins forgets every join, the requests out too: another user's now.
// ob.mu held.
func (ob *outbox) dropJoins() {
	for _, j := range ob.joins {
		if j.reqID != "" {
			ob.forget = append(ob.forget, j.reqID)
		}
	}
	for id := range ob.lateJoins {
		ob.forget = append(ob.forget, id)
	}
	ob.joins, ob.lateJoins = nil, nil
}

// lostJoins drops the requests out: their calls went with the connection,
// so each is sent again at its write's turn, with its id (§1.2). The
// server's waits stay. ob.mu held.
func (ob *outbox) lostJoins() {
	for _, j := range ob.joins {
		if j.reqID != "" {
			j.again, j.reqID, ob.dirty = j.reqID, "", true
		}
	}
	ob.lateJoins = nil
}

// idleJoins forgets what the joins with no write waiting, or with the room
// joined, count and would send again (B13): a later write's join is a new
// one. A server's wait stays. It notes a room joined while its room_join is
// out too. ob.mu held.
func (l *loop) idleJoins() {
	ob := &l.s.ob
	for room, j := range ob.joins {
		if joined := j.reqID != "" && l.joinedNow(room); joined != j.joined {
			j.joined, ob.dirty = joined, true
		}
		if j.retries == 0 && j.again == "" {
			continue
		}
		waits := slices.ContainsFunc(ob.entries, func(e *entry) bool { return e.queue() == room && e.waitsToJoin() })
		if !waits || l.joinedNow(room) {
			j.retries, j.again = 0, ""
		}
	}
}

// waitsToJoin reports a write that joins first and is not written yet.
func (e *entry) waitsToJoin() bool {
	return e.joinDue && (e.state == Queued || e.state == Unconfirmed)
}

// joinedNow reports room joined for a write: the rows say so, or a join was
// answered on this connection with no list or left since that says not.
// With no listing the rows say nothing, and room_join is sent, as for /join.
// N156: an answer with no record counts, whichever of the two comes first.
func (l *loop) joinedNow(room string) bool {
	if l.joinAnswered(room) {
		return true
	}
	joined, known := l.st.joinedRoom(room)
	return known && joined
}

// joinAnswered reports a join of room answered on this connection, with no
// list or left since that says it is not joined.
func (l *loop) joinAnswered(room string) bool {
	_, ok := l.st.joinAnsweredRooms[room]
	return ok
}

func (l *loop) noteJoinAnswered(room string) {
	if l.joinAnswered(room) {
		return // the 30 s of rowBy run from the first answer
	}
	if l.st.joinAnsweredRooms == nil {
		l.st.joinAnsweredRooms = map[string]time.Time{}
	}
	l.st.joinAnsweredRooms[room] = time.Now()
}

// rowBy is until when e, a reaction, edit or deletion whose room's join was
// answered, waits for the room's row; zero when it does not. A reaction
// sends my whole set and an edit or deletion is checked against the message's
// newest state, which may have changed in another client, and only the
// recovery that the row starts brings that (B5; spec 4.7; M3.10k2, B7). A
// post and a new thread do not wait, nor does any where the server refused
// the room list, so that no row can come. N156.
func (l *loop) rowBy(e *entry) time.Time {
	at, ok := l.st.joinAnsweredRooms[e.queue()]
	if !ok || e.w == nil || e.w.creates() || !e.waitsToJoin() {
		return time.Time{}
	}
	if rowed, known := l.st.side.joined(e.queue()); rowed || !known {
		return time.Time{}
	}
	return at.Add(RowAfter)
}

// stepJoin holds a write that joins first until its room is joined, and asks
// for the join: the server's wait runs out first, one join is out at a time.
// A reaction, an edit or a deletion then waits for the room's row too
// (rowBy). A join of yours (/join) waits out the same, and is done with
// nothing sent once a join of the room was answered or the room has its row,
// also with the join still unanswered. ob.mu held.
func (l *loop) stepJoin(e *entry, now time.Time) outcome {
	ob := &l.s.ob
	room := e.queue()
	own := e.ownJoin()
	if rowed, known := l.st.side.joined(room); own && (l.joinAnswered(room) || known && rowed) {
		return outcome{kind: outDone}
	}
	if !own {
		if l.rowBy(e).After(now) {
			return outcome{kind: outSkip}
		}
		if !e.joinDue || room == "" || l.joinedNow(room) {
			return outcome{}
		}
		if !l.server.HasCapability("rooms") {
			return outcome{kind: outNoRooms}
		}
	}
	j := ob.joins[room]
	switch {
	case j != nil && j.reqID != "":
		return outcome{kind: outSkip}
	case j != nil && j.until.After(now):
		if !e.retryAt.Equal(j.until) {
			e.retryAt, ob.dirty = j.until, true
		}
		return outcome{kind: outSkip}
	}
	if own {
		return outcome{}
	}
	return outcome{kind: outJoin}
}

// joinRefused ends the writes of room's queue that waited for a join, from
// its head: the reactions and deletions end as failed (F6) and the new
// threads end with err, up to the first post or edit, or an action that may
// have been done, which fails with err (nil: no reply). A
// /join put ahead of them, not written yet, ends with
// err too, one join for all; with no reply it stays, and asks itself. It
// reports nothing when none waited. ob.mu held.
func (ob *outbox) joinRefused(room string, err *proto.Error, retryAt time.Time) {
	done := JoinFailed{Room: room, Err: err}
	for i := 0; i < len(ob.entries); i++ {
		e := ob.entries[i]
		if e.queue() != room || e.free() {
			continue
		}
		if e.ownJoin() && (e.state == Queued || e.state == Unconfirmed) {
			if err != nil {
				ob.ended(e, err)
				ob.entries = slices.Delete(ob.entries, i, i+1)
				i--
			}
			continue
		}
		if !e.waitsToJoin() || !e.joinsFirst() {
			break
		}
		end := joinFails
		if w, ok := opt[joinsFirstWrite](e.w); ok {
			end = w.joinFailed(&done)
		} else {
			done.Post = true
		}
		if end == joinEnds {
			ob.threadRefused(e, room, err)
			ob.entries = slices.Delete(ob.entries, i, i+1)
			i--
			continue
		}
		e.state, e.fail = Failed, &Failure{Cause: JoinRefused, Err: err}
		e.retryAt = retryAt
		if e.dropsNow() {
			ob.end(e)
			ob.entries = slices.Delete(ob.entries, i, i+1)
			i--
			continue
		}
		break
	}
	if done.Post || done.Edit || done.Delete || done.Reactions > 0 || done.Creates > 0 {
		ob.joinsFailed = append(ob.joinsFailed, done)
	}
	ob.dirty = true
}

// threadRefused reports the new thread e, whose join of room failed with err,
// as ended. On a connection that lacks rooms it ends in the client's words
// for that (M3.10k2, B10).
func (ob *outbox) threadRefused(e *entry, room string, err *proto.Error) {
	noRooms := err != nil && err.Code == 0 && err.Message == ErrNoRooms
	noReply := err == nil
	if noReply {
		err = &proto.Error{}
	}
	ob.ended(e, err)
	if n := len(ob.roomSets); n > 0 && !noRooms {
		ob.roomSets[n-1].JoinRoom, ob.roomSets[n-1].JoinNoReply = room, noReply
	}
}

// sendJoin writes the room_join noted for room. The lock is not held during
// the write.
func (l *loop) sendJoin(room string) {
	ob := &l.s.ob
	ob.mu.Lock()
	j := ob.joins[room]
	if j == nil || j.reqID == "" {
		ob.mu.Unlock()
		return
	}
	id := j.reqID
	ob.mu.Unlock()

	_, err := l.request(id, proto.MethodRoomJoin, membershipParams{room})

	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.dirty = true
	if errors.Is(err, proto.ErrClosed) {
		j.again, j.reqID = id, "" // never written: it goes on the next connection
		return
	}
	// A write that failed part way is lost with the connection.
	j.sent, j.heardAt = time.Now(), l.lastHeard()
}

// joinsDue ends the joins with no answer for StalledAfter while the server
// was heard since: the write fails, the answer may still come. With the room
// joined another way by then nothing fails (B3). It reports whether one waits
// to be heard. ob.mu held.
func (l *loop) joinsDue(now time.Time) (waiting bool) {
	ob := &l.s.ob
	for _, room := range sortedKeys(ob.joins) {
		j := ob.joins[room]
		if j.reqID == "" || now.Sub(j.sent) < StalledAfter {
			continue
		}
		joined := l.joinedNow(room)
		if !joined {
			ob.waitHeard.Store(true)
			if !l.lastHeard().After(j.heardAt) {
				waiting = true
				continue
			}
		}
		if ob.lateJoins == nil {
			ob.lateJoins = map[string]string{}
		}
		ob.lateJoins[j.reqID] = room
		j.reqID = ""
		if !joined {
			ob.joinRefused(room, nil, time.Time{})
		}
	}
	return waiting
}

// joinReply takes the answer to a room_join sent for a write; false when id
// is none's.
func (l *loop) joinReply(id string, err error) bool {
	ob := &l.s.ob
	ob.mu.Lock()
	room, late := ob.lateJoins[id]
	var j *roomJoin
	if !late {
		for r, c := range ob.joins {
			if c.reqID == id {
				room, j = r, c
				break
			}
		}
		if j == nil {
			ob.mu.Unlock()
			return false
		}
		j.reqID = ""
	}
	delete(ob.lateJoins, id)
	ob.dirty = true
	if err == nil {
		// Also a late one (B13): the room is joined.
		if j != nil {
			j.retries, j.until = 0, time.Time{}
		}
		l.noteJoinAnswered(room)
		ob.memberships = append(ob.memberships, MembershipDone{Room: room, Join: true})
		ob.mu.Unlock()
		l.ownRoom(room)
		return true
	}
	defer ob.mu.Unlock()
	if late || l.joinedNow(room) { // N156
		return true // a late error, or joined another way: nothing is said
	}
	var pe *proto.Error
	switch {
	case errors.Is(err, proto.ErrInvalidReply): // N199
		ob.joinRefused(room, &proto.Error{Message: "the server's answer was not understood"}, time.Time{})
	case !errors.As(err, &pe):
		// Defensive: a call lost with the connection is not reported here
		// (proto's shutdown only ends its wait); lostJoins sends it again.
		j.again = id
	case pe.Code == proto.CodeRetryAfter: // N113: the same id after the wait
		over := j.retries.note(MaxRetryAfters)
		j.until = time.Now().Add(clampedWait(pe))
		if over {
			// The next join, a retry's or that of a write behind, is a new one.
			j.retries = 0
			ob.joinRefused(room, pe, j.until)
		} else {
			j.again = id
		}
	default:
		j.retries = 0
		ob.joinRefused(room, pe, time.Time{})
	}
	return true
}

// ownJoined is the end of a /join of yours with a result: the room is joined
// and no wait holds. Only for the user signed in now (B7). ob.mu held.
func (l *loop) ownJoined(room string) {
	l.noteJoinAnswered(room)
	if j := l.s.ob.joins[room]; j != nil {
		j.retries, j.until = 0, time.Time{}
	}
}
