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
// its session's RoomList, in one order across servers: servers in
// servers.toml order, rooms alphabetically, threads under their room. The
// first nine rows are numbered. Which room is current, and the rooms
// visited before it, are the shell's.

// room is one joined room of a server. Its strings are raw server data,
// drawn only through sanitize.
type room struct {
	id, title, parent string
	// desc is the description (slice M3.2a3), raw: only /topic reads it.
	desc    string
	private bool
	// tracked: the session recovers it (client.Room.Tracked). Until it is
	// ready (client.RoomRow: recovered once since the account signed in and
	// since it became tracked, or its recovery failed), the sidebar shows …
	// in place of a count (docs/DESIGN.md §4.5). Every other room is direct
	// (§6.3: a thread never opened, a room learned from a message, any room
	// without history): nothing more to learn.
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
	// position (client.RoomRow.Changed, the sidebar's ◦; slice M3.1a).
	// The session decides it.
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

// byPeople reports whether the room is named after its people (name).
func (r *room) byPeople() bool {
	return r.people != nil && sanitize.Ident(r.title).Width() == 0
}

// peopleName is the name of a room named after its people (N85), the web
// client's rule: the names of the members other than you, sorted and
// joined with ", "; "You" when no one else is left; "Private room" while
// the members are not known; "+N" for how many more the room has than the
// members held, you among them (People.More, N35). A name with nothing visible
// shows the user_id (sanitize.Name). A name that owners holds for another user_id too, as that user's name or ID
// (§3.3.1 MUST: another member, one of another such room, or you; N86), or
// that starts as an id or a room would (@, #, ~, also their look-alikes),
// shows "Name (@user_id)" (found by the reviews). A member shown by their
// own ID gets it repeated only when another one is shown by a name, or by an
// ID, with the same key (sharesShown): not for one whose ID alone looks like
// theirs. A name and its ID are cut as an author's are (nameAndID), then the
// whole as any name. Without owners, only the room's own members are
// compared.
func peopleName(p *client.People, owners map[string]map[string]bool) sanitize.Safe {
	if owners == nil {
		owners = map[string]map[string]bool{}
		addOwners(owners, p.Others...)
	}
	return joinPeople(p, func(o client.Person) string {
		n := sanitize.Name(o.Name, o.UserID)
		if memberIDFollows(n, o.UserID, owners) {
			n = nameAndID(n, o.UserID)
		}
		return n.String()
	})
}

// memberIDFollows reports whether the user_id follows the shown name n of
// the member id in a room's name (peopleName).
func memberIDFollows(n sanitize.Safe, id string, owners map[string]map[string]bool) bool {
	k := sanitize.Key(n.String())
	twin := len(owners[k]) > 1
	if twin && isOwnID(n, id) {
		twin = sharesShown(owners[k])
	}
	return twin || strings.IndexAny(k, "@#~") == 0
}

// joinPeople is peopleName with each member named by name.
func joinPeople(p *client.People, name func(client.Person) string) sanitize.Safe {
	return sanitize.Ident(strings.Join(peopleParts(p, name), ", "))
}

// peopleParts are the parts of a room's name that joinPeople joins, one at
// the least.
func peopleParts(p *client.People, name func(client.Person) string) []string {
	if !p.Known {
		return []string{"Private room"}
	}
	if len(p.Others) == 0 && p.More == 0 {
		return []string{"You"}
	}
	shown := make([]string, len(p.Others))
	for i, o := range p.Others {
		shown[i] = name(o)
	}
	slices.SortFunc(shown, func(a, b string) int {
		return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
	})
	if p.More > 0 {
		shown = append(shown, "+"+strconv.Itoa(p.More))
	}
	return shown
}

// sharesShown reports whether two or more of a key's owners (addOwners) are
// shown by it. It stops at the second: every member shown by one key asks
// this of the same owners.
func sharesShown(ids map[string]bool) bool {
	n := 0
	for _, shown := range ids {
		if shown {
			if n++; n > 1 {
				return true
			}
		}
	}
	return false
}

// addOwners notes each user_id under the collision keys of its shown name
// and of itself, so that a name which is another's user_id is told apart
// (docs/DESIGN.md §4.3, N86). A user whose two keys are equal is one owner.
// The value is whether the key is the shown name's, not the ID's alone.
func addOwners(owners map[string]map[string]bool, others ...client.Person) {
	for _, o := range others {
		addOwner(owners, o.UserID, o)
	}
}

// addOwner is addOwners for one user, noted as owner: the pane's owners are
// accounts, so an earlier user_id's keys are the newest one's (N87).
func addOwner(owners map[string]map[string]bool, owner string, o client.Person) {
	ownKeys(owners, owner, sanitize.NameKey(o.Name, o.UserID), sanitize.Key(o.UserID))
}

// ownKeys is addOwner for the collision keys of a user's shown name and of
// their user_id.
func ownKeys(owners map[string]map[string]bool, owner, name, id string) {
	note := func(k string, shown bool) {
		if owners[k] == nil {
			owners[k] = map[string]bool{}
		}
		owners[k][owner] = owners[k][owner] || shown
	}
	note(name, true)
	note(id, false)
}

// namePeople works out the names of s's rooms named after their people
// (N85), together: a name shared by two user_ids anywhere among them, or
// with you, or that is another's user_id, is told apart (§3.3.1, N86).
// Their sort keys follow.
func (s *server) namePeople() {
	owners := map[string]map[string]bool{}
	var named []*room
	for _, r := range s.rooms {
		if r.byPeople() {
			addOwners(owners, r.people.Others...)
			named = append(named, r)
		}
	}
	if s.youID != "" {
		addOwners(owners, client.Person{UserID: s.youID, Name: s.youName})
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

// labelIsID reports whether label shows the room_id: for want of a name, or
// of one with more than the marks that label takes away.
func (r *room) labelIsID(thread bool) bool {
	if r.people == nil && sanitize.Ident(r.title).Width() == 0 {
		return true
	}
	return (r.private || thread) && unprefixed(r.name().String()) == ""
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
	r := &room{id: c.ID, title: c.Title, desc: c.Description, parent: c.Parent, private: c.Private, tracked: c.Tracked, people: c.People}
	r.key = sortKey(r)
	return r
}

// forgetReads forgets the read state of every room: the session forgot
// the account's cursors (docs/DESIGN.md §5.7). The rooms' … and marks
// are the session's: its RoomList or RoomMarks before SignedIn or
// IdentityChanged says them.
func (s *server) forgetReads() {
	for _, r := range s.rooms {
		r.read = readState{}
	}
}

// forgetRecovered is forgetReads, and brings back the … of every tracked
// room and drops the threads' marks, as a session does for another
// account (client sidebar.newAccount): for a new session that adopts
// nothing (dropOtherUsers), which connect seeds with these rows.
func (s *server) forgetRecovered() {
	s.forgetReads()
	for _, r := range s.rooms {
		r.ready = r.failed
		// M3.1a: a new session sends only the marks it sets (found by
		// the code review).
		r.changed = false
	}
}

// The steps of the sidebar's rooms for a session event of server i
// (events.go).

// roomsList puts the rooms of s's RoomList in place: the session decides
// them (docs/DESIGN.md §3); each room keeps its read state, which is the
// shell's (unread.go). A room whose name and place did not change is
// kept as it is, its sort key too: a RoomList comes for each room that
// comes or changes, and working out every name again for each would cost
// the square of the rooms (found by the second code review).
func (s *server) roomsList(ev client.RoomList) {
	old := s.rooms
	s.rooms, s.listed = nil, ev.Listed
	for _, c := range ev.Rooms {
		r := old[c.ID]
		if r == nil || !sameName(r, c.Room) {
			r = newRoom(c.Room)
			if o := old[c.ID]; o != nil {
				r.read = o.read
			}
		}
		r.tracked, r.ready, r.failed, r.changed = c.Tracked, c.Ready, c.Failed, c.Changed
		s.addRoom(r)
		delete(s.unlisted, c.ID) // M3.10i B20: it has its row now
	}
}

// roomsMarks sets the marks of the rows ev names, and nothing else; a row
// s does not have is ignored.
func (s *server) roomsMarks(ev client.RoomMarks) {
	for _, c := range ev.Rooms {
		if r := s.rooms[c.ID]; r != nil {
			r.ready, r.failed, r.changed = c.Ready, c.Failed, c.Changed
		}
	}
}

// sameName reports whether r already holds what c says of its name and
// place, so its sort key stands. People are the same only as the same
// pointer: a session makes them anew when they change.
func sameName(r *room, c client.Room) bool {
	return r.title == c.Title && r.desc == c.Description && r.parent == c.Parent && r.private == c.Private && r.people == c.People
}

// roomList is s's rooms as the RoomList they were drawn from, sorted by
// room_id: what a new session of s is seeded with (connect).
func (s *server) roomList() client.RoomList {
	rl := client.RoomList{Listed: s.listed, Rooms: make([]client.RoomRow, 0, len(s.rooms))}
	for _, r := range s.rooms {
		rl.Rooms = append(rl.Rooms, client.RoomRow{
			Room:  client.Room{ID: r.id, Title: r.title, Description: r.desc, Parent: r.parent, Private: r.private, Tracked: r.tracked, People: r.people},
			Ready: r.ready, Failed: r.failed, Changed: r.changed,
		})
	}
	slices.SortFunc(rl.Rooms, func(a, b client.RoomRow) int { return strings.Compare(a.ID, b.ID) })
	return rl
}

// roomsFrame applies a server frame to s's rooms: whether it has rooms.
func (s *server) roomsFrame(ev client.ServerChanged) {
	s.hasRooms = ev.Server.HasCapability("rooms")
}

// roomsIdentity applies a new identity of server i to its rooms and its
// input history.
func (m *Shell) roomsIdentity(i int, ev client.IdentityChanged) {
	s := &m.servers[i]
	if !ev.SameAccount {
		s.forgetReads()
	} else {
		// N70 (B15): the same account under a new user_id keeps its
		// input history, as its read positions (state.go).
		m.history.moveUser(s.addr, ev.Previous, ev.You.UserID)
		m.renameFiles(i, ev.Previous, ev.You.UserID) // M4.2b1, B12
	}
	s.you(ev.You)
	m.loadState(i)
}

// roomsSignedIn applies a sign-in of server i to its rooms and its input
// history.
func (m *Shell) roomsSignedIn(i int, ev client.SignedIn) {
	s := &m.servers[i]
	if ev.AnotherAccount() {
		s.forgetReads()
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

// roomsState applies a new connection state of server i to its rooms.
// The RoomList or RoomMarks before it says what it changed of them.
func (m *Shell) roomsState(i int, ev client.StateChanged) {
	s := &m.servers[i]
	s.live = ev.State == client.Live
	switch ev.State {
	case client.Live:
		m.restoreEnds(i)
	case client.SignedOut:
		if errors.Is(ev.Err, client.ErrAccountRemoved) {
			// N94: the server removed the account and forgot its
			// records (§3.3.3); its input history here goes too.
			m.history.drop(s.addr, s.youID)
		}
	}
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
	open   bool // open to read, not joined (openread.go)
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
		m.orderOpen(i)
	}
	// Until the user moves, the current room is the first row, whichever
	// server lists first; a current room that goes makes the first row
	// current (docs/DESIGN.md §8.4).
	if !m.moved || m.viewRoom(m.cur) == nil {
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

// orderOpen puts the row of the room open to read into server i's rows,
// the last of the order (slice M3.10i, B14): a thread under its joined
// room, after that room's joined threads; any other after the server's
// last joined row. A room you joined meanwhile is no open room any more.
func (m *Shell) orderOpen(i int) {
	p := m.peek
	if p == nil || p.ref.srv != i {
		return
	}
	s := &m.servers[i]
	if s.rooms[p.ref.id] != nil {
		m.dropReadNote(p)
		m.dropJoining(p)
		m.peek = nil // joined: its row, its pane and draft stay
		return
	}
	row := sideRow{ref: p.ref, open: true}
	at := len(m.order)
	if parent := s.rooms[p.room.parent]; p.room.parent != "" && parent != nil && parent.parent == "" {
		row.thread = true
		if k := m.index(roomRef{i, parent.id}); k >= 0 {
			for at = k + 1; at < len(m.order) && m.order[at].thread; at++ {
			}
		}
	}
	m.order = slices.Insert(m.order, at, row)
}

// numberOf is the number of row k of the order: its place among the joined
// rows, 1–9 for the first nine; 0 for none, as the row open to read.
func (m *Shell) numberOf(k int) int {
	if m.order[k].open {
		return 0
	}
	n := k
	for _, r := range m.order[:k] {
		if r.open {
			n--
		}
	}
	return numberAt(n)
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
	if m.viewRoom(ref) == nil {
		return
	}
	m.moved = true
	if ref == m.cur {
		return
	}
	m.userMoved() // B8: the view is the user's (signin.go)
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
// #room › thread, cut as threadUnder says.
func (m *Shell) fullName(row sideRow) sanitize.Safe {
	return m.nameOf(row.ref.srv, m.viewRoom(row.ref), row.thread)
}

// nameOf is room r of server i's name as fullName draws it, a thread's
// with its room: also for a copy of r with another title (M3.2a3, B4).
func (m *Shell) nameOf(i int, r *room, thread bool) sanitize.Safe {
	if !thread {
		return r.label(m.glyphs(), false)
	}
	return m.threadNames(i, r.parent)(r)
}

// threadNames is how the threads of room parent of server i are named, each
// with its room. The room's label is worked out once: a caller that names
// many threads calls this once for them.
func (m *Shell) threadNames(i int, parent string) func(*room) sanitize.Safe {
	g := m.glyphs()
	p := m.roomOf(roomRef{i, parent})
	if p == nil {
		// reorder makes a row a thread only with its parent held; were
		// the parent gone, the room's own name is drawn.
		return func(r *room) sanitize.Safe { return r.label(g, false) }
	}
	under := p.label(g, false)
	return func(r *room) sanitize.Safe { return threadUnder(g, under, r.label(g, true)) }
}

// minParentW is the least threadUnder cuts the room's part to, in cells.
const minParentW = 24

// threadUnder is a thread's full name: its room's label parent and its own
// label thread, joined. Where both pass sanitize.MaxIdentWidth cells the
// room's part is cut first, to minParentW cells at the least, so the
// thread still shows; only then the end (docs/briefs/M3.7a1.md, B5). A
// room's label of very many bytes in few cells can still push the thread
// out: Ident's byte bound cuts the end (a known gap: docs/DESIGN.md §9.10).
func threadUnder(g glyphs, parent, thread sanitize.Safe) sanitize.Safe {
	parent = cutCells(parent, parentCells(g, thread.Width(), sanitize.MaxIdentWidth, minParentW), g.ell)
	return sanitize.Ident(parent.String() + g.sub + thread.String())
}

// parentCells is the cells of the room's part before a thread's part of
// thread cells, where both with their separator share cells: what the
// thread leaves, least at the least.
func parentCells(g glyphs, thread, cells, least int) int {
	return max(cells-sanitize.StringWidth(g.sub)-thread, least)
}

// rowOfRef is the order's row of ref, and whether it is there.
func (m *Shell) rowOfRef(ref roomRef) (sideRow, bool) {
	if i := m.index(ref); i >= 0 {
		return m.order[i], true
	}
	return sideRow{}, false
}
