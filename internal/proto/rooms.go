package proto

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Methods of capabilities rooms (§4.2), history (§4.3), and reactions (§4.7).
const (
	MethodRoomList   = "room_list"
	MethodRoomUpdate = "room_update"
	MethodRoomJoin   = "room_join"  // §4.2.2
	MethodRoomLeave  = "room_leave" // §4.2.2
	MethodRoomSet    = "room_set"   // §4.2.4
	MethodHistory    = "history"
	MethodReactions  = "reactions"
)

// The record arrays below stay raw: each element is a record that the store
// decodes on its own, so one malformed record drops that record only, and
// the store keeps each record's bytes for exact replay and saves (§2.3).

// History is the params of history (§4.3). Bounds are log_ids, inclusive.
type History struct {
	RoomID string `json:"room_id,omitzero"`
	After  string `json:"after,omitzero"`
	Before string `json:"before,omitzero"`
	Limit  int    `json:"limit,omitzero"`
}

// HistoryResult is the result of history (§4.3). Fields that a valid page
// must have, or may have as null, are Opt so that validation can tell an
// absent member from a null one (docs/DESIGN.md §6.5). A result that does
// not decode (more or a record array of the wrong type) is an invalid page:
// the room's recovery fails, as for a page that store.ValidatePage rejects.
type HistoryResult struct {
	Rooms        Opt[[]jsontext.Value] `json:"rooms,omitzero"`
	Messages     Opt[[]jsontext.Value] `json:"messages,omitzero"`
	Reactions    Opt[[]jsontext.Value] `json:"reactions,omitzero"`
	Memberships  Opt[[]jsontext.Value] `json:"memberships,omitzero"`
	FirstLogID   Opt[string]           `json:"first_log_id,omitzero"`
	LastLogID    Opt[string]           `json:"last_log_id,omitzero"`
	More         Opt[bool]             `json:"more,omitzero"`
	LatestLogID  Opt[string]           `json:"latest_log_id,omitzero"`
	HistoryLogID Opt[string]           `json:"history_log_id,omitzero"` // null: nothing can be read
}

// RoomListResult is the result of room_list (§4.2.1).
type RoomListResult struct {
	Joined    []jsontext.Value `json:"joined,omitzero"`
	NotJoined []jsontext.Value `json:"not_joined,omitzero"`
	Left      []jsontext.Value `json:"left,omitzero"`
	Users     []jsontext.Value `json:"users,omitzero"`
}

// RoomUpdate is the params of room_update (§4.2.3).
type RoomUpdate struct {
	Joined      []jsontext.Value `json:"joined,omitzero"`
	Left        []jsontext.Value `json:"left,omitzero"`
	Memberships []jsontext.Value `json:"memberships,omitzero"`
	Updated     []jsontext.Value `json:"updated,omitzero"`
	Users       []jsontext.Value `json:"users,omitzero"`
}

// Unmarshal decodes a server value the way every frame is decoded (N29):
// invalid UTF-8 becomes U+FFFD and a repeated member takes its last value.
func Unmarshal(v []byte, out any) error {
	return json.Unmarshal(v, out, decodeOpts)
}
