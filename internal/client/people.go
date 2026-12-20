package client

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The people index (slice M3.2a5, docs/briefs/M3.2a5.md, docs/DESIGN.md
// §4.3, §4.6): the members of every room the client holds on the server
// with a member list, joined or not, each with the name the client keeps
// for them (nameOf), by user_id. The loop builds it and publishes it as an
// immutable value (Session.People) that the UI reads at once, never by a
// wait on the loop: /invite and /remove find a person by name with it, and
// M3.3's @ completion reuses it.

// MaxPeople is how many people the index holds (docs/DESIGN.md §4.6, B8).
const MaxPeople = MaxUsers

// MaxPeopleVisits is how many members one rebuild visits (B8).
const MaxPeopleVisits = 200_000

// PeopleEvery is the shortest time between two rebuilds (B8).
const PeopleEvery = time.Second

// PeopleIndex is the people of one server as of its last rebuild, up to
// PeopleEvery behind. Its zero value is empty and usable.
type PeopleIndex struct {
	p []indexed // sorted by user_id
	// twins counts the people by collision key.
	twins map[string]int
	// rooms are the members of each room visited, for the mentions of the
	// input (slice M3.3a1, B1, B2); nil when none.
	rooms map[string]*roomSet
	// full is set when the visit bound left rooms out of rooms.
	full bool
}

// roomSet is the user_ids that count as one room's members, each under the
// newest user_id of its account, sorted; parent is the room whose members
// count too (a public thread's parent), "" for none.
type roomSet struct {
	ids    []string
	parent string
	// cut is set when the visit bound cut the set short.
	cut bool
}

// complete reports whether the index holds all that it can know of room's
// set: false when the visit bound left the room out or cut its set, so that
// a sender it lacks is no reason to rebuild (the rebuild would cut it again).
func (x *PeopleIndex) complete(room string) bool {
	r := x.rooms[room]
	if r == nil {
		return !x.full
	}
	return !r.cut
}

func (r *roomSet) has(uid string) bool {
	_, ok := slices.BinarySearch(r.ids, uid)
	return ok
}

// IsMember reports whether uid, exactly as typed, is a user the room counts
// as a member for a mention (slice M3.3a1, B1, B2): a member of the room as
// the client holds them, in a public thread also of its parent; a room with
// no complete member list counts the members its memberships name and the
// users seen as from in its messages (one whose newest membership seen is a
// leave not); never a system identity. It reads the index as last built (B8 of M3.2a5), up to
// PeopleEvery behind. It is O(log n).
func (x *PeopleIndex) IsMember(room, uid string) bool {
	if x == nil || uid == "" {
		return false
	}
	r := x.rooms[room]
	if r == nil {
		return false
	}
	if r.has(uid) {
		return true
	}
	if r.parent != "" && r.parent != room {
		if p := x.rooms[r.parent]; p != nil {
			return p.has(uid)
		}
	}
	return false
}

type indexed struct {
	Person
	ident string // the name as sanitize.Ident shows it
}

// Len is how many people the index holds.
func (x *PeopleIndex) Len() int {
	if x == nil {
		return 0
	}
	return len(x.p)
}

// All is every person of the index, sorted by user_id, for M3.3's
// completion; the slice is a copy.
func (x *PeopleIndex) All() []Person {
	if x == nil {
		return nil
	}
	out := make([]Person, len(x.p))
	for i, e := range x.p {
		out[i] = e.Person
	}
	return out
}

// ByID is the person whose user_id is uid, exactly.
func (x *PeopleIndex) ByID(uid string) (Person, bool) {
	if x == nil {
		return Person{}, false
	}
	i, ok := slices.BinarySearchFunc(x.p, uid, func(e indexed, uid string) int { return strings.Compare(e.UserID, uid) })
	if !ok {
		return Person{}, false
	}
	return x.p[i].Person, true
}

// Twin reports whether another person of the index has the collision key
// of p's shown name (docs/DESIGN.md §4.3, N86): the UI then adds the
// user_id to the name.
func (x *PeopleIndex) Twin(p Person) bool {
	if x == nil {
		return false
	}
	return x.twins[sanitize.NameKey(p.Name, p.UserID)] > 1
}

// MaxMatches is how many of the people a name matches Find returns.
const MaxMatches = 3

// Found is the result of Find: how many people the argument names and the
// first MaxMatches of them, sorted by user_id.
type Found struct {
	N      int
	People []Person
}

// Find looks arg up (B1): the person whose user_id is arg exactly, else
// the people whose name, as sanitize.Ident shows it, is arg's under
// Unicode simple case folding. A name cleared or showing nothing is found
// by its user_id only; an arg wider than sanitize.MaxIdentWidth matches no
// name.
func (x *PeopleIndex) Find(arg string) Found {
	if x == nil || arg == "" {
		return Found{}
	}
	if p, ok := x.ByID(arg); ok {
		return Found{N: 1, People: []Person{p}}
	}
	if sanitize.IdentCut(arg) {
		return Found{}
	}
	id := sanitize.Ident(arg).String()
	if id == "" {
		return Found{}
	}
	var f Found
	for _, e := range x.p {
		if e.ident != "" && strings.EqualFold(e.ident, id) {
			f.N++
			if len(f.People) < MaxMatches {
				f.People = append(f.People, e.Person)
			}
		}
	}
	return f
}

// buildPeople is the index of the rooms, in order: members gives a room's
// members (sorted by user_id), name each one's name. It holds at most
// maxPeople people and visits at most maxVisits members; the people left
// out are not found. The first name seen for a user_id stays.
func buildPeople(rooms []string, members func(room string) []store.Member, name func(store.Member) string, maxPeople, maxVisits int) *PeopleIndex {
	return buildPeopleAs(rooms, members, name, nil, maxPeople, maxVisits)
}

// buildPeopleAs is buildPeople with newest, which gives the newest user_id
// of the account of a member's (nil: the member's own): each member is
// listed under it, before the people are de-duplicated (B11, N87). It is
// called once per member visited, so it must be O(1).
func buildPeopleAs(rooms []string, members func(room string) []store.Member, name func(store.Member) string, newest func(string) string, maxPeople, maxVisits int) *PeopleIndex {
	return buildPeopleIn(peopleSrc{
		rooms:   rooms,
		members: func(room string) ([]store.Member, bool) { ms := members(room); return ms, ms != nil },
		name:    name,
		newest:  newest,
	}, maxPeople, maxVisits)
}

// peopleSrc is what an index is built from.
type peopleSrc struct {
	rooms []string
	// members gives a room's members (sorted by user_id) and whether a
	// complete list of them is held: a room with none held counts its
	// senders too, with any members the memberships named (S4).
	members func(room string) ([]store.Member, bool)
	name    func(store.Member) string
	newest  func(string) string // nil: a user's own ID
	// senders gives the distinct users seen as from in a room's held
	// messages, visiting at most max, and how many it visited (B2); nil:
	// no fallback.
	senders func(room string, max int) ([]string, int)
	// kind gives a room's parent and whether it is private (B1); nil: no
	// room is a thread.
	kind func(room string) (parent string, private bool)
}

// buildPeopleIn is the index of src's rooms, in order. It holds at most
// maxPeople people and visits at most maxVisits members and senders
// together; the people left out are not found. The first name seen for a
// user_id stays. Each room visited also gets its set of mentionable users
// (IsMember).
func buildPeopleIn(src peopleSrc, maxPeople, maxVisits int) *PeopleIndex {
	seen := map[string]int{}
	var list []indexed
	sets := map[string]*roomSet{}
	visits := 0
	newest := func(uid string) string {
		if src.newest != nil {
			return src.newest(uid)
		}
		return uid
	}
	full := false
	for _, room := range src.rooms {
		if visits >= maxVisits {
			full = true
			break
		}
		rs := &roomSet{}
		sets[room] = rs
		if src.kind != nil {
			if parent, private := src.kind(room); parent != "" && !private {
				rs.parent = parent
			}
		}
		ms, listed := src.members(room)
		if left := maxVisits - visits; len(ms) > left {
			ms, rs.cut = ms[:left], true
		}
		visits += len(ms)
		for _, m := range ms {
			if m.UserID == "" {
				continue
			}
			uid := newest(m.UserID)
			rs.ids = append(rs.ids, uid)
			if _, ok := seen[uid]; ok || len(list) >= maxPeople {
				continue
			}
			seen[uid] = len(list)
			n := src.name(m)
			list = append(list, indexed{Person: Person{UserID: uid, Name: n}, ident: sanitize.Ident(n).String()})
		}
		// S4: while no complete list is held, the senders count with
		// whatever memberships were seen; a list held never falls back.
		if !listed && src.senders != nil {
			allowed := maxVisits - visits
			uids, n := src.senders(room, allowed)
			visits += n
			if n >= allowed {
				rs.cut = true
			}
			for _, uid := range uids {
				if uid != "" && !strings.HasPrefix(uid, "~") {
					rs.ids = append(rs.ids, newest(uid))
				}
			}
		}
		slices.Sort(rs.ids)
		rs.ids = slices.Compact(rs.ids)
	}
	slices.SortFunc(list, func(a, b indexed) int { return strings.Compare(a.UserID, b.UserID) })
	x := &PeopleIndex{p: list, twins: make(map[string]int, len(list)), rooms: sets, full: full}
	for _, e := range x.p {
		x.twins[sanitize.NameKey(e.Name, e.UserID)]++
	}
	return x
}

// People is the session's people index as last built: at once, from any
// goroutine; empty before the first member list is held and after a
// sign-out. It may be up to PeopleEvery behind (B8).
func (s *Session) People() *PeopleIndex {
	if x := s.people.Load(); x != nil {
		return x
	}
	return &PeopleIndex{}
}

// peopleState is what the session keeps to rebuild the index (B8): a
// change marks it, and a rebuild runs at once when the last was
// PeopleEvery ago or more, else at the end of that time, for all the
// changes since together.
type peopleState struct {
	marked bool      // a held room's members changed (markPeople)
	seq    uint64    // keptUsers.seq at the last build
	at     time.Time // the last build; zero before
	builds int       // how many builds ran, for the tests that bound the work
	// visits is the visit bound of a build; 0: MaxPeopleVisits (a test
	// sets it to cut a room's set without 200,000 senders).
	visits int
}

// due decides at now whether to build: dirty is whether anything changed
// since the last build. It reports build (do it now) or, if not, wait
// (the time to the next chance, 0 when nothing waits).
func (p *peopleState) due(now time.Time, dirty bool) (build bool, wait time.Duration) {
	if !dirty {
		return false, 0
	}
	if d := PeopleEvery - now.Sub(p.at); !p.at.IsZero() && d > 0 {
		return false, d
	}
	return true, 0
}

// peopleDueMsg: the wait before the next rebuild is over.
type peopleDueMsg struct{}

// markPeople notes that a held room's members changed.
func (l *loop) markPeople() { l.st.people.marked = true }

// peopleStep runs after each message and command of the loop: it rebuilds
// the index when something changed and PeopleEvery has passed, or arms the
// wait until it may.
func (l *loop) peopleStep() {
	p := &l.st.people
	if l.store == nil || l.peopleTimer != nil {
		return
	}
	build, wait := p.due(time.Now(), l.peopleDirty())
	switch {
	case build:
		l.buildPeople()
	case wait > 0:
		h := handler{ch: l.msgs, done: l.ctx.Done()}
		l.peopleTimer = time.AfterFunc(wait, func() { h.post(peopleDueMsg{}) })
	}
}

// peopleDirty reports whether anything changed since the last build. A
// kept name changes nothing before a first build: the members that need it
// mark first. Else the kept users' first change at connect would build an
// empty index and make the room list wait a second.
func (l *loop) peopleDirty() bool {
	p := &l.st.people
	return p.marked || !p.at.IsZero() && p.seq != l.st.users.seq
}

// flushPeople runs at a connection's end that Run retries: a change that
// waits for its rebuild is built at once, since no message comes to run
// peopleStep until the next connection, which backoff may hold off for
// minutes (B8: the index is at most PeopleEvery behind). A stop or a
// sign-out builds nothing: nobody reads the index after a stop, and a
// sign-out empties it.
func (l *loop) flushPeople() {
	l.peopleTimer = nil // stopped by stopTimers
	if l.store != nil && l.peopleDirty() {
		l.buildPeople()
	}
}

// buildPeople builds the index from the store and publishes it. The time
// of the build is taken at its end, so that a build longer than
// PeopleEvery still leaves the loop a second before the next.
func (l *loop) buildPeople() {
	p := &l.st.people
	p.marked, p.seq = false, l.st.users.seq
	p.builds++
	l.s.people.Store(buildPeopleIn(peopleSrc{
		rooms: l.store.RoomIDs(false),
		members: func(room string) ([]store.Member, bool) {
			ms, _ := l.store.Members(room)
			return ms, l.store.MembersListed(room)
		},
		name:    l.nameOf,
		newest:  l.st.users.newest,
		senders: l.store.Senders,
		kind:    l.roomKind,
	}, MaxPeople, cmp.Or(p.visits, MaxPeopleVisits)))
	p.at = time.Now()
}

// clearPeople empties the index (a sign-out).
func (s *Session) clearPeople(st *sessionState) {
	st.people = peopleState{}
	s.people.Store(&PeopleIndex{})
}

// NewPeopleIndex is the index of people, as a rebuild makes it from member
// lists (at most MaxPeople of them, the first of a user_id kept): for the
// tests of what reads an index, and for a caller with a list of its own.
func NewPeopleIndex(people []Person) *PeopleIndex {
	ms := make([]store.Member, len(people))
	names := make(map[string]string, len(people))
	for i, p := range people {
		ms[i] = store.Member{UserID: p.UserID}
		if _, ok := names[p.UserID]; !ok {
			names[p.UserID] = p.Name
		}
	}
	return buildPeople([]string{""}, func(string) []store.Member { return ms }, func(m store.Member) string { return names[m.UserID] }, MaxPeople, MaxPeopleVisits)
}

// NewPeopleIndexRooms is the index of rooms' people, a room's members and
// the parent of each thread named in parents, as a rebuild makes it: for
// the tests of what asks IsMember. A room not named by rooms is unknown.
func NewPeopleIndexRooms(rooms map[string][]Person, parents map[string]string) *PeopleIndex {
	names := make([]string, 0, len(rooms))
	for r := range rooms {
		names = append(names, r)
	}
	slices.Sort(names)
	return buildPeopleIn(peopleSrc{
		rooms: names,
		members: func(room string) ([]store.Member, bool) {
			ms := make([]store.Member, len(rooms[room]))
			for i, p := range rooms[room] {
				ms[i] = store.Member{UserID: p.UserID}
			}
			return ms, true
		},
		name: func(m store.Member) string {
			for _, ps := range rooms {
				for _, p := range ps {
					if p.UserID == m.UserID {
						return p.Name
					}
				}
			}
			return ""
		},
		kind: func(room string) (string, bool) { return parents[room], false },
	}, MaxPeople, MaxPeopleVisits)
}

// roomKind is a room's parent_room_id (none when it is no valid ID or the
// room itself, N80) and whether it is private, from its record.
func (l *loop) roomKind(room string) (parent string, private bool) {
	ri, ok := l.store.Room(room)
	if !ok || ri.Record == nil {
		return "", false
	}
	var rec struct {
		Parent  string `json:"parent_room_id"`
		Private bool   `json:"private"`
	}
	_ = proto.Unmarshal(ri.Record, &rec) // best effort, as roomRow reads it
	if !proto.ValidOpaqueID(rec.Parent) || rec.Parent == room {
		rec.Parent = ""
	}
	return rec.Parent, rec.Private
}
