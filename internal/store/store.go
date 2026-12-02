package store

import (
	"encoding/json/jsontext"
	"log/slog"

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
}

// Store holds the records of one server (docs/DESIGN.md §4.1).
type Store struct {
	cfg   Config
	log   *slog.Logger
	rooms map[string]*room
	msgs  map[LogID]*Message
	homed map[string]map[LogID]*Message // room_id -> messages homed there
	reax  map[LogID]*reactionState      // message_id -> reaction sets
	// gone is, per message that Trim dropped above its room's floor, its
	// winning snapshot's log_id and room. An older snapshot that would home
	// it in another room is ignored, so a stale page of a room it moved out
	// of cannot bring back a ghost (see Trim).
	gone map[LogID]trimmed
}

// New returns an empty store.
func New(cfg Config) *Store {
	l := cfg.Logger
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	return &Store{
		cfg:   cfg,
		log:   l,
		rooms: map[string]*room{},
		msgs:  map[LogID]*Message{},
		homed: map[string]map[LogID]*Message{},
		reax:  map[LogID]*reactionState{},
		gone:  map[LogID]trimmed{},
	}
}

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
	// Raw is the snapshot exactly as received, unknown keys included, so a
	// save can send back every client field (docs/DESIGN.md §4.2). Never
	// modified.
	Raw jsontext.Value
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
		s.drop("message", "invalid message_id or log_id") // §2.2: log_id >= message_id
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
	r.seeLog(lg)
	if r.floor != 0 && lg < r.floor {
		return changed // below the floor: discarded history (N5)
	}
	if g, ok := s.gone[id]; ok {
		if lg < g.log && h.RoomID != g.room {
			return changed
		}
		if lg >= g.log {
			delete(s.gone, id)
		}
	}
	m := &Message{ID: id, Log: lg, RoomID: h.RoomID, Deleted: isTrue(h.Deleted), Delivered: delivered, Raw: raw}
	old := s.msgs[id]
	if old != nil && !wins(m.Log, m.Deleted, old.Log, old.Deleted) {
		if delivered && !old.Delivered {
			old.Delivered = true
			return true
		}
		return changed
	}
	if old != nil {
		m.Delivered = m.Delivered || old.Delivered
		delete(s.homed[old.RoomID], id) // a move leaves the source room (§4.4)
	}
	s.msgs[id] = m
	hm := s.homed[m.RoomID]
	if hm == nil {
		hm = map[LogID]*Message{}
		s.homed[m.RoomID] = hm
	}
	hm[id] = m
	return true
}

// wins is the replay rule (§2.3): a greater log_id replaces; at an equal one
// a tombstone replaces a non-tombstone (§4.4 redaction).
func wins(newLog LogID, newDel bool, oldLog LogID, oldDel bool) bool {
	return newLog > oldLog || (newLog == oldLog && newDel && !oldDel)
}

// Message returns the winning snapshot of a message.
func (s *Store) Message(id LogID) (Message, bool) {
	m := s.msgs[id]
	if m == nil {
		return Message{}, false
	}
	return *m, true
}

func (s *Store) drop(kind, reason string) {
	s.log.Warn("store: record dropped", "kind", kind, "reason", reason)
}

func isTrue(v jsontext.Value) bool { return string(v) == "true" }

// hasMember reports whether the object v has the member name with a non-null value.
func hasMember(v jsontext.Value, name string) bool {
	var m map[string]jsontext.Value
	if proto.Unmarshal(v, &m) != nil {
		return false
	}
	x, ok := m[name]
	return ok && x.Kind() != 'n'
}
