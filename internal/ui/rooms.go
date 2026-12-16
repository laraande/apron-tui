package ui

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// The rooms of the sidebar and the switcher (docs/DESIGN.md §8.4; slice
// M2.2c, the mockup's agreed options): each server's joined rooms, from
// its session's events, in one order across servers: servers in
// servers.toml order, rooms alphabetically, threads under their room. The
// first nine rows are numbered. Which room is current, and the rooms
// visited before it, are the shell's.

// room is one joined room of a server. Its strings are raw server data,
// drawn only through sanitize.
type room struct {
	id, title, parent string
	private           bool
	// tracked: the session recovers it (client.Room.Tracked). Until it has
	// recovered once, or its recovery failed (ready), the sidebar shows …
	// in place of a count (docs/DESIGN.md §4.5). Every other room is
	// direct (§6.3: a thread never opened, a room learned from a message,
	// any room without history): nothing more to learn.
	tracked, ready bool
	// failed: its last recovery failed. The session reports a failure
	// once, until a recovery completes, so a new identity does not bring
	// its … back.
	failed bool
	// people: an untitled top-level private room is named after its
	// members (N85); nil for every other room.
	people *client.People
	pname  sanitize.Safe // its name from people, worked out by namePeople
	key    string        // the sort key (sortKey)
	// read is its read cursor and unread counts (unread.go).
	read readState
	// changed: a joined thread that is not open has news since its saved
	// position (client.ThreadChanged, the sidebar's ◦; slice M3.1a). The
	// session decides it; it comes back with each rebuilt row.
	changed bool
}

// roomRef names a room: the server's index and the room_id.
type roomRef struct {
	srv int
	id  string
}

// maxRecent is how many visited rooms the shell remembers for the
// switcher's empty query.
const maxRecent = 64

// name is the room's name as shown: its title, or its room_id when the
// title is absent or shows nothing (§3.4, §4.2); but an untitled top-level
// private room is named after its people, as the web client does (N85).
func (r *room) name() sanitize.Safe {
	if t := sanitize.Ident(r.title); t.Width() > 0 {
		return t
	}
	if r.people != nil {
		if r.pname.Width() > 0 {
			return r.pname
		}
		return peopleName(r.people, nil)
	}
	return sanitize.Ident(r.id)
}

// peopleName is the name of a room named after its people (N85), the web
// client's rule: the names of the members other than you, sorted and
// joined with ", "; "You" when no one else is left; "Private room" while
// the members are not known; "+N" for the members a truncated list left
// out. A name with nothing visible shows the user_id (sanitize.Name). A
// name that owners holds for another user_id too (§3.3.1 MUST: another
// member, one of another such room, or you; N86), or that starts as an id
// or a room would (@, #, ~, also their look-alikes), shows
// "Name (@user_id)" (found by the reviews). Without owners, only the
// room's own members are compared.
func peopleName(p *client.People, owners map[string]map[string]bool) sanitize.Safe {
	if !p.Known {
		return sanitize.Ident("Private room")
	}
	if len(p.Others) == 0 && p.More == 0 {
		return sanitize.Ident("You")
	}
	if owners == nil {
		owners = map[string]map[string]bool{}
		addOwners(owners, p)
	}
	shown := make([]string, len(p.Others))
	for i, o := range p.Others {
		shown[i] = sanitize.Name(o.Name, o.UserID).String()
		if k := sanitize.Key(shown[i]); len(owners[k]) > 1 || strings.IndexAny(k, "@#~") == 0 {
			shown[i] += " (@" + sanitize.Ident(o.UserID).String() + ")"
		}
	}
	slices.SortFunc(shown, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	})
	if p.More > 0 {
		shown = append(shown, "+"+strconv.Itoa(p.More))
	}
	return sanitize.Ident(strings.Join(shown, ", "))
}

// addOwners notes, under each shown name's key, the user_ids that have it.
func addOwners(owners map[string]map[string]bool, p *client.People) {
	for _, o := range p.Others {
		k := sanitize.Key(sanitize.Name(o.Name, o.UserID).String())
		if owners[k] == nil {
			owners[k] = map[string]bool{}
		}
		owners[k][o.UserID] = true
	}
}

// namePeople works out the names of s's rooms named after their people
// (N85), together: a name shared by two user_ids anywhere among them, or
// with you, is told apart (§3.3.1, N86). Their sort keys follow.
func (s *server) namePeople() {
	owners := map[string]map[string]bool{}
	var named []*room
	for _, r := range s.rooms {
		if r.people != nil && sanitize.Ident(r.title).Width() == 0 {
			addOwners(owners, r.people)
			named = append(named, r)
		}
	}
	if s.youID != "" {
		addOwners(owners, &client.People{Others: []client.Person{{UserID: s.youID, Name: s.youName}}})
	}
	for _, r := range named {
		r.pname = peopleName(r.people, owners)
		r.key = sortKey(r)
	}
}

// label is the room's name in the sidebar and the header: #name, or for a
// private room the lock and the name; a thread's name is its own.
func (r *room) label(g glyphs, thread bool) sanitize.Safe {
	switch {
	case r.private:
		// A title that starts with the muted mark would pass for a muted
		// room: the mark goes (slice M2.2h3), and a lock with it, in any
		// order (found by the re-check of the M2.2h3 fixes).
		n := unprefixed(r.name().String())
		if n == "" {
			n = r.id
		}
		return sanitize.Ident(g.lock + n)
	case thread:
		// A public thread has no # in front, so a title that starts with
		// a lock would pass for a private thread: the lock goes (found by
		// the M2.2c security review); and the muted mark, both together
		// (found by the M2.2h3 security review: "🔕🔒 x" lost only its
		// 🔕).
		if n := unprefixed(r.name().String()); n != "" {
			return sanitize.Ident(n)
		}
		return sanitize.Ident(r.id)
	}
	// N82: a title that starts with # gets no second one.
	if n := r.name().String(); strings.HasPrefix(n, "#") {
		return r.name()
	}
	return sanitize.Ident("#" + r.name().String())
}

// unlocked is name without the locks and spaces at its start: the lock
// glyphs of both modes, the other lock emoji, and variation selectors.
func unlocked(name string) string {
	for {
		n := strings.TrimLeft(name, " \U0001F510\U0001F50F\U0001F512\U0001F513\uFE0F\uFE0E")
		n = strings.TrimPrefix(n, strings.TrimSpace(asciiShell.lock))
		if n == name {
			return n
		}
		name = n
	}
}

// unmarked is name without the muted marks of both modes and spaces at
// its start (slice M2.2h3), as unlocked.
func unmarked(name string) string {
	for {
		n := strings.TrimLeft(name, " \U0001F515\uFE0F\uFE0E")
		n = strings.TrimPrefix(n, strings.TrimSpace(asciiShell.muted))
		if n == name {
			return n
		}
		name = n
	}
}

// unprefixed is name without the locks and the muted marks at its start,
// in any order (a public thread's title: neither may be forged).
func unprefixed(name string) string {
	for {
		n := unmarked(unlocked(name))
		if n == name {
			return n
		}
		name = n
	}
}

// sortKey orders rooms by the name shown, case and a leading # ignored,
// then by room_id (docs/DESIGN.md §8.4). A leading lock is ignored for
// every room: a public thread is shown without it, and one whose title is
// only locks by its room_id (found by the M2.2c hand check).
func sortKey(r *room) string {
	n := strings.TrimPrefix(r.name().String(), "#")
	if !r.private {
		n = unprefixed(n)
		if n == "" {
			n = r.id
		}
	}
	return strings.ToLower(n) + "\x00" + r.id
}

// newRoom is c as a room; the session says whether it tracks it.
func newRoom(c client.Room) *room {
	r := &room{id: c.ID, title: c.Title, parent: c.Parent, private: c.Private, tracked: c.Tracked, people: c.People}
	r.key = sortKey(r)
	return r
}

// learns reports whether s's rooms are learned from messages (§3.4,
// docs/DESIGN.md §8.4 fallback): the latest server frame has no rooms, or
// the connection went live without a listing (N62).
func (s *server) learns() bool { return !s.hasRooms || (s.live && !s.listed) }

// untrackAll marks every room of s direct: the session recovers none of
// them now, so none shows ….
func (s *server) untrackAll() {
	for _, r := range s.rooms {
		r.tracked = false
	}
}

// forgetRecovered brings back the … of every tracked room: for a new
// identity, what it shows is worked out again (docs/DESIGN.md §5.7).
func (s *server) forgetRecovered() {
	for _, r := range s.rooms {
		r.ready = r.failed
		r.read = readState{} // the session forgot the account's cursors
		// M3.1a: and its threads' marks; a new session sends only the
		// marks it sets (found by the code review).
		r.changed = false
	}
}

// The steps of the sidebar's rooms for a session event of server i
// (events.go). Those that report a bool report whether the rooms may have
// changed.

// roomsUpdated applies a change to s's joined rooms.
func (s *server) roomsUpdated(ev client.RoomsUpdated) bool {
	for _, c := range slices.Concat(ev.Joined, ev.Updated) {
		o := s.rooms[c.ID]
		if o == nil && !slices.Contains(ev.Joined, c) {
			continue // an update of a room not joined
		}
		r := newRoom(c)
		if o != nil {
			r.ready, r.failed, r.read, r.changed = o.ready, o.failed, o.read, o.changed
		}
		s.addRoom(r)
	}
	for _, id := range ev.Left {
		delete(s.rooms, id)
	}
	return true
}

// roomRecovered marks a room of s recovered.
func (s *server) roomRecovered(ev client.RoomRecovered) bool {
	if r := s.rooms[ev.RoomID]; r != nil {
		r.failed = false
		if !r.ready {
			r.ready = true
			return true
		}
	}
	return false
}

// roomRecovery marks a room of s whose recovery failed.
func (s *server) roomRecovery(ev client.RoomRecovery) bool {
	// A room whose recovery failed shows no … : its failed mark comes
	// with the pane's state rows and the counts (M2.2e, M2.2f).
	if r := s.rooms[ev.RoomID]; r != nil && ev.Phase == client.PhaseFailed {
		r.failed = true
		if !r.ready {
			r.ready = true
			return true
		}
	}
	return false
}

// roomLearned adds the room of a message, on a server that learns its
// rooms from messages.
func (s *server) roomLearned(ev client.MessageApplied) bool {
	id := ev.Message.RoomID
	if s.learns() && ev.Change != client.ChangeNotice && proto.ValidOpaqueID(id) && s.rooms[id] == nil {
		s.addRoom(newRoom(client.Room{ID: id, Title: ev.RoomTitle}))
		return true
	}
	return false
}

// roomsFrame applies a server frame to s's rooms.
func (s *server) roomsFrame(ev client.ServerChanged) {
	// A later server frame can remove history (P-M3): no room is
	// recovered then. One that adds it tracks rooms at the next
	// listing, which says so.
	s.hasRooms = ev.Server.HasCapability("rooms")
	if !ev.Server.HasCapability("history") {
		s.untrackAll()
	}
}

// roomsIdentity applies a new identity of server i to its rooms and its
// input history.
func (m *Shell) roomsIdentity(i int, ev client.IdentityChanged) {
	s := &m.servers[i]
	if !ev.SameAccount {
		s.forgetRecovered()
	} else {
		// N70 (B15): the same account under a new user_id keeps its
		// input history, as its read positions (state.go).
		m.history.moveUser(s.addr, ev.Previous, ev.You.UserID)
	}
	s.you(ev.You)
	m.loadState(i)
}

// roomsListed applies a listing of s's rooms, and reports whether the
// rooms changed.
func (s *server) roomsListed(ev client.RoomsListed) bool {
	if ev.Partial {
		// N6: rooms found without rooms; more may come.
		for _, c := range ev.Joined {
			if s.rooms[c.ID] == nil {
				s.addRoom(newRoom(c))
			}
		}
		return len(ev.Joined) > 0
	}
	// A full listing replaces the rooms (docs/DESIGN.md §5.2 step 6);
	// a room that recovered once keeps its mark.
	old := s.rooms
	s.rooms, s.listed = map[string]*room{}, true
	for _, c := range ev.Joined {
		r := newRoom(c)
		if o := old[c.ID]; o != nil {
			r.ready, r.failed, r.read, r.changed = o.ready, o.failed, o.read, o.changed
		}
		s.addRoom(r)
	}
	return true
}

// roomsSignedIn applies a sign-in of server i to its rooms and its input
// history.
func (m *Shell) roomsSignedIn(i int, ev client.SignedIn) {
	s := &m.servers[i]
	if ev.Previous != "" && ev.Previous != ev.You.UserID {
		s.forgetRecovered()
	}
	if ev.NewIdentity && !ev.TokenIssued && ev.Previous != "" {
		// B15: a guest without a token is new at each connection; the
		// input history follows the person at this terminal.
		m.history.moveUser(s.addr, ev.Previous, ev.You.UserID)
	}
	s.you(ev.You)
	s.noSave = ev.NewIdentity && !ev.TokenIssued
	m.loadState(i)
}

// roomsState applies a new connection state of server i to its rooms,
// and reports whether the rooms changed.
func (m *Shell) roomsState(i int, ev client.StateChanged) bool {
	s := &m.servers[i]
	s.live = ev.State == client.Live
	switch ev.State {
	case client.Live:
		m.restoreEnds(i)
		if !s.listed {
			// No listing on this connection: the session tracks no
			// room now (docs/DESIGN.md §5.2, N62).
			s.untrackAll()
		}
	case client.Listing:
	case client.SignedOut:
		s.listed = false
		if errors.Is(ev.Err, client.ErrAccountRemoved) {
			// N94: the server removed the account and forgot its
			// records (§3.3.3); its input history here goes too.
			m.history.drop(s.addr, s.youID)
		}
		if len(s.rooms) > 0 {
			s.rooms = nil
			return true
		}
	default:
		// A new connection lists again.
		s.listed = false
	}
	return false
}

// you notes your user_id and name, which a room's people are compared
// with (N86).
func (s *server) you(u proto.User) {
	name, _ := u.Name.Get()
	s.youID, s.youName = u.UserID, name
}

func (s *server) addRoom(r *room) {
	if s.rooms == nil {
		s.rooms = map[string]*room{}
	}
	s.rooms[r.id] = r
}

// sideRow is one room of the order: a room, or a thread under its room.
type sideRow struct {
	ref    roomRef
	thread bool // listed under its parent
}

// reorder builds the order of every server's rooms (docs/DESIGN.md §8.4),
// and keeps the current room valid: when it is gone, the first room is
// current.
func (m *Shell) reorder() {
	m.order = m.order[:0]
	for i := range m.servers {
		s := &m.servers[i]
		var tops []*room
		kids := map[string][]*room{}
		for _, r := range s.rooms {
			// N80: a thread goes under its parent when the parent is a joined
			// room that is not itself a thread; otherwise it is listed as
			// a room.
			if p := s.rooms[r.parent]; r.parent != "" && p != nil && p.parent == "" {
				kids[r.parent] = append(kids[r.parent], r)
			} else {
				tops = append(tops, r)
			}
		}
		byKey := func(a, b *room) int { return cmp.Compare(a.key, b.key) }
		slices.SortFunc(tops, byKey)
		for _, r := range tops {
			m.order = append(m.order, sideRow{ref: roomRef{i, r.id}})
			ks := kids[r.id]
			slices.SortFunc(ks, byKey)
			for _, k := range ks {
				m.order = append(m.order, sideRow{ref: roomRef{i, k.id}, thread: true})
			}
		}
	}
	// Until the user moves, the current room is the first row, whichever
	// server lists first; a current room that goes makes the first row
	// current (docs/DESIGN.md §8.4).
	if !m.moved || m.roomOf(m.cur) == nil {
		m.cur = roomRef{}
		switch {
		case !m.moved && m.roomOf(m.restore) != nil:
			// The last run's room (docs/DESIGN.md §8.4; slice M2.2f3).
			m.cur = m.restore
		case len(m.order) > 0:
			m.cur = m.order[0].ref
		}
	}
}

// roomOf is the room ref names; nil when there is none.
func (m *Shell) roomOf(ref roomRef) *room {
	if ref.srv < 0 || ref.srv >= len(m.servers) || ref.id == "" {
		return nil
	}
	return m.servers[ref.srv].rooms[ref.id]
}

// index is ref's position in the order; -1 when it is not in it.
func (m *Shell) index(ref roomRef) int {
	return slices.IndexFunc(m.order, func(r sideRow) bool { return r.ref == ref })
}

// numberAt is the number of row k of the order, 1–9 for the first nine
// rows; 0 for none (agreed on the M2.2c mockup).
func numberAt(k int) int {
	if k >= 0 && k < 9 {
		return k + 1
	}
	return 0
}

// goTo makes ref the current room, remembering the room it leaves: the
// user moved.
func (m *Shell) goTo(ref roomRef) {
	if m.roomOf(ref) == nil {
		return
	}
	m.moved = true
	if ref == m.cur {
		return
	}
	m.following = false // B8: the view is the user's (signin.go)
	if m.roomOf(m.cur) != nil {
		m.recent = slices.DeleteFunc(m.recent, func(r roomRef) bool { return r == m.cur || r == ref })
		m.recent = slices.Insert(m.recent, 0, m.cur)
		m.recent = m.recent[:min(len(m.recent), maxRecent)]
	}
	m.cur = ref
}

// step goes to the next (d = 1) or previous (d = -1) room of the order,
// wrapping around.
func (m *Shell) step(d int) {
	n := len(m.order)
	if n == 0 {
		return
	}
	i := m.index(m.cur)
	if i < 0 {
		i = 0
	} else {
		i = (i + d + n) % n
	}
	m.goTo(m.order[i].ref)
}

// fullName is a room's name outside the sidebar: a thread with its room,
// #room › thread.
func (m *Shell) fullName(row sideRow) sanitize.Safe {
	g := m.glyphs()
	r := m.roomOf(row.ref)
	if !row.thread {
		return r.label(g, false)
	}
	p := m.roomOf(roomRef{row.ref.srv, r.parent})
	return sanitize.Ident(p.label(g, false).String() + g.sub + r.label(g, true).String())
}

// rowOfRef is the order's row of ref, and whether it is there.
func (m *Shell) rowOfRef(ref roomRef) (sideRow, bool) {
	if i := m.index(ref); i >= 0 {
		return m.order[i], true
	}
	return sideRow{}, false
}
