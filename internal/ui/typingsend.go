package ui

// Your own typing (§4.6; docs/DESIGN.md §8.9 "Send typing"; slice M3.9b2,
// docs/briefs/M3.9b2.md). The message draft is the current room's draft
// when Enter would post it, but for a room open to read, where the post
// joins first (messageDraft). The session is told when it changes and when
// it ends, and decides what goes to the server.
//
// A change is text the user writes: the places that write it say so
// (Shell.wrote: insert, deleteBack, deleteLine, deleteKeyed and
// compChoose). Text that
// comes into the input any other way (a recalled line, a kept draft) is
// none (B4).

// typingDraft is what reportTyping last saw.
type typingDraft struct {
	// on: at had a message draft after the last update.
	on bool
	at roomRef
}

// messageDraft reports whether the current room's draft is a message
// draft: not blank, no command, no edit and no thread's title. On a
// server's own row there is none, also where Enter posts to the default
// room of a server without `rooms` (N192); nor in a room open to read, whose
// post joins it first: no typing is sent before (M3.10k1, B18).
func (m *Shell) messageDraft() bool {
	blank, command := draftKind(m.draft)
	return !blank && !command && !m.asideOpen() && m.slash == nil && m.roomOf(m.cur) != nil
}

// reportTyping ends Update: it hands the end of the message draft to the
// session that had it, and a change to the current room's.
func (m *Shell) reportTyping() {
	wrote := m.wrote
	m.wrote = false
	now := typingDraft{}
	if m.messageDraft() {
		now = typingDraft{true, m.cur}
	}
	if m.typing.on && m.typing != now {
		m.handTyping(m.typing.at.srv, "")
	}
	m.typing = now
	if now.on && wrote {
		m.handTyping(now.at.srv, now.at.id)
	}
}

// handTyping is Session.SetTyping of server i; room "" ends the draft.
func (m *Shell) handTyping(i int, room string) {
	switch {
	case m.setTyping != nil:
		m.setTyping(i, room)
	case i >= 0 && i < len(m.servers) && m.servers[i].session != nil:
		m.servers[i].session.SetTyping(room)
	}
}
