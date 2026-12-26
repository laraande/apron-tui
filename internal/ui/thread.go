package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// /thread (slice M3.7a1, docs/briefs/M3.7a1.md; docs/DESIGN.md §8.15 and
// §8.7; spec 4.2.4): a thread of the room in view, made through the outbox
// as /create's room is (client.Session.CreateRoom with a Parent), in the
// parent's queue behind its unsent posts. From Enter on it is /create's
// code: the follow that opens it, N124's check and the end texts
// (create.go).

// threadTitle is the title /thread takes (B1): the rest of the line after
// word, spaces at either end dropped, through sanitize.Outgoing; a leading
// # stays. "" for none.
func threadTitle(text, word string) string {
	return strings.TrimSpace(sanitize.Outgoing(strings.TrimPrefix(strings.TrimSpace(text), word)))
}

// threadParent is the parent of a thread started in room r of server i
// (B2), and whether to ask for it as private (B3). From a room with no
// parent, r itself. From a thread, up to the first room with no parent, so
// the new thread is its sibling and never a thread of a thread; a parent
// not held (not joined) ends the walk and its ID is sent, for the server to
// judge; where the parents make a cycle, r's direct parent. private: r, or
// any held room on the way up to the parent, is private.
//
// N80: the spec does not say whether a thread may have a thread as its
// parent; apron-tui makes none where it holds the rooms to know.
func (m *Shell) threadParent(i int, r *room) (parent string, private bool) {
	if r.parent == "" {
		return r.id, r.private
	}
	private = r.private
	seen := map[string]bool{r.id: true}
	for id := r.parent; ; {
		if seen[id] {
			d := m.roomOf(roomRef{i, r.parent})
			return r.parent, r.private || d != nil && d.private
		}
		seen[id] = true
		p := m.roomOf(roomRef{i, id})
		if p == nil {
			return id, private
		}
		private = private || p.private
		if p.parent == "" {
			return id, private
		}
		id = p.parent
	}
}

// threadName is the name of a new thread titled title under parent, as the
// sidebar's full name will draw it (B5), with no lock on the thread itself:
// the server has not said yet that it is private. A parent not held shows
// its ID.
func (m *Shell) threadName(i int, parent, title string) sanitize.Safe {
	g := m.glyphs()
	p := sanitize.Ident(parent)
	if r := m.viewRoom(roomRef{i, parent}); r != nil {
		p = r.label(g, false)
	}
	return threadUnder(g, p, newThreadLabel(g, title))
}

// newThreadLabel is the label of a public thread titled title, with no
// room_id to fall back on: empty for a title that draws as nothing there
// (only lock or muted marks, or invisible characters).
func newThreadLabel(g glyphs, title string) sanitize.Safe {
	t := room{title: title}
	return t.label(g, true)
}

// threadLine is /thread (B4), through the gates in order.
func (m *Shell) threadLine(text string, f []string) tea.Cmd {
	word := f[0]
	i, ok := m.serverAt()
	if ok && m.lacksRooms(i) {
		// The line would have gone as a command, were there commands.
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	title := threadTitle(text, word)
	if newThreadLabel(m.glyphs(), title).Width() == 0 { // B1: also one that draws as nothing
		return m.say(word+" <title>", stWarn)
	}
	r := m.roomOf(m.cur)
	if !ok || r == nil {
		return m.say("no room to start a thread in", stWarn)
	}
	cmd, _ := m.queueThread(i, r, title, text, nil) // a typed line has no link (M3.7a4, B1)
	return cmd
}

// queueThread is /thread after its title check, for /thread and for Enter in
// a thread's title (M3.7a2, B8): a thread titled title from room r of
// server i, line its history entry, link the reply the thread opens with
// (M3.7a4; nil for none). It says whether it was queued.
func (m *Shell) queueThread(i int, r *room, title, line string, link *replyDraft) (tea.Cmd, bool) {
	s := &m.servers[i]
	if m.refused(s, gaCreate) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent"), false
	}
	parent, private := m.threadParent(i, r)
	n := client.NewRoom{Parent: parent, Private: private, RoomFields: client.RoomFields{Title: &title}}
	note := cmdNote{room: m.threadName(i, parent, title), create: true, private: private, thread: true, link: link}
	return m.queueCreate(i, n, note, line)
}

// `t`, a thread from a message (slice M3.7a2, docs/briefs/M3.7a2.md;
// docs/DESIGN.md §8.2, §8.6): the input takes a one-line title, prefilled
// from the message, with the room's draft and reply set aside as the EDIT
// mode sets them (edit.go). Enter makes the thread through /thread's code,
// Esc cancels.
//
// N12: nothing in the protocol links a thread to a message; as the web
// client's, the new thread opens with its input replying to it, so that its
// first post is the link (slice M3.7a4, docs/briefs/M3.7a4.md).

// titleWidth is the widest prefilled title (B2), in cells.
const titleWidth = 64

// threadKey is `t` on the selected item (B1): it opens the title prompt, or
// says why not, or does nothing on the rows that are no message. The first
// match wins, and a refusal changes nothing else.
func (m *Shell) threadKey() tea.Cmd {
	it := m.selItem()
	if it == nil {
		return nil
	}
	if o := it.out; o != nil {
		if o.sent || o.e.Save != nil || o.e.React != nil || isCommandEntry(o.e) {
			return nil
		}
	} else if !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 {
		return nil
	}
	if m.edit != nil {
		return m.editBusy()
	}
	switch {
	case it.out != nil:
		return m.say("not sent yet: no thread can start from it", stWarn)
	case it.row.Msg.Deleted:
		return m.say("can't start a thread from a deleted message", stWarn)
	}
	i := m.cur.srv
	if m.reading() {
		// M3.10k2, B6, B8.
		if cmd, no := m.joinStopped(m.cur, gaCreate); no {
			return cmd
		}
		if m.threadStranded() {
			return m.say(strandedText, stWarn)
		}
	}
	if m.lacksRooms(i) {
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	if s := &m.servers[i]; m.refused(s, gaCreate) {
		return m.say(s.name().String()+" is not signed in: nothing sent", stWarn)
	}
	m.openTitle(it)
	return nil
}

// openTitle opens the title prompt for the message of item it. It ends an
// older follow and makes the room in view the user's choice, as an edit of
// the draft does, also when the draft and the title are both empty (B18).
func (m *Shell) openTitle(it *item) {
	title := m.threadPrefill(it)
	link := newReplyDraft(it)
	link.link = true
	m.userMoved()
	m.moved = true
	m.edit = &editDraft{thread: true, room: m.roomName(m.cur.srv, m.cur.id), closed: m.comp.closed, link: link, aside: draftState{m.draft, m.back, m.reply, nil},
		peek: m.reading(), user: m.servers[m.cur.srv].youID}
	m.draft, m.back, m.inTop, m.reply = title, 0, 0, nil
	m.walk = histWalk{}
	m.toInput()
	m.compUntyped() // B6: the title was not typed
}

// threadPrefill is the title the message of item it starts with (B2, B3):
// its first line with text as render.TitleLine gives it, cut at the last
// whole word within titleWidth cells.
func (m *Shell) threadPrefill(it *item) []rune {
	text, md := bodyText(it.m.Body)
	t := render.TitleLine(render.Reply{Text: text, Markdown: md}, render.Options{ASCII: m.opts.ASCII, NoColor: m.opts.NoColor})
	return []rune(cleanTyped(cutTitle(t, titleWidth)))
}

// cutTitle cuts s, whose words are separated by one space, at the end of the
// last whole word within w cells; a first word wider than that is cut at w,
// never inside a character. Nothing marks the cut.
func cutTitle(s string, w int) string {
	used, end, space, cut := 0, 0, 0, false
	sanitize.Clusters(s, func(c string, cw int) bool {
		if c == " " {
			space = end
		}
		if used+cw > w {
			cut = true
			return false
		}
		used, end = used+cw, end+len(c)
		return true
	})
	switch {
	case !cut:
		return s
	case space > 0:
		return s[:space]
	}
	return s[:end]
}

// oneTitleLine is s with each run of line breaks as one space (B5): a title
// is one line.
func oneTitleLine(s string) string {
	var b strings.Builder
	broke := false
	for _, r := range s {
		switch r {
		case '\n', '\r', '\u2028', '\u2029':
			if !broke {
				b.WriteByte(' ')
			}
			broke = true
		default:
			b.WriteRune(r)
			broke = false
		}
	}
	return b.String()
}

// recalledTitle is a history line as it goes into an open title (B5): one
// line, and a `/thread <title>`, which is what Enter in a title saves (B8),
// as <title> alone, split off as command and threadLine split it. A
// `/thread` with no title, as any other line, stays whole.
func recalledTitle(line string) string {
	line = oneTitleLine(line)
	if f := strings.Fields(line); isCommand(line) && f[0] == "/thread" {
		if t := threadTitle(line, f[0]); t != "" {
			return t
		}
	}
	return line
}

// titleUnused is the warning for a thread's title that ended with its room.
func titleUnused(room sanitize.Safe) string {
	return "your thread title in " + room.String() + " was not used"
}

// createFromTitle is Enter with a title open (B7, B8): the thread /thread
// <title> would make, from the room in view as it is now. A refusal keeps
// the prompt and its title and saves nothing.
func (m *Shell) createFromTitle() tea.Cmd {
	i := m.cur.srv
	if m.lacksRooms(i) {
		return m.say(m.servers[i].name().String()+" has no rooms", stWarn)
	}
	title := threadTitle(string(m.draft), "")
	if newThreadLabel(m.glyphs(), title).Width() == 0 {
		return m.say("a thread needs a title", stWarn)
	}
	if !m.reading() {
		return m.postTitle()
	}
	// M3.10k2, B8: from a thread open to read nothing is joined: its room is
	// joined already, or no thread can start.
	if m.viewRoom(m.cur).parent != "" {
		if m.threadStranded() {
			return m.say(strandedText, stWarn)
		}
		return m.postTitle()
	}
	if cmd, no := m.joinRefusal(m.cur, gaCreate); no {
		return cmd
	}
	if m.asksJoin(m.cur) {
		m.askJoin(m.cur, joinThread, gaCreate, m.postTitle)
		return nil
	}
	return m.postTitle()
}

// postTitle queues the thread of the title open, or keeps the prompt.
func (m *Shell) postTitle() tea.Cmd {
	if !m.titling() {
		return nil
	}
	i := m.cur.srv
	title := threadTitle(string(m.draft), "")
	// The line goes to the history, not through the input: queueCreate
	// would clear a set-aside draft that reads like it, which comes back
	// (B9).
	aside := m.edit.aside
	cmd, queued := m.queueThread(i, m.viewRoom(m.cur), title, "/thread "+title, m.threadLink())
	if !queued {
		return cmd
	}
	m.edit.aside = aside
	if m.pv.late {
		m.pv.moved, m.pv.late = true, false // as for a line sent (accepted)
	}
	m.endEdit()
	return cmd
}

// threadLink is the link Enter gives the create (M3.7a4, B6): the message
// as the room in view holds it now, none when it is deleted there, and the
// copy taken at `t` when the view holds it no more.
func (m *Shell) threadLink() *replyDraft {
	r := m.edit.link
	pm, ok := m.replyPane().viewTarget(r.id)
	switch {
	case !ok:
		return r
	case pm.deleted:
		return nil
	}
	r = copyTarget(r.id, pm.log, false, &pm.m)
	r.link = true
	return r
}

// threadBar draws the title prompt's bar at width w (B4): `↳ new thread in
// <room> (Esc cancels)`, dim as the edit's, <room> the new thread's parent
// as it is now.
func (m *Shell) threadBar(w int) line {
	parent, _ := m.threadParent(m.cur.srv, m.viewRoom(m.cur))
	lead := "↳ "
	if m.opts.ASCII {
		lead = ""
	}
	return m.asideBar(w, lead+"new thread in "+m.roomName(m.cur.srv, parent).String())
}
