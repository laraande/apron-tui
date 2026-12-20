package client

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The kept user objects (§3.3.1, docs/DESIGN.md §4.3): one per user_id, of
// every user, separate from the record store. Slice M2.4f1 keeps the
// user_id and the name only (B1); the other fields are kept once something
// draws them.

// MaxUsers is how many kept user objects a session holds (docs/DESIGN.md
// §4.6, slice M2.4f1 B5).
const MaxUsers = 50_000

// keepUsers is how many kept users capUsers leaves when it trims: a tenth
// below MaxUsers, so a full pass runs once per 5,000 users added, not on
// every frame at the limit (§5.6; found by the code and spec reviews).
const keepUsers = MaxUsers - MaxUsers/10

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
// (§3.3.1); you, the people index and room titles take no name.
type keptUsers struct {
	m map[string]keptUser
	// seq counts the changes, for the least recently changed (B5).
	seq uint64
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
	// newest's first name. At most MaxUsers: at the bound they are let go
	// (B5).
	pend map[string]bool
}

type keptUser struct {
	name string
	// absent: the complete object that replaced the kept one had no name
	// field (N168); name is "". A cleared name has absent false.
	absent bool
	at     uint64 // seq of its last change
}

// newest is the newest user_id of uid's account: the id whose olds hold
// uid, else uid. One map lookup: link points every id of a chain at the
// newest, never at an id that is itself linked on (renamed links old and
// the ids that stood for it to nu), and a self link is refused, so a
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

// put keeps name for uid alone, and reports whether it changed.
func (k *keptUsers) put(uid, name string, absent bool) bool {
	if uid == "" {
		return false
	}
	delete(k.pend, uid)
	if k.m == nil {
		k.m = map[string]keptUser{}
	}
	if u, ok := k.m[uid]; ok && u.name == name && u.absent == absent {
		return false
	}
	k.seq++
	k.m[uid] = keptUser{name, absent, k.seq}
	return true
}

// replace applies a complete object (B2): its name, or none: with no name
// field the kept object has no name (absent, N168), where a null name is a
// name cleared (N85).
func (k *keptUsers) replace(u proto.User) bool {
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
// for a user not kept.
func (k *keptUsers) merge(u proto.User) bool {
	if !u.Name.Set {
		return false
	}
	return k.set(u.UserID, u.Name.V)
}

// forget drops uid and its earlier user_ids (a removed account, B8).
func (k *keptUsers) forget(uid string) {
	for _, o := range k.olds[uid] {
		delete(k.m, o)
	}
	k.drop(uid)
}

// drop drops uid alone, its link to a newer id, and the link to its
// earlier user_ids, which no longer wait for a name.
func (k *keptUsers) drop(uid string) {
	k.seq++ // the name goes: the people index follows (people.go)
	delete(k.m, uid)
	delete(k.pend, uid)
	k.unlink(uid)
	for _, o := range k.olds[uid] {
		delete(k.pend, o)
		delete(k.owner, o)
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
	delete(k.owner, id)
	k.olds[nu] = slices.DeleteFunc(k.olds[nu], func(o string) bool { return o == id })
	if len(k.olds[nu]) == 0 {
		delete(k.olds, nu)
	}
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
	k.owner[id] = nu
	k.seq++ // the account's newest id changed: the people index follows (people.go)
	return true
}

// letPendGo drops every pending link (B5): run when pend is full, so ids
// linked before a name do not refuse every later link for the session.
// It runs once per MaxUsers links at most.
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
// not named (pend), so nu's first name reaches it; at MaxUsers such ids,
// the earlier ones are let go (B5). Past maxOldIDs ids of nu, the others
// are not linked, and keep the names they have. A nu that stood for old
// (an account taking back an earlier user_id) is no longer old's earlier
// id, so the two are never linked both ways. It returns the ids whose
// kept name changed.
func (k *keptUsers) renamed(old, nu string) []string {
	if old == "" || nu == "" || old == nu {
		return nil
	}
	if k.owner[nu] == old {
		k.unlink(nu) // taken back: nu is the newest id now
		delete(k.pend, nu)
	}
	var changed []string
	cur, ok := k.m[nu]
	if !ok {
		if was, kept := k.m[old]; kept {
			k.put(nu, was.name, was.absent)
			cur, ok, changed = k.m[nu], true, []string{nu}
		}
	}
	// nu may be linked on to a newer id (Y became Z, then X became Y): the
	// account's newest is that one, so every id has one hop to it.
	target := k.newest(nu)
	if k.owner[target] == old {
		k.unlink(target) // taken back, as nu is above
		delete(k.pend, target)
	}
	ids := append(slices.Clone(k.olds[old]), old)
	for _, id := range ids {
		_, kept := k.m[id]
		if id == nu || id != old && !kept && !k.pend[id] {
			continue // nu itself (linked back), or dropped since (capUsers)
		}
		if !ok && !kept {
			if len(k.pend) >= MaxUsers {
				k.letPendGo()
			}
			if k.pend == nil {
				k.pend = map[string]bool{}
			}
		}
		if id == target {
			continue
		}
		if !k.link(id, target) {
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

// decodeUsers is the user objects of a frame's users or members, those
// that decode with a user_id, read for their user_id and name only (B1):
// another field of the wrong type does not drop the object's name, as it
// did not before slice M2.4f1 (found by the code review).
func decodeUsers(list []jsontext.Value) []proto.User {
	var out []proto.User
	for _, raw := range list {
		var u struct {
			UserID string            `json:"user_id"`
			Name   proto.Opt[string] `json:"name,omitzero"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &u) == nil && u.UserID != "" {
			out = append(out, proto.User{UserID: u.UserID, Name: u.Name})
		}
	}
	return out
}

// capUsers trims the kept users to keepUsers once they are past MaxUsers
// (B5): first those in no kept room's member list who wrote no kept
// message (store.UsersHeld), then the least recently changed; your own is
// never dropped. It runs after each
// frame or result that keeps users (a listing, a room_update, a user
// notification, the auth and me results), once their users were applied.
func (l *loop) capUsers() {
	k := &l.st.users
	if len(k.m) <= MaxUsers {
		return
	}
	over := len(k.m) - keepUsers
	var held map[string]bool
	if l.store != nil {
		held = l.store.UsersHeld()
	}
	ids := make([]string, 0, len(k.m))
	for uid := range k.m {
		if uid != l.st.userID {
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
		return cmp.Compare(k.m[a].at, k.m[b].at)
	})
	for _, uid := range ids[:min(over, len(ids))] {
		k.drop(uid)
	}
}

// namesOf is the kept names of the users rows show (RoomView.Names): the
// authors of its messages and of the targets they quote, and the
// reactors (not another user kept with no name field, N168: the recorded
// name shows; you, under any of your IDs, are named by the kept name, ""
// when absent); nil when none of them is kept.
func (k *keptUsers) namesOf(rows []ViewRow, you string) map[string]string {
	var out map[string]string
	add := func(uid string) {
		// Your own absent name stays cleared (N168): your outbox rows
		// have no recorded object, so the user_id shows everywhere.
		if n, ok := k.m[uid]; ok && (!n.absent || k.newest(uid) == you) {
			if out == nil {
				out = map[string]string{}
			}
			out[uid] = n.name
		}
	}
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
	return out
}
