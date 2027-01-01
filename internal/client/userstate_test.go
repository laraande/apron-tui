package client

import (
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The status, roles and seen of slice M4.4a1 (docs/briefs/M4.4a1.md, B1-B8;
// docs/DESIGN.md §4.3).

// kept is what is kept of uid, as a line: status, seen and roles, "?" for
// none known.
func (k *keptUsers) line(uid string) string {
	m := k.more[uid]
	status, roles := "?", "?"
	if m.hasStatus {
		status = strconv.Quote(m.status)
	}
	if m.hasRoles {
		roles = fmt.Sprint(m.roles)
	}
	return fmt.Sprintf("%s %d %s", status, m.seen, roles)
}

// obj is the user object raw as a frame's users give it.
func obj(t *testing.T, raw string) userObj {
	t.Helper()
	got := decodeUsers([]jsontext.Value{jsontext.Value(raw)})
	if len(got) != 1 {
		t.Fatalf("%s: %d objects", raw, len(got))
	}
	return got[0]
}

// C2, C3 (B1-B3; spec 4.5.2): a complete object replaces all three, another
// changes what it carries, a field of the wrong type is as if left out, and
// seen is taken only with offline.
func TestKeptStatusRolesSeen(t *testing.T) {
	const base = `{"user_id":"bob","name":"Bob","status":"offline","seen":"40","roles":["a","b"]}`
	for _, tc := range []struct {
		name     string
		complete bool
		then     []string
		want     string
	}{
		{"as sent", false, nil, `"offline" 40 [a b]`},
		{"name only", false, []string{`{"name":"B"}`}, `"offline" 40 [a b]`},
		{"an empty status is a value", false, []string{`{"status":""}`}, `"" 0 [a b]`},
		{"a null status", false, []string{`{"status":null}`}, `"" 0 [a b]`},
		{"empty roles clear", false, []string{`{"roles":[]}`}, `"offline" 40 []`},
		{"null roles clear", false, []string{`{"roles":null}`}, `"offline" 40 []`},
		{"wrong types", false, []string{`{"status":5,"roles":["x",1],"seen":9}`}, `"offline" 40 [a b]`},
		{"roles of the wrong type", false, []string{`{"roles":"x","status":"idle"}`}, `"idle" 0 [a b]`},
		{"a complete one without them", true, []string{`{"name":"Bob"}`}, `? 0 ?`},
		{"offline without seen stays", false, []string{`{"status":"offline"}`}, `"offline" 40 [a b]`},
		{"a complete offline without seen", true, []string{`{"status":"offline"}`}, `"offline" 0 ?`},
		{"seen that is no log_id", false, []string{`{"status":"offline","seen":"x"}`}, `"offline" 40 [a b]`},
		{"seen alone", false, []string{`{"seen":"90"}`}, `"offline" 40 [a b]`},
		{"seen with another status", false, []string{`{"status":"online","seen":"90"}`}, `"online" 0 [a b]`},
		{"offline, online, offline", false, []string{`{"status":"online"}`, `{"status":"offline"}`}, `"offline" 0 [a b]`},
		{"a new seen", false, []string{`{"status":"offline","seen":"90"}`}, `"offline" 90 [a b]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var k keptUsers
			k.replace(obj(t, base).User)
			for _, raw := range tc.then {
				u := obj(t, `{"user_id":"bob",`+raw[1:])
				if tc.complete {
					k.replace(u.User)
				} else {
					k.merge(u.User)
				}
			}
			if got := k.line("bob"); got != tc.want {
				t.Errorf("kept %s, want %s", got, tc.want)
			}
		})
	}
	// A bad name drops no other field.
	u := obj(t, `{"user_id":"bob","name":7,"status":"dnd"}`)
	if !u.badName || u.Status.V != "dnd" {
		t.Errorf("%+v", u)
	}
}

// B2, B3 (§3.3.1, §4.5.2): a complete object that says offline without a valid
// seen clears the one held, and a user frame that does so leaves it.
func TestKeptSeenOfflineWithoutOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		for _, tc := range []struct{ name, method, params, want string }{
			{"complete", "room_update", `{"users":[{"user_id":"bob","status":"offline"}]}`, `"offline" 0 ?`},
			{"complete, seen invalid", "room_update", `{"users":[{"user_id":"bob","status":"offline","seen":"x"}]}`, `"offline" 0 ?`},
			{"complete, seen of the wrong type", "room_update", `{"users":[{"user_id":"bob","status":"offline","seen":9}]}`, `"offline" 0 ?`},
			{"complete, a new seen", "room_update", `{"users":[{"user_id":"bob","status":"offline","seen":"90"}]}`, `"offline" 90 ?`},
			{"user frame", "user", `{"new":{"user_id":"bob","status":"offline"}}`, `"offline" 40 ?`},
			{"user frame, seen invalid", "user", `{"new":{"user_id":"bob","status":"offline","seen":"x"}}`, `"offline" 40 ?`},
		} {
			c.Notify("room_update", `{"users":[{"user_id":"bob","status":"offline","seen":"40"}]}`)
			c.Notify(tc.method, tc.params)
			synctest.Wait()
			onLoop(h, func(l *loop) {
				if got := l.st.users.line("bob"); got != tc.want {
					t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
				}
			})
		}
	})
}

// C2 (B2): from users, members[] and a user frame; a recorded object and a
// joiner's change none; a field of the wrong type in a user frame leaves the
// name and the others.
func TestKeptStatusSources(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		line := func(uid string) (out string) {
			synctest.Wait()
			onLoop(h, func(l *loop) {
				name, _ := l.st.users.name(uid)
				out = name + " " + l.st.users.line(uid)
			})
			return out
		}
		want := func(step, uid, w string) {
			t.Helper()
			if got := line(uid); got != w {
				t.Errorf("%s: %s is %s, want %s", step, uid, got, w)
			}
		}
		c.Notify("room_update", `{"users":[{"user_id":"bob","name":"Bob","status":"idle","roles":["bot"]},{"user_id":"cy","name":9,"status":"dnd"}]}`)
		want("users", "bob", `Bob "idle" 0 [bot]`)
		want("users, a bad name", "cy", ` "dnd" 0 ?`)
		c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"200","latest_log_id":"200","members":[{"user_id":"bob","status":"dnd"}]}]}`)
		want("members", "bob", `Bob "dnd" 0 [bot]`)
		c.Notify("user", `{"new":{"user_id":"bob","name":"Robert","status":7,"roles":["x"]}}`)
		want("user frame", "bob", `Robert "dnd" 0 [x]`)
		c.Notify("message", `{"message_id":"201","log_id":"201","room_id":"r","from":{"user_id":"bob","status":"online"},"body":{"text":"hi"}}`)
		want("recorded", "bob", `Robert "dnd" 0 [x]`)
		c.Notify("room_update", `{"memberships":[{"log_id":"202","room_id":"r","members":[{"user":{"user_id":"bob","name":"Rob","status":"online","roles":["z"]},"joined":true}]}]}`)
		want("joiner", "bob", `Rob "dnd" 0 [x]`)
		// C4 (B4): an object about you changes your roles, and your status
		// is the one you chose.
		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"Ada","status":"offline","roles":["admin"]}]}`)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			if l.st.statusKnown {
				t.Errorf("your status came from a complete object: %q", l.st.status)
			}
			if got := l.st.users.line("ada"); got != `? 0 [admin]` {
				t.Errorf("kept of you %s", got)
			}
		})
		c.Notify("user", `{"you":{"user_id":"ada","status":"invisible"}}`)
		want("your chosen status", "ada", `Ada ? 0 [admin]`)
		c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"203","latest_log_id":"203","members":[{"user_id":"ada","status":"offline","seen":"9"}]}]}`)
		want("you in members", "ada", `Ada ? 0 [admin]`)
		c.Notify("user", `{"new":{"user_id":"ada2","status":"invisible"},"old":{"user_id":"ada"}}`)
		want("your new ID", "ada2", `Ada ? 0 [admin]`)
	})
}

// B2: each field of a user frame and of a joiner is read on its own.
func TestKeptStatusWrongTypes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		want := func(step, w string) {
			t.Helper()
			synctest.Wait()
			onLoop(h, func(l *loop) {
				name, _ := l.st.users.name("bob")
				if got := name + " " + l.st.users.line("bob"); got != w {
					t.Errorf("%s: %s, want %s", step, got, w)
				}
			})
		}
		c.Notify("user", `{"new":{"user_id":"bob","name":"Bob","status":"online"}}`)
		c.Notify("user", `{"new":{"user_id":"bob","status":"offline","seen":"90","avatar":5}}`)
		want("avatar", `Bob "offline" 90 ?`)
		c.Notify("user", `{"new":{"user_id":"bob","status":"idle","name":5}}`)
		want("name", `Bob "idle" 0 ?`)
		c.Notify("room_update", `{"memberships":[{"log_id":"202","room_id":"r","members":[{"user":{"user_id":"bob","name":"Rob","status":7,"roles":"x","avatar":1},"joined":true}]}]}`)
		want("joiner", `Rob "idle" 0 ?`)
		// One joiner with a wrong type drops no other's name.
		for i, bad := range []string{
			`{"user":{"user_id":"x","name":5},"joined":true}`,
			`{"user":7,"joined":true}`,
			`{"user":{"user_id":7},"joined":true}`,
			`{"user":{"user_id":"x"},"joined":"yes"}`,
			`{}`,
		} {
			name := "Rob" + strconv.Itoa(i)
			c.Notify("room_update", fmt.Sprintf(`{"memberships":[{"log_id":"%d","room_id":"r","members":[{"user":{"user_id":"bob","name":%q},"joined":true},%s]}]}`, 203+i, name, bad))
			want(bad, name+` "idle" 0 ?`)
		}
		if n, ok := keptNames(h)["x"]; ok {
			t.Errorf("x kept as %q", n)
		}
		c.Notify("room_update", `{"memberships":[{"log_id":"210","room_id":"r","members":[{"user":{"user_id":"bob","name":"Gone"},"joined":false}]}]}`)
		want("one who left", `Rob4 "idle" 0 ?`)
	})
}

// B4 (spec 4.5.2): your status is never kept as another's, whatever gives
// it: the sign-in's you, a name change's, a status change's, and a user_id of
// yours that was held as another user's.
func TestKeptStatusNeverYours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, statusServer, false, `{"user_id":"ada","name":"Ada","status":"dnd","roles":["a"]}`)
		want := func(step, uid, w string) {
			t.Helper()
			synctest.Wait()
			onLoop(h, func(l *loop) {
				if got := l.st.users.line(uid); got != w {
					t.Errorf("%s: %s, want %s", step, got, w)
				}
			})
		}
		want("sign-in", "ada", `? 0 [a]`)
		if _, err := h.s.SetName("Bea"); err != nil {
			t.Fatal(err)
		}
		c.Reply(c.Take("me", `{"name":"Bea"}`).ID, `{"you":{"user_id":"ada","name":"Bea","status":"dnd","roles":["b"]}}`)
		want("name change", "ada", `? 0 [b]`)
		h.s.SetStatus(StatusDND)
		c.Reply(c.Take("me", `{"status":"dnd"}`).ID, `{"you":{"user_id":"ada","name":"Bea","status":"dnd","roles":["c"]}}`)
		want("status change", "ada", `? 0 [c]`)
		c.Notify("user", `{"new":{"user_id":"ada2","status":"offline","seen":"40","roles":["d"]}}`)
		want("another user's", "ada2", `"offline" 40 [d]`)
		c.Notify("user", `{"new":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		want("your new ID", "ada2", `? 0 [d]`)
	})
}

// B4 (spec 4.5.2, 4.5.4): another account on the same connection drops what
// was kept of everyone's status, the previous one's chosen one too; a new
// user_id of the same account keeps it.
func TestKeptStatusAnotherAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"new":{"user_id":"bob","status":"dnd","roles":["x"]}}`)
		c.Notify("user", `{"you":{"user_id":"ada","status":"invisible"}}`)
		check := func(step, bob string) {
			t.Helper()
			synctest.Wait()
			onLoop(h, func(l *loop) {
				if got := l.st.users.line("bob"); got != bob {
					t.Errorf("%s: bob %s, want %s", step, got, bob)
				}
				for _, uid := range []string{"ada", "ada2", "zed"} {
					if l.st.users.more[uid].hasStatus {
						t.Errorf("%s: %s has a status", step, uid)
					}
				}
			})
		}
		c.Notify("user", `{"you":{"user_id":"ada2","status":"invisible"},"old":{"user_id":"ada"}}`)
		check("the same account", `"dnd" 0 [x]`)
		c.Notify("user", `{"you":{"user_id":"zed","status":"invisible"}}`)
		check("another account", `? 0 [x]`)
	})
}

// B7, B6: past the limit of users, one whom a member list holds under an
// earlier user_id goes after the strangers, with their state.
func TestKeptStatusTrimUnderEarlierID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"200","latest_log_id":"200","members":[{"user_id":"old"}]}]}`)
		c.Notify("user", `{"new":{"user_id":"new","name":"N","status":"online","roles":["admin"]},"old":{"user_id":"old"}}`)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := range MaxUsers {
				l.st.users.merge(proto.User{UserID: "u" + strconv.Itoa(i), Status: proto.Some("online")})
			}
			l.capUsers()
			if got := l.st.users.line("new"); got != `"online" 0 [admin]` || l.st.users.newest("old") != "new" {
				t.Errorf("the member's state after a trim: %s", got)
			}
			if l.st.users.count() > MaxUsers {
				t.Errorf("%d users", l.st.users.count())
			}
		})
	})
}

// C5 (B5; spec 4.5.4): at a sign-in the statuses and seen go, roles stay.
func TestKeptStatusDroppedAtSignIn(t *testing.T) {
	var k keptUsers
	k.replace(obj(t, `{"user_id":"bob","status":"offline","seen":"40","roles":["a"]}`).User)
	k.replace(obj(t, `{"user_id":"cy","status":"online"}`).User)
	k.dropStatuses()
	if got := k.line("bob"); got != `? 0 [a]` {
		t.Errorf("bob %s", got)
	}
	if _, ok := k.more["cy"]; ok || k.count() != 2 {
		t.Errorf("cy is still held: %v, %d users", k.more["cy"], k.count())
	}
}

// B5, B7: dropping the statuses at a sign-in is no change of a user, so the
// least recently changed still go first at a trim (DESIGN 4.6).
func TestKeptStatusSignInKeepsOrder(t *testing.T) {
	var k keptUsers
	const n = 200
	for i := range n {
		k.merge(proto.User{UserID: "u" + strconv.Itoa(i), Status: proto.Some("online"), Roles: proto.Some([]string{"a"})})
	}
	was := k.changedAt("u7")
	k.dropStatuses()
	if got := k.changedAt("u7"); got != was {
		t.Errorf("u7 changed at %d, %d before", got, was)
	}
	for i := 1; i < n; i++ {
		if k.changedAt("u"+strconv.Itoa(i-1)) >= k.changedAt("u"+strconv.Itoa(i)) {
			t.Fatalf("u%d is not before u%d", i-1, i)
		}
	}
	if got := k.line("u7"); got != `? 0 [a]` || k.bytes != moreBytes(&k) {
		t.Errorf("u7 %s, %d bytes", got, k.bytes)
	}
}

// C6 (B6; N87, N94): a new user_id keeps the three, a taken over one has
// none of the first account's, a removed account has none.
func TestKeptStatusFollowsAccount(t *testing.T) {
	set := func(k *keptUsers, raw string) { k.merge(obj(t, raw).User) }
	var k keptUsers
	set(&k, `{"user_id":"guest","status":"offline","seen":"40","roles":["a"]}`)
	set(&k, `{"user_id":"amy","status":"offline"}`)
	k.renamed("guest", "amy")
	if got := k.line("amy"); got != `"offline" 40 [a]` {
		t.Errorf("renamed %s", got)
	}
	if _, ok := k.more["guest"]; ok {
		t.Error("kept under the old ID too")
	}
	// The old ID's object says nothing of the account.
	set(&k, `{"user_id":"guest","status":"dnd"}`)
	if k.line("amy") != `"offline" 40 [a]` || k.line("guest") != `? 0 ?` {
		t.Errorf("after the old ID's object: %s, %s", k.line("amy"), k.line("guest"))
	}
	// Another account takes the old ID over.
	k.existsAs("guest", "zed")
	if got := k.line("guest"); got != `? 0 ?` {
		t.Errorf("taken over %s", got)
	}
	// A status given by the new object is not overwritten.
	set(&k, `{"user_id":"ann","status":"","roles":[]}`)
	k.renamed("amy", "ann")
	if got := k.line("ann"); got != `"" 0 []` {
		t.Errorf("second rename %s", got)
	}
	k.forget("ann")
	if len(k.more) != 0 || k.count() != 0 {
		t.Errorf("after removal %v, %d", k.more, k.count())
	}
}

// moreBytes is a fresh count of what k.bytes sums.
func moreBytes(k *keptUsers) int {
	n := freshBytes(k)
	for uid, m := range k.more {
		n += len(uid) + m.size()
	}
	return n
}

// N203, C7 (B7): the first 16 roles that are not "" are kept, in order, and a
// role and a status are cut at 256 bytes, at a character's start.
func TestN203_KeptRolesAndStatusCut(t *testing.T) {
	var k keptUsers
	long := strings.Repeat("é", 150) // 300 bytes
	roles := []string{"", long}
	for i := range 17 {
		roles = append(roles, "r"+strconv.Itoa(i))
	}
	k.merge(proto.User{UserID: "a", Status: proto.Some("x" + long), Roles: proto.Some(roles)})
	m := k.more["a"]
	if m.status != "x"+long[:254] {
		t.Errorf("status %q", m.status)
	}
	if want := append([]string{long[:256]}, roles[2:17]...); !slices.Equal(m.roles, want) {
		t.Errorf("roles %q, want %q", m.roles, want)
	}
}

// C7 (B7): the limits of users and bytes hold for users of whom only a state
// is kept.
func TestKeptStatusBounds(t *testing.T) {
	l := &loop{st: &sessionState{}}
	u := &l.st.users
	check := func(step string) {
		t.Helper()
		if u.count() > MaxUsers || u.bytes > MaxUserBytes {
			t.Errorf("%s: %d users, %d bytes", step, u.count(), u.bytes)
		}
		if want := moreBytes(u); u.bytes != want {
			t.Errorf("%s: total %d bytes, a fresh count %d", step, u.bytes, want)
		}
	}
	for i := range 60_000 {
		u.merge(proto.User{UserID: "u" + strconv.Itoa(i), Status: proto.Some("online")})
		if i%100 == 0 {
			l.capUsers()
		}
	}
	l.capUsers()
	check("users")
	big := slices.Repeat([]string{strings.Repeat("r", 256)}, 16)
	for i := range 10_000 { // 40 MiB of roles
		u.merge(proto.User{UserID: "r" + strconv.Itoa(i), Roles: proto.Some(big)})
		if i%100 == 0 {
			l.capUsers()
		}
	}
	l.capUsers()
	check("roles")
	// A name and a state of one user count it once.
	before := u.count()
	u.set("r9999", "R")
	if u.count() != before {
		t.Errorf("a name added a user: %d, %d before", u.count(), before)
	}
	u.forget("r9999")
	if u.count() != before-1 {
		t.Errorf("a removal left %d, %d before", u.count(), before)
	}
	check("forgot")
}

// C8 (B8): a user known by a status alone shows under the name they had,
// and 1,000 changes of status build no people index and send no room.
func TestKeptStatusChangesNothingElse(t *testing.T) {
	var k keptUsers
	k.merge(proto.User{UserID: "a", Status: proto.Some("online")})
	if _, ok := k.name("a"); ok {
		t.Error("kept for a name")
	}
	if _, ok := k.shownName("a", "me"); ok || k.absent("a") || k.seq != 0 {
		t.Errorf("shown %v, absent %v, seq %d", ok, k.absent("a"), k.seq)
	}
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"p","log_id":"200","latest_log_id":"200","private":true,"members":[{"user_id":"bob"}]}]}`)
		time.Sleep(2 * PeopleEvery)
		collect(h)
		builds := func() (n int) {
			synctest.Wait()
			onLoop(h, func(l *loop) { n = l.st.people.builds })
			return n
		}
		before := builds()
		for i := range 1000 {
			c.Notify("user", fmt.Sprintf(`{"new":{"user_id":"bob","status":"s%d","seen":"%d","roles":["r%d"]}}`, i, i+1, i))
		}
		time.Sleep(2 * PeopleEvery)
		events := collect(h)
		if _, ok := lastRoom(events, "p"); ok {
			t.Error("the room was sent again")
		}
		if got := builds(); got != before {
			t.Errorf("%d builds of the people index, %d before", got, before)
		}
	})
}

// Any bytes as a user object: decodeUsers and cleanNotice never panic and
// read it alike, a notice that decodes is the same after cleanNotice, and the
// total of bytes kept equals a fresh count.
func FuzzUserObjects(f *testing.F) {
	for _, raw := range []string{
		`{"user_id":"bob","name":"Bob","avatar":"a","status":"offline","seen":"40","roles":["a",""],"ext":{"x":1}}`,
		`{"user_id":"bob","name":5,"avatar":[],"status":{},"seen":9,"roles":"x"}`,
		`{"user_id":"bob","name":null,"avatar":null,"status":null,"seen":null,"roles":null}`,
		`{"user_id":"bob","status":5,"status":"idle","roles":["x",1],"roles":["y"]}`,
		`{"user_id":"bob","name":"\ud800","status":"\ud800","roles":["\udc00"]}`,
		"{\"user_id\":\"bob\",\"status\":\"\xff\"}",
		`{"user_id":7,"status":"idle"}`, `{}`, `null`, `[]`, `{"user_id":"bob"`, ``,
	} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		decode := func(params jsontext.Value) (proto.User, error) {
			n, err := proto.DecodeParams[proto.UserNotice](proto.Frame{Params: params})
			if err != nil || n.New == nil {
				return proto.User{}, err
			}
			u := *n.New
			u.Ext, u.Avatar = nil, proto.Opt[string]{} // not kept
			return u, nil
		}
		params := jsontext.Value(`{"new":` + raw + `}`)
		before, err := decode(params)
		after, cleanErr := decode(cleanNotice(params))
		if err == nil && (cleanErr != nil || !reflect.DeepEqual(before, after)) {
			t.Fatalf("%+v became %+v, %v", before, after, cleanErr)
		}
		var k keptUsers
		for _, o := range decodeUsers([]jsontext.Value{jsontext.Value(raw)}) {
			if params.IsValid(noticeOpts) && (cleanErr != nil || !reflect.DeepEqual(o.User, after)) {
				t.Fatalf("decodeUsers %+v, a notice %+v, %v", o.User, after, cleanErr)
			}
			k.merge(o.User)
			k.replace(o.User)
			if got, want := k.bytes, moreBytes(&k); got != want {
				t.Fatalf("%d bytes, a fresh count %d", got, want)
			}
		}
	})
}
