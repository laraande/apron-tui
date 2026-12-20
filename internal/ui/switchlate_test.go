package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// staleOps is switchShell with #ops read to its third message and left,
// then 30 messages counted unread that its pane does not hold yet; recs
// are all 33. The selection is not yet placed.
func staleOps(t *testing.T, now *time.Time) (*Shell, []rec) {
	t.Helper()
	recs := opsRecs(33)
	m := switchShell(t, 100, 24, recs[:3], 3, now)
	keys(m, "ctrl+n", "ctrl+p") // #ops read once, then back to #general
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[2].id), Count: 30}})
	return m, recs
}

// opsView is #ops's view holding recs.
func opsView(recs []rec) serverMsg {
	st := store.New(store.Config{History: true})
	for _, x := range recs {
		st.ApplyMessage([]byte(x.json()))
	}
	return serverMsg{0, roomViewOf(st, "o", "ada")}
}

// B2: a first view that does not bring the unread messages yet (a
// recovery or fill still running) does not end the late selection while
// the count is exact: the view that brings them selects the first unread,
// under the divider in view (found by the code review: the selection
// stayed on the read message above the divider).
func TestSwitchLateWaitsForUnread(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	enterOps(t, m)
	feed(m, opsView(recs[:3])) // the store's view at the switch
	feed(m, opsView(recs))
	if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
		t.Errorf("selected %+v; want the first unread message", m.pv.sel)
	}
	if !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("the divider is not in view:\n%s", plainScreen(m))
	}
}

// B2, B7: a selection key that does not move the selection (j on the
// bottom row) is not the user placing it: B2 still places it once the
// unread messages come, or once R is known (found by the code review).
func TestSwitchKeyThatStaysIsNotAMove(t *testing.T) {
	t.Run("late", func(t *testing.T) {
		var now time.Time
		m, recs := staleOps(t, &now)
		enterOps(t, m)
		keys(m, "j")
		feed(m, opsView(recs))
		if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
			t.Errorf("selected %+v; want the first unread message", m.pv.sel)
		}
	})
	t.Run("R not known", func(t *testing.T) {
		var now time.Time
		recs := opsRecs(40)
		m, _ := unreadShell(t, 100, 24, 3, 3, &now)
		feed(m, opsView(recs))
		enterOps(t, m)
		keys(m, "j")
		feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
		if !selIs(m, m.panes[m.cur].divK) {
			t.Errorf("R known: selected %+v; want the first unread message", m.pv.sel)
		}
	})
}

// B8, B7: Up from the input selects the newest unsent post; when R
// becomes known with unread messages, the selection stays there, as one
// the user placed (found by the code and spec reviews: it moved to the
// first unread).
func TestUpBeforeRKnownStays(t *testing.T) {
	var now time.Time
	recs := opsRecs(40)
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	feed(m, opsView(recs))
	unsentOps(m)
	keys(m, append(append([]string{"ctrl+k"}, typed("ops")...), "enter", "up")...)
	if o := m.selOut(); m.cur.id != "o" || badges(m) != "INSERT>SELECT" || o == nil || o.e.Key != 2 {
		t.Fatalf("Up: current %q, stack %s, selected %+v; want the newest unsent post", m.cur.id, badges(m), m.pv.sel)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
	if o := m.selOut(); o == nil || o.e.Key != 2 {
		t.Errorf("R known: selected %+v; want the newest unsent post still", m.pv.sel)
	}
}

// B2, B8: with no post of yours unsent, entering selection from the input
// (Up, Esc, or PgDn, which stays on the bottom row) before R is known is
// not the user placing it: once R is known with unread messages, the
// first unread is selected under the divider in view, as before the
// slice (found by the re-check: only Up onto an unsent post keeps its
// place).
func TestEnterSelectBeforeRKnownMovesToFirstUnread(t *testing.T) {
	for _, k := range []string{"up", "esc", "pgdown"} {
		t.Run(k, func(t *testing.T) {
			var now time.Time
			recs := opsRecs(40)
			m, _ := unreadShell(t, 100, 24, 3, 3, &now)
			feed(m, opsView(recs))
			keys(m, append(append([]string{"ctrl+k"}, typed("ops")...), "enter", k)...)
			if m.cur.id != "o" || !m.selecting() {
				t.Fatalf("%s: current %q, stack %s; want #ops in selection", k, m.cur.id, badges(m))
			}
			feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
			if p := m.panes[m.cur]; p == nil || !selIs(m, p.divK) {
				t.Errorf("R known: selected %+v; want the first unread message", m.pv.sel)
			}
			if !strings.Contains(plainScreen(m), "new messages") {
				t.Errorf("the divider is not in view:\n%s", plainScreen(m))
			}
		})
	}
}

// B7: b inside a selected message taller than the pane (over 30 drawn
// lines it would fold, M3.4a2: this one is 29) reads up through
// it without changing the selection; that is the user moving, so once R
// is known the selection and the view stay where the user read to (found
// by the re-check: open moved both to the first unread).
func TestPageInTallMessageIsAMove(t *testing.T) {
	var now time.Time
	recs := opsRecs(40)
	var tall []string
	for i := range 15 {
		tall = append(tall, fmt.Sprintf("tall line %d", i))
	}
	recs[39].text = strings.Join(tall, "\n\n")
	m, _ := unreadShell(t, 100, 16, 3, 3, &now)
	feed(m, opsView(recs))
	enterOps(t, m)
	last := messageAt(m.items(), store.LogID(recs[39].id))
	if !selIs(m, last) {
		t.Fatalf("selected %+v; want the tall bottom message", m.pv.sel)
	}
	keys(m, "b")
	read := plainScreen(m)
	if !selIs(m, last) || strings.Contains(read, "tall line 14") {
		t.Fatalf("b: selected %+v; want the tall message, read up through:\n%s", m.pv.sel, read)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[19].id), Count: 20}})
	if !selIs(m, last) {
		t.Errorf("R known: selected %+v; want the tall message still", m.pv.sel)
	}
	if got := plainScreen(m); got != read {
		t.Errorf("R known: the view moved from where b left it:\n%s", got)
	}
}

// A switch from the input to a room left earlier, whose pane holds its
// old view without the messages posted since: the view that brings them
// places the divider and the pane as the switch would have, so the
// unread messages are not all read at once (brief fix-ctrl-k-reads-at-once).
func TestSwitchInInputPlacesLateDivider(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
	}{
		{"ctrl+n", []string{"ctrl+n"}},
		{"ctrl+k", append(append([]string{"ctrl+k"}, typed("ops")...), "enter")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			m, recs := staleOps(t, &now)
			r := store.LogID(recs[2].id)
			keys(m, tc.keys...)
			if m.cur.id != "o" || badges(m) != "INSERT" {
				t.Fatalf("after %v: current %q, stack %s", tc.keys, m.cur.id, badges(m))
			}
			feed(m, opsView(recs))
			if !strings.Contains(plainScreen(m), "new messages") {
				t.Errorf("the divider is not in view:\n%s", plainScreen(m))
			}
			if got := readOf(m, "o"); got.r == store.LogID(recs[32].id) || got.unread == 0 {
				t.Errorf("R %v, %d unread; want the unread messages below the pane not read (R was %v)", got.r, got.unread, r)
			}
		})
	}
}

// F2, exact count: a first view that does not bring the unread messages
// yet does not end the wait; the view that does places the divider.
func TestSwitchInInputWaitsForUnread(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	keys(m, "ctrl+n")
	feed(m, opsView(recs[:3])) // the store's view at the switch
	if !m.pv.late {
		t.Fatalf("the first view ended the wait")
	}
	feed(m, opsView(recs))
	if !strings.Contains(plainScreen(m), "new messages") || badges(m) != "INSERT" {
		t.Errorf("stack %s, the divider is not in view:\n%s", badges(m), plainScreen(m))
	}
	if got := readOf(m, "o"); got.unread == 0 {
		t.Errorf("%+v; want the unread messages below the pane not read", got)
	}
}

// F2, a lower bound: the room's first view ends the wait, so a message
// that comes later does not move the pane from the bottom (the input's
// twin of TestSwitchLateEndsAtFirstView).
func TestSwitchInInputLowerBoundEndsAtFirstView(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[2].id), Count: 30, Lower: true}})
	keys(m, "ctrl+n")
	feed(m, opsView(recs[:3]))
	if m.pv.late {
		t.Fatalf("a lower bound: the first view did not end the wait")
	}
	feed(m, opsView(recs))
	if m.pv.held || !m.pv.bottom || !strings.Contains(plainScreen(m), recs[32].text) {
		t.Errorf("held %v, bottom %v; want a later message not to place the pane:\n%s", m.pv.held, m.pv.bottom, plainScreen(m))
	}
}

// F3: paging the pane after the switch is the user's move; typing in the
// draft is not.
func TestSwitchInInputPagingIsAMove(t *testing.T) {
	t.Run("pgup", func(t *testing.T) {
		var now time.Time
		m, recs := staleOps(t, &now)
		keys(m, "ctrl+n", "pgup")
		sel := m.pv.sel
		feed(m, opsView(recs))
		// The late placement would select the first unread (selection
		// mode): the selection stays where PgUp put it.
		if !m.pv.moved || m.pv.sel != sel {
			t.Errorf("moved %v, selected %+v; want the selection where PgUp put it, %+v", m.pv.moved, m.pv.sel, sel)
		}
	})
	t.Run("typing", func(t *testing.T) {
		var now time.Time
		m, recs := staleOps(t, &now)
		keys(m, append([]string{"ctrl+n"}, typed("hi")...)...)
		feed(m, opsView(recs))
		if !strings.Contains(plainScreen(m), "new messages") || badges(m) != "INSERT" {
			t.Errorf("stack %s, the divider is not in view:\n%s", badges(m), plainScreen(m))
		}
	})
}

// F4 (N99): the message an edit made mention you comes first, from the
// input as from selection.
func TestN99_SwitchInInputPlacesEditedMention(t *testing.T) {
	var now time.Time
	recs := opsRecs(13)
	m := switchShell(t, 100, 24, recs[10:], 3, &now)
	keys(m, "ctrl+n", "ctrl+p")
	edited := store.LogID(recs[2].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[12].id), Count: 1, Mentions: 1, Edited: edited, EditedMentions: 1}})
	keys(m, "ctrl+n")
	feed(m, opsView(recs))
	if !strings.Contains(plainScreen(m), "ops c") || badges(m) != "INSERT" {
		t.Errorf("stack %s; want the edited message in view:\n%s", badges(m), plainScreen(m))
	}
}

// F4 (N128): your newest message past the saved cursor, at or below R,
// puts the divider after it when the view that brings it comes, from the
// input as from selection (replaceDiv places it; the late placement must
// not move it back to R).
func TestN128_SwitchInInputDividerAfterOwnMessage(t *testing.T) {
	var now time.Time
	recs := opsRecs(33)
	recs[10].from = "ada"
	m := switchShell(t, 100, 24, recs[:3], 3, &now)
	keys(m, "ctrl+n", "ctrl+p")
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(recs[20].id), Count: 12, Saved: store.LogID(recs[2].id)}})
	keys(m, "ctrl+n")
	feed(m, opsView(recs))
	s := plainScreen(m)
	a, d, b := strings.Index(s, recs[10].text), strings.Index(s, "new messages"), strings.Index(s, recs[11].text)
	if a < 0 || d < a || b < d {
		t.Errorf("want the divider between your message and the next:\n%s", s)
	}
}

// F3, M2.4h B2: entering selection from the input after the switch,
// without moving the selection (Up or Esc in an empty input, Shift+Up
// or Shift+Down, the wheel, PgDn on the bottom row), is not the user
// placing the pane:
// the view that brings the unread messages selects the first of them,
// under the divider in view, as a switch made in selection does (found
// by the code and spec reviews: any entry into selection ended the wait).
func TestSwitchInInputEnterSelectIsNotAMove(t *testing.T) {
	for _, k := range []string{"up", "esc", "shift+up", "shift+down", "wheel", "pgdown"} {
		t.Run(k, func(t *testing.T) {
			var now time.Time
			m, recs := staleOps(t, &now)
			keys(m, "ctrl+n")
			if k == "wheel" {
				feed(m, wheelAt(tea.MouseWheelUp, m.width-3, 3))
			} else {
				keys(m, k)
			}
			if !m.selecting() {
				t.Fatalf("%s: stack %s; want selection", k, badges(m))
			}
			feed(m, opsView(recs))
			if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
				t.Errorf("selected %+v; want the first unread message", m.pv.sel)
			}
			if !strings.Contains(plainScreen(m), "new messages") {
				t.Errorf("the divider is not in view:\n%s", plainScreen(m))
			}
			if got := readOf(m, "o"); got.unread == 0 {
				t.Errorf("%+v; want the unread messages below the pane not read", got)
			}
		})
	}
}

// F3, C11: a tap on a server's heading from the input after the switch
// enters selection under the sidebar cursor, and is not a move: the view
// that brings the unread messages selects the first of them, under the
// divider in view, and the cursor keeps the heading and the keys (found
// by the re-check: no test covered this entry into selection).
func TestSwitchInInputHeadTapIsNotAMove(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	keys(m, "ctrl+n")
	tapSideText(t, m, "Example Ch")
	if m.top() != modeRooms || !m.selecting() || !m.cursorHead {
		t.Fatalf("tap: top %v, cursor %+v head %v; want the cursor on the heading", m.top(), m.cursor, m.cursorHead)
	}
	feed(m, opsView(recs))
	if m.top() != modeRooms || !m.cursorHead || m.cursor.srv != 0 {
		t.Errorf("top %v, cursor %+v head %v; want the cursor left on the heading", m.top(), m.cursor, m.cursorHead)
	}
	if !selIs(m, messageAt(m.items(), store.LogID(recs[3].id))) {
		t.Errorf("selected %+v; want the first unread message", m.pv.sel)
	}
	if !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("the divider is not in view:\n%s", plainScreen(m))
	}
	if got := readOf(m, "o"); got.unread == 0 {
		t.Errorf("%+v; want the unread messages below the pane not read", got)
	}
}

// F3: a switch made in selection, a move (k), then Esc to the input
// before the view comes: the pane the user moved is not placed again,
// so typing in the draft does not scroll it up to the divider (found by
// the code review: the input kept the wait and dropped the move).
func TestSwitchMovedThenInputIsNotPlaced(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	enterOps(t, m)
	keys(m, "k", "esc")
	if badges(m) != "INSERT" {
		t.Fatalf("Esc: stack %s; want the input", badges(m))
	}
	feed(m, opsView(recs))
	keys(m, typed("x")...)
	if m.pv.held || !m.pv.bottom {
		t.Errorf("held %v, bottom %v; want the pane at the bottom:\n%s", m.pv.held, m.pv.bottom, plainScreen(m))
	}
}

// Q3 (the user's decision, 2026-12-15): a post sent from the input during
// the wait ends it like a move: the view that brings the unread messages
// does not place the pane, which stays at the bottom with the post in
// view, and they count as read (the sibling of M2.4h B8).
func TestSwitchInInputSendEndsLateWait(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	m.send = func(int, client.Post) (uint64, error) { return 1, nil }
	keys(m, "ctrl+k")
	keys(m, append(typed("ops"), "enter")...)
	keys(m, append(typed("hello"), "enter")...)
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{
		{Key: 1, Post: client.Post{RoomID: "o", Text: "hello", Format: "markdown"}, State: client.Sending}}}})
	feed(m, opsView(recs))
	if m.pv.late || m.pv.held {
		t.Errorf("late %v, held %v; want the wait ended by the send", m.pv.late, m.pv.held)
	}
	if badges(m) != "INSERT" || !m.pv.bottom || !strings.Contains(plainScreen(m), "hello") {
		t.Errorf("stack %s, bottom %v; want the bottom with the post in view:\n%s", badges(m), m.pv.bottom, plainScreen(m))
	}
	if r := m.roomOf(m.cur); r.read.unread != 0 || r.read.r != store.LogID(recs[32].id) {
		t.Errorf("R %v, %d unread; want the new messages read (R %v)", r.read.r, r.read.unread, store.LogID(recs[32].id))
	}
}

// A command sent from the input during the wait ends it as a post does
// (found by the code review): its row stays in view at the bottom.
func TestSwitchInInputCommandEndsLateWait(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	m.sendCmd = func(int, client.Command) (uint64, error) { return 1, nil }
	m.servers[0].hasCommand, m.servers[0].hasCommandKnown = true, true
	keys(m, "ctrl+k")
	keys(m, append(typed("ops"), "enter")...)
	keys(m, append(typed("/kick @bob"), "enter")...)
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{
		{Key: 1, Method: proto.MethodCommand, Command: client.Command{RoomID: "o", Text: "/kick @bob"}, State: client.Sending}}}})
	feed(m, opsView(recs))
	if m.pv.late || m.pv.held {
		t.Errorf("late %v, held %v; want the wait ended by the command", m.pv.late, m.pv.held)
	}
	if !m.pv.bottom || !strings.Contains(plainScreen(m), "/kick @bob") {
		t.Errorf("bottom %v; want the bottom with the command's row in view:\n%s", m.pv.bottom, plainScreen(m))
	}
}

// A post sent while the pane is held outside the late wait (the divider
// is placed already) is not a move: replaceDiv's placeAgain still
// follows a divider that moves (N128).
func TestSwitchInInputSendWhileHeldIsNotAMove(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	m.send = func(int, client.Post) (uint64, error) { return 1, nil }
	keys(m, "ctrl+n")
	feed(m, opsView(recs))
	if m.pv.late || !m.pv.held {
		t.Fatalf("late %v, held %v; want the divider placed", m.pv.late, m.pv.held)
	}
	keys(m, append(typed("hello"), "enter")...)
	if m.pv.moved {
		t.Errorf("moved after a send outside the late wait")
	}
}
