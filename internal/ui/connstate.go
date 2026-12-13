package ui

import (
	"github.com/laraande/apron-tui/internal/client"
)

// What the status bar says of a connection that is not live (docs/DESIGN.md
// §5.1; slice M2.4d, brief docs/briefs/M2.4d.md): the state's own reason
// in the reason slot, for a server signed out or disconnected.

// signedOutWhy is the reason of a SignedOut that gave none, such as an
// id-less denied without a message (B7).
const signedOutWhy = "the server signed you out"

// connWords is what the status bar says of a server's connection beyond
// its state's name.
type connWords struct {
	// why is the short reason of the latest SignedOut or Closed
	// (client.StateChanged.Brief), raw server text; hasWhy: the state
	// has one. A server signed out from the start (no stored account)
	// has none.
	why    string
	hasWhy bool
}

// connEvent notes what the status bar says of server s's new state ev.
func (s *server) connEvent(ev client.StateChanged) {
	c := &s.conn
	c.why, c.hasWhy = "", false
	switch ev.State {
	case client.SignedOut:
		c.why, c.hasWhy = ev.Brief, true
		if c.why == "" {
			c.why = signedOutWhy
		}
	case client.Closed:
		c.why, c.hasWhy = ev.Brief, ev.Brief != ""
	}
}

// stateReason is the reason the state of server s gives (B7, B8): a
// SignedOut's or a Closed's, through serverText; "" for every other
// state, and while N79's problem stands in its place.
func (m *Shell) stateReason(s server) string {
	if !s.conn.hasWhy || s.problem != "" || s.askInsecure {
		return ""
	}
	return m.serverText(s.conn.why)
}
