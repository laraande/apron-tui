package client

import (
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Who is typing (§4.6; docs/DESIGN.md §8.9 "Show typing"; slice M3.9b1,
// docs/briefs/M3.9b1.md): the others who said they type, per room, each
// until a time. The session owns them and their one timer; the watched
// room's go to the UI whole, in a Typing event.

// The limits of the typists (§9.8, B4, B7).
const (
	// MaxTypingRoom is how many are kept for one room, MaxTyping for one
	// connection. One more is ignored until another goes.
	MaxTypingRoom = 50
	MaxTyping     = 1000
	// MaxTypingTime is the longest one notification keeps a typist.
	MaxTypingTime = 30 * time.Second
	// MaxTypistIDBytes is the longest user_id of a typist, in bytes; one
	// with a longer one is ignored. §2.4 gives IDs no length, so without
	// it a hostile server's could fill the memory.
	MaxTypistIDBytes = 256
	// maxTypistNameBytes is how much of a notification's name is read.
	maxTypistNameBytes = 2048
)

// Typist is one user who is typing.
type Typist struct {
	UserID string
	// Name is the name the client keeps for them, "" for one cleared;
	// with none kept, or a user kept with no name field (N168), the latest
	// notification's, as sanitize.Ident shows it, "" where it had none
	// (B2). It is raw server text where it is the kept one.
	Name string
}

// Typing is who types in the watched room, in the order they started (B5);
// Who is nil for nobody. It is sent when that changes and at each new
// Watch.
type Typing struct {
	RoomID string
	Who    []Typist
}

func (Typing) event() {}

// typist is one kept typist of a room.
type typist struct {
	uid string
	// name is the latest notification's, and heard its number: of two that
	// become one (B6), the later one's name stays.
	name  string
	heard uint64
	until time.Time
}

// typingState is the typists of one connection, and what was sent of them.
type typingState struct {
	// rooms are each room's typists, in the order they started; a room
	// with none has no entry. n is how many there are in all.
	rooms map[string][]*typist
	n     int
	heard uint64
	// sent is the last Typing sent.
	sent Typing
}

// typingDueMsg: a typist's time is up. typingStep, which follows each
// message, drops them.
type typingDueMsg struct{}

// drop drops every typist: the connection's end, or another account (B6).
func (ty *typingState) drop() { ty.rooms, ty.n = nil, 0 }

func (ty *typingState) find(room, uid string) int {
	return slices.IndexFunc(ty.rooms[room], func(t *typist) bool { return t.uid == uid })
}

// remove ends room's typist uid, if kept.
func (ty *typingState) remove(room, uid string) {
	i := ty.find(room, uid)
	if i < 0 {
		return
	}
	ty.n--
	if list := slices.Delete(ty.rooms[room], i, i+1); len(list) > 0 {
		ty.rooms[room] = list
	} else {
		delete(ty.rooms, room)
	}
}

// takesActivity reports whether what an activity notification says of room
// is taken: a room held, and joined on a server with rooms (N182).
func (l *loop) takesActivity(room string) bool {
	if _, held := l.store.Room(room); !held {
		return false
	}
	return !l.server.HasCapability("rooms") || l.store.Joined(room)
}

// takeTyping applies the typing of an activity notification, whose from
// and room_id are set and whose server lists activity (B3, B4). A user's
// earlier user_id counts for their newest one (B6). Yours is never kept,
// nor one that comes before the sign-in is answered, between a change to
// another account and its room list, or from a removed user (N94).
func (l *loop) takeTyping(a *proto.Activity) {
	seconds, ok := a.TypingSeconds() // N190: no number, or below 0, is as none
	if !ok || !l.signedIn() || l.st.unlisted {
		return
	}
	from := a.From.UserID
	uid := l.st.users.newest(from)
	if len(from) > MaxTypistIDBytes || len(uid) > MaxTypistIDBytes {
		return
	}
	if l.st.readsAs(from) || l.st.readsAs(uid) || l.store.RemovedMember(from) || l.store.RemovedMember(uid) || !l.takesActivity(a.RoomID) {
		return
	}
	ty := &l.st.typing
	if seconds == 0 {
		ty.remove(a.RoomID, uid)
		return
	}
	var t *typist
	if i := ty.find(a.RoomID, uid); i >= 0 {
		t = ty.rooms[a.RoomID][i]
	} else {
		if len(ty.rooms[a.RoomID]) >= MaxTypingRoom || ty.n >= MaxTyping {
			return
		}
		t = &typist{uid: uid}
		if ty.rooms == nil {
			ty.rooms = map[string][]*typist{}
		}
		ty.rooms[a.RoomID] = append(ty.rooms[a.RoomID], t)
		ty.n++
	}
	ty.heard++
	// Ident bounds what a hostile name keeps, and the cut what is read of
	// it; the UI draws it that way.
	name := a.FromName()
	name = strings.ToValidUTF8(name[:min(len(name), maxTypistNameBytes)], "")
	t.name, t.heard = sanitize.Ident(name).String(), ty.heard
	d := MaxTypingTime
	if seconds < MaxTypingTime.Seconds() {
		d = time.Duration(seconds * float64(time.Second))
	}
	t.until = time.Now().Add(d)
}

// typingMessage ends the typist a new message is from (B4). N188: new is
// log_id equal to message_id, which an edit, a deletion and a move are not;
// a notice has neither. N189: in the message's own room or thread only.
func (l *loop) typingMessage(m *proto.Message) {
	if l.st.typing.n == 0 || m.From == nil || m.Transient() {
		return
	}
	id, err1 := proto.ParseLogID(m.MessageID)
	lg, err2 := proto.ParseLogID(m.LogID)
	if err1 != nil || err2 != nil || id != lg {
		return
	}
	l.st.typing.remove(m.RoomID, l.st.users.newest(m.From.UserID))
}

// typingStep runs after each message and command of the loop: it drops the
// typists whose time is up and those takeTyping would no longer take, puts
// each under their newest user_id, arms the timer for the next to go, and
// sends the watched room's when they changed. It looks at rooms with
// typists only.
func (l *loop) typingStep() {
	ty := &l.st.typing
	var next time.Time
	if ty.n > 0 {
		now := time.Now()
		activity := l.server.HasCapability("activity")
		ty.n = 0
		for room, list := range ty.rooms {
			kept := list[:0]
			if activity && l.takesActivity(room) {
				kept = l.keptTypists(list, now)
			}
			if len(kept) == 0 {
				delete(ty.rooms, room)
				continue
			}
			ty.rooms[room] = kept
			ty.n += len(kept)
			for _, t := range kept {
				if next.IsZero() || t.until.Before(next) {
					next = t.until
				}
			}
		}
	}
	l.armTyping(next)
	l.s.sendTyping(l.st, l.emit, false)
}

// keptTypists is list, a room's, without those that go (B4, B6): in place,
// and in the same order.
func (l *loop) keptTypists(list []*typist, now time.Time) []*typist {
	kept := list[:0]
	for _, t := range list {
		t.uid = l.st.users.newest(t.uid)
		if !t.until.After(now) || len(t.uid) > MaxTypistIDBytes || l.st.readsAs(t.uid) || l.store.RemovedMember(t.uid) {
			continue
		}
		// At most MaxTypingRoom are looked at: a map for each room, each
		// turn, would cost more.
		if i := slices.IndexFunc(kept, func(k *typist) bool { return k.uid == t.uid }); i >= 0 {
			// Both IDs typed, then were linked: one typist, the earlier
			// place, the later time.
			one := kept[i]
			if t.until.After(one.until) {
				one.until = t.until
			}
			if t.heard > one.heard {
				one.name, one.heard = t.name, t.heard
			}
			continue
		}
		kept = append(kept, t)
	}
	clear(list[len(kept):])
	return kept
}

// armTyping has the timer fire at next, the zero time for never.
func (l *loop) armTyping(next time.Time) {
	if next.Equal(l.typingAt) {
		return
	}
	if l.typingDue != nil {
		l.typingDue.Stop()
		l.typingDue = nil
	}
	l.typingAt = next
	if !next.IsZero() {
		h := handler{ch: l.msgs, done: l.ctx.Done()}
		l.typingDue = time.AfterFunc(time.Until(next), func() { h.post(typingDueMsg{}) })
	}
}

// sendTyping sends the watched room's Typing when it differs from the one
// sent last, or always with force (a new watch). With NoView, or no
// watched room, nothing. A watch not taken yet is left to force.
func (s *Session) sendTyping(st *sessionState, emit func(Event), force bool) {
	room := s.watched()
	if room == "" || s.cfg.NoView {
		return
	}
	ev := Typing{RoomID: room}
	for _, t := range st.typing.rooms[room] {
		name := t.name
		if n, ok := st.users.name(t.uid); ok && !st.users.absent(t.uid) {
			name = n
		}
		ev.Who = append(ev.Who, Typist{UserID: t.uid, Name: name})
	}
	if !force && (room != st.typing.sent.RoomID || slices.Equal(ev.Who, st.typing.sent.Who)) {
		return
	}
	st.typing.sent = ev
	emit(ev)
}
