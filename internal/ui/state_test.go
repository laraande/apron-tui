package ui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// fakeState is a saved state in memory (ui.State). sets also records the
// shell's Reads, which its session saves (stateShell).
type fakeState struct {
	active map[string]string
	sets   []string // "active ada o", "read ada g 120"
}

func (f *fakeState) ActiveRoom(user string) string { return f.active[user] }

func (f *fakeState) SetActiveRoom(user, room string) {
	f.sets = append(f.sets, "active "+user+" "+room)
}

// stateShell is paneShell with a saved state for server 0, signed in as
// ada; its rooms g and o are listed after the sign-in.
func stateShell(t *testing.T, st *fakeState, guest bool, recs ...rec) *Shell {
	t.Helper()
	servers, ev := twoServers()
	servers[0].State = st
	m := shellWith(Options{}, 100, 24, servers, ev...)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	// The shell's Reads, which the session saves, as the saves were
	// recorded before the session owned them (D-M1).
	m.readHook = func(i int, room string, id store.LogID, _ uint64) {
		st.sets = append(st.sets, "read "+m.servers[i].youID+" "+room+" "+id.String())
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, NewIdentity: guest}})
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
	feed(m, serverMsg{0, viewOf(recs...)})
	return m
}

// docs/DESIGN.md §8.4 (slice M2.2f3): the last run's room is current at
// start, without being read until a key (4B); once the user moves, the
// room chosen is saved, on its server, and on the others none.
func TestStateRestoresActiveRoom(t *testing.T) {
	st := &fakeState{active: map[string]string{"ada": "o"}}
	m := stateShell(t, st, false)
	if m.cur != (roomRef{0, "o"}) || m.chosen {
		t.Fatalf("current %v, chosen %v; want the last run's room, not chosen", m.cur, m.chosen)
	}
	if len(st.sets) != 0 {
		t.Errorf("saved before the user moved: %v", st.sets)
	}
	keys(m, "alt+1")
	if m.cur != (roomRef{0, "g"}) || !slices.Equal(st.sets, []string{"active ada g"}) {
		t.Errorf("current %v, saved %v", m.cur, st.sets)
	}
	keys(m, "alt+1")
	if len(st.sets) != 1 {
		t.Errorf("saved again without a move: %v", st.sets)
	}
}

// The last run's room is watched from the sign-in, before the listing,
// so that its session recovers it first (docs/DESIGN.md §8.4).
func TestStateActiveRoomWatchedBeforeListing(t *testing.T) {
	servers, ev := twoServers()
	servers[0].State = &fakeState{active: map[string]string{"ada": "o"}}
	m := shellWith(Options{}, 100, 24, servers, ev...)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	if w := m.servers[0].watching; w != "o" {
		t.Errorf("watching %q before the listing, want o", w)
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	if w := m.servers[0].watching; w != "g" {
		t.Errorf("watching %q after a listing without it, want the first row", w)
	}
}

// A last run's room that is gone: the first row, as without a saved room.
func TestStateActiveRoomGone(t *testing.T) {
	m := stateShell(t, &fakeState{active: map[string]string{"ada": "left"}}, false)
	if m.cur != (roomRef{0, "g"}) {
		t.Errorf("current %v, want the first row", m.cur)
	}
}

// docs/DESIGN.md §4.5 (slice M2.2f3, fix-closed-app-unread): after a
// restart, a room opens with the divider where the last run read to, and
// the session counts from there (N96): the room shows its mark. Read in
// view, the saved cursor moves to its newest message, and the next start
// has no divider there.
func TestN96_SavedReadPlacesDividerAndMark(t *testing.T) {
	recs := make([]rec, 6)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: "bob", text: "message " + string(rune('a'+i))}
	}
	newest := store.LogID(recs[5].id)
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	// What the session sends for a saved cursor: R there, the three
	// messages after it counted (client.TestN96_SavedReadStartsCount).
	saved := store.LogID(recs[2].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: saved, Count: 3, Saved: store.LogID(recs[2].id)}})
	s := plainScreen(m)
	if !strings.Contains(s, "new messages") {
		t.Fatalf("no divider at the saved cursor:\n%s", s)
	}
	if lines := strings.Split(s, "\n"); strings.Index(s, "new messages") > strings.Index(s, "message d") ||
		strings.Index(s, "new messages") < strings.Index(s, "message c") {
		t.Errorf("the divider is not between c and d:\n%s", strings.Join(lines, "\n"))
	}
	if got := readOf(m, "g"); got.unread != 3 {
		t.Errorf("no mark from the client's count: %+v", got)
	}
	if len(st.sets) != 0 {
		t.Errorf("saved before it was read: %v", st.sets)
	}
	keys(m, "a") // in view: read
	// Typing chose the room (F1 of fix-room-change-draft): saved active.
	if !slices.Equal(st.sets, []string{"read ada g " + newest.String(), "active ada g"}) {
		t.Errorf("saved %v", st.sets)
	}
}

// A read is told to the session, which saves it (D-M1); a guest that is
// new on each connection saves no room current, since no later run could
// use it (as tail, N68), and its session saves no cursor
// (client.TestSessionSavesNothingForNewGuest).
func TestStateSavesReads(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "bob", text: "one"}}
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", Count: 1}})
	keys(m, "a")
	if !slices.Equal(st.sets, []string{"read ada g " + store.LogID(recs[0].id).String(), "active ada g"}) {
		t.Errorf("saved %v", st.sets)
	}

	st = &fakeState{active: map[string]string{"ada": "o"}}
	m = stateShell(t, st, true, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", Count: 1}})
	keys(m, "alt+1", "a")
	if !slices.Equal(st.sets, []string{"read ada g " + store.LogID(recs[0].id).String()}) {
		t.Errorf("a guest saved %v", st.sets)
	}
}

// A server's note (as: another apron-tui saves its state) is said once.
func TestServerNote(t *testing.T) {
	servers, ev := twoServers()
	servers[0].Note = "another apron-tui runs for this server; this one saves no state"
	m := shellWith(Options{}, 100, 24, servers, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	if s := plainScreen(m); strings.Count(s, "this one saves no state") != 1 {
		t.Errorf("note not shown once:\n%s", s)
	}
}

// Found by the hand check: a room read at start (N96), with no saved
// cursor, is saved once its newest message is drawn in view, though R
// does not move; once only.
func TestStateSavesRoomReadAtStart(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "bob", text: "one"}}
	newest := store.LogID(recs[0].id)
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest}})
	keys(m, "a", "b")
	if !slices.Equal(st.sets, []string{"read ada g " + newest.String(), "active ada g"}) {
		t.Errorf("saved %v", st.sets)
	}
}

// sixRecs are six messages from bob, a to f.
func sixRecs() []rec {
	recs := make([]rec, 6)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: "bob", text: "message " + string(rune('a'+i))}
	}
	return recs
}

// Found by the code and spec reviews: in the room restored at start, a
// message that arrives before the first key does not move the divider
// from where the last run read to.
func TestStateRestoredDividerKeptAtFirstKey(t *testing.T) {
	recs := sixRecs()
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: store.LogID(recs[2].id)}})
	more := append(recs, rec{id: at(0, 9, 0), from: "bob", text: "message g"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Count: 1, Saved: store.LogID(recs[2].id)}})
	keys(m, "x")
	s := plainScreen(m)
	if d := strings.Index(s, "new messages"); d < 0 || d < strings.Index(s, "message c") || d > strings.Index(s, "message d") {
		t.Errorf("the divider is not between c and d:\n%s", s)
	}
}

// Found by the code and spec reviews: a server that signs in after the
// user chose a room on another one no longer names its last run's room.
func TestStateActiveClearedOnLateServer(t *testing.T) {
	a := &fakeState{}
	b := &fakeState{active: map[string]string{"bob": "x"}}
	servers := []Server{{Address: "wss://a.example/", Session: &client.Session{}, State: a},
		{Address: "wss://b.example/", Session: &client.Session{}, State: b}}
	m := shellWith(Options{}, 100, 24, servers)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
	keys(m, "alt+2")
	feed(m, serverMsg{1, client.SignedIn{You: proto.User{UserID: "bob"}}})
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x"}}}})
	if m.cur != (roomRef{0, "o"}) {
		t.Errorf("current %v", m.cur)
	}
	if !slices.Equal(b.sets, []string{"active bob "}) {
		t.Errorf("b saved %v", b.sets)
	}
}

// Found by the code and spec reviews: a reconnect keeps what this run
// read, also in a process that saves nothing: the shell's divider cursor
// stays (the session's: client.TestSavedReadsKeptAcrossReconnect).
func TestStateReadsKeptAcrossReconnect(t *testing.T) {
	recs := sixRecs()
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	newest := store.LogID(recs[5].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: store.LogID(recs[2].id)}})
	keys(m, "x", "alt+2") // read, then away to o
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "ada"}})
	if got := readOf(m, "g").saved; got != newest {
		t.Errorf("saved read %d after a reconnect, want %d", got, newest)
	}
}

// Found by the code and spec reviews: the same account under a new
// user_id (N70) keeps its saved room and cursors, as the session keeps
// its checkpoints. The session copies the entry before it tells the
// change (D-M1; client.TestN70_SameAccountCopiesSavedReads, cmd's
// TestN70_StateCopiesEntryToNewUserID): the shell saves nothing for it,
// and keeps the room's divider cursor.
func TestStateSameAccountNewUserID(t *testing.T) {
	recs := sixRecs()
	st := &fakeState{active: map[string]string{"ada": "o"}}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: 5}})
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada", SameAccount: true}})
	if len(st.sets) != 0 {
		t.Errorf("saved %v", st.sets)
	}
	if got := readOf(m, "g").saved; got != 5 {
		t.Errorf("saved read %v", got)
	}
}

// Found by the code and spec reviews: once its server is live without the
// last run's room, it is not restored later, nor watched.
func TestStateRestoreEndsAtLive(t *testing.T) {
	m := stateShell(t, &fakeState{active: map[string]string{"ada": "left"}}, false)
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}}, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "ada"}})
	if w := m.servers[0].watching; w != "g" {
		t.Errorf("watching %q on a reconnect", w)
	}
	feed(m, roomsPut(0, client.Room{ID: "left", Title: "zz back"}))
	if m.cur != (roomRef{0, "g"}) {
		t.Errorf("moved to %v", m.cur)
	}
}

// Found by the code review: a room whose log started over (N3) forgets
// its saved cursor, which the new log's ids would not pass. The session
// forgets it (client.TestN101_RestartForgetsSavedRead) and starts the
// room's R again (Reset): the shell's divider cursor goes with it.
func TestN101_RestartForgetsSavedRead(t *testing.T) {
	st := &fakeState{}
	m := stateShell(t, st, false, sixRecs()...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: 6000, Saved: 5000}})
	feed(m, serverMsg{0, client.RoomRestarted{RoomID: "g"}}, serverMsg{0, client.Unread{RoomID: "g", R: 10, Reset: true}})
	if got := readOf(m, "g").saved; got != 0 || len(st.sets) != 0 {
		t.Errorf("saved %v, %v", got, st.sets)
	}
}

// N101: a saved cursor above the room's R (a log with lower ids, or the
// newest message deleted) places no divider, and is not lowered by a read.
func TestN101_SavedReadAboveRNotLowered(t *testing.T) {
	recs := sixRecs()
	above := store.LogID(recs[5].id) + 1000
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: above}})
	keys(m, "x")
	if s := plainScreen(m); strings.Contains(s, "new messages") {
		t.Errorf("a divider:\n%s", s)
	}
	if !slices.Equal(st.sets, []string{"active ada g"}) || readOf(m, "g").saved != above {
		t.Errorf("lowered: %v %v", st.sets, readOf(m, "g").saved)
	}
}

// Found by the re-check of the review fixes: on a server without a room
// list (N6), rooms come after Live; the last run's room is restored then.
func TestStateRestoreWithoutRoomList(t *testing.T) {
	servers, _ := twoServers()
	servers[0].State = &fakeState{active: map[string]string{"ada": "x"}}
	m := shellWith(Options{}, 100, 24, servers)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	feed(m, serverMsg{0, client.RoomsListed{Partial: true, Joined: []client.Room{{ID: "a", Title: "a"}, {ID: "x", Title: "x"}}}})
	if m.cur != (roomRef{0, "x"}) {
		t.Errorf("current %v, want the last run's room", m.cur)
	}
}

// N128 (fix-own-message-divider): after a restart the divider goes at
// the last run's saved cursor, but no earlier than your newest message
// after it: a message you posted from another client means you read the
// room up to it. Found in reads.log (2026-12-10): #General opened with
// the divider at a cursor from two days before, above three of your own
// messages.
func TestN128_OwnMessageMovesDivider(t *testing.T) {
	from := []string{"bob", "bob", "bob", "bob", "ada", "bob"}
	recs := make([]rec, len(from))
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: from[i], text: "message " + string(rune('a'+i))}
	}
	newest := store.LogID(recs[5].id)
	// Saved at c; d is bob's, e yours (posted elsewhere), f bob's.
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: store.LogID(recs[2].id)}})
	s := plainScreen(m)
	d, e, f := strings.Index(s, "message d"), strings.Index(s, "message e"), strings.Index(s, "message f")
	div := strings.Index(s, "new messages")
	if div < 0 || div < e || div > f || d < 0 {
		t.Fatalf("want the divider between your message e and f:\n%s", s)
	}
	if got := readOf(m, "g"); got.unread != 0 {
		t.Errorf("counts changed: %+v", got)
	}
	if len(st.sets) != 0 {
		t.Errorf("saved before it was read: %v", st.sets)
	}

	// Your message at or below the saved cursor leaves it where it was:
	// saved at c, yours is b.
	from = []string{"bob", "ada", "bob", "bob", "bob", "bob"}
	for i := range recs {
		recs[i].from = from[i]
	}
	st = &fakeState{}
	m = stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: store.LogID(recs[2].id)}})
	s = plainScreen(m)
	if div, c, d := strings.Index(s, "new messages"), strings.Index(s, "message c"), strings.Index(s, "message d"); div < c || div > d {
		t.Errorf("want the divider between c and d, at the saved cursor:\n%s", s)
	}
}

// N128: back in view with unread messages (readCurrent) the divider goes
// after your newest message too, as at the open.
func TestN128_OwnMessageMovesDividerBackInView(t *testing.T) {
	from := []string{"bob", "bob", "bob", "bob", "ada", "bob"}
	recs := make([]rec, len(from))
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: from[i], text: "message " + string(rune('a'+i))}
	}
	newest := store.LogID(recs[5].id)
	st := &fakeState{
		active: map[string]string{"ada": "g"},
	}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Count: 1, Saved: store.LogID(recs[2].id)}})
	keys(m, "a") // the room comes into view with unread messages
	s := plainScreen(m)
	e, f := strings.Index(s, "message e"), strings.Index(s, "message f")
	if div := strings.Index(s, "new messages"); div < e || div > f {
		t.Fatalf("want the divider between your message e and f:\n%s", s)
	}
}

// N128: the pane may hold something before the view that brings your
// message: a notice (the welcome, a server error), or part of the room
// (the first view is built before the recovery's history is all in), when
// R becomes known. The divider is placed again once the view holds it.
func TestN128_OwnMessageAfterViewComes(t *testing.T) {
	from := []string{"bob", "bob", "bob", "bob", "ada", "bob"}
	recs := make([]rec, len(from))
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: from[i], text: "message " + string(rune('a'+i))}
	}
	newest := store.LogID(recs[5].id)
	for name, first := range map[string]func(*Shell){
		"notice": func(m *Shell) {
			feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{RoomID: "g", Body: &proto.Body{Text: proto.Some("welcome")}}}})
		},
		"partial view": func(m *Shell) { feed(m, serverMsg{0, viewOf(recs[:4]...)}) },
	} {
		t.Run(name, func(t *testing.T) {
			st := &fakeState{}
			m := stateShell(t, st, false)
			first(m)
			feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: store.LogID(recs[2].id)}})
			feed(m, serverMsg{0, viewOf(recs...)})
			s := plainScreen(m)
			e, f := strings.Index(s, "message e"), strings.Index(s, "message f")
			if div := strings.Index(s, "new messages"); div < e || div > f || e < 0 {
				t.Fatalf("want the divider between your message e and f:\n%s", s)
			}
		})
	}
}

// n128Recs is a room of messages a, b, ... from the users in from, a
// minute apart from base.
func n128Recs(base int64, from ...string) []rec {
	recs := make([]rec, len(from))
	for i := range recs {
		recs[i] = rec{id: base + int64(i)*60_000, from: from[i], text: "message " + string(rune('a'+i))}
	}
	return recs
}

// dividerBetween reports whether the screen draws the divider after
// message x and before message y.
func dividerBetween(s, x, y string) bool {
	div, a, b := strings.Index(s, "new messages"), strings.Index(s, "message "+x), strings.Index(s, "message "+y)
	return div >= 0 && a >= 0 && b >= 0 && div > a && div < b
}

// N128, the cases the fix leaves as they were (C2 of the brief): with
// your message in the pane but no saved cursor, or one at R, the divider
// stays at R.
func TestN128_OwnMessageNoCursorOrAtR(t *testing.T) {
	recs := n128Recs(at(0, 8, 0), "bob", "bob", "bob", "bob", "ada", "bob")
	newest := store.LogID(recs[5].id)
	for name, reads := range map[string]map[string]map[string]store.LogID{
		"no cursor": nil,
		"at R":      {"ada": {"g": newest}},
	} {
		t.Run(name, func(t *testing.T) {
			m := stateShell(t, &fakeState{}, false, recs...)
			feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: reads["ada"]["g"]}})
			if s := plainScreen(m); strings.Contains(s, "new messages") {
				t.Errorf("a divider, want it at R, below every message:\n%s", s)
			}
		})
	}
}

// N128: it is your newest message after the saved cursor that counts
// (C3): with d and f yours, the divider goes after f, not d.
func TestN128_NewestOwnMessageCounts(t *testing.T) {
	recs := n128Recs(at(0, 8, 0), "bob", "bob", "bob", "ada", "bob", "ada", "bob")
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[6].id), Saved: store.LogID(recs[2].id)}})
	if s := plainScreen(m); !dividerBetween(s, "f", "g") {
		t.Errorf("want the divider between your message f and g:\n%s", s)
	}
}

// N128: only your messages in (saved, R] that are messages count (C4,
// P3): one above R, that came live, and a notice from you, leave the
// divider at the saved cursor.
func TestN128_OwnMessageBounds(t *testing.T) {
	t.Run("above R", func(t *testing.T) {
		recs := n128Recs(at(0, 8, 0), "bob", "bob", "bob", "bob", "ada", "bob")
		st := &fakeState{}
		m := stateShell(t, st, false, recs...)
		feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[3].id), Saved: store.LogID(recs[2].id)}}) // R is d; yours, e, came after
		if s := plainScreen(m); !dividerBetween(s, "c", "d") {
			t.Errorf("want the divider at the saved cursor, between c and d:\n%s", s)
		}
	})
	t.Run("notice", func(t *testing.T) {
		// After the pane's clock, so that the notice sorts by the view.
		recs := n128Recs(at(0, 10, 0), "bob", "bob", "bob", "bob", "bob", "bob")
		st := &fakeState{}
		m := stateShell(t, st, false, recs[:4]...)
		feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{RoomID: "g",
			From: &proto.User{UserID: "ada"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
		feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: store.LogID(recs[2].id)}})
		feed(m, serverMsg{0, viewOf(recs...)})
		if s := plainScreen(m); !dividerBetween(s, "c", "d") {
			t.Errorf("want the divider at the saved cursor, between c and d:\n%s", s)
		}
	})
}

// N128: when the view that brings your message moves the divider, the
// selection and the placement open made for the old divider move with it:
// in selection mode the first unread message (f) is selected, the
// divider above it (B2).
func TestN128_OwnMessageAfterViewMovesSelection(t *testing.T) {
	recs := n128Recs(at(0, 8, 0), "bob", "bob", "bob", "bob", "ada", "bob")
	st := &fakeState{}
	m := stateShell(t, st, false, recs[:4]...)
	keys(m, "esc")
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: store.LogID(recs[2].id)}})
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !dividerBetween(s, "e", "f") {
		t.Fatalf("want the divider between your message e and f:\n%s", s)
	}
	items := m.items()
	if !m.selecting() || items[index(items, m.pv.sel)].key.id != store.LogID(recs[5].id) {
		t.Errorf("selecting %v, selected %v; want the first unread message, f", m.selecting(), m.pv.sel)
	}
}

// N128: you are who the pane draws as you (the view's You), before the
// server's user_id (C6): with the server's id not yours, your message in
// the view still moves the divider.
func TestN128_YouFromTheView(t *testing.T) {
	recs := n128Recs(at(0, 8, 0), "bob", "bob", "bob", "bob", "ada", "bob")
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	m.servers[0].youID = "someone-else"
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Saved: store.LogID(recs[2].id)}})
	if s := plainScreen(m); !dividerBetween(s, "e", "f") {
		t.Errorf("want the divider between your message e and f:\n%s", s)
	}
}

// N3: the UI reads a room only when its pane's view has the epoch of the
// room's last Unread, whichever of the two came first: the view's message
// ids may be of a log that has gone. Until then it makes no optimistic
// update. Built in both orders, from a pane that never had an epoch and
// from one at an earlier epoch (a restart), and for the cursor passed on
// in a room read already (N96). The Read carries that epoch.
func TestReadWaitsForTheViewOfTheUnreadsEpoch(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "bob", text: "one"}}
	id := store.LogID(recs[0].id)
	view := func(epoch uint64) client.RoomView {
		v := viewOf(recs...)
		v.Epoch = epoch
		return v
	}
	unread := func(epoch uint64, r store.LogID, count int) client.Unread {
		return client.Unread{RoomID: "g", R: r, Count: count, Reset: true, Epoch: epoch}
	}
	for _, tc := range []struct {
		name string
		// at1 sets up epoch 1, read there, before the change to epoch 2.
		at1       bool
		viewFirst bool
		// already: the Unread at 2 has R at the message, with no saved
		// cursor: the UI passes it on (N96) and makes no count change.
		already bool
	}{
		{"unread first", false, false, false},
		{"view first", false, true, false},
		{"restart, unread first", true, false, false},
		{"restart, view first", true, true, false},
		{"read already, unread first", false, false, true},
		{"read already, view first", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := stateShell(t, &fakeState{}, false, recs...)
			var reads []uint64
			m.readHook = func(_ int, _ string, _ store.LogID, epoch uint64) { reads = append(reads, epoch) }
			keys(m, "a")
			var want []uint64
			if tc.at1 {
				feed(m, serverMsg{0, unread(1, 0, 1)})
				feed(m, serverMsg{0, view(1)})
				if want = []uint64{1}; !slices.Equal(reads, want) {
					t.Fatalf("at epoch 1: reads %v, want %v", reads, want)
				}
			}
			u := unread(2, 0, 1)
			if tc.already {
				u = unread(2, id, 0)
			}
			first, second := serverMsg{0, u}, serverMsg{0, view(2)}
			if tc.viewFirst {
				first, second = second, first
			}
			feed(m, first)
			if !slices.Equal(reads, want) {
				t.Fatalf("read while the view's epoch and the Unread's differ: reads %v, want %v", reads, want)
			}
			if got := readOf(m, "g"); !tc.already && !tc.viewFirst && got.unread != 1 {
				t.Fatalf("an optimistic update while the epochs differ: %+v", got)
			}
			feed(m, second)
			if want = append(want, 2); !slices.Equal(reads, want) {
				t.Fatalf("reads %v, want %v", reads, want)
			}
			if got := readOf(m, "g"); got.unread != 0 || got.epoch != 2 {
				t.Errorf("after the Read: %+v, want nothing unread and epoch 2", got)
			}
		})
	}
}

// N99, N3: a message an edit made mention you is read as it is drawn only
// when the pane's view has the epoch of the Unread that names it: with
// another, the message drawn at that id may be of a log or an account that
// has gone. The mention stays until the view and the Unread agree.
func TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch(t *testing.T) {
	recs := []rec{
		{id: at(0, 8, 0), from: "bob", text: "one"},
		{id: at(0, 8, 1), from: "bob", text: "two"},
	}
	edited, newest := store.LogID(recs[0].id), store.LogID(recs[1].id)
	view := func(epoch uint64) client.Event {
		v := viewOf(recs...)
		v.Epoch = epoch
		return v
	}
	// R and the saved cursor are at the newest message: only the edited
	// mention is left to read.
	unread := func(epoch uint64) client.Event {
		return client.Unread{RoomID: "g", R: newest, Saved: newest, Count: 1, Mentions: 1,
			Edited: edited, EditedMentions: 1, Reset: true, Epoch: epoch}
	}
	type step struct {
		name string
		ev   client.Event
		want store.LogID // the edited mention left to read
	}
	for _, tc := range []struct {
		name  string
		steps []step
	}{
		{"unread first", []step{
			{"the view at 1", view(1), 0},
			{"the Unread at 2", unread(2), edited},
			{"the view at 2", view(2), 0},
		}},
		{"view first", []step{
			{"the Unread at 1", unread(1), edited},
			{"the view at 2", view(2), edited},
			{"the Unread at 2", unread(2), 0},
		}},
		{"a restart after a read", []step{
			{"the view at 1", view(1), 0},
			{"the Unread at 1", unread(1), 0},
			{"the Unread at 2", unread(2), edited},
			{"the view at 2", view(2), 0},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := stateShell(t, &fakeState{}, false, recs...)
			keys(m, "a")
			for _, st := range tc.steps {
				feed(m, serverMsg{0, st.ev})
				if k := messageAt(m.items(), edited); k < 0 || !m.drawn(k) || !m.inView() {
					t.Fatalf("%s: the edited message is not drawn in view (item %d)", st.name, k)
				}
				if got := readOf(m, "g"); got.edited != st.want {
					t.Fatalf("%s: edited mention left %d, want %d", st.name, got.edited, st.want)
				}
			}
		})
	}
}

// N99, N3: over a real session, the epoch the shell sends with an edited
// mention it drew is the one the session takes it at: the session's next
// Unread no longer counts it.
func TestN99_EditedMentionDrawnIsReadByTheSession(t *testing.T) {
	askFakeserver(t, func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
		keys(m, "up")
		pump()
		c.Notify("message", `{"message_id":"100","log_id":"130","room_id":"a","from":{"user_id":"u"},`+
			`"body":{"text":"see this, @ada","format":"markdown","mentions":["ada"]}}`)
		// The pump, keeping the session's Unreads of the room: one counts
		// the mention before the shell's ReadEdited.
		var counted bool
		for range 3 {
			time.Sleep(time.Second)
			synctest.Wait()
			for more := true; more; {
				select {
				case e, ok := <-m.servers[0].session.Events():
					if !ok {
						t.Fatal("the session ended")
					}
					if u, ok := e.(client.Unread); ok && u.RoomID == "a" && u.Edited == 100 {
						counted = true
					}
					m.Update(serverMsg{0, e})
				default:
					more = false
				}
			}
		}
		if !counted {
			t.Fatal("no Unread named the edited mention")
		}
		if k := messageAt(m.items(), 100); k < 0 || !m.drawn(k) || !m.inView() {
			t.Fatalf("the edited message is not drawn in view (item %d)", k)
		}
		if got := readOf(m, "a"); got.mentions != 0 || got.editedMentions != 0 || got.edited != 0 {
			t.Errorf("after it was drawn: %+v, want no mention left", got)
		}
	})
}

// N3, C7: the shell's optimistic update keeps the epoch, so a second Read
// before the session's next Unread (a newer message in the view at the
// same epoch) carries it, and a mark of the room too.
func TestReadKeepsEpochBeforeTheNextUnread(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "bob", text: "one"}}
	m := stateShell(t, &fakeState{}, false, recs...)
	var reads []uint64
	m.readHook = func(_ int, _ string, _ store.LogID, epoch uint64) { reads = append(reads, epoch) }
	marks := recordMarks(m)
	keys(m, "a")
	feed(m, serverMsg{0, client.Unread{RoomID: "g", Count: 1, Reset: true, Epoch: 2}})
	v := viewOf(recs...)
	v.Epoch = 2
	feed(m, serverMsg{0, v})
	recs = append(recs, rec{id: at(0, 8, 1), from: "bob", text: "two"})
	v = viewOf(recs...)
	v.Epoch = 2
	feed(m, serverMsg{0, v})
	if !slices.Equal(reads, []uint64{2, 2}) || readOf(m, "g").r != store.LogID(recs[1].id) {
		t.Fatalf("reads %v, %+v, want two at epoch 2, R at the second message", reads, readOf(m, "g"))
	}
	keys(m, "backspace") // the "a" typed to attend
	keys(m, typed("/read")...)
	keys(m, "enter")
	if len(marks.asks) != 1 || marks.asks[0].Epoch != 2 {
		t.Errorf("mark asks %+v, want one at epoch 2", marks.asks)
	}
}
