package client

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// memSaved is a Saved in memory. frozen: as a process that saves nothing,
// its reads never change; the calls are recorded all the same.
type memSaved struct {
	reads  map[string]map[string]store.LogID
	cps    map[string]map[string]store.LogID // saved checkpoints
	frozen bool
	sets   []string // "read ada g 120", "copy ada ada2"
}

func (m *memSaved) Reads(user string) map[string]store.LogID { return maps.Clone(m.reads[user]) }

func (m *memSaved) SetRead(user, room string, r store.LogID) {
	m.sets = append(m.sets, "read "+user+" "+room+" "+r.String())
	if m.frozen {
		return
	}
	if m.reads == nil {
		m.reads = map[string]map[string]store.LogID{}
	}
	if m.reads[user] == nil {
		m.reads[user] = map[string]store.LogID{}
	}
	if r == 0 {
		delete(m.reads[user], room)
	} else {
		m.reads[user][room] = r
	}
}

func (m *memSaved) Checkpoints(user string) map[string]store.LogID { return maps.Clone(m.cps[user]) }

func (m *memSaved) SetCheckpoint(user, room string, c store.LogID) {
	m.sets = append(m.sets, "checkpoint "+user+" "+room+" "+c.String())
	if m.frozen {
		return
	}
	if m.cps == nil {
		m.cps = map[string]map[string]store.LogID{}
	}
	if m.cps[user] == nil {
		m.cps[user] = map[string]store.LogID{}
	}
	if c == 0 {
		delete(m.cps[user], room)
	} else {
		m.cps[user][room] = c
	}
}

func (m *memSaved) CopyUser(from, to string) {
	m.sets = append(m.sets, "copy "+from+" "+to)
	if m.frozen || len(m.reads[to]) > 0 || len(m.reads[from]) == 0 {
		return
	}
	m.reads[to] = maps.Clone(m.reads[from])
}

// withSaved gives st a saved state holding reads for its user, loaded.
func withSaved(st *sessionState, reads map[string]store.LogID) {
	st.saved = &memSaved{reads: map[string]map[string]store.LogID{st.userID: reads}, frozen: true}
	st.loadSaved("", false)
}

// tokenSaved is a session with saved as its Config.Saved and a read log
// in buf; connectSaving signs it in so that it saves.
func tokenSaved(saved *memSaved, buf *lockedBuf) func(*Config) {
	return func(c *Config) {
		c.Saved = saved
		if buf != nil {
			c.ReadLog = slog.New(slog.NewJSONHandler(buf, nil))
		}
	}
}

// connectSaving is connect for a session that saves: a guest whose
// auth result carries a token (noSave is for a guest without one).
func connectSaving(t *testing.T, c *fakeserver.Conn, list string) {
	t.Helper()
	c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
	rl := c.Take("room_list", "")
	c.Reply(rl.ID, list)
}

// pageA120 replies to room a's first history request with its messages
// 80, 100 and 120 from bob.
func pageA120(c *fakeserver.Conn) {
	hr := c.Take("history", `{"room_id":"a"}`)
	c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "bob"), from("120", "a", "bob")))
}

// docs/DESIGN.md §6.2 (D-M1): the session saves a room's R as a Read moves
// it, and as the UI draws the room's newest message though R is there
// already (N96: what a room holds at start); never below what is saved.
// Unread.Saved carries the saved cursor, and reads.log the saves.
func TestSessionSavesReads(t *testing.T) {
	var buf lockedBuf
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"a": 90}}}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(saved, &buf))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), roomRec("b", "1120", "1")))
		pageA120(c)
		hr := c.Take("history", `{"room_id":"b"}`)
		c.Reply(hr.ID, page("1100", "1120", false, "1120", "1", from("1100", "b", "bob"), from("1120", "b", "bob")))
		if u := unreads(h); u["a"].R != 90 || u["a"].Saved != 90 || u["b"].R != 1120 || u["b"].Saved != 0 {
			t.Fatalf("settled: %+v", u)
		}
		h.read("ada", "a", 120)
		h.read("ada", "b", 1120) // at R: what b held at start
		if u := unreads(h); u["a"].R != 120 || u["a"].Saved != 120 || u["b"].Saved != 1120 {
			t.Errorf("read: %+v", u)
		}
		h.read("ada", "a", 100) // below what is saved
		h.read("ada", "a", 120) // saved already
		unreads(h)
		// The checkpoints as the rooms recovered (M3.1a B1), then the reads.
		want := []string{"checkpoint ada a 120", "checkpoint ada b 1120", "read ada a 120", "read ada b 1120"}
		if !slices.Equal(saved.sets, want) {
			t.Errorf("saved %v, want %v", saved.sets, want)
		}
		lines := buf.lines(t)
		if find(lines, "saved", map[string]any{"room": "a", "r": 90.0}) == nil ||
			find(lines, "state-save", map[string]any{"room": "b", "r": 1120.0}) == nil {
			t.Errorf("reads.log lacks the saved cursor or a save:\n%v", lines)
		}
	})
}

// slice M2.4b, B8: a room marked read is saved at its new R.
func TestSessionSavesMarkedRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"a": 90}}}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(saved, nil))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		pageA120(c)
		unreads(h)
		h.mark(MarkAsk{ID: 1, Room: "a"})
		if u := unreads(h)["a"]; u.R != 120 || u.Saved != 120 {
			t.Errorf("marked: %+v", u)
		}
		if !slices.Equal(saved.sets, []string{"checkpoint ada a 120", "read ada a 120"}) {
			t.Errorf("saved %v", saved.sets)
		}
	})
}

// A guest that is new on each connection saves nothing, since no later
// run could use it (as tail, N68); this connection keeps what it read.
func TestSessionSavesNothingForNewGuest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Saved = saved })
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		pageA120(c)
		unreads(h)
		h.read("ada", "a", 120)
		if u := unreads(h)["a"]; u.Saved != 120 {
			t.Errorf("not kept for this connection: %+v", u)
		}
		if len(saved.sets) != 0 {
			t.Errorf("a guest saved %v", saved.sets)
		}
	})
}

// A Read the session has not applied when the program quits is saved all
// the same (by the loop's last turn, or by saveTaken as Run returns): the
// UI saved it at once before the session owned the saves.
func TestSessionSavesReadAtEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(saved, nil))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		pageA120(c)
		unreads(h)
		h.s.readMu.Lock()
		h.s.readReq = map[readKey]readAsk{{"ada", "a"}: {120, h.epoch("a")}} // as Read, without the poke
		h.s.readMu.Unlock()
		h.cancel() // the program quits
		if err := <-h.done; !errors.Is(err, context.Canceled) {
			t.Fatalf("run: %v", err)
		}
		if !slices.Equal(saved.sets, []string{"checkpoint ada a 120", "read ada a 120"}) {
			t.Errorf("saved %v", saved.sets)
		}
	})
}

// Found by the code and spec reviews of M2.2f3: a reconnect keeps what
// this run read, also in a process that saves nothing (whose store never
// changes); another account takes its own.
func TestSavedReadsKeptAcrossReconnect(t *testing.T) {
	st := &sessionState{userID: "ada"}
	withSaved(st, map[string]store.LogID{"g": 90})
	st.saveRead("g", 120)
	st.loadSaved("ada", false) // a reconnect as ada
	if got := st.savedRead("g"); got != 120 {
		t.Errorf("after a reconnect %d, want 120", got)
	}
	st.userID = "eve"
	st.loadSaved("ada", false)
	if got := st.savedRead("g"); got != 0 {
		t.Errorf("another account took ada's: %d", got)
	}
}

// N101 (found by the code review of M2.2f3): a room whose log started
// over (N3) forgets its saved cursor, which the new log's ids would not
// pass.
func TestN101_RestartForgetsSavedRead(t *testing.T) {
	saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"g": 5000}}}
	st := &sessionState{userID: "ada", savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	st.restartRead("g")
	if st.savedRead("g") != 0 || !slices.Equal(saved.sets, []string{"read ada g 0"}) {
		t.Errorf("saved %v, %v", st.savedReads, saved.sets)
	}
}

// N101: a saved cursor above the room's R (a log with lower ids, or the
// newest message deleted) is not lowered by a read.
func TestN101_SavedReadAboveRNotLowered(t *testing.T) {
	saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"g": 9000}}}
	st := &sessionState{userID: "ada", savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	st.saveRead("g", 120)
	if st.savedRead("g") != 9000 || len(saved.sets) != 0 {
		t.Errorf("lowered: %d, %v", st.savedRead("g"), saved.sets)
	}
}

// N70, docs/DESIGN.md §5.7 step 1 (D-M1; this closed N132): the same
// account under a new user_id takes the old one's saved entry in the store
// before the change is told, and a room that settles after it starts from
// the old one's cursor (which the session holds already, loadSaved); a
// guest new on each connection copies nothing.
func TestN70_SameAccountCopiesSavedReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"a": 90}}}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(saved, nil))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		if !slices.Equal(saved.sets, []string{"copy ada ada2"}) {
			t.Fatalf("saved %v", saved.sets)
		}
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "bob"), from("120", "a", "bob")))
		for {
			synctest.Wait()
			f, ok := c.TryTake("history", `{"room_id":"a"}`)
			if !ok {
				break
			}
			c.Reply(f.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "bob"), from("120", "a", "bob")))
		}
		if u := unreads(h)["a"]; u.R != 90 || u.Count != 2 || u.Saved != 90 {
			t.Errorf("settled under the new user_id: %+v, want R 90 from the copied cursor", u)
		}
	})
	st := &sessionState{userID: "guest_2", savedState: savedState{saved: &memSaved{}, noSave: true}}
	st.copySaved("guest_1", "guest_2")
	if got := st.saved.(*memSaved).sets; len(got) != 0 {
		t.Errorf("a new guest copied: %v", got)
	}
}

// Found by the spec review of the session-positions refactor: the UI may
// still draw the previous account's events after the connection acts as
// another, so a Read names the user_id it was made as, and the session
// saves it under the current user_id only for the same account (N70).
func TestSessionReadOfAnotherAccountNotSaved(t *testing.T) {
	afterChange := func(t *testing.T, notify string, reads func(*harness)) []string {
		t.Helper()
		saved := &memSaved{}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, tokenSaved(saved, nil))
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		pageA120(c)
		unreads(h)
		c.Notify("user", notify)
		synctest.Wait()
		if rl, ok := c.TryTake("room_list", ""); ok {
			c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		}
		for {
			synctest.Wait()
			f, ok := c.TryTake("history", `{"room_id":"a"}`)
			if !ok {
				break
			}
			c.Reply(f.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "bob"), from("120", "a", "bob")))
		}
		saved.sets = nil
		reads(h)
		h.s.poke()
		synctest.Wait()
		return saved.sets
	}
	synctest.Test(t, func(t *testing.T) {
		got := afterChange(t, `{"you":{"user_id":"bob"}}`, func(h *harness) {
			h.read("ada", "a", 120) // drawn before the UI saw the change
			h.read("bob", "a", 100)
		})
		if want := []string{"read bob a 100"}; !slices.Equal(got, want) {
			t.Errorf("another account: saved %v, want %v", got, want)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		got := afterChange(t, `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`, func(h *harness) {
			h.read("ada", "a", 120) // the same account
		})
		if want := []string{"read ada2 a 120"}; !slices.Equal(got, want) {
			t.Errorf("same account: saved %v, want %v", got, want)
		}
	})
	// As the session ends: saveTaken drops it the same way.
	saved := &memSaved{}
	st := &sessionState{userID: "ada", savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	st.userID = "bob"
	st.loadSaved("ada", false)
	s := &Session{readReq: map[readKey]readAsk{{"ada", "a"}: {130, st.epoch("a")}, {"bob", "b"}: {7, st.epoch("b")}}}
	s.saveTaken(st)
	if want := []string{"read bob b 7"}; !slices.Equal(saved.sets, want) {
		t.Errorf("at the end: saved %v, want %v", saved.sets, want)
	}
}

// N101: a process that writes no cursors (a second one without
// state.lock, one whose state.json did not open, or a guest new on each
// connection) keeps this run's: a room seen again after the store evicted
// it, or after a reconnect as the same user_id, starts from where it was
// read in this run, not from the file's older cursor.
func TestN101_NoWriteKeepsThisRunsReads(t *testing.T) {
	for _, noSave := range []bool{false, true} {
		saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"a": 90}}, frozen: true}
		st := &sessionState{userID: "ada", store: store.New(store.Config{}), savedState: savedState{saved: saved, noSave: noSave}}
		st.loadSaved("", false)
		st.saveRead("a", 120)      // a Read in this run
		st.loadSaved("ada", false) // a reconnect
		if start, sv := st.savedStart("a", 150, 0); start != 120 || sv != 120 {
			t.Errorf("noSave %v: starts at %d (saved %d), want this run's 120", noSave, start, sv)
		}
	}
}

// Found by the code review of the session-positions refactor: a Read
// queued before the room's log started over (N3), applied after
// restartRead, names the old log's message; it is not saved or applied,
// above the new log's newest message or not (its epoch is the old one's:
// TestN3_ReadOfOldLogDroppedAfterRestart). A Read of the current epoch
// is. (applyRead is what syncUnread and saveTaken call for each Read
// taken.)
func TestReadOfOldLogNotSavedAfterRestart(t *testing.T) {
	saved := &memSaved{}
	st := &sessionState{userID: "ada", store: store.New(store.Config{}), savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	st.saveRead("g", 4000)
	old := st.epoch("g")
	st.restartRead("g")
	st.store.ApplyMessage([]byte(from("3", "g", "bob")))
	saved.sets = nil
	st.applyRead(readKey{"ada", "g"}, readAsk{5000, old}) // drawn from the old log
	st.applyRead(readKey{"ada", "g"}, readAsk{3, old})
	st.applyRead(readKey{"ada", "g"}, readAsk{3, st.epoch("g")})
	if want := []string{"read ada g 3"}; !slices.Equal(saved.sets, want) {
		t.Errorf("saved %v, want %v", saved.sets, want)
	}
}

// Found by the re-check of the review fixes: in a room whose log did not
// start over, a Read of the newest message drawn holds though that
// message moved to another room before the Read applied.
func TestReadHoldsAfterItsMessageMoved(t *testing.T) {
	saved := &memSaved{}
	st := &sessionState{userID: "ada", store: store.New(store.Config{}), savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	st.store.ApplyMessage([]byte(from("3", "g", "bob")))
	st.store.ApplyMessage([]byte(from("5", "g", "bob")))
	st.store.ApplyMessage([]byte(`{"message_id":"5","log_id":"6","room_id":"h","prev_room_id":"g","from":{"user_id":"bob"},"body":{"text":"moved"}}`))
	if n := st.store.Newest("g"); n != 3 {
		t.Fatalf("g's newest %d after the move, want 3", n)
	}
	st.applyRead(readKey{"ada", "g"}, readAsk{5, st.epoch("g")})
	if want := []string{"read ada g 5"}; !slices.Equal(saved.sets, want) {
		t.Errorf("saved %v, want %v", saved.sets, want)
	}
}

// N70: Reads made as a former user_id of the same account apply after a
// reconnect and after a second change; a change to another account drops
// them.
func TestN70_FormerUserIDReadsApply(t *testing.T) {
	st := &sessionState{userID: "a1"}
	st.loadSaved("", false)
	for _, step := range []struct {
		user string
		same bool
	}{{"a2", true}, {"a2", false} /* a reconnect */, {"a3", true}} {
		prev := st.userID
		st.userID = step.user
		st.loadSaved(prev, step.same)
	}
	if !st.readsAs("a1") || !st.readsAs("a2") || !st.readsAs("a3") || st.readsAs("bob") {
		t.Errorf("same account: %v", st.formerIDs)
	}
	st.userID = "bob"
	st.loadSaved("a3", false)
	if st.readsAs("a1") || st.readsAs("a3") || !st.readsAs("bob") {
		t.Errorf("another account: %v", st.formerIDs)
	}
}

// N3 (docs/DESIGN.md §4.5): each room has a log epoch, which
// changes when its log starts over (restartRead) and, for every room, when
// the connection changes to another account (resetReads); it is sent on
// each Unread and RoomView. A Read made at an earlier epoch is dropped,
// though its id is at or below the new log's newest message (the case the
// old restart check of applyRead let through); one made at the room's
// current epoch applies and is saved.
func TestN3_ReadOfOldLogDroppedAfterRestart(t *testing.T) {
	saved := &memSaved{}
	st := &sessionState{userID: "ada", store: store.New(store.Config{}), wasLive: true, noRooms: true,
		savedState: savedState{saved: saved}}
	st.loadSaved("", false)
	s := &Session{}
	var got []Unread
	sync := func() { s.syncUnread(st, onlyUnread(&got)) }
	st.store.ApplyMessage([]byte(from("10", "d", "bob")))
	sync()
	st.store.ApplyMessage([]byte(from("11", "d", "bob")))
	sync()
	if len(got) == 0 || got[len(got)-1].Epoch == 0 {
		t.Fatalf("no Unread with an epoch before the restart: %+v", got)
	}
	old := got[len(got)-1].Epoch
	// The room's log starts over (N3): the old log's R is forgotten.
	st.store.ResetRoom("d")
	st.restartRead("d")
	st.store.ApplyMessage([]byte(from("3", "d", "bob")))
	st.store.ApplyMessage([]byte(from("4", "d", "bob")))
	sync()
	last := got[len(got)-1]
	if !last.Reset || last.Epoch == old {
		t.Fatalf("after the restart: %+v, want Reset and an epoch other than %d", last, old)
	}
	saved.sets = nil
	// Drawn from the old log; its id is below the new log's newest.
	s.Read("ada", "d", 3, old)
	sync()
	if len(saved.sets) != 0 || st.reads["d"].r == 3 {
		t.Errorf("an earlier epoch's Read applied: saved %v, R %d", saved.sets, st.reads["d"].r)
	}
	s.Read("ada", "d", 3, last.Epoch)
	sync()
	if want := []string{"read ada d 3"}; !slices.Equal(saved.sets, want) || st.reads["d"].r != 3 {
		t.Errorf("the current epoch's Read: saved %v, R %d, want %v, R 3", saved.sets, st.reads["d"].r, want)
	}
}

// N3: two Reads of one room queued at two epochs, the old log's id the
// larger (a restarted log's ids may be lower), are not merged: the Read of
// the room's current epoch applies, in either order, and the old one is
// dropped (found by the spec review of the log-epoch design: a merge by
// max(id) would pair the old log's id with the new epoch).
func TestN3_QueuedReadsOfTwoEpochsNotMerged(t *testing.T) {
	for _, newFirst := range []bool{false, true} {
		saved := &memSaved{}
		st := &sessionState{userID: "ada", store: store.New(store.Config{}), wasLive: true, noRooms: true,
			savedState: savedState{saved: saved}}
		st.loadSaved("", false)
		s := &Session{}
		var got []Unread
		sync := func() { s.syncUnread(st, onlyUnread(&got)) }
		st.store.ApplyMessage([]byte(from("10", "d", "bob")))
		st.store.ApplyMessage([]byte(from("11", "d", "bob")))
		sync()
		old := got[len(got)-1].Epoch
		st.store.ResetRoom("d")
		st.restartRead("d")
		st.store.ApplyMessage([]byte(from("3", "d", "bob")))
		st.store.ApplyMessage([]byte(from("4", "d", "bob")))
		sync()
		cur := got[len(got)-1].Epoch
		saved.sets = nil
		if newFirst {
			s.Read("ada", "d", 3, cur)
			s.Read("ada", "d", 11, old)
		} else {
			s.Read("ada", "d", 11, old)
			s.Read("ada", "d", 3, cur)
		}
		sync()
		if want := []string{"read ada d 3"}; !slices.Equal(saved.sets, want) || st.reads["d"].r != 3 {
			t.Errorf("new first %v: saved %v, R %d, want %v, R 3", newFirst, saved.sets, st.reads["d"].r, want)
		}
	}
}

// A direct room that settles as tracked (a thread opened, history gained)
// keeps its epoch: its log and account are the same, so a Read or a mark
// made while it was direct and taken in the turn it settles still applies
// (settle runs before the turn's Reads and marks; found by the second code
// review of the first attempt, the user's decision on 2026-12-16). The
// Unread still says Reset, as the read state is new.
func TestReadAtDirectEpochAppliesWhenSettled(t *testing.T) {
	saved := &memSaved{}
	s := &Session{}
	var st *sessionState
	var got []Unread
	var marks []Marked
	sync := func() {
		s.syncUnread(st, func(e Event) {
			switch e := e.(type) {
			case Unread:
				got = append(got, e)
			case Marked:
				marks = append(marks, e)
			}
		})
	}
	fresh := func() {
		saved = &memSaved{}
		st = &sessionState{userID: "ada", store: store.New(store.Config{History: true}), wasLive: true, noRooms: true,
			tracks:     map[string]*track{"t": {phase: PhaseDirect}},
			savedState: savedState{saved: saved}}
		st.loadSaved("", false)
		got, marks = nil, nil
	}
	settle := func() {
		st.store.SetTracked("t", true)
		st.tracks["t"].phase = PhaseLive
		sync()
	}
	// A Read drawn while direct.
	fresh()
	st.store.ApplyMessage([]byte(from("10", "t", "bob")))
	st.store.ApplyMessage([]byte(from("11", "t", "bob")))
	sync()
	if len(got) == 0 || got[len(got)-1].Count != 2 {
		t.Fatalf("the direct room's Unread: %+v, want 2 unread", got)
	}
	direct := got[len(got)-1].Epoch
	saved.sets = nil
	s.Read("ada", "t", 11, direct)
	settle()
	last := got[len(got)-1]
	if !last.Reset || last.Epoch != direct || last.R != 11 || last.Count != 0 {
		t.Errorf("after the settle: %+v, want Reset, epoch %d, R 11, nothing unread", last, direct)
	}
	if want := []string{"read ada t 11"}; !slices.Equal(saved.sets, want) {
		t.Errorf("the direct epoch's Read: saved %v, want %v", saved.sets, want)
	}
	// A mark made while direct.
	fresh()
	st.store.ApplyMessage([]byte(from("10", "t", "bob")))
	st.store.ApplyMessage([]byte(from("11", "t", "bob")))
	sync()
	direct = got[len(got)-1].Epoch
	saved.sets = nil
	s.MarkRead(MarkAsk{ID: 2, Room: "t", User: "ada", Epoch: direct})
	settle()
	if len(marks) != 1 || marks[0].Dropped || marks[0].Rooms["t"] != 11 {
		t.Errorf("a mark: answered %+v, want t marked to 11", marks)
	}
	if want := []string{"read ada t 11"}; !slices.Equal(saved.sets, want) {
		t.Errorf("a mark: saved %v, want %v", saved.sets, want)
	}
}
