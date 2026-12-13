package ui

import (
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The server's notices without a room, and its errors without a request
// (docs/DESIGN.md §4.6, §8.13; slice M2.4e2, brief docs/briefs/M2.4e2.md):
// never put in a room, each is one entry of the server's log
// (serverlog.go).

// noticeEvent applies what the log says of a session event of server i
// that may carry a notice without a room. It runs after the rooms have
// taken the event (roomEvent), so that a room learned from a message
// counts as a room of the sidebar.
func (m *Shell) noticeEvent(i int, ev client.Event) {
	s := &m.servers[i]
	switch ev := ev.(type) {
	case client.StateChanged:
		if ev.State == client.Connecting {
			// B3: the server's connections in this run, counted from 1.
			s.conns++
		}
	case client.MessageApplied:
		switch {
		case ev.Change == client.ChangeNotice && !m.inSidebar(i, ev.Message.RoomID):
			// N89: without a room of the sidebar, the log's (B1).
			m.roomlessNotice(i, ev.Message)
		case ev.Change == client.ChangeNew && fromServer(ev.Message) && !m.inSidebar(i, ev.Message.RoomID):
			// N22: (B4) a logged ~server message whose room is not in the
			// sidebar is in the store (the session applied it); its first
			// install is logged, and an edit, move or delete of it logs
			// nothing.
			m.logNotice(i, ev.Message, 0)
		}
	}
}

// inSidebar reports whether room is a room of server i's sidebar: a
// valid id of a room it lists or learned (N89, B1).
func (m *Shell) inSidebar(i int, room string) bool {
	return room != "" && proto.ValidOpaqueID(room) && m.roomOf(roomRef{i, room}) != nil
}

// fromServer reports whether msg is from ~server (N22).
func fromServer(msg proto.Message) bool {
	return msg.From != nil && msg.From.UserID == "~server"
}

// roomlessNotice logs a transient notice of server i without a room of
// the sidebar (N89, B1). One that comes before the connection signed in
// is a welcome (B3): it removes the welcomes of the server's earlier
// connections from the log.
func (m *Shell) roomlessNotice(i int, msg proto.Message) {
	if !m.preAuth[i] {
		m.logNotice(i, msg, 0)
		return
	}
	conn := max(m.servers[i].conns, 1)
	m.servers[i].log.dropWelcomes(conn)
	m.logNotice(i, msg, conn)
}

// logNotice adds notice msg to server i's log, as a welcome of connection
// welcome when that is not 0.
func (m *Shell) logNotice(i int, msg proto.Message, welcome int) {
	m.servers[i].log.add(logEntry{at: m.clock(), text: logNoticeText(msg), st: stNoticeText, welcome: welcome})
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

// serverErrText is the log entry and the reason of a server error that
// replies to no request (N93, B5): the prefix is ours, so the server's
// text never reads as one of the client's notices (docs/DESIGN.md §9.2).
func serverErrText(text string) string {
	return "server error: " + sanitize.Line(text).String()
}
