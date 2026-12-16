package client

import (
	"hash/maphash"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// epochState is a session state with two direct rooms, d (message 10) and
// e (message 20), signed in as ada, whose Unreads go to *got.
func epochState(t *testing.T) (*sessionState, *Session, *memSaved, *[]Unread) {
	t.Helper()
	saved := &memSaved{}
	st := &sessionState{userID: "ada", store: store.New(store.Config{}), wasLive: true, noRooms: true,
		savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	var got []Unread
	s := &Session{}
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	st.store.ApplyMessage([]byte(from("20", "e", "bob")))
	s.syncUnread(st, onlyUnread(&got))
	return st, s, saved, &got
}

// F1: a room's epoch changes at its own restart only, at an account change
// for every room, and never at a leave, a reconnect as the same user_id or
// a same-account change of user_id (N70), here in the session state; 0 is
// never an epoch. The reconnect and the change through the session's own
// paths: TestN3_EpochKeptAcrossReconnectAndSameAccountChange. A settle, a
// join and a rejoin: TestN3_EpochOfTrackedRoomAndJoin and
// TestReadAtDirectEpochAppliesWhenSettled.
func TestN3_EpochChangesOnlyAtRestartAndAccountChange(t *testing.T) {
	st, s, _, got := epochState(t)
	d, e := st.epoch("d"), st.epoch("e")
	if d == 0 || e == 0 || st.epoch("never seen") != d {
		t.Fatalf("epochs d %d, e %d, never seen %d", d, e, st.epoch("never seen"))
	}
	// Nothing that keeps the log changes it.
	st.leftRead("e", "left")
	st.loadSaved("ada", false) // a reconnect as the same user_id
	st.userID = "ada2"
	st.loadSaved("ada", true) // the same account under a new user_id
	s.syncUnread(st, onlyUnread(got))
	if st.epoch("d") != d || st.epoch("e") != e {
		t.Errorf("epochs d %d, e %d after a leave, a reconnect and a same-account change, want %d, %d", st.epoch("d"), st.epoch("e"), d, e)
	}
	// A restart changes that room's only.
	st.store.ResetRoom("d")
	st.restartRead("d")
	if st.epoch("d") <= d || st.epoch("e") != e {
		t.Errorf("after d's restart: d %d, e %d, want d above %d and e %d", st.epoch("d"), st.epoch("e"), d, e)
	}
	d2 := st.epoch("d")
	// Another account changes every room's, and makes each read state
	// again.
	st.userID = "bob"
	st.loadSaved("ada2", false)
	st.resetReads()
	if st.epoch("d") <= d2 || st.epoch("e") <= e {
		t.Errorf("after the account change: d %d, e %d", st.epoch("d"), st.epoch("e"))
	}
	n := len(*got)
	s.syncUnread(st, onlyUnread(got))
	for _, u := range (*got)[n:] {
		if u.Epoch != st.epoch(u.RoomID) || !u.Reset {
			t.Errorf("Unread %+v, want Reset and epoch %d", u, st.epoch(u.RoomID))
		}
	}
	if len((*got)[n:]) != 1 { // e was left: no read state to send
		t.Errorf("Unreads after the account change: %+v", (*got)[n:])
	}
}

// F2: a view whose rows are unchanged is sent again when only its epoch
// changed.
func TestN3_ViewSumIncludesEpoch(t *testing.T) {
	seed := maphash.MakeSeed()
	a := RoomView{RoomID: "d", Mode: store.Covered, Epoch: 1}
	b := a
	b.Epoch = 2
	if viewSum(seed, a) == viewSum(seed, b) {
		t.Error("two views that differ in their epoch have one sum")
	}
}

// F3: the Reads taken as the session ends are dropped at an old epoch too;
// one made as a former user_id of the same account, at the room's epoch,
// applies (N70).
func TestN3_SaveTakenDropsOldEpoch(t *testing.T) {
	st, s, saved, _ := epochState(t)
	old := st.epoch("d")
	st.store.ResetRoom("d")
	st.restartRead("d")
	st.store.ApplyMessage([]byte(from("3", "d", "bob")))
	saved.sets = nil
	s.readReq = map[readKey]readAsk{{"ada", "d"}: {3, old}}
	s.saveTaken(st)
	if len(saved.sets) != 0 {
		t.Errorf("an old epoch's Read saved at the end: %v", saved.sets)
	}
	s.readReq = map[readKey]readAsk{{"ada", "d"}: {3, st.epoch("d")}}
	s.saveTaken(st)
	if want := []string{"read ada d 3"}; !slices.Equal(saved.sets, want) {
		t.Errorf("saved %v, want %v", saved.sets, want)
	}
	// A former user_id of the same account.
	st.userID = "ada2"
	st.loadSaved("ada", true)
	saved.sets = nil
	s.readReq = map[readKey]readAsk{{"ada", "e"}: {10, st.epoch("e")}}
	s.saveTaken(st)
	if want := []string{"read ada2 e 10"}; !slices.Equal(saved.sets, want) {
		t.Errorf("a former user_id's Read: saved %v, want %v", saved.sets, want)
	}
}

// F4: a one-room mark of a room with no read state (just restarted, not
// settled) marks nothing and is not Dropped; one at an old epoch of a room
// with a read state is, and the Marked comes after the turn's Unreads.
func TestN3_MarkOfRoomWithoutReadStateNotDropped(t *testing.T) {
	st, s, _, _ := epochState(t)
	old := st.epoch("d")
	st.store.ResetRoom("d")
	st.restartRead("d")
	var order []string
	run := func(a MarkAsk) Marked {
		order = nil
		s.MarkRead(a)
		var mk Marked
		s.syncUnread(st, func(e Event) {
			switch e := e.(type) {
			case Unread:
				order = append(order, "unread")
			case Marked:
				order = append(order, "marked")
				mk = e
			}
		})
		return mk
	}
	// No message yet, so no read state either.
	if mk := run(MarkAsk{ID: 1, Room: "d", User: "ada", Epoch: old}); mk.Dropped || len(mk.Rooms) != 0 {
		t.Errorf("no read state: %+v, want an answer that is not Dropped, marking nothing", mk)
	}
	st.store.ApplyMessage([]byte(from("3", "d", "bob")))
	if mk := run(MarkAsk{ID: 2, Room: "d", User: "ada", Epoch: old}); !mk.Dropped || len(mk.Rooms) != 0 {
		t.Errorf("an old epoch: %+v, want Dropped", mk)
	}
	if mk := run(MarkAsk{ID: 3, Room: "d", User: "ada", Epoch: st.epoch("d")}); mk.Dropped || !maps.Equal(mk.Rooms, map[string]store.LogID{"d": 3}) {
		t.Errorf("the current epoch: %+v", mk)
	}
	if n := len(order); n == 0 || order[n-1] != "marked" {
		t.Errorf("order %v, want the Marked last", order)
	}
}

// Found by the code and spec reviews of this fix: a new Session (a sign-in
// again, or a connection made again after one ended for good) must not give
// a room an epoch the UI may still hold, from the views and Unreads of the
// session before, or a Read of the old log made from them would apply. So
// the counter is the process's: two sessions' epochs never meet.
func TestN3_EpochsUniqueAcrossSessions(t *testing.T) {
	a, b := &sessionState{}, &sessionState{}
	seen := map[uint64]bool{}
	for _, e := range []uint64{a.epoch("d"), b.epoch("d"), a.nextEpoch(), b.nextEpoch()} {
		if e == 0 || seen[e] {
			t.Fatalf("epoch %d taken twice or 0, seen %v", e, seen)
		}
		seen[e] = true
	}
}

// F1, C2: a tracked room settled again after an account change sends the
// new epoch, with Reset; a room joined while running, left and joined
// again keeps the epoch it had, and so does its settle.
func TestN3_EpochOfTrackedRoomAndJoin(t *testing.T) {
	st := &sessionState{userID: "ada", store: store.New(store.Config{History: true}), wasLive: true, noRooms: true,
		tracks: map[string]*track{"t": {phase: PhaseLive}}, savedState: savedState{saved: &memSaved{}}}
	st.loadSaved("", false)
	s := &Session{}
	var got []Unread
	sync := func() { s.syncUnread(st, onlyUnread(&got)) }
	lastOf := func(room string) (Unread, bool) {
		for i := len(got) - 1; i >= 0; i-- {
			if got[i].RoomID == room {
				return got[i], true
			}
		}
		return Unread{}, false
	}
	st.store.SetTracked("t", true)
	st.store.ApplyMessage([]byte(from("10", "t", "bob")))
	sync()
	first := st.epoch("t")
	if u, ok := lastOf("t"); !ok || u.Epoch != first {
		t.Fatalf("the tracked room's Unread: %+v, want epoch %d", got, first)
	}
	// A join, a leave and a join again: the same log and account.
	st.listedRooms = map[string]bool{"t": true}
	st.joinedRead("j")
	st.tracks["j"] = &track{phase: PhaseLive}
	st.store.SetTracked("j", true)
	st.store.ApplyMessage([]byte(from("11", "j", "bob")))
	sync()
	if u, ok := lastOf("j"); !ok || u.Epoch != first || st.epoch("j") != first {
		t.Errorf("the joined room: %+v, epoch %d, want %d", u, st.epoch("j"), first)
	}
	st.leftRead("j", "left")
	st.joinedRead("j")
	sync()
	if st.epoch("j") != first {
		t.Errorf("after a leave and rejoin: epoch %d, want %d", st.epoch("j"), first)
	}
	// Another account: the tracked room is settled again at the new epoch.
	st.userID = "bob"
	st.loadSaved("ada", false)
	st.resetReads()
	n := len(got)
	sync()
	if st.epoch("t") <= first {
		t.Fatalf("t's epoch %d after the account change, want above %d", st.epoch("t"), first)
	}
	got = got[n:]
	if u, ok := lastOf("t"); !ok || !u.Reset || u.Epoch != st.epoch("t") {
		t.Errorf("t settled again: %+v, want Reset and epoch %d", got, st.epoch("t"))
	}
}

// F4, F6: a mark made as a former user_id of the same account applies,
// one room or all (N70); a one-room mark made as another account is
// dropped at the room's current epoch too.
func TestN3_MarkUserChecked(t *testing.T) {
	st, s, saved, _ := epochState(t)
	st.userID = "ada2"
	st.loadSaved("ada", true)
	run := func(a MarkAsk) Marked {
		t.Helper()
		var mk []Marked
		s.MarkRead(a)
		s.syncUnread(st, func(e Event) {
			if e, ok := e.(Marked); ok {
				mk = append(mk, e)
			}
		})
		if len(mk) != 1 {
			t.Fatalf("%+v: answered %+v", a, mk)
		}
		return mk[0]
	}
	saved.sets = nil
	if mk := run(MarkAsk{ID: 1, Room: "d", User: "ada", Epoch: st.epoch("d")}); mk.Dropped || mk.Rooms["d"] != 10 {
		t.Errorf("one room as a former user_id: %+v, want d marked", mk)
	}
	if mk := run(MarkAsk{ID: 2, All: true, User: "ada"}); mk.Dropped || mk.Rooms["e"] != 20 {
		t.Errorf("all as a former user_id: %+v, want e marked", mk)
	}
	if want := []string{"read ada2 d 10", "read ada2 e 20"}; !slices.Equal(saved.sets, want) {
		t.Errorf("saved %v, want %v", saved.sets, want)
	}
	st.store.ApplyMessage([]byte(from("12", "d", "bob")))
	saved.sets = nil
	if mk := run(MarkAsk{ID: 3, Room: "d", User: "bob", Epoch: st.epoch("d")}); !mk.Dropped || len(mk.Rooms) != 0 || len(saved.sets) != 0 {
		t.Errorf("one room as another account: %+v, saved %v, want Dropped", mk, saved.sets)
	}
}

// F1, C2 (found by the second code review of this fix): through the
// session's own paths, a reconnect as the same user_id (authResult) and a
// same-account change of user_id (changeIdentity, N70) keep a room's
// epoch: the Unreads after each carry it, and a mark made at it applies.
func TestN3_EpochKeptAcrossReconnectAndSameAccountChange(t *testing.T) {
	// pages answers each history request of room a, down to 120, with
	// msgs up to head.
	pages := func(c *fakeserver.Conn, head string, msgs ...string) {
		for {
			synctest.Wait()
			f, ok := c.TryTake("history", `{"room_id":"a"}`)
			if !ok {
				return
			}
			c.Reply(f.ID, page("120", head, false, head, "1", msgs...))
		}
	}
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(&memSaved{}, nil))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		pageA120(c)
		unreads(h)
		e := h.epoch("a")
		if e == 0 {
			t.Fatal("no epoch before the reconnect")
		}
		// A reconnect as ada.
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "130", "1")))
		pages(c, "130", from("120", "a", "bob"), from("130", "a", "bob"))
		c.Notify("message", from("140", "a", "bob"))
		unreads(h)
		if got := h.epoch("a"); got != e {
			t.Errorf("after a reconnect as the same user_id: epoch %d, want %d", got, e)
		}
		// The same account under a new user_id.
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		if rl, ok := c.TryTake("room_list", ""); ok {
			c.Reply(rl.ID, listing(roomRec("a", "140", "1")))
		}
		pages(c, "140", from("120", "a", "bob"), from("130", "a", "bob"), from("140", "a", "bob"))
		c.Notify("message", from("150", "a", "bob"))
		unreads(h)
		if got := h.epoch("a"); got != e {
			t.Errorf("after a same-account change of user_id: epoch %d, want %d", got, e)
		}
		h.mark(MarkAsk{ID: 1, Room: "a", Epoch: e})
		_, marks, _ := markEvents(h)
		if len(marks) != 1 || marks[0].Dropped || marks[0].Rooms["a"] != 150 {
			t.Errorf("a mark at the first epoch: %+v, want a marked to 150", marks)
		}
	})
}

// N3's interim for a tokenless guest (found by the spec review of this
// fix): a guest gets a new user_id at each reconnect (N4), which counts as
// another account, so the room's epoch changes, and a mark made as the
// former guest at the epoch before is answered Dropped and marks nothing.
func TestN3_GuestReconnectIsAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, roomsServer, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		c.Notify("message", from("5", "a", "bob"))
		unreads(h)
		e := h.epoch("a")
		if e == 0 {
			t.Fatal("no epoch before the reconnect")
		}
		srv.ConnsDrop()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(roomsServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_2"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, `{"joined":[{"room_id":"a","title":"A"}]}`)
		unreads(h)
		if got := h.epoch("a"); got <= e {
			t.Fatalf("after the guest's reconnect: epoch %d, want above %d", got, e)
		}
		h.mark(MarkAsk{ID: 1, Room: "a", User: "guest_1", Epoch: e})
		_, marks, _ := markEvents(h)
		if len(marks) != 1 || !marks[0].Dropped || len(marks[0].Rooms) != 0 {
			t.Errorf("a mark as the former guest: %+v, want Dropped", marks)
		}
	})
}
