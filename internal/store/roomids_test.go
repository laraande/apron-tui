package store

import (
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
