package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
)

// signIn starts docs/DESIGN.md §5.2 step 4: take the token lock and read
// the account (§7.6). The loop goes on (pings, notifications) while the
// lock is awaited; granted continues.
func (l *loop) signIn() error {
	l.setState(SigningIn, "")
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.acquire.Add(1)
	go func() {
		defer l.acquire.Done()
		g, err := l.s.cfg.Credentials.Acquire(l.ctx)
		if !h.post(grantMsg{g, err}) && g != nil {
			g.Release()
		}
	}()
	return nil
}

// granted sends auth with the account read under the lock.
func (l *loop) granted(g *auth.Grant, err error) error {
	if err != nil {
		if l.ctx.Err() != nil {
			return l.ctx.Err()
		}
		switch {
		case errors.Is(err, auth.ErrNoAccount):
			return l.end(SignedOut, err.Error(), 0)
		case errors.Is(err, auth.ErrLockBusy):
			// N61: another apron-tui is signing in; inside an id-less
			// retry_after's wait it waits the rest, and keeps its own
			// message, which the user can act on.
			left := l.retryLeft()
			return l.endWith(&EndError{State: Closed, Reason: err.Error(), RetryAfter: left})
		case errors.Is(err, auth.ErrNewerFile):
			// docs/DESIGN.md §7.7: only an update helps; no retry.
			return l.endWith(&EndError{State: SignedOut, Reason: err.Error(), Err: err})
		}
		// A file that cannot be read (mode, owner) needs the user.
		return l.endWith(&EndError{State: SignedOut, Reason: "cannot read the stored account: " + err.Error(), Err: err})
	}
	l.grant = g
	a := g.Account()
	// N46: a scheme counts when it is in server.auth or server.signup.
	if !offers(l.server, a.Scheme) {
		// V-P-9: no auth is sent; §3.2: another scheme is unsupported.
		l.releaseGrant()
		return l.end(SignedOut, "this server does not offer "+a.Scheme+" sign-in", 0)
	}
	// N48: §3.2: name is an optional request with any scheme, such as with an
	// invite (B.3).
	req := proto.Auth{Scheme: a.Scheme, Name: l.s.cfg.Name, Agent: l.s.cfg.Agent}
	if a.Scheme == "token" {
		req.Token = a.Token
	}
	call, err := l.request("", proto.MethodAuth, req)
	if err != nil {
		l.releaseGrant()
		return l.endLost()
	}
	l.authID = call.ID
	l.after(ReadTimeout, call.ID)
	// §4.3.5 step 1: buffering starts when auth is written.
	l.beginBuffering()
	return nil
}

// offers reports whether scheme is in server.auth or server.signup (§3.2).
func offers(srv *proto.Server, scheme string) bool {
	return slices.Contains(srv.Auth, scheme) || slices.Contains(srv.SignupSchemes(), scheme)
}

// authResult handles the reply to auth (docs/DESIGN.md §5.2 step 4). The
// token lock is released once the result is saved, or on an error.
func (l *loop) authResult(res jsontext.Value, err error) error {
	g := l.grant
	defer l.releaseGrant() // a safety net: every path below releases first
	scheme := g.Account().Scheme
	if err != nil {
		// Nothing to save: release before anything that may block (emit).
		l.releaseGrant()
		var pe *proto.Error
		if !errors.As(err, &pe) {
			return l.endRetry("invalid reply to sign-in", "")
		}
		switch pe.Code {
		case proto.CodeDenied:
			return l.end(SignedOut, pe.Message, 0)
		case proto.CodeUnsupported:
			return l.end(SignedOut, "the server no longer offers "+scheme+" sign-in", 0)
		case proto.CodeRetryAfter:
			return l.endReply(errMessage(pe), errMessage(pe), clampedWait(pe))
		case proto.CodeInvalidParams, proto.CodeTooLarge:
			// §1.1: the server rejected a value we sent, such as the guest
			// name. Sending it again would fail again: stop until the user
			// acts (docs/DESIGN.md §5.2 step 4).
			return l.end(SignedOut, pe.Message, 0)
		}
		return l.endRetry(errMessage(pe), "")
	}
	ar, derr := proto.DecodeResult[proto.AuthResult](res)
	if derr != nil || ar.You == nil || ar.You.UserID == "" {
		l.releaseGrant()
		// N42: "nothing was authenticated" (§3.2.2) with no error to act
		// on: signed out, no automatic retry.
		return l.end(SignedOut, "the server's sign-in result has no identity", 0)
	}
	// docs/DESIGN.md §7.6 "newest wins": the result's token is saved
	// before anything else is done with the result (§3.2.1).
	given := g.Account().Token // N11: a server may send the same token back
	serr := g.Signed(ar.You.UserID, ar.Token, offers(l.server, "token"))
	// docs/DESIGN.md §7.6: the lock ends with the save, before the result
	// is reported or the listing is sent, which may block.
	l.releaseGrant()
	if serr == nil && ar.Token != "" && ar.Token != given && g.Ephemeral() && offers(l.server, "token") {
		// N49: §3.2.1 "clients save the latest token"; a session for one
		// run keeps it in memory only, and says so: the token it was given
		// may now be replaced, and an invite's new identity is lost at exit.
		l.emit(Warning{Text: "the server issued a new token; it is kept for this run only", Unsaved: true})
	}
	if serr != nil {
		var oe *auth.OtherUserError
		if errors.As(serr, &oe) {
			l.emit(Warning{Text: "not saved: the stored account of this server is " + oe.Stored + "'s; the new token is kept for this run only", OtherUser: oe.Stored})
		} else {
			l.emit(Warning{Text: "the new token could not be saved (" + serr.Error() + "); it is kept for this run only"})
		}
	}
	prev := l.st.userID
	l.newIdentity = anotherAccount(prev, ar.You.UserID)
	if l.newIdentity {
		// Another account: the read cursors were the previous one's
		// (found by the code review: only changeIdentity forgot them).
		l.st.resetReads()
		l.membersAccount() // M4.4a5 B13
		l.forgetPeeks()    // M3.10h
		// B3, N13: so were the page loads asked and the recoveries'
		// requests that timed out.
		l.forgetRequests(true)
	}
	l.st.userID, l.st.signedIn = ar.You.UserID, true
	// M4.4a4 B8: what is held counts once this connection is live.
	l.st.members.live, l.st.members.yours = false, nil
	// §4.5.4: the kept statuses and seen go, before what comes after the
	// sign-in applies (M4.4a1 B5).
	l.st.users.dropStatuses()
	l.st.users.exists(ar.You.UserID)             // N94: links outlive a connection
	l.st.users.replace(l.notYourStatus(*ar.You)) // §3.3.1: complete (slice M2.4f1 B2)
	l.capUsers()
	l.outboxSignedIn(ar.You.UserID)
	// §4.5.4: at each sign-in, the mutes kept go; the server sends those in
	// effect. The chosen status comes only from you (§4.5.2).
	l.st.dropMutes()
	l.st.holdScope = true // N102
	if !l.statusListed {
		l.held = &heldStatus{} // N159: until a frame lists status
	}
	if !ar.You.Status.Set {
		l.st.setStatus("", false, l.emit)
	}
	// N159: on a server that lists no status yours stays not known, as
	// applyServer left it.
	l.youStatus(*ar.You)
	// N84: another account; its rows come with its listing.
	l.st.unlisted = l.st.unlisted || l.newIdentity && l.server.HasCapability("rooms")
	l.st.noRooms = !l.server.HasCapability("rooms")
	l.st.noHistory = !l.server.HasCapability("history")
	l.st.statusOn = l.server.HasCapability("status")
	issued := ar.Token != "" && offers(l.server, "token")
	l.st.noSave = scheme == "guest" && !issued // as tail (N68)
	l.st.loadSaved(prev, false)
	if l.newIdentity {
		l.st.side.newAccount()
	}
	l.sendRooms()
	l.emit(SignedIn{You: keptYou(*ar.You), NewIdentity: scheme == "guest", TokenIssued: issued, Previous: prev, Scheme: scheme})
	l.seed()
	// B3: before the listing (§4.5.3).
	l.idle.signedIn = true
	l.idleStep()
	if l.server.HasCapability("rooms") {
		return l.list()
	}
	l.dropUnlisted()
	l.goLive()
	return l.probe()
}

// goLive enters Live. After a reconnect to a server without history, or
// without rooms, each room gets the "no history" row (docs/DESIGN.md
// §6.7): no room recovers, so what was sent meanwhile is not shown.
//
// A connection can enter Live twice: a later server frame that adds rooms
// lists them (N19). Only the first time is a reconnect.
func (l *loop) goLive() {
	if l.liveAt.IsZero() {
		if l.st.wasLive && (!l.server.HasCapability("history") || !l.server.HasCapability("rooms")) {
			for _, id := range l.store.RoomIDs(l.server.HasCapability("rooms")) {
				l.store.MarkNoHistory(id)
			}
		}
		l.st.note("live", "reconnect", l.st.wasLive)
		l.st.wasLive = true
		l.st.holdScope = false // N102: the mutes of the sign-in are in
		l.liveAt = time.Now()
		if !l.listed {
			// No listing on this connection (no rooms, or N62): nothing
			// will recover the rooms tracked before, so they stop buffering.
			l.untrackAll()
		}
	}
	l.s.liveGen.Add(1) // M3.9b2 B6: a change made before is dropped
	l.st.members.live = true
	l.setState(Live, "")
	if !l.listed {
		l.runRead(false) // M3.10h: not available
	}
}
