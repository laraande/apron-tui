package store

import (
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func msgFrom(id int, room, from string) jsontext.Value {
	return jsontext.Value(fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":%q,"from":{"user_id":%q},"body":{"text":"t"}}`, id, id, room, from))
}

// N74: another account's removal forgets its messages, and one row per run
// of them takes their place, with their number; later records of theirs
// are ignored; a reply to one of them quotes nothing.
func TestN74_ForgetUserLeavesARowPerRun(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 100)
	for _, m := range []struct {
		id   int
		from string
	}{{10, "ada"}, {11, "erin"}, {12, "erin"}, {13, "carol"}, {14, "erin"}, {15, "ada"}} {
		s.ApplyMessage(msgFrom(m.id, "r", m.from))
	}
	s.ApplyMessage(jsontext.Value(`{"message_id":"16","log_id":"16","room_id":"r","from":{"user_id":"ada"},"body":{},"reply_to":{"message_id":"14"}}`))
	s.ApplyReactions(jsontext.Value(`{"log_id":"17","message_id":"10","room_id":"r","reactions":[{"from":{"user_id":"erin"},"emojis":["x"]},{"from":{"user_id":"bob"},"emojis":["y"]}]}`))
	rooms := s.ForgetUser("erin")
	if len(rooms) != 1 || rooms[0] != "r" {
		t.Errorf("rooms %v", rooms)
	}
	if _, rows := s.View("r"); rowsString(rows) != "start 10 removed(2) 13 removed(1) 15 16" {
		t.Errorf("rows %s", rowsString(rows))
	}
	if _, ok := s.Message(14); ok {
		t.Error("message 14 kept")
	}
	if r := s.Reactions(10); len(r) != 1 || r[0].UserIDs[0] != "bob" {
		t.Errorf("reactions %+v", r)
	}
	// A page sent before the removal brings nothing back.
	if s.ApplyMessage(msgFrom(18, "r", "erin")) {
		t.Error("a later record of the removed account applied")
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// N74: the removed account's member entries go; a room without its
// messages is not reported.
func TestN74_ForgetUserMembers(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(jsontext.Value(`{"room_id":"r","members":[{"user_id":"erin"},{"user_id":"ada"}]}`), FromFrame)
	s.ApplyMessage(msgFrom(10, "q", "ada"))
	rooms := s.ForgetUser("erin")
	if len(rooms) != 1 || rooms[0] != "r" {
		t.Errorf("rooms %v", rooms)
	}
	ms, _ := s.Members("r")
	for _, m := range ms {
		if m.UserID == "erin" {
			t.Errorf("erin still a member: %+v", ms)
		}
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
	if s.ForgetUser("") != nil {
		t.Error("an empty user_id forgot something")
	}
}

// A room in direct mode that eviction trimmed says that what went is not
// kept (the M2.2e mockup); a room with segments shows the older row
// instead.
func TestN92_TrimmedDirectRoomSaysNotKept(t *testing.T) {
	s := New(Config{History: true, Limits: Limits{RoomMessages: 4, RoomMessagesKeep: 2}})
	s.SetJoined("d", true)
	for i := range 6 {
		s.ApplyMessage(msg(10+i, 10+i, "d"))
	}
	s.Evict()
	if mode, rows := s.View("d"); mode != Direct || rowsString(rows) != "memory 14 15" {
		t.Errorf("direct: mode %v rows %s", mode, rowsString(rows))
	}
	s.ResetRoom("d")
	if _, rows := s.View("d"); rowsString(rows) != "" {
		t.Errorf("after reset: rows %s", rowsString(rows))
	}
	s.SetJoined("c", true)
	s.Cover("c", 1, 15)
	for i := range 6 {
		s.ApplyMessage(msg(10+i, 10+i, "c"))
	}
	s.Evict()
	if mode, rows := s.View("c"); mode != Covered || rowsString(rows) != "older 14 15" {
		t.Errorf("covered: mode %v rows %s", mode, rowsString(rows))
	}
}

// A room in direct mode on a server without history starts with a row
// that says so (the M2.2e mockup); with history it does not, and the
// memory row takes its place once trimmed.
func TestNoHistoryTopRow(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msg(10, 10, "r"))
	if _, rows := s.View("r"); rowsString(rows) != "nohistorytop 10" {
		t.Errorf("rows %s", rowsString(rows))
	}
	s.SetHistory(true)
	if _, rows := s.View("r"); rowsString(rows) != "10" {
		t.Errorf("with history: rows %s", rowsString(rows))
	}
}

// N74: later records of a removed account are ignored whatever their
// kind: reaction sets, memberships, and member lists too (the M2.2e
// reviews). Their positions still count (§6.6).
func TestN74_LaterRecordsOfEveryKindIgnored(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyMessage(msgFrom(10, "r", "ada"))
	s.ForgetUser("erin")
	s.ApplyReactions(jsontext.Value(`{"log_id":"11","message_id":"10","room_id":"r","reactions":[{"from":{"user_id":"erin"},"emojis":["x"]}]}`))
	s.ApplyMembership(jsontext.Value(`{"log_id":"12","room_id":"r","members":[{"user":{"user_id":"erin"},"joined":true}]}`))
	s.ApplyRoom(jsontext.Value(`{"room_id":"q","log_id":"13","members":[{"user_id":"erin"},{"user_id":"ada"}]}`), FromFrame)
	s.ApplyMessage(msgFrom(20, "r", "erin"))
	if r := s.Reactions(10); len(r) != 0 {
		t.Errorf("reactions %+v", r)
	}
	for _, room := range []string{"r", "q"} {
		ms, _ := s.Members(room)
		for _, m := range ms {
			if m.UserID == "erin" {
				t.Errorf("%s: erin a member", room)
			}
		}
	}
	if info, _ := s.Room("r"); info.Head != 20 {
		t.Errorf("head %d", info.Head)
	}
	if got, want := s.Bytes(), recount(s); got != want {
		t.Errorf("Bytes() = %d, recount = %d", got, want)
	}
}

// N74, N35: later memberships and member lists under an earlier user_id of a
// removed account are ignored as those under its newest are, and its messages
// and reactions are not. It ends as for the newest one (N94).
func TestN74_EarlierIDsNoMembersLater(t *testing.T) {
	s := New(Config{History: true})
	s.ApplyRoom(listFrame{pos: 100, count: 40, ids: []string{"a", "b"}}.raw(), FromFrame)
	s.ApplyMessage(msgFrom(50, "r", "a"))
	s.ForgetUser("n", "a")
	check := func(step string, held, total int) {
		t.Helper()
		ms, n := s.Accounts("r", own)
		if len(ms) != held || n != total {
			t.Errorf("%s: held %d total %d, want %d %d", step, len(ms), n, held, total)
		}
		if got, want := s.Bytes(), recount(s); got != want {
			t.Errorf("%s: Bytes() = %d, recount = %d", step, got, want)
		}
	}
	check("removed", 1, 39)
	s.ApplyMembership(rec{110, true, []string{"a"}}.raw())
	check("a late join", 1, 39)
	s.ApplyMembership(rec{111, false, []string{"a"}}.raw())
	check("a late leave", 1, 39)
	s.ApplyMembership(rec{112, true, []string{"a", "c"}}.raw())
	check("with another", 2, 39)
	s.ApplyRoom(listFrame{pos: 120, count: 39, ids: []string{"a", "b"}}.raw(), FromFrame)
	check("a list", 1, 39)
	if !s.RemovedMember("a") || !s.RemovedMember("n") || s.RemovedMember("b") || s.Removed("a") {
		t.Error("who is removed")
	}
	if _, ok := s.Message(50); !ok || !s.ApplyMessage(msgFrom(51, "r", "a")) {
		t.Error("a message under the earlier ID went or was ignored")
	}
	if !s.ApplyReactions(jsontext.Value(`{"log_id":"121","message_id":"50","room_id":"r","reactions":[{"from":{"user_id":"a"},"emojis":["x"]}]}`)) {
		t.Error("a reaction under the earlier ID was ignored")
	}
	s.Unremove("a")
	s.ApplyMembership(rec{130, true, []string{"a"}}.raw())
	check("named again", 2, 40)
	s.ForgetUser("m", "a")
	check("removed again", 1, 39)
	s.NewConnection()
	s.ApplyMembership(rec{140, true, []string{"a"}}.raw())
	check("a new connection", 2, 40)
}

// N74: the earlier user_ids remembered are bounded, apart from the removed
// accounts, so that one with many does not push out another's.
func TestN74_EarlierIDsBounded(t *testing.T) {
	s := New(Config{History: true})
	s.ForgetUser("erin")
	for i := range maxRemoved {
		s.ForgetUser("dot", fmt.Sprintf("x%d", i), fmt.Sprintf("y%d", i))
	}
	if len(s.removedOlds) != maxRemoved || !s.Removed("erin") || !s.Removed("dot") {
		t.Errorf("%d earlier IDs, erin %v, dot %v", len(s.removedOlds), s.Removed("erin"), s.Removed("dot"))
	}
}

// N74: the user_ids remembered of removed accounts are at most maxRemovedBytes
// in all, earlier ones go first, and the running number is a fresh count's.
func TestN74_RemovedIDsBytesBounded(t *testing.T) {
	s := New(Config{History: true})
	check := func(step string) {
		t.Helper()
		n := 0
		for _, set := range []map[string]bool{s.removed, s.removedOlds} {
			for id := range set {
				n += len(id)
			}
		}
		if s.removedBytes != n || n > maxRemovedBytes {
			t.Fatalf("%s: %d bytes counted, %d held", step, s.removedBytes, n)
		}
	}
	long := func(i, n int) string { return fmt.Sprintf("%03d", i) + strings.Repeat("x", n-3) }
	for i := range 60 {
		s.ForgetUser(fmt.Sprintf("n%d", i), long(i, maxRemovedBytes/3))
		check("earlier IDs")
	}
	for i := range 60 {
		if !s.Removed(fmt.Sprintf("n%d", i)) {
			t.Errorf("n%d was pushed out by earlier IDs", i)
		}
	}
	if len(s.removedOlds) != 2 {
		t.Errorf("%d earlier IDs held, want 2", len(s.removedOlds))
	}
	// As long as the limit, and one past it.
	if s.ForgetUser(long(1, maxRemovedBytes+1)); s.Removed(long(1, maxRemovedBytes+1)) || !s.Removed("n1") {
		t.Error("an ID past the limit alone was remembered, or pushed out another")
	}
	full := long(2, maxRemovedBytes)
	if s.ForgetUser(full, "x"); !s.Removed(full) || s.RemovedMember("x") || s.RemovedMember("n1") {
		t.Error("an ID of the whole limit")
	}
	check("the whole limit")
	s.NewConnection()
	check("a new connection")
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		id := func() string { i := rnd.IntN(12); return long(i, 3+i*maxRemovedBytes/40) }
		switch rnd.IntN(8) {
		case 0, 1, 2:
			s.ForgetUser(id(), id(), id())
		case 3, 4:
			s.ForgetUser(id())
		case 5, 6:
			s.Unremove(id())
		default:
			if rnd.IntN(20) == 0 {
				s.NewConnection()
			}
		}
		check("at random")
	}
}

// N94: a removal is remembered for the connection only, and until a user
// notification names the user_id as an account that exists: a user_id
// given to a new account later is not ignored.
func TestN94_RemovedUserIDReused(t *testing.T) {
	s := New(Config{History: true})
	s.ForgetUser("erin")
	s.Unremove("erin")
	if !s.ApplyMessage(msgFrom(10, "r", "erin")) {
		t.Error("named again: ignored")
	}
	s.ForgetUser("erin")
	s.NewConnection()
	if !s.ApplyMessage(msgFrom(11, "r", "erin")) {
		t.Error("after a new connection: ignored")
	}
}

// N74: a run ends at any other row, a gap's too, and a message the view
// does not show is not counted (the M2.2e reviews).
func TestN74_RunsAsShown(t *testing.T) {
	s := New(Config{History: true})
	s.Cover("r", 1, 12)
	s.Cover("r", 20, 30)
	for _, id := range []int{11, 12, 15, 21, 22} {
		s.ApplyMessage(msgFrom(id, "r", "erin")) // 15 lies in the gap
	}
	s.ForgetUser("erin")
	if _, rows := s.View("r"); rowsString(rows) != "start removed(2) gap(13-19) removed(2)" {
		t.Errorf("rows %s", rowsString(rows))
	}
}

// Many runs of a removed account never push out another kind of row, and
// their counts add up (the M2.2e reviews; marks are bounded).
func TestN74_ManyRunsKeepOtherRows(t *testing.T) {
	s := New(Config{History: true})
	s.SetTracked("r", true)
	s.Cover("r", 1, 500)
	s.RaiseFloor("r", 5)
	s.Trim("r", 5)
	s.MarkDiscarded("r")
	for i := range 50 {
		s.ApplyMessage(msgFrom(10+2*i, "r", "erin"))
		s.ApplyMessage(msgFrom(11+2*i, "r", "ada"))
	}
	s.ForgetUser("erin")
	_, rows := s.View("r")
	total, discarded := 0, false
	for _, x := range rows {
		total += x.Count
		discarded = discarded || x.Kind == RowDiscarded
	}
	if total != 50 || !discarded {
		t.Errorf("count %d, discarded %v: %s", total, discarded, rowsString(rows))
	}
}

// One "no history" row per reconnect position, whatever marks came
// between (the M2.2e code review).
func TestNoHistoryRowOnce(t *testing.T) {
	s := New(Config{})
	s.ApplyMessage(msgFrom(10, "r", "erin"))
	s.ApplyMessage(msgFrom(20, "r", "ada"))
	s.MarkNoHistory("r")
	s.ForgetUser("erin")
	s.MarkNoHistory("r")
	if _, rows := s.View("r"); strings.Count(rowsString(rows), "nohistory") != 2 { // the top row and one
		t.Errorf("rows %s", rowsString(rows))
	}
}
