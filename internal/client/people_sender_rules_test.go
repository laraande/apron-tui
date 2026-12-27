package client

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// said is message id at log_id log of room, from uid; name is the raw JSON
// of from.name, "" for none.
func said(id, log, room, uid, name string) string {
	if name != "" {
		name = `,"name":` + name
	}
	return `{"message_id":"` + id + `","log_id":"` + log + `","room_id":"` + room + `","from":{"user_id":"` + uid + `"` + name + `},"body":{"text":"hi"}}`
}

// builtFrom is the index after setup ran on the loop, then msgs applied to
// the store, in rooms with no member list.
func builtFrom(t *testing.T, setup func(l *loop), msgs ...string) *PeopleIndex {
	t.Helper()
	var x *PeopleIndex
	synctest.Test(t, func(t *testing.T) {
		_, h, _ := liveAt100(t, nil)
		onLoop(h, func(l *loop) {
			l.st.userID = "me"
			if setup != nil {
				setup(l)
			}
			for _, raw := range msgs {
				l.store.ApplyMessage(jsontext.Value(raw))
			}
			l.buildPeople()
		})
		x = h.s.People()
	})
	return x
}

// N86: the recorded name is the one of the newest message by message_id,
// over the rooms and the account's IDs.
func TestN86_NewestRecordedName(t *testing.T) {
	link := func(l *loop) { l.st.users.renamed("guest_1", "eve") }
	for _, tc := range []struct {
		name  string
		setup func(l *loop)
		msgs  []string
		want  string
	}{
		{"newer in the later room", nil, []string{said("102", "102", "b", "eve", `"Old"`), said("103", "103", "c", "eve", `"New"`)}, "New"},
		{"newer in the earlier room", nil, []string{said("103", "103", "b", "eve", `"New"`), said("102", "102", "c", "eve", `"Old"`)}, "New"},
		{"the earlier ID is newest", link, []string{said("102", "102", "b", "eve", `"Old"`), said("103", "103", "c", "guest_1", `"New"`)}, "New"},
		{"the newest ID is newest", link, []string{said("103", "103", "b", "eve", `"New"`), said("102", "102", "c", "guest_1", `"Old"`)}, "New"},
		{"an edit of an older one", nil, []string{said("101", "101", "b", "eve", `"Old"`), said("102", "102", "c", "eve", `"New"`), said("101", "105", "b", "eve", `"Edited"`)}, "New"},
		{"newest with no name", nil, []string{said("101", "101", "b", "eve", `"Old"`), said("102", "102", "c", "eve", "")}, ""},
		{"newest with an empty name", nil, []string{said("101", "101", "b", "eve", `"Old"`), said("102", "102", "c", "eve", `""`)}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := builtFrom(t, tc.setup, tc.msgs...)
			if !x.IsMember("b", "eve") {
				t.Fatal("the case is not built: eve does not count")
			}
			if got := x.NameOf("eve"); got != tc.want {
				t.Errorf("NameOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// N86, N168: a kept name, a cleared one too, comes before the recorded one;
// a user kept with no name field gets the recorded one, you do not.
func TestN86_KeptNameBeforeRecorded(t *testing.T) {
	absent := func(uid string) func(l *loop) {
		return func(l *loop) { l.st.users.replace(proto.User{UserID: uid}) }
	}
	for _, tc := range []struct {
		name, uid, want string
		setup           func(l *loop)
	}{
		{"kept", "eve", "Kept", func(l *loop) { l.st.users.set("eve", "Kept") }},
		{"cleared", "eve", "", func(l *loop) { l.st.users.set("eve", "") }},
		{"absent", "eve", "Said", absent("eve")},
		{"not kept", "eve", "Said", nil},
		{"you, absent", "me", "", absent("me")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := builtFrom(t, tc.setup, said("101", "101", "b", tc.uid, `"Said"`))
			if got := x.NameOf(tc.uid); got != tc.want || !x.IsMember("b", tc.uid) {
				t.Errorf("NameOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// N86: past the cap a member's name comes before a sender's recorded one,
// whichever room is visited first; a person keeps theirs, an empty one too.
func TestN86_MemberNameBeforeRecorded(t *testing.T) {
	for _, tc := range []struct {
		name         string
		rooms        []string
		member, want string
		maxPeople    int
	}{
		{"sender's room first", []string{"a", "m"}, "Member", "Member", 1},
		{"member's room first", []string{"m", "z"}, "Member", "Member", 1},
		{"a person with no name, sender first", []string{"a", "m"}, "", "", MaxPeople},
		{"a person with no name, member first", []string{"m", "z"}, "", "", MaxPeople},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := buildPeopleIn(peopleSrc{
				rooms: tc.rooms,
				members: func(r string) ([]store.Member, bool) {
					if r == "m" {
						return mems("aaa", "eve"), true
					}
					return nil, false
				},
				name: func(m store.Member) string {
					if m.UserID == "eve" {
						return tc.member
					}
					return ""
				},
				senders:  func(string, int) ([]string, int) { return []string{"eve"}, 1 },
				recorded: func(string, string) recordedName { return recordedName{"Said", 5, 5} },
			}, tc.maxPeople, MaxPeopleVisits)
			if _, person := x.ByID("eve"); person != (tc.maxPeople == MaxPeople) {
				t.Fatalf("the case is not built: eve a person %v", person)
			}
			if got := x.NameOf("eve"); got != tc.want {
				t.Errorf("NameOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// N86: RoomPeople and NameOf give the recorded name; Find does not find a
// sender who is no person.
func TestN86_RecordedNameInTheIndex(t *testing.T) {
	x := builtFrom(t, nil, said("101", "101", "b", "eve", `"Alice"`))
	if got := x.RoomPeople("b"); len(got) != 1 || got[0] != (RoomPerson{UserID: "eve", Name: "Alice"}) {
		t.Errorf("RoomPeople = %+v", got)
	}
	if x.NameOf("eve") != "Alice" {
		t.Errorf("NameOf = %q", x.NameOf("eve"))
	}
	if f := x.Find("Alice"); f.N != 0 {
		t.Errorf("Find = %+v, want no one", f)
	}
}

// N86: a recorded name is cut as a kept one is, at a character's start.
func TestN86_RecordedNameCut(t *testing.T) {
	long := "a" + strings.Repeat("é", MaxNameBytes)
	x := builtFrom(t, nil, said("101", "101", "b", "eve", `"`+long+`"`))
	got := x.NameOf("eve")
	if got != keptName(long) || len(got) > MaxNameBytes || !utf8.ValidString(got) || len(got) < MaxNameBytes-1 {
		t.Errorf("cut to %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

// N86: a message that changes the recorded name of a sender marks one
// rebuild; one that changes nothing marks none.
func TestN86_RecordedNameRebuilds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(l *loop)
		room  string // a: no list; then: a list first
		uid   string
		msg   string // id of the second message
		to    string
		want  int
	}{
		{name: "a changed name", uid: "eve", msg: "103", to: `"Alice"`, want: 1},
		{name: "the name gone", uid: "eve", msg: "103", to: "", want: 1},
		{name: "the same name", uid: "eve", msg: "103", to: `"Eve"`},
		{name: "an older message", uid: "eve", msg: "101", to: `"Alice"`},
		{name: "a kept name", uid: "eve", msg: "103", to: `"Alice"`, setup: func(l *loop) { l.st.users.set("eve", "Kept") }},
		{name: "a system identity", uid: "~sys", msg: "103", to: `"Alice"`},
		{name: "a complete list", uid: "eve", msg: "103", to: `"Alice"`, room: "listed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				if tc.setup != nil {
					onLoop(h, tc.setup)
				}
				if tc.room == "listed" {
					c.Notify("room_update", `{"joined":[{"room_id":"a","log_id":"101","latest_log_id":"100","members":[{"user_id":"ann","name":"Ann"}]}]}`)
				}
				c.Notify("message", said("102", "102", "a", tc.uid, `"Eve"`))
				peopleLater(h)
				builds := func() (n int) {
					onLoop(h, func(l *loop) { n = l.st.people.builds })
					return n
				}
				before := builds()
				c.Notify("message", said(tc.msg, "104", "a", tc.uid, tc.to))
				peopleLater(h)
				onLoop(h, func(l *loop) {
					if _, ok := l.store.Message(mustID(tc.msg)); !ok {
						t.Fatal("the case is not built: the second message is not held")
					}
				})
				if got := builds() - before; got != tc.want {
					t.Errorf("%d rebuilds, want %d", got, tc.want)
				}
			})
		})
	}
}

// N86: the index's recorded name follows the sender's newest message over
// all the rooms and IDs, not the name of the message's own room: a message
// that repeats its room's name marks a rebuild when the index has another.
func TestN86_RecordedNameRebuildsAcrossRooms(t *testing.T) {
	link := func(l *loop) { l.st.users.renamed("guest_1", "eve") }
	for _, tc := range []struct {
		name  string
		setup func(l *loop)
		msgs  []string // before the index is built
		then  string
		want  string
		n     int // rebuilds for then
	}{
		{"the room's name again, newest", nil, []string{said("102", "102", "b", "eve", `"Alice"`), said("103", "103", "a", "eve", `"Eve"`)}, said("104", "104", "b", "eve", `"Alice"`), "Alice", 1},
		{"an older message, its room's newest", nil, []string{said("101", "101", "b", "eve", `"Alice"`), said("103", "103", "a", "eve", `"Eve"`)}, said("102", "104", "b", "eve", `"Al"`), "Eve", 0},
		{"the index's name, new in the room", nil, []string{said("102", "102", "b", "eve", `"Alice"`), said("103", "103", "a", "eve", `"Eve"`)}, said("104", "104", "b", "eve", `"Eve"`), "Eve", 0},
		{"another ID's first message, no name", link, []string{said("102", "102", "a", "guest_1", `"Alice"`)}, said("103", "103", "a", "eve", ""), "", 1},
		{"another ID's first message, a name", link, []string{said("102", "102", "a", "guest_1", `"Alice"`)}, said("103", "103", "a", "eve", `"Eve"`), "Eve", 1},
		{"after a trim, no name", nil, []string{said("102", "102", "a", "eve", `"Alice"`), "trim"}, said("103", "103", "a", "eve", ""), "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				if tc.setup != nil {
					onLoop(h, tc.setup)
				}
				for _, m := range tc.msgs {
					if m == "trim" {
						onLoop(h, func(l *loop) { l.store.Trim("a", 103) })
						continue
					}
					c.Notify("message", m)
					peopleLater(h)
				}
				builds := func() (n int) {
					onLoop(h, func(l *loop) { n = l.st.people.builds })
					return n
				}
				before := builds()
				c.Notify("message", tc.then)
				if got := peopleLater(h).NameOf("eve"); got != tc.want {
					t.Errorf("NameOf = %q, want %q", got, tc.want)
				}
				if got := builds() - before; got != tc.n {
					t.Errorf("%d rebuilds, want %d", got, tc.n)
				}
			})
		})
	}
}

// N86: a sender who is a person of the index too keeps that name, an empty
// one too, so a change of their recorded one marks no rebuild.
func TestN86_PersonsRecordedNameRebuildsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"b","log_id":"101","latest_log_id":"101","members":[{"user_id":"eve"}]}]}`)
		c.Notify("message", said("102", "102", "a", "eve", `"Eve"`))
		if x := peopleLater(h); !x.IsMember("a", "eve") || x.NameOf("eve") != "" {
			t.Fatalf("the case is not built: %v, %q", x.IsMember("a", "eve"), x.NameOf("eve"))
		}
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		c.Notify("message", said("103", "103", "a", "eve", `"Alice"`))
		peopleLater(h)
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after != before {
			t.Errorf("%d rebuilds, want 0", after-before)
		}
	})
}

// N86: after a move that changes the name, the index has the name of the
// message's current snapshot, whichever room is visited first, though the
// room it left still has the old one; and no later message that changes
// nothing marks a rebuild.
func TestN86_MovedMessageNewName(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"the room it left first", "a", "b"},
		{"the room it went to first", "b", "a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("message", said("101", "101", tc.from, "eve", `"Eve"`))
				c.Notify("message", said("102", "102", tc.from, "eve", `"Eve"`))
				if got := peopleLater(h).NameOf("eve"); got != "Eve" {
					t.Fatalf("NameOf = %q before the move", got)
				}
				moved := said("102", "103", tc.to, "eve", `"Alice"`)
				c.Notify("message", strings.TrimSuffix(moved, "}")+`,"prev_room_id":"`+tc.from+`"}`)
				if got := peopleLater(h).NameOf("eve"); got != "Alice" {
					t.Errorf("NameOf = %q, want the name of the current snapshot", got)
				}
				var before, after int
				onLoop(h, func(l *loop) {
					before = l.st.people.builds
					if name, id, _ := l.store.SenderName(tc.from, "eve"); name != "Eve" || id != 102 {
						t.Fatalf("the case is not built: the room it left has %q, %d", name, id)
					}
				})
				// An edit of the older message, in the room the other left.
				c.Notify("message", said("101", "104", tc.from, "eve", `"Eve"`))
				if got := peopleLater(h).NameOf("eve"); got != "Alice" {
					t.Errorf("NameOf = %q after an edit of an older message", got)
				}
				onLoop(h, func(l *loop) { after = l.st.people.builds })
				if after != before {
					t.Errorf("%d rebuilds for a message that changed nothing, want 0", after-before)
				}
			})
		})
	}
}

// N86: in a public thread whose set the visit bound cut, a sender the set
// lacks marks no rebuild, also when the parent's set holds them.
func TestN86_CutThreadSenderKnownFromTheParent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"th","parent_room_id":"a","log_id":"101","latest_log_id":"100"}]}`)
		c.Notify("message", said("102", "102", "a", "eve", `"Eve"`))
		c.Notify("message", said("103", "103", "th", "ann", `"Ann"`))
		c.Notify("message", said("104", "104", "th", "bo", `"Bo"`))
		synctest.Wait()
		onLoop(h, func(l *loop) { l.st.people.visits = 2 })
		c.Notify("room_update", `{"users":[{"user_id":"cy","name":"Cy"}]}`)
		x := peopleLater(h)
		if x.complete("th") || !x.complete("a") || !x.IsMember("th", "eve") || x.rooms["th"].has("eve") {
			t.Fatalf("the case is not built: %+v", x.rooms["th"])
		}
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		c.Notify("message", said("105", "105", "th", "eve", `"Alice"`))
		peopleLater(h)
		c.Notify("message", said("106", "106", "th", "eve", `"Alice"`))
		peopleLater(h)
		onLoop(h, func(l *loop) {
			after = l.st.people.builds
			if _, ok := l.store.Message(store.LogID(106)); !ok {
				t.Fatal("the case is not built: the message is not held")
			}
		})
		if after != before {
			t.Errorf("%d rebuilds, want 0", after-before)
		}
	})
}

// N86: a name that arrives in an embedded reply_to snapshot of a sender the
// index counts marks a rebuild; one of a sender it does not count marks
// none, nor does one that is not installed.
func TestN86_EmbeddedReplyNames(t *testing.T) {
	for _, tc := range []struct {
		name, uid, log, want string
		n                    int
	}{
		{"a sender the index counts", "eve", "103", "Alice", 1},
		{"a sender it does not count", "dan", "103", "", 0},
		{"an older snapshot than the one held", "ann", "101", "Ann", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("message", said("101", "101", "a", "bo", `"Bo"`))
				c.Notify("message", said("102", "102", "a", "eve", `"Eve"`))
				if tc.uid == "ann" {
					c.Notify("message", said("101", "102", "a", "ann", `"Ann"`))
					c.Notify("message", said("104", "104", "a", "bo", `"Bo"`))
				}
				peopleLater(h)
				var before, after int
				onLoop(h, func(l *loop) { before = l.st.people.builds })
				id := "103"
				if tc.uid == "ann" {
					id = "101"
				}
				outer := said("105", "105", "a", "bo", `"Bo"`)
				c.Notify("message", strings.TrimSuffix(outer, "}")+`,"reply_to":`+said(id, tc.log, "a", tc.uid, `"Alice"`)+`}`)
				if got := peopleLater(h).NameOf(tc.uid); got != tc.want {
					t.Errorf("NameOf = %q, want %q", got, tc.want)
				}
				onLoop(h, func(l *loop) { after = l.st.people.builds })
				if after-before != tc.n {
					t.Errorf("%d rebuilds, want %d", after-before, tc.n)
				}
			})
		})
	}
}

// N94, N86: an ID that another account took over, kept with no name, does
// not count by the name its first account's messages record; the messages
// under the new account's earlier ID still name it.
func TestN94_ReusedIDTakesNoRecordedName(t *testing.T) {
	for _, tc := range []struct {
		name, before, bob, then, want string
	}{
		{name: "bob not kept"},
		{name: "bob kept with no name", before: `{"user_id":"bob"}`},
		{name: "then a complete object with no name", then: `{"user_id":"guest_1"}`},
		{name: "then a name", then: `{"user_id":"guest_1","name":"Bob"}`, want: "Bob"},
		{name: "bob's own messages name him", bob: `"Bob"`, want: "Bob"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				replace := func(raw string) {
					if raw == "" {
						return
					}
					var u proto.User
					if err := proto.Unmarshal(jsontext.Value(raw), &u); err != nil {
						t.Fatal(err)
					}
					onLoop(h, func(l *loop) { l.st.users.replace(u) })
				}
				c.Notify("message", said("101", "101", "a", "guest_1", `"Alice"`))
				if tc.bob != "" {
					c.Notify("message", said("102", "102", "a", "bob", tc.bob))
				}
				replace(tc.before)
				c.Notify("user", `{"new":{"user_id":"alice2","name":"Al"},"old":{"user_id":"guest_1"}}`)
				peopleLater(h)
				c.Notify("user", `{"new":{"user_id":"guest_1"},"old":{"user_id":"bob"}}`)
				peopleLater(h)
				replace(tc.then)
				c.Notify("message", said("103", "103", "b", "ann", `"Ann"`))
				x := peopleLater(h)
				if !x.IsMember("a", "guest_1") {
					t.Fatal("the case is not built: guest_1 does not count")
				}
				if got := x.NameOf("guest_1"); got != tc.want {
					t.Errorf("NameOf = %q, want %q", got, tc.want)
				}
			})
		})
	}
}

func mustID(s string) store.LogID {
	id, err := proto.ParseLogID(s)
	if err != nil {
		panic(fmt.Sprint(err))
	}
	return id
}
