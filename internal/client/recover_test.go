package client

import (
	"fmt"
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

// Recovery scenarios (docs/DESIGN.md §6, §12 M2). Each runs in a synctest
// bubble over fakeserver's in-memory pipes.

const histServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`

func roomRec(id, latest, floor string) string {
	return `{"room_id":"` + id + `","log_id":"1","title":"` + strings.ToUpper(id) + `","latest_log_id":"` + latest + `","history_log_id":"` + floor + `"}`
}

func listing(rooms ...string) string { return `{"joined":[` + strings.Join(rooms, ",") + `]}` }

func m(id, lg, room string) string {
	return `{"message_id":"` + id + `","log_id":"` + lg + `","room_id":"` + room + `","from":{"user_id":"u"},"body":{"text":"m` + id + `@` + lg + `"}}`
}

// page is a history result.
func page(first, last string, more bool, latest, floor string, msgs ...string) string {
	b := `{"messages":[` + strings.Join(msgs, ",") + `]`
	if first != "" {
		b += `,"first_log_id":"` + first + `","last_log_id":"` + last + `"`
	}
	return b + `,"more":` + strconv.FormatBool(more) + `,"latest_log_id":"` + latest + `","history_log_id":"` + floor + `"}`
}

// connect plays a connection up to the listing reply; before runs between
// the auth result and the listing result.
func connect(t *testing.T, c *fakeserver.Conn, list string, before func()) {
	t.Helper()
	connectOn(t, c, histServer, list, before)
}

// connectOn is connect to a server whose frame is server.
func connectOn(t *testing.T, c *fakeserver.Conn, server, list string, before func()) {
	t.Helper()
	c.SendServer(server)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	rl := c.Take("room_list", "")
	if before != nil {
		before()
	}
	c.Reply(rl.ID, list)
}

// noRequest checks that the client has sent no request of method.
func noRequest(t *testing.T, c *fakeserver.Conn, method string) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake(method, ""); ok {
		t.Fatalf("unexpected %s", f.Raw)
	}
}

// tipOf returns the room's tip, failing without one.
func tipOf(t *testing.T, h *harness, room string) store.Segment {
	t.Helper()
	var segs []store.Segment
	synctest.Wait()
	inspect(h, func(s *store.Store) { segs = s.Segments(room) })
	if len(segs) == 0 {
		t.Fatalf("%s has no tip", room)
	}
	return segs[len(segs)-1]
}

// onLoop runs fn on the session loop (or between connections, with nil)
// and waits for it.
func onLoop(h *harness, fn func(*loop)) {
	done := make(chan struct{})
	h.s.cmds <- func(l *loop) {
		fn(l)
		close(done)
	}
	<-done
}

func phaseOf(h *harness, room string) Phase {
	synctest.Wait()
	var p Phase
	onLoop(h, func(*loop) {
		if t := h.s.st.tracks[room]; t != nil {
			p = t.phase
		}
	})
	return p
}

// applied collects the MessageApplied events so far: "id@log" each.
func applied(h *harness) []string {
	var out []string
	for {
		synctest.Wait()
		read := 0
	pass:
		for {
			select {
			case e := <-h.events:
				read++
				if ma, ok := e.(MessageApplied); ok {
					out = append(out, ma.Message.MessageID+"@"+ma.Message.LogID)
				}
			default:
				break pass
			}
		}
		// The session may have waited on a full channel: read until a
		// pass finds nothing.
		if read == 0 {
			return out
		}
	}
}

func liveAt100(t *testing.T, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	return liveAt100On(t, histServer, mut)
}

// liveAt100On is liveAt100 on a server whose frame is server.
func liveAt100On(t *testing.T, server string, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, mut)
	c := srv.Accept()
	connectOn(t, c, server, listing(roomRec("a", "100", "1")), nil)
	hr := c.Take("history", `{"room_id":"a","before":"100"}`)
	c.Reply(hr.ID, page("", "", false, "100", "1"))
	if tip := tipOf(t, h, "a"); tip.Hi != 100 {
		t.Fatalf("tip %+v", tip)
	}
	applied(h)
	return srv, h, c
}

// P-B1, docs/DESIGN.md §6.6 rows 1–3: a live record on the next connection
// before the listing is buffered; the recovery pages from the old C + 1;
// 110, 120, and 130 apply once each, in order, and C stays 100 until the
// recovery completes.
func TestPB1_LiveBeforeListingIsBuffered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "130", "1")), func() {
			c.Notify("message", m("130", "130", "a"))
		})
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"130"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("C %d before completion, want 100", tip.Hi)
		}
		if got := applied(h); len(got) != 0 {
			t.Errorf("applied before completion: %v", got)
		}
		// 120 again in the page, and 130 too (committed before H was read).
		c.Reply(hr.ID, page("101", "130", false, "130", "1", m("110", "110", "a"), m("120", "120", "a"), m("130", "130", "a")))
		if got, want := applied(h), []string{"110@110", "120@120", "130@130"}; !slices.Equal(got, want) {
			t.Errorf("applied %v, want %v", got, want)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 130 {
			t.Errorf("C %d, want 130", tip.Hi)
		}
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
	})
}

// docs/DESIGN.md §6.6 row 2: a record committed after H arrives live
// during the recovery, is buffered, and moves C past H at completion.
func TestRecordAfterHIsBuffered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "110", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"110"}`)
		c.Notify("message", m("140", "140", "a"))
		c.Reply(hr.ID, page("101", "110", false, "140", "1", m("110", "110", "a")))
		if got, want := applied(h), []string{"110@110", "140@140"}; !slices.Equal(got, want) {
			t.Errorf("applied %v, want %v", got, want)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 140 {
			t.Errorf("C %d, want 140", tip.Hi)
		}
	})
}

// docs/DESIGN.md §6.6: an older snapshot from a page after a newer live one
// is ignored; a redaction at the same log_id wins; a compacted page
// continues from last_log_id, not from its records; a move snapshot in a
// page re-homes the message.
func TestPagesAgainstLiveRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a")) // not in the page: shown
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "160", "1"), roomRec("b", "1", "1")), func() {
			c.Notify("message", m("105", "170", "a")) // the newer edit, live, above H
		})
		hb := c.Take("history", `{"room_id":"b"}`)
		c.Reply(hb.ID, page("", "", false, "1", "1"))
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"160"}`)
		// Compacted: the slice is 101..140 and holds only two records.
		c.Reply(hr.ID, page("101", "140", true, "160", "1",
			m("105", "105", "a"), // older than the buffered edit
			`{"message_id":"106","log_id":"120","room_id":"b","from":{"user_id":"u"},"body":{"text":"moved"},"prev_room_id":"a"}`))
		hr = c.Take("history", `{"room_id":"a","after":"141","before":"160"}`)
		c.Reply(hr.ID, page("141", "155", false, "160", "1",
			`{"message_id":"107","log_id":"155","room_id":"a","deleted":true}`,
			m("107", "155", "a")))
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if msg, _ := s.Message(105); msg.Log != 170 {
				t.Errorf("105 at %d, want the live 170", msg.Log)
			}
			if msg, _ := s.Message(106); msg.RoomID != "b" {
				t.Errorf("106 in %q, want b", msg.RoomID)
			}
			if msg, _ := s.Message(107); !msg.Deleted {
				t.Error("107: the redaction at the same log_id lost")
			}
		})
		if tip := tipOf(t, h, "a"); tip.Hi != 170 {
			t.Errorf("C %d, want 170 (the buffered record above H)", tip.Hi)
		}
	})
}

// P-B2: with no recovery running, records for rooms that are not tracked
// apply at once: a move into a thread not joined leaves its room; a new
// thread's record installs; a ~server notice for a room not joined is
// applied and reported; 20 000 such records leave no buffer.
func TestPB2_UntrackedRoomsApplyAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("200", "200", "a"))
		c.Notify("message", `{"message_id":"200","log_id":"210","room_id":"t1","from":{"user_id":"u"},"body":{"text":"x"},"prev_room_id":"a"}`)
		c.Notify("room_update", `{"updated":[{"room_id":"t2","log_id":"220","parent_room_id":"a","title":"T","latest_log_id":"220"}]}`)
		c.Notify("message", `{"message_id":"230","log_id":"230","room_id":"elsewhere","from":{"user_id":"~server"},"body":{"text":"notice"}}`)
		// Reaction records: they emit no event, so the burst cannot fill
		// the test's event buffer.
		for i := range 20000 {
			id := strconv.Itoa(1000 + i)
			c.Notify("reactions", `{"log_id":"`+id+`","message_id":"230","room_id":"elsewhere","reactions":[{"from":{"user_id":"u`+id+`"},"emojis":["x"]}]}`)
		}
		noRequest(t, c, "history")
		if got := applied(h); !slices.Equal(got, []string{"200@200", "200@210", "230@230"}) {
			t.Errorf("applied %v", got)
		}
		inspect(h, func(s *store.Store) {
			if msg, _ := s.Message(200); msg.RoomID != "t1" {
				t.Errorf("200 in %q", msg.RoomID)
			}
			if _, ok := s.Room("t2"); !ok {
				t.Error("the new thread is not in the store")
			}
		})
		// The move counts for the room it left (docs/DESIGN.md §6.3).
		if tip := tipOf(t, h, "a"); tip.Hi != 210 {
			t.Errorf("C of a %d, want 210", tip.Hi)
		}
		onLoop(h, func(*loop) {
			for id, tr := range h.s.st.tracks {
				if id != "a" || tr.rec != nil && len(tr.rec.buf) > 0 {
					t.Errorf("track %s %+v", id, tr)
				}
			}
		})
	})
}

// V-P-2: a room with 500 changes and no checkpoint: the newest page has
// more: true and last_log_id == H; the room is live, not failed.
func TestVP2_NewestPageWithMoreIsLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "500", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"500","limit":200}`)
		c.Reply(hr.ID, page("301", "500", true, "500", "1", m("400", "400", "a")))
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Fatalf("phase %v", p)
		}
		if tip := tipOf(t, h, "a"); tip != (store.Segment{Lo: 301, Hi: 500}) {
			t.Errorf("tip %+v", tip)
		}
	})
}

// V-P-1: a room whose first recovery fails shows the live messages that
// follow, under the failure row; Retry recovers it.
func TestVP1_FailedFirstRecoveryThenRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		synctest.Wait()
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed || !strings.Contains(rr.Reason, "db down") {
			t.Errorf("event %+v", rr)
		}
		c.Notify("message", m("110", "110", "a"))
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			mode, rows := s.View("a")
			if mode != store.Failed || len(rows) != 2 || rows[0].Kind != store.RowFailure || rows[1].Msg.ID != 110 {
				t.Errorf("view %v %+v", mode, rows)
			}
		})
		h.s.Retry("a")
		hr = c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "110", "1"))
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseLive {
			t.Errorf("event %+v", rr)
		}
		inspect(h, func(s *store.Store) {
			if mode, _ := s.View("a"); mode != store.Covered {
				t.Errorf("mode %v", mode)
			}
		})
	})
}

// V-P-7: a rename of a live room in room_update.updated sends no history
// request: the record's own log_id moves C first. A frame whose head is
// above C does recover.
func TestVP7_RenameSendsNoHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"updated":[{"room_id":"a","log_id":"101","title":"Renamed","latest_log_id":"101","history_log_id":"1"}]}`)
		noRequest(t, c, "history")
		if tip := tipOf(t, h, "a"); tip.Hi != 101 {
			t.Errorf("C %d", tip.Hi)
		}
		c.Notify("room_update", `{"updated":[{"room_id":"a","log_id":"101","title":"Renamed","latest_log_id":"105","history_log_id":"1"}]}`)
		hr := c.Take("history", `{"room_id":"a","after":"102","before":"105"}`)
		c.Reply(hr.ID, page("102", "105", false, "105", "1", m("105", "105", "a")))
		if tip := tipOf(t, h, "a"); tip.Hi != 105 {
			t.Errorf("C %d", tip.Hi)
		}
	})
}

// P-m3, UX-10: a history timeout and an error make the room failed with C
// unchanged; Retry recovers from it. Not retried on a timer.
func TestPm3_TimeoutAndErrorFailRetryFromC(t *testing.T) {
	for _, how := range []string{"timeout", "error", "invalid"} {
		t.Run(how, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := liveAt100(t, nil)
				c.Close()
				c = srv.Accept()
				connect(t, c, listing(roomRec("a", "120", "1")), nil)
				hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
				switch how {
				case "timeout":
					time.Sleep(ReadTimeout)
				case "error":
					c.ReplyError(hr.ID, -32603, "db down")
				case "invalid":
					c.Reply(hr.ID, `{"more":"yes","latest_log_id":"120","history_log_id":"1"}`)
				}
				if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed {
					t.Fatalf("event %+v", rr)
				}
				if tip := tipOf(t, h, "a"); tip.Hi != 100 {
					t.Errorf("C %d, want 100", tip.Hi)
				}
				time.Sleep(time.Hour)
				noRequest(t, c, "history")
				h.s.Retry("a")
				hr = c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
				c.Reply(hr.ID, page("101", "120", false, "120", "1"))
				if tip := tipOf(t, h, "a"); tip.Hi != 120 || phaseOf(h, "a") != PhaseLive {
					t.Errorf("after retry: C %d, phase %v", tip.Hi, phaseOf(h, "a"))
				}
			})
		})
	}
}

// P-m9: room_update.left during a recovery stops it and drops the buffer;
// the late reply changes nothing; the room's messages are forgotten.
func TestPm9_LeftDuringRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Notify("message", m("130", "130", "a")) // buffered
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "a")))
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if got := s.Homed("a"); len(got) != 0 {
				t.Errorf("messages kept: %+v", got)
			}
			if segs := s.Segments("a"); len(segs) != 0 {
				t.Errorf("segments %+v", segs)
			}
		})
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Errorf("phase %v", p)
		}
		applied(h)
		c.Notify("message", m("140", "140", "a"))
		if got := applied(h); !slices.Equal(got, []string{"140@140"}) {
			t.Errorf("after leaving: %v", got)
		}
	})
}

// docs/DESIGN.md §6.4: at most four rooms recover at once; a reply frees a
// slot for the next.
func TestFourSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		start(t, srv, nil)
		c := srv.Accept()
		var rooms []string
		for i := range 6 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		var got []fakeserver.Frame
		for range Slots {
			got = append(got, c.Take("history", ""))
		}
		noRequest(t, c, "history")
		c.Reply(got[0].ID, page("", "", false, "10", "1"))
		c.Take("history", `{"room_id":"r4"}`)
		noRequest(t, c, "history")
	})
}

// docs/DESIGN.md §6.5: retry_after is not a failure. The room gives up
// its slot, and asks the same request again after the wait, when a slot is
// free, ahead of rooms that have not started.
// N65: a short wait (up to ShortWait) keeps the room buffering.
func TestN65_ShortRetryAfterWaitsAndRepeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		var rooms []string
		for i := range 6 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		first := c.Take("history", `{"room_id":"r0"}`)
		r1 := c.Take("history", `{"room_id":"r1"}`)
		c.Take("history", `{"room_id":"r2"}`)
		c.Take("history", `{"room_id":"r3"}`)
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":5}}}`)
		c.Take("history", `{"room_id":"r4"}`) // the freed slot
		time.Sleep(5 * time.Second)
		noRequest(t, c, "history") // every slot is busy
		if p := phaseOf(h, "r0"); p != PhaseRecovering {
			t.Errorf("r0 while waiting %v", p)
		}
		c.Reply(r1.ID, page("", "", false, "10", "1"))
		again := c.Take("history", `{"room_id":"r0"}`) // before r5
		if string(again.Params) != string(first.Params) {
			t.Errorf("asked again with %s, first %s", again.Params, first.Params)
		}
		if again.ID != first.ID {
			t.Errorf("a retry keeps the id (§1.2): %s, first %s", again.ID, first.ID)
		}
		noRequest(t, c, "history")
	})
}

// The timeout of an earlier send, posted as its reply came, does not fail
// the recovery sent again with the same id after a retry_after (§1.2): a
// recovery's request is guarded as a page load's is
// (TestPageLoadStaleTimeout; decision 4a, one request type).
func TestRecoveryStaleTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1")), nil)
		first := c.Take("history", `{"room_id":"a"}`)
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`)
		time.Sleep(time.Second)
		again := c.Take("history", `{"room_id":"a"}`)
		if again.ID != first.ID {
			t.Fatalf("id %s, first %s", again.ID, first.ID)
		}
		// The first send's timeout, stale: it names the same id.
		onLoop(h, func(l *loop) {
			l.historyTimeout(historyTimeoutMsg{rec: l.st.tracks["a"].rec, id: first.ID, n: 1})
		})
		if p := phaseOf(h, "a"); p != PhaseRecovering {
			t.Fatalf("after a stale timeout: %v", p)
		}
		c.Reply(again.ID, page("1", "10", false, "10", "1", m("10", "10", "a")))
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Fatalf("after the reply: %v", p)
		}
	})
}

// A recovery sent again with the same id after retry_after: that send's
// own timeout still fails the room (the guard passes the current send).
func TestRecoveryResentTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1")), nil)
		first := c.Take("history", `{"room_id":"a"}`)
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`)
		time.Sleep(time.Second)
		again := c.Take("history", `{"room_id":"a"}`)
		if again.ID != first.ID {
			t.Fatalf("id %s, first %s", again.ID, first.ID)
		}
		time.Sleep(ReadTimeout) // the timer the resend armed fires
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed {
			t.Fatalf("after the resent request's timeout: %v", rr.Phase)
		}
	})
}

// N3: a head below C is another log; the room starts over as a new one.
func TestN3_HeadBelowCheckpointResets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "90", "1")), nil)
		c.Take("history", `{"room_id":"a","before":"90"}`) // newest page, no after
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if got := s.Homed("a"); len(got) != 0 {
				t.Errorf("old log's messages kept: %+v", got)
			}
		})
		if ev := waitFor[RoomRestarted](h); ev.RoomID != "a" {
			t.Errorf("event %+v", ev)
		}
	})
}

// N15, N5: after a room was cleared for a moved floor, a buffered record
// below the new floor is dropped, not applied.
func TestN15_BufferedBelowFloorDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "200", "1")), func() {
			c.Notify("message", m("100", "150", "a")) // an edit, buffered
		})
		hr := c.Take("history", `{"room_id":"a","after":"101"}`)
		// Overtaken: the floor moved to 160 past after.
		c.Reply(hr.ID, page("160", "170", true, "200", "160", m("165", "165", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"200"}`)
		c.Reply(hr.ID, page("170", "200", true, "200", "160", m("170", "170", "a")))
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if msg, ok := s.Message(100); ok {
				t.Errorf("100 at %d kept below the floor 160", msg.Log)
			}
			if _, ok := s.Message(170); !ok {
				t.Error("170 lost")
			}
		})
	})
}

// N20, docs/DESIGN.md §6.8: a floor past C + 1 clears the room and adds the
// discarded row. The interactive client loads the newest page; tail pages
// forward from the floor.
func TestN20_FloorPastCheckpoint(t *testing.T) {
	for _, mode := range []StartMode{StartNewest, StartFromFloor} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := liveAt100(t, func(cfg *Config) { cfg.Rebuild = mode })
				c.Notify("message", m("100", "100", "a"))
				c.Close()
				c = srv.Accept()
				connect(t, c, listing(roomRec("a", "400", "300")), nil)
				want := `{"room_id":"a","before":"400"}`
				if mode == StartFromFloor {
					want = `{"room_id":"a","after":"300","before":"400"}`
				}
				hr := c.Take("history", want)
				if mode == StartNewest && strings.Contains(string(hr.Params), "after") {
					t.Errorf("newest page with after: %s", hr.Params)
				}
				c.Reply(hr.ID, page("300", "400", false, "400", "300", m("350", "350", "a")))
				synctest.Wait()
				inspect(h, func(s *store.Store) {
					_, rows := s.View("a")
					var kinds []store.RowKind
					for _, r := range rows {
						kinds = append(kinds, r.Kind)
					}
					if !slices.Contains(kinds, store.RowDiscarded) {
						t.Errorf("no discarded row: %v", kinds)
					}
					if _, ok := s.Message(100); ok {
						t.Error("100 kept")
					}
				})
				if tip := tipOf(t, h, "a"); tip != (store.Segment{Lo: 300, Hi: 400}) {
					t.Errorf("tip %+v", tip)
				}
			})
		})
	}
}

// docs/DESIGN.md §6.4 step 3: a forward page whose bound passed after was
// overtaken: it is ignored, the room is cleared, and it starts again.
func TestOvertakenPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("100", "100", "a"))
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "400", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"400"}`)
		c.Reply(hr.ID, page("300", "320", true, "400", "300", m("310", "310", "a")))
		hr = c.Take("history", `{"room_id":"a","before":"400"}`)
		c.Reply(hr.ID, page("380", "400", true, "400", "300", m("390", "390", "a")))
		synctest.Wait()
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(310); ok {
				t.Error("the overtaken page was applied")
			}
			if _, ok := s.Message(100); ok {
				t.Error("100 kept")
			}
		})
		if tip := tipOf(t, h, "a"); tip != (store.Segment{Lo: 380, Hi: 400}) {
			t.Errorf("tip %+v", tip)
		}
	})
}

// N63: tail starts a room without a saved position at its head: no
// request, tip [H+1, H]; after a reconnect it pages forward from H + 1.
func TestN63_StartAtHeadNoRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start, c.Rebuild = StartAtHead, StartFromFloor })
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		noRequest(t, c, "history")
		if tip := tipOf(t, h, "a"); tip != (store.Segment{Lo: 101, Hi: 100}) {
			t.Errorf("tip %+v", tip)
		}
		c.Notify("message", m("105", "105", "a"))
		if got := applied(h); !slices.Equal(got, []string{"105@105"}) {
			t.Errorf("applied %v", got)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"106","before":"120"}`)
		c.Reply(hr.ID, page("106", "120", false, "120", "1", m("110", "110", "a")))
		if got := applied(h); !slices.Equal(got, []string{"110@110"}) {
			t.Errorf("applied %v", got)
		}
	})
}

// A joined room arriving in room_update recovers; a room missing from the
// next full listing stops recovering, and its buffer goes with its
// messages (docs/DESIGN.md §5.7 step 4): nothing is put back into it.
func TestJoinRecoversAndListingDropsRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[`+roomRec("b", "50", "1")+`]}`)
		hr := c.Take("history", `{"room_id":"b","before":"50"}`)
		c.Reply(hr.ID, page("", "", false, "50", "1"))
		if p := phaseOf(h, "b"); p != PhaseLive {
			t.Errorf("b %v", p)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), func() {
			c.Notify("message", m("60", "60", "b"))
		})
		if p := phaseOf(h, "b"); p != PhaseDirect {
			t.Errorf("b after the listing %v", p)
		}
		if got := applied(h); len(got) != 0 {
			t.Errorf("b's buffer applied: %v", got)
		}
		inspect(h, func(s *store.Store) {
			if got := s.Homed("b"); len(got) != 0 {
				t.Errorf("b holds %+v", got)
			}
		})
	})
}

// Threads stay direct in this increment: a joined thread is not tracked.
func TestJoinedThreadIsDirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"t","log_id":"5","parent_room_id":"a","latest_log_id":"9","history_log_id":"1"}`), nil)
		noRequest(t, c, "history")
		if p := phaseOf(h, "t"); p != PhaseDirect {
			t.Errorf("thread %v", p)
		}
	})
}

// docs/DESIGN.md §6.3: reactions and memberships are live records: they
// move C of a live room (I2b), and buffer while it recovers.
func TestReactionsAndMembershipsMoveC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("reactions", `{"log_id":"101","message_id":"100","room_id":"a","reactions":[{"from":{"user_id":"b"},"emojis":["x"]}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"102","room_id":"a","members":[{"user":{"user_id":"b"},"joined":true}]}]}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 102 {
			t.Errorf("C %d, want 102", tip.Hi)
		}
		inspect(h, func(s *store.Store) {
			if r := s.Reactions(100); len(r) != 1 {
				t.Errorf("reactions %+v", r)
			}
		})
	})
}

// A history result that does not decode is an invalid page (P-m3 path),
// and the request params are what docs/DESIGN.md §6.4 says.
func TestHistoryParams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, _, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", "")
		var p proto.History
		unmarshalT(t, hr.Params, &p)
		if p != (proto.History{RoomID: "a", After: "101", Before: "120", Limit: PageLimit}) {
			t.Errorf("params %s", hr.Params)
		}
	})
}

// A room listed without latest_log_id or log_id has no head: no request
// with before "0" goes out; the room is live with an empty tip.
func TestRoomWithoutHeadSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"a"}`), nil)
		noRequest(t, c, "history")
		if p := phaseOf(h, "a"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
		c.Notify("message", m("5", "5", "a"))
		if tip := tipOf(t, h, "a"); tip.Hi != 5 {
			t.Errorf("tip %+v", tip)
		}
	})
}

// A reconnect to a server without history, or without a listing, stops
// tracking: live messages apply at once and are not buffered forever.
func TestUntrackedWhenHistoryOrListingGoes(t *testing.T) {
	for _, srvFrame := range []string{
		`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`,
		`{"apron":11,"auth":["guest"],"capabilities":["history"]}`,
	} {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c.Close()
			c = srv.Accept()
			c.SendServer(srvFrame)
			a := c.Expect("auth")
			c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
			if strings.Contains(srvFrame, `"rooms"`) {
				rl := c.Take("room_list", "")
				c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
			}
			applied(h) // also the backoff and Live events
			c.Notify("message", m("130", "130", "a"))
			if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
				t.Errorf("%s: applied %v", srvFrame, got)
			}
			if p := phaseOf(h, "a"); p != PhaseDirect {
				t.Errorf("%s: phase %v", srvFrame, p)
			}
		})
	}
}

// N3 compares the head of a frame on this connection, never an older
// latest_log_id: live records move C past it, and a frame without
// latest_log_id must not reset the room.
func TestN3_StaleLatestDoesNotReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", m("150", "150", "a"))
		c.Close()
		c = srv.Accept()
		connect(t, c, `{"joined":[{"room_id":"a","log_id":"1","history_log_id":"1"}]}`, nil)
		noRequest(t, c, "history")
		inspect(h, func(s *store.Store) {
			if _, ok := s.Message(150); !ok {
				t.Error("the room was reset")
			}
		})
		if tip := tipOf(t, h, "a"); tip.Hi != 150 {
			t.Errorf("C %d", tip.Hi)
		}
	})
}

// A failed room is reported once until a recovery completes, also when
// room frames retry it; "caught up" follows a recovery after a failure,
// also one that had to reset the room (N3).
func TestFailureReportedOnceThenCaughtUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", "")
		c.ReplyError(hr.ID, -32603, "db down")
		for range 3 {
			c.Notify("room_update", `{"updated":[`+roomRec("a", "120", "1")+`]}`)
			hr = c.Take("history", "")
			c.ReplyError(hr.ID, -32603, "db down")
		}
		synctest.Wait()
		var got []Phase
		for {
			select {
			case e := <-h.events:
				if rr, ok := e.(RoomRecovery); ok {
					got = append(got, rr.Phase)
				}
				continue
			default:
			}
			break
		}
		if !slices.Equal(got, []Phase{PhaseFailed}) {
			t.Errorf("events %v, want one failure", got)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "90", "1")), nil) // N3: a reset
		hr = c.Take("history", `{"room_id":"a","before":"90"}`)
		c.Reply(hr.ID, page("", "", false, "90", "1"))
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseLive {
			t.Errorf("event %+v", rr)
		}
	})
}

// Many rooms that complete at once (start at the head) do not nest pump
// calls: each completes, and every one is live.
func TestManyRoomsCompleteAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		var rooms []string
		for i := range 2000 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		noRequest(t, c, "history")
		onLoop(h, func(*loop) {
			for id, tr := range h.s.st.tracks {
				if tr.phase != PhaseLive {
					t.Errorf("%s %v", id, tr.phase)
				}
			}
			if len(h.s.st.tracks) != 2000 {
				t.Errorf("%d tracked", len(h.s.st.tracks))
			}
		})
	})
}

// N65: a long retry_after wait shows the room's live records meanwhile:
// one failed event with RetryIn, frames do not ask again before the wait
// is over, and the recovery after it completes with a "caught up" event.
func TestN65_LongRetryAfterShowsLiveThenRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101"}`)
		c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":30}}}`)
		rr := waitFor[RoomRecovery](h)
		if rr.Phase != PhaseFailed || rr.RetryIn != 30*time.Second {
			t.Errorf("event %+v", rr)
		}
		c.Notify("message", m("130", "130", "a"))
		if got := applied(h); !slices.Equal(got, []string{"130@130"}) {
			t.Errorf("live while delayed: %v", got)
		}
		c.Notify("room_update", `{"updated":[`+roomRec("a", "130", "1")+`]}`)
		noRequest(t, c, "history")
		onLoop(h, func(*loop) {}) // Retry is also held
		h.s.Retry("a")
		noRequest(t, c, "history")
		time.Sleep(30 * time.Second)
		hr = c.Take("history", `{"room_id":"a","after":"101","before":"130"}`)
		c.Reply(hr.ID, page("101", "130", false, "130", "1", m("110", "110", "a")))
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseLive {
			t.Errorf("event %+v", rr)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 130 {
			t.Errorf("C %d", tip.Hi)
		}
	})
}

// N65: a long retry_after wait ends with its connection and with its
// identity: the room recovers at once, and when that fails, the next room
// record tries again, though the old wait would still run; its end asks
// nothing.
func TestN65_LongWaitEndsWithConnectionAndIdentity(t *testing.T) {
	for _, tc := range []struct {
		name string
		// next ends the wait's connection or identity, up to the listing.
		next func(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn, list string) *fakeserver.Conn
	}{
		{"disconnect", func(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn, list string) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			connect(t, c, list, nil)
			return c
		}},
		{"identity change", func(_ *testing.T, _ *fakeserver.Server, c *fakeserver.Conn, list string) *fakeserver.Conn {
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			c.Reply(c.Take("room_list", "").ID, list)
			return c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := liveAt100(t, nil)
				c.Close()
				c = srv.Accept()
				connect(t, c, listing(roomRec("a", "120", "1")), nil)
				hr := c.Take("history", "")
				c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":300}}}`)
				if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed || rr.RetryIn != 300*time.Second {
					t.Fatalf("event %+v", rr)
				}
				ends := time.Now().Add(300 * time.Second)

				c = tc.next(t, srv, c, listing(roomRec("a", "120", "1")))
				hr = c.Take("history", "")
				c.ReplyError(hr.ID, -32603, "db down")
				if p := phaseOf(h, "a"); p != PhaseFailed {
					t.Fatalf("phase %v after the error", p)
				}
				c.Notify("room_update", `{"updated":[`+roomRec("a", "130", "1")+`]}`)
				synctest.Wait()
				hr, ok := c.TryTake("history", "")
				if !ok {
					t.Fatal("the old wait still holds the room")
				}
				c.ReplyError(hr.ID, -32603, "db down")
				if !time.Now().Before(ends) {
					t.Fatal("the old wait is over: the test shows nothing")
				}
				time.Sleep(time.Until(ends) + time.Second)
				noRequest(t, c, "history")
			})
		})
	}
}

// N65: after MaxWaits retry_after replies in a row the room fails.
func TestN65_ManyWaitsFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		for range MaxWaits {
			hr := c.Take("history", `{"room_id":"a"}`)
			c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":1}}}`)
			time.Sleep(time.Second)
		}
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":1}}}`)
		rr := waitFor[RoomRecovery](h)
		if rr.Phase != PhaseFailed || rr.RetryIn != 0 || !strings.Contains(rr.Reason, "wait") {
			t.Errorf("event %+v", rr)
		}
		time.Sleep(time.Second)
		noRequest(t, c, "history")
	})
}

// A frame during the recovery raises the floor past the C the page
// reaches: the room keeps an empty tip at F, and recovers again to the
// frame's head (the records between were not delivered live).
func TestFloorPastCDuringRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "103", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"103"}`)
		c.Notify("room_update", `{"updated":[`+roomRec("a", "200", "150")+`]}`)
		c.Reply(hr.ID, page("101", "103", false, "103", "1", m("102", "102", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"150","before":"200"}`)
		c.Reply(hr.ID, page("150", "200", false, "200", "150", m("160", "160", "a")))
		if tip := tipOf(t, h, "a"); tip.Hi != 200 || tip.Lo != 150 {
			t.Errorf("tip %+v", tip)
		}
		c.Notify("message", m("210", "210", "a"))
		if tip := tipOf(t, h, "a"); tip.Hi != 210 {
			t.Errorf("a live record after: tip %+v", tip)
		}
	})
}

// N66: a move into a room that buffers applies at once, because the room
// it left counts it: when the buffer is dropped (left), the source room
// still holds the message at the log_id its C passed.
func TestN66_MoveIntoBufferingRoomApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1"), roomRec("b", "100", "1")), nil)
		for range 2 {
			hr := c.Take("history", "")
			var p proto.History
			unmarshalT(t, hr.Params, &p)
			if p.RoomID == "a" {
				c.Reply(hr.ID, page("", "", false, "120", "1", m("120", "120", "a")))
			} else {
				c.Reply(hr.ID, page("", "", false, "100", "1"))
			}
		}
		c.Notify("room_update", `{"updated":[`+roomRec("b", "125", "1")+`]}`)
		hb := c.Take("history", `{"room_id":"b"}`)
		applied(h)
		c.Notify("message", `{"message_id":"120","log_id":"130","room_id":"b","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"moved"}}`)
		if got := applied(h); !slices.Equal(got, []string{"120@130"}) {
			t.Errorf("applied %v", got)
		}
		c.Notify("room_update", `{"left":[{"room_id":"b"}]}`)
		c.Reply(hb.ID, page("", "", false, "125", "1"))
		synctest.Wait()
		if tip := tipOf(t, h, "a"); tip.Hi != 130 {
			t.Errorf("a's C %d", tip.Hi)
		}
		inspect(h, func(s *store.Store) {
			if got := s.Homed("a"); len(got) != 0 {
				t.Errorf("a still holds %+v", got)
			}
		})
	})
}

// A retry of a failed room reaches the live records applied while it was
// failed: C is not left below records it holds.
func TestRetryReachesLiveRecords(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", "")
		c.ReplyError(hr.ID, -32603, "db down")
		c.Notify("message", m("130", "130", "a"))
		c.Notify("message", m("140", "140", "a"))
		synctest.Wait()
		h.s.Retry("a")
		hr = c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Reply(hr.ID, page("101", "120", false, "140", "1", m("110", "110", "a")))
		if tip := tipOf(t, h, "a"); tip.Hi != 140 {
			t.Errorf("C %d", tip.Hi)
		}
	})
}

// N65: a failure after a reported delay is reported too, without RetryIn;
// a frame during the wait (also a join) does not start a recovery.
func TestN65_FailureAfterDelayReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		hr := c.Take("history", "")
		c.Send(`{"id":"` + hr.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":30}}}`)
		if rr := waitFor[RoomRecovery](h); rr.RetryIn == 0 {
			t.Errorf("event %+v", rr)
		}
		c.Notify("room_update", `{"joined":[`+roomRec("a", "130", "1")+`]}`)
		noRequest(t, c, "history")
		time.Sleep(30 * time.Second)
		hr = c.Take("history", "")
		c.ReplyError(hr.ID, -32603, "db down")
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed || rr.RetryIn != 0 {
			t.Errorf("event %+v", rr)
		}
	})
}

// With OpenThreads (tail), a joined thread recovers after a reconnect like
// a top-level room: what was sent in it meanwhile is fetched. The rex
// report: a thread under general missed two messages over a reconnect.
func TestOpenThreadsRecoverJoinedThread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		thread := func(latest string) string {
			return `{"room_id":"t","log_id":"5","parent_room_id":"general","title":"T","latest_log_id":"` + latest + `","history_log_id":"5"}`
		}
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start, c.Rebuild, c.OpenThreads = StartAtHead, StartFromFloor, true })
		c := srv.Accept()
		connect(t, c, listing(thread("100")), nil)
		noRequest(t, c, "history") // at the head (N63)
		c.Notify("message", m("100", "100", "t"))
		applied(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(thread("120")), nil)
		hr := c.Take("history", `{"room_id":"t","after":"101","before":"120"}`)
		c.Reply(hr.ID, page("101", "120", false, "120", "5", m("110", "110", "t"), m("120", "120", "t")))
		if got := applied(h); !slices.Equal(got, []string{"110@110", "120@120"}) {
			t.Errorf("applied %v", got)
		}
		if p := phaseOf(h, "t"); p != PhaseLive {
			t.Errorf("phase %v", p)
		}
	})
}

// A Retry that fails again is reported, though a repeat failure on its
// own is not: the R key waits for its result (found in the M2.2e
// reviews: "retrying the history…" stayed for good).
func TestN95_RetryFailingAgainIsReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.ReplyError(hr.ID, -32603, "db down")
		synctest.Wait()
		waitFor[RoomRecovery](h)
		h.s.Retry("a")
		hr = c.Take("history", `{"room_id":"a","before":"100"}`)
		c.ReplyError(hr.ID, -32603, "still down")
		synctest.Wait()
		if rr := waitFor[RoomRecovery](h); rr.Phase != PhaseFailed || !strings.Contains(rr.Reason, "still down") {
			t.Errorf("event %+v", rr)
		}
	})
}

// fix-retry-queue-full-mark, F1: Retry answers whether its ask was
// queued, as SetMute does: true while the command queue has room, false
// once 16 commands wait, and nothing more is queued then. The session is
// never run, so nothing takes the queue.
func TestRetryAnswersFalseWhenQueueFull(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range cap(s.cmds) {
		if !s.Retry("a") {
			t.Fatalf("ask %d of %d answered false with room in the queue", i+1, cap(s.cmds))
		}
	}
	if s.Retry("a") {
		t.Error("a full queue answered true")
	}
	if len(s.cmds) != cap(s.cmds) {
		t.Errorf("queue holds %d, want %d", len(s.cmds), cap(s.cmds))
	}
}
