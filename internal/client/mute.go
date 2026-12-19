package client

import (
	"errors"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// Setting the user's mutes from the terminal (slice M2.2h3, the M2.2h3
// mockup's agreed options): a status request with mute (§4.5.3), of a
// room or, without one, of everything (a pause). The session sends it
// only on a live connection whose server has the status capability, one
// at a time per room (the UI asks again only after the result). What the
// screen shows changes only with the status notification that comes back
// (§4.5.3 "Clients apply a status that they receive as their own
// setting"), through RoomScope and Quiet as before (bell.go); the result
// says only how the request ended.

// Mute is a mute's value in a status request (§4.5.3).
type Mute struct {
	// On: mute; false unmutes (mute: false).
	On bool
	// For is how long, rounded up to whole seconds; 0 with On is until
	// unmuted (mute: true).
	For time.Duration
}

// value is m as the request's mute: false, true, or the seconds.
func (m Mute) value() any {
	switch {
	case !m.On:
		return false
	case m.For <= 0:
		return true
	}
	return int64((m.For + time.Second - 1) / time.Second)
}

// MuteResult is how a SetMute ended. Exactly one of NotSent, Lost,
// NoAnswer, Err, or none (the server applied it) holds.
type MuteResult struct {
	// RoomID is the room asked about; "" for everything (a pause).
	RoomID string
	Mute   Mute
	// NotSent says why nothing was sent: the connection is not live, or
	// the server has no status capability.
	NotSent NotSent
	// Lost: the connection ended before the server answered. The mutes
	// in effect come with the next sign-in (§4.5.4).
	Lost bool
	// NoAnswer: no reply within MuteTimeout; the reply is no longer
	// waited for. A status that comes later still changes the screen.
	NoAnswer bool
	// Err is the server's error (§1.1): nothing changed (§4.5.3). Its
	// Message is server text: sanitize it.
	Err *proto.Error
	// RetryAfter is the wait a retry_after asked for, clamped; 0 when
	// none.
	RetryAfter time.Duration
	// Echoed: a status for the room (or for everything) came before the
	// {}: what the screen shows changed with it. It is any status for the
	// room, this request's or another client's: the screen shows what the
	// session holds either way. A {} without one changes nothing on
	// screen (N110).
	Echoed bool
}

// NotSent is why an ask sent nothing: SetMute, SetStatus, AskCommands or
// AskNotJoined.
type NotSent uint8

const (
	Sent          NotSent = iota
	NotLive               // the connection is not live
	NoMutes               // the server has no status capability, or dropped it
	SendFailed            // the request could not be written
	NotTaken              // the server does not take the status (§4.5.1)
	NoCommandList         // the server frame lacks ext:command_list or command (commandlist.go)
	NoRooms               // the server frame lacks rooms (notjoined.go)
	AlreadyAsked          // a listing of the rooms not joined waits (notjoined.go)
)

func (MuteResult) event() {}

// muteReq is a status request with mute that waits for its reply.
type muteReq struct {
	room   string
	mute   Mute
	echoed bool
}

// SetMute asks the server to mute or unmute room, or everything when room
// is "" (§4.5.3). It never blocks: false when the session's command queue
// is full, and nothing is sent; otherwise a MuteResult follows. The UI
// sends one request at a time per room.
func (s *Session) SetMute(room string, m Mute) bool {
	select {
	case s.cmds <- func(l *loop) { s.muteCmd(l, room, m) }:
		return true
	default:
		return false
	}
}

// muteCmd runs SetMute on the session loop; l is nil between connections.
func (s *Session) muteCmd(l *loop, room string, m Mute) {
	res := MuteResult{RoomID: room, Mute: m}
	switch {
	case l == nil || l.state != Live:
		res.NotSent = NotLive
	case !l.server.HasCapability("status"):
		// §4: never use a capability that is not listed.
		res.NotSent = NoMutes
	}
	if res.NotSent != Sent {
		s.emitFrom(l, res)
		return
	}
	p := struct {
		RoomID string `json:"room_id,omitzero"`
		Mute   any    `json:"mute"`
	}{room, m.value()}
	call, err := l.request("", proto.MethodStatus, p)
	if err != nil {
		l.s.log.Debug("status request not written", "err", err.Error())
		res.NotSent = SendFailed
		l.emit(res)
		return
	}
	if l.muteReqs == nil {
		l.muteReqs = map[string]*muteReq{}
	}
	l.muteReqs[call.ID] = &muteReq{room: room, mute: m}
	// A server that never answers does not leave the room asking until
	// the connection ends (the user's choice on PR #96).
	l.after(MuteTimeout, call.ID)
}

// MuteTimeout is how long a status request with mute waits for its reply.
const MuteTimeout = 30 * time.Second

// muteTimeout ends the wait for the reply to a status request with mute;
// false when id is not one, or it was answered.
func (l *loop) muteTimeout(id string) bool {
	r, ok := l.muteReqs[id]
	if !ok {
		return false
	}
	delete(l.muteReqs, id)
	l.forgetRequest(id)
	l.emit(MuteResult{RoomID: r.room, Mute: r.mute, NoAnswer: true})
	return true
}

// emitFrom emits e from the loop when there is one, else between
// connections.
func (s *Session) emitFrom(l *loop, e Event) {
	if l != nil {
		l.emit(e)
		return
	}
	s.emit(s.runCtx, e)
}

// muteEchoed notes a status notification for room ("" for everything):
// the requests for it that wait have their echo.
func (l *loop) muteEchoed(room string) {
	for _, r := range l.muteReqs {
		if r.room == room {
			r.echoed = true
		}
	}
}

// muteReply handles the reply to a status request with mute; false when
// id is not one.
func (l *loop) muteReply(id string, err error) bool {
	r, ok := l.muteReqs[id]
	if !ok {
		return false
	}
	delete(l.muteReqs, id)
	res := MuteResult{RoomID: r.room, Mute: r.mute, Echoed: r.echoed}
	var pe *proto.Error
	switch {
	case errors.As(err, &pe):
		res.Err = pe
		if pe.Code == proto.CodeRetryAfter {
			// Without data.retry_after, no wait is said (found by the
			// spec review: not "1 s").
			if d, ok := pe.RetryAfter(); ok {
				res.RetryAfter = ClampRetryAfter(d)
			}
		}
	case err != nil:
		// The connection went (ErrClosed): as lost.
		res.Lost = true
	case !r.echoed:
		// N110: a {} without the status changes nothing on screen.
		l.s.log.Debug("status result without the status notification", "id", id)
	}
	l.emit(res)
	return true
}

// noMutes ends the requests with mute, and the me requests with status,
// still waiting when a server frame drops status (§3.1, §4; N159): the mutes
// and the status are gone, and a reply that came later would be worded
// from the cleared state (found by the code review), or set dnd that
// nothing could undo (found by the re-check of the fixes). Their replies
// are forgotten; a late me request already had its NoAnswer.
func (l *loop) noMutes() {
	for _, id := range sortedKeys(l.muteReqs) {
		r := l.muteReqs[id]
		l.forgetRequest(id)
		l.emit(MuteResult{RoomID: r.room, Mute: r.mute, NotSent: NoMutes})
	}
	clear(l.muteReqs)
	for _, id := range sortedKeys(l.statusReqs) {
		r := l.statusReqs[id]
		l.forgetRequest(id)
		if !r.late {
			l.emit(StatusResult{Asked: r.asked, NotSent: NoMutes})
		}
	}
	clear(l.statusReqs)
}

// lostMutes are the results of the requests still waiting when the
// connection ended.
func (l *loop) lostMutes() []MuteResult {
	var out []MuteResult
	for _, id := range sortedKeys(l.muteReqs) {
		r := l.muteReqs[id]
		out = append(out, MuteResult{RoomID: r.room, Mute: r.mute, Lost: true})
	}
	clear(l.muteReqs)
	return out
}
