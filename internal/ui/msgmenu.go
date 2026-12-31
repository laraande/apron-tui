package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The message menu (docs/DESIGN.md §8.6; slice M4.1e2, brief
// docs/briefs/M4.1e2.md): Enter on a selected message or notice, or a tap
// on it once it is selected, opens a box at the message with what can be
// done with it. Its rows come from offers() (offers.go), and choosing one
// does what the row's key does.

// msgMenu is the open menu: of one row, in one room, for one account
// (B4).
type msgMenu struct {
	ref  roomRef
	key  itemKey
	you  writer
	rows []msgRow
	sel  int
	// kind is the row's (rowKind): another kind under the same key closes
	// the menu (M4.1e4, B12).
	kind int
	// signedOut: the server was already signed out when the menu opened.
	signedOut bool
	// held is the Enter that opened the menu, until another key or the
	// wheel (M4.1e4, B6); zero for a tap.
	held time.Time
}

// msgRow is a row of the menu: the action it takes, its words, which for
// three rows follow what their key would do now (B8), and its letter, ""
// for none.
type msgRow struct {
	act    action
	words  string
	letter string
	// other: it sends as another account (M4.1e4, B6). reread: it reads a
	// room open to read again. text: actView's row that reads as plain
	// text and fetches nothing (M4.1e3, B3, B4).
	other, reread, text bool
}

// msgMenuWidth is the box's width, with its borders, where the pane has
// room for it (B12).
const msgMenuWidth = 44

// menuOpen reports a menu open: a mute, pause or status menu, or a
// message's.
func (m *Shell) menuOpen() bool { return m.menu != nil || m.msgMenu != nil }

// openMsgMenu opens the menu on the selected item; byEnter: by Enter, not
// by a tap. Not on a screen too small to draw (B1).
func (m *Shell) openMsgMenu(byEnter bool) {
	it := m.selItem()
	if m.width < minWidth || m.height < minHeight || it == nil {
		return
	}
	m.msgMenu = &msgMenu{ref: m.cur, key: it.key, you: m.writerIn(m.cur), rows: m.msgRows(),
		kind: rowKind(it), signedOut: m.servers[m.cur.srv].signedOut}
	if byEnter {
		m.msgMenu.held = m.clock()
	}
	// B2: the message and the room are your choice now. An upload's row is no
	// message: what is unread still takes the selection, and closes its menu
	// (M4.2a7, B8).
	if !it.uploadGoes() {
		m.pv.moved, m.pv.late = true, false
	}
	m.moved = true
}

// msgRows are the menu's rows on the selected item, in B5's order: what it
// offers, but for what can never be done to it (B7). `v` shows the picture
// or the text; where it shows the picture the text has a row of its own,
// without a letter (M4.1e3, B3).
func (m *Shell) msgRows() []msgRow {
	if it := m.selItem(); it != nil && !it.viewable() {
		return m.rowRows(it)
	}
	offered := map[action]offer{}
	for _, o := range m.offers() {
		offered[o.act] = o
	}
	ell := m.glyphs().ell
	picture := m.opensPicture()
	var rows []msgRow
	add := func(a action, words, letter string) {
		o, ok := offered[a]
		if !ok || o.gone() != nil {
			return
		}
		rows = append(rows, msgRow{act: a, words: words, letter: letter, reread: a == actRetry})
	}
	if w := m.foldWords(); w != "" {
		add(actLoad, w, "")
	}
	if picture {
		add(actView, "View picture", "v")
	}
	preview := m.previewWords()
	if preview == "" {
		preview = "Show picture in the room"
	}
	add(actPreview, preview, "p")
	add(actLinks, "Open link", "o")
	add(actReply, "Reply", "r")
	add(actReact, "React"+ell, "+")
	add(actThreadFrom, "Start a thread", "t")
	add(actCopy, "Copy text", "c")
	add(actEditPost, "Edit", "e")
	add(actDelete, "Delete", "d")
	letter := "v"
	if picture {
		letter = ""
	}
	if o, ok := offered[actView]; ok && o.gone() == nil {
		rows = append(rows, msgRow{act: actView, words: "Read as plain text", letter: letter, text: true})
	}
	add(actCopyLink, "Copy link to message", "")
	add(actMove, "Move to another room"+ell, "")
	if m.reading() {
		add(actRetry, "Read the room again", "")
	}
	return rows
}

// foldWords is the fold row's words, "" where the selected item does not
// fold.
func (m *Shell) foldWords() string {
	switch m.foldHint() {
	case "Enter unfold":
		return "Unfold"
	case "Enter fold":
		return "Fold"
	}
	return ""
}

// previewWords is what p would do now on the selected item, "" where it
// has no hint.
func (m *Shell) previewWords() string {
	switch m.previewStatus() {
	case "p preview":
		return "Show picture in the room"
	case "p close":
		return "Close picture in the room"
	case "p try again":
		return "Try the picture again"
	}
	return ""
}

// checkMsgMenu runs after the pane settled. It closes the menu, saying
// nothing, when the selection is no longer on its message, another room is
// in view, or you are not who opened it (B4); else it brings the words of
// the rows that follow their key up to date (B8). `View picture` and
// `Read as plain text` keep theirs (M4.1e3, B4).
func (m *Shell) checkMsgMenu() {
	mn := m.msgMenu
	if mn == nil {
		return
	}
	i := mn.ref.srv
	it := m.selItem()
	if m.cur != mn.ref || it == nil || it.key != mn.key || rowKind(it) != mn.kind || i < 0 || i >= len(m.servers) ||
		m.servers[i].signedOut && !mn.signedOut || !m.sameWriter(mn.ref, mn.you) {
		m.msgMenu = nil
		// The keys and taps meant for it do nothing for a while (B4); n and
		// d wait as after a question that closed.
		m.menuGone = m.clock()
		m.closedAt = m.menuGone
		return
	}
	if w, n := m.paneSize(); w <= 0 || n <= 0 {
		return
	}
	for k := range mn.rows {
		r := &mn.rows[k]
		words := ""
		switch r.act {
		case actRetry:
			if o := m.selOut(); o != nil && !r.reread && m.retryRowShown(o) {
				words, r.other = m.retryWords(o)
			} else if it.lost != nil && !r.reread {
				words, r.other = m.tryWords(it.lost)
			}
		case actLoad:
			words = m.foldWords()
		case actPreview:
			words = m.previewWords()
		}
		if words != "" {
			r.words = words
		}
	}
}

// menuJustGone reports that the menu closed by itself just now, and that
// MESSAGES is still on top: the keys meant for it (meantForMenu) and a tap on
// the messages do nothing (B4).
func (m *Shell) menuJustGone() bool {
	return m.inMessages() && !m.welcome && m.within(m.menuGone, settleTime)
}

// meantForMenu reports a key that the menu takes: a letter, a digit, `+`,
// Enter, Esc and the keys that move (B4).
func meantForMenu(k string) bool {
	switch k {
	case "enter", "ctrl+j", "esc", "up", "down", "ctrl+p", "ctrl+n", "+":
		return true
	}
	r, size := utf8.DecodeRuneInString(k)
	return size == len(k) && (unicode.IsLetter(r) || unicode.IsDigit(r))
}

// msgMenuKey handles a key while the menu is open (B3, B9).
func (m *Shell) msgMenuKey(k string) tea.Cmd {
	mn := m.msgMenu
	if k != "enter" && !m.isReturn(k) {
		mn.held = time.Time{} // M4.1e4, B6: also a key handled just below
	}
	switch {
	case lookupAnywhere(k) == actSwitcher:
		m.msgMenu = nil
		c, _ := m.do(actSwitcher, k, tea.KeyPressMsg{})
		return c
	case k == "ctrl+c":
		c, _ := m.do(actQuit, k, tea.KeyPressMsg{})
		return c
	case k == "ctrl+l", k == "ctrl+t":
		c, _ := m.do(lookupAnywhere(k), k, tea.KeyPressMsg{})
		return c
	case m.isReturn(k):
		k = "enter" // also where Return sends \n
	}
	if utf8.RuneCountInString(k) == 1 {
		k = strings.ToLower(k) // a phone capitalizes by itself
	}
	switch k {
	case "esc", "q":
		m.msgMenu = nil
	case "down", "j", "ctrl+n":
		mn.sel = min(mn.sel+1, len(mn.rows)-1)
	case "up", "k", "ctrl+p":
		mn.sel = max(mn.sel-1, 0)
	case "enter":
		// M4.1e4, B6: a held Enter never sends as another account or
		// marks read.
		if r := mn.rows[mn.sel]; (r.other || r.act == actMarkRead) && !mn.held.IsZero() && m.within(mn.held, enterAgain) {
			mn.held = m.clock()
			return nil
		}
		m.menuEnter = m.clock() // B10
		return m.chooseMsg(mn.sel)
	default:
		if k == "y" {
			k = "c"
		}
		var n int
		if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
			n = int(k[0] - '1')
		} else {
			n = slices.IndexFunc(mn.rows, func(r msgRow) bool { return r.letter != "" && r.letter == k })
		}
		if n >= 0 && n < len(mn.rows) {
			return m.chooseMsg(n)
		}
	}
	return nil
}

// chooseMsg closes the menu and does what row n's key does, checked now
// (B6).
func (m *Shell) chooseMsg(n int) tea.Cmd {
	row := m.msgMenu.rows[n]
	m.msgMenu = nil
	m.notice = nil // as at a key
	reply, edit, draft := m.reply, m.edit, string(m.draft)
	var cmd tea.Cmd
	it := m.selItem()
	switch {
	case it != nil && !it.viewable():
		cmd = m.chooseRow(row, it)
	case row.act == actLoad:
		if !m.toggleFold() {
			cmd = m.say("this message no longer folds", stWarn)
		}
	case row.reread && !m.reading():
		cmd = m.say("only in a room not joined", stWarn)
	case row.text:
		cmd = m.openView(false, true)
	case row.act == actView:
		cmd = m.viewChosen()
	default:
		cmd, _ = m.do(row.act, row.letter, tea.KeyPressMsg{})
	}
	if m.reply != reply || m.edit != edit || row.act == actEditPost && string(m.draft) != draft {
		// B17: a reply, an edit or a thread's title began, so the view stays
		// with it. A refused one began nothing: the wait goes on.
		m.userMoved()
	}
	return cmd
}

// viewChosen is the menu's `View picture` (M4.1e3, B4): where `v` would now
// open the text it opens nothing and says why, but for a screen too small to
// show the room, where it says nothing.
func (m *Shell) viewChosen() tea.Cmd {
	w, n := m.paneSize()
	switch {
	case w <= 0 || n <= 0:
		return nil
	case !m.canShow():
		return m.say("no preview: this terminal can't show one", stWarn)
	case !m.opensPicture():
		return m.say("no preview in this message", stWarn)
	}
	return m.openView(false, false)
}

// msgMenuPlace is where the menu's box goes on a w × h screen (B13): the
// box, the first row it shows and how many. Its bottom border is off the
// box's lines where the screen has no row for it.
func (m *Shell) msgMenuPlace(w, h int) (b box, top, k int) {
	mn := m.msgMenu
	pw, n := m.paneSize()
	px, py := 0, 0
	if side := sidebarWidth(w); side > 0 {
		px = side + 2
	} else if !m.compact() {
		py = 1 // under the room header
	}
	b = box{x: px + 2, bw: max(min(msgMenuWidth, pw-4), 0)}
	rows := len(mn.rows)
	avail := max(h-1, 0) // above the status bar
	k = rows
	bh := rows + 2
	switch {
	case bh <= n:
		b.y = py + m.msgMenuBelow(pw, n, bh)
	case bh <= avail:
		b.y = avail - bh
	case rows+1 <= avail:
		b.y = avail - rows - 1
	default:
		k = max(avail-1, 0)
		b.y = 0
		top = max(mn.sel-k+1, 0)
	}
	b.bh = k + 2
	return b, top, k
}

// msgMenuBelow is the pane row where a box bh rows high goes in a pane of
// pw × n cells: under the message's last row in view, else above its
// first, else at the pane's bottom.
func (m *Shell) msgMenuBelow(pw, n, bh int) int {
	c, top, pad, newer := m.paneWindow(pw, n)
	items := m.items()
	k := index(items, m.msgMenu.key)
	if len(c.first) != len(items) || c.first[k] < 0 {
		return n - bh
	}
	end := n
	if newer > 0 {
		end--
	}
	first := max(c.first[k]-top+pad, 0)
	last := min(c.last[k]-top+pad, end-1)
	switch {
	case last >= 0 && last+1+bh <= n:
		return last + 1
	case first < n && first-bh >= 0:
		return first - bh
	}
	return n - bh
}

// msgMenuTitle names what the menu is of, in at most room cells: the name
// gives way before `'s message`, and before the ID that tells its account
// from another of that name, as in the pane's header (N86). `'s message` is
// left out where the ID would be cut to make room for it, and only where the
// ID has no room at all is the name there alone.
func (m *Shell) msgMenuTitle(room int) sanitize.Safe {
	ell := m.glyphs().ell
	it := m.selItem()
	switch {
	case it == nil:
		return sanitize.Safe{}
	case !it.viewable():
		return cutCells(sanitize.Line(m.rowTitle(it)), room, ell)
	case it.notice:
		return cutCells(sanitize.Line("notice"), room, ell)
	case it.userID != "" && it.userID == m.youIn(m.cur):
		return cutCells(sanitize.Line("your message"), room, ell)
	}
	p := m.panes[m.cur]
	if p == nil {
		return sanitize.Safe{}
	}
	const of = "'s message"
	who := p.shown(it.m.From)
	if name, id, add := shownAuthor(who, p.twin(who)); add {
		// authorIn may be wider than asked: it keeps some of both.
		whole := " (@" + sanitize.IdentCells(id, authorIDCells).String() + ")"
		if s := p.authorIn(it.m.From, room-len(of), 0, ell); s.Width() <= room-len(of) && strings.HasSuffix(s.String(), whole) {
			return sanitize.Line(s.String() + of)
		}
		if s := p.authorIn(it.m.From, room, 0, ell); s.Width() <= room {
			return s
		}
		return cutCells(name, room, ell)
	}
	name := p.author(it.m.From)
	if room <= len(of) {
		return cutCells(sanitize.Line(name.String()+of), room, ell)
	}
	return sanitize.Line(cutCells(name, room-len(of), ell).String() + of)
}

// overlayMsgMenu draws the menu over the screen (B12, B13).
func (m *Shell) overlayMsgMenu(out []line, w, h int) {
	mn := m.msgMenu
	g := m.glyphs()
	b, top, k := m.msgMenuPlace(w, h)
	inner := b.bw - 2
	if inner < 1 {
		return
	}
	f := boxFrame{st: stPlain}
	if k < len(mn.rows) {
		dash := "–"
		if m.opts.ASCII {
			dash = "-"
		}
		f.right = " " + strconv.Itoa(top+1) + dash + strconv.Itoa(top+k) + " of " + strconv.Itoa(len(mn.rows)) + " "
	}
	f.title = " " + m.msgMenuTitle(max(b.bw-6-sanitize.StringWidth(f.right), 0)).String() + " "
	for _, s := range []string{" Enter or its letter" + g.sep + "Esc ", " Enter" + g.sep + "Esc "} {
		if sanitize.StringWidth(s) <= b.bw-3 {
			f.footer = s
			break
		}
	}
	var rows []line
	for i := top; i < top+k && i < len(mn.rows); i++ {
		rows = append(rows, m.msgMenuLine(mn.rows[i], i == mn.sel, inner))
	}
	m.drawBox(out[:min(max(h-1, 0), len(out))], w, b, f, rows)
}

// msgMenuLine is row r, inner cells wide: the mark on the choice, the
// words, and the letter, dim, at the right. The words are cut, never the
// letter.
func (m *Shell) msgMenuLine(r msgRow, chosen bool, inner int) line {
	g := m.glyphs()
	st, letterSt, mark := stPlain, stFaint, "   "
	if chosen {
		st, letterSt, mark = stChosen, stChosen, " "+g.sel
	}
	tail := 1 // the space at the end
	if r.letter != "" {
		tail += len(r.letter) + 1
	}
	words := cutCells(sanitize.Line(r.words), max(inner-3-tail, 0), g.ell)
	l := line{glyph(mark, st), sp(words, st)}
	l = append(l, glyph(strings.Repeat(" ", max(inner-l.width()-tail, 0)), st))
	if r.letter != "" {
		l = append(l, glyph(" ", st), glyph(r.letter, letterSt))
	}
	return append(l, glyph(" ", st)).fit(inner)
}

// msgMenuTarget is what cell x, y holds with the menu open (B11): a row,
// the box's border, or what is outside the box.
func (m *Shell) msgMenuTarget(x, y int) tapTarget {
	b, top, k := m.msgMenuPlace(m.width, m.height)
	t := tapTarget{region: "menuout", menu: m.msgMenu}
	avail := m.height - 1
	switch {
	case x < b.x || x >= b.x+b.bw || y < b.y || y >= b.y+b.bh || y >= avail:
	case x == b.x || x == b.x+b.bw-1 || y == b.y || y > b.y+k:
		t.region = "menuborder"
	default:
		i := top + y - b.y - 1
		if i >= len(m.msgMenu.rows) {
			t.region = "menuborder"
			break
		}
		t.region, t.row, t.act = "menurow", i, m.msgMenu.rows[i].act
		// Its words too: a row whose words changed under the finger is
		// another thing.
		t.hint = m.msgMenu.rows[i].words
	}
	return t
}

// tapMenu is a tap while the menu is open (B11): a row chooses it, the
// border does nothing, and outside the box closes it.
func (m *Shell) tapMenu(t tapTarget) tea.Cmd {
	if t.menu != m.msgMenu || m.msgMenu == nil {
		return nil
	}
	switch t.region {
	case "menurow":
		return m.chooseMsg(t.row)
	case "menuout":
		m.msgMenu = nil
	}
	return nil
}
