package client

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Step 7, "fill for unread counts", and the cap of each recovery
// (docs/DESIGN.md §6.4 steps 3 and 7, decision 3; slice M2.4a1, B4, B5).

// C11, B4: after a recovery whose tip starts above R + 1, the tip pages
// older until it reaches R + 1 or F, so that the count is exact.
func TestFillForUnread(t *testing.T) {
	// R known: R + 1, here below F, so the fill stops at F.
	t.Run("R", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
			var r store.LogID
			synctest.Wait()
			onLoop(h, func(*loop) { r = h.s.st.reads["a"].r })
			if r != 100 {
				t.Fatalf("R %d", r)
			}
			c.Close()
			c = srv.Accept()
			// Step 2: F passed C + 1; the room starts again from the newest
			// page, whose tip starts above R + 1.
			connect(t, c, listing(roomRec("a", "1000", "500")), nil)
			hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "500", m("900", "900", "a")))
			hr = c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
			if _, ok := hr.Keys["after"]; ok {
				t.Fatalf("fill page with after: %s", hr.Raw)
			}
			c.Reply(hr.ID, page("601", "800", true, "1000", "500", m("700", "700", "a")))
			hr = c.Take("history", `{"room_id":"a","before":"600"}`)
			c.Reply(hr.ID, page("500", "600", false, "1000", "500", m("550", "550", "a")))
			noRequest(t, c, "history") // F reached
			wantSegs(t, h, "a", "[500 1000]")
			if u := unreads(h)["a"]; u.Count != 3 || u.Lower {
				t.Errorf("unread %+v", u)
			}
		})
	})
	// A room joined while running counts all it holds (N96): the target
	// is 1. The fill stops at the cap, and a later recovery shares its
	// cap between its forward pages and its fill.
	t.Run("joined", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 2 } })
			c.Notify("room_update", `{"joined":[`+roomRec("b", "1000", "1")+`]}`)
			hr := c.Take("history", `{"room_id":"b","before":"1000"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("900", "900", "b")))
			hr = c.Take("history", `{"room_id":"b","before":"800"}`)
			c.Reply(hr.ID, page("601", "800", true, "1000", "1", m("700", "700", "b")))
			hr = c.Take("history", `{"room_id":"b","before":"600"}`)
			c.Reply(hr.ID, page("401", "600", true, "1000", "1", m("500", "500", "b")))
			noRequest(t, c, "history") // two pages: the cap
			wantSegs(t, h, "b", "[401 1000]")
			if u := unreads(h)["b"]; u.Count != 3 || !u.Lower {
				t.Errorf("unread %+v", u)
			}
			c.Close()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "1300", "1")), nil)
			hr = c.Take("history", `{"room_id":"b","after":"1001","before":"1300"}`)
			c.Reply(hr.ID, page("1001", "1300", false, "1300", "1", m("1200", "1200", "b")))
			// One forward page counted: one page of fill is left.
			hr = c.Take("history", `{"room_id":"b","before":"400"}`)
			c.Reply(hr.ID, page("201", "400", true, "1300", "1", m("300", "300", "b")))
			noRequest(t, c, "history")
			wantSegs(t, h, "b", "[201 1300]")
			if u := unreads(h)["b"]; u.Count != 5 || !u.Lower {
				t.Errorf("unread %+v", u)
			}
			// Two forward pages, the last with more: false, reach the cap
			// of 2: no page of fill (found by the code review: the last
			// forward page was not counted).
			c.Close()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "1600", "1")), nil)
			hr = c.Take("history", `{"room_id":"b","after":"1301","before":"1600"}`)
			c.Reply(hr.ID, page("1301", "1400", true, "1600", "1"))
			hr = c.Take("history", `{"room_id":"b","after":"1401","before":"1600"}`)
			c.Reply(hr.ID, page("1401", "1600", false, "1600", "1"))
			noRequest(t, c, "history")
			wantSegs(t, h, "b", "[201 1600]")
		})
	})
	// No cap (tail): no fill. No target (a room's first recovery, N96: what
	// it holds is read): no fill.
	t.Run("none", func(t *testing.T) {
		for _, capped := range []bool{false, true} {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, func(cfg *Config) {
					if capped {
						cfg.PageCap = func(string) int { return 5 }
					}
				})
				c := srv.Accept()
				connect(t, c, listing(roomRec("a", "1000", "1")), nil)
				hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
				c.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("900", "900", "a")))
				noRequest(t, c, "history")
				if !capped {
					c.Notify("room_update", `{"joined":[`+roomRec("b", "1000", "1")+`]}`)
					hr = c.Take("history", `{"room_id":"b","before":"1000"}`)
					c.Reply(hr.ID, page("801", "1000", true, "1000", "1"))
					noRequest(t, c, "history")
				}
				_ = h
			})
		}
	})
	// C0 + 1 of a saved checkpoint, with no R known yet.
	t.Run("C0", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, func(cfg *Config) {
				cfg.PageCap = func(string) int { return 5 }
				cfg.Positions = map[string]map[string]proto.LogID{"ada": {"a": 300}}
			})
			c := srv.Accept()
			// F above C0 + 1: step 2 clears the room, which starts again
			// from the newest page.
			connect(t, c, listing(roomRec("a", "1000", "350")), nil)
			hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
			c.Reply(hr.ID, page("801", "1000", true, "1000", "350"))
			hr = c.Take("history", `{"room_id":"a","before":"800"}`)
			c.Reply(hr.ID, page("350", "800", false, "1000", "350"))
			noRequest(t, c, "history")
			wantSegs(t, h, "a", "[350 1000]")
		})
	})
}

// C12, B5: the room in view when its recovery starts recovers with a cap
// of 20 pages, another with 5 (the UI's PageCap); watching a room after its
// recovery started does not change its cap.
func TestPageCapInView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sess atomic.Pointer[Session]
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(cfg *Config) {
			cfg.PageCap = func(room string) int {
				if s := sess.Load(); s != nil && s.Watched() == room {
					return 20
				}
				return 5
			}
		})
		sess.Store(h.s)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("c", "100", "1")), nil)
		for range 3 {
			hr := c.Take("history", "")
			c.Reply(hr.ID, page("", "", false, "100", "1"))
		}
		h.s.Watch("a")
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "10000", "1"), roomRec("b", "10000", "1"), roomRec("c", "10000", "1")), nil)
		fwd := map[string]int{}
		newest := map[string]bool{}
		for len(newest) < 3 {
			synctest.Wait()
			f, ok := c.TryTake("history", "")
			if !ok {
				t.Fatalf("no request; forward pages %v", fwd)
			}
			var p struct {
				RoomID string `json:"room_id"`
				After  string `json:"after"`
			}
			if err := proto.Unmarshal(f.Params, &p); err != nil {
				t.Fatal(err)
			}
			if p.After == "" {
				newest[p.RoomID] = true
				c.Reply(f.ID, page("9901", "10000", true, "10000", "1"))
				continue
			}
			fwd[p.RoomID]++
			if p.RoomID == "b" && fwd["b"] == 1 {
				h.s.Watch("b") // its recovery runs: its cap stays 5
			}
			a, _ := strconv.Atoi(p.After)
			c.Reply(f.ID, page(p.After, strconv.Itoa(a+9), true, "10000", "1"))
		}
		if fwd["a"] != 20 || fwd["b"] != 5 || fwd["c"] != 5 {
			t.Errorf("forward pages %v, want a 20, b 5, c 5", fwd)
		}
	})
}

// C5, V-P-5, decision 3: a room that recovered with the cap keeps its gap
// when it is watched: watching it sends no history, and its gap row shows.
func TestCappedRoomOpensQuietly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := gapRoom(t, nil)
		v := lastView(t, h, "a")
		if !hasRow(v, store.RowGap) {
			t.Errorf("rows %v", kinds(v))
		}
		noRequest(t, c, "history")
		wantSegs(t, h, "a", "[1 500] [801 1000]")
		if v.Load != nil {
			t.Errorf("load %+v", v.Load)
		}
	})
}

// C20, B4, decision 3, V-P-5: step 7 never pages into a gap. A room a
// capped recovery left with a gap sends no history on a later recovery
// with nothing new, though its tip starts above R + 1, and its count stays
// a lower bound until the user loads the gap.
func TestFillStopsAtGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "1")), nil)
		noRequest(t, c, "history")
		wantSegs(t, h, "a", "[1 500] [801 1000]")
		synctest.Wait()
		var lower bool
		onLoop(h, func(*loop) {
			rs := h.s.st.reads["a"]
			lower = rs != nil && h.s.st.lower("a", rs.r)
		})
		if !lower {
			t.Errorf("count not a lower bound")
		}
	})
}

// B3, B4 (found by the code review): a held load whose segment went at the
// recovery is dropped, and step 7 still runs, so the count is exact.
func TestFillAfterHeldLoadDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := gapRoom(t, nil)
		c.Close()
		synctest.Wait()
		h.s.LoadGap("a", 501, FromAbove) // held: no connection
		c = srv.Accept()
		// F at 700: step 6 trims the segment [1 500] the held load
		// continues; one forward page leaves one page of the cap of 2.
		connect(t, c, listing(roomRec("a", "1200", "700")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"1001","before":"1200"}`)
		c.Reply(hr.ID, page("1001", "1200", false, "1200", "700"))
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		if _, ok := hr.Keys["after"]; ok {
			t.Fatalf("not a fill page: %s", hr.Raw)
		}
		c.Reply(hr.ID, page("700", "800", false, "1200", "700"))
		noRequest(t, c, "history")
		wantSegs(t, h, "a", "[700 1200]")
	})
}

// B3, B4, B7 (found by the code review): a room that starts over as
// another log (step 1) drops the too-large mark its page loads learned on
// the old one, so step 7 runs again; the halved limit stays, as it does for
// the room until the process ends (B7, N13).
func TestFillAfterRoomRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
		synctest.Wait()
		onLoop(h, func(*loop) {
			tr := h.s.st.tracks["a"]
			tr.loadTooLarge = true
			h.s.st.loadLimits = map[string]int{"a": 50}
		})
		c.Close()
		c = srv.Accept()
		// A head below C: another log (step 1).
		connect(t, c, listing(roomRec("a", "50", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"50"}`)
		c.Reply(hr.ID, page("1", "50", false, "50", "1"))
		noRequest(t, c, "history")
		c.Close()
		c = srv.Accept()
		// F past C + 1 (step 2): the newest page, then step 7 from it.
		connect(t, c, listing(roomRec("a", "1000", "500")), nil)
		hr = c.Take("history", `{"room_id":"a","before":"1000"}`)
		c.Reply(hr.ID, page("801", "1000", true, "1000", "500"))
		hr = c.Take("history", `{"room_id":"a","before":"800"}`)
		if l := limitOf(t, hr); l != 50 {
			t.Errorf("fill limit %d", l)
		}
	})
}

// B4, docs/DESIGN.md §6.4 (found by the code and spec reviews): step 7 is
// part of Recover, which runs for at most Slots rooms at a time: after a
// reconnect, recoveries and fill pages together never have more than
// Slots history requests in flight, and every room still fills.
func TestFillWithinSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = Slots + 3
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
		c := srv.Accept()
		var rooms []string
		for i := range n {
			rooms = append(rooms, roomRec(fmt.Sprintf("r%d", i), "100", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		for range n {
			hr := c.Take("history", "")
			c.Reply(hr.ID, page("", "", false, "100", "1"))
		}
		synctest.Wait()
		c.Close()
		c = srv.Accept()
		rooms = rooms[:0]
		for i := range n {
			rooms = append(rooms, roomRec(fmt.Sprintf("r%d", i), "1000", "500"))
		}
		// F past C + 1 (step 2): each room starts from its newest page,
		// then step 7 pages back to F.
		connect(t, c, listing(rooms...), nil)
		var pending []fakeserver.Frame
		most, filled := 0, map[string]bool{}
		for {
			synctest.Wait()
			for {
				f, ok := c.TryTake("history", "")
				if !ok {
					break
				}
				pending = append(pending, f)
			}
			most = max(most, len(pending))
			if len(pending) == 0 {
				break
			}
			f := pending[0]
			pending = pending[1:]
			var p struct {
				RoomID string `json:"room_id"`
				Before string `json:"before"`
			}
			if err := proto.Unmarshal(f.Params, &p); err != nil {
				t.Fatal(err)
			}
			if p.Before == "1000" {
				c.Reply(f.ID, page("801", "1000", true, "1000", "500"))
				continue
			}
			filled[p.RoomID] = true
			c.Reply(f.ID, page("500", "800", false, "1000", "500"))
		}
		if most > Slots {
			t.Errorf("%d history requests in flight, at most %d", most, Slots)
		}
		if len(filled) != n {
			t.Errorf("filled %v", filled)
		}
		_ = h
	})
}

// B1, B2, B4 (found by the code review): a page of step 7 that fails, or
// that is held after a short retry_after wait, frees its slot, and a room
// waiting for one goes on: here Slots fill pages take every slot and a
// room joined meanwhile waits.
func TestFillFailureFreesSlot(t *testing.T) {
	for _, how := range []string{"timeout", "retry_after"} {
		t.Run(how, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
				c := srv.Accept()
				var rooms []string
				for i := range Slots {
					rooms = append(rooms, roomRec(fmt.Sprintf("r%d", i), "100", "1"))
				}
				connect(t, c, listing(rooms...), nil)
				for range Slots {
					hr := c.Take("history", "")
					c.Reply(hr.ID, page("", "", false, "100", "1"))
				}
				synctest.Wait()
				c.Close()
				c = srv.Accept()
				rooms = rooms[:0]
				for i := range Slots {
					rooms = append(rooms, roomRec(fmt.Sprintf("r%d", i), "1000", "500"))
				}
				connect(t, c, listing(rooms...), nil)
				for range Slots {
					hr := c.Take("history", `{"before":"1000"}`)
					c.Reply(hr.ID, page("801", "1000", true, "1000", "500"))
				}
				var fills []fakeserver.Frame
				for range Slots {
					fills = append(fills, c.Take("history", `{"before":"800"}`)) // no reply yet
				}
				if how == "retry_after" {
					c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`, fills[0].ID))
					synctest.Wait()
				}
				c.Notify("room_update", `{"joined":[`+roomRec("b", "1000", "1")+`]}`)
				noRequest(t, c, "history") // every slot is taken
				if how == "timeout" {
					time.Sleep(ReadTimeout)
				} else {
					time.Sleep(time.Second) // the wait ends: b waits, so the page is held
				}
				synctest.Wait()
				if _, ok := c.TryTake("history", `{"room_id":"b","before":"1000"}`); !ok {
					t.Fatal("room b still waits for a slot")
				}
				_ = h
			})
		})
	}
}

// B4, docs/DESIGN.md §6.5 (found by the code review): a page of step 7 in
// a short retry_after wait when a recovery of its room starts is dropped
// when the wait ends, not held: the recovery runs its own step 7, within
// its own cap.
func TestFillWaitDroppedByRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 5 } })
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "1000", "500")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"1000"}`)
		c.Reply(hr.ID, page("801", "1000", true, "1000", "500"))
		hr = c.Take("history", `{"room_id":"a","before":"800","limit":200}`)
		c.Send(fmt.Sprintf(`{"id":"%s","error":{"code":-32002,"message":"slow down","data":{"retry_after":2}}}`, hr.ID))
		synctest.Wait()
		c.Notify("room_update", `{"updated":[`+roomRec("a", "1010", "500")+`]}`)
		rec := c.Take("history", `{"room_id":"a","after":"1001","before":"1010"}`)
		time.Sleep(2 * time.Second) // the wait ends while the room recovers
		synctest.Wait()
		var held bool
		onLoop(h, func(*loop) { held = h.s.st.tracks["a"].load != nil })
		if held {
			t.Fatal("the page of step 7 is held through the recovery")
		}
		c.Reply(rec.ID, page("1001", "1010", false, "1010", "500"))
		synctest.Wait()
		onLoop(h, func(*loop) {
			tr := h.s.st.tracks["a"]
			if tr.load == nil || !tr.load.auto || tr.load.reqID == "" {
				t.Errorf("no page of the new step 7 in flight: %+v", tr.load)
			}
		})
	})
}
