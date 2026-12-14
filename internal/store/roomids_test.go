package store

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"testing"
)

func TestRoomIDs(t *testing.T) {
	s := New(Config{History: true})
	s.SetJoined("b", true)
	s.SetJoined("a", true)
	s.SetJoined("c", true)
	s.SetJoined("c", false)
	if got := s.RoomIDs(true); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("joined %v", got)
	}
	if got := s.RoomIDs(false); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("all %v", got)
	}
}

// UsersHeld: the members of kept rooms, from a complete list or a joined
// membership, and the authors of kept messages; not a member who left
// (docs/DESIGN.md §4.6, slice M2.4f1 B5).
func TestUsersHeld(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"q","log_id":"13","members":[{"user_id":"bo"},{"user_id":"ada"}]}`), FromFrame)
	s.ApplyMembership(jsontext.Value(`{"log_id":"14","room_id":"r","members":[{"user":{"user_id":"cy"},"joined":true}]}`))
	s.ApplyMembership(jsontext.Value(`{"log_id":"15","room_id":"r","members":[{"user":{"user_id":"dee"},"joined":false}]}`))
	s.ApplyMessage(msgFrom(20, "r", "eve"))
	got := s.UsersHeld()
	want := map[string]bool{"ada": true, "bo": true, "cy": true, "eve": true}
	if !maps.Equal(got, want) {
		t.Errorf("held %v", got)
	}
}

// UsersHeld follows the member list as Members merges it: a member who
// left after the complete list is not held, nor is a joined membership at
// or before the list's position that the list leaves out (§4.2.2; found by
// the code review).
func TestUsersHeldFollowsMembers(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"q","latest_log_id":"13","members":[{"user_id":"bo"},{"user_id":"ada"}]}`), FromFrame)
	s.ApplyMembership(jsontext.Value(`{"log_id":"12","room_id":"q","members":[{"user":{"user_id":"old"},"joined":true}]}`))
	s.ApplyMembership(jsontext.Value(`{"log_id":"20","room_id":"q","members":[{"user":{"user_id":"bo"},"joined":false}]}`))
	s.ApplyMembership(jsontext.Value(`{"log_id":"21","room_id":"q","members":[{"user":{"user_id":"cy"},"joined":true}]}`))
	ms, _ := s.Members("q")
	var members []string
	for _, m := range ms {
		members = append(members, m.UserID)
	}
	if !slices.Equal(members, []string{"ada", "cy"}) {
		t.Fatalf("members %v", members)
	}
	want := map[string]bool{"ada": true, "cy": true}
	if got := s.UsersHeld(); !maps.Equal(got, want) {
		t.Errorf("held %v", got)
	}
}
