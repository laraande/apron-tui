package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The server log (docs/DESIGN.md §8.13; slice M2.4e1, brief
// docs/briefs/M2.4e1.md): one ring of logMax entries per server, in memory
// only, that lasts while apron-tui runs; a new session for the same
// server keeps it. Each connection event, warning and failed room
// recovery is one entry, with the local time it came at. Its texts are
// built from sanitized parts (B8): identities through sanitize.Ident,
// reasons and warnings through serverText, the address without its query.
// No token or code is ever in one. The server panel (serverpanel.go) draws
// it. Slice M2.4e2 (brief docs/briefs/M2.4e2.md) adds the server's
// notices without a room and its errors without a request (notices.go):
// a welcome replaces the welcomes of the server's earlier connections.
// Slice M2.4e3 (brief docs/briefs/M2.4e3.md) adds a line when the
// server's capabilities change (B6) and one for a guest's new identity
// (B7).

// logMax is how many entries a server's log keeps: the next drops the
// oldest (B5).
const logMax = 500

// logEntry is one entry of a server's log.
type logEntry struct {
	at   time.Time
	text sanitize.Safe
	st   style // stPlain; stWarn for a connection's end or a server error; stFaint for the next try; stGood for a reconnect; stNoticeText for a notice
	// seq numbers the entries of the log in the order they came: the
	// panel keeps its place by it (B10), also when a welcome's entry is
	// removed from the middle (slice M2.4e2, B3).
	seq int
	// welcome is the connection (server.conns) whose welcome this entry
	// is; 0 for an entry that is not a welcome (B3).
	welcome int
	// under is an answer drawn under the text, part of this one entry
	// (slice M3.1b4, B6, B8): at most answerLines lines and a count line.
	under []logUnder
}

// logUnder is one line under a log entry's text.
type logUnder struct {
	text sanitize.Safe
	st   style
}

// serverLog is a server's ring of entries, oldest first. dropped counts
// the entries the ring dropped from its start, for the tests only: the
// panel keeps its place by an entry's seq, since a welcome's removal
// (B3) takes entries from the middle too. next is the seq of the next
// entry added.
type serverLog struct {
	entries []logEntry
	dropped int
	next    int
}

// add appends e with the next seq, dropping the oldest entry past logMax.
func (l *serverLog) add(e logEntry) {
	e.seq = l.next
	l.next++
	l.entries = append(l.entries, e)
	if n := len(l.entries) - logMax; n > 0 {
		// append reallocates once the slice reaches its capacity, so the
		// dropped entries' memory goes with the old array.
		l.entries = l.entries[n:]
		l.dropped += n
	}
}

// dropWelcomes removes the welcomes of connections before conn (slice
// M2.4e2, B3). The other entries keep their seq, so the panel's lines
// stay where they were.
func (l *serverLog) dropWelcomes(conn int) {
	l.entries = slices.DeleteFunc(l.entries, func(e logEntry) bool { return e.welcome != 0 && e.welcome < conn })
}

// logLine adds text to server i's log at the time now, in style st.
func (m *Shell) logLine(i int, text string, st style) {
	m.servers[i].log.add(logEntry{at: m.clock(), text: sanitize.Line(text), st: st})
}

// The log steps (B6) add what server i's log says of a session event,
// one entry per event; each Backoff adds two (its reason and the next
// try), a server frame of another version its warning and a sign-in as
// another user its identity change, or a tokenless guest's its new
// identity (slice M2.4e3, B7); a server frame while the connection is
// live, or going live, a changed capability set (slice M2.4e3, B6); a
// server error without a request (client.Notice) its `server error:`
// line (slice M2.4e2, B5; the notices without a room are notices.go's).
// Each runs first for its event (events.go), before the shell applies
// it, so that s.conn still says what the connection was before it.

// logServer logs a server frame.
func (m *Shell) logServer(i int, ev client.ServerChanged) {
	s := &m.servers[i]
	name := sanitize.Ident(ev.Server.Title).String()
	if name == "" {
		name = s.shownAddr().String()
	}
	m.logLine(i, "server: "+name+", apron "+strconv.Itoa(ev.Server.Apron), stPlain)
	if ev.OtherVersion && s.warnedVersion != ev.Server.Apron {
		// The notice states.go shows, logged as a warning.
		m.logLine(i, "warning: "+versionNote(*s, ev), stPlain)
	}
	if s.conn.liveConn {
		// N19: (B6) a frame before the connection is live is
		// compared when it goes live (logState), never on its own.
		m.logCaps(i, ev.Server.Capabilities)
	}
}

// logSignedIn logs a sign-in, and a change of identity with it.
func (m *Shell) logSignedIn(i int, ev client.SignedIn) {
	m.logLine(i, "signed in as @"+sanitize.Name("", ev.You.UserID).String(), stPlain)
	switch {
	case !ev.AnotherAccount():
	case !ev.NewIdentity:
		m.logIdentity(i, ev.You.UserID, ev.Previous)
	case !ev.TokenIssued:
		// B7: a guest without a token is new on each connection.
		m.logLine(i, "new guest identity: @"+sanitize.Name("", ev.You.UserID).String()+" (was @"+sanitize.Name("", ev.Previous).String()+")", stPlain)
	}
}

// logCommandList logs the failure of a command list request (slice
// M3.1c4, B6); an answer, or one that is not the one waited for, logs
// nothing.
func (m *Shell) logCommandList(i int, ev client.CommandList) {
	if text := m.servers[i].commandListFailed(ev); text != "" {
		m.logLine(i, text, stPlain)
	}
}

// logListed logs a room list.
func (m *Shell) logListed(i int, ev client.RoomsListed) {
	if !m.servers[i].conn.liveConn && !ev.Partial {
		// A re-list on a live connection logs nothing, nor does a
		// partial listing (N6): a history probe's rooms, not a
		// room_list (§4.2.1).
		// F18: past the room limit some joined rooms have no row.
		line := "rooms listed: " + strconv.Itoa(len(ev.Joined)) + " joined"
		if n := len(ev.NoRow); n > 0 {
			line += ", " + strconv.Itoa(n) + " without a row"
		}
		m.logLine(i, line, stPlain)
	}
}

// logWarning logs a warning from the session.
func (m *Shell) logWarning(i int, ev client.Warning) {
	m.logLine(i, "warning: "+m.serverText(ev.Text), stPlain)
}

// logError logs a server error that replies to no request.
func (m *Shell) logError(i int, ev client.Notice) {
	// N93: (slice M2.4e2, B5) logged when it comes, so it sits above
	// the Backoff lines of a close that follows it.
	m.logLine(i, serverErrText(ev.Text), stWarn)
}

// logRecovery logs a room's failed recovery.
func (m *Shell) logRecovery(i int, ev client.RoomRecovery) {
	if ev.Phase == client.PhaseFailed {
		m.logLine(i, m.roomName(i, ev.RoomID).String()+": history unavailable: "+m.serverText(ev.Reason), stPlain)
	}
}

// logIdentity logs a change of the connection's identity from old to now;
// a user_id with nothing visible shows as `?`, as sanitize.Name gives it.
func (m *Shell) logIdentity(i int, now, old string) {
	m.logLine(i, "identity changed: now @"+sanitize.Name("", now).String()+" (was @"+sanitize.Name("", old).String()+")", stPlain)
}

// logCaps compares caps, a server frame's capabilities, with the set
// server i's log compared last in this run (slice M2.4e3, B6), and logs
// `capabilities: added a, b; removed c` (or only one part) in the warning
// color when they differ, each list as capsShown gives it. The sets are
// compared as the frames give them, so names that capsShown draws alike
// (cut at sanitize.MaxIdentWidth, or differing only in an invisible
// character) still count as a change (the M2.4e3 code review, C5). The
// run's first set, and a set that is the same, log nothing.
func (m *Shell) logCaps(i int, caps []string) {
	s := &m.servers[i]
	now := slices.Compact(slices.Sorted(slices.Values(caps)))
	prev, seen := s.capsLogged, s.capsLoggedSeen
	s.capsLogged, s.capsLoggedSeen = now, true
	if !seen {
		return
	}
	var parts []string
	if added := capsMinus(now, prev); len(added) > 0 {
		parts = append(parts, "added "+capsListed(capsShown(added)))
	}
	if removed := capsMinus(prev, now); len(removed) > 0 {
		parts = append(parts, "removed "+capsListed(capsShown(removed)))
	}
	if len(parts) > 0 {
		m.logLine(i, "capabilities: "+strings.Join(parts, "; "), stWarn)
	}
}

// capsLogPart is how many cells one list of the capability line holds,
// its count included, so that both lists and the line's 30 cells of
// words fit in sanitize.MaxLineWidth, which logLine would cut at.
const capsLogPart = 230

// capsMoreW is the most cells ` and N more` takes: a frame of at most
// client.ReadLimit holds fewer than ReadLimit/4 names (each at least
// `"x",`).
var capsMoreW = len(" and  more") + len(strconv.Itoa(client.ReadLimit/4))

// capsListed is names joined by `, `: all of them when they fit in
// capsLogPart cells, otherwise as many as fit in capsLogPart-capsMoreW
// and ` and N more` for the rest (the M2.4e3 pr-ready code review): a
// long change is cut on purpose, with a count, never by the line's own
// cut.
func capsListed(names []string) string {
	var b strings.Builder
	w := 0 // b's width, kept as it grows: one pass over the names
	cut, cutW := -1, 0
	for k, n := range names {
		sep := ""
		if k > 0 {
			sep = ", "
		}
		nw := len(sep) + sanitize.StringWidth(n)
		if cut < 0 && k > 0 && w+nw > capsLogPart-capsMoreW {
			cut, cutW = k, b.Len()
		}
		if k > 0 && w+nw > capsLogPart {
			return b.String()[:cutW] + " and " + strconv.Itoa(len(names)-cut) + " more"
		}
		b.WriteString(sep + n)
		w += nw
	}
	return b.String()
}

// capsMinus is the names of a not in b, both sorted, in a's order.
func capsMinus(a, b []string) []string {
	var out []string
	for _, c := range a {
		if _, ok := slices.BinarySearch(b, c); !ok {
			out = append(out, c)
		}
	}
	return out
}

// logState logs a new connection state (B6, B7): `connecting`; `live`,
// or after a live connection that ended `live · reconnected after 5s`,
// counted from the Backoff that ended it (B12), after a changed
// capability set, if any (slice M2.4e3, B6); a Backoff's reason in
// the client's own words (StateChanged.Reason), then when the next try
// comes; `signed out:` and `disconnected:` with their reasons.
// AwaitServer, SigningIn and a re-list's Listing log nothing.
func (m *Shell) logState(i int, ev client.StateChanged) {
	s := &m.servers[i]
	now := m.clock()
	switch ev.State {
	case client.Connecting:
		m.logLine(i, "connecting", stPlain)
	case client.Live:
		if !s.conn.liveConn && s.hasStatusKnown {
			// N19: (B6) going live compares the latest server frame's
			// set; a server without `rooms` that sends its whole frame
			// after live logs it each connection (a known limit).
			m.logCaps(i, s.caps)
		}
		switch {
		case s.conn.liveConn:
			// Live again after a re-list: the connection went on.
		case s.conn.wasLive && !s.conn.dropAt.IsZero():
			m.logLine(i, "live"+m.glyphs().sep+"reconnected after "+m.afterWords(now.Sub(s.conn.dropAt)), stGood)
		default:
			m.logLine(i, "live", stPlain)
		}
	case client.Backoff:
		m.logLine(i, m.serverText(ev.Reason), stWarn)
		if ev.Delay <= 0 {
			m.logLine(i, "next try now", stFaint)
			break
		}
		at := now.Add(ev.Delay)
		clock := at.In(m.zone()).Format("15:04:05")
		if w := m.untilWords(at, now); strings.HasPrefix(w, "at ") {
			// Past ten minutes untilWords says the clock time itself.
			m.logLine(i, "next try at "+clock, stFaint)
		} else {
			m.logLine(i, "next try "+w+" ("+clock+")", stFaint)
		}
	case client.SignedOut:
		why := m.serverText(ev.Reason)
		if why == "" {
			why = signedOutWhy
		}
		m.logLine(i, "signed out: "+why, stWarn)
	case client.Closed:
		text := "disconnected"
		if why := m.serverText(ev.Reason); why != "" {
			text += ": " + why
		}
		m.logLine(i, text, stWarn)
	}
}

// shownAddr is s's address as the panel and its log show it: without its
// query, which may carry a secret (B4, B8), through sanitize.
func (s server) shownAddr() sanitize.Safe {
	return sanitize.Line(auth.Label(s.addr))
}
