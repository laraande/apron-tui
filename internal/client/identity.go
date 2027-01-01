package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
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
	l.st.noRooms = !srv.HasCapability("rooms") // N127: in step with the frame
	l.st.noHistory = !srv.HasCapability("history")
	l.st.statusOn = srv.HasCapability("status")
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
		return l.listAgain()
	case !hasR && gained:
		return l.probe()
	}
	// rooms disappears: the rooms that are shown stay, and nothing lists
	// them again (docs/DESIGN.md §5.6); but not another account's (N84).
	if hadR && !hasR {
		l.dropUnlisted()
	}
	if hadH && !hasH || hadR && !hasR {
		l.runRead(false) // M3.10h: not available, told once
	}
	return nil
}

// userNotice handles a user notification (§3.3.3): it merges you and new
// into the kept user objects (users.go, slice M2.4f1 B2), links a new
// user_id's old one to it (B8), forgets a removed account, and trims the
// kept users (B5); the rows that change this connection's identity act
// here too.
//
// removed: new is the empty object {} (§3.3.3), which no other shape is.
func (l *loop) userNotice(u proto.UserNotice, removed bool) error {
	if !l.signedIn() {
		return nil // §3.3.3: "after authentication"
	}
	// Slice M2.4f1 B5: after every user the notification keeps (otherUser
	// and renamed add old ids).
	defer l.capUsers()
	me := l.st.userID
	oldIsMe := u.Old != nil && u.Old.UserID == me
	if oldIsMe && removed {
		// N71: "new": {} with old: the account and its records are gone.
		return l.accountRemoved()
	}
	taken := u.New != nil && l.st.users.otherHas(oldID(u.Old), u.New.UserID)
	seq := l.st.users.seq
	for _, x := range []*proto.User{u.New, u.You} {
		if x != nil && !removed {
			if l.store.RemovedMember(x.UserID) {
				// M4.4a4 B2: it may be among those who wrote again.
				l.st.members.changes++
			}
			l.store.Unremove(x.UserID) // N94: an account that exists
			// N94: no longer an earlier ID; renamed links old to it below.
			if x.Name.Set {
				l.st.users.existsAs(x.UserID, oldID(u.Old))
			} else {
				l.st.users.reused(x.UserID, oldID(u.Old))
			}
			// Slice M2.4f1 B2: a current object merges into the kept one.
			// The status of a new user_id of yours goes in changeIdentity.
			l.st.users.merge(l.notYourStatus(*x))
		}
	}
	if removed {
		// N74: another account and its records are gone.
		if id := oldID(u.Old); id != "" {
			l.userRemoved(id)
		}
		return nil
	}
	if u.You == nil && !oldIsMe && !removed && u.New != nil && u.New.UserID != me {
		if taken {
			l.st.users.taken.add(oldID(u.Old))
		}
		l.otherUser(u.New, u.Old, seq)
		return nil
	}
	if u.You != nil {
		// §4.5.2: your chosen status, from you only; a change is a user
		// notification (found by the re-check of the review fixes).
		l.youStatus(*u.You)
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
	if you.UserID == me {
		// Your own profile changed, not who you are: the UI tells your
		// name apart from the people of rooms named after them (N86;
		// found by the re-check of the review fixes).
		if _, ok := you.Name.Get(); ok {
			l.emit(YouUpdated{You: keptYou(you)})
		}
		return nil
	}
	if you.UserID == "" {
		return nil
	}
	if oldIsMe {
		// N87, slice M2.4f1 B8: your earlier user_id stands for the new
		// one, as another user's does (otherUser).
		l.st.users.renamed(me, you.UserID)
		l.renameAsked(me, you.UserID, true) // M4.4a5 B7
	}
	return l.changeIdentity(you, oldIsMe)
}

// changeIdentity is docs/DESIGN.md §5.7 for a user notification (P-M4):
// the connection acts as you from now on. same: old named the previous
// user_id, so the account is the same (N70).
func (l *loop) changeIdentity(you proto.User, same bool) error {
	prev := l.st.userID
	l.s.log.Info("identity changed", "same_account", same)
	// Step 1: the new user_id takes the old one's saved entry (N70), before
	// the change is told: the UI reads its room current then.
	if same {
		l.st.copySaved(prev, you.UserID)
		l.st.cursorNewID() // M3.8a2 B11
	}
	if !same {
		l.st.side.newAccount()
		l.membersAccount() // M4.4a5 B13
		// M3.10e B4, B8: the asks that wait were the previous account's,
		// and its IDs may be asked about again; the count goes on.
		l.dropAsks()
		clear(l.asks.sent)
		l.st.typing.drop() // the previous account's view of who types
		l.told.room = ""   // M3.9b2 B7: and what it was told of yours
		// M4.4a4 B8: its list is told once its listing is done; without
		// rooms nothing is listed (B9).
		if l.server.HasCapability("rooms") {
			l.st.members.live = false
		}
	}
	l.sendRooms()
	l.emit(IdentityChanged{You: keptYou(you), Previous: prev, SameAccount: same})
	l.st.userID = you.UserID
	l.st.loadSaved(prev, same)
	l.newIdentity = true
	if same {
		// What was kept of this user_id as another user's, or came with the
		// notification (M4.4a1 B4).
		l.st.users.dropStatus(you.UserID)
	}
	if !same {
		l.st.users.dropStatuses() // as the previous account saw them
		l.st.dropMutes()          // the previous account's
		// A request with mute still waiting was echoed into the mutes
		// just dropped: its reply changed nothing the screen now shows
		// (found by the code review; N110).
		for _, r := range l.muteReqs {
			r.echoed = false
		}
		if !you.Status.Set {
			// §3.3.3, §4.5.2: the previous account's status, and no
			// status known for this one (found by the M2.2h5 spec
			// review). One it carries went through youStatus in the
			// caller; while the frame lists no status, applyServer had
			// cleared the previous account's.
			l.st.setStatus("", false, l.emit)
		}
		if h := l.held; h != nil { // N159: and what was held of it
			h.mutes = mutes{}
			if !you.Status.Set {
				h.status, h.known = "", false
			}
		}
	}
	// N84: another account; its rows come with its listing.
	l.st.unlisted = l.st.unlisted || !same && l.server.HasCapability("rooms")
	if !same {
		// N91: the threads the previous account opened are not this
		// one's; the watched room still counts (trackable).
		clear(l.st.opened)
		clear(l.waitTop) // what the previous account's waiting rooms dropped
		clear(l.waitLo)
		clear(l.liveTop)
		l.st.resetReads() // the read cursors are the previous account's
	}
	// B3: another account's page loads asked, their failures and step 7
	// were the previous one's (found by the code and spec reviews); the
	// recoveries' requests that timed out are the previous identity's for
	// any change (N13).
	l.forgetRequests(!same)
	l.st.dropReadWaits() // M3.10h: a change of user_id drops them
	// Nothing queued recovers as the new identity before the listing; so
	// before forgetPeeks, which frees the read's slot: a recovery run there
	// saved the previous account's position for the new one (found by the
	// second code review).
	l.queue = nil
	if !same {
		l.forgetPeeks() // M3.10h
	}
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
	// Step 2: the outbox; step 3 (per-user state) is the UI's.
	l.outboxIdentity(you.UserID, same)
	if !l.server.HasCapability("rooms") {
		// Nothing lists the rooms, so none recovers: buffers apply now,
		// since no recovery would bring their records back.
		l.untrackAll()
		// N73: a probe in flight read the rooms of the previous identity.
		l.dropProbe()
		return l.probe()
	}
	// Step 4: every tracked room waits for a recovery as the new identity,
	// and what it buffered goes; the recovery brings it again. Rooms that
	// are not tracked stay direct (P-B2, V-P-3).
	for _, id := range sortedKeys(l.st.tracks) {
		t := l.st.tracks[id]
		if r := t.rec; r != nil {
			l.stopRequest(r)
			l.takeBuffer(r)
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
		if t.readOnly {
			// Read again after the listing (M3.10h). A page load running
			// is held until that read completes: its reply would not be
			// applied, and the read waits for it (found by the code
			// review).
			if t.load != nil && !t.load.held() {
				l.stopLoad(t.load)
			}
			t.rec, t.phase = nil, PhasePending
			l.store.SetRecovering(id, false)
			continue
		}
		t.rec, t.phase = &recovery{room: id}, PhasePending
		if t.tooLarge {
			t.rec, t.phase = nil, PhaseFailed // N13: not recovered on its own
		}
		l.store.SetRecovering(id, false)
	}
	l.seed()
	// A full room_list; the rooms the new identity is not in go
	// (applyList, step 4).
	return l.listAgain()
}

// listAgain sends room_list. N73: a listing in flight may predate the
// change that asks for this one (a server frame, an identity change): its
// reply is not applied.
func (l *loop) listAgain() error {
	// A full listing supersedes every one-room relist.
	l.forgetRelists()
	if l.listID != "" {
		l.forgetRequest(l.listID)
		l.listID = ""
	}
	return l.list()
}

// userRemoved forgets another account the server removed, and its
// records (§3.3.3 "Clients forget the user and the user's records", N74):
// the store drops them and marks where its messages were; a room named
// after its people is named again without it.
func (l *loop) userRemoved(uid string) {
	// N35: the lists may hold the account under an earlier user_id (N87).
	rooms := l.store.ForgetUser(uid, l.st.users.olds[uid]...)
	l.markPeople()
	l.forgetAsked(uid)     // M4.4a5 B8: before the links go
	l.st.users.forget(uid) // slice M2.4f1 B8
	l.resendPeople(rooms)
	l.emit(UserRemoved{UserID: uid, Rooms: rooms})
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
	if !l.server.HasCapability("history") || l.server.HasCapability("rooms") || l.probeID != "" || l.st.probeGaveUp {
		return nil
	}
	limit := l.st.probeLimit
	if limit == 0 {
		limit = PageLimit
	}
	call, err := l.request("", proto.MethodHistory, proto.History{Limit: limit})
	if err != nil {
		return l.endLost()
	}
	l.probeID, l.probeSent = call.ID, limit
	l.after(ReadTimeout, call.ID)
	return nil
}

// halveProbe runs when the connection closed on a frame above the read
// limit with the probe pending, or timed out with no reply yet (N6, N13):
// the probe is a suspect like a room's request. Its next limit is
// nextLimit's, a room's rule; a close at MinPageLimit gives it up until
// the process ends.
func (l *loop) halveProbe() {
	next, giveUp := nextLimit(l.probeSent)
	if giveUp {
		l.st.probeGaveUp = true
		l.s.log.Info("history without room_id too large; rooms come from their messages")
		return
	}
	l.st.probeLimit = next
	l.s.log.Info("history limit halved", "limit", l.st.probeLimit)
}

// dropProbe forgets a probe in flight, timed out or not: it is no longer
// a suspect (N6).
func (l *loop) dropProbe() {
	for _, id := range []*string{&l.probeID, &l.probeLateID} {
		if *id != "" {
			l.forgetRequest(*id)
			*id = ""
		}
	}
}

// probeResult applies the probe's page and reports the rooms it names
// (N6). The rooms stay direct: nothing recovers them. With StartNewest
// its records apply and its messages are reported as the newest page.
// Otherwise (tail, N63) only its room records apply: only what comes
// after is shown, and a held snapshot would keep a later recovery from
// reporting its message. N72: the page's bound does not raise any room's
// floor. An error, such as unsupported (§4.3), leaves the rooms to be
// learned from their messages (§3.4).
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
	if _, err := store.ValidatePage(&hr, proto.History{Limit: l.probeSent}); err != nil {
		l.s.log.Debug("invalid history page", "reason", err.Error())
		return
	}
	for _, raw := range hr.Rooms.V {
		l.store.ApplyRoom(raw, store.FromHistory) // §4.3.3: delivery fields ignored
	}
	if l.s.cfg.Start == StartNewest {
		for _, raw := range hr.Messages.V {
			l.applyMessage(raw)
		}
		for _, raw := range hr.Reactions.V {
			l.applyReactions(raw)
		}
		for _, raw := range hr.Memberships.V {
			l.store.ApplyMembership(raw)
			l.markPeople()
		}
	}
	ids := roomIDs(slices.Concat(hr.Rooms.V, hr.Messages.V, hr.Reactions.V, hr.Memberships.V))
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if len(ids) == 0 {
		return
	}
	rooms := make([]Room, len(ids))
	for i, id := range ids {
		rooms[i] = l.roomOf(id, nil)
	}
	rooms = l.st.side.listing(rooms, true) // F4: those the sidebar holds
	l.sendRooms()
	l.emit(RoomsListed{Joined: rooms, Partial: true})
}
