package client

import (
	"slices"
	"strings"
	"time"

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
	seen := map[string]int{}
	var list []indexed
	visits := 0
	for _, room := range rooms {
		if visits >= maxVisits {
			break
		}
		ms := members(room)
		if left := maxVisits - visits; len(ms) > left {
			ms = ms[:left]
		}
		visits += len(ms)
		for _, m := range ms {
			if m.UserID == "" {
				continue
			}
			uid := m.UserID
			if newest != nil {
				uid = newest(uid)
			}
			if _, ok := seen[uid]; ok || len(list) >= maxPeople {
				continue
			}
			seen[uid] = len(list)
			n := name(m)
			list = append(list, indexed{Person: Person{UserID: uid, Name: n}, ident: sanitize.Ident(n).String()})
		}
	}
	slices.SortFunc(list, func(a, b indexed) int { return strings.Compare(a.UserID, b.UserID) })
	x := &PeopleIndex{p: list, twins: make(map[string]int, len(list))}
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
	members := func(room string) []store.Member {
		ms, _ := l.store.Members(room)
		return ms
	}
	l.s.people.Store(buildPeopleAs(l.store.RoomIDs(false), members, l.nameOf, l.st.users.newest, MaxPeople, MaxPeopleVisits))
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
