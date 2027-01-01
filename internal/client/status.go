package client

import (
	"encoding/json/jsontext"
	"errors"
	"slices"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// Your chosen status (slice M2.2h5, the M2.2h5 mockup's agreed options):
// set with a me request with status (§4.5, §3.3.2), on one server at a
// time, from the server's heading in the sidebar. The session sends it only
// on a live connection whose server has the status capability, and only a
// value the server takes (§4.5.1). The chosen status changes only with the
// you that comes back, in me's result or a user notification (§4.5.2
// "Clients take the user's own chosen status only from you"), through
// YourStatus; the result says only how the request ended.

// YourStatus is your chosen status on the server as the session holds it
// (§4.5.1), sent when it changes. Known is false when the server sent none
// (§4.5.2 "A user without a status has no known status"), before the first
// sign-in, and while the server frame lists no status: one sent then is
// held for the first frame that lists it, or ignored (heedsStatus). Value
// is server text, "" for None: an unknown value is shown as it is, through
// sanitize.
type YourStatus struct {
	Value string
	Known bool
}

func (YourStatus) event() {}

// The chosen statuses of §4.5.1: online and "" are always taken.
const (
	StatusOnline    = "online"
	StatusDND       = "dnd"
	StatusInvisible = "invisible"
	StatusNone      = ""
)

// Takes reports whether a server whose server frame is srv takes v as a
// chosen status (§4.5.1): online and "" always, an optional value when
// server.status lists it. Only dnd and invisible are offered as optional
// values (N111).
func Takes(srv *proto.Server, v string) bool {
	switch v {
	case StatusOnline, StatusNone:
		return true
	case StatusDND, StatusInvisible:
		return srv != nil && slices.Contains(srv.Status, v)
	}
	return false
}

// StatusResult is how a SetStatus ended. Exactly one of NotSent, Lost,
// NoAnswer, Err, or none (the server applied it) holds.
type StatusResult struct {
	// Asked is the status asked for.
	Asked string
	// NotSent says why nothing was sent: the connection is not live, the
	// server has no status capability (NoMutes), or it does not take
	// Asked (NotTaken).
	NotSent NotSent
	// Lost: the connection ended before the server answered. The status
	// comes with the next sign-in (§4.5.4).
	Lost bool
	// NoAnswer: no reply within MuteTimeout; the reply is no longer
	// waited for. A you that comes later still changes the screen.
	NoAnswer bool
	// Err is the server's error (§1.1): nothing changed. Its Message is
	// server text: sanitize it.
	Err *proto.Error
	// RetryAfter is the wait a retry_after asked for, clamped; 0 when
	// none.
	RetryAfter time.Duration
	// Got is the chosen status the result's you carries, which may differ
	// from Asked: a server stores "" for a value it does not take
	// (§4.5.1). Echoed: the result's you carried a status; without one
	// nothing changes on screen (§4.5.2: only you sets it).
	Got    string
	Echoed bool
}

func (StatusResult) event() {}

// statusReq is a me request with status that waits for its reply. late:
// its MuteTimeout passed and NoAnswer was sent; its reply is still taken,
// for the you in it, without a second result (found by the code review:
// a forgotten reply is dropped, and a server MAY send no user
// notification to the asking connection, §3.3.3).
//
// n numbers the requests of the connection: a late reply is applied only
// when no newer request's result has set your status, so it never undoes
// a newer answer (found by the re-check of the review fixes), and is not
// dropped for a newer request that then fails (the spec review, §1.1).
type statusReq struct {
	asked string
	late  bool
	n     int
}

// SetStatus asks the server to set your chosen status to v (§4.5.1). It
// never blocks: false when the session's command queue is full, and
// nothing is sent; otherwise a StatusResult follows. The UI sends one
// request at a time per server.
func (s *Session) SetStatus(v string) bool {
	select {
	case s.cmds <- func(l *loop) { s.statusCmd(l, v) }:
		return true
	default:
		return false
	}
}

// statusCmd runs SetStatus on the session loop; l is nil between
// connections.
func (s *Session) statusCmd(l *loop, v string) {
	res := StatusResult{Asked: v}
	switch {
	case l == nil || l.state != Live:
		res.NotSent = NotLive
	case !l.server.HasCapability("status"):
		// §4: never use a capability that is not listed.
		res.NotSent = NoMutes
	case !Takes(l.server, v):
		// §4.5.1 "Clients offer only the listed optional values."
		res.NotSent = NotTaken
	}
	if res.NotSent != Sent {
		s.emitFrom(l, res)
		return
	}
	p := struct {
		Status string `json:"status"`
	}{v}
	call, err := l.request("", proto.MethodMe, p)
	if err != nil {
		l.s.log.Debug("me request not written", "err", err.Error())
		res.NotSent = SendFailed
		l.emit(res)
		return
	}
	if l.statusReqs == nil {
		l.statusReqs = map[string]*statusReq{}
	}
	l.statusSent++
	l.statusReqs[call.ID] = &statusReq{asked: v, n: l.statusSent}
	l.after(MuteTimeout, call.ID) // as a mute's (the M2.2h5 mockup)
}

// statusTimeout ends the wait for the reply to a me request with status:
// the UI may ask again, and a reply that comes later still sets your
// status; false when id is not one, or it was answered.
func (l *loop) statusTimeout(id string) bool {
	r, ok := l.statusReqs[id]
	if !ok || r.late {
		return ok
	}
	r.late = true
	l.emit(StatusResult{Asked: r.asked, NoAnswer: true})
	return true
}

// statusReply handles the reply to a me request with status; false when id
// is not one.
func (l *loop) statusReply(id string, res jsontext.Value, err error) bool {
	r, ok := l.statusReqs[id]
	if !ok {
		return false
	}
	delete(l.statusReqs, id)
	l.statusAnswered = max(l.statusAnswered, r.n)
	out := StatusResult{Asked: r.asked}
	emit := l.emit
	if r.late {
		emit = func(Event) {} // its NoAnswer was the result
	}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		out.Err = pe
		if pe.Code == proto.CodeRetryAfter {
			if d, ok := pe.RetryAfter(); ok {
				out.RetryAfter = ClampRetryAfter(d)
			}
		}
	case err != nil:
		// The connection went (ErrClosed): as lost.
		out.Lost = true
	case r.late && r.n < l.statusApplied:
		l.s.log.Debug("late me result after a newer answer: not applied", "id", id)
	default:
		var mr proto.MeResult
		if derr := proto.Unmarshal(res, &mr); derr != nil {
			l.s.log.Debug("me result not decoded", "err", derr.Error())
		}
		// A you without user_id (§3.3.1 requires one) is taken as yours:
		// it answers your own request. Another user_id is not.
		if mr.You != nil && (mr.You.UserID == "" || mr.You.UserID == l.st.userID) {
			// §3.3.1: you in a result is complete (slice M2.4f1 B2).
			you := keptYou(*mr.You)
			you.UserID = l.st.userID
			was, _ := l.st.users.name(you.UserID)
			l.st.users.replace(l.notYourStatus(you))
			l.capUsers()
			if n, _ := you.Name.Get(); n != was {
				// The name kept for you changed (another device's, with
				// no user notification, §3.3.3): the UI shows the name
				// the client holds (found by the spec review of slice
				// M3.1b3).
				l.emit(YouUpdated{You: you})
			}
			// §4.5.2: your chosen status, from you only; null as None
			// (N112).
			if v, ok := mr.You.Status.Get(); ok || mr.You.Status.Null {
				l.st.setStatus(v, true, l.emit)
				l.statusApplied = max(l.statusApplied, r.n)
				out.Got, out.Echoed = v, true
			}
		}
		if !out.Echoed {
			// N112: a you without status keeps the status held; a user
			// notification may still bring it.
			l.s.log.Debug("me result without your status", "id", id)
		}
	}
	emit(out)
	return true
}

// lostStatus is the result of the request still waiting when the
// connection ended, if any.
func (l *loop) lostStatus() []StatusResult {
	var out []StatusResult
	for _, id := range sortedKeys(l.statusReqs) {
		if r := l.statusReqs[id]; !r.late {
			out = append(out, StatusResult{Asked: r.asked, Lost: true})
		}
	}
	clear(l.statusReqs)
	return out
}

// heedsStatus reports whether the current server frame lists status, so
// that a mute or your status that came applies (§3.1: the latest frame
// replaces the last; §4: the capability's; N159 (c)). Without it SetMute
// and SetStatus could not undo one; one a server sends in answer to a /mute
// or /status it took as a command does not apply either (the user,
// 2026-12-26). What is not heeded is held (heldStatus) or, once a frame of
// the connection listed status, dropped for good. statusNotice asks before
// it reads the params, so any status notification counts; youStatus asks
// when a you carries one. statusReply need not: the frame that drops status
// ends its requests (noMutes). The first of a connection is logged, without
// its values.
func (l *loop) heedsStatus() bool {
	if l.server != nil && l.server.HasCapability("status") {
		return true
	}
	if !l.statusIgnored {
		l.statusIgnored = true
		l.s.log.Debug("mute or status not applied: the server does not list status")
	}
	return false
}

// heldStatus is what the server sent of status from the auth result on, on
// a connection where no server frame has listed status yet: your status when
// known, and your mutes, within the limits of those in force. A server may
// list status only in a frame after the sign-in (§3.1, N19), which puts them
// in force (applyHeld; N159 (c), decided by the user, 2026-12-26). It
// belongs to the connection: the next sign-in brings its own (§4.5.4).
type heldStatus struct {
	mutes  mutes
	status string
	known  bool
}

// applyHeld puts what is held in force, at the first frame that lists
// status. The mutes in force are none: the sign-in dropped them, and
// nothing applied since. The turn sends them as any mute, not before Live
// (N102).
func (l *loop) applyHeld() {
	h := l.held
	if h == nil {
		return
	}
	l.held = nil
	if h.known {
		l.st.setStatus(h.status, true, l.emit)
	}
	l.st.mutes = h.mutes
	l.st.mutesChanged = true
}

// youStatus takes your chosen status from a you that carries one, null as
// None (N112): it is set, held or ignored (heedsStatus).
func (l *loop) youStatus(you proto.User) {
	if !you.Status.Set {
		return
	}
	v, _ := you.Status.Get()
	switch {
	case l.heedsStatus():
		l.st.setStatus(v, true, l.emit)
	case l.held != nil:
		l.held.status, l.held.known = v, true
	}
}

// setStatus keeps your chosen status, and sends YourStatus when it
// changed. Only dnd silences the bell (§4.5.1).
func (st *sessionState) setStatus(v string, known bool, emit func(Event)) {
	if !known {
		v = ""
	}
	st.dnd = known && v == StatusDND
	if st.status == v && st.statusKnown == known {
		return
	}
	st.status, st.statusKnown = v, known
	emit(YourStatus{Value: v, Known: known})
}
