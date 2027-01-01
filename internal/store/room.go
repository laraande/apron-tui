package store

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/proto"
)

// room is everything the store knows about one room_id.
type room struct {
	rec    jsontext.Value // the room record without delivery fields; nil: none
	recLog LogID          // its log_id; 0: the record had none (N2)

	latest      LogID // delivery latest_log_id, the latest value (§4.2); 0: unknown
	head        LogID // greatest latest_log_id or record log_id seen (docs/DESIGN.md §6.1)
	floor       LogID // F, the effective lower bound; never decreases (§4.3.3); 0: none seen
	memberCount int   // delivery member_count; -1: absent
	// countPos is the latest_log_id of the frame the count came with, 0 when
	// it had none; gone counts the removed accounts that were in the count
	// (N35: Accounts).
	countPos LogID
	gone     int

	list      map[string]jsontext.Value // complete members list (§4.2.1), user_id -> user
	listSet   bool
	listPos   LogID                 // the list is as of this log_id; 0: no position
	listBytes int64                 // accounted size of list
	mships    map[string]membership // user_id -> winning membership (§4.2.2)

	reached LogID // newest log_id of a record delivered to the room; lowered only by ResetRoom

	cov  coverage
	mode modeState // display-mode inputs and marks (docs/DESIGN.md §4.4)

	joined  bool   // the user is in the room (SetJoined)
	rowless bool   // joined, but the session lists it nowhere (SetRowless)
	used    uint64 // when it was last in view (SetView); 0: never
	limited bool   // Evict trimmed it in view: no loading older (CanLoadOlder)

	recovering bool // a recovery runs (SetRecovering)
	loading    bool // a page load runs (SetLoading)
}

type membership struct {
	log    LogID
	joined bool
	// several: the winning record had more than one entry.
	several bool
	user    jsontext.Value // the recorded user object (§3.3.1), as given
	size    int64          // accounted bytes
	// older is the oldest record held below the winning one and above the
	// list's position; its log is 0 with none (N35).
	older step
	// at is the log_id of the user's newest record at or below the count's
	// position, and in whether it says they were in the room; 0 with none
	// (N35).
	at LogID
	in bool
}

// step is what the count reads (Accounts) of a membership record.
type step struct {
	log             LogID
	joined, several bool
}

// note keeps what the count reads of x, a record of the user's; pos is the
// count's position.
func (ms *membership) note(x step, pos LogID) {
	if x.log < ms.log && (ms.older.log == 0 || x.log < ms.older.log) {
		ms.older = x
	}
	if x.log <= pos && x.log > ms.at {
		ms.at, ms.in = x.log, x.joined
	}
}

func (s *Store) room(id string) *room {
	r := s.rooms[id]
	if r == nil {
		r = &room{floor: s.serverFloor, memberCount: -1}
		s.rooms[id] = r
		s.bytes += roomCost + int64(len(id))
	}
	return r
}

func (r *room) seeLog(l LogID) { r.head = max(r.head, l) }

// reach notes a record delivered to the room's log with its own log_id l:
// it raises head and the room's reached position, the newest position the
// room got a record at (F1). A latest_log_id, which counts what was missed,
// and an embedded reply_to snapshot, which was not delivered, only seeLog
// or nothing.
func (r *room) reach(l LogID) {
	r.seeLog(l)
	r.reached = max(r.reached, l)
}

// raiseFloor sets the room's F to max(F, b) and reports whether it grew; a
// grown floor is remembered for FloorsRaised.
func (s *Store) raiseFloor(id string, r *room, b LogID) bool {
	if b <= r.floor {
		return false
	}
	r.floor = b
	s.raised[id] = true
	return true
}

// RaiseFloor raises a room's floor to b, for a bound learned without
// applying a page: an overtaken page is ignored (docs/DESIGN.md §6.4 step 3).
func (s *Store) RaiseFloor(roomID string, b LogID) (grew bool) {
	return s.raiseFloor(roomID, s.room(roomID), b)
}

// FloorsRaised returns the rooms whose floor rose since the last call, in
// any order, and forgets them. The session trims each one, tracked or not
// (N5, N37: a floor can come back after eviction dropped a room;
// docs/DESIGN.md §6.4 step 6).
func (s *Store) FloorsRaised() []string {
	out := make([]string, 0, len(s.raised))
	for id := range s.raised {
		out = append(out, id)
	}
	clear(s.raised)
	slices.Sort(out)
	return out
}

// RoomSource says where a room record came from, which decides whether its
// delivery fields apply.
type RoomSource int

const (
	// FromFrame is a room_list result or a room_update: delivery fields
	// (latest_log_id, history_log_id, members, member_count) apply, the
	// latest value always, an absent one changing nothing (§4.2).
	FromFrame RoomSource = iota
	// FromHistory is an element of a history result's rooms: its delivery
	// fields are ignored (§4.3.3).
	FromHistory
)

// recordOpts lets Marshal accept what proto.Unmarshal accepts (N29).
var recordOpts = json.JoinOptions(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))

// marshalRecord writes a room record out again; a variable so a test can
// make it fail (the guard in ApplyRoom).
var marshalRecord = json.Marshal

var deliveryFields = []string{"latest_log_id", "history_log_id", "members", "member_count"}

// ApplyRoom applies a room record (§4.2). changed reports any change to the
// record or, from a frame, to its delivery state.
func (s *Store) ApplyRoom(raw jsontext.Value, src RoomSource) (changed bool) {
	var m map[string]jsontext.Value
	if raw.Kind() != '{' || proto.Unmarshal(raw, &m) != nil {
		s.drop("room", "not an object")
		return false
	}
	var id, logStr string
	if proto.Unmarshal(m["room_id"], &id) != nil || !proto.ValidOpaqueID(id) {
		s.drop("room", "invalid room_id")
		return false
	}
	var lg LogID
	if v, ok := m["log_id"]; ok && v.Kind() != 'n' {
		var err error
		if proto.Unmarshal(v, &logStr) == nil {
			lg, err = proto.ParseLogID(logStr)
		}
		if err != nil || logStr == "" {
			s.drop("room", "invalid log_id")
			return false
		}
	} else if s.cfg.History {
		// N2: required with history (§4.3.3); the record still replaces.
		// null counts as absent: log_id?: string gives it no meaning.
		s.log.Error("store: server error: room record without log_id", "room_id", id)
	}
	r := s.room(id)
	if src == FromFrame {
		changed = s.applyDelivery(id, r, m)
	}
	// N2: a record without log_id always replaces.
	// A dropped record (Evict) leaves its recLog: an older one stays out.
	if lg != 0 && (lg < r.recLog || r.rec != nil && lg == r.recLog) {
		return changed
	}
	for _, k := range deliveryFields {
		delete(m, k)
	}
	// N29: written out with the decode's options, so an odd string does not
	// lose the record. A lone surrogate or invalid UTF-8 is stored as U+FFFD
	// (in ext too: raw values are re-encoded, not kept byte for byte), and a
	// repeated name below the top level is kept. No input proto.Unmarshal
	// accepts is known to fail here (the same options and depth limit); the
	// drop is a guard, so a failure is never silent.
	rec, err := marshalRecord(m, json.Deterministic(true), recordOpts)
	if err != nil {
		s.drop("room", "record cannot be stored")
		return changed
	}
	if r.rec != nil && lg == r.recLog && bytes.Equal(rec, r.rec) {
		return changed // N2: the same record again without log_id is no change
	}
	s.bytes += 2 * int64(len(rec)-len(r.rec))
	r.rec, r.recLog = rec, lg
	r.reach(lg)
	return true
}

// applyDelivery applies the delivery fields of a room record frame.
func (s *Store) applyDelivery(id string, r *room, m map[string]jsontext.Value) (changed bool) {
	var latest LogID
	if v, ok := m["latest_log_id"]; ok {
		if l, ok := parseLogValue(v); ok {
			latest = l
			changed = changed || r.latest != l
			r.latest = l
			r.seeLog(l)
		}
	}
	if v, ok := m["history_log_id"]; ok {
		if b, ok := bound(v, latest); ok {
			changed = s.raiseFloor(id, r, b) || changed
		}
	}
	counted := false
	if v, ok := m["member_count"]; ok {
		var n int
		// null is no count, though it decodes as 0.
		if v.Kind() == '0' && proto.Unmarshal(v, &n) == nil && n >= 0 {
			changed = changed || r.memberCount != n
			r.memberCount, counted = n, true
		}
	}
	listed, members := s.applyMembers(r, m, latest, counted)
	if counted || listed {
		r.recount(latest)
	}
	return members || changed
}

// recount takes the count, or the list, of a frame whose latest_log_id is
// pos (0: none) as the base of Accounts' total: the memberships at or below
// pos, or all of them with none, are in it as they stand (N35).
func (r *room) recount(pos LogID) {
	r.countPos, r.gone = pos, 0
	for uid, ms := range r.mships {
		ms.at, ms.in = 0, false
		if pos == 0 || ms.log <= pos {
			ms.at, ms.in = ms.log, ms.joined
		} else if o := ms.older; o.log != 0 && o.log <= pos {
			ms.at, ms.in = o.log, o.joined
		}
		r.mships[uid] = ms
	}
}

// applyMembers applies the members list of a room record frame; latest is
// the frame's latest_log_id, 0 when it had none, and counted says that it gave
// a valid member_count. listed reports that the frame had a list.
func (s *Store) applyMembers(r *room, m map[string]jsontext.Value, latest LogID, counted bool) (listed, changed bool) {
	if v, ok := m["members"]; ok && v.Kind() == '[' {
		var users []jsontext.Value
		if proto.Unmarshal(v, &users) == nil {
			// §4.2.1 / wire README "Member lists": complete, as of this
			// frame's latest_log_id; without one, memberships always override.
			// N37: past Limits.Members the list is cut, keeping the first.
			list := make(map[string]jsontext.Value, min(len(users), s.lim.Members))
			var size int64
			var cut map[string]bool
			for _, u := range users {
				uid, ok := MemberID(u, s.RemovedMember)
				if !ok {
					continue
				}
				if _, dup := list[uid]; !dup && len(list) >= s.lim.Members {
					if cut == nil {
						cut = map[string]bool{}
					}
					cut[uid] = true
					continue
				}
				size += 2*int64(len(u)) - 2*int64(len(list[uid]))
				list[uid] = u
			}
			// N35: member_count is the size of a truncated members list
			// (§4.2.1). A list without a valid one is not truncated, so
			// a count from an earlier frame no longer applies. N37: a list
			// that we cut counts the distinct users it had.
			if !counted {
				n := -1
				if cut != nil {
					n = len(list) + len(cut)
				}
				changed = changed || r.memberCount != n
				r.memberCount = n
			}
			changed = changed || !r.listSet || r.listPos != latest || !sameUsers(r.list, list)
			s.bytes += size - r.listBytes
			r.list, r.listSet, r.listPos, r.listBytes = list, true, latest, size
			listed = true
			// Memberships at or below the list's position are in it, and an
			// older one arriving later is ignored anyway: drop them, so they
			// do not hold places under the cap (N37).
			if latest != 0 {
				for uid, ms := range r.mships {
					if ms.log <= latest {
						s.bytes -= ms.size
						delete(r.mships, uid)
						continue
					}
					if ms.older.log <= latest && ms.older.log != 0 {
						ms.older = step{}
						r.mships[uid] = ms
					}
				}
			}
		}
	}
	return listed, changed
}

// bound is the effective lower bound of §4.3.3: history_log_id, or
// latest_log_id + 1 when it is null. latest is 0 when the frame had none.
func bound(historyLogID jsontext.Value, latest LogID) (LogID, bool) {
	if historyLogID.Kind() == 'n' {
		if latest == 0 {
			return 0, false
		}
		return latest + 1, true
	}
	return parseLogValue(historyLogID)
}

func parseLogValue(v jsontext.Value) (LogID, bool) {
	var s string
	if proto.Unmarshal(v, &s) != nil {
		return 0, false
	}
	l, err := proto.ParseLogID(s)
	return l, err == nil
}

func sameUsers(a, b map[string]jsontext.Value) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

// MemberID is the user_id of entry u of a members list (§4.2.1), and whether
// the entry counts: an object with a valid user_id (§2.4) whose account
// removed does not report as removed by the server (N74); a nil removed
// reports none. It is the one rule of a joined room's list and of a room not
// joined (N35), which counts the distinct ids it gives.
func MemberID(u jsontext.Value, removed func(uid string) bool) (string, bool) {
	uid, ok := userID(u)
	if !ok || removed != nil && removed(uid) {
		return "", false
	}
	return uid, true
}

func userID(u jsontext.Value) (string, bool) {
	var h struct {
		UserID string `json:"user_id"`
	}
	if u.Kind() != '{' || proto.Unmarshal(u, &h) != nil || !proto.ValidOpaqueID(h.UserID) {
		return "", false
	}
	return h.UserID, true
}

// ApplyMembership applies a membership record (§4.2.2): one record per
// (room_id, user_id), by the replay rule. Memberships apply whatever the
// floor (wire README, "History recovery profile").
func (s *Store) ApplyMembership(raw jsontext.Value) (changed bool) {
	var rec struct {
		LogID   string `json:"log_id"`
		RoomID  string `json:"room_id"`
		Members []struct {
			User   jsontext.Value `json:"user"`
			Joined jsontext.Value `json:"joined"`
		} `json:"members"`
	}
	if raw.Kind() != '{' || proto.Unmarshal(raw, &rec) != nil || !proto.ValidOpaqueID(rec.RoomID) {
		s.drop("membership", "invalid record")
		return false
	}
	lg, err := proto.ParseLogID(rec.LogID)
	if err != nil {
		s.drop("membership", "invalid log_id")
		return false
	}
	r := s.room(rec.RoomID)
	r.reach(lg)
	if r.mships == nil {
		r.mships = map[string]membership{}
	}
	if r.listSet && r.listPos != 0 && lg <= r.listPos {
		return false // the list already holds it (wire README "Member lists")
	}
	full := false
	for _, e := range rec.Members {
		uid, ok := userID(e.User)
		if !ok || e.Joined.Kind() != 't' && e.Joined.Kind() != 'f' {
			s.drop("membership", "invalid member")
			continue
		}
		if s.RemovedMember(uid) {
			continue // N74
		}
		old, ok := r.mships[uid]
		x := step{lg, isTrue(e.Joined), len(rec.Members) > 1}
		if ok && lg <= old.log {
			// Not the winning record, but the count may read it (N35).
			was := r.countedUser(uid)
			old.note(x, r.countPos)
			r.mships[uid] = old
			changed = changed || r.countedUser(uid) != was
			continue
		}
		if !ok && len(r.mships) >= s.lim.Members {
			full = true // N37
			continue
		}
		ms := membership{log: lg, joined: x.joined, several: x.several, user: e.User, size: 2 * int64(len(e.User)+32),
			older: old.older, at: old.at, in: old.in}
		if ok {
			ms.note(step{old.log, old.joined, old.several}, r.countPos)
		}
		ms.note(x, r.countPos)
		s.bytes += ms.size - old.size
		r.mships[uid] = ms
		changed = true
	}
	if full {
		s.drop("membership", "room member limit")
	}
	return changed
}

// account is what the memberships and the member list of one room hold of
// one account, over all of its user_ids (tally).
type account struct {
	// sure is how many of its IDs are in the count for certain: those the
	// list names, and those whose newest record at or below the count's
	// position is a join.
	sure int
	// first is the oldest record held of its other IDs; log 0: none.
	first step
	// held: an ID is a member of the room as Members has it.
	held bool
	// newest is what the newest record held of the newest ID says; log 0:
	// none. out: as of the count's position, that ID had left.
	newest step
	out    bool
}

// tally adds the user_id uid to a; newest: it is the account's newest one.
func (r *room) tally(a *account, uid string, newest bool) {
	_, listed := r.list[uid]
	ms, ok := r.mships[uid]
	if !ok {
		if listed {
			a.sure++
			a.held = true
		}
		return
	}
	a.held = a.held || ms.joined
	if newest {
		a.newest = step{ms.log, ms.joined, ms.several}
		a.out = ms.at != 0 && !ms.in
	}
	switch {
	case ms.at != 0:
		if ms.in {
			a.sure++
		}
	case listed:
		a.sure++
	default:
		first := ms.older
		if first.log == 0 {
			first = step{ms.log, ms.joined, ms.several}
		}
		if a.first.log == 0 || first.log < a.first.log {
			a.first = first
		}
	}
}

// counted is how many members the room's count has for the account (N35):
// one for each ID it holds for certain. With none of those, the account was
// in the room when its oldest record held is a leave, or one of several
// entries, which lists who is in the room (§4.3.3). That is an interim
// reading: a server may also fold the memberships of a page into one record
// (§4.3.4), whose joins may be later than the count, and the total is then
// too low by each such person.
func (a *account) counted() int {
	switch {
	case a.out:
		return 0
	case a.sure > 0:
		return a.sure
	case a.first.log != 0 && (!a.first.joined || a.first.several):
		return 1
	}
	return 0
}

// in reports whether the account is a member: as the newest membership of
// its newest ID says, else under any ID.
func (a *account) in() bool {
	if a.newest.log != 0 {
		return a.newest.joined
	}
	return a.held
}

// countedUser is counted for the user_id uid alone.
func (r *room) countedUser(uid string) int {
	var a account
	r.tally(&a, uid, true)
	return a.counted()
}

// Accounts is the members of a room as accounts, by the newest user_id,
// which newest gives for each ID (§3.3.3): each account once, without one
// whose newest ID has left. total is how many the room has (N35): the count
// it holds, moved by the memberships above the count's position and by the
// accounts removed since, and never less than what is held; what is held
// where the room has no count.
func (s *Store) Accounts(roomID string, newest func(uid string) string) (held []Member, total int) {
	r := s.rooms[roomID]
	if r == nil {
		return nil, 0
	}
	ms, _ := s.Members(roomID)
	accounts := make(map[string]*account, len(ms))
	add := func(uid string) {
		nu := newest(uid)
		a := accounts[nu]
		if a == nil {
			a = &account{}
			accounts[nu] = a
		}
		r.tally(a, uid, uid == nu)
	}
	for uid := range r.list {
		add(uid)
	}
	for uid := range r.mships {
		if _, listed := r.list[uid]; !listed {
			add(uid)
		}
	}
	at := make(map[string]int, len(ms))
	held = make([]Member, 0, len(ms))
	for _, m := range ms {
		nu := newest(m.UserID)
		if !accounts[nu].in() {
			continue
		}
		if i, ok := at[nu]; !ok {
			at[nu] = len(held)
			held = append(held, Member{UserID: nu, User: m.User})
		} else if m.UserID == nu {
			held[i].User = m.User
		}
	}
	if r.memberCount < 0 {
		return held, len(held)
	}
	total = r.memberCount - r.gone
	for _, a := range accounts {
		total -= a.counted()
		if a.in() {
			total++
		}
	}
	return held, max(total, len(held))
}

// MembershipNewer reports whether a membership of uid in the room at l is
// newer than what the store holds for them there: the complete list's
// position and the kept membership (§4.2.2). It is where it holds neither.
func (s *Store) MembershipNewer(roomID, uid string, l LogID) bool {
	r := s.rooms[roomID]
	if r == nil {
		return true
	}
	ms, ok := r.mships[uid]
	return !(r.listSet && l <= r.listPos) && !(ok && l <= ms.log)
}

// Member is one member of a room.
type Member struct {
	UserID string
	User   jsontext.Value // the object the list or the winning membership gave
}

// Members returns the members of a room, sorted by user_id, and whether
// anything is known about them. The complete list applies as of its
// position; memberships above it apply on top (§4.2.2; wire README "Member
// lists").
func (s *Store) Members(roomID string) ([]Member, bool) {
	r := s.rooms[roomID]
	if r == nil || !r.listSet && len(r.mships) == 0 {
		return nil, false
	}
	cur := r.members()
	out := make([]Member, 0, len(cur))
	for uid, u := range cur {
		out = append(out, Member{UserID: uid, User: u})
	}
	slices.SortFunc(out, func(a, b Member) int { return strings.Compare(a.UserID, b.UserID) })
	return out, true
}

// HoldsMember reports whether the room's list or a membership, a leave too,
// has one of uids: what Accounts counts.
func (s *Store) HoldsMember(roomID string, uids map[string]bool) bool {
	r := s.rooms[roomID]
	if r == nil {
		return false
	}
	for uid := range uids {
		if _, ok := r.list[uid]; ok {
			return true
		}
		if _, ok := r.mships[uid]; ok {
			return true
		}
	}
	return false
}

// members is the room's members by user_id, each with the object the
// list or the winning membership gave: the complete list as of its
// position, the memberships above it on top (§4.2.2).
func (r *room) members() map[string]jsontext.Value {
	cur := make(map[string]jsontext.Value, len(r.list))
	for uid, u := range r.list {
		cur[uid] = u
	}
	for uid, ms := range r.mships {
		if r.listSet && r.listPos != 0 && ms.log <= r.listPos {
			continue // already in the list
		}
		if ms.joined {
			cur[uid] = ms.user
		} else {
			delete(cur, uid)
		}
	}
	return cur
}

// Membership is what the newest membership held of uid in the room says,
// and whether one is held (§4.2.2): those at or below the position of a
// complete list are in the list, and not held.
func (s *Store) Membership(roomID, uid string) (joined, held bool) {
	r := s.rooms[roomID]
	if r == nil {
		return false, false
	}
	ms, ok := r.mships[uid]
	return ok && ms.joined, ok
}

// Senders returns the distinct user_ids that wrote the messages homed in
// the room (the snapshots' from), by user_id, skipping those whose newest
// membership seen is a leave, and reading at most maxVisits of them: it
// returns the users kept and how many it read (a user skipped is read too).
// The set is kept as messages apply and drop, so the work is bounded by
// maxVisits, not by the messages held, and what is kept past the bound is
// the same set at every call (slice M3.3a1, B2, B8: the fallback of a room
// with no member list). An empty from is no sender.
func (s *Store) Senders(roomID string, maxVisits int) (uids []string, visited int) {
	ss := s.senders[roomID]
	if ss == nil || maxVisits <= 0 {
		return nil, 0
	}
	r := s.rooms[roomID]
	for _, uid := range ss.sorted {
		if visited >= maxVisits {
			break
		}
		visited++
		if r != nil {
			if ms, ok := r.mships[uid]; ok && !ms.joined {
				continue // the newest membership seen is a leave
			}
		}
		uids = append(uids, uid)
	}
	return uids, visited
}

// MembersListed reports whether a complete member list of the room was
// given (room_list or room_update joined, §4.2.2): memberships alone are
// only the changes that were seen.
func (s *Store) MembersListed(roomID string) bool {
	r := s.rooms[roomID]
	return r != nil && r.listSet
}

// UsersHeld is the user_ids that are in a kept room's member list (as
// Members merges it: the complete list, then the memberships above its
// position, so one who left is not held) or wrote a kept message: the
// session's kept user objects drop these last past their count limit or
// their byte limit (docs/DESIGN.md §4.6).
func (s *Store) UsersHeld() map[string]bool {
	out := map[string]bool{}
	for _, r := range s.rooms {
		for uid := range r.members() {
			out[uid] = true
		}
	}
	for _, m := range s.msgs {
		if m.From != "" {
			out[m.From] = true
		}
	}
	return out
}

// RoomInfo is a room's record and delivery state.
type RoomInfo struct {
	Record      jsontext.Value // without delivery fields; nil when no record is stored
	Log         LogID          // the record's log_id; 0 when it had none
	Latest      LogID          // latest_log_id from the newest frame; 0: unknown
	Head        LogID          // greatest log_id known for the room (docs/DESIGN.md §6.1)
	Floor       LogID          // F; 0 when no bound was seen
	MemberCount int            // member_count of the newest list; -1 when absent (N35)
}

// Room returns what is known about a room.
func (s *Store) Room(id string) (RoomInfo, bool) {
	r := s.rooms[id]
	if r == nil {
		return RoomInfo{}, false
	}
	return RoomInfo{Record: r.rec, Log: r.recLog, Latest: r.latest, Head: r.head, Floor: r.floor, MemberCount: r.memberCount}, true
}

// RoomIDs returns the ids of the rooms the store knows, sorted; with
// joinedOnly, only those marked joined (SetJoined).
func (s *Store) RoomIDs(joinedOnly bool) []string {
	var ids []string
	for id, r := range s.rooms {
		if !joinedOnly || r.joined {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// ApplyRoomList applies a room_list result: every room record in joined and
// not_joined (§4.2.1). left removes nothing from the store; that is the
// session's job (docs/DESIGN.md §6.4 "Leaving").
// It also records which rooms are joined (SetJoined); joined is the current
// state, so it wins over left (N39). A room missing from the result is not
// changed: the store cannot tell whether the listing was filtered or
// truncated (§4.2.1), so after a full listing the session calls SetJoined
// (and ResetRoom) for joined rooms it no longer holds.
func (s *Store) ApplyRoomList(res proto.RoomListResult) (changed bool) {
	for _, raw := range slices.Concat(res.Joined, res.NotJoined) {
		changed = s.ApplyRoom(raw, FromFrame) || changed
	}
	s.setJoined(slices.Concat(res.NotJoined, res.Left), false)
	s.setJoined(res.Joined, true)
	return changed
}

// setJoined sets joined for the room_id of each object of list.
func (s *Store) setJoined(list []jsontext.Value, joined bool) {
	for _, raw := range list {
		var h struct {
			RoomID string `json:"room_id"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &h) == nil && proto.ValidOpaqueID(h.RoomID) {
			s.SetJoined(h.RoomID, joined)
		}
	}
}

// ApplyRoomUpdate applies a room_update: the room records of joined and
// updated, and the memberships (§4.2.3).
func (s *Store) ApplyRoomUpdate(u proto.RoomUpdate) (changed bool) {
	for _, raw := range slices.Concat(u.Joined, u.Updated) {
		changed = s.ApplyRoom(raw, FromFrame) || changed
	}
	for _, raw := range u.Memberships {
		changed = s.ApplyMembership(raw) || changed
	}
	s.setJoined(u.Joined, true)
	s.setJoined(u.Left, false)
	return changed
}
