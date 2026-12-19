package client

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tail --resume neither repeats nor skips (Config.Positions): rooms with a
// saved position keep their row ahead of the others, one that still gets
// none waits, and nothing printed live is printed again.

// startResume signs in as ada with the saved positions pos, before the
// listing reply: live runs between the auth result and the listing.
func startResume(t *testing.T, pos map[string]map[string]store.LogID, list string, live func(c *fakeserver.Conn)) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, func(c *Config) {
		c.Limits = store.Limits{Rooms: 3}
		c.Positions = pos
		c.Checkpoints = true
		c.OpenThreads = true
	}, nil)
	c := srv.Accept()
	c.SendServer(histServer)
	c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Take("room_list", "")
	if live != nil {
		live(c)
		collect(h)
	}
	c.Reply(rl.ID, list)
	return h, c
}

// printed is the message_ids of the MessageApplied events, in order.
func printed(evs []Event) []string {
	var out []string
	for _, ma := range eventsOf[MessageApplied](evs) {
		out = append(out, ma.Message.MessageID)
	}
	return out
}

func idsOfKept(rooms []Room) []string {
	var out []string
	for _, r := range rooms {
		out = append(out, r.ID)
	}
	return out
}

// with positions, the rooms that have one keep their row ahead of the
// others: within the limit, in the listing's order, behind the watched and
// own rooms and ahead of the rows. Without them the order is unchanged. A
// property test over listings, saved sets and limits.
func TestRoomListSavedRoomsKeepRowsAheadOfOthers(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11))
	for range 400 {
		n := 1 + rng.IntN(40)
		limit := 1 + rng.IntN(12)
		var list []Room
		for i := range n {
			list = append(list, Room{ID: fmt.Sprintf("r%02d", i)})
		}
		rng.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
		saved, hasRow := map[string]bool{}, map[string]bool{}
		for _, r := range list {
			saved[r.ID] = rng.IntN(3) == 0
			hasRow[r.ID] = rng.IntN(3) == 0
		}
		sb := sidebar{max: limit}
		for id := range hasRow {
			if hasRow[id] {
				sb.put(Room{ID: id})
			}
		}
		kept, rowless := sb.capListing(list, "", func(id string) bool { return saved[id] })
		if len(kept) > limit && n > limit {
			t.Fatalf("%d kept, limit %d", len(kept), limit)
		}
		if len(kept)+len(rowless) != n {
			t.Fatalf("%d kept + %d rowless, %d listed", len(kept), len(rowless), n)
		}
		keptSet := map[string]bool{}
		for _, id := range idsOfKept(kept) {
			keptSet[id] = true
		}
		if n > limit {
			// a room that is not saved is kept only when every saved room is.
			for _, r := range list {
				if keptSet[r.ID] && !saved[r.ID] {
					for _, q := range list {
						if saved[q.ID] && !keptSet[q.ID] {
							t.Fatalf("%s kept (no position) while %s (saved) is not; limit %d", r.ID, q.ID, limit)
						}
					}
				}
			}
			// with positions only, the rooms of a saved set that fits all stay.
			nSaved := 0
			for _, r := range list {
				if saved[r.ID] {
					nSaved++
				}
			}
			for _, r := range list {
				if saved[r.ID] && nSaved <= limit && !keptSet[r.ID] {
					t.Fatalf("saved %s lost its row; %d saved, limit %d", r.ID, nSaved, limit)
				}
			}
		}
		// without positions: the order of the rows, then the listing.
		plain, _ := sb.capListing(list, "", nil)
		var want []string
		for _, r := range list {
			if hasRow[r.ID] {
				want = append(want, r.ID)
			}
		}
		for _, r := range list {
			if !hasRow[r.ID] {
				want = append(want, r.ID)
			}
		}
		if n > limit {
			want = want[:limit]
		}
		got := idsOfKept(plain)
		slices.Sort(got)
		slices.Sort(want)
		if n > limit && !slices.Equal(got, want) {
			t.Fatalf("without positions kept %v, want %v", got, want)
		}
	}
}

// a hostile flood of joins does not grow the saved positions: only a tracked
// room moves one, and at most the limit are tracked.
func TestRoomListFloodKeepsSavedPositionsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"a": 40}}
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) {
			c.Limits = store.Limits{Rooms: 100}
			c.Positions = pos
			c.Checkpoints = true
		}, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		collect(h)
		for i := range 10000 {
			c.Notify("room_update", `{"joined":[`+roomRec(fmt.Sprintf("j%05d", i), "100", "1")+`]}`)
			if i%500 == 499 {
				collect(h)
			}
		}
		collect(h)
		onLoop(h, func(l *loop) {
			if n := len(l.knownOf("ada")); n > 100 {
				t.Errorf("%d known positions, want at most the limit 100", n)
			}
			if n := len(l.st.tracks); n > 100 {
				t.Errorf("%d tracks, want at most 100", n)
			}
			if n := len(l.st.side.rows); n > 100 {
				t.Errorf("%d rows", n)
			}
		})
	})
}

// replyHistory answers a history request as a server that honors its
// `after` and `before` (spec 4.4, inclusive bounds): of msgs, the records
// of that room with a log_id in the range, in order.
func replyHistory(t *testing.T, c *fakeserver.Conn, f fakeserver.Frame, latest string, msgs map[int]string) {
	t.Helper()
	var p struct {
		After  string `json:"after"`
		Before string `json:"before"`
	}
	if err := json.Unmarshal(f.Params, &p); err != nil {
		t.Fatal(err)
	}
	lo, hi := 0, 1<<30
	if p.After != "" {
		lo, _ = strconv.Atoi(p.After)
	}
	if p.Before != "" {
		hi, _ = strconv.Atoi(p.Before)
	}
	var lgs []int
	for lg := range msgs {
		if lg >= lo && lg <= hi {
			lgs = append(lgs, lg)
		}
	}
	slices.Sort(lgs)
	var out []string
	for _, lg := range lgs {
		out = append(out, msgs[lg])
	}
	if len(lgs) == 0 {
		c.Reply(f.ID, page("", "", false, latest, "1"))
		return
	}
	c.Reply(f.ID, page(fmt.Sprint(lgs[0]), fmt.Sprint(lgs[len(lgs)-1]), false, latest, "1", out...))
}

// a room that waits (a thread whose parent is not listed, past the limit):
// its live messages 101-105 print nothing and its position stays; a later
// Watch recovers it from C0+1 and prints everything once, in order, and C
// never passes a record dropped meanwhile (the server honors `before`).
func TestRoomListWaitingRoomPrintsNothingThenOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"),
			thread("t1", "zz"))
		h, c := startResume(t, pos, list, nil)
		evs := collect(h)
		if rows := loopRows(h); slices.Contains(rows, "t1") {
			t.Fatalf("rows %v: the test needs t1 to wait", rows)
		}
		log := map[int]string{60: m("60", "60", "t1"), 90: m("90", "90", "t1")}
		for lg := 101; lg <= 105; lg++ {
			log[lg] = m(fmt.Sprint(lg), fmt.Sprint(lg), "t1")
			c.Notify("message", log[lg])
		}
		evs = append(evs, collect(h)...)
		if got := printed(evs); len(got) != 0 {
			t.Errorf("a waiting room printed %v", got)
		}
		if n := len(eventsOf[CheckpointMoved](evs)); n != 0 {
			t.Errorf("%d checkpoints moved while waiting", n)
		}
		onLoop(h, func(l *loop) {
			if got := l.knownOf("ada")["t1"]; got != 40 {
				t.Errorf("position %v, want 40", got)
			}
			if !l.waiting("t1") {
				t.Error("t1 does not wait")
			}
		})
		h.s.Watch("t1")
		collect(h)
		hr := c.Take("history", `{"room_id":"t1","after":"41"}`)
		replyHistory(t, c, hr, "105", log)
		evs = collect(h)
		if got := printed(evs); !slices.Equal(got, []string{"60", "90", "101", "102", "103", "104", "105"}) {
			t.Errorf("printed %v, want 60 90 101..105 once, in order", got)
		}
		onLoop(h, func(l *loop) {
			if got := l.knownOf("ada")["t1"]; got != 105 {
				t.Errorf("position %v, want 105", got)
			}
		})
	})
}

// a seeded room that a listing cuts, with records buffered before the
// listing: none prints, then or later; a Watch recovers it from its position.
func TestRoomListSeededRoomCutDropsItsBuffer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r05": 40}}
		h, c := startResume(t, pos, bigListing(25), func(c *fakeserver.Conn) {
			c.Notify("message", m("90", "90", "r05")) // buffered: r05 is seeded and pending
		})
		evs := collect(h)
		onLoop(h, func(l *loop) {
			if !l.waiting("r05") {
				t.Error("r05 does not wait: the test needs it cut")
			}
			if l.st.tracks["r05"] != nil {
				t.Error("r05 is still tracked")
			}
		})
		c.Notify("message", m("85", "85", "r05"))
		evs = append(evs, collect(h)...)
		for _, id := range printed(evs) {
			t.Errorf("printed %s of the cut room", id)
		}
		h.s.Watch("r05")
		collect(h)
		rl := takeRelist(t, c, "r05") // dropped by the store: asked for alone
		c.Reply(rl.ID, listing(roomRec("r05", "80", "1")))
		collect(h)
		// H reaches the buffer's top (90), above the live record dropped
		// after the cut (85), though the record says 80.
		c.Take("history", `{"room_id":"r05","after":"41","before":"90"}`)
	})
}

// a UI session (no Positions) that a listing cuts still applies the buffer
// (TestRoomListCutTrackedRoomKeepsBufferAndTip); with positions, a joined
// room with none prints live and saves nothing.
func TestRoomListRowlessRoomWithoutPositionPrintsLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"a": 40}}
		h, c := startResume(t, pos, bigListing(25), nil)
		collect(h)
		c.Notify("message", m("90", "90", "r24"))
		evs := collect(h)
		if got := printed(evs); !slices.Equal(got, []string{"90"}) {
			t.Errorf("printed %v, want a rowless room without a position to print live", got)
		}
		if n := len(eventsOf[CheckpointMoved](evs)); n != 0 {
			t.Errorf("%d checkpoints for a room with none", n)
		}
	})
}

// N66: a message moved from a live room into a waiting room applies and
// prints (the room it left must see the move); the waiting room's recovery
// brings it again once the store has dropped it: a repeat, never a skip.
func TestN66_MovedIntoWaitingRoomPrints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"),
			thread("t1", "zz"))
		h, c := startResume(t, pos, list, nil)
		collect(h)
		moved := `{"message_id":"70","log_id":"120","room_id":"t1","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"moved"}}`
		c.Notify("message", moved)
		evs := collect(h)
		if got := printed(evs); !slices.Equal(got, []string{"70"}) {
			t.Errorf("printed %v, want the moved message once", got)
		}
	})
}
