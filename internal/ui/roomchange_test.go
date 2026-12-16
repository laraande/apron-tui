package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// Typing in the first room, without a key that moves, chooses it: a
// room joined meanwhile that sorts before it takes neither the view nor
// the draft, and Enter sends to the room typed in (brief
// fix-room-change-draft, F1).
func TestTypingKeepsRoomWhenRoomSortsFirst(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	start := m.cur
	if start != (roomRef{0, "dm"}) {
		t.Fatalf("first room %v, want the dm", start)
	}
	keys(m, typed("hel")...)
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "aa", Title: "aardvark", Tracked: true}}}})
	if m.order[0].ref != (roomRef{0, "aa"}) {
		t.Fatalf("aardvark does not sort first: %v", m.order[0].ref)
	}
	if m.cur != start || string(m.draft) != "hel" {
		t.Errorf("after the join: current %v, draft %q; want %v, %q", m.cur, string(m.draft), start, "hel")
	}
	keys(m, typed("lo")...)
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].RoomID != "dm" || s.posts[0].Text != "hello" {
		t.Errorf("posts %+v, want one \"hello\" to dm", s.posts)
	}
}

// N6 (B16): on a server without rooms, text typed in the placeholder
// pane, not sent, goes with the view to the first room the server learns,
// as its posts and input history do (brief fix-room-change-draft, F2).
func TestN6_RoomlessDraftMovesToFirstRoom(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo"}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	keys(m, typed("half")...)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{RoomID: "lobby"}}})
	if m.cur != (roomRef{0, "lobby"}) {
		t.Fatalf("current %v, want lobby", m.cur)
	}
	if string(m.draft) != "half" {
		t.Errorf("lobby's draft %q, want %q; parked %v", string(m.draft), "half", m.drafts)
	}
}

// A paste that asks first chooses the room as typing does: a room joined
// while its question is open, sorting first, does not take the view
// (brief fix-room-change-draft, F1).
func TestPasteQuestionKeepsRoomWhenRoomSortsFirst(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	start := m.cur
	feed(m, tea.PasteMsg{Content: pasteOf(25)})
	if m.confirm == nil {
		t.Fatalf("a 25-line paste did not ask")
	}
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "aa", Title: "aardvark", Tracked: true}}}})
	if m.cur != start {
		t.Errorf("current %v, want %v", m.cur, start)
	}
}

// A paste's question whose room is left closes at once and drops the
// paste, with a notice; nothing goes into the new current room's input
// (brief fix-room-change-draft, F3).
func TestPasteDroppedWhenItsRoomGoes(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	goRoom(m, roomRef{0, "general"})
	feed(m, tea.PasteMsg{Content: pasteOf(25)})
	if m.confirm == nil {
		t.Fatalf("a 25-line paste did not ask")
	}
	feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}})
	if m.cur == (roomRef{0, "general"}) {
		t.Fatalf("general is still current")
	}
	if m.confirm != nil || m.top() == modeConfirm {
		t.Errorf("the question is still open: %v", m.top() == modeConfirm)
	}
	keys(m, "y")
	if len(m.draft) != 0 {
		t.Errorf("%v's draft %q, want empty", m.cur, string(m.draft))
	}
	if m.notice == nil || m.notice.text.String() != "paste dropped: its room is gone" {
		t.Errorf("notice %+v", m.notice)
	}
}

func joinAardvark(m *Shell) {
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "aa", Title: "aardvark", Tracked: true}}}})
}

// F1: each change of the draft chooses the room: typed and deleted text,
// a recalled line, a send and a command run, which empty it. Each case
// starts with m.moved false and the draft as the key finds it, so only
// the key under test can choose the room.
func TestDraftChangesChooseTheRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
	}{
		{"typed", func(m *Shell) { keys(m, "a") }},
		{"backspace", func(m *Shell) { keys(m, "a", "b"); m.moved = false; keys(m, "backspace") }},
		{"send", func(m *Shell) { keys(m, typed("hi")...); m.moved = false; keys(m, "enter") }},
		{"command", func(m *Shell) { keys(m, typed("/set return cr")...); m.moved = false; keys(m, "enter") }},
		{"recall", func(m *Shell) { sendText(m, "hi"); keys(m, "x"); m.moved = false; keys(m, "alt+up") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := histShell(Options{})
			m.moved = false
			start := m.cur
			tc.do(m)
			if !m.moved {
				t.Fatalf("the room was not chosen")
			}
			if (tc.name == "send" || tc.name == "command") && len(m.draft) != 0 {
				t.Fatalf("Enter left the draft %q", string(m.draft))
			}
			joinAardvark(m)
			if m.order[0].ref != (roomRef{0, "aa"}) || m.cur != start {
				t.Errorf("current %v, want %v", m.cur, start)
			}
		})
	}
}

// twoListing is two servers with rooms, live, neither listed yet.
func twoListing() *Shell {
	servers := []Server{
		{Address: "wss://first.example/", Session: &client.Session{}},
		{Address: "wss://second.example/", Session: &client.Session{}},
	}
	return shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "First", Capabilities: []string{"rooms"}}}},
		serverMsg{1, client.StateChanged{State: client.Live}},
		serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Second", Capabilities: []string{"rooms"}}}})
}

// F1: at start, typing in the room of the server that listed first
// chooses it: the other server's listing, which sorts before it, takes
// neither the view nor the draft.
func TestTypingKeepsRoomWhenOtherServerListsFirst(t *testing.T) {
	m := twoListing()
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) {
		t.Fatalf("current %v, want {1 x}", m.cur)
	}
	keys(m, typed("hel")...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "g", Tracked: true}}}})
	if m.order[0].ref != (roomRef{0, "g"}) {
		t.Fatalf("the first server's room does not sort first: %v", m.order[0].ref)
	}
	if m.cur != (roomRef{1, "x"}) || string(m.draft) != "hel" {
		t.Errorf("current %v, draft %q; want {1 x}, %q", m.cur, string(m.draft), "hel")
	}
}

// F1: a key that leaves the draft as it was does not choose the room.
func TestKeysThatChangeNothingDoNotChooseTheRoom(t *testing.T) {
	for _, k := range []string{"right", "left", "esc"} {
		m, _ := inputShell(Options{}, 100, 30)
		keys(m, k)
		joinAardvark(m)
		if m.moved || m.cur != (roomRef{0, "aa"}) {
			t.Errorf("%s: moved %v, current %v; the first row should take the view", k, m.moved, m.cur)
		}
	}
}

// F1: typing before the last run's room is listed keeps the room typed in
// current and saves it as the active room.
func TestTypingBeforeRestoredRoomListsKeepsRoom(t *testing.T) {
	st := &fakeState{active: map[string]string{"ada": "o"}}
	servers, ev := twoServers()
	servers[0].State = st
	m := shellWith(Options{}, 100, 24, servers, ev...)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
	keys(m, "x")
	feed(m, serverMsg{0, client.RoomsUpdated{Joined: []client.Room{{ID: "o", Title: "ops"}}}})
	if m.cur != (roomRef{0, "g"}) || string(m.draft) != "x" {
		t.Errorf("current %v, draft %q", m.cur, string(m.draft))
	}
	if !slices.Contains(st.sets, "active ada g") {
		t.Errorf("saved %v", st.sets)
	}
}

// roomlessAndListing is server 0 without rooms and roomless, server 1
// with rooms and not listed yet, both live.
func roomlessAndListing() *Shell {
	servers := []Server{
		{Address: "wss://solo.example/", Session: &client.Session{}},
		{Address: "wss://other.example/", Session: &client.Session{}},
	}
	return shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo"}}},
		serverMsg{1, client.StateChanged{State: client.Live}},
		serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Other", Capabilities: []string{"rooms"}}}})
}

// F2 (C5): a draft typed in the placeholder of the server without rooms
// goes with the view, cursor included, to the room that becomes current
// first: the second server's listing, or the first room the first server
// learns. The cursor is left of the end, so a reset would show.
func TestRoomlessDraftFollowsToOtherServersRoom(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   tea.Msg
		want roomRef
	}{
		{"second lists first", serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}}, roomRef{1, "x"}},
		{"first learns first", serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{RoomID: "lobby"}}}, roomRef{0, "lobby"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := roomlessAndListing()
			keys(m, typed("half")...)
			keys(m, "left")
			if m.moved {
				t.Fatalf("typing in a placeholder chose a room")
			}
			feed(m, tc.ev)
			if m.cur != tc.want || string(m.draft) != "half" || m.back != 1 {
				t.Errorf("current %v, draft %q, back %d; want %v, %q, 1; parked %v",
					m.cur, string(m.draft), m.back, tc.want, "half", m.drafts)
			}
			keys(m, "!")
			if string(m.draft) != "hal!f" {
				t.Errorf("draft %q: the cursor was not kept", string(m.draft))
			}
		})
	}
}

// F3: Ctrl+C's question over a paste whose room goes stays open without
// the preview; no brings no paste question back and inserts nothing.
func TestQuitQuestionOverDroppedPaste(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	goRoom(m, roomRef{0, "general"})
	feed(m, outboxOf(post(1, "a", client.Queued)), tea.PasteMsg{Content: pasteOf(25)})
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit || m.confirm.paste == nil {
		t.Fatalf("no quit question over the paste: %+v", m.confirm)
	}
	feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}})
	if m.confirm == nil || !m.confirm.quit || m.top() != modeConfirm {
		t.Fatalf("the quit question closed: %+v", m.confirm)
	}
	if m.confirm.paste != nil {
		t.Errorf("the quit question still shows the paste")
	}
	keys(m, "n")
	if m.confirm != nil || m.top() == modeConfirm || len(m.draft) != 0 {
		t.Errorf("after no: confirm %+v, draft %q", m.confirm, string(m.draft))
	}
}

// F4: a paste question whose room stays inserts as before, on y and n.
func TestPasteQuestionInsertsInItsRoom(t *testing.T) {
	for _, tc := range []struct{ key, want string }{
		{"y", "```\n" + strings.TrimRight(pasteOf(25), "\n") + "\n```"},
		{"n", pasteOf(25)},
	} {
		m, _ := inputShell(Options{}, 100, 30)
		feed(m, tea.PasteMsg{Content: pasteOf(25)})
		joinAardvark(m)
		keys(m, tc.key)
		if string(m.draft) != tc.want || m.cur != (roomRef{0, "dm"}) {
			t.Errorf("%s: current %v, draft %q", tc.key, m.cur, string(m.draft))
		}
	}
}

// F3: in the half second after a paste question closed because its room
// went, its answer keys are not typed into the new room's input: y, n,
// Esc, Return as \r and as \n (Ctrl+J, a Return set to lf or the \n of
// \r\n). A key after the half second is typed as usual.
func TestDroppedPasteSwallowsAnswerKeys(t *testing.T) {
	for _, k := range []string{"y", "Y", "n", "N", "esc", "enter", "ctrl+j"} {
		m, s := inputShell(Options{}, 100, 30)
		keys(m, typed("draft")...) // in the dm, the first row
		goRoom(m, roomRef{0, "general"})
		feed(m, tea.PasteMsg{Content: pasteOf(25)})
		feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}})
		if m.confirm != nil || m.cur != (roomRef{0, "dm"}) || string(m.draft) != "draft" {
			t.Fatalf("%s: question %v, current %v, draft %q", k, m.confirm != nil, m.cur, string(m.draft))
		}
		cur, was := m.cur, string(m.draft)
		keys(m, k)
		if m.cur != cur || string(m.draft) != was || len(s.posts) != 0 {
			t.Errorf("%s: current %v, draft %q (was %q), posts %+v", k, m.cur, string(m.draft), was, s.posts)
		}
	}
	m, _ := inputShell(Options{}, 100, 30)
	goRoom(m, roomRef{0, "general"})
	feed(m, tea.PasteMsg{Content: pasteOf(25)})
	feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}})
	later := m.clock().Add(settleTime)
	m.now = func() time.Time { return later }
	keys(m, "y")
	if string(m.draft) != "y" {
		t.Errorf("after the half second: draft %q, want %q", string(m.draft), "y")
	}
}

// F3: each way the paste's room goes drops it with the notice: left, a
// full listing without it, and a sign-out that clears the server's rooms.
func TestPasteDroppedEachWayItsRoomGoes(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   tea.Msg
	}{
		{"left", serverMsg{0, client.RoomsUpdated{Left: []string{"general"}}}},
		{"listed without it", serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "random", Title: "random", Tracked: true}}}}},
		{"signed out", serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := inputShell(Options{}, 100, 30)
			goRoom(m, roomRef{0, "general"})
			feed(m, tea.PasteMsg{Content: pasteOf(25)})
			feed(m, tc.ev)
			if m.cur == (roomRef{0, "general"}) {
				t.Fatalf("general is still current")
			}
			if m.confirm != nil || m.top() == modeConfirm || len(m.draft) != 0 {
				t.Errorf("question %v, %v's draft %q", m.confirm != nil, m.cur, string(m.draft))
			}
			if m.notice == nil || m.notice.text.String() != "paste dropped: its room is gone" {
				t.Errorf("notice %+v", m.notice)
			}
		})
	}
}

// N6 (the user's answer, 2026-12-15): when the room the view moves to
// already holds a parked draft (left there when a sign-out cleared its
// server's rooms), the text typed in the placeholder is joined to it:
// the parked draft, a line break, then the placeholder text, the cursor
// at the end. Past the input's limit the end is cut, with the notice.
func TestN6_ParkedAndRoomlessDraftsJoined(t *testing.T) {
	for _, tc := range []struct {
		name, old, typed, want, notice string
	}{
		{"joined", "old", "new", "old\nnew", ""},
		{"cut", strings.Repeat("o", maxDraft-3), "new", strings.Repeat("o", maxDraft-3) + "\nne",
			fmt.Sprintf("! the input holds at most %d KiB: the rest was left out", maxDraft/1024)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
			listed := serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "a", Tracked: true}}}}
			m := shellWith(Options{}, 100, 30, servers,
				serverMsg{0, client.StateChanged{State: client.Live}},
				serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo", Capabilities: []string{"rooms"}}}},
				listed)
			if m.cur != (roomRef{0, "a"}) {
				t.Fatalf("current %v, want {0 a}", m.cur)
			}
			feed(m, tea.PasteMsg{Content: tc.old})
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
			if m.cur != (roomRef{0, ""}) {
				t.Fatalf("after the sign-out: current %v, want the placeholder", m.cur)
			}
			if string(m.drafts[roomRef{0, "a"}].text) != tc.old {
				t.Fatalf("a's draft not parked")
			}
			keys(m, typed(tc.typed)...)
			keys(m, "left")
			m.notice = nil
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}}, listed)
			if m.cur != (roomRef{0, "a"}) || string(m.draft) != tc.want || m.back != 0 {
				t.Errorf("current %v, draft %q (%d runes), back %d; want {0 a}, %q, 0",
					m.cur, cut(string(m.draft)), len(m.draft), m.back, cut(tc.want))
			}
			if d, ok := m.drafts[roomRef{0, ""}]; ok {
				t.Errorf("room-less draft %q left parked", string(d.text))
			}
			got := ""
			if m.notice != nil {
				got = m.notice.text.String()
			}
			if got != tc.notice {
				t.Errorf("notice %q, want %q", got, tc.notice)
			}
		})
	}
}

// cut is s's end, for a failure message about a long draft.
func cut(s string) string {
	if r := []rune(s); len(r) > 12 {
		return "…" + string(r[len(r)-12:])
	}
	return s
}

// F3 with F2: a paste made in the placeholder pane belongs to no room.
// Its question stays open, without the drop notice, when the view moves
// to a room, and its answer inserts into that room's input, after the
// text typed before the paste.
func TestPlaceholderPasteAnswersIntoNewRoom(t *testing.T) {
	for _, tc := range []struct{ key, want string }{
		{"y", "pre\n```\n" + strings.TrimRight(pasteOf(25), "\n") + "\n```"},
		{"n", "pre" + pasteOf(25)},
	} {
		t.Run(tc.key, func(t *testing.T) {
			m := roomlessAndListing()
			keys(m, typed("pre")...)
			feed(m, tea.PasteMsg{Content: pasteOf(25)})
			if m.confirm == nil {
				t.Fatalf("a 25-line paste did not ask")
			}
			feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}})
			if m.cur != (roomRef{1, "x"}) {
				t.Fatalf("current %v, want {1 x}", m.cur)
			}
			if m.confirm == nil || m.top() != modeConfirm {
				t.Fatalf("the question closed")
			}
			if m.notice != nil && strings.Contains(m.notice.text.String(), "paste dropped") {
				t.Errorf("notice %q", m.notice.text.String())
			}
			keys(m, tc.key)
			if m.cur != (roomRef{1, "x"}) || string(m.draft) != tc.want {
				t.Errorf("current %v, draft %q; want {1 x}, %q", m.cur, string(m.draft), tc.want)
			}
		})
	}
}

// F2 with B5: an /add-server line run in the placeholder pane goes with
// the view to the room that becomes current while its sign-in runs; on
// success it leaves that room's input, as it would have left the
// placeholder's (found by the second code review).
func TestPlaceholderAddServerLineLeavesRoomItFollowed(t *testing.T) {
	m := roomlessAndListing()
	withAccounts(m, SignInOutcome{User: ada()})
	cmd := addLineCmd(m, "/add-server chat2.example")
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) || string(m.draft) != "/add-server chat2.example" {
		t.Fatalf("current %v, draft %q; want {1 x} with the line", m.cur, string(m.draft))
	}
	finish(t, m, cmd)
	if len(m.draft) != 0 {
		t.Errorf("after the sign-in: draft %q, want empty", string(m.draft))
	}
	for r, d := range m.drafts {
		if strings.Contains(string(d.text), "/add-server") {
			t.Errorf("the line is parked under %v", r)
		}
	}
}

// F3 with F2: a paste question opened in the placeholder pane takes the
// room the view moves to, which then counts as chosen: a room joined
// that sorts first does not take the view while it asks. When that room
// goes, the question closes, the paste is dropped with the notice, and y
// inserts nothing in the next room (found by the second code review).
func TestPlaceholderPasteDroppedWhenItsNewRoomGoes(t *testing.T) {
	m := roomlessAndListing()
	feed(m, tea.PasteMsg{Content: pasteOf(25)})
	if m.confirm == nil {
		t.Fatalf("a 25-line paste did not ask")
	}
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{
		{ID: "x", Title: "x", Tracked: true}, {ID: "y", Title: "y", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) || m.confirm == nil {
		t.Fatalf("current %v, question %v; want {1 x}, open", m.cur, m.confirm != nil)
	}
	feed(m, serverMsg{1, client.RoomsUpdated{Joined: []client.Room{{ID: "aa", Title: "aardvark", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) || m.confirm == nil {
		t.Fatalf("after the join: current %v, question %v; want {1 x}, open", m.cur, m.confirm != nil)
	}
	feed(m, serverMsg{1, client.RoomsUpdated{Left: []string{"x"}}})
	if m.confirm != nil || m.top() == modeConfirm {
		t.Fatalf("the question is still open (current %v)", m.cur)
	}
	if m.notice == nil || m.notice.text.String() != "paste dropped: its room is gone" {
		t.Errorf("notice %+v", m.notice)
	}
	later := m.clock().Add(settleTime)
	m.now = func() time.Time { return later }
	keys(m, "y")
	if strings.Contains(string(m.draft), "line") || strings.Contains(string(m.draft), "```") {
		t.Errorf("current %v, draft %q: the paste was inserted", m.cur, string(m.draft))
	}
}

// A room-less draft that went with the view earlier does not hold a later
// /add-server line typed in the placeholder: once its sign-in succeeds,
// the line leaves the input (found by the re-check).
func TestPlaceholderAddServerAfterEarlierDraftWent(t *testing.T) {
	m := roomlessAndListing()
	withAccounts(m, SignInOutcome{User: ada()})
	keys(m, typed("hi")...)
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) || string(m.draft) != "hi" {
		t.Fatalf("current %v, draft %q; want {1 x}, %q", m.cur, string(m.draft), "hi")
	}
	feed(m, serverMsg{1, client.RoomsUpdated{Left: []string{"x"}}})
	if m.cur != (roomRef{}) || len(m.draft) != 0 {
		t.Fatalf("current %v, draft %q; want the placeholder, empty", m.cur, string(m.draft))
	}
	cmd := addLineCmd(m, "/add-server chat2.example")
	finish(t, m, cmd)
	if len(m.draft) != 0 {
		t.Errorf("after the sign-in: draft %q, want empty", string(m.draft))
	}
}

// F3 with F2: Ctrl+C's quit question over a paste made in the
// placeholder: when the view moves to a room, the paste takes that room
// and a join that sorts first does not take the view; when the room
// goes, the quit question stays without the paste, with the notice, and
// no brings no paste question back (found by the re-check).
func TestPlaceholderPasteUnderQuitQuestion(t *testing.T) {
	m := roomlessAndListing()
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{{Key: 1, Post: client.Post{Text: "a", Format: "markdown"}, State: client.Queued}}}})
	feed(m, tea.PasteMsg{Content: pasteOf(25)})
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit || m.confirm.paste == nil {
		t.Fatalf("no quit question over the paste")
	}
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "x", Title: "x", Tracked: true}}}})
	feed(m, serverMsg{1, client.RoomsUpdated{Joined: []client.Room{{ID: "aa", Title: "aardvark", Tracked: true}}}})
	if m.cur != (roomRef{1, "x"}) {
		t.Fatalf("current %v, want {1 x}", m.cur)
	}
	feed(m, serverMsg{1, client.RoomsUpdated{Left: []string{"x"}}})
	if m.confirm == nil || !m.confirm.quit || m.confirm.paste != nil {
		t.Fatalf("after x went: quit question %v, paste kept %v", m.confirm != nil && m.confirm.quit, m.confirm != nil && m.confirm.paste != nil)
	}
	if m.notice == nil || m.notice.text.String() != "paste dropped: its room is gone" {
		t.Errorf("notice %+v", m.notice)
	}
	later := m.clock().Add(settleTime)
	m.now = func() time.Time { return later }
	keys(m, "n")
	if m.confirm != nil || len(m.draft) != 0 {
		t.Errorf("after n: question open %v, draft %q", m.confirm != nil, string(m.draft))
	}
}

// lineIn names where an /add-server line still is: the input in view or a
// parked draft; "" when it left them all.
func lineIn(m *Shell) string {
	if strings.Contains(string(m.draft), "/add-server") {
		return fmt.Sprintf("the input of %v: %q", m.draftAt, string(m.draft))
	}
	for r, d := range m.drafts {
		if strings.Contains(string(d.text), "/add-server") {
			return fmt.Sprintf("parked under %v: %q", r, string(d.text))
		}
	}
	return ""
}

// An /add-server line typed in the placeholder goes with the view to x;
// x goes and comes back, or goes for good, before the sign-in succeeds:
// either way the line leaves the input, wherever it is (found by the
// re-check of the joined drafts).
func TestPlaceholderAddServerLineAfterItsRoomWent(t *testing.T) {
	for _, back := range []bool{true, false} {
		t.Run(fmt.Sprintf("x back %v", back), func(t *testing.T) {
			m := roomlessAndListing()
			withAccounts(m, SignInOutcome{User: ada()})
			cmd := addLineCmd(m, "/add-server chat2.example")
			x := []client.Room{{ID: "x", Title: "x", Tracked: true}}
			feed(m, serverMsg{1, client.RoomsListed{Joined: x}})
			feed(m, serverMsg{1, client.RoomsUpdated{Left: []string{"x"}}})
			if back {
				feed(m, serverMsg{1, client.RoomsUpdated{Joined: x}})
			}
			finish(t, m, cmd)
			if w := lineIn(m); w != "" {
				t.Errorf("after the sign-in the line is in %s", w)
			}
		})
	}
}

// N6 join with /add-server: the line typed in the placeholder, joined to
// a room's parked draft, leaves it once its sign-in succeeds, and the
// parked draft stays (found by the re-check of the joined drafts).
func TestN6_JoinedDraftLosesAddServerLine(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	listed := serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "a", Tracked: true}}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo", Capabilities: []string{"rooms"}}}},
		listed)
	withAccounts(m, SignInOutcome{User: ada()})
	keys(m, typed("old")...)
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	cmd := addLineCmd(m, "/add-server chat2.example")
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}}, listed)
	if want := "old\n/add-server chat2.example"; m.cur != (roomRef{0, "a"}) || string(m.draft) != want {
		t.Fatalf("current %v, draft %q; want {0 a}, %q", m.cur, string(m.draft), want)
	}
	finish(t, m, cmd)
	if string(m.draft) != "old" {
		t.Errorf("after the sign-in: draft %q, want %q", string(m.draft), "old")
	}
	if w := lineIn(m); w != "" {
		t.Errorf("the line is in %s", w)
	}
}
