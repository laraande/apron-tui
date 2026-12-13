package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// What the status bar says of a connection that is not live (docs/DESIGN.md
// §5.1; slice M2.4d, brief docs/briefs/M2.4d.md): while it waits to
// connect again, the time left, the short reason and `Ctrl+T now`; for a
// server signed out or disconnected, the state's own reason in the reason
// slot.

// signedOutWhy is the reason of a SignedOut that gave none, such as an
// id-less denied without a message (B7).
const signedOutWhy = "the server signed you out"

// connWords is what the status bar says of a server's connection beyond
// its state's name.
type connWords struct {
	// why is the short reason of the latest Backoff, SignedOut or Closed
	// (client.StateChanged.Brief), raw server text; hasWhy: the state
	// has one. A server signed out from the start (no stored account)
	// has none.
	why    string
	hasWhy bool
	// retryAt is when a Backoff connects again: when its event came, plus
	// its Delay; zero for a Delay of 0 (B2).
	retryAt time.Time
}

// connTickMsg: a second of the current server's wait passed (B3).
type connTickMsg struct{}

// connEvent notes what the status bar says of server s's new state ev,
// which came at now.
func (s *server) connEvent(ev client.StateChanged, now time.Time) {
	c := &s.conn
	c.why, c.hasWhy, c.retryAt = "", false, time.Time{}
	switch ev.State {
	case client.Backoff:
		c.why, c.hasWhy = ev.Brief, ev.Brief != ""
		if ev.Delay > 0 {
			c.retryAt = now.Add(ev.Delay)
		}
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
// Backoff's, a SignedOut's or a Closed's, through serverText; "" for
// every other state, and while N79's problem stands in its place.
func (m *Shell) stateReason(s server) string {
	if !s.conn.hasWhy || s.problem != "" || s.askInsecure {
		return ""
	}
	return m.serverText(s.conn.why)
}

// waiting reports whether server s waits to connect again with time
// left (B2): in Backoff, its retryAt ahead.
func (m *Shell) waiting(s server) bool {
	return stateText(s) == client.Backoff.String() && s.conn.retryAt.After(m.clock())
}

// stateWords is server s's state as the status bar's state slot says it:
// stateText, and while it waits to connect again the time left,
// `reconnecting in 12s`, `in 1m 05s`, `at 14:52` (B2, untilWords). With
// no wait, or once it is over, `reconnecting` alone.
func (m *Shell) stateWords(s server) string {
	st := stateText(s)
	if m.waiting(s) {
		return st + " " + m.untilWords(s.conn.retryAt, m.clock())
	}
	return st
}

// connTick asks for the next second of the current server's wait, while
// it waits with time left (B3): also under help, a popup or a question,
// so that the time is right when they close. It ends when the server
// stops waiting, or another becomes current.
func (m *Shell) connTick() tea.Cmd {
	s := m.current()
	if m.connTicking || !m.ticking || s == nil || !m.waiting(*s) {
		return nil
	}
	m.connTicking = true
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return connTickMsg{} })
}
