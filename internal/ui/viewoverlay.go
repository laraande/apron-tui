package ui

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The view overlay (docs/DESIGN.md §8.6, the `v` row; slice M2.4f2, brief
// docs/briefs/M2.4f2.md): a mode on the stack that shows the selected
// message as the pane draws it, without the gutter or a frame, from
// column 0 (B1), so that the terminal's own selection gets the text alone.
// Its first line is the author and the day and time (B2); the characters
// the sanitizer removed show as placeholders (B3, B4; N1); under the
// message, who reacted (B5). It covers the screen above the status bar
// (B9) and follows the message's latest snapshot; once the message leaves
// the room's view, its last copy stays (B7).

// viewState is the open overlay: the message it shows (ref, key), where
// it is scrolled, and the last copy of what it draws (B7).
type viewState struct {
	ref roomRef
	key itemKey
	top int // the first line on the screen
	// head is the first line (B2), msg the message for render, built with
	// msg there, bkey what its body depends on (the width aside), who the
	// who-reacted pieces.
	head  line
	msg   render.Message
	built bool
	bkey  bodyKey
	who   []viewPiece
	// body is msg rendered, for body.key, and drawn its lines as the
	// screen takes them, kept with it so that a scroll key does not convert
	// a long message again.
	body  paneBody
	drawn []line
	// pic is the picture the view shows in place of the text
	// (viewpicture.go, slice M3.12e1).
	pic viewPic
}

// viewPiece is a piece of the who-reacted line: text, after sep when it
// is not the first on its line.
type viewPiece struct {
	sep  string
	text line
}

// openView opens the overlay on the selected message, notice or
// tombstone; on an unsent or state row it does nothing (B6). It opens at
// the first line, or with who set at who reacted (a tap on the reactions,
// slice M2.4g B3): the blank line above them first, or the last page when
// what follows that line is shorter than the overlay. Where `v` shows the
// picture (opensPicture, slice M4.1e3, B1) it opens on the first file, and
// the command returned asks the terminal how it draws (B5); with who, and
// with text (the menu's `Read as plain text`, B3, B4), it is always the
// text.
func (m *Shell) openView(who, text bool) tea.Cmd {
	it, _ := m.allowed(actView) // never refused
	if it == nil {
		return nil
	}
	picture := !who && !text && m.opensPicture()
	m.links = nil // the VIEW mode is `v`'s here, not `o`'s
	m.viewText()
	m.viewer = viewState{ref: m.cur, key: it.key}
	m.snapView(m.panes[m.cur], it)
	m.push(modeView)
	var cmd tea.Cmd
	if picture {
		if files := m.viewFiles(); len(files) > 0 {
			m.showFile(files[0])
			cmd = m.askImageSupport()
		}
	}
	if who && len(m.viewer.who) > 0 {
		lines := m.viewLines(m.width)
		blank := len(lines) - len(wrapPieces(m.viewer.who, m.width)) - 1
		m.viewer.top = min(blank, max(len(lines)-max(m.height-1, 1), 0))
	}
	return cmd
}

// snapView keeps what the overlay draws of item it of pane p (B7). The
// message's reactors count with the pane's owners for every name it draws
// (§3.3.1 MUST: a name that is another account's shown name, or its ID, is
// told apart; N86, N87): the header's author, the reply quote's author and the
// reactors. It runs at every draw and scroll key, so it builds the message,
// which cleans its file cards whole, only when bkey changed (§9.10).
func (m *Shell) snapView(p *paneData, it *item) {
	v := &m.viewer
	owners := p.owners
	v.who = nil
	if !it.notice && !it.row.Msg.Deleted {
		owners = reactorOwners(p, it)
		v.who = m.whoReacted(p, it, owners)
	}
	v.head = m.itemHeader(p, it, it.at.In(m.zone()))
	if !it.sys {
		v.head[0].text = viewAuthor(p, it.m.From, owners)
	}
	// B2: the day and time in the day separator's words, in place of the
	// header's time.
	v.head[len(v.head)-1] = glyph(m.dayWords(it.at, m.clock())+" "+it.at.In(m.zone()).Format("15:04"), stFaint)
	// The overlay draws the text as written (M3.3a3 B6; M3.10b B14): no
	// mention and no room title, so neither draws it again.
	key := m.bodyKey(p, it, 0)
	key.ment, key.rooms = mentionDeps{}, 0
	var author sanitize.Safe
	if it.target != nil {
		// The body's key names the quote's author as drawn here, so a
		// reaction coming or going redraws it.
		author = viewAuthor(p, it.target.From, owners)
		key.replyAuthor = author.String()
	}
	if v.built && v.bkey == key {
		return
	}
	v.msg, v.built, v.bkey = m.renderMessage(p, it), true, key
	v.msg.Mentions = nil
	if r := v.msg.Reply; r != nil && !r.Unavailable {
		r.Author = author
	}
}

// viewAuthor is how the overlay names u: as the pane does (p.author), told
// apart from another account's among owners, the pane's widened by the
// message's reactors (N86).
func viewAuthor(p *paneData, u *proto.User, owners map[string]map[string]bool) sanitize.Safe {
	s := p.shown(u)
	return authorName(s, s != nil && len(owners[nameKey(s)]) > 1)
}

// reactorOwners is p's owners with the reactors of it added, as noteOwner
// notes them (N86, N87).
func reactorOwners(p *paneData, it *item) map[string]map[string]bool {
	owners := map[string]map[string]bool{}
	for k, ids := range p.owners {
		owners[k] = maps.Clone(ids)
	}
	done := map[client.Person]bool{}
	for _, r := range it.row.Reactions {
		for _, uid := range r.UserIDs {
			p.noteOwner(owners, done, p.shown(&proto.User{UserID: uid}))
		}
	}
	return owners
}

// nameKey is the owners key of u's shown name; u is as shown.
func nameKey(u *proto.User) string {
	n, _ := u.Name.Get()
	return sanitize.NameKey(n, u.UserID)
}

// whoReacted is B5's pieces: each reaction's key as the pane draws it and
// its reactors, named as authors are, `Name (@user_id)` when the name is
// another's among owners (reactorOwners), as their name or their ID;
// `+3 more` for those counted but not kept (N37).
func (m *Shell) whoReacted(p *paneData, it *item, owners map[string]map[string]bool) []viewPiece {
	var out []viewPiece
	sep := m.glyphs().sep
	for _, r := range it.row.Reactions {
		for j, uid := range r.UserIDs {
			// N86: the kept name, told apart from another user_id's.
			// N138: a reactor not kept is named by the user_id (B5): the
			// store keeps a reaction's user_ids, not a recorded object.
			u := p.shown(&proto.User{UserID: uid})
			name := sp(authorName(u, len(owners[nameKey(u)]) > 1), stPlain)
			if j == 0 {
				out = append(out, viewPiece{sep, line{sp(sanitize.Line(r.Emoji), stPlain), glyph(" ", stPlain), name}})
			} else {
				out = append(out, viewPiece{", ", line{name}})
			}
		}
	}
	if n := it.row.NotKept; n > 0 {
		// N37: the users counted but not kept have no names to show.
		out = append(out, viewPiece{sep, line{glyph("+"+strconv.Itoa(n)+" more", stFaint)}})
	}
	return out
}

// viewLines is what the overlay draws at width w: the first line, the
// message, and after a blank line who reacted, each line at most w cells
// (but a single cluster wider than w). While the message is in the room's
// view it is drawn from its latest snapshot; once it leaves, from the last
// copy (B7).
func (m *Shell) viewLines(w int) []line {
	v := &m.viewer
	m.refreshView()
	key := v.bkey
	key.width = w
	if v.body.key != key || v.body.lines == nil {
		o := m.renderOpts(w)
		// N1: what the sanitizer removed, the bidi controls among it,
		// shows here as placeholders (decision 6, B3).
		o.Placeholders = true
		v.body = paneBody{key: key, lines: render.View(v.msg, o)}
		v.drawn = v.drawn[:0]
		for _, rl := range v.body.lines {
			v.drawn = append(v.drawn, fromRender(rl, m.opts.NoColor, nil)) // no links here (M3.10l, B2)
		}
	}
	out := append(v.head.split(w), v.drawn...)
	if len(v.who) > 0 {
		out = append(out, nil)
		out = append(out, wrapPieces(v.who, w)...)
	}
	return out
}

// refreshView takes the latest snapshot of the message, while it is in the
// room's view (B7).
func (m *Shell) refreshView() {
	v := &m.viewer
	if v.ref != m.cur {
		return
	}
	if items := m.items(); len(items) > 0 {
		if it := &items[index(items, v.key)]; it.key == v.key && !it.block() {
			m.snapView(m.panes[m.cur], it)
		}
	}
}

// wrapPieces lays pieces out in lines of at most w cells (w below 1
// counts as 1): each piece after its separator while it fits, else on a
// new line, the separator's mark (`,`, `·`) ending the line before. A
// mark never starts a line: when it does not fit after the line's last
// piece, that piece goes down to the next line too, and a piece alone on
// its line that leaves no room for the mark ends without it (the next
// line still tells a reaction, which starts with its key, from a
// reactor). A line still wider than w, a piece too long for a line, is
// broken between its clusters (line.split): only a single cluster wider
// than w is wider.
func wrapPieces(ps []viewPiece, w int) []line {
	w = max(w, 1)
	var lines []line
	var cur line
	// last is where the separator of cur's last piece starts, lastSep that
	// separator; -1 while cur holds one piece.
	last, lastSep := -1, ""
	add := func(p viewPiece) bool {
		sep := glyph(p.sep, stFaint)
		if cur.width()+sep.text.Width()+p.text.width() > w {
			return false
		}
		last, lastSep = len(cur), p.sep
		cur = append(append(cur, sep), p.text...)
		return true
	}
	mark := func(sep string) seg { return glyph(strings.TrimRight(sep, " "), stFaint) }
	for _, p := range ps {
		if len(cur) == 0 {
			cur, last = slices.Clone(p.text), -1
			continue
		}
		if add(p) {
			continue
		}
		m := mark(p.sep)
		if cur.width()+m.text.Width() > w && last >= 0 {
			// The last piece goes down with p; its own mark fits where
			// its separator was.
			moved := slices.Clone(cur[last+1:])
			lines = append(lines, append(cur[:last], mark(lastSep)))
			cur, last = moved, -1
			if add(p) {
				continue
			}
		}
		if m.text.String() != "" && cur.width()+m.text.Width() <= w {
			cur = append(cur, m)
		}
		lines, cur, last = append(lines, cur), slices.Clone(p.text), -1
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	var out []line
	for _, l := range lines {
		out = append(out, l.split(w)...)
	}
	return out
}

// overlayView draws the overlay over the shell's lines (B9): every row
// above the status bar, from where it is scrolled.
func (m *Shell) overlayView(out []line, w, h int) {
	if m.links != nil {
		m.overlayLinks(out, w, h) // `o`'s list (links.go)
		return
	}
	if m.viewer.pic.on {
		m.overlayPicture(out, w, h) // viewpicture.go
		return
	}
	lines := m.viewLines(w)
	page := h - 1
	m.viewer.top = min(m.viewer.top, max(len(lines)-page, 0)) // B7: cut to the new end
	for i := range page {
		var l line
		if m.viewer.top+i < len(lines) {
			l = lines[m.viewer.top+i]
		}
		out[i] = l.fit(w)
	}
}

// viewKey handles a key while the overlay is open (B8): j/k and Up/Down a
// line, Space/b and PgDn/PgUp a page, g/G the first and last page; Esc,
// q or v close it; Ctrl+C, Ctrl+L and Ctrl+T work as anywhere; p goes to
// the picture (slice M3.12e1, B3). Every other key does nothing, and
// nothing opens over it but a question (Ctrl+C's, with posts in the outbox;
// a sign-in question). On a picture the keys are pictureKey's.
func (m *Shell) viewKey(msg tea.KeyPressMsg, k string) tea.Cmd {
	if m.links != nil {
		return m.linksKey(msg, k)
	}
	if m.viewer.pic.on {
		return m.pictureKey(msg, k)
	}
	page := max(m.height-1, 1)
	scroll := 0
	switch k {
	case "esc", "q", "v":
		m.viewText()
		m.pop()
	case "p":
		return m.viewPictureKey()
	case "ctrl+c", "ctrl+l", "ctrl+t":
		cmd, _ := m.do(lookupAnywhere(k), k, msg)
		return cmd
	case "j", "down":
		scroll = 1
	case "k", "up":
		scroll = -1
	case "space", "pgdown":
		scroll = page
	case "b", "pgup":
		scroll = -page
	case "g":
		scroll = -1 << 30
	case "G":
		scroll = 1 << 30
	}
	if scroll != 0 {
		maxTop := max(len(m.viewLines(m.width))-page, 0)
		m.viewer.top = max(min(m.viewer.top+scroll, maxTop), 0)
	}
	return nil
}
