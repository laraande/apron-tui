package client

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The asks for rooms no list has named (slice M3.10e, docs/briefs/M3.10e.md;
// spec 4.2.1, 4.2.3).

// askLive is a live session on a server with rooms and history, both rooms
// of the list recovered, and nothing asked.
func askLive(t *testing.T) (*harness, *fakeserver.Conn) {
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	namedLive(h, c, "u1", "Ada")
	collect(h)
	return h, c
}

// inBubble runs run as a subtest in a synctest bubble of its own.
func inBubble(t *testing.T, name string, run func(t *testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, run) })
}

// asksSent are the room_list asks sent so far, as request id and room, in
// order; each request is room_id alone.
func asksSent(t *testing.T, c *fakeserver.Conn) (ids, rooms []string) {
	t.Helper()
	synctest.Wait()
	for {
		f, ok := c.TryTake("room_list", "")
		if !ok {
			return ids, rooms
		}
		var p map[string]jsontext.Value
		unmarshalT(t, f.Params, &p)
		var room string
		if len(p) != 1 || proto.Unmarshal(p["room_id"], &room) != nil {
			t.Fatalf("an ask is room_id alone: %s", f.Raw)
		}
		ids, rooms = append(ids, f.ID), append(rooms, room)
	}
}

// ask hands the IDs over and returns what was sent for them.
func ask(t *testing.T, h *harness, c *fakeserver.Conn, want ...string) (ids, rooms []string) {
	t.Helper()
	h.s.AskRooms(want)
	return asksSent(t, c)
}

// ask1 hands over one ID and returns its request's id.
func ask1(t *testing.T, h *harness, c *fakeserver.Conn, room string) string {
	t.Helper()
	ids, rooms := ask(t, h, c, room)
	if !slices.Equal(rooms, []string{room}) {
		t.Fatalf("asked %q, want %q", rooms, room)
	}
	return ids[0]
}

// told are the RoomsNamed events so far.
func told(h *harness) []RoomsNamed { return eventsOf[RoomsNamed](collect(h)) }

func notJoinedRec(id, title string) string {
	return `{"room_id":"` + id + `","title":"` + title + `","private":true,"parent_room_id":"general","log_id":"5"}`
}

func answer(recs ...string) string { return `{"not_joined":[` + strings.Join(recs, ",") + `]}` }

func wantNamed(t *testing.T, got []RoomsNamed, teach bool, want ...NamedRoom) {
	t.Helper()
	if len(want) == 0 {
		if len(got) != 0 {
			t.Fatalf("told %+v", got)
		}
		return
	}
	if len(got) != 1 || got[0].Teach != teach || !slices.Equal(got[0].Rooms, want) {
		t.Fatalf("told %+v, want teach %v %+v", got, teach, want)
	}
}

func numbered(prefix string, n int) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprintf("%s%d", prefix, i))
	}
	return out
}

// C4 (B2, B9): at most 4 asks wait and 64 are sent, none twice.
func TestAskRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		want := numbered("r", 100)
		var all []string
		ids, rooms := ask(t, h, c, want...)
		for len(ids) > 0 {
			if len(ids) > askSlots {
				t.Fatalf("%d asks at once", len(ids))
			}
			all = append(all, rooms...)
			// Handed over again, and again: none is sent twice.
			h.s.AskRooms(want)
			for _, id := range ids {
				c.Reply(id, `{}`)
			}
			ids, rooms = asksSent(t, c)
		}
		if !slices.Equal(all, want[:askMax]) {
			t.Fatalf("%d asks: %q", len(all), all)
		}
		onLoop(h, func(l *loop) {
			if len(l.asks.waiting) != 0 || len(l.timers) != 0 {
				t.Errorf("%d wait, %d timers", len(l.asks.waiting), len(l.timers))
			}
		})
	})
}

// B2: an ID over 256 bytes, or no valid id, is not asked about.
func TestAskRoomsLongID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		long := strings.Repeat("i", MaxAskID)
		_, rooms := ask(t, h, c, long+"i", "a b", "", "general", long)
		if !slices.Equal(rooms, []string{long}) {
			t.Fatalf("asked %d rooms %.20q", len(rooms), rooms)
		}
	})
}

// C5 (B3): with 4 waiting, the next is of what is on screen when one ends,
// the topmost first; one scrolled away before it was sent is not asked about
// and does not count.
func TestAskRoomsNextFromTheScreen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		ids, _ := ask(t, h, c, "a", "b", "c", "d", "e")
		_, rooms := ask(t, h, c, "x", "y")
		if len(rooms) != 0 {
			t.Fatalf("sent %q with 4 waiting", rooms)
		}
		c.Reply(ids[0], `{}`)
		_, rooms = asksSent(t, c)
		if !slices.Equal(rooms, []string{"x"}) {
			t.Fatalf("next %q", rooms)
		}
		onLoop(h, func(l *loop) {
			if l.asks.count != 5 || l.asks.sent["e"] {
				t.Errorf("count %d, sent %v", l.asks.count, l.asks.sent)
			}
		})
	})
}

// C6 (B4): the connection's states.
func TestAskRoomsStates(t *testing.T) {
	const noHistory = `{"apron":11,"auth":["guest"],"capabilities":["rooms"],"title":"Fake"}`
	const noRooms = `{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`
	inBubble(t, "not before Live, and at Live", func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		h.s.AskRooms([]string{"r1"})
		c.SendServer(noHistory) // connecting, then signing in
		a := c.Expect("auth")
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Fatalf("asked %q before the list", rooms)
		}
		c.Reply(a.ID, `{"you":{"user_id":"u1"}}`)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Fatalf("asked %q while listing", rooms)
		}
		c.Reply(rl.ID, generalList)
		if _, rooms := asksSent(t, c); !slices.Equal(rooms, []string{"r1"}) {
			t.Fatalf("at Live asked %q", rooms)
		}
	})
	refused := func(t *testing.T, server, reply string) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(server)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"u1"}}`)
		if reply != "" {
			rl := c.Expect("room_list")
			c.ReplyError(rl.ID, proto.CodeUnsupported, reply)
		}
		h.waitState(Live)
		if _, rooms := ask(t, h, c, "r1"); len(rooms) != 0 {
			t.Fatalf("asked %q", rooms)
		}
	}
	inBubble(t, "the room list refused", func(t *testing.T) { refused(t, noHistory, "no list") })
	inBubble(t, "no rooms", func(t *testing.T) { refused(t, noRooms, "") })

	// Listing again on a live connection: none new until Live, those sent
	// wait and take their answers.
	relisting := func(t *testing.T, again func(c *fakeserver.Conn), answerList func(c *fakeserver.Conn, id string), then ...string) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signInUser(t, c, noHistory, "u1", generalList)
		h.waitState(Live)
		id := ask1(t, h, c, "r1")
		again(c)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		if _, rooms := ask(t, h, c, "r2"); len(rooms) != 0 {
			t.Fatalf("asked %q while listing again", rooms)
		}
		collect(h)
		c.Reply(id, answer(notJoinedRec("r1", "One")))
		wantNamed(t, told(h), true, NamedRoom{ID: "r1", Title: "One", Parent: "general", Private: true})
		answerList(c, rl.ID)
		// Back at Live: r2 goes out with a list only.
		if _, rooms := asksSent(t, c); !slices.Equal(rooms, then) {
			t.Errorf("after the list asked %q, want %q", rooms, then)
		}
		onLoop(h, func(l *loop) {
			if l.state != Live {
				t.Errorf("state %v", l.state)
			}
		})
	}
	listed := func(c *fakeserver.Conn, id string) { c.Reply(id, generalList) }
	causes := map[string]func(c *fakeserver.Conn){
		"another account": func(c *fakeserver.Conn) { c.Notify("user", `{"you":{"user_id":"bob"}}`) },
		"the same account renamed": func(c *fakeserver.Conn) {
			c.Notify("user", `{"old":{"user_id":"u1"},"new":{"user_id":"u2"},"you":{"user_id":"u2"}}`)
		},
		"a frame that adds history": func(c *fakeserver.Conn) { c.SendServer(guestServer) },
	}
	for name, again := range causes {
		inBubble(t, "listing again: "+name, func(t *testing.T) {
			if name == "another account" {
				// The asks that wait are the previous account's (B8): their
				// answers teach nothing.
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				signInUser(t, c, noHistory, "u1", generalList)
				h.waitState(Live)
				id := ask1(t, h, c, "r1")
				again(c)
				rl := c.Take("room_list", `{"filter":"joined"}`)
				collect(h)
				c.Reply(id, answer(notJoinedRec("r1", "One")))
				wantNamed(t, told(h), true)
				if _, rooms := ask(t, h, c, "r2"); len(rooms) != 0 {
					t.Fatalf("asked %q while listing again", rooms)
				}
				listed(c, rl.ID)
				if _, rooms := asksSent(t, c); !slices.Equal(rooms, []string{"r2"}) {
					t.Errorf("after the list asked %q", rooms)
				}
				return
			}
			relisting(t, again, listed, "r2")
		})
	}
	inBubble(t, "that list refused, back at Live without one", func(t *testing.T) {
		relisting(t, causes["a frame that adds history"], func(c *fakeserver.Conn, id string) {
			c.ReplyError(id, proto.CodeUnsupported, "no list")
		})
	})
	inBubble(t, "a lost connection asks again on the next", func(t *testing.T) {
		h, c := askLive(t)
		ask1(t, h, c, "r1")
		c.Close()
		h.waitState(Backoff)
		c2 := h.srv.Accept()
		signInUser(t, c2, guestServer, "u1", generalList)
		h.waitState(Live)
		if _, rooms := asksSent(t, c2); !slices.Equal(rooms, []string{"r1"}) {
			t.Fatalf("on the next connection %q", rooms)
		}
	})
}

// C7 (B5, B6): what an answer teaches, and that the next ID is asked about.
func TestAskRoomsAnswers(t *testing.T) {
	rec := notJoinedRec("r1", "One")
	one := NamedRoom{ID: "r1", Title: "One", Parent: "general", Private: true}
	cases := []struct {
		name  string
		reply func(c *fakeserver.Conn, id string)
		want  []NamedRoom
	}{
		{"not_joined", func(c *fakeserver.Conn, id string) { c.Reply(id, answer(rec)) }, []NamedRoom{one}},
		{"joined", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"joined":[`+rec+`]}`) }, nil},
		{"both", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"joined":[`+rec+`],"not_joined":[`+rec+`]}`) }, nil},
		{"neither", func(c *fakeserver.Conn, id string) { c.Reply(id, `{}`) }, nil},
		{"an error", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeInvalidParams, "Unknown room") }, nil},
		{"no result object", func(c *fakeserver.Conn, id string) { c.Reply(id, `[`+rec+`]`) }, nil},
		{"an array of the wrong type", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"not_joined":"r1"}`) }, nil},
		{"no answer", func(c *fakeserver.Conn, id string) { time.Sleep(NotJoinedTimeout + time.Second) }, nil},
		{"an answer after the wait", func(c *fakeserver.Conn, id string) {
			time.Sleep(NotJoinedTimeout + time.Second)
			c.Reply(id, answer(rec))
		}, nil},
	}
	for _, tc := range cases {
		inBubble(t, tc.name, func(t *testing.T) {
			h, c := askLive(t)
			id := ask1(t, h, c, "r1")
			tc.reply(c, id)
			events := collect(h)
			wantNamed(t, eventsOf[RoomsNamed](events), true, tc.want...)
			for _, e := range events {
				switch e := e.(type) {
				case Notice, Warning:
					t.Errorf("said %+v", e)
				}
			}
			if _, rooms := ask(t, h, c, "r1", "r2"); !slices.Equal(rooms, []string{"r2"}) {
				t.Errorf("then asked %q", rooms)
			}
		})
	}
}

// C8, N164 (B7): each stop sends no further ask on the connection, and does
// on the next; none ends it; the asks already sent take their answers.
func TestN164_AskStops(t *testing.T) {
	rec := notJoinedRec("r1", "One")
	cases := []struct {
		name  string
		stop  func(c *fakeserver.Conn, id string)
		stops bool
		learn bool
	}{
		{"retry_after to an ask", func(c *fakeserver.Conn, id string) {
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		}, true, false},
		{"retry_after without an id", func(c *fakeserver.Conn, _ string) {
			c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		}, true, false},
		{"unsupported", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeUnsupported, "no") }, true, false},
		{"denied", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeDenied, "no") }, true, false},
		{"another room beside the asked one", func(c *fakeserver.Conn, id string) {
			c.Reply(id, answer(rec, notJoinedRec("zz", "Other")))
		}, true, true},
		{"another room in joined", func(c *fakeserver.Conn, id string) {
			c.Reply(id, `{"joined":[{"room_id":"zz"}],"not_joined":[`+rec+`]}`)
		}, true, true},
		{"a record without a valid room_id", func(c *fakeserver.Conn, id string) {
			c.Reply(id, answer(`{"title":"x"}`, `{"room_id":""}`, `7`, rec))
		}, false, true},
		{"invalid_params", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeInvalidParams, "no") }, false, false},
	}
	for _, tc := range cases {
		inBubble(t, tc.name, func(t *testing.T) {
			h, c := askLive(t)
			ids, _ := ask(t, h, c, "r1", "r2", "r3", "r4", "r5")
			tc.stop(c, ids[0])
			got := told(h)
			if tc.learn {
				wantNamed(t, got, true, NamedRoom{ID: "r1", Title: "One", Parent: "general", Private: true})
			} else {
				wantNamed(t, got, true)
			}
			// The asks already sent take their answers.
			c.Reply(ids[1], answer(notJoinedRec("r2", "Two")))
			wantNamed(t, told(h), true, NamedRoom{ID: "r2", Title: "Two", Parent: "general", Private: true})
			c.Reply(ids[2], `{}`)
			_, rooms := asksSent(t, c)
			if (len(rooms) == 0) != tc.stops {
				t.Errorf("then asked %q", rooms)
			}
			onLoop(h, func(l *loop) {
				if l.state != Live {
					t.Errorf("state %v", l.state)
				}
			})
			c.Close()
			h.waitState(Backoff)
			c2 := h.srv.Accept()
			signInUser(t, c2, guestServer, "u1", generalList)
			h.waitState(Live)
			// What was handed over is asked about on the next one (B4).
			if _, rooms := asksSent(t, c2); !slices.Equal(rooms, []string{"r1", "r2", "r3", "r4"}) {
				t.Errorf("on the next connection %q", rooms)
			}
		})
	}
}

// C9 (B4, B8): another account, a frame without rooms, a lost connection and
// a sign-out drop the asks that wait; as another account an ID is asked about
// again and the 64 go on; rooms back goes on with the counts.
func TestAskRoomsDrop(t *testing.T) {
	rec := notJoinedRec("r1", "One")
	const noRooms = `{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`
	inBubble(t, "another account", func(t *testing.T) {
		h, c := askLive(t)
		id := ask1(t, h, c, "r1")
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		c.Reply(id, answer(rec))
		wantNamed(t, told(h), true)
		c.Reply(rl.ID, generalList)
		if _, rooms := asksSent(t, c); !slices.Equal(rooms, []string{"r1"}) {
			t.Fatalf("asked again %q", rooms)
		}
		onLoop(h, func(l *loop) {
			if l.asks.count != 2 {
				t.Errorf("count %d", l.asks.count)
			}
		})
	})
	inBubble(t, "a frame without rooms, and rooms back", func(t *testing.T) {
		h, c := askLive(t)
		id := ask1(t, h, c, "r1")
		c.SendServer(noRooms)
		synctest.Wait()
		c.Reply(id, answer(rec))
		wantNamed(t, told(h), true)
		c.SendServer(guestServer)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		c.Reply(rl.ID, generalList)
		if _, rooms := ask(t, h, c, "r1", "r2"); !slices.Equal(rooms, []string{"r2"}) {
			t.Fatalf("with rooms back %q", rooms)
		}
		onLoop(h, func(l *loop) {
			if l.asks.count != 2 {
				t.Errorf("count %d", l.asks.count)
			}
		})
	})
	inBubble(t, "lost", func(t *testing.T) {
		h, c := askLive(t)
		id := ask1(t, h, c, "r1")
		c.Close()
		h.waitState(Backoff)
		c2 := h.srv.Accept()
		signInUser(t, c2, guestServer, "u1", generalList)
		c2.Reply(id, answer(rec))
		h.waitState(Live)
		wantNamed(t, told(h), true)
	})
	inBubble(t, "signed out", func(t *testing.T) {
		h, c := askLive(t)
		id := ask1(t, h, c, "r1")
		c.Send(`{"error":{"code":-32001,"message":"go"}}`)
		synctest.Wait()
		c.Reply(id, answer(rec))
		for e := range h.events { // the session ends, and closes them
			if n, ok := e.(RoomsNamed); ok {
				t.Errorf("told %+v", n)
			}
		}
	})
}

// tooLargeEnd ends c with a frame over the read limit, the reply to id, and
// returns the next connection, signed in and Live with nothing recovering.
func tooLargeEnd(t *testing.T, h *harness, c *fakeserver.Conn, id string) *fakeserver.Conn {
	t.Helper()
	c.Reply(id, answer(notJoinedRec("r1", strings.Repeat("x", ReadLimit))))
	c.ExpectClosed()
	h.waitState(Backoff)
	c = h.srv.Accept()
	signInUser(t, c, guestServer, "u1", generalList)
	h.waitState(Live)
	return c
}

// C6, N164 (B4; the user, 2026-12-23): after one frame over the read limit
// that may have been an ask's answer the next connection asks again; after a
// second in a row, with no ask answered in between, the session asks no more,
// or each next connection would be closed the same way.
func TestN164_AskAnswerTooLarge(t *testing.T) {
	const noRooms = `{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`
	pass := func(*testing.T, *harness, *fakeserver.Conn, string) {}
	lateReply := func(reply func(c *fakeserver.Conn, id string)) func(*testing.T, *harness, *fakeserver.Conn, string) {
		return func(t *testing.T, h *harness, c *fakeserver.Conn, id string) {
			time.Sleep(NotJoinedTimeout + time.Second)
			reply(c, id)
			wantNamed(t, told(h), true) // B6: dropped
		}
	}
	ok := func(c *fakeserver.Conn, id string) { c.Reply(id, answer(notJoinedRec("r1", "One"))) }
	refused := func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeInvalidParams, "no") }
	for _, tc := range []struct {
		name string
		// then runs on each connection between the ask and the frame that
		// ends it.
		then  func(t *testing.T, h *harness, c *fakeserver.Conn, id string)
		stops bool
	}{
		{"an ask waits", pass, true},
		{"an ask's wait was over", func(*testing.T, *harness, *fakeserver.Conn, string) {
			time.Sleep(NotJoinedTimeout + time.Second)
		}, true},
		{"an ask dropped by another account", func(t *testing.T, h *harness, c *fakeserver.Conn, _ string) {
			h.s.AskRooms(nil)
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			c.Take("room_list", `{"filter":"joined"}`)
		}, true},
		{"an ask dropped by a frame without rooms", func(t *testing.T, h *harness, c *fakeserver.Conn, _ string) {
			c.SendServer(noRooms)
			synctest.Wait()
		}, true},
		{"the ask was answered", func(t *testing.T, h *harness, c *fakeserver.Conn, id string) {
			ok(c, id)
			told(h)
		}, false},
		{"the ask was refused", func(t *testing.T, h *harness, c *fakeserver.Conn, id string) {
			refused(c, id)
			synctest.Wait()
		}, false},
		{"the late answer came", lateReply(ok), false},
		{"the late error came", lateReply(refused), false},
	} {
		inBubble(t, tc.name, func(t *testing.T) {
			h, c := askLive(t)
			for n := range 3 {
				ids, rooms := ask(t, h, c, "r1")
				if want := n < 2 || !tc.stops; (len(rooms) == 1) != want {
					t.Fatalf("after %d such ends asked %q", n, rooms)
				}
				if len(ids) == 0 {
					return
				}
				tc.then(t, h, c, ids[0])
				c = tooLargeEnd(t, h, c, "other")
			}
		})
	}
	inBubble(t, "an ask answered in between starts the count again", func(t *testing.T) {
		h, c := askLive(t)
		c = tooLargeEnd(t, h, c, ask1(t, h, c, "r1"))
		refused(c, asksOne(t, c, "r1"))
		c = tooLargeEnd(t, h, c, ask1(t, h, c, "r2"))
		c = tooLargeEnd(t, h, c, asksOne(t, c, "r2"))
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Errorf("after two in a row asked %q", rooms)
		}
	})
	inBubble(t, "an end of another kind, or with no ask, is not between", func(t *testing.T) {
		h, c := askLive(t)
		c = tooLargeEnd(t, h, c, ask1(t, h, c, "r1"))
		asksOne(t, c, "r1")
		c.Close()
		h.waitState(Backoff)
		h.s.AskRooms(nil)
		c = h.srv.Accept()
		signInUser(t, c, guestServer, "u1", generalList)
		h.waitState(Live)
		c = tooLargeEnd(t, h, c, "other")
		c = tooLargeEnd(t, h, c, ask1(t, h, c, "r1"))
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Errorf("after two in a row asked %q", rooms)
		}
	})
	// N13: a room's page is the likelier cause, and is asked for in smaller
	// parts from then on.
	inBubble(t, "one large history page", func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		h.s.AskRooms([]string{"r1"})
		signInUser(t, c, guestServer, "u1", generalList)
		h.waitState(Live)
		asksOne(t, c, "r1")
		hr := c.Take("history", "")
		c = tooLargeEnd(t, h, c, hr.ID)
		c.Reply(asksOne(t, c, "r1"), answer(notJoinedRec("r1", "One")))
		wantNamed(t, told(h), true, NamedRoom{ID: "r1", Title: "One", Parent: "general", Private: true})
	})
}

// asksOne is the id of the one ask sent so far, which is for room.
func asksOne(t *testing.T, c *fakeserver.Conn, room string) string {
	t.Helper()
	ids, rooms := asksSent(t, c)
	if !slices.Equal(rooms, []string{room}) {
		t.Fatalf("asked %q, want %q", rooms, room)
	}
	return ids[0]
}

// B9 (found by the code review): a post that is ready when the asks are
// handed over goes out before them.
func TestAskRoomsAfterAWaitingPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		// The post is in the outbox and its poke not taken yet.
		e := &entry{post: Post{RoomID: "general", Text: "hi", Format: "plain"}, reqID: proto.NewRequestID()}
		e.params = paramsOf(e.post)
		ob := &h.s.ob
		ob.mu.Lock()
		ob.seq++
		e.key, e.user = ob.seq, ob.user
		ob.entries, ob.dirty = append(ob.entries, e), true
		ob.mu.Unlock()
		h.s.AskRooms([]string{"r1"})
		synctest.Wait()
		if _, ok := c.TryTake("message", ""); !ok {
			t.Fatal("asked with a post left waiting")
		}
		if _, rooms := asksSent(t, c); !slices.Equal(rooms, []string{"r1"}) {
			t.Errorf("asked %q", rooms)
		}
	})
}

// C10 (B5): a room joined while its ask waits, with a row or without one, is
// not known from the answer.
func TestAskRoomsJoinedMeanwhile(t *testing.T) {
	for name, joined := range map[string]func(l *loop){
		"with a row":    func(l *loop) {},
		"without a row": func(l *loop) { delete(l.st.side.rows, "r1") },
		"dropped by the store past the room limit": func(l *loop) {
			delete(l.st.side.rows, "r1")
			l.store.ApplyRoomUpdate(proto.RoomUpdate{Left: []jsontext.Value{jsontext.Value(`{"room_id":"r1"}`)}})
			l.st.side.drop("r1")
		},
	} {
		inBubble(t, name, func(t *testing.T) {
			h, c := askLive(t)
			id := ask1(t, h, c, "r1")
			c.Notify("room_update", `{"joined":[{"room_id":"r1","log_id":"200","latest_log_id":"200","history_log_id":"1"}]}`)
			synctest.Wait()
			onLoop(h, joined)
			c.Reply(id, answer(notJoinedRec("r1", "One")))
			wantNamed(t, told(h), true)
		})
	}
}

// B5 (found by the second code review): past what the sidebar can note, a
// room may only be guessed to be joined with no row; the answer's word that
// it is not joined counts.
func TestAskRoomsDroppedMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		onLoop(h, func(l *loop) { l.st.side.droppedMore = true })
		id := ask1(t, h, c, "r1")
		c.Reply(id, answer(notJoinedRec("r1", "One")))
		wantNamed(t, told(h), true, NamedRoom{ID: "r1", Title: "One", Parent: "general", Private: true})
	})
}

// C11 (B9): with asks waiting, a post and the lists of /join and Ctrl+K go
// out and are answered as without them, and an ask changes no room.
func TestAskRoomsBesideListsAndPosts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		ids, _ := ask(t, h, c, "a", "b", "c", "d", "e")
		key := send(t, h, "general", "hi")
		c.Reply(c.Take("message", "").ID, `{"message_id":"300"}`)
		evs := collect(h)
		if n := eventsOf[OutboxChanged](evs); len(n) == 0 || len(n[len(n)-1].Entries) != 0 ||
			!slices.ContainsFunc(n, func(e OutboxChanged) bool {
				return slices.ContainsFunc(e.Confirmed, func(d Confirmed) bool { return d.Key == key && d.MessageID == "300" })
			}) {
			t.Errorf("the post's result %+v", n)
		}
		if !h.s.AskNotJoined() || !h.s.AskThreads("general") {
			t.Fatal("not queued")
		}
		synctest.Wait()
		nj := c.Take("room_list", `{"filter":"not_joined"}`)
		th := c.Take("room_list", `{"parent_room_id":"general"}`)
		c.Reply(nj.ID, answer(notJoinedRec("n1", "N")))
		c.Reply(th.ID, threadsAnswer("general", "t1"))
		evs = collect(h)
		if n := eventsOf[NotJoined](evs); len(n) == 0 || !slices.Equal(njIDs(n[len(n)-1]), []string{"n1"}) {
			t.Errorf("list %+v", n)
		}
		if n := eventsOf[RoomThreads](evs); len(n) == 0 || !slices.Equal(njIDs(n[len(n)-1].List), []string{"t1"}) {
			t.Errorf("threads %+v", n)
		}
		for _, id := range ids {
			c.Reply(id, answer(notJoinedRec("a", "A")))
		}
		evs = collect(h)
		if rl, u := eventsOf[RoomList](evs), eventsOf[Unread](evs); len(rl) != 0 || len(u) != 0 {
			t.Errorf("an ask changed %+v %+v", rl, u)
		}
		onLoop(h, func(l *loop) {
			if _, ok := l.store.Room("a"); ok {
				t.Error("the reply was applied to the store")
			}
		})
	})
}

// C14 (B12): a room of updated that is outside the sidebar is told; one in
// it, one left in the same frame and one with an invalid log_id are not.
func TestRoomsRenamed(t *testing.T) {
	rec := func(id, title, extra string) string {
		return `{"room_id":"` + id + `","title":"` + title + `"` + extra + `}`
	}
	synctest.Test(t, func(t *testing.T) {
		h, c := askLive(t)
		upd := func(updated, left string) []RoomsNamed {
			c.Notify("room_update", `{"updated":[`+updated+`],"left":[`+left+`]}`)
			return told(h)
		}
		wantNamed(t, upd(rec("t1", "New", `,"parent_room_id":"general","log_id":"300"`), ""), false,
			NamedRoom{ID: "t1", Title: "New", Parent: "general"})
		// An older record does not undo it, as for a room in the sidebar.
		wantNamed(t, upd(rec("t1", "Old", `,"log_id":"200"`), ""), false, NamedRoom{ID: "t1", Title: "New", Parent: "general"})
		// Refused by the store: nothing, held or not.
		wantNamed(t, upd(rec("t1", "Bad", `,"log_id":"x"`), ""), false)
		wantNamed(t, upd(rec("t2", "Bad", `,"log_id":""`), ""), false)
		wantNamed(t, upd(rec("general", "Sidebar", `,"log_id":"300"`), ""), false)
		wantNamed(t, upd(rec("t3", "Left", `,"log_id":"300"`), `{"room_id":"t3"}`), false)
		wantNamed(t, upd(rec("t4", "", `,"log_id":"300"`), ""), false, NamedRoom{ID: "t4"})
		// A room joined without a row (the room limit) is told too.
		c.Notify("room_update", `{"joined":[{"room_id":"t5","log_id":"300","latest_log_id":"300","history_log_id":"1"}]}`)
		synctest.Wait()
		onLoop(h, func(l *loop) { delete(l.st.side.rows, "t5") })
		collect(h)
		wantNamed(t, upd(rec("t5", "Rowless", `,"log_id":"400"`), ""), false, NamedRoom{ID: "t5", Title: "Rowless"})
	})
}

// C15, N197 (B13; spec 2.3; the user, 2026-12-23): an ask's answer with an
// older record than the one an updated brought teaches the newer one.
func TestN197_AskAnswerOlder(t *testing.T) {
	rec := func(title, log string) string {
		return `{"room_id":"t1","title":"` + title + `","parent_room_id":"general"` + log + `}`
	}
	held := NamedRoom{ID: "t1", Title: "Updated", Parent: "general"}
	own := NamedRoom{ID: "t1", Title: "Answer", Parent: "general"}
	for _, tc := range []struct {
		name, updated, answer string
		evicted               bool
		want                  []NamedRoom
	}{
		{"older", `,"log_id":"300"`, `,"log_id":"200"`, false, []NamedRoom{held}},
		{"newer", `,"log_id":"300"`, `,"log_id":"400"`, false, []NamedRoom{own}},
		{"without a log_id", `,"log_id":"300"`, ``, false, []NamedRoom{own}},
		{"null log_id", `,"log_id":"300"`, `,"log_id":null`, false, []NamedRoom{own}},
		{"the held record without a log_id", ``, `,"log_id":"200"`, false, []NamedRoom{own}},
		{"invalid log_id", `,"log_id":"300"`, `,"log_id":"x"`, false, nil},
		{"empty log_id", `,"log_id":"300"`, `,"log_id":""`, false, nil},
		{"log_id of another type", `,"log_id":"300"`, `,"log_id":200`, false, nil},
		{"older than a record the store let go", `,"log_id":"300"`, `,"log_id":"200"`, true, nil},
		{"newer than a record the store let go", `,"log_id":"300"`, `,"log_id":"400"`, true, []NamedRoom{own}},
		{"the same as a record the store let go", `,"log_id":"300"`, `,"log_id":"300"`, true, []NamedRoom{own}},
	} {
		inBubble(t, tc.name, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, func(c *Config) { c.Limits.RecordBytes = 100_000 })
			c := srv.Accept()
			namedLive(h, c, "u1", "Ada")
			collect(h)
			id := ask1(t, h, c, "t1")
			pad := `,"description":"` + strings.Repeat("d", 12_000) + `"`
			c.Notify("room_update", `{"updated":[`+rec("Updated", tc.updated+pad)+`]}`)
			wantNamed(t, told(h), false, held)
			if tc.evicted {
				// Its message keeps the room, and a large one elsewhere takes
				// the store past its limit, which costs t1 its record.
				c.Notify("message", m("301", "301", "t1"))
				c.Notify("message", `{"message_id":"302","log_id":"302","room_id":"general","from":{"user_id":"u"},"body":{"text":"`+strings.Repeat("x", 40_000)+`"}}`)
				synctest.Wait()
				onLoop(h, func(l *loop) {
					if ri, ok := l.store.Room("t1"); !ok || ri.Record != nil || ri.Log != 300 {
						t.Errorf("held %v %+v", ok, ri)
					}
				})
			}
			c.Reply(id, answer(rec("Answer", tc.answer)))
			wantNamed(t, told(h), true, tc.want...)
		})
	}
}

// C20 (B5): an ask's answer of any shape: no panic, and at most the asked
// room is told.
func FuzzAskRooms(f *testing.F) {
	f.Add(`{"not_joined":[{"room_id":"r1","title":"t"}]}`)
	f.Add(`{"not_joined":[{"room_id":"r1"},{"room_id":"zz"}],"joined":[{"room_id":"r1"}]}`)
	f.Add(`{"not_joined":[null,7,{"room_id":1},{"room_id":"r1","title":5,"private":"x","parent_room_id":[]}]}`)
	f.Add(`[]`)
	f.Add(`{"not_joined":{}}`)
	f.Fuzz(func(t *testing.T, res string) {
		if !jsontext.Value(res).IsValid() {
			return
		}
		var got []RoomsNamed
		l := &loop{s: &Session{}, st: &sessionState{}}
		l.st.side.rows = map[string]*RoomRow{}
		ev := make(chan Event, 4)
		l.s.events, l.ctx = ev, t.Context()
		l.store = store.New(store.Config{})
		l.askAnswer("r1", jsontext.Value(res))
		close(ev)
		for e := range ev {
			got = append(got, e.(RoomsNamed))
		}
		if len(got) > 1 || len(got) == 1 && (len(got[0].Rooms) != 1 || got[0].Rooms[0].ID != "r1") {
			t.Fatalf("%q told %+v", res, got)
		}
	})
}
