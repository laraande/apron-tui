package client

import (
	"encoding/json/jsontext"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// FuzzRecoverPage: any history result, as the reply to a forward fill from
// C = 100 to H = 120, gives no panic; a page that fails validation leaves
// C at 100 and the room failed (docs/DESIGN.md §6.5); C never passes H
// from pages alone.
func FuzzRecoverPage(f *testing.F) {
	for _, s := range []string{
		page("101", "120", false, "120", "1", m("110", "110", "a")),
		page("101", "110", true, "120", "1", m("110", "110", "a")),
		page("101", "130", true, "120", "1"),
		page("", "", true, "120", "1"),
		page("120", "101", false, "120", "1"),
		page("300", "320", true, "400", "300"),
		`{"more":false,"latest_log_id":"120","history_log_id":null}`,
		`{"more":"no","latest_log_id":"120","history_log_id":"1"}`,
		`{"messages":null,"more":false,"latest_log_id":"120","history_log_id":"1"}`,
		`{"messages":[1,"x",{"message_id":"9"}],"more":false,"latest_log_id":"120","history_log_id":"1"}`,
		`[]`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if !jsontext.Value(b).IsValid() {
			return // not a frame the transport would deliver
		}
		synctest.Test(t, func(t *testing.T) {
			srv, h, c := liveAt100(t, nil)
			c.Close()
			c = srv.Accept()
			connect(t, c, listing(roomRec("a", "120", "1")), nil)
			hr := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
			c.Send(`{"id":"` + hr.ID + `","result":` + string(b) + `}`)
			synctest.Wait()
			res, derr := proto.DecodeResult[proto.HistoryResult](jsontext.Value(b))
			var verr error
			if derr == nil {
				_, verr = store.ValidatePage(&res, proto.History{RoomID: "a", After: "101", Before: "120", Limit: PageLimit})
			}
			ph := phaseOf(h, "a")
			var segs []store.Segment
			inspect(h, func(s *store.Store) { segs = s.Segments("a") })
			if derr != nil || verr != nil {
				if ph != PhaseFailed || len(segs) == 0 || segs[len(segs)-1].Hi != 100 {
					t.Fatalf("invalid page (%v %v): phase %v, segments %+v", derr, verr, ph, segs)
				}
				return
			}
			if len(segs) > 0 && segs[len(segs)-1].Hi > 120 {
				t.Fatalf("C %d past H", segs[len(segs)-1].Hi)
			}
			// More pages may follow; a valid page never fails the room.
			if ph == PhaseFailed {
				t.Fatalf("a valid page failed the room")
			}
			_ = fakeserver.Wait
		})
	})
}
