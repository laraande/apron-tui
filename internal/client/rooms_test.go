package client

import (
	"reflect"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The room list tells the UI each room's title, parent, private flag, and
// whether the session tracks it (§4.2, §4.2.4; slice M2.2c's sidebar).
// N80: a parent_room_id that is not a valid id, or the room's own, is no
// parent to show, but the room is still a thread to the session: direct,
// not tracked, so the sidebar shows no … for it.
func TestN80_RoomsListedCarryParentAndPrivate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(
			`{"room_id":"ops","log_id":"1","title":"Ops"}`,
			`{"room_id":"t1","log_id":"2","title":"deploy","parent_room_id":"ops"}`,
			`{"room_id":"p","log_id":"3","private":true}`,
			`{"room_id":"self","log_id":"4","parent_room_id":"self"}`,
			`{"room_id":"bad","log_id":"5","parent_room_id":"has space"}`,
		), nil)
		got := waitFor[RoomsListed](h)
		// p is untitled and private: named after its people (N85), who
		// are not known without members.
		if p := got.Joined[2].People; p == nil || p.Known || len(p.Others) != 0 {
			t.Errorf("p's people %+v", p)
		}
		got.Joined[2].People = nil
		want := []Room{
			{ID: "ops", Title: "Ops", Tracked: true},
			{ID: "t1", Title: "deploy", Parent: "ops"},
			{ID: "p", Private: true, Tracked: true},
			{ID: "self"},
			{ID: "bad"},
		}
		if got.Partial || !slices.Equal(got.Joined, want) {
			t.Errorf("listed %+v, want %+v", got.Joined, want)
		}
	})
}

// roomsIn is the rooms of a RoomList.
func roomsIn(rl RoomList) []Room {
	var out []Room
	for _, r := range rl.Rooms {
		out = append(out, r.Room)
	}
	return out
}

// lastRoom is room id as the last RoomList among evs that holds it sent
// it, and whether one did.
func lastRoom(evs []Event, id string) (Room, bool) {
	var r Room
	found := false
	for _, rl := range eventsOf[RoomList](evs) {
		for _, x := range rl.Rooms {
			if x.ID == id {
				r, found = x.Room, true
			}
		}
	}
	return r, found
}

// A room_update reaches the UI as a RoomList, with the rooms as stored
// after it (§4.2.3); a frame with no room in it sends nothing.
func TestRoomsUpdated(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"101","title":"T","parent_room_id":"a","private":true},{"room_id":"x","log_id":"102","title":"X"}],"updated":[`+roomRec("a", "100", "1")+`]}`)
		got := waitFor[RoomList](h)
		if !slices.Equal(roomsIn(got), []Room{{ID: "a", Title: "A", Tracked: true}, {ID: "t", Title: "T", Parent: "a", Private: true}, {ID: "x", Title: "X", Tracked: true}}) {
			t.Errorf("updated %+v", got)
		}
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		if got := waitFor[RoomList](h); slices.ContainsFunc(got.Rooms, func(r RoomRow) bool { return r.ID == "a" }) {
			t.Errorf("left %+v", got)
		}
		c.Notify("room_update", `{"users":[{"user_id":"u"}]}`)
		c.Notify("room_update", `{"updated":[{"room_id":"t","log_id":"102","title":"T2","parent_room_id":"x"}]}`)
		if got := waitFor[RoomList](h); !slices.ContainsFunc(got.Rooms, func(r RoomRow) bool { return r.ID == "t" && r.Title == "T2" }) {
			t.Errorf("an update without rooms sent an event; next %+v", got)
		}
	})
}

// Room.Description is the record's description, "" for none and for a
// member of the wrong type, and a room_update updated changes it (slice
// M3.2a3, C13).
func TestRoomDescription(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(
			`{"room_id":"ops","log_id":"1","title":"Ops","description":"pager rota"}`,
			`{"room_id":"none","log_id":"2","title":"None"}`,
			// A description of the wrong type, before the other members,
			// leaves them read (the title, the lock).
			`{"room_id":"odd","log_id":"3","description":7,"title":"Odd","private":true}`,
		), nil)
		got := waitFor[RoomsListed](h)
		var descs []string
		for _, r := range got.Joined {
			descs = append(descs, r.Description)
		}
		if !slices.Equal(descs, []string{"pager rota", "", ""}) {
			t.Errorf("descriptions %q", descs)
		}
		if odd := got.Joined[2]; odd.Title != "Odd" || !odd.Private {
			t.Errorf("a wrong-typed description lost the record's other fields: %+v", odd)
		}
		c.Notify("room_update", `{"updated":[{"room_id":"ops","log_id":"4","title":"Ops","description":"on call"}]}`)
		var r Room
		for range 5 { // earlier lists of the first listing may come first
			rl := waitFor[RoomList](h)
			if r, _ = lastRoom([]Event{rl}, "ops"); r.Description == "on call" {
				break
			}
		}
		if r.Description != "on call" {
			t.Errorf("updated %+v", r)
		}
	})
}

// Each completed recovery sends RoomRecovered (the sidebar's … until a
// room has recovered once, docs/DESIGN.md §4.5), after a reconnect too.
func TestRoomRecovered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","before":"100"}`)
		c.Reply(hr.ID, page("", "", false, "100", "1"))
		if got := waitFor[RoomRecovered](h); got.RoomID != "a" {
			t.Errorf("recovered %+v", got)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		if got := waitFor[RoomRecovered](h); got.RoomID != "a" {
			t.Errorf("after a reconnect: %+v", got)
		}
	})
}

// N39 in room_update: a room in both joined and left is left. It is not
// reported joined, and the session does not track it (it started a
// recovery for a room nobody shows). The RoomList that leaves it out is
// TestN39_LeftWinsInRoomUpdateRoomList's: here the rooms do not change,
// so none is sent.
func TestN39_LeftWinsInRoomUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"y","log_id":"101","title":"Y"}],"left":[{"room_id":"y"}]}`)
		collect(h)
		onLoop(h, func(l *loop) {
			if l.tracked("y") != nil {
				t.Error("y is tracked")
			}
		})
		noRequest(t, c, "history")
	})
}

// A room whose record the store refuses (an invalid log_id) keeps the
// listing's title (the M2.2c code review: it showed only its room_id).
func TestRoomTitleWhenStoreRefusesRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"ops","log_id":"x","title":"Ops"}`), nil)
		if got := waitFor[RoomsListed](h); len(got.Joined) != 1 || got.Joined[0].Title != "Ops" {
			t.Errorf("listed %+v", got.Joined)
		}
	})
}

// N85: a top-level private room carries its members other than you, for
// the UI to name it after them when its title shows nothing, as the web
// client does: the names come from the listing's users, else the members'
// objects, else nothing (the UI shows the user_id). A thread and a public
// room do not. A membership renames the room. Every user's name is kept
// (slice M2.4f1 B1), bo's from dm's members.
func TestN85_PeopleOfUntitledPrivateRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, `{"joined":[`+
			`{"room_id":"dm","log_id":"1","private":true,"members":[{"user_id":"ada"},{"user_id":"ken"},{"user_id":"bo","name":"Bo"}]},`+
			`{"room_id":"me","log_id":"2","private":true,"members":[{"user_id":"ada"}]},`+
			`{"room_id":"named","log_id":"3","private":true,"title":"Ops","members":[{"user_id":"ada"},{"user_id":"zed"}]},`+
			`{"room_id":"pub","log_id":"4","members":[{"user_id":"ada"},{"user_id":"zed"}]},`+
			`{"room_id":"thr","log_id":"5","private":true,"parent_room_id":"named","members":[{"user_id":"ada"}]}`+
			`],"users":[{"user_id":"ken","name":"Ken"},{"user_id":"zed","name":"Zed"},{"user_id":"ada","name":"Ada"}]}`, nil)
		got := waitFor[RoomsListed](h)
		people := map[string]*People{}
		for _, r := range got.Joined {
			people[r.ID] = r.People
		}
		if p := people["dm"]; p == nil || !p.Known || !reflect.DeepEqual(p.Others, []Person{{"bo", "Bo"}, {"ken", "Ken"}}) {
			t.Errorf("dm %+v", p)
		}
		if p := people["me"]; p == nil || !p.Known || len(p.Others) != 0 {
			t.Errorf("me %+v", p)
		}
		if p := people["named"]; p == nil || !reflect.DeepEqual(p.Others, []Person{{"zed", "Zed"}}) {
			t.Errorf("named %+v", p)
		}
		for _, id := range []string{"pub", "thr"} {
			if people[id] != nil {
				t.Errorf("%s is named after people: %+v", id, people[id])
			}
		}
		onLoop(h, func(l *loop) {
			kept := map[string]string{}
			for uid, u := range l.st.users.m {
				kept[uid] = u.name
			}
			if !reflect.DeepEqual(kept, map[string]string{"ken": "Ken", "ada": "Ada", "zed": "Zed", "bo": "Bo"}) {
				t.Errorf("names kept %v", kept)
			}
		})
		c.Notify("room_update", `{"memberships":[{"log_id":"9","room_id":"me","members":[{"user":{"user_id":"cy","name":"Cy"},"joined":true}]}]}`)
		up, ok := lastRoom(collect(h), "me")
		if !ok || up.People == nil || !reflect.DeepEqual(up.People.Others, []Person{{"cy", "Cy"}}) {
			t.Errorf("after a membership %+v", up)
		}
	})
}

// N85: the frames apron-go/10 sends when Ken makes an untitled private
// room with you, adds Mal, and leaves, with the room's recovery in
// between: the name follows each membership, Mal at the end.
func TestN85_MembersFollowMemberships(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"r1","log_id":"1006","private":true,"latest_log_id":"1008","history_log_id":"1006","members":[{"user_id":"ada","status":"online"},{"user_id":"ken","status":"online"}]}],"memberships":[{"log_id":"1008","room_id":"r1","members":[{"user":{"user_id":"ada","name":"Ada"},"joined":true}]}],"users":[{"user_id":"ada","name":"Ada"},{"user_id":"ken","name":"Ken"}]}`)
		// The room is recovered: its history holds the creation and both
		// joins.
		hr := c.Take("history", "")
		c.Reply(hr.ID, `{"rooms":[{"room_id":"r1","log_id":"1006","private":true}],"memberships":[{"log_id":"1007","room_id":"r1","members":[{"user":{"user_id":"ken","name":"Ken"},"joined":true}]},{"log_id":"1008","room_id":"r1","members":[{"user":{"user_id":"ada","name":"Ada"},"joined":true}]}],"messages":[],"more":false,"first_log_id":"1006","last_log_id":"1008","latest_log_id":"1008","history_log_id":"1006"}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"1510","room_id":"r1","members":[{"user":{"user_id":"mal","name":"Mal"},"joined":true}]}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"2011","room_id":"r1","members":[{"user":{"user_id":"ken","name":"Ken"},"joined":false}]}]}`)
		r1, _ := lastRoom(collect(h), "r1")
		last := r1.People
		if last == nil || !reflect.DeepEqual(last.Others, []Person{{"mal", "Mal"}}) {
			t.Errorf("last people %+v", last)
		}
	})
}

// N85: the kept current name wins over the one a membership recorded
// (§3.3.1); a user notification about another member renames the room,
// also under a new user_id; memberships in a catch-up page re-send a room
// whose record lists no members (found by the code review).
func TestN85_NamesFollowUsers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"r1","log_id":"1006","latest_log_id":"1006","history_log_id":"1006","private":true,"members":[{"user_id":"ada"},{"user_id":"ken","name":"Ken L"}]}],"users":[{"user_id":"ken","name":"Ken"}]}`)
		room := "r1"
		others := func() []Person {
			r, _ := lastRoom(collect(h), room)
			p := r.People
			if p == nil {
				return nil
			}
			return p.Others
		}
		if got := others(); !reflect.DeepEqual(got, []Person{{"ken", "Ken"}}) {
			t.Errorf("joined: %+v", got)
		}
		c.Notify("user", `{"new":{"user_id":"ken","name":"Kenneth"}}`)
		if got := others(); !reflect.DeepEqual(got, []Person{{"ken", "Kenneth"}}) {
			t.Errorf("after a rename: %+v", got)
		}
		c.Notify("user", `{"new":{"user_id":"kenji","name":"Kenji"},"old":{"user_id":"ken"}}`)
		if got := others(); !reflect.DeepEqual(got, []Person{{"ken", "Kenji"}}) {
			t.Errorf("after a new user_id: %+v", got)
		}
		room = "r2"
		c.Notify("room_update", `{"joined":[{"room_id":"r2","log_id":"1006","latest_log_id":"1010","history_log_id":"1","private":true}]}`)
		hr := c.Take("history", `{"room_id":"r2"}`)
		if got := others(); len(got) != 0 {
			t.Errorf("r2 before its page: %+v", got)
		}
		c.Reply(hr.ID, `{"rooms":[],"memberships":[{"log_id":"1008","room_id":"r2","members":[{"user":{"user_id":"mal","name":"Mal"},"joined":true}]}],"messages":[],"more":false,"first_log_id":"1005","last_log_id":"1010","latest_log_id":"1010","history_log_id":"1"}`)
		if got := others(); !reflect.DeepEqual(got, []Person{{"mal", "Mal"}}) {
			t.Errorf("after a page's memberships: %+v", got)
		}
	})
}

// N85: memberships alone are not the member list, so the room stays
// "Private room" (Known false) until a list comes; a truncated list
// counts the rest (member_count, §4.2.1); a complete user object without
// name clears the kept one, and its room is sent again (found by the spec
// review).
func TestN85_KnownTruncatedCleared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		last := func(id string) *People {
			r, _ := lastRoom(collect(h), id)
			return r.People
		}
		c.Notify("room_update", `{"memberships":[{"log_id":"200","room_id":"a","members":[{"user":{"user_id":"x"},"joined":true}]}]}`)
		c.Notify("room_update", `{"joined":[{"room_id":"big","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"ken"},{"user_id":"bo"}]}],"users":[{"user_id":"ken","name":"Ken"},{"user_id":"bo","name":"Bo"}]}`)
		if p := last("big"); p == nil || !p.Known || p.More != 37 || len(p.Others) != 2 {
			t.Errorf("truncated %+v", p)
		}
		c.Notify("room_update", `{"users":[{"user_id":"ken"}]}`)
		if p := last("big"); p == nil || !reflect.DeepEqual(p.Others, []Person{{"bo", "Bo"}, {"ken", ""}}) {
			t.Errorf("after ken's name cleared %+v", p)
		}
		c.Notify("room_update", `{"joined":[{"room_id":"m","log_id":"400","latest_log_id":"400","history_log_id":"400","private":true}],"memberships":[{"log_id":"400","room_id":"m","members":[{"user":{"user_id":"ada"},"joined":true}]}]}`)
		if p := last("m"); p == nil || p.Known {
			t.Errorf("memberships only %+v", p)
		}
	})
}

// N85: a member who left and joined again under a new name shows it,
// though no users came with the membership; your own new name reaches the
// UI (N86). Found by the re-check of the review fixes.
func TestN85_RejoinAndYourName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"r","log_id":"200","latest_log_id":"200","history_log_id":"200","private":true,"members":[{"user_id":"ada"},{"user_id":"bob"},{"user_id":"cy"}]}],"users":[{"user_id":"bob","name":"Bob"},{"user_id":"cy","name":"Cy"}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"201","room_id":"r","members":[{"user":{"user_id":"bob","name":"Bob"},"joined":false}]}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"202","room_id":"r","members":[{"user":{"user_id":"bob","name":"Robert"},"joined":true}]}]}`)
		c.Notify("user", `{"you":{"user_id":"ada","name":"Ada L"}}`)
		evs := collect(h)
		r, _ := lastRoom(evs, "r")
		p, you := r.People, eventsOf[YouUpdated](evs)
		if p == nil || !reflect.DeepEqual(p.Others, []Person{{"bob", "Robert"}, {"cy", "Cy"}}) {
			t.Errorf("after the rejoin %+v", p)
		}
		if len(you) != 1 || you[0].You.UserID != "ada" {
			t.Errorf("your rename: %+v", you)
		}
	})
}
