package ui

import (
	"testing"

	"github.com/laraande/apron-tui/internal/client"
)

// A RoomList keeps the room of a row whose name and place did not change,
// sort key and read state included, and takes its marks; a row whose
// title or people changed is made anew, keeping its read state.
func TestRoomsListKeepsUnchangedRoom(t *testing.T) {
	ppl := &client.People{Known: true}
	s := &server{}
	s.roomsList(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "a", Title: "Alpha", Tracked: true}},
		{Room: client.Room{ID: "b", People: ppl}},
	}})
	a, b := s.rooms["a"], s.rooms["b"]
	a.read.unread, b.read.unread = 3, 4

	s.roomsList(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "a", Title: "Alpha", Tracked: true}, Ready: true},
		{Room: client.Room{ID: "b", People: ppl}, Changed: true},
	}})
	if s.rooms["a"] != a || s.rooms["b"] != b {
		t.Fatalf("unchanged rooms made anew")
	}
	if !a.ready || !b.changed {
		t.Errorf("marks not taken: a.ready %v, b.changed %v", a.ready, b.changed)
	}

	s.roomsList(client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "a", Title: "Beta", Tracked: true}, Ready: true},
		{Room: client.Room{ID: "b", People: &client.People{Known: true, More: 1}}},
	}})
	na, nb := s.rooms["a"], s.rooms["b"]
	if na == a || nb == b {
		t.Fatalf("changed rooms kept")
	}
	if na.key == a.key || na.read.unread != 3 || nb.read.unread != 4 {
		t.Errorf("key %q (was %q), read %d %d", na.key, a.key, na.read.unread, nb.read.unread)
	}
}
