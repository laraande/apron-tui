package client

import (
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The joined rooms of the session's server as the sidebar draws them
// (docs/DESIGN.md §3, §8.4): the session keeps them and sends them whole,
// as a RoomList, each time they change; a change of their marks alone goes
// as a RoomMarks. Every function here runs on the loop goroutine, or on
// Run's between connections.

// RoomList is the joined rooms of the session's server, whole
// (docs/DESIGN.md §3): sent when a row came, went or changed other than in
// its marks, or Listed changed, just before the event that changed them,
// if any; the sidebar is drawn from it.
type RoomList struct {
	Rooms []RoomRow // sorted by room_id
	// Listed: a full listing came on this connection (§4.2.1). Until it
	// does, the rooms shown may be an earlier connection's.
	Listed bool
}

// RoomRow is one room of a RoomList. Ready, Failed and Changed are its
// marks.
type RoomRow struct {
	Room
	// Ready: a Tracked room recovered once since the account signed
	// in and since it last became tracked, or its recovery failed: what
	// it shows is caught up as far as it goes. Until then the sidebar
	// shows … in place of a count (docs/DESIGN.md §4.5). It matters only
	// for a Tracked row: a direct room shows no … whatever Ready says (it
	// keeps the Ready of a time it was tracked, which a row that is
	// tracked again drops, sidebar.row).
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

// RoomMarks is the marks of the rows whose marks changed since the last
// RoomList or RoomMarks, or since the rooms seeded (Session.SeedRooms), when
// nothing else of the rooms did, sorted by room_id (docs/DESIGN.md §3). A
// receiver applies each one, in order, to the rows it holds: what an earlier
// one said is not repeated. It is sent where the RoomList would be, so that
// n rooms catching up do not send n lists of n rows.
type RoomMarks struct {
	Rooms []RoomMark
}

// RoomMark is the marks of one room of a RoomMarks, as RoomRow has them.
type RoomMark struct {
	ID                     string
	Ready, Failed, Changed bool
}

func (RoomMarks) event() {}

// sidebar is what the session keeps to send RoomList: the rooms, and the
// state their rules read.
type sidebar struct {
	rows map[string]*RoomRow
	// held says that a tracked room is not recovered on its own (N13,
	// track.tooLarge): its row is ready and failed, as nothing will end a
	// …. Nil in RoomRules, which has no tracks.
	held func(room string) bool
	// listed: a full listing came on this connection; live: the
	// connection is Live; hasRooms: the latest server frame has rooms.
	// hasRooms follows every server frame, as the UI's rule did
	// (ServerChanged); sessionState.noRooms follows them only once
	// signed in (serverChanged, authResult), since it decides the
	// account's marks (N127).
	listed, live, hasRooms bool
	// sent is what the receiver holds: the RoomList last sent, with the
	// marks of each RoomMarks since. Its rows are the sidebar's own, never
	// an event's. dirty: a row or listed may differ from it; marked: the
	// rows whose marks may. Only a change sets either, so that send costs
	// nothing when nothing changed (a history page applies many messages;
	// the Pi budget).
	sent   RoomList
	dirty  bool
	marked map[string]bool
	// visited counts the rows the last send looked at: a send of marks
	// looks at the marked ones alone.
	visited int
	// nj is the rooms not joined (notjoined.go); the hooks below that
	// empty the sidebar empty it too (slice M3.1d1, B5).
	nj notJoined
	// threads is the threads not joined of one room (slice M3.7a3), which
	// follows the hooks of nj.
	threads threadList
	// max is the most rows a room learned without a full listing may
	// make (the store's room limit; zero: its default), log says when one
	// is refused, and warned that it did, until a sign-out empties the rows.
	//
	// The same limit caps the joined rooms (docs/DESIGN.md §4.6): a full
	// listing keeps at most that many, and a room_update joined room gets
	// a row only while there is room; joinedWarned is the log line of
	// that, once until a sign-out.
	max int
	// own are the rooms this session joined or created: always rows;
	// they go with a sign-out and another account.
	own map[string]bool
	// force is the room a one-room relist applies just now: it gets a row
	// whatever the limit, as a watched or own room does (relist.go).
	force string
	// dropped are the joined rooms with no row that the store dropped:
	// only those, oldest first (droppedQ, which may hold stale
	// entries: an entry counts only while its seq is the room's in
	// droppedSeq), at most the room limit and droppedExtra; past that the
	// oldest goes and droppedMore says that more were dropped than are
	// noted. They go with the next full listing, a refused one, the loss
	// of rooms, and a sign-out. Every rule asks sessionState.joinedNoRow.
	dropped     map[string]bool
	droppedSeq  map[string]uint64
	droppedQ    []droppedAt
	seq         uint64
	droppedMore bool
	// walked counts the parent steps of the last capListing: the walk is
	// linear in the listing whatever its chains (DESIGN §9.10).
	walked       int
	log          *slog.Logger
	warned       bool
	joinedWarned bool
}

// limit is the most rows the sidebar holds: the store's room limit.
func (sb *sidebar) limit() int { return store.Limits{Rooms: sb.max}.WithDefaults().Rooms }

// warnJoined logs the first joined room refused, once until a sign-out.
func (sb *sidebar) warnJoined() {
	if !sb.joinedWarned && sb.log != nil {
		sb.log.Info("joined rooms reached the limit; later rooms are not listed", "limit", sb.limit())
	}
	sb.joinedWarned = true
}

// exempt says that a room gets a row whatever the limit: one this
// session joined or created, and the room the UI or tail watches.
func (sb *sidebar) exempt(id, watched string) bool {
	return sb.own[id] || (watched != "" && id == watched) || (sb.force != "" && id == sb.force)
}

// ownJoin notes a room this session joined or created.
func (sb *sidebar) ownJoin(id string) {
	if sb.own == nil {
		sb.own = map[string]bool{}
	}
	sb.own[id] = true
}

// droppedExtra is how many dropped rooms the sidebar notes beyond its room
// limit, so a flood of rooms cannot grow the set without bound.
const droppedExtra = 64

// droppedAt is an entry of the dropped queue: the room, and the seq of the
// drop it notes.
type droppedAt struct {
	id  string
	seq uint64
}

// noted reports an entry that notes the room's current drop.
func (sb *sidebar) noted(e droppedAt) bool {
	return sb.dropped[e.id] && sb.droppedSeq[e.id] == e.seq
}

// drop notes a joined room with no row that the store dropped.
// Past the room limit and droppedExtra the oldest goes, one at a time, and
// droppedMore is set.
func (sb *sidebar) drop(id string) {
	if sb.dropped[id] {
		return
	}
	if sb.dropped == nil {
		sb.dropped, sb.droppedSeq = map[string]bool{}, map[string]uint64{}
	}
	for len(sb.dropped) >= sb.limit()+droppedExtra && len(sb.droppedQ) > 0 {
		old := sb.droppedQ[0]
		sb.droppedQ = sb.droppedQ[1:]
		if sb.noted(old) {
			delete(sb.dropped, old.id)
			delete(sb.droppedSeq, old.id)
			sb.droppedMore = true
		}
	}
	sb.seq++
	sb.dropped[id] = true
	sb.droppedSeq[id] = sb.seq
	sb.droppedQ = append(sb.droppedQ, droppedAt{id, sb.seq})
	if len(sb.droppedQ) > 2*(sb.limit()+droppedExtra) {
		// Stale entries (undropped, or dropped again since) are cleaned
		// out: each room keeps its current one.
		sb.droppedQ = slices.DeleteFunc(sb.droppedQ, func(e droppedAt) bool { return !sb.noted(e) })
	}
}

// undrop takes a room off the dropped ones: it has a row again, or left. Its
// queue entry goes stale, so that a later drop of it is the newest
// and eviction always takes the oldest drop; drop cleans stale entries
// out, so an undrop costs no scan of the queue (DESIGN §9.10).
func (sb *sidebar) undrop(id string) {
	if !sb.dropped[id] {
		return
	}
	delete(sb.dropped, id)
	delete(sb.droppedSeq, id)
}

// clearDropped forgets the dropped rooms and that more were dropped: a
// full listing names the joined rooms again, a refused one and the loss of
// rooms say that none is listed, and a sign-out ends the account.
func (sb *sidebar) clearDropped() {
	sb.dropped, sb.droppedSeq, sb.droppedQ, sb.droppedMore = nil, nil, nil, false
}

// capListing keeps of a full listing's rooms at most the room limit, and
// says which got no row (docs/DESIGN.md §4.6). The order: the watched
// room and those this session joined (kept whatever the limit), with
// saved positions (Config.Positions) those that have one, the rooms that
// have a row now, then the listing's order. A room named twice
// counts once. A thread is kept only with its parent, when the listing
// names the parent too (N162: a thread whose parent is not joined gets no
// row here): its parent comes first. kept and rowless keep the listing's
// order.
func (sb *sidebar) capListing(joined []Room, watched string, saved func(string) bool) (kept []Room, rowless []string) {
	uniq := dedupRooms(joined)
	byID := make(map[string]Room, len(uniq))
	for _, r := range uniq {
		byID[r.ID] = r
	}
	limit := sb.limit()
	if len(uniq) <= limit {
		return uniq, nil
	}
	keep := make(map[string]bool, limit)
	n := 0
	sb.walked = 0
	// The walks are bounded (DESIGN §9.10: a hostile listing of deep
	// chains costs the loop no more than a linear pass). bad: a room whose
	// chain is incomplete, a parent the listing does not name or a cycle,
	// which no later pick makes complete, since the forced picks come
	// first. budget: the parent steps the picks that are not forced may
	// take; past it, a room is kept only when its parent is (or it has
	// none). An honest listing, with threads a few levels deep, never
	// reaches it. stamp marks the rooms of the current walk.
	bad := map[string]bool{}
	budget := 3 * len(uniq)
	stamp, gen := map[string]int{}, 0
	pick := func(r Room, force bool) {
		if keep[r.ID] || !force && bad[r.ID] {
			return
		}
		// chain: the ancestors of r that the listing names and that are
		// not kept yet, nearest first (a thread of a thread keeps
		// them all). complete: every ancestor is kept or named.
		var chain []Room
		complete, fits := true, true
		gen++
		stamp[r.ID] = gen
		for cur := r; cur.Parent != "" && !keep[cur.Parent]; {
			if !force {
				if budget <= 0 || n+len(chain)+2 > limit {
					fits = false // the chain and r cannot fit, or no steps left
					break
				}
				budget--
			}
			sb.walked++
			pr, ok := byID[cur.Parent]
			if !ok || stamp[cur.Parent] == gen {
				complete = false // a parent the listing does not name has no row
				break
			}
			stamp[pr.ID] = gen
			chain = append(chain, pr)
			cur = pr
		}
		if !force && !complete {
			bad[r.ID] = true
			for _, p := range chain {
				bad[p.ID] = true // each one's chain holds the same gap
			}
			return
		}
		if !force && (!fits || n+len(chain)+1 > limit) {
			return
		}
		for _, p := range chain {
			keep[p.ID] = true
			n++
		}
		keep[r.ID] = true
		n++
	}
	if r, ok := byID[watched]; ok {
		pick(r, true)
	}
	for _, r := range uniq {
		if sb.own[r.ID] {
			pick(r, true)
		}
	}
	// with saved positions (tail --resume) the rooms that have one
	// come next, so each keeps its row run after run; not forced, so the
	// limit and the walk budget hold.
	if saved != nil {
		for _, r := range uniq {
			if n >= limit {
				break
			}
			if saved(r.ID) {
				pick(r, false)
			}
		}
	}
	for _, r := range uniq {
		if n >= limit {
			break
		}
		if sb.rows[r.ID] != nil {
			pick(r, false)
		}
	}
	for _, r := range uniq {
		if n >= limit {
			break
		}
		pick(r, false)
	}
	for _, r := range uniq {
		if keep[r.ID] {
			kept = append(kept, r)
		} else {
			rowless = append(rowless, r.ID)
		}
	}
	if len(rowless) > 0 {
		sb.warnJoined()
	}
	return kept, rowless
}

// admit says which of the rooms a room_update joins get no row: those not
// rows yet once the sidebar is full, counting the rows that left frees
// (each room of left once) and the rows this frame admits.
// A room this session joined and the watched room always get one. A
// thread gets one only while its parent has one (N162): its parent comes
// first when the frame names both, and a parent that is joined with no row
// takes its threads with it; joinedNow says which rooms are joined.
// It logs the first refusal.
func (sb *sidebar) admit(joined []Room, left []string, watched string, joinedNow func(string) bool) map[string]bool {
	leftSet := make(map[string]bool, len(left))
	free := sb.limit() - len(sb.rows)
	for _, id := range left {
		if !leftSet[id] {
			leftSet[id] = true
			if sb.rows[id] != nil {
				free++
			}
		}
	}
	byID := make(map[string]Room, len(joined))
	for _, r := range joined {
		if !leftSet[r.ID] {
			byID[r.ID] = r
		}
	}
	has := func(id string) bool { return sb.rows[id] != nil && !leftSet[id] }
	admitted, refused, visiting := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// try admits r, and its parent first. force: r is exempt, or a thread
	// that is brings its parent: the limit does not refuse it.
	var try func(r Room, force bool) bool
	try = func(r Room, force bool) bool {
		force = force || sb.exempt(r.ID, watched)
		switch {
		case has(r.ID) || admitted[r.ID]:
			return true
		case visiting[r.ID] || refused[r.ID] && !force:
			return false
		}
		visiting[r.ID] = true
		defer delete(visiting, r.ID)
		ok := true
		if p := r.Parent; p != "" && !has(p) && !admitted[p] {
			if pr, in := byID[p]; in {
				// An exempt thread brings its parent.
				if !try(pr, force) && !force {
					ok = false
				}
			} else if !leftSet[p] && joinedNow(p) {
				ok = force // joined with no row: its threads have none
			} else if free <= 0 {
				ok = force // a parent the session does not know has none
			}
		}
		if ok && free <= 0 && !force {
			ok = false
		}
		if !ok {
			refused[r.ID] = true
			sb.warnJoined()
			return false
		}
		delete(refused, r.ID)
		free--
		admitted[r.ID] = true
		return true
	}
	for _, r := range joined {
		if !leftSet[r.ID] {
			try(r, false)
		}
	}
	if len(refused) == 0 {
		return nil
	}
	return refused
}

// learn adds the row of a room learned without a full listing, unless the
// sidebar holds as many rows as the room limit: every row counts. The
// first refusal is logged, once until a sign-out. It reports whether the
// room is a row after it.
func (sb *sidebar) learn(r Room) bool {
	if sb.rows[r.ID] != nil {
		return true
	}
	limit := sb.limit()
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

// put sets the row of r, in place of the one it has.
func (sb *sidebar) put(r Room) {
	if sb.rows == nil {
		sb.rows = map[string]*RoomRow{}
	}
	sb.replace(r, sb.rows[r.ID])
}

// replace sets the row of r in place of old (nil for none), with the marks
// row gives it, and notes for send what differs: a row that says the same
// again, as each history page with memberships brings it, notes nothing.
func (sb *sidebar) replace(r Room, old *RoomRow) {
	row := sb.row(r, old)
	sb.rows[r.ID] = row
	switch {
	case old == nil || !sameRoom(r, old.Room):
		sb.dirty = true
	case row.Ready != old.Ready || row.Failed != old.Failed || row.Changed != old.Changed:
		sb.noteMarks(r.ID)
	}
}

// row is r as a row, with the marks of old, the row it replaces (nil for
// none). A row that goes from direct to tracked catches up anew, so it
// keeps no Ready and no Failed. A tracked room that is held back (N13) has
// both.
//
// N19: on a server whose frame before sign-in lacks history and whose whole
// frame has it, each reconnect makes the rows direct and tracked again, so
// each tracked room's row shows … until its recovery ends (by completing or
// failing); a room held back under N13 shows none.
func (sb *sidebar) row(r Room, old *RoomRow) *RoomRow {
	row := &RoomRow{Room: r}
	if old != nil {
		row.Changed = old.Changed
		if old.Tracked || !r.Tracked {
			row.Ready, row.Failed = old.Ready, old.Failed
		}
	}
	if r.Tracked && sb.held != nil && sb.held(r.ID) {
		row.Ready, row.Failed = true, true
	}
	return row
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
	sb.dirty, sb.marked = false, nil
}

// listing applies a listing of the joined rooms. A full one replaces the
// rooms (docs/DESIGN.md §5.2 step 6); a room keeps its marks as row
// says. A partial one (N6: rooms found without rooms; more may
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
	sb.dirty = sb.dirty || !sb.listed
	sb.rows, sb.listed = map[string]*RoomRow{}, true
	for _, r := range joined {
		sb.offerGone(r.ID)
		sb.replace(r, old[r.ID])
	}
	// A row that came set dirty (replace), so with as many rows none went.
	sb.dirty = sb.dirty || len(sb.rows) != len(old)
	return joined
}

// update applies a room_update (§4.2.3): rooms joined, records that
// changed, rooms left. An update of a room not joined adds none. N39: a
// room in both joined and left is left (the caller leaves it out of
// joined).
func (sb *sidebar) update(joined, updated []Room, left []string) {
	for _, r := range joined {
		sb.offerGone(r.ID) // B5
	}
	inJoined := make(map[string]bool, len(joined))
	for _, r := range joined {
		inJoined[r.ID] = true
	}
	for _, r := range slices.Concat(joined, updated) {
		if sb.rows[r.ID] == nil && !inJoined[r.ID] {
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

// mark sets the marks of a row, and notes it for send when they change.
func (sb *sidebar) mark(r *RoomRow, ready, failed, changed bool) {
	if r.Ready == ready && r.Failed == failed && r.Changed == changed {
		return
	}
	r.Ready, r.Failed, r.Changed = ready, failed, changed
	sb.noteMarks(r.ID)
}

// noteMarks notes for send that the marks of a row changed.
func (sb *sidebar) noteMarks(id string) {
	if sb.marked == nil {
		sb.marked = map[string]bool{}
	}
	sb.marked[id] = true
}

// recovered marks a room recovered: it is ready, and no longer failed.
func (sb *sidebar) recovered(id string) {
	if r := sb.rows[id]; r != nil {
		sb.mark(r, true, false, r.Changed)
	}
}

// recoveryFailed marks a room whose recovery failed: it shows no …, and
// its failed mark comes with the pane's state rows and the counts.
func (sb *sidebar) recoveryFailed(id string) {
	if r := sb.rows[id]; r != nil {
		sb.mark(r, true, true, r.Changed)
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
		if r.Tracked {
			r.Tracked, sb.dirty = false, true
		}
	}
}

// server applies a server frame. A later one can remove history (P-M3):
// no room is recovered then. One that adds it tracks rooms at the next
// listing, which says so.
func (sb *sidebar) server(srv *proto.Server) {
	sb.hasRooms = srv.HasCapability("rooms")
	if !sb.hasRooms {
		sb.forgetOffers(LostNoRooms) // B5
		sb.clearDropped()            // N161: no listing names a room now
	}
	if !srv.HasCapability("history") {
		sb.untrackAll()
	}
}

// newAccount brings back the … of every tracked room that did not fail:
// for another account, what it shows is worked out again (docs/DESIGN.md
// §5.7); and its threads' marks go, since a new session sends only the
// marks it sets. The rooms the previous account joined or created are no
// longer this account's own, and its dropped rooms were its own listing's.
func (sb *sidebar) newAccount() {
	for _, r := range sb.rows {
		sb.mark(r, r.Failed, r.Failed, false)
	}
	sb.forgetOffers(LostAccount) // B5: another user_id
	sb.own = nil
	sb.clearDropped()
}

// state applies a new connection state.
func (sb *sidebar) state(st State) {
	sb.live = st == Live
	switch st {
	case Live:
		if !sb.listed {
			// No listing on this connection: the session tracks no room
			// now (docs/DESIGN.md §5.2, N62).
			sb.untrackAll()
		}
	case Listing:
	case SignedOut:
		sb.dirty = sb.dirty || sb.listed || len(sb.rows) > 0
		sb.listed = false
		sb.rows = nil
		sb.warned, sb.joinedWarned = false, false
		sb.own = nil
		sb.clearDropped()
		sb.forgetOffers(LostSignedOut)
	default:
		// A new connection lists again.
		sb.dirty = sb.dirty || sb.listed
		sb.listed = false
		sb.nj.endWait() // B5: a connection that ends ends the wait
		sb.threads.endWait()
	}
}

// listingRefused applies a listing refused as unsupported (N62): the
// connection has no listing now, as a first one, so the rooms are
// learned from messages; a listing for the previous account no longer
// says which rooms are joined (N84; the join and leave check reads it).
func (sb *sidebar) listingRefused() {
	sb.dirty = sb.dirty || sb.listed
	sb.listed = false
	sb.clearDropped() // no listing names a room now
}

// threadChanged sets the ◦ of a thread that is a row.
func (sb *sidebar) threadChanged(id string, changed bool) {
	if r := sb.rows[id]; r != nil {
		sb.mark(r, r.Ready, r.Failed, changed)
	}
}

// offerGone takes rooms that are joined out of the listings not joined
// (B5 of slice M3.1d1, B10 of M3.7a3).
func (sb *sidebar) offerGone(ids ...string) {
	sb.nj.joined(ids...)
	sb.threads.joined(ids...)
}

// forgetOffers empties both listings (slice M3.1d1, B5; M3.7a3, B8).
func (sb *sidebar) forgetOffers(why LostWhy) {
	sb.nj.clear(why)
	sb.threads.clear(why)
}

// send sends what changed of the rooms since the last send: the whole
// RoomList when a row came, went or changed other than in its marks, or
// Listed did; else a RoomMarks of the rows whose marks did, or nothing.
// Then the rooms not joined, so that a room_update joined adds the row
// before the snapshot drops the room. When nothing changed them since
// (dirty, marked), it builds nothing.
func (sb *sidebar) send(emit func(Event)) {
	defer func() {
		sb.nj.send(emit)
		sb.threads.send(emit)
	}()
	sb.visited = 0
	var marks []RoomMark
	switch {
	case sb.dirty:
		now := RoomList{Listed: sb.listed, Rooms: make([]RoomRow, 0, len(sb.rows))}
		for _, r := range sb.rows {
			now.Rooms = append(now.Rooms, *r)
		}
		slices.SortFunc(now.Rooms, func(a, b RoomRow) int { return strings.Compare(a.ID, b.ID) })
		sb.visited = len(now.Rooms)
		if !sameButMarks(now, sb.sent) {
			sb.sent = RoomList{Listed: now.Listed, Rooms: slices.Clone(now.Rooms)}
			emit(now)
			break
		}
		for i := range now.Rooms {
			marks = sb.sendMark(marks, i, &now.Rooms[i])
		}
	case len(sb.marked) > 0:
		for _, id := range slices.Sorted(maps.Keys(sb.marked)) {
			sb.visited++
			i, ok := slices.BinarySearchFunc(sb.sent.Rooms, id, func(r RoomRow, id string) int { return strings.Compare(r.ID, id) })
			if r := sb.rows[id]; r != nil && ok {
				marks = sb.sendMark(marks, i, r)
			}
		}
	}
	sb.dirty, sb.marked = false, nil
	if len(marks) > 0 {
		emit(RoomMarks{Rooms: marks})
	}
}

// sendMark adds r's marks to marks when they differ from those of row i of
// sent, which is r's, and notes them there.
func (sb *sidebar) sendMark(marks []RoomMark, i int, r *RoomRow) []RoomMark {
	was := &sb.sent.Rooms[i]
	if was.Ready == r.Ready && was.Failed == r.Failed && was.Changed == r.Changed {
		return marks
	}
	was.Ready, was.Failed, was.Changed = r.Ready, r.Failed, r.Changed
	return append(marks, RoomMark{ID: r.ID, Ready: r.Ready, Failed: r.Failed, Changed: r.Changed})
}

// sameButMarks reports whether a and b say the same apart from the rows'
// marks.
func sameButMarks(a, b RoomList) bool {
	return a.Listed == b.Listed && slices.EqualFunc(a.Rooms, b.Rooms, func(x, y RoomRow) bool {
		return sameRoom(x.Room, y.Room)
	})
}

// sameRoom reports whether a and b say the same: People are compared by
// what they hold, as each record makes them anew.
func sameRoom(a, b Room) bool {
	pa, pb := a.People, b.People
	a.People, b.People = nil, nil
	return a == b && samePeople(pa, pb)
}

func samePeople(a, b *People) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Known == b.Known && a.More == b.More && slices.Equal(a.Others, b.Others)
}

// sendRooms sends what changed of the rooms (sidebar.send).
func (l *loop) sendRooms() { l.st.side.send(l.emit) }
