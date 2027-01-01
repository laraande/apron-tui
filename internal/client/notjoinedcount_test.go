package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// A room not joined counts its members as a joined room does (N35): the
// distinct users with a valid user_id, without an account the server
// removed on this connection (N74); member_count still wins when larger.
func TestN35_NotJoinedCountsUsers(t *testing.T) {
	for _, tc := range []struct {
		name, members, count string // count: the record's member_count, or ""
		want                 int
	}{
		{"distinct", `[{"user_id":"a"},{"user_id":"b"}]`, "", 2},
		{"a user twice", `[{"user_id":"a"},{"user_id":"b"},{"user_id":"a","name":"A"}]`, "", 2},
		{"no valid user_id", `[{"user_id":"a"},{},5,null,{"user_id":7},{"user_id":""},{"user_id":"bad id"}]`, "", 1},
		{"no user at all", `[{},5]`, "", 0},
		{"a removed account", `[{"user_id":"a"},{"user_id":"erin"}]`, "", 1},
		{"a removed account's earlier ID", `[{"user_id":"a"},{"user_id":"gina"}]`, "", 1},
		{"member_count larger", `[{"user_id":"a"},{"user_id":"a"}]`, "5", 5},
		{"member_count smaller", `[{"user_id":"a"},{"user_id":"b"},{"user_id":"b"}]`, "1", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				namedLive(h, c, "u1", "Ada")
				c.Notify("user", `{"new":{},"old":{"user_id":"erin"}}`)
				c.Notify("user", `{"new":{"user_id":"gina2"},"old":{"user_id":"gina"}}`)
				c.Notify("user", `{"new":{},"old":{"user_id":"gina2"}}`)
				njTake(h)
				rec := `{"room_id":"ops","title":"Ops","members":` + tc.members
				if tc.count != "" {
					rec += `,"member_count":` + tc.count
				}
				rec += `}`
				got := njAsk(t, h, c, `{"not_joined":[`+rec+`]}`)
				if len(got.Rooms) != 1 || got.Rooms[0].Members != tc.want {
					t.Errorf("not joined: %+v, want %d members", got.Rooms, tc.want)
				}
				// The same record, joined: the count the store holds.
				c.Notify("room_update", `{"joined":[`+rec[:len(rec)-1]+`,"log_id":"110","latest_log_id":"110"}]}`)
				synctest.Wait()
				inspect(h, func(s *store.Store) {
					ms, _ := s.Members("ops")
					ri, ok := s.Room("ops")
					if !ok {
						t.Error("joined: the store has no room")
					}
					if n := max(len(ms), ri.MemberCount); n != tc.want {
						t.Errorf("joined: %d members, want %d", n, tc.want)
					}
				})
				h.cancel()
				h.runEnded()
			})
		})
	}
}
