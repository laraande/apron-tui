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

// samplePrefs is a config.toml read at 09:00 that sets notify_about and
// idle_after; the Options in effect match it.
func samplePrefs() (*Prefs, Options) {
	p := &Prefs{Path: "~/.config/apron-tui/config.toml", Found: true, ReadAt: paneNow.Add(-50 * time.Minute),
		NotifyAbout: []string{"mentions", "private"}, IdleAfter: 15 * time.Minute}
	return p, Options{Prefs: p, IdleAfter: 15 * time.Minute, Status: true}
}

// prefsShell is two servers, the first signed in as ada with three rooms
// and the status capability (its mutes, slice M2.2h3), at paneNow in UTC.
func prefsShell(o Options, w, h int, ev ...tea.Msg) *Shell {
	servers, start := twoServers()
	m := NewShell(servers, o)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	feed(m, start...)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "status"}}}})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}}},
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}, {ID: "r", Title: "random"}}}})
	feed(m, ev...)
	return m
}

// rechecked feeds the answer of the recheck the last opening asked for.
func rechecked(m *Shell) {
	if p := m.opts.Prefs; p != nil && p.Recheck != nil {
		feed(m, prefsCheckMsg{m.prefsOpen, p.Recheck()})
	}
}

// muted is the server's pause until 18:00, ops muted until 17:30, and
// random muted until unmuted.
func muted() []tea.Msg {
	return []tea.Msg{
		serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(8*time.Hour + 10*time.Minute)}},
		serverMsg{0, client.RoomScope{RoomID: "o", Joined: true, Muted: true, MutedUntil: paneNow.Add(7*time.Hour + 40*time.Minute)}},
		serverMsg{0, client.RoomScope{RoomID: "r", Joined: true, Muted: true}},
		serverMsg{0, client.RoomScope{RoomID: "g", Joined: true}},
	}
}

// TestPrefsGolden pins the Preferences overlay (the M2.2h1 mockup's
// agreed options) at the help's sizes, without color and in ASCII; with
// no config.toml, a changed one and one that would not load; and the
// server's settings: paused with muted rooms, and dnd.
func TestPrefsGolden(t *testing.T) {
	changed := func(ch PrefsChange) Options {
		p, o := samplePrefs()
		p.Recheck = func() PrefsChange { return ch }
		return o
	}
	ascii := func() Options { _, o := samplePrefs(); o.ASCII = true; return o }()
	nocolor := func() Options { _, o := samplePrefs(); o.NoColor = true; return o }()
	sample := func() Options { _, o := samplePrefs(); return o }
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		ev   []tea.Msg
		keys []string
	}{
		{"box100", sample(), 100, 40, muted(), []string{"esc", ","}},
		{"box72", sample(), 72, 24, nil, []string{"f2"}},
		{"full59", sample(), 59, 24, nil, []string{"f2"}},
		{"phone", sample(), 44, 26, nil, []string{"f2"}},
		{"phonemuted", sample(), 44, 60, muted(), []string{"f2"}},
		{"nocolor", nocolor, 72, 24, nil, []string{"f2"}},
		{"ascii", ascii, 72, 24, nil, []string{"f2"}},
		{"scrolled", sample(), 72, 14, nil, []string{"f2", "j", "j", "j", "j", "j", "j", "j", "j"}},
		{"nofile", Options{Status: true}, 100, 26, nil, []string{"f2"}},
		{"changed", changed(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute)}), 100, 26, nil, []string{"f2"}},
		{"broken", changed(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute),
			Err: `~/.config/apron-tui/config.toml: idle_after must be a time such as "10s" or "5m", above 0 and at most 24h`}), 100, 26, nil, []string{"f2"}},
		{"dnd", sample(), 100, 40, []tea.Msg{serverMsg{0, client.Quiet{On: true, DND: true}}}, []string{"f2"}},
		{"min30x8", sample(), 30, 8, nil, []string{"f2"}},
		{"min60x8", sample(), 60, 8, nil, []string{"f2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := prefsShell(tc.o, tc.w, tc.h, tc.ev...)
			keys(m, tc.keys...)
			rechecked(m)
			if m.top() != modePrefs {
				t.Fatalf("the Preferences are not open: %s", badges(m))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The keys (the mockup's decision 1A): F2 anywhere and , in selection
// mode and the sidebar open it; , while typing is a comma; Esc or q
// closes it; F1, F2 and , in it do nothing; F2 in the help does not open
// it over the help; Ctrl+K swaps it for the switcher; Ctrl+C quits.
func TestPrefsKeys(t *testing.T) {
	m := prefsShell(Options{}, 72, 22)
	steps := []struct {
		keys  []string
		stack string
		draft string
	}{
		{[]string{","}, "WRITE", ","},
		{[]string{"backspace", "f2"}, "WRITE>PREFS", ""},
		{[]string{"f1", "f2", ",", "x"}, "WRITE>PREFS", ""},
		{[]string{"q"}, "WRITE", ""},
		{[]string{"esc", ","}, "WRITE>MESSAGES>PREFS", ""},
		{[]string{"esc"}, "WRITE>MESSAGES", ""},
		{[]string{"left", ","}, "WRITE>MESSAGES>ROOMS>PREFS", ""},
		{[]string{"esc"}, "WRITE>MESSAGES>ROOMS", ""},
		{[]string{"f1", "f2"}, "WRITE>MESSAGES>ROOMS>HELP", ""},
		{[]string{"esc", "f2", "ctrl+k"}, "WRITE>MESSAGES>ROOMS>SWITCH", ""},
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
	keys(m, "esc", "f2")
	if !quits(keys(m, "ctrl+c")) {
		t.Error("Ctrl+C does not quit in the Preferences")
	}
}

// The list scrolls with j/k and the arrows, within its ends, and opens at
// the top again.
func TestPrefsScroll(t *testing.T) {
	_, o := samplePrefs()
	m := prefsShell(o, 72, 14)
	keys(m, "f2")
	max := m.prefsMaxScroll()
	if max == 0 {
		t.Fatal("does not scroll at 72×14")
	}
	keys(m, "k", "up")
	if m.prefsScroll != 0 {
		t.Errorf("scrolled above the top: %d", m.prefsScroll)
	}
	for range max + 5 {
		keys(m, "j")
	}
	if m.prefsScroll != max {
		t.Errorf("scroll %d, want the end %d", m.prefsScroll, max)
	}
	keys(m, "down", "up")
	if m.prefsScroll != max-1 {
		t.Errorf("scroll %d after down, up; want %d", m.prefsScroll, max-1)
	}
	keys(m, "esc", "f2")
	if m.prefsScroll != 0 {
		t.Errorf("opened again at %d", m.prefsScroll)
	}
}

// Decision 5A: opening rechecks config.toml off the update loop; the
// answer of an earlier opening is dropped, and each opening starts
// without the last one's notice.
func TestPrefsRecheck(t *testing.T) {
	calls := 0
	ch := PrefsChange{Changed: true, At: paneNow}
	p, o := samplePrefs()
	p.Recheck = func() PrefsChange { calls++; return ch }
	m := prefsShell(o, 100, 26)
	cmd, _ := m.do(actPrefs, "f2", tea.KeyPressMsg{})
	if calls != 0 {
		t.Error("rechecked on the update loop")
	}
	if cmd == nil {
		t.Fatal("no recheck")
	}
	msg, ok := cmd().(prefsCheckMsg)
	if !ok || calls != 1 {
		t.Fatalf("recheck answered %T after %d calls", msg, calls)
	}
	keys(m, "esc", "f2")
	feed(m, msg) // the first opening's answer comes late
	if m.prefsChange.Changed {
		t.Error("an earlier opening's answer was taken")
	}
	rechecked(m)
	if !strings.Contains(ansi.Strip(m.View().Content), "Changed at 09:50. Restart apron-tui to apply it.") {
		t.Errorf("no notice:\n%s", ansi.Strip(m.View().Content))
	}
	keys(m, "esc", "f2")
	if !m.prefsChange.Changed {
		t.Error("the last notice went before the next recheck answered: the rows jump")
	}
	// Without a recheck there is nothing to run.
	m = prefsShell(Options{}, 100, 26)
	if cmd, _ := m.do(actPrefs, "f2", tea.KeyPressMsg{}); cmd != nil {
		t.Error("a command without Recheck")
	}
}

// The rows follow what is in effect: the status record's answer, the
// server's pause and mutes as they end, a server not signed in.
func TestPrefsRows(t *testing.T) {
	text := func(m *Shell) string {
		var b strings.Builder
		for _, l := range m.prefsRows(70) {
			b.WriteString(strings.TrimRight(linePlain(l), " ") + "\n")
		}
		return b.String()
	}
	has := func(t *testing.T, s string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Errorf("no %q in:\n%s", w, s)
			}
		}
	}
	var now time.Time
	_, o := samplePrefs()
	m := prefsShell(o, 100, 26, muted()...)
	now = paneNow
	m.now = func() time.Time { return now }
	m.Init()
	has(t, text(m), "status record  asking the terminal", "home.example:8443/ws · on the server\nNot known until signed in.")
	feed(m, tea.ProgramStatusSupportMsg{})
	has(t, text(m), "status record  on", "notifications  paused until 18:00", "muted rooms    #ops until 17:30\n                 #random\n")
	// Past the end of the timed mute and the pause: no event comes.
	now = paneNow.Add(9 * time.Hour)
	has(t, text(m), "notifications  on\n", "muted rooms    #random\n")
	m.opts.Status = false
	has(t, text(m), `status record  off`, `notify leaves out "status".`)

	// Settings from the file, from defaults, the locale and NO_COLOR.
	asc := true
	p := &Prefs{Found: true, ReadAt: paneNow, Notify: []string{"status", "bell"}, ASCII: &asc, AwayAfter: 90 * time.Second}
	m = prefsShell(Options{Prefs: p, ASCII: true, NoColor: true, AwayAfter: 90 * time.Second}, 100, 26)
	has(t, text(m), `notify         ["status", "bell"]`, "away_after     1m30s", "idle_after     5m", "ascii          true",
		"colour         off", "NO_COLOR", "Read at 09:50 from config.toml")
}

// duration writes times as config.toml takes them.
func TestPrefsDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{10 * time.Second: "10s", 5 * time.Minute: "5m", 90 * time.Second: "1m30s",
		24 * time.Hour: "24h", 90 * time.Minute: "1h30m", time.Hour + time.Second: "1h0m1s"} {
		if got := duration(d); got != want {
			t.Errorf("duration(%v) = %q, want %q", d, got, want)
		}
	}
}

// Every row keeps the screen's width at every size, with long room names
// and a long error.
func TestPrefsGrid(t *testing.T) {
	p, o := samplePrefs()
	p.Recheck = func() PrefsChange {
		return PrefsChange{Changed: true, Err: strings.Repeat("a very long error ", 20) + strings.Repeat("x", 300)}
	}
	ev := append(muted(), serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "o", Title: strings.Repeat("中文", 40)}, {ID: "r", Title: "random"}}}})
	for w := minWidth; w <= 130; w += 3 {
		for _, h := range []int{minHeight, fullHeight - 1, fullHeight, 12, 40} {
			m := prefsShell(o, w, h, ev...)
			keys(m, "f2")
			rechecked(m)
			checkGrid(t, m, w, h)
		}
	}
}

// Shift+Up/Down and PgUp/PgDn scroll the overlay, and never reach the
// pane under it (found by the code review).
func TestPrefsPageKeys(t *testing.T) {
	_, o := samplePrefs()
	for _, pre := range [][]string{nil, {"esc"}} {
		m := prefsShell(o, 72, 14)
		keys(m, pre...)
		keys(m, "f2")
		stack := badges(m)
		keys(m, "pgdown")
		if m.prefsScroll == 0 || badges(m) != stack {
			t.Errorf("after %q, PgDn: scroll %d, stack %s, want %s", pre, m.prefsScroll, badges(m), stack)
		}
		keys(m, "shift+down")
		at := m.prefsScroll
		keys(m, "shift+up", "pgup", "pgup")
		if at == 0 || m.prefsScroll != 0 || badges(m) != stack {
			t.Errorf("after %q: scroll %d then %d, stack %s", pre, at, m.prefsScroll, badges(m))
		}
	}
}

// What a server has set is shown only while known (the spec review): not
// before the first Live of a sign-in (N102), not once signed out, and
// marked as the last connection's while disconnected.
func TestPrefsServerKnown(t *testing.T) {
	servers, start := twoServers()
	m := NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	feed(m, start...)
	section := func() string {
		var b strings.Builder
		for _, l := range m.prefsRows(70) {
			b.WriteString(strings.TrimRight(linePlain(l), " ") + "\n")
		}
		s := b.String()
		return s[strings.Index(s, "Example Chat"):]
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	if s := section(); !strings.Contains(s, "Not known until the connection is live.") || strings.Contains(s, "dnd") {
		t.Errorf("before Live:\n%s", s)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}}, serverMsg{0, client.Quiet{On: true, DND: true}})
	if s := section(); !strings.Contains(s, "status         Do not disturb") || strings.Contains(s, "As of") {
		t.Errorf("live:\n%s", s)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	if s := section(); !strings.Contains(s, "As of the last connection.") || !strings.Contains(s, "status         Do not disturb") {
		t.Errorf("disconnected:\n%s", s)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if s := section(); !strings.Contains(s, "Not known until signed in.") || strings.Contains(s, "dnd") {
		t.Errorf("signed out:\n%s", s)
	}
}

// N104: a thread is muted with its room (§4.5.3); Preferences list the
// room only, and a thread muted on its own with its room's name.
func TestN104_ThreadsOfMutedRoomNotListed(t *testing.T) {
	m := prefsShell(Options{}, 100, 40,
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "r", Title: "random"},
			{ID: "t1", Title: "jokes", Parent: "r"}, {ID: "t2", Title: "plans", Parent: "g"}}}},
		serverMsg{0, client.RoomScope{RoomID: "r", Joined: true, Muted: true}},
		serverMsg{0, client.RoomScope{RoomID: "t1", Joined: true, Muted: true}},
		serverMsg{0, client.RoomScope{RoomID: "t2", Joined: true, Muted: true}},
		serverMsg{0, client.RoomScope{RoomID: "g", Joined: true}})
	got := m.mutedRooms(0, paneNow)
	var names []string
	for _, l := range got {
		names = append(names, strings.TrimSpace(linePlain(l)))
	}
	if want := []string{"#general › plans", "#random"}; !slices.Equal(names, want) {
		t.Errorf("muted rooms %q, want %q", names, want)
	}
	// A thread muted for longer than its room is listed.
	feed(m, serverMsg{0, client.RoomScope{RoomID: "r", Joined: true, Muted: true, MutedUntil: paneNow.Add(time.Hour)}})
	names = nil
	for _, l := range m.mutedRooms(0, paneNow) {
		names = append(names, strings.TrimSpace(linePlain(l)))
	}
	if want := []string{"#general › plans", "#random until 10:50", "#random › jokes"}; !slices.Equal(names, want) {
		t.Errorf("a thread muted longer: %q, want %q", names, want)
	}
	// A thread whose room is not listed: as the sidebar names it.
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "t3", Title: "alone", Parent: "x"}}}},
		serverMsg{0, client.RoomScope{RoomID: "t3", Joined: true, Muted: true}})
	names = nil
	for _, l := range m.mutedRooms(0, paneNow) {
		names = append(names, strings.TrimSpace(linePlain(l)))
	}
	if !slices.Equal(names, []string{"#alone"}) {
		t.Errorf("a thread without its room: %q", names)
	}
}

// The end of a mute: the year when it is not this year, none past the
// client's cap of a year (the spec review); a room and its end wrap onto
// rows of their own where they do not fit (the code review).
func TestPrefsMuteEnds(t *testing.T) {
	m := prefsShell(Options{}, 100, 40)
	for _, tc := range []struct {
		t    time.Time
		want string
		ok   bool
	}{
		{time.Time{}, "", false},
		{paneNow.Add(time.Hour), "10:50", true},
		{paneNow.Add(48 * time.Hour), "Dec 6 09:50", true},
		{paneNow.Add(40 * 24 * time.Hour), "Jan 13 2027 09:50", true},
		{paneNow.Add(366 * 24 * time.Hour), "", false},
	} {
		if got, ok := m.endOf(tc.t, paneNow); got != tc.want || ok != tc.ok {
			t.Errorf("endOf(%v) = %q %v, want %q %v", tc.t, got, ok, tc.want, tc.ok)
		}
	}
	m = prefsShell(Options{}, 44, 60,
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general-news"}}}},
		serverMsg{0, client.RoomScope{RoomID: "a", Joined: true, Muted: true, MutedUntil: paneNow.Add(48 * time.Hour)}})
	var b strings.Builder
	for _, l := range m.prefsRows(42) {
		b.WriteString(strings.TrimRight(linePlain(l), " ") + "\n")
	}
	if !strings.Contains(b.String(), "#general-news\n"+strings.Repeat(" ", 17)+"until Dec 6 09:50\n") {
		t.Errorf("not wrapped:\n%s", b.String())
	}
}

// A file as read that a restart would still not load (its mode, or
// servers.toml) is said too (the code review).
func TestPrefsRestartWouldFail(t *testing.T) {
	p, o := samplePrefs()
	p.Recheck = func() PrefsChange { return PrefsChange{Err: "servers.toml is not a valid server list (line 2)"} }
	m := prefsShell(o, 100, 26)
	keys(m, "f2")
	rechecked(m)
	if s := ansi.Strip(m.View().Content); !strings.Contains(s, "! A restart would fail: servers.toml is not a valid server list (line 2)") {
		t.Errorf("no notice:\n%s", s)
	}
}
