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

// sent is a request the shell made in place of a session (Shell.setMute).
type sent struct {
	srv  int
	room string
	mute client.Mute
}

// muteShell is roomServers at paneNow in UTC: Example Chat with the
// status capability, Home Lab with it when both; what the shell sends is
// recorded in *got.
func muteShell(o Options, w, h int, both bool, ev ...tea.Msg) (*Shell, *[]sent) {
	servers, start := roomServers()
	m := NewShell(servers, o)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	got := &[]sent{}
	m.setMute = func(i int, room string, mu client.Mute) bool {
		*got = append(*got, sent{i, room, mu})
		return true
	}
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	feed(m, start...)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}}}})
	if both {
		feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"history", "status"}}}})
	}
	feed(m, ev...)
	return m, got
}

// mutedRoom is the scope of room id of Example Chat muted on its own, until
// unmuted when d is 0.
func mutedRoom(id string, d time.Duration) serverMsg {
	sc := client.RoomScope{RoomID: id, Joined: true, Muted: true, Own: true}
	if d > 0 {
		sc.MutedUntil, sc.OwnUntil = paneNow.Add(d), paneNow.Add(d)
	}
	return serverMsg{0, sc}
}

// toCursor opens the sidebar cursor on room label.
func toCursor(t *testing.T, m *Shell, label string) {
	t.Helper()
	m.toInput()
	keys(m, "esc", "left", "g")
	for range len(m.order) {
		if r := m.roomOf(m.cursor); r != nil && r.name().String() == label {
			return
		}
		keys(m, "j")
	}
	t.Fatalf("no room %q in the sidebar: %v", label, order(m))
}

// TestMuteGolden pins the slice's screens (the M2.2h3 mockup's agreed
// options): the muted mark and the dim rows, a room's menu, a thread's
// with its room muted, the pause menu, the notices, and paused in the
// status bar; without color and in ASCII.
func TestMuteGolden(t *testing.T) {
	muted := []tea.Msg{mutedRoom("random", 0), mutedRoom("ops", 2*time.Hour),
		serverMsg{0, client.RoomScope{RoomID: "o1", Joined: true, Muted: true, MutedUntil: paneNow.Add(2 * time.Hour)}},
		mutedRoom("dm", 0)}
	paused := serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		both bool
		ev   []tea.Msg
		do   func(t *testing.T, m *Shell)
	}{
		{"sidebar", Options{}, 100, 20, false, muted, nil},
		{"sidebar72", Options{}, 72, 20, false, muted, nil},
		{"ascii", Options{ASCII: true}, 100, 20, false, muted, nil},
		{"nocolor", Options{NoColor: true}, 100, 20, false, muted, nil},
		{"roommenu", Options{}, 100, 22, false, muted, func(t *testing.T, m *Shell) { toCursor(t, m, "general"); keys(m, "m") }},
		{"unmutemenu", Options{}, 100, 22, false, muted, func(t *testing.T, m *Shell) { toCursor(t, m, "random"); keys(m, "m", "j") }},
		{"threadmenu", Options{}, 100, 22, false, muted, func(t *testing.T, m *Shell) { toCursor(t, m, "deploy friday"); keys(m, "m") }},
		{"roommenuascii", Options{ASCII: true}, 72, 22, false, muted, func(t *testing.T, m *Shell) { toCursor(t, m, "general"); keys(m, "m") }},
		{"pausemenu", Options{}, 100, 22, false, nil, func(t *testing.T, m *Shell) { keys(m, "f2", "p") }},
		{"pausemenuboth", Options{}, 100, 22, true, []tea.Msg{paused}, func(t *testing.T, m *Shell) { keys(m, "f2", "p") }},
		{"pausemenuphone", Options{}, 44, 26, false, nil, func(t *testing.T, m *Shell) { keys(m, "f2", "p") }},
		{"asking", Options{}, 100, 20, false, nil, func(t *testing.T, m *Shell) { toCursor(t, m, "general"); keys(m, "m", "1") }},
		{"muted", Options{}, 100, 20, false, nil, func(t *testing.T, m *Shell) {
			toCursor(t, m, "general")
			keys(m, "m", "1")
			feed(m, mutedRoom("general", time.Hour), serverMsg{0, client.MuteResult{RoomID: "general", Mute: client.Mute{On: true, For: time.Hour}, Echoed: true}})
		}},
		{"retry", Options{}, 100, 20, false, nil, func(t *testing.T, m *Shell) {
			keys(m, "f2", "p", "4")
			feed(m, serverMsg{0, client.MuteResult{Mute: client.Mute{On: true}, Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "Too Many Requests"}, RetryAfter: 5 * time.Second}})
		}},
		{"paused", Options{}, 100, 20, false, []tea.Msg{paused}, nil},
		{"pausedsome", Options{}, 100, 20, true, []tea.Msg{paused}, nil},
		{"pausedphone", Options{}, 44, 12, false, []tea.Msg{paused}, nil},
		{"prefs", Options{}, 100, 40, true, append([]tea.Msg{paused}, muted...), func(t *testing.T, m *Shell) { keys(m, "f2") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := muteShell(tc.o, tc.w, tc.h, tc.both, tc.ev...)
			if tc.do != nil {
				tc.do(t, m)
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// Decision 1A: p pauses every live server with status, with the web
// client's choices, and names the others; Resume all while one is
// paused; Esc sends nothing.
func TestPauseMenu(t *testing.T) {
	m, got := muteShell(Options{}, 100, 24, false)
	keys(m, "f2", "p")
	if m.menu == nil || !m.menu.pause {
		t.Fatal("no pause menu")
	}
	var labels []string
	for _, it := range m.menu.items {
		labels = append(labels, it.label+"|"+it.hint)
	}
	// paneNow is 09:50: past 9:00, so tomorrow's.
	if want := []string{"For 1 hour|until 10:50", "For 8 hours|until 17:50", "Until tomorrow|Dec 5 09:00", "Until I resume|"}; !slices.Equal(labels, want) {
		t.Errorf("items %q, want %q", labels, want)
	}
	if s := ansi.Strip(screen(m)); !strings.Contains(s, "on Example Chat (Home Lab has no mutes)") {
		t.Errorf("the menu does not name the server left out:\n%s", s)
	}
	keys(m, "esc")
	if m.menu != nil || len(*got) != 0 || m.top() != modePrefs {
		t.Fatalf("Esc: menu %v, sent %v, top %s", m.menu, *got, m.top().badge())
	}
	keys(m, "p", "3")
	if want := []sent{{0, "", client.Mute{On: true, For: 23*time.Hour + 10*time.Minute}}}; !slices.Equal(*got, want) {
		t.Errorf("sent %v, want %v", *got, want)
	}
	if m.notice == nil || m.notice.text.String() != "pausing on Example Chat…" {
		t.Errorf("notice %+v", m.notice)
	}
	// Asking: p again sends nothing for that server.
	keys(m, "p", "1")
	if len(*got) != 1 {
		t.Errorf("a second request while one waits: %v", *got)
	}
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true}}, serverMsg{0, client.MuteResult{Mute: client.Mute{On: true}, Echoed: true}})
	keys(m, "p")
	if m.menu == nil || m.menu.items[0].label != "Resume all" {
		t.Fatalf("no Resume all while paused: %+v", m.menu)
	}
	keys(m, "1")
	if last := (*got)[len(*got)-1]; last != (sent{0, "", client.Mute{}}) {
		t.Errorf("Resume all sent %v", last)
	}
}

// Decision 1A: with both servers live and with status, a pause goes to
// each; a server that is not connected is left out.
func TestPauseEveryServer(t *testing.T) {
	m, got := muteShell(Options{}, 100, 24, true)
	keys(m, "f2", "p", "4")
	if want := []sent{{0, "", client.Mute{On: true}}, {1, "", client.Mute{On: true}}}; !slices.Equal(*got, want) {
		t.Errorf("sent %v, want %v", *got, want)
	}
	if m.notice.text.String() != "pausing on Example Chat and Home Lab…" {
		t.Errorf("notice %q", m.notice.text.String())
	}
	// Where a pause still waits, it is not sent again, and the notice
	// says so (found by the spec review).
	*got = nil
	delete(m.servers[0].askingFor, "")
	keys(m, "p", "2")
	if want := []sent{{0, "", client.Mute{On: true, For: 8 * time.Hour}}}; !slices.Equal(*got, want) {
		t.Errorf("sent %v, want %v", *got, want)
	}
	if want := "pausing on Example Chat… (Home Lab: asking…)"; m.notice.text.String() != want {
		t.Errorf("notice %q, want %q", m.notice.text.String(), want)
	}
	*got = nil
	feed(m, serverMsg{1, client.StateChanged{State: client.Backoff}})
	keys(m, "p")
	if s := ansi.Strip(screen(m)); !strings.Contains(s, "(Home Lab is not connected)") {
		t.Errorf("the menu does not say Home Lab is left out:\n%s", s)
	}
	keys(m, "esc")
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "p")
	if m.menu != nil || m.notice == nil || m.notice.text.String() != "! No connected server has mutes." {
		t.Errorf("with no server: menu %v, notice %+v", m.menu, m.notice)
	}
}

// Decision 6A, and the smaller choices: m on the cursor opens the room's
// menu; a digit or Enter sends; a muted room offers Unmute first; a thread
// muted with its room offers only to unmute the room (N104); a server
// without status, or not live, is sent nothing.
func TestMuteMenu(t *testing.T) {
	m, got := muteShell(Options{}, 100, 24, false, mutedRoom("ops", 0), mutedRoom("random", time.Hour),
		serverMsg{0, client.RoomScope{RoomID: "o1", Joined: true, Muted: true}})
	toCursor(t, m, "general")
	keys(m, "m")
	if m.menu == nil || len(m.menu.items) != 4 || m.menu.items[0].label != "For 1 hour" {
		t.Fatalf("menu %+v", m.menu)
	}
	keys(m, "j", "enter")
	if want := []sent{{0, "general", client.Mute{On: true, For: 2 * time.Hour}}}; !slices.Equal(*got, want) {
		t.Errorf("sent %v, want %v", *got, want)
	}
	if m.top() != modeRooms {
		t.Errorf("after choosing: %s, want ROOMS", badges(m))
	}
	keys(m, "m")
	if m.menu != nil || m.notice == nil || !strings.Contains(m.notice.text.String(), "asking") {
		t.Errorf("m while asking: menu %v, notice %+v", m.menu, m.notice)
	}
	toCursor(t, m, "random")
	keys(m, "m")
	if m.menu.items[0].label != "Unmute" || len(m.menu.items) != 5 {
		t.Errorf("a muted room's menu: %+v", m.menu.items)
	}
	keys(m, "1")
	if last := (*got)[len(*got)-1]; last != (sent{0, "random", client.Mute{}}) {
		t.Errorf("Unmute sent %v", last)
	}
	toCursor(t, m, "deploy friday")
	keys(m, "m")
	if len(m.menu.items) != 1 || m.menu.items[0].label != "Unmute #ops" {
		t.Fatalf("a thread muted with its room: %+v", m.menu.items)
	}
	keys(m, "1")
	if last := (*got)[len(*got)-1]; last != (sent{0, "ops", client.Mute{}}) {
		t.Errorf("Unmute #ops sent %v", last)
	}
	// Home Lab has no status: nothing sent.
	n := len(*got)
	toCursor(t, m, "rm-1a07d4")
	keys(m, "m")
	if m.menu != nil || len(*got) != n || m.notice.text.String() != "! Home Lab has no mutes." {
		t.Errorf("no status: menu %v, notice %q", m.menu, m.notice.text.String())
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	toCursor(t, m, "general")
	keys(m, "m")
	if m.menu != nil || m.notice.text.String() != "! Example Chat is not connected: nothing sent." {
		t.Errorf("not live: menu %v, notice %q", m.menu, m.notice.text.String())
	}
}

// The menu's keys: q and Esc close it, sending nothing; a digit past the
// items does nothing; other keys do not reach the shell under it.
func TestMuteMenuKeys(t *testing.T) {
	m, got := muteShell(Options{}, 100, 24, false)
	toCursor(t, m, "general")
	for _, k := range []string{"esc", "q"} {
		keys(m, "m", "9", "x", "k", "ctrl+n")
		if m.menu == nil || m.menu.sel != 0 {
			t.Fatalf("menu %+v", m.menu)
		}
		keys(m, k)
		if m.menu != nil || len(*got) != 0 || m.top() != modeRooms {
			t.Errorf("%s: menu %v, sent %v, %s", k, m.menu, *got, badges(m))
		}
	}
	keys(m, "m", "down", "down", "down", "down", "up")
	if m.menu.sel != 2 {
		t.Errorf("sel %d, want 2", m.menu.sel)
	}
	if !quits(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C does not quit with a menu open")
	}
}

// The results (the smaller choices): what came back, the server's error
// with the wait, a lost connection, nothing sent; each says that nothing
// changed. The notice goes at the next key, or after 10 s.
func TestMuteResults(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   []tea.Msg
		want string
	}{
		{"muted", []tea.Msg{mutedRoom("general", time.Hour), serverMsg{0, client.MuteResult{RoomID: "general", Echoed: true}}},
			"Example Chat: #general muted until 10:50."},
		{"forever", []tea.Msg{mutedRoom("general", 0), serverMsg{0, client.MuteResult{RoomID: "general", Echoed: true}}},
			"Example Chat: #general muted until you unmute."},
		{"unmuted", []tea.Msg{serverMsg{0, client.MuteResult{RoomID: "general", Echoed: true}}}, "Example Chat: #general unmuted."},
		{"thread", []tea.Msg{serverMsg{0, client.RoomScope{RoomID: "o1", Muted: true, Own: true}}, serverMsg{0, client.MuteResult{RoomID: "o1", Echoed: true}}},
			"Example Chat: #ops › deploy friday muted until you unmute."},
		{"paused", []tea.Msg{serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}}, serverMsg{0, client.MuteResult{Echoed: true}}},
			"Example Chat: notifications paused until 10:50."},
		{"resumed", []tea.Msg{serverMsg{0, client.MuteResult{Echoed: true}}}, "Example Chat: notifications resumed."},
		{"retry", []tea.Msg{serverMsg{0, client.MuteResult{Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "Too Many Requests"}, RetryAfter: 5 * time.Second}}},
			"! Example Chat: Too Many Requests; try again in 5 s. Nothing changed."},
		{"denied", []tea.Msg{serverMsg{0, client.MuteResult{RoomID: "general", Err: &proto.Error{Code: proto.CodeDenied, Message: "At most 2 rooms can be muted; unmute one first."}}}},
			"! Example Chat: At most 2 rooms can be muted; unmute one first. Nothing changed."},
		{"nomessage", []tea.Msg{serverMsg{0, client.MuteResult{Err: &proto.Error{Code: proto.CodeInvalidParams}}}},
			"! Example Chat: invalid_params. Nothing changed."},
		{"hostile", []tea.Msg{serverMsg{0, client.MuteResult{Err: &proto.Error{Code: proto.CodeDenied, Message: "no\x1b]52;c;eA==\x07\u202e"}}}},
			"! Example Chat: no. Nothing changed."},
		{"lost", []tea.Msg{serverMsg{0, client.MuteResult{RoomID: "general", Lost: true}}},
			"! Example Chat: the connection ended before it answered. Its mutes come back when it reconnects."},
		{"noanswer", []tea.Msg{serverMsg{0, client.MuteResult{RoomID: "general", NoAnswer: true}}},
			"! Example Chat: no answer in 30 s."},
		{"notlive", []tea.Msg{serverMsg{0, client.MuteResult{NotSent: client.NotLive}}}, "! Example Chat is not connected: nothing sent."},
		{"nomutes", []tea.Msg{serverMsg{0, client.MuteResult{NotSent: client.NoMutes}}}, "! Example Chat has no mutes."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := muteShell(Options{}, 100, 24, false)
			m.servers[0].askingFor = map[string]bool{"": true, "general": true, "o1": true}
			feed(m, tc.ev...)
			if m.notice == nil || m.notice.text.String() != tc.want {
				t.Fatalf("notice %+v, want %q", m.notice, tc.want)
			}
			if len(m.servers[0].askingFor) != 2 {
				t.Errorf("asking %v: the request's room is not cleared", m.servers[0].askingFor)
			}
		})
	}
	m, _ := muteShell(Options{}, 100, 24, false)
	cmd := feed(m, serverMsg{0, client.MuteResult{Echoed: true}})
	at := m.notice.at
	feed(m, noticeTick{at.Add(-time.Second)})
	if m.notice == nil {
		t.Fatal("an older tick ended the notice")
	}
	feed(m, noticeTick{at})
	if m.notice != nil {
		t.Error("the notice stays after 10 s")
	}
	if cmd == nil {
		t.Error("no tick for the notice")
	}
	feed(m, serverMsg{0, client.MuteResult{Echoed: true}})
	keys(m, "x")
	if m.notice != nil {
		t.Error("the notice stays after a key")
	}
}

// N110 (decision 3B): a {} without the status changes nothing on screen:
// no notice says it was applied, the asking notice goes, and the room is
// not shown muted.
func TestN110_ResultWithoutStatusChangesNothing(t *testing.T) {
	m, _ := muteShell(Options{}, 100, 24, false)
	toCursor(t, m, "general")
	keys(m, "m", "4")
	before := screenRow(m, "general")
	feed(m, serverMsg{0, client.MuteResult{RoomID: "general", Mute: client.Mute{On: true}}})
	if m.notice != nil {
		t.Errorf("notice %q after a {} alone", m.notice.text.String())
	}
	if m.servers[0].asking("general") {
		t.Error("still asking")
	}
	if after := screenRow(m, "general"); after != before || strings.Contains(after, "🔕") {
		t.Errorf("the row changed: %q, was %q", after, before)
	}
	// Another notice stays: only the request's own asking notice goes
	// (found by the code review).
	keys(m, "m", "4")
	feed(m, serverMsg{0, client.MuteResult{RoomID: "o1", Err: &proto.Error{Code: proto.CodeDenied, Message: "No"}}})
	feed(m, serverMsg{0, client.MuteResult{RoomID: "general", Mute: client.Mute{On: true}}})
	if m.notice == nil || m.notice.text.String() != "! Example Chat: No. Nothing changed." {
		t.Errorf("notice %+v: another result's notice went", m.notice)
	}
}

// screenRow is the screen row that holds s, without its styles.
func screenRow(m *Shell, s string) string {
	for _, l := range strings.Split(ansi.Strip(screen(m)), "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// Decision 7A: paused in the status bar, with the earliest end of every
// server that has mutes, or how many; it goes at the end by the local
// clock (N103), drawn again then.
func TestPausedInStatusBar(t *testing.T) {
	m, _ := muteShell(Options{}, 100, 24, true,
		serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}})
	if got := m.pausedText(); got != "paused (1 of 2)" {
		t.Errorf("one of two: %q", got)
	}
	feed(m, serverMsg{1, client.Quiet{On: true, Paused: true}})
	if got := m.pausedText(); got != "paused until 10:50" {
		t.Errorf("both: %q", got)
	}
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true}})
	if got := m.pausedText(); got != "paused" {
		t.Errorf("both until resumed: %q", got)
	}
	// A notice cuts itself, never the pause.
	feed(m, serverMsg{0, client.MuteResult{Err: &proto.Error{Code: proto.CodeDenied, Message: strings.Repeat("long ", 40)}}})
	if s := screenRow(m, "INSERT"); !strings.HasSuffix(strings.TrimSpace(s), "paused") {
		t.Errorf("status bar %q: the pause is not kept", s)
	}
	m2, _ := muteShell(Options{}, 100, 24, false, serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}})
	m2.ticking = true
	cmd := m2.muteTimer()
	if cmd == nil || !m2.muteAt.Equal(paneNow.Add(time.Hour)) {
		t.Fatalf("tick at %v", m2.muteAt)
	}
	if m2.muteTimer() != nil {
		t.Error("a second tick for the same end")
	}
	m2.now = func() time.Time { return paneNow.Add(time.Hour) }
	feed(m2, muteTick{m2.muteAt})
	if got := m2.pausedText(); got != "" {
		t.Errorf("after its end: %q", got)
	}
}

// A room or thread whose title starts with the muted mark does not pass
// for a muted one: the mark goes from a private room's and a thread's
// name, as the lock does (a public room has its # first).
func TestMutedMarkCannotBeForged(t *testing.T) {
	for _, ascii := range []bool{false, true} {
		g := unicodeShell
		if ascii {
			g = asciiShell
		}
		for _, tc := range []struct {
			r      room
			thread bool
			want   string
		}{
			{room{id: "p", title: "\U0001F515 secret", private: true}, false, g.lock + "secret"},
			{room{id: "p", title: "[m] secret", private: true}, false, g.lock + "secret"},
			{room{id: "t", title: "\U0001F515️ plans", parent: "x"}, true, "plans"},
			{room{id: "t", title: "\U0001F512 [m] plans", parent: "x"}, true, "plans"},
			{room{id: "t", title: "\U0001F515", parent: "x"}, true, "t"},
			// Both marks in any order (found by the M2.2h3 security review).
			{room{id: "p", title: "\U0001F512 \U0001F515 pay", private: true}, false, g.lock + "pay"},
			{room{id: "p", title: "[p] [m] pay", private: true}, false, g.lock + "pay"},
			{room{id: "t", title: "\U0001F515\U0001F512 salaries", parent: "x"}, true, "salaries"},
			{room{id: "t", title: "\U0001F515 \U0001F512 salaries", parent: "x"}, true, "salaries"},
			{room{id: "t", title: "[m][p] salaries", parent: "x"}, true, "salaries"},
			{room{id: "t", title: "\U0001F512\U0001F515\U0001F512 salaries", parent: "x"}, true, "salaries"},
		} {
			if got := tc.r.label(g, tc.thread).String(); got != tc.want {
				t.Errorf("ascii %v: %q: %q, want %q", ascii, tc.r.title, got, tc.want)
			}
		}
	}
}

// The ROOMS hint names m where the cursor's server takes mutes.
func TestMuteHint(t *testing.T) {
	m, _ := muteShell(Options{}, 100, 24, false)
	toCursor(t, m, "general")
	if s := screenRow(m, "ROOMS"); !strings.Contains(s, "m mute") {
		t.Errorf("no m in %q", s)
	}
	toCursor(t, m, "rm-1a07d4")
	if s := screenRow(m, "ROOMS"); strings.Contains(s, "m mute") {
		t.Errorf("m on Home Lab: %q", s)
	}
}
