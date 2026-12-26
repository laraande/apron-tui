package client

import (
	"log/slog"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The read cursor the server sends (slice M3.8a1, docs/briefs/M3.8a1.md;
// §4.6, N14).

const actServer = `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history","activity"]}`

// actParams is an activity notification's params: user read room up to id.
func actParams(user, room, id string) string {
	return `{"room_id":"` + room + `","from":{"user_id":"` + user + `"},"read_message_id":"` + id + `"}`
}

// cursor sends ada's cursor for room.
func cursor(c *fakeserver.Conn, room, id string) {
	c.Notify("activity", actParams("ada", room, id))
}

// connectAct is connectSaving with the activity capability.
func connectAct(t *testing.T, c *fakeserver.Conn, list string) {
	t.Helper()
	c.SendServer(actServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
	rl := c.Take("room_list", "")
	c.Reply(rl.ID, list)
}

type actSession struct {
	srv   *fakeserver.Server
	h     *harness
	c     *fakeserver.Conn
	saved *memSaved
	log   *lockedBuf
}

// actStart is a session that saves, with the saved cursors reads, whose
// listing names rooms; no history is answered.
func actStart(t *testing.T, reads map[string]store.LogID, list string, mut ...func(*Config)) actSession {
	t.Helper()
	x := actSession{saved: &memSaved{reads: map[string]map[string]store.LogID{"ada": reads}}, log: &lockedBuf{}}
	x.srv = fakeserver.StartMem(t)
	x.h = start(t, x.srv, func(c *Config) {
		tokenSaved(x.saved, x.log)(c)
		for _, f := range mut {
			f(c)
		}
	})
	x.c = x.srv.Accept()
	connectAct(t, x.c, list)
	return x
}

// actLive is actStart with room a recovered: messages 80, 100 and 120 of
// bob, all read (R 120).
func actLive(t *testing.T, reads map[string]store.LogID, mut ...func(*Config)) actSession {
	t.Helper()
	x := actStart(t, reads, listing(roomRec("a", "120", "1")), mut...)
	pageA120(x.c)
	unreads(x.h)
	return x
}

// actDirect is a session on a server with activity only, so that no room
// is listed or tracked and the store drops the least recently used past
// limit rooms.
func actDirect(t *testing.T, limit int) actSession {
	t.Helper()
	return actDirectOn(t, activityServer, limit)
}

// The server frames of actDirect: activity, and with status too.
const (
	activityServer       = `{"apron":11,"auth":["token","guest"],"capabilities":["activity"]}`
	activityStatusServer = `{"apron":11,"auth":["token","guest"],"capabilities":["activity","status"]}`
)

// actDirectOn is actDirect on a server whose frame is server.
func actDirectOn(t *testing.T, server string, limit int) actSession {
	t.Helper()
	x := actSession{saved: &memSaved{}, log: &lockedBuf{}}
	x.srv = fakeserver.StartMem(t)
	x.h = start(t, x.srv, func(c *Config) {
		tokenSaved(x.saved, x.log)(c)
		c.Limits = store.Limits{Rooms: limit}
	})
	x.c = x.srv.Accept()
	x.c.SendServer(server)
	a := x.c.Expect("auth")
	x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
	return x
}

// reconnect drops the connection and lists again.
func (x *actSession) reconnect(t *testing.T, list string) {
	t.Helper()
	x.c.Close()
	x.c = x.srv.Accept()
	connectAct(t, x.c, list)
}

// state is room's R and count in the session; ok false with no R.
func (x *actSession) state(room string) (r store.LogID, count int, ok bool) {
	synctest.Wait()
	onLoop(x.h, func(*loop) {
		if rs := x.h.s.st.reads[room]; rs != nil {
			r, count, ok = rs.r, rs.count, true
		}
	})
	return
}

func (x *actSession) want(t *testing.T, room string, r store.LogID, count int) {
	t.Helper()
	got, n, ok := x.state(room)
	if !ok || got != r || n != count {
		t.Errorf("%s: R %d, %d unread (set %v), want R %d, %d", room, got, n, ok, r, count)
	}
}

func (x *actSession) cursorKept(room string) (top store.LogID, ok bool) {
	synctest.Wait()
	onLoop(x.h, func(*loop) {
		if c := x.h.s.st.cursors[room]; c != nil {
			top, ok = c.top, true
		}
	})
	return
}

func (x *actSession) savedRead(room string) store.LogID {
	synctest.Wait()
	var r store.LogID
	onLoop(x.h, func(*loop) { r = x.h.s.st.savedRead(room) })
	return r
}

// unreadThree brings 130 (a mention), 140 and 150 after R 120.
func unreadThree(c *fakeserver.Conn) {
	c.Notify("message", from("130", "a", "bob", "ada"))
	c.Notify("message", from("140", "a", "bob"))
	c.Notify("message", from("150", "a", "bob"))
}

// C1: a cursor above R moves it, the counts drop to what is above it, and
// it is saved, in a tracked room and in a direct one.
func TestServerCursorMovesR(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		if u := unreads(x.h)["a"]; u.Count != 3 || u.Mentions != 1 {
			t.Fatalf("before: %+v", u)
		}
		cursor(x.c, "a", "140")
		u := unreads(x.h)["a"]
		if u.R != 140 || u.Count != 1 || u.Mentions != 0 || u.Saved != 140 || u.Reset {
			t.Errorf("after: %+v", u)
		}
		if got := x.saved.reads["ada"]["a"]; got != 140 {
			t.Errorf("saved %d", got)
		}
		// A direct room: a thread not opened.
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T"}]}`)
		x.c.Notify("message", from("160", "t", "bob", "ada"))
		x.c.Notify("message", from("170", "t", "bob"))
		if u := unreads(x.h)["t"]; u.Count != 2 {
			t.Fatalf("thread: %+v", u)
		}
		cursor(x.c, "t", "160")
		if u := unreads(x.h)["t"]; u.R != 160 || u.Count != 1 || u.Mentions != 0 {
			t.Errorf("thread after: %+v", u)
		}
		if got := x.saved.reads["ada"]["t"]; got != 160 {
			t.Errorf("thread saved %d", got)
		}
	})
}

// C2, B1: a cursor that comes before the first recovery ends starts the
// count: with none saved, what is after it is unread; with a saved one,
// the later of the two.
func TestServerCursorStartsCount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		saved  store.LogID
		cursor string
		r      store.LogID
		count  int
	}{
		{"new device", 0, "80", 80, 2},
		{"cursor later", 80, "100", 100, 1},
		{"saved later", 100, "80", 100, 1},
		{"above the newest", 80, "200", 200, 0},
		{"saved at the newest", 120, "80", 120, 0},
		{"neither", 0, "", 120, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reads := map[string]store.LogID{}
				if tc.saved != 0 {
					reads["a"] = tc.saved
				}
				x := actStart(t, reads, listing(roomRec("a", "120", "1")))
				if tc.cursor != "" {
					cursor(x.c, "a", tc.cursor)
					synctest.Wait()
				}
				pageA120(x.c)
				x.want(t, "a", tc.r, tc.count)
			})
		})
	}
	// N128: your own message after the start raises it.
	t.Run("own message", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actStart(t, nil, listing(roomRec("a", "120", "1")))
			cursor(x.c, "a", "80")
			synctest.Wait()
			hr := x.c.Take("history", `{"room_id":"a"}`)
			x.c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "ada"), from("120", "a", "bob")))
			x.want(t, "a", 100, 1)
		})
	})
}

// C3: a room's states against a cursor, and each way R is forgotten
// (B7, B11 to B14).
func TestServerCursorStates(t *testing.T) {
	run := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
	}
	run("at or below R stays, saved above the saved one", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "100")
		x.want(t, "a", 120, 0)
		if got := x.savedRead("a"); got != 100 {
			t.Errorf("saved %d", got)
		}
		cursor(x.c, "a", "80")
		x.want(t, "a", 120, 0)
		if got := x.savedRead("a"); got != 100 {
			t.Errorf("saved lowered: %d", got)
		}
	})
	run("lost connection keeps R and the cursor", func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		cursor(x.c, "a", "130")
		x.c.Close()
		x.want(t, "a", 130, 2)
		if top, _ := x.cursorKept("a"); top != 130 {
			t.Errorf("cursor %d", top)
		}
		x.c = x.srv.Accept()
		connectAct(t, x.c, listing(roomRec("a", "150", "1")))
		x.want(t, "a", 130, 2)
	})
	run("recovering: moves now, what comes at or below is read", func(t *testing.T) {
		x := actLive(t, nil)
		x.reconnect(t, listing(roomRec("a", "150", "1")))
		hr := x.c.Take("history", `{"room_id":"a"}`)
		cursor(x.c, "a", "140")
		x.want(t, "a", 140, 0)
		x.c.Reply(hr.ID, page("121", "150", false, "150", "1", from("130", "a", "bob"), from("140", "a", "bob"), from("150", "a", "bob")))
		x.want(t, "a", 140, 1)
	})
	run("no R, waiting on a reconnect", func(t *testing.T) {
		x := actStart(t, nil, listing(roomRec("a", "120", "1")))
		cursor(x.c, "a", "80")
		x.reconnect(t, listing(roomRec("a", "120", "1")))
		if top, _ := x.cursorKept("a"); top != 80 {
			t.Fatalf("cursor %d", top)
		}
		for {
			synctest.Wait()
			hr, ok := x.c.TryTake("history", `{"room_id":"a"}`)
			if !ok {
				break
			}
			x.c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "bob"), from("120", "a", "bob")))
		}
		x.want(t, "a", 80, 2)
	})
	run("a failed recovery: moves, and the retry counts from it", func(t *testing.T) {
		x := actLive(t, nil)
		x.reconnect(t, listing(roomRec("a", "150", "1")))
		hr := x.c.Take("history", `{"room_id":"a"}`)
		x.c.ReplyError(hr.ID, -32603, "db down")
		synctest.Wait()
		cursor(x.c, "a", "140")
		x.want(t, "a", 140, 0)
		x.c.Notify("room_update", `{"updated":[`+roomRec("a", "150", "1")+`]}`)
		hr = x.c.Take("history", `{"room_id":"a"}`)
		x.c.Reply(hr.ID, page("121", "150", false, "150", "1", from("130", "a", "bob"), from("150", "a", "bob")))
		x.want(t, "a", 140, 1)
	})
	run("a direct room, another account", func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T"}]}`)
		x.c.Notify("message", from("160", "t", "bob"))
		x.c.Notify("message", from("170", "t", "bob"))
		cursor(x.c, "t", "160")
		x.want(t, "t", 160, 1)
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		if _, ok := x.cursorKept("t"); ok {
			t.Error("kept for another account")
		}
		x.want(t, "t", 0, 2)
	})
	run("left", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "120")
		x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
		if _, ok := x.cursorKept("a"); ok {
			t.Error("kept after leaving")
		}
		cursor(x.c, "a", "120")
		if _, ok := x.cursorKept("a"); ok {
			t.Error("taken for a room not joined")
		}
	})
	run("not listed", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "120")
		x.reconnect(t, listing())
		if _, ok := x.cursorKept("a"); ok {
			t.Error("kept after a listing without the room")
		}
	})
	run("evicted", func(t *testing.T) {
		x := actDirect(t, 4) // the first by id goes first
		x.c.Notify("message", from("10", "a", "bob"))
		cursor(x.c, "a", "10")
		if top, _ := x.cursorKept("a"); top != 10 {
			t.Fatalf("cursor %d", top)
		}
		for i := range 20 {
			x.c.Notify("message", from(strconv.Itoa(20+i), "o"+strconv.Itoa(i), "bob"))
		}
		if _, ok := x.cursorKept("a"); ok {
			t.Error("kept for a room the store dropped")
		}
		if _, _, ok := x.state("a"); ok {
			t.Error("R kept for a room the store dropped")
		}
	})
	run("another account", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "120")
		x.c.Close()
		x.c = x.srv.Accept()
		x.c.SendServer(actServer)
		a := x.c.Expect("auth")
		x.c.Reply(a.ID, `{"you":{"user_id":"eve"},"token":"t2"}`)
		x.c.Take("room_list", "")
		if _, ok := x.cursorKept("a"); ok {
			t.Error("kept for another account")
		}
	})
	// B14: the log starts over, with the cursor before and after it is
	// found: both are dropped until R starts; a later one counts.
	run("log started over", func(t *testing.T) {
		x := actLive(t, nil)
		x.reconnect(t, listing(roomRec("a", "50", "1")))
		cursor(x.c, "a", "40") // may come before the restart is found
		hr := x.c.Take("history", `{"room_id":"a","before":"50"}`)
		cursor(x.c, "a", "30")
		synctest.Wait()
		if top, _ := x.cursorKept("a"); top != 0 {
			t.Errorf("kept %d", top)
		}
		if got := x.savedRead("a"); got != 0 {
			t.Errorf("saved %d", got)
		}
		x.c.Reply(hr.ID, page("30", "50", false, "50", "1", from("30", "a", "bob"), from("50", "a", "bob")))
		x.want(t, "a", 50, 0)
		x.c.Notify("message", from("60", "a", "bob"))
		x.c.Notify("message", from("70", "a", "bob"))
		cursor(x.c, "a", "60")
		x.want(t, "a", 60, 1)
	})
	run("joined while running starts at the cursor", func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("room_update", `{"joined":[`+roomRec("b", "300", "1")+`]}`)
		hr := x.c.Take("history", `{"room_id":"b"}`)
		cursor(x.c, "b", "200")
		x.c.Reply(hr.ID, page("101", "300", false, "300", "1", from("101", "b", "bob"), from("200", "b", "bob"), from("300", "b", "bob")))
		x.want(t, "b", 200, 1)
	})
	run("direct starts at the later of watermark and cursor, then as a tracked room", func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T","latest_log_id":"200","history_log_id":"1"}]}`)
		cursor(x.c, "t", "150")
		x.c.Notify("message", from("210", "t", "bob"))
		x.want(t, "t", 200, 1)
		if got := x.savedRead("t"); got != 150 {
			t.Errorf("saved %d", got)
		}
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.Reply(hr.ID, page("101", "210", false, "210", "1", from("101", "t", "bob"), from("150", "t", "bob"), from("200", "t", "bob"), from("210", "t", "bob")))
		x.want(t, "t", 150, 2)
	})
	run("direct above its watermark", func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T","latest_log_id":"200","history_log_id":"1"}]}`)
		cursor(x.c, "t", "220")
		x.c.Notify("message", from("210", "t", "bob"))
		x.c.Notify("message", from("230", "t", "bob"))
		x.want(t, "t", 220, 1)
	})
	run("a thread's restart shown by a listing", func(t *testing.T) {
		saved := func(c *Config) {
			c.Saved.(*memSaved).cps = map[string]map[string]store.LogID{"ada": {"t": 100}}
		}
		x := actStart(t, nil, listing(roomRec("a", "120", "1"), tRec("100")), saved)
		pageA120(x.c)
		cursor(x.c, "t", "100")
		x.reconnect(t, listing(roomRec("a", "120", "1"), tRec("40")))
		if _, ok := x.cursorKept("t"); ok {
			t.Error("the old log's cursor kept")
		}
		// Nor saved, where it would outrank the new log's ids; the new
		// log's own cursor counts.
		if got := x.savedRead("t"); got != 0 {
			t.Errorf("the old log's cursor saved: %d", got)
		}
		cursor(x.c, "t", "20")
		if got := x.savedRead("t"); got != 20 {
			t.Errorf("the new log's cursor: saved %d", got)
		}
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.Reply(hr.ID, page("20", "40", false, "40", "1", from("20", "t", "bob"), from("30", "t", "bob"), from("40", "t", "bob")))
		x.want(t, "t", 20, 2)
	})
	run("a restart of a thread that had an R", func(t *testing.T) {
		x := actStart(t, nil, listing(roomRec("a", "120", "1"), tRec("100")), func(c *Config) {
			c.Saved.(*memSaved).cps = map[string]map[string]store.LogID{"ada": {"t": 100}}
		})
		pageA120(x.c)
		x.c.Notify("message", from("130", "t", "bob"))
		x.c.Notify("message", from("140", "t", "bob"))
		cursor(x.c, "t", "130")
		x.want(t, "t", 130, 1)
		x.reconnect(t, listing(roomRec("a", "120", "1"), tRec("40")))
		if _, ok := x.cursorKept("t"); ok {
			t.Error("the old log's cursor kept")
		}
		if got := x.savedRead("t"); got != 0 {
			t.Errorf("the old log's cursor saved: %d", got)
		}
		x.want(t, "t", 130, 1) // R stays
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.Reply(hr.ID, page("20", "40", false, "40", "1", from("20", "t", "bob"), from("30", "t", "bob"), from("40", "t", "bob")))
		// As without a cursor (B14): the listing took 40 as T, so the
		// recovery sees no restart. 140 of the old log is still held and
		// unread, R goes just below it, and the new log's ids below it
		// are read.
		x.want(t, "t", 139, 1)
		x.c.Notify("message", from("50", "t", "bob"))
		x.want(t, "t", 139, 1)
	})
}

// B11: a cursor at which a joined room starts ends its join, as a read
// does; one below what was read of it while direct moves nothing, and does
// not.
func TestServerCursorEndsJoin(t *testing.T) {
	for _, tc := range []struct {
		name      string
		direct    store.LogID // R while direct; 0: none
		cursor    store.LogID
		r         store.LogID
		stillJoin bool
	}{
		{"no cursor", 0, 0, 0, true},
		{"cursor", 0, 150, 150, false},
		{"above the direct R", 100, 150, 150, false},
		{"below the direct R", 200, 150, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &sessionState{userID: "ada", wasLive: true, store: store.New(store.Config{}),
				joined: map[string]bool{"b": true}, tracks: map[string]*track{"b": {phase: PhaseLive}},
				reads: map[string]*readState{}}
			st.store.ApplyMessage([]byte(from("300", "b", "bob")))
			if tc.direct != 0 {
				st.reads["b"] = &readState{r: tc.direct, direct: true}
			}
			if tc.cursor != 0 {
				st.serverRead("b", tc.cursor)
			}
			st.settle("b")
			if rs := st.reads["b"]; rs.r != tc.r || rs.joined != tc.stillJoin {
				t.Errorf("R %d, joined %v, want %d, %v", rs.r, rs.joined, tc.r, tc.stillJoin)
			}
		})
	}
}

// B14: a room joined while running whose log starts over before its R
// started drops its cursor and starts at 0, as does a cursor meanwhile.
func TestServerCursorJoinedRestart(t *testing.T) {
	st := &sessionState{userID: "ada", wasLive: true, store: store.New(store.Config{}),
		joined: map[string]bool{"b": true}, tracks: map[string]*track{"b": {phase: PhaseLive}}}
	st.store.ApplyMessage([]byte(from("300", "b", "bob")))
	st.serverRead("b", 300)
	st.store.ResetRoom("b")
	st.restartRead("b")
	st.serverRead("b", 250)
	st.store.ApplyMessage([]byte(from("30", "b", "bob")))
	st.store.ApplyMessage([]byte(from("50", "b", "bob")))
	st.settle("b")
	if rs := st.reads["b"]; rs.r != 0 || rs.count != 2 {
		t.Errorf("R %d, %d unread, want 0, 2", rs.r, rs.count)
	}
	st.serverRead("b", 30)
	if rs := st.reads["b"]; rs.r != 30 || rs.count != 1 {
		t.Errorf("a later cursor: R %d, %d unread", rs.r, rs.count)
	}
}

// C4: the orders of events of the brief's table.
func TestServerCursorOrders(t *testing.T) {
	run := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
	}
	run("a message then the cursor at it", func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("message", from("130", "a", "bob"))
		x.want(t, "a", 120, 1)
		cursor(x.c, "a", "130")
		x.want(t, "a", 130, 0)
	})
	run("the cursor then the message", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "130")
		x.c.Notify("message", from("130", "a", "bob"))
		x.want(t, "a", 130, 0)
	})
	run("a read not applied yet, a cursor below", func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		unreads(x.h)
		cursor(x.c, "a", "130")
		x.h.read("ada", "a", 150)
		x.want(t, "a", 150, 0)
		cursor(x.c, "a", "140")
		x.want(t, "a", 150, 0)
	})
	run("a cursor above, then the late read", func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		unreads(x.h)
		cursor(x.c, "a", "150")
		x.h.read("ada", "a", 130)
		x.want(t, "a", 150, 0)
		if got := x.savedRead("a"); got != 150 {
			t.Errorf("saved %d", got)
		}
	})
	run("two cursors, the older last", func(t *testing.T) {
		x := actStart(t, nil, listing(roomRec("a", "120", "1")))
		cursor(x.c, "a", "100")
		cursor(x.c, "a", "80")
		synctest.Wait()
		pageA120(x.c)
		x.want(t, "a", 100, 1)
	})
	run("the same cursor twice", func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "120")
		cursor(x.c, "a", "120")
		x.want(t, "a", 120, 0)
		n := 0
		for _, l := range x.log.lines(t) {
			if l["msg"] == "cursor-received" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d lines", n)
		}
	})
}

// C4, B7: in any order of cursors, reads and messages in a room that stays
// tracked, R never moves back and ends at the greatest of them.
func TestServerCursorProperty(t *testing.T) {
	for seed := range uint64(200) {
		rng := rand.New(rand.NewPCG(seed, 1))
		st := &sessionState{userID: "ada", wasLive: true, store: store.New(store.Config{}),
			tracks: map[string]*track{"a": {phase: PhaseLive}}, savedState: savedState{saved: &memSaved{}}}
		st.loadSaved("", false)
		st.store.SetTracked("a", true)
		st.store.ApplyMessage([]byte(from("10", "a", "bob")))
		s := &Session{}
		sync := func() { s.syncUnread(st, func(Event) {}) }
		sync()
		last, top := st.reads["a"].r, st.reads["a"].r
		msg := store.LogID(10)
		var ops []string
		for range 30 {
			id := store.LogID(1 + rng.IntN(int(msg)+20))
			switch rng.IntN(3) {
			case 0:
				msg += store.LogID(1 + rng.IntN(5))
				ops = append(ops, "message "+msg.String())
				st.store.ApplyMessage([]byte(from(msg.String(), "a", "bob")))
			case 1:
				ops = append(ops, "cursor "+id.String())
				st.serverRead("a", id)
				top = max(top, id)
			case 2:
				ops = append(ops, "read "+id.String())
				s.Read("ada", "a", id, st.epoch("a"))
				top = max(top, id)
			}
			sync()
			r := st.reads["a"].r
			if r < last || r != top {
				t.Fatalf("seed %d: R %d after %d, greatest %d: %v", seed, r, last, top, ops)
			}
			last = r
			want := 0
			st.store.Unread("a", r, "ada", func(store.LogID, bool) { want++ })
			if st.reads["a"].count != want {
				t.Fatalf("seed %d: count %d, want %d: %v", seed, st.reads["a"].count, want, ops)
			}
		}
	}
}

// C5: the counts are the same after a reconnect, and after a restart with
// the saved cursor.
func TestCountsSurviveReconnectAndRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mentions := func(x *actSession) (n int) {
			synctest.Wait()
			onLoop(x.h, func(*loop) { n = x.h.s.st.reads["a"].mentions })
			return
		}
		x := actLive(t, nil)
		unreadThree(x.c)
		x.c.Notify("message", from("160", "a", "bob", "ada"))
		cursor(x.c, "a", "130")
		before := unreads(x.h)["a"]
		if before.Count != 3 || before.Mentions != 1 || before.R != 130 {
			t.Fatalf("before: %+v", before)
		}
		x.reconnect(t, listing(roomRec("a", "160", "1")))
		x.want(t, "a", 130, 3)
		if n := mentions(&x); n != 1 {
			t.Errorf("%d mentions after the reconnect", n)
		}
		// A new process with the saved cursor.
		y := actStart(t, x.saved.reads["ada"], listing(roomRec("a", "160", "1")))
		hr := y.c.Take("history", `{"room_id":"a"}`)
		y.c.Reply(hr.ID, page("80", "160", false, "160", "1", from("120", "a", "bob"), from("130", "a", "bob", "ada"), from("140", "a", "bob"), from("150", "a", "bob"), from("160", "a", "bob", "ada")))
		y.want(t, "a", 130, 3)
		if n := mentions(&y); n != 1 {
			t.Errorf("%d mentions after the restart", n)
		}
	})
}

// C6: a missed message at or below the cursor rings nothing after a
// reconnect; a room joined while running rings only for what is above it.
func TestServerCursorRings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		collect(x.h)
		x.reconnect(t, listing(roomRec("a", "150", "1")))
		hr := x.c.Take("history", `{"room_id":"a"}`)
		cursor(x.c, "a", "150")
		x.c.Reply(hr.ID, page("121", "150", false, "150", "1", from("130", "a", "bob", "ada"), from("150", "a", "bob", "ada")))
		if n := eventsOf[Notify](collect(x.h)); len(n) != 0 {
			t.Errorf("rang %+v", n)
		}
		// Each room's messages have their own ids.
		for _, tc := range []struct {
			room, first, last, cursor string
			rings                     int
		}{
			{"b", "200", "300", "300", 0},
			{"c", "400", "500", "400", 1},
		} {
			x.c.Notify("room_update", `{"joined":[`+roomRec(tc.room, tc.last, "1")+`]}`)
			hr := x.c.Take("history", `{"room_id":"`+tc.room+`"}`)
			cursor(x.c, tc.room, tc.cursor)
			x.c.Reply(hr.ID, page(tc.first, tc.last, false, tc.last, "1", from(tc.first, tc.room, "bob", "ada"), from(tc.last, tc.room, "bob", "ada")))
			if n := eventsOf[Notify](collect(x.h)); len(n) != tc.rings {
				t.Errorf("%s: rang %+v, want %d", tc.room, n, tc.rings)
			}
		}
	})
}

// C6: after a first recovery that failed, the next one's messages ring
// once when the count did not start below what the room held (a cursor at
// its head, or none), and nothing when a cursor started it lower: they may
// have come while apron-tui was closed (N96, F3).
func TestServerCursorRingsAfterFailedRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, cursor string
		rings        int
	}{{"none", "", 1}, {"at the head", "120", 1}, {"below it", "80", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := actStart(t, nil, listing(roomRec("a", "120", "1")))
				hr := x.c.Take("history", `{"room_id":"a"}`)
				if tc.cursor != "" {
					cursor(x.c, "a", tc.cursor)
				}
				x.c.ReplyError(hr.ID, -32603, "db down")
				synctest.Wait()
				collect(x.h)
				x.reconnect(t, listing(roomRec("a", "150", "1")))
				hr = x.c.Take("history", `{"room_id":"a"}`)
				x.c.Reply(hr.ID, page("80", "150", false, "150", "1", from("80", "a", "bob"), from("120", "a", "bob"), from("150", "a", "bob", "ada")))
				n := eventsOf[Notify](collect(x.h))
				if len(n) != tc.rings {
					t.Fatalf("rang %+v, want %d", n, tc.rings)
				}
				if tc.rings == 1 && (!n[0].Missed || n[0].Why&WhyMention == 0) {
					t.Errorf("rang %+v", n[0])
				}
			})
		})
	}
}

// B9: a live message rings as always, also at or below the cursor, where
// it is read as it comes, and above it.
func TestServerCursorRingsLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		cursor(x.c, "a", "130")
		collect(x.h)
		x.c.Notify("message", from("130", "a", "bob", "ada"))
		if n := eventsOf[Notify](collect(x.h)); len(n) != 1 {
			t.Errorf("at the cursor: rang %+v", n)
		}
		x.want(t, "a", 130, 0)
		collect(x.h)
		x.c.Notify("message", from("140", "a", "bob", "ada"))
		if n := eventsOf[Notify](collect(x.h)); len(n) != 1 {
			t.Errorf("above the cursor: rang %+v", n)
		}
	})
}

// ignoredActivity sends params, which are not your cursor for a joined
// room: nothing changes, is kept or is logged.
func ignoredActivity(t *testing.T, params string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("room_update", `{"updated":[`+roomRec("n", "140", "1")+`]}`)
		unreadThree(x.c)
		unreads(x.h)
		x.c.Notify("activity", params)
		x.want(t, "a", 120, 3)
		onLoop(x.h, func(*loop) {
			if len(x.h.s.st.cursors) != 0 {
				t.Errorf("kept %v", x.h.s.st.cursors)
			}
		})
		if l := find(x.log.lines(t), "cursor-received", nil); l != nil {
			t.Errorf("logged %v", l)
		}
	})
}

// C7: what is not your cursor for a joined room changes nothing, nor does
// one from an earlier user_id of the account.
func TestServerCursorIgnored(t *testing.T) {
	for name, params := range map[string]string{
		"another user": actParams("bob", "a", "140"),
		"not held":     actParams("ada", "zz", "140"),
		"no room":      `{"from":{"user_id":"ada"},"read_message_id":"140"}`,
		"bad id":       actParams("ada", "a", "0140"),
		"number id":    `{"room_id":"a","from":{"user_id":"ada"},"read_message_id":140}`,
		"typing only":  `{"room_id":"a","from":{"user_id":"ada"},"typing":8}`,
		"bad params":   `[]`,
	} {
		t.Run(name, func(t *testing.T) { ignoredActivity(t, params) })
	}
	t.Run("no capability", TestN181_ActivityWithoutCapabilityIgnored)
	t.Run("not joined", TestN182_ServerCursorOfRoomNotJoinedIgnored)
	t.Run("no from", TestN183_ServerCursorWithoutFromIgnored)
	t.Run("earlier user_id", TestN70_ServerCursorOfFormerUserID)
}

// N181, B10: activity from a server that does not list it is ignored.
func TestN181_ActivityWithoutCapabilityIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", from("130", "a", "bob"))
		c.Notify("activity", actParams("ada", "a", "130"))
		if u := unreads(h)["a"]; u.R != 100 || u.Count != 1 {
			t.Errorf("%+v", u)
		}
	})
}

// N182, B10: with rooms, a cursor for a room held and not joined is
// ignored.
func TestN182_ServerCursorOfRoomNotJoinedIgnored(t *testing.T) {
	ignoredActivity(t, actParams("ada", "n", "140"))
}

// N183, B6: a cursor with no from, or one that names no user, is ignored.
func TestN183_ServerCursorWithoutFromIgnored(t *testing.T) {
	for name, params := range map[string]string{
		"no from":    `{"room_id":"a","read_message_id":"140"}`,
		"null from":  `{"room_id":"a","from":null,"read_message_id":"140"}`,
		"no user_id": `{"room_id":"a","from":{},"read_message_id":"140"}`,
		"empty":      actParams("", "a", "140"),
	} {
		t.Run(name, func(t *testing.T) { ignoredActivity(t, params) })
	}
}

// N184, B9: a cursor that names no message the room holds is taken and
// saved as it is, one past the newest included.
func TestN184_ServerCursorOfUnknownMessageTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		cursor(x.c, "a", "135") // between two messages
		x.want(t, "a", 135, 2)
		cursor(x.c, "a", "500")
		x.want(t, "a", 500, 0)
		if got := x.savedRead("a"); got != 500 {
			t.Errorf("saved %d", got)
		}
		x.c.Notify("message", from("400", "a", "bob"))
		x.want(t, "a", 500, 0) // a later message up to it is read
		x.c.Notify("message", from("510", "a", "bob"))
		x.want(t, "a", 500, 1)

		// After a restart too: what came while closed. A live message
		// counts from the newest held until the cursor is sent again.
		y := actStart(t, x.saved.reads["ada"], listing(roomRec("a", "420", "1")))
		hr := y.c.Take("history", `{"room_id":"a"}`)
		y.c.Reply(hr.ID, page("400", "420", false, "420", "1", from("400", "a", "bob"), from("420", "a", "bob")))
		y.want(t, "a", 420, 0)
		y.c.Notify("message", from("430", "a", "bob"))
		y.want(t, "a", 420, 1)
		cursor(y.c, "a", "500")
		y.want(t, "a", 500, 0)
	})
	// An old log's cursor that comes after the listing that shows the
	// restart of a thread not opened looks like any other: it is kept.
	t.Run("after a thread's restart", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actStart(t, nil, listing(roomRec("a", "120", "1"), tRec("100")), func(c *Config) {
				c.Saved.(*memSaved).cps = map[string]map[string]store.LogID{"ada": {"t": 100}}
			})
			pageA120(x.c)
			x.reconnect(t, listing(roomRec("a", "120", "1"), tRec("40")))
			cursor(x.c, "t", "100")
			if top, _ := x.cursorKept("t"); top != 100 {
				t.Errorf("kept %d", top)
			}
			if got := x.savedRead("t"); got != 100 {
				t.Errorf("saved %d", got)
			}
		})
	})
}

// N70, B6: only the current user_id's cursor is yours: one under an earlier
// user_id of the account changes nothing, is not kept and is not logged.
func TestN70_ServerCursorOfFormerUserID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		unreadThree(x.c)
		x.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "150", "1")))
		x.c.Notify("activity", actParams("ada", "a", "150"))
		x.want(t, "a", 120, 3)
		if top, ok := x.cursorKept("a"); ok {
			t.Errorf("kept %d", top)
		}
		if l := find(x.log.lines(t), "cursor-received", nil); l != nil {
			t.Errorf("logged %v", l)
		}
		x.c.Notify("activity", actParams("ada2", "a", "140"))
		x.want(t, "a", 140, 1)
		if top, _ := x.cursorKept("a"); top != 140 {
			t.Errorf("the new user_id's: kept %d", top)
		}
	})
}

// C8, B3: a mention an edit added at or below R stays until drawn.
func TestServerCursorEditedMention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil)
		x.c.Notify("message", edit("100", "130", "a", "bob", "ada"))
		x.c.Notify("message", from("140", "a", "bob"))
		cursor(x.c, "a", "140")
		u := unreads(x.h)["a"]
		if u.R != 140 || u.Count != 1 || u.Mentions != 1 || u.Edited != 100 {
			t.Fatalf("after the cursor: %+v", u)
		}
		x.h.s.ReadEdited("a", 100, x.h.epoch("a"))
		if u := unreads(x.h)["a"]; u.Count != 0 || u.Edited != 0 {
			t.Errorf("after drawn: %+v", u)
		}
	})
}

// C9, B4, B14: the changed mark of a thread not opened.
func TestServerCursorThreads(t *testing.T) {
	run := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
	}
	// live is threadLive with the activity capability.
	live := func(t *testing.T, cps map[string]store.LogID) actSession {
		t.Helper()
		x := actStart(t, nil, listing(roomRec("a", "120", "1"), tRec("100")), func(c *Config) {
			c.Saved.(*memSaved).cps = map[string]map[string]store.LogID{"ada": cps}
		})
		pageA120(x.c)
		collect(x.h)
		return x
	}
	run("clears at or above the newest change", func(t *testing.T) {
		x := live(t, map[string]store.LogID{"t": 100})
		x.c.Notify("message", from("130", "t", "bob"))
		if got := threadMarks(x.h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatal(got)
		}
		cursor(x.c, "t", "129") // below the newest change
		if got := threadMarks(x.h); len(got) != 0 {
			t.Fatal(got)
		}
		cursor(x.c, "t", "130")
		if got := threadMarks(x.h); !slices.Equal(got, []string{"t=false"}) {
			t.Fatal(got)
		}
		if got := checkpointSets(x.saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T not saved: %v", got)
		}
		// A later message shows it again; one at or below the kept cursor
		// does not.
		x.c.Notify("message", from("140", "t", "bob"))
		if got := threadMarks(x.h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatal(got)
		}
		cursor(x.c, "t", "200")
		threadMarks(x.h)
		x.c.Notify("message", from("150", "t", "bob"))
		if got := threadMarks(x.h); len(got) != 0 {
			t.Errorf("below the kept cursor: %v", got)
		}
	})
	run("an edit after the last message read stays", func(t *testing.T) {
		x := live(t, map[string]store.LogID{"t": 100})
		x.c.Notify("message", from("130", "t", "bob"))
		x.c.Notify("message", edit("130", "140", "t", "bob"))
		threadMarks(x.h)
		cursor(x.c, "t", "130")
		if got := threadMarks(x.h); len(got) != 0 {
			t.Errorf("cleared: %v", got)
		}
	})
	run("no T yet", func(t *testing.T) {
		x := actStart(t, nil, listing(roomRec("a", "120", "1"), tRec("100")))
		cursor(x.c, "t", "50")
		pageA120(x.c)
		if got := threadMarks(x.h); len(got) != 0 {
			t.Errorf("marked: %v", got)
		}
	})
	run("opened later counts from the cursor", func(t *testing.T) {
		x := live(t, map[string]store.LogID{"t": 100})
		cursor(x.c, "t", "81")
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.Reply(hr.ID, page("61", "99", false, "100", "1", from("61", "t", "bob"), from("81", "t", "bob"), from("99", "t", "bob")))
		x.want(t, "t", 81, 1)
	})
	run("restarted log shows a new message", func(t *testing.T) {
		x := live(t, map[string]store.LogID{"t": 100})
		cursor(x.c, "t", "500")
		x.reconnect(t, listing(roomRec("a", "120", "1"), tRec("40")))
		collect(x.h)
		x.c.Notify("message", from("50", "t", "bob"))
		if got := threadMarks(x.h); !slices.Equal(got, []string{"t=true"}) {
			t.Errorf("marks %v", got)
		}
	})
}

// C13, B5, B6: the lines of reads.log.
func TestServerCursorLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actStart(t, nil, listing(roomRec("a", "120", "1")))
		cursor(x.c, "a", "80")
		synctest.Wait()
		pageA120(x.c)
		cursor(x.c, "a", "100")
		cursor(x.c, "a", "90")
		x.c.Notify("activity", actParams("bob", "a", "120"))
		x.reconnect(t, listing(roomRec("a", "50", "1")))
		hr := x.c.Take("history", `{"room_id":"a","before":"50"}`)
		cursor(x.c, "a", "40")
		cursor(x.c, "a", "40") // dropped again: no line
		synctest.Wait()
		// R starts at 50; then a dropped cursor that comes again is
		// applied, and has its line.
		x.c.Reply(hr.ID, page("30", "50", false, "50", "1", from("30", "a", "bob"), from("50", "a", "bob")))
		cursor(x.c, "a", "40")
		cursor(x.c, "a", "40")
		synctest.Wait()
		var got []string
		for _, l := range x.log.lines(t) {
			if l["msg"] != "cursor-received" {
				continue
			}
			n := func(k string) string { return strconv.Itoa(int(l[k].(float64))) }
			got = append(got, l["room"].(string)+" "+n("id")+" "+n("from")+" "+n("to")+" "+l["outcome"].(string))
			for k := range l {
				switch k {
				case "time", "level", "msg", "run", "room", "id", "from", "to", "outcome":
				default:
					t.Errorf("field %q", k)
				}
			}
		}
		want := []string{"a 80 0 0 held", "a 100 80 100 moved", "a 90 100 100 already-there", "a 40 0 0 dropped", "a 40 50 50 already-there"}
		if !slices.Equal(got, want) {
			t.Errorf("lines %q, want %q", got, want)
		}
		if find(x.log.lines(t), "r-set", map[string]any{"room": "a", "server": float64(80), "saved": float64(80)}) == nil {
			t.Error("no r-set with server")
		}
	})
}

// C14, B13: the cursors kept are those of rooms the store holds, however
// many rooms a server names.
func TestServerCursorsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const limit = 4
		x := actLive(t, nil, func(c *Config) { c.Limits = store.Limits{Rooms: limit} })
		for i := range 100 {
			cursor(x.c, "r"+strconv.Itoa(i), "5")
		}
		for i := range 100 {
			id := "j" + strconv.Itoa(i)
			x.c.Notify("room_update", `{"joined":[`+roomRec(id, "1", "1")+`]}`)
			cursor(x.c, id, "1")
		}
		synctest.Wait()
		onLoop(x.h, func(*loop) {
			for room := range x.h.s.st.cursors {
				if _, held := x.h.s.st.store.Room(room); !held {
					t.Errorf("%s kept, not held", room)
				}
			}
			// Of 100 joined rooms past the limit the store holds a few.
			if n, held := len(x.h.s.st.cursors), len(x.h.s.st.store.RoomIDs(false)); n > held || held > 50 {
				t.Errorf("%d cursors, %d rooms", n, held)
			}
		})
	})
	// The cursor of a room the store drops later goes with it.
	synctest.Test(t, func(t *testing.T) {
		const limit = 4
		x := actDirect(t, limit)
		for i := range 100 {
			id := "d" + strconv.Itoa(i)
			x.c.Notify("message", from(strconv.Itoa(10+i), id, "bob"))
			cursor(x.c, id, strconv.Itoa(10+i))
		}
		synctest.Wait()
		onLoop(x.h, func(*loop) {
			if n := len(x.h.s.st.cursors); n == 0 || n > limit {
				t.Errorf("%d cursors, want 1 to %d", n, limit)
			}
			for room := range x.h.s.st.cursors {
				if _, held := x.h.s.st.store.Room(room); !held {
					t.Errorf("%s kept, not held", room)
				}
			}
		})
	})
}

// C16, B15: a cursor during the paging back for the count does not add
// pages; the count at its end is from the cursor.
func TestServerCursorDuringFill(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actLive(t, nil, func(c *Config) { c.PageCap = func(string) int { return 3 } })
		x.reconnect(t, listing(roomRec("a", "1000", "500")))
		hr := x.c.Take("history", `{"room_id":"a","before":"1000"}`)
		x.c.Reply(hr.ID, page("801", "1000", true, "1000", "500", m("900", "900", "a")))
		hr = x.c.Take("history", `{"room_id":"a","before":"800"}`)
		cursor(x.c, "a", "900")
		x.c.Reply(hr.ID, page("601", "800", true, "1000", "500", m("700", "700", "a")))
		hr = x.c.Take("history", `{"room_id":"a","before":"600"}`)
		x.c.Reply(hr.ID, page("500", "600", false, "1000", "500", m("550", "550", "a")))
		noRequest(t, x.c, "history")
		x.want(t, "a", 900, 0)
	})
}

// C15, B10: whatever the params, a cursor is kept only as a valid ID for a
// room the store holds.
func FuzzActivity(f *testing.F) {
	f.Add(actParams("ada", "a", "140"))
	f.Add(actParams("bob", "a", "140"))
	f.Add(`{"room_id":"a","from":{"user_id":"ada","name":5},"read_message_id":"140","typing":"x"}`)
	f.Add(`{"room_id":"a","from":null,"read_message_id":null}`)
	f.Add(`{"room_id":1,"from":[],"read_message_id":{}}`)
	f.Add(`{"room_id":"a","from":{"user_id":"ada"},"read_message_id":"99999999999999999999"}`)
	f.Add(`[]`)
	f.Add("")
	// M3.9b1, C16: typing, in each shape.
	f.Add(`{"room_id":"a","from":{"user_id":"bob","name":"Bob"},"typing":8}`)
	f.Add(`{"room_id":"a","from":{"user_id":"bob","name":{}},"typing":1e999}`)
	f.Add(`{"room_id":"a","from":{"user_id":"bob"},"typing":-0.0}`)
	f.Add(`{"room_id":"a","from":{"user_id":"ada"},"typing":8}`)
	f.Fuzz(func(t *testing.T, params string) {
		st := &sessionState{userID: "ada", store: store.New(store.Config{})}
		st.store.ApplyMessage([]byte(from("10", "a", "bob")))
		l := &loop{s: &Session{}, st: st, store: st.store, state: Live, server: &proto.Server{Capabilities: []string{"activity"}}}
		l.s.log = slog.New(slog.DiscardHandler)
		l.activity(proto.Frame{Method: proto.MethodActivity, Params: []byte(params)})
		for room, c := range st.cursors {
			if room != "a" || c.top <= 0 {
				t.Fatalf("kept %q %+v from %q", room, c, params)
			}
		}
		n := 0
		for room, list := range st.typing.rooms {
			n += len(list)
			if room != "a" || len(list) > MaxTypingRoom {
				t.Fatalf("%q: %d typists from %q", room, len(list), params)
			}
			for _, ty := range list {
				if ty.uid == "" || ty.uid == "ada" || len(ty.uid) > MaxTypistIDBytes || time.Until(ty.until) > MaxTypingTime {
					t.Fatalf("typist %+v from %q", ty, params)
				}
			}
		}
		if n != st.typing.n || n > MaxTyping {
			t.Fatalf("%d typists, counted %d, from %q", n, st.typing.n, params)
		}
	})
}
