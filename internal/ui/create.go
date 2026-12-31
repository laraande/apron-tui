package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /create and /create-private (slice M3.2a2, docs/briefs/M3.2a2.md,
// docs/DESIGN.md §8.15 and §8.7; spec 4.2.4): a top-level room made on
// the server in view, through the outbox as a join is (client.Session.
// CreateRoom). The new room opens through d4's follow (joinfollow.go), as a
// /join's does; its room_id is known at the create's result (B4). A
// /create-private whose room comes back without private: true is not
// opened and is warned about (B6, N124).

// isRoomSetEntry reports an entry that is a create or change of a room.
func isRoomSetEntry(e client.OutboxEntry) bool { return e.Method == proto.MethodRoomSet }

// isCreateEntry reports an entry that is a create of a room (M3.2a2, B10).
func isCreateEntry(e client.OutboxEntry) bool { return isRoomSetEntry(e) && e.Create }

// isMemberEntry reports an add or remove of someone (M3.2a2, B10): a
// room_join or room_leave with a user_id, no join or leave of yours.
func isMemberEntry(e client.OutboxEntry) bool {
	return (e.Method == proto.MethodRoomJoin || e.Method == proto.MethodRoomLeave) && e.User != ""
}

// pubCheck is the private-room check of a /create-private, or of a /thread
// asked for as private (M3.7a1, B8) (B6; N124): once
// the create's result came, the room's row must have private: true.
type pubCheck struct {
	srv  int
	room string
	key  uint64
	name sanitize.Safe // as the texts show it: `#x` as typed, or a thread's full name
	link *replyDraft   // a `t` thread's link, parked once the row is private (M3.7a4, B5)
}

// createTitle is the title /create and /create-private take (B1): the rest
// of the line after word, spaces at either end dropped and one leading #
// dropped (as joinName), then through sanitize.Outgoing; "" for none.
func createTitle(text, word string) string {
	rest := strings.TrimSpace(sanitize.Outgoing(strings.TrimPrefix(strings.TrimSpace(text), word)))
	return strings.TrimSpace(strings.TrimPrefix(rest, "#"))
}

func (m *Shell) createLine(text string, f []string) tea.Cmd { return m.createCmd(text, f, false) }

func (m *Shell) createPrivateLine(text string, f []string) tea.Cmd {
	return m.createCmd(text, f, true)
}

// createCmd is /create or /create-private (B1, B2), through the gates in
// order.
func (m *Shell) createCmd(text string, f []string, private bool) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	title := createTitle(text, word)
	if title == "" {
		return m.say(word+" <title>", stWarn)
	}
	if !ok {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.refused(s, gaCreate) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	n := client.NewRoom{Private: private, RoomFields: client.RoomFields{Title: &title}}
	cmd, _ := m.queueCreate(i, n, cmdNote{room: typedName(title), create: true, private: private}, text)
	return cmd
}

// queueCreate puts the create n of server i into the outbox, and says
// whether it did, for /create,
// /create-private and /thread: note is its note, whose room is the name its
// texts say, and text the line.
func (m *Shell) queueCreate(i int, n client.NewRoom, note cmdNote, text string) (tea.Cmd, bool) {
	s := &m.servers[i]
	// The follow starts at Enter (B4), as /join's: a refusal below leaves
	// it to joinSettle, which drops it, and the one before ends.
	f := m.startJoinFollow(i)
	var key uint64
	var err error
	// M3.10k2: a thread of a room open to read joins it first.
	parent := roomRef{i, n.Parent}
	joins := n.Parent != "" && m.peeking(parent)
	switch {
	case joins && m.createJoin != nil:
		key, err = m.createJoin(i, n)
	case joins && s.session != nil:
		key, err = s.session.CreateRoomJoining(n)
	case m.createRoom != nil:
		key, err = m.createRoom(i, n)
	default:
		key, err = s.session.CreateRoom(n)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error()), false
	}
	if joins {
		m.noteJoinName(i, n.Parent)
		m.noteAgreed(i, key, n.Parent)
	}
	note.unsaved = !m.joinAccepted(joinWait{ref: m.cur, text: text})
	f.create, f.key, f.keyed, f.name = true, key, true, note.room.String()
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	s.cmds[key] = note
	cmd := m.say("creating "+note.room.String()+m.glyphs().ell, stPlain)
	note.bar, f.bar = m.notice, m.notice
	s.cmds[key] = note
	return cmd, true
}

// roomSetDone applies the end of the create or change d of server i (B5,
// B7 to B9); a change's are in rename.go (slice M3.2a3).
func (m *Shell) roomSetDone(i int, d client.RoomSetDone) tea.Cmd {
	s := &m.servers[i]
	note := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	if !d.Create {
		return m.changeDone(i, d, note)
	}
	name := m.leaveName(i, d.Room, note)
	f := m.jf
	mine := f != nil && f.create && f.keyed && f.srv == i && f.key == d.Key
	if d.Err != nil {
		if mine {
			m.jf = nil
		}
		// A thread whose parent's join got no reply has no code.
		refused := d.Err.Code != 0 || d.JoinRoom != "" && d.JoinNoReply
		var reason string
		if d.JoinRoom != "" {
			// M3.10k2, B10.
			why := d.Err
			if d.JoinNoReply {
				why = nil
			}
			reason = "could not join " + m.joinedName(i, d.JoinRoom).String() + ": " + m.joinWhy(why)
			if why != nil && why.Code == proto.CodeRetryAfter {
				reason = "could not join " + m.joinedName(i, d.JoinRoom).String() + ": " + rateLimitedWords
			}
		}
		if refused {
			m.endWaiting(note)
			if reason == "" {
				reason = strings.TrimPrefix(m.createErrText(i, name, note, d.Err), "could not create "+name+": ")
				if d.Err.Code != proto.CodeUnsupported {
					reason = m.serverSaid(i, d.Err)
				}
			}
			m.refuse("not created: "+name, "", reason)
			return nil
		}
		if reason != "" {
			return m.say("could not create "+name+": "+reason, stWarn)
		}
		return m.say(m.createErrText(i, name, note, d.Err), stWarn)
	}
	switch {
	case d.Room == "":
	case note.private:
		m.createChecks = append(m.createChecks, pubCheck{i, d.Room, d.Key, note.room, note.link})
	default:
		m.parkLink(roomRef{i, d.Room}, note.link) // M3.7a4, B2: whether or not it opens
	}
	if mine && d.Room != "" {
		f.room, f.replied = d.Room, true
		f.endBar(m)
		return nil // its room opens, or waits for its row (B4)
	}
	if mine {
		m.jf = nil // no valid room_id: nothing opens (B5)
	}
	if g := m.jf; g != nil && g.bar != nil && m.notice == g.bar {
		// A newer line's waiting text (`joining #lab…`, `creating
		// #ops…`) stays on the bar (B5): its follow replaced this one,
		// however the line was entered (typed, pasted, recalled, or the
		// switcher's Enter).
		return nil
	}
	return m.say("created "+name, stFaint)
}

// createErrText is the words of a create that ended in error err (B5, B7
// to B9; a /thread's unsupported texts, M3.7a1, B7).
func (m *Shell) createErrText(i int, name string, note cmdNote, err *proto.Error) string {
	srv := m.servers[i].name().String()
	switch {
	case err.Code == 0 && err.Message == client.ErrNoRooms:
		// B7: the client's own error; a server's always has a code.
		return "could not create " + name + ": " + srv + " has no rooms"
	case err.Code == proto.CodeUnsupported && note.thread && note.private:
		// The server does have private rooms, so not /create-private's.
		return srv + " cannot create a private thread here: nothing created"
	case err.Code == proto.CodeUnsupported && note.thread:
		return srv + " cannot create threads: nothing created"
	case err.Code == proto.CodeUnsupported && note.private:
		return srv + " has no private rooms: nothing created"
	case err.Code == proto.CodeUnsupported:
		return srv + " cannot create rooms: nothing created"
	}
	return "could not create " + name + ": " + m.errWords(err)
}

// checkCreated runs the private-room checks whose row is there (B6): a
// room without private: true is not opened and is warned about, whether or
// not the follow still lasts. A room with it is left to the follow. The
// warning says to open the room first: /leave acts on the room in view.
func (m *Shell) checkCreated() tea.Cmd {
	var cmds []tea.Cmd
	for k := 0; k < len(m.createChecks); {
		c := m.createChecks[k]
		r := m.roomOf(roomRef{c.srv, c.room})
		if r == nil || m.index(roomRef{c.srv, c.room}) < 0 {
			k++
			continue
		}
		m.createChecks = slices.Delete(m.createChecks, k, k+1)
		if r.private {
			m.parkLink(roomRef{c.srv, c.room}, c.link) // M3.7a4, B5
			continue
		}
		if f := m.jf; f != nil && f.create && f.keyed && f.srv == c.srv && f.key == c.key {
			m.jf = nil // not opened
			f.endBar(m)
		}
		cmds = append(cmds, m.say(c.name.String()+" was created public on "+m.servers[c.srv].name().String()+"; not opened: open it and /leave", stWarn))
	}
	return tea.Batch(cmds...)
}

// dropCreateChecks ends server i's checks with no text (B6): the
// connection, the session or the account ended before the row came, as
// an answered follow ends.
func (m *Shell) dropCreateChecks(i int) {
	m.createChecks = slices.DeleteFunc(m.createChecks, func(c pubCheck) bool { return c.srv == i })
}
