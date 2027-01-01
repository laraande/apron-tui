package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// /upload on screen (docs/DESIGN.md §8.7, "Sending a file", steps 1 to 3;
// slice M4.2a4, docs/briefs/M4.2a4.md): the line is read, the file is opened
// and checked apart from the screen, the status bar asks, and a yes gives the
// open file to the session in a message. The command is local in every state
// (N116): a path never reaches the server.

// Files is what /upload opens a file with (Options.Files). Open is
// sendfile.Open with what it is told of the machine; it may block, and runs
// in a command of its own.
type Files struct {
	Open func(path string) (*sendfile.File, error)
	// Convert makes a JPEG of a HEIC photo that Open gave, and gives it in
	// its place, or the photo with why not (sendfile.Converter.Convert;
	// slice M4.2b4). It blocks, and ends with ctx. Nil leaves a HEIC as any
	// file.
	Convert func(ctx context.Context, f *sendfile.File) *sendfile.File
	// List is sendfile.List with what it is told of the machine, for Tab in
	// the path (slice M4.2a5); it may block, and runs in a command of its
	// own. Folder names a folder as the list does (sendfile.FolderName),
	// without touching the disk, and Home says that the home directory is
	// known.
	List   func(folder string) (sendfile.Listing, error)
	Folder func(folder string) string
	Home   bool
}

// uploadLook is the one look under way, of an /upload or a `Try again`
// (M4.2a9), from Enter to the question's answer: the file is looked at (file
// nil), held until the input, for a try the messages, can ask, or asked about
// (asking).
type uploadLook struct {
	seq  uint64
	ref  roomRef
	room sanitize.Safe // ref's name at Enter
	// text is the input's text as Enter took it, and slash the command line
	// it was typed in, nil for the draft: a change of either, or of the
	// room, ends the look (B6).
	text  string
	slash *slashLine
	// saved is the line as the history and `e` keep it; typed the path.
	saved, typed, caption string
	writer                writer
	file                  *sendfile.File
	note                  *barNotice
	asking, joinAsked     bool
	// ask is the question while it is asked.
	ask *confirmState
	// try is the red row of a `Try again` (M4.2a9, uploadtry.go), nil for
	// /upload; view is the room in view as it was chosen, which text and
	// slash say for /upload.
	try  *failedUpload
	view roomRef
	// cancel stops the look's conversion (M4.2b4, B16).
	cancel context.CancelFunc
}

// uploadLookedMsg is the end of look seq.
type uploadLookedMsg struct {
	seq  uint64
	file *sendfile.File
	err  error
}

// uploadNote is what the shell keeps of a message with a file it put into
// an outbox: the typed line of each file, by its place, for `e` and for that
// file's `Try again` (M4.2b3, B7), and the room's name at the yes, ""
// for a message without a room, and the reply it carries, nil for none.
// seen: an OutboxChanged has shown the entry.
type uploadNote struct {
	lines []string
	room  sanitize.Safe
	reply *replyDraft
	seen  bool
	// paths are the paths that opened a message's attached files, by place,
	// none for one that /upload or a try made; pasted is what `e` puts back
	// for a message of one of them (M4.2b1, B20; M4.2b5, B17).
	paths  []string
	pasted string
}

// uploadFailure is a write that failed, to be said in the status bar.
type uploadFailure struct {
	// row is its red row (uploadfail.go); forced: it is said also where the
	// row is on screen (M4.2a7, B13).
	row    *failedUpload
	forced bool
	// cancel holds what is said of a cancelled write after its name (M4.2a3,
	// B7, B8), "" for a failure: it has no row. cancelShort is that in a bar
	// too narrow for it, "" where it always fits. lead is said before the
	// name (M4.2a9, B12).
	cancel, cancelShort, lead string

	ref      roomRef
	name     sanitize.Safe
	room     sanitize.Safe
	reason   string
	noAnswer bool
}

// words are what is said after the file's name, and the reason, in the status
// bar and in the red row (B18; M4.2a7, B1).
func (f *uploadFailure) words() (failed, reason string) {
	if f.noAnswer {
		return " may not have been sent", "no answer from the server"
	}
	return " was not sent", f.reason
}

// maxReasonCells is the most cells of a write's failure that are said (B18).
const maxReasonCells = 200

const pathBreaks = "\n\r\u2028\u2029"

// The refusals of a line that can't be read (B2).
const (
	uploadNeedsFile = "/upload needs a file, for example /upload ~/shot.png"
	uploadOpenQuote = "/upload: a quote is not closed"
	uploadOpenEsc   = `/upload: nothing follows the \`
)

// parseUpload reads a line that starts with /upload (B2): the path is the
// first word after the command, read as a shell reads it, and the caption
// the rest without the spaces at its ends. at is the rune of line where a
// caption may start, past the space after the path; past the line's end
// where there is none. why says why the line can't be read, "" when it can.
func parseUpload(line []rune) (path, caption string, at int, why string) {
	none := len(line) + 1
	i := 0
	for i < len(line) && !unicode.IsSpace(line[i]) {
		i++
	}
	for i < len(line) && unicode.IsSpace(line[i]) {
		i++
	}
	var b strings.Builder
	i, quote, esc := readWord(line, i, func(r rune, _ int, _ bool) { b.WriteRune(r) }, func(int) {})
	switch {
	case esc:
		return "", "", none, uploadOpenEsc
	case quote != 0:
		return "", "", none, uploadOpenQuote
	case b.Len() == 0:
		return "", "", none, uploadNeedsFile
	}
	at = none
	if i < len(line) {
		at = i + 1
		caption = strings.TrimSpace(string(line[i:]))
	}
	return b.String(), caption, at, ""
}

// readWord reads the word of line from rune i as a shell reads it, for
// parseUpload and for Tab in the path (pathWord): take gets each rune read,
// where it is in line and whether a `\` took it, and quoted each place where
// a quote opens or closes. end is where the word ends, quote the one still
// open there, and esc reports a `\` with nothing after it, outside quotes.
func readWord(line []rune, i int, take func(r rune, at int, escaped bool), quoted func(at int)) (end int, quote rune, esc bool) {
	for ; i < len(line); i++ {
		r, escaped := line[i], false
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
				quoted(i)
				continue
			}
		case quote == '"':
			if r == '"' {
				quote = 0
				quoted(i)
				continue
			}
			if r == '\\' && i+1 < len(line) && (line[i+1] == '"' || line[i+1] == '\\') {
				i++
				r, escaped = line[i], true
			}
		case r == '\'' || r == '"':
			quote = r
			quoted(i)
			continue
		case r == '\\':
			if i+1 == len(line) {
				return len(line), 0, true
			}
			i++
			r, escaped = line[i], true
		case r == ' ' || r == '\t' || strings.ContainsRune(pathBreaks, r):
			return i, 0, false
		}
		take(r, i, escaped)
	}
	return i, quote, false
}

// captionAt is the rune of draft d, a /upload line, where its caption may
// start (parseUpload).
func captionAt(d []rune) int {
	_, _, at, _ := parseUpload(d)
	return at
}

// inUploadPath reports that the word at start of the draft is before the
// caption of a /upload line, where no `@`, `#` or `:` list opens (B3). An
// edit and a thread's title are text, whatever they start with.
func (m *Shell) inUploadPath(start int) bool {
	if m.asideOpen() {
		return false
	}
	name, _ := commandWords(m.draft)
	return name == "/upload" && start < captionAt(m.draft)
}

// savedLine is the /upload line draft as the history keeps it: without the
// line breaks at its end, and without the spaces there where the line reads
// the same without them.
func savedLine(draft string) string {
	s := strings.TrimRight(draft, pathBreaks)
	t := strings.TrimRightFunc(s, unicode.IsSpace)
	p1, c1, _, w1 := parseUpload([]rune(s))
	p2, c2, _, w2 := parseUpload([]rune(t))
	if p1 == p2 && c1 == c2 && w1 == w2 {
		return t
	}
	return s
}

// uploadLine is /upload (the row's run). Refused, the line stays in the
// input and is not saved. A look that starts, or goes on, closes the list
// that Enter came through on a word typed in full: open, it would hold the
// question (B14).
func (m *Shell) uploadLine(string, []string) tea.Cmd {
	text := string(m.draft)
	if l := m.look; l != nil && l.try == nil && !m.lookMoved(l) { // B6: no second look
		m.comp.closed = true
		if l.file != nil {
			return nil // it was held under the list: settleUpload asks now
		}
		return m.sayLooking(l)
	}
	saved := savedLine(text)
	path, caption, _, why := parseUpload([]rune(strings.TrimRight(text, pathBreaks)))
	if why != "" {
		return m.say(why, stWarn)
	}
	ref := m.cur
	if ref.srv < 0 || ref.srv >= len(m.servers) {
		return m.sayErr("no server to send to: nothing sent")
	}
	if r := m.uploadRefusal(ref); r != nil {
		return m.sayRefused(r)
	}
	if m.opts.Files == nil || m.opts.Files.Open == nil {
		return m.say("can't send a file here", stWarn)
	}
	return m.startLook(&uploadLook{ref: ref, text: text, slash: m.slash, saved: saved, typed: path, caption: caption,
		writer: m.writerIn(ref), room: m.uploadRoom(ref)})
}

// startLook makes l the one look, ending the one before, and opens its file
// apart from the UI's loop.
func (m *Shell) startLook(l *uploadLook) tea.Cmd {
	m.endLook()
	m.comp.closed = true
	m.lookSeq++
	l.seq = m.lookSeq
	m.look = l
	open, path, seq := m.opts.Files.Open, l.typed, l.seq
	convert, cancel := m.converter()
	l.cancel = cancel
	return tea.Batch(m.sayLooking(l), func() tea.Msg {
		f, err := open(path)
		if err == nil {
			f = convert(f)
		}
		return uploadLookedMsg{seq, f, err}
	})
}

// sayLooking is B6's notice.
func (m *Shell) sayLooking(l *uploadLook) tea.Cmd {
	name := filepath.Base(l.typed)
	cmd := m.say(m.lookVerb(name)+name+m.glyphs().ell, stPlain)
	l.note = m.notice
	return cmd
}

// uploadConn refuses a file where ref's server is not connected (B4).
func (m *Shell) uploadConn(ref roomRef) *refusal {
	s := &m.servers[ref.srv]
	if m.gate(s, gaUpload) == vAllow {
		return nil
	}
	switch gateStateOf(s, m.gateStub(gaUpload)) {
	case gsEnded, gsSignedOut, gsNotConnected:
		return notSignedInRefusal(s)
	}
	r := errRefusal("not connected, nothing sent")
	r.sort = forNow
	return r
}

// uploadRefusal is why no file can go to ref now, before the file is looked
// at (B4, B5); nil where it can.
func (m *Shell) uploadRefusal(ref roomRef) *refusal {
	if r := m.uploadConn(ref); r != nil {
		return r
	}
	s := &m.servers[ref.srv]
	switch {
	case m.peeking(ref) && m.lacksRooms(ref.srv):
		return goodRefusal(s.name().String() + " has no rooms")
	case noPlace(s, m.postPlace(ref)):
		return errRefusal("no room to send to yet: nothing sent")
	case !s.takesFiles:
		return warn("this server doesn't take files")
	case addr.IsInsecure(s.addr):
		return warn("can't send a file: the connection to " + s.name().String() + " is not secure")
	}
	return nil
}

// uploadLimits is why server i's newest limits do not take f, as fileWords;
// nil when they do (B8; N105, N106).
func (m *Shell) uploadLimits(i int, f *sendfile.File) fileWords {
	ct := sendfile.ContentType(f.Name)
	err := m.servers[i].limits.Check(ct, f.Size)
	var large *proto.UploadTooLargeError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &large):
		return func(file, _ string) string {
			return file + " is too large for the server: at most " + fileSize(large.Max, true)
		}
	}
	if ct != "" {
		ct = " (" + ct + ")"
	}
	return func(file, _ string) string { return file + ": the server doesn't take this type of file" + ct }
}

// fileWords is the words of a notice about a file, and a room where they
// name one, with the names as given.
type fileWords func(file, room string) string

// sayFile says words of file and room (none has no cells) as a warning. In a
// bar too narrow for them the names are cut, so that what happened shows
// (B8, B18).
func (m *Shell) sayFile(words fileWords, file, room sanitize.Safe) tea.Cmd {
	cmd := m.say(words(file.String(), room.String()), stWarn)
	m.notice.narrow = func(cells int) sanitize.Safe {
		least := max(4, cells/8) // of each name; the reason is cut after that
		avail := cells - sanitize.StringWidth(words("", ""))
		if room.Width() == 0 {
			return sanitize.Line(words(cutName(file, max(avail, least)), ""))
		}
		return sanitize.Line(words(cutNames(file, room, max(avail, 2*least))))
	}
	return cmd
}

// cutName is s in at most n cells, cut at its end.
func cutName(s sanitize.Safe, n int) string {
	return strings.TrimRight(sanitize.Fit(s, n).String(), " ")
}

// cutNames is file and room in n cells together: half each, or what the
// shorter one leaves.
func cutNames(file, room sanitize.Safe, n int) (string, string) {
	f := n / 2
	switch {
	case file.Width() < f:
		f = file.Width()
	case room.Width() < n-f:
		f = n - room.Width()
	}
	return cutName(file, f), cutName(room, n-f)
}

// closeFile closes a file that is not sent, apart from the UI's loop: a
// close can block (B6). Nil is none.
func closeFile(f *sendfile.File) {
	if f != nil && f.File != nil {
		go func() { _ = f.File.Close() }()
	}
}

// endLook ends the look under way: its file is closed, and its `looking at`
// goes.
func (m *Shell) endLook() {
	if l := m.look; l != nil {
		m.look = nil
		if m.notice == l.note {
			m.notice = nil
		}
		closeFile(l.file)
		l.cancel()
	}
}

// lookMoved reports that the line of l, or its room, changed (B6); for a
// try, that the room in view was left or you are back in the input (M4.2a9,
// B8).
func (m *Shell) lookMoved(l *uploadLook) bool {
	if l.try != nil {
		return m.cur != l.view || !slices.Contains(m.stack, modeSelection)
	}
	return m.cur != l.ref || m.draftAt != l.ref || m.slash != l.slash || string(m.draft) != l.text
}

// uploadLooked takes the end of a look: an error is said, a file the
// server's limits do not take is refused (B8), and another is held until
// the input can ask. A file of a look that ended is closed.
func (m *Shell) uploadLooked(msg uploadLookedMsg) tea.Cmd {
	l := m.look
	if l == nil || l.seq != msg.seq || m.lookMoved(l) {
		closeFile(msg.file)
		return nil
	}
	l.cancel() // the look has its result
	if msg.err != nil {
		m.look = nil
		cmd := m.say(msg.err.Error(), stWarn)
		if errors.Is(msg.err, sendfile.ErrNotFound) {
			m.notice.short = sanitize.Line("not found: " + l.typed) // B7
		}
		var folder *sendfile.OwnFolderError
		if errors.As(msg.err, &folder) {
			m.notice.short = sanitize.Line(folder.Short())
		}
		return cmd
	}
	if why := m.lookLimits(l.ref.srv, msg.file); why != nil {
		m.look = nil
		closeFile(msg.file)
		return m.sayFile(why, sanitize.Line(msg.file.Name), sanitize.Safe{})
	}
	l.file = msg.file
	return nil
}

// settleUpload ends a look whose line or room changed, and a try whose red
// row is gone (M4.2a9, B10), asks for a held file once the input, for a try
// the messages, is on top with nothing over it (B14), and says the writes
// that failed, where their red rows are not on screen, once no question is
// open (B22; M4.2a7, B12). Update calls it last, so that its words stand.
func (m *Shell) settleUpload() tea.Cmd {
	n, held := len(m.draft), m.attachHeight()
	cmd := m.watchAttach() // M4.2b1: before a question is asked
	if l := m.look; l != nil && l.try != nil && !slices.Contains(m.failed, l.try) {
		m.dropTry(l)
	}
	if l := m.look; l != nil && !l.asking {
		at := modeInput
		if l.try != nil {
			at = modeSelection
		}
		switch {
		case m.lookMoved(l):
			m.endLook()
		case l.file != nil && m.confirm == nil && m.top() == at && !m.menuOpen() && !m.compShown() && !m.welcome:
			// M4.2b4, B15: limits that changed before the question.
			if stop, no := m.uploadStops(l, m.lookLimits); no {
				m.endLook()
				cmd = tea.Batch(cmd, stop)
			} else {
				m.askUpload(l)
			}
		}
	}
	// M4.2b1, B5: after /upload's question, which is asked first, and before
	// the failures are said, which wait for every question.
	cmd = tea.Batch(cmd, m.settleAttaches())
	if len(m.draft) != n || m.attachHeight() != held {
		m.settle()
		m.settleInput()
	}
	return tea.Batch(cmd, m.sayUploadsFailed())
}

// uploadStops looks again at what may have changed since Enter, when the
// question opens and at its y (B14): the connection, who you are, the room,
// the server's capability and limits, which limits words. no reports that
// nothing is sent, and cmd says why.
func (m *Shell) uploadStops(l *uploadLook, limits func(int, *sendfile.File) fileWords) (cmd tea.Cmd, no bool) {
	ref := l.ref
	if r := m.uploadConn(ref); r != nil {
		return m.sayRefused(r), true
	}
	if !m.sameWriter(ref, l.writer) {
		return m.say("nothing sent: you are signed in as another account now", stPlain), true
	}
	moved := m.cur != ref || string(m.draft) != l.text
	if l.try != nil {
		moved = m.cur != l.view // M4.2a9, B7: the red row's room
	}
	if moved || ref.id != "" && m.viewRoom(ref) == nil {
		return m.say("nothing sent: "+l.room.String()+" is no longer open", stPlain), true
	}
	if r := m.uploadRefusal(ref); r != nil {
		return m.sayRefused(r), true
	}
	if why := limits(ref.srv, l.file); why != nil {
		return m.sayFile(why, sanitize.Line(l.file.Name), sanitize.Safe{}), true
	}
	return nil, false
}

// uploadRoom names where a file goes, as the sidebar does; on a server
// without rooms, the server (B9).
func (m *Shell) uploadRoom(ref roomRef) sanitize.Safe {
	s := &m.servers[ref.srv]
	if ref.id == "" || !s.hasRooms {
		return s.name()
	}
	return m.roomName(ref.srv, ref.id)
}

// uploadAsk is the parts of the question's words.
type uploadAsk struct {
	join             bool
	again            bool   // the file may already be sent (M4.2a9, B6)
	arrow            string // "" for no symlink
	name, real, base sanitize.Safe
	room             sanitize.Safe
	size             string
	// from: the file is the JPEG made of a HEIC (M4.2b4, B9). why: the HEIC
	// could not be converted, and is sent as it is (B12).
	from bool
	why  string
}

// question is the whole question (B9, B10; M4.2a9, B6).
func (q uploadAsk) question() string {
	if q.why != "" {
		file := q.name.String()
		if q.arrow != "" {
			file += " (" + q.arrow + q.real.String() + ")"
		}
		return q.asIs(file, q.room.String())
	}
	if q.again {
		file := q.name.String()
		if q.arrow != "" {
			file += " (" + q.arrow + q.real.String() + ")"
		}
		if q.join {
			return file + " may already be sent; join " + q.room.String() + " and send it again? y/N"
		}
		return file + " may already be sent; send it again? y/N"
	}
	in := q.size
	if q.arrow != "" {
		in = q.arrow + q.real.String() + ", " + q.size
	}
	if q.from {
		in = fromHEIC + in
	}
	file := q.name.String() + " (" + in + ")"
	if q.join {
		return "join " + q.room.String() + " and send " + file + "? y/N"
	}
	return "send " + file + " to " + q.room.String() + "? y/N"
}

// form is the short form with the file named file and the room room (B12).
func (q uploadAsk) form(file, room string) string {
	switch {
	case q.why != "":
		return q.asIs(q.arrow+file, room)
	case q.again && q.join:
		return q.arrow + file + " may be sent; join, send again? y/N"
	case q.again:
		return q.arrow + file + " may be sent; send again? y/N"
	case q.join:
		return "join and send " + q.arrow + file + " (" + q.size + ")? y/N"
	}
	return "send " + q.arrow + file + " (" + q.size + ") to " + room + "? y/N"
}

// file is the name the short forms give: with a symlink the real file's own.
func (q uploadAsk) file() sanitize.Safe {
	if q.arrow != "" {
		return q.base
	}
	return q.name
}

func (q uploadAsk) short() string { return q.form(q.file().String(), q.room.String()) }

// asIs is the question about a HEIC that could not be converted, with the
// file named file (M4.2b4, B12).
func (q uploadAsk) asIs(file, room string) string {
	head := "can't convert " + file + ": " + q.why + "; "
	switch {
	case q.again && q.join:
		return head + "it may already be sent; join " + room + " and send it again as it is? y/N"
	case q.again:
		return head + "it may already be sent; send it again as it is? y/N"
	case q.join:
		return head + "join " + room + " and send it as it is? y/N"
	}
	return head + "send it as it is to " + room + "? y/N"
}

// narrow is the short form in cells cells: the names cut at their ends,
// never the size or y/N. Too narrow for 4 cells of each, it is left to be
// cut at its end (B12).
func (q uploadAsk) narrow(cells int) string {
	const least = 4
	avail := cells - sanitize.StringWidth(q.form("", ""))
	file, room := q.file(), q.room
	if q.why != "" {
		return q.narrowAsIs(cells)
	}
	if q.join || q.again { // one name
		if avail < least {
			return q.short()
		}
		return q.form(cutName(file, avail), "")
	}
	if avail < 2*least {
		return q.short()
	}
	return q.form(cutNames(file, room, avail))
}

// narrowAsIs is narrow for a HEIC that could not be converted (M4.2b4,
// B13): the names cut, then without them, then without the reason. Each form
// says that the file goes as it is and, where they hold, that y joins and
// that the file may be sent.
func (q uploadAsk) narrowAsIs(cells int) string {
	file, room := q.file(), q.room
	if q.again && !q.join {
		room = sanitize.Safe{} // the question names none
	}
	avail := cells - sanitize.StringWidth(q.form("", ""))
	if avail >= min(4, file.Width())+min(4, room.Width()) {
		if room.Width() == 0 {
			return q.form(cutName(file, avail), "")
		}
		return q.form(cutNames(file, room, avail))
	}
	var forms []string
	switch {
	case q.again && q.join:
		forms = []string{q.why + "; may be sent; join, send again as it is? y/N",
			"may be sent; join, send HEIC as it is? y/N", "may be sent; join, send as is? y/N"}
	case q.again:
		forms = []string{q.why + "; may be sent; send again as it is? y/N",
			"may be sent; send HEIC as it is? y/N", "may be sent; send as is? y/N"}
	case q.join:
		forms = []string{q.why + "; join and send as it is? y/N",
			"join and send HEIC as it is? y/N", "join, send HEIC as is? y/N"}
	default:
		forms = []string{q.why + "; send as it is? y/N", "send HEIC as it is? y/N"}
	}
	for _, s := range forms {
		if sanitize.StringWidth(s) <= cells {
			return s
		}
	}
	return forms[len(forms)-1]
}

// askUpload asks whether to send the held file of l (B9, B10, B13). Any key
// but y answers no.
func (m *Shell) askUpload(l *uploadLook) {
	ref, f := l.ref, l.file
	q := uploadAsk{join: m.asksJoin(ref), name: sanitize.Line(f.Name), room: m.uploadRoom(ref), size: fileSize(f.Size, false), from: f.FromHEIC, why: f.Why}
	if f.RealPath != "" {
		q.arrow = "→ "
		if m.opts.ASCII {
			q.arrow = "-> "
		}
		q.real, q.base = sanitize.Line(f.RealPath), sanitize.Line(filepath.Base(f.RealPath))
	}
	q.again = l.try != nil && l.try.maybe
	l.asking, l.joinAsked = true, q.join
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
			if m.look != l {
				return nil
			}
			if cmd, no := m.uploadStops(l, m.uploadLimits); no {
				m.endLook()
				return cmd
			}
			// B21: the join that was on its way failed, and nobody joins
			// a room unasked.
			if !l.joinAsked && m.asksJoin(l.ref) {
				m.askUpload(l)
				return nil
			}
			return m.sendUpload(l)
		},
		no: func() tea.Cmd {
			m.endLook()
			return m.say(nothingSent, stPlain)
		},
	}
	m.ask(l.ask)
}

// sendUpload puts the message with the file of l into the outbox (B3, B15),
// or says why not, closes the file and keeps the line.
func (m *Shell) sendUpload(l *uploadLook) tea.Cmd {
	ref, f := l.ref, l.file
	i, room := ref.srv, m.postPlace(ref)
	files := []client.PostFile{{File: f.File, Name: f.Name, Size: f.Size, Type: sendfile.ContentType(f.Name)}}
	var post client.Post
	reply := m.reply
	if t := l.try; t != nil {
		// N108: a try is a new message, never a save that adds an `upload`.
		// M4.2a9, B15: no caption, no mentions, the first one's reply and
		// never the one pending in the input. A join goes by the target.
		post = client.Post{RoomID: t.roomID, Format: "markdown", Join: m.peeking(ref), Files: files}
		if reply = t.reply; reply != nil {
			post.ReplyTo = reply.id.String() // N169: a target deleted meanwhile is sent as is
		}
		room = t.roomID
	} else {
		text := sanitize.Outgoing(l.caption)
		post = client.Post{RoomID: room, Text: text, Format: "markdown", Mentions: m.sentMentions(i, room, text, true),
			ReplyTo: m.replyID(), Join: m.reading(), Files: files}
	}
	key, err := m.postWith(i, post, reply)
	if err != nil {
		m.endLook() // a post not taken leaves the file open
		return m.sayFileNotSent(err)
	}
	m.look = nil // the file is the session's
	n := &uploadNote{lines: []string{l.saved}}
	if post.ReplyTo != "" {
		n.reply = reply
	}
	if l.try != nil {
		n.lines[0] = withoutCaption(l.saved) // M4.2a9, B16
	}
	if room != "" {
		n.room = m.uploadRoom(ref)
	}
	if m.uploadNotes == nil {
		m.uploadNotes = map[replyCopyKey]*uploadNote{}
	}
	m.uploadNotes[replyCopyKey{i, key}] = n
	if l.try != nil {
		return m.triedAgain(l.try) // M4.2a9, B13, B14
	}
	m.accepted(l.saved)
	m.reply = nil // the message carries its reply, a thread's link too
	return nil
}

// sayFileNotSent says why the outbox did not take a message with a file.
func (m *Shell) sayFileNotSent(err error) tea.Cmd {
	if errors.Is(err, client.ErrOutboxGone) {
		return m.sayErr("not sent: the session ended")
	}
	return m.sayNotSent(err)
}

// uploading counts the writes that run or wait, on all servers (B19).
func (m *Shell) uploading() int {
	n := 0
	for i := range m.servers {
		n += len(m.servers[i].uploads)
	}
	return n
}

// uploadEvent takes the writes of server i's outbox event: those that run,
// and those that ended, the failed ones to get a red row and to be said
// (B18; M4.2a7), the cancelled ones to be said alone (M4.2a3, B7), and those
// whose file came after all, whose rows go (M4.2a8, B2). The notes of entries
// that are gone, with no write, go, as pruneReplies does.
func (m *Shell) uploadEvent(i int, ev client.OutboxChanged) {
	s := &m.servers[i]
	var failed []*failedUpload
	for _, u := range ev.Uploaded {
		switch {
		case u.Cancelled:
			m.uploadCancelled(u)
		case u.Err != nil && !u.Came: // M4.2a8, B4
			failed = append(failed, m.uploadFailed(i, u))
		}
	}
	var came []*failedUpload
	for _, k := range ev.Came {
		// M4.2a8, B4: a row discarded, or a cancel, which has none, is
		// left as it is.
		if j := slices.IndexFunc(m.failed, func(f *failedUpload) bool { return f.srv == i && f.key == k.Key && f.place == k.Place }); j >= 0 {
			came = append(came, m.failed[j])
			m.uploadCame(m.failed[j])
		} else if name, ok := m.tried[triedFile{i, k.Key, k.Place}]; ok {
			// M4.2a9, B12: the first file of one tried again.
			delete(m.tried, triedFile{i, k.Key, k.Place})
			if name.Width() == 0 {
				name = sanitize.Line("file") // not `the first the file`
			}
			m.unsaid = append(m.unsaid, uploadFailure{name: name, lead: "the first ", cancel: " was sent after all"})
		}
	}
	// M4.2a7, B7: one step, so that the pane is held once.
	m.setUploads(i, keptWrites(s.uploads, ev.Uploads, m.clock()), came, failed...)
	have := map[uint64]bool{}
	var newest uint64
	for _, e := range ev.Entries {
		have[e.Key] = true
		newest = max(newest, e.Key)
	}
	running := map[uint64]bool{}
	for _, u := range ev.Uploads {
		running[u.Key] = true
	}
	for k, n := range m.uploadNotes {
		switch {
		case k.srv != i:
		case have[k.key] || running[k.key]:
			n.seen = true
		case n.seen || k.key < newest:
			delete(m.uploadNotes, k)
		}
	}
}

// dropUploads forgets the writes and notes of server i, whose outbox no new
// session takes over, and drops what the old session still holds: its files
// are closed (B20). Its red rows go too: the new session's keys start again
// (M4.2a7, B15).
func (m *Shell) dropUploads(i int, old *client.Session) {
	if old != nil {
		old.DropOutbox()
	}
	m.dropFailed(i)
	maps.DeleteFunc(m.tried, func(k triedFile, _ sanitize.Safe) bool { return k.srv == i })
	for k := range m.uploadNotes {
		if k.srv == i {
			delete(m.uploadNotes, k)
		}
	}
}

// uploadCancelled keeps the words of the end of a write the user cancelled
// until they are said (M4.2a3, B7, B8): cancelled, however it ended, but for
// a 2xx.
func (m *Shell) uploadCancelled(u client.UploadEnd) {
	f := uploadFailure{name: uploadName(u.Name), cancel: " cancelled"}
	switch {
	case u.Err == nil || u.Came: // M4.2a8, B4
		f.cancel, f.cancelShort = " was sent before the cancel", " sent before the cancel"
	case u.Taken && (errors.Is(u.Err, context.Canceled) || errors.Is(u.Err, safeget.ErrNoAnswer)):
		f.cancel, f.cancelShort = " cancelled, but the server may have it already", " cancelled; may be sent"
	}
	m.unsaid = append(m.unsaid, f)
}

// uploadCame keeps the words of the failed write of row whose file came
// after all until they are said, as a cancel's (M4.2a8, B2): what was not
// said of the failure yet is dropped.
func (m *Shell) uploadCame(row *failedUpload) {
	m.unsaid = slices.DeleteFunc(m.unsaid, func(f uploadFailure) bool { return f.row == row })
	m.unsaid = append(m.unsaid, uploadFailure{name: row.name, cancel: " was sent after all"})
}

// uploadFailed keeps the words of a write that failed until they are said,
// and gives its red row (M4.2a7).
func (m *Shell) uploadFailed(i int, u client.UploadEnd) *failedUpload {
	f := uploadFailure{ref: roomRef{i, u.RoomID}, name: uploadName(u.Name), noAnswer: errors.Is(u.Err, safeget.ErrNoAnswer)}
	n := m.uploadNotes[replyCopyKey{i, u.Key}]
	if n != nil {
		f.room = n.room // as it was at the yes
	} else if u.RoomID != "" {
		f.room = m.uploadRoom(f.ref)
	}
	var refused *safeget.RefusedError
	switch {
	case errors.As(u.Err, &refused):
		why := refused.Error()
		if r := sanitize.LineCells(refused.Reason, maxReasonCells).String(); r != "" {
			why += ": " + r
		}
		f.reason = sanitize.LineCells(why, maxReasonCells).String()
	case errors.Is(u.Err, context.Canceled):
		f.reason = "the session ended"
		f.forced = true // M4.2a7, B13
	default:
		// Server text may be in it (another origin): as any such.
		f.reason = sanitize.LineCells(u.Err.Error(), maxReasonCells).String()
	}
	f.row = m.newFailedRow(i, u, f)
	if n != nil {
		f.row.reply = n.reply // M4.2a9
		if u.Place < len(n.lines) {
			f.row.line = n.lines[u.Place]
		}
	}
	m.unsaid = append(m.unsaid, f)
	return f.row
}

// sayUploadsFailed says the writes that failed, the last one's words, once
// no question is open (B18, B22). One whose red row is on screen then is
// left to the row, and not counted (M4.2a7, B12). With none to say, the last
// cancelled write's end is said (M4.2a3, B9).
func (m *Shell) sayUploadsFailed() tea.Cmd {
	if len(m.unsaid) == 0 || m.confirm != nil {
		return nil
	}
	var say []uploadFailure
	var cancel uploadFailure
	for _, f := range m.unsaid {
		switch {
		case f.cancel != "":
			cancel = f
		case f.forced || !m.failShown(f.row):
			say = append(say, f)
		}
	}
	m.unsaid = nil
	if len(say) == 0 {
		if cancel.cancel == "" {
			return nil
		}
		cmd := m.sayCancelled(cancel)
		m.failSaid = m.notice // the editor's words wait for it too
		return cmd
	}
	f := say[len(say)-1]
	room, to := sanitize.Safe{}, ""
	if f.room.Width() > 0 && m.cur != f.ref {
		room, to = f.room, " to "
	}
	first := ""
	failed, reason := f.words()
	if len(say) > 1 {
		first = fmt.Sprintf("%d uploads failed; the last: ", len(say))
	}
	cmd := m.sayFile(func(file, room string) string {
		return first + file + failed + to + room + ": " + reason
	}, f.name, room)
	m.failSaid = m.notice // the editor's words wait for it (M4.1d2, B19)
	return cmd
}

// sayCancelled says the end of a cancelled write. In a bar too narrow for the
// words beside the least of the name, their short form is said: that the server
// may have the file must show (M4.2a3, B9).
func (m *Shell) sayCancelled(f uploadFailure) tea.Cmd {
	cmd := m.sayFile(func(file, _ string) string { return f.lead + file + f.cancel }, f.name, sanitize.Safe{})
	if f.lead != "" {
		// M4.2a9, B12: the name gives way further, so that the words show
		// at 40 columns.
		m.notice.narrow = func(cells int) sanitize.Safe {
			avail := cells - sanitize.StringWidth(f.lead+f.cancel)
			return sanitize.Line(f.lead + cutName(f.name, max(avail, 2)) + f.cancel)
		}
	}
	if f.cancelShort == "" {
		return cmd
	}
	long := m.notice.narrow
	m.notice.narrow = func(cells int) sanitize.Safe {
		if s := long(cells); s.Width() <= cells {
			return s
		}
		avail := cells - sanitize.StringWidth(f.cancelShort)
		return sanitize.Line(cutName(f.name, max(avail, 4)) + f.cancelShort)
	}
	return cmd
}

// fileMark is the mark of a file, as on its card (D§8.10).
func (m *Shell) fileMark() string {
	if m.opts.ASCII {
		return "[file] "
	}
	return "▤ "
}

// fileRow is the line of a file under a waiting message's caption (B16), in
// w cells: the name is cut first, so that the size shows.
func (m *Shell) fileRow(f *client.PostFile, w int) sanitize.Safe {
	mark, size := m.fileMark(), " ("+fileSize(f.Size, false)+")"
	name := sanitize.Line(f.Name)
	if room := w - sanitize.StringWidth(mark) - sanitize.StringWidth(size); room >= 4 && name.Width() > room {
		name = sanitize.Line(strings.TrimRight(sanitize.Fit(name, room).String(), " "))
	}
	return sanitize.Fit(sanitize.Line(mark+name.String()+size), max(w, 1))
}

// fileCopy is what a copy of a waiting message with files takes: its
// caption and each file's line, whole (M4.2b3, B8).
func (m *Shell) fileCopy(caption string, files []client.PostFile) string {
	var lines []string
	if caption != "" {
		lines = append(lines, caption)
	}
	for _, f := range files {
		lines = append(lines, m.fileMark()+sanitize.Line(f.Name).String()+" ("+fileSize(f.Size, false)+")")
	}
	return strings.Join(lines, "\n")
}

// fileSize is n bytes as `820 B`, `14 KB`, `2.1 MB`, `1.2 GB` or `1.2 TB`,
// by thousands, with one decimal from MB up (B11): to the nearest, or
// rounded down.
func fileSize(n int64, down bool) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	unit := int64(1000)
	for k := 0; ; k++ {
		step := unit // what one of the last digit shown is worth
		if k > 0 {
			step = unit / 10
		}
		q := n / step
		if !down && n%step >= (step+1)/2 {
			q++
		}
		whole := q
		if k > 0 {
			whole = q / 10
		}
		if whole < 1000 || k == len(units)-1 {
			if k == 0 {
				return fmt.Sprintf("%d %s", q, units[k])
			}
			return fmt.Sprintf("%d.%d %s", q/10, q%10, units[k])
		}
		unit *= 1000
	}
}
