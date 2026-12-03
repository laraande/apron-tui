package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
)

// Later server frames (docs/DESIGN.md §5.6), changes of identity (§5.7),
// and the rooms of a server without rooms (§6.7, N6). Every function here
// runs on the loop goroutine.

// ErrAccountRemoved is the EndError.Err of a session whose account the
// server removed (§3.3.3, N71). The caller forgets the account's positions.
var ErrAccountRemoved = errors.New("client: the server removed the account")

// AccountRemovedReason is the EndError.Reason that goes with it.
const AccountRemovedReason = "your account was removed by the server"

// signedIn reports whether this connection has its auth result.
func (l *loop) signedIn() bool { return l.state == Listing || l.state == Live }

// serverChanged acts on what a later server frame changed (docs/DESIGN.md
// §5.6, P-M3, N19). Before the auth result nothing was chosen yet: the
// result reads the latest frame.
func (l *loop) serverChanged(prev, srv *proto.Server) error {
	if !l.signedIn() {
		return nil
	}
	hadH, hasH := prev.HasCapability("history"), srv.HasCapability("history")
	hadR, hasR := prev.HasCapability("rooms"), srv.HasCapability("rooms")
	if hadH && !hasH {
		// Every room becomes direct and its buffer applies; no more
		// history requests. What is shown stays (docs/DESIGN.md §4.4).
		l.untrackAll()
		l.dropProbe()
	}
	gained := hasH && !hadH
	if hasR {
		// The listing finds the rooms now; a probe's page would apply
		// records without reporting them while a recovery runs.
		l.dropProbe()
	}
	switch {
	case hasR && (!hadR || gained):
		// rooms appears: list and recover. history appears: the rooms
		// that are now tracked become pending (trackListed), and the new
		// listing's records carry log_id and latest_log_id (§4.3.3).
		if gained {
			l.seed()
		}
		if l.listID != "" {
			l.relist = l.relist || gained
			return nil
		}
		return l.list()
	case !hasR && gained:
		return l.probe()
	}
	// rooms disappears: the rooms that are shown stay, and nothing lists
	// them again (docs/DESIGN.md §5.6).
	return nil
}

// userNotice handles a user notification (§3.3.3). Only the rows that
// change this connection's identity act here; profiles are kept by the UI
// (M3).
func (l *loop) userNotice(u proto.UserNotice) error {
	if !l.signedIn() {
		return nil // §3.3.3: "after authentication"
	}
	me := l.st.userID
	oldIsMe := u.Old != nil && u.Old.UserID == me
	if oldIsMe && u.New != nil && u.New.UserID == "" {
		// N71: "new": {} with old: the account and its records are gone.
		return l.accountRemoved()
	}
	var you proto.User
	switch {
	case u.You != nil:
		you = *u.You
	case oldIsMe && u.New != nil:
		// N70: the same account under a new user_id, sent as new and old
		// rather than as you.
		you = *u.New
	}
	if you.UserID == "" || you.UserID == me {
		return nil
	}
	return l.changeIdentity(you, oldIsMe)
}

// changeIdentity is docs/DESIGN.md §5.7 for a user notification (P-M4):
// the connection acts as you from now on. same: old named the previous
// user_id, so the account is the same (N70).
func (l *loop) changeIdentity(you proto.User, same bool) error {
	prev := l.st.userID
	l.s.log.Info("identity changed", "same_account", same)
	// The caller saves the previous user's positions first (step 1).
	l.emit(IdentityChanged{You: you, Previous: prev, SameAccount: same})
	l.st.userID = you.UserID
	l.newIdentity = true
	copied := false
	if same && l.st.known != nil && l.ctx.Err() == nil {
		// Step 1, N70: the new user_id takes the old one's positions,
		// unless it has its own.
		from, to := l.knownOf(prev), l.knownOf(you.UserID)
		if len(to) == 0 {
			copied = true
			for _, id := range sortedKeys(from) {
				to[id] = from[id]
				if l.s.cfg.Checkpoints {
					l.emit(CheckpointMoved{UserID: you.UserID, RoomID: id, C: from[id]})
				}
			}
		}
	}
	// Step 2 (the outbox) is M2.3; step 3 (per-user state) is the UI's.
	if !l.server.HasCapability("rooms") {
		// Nothing lists the rooms, so none recovers: buffers apply now,
		// since no recovery would bring their records back.
		l.untrackAll()
		return l.probe()
	}
	// Step 4: every tracked room waits for a recovery as the new identity,
	// and what it buffered goes; the recovery brings it again. Rooms that
	// are not tracked stay direct (P-B2, V-P-3).
	for _, id := range sortedKeys(l.st.tracks) {
		t := l.st.tracks[id]
		if r := t.rec; r != nil {
			l.stopRequest(r)
		}
		if t.delay != nil {
			t.delay.Stop()
			t.delay = nil
		}
		// reported is the previous user's: the next C is reported for the
		// new one, unless it was just copied to it.
		t.seen, t.waits, t.minH, t.dropLo, t.delayed = 0, 0, 0, 0, false
		if !copied {
			t.reported = 0
		}
		t.rec, t.phase = &recovery{room: id}, PhasePending
		if t.tooLarge {
			t.rec, t.phase = nil, PhaseFailed // N13: not recovered on its own
		}
		l.store.SetRecovering(id, false)
	}
	l.queue = nil
	l.seed()
	// A full room_list; the rooms the new identity is not in go
	// (applyList, step 4).
	if l.listID != "" {
		l.relist = true
		return nil
	}
	return l.list()
}

// accountRemoved ends the session for good when the server removed this
// connection's account (§3.3.3, N71). Its positions are forgotten; the
// caller removes the saved ones (ErrAccountRemoved). No reconnect: a
// sign-in would fail or make another account.
func (l *loop) accountRemoved() error {
	if l.st.known != nil {
		delete(l.st.known, l.st.userID)
	}
	return l.endWith(&EndError{State: SignedOut, Reason: AccountRemovedReason, Err: ErrAccountRemoved})
}

// probe sends one history request without room_id on a server with
// history and without rooms (N6, docs/DESIGN.md §6.7): it reads every
// room whose deliveries the connection receives (§4.3), and so finds them.
func (l *loop) probe() error {
	if !l.server.HasCapability("history") || l.server.HasCapability("rooms") || l.probeID != "" {
		return nil
	}
	wctx, cancel := l.writeCtx()
	defer cancel()
	call, err := l.conn.Start(wctx, "", proto.MethodHistory, proto.History{Limit: PageLimit})
	if err != nil {
		return l.end(Closed, "connection lost", 0)
	}
	l.probeID = call.ID
	l.after(ReadTimeout, call.ID)
	return nil
}

// dropProbe forgets a probe in flight.
func (l *loop) dropProbe() {
	if l.probeID != "" {
		l.conn.Forget(l.probeID)
		l.probeID = ""
	}
}

// probeResult applies the probe's page and reports the rooms it names
// (N6). The rooms stay direct: nothing recovers them. With StartNewest
// its messages are reported as the newest page; otherwise (tail, N63)
// they are kept and not reported, since only what comes after is shown.
// An error, such as unsupported (§4.3), leaves the rooms to be learned
// from their messages (§3.4).
func (l *loop) probeResult(res jsontext.Value, err error) {
	if err != nil {
		l.s.log.Debug("history without room_id refused", "reason", err.Error())
		return
	}
	hr, derr := proto.DecodeResult[proto.HistoryResult](res)
	if derr != nil {
		l.s.log.Debug("invalid history page", "reason", derr.Error())
		return
	}
	msg := func(raw jsontext.Value) { l.store.ApplyMessage(raw) }
	if l.s.cfg.Start == StartNewest {
		msg = l.applyMessage
	}
	if _, _, err := l.store.ApplyHistoryWith(&hr, proto.History{Limit: PageLimit}, msg); err != nil {
		l.s.log.Debug("invalid history page", "reason", err.Error())
		return
	}
	l.floors()
	ids := roomIDs(slices.Concat(hr.Rooms.V, hr.Messages.V, hr.Reactions.V, hr.Memberships.V))
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return
	}
	rooms := make([]Room, len(ids))
	for i, id := range ids {
		rooms[i] = Room{ID: id, Title: l.roomTitle(id)}
	}
	l.emit(RoomsListed{Joined: rooms, Partial: true})
}
