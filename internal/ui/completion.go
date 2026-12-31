package ui

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The completion popup (docs/DESIGN.md §8.2, §8.3, §8.8; slice M3.1c1,
// docs/briefs/M3.1c1.md, the M3.1c mockup): a list right above the input
// that completes the word at the cursor. This slice has its first
// source: `/` at the start of the draft, with the commands apron-tui
// runs itself. It is not a mode: the badge stays WRITE, and the popup
// is shown while the draft's text up to the cursor starts a listed name
// (compState) and Esc has not closed it (B7). compKey, called before
// the binding table, has its keys (B5–B9). Every `/` row is apron-tui's
// own text.
//
// Slice M3.1c2 (docs/briefs/M3.1c2.md) adds a second source: `#` at the
// start of a word lists the current server's joined rooms and threads.
// Those rows are server bytes (room IDs and names), drawn only through
// sanitize; an ID that cannot be typed safely is marked and inserts
// nothing (docs/DESIGN.md §8.8, V-S-3).
//
// Slice M3.1c3 (docs/briefs/M3.1c3.md) adds a third: `:` at the start of
// a word lists the names of apron-tui's own emoji table (emoji.go). It
// opens as the user types at two characters after the `:`, on Tab at
// one (completion.opened), and the popup is shown per compShown.

const (
	compRowsMax = 8   // the most rows the popup lists (B12)
	compBoxMax  = 60  // the box is at most this wide, borders included
	compColMax  = 26  // the name column is at most this wide, with help text
	compRowPad  = 7   // a box's cells besides the name column: borders, ▶, gaps
	compIDMin   = 8   // an `@` look-alike row's ID column gives way down to this (M3.3a2, B8)
	compRooms   = 200 // the most `#` rows kept (c2, B4)
)

// The kinds of word the popup completes: the trigger rune.
const (
	kindCommand = '/'
	kindRoom    = '#'
	kindEmoji   = ':'
	kindPerson  = '@'
)

// completion is the popup's state: closed by Esc (or by a key that
// closes it) until the word ends (B7), the row with the ▶, and the text
// it was last worked out for, so that typing puts the ▶ on the first row
// again (for `#`, on the room whose ID is typed in full, if one is
// listed: c2, B6).
//
// kind and start name the word it was last worked out for (the trigger
// rune and its offset in the draft): a different word opens afresh, and
// closed holds per word (c2, B7). selID is the room ID under the ▶ of a
// `#` list, so that the ▶ stays on its room when the rooms change (B9).
// pasted says that the draft's last change was a paste, which never
// opens the popup, also on a word it starts (B1); compSync clears it.
// jumped says that a moving key of M4.1b or M4.1c was pressed, or a tap
// placed the cursor: a word it reaches, a `/` one too, waits (M4.1b, B9;
// M4.1c, B10); compSync clears it too.
// draft is the draft's text when compSync last ran; waiting says that a
// cursor move, the text unchanged, reached the `#` or `:` word, which
// then opens only once the word is edited or on Tab (B1: it opens as the
// user types and on Tab), or that the `/` draft came back from a thread's
// title (endEdit; M3.7a2, B6), or that a moving key or a tap (jumped)
// reached a word of any kind, which opens the same way. opened says that
// a `:` word was shown: at two characters after the `:` with a row,
// neither closed nor waiting (emojiShows), or on Tab; it then stays down
// to one (c3, B2, B3), and compShown draws no `:` word without it.
type completion struct {
	closed  bool
	waiting bool
	opened  bool
	pasted  bool
	jumped  bool
	sel     int
	prefix  string
	kind    rune
	start   int
	selID   string
	draft   []rune
	// hash is the start of the `#` word the word lies in (the `#` word
	// itself, or the one a `:` word is inside), -1 for none; listed says
	// that the word was drawn when compSync last ran. They carry the state
	// over when the rows move the popup between a `#` word and a `:` word
	// inside it (c3, B7).
	hash   int
	listed bool
}

// compRow is one row of the list: a name and its help text. A server's
// command (slice M3.1c4) also has its hint, shown after the name, and bad:
// its name holds characters that cannot be typed safely (B2).
type compRow struct {
	name, desc string
	hint       string
	bad        bool
	// atOnce: Enter on the row runs the command (M4.1a2, B6).
	atOnce bool
	// label is what a bad row draws in place of its name: the mark and the
	// name sanitize.Ident leaves of it (c4, B2).
	label string
}

// compCommands are the rows of `/`: one for each slash command of a
// working row of the binding table that apron-tui runs itself, in the
// help's order, each with the help's text (B2). /members does not work,
// and /notify has no row (M4).
func compCommands() []compRow {
	var out []compRow
	for _, r := range bindings {
		if !r.works || r.run == nil {
			continue
		}
		for _, c := range r.commands {
			out = append(out, compRow{name: c, desc: r.commandText(c), atOnce: slices.Contains(r.atOnce, c)})
		}
	}
	return out
}

// shown is the text drawn for the row's name: its label when it has one.
func (r compRow) shown() string {
	if r.label != "" {
		return r.label
	}
	return r.name
}

// labelWidth is the cells of the row's name column: its name, and a
// space and its hint when it has one.
func (r compRow) labelWidth() int {
	w := sanitize.Line(r.shown()).Width()
	if r.hint != "" {
		w += 1 + sanitize.Line(r.hint).Width()
	}
	return w
}

// compMeta is what a `#` row keeps besides its text: the room's ID as the
// server sent it, and whether it can be inserted (compOK, or why not). A
// `:` row keeps the emoji it inserts in id (c3, B5).
type compMeta struct {
	id  string
	bad int
	// alike is the other user_id an `@` row looks like, as sanitize.Ident
	// shows it; "" when none (M3.3a2, B8). The layout reads it, never the
	// row's text, which a name could imitate.
	alike string
}

const (
	compOK      = iota
	compUnsafe  // sanitize.IdentUnchanged refuses the ID (V-S-3)
	compNotAnID // not one whole A.3 ID: cannot be written as #id
)

// compSet is the word at the cursor and its rows: the trigger's kind and
// offset, the text from the trigger to the cursor (the trigger included),
// the rows that match it (for `/` and `#` they start with it; for `:`
// see emojiSet), for `#` and `:` their meta in step, and whether
// more rooms matched than the 200 kept (B4). ok is false when the draft
// holds no such word.
type compSet struct {
	kind   rune
	start  int
	prefix string
	rows   []compRow
	meta   []compMeta
	more   bool
	ok     bool
	// asking: the `/` popup's last row is the `asking <server>…` row (c4,
	// B4); it is never chosen, and counts in no edge.
	asking bool
	// local: the `/` popup's first rows that are apron-tui's own (c4).
	local int
}

// compSet works out the word at the cursor: the path of /upload where its
// list is there (completion_path.go), else the `/` of a command first,
// else the `#` word when it lists at least one room, closed or not (c2,
// B1, B3), else the `:` word (c3, B7). So a `:` inside a `#` word (`#:ta`,
// `#ops-:e`) lists emoji only when no room matches the `#` word.
func (m *Shell) compSet() compSet {
	if s, ok := m.pathSet(); ok {
		return s
	}
	if m.titling() {
		// M3.7a2, B6: a title is plain text, but for the emoji names.
		if _, ok := m.emojiWord(); ok {
			return m.emojiSet()
		}
		return compSet{}
	}
	s := m.commandSet()
	if s.ok && len(s.rows) > 0 {
		return s
	}
	a := m.personSet() // M3.3a2, B3: after `/`, before `#` and `:`
	if a.ok && len(a.rows) > 0 {
		return a
	}
	r := m.roomSet()
	if r.ok && len(r.rows) > 0 {
		return r
	}
	if _, ok := m.emojiWord(); ok {
		return m.emojiSet()
	}
	if a.ok && !(s.ok && s.asking) {
		return a
	}
	if r.ok && !(s.ok && s.asking) {
		return r
	}
	return s
}

// compState is the word at the cursor: the text from the trigger to the
// cursor and the rows that match it, and whether the draft is one that
// B1 opens the popup for, with or without a row. Tests use it;
// compShown also needs the kind and opened.
func (m *Shell) compState() (prefix string, rows []compRow, ok bool) {
	s := m.compSet()
	return s.prefix, s.rows, s.ok
}

// commandSet is the `/` word (c1): the draft's text up to the cursor,
// and the commands that start with it (B3). A draft that does not start
// with a single `/`, that holds a line break, or whose cursor stands on
// the `/` or before it is not one; nor is a later word that no listed
// name starts (B4).
func (m *Shell) commandSet() compSet {
	d := m.draft
	p := m.pos()
	if !isCommand(string(d)) || p < 1 || m.editing() { // B9: no / popup in an edit
		return compSet{}
	}
	for _, r := range d {
		if r == '\n' {
			return compSet{}
		}
	}
	s := compSet{kind: kindCommand, prefix: string(d[:p]), ok: true}
	for _, r := range compCommands() {
		if strings.HasPrefix(r.name, s.prefix) {
			s.rows = append(s.rows, r)
		}
	}
	s.local = len(s.rows)
	if len(m.servers) > 0 {
		// The server's commands, after apron-tui's, in its order (c4, B2).
		// At most 200 of them (B2); `+` when one left out matches.
		cl := &m.servers[m.currentIndex()].cl
		if cl.have {
			for _, r := range cl.rows {
				if strings.HasPrefix(r.name, s.prefix) {
					s.rows = append(s.rows, r)
				}
			}
			s.more = cl.more(s.prefix)
		}
		s.asking = cl.asking()
	}
	if len(s.rows) == 0 && strings.Contains(s.prefix, " ") {
		return compSet{}
	}
	return s
}

// asciiAlnum reports whether r is an ASCII letter or digit.
func asciiAlnum(r rune) bool { return render.IsASCIIAlnum(r) }

// roomWord is where the `#` word at the cursor starts (c2, B1): the
// nearest `#` before the cursor with no white space between, standing at
// the draft's start or after a character that is no ASCII letter or digit
// (`tag#ops` opens nothing) and no `#` (`##` opens nothing), the cursor
// after it. A.3: "The prefix is not preceded by a letter or digit"; N147:
// read as ASCII, as A.3's ID characters are.
func (m *Shell) roomWord() (int, bool) {
	d := m.draft
	i := m.pos() - 1
	for ; i >= 0 && d[i] != '#'; i-- {
		if unicode.IsSpace(d[i]) {
			return 0, false
		}
	}
	if i < 0 || i > 0 && (asciiAlnum(d[i-1]) || d[i-1] == '#') {
		return 0, false
	}
	return i, true
}

// roomSet is the `#` word and the rooms of the current server that match
// it (c2, B2–B5): the open room's server, or the first one when no room
// is open. There is none in the path of /upload (M4.2a4, B3).
func (m *Shell) roomSet() compSet {
	start, ok := m.roomWord()
	if !ok || m.inUploadPath(start) {
		return compSet{}
	}
	s := compSet{kind: kindRoom, start: start, prefix: string(m.draft[start:m.pos()]), ok: true}
	if len(m.servers) == 0 {
		return s
	}
	srv := m.currentIndex() // the server the status bar is about (B2)
	s.rows, s.meta, s.more, _ = compRoomRows(m.order, &m.servers[srv], srv, s.prefix[1:], m.compMark())
	return s
}

// compMark is the mark of a row that is not inserted (c2, B5; c4, B2).
func (m *Shell) compMark() string {
	if m.opts.ASCII {
		return "[~=] "
	}
	return "[≈] "
}

// compRoomRows lists the rooms of server s (index srv) among order, in
// that order, whose ID or name as shown starts with text (B3); it stops
// at the 200 first matches and says whether another matched (B4). It
// visits each room of s at most once, and says how many it visited.
func compRoomRows(order []sideRow, s *server, srv int, text, mark string) (rows []compRow, meta []compMeta, more bool, visits int) {
	for _, sr := range order {
		if sr.ref.srv != srv {
			continue
		}
		r := s.rooms[sr.ref.id]
		if r == nil {
			continue
		}
		visits++
		id := sanitize.Ident(r.id).String()
		name := r.name().String()
		if !foldPrefix(id, text) && !foldPrefix(name, text) {
			continue
		}
		if len(rows) == compRooms {
			return rows, meta, true, visits
		}
		bad := compOK
		switch {
		case !sanitize.IdentUnchanged(r.id):
			bad = compUnsafe
		case !render.IsA3ID(r.id):
			bad = compNotAnID
		}
		label := "#" + id
		if bad != compOK {
			label = mark + label
		}
		desc := name
		if name == id {
			desc = ""
		}
		rows = append(rows, compRow{name: label, desc: desc})
		meta = append(meta, compMeta{id: r.id, bad: bad})
	}
	return rows, meta, false, visits
}

// emojiOpen reports whether a `:` word has two or more characters after
// the `:`, which opens it as the user types (c3, B2).
func (s compSet) emojiOpen() bool {
	return s.kind == kindEmoji && len(s.prefix) >= 3
}

// emojiShows reports whether s, a `:` word of two characters or more, is
// drawn now: it has a row, and c is neither closed nor waiting. Only a
// word that was shown stays open down to one character (B2, B3; found by
// the second code review: `:qx` then Backspace, or a word a cursor move
// reached, opened at one).
func (s compSet) emojiShows(c *completion) bool {
	return s.emojiOpen() && len(s.rows) > 0 && !c.closed && !c.waiting
}

// typedRow is the row the ▶ starts on: the room whose ID is the text
// after the `#` as the server sent it, else one equal to it ignoring
// case, as rows match, else the first row. So an ID typed in full sends
// with Enter (c2, B6) wherever its room is in the list. For `/`, with no
// local row listed (a local one keeps the ▶: N116), the server's command
// named as typed, so it sends with Enter also when the server lists a
// longer name first (c4, B10; found by the second code review).
func (s compSet) typedRow() int {
	if s.kind == kindCommand {
		for i := s.local; s.local == 0 && i < len(s.rows); i++ {
			if s.rows[i].name == s.prefix {
				return i
			}
		}
		return 0
	}
	fold := -1
	trig := string(s.kind)
	for i, mt := range s.meta {
		switch {
		case trig+mt.id == s.prefix:
			return i
		case fold < 0 && strings.EqualFold(trig+mt.id, s.prefix):
			fold = i
		}
	}
	return max(fold, 0)
}

// foldPrefix reports whether s starts with p, ignoring case (Unicode
// simple case folding).
func foldPrefix(s, p string) bool {
	for _, pr := range p {
		if s == "" {
			return false
		}
		sr, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		if !foldEq(sr, pr) {
			return false
		}
	}
	return true
}

// foldEq reports whether a and b are the same rune under simple folding.
func foldEq(a, b rune) bool {
	for r := unicode.SimpleFold(a); ; r = unicode.SimpleFold(r) {
		if a == b || r == b {
			return true
		}
		if r == a {
			return false
		}
	}
}

// wordKind reports whether k is a kind of word that opens as the user types
// and waits after a cursor move or a recall: `#`, `@` and `:`.
func wordKind(k rune) bool { return k == kindRoom || k == kindPerson || k == kindEmoji }

// compSync follows the draft after each update: the ▶ goes back to the
// first row when the word changed (for `#`, to the room typed in full),
// and the popup closed by Esc or by a choice starts afresh once the
// draft is no word of its kind (B7), or another word (c2, B7). A `#`
// or `:` word that only a cursor move reached, the text unchanged, stays
// closed (c2, B1; c3, B2). In the same `#` word the ▶ stays on its room when
// the rooms change, and goes to the first row if that room left (c2,
// B9).
func (m *Shell) compSync() {
	if m.pathSync() {
		return
	}
	s := m.compSet()
	c := &m.comp
	pasted := c.pasted
	draft, moved := c.draft, slices.Equal(c.draft, m.draft)
	// reached: a move of M4.1b or M4.1c brought the cursor here.
	reached := c.jumped && moved
	c.pasted, c.jumped = false, false
	if !moved {
		draft = slices.Clone(m.draft)
	}
	hash := -1
	if wordKind(s.kind) {
		hash = m.wordKey()
	}
	// A `#` word and a `:` word inside it are one word for the popup's
	// state (c3, B7): the rows moving it from one to the other carry closed,
	// waiting and shown over, and a flip starts no wait but by a moving key
	// or a tap (reached), which never opens a list (M4.1b, B9; M4.1c, B10).
	flip := s.ok && hash >= 0 && c.hash == hash && s.kind != c.kind &&
		wordKind(c.kind) && wordKind(s.kind)
	wasListed := c.listed
	defer func() {
		c.draft = draft
		c.hash = hash
		if s.ok && s.kind == kindCommand && !moved && !c.closed {
			// c4, B3: the first `/` word typed asks for the server's
			// commands, where c1 would show the popup, with or without a
			// row; a word reached without typing (the draft unchanged)
			// asks nothing until it is typed in or Tab opens it.
			m.askCommands()
		}
		c.listed = s.ok && len(s.rows) > 0 && !c.closed && !c.waiting && (s.kind == kindRoom || s.kind == kindPerson || s.kind == kindEmoji && c.opened)
	}()
	switch {
	case !s.ok:
		*c = completion{}
	case flip:
		closed, waiting := c.closed, c.waiting && moved || reached
		*c = completion{kind: s.kind, start: s.start, prefix: s.prefix, closed: closed, waiting: waiting}
		c.opened = s.kind == kindEmoji && (wasListed || s.emojiShows(c))
		m.compPut(s, s.typedRow())
	case s.kind != c.kind || s.start != c.start:
		// Another word opens afresh; the first word after none keeps what
		// a paste or a key set before it was seen, and a word a paste
		// started stays closed (B1, found by the code and spec reviews).
		// A `#` word the cursor moved to stays closed: Up or Down in a
		// draft of several lines would otherwise move the ▶ instead of
		// the cursor (B1, found by the second code review).
		closed := c.closed && (c.kind == 0 || pasted)
		waiting := wordKind(s.kind) && moved || reached
		*c = completion{kind: s.kind, start: s.start, prefix: s.prefix, closed: closed, waiting: waiting}
		c.opened = s.emojiShows(c)
		m.compPut(s, s.typedRow())
	case s.prefix != c.prefix:
		c.prefix = s.prefix
		c.waiting = c.waiting && moved || reached
		c.opened = c.opened || s.emojiShows(c)
		m.compPut(s, s.typedRow())
	case s.kind == kindRoom || s.kind == kindPerson:
		for i, mt := range s.meta {
			if mt.id == c.selID {
				c.sel = i
				return
			}
		}
		m.compPut(s, 0)
	}
}

// compUntyped marks the draft as put in the input by the shell, not
// typed (a recalled history entry, another room's saved draft): a `#`
// or `:` word it ends in waits for typing or Tab, as one a cursor move
// reached (c2, B1; c3, B2; found by the re-check of the review fixes).
// The list of a /upload path closes (M4.2a5, B4).
//
// It forgets the word last seen, so the next sync takes the draft's word
// as another one, also where it starts at the same place (found by the
// re-check: back to a room with such a draft, a recall while shown).
// An Esc on a `#` word before does not carry over, as a room switch's
// does not (found by the second re-check); a `/` word keeps c1's rule
// (its B7: closed while the draft is a `/` word), so a recall from one
// changes nothing there (found by the third re-check). The wait of a `/`
// word ends, a title's (endEdit; M3.7a2, B6) and a moving key's or a tap's
// (M4.1b, B9; M4.1c, B10): it is that draft's alone, and does not hold the
// list of another room's `/` draft closed. Nor does a move made in the
// draft before, in this same update (jumped: a tap whose return opens the
// room that /join waits for).
func (m *Shell) compUntyped() {
	m.closePath()
	m.comp.draft, m.comp.jumped = slices.Clone(m.draft), false
	if m.comp.kind == kindCommand {
		m.comp.waiting = false
	}
	if wordKind(m.comp.kind) {
		m.comp.kind, m.comp.closed = 0, false
	}
}

// compPasted holds the popup closed for a paste (B1): on the word it is
// in, and on a word the paste starts.
func (m *Shell) compPasted() {
	m.closePath() // M4.2a5, B4: drawn or not
	m.comp.closed, m.comp.pasted = true, true
}

// compSel is the row the ▶ is on among n rows: the index kept, or the
// last row when the rows are fewer (-1 with none). Drawing, the keys and
// the CommandList handler all place the ▶ with it.
func (m *Shell) compSel(n int) int { return min(m.comp.sel, n-1) }

// compPut puts the ▶ on row i of s.
func (m *Shell) compPut(s compSet, i int) {
	m.comp.sel, m.comp.selID = i, ""
	if i < len(s.meta) {
		m.comp.selID = s.meta[i].id
	}
}

// compInput reports whether the input has the keys: WRITE, not the
// welcome screen or a menu, also under a question, which has its keys
// first (B10).
func (m *Shell) compInput() bool {
	if m.welcome || m.menu != nil {
		return false
	}
	if m.top() == modeConfirm {
		return len(m.stack) > 1 && m.stack[len(m.stack)-2] == modeInput
	}
	return m.top() == modeInput
}

// compShown reports whether the popup is drawn now (B1, B3, B7).
func (m *Shell) compShown() bool {
	if !m.compInput() || m.comp.closed || m.comp.waiting {
		return false
	}
	s := m.compSet()
	if s.kind == kindEmoji && !m.comp.opened {
		return false // one character after the `:`, not yet asked for (B2)
	}
	return s.ok && (len(s.rows) > 0 || s.asking) && m.compRoom() > 0
}

// compRule is the row the popup's bottom border stands on: the rule above
// the input, or in the compact layout, which has none, the pane's last
// row (overlayComplete). In the short form (compOpenForm) that row holds
// the list's one row, and the border, one lower, is not drawn.
func (m *Shell) compRule() int {
	return m.height - 2 - m.inputHeight() - m.replyBarHeight() - m.attachHeight()
}

// compHead is the rows the room header takes above the pane: one without
// a sidebar, none with one or in the compact layout (§8.1).
func (m *Shell) compHead() int { return b2i(sidebarWidth(m.width) == 0 && !m.compact()) }

// compRoom is the rows of its list the popup has room for under its top
// border; with none (a 4-row screen with a bar over the input) it is not
// drawn, and so not shown: its keys and its hint never act for a popup
// that is not on the screen.
func (m *Shell) compRoom() int {
	if m.compOpenForm(m.compRule()) {
		return 1
	}
	return m.compRule() - m.compHead() - 1
}

// compOpenForm reports whether the popup, its rule on row rule, has its
// short form (D§8.1): the compact layout's pane of exactly two rows takes
// the top border and one row, without the bottom border.
func (m *Shell) compOpenForm(rule int) bool { return m.compact() && rule-m.compHead() == 1 }

// compTab is Tab with the popup closed (B6): on a word it would open
// for, it opens it, also after Esc; elsewhere nothing.
func (m *Shell) compTab() tea.Cmd {
	if cmd, ok := m.pathTab(); ok {
		return cmd // M4.2a5
	}
	s := m.compSet()
	if s.ok && s.kind == kindCommand {
		m.askCommands() // c4, B3: Tab opens it, so it asks
		s = m.compSet()
	}
	if s.ok && (len(s.rows) > 0 || s.asking) {
		m.comp.closed, m.comp.waiting = false, false
		m.comp.opened = m.comp.opened || s.kind == kindEmoji
	}
	return nil
}

// compKey handles key k while the popup is shown (B5–B9); it reports
// whether it did. A key it does not take goes on to the table, and the
// popup follows the draft.
func (m *Shell) compKey(msg tea.KeyPressMsg, k string) (tea.Cmd, bool) {
	m.compSync()
	if m.pathc != nil {
		return m.pathKey(msg, k) // M4.2a5, also while it is not drawn
	}
	if !m.compShown() {
		return nil, false
	}
	set := m.compSet()
	prefix, rows := set.prefix, set.rows
	n := len(rows)
	sel := m.compSel(n)
	if k == "ctrl+j" && !m.enhanced {
		// Without keyboard enhancements a \n is Return where it sends
		// one (return_key lf, or a terminal not yet set), and a typed
		// Ctrl+J runs a one-line command anyway (keyNewline): Enter, as
		// in selection mode (found by the code and spec reviews).
		k = "enter"
	}
	if lookup(k, modeInput, false) == actDeleteToEnd && m.pos() < len(m.draft) {
		// M4.1d1, B14: with text after the cursor the list follows the text.
		return nil, false
	}
	if a := lookupAnywhere(k); a == actSwitcher || a == actHelp {
		// B8, B9: it closes, and the key does what it does from the input.
		m.comp.closed = true
		return nil, false
	}
	switch k {
	case "up", "ctrl+p", "shift+tab":
		if n > 0 { // the `asking` row alone is never chosen (c4, B4)
			m.compPut(set, (sel+n-1)%n)
		}
		return nil, true
	case "down", "ctrl+n", "tab":
		if n > 0 {
			m.compPut(set, (sel+1)%n)
		}
		return nil, true
	case "esc":
		if m.slash != nil && set.kind == kindCommand {
			m.escSlash() // M4.1a2, B4
			return nil, true
		}
		m.comp.closed = true // the text stays (DESIGN §8.2, rule 1)
		return nil, true
	case "enter":
		if n == 0 {
			return nil, false // only the `asking` row: Enter sends the draft as typed (c4, B4)
		}
		name := rows[sel].name
		if rows[sel].bad {
			// c4, B2: the name cannot be typed safely; the popup stays
			// open on it.
			return m.sayErr("this command's name holds characters that cannot be typed safely; not inserted"), true
		}
		if set.kind == kindRoom || set.kind == kindPerson {
			// c2, B5; M3.3a2, B10: an ID that cannot be typed safely, or
			// written as #id or @id, inserts nothing; the popup stays open
			// on it.
			switch set.meta[sel].bad {
			case compUnsafe:
				return m.sayErr("this ID holds characters that cannot be typed safely; not inserted"), true
			case compNotAnID:
				if set.kind == kindPerson {
					return m.sayErr("this user's ID cannot be written as @id; not inserted"), true
				}
				return m.sayErr("this room's ID cannot be written as #id; not inserted"), true
			}
			name = string(set.kind) + set.meta[sel].id // B6: as the server sent it
		}
		if set.kind == kindEmoji {
			name = set.meta[sel].id // c3, B5: as the table has it; never sends
		} else if name == prefix {
			// Typed in full: Enter sends, as with no popup. On the command
			// line a refused command, or a no to its question, then leaves
			// its text with the list closed (M4.1a2, C21; found by the code
			// review).
			m.comp.closed = m.comp.closed || m.slash != nil && set.kind == kindCommand
			return nil, false
		} else if m.compEnterRuns(set, rows[sel]) {
			return m.compRun(name), true
		}
		if !m.compChoose(set.start, name) {
			// The popup stays open on it, as on a row marked bad.
			return m.sayErr("the input is full; not inserted"), true
		}
		// Held closed (B7), so that the next Enter sends what was
		// chosen: `/read ` would list /read all (found by the code
		// review). Tab opens it again (B6).
		m.comp.closed = true
		return nil, true
	case "left", "right", "ctrl+u", "ctrl+j", "alt+enter", "shift+enter",
		"f2", "f3", "shift+up", "shift+down", "pgup", "pgdown":
		// B8, B9: it closes, and the key does what it does from the
		// input.
		m.comp.closed = true
		return nil, false
	}
	if movesDraft(lookup(k, modeInput, false)) {
		// M4.1b, B9: a moving key closes it and moves, as Left does.
		m.comp.closed = true
		return nil, false
	}
	// On the command line such a key ends it (M4.1a2, B22; escThenKey).
	if msg.Mod&tea.ModAlt != 0 && lookup(k, modeInput, len(m.draft) == 0) == 0 && (m.slash == nil || set.kind != kindCommand) {
		// An Alt+key with no binding is Esc, then the key (DESIGN §8.2,
		// V-UX-8): the popup closes and the key types.
		m.comp.closed = true
		plain := withoutAlt(msg)
		if m.spentByEsc(plain) {
			return nil, true // M4.1b, B7
		}
		return m.key(plain), true
	}
	return nil, false
}

// compRun runs the command name, chosen in the list, as its name typed in
// full does (M4.1a2, B6, B7): a refused one stays in the input, the list
// closed.
func (m *Shell) compRun(name string) tea.Cmd {
	// M4.1d1, B3: a step, which a refused line keeps.
	m.change(undoOwn, 0, len(m.draft), []rune(name))
	m.setPos(len(m.draft))
	m.comp.closed = true
	cmd := m.sendDraft()
	if len(m.draft) == 0 {
		// B8: it ran, so a second Enter does nothing.
		m.ranAt = m.clock()
		m.closedAt = m.ranAt
	}
	return cmd
}

// compRuns reports a `/` list whose ▶ is on a row that Enter runs: typed in
// full, or one that runs at once (M4.1a2, B18).
func (m *Shell) compRuns() bool {
	s := m.compSet()
	if s.kind == kindPath {
		return m.pathRuns(s)
	}
	if s.kind != kindCommand || len(s.rows) == 0 {
		return false
	}
	return m.compEnterRuns(s, s.rows[m.compSel(len(s.rows))])
}

// compEnterRuns reports that Enter runs row r of the `/` list s: its name
// is typed in full, or it runs at once, with nothing after the cursor (B6,
// B7). The key (compKey) and the hint (compRuns) both ask it.
func (m *Shell) compEnterRuns(s compSet, r compRow) bool {
	return !r.bad && (r.name == s.prefix || r.atOnce && m.pos() == len(m.draft))
}

// compChoose puts name, and one space, in place of the text from the
// trigger at start to the cursor; the cursor goes after the space, the
// text after it stays (B5; c2, B6). It is a step of its own (M4.1d1, B3).
// It reports whether it did: a choice that would pass the draft's
// limit inserts nothing.
func (m *Shell) compChoose(start int, name string) bool {
	p := m.pos()
	add := []rune(name + " ")
	if len(m.draft)-(p-start)+len(add) > maxDraft {
		return false
	}
	m.change(undoOwn, start, p, add)
	m.wrote = true
	m.setPos(start + len(add))
	return true
}

// compLayout is where the popup goes on a w × h screen: the box with its
// borders, its left cell and the rule it stands on, the rows it lists
// and the first of them; ok is false when it has no room. open is the
// short form: the bottom border, on row bottom, is not drawn.
type compLayout struct {
	box             // x, bw: the box with its borders (y, bh: list and the two edges)
	bottom      int // the rule it stands on; with open, the row under it
	list, first int
	colW        int
	open        bool
}

// compBox places the popup (B12): its bottom edge on the rule above the
// input, its left edge at the column col of the `/`, moved left to fit
// and never over the sidebar; at most 60 columns, narrower when its rows
// are, the whole width under 60 columns; at most 8 rows, fewer where the
// pane is shorter, scrolled to keep the ▶ in view. rule is the rule's
// row among the w × h lines. colMax caps the name column: compColMax
// for rows with help text, more for `:` rows, which have none, so that
// a long name takes the box's width and is cut only at its edge (c3,
// B4; found by the code review).
func compBox(rows []compRow, sel, col, w, side, rule, colMax int) (g compLayout, ok bool) {
	return compBoxAt(rows, sel, col, w, side, rule, b2i(side == 0), colMax)
}

// compBoxAt is compBox with head, the rows the room header takes above
// the pane (compHead): none in the compact layout.
func compBoxAt(rows []compRow, sel, col, w, side, rule, head, colMax int) (g compLayout, ok bool) {
	minX := 0
	avail := rule - head
	if side > 0 {
		minX = side + 2 // the pane's first cell
	}
	// The bottom border sits on the rule, so only the top one takes a row.
	g.list = min(compRowsMax, len(rows), avail-1)
	if g.list < 1 || len(rows) == 0 {
		return g, false
	}
	descW := 0
	for _, r := range rows {
		g.colW = min(max(g.colW, r.labelWidth()), colMax)
		descW = max(descW, sanitize.Line(r.desc).Width())
	}
	natural := max(24, 2+g.colW+2+descW+1) + 2
	g.bw = compBoxWidth(w, side)
	if w >= narrowWidth {
		g.bw = min(natural, g.bw)
	}
	if colMax > compColMax {
		g.colW = min(g.colW, max(g.bw-4, 1)) // cut at the box's edge: borders and ▶
	}
	g.x = max(minX, min(col, w-g.bw))
	g.bottom = rule
	g.y, g.bh = rule-g.list-1, g.list+2
	g.first = max(0, min(sel, len(rows)-1)-g.list+1)
	return g, true
}

// compBoxWidth is the widest the box may be on a w-wide screen with a
// sidebar of side cells (0: none): at most compBoxMax, never over the
// sidebar, the whole width under narrowWidth (B12). compBox takes it, or
// less where its rows are narrower.
func compBoxWidth(w, side int) int {
	if w < narrowWidth {
		return w
	}
	minX := 0
	if side > 0 {
		minX = side + 2 // the pane's first cell
	}
	return min(compBoxMax, w-minX)
}

// overlayComplete draws the popup over the shell's lines.
func (m *Shell) overlayComplete(out []line, w, h int) {
	set := m.compSet()
	rows := set.rows
	g, title, ok := m.compPlace(set, w, len(out))
	if !ok {
		return
	}
	sel := m.compSel(len(rows))
	if g.open {
		out = out[:g.bottom] // the bottom border has no row
	}
	lines := g.list // the lines of rows, then the `asking` row
	// With room for one line only, a row goes before the `asking` row
	// (found by the second code review: no row, and a ` 2–1 of N` edge).
	asking := set.asking && (len(rows) == 0 || g.list > 1)
	if asking {
		lines--
		// The window of rows keeps the ▶ in view above the asking row.
		g.first = max(0, min(sel, len(rows)-1)-lines+1)
	}
	g.first = max(0, min(g.first, len(rows)-lines))
	inner := g.bw - 2
	body := make([]line, 0, g.list)
	for i := range lines {
		j := g.first + i
		body = append(body, m.compRowLine(set, j, j == sel, g.colW, inner))
	}
	if asking {
		// B4: dim, never chosen, not counted in the edge. The server's
		// name as the status bar shows it, cut to the box.
		var say sanitize.Safe
		if set.kind == kindPath {
			// M4.2a5, B11: the folder named as on the edge.
			const lead = "  reading "
			ell := m.glyphs().ell
			name := cutStart(m.pathc.name, inner-len(lead)-sanitize.StringWidth(ell), ell)
			say = sanitize.Line(lead + name.String() + ell)
		} else {
			say = sanitize.Line("  asking " + m.servers[m.currentIndex()].name().String() + m.glyphs().ell)
		}
		body = append(body, line{sp(sanitize.Fit(say, inner), stFaint)})
	}
	f := boxFrame{st: stFaint, title: title, right: " Esc close ", footer: m.compMore(set, g.first, lines)}
	if g.open {
		f.right = m.compOpenRight(set, g.first, g.bw, title)
	}
	if set.kind == kindPath {
		// M4.2a5, B8: a folder too long for the edge is cut at its start.
		cells := g.bw - 4 - sanitize.StringWidth(f.right) - 2
		f.title = " " + cutStart(m.pathc.name, cells, m.glyphs().ell).String() + " "
		if cells < 1 {
			f.title = ""
		}
	}
	m.drawBox(out, w, g.box, f, body)
}

// compOpenRight is the top edge's right end in the popup's short form, bw
// wide: the position the bottom edge would hold, then `Esc close`, which
// gives way where both do not fit beside the title. With one row in all,
// only `Esc close`, but where compPartly.
func (m *Shell) compOpenRight(set compSet, first, bw int, title string) string {
	if len(set.rows) <= 1 && !compPartly(set) {
		return " Esc close "
	}
	pos := " " + strconv.Itoa(first+1) + " of " + compTotal(set)
	right := pos + m.glyphs().sep + "Esc close "
	if sanitize.Line(title).Width()+sanitize.Line(right).Width() > bw-4 {
		return pos + " "
	}
	return right
}

// compTotal is how many rows the set has, as the popup's edge says it.
func compTotal(set compSet) string {
	if set.more {
		return strconv.Itoa(len(set.rows)) + "+" // 200 rows kept, more matched (c2, B4)
	}
	return strconv.Itoa(len(set.rows))
}

// compPlace is the popup's layout for the set on a w-wide screen of n
// lines: the box (compBoxAt) with the column of the `/`, `#`, `@` or `:`
// it starts at, the name column's cap and the title, per kind.
func (m *Shell) compPlace(set compSet, w, n int) (g compLayout, title string, ok bool) {
	rows := set.rows
	rule := n - 2 - m.inputHeight() - m.replyBarHeight() - m.attachHeight() // compRule, for the lines given
	pw := sanitize.Line(m.glyphs().prompt).Width()
	col, title := pw, " commands "
	if set.kind == kindPath {
		// M4.2a5, B8: at the column where the completed name starts, under
		// the folder's name.
		_, _, cc := inputLayout(m.draft, set.start, w-pw)
		col, title = pw+cc, " "+sanitize.Line(m.pathc.name).String()+" "
	}
	if wordKind(set.kind) {
		// The box's left edge is at the screen column of the `#`, `@` or `:`
		// (c2, B8; c3, B8; M3.3a2, B13).
		_, _, cc := inputLayout(m.draft, set.start, w-pw)
		col, title = pw+cc, " rooms "
		switch set.kind {
		case kindEmoji:
			title = " emoji "
		case kindPerson:
			title = " people "
		}
	}
	lay := rows
	defer func() {
		if ok && set.kind == kindPath {
			g = m.widenPath(set, g, col, w, title)
		}
	}()
	if set.asking {
		// The `asking` row is the last line of the box, under the rows (c4,
		// B4): the box is laid out with one more row, of no width.
		lay = append(slices.Clone(rows), compRow{})
	}
	if m.compOpenForm(rule) {
		// Laid out with the bottom border one row lower, which is not
		// drawn.
		g, ok = compBoxAt(lay, m.comp.sel, col, w, sidebarWidth(w), rule+1, m.compHead(), compNameMax(set, w))
		g.open = true
		return g, title, ok
	}
	g, ok = compBoxAt(lay, m.comp.sel, col, w, sidebarWidth(w), rule, m.compHead(), compNameMax(set, w))
	return g, title, ok
}

// widenPath makes the box of a path's list wide enough for its folder's
// name in the top edge and in the `reading` row, as far as a box may be
// (M4.2a5, B8).
func (m *Shell) widenPath(set compSet, g compLayout, col, w int, title string) compLayout {
	want := sanitize.StringWidth(title) + sanitize.StringWidth(" Esc close ") + 4
	if set.asking {
		want = max(want, sanitize.StringWidth("  reading "+title+m.glyphs().ell)+2)
	}
	side := sidebarWidth(w)
	minX := 0
	if side > 0 {
		minX = side + 2
	}
	g.bw = max(g.bw, min(want, compBoxWidth(w, side)))
	g.x = max(minX, min(col, w-g.bw))
	return g
}

// compNameMax caps the name column of the set's popup on a w-wide screen.
func compNameMax(set compSet, w int) int {
	switch set.kind {
	case kindEmoji, kindPath:
		return compBoxMax - compRowPad // no help text (c3, B4; M4.2a5, B8)
	case kindPerson:
		// M3.3a2, B8: a narrow box keeps `looks like @<other>` whole: the
		// ID column gives way to the widest shown, down to compIDMin cells.
		// The row's meta says it is a look-alike, never its text, which a
		// name could imitate.
		need := 0
		for _, mt := range set.meta {
			if mt.alike != "" {
				need = max(need, sanitize.Line(lookLike+mt.alike).Width())
			}
		}
		if need > 0 {
			return min(compColMax, max(compBoxWidth(w, sidebarWidth(w))-compRowPad-need, compIDMin))
		}
	}
	return compColMax
}

// compRowLine is row j of the set's list, inner cells wide: the ▶ when it
// is the chosen one, the name, its hint, and the description after the
// name column colW.
func (m *Shell) compRowLine(set compSet, j int, chosen bool, colW, inner int) line {
	plain, name, mark := stPlain, stBold, "  "
	if chosen {
		plain, name, mark = stChosen, stChosen, m.glyphs().sel
	}
	r := set.rows[j]
	nm := sanitize.Line(r.shown())
	var hint sanitize.Safe
	if r.hint != "" {
		hint = sanitize.Line(r.hint)
	}
	if set.kind == kindPath {
		nm = cutNameMiddle(nm, colW, m.glyphs().ell) // M4.2a5, B8
	} else if r.labelWidth() > colW {
		// A server command's hint gives way first (c4, B2); the name
		// is cut at the column's edge. Fit pads, so only a cut.
		if rest := colW - nm.Width() - 1; hint.Width() > 0 && rest > 0 {
			hint = sanitize.Fit(hint, rest)
		} else {
			hint = sanitize.Safe{}
			nm = sanitize.Fit(nm, min(colW, nm.Width()))
		}
	}
	if (set.kind == kindRoom || set.kind == kindPerson) && set.meta[j].bad != compOK && !chosen || r.bad && !chosen {
		name = stFaint // an ID or name that is not inserted (B5)
	}
	l := line{glyph(mark, plain), sp(nm, name)}
	used := nm.Width()
	if hint.Width() > 0 {
		hs := stFaint
		if chosen {
			hs = stChosen
		}
		l = append(l, glyph(" ", plain), sp(hint, hs))
		used += 1 + hint.Width()
	}
	if pad := colW - used; pad > 0 {
		l = append(l, glyph(strings.Repeat(" ", pad), plain))
	}
	desc := stFaint
	if chosen {
		desc = stChosen
	}
	l = append(l, glyph("  ", plain), sp(sanitize.Line(r.desc), desc)).fit(inner)
	if chosen {
		l[len(l)-1].st = restyle(l[len(l)-1].st)
	}
	return l
}

// compPartly reports a path's list that may lack names: its count is on the
// edge, with the `+`, also where all its rows fit (M4.2a5, B13).
func compPartly(set compSet) bool {
	return set.kind == kindPath && set.more && len(set.rows) > 0
}

// compMore is the popup's bottom edge text: the window of the list shown
// out of all its rows, empty when they all fit, but where compPartly.
func (m *Shell) compMore(set compSet, first, lines int) string {
	if len(set.rows) <= lines && !compPartly(set) {
		return ""
	}
	dash := "–"
	if m.opts.ASCII {
		dash = "-"
	}
	return " " + strconv.Itoa(first+1) + dash + strconv.Itoa(min(first+lines, len(set.rows))) + " of " + compTotal(set) + " "
}
