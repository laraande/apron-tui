package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

// TestHelpListsWorkingBindings is the help's rule (CLAUDE.md, the M2.2g
// mockup): the shell handles exactly the actions marked works, and the
// help lists exactly their keys, no more and no fewer. A slice that wires
// up an action without marking it, or marks one it did not wire up, fails
// here.
func TestHelpListsWorkingBindings(t *testing.T) {
	listed := map[string][]string{} // key → help names it is listed under
	for _, g := range helpGroups() {
		for _, e := range g.entries {
			for _, b := range e.keys {
				listed[b.key] = append(listed[b.key], e.name)
			}
		}
	}
	// M4.1e4, B16: Enter on a row.
	if !slices.Contains(listed["enter"], "All you can do with it; retry a failed one") {
		t.Errorf("enter is listed as %q", listed["enter"])
	}
	// M4.5b, B3: /notify test, in the help and the `/` list.
	if !slices.Contains(listed["/notify test"], "Send a test notification after 5 s") ||
		!slices.ContainsFunc(compCommands(), func(r compRow) bool { return r.name == "/notify test" && r.atOnce }) {
		t.Errorf("/notify test is listed as %q", listed["/notify test"])
	}
	// M4.2b1, B13: Backspace at the start takes the file off.
	if !slices.Contains(listed["backspace"], "Delete, or take file off") {
		t.Errorf("backspace is listed as %q", listed["backspace"])
	}
	for _, r := range bindings {
		m := NewShell(oneServer(), Options{})
		_, handled := m.do(r.act, "", tea.KeyPressMsg{})
		if handled != r.works {
			t.Errorf("%s: handled %v, marked works %v", r.name, handled, r.works)
		}
		for _, b := range r.keys {
			in := len(listed[b.key]) > 0
			if r.works && !in {
				t.Errorf("%s works, but the help does not list %q", r.name, b.key)
			}
			if !r.works && in && !otherWorkingRowHas(r.act, b.key) {
				t.Errorf("%s does not work yet, but the help lists %q", r.name, b.key)
			}
		}
		for _, c := range r.commands {
			if in := len(listed[c]) > 0; in != (r.works && r.run != nil) {
				t.Errorf("%s: command %s listed %v", r.name, c, in)
			}
		}
		if r.capHelp != "" {
			// A row's capability entry (M3.5a2, B14): listed only for a
			// server that has the capability.
			lists := func(has func(string) bool) bool {
				for _, g := range helpGroupsFor(has) {
					for _, e := range g.entries {
						if e.name == r.capHelp {
							return true
						}
					}
				}
				return false
			}
			if r.cap == "" || lists(func(string) bool { return false }) || lists(func(c string) bool { return c == r.cap }) != r.works {
				t.Errorf("%s: %q not gated by %q", r.name, r.capHelp, r.cap)
			}
		}
	}
}

// otherWorkingRowHas reports whether a working row other than a's binds key.
func otherWorkingRowHas(a action, key string) bool {
	for _, r := range bindings {
		if r.act == a || !r.works {
			continue
		}
		for _, b := range r.keys {
			if b.key == key {
				return true
			}
		}
	}
	return false
}

// On an empty draft Ctrl+U and Ctrl+Y (nothing to put back) neither type
// nor change the mode (M4.1d1). Tab on an empty
// draft has no word to complete (M3.1c1, B6): it does nothing either.
func TestKeysOfLaterSlicesDoNothing(t *testing.T) {
	m := NewShell(oneServer(), Options{})
	if cmd := keys(m, "ctrl+u", "tab", "ctrl+y", "enter", "esc", "j", "G", "m"); cmd != nil {
		t.Errorf("a command: %v", cmd)
	}
	if got := badges(m); got != "WRITE>MESSAGES" || len(m.draft) != 0 {
		t.Errorf("stack %s, draft %q", got, string(m.draft))
	}
}

// The help's keys (the M2.2g mockup, agreed 2026-12-03): ? in selection
// mode or F1 anywhere opens it; Esc, q or ? closes it; F1 in it does
// nothing; / types a filter, Enter keeps it, Esc clears it first and then
// closes the help; Ctrl+C still quits.
func TestHelpKeys(t *testing.T) {
	m := NewShell(oneServer(), Options{})
	feed(m, tea.WindowSizeMsg{Width: 72, Height: 22})
	steps := []struct {
		keys      []string
		stack     string
		filter    string
		filtering bool
	}{
		{[]string{"?"}, "WRITE", "", false}, // types in the input
		{[]string{"backspace", "esc", "?"}, "WRITE>MESSAGES>HELP", "", false},
		{[]string{"?"}, "WRITE>MESSAGES", "", false}, // ? closes it (M4.1a1, B13)
		{[]string{"?", "f1", "i", "x"}, "WRITE>MESSAGES>HELP", "", false},
		{[]string{"q"}, "WRITE>MESSAGES", "", false},
		{[]string{"i", "f1"}, "WRITE>HELP", "", false},
		{[]string{"/"}, "WRITE>HELP", "", true},
		{typed("q?sel"), "WRITE>HELP", "q?sel", true}, // q types in the filter
		{[]string{"backspace", "backspace", "backspace", "backspace"}, "WRITE>HELP", "q", true},
		{[]string{"backspace", "enter"}, "WRITE>HELP", "", false},
		{[]string{"/", "s", "e", "l", "enter"}, "WRITE>HELP", "sel", false},
		{[]string{"esc"}, "WRITE>HELP", "", false}, // the filter first
		{[]string{"/", "x", "esc"}, "WRITE>HELP", "", false},
		{[]string{"esc"}, "WRITE", "", false}, // then the help
	}
	for i, s := range steps {
		keys(m, s.keys...)
		if got := badges(m); got != s.stack {
			t.Errorf("step %d %q: stack %s, want %s", i, s.keys, got, s.stack)
		}
		if string(m.filter) != s.filter || m.filtering != s.filtering {
			t.Errorf("step %d %q: filter %q (typing %v), want %q (%v)", i, s.keys, string(m.filter), m.filtering, s.filter, s.filtering)
		}
	}
	keys(m, "f1", "/")
	if !quits(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C does not quit in the help")
	}
}

// A paste goes into the filter while it is typed, its first line only.
func TestHelpFilterPaste(t *testing.T) {
	m := NewShell(oneServer(), Options{})
	keys(m, "f1")
	feed(m, tea.PasteMsg{Content: "ignored"})
	keys(m, "/")
	feed(m, tea.PasteMsg{Content: "sel\r\nmore" + strings.Repeat("x", 200)})
	if got := string(m.filter); got != "sel" {
		t.Errorf("filter %q", got)
	}
	feed(m, tea.PasteMsg{Content: strings.Repeat("y", 200)})
	if len(m.filter) != maxFilter {
		t.Errorf("filter of %d runes", len(m.filter))
	}
}

// The filter matches part of a name or of a key, in any case.
func TestHelpFilter(t *testing.T) {
	for _, tt := range []struct {
		filter string
		want   []string // the names listed
	}{
		{"", []string{"Go to a room, or read it", "Next room", "Previous room", "Reconnect now", "Redraw the screen", "Quit", "Next unread room", "Room by number",
			"Older message", "Newer, then write (↓)", "Page down", "Page up", "This help", "Preferences", "Server panel", "Send", "New line", "To the messages", "To the messages, input empty", "The text stays",
			"Input history", "Open the list, on a /, #, @ or : word or a path", "Delete, or take file off", "Cursor left", "Cursor right", "Start of the line", "End of the line", "Delete the word before", "Delete the character after", "Row above, in a draft", "Row below, in a draft", "Delete to the end of the line, if text follows", "Delete to the start of the line", "Put back what was deleted", "Undo", "Write in your editor", "Start of the row on screen", "End of the row on screen", "A word left", "A word right", "Move in the list", "Choose; most commands without words run", "Close the list, the text stays", "Next unread room", "Room by number", "Back to the input", "Commands, keeping your draft", "Older message", "Newer, then write (↓)", "Oldest message, or load",
			"Newest message", "Page down", "Page up", "Rooms in the sidebar", "Discard unsent or cancel upload", "Delete your message", "Edit unsent message", "Edit your message", "Start a thread from the message", "React to the message", "This help",
			"Preferences", "Reply to the message", "Copy the text", "View the picture, or the text", "List the links", "Show or close image previews", "All you can do with it; retry a failed one", "Next unread room", "Room by number", "Back to the input", "Commands, keeping your draft", "Row above", "Row below", "First server's heading", "Last room", "Go there, or sign in to it",
			"Back to the messages", "This help", "Preferences", "Mute or unmute this room", "Your status, on a server's heading", "Copy a link", "Edit config.toml, then apply it",
			"Read config.toml again, apply it", "Pause notifications, or resume", "Next or previous server", "This help", "This help, or server's", "Preferences", "Mute or unmute this room", "Your status, on a server's heading", "Send a test notification after 5 s", "Server panel", "Set your name: /nick <name>", "Join a room by its name: /join <name>", "Make a room: /create <title>", "Make a private room: /create-private <title>", "Start a thread in this room: /thread <title>", "Leave this room or thread: /leave", "Rename this room or thread: /rename <title>", "Set or clear this room's topic: /topic [text]", "Add someone to this room: /invite @user", "Remove someone from this room: /remove @user (a server's own /kick may do the same)", "Who is in this room", "Send a file: /upload <path> [caption]", "Reconnect now", "Read a room you have not joined again", "Mouse capture on/off", "Mark read past unloaded messages", "What Return does: cr, or lf where it sends \\n",
			"Sign in to the server at <address>", "Quit"}},
		{"add-server", []string{"Sign in to the server at <address>"}},
		{"return", []string{"What Return does: cr, or lf where it sends \\n"}},
		{"config", []string{"Edit config.toml, then apply it", "Read config.toml again, apply it"}},
		{"message", []string{"Older message", "To the messages", "To the messages, input empty", "Older message", "Oldest message, or load", "Newest message", "Delete your message", "Edit unsent message", "Edit your message", "Start a thread from the message", "React to the message", "Reply to the message", "Back to the messages", "Mark read past unloaded messages"}},
		// /read and /read all (slice M2.4b, B10).
		{"/read", []string{"Mark read past unloaded messages"}},
		// Ctrl+T and /reconnect (slice M2.4d, B10).
		{"/reconnect", []string{"Reconnect now"}},
		// /mouse (slice M2.4g, B4).
		{"/mouse", []string{"Mouse capture on/off"}},
		// /keys, /help and /quit (slice M3.1b2, B15); /nick, /mute, /unmute
		// and /status (slice M3.1b3, B12).
		{"/keys", []string{"This help"}},
		{"/help", []string{"This help, or server's"}},
		{"or server's", []string{"This help, or server's"}},
		{"/quit", []string{"Quit"}},
		{"/mute", []string{"Mute or unmute this room"}},
		{"/unmute", []string{"Mute or unmute this room"}},
		{"/status", []string{"Your status, on a server's heading"}},
		{"/nick", []string{"Set your name: /nick <name>"}},
		// /notify test (slice M4.5b, B3).
		{"/notify", []string{"Send a test notification after 5 s"}},
		// /log (slice M3.10b, B8).
		{"/log", []string{"Server panel"}},
		{"pgup", []string{"Page up"}},
		{"f2", []string{"Preferences"}},
		{"f3", []string{"Server panel"}},
		{"tab", []string{"Open the list, on a /, #, @ or : word or a path", "Move in the list", "Next or previous server"}},
		{"TO THE MESSAGES", []string{"To the messages", "To the messages, input empty", "Back to the messages"}},
		{"ctrl+", []string{"Go to a room, or read it", "Next room", "Previous room", "Reconnect now", "Redraw the screen", "Quit", "This help", "New line", "Input history", "Delete, or take file off", "Start of the line", "End of the line", "Delete the word before", "Delete to the end of the line, if text follows", "Delete to the start of the line", "Put back what was deleted", "Undo", "Write in your editor", "A word left", "A word right", "Move in the list"}},
		{"room", []string{"Go to a room, or read it", "Next room", "Previous room", "Next unread room", "Room by number", "Next unread room", "Room by number", "Rooms in the sidebar",
			"Next unread room", "Room by number", "Last room", "Mute or unmute this room", "Mute or unmute this room", "Join a room by its name: /join <name>", "Make a room: /create <title>", "Make a private room: /create-private <title>", "Start a thread in this room: /thread <title>", "Leave this room or thread: /leave", "Rename this room or thread: /rename <title>", "Set or clear this room's topic: /topic [text]", "Add someone to this room: /invite @user", "Remove someone from this room: /remove @user (a server's own /kick may do the same)", "Who is in this room", "Read a room you have not joined again"}},
		{"status", []string{"Your status, on a server's heading", "Your status, on a server's heading"}},
		{"?", []string{"This help", "This help"}},
		{"1-9", []string{"Room by number", "Room by number", "Room by number"}},  // as drawn (the M2.2c code review)
		{"left", []string{"Cursor left", "A word left", "Rooms in the sidebar"}}, // ← by its name (M2.2d4)
		{"alt+1-9", []string{"Room by number"}},
		{"fold", []string{"All you can do with it; retry a failed one"}},   // by a word it does not show (M4.1e2)
		{"unfold", []string{"All you can do with it; retry a failed one"}}, // the same
		{"gap", []string{"All you can do with it; retry a failed one"}},    // the same (M4.1e4)
		{"zzz", nil},
	} {
		m := NewShell(oneServer(), Options{})
		m.filter = []rune(tt.filter)
		var got []string
		f := strings.ToLower(tt.filter)
		for _, g := range helpGroups() {
			for _, e := range g.entries {
				if helpMatches(e, f, false) {
					got = append(got, e.name)
				}
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q: %q, want %q", tt.filter, got, tt.want)
		}
	}
}

func TestHelpKeyName(t *testing.T) {
	for _, tt := range []struct {
		key, uni, ascii string
	}{
		{"ctrl+c", "Ctrl+C", "Ctrl+C"},
		{"up", "↑", "Up"},
		{"shift+up", "Shift+↑", "Shift+Up"},
		{"alt+enter", "Alt+Enter", "Alt+Enter"},
		{"f1", "F1", "F1"},
		{"pgdown", "PgDn", "PgDn"},
		{"esc", "Esc", "Esc"},
		{"?", "?", "?"},
		{"G", "G", "G"},
		{"alt+1", "Alt+1", "Alt+1"},
	} {
		if got := helpKeyName(tt.key, false); got != tt.uni {
			t.Errorf("%s: %q", tt.key, got)
		}
		if got := helpKeyName(tt.key, true); got != tt.ascii {
			t.Errorf("%s ascii: %q", tt.key, got)
		}
	}
}

// TestHelpGolden pins the help (UX-4, the M2.2g mockup's options): a box
// over the screen, the whole screen under 60 columns, the filter typed and
// kept (longer than the line: its end shows), no match, a list that
// scrolls, NO_COLOR and ASCII.
func TestHelpGolden(t *testing.T) {
	servers, ev := twoServers()
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"box100", Options{}, 100, 26, []string{"esc", "?"}},
		{"box72", Options{}, 72, 22, []string{"f1"}},
		{"full59", Options{}, 59, 22, []string{"f1"}},
		{"phone", Options{}, 44, 22, []string{"f1"}},
		{"nocolor", Options{NoColor: true}, 72, 22, []string{"f1"}},
		{"ascii", Options{ASCII: true}, 72, 22, []string{"f1"}},
		{"filtering", Options{}, 72, 22, []string{"f1", "/", "t", "o", " ", "t", "h", "e"}},
		{"filtered", Options{}, 72, 22, []string{"f1", "/", "t", "o", " ", "t", "h", "e", "enter"}},
		{"nomatch", Options{}, 72, 22, []string{"f1", "/", "z", "z"}},
		// M4.1e1, C9: c in the sidebar's group (L went, M4.1e3), and
		// /refresh.
		{"copylink", Options{}, 72, 22, []string{"f1", "/", "c", "o", "p", "y", " ", "a", " ", "l", "i", "n", "k", "enter"}},
		{"refresh", Options{}, 72, 22, []string{"f1", "/", "r", "e", "f", "r", "e", "s", "h", "enter"}},
		// Slice M2.3f: /add-server is listed, as it works.
		{"addserver", Options{}, 72, 22, []string{"f1", "/", "a", "d", "d", "-", "s", "enter"}},
		{"filteringlong", Options{}, 30, 8, []string{"f1", "/", "t", "o", " ", "t", "h", "e", " ", "m", "e", "s", "s", "a", "g", "e", "s", ",", " ", "i", "n", "p", "u", "t"}},
		{"filteredlong", Options{}, 30, 8, []string{"f1", "/", "t", "o", " ", "t", "h", "e", " ", "m", "e", "s", "s", "a", "g", "e", "s", ",", " ", "i", "n", "p", "u", "t", "enter"}},
		{"scroll", Options{}, 72, 14, []string{"f1"}},
		{"scrolled", Options{}, 72, 14, []string{"f1", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j"}},
		// M4.1d2, B15: the two-key row, whole on a phone.
		{"editor", Options{}, 44, 22, []string{"f1", "/", "e", "d", "i", "t", "o", "r", "enter"}},
		{"min30x8", Options{}, 30, 8, []string{"f1"}},
		{"min60x8", Options{}, 60, 8, []string{"f1"}},
		// fix/help-text-server: /help is an entry of its own in Commands,
		// under /keys, in the box and on the phone, its text whole at both.
		{"commands", Options{}, 72, 28, []string{"f1", "/", "h", "e", "l", "p", "enter"}},
		{"commandsphone", Options{}, 44, 23, []string{"f1", "/", "h", "e", "l", "p", "enter"}},
		// The version, last in the list: whole in the box, wrapped on the
		// phone, and found by the filter.
		{"version", Options{Version: longVersion}, 72, 22, []string{"f1", "/", "v", "e", "r", "s", "i", "o", "n", "enter"}},
		{"versionphone", Options{Version: longVersion}, 44, 22, []string{"f1", "/", "v", "e", "r", "s", "i", "o", "n", "enter"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			keys(m, tc.keys...)
			if m.top() != modeHelp {
				t.Fatalf("the help is not open: %s", badges(m))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// longVersion is the longest text a build in a checkout has.
const longVersion = "dev (c77494fdc4be, 2026-12-28, modified)"

// The help's last group is the version: found by its label and the heading
// in either case, but not by its text, whose digits and letters would match
// a search for a key; left out when it is not known, and whole at any width
// the shell draws.
func TestHelpVersion(t *testing.T) {
	rows := func(o Options, h int, filter string, w int) string {
		m := shellWith(o, 72, h, nil)
		m.filter = []rune(filter)
		var out []string
		for _, l := range m.helpRows(w) {
			out = append(out, strings.TrimRight(linePlain(l), " "))
		}
		return strings.Join(out, "\n")
	}
	o := Options{Version: longVersion}
	for _, tt := range []struct {
		name   string
		o      Options
		h      int
		filter string
		w      int
		want   string
	}{
		{"by the label", o, 22, "VERS", 56, "About\n  Version  " + longVersion},
		{"not by the text", o, 22, "c7", 56, "  no key matches c7"},
		{"by the heading", o, 22, "about", 56, "About\n  Version  " + longVersion},
		{"wrapped", o, 22, "about", 30, "About\n  Version  dev (c77494fdc4be,\n           2026-12-28,\n           modified)"},
		{"no room for a heading", o, 5, "about", 56, "  Version  " + longVersion},
		{"controls stripped", Options{Version: "v1\x1b[31m\u202e2"}, 22, "about", 56, "About\n  Version  v12"},
		{"not known", Options{}, 22, "about", 56, "  no key matches about"},
	} {
		if got := rows(tt.o, tt.h, tt.filter, tt.w); got != tt.want {
			t.Errorf("%s:\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
	if got := rows(o, 22, "", 56); !strings.HasSuffix(got, "\n\nAbout\n  Version  "+longVersion) {
		t.Errorf("the version is not last:\n%s", got)
	}
	if got := rows(o, 22, "zzz", 56); got != "  no key matches zzz" {
		t.Errorf("no match: %q", got)
	}
}

// The box covers the screen's middle; what is left and right of it stays,
// wide characters included, and every row keeps the screen's width.
func TestHelpBoxOverWideText(t *testing.T) {
	servers, ev := twoServers()
	ev = append(ev, serverMsg{1, nil})
	for w := narrowWidth; w <= 130; w++ {
		m := shellWith(Options{}, w, 20, []Server{servers[0], {Address: "wss://中文聊天室中文聊天室中文.example/"}}, ev...)
		keys(m, "f1")
		checkGrid(t, m, w, 20)
	}
}

// line.take and line.drop split a line by cells, never inside a cluster.
func TestLineTakeDrop(t *testing.T) {
	l := line{glyph("ab", stPlain), glyph("中文", stBold), glyph("cd", stFaint)}
	for n := 0; n <= 8; n++ {
		tk, dr := l.take(n), l.drop(n)
		if tk.width() != n || dr.width() != 8-n {
			t.Errorf("%d: take %d cells %q, drop %d cells %q", n, tk.width(), linePlain(tk), dr.width(), linePlain(dr))
		}
		if strings.Contains(linePlain(tk), "…") {
			t.Errorf("%d: take cut with …: %q", n, linePlain(tk))
		}
	}
	if got := linePlain(l.take(3)); got != "ab " {
		t.Errorf("take(3) = %q", got)
	}
	if got := linePlain(l.drop(3)); got != " 文cd" {
		t.Errorf("drop(3) = %q", got)
	}
}

func linePlain(l line) string { return ansi.Strip(l.styled(true, true)) }

// Review fixes (#55): each case failed before its fix.

// At 60×8 the box had no room for a single key; the help then takes the
// whole screen, as under 60 columns.
func TestHelpSmallHeightShowsKeys(t *testing.T) {
	servers, ev := twoServers()
	for _, w := range []int{60, 64, 100} {
		for h := minHeight; h <= 10; h++ {
			m := shellWith(Options{}, w, h, servers, ev...)
			keys(m, "f1")
			if !strings.Contains(ansi.Strip(m.View().Content), "Ctrl+K") {
				t.Errorf("%d×%d: no key listed:\n%s", w, h, ansi.Strip(m.View().Content))
			}
			checkGrid(t, m, w, h)
		}
	}
}

// Up scrolls back at once after the screen grows.
func TestHelpScrollAfterResize(t *testing.T) {
	m := shellWith(Options{}, 72, 14, nil)
	m.welcome = false
	keys(m, "f1")
	keys(m, slices.Repeat([]string{"j"}, 200)...) // to the end
	feed(m, tea.WindowSizeMsg{Width: 72, Height: 20})
	mx := m.helpMaxScroll()
	keys(m, "k")
	if m.helpScroll != max(mx-1, 0) {
		t.Errorf("scroll %d after k, want %d", m.helpScroll, max(mx-1, 0))
	}
}

// With a filter kept, the status bar says what Esc does: it clears it.
func TestHelpHintWithKeptFilter(t *testing.T) {
	m := shellWith(Options{}, 72, 22, oneServer())
	keys(m, "f1", "/", "s", "enter")
	last := ansi.Strip(strings.Split(m.View().Content, "\n")[21])
	if !strings.Contains(last, "Esc clear") || !strings.Contains(last, "q close") {
		t.Errorf("status bar: %q", last)
	}
}

// While a filter is typed, a key without text changes nothing, and Up and
// Down scroll the filtered list.
func TestHelpArrowsWhileFiltering(t *testing.T) {
	m := shellWith(Options{}, 72, 12, oneServer())
	keys(m, "f1", "/", "e")
	keys(m, "down", "down")
	if m.helpScroll != 2 || string(m.filter) != "e" {
		t.Errorf("scroll %d, filter %q", m.helpScroll, string(m.filter))
	}
	keys(m, "up")
	if m.helpScroll != 1 {
		t.Errorf("scroll %d after up", m.helpScroll)
	}
	feed(m, tea.KeyPressMsg{Code: tea.KeyF5})
	if m.helpScroll != 1 || string(m.filter) != "e" {
		t.Errorf("F5: scroll %d, filter %q", m.helpScroll, string(m.filter))
	}
}

// "up" finds ↑ with Unicode glyphs too.
func TestHelpFilterArrowByName(t *testing.T) {
	e := helpEntry{keys: []binding{always("up", emptyInput)}, name: "x"}
	for _, ascii := range []bool{false, true} {
		if !helpMatches(e, "up", ascii) {
			t.Errorf("ascii %v: up does not match ↑", ascii)
		}
	}
}

// In the middle of a scroll the title marks rows above and below.
func TestHelpScrollMarksBoth(t *testing.T) {
	m := shellWith(Options{}, 72, 14, oneServer())
	keys(m, "f1", "j", "j")
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "↑↓ more") {
		t.Errorf("no both-ways mark:\n%s", s)
	}
}

// On a narrow screen the close keys win over the scroll keys.
func TestHelpFooterKeepsCloseKeys(t *testing.T) {
	m := shellWith(Options{}, 30, 8, oneServer())
	keys(m, "f1")
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "Esc or q close") || strings.Contains(s, "j/k") {
		t.Errorf("footer:\n%s", s)
	}
}

// Selection mode's status bar names ? so the help can be found; the input's
// does not (? types there), and Esc then ? is the way in.
func TestHelpHintInSelection(t *testing.T) {
	m := shellWith(Options{}, 72, 22, oneServer())
	status := func() string { return ansi.Strip(strings.Split(m.View().Content, "\n")[21]) }
	if s := status(); strings.Contains(s, "? help") {
		t.Errorf("input status bar: %q", s)
	}
	keys(m, "esc")
	if s := status(); !strings.Contains(s, "? help") {
		t.Errorf("selection status bar: %q", s)
	}
}

// The note under "Anywhere" (fix-help-keys-anywhere-screens): the keys
// listed there that a menu, the switcher, the input history or another
// overlay ignores need Esc first. Wrapped to the width, whole at the
// widths the help is drawn at (30 columns up: 26 inside its frame); shown
// with an empty filter and while an Anywhere entry matches (Page up is
// one).
func TestHelpAnywhereNote(t *testing.T) {
	const note = "In a menu, the switcher, the input history or another overlay, Esc first for F1–F3, Ctrl+/, Ctrl+N/P, Alt+A, Alt+1–9, Alt+↑/↓, PgUp/PgDn and Shift+↑/↓; in the view also Ctrl+O and Ctrl+K."
	const asciiNote = "In a menu, the switcher, the input history or another overlay, Esc first for F1-F3, Ctrl+/, Ctrl+N/P, Alt+A, Alt+1-9, Alt+Up/Down, PgUp/PgDn and Shift+Up/Down; in the view also Ctrl+O and Ctrl+K."
	noteOf := func(rows []line) string {
		var words []string
		in := false
		for _, r := range rows {
			s := strings.TrimSpace(linePlain(r))
			if strings.HasPrefix(s, "In a menu,") {
				in = true
			}
			if in {
				if s == "" {
					break
				}
				words = append(words, s)
			}
		}
		return strings.Join(words, " ")
	}
	servers, ev := twoServers()
	for _, tc := range []struct {
		o    Options
		w    int
		want string
	}{{Options{}, 72, note}, {Options{}, 40, note}, {Options{}, 26, note}, {Options{ASCII: true}, 72, asciiNote}} {
		m := shellWith(tc.o, 100, 30, servers, ev...)
		keys(m, "f1")
		rows := m.helpRows(tc.w)
		if got := noteOf(rows); got != tc.want {
			t.Errorf("width %d ascii %v: note %q, want %q", tc.w, tc.o.ASCII, got, tc.want)
		}
		for _, r := range rows {
			if r.width() > tc.w {
				t.Errorf("width %d: row %q too wide", tc.w, linePlain(r))
			}
		}
		// It follows the Anywhere group, before the next heading.
		var plain []string
		for _, r := range rows {
			plain = append(plain, strings.TrimSpace(linePlain(r)))
		}
		at, next := slices.IndexFunc(plain, func(s string) bool { return strings.HasPrefix(s, "In a menu,") }), slices.Index(plain, "Writing")
		if at < 0 || next < at || !strings.HasPrefix(plain[0], "Anywhere") {
			t.Errorf("width %d: note at %d, Writing at %d, first %q", tc.w, at, next, plain[0])
		}
	}
	for _, f := range []struct {
		typed string
		shown bool
	}{{"redraw", true}, {"page up", true}, {"send", false}} {
		m := shellWith(Options{}, 100, 30, servers, ev...)
		keys(m, "f1", "/")
		keys(m, typed(f.typed)...)
		if got := noteOf(m.helpRows(72)) != ""; got != f.shown {
			t.Errorf("filter %q: note shown %v, want %v", f.typed, got, f.shown)
		}
	}
}

// B18 (M4.1a1): the entry that names Down's way back to the input is
// shown whole at 100 columns, in both groups that list it.
func TestHelpNewerShownWhole(t *testing.T) {
	for want, o := range map[string]Options{"Newer, then write (↓) ": {}, "Newer, then write (Down) ": {ASCII: true}} {
		m, _ := outShell(o, 100, 72)
		keys(m, "f1")
		if s := plainScreen(m); strings.Count(s, want) != 2 {
			t.Errorf("%q not shown twice:\n%s", want, s)
		}
	}
}

// The /help row says what /help does on either kind of server: a server
// that lists command and has a session answers a bare /help itself
// (localRow), so "This help" alone is wrong there. ?, F1 and /keys always
// open the overlay, and keep "This help". Both the `/` popup and the
// help overlay's Commands group show it.
func TestHelpRowSaysServerMayAnswer(t *testing.T) {
	const (
		helpWant = "This help, or server's"
		keysWant = "This help"
	)
	pop := map[string]string{}
	for _, r := range compCommands() {
		pop[r.name] = r.desc
	}
	for name, want := range map[string]string{"/help": helpWant, "/keys": keysWant} {
		if got, ok := pop[name]; !ok || got != want {
			t.Errorf("popup row %s: %q (listed %v); want %q", name, got, ok, want)
		}
	}
	shown := map[string][]string{} // a key or command: the texts it is listed with
	for _, g := range helpGroups() {
		for _, e := range g.entries {
			for _, b := range e.keys {
				shown[b.key] = append(shown[b.key], g.title+": "+e.name)
			}
		}
	}
	for key, want := range map[string]string{"/help": "Commands: " + helpWant, "/keys": "Commands: " + keysWant, "?": "Messages (Esc): " + keysWant, "f1": anywhereTitle + ": " + keysWant} {
		if !slices.Contains(shown[key], want) {
			t.Errorf("help overlay %s: %q; want %q among them", key, shown[key], want)
		}
	}
	if slices.Contains(shown["/help"], "Commands: "+keysWant) {
		t.Errorf("help overlay /help still listed as %q", keysWant)
	}
}

// Each commandHelp key is one of its row's commands: a misspelled or
// renamed key would drop its text without a word (fix/help-text-server).
func TestCommandHelpKeysAreCommands(t *testing.T) {
	for _, r := range bindings {
		for c := range r.commandHelp {
			if !slices.Contains(r.commands, c) {
				t.Errorf("row %q: commandHelp key %q is not among its commands %q", r.name, c, r.commands)
			}
		}
	}
}
