package client

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The ask for the people of a room not joined, slice M4.4a5
// (docs/briefs/M4.4a5.md, B1-B15; docs/DESIGN.md §4.3, §8.9).

// askParamsOf are the params of the ask for room, as the server gets them:
// no filter.
func askParamsOf(room string) string { return `{"room_id":"` + room + `","members":true}` }

// asks takes every request for the people of a room that the server has got,
// and returns their ids in order.
func (r *memberRig) asks(room string) (ids []string) {
	r.t.Helper()
	synctest.Wait()
	for {
		f, ok := r.c.TryTake("room_list", askParamsOf(room))
		if !ok {
			return ids
		}
		if strings.Contains(string(f.Params), "filter") {
			r.t.Errorf("sent %s", f.Raw)
		}
		ids = append(ids, f.ID)
	}
}

// asked takes the one ask for room.
func (r *memberRig) asked(room string) string {
	r.t.Helper()
	ids := r.asks(room)
	if len(ids) != 1 {
		r.t.Fatalf("%d asks for %s", len(ids), room)
	}
	return ids[0]
}

// noAsk checks that no room_list is waiting at the server.
func (r *memberRig) noAsk(step string) {
	r.t.Helper()
	synctest.Wait()
	if f, ok := r.c.TryTake("room_list", ""); ok {
		r.t.Errorf("%s: sent %s", step, f.Raw)
	}
}

// open names room and takes the ask for it.
func (r *memberRig) open(room string) string {
	r.t.Helper()
	r.h.s.ShowMembers(room)
	return r.asked(room)
}

// answerFar is an answer with the record of "far".
func answerFar(count int, ids ...string) string {
	return `{"not_joined":[` + listRec("far", "10", count, ids...) + `]}`
}

// abc is the answer of the brief's table of orders: Ann (a), Bob (b) and Cy
// (c), 3 of 50.
func abc(ids ...string) string {
	if len(ids) == 0 {
		ids = []string{"a", "b", "c"}
	}
	return `{"not_joined":[` + listRec("far", "10", 50, ids...) + `],"users":[` +
		`{"user_id":"a","name":"Ann","status":"idle","roles":["mod"]},{"user_id":"b","name":"Bob","status":"online"},{"user_id":"c","name":"Cy"}]}`
}

const abcList = "asked 3/50: a(Ann)=idle[mod] b(Bob)=online c(Cy)"

func wait(id, secs string) string {
	return `{"id":"` + id + `","error":{"code":-32002,"message":"slow","data":{"retry_after":` + secs + `}}}`
}

// C1, C2 (B1, B2): one request once live, and until its answer the list says
// that it is asking and names nobody.
func TestMemberAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		r := &memberRig{t: t, h: h, c: srv.Accept(), s: srv}
		r.h.s.ShowMembers("far")
		r.noAsk("before the sign-in")
		r.signIn(memberServer, noRooms)
		r.asked("far")
		r.noAsk("once")
		wantList(t, "asking", r.told(), "asked 0/0 asking:")
		r.frames(messageFrame("far", 5, "amy", "Amy"))
		wantList(t, "with messages held", r.told(), "asked 0/0 asking:")
		// Named between connections.
		r.drop()
		r.h.s.ShowMembers("two")
		wantList(t, "named between", r.last(), "asked 0/0 asking:")
	})
	// A joined room, with or without a list, no rooms, a refused room list
	// and an ID that AskRoom refuses send none; the last three have those who
	// wrote, also between connections.
	long := strings.Repeat("x", MaxRoomAskID+1)
	for _, room := range []string{long, "a\\u0001b"} {
		synctest.Test(t, func(t *testing.T) {
			r := rig(t, memberServer, noRooms, nil)
			id := room
			if id != long {
				id = "a\u0001b"
			}
			wantList(t, "refused by AskRoom", r.show(id), "wrote 0/0:")
			r.noAsk("refused ID")
			r.drop()
			wantList(t, "between", r.show(id), "wrote 0/0:")
		})
	}
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, `{"joined":[`+bare("r")+`,`+listRec("s", "", 0, "bob")+`]}`, nil)
		r.show("r")
		r.show("s")
		r.noAsk("joined")
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.frames(messageFrame("far", 5, "amy", "Amy"))
		wantList(t, "no rooms", r.show("far"), "wrote 1/1: amy(Amy)")
		r.noAsk("no rooms")
		r.drop()
		wantList(t, "between", r.show("far"), "wrote 1/1: amy(Amy)")
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, noRoomServer, "", nil)
		r.c.SendServer(memberServer)
		rl := r.c.Take("room_list", "")
		r.c.ReplyError(rl.ID, -32601, "no")
		synctest.Wait()
		wantList(t, "refused", r.show("far"), "wrote 0/0:")
		r.noAsk("refused")
		r.drop()
		wantList(t, "between", r.show("two"), "wrote 0/0:")
	})
}

// C3, N164 (B3): only the asked room's record counts, in either array; its
// people reach the kept users, and the store gets nothing.
func TestN164_MembersAsked(t *testing.T) {
	for _, array := range []string{"joined", "not_joined"} {
		synctest.Test(t, func(t *testing.T) {
			other := map[string]string{"joined": "not_joined", "not_joined": "joined"}[array]
			r := rig(t, memberServer, noRooms, nil)
			r.frames(messageFrame("far", 5, "amy", "Amy"))
			var before string
			state := func(s *store.Store) string {
				ms, listed := s.Members("far")
				ri, held := s.Room("far")
				_, rows := s.View("far")
				return fmt.Sprint(held, ri.Log, ri.MemberCount, ms, listed, len(rows))
			}
			inspect(r.h, func(s *store.Store) { before = state(s) })
			var unread string
			onLoop(r.h, func(l *loop) { unread = fmt.Sprintf("%+v", l.st.reads["far"]) })
			id := r.open("far")
			r.c.Reply(id, `{"`+array+`":[`+listRec("zzz", "10", 0, "zed")+`,{"room_id":"far","members":[{"user_id":"bob","name":"Bo"},{"user_id":"cy"}],"title":"T"},`+listRec("far", "10", 0, "dee")+`],"`+
				other+`":[`+listRec("other", "10", 0, "eve")+`],"users":[{"user_id":"cy","name":"Cy","status":"online","roles":["bot"]}]}`)
			wantList(t, array, r.last(), "asked 2/2: cy(Cy)=online[bot] bob(Bo)")
			onLoop(r.h, func(l *loop) {
				if n, _ := l.st.users.name("bob"); n != "Bo" {
					t.Errorf("kept name %q", n)
				}
				if n, _ := l.st.users.name("cy"); n != "Cy" {
					t.Errorf("kept name %q", n)
				}
				if got := fmt.Sprintf("%+v", l.st.reads["far"]); got != unread {
					t.Errorf("unread %s, was %s", got, unread)
				}
			})
			inspect(r.h, func(s *store.Store) {
				if got := state(s); got != before {
					t.Errorf("store %s, was %s", got, before)
				}
			})
		})
	}
}

// C4 (B4): at most 10,000 are kept, an account once, and what is not a
// member does not count.
func TestMemberAnswerCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		ids := make([]string, MaxAskedPeople+1)
		for i := range ids {
			ids[i] = "u" + strconv.Itoa(i)
		}
		r.c.Reply(r.open("far"), answerFar(0, ids...))
		if l := r.last(); l.Held != MaxAskedPeople || l.Total != MaxAskedPeople+1 {
			t.Errorf("held %d total %d", l.Held, l.Total)
		}
		// Past the cap, an account under two IDs is still counted once.
		r.frames(renameFrame("old", ids[MaxAskedPeople]))
		r.h.s.ShowMembers("")
		r.c.Reply(r.open("far"), answerFar(0, append(ids, "old", ids[0])...))
		if l := r.last(); l.Held != MaxAskedPeople || l.Total != MaxAskedPeople+1 {
			t.Errorf("two IDs past the cap: held %d total %d", l.Held, l.Total)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		r.frames(renameFrame("a", "n"))
		r.c.Reply(r.open("far"), `{"not_joined":[{"room_id":"far","members":[{"user_id":"a"},{"user_id":"n"},7,"x",null,{},{"user_id":""},{"user_id":5},{"user_id":"b"},{"user_id":"b"}]}]}`)
		wantList(t, "entries", r.last(), "asked 2/2: b n")
	})
	// The people are read before the kept users are trimmed.
	synctest.Test(t, func(t *testing.T) {
		users := make([]string, MaxUsers-1)
		ids := make([]string, len(users))
		for i := range users {
			ids[i] = "h" + strconv.Itoa(i)
			users[i] = `{"user_id":"` + ids[i] + `","name":"H"}`
		}
		r := rig(t, memberPlain, `{"joined":[`+listRec("big", "", 0, ids...)+`],"users":[`+strings.Join(users, ",")+`]}`, nil)
		r.c.Reply(r.open("far"), abc())
		wantList(t, "trimmed after", r.last(), abcList)
		onLoop(r.h, func(l *loop) {
			if n := l.st.users.count(); n > MaxUsers {
				t.Errorf("%d users kept", n)
			}
		})
	})
}

// C5, N35 (B4, B10): the total without a usable member_count.
func TestN35_MembersAsked(t *testing.T) {
	for _, tc := range []struct{ name, record, want string }{
		{"none", `"members":[{"user_id":"a"},{"user_id":"b"}]`, "asked 2/2: a b"},
		{"below", `"members":[{"user_id":"a"},{"user_id":"b"}],"member_count":1`, "asked 2/2: a b"},
		{"negative", `"members":[{"user_id":"a"}],"member_count":-5`, "asked 1/1: a"},
		{"a string", `"members":[{"user_id":"a"}],"member_count":"9"`, "asked 1/1: a"},
		{"a fraction", `"members":[{"user_id":"a"}],"member_count":2.5`, "asked 1/1: a"},
		{"an object", `"members":[{"user_id":"a"}],"member_count":{}`, "asked 1/1: a"},
		{"nobody", `"members":[],"member_count":9`, "asked 0/9:"},
		{"nobody, no count", `"members":[]`, "asked 0/0:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				r.c.Reply(r.open("far"), `{"not_joined":[{"room_id":"far",`+tc.record+`}]}`)
				wantList(t, tc.name, r.last(), tc.want)
			})
		})
	}
}

// C6 (B5): the list stays as it came.
func TestMemberAnswerStays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		r.c.Reply(r.open("far"), abc())
		wantList(t, "answer", r.last(), abcList)
		r.frames(joinFrame("far", 20, "dee"), leaveFrame("far", 21, "a"),
			userFrame(`{"user_id":"a","name":"Anna","status":"offline","roles":[]}`), userFrame(`{"user_id":"c","status":"dnd"}`),
			messageFrame("far", 22, "eve", "Eve"))
		r.none("later changes")
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"]}`)
		r.none("status gone")
		r.c.SendServer(memberServer)
		r.none("status back")
		r.next()
		r.signIn(memberServer, noRooms)
		r.noAsk("a reconnect")
		wantList(t, "after a reconnect", r.show("far"), abcList)
	})
	synctest.Test(t, func(t *testing.T) {
		const plain = `{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`
		r := rig(t, plain, noRooms, nil)
		const want = "asked 3/50: a(Ann)[mod] b(Bob) c(Cy)"
		r.c.Reply(r.open("far"), abc())
		wantList(t, "unlisted", r.last(), want)
		r.c.SendServer(memberPlain)
		r.none("listed later")
		wantList(t, "kept", r.show("far"), want)
	})
}

// C7 (B6): the marks are judged at each build.
func TestMemberAnswerMarks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, noRooms, nil)
		r.c.Reply(r.open("far"), `{"not_joined":[`+listRec("far", "10", 0, "alice", "s1")+`],"users":[{"user_id":"s1","name":"Sam"}]}`)
		const plain = "asked 2/2: alice s1(Sam)"
		wantList(t, "answer", r.last(), plain)
		r.frames([2]string{"room_update", joinedUpdate(listRec("o", "", 0, "aIice", "s2"))}, userFrame(`{"user_id":"s2","name":"sam"}`))
		wantList(t, "in the index", r.last(), "asked 2/2: alice+shared+alike s1(Sam)+shared")
		r.frames(removeFrame("aIice"), removeFrame("s2"))
		wantList(t, "removed", r.last(), plain)
	})
}

// C8, N87, N74 (B4, B5, B7, B8): the brief's table of orders around one
// answer. before is what comes while the ask waits, after what follows it.
func orders(t *testing.T, cases []orderCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				listing := tc.listing
				if listing == "" {
					listing = noRooms
				}
				r := rig(t, memberPlain, listing, nil)
				id := r.open("far")
				r.frames(tc.before...)
				answer := tc.answer
				if answer == "" {
					answer = abc()
				}
				r.c.Reply(id, answer)
				synctest.Wait()
				r.frames(tc.after...)
				if tc.relist {
					r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
				}
				wantList(t, tc.name, r.told(), tc.want)
			})
		})
	}
}

type orderCase struct {
	name, answer string
	// listing is the sign-in's; "" has no room.
	listing       string
	before, after [][2]string
	want          string
	// relist: your own ID changed, so the client lists anew.
	relist bool
}

func f(frames ...[2]string) [][2]string { return frames }

const (
	annAs = "(Ann)=idle[mod]"
	bobAs = "(Bob)=online"
)

func TestN87_MemberAnswerIDs(t *testing.T) {
	ren := renameFrame
	you := `{"not_joined":[` + listRec("far", "10", 0, "a", "guest_1") + `],"users":[{"user_id":"a","name":"Ann"}]}`
	orders(t, []orderCase{
		{name: "a to n", after: f(ren("a", "n")), want: "asked 3/50: n" + annAs + " b" + bobAs + " c(Cy)"},
		{name: "a to n, then the answer with a", before: f(ren("a", "n")), answer: answerFar(50, "a", "b", "c"), want: "asked 3/50: b c n"},
		{name: "a to n, then the answer with n", before: f(ren("a", "n")), answer: answerFar(50, "n", "b", "c"), want: "asked 3/50: b c n"},
		{name: "the answer with both", before: f(ren("a", "n")), answer: answerFar(50, "a", "n", "b", "c"), want: "asked 3/49: b c n"},
		{name: "both, then a to n", answer: answerFar(50, "a", "n", "b", "c"), after: f(ren("a", "n")), want: "asked 3/49: b c n"},
		{name: "twice", after: f(ren("a", "n"), ren("n", "m")), want: "asked 3/50: m" + annAs + " b" + bobAs + " c(Cy)"},
		{name: "and back", after: f(ren("a", "n"), ren("n", "a")), want: abcList},
		{name: "a to b", after: f(ren("a", "b")), want: "asked 2/49: b" + bobAs + " c(Cy)"},
		{name: "b takes a", after: f(ren("a", "n"), ren("b", "a")), want: "asked 3/50: n" + annAs + " a" + bobAs + " c(Cy)"},
		{name: "b to a alone", after: f(ren("b", "a")), want: "asked 2/49: a" + annAs + " c(Cy)"},
		{name: "someone new as a", after: f(ren("a", "n"), userFrame(`{"user_id":"a","name":"New"}`)), want: "asked 3/50: n" + annAs + " b" + bobAs + " c(Cy)"},
		{name: "a new name, role and status", after: f(userFrame(`{"user_id":"a","name":"Zed","status":"dnd","roles":["x"]}`)), want: abcList},
		{name: "joins and leaves", after: f(leaveFrame("far", 20, "a"), joinFrame("far", 21, "a"), joinFrame("far", 22, "d")), want: abcList},
		{name: "a second change of a", after: f(ren("a", "n"), ren("a", "m")), want: "asked 3/50: n" + annAs + " b" + bobAs + " c(Cy)"},
		{name: "b becomes you with no you", after: f([2]string{"user", `{"new":{"user_id":"guest_1"},"old":{"user_id":"b"}}`}), want: abcList},
		{name: "your own ID changes", answer: you, after: f([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`}), want: "asked 2/2: me2(Me)=online+you a(Ann)", relist: true},
		{name: "your new ID is in the list", answer: answerFar(0, "guest_1", "me2"), after: f([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`}), want: "asked 1/1: me2+you", relist: true},
		{name: "only your new ID is in the list", answer: `{"not_joined":[` + listRec("far", "10", 50, "a", "me2") + `],"users":[{"user_id":"me2","name":"Two","status":"idle"}]}`,
			after: f([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`}), want: "asked 2/50: me2(Two)=idle+you a", relist: true},
		{name: "another's new ID alone is in the list", answer: answerFar(50, "b", "c"), after: f(ren("a", "b")), want: "asked 2/50: b c"},
	})
}

// B5, N168: the name is the one that the kept users give once the answer is
// merged, never the people index's of before it.
func TestN168_MemberAnswerName(t *testing.T) {
	ann := `{"joined":[` + listRec("r", "10", 0, "a") + `],"users":[{"user_id":"a","name":"Ann"}]}`
	orders(t, []orderCase{
		{name: "a complete object without a name", listing: ann,
			answer: `{"not_joined":[` + listRec("far", "10", 50, "a", "b", "c") + `],"users":[{"user_id":"a"},{"user_id":"b","name":"Bob"},{"user_id":"c","name":"Cy"}]}`,
			want:   "asked 3/50: a b(Bob) c(Cy)"},
		{name: "a complete object with another name", listing: ann,
			answer: `{"not_joined":[` + listRec("far", "10", 0, "a") + `],"users":[{"user_id":"a","name":"Anna"}]}`, want: "asked 1/1: a(Anna)"},
		{name: "no complete object", listing: ann, answer: answerFar(0, "a"), want: "asked 1/1: a(Ann)"},
		{name: "no complete object, a new name", listing: ann, answer: `{"not_joined":[{"room_id":"far","members":[{"user_id":"a","name":"Anna"}]}]}`, want: "asked 1/1: a(Anna)"},
		{name: "yours, absent", answer: `{"not_joined":[` + listRec("far", "10", 0, "guest_1") + `],"users":[{"user_id":"guest_1"}]}`, want: "asked 1/1: guest_1=online+you"},
		{name: "yours, kept", answer: answerFar(0, "guest_1"), want: "asked 1/1: guest_1(Me)=online+you"},
		// N94: a is another account's now, and has no name of its own yet.
		{name: "an ID taken over", listing: ann, before: f(renameFrame("a", "n"), renameFrame("z", "a")), answer: answerFar(0, "a", "n"), want: "asked 2/2: a n(Ann)"},
	})
	// The people index names a by a message only: no name is kept.
	for name, users := range map[string]string{"complete": `{"user_id":"a"}`, "not complete": ``} {
		t.Run("a recorded name, the object "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, `{"joined":[`+bare("w")+`]}`, nil)
				r.frames(messageFrame("w", 5, "a", "Ann"))
				time.Sleep(2 * PeopleEvery)
				if n := r.h.s.People().NameOf("a"); n != "Ann" {
					t.Fatalf("the index has %q", n)
				}
				r.c.Reply(r.open("far"), `{"not_joined":[`+listRec("far", "10", 0, "a")+`],"users":[`+users+`]}`)
				wantList(t, name, r.last(), "asked 1/1: a")
			})
		})
	}
}

func TestN74_MemberAnswerRemoved(t *testing.T) {
	ren, rem := renameFrame, removeFrame
	without := "asked 2/49: b" + bobAs + " c(Cy)"
	orders(t, []orderCase{
		{name: "removed twice", after: f(rem("a"), rem("a")), want: without},
		{name: "a to n, n removed", after: f(ren("a", "n"), rem("n")), want: without},
		{name: "a removal that names a", after: f(ren("a", "n"), rem("a")), want: without},
		{name: "a names another", after: f(ren("a", "n"), userFrame(`{"user_id":"a","name":"New"}`), rem("a")), want: "asked 3/50: n" + annAs + " b" + bobAs + " c(Cy)"},
		{name: "removed, then a appears", after: f(rem("a"), userFrame(`{"user_id":"a","name":"Ann"}`)), want: without},
		{name: "someone not named", after: f(rem("zed")), want: abcList},
		{name: "a to n, a removed, the answer with n", before: f(ren("a", "n"), rem("a")), answer: answerFar(50, "n", "b", "c"), want: "asked 3/50: b c n"},
		{name: "a removed, a to n, the answer with n", before: f(rem("a"), ren("a", "n")), answer: answerFar(50, "n", "b", "c"), want: "asked 3/50: b c n"},
		{name: "removed, the answer with a", before: f(rem("a")), want: without},
		{name: "removed, the answer without a", before: f(rem("a")), answer: answerFar(50, "b", "c"), want: "asked 2/50: b c"},
	})
	// Past the 10,000 the client can't tell who is there.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		ids := make([]string, MaxAskedPeople+2)
		for i := range ids {
			ids[i] = "u" + strconv.Itoa(i)
		}
		r.c.Reply(r.open("far"), answerFar(0, ids...))
		r.last()
		r.frames(removeFrame(ids[MaxAskedPeople]), renameFrame(ids[MaxAskedPeople+1], "n"))
		r.none("past the cap")
		if l := r.show("far"); l.Held != MaxAskedPeople || l.Total != MaxAskedPeople+2 {
			t.Errorf("held %d total %d", l.Held, l.Total)
		}
	})
}

// C9 (B7): a link that ends later, by someone new under the old ID, leaves
// the entry under the new one.
func TestMemberAnswerLinkEnds(t *testing.T) {
	for name, end := range map[string][2]string{
		"a join":  joinFrame("elsewhere", 20, "a"),
		"a user":  userFrame(`{"user_id":"a","name":"New"}`),
		"renamed": renameFrame("a", "z"),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, `{"joined":[`+bare("elsewhere")+`]}`, nil)
				r.c.Reply(r.open("far"), abc())
				r.frames(renameFrame("a", "n"), end)
				// A join leaves the old ID with its name, which n then
				// shares (N94).
				shared := ""
				if name == "a join" {
					shared = "+shared"
				}
				wantList(t, name, r.show("far"), "asked 3/50: n"+annAs+shared+" b"+bobAs+" c(Cy)")
			})
		})
	}
}

// askFailures are the ways an answer fails.
var askFailures = []struct {
	name  string
	reply func(c *fakeserver.Conn, id string)
	want  MemberFailure
}{
	{"error", func(c *fakeserver.Conn, id string) { c.ReplyError(id, -32001, "no") }, MembersRefused},
	{"retry_after", func(c *fakeserver.Conn, id string) { c.Send(wait(id, "30")) }, MembersWait},
	{"no answer", func(*fakeserver.Conn, string) { time.Sleep(NotJoinedTimeout + time.Second) }, MembersNoAnswer},
	{"unreadable", func(c *fakeserver.Conn, id string) { c.Reply(id, `[1]`) }, MembersUnreadable},
	{"no shape", func(c *fakeserver.Conn, id string) { c.Reply(id, `"x"`) }, MembersUnreadable},
	{"not named", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"not_joined":[]}`) }, MembersNotNamed},
	{"no members", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"not_joined":[{"room_id":"far"}]}`) }, MembersNotSent},
	{"members no array", func(c *fakeserver.Conn, id string) { c.Reply(id, `{"not_joined":[{"room_id":"far","members":{}}]}`) }, MembersNotSent},
}

// C10 (B10): each reason with those who wrote; nothing is asked again by
// itself, and a late answer does nothing.
func TestMemberAskFailures(t *testing.T) {
	for _, tc := range askFailures {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				r.frames(messageFrame("far", 5, "amy", ""))
				id := r.open("far")
				tc.reply(r.c, id)
				l := r.last()
				wantList(t, "failed", l, fmt.Sprintf("wrote 1/1 failed %d: amy", tc.want))
				if (l.Err != nil) != (tc.want == MembersRefused || tc.want == MembersWait) {
					t.Errorf("err %v", l.Err)
				}
				if l.RetryAt.IsZero() == (tc.want == MembersWait) {
					t.Errorf("retry at %v", l.RetryAt)
				}
				r.frames(messageFrame("far", 6, "bo", ""))
				wantList(t, "a new writer", r.last(), fmt.Sprintf("wrote 2/2 failed %d: amy bo", tc.want))
				time.Sleep(time.Minute)
				r.noAsk("by itself")
				r.c.Reply(id, abc())
				r.none("a late answer")
			})
		})
	}
	t.Run("two tries lost", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := rig(t, memberPlain, noRooms, nil)
			r.frames(messageFrame("far", 5, "amy", ""))
			r.open("far")
			r.next()
			r.signIn(memberPlain, noRooms)
			r.asked("far")
			r.drop()
			wantList(t, "failed", r.last(), fmt.Sprintf("wrote 1/1 failed %d: amy", MembersLost))
			r.next()
			r.signIn(memberPlain, noRooms)
			r.frames(messageFrame("far", 6, "bo", ""))
			wantList(t, "a new writer", r.last(), fmt.Sprintf("wrote 2/2 failed %d: amy bo", MembersLost))
			time.Sleep(time.Minute)
			r.noAsk("by itself")
			r.none("by itself")
		})
	})
}

// C11 (B11): named again after a failure it asks, with a wait that holds it
// does not, and with an ask or an answer held nothing is sent.
func TestMemberAskAgain(t *testing.T) {
	for _, tc := range askFailures {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				tc.reply(r.c, r.open("far"))
				first := r.last()
				r.h.s.ShowMembers("far")
				if tc.want != MembersWait {
					id := r.asked("far")
					wantList(t, "anew", r.last(), "asked 0/0 asking:")
					r.h.s.ShowMembers("far")
					r.noAsk("with one under way")
					r.c.Reply(id, abc())
					r.last()
					wantList(t, "answered", r.show("far"), abcList)
					r.noAsk("answered")
					return
				}
				l := r.last()
				r.noAsk("within the wait")
				if l.Failed != MembersWait || l.Err != first.Err || !l.RetryAt.Equal(first.RetryAt) {
					t.Errorf("again: %s %v", describe(l), l.RetryAt)
				}
				time.Sleep(time.Minute)
				r.h.s.ShowMembers("far")
				r.asked("far")
			})
		})
	}
	// Closed and opened before the session took either, it asks.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		r.c.Reply(r.open("far"), abc())
		r.last()
		onLoop(r.h, func(*loop) {
			r.h.s.ShowMembers("")
			r.h.s.ShowMembers("far")
		})
		r.asked("far")
		wantList(t, "asked again", r.last(), "asked 0/0 asking:")
	})
}

// C12 (B11): each room keeps its wait, at most 64, and none that ended.
func TestMemberAskWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		for i := range maxAskWaits + 1 {
			room := "r" + strconv.Itoa(i)
			// The third ends first.
			secs := 600 + i
			if i == 2 {
				secs = 100
			}
			r.c.Send(wait(r.open(room), strconv.Itoa(secs)))
			synctest.Wait()
		}
		waits := func() (held []string) {
			onLoop(r.h, func(l *loop) {
				for room := range l.st.members.waits {
					held = append(held, room)
				}
			})
			return held
		}
		if w := waits(); len(w) != maxAskWaits || slices.Contains(w, "r2") {
			t.Errorf("%d waits, %v", len(w), w)
		}
		r.h.s.ShowMembers("r0")
		if l := r.last(); l.Failed != MembersWait {
			t.Errorf("r0: %s", describe(l))
		}
		r.h.s.ShowMembers("r1")
		if l := r.last(); l.Failed != MembersWait {
			t.Errorf("r1: %s", describe(l))
		}
		r.noAsk("within their waits")
		r.h.s.ShowMembers("r2")
		r.asked("r2")
		time.Sleep(time.Hour)
		r.h.s.ShowMembers("new")
		r.asked("new")
		if w := waits(); len(w) != 0 {
			t.Errorf("ended waits kept: %v", w)
		}
	})
}

// A retry_after keeps the server's error cut and without its data, so that
// the waits of many rooms hold little.
func TestMemberAskWaitCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		long := strings.Repeat("x", 100<<10)
		r.c.Send(`{"id":"` + r.open("far") + `","error":{"code":-32002,"message":"slow` + long + `","data":{"retry_after":600,"x":"` + long + `"}}}`)
		check := func(step string, l MemberList) {
			t.Helper()
			if l.Failed != MembersWait || l.Err == nil || l.Err.Code != -32002 || !strings.HasPrefix(l.Err.Message, "slowx") ||
				len(l.Err.Message) != maxWaitMessage || l.Err.Data != nil {
				t.Errorf("%s: %s", step, describe(l))
			}
			if d := time.Until(l.RetryAt); d < 9*time.Minute || d > 10*time.Minute {
				t.Errorf("%s: ends in %v", step, d)
			}
		}
		check("told", r.last())
		check("named again", r.show("far"))
		r.noAsk("within the wait")
		onLoop(r.h, func(l *loop) {
			if e := l.st.members.waits["far"].err; len(e.Message) != maxWaitMessage || e.Data != nil {
				t.Errorf("kept %d bytes of message, %d of data", len(e.Message), len(e.Data))
			}
		})
	})
}

// C13 (B10-B13): the brief's table of orders of asks, counting the requests.
func TestMemberAskOrders(t *testing.T) {
	const (
		asking = "asked 0/0 asking:"
		bob    = "asked 1/1: bob"
	)
	lost := fmt.Sprintf("wrote 0/0 failed %d:", MembersLost)
	waiting := fmt.Sprintf("wrote 0/0 failed %d:", MembersWait)
	answer := answerFar(0, "bob")
	again := func(r *memberRig) {
		r.t.Helper()
		r.next()
		r.signIn(memberServer, noRooms)
	}
	accounts := 1
	other := func(r *memberRig) {
		r.t.Helper()
		accounts++
		r.next()
		r.c.SendServer(memberServer)
		a := r.c.Expect("auth")
		r.c.Reply(a.ID, `{"you":{"user_id":"guest_`+strconv.Itoa(accounts)+`"}}`)
		r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
		r.h.waitState(Live)
	}
	// anew is another account on the live connection, up to its listing.
	anew := func(r *memberRig) string {
		r.frames([2]string{"user", `{"you":{"user_id":"other"}}`})
		return r.c.Take("room_list", `{"filter":"joined"}`).ID
	}
	joinLeave := func(r *memberRig) {
		r.frames([2]string{"room_update", joinedUpdate(listRec("far", "10", 0, "cy"))})
		r.frames([2]string{"room_update", `{"left":[{"room_id":"far"}]}`})
	}
	roomsGone := func(r *memberRig) {
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
		synctest.Wait()
		r.c.SendServer(memberServer)
		r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
	}
	listRefused := func(r *memberRig) {
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
		synctest.Wait()
		r.c.SendServer(memberServer)
		r.c.ReplyError(r.c.Take("room_list", `{"filter":"joined"}`).ID, -32601, "no")
		synctest.Wait()
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
		synctest.Wait()
		r.c.SendServer(memberServer)
		r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
	}
	listed := func(r *memberRig) { r.c.Reply(anew(r), noRooms) }
	// secondTry loses one try, does change once the second is sent, and
	// takes the request that follows it.
	secondTry := func(r *memberRig, change func(*memberRig)) string {
		r.t.Helper()
		r.open("far")
		again(r)
		r.asked("far")
		change(r)
		id := r.asked("far")
		wantList(r.t, "sent again", r.told(), asking)
		return id
	}
	for _, tc := range []struct {
		name string
		run  func(r *memberRig)
		// left is how many requests of "far" the case leaves untaken.
		left int
		want string
	}{
		{"the late answer after a timeout", func(r *memberRig) {
			id := r.open("far")
			time.Sleep(NotJoinedTimeout + time.Second)
			r.c.Reply(id, answer)
		}, 0, fmt.Sprintf("wrote 0/0 failed %d:", MembersNoAnswer)},
		{"timed out, named again", func(r *memberRig) {
			first := r.open("far")
			time.Sleep(NotJoinedTimeout + time.Second)
			second := r.open("far")
			r.c.Reply(first, answerFar(0, "cy"))
			r.c.Reply(second, answer)
		}, 0, bob},
		{"two drops", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			r.drop()
			wantList(r.t, "told at the second drop", r.told(), lost)
			again(r)
		}, 0, lost},
		{"a connection not live between", func(r *memberRig) {
			r.open("far")
			r.next()
			r.c.SendServer(memberServer)
			r.c.Expect("auth")
			again(r)
			r.asked("far") // it counted no try
			again(r)
		}, 0, lost},
		{"one drop, then answered, then a drop", func(r *memberRig) {
			r.open("far")
			again(r)
			r.c.Reply(r.asked("far"), answer)
			again(r)
		}, 0, bob},
		{"another account signs in between", func(r *memberRig) {
			r.open("far")
			other(r)
			r.asked("far")
			again(r)
		}, 0, lost},
		{"failed so, another account signs in", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			again(r)
			other(r)
		}, 0, lost},
		{"another account on the live connection, dropped before the new ask", func(r *memberRig) {
			r.open("far")
			anew(r)
			again(r)
			r.c.Reply(r.asked("far"), answer)
		}, 0, bob},
		{"another account on the second try, dropped before it is listed", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			anew(r)
			again(r)
		}, 0, lost},
		{"two lost, joined and left", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			again(r)
			joinLeave(r)
		}, 0, lost},
		{"two lost, rooms gone and back", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			again(r)
			roomsGone(r)
		}, 0, lost},
		{"two lost, the room list refused and accepted", func(r *memberRig) {
			r.open("far")
			again(r)
			r.asked("far")
			again(r)
			listRefused(r)
		}, 0, lost},
		{"one lost, joined and left, sent, dropped", func(r *memberRig) {
			r.open("far")
			r.next()
			r.signIn(memberServer, `{"joined":[`+listRec("far", "10", 0, "cy")+`]}`)
			r.noAsk("joined")
			r.frames([2]string{"room_update", `{"left":[{"room_id":"far"}]}`})
			r.asked("far")
			wantList(r.t, "sent", r.told(), asking)
			again(r)
		}, 0, lost},
		// What drops the second try's request does not end the try: it is
		// sent again on the same connection, and the drop fails the ask.
		{"on the second try, joined and left, dropped", func(r *memberRig) {
			secondTry(r, joinLeave)
			again(r)
		}, 0, lost},
		{"on the second try, rooms gone and back, dropped", func(r *memberRig) {
			secondTry(r, roomsGone)
			again(r)
		}, 0, lost},
		{"on the second try, the room list refused and accepted, dropped", func(r *memberRig) {
			secondTry(r, listRefused)
			again(r)
		}, 0, lost},
		{"on the second try, another account, dropped", func(r *memberRig) {
			secondTry(r, listed)
			again(r)
		}, 0, lost},
		{"on the second try, another account, answered", func(r *memberRig) {
			r.c.Reply(secondTry(r, listed), answer)
		}, 0, bob},
		{"no answer in time on two connections, a third account", func(r *memberRig) {
			r.h.s.ShowMembers("far")
			for range askTries {
				r.asked("far")
				time.Sleep(NotJoinedTimeout + time.Second)
				wantList(r.t, "no answer", r.told(), fmt.Sprintf("wrote 0/0 failed %d:", MembersNoAnswer))
				other(r)
			}
		}, 0, lost},
		{"no answer in time, another account on the live connection, dropped, sent", func(r *memberRig) {
			r.open("far")
			time.Sleep(NotJoinedTimeout + time.Second)
			listed(r)
			r.asked("far") // still the first try
			again(r)
			r.c.Reply(r.asked("far"), answer)
		}, 0, bob},
		{"two tries without an answer in time, named again", func(r *memberRig) {
			r.h.s.ShowMembers("far")
			for i := range askTries {
				r.asked("far")
				time.Sleep(NotJoinedTimeout + time.Second)
				if i == 0 {
					other(r)
				}
			}
			r.open("far")
			again(r)
			r.c.Reply(r.asked("far"), answer) // the count started anew
		}, 0, bob},
		{"told to wait, joined and left", func(r *memberRig) {
			r.c.Send(wait(r.open("far"), "600"))
			synctest.Wait()
			joinLeave(r)
		}, 0, waiting},
		{"told to wait, rooms gone and back", func(r *memberRig) {
			r.c.Send(wait(r.open("far"), "600"))
			synctest.Wait()
			roomsGone(r)
		}, 0, waiting},
		{"told to wait, joined and left after the end", func(r *memberRig) {
			r.c.Send(wait(r.open("far"), "6"))
			synctest.Wait()
			time.Sleep(10 * time.Second)
			joinLeave(r)
		}, 1, asking},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				tc.run(r)
				got := r.told()
				wantList(t, tc.name, got, tc.want)
				// The case took the asks it expects.
				if left := len(r.asks("far")); left != tc.left {
					t.Errorf("%d requests left, want %d", left, tc.left)
				}
			})
		})
	}
	// A request that can't be written is a try, on one connection or on two.
	for unwritten := 1; unwritten <= askTries; unwritten++ {
		t.Run(fmt.Sprintf("not written on %d", unwritten), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var conn atomic.Pointer[noWriteConn]
				r := rig(t, memberServer, noRooms, func(c *Config) {
					dial := c.DialContext
					c.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
						c, err := dial(ctx, network, address)
						nw := &noWriteConn{Conn: c}
						conn.Store(nw)
						return nw, err
					}
				})
				for i := range unwritten {
					if i == 0 {
						conn.Load().fail.Store(true)
						r.h.s.ShowMembers("far")
					} else {
						// Live, with the ask its first write after the listing.
						r.c.SendServer(memberServer)
						a := r.c.Expect("auth")
						r.c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
						rl := r.c.Take("room_list", `{"filter":"joined"}`)
						conn.Load().fail.Store(true)
						r.c.Reply(rl.ID, noRooms)
					}
					synctest.Wait()
					if n := conn.Load().failed.Load(); n == 0 {
						t.Fatal("no write failed")
					}
					if ids := r.asks("far"); len(ids) != 0 {
						t.Fatalf("%d asks came", len(ids))
					}
					r.next()
				}
				r.signIn(memberServer, noRooms)
				if unwritten == askTries {
					wantList(t, "two", r.told(), lost)
					r.noAsk("a third")
					return
				}
				wantList(t, "one", r.told(), asking)
				r.asked("far")
				again(r) // the second try
				wantList(t, "then a drop", r.told(), lost)
				r.noAsk("a third")
			})
		})
	}
	// Two rooms.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		a := r.open("far")
		b := r.open("two")
		r.lists()
		r.c.Reply(a, answer)
		r.none("the first room's answer")
		r.c.Reply(b, `{"not_joined":[`+listRec("two", "10", 0, "cy")+`]}`)
		wantList(t, "the second's", r.last(), "asked 1/1: cy")
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		first := r.open("far")
		r.h.s.ShowMembers("")
		synctest.Wait()
		second := r.open("far")
		r.c.Reply(first, answerFar(0, "cy"))
		r.c.Reply(second, answer)
		wantList(t, "the second", r.last(), bob)
		r.noAsk("two requests in all")
	})
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		r.c.Send(wait(r.open("far"), "600"))
		synctest.Wait()
		two := r.open("two")
		r.h.s.ShowMembers("far")
		wantList(t, "within its wait", r.last(), waiting)
		r.noAsk("far")
		r.c.Send(wait(two, "600"))
		r.h.s.ShowMembers("two")
		r.h.s.ShowMembers("far")
		wantList(t, "both told to wait", r.last(), waiting)
		r.noAsk("both")
	})
}

// noWriteConn is a connection whose writes fail once fail is set.
type noWriteConn struct {
	net.Conn
	fail   atomic.Bool
	failed atomic.Int32
}

func (c *noWriteConn) Write(p []byte) (int, error) {
	if c.fail.Load() {
		c.failed.Add(1)
		return 0, io.ErrClosedPipe
	}
	return c.Conn.Write(p)
}

// C14 (B12, B13): an answer over the frame limit ends two connections and
// not a third, also for a guest who is another account each time, and also
// when it comes after the timeout.
func TestMemberAskTooLarge(t *testing.T) {
	big := `{"x":"` + strings.Repeat("x", ReadLimit+1<<10) + `"}`
	for _, tc := range []struct {
		name        string
		guest, late bool
		// asked is how many connections ask, want the failure after them.
		asked int
		want  MemberFailure
	}{
		{"one account", false, false, askTries, MembersLost},
		{"a guest", true, false, askTries, MembersLost},
		// No answer in time is the failure, and is not asked again.
		{"one account, late", false, true, 1, MembersNoAnswer},
		{"a guest, late", true, true, askTries, MembersLost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				n := 1
				signIn := func() {
					t.Helper()
					r.c = r.s.Accept()
					synctest.Wait()
					collect(r.h)
					r.c.SendServer(memberServer)
					a := r.c.Expect("auth")
					uid := "guest_1"
					if tc.guest {
						n++
						uid = "guest_" + strconv.Itoa(n)
					}
					r.c.Reply(a.ID, `{"you":{"user_id":"`+uid+`"}}`)
					r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
					r.h.waitState(Live)
				}
				r.h.s.ShowMembers("far")
				asked := 0
				for range askTries + 2 {
					ids := r.asks("far")
					if len(ids) == 0 {
						wantList(t, "failed", r.told(), fmt.Sprintf("wrote 0/0 failed %d:", tc.want))
						r.c.Close()
						signIn()
						continue
					}
					asked += len(ids)
					if tc.late {
						time.Sleep(NotJoinedTimeout + time.Second)
					}
					r.c.Reply(ids[0], big)
					synctest.Wait()
					signIn()
				}
				if asked != tc.asked {
					t.Errorf("%d connections asked, want %d", asked, tc.asked)
				}
				r.noAsk("after more connections")
				r.h.s.ShowMembers("far")
				r.asked("far")
			})
		})
	}
}

// C15 (B13): another account drops what was held and asks once; your own new
// ID keeps it.
func TestMemberAskAccount(t *testing.T) {
	states := []struct {
		name string
		set  func(r *memberRig, id string)
		want string
	}{
		{"asking", func(*memberRig, string) {}, "asked 0/0 asking:"},
		{"answered", func(r *memberRig, id string) { r.c.Reply(id, abc()) }, abcList},
		{"a reason", func(r *memberRig, id string) { r.c.ReplyError(id, -32001, "no") }, fmt.Sprintf("wrote 0/0 failed %d:", MembersRefused)},
		{"told to wait", func(r *memberRig, id string) { r.c.Send(wait(id, "600")) }, fmt.Sprintf("wrote 0/0 failed %d:", MembersWait)},
	}
	for _, st := range states {
		for _, by := range []string{"a sign-in", "a notification"} {
			t.Run(st.name+"/"+by, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := rig(t, memberServer, noRooms, nil)
					old := r.open("far")
					st.set(r, old)
					r.last()
					var list string
					if by == "a sign-in" {
						r.next()
						r.c.SendServer(memberServer)
						a := r.c.Expect("auth")
						r.c.Reply(a.ID, `{"you":{"user_id":"guest_2"}}`)
						list = r.c.Take("room_list", `{"filter":"joined"}`).ID
					} else {
						r.frames([2]string{"user", `{"you":{"user_id":"other"}}`})
						list = r.c.Take("room_list", `{"filter":"joined"}`).ID
					}
					r.noAsk("not listed yet")
					r.c.Reply(old, abc())
					r.c.Reply(list, noRooms)
					r.asked("far")
					wantList(t, "asked anew", r.told(), "asked 0/0 asking:")
				})
			})
		}
		t.Run(st.name+"/your new ID", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				old := r.open("far")
				st.set(r, old)
				r.last()
				r.frames([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`})
				r.c.Reply(r.c.Take("room_list", `{"filter":"joined"}`).ID, noRooms)
				wantList(t, "held", r.told(), st.want)
				r.noAsk("kept")
			})
		})
	}
}

// C16 (B14): that it asks, an answer and a failure are told at once; a
// removal after them waits for the second.
func TestMemberAskAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, nil)
		one := func(step, want string) {
			t.Helper()
			got := r.lists()
			if len(got) != 1 {
				t.Fatalf("%s: %d lists", step, len(got))
			}
			wantList(t, step, got[0], want)
		}
		r.h.s.ShowMembers("far")
		id := r.asked("far")
		one("asking", "asked 0/0 asking:")
		r.c.Reply(id, abc())
		one("the answer", abcList)
		r.frames(removeFrame("a"))
		if got := r.lists(); len(got) != 0 {
			t.Errorf("a removal told at once: %s", describe(got[0]))
		}
		time.Sleep(MembersEvery)
		one("at the second's end", "asked 2/49: b"+bobAs+" c(Cy)")
		r.h.s.ShowMembers("two")
		id = r.asked("two")
		one("another", "asked 0/0 asking:")
		r.c.ReplyError(id, -32001, "no")
		one("the failure", fmt.Sprintf("wrote 0/0 failed %d:", MembersRefused))
		// While a connection lists anew it is told once live.
		r.h.s.ShowMembers("three")
		id = r.asked("three")
		r.lists()
		r.frames([2]string{"user", `{"you":{"user_id":"me2"},"old":{"user_id":"guest_1"}}`})
		rl := r.c.Take("room_list", "")
		r.c.Reply(id, `{"not_joined":[`+listRec("three", "10", 0, "bob")+`]}`)
		if got := r.lists(); len(got) != 0 {
			t.Errorf("told while listing: %s", describe(got[0]))
		}
		r.c.Reply(rl.ID, noRooms)
		one("once live", "asked 1/1: bob")
	})
}

// C17, C19 (B1, B2, B5, B9-B15): the cells of the brief's two tables of
// states that the other tests do not set.
func TestMemberAskStates(t *testing.T) {
	const (
		asking = "asked 0/0 asking:"
		bob    = "asked 1/1: bob"
	)
	refused := fmt.Sprintf("wrote 0/0 failed %d:", MembersRefused)
	waiting := fmt.Sprintf("wrote 0/0 failed %d:", MembersWait)
	answer := answerFar(0, "bob")
	gone := `{"apron":11,"auth":["guest"],"capabilities":["status"]}`
	held := map[string]func(r *memberRig, id string){
		"asking":   func(*memberRig, string) {},
		"answered": func(r *memberRig, id string) { r.c.Reply(id, answer) },
		"failed":   func(r *memberRig, id string) { r.c.ReplyError(id, -32001, "no") },
		"waiting":  func(r *memberRig, id string) { r.c.Send(wait(id, "600")) },
	}
	for name, set := range held {
		// The room is joined, then left: asked for again, a wait holding.
		t.Run("joined/"+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				id := r.open("far")
				set(r, id)
				r.last()
				r.frames([2]string{"room_update", joinedUpdate(listRec("far", "", 0, "cy"))})
				wantList(t, "joined", r.last(), "list 1/1: cy")
				r.c.Reply(id, answerFar(0, "zed"))
				r.none("a reply of the ask")
				r.frames([2]string{"room_update", `{"left":[{"room_id":"far"}]}`})
				if name == "waiting" {
					wantList(t, "left", r.last(), waiting)
					r.noAsk("within the wait")
				} else {
					wantList(t, "left", r.last(), asking)
					r.asked("far")
				}
			})
		})
		// rooms goes: all go at once; when it comes back, asked once listed.
		t.Run("rooms gone/"+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				id := r.open("far")
				set(r, id)
				r.last()
				r.c.SendServer(gone)
				wantList(t, "gone", r.told(), "wrote 0/0:")
				r.c.Reply(id, answer)
				r.none("a reply")
				r.c.SendServer(memberPlain)
				rl := r.c.Take("room_list", "")
				r.noAsk("listing anew")
				r.c.Reply(rl.ID, noRooms)
				if name == "waiting" {
					wantList(t, "back", r.last(), waiting)
					r.noAsk("within the wait")
				} else {
					wantList(t, "back", r.last(), asking)
					r.asked("far")
				}
			})
		})
		// The room list refused: a waiting ask goes; an answer or a reason
		// stays until the room is named again.
		t.Run("refused/"+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				id := r.open("far")
				set(r, id)
				r.last()
				r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
				rl := r.c.Take("room_list", "")
				r.c.ReplyError(rl.ID, -32601, "no")
				synctest.Wait()
				want := map[string]string{"asking": "wrote 0/0:", "answered": bob, "failed": refused, "waiting": waiting}[name]
				wantList(t, "refused", r.told(), want)
				wantList(t, "named again", r.show("far"), "wrote 0/0:")
				r.noAsk("refused")
				r.c.SendServer(gone)
				synctest.Wait()
				r.c.SendServer(memberPlain)
				r.c.Reply(r.c.Take("room_list", "").ID, noRooms)
				if name == "waiting" {
					wantList(t, "accepted", r.last(), waiting)
					r.noAsk("within the wait")
				} else {
					wantList(t, "accepted", r.last(), asking)
					r.asked("far")
				}
			})
		})
		// Between connections and signing in: what is held stays; the same
		// room named again; nothing is told until live.
		t.Run("between/"+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				set(r, r.open("far"))
				before := describe(r.last())
				r.drop()
				want := before
				if name == "failed" {
					want = asking
				}
				wantList(t, "named again", r.show("far"), want)
				r.c = r.s.Accept()
				r.c.SendServer(memberPlain)
				a := r.c.Expect("auth")
				r.c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Me","status":"online"}}`)
				rl := r.c.Take("room_list", "")
				r.noAsk("not live")
				r.c.Reply(rl.ID, noRooms)
				synctest.Wait()
				if want == asking {
					r.asked("far")
				}
				r.noAsk("once")
				wantList(t, "live", r.told(), want)
			})
		})
		// A sign-out and the session's end tell nothing.
		if name == "waiting" || name == "failed" {
			continue
		}
		for _, signOut := range []bool{false, true} {
			t.Run(fmt.Sprintf("ends/%s/sign-out %v", name, signOut), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := rig(t, memberPlain, noRooms, nil)
					set(r, r.open("far"))
					r.last()
					if signOut {
						r.c.Send(`{"error":{"code":-32001,"message":"bye"}}`)
					} else {
						r.h.cancel()
					}
					r.ends(name, signOut)
				})
			})
		}
	}
	// No connection live yet, or the last ended before it was: nothing told.
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		r := &memberRig{t: t, h: h, c: srv.Accept(), s: srv}
		r.h.s.ShowMembers("far")
		r.next()
		r.none("dropped before live")
		r.signIn(memberPlain, noRooms)
		r.asked("far")
		wantList(t, "live", r.told(), asking)
	})
	// Asking, and a connection that drops before it is live: no try counted,
	// nothing told.
	for _, stage := range []string{"being made", "signed in"} {
		t.Run("dropped/"+stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				r.open("far")
				r.last()
				for range askTries {
					r.c.Close()
					r.none("dropped")
					r.next()
					r.c.SendServer(memberPlain)
					a := r.c.Expect("auth")
					if stage == "signed in" {
						r.c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Me","status":"online"}}`)
						r.c.Take("room_list", `{"filter":"joined"}`)
					}
					r.none(stage)
				}
				r.c.Close()
				r.none("dropped last")
				r.next()
				r.signIn(memberPlain, noRooms)
				r.asked("far")
				wantList(t, "asked once more", r.told(), asking)
			})
		})
	}
	// The last connection was live without rooms, or its room list was
	// refused: one with both asks.
	for _, had := range []string{"no rooms", "refused"} {
		t.Run("between/"+had, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, gone, "", nil)
				if had == "refused" {
					r.c.SendServer(memberPlain)
					r.c.ReplyError(r.c.Take("room_list", "").ID, -32601, "no")
					synctest.Wait()
				}
				wantList(t, had, r.show("far"), "wrote 0/0:")
				r.drop()
				wantList(t, "named again", r.show("far"), "wrote 0/0:")
				r.next()
				r.signIn(memberPlain, noRooms)
				r.asked("far")
				wantList(t, "with rooms", r.told(), asking)
			})
		})
	}
	// While the room list is refused a message in the room gives it a row in
	// the sidebar and is no join: what is held stays (B9). A room that the
	// store holds as joined, or that was let go as one, lets it go.
	for _, name := range []string{"answered", "failed", "waiting"} {
		for _, by := range []string{"a message", "a join", "let go as joined"} {
			t.Run("while refused/"+name+"/"+by, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := rig(t, memberPlain, noRooms, nil)
					held[name](r, r.open("far"))
					r.last()
					relist := func() string {
						r.c.SendServer(gone)
						synctest.Wait()
						r.c.SendServer(memberPlain)
						return r.c.Take("room_list", "").ID
					}
					r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
					r.c.ReplyError(r.c.Take("room_list", "").ID, -32601, "no")
					synctest.Wait()
					want := "wrote 0/0:"
					switch by {
					case "a message":
						r.frames(messageFrame("far", 5, "amy", "Amy"))
						onLoop(r.h, func(l *loop) {
							if l.st.side.rows["far"] == nil || l.store.Joined("far") {
								t.Error("the message made no row, or a join")
							}
						})
						want = map[string]string{
							"answered": bob,
							"failed":   fmt.Sprintf("wrote 1/1 failed %d: amy(Amy)", MembersRefused),
							"waiting":  fmt.Sprintf("wrote 1/1 failed %d: amy(Amy)", MembersWait),
						}[name]
					case "a join":
						r.frames([2]string{"room_update", joinedUpdate(listRec("far", "", 0, "cy"))})
					case "let go as joined":
						onLoop(r.h, func(l *loop) { l.st.side.drop("far") })
					}
					wantList(t, by, r.told(), want)
					r.noAsk(by)
					if by != "a message" {
						return
					}
					// Once a list is accepted the row is gone, and a room with
					// nothing held is asked for.
					r.show("far")
					r.c.Reply(relist(), noRooms)
					if name == "waiting" {
						wantList(t, "accepted", r.told(), want)
						r.noAsk("within the wait")
					} else {
						r.asked("far")
					}
				})
			})
		}
	}
	// Another account while the room list is refused: what was held goes, but
	// a failure of two tries, and then as its listing ends.
	for _, name := range []string{"answered", "failed", "waiting", "lost"} {
		for _, accepted := range []bool{false, true} {
			t.Run(fmt.Sprintf("account while refused/%s/accepted %v", name, accepted), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := rig(t, memberPlain, noRooms, nil)
					id := r.open("far")
					if name == "lost" {
						r.next()
						r.signIn(memberPlain, noRooms)
						r.asked("far")
						r.next()
						r.signIn(memberPlain, noRooms)
					} else {
						held[name](r, id)
					}
					r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
					r.c.ReplyError(r.c.Take("room_list", "").ID, -32601, "no")
					synctest.Wait()
					lost := fmt.Sprintf("wrote 0/0 failed %d:", MembersLost)
					wantList(t, "refused", r.told(), map[string]string{"answered": bob, "failed": refused, "waiting": waiting, "lost": lost}[name])
					r.frames([2]string{"user", `{"you":{"user_id":"other"}}`})
					rl := r.c.Take("room_list", `{"filter":"joined"}`)
					r.noAsk("listing anew")
					want := "wrote 0/0:"
					if accepted {
						r.c.Reply(rl.ID, noRooms)
						if name != "lost" {
							r.asked("far")
							want = asking
						}
					} else {
						r.c.ReplyError(rl.ID, -32601, "no")
					}
					if name == "lost" {
						want = lost
					}
					wantList(t, "another account", r.told(), want)
					r.noAsk("once")
				})
			})
		}
	}
	// Listing anew while asking: an error, or no answer in time, is told once
	// live (the answer: TestMemberAskAtOnce).
	for _, end := range []string{"error", "no answer"} {
		t.Run("listing anew/"+end, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberPlain, noRooms, nil)
				id := r.open("far")
				r.last()
				time.Sleep(NotJoinedTimeout - 10*time.Second)
				r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
				rl := r.c.Take("room_list", "")
				want := MembersRefused
				if end == "error" {
					r.c.ReplyError(id, -32001, "no")
				} else {
					want = MembersNoAnswer
					time.Sleep(10 * time.Second)
				}
				r.none("listing anew")
				r.c.Reply(rl.ID, noRooms)
				wantList(t, "live", r.last(), fmt.Sprintf("wrote 0/0 failed %d:", want))
				r.noAsk("by itself")
			})
		})
	}
	// Listing anew while asking, and another room named: nothing is sent or
	// told until live.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, noRooms, nil)
		r.open("far")
		r.last()
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
		rl := r.c.Take("room_list", "")
		r.h.s.ShowMembers("two")
		r.noAsk("listing anew")
		r.none("listing anew")
		r.c.Reply(rl.ID, noRooms)
		r.asked("two")
		wantList(t, "live", r.last(), asking)
	})
	// Listing anew while asking, dropped: one try counted, asked once more.
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberPlain, noRooms, nil)
		r.open("far")
		r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","status","history"]}`)
		r.c.Take("room_list", "")
		r.next()
		r.signIn(memberPlain, noRooms)
		r.asked("far")
		wantList(t, "asked once more", r.told(), asking)
	})
}

// C18 (B15): a connection that does not sign in changes nothing.
func TestMemberAskNotSignedIn(t *testing.T) {
	for name, set := range map[string]func(r *memberRig, id string){
		"answered": func(r *memberRig, id string) { r.c.Reply(id, abc()) },
		"a reason": func(r *memberRig, id string) { r.c.ReplyError(id, -32001, "no") },
		"waiting":  func(r *memberRig, id string) { r.c.Send(wait(id, "600")) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := rig(t, memberServer, noRooms, nil)
				set(r, r.open("far"))
				before := describe(r.last())
				r.next()
				r.c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"]}`)
				r.c.Expect("auth")
				r.none("signing in")
				r.next()
				r.none("ended before the sign-in")
				r.signIn(memberServer, noRooms)
				r.noAsk("held")
				got := r.told()
				if describe(got) != before {
					t.Errorf("%s, was %s", describe(got), before)
				}
				if name == "waiting" {
					r.h.s.ShowMembers("far")
					r.noAsk("the wait holds")
				}
			})
		})
	}
}

// C21 (B5, B10): hostile text in names, roles, statuses, IDs and the
// server's error does no harm and reaches no log line.
func TestMemberAskHostile(t *testing.T) {
	const mark = "EVILTEXT"
	quoted, err := json.Marshal(mark+hostile.Escapes+hostile.Bidi, noticeOpts)
	if err != nil {
		t.Fatal(err)
	}
	quotedID, err := json.Marshal(mark + hostile.Bidi)
	if err != nil {
		t.Fatal(err)
	}
	bad, badID := string(quoted), string(quotedID)
	var log bytes.Buffer
	synctest.Test(t, func(t *testing.T) {
		r := rig(t, memberServer, noRooms, func(c *Config) {
			c.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
		})
		r.c.Reply(r.open("far"), `{"not_joined":[{"room_id":"far","members":[{"user_id":`+badID+`},{"user_id":`+bad+`},{"user_id":"b"}],"member_count":-5}],"users":[{"user_id":"b","name":`+bad+`,"status":`+bad+`,"roles":[`+bad+`],"seen":`+bad+`}]}`)
		l := r.last()
		if l.Held != 2 || !slices.ContainsFunc(l.People, func(p ListedMember) bool { return strings.Contains(p.Name, mark) }) {
			t.Errorf("%q", describe(l))
		}
		r.frames(renameFrame("b", "c"), removeFrame(mark+"x"))
		r.h.s.ShowMembers("two")
		r.c.Send(`{"id":"` + r.asked("two") + `","error":{"code":-32001,"message":` + bad + `}}`)
		if l := r.last(); l.Err == nil || !strings.Contains(l.Err.Message, mark) {
			t.Errorf("error %v", l.Err)
		}
	})
	if strings.Contains(log.String(), mark) {
		t.Errorf("logged: %s", log.String())
	}
}

// C22 (B4): any bytes as an answer.
func FuzzMemberAnswer(f *testing.F) {
	f.Add(`{"not_joined":[{"room_id":"far","members":[{"user_id":"a","status":7,"roles":[1]},{"user_id":"a"},{"user_id":"b"}],"member_count":9}],"users":[{"user_id":"a","name":"x"}]}`)
	f.Add(`{"joined":[{"room_id":"far","members":null}]}`)
	f.Add(`{"joined":[{"room_id":"far","members":[],"member_count":1e99}]}`)
	f.Add(`[`)
	f.Fuzz(func(t *testing.T, res string) {
		v := jsontext.Value(res)
		if !v.IsValid() {
			return
		}
		st := &sessionState{store: store.New(store.Config{})}
		l := &loop{s: &Session{}, st: st, store: st.store}
		a, why := l.askedAnswer("far", v)
		if (a == nil) == (why == MembersOK) {
			t.Fatalf("answer %v, failure %d", a, why)
		}
		if a == nil {
			return
		}
		seen := map[string]bool{}
		for _, p := range a.people {
			if seen[p.UserID] {
				t.Errorf("%q twice", p.UserID)
			}
			seen[p.UserID] = true
		}
		if len(a.people) > MaxAskedPeople || a.total < len(a.people) {
			t.Errorf("%d people, total %d", len(a.people), a.total)
		}
	})
}
