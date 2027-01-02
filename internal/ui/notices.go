package ui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The server's notices without a room, and its errors without a request
// (docs/DESIGN.md §4.6, §8.13; slice M2.4e2, brief docs/briefs/M2.4e2.md):
// never put in a room, each is one entry of the server's log
// (serverlog.go). A notice also shows in the status bar for a minute
// (B6, statusbar.go).

// noteFor is how long a notice without a room stays in the status bar
// (B6).
const noteFor = time.Minute

// barNote is a server's latest notice without a room, for the status bar
// (B6): its text and when it came.
type barNote struct {
	text sanitize.Safe
	at   time.Time
}

// noteTickMsg wakes the shell when a notice's minute ends (B6).
type noteTickMsg struct{ at time.Time }

// noticesState counts server i's connections in this run, from 1 (B3).
func (m *Shell) noticesState(i int, ev client.StateChanged) {
	if ev.State == client.Connecting {
		m.servers[i].conns++
	}
}

// noticesMessage logs a message of server i that may be a notice
// without a room. The RoomList that adds a room learned from the message
// comes before it, so that room counts as a room of the sidebar.
func (m *Shell) noticesMessage(i int, ev client.MessageApplied) {
	linked := ev.Change == client.ChangeNotice && m.linkAnswer(i, ev.Message)
	switch {
	case linked && !m.inSidebar(i, ev.Message.RoomID):
		// N145 (slice M3.1b4, B7): a linked notice with no room of the
		// sidebar is not an entry of its own, only under its command's
		// line; it still shows in the status bar.
		m.barNotice(i, logNoticeText(ev.Message))
	case ev.Change == client.ChangeNotice && !m.inSidebar(i, ev.Message.RoomID):
		// N89: without a room of the sidebar, the log's (B1).
		m.roomlessNotice(i, ev.Message)
	case ev.Change == client.ChangeNew && fromServer(ev.Message) && !m.inSidebar(i, ev.Message.RoomID):
		// N22: (B4) a logged ~server message whose room is not in the
		// sidebar is in the store (the session applied it); its first
		// install is logged and shown in the status bar, and an edit,
		// move or delete of it logs nothing.
		m.logNotice(i, ev.Message, 0, true)
	}
}

// inSidebar reports whether room is a room of server i's sidebar: a
// valid id of a room it lists or learned (N89, B1).
func (m *Shell) inSidebar(i int, room string) bool {
	return room != "" && proto.ValidOpaqueID(room) && m.viewRoom(roomRef{i, room}) != nil
}

// fromServer reports whether msg is from ~server (N22).
func fromServer(msg proto.Message) bool {
	return msg.From != nil && msg.From.UserID == "~server"
}

// roomlessNotice logs a transient notice of server i without a room of
// the sidebar (N89, B1), and shows it in the status bar. One that comes
// before the connection signed in is a welcome (B3): it removes the
// welcomes of the server's earlier connections from the log, and goes to
// the status bar only on the server's first connection in this run. A
// notice with nothing to show (noticeEmpty) is dropped.
func (m *Shell) roomlessNotice(i int, msg proto.Message) {
	if noticeEmpty(msg) {
		return
	}
	if !m.preAuth[i] {
		m.logNotice(i, msg, 0, true)
		return
	}
	s := &m.servers[i]
	conn := max(s.conns, 1)
	s.log.dropWelcomes(conn)
	s.heardOn()
	// A later connection's welcome is logged only (B3): a guest's new
	// identity on each reconnect, a new session after a sign-out.
	m.logNotice(i, msg, conn, conn == s.answered)
}

// heardOn notes that the server answered on its current connection: the
// first such connection is the one whose welcome goes to the status bar
// (B3). N134: a dial that failed before the server answered doesn't use
// up that place (the user, 2026-12-13).
func (s *server) heardOn() {
	if s.answered == 0 {
		s.answered = max(s.conns, 1)
	}
}

// logNotice adds notice msg to server i's log, as a welcome of connection
// welcome when that is not 0, and with bar puts it in the status bar's
// notice slot for a minute (B6), in place of the one there. A notice with
// nothing to show (noticeEmpty) adds no entry and leaves the slot as it is.
func (m *Shell) logNotice(i int, msg proto.Message, welcome int, bar bool) {
	if noticeEmpty(msg) {
		return
	}
	s := &m.servers[i]
	text := logNoticeText(msg)
	s.log.add(logEntry{at: m.clock(), text: text, st: stNoticeText, welcome: welcome})
	if bar {
		m.barNotice(i, text)
	}
}

// barNotice puts text in server i's status-bar notice slot.
func (m *Shell) barNotice(i int, text sanitize.Safe) {
	if !m.panelShows(i) {
		// N133: one that comes while its server's panel is open is seen
		// there, at the log's end (the user, 2026-12-13).
		m.servers[i].latest = &barNote{text: text, at: m.clock()}
	}
}

// linkAnswer links notice msg of server i to the command it answers
// (N145, slice M3.1b4, B5): a `~private` notice that comes while a command
// is written on the connection with no result yet (its outbox entry is
// Sending), and whose room_id is the command's, or both have none. Its
// lines go to the command's note (B6, B8), which the entry takes when the
// command ends. It reports whether msg was linked. A notice that comes
// while the command is queued, after its result, or while the room's
// written entry is a post is not linked, nor is any notice of a room in
// roomHeld, or a roomless one under roomlessHeld; at most one entry per room (or
// with no room) is written at a time (DESIGN §5.4, "Order"), so there is
// at most one candidate once name writes and top-level creates, each in a
// queue of its own, are skipped.
func (m *Shell) linkAnswer(i int, msg proto.Message) bool {
	if msg.From == nil || msg.From.UserID != "~private" || noticeEmpty(msg) {
		return false
	}
	s := &m.servers[i]
	if msg.RoomID == "" && s.roomlessHeld {
		// N145: a roomless command dropped at its stall may still be
		// answered: the notice may be its, not the next command's.
		return false
	}
	if _, held := s.roomHeld[msg.RoomID]; held {
		// N145: the same for a room where d or e ended a command: nothing
		// tells its late answer from the next command's.
		return false
	}
	for _, e := range s.outbox {
		if e.State != client.Sending || isNickEntry(e) || isCreateEntry(e) && e.Room == "" || entryRoom(e) != msg.RoomID {
			// A name write has its own queue (client.nameQueue), and a
			// top-level create too (client.createQueue, M3.2a2): it is
			// no room's written entry, and no command's.
			continue
		}
		if !isCommandEntry(e) {
			return false // a post is the room's written entry
		}
		n, ok := s.cmds[e.Key]
		if !ok {
			return false
		}
		n.answer.add(msg)
		n.answer.unshown = n.answer.unshown || !m.inSidebar(i, msg.RoomID)
		s.cmds[e.Key] = n
		return true
	}
	return false
}

// barNote is the notice the status bar shows (B6, B7): the current
// server's within its minute, in the input, selection and ROOMS modes
// with no menu open; nil otherwise, and while a status-bar result
// (Shell.notice), the test's countdown or result (M4.5b, B4) or the held
// hint covers it. The minute runs on under
// what covers it.
func (m *Shell) barNote(top mode) *barNote {
	s := m.current()
	if s == nil || s.latest == nil || m.clock().Sub(s.latest.at) >= noteFor || m.notice != nil || m.test.state != testNone || m.menuOpen() {
		return nil
	}
	switch top {
	case modeInput, modeSelection, modeRooms:
	default:
		return nil
	}
	if m.heldHint(top) {
		return nil
	}
	return s.latest
}

// clearNote takes server i's notice out of the status bar: its panel was
// opened (B6).
func (m *Shell) clearNote(i int) {
	if i >= 0 && i < len(m.servers) {
		m.servers[i].latest = nil
	}
}

// noteTick wakes the shell when the current server's notice's minute
// ends, so that the status bar redraws without it (B6).
func (m *Shell) noteTick() tea.Cmd {
	s := m.current()
	if !m.ticking || s == nil || s.latest == nil {
		return nil
	}
	end := s.latest.at.Add(noteFor)
	if !end.After(m.clock()) || m.noteDue.Equal(end) {
		return nil
	}
	m.noteDue = end
	return tea.Tick(end.Sub(m.clock()), func(time.Time) tea.Msg { return noteTickMsg{end} })
}

// logNoticeText is a notice's log entry and status-bar text (B2):
// `<sender>: <text>`, the sender ID through sanitize.Ident and the text
// through sanitize.Line, so that line breaks become spaces and markdown
// shows its source; without a sender the text alone; without text the
// embeds' labels, each in brackets.
func logNoticeText(msg proto.Message) sanitize.Safe {
	text, _ := bodyText(msg.Body)
	t := sanitize.Line(text).String()
	if strings.TrimSpace(t) == "" {
		var labels []string
		for _, l := range embedLabels(msg.Body) {
			labels = append(labels, "["+l.String()+"]")
		}
		t = strings.Join(labels, " ")
	}
	if msg.From != nil {
		if from := sanitize.Ident(msg.From.UserID).String(); from != "" {
			t = from + ": " + t
		}
	}
	return sanitize.Line(t)
}

// noticeEmpty reports whether notice msg has nothing to show (B2): no
// visible text and no embed label, whatever its sender.
func noticeEmpty(msg proto.Message) bool {
	text, _ := bodyText(msg.Body)
	return strings.TrimSpace(sanitize.Line(text).String()) == "" && len(embedLabels(msg.Body)) == 0
}

// serverErrText is the log entry and the reason of a server error that
// replies to no request (N93, B5): the prefix is ours, so the server's
// text never reads as one of the client's notices (docs/DESIGN.md §9.2).
func serverErrText(text string) string {
	return "server error: " + sanitize.Line(text).String()
}

// panelShows reports whether the server panel is open on server i, under
// whatever is over it (N133).
func (m *Shell) panelShows(i int) bool {
	return slices.Contains(m.stack, modeServer) && m.panelSrv == i
}
