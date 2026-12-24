package ui

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
)

// The tests feed a shell session events by hand. A session sends the
// sidebar's rooms as a RoomList, or their marks alone as a RoomMarks, just
// before the event that changed them, if any
// (internal/client/roomlist.go). feed works that out with the
// session's own rules (client.RoomRules), one per server's session; a new
// session's start from the rooms shown, as connect seeds it. After a
// RoomList or RoomMarks a test feeds itself, the rules' rooms are those
// shown.

// rules is server i's room rules for the shell's tests.
type rules struct {
	// sess is the session they stand for: a new one starts from the rooms
	// shown, as connect seeds it (client.Session.SeedRooms).
	sess *client.Session
	rr   client.RoomRules
}

// rulesBy are the rules of each shell the tests feed, by server.
var rulesBy = map[*Shell]map[int]*rules{}

// rulesOf is the rules of server i's session; a new session's start
// from the rooms m shows.
func rulesOf(m *Shell, i int) *client.RoomRules {
	if rulesBy[m] == nil {
		rulesBy[m] = map[int]*rules{}
	}
	var sess *client.Session
	if i >= 0 && i < len(m.servers) {
		sess = m.servers[i].session
	}
	if r := rulesBy[m][i]; r != nil && r.sess == sess {
		return &r.rr
	}
	r := &rules{sess: sess}
	if sess != nil {
		r.rr.Seed(m.servers[i].roomList())
	}
	rulesBy[m][i] = r
	return &r.rr
}

// roomEdit is a change of server i's rows that comes only in a RoomList
// (a room_update, among others: client.RoomRules): feed
// sends the rooms m shows, changed by edit, as server i's RoomList, and
// nothing when the edit changed none, as the session sends none then.
type roomEdit struct {
	i    int
	edit func(rows map[string]client.RoomRow)
}

// list is the RoomList of the rooms m shows of server i, changed by e.
func (e roomEdit) list(m *Shell) client.RoomList {
	rl := m.servers[e.i].roomList()
	rows := map[string]client.RoomRow{}
	for _, r := range rl.Rooms {
		rows[r.ID] = r
	}
	e.edit(rows)
	rl.Rooms = make([]client.RoomRow, 0, len(rows))
	for _, r := range rows {
		rl.Rooms = append(rl.Rooms, r)
	}
	slices.SortFunc(rl.Rooms, func(a, b client.RoomRow) int { return strings.Compare(a.ID, b.ID) })
	return rl
}

// roomsPut sets the rows of rooms on server i: a new row has no marks, a
// row there keeps its own.
func roomsPut(i int, rooms ...client.Room) roomEdit {
	return roomEdit{i, func(rows map[string]client.RoomRow) {
		for _, r := range rooms {
			o := rows[r.ID]
			rows[r.ID] = client.RoomRow{Room: r, Ready: o.Ready, Failed: o.Failed, Changed: o.Changed}
		}
	}}
}

// roomsLeave takes the rows of ids away from server i.
func roomsLeave(i int, ids ...string) roomEdit {
	return roomEdit{i, func(rows map[string]client.RoomRow) {
		for _, id := range ids {
			delete(rows, id)
		}
	}}
}

// threadMark is a change of the ◦ of server i's thread id
// (client.RoomMark.Changed): feed sends it as server i's RoomMarks, with the
// row's other marks as m shows them, and nothing when m has no such row or
// the ◦ stays, as the session sends none then.
type threadMark struct {
	i       int
	id      string
	changed bool
}

// roomsMark sets the ◦ of server i's thread id.
func roomsMark(i int, id string, changed bool) threadMark { return threadMark{i, id, changed} }

// marks is the RoomMarks of e, and whether the session sends one.
func (e threadMark) marks(m *Shell) (client.RoomMarks, bool) {
	r := m.servers[e.i].rooms[e.id]
	if r == nil || r.changed == e.changed {
		return client.RoomMarks{}, false
	}
	return client.RoomMarks{Rooms: []client.RoomMark{{ID: e.id, Ready: r.ready, Failed: r.failed, Changed: e.changed}}}, true
}
