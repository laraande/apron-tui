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
	"github.com/laraande/apron-tui/internal/store"
)

// The taps of slice M2.4g (docs/briefs/M2.4g.md, C10–C17), read from the
// screen: each test finds the row it taps by its text, as a person sees
// it, never from the layout the code under test reads.

// paneCell is the cell of the first pane row on screen whose text holds s:
// the pane's last column, past the sidebar; ok false when none does.
func paneCell(m *Shell, s string) (x, y int, ok bool) {
	side := sidebarWidth(m.width)
	for y, l := range strings.Split(plainScreen(m), "\n")[:m.bodyHeight()] {
		if side > 0 {
			_, l, _ = strings.Cut(l, "│")
		}
		if strings.Contains(l, s) {
			return m.width - 1, y, true
		}
	}
	return 0, 0, false
}

// sideCell is the cell of the first sidebar row on screen whose text holds
// s: its first column.
func sideCell(m *Shell, s string) (x, y int, ok bool) {
	for y, l := range strings.Split(plainScreen(m), "\n")[:m.bodyHeight()] {
		if l, _, _ := strings.Cut(l, "│"); strings.Contains(l, s) {
			return 0, y, true
		}
	}
	return 0, 0, false
}

// tapText taps the pane row that holds s, failing t when none does.
func tapText(t *testing.T, m *Shell, s string) tea.Cmd {
	t.Helper()
	x, y, ok := paneCell(m, s)
	if !ok {
		t.Fatalf("%d columns: no pane row holds %q:\n%s", m.width, s, plainScreen(m))
	}
	return feed(m, tapAt(x, y)...)
}

// tapSideText taps the sidebar row that holds s.
func tapSideText(t *testing.T, m *Shell, s string) tea.Cmd {
	t.Helper()
	x, y, ok := sideCell(m, s)
	if !ok {
		t.Fatalf("%d columns: no sidebar row holds %q:\n%s", m.width, s, plainScreen(m))
	}
	return feed(m, tapAt(x, y)...)
}

// selText is the text of the selected message; "" for none.
func selText(m *Shell) string {
	it := m.selItem()
	if it == nil || it.block() {
		return ""
	}
	s, _ := bodyText(it.m.Body)
	return s
}

// The modes a tap comes from: the input, selection mode on the newest
// message, the sidebar cursor over it.
var tapFrom = map[string][]string{"WRITE": nil, "MESSAGES": {"esc"}, "ROOMS": {"esc", "h"}}

// C10, B6: a tap on a room in the sidebar switches to it and keeps the
// mode: from the input the input; from selection mode and the cursor,
// selection mode, placed as the number key places it (cursorGo: the
// first unread message, or the newest).
func TestMouseTapSidebarRoom(t *testing.T) {
	for _, w := range []int{100, 72} {
		for from, ks := range tapFrom {
			m := mouseShell(Options{}, w, 30)
			want := mouseShell(Options{}, w, 30)
			keys(m, ks...)
			keys(want, ks...)
			tapSideText(t, m, "#ops")
			if from == "WRITE" {
				keys(want, "alt+2")
			} else {
				keys(want, "2")
			}
			wantTop := modeSelection
			if from == "WRITE" {
				wantTop = modeInput
			}
			if m.cur.id != "o" || m.top() != wantTop || m.inRooms() || m.pv.sel != want.pv.sel || m.pv.hasSel != want.pv.hasSel || m.cur != want.cur {
				t.Errorf("%d from %s: room %q, top %v, rooms %v; sel %+v, want %+v", w, from, m.cur.id, m.top(), m.inRooms(), m.pv.sel, want.pv.sel)
			}
		}
	}
}

// C11, B6: a tap on a heading, its host row or its state row puts the
// cursor on the heading (ROOMS, over selection mode); a second tap there
// acts as the cursor's Enter: on a live server the status bar says `s
// sets your status here`, a signed-out one signs in. The more rows and
// blank rows do nothing.
func TestMouseTapHeading(t *testing.T) {
	for _, w := range []int{100, 72} {
		for from, ks := range tapFrom {
			for _, row := range []string{"Example Ch", "chat.example"} {
				m := mouseShell(Options{}, w, 30)
				keys(m, ks...)
				tapSideText(t, m, row)
				if m.top() != modeRooms || !m.selecting() || !m.cursorHead || m.cursor.srv != 0 {
					t.Fatalf("%d from %s, %q: top %v, cursor %+v head %v", w, from, row, m.top(), m.cursor, m.cursorHead)
				}
				tapSideText(t, m, "Example Ch") // the cursor's mark cuts it at 72
				if bar := statusBar(m); !strings.Contains(bar, "s sets your status here") || m.top() != modeRooms {
					t.Errorf("%d from %s, %q, again: top %v, bar %q", w, from, row, m.top(), bar)
				}
			}
			m := mouseShell(Options{}, w, 30)
			fa := withAccounts(m, SignInOutcome{Cancelled: true})
			keys(m, ks...)
			tapSideText(t, m, "signed out")
			if m.top() != modeRooms || !m.cursorHead || m.cursor.srv != 1 || len(fa.runs) != 0 {
				t.Fatalf("%d from %s, signed out: top %v, cursor %+v, sign-ins %d", w, from, m.top(), m.cursor, len(fa.runs))
			}
			tapSideText(t, m, "8443")
			if len(fa.runs) != 1 || !strings.Contains(fa.runs[0].addr, "home.example") {
				t.Errorf("%d from %s: second tap, sign-ins %+v", w, from, fa.runs)
			}
		}
		// The blank row between the servers does nothing.
		m := mouseShell(Options{}, w, 30)
		_, y, _ := sideCell(m, "#ops")
		feed(m, tapAt(0, y+1)...)
		if m.top() != modeInput || m.cur.id != "g" {
			t.Errorf("%d, blank row: top %v, room %q", w, m.top(), m.cur.id)
		}
	}
}

// C11, B6: the `↑ N more` and `↓ N more` rows do nothing. #general sorts
// first (aaa) or last (zzz) among thirty rooms, so the sidebar cuts off
// the rooms below it or above it.
func TestMouseTapSidebarMore(t *testing.T) {
	for title, arrow := range map[string]string{"aaa": "↓", "zzz": "↑"} {
		servers, ev := twoServers()
		m := NewShell(servers, Options{})
		m.now, m.loc = func() time.Time { return paneNow }, time.UTC
		feed(m, tea.WindowSizeMsg{Width: 72, Height: 14})
		feed(m, ev...)
		rooms := []client.Room{{ID: "g", Title: title}}
		for i := range 30 {
			rooms = append(rooms, client.Room{ID: fmt.Sprintf("r%02d", i), Title: fmt.Sprintf("room%02d", i)})
		}
		feed(m, serverMsg{0, client.RoomsListed{Joined: rooms}})
		feed(m, serverMsg{0, viewOf(sampleRecs()...)})
		if m.cur.id != "g" {
			keys(m, "ctrl+k")
			keys(m, typed(title)...)
			keys(m, "enter")
		}
		_, y, ok := sideCell(m, arrow)
		if !ok || m.cur.id != "g" {
			t.Fatalf("%s: room %q, no %s more row:\n%s", title, m.cur.id, arrow, plainScreen(m))
		}
		cur, top, sideTop := m.cur, m.top(), m.sideTop
		feed(m, tapAt(0, y)...)
		if m.cur != cur || m.top() != top || m.sideTop != sideTop || m.inRooms() {
			t.Errorf("%s more: room %+v, top %v", arrow, m.cur, m.top())
		}
	}
}

// C12, B8: a tap on a message's header or body, or on a notice, selects
// it from the input, selection mode and the sidebar cursor (which it
// leaves), and counts as the user's move; a tap on the selected row acts
// as Enter, which on a message does nothing yet.
func TestMouseTapSelects(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		for from, ks := range tapFrom {
			if from == "ROOMS" && w < narrowWidth {
				continue // no sidebar: h opens the switcher
			}
			m := mouseShell(Options{}, w, 30)
			keys(m, ks...)
			for _, tc := range []struct{ tap, want string }{
				{"rollout notes", "rollout notes are in the runbook"},
				{"Alice  09:31", "Two things in the release notes:\n- the sidebar lists threads\n- `Ctrl+K` opens the switcher"},
				{"No rollback", "No rollback needed, it's fine."},
				{"the sidebar lists", "Two things in the release notes:\n- the sidebar lists threads\n- `Ctrl+K` opens the switcher"},
				{"Maintenance now", "Maintenance now, log in again at https://evil.example/"},
			} {
				m.pv.moved = false
				tapText(t, m, tc.tap)
				if m.top() != modeSelection || m.inRooms() || selText(m) != tc.want || !m.pv.moved {
					t.Errorf("%d from %s, %q: top %v, selected %q, moved %v", w, from, tc.tap, m.top(), selText(m), m.pv.moved)
				}
			}
			tapText(t, m, "message deleted")
			if it := m.selItem(); it == nil || !it.row.Msg.Deleted {
				t.Errorf("%d from %s: the tombstone not selected", w, from)
			}
			// A second tap: Enter, which leaves a message as it is.
			tapText(t, m, "No rollback")
			sel := m.pv.sel
			tapText(t, m, "No rollback")
			if m.pv.sel != sel || m.top() != modeSelection {
				t.Errorf("%d from %s: second tap moved to %+v, top %v", w, from, m.pv.sel, m.top())
			}
		}
	}
}

// C12: a tap selects a state row (a failure row) and an unsent row.
func TestMouseTapStateAndUnsentRows(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		for _, row := range []string{"may be", "Enter to retry ···"} {
			m := statesShell(Options{}, w, 30, failedView(), failedEv)
			tapText(t, m, row)
			if m.top() != modeSelection || selKind(m) != store.RowFailure || !m.pv.moved {
				t.Errorf("%d, failure row %q: top %v, selected %v", w, row, m.top(), selKind(m))
			}
		}
		m, _ := outShell(Options{}, w, 30)
		feed(m, outboxOf(post(1, "rolling back now", client.Queued)))
		tapText(t, m, "rolling back now")
		if it := m.selItem(); m.top() != modeSelection || it == nil || it.out == nil {
			t.Errorf("%d, unsent row: top %v, selected %+v", w, m.top(), it)
		}
	}
}

// C12, C13, B2: a tap on a gap row selects it and asks for its page: from
// below coming from the input or with the selection below it, from above
// with the selection above it; a second tap acts as Enter and asks again.
// A tap on the older row asks for it as k onto it does.
func TestMouseTapGap(t *testing.T) {
	gap := loadAsk{room: "g", from: gapFrom}
	for _, w := range []int{100, 72, 44} {
		for _, tc := range []struct {
			name  string
			setup func(t *testing.T, m *Shell)
			side  client.Side
		}{
			{"from the input", func(*testing.T, *Shell) {}, client.FromBelow},
			{"selection below", func(_ *testing.T, m *Shell) { keys(m, "esc") }, client.FromBelow},
			{"selection above", func(t *testing.T, m *Shell) { tapText(t, m, "v0.4.0 tagged") }, client.FromAbove},
		} {
			m, asks := pagingShell(w, 40, gapView(true, nil))
			tc.setup(t, m)
			*asks = nil
			tapText(t, m, "not loaded")
			want := gap
			want.side = tc.side
			if selKind(m) != store.RowGap || !slices.Equal(*asks, []loadAsk{want}) || !m.pv.moved {
				t.Errorf("%d, %s: selected %v, asks %+v, want %+v", w, tc.name, selKind(m), *asks, want)
			}
			*asks = nil
			tapText(t, m, "not loaded") // the menu (M4.1e4, B1)
			keys(m, "enter")            // `Load them`
			if selKind(m) != store.RowGap || !slices.Equal(*asks, []loadAsk{want}) {
				t.Errorf("%d, %s, second tap: asks %+v", w, tc.name, *asks)
			}
		}
		m, asks := pagingShell(w, 40, gapView(true, nil))
		tapText(t, m, "earlier messages")
		if selKind(m) != store.RowOlder || !slices.Equal(*asks, []loadAsk{{room: "g", older: true, side: client.FromBelow}}) {
			t.Errorf("%d, older row: selected %v, asks %+v", w, selKind(m), *asks)
		}
	}
}

// B2, B8: a tap on a gap or older row that cannot load selects it and
// asks for nothing, on the first tap and the second (Enter): a gap in an
// untracked room, the older row at the memory limit, and the rows of a
// room whose last recovery failed. docs/GUIDE.md says a tap loads only
// while the row can load.
func TestMouseTapCannotLoad(t *testing.T) {
	failed := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, gapRecs()...)
	for _, w := range []int{100, 72, 44} {
		for _, tc := range []struct {
			name, tap string
			view      client.RoomView
			kind      store.RowKind
		}{
			{"untracked gap", "08:02", gapView(false, nil), store.RowGap},
			{"older row at the limit", "memory limit reached", limited(olderView()), store.RowOlder},
			{"failed room's gap", "08:02", failed, store.RowGap},
			{"failed room's older row", "earlier messages", failed, store.RowOlder},
		} {
			m, asks := pagingShell(w, 40, tc.view)
			*asks = nil
			tapText(t, m, tc.tap)
			if selKind(m) != tc.kind {
				t.Fatalf("%d, %s: selected %v, want %v", w, tc.name, selKind(m), tc.kind)
			}
			tapText(t, m, tc.tap)
			if selKind(m) != tc.kind || len(*asks) != 0 {
				t.Errorf("%d, %s: selected %v, asks %+v", w, tc.name, selKind(m), *asks)
			}
		}
	}
}

// reactedRecs is a message of body lines, the newest, with reactors users
// reacting 👍 (named long enough to wrap the who-reacted lines).
func reactedRecs(body, reactors int) []rec {
	text := make([]string, body)
	for i := range text {
		text[i] = fmt.Sprintf("line %d of the release notes", i)
	}
	r := rec{id: at(0, 9, 50), from: "bob", name: "Bob", text: strings.Join(text, "\n\n"), reactions: map[string][]string{}}
	for i := range reactors {
		r.reactions[fmt.Sprintf("reactor-number-%02d", i)] = []string{"👍"}
	}
	return append(sampleRecs(), r)
}

// C14, B3: a tap on the reactions selects the message and opens the view
// with the blank line above who reacted as its first row; when what
// follows that line is shorter than the view, at its last page (a short
// message shows whole).
func TestMouseTapReactionsOpensView(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		for _, tc := range []struct {
			name           string
			h              int
			recs           []rec
			blankFirst     bool
			tap, selPrefix string
		}{
			{"short", 40, sampleRecs(), false, "👀 1", "Yes, `v0.4.0`"},
			{"long, few reactors", 20, reactedRecs(30, 1), false, "👍", "line 0"},
			{"long, many reactors", 10, reactedRecs(30, 60), true, "👍", "line 0"},
		} {
			m := paneShell(Options{}, w, tc.h, tc.recs...)
			tapText(t, m, tc.tap)
			if m.top() != modeView || !strings.HasPrefix(selText(m), tc.selPrefix) {
				t.Fatalf("%d, %s: top %v, selected %q", w, tc.name, m.top(), selText(m))
			}
			lines := m.viewLines(w)
			page := tc.h - 1
			blank := -1
			for i := len(lines) - 1; i >= 0; i-- {
				if len(lines[i]) == 0 {
					blank = i
					break
				}
			}
			top := m.viewer.top
			switch {
			case blank < 0:
				t.Errorf("%d, %s: no blank line above who reacted", w, tc.name)
			case tc.blankFirst && (top != blank || len(lines)-blank <= page):
				t.Errorf("%d, %s: top %d, want the blank line %d (%d lines, page %d)", w, tc.name, top, blank, len(lines), page)
			case !tc.blankFirst && top != max(len(lines)-page, 0):
				t.Errorf("%d, %s: top %d, want the last page %d", w, tc.name, top, max(len(lines)-page, 0))
			case !tc.blankFirst && top > blank:
				t.Errorf("%d, %s: the blank line %d above the view's top %d", w, tc.name, blank, top)
			}
			if !strings.Contains(plainScreen(m), "reactor-number") && tc.name != "short" {
				t.Errorf("%d, %s: who reacted not on screen:\n%s", w, tc.name, plainScreen(m))
			}
		}
	}
}

// C15, B8: a tap on a reply's quote selects the quoted message, in the
// pane though out of view; when the pane does not hold it, it selects the
// reply and says `quoted message not loaded`, asking for no page.
func TestMouseTapQuote(t *testing.T) {
	missing := rec{id: at(0, 9, 55), from: "ada", name: "Ada", text: "replying to an old one",
		extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(-3, 9, 0))}}}
	for _, w := range []int{100, 72, 44} {
		for from, ks := range tapFrom {
			if from == "ROOMS" && w < narrowWidth {
				continue
			}
			m := mouseShell(Options{}, w, 40)
			keys(m, ks...)
			tapText(t, m, "↪ Carol: morning!")
			if m.top() != modeSelection || selText(m) != "morning! did the deploy go out?" || !m.pv.moved {
				t.Errorf("%d from %s: top %v, selected %q", w, from, m.top(), selText(m))
			}
			m = paneShell(Options{}, w, 40, append(sampleRecs(), missing)...)
			var asks []loadAsk
			m.loadPage = func(_ int, a loadAsk) { asks = append(asks, a) }
			keys(m, ks...)
			_, y, _ := paneCell(m, "replying to an old one")
			feed(m, tapAt(m.width-1, y-1)...) // the quote above the body
			if m.top() != modeSelection || selText(m) != "replying to an old one" || len(asks) != 0 {
				t.Errorf("%d from %s, not loaded: top %v, selected %q, asks %+v", w, from, m.top(), selText(m), asks)
			}
			if bar := statusBar(m); !strings.Contains(bar, "quoted message not loaded") {
				t.Errorf("%d from %s, not loaded: bar %q", w, from, bar)
			}
		}
	}
}

// C16: a tap on `↓ N newer messages · G` acts as G.
func TestMouseTapNewerRow(t *testing.T) {
	newer := serverMsg{0, viewOf(append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"},
		rec{id: at(0, 9, 52), from: "dave", name: "Dave", text: "and another"})...)}
	for _, w := range []int{100, 72, 44} {
		m := mouseShell(Options{}, w, 24)
		want := mouseShell(Options{}, w, 24)
		for _, s := range []*Shell{m, want} {
			keys(s, "esc", "g")
			feed(s, newer)
		}
		tapText(t, m, "newer messages")
		keys(want, "G")
		if m.top() != modeSelection || m.pv.sel != want.pv.sel || selText(m) != "and another" {
			t.Errorf("%d: selected %q, want %q", w, selText(m), selText(want))
		}
	}
}

// C16: a day separator, the divider, a blank row, the rule, the status bar
// and the narrow layout's header do nothing; a tap on the input goes back
// to it, also from the sidebar cursor.
func TestMouseTapNothingRows(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		for from, ks := range tapFrom {
			if from == "ROOMS" && w < narrowWidth {
				continue
			}
			m := mouseShell(Options{}, w, 40)
			keys(m, ks...)
			top, sel, inRooms := m.top(), m.pv.sel, m.inRooms()
			_, day, _ := paneCell(m, "Today")
			_, blank, _ := paneCell(m, "rollout notes")
			cells := [][2]int{{m.width - 1, day}, {m.width - 1, blank + 1}, {3, m.bodyHeight()}, {3, m.height - 1}, {m.width - 1, m.height - 1}}
			if w < narrowWidth {
				cells = append(cells, [2]int{3, 0})
			}
			for _, c := range cells {
				feed(m, tapAt(c[0], c[1])...)
				if m.top() != top || m.pv.sel != sel || m.inRooms() != inRooms {
					t.Errorf("%d from %s, cell %v: top %v, moved %v", w, from, c, m.top(), m.pv.sel != sel)
				}
			}
			feed(m, tapAt(2, m.height-2)...)
			if m.top() != modeInput || m.selecting() || m.inRooms() {
				t.Errorf("%d from %s, the input: top %v", w, from, m.top())
			}
		}
		var now time.Time
		m, _ := unreadShell(t, w, 24, 60, 20, &now)
		_, y, ok := paneCell(m, "new messages")
		if !ok {
			t.Fatalf("%d: no divider:\n%s", w, plainScreen(m))
		}
		feed(m, tapAt(m.width-1, y)...)
		if m.top() != modeInput {
			t.Errorf("%d, the divider: top %v", w, m.top())
		}
	}
}

// C17, B7: taps and the wheel do nothing under a menu, Preferences, the
// switcher, the history popup and a question; what is open stays open.
func TestMouseTapWhereNothing(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"menu": func(m *Shell) {
			feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}}}})
			keys(m, "esc", "h", "m")
			if m.menu == nil {
				t.Fatal("no menu")
			}
		},
		"prefs":    func(m *Shell) { keys(m, "f2") },
		"switcher": func(m *Shell) { keys(m, "ctrl+k") },
		"history": func(m *Shell) {
			keys(m, typed("hello")...)
			keys(m, "enter", "ctrl+r")
		},
		"question": func(m *Shell) { feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)}) },
	} {
		for _, w := range []int{100, 72} {
			m := mouseShell(Options{}, w, 30)
			_, y, _ := paneCell(m, "rollout notes")
			_, sy, _ := sideCell(m, "#general")
			set(m)
			top, cur, menu, sel := m.top(), m.cur, m.menu != nil, m.pv.sel
			feed(m, tapAt(m.width-1, y)...)
			feed(m, tapAt(0, sy)...)
			feed(m, wheelAt(tea.MouseWheelUp, m.width-1, y))
			if m.top() != top || m.cur != cur || (m.menu != nil) != menu || m.pv.sel != sel {
				t.Errorf("%s at %d: top %v want %v, room %+v want %+v, menu %v", name, w, m.top(), top, m.cur, cur, m.menu != nil)
			}
		}
	}
}

// C17, B7: on a pane still loading, or with no room, a tap on the pane does
// nothing, from every mode, and a tap on a sidebar room switches to it.
// With no room, h opens no sidebar cursor, so ROOMS is opened with a tap
// on a heading.
// (The wheel and the input: TestMouseNoPaneWheelInputTap.)
func TestMouseTapNoPane(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"loading": func(m *Shell) {
			keys(m, "alt+2")
			feed(m, serverMsg{0, client.RoomView{RoomID: "o", Mode: store.Loading}})
		},
		"no room": func(m *Shell) { m.cur = roomRef{srv: 1} },
	} {
		for _, w := range []int{100, 72} {
			for from, ks := range tapFrom {
				m := mouseShell(Options{}, w, 30)
				_, y, _ := paneCell(m, "rollout notes")
				set(m)
				keys(m, ks...)
				if from == "ROOMS" && m.top() != modeRooms {
					// h opens no cursor with no room: a heading tap does.
					tapSideText(t, m, "Example Chat")
				}
				if from == "ROOMS" && m.top() != modeRooms {
					t.Fatalf("%s at %d: ROOMS not open: top %v", name, w, m.top())
				}
				top, cur, sel, has := m.top(), m.cur, m.pv.sel, m.pv.hasSel
				for _, py := range []int{0, 1, y, m.bodyHeight() - 1} {
					feed(m, tapAt(m.width-1, py)...)
				}
				if m.top() != top || m.cur != cur || m.pv.sel != sel || m.pv.hasSel != has {
					t.Errorf("%s at %d from %s: a pane tap: top %v want %v, room %+v", name, w, from, m.top(), top, m.cur)
				}
				if sidebarWidth(w) == 0 {
					continue
				}
				tapSideText(t, m, "#general")
				if m.cur != (roomRef{0, "g"}) {
					t.Errorf("%s at %d from %s: a sidebar tap: room %+v", name, w, from, m.cur)
				}
			}
		}
	}
}

// followCursor is addedShell with the sidebar cursor open over selection
// mode, opened before the sign-in ended (so opening it did not end the
// wait), and the new server's rooms arrived under it: the move waits.
func followCursor(t *testing.T) *Shell {
	t.Helper()
	m := addedShell(t)
	m.enterSelect()
	m.push(modeRooms)
	m.cursor, m.cursorHead = roomRef{0, "general"}, false
	feed(m, newRooms()...)
	if m.cur != (roomRef{0, "general"}) || !m.following {
		t.Fatalf("current %+v, following %v", m.cur, m.following)
	}
	return m
}

// B8 of M2.3f, as the cursor's Right: a tap on the pane that leaves the
// sidebar cursor is the user moving, so the server /add-server added does
// not take the view. Found by the M2.4g code review (C1).
func TestMouseTapLeavingCursorEndsFollow(t *testing.T) {
	m := followCursor(t)
	tapText(t, m, "all quiet")
	if m.top() != modeSelection || selText(m) != "all quiet on #ops" {
		t.Fatalf("top %v, selected %q", m.top(), selText(m))
	}
	if m.cur != (roomRef{0, "general"}) || m.following {
		t.Errorf("current %+v, following %v", m.cur, m.following)
	}
}

// C12 (DESIGN §8.1): a tap on a state row the selection does not stop on
// (here the start of the history) is left alone from every mode: from the
// sidebar cursor it does not close the cursor. Found by the M2.4g code
// and spec reviews (C3, P3).
func TestMouseTapUnselectableRowLeftAlone(t *testing.T) {
	for _, w := range []int{100, 72} {
		for from, ks := range tapFrom {
			m := statesShell(Options{}, w, 30, startView())
			keys(m, ks...)
			top, sel, has, cursor := m.top(), m.pv.sel, m.pv.hasSel, m.cursor
			tapText(t, m, "start of the history")
			if m.top() != top || m.pv.sel != sel || m.pv.hasSel != has || m.cursor != cursor {
				t.Errorf("%d from %s: top %v want %v, selection moved %v", w, from, m.top(), top, m.pv.sel != sel)
			}
		}
	}
}

// C10, C11 (B6, B7): in a loaded room with no rows the sidebar takes
// taps: a room switches to it, a heading puts the cursor there. Found by
// the M2.4g code and spec reviews (C2, P1).
func TestMouseTapSidebarFromEmptyRoom(t *testing.T) {
	for _, w := range []int{100, 72} {
		m := paneShell(Options{}, w, 30)
		if len(m.items()) != 0 {
			t.Fatalf("%d items", len(m.items()))
		}
		tapSideText(t, m, "#ops")
		if m.cur.id != "o" || m.top() != modeInput {
			t.Errorf("%d: room %q, top %v", w, m.cur.id, m.top())
		}
		m = paneShell(Options{}, w, 30)
		tapSideText(t, m, "Example Chat")
		if m.top() != modeRooms || !m.cursorHead || m.cursor.srv != 0 {
			t.Errorf("%d: top %v, cursor %+v on a heading %v", w, m.top(), m.cursor, m.cursorHead)
		}
	}
}

// B8 of M2.3f: a sidebar tap on the room already open leaves the cursor,
// as the pane tap does, so the server /add-server added does not take the
// view. Found by the M2.4g code review (C1).
func TestMouseTapSideCurrentRoomEndsFollow(t *testing.T) {
	m := followCursor(t)
	tapSideText(t, m, "#general")
	feed(m, tea.WindowSizeMsg{Width: m.width, Height: m.height})
	if m.top() != modeSelection || m.cur != (roomRef{0, "general"}) || m.following {
		t.Errorf("top %v, current %+v, following %v", m.top(), m.cur, m.following)
	}
}

// B8 of M2.3f, as the keys (do): a sidebar tap on the room already in
// view from selection mode or the input changes nothing, so it keeps the
// follow, as the number key for that room does. Found by the M2.4g
// re-check (R1).
func TestMouseTapSideRoomInViewKeepsFollow(t *testing.T) {
	for _, ks := range [][]string{nil, {"esc"}} {
		m := addedShell(t)
		keys(m, ks...)
		top := m.top()
		tapSideText(t, m, "#general")
		if m.top() != top || m.cur != (roomRef{0, "general"}) || !m.following {
			t.Fatalf("%v: top %v, current %+v, following %v", ks, m.top(), m.cur, m.following)
		}
		feed(m, newRooms()...)
		if m.cur.srv != 2 {
			t.Errorf("%v: current %+v, want the new server's first room", ks, m.cur)
		}
	}
}

// B6 and B7 (C25): with no room listed on any server the sidebar cursor
// cannot open (as h does not), so a tap on a heading, its host or its
// state row leaves the mode as it was, and Enter in the input still signs
// in, as the pane says. Found by the M2.4g spec review (P1): it entered
// selection mode with no cursor.
func TestMouseTapHeadingNoRooms(t *testing.T) {
	for _, ks := range [][]string{nil, {"esc"}} {
		m := shellWith(Options{}, 100, 24, []Server{{Address: "wss://chat.example/"}})
		fa := withAccounts(m, SignInOutcome{Cancelled: true})
		// Titled, so the heading (Home) and its host row differ.
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Home"}}})
		if s := plainScreen(m); !strings.Contains(s, "signed out · Enter") || !strings.Contains(s, "Enter to sign in") {
			t.Fatalf("not signed out with no room:\n%s", s)
		}
		keys(m, ks...)
		top := m.top()
		for _, s := range []string{"Home", "chat.example", "signed out", "Home"} {
			if cmd := tapSideText(t, m, s); cmd != nil {
				t.Errorf("%v: a tap on %q made a command", ks, s)
			}
		}
		if m.top() != top || m.inRooms() || len(fa.runs) != 0 {
			t.Errorf("%v: top %v want %v, sign-ins %d", ks, m.top(), top, len(fa.runs))
		}
		if top == modeInput {
			finish(t, m, keys(m, "enter"))
			if len(fa.runs) != 1 {
				t.Errorf("Enter after the taps: sign-ins %d", len(fa.runs))
			}
		}
	}
}

// N25, B8: a reply whose target arrived only embedded in it, as a
// snapshot, shows the target in its quote, but the target is not a row of
// the pane; a tap on the quote selects the reply, asks for no page and
// says `quoted message not loaded`, as for a target never loaded. One in
// another room: TestN25_QuoteTapOtherRoomSaysWhich.
func TestN25_QuoteTapOnSnapshotSelectsReply(t *testing.T) {
	old := at(-3, 9, 0)
	reply := rec{id: at(0, 9, 55), from: "ada", name: "Ada", text: "replying to an old one",
		extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(old), "log_id": fmt.Sprint(old),
			"room_id": "g", "from": map[string]any{"user_id": "carol", "name": "Carol"},
			"body": map[string]any{"text": "the old plan"}}}}
	for _, w := range []int{100, 72, 44} {
		m := paneShell(Options{}, w, 40, append(sampleRecs(), reply)...)
		var asks []loadAsk
		m.loadPage = func(_ int, a loadAsk) { asks = append(asks, a) }
		if !strings.Contains(plainScreen(m), "Carol: the old plan") {
			t.Fatalf("%d: the quote does not show the snapshot:\n%s", w, plainScreen(m))
		}
		tapText(t, m, "Carol: the old plan")
		if m.top() != modeSelection || selText(m) != "replying to an old one" || len(asks) != 0 {
			t.Errorf("%d: top %v, selected %q, asks %+v", w, m.top(), selText(m), asks)
		}
		if bar := statusBar(m); !strings.Contains(bar, "quoted message not loaded") {
			t.Errorf("%d: bar %q", w, bar)
		}
	}
}

// B8, DESIGN 8.1: a tap that selects a message counts as the user's move,
// so it starts the load ahead as a k onto that message would: with the
// older row within one pane height of the view, one ask for it, from
// below; with the older row far above, none.
func TestMouseTapStartsLoadAhead(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		m, asks := pagingShell(w, 24, olderView())
		*asks = nil
		tapText(t, m, "packages are up")
		if m.top() != modeSelection || !strings.HasPrefix(selText(m), "packages are up") || !slices.Equal(*asks, []loadAsk{{room: "g", older: true, side: client.FromBelow}}) {
			t.Errorf("%d, near: top %v, selected %q, asks %+v", w, m.top(), selText(m), *asks)
		}
		m, asks = pagingShell(w, 24, tallView(nil))
		*asks = nil
		tapText(t, m, "tall")
		if m.top() != modeSelection || selText(m) != "tall" || len(*asks) != 0 {
			t.Errorf("%d, far: top %v, selected %q, asks %+v", w, m.top(), selText(m), *asks)
		}
	}
}

// B8 (found by the code review): a tap from the input on a pane held
// where open put it, with a post of yours unsent in the room, selects the
// row under the finger and leaves the view where it was drawn, so a second
// tap on the same cell acts as Enter on that row.
func TestMouseTapKeepsHeldView(t *testing.T) {
	recs := make([]rec, 60)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*1000, from: "bob", name: "Bob", text: fmt.Sprintf("message %02d", i)}
	}
	for _, w := range []int{100, 72, 44} {
		m, _ := pagingShell(w, 24, segView([][2]int64{{at(0, 7, 0), at(0, 9, 45)}}, nil, recs))
		p := post(1, "waits", client.Queued)
		p.Post.RoomID = "g"
		feed(m, outboxOf(p))
		// Held as open holds a room opened at its divider (unread.go,
		// hold): message 25 on top.
		m.pv.anchor, m.pv.delta, m.pv.anchored = m.items()[26].key, 0, true
		m.pv.opened, m.pv.held, m.pv.bottom = true, true, false
		m.settle()
		if _, _, ok := paneCell(m, "waits"); ok || !m.pv.anchored {
			t.Fatalf("%d: the pane is not held above the bottom:\n%s", w, plainScreen(m))
		}
		_, _, ok := paneCell(m, "message 30")
		if !ok {
			t.Fatalf("%d: message 30 not in view:\n%s", w, plainScreen(m))
		}
		x, y, _ := paneCell(m, "message 30")
		feed(m, tapAt(x, y)...)
		if m.top() != modeSelection || selText(m) != "message 30" {
			t.Fatalf("%d: top %v, selected %q", w, m.top(), selText(m))
		}
		if _, y2, _ := paneCell(m, "message 30"); y2 != y {
			t.Errorf("%d: the tapped row moved from screen row %d to %d:\n%s", w, y, y2, plainScreen(m))
		}
		feed(m, tapAt(x, y)...)
		if selText(m) != "message 30" {
			t.Errorf("%d: the second tap selected %q", w, selText(m))
		}
	}
}

// B8: a tap from the input on a pane held at its divider, with no post of
// yours unsent, keeps the view too (the case the fix of
// TestMouseTapKeepsHeldView newly reaches): the divider stays on its
// screen row, and a second tap on the same cell keeps the selection.
func TestMouseTapKeepsDividerView(t *testing.T) {
	for _, w := range []int{100, 72, 44} {
		var now time.Time
		m, _ := unreadShell(t, w, 24, 60, 20, &now)
		_, dy, ok := paneCell(m, "new messages")
		if !ok || m.selecting() {
			t.Fatalf("%d: not held at the divider:\n%s", w, plainScreen(m))
		}
		feed(m, tapAt(w-1, dy+4)...)
		if m.top() != modeSelection || !m.pv.hasSel {
			t.Fatalf("%d: top %v", w, m.top())
		}
		sel := m.pv.sel
		if _, y, _ := paneCell(m, "new messages"); y != dy {
			t.Errorf("%d: the divider moved from screen row %d to %d:\n%s", w, dy, y, plainScreen(m))
		}
		feed(m, tapAt(w-1, dy+4)...)
		if m.pv.sel != sel {
			t.Errorf("%d: the second tap selected %+v, want %+v", w, m.pv.sel, sel)
		}
	}
}
