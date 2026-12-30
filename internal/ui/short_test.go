package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// Short screens, 4 to 7 rows (fix-short-screen-compact-layout): the pane,
// the input and the status bar, with no room header and no rule; the
// sidebar still follows the width. Below 4 rows, "terminal too small".

// shortRows is the screen's rows without styles.
func shortRows(m *Shell) []string {
	return strings.Split(plainScreen(m), "\n")
}

// F1, F2: at 4 to 7 rows every width draws h rows: the pane, the prompt's
// row above the status bar, no rule and no header; 3 rows stay too small.
func TestShortScreenCompactLayout(t *testing.T) {
	for _, w := range []int{30, 57, 72, 100} {
		for h := 4; h <= 7; h++ {
			m := mouseShell(Options{}, w, h)
			rows := shortRows(m)
			screen := strings.Join(rows, "\n")
			if strings.Contains(screen, "too small") || len(rows) != h {
				t.Errorf("%d×%d: want %d rows of layout, got:\n%s", w, h, h, screen)
				continue
			}
			checkGrid(t, m, w, h)
			if !strings.Contains(rows[h-1], "WRITE") {
				t.Errorf("%d×%d: last row is not the status bar: %q", w, h, rows[h-1])
			}
			if !strings.HasPrefix(rows[h-2], "›") {
				t.Errorf("%d×%d: row above the status bar is not the input: %q", w, h, rows[h-2])
			}
			if strings.Contains(screen, "─") || strings.Contains(screen, "┴") {
				t.Errorf("%d×%d: the rule is drawn:\n%s", w, h, screen)
			}
			if w < narrowWidth && strings.Contains(screen, "#general ·") {
				t.Errorf("%d×%d: the room header is drawn:\n%s", w, h, screen)
			}
			if w >= narrowWidth && (!strings.Contains(rows[0], "│") || !strings.Contains(screen, "chat.example")) {
				t.Errorf("%d×%d: no sidebar:\n%s", w, h, screen)
			}
			if w >= 57 && !strings.Contains(screen, "evil.example") {
				t.Errorf("%d×%d: the newest message's last line is not shown:\n%s", w, h, screen)
			}
		}
	}
	for _, w := range []int{30, 57, 100} {
		m := mouseShell(Options{}, w, 3)
		if got := plainScreen(m); !strings.Contains(got, "terminal too small") {
			t.Errorf("%d×3: want terminal too small, got:\n%s", w, got)
		}
	}
}

// F3: with the rule gone, the draft's rows out of view are counted at the
// right of the status bar, with the badge kept.
func TestShortScreenInputMoreOnStatus(t *testing.T) {
	m := mouseShell(Options{}, 57, 6)
	keys(m, typed(strings.Repeat("word ", 30))...) // three rows at 55 cells
	bar := statusBar(m)
	if !strings.Contains(bar, "WRITE") || !strings.Contains(bar, "↑ 2 more") {
		t.Errorf("status bar %q: want the badge and ↑ 2 more\n%s", bar, plainScreen(m))
	}
}

// F4: taps work at 4 to 7 rows; the pane starts at the top row, with no
// header to step over.
func TestShortScreenTapSelects(t *testing.T) {
	for _, w := range []int{57, 100} {
		for h := 4; h <= 7; h++ {
			m := mouseShell(Options{}, w, h)
			tapText(t, m, "evil.example")
			if got := selText(m); !strings.Contains(got, "Maintenance") {
				t.Errorf("%d×%d: tap selected %q, want the server's message\n%s", w, h, got, plainScreen(m))
			}
		}
	}
}

// F5: the overlays draw within a short screen, the whole grid.
func TestShortScreenOverlaysFit(t *testing.T) {
	for _, w := range []int{44, 57, 100} {
		for h := 4; h <= 7; h++ {
			for _, open := range [][]string{{"f1"}, {"ctrl+k"}, {"f2"}, {"esc", "v"}} {
				m := mouseShell(Options{}, w, h)
				keys(m, open...)
				rows := shortRows(m)
				if strings.Contains(strings.Join(rows, "\n"), "too small") || len(rows) != h {
					t.Errorf("%d×%d after %v: want %d rows, got:\n%s", w, h, open, h, plainScreen(m))
					continue
				}
				checkGrid(t, m, w, h)
			}
		}
	}
}

// F3, C4: with the draft cut above and below, the count is at the status
// bar's right in the warning style, with the badge; a question's keys and
// a notice keep their place over it.
func TestShortScreenInputMoreBothWays(t *testing.T) {
	m := mouseShell(Options{}, 44, 5)
	keys(m, typed(strings.Repeat("word ", 24))...)  // three rows of eight words at 42 cells
	keys(m, slices.Repeat([]string{"left"}, 50)...) // the cursor on the middle row
	bar := statusBar(m)
	if !strings.Contains(bar, "WRITE") || !strings.Contains(bar, "↑ 1 more · ↓ 1 more") {
		t.Fatalf("status bar %q: want the badge and the count\n%s", bar, plainScreen(m))
	}
	if got := m.status(44).styled(false, true); !strings.Contains(got, "\x1b[") {
		t.Error("status bar not styled")
	}
	hints, st := m.statusHints(modeInput, false)
	if len(hints) != 1 || st != stWarn {
		t.Errorf("hints %q in style %v, want the count in the warning style", hints, st)
	}
	// A notice keeps its place; the count takes only the key hint's.
	m.say("pasted", stPlain)
	if bar := statusBar(m); !strings.Contains(bar, "pasted") {
		t.Errorf("status bar %q lost the notice", bar)
	}
	// A question's keys win over the count.
	m.ask(&confirmState{question: "send? y/N", short: "send?"})
	if bar := statusBar(m); strings.Contains(bar, "more") || !strings.Contains(bar, "send?") {
		t.Errorf("status bar %q: the question gives way", bar)
	}
}

// F3: the full layout keeps the count on the rule, not on the status bar.
func TestShortScreenFullHeightKeepsRule(t *testing.T) {
	m := mouseShell(Options{}, 57, 12)
	keys(m, typed(strings.Repeat("word ", 30))...)
	if bar := statusBar(m); strings.Contains(bar, "more") {
		t.Errorf("status bar %q: the count is on the rule at 12 rows", bar)
	}
	if !strings.Contains(plainScreen(m), "─") {
		t.Error("no rule at 12 rows")
	}
}

// F4, C5: a tap on a sidebar room and on the input acts as at full
// height, and the cursor sits in the input's row.
func TestShortScreenTapsAndCursor(t *testing.T) {
	for _, w := range []int{57, 100} {
		m := mouseShell(Options{}, w, 5)
		if cur := m.View().Cursor; cur == nil || cur.Y != 3 {
			t.Errorf("%d×5: cursor %+v, want row 3", w, cur)
		}
		keys(m, "esc")
		if m.top() != modeSelection {
			t.Fatalf("%d×5: Esc: %v", w, m.top())
		}
		feed(m, tapAt(3, 3)...) // the input row
		if m.top() != modeInput {
			t.Errorf("%d×5: tap on the input: mode %v", w, m.top())
		}
	}
	// At 100×5 the sidebar's window holds the current room alone; at
	// 100×7 a tap on another room goes there.
	m := mouseShell(Options{}, 100, 5)
	if x, y, ok := sideCell(m, "#general"); !ok || m.tapTarget(x, y).room != m.cur.id {
		t.Errorf("100×5: no tap target on the current room:\n%s", plainScreen(m))
	}
	m = mouseShell(Options{}, 100, 7)
	for y := range m.bodyHeight() {
		if tg := m.tapTarget(2, y); tg.region == "room" && tg.room != m.cur.id {
			feed(m, tapAt(2, y)...)
			if m.cur.id != tg.room {
				t.Errorf("100×7: a tap on room %q left the pane on %q", tg.room, m.cur.id)
			}
			return
		}
	}
	t.Errorf("no other sidebar room row to tap at 100×7:\n%s", plainScreen(m))
}

// F5, C6: the history popup, the server panel, Preferences, a menu, the
// completion popup and a question each draw the whole grid at 44×4 and
// 57×6, with a row of their list: a menu and the completion popup in their
// short forms at 4 rows (fix-menu-choice-four-rows).
func TestShortScreenOtherOverlaysFit(t *testing.T) {
	for _, sz := range [][2]int{{44, 4}, {57, 6}} {
		w, h := sz[0], sz[1]
		check := func(name string, m *Shell, want string) {
			t.Helper()
			rows := shortRows(m)
			screen := strings.Join(rows, "\n")
			if len(rows) != h || strings.Contains(screen, "too small") {
				t.Errorf("%s %d×%d: want %d rows, got:\n%s", name, w, h, h, screen)
				return
			}
			checkGrid(t, m, w, h)
			if !strings.Contains(ansi.Strip(strings.Join(rows[:h-1], "\n")), want) {
				t.Errorf("%s %d×%d: no %q above the status bar:\n%s", name, w, h, want, screen)
			}
		}
		m := histShellAt(Options{}, w, h, "good morning", "see you")
		keys(m, "ctrl+r")
		check("history", m, "▶ see you")
		m = histShellAt(Options{}, w, h, "good morning", "see you")
		keys(m, typed("dr")...)
		keys(m, "ctrl+r")
		check("history with a draft", m, "▶ see you")
		m, _ = panelShell(Options{}, w, h)
		keys(m, "f3")
		check("server panel", m, "directory is read-only")
		m = mouseShell(Options{}, w, h)
		keys(m, "f2")
		check("prefs", m, "No config.toml")
		m, _ = outShell(Options{}, w, h)
		m.menu = &muteMenu{title: line{glyph("Menu", stBold)}, items: []menuItem{{label: "Mute"}}}
		check("menu", m, "1  Mute")
		m, _ = outShell(Options{}, w, h)
		keys(m, "/")
		check("completion", m, "▶ /")
		m, _ = outShell(Options{}, w, h)
		m.ask(&confirmState{question: "paste 21 lines as a code block? y/N", short: "21 lines"})
		if bar := statusBar(m); !strings.Contains(bar, "paste 21 lines") {
			t.Errorf("question %d×%d: status bar %q", w, h, bar)
		}
		check("question", m, "›")
	}
}

// F5: with three rows above the status bar, help, Preferences, the server
// panel and the history popup with a draft each give up the blank row (or
// the rule) under their title for one row of their list; with four, they
// keep it, and help its headings.
func TestShortScreenOverlayListRow(t *testing.T) {
	for _, w := range []int{44, 57, 100} {
		m := mouseShell(Options{}, w, 4)
		keys(m, "f2")
		if rows := shortRows(m); !strings.Contains(rows[1], "No config.toml") {
			t.Errorf("prefs %d×4: no setting row:\n%s", w, plainScreen(m))
		}
		m, _ = panelShell(Options{}, w, 4)
		keys(m, "f3")
		if rows := shortRows(m); strings.TrimSpace(rows[1]) == "" {
			t.Errorf("server panel %d×4: no row:\n%s", w, plainScreen(m))
		}
		m = histShellAt(Options{}, w, 4, "good morning", "see you")
		keys(m, typed("dr")...)
		keys(m, "ctrl+r")
		if !strings.Contains(plainScreen(m), "▶ see you") {
			t.Errorf("history %d×4 with a draft: no row:\n%s", w, plainScreen(m))
		}
		m = mouseShell(Options{}, w, 4)
		keys(m, "f1")
		if rows := shortRows(m); !strings.Contains(rows[1], "Ctrl+") {
			t.Errorf("help %d×4: no key row:\n%s", w, plainScreen(m))
		}
	}
	m := mouseShell(Options{}, 57, 7)
	keys(m, "f1")
	if rows := shortRows(m); strings.TrimSpace(rows[1]) != "" || !strings.Contains(rows[2], anywhereTitle) {
		t.Errorf("help 57×7: want the blank row and the first heading:\n%s", plainScreen(m))
	}
}

// The completion popup lists a row wherever one fits under its top border
// (no room header in the compact layout; at 4 rows without its bottom
// border, fix-menu-choice-four-rows F3), and where none fits, at 4 rows
// under the reply bar, it stays closed: its keys and its status-bar hint
// never act for a popup that is not drawn (Esc ends the reply, Enter
// sends the draft as typed).
func TestShortScreenCompletionRoom(t *testing.T) {
	replying := func(t *testing.T, w, h int) (*Shell, *outbox) {
		t.Helper()
		m, s := outShell(Options{}, w, h)
		m.reply = &replyDraft{id: proto.LogID(at(4, 14, 25))}
		if !m.replying() {
			t.Fatal("not replying")
		}
		keys(m, typed("#gen")...)
		return m, s
	}
	for _, sz := range [][2]int{{57, 5}, {44, 5}, {57, 7}, {57, 4}, {44, 4}, {100, 4}} {
		m, s := outShell(Options{}, sz[0], sz[1])
		keys(m, typed("#gen")...)
		if !m.compShown() || !strings.Contains(plainScreen(m), "▶ #general") {
			t.Errorf("%d×%d: no room row:\n%s", sz[0], sz[1], plainScreen(m))
		}
		// Enter takes the ▶ row, and sends nothing.
		if keys(m, "enter"); len(s.posts) != 0 || string(m.draft) == "#gen" {
			t.Errorf("%d×%d: Enter sent %+v, draft %q; want the row chosen", sz[0], sz[1], s.posts, string(m.draft))
		}
		// Esc closes it, the text staying.
		m, _ = outShell(Options{}, sz[0], sz[1])
		keys(m, typed("#gen")...)
		if cpress(m, "esc"); m.compShown() || badges(m) != "WRITE" || string(m.draft) != "#gen" {
			t.Errorf("%d×%d: Esc: shown %v, stack %s, draft %q", sz[0], sz[1], m.compShown(), badges(m), string(m.draft))
		}
	}
	// The reply bar takes a row from the popup: at 5 rows it has the short
	// form, the reply bar and the input still drawn.
	for _, w := range []int{44, 57, 100} {
		m, _ := replying(t, w, 5)
		rows := shortRows(m)
		if !m.compShown() || !strings.Contains(rows[0], " rooms ") || !strings.Contains(rows[1], "▶ #general") || !strings.HasPrefix(rows[3], "› #gen") {
			t.Errorf("%d×5, replying: want the short form over the pane's two rows:\n%s", w, plainScreen(m))
		}
		checkGrid(t, m, w, 5)
	}
	// At 4 rows one row is left: it stays closed.
	for _, w := range []int{44, 57, 100} {
		m, _ := replying(t, w, 4)
		if m.compShown() {
			t.Errorf("%d×4, replying: the popup counts as shown with no row drawn:\n%s", w, plainScreen(m))
		}
		if bar := statusBar(m); strings.Contains(bar, "choose") {
			t.Errorf("%d×4, replying: status bar %q has the popup's keys", w, bar)
		}
		// Esc is the reply's: it ends it, the text staying.
		if cpress(m, "esc"); m.replying() || string(m.draft) != "#gen" {
			t.Errorf("%d×4, replying: Esc: stack %s, draft %q", w, badges(m), string(m.draft))
		}
		m, s := replying(t, w, 4)
		if keys(m, "enter"); len(s.posts) != 1 || s.posts[0].Text != "#gen" {
			t.Errorf("%d×4, replying: Enter sent %+v, want #gen as typed", w, s.posts)
		}
	}
}

// F3: the count takes the key hint's place, never that of the reason a
// server is not connected, of `Ctrl+T now` or of the reason after
// `reconnected 14:02`: each form gives way on its own.
func TestShortScreenCountKeepsReason(t *testing.T) {
	for _, tt := range []struct {
		name string
		msgs []tea.Msg
		want string
	}{
		// A reason with `Ctrl+T now`.
		{"waiting", []tea.Msg{backoff(12*time.Second, "refused")}, "refused"},
		// A reason without a tail: no wait to cut short.
		{"signedout", []tea.Msg{state(client.SignedOut, "account suspended")}, "account suspended"},
		// The reason in parentheses after `reconnected`, with no other.
		{"reconnected", []tea.Msg{backoff(time.Second, "reset"), liveMsg}, "(reset)"},
	} {
		now := paneNow
		m := mouseShell(Options{}, 57, 6)
		m.now = func() time.Time { return now }
		feed(m, tt.msgs...)
		keys(m, typed(strings.Repeat("word ", 30))...)
		if bar := statusBar(m); !strings.Contains(bar, tt.want) {
			t.Errorf("%s: status bar %q: the reason %q gave way to the count\n%s", tt.name, bar, tt.want, plainScreen(m))
		}
	}
}

// A one-row pane (4 rows with the reply bar up) draws no newer row: the
// selected message keeps that row (found by the second code review: the
// row hid the selection).
func TestShortScreenOneRowPaneKeepsSelection(t *testing.T) {
	newer := serverMsg{0, viewOf(append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"})...)}
	for _, w := range []int{57, 100} {
		m := mouseShell(Options{}, w, 4)
		keys(m, "up", "r", "shift+up", "g")
		if !m.replying() || m.top() != modeSelection {
			t.Fatalf("%d×4: replying %v, mode %v, want a reply in selection mode\n%s", w, m.replying(), m.top(), plainScreen(m))
		}
		if _, n := m.paneSize(); n != 1 {
			t.Fatalf("%d×4: pane of %d rows, want 1\n%s", w, n, plainScreen(m))
		}
		sel := m.pv.sel
		feed(m, newer)
		screen := plainScreen(m)
		if strings.Contains(screen, "newer message") {
			t.Errorf("%d×4: the newer row covers the pane's only row:\n%s", w, screen)
		}
		if m.pv.sel != sel || !m.drawn(index(m.items(), sel)) {
			t.Errorf("%d×4: the selection is not drawn:\n%s", w, screen)
		}
	}
}

// A tap on the only row of a one-row pane, scrolled up with a newer
// message come in, is a tap on the message drawn there, never the newer
// row's G (the re-check of the second code review: newerIn reaches the
// tap path too).
func TestShortScreenOneRowPaneTapSelects(t *testing.T) {
	newer := serverMsg{0, viewOf(append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"})...)}
	for _, w := range []int{57, 100} {
		m := mouseShell(Options{}, w, 4)
		keys(m, "up", "r", "shift+up", "g")
		if !m.replying() || m.top() != modeSelection {
			t.Fatalf("%d×4: replying %v, mode %v, want a reply in selection mode\n%s", w, m.replying(), m.top(), plainScreen(m))
		}
		if _, n := m.paneSize(); n != 1 {
			t.Fatalf("%d×4: pane of %d rows, want 1\n%s", w, n, plainScreen(m))
		}
		feed(m, newer)
		if _, _, _, k := m.paneWindow(m.paneSize()); k != 0 {
			t.Errorf("%d×4: newer row counts %d in a one-row pane", w, k)
		}
		if tg := m.tapTarget(w-1, 0); tg.region != "pane" || tg.key != m.pv.sel {
			t.Errorf("%d×4: tap target %+v, want the selected message's pane row", w, tg)
		}
		sel, text := m.pv.sel, selText(m)
		feed(m, tapAt(w-1, 0)...)
		if m.pv.sel != sel || selText(m) != text || strings.Contains(selText(m), "one more") {
			t.Errorf("%d×4: tap selected %q, want %q where it was drawn\n%s", w, selText(m), text, plainScreen(m))
		}
		if m.top() != modeSelection {
			t.Errorf("%d×4: tap left selection mode: %v", w, m.top())
		}
	}
}

// F3, F5: goldens of the compact screen states (CLAUDE.md, Testing
// standard): help without its headings or the blank row under its title
// (44×4) and without its headings, the blank row kept (57×5);
// Preferences, the server panel and the switcher at 44×4; the history
// popup over a draft at 57×5; and the draft's count on the status bar at
// 57×6.
func TestShortScreenGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(w, h int) *Shell
		w, h int
		keys []string
	}{
		{"help44x4", roomShell, 44, 4, []string{"f1"}},
		{"help57x5", roomShell, 57, 5, []string{"f1"}},
		{"prefs44x4", roomShell, 44, 4, []string{"f2"}},
		{"panel44x4", func(w, h int) *Shell { m, _ := panelShell(Options{}, w, h); return m }, 44, 4, []string{"f3"}},
		{"switcher44x4", roomShell, 44, 4, []string{"ctrl+k"}},
		{"history57x5draft", func(w, h int) *Shell {
			return histShellAt(Options{}, w, h, "good morning", "see you")
		}, 57, 5, append(typed("dr"), "ctrl+r")},
		{"inputmore57x6", roomShell, 57, 6, typed(strings.Repeat("word ", 30))},
		{"pausemenu44x4", pauseMenuShell(Options{}), 44, 4, nil},
		{"pausemenuascii44x4", pauseMenuShell(Options{ASCII: true}), 44, 4, nil},
		{"roommenu44x4", roomMenuShell, 44, 4, nil},
		{"roommenu72x4", roomMenuShell, 72, 4, nil},
		{"statusmenu44x4", statusMenuShell, 44, 4, nil},
		{"completion44x4", func(w, h int) *Shell { m, _ := outShell(Options{}, w, h); return m }, 44, 4, []string{"/"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.make(tc.w, tc.h)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// roomShell is mouseShell with the default options: a room with messages
// in view.
func roomShell(w, h int) *Shell { return mouseShell(Options{}, w, h) }
