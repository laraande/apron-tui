package client

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The status, roles and seen kept of users (slice M4.4a1,
// docs/briefs/M4.4a1.md, B1-B7; docs/DESIGN.md §4.3), beside their names
// (users.go) and under the newest user_id of their account only, for the
// member list (members.go, slice M4.4a4). Your own status is never read from them: it
// comes from you alone (§4.5.2, status.go).

// MaxRoles is how many roles are kept for a user, and MaxFieldBytes how
// long a kept role or status is at most (docs/DESIGN.md §4.6, N203).
const (
	MaxRoles      = 16
	MaxFieldBytes = 256
)

// statusOffline is the shown status that seen goes with (§4.5.2).
const statusOffline = "offline"

// userMore is what is kept of a user beside the name.
type userMore struct {
	// status is the status as the server wrote it; "" is a value (no
	// status), told from none known by hasStatus.
	status    string
	hasStatus bool
	// seen is the log_id of when the status became offline; 0: none.
	seen store.LogID
	// roles are in the server's order; hasRoles: an object carried them,
	// also an empty list.
	roles    []string
	hasRoles bool
	at       uint64 // keptUsers.tick of its last change
}

func (m userMore) empty() bool { return !m.hasStatus && !m.hasRoles }

// size is what m counts for in the bytes of the kept users, its user_id
// aside.
func (m userMore) size() int {
	n := len(m.status)
	for _, r := range m.roles {
		n += len(r)
	}
	return n
}

func (m userMore) same(o userMore) bool {
	return m.status == o.status && m.hasStatus == o.hasStatus && m.seen == o.seen &&
		m.hasRoles == o.hasRoles && slices.Equal(m.roles, o.roles)
}

// setMore keeps m for uid, or drops uid's entry when m is empty; it does
// nothing when m says what is kept.
func (k *keptUsers) setMore(uid string, m userMore) {
	old, had := k.more[uid]
	_, named := k.m[uid]
	switch {
	case m.empty():
		if !had {
			return
		}
		k.bytes -= len(uid) + old.size()
		k.touch(uid)
		delete(k.more, uid)
		if !named {
			k.lone--
		}
	case had && old.same(m):
		return
	default:
		if had {
			k.bytes -= len(uid) + old.size()
		} else if !named {
			k.lone++
		}
		if k.more == nil {
			k.more = map[string]userMore{}
		}
		k.tick++
		k.touch(uid)
		m.at = k.tick
		k.more[uid] = m
		k.bytes += len(uid) + m.size()
		return
	}
	k.tick++
}

// noteState applies the status, roles and seen of a current object (B2,
// B3): a complete one replaces all three, another changes what it carries.
// An ID that stands for a newer one takes nothing: its object may be about
// another account (N94).
func (k *keptUsers) noteState(u proto.User, complete bool) {
	if u.UserID == "" {
		return
	}
	if _, linked := k.owner[u.UserID]; linked {
		return
	}
	was := k.more[u.UserID]
	next := was
	if complete {
		next = userMore{}
	}
	if u.Status.Set {
		next.status, next.hasStatus, next.seen = cutBytes(u.Status.V, MaxFieldBytes), true, 0
		if next.status == statusOffline {
			// §4.5.2: seen is taken only with offline. Without a valid one,
			// a complete object leaves none (§3.3.1), and another the held
			// one while the status stays offline.
			if lg, err := proto.ParseLogID(u.Seen.V); err == nil {
				next.seen = lg
			} else if !complete && was.status == statusOffline {
				next.seen = was.seen
			}
		}
	}
	if u.Roles.Set {
		next.roles, next.hasRoles = keptRoles(u.Roles.V), true
	}
	k.setMore(u.UserID, next)
}

// notYourStatus is the current object u as it is kept: of you, without the
// status and seen (§4.5.2, M4.4a1 B4: your status is what setStatus holds,
// and a chosen one, such as invisible, is not a shown one).
func (l *loop) notYourStatus(u proto.User) proto.User {
	if u.UserID == l.st.userID {
		u.Status, u.Seen = proto.Opt[string]{}, proto.Opt[string]{}
	}
	return u
}

// keptRoles is roles as they are kept (B7).
func keptRoles(roles []string) []string {
	var out []string
	for _, r := range roles {
		if len(out) >= MaxRoles {
			break
		}
		if r = cutBytes(r, MaxFieldBytes); r != "" {
			out = append(out, r)
		}
	}
	return out
}

// moveMore gives to what it lacks of from's, and drops from's (B6).
func (k *keptUsers) moveMore(from, to string) {
	f, ok := k.more[from]
	if !ok || from == to {
		return
	}
	k.setMore(from, userMore{})
	t := k.more[to]
	switch {
	case !t.hasStatus:
		t.status, t.hasStatus, t.seen = f.status, f.hasStatus, f.seen
	case t.status == statusOffline && t.seen == 0 && f.status == statusOffline:
		t.seen = f.seen
	}
	if !t.hasRoles {
		t.roles, t.hasRoles = f.roles, f.hasRoles
	}
	k.setMore(to, t)
}

// dropStatuses drops every kept status and seen; roles stay, as names do
// (§4.5.4, B5).
func (k *keptUsers) dropStatuses() {
	for uid := range k.more {
		k.dropStatus(uid)
	}
}

// dropStatus drops uid's status and seen. What stays keeps the tick it had:
// no object changed it, so a trim (capUsers) takes it in its turn.
func (k *keptUsers) dropStatus(uid string) {
	m := k.more[uid]
	at := m.at
	m.status, m.hasStatus, m.seen = "", false, 0
	k.setMore(uid, m)
	if m, ok := k.more[uid]; ok {
		m.at = at
		k.more[uid] = m
	}
}

// count is how many users are kept, by a name or by a state alone.
func (k *keptUsers) count() int { return len(k.m) + k.lone }

// changedAt is the tick of uid's last change.
func (k *keptUsers) changedAt(uid string) uint64 { return max(k.m[uid].at, k.more[uid].at) }

// cutBytes is s up to n bytes, ending at a rune's start; a cut one is a
// copy, so that the long one is not held.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.Clone(s[:n])
}

// noticeOpts writes out what proto.Unmarshal accepts (N29).
var noticeOpts = json.JoinOptions(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))

// cleanNotice is the params of a user notification without the fields of a
// wrong type in you, new and old, as decodeUsers reads an object (B2);
// params as they are when they are no object.
func cleanNotice(params jsontext.Value) jsontext.Value {
	var m map[string]jsontext.Value
	if params.Kind() != '{' || proto.Unmarshal(params, &m) != nil {
		return params
	}
	for _, key := range []string{"you", "new", "old"} {
		var u map[string]jsontext.Value
		if v := m[key]; v.Kind() != '{' || proto.Unmarshal(v, &u) != nil {
			continue
		}
		for _, f := range []string{"name", "avatar", "status", "seen"} {
			if _, ok := optField[string](u[f]); !ok {
				delete(u, f)
			}
		}
		if _, ok := optField[[]string](u["roles"]); !ok {
			delete(u, "roles")
		}
		if b, err := json.Marshal(u, noticeOpts); err == nil {
			m[key] = b
		}
	}
	b, err := json.Marshal(m, noticeOpts)
	if err != nil {
		return params
	}
	return b
}
