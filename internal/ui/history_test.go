package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// histShell is the rooms' shell (inputShell) signed in as lars on both
// servers, in #general.
func histShell(o Options) (*Shell, *outbox) {
	m, s := inputShell(o, 100, 30)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}},
		serverMsg{1, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	goRoom(m, roomRef{0, "general"})
	return m, s
}

// goRoom makes ref current, as a key that switches does: the update
// after it swaps the drafts.
func goRoom(m *Shell, ref roomRef) {
	m.goTo(ref)
	feed(m, tea.WindowSizeMsg{Width: m.width, Height: m.height})
}

// sendText types text and presses Enter.
func sendText(m *Shell, text string) {
	keys(m, typed(text)...)
	keys(m, "enter")
}

// B1: what Enter accepted is saved as typed (//x as //x), and /set
// return when it ran, and a command when it was queued (M3.1b2, B2); a
// line Enter refused is not, and its draft stays.
func TestHistorySavesAccepted(t *testing.T) {
	m, s := histShell(Options{})
	sendText(m, "hello")
	sendText(m, "//topic")
	sendText(m, "/set return lf")
	sendText(m, "/motd refused")
	keys(m, "ctrl+u")
	s.err = errors.New("the outbox is full")
	sendText(m, "not sent")
	keys(m, "ctrl+u")
	sendText(m, "/set return maybe")
	keys(m, "ctrl+u")
	if want := []string{"/motd refused", "/set return lf", "//topic", "hello"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("history %q, want %q", m.historyHere(), want)
	}
	if want := []string{"hello", "/topic"}; !slices.Equal(s.texts(), want) {
		t.Errorf("sent %q", s.texts())
	}

	// Not signed in: refused, so not saved.
	m, _ = histShell(Options{})
	m.servers[0].session = nil
	m.send = nil
	sendText(m, "nobody home")
	if h := m.historyHere(); len(h) != 0 || string(m.draft) != "nobody home" {
		t.Errorf("not signed in: history %q, draft %q", h, string(m.draft))
	}
}

// B1: a post that fails later, or is discarded with d, stays in the
// history.
func TestHistoryKeepsFailedAndDiscarded(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	sendText(m, "first")
	sendText(m, "second")
	if len(s.posts) != 2 {
		t.Fatalf("sent %q", s.texts())
	}
	feed(m, outboxOf(denied(post(1, "first", client.Sending)), post(2, "second", client.Queued)))
	keys(m, "up", "d")
	step(m, discardWait) // the next row came to the selection by itself
	keys(m, "d")
	if len(s.discards) != 2 {
		t.Fatalf("discards %v", s.discards)
	}
	if want := []string{"second", "first"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("history %q, want %q", m.historyHere(), want)
	}
}

// B2: one history per room, and per account on a server; a text sent
// again moves to the top, listed once.
func TestHistoryPerRoomAndAccount(t *testing.T) {
	m, _ := histShell(Options{})
	sendText(m, "in general")
	sendText(m, "again")
	sendText(m, "in general")
	if want := []string{"in general", "again"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("general %q, want %q", m.historyHere(), want)
	}
	goRoom(m, roomRef{0, "random"})
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("random sees %q", h)
	}
	sendText(m, "in random")
	goRoom(m, roomRef{0, "general"})
	if want := []string{"in general", "again"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("general after random %q", m.historyHere())
	}
	// Another account on the same server sees none of it, and its own
	// is its own; signing back in brings the first back.
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, Previous: "lars"}})
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("ada sees %q", h)
	}
	sendText(m, "ada's")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}, Previous: "ada"}})
	if want := []string{"in general", "again"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("lars again %q", m.historyHere())
	}
	// The same room id on another server is another room.
	if k, ok := m.histKeyOf(roomRef{1, "general"}); !ok || k == (histKey{"wss://chat.example/", "lars", "general"}) {
		t.Errorf("key on the other server %+v", k)
	}
}

// B12: a post accepted while the account's user_id is not known (a
// server without rooms, before the run's first sign-in) is not saved,
// and the history there is empty until the sign-in.
func TestHistoryEmptyBeforeSignIn(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo"}}})
	s := &outbox{}
	m.send = func(i int, p client.Post) (uint64, error) {
		s.posts = append(s.posts, p)
		return uint64(len(s.posts)), nil
	}
	sendText(m, "before")
	if len(s.posts) != 1 || s.posts[0].RoomID != "" {
		t.Fatalf("sent %+v", s.posts)
	}
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("before the sign-in %q", h)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("after the sign-in %q", h)
	}
	sendText(m, "after")
	// The room-less key of the server and the account.
	if want := []string{"after"}; !slices.Equal(m.historyHere(), want) || len(m.history.rooms[histKey{"wss://solo.example/", "lars", ""}]) != 1 {
		t.Errorf("after %q, rooms %v", m.historyHere(), m.history.rooms)
	}
}

// B4: the limit is a total across rooms in bytes; past it the oldest
// entry goes, from whichever room holds it; an entry larger than the
// limit is not saved; below 0 the history is off.
func TestHistoryLimit(t *testing.T) {
	m, _ := histShell(Options{InputHistory: 10})
	sendText(m, "aaaa")
	goRoom(m, roomRef{0, "random"})
	sendText(m, "bbbb")
	sendText(m, "cc")
	if m.history.bytes != 10 {
		t.Fatalf("bytes %d", m.history.bytes)
	}
	sendText(m, "d") // 11: the oldest, in general, goes
	if h := m.historyHere(); !slices.Equal(h, []string{"d", "cc", "bbbb"}) || m.history.bytes != 7 {
		t.Errorf("random %q, bytes %d", h, m.history.bytes)
	}
	if _, ok := m.history.rooms[histKey{"wss://chat.example/", "lars", "general"}]; ok {
		t.Errorf("general's entry stayed")
	}
	sendText(m, "eleven byte")
	if h := m.historyHere(); !slices.Equal(h, []string{"d", "cc", "bbbb"}) {
		t.Errorf("too large saved: %q", h)
	}

	if m.historyLimit() != 10 || (&Shell{}).historyLimit() != 5<<20 || (&Shell{opts: Options{InputHistory: -1}}).historyLimit() != 0 {
		t.Errorf("limits")
	}
	m, _ = histShell(Options{InputHistory: -1})
	sendText(m, "off")
	if len(m.history.rooms) != 0 || m.history.bytes != 0 {
		t.Errorf("off: %v", m.history.rooms)
	}
}

// B3: nothing of the history is written to disk. The ui package writes
// no file of its own (state.json goes through the State interface), so
// this checks that no code here opens a file for writing.
func TestHistoryNotOnDisk(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(".", "history.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"\"os\"", "State.", "persist", "WriteFile", "Create("} {
		if strings.Contains(string(src), bad) {
			t.Errorf("history.go uses %s", bad)
		}
	}
	m, _ := histShell(Options{})
	var saved []string
	m.servers[0].saved = recordState{set: func(s string) { saved = append(saved, s) }}
	sendText(m, "secret text")
	for _, s := range saved {
		if strings.Contains(s, "secret text") {
			t.Errorf("saved state holds the text: %q", s)
		}
	}
}

// recordState is a State that records each write.
type recordState struct{ set func(string) }

func (r recordState) ActiveRoom(string) string        { return "" }
func (r recordState) SetActiveRoom(user, room string) { r.set(user + " " + room) }

// B4: an entry trim drops is not kept alive by the room's slice: its
// place in the backing array is zeroed (a memory fix: the slice keeps
// the array, which would keep the text).
func TestHistoryTrimLetsGo(t *testing.T) {
	var h inputHistory
	k := histKey{"wss://chat.example/", "lars", "general"}
	for _, x := range []string{"aa", "bb", "cc"} {
		h.add(k, x, 10)
	}
	whole := h.rooms[k][:cap(h.rooms[k])]
	h.add(k, "ddddd", 10) // in the same array, past the limit
	if &h.rooms[k][2] != &whole[3] {
		t.Fatalf("the test needs the add to stay in its array")
	}
	if whole[0] != (histEntry{}) {
		t.Errorf("the dropped entry stays referenced: %+v", whole[0])
	}
	h.add(k, "dd", 10)
	whole = h.rooms[k]
	h.trim(2) // a lowering reload
	if es := h.rooms[k]; len(es) != 1 || es[0].text != "dd" || whole[0] != (histEntry{}) || whole[1] != (histEntry{}) {
		t.Errorf("after the reload: %+v, before %+v", es, whole)
	}
}

// N70 (B15): a same-account change of user_id (§3.3.3 old) takes the
// history with it, merged per room with what the new user_id has: the
// newest first, a text in both listed once at its newer place. Another
// account's change does not.
func TestN70_SameAccountKeepsInputHistory(t *testing.T) {
	m, _ := histShell(Options{})
	sendText(m, "one")
	sendText(m, "both")
	sendText(m, "two")
	goRoom(m, roomRef{0, "random"})
	sendText(m, "in random")
	goRoom(m, roomRef{0, "general"})
	m.history.add(histKey{"wss://chat.example/", "lars2", "general"}, "both", m.historyLimit())
	m.history.add(histKey{"wss://chat.example/", "lars2", "general"}, "newer", m.historyLimit())
	before := m.history.bytes
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
	if want := []string{"newer", "both", "two", "one"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("general %q, want %q", m.historyHere(), want)
	}
	if m.history.bytes != before-len("both") {
		t.Errorf("bytes %d, want %d", m.history.bytes, before-len("both"))
	}
	goRoom(m, roomRef{0, "random"})
	if want := []string{"in random"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("random %q", m.historyHere())
	}
	for k := range m.history.rooms {
		if k.user == "lars" {
			t.Errorf("left under the old user_id: %v", k)
		}
	}
	// Another account (not the same one): the history stays behind.
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars2"}})
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("eve sees %q", h)
	}
}

// B15: a guest without a token is a new user_id at each connection; its
// history follows it. A sign-in as another account with a token does not
// (B2).
func TestHistoryFollowsTokenlessGuest(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest1"}, NewIdentity: true}})
	goRoom(m, roomRef{0, "general"})
	sendText(m, "hi from a guest")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest2"}, NewIdentity: true, Previous: "guest1"}})
	if want := []string{"hi from a guest"}; !slices.Equal(m.historyHere(), want) {
		t.Errorf("guest2 %q, want %q", m.historyHere(), want)
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}, NewIdentity: true, TokenIssued: true, Previous: "guest2"}})
	if h := m.historyHere(); len(h) != 0 {
		t.Errorf("ada sees %q", h)
	}
}

// N6 (B16): on a server without rooms, the room-less entries of each
// account move to the first room it learns, merged with that room's.
func TestN6_RoomlessHistoryMovesToFirstRoom(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo"}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	m.send = func(int, client.Post) (uint64, error) { return 1, nil }
	sendText(m, "early")
	sendText(m, "twice")
	m.history.add(histKey{"wss://solo.example/", "ada", ""}, "ada's", m.historyLimit())
	m.history.add(histKey{"wss://solo.example/", "lars", "lobby"}, "twice", m.historyLimit())
	before := m.history.bytes
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{RoomID: "lobby"}}})
	if m.roomOf(roomRef{0, "lobby"}) == nil {
		t.Fatalf("lobby not learned")
	}
	if want := []string{"twice", "early"}; !slices.Equal(m.history.list(histKey{"wss://solo.example/", "lars", "lobby"}), want) {
		t.Errorf("lobby %q, want %q", m.history.list(histKey{"wss://solo.example/", "lars", "lobby"}), want)
	}
	if want := []string{"ada's"}; !slices.Equal(m.history.list(histKey{"wss://solo.example/", "ada", "lobby"}), want) {
		t.Errorf("ada's lobby %q", m.history.list(histKey{"wss://solo.example/", "ada", "lobby"}))
	}
	if m.history.bytes != before-len("twice") {
		t.Errorf("bytes %d, want %d", m.history.bytes, before-len("twice"))
	}
	for k := range m.history.rooms {
		if k.room == "" {
			t.Errorf("a room-less key stayed: %v", k)
		}
	}
	// A second room learned moves nothing.
	m.history.add(histKey{"wss://solo.example/", "lars", ""}, "later", m.historyLimit())
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{RoomID: "den"}}})
	if want := []string{"later"}; !slices.Equal(m.history.list(histKey{"wss://solo.example/", "lars", ""}), want) {
		t.Errorf("room-less after a second room %q", m.history.list(histKey{"wss://solo.example/", "lars", ""}))
	}
}

// N6 (B16): rooms learned from the history probe's partial listing, even
// several at once, take the room-less entries too: they go to the room
// the view moves to when the placeholder pane goes, the first in the
// sidebar.
func TestN6_RoomlessHistoryMovesOnProbe(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo", Capabilities: []string{"history"}}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	m.send = func(int, client.Post) (uint64, error) { return 1, nil }
	sendText(m, "early")
	feed(m, serverMsg{0, client.RoomsListed{Partial: true, Joined: []client.Room{
		{ID: "zeta", Title: "zeta"}, {ID: "alpha", Title: "alpha"}}}})
	first, ok := m.firstRoom(0)
	if !ok || first.id != "alpha" {
		t.Fatalf("first room %v", first)
	}
	if want := []string{"early"}; !slices.Equal(m.history.list(histKey{"wss://solo.example/", "lars", "alpha"}), want) {
		t.Errorf("alpha %q, rooms %v", m.history.list(histKey{"wss://solo.example/", "lars", "alpha"}), m.history.rooms)
	}
	if m.cur != first || !slices.Equal(m.historyHere(), []string{"early"}) {
		t.Errorf("current %v, history %q", m.cur, m.historyHere())
	}
}

// N94: when the server removed the account (§3.3.3: its records are
// forgotten), its history on that server goes; another account's and
// another server's stay.
func TestN94_RemovedAccountHistoryDropped(t *testing.T) {
	m, _ := histShell(Options{})
	sendText(m, "mine")
	m.history.add(histKey{"wss://chat.example/", "ada", "general"}, "ada's", m.historyLimit())
	goRoom(m, roomRef{1, "rm-4f2a91"})
	sendText(m, "elsewhere")
	other := m.history.bytes - len("mine")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: client.AccountRemovedReason, Err: client.ErrAccountRemoved}})
	for k := range m.history.rooms {
		if k.addr == "wss://chat.example/" && k.user == "lars" {
			t.Errorf("kept %v", k)
		}
	}
	if m.history.bytes != other || len(m.history.rooms) != 2 {
		t.Errorf("bytes %d (want %d), rooms %v", m.history.bytes, other, m.history.rooms)
	}
	// A sign-out for another reason keeps it.
	m, _ = histShell(Options{})
	sendText(m, "mine")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "token expired"}})
	if len(m.history.rooms) != 1 {
		t.Errorf("signed out: %v", m.history.rooms)
	}
}

// B4: the Preferences' r applies a new input_history_mib at once, a
// lower limit dropping the oldest entries; the change is marked.
func TestHistoryLimitReload(t *testing.T) {
	two := 2
	next := func() PrefsReload {
		o := edited()
		o.InputHistory = 6
		cp := *o.Prefs
		cp.InputHistoryMiB = &two // what the file says; 6 bytes stands in
		o.Prefs = &cp
		return PrefsReload{Opts: o}
	}
	o := reloadable(next)
	m := prefsShell(o, 100, 30)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	m.goTo(roomRef{0, "general"})
	m.remember("aaaa")
	m.remember("bb")
	m.remember("cc")
	if m.history.bytes != 8 {
		t.Fatalf("bytes %d", m.history.bytes)
	}
	run(m, keys(m, "f2", "r"))
	if m.historyLimit() != 6 || m.history.bytes != 4 || !slices.Equal(m.historyHere(), []string{"cc", "bb"}) {
		t.Errorf("limit %d, bytes %d, history %q", m.historyLimit(), m.history.bytes, m.historyHere())
	}
	if !slices.Contains(m.prefsApplied, "input_history_mib") {
		t.Errorf("marked %q", m.prefsApplied)
	}
	if s := prose(m); !strings.Contains(s, "input_history_mib 2 config.toml") {
		t.Errorf("the row:\n%s", s)
	}
	// 0 turns it off: everything goes, and nothing is saved.
	m.applyOptions(Options{InputHistory: -1, Prefs: m.opts.Prefs})
	m.remember("dd")
	if len(m.history.rooms) != 0 || m.history.bytes != 0 {
		t.Errorf("off: %v", m.history.rooms)
	}
}

// Decision 1: Up in an empty input still enters selection mode, and
// Alt+Up and Alt+Down, the room keys since M4.1a1 (B8), leave it there.
func TestHistoryUpStillSelects(t *testing.T) {
	m, _ := histShell(Options{})
	sendText(m, "sent")
	keys(m, "up")
	if m.top() != modeSelection {
		t.Fatalf("up: %s", badges(m))
	}
	keys(m, "alt+up", "alt+down")
	if m.top() != modeSelection || len(m.draft) != 0 {
		t.Errorf("alt+up in selection: %s, draft %q", badges(m), string(m.draft))
	}
}
