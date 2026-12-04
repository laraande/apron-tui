package client

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// views drains the events that have arrived and returns the RoomViews.
func views(h *harness) []RoomView {
	synctest.Wait()
	var out []RoomView
	for {
		select {
		case e := <-h.events:
			if v, ok := e.(RoomView); ok {
				out = append(out, v)
			}
		default:
			return out
		}
	}
}

// ids is the message ids of a view's message rows.
func ids(v RoomView) []store.LogID {
	var out []store.LogID
	for _, r := range v.Rows {
		if r.Kind == store.RowMessage {
			out = append(out, r.Msg.ID)
		}
	}
	return out
}

// msgRows is a view's message rows.
func msgRows(v RoomView) []ViewRow {
	return slices.DeleteFunc(slices.Clone(v.Rows), func(r ViewRow) bool { return r.Kind != store.RowMessage })
}

// The watched room's rows reach the UI as RoomView snapshots
// (docs/DESIGN.md §3): at once on Watch, and after each change, with the
// reactions and the reply target that the row draws (§3.5.4, §4.7).
func TestWatchSendsRoomView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		vs := views(h)
		if len(vs) != 1 || vs[0].RoomID != "a" || vs[0].You != "ada" || len(ids(vs[0])) != 0 {
			t.Fatalf("on Watch: %+v", vs)
		}
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		vs = views(h)
		if len(vs) != 1 || !slices.Equal(ids(vs[0]), []store.LogID{101}) {
			t.Fatalf("after a message: %+v", vs)
		}
		c.Notify("reactions", `{"log_id":"102","message_id":"101","room_id":"a","reactions":[{"from":{"user_id":"ada"},"emojis":["🎉"]}]}`)
		c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"a","from":{"user_id":"u"},"body":{"text":"re"},"reply_to":{"message_id":"101"}}`)
		c.Notify("message", `{"message_id":"104","log_id":"104","room_id":"a","from":{"user_id":"u"},"body":{"text":"re"},"reply_to":{"message_id":"9"}}`)
		time.Sleep(ViewEvery)
		vs = views(h)
		if len(vs) == 0 {
			t.Fatal("no view after reactions and replies")
		}
		v := vs[len(vs)-1]
		if !slices.Equal(ids(v), []store.LogID{101, 103, 104}) {
			t.Fatalf("rows %v", ids(v))
		}
		rows := msgRows(v)
		if r := rows[0].Reactions; len(r) != 1 || r[0].Emoji != "🎉" || !slices.Equal(r[0].UserIDs, []string{"ada"}) {
			t.Errorf("reactions %+v", r)
		}
		if rp := rows[1].Reply; rp == nil || rp.ID != 101 {
			t.Errorf("reply target %+v", rp)
		}
		if rp := rows[2].Reply; rp != nil || rows[2].Msg.ReplyTo != 9 {
			t.Errorf("a target not held: %+v, ReplyTo %d", rp, rows[2].Msg.ReplyTo)
		}
	})
}

// A change elsewhere sends no RoomView, and a burst of changes sends at
// most one view per ViewEvery: the last one holds them all.
func TestRoomViewCoalesced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		views(h)
		c.Notify("message", m("101", "101", "b"))
		time.Sleep(ViewEvery)
		if vs := views(h); len(vs) != 0 {
			t.Errorf("a message in another room sent %d views", len(vs))
		}
		for i := range 20 {
			id := fmt.Sprint(110 + i)
			c.Notify("message", m(id, id, "a"))
		}
		synctest.Wait()
		first := views(h)
		time.Sleep(ViewEvery)
		later := views(h)
		if len(first)+len(later) > 2 || len(later) != 1 || len(ids(later[0])) != 20 {
			t.Errorf("a burst: %d views at once, %d later, last %v", len(first), len(later), later)
		}
	})
}

// Watch between connections sends the stored rows at once: switching rooms
// while reconnecting shows what is held (docs/DESIGN.md §5.5 keeps the
// store). Watch("") stops the views.
func TestWatchBetweenConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("101", "101", "a"))
		synctest.Wait()
		c.Close()
		h.nextBackoff()
		h.s.Watch("a")
		vs := views(h)
		if len(vs) != 1 || !slices.Equal(ids(vs[0]), []store.LogID{101}) {
			t.Errorf("between connections: %+v", vs)
		}
		h.s.Watch("")
		if vs := views(h); len(vs) != 0 {
			t.Errorf("Watch(\"\") sent %+v", vs)
		}
	})
}

// The view is built at most every ViewEvery however many frames come, and
// not again while nothing comes; the coalescing timer is one, not one more
// per view (found by the code review).
func TestRoomViewWorkBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		views(h)
		var before int
		onLoop(h, func(l *loop) { before = l.st.view.builds })
		for i := range 100 {
			id := fmt.Sprint(200 + i)
			c.Notify("message", m(id, id, "b"))
			time.Sleep(time.Millisecond)
		}
		time.Sleep(10 * ViewEvery)
		onLoop(h, func(l *loop) {
			// 100 ms of frames, then quiet: about 100/33 builds, plus the
			// one after the last frame.
			if n := l.st.view.builds - before; n > 6 {
				t.Errorf("%d views built for 100 frames of another room", n)
			}
			if n := len(l.timers); n > 2 {
				t.Errorf("%d timers kept", n)
			}
		})
		if vs := views(h); len(vs) != 0 {
			t.Errorf("another room's frames sent %d views", len(vs))
		}
	})
}

// §4.4: a tombstone shows no reactions, nor "+N more" (found by the spec
// review).
func TestRoomViewTombstoneHidesReactions(t *testing.T) {
	st := store.New(store.Config{Limits: store.Limits{ReactionSets: 1}})
	st.ApplyMessage(jsontext.Value(m("101", "101", "a")))
	st.ApplyReactions(jsontext.Value(`{"log_id":"102","message_id":"101","room_id":"a","reactions":[{"from":{"user_id":"u1"},"emojis":["🎉"]},{"from":{"user_id":"u2"},"emojis":["🎉"]}]}`))
	if rows := msgRows(roomView(st, "a", "ada")); len(rows) != 1 || rows[0].NotKept != 1 {
		t.Fatalf("before the tombstone: %+v", rows)
	}
	st.ApplyMessage(jsontext.Value(`{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"u"},"deleted":true}`))
	rows := msgRows(roomView(st, "a", "ada"))
	if len(rows) != 1 || !rows[0].Msg.Deleted || rows[0].Reactions != nil || rows[0].NotKept != 0 {
		t.Errorf("tombstone row %+v", rows)
	}
}

// N84: after a change to another account, the watched room shows no rows
// until the rooms are listed for it, also between connections: they may be
// the previous identity's (§3.3.3; found by the spec review). The same
// account under a new user_id (N70) keeps them.
func TestN84_NoRowsUntilListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || vs[len(vs)-1].You != "bob" || len(vs[len(vs)-1].Rows) != 0 || vs[len(vs)-1].Mode != store.Loading {
			t.Fatalf("before the listing: %+v", vs)
		}
		c.Close()
		h.nextBackoff()
		h.s.Watch("a")
		if vs := views(h); len(vs) != 1 || len(vs[0].Rows) != 0 {
			t.Errorf("between connections: %+v", vs)
		}
		_ = rl // never answered: the connection ends first
	})
}

func TestN84_SameAccountKeepsRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"ada2","name":"Ada"},"old":{"user_id":"ada"}}`)
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || vs[len(vs)-1].You != "ada2" || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{101}) {
			t.Errorf("same account: %+v", vs)
		}
	})
}

// N84: when no listing will come for the new account (room_list
// unsupported, N62), the previous identity's rooms go and the pane shows
// rows again, the new account's (found by the re-check of the review
// fixes: the rows stayed hidden for the session).
func TestN84_UnsupportedListingShowsRows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		views(h)
		c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
		rl := c.Take("room_list", "")
		c.ReplyError(rl.ID, -32601, "unsupported")
		c.Notify("message", m("130", "130", "a"))
		time.Sleep(ViewEvery)
		vs := views(h)
		if len(vs) == 0 || !slices.Equal(ids(vs[len(vs)-1]), []store.LogID{130}) {
			t.Fatalf("after an unsupported listing: %+v", vs)
		}
	})
}

// The watched room is the store's room in view, at the bottom, so
// eviction trims other rooms first (docs/DESIGN.md §4.6; owed by d1's spec
// review).
func TestWatchSetsStoreView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		inView := func() (room string) {
			synctest.Wait()
			inspect(h, func(s *store.Store) { room = s.ViewRoom() })
			return room
		}
		if r := inView(); r != "" {
			t.Fatalf("before Watch: %q", r)
		}
		h.s.Watch("a")
		if r := inView(); r != "a" {
			t.Errorf("after Watch(a): %q", r)
		}
		h.s.Watch("b")
		c.Notify("message", m("101", "101", "a"))
		time.Sleep(ViewEvery)
		if r := inView(); r != "b" {
			t.Errorf("after Watch(b): %q", r)
		}
		h.s.Watch("")
		if r := inView(); r != "" {
			t.Errorf("after Watch(\"\"): %q", r)
		}
	})
}

// Watched before the first frame, when there is no store yet: the store
// learns it once the server frame makes one (M2.2d2 spec review).
func TestWatchBeforeStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		h.s.Watch("a")
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		time.Sleep(ViewEvery)
		synctest.Wait()
		var room string
		inspect(h, func(s *store.Store) { room = s.ViewRoom() })
		if room != "a" {
			t.Errorf("in view: %q", room)
		}
	})
}
