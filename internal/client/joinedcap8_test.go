package client

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
)

// A waiting room (tail --resume, a joined room with a saved position
// and no row) keeps its position through errors and notices, and loses it
// when a listing no longer names it.

// a listing that no longer names a waiting room forgets its saved position,
// as it does a tracked one's.
func TestRoomListListingWithoutWaitingRoomForgetsItsPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"),
			thread("t1", "zz"))
		h, c := startResume(t, pos, list, nil)
		collect(h)
		onLoop(h, func(l *loop) {
			if !l.waiting("t1") {
				t.Fatal("the test needs t1 to wait")
			}
		})
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		collect(h)
		c.SendServer(histServer)
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1")))
		evs := collect(h)
		onLoop(h, func(l *loop) {
			if got, ok := l.knownOf("ada")["t1"]; ok {
				t.Errorf("position %v of t1 is kept after a listing that does not name it", got)
			}
		})
		var moved []CheckpointMoved
		for _, cm := range eventsOf[CheckpointMoved](evs) {
			if cm.RoomID == "t1" {
				moved = append(moved, cm)
			}
		}
		if !slices.Equal(moved, []CheckpointMoved{{UserID: "ada", RoomID: "t1", C: 0}}) {
			t.Errorf("CheckpointMoved of t1: %v, want one with C 0", moved)
		}
	})
}

// invalid_params to a relist gives up on the room (spec 1.1 uses the code
// for a rejected value too): one Warning, and its saved position and read
// cursor stay.
func TestRoomListInvalidParamsKeepsPositionAndCursor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40}}
		h, c, saved := startSaved(t, 25, func(cfg *Config) { cfg.Positions = pos; cfg.Checkpoints = true })
		c.Take("history", `{"room_id":"r01"}`)
		h.s.Watch("r07")
		collect(h)
		rl := takeRelist(t, c, "r07")
		onLoop(h, func(l *loop) { l.knownOf("ada")["r07"] = 55 })
		c.Send(`{"id":"` + rl.ID + `","error":{"code":-32602,"message":"bad room"}}`)
		evs := collect(h)
		if w := warnings(evs); len(w) != 1 {
			t.Errorf("warnings %q, want one", w)
		}
		onLoop(h, func(l *loop) {
			if l.knownOf("ada")["r07"] != 55 {
				t.Error("the position of r07 went")
			}
		})
		for _, s := range saved.sets {
			if strings.Contains(s, " r07 ") || strings.Contains(s, " r01 0") {
				t.Errorf("saved state changed: %q", s)
			}
		}
		for _, cm := range eventsOf[CheckpointMoved](evs) {
			if cm.RoomID == "r07" {
				t.Errorf("checkpoint moved: %+v", cm)
			}
		}
		if saved.reads["ada"]["r01"] != 90 {
			t.Errorf("read cursors %v: r01's went", saved.reads["ada"])
		}
	})
}

// a transient notice of a waiting room shows at once (DESIGN 6.3); its
// records still print nothing.
func TestRoomListWaitingRoomShowsTransientNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"),
			thread("t1", "zz"))
		h, c := startResume(t, pos, list, nil)
		collect(h)
		onLoop(h, func(l *loop) {
			if !l.waiting("t1") {
				t.Fatal("the test needs t1 to wait")
			}
		})
		c.Notify("message", `{"room_id":"t1","from":{"user_id":"u"},"body":{"text":"notice"}}`)
		c.Notify("message", m("101", "101", "t1"))
		evs := collect(h)
		var notices int
		for _, ma := range eventsOf[MessageApplied](evs) {
			if ma.Change == ChangeNotice && ma.Message.RoomID == "t1" {
				notices++
			}
		}
		if notices != 1 {
			t.Errorf("%d notices shown, want 1", notices)
		}
		if got := printed(evs); len(got) != 1 || got[0] != "" {
			t.Errorf("printed %q: want only the notice (empty message_id)", got)
		}
	})
}

// RoomsListed counts the rooms with no row that have a saved position: the
// ones tail says wait.
func TestRoomListRoomsListedCountsWaitingRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40, "d": 7}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("e", "100", "1"),
			thread("t1", "zz"), roomRec("d", "100", "1"))
		h, _ := startResume(t, pos, list, nil)
		evs := collect(h)
		rl := eventsOf[RoomsListed](evs)
		if len(rl) != 1 {
			t.Fatalf("%d RoomsListed", len(rl))
		}
		// d has a position and is saved ahead of the others: it keeps a row.
		var waiting []string
		for _, id := range rl[0].NoRow {
			if id == "t1" {
				waiting = append(waiting, id)
			}
		}
		if !slices.Equal(rl[0].Waiting, []string{"t1"}) || !slices.Equal(waiting, []string{"t1"}) {
			t.Errorf("Waiting %v, NoRow %v, want t1 among them", rl[0].Waiting, rl[0].NoRow)
		}
	})
}

// N165: a room record's latest_log_id does not cover every record sent
// before the reply, so a recovery's H is at least every log_id seen: the
// record says 100, a live record 105 was dropped, H is 105.
func TestN165_HeadReachesEveryRecordSeen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"t1": 40}}
		list := listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1"), roomRec("d", "100", "1"),
			thread("t1", "zz"))
		h, c := startResume(t, pos, list, nil)
		collect(h)
		c.Notify("message", m("105", "105", "t1"))
		collect(h)
		h.s.Watch("t1")
		collect(h)
		c.Take("history", `{"room_id":"t1","after":"41","before":"105"}`)
	})
}
