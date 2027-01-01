package client

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// roomOf is room id as the store holds it: its title, parent, and private
// flag from the room's record, or from raw (the frame's object) when the
// store refused the record; and whether the session tracks it, which it
// does only while the latest server frame has history: a track can outlive
// a frame without it until the listing.
func (l *loop) roomOf(id string, raw jsontext.Value) Room {
	r := Room{ID: id, Tracked: l.tracked(id) != nil && l.server != nil && l.server.HasCapability("history")}
	ri, ok := l.store.Room(id)
	if ok && ri.Record != nil {
		raw = ri.Record
	}
	if raw == nil {
		return r
	}
	var rec struct {
		Title   string `json:"title"`
		Parent  string `json:"parent_room_id"`
		Private bool   `json:"private"`
	}
	_ = proto.Unmarshal(raw, &rec) // best effort: from a member of the wrong type on, the fields stay empty
	// The description is read on its own (M3.2a3), so one of the wrong
	// type leaves the title, parent and lock read.
	var desc struct {
		Desc string `json:"description"`
	}
	_ = proto.Unmarshal(raw, &desc)
	r.Title, r.Description, r.Private = rec.Title, desc.Desc, rec.Private
	// N80: a parent that is not a valid id, or the room itself, is none.
	if proto.ValidOpaqueID(rec.Parent) && rec.Parent != id {
		r.Parent = rec.Parent
	}
	if namedByPeople(r) {
		ms, _ := l.store.Members(id)
		p := &People{Known: l.store.MembersListed(id)}
		for _, m := range ms {
			if m.UserID != l.st.userID {
				p.Others = append(p.Others, Person{UserID: m.UserID, Name: l.nameOf(m)})
			}
		}
		// N35: the total less the members held, you among them: the names,
		// you and the number together are the total. The members are the
		// listed IDs, so two IDs of one account are two of them. Without a
		// count, the server's or that of a list we cut (N37), the total is
		// what is held.
		if ok && ri.MemberCount >= 0 {
			_, total := l.store.Accounts(id, l.st.users.newest)
			p.More = max(total-len(ms), 0)
		}
		r.People = p
	}
	return r
}

// namedByPeople reports a room that may be named after its members:
// private and not a thread. The UI names it so when its title shows
// nothing, as the web client does (N85; the spec says to show the room_id,
// §4.2); the session cannot tell, as only sanitize can.
func namedByPeople(r Room) bool { return r.Private && r.Parent == "" }

// nameOf is a member's name: the kept current one (users.go), else the
// member's recorded object (§3.3.1); "" when neither has one. A user kept
// with no name field (N168) has none: the member's object is the one its
// complete object replaced (N136), so it is not a recorded name.
func (l *loop) nameOf(m store.Member) string {
	if n, ok := l.st.users.name(m.UserID); ok {
		return n
	}
	var u struct {
		Name *string `json:"name"`
	}
	if proto.Unmarshal(m.User, &u) == nil && u.Name != nil {
		return *u.Name
	}
	return ""
}

// peopleRooms is the rooms named after their people (N85) that hold one of
// uids, also one who left: those to send again when their names or links
// changed (a leave counts in the total too, N35).
func (l *loop) peopleRooms(uids []string) []string {
	if len(uids) == 0 {
		return nil
	}
	want := map[string]bool{}
	for _, uid := range uids {
		want[uid] = true
	}
	var out []string
	for _, id := range l.store.RoomIDs(true) {
		if namedByPeople(l.roomOf(id, nil)) {
			if l.store.HoldsMember(id, want) {
				out = append(out, id)
			}
		}
	}
	return out
}

// yourName is the name kept for you, and whether one is kept.
func (l *loop) yourName() (string, bool) { return l.st.users.name(l.st.userID) }

// noteYou sends YouUpdated when the name kept for you is no longer
// before (was: one was kept): a listing or a room_update that names you
// changes it as a user notification does (§3.3.3: the server MAY send
// none), and the UI's name, which /nick compares with (slice M3.1b3 B4),
// is the kept one (found by the second code review).
func (l *loop) noteYou(before string, was bool) {
	if l.st.userID == "" {
		return
	}
	if n, ok := l.yourName(); ok && (!was || n != before) {
		l.emit(YouUpdated{You: proto.User{UserID: l.st.userID, Name: proto.Some(n)}})
	}
}

// noteNames applies the complete objects of a listing's or a room_update's
// users to the kept users (slice M2.4f1 B2): one without a name field
// keeps none, and a null or empty name clears it (N85, N168: room_update's
// users are taken as complete as the listing's). It
// returns the rooms named after their people whose names changed, for a
// room_update to send again. A frame without users costs nothing.
func (l *loop) noteNames(users []jsontext.Value) (changed []string) {
	var uids []string
	for _, u := range decodeUsers(users) {
		u.User = l.notYourStatus(u.User)
		if u.badName {
			l.st.users.noteState(u.User, true)
		} else if l.st.users.replace(u.User) {
			uids = append(uids, l.st.users.withOlds(u.UserID)...)
		}
	}
	return l.peopleRooms(uids)
}

// noteMembers merges the current objects of the members[] of rooms (a
// listing's rooms, or a room_update's joined ones, "as in room_list",
// §4.2.1, §4.2.3) into the kept users (slice M2.4f1 B2), before the
// frame's users replace them (N136: answered, merged). It returns the
// rooms named after their people whose names changed, for a room_update
// to send again.
func (l *loop) noteMembers(rooms ...[]jsontext.Value) (changed []string) {
	var uids []string
	for _, raw := range slices.Concat(rooms...) {
		var r struct {
			Members []jsontext.Value `json:"members"`
		}
		if raw.Kind() == '{' && proto.Unmarshal(raw, &r) == nil {
			for _, u := range decodeUsers(r.Members) {
				u.User = l.notYourStatus(u.User)
				if u.badName {
					l.st.users.noteState(u.User, false)
				} else if l.st.users.merge(u.User) {
					uids = append(uids, l.st.users.withOlds(u.UserID)...)
				}
			}
		}
	}
	return l.peopleRooms(uids)
}

// endReused ends the link of each earlier user_id that live memberships
// give for a joining member: another account has it now (N94). Only an
// entry newer than what the store holds for the user in the room counts:
// a record delivered again, or late, may be the first account's own join.
// So it runs before the store applies the frame. A record of several
// members is no join: a live one carries one entry (§4.2.2), and before a
// server discards history it lists every current member in one record
// (§4.3.3), perhaps still under the first account's earlier user_id. It
// returns the user_ids whose link ended: a room that holds one counts an
// account more (N35).
func (l *loop) endReused(memberships []jsontext.Value) (ended []string) {
	for _, raw := range memberships {
		var ms struct {
			LogID   string `json:"log_id"`
			RoomID  string `json:"room_id"`
			Members []struct {
				User struct {
					UserID string `json:"user_id"`
				} `json:"user"`
				Joined bool `json:"joined"`
			} `json:"members"`
		}
		if proto.Unmarshal(raw, &ms) != nil || len(ms.Members) != 1 {
			continue
		}
		lg, err := proto.ParseLogID(ms.LogID)
		if err != nil {
			continue
		}
		if m := ms.Members[0]; m.Joined && l.store.MembershipNewer(ms.RoomID, m.User.UserID, lg) {
			if l.st.users.newest(m.User.UserID) != m.User.UserID {
				ended = append(ended, m.User.UserID)
			}
			l.st.users.exists(m.User.UserID)
		}
	}
	return ended
}

// noteJoiners takes the names that live memberships give for joining
// members, of every user (N85, slice M2.4f1 B4): a member who left,
// renamed while you shared no room (§3.3.3 sent you nothing), and joined
// again shows the new name (found by the re-check of the review fixes).
// It returns the rooms named after their people whose names changed.
func (l *loop) noteJoiners(memberships []jsontext.Value) (changed []string) {
	if len(memberships) == 0 {
		return nil
	}
	var uids []string
	for _, raw := range memberships {
		var ms struct {
			// Raw, as the store reads them: a wrong type in one entry
			// drops no other (M4.4a1 B2).
			Members []struct {
				User   jsontext.Value `json:"user"`
				Joined jsontext.Value `json:"joined"`
			} `json:"members"`
		}
		if proto.Unmarshal(raw, &ms) != nil {
			continue
		}
		var joiners []jsontext.Value
		for _, m := range ms.Members {
			if m.Joined.Kind() == 't' {
				joiners = append(joiners, m.User)
			}
		}
		for _, u := range decodeUsers(joiners) {
			// The name alone: a joiner's object is a recorded one.
			if l.st.users.merge(proto.User{UserID: u.UserID, Name: u.Name}) {
				uids = append(uids, l.st.users.withOlds(u.UserID)...)
			}
		}
	}
	return l.peopleRooms(uids)
}

// otherUser takes a user notification about someone else (§3.3.3), whose
// new the caller merged: a new user_id with old makes old stand for it, so
// old keeps its name now and after each later rename (N87, slice M2.4f1 B8),
// as logged records keep the old user_id, and a member listed under it takes
// the new name too. seq is the one of the kept users before the notification:
// when a name or a link of theirs changed since, the rooms named after them
// are sent again (N85; found by the code review), as a link that is made or
// ends changes how many accounts a room has, also with the name the same
// (N35).
func (l *loop) otherUser(nu, old *proto.User, seq uint64) {
	// Before the link: an ID past maxOldIDs ends its old one all the same.
	uids := l.st.users.withOlds(oldID(old))
	uids = append(uids, l.st.users.renamed(oldID(old), nu.UserID)...)
	l.renameAsked(oldID(old), nu.UserID, false) // M4.4a5 B7
	if l.st.users.seq == seq {
		return
	}
	uids = append(uids, l.st.users.withOlds(nu.UserID)...)
	l.resendPeople(l.peopleRooms(uids))
}

func oldID(u *proto.User) string {
	if u == nil {
		return ""
	}
	return u.UserID
}

// resendPeople sends again the rooms among ids that are named after their
// people, whose members or names changed (N85).
func (l *loop) resendPeople(ids []string) {
	var updated []Room
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if r := l.roomOf(id, nil); namedByPeople(r) {
			updated = append(updated, r)
		}
	}
	l.st.side.update(nil, updated, nil)
	l.sendRooms()
}
