package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The session-state gate (docs/briefs/fix-session-state-gate.md, F1): one
// table says what may start in each state of a server's session, and each
// action of gateAct asks it before it starts, in place of a check of its
// own. Some actions are not in the table and decide for themselves: the
// list is docs/DESIGN.md §8.7, "Not in the table". The words of a refusal
// stay with the action, in its place in its gate order; the table only
// decides.

// gateState is one row of the table: what a server's session is, as far as
// an action cares.
type gateState int

const (
	gsConnecting   gateState = iota // Idle, Connecting, AwaitServer, SigningIn, Listing
	gsLive                          // Live
	gsReconnecting                  // Backoff
	gsEnded                         // Closed: the session is over for good
	gsSignedOut                     // SignedOut, or no stored account
	gsNotConnected                  // no session and not signed out: N79's question waits or was answered no, a problem
	gateStates
)

func (g gateState) String() string {
	return [...]string{"connecting", "live", "reconnecting", "ended", "signed out", "not connected"}[g]
}

// gateAct is an action the user starts: a closed set, each with a class.
type gateAct int

const (
	gaMessage     gateAct = iota // a message, or a // line
	gaCommand                    // a server command
	gaNick                       // /nick
	gaJoin                       // /join's queue, the switcher's join
	gaCreate                     // /create, /create-private, /thread, `t` and Enter in a thread's title (M3.7a2, B1, B8)
	gaLeave                      // /leave
	gaRename                     // /rename, /topic
	gaInvite                     // /invite, /remove
	gaMarkRead                   // /read, /read all, the menu's mark read
	gaHelp                       // /help going to the server as a command
	gaEditSave                   // Enter in the EDIT mode: the edit's save
	gaDeleteSave                 // y at the delete's confirm (M3.5a3, B4)
	gaMoveSave                   // Enter in the move's picker (M3.5a4, B4)
	gaReactSend                  // a digit or the search's Enter in the reaction picker (M3.6a2, B3; M3.6a3, B8)
	gaStatus                     // /status and the s menu
	gaMute                       // /mute, /unmute and the m menu
	gaPause                      // pause
	gaCommandList                // the / command list's ask
	gaListRooms                  // the rooms-not-joined listing
	gaRetryPost                  // a retry of an outbox row
	gaRetryRow                   // a retry of a failure row; reading a room open to read again
	gaUpload                     // /upload, its question and its y (M4.2a4, B4)
	gateActs
)

// gateClass is what an action is for the table.
type gateClass int

const (
	gcWrite   gateClass = iota // queued while connecting or reconnecting; refused when ended, signed out or not connected
	gcRequest                  // never queued: live only
	gcRetry                    // asks the session again; refused when ended or signed out, quiet with no session
	gateClasses
)

// gateClassOf is each action's class: an action with no entry fails the
// walk test (TestGateWalk).
var gateClassOf = map[gateAct]gateClass{
	gaMessage: gcWrite, gaCommand: gcWrite, gaNick: gcWrite, gaJoin: gcWrite,
	gaCreate: gcWrite, gaLeave: gcWrite, gaRename: gcWrite, gaInvite: gcWrite,
	gaMarkRead: gcWrite, gaHelp: gcWrite, gaEditSave: gcWrite, gaDeleteSave: gcWrite, gaMoveSave: gcWrite, gaReactSend: gcWrite,
	gaStatus: gcRequest, gaMute: gcRequest, gaPause: gcRequest,
	gaCommandList: gcRequest, gaListRooms: gcRequest, gaUpload: gcRequest,
	gaRetryPost: gcRetry, gaRetryRow: gcRetry,
}

// verdict is the table's answer.
type verdict int

const (
	vAllow  verdict = iota // the action may start
	vRefuse                // refused, and the action says so
	vQuiet                 // nothing to do, and nothing to say
)

// gateTable is the table: a class in a state.
var gateTable = [gateClasses][gateStates]verdict{
	// Columns, in gateState order: connecting, live, reconnecting, ended,
	// signed out, not connected.
	gcWrite:   {vAllow, vAllow, vAllow, vRefuse, vRefuse, vRefuse},
	gcRequest: {vRefuse, vAllow, vRefuse, vRefuse, vRefuse, vRefuse},
	gcRetry:   {vAllow, vAllow, vAllow, vRefuse, vRefuse, vQuiet},
}

// gateStateOf is server s's row. stub: a test stands in for the session.
func gateStateOf(s *server, stub bool) gateState {
	switch {
	case s.signedOut || s.state == client.SignedOut:
		return gsSignedOut
	case s.state == client.Closed:
		// B12: a session that ended before any sign-in (such as a host
		// that is no Apron server) is ended too.
		return gsEnded
	case s.session == nil && !stub:
		return gsNotConnected
	}
	switch s.state {
	case client.Live:
		return gsLive
	case client.Backoff:
		return gsReconnecting
	}
	return gsConnecting
}

// gateOf is the table's answer for action a on server s.
func gateOf(s *server, stub bool, a gateAct) verdict {
	return gateTable[gateClassOf[a]][gateStateOf(s, stub)]
}

// gate is the table's answer for action a on server s, a test's stand-in
// for the session taken from the shell's hooks.
func (m *Shell) gate(s *server, a gateAct) verdict {
	return gateOf(s, m.gateStub(a), a)
}

// refused reports action a on server s not allowed now (a quiet answer
// counts: there is nothing to start).
func (m *Shell) refused(s *server, a gateAct) bool { return m.gate(s, a) != vAllow }

// gateStub reports a test standing in for the session of action a.
func (m *Shell) gateStub(a gateAct) bool {
	switch a {
	case gaMessage, gaUpload:
		return m.send != nil
	case gaCommand, gaHelp:
		return m.sendCmd != nil
	case gaNick:
		return m.sendName != nil
	case gaJoin:
		return m.joinRoom != nil
	case gaCreate:
		return m.createRoom != nil || m.createJoin != nil
	case gaLeave:
		return m.leaveRoom != nil
	case gaRename:
		return m.updateRoom != nil
	case gaInvite:
		return m.writeMember != nil
	case gaMarkRead:
		return m.markHook != nil
	case gaEditSave:
		return m.editSave != nil || m.editJoin != nil
	case gaDeleteSave:
		return m.deleteSave != nil || m.deleteJoin != nil
	case gaMoveSave:
		return m.moveSave != nil
	case gaReactSend:
		return m.reactSend != nil
	case gaStatus:
		return m.setStatus != nil
	case gaMute, gaPause:
		return m.setMute != nil
	case gaRetryPost:
		return m.retrySend != nil
	case gaCommandList, gaListRooms:
		// These ask no hook of their own: the state alone decides.
		return true
	}
	return false
}

// notSignedIn is the words of a retry refused while ended or signed out
// (the writes spell the same words at their own gates).
func (m *Shell) notSignedIn(s *server) tea.Cmd {
	return m.sayRefused(notSignedInRefusal(s))
}
