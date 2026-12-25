package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The links view (docs/DESIGN.md §8.6 "The `o` view", §9.3; slice M3.10a2,
// brief docs/briefs/M3.10a2.md): `o` in selection mode lists the selected
// message's links, each under a line with its host, its address whole from
// column 0 with nothing of ours before or between its characters. It is the
// VIEW mode of `v`, with m.links set. The list is the one taken when the
// view opened (B9): it waits for nothing and asks the server nothing.
// What an Apron link does is apronlink.go's. A `#room_id` drawn as a room
// is listed with the Apron link to it as its address, and does what that
// does (slice M3.10d, brief docs/briefs/M3.10d.md, B8 to B13).

// linksState is the open links view.
type linksState struct {
	list []linkItem
	sel  int
	// srv is the server of the message, taken when the view opened: what
	// an Apron link without `server` means (slice M3.10a3, B5).
	srv int
	top int // the first row on the screen
	// rows are the view laid out for a screen width x h; starts and ends
	// are each link's rows in them, the blank row between two left out.
	rows         []linkRow
	starts, ends []int
	w, h         int
	// The latest Enter: on which link, when, and the note it left (B11).
	entered   bool
	enterSel  int
	enteredAt time.Time
	said      *barNotice
	// run is the number of the run of $BROWSER the latest Enter started, 0
	// for none, and after a y (browser.go).
	run int
}

// linkItem is one link, its address as drawn and copied (addressOf) and, for
// a shared file's, its name (B5, B6).
type linkItem struct {
	link    sanitize.Link
	address sanitize.Safe
	name    sanitize.Safe
	// apron, for an Apron link that is read (M3.10a3, B4), is its keys,
	// and lead and more where it led when the view opened (B8; M3.10g, B9).
	apron *apronKeys
	lead  sanitize.Safe
	more  leadMore
	// token is `#<room_id>` for a `#room_id`'s entry, whose apron holds the
	// room and no server; dropped says the address left a query out.
	token   sanitize.Safe
	dropped bool
	// notJoined: the room is one you are not in, when the view opened.
	notJoined bool
	// For a `#room_id`'s entry, when the view opened: title is what the
	// message draws in place of the ID, "" for the ID; other is then the
	// room's title, "" for none (M3.10g, B5, B7).
	title, other sanitize.Safe
}

// linkRow is a row of the view; head marks a row of a link's host line,
// which the selection reverses (B7).
type linkRow struct {
	head bool
	link int
	text line
}

const (
	// enterAgain is how long after an Enter another on the same link does
	// nothing, so that a held Enter opens one page (B11), also where a key
	// first repeats after 500 to 660 ms, as on many Linux desktops.
	enterAgain = time.Second
	// shellChars are the characters a shell acts on (B8, V-S-7).
	shellChars = "$`();&|'\"<>\\!"
	// apronHost is the host of an Apron link's https form (A.4): no
	// address on it is given to a browser, as some carry a token (B12).
	apronHost = "link.apron.chat"
)

// openLinks is `o` on the selected row: the view on a message's or a
// notice's links (B1, B2). On any other row, and with none selected, it
// does nothing.
func (m *Shell) openLinks() tea.Cmd {
	it := m.selItem()
	if it == nil || !it.viewable() {
		return nil
	}
	list := m.linksOf(it)
	if len(list) == 0 {
		return m.say("no links in this message", stWarn)
	}
	m.links = &linksState{list: list, srv: m.cur.srv}
	m.push(modeView)
	return nil
}

// linksOf is the links of item it: the text's, in the order drawn, then
// each shared file's address, once each; a file whose address the text has
// keeps the text's place and gives it its name (B2 to B5).
func (m *Shell) linksOf(it *item) []linkItem {
	rm := m.renderMessage(m.panes[m.cur], it)
	if rm.Deleted {
		return nil
	}
	m.linkSearches++
	var list []linkItem
	at := map[string]int{}
	srv := m.cur.srv
	for _, f := range render.Links(rm) {
		if f.Room != "" {
			item := m.roomItem(srv, f.Room)
			text := item.address.String()
			j, ok := at[text]
			switch {
			case !ok:
				at[text] = len(list)
				list = append(list, item)
			case m.leadsTo(text, roomRef{srv, f.Room}):
				list[j] = item // B9: one entry, at the first one's place
			default:
				list = append(list, item)
			}
			continue
		}
		text := f.Text().String()
		if j, ok := at[text]; ok && list[j].apron != nil && m.leadsTo(text, roomRef{srv, list[j].apron.room}) {
			continue // B9
		}
		at[text] = len(list)
		list = append(list, linkItem{link: f.Link, address: m.addressOf(f.Link)})
	}
	for _, f := range uploads(it.m.Body) {
		// N194: listed as sent, whatever its origin; an address of white
		// space only counts as none, as a pending upload's.
		l := sanitize.URL(f.URL)
		text := l.Text().String()
		if strings.TrimSpace(text) == "" {
			continue
		}
		i, ok := at[text]
		if !ok {
			i, at[text] = len(list), len(list)
			list = append(list, linkItem{link: l, address: m.addressOf(l)})
		} else if sanitize.Supersedes(l, list[i].link) {
			list[i].link = l // as render.Links
		}
		if list[i].name.String() == "" {
			list[i].name = sanitize.Ident(f.Title)
		}
	}
	var names apronNames
	for i := range list {
		if it := &list[i]; it.apron != nil {
			continue // a `#room_id`'s, worked out in roomItem
		}
		if sanitize.HostChanged(list[i].link) {
			continue // not the address as written: an ｌink.apron.chat
		}
		m.apronReads++
		if k, ok := readApron(list[i].address.String()); ok {
			list[i].apron = &k
			list[i].lead, list[i].more, list[i].notJoined = m.apronLead(k, srv, &names)
		}
	}
	return list
}

// roomItem is the entry of a `#room_id` of server srv's message: its
// address is the Apron link `L` writes for the room (M3.10d, B9, B13).
func (m *Shell) roomItem(srv int, id string) linkItem {
	link, dropped := writeApron(m.servers[srv].addr, id, "")
	it := linkItem{link: sanitize.URL(link), address: sanitize.Block(link),
		apron: &apronKeys{room: id}, token: sanitize.Line("#" + id), dropped: dropped,
		notJoined: m.roomOf(roomRef{srv, id}) == nil}
	if it.title, _ = m.shownTitle(srv, id); it.title.String() == "" {
		it.other = m.otherTitle(srv, id)
	}
	return it
}

// leadsTo reports whether address is an Apron link of a message of ref's
// server that leads to room ref (M3.10d, B9).
func (m *Shell) leadsTo(address string, ref roomRef) bool {
	k, ok := readApron(address)
	if !ok || k.message != "" {
		return false
	}
	switch where, to := m.apronWhere(k, ref.srv); where {
	case apronToken, apronNoRoom, apronUnread, apronNotListed:
		return false
	default:
		return to == ref
	}
}

// addressOf is l's address as the view draws and copies it. A web address is
// printable ASCII: Text() itself. In any other, each cluster that the draw
// would replace with a stand-in (line.styled: without mode 2027, one that
// wcAlike rejects) has its non-ASCII bytes percent-encoded, so that what is
// drawn is what is copied (B16, S-M4); an ASCII character in it, such as the
// # of a keycap, stays, as encoding it would make another address.
func (m *Shell) addressOf(l sanitize.Link) sanitize.Safe {
	t := l.Text()
	if m.grapheme || sanitize.StandIns(t, wcAlike) == t {
		return t
	}
	var b strings.Builder
	sanitize.Clusters(t.String(), func(c string, _ int) bool {
		if wcAlike(c) {
			b.WriteString(c)
			return true
		}
		for i := range len(c) {
			if c[i] < utf8.RuneSelf {
				b.WriteByte(c[i])
			} else {
				fmt.Fprintf(&b, "%%%02X", c[i])
			}
		}
		return true
	})
	// Block neither cuts nor finds anything to change in Line's text
	// (TestLinksEncodedProperty); URL could take it for a web address.
	return sanitize.Block(b.String())
}

// upload is what the view reads of an `upload` embed (§4.8.4).
type upload struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// uploads are a body's shared files that have an address; a pending upload
// has none yet (B5).
func uploads(b *proto.Body) []upload {
	if b == nil {
		return nil
	}
	embeds, _ := b.Embeds.Get()
	var out []upload
	for _, raw := range embeds {
		var u upload
		_ = proto.Unmarshal(raw, &u) // best effort, as embedLabels
		if u.Kind == "upload" && u.URL != "" {
			out = append(out, u)
		}
	}
	return out
}

// apronLink reports any address on the Apron links' host (B12). N193: any
// http or https one counts, whatever its case, port or path. Whether it is
// a link that is read is linkItem.apron's.
func apronLink(l sanitize.Link) bool {
	host := l.Host().String()
	if i := strings.LastIndexByte(host, ':'); i >= 0 && !strings.HasSuffix(host, "]") {
		host = host[:i]
	}
	return strings.TrimSuffix(host, ".") == apronHost
}

// mayOpen reports whether l is one for a browser: a web address that is not
// on the Apron links' host (B8, B11, B12).
func mayOpen(l sanitize.Link) bool { return l.CanOpen() && !apronLink(l) }

// opensHere reports whether Enter starts a browser on l: $BROWSER is set
// and supported, or there is a browser on this machine, and l may be opened
// (B11; slice M3.10c, B1, B3, B10).
func (m *Shell) opensHere(l sanitize.Link) bool {
	if b := m.opts.EnvBrowser; b != nil {
		return !b.Unsupported && mayOpen(l)
	}
	return m.opts.Browser != nil && mayOpen(l)
}

// enterDoes is what Enter does on the selected link: the bar's hint and the
// line above it both say it (docs/briefs/fix-links-enter-clue.md).
type enterDoes int

const (
	enterCopies  enterDoes = iota
	enterOpens             // starts a browser
	enterGoes              // to a room you are in
	enterRereads           // the room open to read, in view
	enterReads             // opens the room to read, or asks about it
)

// linkEnter is what Enter does on the selected link now.
func (m *Shell) linkEnter() enterDoes {
	it := m.links.list[m.links.sel]
	if it.apron != nil {
		where, _ := m.apronWhere(*it.apron, m.links.srv)
		switch {
		case m.asked1():
			return enterReads // M3.10j2, B1: also while the rooms load again
		case where == apronGo:
			return enterGoes
		case where == apronAgain:
			return enterRereads // M3.10j1, B10
		case where == apronRead, where == apronAsk:
			return enterReads // M3.10j1, B1; M3.10j2, B1
		}
	}
	if m.opensHere(it.link) {
		return enterOpens
	}
	return enterCopies
}

// linkHints is the view's key hint, longest first (B14).
func (m *Shell) linkHints(g glyphs) []string {
	full := "Enter copy" + g.sep + "q close"
	does := ""
	switch m.linkEnter() {
	case enterGoes:
		does = "go"
	case enterReads, enterRereads:
		does = "read"
	case enterOpens:
		does = "open"
	}
	if does != "" {
		full = "Enter " + does + g.sep + "y copy" + g.sep + "q close"
	}
	return []string{full, "q close"}
}

// linkClue is the line above the status bar: what Enter does on the
// selected link (fix-links-enter-clue, F2). It starts one cell in, as the
// bar does, so that no terminal reads it as the end of an address above it.
// It is blank while the bar asks a question, which Enter then answers.
func (m *Shell) linkClue() line {
	if m.asking() {
		return nil
	}
	text := " Enter copies it"
	switch m.linkEnter() {
	case enterGoes, enterRereads:
		text = " Enter goes to the room"
	case enterReads:
		text = " Enter opens it to read"
	case enterOpens:
		text = " Enter opens it in a browser"
	}
	return line{glyph(text, stFaint)}
}

// linkPage is the rows of the list: every row above the line that says what
// Enter does, which is above the status bar.
func (m *Shell) linkPage() int { return max(m.height-2, 1) }

// syncLinks lays the view out for the screen's width, once per width, and
// after a resize brings the selected link back into view (B10).
func (m *Shell) syncLinks() {
	s := m.links
	if s.w == m.width && s.h == m.height {
		return
	}
	if s.w != m.width {
		m.layoutLinks(m.width)
	}
	s.w, s.h = m.width, m.height
	s.reveal(m.linkPage())
}

// layoutLinks sets the view's rows for width w (B6, B8).
func (m *Shell) layoutLinks(w int) {
	m.linkLayouts++
	s, g := m.links, m.glyphs()
	s.rows, s.starts, s.ends = s.rows[:0], s.starts[:0], s.ends[:0]
	for i, it := range s.list {
		if i > 0 {
			s.rows = append(s.rows, linkRow{link: -1})
		}
		s.starts = append(s.starts, len(s.rows))
		for _, l := range hostRows(it, w, g) {
			s.rows = append(s.rows, linkRow{head: true, link: i, text: l})
		}
		for _, piece := range pieces(it.address, w) {
			s.rows = append(s.rows, linkRow{link: i, text: line{sp(piece, stPlain)}})
		}
		if strings.ContainsAny(it.address.String(), shellChars) {
			warn := "contains shell characters: don't paste it into a shell"
			if mayOpen(it.link) {
				warn = "contains shell characters: paste it into a browser, not a shell"
			}
			for _, l := range wrapWords(warn, w) {
				s.rows = append(s.rows, linkRow{link: i, text: line{glyph(l, stFaint)}})
			}
		}
		s.ends = append(s.ends, len(s.rows))
	}
}

// hostRows is the host line of a link in rows of at most w cells: the host
// is wrapped, never cut; a file's name follows it, cut where the row has no
// room for it whole, and left out where it has no cell (B6).
func hostRows(it linkItem, w int, g glyphs) []line {
	switch {
	case it.token.String() != "":
		return []line{roomRow(it, w, g)}
	case it.apron != nil:
		return []line{apronRow(it, w, g)}
	}
	var rows []line
	switch l := it.link; {
	case l.CanOpen():
		rows = line{sp(l.Host(), stBold)}.split(w)
	case l.Suspicious():
		host := line{sp(l.Host(), stAsk)}
		mark := glyph("[suspicious link]", stWarn)
		if host.width()+1+mark.text.Width() <= w {
			rows = []line{append(host, glyph(" ", stPlain), mark)}
		} else {
			rows = append(host.split(w), line{mark}.split(w)...)
		}
	default:
		rows = line{glyph("not a web link", stBold)}.split(w)
	}
	last := len(rows) - 1
	rows[last] = withName(rows[last], it.name, w, g)
	return rows
}

// apronRow is the host line of an Apron link that is read: `Apron link`,
// `not joined` for a room you are not in, then where it leads, cut as
// leadMore.cut does, then a file's name where there is room (M3.10a3, B8;
// M3.10g, B9).
func apronRow(it linkItem, w int, g glyphs) line {
	row := withNotJoined(line{glyph("Apron link", stBold)}, it, w, g)
	sep := glyph(g.sep, stFaint)
	if room := w - row.width() - sep.text.Width(); room > sanitize.StringWidth(g.ell) {
		row = append(row, sep, sp(it.more.cut(it.lead, room, g), stFaint))
	}
	return withName(row, it.name, w, g)
}

// minRoomName is the fewest cells a title or ID is cut to so that `not
// joined` stays whole (M3.10g, B6, B7), and a room's name, `#` counted, so
// that another server's does (B9).
const minRoomName = 8

// roomRow is the host line of a `#room_id` (M3.10g, B5 to B8): the room's
// title, `not joined` and the ID where the message draws the title, else the
// ID, `not joined` and the title; then a file's name, and that the address
// left a query out, where there is room.
func roomRow(it linkItem, w int, g glyphs) line {
	// The cells of the name after `#` that leave room for `not joined`.
	room := w - 1
	if it.notJoined {
		room -= sanitize.StringWidth(g.sep + "not joined")
	}
	id := strings.TrimPrefix(it.token.String(), "#")
	titled := it.title.String() != ""
	name := sanitize.Line(id)
	if titled {
		name, room = it.title, min(room, render.MaxRoomTitle)
	}
	room = min(max(room, minRoomName), w-1)
	row := line{glyph("#"+cutCells(name, room, g.ell).String(), stBold)}
	row = withNotJoined(row, it, w, g)
	sep := glyph(g.sep, stFaint)
	free := w - row.width() - sep.text.Width()
	switch {
	case titled:
		if it.token.Width() <= free {
			row = append(row, sep, sp(it.token, stFaint))
		}
	case it.other.String() != "" && free > 1+sanitize.StringWidth(g.ell):
		row = append(row, sep, glyph("#"+cutCells(it.other, free-1, g.ell).String(), stFaint))
	}
	row = withName(row, it.name, w, g)
	if it.dropped {
		left := glyph("without the address's ?"+g.ell, stFaint)
		if row.width()+sep.text.Width()+left.text.Width() <= w {
			row = append(row, sep, left)
		}
	}
	return row
}

// withNotJoined is row with `not joined` after it, not dim, for a room you
// are not in, cut where the row has no room (M3.10g, B5, B9).
func withNotJoined(row line, it linkItem, w int, g glyphs) line {
	if !it.notJoined {
		return row
	}
	sep := glyph(g.sep, stPlain)
	if room := w - row.width() - sep.text.Width(); room > sanitize.StringWidth(g.ell) {
		row = append(row, sep, sp(cutCells(sanitize.Line("not joined"), room, g.ell), stPlain))
	}
	return row
}

// withName is the host line row with a file's name after it, cut where
// the row has no room for it whole, and left out where it has no cell.
func withName(row line, name sanitize.Safe, w int, g glyphs) line {
	if name.String() == "" {
		return row
	}
	sep := glyph(g.sep, stFaint)
	room := w - row.width() - sep.text.Width()
	if name.Width() > room && room <= sanitize.StringWidth(g.ell) {
		return row
	}
	return append(row, sep, sp(cutCells(name, room, g.ell), stFaint))
}

// pieces cuts an address into rows of at most w cells between its
// clusters, every byte of it in one of them: a single cluster wider than w
// stands alone.
func pieces(t sanitize.Safe, w int) []sanitize.Safe {
	var sizes []int
	n, cells := 0, 0
	sanitize.Clusters(t.String(), func(c string, cw int) bool {
		if n > 0 && cells+cw > w {
			sizes = append(sizes, n)
			n, cells = 0, 0
		}
		n += len(c)
		cells += cw
		return true
	})
	return sanitize.Split(t, sizes)
}

// reveal scrolls so that all of the selected link is on a page of page
// rows, or its host line at the top when it is taller (B10).
func (s *linksState) reveal(page int) {
	from, to := s.starts[s.sel], s.ends[s.sel]
	switch {
	case to-from > page, from < s.top:
		s.top = from
	case to > s.top+page:
		s.top = to - page
	}
	s.clamp(page)
}

func (s *linksState) clamp(page int) { s.top = max(min(s.top, len(s.rows)-page), 0) }

// scrollPage scrolls by n rows; when no row of the selected link is left
// on the screen, the nearest link with a row there is selected, so that
// Enter never acts on a link out of view (B10).
func (s *linksState) scrollPage(n, page int) {
	s.top += n
	s.clamp(page)
	switch {
	case s.starts[s.sel] >= s.top+page: // below the screen
		i, _ := slices.BinarySearch(s.starts, s.top+page)
		s.sel = i - 1
	case s.ends[s.sel] <= s.top: // above it
		s.sel, _ = slices.BinarySearch(s.ends, s.top+1)
	}
}

// overlayLinks draws the view over the shell's lines: the list, only its rows
// on the screen converted, and right above the status bar what Enter does.
func (m *Shell) overlayLinks(out []line, w, h int) {
	m.syncLinks()
	s := m.links
	out[h-2] = m.linkClue().fit(w)
	for i := range h - 2 {
		var l line
		if at := s.top + i; at < len(s.rows) {
			m.linkDrawn++
			r := s.rows[at]
			l = r.text
			if r.head && r.link == s.sel {
				l = reversed(l, m.opts.NoColor)
			}
		}
		out[i] = l.fit(w)
	}
}

// reversed is l in reverse video, with or without color (B7).
func reversed(l line, noColor bool) line {
	out := slices.Clone(l)
	for i := range out {
		out[i].rendered, out[i].sgr = true, styleOf(out[i].st, noColor).Reverse(true)
	}
	return out
}

// linksKey handles a key while the view is open (B10): j/k and Up/Down
// select, g/G the first and last, Space/b and PgDn/PgUp scroll a page,
// Enter copies and opens, or follows an Apron link, y copies; Esc, q or o
// close it; Ctrl+C, Ctrl+L and Ctrl+T work as anywhere. Every other key
// does nothing.
func (m *Shell) linksKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if k == "ctrl+j" && !m.enhanced && m.returnLF() {
		k = "enter" // Return, where it sends \n
	}
	switch k {
	case "esc", "q", "o":
		m.pop()
		m.links = nil
		return nil
	case "ctrl+c", "ctrl+l", "ctrl+t":
		cmd, _ := m.do(lookupAnywhere(k), k, msg)
		return cmd
	}
	if m.width < minWidth || m.height < minHeight {
		return nil // nothing of the list is on the screen
	}
	m.syncLinks()
	s, page := m.links, m.linkPage()
	last := len(s.list) - 1
	switch k {
	case "j", "down":
		s.sel = min(s.sel+1, last)
	case "k", "up":
		s.sel = max(s.sel-1, 0)
	case "g":
		s.sel = 0
	case "G":
		s.sel = last
	case "space", "pgdown":
		s.scrollPage(page, page)
		return nil
	case "b", "pgup":
		s.scrollPage(-page, page)
		return nil
	case "enter":
		return m.enterLink()
	case "y":
		return m.copyLink(false)
	default:
		return nil
	}
	s.reveal(page)
	return nil
}

// enterLink is Enter: it copies the selected address and, where it opens
// here, starts a browser on it, or follows an Apron link (enterApron);
// nothing within enterAgain of the Enter before it on the same link (B11).
func (m *Shell) enterLink() tea.Cmd {
	s, now := m.links, m.clock()
	if m.asked1() {
		// M3.10j2, B3: nothing changes, and the repeats of a held Enter stay
		// repeats after it ends.
		s.entered, s.enterSel, s.enteredAt = true, s.sel, now
		return nil
	}
	again := s.entered && s.enterSel == s.sel && now.Sub(s.enteredAt) < enterAgain
	s.entered, s.enterSel, s.enteredAt = true, s.sel, now
	if again {
		// The key cleared the status bar's note: what the first Enter did
		// stays said.
		if s.said != nil && now.Sub(s.said.at) < noticeFor {
			m.notice = s.said
		}
		return nil
	}
	s.run = 0
	if a := s.list[s.sel].apron; a != nil {
		return m.enterApron(a)
	}
	return m.copyLink(true)
}

// copySequence is the OSC 52 sequence of the selected address; over the
// limit it says so, and the command that does is returned instead.
func (m *Shell) copySequence() (string, tea.Cmd) {
	s := m.links
	seq, err := notify.Sequence(s.list[s.sel].address.String())
	if err != nil {
		said := m.say("too large to copy; select it here", stWarn)
		s.said = m.notice
		return "", said
	}
	return seq, nil
}

// copyLink writes the selected address, as drawn, to the clipboard, and
// with open starts the browser on the same string where it opens here
// (B11, B13; S-M4). $BROWSER, when set, is run in place of the local
// browser (slice M3.10c, B1).
func (m *Shell) copyLink(open bool) tea.Cmd {
	s := m.links
	s.run = 0
	l, address := s.list[s.sel].link, s.list[s.sel].address.String()
	seq, tooLarge := m.copySequence()
	if tooLarge != nil {
		return tooLarge
	}
	var said, watch tea.Cmd
	switch b := m.opts.EnvBrowser; {
	case open && b != nil && mayOpen(l):
		said, watch = m.runBrowser(b, address)
	case open && m.opensHere(l):
		if (*m.opts.Browser)(address) != nil {
			said = m.say("copied; could not start a browser", stWarn)
		} else {
			said = m.say("copied, and opened in a browser", stPlain)
		}
	default:
		start := "copied" + m.glyphs().dash
		said = m.say(start+"if nothing was copied, select it here", stPlain)
		m.notice.short = sanitize.Line(start + "no paste? select it")
	}
	s.said = m.notice
	return tea.Batch(tea.Raw(seq), said, watch)
}
