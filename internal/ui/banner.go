package ui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The banner (docs/DESIGN.md §8.11; slice M4.5a): the desktop's
// notification, which says who wrote, where and why. It goes for what
// rings the bell, by notify_about and the mutes, whether or not "bell" is
// listed, and only while the terminal is not attended. It never holds a
// message's text. The terminal is named by its environment, else, asked
// once in a run, by its answer to XTVERSION.

// BannerOptions is what config.toml's notify and the environment say of the
// banner. The zero value sends none.
type BannerOptions struct {
	// Desktop: notify has "desktop".
	Desktop bool
	// Forced is the sequence of "osc777" or "osc9" in notify, sent in any
	// terminal; NoProtocol without either.
	Forced notify.Protocol
	// Env is the sequence of the terminal the environment names.
	Env notify.Protocol
	// NoAsk: the terminal is not asked for its name.
	NoAsk bool
	// Tmux: apron-tui runs in tmux (notify.InTmux), so banners are wrapped
	// for it to pass them on (slice M4.5b).
	Tmux bool
}

const (
	// bannerAskWait is how long the Preferences say the terminal is being
	// asked. An answer counts whenever it comes.
	bannerAskWait = 2 * time.Second
	// The cells the names in a banner are cut to.
	bannerRoomCells   = 40
	bannerServerCells = 24
	bannerNameCells   = 32
	// The least that is left of a thread's room, and of an ID after a name.
	bannerParentCells = 12
	bannerIDCells     = 20
)

// bannerState is what the shell keeps of the banner for a run.
type bannerState struct {
	// asked: the terminal was asked for its name; waiting: within
	// bannerAskWait of that, with no answer; heard: an answer came.
	asked, waiting, heard bool
	// answered is the sequence of the name the terminal answered.
	answered notify.Protocol
	// limit is the stop for a flood (M4.5c, B2).
	limit notify.BannerLimit
	// owed are the sequences this update writes; sent counts all (for
	// the id of OSC 99, and tests).
	owed string
	sent int
}

// bannerWaitMsg ends the wait for the terminal's name.
type bannerWaitMsg struct{}

// bannerName is the sequence of the terminal's name: the environment's
// goes before an answer's.
func (m *Shell) bannerName() notify.Protocol {
	if p := m.opts.Banner.Env; p != notify.NoProtocol {
		return p
	}
	return m.banners.answered
}

// bannerInUse is the sequence a banner is sent with, or none.
func (m *Shell) bannerInUse() notify.Protocol {
	switch o := m.opts.Banner; {
	case o.Forced != notify.NoProtocol:
		return o.Forced
	case o.Desktop:
		return m.bannerName()
	}
	return notify.NoProtocol
}

// bannerQuery asks the terminal for its name, once in a run, when
// "desktop" needs it: no word forces a sequence, and nothing named the
// terminal yet (B4); nil otherwise.
func (m *Shell) bannerQuery() tea.Cmd {
	o, b := m.opts.Banner, &m.banners
	if !o.Desktop || o.Forced != notify.NoProtocol || o.NoAsk || b.asked || b.heard || m.bannerName() != notify.NoProtocol {
		return nil
	}
	b.asked, b.waiting = true, true
	return tea.Batch(tea.RequestTerminalVersion,
		tea.Tick(bannerAskWait, func(time.Time) tea.Msg { return bannerWaitMsg{} }))
}

// bannerMsg applies the terminal's name and the end of the wait for it; it
// reports whether msg was one. An answer counts whether or not the banner
// asked for it, and a name that is known stays for the run (B5).
func (m *Shell) bannerMsg(msg tea.Msg) bool {
	b := &m.banners
	switch msg := msg.(type) {
	case tea.TerminalVersionMsg:
		b.heard, b.waiting = true, false
		if b.answered == notify.NoProtocol {
			b.answered = notify.NameProtocol(msg.Name)
		}
	case bannerWaitMsg:
		b.waiting = false
	default:
		return false
	}
	return true
}

// bannerEvent decides whether a Notify sends a banner.
func (m *Shell) bannerEvent(i int, ev client.Notify) {
	p := m.bannerInUse()
	// B8: only while away. B9: never while an editor or a sign-in has the
	// terminal, nor before its return is handled.
	if p == notify.NoProtocol || m.attended() || m.handovers > 0 {
		return
	}
	why := ev.Why & m.triggers(ev.Muted)
	// M4.5c, B1, B2: one for each message; only a banner that is written
	// counts in the limit, and what it stops is dropped, before any name
	// is read.
	if why == 0 || !m.banners.limit.Allow(m.clock()) {
		return
	}
	m.writeBanner(p, m.bannerTitle(i, ev.RoomID), m.bannerBody(i, ev, why))
}

// writeBanner adds a banner to what this update owes the terminal, wrapped
// for tmux where it is there (slice M4.5b). Every banner goes through here,
// a message's and the test's.
func (m *Shell) writeBanner(p notify.Protocol, title, body string) {
	// The id tells OSC 99 banners apart, over runs too, and by the count
	// those of one reading of the clock.
	id := "apron-tui-" + strconv.FormatInt(m.clock().UnixNano(), 36) + "-" + strconv.Itoa(m.banners.sent)
	s := notify.Banner(p, title, body, id)
	if m.opts.Banner.Tmux {
		s = notify.TmuxPassthrough(s)
	}
	m.banners.sent++
	m.banners.owed += s
}

// banner is what this update owes to the terminal, if anything.
func (m *Shell) banner() tea.Cmd {
	s := m.banners.owed
	if s == "" {
		return nil
	}
	m.banners.owed = ""
	return tea.Raw(s)
}

// bannerTitle is `apron-tui · #room`, with the server's name after it when
// more than one server is listed (B11, B15).
func (m *Shell) bannerTitle(i int, room string) string {
	g := m.glyphs()
	title := "apron-tui"
	if name := m.bannerRoom(i, room); name != "" {
		title += g.sep + name
	}
	if len(m.servers) > 1 {
		if name := m.bannerServer(i); !m.nothingLeft(name) {
			title += g.sep + name
		}
	}
	return title
}

// bannerLabel is a room's or a thread's label for a banner, before the cut:
// mark follows a room_id that lost a character (B15), and is never cut. people
// are the parts of a room named after several people, the first with the lock.
type bannerLabel struct {
	name   sanitize.Safe
	mark   string
	people []string
}

// none reports whether nothing is left of l (bannerLabelOf).
func (l bannerLabel) none() bool { return l.name.Width() == 0 }

// fit is l in cells cells, its mark included.
func (l bannerLabel) fit(cells int, ell string) string {
	if l.people != nil && l.name.Width() > cells {
		return fitPeople(l.people, cells, ell)
	}
	return cutCells(l.name, cells-sanitize.StringWidth(l.mark), ell).String() + l.mark
}

// fitPeople is as many of people as cells holds, ending in ell for the rest:
// whole ones, so that none loses the ID or the mark that tells it apart. Only
// the first, always there, is cut where it must be.
func fitPeople(people []string, cells int, ell string) string {
	s, more := people[0], ", "+ell
	for _, who := range people[1:] {
		next := s + ", " + who
		if sanitize.StringWidth(next+more) > cells {
			break
		}
		s = next
	}
	if sanitize.StringWidth(s+more) <= cells {
		return s + more
	}
	return cutCells(sanitize.Ident(s), cells-sanitize.StringWidth(ell), "").String() + ell
}

// bannerRoom is room id's name as roomName has it, without what a banner may
// not hold, which goes before a name is cut, in bannerRoomCells: a thread
// with its room, whose part is cut first, to bannerParentCells at the least
// (B11). A part with nothing left is left out; "" when nothing is.
func (m *Shell) bannerRoom(i int, id string) string {
	g := m.glyphs()
	ref := roomRef{i, id}
	row, ok := m.rowOfRef(ref)
	if !ok {
		return m.bannerLabelOf(sanitize.IdentBanner(id), lostInBanner(id)).fit(bannerRoomCells, g.ell)
	}
	r := m.viewRoom(ref)
	var p *room
	if row.thread {
		p = m.roomOf(roomRef{i, r.parent})
	}
	if p == nil { // also a thread whose room is gone, as threadNames
		return m.bannerRoomLabel(i, r, false).fit(bannerRoomCells, g.ell)
	}
	under, thread := m.bannerRoomLabel(i, p, false), m.bannerRoomLabel(i, r, true)
	switch {
	case thread.none():
		return under.fit(bannerRoomCells, g.ell)
	case under.none():
		return thread.fit(bannerRoomCells, g.ell)
	}
	w := thread.name.Width() + sanitize.StringWidth(thread.mark)
	s := under.fit(parentCells(g, w, bannerRoomCells, bannerParentCells), g.ell) + g.sub
	return s + thread.fit(bannerRoomCells-sanitize.StringWidth(s), g.ell)
}

// bannerRoomLabel is r's label (label) from its name without what a banner
// may not hold; the zero value when nothing is left of it.
func (m *Shell) bannerRoomLabel(i int, r *room, thread bool) bannerLabel {
	c := *r
	switch {
	case sanitize.Visible(sanitize.Ident(r.title).String()):
		if c.title = sanitize.IdentBanner(r.title).String(); !sanitize.Visible(c.title) {
			return bannerLabel{}
		}
	case r.byPeople():
		who := m.bannerPeople(i, r)
		switch len(who) {
		case 0:
			return bannerLabel{}
		case 1:
			c.pname = sanitize.Ident(who[0])
		default:
			// Such a room is private: the lock, as label puts it.
			who[0] = m.glyphs().lock + unprefixed(who[0])
			return bannerLabel{name: sanitize.Ident(strings.Join(who, ", ")), people: who}
		}
	}
	c.id = sanitize.IdentBanner(r.id).String()
	return m.bannerLabelOf(c.label(m.glyphs(), thread), c.labelIsID(thread) && lostInBanner(r.id))
}

// bannerLabelOf is name, marked when it is an ID that lost a character, or
// the zero value when nothing is left of it.
func (m *Shell) bannerLabelOf(name sanitize.Safe, lost bool) bannerLabel {
	l := bannerLabel{name: name}
	switch {
	case m.nothingLeft(name.String()):
		return bannerLabel{}
	case lost:
		l.mark = m.idMark()
	}
	return l
}

// bannerPeople are the parts (peopleParts) of the name of r, a room named
// after its people, without what a banner may not hold: it goes from each
// member's name and ID before they are compared, with the members of the
// server's other such rooms and you (namePeople) as a banner shows them, and
// with the people index and the authors of r's own pane (B15). None when
// nothing is left of any member.
func (m *Shell) bannerPeople(i int, r *room) []string {
	s, g, mark := &m.servers[i], m.glyphs(), m.idMark()
	owners := map[string]map[string]bool{}
	own := func(o client.Person) {
		name, id := sanitize.IdentBanner(o.Name).String(), sanitize.IdentBanner(o.UserID).String()
		ownKeys(owners, o.UserID, sanitize.NameKey(name, id), sanitize.Key(id))
	}
	for _, o := range s.rooms {
		if o.byPeople() {
			for _, who := range o.people.Others {
				own(who)
			}
		}
	}
	if s.youID != "" {
		own(client.Person{UserID: s.youID, Name: s.youName})
	}
	taken := m.takenInBanner(i, r.id)
	// A marked member is cut so that, first after the lock and with more to
	// follow, its mark stays.
	marked := min(bannerNameCells, bannerRoomCells-sanitize.StringWidth(g.lock+mark+g.ell))
	left := !r.people.Known || len(r.people.Others) == 0 || r.people.More > 0
	parts := peopleParts(r.people, func(o client.Person) string {
		name, id := sanitize.IdentBanner(o.Name).String(), sanitize.IdentBanner(o.UserID)
		n := sanitize.Name(name, id.String())
		byID, lost := !sanitize.Visible(name), lostInBanner(o.UserID)
		if byID && !sanitize.Visible(id.String()) {
			if lost {
				return n.String() + mark
			}
			return n.String()
		}
		left = true
		// The raw ID: one that lost a character is not the name it now reads as.
		follows := memberIDFollows(n, o.UserID, owners) ||
			!byID && !isOwnID(n, o.UserID) && taken(name, o.UserID)
		switch {
		case follows && lost:
			return bannerNameAndID(n, id, marked, g.ell) + mark
		case follows:
			return bannerNameAndID(n, id, bannerNameCells, g.ell)
		case byID && lost:
			return cutCells(n, marked, g.ell).String() + mark
		}
		return n.String()
	})
	if !left {
		return nil
	}
	return parts
}

// takenInBanner is the rule of whether another user than id has name, as a
// banner shows both (B15): one of server i's people index, or an author that
// room's pane tells apart. Those are walked here, once, not for each name.
func (m *Shell) takenInBanner(i int, room string) func(name, id string) bool {
	idx, p := m.peopleOf(i), m.panes[roomRef{i, room}]
	owners := p.bannerOwners()
	return func(name, id string) bool {
		return idx.NameTakenInBanner(name, id) || p.nameOwned(name, id) || p != nil && p.ownedIn(owners, name, id)
	}
}

// bannerNameAndID is the name n followed by (@id) in cells cells:
// the ID gets what the name leaves, bannerIDCells at the least, and the name
// is cut for it, so that the ID stays (B14).
func bannerNameAndID(n, id sanitize.Safe, cells int, ell string) string {
	room := cells - sanitize.StringWidth(" (@)")
	id = cutCells(id, max(room-n.Width(), bannerIDCells), ell)
	return withID(cutCells(n, room-id.Width(), ell), id.String()).String()
}

// lostInBanner reports whether id, a user_id or a room_id, holds a character
// that a banner leaves out: it then carries the look-alike mark (B15).
func lostInBanner(id string) bool { return strings.ContainsAny(id, notify.Reserved) }

// bannerServer is server i's name as nameIn names it, without what a
// banner may not hold, and with the mode's ellipsis.
func (m *Shell) bannerServer(i int) string {
	s := m.servers[i]
	g := m.glyphs()
	if s.titled() {
		return cutCells(sanitize.IdentBanner(s.title), bannerServerCells, g.ell).String()
	}
	name := s.nameIn(bannerServerCells).String()
	if m.opts.ASCII && strings.Contains(name, unicodeShell.ell) {
		short := s.nameIn(bannerServerCells - len(g.ell) + 1).String()
		name = strings.ReplaceAll(short, unicodeShell.ell, g.ell)
	}
	return without(name, notify.Reserved)
}

// bannerBody says why (B12): the first of why that matches, or for what a
// recovery or a join brought, how many of each for the room (M4.5c, B3).
func (m *Shell) bannerBody(i int, ev client.Notify, why client.NotifyWhy) string {
	if ev.Missed {
		body := missedCounts(ev, m.triggers(ev.Muted)).words(", ")
		if !ev.FirstLoad {
			body += " while disconnected"
		}
		return body
	}
	// N208: of an edit, the message's author; who saved it is not told.
	sender := m.bannerSender(i, ev)
	switch {
	case why&client.WhyMention != 0:
		return sender + " mentioned you"
	case why&client.WhyReply != 0:
		return sender + " replied to you"
	case why&client.WhyPrivate != 0:
		return "Private message from " + sender
	}
	return "New message from " + sender
}

// missedCounts are what a recovery or a join brought, each message once,
// by chosen, the triggers that send a banner (M4.5c, B4): a mention, else a
// message of a private room, else one of a joined room. With mentions not
// chosen, a mention counts as the kind its room gives. A missed reply is no
// kind of its own (N100). The kinds are not ev.Why's: that one is of the
// room's net counts, and lacks a kind where as many unread messages were
// deleted meanwhile as came (found by the code review).
func missedCounts(ev client.Notify, chosen client.NotifyWhy) statusCounts {
	var c statusCounts
	rest := ev.Messages
	if chosen&client.WhyMention != 0 {
		c.mentions, rest = ev.Mentions, ev.Others
	}
	switch {
	case ev.Private && chosen&client.WhyPrivate != 0:
		c.private = rest
	case chosen&client.WhyJoined != 0:
		c.other = rest
	}
	return c
}

// bannerSender is who wrote, named as the message pane names an author
// (shownAuthor; B14, N86): the name, followed by the ID where the pane has
// it; `@user_id` where nothing is left of the name; a system identity by its
// ID alone. What a banner may not hold goes before names are compared and
// cut (B15). `someone` where the message names no sender, or nothing is left
// of an ID that must show.
func (m *Shell) bannerSender(i int, ev client.Notify) string {
	const nobody = "someone"
	if ev.UserID == "" {
		return nobody
	}
	ell := m.glyphs().ell
	name, id := sanitize.IdentBanner(ev.Name), sanitize.IdentBanner(ev.UserID)
	// The raw ID: one that lost a character is not the name it now reads as.
	n, _, add := shownAuthor(&proto.User{UserID: ev.UserID, Name: proto.Some(name.String())},
		m.takenInBanner(i, ev.RoomID)(name.String(), ev.UserID))
	noName := !strings.HasPrefix(ev.UserID, "~") && m.nothingLeft(name.String())
	if !noName && !add && !isOwnID(n, ev.UserID) {
		return cutCells(n, bannerNameCells, ell).String()
	}
	if m.nothingLeft(id.String()) {
		return nobody
	}
	var s string
	switch {
	case noName:
		s = "@" + cutCells(id, bannerNameCells-1, ell).String()
	case add:
		s = bannerNameAndID(n, id, bannerNameCells, ell)
	default: // a system identity, or a name that is the ID
		s = cutCells(id, bannerNameCells, ell).String()
	}
	if m.peopleOf(i).HeldLike(ev.UserID) != "" || !sanitize.IdentUnchanged(ev.UserID) || lostInBanner(ev.UserID) {
		s += m.idMark()
	}
	return s
}

// nothingLeft reports whether s, a name with characters taken out, names
// nothing: it shows nothing, or is a #, an @ or a lock alone (B15).
func (m *Shell) nothingLeft(s string) bool {
	s = strings.TrimSpace(s)
	return !sanitize.Visible(s) || s == "#" || s == "@" || s == strings.TrimSpace(m.glyphs().lock)
}

// without is s without the characters of drop.
func without(s, drop string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(drop, r) {
			return -1
		}
		return r
	}, s)
}
