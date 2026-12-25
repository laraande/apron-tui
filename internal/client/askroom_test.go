package client

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The ask of the UI's Enter about one room (slice M3.10j2,
// docs/briefs/M3.10j2.md; spec 4.2.1).

// askOne asks about room as number n and returns the request's id.
func askOne(t *testing.T, h *harness, c *fakeserver.Conn, room string, n uint64) string {
	t.Helper()
	if !h.s.AskRoom(room, n) {
		t.Fatal("not queued")
	}
	ids, rooms := asksSent(t, c)
	if !slices.Equal(rooms, []string{room}) {
		t.Fatalf("asked %q, want %q", rooms, room)
	}
	return ids[0]
}

// outcomes are the RoomAsked events so far.
func outcomes(h *harness) []RoomAsked { return eventsOf[RoomAsked](collect(h)) }

func oneOutcome(t *testing.T, got []RoomAsked, n uint64, want AskOutcome) RoomAsked {
	t.Helper()
	if len(got) != 1 || got[0].Ask != n || got[0].Outcome != want {
		t.Fatalf("outcomes %+v, want number %d outcome %d", got, n, want)
	}
	return got[0]
}

// C1, C2, C9 (B2, B8, B10): each way an ask ends, the room told before it.
func TestAskRoomOutcomes(t *testing.T) {
	rec := notJoinedRec("r1", "One")
	for _, tc := range []struct {
		name  string
		reply string // the result
		want  AskOutcome
		told  bool
	}{
		{"not joined", answer(rec), AskKnown, true},
		{"not joined beside another", answer(notJoinedRec("zz", "Other"), rec), AskKnown, true},
		{"joined", `{"joined":[` + rec + `]}`, AskJoined, false},
		{"joined and not", `{"joined":[` + rec + `],"not_joined":[` + rec + `]}`, AskJoined, false},
		{"lacking", `{}`, AskNotListed, false},
		{"another room only", answer(notJoinedRec("zz", "Other")), AskNotListed, false},
		{"no object", `[` + rec + `]`, AskUnreadable, false},
		{"a list of the wrong type", `{"not_joined":"r1"}`, AskUnreadable, false},
		{"a record with a bad log_id", answer(`{"room_id":"r1","log_id":"x"}`), AskUnreadable, false},
	} {
		inBubble(t, tc.name, func(t *testing.T) {
			h, c := askLive(t)
			id := askOne(t, h, c, "r1", 7)
			c.Reply(id, tc.reply)
			evs := collect(h)
			oneOutcome(t, eventsOf[RoomAsked](evs), 7, tc.want)
			named := eventsOf[RoomsNamed](evs)
			if (len(named) == 1) != tc.told {
				t.Errorf("told %+v", named)
			}
			var order []string
			for _, e := range evs {
				switch e.(type) {
				case RoomsNamed:
					order = append(order, "named")
				case RoomAsked:
					order = append(order, "asked")
				}
			}
			if tc.told && !slices.Equal(order, []string{"named", "asked"}) {
				t.Errorf("order %q", order)
			}
		})
	}
	inBubble(t, "joined by the session with no row", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 1)
		onLoop(h, func(l *loop) { l.st.side.dropped = map[string]bool{"r1": true} })
		c.Reply(id, answer(rec))
		oneOutcome(t, outcomes(h), 1, AskJoined)
	})
	inBubble(t, "refused", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 2)
		c.ReplyError(id, proto.CodeInvalidParams, "Unknown room")
		got := oneOutcome(t, outcomes(h), 2, AskRefused)
		if got.Err == nil || got.Err.Message != "Unknown room" || got.RetryIn != 0 {
			t.Errorf("%+v", got)
		}
	})
	for data, want := range map[string]time.Duration{
		`{"retry_after":30}`: 30 * time.Second, `{}`: MinRetryAfter, `{"retry_after":-1}`: MinRetryAfter,
		`{"retry_after":1e9}`: MaxRetryAfter,
	} {
		inBubble(t, "retry_after "+data, func(t *testing.T) {
			h, c := askLive(t)
			id := askOne(t, h, c, "r1", 2)
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"slow","data":` + data + `}}`)
			if got := oneOutcome(t, outcomes(h), 2, AskRefused); got.RetryIn != want {
				t.Errorf("wait %v, want %v", got.RetryIn, want)
			}
		})
	}
	inBubble(t, "retry_after without an id", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 3)
		c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		if got := outcomes(h); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
		c.Reply(id, answer(rec))
		oneOutcome(t, outcomes(h), 3, AskKnown)
	})
	inBubble(t, "no reply, then a late one", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 4)
		time.Sleep(NotJoinedTimeout + time.Second)
		oneOutcome(t, outcomes(h), 4, AskNoAnswer)
		c.Reply(id, answer(rec))
		evs := collect(h)
		if len(eventsOf[RoomAsked](evs)) != 0 || len(eventsOf[RoomsNamed](evs)) != 0 {
			t.Errorf("a late reply said %+v", evs)
		}
	})
}

// C9 (B5): Enter asks past what stops the automatic asks, is not counted
// among their 64, and asks nothing of an ID over 4096 bytes.
func TestAskRoomPast(t *testing.T) {
	inBubble(t, "a failed ask, 256 bytes", func(t *testing.T) {
		h, c := askLive(t)
		id := ask1(t, h, c, "r1")
		c.ReplyError(id, proto.CodeInvalidParams, "no")
		askOne(t, h, c, "r1", 1)
		askOne(t, h, c, strings.Repeat("i", MaxAskID+1), 2)
		askOne(t, h, c, strings.Repeat("i", MaxRoomAskID), 3)
		h.s.AskRoom(strings.Repeat("i", MaxRoomAskID+1), 4)
		h.s.AskRoom("a b", 5)
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Errorf("asked %d", len(rooms))
		}
		// An ID too long for the automatic asks is not marked for them, so
		// what a connection keeps of an Enter ask is at most MaxAskID bytes.
		onLoop(h, func(l *loop) {
			if len(l.asks.sent) != 1 || !l.asks.sent["r1"] {
				t.Errorf("%d IDs marked", len(l.asks.sent))
			}
			if l.asks.count != 1 {
				t.Errorf("count %d", l.asks.count)
			}
		})
	})
	inBubble(t, "an automatic ask fails, then the answer", func(t *testing.T) {
		h, c := askLive(t)
		auto := ask1(t, h, c, "r1")
		id := askOne(t, h, c, "r1", 1)
		c.ReplyError(auto, proto.CodeInvalidParams, "no")
		if evs := collect(h); len(eventsOf[RoomAsked](evs)) != 0 || len(eventsOf[RoomsNamed](evs)) != 0 {
			t.Fatalf("the automatic ask's failure said %+v", evs)
		}
		c.Reply(id, answer(notJoinedRec("r1", "One")))
		evs := collect(h)
		oneOutcome(t, eventsOf[RoomAsked](evs), 1, AskKnown)
		if len(eventsOf[RoomsNamed](evs)) != 1 {
			t.Errorf("told %+v", eventsOf[RoomsNamed](evs))
		}
	})
	inBubble(t, "stopped and past 64", func(t *testing.T) {
		h, c := askLive(t)
		onLoop(h, func(l *loop) { l.asks.stopped, l.asks.count = true, askMax })
		askOne(t, h, c, "r1", 1)
		onLoop(h, func(l *loop) {
			if l.asks.count != askMax {
				t.Errorf("count %d", l.asks.count)
			}
		})
	})
}

// C10 (B6): one request at a time; the same room waits for it, another drops
// it.
func TestAskRoomOne(t *testing.T) {
	inBubble(t, "1000 rooms", func(t *testing.T) {
		h, c := askLive(t)
		var first, last string
		for i := range 1000 {
			last = askOne(t, h, c, "r"+strconv.Itoa(i), uint64(i))
			if i == 0 {
				first = last
			}
		}
		onLoop(h, func(l *loop) {
			if l.asks.user == nil || l.asks.user.req != last || len(l.timers) != 1 || len(l.asks.late) != 0 || len(l.asks.waiting) != 0 {
				t.Errorf("user %+v, %d timers, %d late", l.asks.user, len(l.timers), len(l.asks.late))
			}
		})
		c.Send(`{"id":"` + first + `","error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		if got := collect(h); len(eventsOf[RoomAsked](got)) != 0 {
			t.Errorf("a dropped ask said %+v", got)
		}
		c.Reply(last, answer(notJoinedRec("r999", "Last")))
		oneOutcome(t, outcomes(h), 999, AskKnown)
	})
	inBubble(t, "a dropped ask's answer teaches nothing", func(t *testing.T) {
		h, c := askLive(t)
		a := askOne(t, h, c, "a", 1)
		b := askOne(t, h, c, "b", 2)
		c.Reply(a, answer(notJoinedRec("a", "A")))
		if evs := collect(h); len(eventsOf[RoomAsked](evs)) != 0 || len(eventsOf[RoomsNamed](evs)) != 0 {
			t.Fatalf("a dropped ask said %+v", evs)
		}
		c.Reply(b, answer(notJoinedRec("b", "B")))
		evs := collect(h)
		oneOutcome(t, eventsOf[RoomAsked](evs), 2, AskKnown)
		if named := eventsOf[RoomsNamed](evs); len(named) != 1 || named[0].Rooms[0].ID != "b" {
			t.Errorf("told %+v", named)
		}
	})
	inBubble(t, "the same room again, 30 s from the latest", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 1)
		time.Sleep(NotJoinedTimeout - time.Second)
		h.s.AskRoom("r1", 2)
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Fatalf("asked %q again", rooms)
		}
		time.Sleep(NotJoinedTimeout - time.Second)
		if got := outcomes(h); len(got) != 0 {
			t.Fatalf("timed out early %+v", got)
		}
		c.Reply(id, answer(notJoinedRec("r1", "One")))
		oneOutcome(t, outcomes(h), 2, AskKnown)
	})
	inBubble(t, "after an outcome, a new request", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 1)
		c.ReplyError(id, proto.CodeInvalidParams, "no")
		oneOutcome(t, outcomes(h), 1, AskRefused) // read before the next ask
		askOne(t, h, c, "r1", 2)
	})
}

// C5 (B6, B9): sent once the rooms are loaded, and dropped with the session's
// part.
func TestAskRoomSessionChanges(t *testing.T) {
	const noRooms = `{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`
	rec := notJoinedRec("r1", "One")
	inBubble(t, "while the rooms load again", func(t *testing.T) {
		h, c := askLive(t)
		c.SendServer(guestServer)
		c.Notify("user", `{"you":{"user_id":"bob"}}`)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		h.s.AskRoom("r1", 1)
		if _, rooms := asksSent(t, c); len(rooms) != 0 {
			t.Fatalf("asked %q while listing", rooms)
		}
		c.Reply(rl.ID, generalList)
		if _, rooms := asksSent(t, c); !slices.Equal(rooms, []string{"r1"}) {
			t.Fatalf("at Live asked %q", rooms)
		}
	})
	for name, change := range map[string]func(c *fakeserver.Conn){
		"another account": func(c *fakeserver.Conn) { c.Notify("user", `{"you":{"user_id":"bob"}}`) },
		"no rooms":        func(c *fakeserver.Conn) { c.SendServer(noRooms) },
	} {
		inBubble(t, name, func(t *testing.T) {
			h, c := askLive(t)
			id := askOne(t, h, c, "r1", 1)
			change(c)
			synctest.Wait()
			collect(h)
			c.Reply(id, answer(rec))
			evs := collect(h)
			if len(eventsOf[RoomAsked](evs)) != 0 || len(eventsOf[RoomsNamed](evs)) != 0 {
				t.Errorf("said %+v", evs)
			}
			onLoop(h, func(l *loop) {
				if l.asks.user != nil || len(l.timers) > 1 {
					t.Errorf("user %+v, %d timers", l.asks.user, len(l.timers))
				}
			})
		})
	}
	inBubble(t, "the same account renamed", func(t *testing.T) {
		h, c := askLive(t)
		id := askOne(t, h, c, "r1", 1)
		c.Notify("user", `{"old":{"user_id":"u1"},"new":{"user_id":"u2"},"you":{"user_id":"u2"}}`)
		rl := c.Take("room_list", `{"filter":"joined"}`)
		collect(h)
		c.Reply(id, answer(rec))
		oneOutcome(t, outcomes(h), 1, AskKnown)
		c.Reply(rl.ID, generalList)
	})
	// The state says that the ask ended (the UI's sessionwaits.go): no
	// outcome comes, at once or after its 30 s.
	inBubble(t, "the connection goes, a request pending", func(t *testing.T) {
		h, c := askLive(t)
		askOne(t, h, c, "r1", 1)
		c.Close()
		evs := collect(h)
		c2 := h.srv.Accept()
		signInUser(t, c2, guestServer, "u1", generalList)
		h.waitState(Live)
		if _, rooms := asksSent(t, c2); len(rooms) != 0 {
			t.Errorf("the next connection asked %q", rooms)
		}
		onLoop(h, func(l *loop) {
			if l.asks.user != nil {
				t.Errorf("user %+v", l.asks.user)
			}
		})
		if got := eventsOf[RoomAsked](append(evs, collect(h)...)); len(got) != 0 {
			t.Errorf("said %+v", got)
		}
	})
	inBubble(t, "signed out, a request pending", func(t *testing.T) {
		h, c := askLive(t)
		askOne(t, h, c, "r1", 1)
		c.Notify("user", `{"new":{},"old":{"user_id":"u1"}}`)
		var evs []Event
		for e := range h.events { // closed at the session's end
			evs = append(evs, e)
		}
		sc := eventsOf[StateChanged](evs)
		if len(sc) == 0 || sc[len(sc)-1].State != SignedOut {
			t.Errorf("states %+v", sc)
		}
		if got := eventsOf[RoomAsked](evs); len(got) != 0 {
			t.Errorf("said %+v", got)
		}
	})
	inBubble(t, "between connections", func(t *testing.T) {
		h, c := askLive(t)
		c.Close()
		h.waitState(Backoff)
		h.s.AskRoom("r1", 9)
		synctest.Wait()
		oneOutcome(t, outcomes(h), 9, AskLost)
	})
}

// C11, N164 (B12): the ask counts for the automatic asks, which its refusals
// and an answer naming another room stop.
func TestN164_EnterAsk(t *testing.T) {
	rec := notJoinedRec("r1", "One")
	for _, tc := range []struct {
		name  string
		reply func(c *fakeserver.Conn, id string)
		stops bool
	}{
		{"an answer", func(c *fakeserver.Conn, id string) { c.Reply(id, answer(rec)) }, false},
		{"invalid_params", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeInvalidParams, "no") }, false},
		{"retry_after", func(c *fakeserver.Conn, id string) {
			c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		}, true},
		{"unsupported", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeUnsupported, "no") }, true},
		{"denied", func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeDenied, "no") }, true},
		{"another room", func(c *fakeserver.Conn, id string) { c.Reply(id, answer(rec, notJoinedRec("zz", "Z"))) }, true},
	} {
		inBubble(t, tc.name, func(t *testing.T) {
			h, c := askLive(t)
			id := askOne(t, h, c, "r1", 1)
			// Sent: the automatic asks leave the ID alone.
			if _, rooms := ask(t, h, c, "r1"); len(rooms) != 0 {
				t.Fatalf("asked %q beside the ask", rooms)
			}
			tc.reply(c, id)
			if tc.name == "another room" {
				if got := eventsOf[RoomsNamed](collect(h)); len(got) != 1 {
					t.Errorf("the asked room beside others: %+v", got)
				}
			}
			collect(h)
			_, rooms := ask(t, h, c, "r1", "r2")
			if want := !tc.stops; slices.Equal(rooms, []string{"r2"}) != want {
				t.Errorf("then asked %q, stops %v", rooms, tc.stops)
			}
		})
	}
}

// N164 (B12): an Enter ask's reply does not count as one between two ends on
// a frame over the read limit, which are of the automatic asks: after the
// second such end none goes out.
func TestN164_EnterAskBetweenTooLarge(t *testing.T) {
	rec := notJoinedRec("r2", "Two")
	for name, reply := range map[string]func(c *fakeserver.Conn, id string){
		"answered": func(c *fakeserver.Conn, id string) { c.Reply(id, answer(rec)) },
		"refused":  func(c *fakeserver.Conn, id string) { c.ReplyError(id, proto.CodeInvalidParams, "no") },
	} {
		inBubble(t, name, func(t *testing.T) {
			h, c := askLive(t)
			c = tooLargeEnd(t, h, c, ask1(t, h, c, "r1"))
			auto := asksOne(t, c, "r1") // the next connection asks again
			reply(c, askOne(t, h, c, "r2", 1))
			if got := outcomes(h); len(got) != 1 {
				t.Fatalf("outcomes %+v", got)
			}
			c = tooLargeEnd(t, h, c, auto)
			if _, rooms := asksSent(t, c); len(rooms) != 0 {
				t.Errorf("after two such ends asked %q", rooms)
			}
		})
	}
}

// B8: an ask that can't be written ends as lost at once, with one outcome,
// and leaves no ask and no timer.
func TestAskRoomWriteFails(t *testing.T) {
	l := newWriteFailLoop(t)
	l.server, l.state = &proto.Server{Capabilities: []string{"rooms"}}, Live
	l.s.askRoomCmd(l, "r1", 7)
	if n := len(l.s.events); n != 1 {
		t.Fatalf("%d events", n)
	}
	if got, ok := (<-l.s.events).(RoomAsked); !ok || got != (RoomAsked{RoomID: "r1", Ask: 7, Outcome: AskLost}) {
		t.Errorf("event %+v", got)
	}
	if l.asks.user != nil || len(l.timers) != 0 {
		t.Errorf("user %+v, %d timers", l.asks.user, len(l.timers))
	}
}
