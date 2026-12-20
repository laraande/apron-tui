package client

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The relist of one dropped room (relist.go; spec 4.2.1's room_id filter):
// room_list {room_id, members}, the connection Live throughout, nothing of
// the listing changed, errors that end nothing.

// oneRoom is the reply that names the joined rooms ids.
func oneRoom(ids ...string) string {
	var recs []string
	for _, id := range ids {
		recs = append(recs, roomRec(id, "100", "1"))
	}
	return listing(recs...)
}

// thread is a joined thread's record.
func thread(id, parent string) string {
	return `{"room_id":"` + id + `","log_id":"1","title":"T","parent_room_id":"` + parent + `","latest_log_id":"100","history_log_id":"1"}`
}

// takeRelist takes the one-room relist of room, and checks its shape.
func takeRelist(t *testing.T, c *fakeserver.Conn, room string) fakeserver.Frame {
	t.Helper()
	f := c.Take("room_list", `{"room_id":"`+room+`","members":true}`)
	var p map[string]any
	if err := json.Unmarshal(f.Params, &p); err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 {
		t.Errorf("relist params %s: want room_id and members only, no filter", f.Params)
	}
	return f
}

// warnings are the texts of the Warning events.
func warnings(evs []Event) []string {
	var out []string
	for _, w := range eventsOf[Warning](evs) {
		out = append(out, w.Text)
	}
	return out
}

func noState(t *testing.T, evs []Event) {
	t.Helper()
	if s := eventsOf[StateChanged](evs); len(s) != 0 {
		t.Errorf("state changed during a relist: %+v", s)
	}
}

// rowsAndDropped is the rows and the dropped rooms, sorted.
func rowsAndDropped(h *harness) (rows, dropped []string) {
	rows = loopRows(h)
	onLoop(h, func(l *loop) {
		for id := range l.st.side.dropped {
			dropped = append(dropped, id)
		}
	})
	slices.Sort(dropped)
	return rows, dropped
}

// a Watch of a dropped room asks for that one room; the connection stays
// Live and a post queued meanwhile is written; the room gets a row and a
// recovery, and nothing of the listing changes.
func TestRoomListRelistIsOneRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		recoverRoom(t, c, "a")
		collect(h)
		rows0, dropped0 := rowsAndDropped(h)
		h.s.Watch("r01")
		evs := collect(h)
		rl := takeRelist(t, c, "r01")
		send(t, h, "a", "while it waits")
		evs = append(evs, collect(h)...)
		takePost(t, c, "while it waits")
		c.Reply(rl.ID, oneRoom("r01"))
		evs = append(evs, collect(h)...)
		noState(t, evs)
		if len(eventsOf[RoomsListed](evs)) != 0 {
			t.Error("RoomsListed: a relist of one room is no listing")
		}
		c.Take("history", `{"room_id":"r01"}`)
		rows, dropped := rowsAndDropped(h)
		if want := append(slices.Clone(rows0), "r01"); !slices.Equal(rows, slices.Sorted(slices.Values(want))) {
			t.Errorf("rows %v, want %v and r01", rows, rows0)
		}
		if want := slices.DeleteFunc(slices.Clone(dropped0), func(id string) bool { return id == "r01" }); !slices.Equal(dropped, want) {
			t.Errorf("dropped %v, want %v: the other rooms stay dropped", dropped, want)
		}
		onLoop(h, func(l *loop) {
			if !l.listed || l.rl.off || len(l.rl.byID) != 0 || len(l.rl.queue) != 0 {
				t.Errorf("listed %v, relists %+v", l.listed, l.rl)
			}
		})
		// A second Watch of the same room asks nothing: it has a row.
		h.s.Watch("r01")
		collect(h)
		noRequest(t, c, "room_list")
	})
}

// the reply table: only the record of the asked room counts.
func TestRoomListRelistReplyTable(t *testing.T) {
	big := bigListing(25)
	tests := []struct {
		name  string
		reply string // a result, or an error frame when it starts with {"error
		row   bool   // the asked room gets a row
		warn  bool
		gone  bool // the room is no longer joined: forgotten as a left room is
		more  bool // the reply names other rooms
	}{
		{"joined", oneRoom("r01"), true, false, false, false},
		{"not_joined", `{"not_joined":[` + roomRec("r01", "100", "1") + `]}`, false, true, true, false},
		{"both arrays empty", `{"joined":[],"not_joined":[]}`, false, true, true, false},
		{"invalid_params", `error:-32602`, false, true, false, false},
		{"thirty rooms with the asked one", big, true, false, false, true},
		{"without the asked room", oneRoom("r02", "r03"), false, true, true, true},
		{"another room_id only", `{"joined":[` + roomRec("zz", "100", "1") + `]}`, false, true, true, true},
		{"malformed", `"no"`, false, true, false, false},
		{"wrong type", `{"joined":"x"}`, false, true, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := &syncBuffer{}
				h, c := start3Big(t, func(cfg *Config) { cfg.Log = debugLog(log) }, 25)
				c.Take("history", `{"room_id":"a"}`)
				rows0, dropped0 := rowsAndDropped(h)
				h.s.Watch("r01")
				evs := collect(h)
				rl := takeRelist(t, c, "r01")
				if code, ok := strings.CutPrefix(tc.reply, "error:"); ok {
					c.Send(`{"id":"` + rl.ID + `","error":{"code":` + code + `,"message":"unknown room"}}`)
				} else {
					c.Reply(rl.ID, tc.reply)
				}
				evs = append(evs, collect(h)...)
				noState(t, evs)
				rows, dropped := rowsAndDropped(h)
				wantRows := rows0
				if tc.row {
					wantRows = slices.Sorted(slices.Values(append(slices.Clone(rows0), "r01")))
				}
				if !slices.Equal(rows, wantRows) {
					t.Errorf("rows %v, want %v", rows, wantRows)
				}
				// the room settled (a row, or no longer joined) leaves the
				// dropped ones; a reply that is no answer leaves it.
				wantDropped := dropped0
				if tc.row || tc.gone {
					wantDropped = slices.DeleteFunc(slices.Clone(dropped0), func(id string) bool { return id == "r01" })
				}
				if !slices.Equal(dropped, wantDropped) {
					t.Errorf("dropped %v, want %v", dropped, wantDropped)
				}
				if w := warnings(evs); tc.warn != (len(w) == 1) {
					t.Errorf("warnings %q, want one: %v", w, tc.warn)
				}
				if tc.row {
					c.Take("history", `{"room_id":"r01"}`)
				}
				noRequest(t, c, "room_list") // no retry
				if got := strings.Count(log.String(), "names other rooms"); tc.more && got != 1 || !tc.more && got != 0 {
					t.Errorf("%d lines about other rooms, want %v", got, tc.more)
				}
				onLoop(h, func(l *loop) {
					if !l.listed || l.rl.off || l.store.Joined("r01") != tc.row {
						t.Errorf("listed %v off %v joined %v", l.listed, l.rl.off, l.store.Joined("r01"))
					}
					if slices.Contains(dropped0, "r02") && !l.st.side.dropped["r02"] {
						t.Error("another room's drop went")
					}
					if len(l.st.tracks) > 4 {
						t.Errorf("tracks %d", len(l.st.tracks))
					}
				})
			})
		})
	}
}

// the thirty-room reply of a server that ignores the filter is never a full
// listing: one line per connection, no other room changed.
func TestN164_FilterIgnoredIsNoListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncBuffer{}
		h, c := start3Big(t, func(cfg *Config) { cfg.Log = debugLog(log) }, 25)
		c.Take("history", `{"room_id":"a"}`)
		for _, id := range []string{"r01", "r02"} {
			h.s.Watch(id)
			collect(h)
			rl := takeRelist(t, c, id)
			c.Reply(rl.ID, bigListing(25))
			evs := collect(h)
			if len(eventsOf[RoomsListed](evs)) != 0 {
				t.Error("RoomsListed")
			}
		}
		if n := strings.Count(log.String(), "names other rooms"); n != 1 {
			t.Errorf("%d lines, want 1 per connection", n)
		}
		rows := loopRows(h)
		if want := []string{"a", "b", "r00", "r01", "r02"}; !slices.Equal(rows, want) {
			t.Errorf("rows %v, want %v", rows, want)
		}
	})
}

// a dropped thread with a dropped parent: two requests, the parent's row
// first; the chain stops after 8 parent steps with a Warning.
func TestRoomListRelistThreadAsksParentFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 60)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		evs := collect(h)
		rl := takeRelist(t, c, "r01")
		c.Reply(rl.ID, listing(thread("r01", "r02")))
		evs = append(evs, collect(h)...)
		if slices.Contains(loopRows(h), "r01") {
			t.Fatal("the thread has a row before its parent's")
		}
		pr := takeRelist(t, c, "r02")
		c.Reply(pr.ID, oneRoom("r02"))
		evs = append(evs, collect(h)...)
		noState(t, evs)
		var first []string
		for _, l := range eventsOf[RoomList](evs) {
			if got := roomIDsOf(l); slices.Contains(got, "r01") {
				first = got
				break
			}
		}
		if !slices.Contains(first, "r02") {
			t.Errorf("the first RoomList with r01 is %v: r02 comes first", first)
		}
		noRequest(t, c, "room_list")
	})
}

func TestRoomListRelistChainGivesUpAfterEightSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 60)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		var evs []Event
		asked := 0
		for i := 1; i <= 12; i++ {
			f, ok := c.TryTake("room_list", fmt.Sprintf(`{"room_id":"r%02d"}`, i))
			if !ok {
				break
			}
			asked++
			c.Reply(f.ID, listing(thread(fmt.Sprintf("r%02d", i), fmt.Sprintf("r%02d", i+1))))
			evs = append(evs, collect(h)...)
		}
		if asked != 9 {
			t.Errorf("%d requests, want 9 (the room and 8 parent steps)", asked)
		}
		if w := warnings(evs); len(w) != 1 || !strings.Contains(w[0], "parents") {
			t.Errorf("warnings %q, want one about the parents", w)
		}
		// Given up, every thread of the chain is applied, none lost.
		if rows := loopRows(h); !slices.Contains(rows, "r01") || !slices.Contains(rows, "r09") {
			t.Errorf("rows %v, want the chain's threads", rows)
		}
		onLoop(h, func(l *loop) {
			if len(l.rl.byRoom) != 0 || len(l.rl.byID) != 0 {
				t.Errorf("relists left: %+v", l.rl)
			}
		})
	})
}

// four relists in flight at most, the rest in a first-in queue of 64; one
// room asked twice is one request.
func TestRoomListRelistSlotsAndQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &syncBuffer{}
		h, c := start3Big(t, func(cfg *Config) { cfg.Log = debugLog(log) }, 25)
		c.Take("history", `{"room_id":"a"}`)
		ids := []string{"r01", "r02", "r03", "r04", "r05", "r06"}
		onLoop(h, func(l *loop) {
			for _, id := range ids {
				l.askRelist(id, true)
			}
			l.askRelist("r01", true) // twice
			l.askRelist("r06", true)
		})
		collect(h)
		var got []fakeserver.Frame
		for _, id := range ids[:4] {
			got = append(got, takeRelist(t, c, id))
		}
		noRequest(t, c, "room_list")
		c.Reply(got[0].ID, oneRoom("r01"))
		collect(h)
		f5 := takeRelist(t, c, "r05")
		noRequest(t, c, "room_list")
		c.Reply(got[1].ID, oneRoom("r02"))
		collect(h)
		takeRelist(t, c, "r06")
		noRequest(t, c, "room_list")
		_ = f5
		// the queue holds 64 rooms; one more is dropped with a line.
		onLoop(h, func(l *loop) {
			for i := range 80 {
				l.askRelist(fmt.Sprintf("q%03d", i), true)
			}
			if len(l.rl.queue) != relistQueueMax {
				t.Errorf("queue %d, want %d", len(l.rl.queue), relistQueueMax)
			}
			if len(l.rl.byID) > relistSlots {
				t.Errorf("%d in flight", len(l.rl.byID))
			}
		})
		if !strings.Contains(log.String(), "too many wait") {
			t.Error("no line for the dropped ask")
		}
	})
}

// the errors: Live throughout, rows and tracks unchanged; a retry keeps its
// id and goes after the wait only; two failures give one Warning and no
// third request.
func TestRoomListRelistErrors(t *testing.T) {
	retryAfter := func(id string, secs int) string {
		return fmt.Sprintf(`{"id":%q,"error":{"code":-32002,"message":"later","data":{"retry_after":%d}}}`, id, secs)
	}
	t.Run("retry_after then answer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := start3Big(t, nil, 25)
			c.Take("history", `{"room_id":"a"}`)
			h.s.Watch("r01")
			evs := collect(h)
			rl := takeRelist(t, c, "r01")
			c.Send(retryAfter(rl.ID, 5))
			evs = append(evs, collect(h)...)
			time.Sleep(4 * time.Second)
			noRequest(t, c, "room_list")
			time.Sleep(2 * time.Second)
			evs = append(evs, collect(h)...)
			again := takeRelist(t, c, "r01")
			if again.ID != rl.ID {
				t.Errorf("retry id %q, want %q (spec 1.2)", again.ID, rl.ID)
			}
			c.Reply(again.ID, oneRoom("r01"))
			evs = append(evs, collect(h)...)
			noState(t, evs)
			if !slices.Contains(loopRows(h), "r01") || len(warnings(evs)) != 0 {
				t.Errorf("rows %v warnings %q", loopRows(h), warnings(evs))
			}
		})
	})
	t.Run("no wait elsewhere during retry_after", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := start3Big(t, nil, 25)
			c.Take("history", `{"room_id":"a"}`)
			h.s.Watch("r01")
			collect(h)
			rl := takeRelist(t, c, "r01")
			c.Send(retryAfter(rl.ID, 5))
			collect(h)
			h.s.Watch("r02")
			collect(h)
			noRequest(t, c, "room_list") // r02's waits for the wait to end
			time.Sleep(6 * time.Second)
			collect(h)
			takeRelist(t, c, "r01")
			takeRelist(t, c, "r02")
		})
	})
	for _, name := range []string{"retry_after twice", "timeout twice"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := start3Big(t, nil, 25)
				c.Take("history", `{"room_id":"a"}`)
				rows0, _ := rowsAndDropped(h)
				h.s.Watch("r01")
				evs := collect(h)
				rl := takeRelist(t, c, "r01")
				for try := range 2 {
					if name == "retry_after twice" {
						c.Send(retryAfter(rl.ID, 2))
					}
					evs = append(evs, collect(h)...)
					synctest.Wait()
					time.Sleep(NotJoinedTimeout + 3*time.Second)
					evs = append(evs, collect(h)...)
					if try == 0 {
						rl = takeRelist(t, c, "r01")
					}
				}
				noRequest(t, c, "room_list")
				noState(t, evs)
				if w := warnings(evs); len(w) != 1 || !strings.Contains(w[0], "r01") {
					t.Errorf("warnings %q, want one naming r01", w)
				}
				if rows, _ := rowsAndDropped(h); !slices.Equal(rows, rows0) {
					t.Errorf("rows %v, want %v", rows, rows0)
				}
			})
		})
	}
	for _, tc := range []struct {
		name  string
		frame string
		off   bool
	}{
		{"unsupported", `"code":-32601,"message":"no"`, true},
		{"denied", `"code":-32001,"message":"no"`, true},
		{"internal", `"code":-32603,"message":"boom"`, false},
		{"retry_after outside data", `"code":-32003,"message":"later","retry_after":5`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := start3Big(t, nil, 25)
				c.Take("history", `{"room_id":"a"}`)
				rows0, _ := rowsAndDropped(h)
				tracks0 := len(tracksOf(h))
				h.s.Watch("r01")
				evs := collect(h)
				rl := takeRelist(t, c, "r01")
				c.Send(`{"id":"` + rl.ID + `","error":{` + tc.frame + `}}`)
				evs = append(evs, collect(h)...)
				time.Sleep(10 * time.Second)
				noRequest(t, c, "room_list") // no retry
				noState(t, evs)
				if w := warnings(evs); len(w) != 1 || !strings.Contains(w[0], "r01") {
					t.Errorf("warnings %q, want one naming r01", w)
				}
				if rows, _ := rowsAndDropped(h); !slices.Equal(rows, rows0) || len(tracksOf(h)) != tracks0 {
					t.Errorf("rows %v tracks %d, want %v %d", rows, len(tracksOf(h)), rows0, tracks0)
				}
				// a Watch of another dropped room: after unsupported or
				// denied nothing is sent, after another error it is.
				h.s.Watch("r02")
				collect(h)
				if tc.off {
					noRequest(t, c, "room_list")
				} else {
					takeRelist(t, c, "r02")
				}
			})
		})
	}
}

// an id'd retry_after refuses that request only: the connection and the
// other requests go on (N163).
func TestN163_RetryAfterRefusesThatRequestOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		recoverRoom(t, c, "a")
		collect(h)
		h.s.Watch("r01")
		collect(h)
		rl := takeRelist(t, c, "r01")
		c.Send(fmt.Sprintf(`{"id":%q,"error":{"code":-32002,"message":"later","data":{"retry_after":3}}}`, rl.ID))
		evs := collect(h)
		noState(t, evs)
		// the outbox goes on: a post is written during the wait.
		send(t, h, "a", "during")
		collect(h)
		takePost(t, c, "during")
	})
}

// a full listing supersedes every relist: a server frame, an identity
// change, and the loss of rooms forget the requests; a late reply is
// dropped.
func TestRoomListFullListingSupersedesRelists(t *testing.T) {
	t.Run("server frame", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := start3Big(t, nil, 25)
			c.Take("history", `{"room_id":"a"}`)
			h.s.Watch("r01")
			collect(h)
			rl := takeRelist(t, c, "r01")
			c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms"]}`)
			collect(h)
			c.SendServer(histServer)
			collect(h)
			full := c.Take("room_list", "")
			c.Reply(rl.ID, oneRoom("r01")) // late: dropped
			collect(h)
			if slices.Contains(loopRows(h), "r01") {
				t.Error("a late relist reply gave r01 a row")
			}
			c.Reply(full.ID, bigListing(25))
			collect(h)
			if !slices.Contains(loopRows(h), "r01") {
				t.Errorf("rows %v: the listing keeps the watched room first", loopRows(h))
			}
			c.Take("history", `{"room_id":"r01"}`)
			onLoop(h, func(l *loop) {
				if len(l.relisted) != 0 || len(l.rl.byID) != 0 || len(l.rl.queue) != 0 {
					t.Errorf("relisted %v, relists %+v after the listing", l.relisted, l.rl)
				}
			})
		})
	})
	t.Run("identity change", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := start3Big(t, nil, 25)
			c.Take("history", `{"room_id":"a"}`)
			h.s.Watch("r01")
			collect(h)
			rl := takeRelist(t, c, "r01")
			c.Notify("user", `{"you":{"user_id":"bob","name":"Bob"}}`)
			collect(h)
			full := c.Take("room_list", "")
			c.Reply(rl.ID, oneRoom("r01"))
			collect(h)
			if slices.Contains(loopRows(h), "r01") {
				t.Error("a late relist reply gave r01 a row")
			}
			c.Reply(full.ID, bigListing(25))
			collect(h)
		})
	})
	t.Run("rooms go", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := start3Big(t, nil, 25)
			c.Take("history", `{"room_id":"a"}`)
			h.s.Watch("r01")
			collect(h)
			rl := takeRelist(t, c, "r01")
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
			collect(h)
			c.Reply(rl.ID, oneRoom("r01"))
			collect(h)
			if slices.Contains(loopRows(h), "r01") {
				t.Error("a relist reply after rooms went gave r01 a row")
			}
			onLoop(h, func(l *loop) {
				if len(l.rl.byID) != 0 || len(l.rl.byRoom) != 0 {
					t.Errorf("relists %+v after rooms went", l.rl)
				}
			})
		})
	})
}

// the relisted room is tracked from its saved checkpoint, reads as first
// listed (its saved read cursor used, no ring) and takes no row from another
// room: tail --resume recovers it from C0+1.
func TestN96_RelistedRoomReadsAsFirstListed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pos := map[string]map[string]store.LogID{"ada": {"r01": 40, "r02": 40, "r03": 40, "r05": 40}}
		h, c, _ := startSaved(t, 25, func(cfg *Config) {
			cfg.Positions = pos
			cfg.Checkpoints = true
			cfg.Saved.(*memSaved).reads["ada"]["r05"] = 90
		})
		c.Take("history", `{"room_id":"r01"}`)
		rows0, _ := rowsAndDropped(h)
		h.s.Watch("r05")
		collect(h)
		rl := takeRelist(t, c, "r05")
		c.Reply(rl.ID, oneRoom("r05"))
		evs := collect(h)
		for _, n := range eventsOf[Notify](evs) {
			if n.RoomID == "r05" {
				t.Errorf("r05 rang: %+v", n)
			}
		}
		hr := c.Take("history", `{"room_id":"r05"}`)
		var p map[string]any
		if err := json.Unmarshal(hr.Params, &p); err != nil {
			t.Fatal(err)
		}
		if p["after"] != "41" {
			t.Errorf("history params %s, want after 41 (C0+1)", hr.Params)
		}
		c.Reply(hr.ID, page("41", "100", false, "100", "1", m("60", "60", "r05")))
		evs = collect(h)
		var top store.LogID
		for _, cm := range eventsOf[CheckpointMoved](evs) {
			if cm.RoomID == "r05" {
				top = max(top, cm.C)
			}
		}
		if top != 100 {
			t.Errorf("r05's checkpoint reached %v, want 100", top)
		}
		var last *Unread
		for _, u := range eventsOf[Unread](evs) {
			if u.RoomID == "r05" {
				last = &u
			}
		}
		if last == nil || last.Saved != 90 {
			t.Errorf("r05's Unread %+v, want its saved read cursor 90 used", last)
		}
		if rows := loopRows(h); len(rows) != len(rows0)+1 {
			t.Errorf("rows %v, want %v and r05", rows, rows0)
		}
		onLoop(h, func(l *loop) {
			if l.st.joined["r05"] {
				t.Error("r05 is taken as joined while running")
			}
		})
	})
}

// an id'd denied to a relist refuses that request and further relists
// only: the connection is not signed out (N163, as N62's room_list at
// sign-in would).
func TestN163_DeniedRelistRefusesRelistsOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		recoverRoom(t, c, "a")
		collect(h)
		h.s.Watch("r01")
		collect(h)
		rl := takeRelist(t, c, "r01")
		c.Send(`{"id":"` + rl.ID + `","error":{"code":-32001,"message":"no"}}`)
		evs := collect(h)
		noState(t, evs)
		send(t, h, "a", "still live")
		collect(h)
		takePost(t, c, "still live")
		h.s.Watch("r02")
		collect(h)
		noRequest(t, c, "room_list")
	})
}

// a refused relist leaves the listing as it was (N62): listed, the dropped
// rooms noted, tracking untouched.
func TestN62_RelistRefusedKeepsTheListing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		_, dropped0 := rowsAndDropped(h)
		h.s.Watch("r01")
		collect(h)
		rl := takeRelist(t, c, "r01")
		c.Send(`{"id":"` + rl.ID + `","error":{"code":-32601,"message":"no"}}`)
		evs := collect(h)
		noState(t, evs)
		if _, dropped := rowsAndDropped(h); !slices.Equal(dropped, dropped0) {
			t.Errorf("dropped %v, want %v", dropped, dropped0)
		}
		onLoop(h, func(l *loop) {
			if !l.listed || !l.rl.off {
				t.Errorf("listed %v off %v", l.listed, l.rl.off)
			}
		})
	})
}

// a room the reply does not name is no longer joined: forgotten as a left
// room is (N164). invalid_params is no such answer
// (TestRoomListInvalidParamsKeepsPositionAndCursor).
func TestN164_RoomNotNamedIsNoLongerJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := start3Big(t, nil, 25)
		c.Take("history", `{"room_id":"a"}`)
		h.s.Watch("r01")
		collect(h)
		rl := takeRelist(t, c, "r01")
		c.Reply(rl.ID, `{"joined":[],"not_joined":[]}`)
		evs := collect(h)
		if w := warnings(evs); len(w) != 1 {
			t.Errorf("warnings %q", w)
		}
		onLoop(h, func(l *loop) {
			if l.st.side.dropped["r01"] || l.st.joinedNoRow("r01") || l.st.side.rows["r01"] != nil {
				t.Error("r01 is still taken as joined")
			}
		})
	})
}

// a watched thread the store holds joined with no row, whose parent was
// dropped: it is not tracked before it has a row, so no history request goes
// out until the parent's reply, then the parent's row comes first.
func TestRoomListWatchedHeldThreadWaitsForParentBeforeTracking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3} }, nil)
		c := srv.Accept()
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1")}
		for i := range 25 {
			recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
		}
		connect(t, c, listing(append(recs, thread("tt", "r01"))...), nil)
		collect(h)
		for _, id := range []string{"a", "b", "r00"} {
			c.Take("history", `{"room_id":"`+id+`"}`)
		}
		onLoop(h, func(l *loop) {
			if !l.store.Joined("tt") || l.st.side.rows["tt"] != nil || !l.st.joinedNoRow("r01") {
				t.Fatal("the test needs tt held with no row and r01 dropped")
			}
		})
		h.s.Watch("tt")
		collect(h)
		pr := takeRelist(t, c, "r01")
		synctest.Wait()
		if f, ok := c.TryTake("history", `{"room_id":"tt"}`); ok {
			t.Errorf("history of tt before its parent: %s", f.Raw)
		}
		onLoop(h, func(l *loop) {
			if l.st.tracks["tt"] != nil {
				t.Error("tt is tracked before it has a row")
			}
		})
		c.Reply(pr.ID, oneRoom("r01"))
		evs := collect(h)
		var first []string
		for _, l := range eventsOf[RoomList](evs) {
			if got := roomIDsOf(l); slices.Contains(got, "tt") {
				first = got
				break
			}
		}
		if !slices.Contains(first, "r01") {
			t.Errorf("the first RoomList with tt is %v: r01 comes first", first)
		}
		c.Take("history", `{"room_id":"tt"}`)
	})
}

// the left record of a room that is no longer joined is built by the JSON
// encoder: an id with an astral non-printable rune (U+F0000) is valid and
// strconv.Quote writes it as a \U escape, which is not JSON.
func TestRoomListRelistGoneForAstralID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := "\U000F0000x"
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, func(c *Config) { c.Limits = store.Limits{Rooms: 3} }, nil)
		c := srv.Accept()
		recs := []string{roomRec("a", "100", "1"), roomRec("b", "100", "1"), roomRec("r00", "100", "1"), roomRec(id, "100", "1")}
		for i := 1; i < 25; i++ {
			recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
		}
		connect(t, c, listing(recs...), nil)
		collect(h)
		for _, r := range []string{"a", "b", "r00"} {
			c.Take("history", `{"room_id":"`+r+`"}`)
		}
		onLoop(h, func(l *loop) {
			if !l.st.side.dropped[id] {
				t.Fatal("the test needs the astral room dropped")
			}
		})
		h.s.Watch(id)
		collect(h)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, `{"not_joined":[]}`)
		evs := collect(h)
		if w := warnings(evs); len(w) != 1 {
			t.Errorf("warnings %q, want one", w)
		}
		onLoop(h, func(l *loop) {
			if l.st.side.dropped[id] {
				t.Error("the room is still noted as dropped: its left record did not decode")
			}
		})
	})
}
