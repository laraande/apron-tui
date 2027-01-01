package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
)

// N35 (M4.4a1 B10, C11): `+N more` in the name of a cut private room moves
// with the memberships and with a removed account.
func TestN35_PeopleRoomMoreFollows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		more := func() (named, more int) {
			t.Helper()
			r, ok := lastRoom(collect(h), "big")
			if !ok || r.People == nil {
				t.Fatal("the room was not sent again")
			}
			return len(r.People.Others), r.People.More
		}
		c.Notify("room_update", `{"joined":[{"room_id":"big","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"ken"},{"user_id":"bo"}]}]}`)
		for _, step := range []struct {
			frame  string
			params string
			named  int
			want   int
		}{
			{"", "", 2, 37}, // ada is you
			{"room_update", `{"memberships":[{"log_id":"301","room_id":"big","members":[{"user":{"user_id":"new"},"joined":true}]}]}`, 3, 37},
			{"room_update", `{"memberships":[{"log_id":"302","room_id":"big","members":[{"user":{"user_id":"gone"},"joined":false}]}]}`, 3, 36},
			{"user", `{"new":{},"old":{"user_id":"ken"}}`, 2, 36},
			// An account that left under its new ID is still named under the
			// listed one: the names and the number together are the total.
			{"user", `{"new":{"user_id":"bo2","name":"Bo"},"old":{"user_id":"bo"}}`, 2, 36},
			{"room_update", `{"memberships":[{"log_id":"303","room_id":"big","members":[{"user":{"user_id":"bo2"},"joined":false}]}]}`, 2, 35},
			// A new user_id with the same name: two IDs held are one account.
			{"room_update", `{"memberships":[{"log_id":"304","room_id":"big","members":[{"user":{"user_id":"di","name":"Di"},"joined":true}]}]}`, 3, 35},
			{"room_update", `{"memberships":[{"log_id":"305","room_id":"big","members":[{"user":{"user_id":"di2","name":"Di"},"joined":true}]}]}`, 4, 35},
			{"user", `{"new":{"user_id":"di2","name":"Di"},"old":{"user_id":"di"}}`, 4, 34},
			// The server names the earlier ID as an account that exists.
			{"user", `{"new":{"user_id":"di","name":"Di"}}`, 4, 35},
			// Both listed under one name.
			{"room_update", `{"joined":[{"room_id":"big","log_id":"310","latest_log_id":"310","history_log_id":"310","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"p","name":"P"},{"user_id":"p2","name":"P"},{"user_id":"q","name":"P"}]}]}`, 3, 36},
			{"user", `{"new":{"user_id":"p2","name":"P"},"old":{"user_id":"p"}}`, 3, 35},
			// Only earlier IDs of both are held. The first two change nothing
			// shown, so they send nothing.
			{"user", `{"new":{"user_id":"q2","name":"P"},"old":{"user_id":"q"}}`, -1, 0},
			{"user", `{"new":{"user_id":"p3","name":"P"},"old":{"user_id":"p2"}}`, -1, 0},
			{"user", `{"new":{"user_id":"q2","name":"P"},"old":{"user_id":"p3"}}`, 3, 34},
			// A live join under an earlier ID is another account's (N94).
			{"room_update", `{"memberships":[{"log_id":"1","room_id":"other","members":[{"user":{"user_id":"q"},"joined":true}]}]}`, 3, 35},
			// The ID whose link is made or ends has left the room: its leave
			// still counts.
			{"room_update", `{"joined":[{"room_id":"big","log_id":"320","latest_log_id":"320","history_log_id":"320","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"b"}]}]}`, 1, 38},
			{"user", `{"new":{"user_id":"b"},"old":{"user_id":"a"}}`, -1, 0},
			{"room_update", `{"memberships":[{"log_id":"330","room_id":"big","members":[{"user":{"user_id":"a"},"joined":false}]}]}`, -1, 0},
			{"room_update", `{"memberships":[{"log_id":"2","room_id":"other","members":[{"user":{"user_id":"a"},"joined":true}]}]}`, 1, 37},
			{"room_update", `{"memberships":[{"log_id":"331","room_id":"big","members":[{"user":{"user_id":"b"},"joined":false}]}]}`, 0, 37},
			{"room_update", `{"memberships":[{"log_id":"332","room_id":"big","members":[{"user":{"user_id":"d"},"joined":false}]}]}`, 0, 36},
			{"user", `{"new":{"user_id":"d"},"old":{"user_id":"b"}}`, 0, 37},
		} {
			if step.frame != "" {
				c.Notify(step.frame, step.params)
			}
			if step.named < 0 { // nothing shown changes
				if _, ok := lastRoom(collect(h), "big"); ok {
					t.Errorf("after %s: the room was sent again", step.params)
				}
				continue
			}
			if named, got := more(); named != step.named || got != step.want {
				t.Errorf("after %s: %d named and %d more, want %d and %d", step.params, named, got, step.named, step.want)
			}
		}
		// The same again makes no link, and a status or roles move none.
		c.Notify("user", `{"new":{"user_id":"q2","name":"P","status":"idle","roles":["x"]},"old":{"user_id":"p3"}}`)
		if _, ok := lastRoom(collect(h), "big"); ok {
			t.Error("the room was sent again with nothing changed")
		}
	})
}

// N35: an account with 64 earlier user_ids takes no other, whose link to its
// own account ends all the same: a room that holds it counts one more.
func TestN35_PeopleRoomMorePastOldIDs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"big","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"x"},{"user_id":"x0"}]}]}`)
		c.Notify("user", `{"new":{"user_id":"x"},"old":{"user_id":"x0"}}`)
		for i := range maxOldIDs {
			id := "o" + string(rune('0'+i/10)) + string(rune('0'+i%10))
			c.Notify("user", `{"new":{"user_id":"nu"},"old":{"user_id":"`+id+`"}}`)
		}
		if r, ok := lastRoom(collect(h), "big"); !ok || r.People.More != 36 {
			t.Fatalf("sent %v: %+v", ok, r.People)
		}
		c.Notify("user", `{"new":{"user_id":"nu"},"old":{"user_id":"x0"}}`)
		if r, ok := lastRoom(collect(h), "big"); !ok || r.People.More != 37 {
			t.Errorf("sent %v: %+v", ok, r.People)
		}
	})
}

// N35, N70: after a change of your own user_id the listing that follows sends
// the room again, with your two IDs as one account.
func TestN35_PeopleRoomMoreYourNewID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		c.Notify("room_update", `{"joined":[{"room_id":"big","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true,"member_count":40,"members":[{"user_id":"ada"},{"user_id":"ada2"},{"user_id":"bo"}]}]}`)
		collect(h)
		c.Notify("user", `{"new":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(`{"room_id":"big","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true}`))
		r, ok := lastRoom(collect(h), "big")
		if !ok || r.People == nil || r.People.More != 36 { // 39 people, 3 IDs held
			t.Errorf("sent %v: %+v", ok, r.People)
		}
	})
}

// N37, N35 (M4.4a1 B10): a list without a member_count that the client cut
// has the people left out in `+N more`, and one that is whole has none.
func TestN37_CutListMoreInRoomName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, func(cfg *Config) { cfg.Limits = store.Limits{Members: 3} })
		for _, tc := range []struct {
			members     string
			named, more int
		}{
			{`{"user_id":"ada"},{"user_id":"ken"},{"user_id":"bo"},{"user_id":"cy"},{"user_id":"cy"},{"user_id":"di"}`, 2, 2},
			{`{"user_id":"ada"},{"user_id":"ken"}`, 1, 0},
		} {
			c.Notify("room_update", `{"joined":[{"room_id":"p","log_id":"300","latest_log_id":"300","history_log_id":"300","private":true,"members":[`+tc.members+`]}]}`)
			r, ok := lastRoom(collect(h), "p")
			if !ok || r.People == nil {
				t.Fatal("no room")
			}
			if len(r.People.Others) != tc.named || r.People.More != tc.more {
				t.Errorf("%s: %d named and %d more, want %d and %d", tc.members, len(r.People.Others), r.People.More, tc.named, tc.more)
			}
		}
	})
}
