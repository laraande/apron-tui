package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// A RoomMarks sets the marks of the rows it names and nothing else: no
// order, name or sort key is worked out again, and a row the shell does not
// have is ignored (fix-sidebar-row-marks F5).
func TestRoomMarksSetOnlyMarks(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 22, servers, ev...)
	s := &m.servers[0]
	r := s.rooms["ops"]
	// A key a reorder would move, and a title a new name would replace.
	r.key = "~last"
	order, rooms := slices.Clone(m.order), len(s.rooms)
	title := r.title
	feed(m, serverMsg{0, client.RoomMarks{Rooms: []client.RoomMark{
		{ID: "nope", Ready: true},
		{ID: "ops", Ready: true, Failed: true, Changed: true},
	}}})
	if s.rooms["ops"] != r || !r.ready || !r.failed || !r.changed {
		t.Errorf("marks not set: %+v", r)
	}
	if r.key != "~last" || r.title != title || !slices.Equal(m.order, order) || len(s.rooms) != rooms {
		t.Errorf("more than marks changed: key %q, order %v", r.key, m.order)
	}
}

// A thread's ◦ comes and goes in the sidebar with a RoomMarks (F5).
func TestRoomMarksThreadMark(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 22, servers, ev...)
	mark := func(changed bool) bool {
		feed(m, serverMsg{0, client.RoomMarks{Rooms: []client.RoomMark{{ID: "o1", Changed: changed}}}})
		return strings.Contains(plainScreen(m), "◦")
	}
	if !mark(true) {
		t.Errorf("no ◦:\n%s", plainScreen(m))
	}
	if mark(false) {
		t.Errorf("◦ stays:\n%s", plainScreen(m))
	}
}

// Enter on an Apron link to a message of a room that catches up again, the
// server having dropped history and brought it back, waits for the recovery
// before it says that the message is not loaded (F7).
func TestRoomMarksApronLinkWaitsForCatchUp(t *testing.T) {
	frame := func(caps ...string) serverMsg {
		return serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: caps}}}
	}
	ws := waitOn(t, 100, 20, toOps(5), opsList(true),
		frame("rooms"), frame("rooms", "history"),
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops", Tracked: true}}}})
	feed(ws.m, waitOps(0, manyRecs(5)...)) // the view, without the message
	if ws.m.msgWait == nil || noteText(ws.m) != "" {
		t.Fatalf("while catching up: waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
	}
	// RoomRules turns it into the RoomMarks the session sends before it.
	feed(ws.m, serverMsg{0, client.RoomRecovered{RoomID: "o"}})
	if ws.m.msgWait == nil || noteText(ws.m) != notLoaded {
		t.Errorf("caught up: waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
	}
}
