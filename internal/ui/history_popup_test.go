package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// histShellAt is histShell at w×h, with sent texts saved in #general,
// oldest first.
func histShellAt(o Options, w, h int, sent ...string) *Shell {
	m, _ := inputShell(o, w, h)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	goRoom(m, roomRef{0, "general"})
	for _, s := range sent {
		m.remember(s)
	}
	return m
}

// sample is what the goldens sent in #general, oldest first.
var sample = []string{
	"good morning",
	"the deploy is at 3",
	"Rolling back now\nthe login page is broken\nback in 10 min",
	"can someone check the Login page?",
	"lunch?",
}

// The popup (B6, B7, B8, B9): the switcher's box near the top, its title
// and the query first, newest first; a query matched on a later line of
// a text, after "… ", with "↵ +N lines"; no match; nothing sent yet;
// under 60 columns the whole screen above the status bar; the line that
// says Enter replaces the draft; the status bar's hint; ASCII and no
// color.
func TestHistoryPopupGolden(t *testing.T) {
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		sent  []string
		draft string
		keys  []string
	}{
		{"open", Options{}, 100, 24, sample, "", nil},
		{"laterline", Options{}, 100, 24, sample, "", typed("LOGIN")},
		{"chosen", Options{}, 100, 24, sample, "", append(typed("login"), "ctrl+r")},
		{"nomatch", Options{}, 72, 16, sample, "", typed("zz")},
		{"empty", Options{}, 72, 16, nil, "", nil},
		{"off", Options{InputHistory: -1}, 72, 16, nil, "", nil},
		{"narrow", Options{}, 44, 20, sample, "", typed("in")},
		{"draft", Options{}, 100, 24, sample, "half typed", nil},
		{"ascii", Options{ASCII: true}, 72, 20, sample, "", typed("login")},
		{"nocolor", Options{NoColor: true}, 72, 20, sample, "draft", typed("login")},
		{"long", Options{}, 72, 20, []string{strings.Repeat("a long line that is cut ", 6) + "\nand more"}, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := histShellAt(tc.o, tc.w, tc.h, tc.sent...)
			keys(m, typed(tc.draft)...)
			keys(m, "ctrl+r")
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// Ctrl+R opens the popup over the current room's history (B6), newest
// first; the badge is HISTORY and the hint "Enter use · Esc close" (B9).
func TestHistoryPopupOpens(t *testing.T) {
	m := histShellAt(Options{}, 100, 24, sample...)
	keys(m, "ctrl+r")
	if m.top() != modeHistory || badges(m) != "INSERT>HISTORY" {
		t.Fatalf("stack %s", badges(m))
	}
	var got []string
	for _, hm := range m.histMatches() {
		got = append(got, hm.text)
	}
	want := slices.Clone(sample)
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Errorf("list %q, want %q", got, want)
	}
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "HISTORY") || !strings.HasSuffix(strings.TrimSpace(bar), "Enter use · Esc close") {
		t.Errorf("status bar %q", bar)
	}
	// Only in the input: Ctrl+R in selection mode does nothing.
	m = histShellAt(Options{}, 100, 24, sample...)
	keys(m, "esc", "ctrl+r")
	if m.top() != modeSelection {
		t.Errorf("from selection: %s", badges(m))
	}
}

// B14: with the history off (input_history_mib = 0) the popup says so in
// place of "nothing sent yet".
func TestHistoryPopupOff(t *testing.T) {
	m := histShellAt(Options{InputHistory: -1}, 72, 16)
	keys(m, "ctrl+r")
	if s := ansi.Strip(screen(m)); !strings.Contains(s, "input history is off (input_history_mib = 0)") || strings.Contains(s, "nothing sent yet") {
		t.Errorf("history off:\n%s", s)
	}
	m = histShellAt(Options{}, 72, 16)
	keys(m, "ctrl+r")
	if s := ansi.Strip(screen(m)); !strings.Contains(s, "nothing sent yet") || strings.Contains(s, "is off") {
		t.Errorf("history on:\n%s", s)
	}
}

// B7: a substring, case ignored; a row shows the line that holds the
// match, its place in the line, and how many lines the text has.
func TestHistoryPopupMatches(t *testing.T) {
	m := histShellAt(Options{}, 100, 24, sample...)
	keys(m, "ctrl+r")
	keys(m, typed("LoGiN")...)
	ms := m.histMatches()
	if len(ms) != 2 {
		t.Fatalf("matches %+v", ms)
	}
	if hm := ms[0]; hm.text != sample[3] || hm.at != 0 || hm.of != 1 || string([]rune(hm.line)[hm.from:hm.to]) != "Login" {
		t.Errorf("first %+v", hm)
	}
	if hm := ms[1]; hm.text != sample[2] || hm.at != 1 || hm.of != 3 || hm.line != "the login page is broken" || hm.from != 4 {
		t.Errorf("second %+v", hm)
	}
	row := linePlain(m.historyRow(ms[1], 50, false))
	if !strings.HasPrefix(row, "  … the login page is broken") || !strings.HasSuffix(row, "↵ +2 lines") {
		t.Errorf("row %q", row)
	}
	// Not a subsequence, as the switcher's: the letters must be together.
	keys(m, "ctrl+u")
	m.histQuery = []rune("lgn")
	if ms := m.histMatches(); len(ms) != 0 {
		t.Errorf("lgn matched %+v", ms)
	}
	s := ansi.Strip(m.View().Content)
	if !strings.Contains(s, "no match") || strings.Contains(s, "nothing sent yet") {
		t.Errorf("no match:\n%s", s)
	}
	m = histShellAt(Options{}, 100, 24)
	keys(m, "ctrl+r")
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "nothing sent yet") {
		t.Errorf("empty:\n%s", s)
	}
}

// B8: Up/Down and Ctrl+P/Ctrl+N move the ▶; Ctrl+R the next older match;
// typing and Backspace edit the query; Enter puts the text in the input,
// replacing the draft, the cursor at its end, and sends nothing; Esc
// leaves the draft; Ctrl+C quits, asking with an outbox.
func TestHistoryPopupKeys(t *testing.T) {
	m, s := inputShell(Options{}, 100, 24)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	goRoom(m, roomRef{0, "general"})
	for _, t := range sample {
		m.remember(t)
	}
	keys(m, typed("my draft")...)
	keys(m, "left", "left")
	keys(m, "ctrl+r")
	for _, step := range []struct {
		key string
		sel int
	}{{"down", 1}, {"ctrl+n", 2}, {"ctrl+r", 3}, {"up", 2}, {"ctrl+p", 1}, {"ctrl+p", 0}, {"up", 0}} {
		keys(m, step.key)
		if m.histSel != step.sel {
			t.Fatalf("%s: ▶ on %d, want %d", step.key, m.histSel, step.sel)
		}
	}
	for range 10 {
		keys(m, "ctrl+r")
	}
	if m.histSel != len(sample)-1 {
		t.Errorf("past the oldest: %d", m.histSel)
	}
	keys(m, typed("Lx")...)
	keys(m, "backspace")
	if string(m.histQuery) != "L" || m.histSel != 0 {
		t.Errorf("query %q, ▶ %d", string(m.histQuery), m.histSel)
	}
	keys(m, typed("ogin")...)
	keys(m, "ctrl+r", "enter")
	if m.top() != modeInput || string(m.draft) != sample[2] || m.pos() != len([]rune(sample[2])) || len(s.posts) != 0 {
		t.Errorf("enter: %s, draft %q at %d, sent %q", badges(m), string(m.draft), m.pos(), s.texts())
	}
	// The text is the draft now: Enter in the input sends it.
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{sample[2]}) {
		t.Errorf("sent %q", s.texts())
	}

	// Esc leaves the draft as it was, the cursor too.
	keys(m, typed("keep me")...)
	keys(m, "left", "ctrl+r")
	keys(m, typed("deploy")...)
	keys(m, "esc")
	if m.top() != modeInput || string(m.draft) != "keep me" || m.pos() != 6 {
		t.Errorf("esc: %s, draft %q at %d", badges(m), string(m.draft), m.pos())
	}
	// Enter on no match does nothing.
	keys(m, "ctrl+r")
	keys(m, typed("zz")...)
	keys(m, "enter")
	if m.top() != modeHistory || string(m.draft) != "keep me" {
		t.Errorf("enter on no match: %s, draft %q", badges(m), string(m.draft))
	}
	// A paste goes to the query, its first line.
	feed(m, tea.PasteMsg{Content: "top\nsecond"})
	if string(m.histQuery) != "zztop" {
		t.Errorf("paste: query %q", string(m.histQuery))
	}
	// Ctrl+C quits at once with an empty outbox.
	if cmd := keys(m, "ctrl+c"); cmd == nil {
		t.Errorf("ctrl+c did not quit")
	}

	// With posts in the outbox, Ctrl+C asks, over the popup.
	m2, _ := outShell(Options{}, 100, 30)
	m2.remember("x")
	feed(m2, outboxOf(post(1, "waits", client.Queued)))
	keys(m2, "ctrl+r", "ctrl+c")
	if m2.top() != modeConfirm || badges(m2) != "INSERT>HISTORY>" {
		t.Errorf("ctrl+c with an outbox: %s", badges(m2))
	}
	if bar := linePlain(m2.status(100)); !strings.Contains(bar, "HISTORY") {
		t.Errorf("the question's badge: %q", bar)
	}
	keys(m2, "n")
	if m2.top() != modeHistory {
		t.Errorf("after n: %s", badges(m2))
	}
}

// The popup's box covers the pane: the room under it is not read, as
// under the switcher.
func TestHistoryPopupNotInView(t *testing.T) {
	m := histShellAt(Options{}, 100, 24, sample...)
	m.chosen = true
	keys(m, "ctrl+r")
	if m.inView() {
		t.Error("in view under the popup")
	}
}

// Every size draws a whole grid, the list scrolled with the ▶.
func TestHistoryPopupSizes(t *testing.T) {
	var many []string
	for i := range 30 {
		many = append(many, strings.Repeat("x", i)+"\nline")
	}
	for w := minWidth; w <= 110; w += 7 {
		// Each compact height (4 to 7 rows) and the full layout's first.
		for h := minHeight; h <= 30; h += 1 + 2*b2i(h >= fullHeight) {
			m := histShellAt(Options{}, w, h, many...)
			keys(m, typed("d")...)
			keys(m, "ctrl+r")
			for range 15 {
				keys(m, "ctrl+r")
				checkGrid(t, m, w, h)
			}
			if s := ansi.Strip(m.View().Content); h > 6 && !strings.Contains(s, "history") {
				t.Errorf("%d×%d: no popup\n%s", w, h, s)
			}
		}
	}
}

// B7: the match is marked on whole grapheme clusters, so a query that
// matches part of one (the first person of a ZWJ family, the e of a
// decomposed é) does not split it: the row shows the text as it is (no
// ◌ for a part cut off), and every row is as wide as the box.
func TestHistoryPopupMatchWholeClusters(t *testing.T) {
	for _, tc := range []struct{ text, query string }{
		{"family 👨‍👩‍👧 here", "👨"},
		{"café au lait", "e"},
		{"café au lait", "cafe"},
	} {
		m := histShellAt(Options{}, 100, 24, tc.text)
		keys(m, "ctrl+r")
		keys(m, typed(tc.query)...)
		if len(m.histMatches()) != 1 {
			t.Fatalf("%q: no match for %q", tc.text, tc.query)
		}
		g := m.histGeom(100, 24)
		var row strings.Builder
		for _, sg := range m.historyRows(g)[2] {
			row.WriteString(sg.text.String())
		}
		if !strings.Contains(row.String(), tc.text) || strings.Contains(row.String(), "◌") {
			t.Errorf("%q, query %q: the row shows %q", tc.text, tc.query, row.String())
		}
		for i, l := range m.historyRows(g) {
			if l.width() != g.inner {
				t.Errorf("%q, query %q: row %d is %d cells, want %d", tc.text, tc.query, i, l.width(), g.inner)
			}
		}
		checkGrid(t, m, 100, 24)
	}
}

// B8: typing edits the query with Caps Lock or Num Lock on, as in the
// input (keys.go).
func TestHistoryPopupQueryWithLocks(t *testing.T) {
	m := histShellAt(Options{}, 100, 24, sample...)
	keys(m, "ctrl+r")
	feed(m, tea.KeyPressMsg{Code: 'L', Text: "L", Mod: tea.ModCapsLock},
		tea.KeyPressMsg{Code: 'u', Text: "u", Mod: tea.ModNumLock},
		tea.KeyPressMsg{Code: 'N', Text: "N", Mod: tea.ModCapsLock | tea.ModShift})
	if string(m.histQuery) != "LuN" {
		t.Errorf("query %q, want %q", string(m.histQuery), "LuN")
	}
}

// The popup's list is computed once for its room, query and history, not
// at each frame or key that moves the ▶ (work bound, not time): renders
// and moves recompute nothing; a new query, or a change to the history,
// once.
func TestHistoryPopupComputesOnce(t *testing.T) {
	m := histShellAt(Options{}, 100, 24, sample...)
	keys(m, typed("a draft")...)
	keys(m, "ctrl+r")
	n := m.histComputes
	for range 3 {
		_ = m.View()
	}
	keys(m, "down", "ctrl+n", "ctrl+r", "up", "ctrl+p")
	_ = m.View()
	if got := m.histComputes - n; got > 1 {
		t.Errorf("%d computations for renders and moves, want at most 1", got)
	}
	n = m.histComputes
	keys(m, typed("l")...)
	_ = m.View()
	_ = m.View()
	if got := m.histComputes - n; got != 1 {
		t.Errorf("%d computations after a key of the query, want 1", got)
	}
	n = m.histComputes
	m.remember("a new line")
	_ = m.View()
	_ = m.View()
	if got := m.histComputes - n; got != 1 {
		t.Errorf("%d computations after the history changed, want 1", got)
	}
	if ms := m.histMatches(); len(ms) == 0 || ms[0].text != "a new line" {
		t.Errorf("stale list %+v", ms)
	}
}
