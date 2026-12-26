package client

import (
	"testing"

	"github.com/laraande/apron-tui/internal/store"
)

// N99, N3: ReadEdited carries the epoch of the view the message was drawn
// from. One made at an earlier epoch is dropped, though the room's new log
// has an edited mention at the same id; in either order, one queued beside
// it at the room's current epoch applies. With no epoch it is dropped too.
func TestN99_EditedReadOfOldLogDropped(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reads func(old, cur uint64) []uint64
		left  bool
	}{
		{"old", func(old, _ uint64) []uint64 { return []uint64{old} }, true},
		{"none", func(_, _ uint64) []uint64 { return []uint64{0} }, true},
		{"current", func(_, cur uint64) []uint64 { return []uint64{cur} }, false},
		{"old, then current", func(old, cur uint64) []uint64 { return []uint64{old, cur} }, false},
		{"current, then old", func(old, cur uint64) []uint64 { return []uint64{cur, old} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &sessionState{userID: "ada", store: store.New(store.Config{}), wasLive: true, noRooms: true,
				savedState: savedState{saved: &memSaved{}}}
			st.loadSaved("", false)
			s := &Session{}
			var got []Unread
			sync := func() { s.syncUnread(st, onlyUnread(&got)) }
			st.store.ApplyMessage([]byte(from("3", "d", "bob")))
			sync()
			st.store.ApplyMessage([]byte(from("4", "d", "bob")))
			sync()
			if len(got) == 0 {
				t.Fatal("no Unread before the restart")
			}
			old := got[len(got)-1].Epoch
			// The room's log starts over (N3), and holds the same ids.
			st.store.ResetRoom("d")
			st.restartRead("d")
			st.store.ApplyMessage([]byte(from("3", "d", "bob")))
			st.store.ApplyMessage([]byte(from("4", "d", "bob")))
			sync()
			cur := got[len(got)-1].Epoch
			s.Read("ada", "d", 4, cur)
			sync()
			// A live edit makes message 3, read already, mention you.
			st.store.ApplyMessage([]byte(edit("3", "5", "d", "bob", "ada")))
			st.editMention("d", 3)
			sync()
			if u := got[len(got)-1]; old == cur || u.R != 4 || u.Edited != 3 || u.Epoch != cur {
				t.Fatalf("before the ReadEdited: %+v (epochs %d, %d), want R 4 and 3 edited", u, old, cur)
			}
			for _, epoch := range tc.reads(old, cur) {
				s.ReadEdited("d", 3, epoch)
			}
			sync()
			want := store.LogID(0)
			if tc.left {
				want = 3
			}
			if u := got[len(got)-1]; u.Edited != want {
				t.Errorf("after the ReadEdited: %+v, want edited mention %d", u, want)
			}
		})
	}
}

// N99, N3: a ReadEdited made before the connection changed to another
// account is dropped, though the new account has an edited mention at the
// same id: the epoch, not a user_id, tells it apart (resetReads). One at
// the new epoch applies.
func TestN99_EditedReadOfOldAccountDropped(t *testing.T) {
	st, s, _, got := epochState(t)
	sync := func() { s.syncUnread(st, onlyUnread(got)) }
	last := func() Unread { return (*got)[len(*got)-1] }
	old := st.epoch("d")
	st.userID = "eve"
	st.loadSaved("ada", false)
	st.resetReads()
	sync()
	cur := st.epoch("d")
	s.Read("eve", "d", 10, cur)
	sync()
	// A live edit makes message 10, read already, mention the new account.
	st.store.ApplyMessage([]byte(edit("10", "21", "d", "bob", "eve")))
	st.editMention("d", 10)
	sync()
	if u := last(); old == cur || u.RoomID != "d" || u.R != 10 || u.Edited != 10 || u.Epoch != cur {
		t.Fatalf("before the ReadEdited: %+v (epochs %d, %d), want d at R 10 and 10 edited", u, old, cur)
	}
	s.ReadEdited("d", 10, old)
	sync()
	if !st.reads["d"].edited[10] {
		t.Error("the previous account's ReadEdited cleared the mention")
	}
	s.ReadEdited("d", 10, cur)
	sync()
	if u := last(); u.RoomID != "d" || u.Edited != 0 {
		t.Errorf("after the ReadEdited at the new epoch: %+v, want no edited mention", u)
	}
}
