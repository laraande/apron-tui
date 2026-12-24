package client

import "slices"

// RoomRules works out the RoomList or RoomMarks a session sends before each
// of its events, with the session's own room rules (roomlist.go), for tests
// that feed a UI a session's events by hand. The session does not use
// it: its loop runs the same rules on the frames themselves. The zero
// value starts with no rooms.
//
// It sends only those two: the rooms not joined (NotJoined), which
// the session sends after it, are not worked out here. Nor are the
// RoomLists and RoomMarks that no event follows (a room_update, a thread's
// ◦, a repeated failure that is not reported, among others): a test feeds
// those itself.
//
// Its room limit is the default one (store.DefaultLimits): past it, the
// RoomLists of a session whose Limits.Rooms is smaller differ, since
// that session stops learning rooms sooner (sidebar.learn).
//
// Nor does it hold back a room after an oversized page (N13): it has no
// tracks, so such a room that is tracked again shows …, where the
// session's shows none.
type RoomRules struct {
	sb sidebar
	// relisting: the connection went Listing and no full listing came
	// yet (a relist of one room, relist.go, changes no state). Live then
	// means the listing was refused (the loop's listID
	// reply, N62, N84): applyList always sends RoomsListed first.
	relisting bool
}

// Seed puts in place the rooms rl holds, as the RoomList last sent:
// what Session.SeedRooms gives a new session, or a RoomList a test feeds
// itself. It ends no listing under way: in the session only the
// listing's reply does (RoomsListed, or a refusal at Live). Apply does
// not take a RoomList; Seed does.
func (rr *RoomRules) Seed(rl RoomList) { rr.sb.seed(rl) }

// Apply applies ev to the rooms, as the session does just before it
// sends ev, and returns the RoomList or RoomMarks it sends first, if the
// rooms changed. Each event takes the rules the loop runs before it:
// StateChanged (setState, and Run's own state changes), ServerChanged
// (applyServer), SignedIn (authResult), IdentityChanged
// (changeIdentity), RoomsListed (applyList, probeResult), RoomRecovered
// (complete), RoomRecovery (failWith) and MessageApplied (applied).
// Other events change no room.
func (rr *RoomRules) Apply(ev Event) (Event, bool) {
	sb := &rr.sb
	switch ev := ev.(type) {
	case StateChanged:
		if ev.State == Live && rr.relisting {
			sb.listingRefused()
		}
		rr.relisting = ev.State == Listing
		sb.state(ev.State)
	case ServerChanged:
		sb.server(&ev.Server)
	case SignedIn:
		if ev.AnotherAccount() {
			sb.newAccount()
		}
	case IdentityChanged:
		if !ev.SameAccount {
			sb.newAccount()
		}
	case RoomsListed:
		if !ev.Partial {
			rr.relisting = false
		}
		joined := ev.Joined
		if len(ev.NoRow) > 0 {
			joined = slices.DeleteFunc(slices.Clone(joined), func(r Room) bool { return slices.Contains(ev.NoRow, r.ID) })
		}
		sb.listing(joined, ev.Partial)
	case RoomRecovered:
		sb.recovered(ev.RoomID)
	case RoomRecovery:
		if ev.Phase == PhaseFailed {
			sb.recoveryFailed(ev.RoomID)
		}
	case MessageApplied:
		sb.message(ev.Change, ev.Message.RoomID, ev.RoomTitle)
	}
	var out Event
	sb.send(func(e Event) {
		switch e.(type) {
		case RoomList, RoomMarks:
			out = e
		}
	})
	return out, out != nil
}
