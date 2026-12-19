package client

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The joined rooms of the session's server as the sidebar draws them
// (docs/DESIGN.md §3, §8.4): the session keeps them and sends them whole,
// as a RoomList, each time they change. Every function here runs on the
// loop goroutine, or on Run's between connections.

// RoomList is the joined rooms of the session's server, whole
// (docs/DESIGN.md §3): sent when they change, just before the event that
// changed them, if any; the sidebar is drawn from it.
type RoomList struct {
	Rooms []RoomRow // sorted by room_id
	// Listed: a full listing came on this connection (§4.2.1). Until it
	// does, the rooms shown may be an earlier connection's.
	Listed bool
}

// RoomRow is one room of a RoomList.
type RoomRow struct {
	Room
	// Ready: a Tracked room recovered once since the account signed
	// in, or its recovery failed: what it shows is caught up as far as
	// it goes. Until then the sidebar shows … in place of a count
	// (docs/DESIGN.md §4.5). It matters only for a Tracked row: a
	// direct room shows no … whatever Ready says (it keeps the Ready of
	// a time it was tracked).
	Ready bool
	// Failed: its last recovery failed. A failure is reported once until
	// a recovery completes, so another account does not bring its …
	// back.
	Failed bool
	// Changed: a joined thread that is not open has news since its saved
	// position T, the sidebar's ◦ (docs/DESIGN.md §6.4 "Threads", §8.4;
	// slice M3.1a B3). It goes when the thread is opened, marked read,
	// left, or the server lost history or rooms.
	Changed bool
}

func (RoomList) event() {}

// sidebar is what the session keeps to send RoomList: the rooms, and the
// state their rules read.
type sidebar struct {
	rows map[string]*RoomRow
	// listed: a full listing came on this connection; live: the
	// connection is Live; hasRooms: the latest server frame has rooms.
	// hasRooms follows every server frame, as the UI's rule did
	// (ServerChanged); sessionState.noRooms follows them only once
	// signed in (serverChanged, authResult), since it decides the
	// account's marks (N127).
	listed, live, hasRooms bool
	// sent is the RoomList last sent. dirty: the rooms may differ from
	// it; each change sets it, so that send costs nothing when nothing
	// changed (a history page applies many messages; the Pi budget).
	sent  RoomList
	dirty bool
	// nj is the rooms not joined (notjoined.go); the hooks below that
	// empty the sidebar empty it too (slice M3.1d1, B5).
	nj notJoined
	// max is the most rows a room learned without a full listing may
	// make (the store's room limit; zero: its default), log says when one
	// is refused, and warned that it did, until a sign-out empties the rows.
	max    int
	log    *slog.Logger
	warned bool
}

// learn adds the row of a room learned without a full listing, unless the
// sidebar holds as many rows as the room limit: every row counts. The
// first refusal is logged, once until a sign-out. It reports whether the
// room is a row after it.
func (sb *sidebar) learn(r Room) bool {
	if sb.rows[r.ID] != nil {
		return true
	}
	limit := store.Limits{Rooms: sb.max}.WithDefaults().Rooms // the store's own
	if len(sb.rows) >= limit {
		if !sb.warned && sb.log != nil {
			sb.log.Info("rooms learned without a listing reached the limit; later rooms are not listed", "limit", limit)
		}
		sb.warned = true
		return false
	}
	sb.put(r)
	return true
}

// put sets the row of r, keeping its marks when it has one.
func (sb *sidebar) put(r Room) {
	if sb.rows == nil {
		sb.rows = map[string]*RoomRow{}
	}
	row := &RoomRow{Room: r}
	if o := sb.rows[r.ID]; o != nil {
		row.Ready, row.Failed, row.Changed = o.Ready, o.Failed, o.Changed
	}
	sb.rows[r.ID] = row
	sb.dirty = true
}

// seed puts in place the rooms a RoomList holds, as the one last sent
// (Session.SeedRooms).
func (sb *sidebar) seed(rl RoomList) {
	sb.rows, sb.listed = map[string]*RoomRow{}, rl.Listed
	for _, r := range rl.Rooms {
		sb.rows[r.ID] = &r
	}
	sb.sent = RoomList{Listed: rl.Listed, Rooms: slices.Clone(rl.Rooms)}
	slices.SortFunc(sb.sent.Rooms, func(a, b RoomRow) int { return strings.Compare(a.ID, b.ID) })
	// The rows are what was sent: nothing to send until one changes.
	sb.dirty = false
}

// listing applies a listing of the joined rooms. A full one replaces the
// rooms (docs/DESIGN.md §5.2 step 6); a room that recovered once keeps
// its marks. A partial one (N6: rooms found without rooms; more may
// come) adds the rooms it names, up to the room limit (learn), and
// returns those the sidebar holds after it.
func (sb *sidebar) listing(joined []Room, partial bool) []Room {
	if partial {
		kept := joined[:0:0]
		for _, r := range joined {
			if sb.learn(r) {
				kept = append(kept, r)
			}
		}
		return kept
	}
	old := sb.rows
	sb.rows, sb.listed, sb.dirty = map[string]*RoomRow{}, true, true
	for _, r := range joined {
		sb.nj.joined(r.ID)
		row := &RoomRow{Room: r}
		if o := old[r.ID]; o != nil {
			row.Ready, row.Failed, row.Changed = o.Ready, o.Failed, o.Changed
		}
		sb.rows[r.ID] = row
	}
	return joined
}

// update applies a room_update (§4.2.3): rooms joined, records that
// changed, rooms left. An update of a room not joined adds none. N39: a
// room in both joined and left is left (the caller leaves it out of
// joined).
func (sb *sidebar) update(joined, updated []Room, left []string) {
	for _, r := range joined {
		sb.nj.joined(r.ID) // B5
	}
	for _, r := range slices.Concat(joined, updated) {
		if sb.rows[r.ID] == nil && !slices.Contains(joined, r) {
			continue
		}
		sb.put(r)
	}
	for _, id := range left {
		if sb.rows[id] != nil {
			delete(sb.rows, id)
			sb.dirty = true
		}
	}
}

// recovered marks a room recovered: it is ready, and no longer failed.
func (sb *sidebar) recovered(id string) {
	if r := sb.rows[id]; r != nil {
		r.Ready, r.Failed = true, false
		sb.dirty = true
	}
}

// recoveryFailed marks a room whose recovery failed: it shows no …, and
// its failed mark comes with the pane's state rows and the counts.
func (sb *sidebar) recoveryFailed(id string) {
	if r := sb.rows[id]; r != nil {
		r.Ready, r.Failed = true, true
		sb.dirty = true
	}
}

// learns reports whether the rooms are learned from messages (§3.4,
// docs/DESIGN.md §8.4 fallback): the latest server frame has no rooms, or
// the connection went live without a listing (N62).
func (sb *sidebar) learns() bool { return !sb.hasRooms || (sb.live && !sb.listed) }

// message adds the room of a message, on a server that learns its rooms
// from messages: not from a transient notice, nor from an invalid id.
// title is from the room's record. Rooms learned this way stop at the
// store's room limit (docs/DESIGN.md §4.6), every row counted: a room
// past it gets no row, though its messages are still applied, and the
// session logs it once.
func (sb *sidebar) message(ch Change, room, title string) {
	if sb.learns() && ch != ChangeNotice && proto.ValidOpaqueID(room) && sb.rows[room] == nil {
		sb.learn(Room{ID: room, Title: title})
	}
}

// untrackAll marks every room direct: the session recovers none of them
// now, so none shows ….
func (sb *sidebar) untrackAll() {
	for _, r := range sb.rows {
		r.Tracked = false
	}
	sb.dirty = true
}

// server applies a server frame. A later one can remove history (P-M3):
// no room is recovered then. One that adds it tracks rooms at the next
// listing, which says so.
func (sb *sidebar) server(srv *proto.Server) {
	sb.hasRooms = srv.HasCapability("rooms")
	if !sb.hasRooms {
		sb.nj.clear(LostNoRooms) // B5
	}
	if !srv.HasCapability("history") {
		sb.untrackAll()
	}
}

// newAccount brings back the … of every tracked room that did not fail:
// for another account, what it shows is worked out again (docs/DESIGN.md
// §5.7); and its threads' marks go, since a new session sends only the
// marks it sets.
func (sb *sidebar) newAccount() {
	for _, r := range sb.rows {
		r.Ready, r.Changed = r.Failed, false
	}
	sb.dirty = true
	sb.nj.clear(LostAccount) // B5: another user_id
}

// state applies a new connection state.
func (sb *sidebar) state(st State) {
	sb.live, sb.dirty = st == Live, true
	switch st {
	case Live:
		if !sb.listed {
			// No listing on this connection: the session tracks no room
			// now (docs/DESIGN.md §5.2, N62).
			sb.untrackAll()
		}
	case Listing:
	case SignedOut:
		sb.listed = false
		sb.rows = nil
		sb.warned = false
		sb.nj.clear(LostSignedOut)
	default:
		// A new connection lists again.
		sb.listed = false
		sb.nj.endWait() // B5: a connection that ends ends the wait
	}
}

// listingRefused applies a listing refused as unsupported (N62): the
// connection has no listing now, as a first one, so the rooms are
// learned from messages; a listing for the previous account no longer
// says which rooms are joined (N84; the join and leave check reads it).
func (sb *sidebar) listingRefused() { sb.listed = false }

// threadChanged sets the ◦ of a thread that is a row.
func (sb *sidebar) threadChanged(id string, changed bool) {
	if r := sb.rows[id]; r != nil {
		r.Changed = changed
		sb.dirty = true
	}
}

// send sends the rooms as a RoomList when they differ from the last one
// sent, and then the rooms not joined, so that a room_update joined adds
// the row before the snapshot drops the room. When nothing changed them
// since (dirty), it does nothing.
func (sb *sidebar) send(emit func(Event)) {
	defer sb.nj.send(emit)
	if !sb.dirty {
		return
	}
	sb.dirty = false
	now := RoomList{Listed: sb.listed, Rooms: make([]RoomRow, 0, len(sb.rows))}
	for _, r := range sb.rows {
		now.Rooms = append(now.Rooms, *r)
	}
	slices.SortFunc(now.Rooms, func(a, b RoomRow) int { return strings.Compare(a.ID, b.ID) })
	if sameRoomList(now, sb.sent) {
		return
	}
	sb.sent = now
	emit(now)
}

// sameRoomList reports whether a and b say the same: People are compared
// by what they hold, as each listing makes them anew.
func sameRoomList(a, b RoomList) bool {
	return a.Listed == b.Listed && slices.EqualFunc(a.Rooms, b.Rooms, func(x, y RoomRow) bool {
		px, py := x.People, y.People
		x.People, y.People = nil, nil
		return x == y && samePeople(px, py)
	})
}

func samePeople(a, b *People) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Known == b.Known && a.More == b.More && slices.Equal(a.Others, b.Others)
}

// sendRooms sends the rooms when they changed (sidebar.send).
func (l *loop) sendRooms() { l.st.side.send(l.emit) }
