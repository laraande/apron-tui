package client

import (
	"maps"
	"slices"

	"github.com/laraande/apron-tui/internal/store"
)

// Read cursors and unread counts (docs/DESIGN.md §4.5; slice M2.2f1). The
// session keeps each room's read cursor R in memory, and takes yours from
// the server (cursor.go) and sends it (cursorsend.go); the session saves it
// (saved.go), and a tracked room's R starts at the later of the cursor the
// last run saved (Config.Saved, N96) and the server's.
// The UI says when a room is read (Read); the session counts what the
// store holds after R, and sends the counts as Unread events when they
// change.

// Unread is a room's read cursor and what is unread after it. It is sent
// when one of them changes, and once a room's R is known: for a tracked
// room, after its first recovery of this process completed or failed; for
// a direct room, when its first message comes.
type Unread struct {
	RoomID string
	// R is the read cursor, a message_id; 0 when every message counts.
	R store.LogID
	// Count is the shown messages after R that are not yours and not
	// tombstones; Mentions those among them that mention you
	// (body.mentions); Replies those that reply to a message of yours and
	// do not mention you (the record of M2.2f4 counts each message once).
	Count, Mentions, Replies int
	// Lower: the counts are a lower bound. The room's tip does not reach
	// back to R, its last recovery failed, or messages may be missing after a
	// position at or above R: a reconnect without history, or eviction of a
	// direct room, until a recovery completes (docs/DESIGN.md §4.5).
	Lower bool
	// Reset: the room's R started again (the room restarted on another
	// log, was left, or the account changed), so it may be below the R the
	// UI has. Otherwise R never moves back.
	Reset bool
	// Edited is the oldest message at or below R that a live edit made
	// mention you (N99): it counts in Count and Mentions until the room
	// is read, and the room opens at it. 0 for none. EditedMentions is
	// how many such messages count: they are mentions only, never a
	// private room's messages (found by the spec review).
	Edited         store.LogID
	EditedMentions int
	// Saved is the room's saved read cursor (Config.Saved): where the last
	// run read to, raised by this run's Reads and marks and by the
	// server's cursor (cursor.go); 0 for none. The UI places the room's
	// divider there when it is below R (docs/DESIGN.md §4.5, N96, N128). It
	// never starts the count: R does.
	Saved store.LogID
	// Epoch is the room's log epoch (epoch.go): it changes when the room's
	// log starts over, when the account changes and with a new Session,
	// and a Read, a ReadEdited or a mark made at another one is dropped. It
	// is also on the RoomView, whose message ids they are made from.
	Epoch uint64
}

func (Unread) event() {}

// readState is the session's state of one room's read cursor.
type readState struct {
	r store.LogID
	// counted holds the messages counted as unread at r, each with what
	// it is for you (a mention, a reply); count, mentions, and replies
	// are its sizes. It changes one message at a time (store.TakeChanged),
	// so a busy room is not walked again for each message (the Pi budget;
	// found by the code review).
	counted                  map[store.LogID]forYou
	count, mentions, replies int
	// direct: made while the room was not tracked. Its first recovery
	// settles it again (N96). joined: settled as a room joined while
	// running, at 0 (joinedRead).
	direct, joined bool
	// readTo is the newest message a Read, a mark or the server's cursor
	// moved R to in this process, 0 for none: the saved start never goes
	// below it (N96, F4).
	readTo store.LogID
	// sent is the Unread last sent; none before the first (hasSent).
	sent    Unread
	hasSent bool
	// The RoomScope last sent, and the records it was made from.
	scopeState
	// edited are the messages at or below r that a live edit made
	// mention you (N99): unread mentions until the room is read.
	edited map[store.LogID]bool
	// recovering: a recovery after the first runs, and recMentions and
	// recCount are the fewest mentions and messages counted since it
	// started; more at its end ring once (missed).
	recovering            bool
	recMentions, recCount int
	// recHad are the messages counted when that recovery started, which
	// the event of its end does not count as new (ringMissed).
	recHad map[store.LogID]forYou
	// joinRing: the room was joined while running and its first load just
	// ended: it rings once for what it holds (the user's decision in the
	// M2.2f2 review).
	joinRing bool
	// savedRetry: the room settled from a saved cursor or the server's,
	// below what it would start at without one, after its first
	// recovery failed, so the recovery that ends it holds what came while
	// apron-tui was closed, which rings nothing (N96, F3).
	savedRetry bool
}

// Read says that user read the room up to message id (docs/DESIGN.md
// §4.5): its R moves there, never back. The UI calls it when the room's
// newest message is drawn in its pane while the terminal is attended, with
// the user_id it acts as and the epoch of the view the id comes from
// (RoomView.Epoch). It never blocks; the session applies it at its next
// turn, and drops it when the connection acts as another account by then
// (found by the spec review of the session-positions refactor: the UI may
// still draw the previous account's events), or when the room's epoch is
// another: its log started over or the account changed (N3). Reads of a
// room queued at two epochs are not merged: the newer epoch's holds.
func (s *Session) Read(user, room string, id store.LogID, epoch uint64) {
	if user == "" || room == "" || id <= 0 || epoch == 0 {
		return
	}
	s.readMu.Lock()
	if s.readReq == nil {
		s.readReq = map[readKey]readAsk{}
	}
	k := readKey{user, room}
	switch old := s.readReq[k]; {
	case epoch > old.epoch:
		s.readReq[k] = readAsk{id, epoch}
	case epoch == old.epoch:
		s.readReq[k] = readAsk{max(old.id, id), epoch}
	}
	s.readMu.Unlock()
	s.poke()
}

// ReadEdited says that message id, which an edit made mention you, was
// drawn while the room was in view (N99): it no longer counts. Each such
// message is read only once it is drawn (the user's decision in the
// M2.2f2 review). epoch is that of the view the message was drawn from
// (RoomView.Epoch): at its turn the session drops, without a word, a call
// whose epoch is not the room's, since that message may be of a log or an
// account that has gone (N3). It takes no user_id: the epoch changes with
// the account, and a new user_id of the same account (N70), which keeps
// the epoch, clears the edited mentions once, as it comes (recount). A call
// made before that change and taken after it can still clear one that an
// edit has made for the new user_id since (N99). It never blocks.
func (s *Session) ReadEdited(room string, id store.LogID, epoch uint64) {
	if room == "" || id <= 0 || epoch == 0 {
		return
	}
	s.readMu.Lock()
	if s.editReq == nil {
		s.editReq = map[string][]readAsk{}
	}
	if len(s.editReq[room]) < 64 {
		s.editReq[room] = append(s.editReq[room], readAsk{id, epoch})
	}
	s.readMu.Unlock()
	s.poke()
}

// MarkAsk asks to mark rooms read on purpose (MarkRead).
type MarkAsk struct {
	// ID is the caller's, given back in the Marked that answers it.
	ID uint64
	// Room is the room to mark; with All, every room whose R the session
	// holds instead: threads, muted rooms and direct rooms among them.
	Room string
	All  bool
	// User is the user_id the UI acts as: an ask made as another account
	// is dropped (N3). Epoch is the room's log epoch (Unread.Epoch,
	// RoomView.Epoch) the UI marks it at, unused with All: an ask made at
	// another one is dropped.
	User  string
	Epoch uint64
}

// Marked answers a MarkRead, after the Unread events of the rooms it
// changed: Rooms holds each room whose R moved or whose edited mentions
// were cleared, with its R now. A room already read to its newest message,
// with nothing unread, is not in it. Cleared names the rooms that showed a
// mark (an unread count or an edited mention) among Rooms, and the
// threads whose "changed" mark it cleared (M3.1a B5), which need not be in
// Rooms: what the status bar counts (K2 of PR #206's code review); a room
// whose R moved only past posts of yours is in Rooms, to be saved, and not
// in Cleared. Dropped: the session dropped the ask whole, as the room's log
// started over or the account changed before it applied (MarkAsk.User,.
// Epoch); Rooms and Cleared are then empty, no thread's mark is cleared,
// and the UI says to mark again.
type Marked struct {
	ID      uint64
	Rooms   map[string]store.LogID
	Cleared map[string]bool
	Dropped bool
}

func (Marked) event() {}

// maxMarks bounds the asks that wait for the loop; past it, an ask is
// dropped and MarkRead says so (slice M2.4b, B12).
const maxMarks = 16

// MarkRead marks rooms read on purpose (docs/DESIGN.md §4.5, "Marking
// read on purpose"; slice M2.4b): each room's R moves to the newest
// message the session holds for it, never back, and its counts and the
// edited mentions of N99 clear, whether or not the room is in view or
// the terminal attended. A room still recovering is marked up to what it
// holds now; one whose R the session does not hold yet is left as it is,
// but for a thread not opened, whose "changed" mark goes (markThreads).
// The mark is saved, and the server is told of the newest message held,
// also where nothing was unread (markHeld). It never blocks; the session
// applies it at its next turn and answers with Marked. False when it
// dropped the ask (no room, or maxMarks asks already wait): that ask is
// never answered.
func (s *Session) MarkRead(a MarkAsk) bool {
	if a.Room == "" && !a.All {
		return false
	}
	s.readMu.Lock()
	queued := len(s.markReq) < maxMarks
	if queued {
		s.markReq = append(s.markReq, a)
	}
	s.readMu.Unlock()
	s.poke()
	return queued
}

// takeMarks returns the MarkRead asks since the last call, in order.
func (s *Session) takeMarks() []MarkAsk {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	r := s.markReq
	s.markReq = nil
	return r
}

// applyMarks applies the MarkRead asks, and gives their answers, to send
// after the Unread events they change.
func (s *Session) applyMarks(st *sessionState) []Marked {
	var out []Marked
	for _, a := range s.takeMarks() {
		mk := Marked{ID: a.ID, Rooms: map[string]store.LogID{}, Cleared: map[string]bool{}}
		rooms := []string{a.Room}
		if !st.readsAs(a.User) || !a.All && st.reads[a.Room] != nil && a.Epoch != st.epoch(a.Room) {
			mk.Dropped = true
			out = append(out, mk)
			continue
		}
		if a.All {
			rooms = slices.Sorted(maps.Keys(st.reads))
			for _, t := range st.markThreads("", true) { // M3.1a B5
				mk.Cleared[t] = true
			}
		}
		for _, room := range rooms {
			for _, t := range st.markThreads(room, false) { // M3.1a B5
				mk.Cleared[t] = true
			}
			if r, cleared, ok := st.markRead(room); ok {
				mk.Rooms[room] = r
				if cleared {
					mk.Cleared[room] = true
				}
			}
		}
		out = append(out, mk)
	}
	return out
}

// markRead marks one room read to the newest message the store holds for
// it (MarkRead), and logs it with why "mark"; cleared when the room
// showed a mark (an unread count or an edited mention); false when there
// was nothing to mark.
func (st *sessionState) markRead(room string) (to store.LogID, cleared, ok bool) {
	rs := st.reads[room]
	if rs == nil {
		return 0, false, false
	}
	newest := st.store.Newest(room)
	to = max(rs.r, newest)
	cleared = rs.count > 0 || len(rs.edited) > 0
	// M3.8a2 B8: the newest message held is sent, also with nothing
	// unread, never R itself, which may name no message; markHeld says
	// what is saved.
	st.markHeld(room, newest) // B8 of slice M2.4b
	if to == rs.r && !cleared {
		return 0, false, false
	}
	st.note("r-read", "room", room, "from", rs.r, "to", to, "why", "mark", "count", rs.count, "edited", len(rs.edited))
	rs.userRead(to)
	clear(rs.edited)
	return to, cleared, true
}

// takeEdited returns the edited messages drawn since the last call.
func (s *Session) takeEdited() map[string][]readAsk {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	r := s.editReq
	s.editReq = nil
	return r
}

// readKey is a Read's user_id and room.
type readKey struct{ user, room string }

// readAsk is a Read or a ReadEdited waiting for the session's turn: the
// message and the room's epoch it was drawn at.
type readAsk struct {
	id    store.LogID
	epoch uint64
}

// takeReads returns the rooms read since the last call, with who read
// them.
func (s *Session) takeReads() map[readKey]readAsk {
	s.readMu.Lock()
	defer s.readMu.Unlock()
	r := s.readReq
	s.readReq = nil
	return r
}

// newRead makes the room's read state at r and counts it.
// why says what set it, for the read-state log, with more of the log
// line's fields in more.
func (st *sessionState) newRead(room string, r store.LogID, direct bool, why string, more ...any) *readState {
	return st.setRead(room, r, direct, why, 0, more...)
}

// setRead is newRead for a room whose R a saved cursor may have set:
// saved is that cursor, 0 for none, and goes in the log line (F7).
func (st *sessionState) setRead(room string, r store.LogID, direct bool, why string, saved store.LogID, more ...any) *readState {
	if st.reads == nil {
		st.reads = map[string]*readState{}
	}
	rs := &readState{r: r, direct: direct}
	st.reads[room] = rs
	if c := st.cursors[room]; c != nil {
		c.void = false // M3.8a1 B14: R has started again
	}
	st.recount(room, rs, true)
	st.note("r-set", append([]any{"room", room, "r", r, "why", why, "direct", direct, "count", rs.count, "mentions", rs.mentions, "saved", saved, "server", st.cursorTop(room)}, more...)...)
	return rs
}

// recount counts the room's unread messages at its R again, walking the
// whole room: when R starts, or your user_id changed.
//
// logEach: log each message a direct room counts (noteCounted); off for a
// count again at another user_id, which logs one recounted line instead,
// so as not to fill the log with lines it holds already.
func (st *sessionState) recount(room string, rs *readState, logEach bool) {
	// Edited mentions are the previous user_id's (found by the code
	// review).
	clear(rs.edited)
	rs.counted, rs.count, rs.mentions, rs.replies = map[store.LogID]forYou{}, 0, 0, 0
	st.store.Unread(room, rs.r, st.userID, func(id store.LogID, men bool) {
		if rs.direct && logEach {
			// A direct room counts only messages above its watermark
			// (N96, markRoom; docs/DESIGN.md §4.5): each message it
			// counts is logged, an edit marked as one.
			st.noteCounted(room, id, rs.r)
		}
		rs.add(id, st.forYou(id, men))
	})
}

// forYou is what an unread message is for you: one of these, a mention
// first (each message counts once in the record of M2.2f4).
type forYou uint8

const (
	forOther forYou = iota
	forMention
	forReply
)

// forYou says what unread message id, mentioning you or not, is for you:
// a reply is to a message of yours as the store holds it now, as the bell
// decides (why).
func (st *sessionState) forYou(id store.LogID, men bool) forYou {
	if men {
		return forMention
	}
	if m, ok := st.store.Message(id); ok && st.repliesToYou(m, st.userID) {
		return forReply
	}
	return forOther
}

// add counts message id as unread.
func (rs *readState) add(id store.LogID, f forYou) {
	rs.counted[id] = f
	rs.count++
	switch f {
	case forMention:
		rs.mentions++
	case forReply:
		rs.replies++
	}
}

// drop counts message id no longer, if it was.
func (rs *readState) drop(id store.LogID) {
	f, had := rs.counted[id]
	if !had {
		return
	}
	delete(rs.counted, id)
	rs.count--
	switch f {
	case forMention:
		rs.mentions--
	case forReply:
		rs.replies--
	}
}

// update counts one message again.
func (st *sessionState) update(room string, rs *readState, id store.LogID) {
	rs.drop(id)
	if rs.edited[id] {
		// Still a message of the room that mentions you (N99)?
		if c, men := st.store.UnreadOne(room, id, 0, st.userID); !c || !men {
			delete(rs.edited, id)
		}
	}
	if c, men := st.store.UnreadOne(room, id, rs.r, st.userID); c {
		if rs.direct {
			st.noteCounted(room, id, rs.r)
		}
		rs.add(id, st.forYou(id, men))
	}
}

// read moves R to id: what is at or below it no longer counts. A room
// joined while running that was read is no longer a join (found by the
// re-check of the review fixes). Edited mentions stay until drawn (N99).
// It does not set readTo: only a Read, a mark or the server's cursor does
// (userRead), not a watermark moved up to the room's record (markRecord,
// N127).
func (rs *readState) read(id store.LogID) {
	rs.r, rs.joined = id, false
	for k := range rs.counted {
		if k <= id {
			rs.drop(k)
		}
	}
}

// userRead is read for a Read, a mark or the server's cursor (serverRead):
// it also records readTo, the floor of the saved start (N96, F4).
func (rs *readState) userRead(id store.LogID) {
	rs.read(id)
	rs.readTo = max(rs.readTo, id)
}

// forgetRead forgets the room's R: the user left it, the account changed,
// or it restarted on another log. It starts again as a new room.
func (st *sessionState) forgetRead(room, why string) {
	if _, ok := st.reads[room]; ok {
		st.note("r-forget", "room", room, "why", why)
	}
	delete(st.reads, room)
	delete(st.cursors, room) // M3.8a1 B13: the server's goes with R
	st.forgetSend(room)      // M3.8a2 B11
}

// restartRead forgets the R of a room that restarted on another log (N3).
// A room joined while running and not read since stays a join, its first
// recovery having failed or not (found by the code review).
func (st *sessionState) restartRead(room string) {
	// N96, F5: the old log's ids do not fit the new one, so the saved
	// cursor is not taken again in this process.
	if st.restarted == nil {
		st.restarted = map[string]uint64{}
	}
	st.epochOf()
	st.restarted[room] = st.nextEpoch() // F1: this room's epoch
	delete(st.marks, room)              // N96: taken again when the room is next first seen (F5)
	delete(st.readAt, room)             // M3.10h: a position in the old log
	delete(st.provisional, room)
	if rs := st.reads[room]; rs != nil && rs.joined {
		if st.joined == nil {
			st.joined = map[string]bool{}
		}
		st.joined[room] = true
	}
	st.forgetRead(room, "restarted-log")
	// M3.8a1 B14: a cursor is dropped until R starts again.
	st.cursorOf(room).void = true
	st.forgetSaved(room)
	// M3.1a B1, B4: so is its C (a thread's T): the new log takes its
	// first position again (found by the code and spec reviews).
	st.forgetCheckpoint(room)
}

// editMention notes that a live edit made message id of the room mention
// you (N99): at or below R, it counts as an unread mention until the room
// is read; after R, it counts already.
func (st *sessionState) editMention(room string, id store.LogID) {
	if st.onlyRead(room) {
		return
	}
	rs := st.reads[room]
	if rs == nil && st.wasLive && room != "" {
		// The room's first change is this edit (its records before the
		// first Live were dropped): it starts as syncUnread's first count
		// would, at its watermark, and notes the edit.
		if t := st.tracks[room]; t == nil || t.phase == PhaseDirect {
			rs = st.startDirect(room)
		}
	}
	if rs == nil || id > rs.r {
		return
	}
	if rs.edited == nil {
		rs.edited = map[store.LogID]bool{}
	}
	rs.edited[id] = true
}

// leftRead forgets a room the user left, or that a listing no longer
// names: its R, and that it was listed. A later join counts all it holds.
//
// why: left (a room_update's left, §4.2.3) or not-listed (a full listing
// no longer names it, §4.2.1).
func (st *sessionState) leftRead(room, why string) {
	st.forgetRead(room, why)
	st.forgetCheckpoint(room) // M3.1a B1: its read cursor went above, as leaving does
	delete(st.marks, room)    // N96: taken again when the room is next first seen
	delete(st.provisional, room)
	delete(st.joined, room)
	delete(st.readAt, room)
	delete(st.listedRooms, room)
	// Its scope is dropped too, as the UI drops it: a later join sends it
	// again (found by the re-check of the M2.2h3 fixes). Its threads'
	// stay, as they stay in the UI.
	delete(st.bare, room)
}

// dropRead forgets what the session holds in memory of a joined room with
// no row that the store dropped: its R, watermark, thread position
// and that it was listed, as if it were never heard of. The saved read
// cursor and checkpoint stay: the positions file bounds them. A listing
// that names it again takes it as a room first listed.
func (st *sessionState) dropRead(room string) {
	st.forgetRead(room, "dropped")
	delete(st.marks, room)
	delete(st.provisional, room)
	delete(st.joined, room)
	delete(st.readAt, room)
	delete(st.listedRooms, room)
	delete(st.bare, room)
	delete(st.threadNewest, room)
	delete(st.threadSent, room)
	delete(st.opened, room)
}

// markRoom takes the room's watermark when the session first sees it
// (N96, as apron-web's unread.svelte.ts): the newest position known then,
// the greater of the room record's latest_log_id and the newest message the
// store holds for it. A direct room's R starts there, so an edit or a move
// into the room of a message from before is read, and only messages
// created after it count. It is fixed when taken: records applied later
// do not raise it, and it is never read from RoomInfo.Head, which grows
// with each record. The room's record is applied already. A room with
// neither a latest_log_id nor a message has 0. A room no record has named
// takes its mark at its first counted change, the newest message held
// (startDirect, N127); the record, when it comes, takes it again
// (markRecord); a server without rooms has no marks.
func (st *sessionState) markRoom(room string) {
	if st.store == nil || room == "" {
		return
	}
	if _, ok := st.marks[room]; ok {
		return
	}
	var w store.LogID
	if ri, ok := st.store.Room(room); ok {
		w = ri.Latest
	}
	w = max(w, st.store.Newest(room))
	if st.marks == nil {
		st.marks = map[string]store.LogID{}
	}
	st.marks[room] = w
}

// markRecord is markRoom for a room a record just named (a listing, a
// join, an updated): a mark taken before, while the store held no record
// of the room (startDirect, N127), is taken again from the record, and a
// direct room counted from it moves up to it, as if the record had come
// first.
func (st *sessionState) markRecord(room string) {
	if st.provisional[room] {
		delete(st.provisional, room)
		delete(st.marks, room)
		st.markRoom(room)
		if rs := st.reads[room]; rs != nil && rs.direct && st.marks[room] > rs.r {
			rs.read(st.marks[room])
		}
		return
	}
	st.markRoom(room)
}

// startDirect starts a direct room's R at its watermark, at its first
// counted change (N96). A room with no mark, as one that no record named
// (N127: moved snapshots in its parent's history), takes it now: the
// newest message held, the web client's "first sees it". A room whose
// record is not held yet is marked provisionally.
func (st *sessionState) startDirect(room string) *readState {
	// N127: a server without rooms (§3.4) sends no record that names a
	// room: its rooms start at 0, as before the watermark.
	pos := st.readTop(room) // M3.10h B1: what a read loaded is read
	if _, ok := st.marks[room]; !ok && !st.noRooms && pos == 0 {
		if ri, ok := st.store.Room(room); !ok || ri.Record == nil {
			if st.provisional == nil {
				st.provisional = map[string]bool{}
			}
			st.provisional[room] = true
		}
		st.markRoom(room)
	}
	// M3.8a1 B12: the later of the watermark and the server's cursor.
	return st.newRead(room, max(st.marks[room], st.cursorTop(room), pos), true, "direct-start")
}

// listed notes a room a listing or a join named for this account.
func (st *sessionState) listed(room string) {
	if st.listedRooms == nil {
		st.listedRooms = map[string]bool{}
	}
	if !st.listedRooms[room] {
		// A mute may reach it (sendBare; found by the re-check of the
		// M2.2h3 fixes: a thread joined after its room was muted).
		st.mutesChanged = true
	}
	st.listedRooms[room] = true
}

// joinedRead notes a room joined while running, by a membership change or
// as a later listing shows: its R starts at 0 when its first recovery
// ends, so all it holds counts as unread (N96; agreed with the user after
// the hand check of #70). A room named before (listedRooms), or that has
// an R, is not a join: a room_update may name a room again, and a room
// may have had no track, on a server without history (found by the code
// review).
func (st *sessionState) joinedRead(room string) {
	if st.listedRooms[room] {
		return
	}
	if rs := st.reads[room]; rs != nil && !rs.direct {
		return
	}
	if st.joined == nil {
		st.joined = map[string]bool{}
	}
	st.joined[room] = true
}

// resetReads forgets the read cursors at a change to another account:
// they were the previous one's. A tracked room's R starts again after its
// next recovery; a direct room's at 0, with what it holds counted for the
// new user_id, and sent again (found by the code review: the UI forgot
// them, and nothing came again).
func (st *sessionState) resetReads() {
	// The new account's first listing is its start (N96).
	st.readsListed = false
	// N96: a room first seen after the change gets its watermark from the
	// new account's listing; a direct room held now starts at 0 below.
	clear(st.marks)
	clear(st.provisional)
	clear(st.joined)
	clear(st.readAt)
	clear(st.listedRooms)
	clear(st.cursors) // M3.8a1 B13: the previous account's
	clear(st.send.rooms)
	clear(st.send.pending) // M3.8a2 B11
	// st.restarted stays: the log is the server's, not the account's, and
	// the new account's cursor for a restarted room was saved against the
	// old log (N96, F5). Every room's epoch changes (epoch.go).
	st.acctEpoch = st.nextEpoch()
	tracked := 0
	for _, room := range slices.Sorted(maps.Keys(st.reads)) {
		if st.reads[room].direct {
			st.reads[room] = &readState{direct: true, counted: map[store.LogID]forYou{}}
			st.readsYou = "" // count again for the new user_id
			st.note("r-set", "room", room, "r", 0, "why", "account-change", "direct", true, "saved", 0, "server", 0)
		} else {
			delete(st.reads, room)
			tracked++
		}
	}
	if tracked > 0 {
		st.note("r-forget", "room", "*", "why", "account-change", "tracked", tracked)
	}
}

// settle gives a tracked room its R once its first recovery of this
// process ended, completed or failed (N96): what it holds then counts as
// read, as the web client does with no saved cursor (the M2.2f mockup's
// decision 5). R is the room's newest message, or its head when that is
// greater: a failed recovery holds little, and the retry's page must not
// count (found by the spec review). A room that was direct, and has
// messages that came live unread, keeps them unread: R goes just below
// the oldest of them. A room joined while running (joinedRead) starts at
// 0, or at what was read of it while direct, or at the server's cursor
// (M3.8a1 B11). R goes lower, to the later of the cursor the last run
// saved and the server's, when that is below it (savedStart), and higher,
// to the server's, when that is above it (B9).
func (st *sessionState) settle(room string) {
	rs := st.reads[room]
	// N99: the edited mentions of a direct room stay when it is settled,
	// joined or opened (they are at or below its R); recount cleared them.
	var edited map[store.LogID]bool
	if rs != nil {
		edited = rs.edited
	}
	keep := func(nrs *readState) {
		// Only those at or below R: one above it, as a saved cursor can
		// leave one, is counted by the count from R (F2).
		for id := range edited {
			if id <= nrs.r {
				if nrs.edited == nil {
					nrs.edited = map[store.LogID]bool{}
				}
				nrs.edited[id] = true
			}
		}
	}
	if pos := st.readAt[room]; pos > 0 {
		// M3.10h B1: what was loaded before the join counts as read. N96:
		// R starts at the position at the join, or at the server's cursor
		// when that is later. A join rings once for what is after it
		// (N100); a thread rings nothing.
		delete(st.readAt, room)
		if rs != nil {
			pos = max(pos, rs.readTo) // read since, not a watermark
		}
		joined := st.joined[room]
		delete(st.joined, room)
		server := st.cursorTop(room)
		nrs := st.newRead(room, max(pos, server), false, "read-before-join")
		nrs.joinRing = joined
		t := st.tracks[room]
		nrs.savedRetry = !joined && t != nil && t.phase == PhaseFailed
		keep(nrs)
		return
	}
	if st.joined[room] {
		delete(st.joined, room)
		var r store.LogID
		if rs != nil {
			r = rs.r
		}
		server := st.cursorTop(room)
		nrs := st.newRead(room, max(r, server), false, "joined")
		// M3.8a1 B11: a cursor that R starts at ends the join, as a read
		// does, not one below what was read of the room while direct. It
		// rings once all the same, for what is above its start.
		nrs.joined, nrs.joinRing = server == 0 || server < r, true
		keep(nrs)
		return
	}
	t := st.tracks[room]
	failed := t != nil && t.phase == PhaseFailed
	why := "first-recovery"
	if failed {
		why = "failed-recovery"
	}
	r := st.store.Newest(room)
	if ri, ok := st.store.Room(room); ok {
		r = max(r, ri.Head)
	}
	if rs != nil && rs.direct {
		// It counted live messages before its recovery: a thread opened,
		// or a top-level room that was direct and is tracked now (history
		// gained on a reconnect, N96; a server without rooms, N6).
		why = "was-direct"
		if st.parent(room) != "" {
			why = "thread-opened"
		}
	}
	if rs != nil && rs.count > 0 {
		lo := r + 1
		for id := range rs.counted {
			lo = min(lo, id)
		}
		r = max(rs.r, lo-1)
	} else if rs != nil {
		r = max(r, rs.r)
	}
	// N96 (changed 2026-12-12): what the last run saved as read starts the
	// count, so messages that came while apron-tui was closed are unread.
	var readTo store.LogID
	if rs != nil {
		readTo = rs.readTo
	}
	start, saved := st.savedStart(room, r, readTo)
	if start > 0 {
		r = start
	}
	server := st.cursorTop(room)
	r = max(r, server) // M3.8a1 B9, N184
	nrs := st.setRead(room, r, false, why, saved, "failed", failed)
	nrs.savedRetry = failed && start > 0 // a cursor started it lower (F3)
	keep(nrs)
}

// savedStart is where a read cursor starts the room's count below r (the
// R settle would use otherwise), or 0 for none, and the saved cursor (what
// the log line says, F7). The cursor is the later of the saved one
// (savedRead) and the server's (M3.8a1 B1), raised to your newest message
// held with an id above it and at or below r (N128). None (0, 0) when
// there is neither cursor or the start would not be below r. A room whose
// log started over in this process takes no saved cursor (N96, N3). The
// start is never below readTo, what a Read, a mark or the server's cursor
// moved the room's R to in this process: the saved cursor of a process
// that writes no state is the file's, raised by this run's reads (F4,
// N101), and readTo stays the floor where it was not raised.
func (st *sessionState) savedStart(room string, r, readTo store.LogID) (start, saved store.LogID) {
	if st.userID == "" {
		return 0, 0
	}
	var sv store.LogID
	if st.saved != nil && st.restarted[room] == 0 {
		sv = max(st.savedRead(room), 0)
	}
	from := max(sv, st.cursorTop(room))
	if from <= 0 || from >= r {
		return 0, 0
	}
	start = max(from, readTo, st.store.NewestFrom(room, st.userID, from, r))
	if start >= r {
		return 0, 0
	}
	return start, sv
}

// syncUnread applies the reads the UI made, counts again what changed,
// and sends each room's Unread that differs from the last one sent. It
// runs after each turn of the loop, and between connections after a
// Read. A tracked room's R waits for its first recovery to end (settle);
// a direct room's starts at its watermark (markRoom) with its first
// change after the first Live: what it held when first seen is read (N96).
func (s *Session) syncUnread(st *sessionState, emit func(Event)) {
	if st.store == nil {
		return
	}
	if st.readsYou != st.userID {
		// Another user_id: what is yours changed.
		st.readsYou = st.userID
		for room, rs := range st.reads {
			st.recount(room, rs, false)
			st.note("recounted", "room", room, "r", rs.r, "direct", rs.direct, "count", rs.count, "mentions", rs.mentions)
		}
	}
	// The R of a tracked room is set from its phase, not from an event:
	// a failure reported once is not reported again (found by the spec
	// review).
	for room, t := range st.tracks {
		if t.readOnly || t.phase != PhaseLive && t.phase != PhaseFailed || room == "" {
			continue
		}
		if rs := st.reads[room]; rs == nil || rs.direct {
			st.settle(room)
		}
	}
	reads := s.takeReads()
	for _, k := range sortedReads(reads) {
		st.applyRead(k, reads[k])
	}
	marked := s.applyMarks(st)
	for room, asks := range s.takeEdited() {
		if rs := st.reads[room]; rs != nil {
			epoch := st.epoch(room)
			for _, a := range asks {
				if a.epoch == epoch { // N3
					delete(rs.edited, a.id)
				}
			}
		}
	}
	// Before the first Live, the rooms to track are not known yet, and
	// the changes are dropped: kept, they would grow with each message
	// (found by the re-check of the review fixes); the first count walks
	// the room anyway. After settle: a room that settles this turn counts
	// what it held before, and what came with its recovery is read (N96).
	st.store.TakeChanged(func(room string, id store.LogID) {
		if !st.wasLive || room == "" || st.onlyRead(room) {
			return // no pane shows the default room; a room only read counts nothing
		}
		rs := st.reads[room]
		if rs == nil {
			if t := st.tracks[room]; t != nil && t.phase != PhaseDirect {
				return // its R waits for its recovery
			}
			// N96: from the room's watermark, not 0: what it held when
			// first seen is read, edited or moved in or not.
			st.startDirect(room)
			return
		}
		st.update(room, rs, id)
	})
	st.missed(emit)
	for room := range st.marks {
		if _, ok := st.store.Room(room); !ok {
			delete(st.marks, room) // N96: eviction dropped the room (N37); taken again when it is next seen
			delete(st.provisional, room)
		}
	}
	for room := range st.cursors {
		if _, ok := st.store.Room(room); !ok {
			delete(st.cursors, room) // M3.8a1 B13: bounded by the rooms held
		}
	}
	for room := range st.send.rooms {
		if _, ok := st.store.Room(room); !ok {
			st.forgetSend(room) // M3.8a2 B11: bounded by the rooms held
		}
	}
	for room, rs := range st.reads {
		if _, ok := st.store.Room(room); !ok {
			delete(st.reads, room) // eviction dropped the room (N37)
			continue
		}
		var edited store.LogID
		for id := range rs.edited {
			if edited == 0 || id < edited {
				edited = id
			}
		}
		// An edited mention below R counts as a mention; one after R is
		// counted already, as a mention.
		n := len(rs.edited)
		u := Unread{RoomID: room, R: rs.r, Count: rs.count + n, Mentions: rs.mentions + n,
			Replies: rs.replies, Lower: st.lower(room, rs.r), Edited: edited, EditedMentions: n, Saved: st.savedRead(room),
			Epoch: st.epoch(room)}
		sent := rs.sent
		sent.Reset = false
		if !rs.hasSent || u != sent {
			u.Reset = !rs.hasSent
			rs.sent, rs.hasSent = u, true
			emit(u)
		}
		if !st.holdScope {
			st.sendScope(room, &rs.scopeState, emit)
		}
	}
	if !st.holdScope {
		st.sendBare(emit)
		st.sendQuiet(emit)
	}
	st.syncThreads(emit) // M3.1a
	// After the counts they changed (slice M2.4b).
	for _, mk := range marked {
		emit(mk)
	}
}

// missed rings once for each room whose recovery after the first, as
// after a reconnect, ended with more mentions, or more messages, counted
// than when it started (docs/DESIGN.md §8.11): its records do not ring one
// by one. A first recovery rings nothing, what it brings being read
// (N96), nor does the retry of a first recovery that failed, for a room
// that settled from a saved cursor or the server's (savedRetry, F3); but a
// room joined while running has a first load that rings once for what it
// holds (the user's decisions in the M2.2f2 review). A room whose recovery
// stopped without ending (it lost its track: a connection without history
// or without a listing) ends it there: a stale start would ring later for
// what rang live (found by the reviews).
func (st *sessionState) missed(emit func(Event)) {
	for room, rs := range st.reads {
		if rs.direct {
			continue
		}
		if st.rowless(room) {
			// no row, no missed ring. Its recovery ends here, as one
			// that lost its track: a stale start would ring later, once
			// it has a row, for what rang live meanwhile.
			rs.recovering, rs.joinRing, rs.recHad = false, false, nil
			continue
		}
		t := st.tracks[room]
		switch {
		case rs.joinRing:
			rs.joinRing = false
			st.ringMissed(room, rs, 0, 0, true, emit)
		case t == nil || t.phase == PhaseLive || t.phase == PhaseFailed:
			if rs.recovering {
				rs.recovering = false
				if rs.savedRetry {
					// The retry of a failed first recovery (F3): it
					// rings nothing, and ends the case once it is live.
					rs.savedRetry = t == nil || t.phase != PhaseLive
				} else {
					st.ringMissed(room, rs, rs.recMentions, rs.recCount, false, emit)
				}
				rs.recHad = nil
			}
		case !rs.recovering:
			rs.recovering, rs.recMentions, rs.recCount = true, rs.mentions, rs.count
			rs.recHad = maps.Clone(rs.counted)
		default:
			rs.recMentions, rs.recCount = min(rs.recMentions, rs.mentions), min(rs.recCount, rs.count)
		}
	}
}

// ringMissed rings once for what came in the room beyond mentions and
// count: mentions, and new messages, in a private room or not. firstLoad:
// it is the first load of a room joined while running. The Notify says how
// many of each (slice M4.5c), counted by message against recHad: the
// differences of the room's counts would take an edit's mention, or a
// deletion, off the new messages (found by the code review). They stay the
// least, so that no kind in Why has a count of 0: a message that stopped
// counting during the recovery and counts again is in recHad. Why is of the
// room's counts alone, so it can lack a kind that has a count, where unread
// messages were deleted meanwhile: it decides the ring, and the counts what
// a banner says.
func (st *sessionState) ringMissed(room string, rs *readState, mentions, count int, firstLoad bool, emit func(Event)) {
	n := Notify{RoomID: room, Missed: true, FirstLoad: firstLoad, Private: st.private(room)}
	for id, f := range rs.counted {
		was, had := rs.recHad[id]
		if !had {
			n.Messages++
			if f != forMention {
				n.Others++
			}
		}
		if f == forMention && (!had || was != forMention) {
			n.Mentions++
		}
	}
	n.Messages = max(n.Messages, rs.count-count)
	n.Mentions = max(n.Mentions, rs.mentions-mentions)
	n.Others = max(n.Others, n.Messages-n.Mentions)
	if rs.mentions > mentions {
		n.Why |= WhyMention
	}
	if rs.count > count {
		n.Why |= WhyJoined
		if n.Private {
			n.Why |= WhyPrivate
		}
	}
	st.ring(n, emit)
}

// lower reports whether the room's counts at r are a lower bound
// (docs/DESIGN.md §4.5): its last recovery failed; or the store holds a
// position P of missing messages with r at or below it (MissingAfter: a
// reconnect without history or without rooms sets it to the newest position
// the room reached, or its tip's top if higher (N154), and so does eviction
// of a direct room; only a completed recovery that queues no other, or the
// room starting over or being forgotten, clears it); or the room is
// covered and its tip does not reach back to r, nor to the floor. The "no
// history" row and the memory flag are display only and not asked here.
func (st *sessionState) lower(room string, r store.LogID) bool {
	if t := st.tracks[room]; t != nil && t.phase == PhaseFailed {
		return true
	}
	if st.store.Mode(room) == store.Failed || st.store.MissingAfter(room, r) {
		return true
	}
	if st.store.Mode(room) != store.Covered {
		return false
	}
	tip, ok := st.store.Tip(room)
	if !ok {
		return true
	}
	ri, _ := st.store.Room(room)
	return tip.Lo > r+1 && !(ri.Floor > 0 && tip.Lo <= ri.Floor)
}
