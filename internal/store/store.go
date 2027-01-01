package store

import (
	"cmp"
	"encoding/json/jsontext"
	"hash/maphash"
	"log/slog"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// LogID is a parsed log_id or message_id; 0 means "none".
type LogID = proto.LogID

// maxReplyDepth bounds how deep embedded reply_to snapshots are installed.
// §3.5.4 says embedded snapshots carry a bare reply_to, so 1 suffices; a
// little slack tolerates a server that nests one more.
const maxReplyDepth = 4

// Config configures a Store.
type Config struct {
	// History is true when the server has capability history. A room record
	// without log_id then breaks a MUST of §4.3.3 and is logged (N2).
	History bool
	// Logger receives dropped records and server errors. Nil discards. Log
	// lines never hold record contents, only kinds and reasons.
	Logger *slog.Logger
	// Limits bound the store's memory (docs/DESIGN.md §4.6); zero fields
	// take the defaults.
	Limits Limits
}

// Store holds the records of one server (docs/DESIGN.md §4.1).
type Store struct {
	cfg   Config
	log   *slog.Logger
	rooms map[string]*room
	msgs  map[LogID]*Message
	homed map[string]map[LogID]*Message // room_id -> messages homed there
	// senders is, per room, the users of the messages homed there, kept as
	// they apply and drop (Senders).
	senders map[string]*senderSet
	reax    map[LogID]*reactionState // message_id -> reaction sets
	// gone is, per moved message that Trim or a floor dropped, the log_id
	// and room of its newest known snapshot. An older snapshot that would
	// home it in another room is ignored, so a stale page of a room it moved
	// out of cannot bring back a ghost (see Trim). An entry goes when a
	// snapshot at or above it arrives. Limits.Moved bounds it (evictMoved).
	gone map[LogID]trimmed
	// serverFloor is the effective lower bound of the server's log, from a
	// history page without room_id (§4.3.3); every room's floor is at least it.
	serverFloor LogID
	raised      map[string]bool // rooms whose floor rose since FloorsRaised

	lim   Limits
	bytes int64           // accounted size of everything above (docs/DESIGN.md §4.6)
	grown map[string]bool // rooms that gained a message since Evict
	view  viewState
	clock uint64 // SetView calls, for least recently viewed
	stuck int64  // bytes when the last eviction pass ended still over; 0: not stuck
	// roomsStuck is len(rooms) when the last pass could not get under
	// Limits.Rooms; 0: not stuck.
	roomsStuck int
	seed       maphash.Seed
	// removed holds the user_ids of accounts the server removed
	// (ForgetUser): their records are ignored from then on. At most
	// maxRemoved; not counted in bytes, but in removedBytes.
	removed map[string]bool
	// removedOlds holds their earlier user_ids, whose memberships and
	// places in member lists alone are ignored (N74). At most maxRemoved.
	removedOlds map[string]bool
	// removedBytes is the bytes of the user_ids in both, at most
	// maxRemovedBytes.
	removedBytes int
	// changed holds, per room, the messages that changed since
	// TakeChanged (unread.go); unreadWork counts what the unread counts
	// looked at.
	changed    map[string]map[LogID]bool
	unreadWork int
}

// New returns an empty store.
func New(cfg Config) *Store {
	l := cfg.Logger
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	return &Store{
		cfg:     cfg,
		log:     l,
		rooms:   map[string]*room{},
		msgs:    map[LogID]*Message{},
		homed:   map[string]map[LogID]*Message{},
		senders: map[string]*senderSet{},
		reax:    map[LogID]*reactionState{},
		gone:    map[LogID]trimmed{},
		raised:  map[string]bool{},
		lim:     cfg.Limits.WithDefaults(),
		grown:   map[string]bool{},
		seed:    maphash.MakeSeed(),
	}
}

// SetHistory records whether the server has capability history now: a
// later server frame may add or remove it (docs/DESIGN.md §5.6, N19).
func (s *Store) SetHistory(on bool) { s.cfg.History = on }

// Message is the winning snapshot of one message (§2.3).
type Message struct {
	ID      LogID  // message_id
	Log     LogID  // log_id of the winning snapshot
	RoomID  string // room_id of the winning snapshot; "" is the default room (§3.5)
	Deleted bool   // a tombstone (§4.4)
	// Delivered is true once the message arrived as a record of its own (a
	// message notification or a history record), not only embedded in a
	// reply_to. Only a delivered message is a row of a pane (N25); a
	// snapshot that arrived only embedded is what a reply quote shows.
	Delivered bool
	// Live is the era in which the winning snapshot last came as a message
	// notification (MarkLive); 0 for none.
	Live uint64
	// Moved is true once the message was seen in two rooms, or a snapshot
	// carried prev_room_id (§4.4 move). Trim remembers only moved messages.
	Moved bool
	// ReplyTo is the message_id that reply_to names (§3.5.4); 0 for a
	// message that is not a reply, or one whose reply_to names no valid id.
	ReplyTo LogID
	// From is the snapshot's from.user_id; "" when it names none.
	From string
	// Raw is the snapshot exactly as received, unknown keys included, so a
	// save can send back every client field (docs/DESIGN.md §4.2). Never
	// modified.
	Raw jsontext.Value

	// mentioned is body.mentions, once mentionsRead (unread.go).
	mentioned    []string
	mentionsRead bool
}

type trimmed struct {
	log  LogID
	room string
}

// msgHead holds the members of a snapshot that the replay rule reads.
type msgHead struct {
	MessageID string         `json:"message_id"`
	LogID     string         `json:"log_id"`
	RoomID    string         `json:"room_id"`
	Deleted   jsontext.Value `json:"deleted"`
	ReplyTo   jsontext.Value `json:"reply_to"`
	PrevRoom  string         `json:"prev_room_id"`
	From      struct {
		UserID string `json:"user_id"`
		// Raw: a name that is no string must not drop the message.
		Name jsontext.Value `json:"name"`
	} `json:"from"`
}

// ApplyMessage applies a message snapshot: the params of a message
// notification, or an element of a history result's messages (§3.5.3). Both
// are delivered records. An embedded reply_to snapshot (one with a log_id)
// installs too, by the same rule, but is not delivered (§3.5.4, N25). A
// transient notice (no message_id) installs nothing and returns false: the
// caller shows it (§3.5.3, A.1).
//
// changed reports whether anything that is shown can differ: the snapshot
// won, or a known message became delivered. Side effects (unread counts,
// notifications) fire only on changed, which makes duplicates harmless.
func (s *Store) ApplyMessage(raw jsontext.Value) (changed bool) {
	return s.applyMessage(raw, true, 0)
}

func (s *Store) applyMessage(raw jsontext.Value, delivered bool, depth int) bool {
	var h msgHead
	if raw.Kind() != '{' || proto.Unmarshal(raw, &h) != nil {
		s.drop("message", "not an object")
		return false
	}
	if h.MessageID == "" {
		return false // transient notice (§3.5.3)
	}
	id, err1 := proto.ParseLogID(h.MessageID)
	lg, err2 := proto.ParseLogID(h.LogID)
	if err1 != nil || err2 != nil || lg < id {
		// N32: §2.2 makes log_id >= message_id; Trim relies on it.
		s.drop("message", "invalid message_id or log_id")
		return false
	}
	if h.RoomID != "" && !proto.ValidOpaqueID(h.RoomID) {
		s.drop("message", "invalid room_id")
		return false
	}
	changed := false
	// §3.5.4: an embedded snapshot installs like any other; a bare
	// reference ({message_id} only) installs nothing.
	if len(h.ReplyTo) > 0 && h.ReplyTo.Kind() == '{' && depth < maxReplyDepth && hasMember(h.ReplyTo, "log_id") {
		changed = s.applyMessage(h.ReplyTo, false, depth+1)
	}
	r := s.room(h.RoomID)
	see := (*room).reach
	if !delivered {
		see = (*room).seeLog // F1: an embedded reply_to snapshot was not delivered to its room
	}
	see(r, lg)
	if h.PrevRoom != "" && proto.ValidOpaqueID(h.PrevRoom) {
		see(s.room(h.PrevRoom), lg) // a move is in both logs (§4.3.1, docs/DESIGN.md §6.3)
	}
	if s.removed[h.From.UserID] {
		// N74: the account was removed with its records; a page or
		// notification sent before the removal brings none back. Its
		// position still counts (§6.6).
		return changed
	}
	// N5: a delivered record below its room's floor is discarded history.
	// N34: an embedded snapshot is not: it is what a reply quote shows.
	if delivered && r.floor != 0 && lg < r.floor {
		s.belowFloor(id, lg, h.RoomID, h.PrevRoom != "")
		return changed
	}
	moved := h.PrevRoom != ""
	if g, ok := s.gone[id]; ok {
		if lg < g.log && h.RoomID != g.room {
			return changed
		}
		if lg >= g.log {
			s.forget(id)
		}
		moved = true // only moved messages are remembered
	}
	m := &Message{ID: id, Log: lg, RoomID: h.RoomID, Deleted: isTrue(h.Deleted), Delivered: delivered, Moved: moved, ReplyTo: replyTarget(h.ReplyTo), From: h.From.UserID, Raw: raw}
	old := s.msgs[id]
	if old != nil && (old.RoomID != m.RoomID || m.Moved || old.Moved) {
		old.Moved, m.Moved = true, true // sticky
	}
	if old != nil && !wins(m.Log, m.Deleted, old.Log, old.Deleted) {
		if delivered && !old.Delivered {
			old.Delivered = true
			s.touch(old.RoomID, id)
			return true
		}
		return changed
	}
	// Counted before the old snapshot goes, so that the sender's set and
	// the name it keeps outlive a replacement of their only message.
	s.addSender(m.RoomID, m.From, nameString(h.From.Name), id, lg)
	if old != nil {
		m.Delivered = m.Delivered || old.Delivered
		s.unhome(old.RoomID, id) // a move leaves the source room (§4.4)
		s.bytes -= msgSize(old)
		s.touch(old.RoomID, id)
	}
	s.msgs[id] = m
	s.bytes += msgSize(m)
	hm := s.homed[m.RoomID]
	if hm == nil {
		hm = map[LogID]*Message{}
		s.homed[m.RoomID] = hm
	}
	if hm[id] == nil {
		s.grown[m.RoomID] = true
	}
	hm[id] = m
	s.touch(m.RoomID, id)
	return true
}

// belowFloor handles a delivered snapshot below its room's floor. Its
// content is discarded (N5), but it still takes part in the replay rule
// (§2.3): a stored older snapshot is superseded, so it goes. When that one
// was homed in another room, or the snapshot is a move (a move into a room
// whose history is gone), the message is remembered as trimmed, so the room
// it left cannot show it as a ghost (see Trim).
func (s *Store) belowFloor(id, lg LogID, room string, move bool) {
	old := s.msgs[id]
	if old != nil && old.Log >= lg {
		old.Moved = old.Moved || move || old.RoomID != room
		return
	}
	if old != nil {
		s.unhome(old.RoomID, id)
		delete(s.msgs, id)
		s.bytes -= msgSize(old)
		s.touch(old.RoomID, id)
		move = move || old.RoomID != room || old.Moved
	}
	if move {
		s.remember(id, trimmed{lg, room})
	}
}

// remember records a trimmed state of a moved message, keeping the newest.
func (s *Store) remember(id LogID, t trimmed) {
	g, ok := s.gone[id]
	if ok && t.log <= g.log {
		return
	}
	if ok {
		s.bytes -= movedSize(g)
	}
	s.gone[id] = t
	s.bytes += movedSize(t)
}

// forget drops a remembered moved message.
func (s *Store) forget(id LogID) {
	if g, ok := s.gone[id]; ok {
		delete(s.gone, id)
		s.bytes -= movedSize(g)
	}
}

func movedSize(t trimmed) int64 { return movedCost + int64(len(t.room)) }

// wins is the replay rule (§2.3): a greater log_id replaces; at an equal one
// a tombstone replaces a non-tombstone (§4.4 redaction).
func wins(newLog LogID, newDel bool, oldLog LogID, oldDel bool) bool {
	return newLog > oldLog || (newLog == oldLog && newDel && !oldDel)
}

// MarkLive notes that the snapshot lg of message id came as a message
// notification in era, a number of the caller's that grows when what came
// before no longer counts as live. It does nothing where the store holds
// another snapshot, or none: an older or a newer one says nothing of this.
func (s *Store) MarkLive(id, lg LogID, era uint64) {
	if m := s.msgs[id]; m != nil && m.Log == lg {
		m.Live = era
	}
}

// Message returns the winning snapshot of a message.
func (s *Store) Message(id LogID) (Message, bool) {
	m := s.msgs[id]
	if m == nil {
		return Message{}, false
	}
	return *m, true
}

// Homed returns the messages whose winning snapshot is homed in the room,
// delivered or only embedded, in message_id order: the fixtures' room
// projection (wire README, "Room projection"). View gives the pane's rows.
func (s *Store) Homed(roomID string) []Message {
	out := make([]Message, 0, len(s.homed[roomID]))
	for _, m := range s.homed[roomID] {
		out = append(out, *m)
	}
	slices.SortFunc(out, func(a, b Message) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (s *Store) drop(kind, reason string) {
	s.log.Warn("store: record dropped", "kind", kind, "reason", reason)
}

func isTrue(v jsontext.Value) bool { return string(v) == "true" }

// nameString is v's string, "" when it is none.
func nameString(v jsontext.Value) string {
	var s string
	if len(v) == 0 || v.Kind() != '"' || proto.Unmarshal(v, &s) != nil {
		return ""
	}
	return s
}

// replyTarget is the message_id a reply_to object names (§3.5.4), bare or
// a snapshot; 0 when there is none or it is not valid.
func replyTarget(v jsontext.Value) LogID {
	if len(v) == 0 || v.Kind() != '{' {
		return 0
	}
	var r struct {
		MessageID string `json:"message_id"`
	}
	if proto.Unmarshal(v, &r) != nil {
		return 0
	}
	id, err := proto.ParseLogID(r.MessageID)
	if err != nil {
		return 0
	}
	return id
}

// hasMember reports whether the object v has the member name with a non-null value.
func hasMember(v jsontext.Value, name string) bool {
	var m map[string]jsontext.Value
	if proto.Unmarshal(v, &m) != nil {
		return false
	}
	x, ok := m[name]
	return ok && x.Kind() != 'n'
}
