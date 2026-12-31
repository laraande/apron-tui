package ui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /rename and /topic (slice M3.2a3, docs/briefs/M3.2a3.md, docs/DESIGN.md
// §8.15 and §8.7; spec 4.2.4): a change of the title or the description
// of the room or thread in view, through the outbox
// (client.Session.UpdateRoom), with no row. The change sends only the
// field given.

// changeKind is what a change of a room does.
type changeKind uint8

const (
	chRename changeKind = iota + 1 // /rename <title>
	chTopic                        // /topic <text>
	chClear                        // /topic
)

// roomChange is what a change's note keeps for its end texts (B4): the
// room and the field, the title it sets, what it sets the description to
// and what the description was, both cut (B5).
type roomChange struct {
	kind  changeKind
	room  string        // the room_id
	title string        // /rename: the new title, raw and cut
	text  sanitize.Safe // /topic: the text typed, cut
	was   sanitize.Safe // /topic: the description the room held, cut
}

// changeCut is how many cells of a typed text or an old description the
// texts show (B5).
const changeCut = 40

// changePrefix is how many bytes of a description are read for its
// words (B5): a description the size of a frame costs no more than this.
const changePrefix = 4 * changeCut

// isChangeEntry reports an entry that is a change of a room (M3.2a3).
func isChangeEntry(e client.OutboxEntry) bool { return isRoomSetEntry(e) && !e.Create }

// title reports the kind that changes the title.
func (k changeKind) title() bool { return k == chRename }

// cutWords is raw as one line, cut to changeCut cells ending in the
// ellipsis, reading at most changePrefix bytes of it (B5).
func (m *Shell) cutWords(raw string) sanitize.Safe {
	if len(raw) > changePrefix {
		raw = raw[:changePrefix]
		// Not in the middle of a character: back to the start of the
		// last one, dropped when the cut left it incomplete.
		i := len(raw)
		for i > 0 && !utf8.RuneStart(raw[i-1]) {
			i--
		}
		if i > 0 && !utf8.FullRuneInString(raw[i-1:]) {
			raw = raw[:i-1]
		}
		raw += m.glyphs().ell
	}
	return cutCells(sanitize.Line(raw), changeCut, m.glyphs().ell)
}

// waiting and could are the kind's words for B4's waiting text (`renaming `)
// and B8's error (`could not rename `).
func (k changeKind) waiting() string {
	switch k {
	case chRename:
		return "renaming "
	case chClear:
		return "clearing the topic of "
	}
	return "setting the topic of "
}

func (k changeKind) could() string {
	switch k {
	case chRename:
		return "could not rename "
	case chClear:
		return "could not clear the topic of "
	}
	return "could not set the topic of "
}

func (m *Shell) renameLine(text string, f []string) tea.Cmd { return m.changeCmd(text, f, chRename) }

func (m *Shell) topicLine(text string, f []string) tea.Cmd { return m.changeCmd(text, f, chTopic) }

// changeCmd is /rename or /topic, through the gates of B3 in order.
func (m *Shell) changeCmd(text string, f []string, kind changeKind) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	// B3's "takes one line" is Shell.command's, before any local
	// command runs (\n, U+2028 and U+2029): so, as for /leave and
	// /create, it comes before the "has no rooms" gate above, not
	// after it as B3 lists them.
	var value string
	if kind.title() {
		value = createTitle(text, word)
		if value == "" {
			return m.say(word+" <title>", stWarn)
		}
	} else {
		value = strings.TrimSpace(sanitize.Outgoing(strings.TrimPrefix(strings.TrimSpace(text), word)))
		if value == "" {
			kind = chClear
		}
	}
	ref := m.cur
	r := m.roomOf(ref)
	if !ok || r == nil {
		if kind.title() {
			return m.say("no room to rename", stWarn)
		}
		return m.say("no room to change the topic of", stWarn)
	}
	s := &m.servers[i]
	if m.refused(s, gaRename) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	if s.hasCommandKnown && s.apron < oldRoomWrite {
		// B11, N158: none counts as below.
		return m.say(s.name().String()+" is too old to "+kind.oldWords()+": nothing sent", stWarn)
	}
	name := m.roomName(i, ref.id)
	held, was := r.desc, ""
	if kind.title() {
		held = r.title
	} else {
		was = r.desc
	}
	if value == held && s.state == client.Live && s.listed && !changeWaits(s, ref.id, kind) {
		// B6, N142: an exact comparison, only with the records the
		// client's own check trusts (live, and listed on this
		// connection); otherwise it is queued and that check decides.
		// While an earlier change of the same field waits, the newest
		// line is queued behind it (B7).
		m.accepted(text)
		return m.say(name.String()+" "+kind.alreadyWords()+"; nothing sent", stFaint)
	}
	var fields client.RoomFields
	if kind.title() {
		fields.Title = &value
	} else {
		fields.Description = &value
	}
	var key uint64
	var err error
	if m.updateRoom != nil {
		key, err = m.updateRoom(i, ref.id, fields)
	} else {
		key, err = s.session.UpdateRoom(ref.id, fields)
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	saved := m.accepted(text)
	ch := &roomChange{kind: kind, room: ref.id}
	if kind.title() {
		ch.title = m.cutWords(value).String()
	} else {
		ch.text, ch.was = m.cutWords(value), m.cutWords(was)
	}
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	cmd := m.say(kind.waiting()+name.String()+m.glyphs().ell, stPlain)
	s.cmds[key] = cmdNote{unsaved: !saved, room: name, change: ch, bar: m.notice}
	return cmd
}

// oldRoomWrite is the apron version that made room_set merge (N158).
const oldRoomWrite = 10

// oldMemberWrite is the apron version that takes room_join and room_leave
// with a user_id (N158; /invite and /remove, invite.go).
const oldMemberWrite = 7

func (k changeKind) oldWords() string {
	if k.title() {
		return "rename rooms"
	}
	return "change topics"
}

// alreadyWords is `already has that name`, `already has that topic` or
// `already has no topic` (B6): a line's, and a change that ended with
// Holds says the same.
func (k changeKind) alreadyWords() string {
	switch k {
	case chRename:
		return "already has that name"
	case chClear:
		return "already has no topic"
	}
	return "already has that topic"
}

// changeWaits reports a change of the same field of room still waiting
// in server s: in its outbox, or noted by changeCmd before the outbox's
// event shows it (B7).
func changeWaits(s *server, room string, kind changeKind) bool {
	for _, e := range s.outbox {
		if isChangeEntry(e) && e.Room == room && (e.Fields.Title != nil) == kind.title() {
			return true
		}
	}
	for _, n := range s.cmds {
		if c := n.change; c != nil && c.room == room && c.kind.title() == kind.title() {
			return true
		}
	}
	return false
}

// roomNameTitled is room's name as roomName draws it, with the title the
// room will have: as the sidebar draws the room then (B4).
func (m *Shell) roomNameTitled(i int, room, title string) sanitize.Safe {
	ref := roomRef{i, room}
	r := m.roomOf(ref)
	if r == nil {
		return m.roomName(i, room)
	}
	c := *r
	c.title = title
	row, ok := m.rowOfRef(ref)
	return m.nameOf(i, &c, ok && row.thread)
}

// changeDone applies the end of change d of server i, whose note is
// note, in the status bar (B4, B6, B8 to B11), but the server's error, a
// refusal's box (refusal.go).
func (m *Shell) changeDone(i int, d client.RoomSetDone, note cmdNote) tea.Cmd {
	ch := note.change
	if ch == nil {
		return nil
	}
	srv := m.servers[i].name().String()
	name := note.room.String()
	if name == "" {
		name = m.roomName(i, d.Room).String()
	}
	if d.Err != nil && d.Err.Code != 0 {
		m.endWaiting(note)
		reason := m.serverSaid(i, d.Err)
		if d.Err.Code == proto.CodeUnsupported {
			reason = srv + " cannot change topics"
			if ch.kind.title() {
				reason = srv + " cannot rename rooms"
			}
		}
		m.refuseChange(ch.kind.title(), name, reason)
		return nil
	}
	if d.Err != nil {
		var words string
		switch {
		case d.Err.Code == 0 && d.Err.Message == client.ErrNoRooms:
			words = srv + " has no rooms" // B9
		case d.Err.Code == 0 && d.Err.Message == client.ErrOldServer:
			words = srv + " is too old to " + ch.kind.oldWords() // B11
		default:
			words = m.errWords(d.Err) // B8
		}
		return m.say(ch.kind.could()+name+": "+words, stWarn)
	}
	if d.Holds {
		return m.say(name+" "+ch.kind.alreadyWords()+"; nothing sent", stFaint)
	}
	switch ch.kind {
	case chRename:
		return m.say("renamed "+name+" to "+m.roomNameTitled(i, d.Room, ch.title).String(), stFaint)
	case chTopic:
		return m.say("set the topic of "+name+" to "+ch.text.String(), stFaint)
	}
	words := "cleared the topic of " + name
	if ch.was.Width() > 0 {
		words += " (was: " + ch.was.String() + ")"
	}
	return m.say(words, stFaint)
}

// refuseChange is the refusal of a change of room's name or topic.
func (m *Shell) refuseChange(title bool, room, reason string) {
	what := "topic not changed: "
	if title {
		what = "not renamed: "
	}
	m.refuse(what+room, "", reason)
}

// changeLine is the line of a failed change entry e (B12): as typed.
func (m *Shell) changeLine(e client.OutboxEntry) string {
	switch {
	case e.Fields.Title != nil:
		return "/rename " + typedName(m.cutWords(*e.Fields.Title).String()).String()
	case e.Fields.Description != nil && *e.Fields.Description != "":
		return "/topic " + m.cutWords(*e.Fields.Description).String()
	}
	return "/topic"
}

// changeFailedWords are the words of failed change entry e of server s
// (B12): the usual ones, but a write that lacked rooms on a frame that
// has them was refused for the server's version (N158), and one with a
// lost reply says first that it may have changed already. Not an Expired
// one: the client fails a change so only after its check, which did not
// find exactly that value in the room's record, or had no record to read
// (docs/DESIGN.md §5.4).
func (m *Shell) changeFailedWords(s *server, e client.OutboxEntry, failed string) string {
	if f := e.Failure; f != nil && f.Cause == client.NoRoomsCapability && s.hasRooms {
		return s.name().String() + " is too old for that now; it may have changed already"
	}
	if f := e.Failure; f != nil && f.Cause == client.Expired {
		return failed
	}
	return m.lostReplyWords(e, failed)
}
