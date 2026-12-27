package client

import (
	"encoding/binary"
	"hash/maphash"
	"time"

	"github.com/laraande/apron-tui/internal/store"
)

// The watched room (docs/DESIGN.md §3): the UI names the room its pane
// shows, and the session sends that room's rows as an immutable snapshot,
// a RoomView, at once and after each change, at most every ViewEvery.

// ViewEvery is the least time between two RoomView events of a session: the
// loop coalesces the changes in between (docs/DESIGN.md §3, about 30 a
// second).
const ViewEvery = 33 * time.Millisecond

// RoomView is the pane of the watched room as the store holds it
// (docs/DESIGN.md §3, §4.4). Nothing in it is shared with the session but
// the snapshots' raw bytes, which are never modified: read them only.
type RoomView struct {
	RoomID string
	Mode   store.Mode
	Rows   []ViewRow
	// You is the user_id of the latest sign-in, "" before one: the pane
	// marks your own reactions (docs/DESIGN.md §8.5).
	You string
	// Load is the room's page load in flight, or the last one, which
	// failed, while its row is among Rows; nil for none (paging.go).
	Load *PageLoad
	// OlderLimit is true while the store refuses older pages of the room
	// (store.CanLoadOlder false: the memory limit, docs/DESIGN.md §4.6):
	// its older row reads `memory limit reached` and asks nothing, as
	// LoadOlder would drop the ask (slice M2.4c B5).
	OlderLimit bool
	// Names are the kept names (users.go) of the users its rows show: the
	// messages' authors, the authors their quotes show, and the reactors
	// (§3.3.1, slice M2.4f1). A user not kept is absent, and shows the
	// recorded from; one kept with "" had the name cleared and shows the
	// user_id (B3).
	Names map[string]string
	// Newest is, for each user its rows show (those Names covers) who is
	// under an earlier user_id of an account, the account's newest one
	// (keptUsers.newest, N87): the pane counts both as one person. A user
	// under the newest ID has no entry; nil when there is none.
	Newest map[string]string
	// Epoch is the room's log epoch (epoch.go), as on Unread: the UI reads
	// a message of these rows at this epoch, so a Read made from a log
	// that has gone is told apart (N3).
	Epoch uint64
}

// ViewRow is a row of a RoomView: a store row, and for a message what its
// row draws besides its snapshot.
type ViewRow struct {
	store.Row
	// Reactions are the message's totals (§4.7); none for a tombstone.
	Reactions []store.Reaction
	// NotKept counts the users whose sets were counted but not kept (N37).
	NotKept int
	// Mine is the user's set on the message (M3.6a2); filled by sendView.
	Mine MySet
	// Reply is the stored snapshot of the message that Msg.ReplyTo names;
	// nil when it is not a reply, or the target is not held: the quote then
	// says "message unavailable" (§3.5.4).
	Reply *store.Message
}

// Watch makes room the session's watched room, "" for none. The session
// sends a RoomView and a Typing of it at once, also between connections,
// and then each after its changes; with Config.NoView neither. It never blocks; the latest call wins.
// Each watch starts at the bottom (Scrolled).
func (s *Session) Watch(room string) {
	s.watchMu.Lock()
	s.watchID, s.watchKeep, s.watchHi, s.watchUp, s.watchNew = room, 0, 0, false, true
	s.watchMu.Unlock()
	s.poke()
}

// Scrolled says where the watched room's pane is scrolled, for the store's
// eviction (docs/DESIGN.md §4.6, store.SetView): atBottom when it shows the
// newest message, else keep is the least message_id that the view and a
// page above it need, and hi the message_id of the last message within two
// pane heights below the view, 0 for none: past a limit, on a server with
// history, the store keeps keep..hi and the newest messages and drops the
// middle (N92, slice M2.4c B7). It never blocks; the latest call wins.
func (s *Session) Scrolled(keep, hi store.LogID, atBottom bool) {
	if atBottom {
		keep, hi = 0, 0
	}
	s.watchMu.Lock()
	changed := s.watchKeep != keep || s.watchHi != hi || s.watchUp == atBottom
	s.watchKeep, s.watchHi, s.watchUp = keep, hi, !atBottom
	s.watchMu.Unlock()
	if changed {
		s.poke()
	}
}

func (s *Session) poke() {
	select {
	case s.watchPoke <- struct{}{}:
	default:
	}
}

// Watched is the room the UI watches (Watch), "" for none. A Config.PageCap
// may ask it: the room in view recovers with a larger cap (docs/DESIGN.md
// §6.4, decision 3).
func (s *Session) Watched() string { return s.watched() }

// watchFresh reports whether the latest Watch was not taken yet: the loop's
// first look at it (openWatched) is the one that acts on it.
func (s *Session) watchFresh() bool {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	return s.watchNew
}

func (s *Session) watched() string {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	return s.watchID
}

// watchPos is the watched room and where its pane is scrolled.
type watchPos struct {
	room     string
	keep, hi store.LogID
	up       bool
}

func (s *Session) watchPos() watchPos {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	return watchPos{s.watchID, s.watchKeep, s.watchHi, s.watchUp}
}

// takeNew reports whether Watch was called since the last takeNew.
func (s *Session) takeNew() bool {
	s.watchMu.Lock()
	defer s.watchMu.Unlock()
	n := s.watchNew
	s.watchNew = false
	return n
}

func (RoomView) event() {}

// viewSent is what the session last sent of the watched room.
type viewSent struct {
	room string
	sum  uint64
	// inStore is the room and scroll position last given to the store.
	inStore watchPos
	// at is when the view was last built, sent or not: the loop builds it
	// at most every ViewEvery, however many frames come (found by the code
	// review: a busy other room made it build on every frame).
	at   time.Time
	seed maphash.Seed
	// builds counts the views built, for the tests' work bound.
	builds int
}

// viewDueMsg: the coalescing wait after a RoomView is over.
type viewDueMsg struct{}

// sendView sends the watched room's RoomView when it differs from the one
// sent last, or always with force (a new watch). It does nothing before the
// first server frame: there is no store yet, and nothing with NoView but
// tell the store.
func (s *Session) sendView(st *sessionState, emit func(Event), force bool) {
	w := s.watchPos()
	room := w.room
	syncStoreView(st, w)
	if st.store == nil || room == "" || s.cfg.NoView {
		st.view.room = room
		return
	}
	v := RoomView{RoomID: room, Mode: store.Loading, You: st.userID}
	if !st.unlisted {
		v = roomView(st.store, room, st.userID)
		for i := range v.Rows {
			if r := &v.Rows[i]; r.Kind == store.RowMessage && !r.Msg.Deleted && st.userID != "" {
				r.Mine = st.mineView(r.Msg.ID)
			}
		}
		v.Load = st.loadView(room, v.Rows)
		v.OlderLimit = !st.store.CanLoadOlder(room)
		v.Names = st.users.namesOf(v.Rows, st.userID)
		v.Newest = st.users.newestOf(v.Rows)
	}
	v.Epoch = st.epoch(room)
	if st.view.seed == (maphash.Seed{}) {
		st.view.seed = maphash.MakeSeed()
	}
	sum := viewSum(st.view.seed, v)
	st.view.at = time.Now()
	st.view.builds++
	if !force && room == st.view.room && sum == st.view.sum {
		return
	}
	st.view.room, st.view.sum = room, sum
	emit(v)
}

// syncStoreView tells the store which room is in view and where its pane
// is scrolled, for eviction (docs/DESIGN.md §4.6), when that changed: at
// the bottom, eviction may leave the newest page; scrolled up, it keeps
// from keep on, past a limit up to hi and the newest (Scrolled). Before
// the first frame there is no store: the next send after it tells the
// store.
func syncStoreView(st *sessionState, w watchPos) {
	if st.store == nil || st.view.inStore == w {
		return
	}
	st.view.inStore = w
	if w.room == "" {
		st.store.ClearView()
		return
	}
	st.store.SetView(w.room, w.keep, w.hi, !w.up)
}

// viewChanged runs after each message (but viewDueMsg and quoteDueMsg,
// unless eviction took something), timer, and command of the loop: it sends
// the watched room's view when it changed, or arms the wait until the next
// may go. One timer at a time, stopped by stopTimers; it is not a request
// timeout, so not in l.timers.
func (l *loop) viewChanged() {
	if l.viewDue != nil || l.s.watched() == "" || l.s.cfg.NoView {
		return
	}
	if d := ViewEvery - time.Since(l.st.view.at); d > 0 {
		h := handler{ch: l.msgs, done: l.ctx.Done()}
		l.viewDue = time.AfterFunc(d, func() { h.post(viewDueMsg{}) })
		return
	}
	l.s.sendView(l.st, l.emit, false)
}

// roomView is room's RoomView from st.
func roomView(st *store.Store, room, you string) RoomView {
	mode, rows := st.View(room)
	out := make([]ViewRow, len(rows))
	for i, r := range rows {
		v := ViewRow{Row: r}
		// §4.4: a tombstone hides its reactions, "+N more" too.
		if r.Kind == store.RowMessage && !r.Msg.Deleted {
			v.Reactions = st.Reactions(r.Msg.ID)
			v.NotKept = st.ReactionsNotKept(r.Msg.ID)
			if t := r.Msg.ReplyTo; t != 0 {
				if m, ok := st.Message(t); ok {
					v.Reply = &m
				}
			}
		}
		out[i] = v
	}
	return RoomView{RoomID: room, Mode: mode, Rows: out, You: you}
}

// viewSum is a hash of everything a RoomView shows, so an unchanged view
// is not sent again. A snapshot is named by its message_id and log_id: a
// stored snapshot never changes (§2.3).
func viewSum(seed maphash.Seed, v RoomView) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
	var b [8]byte
	n := func(x uint64) {
		binary.LittleEndian.PutUint64(b[:], x)
		h.Write(b[:])
	}
	str := func(s string) {
		n(uint64(len(s)))
		h.WriteString(s)
	}
	flag := func(f bool) {
		if f {
			n(1)
		} else {
			n(0)
		}
	}
	msg := func(m store.Message) {
		n(uint64(m.ID))
		n(uint64(m.Log))
		flag(m.Deleted)
		flag(m.Delivered)
		flag(m.Moved) // set in place, without a new log_id
	}
	n(uint64(v.Mode))
	n(v.Epoch)
	str(v.You)
	flag(v.OlderLimit)
	n(uint64(len(v.Rows)))
	for _, r := range v.Rows {
		n(uint64(r.Kind))
		msg(r.Msg)
		flag(r.Earlier)
		n(uint64(r.From))
		n(uint64(r.To))
		flag(r.Loadable)
		n(uint64(r.Count))
		n(uint64(r.NotKept))
		flag(r.Mine.Cut)
		flag(r.Mine.Behind)
		n(uint64(len(r.Mine.Emojis)))
		for _, e := range r.Mine.Emojis {
			str(e)
		}
		n(uint64(len(r.Reactions)))
		for _, x := range r.Reactions {
			str(x.Emoji)
			n(uint64(len(x.UserIDs)))
			for _, u := range x.UserIDs {
				str(u)
			}
		}
		flag(r.Reply != nil)
		if r.Reply != nil {
			msg(*r.Reply)
		}
	}
	// Names and Newest in no order: each entry's hash is added, which the order does
	// not change.
	n(uint64(len(v.Names)))
	var names uint64
	for uid, name := range v.Names {
		var e maphash.Hash
		e.SetSeed(seed)
		e.WriteString(uid)
		e.WriteByte(0)
		e.WriteString(name)
		names += e.Sum64()
	}
	n(names)
	n(uint64(len(v.Newest)))
	var links uint64
	for old, nu := range v.Newest {
		var e maphash.Hash
		e.SetSeed(seed)
		e.WriteString(old)
		e.WriteByte(0)
		e.WriteString(nu)
		links += e.Sum64()
	}
	n(links)
	flag(v.Load != nil)
	if p := v.Load; p != nil {
		n(uint64(p.Row))
		flag(p.Older)
		flag(p.Failed)
		str(p.Reason)
		str(p.Message)
		n(uint64(p.RetryIn))
		flag(p.RetryAt.IsZero())
		if !p.RetryAt.IsZero() {
			n(uint64(p.RetryAt.UnixNano()))
		}
	}
	return h.Sum64()
}
