package ui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Edit your message (docs/DESIGN.md §8.2, §8.6; slice M3.5a2, brief
// docs/briefs/M3.5a2.md): `e` in selection mode on your own message opens
// the EDIT mode. The message's text goes into the input, the room's draft
// and its reply are set aside (B5), a dim bar and the badge say so (B4).
// Enter saves through the session's EditMessage with the snapshot the pane
// showed as the base (B8); Esc cancels (B6). Both bring the draft and its
// reply back. The edit is the room's draft's, as a reply is: it goes with
// the room across a switch.

// editDraft is an edit in progress: the message it is of, the text it was
// loaded with, and the draft it set aside.
type editDraft struct {
	// base is the snapshot the pane showed when `e` was pressed.
	base store.Message
	// loaded is the message's text as the server holds it, cleaned as the
	// input cleans it (B3), to tell an unchanged one (B7): a failed save's
	// text put back into the input is a change, so Enter saves it.
	loaded string
	// markdown: the format of the message's snapshot formatLog is markdown
	// (editMarkdown).
	markdown  bool
	formatLog store.LogID
	// aside is the room's draft and its reply, which come back (B5).
	aside draftState
	// thread: the draft is no edit but the title of a thread that starts
	// from a message (`t`, thread.go; slice M3.7a2), which sets the draft
	// aside the same way. base and loaded are zero, so no message is "the
	// one being edited" (B12). room is the name the room had last, for the
	// words when it goes (B11); an edit's only when it was opened in a room
	// open to read or brought back in one (nameTitleRoom).
	thread bool
	room   sanitize.Safe
	// link: the title's message, copied at `t`, which the new thread's
	// first post replies to (thread.go; M3.7a4, B6).
	link *replyDraft
	// closed: Esc, or a key that closes it, had closed the completion popup
	// of the draft set aside for a title (B6). It is as the draft was at
	// `t`, also when the title was parked in another room meanwhile.
	closed bool
	// peek: the room was open to read when the draft was last in view, so
	// leaving it parks the draft; user is your user_id when it was opened,
	// under which alone it comes back to such a room (M3.10k2, B16).
	peek bool
	user string
}

// asideOpen reports a current room whose draft is set aside, for an edit or
// for a thread's title.
func (m *Shell) asideOpen() bool {
	return m.edit != nil && !m.welcome && m.draftAt == m.cur && m.viewRoom(m.cur) != nil
}

// editing reports a current room whose draft is an edit.
func (m *Shell) editing() bool { return m.asideOpen() && !m.edit.thread }

// titling reports a current room whose draft is a thread's title.
func (m *Shell) titling() bool { return m.asideOpen() && m.edit.thread }

// editBarLead is the bar's mark, by the glyph set.
func (m *Shell) editBarLead() string {
	if m.opts.ASCII {
		return ""
	}
	return "✎ "
}

// editBar draws the edit bar at width w (B4): dim italic as the reply bar,
// `✎ editing your message (Esc cancels)`, the tail whole, the rest cut at
// the width with the reply bar's rule.
func (m *Shell) editBar(w int) line {
	return m.asideBar(w, m.editBarLead()+"editing your message")
}

// asideBar draws the bar of what set the draft aside: text, then
// ` (Esc cancels)`.
func (m *Shell) asideBar(w int, text string) line {
	tail := sanitize.StringWidth(replyTail)
	if sanitize.StringWidth(text) > max(w-tail, 0) {
		text = cutCells(sanitize.Line(text), max(w-tail, 0), m.glyphs().ell).String()
	}
	full := cutCells(sanitize.Line(text+replyTail), w, "")
	return line{{text: full, rendered: true, sgr: ansi.Style{}.Faint().Italic(true)}}.fit(w)
}

// has reports that server s's latest server frame lists capability c
// (§3.1: each frame replaces the last): false before the first one. The
// keys and the help both ask it (B1, B14).
func (s *server) has(c string) bool { return s.hasStatusKnown && slices.Contains(s.caps, c) }

// selEditable is `e` on a selected item that is a message of the room's
// view (B1): a notice and the state rows are none.
func (m *Shell) selEditable() *item {
	it := m.selItem()
	if it == nil || !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 {
		return nil
	}
	return it
}

// streams reports a message whose latest snapshot has a live append or
// terminal embed, so an edit is refused while it lasts (DESIGN §8.6). An
// append embed is removed when its text ends (§4.8.5); a terminal embed
// stays, with the kept output in place of its url once the output ends
// (§4.8.6): it is live while it has its url, and refused too while it
// waits for its writer (neither url nor output, B1). An upload does not
// count.
func streams(b *proto.Body) bool {
	if b == nil {
		return false
	}
	embeds, _ := b.Embeds.Get()
	for _, raw := range embeds {
		var e struct {
			Kind   string  `json:"kind"`
			URL    *string `json:"url"`
			Output *string `json:"output"`
		}
		_ = proto.Unmarshal(raw, &e) // best effort: a bad embed has no kind
		if e.Kind == "append" || e.Kind == "terminal" && (e.URL != nil || e.Output == nil) {
			return true
		}
	}
	return false
}

// editRefusal is why `e` does not edit the message of item it (B1), ""
// when it may: the first match wins. editKey and a failed save's `e edit
// again` both ask it, so a refusal changes nothing in either.
func (m *Shell) editRefusal(it *item) string {
	switch {
	case it.row.Msg.Deleted:
		return "can't edit a deleted message"
	case it.userID == "" || it.userID != m.youIn(m.cur):
		// N175: your own messages only; the server's denied is the
		// other path.
		return "can't edit someone else's message"
	}
	s := m.current()
	switch {
	case s == nil || !s.hasStatusKnown: // no server frame yet
		return "not connected yet"
	case !s.has("edit"):
		return "this server doesn't allow editing"
	case streams(it.m.Body):
		return "still streaming; edit when it ends"
	}
	// M3.5a3 (B11): a delete of it that is pending, as `d` refuses one
	// being edited (B1), or failed after a write with no usable answer
	// (Expired, InvalidReply, OtherUser when it may have run: MayBePosted). An
	// edit behind a pending one could only fail; after one whose answer
	// was lost, it could save over a tombstone the client never got
	// (N171), until the delete is discarded.
	why := ""
	for _, e := range m.saveEntries(m.cur.srv, it.row.Msg.ID, client.SaveDelete) {
		switch {
		case e.State != client.Failed:
			return "still deleting this message"
		case e.MayBePosted:
			why = "may be deleted already — x discards the delete first"
		}
	}
	return why
}

// editBusy is `e`, `r` or `t` with an edit or a thread's title open (B1:
// each refusal has its words): one at a time, ended by Enter or Esc.
func (m *Shell) editBusy() tea.Cmd {
	what := "edit"
	if m.edit.thread {
		what = "thread title" // M3.7a2, B13
	}
	return m.say("finish or Esc the "+what+" first", stWarn)
}

// saveEntries are server i's outbox entries that are saves of message id
// of one of the kinds, in the order made.
func (m *Shell) saveEntries(i int, id store.LogID, kinds ...client.SaveKind) []client.OutboxEntry {
	var out []client.OutboxEntry
	for _, e := range m.servers[i].outbox {
		if sv := e.Save; sv != nil && slices.Contains(kinds, sv.Kind) && sv.Message == id {
			out = append(out, e)
		}
	}
	return out
}

// editWhy is why `e` does not open the EDIT mode on item it (B1, B2), ""
// when it may, and the message's failed edits it would act on: the
// refusals of editRefusal, then a save that is pending. A pending save is
// no failed one. Up with up_edits_last asks it too (M3.5a3, B10).
func (m *Shell) editWhy(it *item) (why string, saves []client.OutboxEntry) {
	if why := m.editRefusal(it); why != "" {
		return why, nil
	}
	saves = m.saveEntries(m.cur.srv, it.row.Msg.ID, client.SaveEdit)
	for _, e := range saves {
		if e.State != client.Failed {
			return "still saving your edit", nil
		}
	}
	return "", saves
}

// editKey is `e` on a selected item that is no outbox row (B1, B2): it
// opens the EDIT mode on your message, or says why not. The first match
// wins, and a refusal changes nothing else.
func (m *Shell) editKey() tea.Cmd {
	it := m.selEditable()
	if it == nil {
		return nil
	}
	if m.edit != nil {
		return m.editBusy()
	}
	why, saves := m.editWhy(it)
	if why != "" {
		return m.say(why, stWarn)
	}
	if m.reading() {
		// M3.10k2, B6: opened while not live, Enter then refuses.
		if cmd, no := m.joinStopped(m.cur, gaEditSave); no {
			return cmd
		}
	}
	return m.openEdit(it, saves)
}

// openEdit opens the EDIT mode on the message of item it, which editWhy
// allows: after a failed edit of it, as that row's `e edit again` (B2).
func (m *Shell) openEdit(it *item, saves []client.OutboxEntry) tea.Cmd {
	if n := len(saves); n > 0 {
		return m.saveAgain(saves[n-1], it)
	}
	text, _ := bodyText(it.m.Body)
	return m.startEdit(it, text, it.row.Msg)
}

// upEdit is Up in an empty input with up_edits_last (M3.5a3, B10): it acts
// on your newest row of the loaded view, tombstones, saves and reactions
// skipped: an unsent post is edited and resent as `e` on its row does, a message as
// `e` does; a posted row the view lacks is one `e` offers nothing on. It
// says whether it did: with no such row, one `e` would refuse, or a row
// the input's `↑ retry or discard` hint points at, Up enters selection
// mode as now, saying nothing.
func (m *Shell) upEdit() (tea.Cmd, bool) {
	if !m.opts.UpEditsLast || m.edit != nil || m.welcome || m.top() != modeInput {
		return nil, false
	}
	if m.outAttention() {
		// The input's hint says `↑ retry or discard`: Up selects the row
		// that needs you, as the hint promises.
		return nil, false
	}
	you := m.youIn(m.cur)
	items := m.items()
	for k := len(items) - 1; k >= 0; k-- {
		it := &items[k]
		if o := it.out; o != nil {
			if o.sent {
				return nil, false // posted, the view lacks it: `e` offers nothing
			}
			if o.e.Save != nil || o.e.React != nil || isCommandEntry(o.e) {
				continue
			}
			if !o.edit {
				return nil, false // written, no answer: `e` is not offered
			}
			return m.editRow(o), true
		}
		if !it.message() || it.row.Kind != store.RowMessage || it.row.Msg.ID == 0 || it.row.Msg.Deleted || it.userID == "" || it.userID != you {
			continue
		}
		why, saves := m.editWhy(it)
		if why != "" || m.reading() && (m.signedOff(m.cur, gaEditSave) || m.lacksRooms(m.cur.srv)) {
			return nil, false
		}
		return m.openEdit(it, saves), true
	}
	return nil, false
}

// cleanLoad is a message's text as the EDIT mode puts it into the input
// (B3; fix-edit-load-keeps-tabs F1): only removals, so that a save writes
// nothing the user did not type. Tabs stay; the input draws them (F3).
func cleanLoad(text string) []rune { return []rune(sanitize.Load(text)) }

// cleanDraftText is a text as a draft takes it (S-M11): through Block and
// the input's cleaning, for the text of a save, pending or failed, that
// goes into the input as a draft and not as an edit (saveToDraft, B12): a
// tab it holds becomes a space, as in any draft (F4).
func cleanDraftText(text string) []rune {
	return []rune(cleanTyped(sanitize.Block(text).String()))
}

// oneLineEnd turns each line end Load turns into \n (\r\n, a lone \r,
// U+2028, U+2029) into \n, as Load does. The pane draws \r\n, U+2028 and
// U+2029 as breaks; a lone \r it does not show (Block removes it), but the
// input shows it as a break, so no hidden text is removed.
var oneLineEnd = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

// startEdit opens the EDIT mode on the message of item it with text as the
// source (B3) and base as the snapshot its save is judged against (B8); a
// text the input cannot hold is refused. The message's own text is what
// an unchanged one is told by (B7).
func (m *Shell) startEdit(it *item, text string, base store.Message) tea.Cmd {
	back := cleanLoad(text)
	if len(back) > maxDraft {
		return m.say("too long to edit here", stWarn)
	}
	cur, md := bodyText(it.m.Body)
	var note tea.Cmd
	if string(back) != oneLineEnd.Replace(text) {
		// F2: the load removed or changed something other than a line
		// end (each of which the input shows as a break); say so once.
		note = m.say("hidden characters removed", stWarn)
	}
	m.edit = &editDraft{base: base, loaded: string(cleanLoad(cur)), aside: draftState{m.draft, m.back, m.reply, nil},
		peek: m.reading(), user: m.servers[m.cur.srv].youID, markdown: md, formatLog: it.row.Msg.Log}
	if m.reading() {
		// Its name, for the words when a sign-out takes the room's row.
		m.edit.room = m.roomName(m.cur.srv, m.cur.id)
	}
	m.draft, m.back, m.inTop, m.reply = slices.Clone(back), 0, 0, nil
	m.walk = histWalk{}
	m.comp.closed = false
	m.toInput()
	return note
}

// saveAgain is `e edit again` on a save's row, or `e` on a message with a
// failed save (B2, B11): the failed save is discarded and the EDIT mode
// opens on the message's current text after a change meanwhile, on the
// failed text otherwise. it is the message's item, nil for a save whose
// message the view lacks (B12): the text goes into the input as a draft.
func (m *Shell) saveAgain(e client.OutboxEntry, it *item) tea.Cmd {
	if m.edit != nil {
		return m.editBusy()
	}
	sv := e.Save
	i := m.cur.srv
	if it == nil {
		it = m.itemOf(sv.Message)
	}
	if it == nil || e.State != client.Failed {
		// B12: no message in the view to edit (or a save at the room's
		// bottom that is still pending): the text back into the input as
		// a draft, as `e` on an unsent post does.
		return m.saveToDraft(e)
	}
	// B1: what refuses `e` on the message refuses it here, before the
	// failed save is discarded.
	if why := m.editRefusal(it); why != "" {
		return m.say(why, stWarn)
	}
	if m.reading() {
		if cmd, no := m.joinStopped(m.cur, gaEditSave); no { // M3.10k2, B6
			return cmd
		}
	}
	// Your failed text keeps the base it was written against, so a change
	// made since is still told as changed meanwhile (found by the second
	// code review); after a change meanwhile, the current text and its
	// snapshot.
	text, base := sv.Text, it.row.Msg
	if b, ok := m.servers[i].saveBases[e.Key]; ok {
		base = b
	}
	if e.Failure != nil && e.Failure.Cause == client.Changed {
		text, _ = bodyText(it.m.Body)
		base = it.row.Msg
	}
	if len(cleanLoad(text)) > maxDraft {
		return m.say("too long to edit here", stWarn)
	}
	d, ok := m.discardPost(i, e.Key)
	if !ok {
		return nil
	}
	m.dropOut(i, e.Key)
	cmd := m.startEdit(it, text, base)
	if w := m.saveMayHave(d); w != "" {
		return m.say(w, stWarn)
	}
	return cmd
}

// saveMayHave is the warning for a save discarded by `e` that the server
// may have saved, or may still save (as editRow's for a post; N4): ""
// when it cannot have.
func (m *Shell) saveMayHave(e client.OutboxEntry) string {
	if may := m.mayWords(e); may != "" {
		return may + ": check the message before saving again"
	}
	return ""
}

// itemOf is the room's item of message id; nil when the view lacks it.
func (m *Shell) itemOf(id store.LogID) *item {
	for _, it := range m.items() {
		if it.message() && it.row.Kind == store.RowMessage && it.row.Msg.ID == id {
			return &it
		}
	}
	return nil
}

// saveToDraft is `e` on a save's row whose message the view lacks (B12):
// the save leaves the outbox and its text goes into the input before the
// draft, as editRow does an unsent post's.
func (m *Shell) saveToDraft(e client.OutboxEntry) tea.Cmd {
	back := []rune(typedPost(string(cleanDraftText(e.Save.Text)))) // message text: Enter posts it as one
	join := back
	if len(m.draft) > 0 {
		join = append(append(slices.Clip(back), '\n'), m.draft...)
	}
	if len(join) > maxDraft {
		return m.sayErr("no room in the input for it: x discards it")
	}
	i := m.cur.srv
	d, ok := m.discardPost(i, e.Key)
	if !ok {
		return nil
	}
	m.dropOut(i, e.Key)
	m.draft, m.inTop = join, 0
	m.setPos(len(back))
	m.toInput()
	if w := m.saveMayHave(d); w != "" {
		return m.say("back in the input; "+w, stWarn)
	}
	return nil
}

// cancelEdit is Esc in the EDIT mode (B6), or with a thread's title open
// (M3.7a2, B9): the draft and its reply come back. It says whether there
// was either.
func (m *Shell) cancelEdit() bool {
	if !m.asideOpen() {
		return false
	}
	if m.edit.thread {
		m.userMoved() // M3.7a2, B18: also when nothing changes in the input
	}
	m.endEdit()
	return true
}

// endEdit puts the room's draft and its reply back, the input in INSERT
// (B5).
func (m *Shell) endEdit() {
	a, thread, closed := m.edit.aside, m.edit.thread, m.edit.closed
	m.draft, m.back, m.reply, m.edit = a.text, a.back, a.reply, nil
	m.inTop = 0
	m.walk = histWalk{}
	m.comp.closed = false
	if thread {
		// M3.7a2, B6: the draft that comes back was not typed, so no popup
		// opens on it. A `/` line's stays closed if it was closed at `t`
		// (M3.1c1, B7); else it waits for typing or Tab, until another draft
		// is put in the input (compUntyped).
		m.compUntyped()
		if s := m.commandSet(); s.ok {
			m.comp = completion{kind: s.kind, start: s.start, prefix: s.prefix, draft: m.comp.draft, closed: closed, waiting: true}
			m.compPut(s, s.typedRow())
		}
	}
}

// saveEdit is Enter in the EDIT mode (B7, B8, B9): the text is the
// message's new text, whatever it starts with.
func (m *Shell) saveEdit() tea.Cmd {
	e := m.edit
	text := strings.TrimRight(string(m.draft), "\n")
	if text == strings.TrimRight(e.loaded, "\n") {
		m.endEdit() // B7: unchanged sends nothing
		return nil
	}
	if strings.TrimSpace(text) == "" {
		return m.say("empty"+m.glyphs().dash+"d in SELECT mode deletes it", stWarn)
	}
	if !m.reading() {
		return m.postEdit()
	}
	// M3.10k2, B1, B6: in a room open to read it joins first, and asks.
	if m.editGone() {
		return m.say(editDeleted, stWarn)
	}
	if cmd, no := m.joinRefusal(m.cur, gaEditSave); no {
		return cmd
	}
	asked := func() tea.Cmd {
		switch {
		case !m.editing():
			return nil
		case m.editGone():
			return m.say(editDeleted, stWarn)
		}
		return m.postEdit()
	}
	if m.asksJoin(m.cur) {
		m.askJoin(m.cur, joinEdit, gaEditSave, asked)
		return nil
	}
	return m.postEdit()
}

// editDeleted refuses the edit of a message the view shows deleted.
const editDeleted = "can't edit a deleted message"

// editMarkdown reports whether the edited message is markdown. A save sends
// the format of the latest snapshot held, and the pane draws by it, so one
// that another client changed meanwhile is read again, once.
func (m *Shell) editMarkdown() bool {
	e := m.edit
	if r := m.heldRow(m.cur, e.base.ID); r != nil && !r.Msg.Deleted && r.Msg.Log != e.formatLog {
		var pm proto.Message
		_ = proto.Unmarshal(r.Msg.Raw, &pm) // as viewItems reads it
		_, e.markdown = bodyText(pm.Body)
		e.formatLog = r.Msg.Log
	}
	return e.markdown
}

// editGone reports the edit's message deleted in the room's view.
func (m *Shell) editGone() bool {
	r := m.heldRow(m.cur, m.edit.base.ID)
	return r != nil && r.Msg.Deleted
}

// postEdit puts the edit into the outbox, joining first in a room open to
// read, or says why not and keeps it.
func (m *Shell) postEdit() tea.Cmd {
	e := m.edit
	text := strings.TrimRight(string(m.draft), "\n")
	i, room := m.cur.srv, m.cur.id
	s := &m.servers[i]
	base, joins := e.base, m.reading()
	if joins {
		// The room asked about: a failed save's base may be of the room the
		// message was in before a move.
		base.RoomID = room
	}
	if m.refused(s, gaEditSave) {
		return m.sayErr(s.name().String() + " is not signed in: nothing saved")
	}
	text = sanitize.Outgoing(text)
	// N174: the mentions are those of the new text, by the rule of a post
	// (B8) but for the format, which is the message's (N202), replacing the
	// snapshot's; an empty list removes them.
	mentions := m.sentMentions(i, room, text, m.draftMarkdown())
	if mentions == nil {
		mentions = []string{}
	}
	var key uint64
	var err error
	switch {
	case joins && m.editJoin != nil:
		key, err = m.editJoin(i, base, text, &mentions)
	case joins && s.session != nil:
		key, err = s.session.EditMessageJoining(base, text, &mentions)
	case m.editSave != nil:
		key, err = m.editSave(i, base, text, &mentions)
	default:
		key, err = s.session.EditMessage(base, text, &mentions)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not saved: " + err.Error())
	}
	if s.saveBases == nil {
		s.saveBases = map[uint64]store.Message{}
	}
	s.saveBases[key] = base
	if joins {
		m.noteJoinName(i, room)
		m.noteAgreed(i, key, room)
	}
	// B9: the saved text is not added to the input history.
	m.endEdit()
	return nil
}

// saveRowOf is the row of a save, entry e of server i (B10, B11), as
// outRowOf gives a post's: its words, style and the keys it offers.
func (m *Shell) saveRowOf(i int, e client.OutboxEntry, now time.Time, o outRow) outRow {
	if e.Save.Kind == client.SaveDelete || e.Save.Kind == client.SaveMove {
		return m.deleteRowOf(i, e, now, o) // M3.5a3, B5-B7; M3.5a4, B6-B8
	}
	g := m.glyphs()
	s := &m.servers[i]
	keys := func(k ...string) string {
		var short []string
		for _, s := range k {
			short = append(short, s[:1])
		}
		o.short = strings.Join(short, " ")
		return strings.Join(k, g.sep)
	}
	waiting := e.RetryAt.After(now)
	held, gone := m.saveMsg(i, e)
	switch {
	case e.State == client.Failed:
		o.st, o.attention = stFailed, true
		f := e.Failure
		cause := client.FailCause(0)
		if f != nil {
			cause = f.Cause
		}
		switch {
		case cause == client.Changed && gone:
			// N171: a save never brings a deleted message back.
			o.words = "failed: deleted meanwhile"
			o.keys = keys("x discard")
		case cause == client.Changed:
			o.edit = true
			o.keys = keys("e edit again", "x discard")
			o.words = m.failWords(e) + g.dash + o.keys
		case cause == client.NoEdit || cause == client.Unavailable:
			o.words = m.failWords(e)
			o.keys = keys("x discard")
		default:
			r, other := "R retry", false
			if cause == client.OtherUser && s.youID != "" && f.MadeAs != s.youID {
				r, other = "R send as @"+sanitize.Ident(s.youID).String(), true
			}
			o.words = m.saveFailWords(i, e)
			o.retry = true
			switch {
			case m.retryBlocked(i, e):
				// R would send a delete made as another user again (B4).
				o.retry, o.edit = false, !other
				o.keys = keys("x discard", "e edit again")
				if other {
					o.keys = keys("x discard")
				}
			case other:
				// Under the message, it is the other user's now: `e edit
				// again` could only refuse (B1), so the row does not offer
				// it. At the room's bottom, B12's `e edit` follows.
				o.keys = keys(r, "x discard")
			case waiting:
				o.edit = true
				o.keys = keys("x discard", "e edit again", "R "+m.untilWords(e.RetryAt, now))
			default:
				o.edit = true
				o.keys = keys(r, "x discard", "e edit again")
			}
		}
	case e.Joining:
		o.words = "joining " + m.joinedName(i, entryRoom(e)).String() + g.ell // M3.10k2, B13
		o.keys = keys("x discard")
	case waiting:
		o.words, o.st = "rate limited"+g.dash+"sending again "+m.untilWords(e.RetryAt, now), stWarn
		o.keys = keys("x discard")
	case e.Stalled:
		o.words, o.st, o.retry, o.attention = "no reply yet", stWarn, true, true
		o.keys = keys("R retry", "x discard")
	default:
		// Queued, held behind an unsent post, written: the server's text
		// stays until its snapshot (B10).
		o.words = "saving" + g.ell
		if e.State == client.Queued && s.state != client.Live && s.state != client.Listing {
			o.words += " (offline)"
		}
		o.keys = keys("x discard")
	}
	if !held && !o.edit {
		// B12: at the room's bottom, `e` puts the text into the input as a
		// draft, whatever the row's state.
		o.edit = true
		o.keys += g.sep + "e edit"
		o.short += " e"
	}
	return o
}

// saveFailWords say why the save e of server i failed; a refused join as a
// post's row words it (M3.10k2, B11).
func (m *Shell) saveFailWords(i int, e client.OutboxEntry) string {
	if f := e.Failure; f != nil && f.Cause == client.JoinRefused {
		return "could not join " + m.joinedName(i, entryRoom(e)).String() + ": " + m.joinWhy(f.Err)
	}
	return m.failWords(e)
}

// saveMsg reports whether the room's view holds the message of save e
// (its row under the message, B10; at the room's bottom otherwise, B12),
// and whether as a tombstone (a change meanwhile that deleted it, B11).
func (m *Shell) saveMsg(i int, e client.OutboxEntry) (held, gone bool) {
	r := m.heldRow(m.postRoom(i, entryRoom(e)), e.Save.Message)
	return r != nil, r != nil && r.Msg.Deleted
}
