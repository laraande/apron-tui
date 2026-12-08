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

// statusSent is a status request the shell made in place of a session.
type statusSent struct {
	srv int
	v   string
}

// youShell is muteShell with your status: Example Chat takes dnd and
// invisible and you are Online there; Home Lab, when both, has status and
// takes neither. What the shell sends is recorded in *got.
func youShell(o Options, w, h int, both bool, ev ...tea.Msg) (*Shell, *[]statusSent) {
	m, _ := muteShell(o, w, h, both)
	got := &[]statusSent{}
	m.setStatus = func(i int, v string) bool {
		*got = append(*got, statusSent{i, v})
		return true
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}, Status: []string{"dnd", "invisible"}}}},
		serverMsg{0, client.YourStatus{Value: "online", Known: true}})
	if both {
		feed(m, serverMsg{1, client.YourStatus{Value: "online", Known: true}})
	}
	feed(m, ev...)
	return m, got
}

// yours is server i's YourStatus v.
func yours(i int, v string) serverMsg { return serverMsg{i, client.YourStatus{Value: v, Known: true}} }

// signedIn is both servers signed in and live, then ev: the
// Preferences show what the servers hold.
func signedIn(ev ...tea.Msg) []tea.Msg {
	var out []tea.Msg
	for i := range 2 {
		out = append(out, serverMsg{i, client.SignedIn{You: proto.User{UserID: "ada"}}}, serverMsg{i, client.StateChanged{State: client.Live}})
	}
	return append(out, ev...)
}

// toEnd opens the Preferences and scrolls to their end.
func toEnd(m *Shell) {
	keys(m, "f2")
	for range 60 {
		keys(m, "j")
	}
}

// toHeading puts the sidebar cursor on server i's heading.
func toHeading(t *testing.T, m *Shell, i int) {
	t.Helper()
	m.toInput()
	keys(m, "esc", "left", "g")
	for range len(m.order) + len(m.servers) {
		if m.cursorHead && m.cursor.srv == i {
			return
		}
		keys(m, "j")
	}
	t.Fatalf("no heading for server %d", i)
}

// TestYourStatusGolden pins the slice's screens (the M2.2h5 mockup's
// agreed options): the status after the host, the cursor on a heading,
// the menu with what others see, the notices, dnd in the status bar, and
// the Preferences row; without color, in ASCII, at 72 columns and on the
// phone.
func TestYourStatusGolden(t *testing.T) {
	dnd := []tea.Msg{yours(0, "dnd")}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		both bool
		ev   []tea.Msg
		do   func(t *testing.T, m *Shell)
	}{
		{"heading", Options{}, 100, 20, false, dnd, nil},
		{"heading72", Options{}, 72, 20, false, dnd, nil},
		{"none", Options{}, 100, 20, false, []tea.Msg{yours(0, "")}, nil},
		{"unknown", Options{}, 100, 20, false, []tea.Msg{yours(0, "away")}, nil},
		{"offline", Options{}, 100, 20, false, append(dnd, serverMsg{0, client.StateChanged{State: client.Backoff}}), nil},
		{"cursor", Options{}, 100, 20, false, dnd, func(t *testing.T, m *Shell) { toHeading(t, m, 0) }},
		{"menu", Options{}, 100, 22, false, dnd, func(t *testing.T, m *Shell) { toHeading(t, m, 0); keys(m, "s") }},
		{"menuascii", Options{ASCII: true}, 72, 22, false, dnd, func(t *testing.T, m *Shell) { toHeading(t, m, 0); keys(m, "s") }},
		{"menunocolor", Options{NoColor: true}, 100, 22, false, nil, func(t *testing.T, m *Shell) { toHeading(t, m, 0); keys(m, "s") }},
		{"menubasic", Options{}, 100, 22, true, nil, func(t *testing.T, m *Shell) { toHeading(t, m, 1); keys(m, "s") }},
		{"asking", Options{}, 100, 20, false, nil, func(t *testing.T, m *Shell) { toHeading(t, m, 0); keys(m, "s", "2") }},
		{"didnotkeep", Options{}, 100, 20, false, nil, func(t *testing.T, m *Shell) {
			toHeading(t, m, 0)
			keys(m, "s", "3")
			feed(m, yours(0, ""), serverMsg{0, client.StatusResult{Asked: "invisible", Got: "", Echoed: true}})
		}},
		{"dndsome", Options{}, 100, 20, true, dnd, nil},
		{"dndphone", Options{}, 44, 12, false, append(dnd, serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}}), nil},
		{"prefs", Options{}, 100, 40, true, signedIn(yours(0, "dnd"), yours(1, "")), func(t *testing.T, m *Shell) { toEnd(m) }},
		{"prefsphone", Options{}, 44, 40, true, signedIn(yours(0, "invisible")), func(t *testing.T, m *Shell) { toEnd(m) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := youShell(tc.o, tc.w, tc.h, tc.both, tc.ev...)
			if tc.do != nil {
				tc.do(t, m)
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// Decision 2A: the heading is a cursor stop, k from the server's first
// room, j from it back; g goes to the first heading. Moving onto it
// switches nothing.
func TestHeadingIsCursorStop(t *testing.T) {
	m, _ := youShell(Options{}, 100, 26, true)
	toCursor(t, m, "ada, bob") // the first room of Example Chat
	keys(m, "k")
	if !m.cursorHead || m.cursor.srv != 0 || m.cur.id != "dm" {
		t.Fatalf("k from the first room: cursor %+v head %v current %q", m.cursor, m.cursorHead, m.cur.id)
	}
	keys(m, "j")
	if m.cursorHead || m.cursor.id != "dm" {
		t.Errorf("j from the heading: %+v head %v", m.cursor, m.cursorHead)
	}
	keys(m, "G")
	for range 5 {
		keys(m, "k")
	}
	if !m.cursorHead || m.cursor.srv != 1 {
		t.Errorf("k up Home Lab's rooms: %+v head %v, want its heading", m.cursor, m.cursorHead)
	}
	keys(m, "k")
	if m.cursorHead || m.cursor.srv != 0 {
		t.Errorf("k from Home Lab's heading: %+v, want Example Chat's last room", m.cursor)
	}
	if row := screenRow(m, "▶"); !strings.Contains(row, "random") {
		t.Errorf("cursor row %q", row)
	}
	toHeading(t, m, 1)
	if row := screenRow(m, "▶"); !strings.Contains(row, "Home Lab") {
		t.Errorf("heading cursor row %q, want ▶ Home Lab", row)
	}
	// A server's heading stays a stop after its rooms change.
	feed(m, serverMsg{1, client.RoomsListed{}})
	if !m.cursorHead || m.cursor.srv != 1 || !m.inRooms() {
		t.Errorf("after a listing: %+v head %v", m.cursor, m.cursorHead)
	}
}

// The other keys on a heading (the mockup's smaller choices): Enter and
// the digits do nothing and say s; m points at rooms and p; s on a room
// points at the heading.
func TestHeadingOtherKeys(t *testing.T) {
	m, got := youShell(Options{}, 100, 26, false)
	toHeading(t, m, 0)
	for _, k := range []string{"enter", "3"} {
		keys(m, k)
		if m.notice == nil || m.notice.text.String() != "s sets your status here" || m.cur.id != "dm" || !m.inRooms() {
			t.Errorf("%s on a heading: notice %+v, current %q, stack %s", k, m.notice, m.cur.id, badges(m))
		}
	}
	keys(m, "m")
	if m.notice == nil || m.notice.text.String() != "m mutes a room; p in Preferences pauses" || m.menu != nil {
		t.Errorf("m on a heading: %+v", m.notice)
	}
	keys(m, "j", "s")
	if m.notice == nil || m.notice.text.String() != "s: on the server's heading" || m.menu != nil {
		t.Errorf("s on a room: %+v", m.notice)
	}
	if len(*got) != 0 {
		t.Errorf("sent %+v", *got)
	}
	if hint := screenRow(m, "ROOMS"); !strings.Contains(hint, "m mute") {
		t.Errorf("room hint %q", hint)
	}
	keys(m, "k")
	if hint := screenRow(m, "ROOMS"); !strings.Contains(hint, "s status") || strings.Contains(hint, "Enter go") {
		t.Errorf("heading hint %q, want s status and no Enter go", hint)
	}
}

// The menu offers what the server takes (§4.5.1), the status in effect
// marked and chosen first; a digit or Enter sends; Esc sends nothing;
// choosing the status in effect sends nothing.
func TestStatusMenu(t *testing.T) {
	m, got := youShell(Options{}, 100, 26, true, yours(0, "dnd"))
	toHeading(t, m, 0)
	keys(m, "s")
	if m.menu == nil || !m.menu.status {
		t.Fatal("no status menu")
	}
	var labels []string
	for _, it := range m.menu.items {
		labels = append(labels, it.label)
	}
	if want := []string{"Online", "Do not disturb", "Invisible", "None"}; !slices.Equal(labels, want) {
		t.Errorf("items %q, want %q", labels, want)
	}
	if m.menu.sel != 1 || !m.menu.items[1].on {
		t.Errorf("sel %d, want the status in effect", m.menu.sel)
	}
	keys(m, "esc")
	if m.menu != nil || len(*got) != 0 {
		t.Errorf("Esc: menu %v, sent %+v", m.menu != nil, *got)
	}
	keys(m, "s", "enter")
	if len(*got) != 0 || m.notice == nil || m.notice.text.String() != "Example Chat: already Do not disturb; nothing sent." {
		t.Errorf("the status in effect: sent %+v, notice %+v", *got, m.notice)
	}
	// Changed in another client while the menu is open: the status as it
	// is now decides (found by the code review).
	keys(m, "s")
	feed(m, yours(0, "invisible"))
	keys(m, "2")
	if want := []statusSent{{0, "dnd"}}; !slices.Equal(*got, want) {
		t.Fatalf("after another client's change: sent %+v, want %+v", *got, want)
	}
	feed(m, yours(0, "dnd"), serverMsg{0, client.StatusResult{Asked: "dnd", Got: "dnd", Echoed: true}})
	*got = nil
	keys(m, "s", "4")
	if want := []statusSent{{0, ""}}; !slices.Equal(*got, want) {
		t.Fatalf("sent %+v, want %+v", *got, want)
	}
	if !m.servers[0].askingStatus || m.notice.text.String() != "setting your status on Example Chat…" {
		t.Errorf("asking %v, notice %q", m.servers[0].askingStatus, m.notice.text.String())
	}
	if row := screenRow(m, "chat.example"); !strings.Contains(row, "asking…") {
		t.Errorf("heading %q, want asking…", row)
	}
	// One request at a time per server.
	keys(m, "s")
	if m.menu != nil || len(*got) != 1 || m.notice.text.String() != "Example Chat: asking…" {
		t.Errorf("s while asking: menu %v, sent %+v, notice %q", m.menu != nil, *got, m.notice.text.String())
	}
	// Home Lab takes neither optional value.
	toHeading(t, m, 1)
	keys(m, "s")
	labels = nil
	for _, it := range m.menu.items {
		labels = append(labels, it.label)
	}
	if want := []string{"Online", "None"}; !slices.Equal(labels, want) {
		t.Errorf("Home Lab: %q", labels)
	}
	if sub := ansi.Strip(screen(m)); !strings.Contains(sub, "Home Lab: Online and None only") {
		t.Error("Home Lab's menu does not say it takes only Online and None")
	}
}

// N111: a value of server.status other than dnd and invisible is not
// offered.
func TestN111_OnlyKnownOptionalValuesOffered(t *testing.T) {
	m, _ := youShell(Options{}, 100, 26, false,
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}, Status: []string{"online", "away", "dnd"}}}},
		yours(0, "away"))
	toHeading(t, m, 0)
	keys(m, "s")
	var labels []string
	for _, it := range m.menu.items {
		labels = append(labels, it.label)
		if it.on {
			t.Errorf("%s marked: an unknown status marks nothing", it.label)
		}
	}
	if want := []string{"Online", "Do not disturb", "None"}; !slices.Equal(labels, want) {
		t.Errorf("items %q, want %q", labels, want)
	}
}

// s says why it sends nothing: no status, not connected.
func TestStatusNotSent(t *testing.T) {
	m, got := youShell(Options{}, 100, 26, false)
	toHeading(t, m, 1) // Home Lab: no status
	keys(m, "s")
	if m.menu != nil || m.notice.text.String() != "! Home Lab has no status." {
		t.Errorf("no status: %q", m.notice.text.String())
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	toHeading(t, m, 0)
	keys(m, "s")
	if m.menu != nil || m.notice.text.String() != "! Example Chat is not connected: nothing sent." {
		t.Errorf("not live: %q", m.notice.text.String())
	}
	if len(*got) != 0 {
		t.Errorf("sent %+v", *got)
	}
}

// How a request ended (the mockup's smaller choices): only the you that
// comes back changes the screen (decision 5A).
func TestStatusResults(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   []tea.Msg
		want string
	}{
		{"set", []tea.Msg{yours(0, "dnd"), serverMsg{0, client.StatusResult{Asked: "dnd", Got: "dnd", Echoed: true}}}, "Example Chat: your status is Do not disturb."},
		{"none", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "", Got: "", Echoed: true}}}, "Example Chat: your status is None."},
		{"other", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "invisible", Got: "", Echoed: true}}},
			"! Example Chat: your status is None; it did not keep Invisible."},
		{"retry", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "Too Many Requests"}, RetryAfter: 5 * time.Second}}},
			"! Example Chat: Too Many Requests; try again in 5 s. Nothing changed."},
		{"hostile", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", Err: &proto.Error{Code: proto.CodeDenied, Message: "no\x1b]52;c;eA==\x07\u202e"}}}},
			"! Example Chat: no. Nothing changed."},
		{"hostilevalue", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", Got: "x\x1b[2J\u202ey", Echoed: true}}},
			"! Example Chat: your status is unknown: xy; it did not keep Do not disturb."},
		{"lost", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", Lost: true}}},
			"! Example Chat: the connection ended before it answered. Your status comes back when it reconnects."},
		{"noanswer", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", NoAnswer: true}}}, "! Example Chat: no answer in 30 s."},
		{"notlive", []tea.Msg{serverMsg{0, client.StatusResult{NotSent: client.NotLive}}}, "! Example Chat is not connected: nothing sent."},
		{"nostatus", []tea.Msg{serverMsg{0, client.StatusResult{NotSent: client.NoMutes}}}, "! Example Chat has no status."},
		{"nottaken", []tea.Msg{serverMsg{0, client.StatusResult{Asked: "dnd", NotSent: client.NotTaken}}}, "! Example Chat does not take Do not disturb: nothing sent."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := youShell(Options{}, 100, 24, false)
			m.servers[0].askingStatus = true
			feed(m, tc.ev...)
			if m.notice == nil || m.notice.text.String() != tc.want {
				t.Fatalf("notice %+v, want %q", m.notice, tc.want)
			}
			if m.servers[0].askingStatus {
				t.Error("still asking")
			}
		})
	}
	// Without you.status nothing changes on screen, and the asking notice
	// goes, and only it.
	m, _ := youShell(Options{}, 100, 24, false)
	toHeading(t, m, 0)
	keys(m, "s", "2")
	before := screenRow(m, "chat.example")
	feed(m, serverMsg{0, client.StatusResult{Asked: "dnd"}})
	if m.notice != nil {
		t.Errorf("notice %q after a result without you.status", m.notice.text.String())
	}
	if after := screenRow(m, "chat.example"); strings.Contains(after, "dnd") || strings.Contains(after, "asking") {
		t.Errorf("heading %q, was %q", after, before)
	}
}

// Decision 3A: the status after the host, the host cut first (from the
// left, N78); Online
// and an unknown status show nothing; None "no status"; an unknown value
// through sanitize.
func TestHeadingStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		w    int
		ev   []tea.Msg
		want string
	}{
		{"online", 100, nil, "chat.example"},
		{"dnd", 100, []tea.Msg{yours(0, "dnd")}, "chat.example · dnd"},
		{"invisible", 100, []tea.Msg{yours(0, "invisible")}, "…at.example · invisible"},
		{"none", 100, []tea.Msg{yours(0, "")}, "…at.example · no status"},
		{"notknown", 100, []tea.Msg{serverMsg{0, client.YourStatus{}}}, "chat.example"},
		{"unknown", 100, []tea.Msg{yours(0, "a\x1b]0;t\x07way\u202e")}, "…xample · unknown: away"},
		{"cut", 72, []tea.Msg{yours(0, "invisible")}, "… · invisible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := youShell(Options{}, tc.w, 24, false, tc.ev...)
			side := sidebarWidth(tc.w)
			rows := strings.Split(ansi.Strip(screen(m)), "\n")
			got := strings.TrimRight(string([]rune(rows[1])[:side-1]), " ")
			if got != tc.want {
				t.Errorf("host row %q, want %q", got, tc.want)
			}
		})
	}
}

// Decision 6A: dnd in the status bar, before paused, with every server
// that has status, or how many.
func TestDNDInStatusBar(t *testing.T) {
	m, _ := youShell(Options{}, 100, 24, true, yours(0, "dnd"))
	if got := m.quietText(); got != "dnd (1 of 2)" {
		t.Errorf("one of two: %q", got)
	}
	feed(m, yours(1, "dnd"), serverMsg{0, client.Quiet{On: true, Paused: true}})
	if got := m.quietText(); got != "dnd · paused (1 of 2)" {
		t.Errorf("both dnd, one paused: %q", got)
	}
	feed(m, yours(1, "invisible"), yours(0, "invisible"))
	if got := m.dndText(); got != "" {
		t.Errorf("invisible: %q, want nothing (it rings)", got)
	}
}
