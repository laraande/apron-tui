package client

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The save write of docs/DESIGN.md §5.4 (slice M3.5a1,
// docs/briefs/M3.5a1.md): an edit, a delete and a move of a message are
// one write, `message` with the message's message_id (§4.4). It is an
// intent: it holds the fields it sets and the log_id of the snapshot it
// was based on, is checked before each write, and is built from the
// message's latest snapshot as held then (step 3), never from its base.

// Errors of a save that is refused when asked for.
var (
	// ErrNoBase is the error of a save whose base is no message of the
	// store (no message_id), or, for an edit or a move, a snapshot whose
	// body does not decode whole: its body would be sent cut down, and the
	// save would remove the rest (§4.4).
	ErrNoBase = errors.New("client: a save needs the message it is based on")
)

// SaveKind is what a save does to a message.
type SaveKind uint8

const (
	// SaveEdit replaces body.text, and optionally body.mentions.
	SaveEdit SaveKind = iota + 1
	// SaveMove sets the room_id.
	SaveMove
	// SaveDelete makes the message a tombstone.
	SaveDelete
)

// SaveInfo is the save of an OutboxEntry (Method proto.MethodMessage, its
// Post zero), as the UI reads it.
type SaveInfo struct {
	Kind SaveKind
	// Message is the message_id.
	Message proto.LogID
	// Text and Mentions are an edit's: Mentions nil leaves the snapshot's
	// as they are, an empty list removes them (B7).
	Text     string
	Mentions []string
	// Room is a move's destination.
	Room string
	// From is the room whose queue it waits in: the room the message was
	// in when the save was made (B2), which the UI routes its row by.
	From string
	// Cleanup marks the deletion of a message left empty by a file's write
	// (DeleteEmptied; slice M4.2a8): the client's own, not asked for by the
	// user. It never shows as failed, and is counted nowhere (B10).
	Cleanup bool
}

// EditMessage adds an edit of base's text, and optionally its mentions
// (nil keeps the snapshot's, an empty list removes them), to the outbox
// and returns its key at once. base is the snapshot the user saw: its
// log_id and text are what "changed meanwhile" is judged against; the
// save is built from the latest snapshot the store holds when it is
// written. It waits behind the unsent posts of the room the message is in
// (B2). A frame over proto.MaxFrameSize is not queued.
func (s *Session) EditMessage(base store.Message, text string, mentions *[]string) (uint64, error) {
	return s.editMessage(base, text, mentions, false)
}

// editMessage is EditMessage; joins is EditMessageJoining.
func (s *Session) editMessage(base store.Message, text string, mentions *[]string, joins bool) (uint64, error) {
	if text == "" {
		return 0, ErrEmptyPost
	}
	w, err := newSave(SaveEdit, base)
	if err != nil {
		return 0, err
	}
	w.text = text
	if mentions != nil {
		w.mentions = slices.Clone(*mentions)
		if w.mentions == nil {
			w.mentions = []string{}
		}
	}
	if _, err := proto.EncodeRequest(proto.NewRequestID(), w.method(), w.build(nil)); err != nil {
		return 0, err
	}
	return s.addWith(&entry{reqID: proto.NewRequestID()}, func(ob *outbox, e *entry) {
		ob.keep(w.id) // M4.2a8, B9
		// An earlier edit of the message still in the outbox and not
		// failed may make a newer snapshot: its text is no change for this
		// one (found by the code review). A failed one makes none, and the
		// base's own text stays no change (the re-check of the fixes).
		for _, q := range ob.entries {
			if p, ok := q.save(); ok && q.state != Failed && p.kind == SaveEdit && p.id == w.id {
				w.ownTexts = append(w.ownTexts, p.text)
			}
		}
		e.w = w
		e.joining, e.joinDue = joins, joins
	}), nil
}

// MoveMessage adds a move of base to room (the destination), as
// EditMessage does an edit; it waits in the queue of base's room.
func (s *Session) MoveMessage(base store.Message, room string) (uint64, error) {
	if !proto.ValidOpaqueID(room) {
		return 0, ErrBadRoomID
	}
	w, err := newSave(SaveMove, base)
	if err != nil {
		return 0, err
	}
	w.dest = room
	return s.enqueueMeasured(w)
}

// DeleteMessage adds a delete of base, as EditMessage does an edit.
func (s *Session) DeleteMessage(base store.Message) (uint64, error) {
	return s.deleteMessage(base, false)
}

// deleteMessage is DeleteMessage; joins is DeleteMessageJoining.
func (s *Session) deleteMessage(base store.Message, joins bool) (uint64, error) {
	w, err := newSave(SaveDelete, base)
	if err != nil {
		return 0, err
	}
	s.ob.mu.Lock()
	s.ob.keep(w.id) // M4.2a8, B9
	s.ob.mu.Unlock()
	if !joins {
		return s.enqueueMeasured(w)
	}
	if _, err := proto.EncodeRequest(proto.NewRequestID(), w.method(), w.build(nil)); err != nil {
		return 0, err
	}
	return s.addWith(&entry{w: w, reqID: proto.NewRequestID()}, func(_ *outbox, e *entry) {
		e.joining, e.joinDue = true, true
	}), nil
}

func newSave(kind SaveKind, base store.Message) (saveWrite, error) {
	if base.ID <= 0 || base.Log <= 0 {
		return saveWrite{}, ErrNoBase
	}
	snap, ok := readSnap(base.Raw)
	if !ok && kind != SaveDelete {
		return saveWrite{}, ErrNoBase
	}
	return saveWrite{kind: kind, id: base.ID, baseLog: base.Log, baseText: snap.text(), room: base.RoomID, baseMsg: base}, nil
}

// saveWrite is a save as an outbox write that sets state.
type saveWrite struct {
	kind     SaveKind
	id       proto.LogID
	baseLog  proto.LogID
	baseText string
	// ownTexts are the texts of the user's earlier edits of the message
	// that waited when this edit was made, and of one a retry sent again
	// after it was made (RetrySend): a newer snapshot with one of them is no
	// change meanwhile.
	ownTexts []string
	// room is the queue: the room the message was in when the save was
	// made.
	room string
	// text, mentions and dest are what an edit and a move set.
	text     string
	mentions []string // nil: keep the snapshot's; non-nil empty: remove them
	dest     string
	// baseMsg is the base snapshot, which only enqueueMeasured's build with
	// a nil state reads, to measure the frame.
	baseMsg store.Message
	// cleanup marks a deletion of a message left empty (DeleteEmptied);
	// nil for one the user asked for.
	cleanup *cleanup
}

type saveParams struct {
	MessageID string      `json:"message_id"`
	RoomID    string      `json:"room_id,omitzero"`
	Body      *proto.Body `json:"body,omitzero"`
	ReplyTo   *msgRef     `json:"reply_to,omitzero"`
	Deleted   bool        `json:"deleted,omitzero"`
}

func (saveWrite) method() string  { return proto.MethodMessage }
func (w saveWrite) queue() string { return w.room }
func (saveWrite) creates() bool   { return false }

// joinsFirst: an edit and a deletion join first, a move does not (M3.10k2),
// nor does a cleanup, which never joins (M4.2a8, B8).
func (w saveWrite) joinsFirst() bool { return w.kind != SaveMove && w.cleanup == nil }

// failEnd: a move and a deletion are actions, an edit keeps its text; a
// cleanup never stays failed anyway (dropCleanups).
func (w saveWrite) failEnd() failEnd {
	switch {
	case w.cleanup != nil:
		return failHolds
	case w.kind == SaveEdit:
		return failFrees
	}
	return failDrops
}

func (w saveWrite) joinFailed(done *JoinFailed) joinEnd {
	done.Edit = done.Edit || w.kind == SaveEdit
	done.Delete = done.Delete || w.kind == SaveDelete
	return joinFails
}

// snap is what a save reads of a snapshot: the client fields (§4.13),
// never ext, and no other top-level member (B8, N172).
type snap struct {
	Body *proto.Body `json:"body"`
}

// readSnap is raw's client fields; false when raw does not decode whole,
// whose body json/v2 has filled only up to the bad member, or when its body
// does not encode again: an embed or an unknown member kept as raw bytes
// with invalid UTF-8 or a lone surrogate escape, which decoding allows (N29)
// and no request may hold. No save is built from either but a delete, which
// sends no body (found by the second code review).
func readSnap(raw jsontext.Value) (snap, bool) {
	var s snap
	if err := proto.Unmarshal(raw, &s); err != nil {
		return snap{}, false
	}
	if s.Body != nil {
		if _, err := json.Marshal(s.Body); err != nil {
			return snap{}, false
		}
	}
	return s, true
}

func (s snap) text() string {
	if s.Body == nil {
		return ""
	}
	t, _ := s.Body.Text.Get()
	return t
}

func (s snap) mentions() []string {
	if s.Body == nil {
		return nil
	}
	m, _ := s.Body.Mentions.Get()
	return m
}

// build is the params from the latest snapshot (step 3): its room_id (a
// move's: the destination's), its body whole with the members this
// client does not know (an edit's text replaced), embeds as they are, and
// a bare reply_to; a delete sends neither body nor anything else (B8).
// With a nil state it reads the base, to measure the frame.
func (w saveWrite) build(st *sessionState) any {
	m := w.baseMsg
	if st != nil {
		if latest, ok := st.store.Message(w.id); ok {
			m = latest
		}
	}
	p := saveParams{MessageID: w.id.String(), RoomID: m.RoomID}
	if m.ReplyTo > 0 {
		p.ReplyTo = &msgRef{m.ReplyTo.String()}
	}
	switch w.kind {
	case SaveDelete:
		p.Deleted = true
		return p
	case SaveMove:
		p.RoomID = w.dest
	}
	if s, _ := readSnap(m.Raw); s.Body != nil {
		body := s.Body
		b := *body
		if w.kind == SaveEdit {
			b.Text = proto.Some(w.text)
			if w.mentions != nil {
				b.Mentions = proto.Opt[[]string]{}
				if len(w.mentions) > 0 {
					b.Mentions = proto.Some(slices.Clone(w.mentions))
				}
			}
		}
		p.Body = &b
	} else if w.kind == SaveEdit {
		p.Body = &proto.Body{Text: proto.Some(w.text)}
		if len(w.mentions) > 0 {
			p.Body.Mentions = proto.Some(slices.Clone(w.mentions))
		}
	}
	return p
}

// check is steps 1 and 2 of §5.4 against the latest snapshot held (B3,
// B4, B5; N142: an exact comparison).
func (w saveWrite) check(st *sessionState) verdict {
	m, ok := st.store.Message(w.id)
	if !ok {
		return unavailable
	}
	if w.applied(m) {
		return holds
	}
	// M4.2a8, B7: a cleanup leaves a message alone that is no longer empty.
	if c := w.cleanup; c != nil && !readSight(m.Raw, c.embed).due(c.started) {
		return holds
	}
	switch w.kind {
	case SaveDelete:
		return sendIt // never changed meanwhile: the newest action wins
	case SaveMove:
		if m.Deleted {
			return changed // N171
		}
		if _, ok := readSnap(m.Raw); !ok {
			return unavailable // its body would be sent cut down
		}
		return sendIt
	}
	if m.Deleted {
		return changed // N171: a save never brings a deleted message back
	}
	s, ok := readSnap(m.Raw)
	if !ok {
		return unavailable // its body would be sent cut down
	}
	if s.text() == w.text && (w.mentions == nil || slices.Equal(s.mentions(), w.mentions)) {
		return holds
	}
	// A snapshot with this edit's own text is never a change meanwhile: the
	// edit applied, with its mentions as the server rewrote them (N142;
	// found by the second code review). It is sent again.
	if m.Log > w.baseLog && s.text() != w.baseText && s.text() != w.text && !slices.Contains(w.ownTexts, s.text()) {
		return changed
	}
	return sendIt
}

// latest is the log_id of the latest snapshot of the message st holds; 0
// when it holds none.
func (w saveWrite) latest(st *sessionState) proto.LogID {
	if m, ok := st.store.Message(w.id); ok {
		return m.Log
	}
	return 0
}

// stateRoom is the room of the latest snapshot held: another connection may
// have moved the message out of the queue's room, and an edit made after
// that is logged only where it is now (fix-moved-save-room-check). "" for a
// move or a delete that the snapshot shows applied, the client's own or
// another's: nothing is left to write, so it waits for no second room.
func (w saveWrite) stateRoom(st *sessionState) string {
	m, _ := st.store.Message(w.id)
	if w.applied(m) {
		return ""
	}
	return m.RoomID
}

// applied reports a move or a delete that m, the snapshot held, shows done;
// false for an edit, whose text check compares.
func (w saveWrite) applied(m store.Message) bool {
	switch w.kind {
	case SaveDelete:
		return m.Deleted
	case SaveMove:
		return !m.Deleted && m.RoomID == w.dest
	}
	return false
}

// resent (a retry of a failed entry): adds the text of e, when it is an edit
// that the retry sends again, to the ownTexts of each edit of the same message
// made after it: applied ahead of them, its snapshot is no change meanwhile
// for them (found by the second code review). ob.mu held.
func (w saveWrite) resent(ob *outbox, e *entry) {
	if w.kind != SaveEdit {
		return
	}
	for _, r := range ob.entries {
		p, ok := r.save()
		if !ok || r.key <= e.key || p.kind != SaveEdit || p.id != w.id || slices.Contains(p.ownTexts, w.text) {
			continue
		}
		p.ownTexts = append(slices.Clone(p.ownTexts), w.text)
		r.w = p
	}
}

// save is e's save; false for any other entry.
func (e *entry) save() (saveWrite, bool) {
	w, ok := e.w.(saveWrite)
	return w, ok
}

// view fills the Save of an OutboxEntry for e's save.
func (w saveWrite) view(v *OutboxEntry) {
	v.Save = &SaveInfo{Kind: w.kind, Message: w.id, Text: w.text, Mentions: slices.Clone(w.mentions), Room: w.dest, From: w.room, Cleanup: w.cleanup != nil}
}

// capability: B6, as N146's.
func (saveWrite) capability() string { return "edit" }

// byRuns: a save's maybe, on changed, follows the writes that ran, not
// whether it was written (retry_after answers did not run, N113).
func (saveWrite) byRuns() bool { return true }

// lost is a save that lacks the edit capability (B6): never written to a
// connection without it, and failed as an entry, written before or not.
// Unless step 1 finds it done, which reads only the store (found by the code
// review); never when the recovery of its queue's room or of the room it
// waits for (stateRoom) failed, where the store is from before the drop
// (N143; found by the second code review).
func (w saveWrite) lost(l *loop, e *entry) outcome {
	if !l.behindDrop(e) && w.check(l.st) == holds {
		return outcome{kind: outDone}
	}
	return outcome{kind: outFail, cause: NoEdit, maybe: e.ran()}
}
