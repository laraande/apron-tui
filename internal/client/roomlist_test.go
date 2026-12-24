package client

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// rowsOf is a RoomList's rows as "id:flags", flags among t (Tracked), r
// (Ready), f (Failed), c (Changed).
func rowsOf(rl RoomList) []string {
	var out []string
	for _, r := range rl.Rooms {
		f := ""
		for _, x := range []struct {
			on bool
			c  string
		}{{r.Tracked, "t"}, {r.Ready, "r"}, {r.Failed, "f"}, {r.Changed, "c"}} {
			if x.on {
				f += x.c
			}
		}
		out = append(out, r.ID+":"+f)
	}
	return out
}

// marksOf is rowsOf for a RoomMarks, which says no tracking.
func marksOf(rm RoomMarks) []string {
	var out []string
	for _, r := range rm.Rooms {
		f := ""
		for _, x := range []struct {
			on bool
			c  string
		}{{r.Ready, "r"}, {r.Failed, "f"}, {r.Changed, "c"}} {
			if x.on {
				f += x.c
			}
		}
		out = append(out, r.ID+":"+f)
	}
	return out
}

// sent is what sb sends now: its RoomList, or none.
func sent(sb *sidebar) []RoomList {
	var out []RoomList
	sb.send(func(e Event) { out = append(out, e.(RoomList)) })
	return out
}

// sidebarRows is sb's rows, as rowsOf gives them.
func sidebarRows(t *testing.T, sb *sidebar) []string {
	t.Helper()
	sb.sent, sb.dirty = RoomList{Listed: !sb.listed}, true // send it whatever it holds
	got := sent(sb)
	if len(got) != 1 {
		t.Fatalf("sent %d RoomLists", len(got))
	}
	return rowsOf(got[0])
}

// A full listing replaces the rooms, sorted by room_id; a room listed
// before keeps its marks. docs/DESIGN.md §5.2 step 6.
func TestRoomListFullListingReplaces(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "b", Tracked: true}, {ID: "a", Tracked: true}}, false)
	sb.recovered("a")
	sb.threadChanged("b", true)
	sb.listing([]Room{{ID: "c", Tracked: true}, {ID: "a", Title: "A", Tracked: true}}, false)
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:tr", "c:t"}) {
		t.Errorf("rows %v", got)
	}
	if !sb.listed || sb.rows["a"].Title != "A" {
		t.Errorf("listed %v, a %+v", sb.listed, sb.rows["a"])
	}
}

// N6: a partial listing (a history request without room_id) adds the
// rooms it names and keeps the others as they are.
func TestN6_PartialListingAddsRooms(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "a", Title: "kept"}}, true)
	sb.listing([]Room{{ID: "a", Title: "new title"}, {ID: "b"}}, true)
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:", "b:"}) {
		t.Errorf("rows %v", got)
	}
	if sb.listed || sb.rows["a"].Title != "kept" {
		t.Errorf("listed %v, a %+v", sb.listed, sb.rows["a"])
	}
}

// A room_update (§4.2.3): joined adds, updated changes only a room
// joined (marks kept), left removes.
func TestRoomListUpdate(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "a", Tracked: true}, {ID: "b"}}, false)
	sb.recoveryFailed("a")
	sb.update([]Room{{ID: "j", Tracked: true}}, []Room{{ID: "a", Title: "A", Tracked: true}, {ID: "x"}}, []string{"b"})
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:trf", "j:t"}) {
		t.Errorf("rows %v", got)
	}
	if sb.rows["a"].Title != "A" {
		t.Errorf("a %+v", sb.rows["a"])
	}
}

// N39 in room_update: a room in both joined and left is left, and no
// RoomList shows it.
func TestN39_LeftWinsInRoomUpdateRoomList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"y","log_id":"101","title":"Y"},{"room_id":"z","log_id":"101","title":"Z"}],"left":[{"room_id":"y"}]}`)
		rls := eventsOf[RoomList](collect(h))
		if len(rls) != 1 || !slices.Equal(rowsOf(rls[0]), []string{"a:tr", "z:t"}) {
			t.Errorf("room lists %+v", rls)
		}
	})
}

// Rooms are learned from messages while the server has no rooms, or went
// live without a listing (§3.4, N62); not from a notice, nor an invalid
// id, nor before the listing of a server with rooms.
func TestRoomListLearnsFromMessages(t *testing.T) {
	var sb sidebar
	sb.server(&proto.Server{Capabilities: []string{"rooms", "history"}})
	sb.message(ChangeNew, "early", "")
	sb.state(Live) // N62: the listing was refused
	sb.message(ChangeNew, "late", "Late")
	sb.message(ChangeNotice, "notice", "")
	sb.message(ChangeNew, "bad id", "")
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"late:"}) || sb.rows["late"].Title != "Late" {
		t.Errorf("rows %v", got)
	}
	sb = sidebar{}
	sb.server(&proto.Server{Capabilities: []string{"history"}})
	sb.message(ChangeEdited, "r", "")
	sb.message(ChangeNew, "r", "a title that comes later")
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"r:"}) || sb.rows["r"].Title != "" {
		t.Errorf("rows %v, r %+v", got, sb.rows["r"])
	}
}

// A sign-out empties the rooms; a connection that goes live without a
// listing (N62), and a server frame without history (P-M3), leave every
// room direct.
func TestRoomListSignOutAndUntrack(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "a", Tracked: true}}, false)
	sb.state(Live)
	sb.server(&proto.Server{Capabilities: []string{"rooms"}})
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:"}) {
		t.Errorf("history removed: %v", got)
	}
	sb.listing([]Room{{ID: "a", Tracked: true}}, false)
	sb.state(Backoff)
	sb.state(Connecting)
	if sb.listed {
		t.Error("listed on a new connection")
	}
	sb.state(Live)
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:"}) {
		t.Errorf("live without a listing: %v", got)
	}
	sb.state(SignedOut)
	if got := sidebarRows(t, &sb); len(got) != 0 || sb.listed {
		t.Errorf("signed out: %v, listed %v", got, sb.listed)
	}
}

// Ready and Failed: a recovery makes a room ready; a failure too, and
// marks it failed until a recovery completes. Another account brings
// back the … of a room that did not fail, and its threads' marks go
// (docs/DESIGN.md §5.7).
func TestRoomListReadyAcrossAccounts(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "x", Tracked: true}, {ID: "y", Tracked: true}, {ID: "t"}}, false)
	sb.recoveryFailed("x")
	sb.recovered("y")
	sb.threadChanged("t", true)
	sb.threadChanged("gone", true) // not a row: nothing
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"t:c", "x:trf", "y:tr"}) {
		t.Errorf("rows %v", got)
	}
	sb.newAccount()
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"t:", "x:trf", "y:t"}) {
		t.Errorf("another account: %v", got)
	}
	sb.recovered("x")
	sb.newAccount()
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"t:", "x:t", "y:t"}) {
		t.Errorf("after x recovered: %v", got)
	}
}

// A RoomList is sent only when it differs from the last one sent; People
// count by what they hold.
func TestRoomListSentWhenChanged(t *testing.T) {
	var sb sidebar
	if got := sent(&sb); len(got) != 0 {
		t.Errorf("no rooms: %+v", got)
	}
	people := func() *People { return &People{Known: true, Others: []Person{{UserID: "bob", Name: "Bob"}}} }
	sb.listing([]Room{{ID: "dm", Private: true, People: people()}}, false)
	if got := sent(&sb); len(got) != 1 || !got[0].Listed {
		t.Errorf("listed: %+v", got)
	}
	sb.update(nil, []Room{{ID: "dm", Private: true, People: people()}}, nil)
	sb.recovered("nothing")
	if got := sent(&sb); len(got) != 0 {
		t.Errorf("the same again: %+v", got)
	}
	sb.update(nil, []Room{{ID: "dm", Private: true, People: &People{Known: true}}}, nil)
	if got := sent(&sb); len(got) != 1 {
		t.Errorf("people changed: %+v", got)
	}
}

// The listing's RoomList comes before Live, with each room as the
// session tracks it; its recovery makes it ready; a reconnect keeps the
// marks; a sign-out sends no rooms before it says so.
func TestRoomListAcrossConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), tRec("100")), nil)
		evs := collect(h)
		at := slices.IndexFunc(evs, func(e Event) bool { _, ok := e.(RoomList); return ok })
		live := slices.IndexFunc(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == Live })
		if at < 0 || live < at {
			t.Fatalf("RoomList at %d, Live at %d", at, live)
		}
		if rl := evs[at].(RoomList); !rl.Listed || !slices.Equal(rowsOf(rl), []string{"a:t", "t:"}) {
			t.Errorf("listing %+v", rl)
		}
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		got := collect(h)
		if rms := eventsOf[RoomMarks](got); len(eventsOf[RoomList](got)) != 0 || len(rms) != 1 || !slices.Equal(marksOf(rms[0]), []string{"a:r"}) {
			t.Errorf("recovered %+v", got)
		}
		c.Close()
		evs = collect(h)
		rls := eventsOf[RoomList](evs)
		if len(rls) != 1 || rls[0].Listed || !slices.Equal(rowsOf(rls[0]), []string{"a:tr", "t:"}) {
			t.Errorf("connection lost: %+v", rls)
		}
		c = srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.ReplyError(rl.ID, -32001, "no rooms for you")
		evs = nil
		for e := range h.events { // until Run ends
			evs = append(evs, e)
		}
		at = slices.IndexFunc(evs, func(e Event) bool { rl, ok := e.(RoomList); return ok && len(rl.Rooms) == 0 })
		out := slices.IndexFunc(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == SignedOut })
		if at < 0 || out < at {
			t.Errorf("empty RoomList at %d, SignedOut at %d", at, out)
		}
	})
}

// N62: a room_list answered unsupported goes live without a listing: the
// rooms of the last connection stay, direct, sent before Live; and the
// rooms are learned from messages.
func TestN62_UnsupportedListingUntracksRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.ReplyError(rl.ID, -32601, "no")
		evs := collect(h)
		live := slices.IndexFunc(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == Live })
		var last RoomList
		for _, e := range evs[:max(live, 0)] {
			if rl, ok := e.(RoomList); ok {
				last = rl
			}
		}
		if live < 0 || last.Listed || !slices.Equal(rowsOf(last), []string{"a:r"}) {
			t.Errorf("before Live (at %d): %+v", live, last)
		}
		c.Notify("message", m("200", "200", "b"))
		rls := eventsOf[RoomList](collect(h))
		if len(rls) != 1 || !slices.Equal(rowsOf(rls[0]), []string{"a:r", "b:"}) {
			t.Errorf("learned %+v", rls)
		}
	})
}

// Another account brings back the … of the tracked rooms, before the
// sign-in says so; the same account under a new user_id keeps them (N70).
func TestRoomListAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"new":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		if got := collect(h); len(eventsOf[RoomList](got)) != 0 || len(eventsOf[RoomMarks](got)) != 0 {
			t.Errorf("same account: %+v", got)
		}
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		evs := collect(h)
		if got := marksBefore(evs, func(e Event) bool { _, ok := e.(IdentityChanged); return ok }); !slices.Equal(got, []string{"a:"}) {
			t.Errorf("marks before IdentityChanged %v: %v", got, evs)
		}
	})
}

// The ◦ of a thread with news past T comes as Changed (M3.1a B3).
func TestRoomListThreadChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		collect(h)
		c.Notify("message", from("130", "t", "bob"))
		got := collect(h)
		if rms := eventsOf[RoomMarks](got); len(eventsOf[RoomList](got)) != 0 || len(rms) != 1 || !slices.Contains(marksOf(rms[0]), "t:c") {
			t.Errorf("events %+v", got)
		}
	})
}

// seedA is the rooms a sidebar showed: room a, tracked and recovered, of
// a full listing.
var seedA = RoomList{Rooms: []RoomRow{{Room: Room{ID: "a", Tracked: true}, Ready: true}}, Listed: true}

// untilEnd is h's events until Run ends.
func untilEnd(h *harness) []Event {
	var evs []Event
	for e := range h.events {
		evs = append(evs, e)
	}
	return evs
}

// A new session seeded with the rooms the sidebar shows goes on from
// them: its new connection is not listed, and a sign-out before its first
// listing sends no rooms before it says so (docs/DESIGN.md §3).
func TestRoomListSeededSignOutBeforeListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) { s.SeedRooms(seedA) })
		c := srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.ReplyError(a.ID, -32001, "no")
		evs := untilEnd(h)
		rls := eventsOf[RoomList](evs)
		if len(rls) != 2 || rls[0].Listed || !slices.Equal(rowsOf(rls[0]), []string{"a:tr"}) || rls[1].Listed || len(rls[1].Rooms) != 0 {
			t.Fatalf("room lists %+v", rls)
		}
		at := slices.IndexFunc(evs, func(e Event) bool { rl, ok := e.(RoomList); return ok && len(rl.Rooms) == 0 })
		out := slices.IndexFunc(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == SignedOut })
		if out < at {
			t.Errorf("empty RoomList at %d, SignedOut at %d", at, out)
		}
	})
}

// On a server without rooms, a seeded session adds a room learned from a
// message to the rooms it was seeded with (§3.4).
func TestRoomListSeededLearnsBesideSeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) {
			s.SeedRooms(RoomList{Rooms: []RoomRow{{Room: Room{ID: "a"}, Ready: true}}})
		})
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		collect(h)
		c.Notify("message", m("200", "200", "b"))
		rls := eventsOf[RoomList](collect(h))
		if len(rls) != 1 || !slices.Equal(rowsOf(rls[0]), []string{"a:r", "b:"}) {
			t.Errorf("learned %+v", rls)
		}
	})
}

// A session seeded for the same user, as a sign-in again from the app
// makes it, keeps a room's ready mark through its first listing, as one
// session does across a reconnect: the room shows no … again while it
// catches up (docs/DESIGN.md §3).
func TestRoomListSeededListingKeepsReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) { s.SeedRooms(seedA) })
		c := srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Expect("room_list")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		evs := collect(h)
		last, ok := lastBefore(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == Live })
		if !ok || !last.Listed || !slices.Equal(rowsOf(last), []string{"a:tr"}) {
			t.Errorf("after the listing: %+v (found %v)", last, ok)
		}
	})
}

// SeedRooms after Run does nothing.
func TestSeedRoomsAfterRun(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_ = s.Run(ctx)
	s.SeedRooms(seedA)
	if s.seed != nil {
		t.Errorf("seeded after Run: %+v", s.seed)
	}
}

// marksBefore is the marks of the RoomMarks of evs before the first event
// that is, with no RoomList among them.
func marksBefore(evs []Event, is func(Event) bool) []string {
	var out []string
	for _, e := range evs {
		if is(e) {
			return out
		}
		switch e := e.(type) {
		case RoomList:
			return nil
		case RoomMarks:
			out = append(out, marksOf(e)...)
		}
	}
	return nil // no event that is
}

// lastBefore is the last RoomList of evs before the first event that is, or
// all of them when none is.
func lastBefore(evs []Event, is func(Event) bool) (RoomList, bool) {
	var last RoomList
	found := false
	for _, e := range evs {
		if is(e) {
			break
		}
		if rl, ok := e.(RoomList); ok {
			last, found = rl, true
		}
	}
	return last, found
}

// N6: the rooms a probe finds on a server with history and without rooms
// reach the RoomList before the partial listing says so, a room named only
// by its record too.
func TestN6_ProbeRoomsReachRoomList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.Reply(hp.ID, strings.Replace(page("", "", false, "110", "1"), `{"messages":[]`, `{"messages":[],"rooms":[`+roomRec("r", "110", "1")+`]`, 1))
		evs := collect(h)
		rl, ok := lastBefore(evs, func(e Event) bool { _, ok := e.(RoomsListed); return ok })
		if !ok || rl.Listed || !slices.Equal(rowsOf(rl), []string{"r:"}) || rl.Rooms[0].Title != "R" {
			t.Errorf("before the listing: %+v (%v)", rl, evs)
		}
	})
}

// A reconnect whose sign-in is another user's brings back the … of the
// tracked rooms before SignedIn says so (docs/DESIGN.md §5.7).
func TestRoomListReconnectAsAnotherUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		collect(h)
		c.Close()
		c = srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"bob"}}`)
		c.Take("room_list", "")
		evs := collect(h)
		// The list of the lost connection comes first; the marks follow it.
		at := max(slices.IndexFunc(evs, func(e Event) bool { _, ok := e.(ServerChanged); return ok }), 0)
		if got := marksBefore(evs[at:], func(e Event) bool { _, ok := e.(SignedIn); return ok }); !slices.Equal(got, []string{"a:"}) {
			t.Errorf("marks before SignedIn %v: %+v", got, evs)
		}
	})
}

// P-M3: a later server frame without history leaves every room direct,
// sent before ServerChanged.
func TestRoomListServerFrameWithoutHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		collect(h)
		c.SendServer(roomsServer)
		evs := collect(h)
		rl, ok := lastBefore(evs, func(e Event) bool { _, ok := e.(ServerChanged); return ok })
		if !ok || !slices.Equal(rowsOf(rl), []string{"a:r"}) {
			t.Errorf("before ServerChanged: %+v (%v)", rl, evs)
		}
	})
}

// A failed recovery makes its room ready and failed, sent before the
// failure; a recovery that completes clears failed.
func TestRoomListRecoveryFailedThenRecovered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		evs := collect(h)
		// The list of the listing comes first; the failure's marks follow it.
		failed := func(e Event) bool { rr, ok := e.(RoomRecovery); return ok && rr.Phase == PhaseFailed }
		if at := slices.IndexFunc(evs, failed); at < 1 || !slices.Equal(marksBefore(evs[at-1:], failed), []string{"a:rf"}) {
			t.Errorf("before the failure: %v", evs)
		}
		h.s.Retry("a")
		hr = c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		evs = collect(h)
		if got := marksBefore(evs, func(e Event) bool { _, ok := e.(RoomRecovered); return ok }); !slices.Equal(got, []string{"a:r"}) {
			t.Errorf("before RoomRecovered: %v (%v)", got, evs)
		}
	})
}

// A sidebar nothing changed since its last send does not build the
// RoomList again: send does nothing, even when sent no longer matches.
func TestRoomListSendCleanDoesNothing(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "a"}}, false)
	if got := sent(&sb); len(got) != 1 {
		t.Fatalf("listed: %+v", got)
	}
	sb.message(ChangeNew, "a", "") // listed: nothing learned
	sb.recovered("nothing")
	sb.threadChanged("nothing", true)
	sb.update(nil, nil, []string{"nothing"})
	sb.sent = RoomList{} // would differ, if it were built
	if got := sent(&sb); len(got) != 0 || sb.dirty {
		t.Errorf("clean: %+v, dirty %v", got, sb.dirty)
	}
}

// Messages that change no room send no RoomList.
func TestRoomListMessagesChangeNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		collect(h)
		for _, id := range []string{"110", "111", "112"} {
			c.Notify("message", m(id, id, "a"))
		}
		evs := collect(h)
		if n := len(eventsOf[MessageApplied](evs)); n != 3 {
			t.Fatalf("%d messages applied", n)
		}
		if rls := eventsOf[RoomList](evs); len(rls) != 0 {
			t.Errorf("room lists %+v", rls)
		}
	})
}

// On a server without rooms, the rooms learned from messages stop at the
// store's room limit (Limits.Rooms), seeded rooms counted: a message from
// a room past it adds no row, and the log says so once (docs/DESIGN.md
// §4.6). Without the cap a hostile server sending messages from 100 000
// room ids grows the list, and the sort of each RoomList, without bound.
func TestRoomListLearnedRoomsCapped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		var log syncBuffer
		h := startWith(t, srv, func(c *Config) {
			c.Limits = store.Limits{Rooms: 3}
			c.Log = slog.New(slog.NewJSONHandler(&log, nil))
		}, func(s *Session) {
			s.SeedRooms(RoomList{Rooms: []RoomRow{{Room: Room{ID: "a"}, Ready: true}}})
		})
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		collect(h)
		for i := range 5 {
			id := fmt.Sprint(200 + i)
			c.Notify("message", m(id, id, fmt.Sprintf("r%d", i)))
		}
		var last []string
		if rls := eventsOf[RoomList](collect(h)); len(rls) > 0 {
			last = rowsOf(rls[len(rls)-1])
		}
		if !slices.Equal(last, []string{"a:r", "r0:", "r1:"}) {
			t.Errorf("last room list %v, want the seeded room and two learned", last)
		}
		const line = `"msg":"rooms learned without a listing reached the limit; later rooms are not listed","limit":3`
		if n := strings.Count(log.String(), line); n != 1 {
			t.Errorf("%d limit lines, want 1; log:\n%s", n, log.String())
		}
	})
}

func syncLog() (*slog.Logger, *syncBuffer) {
	b := &syncBuffer{}
	return slog.New(slog.NewJSONHandler(b, nil)), b
}

// The cap is the store's room limit, and its default when Limits.Rooms is
// zero (5 000); a refused room logs once.
func TestRoomListLearnedCapDefault(t *testing.T) {
	lg, buf := syncLog()
	sb := sidebar{log: lg}
	for i := range 5001 {
		sb.message(ChangeNew, fmt.Sprintf("r%05d", i), "")
	}
	if len(sb.rows) != 5000 {
		t.Fatalf("%d rows, want the default 5000", len(sb.rows))
	}
	sb.message(ChangeNew, "more", "")
	if n := strings.Count(buf.String(), `"limit":5000`); n != 1 {
		t.Errorf("%d limit lines, want 1", n)
	}
}

// After a sign-out and a new sign-in, the first room refused logs the
// limit line once again: in the sidebar a sign-out empties (state
// SignedOut), and through the session, signed out on a connection and
// signed in again by the session that takes it over.
func TestRoomListLearnedCapLogsAgainAfterSignOut(t *testing.T) {
	t.Run("sidebar", func(t *testing.T) {
		lg, buf := syncLog()
		sb := sidebar{log: lg, max: 1}
		for _, id := range []string{"a", "b", "c"} {
			sb.message(ChangeNew, id, "")
		}
		sb.state(SignedOut)
		for _, id := range []string{"x", "y", "z"} {
			sb.message(ChangeNew, id, "")
		}
		if n := strings.Count(buf.String(), "reached the limit"); n != 2 {
			t.Errorf("%d limit lines, want one before the sign-out and one after", n)
		}
		if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"x:"}) {
			t.Errorf("rows %v", got)
		}
	})
	t.Run("session", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			var log syncBuffer
			h := start(t, srv, func(c *Config) {
				c.Limits = store.Limits{Rooms: 1}
				c.Log = slog.New(slog.NewJSONHandler(&log, nil))
			})
			signIn := func() *fakeserver.Conn {
				c := srv.Accept()
				c.SendServer(plainServer)
				c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
				return c
			}
			c := signIn()
			for i := range 3 {
				id := fmt.Sprint(200 + i)
				c.Notify("message", m(id, id, fmt.Sprintf("r%d", i)))
			}
			collect(h)
			const line = "reached the limit"
			if n := strings.Count(log.String(), line); n != 1 {
				t.Fatalf("%d limit lines before the sign-out, want 1", n)
			}
			c.Close()
			h.nextBackoff()
			n := srv.Accept()
			n.SendServer(plainServer)
			n.ReplyError(n.Expect("auth").ID, proto.CodeDenied, "signed out")
			h.waitState(SignedOut)
			h.runEnded()

			h2 := adopt(t, h)
			c = signIn()
			for i := range 3 {
				id := fmt.Sprint(300 + i)
				c.Notify("message", m(id, id, fmt.Sprintf("s%d", i)))
			}
			collect(h2)
			if n := strings.Count(log.String(), line); n != 2 {
				t.Errorf("%d limit lines, want one before the sign-out and one after; log:\n%s", n, log.String())
			}
			h2.cancel()
			h2.runEnded()
		})
	})
}

// N62: the rows of an earlier listing count toward the limit; a full
// listing keeps at most the limit (brief fix-joined-rooms-cap).
func TestN62_LearnedCapCountsListedRows(t *testing.T) {
	lg, _ := syncLog()
	sb := sidebar{log: lg, max: 2, hasRooms: true}
	sb.listing([]Room{{ID: "a"}, {ID: "b"}}, false)
	sb.state(Backoff)
	sb.state(Live) // live without a listing: learns
	sb.message(ChangeNew, "c", "")
	if got := sidebarRows(t, &sb); !slices.Equal(got, []string{"a:", "b:"}) {
		t.Errorf("rows %v", got)
	}
	var many []Room
	for i := range 5 {
		many = append(many, Room{ID: fmt.Sprintf("j%d", i)})
	}
	kept, _ := sb.capListing(many, "", nil)
	sb.listing(kept, false)
	if len(sb.rows) != 2 {
		t.Errorf("full listing: %d rows, want the limit 2", len(sb.rows))
	}
}

// A partial listing adds rows up to the limit and returns those held.
func TestRoomListPartialListingCapped(t *testing.T) {
	lg, buf := syncLog()
	sb := sidebar{log: lg, max: 2}
	sb.put(Room{ID: "a"})
	kept := sb.listing([]Room{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}}, true)
	if !slices.Equal(kept, []Room{{ID: "a"}, {ID: "b"}}) || len(sb.rows) != 2 {
		t.Errorf("kept %v, rows %d", kept, len(sb.rows))
	}
	if n := strings.Count(buf.String(), "reached the limit"); n != 1 {
		t.Errorf("%d limit lines, want 1", n)
	}
}

// Hostile server: 10 000 messages from distinct rooms send no RoomList
// over the limit, and at most limit lists; each message is still applied.
func TestRoomListLearnedHostileFlood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 100} }, nil)
		c := srv.Accept()
		c.SendServer(plainServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		collect(h)
		for i := range 10000 {
			id := fmt.Sprint(1000 + i)
			c.Notify("message", m(id, id, fmt.Sprintf("r%d", i)))
		}
		evs := collect(h)
		rls := eventsOf[RoomList](evs)
		if len(rls) > 100 {
			t.Errorf("%d RoomLists", len(rls))
		}
		for _, rl := range rls {
			if len(rl.Rooms) > 100 {
				t.Fatalf("a RoomList of %d rows", len(rl.Rooms))
			}
		}
		if n := len(eventsOf[MessageApplied](evs)); n != 10000 {
			t.Errorf("%d messages applied, want 10000", n)
		}
	})
}
