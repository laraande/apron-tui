package ui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/safeopen"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// One file attached to the message being written (docs/DESIGN.md §8.7,
// "Sending a file"; slice M4.2b1, docs/briefs/M4.2b1.md): a paste that is
// only the path of a file is looked at apart from the screen, as /upload's
// is, and the file is shown above the text until Enter sends both in one
// message. The file belongs to the room's draft: it is kept by the room,
// so that whatever sets the draft aside leaves it.

const (
	// maxPastedPath is the longest line, in bytes, a paste is read as a
	// path (B1).
	maxPastedPath = 8 << 10
	// backHeld: a Backspace this soon after another is a held key, which
	// takes no file off (B13). Taps come slower, a held key's repeats faster.
	backHeld = 300 * time.Millisecond
	// statWait is how long Enter waits for the size of the file (B18).
	statWait = 100 * time.Millisecond
)

// The words of the bar.
const (
	attachOne       = "one file a message: the path is in the text"
	attachOneShort  = "one file a message"
	attachAway      = "not attached: go back to the input first"
	attachAwayShort = "not attached: input first"
	attachHasFile   = "the input has a file already: send it or take it off first"
	attachHasCmd    = "the input has a command: send it or clear it first"
	attachTakenOff  = " taken off: you are signed in as another account now"
)

// textMark names a draft's text: it is never changed in place (draftText),
// so its first rune's address and its length do.
type textMark struct {
	first *rune
	n     int
}

func textMarkOf(d []rune) textMark { return textMark{first(d), len(d)} }

// attachment is the file of a room's draft.
type attachment struct {
	file *sendfile.File
	// pasted is the paste as it came, which Ctrl+Z and a try by `e` put
	// back; path is the path that opened the file.
	pasted, path string
	// user is your user_id when it was attached (B12), a new one of the same
	// account included (renameFiles).
	user string
	// again: `e` attached it (attachLook.again).
	again bool
	// fresh: the text has not changed since the file was attached, in this
	// visit to the room; mark is that text (B14).
	fresh bool
	mark  textMark
}

// attachLook is the one paste being looked at, from the paste until its
// file is attached or its path is in the text: running (done false), held,
// or asked about (asking). It is apart from /upload's look (B5).
type attachLook struct {
	seq uint64
	ref roomRef
	// had: the room was one in view at the paste.
	had          bool
	pasted, user string
	name         sanitize.Safe
	note         *barNotice
	// again: `e` on an unsent message looks again, and says a path that is
	// not found (B20). warn is what stays to be said of that message, that it
	// may have been posted, "" for nothing.
	again bool
	warn  string
	// fresh and mark are as an attachment's, since the paste (B14).
	fresh bool
	mark  textMark
	done  bool
	file  *sendfile.File
	path  string
	err   error
	// asking and ask: the question is open.
	asking bool
	ask    *confirmState
	// cancel stops the look's conversion (M4.2b4, B16).
	cancel context.CancelFunc
}

// attachLookedMsg is the end of look seq.
type attachLookedMsg struct {
	seq  uint64
	path string
	file *sendfile.File
	err  error
}

// attachPaths are the paths a paste of s may mean (B1): its one word as
// /upload reads it, then the line as it stands, which Finder copies with
// spaces that are not quoted; nil where the paste is no path.
func attachPaths(s string) []string {
	line := strings.TrimFunc(s, unicode.IsSpace)
	// A paste long enough to ask about a code block stays one (paste.go).
	if strings.Count(strings.TrimRight(cleanTyped(s), "\n"), "\n") >= pasteAsk {
		return nil
	}
	if line == "" || len(line) > maxPastedPath || strings.ContainsAny(line, pathBreaks) || cleanTyped(line) != line {
		return nil
	}
	head := line
	if head[0] == '\'' || head[0] == '"' {
		head = head[1:] // a quoted form starts as its path does
	}
	before, _, _ := strings.Cut(head, " ")
	if !strings.HasPrefix(head, "~/") && (!strings.HasPrefix(head, "/") || strings.Count(before, "/") < 2) {
		return nil
	}
	rs := []rune(line)
	var b strings.Builder
	end, quote, esc := readWord(rs, 0, func(r rune, _ int, _ bool) { b.WriteRune(r) }, func(int) {})
	var paths []string
	word := b.String()
	if end == len(rs) && quote == 0 && !esc && pathStarts(word) {
		paths = append(paths, word)
	}
	// Only a line that starts as a path: never a relative one.
	if line != word && pathStarts(line) {
		paths = append(paths, line)
	}
	return paths
}

// pathStarts reports a path that is from the root or from home.
func pathStarts(p string) bool { return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~/") }

// draftAway reports that the input holds another text than the room's
// draft: an edit, a thread's title or the command line.
func (m *Shell) draftAway() bool { return m.slash != nil || m.asideOpen() }

// attachTakes reports that a path pasted into the input now may be attached
// (B2); else it goes in as text, with nothing opened.
func (m *Shell) attachTakes() bool {
	if m.opts.Files == nil || m.opts.Files.Open == nil || m.draftAway() || isCommand(string(m.draft)) {
		return false
	}
	ref := m.cur
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return false
	}
	s := &m.servers[ref.srv]
	// B3: not connected, the server's last word holds.
	return s.takesFiles && !addr.IsInsecure(s.addr) && (!m.peeking(ref) || !m.lacksRooms(ref.srv)) && !noPlace(s, m.postPlace(ref))
}

// pasteInput is a paste into the input: a path attaches its file, any other
// text goes in (paste.go).
func (m *Shell) pasteInput(s string) tea.Cmd {
	paths := attachPaths(s)
	if paths == nil || !m.attachTakes() {
		return m.paste(s)
	}
	if m.attached[m.draftAt] != nil || m.attach != nil {
		// B4.
		cmd := m.paste(s)
		said := m.say(attachOne, stWarn)
		m.notice.short = sanitize.Line(attachOneShort)
		return tea.Batch(cmd, said)
	}
	return m.startAttach(paths, s, false, "")
}

// startAttach opens the file of paste pasted apart from the UI's loop (B5).
// words, when not "", stand in place of `looking at`.
func (m *Shell) startAttach(paths []string, pasted string, again bool, words string) tea.Cmd {
	m.attachSeq++
	ref := m.cur
	l := &attachLook{seq: m.attachSeq, ref: ref, had: m.viewRoom(ref) != nil, pasted: pasted,
		user: m.servers[ref.srv].youID, name: sanitize.Line(filepath.Base(paths[0])), again: again, warn: words,
		fresh: true, mark: textMarkOf(m.draft)}
	m.attach = l
	m.comp.closed = true
	// B5: it counts as typing in the room: the view stays, and a follow ends.
	m.userMoved()
	if m.roomOf(ref) != nil {
		m.moved = true
	}
	var cmd tea.Cmd
	if words != "" {
		cmd = m.say(words, stWarn)
	} else {
		cmd = m.sayAttachLooking()
	}
	open, seq := m.opts.Files.Open, l.seq
	convert, cancel := m.converter()
	l.cancel = cancel
	return tea.Batch(cmd, func() tea.Msg {
		var msg attachLookedMsg
		for _, p := range paths { // B1: at most two opens
			msg = attachLookedMsg{seq: seq, path: p}
			msg.file, msg.err = open(p)
			if !noSuchPath(msg.err) {
				break
			}
		}
		if msg.err == nil {
			msg.file = convert(msg.file)
		}
		return msg
	})
}

// sayAttachLooking says that the file is looked at (B5, B16).
func (m *Shell) sayAttachLooking() tea.Cmd {
	l := m.attach
	verb := m.lookVerb(l.name.String())
	cmd := m.sayFile(func(file, _ string) string { return verb + file + m.glyphs().ell }, l.name, sanitize.Safe{})
	m.notice.st = stPlain
	l.note = m.notice
	return cmd
}

// attachLooked keeps the end of a look until it can be used (settleAttach).
// A file of a look that ended is closed.
func (m *Shell) attachLooked(msg attachLookedMsg) {
	l := m.attach
	if l == nil || l.seq != msg.seq {
		closeFile(msg.file)
		return
	}
	l.cancel() // the look has its result
	l.done, l.path, l.file, l.err = true, msg.path, msg.file, msg.err
}

// endAttach ends the look under way: its file is closed, its `looking at`
// goes, and an open question closes by itself (B9, B22).
func (m *Shell) endAttach() {
	l := m.attach
	if l == nil {
		return
	}
	m.attach = nil
	l.cancel()
	closeFile(l.file)
	if m.notice == l.note {
		m.notice = nil
	}
	if l.asking && m.confirm == l.ask {
		m.confirm = nil
		if m.top() == modeConfirm {
			m.pop()
		}
		now := m.clock()
		m.closedAt, m.attachGone = now, now
		m.nextAsk()
	}
}

// sayNotAttached is the words of a look or file that ends (B9).
func (m *Shell) sayNotAttached(name sanitize.Safe) tea.Cmd {
	return m.sayFile(func(file, _ string) string { return file + " was not attached" }, name, sanitize.Safe{})
}

// takeFiles closes the files of server i's drafts that the account now does
// not own: user is who you are, "" where every one of them goes (B12). The
// words are said at the end of the update.
func (m *Shell) takeFiles(i int, user string) {
	for ref, a := range m.attached {
		if ref.srv != i {
			continue
		}
		if a.user == "" {
			a.user = user
		}
		if user == "" || a.user != user {
			delete(m.attached, ref)
			closeFile(a.file)
			m.attachTaken = append(m.attachTaken, sanitize.Line(a.file.Name))
		}
	}
}

// renameFiles gives the files of server i's drafts, and a look there, your
// new user_id: the account is the same one (B12).
func (m *Shell) renameFiles(i int, from, to string) {
	for ref, a := range m.attached {
		if ref.srv == i && a.user == from {
			a.user = to
		}
	}
	if l := m.attach; l != nil && l.ref.srv == i && l.user == from {
		l.user = to
	}
}

// watchAttach ends what the account or a move of the view took away, and
// notes a change of the text (B9, B12, B14). It runs before the questions of
// an update are asked (settleUpload).
func (m *Shell) watchAttach() tea.Cmd {
	for i := range m.servers {
		if you := m.servers[i].youID; you != "" {
			m.takeFiles(i, you)
		}
	}
	var cmd tea.Cmd
	switch taken := m.attachTaken; len(taken) {
	case 0:
	case 1:
		cmd = m.sayFile(func(file, _ string) string { return file + attachTakenOff }, taken[0], sanitize.Safe{})
	default:
		cmd = m.say(strconv.Itoa(len(taken))+" files"+attachTakenOff, stWarn)
	}
	m.attachTaken = nil
	away := m.draftAway()
	if a := m.attached[m.draftAt]; a != nil && !away && a.mark != textMarkOf(m.draft) {
		a.fresh = false
	}
	l := m.attach
	if l == nil {
		return cmd
	}
	if !away && !l.asking && l.mark != textMarkOf(m.draft) {
		l.fresh = false
	}
	you := m.servers[l.ref.srv].youID
	if l.user == "" {
		l.user = you
	}
	if m.cur != l.ref || m.draftAt != l.ref || l.had && m.viewRoom(l.ref) == nil || you != "" && you != l.user {
		m.endAttach()
		return tea.Batch(cmd, m.sayNotAttached(l.name))
	}
	return cmd
}

// attachReady reports that nothing is over the input, which holds the
// room's draft, so that a result can be used (B9).
func (m *Shell) attachReady() bool {
	return m.top() == modeInput && m.confirm == nil && !m.menuOpen() && !m.compShown() && m.pathc == nil &&
		!m.welcome && !m.draftAway() && m.draftJob == nil
}

// settleAttach attaches a picture, asks about another file, or puts the
// path into the text, once the input can take it (B6 to B9).
func (m *Shell) settleAttach() tea.Cmd {
	l := m.attach
	if l == nil || !l.done || l.asking || !m.attachReady() {
		return nil
	}
	command := isCommand(string(m.draft))
	var why fileWords
	if l.err == nil {
		why = m.lookLimits(l.ref.srv, l.file)
	}
	switch {
	case l.err == nil && why == nil && l.file.Picture && !l.file.Link:
		m.endAttachKept()
		m.attachFile(l)
		return nil
	case command:
		return nil // no path lands in a command (B9)
	case l.err == nil && why == nil:
		m.askAttach(l)
		return nil
	}
	m.endAttach()
	cmd := m.putPath(l.pasted, l.again)
	switch {
	case l.warn != "" && why != nil:
		return tea.Batch(cmd, m.sayWarned(why(sanitize.Line(l.file.Name).String(), ""), l.warn))
	case l.warn != "":
		return tea.Batch(cmd, m.sayWarned(l.err.Error(), l.warn))
	case why != nil:
		return tea.Batch(cmd, m.sayFile(why, sanitize.Line(l.file.Name), sanitize.Safe{}))
	case !l.again && noFileToSend(l.err):
		return cmd
	}
	said := m.say(l.err.Error(), stWarn)
	if errors.Is(l.err, sendfile.ErrNotFound) {
		m.notice.short = sanitize.Line("not found: " + l.path)
	}
	var folder *sendfile.OwnFolderError
	if errors.As(l.err, &folder) {
		m.notice.short = sanitize.Line(folder.Short())
	}
	return tea.Batch(cmd, said)
}

// sayWarned says why a file was not attached and, with it, warn: that its
// message may have been posted, which a narrow bar says alone (B20).
func (m *Shell) sayWarned(why, warn string) tea.Cmd {
	cmd := m.say(why+"; "+warn, stWarn)
	m.notice.short = sanitize.Line(warn)
	return cmd
}

// noSuchPath reports an error that means there is no file at a path: it is
// not found, or it can be none, as a long line of text that starts as a path
// (B1, B6).
func noSuchPath(err error) bool {
	return errors.Is(err, sendfile.ErrNotFound) || errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.ENOTDIR)
}

// noFileToSend reports an error of a paste that only means it is no file to send
// (B6): not found, or not a regular file.
func noFileToSend(err error) bool {
	var nr *safeopen.NotRegularError
	return noSuchPath(err) || errors.As(err, &nr)
}

// endAttachKept ends the look and leaves its file open, for attachFile.
func (m *Shell) endAttachKept() {
	if m.notice == m.attach.note {
		m.notice = nil
	}
	m.attach = nil
}

// attachFile gives the draft the file of l.
func (m *Shell) attachFile(l *attachLook) {
	if m.attached == nil {
		m.attached = map[roomRef]*attachment{}
	}
	m.attached[l.ref] = &attachment{file: l.file, pasted: l.pasted, path: l.path, user: l.user, again: l.again,
		fresh: true, mark: textMarkOf(m.draft)}
}

// putPath puts a paste into the text, as any paste: at the cursor, a step of
// undo (B6, B8, B14). A path that `e` puts back was not pasted at the cursor
// (B20): it is a word of its own there, and at the start of a text it goes to
// the end, so that it makes no command of a message. N116: a path alone in
// the text is no command either: Enter refuses it (looksLikePath).
func (m *Shell) putPath(pasted string, again bool) tea.Cmd {
	m.compPasted()
	if n := len(m.draft); again && n > 0 {
		if m.pos() == 0 {
			m.setPos(n)
		}
		at := m.pos()
		if !unicode.IsSpace(m.draft[at-1]) {
			pasted = " " + pasted
		}
		if at < n && !unicode.IsSpace(m.draft[at]) {
			pasted += " "
		}
	}
	return m.insert(pasted)
}

// attachAsk is the words of the question about a file that is no picture
// (B8).
type attachAsk struct {
	arrow            string // "" for no symlink
	name, real, base sanitize.Safe
	size             string
	// from and why are as uploadAsk's (M4.2b4, B9, B11).
	from bool
	why  string
}

func (q attachAsk) question() string {
	if q.why != "" {
		file := q.name.String()
		if q.arrow != "" {
			file += " (" + q.arrow + q.real.String() + ")"
		}
		return q.asIs(file)
	}
	in := q.size
	if q.arrow != "" {
		in = q.arrow + q.real.String() + ", " + q.size
	}
	if q.from {
		in = fromHEIC + in
	}
	return "attach " + q.name.String() + " (" + in + ")? y/N"
}

// asIs is the question about a HEIC that could not be converted, with the
// file named file (M4.2b4, B11).
func (q attachAsk) asIs(file string) string {
	return "can't convert " + file + ": " + q.why + "; attach it as it is? y/N"
}

func (q attachAsk) form(file string) string {
	if q.why != "" {
		return q.asIs(q.arrow + file)
	}
	return "attach " + q.arrow + file + " (" + q.size + ")? y/N"
}

func (q attachAsk) file() sanitize.Safe {
	if q.arrow != "" {
		return q.base
	}
	return q.name
}

func (q attachAsk) short() string { return q.form(q.file().String()) }

// narrow cuts the name, not under 4 cells, never the size or y/N.
// For a HEIC that could not be converted, the name goes next, and then the
// reason (M4.2b4, B13).
func (q attachAsk) narrow(cells int) string {
	avail := cells - sanitize.StringWidth(q.form(""))
	switch {
	case q.why != "" && avail < min(4, q.file().Width()):
		if s := q.why + "; attach as it is? y/N"; sanitize.StringWidth(s) <= cells {
			return s
		}
		return "attach HEIC as it is? y/N"
	case q.why == "" && avail < 4:
		return q.short()
	}
	return q.form(cutName(q.file(), avail))
}

// arrowOf is the mark before a symlink's target.
func (m *Shell) arrowOf() string {
	if m.opts.ASCII {
		return "-> "
	}
	return "→ "
}

// askAttach asks whether to attach the file of l (B8). Only y is a yes.
func (m *Shell) askAttach(l *attachLook) {
	f := l.file
	q := attachAsk{name: sanitize.Line(f.Name), size: fileSize(f.Size, false), from: f.FromHEIC, why: f.Why}
	if f.Link {
		q.arrow, q.real, q.base = m.arrowOf(), sanitize.Line(f.RealPath), sanitize.Line(filepath.Base(f.RealPath))
	}
	l.asking = true
	if m.notice == l.note {
		m.notice = nil
	}
	l.ask = &confirmState{
		question: q.question(),
		short:    q.short(),
		narrow:   q.narrow,
		anyNo:    true,
		settle:   true,
		yes: func() tea.Cmd {
			if m.attach == l {
				m.endAttachKept()
				m.attachFile(l)
			}
			return nil
		},
		no: func() tea.Cmd {
			if m.attach != l {
				return nil
			}
			m.attach = nil
			closeFile(l.file)
			return m.putPath(l.pasted, l.again)
		},
	}
	m.ask(l.ask)
}

// attachShown reports that the row of the attached file is drawn (B10).
func (m *Shell) attachShown() bool {
	return m.attached[m.draftAt] != nil && m.draftAt == m.cur && !m.welcome && !m.draftAway()
}

// attachHeight is the rows the attached file takes above the input.
func (m *Shell) attachHeight() int { return b2i(m.attachShown()) }

// attachRow draws the row at width w (B10): the hint goes first, then the
// name is cut, never the size.
func (m *Shell) attachRow(w int) line {
	f := m.attached[m.draftAt].file
	from := ""
	if f.FromHEIC {
		from = fromHEIC // M4.2b4, B9: after the hint, before the name is cut
	}
	row := sanitize.Line(m.fileMark() + sanitize.Line(f.Name).String() + " (" + from + fileSize(f.Size, false) + ")")
	if hint := "  " + m.glyphs().bksp + " takes it off"; row.Width()+sanitize.StringWidth(hint) <= w {
		return line{sp(row, stPlain), glyph(hint, stFaint)}.fit(w)
	}
	if from != "" && row.Width() <= w {
		return line{sp(row, stPlain)}.fit(w)
	}
	return line{sp(m.fileRow(&client.PostFile{Name: f.Name, Size: f.Size}, w), stPlain)}.fit(w)
}

// takeOff is Backspace or Ctrl+H at the start of the text (B13): it takes
// the file off, or ends the look. It reports whether the key is spent.
func (m *Shell) takeOff() (tea.Cmd, bool) {
	if m.pos() != 0 || m.draftAway() || m.draftAt != m.cur {
		return nil, false
	}
	a, l := m.attached[m.draftAt], m.attach
	switch {
	case a == nil && l == nil:
		return nil, false
	case m.within(m.backBefore, backHeld):
		return m.sayBackHeld(), true // a held key stops here
	case a != nil:
		delete(m.attached, m.draftAt)
		closeFile(a.file)
		cmd := m.sayFile(func(file, _ string) string { return file + " taken off" }, sanitize.Line(a.file.Name), sanitize.Safe{})
		m.notice.st = stPlain
		return cmd, true
	}
	m.endAttach()
	return m.sayNotAttached(l.name), true
}

// sayBackHeld says what one more press does, so that none is lost without a
// word (B13). During a look the words go with it, as `looking at` does.
func (m *Shell) sayBackHeld() tea.Cmd {
	again := m.glyphs().bksp + " again "
	if m.attached[m.draftAt] != nil {
		return m.sayWords(barWords{"press " + again + "to take the file off", again + "takes it off", stPlain})
	}
	cmd := m.sayWords(barWords{"press " + again + "to stop attaching", again + "stops it", stPlain})
	m.attach.note = m.notice
	return cmd
}

// undoAttach is Ctrl+Z right after the paste (B14): the file goes and the
// pasted path is in the text. It reports whether it was that. Over a command
// it is a plain undo: no path lands in one (B9).
func (m *Shell) undoAttach() (tea.Cmd, bool) {
	if m.draftAway() || m.draftAt != m.cur || isCommand(string(m.draft)) {
		return nil, false
	}
	if a := m.attached[m.draftAt]; a != nil {
		if !a.fresh || a.mark != textMarkOf(m.draft) {
			return nil, false
		}
		delete(m.attached, m.draftAt)
		closeFile(a.file)
		return m.putPath(a.pasted, a.again), true
	}
	if l := m.attach; l != nil && l.fresh && l.mark == textMarkOf(m.draft) {
		m.endAttach()
		return m.putPath(l.pasted, l.again), true
	}
	return nil, false
}

// moveFile takes the file of a draft typed where there was no room to the
// room the view moves to, as its text goes (B11; swapDraft). It never takes
// it to another server's room: it waits where it was, in the pane of a server
// without rooms. It runs before the drafts swap.
func (m *Shell) moveFile() tea.Cmd {
	if m.cur == m.draftAt {
		return nil
	}
	a := m.attached[m.draftAt]
	if a == nil {
		return nil
	}
	a.fresh = false // another visit (B14)
	if m.draftAt.id != "" || m.cur.srv != m.draftAt.srv || m.viewRoom(m.cur) == nil {
		return nil
	}
	delete(m.attached, m.draftAt)
	if m.attached[m.cur] != nil {
		closeFile(a.file)
		return m.sayNotAttached(sanitize.Line(a.file.Name))
	}
	m.attached[m.cur] = a
	return nil
}

// sizeChanged reports that the open file's size is no longer the one shown
// (B18). Stat runs apart from the loop; with no answer in statWait the
// write's own check decides.
func (m *Shell) sizeChanged(f *sendfile.File) bool {
	if f.File == nil {
		return false
	}
	stat := m.statFile
	if stat == nil {
		stat = (*os.File).Stat
	}
	got := make(chan int64, 1)
	go func() {
		size := f.Size
		if fi, err := stat(f.File); err == nil {
			size = fi.Size()
		}
		got <- size
	}()
	select {
	case n := <-got:
		return n != f.Size
	case <-time.After(statWait):
		return false
	}
}

// attachStops is why the draft with file a is not sent to ref now (B17,
// B18); no reports that it is not, and cmd says why.
func (m *Shell) attachStops(a *attachment, ref roomRef) (cmd tea.Cmd, no bool) {
	if r := m.uploadRefusal(ref); r != nil {
		return m.sayRefused(r), true
	}
	if why := m.uploadLimits(ref.srv, a.file); why != nil {
		return m.sayFile(why, sanitize.Line(a.file.Name), sanitize.Safe{}), true
	}
	if !m.sizeChanged(a.file) {
		return nil, false
	}
	name := sanitize.Line(a.file.Name)
	const long, short = " changed since it was attached: nothing sent", " changed: nothing sent"
	cmd = m.sayFile(func(file, _ string) string { return file + long }, name, sanitize.Safe{})
	m.notice.narrow = func(cells int) sanitize.Safe {
		words := long
		if name.Width()+sanitize.StringWidth(long) > cells {
			words = short
		}
		return sanitize.Line(cutName(name, max(cells-sanitize.StringWidth(words), 4)) + words)
	}
	return cmd, true
}

// sendAttached is Enter on a message, or on no text, with a file attached
// (B15, B17, B19).
func (m *Shell) sendAttached(a *attachment) tea.Cmd {
	ref := m.cur
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	if cmd, no := m.attachStops(a, ref); no {
		return cmd
	}
	if m.asksJoin(ref) {
		m.askJoinFile(a, ref)
		return nil
	}
	return m.postAttached(a, ref)
}

// askJoinFile asks /upload's question about a file for a room open to read
// (B19). Only y is a yes.
func (m *Shell) askJoinFile(a *attachment, ref roomRef) {
	f := a.file
	room := m.uploadRoom(ref)
	q := uploadAsk{join: true, name: sanitize.Line(f.Name), room: room, size: fileSize(f.Size, false), from: f.FromHEIC}
	if f.Link {
		q.arrow, q.real, q.base = m.arrowOf(), sanitize.Line(f.RealPath), sanitize.Line(filepath.Base(f.RealPath))
	}
	was := m.writerIn(ref)
	m.ask(&confirmState{
		question: q.question(),
		short:    q.short(),
		narrow:   q.narrow,
		anyNo:    true,
		settle:   true,
		yes: func() tea.Cmd {
			switch {
			case !m.sameWriter(ref, was):
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			case m.cur != ref || m.draftAt != ref || m.viewRoom(ref) == nil:
				return m.say("nothing sent: "+room.String()+" is no longer open", stPlain)
			case m.attached[ref] != a:
				return m.say(nothingSent, stPlain)
			}
			if cmd, no := m.attachStops(a, ref); no {
				return cmd
			}
			return m.postAttached(a, ref)
		},
		no: func() tea.Cmd { return m.say(nothingSent, stPlain) },
	})
}

// postAttached puts the draft and its file into the outbox as one message
// (B15), or says why not and keeps all.
func (m *Shell) postAttached(a *attachment, ref roomRef) tea.Cmd {
	typed := strings.TrimRight(string(m.draft), "\n")
	if blank, _ := draftKind(m.draft); blank {
		typed = ""
	}
	i, room := ref.srv, m.postPlace(ref)
	text := sanitize.Outgoing(strings.TrimPrefix(typed, "/")) // "//x" sends "/x"
	f := a.file
	post := client.Post{RoomID: room, Text: text, Format: "markdown", Mentions: m.sentMentions(i, room, text, m.draftMarkdown()),
		ReplyTo: m.replyID(), Join: m.peeking(ref), // N169: a target deleted meanwhile is sent as is
		Files: []client.PostFile{{File: f.File, Name: f.Name, Size: f.Size, Type: sendfile.ContentType(f.Name)}}}
	reply := m.reply
	key, err := m.postWith(i, post, reply)
	if err != nil {
		return m.sayFileNotSent(err) // a post not taken leaves the file open
	}
	delete(m.attached, ref) // the file is the session's
	// N108: `Try again` reads this line and posts a new message.
	n := &uploadNote{lines: []string{"/upload " + escapePath(a.path)}, pasted: a.pasted}
	if post.ReplyTo != "" {
		n.reply = reply
	}
	if room != "" {
		n.room = m.uploadRoom(ref)
	}
	if m.uploadNotes == nil {
		m.uploadNotes = map[replyCopyKey]*uploadNote{}
	}
	m.uploadNotes[replyCopyKey{i, key}] = n
	m.accepted(typed)
	m.reply = nil
	return nil
}

// escapePath is path p as one word that readWord reads back.
func escapePath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r == ' ' || r == '\t' || r == '\'' || r == '"' || r == '\\' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// editAttached is `e` on an unsent message made with an attached file
// (B20): its text comes back, and the file is looked at again. Where nothing
// can be opened its path goes in as text, but never into a command.
func (m *Shell) editAttached(o *outRow, n *uploadNote) tea.Cmd {
	if m.attached[m.cur] != nil || m.attach != nil {
		return m.say(attachHasFile, stWarn)
	}
	back := []rune(typedPost(string(cleanDraftText(o.e.Post.Text))))
	join := back
	switch {
	case len(back) == 0:
		join = m.draft
	case len(m.draft) > 0:
		join = append(append(append([]rune(nil), back...), '\n'), m.draft...)
	}
	if len(join) > maxDraft {
		return m.sayErr("no room in the input for it: d discards it")
	}
	i := m.cur.srv
	why := m.editOpensNone(o)
	if why != "" && len(back) == 0 && isCommand(string(m.draft)) {
		return m.say(attachHasCmd, stWarn)
	}
	e, ok := m.discardPost(i, o.e.Key)
	if !ok {
		return nil
	}
	end, may := "back in the input", m.mayWords(e)
	if may != "" {
		end += "; " + may
	}
	m.logEnded(i, e, m.glyphs().dash+end)
	m.holdLink(i, e)
	m.dropOut(i, e.Key)
	m.replaceText(join)
	m.inTop = 0
	m.setPos(len(back))
	m.replyFromEntry(o.e)
	m.toInput()
	words := ""
	switch {
	case e.State == client.Sending || e.State == client.Unconfirmed:
		words = end + ": check the room before sending it again"
	case may != "":
		words = may + ": check the room before sending it again"
	}
	paths := attachPaths(n.pasted)
	if why == "" && paths != nil {
		return m.startAttach(paths, n.pasted, true, words)
	}
	cmd := m.putPath(n.pasted, true)
	if words != "" {
		return tea.Batch(cmd, m.sayWarned(why, words))
	}
	return tea.Batch(cmd, m.say(why, stWarn))
}

// editOpensNone is why `e` on o, a message with a file, opens nothing now, ""
// where it looks at the file again (B20).
func (m *Shell) editOpensNone(o *outRow) string {
	s := &m.servers[m.cur.srv]
	switch {
	case m.opts.Files == nil || m.opts.Files.Open == nil:
		return "can't send a file here"
	case !s.takesFiles:
		return "this server doesn't take files"
	case addr.IsInsecure(s.addr):
		return "can't send a file: the connection to " + s.name().String() + " is not secure"
	case o.e.Post.RoomID != "" && o.e.Post.RoomID != m.cur.id:
		// The row of a room that is gone shows in another one: a file
		// goes to no other room than it was attached for.
		return sanitize.Line(postFile(o.e.Post).Name).String() + " was not attached"
	}
	return ""
}

// sayAway is a path pasted where the input does not have the keys (B21).
func (m *Shell) sayAway(s string) tea.Cmd {
	if m.opts.Files == nil || attachPaths(s) == nil {
		return nil
	}
	cmd := m.say(attachAway, stWarn)
	m.notice.short = sanitize.Line(attachAwayShort)
	return cmd
}
