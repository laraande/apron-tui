package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// What the status bar says of a connection that is not live (docs/DESIGN.md
// §5.1; slice M2.4d, brief docs/briefs/M2.4d.md): while it waits to
// connect again, the time left, the short reason and `Ctrl+T now`; for a
// server signed out or disconnected, the state's own reason in the reason
// slot; and for a minute after a connection that was live comes back,
// `reconnected 14:02 (<reason>)`. /reconnect does what Ctrl+T does, from
// the input (B10).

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
	// wasLive: this session reached Live; liveConn: the connection did
	// (a re-list keeps it). dropWhy is the Brief of the Backoff that
	// ended the last live connection, not of the failed attempts after
	// it (B5); dropAt is when that Backoff came, which the server log's
	// `reconnected after` counts from (slice M2.4e1, B12).
	wasLive, liveConn bool
	dropWhy           string
	dropAt            time.Time
	// againAt is when the session went Live again, and againWhy the
	// dropWhy then: `reconnected` for reconnectedFor from againAt (B5);
	// zero when it did not, or a drop ended the minute.
	againAt  time.Time
	againWhy string
}

// reconnectedFor is how long `reconnected` stands in the state slot
// after a connection that was live comes back (B5).
const reconnectedFor = time.Minute

// connTickMsg: a second of the current server's wait passed (B3), or its
// `reconnected` minute ended (B5); at is when it was due, Shell.connDue
// then. A tick that a nearer one replaced is stale, and ignored.
type connTickMsg struct{ at time.Time }

// connEvent notes what the status bar says of server s's new state ev,
// which came at now.
// A new session (Adopt, after SignedOut) starts from connWords{}, so its
// first Live is `live`.
func (s *server) connEvent(ev client.StateChanged, now time.Time) {
	c := &s.conn
	c.why, c.hasWhy, c.retryAt = "", false, time.Time{}
	switch ev.State {
	case client.Live:
		if !c.liveConn {
			if c.wasLive {
				c.againAt, c.againWhy = now, c.dropWhy
			}
			c.liveConn, c.wasLive = true, true
		}
		return
	case client.Listing:
		return // a re-list keeps the connection and its minute
	}
	if c.liveConn && ev.State == client.Backoff {
		c.dropWhy, c.dropAt = ev.Brief, now
	}
	c.liveConn, c.againAt = false, time.Time{} // a drop ends the minute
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

// reconnected reports whether server s is live within reconnectedFor of
// going Live again (B5).
func (m *Shell) reconnected(s server) bool {
	a := s.conn.againAt
	return stateText(s) == client.Live.String() && !a.IsZero() && m.clock().Before(a.Add(reconnectedFor))
}

// stateWords is server s's state as the status bar's state slot says it:
// stateText, and while it waits to connect again the time left,
// `reconnecting in 12s`, `in 1m 05s`, `at 14:52` (B2, untilWords); with
// no wait, or once it is over, `reconnecting` alone. For the minute
// after it went Live again, `reconnected 14:02` in live's place (B5);
// why is the reason of the drop that ended the live connection, through
// serverText, for the parentheses after it ("" for none).
func (m *Shell) stateWords(s server) (st, why string) {
	st = stateText(s)
	switch {
	case m.waiting(s):
		return st + " " + m.untilWords(s.conn.retryAt, m.clock()), ""
	case m.reconnected(s):
		return "reconnected " + s.conn.againAt.In(m.zone()).Format("15:04"), m.serverText(s.conn.againWhy)
	}
	return st, ""
}

// connTick asks for the next second of the wait of the server the status
// bar shows (the current one, or the server panel's, slice M2.4e1), while
// it waits with time left (B3), due when the time left reaches a whole
// second, or for the end of its `reconnected`
// minute (B5): also under help, a popup or a question, so that the
// status bar is right when they close. It ends when the server stops
// waiting, or another becomes current. A tick on its way that is due
// later than the one needed now (the minute's, when the connection drops
// within it or the current server changes to one that waits) is
// replaced: Update ignores it when it comes.
func (m *Shell) connTick() tea.Cmd {
	s := m.barServer()
	if !m.ticking || s == nil {
		return nil
	}
	now := m.clock()
	var d time.Duration
	switch {
	case m.waiting(*s):
		// At the next whole second before retryAt, where waitWords,
		// which rounds up, reads one less: a late tick then skips no
		// number.
		if d = s.conn.retryAt.Sub(now) % time.Second; d == 0 {
			d = time.Second
		}
	case m.reconnected(*s):
		d = s.conn.againAt.Add(reconnectedFor).Sub(now)
	default:
		return nil
	}
	at := now.Add(d)
	if !m.connDue.IsZero() && !m.connDue.After(at) {
		return nil // the tick on its way comes soon enough
	}
	m.connDue = at
	return tea.Tick(d, func(time.Time) tea.Msg { return connTickMsg{at} })
}

// reconnectNow has every server's session connect at once, when it waits
// to (client.Session.ReconnectNow): Ctrl+T, and /reconnect.
func (m *Shell) reconnectNow() {
	for i, s := range m.servers {
		switch {
		case m.reconnect != nil:
			m.reconnect(i)
		case s.session != nil:
			s.session.ReconnectNow()
		}
	}
}

// reconnectLine is /reconnect (B10, B11): a local command, never sent as
// a command, now or after M3 (N116). It runs when a server waits to
// connect again: saved to the input history, the draft cleared, and no
// notice, as the state changes in the status bar. With none waiting it
// says so, and the draft stays, unsaved, as a refused /read's does; with
// a word after it, it says it takes none.
func (m *Shell) reconnectLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/reconnect takes nothing after it", stWarn)
	}
	if !slices.ContainsFunc(m.servers, func(s server) bool { return stateText(s) == client.Backoff.String() }) {
		return m.say("no server is waiting to reconnect", stPlain)
	}
	m.remember(text) // it ran: saved (history.go, B1 of M2.3e)
	m.draft, m.back, m.inTop = nil, 0, 0
	m.reconnectNow()
	return nil
}
