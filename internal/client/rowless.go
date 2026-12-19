package client

// Joined rooms with no row (docs/DESIGN.md §4.6): past the room limit a
// listing or a room_update gives some joined rooms no sidebar row and no
// tracking (sidebar.capListing, admit). The rooms below get one anyway
// (F13), and the session forgets a room the store drops, as the store does
// (F22), noting only that it was joined with no row (sidebar.dropped, F34).
// joinedNoRow answers for every rule: rings and missed counts, a leave, a
// thread under such a room, a watch and the result of your own join. A room
// kept again by a listing reads as first listed (F35). Every function here
// runs on the loop goroutine.

// joinedNoRow is the one answer to "joined, with no row" (F34): the room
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
		if _, held := st.store.Room(room); held {
			return st.side.dropped[room] // held, not joined: it left, or is not
		}
	}
	return st.side.wasDropped(room)
}

// ownRoom notes a room this session joined or created (F13): it always
// gets a row. A row and tracking need the room's record (F25): the
// room_update that brings it admits the room, since it is noted as yours.
// A result for a room the store dropped asks for the listing again, which
// names it.
func (l *loop) ownRoom(id string) {
	if l.store == nil {
		return
	}
	l.st.side.ownJoin(id)
	if !l.adopt(id) && !l.store.Joined(id) && l.st.joinedNoRow(id) {
		l.relist = true // F34: dropped with its record
	}
}

// adopt gives a joined room that has no row one, and tracks it, as a
// listing that kept it does (F13, F17): a room this session joined or
// created, or the room the UI or tail watches. It does so only while the
// store holds the room joined with its record (F25): a room is never
// tracked without it. A thread brings its parent first, which the
// private-parent checks read (F14, F26). It reports whether the room is a
// row after it.
func (l *loop) adopt(id string) bool {
	if l.store == nil || l.server == nil || !l.listed {
		return false
	}
	if l.st.side.rows[id] != nil {
		return true
	}
	if ri, ok := l.store.Room(id); !ok || ri.Record == nil || !l.store.Joined(id) {
		return false
	}
	r := l.roomOf(id, nil)
	// N162: an own or watched thread brings its parent when the parent is
	// joined; one whose parent is not joined stays as it is.
	if r.Parent != "" && r.Parent != id && l.st.side.rows[r.Parent] == nil {
		l.adoptParent(r.Parent)
	}
	l.store.SetRowless(id, false)
	l.st.side.undrop(id)
	l.st.side.nj.joined(id) // B5
	l.st.noteListed(id)
	l.st.markRecord(id) // N96
	if l.st.readsListed && !l.isThread(id) {
		l.st.joinedRead(id)
	}
	l.st.listed(id)
	l.trackJoined(id)
	l.st.side.update([]Room{l.roomOf(id, nil)}, nil, nil)
	l.sendRooms()
	l.pump()
	return true
}

// adoptParent gives the parent of an own or watched thread its row (F26,
// F34): a parent held as joined is adopted, one the store dropped is asked
// for again, with the listing.
func (l *loop) adoptParent(parent string) {
	if l.store.Joined(parent) {
		l.adopt(parent)
	} else if l.st.joinedNoRow(parent) {
		l.relist = true
	}
}

// watchRelist asks for the listing again for a watched room the store
// dropped (F24): once per Watch, and only when this connection's listing
// named it, as a room dropped from the store without a row was. The
// listing keeps the watched room first (F14).
func (l *loop) watchRelist(room string) {
	if l.store == nil {
		return
	}
	if !l.store.Joined(room) && l.st.joinedNoRow(room) && l.s.watchFresh() {
		l.relist = true
	}
}

// relistDue sends the listing again that watchRelist or ownRoom asked
// for, once the connection is live, and only on one that has a listing and
// `rooms` (F37): otherwise there is nothing to ask for, and the ask goes.
func (l *loop) relistDue() error {
	if !l.relist || l.state != Live {
		return nil
	}
	l.relist = false
	if !l.listed || l.server == nil || !l.server.HasCapability("rooms") {
		return nil
	}
	return l.listAgain()
}

// forgetRoom forgets what the session keeps per room for each room of
// dropped that the store no longer holds and that has no row (F22): a room
// not joined, or a joined room with no row, that the store dropped past its
// room limit. It reads as a room the session never heard of: not joined, no
// R, watermark, tip or thread position. The saved read cursor and
// checkpoint stay (the positions file bounds them), and so does the room's
// page limit (N13: a halved limit holds until the process ends, F28). Of
// them, only the rooms in joined (joined with no row when the store dropped
// them) are noted as dropped (F34): the store says no more that they were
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
		l.st.dropRead(id)
		if was[id] {
			l.st.side.drop(id)
		}
	}
}
