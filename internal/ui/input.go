package ui

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The input (docs/DESIGN.md §8.2, §8.3; slice M2.3a, the M2.3a mockup's
// agreed options): typing, a draft per room in memory only (§4.6), the
// input growing with its text to a third of the pane, Return and Ctrl+J,
// return_key and /set return, and sending through the session's outbox
// (§5.4). The outbox's rows, its count and Ctrl+C's question are
// outbox.go's (slice M2.3b2).
//
// Each choice of the mockup is in one place here, so that it can change
// with feedback: inputShare (how far the input grows), crlfWindow, the
// texts of notes and notices (setReturn, command), and the status bar's
// words (the hints in statusbar.go).

// draftState is a room's draft while another room is current: its text
// and the cursor (draft.go).
type draftState struct {
	text  draftText
	reply *replyDraft // the draft's reply (reply.go, M3.4a1 B1)
	edit  *editDraft  // the draft is an edit of a message (edit.go, M3.5a2 B5)
}

// returnSetting is what /set return chose for this run, if anything.
type returnSetting uint8

const (
	returnFromConfig returnSetting = iota // return_key as config.toml has it
	returnCR                              // /set return cr
	returnLF                              // /set return lf
)

const (
	// crlfWindow: a \n this soon after a \r is the same key press, the
	// \r\n some terminals send for Return (docs/DESIGN.md §8.3). Both
	// arrive in one read, microseconds apart; a person cannot press
	// Ctrl+J this soon after Return.
	crlfWindow = 30 * time.Millisecond
	// inputShare: the input grows to a third of the screen's rows
	// without the status bar and the rule (the mockup: 9 rows at 30, 7
	// at 24).
	inputShare = 3
	// maxDraft bounds a draft in runes: a post's frame is at most 256 KiB
	// (P-m8), and a paste may be a whole clipboard.
	maxDraft = proto.MaxFrameSize
)

// returnLF reports whether a \n from the keyboard sends (return_key =
// "lf", or /set return lf), in a terminal without keyboard enhancements.
func (m *Shell) returnLF() bool {
	switch m.returnSet {
	case returnCR:
		return false
	case returnLF:
		return true
	}
	return m.opts.ReturnLF
}

// returnKeyName is return_key's value in effect: "cr" or "lf".
func (m *Shell) returnKeyName() string {
	if m.returnLF() {
		return "lf"
	}
	return "cr"
}

// keyEnter is Return: \r in a terminal without keyboard enhancements, or
// the Return key with them. It sends.
func (m *Shell) keyEnter() tea.Cmd {
	// key marked the press (a \n right after it is the same press).
	return m.sendDraft()
}

// keyNewline is Ctrl+J, Alt+Enter, and Shift+Enter (docs/DESIGN.md §8.3,
// line endings). Ctrl+J without keyboard enhancements is a \n: with
// return_key = "lf" it sends. One right after a \r is the same key press,
// and key drops it before it gets here.
func (m *Shell) keyNewline(k string) tea.Cmd {
	if m.titling() {
		// M3.7a2, B5: a title is one line. A \n that may be Return creates
		// the thread, as it runs a command line.
		if k == "ctrl+j" && !m.enhanced {
			return m.sendDraft()
		}
		return nil
	}
	if k == "ctrl+j" && !m.enhanced {
		if m.returnLF() {
			return m.sendDraft()
		}
		if d := string(m.draft); isCommand(d) && !strings.Contains(d, "\n") && !m.editing() {
			// A command is one line, so a \n runs it: otherwise /set
			// return lf could not be run where Return sends a \n (found
			// in the browser check of the mockup).
			return m.sendDraft()
		}
		m.typeIn("\n")
		if !m.sawCR {
			// The hint (decision 3A): until a \r arrives, or /set return.
			m.lfHint = true
		}
		return nil
	}
	m.typeIn("\n")
	return nil
}

// isCommand reports whether text is a command: it starts with one /.
func isCommand(text string) bool {
	return strings.HasPrefix(text, "/") && !strings.HasPrefix(text, "//")
}

// The words of a line that looks like a path (looksLikePath).
const (
	pathLine      = "that looks like a path: nothing sent; another / in front sends it as a message"
	pathLineShort = "a path: nothing sent"
)

// looksLikePath reports a line that starts with one / and has another / in
// its first word (pathWordOf): it is never run or sent as a command (M4.2b1,
// B23; N116). Any other / line still is, /photo.png and /My Files/a.png too.
func looksLikePath(text string) bool {
	return isCommand(text) && strings.Contains(pathWordOf(text)[1:], "/")
}

// pathWordOf is the text up to its first space, tab or line break. A space
// after a \ does not end it: rex types a dropped /My\ Files/shot.png so. Nor
// does any other white space, as a no-break space in a folder's name: a paste
// is read as a path so too (attachPaths).
func pathWordOf(text string) string {
	prev := rune(0)
	for i, r := range text {
		if r == ' ' && prev != '\\' || strings.ContainsRune("\t\n\u2028\u2029", r) {
			return text[:i]
		}
		prev = r
	}
	return text
}

// sayPathLine says that such a line is not sent; the command line, which
// sends no message, has the short words alone.
func (m *Shell) sayPathLine() tea.Cmd {
	if m.slash != nil {
		return m.say(pathLineShort, stWarn)
	}
	cmd := m.say(pathLine, stWarn)
	m.notice.short = sanitize.Line(pathLineShort)
	return cmd
}

// draftKind reports whether Enter takes d as nothing or as a command:
// sendDraft and messageDraft (typingsend.go) go by it.
func draftKind(d []rune) (blank, command bool) {
	blank = !slices.ContainsFunc(d, func(r rune) bool { return !unicode.IsSpace(r) })
	return blank, isCommand(string(d[:min(len(d), 2)]))
}

// sendDraft sends the draft to the current room through the outbox, runs
// it when it is a command, or says why not and keeps it.
func (m *Shell) sendDraft() tea.Cmd {
	if m.slash != nil {
		return m.sendSlash() // M4.1a2, B5: a command, never a message
	}
	if m.editing() {
		return m.saveEdit() // M3.5a2: Enter saves the edit; a / line is text (B9)
	}
	if m.titling() {
		return m.createFromTitle() // M3.7a2, B8: a / line is a title (B6)
	}
	text := strings.TrimRight(string(m.draft), "\n")
	blank, command := draftKind(m.draft)
	var files []*attachment
	if m.draftAt == m.cur {
		files = m.attached[m.cur] // M4.2b1
	}
	if blank {
		if i := m.signInTarget(); i >= 0 && len(m.draft) == 0 {
			// No room at all, and a server signed out: the pane says
			// Enter signs in (signin.go).
			return m.signIn(i, m.servers[i].addr)
		}
		if len(files) == 0 && m.attach == nil {
			return nil
		}
	}
	if command {
		cmd := m.command(text)
		if len(m.draft) == 0 && strings.Fields(text)[0] != "/refresh" {
			// A local command ran: the line the client took ends the
			// reply (M3.4a1, B4), but not a thread's link (M3.7a4, B4).
			// A refused one keeps its text. /refresh leaves the reply open
			// (M4.1e1, B8).
			m.reply = keptByCommand(m.reply)
		}
		return cmd
	}
	if m.attach != nil {
		m.comp.closed = true        // also through a list on a word typed in full
		return m.sayAttachLooking() // M4.2b1, B16
	}
	if len(files) > 0 {
		return m.sendAttached(files) // M4.2b1, B15
	}
	// M3.10k1, B1, B6: in a room open to read the post joins it first; not
	// live, it is refused and the draft stays. M3.10k3, B1: it asks first.
	if m.reading() {
		if cmd, no := m.joinRefusal(m.cur, gaMessage); no {
			return cmd
		}
		if m.asksJoin(m.cur) {
			m.askJoin(m.cur, joinPost, gaMessage, m.postDraft)
			return nil
		}
	}
	return m.postDraft()
}

// postDraft puts the draft, a message or a // line, into the outbox of the
// room in view, or says why not and keeps it.
func (m *Shell) postDraft() tea.Cmd {
	text := strings.TrimRight(string(m.draft), "\n")
	joins := m.reading()
	// The history saves it as typed: //x as //x (history.go, B1).
	typed := text
	text = strings.TrimPrefix(text, "/") // "//x" sends "/x"
	i, room := m.cur.srv, m.postPlace(m.cur)
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.refused(s, gaMessage) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	if noPlace(s, room) {
		return m.sayErr("no room to send to yet: nothing sent")
	}
	// The mentions are the members' @<user_id> tokens of the text as it is
	// sent, found once, now (slice M3.3a1, B6); the format is markdown
	// (docs/DESIGN.md §8.6).
	text = sanitize.Outgoing(text)
	post := client.Post{RoomID: room, Text: text, Format: "markdown", Mentions: m.sentMentions(i, room, text, m.draftMarkdown()),
		ReplyTo: m.replyID(), Join: joins} // N169: a target deleted meanwhile is sent as is (B14)
	if _, err := m.sendPost(i, post); err != nil {
		return m.sayNotSent(err)
	}
	m.accepted(typed)
	m.reply = nil // a post carries its reply, a thread's link too
	return nil
}

// postPlace is the room_id of a post, with a file or not, from ref's view:
// "" for a server's own row, which is that server's default room.
func (m *Shell) postPlace(ref roomRef) string {
	if m.viewRoom(ref) == nil {
		return ""
	}
	return ref.id
}

// noPlace reports that a post to room of server s has nowhere to go: one
// without room_id goes to the server's one default room, so it is sent only
// to a server known to lack rooms (§4, the rooms fallback); the design's
// choice, not a §3.5.1 rule.
func noPlace(s *server, room string) bool { return room == "" && (s.hasRooms || !s.hasStatusKnown) }

// sendPost puts a post of the view into server i's outbox, and notes the
// room it joins first and its reply. With an error nothing was sent.
func (m *Shell) sendPost(i int, post client.Post) (key uint64, err error) {
	return m.postWith(i, post, m.reply)
}

// postWith is sendPost of a post that carries reply r, not the draft's
// (M4.2a9, B15).
func (m *Shell) postWith(i int, post client.Post, r *replyDraft) (key uint64, err error) {
	if m.send != nil {
		key, err = m.send(i, post)
	} else {
		key, err = m.servers[i].session.Send(post)
	}
	if err != nil {
		return 0, err
	}
	if post.Join {
		m.noteJoinName(i, post.RoomID)
		m.noteAgreed(i, key, post.RoomID)
	}
	m.noteReply(i, key, r)
	return key, nil
}

// sayNotSent says why the outbox did not take a post, whose text stays.
func (m *Shell) sayNotSent(err error) tea.Cmd {
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		// P-m8: the text stays to be cut.
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	return m.sayErr("not sent: " + err.Error())
}

// accepted ends Enter on a line the outbox took, a post's or a command's:
// it is saved in the room's history (history.go, B1), also if it fails
// later or is discarded, and the input clears at once (docs/DESIGN.md
// §5.4). It reports whether the history saved it. A line sent during the
// late placement's wait ends it like a move (the user's decision,
// 2026-12-15; the sibling of M2.4h B8): the pane stays at the bottom with
// its row in view.
func (m *Shell) accepted(typed string) bool {
	saved := m.remember(typed)
	if m.pv.late {
		m.pv.moved, m.pv.late = true, false
	}
	m.clearText()
	m.inTop = 0
	// A line the client took ends the reply (M3.4a1, B4), but not a thread's
	// link (M3.7a4, B4): a post's and a server command's callers end that.
	m.reply = keptByCommand(m.reply)
	return saved
}

// command runs a line that starts with one /; every line you type that runs
// or goes to the server as a command comes through here. N116: one that looks
// like a path does neither, and stays (looksLikePath). The client runs
// /set return cr|lf, /add-server, /read, /read all, /reconnect, /refresh,
// /mouse, /keys and /quit itself, and /help where the server has no commands;
// none matches a request, so running them here departs from §4.1, which
// lets a client handle only a command that matches one and sends the
// others as a command. /nick (me, §3.3.2), /status (me {status}, §4.5.1)
// and /mute, /unmute (status, §4.5.3) match requests, as §4.1 allows
// (slice M3.1b3): /nick always runs here, and the other three unless the
// frame is known to lack status and the server has commands, or may
// (statusToServer). Every other line goes to the server as a command
// (serverCommand; slice M3.1b2, B1), and keeps its line breaks (B4,
// N144). /add-server is never sent (slice M2.3f, B9), nor /read and /read
// all (slice M2.4b, B7), /reconnect (slice M2.4d, B10), /refresh (slice
// M4.1e1, B11), /mouse (slice M2.4g, B4), /keys and /quit (slice M3.1b2, B11), /upload (slice M4.2a4, B1:
// a local path must not reach the server); /notify is kept back until M4
// (B13).
func (m *Shell) command(text string) tea.Cmd {
	if looksLikePath(text) {
		return m.sayPathLine()
	}
	f := strings.Fields(text)
	name := f[0]
	r := m.localRow(name, f)
	if m.reading() {
		// M3.10i B7, B8: what writes is refused.
		if cmd, done := m.peekCommand(strings.TrimRightFunc(text, unicode.IsSpace), name, f, r); done {
			return cmd
		}
	}
	if r != nil {
		// A local command is one line (M3.1b1, B3, B4): spaces and line
		// breaks at the end do not count, and its run gets the line
		// without them, so the history saves one line. U+2028 and U+2029
		// break a line too: cleanTyped keeps them, and Fields splits on
		// them as on \n.
		line := strings.TrimRightFunc(text, unicode.IsSpace)
		if strings.ContainsAny(line, "\n\u2028\u2029") {
			return m.say(name+" takes one line", stWarn)
		}
		return r.run(m, line, f)
	}
	if keptBack(name) {
		// B13.
		return m.say(name+" comes with M4", stWarn)
	}
	return m.serverCommand(strings.TrimRightFunc(text, unicode.IsSpace))
}

// keptBack reports a command kept back until M4, never sent (B13); the
// `/` popup does not list it either (slice M3.1c4, B1).
func keptBack(name string) bool { return name == "/notify" }

// localRow is the row whose run takes the line that starts with name, or
// nil when the line goes to the server, by the command's fallback in the
// binding table: only /set return is local among the /set lines (B12); a
// command that falls back on status runs locally unless the server is
// known to lack status and has commands, or may (statusToServer; M3.1b3,
// B10); one that falls back on rooms runs locally unless the server is
// known to lack rooms and has commands, or may (leaveToServer; N116); and
// /help runs locally unless the current server is known to have commands
// and takes writes (B10, the table, gate.go; the user's answer, 2026-12-16:
// signed out or closed, or capabilities not known yet, it is local too).
func (m *Shell) localRow(name string, f []string) *row {
	r := commandRow(name)
	if r == nil {
		return nil
	}
	switch r.fallback[name] {
	case fallSet:
		if len(f) < 2 || f[1] != "return" {
			return nil
		}
	case fallStatus:
		// B10: a server known to lack status takes them as any command.
		if m.statusToServer() {
			return nil
		}
	case fallRooms:
		// M3.1d2, B2; M3.1d3, B3: a server known to lack rooms takes it as
		// any command.
		if m.leaveToServer() {
			return nil
		}
	case fallHelp:
		// B10: a bare /help is local unless the server can take it now;
		// with words it goes the way of any command (its wording for
		// each state), unless the server is known to have no commands.
		if m.helpToServer() || len(f) > 1 && !m.noCommands() {
			return nil
		}
	}
	return r
}

// helpToServer reports a current server that can take /help as a command:
// its server frame is known to have command, and it takes writes
// (the table's Writes, gate.go).
func (m *Shell) helpToServer() bool {
	i := m.cur.srv
	if i < 0 || i >= len(m.servers) {
		return false
	}
	s := &m.servers[i]
	return s.hasCommandKnown && s.hasCommand && !m.refused(s, gaHelp)
}

// noCommands reports a current server known to lack the command
// capability (B7). One whose frame is not known yet is not: its command is
// queued, and ends as an error if the connection lacks it (B8).
func (m *Shell) noCommands() bool {
	i := m.cur.srv
	return i >= 0 && i < len(m.servers) && m.servers[i].hasCommandKnown && !m.servers[i].hasCommand
}

// noCommandsText is B7's warning.
const noCommandsText = "this server has no commands (// sends it as a message)"

// serverCommand sends line to the current server as a command, through the
// outbox (B1, B2): in its room's queue, saved to the input history, the
// draft cleared. A server without commands gets nothing, and the draft is
// kept and not saved (B7).
func (m *Shell) serverCommand(line string) tea.Cmd {
	i, room := m.cur.srv, m.cur.id
	if m.viewRoom(m.cur) == nil {
		room = "" // no room in the pane: no room_id (B9)
	}
	if i < 0 || i >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	s := &m.servers[i]
	if m.noCommands() {
		return m.say(noCommandsText, stWarn)
	}
	if m.refused(s, gaCommand) {
		return m.sayErr(s.name().String() + " is not signed in: nothing sent")
	}
	text := sanitize.Outgoing(line)
	c := client.Command{RoomID: room, Text: text, Mentions: commandMentions(room, text),
		ReplyTo: m.replyID()} // N169: a target deleted meanwhile is sent as is (B14)
	var key uint64
	var err error
	if m.sendCmd != nil {
		key, err = m.sendCmd(i, c)
	} else {
		key, err = s.session.SendCommand(c)
	}
	if tl, ok := errors.AsType[*proto.TooLargeError](err); ok {
		return m.sayErr(fmt.Sprintf("too long to send: %d KiB, at most %d KiB", (tl.Size+1023)/1024, proto.MaxFrameSize/1024))
	}
	if err != nil {
		return m.sayErr("not sent: " + err.Error())
	}
	reply := m.reply
	saved := m.accepted(line) // B2: saved when queued, also if it fails later
	m.noteReply(i, key, reply)
	m.reply = nil // the command carries its reply, a thread's link too
	m.noteCommand(i, key, c, saved)
	if room == "" {
		// B9: no row and no echo; the bar says it waits.
		return m.say(m.glyphs().prompt+m.oneLine(line), stPlain)
	}
	return nil
}

// oneLine is a command's first line, with an ellipsis when it has more.
func (m *Shell) oneLine(text string) string {
	first, rest, more := strings.Cut(text, "\n")
	if more && strings.TrimSpace(rest) != "" {
		return first + m.glyphs().ell
	}
	return first
}

// helpLine is /keys, and /help where the server has no commands (B10,
// B11): it opens the help overlay, saved to the input history and the
// draft cleared. A word after it is refused.
func (m *Shell) helpLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say(f[0]+" takes nothing after it", stWarn)
	}
	m.remember(text)
	m.clearText()
	m.inTop = 0
	m.openHelp()
	return nil
}

// quitLine is /quit: it does what Ctrl+C does (B11).
func (m *Shell) quitLine(text string, f []string) tea.Cmd {
	if len(f) != 1 {
		return m.say("/quit takes nothing after it", stWarn)
	}
	m.remember(text)
	m.clearText()
	m.inTop = 0
	return m.quit()
}

// setReturnLine is /set: /set return cr|lf (the row's run). Only a line
// whose first two words are /set return gets here (localRow, B12).
func (m *Shell) setReturnLine(text string, f []string) tea.Cmd {
	if len(f) == 3 && f[1] == "return" && (f[2] == "cr" || f[2] == "lf") {
		m.remember(text) // it ran: saved (history.go, B1)
		return m.setReturn(f[2])
	}
	return m.say("/set return cr|lf", stWarn)
}

// setReturn is /set return cr|lf (docs/DESIGN.md §8.3): until quit, and a
// note in the room that gives the line to keep it.
func (m *Shell) setReturn(v string) tea.Cmd {
	m.clearText()
	m.inTop = 0
	m.lfHint = false
	text := "Return sends and Ctrl+J makes a new line, until apron-tui quits. To keep it, add to config.toml:\n  return_key = \"cr\""
	m.returnSet = returnCR
	if v == "lf" {
		m.returnSet = returnLF
		text = "Return sends now, until apron-tui quits. To keep it, add to config.toml:\n  return_key = \"lf\""
	}
	if m.viewRoom(m.cur) == nil {
		return m.say("return_key = \""+v+"\" until apron-tui quits; add it to config.toml to keep it", stPlain)
	}
	m.addOwn(m.cur, text, false, false)
	return nil
}

// endGoneEdit ends the edit or thread title m holds of the room ref, which
// is no joined room any more: the draft it set aside comes back, and the
// status bar says what is lost (M3.5a2, B5; M3.7a2, B11).
func (m *Shell) endGoneEdit(ref roomRef) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case m.edit.thread:
		cmd = m.say(titleUnused(m.edit.room), stWarn)
	case strings.TrimRight(string(m.draft), "\n") != strings.TrimRight(m.edit.loaded, "\n"):
		name := m.roomName(ref.srv, ref.id)
		if _, ok := m.rowOfRef(ref); !ok && m.edit.room.Width() > 0 {
			name = m.edit.room
		}
		cmd = m.say("your edit in "+name.String()+" ended, not saved", stWarn)
	}
	m.endEdit()
	return cmd
}

// swapDraft keeps each room's draft (docs/DESIGN.md §8.2: the draft is per
// room): when the current room changed, the draft goes with the room it
// was typed in, and the new room's comes back. It says whether it did,
// and gives the notice's command when a joined draft was cut.
func (m *Shell) swapDraft() (bool, tea.Cmd) {
	m.nameTitleRoom()
	if m.cur == m.draftAt {
		if m.edit != nil && m.viewRoom(m.cur) != nil {
			m.edit.peek = m.reading()
		}
		return false, nil
	}
	// A draft that moves with the view is not written there (M3.9b2, B4),
	// the one joined below included.
	defer func() { m.wrote = false }()
	if m.drafts == nil {
		m.drafts = map[roomRef]draftState{}
	}
	// N6; M4.1d1, B4: text typed and emptied again takes its steps along,
	// unless a draft waits in the room: then they go.
	if m.draftAt.id == "" && len(m.draft) == 0 && m.viewRoom(m.cur) != nil {
		if d := m.drafts[m.cur]; len(d.text.draft) > 0 || d.edit != nil || d.text.canUndo() {
			m.startAnew()
		}
	}
	if (len(m.draft) > 0 || m.canUndo()) && m.draftAt.id == "" && m.viewRoom(m.cur) != nil {
		// Text typed where there was no room goes with the view to the
		// room that becomes current (N6; brief fix-room-change-draft,
		// F2). A draft already parked in that room (one left there when
		// a sign-out cleared its server's rooms) comes first, then a
		// line break and this one, the cursor at the end (N6, the
		// user's answer, 2026-12-15).
		var cmd tea.Cmd
		m.comp.closed = false
		m.draftWent.from, m.draftWent.to = m.draftAt, m.cur
		d := m.drafts[m.cur]
		delete(m.drafts, m.cur)
		if d.edit != nil {
			// An edit parked in that room ends (M3.5a2, B5): the draft it
			// set aside takes the typed text, which is never the
			// message's. Changes it held are not kept, and the status
			// bar says so (the re-check's interim, docs/BACKLOG.md).
			switch {
			case d.edit.thread: // M3.7a2, B11: also the prefill unchanged
				cmd = m.say(titleUnused(m.roomName(m.cur.srv, m.cur.id)), stWarn)
			case strings.TrimRight(string(d.text.draft), "\n") != strings.TrimRight(d.edit.loaded, "\n"):
				cmd = m.say("your edit in "+m.roomName(m.cur.srv, m.cur.id).String()+" ended, not saved", stWarn)
			}
			d = d.edit.aside
		}
		if len(d.text.draft) > 0 {
			under := m.draft
			m.replaceText(d.text.draft)
			m.reply = d.reply
			cmd = tea.Batch(cmd, m.insert("\n"+string(under)))
			m.setPos(len(m.draft))
			m.startAnew() // M4.1d1, B5: two drafts joined
		} else if d.reply != nil {
			// A reply parked in the room, with no text (M3.4a1, B1): the
			// typed text goes under it.
			m.reply = d.reply
		}
		m.inTop, m.draftAt, m.aim = 0, m.cur, rowAim{}
		return true, cmd
	}
	var cmd tea.Cmd
	if m.edit != nil && !m.edit.peek && m.roomOf(m.draftAt) == nil {
		// The room gone from the list (a sign-out, the server's list): the
		// edit ends and the draft it set aside is parked as a reply is
		// (M3.5a2, B5); a /leave, /invite or /remove queued from that room
		// takes away only its own line, a /leave a thread's link too
		// (leaveAccepted, dropLink; M4.1a2, B13). Changes it held are not
		// kept, and the status bar says so, as above (found by the second
		// code review).
		cmd = m.endGoneEdit(m.draftAt)
	}
	// M4.1d1, B4: an emptied draft is kept for its steps.
	if len(m.draft) > 0 || m.reply != nil || m.edit != nil || m.canUndo() {
		m.drafts[m.draftAt] = draftState{m.draftText, m.reply, m.edit}
	} else {
		delete(m.drafts, m.draftAt)
	}
	m.comp.closed = false // another room's draft starts afresh (completion.go, B7)
	d := m.drafts[m.cur]
	delete(m.drafts, m.cur)
	m.restoreDraft(d.text)
	m.aim = rowAim{} // M4.1c, B6: another room's text
	m.inTop, m.draftAt, m.reply, m.edit = 0, m.cur, d.reply, d.edit
	m.nameTitleRoom() // the room may have been renamed while the title was parked
	if m.reading() && m.edit != nil {
		// M3.10k2, B16: an edit or title comes back in a room open to read,
		// also one kept from when it was joined, but not under another
		// user_id than it was opened with: it ends, as one whose room went.
		if m.edit.user != "" && m.edit.user != m.servers[m.cur.srv].youID {
			cmd = m.endGoneEdit(m.cur)
		} else {
			m.edit.peek = true
		}
	}
	return true, cmd
}

// nameTitleRoom keeps the name the room of an open thread's title has now,
// or that of an edit opened in a room open to read or brought back in one,
// for the words when it goes (M3.7a2, B11; M3.10k2, B16).
func (m *Shell) nameTitleRoom() {
	if e := m.edit; e != nil && (e.thread || e.room.Width() > 0 || m.peeking(m.draftAt)) && m.viewRoom(m.draftAt) != nil {
		e.room = m.roomName(m.draftAt.srv, m.draftAt.id)
	}
}

// inputRow is one row of the input: the text of a line of the draft, or
// of the part of a line that wraps, whether it starts the draft, and the
// rune of the draft it starts at. The last hidden bytes of text are spaces
// (and characters among them that Line drops) that do not fit on the row
// and are not drawn (M4.1c, B2). w is the cells a row has.
type inputRow struct {
	text   string
	first  bool
	off    int
	hidden int
	w      int
}

// drawn is the part of the row's text that the input draws.
func (r inputRow) drawn() string { return r.text[:len(r.text)-r.hidden] }

// cellRun measures the pieces of one row (inputUnits), left to right, each
// as the row draws it: a tab takes its spaces from the row's start, and a
// mark with no base the ◌ Line draws it on (dimRange).
type cellRun struct {
	w        int // the cells so far
	marks    sanitize.MarkRun
	afterTab bool
}

// cells is the cells piece u, the draft's text c, takes next.
func (r cellRun) cells(c string, u inputCluster) int {
	if c == "\t" {
		// A loaded tab (F3): spaces to the next stop.
		return tabWidth(r.w)
	}
	if u.trimmed {
		return 0
	}
	d := lineDrawn(based(c, &r.marks))
	if d == c && !r.afterTab && !u.beforeTab {
		return u.width
	}
	return besideTabs(d, r.afterTab, u.beforeTab)
}

// besideTabs is the cells of s drawn after a tab's last space, which a mark
// joins, or before a tab's first, which a letter such as U+0D4E joins.
func besideTabs(s string, after, before bool) int {
	n := 0
	if after {
		s, n = " "+s, 1
	}
	if before {
		s, n = s+" ", n+1
	}
	return sanitize.StringWidth(s) - n
}

// add puts cluster c, of cw cells, on the row.
func (r *cellRun) add(c string, cw int) {
	based(c, &r.marks)
	r.afterTab = c == "\t"
	r.w += cw
}

// inputCluster is a piece of a line of the draft that the input draws as
// one (inputUnits): the byte and the rune it ends before, its own width, and
// whether the line may break after it.
type inputCluster struct {
	end, runes, width int
	brk, space        bool
	stays             bool // no space, but drawn as one: it starts a row
	trimmed           bool // Line drops it at the line's end
	undrawn           bool // none of it is drawn in l
	beforeTab         bool // a tab is drawn right after it
	last              bool // the row ends after it (rowUnits)
	// Of a piece that joins several of the draft's clusters: its text as
	// drawn, and where the clusters end.
	drawn string
	stops []inputStop
}

// inputStop is where a cluster of the draft ends in a piece that joins
// several, counted from the piece's start: the byte and the rune, the byte
// in the piece as drawn, and the cell where the drawn cluster around that
// starts, new if no place before it shows that one.
type inputStop struct {
	end, runes, at, cell int
	new                  bool
}

// lineDrawn is s as Line draws it inside a row (sanitize.LineRune), a tab
// kept: the row draws tabs itself (expandTabs).
func lineDrawn(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		if d, ok := sanitize.LineRune(r); ok {
			return d
		}
		return -1
	}, s)
}

// inputUnits splits l, a line of the draft or a row's text, into the pieces
// the input draws: its clusters, those that are drawn as one joined (two
// flag letters with a U+FEFF between them). A character that is not drawn
// stays in the draft's cluster, or is a piece of no cells.
func inputUnits(l string) []inputCluster {
	var cl []inputCluster
	end, runes := 0, 0
	sanitize.Clusters(l, func(c string, own int) bool {
		end += len(c)
		runes += utf8.RuneCountInString(c)
		cl = append(cl, inputCluster{end: end, runes: runes, width: own, space: c == " "})
		return true
	})
	if lineDrawn(based(l, &sanitize.MarkRun{})) == l && sanitize.LineTrim(l) == l {
		brk := render.LineBreaks(l)
		for i := range cl {
			cl[i].brk = brk[cl[i].end]
			cl[i].beforeTab = strings.HasPrefix(l[cl[i].end:], "\t")
		}
		return cl
	}
	// drawn is the line as drawn, plain the same without the ◌s, by which
	// it breaks. at[i] is where cluster i ends in each.
	var drawn, plain strings.Builder
	at := make([][2]int, len(cl))
	var marks sanitize.MarkRun
	from := 0
	for i, c := range cl {
		drawn.WriteString(lineDrawn(based(l[from:c.end], &marks)))
		plain.WriteString(lineDrawn(l[from:c.end]))
		at[i], from = [2]int{drawn.Len(), plain.Len()}, c.end
	}
	d := drawn.String()
	kept := len(sanitize.LineTrim(d))
	// cells[i] is the cells of d[:i] where a drawn cluster ends at byte i,
	// else -1; what Line drops is apart, of no cells.
	cells := make([]int, len(d)+1)
	n, w := 0, 0
	sanitize.Clusters(d[:kept], func(c string, cw int) bool {
		for i := 1; i < len(c); i++ {
			cells[n+i] = -1
		}
		n, w = n+len(c), w+cw
		cells[n] = w
		return true
	})
	for i := kept; i < len(cells); i++ {
		cells[i] = w
	}
	brk := render.LineBreaks(plain.String())
	units := cl[:0]
	from, runes = 0, 0
	// In d: the piece's first byte, the last drawn cluster's, and how far
	// cells is read.
	start, cover, seen := 0, 0, 0
	var stops []inputStop
	for i, c := range cl {
		to, was := at[i][0], cover
		for ; seen < to; seen++ {
			if cells[seen+1] >= 0 {
				cover = seen + 1
			}
		}
		stop := inputStop{end: c.end - from, runes: c.runes - runes, at: to - start, cell: cells[cover] - cells[start], new: cover > was}
		if cover < to && i+1 < len(cl) {
			stops = append(stops, stop)
			continue
		}
		src, seg := l[from:c.end], d[start:to]
		c.width = sanitize.StringWidth(src)
		c.space = seg == " " && strings.HasSuffix(src, " ") // a mark may be before it
		c.brk = brk[at[i][1]]
		c.stays = !c.space && strings.HasPrefix(seg, " ") && !strings.HasPrefix(src, " ") && src[0] != '\t'
		c.trimmed = start >= kept && to > start
		c.undrawn = seg == "" || c.trimmed
		c.beforeTab = strings.HasPrefix(d[to:], "\t")
		if stops != nil {
			c.width = cells[to] - cells[start]
			c.drawn, c.stops, stops = seg, append(stops, stop), nil
		}
		units = append(units, c)
		from, runes, start = c.end, c.runes, to
	}
	return units
}

// rowUnits is inputUnits of l, a line of the draft, for rows of w cells,
// and how many characters it measured again for that. A joined piece wider
// than a row (a run of flags paired anew) is cut between the draft's
// clusters into parts that fit, each the last of its row: drawn apart, they
// pair anew.
func rowUnits(l string, w int) (out []inputCluster, measured int) {
	from, runes := 0, 0
	for _, u := range inputUnits(l) {
		if u.stops == nil || u.width <= w {
			out = append(out, u)
			from, runes = u.end, u.runes
			continue
		}
		var part inputStop // where the last part ends
		for i := 0; i < len(u.stops); {
			// The part takes the drawn clusters that fit, one at least, and
			// so each is measured here for two parts or three.
			fit, cells := part.at, 0
			sanitize.Clusters(u.drawn[part.at:], func(c string, cw int) bool {
				measured += utf8.RuneCountInString(c)
				cells += cw
				if cells > w && fit > part.at {
					return false
				}
				fit += len(c)
				return cells <= w
			})
			start := part
			for part, i = u.stops[i], i+1; i < len(u.stops) && u.stops[i].at <= fit; i++ {
				part = u.stops[i]
			}
			src := l[from+start.end : from+part.end]
			measured += utf8.RuneCountInString(src)
			for _, p := range inputUnits(src) {
				p.end, p.runes = p.end+from+start.end, p.runes+runes+start.runes
				out = append(out, p)
			}
			out[len(out)-1].last = true
		}
		// What follows stays with the last part, but for a flag letter,
		// which would pair with it.
		next := strings.TrimLeftFunc(l[u.end:], notDrawn)
		r, _ := utf8.DecodeRuneInString(next)
		t := &out[len(out)-1]
		t.brk, t.beforeTab, t.last = u.brk, u.beforeTab, unicode.Is(unicode.Regional_Indicator, r)
		from, runes = u.end, u.runes
	}
	return out, measured
}

// notDrawn reports that Line drops r wherever it is.
func notDrawn(r rune) bool {
	_, ok := sanitize.LineRune(r)
	return !ok
}

// inputLayout wraps the draft into rows of at most w cells, and gives the
// cursor's row and column. A line break starts a row. A line breaks where
// the message pane would break the text drawn here (render.LineBreaks;
// M4.1c, B1; docs/DESIGN.md §8.2, "The rows", has the exceptions): a word
// that does not fit moves whole to the next row, and one wider than a row
// is split. The spaces at a break stay on the row before it, and those
// that do not fit there are not drawn (B2), a character that Line drops
// staying with them; a cursor before one of them is
// on the row's last cell, and one at the end of a full row at the start of
// the next (B3). A cluster wider than w, or a tab (4 cells at a row's
// start) when w is under 4, is alone on its row, past w; the shell's least
// width keeps both out of reach. A longer piece is cut (rowUnits). Cells,
// rows and the cursor's place are of the text as drawn (inputUnits), in
// which U+2028 and U+2029 are a space that takes a cell like any character.
func inputLayout(draft []rune, pos, w int) (rows []inputRow, cr, cc int) {
	rows, cr, cc, _ = measuredLayout(draft, pos, w)
	return rows, cr, cc
}

// measuredLayout is inputLayout, and how many characters it measured to make
// the rows: each a few times, whatever the text (TestInputLayoutWork).
func measuredLayout(draft []rune, pos, w int) (rows []inputRow, cr, cc, measured int) {
	w = max(w, 1)
	off := 0 // the rune the line starts at
	for l := range strings.SplitSeq(string(draft), "\n") {
		cl, again := rowUnits(l, w)
		measured += again
		runes := 0
		if len(cl) > 0 {
			runes = cl[len(cl)-1].runes
		}
		// startOf is the byte and the rune cluster i starts at.
		startOf := func(i int) (int, int) {
			if i == 0 {
				return 0, 0
			}
			return cl[i-1].end, cl[i-1].runes
		}
		for start := 0; ; {
			var run cellRun
			cut, last := len(cl), -1   // last: the last cluster to break after
			hidden, lastHidden := 0, 0 // bytes of spaces that do not fit, and up to last
			for i := start; i < len(cl); i++ {
				c := cl[i]
				byteAt, _ := startOf(i)
				text := l[byteAt:c.end]
				cw := run.cells(text, c)
				measured += utf8.RuneCountInString(text)
				if run.w+cw > w && run.w > 0 {
					// Past the row only spaces that do not fit are before a
					// piece not drawn: it stays with them.
					if !c.space && lineDrawn(text) != "" {
						cut = i
						// A tab that does not fit starts the next row, and
						// the text after it follows there. No line breaks
						// before a tab (LB21), but the word before it
						// fitted and stays (M4.1c, B2).
						// A U+2028 that does not fit does as a tab.
						if last >= start && text != "\t" && !c.stays {
							cut, hidden = last+1, lastHidden
						}
						break
					}
					hidden += len(text)
				}
				run.add(text, cw)
				if c.brk {
					last, lastHidden = i, hidden
				}
				if c.last {
					cut = i + 1
					break
				}
			}
			from, runeAt := startOf(start)
			to, runeTo := startOf(cut)
			rows = append(rows, inputRow{text: l[from:to], first: len(rows) == 0, off: off + runeAt, hidden: hidden, w: w})
			if off+runeAt <= pos && pos < off+runeTo {
				cr, cc = len(rows)-1, 0
				places, _ := rows[cr].places()
				for _, p := range places {
					if p.rune <= pos {
						cc = min(p.cell, w-1)
					}
				}
			}
			if cut == len(cl) {
				if pos == off+runes {
					cr, cc = len(rows)-1, run.w
					if run.w >= w {
						rows = append(rows, inputRow{off: off + runes, w: w})
						cr, cc = len(rows)-1, 0
					}
				}
				break
			}
			start = cut
		}
		off += runes + 1 // the \n
	}
	return rows, cr, cc, measured
}

// inputPlace is a place on a row between two of the draft's clusters: the
// rune of the draft, and the cell where the cursor shows there. That is
// where the drawn cluster around the place starts: an insert can join
// clusters, such as a ZWJ before an emoji. It is new if no place before it
// shows at that cluster.
type inputPlace struct {
	rune, cell int
	new        bool
}

// places are the places of row r, but for its end, and the row's cells: the
// one source of where the cursor, a tap, Home and End go.
func (r inputRow) places() (out []inputPlace, cells int) {
	run, from := cellRun{}, 0
	at := inputPlace{r.off, 0, true}
	for _, u := range inputUnits(r.text) {
		out = append(out, at)
		for _, s := range u.stops[:max(len(u.stops)-1, 0)] {
			out = append(out, inputPlace{at.rune + s.runes, at.cell + s.cell, s.new})
		}
		c := r.text[from:u.end]
		run.add(c, run.cells(c, u))
		from, at = u.end, inputPlace{r.off + u.runes, run.w, !u.undrawn}
	}
	return out, run.w
}

// rowEnds are the runes of the draft where row k starts and ends: where
// Home and End go there (M4.1b, B2). Where the line goes on in the next
// row, the place after the row's text is drawn there: the end is the last
// place a tap gives, before the last character drawn or a space after it
// that does not fit. On a row with room left that ends in characters of no
// cells, dropped by Line (U+FEFF) or kept (U+200B), it is after the last
// that takes a cell, and before the last of those.
func rowEnds(rows []inputRow, k int) (start, end int) {
	r := rows[k]
	end = r.off + utf8.RuneCountInString(r.text)
	if k+1 < len(rows) && rows[k+1].off == end { // else a \n is between
		places, cells := r.places()
		for _, p := range places {
			if p.new && p.cell < max(cells, r.w) {
				end = p.rune
			}
		}
	}
	return r.off, end
}

// rowPlace is the rune of the draft that cell col of row k stands for: the
// first place that shows at the character drawn there (where the cursor can
// stand at none that does, the nearest one before it), and past the row's
// text where End goes there (M4.1c, B6, B7). A col before the text is the
// row's start.
func rowPlace(rows []inputRow, k, col int) int {
	places, cells := rows[k].places()
	if col >= cells {
		_, end := rowEnds(rows, k)
		return end
	}
	at := rows[k].off
	for _, p := range places {
		if p.new && p.cell <= col {
			at = p.rune
		}
	}
	return at
}

// based is s with U+25CC before each code point that has no base and
// without the marks past sanitize.MaxMarks, m being what the row draws
// before s; m moves past s, a tab counting as the spaces it is drawn as.
// The input draws its rows so, rather than leave the ◌ to Line,
// for Line puts it only by the rune before it in one string, and drops a
// ZWJ at a string's end, before it would put it.
func based(s string, m *sanitize.MarkRun) string {
	var b strings.Builder
	last := 0 // s[:last] is in b, but for the marks dropped
	for i, r := range s {
		if r == '\t' {
			r = ' '
		}
		dot, keep := m.Next(r)
		if dot || !keep {
			b.WriteString(s[last:i])
			last = i
		}
		if dot {
			b.WriteRune('\u25CC')
		}
		if !keep {
			last += utf8.RuneLen(r)
		}
	}
	if last == 0 && b.Len() == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// tabWidth is the cells a tab takes at column col of a row: to the next
// stop of the message pane's tab stops (F3 of fix-edit-load-keeps-tabs).
func tabWidth(col int) int { return render.TabStop - col%render.TabStop }

// expandTabs is seg with each tab as spaces to the next stop, the row's
// column being *col where seg starts; *col moves to where it ends. The
// tab is never written to the terminal. seg is as lineDrawn leaves it, and
// before says that the row has a tab right after it.
func expandTabs(seg string, col *int, before bool) string {
	var b strings.Builder
	parts := strings.Split(seg, "\t")
	for i, part := range parts {
		if i > 0 {
			n := tabWidth(*col)
			b.WriteString(strings.Repeat(" ", n))
			*col += n
		}
		b.WriteString(part)
		*col += besideTabs(part, i > 0, i+1 < len(parts) || before)
	}
	return b.String()
}

// inputMax is the most rows the input takes at terminal height h.
func inputMax(h int) int { return max(1, (h-2)/inputShare) }

// inputShape is the input's rows at terminal width w and height h, the
// cursor's row and column among them, and the first row in view.
func (m *Shell) inputShape(w, h int) (rows []inputRow, cr, cc, top int) {
	pw := sanitize.Line(m.glyphs().prompt).Width()
	d, back, _, _ := m.inputText()
	k := inputKey{first(d), len(d), back, w - pw}
	if m.inCache.key != k {
		rows, cr, cc := inputLayout(d, len(d)-min(max(back, 0), len(d)), w-pw)
		m.inCache = inputCache{key: k, draft: d, rows: rows, cr: cr, cc: cc}
	}
	rows, cr, cc = m.inCache.rows, m.inCache.cr, m.inCache.cc
	n := min(len(rows), inputMax(h))
	top = min(max(m.inTop, cr-n+1), cr)
	top = min(max(top, 0), len(rows)-n)
	return rows, cr, cc, top
}

// inputHeight is how many rows the input takes now. It is asked for on
// every update (the sidebar's window, the pane's size), so a draft that
// fits on one row is not laid out, and a longer one's layout is cached
// (inputShape; TestSettleRoomsDrawsNothing, TestInputHeightNotStale).
func (m *Shell) inputHeight() int {
	d, _, _, _ := m.inputText()
	if m.welcome || m.width <= 0 || len(d) == 0 {
		return 1
	}
	// The prompt takes two cells, in both glyph sets; a rune at most two.
	if 2*len(d) < m.width-2 && !slices.Contains(d, '\n') && !slices.Contains(d, '\t') {
		return 1
	}
	rows, _, _, _ := m.inputShape(m.width, m.height)
	return min(len(rows), inputMax(m.height))
}

// inputKey is what the input was laid out for. The draft is never changed
// in place (draftText), so its first rune's address and its length name its
// text; the cache holds the draft, so that address is not reused.
type inputKey struct {
	draft          *rune
	runes, back, w int
}

// inputCache is the input's layout as last made: the height, the
// settling and the view each ask for it on every update, and a draft can
// hold maxDraft runes.
type inputCache struct {
	key    inputKey
	draft  []rune
	rows   []inputRow
	cr, cc int
}

// first is the address of d's first rune; nil when d is empty.
func first(d []rune) *rune {
	if len(d) == 0 {
		return nil
	}
	return &d[0]
}

// bodyHeight is the rows above the rule (or the reply bar and the input): the sidebar's and, with it, the
// pane's. An open question takes none: it is in the status bar.
func (m *Shell) bodyHeight() int {
	return m.height - 1 - m.ruleRows() - m.inputHeight() - m.replyBarHeight() - m.attachHeight()
}

// asking reports whether a question is open (paste.go): the status bar
// then asks it.
func (m *Shell) asking() bool { return m.confirm != nil && m.top() == modeConfirm }

// settleInput keeps the input's first row in view where the last update
// left the cursor.
func (m *Shell) settleInput() {
	if m.width <= 0 || m.welcome {
		return
	}
	_, _, _, top := m.inputShape(m.width, m.height)
	m.inTop = top
}

// inputLines draws the input's rows: the prompt on the first, the others
// under its text (decision 1A); and the cursor's place.
func (m *Shell) inputLines(w, h int) ([]line, int, int) {
	g := m.glyphs()
	pst := stFaint
	if m.top() == modeInput {
		pst = stBold
	}
	pw := sanitize.Line(g.prompt).Width()
	rows, cr, cc, top := m.inputShape(w, h)
	d, _, from, to := m.inputText()
	spans := m.mentionSpans(d)
	n := min(len(rows), inputMax(h))
	var out []line
	for _, r := range rows[top : top+n] {
		p := glyph(strings.Repeat(" ", pw), stPlain)
		if r.first {
			p = glyph(g.prompt, pst)
		}
		l := append(line{p}, dimRange(r, from, to, spans)...)
		if len(d) == 0 && m.postingHint() {
			l = append(l, glyph("posting joins", stFaint)) // M3.10k1, B16
		}
		out = append(out, l.fit(w))
	}
	return out, pw + cc, cr - top
}

// dimRange draws row r with the runes from..to of the input faint: a paste
// that waits for the question's answer (paste.go). Without one, from and to
// are 0 and the row is plain. The runes of spans, sorted, are drawn in the
// mention style (slice M3.3a1, B7), unless they are faint. A style
// starts or ends only before a rune that doesn't attach (a mark takes its
// base's style), and never inside a piece drawn as one (inputUnits).
func dimRange(r inputRow, from, to int, spans []runSpan) line {
	text := r.drawn() // the spaces past the row cost nothing (M4.1c, B2)
	rs := []rune(text)
	var l line
	start, cur, col := 0, stPlain, 0
	var marks sanitize.MarkRun
	flush := func(end int) {
		if end > start {
			// As inputLayout measures it: the ◌s, then the tabs.
			next := end
			for next < len(rs) && notDrawn(rs[next]) {
				next++
			}
			tab := next < len(rs) && rs[next] == '\t'
			seg := expandTabs(lineDrawn(based(string(rs[start:end]), &marks)), &col, tab)
			l = append(l, sp(sanitize.Line(seg), cur))
		}
		start = end
	}
	starts := make([]bool, len(rs)+1) // starts[i]: a piece starts at rune i
	starts[0] = true
	for _, u := range inputUnits(text) {
		starts[u.runes] = true
	}
	// k is the first span that may reach the row.
	k := sort.Search(len(spans), func(i int) bool { return spans[i].to > r.off })
	for i := range rs {
		at := r.off + i
		st := stPlain
		switch {
		case at >= from && at < to:
			st = stFaint
		default:
			for k < len(spans) && spans[k].to <= at {
				k++
			}
			if k < len(spans) && spans[k].from <= at {
				st = stPing
			}
		}
		// A style changes only where a piece starts with a rune that
		// doesn't attach: drawn apart, the halves of a cluster can take
		// more cells than it, and Line would put a ◌ before a mark at a
		// segment's start, a cell inputLayout doesn't count where based()
		// needs none (a mark after a tab). What a piece starts with and
		// Line drops may be apart from the rest (a mark before an @).
		if starts[i] && notDrawn(rs[i]) {
			starts[i+1] = true
		}
		if st != cur && (i == 0 || starts[i] && !sanitize.NeedsBase(-1, rs[i])) {
			flush(i)
			cur = st
		}
	}
	flush(len(rs))
	return l
}

// inputMore is what the rule above the input says of the rows out of view
// (decision 2A): "↑ 5 more · ↓ 2 more"; "" when all show. The compact
// layout, which has no rule, shows it on the status bar (moreOnStatus).
func (m *Shell) inputMore(w, h int) string {
	rows, _, _, top := m.inputShape(w, h)
	n := min(len(rows), inputMax(h))
	above, below := top, len(rows)-top-n
	g := m.glyphs()
	var parts []string
	if above > 0 {
		parts = append(parts, g.up+fmt.Sprint(above)+" more")
	}
	if below > 0 {
		parts = append(parts, g.down+fmt.Sprint(below)+" more")
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, g.sep) + " "
}
