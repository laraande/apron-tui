package client

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The second widening (F13 to F19): own joins, the listing order, a
// repeated left, a cut tracked room, read state, the store's eviction.

func loopRows(h *harness) []string {
	var out []string
	synctest.Wait()
	onLoop(h, func(l *loop) {
		for id := range l.st.side.rows {
			out = append(out, id)
		}
	})
	slices.Sort(out)
	return out
}

// fillTo3 fills the sidebar of start3 (a, b) with c.
func fillTo3(t *testing.T, h *harness, c *fakeserver.Conn) {
	t.Helper()
	c.Notify("room_update", `{"joined":[`+roomRec("c", "100", "1")+`]}`)
	collect(h)
	if got := loopRows(h); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Fatalf("rows %v", got)
	}
}

// F13: a join and a create of this session get a row past the limit, in
// either order of the result and the room_update, and leave the rooms
// not joined; the watched room gets one too.
func TestRoomListOwnJoinAndCreatePastLimit(t *testing.T) {
	for _, updateFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("updateFirst=", updateFirst), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c, _ := start3(t, "")
				fillTo3(t, h, c)
				for _, id := range []string{"a", "b", "c"} {
					recoverRoom(t, c, id)
				}
				onLoop(h, func(l *loop) {
					l.st.side.nj.rooms = []NotJoinedRoom{{ID: "x"}, {ID: "z"}, {ID: "w"}}
				})
				if _, err := h.s.JoinRoom("x"); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				f := c.Take("room_join", "")
				upd := `{"joined":[` + roomRec("x", "100", "1") + `]}`
				if updateFirst {
					c.Notify("room_update", upd)
					c.Reply(f.ID, `{}`)
				} else {
					c.Reply(f.ID, `{}`)
					c.Notify("room_update", upd)
				}
				collect(h)
				recoverRoom(t, c, "x")
				if _, err := h.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: new("T")}}); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				synctest.Wait()
				f = c.Take("room_set", "")
				upd = `{"joined":[` + roomRec("z", "100", "1") + `]}`
				if updateFirst {
					c.Notify("room_update", upd)
					c.Reply(f.ID, `{"room_id":"z"}`)
				} else {
					c.Reply(f.ID, `{"room_id":"z"}`)
					c.Notify("room_update", upd)
				}
				collect(h)
				if got := loopRows(h); !slices.Equal(got, []string{"a", "b", "c", "x", "z"}) {
					t.Errorf("rows %v, want the own rooms past the limit", got)
				}
				onLoop(h, func(l *loop) {
					t.Logf("tracks %v queue %v running %d heads %v phase %v", len(l.st.tracks), l.queue, l.running, l.heads["z"], l.phase("z"))
				})
				recoverRoom(t, c, "z")
				// A room refused, then watched, gets its row and recovery.
				c.Notify("room_update", `{"joined":[`+roomRec("w", "100", "1")+`]}`)
				collect(h)
				if got := loopRows(h); slices.Contains(got, "w") {
					t.Fatalf("w has a row: %v", got)
				}
				h.s.Watch("w")
				collect(h)
				recoverRoom(t, c, "w")
				if got := loopRows(h); !slices.Contains(got, "w") {
					t.Errorf("rows %v, want the watched room", got)
				}
				onLoop(h, func(l *loop) {
					if n := len(l.st.side.nj.rooms); n != 0 {
						t.Errorf("not joined %v, want none: all three are joined", l.st.side.nj.rooms)
					}
				})
			})
		})
	}
}

// A refused joined room is taken out of the rooms not joined too.
func TestRoomListRefusedRoomLeavesNotJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := start3(t, "")
		fillTo3(t, h, c)
		onLoop(h, func(l *loop) { l.st.side.nj.rooms = []NotJoinedRoom{{ID: "d"}, {ID: "q"}} })
		c.Notify("room_update", `{"joined":[`+roomRec("d", "100", "1")+`]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if got := l.st.side.nj.rooms; len(got) != 1 || got[0].ID != "q" {
				t.Errorf("not joined %v, want q only", got)
			}
		})
	})
}

// recoverRoom answers the room's first history request with an empty page.
func recoverRoom(t *testing.T, c *fakeserver.Conn, id string) {
	t.Helper()
	hr := c.Take("history", `{"room_id":"`+id+`"}`)
	c.Reply(hr.ID, page("", "", false, "100", "1"))
}

func put(sb *sidebar, ids ...string) {
	for _, id := range ids {
		sb.put(Room{ID: id})
	}
}

func idsOf(rs []Room) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.ID)
	}
	return out
}

// F14: the watched room, then the rooms with a row, then the listing's
// order; a repeated id counts once; no thread without its parent.
func TestRoomListListingOrder(t *testing.T) {
	sb := sidebar{max: 4}
	put(&sb, "h1", "h2")
	listing := rooms("n1", "n2", "h1", "n1", "n3", "h2", "w")
	kept, rowless := sb.capListing(listing, "w")
	if got := idsOf(kept); !slices.Equal(got, []string{"n1", "h1", "h2", "w"}) {
		t.Errorf("kept %v, want w, the held rooms, then n1", got)
	}
	if !slices.Equal(rowless, []string{"n2", "n3"}) {
		t.Errorf("rowless %v", rowless)
	}
	// Repeats count once: three rooms named four times fit the limit.
	sb = sidebar{max: 3}
	kept, rowless = sb.capListing(rooms("a", "a", "a", "b", "c", "c"), "")
	if len(kept) != 3 || len(rowless) != 0 {
		t.Errorf("kept %v rowless %v", idsOf(kept), rowless)
	}
	// The watched room is not added twice when the listing repeats it.
	sb = sidebar{max: 2}
	kept, _ = sb.capListing(rooms("a", "w", "b", "w", "c"), "w")
	if got := idsOf(kept); !slices.Equal(got, []string{"a", "w"}) {
		t.Errorf("kept %v", got)
	}
	// A thread comes with its parent, the parent first; with no room for
	// both it stays out; a parent refused takes it along.
	th := Room{ID: "t", Parent: "p"}
	sb = sidebar{max: 3}
	kept, _ = sb.capListing([]Room{{ID: "x1"}, th, {ID: "p"}, {ID: "x2"}}, "")
	if got := idsOf(kept); !slices.Equal(got, []string{"x1", "t", "p"}) {
		t.Errorf("kept %v, want the thread with its parent", got)
	}
	sb = sidebar{max: 2}
	kept, rowless = sb.capListing([]Room{{ID: "x1"}, th, {ID: "p"}}, "")
	if got := idsOf(kept); !slices.Equal(got, []string{"x1", "p"}) || !slices.Equal(rowless, []string{"t"}) {
		t.Errorf("kept %v rowless %v, want no thread without room for its parent", got, rowless)
	}
	sb = sidebar{max: 2}
	kept, _ = sb.capListing([]Room{th, {ID: "x1"}, {ID: "x2"}, {ID: "p"}}, "")
	if got := idsOf(kept); !slices.Equal(got, []string{"t", "p"}) {
		t.Errorf("kept %v, want the thread's parent kept first with it", got)
	}
}

// F14: a room_update gives a thread a row only while its parent has one.
func TestRoomListUpdateThreadNeedsParent(t *testing.T) {
	joined := map[string]bool{"p": true}
	now := func(id string) bool { return joined[id] }
	sb := sidebar{max: 3}
	put(&sb, "a", "b")
	// Parent and thread named together: one slot only.
	refused := sb.admit([]Room{{ID: "t", Parent: "p"}, {ID: "p"}}, nil, "", now)
	if !refused["t"] || refused["p"] {
		t.Errorf("refused %v: the parent takes the one slot, first, and its thread has none", refused)
	}
	sb = sidebar{max: 4}
	put(&sb, "a", "b")
	refused = sb.admit([]Room{{ID: "t", Parent: "p"}, {ID: "p"}}, nil, "", now)
	if len(refused) != 0 {
		t.Errorf("refused %v, want both: two slots", refused)
	}
	// A parent joined with no row: its thread gets none.
	sb = sidebar{max: 5}
	refused = sb.admit([]Room{{ID: "t", Parent: "p"}}, nil, "", now)
	if !refused["t"] {
		t.Errorf("refused %v, want the thread of a parent with no row", refused)
	}
	// A parent not joined (nothing known of it): as before.
	refused = sb.admit([]Room{{ID: "t", Parent: "q"}}, nil, "", now)
	if len(refused) != 0 {
		t.Errorf("refused %v", refused)
	}
}

// F15: a frame that repeats a left 1,000 times frees one row, not 1,000.
func TestRoomListRepeatedLeftFreesOneRow(t *testing.T) {
	sb := sidebar{max: 3}
	put(&sb, "a", "b", "c")
	var joined []Room
	left := make([]string, 1000)
	for i := range left {
		left[i] = "a"
	}
	for i := range 1000 {
		joined = append(joined, Room{ID: fmt.Sprint("n", i)})
	}
	refused := sb.admit(joined, left, "", func(string) bool { return false })
	if n := len(joined) - len(refused); n != 1 {
		t.Errorf("%d rooms admitted, want the one row a left frees", n)
	}
	sb.update(slices.DeleteFunc(slices.Clone(joined), func(r Room) bool { return refused[r.ID] }), nil, left)
	if len(sb.rows) > 3 {
		t.Errorf("%d rows past the limit 3", len(sb.rows))
	}
}

// cutScenario runs a reconnect whose listing cuts the tracked room cut
// (the own room x holds a slot past the limit): a has a live record
// gets a live record before the listing, b recovered to 100, c waits for its recovery. It returns the
// harness and the new connection.
func cutScenario(t *testing.T, cut string) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3} }, nil)
	c := srv.Accept()
	connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1")), nil)
	collect(h)
	c.Take("history", `{"room_id":"a"}`)
	hb := c.Take("history", `{"room_id":"b"}`)
	c.Reply(hb.ID, page("", "", false, "100", "1"))
	c.Notify("room_update", `{"joined":[`+roomRec("c", "100", "1")+`]}`)
	collect(h)
	c.Take("history", `{"room_id":"c"}`)
	if _, err := h.s.JoinRoom("x"); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	f := c.Take("room_join", "")
	c.Notify("room_update", `{"joined":[`+roomRec("x", "100", "1")+`]}`)
	c.Reply(f.ID, `{}`)
	collect(h)
	c.Take("history", `{"room_id":"x"}`)
	applied(h)
	c.Close()
	c = srv.Accept()
	order := []string{"a", "b", "c"}
	order = append(slices.DeleteFunc(order, func(s string) bool { return s == cut }), cut)
	var recs []string
	for _, id := range append([]string{"x"}, order...) {
		recs = append(recs, roomRec(id, "100", "1"))
	}
	// a live record before the listing is buffered (P-B1).
	connect(t, c, listing(recs...), func() { c.Notify("message", m("150", "150", "a")) })
	collect(h)
	return srv, h, c
}

// F16: a tracked room that a relisting leaves without a row keeps what
// it holds: its buffered records apply, its tip stays, and kept again it
// recovers from C.
func TestRoomListCutTrackedRoomKeepsBufferAndTip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := cutScenario(t, "a")
		if got := loopRows(h); slices.Contains(got, "a") {
			t.Fatalf("rows %v: a should be cut", got)
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(150); !ok {
				t.Error("the buffered record of the cut room was dropped")
			}
		})
		if _, ok := tracksOf(h)["a"]; ok {
			t.Error("a still tracked")
		}
		_ = c
	})
	synctest.Test(t, func(t *testing.T) {
		_, h, c := cutScenario(t, "b")
		if got := loopRows(h); slices.Contains(got, "b") {
			t.Fatalf("rows %v: b should be cut", got)
		}
		if tip := tipOf(t, h, "b"); tip.Hi != 100 {
			t.Errorf("tip %+v, want it kept", tip)
		}
		// A row freed, then a listing that keeps b: it recovers from C.
		c.Notify("room_update", `{"left":[{"room_id":"c"}]}`)
		collect(h)
		c.Close()
		c = connectAgain(t, h, c)
		if got := loopRows(h); !slices.Contains(got, "b") {
			t.Fatalf("rows %v", got)
		}
		c.Take("history", `{"room_id":"b","after":"101","before":"130"}`)
	})
}

// connectAgain reconnects, listing b, x and a.
func connectAgain(t *testing.T, h *harness, old *fakeserver.Conn) *fakeserver.Conn {
	t.Helper()
	srv := h.srv
	c := srv.Accept()
	connect(t, c, listing(roomRec("x", "100", "1"), roomRec("a", "100", "1"), roomRec("b", "130", "1")), nil)
	collect(h)
	return c
}

// F17: a room refused at one listing and kept by the next is a listed
// room, not one joined while running.
func TestRoomListRefusedThenKeptReadsAsListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 2} }, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("d", "100", "1")), nil)
		collect(h)
		onLoop(h, func(l *loop) {
			if !l.st.listedRooms["d"] {
				t.Error("d, joined with no row, is not noted as listed")
			}
			if l.st.tracks["d"] != nil {
				t.Error("d tracked")
			}
		})
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		collect(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("b", "100", "1"), roomRec("d", "100", "1")), nil)
		collect(h)
		c.Take("history", `{"room_id":"d"}`)
		onLoop(h, func(l *loop) {
			if l.st.joined["d"] {
				t.Error("d is taken as joined while running")
			}
		})
	})
}

// F18: RoomsListed names every joined room and the ones without a row;
// see TestRoomListFullListingCapped. A probe's partial listing names the
// rooms the sidebar holds (F4).

// F19, C25: 10,000 room_updates joining one room each, limit 100: the
// store, the rows and the session's per-room state stay near the limit; a
// dropped room that a later listing keeps starts again from its record.
func TestRoomListJoinedFloodBoundsStoreAndSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 100} }, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		collect(h)
		c.Take("history", `{"room_id":"a"}`)
		for i := range 10000 {
			c.Notify("room_update", `{"joined":[`+roomRec(fmt.Sprint(1000+i), "100", "1")+`]}`)
			if i%1000 == 0 {
				collect(h)
			}
		}
		collect(h)
		var n int
		inspect(h, func(s *store.Store) { n = len(s.RoomIDs(false)) })
		if n > 120 {
			t.Errorf("%d rooms in the store, want about the limit 100", n)
		}
		onLoop(h, func(l *loop) {
			if len(l.st.side.rows) > 100 {
				t.Errorf("%d rows", len(l.st.side.rows))
			}
			if len(l.heads) > 120 {
				t.Errorf("%d heads", len(l.heads))
			}
			if len(l.st.threadNewest)+len(l.st.threadSent)+len(l.st.limits) > 110 {
				t.Errorf("per-room state: %d %d %d", len(l.st.threadNewest), len(l.st.threadSent), len(l.st.limits))
			}
		})
		// A room dropped from the store, named by a later listing that
		// keeps it, is first listed again: a row, a recovery from the record.
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("1000", "100", "1")), nil)
		collect(h)
		c.Take("history", `{"room_id":"1000"}`)
	})
}

// F19: a joined room with no row that the store drops goes as a room not
// joined does, with its messages.
func TestStoreDropsJoinedRoomsWithoutRow(t *testing.T) {
	s := store.New(store.Config{Limits: store.Limits{Rooms: 2}})
	s.SetJoined("a", true)
	for i := range 40 {
		id := fmt.Sprint("r", i)
		s.SetJoined(id, true)
		s.SetRowless(id, true)
	}
	rep := s.Evict()
	// Past the limit, the newest few stay: one refused just now may be a
	// room the user joined.
	if len(rep.Dropped) == 0 || len(s.RoomIDs(false)) > 2+16 || !s.Joined("r39") || s.Joined("r0") {
		t.Errorf("dropped %d, rooms %v", len(rep.Dropped), s.RoomIDs(false))
	}
	if !s.Joined("a") {
		t.Error("the room with a row was dropped")
	}
}

// N161, C27: a later server frame that drops rooms: the rows stay, a
// room_update is ignored, and the Debug line comes again on a new
// connection.
func TestN161_LaterServerFrameDropsRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		var log syncBuffer
		h := startWith(t, srv, func(c *Config) { c.Log = debugLog(&log) }, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		collect(h)
		c.Take("history", `{"room_id":"a"}`)
		c.SendServer(plainServer)
		c.Notify("room_update", `{"joined":[`+roomRec("x", "100", "1")+`],"left":[{"room_id":"a"}]}`)
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		collect(h)
		if got := loopRows(h); !slices.Equal(got, []string{"a"}) {
			t.Errorf("rows %v, want a kept", got)
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Room("x"); ok || !s.Joined("a") {
				t.Error("the ignored room_update changed the store")
			}
		})
		if n := strings.Count(log.String(), "room_update ignored"); n != 1 {
			t.Errorf("%d lines, want 1", n)
		}
		c.Close()
		c = srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		collect(h)
		c.Notify("room_update", `{"joined":[`+roomRec("y", "100", "1")+`]}`)
		collect(h)
		if n := strings.Count(log.String(), "room_update ignored"); n != 2 {
			t.Errorf("%d lines after a new connection, want 2", n)
		}
	})
}

// DESIGN §5.7: another account's listing gives no room of the previous
// account's own joins a row past the limit, and starts with no dropped
// rooms (found by the code review: newAccount kept own, so a guest's
// joins were kept ahead of the rooms with a row).
func TestRoomListNewAccountForgetsOwnRooms(t *testing.T) {
	sb := sidebar{max: 2}
	put(&sb, "h1", "h2")
	sb.ownJoin("x")
	sb.dropped, sb.droppedMore = map[string]bool{"d": true}, true
	sb.newAccount()
	kept, rowless := sb.capListing(rooms("n1", "x", "h1", "h2"), "")
	if got := idsOf(kept); !slices.Equal(got, []string{"h1", "h2"}) {
		t.Errorf("kept %v, want the rooms with a row, not the previous account's own join", got)
	}
	if !slices.Equal(rowless, []string{"n1", "x"}) {
		t.Errorf("rowless %v", rowless)
	}
	if len(sb.dropped) != 0 || sb.droppedMore {
		t.Errorf("dropped %v, more %v after another account", sb.dropped, sb.droppedMore)
	}
}
