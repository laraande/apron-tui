package client

import (
	"fmt"
	"strconv"
	"strings"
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

// listRec is a joined room's record with a list; latest "" for none.
func listRec(room, latest string, count int, ids ...string) string {
	m := make([]string, len(ids))
	for i, id := range ids {
		m[i] = `{"user_id":"` + id + `"}`
	}
	s := `{"room_id":"` + room + `","log_id":"1","title":"` + room + `","members":[` + strings.Join(m, ",") + `]`
	if latest != "" {
		s += `,"latest_log_id":"` + latest + `"`
	}
	if count > 0 {
		s += `,"member_count":` + strconv.Itoa(count)
	}
	return s + `}`
}

func joinedUpdate(recs ...string) string { return `{"joined":[` + strings.Join(recs, ",") + `]}` }

func membershipUpdate(room string, log int, joined bool, ids ...string) string {
	m := make([]string, len(ids))
	for i, id := range ids {
		m[i] = fmt.Sprintf(`{"user":{"user_id":%q},"joined":%v}`, id, joined)
	}
	return fmt.Sprintf(`{"memberships":[{"log_id":"%d","room_id":%q,"members":[%s]}]}`, log, room, strings.Join(m, ","))
}

// C9 (B9, B10): each row of the brief's count table, for a list of a, b and
// c at position 100 with 3214.
func TestN35_TotalFollowsMemberships(t *testing.T) {
	join := func(log int, ids ...string) [2]string {
		return [2]string{"room_update", membershipUpdate("big", log, true, ids...)}
	}
	leave := func(log int, id string) [2]string {
		return [2]string{"room_update", membershipUpdate("big", log, false, id)}
	}
	rename := func(old, nu string) [2]string {
		return [2]string{"user", `{"new":{"user_id":"` + nu + `"},"old":{"user_id":"` + old + `"}}`}
	}
	remove := func(id string) [2]string {
		return [2]string{"user", `{"new":{},"old":{"user_id":"` + id + `"}}`}
	}
	record := func(rec string) [2]string { return [2]string{"room_update", joinedUpdate(rec)} }
	type f = [][2]string
	for _, tc := range []struct {
		name        string
		frames      f
		held, total int
	}{
		{"as listed", nil, 3, 3214},
		{"a new person joins", f{join(110, "x")}, 4, 3215},
		{"joins and leaves", f{join(110, "x"), leave(120, "x")}, 3, 3214},
		{"the leave arrives first", f{leave(120, "x"), join(110, "x")}, 3, 3214},
		{"someone not listed leaves", f{leave(110, "x")}, 3, 3213},
		{"they leave and join", f{leave(110, "x"), join(120, "x")}, 4, 3214},
		{"the join arrives first", f{join(120, "x"), leave(110, "x")}, 4, 3214},
		{"someone listed leaves", f{leave(110, "a")}, 2, 3213},
		{"someone listed leaves and joins", f{leave(110, "a"), join(120, "a")}, 3, 3214},
		{"the same record twice", f{join(110, "x"), join(110, "x")}, 4, 3215},
		{"a record at the list's position", f{join(100, "x")}, 3, 3214},
		{"several, one not listed", f{join(110, "a", "b", "x")}, 4, 3214},
		{"then their own join from history", f{join(110, "a", "b", "x"), join(105, "x")}, 4, 3215},
		{"in a record of several, leaves", f{join(110, "a", "x"), leave(120, "x")}, 3, 3213},
		{"a listed account is removed", f{remove("a")}, 2, 3213},
		{"an unknown account is removed", f{remove("x")}, 3, 3214},
		{"leaves, then removed", f{leave(110, "x"), remove("x")}, 3, 3213},
		{"leaves and joins, then removed", f{leave(110, "x"), join(120, "x"), remove("x")}, 3, 3213},
		{"a listed guest gets a new user_id", f{rename("a", "n")}, 3, 3214},
		{"then leaves under the new one", f{rename("a", "n"), leave(110, "n")}, 2, 3213},
		{"the new ID is listed too", f{rename("a", "b")}, 2, 3213},
		{"both listed, then leaves", f{rename("a", "b"), leave(110, "b")}, 1, 3212},
		{"the new ID leaves and joins", f{rename("a", "n"), leave(110, "n"), join(120, "n")}, 3, 3214},
		{"the new ID joins and leaves", f{rename("a", "n"), join(110, "n"), leave(120, "n")}, 2, 3213},
		{"the new ID joins, is linked, then leaves", f{join(110, "n"), rename("a", "n"), leave(120, "n")}, 2, 3213},
		{"someone not listed leaves, and joins under a new ID", f{leave(110, "x"), rename("x", "y"), join(120, "y")}, 4, 3214},
		{"a new person joins, then leaves under a new ID", f{join(110, "x"), rename("x", "y"), leave(120, "y")}, 3, 3214},
		{"renamed, then removed", f{rename("a", "n"), remove("n")}, 2, 3213},
		{"renamed, leaves, then removed", f{rename("a", "n"), leave(110, "n"), remove("n")}, 2, 3213},
		{"both listed, then removed", f{rename("a", "b"), remove("b")}, 1, 3212},
		{"joins, renamed, then removed", f{join(110, "x"), rename("x", "y"), remove("y")}, 3, 3214},
		{"renamed and removed, then a late join of the old ID", f{rename("a", "n"), remove("n"), join(110, "a")}, 2, 3213},
		{"renamed and removed, then a late leave of the old ID", f{rename("a", "n"), remove("n"), leave(110, "a")}, 2, 3213},
		{"joins, renamed, removed, then the same join", f{join(110, "x"), rename("x", "n"), remove("n"), join(110, "x")}, 3, 3214},
		{"renamed and removed, then the old ID named as another account's", f{rename("a", "n"), remove("n"), {"user", `{"new":{"user_id":"a"}}`}, join(110, "a")}, 3, 3214},
		{"renamed, leaves, then a count without a list", f{rename("a", "n"), leave(110, "n"), record(`{"room_id":"big","log_id":"1","latest_log_id":"120","member_count":3000}`)}, 2, 3000},
		{"a count below what is held", f{record(listRec("big", "200", 1, "a", "b"))}, 2, 2},
		{"a new list with its count", f{join(110, "x"), record(listRec("big", "200", 50, "a"))}, 1, 50},
		{"a new list with no count", f{record(listRec("big", "200", 0, "a", "b"))}, 2, 2},
		{"a count without a list, then leaves", f{join(110, "x"), record(`{"room_id":"big","log_id":"1","latest_log_id":"120","member_count":3000}`), leave(130, "x")}, 3, 2999},
		{"a list without a position", f{join(110, "x"), record(listRec("big", "", 40, "a")), leave(120, "a")}, 1, 39},
		{"a later listing without members", f{join(110, "x"), record(`{"room_id":"big","log_id":"1","latest_log_id":"150"}`)}, 4, 3215},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAt100(t, nil)
				c.Notify("room_update", joinedUpdate(listRec("big", "100", 3214, "a", "b", "c")))
				for _, fr := range tc.frames {
					c.Notify(fr[0], fr[1])
				}
				synctest.Wait()
				var held, total int
				onLoop(h, func(l *loop) {
					people, n := l.store.Accounts("big", l.st.users.newest)
					held, total = len(people), n
				})
				collect(h)
				if held != tc.held || total != tc.total {
					t.Errorf("held %d total %d, want %d %d", held, total, tc.held, tc.total)
				}
			})
		})
	}
}
