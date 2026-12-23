package client

import (
	"slices"
	"testing"

	"github.com/laraande/apron-tui/internal/store"
)

// C5, C6, C10 (slice M3.3a2, B4, B8): the users of a room for the `@`
// popup, with their names, and the look-alike of a user_id.
func TestPeopleIndexRoomPeople(t *testing.T) {
	lists := map[string][]store.Member{
		"general": mems("alice", "bob", "u_42"),
		"pubth":   mems("carol", "bob"),
		"privth":  mems("dan"),
		"other":   mems("aIice"), // another room of the server
	}
	names := map[string]string{"bob": "Bob", "u_42": "Bo Peep", "ann": "Ann kept"}
	src := peopleSrc{
		rooms: []string{"general", "nolist", "other", "privth", "pubth"},
		members: func(r string) ([]store.Member, bool) {
			ms, ok := lists[r]
			return ms, ok
		},
		name: func(m store.Member) string { return names[m.UserID] },
		senders: func(r string, max int) ([]string, int) {
			if r == "nolist" {
				return []string{"ann", "~guest", "bob"}, 3
			}
			return nil, 0
		},
		kind: func(r string) (string, bool) {
			switch r {
			case "pubth":
				return "general", false
			case "privth":
				return "general", true
			}
			return "", false
		},
	}
	x := buildPeopleIn(src, MaxPeople, MaxPeopleVisits)
	ids := func(room string) []string {
		var out []string
		for _, p := range x.RoomPeople(room) {
			out = append(out, p.UserID)
		}
		return out
	}
	for room, want := range map[string][]string{
		"general": {"alice", "bob", "u_42"},
		"pubth":   {"alice", "bob", "carol", "u_42"}, // its parent's too, bob once
		"privth":  {"dan"},
		"nolist":  {"ann", "bob"}, // senders, never a ~ sender
		"nowhere": nil,
	} {
		if got := ids(room); !slices.Equal(got, want) {
			t.Errorf("RoomPeople(%q) = %v, want %v", room, got, want)
		}
	}
	nameOfRoom := func(room, uid string) string {
		for _, p := range x.RoomPeople(room) {
			if p.UserID == uid {
				return p.Name
			}
		}
		return "?"
	}
	if g := nameOfRoom("general", "u_42"); g != "Bo Peep" {
		t.Errorf("a member's name = %q", g)
	}
	if g := nameOfRoom("nolist", "ann"); g != "Ann kept" {
		t.Errorf("a sender's kept name = %q", g)
	}
	if g := nameOfRoom("nolist", "bob"); g != "Bob" {
		t.Errorf("a sender who is also a person = %q", g)
	}
	// B8: a look-alike counts over every person of the index.
	for uid, want := range map[string]string{"alice": "aIice", "aIice": "alice", "bob": "", "nope": ""} {
		if got := x.LookAlike(uid); got != want {
			t.Errorf("LookAlike(%q) = %q, want %q", uid, got, want)
		}
	}
	var nilx *PeopleIndex
	if nilx.RoomPeople("general") != nil || nilx.LookAlike("a") != "" {
		t.Error("a nil index holds nothing")
	}
}

// A sender that is no person of the index still has look-alikes, and the
// first other ID in byte order is named.
func TestPeopleIndexLookAlikeSender(t *testing.T) {
	src := peopleSrc{
		rooms:   []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) { return mems("alice"), r == "r" },
		name:    func(store.Member) string { return "" },
		senders: func(string, int) ([]string, int) { return []string{"aIice", "alIce"}, 2 },
	}
	x := buildPeopleIn(src, MaxPeople, MaxPeopleVisits)
	if g := x.LookAlike("alice"); g != "aIice" {
		t.Errorf("LookAlike(alice) = %q, want aIice (the first in byte order)", g)
	}
	if g := x.LookAlike("aIice"); g != "alIce" {
		t.Errorf("LookAlike(aIice) = %q", g)
	}
}

// M3.9b1 B2: for a user the index may not hold, HeldLike finds the held ID
// that theirs looks like, a person's or a sender's; LookAlike, which
// message text asks, still finds none for an ID it does not hold.
func TestPeopleIndexHeldLike(t *testing.T) {
	src := peopleSrc{
		rooms:   []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) { return mems("alice"), r == "r" },
		name:    func(store.Member) string { return "" },
		senders: func(string, int) ([]string, int) { return []string{"bob"}, 1 },
	}
	x := buildPeopleIn(src, MaxPeople, MaxPeopleVisits)
	for _, tc := range []struct {
		uid, like string
		held      bool
	}{
		{"alice", "", true}, {"bob", "", true}, {"zed", "", false},
		{"Alice", "alice", false}, {"\u0430lice", "alice", false}, {"BOB", "bob", false},
	} {
		if got := x.HeldLike(tc.uid); got != tc.like {
			t.Errorf("HeldLike(%q) = %q, want %q", tc.uid, got, tc.like)
		}
		if got := x.Holds(tc.uid); got != tc.held {
			t.Errorf("Holds(%q) = %v", tc.uid, got)
		}
		if got := x.LookAlike(tc.uid); got != "" {
			t.Errorf("LookAlike(%q) = %q, want none", tc.uid, got)
		}
	}
	src.senders = func(string, int) ([]string, int) { return []string{"aIice"}, 1 }
	x = buildPeopleIn(src, MaxPeople, MaxPeopleVisits)
	for _, uid := range []string{"alice", "aIice"} {
		if got, want := x.HeldLike(uid), x.LookAlike(uid); got != want || got == "" {
			t.Errorf("held: HeldLike(%q) = %q, LookAlike %q", uid, got, want)
		}
	}
	var none *PeopleIndex
	if none.HeldLike("a") != "" || none.Holds("a") || noPeople.HeldLike("a") != "" || noPeople.Holds("a") {
		t.Error("an empty index holds nothing")
	}
}

// M3.9b1 B2: a name is taken by another user of the index who has it as
// their name or as their user_id, one known only as a sender too, never by
// their own name or ID.
func TestPeopleIndexNameTaken(t *testing.T) {
	names := map[string]string{"alice": "Alice Smith", "bo": "bo", "sam": "Eve", "ann": "Ann"}
	x := buildPeopleIn(peopleSrc{
		rooms:   []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) { return mems("alice", "bo"), r == "r" },
		name:    func(m store.Member) string { return names[m.UserID] },
		senders: func(string, int) ([]string, int) { return []string{"ann", "sam"}, 2 },
	}, MaxPeople, MaxPeopleVisits)
	for _, tc := range []struct {
		name, uid string
		want      bool
	}{
		{"alice smith", "mal", true},
		{"alice", "mal", true},
		{"\u0430lice", "mal", true},
		{"alice", "alice", false},
		{"Alice Smith", "alice", false},
		{"bo", "bo", false},
		{"bo", "mal", true},
		{"mal", "mal", false},
		{"", "mal", false},
		{"Ann", "mal", true}, // a sender's name
		{"sam", "mal", true}, // a sender's ID
		{"Eve", "mal", true},
		{"Ann", "ann", false}, // a sender's own name and ID
		{"sam", "sam", false},
		{"Eve", "sam", false},
	} {
		if got := x.NameTaken(tc.name, tc.uid); got != tc.want {
			t.Errorf("NameTaken(%q, %q) = %v", tc.name, tc.uid, got)
		}
	}
}

// A member visited after the index's people cap is still in its room's
// set: it keeps its name for the `@` popup and counts for look-alikes
// (M3.3a2, B4, B8; found by the code review).
func TestPeopleIndexPastCap(t *testing.T) {
	src := peopleSrc{
		rooms: []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) {
			if r == "r" {
				return mems("alice"), true
			}
			return mems("aIice"), true
		},
		name: func(m store.Member) string { return "N " + m.UserID },
	}
	x := buildPeopleIn(src, 1, MaxPeopleVisits)
	if g := x.LookAlike("alice"); g != "aIice" {
		t.Errorf("LookAlike(alice) = %q, want aIice", g)
	}
	if g := x.LookAlike("aIice"); g != "alice" {
		t.Errorf("LookAlike(aIice) = %q, want alice", g)
	}
	if p := x.RoomPeople("s"); len(p) != 1 || p[0].Name != "N aIice" {
		t.Errorf("RoomPeople(s) = %+v", p)
	}
}

// N86 (docs/DESIGN.md §4.3): the name kept for a user is also told apart
// from another user's user_id, one known only as a sender too, never from
// their own.
func TestPeopleIndexNameIsAnotherID(t *testing.T) {
	names := map[string]string{"alice": "Alice Smith", "mallory": "alice", "mal2": "\u0441y", "bo": "Bo", "cy": "sam", "dee": "", "sam": "Eve"}
	x := buildPeopleIn(peopleSrc{
		rooms: []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) {
			return mems("alice", "bo", "cy", "dee", "mallory"), r == "r"
		},
		name:    func(m store.Member) string { return names[m.UserID] },
		senders: func(string, int) ([]string, int) { return []string{"mal2", "sam"}, 2 },
	}, MaxPeople, MaxPeopleVisits)
	if x.NameOf("mal2") == "" {
		t.Fatal("the index keeps no name for the sender mal2: the case is not built")
	}
	for _, tc := range []struct {
		uid  string
		want bool
	}{
		{"mallory", true},
		{"mal2", true},   // a sender, whose name is a look-alike of a person's ID
		{"alice", false}, // her ID is a name, her name is no one's
		{"bo", false},    // the name is the user's own ID, but for its case
		{"dee", false},   // no name: shown as the ID
		{"cy", true},     // sam is known only as a sender
		{"sam", false},   // his ID is cy's name, his own name is no one's
	} {
		if got := x.NameShared(tc.uid); got != tc.want {
			t.Errorf("NameShared(%q) = %v, want %v", tc.uid, got, tc.want)
		}
		if p, ok := x.ByID(tc.uid); ok {
			if got := x.Twin(p); got != tc.want {
				t.Errorf("Twin(%+v) = %v, want %v", p, got, tc.want)
			}
		}
	}
}

// N86: two users known only as senders who share a name are told apart, and
// so is a member from a sender of their name (NameShared, NameTaken, Twin);
// one who is a member of one room and a sender in another counts once, as
// does an account whose sender ID is an earlier one.
func TestPeopleIndexSenderHasTheName(t *testing.T) {
	names := map[string]string{"bo": "Bo", "mallory": "Alice", "eve": "\u0410lice", "dee": "Dee", "dora": "Dee", "ada": "Ada", "guest_1": "Ada"}
	x := buildPeopleIn(peopleSrc{
		rooms: []string{"r", "s"},
		members: func(r string) ([]store.Member, bool) {
			return mems("ada", "bo", "mallory"), r == "r"
		},
		name: func(m store.Member) string { return names[m.UserID] },
		newest: func(uid string) string {
			if uid == "guest_1" {
				return "ada"
			}
			return uid
		},
		senders: func(string, int) ([]string, int) {
			return []string{"bo", "dee", "dora", "eve", "guest_1", "nameless", "nameless2"}, 7
		},
	}, MaxPeople, MaxPeopleVisits)
	for _, tc := range []struct {
		uid  string
		want bool
	}{
		{"mallory", true}, // a member; eve is a sender
		{"eve", true},
		{"dee", true}, // both senders
		{"dora", true},
		{"bo", false},       // a member and a sender: one user
		{"ada", false},      // guest_1 is her earlier ID
		{"nameless", false}, // shown as the ID
	} {
		if got := x.NameShared(tc.uid); got != tc.want {
			t.Errorf("NameShared(%q) = %v, want %v", tc.uid, got, tc.want)
		}
		if got := x.NameTaken(names[tc.uid], tc.uid); got != tc.want {
			t.Errorf("NameTaken(%q, %q) = %v, want %v", names[tc.uid], tc.uid, got, tc.want)
		}
		if p, ok := x.ByID(tc.uid); ok && x.Twin(p) != tc.want {
			t.Errorf("Twin(%+v) = %v, want %v", p, !tc.want, tc.want)
		}
	}
}
