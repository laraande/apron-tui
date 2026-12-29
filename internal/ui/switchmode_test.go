package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// A switch keeps the mode it came from (slice M2.4h,
// docs/briefs/M2.4h.md).

// opsRecs are n messages of #ops (o), one second apart, from bob and
// carol.
func opsRecs(n int) []rec {
	out := make([]rec, n)
	for i := range out {
		out[i] = rec{id: at(0, 7, 0) + int64(i)*1000, room: "o", from: []string{"bob", "carol"}[i%2], text: "ops " + string(rune('a'+i%26))}
	}
	return out
}

// switchShell is #general (g) with three messages, all read, current,
// and #ops (o) holding recs with R after message r (0: none read),
// before #ops was ever current. The clock is *now.
func switchShell(t *testing.T, w, h int, recs []rec, r int, now *time.Time) *Shell {
	t.Helper()
	m, _ := unreadShell(t, w, h, 3, 3, now)
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	var rid store.LogID
	if r > 0 {
		rid = store.LogID(recs[r-1].id)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: rid, Count: len(recs) - r}})
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	return m
}

// TestCursorEnterSelectsGolden pins the sidebar cursor's Enter landing in
// selection mode (M2.4h B1, B2): on the first unread message, the
// divider above it; with nothing unread, on the bottom row.
func TestCursorEnterSelectsGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	for _, tc := range []struct {
		name string
		r    int
	}{
		{"unread", 20},
		{"read", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			m := switchShell(t, 100, 24, opsRecs(40), tc.r, &now)
			feed(m, dark)
			keys(m, "esc", "left", "j", "enter")
			if m.cur.id != "o" || badges(m) != "WRITE>MESSAGES" {
				t.Fatalf("Enter on #ops: current %q, stack %s", m.cur.id, badges(m))
			}
			checkGrid(t, m, 100, 24)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// enterOps switches to #ops (the second room) with the sidebar cursor's
// Enter, from the input.
func enterOps(t *testing.T, m *Shell) {
	t.Helper()
	keys(m, "esc", "left", "j", "enter")
	if m.cur.id != "o" || badges(m) != "WRITE>MESSAGES" {
		t.Fatalf("Enter on #ops: current %q, stack %s", m.cur.id, badges(m))
	}
}

// selIs reports item k selected.
func selIs(m *Shell, k int) bool {
	items := m.items()
	return m.pv.hasSel && k >= 0 && k < len(items) && m.pv.sel == items[k].key
}

// B2 (C6, C7): a room opened in selection selects the first unread
// message, under the divider; with nothing unread, the bottom row, a
// notice when one is below the newest message.
func TestSwitchSelectsFirstUnreadOrBottom(t *testing.T) {
	var now time.Time
	m := switchShell(t, 100, 24, opsRecs(40), 20, &now)
	enterOps(t, m)
	if !selIs(m, m.panes[m.cur].divK) {
		t.Errorf("unread: the first unread message is not selected")
	}
	// k moves the selection, not the draft (M2.4h B1; found by the code
	// review: TestCursorKeys' room holds no message to move to).
	div := m.panes[m.cur].divK
	keys(m, "k")
	if k := index(m.items(), m.pv.sel); string(m.draft) != "" || k < 0 || k >= div {
		t.Errorf("k: draft %q, selected item %d; want one above the first unread (%d)", string(m.draft), k, div)
	}

	m = switchShell(t, 100, 24, opsRecs(40), 40, &now)
	keys(m, "ctrl+n") // #ops, then a notice in #general below its newest
	feed(m, privateNotice("/topic needs the ops role in #general."))
	keys(m, "esc", "left", "k", "enter")
	items := m.items()
	if m.cur.id != "g" || badges(m) != "WRITE>MESSAGES" || !items[len(items)-1].notice {
		t.Fatalf("current %q, stack %s, last a notice %v", m.cur.id, badges(m), items[len(items)-1].notice)
	}
	if !selIs(m, len(items)-1) {
		t.Errorf("nothing unread: the bottom row (the notice) is not selected")
	}
}

// unsentOps queues two posts of yours in #ops, the newer with key 2.
func unsentOps(m *Shell) {
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{
		{Key: 1, Post: client.Post{RoomID: "o", Text: "older"}, State: client.Queued},
		{Key: 2, Post: client.Post{RoomID: "o", Text: "newer"}, State: client.Queued},
	}}})
}

// B2, B8 (C8): with a post of yours unsent in the room, a room opened in
// selection still selects the first unread message, the divider in view,
// and R does not move past it; whether R was known at the switch or a
// later view brings the unread messages. Up in the room's empty input
// still selects the bottom row, the newest unsent post (V-UX-14).
func TestSwitchWithUnsentSelectsFirstUnread(t *testing.T) {
	t.Run("known", func(t *testing.T) {
		var now time.Time
		recs := opsRecs(40)
		m := switchShell(t, 100, 24, recs, 20, &now)
		unsentOps(m)
		enterOps(t, m)
		k := messageAt(m.items(), store.LogID(recs[20].id))
		if !selIs(m, k) || m.panes[m.cur].divK != k {
			t.Errorf("selected %+v; want the first unread message, under the divider", m.pv.sel)
		}
		if !strings.Contains(plainScreen(m), "new messages") {
			t.Errorf("the divider is not in view:\n%s", plainScreen(m))
		}
		if got := readOf(m, "o"); got.r != store.LogID(recs[19].id) {
			t.Errorf("R %v; want %v, the unread messages not drawn", got.r, store.LogID(recs[19].id))
		}
	})
	t.Run("late", func(t *testing.T) {
		var now time.Time
		recs := opsRecs(33)
		m := switchShell(t, 100, 24, recs[:3], 3, &now)
		keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
		r := store.LogID(recs[2].id)
		feed(m, serverMsg{0, client.Unread{RoomID: "o", R: r, Count: 30}})
		unsentOps(m)
		enterOps(t, m)
		st := store.New(store.Config{History: true})
		for _, x := range recs {
			st.ApplyMessage([]byte(x.json()))
		}
		feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
		if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
			t.Errorf("new view: selected %+v; want the first unread message", m.pv.sel)
		}
		if !strings.Contains(plainScreen(m), "new messages") {
			t.Errorf("new view: the divider is not in view:\n%s", plainScreen(m))
		}
		if got := readOf(m, "o"); got.r != r {
			t.Errorf("new view: R %v; want %v", got.r, r)
		}
	})
	t.Run("up from the input", func(t *testing.T) {
		var now time.Time
		m := switchShell(t, 100, 24, opsRecs(40), 20, &now)
		unsentOps(m)
		keys(m, append(append([]string{"ctrl+k"}, typed("ops")...), "enter")...)
		if m.cur.id != "o" || badges(m) != "WRITE" {
			t.Fatalf("Ctrl+K ops: current %q, stack %s", m.cur.id, badges(m))
		}
		keys(m, "up")
		if o := m.selOut(); badges(m) != "WRITE>MESSAGES" || o == nil || o.e.Key != 2 {
			t.Errorf("Up: stack %s, selected %+v; want the newest unsent post", badges(m), m.pv.sel)
		}
	})
}

// B3 (C9, N99): opened at a read message an edit made mention you, the
// selection is on that message, where the pane opened.
func TestN99_SwitchInSelectionSelectsEditedMention(t *testing.T) {
	var now time.Time
	recs := opsRecs(60)
	m := switchShell(t, 100, 24, recs, 60, &now)
	edited := store.LogID(recs[10].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[59].id), Count: 1, Mentions: 1, Edited: edited}})
	enterOps(t, m)
	if items := m.items(); !selIs(m, messageAt(items, edited)) {
		t.Errorf("the edited message is not selected")
	}
	// Drawn, as in the input (TestN99_EditedMentionOpensAndReads; spec
	// review n1): the mention is read and R stays.
	if got := readOf(m, "o"); got.edited != 0 || got.r != store.LogID(recs[59].id) {
		t.Errorf("drawn in selection: %+v, want read at R", got)
	}
}

// B4 (C10): Ctrl+N with the cursor open keeps ROOMS on top, the cursor on
// the new current room; Right then shows the selection placed by B2.
func TestCursorCtrlNThenRight(t *testing.T) {
	var now time.Time
	m := switchShell(t, 100, 24, opsRecs(40), 20, &now)
	keys(m, "esc", "left", "ctrl+n")
	if m.cur.id != "o" || m.cursor != m.cur || badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Fatalf("Ctrl+N: current %q, cursor %+v, stack %s", m.cur.id, m.cursor, badges(m))
	}
	keys(m, "right")
	if badges(m) != "WRITE>MESSAGES" || !selIs(m, m.panes[m.cur].divK) {
		t.Errorf("Right: stack %s; want the first unread message selected", badges(m))
	}
}

// B6 (C13): a room opened in selection is read as one opened in the
// input: attended and in view, R moves to the newest message once it is
// drawn, whatever the mode.
func TestSwitchInSelectionReads(t *testing.T) {
	for _, tc := range []struct {
		name string
		sw   func(m *Shell)
		mode string
	}{
		{"selection", func(m *Shell) { enterOps(t, m) }, "WRITE>MESSAGES"},
		{"input", func(m *Shell) { keys(m, append(append([]string{"ctrl+k"}, typed("ops")...), "enter")...) }, "WRITE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			recs := opsRecs(5)
			m := switchShell(t, 100, 24, recs, 2, &now)
			tc.sw(m)
			if m.cur.id != "o" || badges(m) != tc.mode {
				t.Fatalf("current %q, stack %s", m.cur.id, badges(m))
			}
			if got := readOf(m, "o"); got.r != store.LogID(recs[4].id) || got.unread != 0 {
				t.Errorf("attended, the newest drawn: %+v, want read to the newest", got)
			}
		})
	}
}

// B7 (C14): a switch in selection to a room whose R is not known selects
// the bottom row; once R is known, the selection moves to B2's row if the
// user did not move it, and stays where the user put it if they did.
func TestSwitchBeforeRKnown(t *testing.T) {
	for _, tc := range []struct {
		name  string
		moved bool
	}{
		{"not moved", false},
		{"moved", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			recs := opsRecs(40)
			m, _ := unreadShell(t, 100, 24, 3, 3, &now)
			st := store.New(store.Config{History: true})
			for _, x := range recs {
				st.ApplyMessage([]byte(x.json()))
			}
			feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
			enterOps(t, m)
			items := m.items()
			if !selIs(m, len(items)-1) {
				t.Fatalf("R not known: the bottom row is not selected")
			}
			if tc.moved {
				keys(m, "k", "k")
			}
			was := m.pv.sel
			feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
			if tc.moved {
				if m.pv.sel != was {
					t.Errorf("R known: the selection the user moved went to %+v", m.pv.sel)
				}
				return
			}
			if !selIs(m, m.panes[m.cur].divK) {
				t.Errorf("R known: the first unread message is not selected")
			}
		})
	}
}

// B5 (C11): the /add-server sign-in follow, due while in selection mode,
// lands in selection on B2's row, and the room is not read until a key.
func TestAddServerFollowInSelection(t *testing.T) {
	m := addedShell(t)
	keys(m, "esc")
	feed(m, newRooms()...)
	if m.cur != (roomRef{2, "lobby"}) || badges(m) != "WRITE>MESSAGES" {
		t.Fatalf("current %+v, stack %s", m.cur, badges(m))
	}
	recs := make([]rec, 4)
	st := store.New(store.Config{History: true})
	for i := range recs {
		recs[i] = rec{id: at(0, 7, 0) + int64(i)*1000, room: "lobby", from: "bob", text: "lobby " + string(rune('a'+i))}
		st.ApplyMessage([]byte(recs[i].json()))
	}
	r := store.LogID(recs[1].id)
	feed(m, serverMsg{2, client.Unread{RoomID: "lobby", R: r, Count: 2}})
	feed(m, serverMsg{2, roomViewOf(st, "lobby", "ada")})
	if !selIs(m, m.panes[m.cur].divK) {
		t.Errorf("the first unread message is not selected")
	}
	if got := m.roomOf(m.cur).read; got.r != r || got.unread != 2 || m.chosen {
		t.Errorf("before a key: %+v, chosen %v; want not read", got, m.chosen)
	}
}

// B5 (C12): /add-server of a listed server, typed in the input, leaves
// the input on top.
func TestAddServerListedStaysInInput(t *testing.T) {
	m, _, _ := addShell(t, SignInOutcome{User: ada()})
	addLineCmd(m, "/add-server wss://home.example")
	if first, _ := m.firstRoom(1); m.cur != first || badges(m) != "WRITE" {
		t.Errorf("current %+v, stack %s; want Home Lab's first room, the input", m.cur, badges(m))
	}
}

// B2 (C6, C19): a room read before and left holds its last view, without
// the messages posted since (the session watches the current room only).
// Opened in selection, the first unread message is selected once the
// room's new view brings it, unless the user moved the
// selection first (found by the hand check: the old newest message
// stayed selected, above the divider).
func TestSwitchSelectsUnreadFromNewView(t *testing.T) {
	for _, moved := range []bool{false, true} {
		var now time.Time
		recs := opsRecs(5)
		m := switchShell(t, 100, 24, recs[:3], 3, &now)
		keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
		if m.cur.id != "g" {
			t.Fatalf("current %q; want g", m.cur.id)
		}
		feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[2].id), Count: 2}})
		enterOps(t, m)
		if moved {
			keys(m, "k")
		}
		before := m.pv.sel
		st := store.New(store.Config{History: true})
		for _, x := range recs {
			st.ApplyMessage([]byte(x.json()))
		}
		feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
		items := m.items()
		k := messageAt(items, store.LogID(recs[3].id))
		switch {
		case !moved && !selIs(m, k):
			t.Errorf("new view: selected %+v; want the first unread message", m.pv.sel)
		case moved && m.pv.sel != before:
			t.Errorf("new view: the selection the user moved went to %+v", m.pv.sel)
		}
		if p := m.panes[m.cur]; p.divK != k {
			t.Errorf("divider above item %d; want %d", p.divK, k)
		}
	}
}

// B2 (C6): when the room's new view brings more unread messages than
// the pane holds, the first unread is selected with the divider above it
// in view, as open places it, and the room stays unread (found by the
// code and spec reviews: the divider was scrolled off the top).
func TestSwitchLateUnreadShowsDivider(t *testing.T) {
	var now time.Time
	recs := opsRecs(33)
	m := switchShell(t, 100, 24, recs[:3], 3, &now)
	keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
	r := store.LogID(recs[2].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: r, Count: 30}})
	enterOps(t, m)
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
		t.Errorf("new view: selected %+v; want the first unread message", m.pv.sel)
	}
	if !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("new view: the divider is not in view:\n%s", plainScreen(m))
	}
	if got := readOf(m, "o"); got.r != r {
		t.Errorf("new view: R %v; want %v, the unread messages not drawn", got.r, r)
	}
}

// B2, B7: the late selection ends at the room's first new view. When that
// view does not bring the unread messages (N98's lower bound), a message
// that arrives later leaves the selection where it is (found by the code
// and spec reviews: it moved to that message at an arbitrary time).
func TestSwitchLateEndsAtFirstView(t *testing.T) {
	var now time.Time
	recs := opsRecs(4)
	m := switchShell(t, 100, 24, recs[:3], 3, &now)
	keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[2].id), Count: 1, Lower: true}})
	enterOps(t, m)
	before := m.pv.sel
	st := store.New(store.Config{History: true})
	for _, x := range recs[:3] {
		st.ApplyMessage([]byte(x.json()))
	}
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")}) // nothing new
	st.ApplyMessage([]byte(recs[3].json()))
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")}) // a live message
	if m.pv.sel != before {
		t.Errorf("a live message: the selection went to %+v; want %+v", m.pv.sel, before)
	}
}

// B3 (N99): when the room's new view brings the message an edit made
// mention you, the late selection is on it, as open's would be.
func TestN99_SwitchLateSelectsEditedMention(t *testing.T) {
	var now time.Time
	recs := opsRecs(13)
	m := switchShell(t, 100, 24, recs[10:], 3, &now)
	keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
	edited := store.LogID(recs[2].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[12].id), Count: 1, Mentions: 1, Edited: edited, EditedMentions: 1}})
	enterOps(t, m)
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	if !selIs(m, messageAt(m.items(), edited)) {
		t.Errorf("new view: selected %+v; want the edited message", m.pv.sel)
	}
}

// B3, B7 (N99): with nothing unread but an edited mention the pane does
// not hold (it may never come: a trim), the first view ends the late
// selection, as a lower bound does; a live message after it does not move
// the selection (found by the spec review).
func TestN99_LateSelectionEndsWithOnlyEditedMention(t *testing.T) {
	var now time.Time
	recs := opsRecs(14)
	m := switchShell(t, 100, 24, recs[10:13], 3, &now)
	keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[12].id), Count: 1, Mentions: 1,
		Edited: store.LogID(recs[2].id), EditedMentions: 1}})
	enterOps(t, m)
	before := m.pv.sel
	feed(m, opsView(recs[10:13])) // the mention is not in it
	feed(m, opsView(recs[10:14])) // a live message
	if m.pv.sel != before {
		t.Errorf("a live message: the selection went to %+v; want %+v", m.pv.sel, before)
	}
}

// N99: read up to the newest message with an edited mention the pane
// does not hold, the room's local count is that mention, as an edited
// one, until the session's next Unread: the late selection's first view
// decides (waitsLate; found by the re-check).
func TestN99_ReadKeepsEditedMentionCount(t *testing.T) {
	var now time.Time
	recs := opsRecs(60)
	m := switchShell(t, 100, 24, recs[10:], 49, &now)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[58].id), Count: 2, Mentions: 1,
		Edited: store.LogID(recs[2].id), EditedMentions: 1}})
	keys(m, "ctrl+n") // #ops, in the input: its newest message drawn
	got := readOf(m, "o")
	if got.r != store.LogID(recs[59].id) || got.unread != 1 || got.editedMentions != 1 {
		t.Errorf("read to the newest: %+v; want R at it, one unread, an edited mention", got)
	}
}

// B7: when R becomes known after the user moved the selection, the view
// stays too: the selected message keeps its row on screen (found by the
// code review: the pane jumped to the divider and back to the selection's
// edge).
func TestSwitchBeforeRKnownMovedKeepsView(t *testing.T) {
	var now time.Time
	recs := opsRecs(40)
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	enterOps(t, m)
	keys(m, "k", "k", "k", "k", "k", "k")
	row := func() int {
		w, n := m.paneSize()
		c := m.viewLayout(w, n)
		return c.first[index(m.items(), m.pv.sel)] - m.paneTop(c, n)
	}
	was := row()
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
	if got := row(); got != was {
		t.Errorf("R known: the selected message moved from row %d to row %d", was, got)
	}
}
