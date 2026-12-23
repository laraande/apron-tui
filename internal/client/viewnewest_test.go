package client

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// N87: a RoomView says which of the users its rows show (authors, quoted
// authors, reactors) are earlier user_ids of an account, with the newest
// one, and no others. A link that changes no name sends the view again.
func TestN87_RoomViewNewest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		say := func(id int, from, more string) {
			n := strconv.Itoa(id)
			c.Notify("message", `{"message_id":"`+n+`","log_id":"`+n+`","room_id":"a","from":{"user_id":"`+from+`","name":"N"},"body":{"text":"x"}`+more+`}`)
		}
		c.Notify("room_update", `{"users":[{"user_id":"g1","name":"Ada"},{"user_id":"g2","name":"Bo"},{"user_id":"g3","name":"Cy"},{"user_id":"zoe","name":"Ada"},{"user_id":"bo","name":"Bo"},{"user_id":"cy","name":"Cy"}]}`)
		say(101, "g1", "")
		say(102, "dan", `,"reply_to":{"message_id":"101"}`)
		c.Notify("reactions", `{"log_id":"103","message_id":"102","room_id":"a","reactions":[{"from":{"user_id":"g2"},"emojis":["👍"]}]}`)
		if v := seenView(t, h, "a"); len(v.Newest) != 0 {
			t.Fatalf("before a link: %v", v.Newest)
		}
		link := func(old, nu, name string) {
			c.Notify("user", `{"new":{"user_id":"`+nu+`","name":"`+name+`"},"old":{"user_id":"`+old+`"}}`)
		}
		want := func(what string, w map[string]string) {
			t.Helper()
			if v := seenView(t, h, "a"); !maps.Equal(v.Newest, w) {
				t.Errorf("%s: %v, want %v", what, v.Newest, w)
			}
		}
		link("g1", "zoe", "Ada") // the name both had
		want("an author", map[string]string{"g1": "zoe"})
		link("g2", "bo", "Bo")
		link("g3", "cy", "Cy") // no row shows g3
		want("and a reactor", map[string]string{"g1": "zoe", "g2": "bo"})
		link("zoe", "zoe2", "Ada") // one hop from each to the newest
		want("a second new ID", map[string]string{"g1": "zoe2", "g2": "bo"})
		// Another account that has zoe and only posts stays linked too: the
		// accepted gap of N94 (docs/DESIGN.md §9.10).
		say(104, "zoe", "")
		want("a message under it", map[string]string{"g1": "zoe2", "g2": "bo", "zoe": "zoe2"})
	})
}

// N87: a quoted author counts where the view lacks the quoted message's
// own row (here of another room).
func TestN87_NewestOfQuotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		h.s.Watch("a")
		c.Notify("room_update", `{"joined":[`+roomRec("b", "100", "1")+`]}`)
		hr := c.Take("history", `{"room_id":"b","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"b","from":{"user_id":"g1","name":"Ada"},"body":{"text":"x"}}`)
		c.Notify("message", `{"message_id":"102","log_id":"102","room_id":"a","from":{"user_id":"dan"},"body":{"text":"y"},"reply_to":{"message_id":"101"}}`)
		c.Notify("user", `{"new":{"user_id":"zoe","name":"Ada"},"old":{"user_id":"g1"}}`)
		if v := seenView(t, h, "a"); !maps.Equal(v.Newest, map[string]string{"g1": "zoe"}) {
			t.Errorf("a quoted author: %v", v.Newest)
		}
	})
}

// N94: a user_id that stands for a newer one is no longer linked once the
// server names it as an account that exists, in a user notification (as
// another account's new user_id too) or as a live joiner, with the same
// name too: the two are told apart. A leave, a users object and the
// account's own next change keep the link.
func TestN94_EarlierUserIDReused(t *testing.T) {
	linked := map[string]string{"alice": "alice2"}
	for what, tc := range map[string]struct {
		method, params string
		want           map[string]string
	}{
		"new":             {"user", `{"new":{"user_id":"alice","name":"Alice"}}`, nil},
		"new, no name":    {"user", `{"new":{"user_id":"alice","status":"online"}}`, nil},
		"new with old":    {"user", `{"new":{"user_id":"alice","name":"Alice"},"old":{"user_id":"guest_9"}}`, nil},
		"taken back":      {"user", `{"new":{"user_id":"alice","name":"Alice"},"old":{"user_id":"alice2"}}`, nil},
		"you with old":    {"user", `{"you":{"user_id":"alice","name":"Alice"},"old":{"user_id":"ada"}}`, nil},
		"a live joiner":   {"room_update", `{"memberships":[{"log_id":"102","room_id":"a","members":[{"user":{"user_id":"alice","name":"Alice"},"joined":true}]}]}`, nil},
		"a leave":         {"room_update", `{"memberships":[{"log_id":"102","room_id":"a","members":[{"user":{"user_id":"alice","name":"Alice"},"joined":false}]}]}`, linked},
		"a users object":  {"room_update", `{"users":[{"user_id":"alice","name":"Alice"}]}`, linked},
		"the newest ID":   {"user", `{"new":{"user_id":"alice2","name":"Alice"}}`, linked},
		"linked again":    {"user", `{"new":{"user_id":"alice2","name":"Alice"},"old":{"user_id":"alice"}}`, linked},
		"another account": {"user", `{"new":{"user_id":"bo","name":"Alice"}}`, linked},
	} {
		t.Run(what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				h.s.Watch("a")
				c.Notify("room_update", `{"users":[{"user_id":"alice","name":"Alice"}]}`)
				c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"alice","name":"Alice"},"body":{"text":"x"}}`)
				c.Notify("user", `{"new":{"user_id":"alice2","name":"Alice"},"old":{"user_id":"alice"}}`)
				if v := seenView(t, h, "a"); !maps.Equal(v.Newest, linked) {
					t.Fatalf("linked: %v", v.Newest)
				}
				c.Notify(tc.method, tc.params)
				read := seenView // the change alone sends the view
				if tc.want != nil {
					read = lastView // nothing changed: ask for it
				}
				if v := read(t, h, "a"); !maps.Equal(v.Newest, tc.want) {
					t.Errorf("%v, want %v", v.Newest, tc.want)
				}
			})
		})
	}
}

// lastNewest is the Newest of the room's view, asked for, which must show a
// message from each of from.
func lastNewest(t *testing.T, h *harness, room string, from ...string) map[string]string {
	t.Helper()
	v := lastView(t, h, room)
	for _, uid := range from {
		if !slices.ContainsFunc(v.Rows, func(r ViewRow) bool { return r.Kind == store.RowMessage && r.Msg.From == uid }) {
			t.Fatalf("no message from %s in %+v", uid, v.Rows)
		}
	}
	return v.Newest
}

func sayAs(c *fakeserver.Conn, id int, from string) {
	n := strconv.Itoa(id)
	c.Notify("message", `{"message_id":"`+n+`","log_id":"`+n+`","room_id":"a","from":{"user_id":"`+from+`","name":"Alice"},"body":{"text":"x"}}`)
}

const (
	keepAlice = `{"users":[{"user_id":"alice","name":"Alice"}]}`
	linkAlice = `{"new":{"user_id":"alice2","name":"Alice"},"old":{"user_id":"alice"}}`
)

// N94: an account that changes its user_id to one another account gave up
// is linked to that ID, not on to the first account's newest one.
func TestN94_ReusedIDTakesItsOwnLinks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", keepAlice)
		sayAs(c, 101, "alice")
		sayAs(c, 102, "guest_9")
		c.Notify("user", linkAlice)
		sayAs(c, 103, "alice2")
		c.Notify("user", `{"new":{"user_id":"alice","name":"Alice"},"old":{"user_id":"guest_9"}}`)
		want := map[string]string{"guest_9": "alice"}
		if got := lastNewest(t, h, "a", "alice", "alice2", "guest_9"); !maps.Equal(got, want) {
			t.Errorf("%v, want %v", got, want)
		}
	})
}

// N94: a user_id you become with no old, or with an old that was not yours,
// is no longer another account's earlier one.
func TestN94_YouTakeAReusedID(t *testing.T) {
	for what, params := range map[string]string{
		"no old":           `{"you":{"user_id":"alice","name":"Alice"}}`,
		"old is not yours": `{"you":{"user_id":"alice","name":"Alice"},"old":{"user_id":"guest_9"}}`,
	} {
		t.Run(what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("room_update", keepAlice)
				c.Notify("user", linkAlice)
				c.Notify("user", params)
				rl := c.Take("room_list", "")
				c.ReplyError(rl.ID, -32601, "unsupported") // the pane shows rows again (N84)
				sayAs(c, 101, "alice")
				if got := lastNewest(t, h, "a", "alice"); len(got) != 0 {
					t.Errorf("%v, want no link", got)
				}
			})
		})
	}
}

// N94: the links outlive a connection, so the user_id a sign-in gives you is
// no longer another account's earlier one.
func TestN94_SignedInUnderAReusedID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"ada2","name":"Ada"},"old":{"user_id":"ada"}}`)
		c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "100", "1")))
		synctest.Wait()
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil) // as ada
		sayAs(c, 101, "ada")
		sayAs(c, 102, "ada2")
		synctest.Wait()
		if f, ok := c.TryTake("history", ""); ok {
			c.Reply(f.ID, page("", "", false, "100", "1"))
		}
		if got := lastNewest(t, h, "a", "ada", "ada2"); len(got) != 0 {
			t.Errorf("%v, want no link", got)
		}
	})
}

// N94: a live membership ends the link only when it is newer than what the
// store holds for the user in that room: a record delivered again, or late,
// is the first account's own. A record of several members is no join: a server
// lists every current member in one before it discards history (§4.3.3).
func TestN94_JoinerNewerThanHeld(t *testing.T) {
	linked := map[string]string{"alice": "alice2"}
	member := func(uid, joined string) string {
		return `{"user":{"user_id":"` + uid + `","name":"Alice"},"joined":` + joined + `}`
	}
	record := func(log string, members ...string) string {
		return `{"log_id":"` + log + `","room_id":"a","members":[` + strings.Join(members, ",") + `]}`
	}
	list := func(latest string) string {
		return `{"joined":[{"room_id":"a","log_id":"1","latest_log_id":"` + latest + `","history_log_id":"1","members":[{"user_id":"alice","name":"Alice"},{"user_id":"bo"}]}]}`
	}
	update := func(records ...string) string { return `{"memberships":[` + strings.Join(records, ",") + `]}` }
	own := update(record("101", member("alice", "true")))
	for what, tc := range map[string]struct {
		before, after string
		want          map[string]string
	}{
		"its own join again":            {own, own, linked},
		"its own join late":             {own, update(record("99", member("alice", "true"))), linked},
		"a newer join, still listed":    {own, update(record("103", member("alice", "true"))), nil},
		"a join after a leave":          {own, update(record("103", member("alice", "false")), record("104", member("alice", "true"))), nil},
		"a join as old as the list":     {list("100"), update(record("100", member("alice", "true"))), linked},
		"a join newer than the list":    {list("100"), update(record("103", member("alice", "true"))), nil},
		"a join with the list it is in": {own, strings.TrimSuffix(list("103"), "}") + `,` + update(record("103", member("alice", "true")))[1:], nil},
		"several members":               {own, update(record("103", member("bo", "true"), member("alice", "true"))), linked},
		"every member (§4.3.3)":         {list("100"), update(record("103", member("ada", "true"), member("alice", "true"), member("bo", "true"))), linked},
		"a record for each of two":      {own, update(record("103", member("bo", "true")), record("104", member("alice", "true"))), nil},
		"several members, it leaves":    {own, update(record("103", member("alice", "false"), member("bo", "true"))), linked},
		"several members, again":        {update(record("101", member("bo", "true"), member("alice", "true"))), update(record("101", member("bo", "true"), member("alice", "true"))), linked},
	} {
		t.Run(what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("room_update", tc.before)
				sayAs(c, 102, "alice")
				c.Notify("user", linkAlice)
				if got := lastNewest(t, h, "a", "alice"); !maps.Equal(got, linked) {
					t.Fatalf("linked: %v", got)
				}
				c.Notify("room_update", tc.after)
				if got := lastNewest(t, h, "a", "alice"); !maps.Equal(got, tc.want) {
					t.Errorf("%v, want %v", got, tc.want)
				}
			})
		})
	}
}

// N94, N87: when another account changes its user_id to one the first gave
// up, and the notification leaves the name out (§3.3.3: it did not change),
// the ID takes that account's kept name, not the first one's; so do the
// rooms named after their people. A name that is there applies, and an
// account that takes back an ID of its own keeps its name.
func TestN94_ReusedIDTakesTheNameOfOld(t *testing.T) {
	const first = `{"user_id":"alice","name":"Alice"}`
	for what, tc := range map[string]struct {
		users, notice string
		want          map[string]string // "-" for no name in Names
		dm            string            // the name of alice in the room named after her
	}{
		"new": {`,{"user_id":"bob","name":"Bob"}`, `{"new":{"user_id":"alice"},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "Bob", "alice2": "Alice", "bob": "Bob"}, "Bob"},
		"new, old's name cleared": {`,{"user_id":"bob","name":""}`, `{"new":{"user_id":"alice"},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "", "alice2": "Alice", "bob": ""}, ""},
		"new, old's name absent": {`,{"user_id":"bob"}`, `{"new":{"user_id":"alice"},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "-", "alice2": "Alice", "bob": "-"}, ""},
		"new, old not kept": {``, `{"new":{"user_id":"alice"},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "-", "alice2": "Alice", "bob": "-"}, ""},
		"new, a name": {`,{"user_id":"bob","name":"Bob"}`, `{"new":{"user_id":"alice","name":"Bo"},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "Bo", "alice2": "Alice", "bob": "Bo"}, "Bo"},
		"new, an empty name": {`,{"user_id":"bob","name":"Bob"}`, `{"new":{"user_id":"alice","name":""},"old":{"user_id":"bob"}}`,
			map[string]string{"alice": "", "alice2": "Alice", "bob": ""}, ""},
		"new, taken back": {`,{"user_id":"bob","name":"Bob"}`, `{"new":{"user_id":"alice"},"old":{"user_id":"alice2"}}`,
			map[string]string{"alice": "Alice", "alice2": "Alice", "bob": "Bob"}, "Alice"},
		"you": {`,{"user_id":"ada","name":"Ada"}`, `{"you":{"user_id":"alice"},"old":{"user_id":"ada"}}`,
			map[string]string{"alice": "Ada", "alice2": "Alice", "ada": "Ada"}, ""},
		"you, your name absent": {`,{"user_id":"ada"}`, `{"you":{"user_id":"alice"},"old":{"user_id":"ada"}}`,
			map[string]string{"alice": "", "alice2": "Alice", "ada": ""}, ""},
		"you as new": {`,{"user_id":"ada","name":"Ada"}`, `{"new":{"user_id":"alice"},"old":{"user_id":"ada"}}`,
			map[string]string{"alice": "Ada", "alice2": "Alice", "ada": "Ada"}, ""},
		"you, a name": {`,{"user_id":"ada","name":"Ada"}`, `{"you":{"user_id":"alice","name":"A"},"old":{"user_id":"ada"}}`,
			map[string]string{"alice": "A", "alice2": "Alice", "ada": "A"}, ""},
	} {
		t.Run(what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("room_update", `{"joined":[{"room_id":"dm","log_id":"90","latest_log_id":"90","history_log_id":"90","private":true,"members":[{"user_id":"ada"},`+first+`]}],"users":[`+first+tc.users+`]}`)
				c.Notify("user", linkAlice)
				synctest.Wait()
				collect(h)
				c.Notify("user", tc.notice)
				synctest.Wait()
				if f, ok := c.TryTake("room_list", ""); ok {
					c.ReplyError(f.ID, -32601, "unsupported") // you changed: the pane shows rows again (N84)
				} else if what != "new, taken back" {
					r, _ := lastRoom(collect(h), "dm")
					if r.People == nil || !slices.Equal(r.People.Others, []Person{{"alice", tc.dm}}) {
						t.Errorf("the room named after alice: %+v, want %q", r.People, tc.dm)
					}
				}
				id := 101
				for uid := range tc.want {
					sayAs(c, id, uid)
					id++
				}
				got := lastView(t, h, "a").Names
				for uid, want := range tc.want {
					if n, ok := got[uid]; ok != (want != "-") || ok && n != want {
						t.Errorf("%s is %q (named %v), want %q", uid, n, ok, want)
					}
				}
			})
		})
	}
}

// N94: an earlier user_id named as an account that exists takes no later
// name of the account it stood for, and waits for none.
func TestN94_ReusedUserIDKeepsItsName(t *testing.T) {
	var k keptUsers
	k.set("alice", "Alice")
	k.renamed("alice", "alice2")
	k.renamed("mo", "mo2") // neither named yet
	k.exists("alice")
	k.exists("mo")
	k.exists("nobody")
	k.set("alice2", "Al")
	k.set("mo2", "Mo")
	if got, _ := k.name("alice"); got != "Alice" {
		t.Errorf("alice kept as %q", got)
	}
	if got, ok := k.name("mo"); ok || len(k.pend) != 0 {
		t.Errorf("mo kept as %q (%v), %d waiting", got, ok, len(k.pend))
	}
}
