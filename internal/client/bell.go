package client

import (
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
}

func (Notify) event() {}

// liveApply applies a live message that its room does not buffer, and
// rings for it (docs/DESIGN.md §8.11): a creation snapshot (log_id ==
// message_id) not from you, or an edit that adds you to its mentions.
// Records from recoveries and buffers never ring one by one.
func (l *loop) liveApply(m *proto.Message, raw jsontext.Value) {
	c := l.before(*m, raw)
	l.applyMessage(raw)
	if c == nil || l.store == nil || m.RoomID == "" {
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
	l.st.ring(n, l.emit)
}

// why is the triggers a new message of the room matches.
func (st *sessionState) why(room string, m store.Message, you string) NotifyWhy {
	var w NotifyWhy
	if m.Mentions(you) {
		w |= WhyMention
	}
	if m.ReplyTo != 0 {
		// The target as the store holds it: a row, or the snapshot
		// embedded in this reply, which installs first (§3.5.4; found by
		// the code review: a bare target not held rings nothing).
		if t, ok := st.store.Message(m.ReplyTo); ok && t.From == you && !t.Deleted {
			w |= WhyReply
		}
	}
	if st.private(room) {
		w |= WhyPrivate
	}
	if st.store.Joined(room) || st.store.Joined(st.parent(room)) {
		w |= WhyJoined
	}
	return w
}

// ring emits n unless it matches nothing, or the server silences you:
// dnd, or a mute of everything (§4.5.1, §4.5.3). A room's mute goes with
// it for the UI, which lets mentions through (the suggested convention).
func (st *sessionState) ring(n Notify, emit func(Event)) {
	if n.Why == 0 || st.dnd || st.mutes.all(time.Now()) {
		return
	}
	n.Muted = st.mutes.room(n.RoomID, time.Now()) || st.mutes.room(st.parent(n.RoomID), time.Now())
	emit(n)
}

// record is the room's record as the store holds it: its private flag and
// parent.
func (st *sessionState) record(room string) (private bool, parent string) {
	ri, ok := st.store.Room(room)
	if !ok || ri.Record == nil {
		return false, ""
	}
	var rec struct {
		Private bool   `json:"private"`
		Parent  string `json:"parent_room_id"`
	}
	if proto.Unmarshal(ri.Record, &rec) != nil {
		return false, ""
	}
	return rec.Private, rec.Parent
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
// are other clients' business.
func (l *loop) statusNotice(params jsontext.Value) {
	var p struct {
		RoomID string         `json:"room_id"`
		Mute   jsontext.Value `json:"mute"`
	}
	if proto.Unmarshal(params, &p) != nil || p.Mute == nil {
		return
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
	ms := &l.st.mutes
	if p.RoomID == "" {
		ms.everything = nil
		if on {
			ms.everything = &until
		}
		return
	}
	if !on {
		delete(ms.rooms, p.RoomID)
		return
	}
	if ms.rooms == nil {
		ms.rooms = map[string]time.Time{}
	}
	ms.rooms[p.RoomID] = until
}
