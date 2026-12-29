package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// key is a key press as the decoder reports it, by tea.Key.String's name.
func key(name string) tea.KeyPressMsg {
	switch name {
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "alt+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModAlt}
	case "alt+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModAlt}
	}
	if c, ok := strings.CutPrefix(name, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	if c, ok := strings.CutPrefix(name, "alt+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModAlt}
	}
	r := []rune(name)[0]
	return tea.KeyPressMsg{Code: r, Text: name}
}

func TestKeyHelper(t *testing.T) {
	for _, n := range []string{"esc", "up", "down", "pgup", "pgdown", "enter", "backspace", "space", "ctrl+k", "ctrl+c", "alt+1", "alt+up", "alt+down", "i", "G", "?", "left", "right", "h", "l"} {
		if got := key(n).String(); got != n {
			t.Errorf("key(%q).String() = %q", n, got)
		}
	}
}

// feed passes msgs to m in order. A session's event goes after the
// RoomList or RoomMarks its session sends before it, if any
// (client.RoomRules, roomlist_test.go); after a RoomList or RoomMarks fed,
// the rooms m shows are the rules' rooms; a roomEdit becomes a RoomList
// alone, and a threadMark a RoomMarks alone, if it changed a row.
func feed(m *Shell, msgs ...tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	for _, msg := range msgs {
		if x, ok := msg.(threadMark); ok {
			ev, ok := x.marks(m)
			if !ok {
				continue
			}
			msg = serverMsg{x.i, ev}
		}
		switch x := msg.(type) {
		case roomEdit:
			rl := x.list(m)
			if old := m.servers[x.i].roomList(); old.Listed == rl.Listed && slices.Equal(old.Rooms, rl.Rooms) {
				continue
			}
			rulesOf(m, x.i).Seed(rl)
			msg = serverMsg{x.i, rl}
		case serverMsg:
			switch ev := x.ev.(type) {
			case client.RoomList:
				rulesOf(m, x.i).Seed(ev)
			case client.RoomMarks:
				rr := rulesOf(m, x.i)
				_, cmd = m.Update(msg)
				rr.Seed(m.servers[x.i].roomList())
				continue
			default:
				if before, ok := rulesOf(m, x.i).Apply(ev); ok {
					m.Update(serverMsg{x.i, before})
				}
			}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func keys(m *Shell, names ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, n := range names {
		_, cmd = m.Update(key(n))
	}
	return cmd
}

func typed(s string) []string {
	var out []string
	for _, r := range s {
		out = append(out, string(r))
	}
	return out
}

func badges(m *Shell) string {
	var b []string
	for _, md := range m.stack {
		b = append(b, md.badge())
	}
	return strings.Join(b, ">")
}

func oneServer() []Server { return []Server{{Address: "wss://chat.example/"}} }

// TestEscRule pins the mode stack and the one rule for Esc
// (docs/DESIGN.md §8.2, UX-4), as far as slices M2.2b, M2.2g and M2.2c
// have modes.
func TestEscRule(t *testing.T) {
	m := NewShell(oneServer(), Options{})
	feed(m, tea.WindowSizeMsg{Width: 80, Height: 20})
	steps := []struct {
		keys  []string
		stack string
		draft string
	}{
		{typed("hi"), "WRITE", "hi"},
		{[]string{"up"}, "WRITE", "hi"},           // not empty: input history is M2.3
		{[]string{"esc"}, "WRITE>MESSAGES", "hi"}, // rule 3; the draft stays
		{[]string{"j", "k"}, "WRITE>MESSAGES", "hi"},
		{[]string{"?"}, "WRITE>MESSAGES>HELP", "hi"},
		{[]string{"esc"}, "WRITE>MESSAGES", "hi"}, // rule 1: the help closes
		{[]string{"esc"}, "WRITE", "hi"},          // rule 4
		{[]string{"esc", "i"}, "WRITE", "hi"},
		{[]string{"backspace", "backspace"}, "WRITE", ""},
		{[]string{"backspace"}, "WRITE", ""},
		{[]string{"up"}, "WRITE>MESSAGES", ""}, // decision 1
		{[]string{"esc"}, "WRITE", ""},
		{[]string{"esc", "esc", "esc"}, "WRITE>MESSAGES", ""},
		{[]string{"i", "space", "j"}, "WRITE", " j"}, // plain keys type in the input
		{[]string{"ctrl+h"}, "WRITE", " "},
		{[]string{"ctrl+k"}, "WRITE>SWITCH", " "},
		{typed("op"), "WRITE>SWITCH", " "}, // typed into the query
		{[]string{"esc"}, "WRITE", " "},    // rule 1, at once with text typed
		{[]string{"esc", "ctrl+k"}, "WRITE>MESSAGES>SWITCH", " "},
		{[]string{"ctrl+k"}, "WRITE>MESSAGES", " "},          // Ctrl+K closes it (V-UX-14)
		{[]string{"i", "f1", "ctrl+k", "esc"}, "WRITE", " "}, // the switcher took the help's place
	}
	for i, s := range steps {
		keys(m, s.keys...)
		if got := badges(m); got != s.stack {
			t.Errorf("step %d %q: stack %s, want %s", i, s.keys, got, s.stack)
		}
		if string(m.draft) != s.draft {
			t.Errorf("step %d %q: draft %q, want %q", i, s.keys, string(m.draft), s.draft)
		}
	}
	// Rule 1 closes the view overlay too (slice M2.4f2, B8), then rule 4.
	v := paneShell(Options{}, 80, 20, sampleRecs()...)
	for _, s := range []struct{ key, stack string }{
		{"esc", "WRITE>MESSAGES"}, {"v", "WRITE>MESSAGES>VIEW"}, {"esc", "WRITE>MESSAGES"}, {"esc", "WRITE"},
	} {
		keys(v, s.key)
		if got := badges(v); got != s.stack {
			t.Errorf("view %q: stack %s, want %s", s.key, got, s.stack)
		}
	}
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// Ctrl+C quits in every mode (§8.2); the welcome screen too.
func TestQuit(t *testing.T) {
	for _, pre := range [][]string{nil, {"esc"}, typed("text")} {
		m := NewShell(oneServer(), Options{})
		keys(m, pre...)
		if !quits(keys(m, "ctrl+c")) {
			t.Errorf("after %q: Ctrl+C did not quit", pre)
		}
	}
	w := NewShell(nil, Options{})
	if !quits(keys(w, "ctrl+c")) {
		t.Error("welcome: Ctrl+C did not quit")
	}
	if quits(keys(NewShell(oneServer(), Options{}), "q")) {
		t.Error("q quit")
	}
}

// The welcome screen's field: typing, Backspace, a paste (first line), and
// Esc, which does nothing (agreed on the M2.2b mockup).
func TestWelcomeKeys(t *testing.T) {
	m := NewShell(nil, Options{})
	if !m.welcome {
		t.Fatal("no servers: no welcome screen")
	}
	keys(m, typed("chat.examplx")...)
	keys(m, "backspace", "e", "esc")
	if string(m.addr) != "chat.example" || badges(m) != "WRITE" {
		t.Errorf("addr %q, stack %s", string(m.addr), badges(m))
	}
	m.welcomeSays = []string{"connection refused"}
	keys(m, "s")
	if m.welcomeSays != nil {
		t.Error("an edit did not clear the reason")
	}
	m.addr = nil
	feed(m, tea.PasteMsg{Content: "  wss://a.example/ws \r\nsecond line"})
	if string(m.addr) != "wss://a.example/ws" {
		t.Errorf("paste: %q", string(m.addr))
	}
	m.welcomeSays = []string{"connection refused"}
	feed(m, tea.PasteMsg{Content: "x"})
	if m.welcomeSays != nil {
		t.Error("a paste did not clear the reason")
	}
}

// A pasted clipboard far longer than an address is cut to maxAddress, and
// the screen draws at once (it was O(n²) in the pasted length).
func TestWelcomePasteCapped(t *testing.T) {
	m := shellWith(Options{}, 80, 24, nil)
	feed(m, tea.PasteMsg{Content: strings.Repeat("a", 200<<10)})
	keys(m, "c") // the field is full: no more typing
	keys(m, "backspace", "b")
	if len(m.addr) > maxAddress {
		t.Errorf("address is %d runes, want at most %d", len(m.addr), maxAddress)
	}
	checkGrid(t, m, 80, 24)
	if !strings.Contains(m.View().Content, "ab") {
		t.Error("the field does not show the end of the address")
	}
}

// The input shows the end of the draft, where the cursor is, whatever its
// length (sanitize.Line would cut a long draft at 512 cells, showing the
// start), and never half a grapheme cluster.
func TestInputShowsTheEnd(t *testing.T) {
	servers, ev := twoServers()
	m := shellWith(Options{}, 100, 12, servers, ev...)
	m.draft = []rune(strings.Repeat("a", 600) + "xyz")
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	if in := strings.TrimRight(rows[len(rows)-2], " "); !strings.HasSuffix(in, "axyz") {
		t.Errorf("input row %q does not end in the draft's end", in)
	}
	family := "\U0001F468\u200D\U0001F469\u200D\U0001F467"
	for n := 90; n < 100; n++ {
		m.draft = []rune(strings.Repeat("a", n) + family + "b")
		checkGrid(t, m, 100, 12)
	}
}

func TestServerEvents(t *testing.T) {
	m := NewShell([]Server{{Address: "wss://a.example/", Session: &client.Session{}}, {Address: "wss://b.example/"}}, Options{})
	feed(m,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat"}}},
		serverMsg{7, client.StateChanged{State: client.Live}}, // no such server
	)
	if s := m.servers[0]; s.state != client.Live || s.title != "Example Chat" || s.signedOut {
		t.Errorf("server 0: %+v", s)
	}
	if !m.servers[1].signedOut {
		t.Error("server 1 without a session is not signed out")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if !m.servers[0].signedOut {
		t.Error("SignedOut did not show as signed out")
	}
}

// screen is the view as plain text, with its cursor.
func screen(m *Shell) string {
	v := m.View()
	s := v.Content
	if v.Cursor != nil {
		s += fmt.Sprintf("\n-- cursor %d,%d", v.Cursor.X, v.Cursor.Y)
	} else {
		s += "\n-- no cursor"
	}
	return s + "\n"
}

// checkGrid fails unless every row of the view is exactly w cells wide and
// there are exactly h rows (one row for "terminal too small").
func checkGrid(t *testing.T, m *Shell, w, h int) {
	t.Helper()
	rows := strings.Split(m.View().Content, "\n")
	if w >= minWidth && h >= minHeight && len(rows) != h {
		t.Errorf("%d×%d: %d rows", w, h, len(rows))
	}
	for i, r := range rows {
		if got := ansi.StringWidth(r); got != w {
			t.Errorf("%d×%d: row %d is %d cells: %q", w, h, i, got, ansi.Strip(r))
		}
	}
}

func shellWith(o Options, w, h int, servers []Server, ev ...tea.Msg) *Shell {
	m := NewShell(servers, o)
	// The sessions here are zero values, whose queue takes nothing: the
	// switcher's ask of a room's threads (slice M3.7a3) is taken instead.
	m.askThreads = func(int, string) bool { return true }
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	feed(m, ev...)
	return m
}

func twoServers() ([]Server, []tea.Msg) {
	s := []Server{{Address: "wss://chat.example/", Session: &client.Session{}}, {Address: "wss://home.example:8443/ws"}}
	ev := []tea.Msg{
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat"}}},
	}
	return s, ev
}

// TestShellGolden pins the four layouts of docs/DESIGN.md §8.1 (UX-7) and
// the input and selection modes (UX-4), with color, without, and in ASCII.
func TestShellGolden(t *testing.T) {
	servers, ev := twoServers()
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"full", Options{}, 100, 12, typed("on my way")},
		{"narrow", Options{}, 72, 12, nil},
		{"narrow60", Options{}, 60, 10, nil},
		{"none59", Options{}, 59, 10, nil},
		{"phone", Options{}, 44, 12, typed("hi")},
		{"select", Options{}, 72, 10, []string{"esc"}},
		{"nocolor", Options{NoColor: true}, 72, 10, []string{"up"}},
		{"ascii", Options{ASCII: true}, 72, 10, typed("hi")},
		{"min30x8", Options{}, 30, 8, nil},
		{"small29", Options{}, 29, 8, nil},
		{"small30x7", Options{}, 30, 7, nil},
		{"tiny", Options{}, 12, 3, nil},
		// The compact layout of 4 to 7 rows (fix-short-screen-compact-layout).
		// "room": a room with messages in view (mouseShell), "reply": the
		// reply bar over it.
		{"compact57x6", Options{}, 57, 6, []string{"room"}},
		{"compact44x4", Options{}, 44, 4, []string{"room"}},
		{"compact30x4", Options{}, 30, 4, []string{"room"}},
		{"compact72x5", Options{}, 72, 5, []string{"room"}},
		{"compact57x4reply", Options{}, 57, 4, []string{"room", "esc", "up", "r"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			ks := tc.keys
			if len(ks) > 0 && ks[0] == "room" {
				m, ks = mouseShell(tc.o, tc.w, tc.h), ks[1:]
			}
			keys(m, ks...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The status bar drops from the right: the hint first, then the items;
// the badge always stays (§8.1).
func TestStatusDrops(t *testing.T) {
	servers, ev := twoServers()
	m := shellWith(Options{}, 100, 10, servers, ev...)
	want := map[int][]string{
		100: {"WRITE", "live", "Example Chat", "Esc messages"},
		50:  {"WRITE", "live", "Example Chat", "Esc messages"}, // M4.1a1, B16
		20:  {"WRITE", "live"},
	}
	for w, parts := range want {
		got := ansi.Strip(m.status(w).styled(false, true))
		if ansi.StringWidth(got) != w {
			t.Errorf("width %d: %d cells", w, ansi.StringWidth(got))
		}
		for _, p := range parts {
			if !strings.Contains(got, p) {
				t.Errorf("width %d: %q lacks %q", w, got, p)
			}
		}
		if w == 20 && strings.Contains(got, "Esc messages") || w < 100 && strings.Contains(got, "Ctrl+O") {
			t.Errorf("width %d: hint kept: %q", w, got)
		}
		if w == 20 && strings.Contains(got, "Example") {
			t.Errorf("width 20: title kept: %q", got)
		}
	}
	// M4.1a2, B19: with rooms and an empty input the hint names
	// `/ commands`, and a bar too narrow drops the mouse's hint, then it.
	m, _ = outShell(Options{}, 100, 30)
	for _, w := range []int{100, 72, 60} {
		got := ansi.Strip(m.status(w).styled(false, true))
		if !strings.Contains(got, "Esc messages · Ctrl+O rooms") || strings.Contains(got, "/ commands") != (w > 60) || strings.Contains(got, "Ctrl+Y") != (w == 100) {
			t.Errorf("width %d: %q", w, got)
		}
	}
}

func TestWelcomeGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		keys []string
	}{
		{"empty", 72, 18, nil},
		{"typed", 72, 18, typed("chat.example")},
		{"invalid", 72, 18, typed("https://chat.example")},
		{"phone", 44, 22, typed("chat.example:9000")},
		{"short", 72, 9, typed("chat.example")}, // the field is below the screen: no cursor
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(Options{}, tc.w, tc.h, nil)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// Server text is drawn through sanitize: a title with escape sequences and
// bidi overrides cannot reach the terminal (§9.1); nor can typed text.
func TestShellSanitizes(t *testing.T) {
	servers, _ := twoServers()
	m := shellWith(Options{}, 100, 10, servers,
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Evil\x1b]0;pwned\x07\u202eChat\x1b[2J"}}})
	keys(m, typed("a\u202eb")...)
	m.draft = append(m.draft, '\x1b', '[', '2', 'J')
	v := ansi.Strip(m.View().Content)
	for _, bad := range []string{"\x1b", "\u202e", "pwned", "\x07"} {
		if strings.Contains(v, bad) {
			t.Errorf("view holds %q", bad)
		}
	}
	if !strings.Contains(v, "EvilChat") {
		t.Errorf("title not shown: %q", v)
	}
}

func TestASCIILocale(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"LANG": "en_US.UTF-8"}, false},
		{map[string]string{"LANG": "de_DE.utf8"}, false},
		{map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, true},
		{map[string]string{"LC_CTYPE": "en_US.UTF-8", "LANG": "C"}, false},
		{map[string]string{"LANG": "POSIX"}, true},
		{map[string]string{}, true},
	} {
		if got := ASCIILocale(func(k string) string { return tc.env[k] }); got != tc.want {
			t.Errorf("%v: %v, want %v", tc.env, got, tc.want)
		}
	}
}

// The view sets the fixed window title and the alternate screen (§8.1).
func TestViewFrame(t *testing.T) {
	m := shellWith(Options{}, 80, 20, oneServer())
	v := m.View()
	if !v.AltScreen || v.WindowTitle != "apron-tui" {
		t.Errorf("AltScreen %v, title %q", v.AltScreen, v.WindowTitle)
	}
	keys(m, "esc")
	if m.View().Cursor != nil {
		t.Error("selection mode shows the input's cursor")
	}
}

// N79 in the shell: a server with a problem shows "not connected" and the
// reason; a session before its first state shows "connecting" (the design's
// word, not "idle"); a title of only controls names the server by its host,
// once.
func TestServerStates(t *testing.T) {
	m := shellWith(Options{}, 100, 12, []Server{
		{Address: "ws://192.0.2.5/", Problem: "insecure connection (ws:// to another machine); use wss://"},
		{Address: "wss://b.example/", Session: &client.Session{}},
	}, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "\x1b\x07\u202e"}}})
	got := ansi.Strip(m.View().Content)
	for _, want := range []string{"not connected · 192.0.2.5 · insecure connection (ws:// to another machine); use wss://", "192.0.2.5", "not connected  "} {
		if !strings.Contains(got, want) {
			t.Errorf("screen lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "signed out") {
		t.Errorf("a server with a problem shows as signed out:\n%s", got)
	}
	if n := strings.Count(got, "b.example"); n != 1 {
		t.Errorf("b.example drawn %d times:\n%s", n, got)
	}
	if s := stateText(m.servers[1]); s != "connecting" {
		t.Errorf("before the first state: %q, want connecting", s)
	}
	checkGrid(t, m, 100, 12)
}

// N78, as the web client does: a server is named by its title, else by
// its host and path (servers can share a host); with a title, its host
// (and a port that is not the default) shows too, in every layout, since a
// title can be copied.
func TestN78_HostShownWithTitle(t *testing.T) {
	servers := []Server{
		{Address: "wss://chat.example/", Session: &client.Session{}},
		{Address: "wss://s.example:8443/piper"},
	}
	ev := []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat"}}}}
	for _, tc := range []struct {
		w          int
		host, name string // the first server's host, the second's name
	}{
		{100, "chat.example", "s.example:8443/piper"},
		{72, "chat.example", "\u2026example:8443"}, // 14 columns: the host alone, cut from the left
		{50, "chat.example", ""},                   // the header names the first server only
	} {
		m := shellWith(Options{}, tc.w, 12, servers, ev...)
		got := ansi.Strip(m.View().Content)
		if !strings.Contains(got, "Example Chat") || !strings.Contains(got, tc.host) {
			t.Errorf("%d columns: the title or its host %q is missing:\n%s", tc.w, tc.host, got)
		}
		if tc.name != "" && !strings.Contains(got, tc.name) {
			t.Errorf("%d columns: the untitled server is not named %q:\n%s", tc.w, tc.name, got)
		}
	}
	// (The pane below may: with no room, it says the second is signed out.)
	got := ansi.Strip(shellWith(Options{}, 50, 12, servers, ev...).View().Content)
	if head, _, _ := strings.Cut(got, "\n"); strings.Contains(head, "s.example") {
		t.Errorf("50 columns: the header names a second server:\n%s", got)
	}
	// The path as the web client's URL.pathname has it: percent-encoded, so
	// a look-alike letter or a control shows as %XX, not as what it imitates.
	for addr, want := range map[string]string{
		"wss://chat.example/":         "chat.example",
		"wss://h.example/%D1%96per":   "h.example/%D1%96per",
		"wss://h.example/a%2Fb":       "h.example/a%2Fb",
		"wss://h.example/%1B%5B31m/x": "h.example/%1B%5B31m/x",
	} {
		if got := (server{addr: addr}).name().String(); got != want {
			t.Errorf("%s: name %q, want %q", addr, got, want)
		}
	}
}

// N78: a host too long for its room is cut from the left, so its end, the
// part a copycat cannot share (attacker.net), stays in view: in the narrow
// sidebar and in the header, where the host has the room before the title.
func TestN78_HostCutFromTheLeft(t *testing.T) {
	servers := []Server{{Address: "wss://chat.example.attacker.net/", Session: &client.Session{}}}
	ev := []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat, the real one"}}}}
	for _, tc := range []struct {
		w    int
		want string
	}{
		{72, "\u2026attacker.net"},        // the 14-column sidebar
		{44, "chat.example.attacker.net"}, // the header: the host whole
		{34, "attacker.net"},              // the header, narrower still
	} {
		m := shellWith(Options{}, tc.w, 12, servers, ev...)
		got := ansi.Strip(m.View().Content)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%d columns: %q not shown:\n%s", tc.w, tc.want, got)
		}
		checkGrid(t, m, tc.w, 12)
	}
	// A host longer than Ident's 64 cells still shows its end; so does an
	// untitled server's name, whose host is all that tells it apart.
	long := "wss://chat.example.com-" + strings.Repeat("a", 60) + ".attacker.net/"
	for _, tc := range []struct {
		w     int
		title string
		want  string
	}{
		{100, "Example Chat", "attacker.net"},
		{72, "Example Chat", "attacker.net"},
		{50, "Example Chat", "attacker.net"},
		{72, "", "attacker.net"},
		{50, "", "attacker.net"},
	} {
		ev := []tea.Msg{serverMsg{0, client.ServerChanged{Server: proto.Server{Title: tc.title}}}}
		m := shellWith(Options{}, tc.w, 12, []Server{{Address: long, Session: &client.Session{}}}, ev...)
		got := ansi.Strip(m.View().Content)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%d columns: %q not shown:\n%s", tc.w, tc.want, got)
		}
		checkGrid(t, m, tc.w, 12)
	}
}

// N79: a long reason (a path in it) never pushes the state and the name
// out of the status bar; it is cut to the room left, or left out.
func TestStatusLongProblem(t *testing.T) {
	reason := "/home/ada/.local/state/apron-tui/servers/0123456789abcdef/account.json was written by a newer apron-tui (version 2); update apron-tui to use it"
	for _, w := range []int{44, 80, 120} {
		m := shellWith(Options{}, w, 12, []Server{{Address: "wss://c.example/", Problem: reason}})
		rows := strings.Split(ansi.Strip(m.View().Content), "\n")
		bar := rows[len(rows)-1]
		if !strings.Contains(bar, "not connected") || !strings.Contains(bar, "c.example") {
			t.Errorf("%d columns: status bar %q lacks the state or the name", w, bar)
		}
		if w >= 80 && !strings.Contains(bar, "/home/ada") {
			t.Errorf("%d columns: status bar %q lacks the start of the reason", w, bar)
		}
		checkGrid(t, m, w, 12)
	}
}

// N78 in the status bar: an untitled server whose address is longer than
// Ident's 64 cells shows its host's end there too, not its start.
func TestN78_StatusBarKeepsTheHostsEnd(t *testing.T) {
	long := "wss://chat.example.com-" + strings.Repeat("a", 60) + ".attacker.net/"
	m := shellWith(Options{}, 160, 12, []Server{{Address: long, Session: &client.Session{}}},
		serverMsg{0, client.StateChanged{State: client.Live}})
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	if bar := rows[len(rows)-1]; !strings.Contains(bar, "attacker.net") {
		t.Errorf("status bar %q lacks the host's end", bar)
	}
}
