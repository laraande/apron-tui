package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /invite and /remove (slice M3.2a4, docs/briefs/M3.2a4.md,
// docs/DESIGN.md §8.15 and §8.7; spec 4.2.2): an add of someone to, or a
// remove from, the room or thread in view, by user_id, through the outbox
// (client.Session.AddMember, RemoveMember), with no row. Slice M3.2a5
// (docs/briefs/M3.2a5.md) finds the person by name too, through the
// client's people index (client.PeopleIndex).

// memberNote is what an add's or remove's note keeps for its end texts
// (a4 B3; a5 B3, B7): whether it adds, the person as the texts name them
// (the kept name, or the ID typed), cut, and the argument as typed, cut,
// for a failed entry's line.
type memberNote struct {
	add   bool
	user  string
	typed string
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
	if m.refused(s, gaInvite) {
		return m.sayErr(srv + " is not signed in: nothing sent")
	}
	if s.hasCommandKnown && s.apron < oldMemberWrite {
		// B6, N158: none counts as below.
		return m.say(srv+" is too old to "+memberWords(add)+": nothing sent", stWarn)
	}
	// a5 B1: the lookup before the ID's validity, on the last index built.
	idx := m.peopleOf(i)
	arg := id
	found := idx.Find(arg)
	switch {
	case found.N > 1:
		return m.say(m.matchesText(arg, found), stWarn) // a5 B4
	case found.N == 1:
		id = found.People[0].UserID // a5 B5: the exact user_id, as the index holds it
	case !proto.ValidOpaqueID(id):
		return m.say("no one here is called @"+m.cutWords(id).String(), stWarn)
	}
	if !add && id == s.youID {
		return m.say("/leave leaves the room", stWarn) // a4 B8, a5 B6
	}
	// a5 B10: a person a name took is named with the ID it took. The
	// person and the room are named as they are when the line runs.
	// An ID that differs from the argument only by case is another one.
	byName := found.N == 1 && id != arg
	name := m.roomName(i, ref.id)
	n := &memberNote{add: add, user: m.personWords(idx, id, byName), typed: m.cutWords(arg).String()}
	if byName {
		m.askMember(ref, id, name, n, text)
		return nil
	}
	return m.queueMember(ref, id, name, n, text)
}

// askMember asks before an add or remove of a person a name found (fix
// typed-id-name-question, F1): a valid ID can't be told from a name, so
// the typed one may have found someone else named like it. y queues the
// write to the user_id asked about, in the room asked about (F2); any
// other key sends nothing and keeps the draft, once the question has
// settled, so that a key typed before it showed answers nothing (F3).
func (m *Shell) askMember(ref roomRef, id string, name sanitize.Safe, n *memberNote, text string) {
	verb, prep := "add ", " to "
	if !n.add {
		verb, prep = "remove ", " from "
	}
	you := m.servers[ref.srv].youID
	m.ask(&confirmState{
		question: verb + n.user + prep + name.String() + "? y/N",
		short:    verb + "@" + m.idWords(id) + "? y/N",
		anyNo:    true,
		settle:   true,
		// F5: what changed while it asked, the first two as /leave
		// orders them.
		yes: func() tea.Cmd {
			s := &m.servers[ref.srv]
			switch {
			case you != "" && s.youID != you:
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			case m.refused(s, gaInvite):
				return m.sayErr(s.name().String() + " is not signed in: nothing sent")
			case !n.add && id == s.youID:
				return m.say("/leave leaves the room", stWarn)
			}
			return m.queueMember(ref, id, name, n, text)
		},
		no: func() tea.Cmd { return m.say("nothing sent", stPlain) },
	})
}

// queueMember puts the add or remove of user id in room ref into the
// outbox: the line is saved, the draft clears, and the bar says it waits.
func (m *Shell) queueMember(ref roomRef, id string, name sanitize.Safe, n *memberNote, text string) tea.Cmd {
	s := &m.servers[ref.srv]
	var key uint64
	var err error
	if m.writeMember != nil {
		key, err = m.writeMember(ref.srv, ref.id, id, n.add)
	} else if n.add {
		key, err = s.session.AddMember(ref.id, id)
	} else {
		key, err = s.session.RemoveMember(ref.id, id)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.leaveAccepted(ref, text)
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

// memberLine is the line of a failed member entry e (a4 B10, a5 B7): as
// typed, the argument cut as a4's B4 says, from the command's note; the
// user_id of the entry when no note is held.
func (m *Shell) memberLine(e client.OutboxEntry, note *memberNote) string {
	word := "/remove @"
	if e.Method == proto.MethodRoomJoin {
		word = "/invite @"
	}
	if note != nil && note.typed != "" {
		return word + note.typed
	}
	return word + m.cutWords(e.User).String()
}

// peopleOf is server i's people index as last built (a5 B8); empty for a
// server with no session.
func (m *Shell) peopleOf(i int) *client.PeopleIndex {
	if m.people != nil {
		return m.people(i)
	}
	if s := m.servers[i].session; s != nil {
		return s.People()
	}
	return nil
}

// memberIDCut is how many cells of a user_id the matches text shows (a5
// B4).
const memberIDCut = 20

// matchesText is the warning of an argument that names two or more people
// (a5 B4): the count and the first user_ids, each as sanitize.Ident shows
// it, cut, with [≈] after one that Ident would change.
func (m *Shell) matchesText(arg string, f client.Found) string {
	ell := m.glyphs().ell
	ids := make([]string, 0, len(f.People)+1)
	for _, p := range f.People {
		ids = append(ids, m.idWords(p.UserID))
	}
	if f.N > len(f.People) {
		ids = append(ids, ell)
	}
	return "@" + m.cutWords(arg).String() + " matches " + strconv.Itoa(f.N) + " people: use the user_id (" + strings.Join(ids, ", ") + ")"
}

// idWords is a user_id as the texts show it (a5 B4, B10): through
// sanitize.Ident, cut to memberIDCut cells, with [≈] after one that Ident
// would change.
func (m *Shell) idWords(id string) string {
	t := cutCells(sanitize.Ident(id), memberIDCut, m.glyphs().ell).String()
	if !sanitize.IdentUnchanged(id) {
		t += " [≈]"
	}
	return t
}

// personWords is how the texts name the person with user_id id (a5 B3):
// as the pane names an author (N86, authorName): the kept name, with the
// user_id when another person of the index has its collision key or it
// starts with ~, @ or #; the ID itself when the index holds no name for
// it. Cut to changeCut cells. With byName (a5 B10: found by a name that
// is not exactly the user_id) the name is followed by (@user_id) whatever
// the rest says, the name cleaned and cut as above.
func (m *Shell) personWords(idx *client.PeopleIndex, id string, byName bool) string {
	if p, ok := idx.ByID(id); ok && p.Name != "" {
		if byName {
			name := cutCells(sanitize.Name(p.Name, p.UserID), changeCut, m.glyphs().ell).String()
			return name + " (@" + m.idWords(p.UserID) + ")"
		}
		u := &proto.User{UserID: p.UserID, Name: proto.Some(p.Name)}
		return cutCells(authorName(u, idx.Twin(p)), changeCut, m.glyphs().ell).String()
	}
	return m.cutWords(id).String()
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
