package client

import (
	"slices"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// RoomRules sends, before each event, the RoomList or RoomMarks the session
// sends before it (the loop's hook for that event), and none when the rooms
// did not change.
func TestRoomRulesApply(t *testing.T) {
	var rr RoomRules
	rr.Seed(RoomList{Rooms: []RoomRow{{Room: Room{ID: "s", Tracked: true}, Ready: true}}})
	for _, step := range []struct {
		name   string
		ev     Event
		want   []string // nil: nothing sent
		listed bool
	}{
		{"seeded, no change", StateChanged{State: Connecting}, nil, false},
		{"rooms and history", ServerChanged{Server: proto.Server{Capabilities: []string{"rooms", "history"}}}, nil, false},
		{"first sign-in", SignedIn{You: proto.User{UserID: "u"}}, nil, false},
		// N62: the first listing refused as unsupported: live without one.
		{"first listing", StateChanged{State: Listing}, nil, false},
		{"first refused: live", StateChanged{State: Live}, []string{"s:r"}, false},
		{"reconnect", StateChanged{State: Connecting}, nil, false},
		{"listing", StateChanged{State: Listing}, nil, false},
		{"full listing", RoomsListed{Joined: []Room{{ID: "s", Tracked: true}, {ID: "a", Tracked: true}, {ID: "t", Parent: "a"}}}, []string{"a:t", "s:t", "t:"}, true},
		{"recovered", RoomRecovered{RoomID: "a"}, []string{"marks", "a:r"}, false},
		{"recovery live", RoomRecovery{RoomID: "s", Phase: PhaseLive}, nil, false},
		{"recovery failed", RoomRecovery{RoomID: "s", Phase: PhaseFailed}, []string{"marks", "s:rf"}, false},
		{"live, listed", StateChanged{State: Live}, nil, false},
		{"message, listed", MessageApplied{Message: proto.Message{RoomID: "m"}, Change: ChangeNew}, nil, false},
		{"same user", SignedIn{You: proto.User{UserID: "u"}, Previous: "u"}, nil, false},
		{"same account", IdentityChanged{SameAccount: true}, nil, false},
		{"another user", SignedIn{You: proto.User{UserID: "v"}, Previous: "u"}, []string{"marks", "a:"}, false},
		{"recovered again", RoomRecovered{RoomID: "a"}, []string{"marks", "a:r"}, false},
		{"another account", IdentityChanged{}, []string{"marks", "a:"}, false},
		// N62, N84: a listing again on the live connection, refused as
		// unsupported (loop.go, listID): live without a listing.
		{"listing again", StateChanged{State: Listing}, nil, false},
		{"refused: live", StateChanged{State: Live}, []string{"a:", "s:rf", "t:"}, false},
		{"refused: learns", MessageApplied{Message: proto.Message{RoomID: "m"}, Change: ChangeNew}, []string{"a:", "m:", "s:rf", "t:"}, false},
		{"partial listing", RoomsListed{Joined: []Room{{ID: "p"}, {ID: "a", Title: "kept out"}}, Partial: true}, []string{"a:", "m:", "p:", "s:rf", "t:"}, false},
		{"no rooms nor history", ServerChanged{Server: proto.Server{}}, nil, false},
		{"no rooms: learns", MessageApplied{Message: proto.Message{RoomID: "n"}, Change: ChangeNew}, []string{"a:", "m:", "n:", "p:", "s:rf", "t:"}, false},
		{"other events", Unread{RoomID: "a"}, nil, false},
		{"signed out", StateChanged{State: SignedOut}, []string{}, false},
		// An empty listing sends Listed alone, and so does the sign-out
		// after it.
		{"empty listing", RoomsListed{}, []string{}, true},
		{"signed out again", StateChanged{State: SignedOut}, []string{}, false},
	} {
		ev, ok := rr.Apply(step.ev)
		var got []string
		listed := false
		switch ev := ev.(type) {
		case RoomList:
			got, listed = rowsOf(ev), ev.Listed
		case RoomMarks:
			got = append([]string{"marks"}, marksOf(ev)...)
		}
		switch {
		case step.want == nil && ok:
			t.Errorf("%s: sent %v", step.name, got)
		case step.want != nil && !ok:
			t.Errorf("%s: sent none", step.name)
		case ok && (!slices.Equal(got, step.want) || listed != step.listed):
			t.Errorf("%s: rows %v listed %v, want %v listed %v", step.name, got, listed, step.want, step.listed)
		}
	}
}
