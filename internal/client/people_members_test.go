package client

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

func mems(ids ...string) []store.Member {
	out := make([]store.Member, len(ids))
	for i, id := range ids {
		out[i] = store.Member{UserID: id}
	}
	return out
}

// C7, C8, C9 (slice M3.3a1, B1, B2): who counts as a member of a room for
// a mention.
func TestPeopleIndexMembers(t *testing.T) {
	noName := func(store.Member) string { return "" }
	lists := map[string][]store.Member{
		"general": mems("alice", "bob"),
		"pubth":   mems("carol"),
		"privth":  mems("dan"),
		"trunc":   mems("eve"), // member_count says more: only these are held
		"empty":   mems(),
		"old":     mems("g_old", "g_new", "zed"),
	}
	parents := map[string][2]any{"pubth": {"general", false}, "privth": {"general", true}}
	src := peopleSrc{
		rooms: []string{"empty", "general", "old", "privth", "pubth", "trunc", "nolist", "nolist2"},
		members: func(r string) ([]store.Member, bool) {
			ms, ok := lists[r]
			return ms, ok
		},
		name: noName,
		newest: func(u string) string {
			if u == "g_old" {
				return "g_new"
			}
			return u
		},
		senders: func(r string, max int) ([]string, int) {
			switch r {
			case "nolist":
				return []string{"ann", "~server", "", "g_old"}, 4
			case "empty": // never asked: a list is held
				return []string{"ghost"}, 1
			}
			return nil, 0
		},
		kind: func(r string) (string, bool) {
			if p, ok := parents[r]; ok {
				return p[0].(string), p[1].(bool)
			}
			return "", false
		},
	}
	x := buildPeopleIn(src, MaxPeople, MaxPeopleVisits)
	for _, c := range []struct {
		room, uid string
		want      bool
		why       string
	}{
		{"general", "alice", true, "a member"},
		{"general", "Alice", false, "no case folding"},
		{"general", "carol", false, "a thread's member is not its parent's"},
		{"pubth", "carol", true, "its own member"},
		{"pubth", "alice", true, "a public thread counts its parent's members"},
		{"privth", "dan", true, "a private thread's own member"},
		{"privth", "alice", false, "a private thread counts only its own"},
		{"trunc", "eve", true, "a member held"},
		{"trunc", "frank", false, "someone the list left out"},
		{"empty", "ghost", false, "a room with an empty list held never falls back"},
		{"nolist", "ann", true, "a sender of a room with no list"},
		{"nolist", "~server", false, "a system identity never counts"},
		{"nolist", "g_new", true, "a sender under the newest user_id"},
		{"nolist", "g_old", false, "the old guest ID typed is plain"},
		{"old", "g_new", true, "a member under the newest user_id"},
		{"old", "g_old", false, "the old guest ID typed is plain"},
		{"nolist2", "ann", false, "a room with no sender and no list"},
		{"unknown", "ann", false, "a room never visited"},
		{"general", "", false, "no ID"},
	} {
		if got := x.IsMember(c.room, c.uid); got != c.want {
			t.Errorf("IsMember(%q, %q) = %v, want %v: %s", c.room, c.uid, got, c.want, c.why)
		}
	}
	var nilIdx *PeopleIndex
	if nilIdx.IsMember("general", "alice") || (&PeopleIndex{}).IsMember("general", "alice") {
		t.Error("an empty index counts someone")
	}
}

// C8: through the loop, a room with no member list counts the users seen
// as from in its held messages, and a message arriving rebuilds the index.
func TestPeopleIndexMembersFromSenders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil) // room a has no member list
		c.Notify("message", m("101", "101", "a"))
		x := peopleLater(h)
		if !x.IsMember("a", "u") {
			t.Errorf("u wrote in a room with no list and does not count")
		}
		if x.IsMember("a", "w") {
			t.Errorf("w wrote nothing and counts")
		}
		// A list held replaces the fallback.
		c.Notify("room_update", `{"joined":[{"room_id":"a","log_id":"102","latest_log_id":"101","members":[{"user_id":"ann","name":"Ann"}]}]}`)
		x = peopleLater(h)
		if x.IsMember("a", "u") || !x.IsMember("a", "ann") {
			t.Errorf("after a list: u %v, ann %v", x.IsMember("a", "u"), x.IsMember("a", "ann"))
		}
	})
}

// S4 (spec review): a room with memberships but no complete list counts the
// members those changes name and the senders together, and a list held then
// replaces both.
func TestPeopleIndexMembersMembershipsAndSenders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("101", "101", "a")) // sender u
		c.Notify("room_update", `{"memberships":[{"room_id":"a","log_id":"102","members":[{"user":{"user_id":"mem"},"joined":true}]}]}`)
		x := peopleLater(h)
		if !x.IsMember("a", "mem") || !x.IsMember("a", "u") {
			t.Errorf("no list, one membership and one sender: mem %v, u %v, want both",
				x.IsMember("a", "mem"), x.IsMember("a", "u"))
		}
		// A sender whose newest membership seen is a leave never counts.
		c.Notify("message", strings.Replace(m("102", "102", "a"), `"u"`, `"bob"`, 1))
		x = peopleLater(h)
		if !x.IsMember("a", "bob") {
			t.Errorf("bob wrote in a room with no list and does not count")
		}
		c.Notify("room_update", `{"memberships":[{"room_id":"a","log_id":"103","members":[{"user":{"user_id":"bob"},"joined":false}]}]}`)
		x = peopleLater(h)
		if x.IsMember("a", "bob") {
			t.Errorf("bob left and still counts through his messages")
		}
		c.Notify("room_update", `{"joined":[{"room_id":"a","log_id":"104","latest_log_id":"103","members":[{"user_id":"ann","name":"Ann"}]}]}`)
		x = peopleLater(h)
		if x.IsMember("a", "u") || x.IsMember("a", "mem") || !x.IsMember("a", "ann") {
			t.Errorf("after a list: u %v, mem %v, ann %v", x.IsMember("a", "u"), x.IsMember("a", "mem"), x.IsMember("a", "ann"))
		}
	})
}

// S5 (spec review), code nit 3: a system identity as sender never marks a
// rebuild, as a user who counts already does not, and a room whose set the
// visit bound cut is not marked again for a sender it cannot hold.
func TestPeopleIndexSenderRebuildMarks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("message", m("101", "101", "a")) // sender u: counts once
		peopleLater(h)
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		for i := range 30 {
			id := strconv.Itoa(110 + i)
			c.Notify("message", strings.Replace(m(id, id, "a"), `"u"`, `"~sys"`, 1))
			c.Notify("message", m(strconv.Itoa(150+i), strconv.Itoa(150+i), "a")) // u again
		}
		peopleLater(h)
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after != before {
			t.Errorf("%d rebuilds for messages of ~sys and of a sender already counted", after-before)
		}
	})
	// Through the loop: with the visit bound at 3, five senders cut room a's
	// set, and a message of a sixth rebuilds nothing.
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		onLoop(h, func(l *loop) { l.st.people.visits = 3 })
		for i := range 5 {
			id := strconv.Itoa(110 + i)
			c.Notify("message", strings.Replace(m(id, id, "a"), `"u"`, fmt.Sprintf(`"s%d"`, i), 1))
		}
		x := peopleLater(h)
		if x.complete("a") {
			t.Fatalf("room a is complete with the bound at 3 and 5 senders")
		}
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		c.Notify("message", strings.Replace(m("130", "130", "a"), `"u"`, `"s9"`, 1))
		peopleLater(h)
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after != before {
			t.Errorf("%d rebuilds for a sender of a room whose set the bound cut", after-before)
		}
	})
	src := peopleSrc{
		rooms:   []string{"a", "b", "c"},
		members: func(string) ([]store.Member, bool) { return nil, false },
		name:    func(store.Member) string { return "" },
		senders: func(r string, max int) ([]string, int) {
			n := min(max, 60)
			ids := make([]string, n)
			for i := range ids {
				ids[i] = r + strconv.Itoa(i)
			}
			return ids, n
		},
	}
	x := buildPeopleIn(src, MaxPeople, 100)
	if x.complete("b") || x.complete("c") || !x.complete("a") {
		t.Errorf("complete: a %v (60 of 100), b %v (cut), c %v (left out)", x.complete("a"), x.complete("b"), x.complete("c"))
	}
}

// C15 (B8): the per-room sets and the senders count against one limit of
// members visited, and a sender visit past it is left out.
func TestPeopleIndexMembersBounded(t *testing.T) {
	visited := 0
	src := peopleSrc{
		rooms:   []string{"a", "b", "c"},
		members: func(string) ([]store.Member, bool) { return nil, false },
		name:    func(store.Member) string { return "" },
		senders: func(r string, max int) ([]string, int) {
			n := min(max, 60)
			visited += n
			ids := make([]string, n)
			for i := range ids {
				ids[i] = r + strconv.Itoa(i)
			}
			return ids, n
		},
	}
	x := buildPeopleIn(src, MaxPeople, 100)
	if visited != 100 {
		t.Errorf("%d senders visited, want the limit 100", visited)
	}
	if !x.IsMember("a", "a0") || !x.IsMember("b", "b39") || x.IsMember("b", "b40") || x.IsMember("c", "c0") {
		t.Errorf("sets past the limit: %v", slices.Collect(func(yield func(string) bool) {
			for r, s := range x.rooms {
				if !yield(r + ":" + strconv.Itoa(len(s.ids))) {
					return
				}
			}
		}))
	}
}

// C20: membership.json's members, at each step, are the members the index
// counts for that room (see fxRun.checkIndex).
func TestPeopleIndexMembershipFixture(t *testing.T) {
	checks := runFixtureFile(t, "membership.json")
	if checks < 10 {
		t.Errorf("%d index checks, want one at every step with members", checks)
	}
}

// S6 (spec review): against a server without the rooms capability (history
// only, N6), messages arrive, their author counts as a member through the
// senders (B2), and a Post that mentions the author carries body.mentions.
func TestPeopleIndexMembersWithoutRoomsCapability(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(histOnly)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		hp := c.Take("history", "")
		c.Reply(hp.ID, `{"rooms":[{"room_id":"x","log_id":"5","title":"X"}],"messages":[`+m("110", "110", "x")+`],"more":false,"first_log_id":"5","last_log_id":"110","latest_log_id":"110","history_log_id":"1"}`)
		c.Notify("message", m("120", "120", "x")) // from u
		x := peopleLater(h)
		if !x.IsMember("x", "u") || x.IsMember("x", "nobody") {
			t.Fatalf("u wrote in a room of a server without rooms: counts %v; nobody counts %v", x.IsMember("x", "u"), x.IsMember("x", "nobody"))
		}
		if _, err := h.s.Send(Post{RoomID: "x", Text: "hi @u", Format: "markdown", Mentions: []string{"u"}}); err != nil {
			t.Fatal(err)
		}
		f := takePost(t, c, "hi @u")
		if want := `{"room_id":"x","body":{"text":"hi @u","format":"markdown","mentions":["u"]}}`; string(f.Params) != want {
			t.Errorf("params %s\nwant %s", f.Params, want)
		}
		c.Reply(f.ID, `{}`)
		h.cancel()
		h.runEnded()
	})
}

// N80: a public thread counts its direct parent's members only, not a
// grandparent's; a parent the client does not hold counts no one.
func TestN80_ThreadMentionsUseDirectParentOnly(t *testing.T) {
	x := NewPeopleIndexRooms(map[string][]Person{
		"top":    {{UserID: "gran"}},
		"mid":    {{UserID: "mum"}},
		"leaf":   {{UserID: "kid"}},
		"orphan": {{UserID: "solo"}},
	}, map[string]string{"mid": "top", "leaf": "mid", "orphan": "gone"})
	for _, c := range []struct {
		room, uid string
		want      bool
	}{
		{"leaf", "kid", true},
		{"leaf", "mum", true},   // the direct parent's member
		{"leaf", "gran", false}, // not the grandparent's
		{"mid", "gran", true},   // its own parent's
		{"orphan", "solo", true},
		{"orphan", "gran", false}, // a parent the client does not hold
		{"orphan", "mum", false},
	} {
		if got := x.IsMember(c.room, c.uid); got != c.want {
			t.Errorf("IsMember(%q, %q) = %v, want %v", c.room, c.uid, got, c.want)
		}
	}
}
