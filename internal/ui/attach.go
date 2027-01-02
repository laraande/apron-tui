package ui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

// The files attached to the message being written (docs/DESIGN.md §8.7,
// "Attaching a file" and "Several files in one message"; slices M4.2b1 and
// M4.2b5, docs/briefs/M4.2b5.md): a paste that is only the paths of files is
// looked at apart from the screen, as /upload's is, and the files are shown
// above the text until Enter sends them with it in one message. They belong
// to the room's draft: they are kept by the room, so that whatever sets the
// draft aside leaves them.

const (
	// maxPastedPath is the longest line, in bytes, a paste is read as a
	// path (B1).
	maxPastedPath = 8 << 10
	// backHeld: a Backspace this soon after another is a held key, which
	// takes no file off (B13). Taps come slower, a held key's repeats faster.
	backHeld = 300 * time.Millisecond
	// statWait is how long Enter waits for the sizes of the files (B18;
	// M4.2b5, B16).
	statWait = 100 * time.Millisecond
	// shownFiles is the most files that have a row of their own (M4.2b5, B11).
	shownFiles = 3
)

// The words of the bar.
const (
	attachMany      = "at most 10 files in a message: the paths are in the text"
	attachManyShort = "at most 10 files"
	attachNoTake    = "this server doesn't take files"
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

// attachment is one file of a room's draft.
type attachment struct {
	file *sendfile.File
	// path is the path that opened the file; word is what `e` puts back for
	// this file alone: the paste as it came, or, of a paste of several, the
	// path as rex types it (M4.2b5, B17).
	path, word string
	// user is your user_id when it was attached (B12), a new one of the same
	// account included (renameFiles).
	user string
	// paste is the paste the file came with, shared by its files.
	paste *pastedFiles
}

// pastedFiles is what Ctrl+Z after a paste takes back (M4.2b1, B14; M4.2b5,
// B14).
type pastedFiles struct {
	// text is what goes in the text in place of the files; apart: as a word
	// of its own (M4.2b5, B6).
	text  string
	apart bool
	// fresh: the text has not changed since the files were attached, in this
	// visit to the room, and none was taken off; mark is that text.
	fresh bool
	mark  textMark
}

// looked is the end of the opening of one path.
type looked struct {
	path string
	file *sendfile.File
	err  error
}

// attachLook is one paste being looked at, from the paste until its files
// are attached or its paths are in the text: waiting behind another (not
// started), running (done false), held, or asked about (asking). It is apart
// from /upload's look (B5).
type attachLook struct {
	seq uint64
	ref roomRef
	// had: the room was one in view at the paste.
	had          bool
	pasted, user string
	// tries are the paths one file may be at; files, of a paste or an `e` of
	// several, is nil for one file, and line the paste as it stands, tried
	// where one of files is not found (M4.2b5, B1).
	tries, files []string
	line         string
	name         sanitize.Safe
	note         *barNotice
	// again: `e` on an unsent message looks again, and says a path that is
	// not found (B20). warn is what stays to be said of that message, that it
	// may have been posted, "" for nothing.
	again bool
	warn  string
	// waited: it waited behind another (M4.2b5, B6). noTake: the server took
	// no files at its turn (B10).
	waited, noTake bool
	// beside: the text of another paste went into the input meanwhile, so
	// that this one's goes in apart (B6).
	beside bool
	// fresh and mark are as pastedFiles', since the paste (B14).
	fresh bool
	mark  textMark
	done  bool
	got   []looked
	// asked says which questions are answered, the others' and the
	// unconverted photos' (M4.2b5, B8, B9); skip the files `e`'s no left
	// (B18).
	asked [2]bool
	skip  map[int]bool
	// asking and ask: a question is open.
	asking bool
	ask    *confirmState
	// cancel stops the look before its next file, and its conversion (M4.2b4,
	// B16).
	cancel context.CancelFunc
}

// count is the files the paste names.
func (l *attachLook) count() int { return max(len(l.files), 1) }

// attachLookedMsg is the end of look seq; line: the paste as it stands was a
// path (M4.2b5, B1).
type attachLookedMsg struct {
	seq  uint64
	got  []looked
	line bool
}

// pastedPaths is what a paste names (M4.2b5, B1): n files, 0 where it is no
// path. For one file, paths are those it may be at (attachPaths). For
// several, each is a file, nil where there are more than client.MaxFiles, and
// line the paste as it stands, "" where it is no path.
type pastedPaths struct {
	paths []string
	n     int
	line  string
}

// readPaste reads the paste s. One of several paths is one line whose words,
// read as /upload reads a path, are two or more and each start as one path
// does (attachPaths).
func readPaste(s string) pastedPaths {
	one := attachPaths(s)
	line := strings.TrimFunc(s, unicode.IsSpace)
	none := pastedPaths{paths: one, n: min(len(one), 1)}
	if strings.Count(strings.TrimRight(cleanTyped(s), "\n"), "\n") >= pasteAsk {
		return none
	}
	if line == "" || len(line) > maxPastedPath || strings.ContainsAny(line, pathBreaks) || cleanTyped(line) != line {
		return none
	}
	rs := []rune(line)
	var paths []string
	n := 0
	for i := 0; i < len(rs); {
		if rs[i] == ' ' || rs[i] == '\t' {
			i++
			continue
		}
		var b strings.Builder
		end, quote, esc := readWord(rs, i, func(r rune, _ int, _ bool) { b.WriteRune(r) }, func(int) {})
		if quote != 0 || esc || !startsAsPath(string(rs[i:end])) || !pathStarts(b.String()) {
			return none
		}
		if n++; n <= client.MaxFiles {
			paths = append(paths, b.String())
		}
		i = end
	}
	if n < 2 {
		return none
	}
	r := pastedPaths{paths: paths, n: n}
	if n > client.MaxFiles {
		r.paths = nil
	}
	if pathStarts(line) {
		r.line = line
	}
	return r
}

// startsAsPath reports text as typed that starts as a pasted path does
// (M4.2b1, B1): with ~/, or with / and another / before its first space, a
// quote before it passed over.
func startsAsPath(s string) bool {
	if s != "" && (s[0] == '\'' || s[0] == '"') {
		s = s[1:]
	}
	before, _, _ := strings.Cut(s, " ")
	return strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "/") && strings.Count(before, "/") >= 2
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
	if !startsAsPath(line) {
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

// draftCommand reports a draft that is a command: one line that looks like a
// path is ordinary text for attaching (M4.2b5, B6).
func (m *Shell) draftCommand() bool {
	s := string(m.draft)
	return isCommand(s) && !looksLikePath(s)
}

// takesNow reports that the place of ref takes files now.
func (m *Shell) takesNow(ref roomRef) bool {
	if m.opts.Files == nil || m.opts.Files.Open == nil || ref.srv < 0 || ref.srv >= len(m.servers) {
		return false
	}
	s := &m.servers[ref.srv]
	// B3: not connected, the server's last word holds.
	return s.takesFiles && !addr.IsInsecure(s.addr) && (!m.peeking(ref) || !m.lacksRooms(ref.srv)) && !noPlace(s, m.postPlace(ref))
}

// attachTakes reports that a path pasted into the input now may be attached
// (B2); else it goes in as text, with nothing opened.
func (m *Shell) attachTakes() bool {
	return !m.draftAway() && !m.draftCommand() && m.takesNow(m.cur)
}

// filesHeld counts the files attached to the draft and those of the pastes
// looked at or waiting (M4.2b5, B2).
func (m *Shell) filesHeld() int {
	n := len(m.attached[m.draftAt])
	for _, l := range m.looks() {
		n += l.count()
	}
	return n
}

// looks are the paste looked at and those that wait, in the order pasted.
func (m *Shell) looks() []*attachLook {
	if m.attach == nil {
		return m.queued
	}
	return append([]*attachLook{m.attach}, m.queued...)
}

// newestLook is the paste pasted last, nil for none.
func (m *Shell) newestLook() *attachLook {
	if n := len(m.queued); n > 0 {
		return m.queued[n-1]
	}
	return m.attach
}

// dropNewest ends the paste pasted last: one that waits was never opened.
func (m *Shell) dropNewest() {
	if n := len(m.queued); n > 0 {
		m.queued = m.queued[:n-1]
		return
	}
	m.endAttach()
}

// pasteInput is a paste into the input: paths attach their files, any other
// text goes in (paste.go).
func (m *Shell) pasteInput(s string) tea.Cmd {
	r := readPaste(s)
	if r.n == 0 {
		return m.paste(s)
	}
	apart := looksLikePath(string(m.draft))
	if !m.attachTakes() {
		if !m.draftAway() {
			if apart || m.betweenSlashes() {
				return m.putPath(s, true) // M4.2b5, B6
			}
			m.pathPut()
		}
		return m.paste(s)
	}
	if held := m.filesHeld(); held+r.n > client.MaxFiles {
		// B2: nothing is opened. Beside other pastes it stands apart (B6).
		cmd := m.putPath(s, apart || held > 0)
		said := m.sayWords(barWords{attachMany, attachManyShort, stWarn})
		m.attachSaid = m.notice
		return tea.Batch(cmd, said)
	}
	l := m.newLook(s, false, "")
	if r.n == 1 {
		l.tries, l.name = r.paths, sanitize.Line(filepath.Base(r.paths[0]))
	} else {
		l.files, l.line = r.paths, r.line
	}
	if m.attach != nil || len(m.queued) > 0 {
		l.waited = true // B5
		m.queued = append(m.queued, l)
		m.comp.closed = true
		m.pasteTyped(l.ref)
		return nil
	}
	return m.begin(l)
}

// newLook is the look of a paste made now in the room in view.
func (m *Shell) newLook(pasted string, again bool, warn string) *attachLook {
	ref := m.cur
	return &attachLook{ref: ref, had: m.viewRoom(ref) != nil, pasted: pasted, user: m.servers[ref.srv].youID,
		again: again, warn: warn, fresh: true, mark: textMarkOf(m.draft)}
}

// pasteTyped counts a paste as typing in room ref: the view stays, and a
// follow ends (B5).
func (m *Shell) pasteTyped(ref roomRef) {
	m.userMoved()
	if m.roomOf(ref) != nil {
		m.moved = true
	}
}

// startAttach opens the one file of paste pasted, at one of paths, apart from
// the UI's loop (B5). words, when not "", stand in place of `looking at`.
func (m *Shell) startAttach(paths []string, pasted string, again bool, words string) tea.Cmd {
	l := m.newLook(pasted, again, words)
	l.tries, l.name = paths, sanitize.Line(filepath.Base(paths[0]))
	return m.begin(l)
}

// begin makes l the look under way and opens its files, one after another
// (M4.2b5, B4).
func (m *Shell) begin(l *attachLook) tea.Cmd {
	m.attachSeq++
	l.seq = m.attachSeq
	m.attach = l
	m.comp.closed = true
	if !l.waited { // one that waited counted when it was pasted (M4.2b5, B5)
		m.pasteTyped(l.ref)
	}
	var cmd tea.Cmd
	switch {
	case l.warn != "":
		cmd = m.say(l.warn, stWarn)
		m.attachSaid = m.notice
	case l.waited && m.notice != nil && m.notice == m.attachSaid:
		// M4.2b5, B10: those words stand.
	default:
		cmd = m.sayAttachLooking()
	}
	open, seq := m.opts.Files.Open, l.seq
	convert := m.opts.Files.Convert
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	tries, files, line, again := l.tries, l.files, l.line, l.again
	return tea.Batch(cmd, func() tea.Msg {
		msg := attachLookedMsg{seq: seq}
		// drop closes what was opened: the look ended.
		drop := func() tea.Msg {
			for _, g := range msg.got {
				closeFile(g.file)
			}
			msg.got = nil
			return msg
		}
		one := func(p string) looked {
			f, err := open(p)
			return looked{p, f, err}
		}
		if files == nil {
			var g looked
			for _, p := range tries { // B1: at most two opens
				if g = one(p); !noSuchPath(g.err) {
					break
				}
			}
			msg.got = []looked{g}
		} else {
			missing := false
			for _, p := range files {
				if ctx.Err() != nil {
					return drop()
				}
				g := one(p)
				msg.got = append(msg.got, g)
				missing = missing || noSuchPath(g.err)
			}
			if missing && line != "" {
				if ctx.Err() != nil {
					return drop()
				}
				if g := one(line); !noSuchPath(g.err) {
					drop()
					msg.got, msg.line = []looked{g}, true
				}
			}
		}
		// Where a paste attaches none, nothing is converted.
		if !again && notOpened(msg.got) || convert == nil {
			return msg
		}
		for i := range msg.got {
			// The first is told so from its start (M4.2b4, B16).
			if i > 0 && ctx.Err() != nil {
				return drop()
			}
			if g := &msg.got[i]; g.err == nil && g.file != nil && g.file.HEIC {
				g.file = convert(ctx, g.file)
			}
		}
		return msg
	})
}

// notOpened reports that a path of got could not be opened.
func notOpened(got []looked) bool {
	return slices.ContainsFunc(got, func(g looked) bool { return g.err != nil })
}

// startNext gives the first paste that waits its turn (M4.2b5, B5). Where the
// server takes no files any more it is not opened (B10).
func (m *Shell) startNext() tea.Cmd {
	l := m.queued[0]
	m.queued = m.queued[1:]
	if !m.takesNow(l.ref) {
		m.attach, l.done, l.noTake, l.cancel = l, true, true, func() {}
		return nil
	}
	return m.begin(l)
}

// lookConverts reports that a look is said as a conversion, by its names
// (M4.2b4, B10; M4.2b5, B4).
func (m *Shell) lookConverts(l *attachLook) bool {
	if l.files == nil {
		return m.converts(l.name.String())
	}
	return slices.ContainsFunc(l.files, func(p string) bool { return m.converts(filepath.Base(p)) })
}

// sayAttachLooking says that the files are looked at (B5, B16).
func (m *Shell) sayAttachLooking() tea.Cmd {
	l := m.attach
	verb := "looking at "
	if m.lookConverts(l) {
		verb = "converting "
	}
	var cmd tea.Cmd
	if l.files != nil {
		cmd = m.say(verb+strconv.Itoa(l.count())+" files"+m.glyphs().ell, stPlain)
	} else {
		cmd = m.sayFile(func(file, _ string) string { return verb + file + m.glyphs().ell }, l.name, sanitize.Safe{})
		m.notice.st = stPlain
	}
	l.note = m.notice
	return cmd
}

// attachLooked keeps the end of a look until it can be used (settleAttach).
// The files of a look that ended are closed.
func (m *Shell) attachLooked(msg attachLookedMsg) {
	l := m.attach
	if l == nil || l.seq != msg.seq || l.done {
		for _, g := range msg.got {
			closeFile(g.file)
		}
		return
	}
	l.cancel() // the look has its result
	l.done, l.got = true, msg.got
	if msg.line {
		l.files, l.name = nil, sanitize.Line(filepath.Base(msg.got[0].path))
	}
}

// closeLook closes every file a look holds.
func closeLook(l *attachLook) {
	for _, g := range l.got {
		closeFile(g.file)
	}
}

// endAttach ends the look under way: its files are closed, its `looking at`
// goes, and an open question closes by itself (B9, B22).
func (m *Shell) endAttach() {
	l := m.attach
	if l == nil {
		return
	}
	m.attach = nil
	l.cancel()
	closeLook(l)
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

// endLooks ends the paste looked at and those that wait, and gives the number
// of their files.
func (m *Shell) endLooks() int {
	n := 0
	for _, l := range m.looks() {
		n += l.count()
	}
	m.queued = nil
	m.endAttach()
	return n
}

// sayDropped is the words for n files that end, name being the one (M4.2b5,
// B7).
func (m *Shell) sayDropped(n int, name sanitize.Safe) tea.Cmd {
	if n == 1 {
		return m.sayNotAttached(name)
	}
	return m.say(strconv.Itoa(n)+" files were not attached", stWarn)
}

// takeFiles closes the files of server i's drafts that the account now does
// not own: user is who you are, "" where every one of them goes (B12). The
// words are said at the end of the update.
func (m *Shell) takeFiles(i int, user string) {
	for ref, files := range m.attached {
		if ref.srv != i {
			continue
		}
		kept := files[:0]
		for _, a := range files {
			if a.user == "" {
				a.user = user
			}
			if user == "" || a.user != user {
				closeFile(a.file)
				m.attachTaken = append(m.attachTaken, sanitize.Line(a.file.Name))
				continue
			}
			kept = append(kept, a)
		}
		if len(kept) == 0 {
			delete(m.attached, ref)
		} else {
			m.attached[ref] = kept
		}
	}
}

// renameFiles gives the files of server i's drafts, and the looks there, your
// new user_id: the account is the same one (B12).
func (m *Shell) renameFiles(i int, from, to string) {
	for ref, files := range m.attached {
		if ref.srv == i {
			for _, a := range files {
				if a.user == from {
					a.user = to
				}
			}
		}
	}
	for _, l := range m.looks() {
		if l.ref.srv == i && l.user == from {
			l.user = to
		}
	}
}

// watchAttach ends what the account or a move of the view took away, and
// notes a change of the text (B9, B12, B14). Attached files that the account
// took and the looks that end with them are said together (M4.2b5, B7). It
// runs before the questions of an update are asked (settleUpload).
func (m *Shell) watchAttach() tea.Cmd {
	for i := range m.servers {
		if you := m.servers[i].youID; you != "" {
			m.takeFiles(i, you)
		}
	}
	away := m.draftAway()
	if !away {
		for _, a := range m.attached[m.draftAt] {
			if a.paste != nil && a.paste.mark != textMarkOf(m.draft) {
				a.paste.fresh = false
			}
		}
	}
	looks := m.looks()
	gone := false
	for _, l := range looks {
		if !away && !l.asking && l.mark != textMarkOf(m.draft) {
			l.fresh = false
		}
		you := m.servers[l.ref.srv].youID
		if l.user == "" {
			l.user = you
		}
		gone = gone || m.cur != l.ref || m.draftAt != l.ref || l.had && m.viewRoom(l.ref) == nil || you != "" && you != l.user
	}
	ended := 0
	if gone {
		ended = m.endLooks()
	}
	taken := m.attachTaken
	m.attachTaken = nil
	switch n := len(taken) + ended; {
	case n == 0:
		return nil
	case len(taken) == 0:
		return m.sayDropped(n, looks[0].name)
	case n == 1:
		return m.sayFile(func(file, _ string) string { return file + attachTakenOff }, taken[0], sanitize.Safe{})
	default:
		return m.say(strconv.Itoa(n)+" files"+attachTakenOff, stWarn)
	}
}

// attachReady reports that nothing is over the input, which holds the
// room's draft, so that a result can be used (B9).
func (m *Shell) attachReady() bool {
	return m.top() == modeInput && m.confirm == nil && !m.menuOpen() && !m.compShown() && m.pathc == nil &&
		!m.welcome && !m.draftAway() && m.draftJob == nil
}

// settleAttaches uses the result of the look under way and gives those that
// wait their turn, as far as the input can take them.
func (m *Shell) settleAttaches() tea.Cmd {
	cmd := m.settleAttach()
	for m.attach == nil && len(m.queued) > 0 {
		cmd = tea.Batch(cmd, m.startNext())
		cmd = tea.Batch(cmd, m.settleAttach())
	}
	return cmd
}

// classify sorts the results of l: why holds the server's limits' words, bad
// the files that can't be sent, others those to ask about, photos the HEICs
// that could not be converted (M4.2b5, B3, B8, B9).
func (m *Shell) classify(l *attachLook) (bad []bool, why []fileWords, others, photos []int) {
	bad, why = make([]bool, len(l.got)), make([]fileWords, len(l.got))
	// Where a file of a paste was not opened, its HEICs were not converted
	// (begin): the limits say nothing of them, and the bar names that file.
	left := !l.again && notOpened(l.got) && m.opts.Files.Convert != nil
	for i, g := range l.got {
		if g.err == nil && (!left || !g.file.HEIC) {
			why[i] = m.lookLimits(l.ref.srv, g.file)
		}
		switch f := g.file; {
		case g.err != nil || why[i] != nil:
			bad[i] = true
		case f.Why != "":
			photos = append(photos, i)
		case !f.Picture || f.Link:
			others = append(others, i)
		}
	}
	return bad, why, others, photos
}

// settleAttach attaches the files, asks about those that are no pictures, or
// puts the paste into the text, once the input can take it (B6 to B9).
func (m *Shell) settleAttach() tea.Cmd {
	l := m.attach
	if l == nil || !l.done || l.asking || !m.attachReady() {
		return nil
	}
	command := m.draftCommand()
	if l.noTake {
		if command {
			return nil
		}
		m.endAttach()
		cmd := m.putPaste(l)
		said := m.say(attachNoTake, stWarn)
		m.attachSaid = m.notice
		return tea.Batch(cmd, said)
	}
	bad, why, others, photos := m.classify(l)
	first := slices.Index(bad, true)
	// `e` on several attaches those that can be sent (B17).
	if first >= 0 && (!l.again || len(l.got) == 1) {
		if command {
			return nil // no path lands in a command (B9)
		}
		return m.refusePaste(l, first, why[first])
	}
	switch {
	case command && (len(others) > 0 || len(photos) > 0 || first >= 0):
		return nil
	case len(others) > 0 && !l.asked[0]:
		m.askAttach(l, others, 0)
		return nil
	case len(photos) > 0 && !l.asked[1]:
		m.askAttach(l, photos, 1)
		return nil
	}
	return m.finishAttach(l)
}

// putPaste puts the paste of l into the text (B6).
func (m *Shell) putPaste(l *attachLook) tea.Cmd {
	return m.putPath(l.pasted, l.goesApart() || looksLikePath(string(m.draft)))
}

// goesApart reports a paste that goes into the text as a word of its own,
// whatever text is there (M4.2b5, B6).
func (l *attachLook) goesApart() bool { return l.again || l.waited || l.beside }

// pathPut notes, for the looks not ended, that a paste's text goes in (B6).
func (m *Shell) pathPut() {
	for _, l := range m.looks() {
		l.beside = true
	}
}

// refusePaste ends l, whose file i can't be sent: none attaches and the paste
// is in the text (M4.2b5, B3).
func (m *Shell) refusePaste(l *attachLook, i int, why fileWords) tea.Cmd {
	g := l.got[i]
	several := len(l.got) > 1
	none := !l.again
	for _, o := range l.got {
		none = none && o.err != nil && noFileToSend(o.err)
	}
	var name sanitize.Safe
	if g.file != nil {
		name = sanitize.Line(g.file.Name)
	}
	m.endAttach()
	cmd := m.putPaste(l)
	var said tea.Cmd
	switch {
	case l.warn != "" && why != nil:
		said = m.sayWarned(why(name.String(), ""), l.warn)
	case l.warn != "":
		said = m.sayWarned(g.err.Error(), l.warn)
	case why != nil:
		said = m.sayFile(why, name, sanitize.Safe{})
	case none:
		return cmd
	case several && noFileToSend(g.err):
		reason := missingWords(g.err)
		said = m.sayFile(func(file, _ string) string { return file + ": " + reason + ", nothing attached" },
			sanitize.Line(filepath.Base(g.path)), sanitize.Safe{})
	default:
		said = m.say(g.err.Error(), stWarn)
		if errors.Is(g.err, sendfile.ErrNotFound) {
			m.notice.short = sanitize.Line("not found: " + g.path)
		}
		var folder *sendfile.OwnFolderError
		if errors.As(g.err, &folder) {
			m.notice.short = sanitize.Line(folder.Short())
		}
	}
	m.attachSaid = m.notice
	return tea.Batch(cmd, said)
}

// missingWords says that a path of several is no file to send (noFileToSend).
func missingWords(err error) string {
	if noSuchPath(err) {
		return "not found"
	}
	return "not a file"
}

// finishAttach attaches the files of l that can be sent and were not left by
// a no; the paths of the others, of an `e` of several, go into the text in one
// step (M4.2b5, B17, B18). The server's limits may have changed while a
// question was open: a paste of several then attaches none (B3); one file
// attaches, and Enter looks at them again.
func (m *Shell) finishAttach(l *attachLook) tea.Cmd {
	bad, why, _, _ := m.classify(l)
	several := len(l.got) > 1
	first := slices.Index(bad, true)
	switch {
	case first >= 0 && !several:
		bad, first = []bool{false}, -1
	case first >= 0 && !l.again:
		return m.refusePaste(l, first, why[first])
	}
	m.endAttachKept()
	rec := &pastedFiles{text: l.pasted, apart: l.goesApart(), fresh: true}
	var kept, back []string
	var files []*attachment
	for i, g := range l.got {
		word := l.pasted
		if several {
			word = escapePath(g.path)
		}
		if bad[i] || l.skip[i] {
			closeFile(g.file)
			back = append(back, word)
			continue
		}
		kept = append(kept, word)
		files = append(files, &attachment{file: g.file, path: g.path, word: word, user: l.user, paste: rec})
	}
	if l.again && several {
		rec.text = strings.Join(kept, " ")
	}
	if len(files) > 0 {
		if m.attached == nil {
			m.attached = map[roomRef][]*attachment{}
		}
		m.attached[l.ref] = append(m.attached[l.ref], files...)
	}
	var cmd tea.Cmd
	if len(back) > 0 {
		cmd = m.putPath(strings.Join(back, " "), true)
	}
	rec.mark = textMarkOf(m.draft) // B19: putting those in is no change
	if first >= 0 {
		cut := cmd != nil // insert says so only where the text was cut
		cmd = tea.Batch(cmd, m.sayLeftOut(l, first, why[first], bad, cut))
		m.attachSaid = m.notice // B10
	}
	return cmd
}

// sayLeftOut names the first file `e` could not attach, and why (M4.2b5, B17);
// cut: the input, filled during the look, had no room for every path.
func (m *Shell) sayLeftOut(l *attachLook, i int, why fileWords, bad []bool, cut bool) tea.Cmd {
	g := l.got[i]
	more := 0
	for _, b := range bad {
		more += b2i(b)
	}
	also := ""
	if more > 1 {
		also = " and " + strconv.Itoa(more-1) + " more"
	}
	var reason string
	switch {
	case why != nil && g.file.Why != "":
		reason = why("it", "") // lookLimits: `can't convert it: …`
	case why != nil:
		reason = strings.TrimPrefix(strings.TrimPrefix(why("", ""), " is "), ": ")
	case noFileToSend(g.err):
		reason = missingWords(g.err)
	default:
		// The error names the file by its path (sendfile.Open).
		reason = strings.Replace(g.err.Error(), g.path, "it", 1)
	}
	end := ", its path is in the text"
	if cut {
		end = ", no room in the input for its whole path"
	}
	words := func(file, _ string) string { return file + also + ": " + reason + end }
	name := sanitize.Line(filepath.Base(g.path))
	if l.warn != "" {
		return m.sayWarned(words(name.String(), ""), l.warn)
	}
	return m.sayFile(words, name, sanitize.Safe{})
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

// endAttachKept ends the look and leaves its files open, for finishAttach.
func (m *Shell) endAttachKept() {
	if m.notice == m.attach.note {
		m.notice = nil
	}
	m.attach = nil
}

// putPath puts a paste into the text, as any paste: at the cursor, a step of
// undo (B6, B8, B14). A path that `e` puts back was not pasted at the cursor
// (B20): it is a word of its own there, and at the start of a text, or where
// it would part a word so (inPathWord), it goes to the end, so that it makes
// no command of a message. N116: a path alone in the text is no command
// either: Enter refuses it (looksLikePath).
func (m *Shell) putPath(pasted string, again bool) tea.Cmd {
	m.compPasted()
	m.pathPut()
	if n := len(m.draft); n > 0 && (again || m.betweenSlashes()) {
		if m.pos() == 0 || m.inPathWord() {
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
	cmd := m.insert(pasted)
	if cmd != nil {
		m.attachSaid = m.notice // a part was left out (M4.2b5, B10)
	}
	return cmd
}

// inPathWord reports the cursor where a space would make a command of the
// draft: inside the first word of a line that looks like a path, or between
// the two / of a message that starts with them (N116; M4.2b5, B6).
func (m *Shell) inPathWord() bool {
	s, at := string(m.draft), m.pos()
	if looksLikePath(s) {
		return at < len([]rune(pathWordOf(s)))
	}
	return m.betweenSlashes()
}

// betweenSlashes reports the cursor between the two / that start a message: a
// path pasted alone goes to the end there too, as one with a space before it
// would make a command of the message (N116).
func (m *Shell) betweenSlashes() bool {
	return m.pos() == 1 && strings.HasPrefix(string(m.draft), "//")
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

// askAttach asks whether to attach the files at idx of l (B8): stage 0 those
// that are no pictures, stage 1 the photos that could not be converted
// (M4.2b5, B8, B9). Only y is a yes.
func (m *Shell) askAttach(l *attachLook, idx []int, stage int) {
	var question, short string
	var narrow func(int) string
	if len(idx) == 1 {
		f := l.got[idx[0]].file
		q := attachAsk{name: sanitize.Line(f.Name), size: fileSize(f.Size, false), from: f.FromHEIC, why: f.Why}
		if f.Link {
			q.arrow, q.real, q.base = m.arrowOf(), sanitize.Line(f.RealPath), sanitize.Line(filepath.Base(f.RealPath))
		}
		question, short, narrow = q.question(), q.short(), q.narrow
	} else {
		q := m.severalAsk(l, idx, stage)
		question, short, narrow = q.question(), q.short(), q.narrow
	}
	l.asking = true
	if m.notice == l.note {
		m.notice = nil
	}
	answered := func() tea.Cmd {
		l.asking, l.asked[stage] = false, true
		if _, _, others, photos := m.classify(l); len(others) > 0 && !l.asked[0] || len(photos) > 0 && !l.asked[1] {
			return nil // settleAttach asks the next
		}
		return m.finishAttach(l)
	}
	l.ask = &confirmState{
		question: question,
		short:    short,
		narrow:   narrow,
		anyNo:    true,
		settle:   true,
		yes: func() tea.Cmd {
			if m.attach != l {
				return nil
			}
			return answered()
		},
		no: func() tea.Cmd {
			if m.attach != l {
				return nil
			}
			// B18: `e`'s no puts those files' paths in the text.
			if l.again && len(l.got) > 1 {
				if l.skip == nil {
					l.skip = map[int]bool{}
				}
				for _, i := range idx {
					l.skip[i] = true
				}
				return answered()
			}
			m.attach = nil
			closeLook(l)
			return m.putPaste(l)
		},
	}
	m.ask(l.ask)
}

// attachShown reports that the rows of the attached files are drawn (B10).
func (m *Shell) attachShown() bool {
	return len(m.attached[m.draftAt]) > 0 && m.draftAt == m.cur && !m.welcome && !m.draftAway()
}

// attachLayout is the rows the attached files and the bar over the input take
// (M4.2b5, B11, B12). The files' rows are at most 4 from a height of 16, 3
// from 12, 2 from 8, else 1, and fewer while the pane has under 3 rows; then
// the bar gives way (M4.2b1, B10).
func (m *Shell) attachLayout() (rows, bar int) {
	bar = m.barRows()
	if !m.attachShown() {
		return 0, bar
	}
	n := len(m.attached[m.draftAt])
	limit := 1
	switch {
	case m.height >= 16:
		limit = 4
	case m.height >= 12:
		limit = 3
	case m.height >= 8:
		limit = 2
	}
	rows = n
	if n > shownFiles {
		rows = shownFiles + 1
	}
	rows = min(rows, limit)
	free := m.height - 1 - m.ruleRows() - m.inputHeight() - m.compHead() - bar
	for rows > 1 && free-rows < 3 {
		rows--
	}
	if bar > 0 && free-rows < 1 {
		bar = 0
	}
	return rows, bar
}

// attachHeight is the rows the attached files take above the input.
func (m *Shell) attachHeight() int {
	rows, _ := m.attachLayout()
	return rows
}

// allRows reports that every attached file has a row of its own (M4.2b5,
// B15).
func (m *Shell) allRows() bool {
	n := len(m.attached[m.draftAt])
	return n <= shownFiles && m.attachHeight() >= n
}

// attachRows draws the rows at width w (M4.2b5, B11, B12): the last files, and
// over them the line of those that don't show.
func (m *Shell) attachRows(w int) []line {
	files := m.attached[m.draftAt]
	n, rows := len(files), m.attachHeight()
	if n > 1 && rows == 1 {
		return []line{m.attachOneRow(files, w)}
	}
	var out []line
	shown := n
	if rows < n || n > shownFiles {
		shown = rows - 1
		hidden := n - shown
		noun := " files, "
		if hidden == 1 {
			noun = " file, "
		}
		text := m.fileMark() + strconv.Itoa(hidden) + " more" + noun + totalSize(files) + " in all"
		out = append(out, line{glyph(text, stFaint)}.fit(w))
	}
	for i, a := range files[n-shown:] {
		out = append(out, m.attachRow(a.file, w, i == shown-1))
	}
	return out
}

// totalSize is the size of the files together.
func totalSize(files []*attachment) string {
	var n int64
	for _, a := range files {
		n += a.file.Size
	}
	return fileSize(n, false)
}

// takeOffHint is the words after the last file's row.
func (m *Shell) takeOffHint() string { return "  " + m.glyphs().bksp + " takes it off" }

// attachOneRow is the one row of several files, naming the last (M4.2b5, B12):
// the hint goes first, then the total, then the name is cut.
func (m *Shell) attachOneRow(files []*attachment, w int) line {
	f := files[len(files)-1].file
	more := " and " + strconv.Itoa(len(files)-1) + " more"
	tail := ", " + totalSize(files) + " in all"
	head := sanitize.Line(m.fileMark() + sanitize.Line(f.Name).String() + " (" + fileSize(f.Size, false) + ")" + more)
	if head.Width()+sanitize.StringWidth(tail) <= w {
		full := sanitize.Line(head.String() + tail)
		if full.Width()+sanitize.StringWidth(m.takeOffHint()) <= w {
			return line{sp(full, stPlain), glyph(m.takeOffHint(), stFaint)}.fit(w)
		}
		return line{sp(full, stPlain)}.fit(w)
	}
	if head.Width() <= w {
		return line{sp(head, stPlain)}.fit(w)
	}
	name := sanitize.Line(f.Name)
	rest := " (" + fileSize(f.Size, false) + ")" + more
	if room := w - sanitize.StringWidth(m.fileMark()) - sanitize.StringWidth(rest); room < name.Width() {
		name = sanitize.Line(cutName(name, max(room, 4)))
	}
	return line{sp(sanitize.Line(m.fileMark()+name.String()+rest), stPlain)}.fit(w)
}

// attachRow draws the row of file f at width w (B10): the hint goes first,
// then the name is cut, never the size.
func (m *Shell) attachRow(f *sendfile.File, w int, hinted bool) line {
	from := ""
	if f.FromHEIC {
		from = fromHEIC // M4.2b4, B9: after the hint, before the name is cut
	}
	row := sanitize.Line(m.fileMark() + sanitize.Line(f.Name).String() + " (" + from + fileSize(f.Size, false) + ")")
	if hint := m.takeOffHint(); hinted && row.Width()+sanitize.StringWidth(hint) <= w {
		return line{sp(row, stPlain), glyph(hint, stFaint)}.fit(w)
	}
	if from != "" && row.Width() <= w {
		return line{sp(row, stPlain)}.fit(w)
	}
	return line{sp(m.fileRow(&client.PostFile{Name: f.Name, Size: f.Size}, w), stPlain)}.fit(w)
}

// takeOff is Backspace or Ctrl+H at the start of the text (B13): it ends the
// newest paste that is looked at or waits, or takes the last file off. It
// reports whether the key is spent.
func (m *Shell) takeOff() (tea.Cmd, bool) {
	if m.pos() != 0 || m.draftAway() || m.draftAt != m.cur {
		return nil, false
	}
	files, l := m.attached[m.draftAt], m.newestLook()
	switch {
	case len(files) == 0 && l == nil:
		return nil, false
	case m.within(m.backBefore, backHeld):
		return m.sayBackHeld(), true // a held key stops here
	case l != nil:
		m.dropNewest()
		return m.sayDropped(l.count(), l.name), true
	}
	for _, a := range files {
		if a.paste != nil {
			a.paste.fresh = false // B14: for the earlier pastes too
		}
	}
	a := files[len(files)-1]
	if files = files[:len(files)-1]; len(files) == 0 {
		delete(m.attached, m.draftAt)
	} else {
		m.attached[m.draftAt] = files
	}
	closeFile(a.file)
	cmd := m.sayFile(func(file, _ string) string { return file + " taken off" }, sanitize.Line(a.file.Name), sanitize.Safe{})
	m.notice.st = stPlain
	return cmd, true
}

// sayBackHeld says what one more press does, so that none is lost without a
// word (B13). During a look the words go with it, as `looking at` does.
func (m *Shell) sayBackHeld() tea.Cmd {
	again := m.glyphs().bksp + " again "
	if m.attach == nil {
		return m.sayWords(barWords{"press " + again + "to take the file off", again + "takes it off", stPlain})
	}
	cmd := m.sayWords(barWords{"press " + again + "to stop attaching", again + "stops it", stPlain})
	m.attach.note = m.notice
	return cmd
}

// undoAttach is Ctrl+Z right after a paste (B14): the files of the newest go
// and its paths are in the text. It reports whether it was that. Over a
// command it is a plain undo: no path lands in one (B9).
func (m *Shell) undoAttach() (tea.Cmd, bool) {
	if m.draftAway() || m.draftAt != m.cur || m.draftCommand() {
		return nil, false
	}
	if l := m.newestLook(); l != nil {
		if !l.fresh || l.mark != textMarkOf(m.draft) {
			return nil, false
		}
		m.dropNewest()
		return m.putPaste(l), true
	}
	files := m.attached[m.draftAt]
	if len(files) == 0 {
		return nil, false
	}
	p := files[len(files)-1].paste
	if p == nil || !p.fresh || p.mark != textMarkOf(m.draft) {
		return nil, false
	}
	var kept []*attachment
	for _, a := range files {
		if a.paste == p {
			closeFile(a.file)
		} else {
			kept = append(kept, a)
		}
	}
	if len(kept) == 0 {
		delete(m.attached, m.draftAt)
	} else {
		m.attached[m.draftAt] = kept
	}
	return m.putPath(p.text, p.apart || looksLikePath(string(m.draft))), true
}

// moveFile takes the files of a draft typed where there was no room to the
// room the view moves to, as its text goes (B11; swapDraft). It never takes
// them to another server's room: they wait where they were, in the pane of a
// server without rooms. It runs before the drafts swap.
func (m *Shell) moveFile() tea.Cmd {
	if m.cur == m.draftAt {
		return nil
	}
	files := m.attached[m.draftAt]
	if len(files) == 0 {
		return nil
	}
	for _, a := range files {
		if a.paste != nil {
			a.paste.fresh = false // another visit (B14)
		}
	}
	if m.draftAt.id != "" || m.cur.srv != m.draftAt.srv || m.viewRoom(m.cur) == nil {
		return nil
	}
	delete(m.attached, m.draftAt)
	if len(m.attached[m.cur]) > 0 {
		for _, a := range files {
			closeFile(a.file)
		}
		// The looks end with the move too (watchAttach): one notice.
		return m.sayDropped(len(files)+m.endLooks(), sanitize.Line(files[0].file.Name))
	}
	m.attached[m.cur] = files
	return nil
}

// sizesChanged reports which open files' size is no longer the one shown
// (B18). Stat runs apart from the loop, all side by side; with no answer in
// statWait the write's own check decides (M4.2b5, B16).
func (m *Shell) sizesChanged(files []*attachment) []bool {
	stat := m.statFile
	if stat == nil {
		stat = (*os.File).Stat
	}
	type answer struct {
		i    int
		size int64
	}
	got := make(chan answer, len(files))
	asked := 0
	for i, a := range files {
		f := a.file
		if f.File == nil {
			continue
		}
		asked++
		go func() {
			size := f.Size
			if fi, err := stat(f.File); err == nil {
				size = fi.Size()
			}
			got <- answer{i, size}
		}()
	}
	out := make([]bool, len(files))
	wait := time.After(statWait)
	for range asked {
		select {
		case a := <-got:
			out[a.i] = a.size != files[a.i].file.Size
		case <-wait:
			return out
		}
	}
	return out
}

// attachStops is why the draft with files is not sent to ref now (B17, B18;
// M4.2b5, B16): the first in order; no reports that it is not, and cmd says
// why.
func (m *Shell) attachStops(files []*attachment, ref roomRef) (cmd tea.Cmd, no bool) {
	if r := m.uploadRefusal(ref); r != nil {
		return m.sayRefused(r), true
	}
	changed := m.sizesChanged(files)
	for i, a := range files {
		if why := m.uploadLimits(ref.srv, a.file); why != nil {
			return m.sayFile(why, sanitize.Line(a.file.Name), sanitize.Safe{}), true
		}
		if changed[i] {
			return m.sayChanged(sanitize.Line(a.file.Name)), true
		}
	}
	return nil, false
}

// sayChanged says that a file is no longer as it was attached.
func (m *Shell) sayChanged(name sanitize.Safe) tea.Cmd {
	const long, short = " changed since it was attached: nothing sent", " changed: nothing sent"
	cmd := m.sayFile(func(file, _ string) string { return file + long }, name, sanitize.Safe{})
	m.notice.narrow = func(cells int) sanitize.Safe {
		words := long
		if name.Width()+sanitize.StringWidth(long) > cells {
			words = short
		}
		return sanitize.Line(cutName(name, max(cells-sanitize.StringWidth(words), 4)) + words)
	}
	return cmd
}

// sendAttached is Enter on a message, or on no text, with files attached
// (B15, B17, B19; M4.2b5, B15).
func (m *Shell) sendAttached(files []*attachment) tea.Cmd {
	ref := m.cur
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	if cmd, no := m.attachStops(files, ref); no {
		return cmd
	}
	join := m.asksJoin(ref)
	switch {
	case len(files) == 1 && join:
		m.askJoinFile(files[0], ref)
		return nil
	case len(files) > 1 && (join || !m.allRows()):
		m.askSendFiles(files, ref, join)
		return nil
	}
	return m.postAttached(files, ref)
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
	m.askSend([]*attachment{a}, ref, true, q.question(), q.short(), q.narrow)
}

// askSend asks a question whose y sends files to ref; its second look is the
// same for one and several (M4.2b1, B19; M4.2b5, B15). join: it says that the
// room is joined.
func (m *Shell) askSend(files []*attachment, ref roomRef, join bool, question, short string, narrow func(int) string) {
	room := m.uploadRoom(ref)
	was := m.writerIn(ref)
	files = slices.Clone(files)
	m.ask(&confirmState{
		question: question,
		short:    short,
		narrow:   narrow,
		anyNo:    true,
		settle:   true,
		yes: func() tea.Cmd {
			switch {
			case !m.sameWriter(ref, was):
				return m.say("nothing sent: you are signed in as another account now", stPlain)
			case m.cur != ref || m.draftAt != ref || m.viewRoom(ref) == nil:
				return m.say("nothing sent: "+room.String()+" is no longer open", stPlain)
			case !slices.Equal(m.attached[ref], files):
				return m.say(nothingSent, stPlain)
			}
			if cmd, no := m.attachStops(files, ref); no {
				return cmd
			}
			if !join && m.asksJoin(ref) {
				// The join that was on its way failed, and nobody joins a
				// room unasked (as askUpload's y).
				m.askSendFiles(files, ref, true)
				return nil
			}
			return m.postAttached(files, ref)
		},
		no: func() tea.Cmd { return m.say(nothingSent, stPlain) },
	})
}

// postAttached puts the draft and its files into the outbox as one message
// (B15), or says why not and keeps all.
func (m *Shell) postAttached(files []*attachment, ref roomRef) tea.Cmd {
	typed := strings.TrimRight(string(m.draft), "\n")
	if blank, _ := draftKind(m.draft); blank {
		typed = ""
	}
	i, room := ref.srv, m.postPlace(ref)
	text := sanitize.Outgoing(strings.TrimPrefix(typed, "/")) // "//x" sends "/x"
	post := client.Post{RoomID: room, Text: text, Format: "markdown", Mentions: m.sentMentions(i, room, text, m.draftMarkdown()),
		ReplyTo: m.replyID(), Join: m.peeking(ref)} // N169: a target deleted meanwhile is sent as is
	for _, a := range files {
		f := a.file
		post.Files = append(post.Files, client.PostFile{File: f.File, Name: f.Name, Size: f.Size, Type: sendfile.ContentType(f.Name)})
	}
	reply := m.reply
	key, err := m.postWith(i, post, reply)
	if err != nil {
		return m.sayFileNotSent(err) // a post not taken leaves the files open
	}
	delete(m.attached, ref) // the files are the session's
	// N108: `Try again` reads its file's line and posts a new message.
	n := &uploadNote{}
	for _, a := range files {
		n.lines = append(n.lines, "/upload "+escapePath(a.path))
		n.paths = append(n.paths, a.path)
	}
	if len(files) == 1 {
		n.pasted = files[0].word
	}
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

// editAttached is `e` on an unsent message made with attached files (B20;
// M4.2b5, B17, B19): its text comes back, and the files are looked at again.
// Where nothing can be opened their paths go in as text, but never into a
// command.
func (m *Shell) editAttached(o *outRow, n *uploadNote) tea.Cmd {
	if len(m.attached[m.cur]) > 0 || m.attach != nil || len(m.queued) > 0 {
		return m.say(attachHasFile, stWarn)
	}
	var files []string
	pasted := n.pasted
	if len(o.e.Post.Files) > 1 {
		files = n.paths
		words := make([]string, len(files))
		for i, p := range files {
			words[i] = escapePath(p)
		}
		pasted = strings.Join(words, " ")
	}
	back := []rune(typedPost(string(cleanDraftText(o.e.Post.Text))))
	join := back
	switch {
	case len(back) == 0:
		join = m.draft
	case len(m.draft) > 0:
		join = append(append(append([]rune(nil), back...), '\n'), m.draft...)
	}
	// B19: several paths must fit too, with the spaces around them.
	need := len(join)
	if files != nil {
		need += len([]rune(pasted)) + 2
	}
	if need > maxDraft {
		return m.sayErr("no room in the input for it: d discards it")
	}
	i := m.cur.srv
	why := m.editOpensNone(o)
	if why != "" && len(back) == 0 && m.draftCommand() {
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
	m.restoreDraft(m.with(join))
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
	if why == "" {
		if files != nil {
			l := m.newLook(pasted, true, words)
			l.files = files
			return m.begin(l)
		}
		if paths := attachPaths(pasted); paths != nil {
			return m.startAttach(paths, pasted, true, words)
		}
	}
	cmd := m.putPath(pasted, true)
	if words != "" {
		return tea.Batch(cmd, m.sayWarned(why, words))
	}
	return tea.Batch(cmd, m.say(why, stWarn))
}

// editOpensNone is why `e` on o, a message with files, opens nothing now, ""
// where it looks at them again (B20).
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
		if k := len(o.e.Post.Files); k > 1 {
			return strconv.Itoa(k) + " files were not attached"
		}
		return sanitize.Line(postFile(o.e.Post).Name).String() + " was not attached"
	}
	return ""
}

// sayAway is a path pasted where the input does not have the keys (B21).
func (m *Shell) sayAway(s string) tea.Cmd {
	if m.opts.Files == nil || readPaste(s).n == 0 {
		return nil
	}
	cmd := m.say(attachAway, stWarn)
	m.notice.short = sanitize.Line(attachAwayShort)
	return cmd
}
