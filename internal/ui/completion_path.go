package ui

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/text/unicode/norm"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// Tab in the path of /upload (docs/DESIGN.md §8.8; slice M4.2a5,
// docs/briefs/M4.2a5.md): the files and folders whose names start with what
// is typed, in the completion popup. The folder is read in a command of its
// own, since reading can hang. Unlike the other lists this one is never
// opened by typing: it is there while Shell.pathc is not nil, from a Tab
// until it closes. Nothing of the path is sent to the server.

const (
	kindPath = '~' // the kind of a path's word; no trigger rune
	// compPaths is the most rows of a path's list, and pathReadsMax the
	// most reads that have not ended at once (B13).
	compPaths    = 200
	pathReadsMax = 8

	// pathFull is said where a name or a `/` would pass the input's limit
	// (B5).
	pathFull = "the input is full; not inserted"
)

// pathList is the list, from a Tab until it closes.
type pathList struct {
	ref    roomRef
	slash  *slashLine
	draft  []rune // and pos: the line at the last sync
	pos    int
	folder string // the folder the list is for, as parseUpload reads it
	name   string // and as it is named (sendfile.FolderName)
	loaded bool   // listing is the folder's; else it is being read
	// fill is the line at the newest Tab, nil once the list is after a
	// folder that was chosen, filled in or typed (B3).
	fill    *pathAt
	listing sendfile.Listing
	// rows and meta are the matches of text, worked out once for each text
	// and read (B13); worked counts how often.
	text       string
	rows       []compRow
	meta       []compMeta
	more, have bool
	worked     int
}

// pathAt is the line, the cursor and the room at a Tab.
type pathAt struct {
	draft []rune
	pos   int
	ref   roomRef
}

// pathReadMsg is the end of the read of folder.
type pathReadMsg struct {
	folder  string
	listing sendfile.Listing
	err     error
}

// pathWord is the path of /upload up to the cursor: the name to complete is
// the line from rune from to the cursor, to. folder is what is before it and
// text the name typed, both as parseUpload reads them; q is the quote open
// at from and qc the one open at the cursor, 0 for none; esc: a `\` right
// before the cursor was passed over.
type pathWord struct {
	from, to     int
	folder, text string
	q, qc        rune
	esc          bool
}

// pathWord is the path the cursor is in, or would start at, in a /upload
// line (B1, B2): ok is false where there is none, in an edit, a thread's
// title and a draft with a line break among others.
func (m *Shell) pathWord() (w pathWord, ok bool) {
	if m.asideOpen() {
		return w, false
	}
	if name, _ := commandWords(m.draft); name != "/upload" || slices.ContainsFunc(m.draft, func(r rune) bool { return strings.ContainsRune(pathBreaks, r) }) {
		return w, false
	}
	d, p := m.draft, m.pos()
	i := len("/upload")
	if p <= i || i >= len(d) || !unicode.IsSpace(d[i]) {
		return w, false
	}
	for i < p && unicode.IsSpace(d[i]) {
		i++
	}
	type char struct {
		r    rune
		at   int
		bare bool // not after a `\`
	}
	var chars []char
	quotes := map[int]bool{} // where a quote opens or closes
	end, qc, esc := readWord(d[:p], i, func(r rune, at int, escaped bool) {
		chars = append(chars, char{r, at, !escaped})
	}, func(at int) { quotes[at] = true })
	if end < p {
		return w, false // past the path: in the caption
	}
	// In double quotes a `\` with nothing after it is read as itself.
	if n := len(chars); qc == '"' && n > 0 && chars[n-1].at == p-1 && chars[n-1].bare && chars[n-1].r == '\\' {
		chars, esc = chars[:n-1], true
	}
	slash := -1
	for k, c := range chars {
		if c.r == '/' {
			slash = k
		}
	}
	from := i
	if slash >= 0 {
		from = chars[slash].at + 1
	}
	for from < p && quotes[from] {
		from++
	}
	var folder, text strings.Builder
	for k, c := range chars {
		if k <= slash {
			folder.WriteRune(c.r)
		} else {
			text.WriteRune(c.r)
		}
	}
	_, q, _ := readWord(d[:from], i, func(rune, int, bool) {}, func(int) {})
	return pathWord{from: from, to: p, folder: folder.String(), text: text.String(), q: q, qc: qc, esc: esc}, true
}

// writeName is name written so that parseUpload reads it back exactly, in
// the quote q, 0 for none (B10). first: the name starts the path, where a
// space at its start would be passed over, and `~` would be the home
// directory where home is known.
func writeName(name string, q rune, first, home bool) string {
	var b strings.Builder
	if first && home && name == "~" {
		b.WriteString("./")
	}
	for i, r := range name {
		switch {
		case q == '\'' && r == '\'':
			b.WriteString(`'\''`)
			continue
		case q == '"' && (r == '"' || r == '\\'):
			b.WriteByte('\\')
		case q == 0 && (strings.ContainsRune("\\'\" \t"+pathBreaks, r) || first && i == 0 && unicode.IsSpace(r)):
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// pathBad reports a name that the input can't hold as it is, or of which
// nothing shows (B9).
func pathBad(name string) bool {
	return !utf8.ValidString(name) || strings.ContainsAny(name, "\t"+pathBreaks) || cleanTyped(name) != name ||
		sanitize.LineCells(name, 1<<12).String() == ""
}

// pathTab is Tab with the list closed, or while its folder is read, in the
// path of /upload: ok reports whether there is such a path (B1, B3).
func (m *Shell) pathTab() (cmd tea.Cmd, ok bool) {
	f := m.opts.Files
	if f == nil || f.List == nil || f.Folder == nil {
		return nil, false
	}
	w, ok := m.pathWord()
	if !ok {
		return nil, false
	}
	// B2: `~` alone and `..` become folders.
	if w.folder == "" && w.text == "~" && f.Home || w.text == ".." {
		// The `/` takes the place of a `\` before the cursor, which would
		// take it in turn, and of one that is there already.
		from, to := w.to, w.to
		if w.esc {
			from--
		}
		if to < len(m.draft) && m.draft[to] == '/' {
			to++
		}
		switch {
		case from == w.to && to > w.to:
			// It is there: only the cursor moves.
		case len(m.draft)-(to-from)+1 > maxDraft:
			return m.sayErr(pathFull), true
		default:
			m.change(undoOwn, from, to, []rune("/"))
			m.wrote = true
		}
		m.setPos(from + 1)
		if w, ok = m.pathWord(); !ok {
			return nil, false
		}
		m.openPath(w, nil)
		return nil, true
	}
	at := &pathAt{slices.Clone(m.draft), m.pos(), m.cur}
	if pc := m.pathc; pc != nil && !pc.loaded && pc.folder == w.folder {
		pc.fill = at // the newest Tab
		return nil, true
	}
	m.openPath(w, at)
	return nil, true
}

// openPath opens the list for the folder of w; settlePath reads it.
func (m *Shell) openPath(w pathWord, at *pathAt) {
	m.pathc = &pathList{ref: m.cur, slash: m.slash, draft: slices.Clone(m.draft), pos: m.pos(),
		folder: w.folder, name: m.opts.Files.Folder(w.folder), fill: at}
	m.comp = completion{kind: kindPath, start: w.from, prefix: string(kindPath) + w.text, draft: m.pathc.draft}
}

// closePath ends the list, and with it the wait for a folder. The line
// stays.
func (m *Shell) closePath() {
	if m.pathc != nil {
		m.pathc = nil
		m.comp.kind, m.comp.sel, m.comp.selID = 0, 0, ""
	}
}

// pathSet is the list's word and rows; ok is false when the list is closed
// or the cursor's folder is another than its own.
func (m *Shell) pathSet() (compSet, bool) {
	pc := m.pathc
	if pc == nil {
		return compSet{}, false
	}
	w, ok := m.pathWord()
	if !ok || w.folder != pc.folder {
		return compSet{}, false
	}
	s := compSet{kind: kindPath, start: w.from, prefix: string(kindPath) + w.text, ok: true, asking: !pc.loaded}
	if pc.loaded {
		m.pathMatch(pc, w.text)
		s.rows, s.meta, s.more = pc.rows, pc.meta, pc.more
	}
	return s, true
}

// pathPrefix reports whether name starts with text, whose NFC form is nfc,
// ignoring case, also where the two write an accented letter differently, as
// one character or as a letter and its accent: many a Mac's files have the
// second, what is typed the first. It costs no more than the name is long,
// however long the text: pathMatch asks it for each name.
func pathPrefix(name, text, nfc string) bool {
	return foldPrefix(name, text) || foldPrefix(norm.NFC.String(name), nfc)
}

// pathTyped is the row the ▶ starts on (B4): the name typed in full,
// exactly, else with its accents written the other way (pathPrefix), else
// ignoring case too, else the first.
func pathTyped(s compSet, text string) int {
	nfc := norm.NFC.String(text)
	same, fold := -1, -1
	for i, mt := range s.meta {
		id := norm.NFC.String(mt.id)
		switch {
		case mt.id == text:
			return i
		case same < 0 && id == nfc:
			same = i
		case fold < 0 && strings.EqualFold(id, nfc):
			fold = i
		}
	}
	if same >= 0 {
		return same
	}
	return max(fold, 0)
}

// pathMatch works out the rows of text, once for each text and read: the
// names that start with it, ignoring case, those with a dot first only when
// the text has one (B7), at most compPaths.
func (m *Shell) pathMatch(pc *pathList, text string) {
	if pc.have && pc.text == text {
		return
	}
	pc.text, pc.have, pc.rows, pc.meta, pc.more = text, true, nil, nil, pc.listing.More
	pc.worked++
	nfc := norm.NFC.String(text)
	for _, e := range pc.listing.Entries {
		if !pathPrefix(e.Name, text, nfc) || strings.HasPrefix(e.Name, ".") && !strings.HasPrefix(text, ".") {
			continue
		}
		if len(pc.rows) == compPaths {
			pc.more = true
			break
		}
		suffix := ""
		if e.Dir {
			suffix = "/"
		}
		r := compRow{name: e.Name + suffix, bad: pathBad(e.Name)}
		if r.bad {
			r.label = m.compMark() + sanitize.Line(e.Name).String() + suffix
		}
		pc.rows = append(pc.rows, r)
		pc.meta = append(pc.meta, compMeta{id: e.Name})
	}
}

// pathSync is compSync for the list (B4, B6): it follows the text typed and
// deleted, takes another folder for a `/`, and closes when the line's
// cursor moves on its own, the path is left, the room changes or a key of
// the other lists closed it. It reports whether the list is still there.
func (m *Shell) pathSync() bool {
	pc := m.pathc
	if pc == nil {
		return false
	}
	w, ok := m.pathWord()
	moved := slices.Equal(pc.draft, m.draft) && pc.pos != m.pos()
	if !ok || moved || m.comp.closed || m.comp.kind != kindPath || m.cur != pc.ref || m.draftAt != pc.ref || m.slash != pc.slash {
		m.closePath()
		return false
	}
	if !slices.Equal(pc.draft, m.draft) {
		pc.draft = slices.Clone(m.draft)
	}
	pc.pos = m.pos()
	if w.folder != pc.folder {
		// B6: the old folder's result is dropped.
		pc.folder, pc.name = w.folder, m.opts.Files.Folder(w.folder)
		pc.loaded, pc.have, pc.fill, pc.listing = false, false, nil, sendfile.Listing{}
		pc.rows, pc.meta = nil, nil
		m.comp.prefix = "" // the ▶ is placed again
	}
	c := &m.comp
	c.start, c.draft, c.pasted, c.jumped, c.waiting = w.from, pc.draft, false, false, false
	if s, ok := m.pathSet(); ok && c.prefix != s.prefix {
		c.prefix = s.prefix
		m.compPut(s, pathTyped(s, w.text))
	}
	return true
}

// pathOver reports something open over the input: nothing is filled in
// under it, and a failure is not said (B3, B12).
func (m *Shell) pathOver() bool {
	return m.welcome || m.menuOpen() || m.confirm != nil || m.top() != modeInput
}

// settlePath starts the read of the list's folder, where it has none and no
// read of it runs (B11, B13).
func (m *Shell) settlePath() tea.Cmd {
	pc := m.pathc
	if pc == nil || pc.loaded || m.pathReads[pc.folder] {
		return nil
	}
	if len(m.pathReads) >= pathReadsMax {
		name, over := pc.name, m.pathOver()
		m.closePath()
		if over {
			return nil
		}
		return m.sayFolder(func(folder string) string {
			return "can't read " + folder + ": other folders are still being read"
		}, name)
	}
	if m.pathReads == nil {
		m.pathReads = map[string]bool{}
	}
	folder, list := pc.folder, m.opts.Files.List
	m.pathReads[folder] = true
	return func() tea.Msg {
		l, err := list(folder)
		return pathReadMsg{folder, l, err}
	}
}

// pathRead takes the end of a read, which counts only for the folder the
// list waits for: a failure and nothing to list are said (B12), one match
// is filled in after a Tab (B3), and more are listed, as is one from a
// folder with names left unread, of which another may match (B13).
func (m *Shell) pathRead(msg pathReadMsg) tea.Cmd {
	delete(m.pathReads, msg.folder)
	pc := m.pathc
	if pc == nil || pc.loaded || pc.folder != msg.folder {
		return nil
	}
	over := m.pathOver()
	if msg.err != nil {
		name := pc.name
		m.closePath()
		if over {
			return nil
		}
		words := func(folder string) string { return "can't read " + folder + ": " + msg.err.Error() }
		var fe *sendfile.FolderError
		if errors.As(msg.err, &fe) {
			words, name = fe.Words, fe.Folder
		}
		return m.sayFolder(words, name)
	}
	pc.loaded, pc.listing = true, msg.listing
	w, ok := m.pathWord()
	if !ok || w.folder != pc.folder {
		return nil // compSync closes it or reads again
	}
	s, _ := m.pathSet()
	after := pc.fill != nil
	if len(s.rows) == 0 {
		if !after && len(msg.listing.Entries) > 0 {
			return nil // not drawn until a name fits again (B6)
		}
		name, more := pc.name, msg.listing.More
		m.closePath()
		if over {
			return nil
		}
		text := w.text
		return m.sayFolder(func(folder string) string {
			switch {
			case text == "":
				return "nothing to list in " + folder
			case more:
				return "nothing among the first " + strconv.Itoa(sendfile.MaxNames) + " names in " + folder + ` starts with "` + text + `"`
			}
			return "nothing in " + folder + ` starts with "` + text + `"`
		}, name)
	}
	m.comp.prefix = s.prefix
	m.compPut(s, pathTyped(s, w.text))
	waits := !m.editorWait.IsZero() && m.within(m.editorWait, noticeFor) // Ctrl+X
	if at := pc.fill; len(s.rows) == 1 && !s.more && at != nil && !s.rows[0].bad && !over && !waits &&
		slices.Equal(at.draft, m.draft) && at.pos == m.pos() && at.ref == m.cur {
		if !m.pathChoose(w, pc.listing, s, 0) {
			return m.sayErr(pathFull)
		}
	}
	return nil
}

// sayFolder says words of a folder as a warning; in a bar too narrow for
// them the folder is cut at its start (B12).
func (m *Shell) sayFolder(words func(folder string) string, folder string) tea.Cmd {
	cmd := m.say(words(folder), stWarn)
	ell := m.glyphs().ell
	m.notice.narrow = func(cells int) sanitize.Safe {
		avail := cells - sanitize.StringWidth(words(""))
		return sanitize.Line(words(cutStart(folder, max(avail, 8), ell).String()))
	}
	return cmd
}

// cutStart is s in at most cells cells: whole, or ell and its end.
func cutStart(s string, cells int, ell string) sanitize.Safe {
	if whole := sanitize.Tail(s, 1<<16); whole.Width() <= cells {
		return whole
	}
	room := cells - sanitize.StringWidth(ell)
	if room < 0 {
		return sanitize.Safe{}
	}
	return sanitize.Line(ell + sanitize.Tail(s, room).String())
}

// cutNameMiddle is a name in at most cells cells: whole, or its start and
// its end around ell, so that the end still tells (B8).
func cutNameMiddle(t sanitize.Safe, cells int, ell string) sanitize.Safe {
	if t.Width() <= cells {
		return t
	}
	room := cells - sanitize.StringWidth(ell)
	if room < 2 {
		return cutCells(t, cells, ell)
	}
	end := sanitize.Tail(t.String(), (room+1)/2)
	return sanitize.Line(cutCells(t, room-end.Width(), "").String() + ell + end.String())
}

// pathRuns reports that Enter runs the line as typed: while the folder is
// read, and on a file typed in full with the cursor at the path's end and no
// quote open (B4, B11).
func (m *Shell) pathRuns(s compSet) bool {
	if len(s.rows) == 0 {
		return true
	}
	w, ok := m.pathWord()
	r := s.rows[m.compSel(len(s.rows))]
	return ok && !r.bad && r.name == w.text && !w.esc && w.qc == 0 &&
		(w.to == len(m.draft) || m.draft[w.to] == ' ' || m.draft[w.to] == '\t')
}

// pathChoose puts the name of row i in the line (B5, B10): a folder with a
// `/` after it, the list going on inside it; a file with the quote closed
// and one space, the list closed. It is one step of undo. It reports false
// where the line would pass the input's limit.
func (m *Shell) pathChoose(w pathWord, l sendfile.Listing, s compSet, i int) bool {
	name, d := s.meta[i].id, m.draft
	dir := strings.HasSuffix(s.rows[i].name, "/")
	add := []rune(writeName(name, w.q, w.folder == "", m.opts.Files.Home))
	end := w.to
	// A quote opened in the text that is replaced, closed right after the
	// cursor, goes with it.
	if w.qc != 0 && w.qc != w.q && end < len(d) && d[end] == w.qc {
		end++
	}
	// take uses r where it is there already, and adds it where not.
	take := func(r rune) {
		if end < len(d) && d[end] == r {
			end++
		}
		add = append(add, r)
	}
	if dir {
		take('/')
	} else {
		if w.q != 0 {
			if w.qc != w.q {
				add = append(add, w.q)
			} else {
				take(w.q)
			}
		}
		if end < len(d) && d[end] == '\t' {
			take('\t')
		} else {
			take(' ')
		}
	}
	if len(d)-(end-w.from)+len(add) > maxDraft {
		return false
	}
	m.change(undoOwn, w.from, end, add)
	m.wrote = true
	m.setPos(w.from + len(add))
	if !dir {
		m.closePath()
		return true
	}
	// B3: a folder that was chosen is listed, not filled in. The line is the
	// list's own: where its `/` was there already only the cursor moved,
	// which pathSync would take for the user's move.
	pc := m.pathc
	pc.fill, pc.draft, pc.pos = nil, slices.Clone(m.draft), m.pos()
	return true
}

// pathKey handles key k while the list is there (B4). done reports that
// the key is taken care of: handled says whether it was taken, else it goes
// on to the table.
func (m *Shell) pathKey(msg tea.KeyPressMsg, k string) (cmd tea.Cmd, handled bool) {
	pc := m.pathc
	s, ok := m.pathSet()
	if !ok {
		return nil, false
	}
	shown := m.compShown()
	n := len(s.rows)
	sel := m.compSel(n)
	if k == "ctrl+j" && !m.enhanced {
		k = "enter" // as compKey
	}
	switch k {
	case "enter":
		if shown && !m.pathRuns(s) {
			if s.rows[sel].bad {
				return m.sayErr("this name holds characters that cannot be typed safely; not inserted"), true
			}
			w, _ := m.pathWord()
			if !m.pathChoose(w, pc.listing, s, sel) {
				return m.sayErr(pathFull), true
			}
			return nil, true
		}
		m.closePath() // the line runs, refused or not
		return nil, false
	case "up", "ctrl+p", "shift+tab", "down", "ctrl+n", "tab":
		switch {
		case !pc.loaded:
			if k == "tab" {
				cmd, _ = m.pathTab()
			}
			return cmd, true
		case n == 0:
			if k == "tab" {
				m.closePath() // it reads anew, as from closed
			}
			return nil, false
		case !shown:
			return nil, k == "tab" // no room: it moves no row
		}
		by := 1
		if k == "up" || k == "ctrl+p" || k == "shift+tab" {
			by = n - 1
		}
		m.compPut(s, (sel+by)%n)
		return nil, true
	case "esc":
		taken := shown
		m.closePath() // the text stays
		return nil, taken
	}
	a := lookup(k, modeInput, false)
	if a == actDeleteToEnd && m.pos() < len(m.draft) {
		return nil, false // the list follows the text
	}
	closes := movesDraft(a)
	switch k {
	case "left", "right", "ctrl+u", "ctrl+j", "alt+enter", "shift+enter",
		"f2", "f3", "shift+up", "shift+down", "pgup", "pgdown":
		closes = true
	}
	if a := lookupAnywhere(k); a == actSwitcher || a == actHelp {
		closes = true
	}
	if closes {
		m.closePath()
		return nil, false
	}
	if shown && msg.Mod&tea.ModAlt != 0 && lookup(k, modeInput, len(m.draft) == 0) == 0 {
		// An Alt+key with no binding is Esc, then the key (compKey).
		m.closePath()
		plain := withoutAlt(msg)
		if m.spentByEsc(plain) {
			return nil, true
		}
		return m.key(plain), true
	}
	if msg.Mod&tea.ModAlt != 0 && lookup(k, modeInput, len(m.draft) == 0) == 0 {
		m.closePath()
	}
	return nil, false
}
