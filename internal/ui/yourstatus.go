package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Your status (docs/DESIGN.md §8.4, §8.14; slice M2.2h5, the M2.2h5
// mockup's agreed options). It is the server's, kept with your account and
// shown to others (§4.5.1), so it is set on the server's heading in the
// sidebar, one server at a time: the heading is a cursor stop (decision
// 2A), and s there opens a numbered menu of what that server takes, each
// choice with what others see (decision 4A). The heading shows the status
// after the host (decision 3A). Only the you that comes back changes the
// screen (decision 5A, §4.5.2): a server that keeps another value is shown
// as it is. Preferences lists it read-only, and dnd joins h3's paused in
// the status bar (decision 6A).

// statusOrder is the menu's order of the chosen statuses (§4.5.1).
var statusOrder = []string{client.StatusOnline, client.StatusDND, client.StatusInvisible, client.StatusNone}

// statusName is how the screen names chosen status v: the web client's
// names, and an unknown value as it is (§4.5.2), through sanitize.
func statusName(v string) string {
	switch v {
	case client.StatusOnline:
		return "Online"
	case client.StatusDND:
		return "Do not disturb"
	case client.StatusInvisible:
		return "Invisible"
	case client.StatusNone:
		return "None"
	}
	// As a name is (the security review): no zero-width or format
	// characters either.
	return "unknown: " + sanitize.Ident(v).String()
}

// statusOthers is what others see with chosen status v (decision 4A):
// the shown status of §4.5.1's table.
func statusOthers(v string) string {
	switch v {
	case client.StatusOnline:
		return "others see online, or idle"
	case client.StatusDND:
		return "others see dnd; nothing rings"
	case client.StatusInvisible:
		return "others see offline"
	}
	return "others see no status"
}

// statusDoes is the Preferences row's line on chosen status v; "" for
// an unknown value.
func statusDoes(v string) string {
	switch v {
	case client.StatusOnline:
		return "Others see online, or idle while you are away."
	case client.StatusDND:
		return "Others see dnd. Nothing rings, and nothing shows on the tab."
	case client.StatusInvisible:
		return "Others see you as offline. Notifications ring as usual."
	case client.StatusNone:
		return "Others see no status: you opted out."
	}
	return ""
}

// takes reports whether server s takes chosen status v (§4.5.1).
func (s *server) takes(v string) bool {
	return client.Takes(&proto.Server{Status: s.statusList}, v)
}

// statusLabel is what server s's heading says of your status (decision
// 3A): nothing for Online, the default, or without a known status;
// "no status" for None; the value, dim while the server is not live.
func (s *server) statusLabel(g glyphs) (sanitize.Safe, style, bool) {
	switch {
	case !s.mutes():
		return sanitize.Safe{}, stPlain, false
	case s.askingStatus:
		return sanitize.Line("asking" + g.ell), stFaint, true
	case !s.statusKnown || s.status == client.StatusOnline:
		return sanitize.Safe{}, stPlain, false
	case s.status == client.StatusNone:
		return sanitize.Line("no status"), stFaint, true
	}
	st := stWarn
	if !s.live {
		st = stFaint
	}
	switch s.status {
	case client.StatusDND, client.StatusInvisible:
		return sanitize.Line(s.status), st, true
	}
	return sanitize.Line(statusName(s.status)), st, true
}

// withStatus is a heading row of w cells that shows text (the host, or
// an untitled server's name) and then your status: text is cut first.
func (m *Shell) withStatus(s *server, text func(cells int) sanitize.Safe, st style, w int) line {
	g := m.glyphs()
	lbl, lst, ok := s.statusLabel(g)
	if !ok {
		return line{sp(text(w), st)}
	}
	tail := line{glyph(g.sep, stFaint), sp(lbl, lst)}
	room := w - tail.width()
	if room < 1 {
		return line{sp(sanitize.Fit(lbl, w), lst)}
	}
	return line{sp(text(room), st)}.cat(tail)
}

// headRow is server i's name row in w cells: with the sidebar cursor on
// the heading, ▶ (ASCII *) before it and the cursor's tint (decision 2A).
func (m *Shell) headRow(i, w int) line {
	g := m.glyphs()
	s := &m.servers[i]
	on := m.cursorOnHead(i)
	var pre line
	if on {
		pre = line{glyph(g.mark, stMark)}
	}
	room := max(w-pre.width(), 1)
	var l line
	if s.titled() {
		l = pre.cat(line{sp(s.nameIn(room), stBold)})
	} else {
		// No host row: the status follows the name, which is the host.
		l = pre.cat(m.withStatus(s, s.nameIn, stBold, room))
	}
	l = l.fit(w)
	if on {
		if tint := m.tint(); tint != nil {
			for j := range l {
				l[j].bg = tint
			}
		}
	}
	return l
}

// hostRow is a titled server's host row in w cells, with your status.
func (m *Shell) hostRow(s *server, w int) line {
	return m.withStatus(s, func(cells int) sanitize.Safe { return cutLeft(s.host(), cells) }, stFaint, w)
}

// cursorOnHead reports whether the sidebar cursor is on server i's
// heading.
func (m *Shell) cursorOnHead(i int) bool {
	return m.inRooms() && m.cursorHead && m.cursor.srv == i
}

// cursorOn reports whether the sidebar cursor is on room ref.
func (m *Shell) cursorOn(ref roomRef) bool {
	return m.inRooms() && !m.cursorHead && m.cursor == ref
}

// openStatus opens the status menu of the server under the sidebar
// cursor (s on its heading).
func (m *Shell) openStatus() tea.Cmd {
	if !m.cursorHead {
		return m.say("s: on the server's heading", stFaint)
	}
	i := m.cursor.srv
	s := &m.servers[i]
	name := s.name().String()
	switch {
	case s.hasStatusKnown && !s.mutes():
		return m.sayErr(name + " has no status.")
	case !s.live || (s.session == nil && m.setStatus == nil):
		return m.sayErr(name + " is not connected: nothing sent.")
	case !s.mutes():
		return m.sayErr(name + " has no status.")
	case s.askingStatus:
		return m.say(name+": asking"+m.glyphs().ell, stFaint)
	}
	var items []menuItem
	sel := 0
	for _, v := range statusOrder {
		if !s.takes(v) {
			continue
		}
		on := s.statusKnown && s.status == v
		if on {
			sel = len(items)
		}
		items = append(items, menuItem{label: statusName(v), hint: statusOthers(v), status: v, on: on})
	}
	sub := name
	if !s.takes(client.StatusDND) && !s.takes(client.StatusInvisible) {
		sub += ": Online and None only"
	}
	m.menu = &muteMenu{status: true, ref: roomRef{srv: i}, title: line{glyph("Your status", stBold)},
		sub: []line{{sp(sanitize.Line(sub), stFaint)}}, items: items, sel: sel, marks: true}
	return nil
}

// chooseStatus sends menu item it of server i's status menu.
func (m *Shell) chooseStatus(i int, it menuItem) tea.Cmd {
	s := &m.servers[i]
	name := s.name().String()
	if s.statusKnown && s.status == it.status {
		// As it is now: another client may have changed it while the menu
		// was open (found by the code review).
		return m.say(name+": already "+statusName(it.status)+"; nothing sent.", stFaint)
	}
	ok := false
	switch {
	case m.setStatus != nil:
		ok = m.setStatus(i, it.status)
	case s.session != nil:
		ok = s.session.SetStatus(it.status)
	}
	if !ok {
		return m.sayErr(name + " is busy: nothing sent.")
	}
	s.askingStatus = true
	cmd := m.say("setting your status on "+name+m.glyphs().ell, stFaint)
	m.notice.asksStatus = []int{i}
	return cmd
}

// statusResult shows how a status request of server i ended (the M2.2h5
// mockup's smaller choices): what came back, or that nothing changed.
func (m *Shell) statusResult(i int, ev client.StatusResult) tea.Cmd {
	s := &m.servers[i]
	s.askingStatus = false
	name := s.name().String()
	switch {
	case ev.NotSent == client.NotLive:
		return m.sayErr(name + " is not connected: nothing sent.")
	case ev.NotSent == client.NoMutes:
		return m.sayErr(name + " has no status.")
	case ev.NotSent == client.NotTaken:
		return m.sayErr(name + " does not take " + statusName(ev.Asked) + ": nothing sent.")
	case ev.NotSent != client.Sent:
		return m.sayErr(name + ": the request could not be sent. Nothing changed.")
	case ev.Lost:
		return m.sayErr(name + ": the connection ended before it answered. Your status comes back when it reconnects.")
	case ev.NoAnswer:
		// A you that comes later still changes the screen.
		return m.sayErr(name + ": no answer in 30 s.")
	case ev.Err != nil:
		return m.sayErr(name + ": " + errText(ev.Err, ev.RetryAfter) + ". Nothing changed.")
	case !ev.Echoed:
		// Decision 5A: only a you with a status changes the screen; the
		// request's asking notice goes, and only it.
		if n := m.notice; n != nil && slices.Contains(n.asksStatus, i) {
			m.notice = nil
		}
		return nil
	case ev.Got != ev.Asked:
		return m.sayErr(name + ": your status is " + statusName(ev.Got) + "; it did not keep " + statusName(ev.Asked) + ".")
	}
	return m.say(name+": your status is "+statusName(ev.Got)+".", stPlain)
}

// errText is a server error as a notice says it: its message through
// sanitize, else its name or code, and a retry_after's wait.
func errText(e *proto.Error, wait time.Duration) string {
	msg := strings.TrimRight(sanitize.Line(e.Message).String(), ".")
	if msg == "" {
		msg = e.Name()
	}
	if msg == "" {
		msg = "error " + strconv.FormatInt(e.Code, 10)
	}
	if wait > 0 {
		msg += "; try again in " + waitText(wait)
	}
	return msg
}

// dndText is the status bar's dnd (decision 6A): with every server that
// has status on dnd, "dnd"; with some, how many; "" with none.
func (m *Shell) dndText() string {
	var with, dnd int
	for i := range m.servers {
		s := &m.servers[i]
		if !s.mutes() {
			continue
		}
		with++
		if s.statusKnown && s.status == client.StatusDND {
			dnd++
		}
	}
	switch {
	case dnd == 0:
		return ""
	case dnd < with:
		return "dnd (" + strconv.Itoa(dnd) + " of " + strconv.Itoa(with) + ")"
	}
	return "dnd"
}

// quietText is the status bar's silences: dnd, then paused.
func (m *Shell) quietText() string {
	var parts []string
	for _, t := range []string{m.dndText(), m.pausedText()} {
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, m.glyphs().sep)
}
