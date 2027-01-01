package client

import "github.com/laraande/apron-tui/internal/proto"

// Joined rooms with no row (docs/DESIGN.md §4.6): past the room limit a
// listing or a room_update gives some joined rooms no sidebar row and no
// tracking (sidebar.capListing, admit). The rooms below get one anyway,
// and the session forgets a room the store drops, as the store does,
// noting only that it was joined with no row (sidebar.dropped).
// joinedNoRow answers for every rule: rings and missed counts, a leave, a
// thread under such a room, a watch and the result of your own join. A room
// kept again by a listing reads as first listed. Every function here
// runs on the loop goroutine.

// knownJoined reports whether room is joined as far as is known for certain:
// it has a row, the store holds it as joined, or the sidebar noted it as a
// joined room it let go. An ask's answer and the member list's ask share it.
func (st *sessionState) knownJoined(room string) bool {
	return st.side.rows[room] != nil || st.heldJoined(room)
}

// heldJoined is knownJoined without the row, which a room learned from a
// message has too where the server has no list (sidebar.learns).
func (st *sessionState) heldJoined(room string) bool {
	return st.side.dropped[room] || st.store != nil && st.store.Joined(room)
}

// joinedNoRow is the one answer to "joined, with no row": the room
// has no row and the store holds it as joined, or it is one the store
// dropped (sidebar.dropped), or more rooms were dropped than are noted
// (droppedMore) and the store holds nothing of it on a connection with a
// listing, which would have named it. Rings, the counts, a leave, a thread
// under it, a watch and a join's result all ask it. It is false for a row.
func (st *sessionState) joinedNoRow(room string) bool {
	if room == "" || st.side.rows[room] != nil {
		return false
	}
	if st.store != nil {
		if st.store.Joined(room) {
			return true
		}
	}
	return st.wasDropped(room)
}

// droppedPred is the one question "was this room dropped?", with
// the dropped rooms and the flag as they are now: the room is noted as
// dropped, or, with droppedMore, this connection's listing could have
// named it and nothing says it was listed since (listedRooms), unless it
// is a thread whose parent the store holds as not joined, which a listing
// does not name. atListing: the check runs inside a listing, which is the
// connection's listing, so the sidebar's own flag is not asked.
func (st *sessionState) droppedPred(atListing bool) func(string) bool {
	sb := st.side
	dropped, more, listed := sb.dropped, sb.droppedMore, sb.listed || atListing
	return func(id string) bool {
		switch {
		case dropped[id]:
			return true
		case !more || !listed || st.listedRooms[id]:
			return false
		}
		if st.store != nil {
			if ri, ok := st.store.Room(id); ok && ri.Record != nil {
				var r struct {
					Parent string `json:"parent_room_id"`
				}
				_ = proto.Unmarshal(ri.Record, &r) // best effort
				// N162: a thread joined while its parent is not is no
				// room this connection's listing could have dropped.
				if r.Parent != "" && !dropped[r.Parent] {
					if _, held := st.store.Room(r.Parent); held && !st.store.Joined(r.Parent) {
						return false
					}
				}
			}
		}
		return true
	}
}

// wasDropped is droppedPred of now.
func (st *sessionState) wasDropped(id string) bool { return st.droppedPred(false)(id) }

// ownRoom notes a room this session joined or created: it always
// gets a row. A row and tracking need the room's record: the
// room_update that brings it admits the room, since it is noted as yours.
// A result for a room the store dropped asks for that room again (relist.go).
func (l *loop) ownRoom(id string) {
	if l.store == nil {
		return
	}
	l.st.side.ownJoin(id)
	if !l.adopt(id) && !l.store.Joined(id) && l.st.joinedNoRow(id) {
		l.askRelist(id, false) // dropped with its record
	}
}

// adopt gives a joined room that has no row one, and tracks it, as a
// listing that kept it does: a room this session joined or
// created, or the room the UI or tail watches. It does so only while the
// store holds the room joined with its record: a room is never
// tracked without it. A thread brings its parent first, which the
// private-parent checks read. It reports whether the room is a
// row after it.
func (l *loop) adopt(id string) bool {
	if l.store == nil || l.server == nil || !l.listed {
		return false
	}
	if l.st.side.rows[id] != nil {
		return true
	}
	// the parent chain is walked with a visited set, so a cycle (A's
	// parent B, B's parent A) or a self-chain ends (docs/DESIGN.md §9.10).
	if l.adopting[id] {
		return false
	}
	if l.adopting == nil {
		l.adopting = map[string]bool{}
	}
	l.adopting[id] = true
	defer delete(l.adopting, id)
	if ri, ok := l.store.Room(id); !ok || ri.Record == nil || !l.store.Joined(id) {
		return false
	}
	r := l.roomOf(id, nil)
	// N162: an own or watched thread brings its parent when the parent is
	// joined; one whose parent is not joined stays as it is.
	if r.Parent != "" && r.Parent != id && l.st.side.rows[r.Parent] == nil {
		if l.adoptParent(id, r.Parent, id) {
			return false // adopted when its parent's record comes
		}
	}
	l.store.SetRowless(id, false)
	was := l.st.wasDropped(id) // a dropped room is no join
	l.st.side.undrop(id)
	l.st.side.offerGone(id) // B5
	l.st.noteListed(id)
	l.st.markRecord(id) // N96
	if l.st.readsListed && !l.isThread(id) && !was {
		l.st.joinedRead(id)
	}
	l.st.listed(id)
	l.trackJoined(id)
	l.st.side.update([]Room{l.roomOf(id, nil)}, nil, nil)
	l.sendRooms()
	l.pump()
	return true
}

// adoptParent gives the parent of an own or watched thread its row: a
// parent held as joined is adopted, one the store dropped is asked for
// again, alone (relist.go). It reports whether child, a thread the store
// holds with no row, waits for that answer: it is adopted when the parent
// settles. A child of "" is one that has its row already.
//
// origin is the room the user asked for, unless adopt is already walking a
// chain that began with one (adoptCtx): the steps taken so far carry on, so
// the bound of eight parent steps holds along the chain.
func (l *loop) adoptParent(child, parent, origin string) bool {
	ctx := l.adoptCtx
	if ctx.origin != "" {
		origin = ctx.origin
	}
	if l.store.Joined(parent) {
		l.adoptWith(origin, ctx.steps+1, parent)
		return false
	}
	if !l.st.joinedNoRow(parent) {
		return false
	}
	var w *relistWaiter
	if child != "" {
		w = &relistWaiter{room: child, origin: origin, steps: ctx.steps}
	}
	return l.relistAsk(parent, origin, ctx.steps+1, false, w) && child != ""
}

// adoptWith is adopt of room as a step of a chain: origin and steps are what
// adoptParent reads.
func (l *loop) adoptWith(origin string, steps int, room string) bool {
	prev := l.adoptCtx
	l.adoptCtx = adoptCtx{origin, steps}
	defer func() { l.adoptCtx = prev }()
	return l.adopt(room)
}

// watchRelist asks for the record of a watched room the store dropped,
// once per Watch, and only when this connection's listing named it, as a
// room dropped from the store without a row was.
func (l *loop) watchRelist(room string) {
	if l.store == nil {
		return
	}
	if !l.store.Joined(room) && l.st.joinedNoRow(room) && l.s.watchFresh() {
		l.askRelist(room, true)
	}
}

// forgetRoom forgets what the session keeps per room for each room of
// dropped that the store no longer holds and that has no row: a room
// not joined, or a joined room with no row, that the store dropped past its
// room limit. It reads as a room the session never heard of: not joined, no
// R, watermark, tip or thread position. The saved read cursor and
// checkpoint stay (the positions file bounds them), and so does the room's
// page limit (N13: a halved limit holds until the process ends). Of
// them, only the rooms in joined (joined with no row when the store dropped
// them) are noted as dropped: the store says no more that they were
// joined.
func (l *loop) forgetRoom(dropped, joined []string) {
	was := make(map[string]bool, len(joined))
	for _, id := range joined {
		was[id] = true
	}
	for _, id := range dropped {
		if _, held := l.store.Room(id); held || l.st.side.rows[id] != nil || l.st.tracks[id] != nil {
			continue
		}
		delete(l.heads, id)
		delete(l.liveTop, id) // bounded by the rooms the store holds
		delete(l.st.peeks, id)
		l.st.dropRead(id)
		if was[id] {
			l.st.side.drop(id)
		}
	}
}
