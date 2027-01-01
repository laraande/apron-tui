package client

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Who is typing (slice M3.9b1, docs/briefs/M3.9b1.md; §4.6).

// typingParams is an activity notification's params: user types in room,
// for typing as written ("" for no typing member).
func typingParams(user, room, typing string) string {
	p := `{"room_id":"` + room + `","from":{"user_id":"` + user + `"}`
	if typing != "" {
		p += `,"typing":` + typing
	}
	return p + "}"
}

// typ notifies that user types in room, for typing as written.
func typ(x *actSession, user, room, typing string) {
	x.c.Notify("activity", typingParams(user, room, typing))
}

// typists is room's typists' user_ids in the session, in order.
func typists(x *actSession, room string) string {
	synctest.Wait()
	var ids []string
	onLoop(x.h, func(*loop) { // nil between connections
		for _, t := range x.h.s.st.typing.rooms[room] {
			ids = append(ids, t.uid)
		}
	})
	return strings.Join(ids, " ")
}

func wantTypists(t *testing.T, x *actSession, room, want string) {
	t.Helper()
	if got := typists(x, room); got != want {
		t.Errorf("%s: typists %q, want %q", room, got, want)
	}
}

// typings are the Typing events so far, in order.
func typings(x *actSession) []Typing {
	synctest.Wait()
	var out []Typing
	for {
		select {
		case e := <-x.h.events:
			x.h.note(e)
			if ty, ok := e.(Typing); ok {
				out = append(out, ty)
			}
		default:
			return out
		}
	}
}

// typingIDs is ty's user_ids, in order.
func typingIDs(ty Typing) string {
	var out []string
	for _, w := range ty.Who {
		out = append(out, w.UserID)
	}
	return strings.Join(out, " ")
}

// typingRooms is a session with rooms a and b joined and recovered, each
// with messages 80, 100 and 120 of bob, watching a.
func typingRooms(t *testing.T) *actSession {
	t.Helper()
	x := actStart(t, nil, listing(roomRec("a", "120", "1"), roomRec("b", "120", "1")))
	pageA120(x.c)
	hr := x.c.Take("history", `{"room_id":"b"}`)
	x.c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "b", "bob"), from("120", "b", "bob")))
	x.h.s.Watch("a")
	typings(&x)
	return &x
}

// C3, P-n6, B3: your own typing is never kept, under your user_id or an
// earlier one.
func TestTypingNotYours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := typingRooms(t)
		typ(x, "ada", "a", "8")
		wantTypists(t, x, "a", "")
		x.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
		typ(x, "ada", "a", "8")
		typ(x, "ada2", "a", "8")
		wantTypists(t, x, "a", "")
		typ(x, "bob", "a", "8")
		wantTypists(t, x, "a", "bob")
		if got := typings(x); len(got) != 1 || typingIDs(got[0]) != "bob" {
			t.Errorf("events %+v", got)
		}
	})
}

// C4, B3: what keeps no typist, the cursor beside it still taken.
func TestTypingIgnored(t *testing.T) {
	for name, params := range map[string]string{
		"not held":   typingParams("bob", "zz", "8"),
		"not joined": typingParams("bob", "n", "8"),
		"no room":    `{"from":{"user_id":"bob"},"typing":8}`,
		"no from":    `{"room_id":"a","typing":8}`,
		"null from":  `{"room_id":"a","from":null,"typing":8}`,
		"no user_id": `{"room_id":"a","from":{},"typing":8}`,
		"absent":     typingParams("bob", "a", ""),
		"zero":       typingParams("bob", "a", "0"),
		"bad params": `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := typingRooms(t)
				x.c.Notify("room_update", `{"updated":[`+roomRec("n", "140", "1")+`]}`)
				x.c.Notify("activity", params)
				synctest.Wait()
				onLoop(x.h, func(l *loop) {
					if l.st.typing.n != 0 {
						t.Errorf("kept %d", l.st.typing.n)
					}
				})
				if got := typings(x); len(got) != 0 {
					t.Errorf("events %+v", got)
				}
			})
		})
	}
	t.Run("cursor beside a bad typing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			unreadThree(x.c)
			x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"ada","name":5},"read_message_id":"140","typing":"x"}`)
			x.want(t, "a", 140, 1)
		})
	})
	t.Run("typing beside a bad cursor or name", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"bob","name":[1]},"read_message_id":140,"typing":8}`)
			x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"cy"},"read_message_id":{},"typing":0.5}`)
			wantTypists(t, x, "a", "bob cy")
		})
	})
	t.Run("no capability", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveAt100(t, nil)
			c.Notify("activity", typingParams("bob", "a", "8"))
			synctest.Wait()
			onLoop(h, func(l *loop) {
				if l.st.typing.n != 0 {
					t.Errorf("kept %d", l.st.typing.n)
				}
			})
		})
	})
	t.Run("before the sign-in", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			x.c.Close()
			x.c = x.srv.Accept()
			x.c.SendServer(actServer)
			a := x.c.Expect("auth")
			typ(x, "bob", "a", "8")
			x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
			rl := x.c.Take("room_list", "")
			x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
			wantTypists(t, x, "a", "")
		})
	})
	t.Run("before another account's room list", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
			synctest.Wait()
			typ(x, "bob", "a", "8")
			wantTypists(t, x, "a", "")
			rl := x.c.Take("room_list", "")
			x.c.Reply(rl.ID, listing(roomRec("a", "120", "1")))
			synctest.Wait()
			typ(x, "bob", "a", "8")
			wantTypists(t, x, "a", "bob")
		})
	})
	t.Run("removed user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			x.c.Notify("user", `{"new":{},"old":{"user_id":"cy"}}`)
			typ(x, "cy", "a", "8")
			wantTypists(t, x, "a", "")
			x.c.Notify("user", `{"new":{"user_id":"cy"}}`) // named again (N94)
			typ(x, "cy", "a", "8")
			wantTypists(t, x, "a", "cy")
		})
	})
}

// N190, B3: a typing that is no number, or below 0, is as none: it starts
// no typist and changes none kept; a fraction counts.
func TestN190_TypingThatIsNoTimeCountsAsAbsent(t *testing.T) {
	for _, v := range []string{`"8"`, "-1", "-0.5", "-1e999", "null", "true", "{}", "[8]"} {
		t.Run(v, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := typingRooms(t)
				typ(x, "bob", "a", v)
				wantTypists(t, x, "a", "")
				typ(x, "bob", "a", "8")
				time.Sleep(5 * time.Second)
				typ(x, "bob", "a", v)
				wantTypists(t, x, "a", "bob")
				time.Sleep(3 * time.Second) // the time it had
				wantTypists(t, x, "a", "")
			})
		})
	}
	t.Run("fraction", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "bob", "a", "0.5")
			wantTypists(t, x, "a", "bob")
			time.Sleep(500 * time.Millisecond)
			wantTypists(t, x, "a", "")
		})
	})
}

// C5, B4: the time is as sent and at most 30 s; a refresh sets it anew,
// shorter or longer; an old timer ends nothing; 0 ends it.
func TestTypingEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		typing string
		gone   time.Duration
	}{
		"as sent":  {"8", 8 * time.Second},
		"fraction": {"1.5", 1500 * time.Millisecond},
		"over 30":  {"3600", 30 * time.Second},
		"huge":     {"1e999", 30 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := typingRooms(t)
				typ(x, "bob", "a", tc.typing)
				synctest.Wait()
				time.Sleep(tc.gone - time.Millisecond)
				wantTypists(t, x, "a", "bob")
				time.Sleep(time.Millisecond)
				wantTypists(t, x, "a", "")
				if got := typings(x); len(got) != 2 || typingIDs(got[0]) != "bob" || typingIDs(got[1]) != "" || got[1].RoomID != "a" {
					t.Errorf("events %+v", got)
				}
			})
		})
	}
	t.Run("refresh", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "bob", "a", "8")
			synctest.Wait()
			time.Sleep(time.Second)
			typ(x, "bob", "a", "3") // shorter
			synctest.Wait()
			time.Sleep(3*time.Second - time.Millisecond)
			wantTypists(t, x, "a", "bob")
			time.Sleep(time.Millisecond)
			wantTypists(t, x, "a", "")
			typ(x, "bob", "a", "3")
			synctest.Wait()
			time.Sleep(2 * time.Second)
			typ(x, "bob", "a", "8") // longer: the first time ends nothing
			synctest.Wait()
			time.Sleep(2 * time.Second)
			wantTypists(t, x, "a", "bob")
			typ(x, "bob", "a", "0")
			wantTypists(t, x, "a", "")
		})
	})
	t.Run("order", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			for _, u := range []string{"bob", "cy", "dee"} {
				typ(x, u, "a", "8")
			}
			typ(x, "bob", "a", "8") // keeps its place
			wantTypists(t, x, "a", "bob cy dee")
			typ(x, "bob", "a", "0")
			typ(x, "bob", "a", "8") // and comes last
			wantTypists(t, x, "a", "cy dee bob")
		})
	})
}

// bobMsg is a message of bob's in room a, with extra members.
func bobMsg(id, log, extra string) string {
	return `{"message_id":"` + id + `","log_id":"` + log + `","room_id":"a","from":{"user_id":"bob"},"body":{"text":"x"}` + extra + `}`
}

// atMessage checks whether what send sends ends bob's typing in room a.
func atMessage(t *testing.T, name string, ends bool, send func(x *actSession)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "bob", "a", "8")
			wantTypists(t, x, "a", "bob")
			send(x)
			want := "bob"
			if ends {
				want = ""
			}
			wantTypists(t, x, "a", want)
		})
	})
}

// N188, B4: the new message that ends its author's typing is one whose
// log_id is its message_id, also the same one again and one that comes
// after its edit; an edit, a deletion, a move and a notice, which has no
// message_id, are none.
func TestN188_OnlyAnOriginalMessageEndsTyping(t *testing.T) {
	for _, tc := range []struct {
		name string
		ends bool
		msgs []string
	}{
		{"new", true, []string{bobMsg("130", "130", "")}},
		{"edit", false, []string{bobMsg("100", "130", "")}},
		{"deletion", false, []string{`{"message_id":"100","log_id":"130","room_id":"a","from":{"user_id":"bob"},"deleted":true}`}},
		{"move here", false, []string{bobMsg("100", "130", `,"prev_room_id":"b"`)}},
		{"same again", true, []string{bobMsg("120", "120", "")}},
		{"its edit alone", false, []string{bobMsg("130", "140", "")}},
		{"original after its edit", true, []string{bobMsg("130", "140", ""), bobMsg("130", "130", "")}},
		{"notice", false, []string{`{"room_id":"a","from":{"user_id":"bob"},"body":{"text":"x"}}`}},
	} {
		atMessage(t, tc.name, tc.ends, func(x *actSession) {
			for _, m := range tc.msgs {
				x.c.Notify("message", m)
			}
		})
	}
}

// N189, B4: a new message ends its author's typing in its own room or
// thread only.
func TestN189_MessageEndsTypingInItsRoomOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		st := actStart(t, nil, listing(roomRec("a", "120", "1"), roomRec("b", "120", "1"), thread("th", "a")))
		x := &st
		for _, room := range []string{"a", "b", "th"} {
			typ(x, "bob", room, "8")
			wantTypists(t, x, room, "bob")
		}
		x.c.Notify("message", from("130", "th", "bob"))
		wantTypists(t, x, "th", "")
		wantTypists(t, x, "a", "bob") // the thread's parent
		x.c.Notify("message", from("131", "a", "bob"))
		wantTypists(t, x, "a", "")
		wantTypists(t, x, "b", "bob")
	})
}

// C6, B4: a new message of theirs ends it as it arrives, also in a room
// that recovers; another user's, a reaction and a history page don't. Which
// message is new: TestN188; in which room: TestN189.
func TestTypingEndsAtMessage(t *testing.T) {
	atMessage(t, "new", true, func(x *actSession) { x.c.Notify("message", bobMsg("130", "130", "")) })
	atMessage(t, "other user", false, func(x *actSession) { x.c.Notify("message", from("130", "a", "cy")) })
	atMessage(t, "reaction", false, func(x *actSession) {
		x.c.Notify("reactions", reacRecOn("130", "100", "a", "bob", "👍"))
	})
	t.Run("a room that recovers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actStart(t, nil, listing(roomRec("a", "120", "1")))
			x.c.Take("history", `{"room_id":"a"}`) // not answered
			x.h.s.Watch("a")
			typ(&x, "bob", "a", "8")
			wantTypists(t, &x, "a", "bob")
			x.c.Notify("message", from("130", "a", "bob"))
			wantTypists(t, &x, "a", "")
			onLoop(x.h, func(l *loop) {
				if r := l.buffering("a"); r == nil || len(r.buf) != 1 {
					t.Error("the message did not wait")
				}
			})
		})
	})
	t.Run("a history page", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actStart(t, nil, listing(roomRec("a", "120", "1")))
			hr := x.c.Take("history", `{"room_id":"a"}`)
			typ(&x, "bob", "a", "8")
			synctest.Wait()
			x.c.Reply(hr.ID, page("120", "120", false, "120", "1", from("120", "a", "bob")))
			wantTypists(t, &x, "a", "bob")
		})
	})
}

// C7, B6: what ends a typist, and another user_id, which keeps it.
func TestTypingForgotten(t *testing.T) {
	gone := func(name string, send func(t *testing.T, x *actSession)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				x := typingRooms(t)
				typ(x, "bob", "a", "30")
				if got := typings(x); len(got) != 1 {
					t.Fatalf("events %+v", got)
				}
				send(t, x)
				if got := typings(x); len(got) == 0 || typingIDs(got[len(got)-1]) != "" {
					t.Errorf("events %+v", got)
				}
				wantTypists(t, x, "a", "")
			})
		})
	}
	gone("lost connection", func(t *testing.T, x *actSession) { x.c.Close() })
	gone("server without activity", func(t *testing.T, x *actSession) {
		x.c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"]}`)
	})
	gone("another account", func(t *testing.T, x *actSession) { x.c.Notify("user", `{"you":{"user_id":"eve"}}`) })
	gone("removed", func(t *testing.T, x *actSession) { x.c.Notify("user", `{"new":{},"old":{"user_id":"bob"}}`) })
	gone("left", func(t *testing.T, x *actSession) {
		x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
	})
	gone("not listed", func(t *testing.T, x *actSession) {
		x.c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","activity"]}`)
		x.c.SendServer(actServer)
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("b", "120", "1")))
	})
	t.Run("signed out", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "bob", "a", "30")
			typings(x)
			x.c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`)
			x.h.runEnded()
			var last *Typing
			for e := range x.h.events {
				if ty, ok := e.(Typing); ok {
					last = &ty
				}
			}
			if last == nil || len(last.Who) != 0 {
				t.Errorf("last %+v", last)
			}
		})
	})
	t.Run("found to be you", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "ada2", "a", "30")
			wantTypists(t, x, "a", "ada2")
			x.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
			wantTypists(t, x, "a", "")
		})
	})
	t.Run("dropped room", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actDirect(t, 2)
			x.c.Notify("message", from("10", "a", "bob"))
			typ(&x, "bob", "a", "30")
			wantTypists(t, &x, "a", "bob")
			x.c.Notify("message", from("20", "b", "bob"))
			x.c.Notify("message", from("30", "c", "bob"))
			synctest.Wait()
			onLoop(x.h, func(l *loop) {
				if _, held := l.store.Room("a"); held {
					t.Fatal("room a not dropped")
				}
			})
			wantTypists(t, &x, "a", "")
		})
	})
	t.Run("not joined once rooms are listed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := actDirect(t, 100)
			x.c.Notify("message", from("10", "a", "bob"))
			typ(&x, "bob", "a", "30")
			wantTypists(t, &x, "a", "bob")
			x.c.SendServer(actServer)
			wantTypists(t, &x, "a", "")
		})
	})
	t.Run("leaves the room", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			x := typingRooms(t)
			typ(x, "bob", "a", "30")
			x.c.Notify("room_update", `{"memberships":[{"room_id":"a","log_id":"200","user_id":"bob","type":"leave"}]}`)
			wantTypists(t, x, "a", "bob")
		})
	})
	// Another user_id: one typist under the newest, the old ID's words
	// counting for it.
	rename := `{"new":{"user_id":"bob2"},"old":{"user_id":"bob"}}`
	newID := func(name string, f func(t *testing.T, x *actSession)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f(t, typingRooms(t))
			})
		})
	}
	newID("stays", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "8")
		typ(x, "cy", "a", "8")
		x.c.Notify("user", rename)
		wantTypists(t, x, "a", "bob2 cy")
		if got := typings(x); typingIDs(got[len(got)-1]) != "bob2 cy" {
			t.Errorf("events %+v", got)
		}
	})
	newID("old refreshes, then stops", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "8")
		x.c.Notify("user", rename)
		synctest.Wait()
		time.Sleep(7 * time.Second)
		typ(x, "bob", "a", "8")
		synctest.Wait()
		time.Sleep(7 * time.Second)
		wantTypists(t, x, "a", "bob2")
		typ(x, "bob", "a", "0")
		wantTypists(t, x, "a", "")
	})
	newID("old ID's message", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "8")
		x.c.Notify("user", rename)
		x.c.Notify("message", from("130", "a", "bob"))
		wantTypists(t, x, "a", "")
	})
	newID("both linked", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "20")
		typ(x, "cy", "a", "8")
		x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"bob2","name":"Second"},"typing":4}`)
		x.c.Notify("user", rename)
		wantTypists(t, x, "a", "bob2 cy")
		if got := typings(x); got[len(got)-1].Who[0].Name != "Second" {
			t.Errorf("events %+v", got)
		}
		time.Sleep(19 * time.Second)
		wantTypists(t, x, "a", "bob2")
	})
	newID("the account removed, then the old ID", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "8")
		x.c.Notify("user", rename)
		x.c.Notify("user", `{"new":{},"old":{"user_id":"bob2"}}`)
		typ(x, "bob", "a", "8")
		wantTypists(t, x, "a", "")
		// Not taken at all: typingStep, which comes after it, would drop it.
		onLoop(x.h, func(l *loop) {
			a, err := proto.DecodeParams[proto.Activity](proto.Frame{Params: jsontext.Value(typingParams("bob", "a", "8"))})
			if err != nil {
				t.Error(err)
				return
			}
			if l.takeTyping(&a); l.st.typing.n != 0 {
				t.Error("the typing was taken")
			}
		})
	})
	newID("old ID removed after", func(t *testing.T, x *actSession) {
		typ(x, "bob", "a", "8")
		x.c.Notify("user", rename)
		x.c.Notify("user", `{"new":{},"old":{"user_id":"bob"}}`)
		wantTypists(t, x, "a", "bob2")
	})
}

// C8, B7: at most 50 in a room and 1 000 in all, a refresh still taken at
// the limit; nothing is left once they ended.
func TestTypingLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actDirect(t, 100)
		room := func(i int) string { return fmt.Sprintf("r%02d", i) }
		for i := range 21 {
			x.c.Notify("message", from(fmt.Sprint(10+i), room(i), "bob"))
		}
		for u := range MaxTypingRoom + 5 {
			typ(&x, fmt.Sprintf("u%d", u), room(0), "8")
		}
		if n := len(strings.Fields(typists(&x, room(0)))); n != MaxTypingRoom {
			t.Fatalf("%d in one room", n)
		}
		time.Sleep(5 * time.Second)
		typ(&x, "u0", room(0), "8")
		synctest.Wait()
		for i := 1; i < MaxTyping/MaxTypingRoom; i++ {
			for u := range MaxTypingRoom {
				typ(&x, fmt.Sprintf("u%d", u), room(i), "8")
			}
			synctest.Wait()
		}
		typ(&x, "u0", room(20), "8")
		wantTypists(t, &x, room(20), "")
		typ(&x, "u1", room(1), "0")
		typ(&x, "u0", room(20), "8")
		wantTypists(t, &x, room(20), "u0")
		time.Sleep(4 * time.Second) // the first 8 s, but u0's refresh
		wantTypists(t, &x, room(0), "u0")
		time.Sleep(20 * time.Second)
		synctest.Wait()
		onLoop(x.h, func(l *loop) {
			if l.st.typing.n != 0 || len(l.st.typing.rooms) != 0 {
				t.Errorf("left %d in %d rooms", l.st.typing.n, len(l.st.typing.rooms))
			}
		})
	})
}

// C8, DESIGN §4.6: the bytes one typist keeps are bounded: a user_id over
// the limit is ignored, also one a rename brings, and only the start of a
// name is read.
func TestTypingBytesLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := typingRooms(t)
		long := strings.Repeat("u", MaxTypistIDBytes)
		typ(x, long+"u", "a", "8")
		wantTypists(t, x, "a", "")
		typ(x, long, "a", "8")
		typ(x, "bob", "a", "8")
		wantTypists(t, x, "a", long+" bob")
		x.c.Notify("user", `{"new":{"user_id":"`+long+`u"},"old":{"user_id":"bob"}}`)
		wantTypists(t, x, "a", long)
		typ(x, "bob", "a", "8") // counts for the new, too long one
		wantTypists(t, x, "a", long)
		typ(x, long, "a", "0")
		typings(x)

		for name, want := range map[string]string{
			strings.Repeat("\u200b", maxTypistNameBytes/3-1) + "Cy": "Cy",
			strings.Repeat("\u200b", maxTypistNameBytes) + "Cy":     "",
		} {
			x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"cy","name":"`+name+`"},"typing":8}`)
			got := typings(x)
			if len(got) != 1 || len(got[0].Who) != 1 || got[0].Who[0].Name != want {
				t.Errorf("a name of %d bytes: %+v, want %q", len(name), got, want)
			}
			typ(x, "cy", "a", "0")
			typings(x)
		}
	})
}

// C9, B4, B5, B8: in any order of notifications, messages, times, view
// moves and reconnects, the last event names exactly the typists of the
// watched room, in order.
func TestTypingProperty(t *testing.T) {
	type typing struct {
		uid   string
		until time.Time
	}
	for seed := range uint64(20) {
		synctest.Test(t, func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 9))
			x := typingRooms(t)
			model := map[string][]typing{}
			watched, last := "a", Typing{RoomID: "a"}
			users, rooms := []string{"bob", "cy", "dee"}, []string{"a", "b"}
			remove := func(room, uid string) {
				model[room] = slices.DeleteFunc(model[room], func(t typing) bool { return t.uid == uid })
			}
			next := 200
			var trace []string
			for range 40 {
				room, u := rooms[r.IntN(2)], users[r.IntN(3)]
				op := r.IntN(8)
				trace = append(trace, fmt.Sprintf("%d:%s:%s", op, u, room))
				switch op {
				case 0, 1, 2:
					sec := 1 + r.IntN(8)
					typ(x, u, room, fmt.Sprint(sec))
					until := time.Now().Add(time.Duration(sec) * time.Second)
					if i := slices.IndexFunc(model[room], func(t typing) bool { return t.uid == u }); i >= 0 {
						model[room][i].until = until
					} else {
						model[room] = append(model[room], typing{u, until})
					}
				case 3:
					typ(x, u, room, "0")
					remove(room, u)
				case 4:
					next += 10
					x.c.Notify("message", from(fmt.Sprint(next), room, u))
					remove(room, u)
				case 5:
					// Half a second off the typists' whole seconds.
					time.Sleep(time.Duration(r.IntN(5))*time.Second + time.Second/2)
					synctest.Wait()
					time.Sleep(time.Second / 2)
				case 6:
					watched = []string{"a", "b"}[r.IntN(2)]
					x.h.s.Watch(watched)
				case 7:
					if r.IntN(4) != 0 {
						continue
					}
					x.reconnect(t, listing(roomRec("a", "120", "1"), roomRec("b", "120", "1")))
					model = map[string][]typing{}
				}
				for _, ev := range typings(x) {
					last = ev
				}
				var want []string
				for _, t := range model[watched] {
					if t.until.After(time.Now()) {
						want = append(want, t.uid)
					}
				}
				model[watched] = slices.DeleteFunc(model[watched], func(t typing) bool { return !t.until.After(time.Now()) })
				for rm := range model {
					model[rm] = slices.DeleteFunc(model[rm], func(t typing) bool { return !t.until.After(time.Now()) })
				}
				if last.RoomID != watched || typingIDs(last) != strings.Join(want, " ") {
					t.Fatalf("seed %d after %v: room %s %q, want %s %q", seed, trace, last.RoomID, typingIDs(last), watched, want)
				}
			}
		})
	}
}

// C14, B11: typing counts nothing, rings nothing, writes no log line, and
// a refresh that changes neither who types nor a name sends no event.
func TestTypingIsNoNews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := typingRooms(t)
		// The first view and index, which wait for their own times.
		time.Sleep(2 * time.Second)
		events := func() (out []Event) {
			synctest.Wait()
			for {
				select {
				case e := <-x.h.events:
					switch e.(type) {
					case RoomView, PeopleIndexed: // the pane and the index, on their own times
					default:
						out = append(out, e)
					}
				default:
					return out
				}
			}
		}
		events()
		lines := x.log.lines(t)
		named := func(name string) string {
			return `{"room_id":"a","from":{"user_id":"bob","name":"` + name + `"},"typing":8}`
		}
		x.c.Notify("activity", named("Bob"))
		if got := events(); len(got) != 1 {
			t.Fatalf("events %#v", got)
		}
		for range 3 {
			time.Sleep(time.Second)
			x.c.Notify("activity", named("Bob"))
		}
		if got := events(); len(got) != 0 {
			t.Errorf("a refresh sent %#v", got)
		}
		x.c.Notify("activity", named("Robert"))
		got := events()
		if len(got) != 1 {
			t.Fatalf("a new name sent %#v", got)
		}
		if ty, ok := got[0].(Typing); !ok || ty.Who[0].Name != "Robert" {
			t.Errorf("a new name sent %#v", got[0])
		}
		// A kept name is followed, with no further notification.
		x.c.Notify("user", `{"new":{"user_id":"bob","name":"Kept"}}`)
		var last Typing
		for _, e := range events() {
			if ty, ok := e.(Typing); ok {
				last = ty
			}
		}
		if len(last.Who) != 1 || last.Who[0].Name != "Kept" {
			t.Errorf("a kept name sent %+v", last)
		}
		if after := x.log.lines(t); len(after) != len(lines) {
			t.Errorf("log lines %v", after[len(lines):])
		}
		x.want(t, "a", store.LogID(120), 0)
	})
}

// C17, item 19: the typing steps of core-session.json, in both framings.
// The rest of that fixture stays skipped (fixtureSkips): this test takes
// its server frame, its sign-in, the message that names the room and the
// steps about typing.
func TestCoreSessionTyping(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "protocol", "tests", "fixtures", "wire", "session", "core-session.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	var steps []map[string]jsontext.Value
	signedIn, messaged := false, false
	for _, st := range fx.Variants[0].Steps {
		keep := false
		for op, arg := range st {
			var f struct {
				Method string `json:"method"`
				As     string `json:"as"`
				To     string `json:"to"`
			}
			_ = proto.Unmarshal(arg, &f)
			var e map[string]jsontext.Value
			_ = proto.Unmarshal(arg, &e)
			switch {
			case op == "receive" && (f.Method == "server" && !signedIn || f.Method == "activity"):
				keep = true
			case op == "request" && f.As == "auth", op == "reply" && f.To == "auth":
				keep, signedIn = true, true
			case op == "receive" && f.Method == "message" && !messaged:
				keep, messaged = true, true
			case op == "expect" && e["typing"] != nil:
				keep = true
			}
		}
		if keep {
			steps = append(steps, st)
		}
	}
	for _, rpc := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			r := &fxRun{t: t, h: h, rpc: rpc, steps: steps, done: make([]bool, len(steps)), ids: map[string]string{}, skipped: map[string]bool{}, ops: map[string]string{}, opKeys: map[uint64]string{}, seen: map[uint64]bool{}}
			h.s.Watch("general")
			var last Typing
			expects, activities := 0, 0
			for i, st := range steps {
				arg, isExpect := st["expect"]
				if !isExpect {
					r.step(i)
					if strings.Contains(string(st["receive"]), `"method":"activity"`) || strings.Contains(string(st["receive"]), `"method": "activity"`) {
						activities++
					}
					continue
				}
				expects++
				var want struct {
					Typing []struct {
						RoomID string `json:"room_id"`
						From   struct {
							UserID string `json:"user_id"`
							Name   string `json:"name"`
						} `json:"from"`
					} `json:"typing"`
				}
				unmarshalT(t, arg, &want)
				synctest.Wait()
				for len(h.events) > 0 {
					if ty, ok := h.next().(Typing); ok {
						last = ty
					}
				}
				var wants []Typist
				for _, w := range want.Typing {
					if w.RoomID != "general" {
						t.Fatalf("the fixture types in %q", w.RoomID)
					}
					wants = append(wants, Typist{UserID: w.From.UserID, Name: w.From.Name})
				}
				if !slices.Equal(last.Who, wants) {
					t.Errorf("rpc %v, step %d: %+v, want %+v", rpc, i, last.Who, wants)
				}
			}
			if expects != 3 || activities != 3 {
				t.Errorf("ran %d activity steps and %d typing expects, want 3 and 3: the fixture changed", activities, expects)
			}
			h.cancel()
			h.runEnded()
		})
	}
}

// B2, N168: a typist is sent with the name kept for them; a cleared one is
// "", and a user kept with no name field takes the notification's.
func TestN168_TypingNameStandsIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := typingRooms(t)
		last := func() (name string) {
			t.Helper()
			for _, ty := range typings(x) {
				if len(ty.Who) == 1 {
					name = ty.Who[0].Name
				}
			}
			return name
		}
		x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"bob","name":"Sent"},"typing":30}`)
		if got := last(); got != "Sent" {
			t.Errorf("not kept: %q", got)
		}
		x.c.Notify("user", `{"new":{"user_id":"bob","name":"Kept"}}`)
		if got := last(); got != "Kept" {
			t.Errorf("kept: %q", got)
		}
		x.c.Notify("user", `{"new":{"user_id":"bob","name":""}}`)
		if got := last(); got != "" {
			t.Errorf("cleared: %q", got)
		}
		synctest.Wait()
		onLoop(x.h, func(l *loop) {
			l.st.users.replace(proto.User{UserID: "bob"}) // a complete object
		})
		if got := last(); got != "Sent" {
			t.Errorf("absent: %q", got)
		}
	})
}
