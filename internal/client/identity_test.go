package client

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

// N6, N13: a probe reply above the read limit closes the connection; the
// next connection's probe asks for half as many records, down to
// MinPageLimit, as a room's request does. A close at MinPageLimit gives
// the probe up: no later connection sends it, and the rooms are learned
// from their messages, as on unsupported. Without this, each connection
// asks for the same page again: a reconnect loop.
func TestN6_OversizedProbeHalvesThenGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := signInHist(srv)
		var limits []int
		for range 7 { // 200 100 50 25 12 10, and one more if it loops
			hp := c.Take("history", "")
			limits = append(limits, limitOf(t, hp))
			c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
			c.ExpectClosed()
			c = signInHist(srv)
			if limits[len(limits)-1] <= MinPageLimit {
				break
			}
		}
		if got := fmt.Sprint(limits); got != "[200 100 50 25 12 10]" {
			t.Fatalf("probe limits %s", got)
		}
		h.waitState(Live)
		noRequest(t, c, "history")
		c.Notify("message", m("130", "130", "x"))
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("live %v", got)
		}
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

// signInHist signs in to a history-only server on a new connection.
func signInHist(srv *fakeserver.Server) *fakeserver.Conn {
	c := srv.Accept()
	c.SendServer(histOnly)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	return c
}

// giveUpProbe answers each probe with a page above the read limit until
// the close at MinPageLimit gives it up, and returns the connection after
// that close, signed in.
func giveUpProbe(t *testing.T, srv *fakeserver.Server) *fakeserver.Conn {
	t.Helper()
	c := signInHist(srv)
	for range 7 { // 200 100 50 25 12 10, and one more if it never ends
		hp := c.Take("history", "")
		lim := limitOf(t, hp)
		c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = signInHist(srv)
		if lim <= MinPageLimit {
			return c
		}
	}
	t.Fatal("the probe was never given up")
	return nil
}

// N6, N13 (F3): a page within the halved probe's limit applies and its
// rooms are listed. (ValidatePage checks no record count, so a page of
// more records than the limit is not refused today; see N6.)
func TestN6_HalvedProbePageApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := signInHist(srv)
		hp := c.Take("history", "")
		c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = signInHist(srv)
		hp = c.Take("history", "")
		if got := limitOf(t, hp); got != 100 {
			t.Fatalf("limit %d", got)
		}
		c.Reply(hp.ID, page("200", "200", false, "200", "1", m("200", "200", "a")))
		h.waitState(Live)
		if rl := eventsOf[RoomsListed](collect(h)); len(rl) != 1 {
			t.Errorf("listed %+v", rl)
		}
	})
}

// N6, N13 (F4): a close for another reason keeps the probe's limit, and a
// halved limit survives it.
func TestN6_OtherCloseKeepsProbeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		start(t, srv, nil)
		c := signInHist(srv)
		c.Take("history", "")
		c.Close()
		c = signInHist(srv)
		hp := c.Take("history", "")
		if got := limitOf(t, hp); got != PageLimit {
			t.Fatalf("limit after another close %d", got)
		}
		c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = signInHist(srv)
		c.Take("history", "")
		c.Close()
		c = signInHist(srv)
		hp = c.Take("history", "")
		if got := limitOf(t, hp); got != 100 {
			t.Errorf("limit after halving and another close %d", got)
		}
	})
}

// N6, N13 (F2): once given up, history that goes and comes back sends no
// probe.
func TestN6_GivenUpProbeNotSentWhenHistoryReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := giveUpProbe(t, srv)
		h.waitState(Live)
		c.SendServer(bareServer)
		c.SendServer(histOnly)
		noRequest(t, c, "history")
	})
}

// N6, N13 (F1): a probe that timed out is still a suspect: its reply can
// reach the read limit after ReadTimeout on a slow link, and the close
// then halves the next probe. Found by the code and spec reviews.
func TestN6_TimedOutProbeOversizedHalves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		start(t, srv, nil)
		c := signInHist(srv)
		hp := c.Take("history", "")
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = signInHist(srv)
		if got := limitOf(t, c.Take("history", "")); got != 100 {
			t.Errorf("limit after a late oversized reply %d", got)
		}
	})
}

// N6, N13 (F1, F2): each halving logs one Info line with the new limit,
// and the give-up logs the line the brief gives, once.
func TestN6_ProbeHalvingAndGiveUpLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		var log syncBuffer
		start(t, srv, func(c *Config) { c.Log = slog.New(slog.NewJSONHandler(&log, nil)) })
		c := giveUpProbe(t, srv)
		noRequest(t, c, "history")
		c.Close()
		noRequest(t, signInHist(srv), "history")
		var halved []string
		gaveUp := 0
		for line := range strings.Lines(log.String()) {
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) != nil {
				continue
			}
			switch m["msg"] {
			case "history limit halved":
				if _, ok := m["room_id"]; ok || m["level"] != "INFO" {
					t.Errorf("halved line %v", m)
				}
				halved = append(halved, fmt.Sprint(m["limit"]))
			case "history without room_id too large; rooms come from their messages":
				if m["level"] != "INFO" {
					t.Errorf("give-up line %v", m)
				}
				gaveUp++
			}
		}
		if got := fmt.Sprint(halved); got != "[100 50 25 12 10]" {
			t.Errorf("halved %s", got)
		}
		if gaveUp != 1 {
			t.Errorf("give-up lines %d", gaveUp)
		}
	})
}

// N6, N73 (F2): an identity change on the connection sends the probe again
// at the halved limit, and none once it is given up.
func TestN6_IdentityChangeKeepsProbeLimit(t *testing.T) {
	t.Run("halved", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			start(t, srv, nil)
			c := signInHist(srv)
			hp := c.Take("history", "")
			c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
			c.ExpectClosed()
			c = signInHist(srv)
			c.Take("history", "")
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			if got := limitOf(t, c.Take("history", "")); got != 100 {
				t.Errorf("limit after an identity change %d", got)
			}
		})
	})
	t.Run("given up", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := giveUpProbe(t, srv)
			h.waitState(Live)
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			noRequest(t, c, "history")
		})
	})
}

// N6, N13 (F4): a probe dropped when rooms appears or history goes is not
// pending, so an oversized reply to it does not halve the next probe.
func TestN6_DroppedProbeNotHalved(t *testing.T) {
	for _, tc := range []struct{ name, frame, then string }{
		{"rooms appears", histServer, "room_list"},
		{"history goes", bareServer, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				start(t, srv, nil)
				c := signInHist(srv)
				hp := c.Take("history", "")
				c.SendServer(tc.frame)
				if tc.then != "" {
					c.Take(tc.then, "")
				}
				synctest.Wait()
				c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
				c.ExpectClosed()
				c = signInHist(srv)
				if got := limitOf(t, c.Take("history", "")); got != PageLimit {
					t.Errorf("limit after a dropped probe's close %d", got)
				}
			})
		})
	}
}

// N6, N13 (F4): a probe that succeeds at a halved limit keeps that limit
// on the next connection, as a room's completed recovery does.
func TestN6_HalvedProbeKeepsLimitAfterSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := signInHist(srv)
		hp := c.Take("history", "")
		c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		c = signInHist(srv)
		hp = c.Take("history", "")
		c.Reply(hp.ID, page("200", "200", false, "200", "1", m("200", "200", "a")))
		h.waitState(Live)
		c.Close()
		c = signInHist(srv)
		if got := limitOf(t, c.Take("history", "")); got != 100 {
			t.Errorf("limit after a halved probe succeeded %d", got)
		}
	})
}

// N6, N13: a timed-out probe whose late reply arrives within the read
// limit is no longer a suspect: a later close on another oversized frame
// keeps the probe's limit. Found by the re-check of the fixes.
func TestN6_TimedOutProbeSmallReplyNotHalved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		start(t, srv, nil)
		c := signInHist(srv)
		hp := c.Take("history", "")
		time.Sleep(ReadTimeout + time.Second)
		synctest.Wait()
		c.Reply(hp.ID, page("200", "200", false, "200", "1", m("200", "200", "a")))
		synctest.Wait()
		c.Notify("message", big("300"))
		c.ExpectClosed()
		c = signInHist(srv)
		if got := limitOf(t, c.Take("history", "")); got != PageLimit {
			t.Errorf("limit after a small late reply and another close %d", got)
		}
	})
}

// N6, N13: a probe that timed out and is then dropped, when rooms appears
// or history goes, is not halved by an oversized close, as a probe dropped
// while pending is not (TestN6_DroppedProbeNotHalved). Found by the
// re-check of the fixes.
func TestN6_TimedOutThenDroppedProbeNotHalved(t *testing.T) {
	for _, tc := range []struct{ name, frame, then string }{
		{"rooms appears", histServer, "room_list"},
		{"history goes", bareServer, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				start(t, srv, nil)
				c := signInHist(srv)
				hp := c.Take("history", "")
				time.Sleep(ReadTimeout + time.Second)
				synctest.Wait()
				c.SendServer(tc.frame)
				if tc.then != "" {
					c.Take(tc.then, "")
				}
				synctest.Wait()
				c.Reply(hp.ID, page("101", "120", false, "120", "1", big("110")))
				c.ExpectClosed()
				c = signInHist(srv)
				if got := limitOf(t, c.Take("history", "")); got != PageLimit {
					t.Errorf("limit after a timed-out, dropped probe's close %d", got)
				}
			})
		})
	}
}

// N6: a probe page naming more rooms than the limit leaves adds rows up to
// it, and its RoomsListed names only those. The limit line comes once: for
// the probe, and not again for a later message from a new room.
func TestN6_ProbePastRoomLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		logger, log := syncLog()
		h := start(t, srv, func(c *Config) {
			c.Limits = store.Limits{Rooms: 2}
			c.Log = logger
		})
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.Reply(hp.ID, `{"rooms":[{"room_id":"x","log_id":"5"},{"room_id":"y","log_id":"6"},{"room_id":"z","log_id":"7"}],"messages":[],"more":false,"first_log_id":"5","last_log_id":"7","latest_log_id":"7","history_log_id":"1"}`)
		evs := collect(h)
		rl := eventsOf[RoomsListed](evs)
		if len(rl) != 1 || len(rl[0].Joined) != 2 || !rl[0].Partial {
			t.Errorf("listed %+v", rl)
		}
		lists := eventsOf[RoomList](evs)
		if len(lists) == 0 || len(lists[len(lists)-1].Rooms) != 2 {
			t.Errorf("room lists %+v", lists)
		}
		const line = `"msg":"rooms learned without a listing reached the limit; later rooms are not listed","limit":2`
		if n := strings.Count(log.String(), line); n != 1 {
			t.Errorf("%d limit lines after the probe, want 1; log:\n%s", n, log.String())
		}
		c.Notify("message", m("200", "200", "w"))
		evs = collect(h)
		if len(eventsOf[MessageApplied](evs)) != 1 {
			t.Errorf("message of a refused room not applied: %+v", evs)
		}
		for _, l := range eventsOf[RoomList](evs) {
			if len(l.Rooms) != 2 {
				t.Errorf("room list after the message %+v, want the probe's two", l)
			}
		}
		if n := strings.Count(log.String(), line); n != 1 {
			t.Errorf("%d limit lines after a later message, want 1; log:\n%s", n, log.String())
		}
	})
}
