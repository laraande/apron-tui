package client

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// peopleLater is the session's people index once every change so far has
// had its second (B8: it may be PeopleEvery behind).
func peopleLater(h *harness) *PeopleIndex {
	synctest.Wait()
	time.Sleep(PeopleEvery + time.Millisecond)
	synctest.Wait()
	return h.s.People()
}

func peopleIDs(x *PeopleIndex) []string {
	var ids []string
	for _, p := range x.All() {
		ids = append(ids, p.UserID)
	}
	return ids
}

func nameIn(t *testing.T, x *PeopleIndex, uid string) string {
	t.Helper()
	p, ok := x.ByID(uid)
	if !ok {
		t.Fatalf("%s not in the index %v", uid, peopleIDs(x))
	}
	return p.Name
}

// C5 (B2): the index holds the members of joined and not-joined rooms
// with a member list, the memberships above the list, and nameOf's names
// (kept, else recorded); it is empty before a member list is held and at
// sign-out.
func TestPeopleIndexBuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		if n := h.s.People().Len(); n != 0 {
			t.Fatalf("%d people before any member list", n)
		}
		connect(t, c, `{"joined":[{"room_id":"pub","log_id":"4","members":[{"user_id":"zed","name":"Zed"},{"user_id":"ken","name":"Ken R"}]}],`+
			`"not_joined":[{"room_id":"far","members":[{"user_id":"mia","name":"Mia"}]}],`+
			`"users":[{"user_id":"ken","name":"Ken"}]}`, nil)
		waitFor[RoomsListed](h)
		x := peopleLater(h)
		if got, want := peopleIDs(x), []string{"ken", "mia", "zed"}; !slices.Equal(got, want) {
			t.Errorf("people %v, want %v", got, want)
		}

		// Kept name over the recorded one; recorded when none is kept.
		if n := nameIn(t, x, "ken"); n != "Ken" {
			t.Errorf("ken is %q", n)
		}
		if n := nameIn(t, x, "mia"); n != "Mia" {
			t.Errorf("mia is %q", n)
		}
		// C6: a rename, a join above the list, a leave.
		c.Notify("user", `{"new":{"user_id":"zed","name":"Zed Z"}}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"5","room_id":"pub","members":[{"user":{"user_id":"jo","name":"Jo"},"joined":true},{"user":{"user_id":"ken"},"joined":false}]}]}`)
		x = peopleLater(h)
		if n := nameIn(t, x, "zed"); n != "Zed Z" {
			t.Errorf("zed is %q after a rename", n)
		}
		if _, ok := x.ByID("jo"); !ok {
			t.Errorf("jo not found after a join: %v", peopleIDs(x))
		}
		if _, ok := x.ByID("ken"); ok {
			t.Errorf("ken found after a leave: %v", peopleIDs(x))
		}
		// A new listing replaces the members: pub's new complete list
		// leaves jo out and adds ned.
		c.Notify("room_update", `{"joined":[{"room_id":"pub","log_id":"6","latest_log_id":"6","members":[{"user_id":"zed","name":"Zed"},{"user_id":"ned","name":"Ned"}]}]}`)
		x = peopleLater(h)
		if _, ok := x.ByID("ned"); !ok {
			t.Errorf("ned not found after a listing: %v", peopleIDs(x))
		}
		if _, ok := x.ByID("jo"); ok {
			t.Errorf("jo found after a listing that left him out: %v", peopleIDs(x))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		// Sign-out empties it.
		s := &Session{}
		s.people.Store(&PeopleIndex{p: []indexed{{Person: Person{UserID: "a"}}}})
		st := &sessionState{people: peopleState{marked: true}}
		s.clearPeople(st)
		if s.People().Len() != 0 || st.people.marked {
			t.Errorf("not emptied: %d people, %+v", s.People().Len(), st.people)
		}
	})
}

// C4 (B1): the lookup by ID, then by name through sanitize.Ident, case
// ignored; a cleared name is found by ID only; an argument wider than
// MaxIdentWidth matches no name.
func TestPeopleIndexFind(t *testing.T) {
	long := ""
	for range 70 {
		long += "x"
	}
	ms := []store.Member{{UserID: "u_1"}, {UserID: "u_2"}, {UserID: "u_3"}, {UserID: "u_4"}, {UserID: "u_5"}, {UserID: "u_6"}, {UserID: "Bob"}}
	names := map[string]string{
		"u_1": "Bob Smith", "u_2": "bob\u200b  smith", "u_3": "", "u_4": "Carol\u200b", "u_5": long, "u_6": long + "y", "Bob": "Rob",
	}
	x := buildPeople([]string{"r"}, func(string) []store.Member { return ms }, func(m store.Member) string { return names[m.UserID] }, MaxPeople, MaxPeopleVisits)
	for _, tc := range []struct {
		arg  string
		want []string
	}{
		{"Bob", []string{"Bob"}},              // the ID wins over the name (Bob Smith is not Bob)
		{"u_3", []string{"u_3"}},              // a cleared name: by ID
		{"bob smith", []string{"u_1", "u_2"}}, // case ignored, zero-width and runs of space gone
		{"BOB SMITH", []string{"u_1", "u_2"}},
		{"carol", []string{"u_4"}},
		{"rob", []string{"Bob"}},
		{"", nil},
		{"nobody", nil},
		{long, nil},       // wider than MaxIdentWidth: no name
		{long + "y", nil}, // also when a name was cut the same
	} {
		f := x.Find(tc.arg)
		var got []string
		for _, p := range f.People {
			got = append(got, p.UserID)
		}
		if f.N != len(tc.want) || !slices.Equal(got, tc.want) {
			t.Errorf("Find(%q) = %d %v, want %v", tc.arg, f.N, got, tc.want)
		}
	}
	// The first MaxMatches only, the count of all.
	var many []store.Member
	for i := range 10 {
		many = append(many, store.Member{UserID: fmt.Sprintf("m%02d", i)})
	}
	y := buildPeople([]string{"r"}, func(string) []store.Member { return many }, func(store.Member) string { return "Sam" }, MaxPeople, MaxPeopleVisits)
	if f := y.Find("sam"); f.N != 10 || len(f.People) != MaxMatches || f.People[0].UserID != "m00" || f.People[2].UserID != "m02" {
		t.Errorf("Find(sam) = %+v", f)
	}
	if !y.Twin(Person{UserID: "m00", Name: "Sam"}) || x.Twin(Person{UserID: "u_4", Name: "Carol\u200b"}) {
		t.Errorf("twins: %v %v", y.Twin(Person{UserID: "m00", Name: "Sam"}), x.Twin(Person{UserID: "u_4", Name: "Carol"}))
	}
	var nilX *PeopleIndex
	if nilX.Find("a").N != 0 || nilX.Len() != 0 || nilX.Twin(Person{}) {
		t.Error("a nil index finds someone")
	}
}

// C14 (B8): the index holds MaxPeople people and one build visits
// MaxPeopleVisits members; a person in two rooms counts once, and what is
// left out is not found.
func TestPeopleIndexBounds(t *testing.T) {
	mk := func(from, n int) []store.Member {
		out := make([]store.Member, n)
		for i := range out {
			out[i] = store.Member{UserID: "u" + strconv.Itoa(from+i)}
		}
		return out
	}
	name := func(store.Member) string { return "" }
	// Past MaxPeople people: MaxPeople kept.
	rooms := map[string][]store.Member{"a": mk(0, MaxPeople), "b": mk(MaxPeople, 10)}
	x := buildPeople([]string{"a", "b"}, func(r string) []store.Member { return rooms[r] }, name, MaxPeople, MaxPeopleVisits)
	if x.Len() != MaxPeople {
		t.Errorf("%d people, want %d", x.Len(), MaxPeople)
	}
	if _, ok := x.ByID("u" + strconv.Itoa(MaxPeople)); ok {
		t.Error("a person past the limit is found")
	}
	// Past MaxPeopleVisits members, the same people again and again:
	// visits stop at the limit, so a person only in a later room is left out.
	same := mk(0, 1000)
	visited := 0
	var order []string
	for i := range MaxPeopleVisits/len(same) + 5 {
		order = append(order, "r"+strconv.Itoa(i))
	}
	order = append(order, "last")
	members := func(r string) []store.Member {
		if r == "last" {
			return []store.Member{{UserID: "late"}}
		}
		visited += len(same)
		return same
	}
	y := buildPeople(order, members, name, MaxPeople, MaxPeopleVisits)
	if _, ok := y.ByID("late"); ok {
		t.Error("a member past the visit limit is found")
	}
	if visited != MaxPeopleVisits {
		t.Errorf("%d members read, want the limit %d", visited, MaxPeopleVisits)
	}
	// One room larger than the limit: visits are cut inside it.
	big := map[string][]store.Member{"r": mk(0, MaxPeopleVisits+5000)}
	z := buildPeople([]string{"r"}, func(r string) []store.Member { return big[r] }, name, MaxPeople, MaxPeopleVisits)
	if z.Len() != MaxPeople {
		t.Errorf("%d people from one big room", z.Len())
	}
	w := buildPeople([]string{"r"}, func(r string) []store.Member { return big[r] }, name, MaxPeople+MaxPeopleVisits, 7)
	if w.Len() != 7 {
		t.Errorf("%d people with 7 visits", w.Len())
	}
	// The wait rule: a change at once the first time, later ones together
	// at the end of PeopleEvery, so many changes in a second make two builds.
	var p peopleState
	t0 := time.Unix(1000, 0)
	builds := 0
	for i := range 200 {
		now := t0.Add(time.Duration(i) * 4 * time.Millisecond) // 200 changes in 0.8 s
		build, wait := p.due(now, true)
		if build {
			builds++
			p.at = now
		} else if wait <= 0 || wait > PeopleEvery {
			t.Fatalf("wait %v", wait)
		}
	}
	end := p.at.Add(PeopleEvery)
	if build, _ := p.due(end, true); build {
		builds++
		p.at = end
	}
	if builds != 2 {
		t.Errorf("%d builds for 200 changes in a second, want 2", builds)
	}
	if build, wait := p.due(p.at.Add(time.Hour), false); build || wait != 0 {
		t.Errorf("nothing changed: build %v wait %v", build, wait)
	}
}

// C14: through the loop, many frames that change members within a second
// give at most two builds.
func TestPeopleIndexRebuildsOncePerSecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		synctest.Wait()
		var before int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		for i := range 50 {
			c.Notify("room_update", fmt.Sprintf(`{"users":[{"user_id":"ned","name":"Ned %d"}]}`, i))
		}
		synctest.Wait()
		x := peopleLater(h)
		var after int
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after-before > 2 || after == before {
			t.Errorf("%d builds for 50 frames in a second", after-before)
		}
		if n := nameIn(t, x, "ned"); n != "Ned 49" {
			t.Errorf("ned is %q, want the last", n)
		}
	})
}

// M3.3a2, B12: each index published is told to the UI, also by a rebuild
// the second held back, which no other event follows: an open `@` popup
// follows it with no key pressed (found by the code review).
func TestPeopleIndexPublishedEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		c.Notify("room_update", `{"users":[{"user_id":"ned","name":"Ned 1"}]}`) // built at once
		synctest.Wait()
		c.Notify("room_update", `{"users":[{"user_id":"ned","name":"Ned 2"}]}`) // held to the second's end
		synctest.Wait()
		drained := func() (n int) {
			for {
				select {
				case e := <-h.events:
					if _, ok := e.(PeopleIndexed); ok {
						n++
					}
				default:
					return n
				}
			}
		}
		if n := drained(); n != 1 {
			t.Errorf("%d PeopleIndexed for the rebuild at once, want 1", n)
		}
		time.Sleep(PeopleEvery + time.Millisecond)
		synctest.Wait()
		if n := drained(); n != 1 {
			t.Errorf("%d PeopleIndexed for the rebuild held back, want 1", n)
		}
		if n := nameIn(t, h.s.People(), "ned"); n != "Ned 2" {
			t.Errorf("ned is %q", n)
		}
	})
}

// C15 (B8): the UI's read answers while the loop is blocked.
func TestPeopleIndexNoWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		release := make(chan struct{})
		h.s.cmds <- func(*loop) { <-release }
		synctest.Wait() // the loop is inside the command
		got := make(chan Found, 1)
		go func() { got <- h.s.People().Find("ned") }()
		synctest.Wait()
		select {
		case f := <-got:
			if f.N != 1 {
				t.Errorf("found %+v", f)
			}
		default:
			t.Error("the read waited for the loop")
		}
		close(release)
	})
}

// The first rebuild is for the first member list, not for the kept users'
// first change at connect: the room list that follows is built at once
// (B8), not a second later (found by the hand check: /invite @Carol typed
// within a second of the start found no one).
func TestPeopleIndexFirstListAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, `{"joined":[{"room_id":"pub","log_id":"4","members":[{"user_id":"zed","name":"Zed"}]}]}`, nil)
		waitFor[RoomsListed](h)
		synctest.Wait() // no time passes
		if f := h.s.People().Find("zed"); f.N != 1 {
			t.Errorf("zed found %+v at once after the room list, want 1", f)
		}
	})
}

// B8: a change that waits for its rebuild when the connection ends is
// built at once, not at the next connection's first message, which
// backoff may hold off for minutes (found by the code review: a person
// added just before a drop was not found while offline).
func TestPeopleIndexBuiltAtDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		c.Notify("room_update", `{"memberships":[{"log_id":"201","room_id":"n","members":[{"user":{"user_id":"dana","name":"Dana"},"joined":true}]}]}`)
		synctest.Wait() // applied; its rebuild waits for the second's end
		if f := h.s.People().Find("dana"); f.N != 0 {
			t.Fatalf("dana found before the second's end: %+v (the test needs the wait)", f)
		}
		c.Close()
		synctest.Wait() // the session waits to reconnect; no time passes
		if f := h.s.People().Find("dana"); f.N != 1 {
			t.Errorf("dana found %+v while offline, want 1", f)
		}
	})
}

// DESIGN §9.10: a frame that changes no room record marks no rebuild, so
// a stream of the same room_update does not rebuild the index once a
// second (found by the spec review).
func TestPeopleIndexSameFrameNoRebuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		const frame = `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`
		c.Notify("room_update", frame)
		peopleLater(h)
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		for range 5 {
			c.Notify("room_update", frame)
			peopleLater(h)
		}
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after != before {
			t.Errorf("%d rebuilds for the same frame again", after-before)
		}
	})
}

// A program that stops builds no waiting change: nobody reads the index
// after Run returns, and a hostile server's long names could make the
// exit wait for the build (DESIGN §9.10; found by the re-check).
func TestPeopleIndexNotBuiltAtStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		c.Notify("room_update", `{"memberships":[{"log_id":"201","room_id":"n","members":[{"user":{"user_id":"dana","name":"Dana"},"joined":true}]}]}`)
		synctest.Wait() // applied; its rebuild waits for the second's end
		h.cancel()
		if err := <-h.done; err != nil {
			t.Logf("run ended with %v", err)
		}
		if f := h.s.People().Find("dana"); f.N != 0 {
			t.Errorf("dana found %+v after the stop: the waiting change was built", f)
		}
		if f := h.s.People().Find("ned"); f.N != 1 {
			t.Errorf("ned found %+v after the stop, want the earlier build", f)
		}
	})
}

// A sign-out with a change waiting leaves the index empty: the rooms go
// with the sign-out, the waiting change's people too.
func TestPeopleIndexEmptyAtSignOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		c.Notify("room_update", `{"memberships":[{"log_id":"201","room_id":"n","members":[{"user":{"user_id":"dana","name":"Dana"},"joined":true}]}]}`)
		synctest.Wait()
		c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`)
		_ = h.waitEnd(SignedOut)
		if all := h.s.People().All(); len(all) != 0 {
			t.Errorf("index after the sign-out: %v, want empty", peopleIDs(h.s.People()))
		}
	})
}

// DESIGN §4.6: a trim drops messages and no member list, so busy rooms
// that keep hitting the message limit mark no rebuild of the index; only
// a dropped room does (found by the second code review).
func TestPeopleIndexTrimNoRebuild(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(cfg *Config) {
			cfg.Limits = store.Limits{RoomMessages: 10, RoomMessagesKeep: 8, RoomMessagesMax: 20}
		})
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"ned","name":"Ned"}]}]}`)
		peopleLater(h)
		flood(h, c, "a", 101, 101) // its first sender is counted once (M3.3a1, B2)
		peopleLater(h)
		var before, after int
		onLoop(h, func(l *loop) { before = l.st.people.builds })
		flood(h, c, "a", 102, 140)
		peopleLater(h)
		inspect(h, func(s *store.Store) {
			if n := len(s.Homed("a")); n > 10 {
				t.Fatalf("%d messages kept: no trim, the test needs one", n)
			}
		})
		onLoop(h, func(l *loop) { after = l.st.people.builds })
		if after != before {
			t.Errorf("%d rebuilds for trims alone", after-before)
		}
	})
}

// C22 (a5 B11, N87): the index lists each member under the newest user_id
// of their account, before the people are de-duplicated: a member list
// that still holds a guest's old ID gives the person under the new one, a
// list that holds both gives one person, and you (the old ID of your own
// account) are listed under your new user_id, the one the UI compares with.
func TestN87_PeopleIndexUnderNewestUserID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, `{"joined":[`+
			`{"room_id":"a","log_id":"4","members":[{"user_id":"g_old","name":"Ada"},{"user_id":"bob","name":"Bob"},{"user_id":"ada","name":"Me"}]},`+
			`{"room_id":"b","log_id":"4","members":[{"user_id":"g_new","name":"Ada"},{"user_id":"g_old","name":"Ada"}]}]}`, nil)
		waitFor[RoomsListed](h)
		if got, want := peopleIDs(peopleLater(h)), []string{"ada", "bob", "g_new", "g_old"}; !slices.Equal(got, want) {
			t.Fatalf("before the notification: %v, want %v", got, want)
		}
		// A guest's old ID: under the new one; one person where a list
		// holds both.
		c.Notify("user", `{"new":{"user_id":"g_new","name":"Ada"},"old":{"user_id":"g_old"}}`)
		x := peopleLater(h)
		if got, want := peopleIDs(x), []string{"ada", "bob", "g_new"}; !slices.Equal(got, want) {
			t.Fatalf("after the guest's: %v, want %v", got, want)
		}
		if f := x.Find("Ada"); f.N != 1 || f.People[0].UserID != "g_new" {
			t.Errorf("Find Ada: %+v", f)
		}
		if _, ok := x.ByID("g_old"); ok {
			t.Errorf("g_old is listed")
		}
		// Your own old ID (a member list that still holds it): listed
		// under your new user_id.
		c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		x = peopleLater(h)
		if got, want := peopleIDs(x), []string{"ada2", "bob", "g_new"}; !slices.Equal(got, want) {
			t.Fatalf("after your own: %v, want %v", got, want)
		}
	})
}

// B8, B11: the newest user_id is one lookup per member, whatever the
// links a hostile server made: a ring of renames, a long chain, a self
// link. The build visits each member once and ends.
func TestN87_PeopleIndexLinksBounded(t *testing.T) {
	var k keptUsers
	const n = 1000
	for i := 0; i < n; i++ {
		k.renamed("u"+strconv.Itoa(i), "u"+strconv.Itoa(i+1))
	}
	k.renamed("u"+strconv.Itoa(n), "u0") // closes the ring
	k.renamed("u5", "u5")
	k.renamed("y", "z")
	k.renamed("x", "y")
	ms0 := []store.Member{{UserID: "x"}, {UserID: "y"}, {UserID: "z"}}
	ms := ms0
	for i := 0; i <= n; i++ {
		ms = append(ms, store.Member{UserID: "u" + strconv.Itoa(i)})
	}
	lookups := 0
	newest := func(id string) string { lookups++; return k.newest(id) }
	x := buildPeopleAs([]string{"r"}, func(string) []store.Member { return ms },
		func(m store.Member) string { return m.UserID }, newest, MaxPeople, MaxPeopleVisits)
	if lookups != len(ms) {
		t.Errorf("%d lookups for %d members", lookups, len(ms))
	}
	if x.Len() == 0 || x.Len() > len(ms) {
		t.Errorf("%d people", x.Len())
	}
	for id := range k.owner {
		if got := k.newest(id); k.newest(got) != got {
			t.Errorf("newest(%s) = %s is itself linked on to %s", id, got, k.newest(got))
		}
	}
}

// N87, N94, B11: each user_id is one hop from its account's newest one. The
// notifications of a connection arrive in order, so when Y became Z and
// then X becomes Y, another account took Y: X and Y are one, Z is on its
// own. An account that takes back an earlier user_id of its own is one.
func TestN94_NewestAfterAReusedOrTakenBackID(t *testing.T) {
	for _, tc := range []struct {
		what    string
		renames []string // "old new"
		want    map[string]string
	}{
		{"reused", []string{"Y Z", "X Y"}, map[string]string{"X": "Y", "Y": "Y", "Z": "Z"}},
		{"reused by an account with an earlier ID", []string{"Y Z", "W X", "X Y"}, map[string]string{"W": "Y", "X": "Y", "Y": "Y", "Z": "Z"}},
		{"the first of two reused", []string{"A B", "B C", "X A"}, map[string]string{"A": "A", "X": "A", "B": "C", "C": "C"}},
		{"taken back", []string{"A B", "B A"}, map[string]string{"A": "A", "B": "A"}},
		{"the first of two taken back", []string{"A B", "B C", "C A"}, map[string]string{"A": "A", "B": "A", "C": "A"}},
		{"the second of two taken back", []string{"A B", "B C", "C B"}, map[string]string{"A": "B", "B": "B", "C": "B"}},
	} {
		for _, kept := range []bool{false, true} { // waiting for a name, or named
			var k keptUsers
			for id := range tc.want {
				if kept {
					k.set(id, "N"+id)
				}
			}
			for _, r := range tc.renames {
				old, nu, _ := strings.Cut(r, " ")
				k.renamed(old, nu)
			}
			for id, want := range tc.want {
				if got := k.newest(id); got != want {
					t.Errorf("%s, kept %v: newest(%s) = %s, want %s", tc.what, kept, id, got, want)
				}
			}
			for id := range k.pend {
				if k.newest(id) == id {
					t.Errorf("%s: %s waits for a name, linked to no account", tc.what, id)
				}
			}
		}
	}
}

// B8, B11: a change of an id's newest user_id marks the index dirty (the
// kept users' seq moves), also when a link is taken out and the new one
// refused at maxOldIDs.
func TestN87_NewestChangeBumpsSeq(t *testing.T) {
	var k keptUsers
	for i := 0; i < maxOldIDs; i++ {
		k.renamed("o"+strconv.Itoa(i), "full")
	}
	k.renamed("mover", "small")
	if k.newest("mover") != "small" {
		t.Fatal("mover not linked to small")
	}
	before := k.seq
	k.renamed("mover", "full") // unlinked from small; full refuses it
	if k.newest("mover") != "mover" {
		t.Fatalf("mover is %s", k.newest("mover"))
	}
	if k.seq == before {
		t.Errorf("seq stays %d though mover's newest changed", before)
	}
}

// The name and the collision read of a mention in message text (slice
// M3.3a3, B5).
func TestPeopleNameOfAndShared(t *testing.T) {
	x := NewPeopleIndex([]Person{{UserID: "a", Name: "Alice"}, {UserID: "b", Name: "alice"}, {UserID: "c", Name: "Carol"}, {UserID: "d"}})
	for _, tc := range []struct {
		uid, name string
		shared    bool
	}{
		{"a", "Alice", true},
		{"b", "alice", true},
		{"c", "Carol", false},
		{"d", "", false},
		{"nobody", "", false},
	} {
		if got := x.NameOf(tc.uid); got != tc.name {
			t.Errorf("NameOf(%q) = %q, want %q", tc.uid, got, tc.name)
		}
		if got := x.NameShared(tc.uid); got != tc.shared {
			t.Errorf("NameShared(%q) = %v, want %v", tc.uid, got, tc.shared)
		}
	}
	var none *PeopleIndex
	if none.NameOf("a") != "" || none.NameShared("a") {
		t.Error("a nil index names or shares")
	}
}

// Before any index is built, People gives one value at each call, so that
// the UI's caches keyed by it hold across draws (M3.3a3 B7; found by the
// code review: a new empty index per call rendered every body with an `@`
// again at each draw).
func TestPeopleEmptyIsOneValue(t *testing.T) {
	s := &Session{}
	if a, b := s.People(), s.People(); a != b || a.Len() != 0 {
		t.Errorf("People before a build: %p and %p (%d people), want one empty index", a, b, a.Len())
	}
}

// M4.5a, B15: a name counts as another user's in a banner when it is that
// user's name or user_id as a banner shows it, a person's or that of one past the cap; a
// user's own never does.
func TestNameTakenInBanner(t *testing.T) {
	names := map[string]string{"a": "R&D", "b": "Ada", "c": "Q;A", "d": "Solo", "r&d": "Rod", "z;z": "", "k;k": "kk"}
	var ms []store.Member
	for _, uid := range []string{"a", "b", "c", "d", "k;k", "r&d", "z;z"} {
		ms = append(ms, store.Member{UserID: uid})
	}
	for _, people := range []int{7, 1} { // 1: the others are kept beside it
		x := buildPeople([]string{"r"}, func(string) []store.Member { return ms }, func(m store.Member) string { return names[m.UserID] }, people, 100)
		for _, tc := range []struct {
			name, uid string
			want      bool
		}{
			{"RD", "a", true}, {"Rod", "r&d", false}, {"zz", "evil", true}, {"zz", "z;z", false}, {"kk", "k;k", false}, {"kk", "evil", true}, {"RD", "evil", true}, {"RD", "b", true},
			{"QA", "c", false}, {"QA", "evil", true}, {"Ada", "evil", true}, {"Ada", "b", false},
			{"Solo", "d", false}, {"RDX", "evil", false},
		} {
			if got := x.NameTakenInBanner(tc.name, tc.uid); got != tc.want {
				t.Errorf("%d people: %q for %s: %v, want %v", people, tc.name, tc.uid, got, tc.want)
			}
		}
	}
	if (*PeopleIndex)(nil).NameTakenInBanner("RD", "a") {
		t.Error("no index: taken")
	}
}
