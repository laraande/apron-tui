package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The server commands' rows (docs/DESIGN.md §5.4, §8.7; slice M3.1b2, B2,
// B3, B5, B6, B9, B10): a command waits in the outbox with a row like a
// post's (outbox.go); on its result the row becomes a dim echo of the line
// in its room, and an error result goes on the echo's last line. A command
// with no room has no row and no echo: the status bar says what happens
// to it.

// helpKeysLine is the local line that follows /help's answer (B10).
const helpKeysLine = "apron-tui keys: /keys (or Esc, then ?)"

// cmdNote is where a command's echo goes: the key it sorts at, taken when
// the command was queued (B5): after the newest message the room had, or
// at the client's time when that is later, as a notice's (itemKey); none
// for a command with no room (B9). unsaved: the input history did not
// save its line (no user_id known yet).
type cmdNote struct {
	key     itemKey
	unsaved bool
	name    bool        // a name write's (slice M3.1b3)
	create  bool        // a create's (slice M3.2a2)
	change  *roomChange // a /rename or /topic (slice M3.2a3)
	member  *memberNote // an /invite or /remove (slice M3.2a4)
	private bool        // asked for as private: a /create-private's, or a /thread's (M3.7a1)
	quiet   bool        // a join whose room opened before its answer: no `joined` (M3.1d4, B10)
	join    string      // the room_id a join is of (slice M3.10i, B18)
	// bar is the waiting text said for the write (`joining #lab…`), which
	// goes when the write is refused.
	bar    *barNotice
	open   bool // sent from a room open to read (slice M3.10i)
	needed bool // it failed or stalled: it keeps its row (noteNeedy)
	rowed  bool // a new thread that waited: it keeps its row (noteWaiting)
	// room is how the log names its room, taken when the command was
	// queued (M3.1b4, B1); answer is what the server said while it was
	// written (B5, B6, B8).
	room   sanitize.Safe
	answer cmdAnswer
	thread bool // a /thread's (M3.7a1)
	// from is the room a new thread was typed in, whose pane has its row
	// while the room it is made under is not joined or open (rowRoom).
	from string
	// link: the reply a thread made by `t` opens with (M3.7a4, B2).
	link *replyDraft
}

// echoNote is a command that ended, as its room shows it: in memory only,
// gone after a restart (B5).
type echoNote struct {
	key  itemKey
	at   time.Time
	text string // the line as typed, every line of it
	err  string // the error's message, sanitized and cut; "" for none
}

// noteCommand remembers where command key of server i, sent for c, puts
// its echo, and whether the history saved its line.
func (m *Shell) noteCommand(i int, key uint64, c client.Command, saved bool) {
	s := &m.servers[i]
	if s.cmds == nil {
		s.cmds = map[uint64]cmdNote{}
	}
	n := cmdNote{unsaved: !saved, room: m.logRoom(i, c.RoomID), open: m.peeking(roomRef{i, c.RoomID})}
	if c.RoomID != "" { // B9: no echo without a room
		m.seq++
		n.key = itemKey{m.noticeAfter(m.paneOf(m.postRoom(i, c.RoomID))), m.seq, 0}
	}
	s.cmds[key] = n
}

// noticeAfter is the key id a notice made now gets in p's room: after the
// newest message it has, or the client's time when that is later.
func (m *Shell) noticeAfter(p *paneData) store.LogID {
	after := store.LogID(m.clock().UnixMilli())
	if p.view != nil {
		for _, r := range p.view.Rows {
			if r.Kind == store.RowMessage {
				after = max(after, r.Msg.ID)
			}
		}
	}
	return after
}

// ownError reports an end with the client's own error, for a command never
// written to a server without the command capability (N146), not the
// server's answer.
func ownError(e *proto.Error) bool {
	return e != nil && e.Code == 0 && e.Message == client.ErrNoCommands
}

// errWords are an error's message as drawn: sanitized and cut (S-M11); a
// server that sent none gets the error's name or number.
func (m *Shell) errWords(e *proto.Error) string {
	if msg := m.serverText(e.Message); msg != "" {
		return msg
	}
	if n := e.Name(); n != "" {
		return n
	}
	return fmt.Sprintf("error %d", e.Code)
}

// commandDone applies the end of command d of server i: its echo in its
// room, or for a command with no room the status bar (B5, B6, B9, B10).
func (m *Shell) commandDone(i int, d client.CommandDone) tea.Cmd {
	s := &m.servers[i]
	note, known := s.cmds[d.Key]
	delete(s.cmds, d.Key)
	if d.Command.RoomID == "" && !ownError(d.Err) {
		// N145: the server answered a roomless command, after the answers
		// of those written before it; one ended never written (the
		// client's own error, N146) says nothing of them.
		s.roomlessHeld = false
	}
	if key, ok := s.roomHeld[d.Command.RoomID]; ok && d.Key > key && !ownError(d.Err) {
		// N145: likewise for a room, once a command sent after the one d
		// or e ended is answered; an older one's end says nothing of it.
		delete(s.roomHeld, d.Command.RoomID)
	}
	words := ""
	if d.Err != nil {
		words = m.errWords(d.Err)
	}
	// M3.1b4, B2: its entry in the server's log, also with no room.
	if d.Err != nil {
		m.logCommand(i, note, d.Command, m.glyphs().dash+words, stWarn)
	} else {
		m.logCommand(i, note, d.Command, "", stPlain)
	}
	ref := m.postRoom(i, d.Command.RoomID)
	if d.Command.RoomID == "" || m.viewRoom(ref) == nil || m.openRoomClosed(i, note, d.Command.RoomID) {
		// B9: it has no row and no echo. One sent from a room open to read
		// that was closed since (M3.10i) has no echo either: another room
		// would show it. When that one has a row: closedWaiting.
		text := m.glyphs().prompt + m.oneLine(d.Command.Text)
		if d.Err != nil {
			return m.say(text+m.glyphs().dash+words, stWarn)
		}
		return m.say(text, stPlain)
	}
	p := m.paneOf(ref)
	if !known {
		m.seq++
		note = cmdNote{key: itemKey{m.noticeAfter(p), m.seq, 0}}
	}
	p.echoes = append(p.echoes, echoNote{key: note.key, at: m.clock(), text: d.Command.Text, err: words})
	if len(p.echoes) > maxNotices {
		p.echoes = p.echoes[1:]
	}
	p.dirty = true
	// M3.7a2, B17: a line never goes into a thread's title, but into the
	// draft it set aside.
	// M4.1a2, B14: likewise never into the command line.
	into, reply := &m.draftText, &m.reply
	switch {
	case m.titling():
		into, reply = &m.edit.aside.text, &m.edit.aside.reply
	case m.slash != nil:
		into, reply = &m.slash.aside.text, &m.slash.aside.reply
	}
	lineElsewhere := m.slash != nil && m.draftAt != ref
	if d.Err != nil && ref == m.cur && !lineElsewhere && len(into.draft) == 0 && !d.OtherUser {
		// B6, UX-10: with the input empty the line goes back into it; a
		// draft there is left as it is. S-M11: through Block and cleanTyped.
		// Not another user's (refused after the connection changed user):
		// Enter would run it as this one.
		// M3.4a1 (B12, spec 4.1): its reply_to comes back with it, as `e`
		// brings back a post's; an empty draft that replies to a message
		// meanwhile, another one or one the command had no reply to, is
		// left as it is.
		r := m.entryReply(i, client.OutboxEntry{Key: d.Key, Method: proto.MethodCommand, Command: d.Command})
		if *reply == nil || r != nil && (*reply).id == r.id {
			into.replaceText([]rune(cleanTyped(sanitize.Block(d.Command.Text).String())))
			if into == &m.draftText {
				m.inTop = 0
			}
			if r != nil && *reply == nil {
				*reply = r
			}
		}
	}
	if strings.TrimSpace(d.Command.Text) == "/help" {
		// B10: after the answer, or the error, the way to the keys' help.
		m.addOwn(ref, helpKeysLine, false, false)
	}
	return nil
}

// commandsFailed says, for each command with no room, each name write
// (slice M3.1b3, B1), each leave and each join (M3.1d2, M3.1d3), each
// create (M3.2a2, B10), each change of a room (M3.2a3, B12) and each add or
// remove of someone (M3.2a4, B10), in
// server i's outbox that failed since prev, the outbox before this event (M3.1b2's B3 kinds), its
// words in the status bar, and discards it, out of the outbox too, so it
// no longer counts as unsent: it has no row to act on, and would hold its
// queue (B9). One ended by its third retry_after, but a command, is said in a
// refusal's box instead (refuseRateLimited). One with no answer for client.StalledAfter while the server
// was heard since its write (Sending, Stalled and HeardSince, not so in
// prev) ends the same way, with the words `dropped, no reply in 30 s; the
// server may still do it` (fix-stalled-command-no-row, F1-F5, F7): it has
// no row to retry or discard either. Stalled alone drops nothing (F8): on a
// link that died silently the entry waits for the dead-link check, then is
// sent again under its id after the reconnect (N4). One said and dropped is
// not said again; one the session ended meanwhile is not said. N145: the
// link from roomless notices to a dropped command ends at the drop, and
// holdLink says whether the next one's is held; N142: a dropped name write no
// longer waits, so a /nick of the name held is "already" so.
func (m *Shell) commandsFailed(i int, prev []client.OutboxEntry) []tea.Cmd {
	var cmds []tea.Cmd
	s := &m.servers[i]
	for k := range s.saidDropped {
		if !slices.ContainsFunc(s.outbox, func(e client.OutboxEntry) bool { return e.Key == k }) {
			delete(s.saidDropped, k)
		}
	}
	for _, e := range slices.Clone(s.outbox) {
		if !(isNickEntry(e) || isLeaveEntry(e) || isJoinEntry(e) || isCreateEntry(e) || isChangeEntry(e) || isMemberEntry(e) || isCommandEntry(e) && e.Command.RoomID == "") {
			continue
		}
		stall := e.State == client.Sending && e.Stalled && e.HeardSince
		if e.State != client.Failed && !stall {
			continue
		}
		if slices.ContainsFunc(prev, func(o client.OutboxEntry) bool {
			return o.Key == e.Key && (o.State == client.Failed || stall && o.Stalled && o.HeardSince)
		}) {
			continue // said already
		}
		if s.saidDropped[e.Key] {
			// Said and dropped already, listed again by an event in
			// flight: out of the shell's outbox again, so it counts as
			// unsent no more, and not said again.
			m.dropOut(i, e.Key)
			continue
		}
		failed := strings.TrimPrefix(m.failWords(e), "failed: ")
		if stall {
			failed = stalledWords
		}
		words := failed
		// Read before dropOut, which forgets it: its answer goes on the entry.
		note := s.cmds[e.Key]
		if d, ok := m.discardPost(i, e.Key); ok {
			m.holdLink(i, d) // N145: its answer may still come
			m.dropOut(i, e.Key)
		} else {
			// The session holds it no more and the shell never said it
			// (one it said is in saidDropped): the session ended it
			// meanwhile, answered late or failed with N146's late
			// error. Its end comes in the next event, its note kept.
			continue
		}
		if s.saidDropped == nil {
			s.saidDropped = map[uint64]bool{}
		}
		s.saidDropped[e.Key] = true
		if !stall && e.Failure != nil && e.Failure.Cause == client.RateLimited && !isCommandEntry(e) {
			m.refuseRateLimited(i, e, note)
			delete(s.cmds, e.Key)
			continue
		}
		line := e.Command.Text
		switch {
		case isNickEntry(e):
			line = "/nick " + e.Name // B1
		case isLeaveEntry(e):
			// M3.1d2, B7: the room's name as the line ran, and no log
			// entry, as a name write has none.
			line = "/leave " + m.leaveName(i, e.Room, note)
		case isJoinEntry(e):
			// M3.1d3, B9: as a leave's.
			line = "/join " + m.leaveName(i, e.Room, note)
			m.joinFailed(i, e.Key) // M3.1d4, B9
		case isCreateEntry(e):
			// M3.2a2, B5: the title as typed; no log entry. A create with
			// a parent is a /thread's (M3.7a1, B6).
			switch {
			case e.Room != "" && e.Fields.Title != nil:
				// Cut as /rename's (changeLine), so the bar shows the words.
				line = "/thread " + m.cutWords(*e.Fields.Title).String()
			case e.Private:
				line = "/create-private " + m.leaveName(i, e.Room, note)
			default:
				line = "/create " + m.leaveName(i, e.Room, note)
			}
			m.joinFailed(i, e.Key)
			words = m.lostReplyWords(e, failed)
		case isChangeEntry(e):
			// M3.2a3, B12: as typed; no log entry, and a failure of the
			// server's version words itself.
			line = m.changeLine(e)
			words = m.changeFailedWords(s, e, failed)
		case isMemberEntry(e):
			// M3.2a4, B10: as typed, the ID cut; no log entry, and a
			// failure of the server's version words itself.
			line = m.memberLine(e, note.member)
			words = m.memberFailedWords(s, e, failed)
		default:
			// M3.1b4, B2: a command with no room that fails gets its entry
			// now; B4: a name write gets none.
			end := "failed: " + failed
			if stall {
				end = stalledLog
			}
			m.logCommand(i, note, e.Command, m.glyphs().dash+end, stWarn)
		}
		delete(s.cmds, e.Key)
		if !note.unsaved {
			words += "; it is in the input history"
		}
		sep := " failed: "
		if stall {
			sep = ": "
		}
		cmds = append(cmds, m.say(m.oneLine(line)+sep+words, stWarn))
	}
	return cmds
}

// refuseRateLimited is the refusal of rowless write e of server i, ended by
// its third retry_after.
func (m *Shell) refuseRateLimited(i int, e client.OutboxEntry, note cmdNote) {
	m.endWaiting(note)
	switch {
	case isNickEntry(e):
		m.refuse("name not changed", "/nick "+e.Name, rateLimitedWords)
	case isLeaveEntry(e):
		m.refuse("not left: "+m.leaveName(i, e.Room, note), "", rateLimitedWords)
	case isJoinEntry(e):
		m.joinFailed(i, e.Key)
		m.refuse("not joined: "+m.leaveName(i, e.Room, note), "", rateLimitedWords)
	case isCreateEntry(e):
		m.joinFailed(i, e.Key)
		name := m.leaveName(i, e.Room, note)
		if e.Room != "" && e.Fields.Title != nil {
			name = m.cutWords(*e.Fields.Title).String()
			if note.room.Width() > 0 {
				name = note.room.String()
			}
		}
		m.refuse("not created: "+name, "", rateLimitedWords)
	case isChangeEntry(e):
		name := note.room.String()
		if name == "" {
			name = m.roomName(i, e.Room).String()
		}
		m.refuseChange(e.Fields.Title != nil, name, rateLimitedWords)
	case isMemberEntry(e):
		n, room := note.member, note.room.String()
		if n == nil {
			n = &memberNote{add: e.Method == proto.MethodRoomJoin, user: m.cutWords(e.User).String()}
			room = m.roomName(i, e.Room).String()
		}
		m.refuseMember(n, room, rateLimitedWords)
	}
}

// lostReplyWords are failed, the reason rowless entry e failed, with `it
// may have <did> already` first when a write of it may have run with no
// usable answer (N4, N114): the status bar cuts a long line at its end.
// Any other failure's words are returned as they are, NoRoomsCapability's
// too, which say it last (N146).
func (m *Shell) lostReplyWords(e client.OutboxEntry, failed string) string {
	if f := e.Failure; f != nil && e.MayBePosted {
		switch f.Cause {
		case client.Expired, client.InvalidReply, client.OtherUser:
			return "it may have " + m.did(e) + " already: " + strings.TrimPrefix(failed, "may not have been sent: ")
		}
	}
	return failed
}

// stalledWords and stalledLog end a rowless entry that got no answer for
// client.StalledAfter, the server heard since: in the status bar and in
// the server's log. `dropped` first, so it shows when the bar cuts the
// line at phone width.
const (
	stalledWords = "dropped, no reply in 30 s; the server may still do it"
	stalledLog   = "dropped, no reply in 30 s"
)

// echoLines draws an echo (B5, B6) at width w: the prompt's glyph and the
// line, dim, every line of the command; an error follows the last line.
func (m *Shell) echoLines(it *item, w int) []line {
	e := it.echo
	prompt := m.glyphs().prompt
	pad := strings.Repeat(" ", sanitize.Line(prompt).Width())
	src := strings.Split(e.text, "\n")
	var out []line
	for j, t := range src {
		lead := pad
		if j == 0 {
			lead = prompt
		}
		l := line{glyph(lead, stFaint), sp(sanitize.Line(t), stFaint)}
		if j == len(src)-1 && e.err != "" {
			l = append(l, glyph(m.glyphs().dash, stFaint), glyph(e.err, stWarn))
		}
		out = append(out, l.split(w)...)
	}
	return out
}

// logRoom is how the log names room of server i for a command: its name as
// roomName gives it, cut to logRoomW cells with the ellipsis (M3.1b4, B1);
// `(no room)` for a command with none.
func (m *Shell) logRoom(i int, room string) sanitize.Safe {
	if room == "" {
		return sanitize.Line("(no room)")
	}
	return cutCells(m.roomName(i, room), logRoomW, m.glyphs().ell)
}

// logRoomW is how many cells a command's room takes in the log (B1).
const logRoomW = 24

// cutCells is t cut to at most n cells, ending in ell when it was cut; at
// a width below ell's it is cut without it, so it never passes n.
func cutCells(t sanitize.Safe, n int, ell string) sanitize.Safe {
	if t.Width() <= n {
		return t
	}
	room := n - sanitize.StringWidth(ell)
	if room < 0 {
		room, ell = max(n, 0), ""
	}
	var b strings.Builder
	w := 0
	sanitize.Clusters(t.String(), func(c string, cw int) bool {
		if w+cw > room {
			return false
		}
		b.WriteString(c)
		w += cw
		return true
	})
	return sanitize.Line(b.String() + ell)
}

// logCommand adds the entry of command c of server i, which ended, to its
// log (M3.1b4, B1, B2): `<room> › <line>`, then how it ended after ` — `
// in end (empty for a result), with the answer the server sent while it
// was written under it (B6), in style st. A note with no room name (the
// command was never noted) takes the room's name as it is now. Every part
// is sanitized (B8).
func (m *Shell) logCommand(i int, n cmdNote, c client.Command, end string, st style) {
	g := m.glyphs()
	room := n.room
	if room.String() == "" {
		room = m.logRoom(i, c.RoomID)
	}
	line := room.String() + " " + strings.TrimSpace(g.prompt) + " " + m.oneLine(c.Text) + end
	e := logEntry{at: m.clock(), text: sanitize.Line(line), st: st}
	for _, a := range n.answer.lines {
		e.under = append(e.under, logUnder{text: a, st: stNoticeText})
	}
	if n.answer.more > 0 {
		more := g.ell + " " + strconv.Itoa(n.answer.more) + " more line"
		if n.answer.more != 1 {
			more += "s"
		}
		if c.RoomID != "" && !n.answer.unshown {
			more += " in " + room.String()
		}
		e.under = append(e.under, logUnder{text: sanitize.Line(more), st: stFaint})
	}
	m.servers[i].log.add(e)
}

// cmdAnswer is what a command's linked notices said (B6, B8): the first
// answerLines lines, each sanitized, and a count of the rest. A count and
// three short texts are all it keeps, whatever the server sends.
type cmdAnswer struct {
	lines []sanitize.Safe
	more  int
	// unshown: a linked notice was in no room of the sidebar (its room
	// was left, or it had none), so the count names no room (B7).
	unshown bool
}

// answerLines is how many lines of a command's answer its entry shows (B6).
const answerLines = 3

// add takes notice msg's lines into a (B6): its text split at its line
// breaks, each through sanitize.Line; a notice with no text is one line of
// its embeds' labels, as logNoticeText gives it. Only the first
// answerLines lines are kept; the work is a pass over the text, and the
// memory is bounded.
func (a *cmdAnswer) add(msg proto.Message) {
	text, _ := bodyText(msg.Body)
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(sanitize.Line(text).String()) == "" {
		var labels []string
		for _, l := range embedLabels(msg.Body) {
			labels = append(labels, "["+l.String()+"]")
		}
		a.put(strings.Join(labels, " "))
		return
	}
	for {
		if len(a.lines) >= answerLines {
			a.more += strings.Count(text, "\n") + 1
			return
		}
		line, rest, found := strings.Cut(text, "\n")
		a.put(line)
		if !found {
			return
		}
		text = rest
	}
}

// put keeps one line, or counts it past answerLines.
func (a *cmdAnswer) put(line string) {
	if len(a.lines) < answerLines {
		a.lines = append(a.lines, sanitize.Line(line))
	} else {
		a.more++
	}
}
