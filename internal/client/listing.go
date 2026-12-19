package client

import (
	"encoding/json/jsontext"

	"github.com/laraande/apron-tui/internal/proto"
)

// list sends room_list after sign-in (docs/DESIGN.md §5.2 step 6).
func (l *loop) list() error {
	l.setState(Listing, "")
	call, err := l.request("", proto.MethodRoomList, map[string]any{"filter": "joined", "members": true})
	if err != nil {
		return l.endLost()
	}
	l.listID = call.ID
	l.after(ReadTimeout, call.ID)
	return nil
}

func (l *loop) applyList(res jsontext.Value) error {
	rl, err := proto.DecodeResult[proto.RoomListResult](res)
	if err != nil {
		return l.endRetry("the server's room list is invalid", "")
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
	for _, id := range roomIDs(rl.Joined) { // F30: valid ids only
		inJoined[id] = true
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
	// F8, F14: at most the room limit get a row (the watched room, the rooms
	// with a row, then the listing's order); the others are joined with no
	// row and are not tracked (F9). RoomsListed names every joined room
	// (F18).
	all := dedupRooms(l.roomsOf(rl.Joined))
	joined, noRow := l.st.side.capListing(all, l.s.watched())
	kept := make(map[string]bool, len(joined))
	for _, r := range joined {
		kept[r.ID] = true
	}
	for i := range joined {
		joined[i].Tracked = l.trackable(joined[i].ID)
	}
	// F27: a room the listing leaves without a row is joined, so not one
	// the server still offers; the rooms dropped before are named again.
	l.st.side.nj.joined(noRow...)
	// F34, F35: the dropped rooms are named again, and a dropped one this
	// listing keeps reads as first listed, not as joined while running.
	wasDropped, droppedMore := l.st.side.dropped, l.st.side.droppedMore
	l.st.side.clearDropped()
	l.relist = false // F37: this listing is the one asked for
	// A room no longer a row stops being tracked, keeping what it holds
	// (F16: untrack with apply, as untrackAll does), before the rows change.
	for _, id := range sortedKeys(l.st.tracks) {
		if !kept[id] && inJoined[id] {
			l.untrack(id, true)
		}
	}
	for _, r := range all {
		l.store.SetRowless(r.ID, !kept[r.ID])
	}
	l.st.side.listing(joined, false)
	l.sendRooms()
	byID := make(map[string]Room, len(joined))
	for _, r := range joined {
		byID[r.ID] = r
	}
	listed := make([]Room, 0, len(all))
	for _, r := range all {
		if k, ok := byID[r.ID]; ok {
			r = k // with its Tracked
		} else {
			r.Tracked = false // F31: no row, no tracking
		}
		listed = append(listed, r)
	}
	l.emit(RoomsListed{Joined: listed, NoRow: noRow})
	l.goLive()
	l.trackListed(inJoined, kept, func(id string) bool {
		return wasDropped[id] || droppedMore && !l.st.listedRooms[id]
	})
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
	skipSet := make(map[string]bool, len(skip))
	for _, id := range skip {
		skipSet[id] = true
	}
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) && !skipSet[h.RoomID] {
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

// dedupRooms keeps the first of each room_id (a listing that names a room
// twice names it once, F14).
func dedupRooms(rooms []Room) []Room {
	seen := make(map[string]bool, len(rooms))
	out := rooms[:0:0]
	for _, r := range rooms {
		if !seen[r.ID] {
			seen[r.ID] = true
			out = append(out, r)
		}
	}
	return out
}
