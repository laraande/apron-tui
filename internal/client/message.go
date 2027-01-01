package client

import (
	"encoding/json/jsontext"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// messageFrame handles a message notification: a transient notice is
// shown at once and never buffered (docs/DESIGN.md §6.3); a record goes
// by its room's phase.
func (l *loop) messageFrame(raw jsontext.Value) {
	if l.store == nil || raw.Kind() != '{' {
		return
	}
	var m proto.Message
	if err := proto.Unmarshal(raw, &m); err != nil {
		l.s.log.Debug("dropped invalid message", "reason", err.Error())
		return
	}
	l.typingMessage(&m) // M3.9b1 B4: as it arrives, buffered or not
	// A room that waits for a row (waiting) takes no live message: it
	// recovers from its saved position when it gets one. A message moved
	// into it still applies, for the room it left (N66).
	if !m.Transient() && (m.PrevRoomID == "" || m.PrevRoomID == m.RoomID) && l.waiting(m.RoomID) {
		lg, _ := proto.ParseLogID(m.LogID)
		l.noteWaitDrop(m.RoomID, lg, lg)
		return
	}
	if m.Transient() {
		l.applied(MessageApplied{Change: ChangeNotice, Message: m, Raw: raw, RoomTitle: l.roomTitle(m.RoomID)})
		return
	}
	l.liveMessage(&m, raw)
	l.cameLive(&m)
}

// applied reports a message that changed what is shown, or a transient
// notice: on a server that learns its rooms from messages, its room is
// one from now on, sent before it (RoomList).
func (l *loop) applied(ev MessageApplied) {
	l.st.side.message(ev.Change, ev.Message.RoomID, ev.RoomTitle)
	l.sendRooms()
	l.emit(ev)
}

// applyMessage applies a message notification (§3.5.3) and reports it when
// it changed what is shown, or when it is a transient notice. It takes the
// raw records of history pages and of a room's buffer; a live record,
// decoded once by messageFrame, goes to applyDecoded.
func (l *loop) applyMessage(raw jsontext.Value) {
	if l.store == nil || raw.Kind() != '{' {
		return
	}
	var m proto.Message
	if err := proto.Unmarshal(raw, &m); err != nil {
		l.s.log.Debug("dropped invalid message", "reason", err.Error())
		return
	}
	if m.Transient() {
		l.applied(MessageApplied{Change: ChangeNotice, Message: m, Raw: raw, RoomTitle: l.roomTitle(m.RoomID)})
		return
	}
	l.applyDecoded(&m, raw)
}

// applyDecoded applies message record m, decoded from raw, and reports it
// when it changed what is shown. It returns the candidate of m's own
// snapshot, taken before it applied, for liveApply; nil when its ids are
// not log_ids.
func (l *loop) applyDecoded(m *proto.Message, raw jsontext.Value) *candidate {
	// §2.3, §3.5.4: the store installs only the snapshots that win, and an
	// embedded reply_to snapshot installs like any other. Report the outer
	// message only when its own snapshot won, and the reply target when its
	// embedded snapshot changed a row that is shown.
	outer := l.before(*m, raw)
	var inner *candidate
	var rt struct {
		ReplyTo jsontext.Value `json:"reply_to"`
	}
	if m.ReplyTo != nil && m.ReplyTo.LogID != "" && proto.Unmarshal(raw, &rt) == nil {
		inner = l.before(*m.ReplyTo, rt.ReplyTo)
	}
	was, innerWas := l.writerBefore(outer), l.writerBefore(inner)
	if !l.store.ApplyMessage(raw) {
		return outer
	}
	if m.From != nil {
		l.noteSenderName(m.RoomID, m.From.UserID)
	}
	// The embedded snapshot may record another name for a sender the index
	// counts; one it does not count marks nothing.
	if rt := m.ReplyTo; rt != nil && rt.From != nil && l.s.People().Holds(l.st.users.newest(rt.From.UserID)) {
		l.noteSenderName(rt.RoomID, rt.From.UserID)
	}
	l.noteWriter(outer, was)
	l.noteWriter(inner, innerWas)
	if outer != nil {
		// M3.3a1, B2: a room with no complete member list counts its
		// senders. Only a sender the index does not count yet marks a
		// rebuild: not a system identity, and not in a room whose set the
		// visit bound cut (a rebuild would cut it again).
		if sm, ok := l.store.Message(outer.id); ok && sm.From != "" && !strings.HasPrefix(sm.From, "~") &&
			!l.store.MembersListed(sm.RoomID) {
			if x := l.s.People(); x.complete(sm.RoomID) && !x.IsMember(sm.RoomID, l.st.users.newest(sm.From)) {
				l.markPeople()
			}
		}
	}
	if inner != nil {
		if ch, ok := inner.after(l, false); ok {
			l.applied(MessageApplied{Change: ch, Message: inner.m, Raw: inner.raw, RoomTitle: l.roomTitle(inner.m.RoomID)})
		}
	}
	if outer != nil {
		if ch, ok := outer.after(l, true); ok {
			l.applied(MessageApplied{Change: ch, Message: *m, Raw: raw, RoomTitle: l.roomTitle(m.RoomID)})
		}
	}
	return outer
}

// noteSenderName marks a rebuild of the people index when sender uid's
// newest message in room is their newest that the index knows of, over all
// its rooms and their IDs, and records another name than the index has
// (N86). It marks none for a sender whose recorded name does not count
// (recordedName) or who is a person of the index, nor in a room with a
// complete member list, nor for one the visit bound cut out of the room.
func (l *loop) noteSenderName(room, uid string) {
	if strings.HasPrefix(uid, "~") || l.store.MembersListed(room) {
		return
	}
	r := l.recordedName(room, uid)
	if r.id == 0 {
		return
	}
	x, newest := l.s.People(), l.st.users.newest(uid)
	if _, person := x.ByID(newest); person {
		return
	}
	// The room's own set, not IsMember: a thread's parent may hold them.
	if set := x.rooms[room]; !x.complete(room) && (set == nil || !set.has(newest)) {
		return
	}
	if had := x.said[newest]; !r.before(had) && keptName(r.name) != had.name {
		l.markPeople()
	}
}

// candidate is a snapshot in a message notification, with what the store
// held for its message before it was applied.
type candidate struct {
	m    proto.Message
	raw  jsontext.Value
	id   store.LogID
	log  store.LogID
	prev store.Message
	had  bool // prev is set and was a delivered row
}

func (l *loop) before(m proto.Message, raw jsontext.Value) *candidate {
	id, err1 := proto.ParseLogID(m.MessageID)
	lg, err2 := proto.ParseLogID(m.LogID)
	if err1 != nil || err2 != nil {
		return nil
	}
	c := &candidate{m: m, raw: raw, id: id, log: lg}
	if pm, ok := l.store.Message(id); ok && pm.Delivered {
		c.prev, c.had = pm, true
	}
	return c
}

// after reports whether the candidate's snapshot is now the shown row and
// differs from before, and how. A reply target (delivered false) is
// reported only when it was already a row: an embedded snapshot alone is
// not one (N25).
func (c *candidate) after(l *loop, delivered bool) (Change, bool) {
	cur, ok := l.store.Message(c.id)
	if !ok || !cur.Delivered || cur.Log != c.log {
		return 0, false
	}
	if c.had && c.prev.Log == cur.Log {
		return 0, false // the same snapshot again
	}
	if !delivered && !c.had {
		return 0, false
	}
	var prev jsontext.Value
	if c.had {
		prev = c.prev.Raw
	}
	return classify(&c.m, prev), true
}
