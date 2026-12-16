package client

import (
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Later server frames (docs/DESIGN.md §5.6), changes of identity (§5.7),
// and a server with history and without rooms (§6.7, N6).

const (
	bareServer  = `{"apron":11,"auth":["guest"]}`
	roomsServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`
	histOnly    = `{"apron":11,"auth":["guest"],"capabilities":["history"]}`
	threadRec   = `{"room_id":"t","log_id":"5","parent_room_id":"a","latest_log_id":"9","history_log_id":"1"}`
)

// collect returns every event so far.
func collect(h *harness) []Event {
	var out []Event
	for {
		synctest.Wait()
		n := len(out)
	pass:
		for {
			select {
			case e := <-h.events:
				out = append(out, e)
			default:
				break pass
			}
		}
		if len(out) == n {
			return out
		}
	}
}

func eventsOf[T Event](evs []Event) []T {
	var out []T
	for _, e := range evs {
		if x, ok := e.(T); ok {
			out = append(out, x)
		}
	}
	return out
}

// tracksOf returns the tracked rooms and their buffered record counts.
func tracksOf(h *harness) map[string]int {
	synctest.Wait()
	out := map[string]int{}
	onLoop(h, func(*loop) {
		for id, t := range h.s.st.tracks {
			n := 0
			if t.rec != nil {
				n = len(t.rec.buf)
			}
			out[id] = n
		}
	})
	return out
}

// reactionsTo sends n reactions records for room, from log_id first on.
func reactionsTo(c *fakeserver.Conn, room string, first, n int) {
	for i := range n {
		id := strconv.Itoa(first + i)
		c.Notify("reactions", `{"log_id":"`+id+`","message_id":"1","room_id":"`+room+`","reactions":[{"from":{"user_id":"u`+id+`"},"emojis":["x"]}]}`)
	}
}

// P-M3: a server frame after auth that adds rooms and history leads to a
// listing and a recovery.
func TestPM3_LaterFrameAddsRoomsAndHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(bareServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		h.waitState(Live)
		noRequest(t, c, "history")
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1", m("90", "90", "a")))
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
		if got := applied(h); !slices.Equal(got, []string{"90@90"}) {
			t.Errorf("applied %v", got)
		}
	})
}

// docs/DESIGN.md §5.6: history appearing on a server with rooms lists
// again, since the listing's records now carry latest_log_id, and the
// joined rooms recover.
func TestPM3_HistoryAppearsListsAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(`{"room_id":"a","log_id":"1"}`))
		h.waitState(Live)
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Fatalf("phase %v", p)
		}
		c.SendServer(histServer)
		rl = c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		c.Take("history", `{"room_id":"a","before":"100"}`)
		if p := phaseOf(h, "a"); p != PhaseRecovering {
			t.Errorf("phase %v", p)
		}
	})
}

// N73, docs/DESIGN.md §5.6: history that appears while a listing is in
// flight lists again at once, and the first reply, which may predate it,
// is not applied: tail (StartAtHead) starts the room at the new listing's
// head, not at an empty tip that would page through the backlog. Found by
// the spec review.
func TestN73_HistoryAppearsDuringListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.SendServer(histServer)
		rl2 := c.Take("room_list", "")
		c.Reply(rl.ID, listing(`{"room_id":"a","log_id":"1"}`))
		c.Reply(rl2.ID, listing(roomRec("a", "100", "1")))
		noRequest(t, c, "history")
		noRequest(t, c, "room_list")
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("tip %+v", tip)
		}
	})
}

// N73: an identity change while a listing is in flight lists again at
// once; the previous identity's listing is not applied, so a room of the
// new identity keeps its saved position. Found by the spec review.
func TestN73_IdentityChangeDuringListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) {
			c.Start, c.Rebuild = StartAtHead, StartFromFloor
			c.Checkpoints = true
			c.Positions = map[string]map[string]proto.LogID{"bob": {"x": 50}}
		})
		c := srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl2 := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "10", "1")))
		c.Reply(rl2.ID, listing(roomRec("x", "100", "1")))
		c.Take("history", `{"room_id":"x","after":"51","before":"100"}`)
		for _, cm := range eventsOf[CheckpointMoved](collect(h)) {
			if cm.RoomID == "x" && cm.C == 0 {
				t.Errorf("bob's position was forgotten: %+v", cm)
			}
		}
	})
}

// P-M3: a server frame that removes history keeps what is shown, applies
// the buffers, and stops history requests; the reply to one in flight is
// ignored.
func TestPM3_HistoryGoesStopsRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.Notify("room_update", `{"updated":[`+roomRec("a", "120", "1")+`]}`)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); !slices.Equal(got, []string{"100@100"}) {
			t.Fatalf("applied before %v", got)
		}
		c.SendServer(roomsServer)
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("buffer applied %v", got)
		}
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Errorf("phase %v", p)
		}
		c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "a")))
		c.Notify("message", m("140", "140", "a"))
		if got := applied(h); !slices.Equal(got, []string{"140@140"}) {
			t.Errorf("applied after %v", got)
		}
		noRequest(t, c, "history")
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(100); !ok {
				t.Error("message 100 is no longer shown")
			}
		})
	})
}

// V-P-3: history appears while a joined thread was never opened: the
// thread stays direct, and after 20 000 live records for it no buffer
// holds anything. The same after a change of identity.
func TestVP3_ThreadStaysDirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(`{"room_id":"a","log_id":"1"}`, threadRec))
		h.waitState(Live)
		c.SendServer(histServer)
		rl = c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1"), threadRec))
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		reactionsTo(c, "t", 1000, 20000)
		if got := tracksOf(h); len(got) != 1 || got["a"] != 0 {
			t.Errorf("tracks after history appeared %v", got)
		}
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl = c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1"), threadRec))
		reactionsTo(c, "t", 30000, 20000)
		if got := tracksOf(h); len(got) != 1 || got["a"] != 0 {
			t.Errorf("tracks after the identity change %v", got)
		}
		noRequest(t, c, "history")
	})
}

// docs/DESIGN.md §5.6: rooms that come back list again; a live room whose
// listed head is past C recovers.
func TestRoomsBackRecoversLiveRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, _, c := liveAt100(t, nil)
		c.SendServer(histOnly)
		noRequest(t, c, "room_list")
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
	})
}

// P-M4: a user frame that changes you.user_id leads to a new room_list;
// the old identity's rooms go; checkpoints are reported under the new
// user_id.
func TestPM4_UserFrameChangesIdentity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(c *Config) { c.Checkpoints = true })
		c.Notify("message", m("110", "110", "a"))
		drain(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		evs := collect(h)
		ic := eventsOf[IdentityChanged](evs)
		if len(ic) != 1 || ic[0].You.UserID != "bob" || ic[0].Previous != "ada" || ic[0].SameAccount {
			t.Fatalf("identity events %+v", ic)
		}
		if cm := eventsOf[CheckpointMoved](evs); len(cm) != 0 {
			t.Errorf("positions copied without old: %+v", cm)
		}
		c.Reply(rl.ID, listing(roomRec("b", "10", "1")))
		hr := c.Take("history", `{"room_id":"b","before":"10"}`)
		c.Reply(hr.ID, page("", "", false, "10", "1"))
		if d := drain(h); !slices.Equal(d.moved, []string{"a=0 for bob", "b=10 for bob"}) {
			t.Errorf("moved %v", d.moved)
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(110); ok {
				t.Error("the old identity's message is still kept")
			}
			if got := s.RoomIDs(true); !slices.Equal(got, []string{"b"}) {
				t.Errorf("rooms %v", got)
			}
		})
		onLoop(h, func(*loop) {
			if u := h.s.st.userID; u != "bob" {
				t.Errorf("user %q", u)
			}
		})
	})
}

// N70: the same account under a new user_id (old names the previous one),
// sent as you with old or as new with old: the positions are copied to
// the new user_id, and the rooms keep their rows. Only a session with
// Positions (tail) keeps the positions known in the process to copy
// (D-m3): reporting them alone (Checkpoints) copies nothing.
func TestN70_SameAccountCopiesPositions(t *testing.T) {
	for _, notice := range []string{
		`{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`,
		`{"new":{"user_id":"ada2"},"old":{"user_id":"ada"}}`,
	} {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, func(c *Config) {
				c.Checkpoints, c.Positions = true, map[string]map[string]proto.LogID{}
			})
			c.Notify("message", m("110", "110", "a"))
			drain(h)
			c.Notify("user", notice)
			rl := c.Take("room_list", "")
			evs := collect(h)
			if ic := eventsOf[IdentityChanged](evs); len(ic) != 1 || !ic[0].SameAccount || ic[0].You.UserID != "ada2" {
				t.Fatalf("%s: identity events %+v", notice, ic)
			}
			if cm := eventsOf[CheckpointMoved](evs); len(cm) != 1 || cm[0] != (CheckpointMoved{UserID: "ada2", RoomID: "a", C: 110}) {
				t.Errorf("%s: moved %+v", notice, cm)
			}
			c.Reply(rl.ID, listing(roomRec("a", "110", "1")))
			noRequest(t, c, "history")
			if p := phaseOf(h, "a"); p != PhaseLive {
				t.Errorf("%s: phase %v", notice, p)
			}
			inspect(h, func(s *store.Store) {
				if _, ok := s.Message(110); !ok {
					t.Errorf("%s: the room lost its rows", notice)
				}
			})
			c.Notify("message", m("120", "120", "a"))
			if d := drain(h); !slices.Equal(d.all, []string{"120@120", "a=120 for ada2"}) {
				t.Errorf("%s: after %v", notice, d.all)
			}
		})
	}
}

// N70: a new user_id that has positions of its own keeps them: nothing is
// copied over them.
func TestN70_OwnPositionsNotReplaced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(c *Config) {
			c.Positions, c.Checkpoints = map[string]map[string]proto.LogID{"ada2": {"a": 50}}, true
		})
		drain(h)
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		if cm := eventsOf[CheckpointMoved](collect(h)); len(cm) != 0 {
			t.Errorf("moved %+v", cm)
		}
		c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
		c.Take("history", `{"room_id":"a","after":"51","before":"100"}`)
	})
}

// A user notification about someone else, or the same user_id, changes
// nothing; nor does one before the auth result (§3.3.3).
func TestUserNoticeOthersIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"ada","name":"Ada L"}}`)
		c.Notify("user", `{"new":{"user_id":"bob2"},"old":{"user_id":"bob"}}`)
		c.Notify("user", `{"new":{},"old":{"user_id":"bob"}}`)
		c.Notify("user", `{"you":"x"}`)
		noRequest(t, c, "room_list")
		if ic := eventsOf[IdentityChanged](collect(h)); len(ic) != 0 {
			t.Errorf("identity events %+v", ic)
		}
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histServer)
		a := c.Expect("auth")
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Take("room_list", "")
		noRequest(t, c, "room_list")
		if ic := eventsOf[IdentityChanged](collect(h)); len(ic) != 0 {
			t.Errorf("identity events %+v", ic)
		}
	})
}

// N71: "new": {} with old naming this connection's user ends the session
// signed out, with no reconnect.
func TestN71_AccountRemovedSignsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(c *Config) { c.Checkpoints = true })
		c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`)
		// Run returns: no reconnect.
		ee := h.waitEnd(SignedOut)
		if !errors.Is(ee.Err, ErrAccountRemoved) || ee.Reason != AccountRemovedReason {
			t.Errorf("end %+v", ee)
		}
	})
}

// N6, docs/DESIGN.md §6.7: with history and without rooms, one history
// request without room_id after sign-in finds the rooms. Its messages are
// reported with StartNewest only (tail starts at the head, N63). The
// rooms stay direct.
func TestN6_ProbeFindsRooms(t *testing.T) {
	for _, mode := range []StartMode{StartNewest, StartAtHead} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, func(c *Config) { c.Start = mode })
			c := srv.Accept()
			c.SendServer(histOnly)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			hp := c.Take("history", "")
			var params map[string]any
			if err := json.Unmarshal(hp.Params, &params); err != nil || len(params) != 1 || params["limit"] != float64(PageLimit) {
				t.Fatalf("params %s", hp.Params)
			}
			c.Reply(hp.ID, `{"rooms":[{"room_id":"y","log_id":"5","title":"Y"}],"messages":[`+m("110", "110", "x")+`],"more":false,"first_log_id":"5","last_log_id":"110","latest_log_id":"110","history_log_id":"1"}`)
			evs := collect(h)
			rl := eventsOf[RoomsListed](evs)
			if len(rl) != 1 || !slices.Equal(rl[0].Joined, []Room{{ID: "x"}, {ID: "y", Title: "Y"}}) {
				t.Errorf("listed %+v", rl)
			}
			want := 0
			if mode == StartNewest {
				want = 1
			}
			if n := len(eventsOf[MessageApplied](evs)); n != want {
				t.Errorf("mode %d: %d messages reported, want %d", mode, n, want)
			}
			c.Notify("message", m("120", "120", "x"))
			if got := applied(h); !slices.Equal(got, []string{"120@120"}) {
				t.Errorf("live %v", got)
			}
			if got := tracksOf(h); len(got) != 0 {
				t.Errorf("tracks %v", got)
			}
			inspect(h, func(s *store.Store) {
				// tail (StartAtHead) applies only the room records: a held
				// snapshot would keep a later recovery from reporting it.
				if _, ok := s.Message(110); ok != (mode == StartNewest) {
					t.Errorf("mode %d: message kept %v", mode, ok)
				}
				if ri, ok := s.Room("y"); !ok || ri.Record == nil {
					t.Error("the room record was not applied")
				}
				// N72: the page's bound raises no room's floor.
				if ri, _ := s.Room("x"); ri.Floor != 0 {
					t.Errorf("floor of x %d", ri.Floor)
				}
			})
			noRequest(t, c, "history")
		})
	}
}

// N6: unsupported (or no reply) leaves the rooms to their messages.
func TestN6_ProbeUnsupported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.ReplyError(hp.ID, -32601, "unsupported")
		c.Notify("message", m("120", "120", "x"))
		evs := collect(h)
		if rl := eventsOf[RoomsListed](evs); len(rl) != 0 {
			t.Errorf("listed %+v", rl)
		}
		if n := len(eventsOf[MessageApplied](evs)); n != 1 {
			t.Errorf("%d messages", n)
		}
		noRequest(t, c, "history")
	})
}

// N6: history that appears on a server without rooms sends the probe;
// history that goes drops one in flight.
func TestN6_ProbeFollowsServerFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(bareServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		h.waitState(Live)
		noRequest(t, c, "history")
		c.SendServer(histOnly)
		hp := c.Take("history", "")
		c.SendServer(bareServer)
		c.Reply(hp.ID, page("110", "110", false, "110", "1", m("110", "110", "x")))
		if rl := eventsOf[RoomsListed](collect(h)); len(rl) != 0 {
			t.Errorf("listed after history went %+v", rl)
		}
	})
}

// N62 after a listing again on a live connection: an identity change left
// the rooms pending; an unsupported reply untracks them, so their live
// records apply instead of buffering for good. Found by the code review.
func TestRelistUnsupportedUntracks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl := c.Take("room_list", "")
		c.ReplyError(rl.ID, -32601, "unsupported")
		applied(h)
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("applied %v", got)
		}
		if got := tracksOf(h); len(got) != 0 {
			t.Errorf("tracks %v", got)
		}
	})
}

// N6: rooms that appear drop a probe in flight: its page would apply
// records unreported while a recovery runs, and tail would never print
// them. Found by the code review.
func TestN6_ProbeDroppedWhenRoomsAppear(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(hp.ID, page("110", "110", false, "110", "1", m("110", "110", "x")))
		c.Reply(rl.ID, listing(roomRec("x", "110", "1")))
		for _, rs := range eventsOf[RoomsListed](collect(h)) {
			if rs.Partial {
				t.Errorf("the probe reported rooms %+v", rs)
			}
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(110); ok {
				t.Error("the probe's page was applied")
			}
		})
	})
}

// docs/DESIGN.md §5.7 without rooms: nothing recovers the rooms, so an
// identity change applies their buffers rather than dropping them. Found
// by the code review.
func TestIdentityChangeWithoutRoomsAppliesBuffers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "120", "1")+`]}`)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.SendServer(histOnly)
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); len(got) != 0 {
			t.Fatalf("applied before %v", got)
		}
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("applied %v", got)
		}
		if got := tracksOf(h); len(got) != 0 {
			t.Errorf("tracks %v", got)
		}
	})
}

// N6, N19: on a server whose rooms appear after sign-in, tail with a saved
// position prints every message after it: the probe's page did not hold
// them back from the recovery. Found by the spec review.
func TestN6_ProbeThenRoomsResumes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"x": 100}}))
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.Reply(hp.ID, page("105", "108", false, "110", "1", m("105", "105", "x"), m("108", "108", "x")))
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("x", "110", "1")))
		hr := c.Take("history", `{"room_id":"x","after":"101","before":"110"}`)
		c.Reply(hr.ID, page("105", "108", false, "110", "1", m("105", "105", "x"), m("108", "108", "x")))
		if d := drain(h); !slices.Equal(d.all, []string{"105@105", "108@108", "x=110"}) {
			t.Errorf("events %v", d.all)
		}
	})
}

// N71: only a new of exactly {} removes the account; another new without
// a user_id is ignored. Found by the spec review.
func TestN71_OnlyEmptyNewRemoves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"new":{"name":"x"},"old":{"user_id":"ada"}}`)
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("applied %v", got)
		}
		noRequest(t, c, "room_list")
	})
}

// N19: a room seeded at the auth result and untracked when the
// connection went live without rooms is still tipped when rooms appear:
// history discarded past its position rebuilds from the floor
// (Config.Rebuild), not from the head. Found by the spec review.
func TestRoomsAppearKeepTipped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"x": 100}}))
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Take("history", "")
		c.SendServer(histServer)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("x", "300", "200")))
		// F = 200 > C + 1: discarded; tipped rebuilds from the floor.
		c.Take("history", `{"room_id":"x","after":"200","before":"300"}`)
		synctest.Wait()
		onLoop(h, func(*loop) {
			if tr := h.s.st.tracks["x"]; tr == nil || !tr.tipped {
				t.Errorf("track %+v", tr)
			}
		})
	})
}

// N74: "new": {} with old naming another account forgets its records: the
// store drops its messages and marks where they were, and the session goes
// on.
func TestN74_OtherAccountRemoved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("110", "110", "a"))
		c.Notify("message", `{"message_id":"120","log_id":"120","room_id":"a","from":{"user_id":"erin"},"body":{"text":"x"}}`)
		applied(h)
		c.Notify("user", `{"new":{},"old":{"user_id":"erin"}}`)
		ur := waitFor[UserRemoved](h)
		if ur.UserID != "erin" || !slices.Equal(ur.Rooms, []string{"a"}) {
			t.Errorf("event %+v", ur)
		}
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(120); ok {
				t.Error("erin's message kept")
			}
			if _, ok := s.Message(110); !ok {
				t.Error("another message went")
			}
		})
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("applied after %v", got)
		}
	})
}
