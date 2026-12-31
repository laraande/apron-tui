package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The reaction write of docs/DESIGN.md §5.4 (slice M3.6a1,
// docs/briefs/M3.6a1.md): `reactions {message_id, emojis}`, where emojis is
// the user's complete new set on the message (§4.7). It is an intent, a
// list of adds and removes: checked before each write (step 1, "holds"),
// and applied to the user's set as held when it is written (step 3), so a
// reaction queued offline lands on the current set (P-M2). It has no step
// 2: it never fails `changed meanwhile` (B3), but for a deleted message
// (B5). It is one write in this file: the steps and the replies know it
// only through the interfaces of outbox.go.

// ErrNoReaction is the error of a reaction with no message, or with
// nothing to add or remove.
var ErrNoReaction = errors.New("client: a reaction needs a message and an emoji to add or remove")

// ReactInfo is the reaction of an OutboxEntry (Method proto.MethodReactions),
// as the UI reads it.
type ReactInfo struct {
	// Message is the message_id.
	Message proto.LogID
	// Adds and Removes are the intent, the emojis in the form given.
	Adds, Removes []string
	// Room is the room whose queue it waits in; "" for none.
	Room string
}

// React adds a reaction to the outbox and returns its key at once: adds
// are put into the user's set on the message, removes taken out of it; the
// request carries the whole set as held when it is written (B1, B3). room
// is the room of the message (or of my set's record), whose unsent posts it
// waits behind; "" when the caller knows none: then it waits in the queue
// of no room, shared with every write that names no room (a server without
// rooms), and is written at once when nothing is ahead of it there (B6). A
// frame over proto.MaxFrameSize is not queued.
func (s *Session) React(message proto.LogID, room string, adds, removes []string) (uint64, error) {
	return s.react(message, room, adds, removes, false)
}

func (s *Session) react(message proto.LogID, room string, adds, removes []string, joins bool) (uint64, error) {
	if room != "" && !proto.ValidOpaqueID(room) {
		return 0, ErrBadRoomID
	}
	w := newReactWrite(message, room, adds, removes)
	if message <= 0 || len(w.adds)+len(w.removes) == 0 {
		return 0, ErrNoReaction
	}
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

// newReactWrite is the intent of adds and removes: without an emoji whose
// key is empty, which the store never keeps, and without a remove of an
// emoji also added, which the add wins (apply), so the intent can hold (B2).
func newReactWrite(message proto.LogID, room string, adds, removes []string) reactWrite {
	w := reactWrite{msg: message, room: room, adds: nonEmpty(adds)}
	added := emojiKeys(w.adds)
	for _, e := range nonEmpty(removes) {
		if !added[emojiKey(e)] {
			w.removes = append(w.removes, e)
		}
	}
	return w
}

// nonEmpty is a copy of emojis without those whose key is empty.
func nonEmpty(emojis []string) []string {
	out := make([]string, 0, len(emojis))
	for _, e := range emojis {
		if emojiKey(e) != "" {
			out = append(out, e)
		}
	}
	return out
}

// reactWrite is a reaction as an outbox write that sets state.
type reactWrite struct {
	msg           proto.LogID
	room          string
	adds, removes []string
}

type reactParams struct {
	MessageID string   `json:"message_id"`
	Emojis    []string `json:"emojis"`
}

// mine is, for one message, the sets my reactions wrote and got their
// result for that no record of my set has shown yet, oldest first (B7;
// N178). seen is the log_id of the store's record of my set when the
// list last looked at it: a record since is one the list has not seen.
// It lasts as long as the connection (endConnection).
type mine struct {
	user string
	seen proto.LogID
	sets [][]string
}

func (reactWrite) method() string   { return proto.MethodReactions }
func (w reactWrite) queue() string  { return w.room }
func (reactWrite) creates() bool    { return false }
func (reactWrite) joinsFirst() bool { return true }

// failEnd: a reaction is an action (F1).
func (reactWrite) failEnd() failEnd { return failDrops }

func (reactWrite) joinFailed(done *JoinFailed) joinEnd {
	done.Reactions++
	return joinFails
}

// mySet is the user's set on msg as the reactions here see it (B7):
// the newest set in the list of sets my reactions wrote and got their
// result for, else the store's. N178: spec 4.7 does not say whether the
// broadcast comes before the result, and a server may log nothing for a
// request that changes nothing, so a result alone does not change the
// store. A set the store does not hold whole (N37) clears the list: it
// fails SetCut as the store's would.
func (st *sessionState) mySet(msg proto.LogID) setView {
	cur, m := st.foldMine(msg)
	held := setView{emojis: cur.Emojis, complete: cur.Complete, log: cur.Log, room: cur.Room}
	if m == nil || len(m.sets) == 0 {
		return held
	}
	return setView{emojis: slices.Clone(m.sets[len(m.sets)-1]), complete: true, log: cur.Log, room: cur.Room}
}

// behind reports that my set on msg, as mySet just gave it, may be behind
// (store.SetBehind; room is the room of a message the store does not hold,
// "" for none). One of the list is my current set, and is not.
func (st *sessionState) behind(msg proto.LogID, room string) bool {
	if m := st.reactSent[msg]; m != nil && len(m.sets) > 0 {
		return false // N178
	}
	return st.store.SetBehind(msg, st.userID, room)
}

// foldMine looks at the store's record of my set on msg against the list
// (B7; N178), and returns that set and the list left, nil for none. It
// runs as each reactions record is applied on the live, buffer-flush and
// start-up paths (applyReactions), so each of those is looked at in turn;
// and at a pick or a build of the room's view (mySet). The records a
// recovery or history page brings (ApplyHistoryWith) are looked at only
// then, and only the newest of them:
// when a page brings my echoes and then another client's change of my set
// equal to an older set in the list, the newer sets stay in the list, and
// the pick undoes that change (N178, Cost). A record of my set since the
// list last looked takes the sets up to the one it equals out of the
// list, as their echo; one equal to none came from another client of
// mine: the list is cleared, the store's set wins.
func (st *sessionState) foldMine(msg proto.LogID) (store.UserSet, *mine) {
	cur := st.store.UserSet(msg, st.userID)
	m := st.reactSent[msg]
	if m == nil {
		return cur, nil
	}
	if m.user != st.userID || !cur.Complete {
		delete(st.reactSent, msg)
		return cur, nil
	}
	if cur.Log != m.seen {
		// N178: a record since: my echo, or another client's set.
		m.seen = cur.Log
		if i := slices.IndexFunc(m.sets, func(set []string) bool { return sameSet(set, cur.Emojis) }); i >= 0 {
			m.sets = m.sets[i+1:] // my echo, and the sets before it
		} else {
			m.sets = nil // another client's: the store's wins
		}
	}
	return cur, m
}

// applyReactions applies a reactions record, live, from a recovery's
// buffer or from the start-up page, to the store and looks at my set on
// its message against the list of my sets (foldMine): each such record in
// turn, so none of their echoes is skipped (B7; N178). A recovery or
// history page's records skip it (ApplyHistoryWith; N178, Cost).
func (l *loop) applyReactions(raw jsontext.Value) {
	l.store.ApplyReactions(raw)
	if len(l.st.reactSent) == 0 {
		return
	}
	var rec struct {
		MessageID string `json:"message_id"`
	}
	if proto.Unmarshal(raw, &rec) != nil {
		return
	}
	if mid, err := proto.ParseLogID(rec.MessageID); err == nil {
		l.st.foldMine(mid)
	}
}

// sameSet reports two sets with the same emojis in the same order,
// compared without U+FE0F (§4.7).
func sameSet(a, b []string) bool {
	return slices.EqualFunc(a, b, func(x, y string) bool { return emojiKey(x) == emojiKey(y) })
}

// setView is a set as mySet gives it.
type setView struct {
	emojis   []string
	complete bool
	log      proto.LogID
	room     string
}

func emojiKeys(emojis []string) map[string]bool {
	m := make(map[string]bool, len(emojis))
	for _, e := range emojis {
		m[emojiKey(e)] = true
	}
	return m
}

func emojiKey(e string) string { return store.EmojiKey(e) }

// apply is cur with the removes taken out and the adds put at the end, in
// the form given, none twice (B1). Compared without U+FE0F (§4.7).
func (w reactWrite) apply(cur []string) []string {
	rm := emojiKeys(w.removes)
	out := make([]string, 0, len(cur)+len(w.adds))
	seen := map[string]bool{}
	for _, e := range cur {
		if k := emojiKey(e); !rm[k] && !seen[k] {
			seen[k] = true
			out = append(out, e)
		}
	}
	for _, e := range w.adds {
		if k := emojiKey(e); !seen[k] {
			seen[k] = true
			out = append(out, e)
		}
	}
	return out
}

// holdsIn reports an intent cur already meets: every add is in the set and
// no remove is (B2).
func (w reactWrite) holdsIn(cur []string) bool {
	have := emojiKeys(cur)
	for _, e := range w.adds {
		if !have[emojiKey(e)] {
			return false
		}
	}
	for _, e := range w.removes {
		if have[emojiKey(e)] {
			return false
		}
	}
	return true
}

// build is the params from the user's set as held (step 3); with a nil
// state, from an empty one, to measure the frame.
func (w reactWrite) build(st *sessionState) any {
	var cur []string
	if st != nil {
		// N179: my set as held. check refuses one that may be stale where
		// history can be loaded (spec 4.7 gives no way to read it).
		cur = st.mySet(w.msg).emojis
	}
	return reactParams{MessageID: w.msg.String(), Emojis: w.apply(cur)}
}

// check is step 1 (B2); a deleted message fails changed (B5, N171); a set
// the session holds cut is unavailable, which the UI sees as SetCut (B4,
// N37; failView); one that may be behind is not sent either, nor taken as
// done (N179). There is no step 2 (B3).
func (w reactWrite) check(st *sessionState) verdict {
	if m, ok := st.store.Message(w.msg); ok && m.Deleted {
		return changed
	}
	set := st.mySet(w.msg)
	switch {
	case !set.complete:
		return unavailable
	case st.behind(w.msg, w.room):
		return behind
	case w.holdsIn(set.emojis):
		return holds
	}
	return sendIt
}

// latest is the log_id of the record of the user's set on the message that
// the store holds, 0 for none: a newer one than the one a reaction was
// built from makes it built again, under a new id (B9).
func (w reactWrite) latest(st *sessionState) proto.LogID {
	return st.store.UserSet(w.msg, st.userID).Log
}

// capability: B8, as N146's.
func (reactWrite) capability() string { return "reactions" }

// byRuns: a reaction's maybe, on changed, follows the writes that ran
// (retry_after answers did not run, N113).
func (reactWrite) byRuns() bool { return true }

// lost is a reaction that lacks the reactions capability (B8): never
// written to a connection without it, and failed as an entry, written
// before or not; unless step 1 finds it done, which reads only the store,
// and never on a room whose recovery failed (N143).
func (w reactWrite) lost(l *loop, e *entry) outcome {
	if l.writePhase(e.queue()) != PhaseFailed && w.check(l.st) == holds {
		return outcome{kind: outDone}
	}
	return outcome{kind: outFail, cause: NoReactions, maybe: e.ran()}
}

// failView words the failures the steps give a reaction with their own
// causes: unavailable is a cut set (B4), and the capability's loss at a retry
// of a stalled one, which the step words as a command's, is NoReactions.
func (reactWrite) failView(f *Failure) {
	switch f.Cause {
	case Unavailable:
		f.Cause = SetCut
	case NoCommands:
		f.Cause = NoReactions
	}
}

// replied puts the set e sent at the end of the list of my sets on the
// message, as written and answered (B7; N178). A list made here has seen
// the record e was built from: a record of my set that came since, before
// the result, is looked at at the next record, pick or build of the
// room's view (foldMine). ob.mu held.
func (w reactWrite) replied(l *loop, e *entry, _ jsontext.Value) {
	p, ok := e.built.(reactParams)
	st := l.st
	if !ok || e.user != st.userID {
		return
	}
	if st.reactSent == nil {
		st.reactSent = map[proto.LogID]*mine{}
	}
	m := st.reactSent[w.msg]
	if m == nil || m.user != e.user {
		m = &mine{user: e.user, seen: e.builtFrom}
		st.reactSent[w.msg] = m
	}
	m.sets = append(m.sets, slices.Clone(p.Emojis)) // N178: mine until its echo
}

// view fills the React of an OutboxEntry.
func (w reactWrite) view(v *OutboxEntry) {
	v.React = &ReactInfo{Message: w.msg, Adds: slices.Clone(w.adds), Removes: slices.Clone(w.removes), Room: w.room}
}

// MySet is the user's set of emojis on a message as the session holds it
// (mySet: the store's, or the set a reaction of mine sent that no record
// has shown yet, B7; N178), for the UI's picker. It is a ViewRow's, built
// with each RoomView.
type MySet struct {
	// Emojis are the emojis, in the form held; none for a message the user
	// has not reacted to, or one the session holds no set on.
	Emojis []string
	// Cut: the set is not held whole (N37), so a reaction on the message
	// would fail SetCut: the UI refuses it before it opens the picker (M3.6a2,
	// B2). The zero value is a set held whole.
	Cut bool
	// Behind: a newer record of the set may lie in history that is not
	// loaded (N179), so a reaction on the message would fail SetBehind.
	Behind bool
}

// WillBe is the set as it will be (M3.6a2, B4): the held set with the
// reactions of entries that are for msg and not failed applied to it in
// order, as the session applies each when it writes it (apply). Entries are
// the server's outbox as the UI holds it; the UI never applies an intent
// itself.
func (m MySet) WillBe(msg proto.LogID, entries []OutboxEntry) []string {
	cur := slices.Clone(m.Emojis)
	for _, e := range entries {
		r := e.React
		if r == nil || r.Message != msg || e.State == Failed {
			continue
		}
		cur = newReactWrite(msg, r.Room, r.Adds, r.Removes).apply(cur)
	}
	return cur
}

// mineView is the MySet of message msg, for a RoomView's row.
func (st *sessionState) mineView(msg proto.LogID) MySet {
	set := st.mySet(msg)
	return MySet{Emojis: set.emojis, Cut: !set.complete, Behind: st.behind(msg, "")}
}
