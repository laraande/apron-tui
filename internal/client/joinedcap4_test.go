package client

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The fourth round (F34 to F42): one record of the joined rooms with no
// row that the store dropped, and every rule reads it.

// startSaved is start3Big with a saved read cursor for r01 and a saved
// checkpoint for it, ada's.
func startSaved(t *testing.T, n int, mut func(*Config)) (*harness, *fakeserver.Conn, *memSaved) {
	t.Helper()
	saved := &memSaved{reads: map[string]map[string]store.LogID{"ada": {"r01": 90}}}
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		c.Saved = saved
		if mut != nil {
			mut(c)
		}
	}, nil)
	c := srv.Accept()
	connectSaving(t, c, bigListing(n))
	collect(h)
	return h, c, saved
}

// F34, C40: the dropped rooms are only the joined rooms with no row that
// the store dropped, first in first out at the limit and 64, a flag past
// it; they go with a full listing, a refused one, the loss of rooms and a
// sign-out.
func TestRoomListDroppedSetFIFOAndFlag(t *testing.T) {
	sb := sidebar{max: 3}
	for i := range 70 {
		sb.drop(fmt.Sprintf("d%02d", i))
	}
	sb.drop("d69") // again: no second note
	if len(sb.dropped) != 3+droppedExtra {
		t.Fatalf("%d dropped, want %d", len(sb.dropped), 3+droppedExtra)
	}
	for _, id := range []string{"d00", "d01", "d02"} {
		if sb.dropped[id] {
			t.Errorf("%s kept: the oldest go, one at a time", id)
		}
	}
	for _, id := range []string{"d03", "d69"} {
		if !sb.dropped[id] {
			t.Errorf("%s gone", id)
		}
	}
	if !sb.droppedMore {
		t.Error("no flag past the limit")
	}
	sb.undrop("d03")
	if sb.dropped["d03"] {
		t.Error("undrop")
	}
	// A room left and dropped again is noted once, with no stale growth.
	for range 1000 {
		sb.drop("x")
		sb.undrop("x")
	}
	if len(sb.droppedQ) > 2*(3+droppedExtra)+1 {
		t.Errorf("queue grew to %d", len(sb.droppedQ))
	}
	for name, clear := range map[string]func(){
		"a listing":  sb.clearDropped,
		"a refusal":  sb.listingRefused,
		"no rooms":   func() { sb.server(&proto.Server{Apron: 11}) },
		"a sign-out": func() { sb.state(SignedOut) },
	} {
		sb.drop("q")
		sb.droppedMore = true
		clear()
		if len(sb.dropped) != 0 || sb.droppedMore || len(sb.droppedQ) != 0 {
			t.Errorf("%s: dropped %v more %v", name, sb.dropped, sb.droppedMore)
		}
	}
}

// F34, C40: the store reports only the joined rooms with no row; the
// session notes those, one helper answers for held, dropped and the rest.
func TestRoomListOneHelperJoinedNoRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			st := l.st
			if st.side.dropped["r01"] != true || st.side.dropped["a"] || st.side.dropped["zz"] {
				t.Errorf("dropped %v", st.side.dropped)
			}
			for id, want := range map[string]bool{"r01": true, "r24": true, "a": false, "zz": false, "": false} {
				if got := st.joinedNoRow(id); got != want {
					t.Errorf("joinedNoRow(%q) = %v, want %v", id, got, want)
				}
			}
			// A room the store dropped that was not joined is not noted.
			l.forgetRoom([]string{"zz", "yy"}, []string{"yy"})
			if st.side.dropped["zz"] || !st.side.dropped["yy"] {
				t.Errorf("dropped %v: only the joined room with no row", st.side.dropped)
			}
		})
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, bigListing(25))
		collect(h)
		onLoop(h, func(l *loop) {
			if len(l.st.side.dropped) != 0 && l.st.side.dropped["r01"] {
				t.Errorf("r01 still dropped after a full listing that kept it: %v", l.st.side.dropped)
			}
			if l.relist {
				t.Error("a pending relist after the listing")
			}
		})
	})
}

// F35, C41: a dropped room that a listing keeps again reads as first
// listed: not joined while running, its saved cursor used, no ring.
func TestRoomListDroppedRoomKeptAgainReadsAsFirstListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := startSaved(t, 25, nil)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			if l.store.Joined("r01") || !l.st.side.dropped["r01"] {
				t.Error("r01 is not a dropped room")
			}
		})
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, bigListing(25))
		evs := collect(h)
		onLoop(h, func(l *loop) {
			if l.st.joined["r01"] {
				t.Error("r01 is taken as joined while running")
			}
		})
		hr := c.Take("history", `{"room_id":"r01"}`)
		var p map[string]any
		if err := json.Unmarshal(hr.Params, &p); err != nil {
			t.Fatal(err)
		}
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		evs = append(evs, collect(h)...)
		for _, n := range eventsOf[Notify](evs) {
			if n.RoomID == "r01" {
				t.Errorf("r01 rang: %+v", n)
			}
		}
		var last *Unread
		for _, u := range eventsOf[Unread](evs) {
			if u.RoomID == "r01" {
				last = &u
			}
		}
		if last != nil && last.R == 0 {
			t.Errorf("r01 reads from 0 as a room joined while running: %+v", *last)
		}
		if last != nil && last.Saved != 90 {
			t.Errorf("saved cursor %v, want 90 used", last.Saved)
		}
	})
}

// F34, C48: the dropped record overflows (FIFO plus the flag), and a
// relist still works for a room that fell out of it; every room kept by the
// listing then reads as first listed.
func TestRoomListDroppedOverflowKeepsRelistWorking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 120)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			sb := l.st.side
			if !sb.droppedMore || len(sb.dropped) > sb.limit()+droppedExtra {
				t.Errorf("dropped %d more %v: the test needs an overflow", len(sb.dropped), sb.droppedMore)
				return
			}
			if sb.dropped["r01"] || l.store.Joined("r01") {
				t.Error("r01 is held or noted: it should be the first to fall out")
				return
			}
			if !l.st.joinedNoRow("r01") {
				t.Error("a room that fell out of the record is not joined with no row")
			}
			// Not a join: a join of it is sent, as for any unknown room.
			if v := (membershipWrite{room: "r01", join: true}).check(l.st); v != sendIt {
				t.Errorf("join check %v", v)
			}
		})
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, bigListing(120))
		collect(h)
		if got := loopRows(h); !slices.Contains(got, "r01") {
			t.Fatalf("rows %v, want the watched room", got)
		}
		onLoop(h, func(l *loop) {
			if len(l.st.joined) != 0 {
				t.Errorf("joined while running %v: every kept room reads as first listed", l.st.joined)
			}
		})
	})
}

// F34, F23, C48: a dropped private room that an `updated` record brings
// back in the store (not joined there) does not ring, and its scope says
// neither private nor joined; a room not dropped rings for being private.
func TestRoomListRenamedDroppedPrivateRoomSilent(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{}), wasLive: true}
	st.userID = "me"
	st.store.ApplyRoom([]byte(`{"room_id":"d","log_id":"2","title":"renamed","private":true}`), store.FromFrame)
	st.store.ApplyRoom([]byte(`{"room_id":"e","log_id":"2","title":"other","private":true}`), store.FromFrame)
	st.side.drop("d")
	msg := func(room string) store.Message {
		st.store.ApplyMessage([]byte(from("10", room, "bob")))
		got, _ := st.store.Message(10)
		return got
	}
	if w := st.why("d", msg("d"), "me"); w != 0 {
		t.Errorf("a dropped private room rings: %v", w)
	}
	if w := st.why("e", msg("e"), "me"); w&WhyPrivate == 0 {
		t.Errorf("a room not dropped: %v, want private", w)
	}
	for room, want := range map[string]bool{"d": false, "e": true} {
		var got []RoomScope
		st.sendScope(room, &scopeState{}, func(e Event) { got = append(got, e.(RoomScope)) })
		if len(got) != 1 || got[0].Private != want || got[0].Joined {
			t.Errorf("scope of %s: %+v, want private %v and not joined", room, got, want)
		}
	}
}

// F34, C48: a thread whose parent is a joined room with no row, held or
// dropped, gets no row, below the limit too.
func TestN162_ThreadUnderRowlessParentGetsNoRow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		// Free rows: leave a and b.
		c.Notify("room_update", `{"left":[{"room_id":"b"}]}`)
		collect(h)
		th := func(id, parent string) string {
			return `{"room_id":"` + id + `","log_id":"1","title":"T","parent_room_id":"` + parent + `","latest_log_id":"100","history_log_id":"1"}`
		}
		onLoop(h, func(l *loop) {
			if len(l.st.side.rows) >= 3 {
				t.Errorf("rows %d: the test needs room below the limit", len(l.st.side.rows))
			}
		})
		c.Notify("room_update", `{"joined":[`+th("t24", "r24")+`,`+th("t01", "r01")+`]}`) // held, dropped
		collect(h)
		rows := loopRows(h)
		if slices.Contains(rows, "t24") || slices.Contains(rows, "t01") {
			t.Errorf("rows %v: a thread under a room with no row has none", rows)
		}
	})
}

// F36, C42: a room with no tip and a saved checkpoint starts from it, as
// seed does, not at its head.
func TestRoomListTrackJoinedStartsDroppedRoomAtCheckpoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40}}
		h, c, _ := startSaved(t, 25, func(cfg *Config) { cfg.Positions = pos })
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			if l.store.Joined("r01") {
				t.Error("r01 held")
			}
		})
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, bigListing(25))
		collect(h)
		hr := c.Take("history", `{"room_id":"r01"}`)
		var p map[string]any
		if err := json.Unmarshal(hr.Params, &p); err != nil {
			t.Fatal(err)
		}
		if p["after"] != "41" {
			t.Errorf("history params %s, want after 41 (C0+1)", hr.Params)
		}
		c.Reply(hr.ID, page("41", "100", false, "100", "1", m("60", "60", "r01")))
		evs := collect(h)
		if n := len(eventsOf[CheckpointMoved](evs)); n == 0 {
			t.Log("no checkpoint reported")
		}
		for _, cm := range eventsOf[CheckpointMoved](evs) {
			if cm.RoomID == "r01" && cm.C < 40 {
				t.Errorf("checkpoint %v moved back", cm)
			}
		}
		onLoop(h, func(l *loop) {
			if tip, ok := l.tip("r01"); !ok || tip.Lo > 41 {
				t.Errorf("tip %+v, want it to reach back to C0+1", tip)
			}
		})
	})
}

// F37, C43: a relist is sent only on a connection with a listing and with
// `rooms`; one asked for before rooms went is dropped.
func TestN161_RelistNotSentAfterRoomsWent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		// Rooms go: the record clears and nothing relists.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if len(l.st.side.dropped) != 0 || l.st.side.droppedMore {
				t.Errorf("dropped %v after rooms went", l.st.side.dropped)
			}
			l.relist = true
		})
		h.s.Watch("r01")
		collect(h)
		noRequest(t, c, "room_list")
		onLoop(h, func(l *loop) {
			if l.relist {
				t.Error("an ask for a listing stays after rooms went")
			}
		})
	})
}

// F37, C43: a relist answered unsupported ends as a refused listing (N62):
// no listing now, the dropped rooms forgotten.
func TestN62_RelistUnsupportedClearsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		rl := c.Take("room_list", "")
		c.Send(`{"id":"` + rl.ID + `","error":{"code":-32601,"message":"no"}}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if len(l.st.side.dropped) != 0 || l.listed || l.relist {
				t.Errorf("dropped %v listed %v relist %v", l.st.side.dropped, l.listed, l.relist)
			}
		})
	})
}

// F37, C43: a relist answered retry_after ends the connection as any
// listing does (docs/DESIGN.md §5.3); a relist that gets no reply ends it
// at the read timeout.
func TestRoomListRelistRetryAfterAndTimeout(t *testing.T) {
	for _, name := range []string{"retry_after", "timeout"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := start3Big(t, nil, 25)
				c.Take("history", `{"room_id":"a"}`)
				h.s.Watch("r01")
				collect(h)
				rl := c.Take("room_list", "")
				if name == "retry_after" {
					c.Send(`{"id":"` + rl.ID + `","error":{"code":-32003,"message":"later","retry_after":5}}`)
				}
				var evs []Event
				for range 3 {
					evs = append(evs, collect(h)...)
					synctest.Wait()
					time.Sleep(ReadTimeout + time.Second)
				}
				var connecting bool
				for _, s := range eventsOf[StateChanged](evs) {
					if s.State == Connecting || s.State == Backoff {
						connecting = true
					}
				}
				if !connecting {
					t.Errorf("the connection did not end after %s", name)
				}
			})
		})
	}
}

// F38, C44: a join of a joined room with no row, held or dropped, is sent;
// its result gives the room a row (held) or lists again (dropped).
func TestRoomListJoinOfRowlessRoomOpens(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		// Held (r24) and dropped (r01).
		for _, id := range []string{"r24", "r01"} {
			if _, err := h.s.JoinRoom(id); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			f := c.Take("room_join", `{"room_id":"`+id+`"}`)
			c.Reply(f.ID, `{}`)
			collect(h)
			if id == "r01" {
				rl := c.Take("room_list", "")
				c.Reply(rl.ID, bigListing(25))
				collect(h)
			}
			c.Take("history", `{"room_id":"`+id+`"}`)
		}
		got := loopRows(h)
		if !slices.Contains(got, "r24") || !slices.Contains(got, "r01") {
			t.Errorf("rows %v, want both joined rooms opened", got)
		}
	})
}

// F40, C46: a forced thread of a thread keeps its whole parent chain.
func TestRoomListForcedThreadKeepsParentChain(t *testing.T) {
	sb := sidebar{max: 4}
	list := []Room{{ID: "x1"}, {ID: "x2"}, {ID: "x3"}, {ID: "x4"}, {ID: "x5"},
		{ID: "t2", Parent: "t1"}, {ID: "t1", Parent: "p"}, {ID: "p"}}
	kept, _ := sb.capListing(list, "t2")
	got := idsOf(kept)
	for _, id := range []string{"t2", "t1", "p"} {
		if !slices.Contains(got, id) {
			t.Errorf("kept %v, want the whole chain: %s missing", got, id)
		}
	}
	// Not forced, a thread of a thread needs the whole chain in its room.
	kept, _ = sb.capListing(list, "")
	got = idsOf(kept)
	if slices.Contains(got, "t2") && !(slices.Contains(got, "t1") && slices.Contains(got, "p")) {
		t.Errorf("kept %v: t2 without its parents", got)
	}
}

// F42, C48: the create path of an own thread, with the result before its
// room_update: no row, tracking or tip until the record comes; the update
// gives a row and no recovery of its own; and a live message before the
// update leaves no tip [1,N].
func TestRoomListCreatedThreadAndLiveBeforeUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c, _ := start3(t, "")
		fillTo3(t, h, c)
		for _, id := range []string{"a", "b", "c"} {
			recoverRoom(t, c, id)
		}
		if _, err := h.s.CreateRoom(NewRoom{Parent: "a", RoomFields: RoomFields{Title: new("T")}}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		synctest.Wait()
		f := c.Take("room_set", "")
		c.Reply(f.ID, `{"room_id":"t"}`)
		c.Notify("message", m("150", "150", "t")) // live, before the update
		collect(h)
		onLoop(h, func(l *loop) {
			if l.st.side.rows["t"] != nil || l.st.tracks["t"] != nil {
				t.Errorf("row %v, track %v before the record", l.st.side.rows["t"], l.st.tracks["t"])
			}
			if segs := l.store.Segments("t"); len(segs) != 0 {
				t.Errorf("segments %v: a live record before the update left a tip", segs)
			}
		})
		noRequest(t, c, "history")
		c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"160","history_log_id":"1"}]}`)
		collect(h)
		if got := loopRows(h); !slices.Contains(got, "t") {
			t.Errorf("rows %v, want the created thread", got)
		}
		onLoop(h, func(l *loop) {
			if tr := l.st.tracks["t"]; tr != nil {
				t.Errorf("a thread not opened is tracked: %+v", tr)
			}
		})
		noRequest(t, c, "history")
	})
}

// A room cut to no row while its recovery runs ends that recovery's start
// counts: a mention that rang live while it had no row does not ring again
// as missed once a listing gives it a row and its recovery ends.
func TestRoomListRowlessRoomEndsItsRecoveryCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// b recovered to 100, then a reconnect starts its recovery and
		// the listing cuts it (untracked, no row).
		srv, h, c := cutScenario(t, "b")
		if got := loopRows(h); slices.Contains(got, "b") {
			t.Fatalf("rows %v: b should be cut", got)
		}
		bellEvents(h)
		c.Notify("message", from("150", "b", "bob", "ada"))
		rings, _ := bellEvents(h)
		if !slices.Equal(rings, []Notify{{RoomID: "b", Why: WhyMention}}) {
			t.Fatalf("live mention in a room with no row: %+v", rings)
		}
		// A row freed, then a listing that keeps b: its recovery from C
		// brings only the mention that rang live.
		c.Notify("room_update", `{"left":[{"room_id":"c"}]}`)
		collect(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("x", "100", "1"), roomRec("a", "100", "1"), roomRec("b", "150", "1")), nil)
		hb := c.Take("history", `{"room_id":"b","after":"101"}`)
		c.Reply(hb.ID, page("150", "150", false, "150", "1", from("150", "b", "bob", "ada")))
		rings, _ = bellEvents(h)
		for _, n := range rings {
			if n.RoomID == "b" && n.Missed {
				t.Errorf("rang %+v for a mention that rang live", n)
			}
		}
	})
}

// F5: a room that loses its row before its join ring rings nothing, then
// or once a row comes back.
func TestRoomListRowlessRoomDropsItsJoinRing(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{}), wasLive: true, userID: "ada"}
	st.reads = map[string]*readState{"r": {joinRing: true, count: 3}}
	st.tracks = map[string]*track{"r": {phase: PhaseLive}}
	var evs []Event
	emit := func(e Event) { evs = append(evs, e) }
	st.side.drop("r") // joined with no row
	st.missed(emit)
	st.side.undrop("r")
	st.side.rows = map[string]*RoomRow{"r": {}}
	st.missed(emit)
	if n := eventsOf[Notify](evs); len(n) != 0 {
		t.Errorf("rang %+v for a join ring of a room with no row", n)
	}
}
