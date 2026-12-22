package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The server's commands in the `/` popup (slice M3.1c4,
// docs/briefs/M3.1c4.md; ext:command_list, protocol/extensions/
// ext_command_list.md; DESIGN §8.8): each server keeps the list it was
// asked for, the user_id it was given for and its state. The rows are
// built once, when the answer comes: B1's names left out, B2's checks,
// hint and description through sanitize, at most compServerMax kept.

const (
	compServerMax = 200  // the most server commands kept (B2), listed after the local rows
	compTextMax   = 200  // a hint or description is cut to this many cells (B2)
	compTextRaw   = 4096 // the bytes of a hint or description sanitize looks at
)

// cmdAsk is where a server's command list stands since the server last
// went Live, on a new connection or after a relist, or since the list was
// dropped, if later (B3, B6, B8).
type cmdAsk uint8

const (
	askIdle    cmdAsk = iota // may be asked: not asked since the last Live, or the list was dropped since (B8)
	askWaiting               // asked, no answer yet
	askDone                  // answered, or failed (B6): not asked again until the next Live or a drop (B8)
)

// cmdList is what a server keeps of its command list. rows are the built
// rows, and over the names of the entries past the 200, `/` and the name,
// sorted, for the edge's `+`; have says rows is the server's answer (an
// empty list included) for user; seq is the number of the request that
// waits.
type cmdList struct {
	ask  cmdAsk
	seq  uint64
	have bool
	user string
	rows []compRow
	over []string
}

// more reports whether an entry left out past the 200 starts with prefix
// (B2): the edge's `+`, as c2's "more matched". A binary search, so the
// work per draw is bounded by the count of entries.
func (c *cmdList) more(prefix string) bool {
	i, _ := slices.BinarySearch(c.over, prefix)
	return i < len(c.over) && strings.HasPrefix(c.over[i], prefix)
}

// asking reports whether the popup shows the `asking` row: a request
// waits and no kept list is shown (B4, B7).
func (c *cmdList) asking() bool { return c.ask == askWaiting && !c.have }

// drop forgets the list and any answer still to come (B8).
func (c *cmdList) drop() { *c = cmdList{} }

// idle ends the wait for an answer off Live (B6, B7), on a connection that
// ended or a relist: after the next Live it may be asked for again; the
// kept list stays.
func (c *cmdList) idle() { c.ask = askIdle }

// idleCommandList and dropCommandList end server i's wait for its command
// list, the second forgetting the list too.
func (m *Shell) idleCommandList(i int) { m.servers[i].cl.idle() }

func (m *Shell) dropCommandList(i int) { m.servers[i].cl.drop() }

// signedIn follows a sign-in as id after previous (B7, B8): another
// user_id than the list was given for, or than the connection before's,
// drops it, which includes a guest without a token.
func (c *cmdList) signedIn(id, previous string) {
	if previous != "" && previous != id || c.have && c.user != id {
		c.drop()
	}
}

// serverFrame follows a server frame (B8): one that lists no
// ext:command_list or no command drops the list. A frame with
// ext:command_list and without command breaks the extension's rule: it is
// never asked (askable; N149).
func (c *cmdList) serverFrame(caps bool) {
	if !caps {
		c.drop()
	}
}

// askable reports whether server s may be asked now (B3): live, signed
// in, its latest server frame lists both capabilities, and no ask since
// the last Live or drop.
func (s *server) askable() bool {
	return s.cl.ask == askIdle && gateOf(s, true, gaCommandList) == vAllow && s.acct.known && s.hasCmdList
}

// askCommands asks the current room's server for its commands, when a `/`
// word is typed or opened with Tab (B3), if it may be asked now (askable).
func (m *Shell) askCommands() {
	if len(m.servers) == 0 {
		return
	}
	i := m.currentIndex()
	s := &m.servers[i]
	if !s.askable() {
		return
	}
	var n uint64
	var ok bool
	switch {
	case m.askCmds != nil:
		n, ok = m.askCmds(i)
	case s.session != nil:
		n, ok = s.session.AskCommands()
	}
	if ok {
		s.cl.ask, s.cl.seq = askWaiting, n
	}
}

// waiting reports whether ev answers the request server i waits for.
func (s *server) waiting(ev client.CommandList) bool {
	return s.cl.ask == askWaiting && s.cl.seq == ev.Seq
}

// commandList applies the answer of a request to s (B5, B6, B7); a
// failure leaves a kept list, which the answer replaces.
func (s *server) commandList(ev client.CommandList, mark string) {
	if !s.waiting(ev) {
		return
	}
	switch {
	case ev.NotSent != client.Sent:
		s.cl.ask = askIdle // nothing was asked: the next `/` may
	case ev.NoAnswer || ev.Err != nil || ev.Bad:
		s.cl.ask = askDone
	default:
		s.cl.rows, s.cl.over = buildCommandRows(ev.Commands, mark)
		s.cl.have, s.cl.user, s.cl.ask = true, s.acct.id, askDone
	}
}

// commandListFailed says why ev is a failure, for the server's log (B6),
// or "" when it is not one (or is not the answer waited for).
func (s *server) commandListFailed(ev client.CommandList) string {
	if !s.waiting(ev) || ev.NotSent != client.Sent {
		return ""
	}
	var why string
	switch {
	case ev.NoAnswer:
		why = "no reply in 30 s"
	case ev.Err != nil:
		why = strconv.FormatInt(ev.Err.Code, 10)
	case ev.Bad:
		why = "bad result"
	default:
		return ""
	}
	return "command list failed (" + why + "): apron-tui's commands only until the next connection"
}

// hiddenCommand reports whether a server command of this name is not
// listed (B1): it starts with `set return`, its first word is kept back
// until M4 (keptBack), or it is one apron-tui always runs itself: a
// binding's command (commandRow) that localRow never sends on.
func hiddenCommand(name string) bool {
	first, _, _ := strings.Cut(name, " ")
	switch first = "/" + first; {
	case first == "/set":
		return name == "set return" || strings.HasPrefix(name, "set return ")
	case keptBack(first):
		return true
	case slices.Contains(localMaySend, first):
		return false
	}
	return commandRow(first) != nil
}

// buildCommandRows makes the rows of an answer (B1, B2): the names that
// pass client's shape rules, less B1's and a local row's (listed once, as
// the local row), at most compServerMax, in the server's order, a name
// sanitize would change marked with mark; over is the `/` names of the
// entries past the 200, sorted. The work is bounded by the frame.
func buildCommandRows(cmds []client.ServerCommand, mark string) (rows []compRow, over []string) {
	local := map[string]bool{}
	for _, r := range compCommands() {
		local[strings.TrimPrefix(r.name, "/")] = true
	}
	for _, c := range cmds {
		if hiddenCommand(c.Name) || local[c.Name] {
			continue
		}
		if len(rows) == compServerMax {
			over = append(over, "/"+c.Name)
			continue
		}
		r := compRow{name: "/" + c.Name, desc: shortText(c.Description), hint: shortText(c.Hint)}
		if !sanitize.IdentUnchanged(c.Name) {
			// B2: a name sanitize would change is marked and inserts
			// nothing; its label is the name as sanitize leaves it.
			r.bad, r.label = true, mark+"/"+sanitize.Ident(c.Name).String()
		}
		rows = append(rows, r)
	}
	slices.Sort(over)
	return rows, over
}

// shortText makes a hint or description draw-safe, once: through
// sanitize.Line (a line break becomes a space), cut to compTextMax cells.
// Only the first compTextRaw bytes are looked at.
func shortText(s string) string {
	if len(s) > compTextRaw {
		n := compTextRaw
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	t := sanitize.Line(s)
	return sanitize.Fit(t, min(t.Width(), compTextMax)).String() // cut, never padded
}
