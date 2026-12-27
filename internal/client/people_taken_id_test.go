package client

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
)

// step is a frame of the server: its method and params.
type step struct{ method, params string }

// N94, N86: an ID that stood for a newer one and that another account now
// has does not count by the name messages under it record, however the
// client learned of it, until a user object names it. An account that takes
// back an earlier ID of its own does.
func TestN94_TakenOverIDTakesNoRecordedName(t *testing.T) {
	user := func(params string) step { return step{"user", params} }
	users := func(list string) step { return step{"room_update", `{"users":[` + list + `]}`} }
	member := func(log, joined string) step {
		return step{"room_update", `{"memberships":[{"log_id":"` + log + `","room_id":"b","members":[{"user":{"user_id":"guest_1"},"joined":` + joined + `}]}]}`}
	}
	left := user(`{"new":{"user_id":"alice2"},"old":{"user_id":"guest_1"}}`)
	leftNamed := user(`{"new":{"user_id":"alice2","name":"Al"},"old":{"user_id":"guest_1"}}`)
	noName := users(`{"user_id":"guest_1"}`)
	bobNamed := user(`{"new":{"user_id":"guest_1","name":"Bob"},"old":{"user_id":"bob"}}`)
	for _, tc := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"no old, not kept", []step{left, user(`{"new":{"user_id":"guest_1"}}`)}, ""},
		{"no old, then a complete object with no name", []step{leftNamed, user(`{"new":{"user_id":"guest_1"}}`), noName}, ""},
		{"old is the ID itself", []step{left, user(`{"new":{"user_id":"guest_1"},"old":{"user_id":"guest_1"}}`)}, ""},
		{"with a name", []step{left, bobNamed}, "Bob"},
		{"with a name, then a complete object with no name", []step{left, bobNamed, noName}, ""},
		{"with a name and no old, then none", []step{leftNamed, user(`{"new":{"user_id":"guest_1","name":"Bob"}}`), noName}, ""},
		{"then another ID change", []step{left, bobNamed, user(`{"new":{"user_id":"bob2"},"old":{"user_id":"guest_1"}}`), user(`{"new":{"user_id":"guest_1"}}`), noName}, ""},
		{"a live join, then it leaves", []step{left, member("102", "true"), member("103", "false")}, ""},
		{"a live join, then a name", []step{left, member("102", "true"), member("103", "false"), users(`{"user_id":"guest_1","name":"Bob"}`)}, "Bob"},
		{"taken back", []step{left, user(`{"new":{"user_id":"guest_1"},"old":{"user_id":"alice2"}}`)}, "Alice"},
		{"taken back with a name, then none", []step{left, user(`{"new":{"user_id":"guest_1","name":"Al"},"old":{"user_id":"alice2"}}`), noName}, "Alice"},
		{"taken back from a third ID", []step{left, user(`{"new":{"user_id":"alice3"},"old":{"user_id":"alice2"}}`), user(`{"new":{"user_id":"guest_1"},"old":{"user_id":"alice2"}}`)}, "Alice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("message", said("101", "101", "a", "guest_1", `"Alice"`))
				for _, s := range tc.steps {
					c.Notify(s.method, s.params)
				}
				x := peopleLater(h)
				if _, person := x.ByID("guest_1"); person || !x.IsMember("a", "guest_1") {
					t.Fatalf("the case is not built: guest_1 counts %v, as a person %v", x.IsMember("a", "guest_1"), person)
				}
				if got := x.NameOf("guest_1"); got != tc.want {
					t.Errorf("NameOf = %q, want %q", got, tc.want)
				}
			})
		})
	}
}

// N94: a sign-in's result names an ID as one that exists too.
func TestN94_SignedInIDTakesNoRecordedName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c.Notify("message", said("101", "101", "a", "ada", `"Alice"`))
		c.Notify("user", `{"you":{"user_id":"ada2","name":"Ada"},"old":{"user_id":"ada"}}`)
		c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "100", "1")))
		synctest.Wait()
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "101", "1")), nil) // as ada
		// Another account again, so that ada is not you, and ada's name goes.
		c.Notify("user", `{"you":{"user_id":"zed","name":"Zed"}}`)
		c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "101", "1")))
		c.Notify("room_update", `{"users":[{"user_id":"ada"}]}`)
		c.Notify("message", said("102", "102", "a", "ann", `"Ann"`))
		x := peopleLater(h)
		if _, person := x.ByID("ada"); person || !x.IsMember("a", "ada") {
			t.Fatalf("the case is not built: ada counts %v, as a person %v", x.IsMember("a", "ada"), person)
		}
		if got := x.NameOf("ada"); got != "" {
			t.Errorf("NameOf = %q, want none", got)
		}
	})
}

// N94: nor does a person of the index under such an ID count by the name an
// earlier membership records.
func TestN94_TakenOverIDTakesNoMembershipName(t *testing.T) {
	for _, taken := range []bool{false, true} {
		x := builtFrom(t, func(l *loop) {
			l.store.ApplyMembership(jsontext.Value(`{"log_id":"90","room_id":"b","members":[{"user":{"user_id":"guest_1","name":"Alice"},"joined":true}]}`))
			l.st.users.renamed("guest_1", "alice2")
			if taken {
				l.st.users.exists("guest_1")
			} else {
				l.st.users.unlink("guest_1")
			}
		})
		want := "Alice"
		if taken {
			want = ""
		}
		if p, ok := x.ByID("guest_1"); !ok || p.Name != want {
			t.Errorf("taken over %v: %+v (a person %v), want the name %q", taken, p, ok, want)
		}
	}
}

// N94: the mark stays when the kept users are trimmed and when the account
// that took the ID over is removed.
func TestN94_TakenOverMarkStays(t *testing.T) {
	for _, tc := range []struct {
		name string
		then func(k *keptUsers)
		want string
	}{
		{"trimmed", func(k *keptUsers) { k.drop("guest_1") }, ""},
		{"removed", func(k *keptUsers) { k.forget("guest_1") }, ""},
		{"removed under a newer ID", func(k *keptUsers) { k.renamed("guest_1", "bob2"); k.forget("bob2") }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := builtFrom(t, func(l *loop) {
				k := &l.st.users
				k.renamed("guest_1", "alice2")
				k.exists("guest_1")
				k.set("guest_1", "Bob")
				tc.then(k)
			}, said("101", "101", "b", "guest_1", `"Alice"`))
			if got := x.NameOf("guest_1"); got != tc.want || !x.IsMember("b", "guest_1") {
				t.Errorf("NameOf = %q, want %q", got, tc.want)
			}
		})
	}
}

// N94: when the account that took an ID over is removed, the next one to have
// the ID does not count by the first account's messages either.
func TestN94_NextHolderTakesNoRecordedName(t *testing.T) {
	left := `{"new":{"user_id":"alice2"},"old":{"user_id":"guest_1"}}`
	bob := `{"new":{"user_id":"guest_1","name":"Bob"},"old":{"user_id":"bob"}}`
	next := `{"new":{"user_id":"guest_1"}}`
	alice := said("101", "101", "a", "guest_1", `"Alice"`)
	for _, tc := range []struct {
		name  string
		steps []step
		want  string
	}{
		{"removed under a newer ID", []step{{"user", `{"new":{"user_id":"bob2"},"old":{"user_id":"guest_1"}}`}, {"user", `{"new":{},"old":{"user_id":"bob2"}}`}, {"user", next}}, ""},
		{"removed under the ID, the message comes again", []step{{"user", `{"new":{},"old":{"user_id":"guest_1"}}`}, {"user", next}, {"message", alice}}, ""},
		{"then a name", []step{{"user", `{"new":{},"old":{"user_id":"guest_1"}}`}, {"user", `{"new":{"user_id":"guest_1","name":"Cy"}}`}, {"message", alice}}, "Cy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("message", alice)
				c.Notify("user", left)
				c.Notify("user", bob)
				for _, s := range tc.steps {
					c.Notify(s.method, s.params)
				}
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

// N94: an ID that stands for one account, and that a user notification
// names as the old one of another, was taken over unseen: the messages under
// it do not name the other. An account that moves among its own IDs keeps
// counting by the messages under each.
func TestN94_TakeoverSeenAtTheNextIDChange(t *testing.T) {
	to := func(nu, name, old string) step {
		if name != "" {
			name = `,"name":"` + name + `"`
		}
		return step{"user", `{"new":{"user_id":"` + nu + `"` + name + `},"old":{"user_id":"` + old + `"}}`}
	}
	says := func(id, uid, name string) step { return step{"message", said(id, id, "a", uid, `"`+name+`"`)} }
	noName := func(uid string) step { return step{"room_update", `{"users":[{"user_id":"` + uid + `"}]}`} }
	alice := says("101", "guest_1", "Alice")
	left := to("alice2", "", "guest_1")
	for _, tc := range []struct {
		name  string
		steps []step
		uid   string // counted, by the name want
		want  string
		taken string // the IDs marked
	}{
		{"another account's", []step{alice, left, to("bob2", "", "guest_1")}, "bob2", "", "guest_1"},
		{"repeated", []step{alice, left, to("bob2", "", "guest_1"), to("bob2", "", "guest_1")}, "bob2", "", "guest_1"},
		{"its own newer messages", []step{alice, left, to("bob2", "", "guest_1"), says("102", "bob2", "Bob")}, "bob2", "Bob", "guest_1"},
		{"its own older messages", []step{says("100", "bob2", "Bob"), alice, left, to("bob2", "", "guest_1")}, "bob2", "Bob", "guest_1"},
		{"with a name", []step{alice, left, to("bob2", "Bob", "guest_1")}, "bob2", "Bob", "guest_1"},
		{"with a name, then none", []step{alice, left, to("bob2", "Bob", "guest_1"), noName("bob2")}, "bob2", "", "guest_1"},
		{"then taken back", []step{alice, left, to("bob2", "", "guest_1"), to("guest_1", "", "bob2")}, "guest_1", "", "guest_1"},
		{"to an ID of a third account", []step{alice, left, says("102", "carol", "Carol"), to("carol2", "", "carol"), to("carol", "", "guest_1")}, "carol", "", "carol guest_1"},
		{"the first account's own", []step{alice, says("102", "alice2", "Al"), left, to("bob2", "", "guest_1")}, "alice2", "Al", "guest_1"},

		{"a chain", []step{alice, left, to("alice3", "", "alice2")}, "alice3", "Alice", ""},
		{"a chain, each repeated", []step{alice, left, left, to("alice3", "", "alice2"), to("alice3", "", "alice2")}, "alice3", "Alice", ""},
		{"a chain with a name, then none", []step{alice, to("alice2", "Al", "guest_1"), to("alice3", "Al", "alice2"), noName("alice3")}, "alice3", "Alice", ""},
		{"and back", []step{alice, left, to("guest_1", "", "alice2")}, "guest_1", "Alice", ""},
		{"and back, then on", []step{alice, left, to("guest_1", "", "alice2"), to("alice3", "", "guest_1")}, "alice3", "Alice", ""},
		{"back and forth", []step{alice, left, to("guest_1", "", "alice2"), left}, "alice2", "Alice", ""},
		{"back from the third ID", []step{alice, left, to("alice3", "", "alice2"), to("guest_1", "", "alice3")}, "guest_1", "Alice", ""},
		{"back, the second ID named old", []step{alice, left, says("102", "alice2", "Al"), to("alice3", "", "alice2"), to("guest_1", "", "alice2")}, "guest_1", "Al", ""},
		{"an earlier change repeated", []step{alice, left, to("alice3", "", "alice2"), left}, "alice2", "Alice", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				for _, s := range tc.steps {
					c.Notify(s.method, s.params)
				}
				x := peopleLater(h)
				if _, person := x.ByID(tc.uid); person || !x.IsMember("a", tc.uid) {
					t.Fatalf("the case is not built: %s counts %v, as a person %v", tc.uid, x.IsMember("a", tc.uid), person)
				}
				if got := x.NameOf(tc.uid); got != tc.want {
					t.Errorf("NameOf(%s) = %q, want %q", tc.uid, got, tc.want)
				}
				onLoop(h, func(l *loop) {
					if got := strings.Join(slices.Sorted(maps.Keys(l.st.users.taken.m)), " "); got != tc.taken {
						t.Errorf("marked %q, want %q", got, tc.taken)
					}
				})
			})
		})
	}
}

// N94: the marks are bounded in number and in bytes: the oldest go first,
// and an ID longer than the bound gets none.
func TestN94_TakenOverMarksBound(t *testing.T) {
	check := func(t *testing.T, k *keptUsers) {
		t.Helper()
		n := 0
		for id := range k.taken.m {
			n += len(id)
		}
		if len(k.taken.m) > maxTakenIDs || n > maxTakenBytes || k.taken.bytes != n || len(k.taken.order) != len(k.taken.m) {
			t.Fatalf("%d marks (%d in order), %d bytes, counted %d", len(k.taken.m), len(k.taken.order), n, k.taken.bytes)
		}
	}
	take := func(k *keptUsers, id string) {
		k.renamed(id, "n"+id)
		k.exists(id)
	}
	t.Run("number", func(t *testing.T) {
		var k keptUsers
		for i := range maxTakenIDs + 10 {
			take(&k, strconv.Itoa(i))
			take(&k, strconv.Itoa(i)) // again: one mark
		}
		check(t, &k)
		if k.taken.m["9"] || !k.taken.m["10"] || len(k.taken.m) != maxTakenIDs {
			t.Errorf("%d marks; the ninth %v, the tenth %v", len(k.taken.m), k.taken.m["9"], k.taken.m["10"])
		}
	})
	t.Run("bytes", func(t *testing.T) {
		var k keptUsers
		long := strings.Repeat("i", maxTakenBytes/4)
		for i := range 10 {
			take(&k, strconv.Itoa(i)+long)
			check(t, &k)
		}
		if !k.taken.m["9"+long] || k.taken.m["0"+long] {
			t.Error("the oldest did not go first")
		}
		take(&k, strings.Repeat("i", maxTakenBytes+1))
		check(t, &k)
		take(&k, "after")
		check(t, &k)
	})
}
