package client

import (
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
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

// Reading a room or thread without joining it (slice M3.10h,
// docs/briefs/M3.10h.md). Room a is joined, room r is not.

// refuse replies with an error whose message holds any text.
func refuse(c *fakeserver.Conn, id, msg string) {
	b, _ := json.Marshal(msg)
	c.Send(`{"id":"` + id + `","error":{"code":-32603,"message":` + string(b) + `}}`)
}

// readOut drains the events and gives what RoomReading events said of r,
// and the other events.
func readOut(h *harness) (states []RoomReading, others []Event) {
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			h.note(e)
			if rr, ok := e.(RoomReading); ok {
				states = append(states, rr)
			} else {
				others = append(others, e)
			}
		default:
			return states, others
		}
	}
}

// reads is readOut's states, as words.
func reads(h *harness) string {
	rs, _ := readOut(h)
	return readWords(rs)
}

func readWords(rs []RoomReading) string {
	var out []string
	for _, r := range rs {
		w := [...]string{"reading", "up-to-date", "failed", "unavailable"}[r.State]
		if r.State == ReadFailed {
			w += "(" + r.Reason + ")"
		}
		if r.RetryIn > 0 {
			w += "[" + r.RetryIn.String() + "]"
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// newest is a newest page of r: [first, latest], with older history when
// more.
func newest(first, latest string, more bool, ids ...string) string {
	var ms []string
	for _, id := range ids {
		ms = append(ms, m(id, id, "r"))
	}
	return page(first, latest, more, latest, "1", ms...)
}

// asked watches r on a live session and asks to read it.
func asked(t *testing.T, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv, h, c := liveAt100(t, mut)
	h.s.Watch("r")
	if !h.s.ReadRoom("r") {
		t.Fatal("ask refused")
	}
	return srv, h, c
}

// readTo100 is r read up to 100, with older history, holding 90 and 100.
func readTo100(t *testing.T, mut func(*Config)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv, h, c := asked(t, mut)
	hr := c.Take("history", `{"room_id":"r"}`)
	c.Reply(hr.ID, newest("90", "100", true, "90", "100"))
	wantSegs(t, h, "r", "[90 100]")
	reads(h)
	return srv, h, c
}

// held is r's message ids in the store.
func held(h *harness, room string) string {
	synctest.Wait()
	var out []string
	inspect(h, func(s *store.Store) {
		for _, m := range s.Homed(room) {
			out = append(out, fmt.Sprint(m.ID))
		}
	})
	return strings.Join(out, " ")
}

// waitReply answers request id with a retry_after of sec seconds.
func waitReply(c *fakeserver.Conn, id string, sec int) {
	c.Send(fmt.Sprintf(`{"id":%q,"error":{"code":-32002,"message":"slow down","data":{"retry_after":%d}}}`, id, sec))
}

func joinR(c *fakeserver.Conn, latest string) {
	c.Notify("room_update", `{"joined":[`+roomRec("r", latest, "1")+`]}`)
}

// reconnect ends the connection and plays the next one up to the listing.
func reconnect(t *testing.T, srv *fakeserver.Server, c *fakeserver.Conn, list string) *fakeserver.Conn {
	t.Helper()
	c.Close()
	c = srv.Accept()
	connect(t, c, list, nil)
	return c
}

var listA = listing(roomRec("a", "100", "1"))

// C1, B5: an ask sends one history request, with no after and no room_join,
// and the page is in the RoomView below an older row.
func TestN199_HistoryOfRoomNotJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		hr := c.Take("history", `{"room_id":"r","limit":200}`)
		if s := string(hr.Params); strings.Contains(s, "after") || strings.Contains(s, "before") {
			t.Fatalf("params %s", s)
		}
		if got := reads(h); got != "reading" {
			t.Fatalf("events %q", got)
		}
		c.Reply(hr.ID, newest("90", "100", true, "90", "100"))
		if got := reads(h); got != "up-to-date" {
			t.Fatalf("events %q", got)
		}
		v := lastView(t, h, "r")
		if v.Mode != store.Covered || fmt.Sprint(ids(v)) != "[90 100]" || v.Rows[0].Kind != store.RowOlder || !v.Rows[0].Loadable {
			t.Errorf("view %v %v", v.Mode, kinds(v))
		}
		noRequest(t, c, "history")
		noRequest(t, c, "room_join")
	})
}

// C2, B5: watching and leaving send nothing; an ask for a joined room or
// one not watched does nothing.
func TestReadRoomOnlyByAsk(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("r")
		h.s.Watch("")
		noRequest(t, c, "history")
		h.s.ReadRoom("r") // not watched
		h.s.Watch("a")
		h.s.ReadRoom("a") // joined
		noRequest(t, c, "history")
		if got := reads(h); got != "" {
			t.Errorf("events %q", got)
		}
	})
}

// C3, B5: an ask before the connection is live runs once after the room
// list, also for a room the last connection had as joined.
func TestReadRoomAskKept(t *testing.T) {
	t.Run("before live", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			h.s.Watch("r")
			h.s.ReadRoom("r")
			c := srv.Accept()
			noRequest(t, c, "history")
			connect(t, c, listA, nil)
			answerEmptyFor(t, c, "a", "100")
			c.Take("history", `{"room_id":"r"}`)
			noRequest(t, c, "history")
		})
	})
	t.Run("joined on the last connection", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c.Notify("room_update", `{"joined":[`+roomRec("r", "0", "1")+`]}`)
			synctest.Wait()
			h.s.Watch("r")
			c.Close()
			synctest.Wait()
			h.s.ReadRoom("r")
			c = srv.Accept()
			connect(t, c, listA, nil)
			c.Take("history", `{"room_id":"r","limit":200}`)
		})
	})
	t.Run("queue full", func(t *testing.T) {
		s, err := New(Config{Address: "ws://localhost/"})
		if err != nil {
			t.Fatal(err)
		}
		for i := range 17 {
			if got := s.ReadRoom("r"); got != (i < 16) {
				t.Fatalf("ask %d answered %v", i, got)
			}
		}
	})
}

// answerEmptyFor answers room's next history request with an empty page.
func answerEmptyFor(t *testing.T, c *fakeserver.Conn, room, latest string) {
	t.Helper()
	hr := c.Take("history", `{"room_id":"`+room+`"}`)
	c.Reply(hr.ID, page("", "", false, latest, "1"))
}

// C4, B2: another room drops the request and the wait; a later ask shows
// what was held and asks from the position + 1.
func TestReadRoomWatchElsewhere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		h.s.Watch("a")
		synctest.Wait()
		c.Reply(hr.ID, page("101", "200", false, "200", "1", m("150", "150", "r")))
		synctest.Wait()
		if got := held(h, "r"); got != "90 100" {
			t.Fatalf("held %s", got)
		}
		noRequest(t, c, "history")
		reads(h)
		v := lastView(t, h, "r") // watched again: shown at once
		if fmt.Sprint(ids(v)) != "[90 100]" {
			t.Errorf("view %v", ids(v))
		}
		noRequest(t, c, "history")
		h.s.ReadRoom("r")
		c.Take("history", `{"room_id":"r","after":"101"}`)
		// A switch there and back before the loop looks, or the same
		// room again, ends nothing.
		onLoop(h, func(*loop) {
			h.s.Watch("a")
			h.s.Watch("r")
		})
		h.s.Watch("r")
		synctest.Wait()
		onLoop(h, func(*loop) {
			if h.s.st.reading != "r" || h.s.st.tracks["r"] == nil || h.s.st.tracks["r"].rec == nil {
				t.Error("the read ended")
			}
		})
		noRequest(t, c, "history")
	})
}

// C5, B2: past the byte limit a room only read and not in view goes whole.
func TestReadRoomEvicted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(cfg *Config) { cfg.Limits = store.Limits{RecordBytes: 7000, EvictKeep: 2} })
		big := func(id, room string) string {
			return `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"` + room + `","from":{"user_id":"u"},"body":{"text":"` + strings.Repeat("x", 500) + `"}}`
		}
		read := func(room string, first int) {
			h.s.Watch(room)
			h.s.ReadRoom(room)
			hr := c.Take("history", `{"room_id":"`+room+`"}`)
			c.Reply(hr.ID, page(fmt.Sprint(first), fmt.Sprint(first+1), false, fmt.Sprint(first+1), "1",
				big(fmt.Sprint(first), room), big(fmt.Sprint(first+1), room)))
			synctest.Wait()
		}
		read("r", 10)
		read("s", 20)
		if got := held(h, "r"); got != "10 11" {
			t.Fatalf("held before the limit: %q", got)
		}
		read("q", 30)
		if got := held(h, "r"); got != "" {
			t.Errorf("r kept %q", got)
		}
		if got := held(h, "q"); got != "30 31" {
			t.Errorf("the room open lost %q", got)
		}
	})
}

// C6, B3: reading again pages forward to the cap, then loads the newest
// page with a gap row, which LoadGap fills.
func TestReadRoomCapAndGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 2 } })
		h.s.ReadRoom("r")
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("101", "200", true, "900", "1", m("150", "150", "r")))
		hr = c.Take("history", `{"room_id":"r","after":"201"}`)
		c.Reply(hr.ID, page("201", "300", true, "900", "1", m("250", "250", "r")))
		hr = c.Take("history", `{"room_id":"r","limit":200}`)
		c.Reply(hr.ID, newest("800", "900", true, "850"))
		wantSegs(t, h, "r", "[90 300] [800 900]")
		v := lastView(t, h, "r")
		if !hasRow(v, store.RowGap) {
			t.Fatalf("rows %v", kinds(v))
		}
		h.s.LoadGap("r", 301, FromAbove)
		hr = c.Take("history", `{"room_id":"r","after":"301","before":"799"}`)
		c.Reply(hr.ID, page("301", "799", false, "900", "1", m("500", "500", "r")))
		wantSegs(t, h, "r", "[90 900]")
	})
}

// C7, B3, B2: after a reconnect the open room is read from its position,
// and a held one is not.
func TestReadRoomReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := readTo100(t, nil)
		c = reconnect(t, srv, c, listA)
		c.Take("history", `{"room_id":"r","after":"101"}`)
		h.s.Watch("a")
		synctest.Wait()
		c = reconnect(t, srv, c, listA)
		synctest.Wait()
		if f, ok := c.TryTake("history", `{"room_id":"r"}`); ok {
			t.Fatalf("a held room read: %s", f.Raw)
		}
		if got := held(h, "r"); got != "90 100" {
			t.Errorf("held %s", got)
		}
	})
}

// C8, B4, B16: a refusal, an invalid page and no answer each keep what is
// held, fail the room and report once; only an ask, Retry or a reconnect
// asks again, and a second failure is reported too.
func TestN199_ReadRefusedOrUnanswered(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer func(c *fakeserver.Conn, id string)
		reason string
		msg    string
	}{
		{"refused", func(c *fakeserver.Conn, id string) { refuse(c, id, "no \x1b[31mentry") },
			"the server refused a history request", "no \x1b[31mentry"},
		{"invalid page", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"more":1}`) }, "invalid history page", ""},
		{"no answer", func(*fakeserver.Conn, string) { time.Sleep(ReadTimeout + time.Second) }, "no reply to a history request", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := readTo100(t, nil)
				fail := func() {
					t.Helper()
					hr := c.Take("history", `{"room_id":"r","after":"101"}`)
					tc.answer(c, hr.ID)
					rs, others := readOut(h)
					if len(rs) != 2 || rs[1].State != ReadFailed || rs[1].Reason != tc.reason || rs[1].Message != tc.msg {
						t.Fatalf("events %+v", rs)
					}
					if n := len(eventsOf[RoomRecovery](others)); n != 0 {
						t.Errorf("%d RoomRecovery", n)
					}
					if got := held(h, "r"); got != "90 100" {
						t.Errorf("held %s", got)
					}
					if v := lastView(t, h, "r"); v.Mode != store.Failed {
						t.Errorf("mode %v", v.Mode)
					}
					time.Sleep(time.Minute)
					noRequest(t, c, "history")
				}
				h.s.ReadRoom("r")
				fail()
				h.s.ReadRoom("r")
				fail()
				h.s.Retry("r")
				fail()
				c = reconnect(t, srv, c, listA)
				fail()
			})
		})
	}
}

// B4: a join's recovery that fails after a failed read is reported as a
// first failure.
func TestReadRoomJoinFailureReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		c.ReplyError(c.Take("history", `{"room_id":"r"}`).ID, -32603, "no")
		reads(h)
		joinR(c, "200")
		c.ReplyError(c.Take("history", `{"room_id":"r","after":"101","before":"200"}`).ID, -32603, "no")
		_, others := readOut(h)
		if rec := eventsOf[RoomRecovery](others); len(rec) != 1 || rec[0].Phase != PhaseFailed {
			t.Errorf("recovery events %+v", rec)
		}
	})
}

// C9, B6: an ask while a read runs sends nothing; up to date it reads
// forward; with a page load in flight it reads when the load ends.
func TestReadRoomAskAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		hr := c.Take("history", `{"room_id":"r"}`)
		h.s.ReadRoom("r")
		h.s.Retry("r")
		noRequest(t, c, "history")
		c.Reply(hr.ID, newest("90", "100", true, "90"))
		synctest.Wait()
		h.s.ReadRoom("r")
		hr = c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		synctest.Wait()
		h.s.LoadOlder("r", 0)
		hr = c.Take("history", `{"room_id":"r","before":"89"}`)
		h.s.ReadRoom("r")
		noRequest(t, c, "history")
		c.Reply(hr.ID, page("80", "89", false, "100", "1", m("80", "80", "r")))
		c.Take("history", `{"room_id":"r","after":"101"}`)
		wantSegs(t, h, "r", "[1 100]")
	})
}

// C10, B9: a short wait repeats the request with its id and says nothing;
// a longer one is reported and goes on by itself; the fourth in a row
// fails.
func TestReadRoomRetryAfter(t *testing.T) {
	wait := waitReply
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		hr := c.Take("history", `{"room_id":"r"}`)
		reads(h)
		wait(c, hr.ID, 2)
		h.s.ReadRoom("r")
		noRequest(t, c, "history")
		time.Sleep(2 * time.Second)
		again := c.Take("history", `{"room_id":"r"}`)
		if again.ID != hr.ID || reads(h) != "" {
			t.Fatalf("id %s, want %s", again.ID, hr.ID)
		}
		wait(c, again.ID, 30)
		if got := reads(h); got != "failed(history delayed by the server)[30s]" {
			t.Fatalf("events %q", got)
		}
		h.s.ReadRoom("r")
		noRequest(t, c, "history")
		time.Sleep(30 * time.Second)
		hr = c.Take("history", `{"room_id":"r"}`)
		if got := reads(h); got != "reading" {
			t.Fatalf("events %q", got)
		}
		wait(c, hr.ID, 1)
		time.Sleep(time.Second)
		wait(c, c.Take("history", `{"room_id":"r"}`).ID, 1)
		if got := reads(h); got != "failed(the server asked to wait 4 times in a row)" {
			t.Fatalf("events %q", got)
		}
		time.Sleep(time.Minute)
		noRequest(t, c, "history")
	})
	t.Run("outlasts a watch", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := asked(t, nil)
			wait(c, c.Take("history", `{"room_id":"r"}`).ID, 30)
			synctest.Wait()
			h.s.Watch("a")
			synctest.Wait()
			time.Sleep(10 * time.Second)
			h.s.Watch("r")
			reads(h)
			h.s.ReadRoom("r")
			if got := reads(h); got != "failed(history delayed by the server)[20s]" {
				t.Fatalf("events %q", got)
			}
			noRequest(t, c, "history")
			time.Sleep(20 * time.Second)
			wait(c, c.Take("history", `{"room_id":"r"}`).ID, 1)
			time.Sleep(time.Second)
			wait(c, c.Take("history", `{"room_id":"r"}`).ID, 1)
			time.Sleep(time.Second)
			wait(c, c.Take("history", `{"room_id":"r"}`).ID, 1)
			synctest.Wait()
			if got := reads(h); !strings.Contains(got, "4 times in a row") {
				t.Errorf("events %q", got)
			}
		})
	})
	t.Run("a join waits the rest", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.ReadRoom("r")
			wait(c, c.Take("history", `{"room_id":"r"}`).ID, 30)
			synctest.Wait()
			time.Sleep(10 * time.Second)
			applied(h)
			joinR(c, "200")
			_, others := readOut(h)
			if rec := eventsOf[RoomRecovery](others); len(rec) != 1 || rec[0].RetryIn != 20*time.Second {
				t.Fatalf("recovery events %+v", rec)
			}
			c.Notify("message", m("201", "201", "r"))
			if got := applied(h); strings.Join(got, " ") != "201@201" {
				t.Errorf("live %v", got)
			}
			noRequest(t, c, "history")
			time.Sleep(20 * time.Second)
			c.Take("history", `{"room_id":"r","after":"101","before":"200"}`)
		})
	})
}

// C11, B7: a room only read counts nothing, rings nothing, saves nothing
// and sends no cursor.
func TestReadRoomNothingCounted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, func(cfg *Config) { cfg.Saved = &memSaved{}; cfg.Checkpoints = true })
		mention := func(id, lg string) string {
			return `{"message_id":"` + id + `","log_id":"` + lg + `","room_id":"r","from":{"user_id":"u"},"body":{"text":"hi","mentions":["ada"]}}`
		}
		// A server that takes cursors, and room a's goes: r's would too.
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","activity"]}`)
		c.Notify("message", m("101", "101", "a"))
		synctest.Wait()
		h.s.Read("ada", "a", 101, h.epoch("a"))
		c.Notify("message", mention("110", "110"))
		c.Notify("message", mention("90", "111"))
		synctest.Wait()
		var epoch uint64 // no Unread names r's
		onLoop(h, func(l *loop) { epoch = l.st.epoch("r") })
		h.s.Read("ada", "r", 110, epoch)
		h.s.MarkRead(MarkAsk{Room: "r", User: "ada", Epoch: epoch})
		h.s.MarkRead(MarkAsk{All: true, User: "ada"})
		_, others := readOut(h)
		for _, e := range others {
			switch e := e.(type) {
			case Unread:
				if e.RoomID == "r" {
					t.Errorf("unread %+v", e)
				}
			case Notify:
				if e.RoomID != "a" {
					t.Errorf("rang %+v", e)
				}
			case CheckpointMoved:
				if e.RoomID == "r" {
					t.Errorf("checkpoint %+v", e)
				}
			}
		}
		// This guest has no token, so nothing reaches Config.Saved: what
		// the session holds as saved says it.
		onLoop(h, func(l *loop) {
			if r, c := l.st.savedRead("r"), l.st.savedCP("r"); r != 0 || c != 0 {
				t.Errorf("saved read %d, checkpoint %d", r, c)
			}
			if l.st.savedRead("a") != 101 {
				t.Error("a's read not saved")
			}
		})
		wantSegs(t, h, "r", "[90 100]")
		time.Sleep(time.Minute)
		synctest.Wait()
		sent := c.Notifications("activity")
		if len(sent) == 0 {
			t.Error("no cursor sent for a")
		}
		for _, f := range sent {
			if !strings.Contains(string(f.Params), `"room_id":"a"`) {
				t.Errorf("sent %s", f.Params)
			}
		}
	})
}

// C12, B8, B12: nothing but a page moves the position: then a join finds
// every message between the read and it.
func TestReadRoomThenJoin(t *testing.T) {
	ownJoin := `{"memberships":[{"log_id":"150","room_id":"r","user":{"user_id":"ada"},"joined":true}]}`
	moved := `{"message_id":"120","log_id":"150","room_id":"r","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"moved"}}`
	for _, tc := range []struct {
		name string
		do   func(c *fakeserver.Conn)
	}{
		{"others post", func(c *fakeserver.Conn) {}},
		{"own join record first", func(c *fakeserver.Conn) { c.Notify("room_update", ownJoin) }},
		{"updated record", func(c *fakeserver.Conn) {
			c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"150","title":"R","latest_log_id":"150"}]}`)
		}},
		{"message moved in", func(c *fakeserver.Conn) { c.Notify("message", moved) }},
		{"live post", func(c *fakeserver.Conn) { c.Notify("message", m("140", "140", "r")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				tc.do(c)
				synctest.Wait()
				noRequest(t, c, "history")
				wantSegs(t, h, "r", "[90 100]")
				joinR(c, "200")
				hr := c.Take("history", `{"room_id":"r","after":"101","before":"200"}`)
				msgs := []string{m("110", "110", "r"), m("140", "140", "r"), moved, m("200", "200", "r")}
				c.Reply(hr.ID, page("101", "200", false, "200", "1", msgs...))
				wantSegs(t, h, "r", "[90 200]")
				if got := held(h, "r"); got != "90 100 110 120 140 200" {
					t.Errorf("held %s", got)
				}
				noRequest(t, c, "history")
			})
		})
	}
}

// C13, B8: a join in each state keeps what is held, drops a late reply and
// recovers from the position.
func TestReadRoomJoinInEachState(t *testing.T) {
	from101 := `{"room_id":"r","after":"101","before":"300"}`
	for _, tc := range []struct {
		name string
		// in leaves the read in its state, and gives the id of the request
		// in flight, if any.
		in   func(t *testing.T, h *harness, c *fakeserver.Conn) string
		want string
	}{
		{"up to date", func(*testing.T, *harness, *fakeserver.Conn) string { return "" }, from101},
		{"forward page", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			return c.Take("history", `{"room_id":"r"}`).ID
		}, from101},
		{"newest page after the cap", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			c.Reply(c.Take("history", `{"room_id":"r"}`).ID, page("101", "120", true, "300", "1", m("110", "110", "r")))
			return c.Take("history", `{"room_id":"r"}`).ID
		}, `{"room_id":"r","after":"121","before":"300"}`},
		{"short wait", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			id := c.Take("history", `{"room_id":"r"}`).ID
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"w","data":{"retry_after":2}}}`)
			return ""
		}, from101},
		{"long wait", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			id := c.Take("history", `{"room_id":"r"}`).ID
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"w","data":{"retry_after":20}}}`)
			return ""
		}, from101},
		{"failed", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			c.ReplyError(c.Take("history", `{"room_id":"r"}`).ID, -32603, "no")
			return ""
		}, from101},
		{"too large", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.ReadRoom("r")
			c.Take("history", `{"room_id":"r"}`)
			onLoop(h, func(l *loop) { l.st.tracks["r"].tooLarge = true })
			return ""
		}, from101},
		{"held", func(t *testing.T, h *harness, c *fakeserver.Conn) string {
			h.s.Watch("a")
			return ""
		}, from101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				late := tc.in(t, h, c)
				synctest.Wait()
				joinR(c, "300")
				synctest.Wait()
				if late != "" {
					c.Reply(late, page("101", "300", false, "300", "1", m("299", "299", "r")))
				}
				time.Sleep(25 * time.Second)
				hr := c.Take("history", tc.want)
				c.Reply(hr.ID, page("121", "300", false, "300", "1", m("200", "200", "r")))
				synctest.Wait()
				if got := held(h, "r"); got != "90 100 200" && got != "90 100 110 200" {
					t.Errorf("held %s", got)
				}
				wantSegs(t, h, "r", "[90 300]")
				if p := phaseOf(h, "r"); p != PhaseLive {
					t.Errorf("phase %v", p)
				}
				noRequest(t, c, "history")
			})
		})
	}
}

// B8: a join while the ask waits or its first page is in flight recovers as
// a room with nothing loaded.
func TestReadRoomJoinBeforeAPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		late := c.Take("history", `{"room_id":"r"}`)
		joinR(c, "300")
		synctest.Wait()
		c.Reply(late.ID, newest("250", "300", false, "299"))
		hr := c.Take("history", `{"room_id":"r","before":"300"}`)
		c.Reply(hr.ID, page("", "", false, "300", "1"))
		if got := held(h, "r"); got != "" {
			t.Errorf("held %s", got)
		}
		onLoop(h, func(l *loop) {
			if l.st.reading != "" || l.st.peeks["r"] != nil || l.st.readAt["r"] != 0 {
				t.Errorf("reading %q", l.st.reading)
			}
		})
	})
}

// C13, B8: a join while the ask is not sent yet recovers as a room with
// nothing loaded, with one request.
func TestReadRoomJoinBeforeSent(t *testing.T) {
	t.Run("waits for live", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c.Close()
			synctest.Wait()
			h.s.Watch("r")
			h.s.ReadRoom("r")
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "100", "1"), roomRec("r", "300", "1")), nil)
			c.Take("history", `{"room_id":"r","before":"300"}`)
			noRequest(t, c, "history")
			if got := reads(h); got != "" {
				t.Errorf("events %q", got)
			}
		})
	})
	t.Run("waits for a slot", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, nil)
			var recs, ids []string
			for i := range Slots {
				recs = append(recs, roomRec(fmt.Sprintf("b%d", i), "100", "1"))
			}
			c.Notify("room_update", `{"joined":[`+strings.Join(recs, ",")+`]}`)
			for range Slots {
				ids = append(ids, c.Take("history", "").ID)
			}
			h.s.Watch("r")
			h.s.ReadRoom("r")
			noRequest(t, c, "history")
			joinR(c, "300")
			noRequest(t, c, "history")
			c.Reply(ids[0], page("", "", false, "100", "1"))
			c.Take("history", `{"room_id":"r","before":"300"}`)
			noRequest(t, c, "history")
		})
	})
}

// B13: a page load in flight or held at a join is asked again after it.
func TestReadRoomJoinKeepsLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.LoadOlder("r", 0)
		late := c.Take("history", `{"room_id":"r","before":"89"}`)
		joinR(c, "100")
		synctest.Wait()
		c.Reply(late.ID, page("70", "89", false, "100", "1", m("70", "70", "r")))
		c.Take("history", `{"room_id":"r","before":"89"}`)
		if got := held(h, "r"); got != "90 100" {
			t.Errorf("held %s", got)
		}
	})
}

// B1, B8: a room read and held past the room limit at its join recovers
// from its position when it gets a row.
func TestReadRoomJoinPastRoomLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, func(cfg *Config) { cfg.Limits = store.Limits{Rooms: 1} })
		h.s.Watch("")
		synctest.Wait()
		joinR(c, "300")
		synctest.Wait()
		noRequest(t, c, "history")
		onLoop(h, func(l *loop) {
			if l.st.tracks["r"] != nil {
				t.Error("tracked with no row")
			}
		})
		h.s.Watch("r")
		c.Take("history", `{"room_id":"r","after":"101"}`)
	})
}

// C14, B8: a join found by the reconnect's room list recovers from the
// position too.
func TestReadRoomJoinedByList(t *testing.T) {
	for _, watch := range []string{"r", "a"} {
		t.Run(watch, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := readTo100(t, nil)
				h.s.Watch(watch)
				synctest.Wait()
				c = reconnect(t, srv, c, listing(roomRec("a", "100", "1"), roomRec("r", "300", "1")))
				c.Take("history", `{"room_id":"r","after":"101","before":"300"}`)
			})
		})
	}
}

// C15, C16, B1, N96: after a join R is the position at it, or the server's
// cursor when later; no older page is loaded to count; one ring.
func TestN96_ReadRoomReadCursorStartsAtPosition(t *testing.T) {
	for _, tc := range []struct {
		name, cursor string
		r            store.LogID
		count        int
	}{
		{"position", "", 100, 2},
		{"server cursor later", "150", 150, 1},
		{"server cursor earlier", "50", 100, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 20 } })
				joinR(c, "200")
				if tc.cursor != "" {
					onLoop(h, func(l *loop) { l.st.cursorOf("r").top = logID(tc.cursor) })
				}
				hr := c.Take("history", `{"room_id":"r","after":"101","before":"200"}`)
				c.Reply(hr.ID, page("101", "200", false, "200", "1", m("120", "120", "r"), m("180", "180", "r")))
				noRequest(t, c, "history")
				_, others := readOut(h)
				var u Unread
				for _, x := range eventsOf[Unread](others) {
					if x.RoomID == "r" {
						u = x
					}
				}
				if u.R != tc.r || u.Count != tc.count || u.Lower {
					t.Errorf("unread %+v", u)
				}
				if n := eventsOf[Notify](others); len(n) != 1 || !n[0].Missed || n[0].RoomID != "r" {
					t.Errorf("rings %+v", n)
				}
			})
		})
	}
}

// C16, B1: nothing loaded, or another log at the join: all counts; a thread
// with something loaded starts at its position and rings nothing, one with
// nothing counts nothing.
func TestN96_ReadRoomWithNothingLoadedAtJoin(t *testing.T) {
	thread := func(latest string) string {
		return `{"joined":[{"room_id":"r","log_id":"1","parent_room_id":"a","title":"R","latest_log_id":"` + latest + `","history_log_id":"1"}]}`
	}
	for _, tc := range []struct {
		name         string
		loaded, isTh bool
		open         bool
		join         string
		msgs         []string
		count, rings int
	}{
		{"room, another log", true, false, true, `{"joined":[` + roomRec("r", "50", "1") + `]}`, []string{m("40", "40", "r"), m("50", "50", "r")}, 2, 1},
		{"thread, loaded, open", true, true, true, thread("200"), []string{m("120", "120", "r")}, 1, 0},
		{"thread, loaded, held", true, true, false, thread("200"), []string{m("120", "120", "r")}, 1, 0},
		{"thread, nothing loaded", false, true, true, thread("200"), []string{m("120", "120", "r")}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := asked(t, nil)
				hr := c.Take("history", `{"room_id":"r"}`)
				if tc.loaded {
					c.Reply(hr.ID, newest("90", "100", true, "90", "100"))
				}
				synctest.Wait()
				if !tc.open {
					h.s.Watch("a")
				}
				synctest.Wait()
				reads(h)
				c.Notify("room_update", tc.join)
				hr = c.Take("history", `{"room_id":"r"}`)
				first, last := "101", "200"
				if tc.name == "room, another log" {
					first, last = "1", "50"
				}
				c.Reply(hr.ID, page(first, last, false, last, "1", tc.msgs...))
				_, others := readOut(h)
				count := 0
				for _, x := range eventsOf[Unread](others) {
					if x.RoomID == "r" {
						count = x.Count
					}
				}
				if count != tc.count || len(eventsOf[Notify](others)) != tc.rings {
					t.Errorf("count %d, rings %+v", count, eventsOf[Notify](others))
				}
			})
		})
	}
}

// C17, B10: another account forgets what was read, and the open room is
// read again after its list; a new user_id of the same account keeps it.
func TestReadRoomAccount(t *testing.T) {
	for _, tc := range []struct {
		name, notice, held, want string
	}{
		{"another account", `{"you":{"user_id":"bo"}}`, "", `{"room_id":"r","limit":200}`},
		{"new user_id", `{"old":{"user_id":"ada"},"new":{"user_id":"ada2"}}`, "90 100", `{"room_id":"r","after":"101"}`},
	} {
		for _, open := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s open=%v", tc.name, open), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					_, h, c := readTo100(t, nil)
					if !open {
						h.s.Watch("a")
						synctest.Wait()
					}
					c.Notify("user", tc.notice)
					rl := c.Take("room_list", "")
					c.Reply(rl.ID, listA)
					if got := held(h, "r"); got != tc.held {
						t.Errorf("held %q", got)
					}
					if open {
						hr := c.Take("history", tc.want)
						if s := string(hr.Params); tc.held == "" && strings.Contains(s, "after") {
							t.Errorf("params %s", s)
						}
					} else {
						synctest.Wait()
						if f, ok := c.TryTake("history", `{"room_id":"r"}`); ok {
							t.Errorf("read %s", f.Raw)
						}
					}
				})
			})
		}
	}
	t.Run("on a reconnect", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := readTo100(t, nil)
			c.Close()
			c = srv.Accept()
			c.SendServer(histServer)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"bo"}}`)
			c.Reply(c.Take("room_list", "").ID, listA)
			hr := c.Take("history", `{"room_id":"r","limit":200}`)
			if s := string(hr.Params); strings.Contains(s, "after") || held(h, "r") != "" {
				t.Errorf("params %s", s)
			}
		})
	})
}

// C18, B11: without history, rooms or the room list the ask is answered not
// available and nothing is sent.
func TestReadRoomUnavailable(t *testing.T) {
	for _, tc := range []struct{ name, server string }{
		{"no history", `{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`},
		{"no rooms", `{"apron":11,"auth":["guest"],"capabilities":["history"]}`},
		{"list refused", histServer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				c.SendServer(tc.server)
				c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
				switch tc.name {
				case "no history":
					c.Reply(c.Take("room_list", "").ID, listA)
				case "list refused":
					c.ReplyError(c.Take("room_list", "").ID, -32601, "no")
				case "no rooms":
					c.Reply(c.Take("history", "").ID, page("", "", false, "1", "1"))
				}
				h.waitState(Live)
				h.s.Watch("r")
				h.s.ReadRoom("r")
				if got := reads(h); got != "unavailable" {
					t.Errorf("events %q", got)
				}
				noRequest(t, c, "history")
			})
		})
	}
	t.Run("goes and comes back", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
			if got := reads(h); got != "unavailable" {
				t.Errorf("events %q", got)
			}
			if got := held(h, "r"); got != "90 100" {
				t.Errorf("held %q", got)
			}
			c.SendServer(histServer)
			c.Reply(c.Take("room_list", "").ID, listA)
			c.Take("history", `{"room_id":"r","after":"101"}`)
		})
	})
}

// C19, B5: a list again on the live connection keeps what is held and reads
// again; left forgets the room.
func TestReadRoomListAgainAndLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		onLoop(h, func(l *loop) { _ = l.listAgain() })
		c.Reply(c.Take("room_list", "").ID, listA)
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		if got := held(h, "r"); got != "90 100" {
			t.Errorf("held %q", got)
		}
		c.Notify("room_update", `{"left":[{"room_id":"r","log_id":"200"}]}`)
		hr = c.Take("history", `{"room_id":"r"}`)
		if s := string(hr.Params); strings.Contains(s, "after") {
			t.Errorf("params %s", s)
		}
		if got := held(h, "r"); got != "" {
			t.Errorf("held %q", got)
		}
	})
}

// C20, B13: older pages load while open; held while a read runs or the room
// is failed; a held room not open asks nothing; a refusal fails the row.
func TestReadRoomLoadOlder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		h.s.LoadOlder("r", 0)
		noRequest(t, c, "history")
		c.ReplyError(hr.ID, -32603, "no")
		noRequest(t, c, "history") // held while failed
		h.s.ReadRoom("r")
		hr = c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		hr = c.Take("history", `{"room_id":"r","before":"89"}`)
		c.ReplyError(hr.ID, -32603, "not that one")
		v := lastView(t, h, "r")
		if v.Load == nil || !v.Load.Failed || v.Mode != store.Covered {
			t.Errorf("load %+v mode %v", v.Load, v.Mode)
		}
		h.s.Watch("a")
		synctest.Wait()
		h.s.LoadOlder("r", 0)
		noRequest(t, c, "history")
	})
}

// C21, B14: an older latest_log_id in an updated resets nothing; a head
// below the position starts the room over; a floor past it clears it.
func TestReadRoomHeadAndFloor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"105","title":"R","latest_log_id":"5"}]}`)
		synctest.Wait()
		wantSegs(t, h, "r", "[90 100]")
		noRequest(t, c, "history")
		h.s.ReadRoom("r")
		c.Reply(c.Take("history", `{"room_id":"r","after":"101"}`).ID, page("", "", false, "50", "1"))
		hr := c.Take("history", `{"room_id":"r","limit":200}`)
		c.Reply(hr.ID, newest("40", "50", false, "40", "50"))
		wantSegs(t, h, "r", "[1 50]")
		if got := held(h, "r"); got != "40 50" {
			t.Errorf("held %q", got)
		}
	})
	t.Run("an older page's head", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.LoadOlder("r", 0)
			c.Reply(c.Take("history", `{"room_id":"r","before":"89"}`).ID, page("10", "20", false, "50", "1", m("10", "10", "r")))
			c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, newest("40", "50", false, "50"))
			if got := held(h, "r"); got != "50" {
				t.Errorf("held %q", got)
			}
		})
	})
	for _, open := range []bool{true, false} {
		t.Run(fmt.Sprintf("updated floor, open=%v", open), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				if !open {
					h.s.Watch("a")
					synctest.Wait()
				}
				c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"300","title":"R","latest_log_id":"300","history_log_id":"200"}]}`)
				if open {
					hr := c.Take("history", `{"room_id":"r","limit":200}`)
					c.Reply(hr.ID, page("250", "300", false, "300", "200", m("250", "250", "r")))
				}
				synctest.Wait()
				noRequest(t, c, "history")
				v := lastView(t, h, "r")
				if !hasRow(v, store.RowDiscarded) || strings.Contains(held(h, "r"), "90") {
					t.Errorf("rows %v, held %s", kinds(v), held(h, "r"))
				}
			})
		})
	}
	t.Run("updated floor on a failed room", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.ReadRoom("r")
			refuse(c, c.Take("history", `{"room_id":"r","after":"101"}`).ID, "no")
			synctest.Wait()
			c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"300","title":"R","latest_log_id":"300","history_log_id":"200"}]}`)
			c.Take("history", `{"room_id":"r","limit":200}`)
		})
	})
	t.Run("a reply's floor, and after the cap", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, func(cfg *Config) { cfg.PageCap = func(string) int { return 1 } })
			h.s.ReadRoom("r")
			c.Reply(c.Take("history", `{"room_id":"r","after":"101"}`).ID, page("101", "200", true, "900", "1", m("150", "150", "r")))
			c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, page("800", "900", true, "900", "500", m("850", "850", "r")))
			wantSegs(t, h, "r", "[800 900]")
			v := lastView(t, h, "r")
			if !hasRow(v, store.RowDiscarded) || hasRow(v, store.RowGap) {
				t.Errorf("rows %v", kinds(v))
			}
			h.s.ReadRoom("r")
			c.Reply(c.Take("history", `{"room_id":"r","after":"901"}`).ID, page("", "", false, "2000", "1500"))
			c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, page("1600", "2000", false, "2000", "1500", m("1600", "1600", "r")))
			wantSegs(t, h, "r", "[1500 2000]")
		})
	})
}

// C22, B15: a close on a reply over the read limit halves the limit; at the
// least one the read fails until an ask, not a reconnect; a join tries once
// more.
func TestReadRoomTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := asked(t, nil)
		var id string
		next := func(limit string) {
			t.Helper()
			c.Reply(id, page("1", "1", false, "1", "1", big("1")))
			c.ExpectClosed()
			c = srv.Accept()
			connect(t, c, listA, nil)
			if limit == "" {
				synctest.Wait()
				if f, ok := c.TryTake("history", `{"room_id":"r"}`); ok {
					t.Fatalf("asked again: %s", f.Raw)
				}
				return
			}
			id = c.Take("history", `{"room_id":"r","limit":`+limit+`}`).ID
		}
		id = c.Take("history", `{"room_id":"r","limit":200}`).ID
		for _, l := range []string{"100", "50", "25", "12", "10", ""} {
			next(l)
		}
		if got := reads(h); !strings.HasSuffix(got, "failed("+TooLargeReason+")") {
			t.Errorf("events %q", got)
		}
		c = reconnect(t, srv, c, listA)
		synctest.Wait()
		if _, ok := c.TryTake("history", `{"room_id":"r"}`); ok {
			t.Fatal("asked again after a reconnect")
		}
		h.s.ReadRoom("r")
		c.Take("history", `{"room_id":"r","limit":10}`)
		joinR(c, "100")
		c.Take("history", `{"room_id":"r","before":"100","limit":10}`)
	})
}

// C23, B12: after random asks, pages, posts, joins, leaves, updated
// records, watches and reconnects every segment held is whole against the
// server's log (I1), and after a join and its recovery nothing is missing
// without a gap row.
func TestReadRoomProperty(t *testing.T) {
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { readProperty(t, seed) })
		})
	}
}

// C24, B16: the message of the event is the server's, raw; hostile text
// does no harm.
func TestReadRoomHostileMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		msg := "\x1b]52;c;aGk=\a\u202e" + strings.Repeat("x", 100_000)
		refuse(c, c.Take("history", `{"room_id":"r"}`).ID, msg)
		rs, _ := readOut(h)
		if len(rs) != 2 || rs[1].Message != msg {
			t.Fatalf("%d events", len(rs))
		}
		h.s.ReadRoom("r")
		c.Take("history", `{"room_id":"r"}`)
	})
}

func logID(s string) store.LogID {
	id, _ := proto.ParseLogID(s)
	return id
}

// roomLog is the server's log of r: the log_ids of its messages.
type roomLog struct {
	ids    []int
	next   int
	joined bool
}

// answer replies to history request f from the log, at most 3 records a
// page.
func (g *roomLog) answer(t *testing.T, c *fakeserver.Conn, f fakeserver.Frame) {
	var p proto.History
	unmarshalT(t, f.Params, &p)
	if p.RoomID != "r" {
		c.Reply(f.ID, page("", "", false, "100", "1"))
		return
	}
	after, before := int(logID(p.After)), int(logID(p.Before))
	var in []int
	for _, id := range g.ids {
		if id >= after && (before == 0 || id <= before) {
			in = append(in, id)
		}
	}
	latest := strconv.Itoa(g.head())
	more := len(in) > 3
	if more && p.After != "" {
		in = in[:3]
	} else if more {
		in = in[len(in)-3:]
	}
	var ms []string
	for _, id := range in {
		ms = append(ms, m(strconv.Itoa(id), strconv.Itoa(id), "r"))
	}
	first, last := "", ""
	if len(in) > 0 {
		first, last = strconv.Itoa(in[0]), strconv.Itoa(in[len(in)-1])
	}
	c.Reply(f.ID, page(first, last, more, latest, "1", ms...))
}

func (g *roomLog) head() int {
	if len(g.ids) == 0 {
		return 0
	}
	return g.ids[len(g.ids)-1]
}

func (g *roomLog) post() string {
	g.next++
	g.ids = append(g.ids, g.next)
	return m(strconv.Itoa(g.next), strconv.Itoa(g.next), "r")
}

// whole checks I1: every message of the log inside a segment is held.
func (g *roomLog) whole(t *testing.T, h *harness, step string) {
	t.Helper()
	synctest.Wait()
	inspect(h, func(s *store.Store) {
		for _, seg := range s.Segments("r") {
			for _, id := range g.ids {
				if store.LogID(id) >= seg.Lo && store.LogID(id) <= seg.Hi {
					if _, ok := s.Message(store.LogID(id)); !ok {
						t.Fatalf("%s: %d missing inside [%d %d]", step, id, seg.Lo, seg.Hi)
					}
				}
			}
		}
	})
}

func readProperty(t *testing.T, seed uint64) {
	rng := rand.New(rand.NewPCG(seed, 1))
	g := &roomLog{next: 1000}
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(cfg *Config) { cfg.PageCap = func(string) int { return 2 } })
	c := srv.Accept()
	list := func() string {
		rooms := []string{roomRec("a", "100", "1")}
		if g.joined {
			rooms = append(rooms, roomRec("r", strconv.Itoa(g.head()), "1"))
		}
		return listing(rooms...)
	}
	connect(t, c, list(), nil)
	var pending []fakeserver.Frame
	take := func() {
		synctest.Wait()
		for {
			f, ok := c.TryTake("history", "")
			if !ok {
				return
			}
			pending = append(pending, f)
		}
	}
	answer := func(k int) {
		f := pending[k]
		pending = slices.Delete(pending, k, k+1)
		g.answer(t, c, f)
		take()
	}
	for range 4 {
		g.post()
	}
	h.s.Watch("r")
	var steps []string
	for range 60 {
		step := ""
		switch rng.IntN(12) {
		case 0:
			step = "ask"
			h.s.ReadRoom("r")
		case 1, 2, 3:
			step = "answer"
			take()
			if len(pending) > 0 {
				answer(rng.IntN(len(pending)))
			}
		case 4:
			step = "post"
			msg := g.post()
			if g.joined {
				c.Notify("message", msg)
			}
		case 5:
			step = "join"
			g.joined = true
			c.Notify("room_update", `{"joined":[`+roomRec("r", strconv.Itoa(g.head()), "1")+`]}`)
		case 6:
			if !g.joined {
				continue
			}
			step = "leave"
			g.joined = false
			c.Notify("room_update", `{"left":[{"room_id":"r","log_id":"`+strconv.Itoa(g.head())+`"}]}`)
		case 7:
			step = "updated"
			c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"1","title":"R","latest_log_id":"`+strconv.Itoa(1000+rng.IntN(g.next-999))+`"}]}`)
		case 8:
			step = "watch a"
			h.s.Watch("a")
		case 9:
			step = "watch r"
			h.s.Watch("r")
		case 10:
			step = "older"
			h.s.LoadOlder("r", 0)
		case 11:
			if rng.IntN(3) != 0 {
				continue
			}
			step = "reconnect"
			c.Close()
			c = srv.Accept()
			pending = nil
			connect(t, c, list(), nil)
		}
		steps = append(steps, step)
		take()
		g.whole(t, h, strings.Join(steps, ", "))
	}
	if !g.joined {
		g.joined = true
		c.Notify("room_update", `{"joined":[`+roomRec("r", strconv.Itoa(g.head()), "1")+`]}`)
	}
	for range 3 {
		take()
		for len(pending) > 0 {
			answer(0)
		}
		time.Sleep(time.Second)
	}
	g.whole(t, h, "end: "+strings.Join(steps, ", "))
	synctest.Wait()
	inspect(h, func(s *store.Store) {
		segs := s.Segments("r")
		if len(segs) == 0 || int(segs[len(segs)-1].Hi) < g.head() {
			t.Fatalf("head %d, segments %v after %s", g.head(), segs, strings.Join(steps, ", "))
		}
	})
}

// C4, B2: a wait that comes due, or an ask kept for Live, while another
// room is watched sends nothing.
func TestReadRoomWaitDroppedByWatch(t *testing.T) {
	for _, sec := range []int{2, 30} {
		t.Run(fmt.Sprintf("wait %d s", sec), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := asked(t, nil)
				waitReply(c, c.Take("history", `{"room_id":"r"}`).ID, sec)
				synctest.Wait()
				h.s.Watch("a")
				reads(h)
				time.Sleep(time.Minute)
				noRequest(t, c, "history")
				if got := reads(h); got != "" {
					t.Errorf("events %q", got)
				}
			})
		})
	}
	t.Run("kept for live", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c.Close()
			synctest.Wait()
			h.s.Watch("r")
			h.s.ReadRoom("r")
			synctest.Wait()
			h.s.Watch("a")
			synctest.Wait()
			c = srv.Accept()
			connect(t, c, listA, nil)
			time.Sleep(time.Second)
			noRequest(t, c, "history")
		})
	})
}

// C9, B6: an ask while a page load waits for the server sends nothing
// until that ends, then reads: also when the load's row went meanwhile
// (found by the code review).
func TestReadRoomAskDuringLoadWait(t *testing.T) {
	loading := func(t *testing.T, sec int) (*harness, *fakeserver.Conn, string) {
		_, h, c := readTo100(t, nil)
		h.s.LoadOlder("r", 0)
		id := c.Take("history", `{"room_id":"r","before":"89"}`).ID
		waitReply(c, id, sec)
		synctest.Wait()
		h.s.ReadRoom("r")
		noRequest(t, c, "history")
		return h, c, id
	}
	t.Run("short", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, c, id := loading(t, 3)
			time.Sleep(3 * time.Second)
			f := c.Take("history", `{"room_id":"r","before":"89"}`)
			if f.ID != id {
				t.Errorf("id %s, want %s", f.ID, id)
			}
			noRequest(t, c, "history")
			c.Reply(f.ID, page("80", "89", false, "100", "1", m("80", "80", "r")))
			c.Take("history", `{"room_id":"r","after":"101"}`)
		})
	})
	t.Run("long", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c, _ := loading(t, 30)
			if got := reads(h); got != "failed(history delayed by the server)[30s]" {
				t.Errorf("events %q", got)
			}
			time.Sleep(29 * time.Second)
			noRequest(t, c, "history")
			time.Sleep(time.Second)
			c.Take("history", `{"room_id":"r","after":"101"}`)
		})
	})
	t.Run("the row went", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, c, _ := loading(t, 3)
			c.Notify("room_update", `{"updated":[{"room_id":"r","log_id":"105","title":"R","latest_log_id":"100","history_log_id":"95"}]}`)
			time.Sleep(3 * time.Second)
			c.Take("history", `{"room_id":"r","after":"101"}`)
		})
	})
}

// B9: the wait of a page load is the room's: a join, a watch of another
// room and history that goes and comes back wait the rest of it, as with a
// read's (found by the code review).
func TestReadRoomLoadWaitKept(t *testing.T) {
	for _, sec := range []int{4, 30} {
		rest := time.Duration(sec-1) * time.Second
		loading := func(t *testing.T) (*harness, *fakeserver.Conn) {
			_, h, c := readTo100(t, nil)
			h.s.LoadOlder("r", 0)
			waitReply(c, c.Take("history", `{"room_id":"r","before":"89"}`).ID, sec)
			synctest.Wait()
			time.Sleep(time.Second)
			return h, c
		}
		due := func(t *testing.T, c *fakeserver.Conn, want string) {
			t.Helper()
			noRequest(t, c, "history")
			time.Sleep(rest - time.Millisecond)
			noRequest(t, c, "history")
			time.Sleep(time.Millisecond)
			c.Take("history", want)
		}
		t.Run(fmt.Sprintf("join %d s", sec), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, c := loading(t)
				joinR(c, "200")
				due(t, c, `{"room_id":"r","after":"101","before":"200"}`)
			})
		})
		t.Run(fmt.Sprintf("watch %d s", sec), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := loading(t)
				h.s.Watch("a")
				synctest.Wait()
				h.s.Watch("r")
				h.s.ReadRoom("r")
				due(t, c, `{"room_id":"r","after":"101"}`)
			})
		})
		t.Run(fmt.Sprintf("history goes %d s", sec), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, c := loading(t)
				c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
				c.SendServer(histServer)
				c.Reply(c.Take("room_list", "").ID, listA)
				due(t, c, `{"room_id":"r","after":"101"}`)
			})
		})
	}
	t.Run("a read's, history goes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.ReadRoom("r")
			waitReply(c, c.Take("history", `{"room_id":"r"}`).ID, 30)
			synctest.Wait()
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
			c.SendServer(histServer)
			c.Reply(c.Take("room_list", "").ID, listA)
			time.Sleep(29 * time.Second)
			noRequest(t, c, "history")
			time.Sleep(time.Second)
			c.Take("history", `{"room_id":"r","after":"101"}`)
		})
	})
}

// B8: a write for the room open to read does not wait for the read, or for
// one that failed: a join of it goes at once, as for any room not joined
// (found by the code review).
func TestReadRoomWritesGoAtOnce(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   func(c *fakeserver.Conn, id string)
	}{
		{"page in flight", func(*fakeserver.Conn, string) {}},
		{"short wait", func(c *fakeserver.Conn, id string) { waitReply(c, id, 4) }},
		{"long wait", func(c *fakeserver.Conn, id string) { waitReply(c, id, 30) }},
		{"failed", func(c *fakeserver.Conn, id string) { refuse(c, id, "no") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				h.s.ReadRoom("r")
				tc.in(c, c.Take("history", `{"room_id":"r"}`).ID)
				synctest.Wait()
				if _, err := h.s.JoinRoom("r"); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if _, ok := c.TryTake("room_join", `{"room_id":"r"}`); !ok {
					t.Error("the join waits")
				}
			})
		})
	}
	// A write that sets state checks what is held first: a failed read holds
	// it back no more than a room never read.
	failed := func(t *testing.T) (*harness, *fakeserver.Conn) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		refuse(c, c.Take("history", `{"room_id":"r"}`).ID, "no")
		synctest.Wait()
		return h, c
	}
	t.Run("an edit, failed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := failed(t)
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","edit"]}`)
			if _, err := h.s.EditMessage(baseOf(t, h, 100), "edited", nil); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if f, ok := c.TryTake("message", ""); !ok || !strings.Contains(string(f.Params), `"message_id":"100"`) {
				t.Errorf("the edit waits: %+v", h.outbox()[0].Failure)
			}
		})
	})
	t.Run("a reaction that holds, failed, reactions gone", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := failed(t)
			c.Notify("reactions", `{"message_id":"100","log_id":"103","room_id":"r","reactions":[{"from":{"user_id":"ada"},"emojis":["👍"]}]}`)
			synctest.Wait()
			if _, err := h.s.React(100, "r", []string{"👍"}, nil); err != nil {
				t.Fatal(err)
			}
			if got := h.outbox(); len(got) != 0 {
				t.Errorf("outbox %+v", got)
			}
		})
	})
}

// B10, B6, C17: a new user_id while a page load runs or waits: the room is
// read again after the list, then the load goes (found by the code
// review).
func TestReadRoomNewIDDuringLoad(t *testing.T) {
	for _, waits := range []bool{false, true} {
		t.Run(fmt.Sprintf("waits=%v", waits), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				h.s.LoadOlder("r", 0)
				late := c.Take("history", `{"room_id":"r","before":"89"}`)
				if waits {
					waitReply(c, late.ID, 3)
					synctest.Wait()
				}
				c.Notify("user", `{"old":{"user_id":"ada"},"new":{"user_id":"ada2"}}`)
				c.Reply(c.Take("room_list", "").ID, listA)
				hr := c.Take("history", `{"room_id":"r","after":"101"}`)
				if !waits {
					c.Reply(late.ID, page("80", "89", false, "100", "1", m("80", "80", "r")))
				}
				c.Reply(hr.ID, page("", "", false, "100", "1"))
				hr = c.Take("history", `{"room_id":"r","before":"89"}`)
				c.Reply(hr.ID, page("70", "89", false, "100", "1", m("70", "70", "r")))
				wantSegs(t, h, "r", "[1 100]")
				if got := held(h, "r"); got != "70 90 100" {
					t.Errorf("held %s", got)
				}
			})
		})
	}
}

// tooLarge fails the read of r at the least limit, and gives the next
// connection, before its server frame.
func tooLarge(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	connect(t, c, listA, nil)
	answerEmptyFor(t, c, "a", "100")
	onLoop(h, func(l *loop) { l.st.setLimit("r", MinPageLimit) })
	h.s.Watch("r")
	h.s.ReadRoom("r")
	c.Reply(c.Take("history", `{"room_id":"r","limit":10}`).ID, page("1", "1", false, "1", "1", big("1")))
	c.ExpectClosed()
	synctest.Wait()
	if got := reads(h); got != "reading failed("+TooLargeReason+")" {
		t.Fatalf("events %q", got)
	}
	return h, srv.Accept()
}

// B5, B15: an ask or Retry between connections, or before the list, tries
// a room that failed as too large once more (found by the code review).
func TestReadRoomTooLargeAskedOffline(t *testing.T) {
	for _, tc := range []struct {
		name string
		ask  func(h *harness)
		list bool // while the list is awaited
	}{
		{"ask", func(h *harness) { h.s.ReadRoom("r") }, false},
		{"retry", func(h *harness) { h.s.Retry("r") }, false},
		{"ask, listing", func(h *harness) { h.s.ReadRoom("r") }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := tooLarge(t)
				if !tc.list {
					tc.ask(h)
					synctest.Wait()
				}
				connect(t, c, listA, func() {
					if tc.list {
						tc.ask(h)
						synctest.Wait()
					}
				})
				c.Take("history", `{"room_id":"r","limit":10}`)
			})
		})
	}
}

// C22, B15: another account tries a room that failed as too large once
// more, on the same connection and on the next.
func TestReadRoomTooLargeOtherAccount(t *testing.T) {
	t.Run("live", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, c := tooLarge(t)
			connect(t, c, listA, nil)
			noRequest(t, c, "history")
			c.Notify("user", `{"you":{"user_id":"bo"}}`)
			c.Reply(c.Take("room_list", "").ID, listA)
			c.Take("history", `{"room_id":"r","limit":10}`)
		})
	})
	t.Run("on a reconnect", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, c := tooLarge(t)
			c.SendServer(histServer)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"bo"}}`)
			c.Reply(c.Take("room_list", "").ID, listA)
			c.Take("history", `{"room_id":"r","limit":10}`)
		})
	})
}

// B14: a floor that comes in updated while a read runs is applied however
// that read ends (found by the code review).
func TestReadRoomFloorDuringRead(t *testing.T) {
	floor := `{"updated":[{"room_id":"r","log_id":"300","title":"R","latest_log_id":"300","history_log_id":"200"}]}`
	discarded := func(t *testing.T, h *harness, want string) {
		t.Helper()
		if v := lastView(t, h, "r"); !hasRow(v, store.RowDiscarded) || held(h, "r") != want {
			t.Errorf("rows %v, held %q", kinds(v), held(h, "r"))
		}
	}
	for _, tc := range []struct {
		name string
		end  func(h *harness, c *fakeserver.Conn, id string)
	}{
		{"another room watched", func(h *harness, _ *fakeserver.Conn, _ string) { h.s.Watch("a") }},
		{"refused", func(_ *harness, c *fakeserver.Conn, id string) { refuse(c, id, "no") }},
		{"no answer", func(*harness, *fakeserver.Conn, string) { time.Sleep(ReadTimeout + time.Second) }},
		{"a long wait", func(_ *harness, c *fakeserver.Conn, id string) { waitReply(c, id, 30) }},
		{"history goes", func(_ *harness, c *fakeserver.Conn, _ string) {
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		}},
		{"offline, another room watched", func(h *harness, c *fakeserver.Conn, _ string) {
			c.Close()
			synctest.Wait()
			h.s.Watch("a")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				h.s.ReadRoom("r")
				hr := c.Take("history", `{"room_id":"r","after":"101"}`)
				c.Notify("room_update", floor)
				synctest.Wait()
				tc.end(h, c, hr.ID)
				synctest.Wait()
				discarded(t, h, "")
			})
		})
	}
	t.Run("a reply from before it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.ReadRoom("r")
			hr := c.Take("history", `{"room_id":"r","after":"101"}`)
			c.Notify("room_update", floor)
			synctest.Wait()
			c.Reply(hr.ID, page("110", "120", false, "120", "1", m("110", "110", "r")))
			hr = c.Take("history", `{"room_id":"r","limit":200}`)
			if s := string(hr.Params); strings.Contains(s, "after") {
				t.Errorf("params %s", s)
			}
			c.Reply(hr.ID, page("250", "300", false, "300", "200", m("250", "250", "r")))
			wantSegs(t, h, "r", "[200 300]")
			discarded(t, h, "250")
		})
	})
	// A server whose replies stay below the floor its record gave is not
	// asked without end.
	t.Run("replies stay below it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			h.s.ReadRoom("r")
			hr := c.Take("history", `{"room_id":"r","after":"101"}`)
			c.Notify("room_update", floor)
			synctest.Wait()
			c.Reply(hr.ID, page("", "", false, "120", "1"))
			c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, page("110", "120", false, "120", "1", m("110", "110", "r")))
			noRequest(t, c, "history")
			if got := reads(h); got != "reading up-to-date" {
				t.Errorf("events %q", got)
			}
			discarded(t, h, "")
		})
	})
}

// C16, B8: a thread read again by the session, after a leave or as another
// account, counts as opened: it recovers from its position when joined
// (found by the code review).
func TestReadRoomThreadReadAgainRecovers(t *testing.T) {
	thread := `{"room_id":"r","log_id":"1","parent_room_id":"a","title":"R","latest_log_id":"200","history_log_id":"1"}`
	for _, tc := range []struct {
		name  string
		again func(c *fakeserver.Conn)
	}{
		{"left", func(c *fakeserver.Conn) {
			c.Notify("room_update", `{"left":[{"room_id":"r","log_id":"100"}]}`)
		}},
		{"another account", func(c *fakeserver.Conn) {
			c.Notify("user", `{"you":{"user_id":"bo"}}`)
			c.Reply(c.Take("room_list", "").ID, listA)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				tc.again(c)
				c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, newest("90", "100", true, "90", "100"))
				synctest.Wait()
				h.s.Watch("a")
				synctest.Wait()
				c.Notify("room_update", `{"joined":[`+thread+`]}`)
				c.Take("history", `{"room_id":"r","after":"101","before":"200"}`)
			})
		})
	}
}

// B1, B9, N3, N96: a join whose record names another log, during a long
// wait: the room counts all it holds then, and rings once (found by the
// code review).
func TestN96_ReadRoomOtherLogAtJoinDuringWait(t *testing.T) {
	for _, open := range []bool{true, false} {
		t.Run(fmt.Sprintf("open=%v", open), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, nil)
				h.s.ReadRoom("r")
				waitReply(c, c.Take("history", `{"room_id":"r"}`).ID, 30)
				synctest.Wait()
				if !open {
					h.s.Watch("a")
					synctest.Wait()
				}
				joinR(c, "50")
				synctest.Wait()
				if got := held(h, "r"); got != "" {
					t.Errorf("held %q of the old log", got)
				}
				time.Sleep(29 * time.Second)
				noRequest(t, c, "history")
				time.Sleep(time.Second)
				hr := c.Take("history", `{"room_id":"r","before":"50"}`)
				c.Reply(hr.ID, page("40", "50", false, "50", "1", m("40", "40", "r"), m("50", "50", "r")))
				_, others := readOut(h)
				var u Unread
				for _, x := range eventsOf[Unread](others) {
					if x.RoomID == "r" {
						u = x
					}
				}
				if u.Count != 2 || len(eventsOf[Notify](others)) != 1 {
					t.Errorf("unread %+v, rings %+v", u, eventsOf[Notify](others))
				}
			})
		})
	}
}

// B1, N3: after a read found that the log started over, a cursor that comes
// between the join and its recovery's page is the new log's, and R starts
// at it (found by the code review).
func TestN96_ReadRoomCursorAfterRestartedLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history","activity"]}`)
		h.s.ReadRoom("r")
		c.Reply(c.Take("history", `{"room_id":"r","after":"101"}`).ID, page("", "", false, "50", "1"))
		c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, newest("40", "50", false, "40", "50"))
		synctest.Wait()
		joinR(c, "80")
		hr := c.Take("history", `{"room_id":"r","after":"51","before":"80"}`)
		c.Notify("activity", `{"room_id":"r","from":{"user_id":"ada"},"read_message_id":"70"}`)
		synctest.Wait()
		c.Reply(hr.ID, page("51", "80", false, "80", "1", m("60", "60", "r"), m("80", "80", "r")))
		_, others := readOut(h)
		var u Unread
		for _, x := range eventsOf[Unread](others) {
			if x.RoomID == "r" {
				u = x
			}
		}
		if u.R != 70 || u.Count != 1 {
			t.Errorf("unread %+v", u)
		}
	})
}

// B7, B11, §3.4: an ask that is not available leaves the room's deliveries
// as they were: they count and ring (found by the spec review).
func TestReadRoomUnavailableStillCounts(t *testing.T) {
	for _, name := range []string{"no rooms", "list refused"} {
		t.Run(name, func(t *testing.T) {
			count := func(ask bool) (n, rings int) {
				synctest.Test(t, func(t *testing.T) {
					srv := fakeserver.StartMem(t)
					h := start(t, srv, nil)
					c := srv.Accept()
					if name == "no rooms" {
						c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":[]}`)
						c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
					} else {
						c.SendServer(histServer)
						c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
						c.ReplyError(c.Take("room_list", "").ID, -32601, "no")
					}
					h.waitState(Live)
					h.s.Watch("r")
					if ask {
						h.s.ReadRoom("r")
						if got := reads(h); got != "unavailable" {
							t.Errorf("events %q", got)
						}
					}
					c.Notify("message", `{"message_id":"10","log_id":"10","room_id":"r","from":{"user_id":"u"},"body":{"text":"hi","mentions":["ada"]}}`)
					_, others := readOut(h)
					for _, x := range eventsOf[Unread](others) {
						n = x.Count
					}
					rings = len(eventsOf[Notify](others))
				})
				return n, rings
			}
			n, rings := count(false)
			if an, ar := count(true); an != n || ar != rings || rings != 1 {
				t.Errorf("with an ask %d unread, %d rings; without %d, %d", an, ar, n, rings)
			}
		})
	}
}

// B10, N39: an ask kept between connections for a room the previous account
// had joined keeps nothing of it for the next account (found by the spec
// review).
func TestReadRoomAskKeptOtherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"1","parent_room_id":"a","title":"R","latest_log_id":"10","history_log_id":"1"}]}`)
		c.Notify("message", m("11", "11", "r"))
		if got := held(h, "r"); got != "11" {
			t.Fatalf("held %q", got)
		}
		c.Close()
		synctest.Wait()
		h.s.Watch("r")
		h.s.ReadRoom("r")
		c = srv.Accept()
		c.SendServer(histServer)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"bo"}}`)
		c.Reply(c.Take("room_list", "").ID, `{"joined":[`+roomRec("a", "100", "1")+`],"not_joined":[{"room_id":"r","log_id":"1","parent_room_id":"a","title":"R"}]}`)
		hr := c.Take("history", `{"room_id":"r","limit":200}`)
		if s := string(hr.Params); strings.Contains(s, "after") || held(h, "r") != "" {
			t.Errorf("params %s, held %q", s, held(h, "r"))
		}
	})
}

// N165, B1, B8: a record this connection brought at or above the position
// shows that the joined record's head is stale, not another log: what was
// read stays, and the recovery reaches that record (found by the re-check).
func TestN165_ReadRoomStaleHeadAtJoin(t *testing.T) {
	for _, tc := range []struct {
		name string
		join func(c *fakeserver.Conn)
	}{
		{"the frame's own membership", func(c *fakeserver.Conn) {
			c.Notify("room_update", `{"joined":[`+roomRec("r", "80", "1")+`],"memberships":[{"room_id":"r","user_id":"ada","log_id":"150","member":true}]}`)
		}},
		{"a post before the join", func(c *fakeserver.Conn) {
			c.Notify("message", m("150", "150", "r"))
			joinR(c, "80")
		}},
	} {
		for _, open := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s open=%v", tc.name, open), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					_, h, c := readTo100(t, nil)
					if !open {
						h.s.Watch("a")
						synctest.Wait()
					}
					tc.join(c)
					c.Take("history", `{"room_id":"r","after":"101","before":"150"}`)
					_, others := readOut(h)
					if n := len(eventsOf[RoomRestarted](others)); n != 0 {
						t.Errorf("%d restarts", n)
					}
					wantSegs(t, h, "r", "[90 100]")
				})
			})
		}
	}
	// N3: a record of the log before a restart says nothing of the new one.
	t.Run("a post of the old log", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := readTo100(t, nil)
			c.Notify("message", m("150", "150", "r"))
			h.s.ReadRoom("r")
			c.Reply(c.Take("history", `{"room_id":"r","after":"101"}`).ID, page("", "", false, "50", "1"))
			c.Reply(c.Take("history", `{"room_id":"r","limit":200}`).ID, newest("40", "50", false, "40", "50"))
			joinR(c, "60")
			c.Take("history", `{"room_id":"r","after":"51","before":"60"}`)
		})
	})
}

// B7, B11, §3.4: once the server has no rooms, or refused the list, a room
// that was read counts, rings and is saved as any other room there, from
// the position on; with a list again it is only read, its messages kept
// (found by the second code review).
func TestReadRoomHeldCountsWithoutRooms(t *testing.T) {
	mention := func(id string) string {
		return `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"r","from":{"user_id":"u"},"body":{"text":"hi","mentions":["ada"]}}`
	}
	for _, tc := range []struct {
		name string
		lose func(srv *fakeserver.Server, h *harness, c *fakeserver.Conn) *fakeserver.Conn
	}{
		{"rooms go", func(_ *fakeserver.Server, _ *harness, c *fakeserver.Conn) *fakeserver.Conn {
			c.SendServer(histOnly)
			return c
		}},
		{"reconnect without rooms", func(srv *fakeserver.Server, _ *harness, c *fakeserver.Conn) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			c.SendServer(histOnly)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
			c.Reply(c.Take("history", "").ID, page("", "", false, "1", "1"))
			return c
		}},
		{"list refused", func(_ *fakeserver.Server, h *harness, c *fakeserver.Conn) *fakeserver.Conn {
			onLoop(h, func(l *loop) { _ = l.listAgain() })
			c.ReplyError(c.Take("room_list", "").ID, -32601, "no")
			return c
		}},
	} {
		for _, joined := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s joined=%v", tc.name, joined), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					srv, h, c := readTo100(t, func(cfg *Config) { cfg.Saved = &memSaved{} })
					h.s.Watch("a")
					synctest.Wait()
					c = tc.lose(srv, h, c)
					readOut(h)
					unread := func(others []Event) (u Unread) {
						for _, x := range eventsOf[Unread](others) {
							if x.RoomID == "r" {
								u = x
							}
						}
						return u
					}
					c.Notify("message", mention("110"))
					_, others := readOut(h)
					if u := unread(others); u.R != 100 || u.Count != 1 || u.Mentions != 1 || len(eventsOf[Notify](others)) != 1 {
						t.Errorf("unread %+v, rings %+v", u, eventsOf[Notify](others))
					}
					h.read("ada", "r", 110)
					synctest.Wait()
					onLoop(h, func(l *loop) {
						if r := l.st.savedRead("r"); r != 110 {
							t.Errorf("saved %d", r)
						}
					})
					// The rooms are listed again.
					list := listA
					if joined {
						list = listing(roomRec("a", "100", "1"), roomRec("r", "120", "1"))
					}
					c.SendServer(histOnly)
					c.SendServer(histServer)
					c.Reply(c.Take("room_list", "").ID, list)
					readOut(h)
					if got := held(h, "r"); got != "90 100 110" {
						t.Errorf("held %q", got)
					}
					if joined {
						hr := c.Take("history", `{"room_id":"r","after":"101","before":"120"}`)
						c.Reply(hr.ID, page("101", "120", false, "120", "1", m("110", "110", "r"), m("120", "120", "r")))
						_, others = readOut(h)
						if u := unread(others); u.R != 110 || u.Count != 1 {
							t.Errorf("unread after the join %+v", u)
						}
						return
					}
					c.Notify("message", mention("130"))
					_, others = readOut(h)
					if n := len(eventsOf[Unread](others)) + len(eventsOf[Notify](others)); n != 0 {
						t.Errorf("counted while only read: %+v", others)
					}
				})
			})
		}
	}
}

// §5.7, I3: at a change to another account the read's slot starts no
// recovery the previous account queued: none asks, and no position of its
// is saved for the new one (found by the second code review).
func TestReadRoomOtherAccountStartsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, func(cfg *Config) { cfg.Checkpoints = true })
		c.Notify("room_update", `{"updated":[`+roomRec("a", "120", "1")+`]}`)
		refuse(c, c.Take("history", `{"room_id":"a"}`).ID, "no")
		h.s.ReadRoom("r")
		c.Take("history", `{"room_id":"r"}`)
		for _, id := range []string{"b", "c", "d"} {
			c.Notify("room_update", `{"joined":[`+roomRec(id, "10", "1")+`]}`)
			c.Take("history", `{"room_id":"`+id+`"}`)
		}
		c.Notify("room_update", `{"updated":[`+roomRec("a", "100", "1")+`]}`)
		c.Notify("room_update", `{"joined":[`+roomRec("e", "10", "1")+`]}`)
		c.Notify("message", m("105", "105", "a"))
		noRequest(t, c, "history") // a and e wait for a slot
		readOut(h)
		c.Notify("user", `{"you":{"user_id":"bo"}}`)
		_, others := readOut(h)
		if cps := eventsOf[CheckpointMoved](others); len(cps) != 0 {
			t.Errorf("saved %+v", cps)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("tip of a %+v", tip)
		}
		noRequest(t, c, "history")
		c.Reply(c.Take("room_list", "").ID, listA)
		c.Take("history", `{"room_id":"r","limit":200}`)
	})
}

// B11: one frame that drops both capabilities is one change.
func TestReadRoomBothCapabilitiesGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":[]}`)
		if got := reads(h); got != "unavailable" {
			t.Errorf("events %q", got)
		}
	})
}

// B1: a room joined after a read, that got a live message before its first
// recovery, still starts R at the position: only a Read, a mark or the
// server's cursor moves it on, not that message's watermark.
func TestN96_ReadRoomLiveBeforeRecovery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limits store.Limits
		join   func(c *fakeserver.Conn)
		track  func(h *harness, c *fakeserver.Conn)
	}{
		{"past the room limit, opened later", store.Limits{Rooms: 1}, func(*fakeserver.Conn) {},
			func(h *harness, _ *fakeserver.Conn) { h.s.Watch("r") }},
		{"history gone, then back", store.Limits{}, func(c *fakeserver.Conn) {
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		}, func(_ *harness, c *fakeserver.Conn) {
			c.SendServer(histServer)
			c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "100", "1"), roomRec("r", "160", "1")))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := readTo100(t, func(cfg *Config) { cfg.Limits = tc.limits })
				h.s.Watch("")
				synctest.Wait()
				tc.join(c)
				joinR(c, "150")
				c.Notify("message", m("160", "160", "r"))
				synctest.Wait()
				tc.track(h, c)
				hr := c.Take("history", `{"room_id":"r","after":"101","before":"160"}`)
				c.Reply(hr.ID, page("101", "160", false, "160", "1", m("120", "120", "r"), m("140", "140", "r"), m("160", "160", "r")))
				_, others := readOut(h)
				var u Unread
				for _, x := range eventsOf[Unread](others) {
					if x.RoomID == "r" {
						u = x
					}
				}
				if u.R != 100 || u.Count != 3 {
					t.Errorf("unread %+v", u)
				}
			})
		})
	}
}

// B14: with the list refused, an updated record's floor and head still go
// as those of a room only read: the floor leaves the discarded row, and the
// head, which may be old (§4.2.3), names no other log at a join.
func TestReadRoomUpdatedWithListRefused(t *testing.T) {
	refused := func(t *testing.T) (*harness, *fakeserver.Conn) {
		_, h, c := readTo100(t, nil)
		onLoop(h, func(l *loop) { _ = l.listAgain() })
		c.ReplyError(c.Take("room_list", "").ID, -32601, "no")
		synctest.Wait()
		return h, c
	}
	t.Run("floor", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := refused(t)
			c.Notify("room_update", `{"updated":[`+roomRec("r", "300", "200")+`]}`)
			synctest.Wait()
			if v := lastView(t, h, "r"); !hasRow(v, store.RowDiscarded) || held(h, "r") != "" {
				t.Errorf("rows %v, held %q", kinds(v), held(h, "r"))
			}
		})
	})
	t.Run("head", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := refused(t)
			c.Notify("room_update", `{"updated":[`+roomRec("r", "50", "1")+`]}`)
			c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"2","title":"R"}]}`)
			if got := held(h, "r"); got != "90 100" {
				t.Errorf("held %q", got)
			}
		})
	})
}

// M3.10i B13: a completed read says whether it brought a message newer
// than any held when it began, which `nothing new` needs.
func TestReadRoomSaysNewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := asked(t, nil)
		done := func(reply string, params string, want bool) {
			t.Helper()
			hr := c.Take("history", params)
			c.Reply(hr.ID, reply)
			rs, _ := readOut(h)
			last := rs[len(rs)-1]
			if last.State != ReadUpToDate || last.Newer != want {
				t.Fatalf("got %+v, want up to date with Newer %v", last, want)
			}
		}
		done(newest("90", "100", true, "90", "100"), `{"room_id":"r"}`, true)
		h.s.ReadRoom("r")
		done(page("", "", false, "100", "1"), `{"room_id":"r","after":"101"}`, false)
		h.s.ReadRoom("r")
		done(page("110", "110", false, "110", "1", m("110", "110", "r")), `{"room_id":"r","after":"101"}`, true)
	})
}

// M3.10i B13, N3: a read that found another log says that it brought
// messages, though their ids are below those held before.
func TestReadRoomSaysNewerAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("", "", false, "5", "1"))
		hr = c.Take("history", `{"room_id":"r"}`)
		c.Reply(hr.ID, newest("4", "5", false, "4", "5"))
		rs, _ := readOut(h)
		if last := rs[len(rs)-1]; last.State != ReadUpToDate || !last.Newer {
			t.Errorf("got %+v, want up to date with Newer", last)
		}
	})
}

// N199 (M3.10i B13): a read that brought only a change of an older message
// (a new log_id, spec 4.4) reports no newer message.
func TestN199_ReadRoomEditIsNotNewer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		hr := c.Take("history", `{"room_id":"r","after":"101"}`)
		c.Reply(hr.ID, page("110", "110", false, "110", "1", m("90", "110", "r")))
		rs, _ := readOut(h)
		if last := rs[len(rs)-1]; last.State != ReadUpToDate || last.Newer {
			t.Errorf("got %+v, want up to date without Newer", last)
		}
	})
}
