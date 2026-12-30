package ui

import (
	"net/url"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// Apron links in the links view (A.4, §5.4; docs/DESIGN.md §9.3 "Apron
// links"; slice M3.10a3, brief docs/briefs/M3.10a3.md): what a link says
// where it leads, and Enter going there when that is a room you are in, or
// opening a known one you are not in to read (slice M3.10j1, brief
// docs/briefs/M3.10j1.md), and asking about one not known (apronask.go,
// M3.10j2). Nothing here joins, connects or signs in; an open asks the room's
// history. An Enter that leads to none of these copies the link; one on a room
// not known that may not be asked about now only says why (enterAsk).
// `L` writes such a link (slice M3.10b, brief
// docs/briefs/M3.10b.md).

// apronKeys is an Apron link's keys as read.
type apronKeys struct {
	// server is the first `server` value as addr.Normalize gives it, ""
	// with no such key: the room's server is then the message's.
	server        string
	room, message string
	// token: the link has a `token` key, whatever its value (B3).
	// noRoom: it has no `room`, or an empty one. bad: it can't be read.
	token, noRoom, bad bool
}

// readApron reads address as an Apron link; ok is false when it is not
// written as one of the forms that are read (B4): `apron:?` and the keys,
// or `https://link.apron.chat`, then `/#` or `#`, and the keys. Capitals
// in the scheme and host don't matter. The keys are read as
// application/x-www-form-urlencoded (B5): the first value of a repeated
// key, unknown keys ignored.
//
// N195: a link with a pair that does not decode, or whose first `server`
// is no Apron address, can't be read, and no later `server` is tried. So
// can't one whose first `room` is no room_id (§2.4) or holds U+2800, which
// §2.4 allows and the screen draws as a space: with blanks between them,
// its author's words would read as the client's own. An ID without blanks
// is shown as a room's name, whatever it says.
func readApron(address string) (k apronKeys, ok bool) {
	query, ok := sanitize.CutApron(address)
	if !ok {
		return apronKeys{}, false
	}
	var seenServer, seenRoom, seenMessage bool
	k.noRoom = true
	for pair := range strings.SplitSeq(query, "&") {
		if pair == "" {
			continue
		}
		rawKey, rawValue, _ := strings.Cut(pair, "=")
		key, kerr := url.QueryUnescape(rawKey)
		value, verr := url.QueryUnescape(rawValue)
		if kerr != nil || verr != nil || strings.Contains(pair, ";") {
			k.bad = true
		}
		if kerr != nil {
			continue
		}
		switch key {
		case "token":
			k.token = true
		case "server":
			if seenServer {
				continue
			}
			seenServer = true
			n, err := "", addr.ErrInvalid
			if verr == nil && addr.HasScheme(value) {
				n, err = addr.Normalize(value)
			}
			if err != nil {
				k.bad = true
			} else {
				k.server = n
			}
		case "room":
			if seenRoom {
				continue
			}
			seenRoom = true
			k.room = value // "" when it does not decode
			k.noRoom = verr == nil && value == ""
			if value != "" && !proto.ValidOpaqueID(value) || strings.ContainsRune(value, '\u2800') {
				k.bad = true // N195
			}
		case "message":
			if !seenMessage {
				seenMessage, k.message = true, value
			}
		}
	}
	return k, true
}

// writeApron is the https form of the Apron link (A.4) to the server at
// addr, normalized (addr.Normalize), its room and a message of it: the
// keys in the order server, room, message, a "" one left out, as
// application/x-www-form-urlencoded with : and / left as they are. It
// never holds a token. N125: the address is written without its query,
// which may hold a secret, and without the ?; dropped says it had one.
func writeApron(addr, room, message string) (link string, dropped bool) {
	addr, dropped = withoutQuery(addr)
	link = "https://link.apron.chat/#server=" + apronEscape(addr)
	if room != "" {
		link += "&room=" + apronEscape(room)
	}
	if message != "" {
		link += "&message=" + apronEscape(message)
	}
	return link, dropped
}

// withoutQuery is the server address addr, normalized, without its query
// and its ?; had says it had one.
func withoutQuery(addr string) (bare string, had bool) {
	bare, _, had = strings.Cut(addr, "?")
	return bare, had
}

// apronEscape is v as a value of an Apron link (A.4). QueryEscape writes
// each % of v as %25, so a %3A or %2F in its result is an escape of its
// own.
func apronEscape(v string) string {
	return strings.NewReplacer("%3A", ":", "%2F", "/").Replace(url.QueryEscape(v))
}

// apronServerOf is the listed server a link's `server` value names, of a
// message of server home, or -1. A listed address equal to it counts
// first. Else (N125: a copied link leaves a query out), when the value has
// no query, a listed server whose address is the same without its own: home
// if it is one, else the first that has room in the sidebar, else the
// first.
func (m *Shell) apronServerOf(addr, room string, home int) int {
	if i := m.serverWith(addr); i >= 0 || strings.Contains(addr, "?") {
		return i
	}
	first, held := -1, -1
	for i := range m.servers {
		if a, had := withoutQuery(m.servers[i].addr); !had || a != addr {
			continue
		}
		if i == home {
			return i
		}
		if first < 0 {
			first = i
		}
		if held < 0 && m.roomOf(roomRef{i, room}) != nil {
			held = i
		}
	}
	if held >= 0 {
		return held
	}
	return first
}

// apronCase is what Enter does on a link: the cases of apronAt, in the
// order it asks them; the first that holds.
type apronCase int

const (
	apronToken apronCase = iota
	apronNoRoom
	apronUnread
	apronNotListed
	apronGo
	apronAgain // the room is the one in view, open to read (M3.10j1, B10)
	apronSignedOut
	apronLoading
	apronNotConnected
	apronNoRooms
	apronRead // a known room not joined: opened to read (M3.10j1, B1)
	apronAsk  // a room not known: asked about (M3.10j2, B2)
)

// apronWhere is where the link k, of a message of server home, leads now.
func (m *Shell) apronWhere(k apronKeys, home int) (apronCase, roomRef) {
	m.apronLookups++
	return m.apronAt(k, home)
}

// apronAt is apronWhere without its count, which is the links view's: the
// labels ask it too (apronlabel.go).
func (m *Shell) apronAt(k apronKeys, home int) (apronCase, roomRef) {
	switch {
	case k.token:
		return apronToken, roomRef{}
	case k.noRoom:
		return apronNoRoom, roomRef{}
	case k.bad:
		return apronUnread, roomRef{}
	}
	ref := roomRef{home, k.room}
	if k.server != "" {
		if ref.srv = m.apronServerOf(k.server, k.room, home); ref.srv < 0 {
			return apronNotListed, ref
		}
	}
	if m.roomOf(ref) != nil {
		return apronGo, ref
	}
	if m.reading() && m.cur == ref {
		// Whatever the server's state: R says what it can do (B10).
		return apronAgain, ref
	}
	switch s := &m.servers[ref.srv]; {
	case s.signedOut || s.state == client.SignedOut:
		return apronSignedOut, ref
	case upNotLive(s.state):
		return apronLoading, ref
	case s.state != client.Live:
		return apronNotConnected, ref
	case !s.hasRooms:
		return apronNoRooms, ref
	}
	if m.servers[ref.srv].learned.rooms[ref.id] != nil {
		return apronRead, ref
	}
	return apronAsk, ref
}

// apronNames are the names worked out for one opening of the view, each
// once: a message may hold thousands of links to one room.
type apronNames struct {
	rooms   map[roomRef]sanitize.Safe
	servers map[int]sanitize.Safe
	// threads names the learned threads of a room.
	threads map[roomRef]func(*room) sanitize.Safe
	// titled: a room not in the sidebar keeps a title that the message does
	// not draw, as /join's texts name it (join.go).
	titled bool
}

// apronRoom is room ref's name: as the sidebar's, a thread's with its
// room; for one not in the sidebar its learned title, a thread's with its
// room when that is there, else its ID (B6, B8; M3.10d, B10, B11). A
// learned title that the message does not draw in place of the ID (D§4.3)
// could be read as another room's: the ID is the name then, unless c.titled.
func (m *Shell) apronRoom(ref roomRef, c *apronNames) sanitize.Safe {
	if n, ok := c.rooms[ref]; ok {
		return n
	}
	var n sanitize.Safe
	if r := m.viewRoom(ref); r != nil {
		p := m.roomOf(roomRef{ref.srv, r.parent})
		n = m.nameOf(ref.srv, r, p != nil && p.parent == "") // N80
	} else {
		r, parent := &room{id: ref.id}, roomRef{srv: ref.srv}
		if e := m.servers[ref.srv].learned.rooms[ref.id]; e != nil {
			r.title, r.private, parent.id = e.title, e.private, e.parent
			if !c.titled && m.titleNotDrawn(ref, e.title) {
				r.title = ""
			}
		}
		if m.roomOf(parent) == nil {
			n = r.label(m.glyphs(), false)
		} else {
			name, ok := c.threads[parent]
			if !ok {
				name = m.threadNames(ref.srv, parent.id)
				if c.threads == nil {
					c.threads = map[roomRef]func(*room) sanitize.Safe{}
				}
				c.threads[parent] = name
			}
			n = name(r)
		}
	}
	if c.rooms == nil {
		c.rooms = map[roomRef]sanitize.Safe{}
	}
	c.rooms[ref] = n
	return n
}

// titleNotDrawn reports whether a message draws room ref, titled raw, by its
// ID: not for a title that is the ID ignoring case, but for one of only locks
// and muted marks too.
func (m *Shell) titleNotDrawn(ref roomRef, raw string) bool {
	if t, _ := m.shownTitle(ref.srv, ref.id); t.String() != "" {
		return false
	}
	return m.otherTitle(ref.srv, ref.id).String() != "" ||
		!sanitize.Visible(unprefixed(sanitize.Ident(raw).String()))
}

func (m *Shell) apronServer(i int, c *apronNames) sanitize.Safe {
	n, ok := c.servers[i]
	if !ok {
		n = m.servers[i].name()
		if c.servers == nil {
			c.servers = map[int]sanitize.Safe{}
		}
		c.servers[i] = n
	}
	return n
}

// apronAddress is the server address, normalized, as `/add-server`
// takes it: without wss://, and without the / of an address with no other
// path (`/ws/` and `/ws` are two servers), its query as ?… (B6). The bar
// has no room for addr.HiddenQueryNote; the link is on the screen, whole.
func apronAddress(address string, g glyphs) string {
	label, query := addr.CommandLabel(address)
	if query {
		label = strings.TrimSuffix(label, "?…")
	}
	scheme, rest, _ := strings.Cut(label, "://")
	if host, path, _ := strings.Cut(rest, "/"); path == "" {
		rest = host
	}
	if label = rest; scheme != "wss" {
		label = scheme + "://" + rest
	}
	if query {
		label += "?" + g.ell
	}
	return label
}

// leadMore is what follows the room's name on that line: ` in <server>`, "" on
// the message's own, and `, a message`, "" for a link that names none.
type leadMore struct {
	in      sanitize.Safe
	message string
}

// cut is the room's name and what follows it in at most w cells (M3.10g,
// B9). With a server to name, the name is cut first, down to minRoomName
// cells, and the message gets only cells that both leave; where that is not
// enough, or without a server, the end is cut.
func (l leadMore) cut(name sanitize.Safe, w int, g glyphs) sanitize.Safe {
	if l.in.String() == "" {
		return cutCells(sanitize.Line(name.String()+l.message), w, g.ell)
	}
	if n := w - l.in.Width(); name.Width() > n {
		name = cutCells(name, max(n, minRoomName), g.ell)
	}
	s := name.String() + l.in.String()
	if left := w - sanitize.StringWidth(s); left >= sanitize.StringWidth(g.ell) {
		s += cutCells(sanitize.Line(l.message), left, g.ell).String()
	}
	return cutCells(sanitize.Line(s), w, g.ell)
}

// apronLead is what the host line of an Apron link says after `Apron link`:
// where it leads (B8): the room or what it is instead, then more, and whether
// that is a learned room you are not in, which the line says before it
// (M3.10g, B9). The server is named only when it is not home, the message's
// own.
func (m *Shell) apronLead(k apronKeys, home int, c *apronNames) (lead sanitize.Safe, more leadMore, notJoined bool) {
	switch where, ref := m.apronWhere(k, home); where {
	case apronToken:
		return sanitize.Line("invite or sign-in link"), more, false
	case apronNoRoom:
		return sanitize.Line("names no room"), more, false
	case apronUnread:
		return sanitize.Line("can't be read"), more, false
	case apronNotListed:
		return sanitize.Line(apronAddress(k.server, m.glyphs()) + ", not one of your servers"), more, false
	default:
		if ref.srv != home {
			more.in = sanitize.Line(" in " + m.apronServer(ref.srv, c).String())
		}
		if k.message != "" {
			more.message = ", a message"
		}
		return m.apronRoom(ref, c), more, m.roomOf(ref) == nil && m.servers[ref.srv].learned.rooms[ref.id] != nil
	}
}

// apronWhy is what Enter says after `copied; ` when it only copies (B6),
// and what it says where that has no room, "" for the same text, cut.
func (m *Shell) apronWhy(where apronCase, k apronKeys, ref roomRef) (text, short string) {
	switch where {
	case apronToken:
		return "an invite or sign-in link is not followed here", "not followed: an invite or sign-in link"
	case apronNoRoom:
		return "that link names no room", ""
	case apronUnread:
		return "that link can't be read", ""
	case apronNotListed:
		const t = "not one of your servers"
		return t + ": /add-server " + apronAddress(k.server, m.glyphs()), t
	}
	server := m.apronServer(ref.srv, &apronNames{}).String()
	switch where {
	case apronSignedOut:
		return server + " is not signed in", ""
	case apronLoading:
		return server + " is still loading its rooms", ""
	case apronNotConnected:
		return server + " is not connected", ""
	}
	return server + " has no rooms", "" // apronNoRooms
}

// enterApron is Enter on an Apron link: it goes to a room you are in (B1),
// opens a known one you are not in to read (M3.10j1, B1, B9), asks about one
// not known (M3.10j2, B2), and else copies the link and says why it did not
// go (B2, B3).
func (m *Shell) enterApron(a *apronKeys) tea.Cmd {
	s := m.links
	where, ref := m.apronWhere(*a, s.srv)
	switch where {
	case apronGo, apronRead, apronAgain:
		return m.goApron(where, ref, a.message)
	case apronAsk:
		return m.enterAsk(ref, a.message)
	}
	text, short := m.apronWhy(where, *a, ref)
	seq, cmd := m.copySequence()
	if cmd != nil {
		return cmd
	}
	said := m.say("copied; "+text, stWarn)
	if short != "" {
		m.notice.short = sanitize.Line("copied; " + short)
	}
	s.said = m.notice
	return tea.Batch(tea.Raw(seq), said)
}

// goApron closes the view and shows room ref in MESSAGES, as the switcher
// does, opening it to read where it is not joined (apronRead), and waits for
// the message the link names (B1, B9; M3.10j1, B1, B5, B9).
func (m *Shell) goApron(where apronCase, ref roomRef, message string) tea.Cmd {
	m.pop()
	m.links = nil
	m.goEnter = m.clock() // B12
	same := ref == m.cur
	if where == apronRead {
		r := client.NotJoinedRoom{ID: ref.id}
		if e := m.servers[ref.srv].learned.rooms[ref.id]; e != nil {
			r.Title, r.Private = e.title, e.private
		}
		m.putPeek(ref, r)
	} else {
		m.goTo(ref)
	}
	if same {
		// A move too: a /join's or /add-server's wait would open its room
		// now that the view is closed (B1; M3.10j1, B4).
		m.userMoved()
	}
	if message == "" {
		switch {
		case where == apronAgain:
			return m.readAgain() // M3.10j1, B9
		case where == apronGo && same:
			return m.say("already in "+m.apronRoom(ref, &apronNames{}).String(), stPlain)
		}
		return nil
	}
	if where != apronGo {
		// M3.10j1, B7: the read this link asks for, or finds running, never
		// says `nothing new`.
		m.peek.quiet = where == apronRead || m.peek.running
	}
	id, err := proto.ParseLogID(message)
	if err != nil {
		return m.say(notLoaded, stWarn) // B10; M3.10j1, B8
	}
	m.msgWait = &msgWait{ref: ref, id: id}
	if where != apronAgain || messageAt(m.items(), id) >= 0 {
		return nil // lookForMessage selects it, now or when it is held
	}
	cmd := m.readAgain() // M3.10j1, B9
	m.peek.quiet = m.peek.running
	return cmd
}

const notLoaded = "that message is not loaded"

// msgWait is the wait for the message an Apron link names, in room ref
// (B9 to B11).
type msgWait struct {
	ref roomRef
	id  store.LogID
	// read: a read of the room, open to read, completed since the link
	// (M3.10j1, B5; roomReading).
	read bool
	// said: the bar said that the message is not loaded, in note; it says
	// it once.
	said bool
	note *barNotice
}

// endMsgWait ends the wait, and takes down its own text only (B10, B11).
func (m *Shell) endMsgWait() {
	if w := m.msgWait; w != nil && w.note != nil && m.notice == w.note {
		m.notice = nil
	}
	m.msgWait = nil
}

// keepsMsgWait reports that the key k is R in selection mode in the room
// open to read, before a read completed: it reads again, and the wait for the
// message stays, so `R tries again` ends at it (M3.10j1, B6).
func (m *Shell) keepsMsgWait(k string) bool {
	w := m.msgWait
	return w != nil && !w.read && w.ref == m.cur && m.reading() &&
		m.top() == modeSelection && !m.menuOpen() && !m.welcome &&
		(lookup(k, modeSelection, len(m.draft) == 0) == actRetry ||
			m.isReturn(k) && m.selRetry()) // M4.1e4, B15
}

// inputAfterLink is a key k, or a paste, a click or the wheel (k ""), after
// a link was followed: it ends the wait for its message (B11) and the hold on
// Enter (B12), and cancels the ask about a room, but for an Enter on its link
// (M3.10j2, B3).
func (m *Shell) inputAfterLink(k string) {
	if !m.askEnter(k) {
		m.cancelAsk()
	}
	m.goEnter = time.Time{}
	m.endMsgWait()
}

// isReturn reports that the key k is Return, also as the \n of a terminal
// that sends that for it.
func (m *Shell) isReturn(k string) bool {
	return k == "enter" || k == "ctrl+j" && !m.enhanced && m.returnLF()
}

// inMessages reports MESSAGES on top, with no mute, pause or status menu
// over it.
func (m *Shell) inMessages() bool { return m.top() == modeSelection && m.menu == nil }

// heldAfterLink reports an Enter in MESSAGES within enterAgain of the Enter
// before it, the first of which followed a link (B12) or came to MESSAGES
// from another mode, such as ROOMS or the switcher, or closed another menu
// over it (M4.1e2, B10; update): it does nothing.
func (m *Shell) heldAfterLink(k string) bool {
	if !m.isReturn(k) || m.top() != modeSelection || m.goEnter.IsZero() || m.clock().Sub(m.goEnter) >= enterAgain {
		return false
	}
	m.goEnter = m.clock()
	return true
}

// lookForMessage runs after the pane settled: it selects the message
// waited for once the pane holds it (B9), and says that it is not loaded
// once the room is caught up as far as it goes, or its server is down
// (B10); in a room open to read only once a read completed (M3.10j1, B5).
// With no pane it does nothing (B11).
func (m *Shell) lookForMessage() tea.Cmd {
	wait := m.msgWait
	if wait == nil {
		return nil
	}
	r := m.viewRoom(wait.ref)
	if m.cur != wait.ref || r == nil {
		m.endMsgWait() // B11: the room is no longer in view
		return nil
	}
	w, n := m.paneSize()
	if w <= 0 || n <= 0 || !m.selecting() {
		return nil
	}
	items := m.items()
	if k := messageAt(items, wait.id); k >= 0 {
		m.endMsgWait()
		// Over the first unread message, the late placement and N128's,
		// as a selection the user moved is (B9). pv.seen stays: messages
		// that came below a pane scrolled up are still news.
		m.pv.sel, m.pv.hasSel = items[k].key, true
		m.pv.moved, m.pv.late = true, false
		m.letGo()
		// Placed as open places the first unread message; from the bottom
		// when it shows from there, also in a pane scrolled up.
		m.pv.anchored, m.pv.bottom = false, true
		m.placeAt(w, n, k)
		m.settle()
		return nil
	}
	if wait.said {
		return nil
	}
	if m.peeking(wait.ref) {
		// The open room has no ready or failed, and a failed read, or
		// none, is not the message missing (M3.10j1, B5).
		if !wait.read {
			return nil
		}
	} else {
		s := &m.servers[wait.ref.srv]
		caughtUp := m.pv.ref == m.cur && m.pv.viewed && (!r.tracked || r.ready || r.failed)
		if !caughtUp && (s.state == client.Live || upNotLive(s.state)) {
			return nil
		}
	}
	cmd := m.say(notLoaded, stWarn)
	wait.said, wait.note = true, m.notice
	return cmd
}
