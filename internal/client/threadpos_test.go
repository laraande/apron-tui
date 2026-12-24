package client

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tRec is joined thread t of room a, latest_log_id latest.
func tRec(latest string) string {
	return `{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"` + latest + `","history_log_id":"1"}`
}

// threadLive is a session that saves, signed in as ada with the saved
// checkpoints cps, whose room a (tip 120) is recovered and whose thread t
// (latest_log_id 100) is joined and not opened.
func threadLive(t *testing.T, cps map[string]store.LogID, mut ...func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn, *memSaved) {
	t.Helper()
	saved := &memSaved{cps: map[string]map[string]store.LogID{"ada": cps}}
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(c *Config) {
		tokenSaved(saved, nil)(c)
		for _, f := range mut {
			f(c)
		}
	})
	c := srv.Accept()
	connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("100")))
	pageA120(c)
	return srv, h, c, saved
}

// threadMarks is the changes of the threads' marks in the RoomLists and
// RoomMarks so far, as "t=true" (a room that goes has none).
func threadMarks(h *harness) []string { return markChanges(h, collect(h)) }

// markChanges is the changes of the threads' marks in the RoomLists and
// RoomMarks of evs, as threadMarks gives them.
func markChanges(h *harness, evs []Event) []string {
	var out []string
	for _, e := range evs {
		now := map[string]bool{}
		switch e := e.(type) {
		case RoomList:
			for _, r := range e.Rooms {
				if r.Changed {
					now[r.ID] = true
				}
			}
		case RoomMarks:
			maps.Copy(now, h.changed)
			for _, r := range e.Rooms {
				if r.Changed {
					now[r.ID] = true
				} else {
					delete(now, r.ID)
				}
			}
		default:
			continue
		}
		for _, id := range slices.Sorted(maps.Keys(h.changed)) {
			if !now[id] {
				out = append(out, id+"=false")
			}
		}
		for _, id := range slices.Sorted(maps.Keys(now)) {
			if !h.changed[id] {
				out = append(out, id+"=true")
			}
		}
		h.changed = now
	}
	return out
}

// checkpointSets are the saves of checkpoints, "checkpoint ada t 130".
func checkpointSets(s *memSaved) []string {
	var out []string
	for _, x := range s.sets {
		if strings.HasPrefix(x, "checkpoint ") {
			out = append(out, x)
		}
	}
	return out
}

// M3.1a B3 (spec 4.2.3: thread messages cause no updated): a joined thread
// that is not open is "changed" while its newest known position is past
// its saved T: a record's latest_log_id, a live record that is not your own
// message; your own does not set it. B5: a mark read of the server clears
// it and saves T.
func TestN140_ThreadChangedPastT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("at T: %v", got)
		}
		// Your own message, from this or another client, is no news.
		c.Notify("message", from("105", "t", "ada"))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("own message: %v", got)
		}
		c.Notify("message", from("130", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("another's message: %v", got)
		}
		// An updated with a later latest_log_id keeps it, with no new event.
		c.Notify("room_update", `{"updated":[`+tRec("150")+`]}`)
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("updated: %v", got)
		}
		h.mark(MarkAsk{ID: 1, All: true})
		if got := threadMarks(h); !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("mark read all: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 150") {
			t.Errorf("T not saved: %v", got)
		}
		// Nothing newer: no mark again.
		c.Notify("message", from("140", "t", "bob"))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("older than T: %v", got)
		}
	})
}

// M3.1a B3: a record of the listing alone sets it, after a reconnect.
func TestN140_ListingPastT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("160")))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("listing: %v", got)
		}
	})
}

// M3.1a B4, N140: a thread with no saved T takes its newest known
// position when first seen as its T and saves it: no mark until something
// newer comes.
func TestN140_FirstSeenPositionIsT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, nil)
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("first seen: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 100") {
			t.Errorf("T not saved: %v", got)
		}
		c.Notify("message", from("110", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("after: %v", got)
		}
	})
}

// M3.1a B5, N140: opening the thread clears the mark and moves T to its
// newest position.
func TestN140_OpeningClearsMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("marked: %v", got)
		}
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("130", "130", false, "130", "1", from("130", "t", "bob")))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("opened: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T not saved: %v", got)
		}
		// An opened thread is tracked: a later record has no mark.
		c.Notify("message", from("140", "t", "bob"))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("opened thread: %v", got)
		}
	})
}

// M3.1a B5: a mark read of the thread itself (the room `m` is in).
func TestN140_MarkReadOfThreadClearsMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.mark(MarkAsk{ID: 1, Room: "t"})
		evs := collect(h)
		got := markChanges(h, evs)
		if !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("mark read: %v", got)
		}
		// It counts as a room that showed a mark ("marked read", not
		// "nothing unread").
		if mk := eventsOf[Marked](evs); len(mk) != 1 || !mk[0].Cleared["t"] {
			t.Errorf("Marked %+v", mk)
		}
	})
}

// M3.1a B5: /read all clears a marked thread, which holds no R, and
// counts it in Cleared (found by the re-check of the fixes).
func TestN140_MarkReadAllClearsThreadMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.mark(MarkAsk{ID: 1, All: true})
		evs := collect(h)
		got := markChanges(h, evs)
		if !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("/read all: %v", got)
		}
		if mk := eventsOf[Marked](evs); len(mk) != 1 || !mk[0].Cleared["t"] {
			t.Errorf("Marked %+v", mk)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T not saved: %v", got)
		}
	})
}

// N3: a mark the session drops, as made by another account, clears no
// thread's "changed" mark and saves no T, for the thread itself and for
// /read all; the same marks made as ada then do (M3.1a B5).
func TestN3_DroppedMarkKeepsThreadMark(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		for i, a := range []MarkAsk{{ID: 1, Room: "t", User: "bob"}, {ID: 2, All: true, User: "bob"}} {
			h.mark(a)
			evs := collect(h)
			if got := markChanges(h, evs); len(got) != 0 {
				t.Fatalf("ask %d: thread marks %+v", i+1, got)
			}
			if mk := eventsOf[Marked](evs); len(mk) != 1 || !mk[0].Dropped || len(mk[0].Cleared) != 0 {
				t.Fatalf("ask %d: Marked %+v", i+1, mk)
			}
		}
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 130") {
			t.Fatalf("T saved by a dropped mark: %v", got)
		}
		h.mark(MarkAsk{ID: 3, All: true})
		if got := threadMarks(h); !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("/read all as ada: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T not saved: %v", got)
		}
	})
}

// M3.1a B6: no thread has a mark without history or without rooms, and
// the mark goes when the server loses the capability.
func TestN140_NoMarkWithoutHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		saved := &memSaved{cps: map[string]map[string]store.LogID{"ada": {"t": 100}}}
		h := start(t, srv, tokenSaved(saved, nil))
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "120", "1"), tRec("150")))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("without history: %v", got)
		}
	})
}

// M3.1a B1: a tracked room's C is saved as it moves, and forgotten when
// the room is left; its read cursor stays.
func TestSessionSavesCheckpoints(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, nil)
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada a 120") {
			t.Fatalf("recovered: %v", got)
		}
		c.Notify("message", from("125", "a", "bob"))
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada a 125") {
			t.Fatalf("live: %v", got)
		}
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		threadMarks(h)
		if got := checkpointSets(saved); got[len(got)-1] != "checkpoint ada a 0" {
			t.Fatalf("left: %v", got)
		}
		if slices.Contains(saved.sets, "read ada a 0") {
			t.Errorf("the read cursor was forgotten: %v", saved.sets)
		}
	})
}

// M3.1a B1: a full listing that no longer names a room forgets its
// checkpoint, and a thread's.
func TestSessionForgetsCheckpointsNotListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1")))
		threadMarks(h)
		got := checkpointSets(saved)
		if !slices.Contains(got, "checkpoint ada t 0") {
			t.Fatalf("thread not forgotten: %v", got)
		}
	})
}

// M3.1a B1, C2: a guest that is new on each connection saves no
// checkpoint.
func TestSessionSavesNoCheckpointForGuest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Saved = saved })
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		pageA120(c)
		threadMarks(h)
		if len(saved.sets) != 0 {
			t.Errorf("a guest saved %v", saved.sets)
		}
	})
}

// M3.1a B1, I3 at shutdown: once the session's context is done, nothing
// is saved or forgotten, as nothing is reported.
func TestSessionSavesNoCheckpointAfterEnd(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	saved := &memSaved{}
	s := &Session{cfg: Config{}, events: make(chan Event, 4)}
	l := &loop{s: s, ctx: ctx, store: store.New(store.Config{}),
		st: &sessionState{userID: "ada", tracks: map[string]*track{"a": {phase: PhaseLive}}}}
	l.st.saved, l.st.ctx = saved, ctx
	l.st.savedFor, l.st.savedCPs = "ada", map[string]store.LogID{"a": 5, "t": 5}
	l.store.Cover("a", 1, 10)
	l.moved("a")
	l.forget("a")
	// A mark read taken in the last sync, and a room left in it (found by
	// the code and spec reviews).
	l.st.threadNewest = map[string]store.LogID{"t": 20}
	l.st.markThreads("t", false)
	l.st.leftRead("t", "left")
	if len(saved.sets) != 0 {
		t.Errorf("saved after cancel: %v", saved.sets)
	}
}

// M3.1a B2, D-m3: reporting C (Config.Checkpoints) does not seed. A user
// who signs in again in the same process (as another user and back) is
// not resumed from the C known in the process: the room recovers from its
// newest page, as at a restart. Only Config.Positions seeds (tail
// --resume).
func TestDm3_ReportingCheckpointsSeedsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(c *Config) {
			c.Checkpoints = true
			c.PageCap = func(string) int { return 5 }
		})
		c.Notify("message", m("110", "110", "a"))
		drain(h)
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("b", "10", "1")))
		hr := c.Take("history", `{"room_id":"b","before":"10"}`)
		c.Reply(hr.ID, page("", "", false, "10", "1"))
		c.Notify("user", `{"you":{"user_id":"ada"}}`)
		rl = c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		// From C = 110 it would ask after 110; the newest page is before 130.
		hr = c.Take("history", `{"room_id":"a","before":"130"}`)
		if strings.Contains(string(hr.Params), `"after"`) {
			t.Errorf("resumed from a known C: %s", hr.Raw)
		}
		onLoop(h, func(*loop) {
			if h.s.st.known != nil {
				t.Errorf("positions known without Positions: %v", h.s.st.known)
			}
		})
	})
}

// M3.1a B2, D-m3: a session that resumes from saved positions takes no
// page cap, since C reaches H past the gap a cap leaves (§6.4 step 5).
func TestDm3_NewRefusesPositionsWithPageCap(t *testing.T) {
	cfg := Config{Address: "wss://example.test/ws",
		Positions: map[string]map[string]proto.LogID{"ada": {"a": 5}},
		PageCap:   func(string) int { return 5 }}
	if _, err := New(cfg); err == nil {
		t.Error("New took Positions with PageCap")
	}
	cfg.PageCap = nil
	if _, err := New(cfg); err != nil {
		t.Errorf("Positions alone: %v", err)
	}
}

// M3.1a B3, C5: your own message posted from another client is no news,
// after the listing that carries it too (found by the code and spec
// reviews): it raises T when nothing unseen lies before it. One after
// another's message leaves the mark.
func TestN140_OwnMessageIsNoNewsAfterListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("110", "t", "ada"))
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 110") {
			t.Errorf("T not raised: %v", got)
		}
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("110")))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("own message in the listing: %v", got)
		}
		c.Notify("message", from("115", "t", "bob"))
		c.Notify("message", from("118", "t", "ada"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("another's message before your own: %v", got)
		}
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 118") {
			t.Errorf("T passed an unseen record: %v", got)
		}
	})
}

// M3.1a B3, B5: news, then your own message, then a mark read: T moves
// past your own message, so the next listing, whose latest_log_id it is,
// marks nothing (found by the re-check of the fixes).
func TestN140_MarkReadPastOwnMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("115", "t", "bob"))
		c.Notify("message", from("118", "t", "ada"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("news: %v", got)
		}
		h.mark(MarkAsk{ID: 1, Room: "t"})
		if got := threadMarks(h); !slices.Equal(got, []string{"t=false"}) {
			t.Fatalf("mark read: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 118") {
			t.Errorf("T short of your own message: %v", got)
		}
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("118")))
		if got := threadMarks(h); len(got) != 0 {
			t.Errorf("own message marked after a mark read: %v", got)
		}
	})
}

// M3.1a B5, I3: opening a thread saves T only as its records are held,
// never from a head its recovery has not reached (found by the code and
// spec reviews).
func TestN140_OpeningSavesTAsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		synctest.Wait()
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 130") {
			t.Fatalf("T saved before the page: %v", got)
		}
		c.Reply(hr.ID, page("130", "130", false, "130", "1", from("130", "t", "bob")))
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T not saved after the page: %v", got)
		}
	})
}

// M3.1a B1, B4, N3: a thread whose log started over takes the new log's
// position as T; the old log's T would hide its news (found by the code
// and spec reviews).
func TestN140_LogRestartForgetsT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("130", "130", false, "130", "1", from("130", "t", "bob")))
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 130") {
			t.Fatalf("opened: %v", got)
		}
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("50")))
		hr = c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("50", "50", false, "50", "1", from("50", "t", "bob")))
		threadMarks(h)
		got := checkpointSets(saved)
		if !slices.Contains(got, "checkpoint ada t 50") {
			t.Errorf("T kept from the old log: %v", got)
		}
	})
}

// M3.1a B1: a room left while the program was closed, which the saved
// state still names, loses its checkpoint at the first full listing
// (found by the spec review).
func TestSessionForgetsCheckpointsLeftWhileClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, _, saved := threadLive(t, map[string]store.LogID{"t": 100, "gone": 40})
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada gone 0") {
			t.Errorf("not forgotten: %v", got)
		}
	})
}

// M3.1a B6, C8: the mark goes when the server loses history, or rooms.
func TestN140_MarkGoesWithCapability(t *testing.T) {
	for _, caps := range []string{`["rooms"]`, `["history"]`} {
		t.Run(caps, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
				threadMarks(h)
				c.Notify("message", from("130", "t", "bob"))
				if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
					t.Fatalf("marked: %v", got)
				}
				c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":` + caps + `}`)
				if got := threadMarks(h); !slices.Equal(got, []string{"t=false"}) {
					t.Fatalf("after the loss: %v", got)
				}
			})
		})
	}
}

// M3.1a B2, C3: the UI's session (Saved, a page cap, no Positions) opens
// a room with a saved C at its newest page after a restart.
func TestDm3_SavedCheckpointIsNoResumePoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saved := &memSaved{cps: map[string]map[string]store.LogID{"ada": {"a": 110}}}
		srv := fakeserver.StartMem(t)
		start(t, srv, func(c *Config) {
			tokenSaved(saved, nil)(c)
			c.PageCap = func(string) int { return 5 }
		})
		c := srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "130", "1")))
		hr := c.Take("history", `{"room_id":"a","before":"130"}`)
		if strings.Contains(string(hr.Params), `"after"`) {
			t.Errorf("resumed from the saved C: %s", hr.Raw)
		}
	})
}

// M3.1a B1, B4, N3: a thread whose log started over while apron-tui was
// closed: the listing's latest_log_id is below the saved T, so T is
// forgotten and the new log's position taken again; the old T would hide
// the new log's news until its ids passed it (found by the second code
// review).
func TestN140_LogRestartWhileClosedForgetsT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 130})
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("listed: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 100") {
			t.Errorf("T kept from the old log: %v", got)
		}
		c.Notify("message", from("120", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Errorf("news of the new log: %v", got)
		}
	})
}

// M3.1a B5, I3: a mark read in an opened thread saves no T from a head
// its recovery has not reached; T follows the tip (found by the second
// code review).
func TestN140_MarkReadInOpenedThreadSavesTAsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.s.Watch("t")
		c.Take("history", `{"room_id":"t"}`)
		synctest.Wait()
		h.mark(MarkAsk{ID: 1, Room: "t"})
		collect(h)
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 130") {
			t.Errorf("T saved before the page: %v", got)
		}
	})
}

// M3.1a B3, N140 (the user's decision, 2026-12-16): every live record past T
// of a joined thread that is not open marks it, not only messages: a
// reactions record counts as the next listing's latest_log_id would.
func TestN140_LiveReactionMarksThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		c.Notify("reactions", `{"log_id":"90","message_id":"1","room_id":"t","reactions":[{"from":{"user_id":"bob"},"emojis":["x"]}]}`)
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("at or below T: %v", got)
		}
		c.Notify("reactions", `{"log_id":"110","message_id":"1","room_id":"t","reactions":[{"from":{"user_id":"bob"},"emojis":["x"]}]}`)
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("reactions past T: %v", got)
		}
	})
}

// M3.1a B3, N140: a live membership record (a join or leave) past T marks
// the thread.
func TestN140_LiveMembershipMarksThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		c.Notify("room_update", `{"memberships":[{"log_id":"110","room_id":"t","members":[{"user":{"user_id":"bob"},"joined":true}]}]}`)
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("join past T: %v", got)
		}
		h.mark(MarkAsk{ID: 1, All: true})
		threadMarks(h)
		c.Notify("room_update", `{"memberships":[{"log_id":"120","room_id":"t","members":[{"user":{"user_id":"bob"},"joined":false}]}]}`)
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("leave past T: %v", got)
		}
	})
}

// M3.1a B4, N3, N140: a direct thread whose log starts over while apron-tui
// runs takes the new log's position as T: a listing's latest_log_id is the
// log's greatest (spec 4.2.1), whatever was seen before (found by the
// re-check of the fixes).
func TestN140_LogRestartInProcessForgetsT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("message", from("130", "t", "bob"))
		threadMarks(h)
		h.mark(MarkAsk{ID: 1, Room: "t"})
		threadMarks(h)
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("50")))
		threadMarks(h)
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 0") {
			t.Errorf("T kept from the old log: %v", got)
		}
		c.Notify("message", from("60", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Errorf("news of the new log hidden: %v", got)
		}
	})
}

// N140: an updated record's latest_log_id is from its last record change
// (spec 4.2.3), not the log's greatest: a lower one keeps T.
func TestN140_UpdatedLowerHeadKeepsT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("room_update", `{"updated":[`+tRec("50")+`]}`)
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("mark changed: %v", got)
		}
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 0") || slices.Contains(got, "checkpoint ada t 50") {
			t.Errorf("T forgotten: %v", got)
		}
		c.Notify("message", from("110", "t", "bob"))
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Errorf("past the old T: %v", got)
		}
	})
}

// N140 (the user's decision, 2026-12-16): your own live reaction is no
// news, like your own message (a live reactions record carries one
// element, its acting user, spec 4.7), also after the listing that carries
// it.
func TestN140_OwnReactionIsNoNews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("reactions", `{"log_id":"110","message_id":"1","room_id":"t","reactions":[{"from":{"user_id":"ada"},"emojis":["x"]}]}`)
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("own reaction: %v", got)
		}
		if got := checkpointSets(saved); !slices.Contains(got, "checkpoint ada t 110") {
			t.Errorf("T not raised: %v", got)
		}
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("110")))
		if got := threadMarks(h); len(got) != 0 {
			t.Fatalf("listing after own reaction: %v", got)
		}
	})
}

// N140: a live reactions record whose `from` is not a user object (a
// server that breaks §4.7) is still routed as any other: who reacted only
// decides whether it is your own, never whether the record counts.
func TestN140_ReactionWithBadFromStillCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c, _ := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		c.Notify("reactions", `{"log_id":"110","message_id":"1","room_id":"t","reactions":[{"from":"bob","emojis":["x"]}]}`)
		if got := threadMarks(h); !slices.Equal(got, []string{"t=true"}) {
			t.Fatalf("reaction with a bad from: %v", got)
		}
	})
}

// N3, N140: a lower head at a listing does not forget T of an opened thread
// here: its recovery finds the restart (a tracked thread, Config.OpenThreads,
// is forgotten by its recovery at once, so its guard has no visible effect).
func TestN140_LogRestartKeepsOpenedThreadT(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c, saved := threadLive(t, map[string]store.LogID{"t": 100})
		threadMarks(h)
		h.s.Watch("t")
		hr := c.Take("history", `{"room_id":"t"}`)
		c.Reply(hr.ID, page("130", "130", false, "130", "1", from("130", "t", "bob")))
		threadMarks(h)
		c.Close()
		c = srv.Accept()
		connectSaving(t, c, listing(roomRec("a", "120", "1"), tRec("50")))
		threadMarks(h)
		if got := checkpointSets(saved); slices.Contains(got, "checkpoint ada t 0") {
			t.Errorf("T forgotten for an opened thread before its recovery: %v", got)
		}
	})
}
