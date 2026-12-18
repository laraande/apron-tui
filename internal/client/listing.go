package client

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// list sends room_list after sign-in (docs/DESIGN.md §5.2 step 6).
func (l *loop) list() error {
	l.setState(Listing, "")
	call, err := l.request("", proto.MethodRoomList, map[string]any{"filter": "joined", "members": true})
	if err != nil {
		return l.end(Closed, "connection lost", 0)
	}
	l.listID = call.ID
	l.after(ReadTimeout, call.ID)
	return nil
}

func (l *loop) applyList(res jsontext.Value) error {
	rl, err := proto.DecodeResult[proto.RoomListResult](res)
	if err != nil {
		return l.end(Closed, "the server's room list is invalid", 0)
	}
	// After a change of identity, every room the new one has not joined
	// goes, joined or not (docs/DESIGN.md §5.7 step 4).
	before := l.store.RoomIDs(!l.newIdentity)
	l.store.ApplyRoomList(rl)
	name, was := l.yourName()
	l.noteMembers(rl.Joined, rl.NotJoined)
	l.noteNames(rl.Users)
	l.noteYou(name, was)
	l.capUsers()
	l.noteHeads(rl.Joined, true)
	// docs/DESIGN.md §5.2 step 6: the listing is full. A room kept from an
	// earlier connection that is not in joined goes, with its messages: a
	// new identity (a guest, D1) may not see it (§5.7 step 4, N39).
	inJoined := map[string]bool{}
	for _, raw := range rl.Joined {
		var r struct {
			RoomID string `json:"room_id"`
		}
		if proto.Unmarshal(raw, &r) == nil {
			inJoined[r.RoomID] = true
		}
	}
	for _, id := range before {
		if !inJoined[id] {
			l.store.SetJoined(id, false)
			l.store.ResetRoom(id)
		}
	}
	l.listed = true
	l.st.unlisted = false
	// RoomsListed comes before Live, with each room's Tracked as
	// trackListed is about to set it.
	joined := l.roomsOf(rl.Joined)
	for i := range joined {
		joined[i].Tracked = l.trackable(joined[i].ID)
	}
	l.st.side.listing(joined, false)
	l.sendRooms()
	l.emit(RoomsListed{Joined: joined})
	l.goLive()
	l.trackListed(inJoined)
	return nil
}

// dropUnlisted: N84, the identity changed to another account and no
// listing will come for it (room_list unsupported, or rooms gone). The
// rooms held are the previous identity's, so they go, as a listing would
// drop them (docs/DESIGN.md §5.7 step 4), and the pane shows rows again
// (found by the re-check of the review fixes).
func (l *loop) dropUnlisted() {
	if !l.st.unlisted {
		return
	}
	l.st.unlisted = false
	for _, id := range l.store.RoomIDs(false) {
		l.store.SetJoined(id, false)
		l.store.ResetRoom(id)
	}
}

// roomsOf is the rooms of records list, as stored: one per valid room_id,
// except those in skip.
func (l *loop) roomsOf(list []jsontext.Value, skip ...string) []Room {
	var out []Room
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) && !slices.Contains(skip, h.RoomID) {
			out = append(out, l.roomOf(h.RoomID, raw))
		}
	}
	return out
}

func (l *loop) roomTitle(id string) string {
	ri, ok := l.store.Room(id)
	if !ok || ri.Record == nil {
		return ""
	}
	var r struct {
		Title string `json:"title"`
	}
	_ = proto.Unmarshal(ri.Record, &r) // best effort: a record of the wrong shape leaves the field empty
	return r.Title
}

// roomIDs returns the valid room_id of each object of list.
func roomIDs(list []jsontext.Value) []string {
	var out []string
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) {
			out = append(out, h.RoomID)
		}
	}
	return out
}
