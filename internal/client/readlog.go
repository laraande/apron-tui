package client

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The read-state log (Config.ReadLog; reads.log in the UI,
// docs/CONFIGURATION.md "Files"): one line per decision about a room's read cursor R, so that a
// "new messages" divider in an unexpected place can be traced back across
// runs. Lines hold room ids, log_ids, counts and reasons; a room's title
// only on its listed line. Never message text, senders, or tokens.

// note writes one line to the read-state log; nothing without one.
func (st *sessionState) note(msg string, args ...any) {
	if st.rlog == nil {
		return
	}
	st.rlog.Log(context.Background(), slog.LevelInfo, msg, args...)
}

// whyNames is a ring's triggers by name, for the log: "mention,joined";
// a bit without a name here is given as its number.
func whyNames(w NotifyWhy) string {
	var names []string
	for _, n := range []struct {
		bit  NotifyWhy
		name string
	}{{WhyMention, "mention"}, {WhyReply, "reply"}, {WhyPrivate, "private"}, {WhyJoined, "joined"}} {
		if w&n.bit != 0 {
			names = append(names, n.name)
			w &^= n.bit
		}
	}
	if w != 0 {
		names = append(names, strconv.Itoa(int(w)))
	}
	return strings.Join(names, ",")
}

// noteListed logs a room as a listing or a room_update names it: its
// title, its head, and its parent when it is a thread, from the store's
// record (applied before).
func (st *sessionState) noteListed(room string) {
	if st.rlog == nil || st.store == nil {
		return
	}
	ri, ok := st.store.Room(room)
	if !ok {
		st.note("listed", "room", room)
		return
	}
	var r struct {
		Title  string `json:"title"`
		Parent string `json:"parent_room_id"`
	}
	if ri.Record != nil {
		_ = proto.Unmarshal(ri.Record, &r) // best effort: a record of the wrong shape leaves them empty
	}
	st.note("listed", "room", room, "title", r.Title, "parent", r.Parent, "head", ri.Head, "latest", ri.Latest)
}

// noteCounted logs a message a direct room counts as unread. edit: its
// snapshot is a later one than its creation (log_id above message_id,
// §2.2): an edit (§4.4), a server's update of an embed, upload or live
// text (§4.8), or a message first seen already edited (§4.3.4). moved: it
// was moved from another room (§4.4, prev_room_id). Either of a message
// from before the start counts in a direct room (fix-thread-edit-unread).
func (st *sessionState) noteCounted(room string, id, r store.LogID) {
	if st.rlog == nil {
		return
	}
	var lg store.LogID
	var moved bool
	if m, ok := st.store.Message(id); ok {
		lg, moved = m.Log, m.Moved
	}
	st.note("counted", "room", room, "message_id", id, "log_id", lg, "edit", lg > id, "moved", moved, "r", r)
}

// noteCleared logs a room whose history from its checkpoint on was
// discarded (§4.3.5): the store clears it and it recovers again, while R
// stays. why: floor-past-checkpoint (the room's floor passed C + 1, as
// after a server restart that lost history) or overtaken (a history page
// found the history discarded).
func (st *sessionState) noteCleared(room, why string) {
	if st.rlog == nil {
		return
	}
	var r store.LogID
	if rs := st.reads[room]; rs != nil {
		r = rs.r
	}
	st.note("room-cleared", "room", room, "why", why, "r", r)
}
