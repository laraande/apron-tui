package ui

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// fakeState is a saved state in memory (ui.State).
type fakeState struct {
	active map[string]string
	reads  map[string]map[string]store.LogID
	sets   []string // "active ada o", "read ada g 120"
}

func (f *fakeState) ActiveRoom(user string) string { return f.active[user] }

func (f *fakeState) Reads(user string) map[string]store.LogID { return maps.Clone(f.reads[user]) }

func (f *fakeState) SetActiveRoom(user, room string) {
	f.sets = append(f.sets, "active "+user+" "+room)
}

func (f *fakeState) SetRead(user, room string, r store.LogID) {
	f.sets = append(f.sets, "read "+user+" "+room+" "+r.String())
}

// stateShell is paneShell with a saved state for server 0, signed in as
// ada; its rooms g and o are listed after the sign-in.
func stateShell(t *testing.T, st *fakeState, guest bool, recs ...rec) *Shell {
	t.Helper()
	servers, ev := twoServers()
	servers[0].State = st
	m := shellWith(Options{}, 100, 24, servers, ev...)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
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

// docs/DESIGN.md §4.5 (slice M2.2f3): after a restart, a room opens with
// the divider where the last run read to, though what it holds counts as
// read (N96): no mark. Read in view, the saved cursor moves to its newest
// message, and the next start has no divider there.
func TestN96_SavedReadPlacesDividerOnly(t *testing.T) {
	recs := make([]rec, 6)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: "bob", text: "message " + string(rune('a'+i))}
	}
	newest := store.LogID(recs[5].id)
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": store.LogID(recs[2].id)}}}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest}})
	s := plainScreen(m)
	if !strings.Contains(s, "new messages") {
		t.Fatalf("no divider at the saved cursor:\n%s", s)
	}
	if lines := strings.Split(s, "\n"); strings.Index(s, "new messages") > strings.Index(s, "message d") ||
		strings.Index(s, "new messages") < strings.Index(s, "message c") {
		t.Errorf("the divider is not between c and d:\n%s", strings.Join(lines, "\n"))
	}
	if got := readOf(m, "g"); got.unread != 0 {
		t.Errorf("counts changed: %+v", got)
	}
	if len(st.sets) != 0 {
		t.Errorf("saved before it was read: %v", st.sets)
	}
	keys(m, "a") // in view: read
	if !slices.Equal(st.sets, []string{"read ada g " + newest.String()}) {
		t.Errorf("saved %v", st.sets)
	}
}

// A read moves the saved cursor; a guest that is new on each connection
// saves nothing, since no later run could use it (as tail, N68).
func TestStateSavesReads(t *testing.T) {
	recs := []rec{{id: at(0, 8, 0), from: "bob", text: "one"}}
	st := &fakeState{}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", Count: 1}})
	keys(m, "a")
	if !slices.Equal(st.sets, []string{"read ada g " + store.LogID(recs[0].id).String()}) {
		t.Errorf("saved %v", st.sets)
	}

	st = &fakeState{active: map[string]string{"ada": "o"}}
	m = stateShell(t, st, true, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", Count: 1}})
	keys(m, "alt+1", "a")
	if len(st.sets) != 0 {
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
	if !slices.Equal(st.sets, []string{"read ada g " + newest.String()}) {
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
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": store.LogID(recs[2].id)}}}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id)}})
	more := append(recs, rec{id: at(0, 9, 0), from: "bob", text: "message g"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id), Count: 1}})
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
// read, also in a process that saves nothing.
func TestStateReadsKeptAcrossReconnect(t *testing.T) {
	recs := sixRecs()
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": store.LogID(recs[2].id)}}}
	m := stateShell(t, st, false, recs...)
	newest := store.LogID(recs[5].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest}})
	keys(m, "x", "alt+2") // read, then away to o
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "ada"}})
	if got := m.servers[0].savedRead["g"]; got != newest {
		t.Errorf("saved read %d after a reconnect, want %d", got, newest)
	}
}

// Found by the code and spec reviews: the same account under a new
// user_id (N70) keeps its saved room and cursors, as the session keeps
// its checkpoints.
func TestStateSameAccountNewUserID(t *testing.T) {
	st := &fakeState{active: map[string]string{"ada": "o"}, reads: map[string]map[string]store.LogID{"ada": {"g": 5}}}
	m := stateShell(t, st, false)
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada2"}, Previous: "ada", SameAccount: true}})
	slices.Sort(st.sets)
	if !slices.Equal(st.sets, []string{"active ada2 o", "read ada2 g 5"}) {
		t.Errorf("saved %v", st.sets)
	}
	if m.servers[0].savedRead["g"] != 5 {
		t.Errorf("saved read %v", m.servers[0].savedRead)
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
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "left", Title: "zz back"}}}})
	if m.cur != (roomRef{0, "g"}) {
		t.Errorf("moved to %v", m.cur)
	}
}

// Found by the code review: a room whose log started over (N3) forgets
// its saved cursor, which the new log's ids would not pass.
func TestN101_RestartForgetsSavedRead(t *testing.T) {
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": 5000}}}
	m := stateShell(t, st, false)
	feed(m, serverMsg{0, client.RoomRestarted{RoomID: "g"}})
	if _, ok := m.servers[0].savedRead["g"]; ok || !slices.Equal(st.sets, []string{"read ada g 0"}) {
		t.Errorf("saved %v, %v", m.servers[0].savedRead, st.sets)
	}
}

// N101: a saved cursor above the room's R (a log with lower ids, or the
// newest message deleted) places no divider, and is not lowered by a read.
func TestN101_SavedReadAboveRNotLowered(t *testing.T) {
	recs := sixRecs()
	above := store.LogID(recs[5].id) + 1000
	st := &fakeState{reads: map[string]map[string]store.LogID{"ada": {"g": above}}}
	m := stateShell(t, st, false, recs...)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[5].id)}})
	keys(m, "x")
	if s := plainScreen(m); strings.Contains(s, "new messages") {
		t.Errorf("a divider:\n%s", s)
	}
	if len(st.sets) != 0 || m.servers[0].savedRead["g"] != above {
		t.Errorf("lowered: %v %v", st.sets, m.servers[0].savedRead)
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
