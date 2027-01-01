package client

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The kept user objects (§3.3.1, docs/DESIGN.md §4.3): one per user_id, of
// every user, separate from the record store. The name is kept since slice
// M2.4f1; the status, roles and seen since slice M4.4a1 (userstate.go), for
// the member list. The avatar and ext are kept once something draws them.

// MaxUsers is how many kept user objects a session holds (docs/DESIGN.md
// §4.6, slice M2.4f1 B5).
const MaxUsers = 50_000

// keepUsers is how many kept users capUsers leaves when it trims: a tenth
// below MaxUsers, so a full pass runs once per 5,000 users added, not on
// every frame at the limit (§5.6; found by the code and spec reviews).
const keepUsers = MaxUsers - MaxUsers/10

// MaxUserBytes is how many bytes the kept users of one server hold at most
// (docs/DESIGN.md §4.6): each kept user_id and name, both ids of each link
// to an earlier user_id, and each user's status and roles (userstate.go). Counts alone do not bound memory (§5.6).
const MaxUserBytes = 32 << 20

// keepUserBytes is what capUsers leaves when it trims for bytes: nine
// tenths of MaxUserBytes, so a full pass runs once per 3.2 MiB counted past
// it, not on every frame. A name counts once more for each earlier user_id
// linked to it, so a server that links many starts one with fewer bytes
// received (docs/DESIGN.md §9.10).
const keepUserBytes = MaxUserBytes / 10 * 9

// MaxNameBytes is how long a kept name is at most (docs/DESIGN.md §4.6). The
// screen shows 64 cells and 2,048 bytes of a name at most.
const MaxNameBytes = 4096

// maxOldIDs is how many earlier user_ids one account keeps linked
// (N87, B8): each rename walks them, so a server that links more cannot
// make every later notification slower (§5.6). An old id past it keeps
// the name it has, without later renames (found by the code and spec
// reviews).
const maxOldIDs = 64

// keptUsers is the kept user objects of one server, by user_id. A user is
// kept once a current object was applied: name "" is a name cleared (a
// merged ""), shown as the user_id (B3), never the recorded name. A
// complete object with no name field keeps no name at all (absent, N168):
// another user's message then shows its recorded name in the pane
// (§3.3.1), and so does the people index for a sender it knows only by their
// messages (N86); you, its other people and room titles take no name.
type keptUsers struct {
	m map[string]keptUser
	// seq counts the changes of names and links, which the people index
	// follows.
	seq uint64
	// more are the status, roles and seen of users, by the newest user_id
	// of their account (userstate.go). lone counts those with no entry in m.
	more map[string]userMore
	lone int
	// tick counts the changes of names, links and more, for the least
	// recently changed (B5).
	tick uint64
	// watched are the IDs of the member list shown, and touched counts the
	// changes of their names, links and more (members.go).
	watched map[string]bool
	touched uint64
	// olds are the earlier user_ids of an account, by its newest one: a
	// user notification's old stands for its new (§3.3.3, docs/DESIGN.md
	// §4.3), and logged records keep the old user_id, so each takes every
	// later name of the newest (N87, B8). At most maxOldIDs each, and
	// each id is kept or in pend.
	olds map[string][]string
	// owner is the newest id whose olds hold each linked id: an id is
	// linked to one account only, the latest that named it old.
	owner map[string]string
	// pend are the ids in olds that no current object named yet: linked
	// by a user notification before either id was kept, they take the
	// newest's first name. At most MaxUsers: at the bound, and first when
	// the kept users pass MaxUserBytes, they are let go (B5).
	pend map[string]bool
	// bytes is what m, owner and more hold: the user_id and name of each
	// kept user, both ids of each link, and each entry of more, a string held
	// twice counted twice. Every change of them goes through keep, remove,
	// own, disown and setMore.
	bytes int
	// taken are the ids another account took over (existsAs, otherHas; N94),
	// kept or not: messages under one may be the first account's, so the
	// name they record does not count in the people index. A mark stays when
	// the kept user is trimmed or the account removed, as those messages do;
	// only the bound lets it go.
	taken takenIDs
}

// maxTakenIDs and maxTakenBytes are how many ids taken over by another
// account are marked, and how many bytes they have (docs/DESIGN.md §4.6):
// past either the oldest marks go.
const (
	maxTakenIDs   = 4096
	maxTakenBytes = 1 << 20
)

// takenIDs is a bounded set of user_ids: order holds those of m, the oldest
// first, and bytes counts them once.
type takenIDs struct {
	m     map[string]bool
	order []string
	bytes int
}

func (s *takenIDs) add(id string) {
	if s.m[id] {
		return
	}
	if s.m == nil {
		s.m = map[string]bool{}
	}
	s.m[id] = true
	s.order = append(s.order, id)
	s.bytes += len(id)
	for len(s.order) > maxTakenIDs || s.bytes > maxTakenBytes {
		old := s.order[0]
		s.order[0] = "" // not held by the array
		s.order = s.order[1:]
		s.bytes -= len(old)
		delete(s.m, old)
	}
}

type keptUser struct {
	name string
	// absent: the complete object that replaced the kept one had no name
	// field (N168); name is "". A cleared name has absent false.
	absent bool
	at     uint64 // tick of its last change
}

// watch sets the IDs whose changes touched counts.
func (k *keptUsers) watch(ids []string) {
	k.watched = make(map[string]bool, len(ids))
	for _, id := range ids {
		k.watched[id] = true
	}
}

// touch counts a change of uid's when the list shown has them.
func (k *keptUsers) touch(uid string) {
	if k.watched[uid] {
		k.touched++
	}
}

// keep holds u for uid, and remove drops it.
func (k *keptUsers) keep(uid string, u keptUser) {
	k.remove(uid)
	if k.m == nil {
		k.m = map[string]keptUser{}
	}
	k.m[uid] = u
	k.bytes += len(uid) + len(u.name)
	if _, ok := k.more[uid]; ok {
		k.lone--
	}
}

func (k *keptUsers) remove(uid string) {
	if u, ok := k.m[uid]; ok {
		k.bytes -= len(uid) + len(u.name)
		delete(k.m, uid)
		if _, more := k.more[uid]; more {
			k.lone++
		}
	}
}

// own links id to nu in owner, and disown takes id's link out of it.
func (k *keptUsers) own(id, nu string) {
	k.disown(id)
	k.owner[id] = nu
	k.bytes += len(id) + len(nu)
}

func (k *keptUsers) disown(id string) {
	if nu, ok := k.owner[id]; ok {
		k.bytes -= len(id) + len(nu)
		delete(k.owner, id)
	}
}

// keptName is name as it is kept (N203: the spec sets no length): up to
// MaxNameBytes, ending at a rune's start. A cut one is a copy, so that the
// long one is not held; a shorter name is as it is.
func keptName(name string) string {
	if len(name) <= MaxNameBytes {
		return name
	}
	n := MaxNameBytes
	for n > 0 && !utf8.RuneStart(name[n]) {
		n--
	}
	// Bytes that are no rune, before the cut.
	for n > 0 {
		if r, size := utf8.DecodeLastRuneInString(name[:n]); r != utf8.RuneError || size != 1 {
			break
		}
		n--
	}
	return strings.Clone(name[:n])
}

// keptYou is u with its name as it is kept: what the UI is told of you, so
// that its name for you is the one the rows show (N203).
func keptYou(u proto.User) proto.User {
	u.Name.V = keptName(u.Name.V)
	return u
}

// NameHeld reports whether typed is the name held for you, exactly (N142).
// It is never so for a name long enough to be the start of a cut one: a cut
// leaves more than MaxNameBytes - utf8.UTFMax bytes.
func NameHeld(held, typed string) bool {
	return len(typed) <= MaxNameBytes-utf8.UTFMax && held == typed
}

// newest is the newest user_id of uid's account: the id whose olds hold
// uid, else uid. One map lookup: link points every id of a chain at the
// newest, never at an id that is itself linked on (renamed links old and
// the ids that stood for it to nu, which it first unlinks), so a
// hostile server's links cannot make it loop (B8, B11).
func (k *keptUsers) newest(uid string) string {
	if nu, ok := k.owner[uid]; ok {
		return nu
	}
	return uid
}

// name is uid's kept name, and whether uid is kept.
func (k *keptUsers) name(uid string) (string, bool) {
	u, ok := k.m[uid]
	return u.name, ok
}

// set keeps name for uid and for its earlier user_ids (olds), and reports
// whether uid's changed. It walks at most maxOldIDs ids.
func (k *keptUsers) set(uid, name string) bool { return k.setAs(uid, name, false) }

// setAs is set for a name that may be absent (N168).
func (k *keptUsers) setAs(uid, name string, absent bool) bool {
	name = keptName(name) // one copy for all the ids
	changed := k.put(uid, name, absent)
	for _, o := range k.olds[uid] {
		k.put(o, name, absent)
	}
	return changed
}

// withOlds is uid and its earlier user_ids (olds): those a change of uid's
// kept name changes.
func (k *keptUsers) withOlds(uid string) []string {
	return append([]string{uid}, k.olds[uid]...)
}

// put keeps name, already as it is kept (keptName), for uid alone, and
// reports whether it changed.
func (k *keptUsers) put(uid, name string, absent bool) bool {
	if uid == "" {
		return false
	}
	delete(k.pend, uid)
	if u, ok := k.m[uid]; ok && u.name == name && u.absent == absent {
		return false
	}
	k.seq++
	k.tick++
	k.touch(uid)
	k.keep(uid, keptUser{name: name, absent: absent, at: k.tick})
	return true
}

// replace applies a complete object (B2): its name, or none: with no name
// field the kept object has no name (absent, N168), where a null name is a
// name cleared (N85). Its status, roles and seen replace too
// (noteState). It reports whether the name changed.
func (k *keptUsers) replace(u proto.User) bool {
	k.noteState(u, true)
	return k.setAs(u.UserID, u.Name.V, !u.Name.Set)
}

// absent reports whether uid is kept with no name field (N168): the pane
// shows another user's recorded name for it.
func (k *keptUsers) absent(uid string) bool {
	u, ok := k.m[uid]
	return ok && u.absent
}

// merge applies another current object (B2): a present name replaces, ""
// (or null) clears, an absent one leaves the kept name, and keeps nothing
// for a user not kept. Its status, roles and seen merge too (noteState).
// It reports whether the name changed.
func (k *keptUsers) merge(u proto.User) bool {
	k.noteState(u, false)
	if !u.Name.Set {
		return false
	}
	return k.set(u.UserID, u.Name.V)
}

// forget drops uid and its earlier user_ids (a removed account, B8).
func (k *keptUsers) forget(uid string) {
	for _, o := range k.olds[uid] {
		k.remove(o)
		k.setMore(o, userMore{})
	}
	k.drop(uid)
}

// drop drops uid alone, its link to a newer id, and the link to its
// earlier user_ids, which no longer wait for a name.
func (k *keptUsers) drop(uid string) {
	k.seq++ // the name goes: the people index follows (people.go)
	k.tick++
	k.touch(uid)
	k.remove(uid)
	k.setMore(uid, userMore{})
	delete(k.pend, uid)
	k.unlink(uid)
	for _, o := range k.olds[uid] {
		delete(k.pend, o)
		k.disown(o)
	}
	delete(k.olds, uid)
}

// unlink takes id out of the olds of the account it is linked to, if any.
func (k *keptUsers) unlink(id string) {
	nu, ok := k.owner[id]
	if !ok {
		return
	}
	k.seq++ // id's newest user_id changes: the people index follows
	k.tick++
	k.touch(id)
	k.disown(id)
	k.olds[nu] = slices.DeleteFunc(k.olds[nu], func(o string) bool { return o == id })
	if len(k.olds[nu]) == 0 {
		delete(k.olds, nu)
	}
}

// exists takes id as the newest of its account from now on (N94): the
// server named it as one that exists, after it stood for a newer user_id,
// so another account has it now, or the same one took it back (renamed
// then links the id it left). It keeps the name it has until a current
// object names it, or takes another account's (reused). An id not linked is
// left as it is.
func (k *keptUsers) exists(id string) { k.existsAs(id, "") }

// existsAs is exists for an id that a user notification names as the new
// user_id of old's account ("" when it names none). Unless that is the
// account id stood for, which took it back, id is marked as taken over.
func (k *keptUsers) existsAs(id, old string) {
	nu, ok := k.owner[id]
	if !ok {
		return
	}
	// Before the unlink: old may be id itself, which tells nothing.
	back := old != "" && old != id && k.newest(old) == nu
	delete(k.pend, id)
	k.unlink(id)
	if !back {
		k.taken.add(id)
		k.setMore(id, userMore{}) // none of the first account's (M4.4a1 B6)
	}
}

// otherHas reports whether id, which a user notification names as the old
// user_id of nu's account, stands for another account's newer one: nu's
// account took it over unseen, before it changed to nu (N94). It is asked
// before existsAs ends nu's own link, which tells an account that moves
// among its own ids.
func (k *keptUsers) otherHas(id, nu string) bool {
	owner, ok := k.owner[id]
	return ok && owner != k.newest(nu)
}

// reused is existsAs for an id that a user notification names as the new
// user_id of old's account, with no name. The name left out did not change
// (§3.3.3), so when id stood for another account's newer user_id, it takes
// old's kept name, a cleared or absent one too, as an id not kept does
// (renamed). With old not kept, it is kept with no name (absent, N168) until
// one comes: the name it had is the first account's (N94). An account that
// takes back an earlier id of its own keeps its name.
func (k *keptUsers) reused(id, old string) {
	nu, linked := k.owner[id]
	k.existsAs(id, old)
	if !linked || old == "" || old == id || k.newest(old) == nu {
		return
	}
	was, kept := k.m[old]
	k.put(id, was.name, was.absent || !kept)
}

// link adds id to nu's olds, unless nu holds maxOldIDs already; it moves
// an id linked to another account. It reports whether id is linked: one
// it does not link is taken out of the olds of another account too, and
// stops waiting for a name (pend), so it keeps the name it has.
func (k *keptUsers) link(id, nu string) bool {
	if k.owner[id] == nu {
		return true
	}
	k.unlink(id)
	if len(k.olds[nu]) >= maxOldIDs {
		delete(k.pend, id)
		return false
	}
	if k.olds == nil {
		k.olds, k.owner = map[string][]string{}, map[string]string{}
	}
	k.olds[nu] = append(k.olds[nu], id)
	k.own(id, nu)
	k.seq++ // the account's newest id changed: the people index follows (people.go)
	k.tick++
	k.touch(id)
	k.moveMore(id, nu)
	return true
}

// letPendGo drops every pending link (B5): run when pend is full, so ids
// linked before a name do not refuse every later link for the session, and
// first when the kept users pass MaxUserBytes (capUsers).
func (k *keptUsers) letPendGo() {
	for id := range k.pend {
		k.unlink(id)
	}
	clear(k.pend)
}

// renamed takes a user notification's old user_id as the same account as
// nu from now on (§3.3.3, N87, B8): old, and the ids that stood for it,
// take nu's kept name now and at each later change. A nu not kept takes
// old's kept name, a name cleared too: the notification may leave an
// unchanged name out (§3.3.3). When neither is kept, old is still linked,
// not named (pend), so nu's first name reaches it; at MaxUsers such ids, or
// past MaxUserBytes (capUsers), the earlier ones are let go (B5). Past maxOldIDs ids of nu, the others
// are not linked, and keep the names they have. A nu that stood for a
// newer id no longer does (N94): the notifications of a connection arrive
// in order, so its account gave it up before, and nu is another account's
// now, or its own again when old is that newer id. So nu is the newest
// id, one hop from each, and no two are linked both ways. It returns the
// ids whose kept name changed.
func (k *keptUsers) renamed(old, nu string) []string {
	if old == "" || nu == "" || old == nu {
		return nil
	}
	k.existsAs(nu, old)
	// M4.4a1 B6: nu takes the status, roles and seen it lacks, also past
	// maxOldIDs.
	k.moveMore(old, nu)
	var changed []string
	cur, ok := k.m[nu]
	if !ok {
		if was, kept := k.m[old]; kept {
			k.put(nu, was.name, was.absent)
			cur, ok, changed = k.m[nu], true, []string{nu}
		}
	}
	ids := append(slices.Clone(k.olds[old]), old)
	for _, id := range ids {
		_, kept := k.m[id]
		if id != old && !kept && !k.pend[id] {
			continue // dropped since (capUsers)
		}
		if !ok && !kept {
			if len(k.pend) >= MaxUsers {
				k.letPendGo()
			}
			if k.pend == nil {
				k.pend = map[string]bool{}
			}
		}
		if !k.link(id, nu) {
			continue // past maxOldIDs: keeps its own name
		}
		if !ok && !kept {
			k.pend[id] = true
		}
		if ok && k.put(id, cur.name, cur.absent) {
			changed = append(changed, id)
		}
	}
	return changed
}

// userObj is a user object of a frame as read: badName, its name has a
// wrong type, so nothing of the name is applied.
type userObj struct {
	proto.User
	badName bool
}

// decodeUsers is the user objects of a frame's users or members, those
// that decode with a user_id, read for their user_id, name, status, roles
// and seen (M4.4a1 B1, B2). Each field is read on its own: one of the wrong
// type is as if left out, and never drops another.
func decodeUsers(list []jsontext.Value) []userObj {
	var out []userObj
	for _, raw := range list {
		var u struct {
			UserID string         `json:"user_id"`
			Name   jsontext.Value `json:"name,omitzero"`
			Status jsontext.Value `json:"status,omitzero"`
			Roles  jsontext.Value `json:"roles,omitzero"`
			Seen   jsontext.Value `json:"seen,omitzero"`
		}
		if raw.Kind() != '{' || proto.Unmarshal(raw, &u) != nil || u.UserID == "" {
			continue
		}
		o := userObj{User: proto.User{UserID: u.UserID}}
		var ok bool
		if o.Name, ok = optField[string](u.Name); !ok {
			o.badName = true
		}
		o.Status, _ = optField[string](u.Status)
		o.Roles, _ = optField[[]string](u.Roles)
		o.Seen, _ = optField[string](u.Seen)
		out = append(out, o)
	}
	return out
}

// optField reads one member of an object, nil when it is absent; ok is
// false when it has a wrong type, and the Opt is then unset.
func optField[T any](v jsontext.Value) (o proto.Opt[T], ok bool) {
	if v == nil {
		return o, true
	}
	if proto.Unmarshal(v, &o) != nil {
		return proto.Opt[T]{}, false
	}
	return o, true
}

// capUsers trims the kept users once they are past MaxUsers, to keepUsers,
// or past MaxUserBytes, to keepUserBytes (B5): first those in no kept room's
// member list who wrote no kept message (store.UsersHeld), then the least
// recently changed. Your current user_id is never dropped; an earlier one
// (N87) can be: were each kept, a server that links maxOldIDs long ids to
// you would hold the bytes above the limit for ever. Past MaxUserBytes the
// links that wait for a name go before any user, and when that brings the
// bytes under the limit, no user goes for them. It runs after each frame or
// result that keeps users (a listing, a room_update, a user notification,
// the auth and me results), once their users were applied.
func (l *loop) capUsers() {
	k := &l.st.users
	if k.count() <= MaxUsers && k.bytes <= MaxUserBytes {
		return
	}
	if k.bytes > MaxUserBytes {
		k.letPendGo()
	}
	// Each limit trims below itself only when it is the one passed.
	users, size := MaxUsers, MaxUserBytes
	if k.count() > MaxUsers {
		users = keepUsers
	}
	if k.bytes > MaxUserBytes {
		size = keepUserBytes
	}
	if k.count() <= users && k.bytes <= size {
		return
	}
	var held map[string]bool
	if l.store != nil {
		held = l.store.UsersHeld()
		// The lists and messages may have an earlier user_id, and the
		// state is kept under the newest (M4.4a1 B6).
		for _, uid := range slices.Collect(maps.Keys(held)) {
			held[k.newest(uid)] = true
		}
	}
	ids := make([]string, 0, k.count())
	for uid := range k.m {
		if uid != l.st.userID {
			ids = append(ids, uid)
		}
	}
	for uid := range k.more {
		if _, named := k.m[uid]; !named && uid != l.st.userID {
			ids = append(ids, uid)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		ha, hb := held[a], held[b]
		if ha != hb {
			if ha {
				return 1
			}
			return -1
		}
		return cmp.Compare(k.changedAt(a), k.changedAt(b))
	})
	for _, uid := range ids {
		if k.count() <= users && k.bytes <= size {
			break
		}
		k.drop(uid)
	}
}

// shownName is uid's kept name where it is shown before the recorded one.
// Your own absent name stays cleared (N168): your outbox rows have no
// recorded object, so the user_id shows everywhere.
func (k *keptUsers) shownName(uid, you string) (string, bool) {
	u, ok := k.m[uid]
	if !ok || u.absent && k.newest(uid) != you {
		return "", false
	}
	return u.name, true
}

// namesOf is the kept names of the users rows show (RoomView.Names): the
// authors of its messages and of the targets they quote, and the
// reactors (not another user kept with no name field, N168: the recorded
// name shows; you, under any of your IDs, are named by the kept name, ""
// when absent); nil when none of them is kept.
func (k *keptUsers) namesOf(rows []ViewRow, you string) map[string]string {
	var out map[string]string
	shownUsers(rows, func(uid string) {
		if name, ok := k.shownName(uid, you); ok {
			if out == nil {
				out = map[string]string{}
			}
			out[uid] = name
		}
	})
	return out
}

// newestOf is the newest user_id of each user rows show who is under an
// earlier one of their account (RoomView.Newest, N87); nil when none is.
func (k *keptUsers) newestOf(rows []ViewRow) map[string]string {
	var out map[string]string
	shownUsers(rows, func(uid string) {
		if nu := k.newest(uid); nu != uid {
			if out == nil {
				out = map[string]string{}
			}
			out[uid] = nu
		}
	})
	return out
}

// shownUsers calls add for each user rows show: the authors of its messages
// and of the targets they quote, and the reactors, once for each time a row
// shows them.
func shownUsers(rows []ViewRow, add func(uid string)) {
	for _, r := range rows {
		if r.Kind != store.RowMessage {
			continue
		}
		add(r.Msg.From)
		if r.Reply != nil {
			add(r.Reply.From)
		}
		for _, x := range r.Reactions {
			for _, uid := range x.UserIDs {
				add(uid)
			}
		}
	}
}
