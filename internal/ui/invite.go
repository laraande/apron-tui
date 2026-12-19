package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// /invite and /remove (slice M3.2a4, docs/briefs/M3.2a4.md,
// docs/DESIGN.md §8.15 and §8.7; spec 4.2.2): an add of someone to, or a
// remove from, the room or thread in view, by user_id, through the outbox
// (client.Session.AddMember, RemoveMember), with no row. The lookup of a
// person by name is a5's.

// memberNote is what an add's or remove's note keeps for its end texts
// (B3): whether it adds, and the ID typed, cut (B4).
type memberNote struct {
	add  bool
	user string
}

// verb and wording of the kinds of write.
func (n *memberNote) waiting() string {
	if n.add {
		return "adding " + n.user + " to "
	}
	return "removing " + n.user + " from "
}

func (n *memberNote) could() string {
	if n.add {
		return "could not add " + n.user + " to "
	}
	return "could not remove " + n.user + " from "
}

func (n *memberNote) done() string {
	if n.add {
		return "added " + n.user + " to "
	}
	return "removed " + n.user + " from "
}

// memberWords are the words of the verb in the gate texts: `add people to
// rooms`, `remove people from rooms`.
func memberWords(add bool) string {
	if add {
		return "add people to rooms"
	}
	return "remove people from rooms"
}

func (m *Shell) inviteLine(text string, f []string) tea.Cmd { return m.memberCmd(text, f, true) }

func (m *Shell) removeLine(text string, f []string) tea.Cmd { return m.memberCmd(text, f, false) }

// memberArg is the argument of /invite and /remove (B1): the rest of the
// line after word, spaces at either end dropped, then one leading @.
func memberArg(text, word string) string {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), word))
	return strings.TrimPrefix(rest, "@")
}

// memberCmd is /invite or /remove, through the gates of B2 in order. The
// line's one-line check is Shell.command's, before any local run.
func (m *Shell) memberCmd(text string, f []string, add bool) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	id := memberArg(text, word)
	if id == "" {
		return m.say(word+" @user", stWarn)
	}
	ref := m.cur
	if !ok || m.roomOf(ref) == nil {
		if add {
			return m.say("no room to add people to", stWarn)
		}
		return m.say("no room to remove people from", stWarn)
	}
	s := &m.servers[i]
	srv := s.name().String()
	if writeSignedOut(s, m.writeMember != nil) {
		return m.sayErr(srv + " is not signed in: nothing sent")
	}
	if s.hasCommandKnown && s.apron < oldMemberWrite {
		// B6, N158: none counts as below.
		return m.say(srv+" is too old to "+memberWords(add)+": nothing sent", stWarn)
	}
	if !proto.ValidOpaqueID(id) {
		return m.say("no one here is called @"+m.cutWords(id).String(), stWarn)
	}
	if !add && id == s.youID {
		return m.say("/leave leaves the room", stWarn) // B8
	}
	var key uint64
	var err error
	if m.writeMember != nil {
		key, err = m.writeMember(i, ref.id, id, add)
	} else if add {
		key, err = s.session.AddMember(ref.id, id)
	} else {
		key, err = s.session.RemoveMember(ref.id, id)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.accepted(text)
	name := m.roomName(i, ref.id)
	n := &memberNote{add: add, user: m.cutWords(id).String()}
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, member: n}
	return m.say(n.waiting()+name.String()+m.glyphs().ell, stPlain)
}

// memberDone applies the end of the add or remove d of server i in the
// status bar (B3, B5 to B7, B13: nothing in the pane).
func (m *Shell) memberDone(i int, d client.MemberDone) tea.Cmd {
	s := &m.servers[i]
	note := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	n := note.member
	if n == nil {
		return nil
	}
	srv := s.name().String()
	name := note.room.String()
	if name == "" {
		name = m.roomName(i, d.Room).String()
	}
	if d.Err != nil {
		var words string
		switch {
		case d.Err.Code == 0 && d.Err.Message == client.ErrNoRooms:
			words = srv + " has no rooms" // B5
		case d.Err.Code == 0 && d.Err.Message == client.ErrOldServer:
			words = srv + " is too old to " + memberWords(n.add) // B6
		case d.Err.Code == proto.CodeUnsupported:
			if n.add {
				return m.say(srv+" cannot add people to rooms: nothing changed", stWarn) // B7
			}
			return m.say(srv+" cannot remove people from rooms: nothing changed", stWarn)
		default:
			words = m.errWords(d.Err) // B5
		}
		return m.say(n.could()+name+": "+words, stWarn)
	}
	return m.say(n.done()+name, stFaint)
}

// memberLine is the line of a failed member entry e (B10): as typed, the
// ID cut as B4 says.
func (m *Shell) memberLine(e client.OutboxEntry) string {
	word := "/remove @"
	if e.Method == proto.MethodRoomJoin {
		word = "/invite @"
	}
	return word + m.cutWords(e.User).String()
}

// memberFailedWords are the words of failed member entry e of server s
// (B10): the usual ones, but a write that lacked rooms on a frame that has
// them was refused for the server's version (N158), and one the client
// marks MayBePosted (a lost reply, or another user's sign-in once
// written) may have done it already. failWords says so itself for
// NoCommands and NoRoomsCapability.
func (m *Shell) memberFailedWords(s *server, e client.OutboxEntry, failed string) string {
	f := e.Failure
	switch {
	case f != nil && f.Cause == client.NoRoomsCapability && s.hasRooms:
		return s.name().String() + " is too old for that now; it may have " + m.did(e) + " already"
	case e.MayBePosted && (f == nil || f.Cause != client.NoRoomsCapability && f.Cause != client.NoCommands):
		return failed + "; it may have " + m.did(e) + " already"
	}
	return failed
}
