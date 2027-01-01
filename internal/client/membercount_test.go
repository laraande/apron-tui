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
		} {
			if step.frame != "" {
				c.Notify(step.frame, step.params)
			}
			if named, got := more(); named != step.named || got != step.want {
				t.Errorf("after %s: %d named and %d more, want %d and %d", step.params, named, got, step.named, step.want)
			}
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
