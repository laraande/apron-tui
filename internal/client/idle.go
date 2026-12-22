package client

import (
	"errors"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// The idle report (§4.5.3 `idle`; slice M3.9a, docs/briefs/M3.9a.md): a
// status request that tells the server whether somebody attends this
// connection. The UI says what it sees of the terminal (SetIdle); the
// session keeps what the server last accepted on the connection, and sends
// the state where the two differ. One report is in flight at a time, and it
// is never queued past its connection.

// idleRefusals is how many retry_after answers in a row stop the reports
// until the state next changes (B6).
const idleRefusals = 5

// idleInput is what the UI last said of the terminal (SetIdle).
type idleInput struct {
	// given: the UI said something; a session without it reports nothing
	// (tail; B11).
	given bool
	// input is the time of the last input.
	input          time.Time
	idle, focusOut bool
}

// idleValue is a state a report carries: idle since the last input at
// since, or attended.
type idleValue struct {
	idle  bool
	since time.Time
}

// same reports whether two values need no report between them: a later last
// input matters only to an idle one (B9).
func (v idleValue) same(o idleValue) bool {
	return v.idle == o.idle && (!v.idle || v.since.Equal(o.since))
}

// idleReport is a connection's part of the report.
type idleReport struct {
	signedIn bool
	// started: the sign-in's state was taken; holding: the connection
	// started unattended, so it is idle until an input after held (B3).
	started, holding bool
	held             time.Time
	// told is what the server last accepted, attended at first; unknown: a
	// report went unanswered, so it is not known (B7).
	told    idleValue
	unknown bool
	// reqID is the report in flight ("" for none), asked what it carries.
	reqID string
	asked idleValue
	sent  any // the idle param it was written with
	// refused is the report a retry_after refused last: sent again with the
	// same params it keeps its id (§1.2). An id of "" for none.
	refused struct {
		id    string
		asked idleValue
		sent  any
	}
	// failed is a state that is not asked again (B6, B7); nil for none.
	failed   *idleValue
	refusals int
	// until ends the wait of a retry_after (B6); dead: a write failed.
	until time.Time
	dead  bool
}

// idleDueMsg: a report that waited may go (the step after the turn sends
// it).
type idleDueMsg struct{}

// SetIdle says what the terminal shows of the user: the time of the last
// input, whether idle_after has passed since, and whether focus is out. It
// never blocks, and the latest wins. The session reports it on each
// connection (§4.5.3).
func (s *Session) SetIdle(lastInput time.Time, idle, focusOut bool) {
	s.idleMu.Lock()
	s.idleIn = idleInput{given: true, input: lastInput, idle: idle, focusOut: focusOut}
	s.idleMu.Unlock()
	select {
	case s.idlePoke <- struct{}{}:
	default:
	}
}

func (s *Session) idleInput() idleInput {
	s.idleMu.Lock()
	defer s.idleMu.Unlock()
	return s.idleIn
}

// idleStep sends the state when the server was not told it and nothing
// holds it back, and arms the timer of a wait. It runs after each turn of
// the loop.
func (l *loop) idleStep() {
	r := &l.idle
	if !r.signedIn || r.dead {
		return
	}
	in := l.s.idleInput()
	if !in.given {
		return
	}
	if !r.started {
		// B3: a connection that starts unattended is told at once, also
		// before idle_after has passed (§4.5.3). N186: the number is
		// still the seconds since the last input, not since focus left.
		r.started = true
		if in.idle || in.focusOut {
			r.holding, r.held = true, in.input
		}
	}
	// B1: after the sign-in only idle and input change the state.
	want := idleValue{in.idle || r.holding && in.input.Equal(r.held), in.input}
	if r.failed != nil && !want.same(*r.failed) {
		r.failed = nil
	}
	if r.reqID != "" || r.failed != nil || !l.server.HasCapability("status") || !r.unknown && want.same(r.told) {
		return
	}
	now := time.Now()
	until := r.until
	if l.retryLeft() > 0 {
		// B10: nothing within an id-less retry_after (§1.1).
		if t := l.retryAt.Add(l.retry); t.After(until) {
			until = t
		}
	}
	if until.After(now) {
		l.idleArm(until)
		return
	}
	var v any = false
	if want.idle {
		v = max(int64(now.Sub(want.since)/time.Second), 0)
	}
	p := struct {
		Idle any `json:"idle"`
	}{v}
	id := ""
	if want.same(r.refused.asked) && v == r.refused.sent {
		id = r.refused.id
	}
	r.refused.id = ""
	call, err := l.request(id, proto.MethodStatus, p)
	if err != nil {
		l.s.log.Debug("idle report not written", "err", err.Error())
		r.dead = true // the connection is ending (B7)
		return
	}
	r.reqID, r.asked, r.sent = call.ID, want, v
	l.after(MuteTimeout, call.ID)
}

func (l *loop) idleArm(at time.Time) {
	if l.idleDue != nil {
		if at.Equal(l.idleAt) {
			return
		}
		l.idleDue.Stop()
	}
	l.idleAt = at
	h := handler{ch: l.msgs, done: l.ctx.Done()}
	l.idleDue = time.AfterFunc(time.Until(at), func() { h.post(idleDueMsg{}) })
}

// idleReply handles the reply to an idle report; false when id is not one.
func (l *loop) idleReply(id string, err error) bool {
	r := &l.idle
	if r.reqID == "" || id != r.reqID {
		return false
	}
	r.reqID = ""
	asked := r.asked
	var pe *proto.Error
	switch {
	case errors.As(err, &pe) && pe.Code == proto.CodeRetryAfter:
		// B6: the state as it is when the wait ends goes then.
		r.until = time.Now().Add(clampedWait(pe))
		r.refused.id, r.refused.asked, r.refused.sent = id, asked, r.sent
		if r.refusals++; r.refusals >= idleRefusals {
			r.failed, r.refusals = &asked, 0
		}
	case errors.As(err, &pe):
		// B7: nothing changed (§4.5.3).
		l.s.log.Debug("idle report refused", "code", pe.Code)
		r.failed, r.refusals = &asked, 0
	case err != nil:
		r.dead = true // the connection went
	default:
		r.told, r.unknown, r.refusals = asked, false, 0
	}
	return true
}

// idleTimeout ends the wait for the reply to an idle report; false when id
// is not one. What the server was told is then not known (B7).
func (l *loop) idleTimeout(id string) bool {
	r := &l.idle
	if r.reqID == "" || id != r.reqID {
		return false
	}
	asked := r.asked
	r.reqID, r.unknown, r.failed, r.refusals = "", true, &asked, 0
	l.forgetRequest(id)
	return true
}

// idleNoStatus follows a server frame that drops status (§3.1): the answer
// of a report in flight is dropped, so what the server was told is not
// known; a later frame that lists status sends the state (B9).
func (l *loop) idleNoStatus() {
	r := &l.idle
	if r.reqID != "" {
		l.forgetRequest(r.reqID)
		r.reqID, r.unknown = "", true
	}
	r.failed, r.refusals = nil, 0
}
