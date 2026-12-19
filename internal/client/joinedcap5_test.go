package client

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
)

// One "was dropped" predicate, a parent
// cycle, a bounded relist, a rowless room's known position, the dropped
// queue, a leave of an untracked room.

// with droppedMore the one predicate counts a room the store
// holds, not joined and not listed, and not a thread whose parent the store
// holds as not joined; a listed mark ends it.
func TestN162_OnePredicateWithFlag(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		c.Notify("room_update", `{"joined":[`+
			`{"room_id":"th","log_id":"1","title":"T","parent_room_id":"r24","latest_log_id":"100","history_log_id":"1"}]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			// A held room that is not joined, and a thread of one.
			l.store.SetJoined("r24", false)
			l.store.SetJoined("th", false)
			st := l.st
			if _, ok := l.store.Room("th"); !ok || l.store.Joined("th") {
				t.Error("the test needs a held thread that is not joined")
				return
			}
			if st.joinedNoRow("r24") {
				t.Error("a held room that is not joined counts as joined with no row without the flag")
			}
			delete(st.listedRooms, "r24") // as a dropped room that came back has it
			st.side.droppedMore, st.side.listed = true, true
			if !st.joinedNoRow("r24") {
				t.Error("with the flag, a held room not listed counts (the held branch asks the same predicate)")
			}
			if st.joinedNoRow("th") {
				t.Error("a thread whose parent is held as not joined counts: a listing does not name it")
			}
			st.listed("r24")
			if st.joinedNoRow("r24") {
				t.Error("a room with a listed mark counts")
			}
			st.side.droppedMore = false
			if st.joinedNoRow("zz") {
				t.Error("a room counts without the flag and not noted")
			}
		})
	})
}

// a parent cycle and a self-chain end in adopt.
func TestRoomListAdoptParentCycleEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		th := func(id, parent string) string {
			return `{"room_id":"` + id + `","log_id":"1","title":"T","parent_room_id":"` + parent + `","latest_log_id":"100","history_log_id":"1"}`
		}
		c.Notify("room_update", `{"joined":[`+th("tA", "tB")+`,`+th("tB", "tA")+`,`+th("tS", "tS")+`]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			for _, id := range []string{"tA", "tB", "tS"} {
				if !l.store.Joined(id) || l.st.side.rows[id] != nil {
					t.Errorf("%s: the test needs a joined room with no row", id)
					return
				}
			}
			l.adopt("tA") // a stack overflow here fails the test run
			l.adopt("tS")
			if len(l.adopting) != 0 {
				t.Errorf("adopting %v left behind", l.adopting)
			}
		})
	})
}

// with droppedMore, repeated results of a join of a dropped room ask for
// that room once until a full listing comes: one room per request.
func TestRoomListRelistOncePerRoomPerListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 120)
		c.Take("history", `{"room_id":"a"}`)
		onLoop(h, func(l *loop) {
			if !l.st.side.droppedMore {
				t.Error("the test needs droppedMore")
			}
		})
		own := func() {
			onLoop(h, func(l *loop) { l.ownRoom("r01") }) // the result of an own join
			collect(h)
		}
		own()
		rl := takeRelist(t, c, "r01")
		own() // repeated, before the reply came
		own()
		noRequest(t, c, "room_list")
		c.Reply(rl.ID, `{"not_joined":[`+roomRec("r01", "100", "1")+`]}`)
		collect(h)
		own() // answered: not again until a full listing
		noRequest(t, c, "room_list")
		onLoop(h, func(l *loop) {
			if !l.relisted["r01"] {
				t.Error("relisted does not keep the room")
			}
			l.st.side.ownJoin("r02")
		})
		// a full listing clears it.
		c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms"]}`)
		collect(h)
		c.SendServer(histServer)
		collect(h)
		full := c.Take("room_list", "")
		c.Reply(full.ID, bigListing(120))
		collect(h)
		onLoop(h, func(l *loop) {
			if len(l.relisted) != 0 {
				t.Errorf("relisted %v after the listing", l.relisted)
			}
		})
	})
}

// undrop takes the room's place in the queue, so a later drop of
// it is the newest and eviction takes the oldest drop.
func TestRoomListUndropThenDropEvictsOldest(t *testing.T) {
	sb := &sidebar{max: 1}
	n := sb.limit() + droppedExtra
	for i := range n {
		sb.drop(fmt.Sprintf("x%02d", i))
	}
	sb.undrop("x00")
	sb.drop("x00")
	sb.drop("new")
	if sb.dropped["x01"] || !sb.dropped["x00"] || !sb.dropped["new"] {
		t.Errorf("dropped x00 %v x01 %v new %v: want the oldest (x01) evicted", sb.dropped["x00"], sb.dropped["x01"], sb.dropped["new"])
	}
	live := 0
	for _, e := range sb.droppedQ {
		if e.id == "x00" && sb.noted(e) {
			live++
		}
	}
	if live != 1 {
		t.Errorf("x00 noted %d times in the queue", live)
	}
	// An undrop does not scan the queue: it leaves its entry stale.
	q := len(sb.droppedQ)
	sb.undrop("new")
	if len(sb.droppedQ) != q || sb.dropped["new"] {
		t.Errorf("queue %d, was %d; dropped new %v", len(sb.droppedQ), q, sb.dropped["new"])
	}
}

// a leave of a room with no track forgets its known position, so
// a rejoin starts as a new room.
func TestRoomListLeaveOfUntrackedRoomForgetsPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r05": 40}}
		h, c, _ := startSaved(t, 25, func(cfg *Config) { cfg.Positions = pos })
		c.Take("history", `{"room_id":"r01"}`)
		onLoop(h, func(l *loop) {
			if _, ok := l.knownOf("ada")["r05"]; !ok || l.tracked("r05") != nil {
				t.Fatal("the test needs an untracked room with a known position")
			}
		})
		c.Notify("room_update", `{"left":[{"room_id":"r05"}]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if p, ok := l.knownOf("ada")["r05"]; ok {
				t.Errorf("known position %v stays after a leave", p)
			}
		})
	})
}

// A full listing that is one chain of threads, deepest first, past the
// limit: capListing walks the parents a bounded number of times per room,
// not once per room per ancestor (DESIGN §9.10, a hostile listing).
func TestRoomListCapListingDeepChainIsLinear(t *testing.T) {
	const n = 20000
	rooms := make([]Room, n)
	for i := range n {
		r := Room{ID: fmt.Sprintf("c%05d", n-1-i)}
		if i < n-1 {
			r.Parent = fmt.Sprintf("c%05d", n-2-i)
		}
		rooms[i] = r
	}
	sb := &sidebar{max: 3}
	kept, rowless := sb.capListing(rooms, "", nil)
	if len(kept) != 3 || len(rowless) != n-3 {
		t.Errorf("kept %d rowless %d, want 3 and %d", len(kept), len(rowless), n-3)
	}
	if sb.walked > 4*n {
		t.Errorf("%d parent steps for %d rooms, want at most %d", sb.walked, n, 4*n)
	}
	// The same chain under a large limit: the bound holds, and no more
	// than the limit is kept.
	sb = &sidebar{max: 5000}
	kept, _ = sb.capListing(rooms, "", nil)
	if len(kept) > 5000 || sb.walked > 4*n {
		t.Errorf("kept %d with %d steps, want at most 5000 with at most %d", len(kept), sb.walked, 4*n)
	}
	// A chain whose root the listing does not name keeps nothing of it,
	// with the same bound.
	rooms[n-1].Parent = "gone"
	kept, _ = sb.capListing(rooms, "", nil)
	if len(kept) != 0 || sb.walked > 4*n {
		t.Errorf("kept %d with %d steps, want 0 with at most %d", len(kept), sb.walked, 4*n)
	}
}

// capListing: a chain with a gap, a parent the listing does not name or a
// parent cycle, gets no row, and its members are marked once: a later pick
// of one of them walks nothing.
func TestRoomListCapListingBadChainWalkedOnce(t *testing.T) {
	top := []Room{{ID: "x"}, {ID: "y"}, {ID: "z"}}
	for _, tc := range []struct {
		name  string
		chain []Room
	}{
		{"missing root", []Room{{ID: "t2", Parent: "t1"}, {ID: "t1", Parent: "gone"}}},
		{"cycle", []Room{{ID: "a", Parent: "b"}, {ID: "b", Parent: "a"}}},
	} {
		sb := &sidebar{max: 3}
		kept, rowless := sb.capListing(append(slices.Clone(tc.chain), top...), "", nil)
		if got := idsOf(kept); !slices.Equal(got, []string{"x", "y", "z"}) {
			t.Errorf("%s: kept %v, want [x y z]", tc.name, got)
		}
		if want := []string{tc.chain[0].ID, tc.chain[1].ID}; !slices.Equal(rowless, want) {
			t.Errorf("%s: rowless %v, want %v", tc.name, rowless, want)
		}
		if sb.walked != 2 {
			t.Errorf("%s: %d parent steps, want 2 (the second pick is marked bad)", tc.name, sb.walked)
		}
	}
}
