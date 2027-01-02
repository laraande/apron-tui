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
	// twins counts the users of p and extra, each once, by the collision key
	// of their shown name.
	twins map[string]int
	// ids counts them by their user_id's collision key (taken).
	ids map[string]int
	// banner counts, of those users, the names and the user_ids that hold a
	// character that a banner leaves out, by the collision key of each as a
	// banner shows it (NameTakenInBanner, slice M4.5a); nil when there is
	// none.
	banner map[string]int
	// rooms are the members of each room visited, for the mentions of the
	// input (slice M3.3a1, B1, B2); nil when none.
	rooms map[string]*roomSet
	// full is set when the visit bound left rooms out of rooms.
	full bool
	// extra holds the names of the users a room's set counts that p does
	// not (the senders of a room with no complete list, and the members
	// past maxPeople, M3.3a2 B4): the kept name, else the member list's,
	// else for a sender the recorded one (N86), "" when none is known.
	extra map[string]string
	// said holds the newest recorded name of each sender, as the index
	// cuts it, by their newest user_id, for noteSenderName (N86).
	said map[string]recordedName
	// alike gives, for each user_id's collision key, the first two user_ids
	// with it in byte order, the second "" when only one has it, over p and
	// extra (M3.3a2 B8, M3.9b1 B2).
	alike map[string][2]string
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

// RoomPerson is a user a room's set counts for a mention, with the name the
// index has for them ("" when none).
type RoomPerson struct {
	UserID string
	Name   string
}

// RoomPeople is the users IsMember counts for room (slice M3.3a2, B4): its
// set and, in a public thread, its parent's, each once, sorted by user_id,
// with their names (NameOf). It visits
// each user once; nil for an unknown room. The slice is the caller's.
func (x *PeopleIndex) RoomPeople(room string) []RoomPerson {
	if x == nil {
		return nil
	}
	r := x.rooms[room]
	if r == nil {
		return nil
	}
	a := r.ids
	var b []string
	if r.parent != "" && r.parent != room {
		if p := x.rooms[r.parent]; p != nil {
			b = p.ids
		}
	}
	out := make([]RoomPerson, 0, len(a)+len(b))
	for i, j := 0, 0; i < len(a) || j < len(b); {
		var uid string
		switch {
		case j >= len(b) || i < len(a) && a[i] <= b[j]:
			uid = a[i]
			if j < len(b) && b[j] == uid {
				j++
			}
			i++
		default:
			uid = b[j]
			j++
		}
		out = append(out, RoomPerson{UserID: uid, Name: x.nameOf(uid)})
	}
	return out
}

// nameOf is the name the index keeps for uid: a person's, else one of extra.
func (x *PeopleIndex) nameOf(uid string) string {
	if p, ok := x.ByID(uid); ok {
		return p.Name
	}
	return x.extra[uid]
}

// NameOf is the name the index keeps for uid (a person's, else a sender's
// kept or recorded name, N86), "" when it keeps none (slice M3.3a3, B5: the
// name added after a mention in message text).
func (x *PeopleIndex) NameOf(uid string) string {
	if x == nil {
		return ""
	}
	return x.nameOf(uid)
}

// NameShared reports whether another user of the index has the collision
// key of the name the index keeps for uid, as their name or as their
// user_id (docs/DESIGN.md §4.3, N86), among its people and the users it
// keeps beside them (extra; slice M3.3a3, B5).
func (x *PeopleIndex) NameShared(uid string) bool {
	if x == nil {
		return false
	}
	return x.taken(sanitize.NameKey(x.nameOf(uid), uid), uid)
}

// NameTaken is NameShared for a name the index may not keep for uid: name,
// shown for uid (slice M3.9b1, B2).
func (x *PeopleIndex) NameTaken(name, uid string) bool {
	if x == nil {
		return false
	}
	return x.taken(sanitize.NameKey(name, uid), uid)
}

// NameTakenInBanner is NameTaken for a banner, where every name and user_id
// is without sanitize.BannerReserved: name is the name as the banner shows
// it for uid, and another user's name and ID count as a banner would show
// them (M4.5a, B15).
func (x *PeopleIndex) NameTakenInBanner(name, uid string) bool {
	if x == nil {
		return false
	}
	k := sanitize.NameKey(name, uid)
	n := x.banner[k]
	if n > 0 && x.Holds(uid) {
		for _, own := range bannerKeys(x.nameOf(uid), uid) {
			if own == k {
				n--
			}
		}
	}
	return n > 0 || x.taken(k, uid)
}

// bannerKeys are the collision keys of a user's name and user_id as a banner
// shows them: of each that holds a character a banner leaves out, and of
// which something is left. The others are in twins and ids.
func bannerKeys(name, uid string) []string {
	var keys []string
	for _, s := range [...]string{name, uid} {
		if !strings.ContainsAny(s, sanitize.BannerReserved) {
			continue
		}
		if b := sanitize.IdentBanner(s).String(); sanitize.Visible(b) {
			keys = append(keys, sanitize.Key(b))
		}
	}
	return keys
}

// taken reports whether a user of the index other than uid, a person or one
// of extra, has the key k as their name's or their user_id's: uid's own name
// and ID never count. It is O(log n).
func (x *PeopleIndex) taken(k, uid string) bool {
	n, ids := x.twins[k], x.ids[k]
	if x.Holds(uid) {
		if sanitize.NameKey(x.nameOf(uid), uid) == k {
			n--
		}
		if ids > 0 && sanitize.Key(uid) == k {
			ids--
		}
	}
	return n > 0 || ids > 0
}

// LookAlike is the first user_id, in byte order, other than uid with the
// same collision key as uid (docs/DESIGN.md §4.3, V-S-3), among the people
// of the index and the senders of its rooms; "" when none. An ID the index
// does not hold has one only where two that it holds share the key: message
// text writes @Alice for alice unmarked (HeldLike). It is O(1).
func (x *PeopleIndex) LookAlike(uid string) string {
	if x == nil {
		return ""
	}
	two := x.alike[sanitize.Key(uid)]
	if two[1] == "" {
		return ""
	}
	if two[0] != uid {
		return two[0]
	}
	return two[1]
}

// HeldLike is LookAlike for a user the index may not hold yet (slice
// M3.9b1, B2): theirs also looks like the only user_id held with its key.
func (x *PeopleIndex) HeldLike(uid string) string {
	if x == nil {
		return ""
	}
	if two := x.alike[sanitize.Key(uid)]; two[0] != uid {
		return two[0]
	}
	return x.LookAlike(uid)
}

// Holds reports whether uid, exactly, is a user LookAlike and HeldLike
// compare with: a person of the index, or a sender of its rooms.
func (x *PeopleIndex) Holds(uid string) bool {
	if x == nil {
		return false
	}
	_, ok := x.extra[uid]
	if !ok {
		_, ok = x.ByID(uid)
	}
	return ok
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

// Twin reports whether another user of the index has the collision key
// of p's shown name, as their name's or their user_id's (docs/DESIGN.md
// §4.3, N86): the UI then adds the user_id to the name.
func (x *PeopleIndex) Twin(p Person) bool {
	if x == nil {
		return false
	}
	return x.taken(sanitize.NameKey(p.Name, p.UserID), p.UserID)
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

// recordedName is the from.name of a message, and the message_id and log_id
// of its snapshot.
type recordedName struct {
	name    string
	id, log store.LogID
}

// before reports whether o is of a newer message than r, or of a later
// snapshot of the same one: after a move the room it left may still give
// the name of an earlier one.
func (r recordedName) before(o recordedName) bool {
	return r.id < o.id || r.id == o.id && r.log < o.log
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
	// recorded gives the from.name of a sender's newest message in the
	// room (store.SenderName), its id 0 for a sender whose recorded name
	// never counts (loop.recordedName); nil: no recorded names.
	recorded func(room, uid string) recordedName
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
	extra := map[string]string{}
	// sent are the users seen as senders, under their newest user_id, and
	// said the newest recorded name of each.
	sent := map[string]bool{}
	said := map[string]recordedName{}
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
			if _, ok := seen[uid]; ok {
				continue
			}
			if len(list) >= maxPeople {
				// Past the cap: no person, but its room counts it, so it
				// keeps a name and counts for look-alikes (M3.3a2, B4, B8).
				if _, ok := extra[uid]; !ok {
					extra[uid] = src.name(m)
				}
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
			for _, raw := range uids {
				if raw == "" || strings.HasPrefix(raw, "~") {
					continue
				}
				uid := newest(raw)
				rs.ids = append(rs.ids, uid)
				sent[uid] = true
				if src.recorded != nil {
					if r := src.recorded(room, raw); said[uid].before(r) {
						said[uid] = r
					}
				}
			}
		}
		slices.Sort(rs.ids)
		rs.ids = slices.Compact(rs.ids)
	}
	// After the rooms, so that a member past the cap has the member's
	// name, whichever room came first. A sender with no name from a member
	// list or the kept users counts by the recorded one (N86).
	for uid, r := range said {
		r.name = keptName(r.name)
		said[uid] = r
	}
	for uid := range sent {
		if _, ok := extra[uid]; !ok {
			extra[uid] = src.name(store.Member{UserID: uid})
		}
		if extra[uid] == "" {
			extra[uid] = said[uid].name
		}
	}
	slices.SortFunc(list, func(a, b indexed) int { return strings.Compare(a.UserID, b.UserID) })
	x := &PeopleIndex{p: list, twins: make(map[string]int, len(list)), ids: make(map[string]int, len(list)), rooms: sets, full: full, extra: extra, said: said}
	x.alike = make(map[string][2]string, len(list))
	note := func(uid string) (key string) {
		k := sanitize.Key(uid)
		two, ok := x.alike[k]
		switch {
		case !ok:
			x.alike[k] = [2]string{uid, ""}
		case uid < two[0]:
			x.alike[k] = [2]string{uid, two[0]}
		case two[1] == "" || uid < two[1]:
			x.alike[k] = [2]string{two[0], uid}
		}
		return k
	}
	count := func(name, uid string) {
		x.twins[sanitize.NameKey(name, uid)]++
		for _, k := range bannerKeys(name, uid) {
			if x.banner == nil {
				x.banner = map[string]int{}
			}
			x.banner[k]++
		}
	}
	for _, e := range x.p {
		count(e.Name, e.UserID)
		x.ids[note(e.UserID)]++
	}
	// N86: a user beside the people counts as one of them does, by name and
	// by user_id; one who is a person too was counted above.
	for uid, name := range extra {
		if _, ok := x.ByID(uid); !ok {
			count(name, uid)
			x.ids[note(uid)]++
		}
	}
	return x
}

// kept reports whether uid's account has a kept name, a cleared one too,
// which no recorded name replaces (N86). A user kept with no name field has
// none, but you do (shownName, N168).
func (l *loop) kept(uid string) bool {
	_, ok := l.st.users.shownName(l.st.users.newest(uid), l.st.userID)
	return ok
}

// recordedName is the name that uid's newest message in room records, as the
// people index takes it (N86): none (id 0) for a user with a kept name, and
// for an ID taken over from another account, whose messages may be the first
// account's (N94).
func (l *loop) recordedName(room, uid string) recordedName {
	if l.kept(uid) || l.st.users.taken.m[uid] {
		return recordedName{}
	}
	name, id, log := l.store.SenderName(room, uid)
	return recordedName{name, id, log}
}

// indexName is nameOf for the people index: an ID taken over from another
// account has no name there but its kept one, as an earlier membership may
// record the first account's too (N94).
func (l *loop) indexName(m store.Member) string {
	if _, kept := l.st.users.name(m.UserID); !kept && l.st.users.taken.m[m.UserID] {
		return ""
	}
	return l.nameOf(m)
}

// People is the session's people index as last built: at once, from any
// goroutine; empty before the first member list is held and after a
// sign-out. It may be up to PeopleEvery behind (B8).
func (s *Session) People() *PeopleIndex {
	if x := s.people.Load(); x != nil {
		return x
	}
	return noPeople
}

// noPeople is the index before any is built: one value, so that the UI's
// caches keyed by the index (M3.3a3, B7) hold across draws.
var noPeople = &PeopleIndex{}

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

// PeopleIndexed: a new people index is published (Session.People). It
// carries nothing: the index is read with People. At most one a
// PeopleEvery, but for the one at a connection's end (flushPeople).
type PeopleIndexed struct{}

func (PeopleIndexed) event() {}

// peopleDueMsg: the wait before the next rebuild is over.
type peopleDueMsg struct{}

// markPeople notes that a held room's members changed.
func (l *loop) markPeople() {
	l.st.people.marked = true
	l.st.members.changes++ // the member list is of the same members
}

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
		name:     l.indexName,
		newest:   l.st.users.newest,
		senders:  l.store.Senders,
		recorded: l.recordedName,
		kind:     l.roomKind,
	}, MaxPeople, cmp.Or(p.visits, MaxPeopleVisits)))
	p.at = time.Now()
	// M3.3a2, B12: a rebuild the second held back runs from peopleDueMsg,
	// which no other event follows; the UI hears of each index so that an
	// open `@` popup follows it with no key pressed.
	l.emit(PeopleIndexed{})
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
	_ = proto.Unmarshal(ri.Record, &rec) // best effort, as roomOf reads it
	if !proto.ValidOpaqueID(rec.Parent) || rec.Parent == room {
		rec.Parent = ""
	}
	return rec.Parent, rec.Private
}
