package client

import (
	"bytes"
	"encoding/json/jsontext"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The bell's triggers (docs/DESIGN.md §8.11; slice M2.2f2). The session
// knows what came live, whom a message mentions or replies to, which rooms
// are private, and the mutes and dnd the server keeps (§4.5); the UI knows
// which room is in view, which triggers the user chose (config.toml's
// notify_about, as the web client's "Notify me about"), the rate rule, and
// the output (notify).

// NotifyWhy is the set of triggers a message matches: the triggers of
// §4.9.2, as the web client names its scopes (notify-scopes.ts).
type NotifyWhy uint8

const (
	// WhyMention: it mentions you (body.mentions), or a live edit added
	// you to them (§4.4; N99).
	WhyMention NotifyWhy = 1 << iota
	// WhyReply: it replies to a message of yours: held, or embedded in
	// the reply (§3.5.4).
	WhyReply
	// WhyPrivate: it is in a private room, or in a thread of one.
	WhyPrivate
	// WhyJoined: it is in a room you joined, or in a thread of one.
	WhyJoined
)

// Notify is a ring for a room: something in it is for you. The UI rings
// when Why holds a trigger the user chose (only WhyMention in a muted
// room), unless the room is in view (docs/DESIGN.md §4.5, §8.11).
type Notify struct {
	RoomID string
	Why    NotifyWhy
	// Missed: a recovery brought them, as after a reconnect, or the first
	// load of a room joined while running; it rings once, not once a
	// message.
	Missed bool
	// Muted: the room, or the room of a thread, is muted (§4.5.3).
	Muted bool
	// Edited is the message an edit made mention you (N99); 0 otherwise.
	// It rings in the room in view too while that message is not drawn.
	Edited store.LogID
	// UserID and Name are the sender of a live message, or the author of
	// the edited one: the newest user_id of the account (N87), and the
	// name the room shows for them, the kept one before the recorded one.
	// Both are "" where Missed, and for a message that names no sender.
	// Server text: sanitize it (slice M4.5a, the banner).
	UserID, Name string
	// FirstLoad: Missed, and what brought it is the first load of a room
	// joined while running, also one that someone added you to while the
	// connection was down (M4.5a, B13).
	FirstLoad bool
	// Messages, Mentions and Others, set only where Missed, count what is
	// unread and was not when the recovery started (N100; slice M4.5c,
	// B4): the new messages, the mentions, and the new messages that do
	// not mention you. An unread message that an edit made mention you
	// meanwhile is in Mentions alone, so Mentions can be more than
	// Messages. One that stopped counting and counts again is in them only
	// where the room's count had fallen below its start. They say what
	// came, and Why whether it rings: a kind can have a count and not be in Why, where unread messages
	// were deleted meanwhile. A live message's event has none of them.
	Messages, Mentions, Others int
	// Private, set only where Missed: the room is private, or a thread of
	// one. Why says so only where the room has more unread messages than
	// before.
	Private bool
}

func (Notify) event() {}

// liveApply applies a live message that its room does not buffer, and
// rings for it (docs/DESIGN.md §8.11): a creation snapshot (log_id ==
// message_id) not from you, or an edit that adds you to its mentions.
// Records from recoveries and buffers never ring one by one.
func (l *loop) liveApply(m *proto.Message, raw jsontext.Value) {
	c := l.applyDecoded(m, raw)
	if c == nil || l.store == nil || m.RoomID == "" || l.st.onlyRead(m.RoomID) {
		// The default room: no pane or mark shows it (found by the code
		// and spec reviews).
		return
	}
	cur, ok := l.store.Message(c.id)
	you := l.st.userID
	if !ok || !cur.Delivered || cur.Log != c.log || cur.Deleted || cur.RoomID != m.RoomID ||
		you == "" || cur.From == you || c.had && c.prev.Log == cur.Log {
		return // not the shown snapshot, or not new
	}
	n := Notify{RoomID: m.RoomID}
	if c.id != c.log {
		// An edit: it rings when it adds you (§4.4), and marks a message
		// already read unread (N99, the user's decision for M2.2f2).
		if !c.had || c.prev.Mentions(you) || !cur.Mentions(you) {
			return
		}
		n.Why, n.Edited = WhyMention, c.id
		l.st.editMention(m.RoomID, c.id)
	} else {
		n.Why = l.st.why(m.RoomID, cur, you)
	}
	if cur.From != "" {
		n.UserID = l.st.users.newest(cur.From)
		n.Name = l.senderName(m, cur.From)
	}
	l.st.ring(n, l.emit)
}

// senderName is the name the room shows for uid, the sender of m: the kept
// one (shownName, N168), else the one m records.
func (l *loop) senderName(m *proto.Message, uid string) string {
	if n, ok := l.st.users.shownName(uid, l.st.userID); ok {
		return n
	}
	if m.From == nil {
		return ""
	}
	name, _ := m.From.Name.Get()
	return keptName(name)
}

// why is the triggers a new message of the room matches.
func (st *sessionState) why(room string, m store.Message, you string) NotifyWhy {
	var w NotifyWhy
	if m.Mentions(you) {
		w |= WhyMention
	}
	if st.repliesToYou(m, you) {
		w |= WhyReply
	}
	if st.rowless(room) {
		// a room with no row, held by the store or not, never rings
		// for being private or joined.
		return w
	}
	if st.private(room) {
		w |= WhyPrivate
	}
	if st.store.Joined(room) || st.store.Joined(st.parent(room)) {
		w |= WhyJoined
	}
	return w
}

// rowless reports a joined room, or a thread of one, that has no row:
// past the room limit (docs/DESIGN.md §4.6). It is not Private or
// Joined for the bell and the counts, so that it acts the same held or
// dropped.
func (st *sessionState) rowless(room string) bool {
	return st.rowlessOf(room, st.parent(room))
}

// rowlessOf is rowless for a room whose parent is known.
func (st *sessionState) rowlessOf(room, parent string) bool {
	if st.side.rows[room] != nil {
		return false
	}
	return st.joinedNoRow(room) || parent != "" && st.joinedNoRow(parent)
}

// repliesToYou reports whether m replies to a message of you: the target
// as the store holds it, a row, or the snapshot embedded in the reply,
// which installs first (§3.5.4; found by the code review: a bare target
// not held is not yours).
func (st *sessionState) repliesToYou(m store.Message, you string) bool {
	if m.ReplyTo == 0 || you == "" {
		return false
	}
	t, ok := st.store.Message(m.ReplyTo)
	return ok && t.From == you && !t.Deleted
}

// RoomScope is what a room is for the bell's triggers (notify_about), and
// whether it is muted (§4.5.3): what the UI needs to count what is for
// you in it (the record of docs/DESIGN.md §8.11; slice M2.2f4). It is
// sent with a room's first Unread, and when it changes.
type RoomScope struct {
	RoomID string
	// Private: the room, or the room of a thread, is private (§4.2.4);
	// Joined: you are in it, or in the room of a thread.
	Private, Joined bool
	// Muted: the room, or the room of a thread, is muted (§4.5.3), until
	// MutedUntil when that is not zero. No event comes when it ends.
	Muted      bool
	MutedUntil time.Time
	// Own: the room carries a mute of its own room_id, until OwnUntil
	// when that is not zero; for a thread, apart from its room's (N104):
	// what m unmutes (slice M2.2h3).
	Own      bool
	OwnUntil time.Time
}

// OwnAt reports whether the room's own mute holds at now.
func (r RoomScope) OwnAt(now time.Time) bool {
	return r.Own && (r.OwnUntil.IsZero() || now.Before(r.OwnUntil))
}

// MutedAt reports whether the room is muted at now.
func (r RoomScope) MutedAt(now time.Time) bool {
	return r.Muted && (r.MutedUntil.IsZero() || now.Before(r.MutedUntil))
}

func (RoomScope) event() {}

// Quiet says whether the server silences you: your status is dnd
// (§4.5.1), or you muted everything (§4.5.3), the mute until Until when
// that is not zero. Nothing rings, and the UI shows no record in the
// terminal. It is sent when it changes; off before the first. The session
// sends no event of its own when Until passes.
type Quiet struct {
	On    bool
	Until time.Time
	// DND and Paused say which silences you, for the Preferences overlay
	// (slice M2.2h1): your status is dnd, and you muted everything (until
	// Until). On is either.
	DND, Paused bool
}

// At reports whether you are silenced at now: dnd holds until your
// status changes, a pause until Until.
func (q Quiet) At(now time.Time) bool {
	return q.On && (q.DND || q.Until.IsZero() || now.Before(q.Until))
}

func (Quiet) event() {}

// sendScope sends the room's RoomScope when it changed.
func (st *sessionState) sendScope(room string, rs *scopeState, emit func(Event)) {
	now := time.Now()
	// The records are decoded only when they change: this runs for each
	// room after each turn (the Pi budget; found by the code review).
	private, parent := rs.own.get(st, room)
	if !private && parent != "" {
		private, _ = rs.parentRec.get(st, parent)
	}
	sc := RoomScope{RoomID: room, Private: private,
		Joined: st.store.Joined(room) || parent != "" && st.store.Joined(parent)}
	if st.rowlessOf(room, parent) {
		sc.Private, sc.Joined = false, false
	}
	for _, r := range []string{room, parent} {
		if !st.mutes.room(r, now) {
			continue
		}
		until := st.mutes.rooms[r]
		if r == room {
			sc.Own, sc.OwnUntil = true, until
		}
		switch {
		case !sc.Muted || until.IsZero():
			sc.MutedUntil = until
		case !sc.MutedUntil.IsZero():
			sc.MutedUntil = maxTime(sc.MutedUntil, until)
		}
		sc.Muted = true
	}
	if !rs.scoped || sc != rs.scope {
		rs.scope, rs.scoped = sc, true
		emit(sc)
	}
}

// sendQuiet sends Quiet when it changed.
func (st *sessionState) sendQuiet(emit func(Event)) {
	var q Quiet
	if st.mutes.all(time.Now()) {
		q.Paused, q.Until = true, *st.mutes.everything
	}
	q.DND = st.dnd
	q.On = q.DND || q.Paused
	if q != st.quiet {
		st.quiet = q
		emit(q)
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// ring emits n unless it matches nothing, or the server silences you:
// dnd, or a mute of everything (§4.5.1, §4.5.3). A room's mute goes with
// it for the UI, which lets mentions through (the suggested convention).
func (st *sessionState) ring(n Notify, emit func(Event)) {
	if n.Why == 0 || st.dnd || st.mutes.all(time.Now()) {
		return
	}
	n.Muted = st.mutes.room(n.RoomID, time.Now()) || st.mutes.room(st.parent(n.RoomID), time.Now())
	if st.rlog != nil { // whyNames only for a log
		st.note("notify", "room", n.RoomID, "why", whyNames(n.Why), "missed", n.Missed, "muted", n.Muted, "edited", n.Edited)
	}
	emit(n)
}

// record is the room's record as the store holds it: its private flag and
// parent.
func (st *sessionState) record(room string) (private bool, parent string) {
	st.recordWork++
	ri, ok := st.store.Room(room)
	if !ok || ri.Record == nil {
		return false, ""
	}
	var rec struct {
		Private bool   `json:"private"`
		Parent  string `json:"parent_room_id"`
	}
	// Best effort, as roomOf reads it: from a member of the wrong type on, the
	// fields stay empty. The store sorts a record's members, so a private of
	// the wrong type leaves the parent read.
	_ = proto.Unmarshal(ri.Record, &rec)
	return rec.Private, rec.Parent
}

// scopeState is a room's RoomScope last sent, none before the first
// (scoped), and the room's record and its parent's, decoded (sendScope).
type scopeState struct {
	scope          RoomScope
	scoped         bool
	own, parentRec recCache
}

// sendBare sends the RoomScope of the listed rooms without a read state
// that a mute reached, or reaches: muted, or a thread of a muted room
// (§4.5.3 "it applies only in that room and its threads"). They are looked
// for only after a status came or a room was listed (the Pi budget: one
// record decoded per room without a read state, on those turns only);
// once a room has a read state, its own takes over.
func (st *sessionState) sendBare(emit func(Event)) {
	for room, ss := range st.bare {
		if _, ok := st.store.Room(room); !ok || st.reads[room] != nil {
			delete(st.bare, room)
			continue
		}
		st.sendScope(room, ss, emit)
	}
	if !st.mutesChanged {
		return
	}
	st.mutesChanged = false
	if len(st.mutes.rooms) == 0 {
		return
	}
	now := time.Now()
	for _, room := range st.store.RoomIDs(false) {
		if st.reads[room] != nil || st.bare[room] != nil {
			continue
		}
		if !st.mutes.room(room, now) {
			if p := st.parent(room); p == "" || !st.mutes.room(p, now) {
				continue
			}
		}
		if st.bare == nil {
			st.bare = map[string]*scopeState{}
		}
		ss := &scopeState{}
		st.bare[room] = ss
		st.sendScope(room, ss, emit)
	}
}

// recCache is what a room's record says (record), kept until the store
// holds another snapshot of it.
type recCache struct {
	ok      bool           // filled
	raw     jsontext.Value // the record decoded; the store never changes one in place
	private bool
	parent  string
}

// get is record(room), decoded again only when the room's record changed:
// comparing the bytes is far cheaper than decoding them. A record's
// log_id alone does not tell (a record without one is 0, N2).
func (c *recCache) get(st *sessionState, room string) (private bool, parent string) {
	ri, _ := st.store.Room(room)
	if !c.ok || !bytes.Equal(c.raw, ri.Record) || (c.raw == nil) != (ri.Record == nil) {
		c.private, c.parent = st.record(room)
		c.ok, c.raw = true, ri.Record
	}
	return c.private, c.parent
}

// private reports whether the room, or the room of a thread, is private
// (§4.2.4; §4.9.2 "and in their threads").
func (st *sessionState) private(room string) bool {
	p, parent := st.record(room)
	if !p && parent != "" {
		p, _ = st.record(parent)
	}
	return p
}

// parent is the room of a thread; "" for a top-level room.
func (st *sessionState) parent(room string) string {
	_, parent := st.record(room)
	return parent
}

// mutes are the user's mutes as the server sent them (§4.5.3): of
// everything, and of rooms. A zero time is until unmuted.
type mutes struct {
	everything *time.Time
	rooms      map[string]time.Time
	// roomBytes is the ids of rooms added up, kept in step with rooms.
	roomBytes int
	// limitLogged: the limit's line was logged for these mutes (muteRoom).
	limitLogged bool
}

// maxMuteIDBytes bounds the muted rooms' ids together (docs/DESIGN.md
// §4.6): ValidOpaqueID has no length bound, so a count alone does not
// bound memory.
const maxMuteIDBytes = 1 << 20

// dropMutes clears every mute, at a sign-in (§4.5.4), another account
// (§3.3.3) or a server frame without status (§3.1: no mutes; N159). The turn
// recomputes Quiet and every room's RoomScope, so they go out unmuted;
// mutesChanged is set as for a status notification.
func (st *sessionState) dropMutes() {
	if st.mutes.everything != nil || len(st.mutes.rooms) != 0 {
		st.mutesChanged = true
	}
	st.mutes = mutes{}
}

func (m mutes) all(now time.Time) bool {
	return m.everything != nil && (m.everything.IsZero() || now.Before(*m.everything))
}

func (m mutes) room(room string, now time.Time) bool {
	t, ok := m.rooms[room]
	return room != "" && ok && (t.IsZero() || now.Before(t))
}

// statusNotice applies a status notification: a mute of the user's, from
// any of their connections or at sign-in (§4.5.3, §4.5.4). Idle reports
// are other clients' business. While no frame of the connection has listed
// status, it applies to the mutes held instead (heldStatus, N159).
func (l *loop) statusNotice(params jsontext.Value) {
	ms := &l.st.mutes
	if !l.heedsStatus() {
		if l.held == nil {
			return // N159: before the params are read
		}
		ms = &l.held.mutes
	}
	var p struct {
		RoomID jsontext.Value `json:"room_id"`
		Mute   jsontext.Value `json:"mute"`
	}
	if proto.Unmarshal(params, &p) != nil || p.Mute == nil {
		return
	}
	room := ""
	if p.RoomID != nil {
		// F1, N160: a room_id that is present but not a room id (§2.4)
		// changes nothing: an empty one, and a null, too. Only an absent
		// one is the mute of everything.
		if p.RoomID.Kind() != '"' || proto.Unmarshal(p.RoomID, &room) != nil || !proto.ValidOpaqueID(room) {
			return
		}
	}
	var until time.Time
	on := false
	switch p.Mute.Kind() {
	case 't':
		on = true
	case 'f':
	case '0':
		var secs int64
		if proto.Unmarshal(p.Mute, &secs) != nil || secs <= 0 {
			return
		}
		on = true
		// Bounded: a year is as good as forever (§4.5.3 "Servers
		// without timed mutes treat seconds as true").
		until = time.Now().Add(time.Duration(min(secs, 366*24*3600)) * time.Second)
	default:
		return
	}
	if room != "" && on {
		if _, held := ms.rooms[room]; !held && !l.muteRoom(ms, room) {
			// Not kept, so no echo: a request for it ends as N110's
			// "nothing changed".
			return
		}
	}
	l.muteEchoed(room)
	l.st.mutesChanged = true
	if room == "" {
		ms.everything = nil
		if on {
			ms.everything = &until
		}
		return
	}
	if !on {
		if _, held := ms.rooms[room]; held {
			delete(ms.rooms, room)
			ms.roomBytes -= len(room)
		}
		return
	}
	if _, held := ms.rooms[room]; !held {
		ms.roomBytes += len(room)
	}
	if ms.rooms == nil {
		ms.rooms = map[string]time.Time{}
	}
	ms.rooms[room] = until
}

// muteRoom reports whether the mute of a room not yet muted is kept in ms:
// fewer rooms than the store's room limit are muted, and the ids stay within
// maxMuteIDBytes. The first refusal is logged, until the mutes are dropped.
// A timed mute that ended still counts until it is unmuted or dropped.
func (l *loop) muteRoom(ms *mutes, room string) bool {
	limit := l.s.cfg.Limits.WithDefaults().Rooms
	if len(ms.rooms) < limit && ms.roomBytes+len(room) <= maxMuteIDBytes {
		return true
	}
	if !ms.limitLogged {
		ms.limitLogged = true
		l.s.log.Info("muted rooms reached the limit; later rooms' mutes are not kept", "limit", limit)
	}
	return false
}
