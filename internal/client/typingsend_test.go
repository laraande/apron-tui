package client

import (
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// Your own typing (slice M3.9b2, docs/briefs/M3.9b2.md; §4.6). A sent
// notification is "room seconds".

const (
	// ownServer takes activity and a chosen status.
	ownServer = sendServer
	// roomlessServer has no rooms: typing is told all the same.
	roomlessServer = `{"apron":11,"auth":["guest"],"capabilities":["activity"]}`
)

// ownStart is a session against ownServer with rooms a and b recovered.
func ownStart(t *testing.T) actSession {
	t.Helper()
	x := sendStart(t, nil, ownServer, listing(roomRec("a", "120", "1"), roomRec("b", "120", "1")))
	pageA120(x.c)
	hr := x.c.Take("history", `{"room_id":"b"}`)
	x.c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "b", "bob"), from("120", "b", "bob")))
	ownSent(t, &x)
	return x
}

// ownSent takes the typing sent since the last call.
func ownSent(t *testing.T, x *actSession) []string {
	t.Helper()
	synctest.Wait()
	var out []string
	for _, f := range x.c.Notifications(proto.MethodActivity) {
		var p struct {
			RoomID string `json:"room_id"`
			Typing *int   `json:"typing"`
		}
		if err := json.Unmarshal(f.Params, &p); err != nil {
			t.Fatal(err)
		}
		if p.Typing != nil {
			out = append(out, p.RoomID+" "+strconv.Itoa(*p.Typing))
		}
	}
	return out
}

func wantOwn(t *testing.T, x *actSession, what string, want ...string) {
	t.Helper()
	if got := ownSent(t, x); !slices.Equal(got, want) {
		t.Errorf("%s: sent %q, want %q", what, got, want)
	}
}

// says is SetTyping, with the loop given the time to look.
func (x *actSession) says(room string) {
	x.h.s.SetTyping(room)
	synctest.Wait()
}

// atOnce calls SetTyping for each room with the loop busy, so that it
// looks once.
func atOnce(x *actSession, rooms ...string) {
	onLoop(x.h, func(*loop) {
		for _, r := range rooms {
			x.h.s.SetTyping(r)
		}
	})
	synctest.Wait()
}

// C1, B1, B2: a start at the first change, again at the first change 12 s or
// more after it, and none in between or without one.
func TestTypingSentStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		wantOwn(t, &x, "first", "a 15")
		for range 11 {
			tick(time.Second)
			x.says("a")
		}
		wantOwn(t, &x, "within 12 s")
		tick(time.Second - time.Millisecond)
		x.says("a")
		wantOwn(t, &x, "just under 12 s")
		tick(time.Millisecond)
		wantOwn(t, &x, "no timer")
		x.says("a")
		wantOwn(t, &x, "at 12 s", "a 15")
		tick(time.Hour)
		wantOwn(t, &x, "no change")
		x.says("a")
		wantOwn(t, &x, "after a pause", "a 15")
	})
}

// C2, B3: the draft's end sends a stop for a told room, and none where
// nothing is told or its 15 s are over. A minute between the cases keeps
// them under the cap.
func TestTypingSentStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.says("")
		wantOwn(t, &x, "nothing told")
		x.says("a")
		x.says("")
		wantOwn(t, &x, "ended", "a 15", "a 0")
		x.says("")
		wantOwn(t, &x, "ended twice")
		tick(time.Minute)
		x.says("a")
		tick(14 * time.Second)
		x.says("")
		wantOwn(t, &x, "within 15 s", "a 15", "a 0")
		tick(time.Minute)
		x.says("a")
		tick(15 * time.Second)
		x.says("")
		wantOwn(t, &x, "15 s over", "a 15")
		tick(time.Minute)
		x.says("a")
		x.says("")
		x.says("b")
		wantOwn(t, &x, "another room", "a 15", "a 0", "b 15")
	})
}

// C6, B5: while invisible, or asked for, nothing goes; a told room gets a
// stop when it starts, also when the server says so; after it only the next
// change sends.
func TestN191_InvisibleSendsNoTyping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.status("invisible")
		x.says("a")
		x.says("")
		x.says("a")
		wantOwn(t, &x, "invisible")
		x.status("online")
		wantOwn(t, &x, "the block ends")
		x.says("a")
		wantOwn(t, &x, "next change", "a 15")
		x.status("invisible")
		wantOwn(t, &x, "the server says so", "a 0")
		x.says("")
		wantOwn(t, &x, "no second stop")
		x.status("online")
		x.says("a")
		wantOwn(t, &x, "told again", "a 15")
		id := x.ask(StatusInvisible)
		wantOwn(t, &x, "asked for", "a 0")
		x.says("a")
		wantOwn(t, &x, "asked, not answered")
		x.c.ReplyError(id, proto.CodeDenied, "no")
		synctest.Wait()
		wantOwn(t, &x, "refused")
		x.says("a")
		wantOwn(t, &x, "after the refusal", "a 15")
		tick(typingFor * time.Second)
		// Asked for while the loop is busy, before the change (found by the
		// code review: the start went out ahead of the queued request).
		onLoop(x.h, func(*loop) {
			x.h.s.SetStatus(StatusInvisible)
			x.h.s.SetTyping("a")
		})
		synctest.Wait()
		wantOwn(t, &x, "asked with the loop busy")
		x.c.Take("me", `{"status":"invisible"}`)
	})
	// The same wait for another ask on the queue loses nothing.
	bubble(t, "another ask is queued", func(t *testing.T) {
		x := ownStart(t)
		onLoop(x.h, func(*loop) {
			x.h.s.SetStatus(StatusDND)
			x.h.s.SetTyping("a")
		})
		synctest.Wait()
		wantOwn(t, &x, "a change", "a 15")
		onLoop(x.h, func(*loop) {
			x.h.s.SetStatus(StatusOnline)
			x.h.s.SetTyping("")
			x.h.s.SetTyping("b")
		})
		synctest.Wait()
		wantOwn(t, &x, "an end and a change", "a 0", "b 15")
	})
}

// C7, B6: nothing goes while the connection cannot take it, and nothing
// goes later for it.
func TestTypingSentBlocked(t *testing.T) {
	bubble(t, "not live", func(t *testing.T) {
		x := ownStart(t)
		x.c.Close()
		synctest.Wait()
		x.says("a")
		x.c = x.srv.Accept()
		x.says("a")
		x.c.SendServer(ownServer)
		a := x.c.Expect("auth")
		x.says("a")
		x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
		rl := x.c.Take("room_list", "")
		x.says("a")
		wantOwn(t, &x, "not live")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		wantOwn(t, &x, "nothing kept")
		x.says("a")
		wantOwn(t, &x, "next change", "a 15")
	})
	bubble(t, "no activity", func(t *testing.T) {
		x := sendStart(t, nil, `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"]}`,
			listing(roomRec("a", "120", "1")))
		x.says("a")
		x.says("")
		wantOwn(t, &x, "no capability")
		x.c.SendServer(actServer)
		synctest.Wait()
		wantOwn(t, &x, "nothing kept")
		x.says("a")
		wantOwn(t, &x, "with it", "a 15")
	})
	bubble(t, "rooms listed again", func(t *testing.T) {
		x := ownStart(t)
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.says("a")
		wantOwn(t, &x, "listing")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		wantOwn(t, &x, "nothing kept")
	})
	bubble(t, "retry_after", func(t *testing.T) {
		x := ownStart(t)
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":5}}}`)
		synctest.Wait()
		x.says("a")
		x.says("")
		x.says("a")
		wantOwn(t, &x, "within the wait")
		tick(6 * time.Second)
		wantOwn(t, &x, "the wait is over")
		x.says("a")
		wantOwn(t, &x, "next change", "a 15")
	})
	bubble(t, "room not held or not joined", func(t *testing.T) {
		x := ownStart(t)
		x.c.Notify("room_update", `{"updated":[`+roomRec("n", "140", "1")+`]}`)
		synctest.Wait()
		x.says("zz")
		x.says("n")
		wantOwn(t, &x, "not held, not joined")
		x.c.Notify("room_update", `{"joined":[`+roomRec("n", "140", "1")+`]}`)
		synctest.Wait()
		wantOwn(t, &x, "nothing kept")
		x.says("n")
		wantOwn(t, &x, "joined", "n 15")
	})
	bubble(t, "a server without rooms", func(t *testing.T) {
		x := plainStart(t)
		x.says("g")
		x.says("")
		wantOwn(t, &x, "told", "g 15", "g 0")
	})
}

// plainStart is a session against roomlessServer holding room g.
func plainStart(t *testing.T) actSession {
	t.Helper()
	x := actSession{saved: &memSaved{}, log: &lockedBuf{}}
	srv, h, c := liveAt100(t, nil)
	x.srv, x.h, x.c = srv, h, c
	x.c.SendServer(roomlessServer)
	x.c.Notify("message", from("140", "g", "bob"))
	synctest.Wait()
	return x
}

// C8, B7: what was told is forgotten, with no stop then or later, and the
// next change that can sends a start at once.
func TestTypingSentForgotten(t *testing.T) {
	forgets := func(name string, event func(t *testing.T, x *actSession)) {
		bubble(t, name, func(t *testing.T) {
			x := ownStart(t)
			x.says("a")
			wantOwn(t, &x, "told", "a 15")
			event(t, &x)
			x.says("")
			wantOwn(t, &x, "no stop")
			x.says("a")
			wantOwn(t, &x, "the next change", "a 15")
		})
	}
	forgets("reconnect", func(t *testing.T, x *actSession) {
		x.drop(t)
		x.again(t, ownServer, listing(roomRec("a", "120", "1")))
	})
	forgets("listed again", func(t *testing.T, x *actSession) {
		x.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		synctest.Wait()
	})
	forgets("another account", func(t *testing.T, x *actSession) {
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		synctest.Wait()
	})
	forgets("room left", func(t *testing.T, x *actSession) {
		x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
		synctest.Wait()
		x.c.Notify("room_update", `{"joined":[`+roomRec("a", "210", "1")+`]}`)
		synctest.Wait()
	})
	forgets("activity gone", func(t *testing.T, x *actSession) {
		x.c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history","status"]}`)
		synctest.Wait()
		x.c.SendServer(ownServer)
		synctest.Wait()
	})
	forgets("retry_after", func(t *testing.T, x *actSession) {
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":2}}}`)
		synctest.Wait()
		tick(3 * time.Second)
	})
	bubble(t, "a new user_id without rooms keeps what is told", func(t *testing.T) {
		x := plainStart(t)
		x.says("g")
		x.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		x.says("")
		wantOwn(t, &x, "kept", "g 15", "g 0")
	})
	bubble(t, "another account without rooms", func(t *testing.T) {
		x := plainStart(t)
		x.says("g")
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		x.says("")
		wantOwn(t, &x, "forgotten", "g 15")
	})
	t.Run("a write fails", func(t *testing.T) {
		l := newWriteFailLoop(t)
		l.state, l.server = Live, &proto.Server{Capabilities: []string{"activity"}}
		st := store.New(store.Config{})
		st.ApplyMessage([]byte(from("1", "a", "bob")))
		l.st.store, l.store = st, st
		l.s.SetTyping("a")
		l.typingSendStep()
		if l.told.room != "" || !l.told.dead {
			t.Errorf("after a failed start: told %+v", l.told)
		}
		l.told = typingTold{room: "a", at: time.Now()}
		l.s.SetTyping("")
		l.typingSendStep()
		if l.told.room != "" || !l.told.dead {
			t.Errorf("after a failed stop: told %+v", l.told)
		}
		l.s.SetTyping("a")
		l.typingSendStep()
		if l.told.room != "" {
			t.Errorf("after it: told %+v", l.told)
		}
		if l.st.typed != (typedTimes{}) {
			t.Errorf("updates that were not written count: %v", l.st.typed)
		}
	})
}

// C9, B3, B6, B10: the brief's orders of events, and a stop at Enter for a
// message that waits.
func TestTypingSentOrders(t *testing.T) {
	bubble(t, "a change, Enter, a change, before the loop looks", func(t *testing.T) {
		x := ownStart(t)
		atOnce(&x, "a", "", "a")
		wantOwn(t, &x, "nothing told", "a 15")
		atOnce(&x, "a", "", "a")
		wantOwn(t, &x, "told", "a 0", "a 15")
	})
	bubble(t, "a change in one room, another, a change there", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		ownSent(t, &x)
		atOnce(&x, "a", "", "b")
		wantOwn(t, &x, "moved", "a 0", "b 15")
	})
	bubble(t, "another room and back with no change", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		ownSent(t, &x)
		atOnce(&x, "", "")
		wantOwn(t, &x, "stopped", "a 0")
	})
	bubble(t, "another room and back, a change there", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		ownSent(t, &x)
		atOnce(&x, "", "", "a")
		wantOwn(t, &x, "stop then start", "a 0", "a 15")
	})
	bubble(t, "a change, Enter, before the loop looks, nothing told", func(t *testing.T) {
		x := ownStart(t)
		atOnce(&x, "a", "")
		wantOwn(t, &x, "nothing")
	})
	bubble(t, "the rooms listed again, Enter meanwhile", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.says("")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		x.says("")
		wantOwn(t, &x, "only the start", "a 15")
	})
	bubble(t, "lost and back within 15 s, Enter", func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		wantOwn(t, &x, "told", "a 15")
		x.drop(t)
		x.again(t, ownServer, listing(roomRec("a", "120", "1")))
		x.says("")
		wantOwn(t, &x, "nothing")
	})
	bubble(t, "a message that waits for a pause's end", func(t *testing.T) {
		x := ownStart(t)
		if _, err := x.h.s.Send(Post{RoomID: "a", Text: "one"}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		m := x.c.Take("message", "")
		x.c.Send(`{"id":"` + m.ID + `","error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		synctest.Wait()
		x.says("a")
		if _, err := x.h.s.Send(Post{RoomID: "a", Text: "two"}); err != nil {
			t.Fatal(err)
		}
		x.says("")
		wantOwn(t, &x, "the stop goes at Enter", "a 15", "a 0")
		noRequest(t, x.c, "message")
	})
}

// C10, B1, B2, B3, B7: in any order of changes, ends, room moves, blocks,
// reconnects and time. No more than 8 updates go in any 60 s.
func TestTypingSentProperty(t *testing.T) {
	most := 0 // the most updates seen within 60 s, over all seeds
	for seed := range uint64(60) {
		synctest.Test(t, func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 9))
			x := ownStart(t)
			rooms := []string{"a", "b"}
			cur := "a"
			inputs, frames := 0, 0
			// told is the room the server's side has as typing, and at its
			// start.
			told := map[string]time.Time{}
			var sent []time.Time // the updates of the last 60 s
			var trace []string
			for range 80 {
				var op string
				switch n := r.IntN(10); {
				case n < 4:
					op = "change " + cur
					inputs++
					x.says(cur)
				case n == 4:
					op = "end"
					inputs++
					x.says("")
				case n == 5:
					cur = rooms[r.IntN(2)]
					op = "move " + cur
					inputs++
					x.says("")
				case n == 6:
					v := []string{"invisible", "online"}[r.IntN(2)]
					op = "status " + v
					inputs++
					x.status(v)
				case n == 7 && r.IntN(4) == 0:
					op = "reconnect"
					x.drop(t)
					x.again(t, ownServer, listing(roomRec("a", "120", "1"), roomRec("b", "120", "1")))
					clear(told)
				case n == 8:
					op = "retry_after"
					x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":3}}}`)
					synctest.Wait()
					clear(told)
				default:
					d := time.Duration(r.IntN(9000)) * time.Millisecond
					op = "tick " + d.String()
					tick(d)
				}
				trace = append(trace, op)
				now := time.Now()
				for _, f := range ownSent(t, &x) {
					trace = append(trace, "  sent "+f)
					frames++
					sent = append(sent, now)
					for now.Sub(sent[0]) >= time.Minute {
						sent = sent[1:]
					}
					most = max(most, len(sent))
					if len(sent) > 8 {
						t.Fatalf("seed %d: %d updates in 60 s\n%s", seed, len(sent), fmt.Sprint(trace))
					}
					room, secs := f[:1], f[2:]
					at, ok := told[room]
					live := ok && now.Sub(at) < 15*time.Second
					switch {
					case secs == "0" && !live:
						t.Fatalf("seed %d: stop with no start in 15 s\n%s", seed, fmt.Sprint(trace))
					case secs == "0":
						delete(told, room)
					case ok && now.Sub(at) < 12*time.Second:
						t.Fatalf("seed %d: start under 12 s after one\n%s", seed, fmt.Sprint(trace))
					default:
						told[room] = now
					}
				}
				if frames > inputs {
					t.Fatalf("seed %d: %d frames for %d inputs\n%v", seed, frames, inputs, trace)
				}
				onLoop(x.h, func(l *loop) {
					if l.told.room != "" && l.told.room != cur {
						t.Errorf("seed %d: still told %q in %q\n%v", seed, l.told.room, cur, trace)
					}
				})
				for room, at := range told {
					if room != cur && now.Sub(at) < 15*time.Second {
						t.Fatalf("seed %d: the server still has %s typing in %s\n%v", seed, room, cur, trace)
					}
				}
			}
		})
	}
	if most != 8 {
		t.Errorf("at most %d updates in 60 s over all seeds: the cap is not reached", most)
	}
}

// C11, B8: a quit with a told room writes no activity, and neither does
// idle.
func TestTypingSentQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := ownStart(t)
		x.says("a")
		wantOwn(t, &x, "told", "a 15")
		x.h.s.SetIdle(time.Now().Add(-time.Hour), true, true)
		synctest.Wait()
		wantOwn(t, &x, "idle and focus out")
		x.h.cancel()
		synctest.Wait()
		wantOwn(t, &x, "quit")
	})
}
