package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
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

// B7: b inside a selected message taller than the pane reads up through
// it without changing the selection; that is the user moving, so once R
// is known the selection and the view stay where the user read to (found
// by the re-check: open moved both to the first unread).
func TestPageInTallMessageIsAMove(t *testing.T) {
	var now time.Time
	recs := opsRecs(40)
	var tall []string
	for i := range 60 {
		tall = append(tall, fmt.Sprintf("tall line %d", i))
	}
	recs[39].text = strings.Join(tall, "\n\n")
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	feed(m, opsView(recs))
	enterOps(t, m)
	last := messageAt(m.items(), store.LogID(recs[39].id))
	if !selIs(m, last) {
		t.Fatalf("selected %+v; want the tall bottom message", m.pv.sel)
	}
	keys(m, "b")
	read := plainScreen(m)
	if !selIs(m, last) || strings.Contains(read, "tall line 59") {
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
