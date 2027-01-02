package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// The completion popup of slice M3.1c1 (docs/briefs/M3.1c1.md, B1–B14).

// ckey is key, for the keys it does not make: Tab, Shift+Tab, the
// function keys and Alt+Enter.
func ckey(name string) tea.KeyPressMsg {
	switch name {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "f1":
		return tea.KeyPressMsg{Code: tea.KeyF1}
	case "f2":
		return tea.KeyPressMsg{Code: tea.KeyF2}
	case "f3":
		return tea.KeyPressMsg{Code: tea.KeyF3}
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	case "alt+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	}
	return key(name)
}

// cpress feeds the keys, named as ckey does.
func cpress(m *Shell, names ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, n := range names {
		_, cmd = m.Update(ckey(n))
	}
	return cmd
}

// compShell is a room's shell at 100×30 with an empty input.
func compShell() (*Shell, *outbox) { return outShell(Options{}, 100, 30) }

// names are the rows' names and the chosen one's.
func compNames(m *Shell) ([]string, string) {
	_, rows, _ := m.compState()
	var out []string
	for _, r := range rows {
		out = append(out, r.name)
	}
	if len(out) == 0 {
		return nil, ""
	}
	return out, out[min(m.comp.sel, len(out)-1)]
}

// helpOrder is the commands apron-tui runs itself, in the help's order.
var helpOrder = []string{"/keys", "/help", "/prefs", "/mute", "/unmute", "/status", "/log", "/nick", "/join", "/create", "/create-private", "/thread", "/leave", "/rename", "/topic", "/invite", "/remove", "/members", "/upload", "/reconnect", "/refresh", "/mouse", "/read", "/read all", "/set return", "/add-server", "/quit"}

// C1 (B1, B2, B13): `/` as the first character shows the popup with the
// help's commands in its order, the badge stays WRITE and the status
// bar's hint is the popup's. A command that does not work and /notify
// have no row, and the rows are the table's: a new command with
// a run comes with its row.
func TestCompletionRows(t *testing.T) {
	m, _ := compShell()
	if m.compShown() {
		t.Fatal("shown on an empty draft")
	}
	keys(m, "/")
	names, chosen := compNames(m)
	if !m.compShown() || !slices.Equal(names, helpOrder) || chosen != "/keys" {
		t.Fatalf("shown %v, rows %q, chosen %q", m.compShown(), names, chosen)
	}
	if got := badges(m); got != "WRITE" {
		t.Errorf("stack %s", got)
	}
	// The ▶ is on /keys, which Enter runs (M4.1a2, B18).
	if bar := statusBar(m); !strings.HasPrefix(bar, " WRITE ") || !strings.HasSuffix(strings.TrimRight(bar, " "), "↑↓ move · Enter run · Esc close") {
		t.Errorf("status bar %q", bar)
	}
	for _, n := range []string{"/notify"} {
		if slices.Contains(names, n) {
			t.Errorf("%s is listed", n)
		}
	}
	// Each row has the help's text for its command.
	_, rows, _ := m.compState()
	for _, r := range rows {
		if r.desc == "" {
			t.Errorf("%s has no text", r.name)
		}
	}
	// The rows are every command of a working row that runs here.
	var want []string
	for _, r := range bindings {
		if r.works && r.run != nil {
			want = append(want, r.commands...)
		}
	}
	slices.Sort(want)
	got := slices.Clone(names)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, the table's commands %q", got, want)
	}
	// The status bar's own hint comes back when it is closed.
	keys(m, "esc")
	if bar := statusBar(m); strings.Contains(bar, "Enter run") {
		t.Errorf("closed, status bar %q", bar)
	}
}

// C3 (B5): Up and Down, Ctrl+P and Ctrl+N, Tab and Shift+Tab move the ▶
// and wrap; Ctrl+N and Ctrl+P switch no room; the draft does not change.
func TestCompletionKeys(t *testing.T) {
	m, _ := compShell()
	cur := m.cur
	keys(m, "/")
	steps := []struct {
		key  string
		want string
	}{
		{"down", "/help"}, {"ctrl+n", "/prefs"}, {"tab", "/mute"}, {"up", "/prefs"}, {"ctrl+p", "/help"}, {"shift+tab", "/keys"},
		{"up", "/quit"}, {"down", "/keys"}, // wrapped both ways
		{"shift+tab", "/quit"}, {"tab", "/keys"},
	}
	for i, s := range steps {
		cpress(m, s.key)
		if _, got := compNames(m); got != s.want {
			t.Fatalf("step %d, %s: ▶ on %q, want %q", i, s.key, got, s.want)
		}
		if m.cur != cur || m.top() != modeInput || string(m.draft) != "/" || !m.compShown() {
			t.Fatalf("step %d, %s: room %v, stack %s, draft %q", i, s.key, m.cur, badges(m), string(m.draft))
		}
	}
	// Typing puts the ▶ back on the first row.
	cpress(m, "down", "down")
	keys(m, "r")
	if _, got := compNames(m); got != "/rename" {
		t.Errorf("after typing: ▶ on %q", got)
	}
}

// C4 (B5): Enter puts the chosen name and a space in place of the text
// from the `/` to the cursor, the cursor after the space, the text after
// the cursor kept; it sends nothing. With the text equal to the chosen
// name it sends.
func TestCompletionChoose(t *testing.T) {
	m, s := compShell()
	keys(m, typed("/ni")...)
	cpress(m, "enter")
	if string(m.draft) != "/nick " || m.pos() != 6 || len(s.cmds) != 0 || len(s.posts) != 0 {
		t.Fatalf("draft %q at %d, sent %q %q", string(m.draft), m.pos(), s.cmdTexts(), s.texts())
	}
	// The word after the cursor stays.
	m, s = compShell()
	m.draft = []rune("/mo and more")
	m.setPos(3)
	feed(m)
	cpress(m, "enter")
	if string(m.draft) != "/mouse  and more" || m.pos() != 7 || len(s.cmds) != 0 {
		t.Errorf("draft %q at %d", string(m.draft), m.pos())
	}
	// A chosen row of the list, not the first.
	m, _ = compShell()
	keys(m, "/")
	cpress(m, "down", "down", "down", "enter")
	if string(m.draft) != "/mute " {
		t.Errorf("draft %q", string(m.draft))
	}
	// A name of several words: /set lists /set return, which Enter chooses.
	m, _ = compShell()
	keys(m, typed("/set")...)
	cpress(m, "enter")
	if string(m.draft) != "/set return " || m.compShown() {
		t.Errorf("draft %q, shown %v", string(m.draft), m.compShown())
	}
	// Typed in full: Enter sends, here /read, which runs in apron-tui.
	m, s = compShell()
	keys(m, typed("/read")...)
	if _, ch := compNames(m); ch != "/read" {
		t.Fatalf("▶ on %q", ch)
	}
	cpress(m, "enter")
	if len(m.draft) != 0 || len(s.cmds) != 0 {
		t.Errorf("/read typed in full: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
	m, _ = compShell()
	keys(m, typed("/read")...)
	cpress(m, "down", "enter") // /read all takes no words: it runs (M4.1a2, B7)
	if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/read all"}) {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
	// A command run here, typed after a choice: /nick Ada runs and is saved.
	m, _ = compShell()
	keys(m, typed("/ni")...)
	cpress(m, "enter")
	keys(m, typed("Ada")...)
	cpress(m, "enter")
	if len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/nick Ada"}) {
		t.Errorf("draft %q, history %q", string(m.draft), m.historyHere())
	}
}

// C5, C6 (B3, B4): a row matches the start of its name, case as typed;
// no other match; with no row there is no popup and Enter sends; a space
// keeps it while the text still starts a listed name.
func TestCompletionMatch(t *testing.T) {
	for _, tc := range []struct {
		draft string
		want  []string
	}{
		{"/", helpOrder},
		{"/s", []string{"/status", "/set return"}},
		{"/se", []string{"/set return"}},
		{"/re", []string{"/rename", "/remove", "/reconnect", "/refresh", "/read", "/read all"}},
		{"/read ", []string{"/read all"}},
		{"/read a", []string{"/read all"}},
		{"/set ", []string{"/set return"}},
		{"/set r", []string{"/set return"}},
		{"/set return ", nil},
		{"/nick ", nil},
		{"/nick Ad", nil},
		{"/con", nil}, // not "contains": /reconnect
		{"/ec", nil},
		{"/Re", nil}, // case as typed
		{"/READ", nil},
		{"/x ", nil},
	} {
		m, _ := compShell()
		keys(m, typed(tc.draft)...)
		if got, _ := compNames(m); !slices.Equal(got, tc.want) || m.compShown() != (len(tc.want) > 0) {
			t.Errorf("%q: rows %q, shown %v, want %q", tc.draft, got, m.compShown(), tc.want)
		}
	}
	// With no row, every key does what it does in the input, and Enter
	// sends the line to the server as today.
	m, s := compShell()
	keys(m, typed("/con")...)
	cpress(m, "up")
	if m.top() != modeInput || string(m.draft) != "/con" {
		t.Errorf("Up: stack %s, draft %q", badges(m), string(m.draft))
	}
	cpress(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/con"}) || len(m.draft) != 0 {
		t.Errorf("sent %q, draft %q", s.cmdTexts(), string(m.draft))
	}
	// It shows again when a row matches.
	m, _ = compShell()
	keys(m, typed("/rex")...)
	if m.compShown() {
		t.Error("shown for /rex")
	}
	keys(m, "backspace")
	if !m.compShown() {
		t.Error("not shown again once a row matches")
	}
}

// C7 (B1): none for `//`, a draft with a line break, the welcome
// screen, selection mode, a paste; a paste closes an open one; the
// cursor must stand after the `/`.
func TestCompletionOpens(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("//")...)
	if m.compShown() {
		t.Error("shown for //")
	}
	keys(m, "backspace", "backspace", "x", "/")
	if m.compShown() {
		t.Error("shown for x/")
	}
	m, _ = compShell()
	m.enhanced = true // where a Ctrl+J is a line break, not a Return
	keys(m, typed("/re")...)
	cpress(m, "ctrl+j")
	if m.compShown() || !strings.Contains(string(m.draft), "\n") {
		t.Errorf("shown with a line break: %q", string(m.draft))
	}
	m, _ = compShell()
	m.draft = []rune("/re\nmore")
	m.setPos(3)
	feed(m)
	if m.compShown() {
		t.Error("shown for a draft of two lines")
	}
	// The cursor on or before the /.
	m, _ = compShell()
	keys(m, typed("/re")...)
	cpress(m, "left", "left", "left")
	if m.pos() != 0 || m.compShown() {
		t.Errorf("cursor at %d, shown %v", m.pos(), m.compShown())
	}
	// A paste closes an open popup and never opens it.
	m, _ = compShell()
	keys(m, typed("/r")...)
	feed(m, tea.PasteMsg{Content: "ead"})
	if string(m.draft) != "/read" || m.compShown() {
		t.Errorf("after a paste: draft %q, shown %v", string(m.draft), m.compShown())
	}
	m, _ = compShell()
	feed(m, tea.PasteMsg{Content: "/read"})
	if m.compShown() {
		t.Error("a paste opened it")
	}
	// Tab opens it again (B6).
	cpress(m, "tab")
	if !m.compShown() {
		t.Error("Tab did not open it")
	}
	// Selection mode, and the welcome screen.
	m, _ = compShell()
	keys(m, typed("/re")...)
	m.stack = append(m.stack, modeSelection)
	if m.compShown() {
		t.Error("shown in selection mode")
	}
	w := shellWith(Options{}, 100, 30, nil)
	keys(w, "/")
	if w.compShown() || string(w.addr) != "/" {
		t.Errorf("welcome: shown %v, address %q", w.compShown(), string(w.addr))
	}
}

// C8 (B6, B7): Esc closes it and keeps the text; typing on in the word
// keeps it closed; Tab opens it again; a new draft starts afresh; Tab
// with no such word does nothing.
func TestCompletionEsc(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("/re")...)
	cpress(m, "esc")
	if m.compShown() || string(m.draft) != "/re" || badges(m) != "WRITE" {
		t.Fatalf("Esc: shown %v, draft %q, stack %s", m.compShown(), string(m.draft), badges(m))
	}
	keys(m, "a")
	if m.compShown() || string(m.draft) != "/rea" {
		t.Errorf("typing on: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	cpress(m, "tab")
	if !m.compShown() || badges(m) != "WRITE" {
		t.Errorf("Tab: shown %v", m.compShown())
	}
	// Esc, with it closed, is the input's: selection mode.
	cpress(m, "esc", "esc")
	if badges(m) != "WRITE>MESSAGES" || string(m.draft) != "/rea" {
		t.Errorf("second Esc: stack %s, draft %q", badges(m), string(m.draft))
	}
	// A sent draft starts afresh.
	m, _ = compShell()
	keys(m, typed("/read")...)
	cpress(m, "esc", "enter")
	if len(m.draft) != 0 {
		t.Fatalf("draft %q", string(m.draft))
	}
	keys(m, typed("/re")...)
	if !m.compShown() {
		t.Error("a new draft stayed closed")
	}
	// Another room's draft does too.
	m, _ = compShell()
	keys(m, typed("/re")...)
	cpress(m, "esc")
	other := roomRef{0, "ops"}
	goRoom(m, other)
	keys(m, typed("/re")...)
	if !m.compShown() {
		t.Error("another room's draft stayed closed")
	}
	// Tab where there is no such word.
	m, _ = compShell()
	for _, d := range []string{"", "hello", "//", "/con", "/nick "} {
		m.draft = []rune(d)
		m.setPos(len(m.draft))
		feed(m)
		cpress(m, "tab")
		if m.compShown() || string(m.draft) != d || badges(m) != "WRITE" {
			t.Errorf("Tab on %q: shown %v, draft %q, stack %s", d, m.compShown(), string(m.draft), badges(m))
		}
	}
}

// C9 (B5, B8, B9): Left, Right, Ctrl+U, Ctrl+J, Shift+Up and Shift+Down,
// PgUp and PgDn, and Backspace past the `/` close it, then act as in the
// input.
func TestCompletionCloses(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("/re")...)
	cpress(m, "left")
	if m.compShown() || m.pos() != 2 || string(m.draft) != "/re" {
		t.Errorf("Left: shown %v, at %d", m.compShown(), m.pos())
	}
	cpress(m, "right")
	if m.compShown() || m.pos() != 3 {
		t.Errorf("Right: shown %v, at %d", m.compShown(), m.pos())
	}
	// Backspace follows the word, then past the / closes it.
	m, _ = compShell()
	keys(m, typed("/re")...)
	keys(m, "backspace")
	if !m.compShown() || string(m.draft) != "/r" {
		t.Errorf("Backspace: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	keys(m, "backspace")
	if !m.compShown() || string(m.draft) != "/" {
		t.Errorf("Backspace: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	keys(m, "backspace")
	if m.compShown() || len(m.draft) != 0 {
		t.Errorf("past the /: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	// Ctrl+U deletes from the line's start to the cursor.
	m, _ = compShell()
	keys(m, typed("/re")...)
	cpress(m, "ctrl+u")
	if m.compShown() || len(m.draft) != 0 {
		t.Errorf("Ctrl+U: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	// Ctrl+J and Alt+Enter add a line break.
	for _, k := range []string{"ctrl+j", "alt+enter"} {
		m, _ = compShell()
		m.enhanced = true
		keys(m, typed("/re")...)
		cpress(m, k)
		if m.compShown() || string(m.draft) != "/re\n" {
			t.Errorf("%s: shown %v, draft %q", k, m.compShown(), string(m.draft))
		}
	}
	// Shift+Up, Shift+Down, PgUp and PgDn: selection mode, as from the
	// input.
	for _, k := range []string{"shift+up", "shift+down", "pgup", "pgdown"} {
		m, _ = compShell()
		keys(m, typed("/re")...)
		cpress(m, k)
		if m.compShown() || badges(m) != "WRITE>MESSAGES" || string(m.draft) != "/re" {
			t.Errorf("%s: shown %v, stack %s, draft %q", k, m.compShown(), badges(m), string(m.draft))
		}
	}
}

// C10 (B9): Ctrl+K, F1, F2 and F3 close it and open their overlay;
// Ctrl+L and Ctrl+T act and leave it open, as does Ctrl+Y with nothing to
// put back; Ctrl+C quits; Alt+k closes it and types k.
func TestCompletionOtherKeys(t *testing.T) {
	for _, tc := range []struct {
		key, stack string
	}{{"ctrl+k", "WRITE>SWITCH"}, {"f1", "WRITE>HELP"}, {"f2", "WRITE>PREFS"}, {"f3", "WRITE>SERVER"}} {
		m, _ := compShell()
		keys(m, typed("/re")...)
		cpress(m, tc.key)
		if got := badges(m); got != tc.stack || m.compShown() || string(m.draft) != "/re" {
			t.Errorf("%s: stack %s, shown %v, draft %q", tc.key, got, m.compShown(), string(m.draft))
		}
		// Back from the overlay, the popup stays closed until Tab.
		cpress(m, "esc")
		if m.top() == modeInput && m.compShown() {
			t.Errorf("%s: back from it, the popup is open", tc.key)
		}
	}
	for _, k := range []string{"ctrl+l", "ctrl+t", "ctrl+y"} {
		m, _ := compShell()
		keys(m, typed("/re")...)
		cmd := cpress(m, k)
		if !m.compShown() || string(m.draft) != "/re" || m.top() != modeInput {
			t.Errorf("%s: shown %v, draft %q", k, m.compShown(), string(m.draft))
		}
		if k == "ctrl+l" && cmd == nil {
			t.Error("Ctrl+L did not redraw")
		}
	}
	m, _ := compShell()
	keys(m, typed("/re")...)
	if !quits(cpress(m, "ctrl+c")) {
		t.Error("Ctrl+C did not quit")
	}
	m, _ = compShell()
	keys(m, typed("/re")...)
	cpress(m, "alt+k")
	if m.compShown() || string(m.draft) != "/rek" || badges(m) != "WRITE" {
		t.Errorf("Alt+k: shown %v, draft %q, stack %s", m.compShown(), string(m.draft), badges(m))
	}
	// Alt+Up with a binding is not Esc, then Up: the room before, the
	// draft staying in its room (M4.1a1, B8).
	m, _ = compShell()
	keys(m, typed("/re")...)
	from := m.cur
	cpress(m, "alt+up")
	if m.cur == from || badges(m) != "WRITE" {
		t.Errorf("Alt+Up: room %v, stack %s", m.cur, badges(m))
	}
	cpress(m, "alt+down")
	if m.cur != from || string(m.draft) != "/re" {
		t.Errorf("Alt+Down back: room %v, draft %q", m.cur, string(m.draft))
	}
}

// C11 (B10): a question over it takes the keys; after the answer the
// popup is back, unchanged.
func TestCompletionUnderConfirm(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(written(post(1, "a", client.Sending), now), post(2, "b", client.Queued)))
	keys(m, typed("/re")...)
	cpress(m, "down")
	if m.compShown() == false {
		t.Fatal("not shown")
	}
	cpress(m, "ctrl+c")
	if m.confirm == nil || !m.compShown() {
		t.Fatalf("question %v, shown %v", m.confirm, m.compShown())
	}
	// Its keys: the popup's wait.
	cpress(m, "down", "tab", "up")
	if m.confirm == nil || m.comp.sel != 1 || string(m.draft) != "/re" {
		t.Fatalf("a popup key reached the popup: question %v, ▶ %d, draft %q", m.confirm, m.comp.sel, string(m.draft))
	}
	cpress(m, "n")
	if m.confirm != nil || !m.compShown() || m.comp.sel != 1 || string(m.draft) != "/re" {
		t.Errorf("after the answer: shown %v, ▶ %d, draft %q", m.compShown(), m.comp.sel, string(m.draft))
	}
	// A second question: the draw has the popup under it too.
	cpress(m, "ctrl+c")
	if !strings.Contains(screen(m), "commands") {
		t.Error("the popup is not drawn under the question")
	}
	cpress(m, "n")
	if !m.compShown() || m.comp.sel != 1 {
		t.Errorf("n: shown %v, ▶ %d", m.compShown(), m.comp.sel)
	}
}

// C12 (B11): taps and the wheel do nothing while it is shown; with it
// closed the same wheel enters selection mode.
func TestCompletionMouse(t *testing.T) {
	m, _ := compShell()
	keys(m, typed("/re")...)
	for _, msgs := range [][]tea.Msg{
		{wheelAt(tea.MouseWheelUp, 60, 5)},
		{wheelAt(tea.MouseWheelDown, 60, 5)},
		{wheelAt(tea.MouseWheelUp, 5, 5)},
		tapAt(60, 5),  // the pane
		tapAt(3, 3),   // the sidebar
		tapAt(10, 27), // the input
		tapAt(30, 26), // the popup's rows
	} {
		sel := m.comp.sel
		feed(m, msgs...)
		if badges(m) != "WRITE" || !m.compShown() || m.comp.sel != sel || string(m.draft) != "/re" || m.cur != (roomRef{0, "general"}) {
			t.Fatalf("%v: stack %s, shown %v, draft %q, room %v", msgs, badges(m), m.compShown(), string(m.draft), m.cur)
		}
	}
	if m.mouseTakes() {
		t.Error("mouseTakes while shown")
	}
	cpress(m, "esc")
	feed(m, wheelAt(tea.MouseWheelUp, 60, 5))
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("closed, the wheel did nothing: %s", badges(m))
	}
}

// The popup's size and place (B12), by its geometry.
func TestCompletionBox(t *testing.T) {
	rows := make([]compRow, 13)
	for i := range rows {
		rows[i] = compRow{name: "/c" + strings.Repeat("x", i), desc: "text"}
	}
	g, ok := compBox(rows, 0, 2, 100, 24, 26, compColMax)
	if !ok || g.list != 8 || g.x != 26 || g.bw > 60 || g.bottom != 26 || g.first != 0 {
		t.Errorf("100 wide: %+v", g)
	}
	if g, _ := compBox(rows, 10, 2, 100, 24, 26, compColMax); g.first != 3 {
		t.Errorf("▶ on row 10: first %d", g.first)
	}
	// Under 60 columns the whole width, from the first cell.
	if g, _ := compBox(rows, 0, 2, 44, 0, 20, compColMax); g.x != 0 || g.bw != 44 {
		t.Errorf("44 wide: %+v", g)
	}
	// Fewer rows where the pane is short, and none where it has no room.
	if g, _ := compBox(rows, 0, 2, 100, 24, 6, compColMax); g.list != 5 {
		t.Errorf("short pane: %+v", g)
	}
	if g, _ := compBox(rows, 0, 2, 44, 0, 4, compColMax); g.list != 2 {
		t.Errorf("no sidebar, header: %+v", g)
	}
	if _, ok := compBox(rows, 0, 2, 100, 24, 1, compColMax); ok {
		t.Error("a box in one row")
	}
	// The smallest box: one row, its top border on the pane's first
	// row with a sidebar, below the room header without one.
	for _, c := range []struct {
		side, rule, list, minTop int
		ok                       bool
	}{
		{24, 2, 1, 0, true},
		{0, 2, 0, 0, false},
		{0, 3, 1, 1, true},
		{0, 4, 2, 1, true},
		{24, 26, 8, 0, true},
	} {
		g, ok := compBox(rows, 0, 2, 100, c.side, c.rule, compColMax)
		if ok != c.ok || ok && g.list != c.list {
			t.Errorf("side %d rule %d: ok %v, %+v", c.side, c.rule, ok, g)
			continue
		}
		if ok && g.bottom-g.list-1 < c.minTop {
			t.Errorf("side %d rule %d: top border on row %d",
				c.side, c.rule, g.bottom-g.list-1)
		}
	}
	// Moved left to fit, never over the sidebar.
	if g, _ := compBox(rows[:2], 0, 90, 100, 24, 26, compColMax); g.x != 100-g.bw {
		t.Errorf("at the right edge: %+v", g)
	}
	if g, _ := compBox(rows, 0, 0, 100, 24, 26, compColMax); g.x != 26 {
		t.Errorf("at column 0: %+v", g)
	}
}

// C1, C2: the popup drawn, at 100×30, 72×24 and 44×24: on `/`, on `/s`
// (two rows) and `/se` (one), on a scrolled list (`1–8 of 13`, the ▶
// past row 8), a draft of two input rows, in ASCII and without color.
func TestCompletionGolden(t *testing.T) {
	long := "/re " + strings.Repeat("and some more text to fill the row ", 4)
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		draft string
		keys  []string
		at    int // the cursor's place, when not the end
	}{
		{"slash100", Options{}, 100, 30, "/", nil, -1},
		{"slash72", Options{}, 72, 24, "/", nil, -1},
		{"slash44", Options{}, 44, 24, "/", nil, -1},
		{"s100", Options{}, 100, 30, "/s", nil, -1},
		{"se72", Options{}, 72, 24, "/se", nil, -1},
		{"se44", Options{}, 44, 24, "/se", []string{}, -1},
		{"scrolled100", Options{}, 100, 30, "/", []string{"up", "up", "up", "up", "up"}, -1},
		{"scrolled72", Options{}, 72, 24, "/", []string{"down", "down", "down", "down", "down", "down", "down", "down", "down"}, -1},
		{"scrolled44", Options{}, 44, 24, "/", []string{"down", "down", "down", "down", "down", "down", "down", "down", "down", "down"}, -1},
		{"twoRows100", Options{}, 100, 30, long, nil, 3},
		{"twoRows72", Options{}, 72, 24, long, nil, 3},
		{"twoRows44", Options{}, 44, 24, long, nil, 3},
		{"ascii", Options{ASCII: true}, 72, 24, "/re", nil, -1},
		{"asciiScrolled", Options{ASCII: true}, 72, 24, "/", []string{"up"}, -1},
		{"nocolor", Options{NoColor: true}, 72, 24, "/", []string{"down"}, -1},
		{"short", Options{}, 60, 10, "/", nil, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(tc.o, tc.w, tc.h)
			m.draft = []rune(tc.draft)
			m.setPos(len(m.draft))
			if tc.at >= 0 {
				m.setPos(tc.at)
			}
			feed(m)
			cpress(m, tc.keys...)
			if !m.compShown() {
				t.Fatal("not shown")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
	// The `#` rooms (slice M3.1c2, C9): the box at the `#`, the unsafe
	// IDs marked, a cut ID, and the sizes of the `/` cases.
	for _, tc := range []struct {
		name  string
		o     Options
		w, h  int
		draft string
		at    int // the cursor's place, when not the end
		rooms bool
		keys  []string
	}{
		{"rooms_100x30", Options{}, 100, 30, "#", -1, false, nil},
		{"rooms_72x24", Options{}, 72, 24, "see #o", -1, false, []string{"down"}},
		{"rooms_44x24", Options{}, 44, 24, "see #", -1, false, nil},
		{"rooms_twoRows100", Options{}, 100, 30, "some words to fill a row, then #d and more text that wraps onto a second input row of it, with a few more words to be sure", 33, false, nil},
		{"rooms_unsafe72", Options{}, 72, 24, "#", -1, true, []string{"down", "down"}},
		{"rooms_ascii", Options{ASCII: true}, 72, 24, "#", -1, true, nil},
		{"rooms_nocolor", Options{NoColor: true}, 72, 24, "#", -1, true, []string{"down"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(tc.o, tc.w, tc.h)
			if tc.rooms {
				goldenRooms(m)
			}
			m.draft = []rune(tc.draft)
			m.setPos(len(m.draft))
			if tc.at >= 0 {
				m.setPos(tc.at)
			}
			feed(m)
			cpress(m, tc.keys...)
			if !m.compShown() {
				t.Fatal("not shown")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
	// The `:` emoji (slice M3.1c3, C4, C12): the box at the `:`, moved left
	// to fit, at the sizes of the other kinds; a long name takes the box's
	// width, cut at its edge only (found by the code review).
	for _, tc := range []struct {
		name  string
		w, h  int
		draft string
		keys  []string
	}{
		{"emoji_100x30", 100, 30, "great :ta", nil},
		{"emoji_72x24", 72, 24, "great :smi", []string{"down"}},
		{"emoji_44x24", 44, 24, "great :ta", nil},
		{"emoji_long_100x30", 100, 30, "x :family_woman_woman_gi", nil},
		{"emoji_long_44x24", 44, 24, "x :face_with_open", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(Options{}, tc.w, tc.h)
			m.draft = []rune(tc.draft)
			m.setPos(len(m.draft))
			m.compSync() // as after a key: the word is typed, not reached
			cpress(m, tc.keys...)
			if !m.compShown() {
				t.Fatal("not shown")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C4 (B5), where Return sends \n: without keyboard enhancements a Ctrl+J
// on the popup is Enter, with return_key lf (Return) and with cr (a
// terminal not yet set, or a typed Ctrl+J, which runs a one-line
// command there anyway): it chooses the row and sends nothing, and a
// name typed in full runs (found by the code and spec reviews).
func TestCompletionReturnLF(t *testing.T) {
	for _, o := range []Options{{ReturnLF: true}, {}} {
		m, s := outShell(o, 100, 30)
		keys(m, typed("/ni")...)
		cpress(m, "ctrl+j")
		if string(m.draft) != "/nick " || len(s.cmds) != 0 || len(s.posts) != 0 {
			t.Errorf("lf %v: draft %q, sent %q %q", o.ReturnLF, string(m.draft), s.cmdTexts(), s.texts())
		}
		m, s = outShell(o, 100, 30)
		keys(m, typed("/read")...)
		cpress(m, "ctrl+j")
		if len(m.draft) != 0 || len(s.cmds) != 0 {
			t.Errorf("lf %v, /read in full: draft %q, commands %q", o.ReturnLF, string(m.draft), s.cmdTexts())
		}
	}
}

// C4 (B5, B7): a chosen name holds the popup closed, so the next Enter
// sends what was chosen: /join chosen, then Enter runs /join here (M4.1a2,
// B6: /read runs at once, so it is chosen only with text after the
// cursor).
func TestCompletionChosenStaysClosed(t *testing.T) {
	m, s := compShell()
	keys(m, typed("/jo")...)
	cpress(m, "enter")
	if string(m.draft) != "/join " || m.compShown() {
		t.Fatalf("draft %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "enter")
	if len(m.draft) != 0 || len(s.cmds) != 0 || !slices.Equal(m.historyHere(), []string{"/join"}) {
		t.Errorf("draft %q, commands %q, history %q", string(m.draft), s.cmdTexts(), m.historyHere())
	}
	// Tab opens it again on the word (B6).
	m, _ = compShell()
	m.draft = []rune("/reax")
	m.setPos(4)
	feed(m)
	cpress(m, "enter", "tab")
	if _, ch := compNames(m); !m.compShown() || ch != "/read all" {
		t.Errorf("Tab after a choice: draft %q, shown %v, ▶ %q", string(m.draft), m.compShown(), ch)
	}
}

// C1 (B13): the popup's hint wins over the lone-\n hint while it is
// shown (found by the code review).
func TestCompletionHintOverLFHint(t *testing.T) {
	m, _ := compShell()
	m.lfHint = true
	keys(m, "/")
	if bar := statusBar(m); !strings.HasSuffix(strings.TrimRight(bar, " "), "↑↓ move · Enter run · Esc close") {
		t.Errorf("bar %q", bar)
	}
}

// N116 (M3.1c1, B5): a line that is a strict start of a local command's
// name, such as /set, completes on Enter and sends nothing; the server's
// command of that name is reached by Esc, then Enter, or with more words.
func TestN116_StartOfLocalNameCompletes(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("/set")...)
	keys(m, "enter")
	if string(m.draft) != "/set return " || len(s.cmds) != 0 {
		t.Errorf("Enter: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
	m, s = inputShell(Options{}, 100, 30)
	keys(m, typed("/set")...)
	keys(m, "esc", "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/set"}) || len(m.draft) != 0 {
		t.Errorf("Esc, Enter: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
}
