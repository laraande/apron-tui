package client

import (
	"maps"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// keptNames is the session's kept names, by user_id, once the frames sent
// so far are applied.
func keptNames(h *harness) map[string]string {
	synctest.Wait()
	out := map[string]string{}
	onLoop(h, func(l *loop) {
		for uid, u := range l.st.users.m {
			out[uid] = u.name
		}
	})
	return out
}

// wantKept checks the kept name of each user of want; "-" for one not kept.
func wantKept(t *testing.T, h *harness, step string, want map[string]string) {
	t.Helper()
	got := keptNames(h)
	for uid, w := range want {
		n, ok := got[uid]
		switch {
		case w == "-" && ok:
			t.Errorf("%s: %s kept as %q", step, uid, n)
		case w != "-" && (!ok || n != w):
			t.Errorf("%s: %s kept as %q (kept %v), want %q", step, uid, n, ok, w)
		}
	}
}

// Slice M2.4f1 B1, B2 (C1): a complete object replaces the kept name, one
// without name clears it: the auth result's you, a me result's you, the
// users of a listing and of a room_update. A listing's users win over its
// members[].
func TestKeptUsersCompleteReplace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, statusServer, false, `{"user_id":"ada","name":"Ada"}`)
		wantKept(t, h, "auth", map[string]string{"ada": "Ada"})
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		wantKept(t, h, "room_update", map[string]string{"bo": "Bo"})
		c.Notify("room_update", `{"users":[{"user_id":"bo","status":"online"}]}`)
		wantKept(t, h, "room_update without name", map[string]string{"bo": ""})
		h.s.SetStatus(StatusDND)
		f := c.Take("me", `{"status":"dnd"}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada B","status":"dnd"}}`)
		wantKept(t, h, "me", map[string]string{"ada": "Ada B"})
		h.s.SetStatus(StatusNone)
		f = c.Take("me", `{"status":""}`)
		c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		wantKept(t, h, "me without name", map[string]string{"ada": ""})
	})
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, `{"joined":[{"room_id":"pub","log_id":"4","members":[{"user_id":"bo","name":"Bo L"},{"user_id":"cy","name":"Cy"}]}],`+
			`"users":[{"user_id":"bo","name":"Bo"},{"user_id":"cy"}]}`, nil)
		waitFor[RoomsListed](h)
		wantKept(t, h, "listing", map[string]string{"bo": "Bo", "cy": "", "ada": ""})
	})
}

// Slice M2.4f1 B2 (C2): a user notification merges: a present name
// replaces, "" clears, an absent one leaves the kept name, and keeps
// nothing for a user not kept; your own you merges too.
func TestKeptUsersNotificationMerges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		c.Notify("user", `{"new":{"user_id":"bo","name":"Bob"}}`)
		wantKept(t, h, "a new name", map[string]string{"bo": "Bob"})
		c.Notify("user", `{"new":{"user_id":"bo","status":"online"}}`)
		wantKept(t, h, "no name", map[string]string{"bo": "Bob"})
		c.Notify("user", `{"new":{"user_id":"bo","name":""}}`)
		wantKept(t, h, "a name cleared", map[string]string{"bo": ""})
		c.Notify("user", `{"new":{"user_id":"cy","status":"online"}}`)
		wantKept(t, h, "a user not kept", map[string]string{"cy": "-"})
		c.Notify("user", `{"you":{"user_id":"ada","name":"Ada L"}}`)
		wantKept(t, h, "you", map[string]string{"ada": "Ada L"})
	})
}

// Slice M2.4f1 B2 (C3): a listing's members[] are current objects (§4.2.1)
// and merge, for a room not named after its people too; one with only a
// user_id keeps nothing.
func TestKeptUsersListingMembersMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.Start = StartAtHead })
		c := srv.Accept()
		connect(t, c, listing(`{"room_id":"pub","log_id":"4","title":"Pub","members":[{"user_id":"zed","name":"Zed"},{"user_id":"ken"}]}`), nil)
		waitFor[RoomsListed](h)
		wantKept(t, h, "listing", map[string]string{"zed": "Zed", "ken": "-"})
	})
}

// Slice M2.4f1 B2 (C4): recorded objects, a message's and a reaction's
// from, never create or change a kept name (§3.3.1).
func TestKeptUsersRecordedNeverMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"mo","name":"Mo"},"body":{"text":"hi"}}`)
		c.Notify("message", `{"message_id":"102","log_id":"102","room_id":"a","from":{"user_id":"bo","name":"Bobby"},"body":{"text":"hi"}}`)
		c.Notify("reactions", `{"log_id":"103","message_id":"101","room_id":"a","reactions":[{"from":{"user_id":"ri","name":"Ri"},"emojis":["x"]}]}`)
		wantKept(t, h, "recorded", map[string]string{"bo": "Bo", "mo": "-", "ri": "-"})
	})
}

// N85, slice M2.4f1 B4 (C5): a live membership that joins gives the
// joiner's name, for a user in no room named after its people; one that
// leaves does not.
func TestN85_JoinerNameForEveryUser(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"memberships":[{"log_id":"101","room_id":"a","members":[{"user":{"user_id":"jo","name":"Jo"},"joined":true}]}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"102","room_id":"a","members":[{"user":{"user_id":"lu","name":"Lu"},"joined":false}]}]}`)
		wantKept(t, h, "memberships", map[string]string{"jo": "Jo", "lu": "-"})
	})
}

// N150, slice M3.1d1 (C16): a live membership that joins keeps the
// joiner's name, as N85 does, though membership.json step 27 expects no
// kept user for one (the fixture runner leaves its users state out).
func TestN150_JoinerNameKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"memberships":[{"log_id":"101","room_id":"a","members":[{"user":{"user_id":"carol","name":"Carol"},"joined":true}]}]}`)
		wantKept(t, h, "joiner", map[string]string{"carol": "Carol"})
	})
}

// Slice M2.4f1 B5 (C6): past MaxUsers, a user in no kept member list who
// wrote no kept message goes first, the least recently changed of them;
// one who wrote a kept message stays though older, and so does your own.
// The trim leaves keepUsers, so the next 5,000 users added cost no pass
// (a work bound, §5.6).
func TestKeptUsersCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"ada","name":"Ada"},{"user_id":"h1","name":"H"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"h1"},"body":{"text":"hi"}}`)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := len(l.st.users.m); i < MaxUsers; i++ {
				l.st.users.set("u"+strconv.Itoa(i), "U")
			}
		})
		c.Notify("room_update", `{"users":[{"user_id":"new","name":"New"}]}`)
		got := keptNames(h)
		if len(got) != keepUsers {
			t.Errorf("%d kept, want %d", len(got), keepUsers)
		}
		// u2 is the first filler: ada and h1 came first. The oldest
		// MaxUsers+1-keepUsers fillers go.
		last := "u" + strconv.Itoa(2+MaxUsers-keepUsers)
		gone := []string{}
		for _, uid := range []string{"ada", "h1", "new", "u2", "u3", last, "u" + strconv.Itoa(3+MaxUsers-keepUsers)} {
			if _, ok := got[uid]; !ok {
				gone = append(gone, uid)
			}
		}
		if !slices.Equal(gone, []string{"u2", "u3", last}) {
			t.Errorf("gone %v of ada, h1, new, u2, u3, %s and the one after", gone, last)
		}
	})
}

// N87, slice M2.4f1 B8 (C7): a new user_id with old keeps the name under
// both ids, for a user in no room named after its people; a removed
// account is forgotten, under both ids.
func TestN87_NewUserIDAndRemovedAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"ken","name":"Ken"}]}`)
		c.Notify("user", `{"new":{"user_id":"kenji","name":"Kenji"},"old":{"user_id":"ken"}}`)
		wantKept(t, h, "new user_id", map[string]string{"ken": "Kenji", "kenji": "Kenji"})
		c.Notify("user", `{"new":{},"old":{"user_id":"kenji"}}`)
		got := keptNames(h)
		if _, ok := got["kenji"]; ok {
			t.Errorf("removed account kept: %v", got)
		}
		if !maps.Equal(got, map[string]string{"ada": ""}) {
			t.Errorf("kept %v", got)
		}
	})
}

// N87, slice M2.4f1 B7, B8: after a new user_id, the old one stands for
// it (§3.3.3): a later rename, by a user notification or a users object,
// reaches the old id too, so the account's earlier messages take the new
// name; again after a second new user_id (found by the spec review).
func TestN87_RenameAfterNewUserID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"ken","name":"Ken"}]}`)
		c.Notify("user", `{"new":{"user_id":"kenji","name":"Kenji"},"old":{"user_id":"ken"}}`)
		c.Notify("user", `{"new":{"user_id":"kenji","name":"Kenji II"}}`)
		wantKept(t, h, "a rename", map[string]string{"ken": "Kenji II", "kenji": "Kenji II"})
		c.Notify("room_update", `{"users":[{"user_id":"kenji","name":"K"}]}`)
		wantKept(t, h, "a users object", map[string]string{"ken": "K", "kenji": "K"})
		c.Notify("user", `{"new":{"user_id":"kj","name":"KJ"},"old":{"user_id":"kenji"}}`)
		c.Notify("user", `{"new":{"user_id":"kj","name":""}}`)
		wantKept(t, h, "a second new user_id", map[string]string{"ken": "", "kenji": "", "kj": ""})
	})
}

// N87, slice M2.4f1 B3, B8: a new user_id whose new object leaves the name
// out (§3.3.3: the fields that changed) takes the old id's kept name, a
// name cleared too, so it is kept under both ids (found by the code
// review).
func TestN87_NewUserIDWithoutName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"ken","name":"Kenneth"},{"user_id":"lee"}]}`)
		c.Notify("user", `{"new":{"user_id":"kenji"},"old":{"user_id":"ken"}}`)
		c.Notify("user", `{"new":{"user_id":"lee2","status":"online"},"old":{"user_id":"lee"}}`)
		c.Notify("user", `{"new":{"user_id":"mo2"},"old":{"user_id":"mo"}}`)
		wantKept(t, h, "new without name", map[string]string{
			"ken": "Kenneth", "kenji": "Kenneth", "lee": "", "lee2": "", "mo": "-", "mo2": "-"})
	})
}

// N87, N70, slice M2.4f1 B8: your own new user_id, sent as you with old or
// as new with old, keeps your name under the earlier ids too, and a later
// rename reaches them (found by the code and spec reviews).
func TestN87_YourNewUserID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"you":{"user_id":"ada","name":"Ada L"}}`)
		c.Notify("user", `{"new":{"user_id":"ada2","name":"Ada Two"},"old":{"user_id":"ada"}}`)
		wantKept(t, h, "new and old", map[string]string{"ada": "Ada Two", "ada2": "Ada Two"})
		c.Notify("user", `{"you":{"user_id":"ada3","name":"A3"},"old":{"user_id":"ada2"}}`)
		wantKept(t, h, "you and old", map[string]string{"ada": "A3", "ada2": "A3", "ada3": "A3"})
		c.Notify("user", `{"you":{"user_id":"ada3","name":"Z"}}`)
		wantKept(t, h, "a rename", map[string]string{"ada": "Z", "ada2": "Z", "ada3": "Z"})
	})
}

// Slice M2.4f1 B5: the cap counts the old ids a user notification keeps:
// at MaxUsers, a new user_id with old for a user not kept stays within it
// (found by the code review).
func TestKeptUsersCapAfterOldID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := len(l.st.users.m); i < MaxUsers; i++ {
				l.st.users.set("u"+strconv.Itoa(i), "U")
			}
		})
		c.Notify("user", `{"new":{"user_id":"kenji","name":"K"},"old":{"user_id":"ken"}}`)
		if n := len(keptNames(h)); n > MaxUsers {
			t.Errorf("%d kept, past %d", n, MaxUsers)
		}
	})
}

// N136, slice M2.4f1 B2 (C18): a room_update's joined rooms' members[]
// are current objects, "as in room_list" (§4.2.3), and merge as a
// listing's do, before the frame's users replace: a present name renames a
// kept user, one with only a user_id keeps nothing.
func TestN136_RoomUpdateMembersMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"bo","name":"Bob"},{"user_id":"cy","name":"Cy L"},{"user_id":"di"},{"user_id":"ed","name":"Ed"}]}],`+
			`"users":[{"user_id":"cy","name":"Cy"}]}`)
		wantKept(t, h, "joined members", map[string]string{"bo": "Bob", "cy": "Cy", "di": "-", "ed": "Ed"})
	})
}

// N87, slice M2.4f1 B8: a new user_id with old, before either id has a
// kept name, still makes the old id stand for the new one, so the name a
// later user notification gives the new id reaches the old id's logged
// records too (found by the re-check review).
func TestN87_NewUserIDLinkedBeforeNamed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("user", `{"new":{"user_id":"mo2"},"old":{"user_id":"mo"}}`)
		wantKept(t, h, "linked, no name", map[string]string{"mo": "-", "mo2": "-"})
		c.Notify("user", `{"new":{"user_id":"mo3"},"old":{"user_id":"mo2"}}`)
		c.Notify("user", `{"new":{"user_id":"mo3","name":"Mo"}}`)
		wantKept(t, h, "named later", map[string]string{"mo": "Mo", "mo2": "Mo", "mo3": "Mo"})
	})
}

// Slice M2.4f1 B5, N87: links between ids neither of which has a kept name
// are bounded by MaxUsers (found by the re-check review); at the bound they
// are let go, so a later honest link before a name is kept again, not
// refused for the rest of the session (found by the spec review).
func TestKeptUsersUnnamedLinksBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			for i := range MaxUsers {
				l.st.users.renamed("o"+strconv.Itoa(i), "n"+strconv.Itoa(i))
			}
		})
		c.Notify("user", `{"new":{"user_id":"mo2"},"old":{"user_id":"mo"}}`)
		c.Notify("user", `{"new":{"user_id":"mo2","name":"Mo"}}`)
		wantKept(t, h, "past the bound", map[string]string{"mo": "Mo", "mo2": "Mo"})
		onLoop(h, func(l *loop) {
			if n := len(l.st.users.pend); n > MaxUsers {
				t.Errorf("%d unnamed links, past %d", n, MaxUsers)
			}
		})
	})
}

// Slice M2.4f1 B5, N87: an old id the cap dropped is not kept again by a
// later rename of the account's newest id.
func TestKeptUsersDroppedOldStaysDropped(t *testing.T) {
	var k keptUsers
	k.set("kenji", "K")
	k.renamed("ken", "kenji")
	k.drop("ken")
	k.set("kenji", "Z")
	if n, ok := k.name("ken"); ok {
		t.Errorf("ken kept again as %q", n)
	}
}

// Slice M2.4f1 B2 (C1, C3, C13): a users or members[] object is read for
// its user_id and name only, so a field of another type elsewhere in it
// (roles as a string, seen as a number) does not keep its name from
// replacing or merging, as before the slice (found by the code review).
func TestKeptUsersOtherFieldsDontBlockName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bob","roles":"admin","seen":5}]}`)
		wantKept(t, h, "users", map[string]string{"bo": "Bob"})
		c.Notify("room_update", `{"joined":[{"room_id":"n","log_id":"200","title":"N","members":[{"user_id":"cy","name":"Cy","status":{},"avatar":3}]}]}`)
		wantKept(t, h, "joined members", map[string]string{"cy": "Cy"})
	})
}

// linkedIDs is how many entries k's lists of earlier user_ids hold in all.
func linkedIDs(k *keptUsers) int {
	n := 0
	for _, o := range k.olds {
		n += len(o)
	}
	return n
}

// Slice M2.4f1 B5, N87: the earlier user_ids of one account are bounded,
// so a server that links many old ids to one kept user, with or without
// a name, cannot grow the list, nor the work of each later notification
// or rename that walks it (§5.6); an id is linked to one account only,
// the latest that named it old, so the lists hold no more ids than are
// kept or wait for a name (found by the code and spec reviews).
func TestKeptUsersOldIDsBounded(t *testing.T) {
	var k keptUsers
	k.set("x", "X")
	for i := range 20_000 {
		k.renamed("o"+strconv.Itoa(i), "x") // o_i not kept: takes X
		if i%100 == 0 {
			k.set("x", "X"+strconv.Itoa(i)) // a rename walks the list
		}
	}
	if n := len(k.olds["x"]); n > 100 {
		t.Errorf("x has %d earlier user_ids", n)
	}
	var j keptUsers
	j.set("a", "A")
	for i := range 1000 {
		z := "z" + strconv.Itoa(i)
		j.set(z, "Z")
		j.renamed("a", z)
	}
	if n := linkedIDs(&j); n != 1 {
		t.Errorf("%d linked ids, want a under its latest account only", n)
	}
	if got, ok := j.name("a"); !ok || got != "Z" {
		t.Errorf("a kept as %q (%v), want Z", got, ok)
	}
	j.set("z999", "Last")
	if got, _ := j.name("a"); got != "Last" {
		t.Errorf("a kept as %q after its latest account's rename, want Last", got)
	}
}

// Slice M2.4f1 B5, N87: an id linked to one account, then named old for
// an account that holds maxOldIDs ids already, keeps the name it has: the
// latest notification said it no longer stands for the first account, so
// that account's later renames leave it (found by the re-check review).
func TestKeptUsersOldIDPastBoundLeavesEarlierAccount(t *testing.T) {
	var k keptUsers
	k.set("z1", "Z1")
	k.renamed("a", "z1") // a takes Z1
	k.set("z2", "Z2")
	for i := range maxOldIDs {
		k.renamed("o"+strconv.Itoa(i), "z2")
	}
	k.renamed("a", "z2") // z2 is full: a is not linked
	if got := k.withOlds("z1"); !slices.Equal(got, []string{"z1"}) {
		t.Errorf("z1 with olds %v, want [z1]", got)
	}
	k.set("z1", "Later")
	if got, _ := k.name("a"); got != "Z1" {
		t.Errorf("a kept as %q after z1's rename, want Z1", got)
	}
}

// Slice M2.4f1 B8, N87: an account that takes back an earlier user_id is not linked to
// itself, and the id it left stands for it.
func TestKeptUsersUserIDTakenBack(t *testing.T) {
	var k keptUsers
	k.set("a", "A")
	k.renamed("a", "b")
	k.renamed("b", "a")
	if got := k.withOlds("a"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("a with olds %v, want [a b]", got)
	}
	k.set("a", "Z")
	if got, _ := k.name("b"); got != "Z" {
		t.Errorf("b kept as %q, want Z", got)
	}
	// a is no longer an earlier id of b: a current object or a removal
	// notice for b leaves a's kept name (found by the re-check review).
	if got := k.withOlds("b"); !slices.Equal(got, []string{"b"}) {
		t.Errorf("b with olds %v, want [b]", got)
	}
	k.set("b", "B")
	if got, _ := k.name("a"); got != "Z" {
		t.Errorf("a kept as %q after b named B, want Z", got)
	}
	k.forget("b")
	if got, ok := k.name("a"); !ok || got != "Z" {
		t.Errorf("a kept as %q (%v) after b was removed, want Z", got, ok)
	}
}

// N137 (interim a): a kept name stays after its user leaves the last room
// you share, though a later message's recorded from names the user
// otherwise: recorded objects never merge (§3.3.1), and nothing drops a
// kept user but the cap (B5).
func TestN137_KeptNameStaysAfterLeaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"}]}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"101","room_id":"a","members":[{"user":{"user_id":"bo"},"joined":false}]}]}`)
		c.Notify("message", `{"message_id":"102","log_id":"102","room_id":"a","from":{"user_id":"bo","name":"Robert"},"body":{"text":"hi"}}`)
		wantKept(t, h, "left, then posted", map[string]string{"bo": "Bo"})
	})
}

// N85 (C2): a name of null, off-schema for a string field, is taken as a
// value and clears the kept name as "" does, in a user notification and
// in a joining membership, so the user shows as the user_id (B3).
func TestN85_NullNameClears(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"bo","name":"Bo"},{"user_id":"cy","name":"Cy"}]}`)
		c.Notify("user", `{"new":{"user_id":"bo","name":null}}`)
		c.Notify("room_update", `{"memberships":[{"log_id":"101","room_id":"a","members":[{"user":{"user_id":"cy","name":null},"joined":true}]}]}`)
		wantKept(t, h, "null", map[string]string{"bo": "", "cy": ""})
	})
}

// N168, slice M3.3a3 (B10; the user's decision, 2026-12-20): a complete user
// object with no name field keeps no name at all, so a sender shows by the
// name the record's `from` carries (§3.3.1, users.json's sender 12); a name
// cleared later by a merged "" (a user notification) shows as the user_id,
// whatever the `from` says, until a complete object replaces it. Before, a
// complete object without a name cleared the kept name and the user_id
// showed.
func TestN168_CompleteObjectWithoutNameFallsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"carol","name":"Carol"}]}`)
		c.Notify("room_update", `{"users":[{"user_id":"carol"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"carol","name":"Carol"},"body":{"text":"hi"}}`)
		synctest.Wait()
		h.s.Watch("a")
		if n, ok := namesOfView(h)["carol"]; ok {
			t.Errorf("complete, no name: the view carries the name %q, want none (the from's shows)", n)
		}
		c.Notify("user", `{"new":{"user_id":"carol","name":""}}`)
		time.Sleep(ViewEvery)
		if n, ok := namesOfView(h)["carol"]; !ok || n != "" {
			t.Errorf("cleared: the view carries %q (%v), want \"\" (the user_id shows)", n, ok)
		}
		c.Notify("room_update", `{"users":[{"user_id":"carol"}]}`)
		time.Sleep(ViewEvery)
		if n, ok := namesOfView(h)["carol"]; ok {
			t.Errorf("complete again, no name: the view carries %q, want none", n)
		}
	})
}

// namesOfView is the Names of the newest view sent.
func namesOfView(h *harness) map[string]string {
	vs := views(h)
	if len(vs) == 0 {
		return nil
	}
	return vs[len(vs)-1].Names
}

// N168 (found by the re-check): a user kept with no name field passes to
// the new user_id of a rename, and a complete object without a name reaches
// the earlier ids of the account: each carries absent, not a cleared name.
func TestN168_AbsentCarriedByRenameAndOldIDs(t *testing.T) {
	var k keptUsers
	k.replace(proto.User{UserID: "ken"})
	k.renamed("ken", "kenji") // the new id is not kept: it takes ken's
	if !k.absent("kenji") || !k.absent("ken") {
		t.Errorf("old to new: kenji absent %v, ken absent %v, want both", k.absent("kenji"), k.absent("ken"))
	}

	var j keptUsers
	j.set("old", "Old")
	j.replace(proto.User{UserID: "new"})
	j.renamed("old", "new") // new is kept, absent: old takes that
	if !j.absent("old") {
		t.Error("old did not take new's absent name")
	}

	var m keptUsers
	m.set("a", "A")
	m.renamed("a", "b")
	m.replace(proto.User{UserID: "b"}) // a complete object reaches the old ids
	if !m.absent("b") || !m.absent("a") {
		t.Errorf("complete object: b absent %v, a absent %v, want both", m.absent("b"), m.absent("a"))
	}
}

// N168: a later merged name replaces an absent one, in the kept users and in
// the RoomView's Names.
func TestN168_MergeNamesAbsentUser(t *testing.T) {
	var k keptUsers
	k.replace(proto.User{UserID: "bo"})
	k.merge(proto.User{UserID: "bo", Name: proto.Some("Bo")})
	if n, ok := k.name("bo"); !ok || n != "Bo" || k.absent("bo") {
		t.Errorf("after a merge: %q kept %v absent %v", n, ok, k.absent("bo"))
	}
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"users":[{"user_id":"carol"}]}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"carol","name":"C"},"body":{"text":"hi"}}`)
		synctest.Wait()
		h.s.Watch("a")
		c.Notify("user", `{"new":{"user_id":"carol","name":"Carol"}}`)
		time.Sleep(ViewEvery)
		if n := namesOfView(h)["carol"]; n != "Carol" {
			t.Errorf("after a merged name: Names %q, want Carol", n)
		}
	})
}

// N168, your own name: absent for you stays cleared, so your delivered
// messages show your user_id as your outbox rows do (they have no recorded
// object); another user's absent name falls back to its from.
func TestN168_YourAbsentNameStaysCleared(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, statusServer, false, `{"user_id":"ada"}`)
		c.Notify("message", `{"message_id":"101","log_id":"101","room_id":"a","from":{"user_id":"ada","name":"Ada"},"body":{"text":"hi"}}`)
		c.Notify("message", `{"message_id":"102","log_id":"102","room_id":"a","from":{"user_id":"bo","name":"Bo"},"body":{"text":"hi"}}`)
		c.Notify("room_update", `{"users":[{"user_id":"bo"}]}`)
		synctest.Wait()
		h.s.Watch("a")
		time.Sleep(ViewEvery)
		names := namesOfView(h)
		if n, ok := names["ada"]; !ok || n != "" {
			t.Errorf("you: Names %q (%v), want \"\" (the user_id shows)", n, ok)
		}
		if n, ok := names["bo"]; ok {
			t.Errorf("another user, absent: Names %q, want none", n)
		}
		// A rename of you (N87): your old ID's messages stay yours, so
		// they keep the user_id, as your outbox rows do.
		c.Notify("user", `{"old":{"user_id":"ada"},"new":{"user_id":"ada2"}}`)
		synctest.Wait()
		time.Sleep(ViewEvery)
		names = namesOfView(h)
		if n, ok := names["ada"]; !ok || n != "" {
			t.Errorf("your old ID after a rename: Names %q (%v), want \"\"", n, ok)
		}
	})
}
