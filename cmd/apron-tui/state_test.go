package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

const stateAddr = "wss://chat.example/ws"

// stateDirFor is a private state directory (docs/DESIGN.md §9.6).
func stateDirFor(t *testing.T) string {
	t.Helper()
	sd := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(sd, 0o700); err != nil {
		t.Fatal(err)
	}
	return sd
}

func statePath(t *testing.T, sd string) string {
	t.Helper()
	return persist.StateFile(persist.ServerDir(sd, stateAddr))
}

// docs/DESIGN.md §6.2 (slice M2.2f3): the UI's state.json keeps the room
// current and the read cursors, by user_id, and keeps the checkpoints a
// file holds; it writes at once, then at most every 2 s, and on Close.
// Writes run in the background (TestStateWritesInBackground).
func TestStateSaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sd := stateDirFor(t)
		st, note := openState(sd, stateAddr)
		if st == nil || note != "" {
			t.Fatalf("%v, %q", st, note)
		}
		st.SetRead("ada", "g", 120)
		synctest.Wait()
		p, how, err := persist.LoadPositions(statePath(t, sd), stateAddr)
		if err != nil || how != persist.Loaded || p.Rooms("ada")["g"].Read != "120" {
			t.Fatalf("the first change is written at once: %v %v %v", how, err, p.Rooms("ada"))
		}
		st.SetActiveRoom("ada", "g")
		time.Sleep(saveEvery / 2)
		synctest.Wait()
		if p, _, _ = persist.LoadPositions(statePath(t, sd), stateAddr); p.ActiveRoom("ada") != "" {
			t.Errorf("written before %v", saveEvery)
		}
		time.Sleep(saveEvery / 2)
		synctest.Wait()
		if p, _, _ = persist.LoadPositions(statePath(t, sd), stateAddr); p.ActiveRoom("ada") != "g" {
			t.Errorf("not written after %v", saveEvery)
		}
		st.SetRead("ada", "o", 7)
		mustClose(t, st)
		if p, _, _ = persist.LoadPositions(statePath(t, sd), stateAddr); p.Rooms("ada")["o"].Read != "7" {
			t.Error("not written on Close")
		}
		st.SetRead("ada", "o", 8) // after Close: not saved
		if p, _, _ = persist.LoadPositions(statePath(t, sd), stateAddr); p.Rooms("ada")["o"].Read != "7" {
			t.Error("written after Close")
		}

		st, _ = openState(sd, stateAddr)
		defer mustClose(t, st)
		want := map[string]store.LogID{"g": 120, "o": 7}
		if got := st.Reads("ada"); !maps.Equal(got, want) || st.ActiveRoom("ada") != "g" || st.ActiveRoom("bob") != "" {
			t.Errorf("read back %v, %q", got, st.ActiveRoom("ada"))
		}
	})
}

// docs/DESIGN.md §6.2: a second UI process reads the state but saves
// none, and says so.
func TestStateSecondProcess(t *testing.T) {
	sd := stateDirFor(t)
	first, _ := openState(sd, stateAddr)
	first.SetActiveRoom("ada", "g")
	mustClose(t, first)
	first, _ = openState(sd, stateAddr)
	defer mustClose(t, first)
	second, note := openState(sd, stateAddr)
	if second == nil || !strings.Contains(note, "another apron-tui runs for this server; this one saves no state") {
		t.Fatalf("%v, %q", second, note)
	}
	if second.ActiveRoom("ada") != "g" {
		t.Error("the second process does not read the state")
	}
	second.SetActiveRoom("ada", "o")
	mustClose(t, second)
	if p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr); p.ActiveRoom("ada") != "g" {
		t.Error("the second process saved")
	}
}

// docs/DESIGN.md §6.2 (D-M1, decision 1a): a second UI process keeps the
// read cursors and checkpoints its session gives it in memory, for the
// session to read back in this run, and still writes nothing; its room
// current is not kept.
func TestStateSecondProcessKeepsReadsInMemory(t *testing.T) {
	sd := stateDirFor(t)
	first, _ := openState(sd, stateAddr)
	first.SetRead("ada", "g", 90)
	mustClose(t, first)
	first, _ = openState(sd, stateAddr)
	defer mustClose(t, first)
	second, _ := openState(sd, stateAddr)
	second.SetRead("ada", "g", 120)
	second.SetRead("ada", "o", 7)
	second.SetCheckpoint("ada", "o", 9)
	second.SetActiveRoom("ada", "o")
	if got := second.Reads("ada"); !maps.Equal(got, map[string]store.LogID{"g": 120, "o": 7}) || second.ActiveRoom("ada") != "" {
		t.Errorf("in memory: %v, active %q", got, second.ActiveRoom("ada"))
	}
	if second.dirty || second.timer != nil {
		t.Error("a process without the lock schedules a write")
	}
	mustClose(t, second)
	p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr)
	if r := p.Rooms("ada"); r["g"].Read != "90" || len(r) != 1 {
		t.Errorf("the second process saved: %v", r)
	}
}

// docs/DESIGN.md §6.2: SetCheckpoint keeps the room's read cursor, and 0
// forgets the checkpoint only.
func TestStateSetCheckpoint(t *testing.T) {
	sd := stateDirFor(t)
	st, _ := openState(sd, stateAddr)
	st.SetRead("ada", "g", 90)
	st.SetCheckpoint("ada", "g", 100)
	mustClose(t, st)
	p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr)
	if g := p.Rooms("ada")["g"]; g.Checkpoint != "100" || g.Read != "90" {
		t.Errorf("g %+v", g)
	}
	st, _ = openState(sd, stateAddr)
	st.SetCheckpoint("ada", "g", 0)
	mustClose(t, st)
	p, _, _ = persist.LoadPositions(statePath(t, sd), stateAddr)
	if g := p.Rooms("ada")["g"]; g.Checkpoint != "" || g.Read != "90" {
		t.Errorf("g %+v after forgetting its checkpoint", g)
	}
}

// M3.1a B1: Checkpoints is each room's saved checkpoint (a thread's T), as
// the session reads it back, in a process that saves and in one that does
// not (kept in memory); a value that is not a log_id is none.
func TestStateCheckpoints(t *testing.T) {
	sd := stateDirFor(t)
	st, _ := openState(sd, stateAddr)
	st.SetRead("ada", "r", 5)
	st.SetCheckpoint("ada", "g", 100)
	st.SetCheckpoint("ada", "t", 130)
	mustClose(t, st)
	first, _ := openState(sd, stateAddr)
	defer mustClose(t, first)
	if got := first.Checkpoints("ada"); !maps.Equal(got, map[string]store.LogID{"g": 100, "t": 130}) {
		t.Errorf("checkpoints %v", got)
	}
	second, _ := openState(sd, stateAddr) // no lock: saves nothing
	second.SetCheckpoint("ada", "g", 140)
	if got := second.Checkpoints("ada"); got["g"] != 140 || second.dirty {
		t.Errorf("in memory: %v, dirty %v", got, second.dirty)
	}
	var later laterSaved
	if later.Checkpoints("ada") != nil {
		t.Error("a state not open gave checkpoints")
	}
	later.st.Store(first)
	if got := later.Checkpoints("ada"); got["t"] != 130 {
		t.Errorf("laterSaved: %v", got)
	}
}

// N70, docs/DESIGN.md §5.7 step 1: the same account under a new user_id
// takes the old one's entry when it has none, and never replaces its own.
func TestN70_StateCopiesEntryToNewUserID(t *testing.T) {
	sd := stateDirFor(t)
	st, _ := openState(sd, stateAddr)
	st.SetRead("ada", "g", 90)
	st.SetCheckpoint("ada", "g", 100)
	st.SetActiveRoom("ada", "g")
	st.SetRead("eve", "o", 5)
	st.CopyUser("ada", "ada2")
	st.CopyUser("ada", "eve") // has its own
	st.CopyUser("nobody", "ada3")
	mustClose(t, st)
	p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr)
	if g := p.Rooms("ada2")["g"]; g.Checkpoint != "100" || g.Read != "90" || p.ActiveRoom("ada2") != "g" {
		t.Errorf("ada2 %+v, active %q", p.Rooms("ada2"), p.ActiveRoom("ada2"))
	}
	if r := p.Rooms("eve"); len(r) != 1 || r["o"].Read != "5" || p.ActiveRoom("eve") != "" {
		t.Errorf("eve replaced: %+v", r)
	}
	if u := p.Users(); len(u) != 3 {
		t.Errorf("users %v", u)
	}
}

// docs/DESIGN.md §7.7: a newer file is neither used nor written; one
// that is not a state file of this server is replaced; values that are
// not ids are no positions; tail's checkpoints are kept.
func TestStateFileRules(t *testing.T) {
	sd := stateDirFor(t)
	if _, err := persist.EnsureServerDir(sd, stateAddr); err != nil {
		t.Fatal(err)
	}
	path := statePath(t, sd)
	if err := persist.WritePrivate(path, []byte(`{"version": 2}`)); err != nil {
		t.Fatal(err)
	}
	if st, note := openState(sd, stateAddr); st != nil || !strings.Contains(note, "written by a newer apron-tui") {
		t.Fatalf("a newer file: %v, %q", st, note)
	}
	if b, _ := os.ReadFile(path); string(b) != `{"version": 2}` {
		t.Errorf("the newer file was changed: %s", b)
	}

	body := `{"version": 1, "address": "` + stateAddr + `", "users": {"ada": {"rooms": {
		"g": {"checkpoint": "100", "read": "90"}, "x": {"read": "not an id"}, "bad id": {"read": "5"}},
		"active_room": "\u001b[2J"}}}`
	if err := persist.WritePrivate(path, []byte(body)); err != nil {
		t.Fatal(err)
	}
	st, note := openState(sd, stateAddr)
	if st == nil || note != "" {
		t.Fatalf("%v, %q", st, note)
	}
	if got := st.Reads("ada"); !maps.Equal(got, map[string]store.LogID{"g": 90}) || st.ActiveRoom("ada") != "" {
		t.Errorf("read %v, active %q", got, st.ActiveRoom("ada"))
	}
	st.SetRead("ada", "g", 95)
	mustClose(t, st)
	p, _, _ := persist.LoadPositions(path, stateAddr)
	if g := p.Rooms("ada")["g"]; g.Checkpoint != "100" || g.Read != "95" {
		t.Errorf("g %+v", g)
	}

	if err := persist.WritePrivate(path, []byte(`{"version": 1, "address": "wss://other.example/ws", "users": {}}`)); err != nil {
		t.Fatal(err)
	}
	st, note = openState(sd, stateAddr)
	if st == nil || note != "" {
		t.Fatalf("another address: %v, %q", st, note)
	}
	st.SetActiveRoom("ada", "g")
	mustClose(t, st)
	if p, how, _ := persist.LoadPositions(path, stateAddr); how != persist.Loaded || p.ActiveRoom("ada") != "g" {
		t.Errorf("not replaced: %v", how)
	}
}

// A logout removes the server's directory with state.lock: saving stops,
// so that it does not write the file of another process (as tail).
func TestStateStopsAfterLogout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sd := stateDirFor(t)
		st, _ := openState(sd, stateAddr)
		st.SetActiveRoom("ada", "g")
		synctest.Wait()
		if err := os.RemoveAll(filepath.Dir(statePath(t, sd))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(saveEvery)
		st.SetActiveRoom("ada", "o")
		mustClose(t, st)
		if _, err := os.Stat(filepath.Dir(statePath(t, sd))); !os.IsNotExist(err) {
			t.Errorf("written after a logout: %v", err)
		}
	})
}

// Found by the code review: a write (an fsync, slow on the Pi's SD card)
// never runs on the caller's goroutine, the UI's; Close waits for it.
func TestStateWritesInBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sd := stateDirFor(t)
		st, _ := openState(sd, stateAddr)
		release := make(chan struct{})
		var writes int
		st.write = func(path string, b []byte) error {
			<-release
			writes++
			return persist.WritePrivate(path, b)
		}
		st.SetActiveRoom("ada", "g")
		synctest.Wait() // its write runs, and waits
		done := make(chan struct{})
		go func() {
			st.SetActiveRoom("ada", "o")
			st.SetRead("ada", "g", 5)
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("a change waited for a write")
		}
		close(release)
		mustClose(t, st)
		p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr)
		if p.ActiveRoom("ada") != "o" || p.Rooms("ada")["g"].Read != "5" || writes == 0 {
			t.Errorf("after Close: %q %v, %d writes", p.ActiveRoom("ada"), p.Rooms("ada"), writes)
		}
		// A cursor of 0 forgets the room's (a log that started over, N3).
		st, _ = openState(sd, stateAddr)
		st.SetRead("ada", "g", 0)
		mustClose(t, st)
		if p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr); p.Rooms("ada")["g"].Read != "" {
			t.Errorf("not forgotten: %v", p.Rooms("ada"))
		}
	})
}

// Found by the re-check of the review fixes: writes never overlap, so an
// older snapshot cannot land after a newer one; the change made during a
// slow write is written after it.
func TestStateOneWriteAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sd := stateDirFor(t)
		st, _ := openState(sd, stateAddr)
		release := make(chan struct{})
		started := 0
		st.write = func(path string, b []byte) error {
			started++
			if started == 1 {
				<-release
			}
			return persist.WritePrivate(path, b)
		}
		st.SetActiveRoom("ada", "g")
		synctest.Wait()
		st.SetActiveRoom("ada", "o")
		time.Sleep(3 * saveEvery)
		synctest.Wait()
		if started != 1 {
			t.Fatalf("%d writes at once", started)
		}
		close(release)
		synctest.Wait()
		time.Sleep(saveEvery)
		synctest.Wait()
		if p, _, _ := persist.LoadPositions(statePath(t, sd), stateAddr); p.ActiveRoom("ada") != "o" || started != 2 {
			t.Errorf("active %q, %d writes", p.ActiveRoom("ada"), started)
		}
		mustClose(t, st)
	})
}

func mustClose(t *testing.T, st *uiState) {
	t.Helper()
	if err := st.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// stopTimer drops the pending timer write, so that Close writes. The caller
// sets st.last first: with a zero last the timer has no delay and may have
// run already.
func stopTimer(st *uiState) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
}

// Close returns the final write's error, and nil when nothing changed,
// when this process holds no lock, and after the lock went (a logout).
func TestStateCloseReturnsFinalWriteError(t *testing.T) {
	boom := errors.New("disk full")
	failing := func(string, []byte) error { return boom }

	sd := stateDirFor(t)
	st, _ := openState(sd, stateAddr)
	st.write = failing
	if err := st.Close(); err != nil {
		t.Errorf("nothing changed: %v", err)
	}

	st, _ = openState(sd, stateAddr)
	st.write = failing
	st.last = st.now() // as after a write: the timer waits saveEvery
	st.SetRead("ada", "g", 5)
	stopTimer(st)
	if err := st.Close(); !errors.Is(err, boom) {
		t.Errorf("failed write: %v, want %v", err, boom)
	}

	// No lock: another process saves; this one reports nothing.
	first, _ := openState(sd, stateAddr)
	defer mustClose(t, first)
	second, note := openState(sd, stateAddr)
	if second == nil || note == "" {
		t.Fatalf("%v, %q", second, note)
	}
	second.write = failing
	second.SetRead("ada", "g", 6)
	if err := second.Close(); err != nil {
		t.Errorf("no lock: %v", err)
	}
}

func TestStateCloseAfterLostLock(t *testing.T) {
	sd := stateDirFor(t)
	st, _ := openState(sd, stateAddr)
	st.write = func(string, []byte) error { return errors.New("must not be written") }
	st.last = st.now() // as after a write: the timer waits saveEvery, Close is the one to see the lost lock
	st.SetRead("ada", "g", 5)
	stopTimer(st)
	if err := os.Remove(st.lockPath); err != nil { // a logout
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Errorf("lost lock: %v", err)
	}
}

// F6: an oversized state.json is used as discarded: no note, saving on,
// and the next write replaces it.
func TestStateOversizedFileIsDiscarded(t *testing.T) {
	sd := stateDirFor(t)
	dir, err := persist.EnsureServerDir(sd, stateAddr)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.StateFile(dir)
	big := `{"version":1,"address":"` + stateAddr + `","users":{"ada":{"rooms":{"` +
		strings.Repeat("r", 4<<20) + `":{"read":"1"}}}}}`
	if err := persist.WritePrivate(path, []byte(big)); err != nil {
		t.Fatal(err)
	}
	st, note := openState(sd, stateAddr)
	if st == nil || note != "" {
		t.Fatalf("%v, %q", st, note)
	}
	st.SetRead("ada", "g", 120)
	mustClose(t, st)
	p, how, err := persist.LoadPositions(path, stateAddr)
	if err != nil || how != persist.Loaded || p.Rooms("ada")["g"].Read != "120" {
		t.Errorf("after the write: %v, %v", how, err)
	}
}

// F1: a user id over the limit loses its entry: Close succeeds and the
// file holds the other users.
func TestStateCloseHugeUserDropsItsEntry(t *testing.T) {
	sd := stateDirFor(t)
	st, note := openState(sd, stateAddr)
	if st == nil || note != "" {
		t.Fatalf("%v, %q", st, note)
	}
	st.SetRead("ada", "g", 120)
	st.SetRead(strings.Repeat("u", 4<<20+1), "gg", 120)
	if err := st.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	p, how, err := persist.LoadPositions(statePath(t, sd), stateAddr)
	if err != nil || how != persist.Loaded || p.Rooms("ada")["g"].Read != "120" {
		t.Errorf("after the write: %v, %v", how, err)
	}
}

// F3: an oversized state.json of a newer version is not used nor written
// over, as a small one (TestStateFileRules).
func TestStateOversizedNewerFile(t *testing.T) {
	sd := stateDirFor(t)
	dir, err := persist.EnsureServerDir(sd, stateAddr)
	if err != nil {
		t.Fatal(err)
	}
	path := persist.StateFile(dir)
	big := `{"version":2,"bulk":"` + strings.Repeat("x", 4<<20) + `"}`
	if err := persist.WritePrivate(path, []byte(big)); err != nil {
		t.Fatal(err)
	}
	if st, note := openState(sd, stateAddr); st != nil || !strings.Contains(note, "written by a newer apron-tui") {
		t.Fatalf("%v, %q", st, note)
	}
	if b, _ := os.ReadFile(path); string(b) != big {
		t.Error("the newer file was changed")
	}
}

// N139, N70: the UI's session names the signed-in user_id as live, at a
// sign-in and at a change of identity: a state.json save past the limit
// keeps that user's rooms over another user's copy of them. With no live
// user, or the previous one, each case drops some of the signed-in user's.
func TestStateKeepsSignedInUserRooms(t *testing.T) {
	for _, c := range []struct{ name, change, live string }{
		{"sign-in", "", "ada"},
		{"N70 change", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`, "ada2"},
		// Nothing is copied: only Reads names bob, who has an entry.
		{"another account", `{"you":{"user_id":"bob"}}`, "bob"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			sd := stateDirFor(t)
			store := auth.NewStore(sd)
			acc := auth.Account{Scheme: "token", Token: "tok", UserID: "ada"}
			h, err := store.Lock(t.Context(), srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			err = h.Save(acc)
			h.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			st, note := openState(sd, srv.URL)
			if st == nil || note != "" {
				t.Fatalf("%v, %q", st, note)
			}
			// 30 ids of 70 to 99 KiB, about 2.5 MiB for each user that
			// holds them: ada, old and, in his case, bob.
			var ids []string
			for i := range 30 {
				id := fmt.Sprintf("%02d", i) + strings.Repeat("r", (70+i)<<10)
				ids = append(ids, id)
				st.pos.SetRead("ada", id, "9")
				st.pos.SetRead("old", id, "8")
				if c.live == "bob" {
					st.pos.SetRead("bob", id, "9")
				}
			}
			env := uiEnv{newSession: client.New}
			s := uiServer(env, sd, store, srv.URL, false, nil, func() (*uiState, string) { return st, "" })
			if s.Session == nil {
				t.Fatal(s.Problem)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan struct{})
			go func() { defer close(done); _ = s.Session.Run(ctx) }()
			go func() {
				for range s.Session.Events() {
				}
			}()
			conn := srv.Accept()
			conn.SendServer(`{"apron":11,"auth":["token"],"capabilities":["rooms"]}`)
			a := conn.Expect("auth")
			conn.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			rl := conn.Expect("room_list")
			conn.Reply(rl.ID, `{"joined":[]}`)
			if c.change != "" {
				conn.Notify("user", c.change)
				rl = conn.Expect("room_list")
				conn.Reply(rl.ID, `{"joined":[]}`)
			}
			cancel()
			<-done
			st.SetRead(c.live, "dm", 5) // a change to write on Close
			mustClose(t, st)
			p, how, err := persist.LoadPositions(persist.StateFile(persist.ServerDir(sd, srv.URL)), srv.URL)
			if err != nil || how != persist.Loaded {
				t.Fatalf("%v, %v", how, err)
			}
			got := p.Rooms(c.live)
			for i, id := range ids {
				if got[id].Read != "9" {
					t.Errorf("%s lost room %d (kept %d; old kept %d)", c.live, i, len(got), len(p.Rooms("old")))
					break
				}
			}
		})
	}
}

// N139, N70: CopyUser names the new user_id as live itself: the copy it
// makes may be written before the session asks for that user's Reads.
func TestStateCopyUserNamesNewUserLive(t *testing.T) {
	st, note := openState(stateDirFor(t), stateAddr)
	if st == nil || note != "" {
		t.Fatalf("%v, %q", st, note)
	}
	defer mustClose(t, st)
	st.Reads("ada")
	// 30 ids of 70 to 99 KiB: about 2.5 MiB, 5 MiB once copied. Set on
	// pos, so that no timer writes before the copy.
	for i := range 30 {
		st.pos.SetRead("ada", fmt.Sprintf("%02d", i)+strings.Repeat("r", (70+i)<<10), "9")
	}
	st.mu.Lock()
	st.last = st.now() // the next write waits saveEvery
	st.mu.Unlock()
	st.CopyUser("ada", "ada2")
	stopTimer(st)
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, _, err := st.pos.Snapshot(); err != nil {
		t.Fatal(err)
	}
	if n := len(st.pos.Rooms("ada2")); n != 30 {
		t.Errorf("ada2 kept %d of 30 rooms", n)
	}
}
