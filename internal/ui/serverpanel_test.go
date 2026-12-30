package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// panelShell is two servers at w × h on a clock the test moves: Example
// Chat, at an address with a query, with a log of an hour (a start, a
// restart, a reset and a warning), a description and capabilities (slice
// M2.4e3), and Home Lab, signed out, with a room and no server frame.
// Each has its state directory.
func panelShell(o Options, w, h int) (*Shell, *time.Time) {
	now := paneNow.Add(-30 * time.Minute) // 09:20
	m := NewShell([]Server{
		{Address: "wss://chat.example/ws?token=s3cr3t", Session: &client.Session{}, Files: panelFiles},
		{Address: "wss://home.example:8443/ws", Files: "~/.local/state/apron-tui/servers/5e6f7a8b1a2b3c4d"},
	}, o)
	m.now, m.loc = func() time.Time { return now }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	at := func(t time.Time, evs ...tea.Msg) {
		now = t
		feed(m, evs...)
	}
	rooms := serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general", Tracked: true}, {ID: "o", Title: "ops", Tracked: true}}}}
	start := func(t time.Time) {
		at(t, st(client.Connecting))
		at(t.Add(time.Second), serverMsg{0, client.ServerChanged{Server: panelFrame}},
			serverMsg{0, client.SignedIn{You: proto.User{UserID: "alice"}, Previous: "alice", Scheme: "token"}}, st(client.Listing), rooms)
		at(t.Add(2*time.Second), st(client.Live))
	}
	start(now)
	at(paneNow.Add(-20*time.Minute), backoffWhy(reason1012, time.Second))
	start(paneNow.Add(-20*time.Minute + time.Second))
	at(paneNow.Add(-5*time.Minute), backoffWhy(reasonReset, 2*time.Second))
	start(paneNow.Add(-5*time.Minute + 2*time.Second))
	at(paneNow.Add(-time.Minute), serverMsg{0, client.Warning{Text: "the token for chat.example was not saved: the state directory is read-only"}})
	at(paneNow, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "lab", Title: "lab", Tracked: true}}}})
	return m, &now
}

// panelFrame is Example Chat's server frame in panelShell; panelFiles its
// state directory as shown.
var panelFrame = proto.Server{Title: "Example Chat", Apron: 11, Agent: "apron-go/11",
	Description:  "A *friendly* place for **examples**; <b>tags</b> show as text.",
	Capabilities: []string{"typing", "reactions", "edit", "upload", "edit"}}

const panelFiles = "~/.local/state/apron-tui/servers/1a2b3c4d5e6f7a8b"

// panelText is the panel's box as drawn, without styles.
func panelText(m *Shell) string { return ansi.Strip(screen(m)) }

// C1, B1: F3 opens the panel from the input and from selection mode, on
// the current room's server, at the log's end; with no current room on
// the first server; with no server, nothing.
func TestServerPanelOpenF3(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	keys(m, "f3")
	if m.top() != modeServer || m.panelSrv != 0 || !m.panelPos.end {
		t.Fatalf("F3 from the input: %s, server %d, %+v", badges(m), m.panelSrv, m.panelPos)
	}
	keys(m, "esc")
	if badges(m) != "WRITE" {
		t.Errorf("Esc: %s", badges(m))
	}
	keys(m, "ctrl+n", "ctrl+n", "esc") // Home Lab's #lab, then selection mode
	keys(m, "f3")
	if badges(m) != "WRITE>MESSAGES>SERVER" || m.panelSrv != 1 {
		t.Errorf("F3 from selection mode on Home Lab's room: %s, server %d", badges(m), m.panelSrv)
	}
	keys(m, "q")
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("q: %s", badges(m))
	}

	// No current room: the first server.
	none := shellWith(Options{}, 100, 30, []Server{{Address: "wss://a.example/"}, {Address: "wss://b.example/"}})
	keys(none, "f3")
	if none.top() != modeServer || none.panelSrv != 0 {
		t.Errorf("no room: %s, server %d", badges(none), none.panelSrv)
	}
	// No server: the welcome screen, and nothing opens.
	welcome := shellWith(Options{}, 100, 30, nil)
	keys(welcome, "f3")
	welcome.openServer()
	if welcome.top() != modeInput {
		t.Errorf("no server: %s", badges(welcome))
	}
}

// C2, B1 (M4.1e3, B8): F3 opens the panel in selection mode, and in the sidebar cursor
// on the server of the row under it, a heading or a room.
func TestServerPanelOpenS(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	keys(m, "S")
	if m.top() == modeServer {
		t.Fatal("S in the input opened the panel")
	}
	keys(m, "backspace", "esc", "S")
	if m.top() != modeSelection {
		t.Fatalf("S in selection mode: %s", badges(m)) // M4.1e3, B8
	}
	keys(m, "f3")
	if badges(m) != "WRITE>MESSAGES>SERVER" || m.panelSrv != 0 {
		t.Errorf("F3 in selection mode: %s, server %d", badges(m), m.panelSrv)
	}
	keys(m, "esc", "left", "G") // the cursor on Home Lab's #lab
	keys(m, "f3")
	if badges(m) != "WRITE>MESSAGES>ROOMS>SERVER" || m.panelSrv != 1 {
		t.Errorf("F3 on a room of Home Lab: %s, server %d", badges(m), m.panelSrv)
	}
	keys(m, "esc", "k") // Home Lab's heading
	if !m.cursorHead || m.cursor.srv != 1 {
		t.Fatalf("cursor %+v head %v", m.cursor, m.cursorHead)
	}
	keys(m, "f3")
	if m.top() != modeServer || m.panelSrv != 1 {
		t.Errorf("F3 on Home Lab's heading: %s, server %d", badges(m), m.panelSrv)
	}
	keys(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("Esc back to the cursor: %s", badges(m))
	}
}

// C3, B2: Tab and Shift+Tab move between the servers, wrapping, each at
// its log's end; with one server they do nothing.
func TestServerPanelTab(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	keys(m, "f3", "g")
	shiftTab := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	for _, step := range []struct {
		key  tea.Msg
		want int
	}{{key("tab"), 1}, {key("tab"), 0}, {shiftTab, 1}, {shiftTab, 0}} {
		feed(m, step.key)
		if m.panelSrv != step.want || !m.panelPos.end {
			t.Errorf("%v: server %d, %+v", step.key, m.panelSrv, m.panelPos)
		}
		keys(m, "g")
	}
	// With one server Tab does nothing: a log that scrolls stays where it
	// is, at its top.
	one, _ := logShell()
	for range 40 {
		feed(one, serverMsg{0, client.Warning{Text: "the token was not saved"}})
	}
	keys(one, "f3", "g")
	before := one.panelPos
	keys(one, "tab")
	if before.end || one.panelSrv != 0 || one.panelPos != before {
		t.Errorf("one server: server %d, %+v, was %+v", one.panelSrv, one.panelPos, before)
	}
}

func TestKeyHelperTab(t *testing.T) {
	if got := key("tab").String(); got != "tab" {
		t.Errorf("key(tab) = %q", got)
	}
	if got := (tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}).String(); got != "shift+tab" {
		t.Errorf("Shift+Tab = %q", got)
	}
}

// C4, B2: the scroll keys scroll the panel and never the pane; F1, F2,
// F3, , and S do nothing; Ctrl+K swaps it for the switcher.
func TestServerPanelKeys(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 24)
	keys(m, "esc", "k", "k") // the pane scrolled in selection mode
	type at struct {
		anchor   itemKey
		delta    int
		anchored bool
		sel      itemKey
	}
	where := func() at { return at{m.pv.anchor, m.pv.delta, m.pv.anchored, m.pv.sel} }
	pv := where()
	keys(m, "f3")
	g := m.panelGeom(m.width, m.height)
	rows, refs := m.panelRows(g.inner)
	page := g.rows - 3
	maxTop := len(rows) - page
	if maxTop < 10 {
		t.Fatalf("the log fits: %d rows, page %d", len(rows), page)
	}
	top := func() int { return m.panelTop(refs, maxTop) }
	clamp := func(n int) int { return max(min(n, maxTop), 0) }
	want := maxTop
	for _, step := range []struct {
		key tea.Msg
		by  int // rows; 0 for g, and maxTop for G
	}{
		{key("k"), -1}, {key("up"), -1}, {key("j"), 1}, {key("down"), 1},
		{key("g"), 0}, {key("space"), page}, {key("pgdown"), page}, {key("b"), -page}, {key("pgup"), -page},
		{tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}, 1}, {tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}, -1},
		{key("k"), -1}, {key("G"), maxTop},
	} {
		switch {
		case step.key == key("g"):
			want = 0
		case step.key == key("G"):
			want = maxTop
		default:
			want = clamp(want + step.by)
		}
		feed(m, step.key)
		if got := top(); got != want {
			t.Errorf("%v: top %d, want %d", step.key, got, want)
		}
	}
	for _, k := range []string{"f1", "f2", "f3", ",", "S", "ctrl+n", "ctrl+p", "1", "alt+1"} {
		keys(m, k)
		if badges(m) != "WRITE>MESSAGES>SERVER" {
			t.Errorf("%s: %s", k, badges(m))
			m.stack = []mode{modeInput, modeSelection, modeServer}
		}
	}
	if where() != pv {
		t.Errorf("the pane moved under the panel: %+v, was %+v", where(), pv)
	}
	keys(m, "ctrl+k")
	if badges(m) != "WRITE>MESSAGES>SWITCH" {
		t.Errorf("Ctrl+K: %s", badges(m))
	}
	// Under the help and the Preferences, F3 opens nothing.
	keys(m, "esc", "f1", "f3")
	if m.top() != modeHelp {
		t.Errorf("F3 in the help: %s", badges(m))
	}
	keys(m, "esc", "f2", "f3")
	if m.top() != modePrefs {
		t.Errorf("F3 in the Preferences: %s", badges(m))
	}
}

// The panel's goldens (C5, C6, C7, C13): at 100×30, 72×24 and 44×26, in
// ASCII and with NO_COLOR; scrolled to the top; and Home Lab, which had
// no server frame.
func TestServerPanelGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"wide", Options{}, 100, 30, nil},
		{"narrow", Options{}, 72, 24, nil},
		{"phone", Options{}, 44, 26, nil},
		{"wideascii", Options{ASCII: true}, 100, 30, nil},
		{"narrowascii", Options{ASCII: true}, 72, 24, nil},
		{"phoneascii", Options{ASCII: true}, 44, 26, nil},
		{"widenocolor", Options{NoColor: true}, 100, 30, nil},
		{"narrownocolor", Options{NoColor: true}, 72, 24, nil},
		{"phonenocolor", Options{NoColor: true}, 44, 26, nil},
		{"top", Options{}, 72, 24, []string{"g"}},
		{"middle", Options{}, 72, 24, []string{"g", "space"}},
		{"homelab", Options{}, 72, 24, []string{"tab"}},
		{"phonetop", Options{}, 44, 26, []string{"g"}},
		// C14 (slice M2.4e3): the whole top, live with a description, at
		// 100 and 50 columns and under 50 inside, and before the first
		// server frame; in ASCII and with NO_COLOR. fiftyinside is a box
		// exactly 50 columns inside (60 columns: box 54, inner 50), the
		// label field at its narrowest; fiftytop is a 50-column terminal,
		// 48 inside, so the labels go above the values.
		{"widetop", Options{}, 100, 40, []string{"g"}},
		{"widetopascii", Options{ASCII: true}, 100, 40, []string{"g"}},
		{"widetopnocolor", Options{NoColor: true}, 100, 40, []string{"g"}},
		{"fiftytop", Options{}, 50, 30, []string{"g"}},
		{"fiftyinside", Options{}, 60, 30, []string{"g"}},
		{"phonetopascii", Options{ASCII: true}, 44, 26, []string{"g"}},
		{"phonetopnocolor", Options{NoColor: true}, 44, 26, []string{"g"}},
		{"homelabphone", Options{}, 44, 26, []string{"tab", "g"}},
		{"homelabascii", Options{ASCII: true, NoColor: true}, 100, 40, []string{"tab", "g"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := panelShell(tc.o, tc.w, tc.h)
			keys(m, "f3")
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C5, B3: the first row, the Log row and the keys; the SERVER badge on
// white; the status bar's state, name, reason and keys.
func TestServerPanelFrame(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	keys(m, "f3", "g")
	s := panelText(m)
	for _, want := range []string{
		"Example Chat · live · server 1 of 2", "↓ more", "Log",
		"j/k scroll · g top · G end · Tab next · Esc close",
		"SERVER", "live · Example Chat", "Tab next server · Esc close",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if bar := screenRowStyled(m, "SERVER"); !strings.Contains(bar, "\x1b[1;47;30m SERVER ") {
		t.Errorf("the badge is not on white: %q", bar)
	}
	keys(m, "G")
	if s := panelText(m); !strings.Contains(s, "↑ more") || strings.Contains(s, "↓ more") {
		t.Errorf("at the end:\n%s", s)
	}
	keys(m, "k")
	if s := panelText(m); !strings.Contains(s, "↑↓ more") {
		t.Errorf("in the middle:\n%s", s)
	}
	// Home Lab: its state and reason in the status bar, and `2/2` in a
	// box under 50 columns inside.
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "Account suspended", Brief: "Account suspended"}})
	keys(m, "tab")
	if bar := statusBar(m); !strings.Contains(bar, "signed out · home.example:8443/ws · Account suspended") {
		t.Errorf("Home Lab's status bar: %q", bar)
	}
	feed(m, tea.WindowSizeMsg{Width: 44, Height: 26})
	if s := panelText(m); !strings.Contains(s, "home.example:8443/ws · signed out · 2/2") {
		t.Errorf("narrow first row:\n%s", s)
	}
	// One server: no `server 1 of 1`; the keys row and the status bar's
	// hint are B3's texts all the same (the code and spec reviews' C3, P2).
	one, _ := logShell()
	keys(one, "f3")
	s = panelText(one)
	if strings.Contains(s, "of 1") {
		t.Errorf("one server:\n%s", s)
	}
	for _, want := range []string{"j/k scroll · g top · G end · Tab next · Esc close", "Tab next server · Esc close"} {
		if !strings.Contains(s, want) {
			t.Errorf("one server, no %q:\n%s", want, s)
		}
	}
}

// C7, B4: the top's four rows: the address without its query, the title
// or `not yet`, the protocol or `not yet`, the state with `live since`
// or `last live`; labels above values under 50 columns inside. C1, B1
// (slice M2.4e3): the eight rows in their order, in the label field.
func TestServerPanelTop(t *testing.T) {
	m, now := panelShell(Options{}, 100, 30)
	keys(m, "f3", "g")
	s := panelText(m)
	at := -1
	for _, want := range []string{
		"Address       wss://chat.example/ws", "Title         Example Chat",
		"Description   A friendly place for examples; <b>tags</b> show as text.",
		"Protocol      apron 11 (apron-go/11)", "State         live since 09:45:04",
		"Account       token · @alice", "Capabilities  edit, reactions, typing, upload",
		"Files         " + panelFiles,
	} {
		i := strings.Index(s, want)
		if i < 0 {
			t.Errorf("no %q:\n%s", want, s)
		} else if i < at {
			t.Errorf("%q out of order:\n%s", want, s)
		}
		at = max(at, i)
	}
	if i, j := strings.Index(s, "Files"), strings.Index(s, "Log"); i < 0 || j < i {
		t.Errorf("the Log row is not after the top:\n%s", s)
	}
	feed(m, st(client.Listing)) // a re-list keeps the live connection
	if s := panelText(m); strings.Contains(s, "last live") {
		t.Errorf("a re-list ended the live connection:\n%s", s)
	}
	feed(m, serverMsg{0, client.RoomsListed{}}, st(client.Live))
	if s := panelText(m); !strings.Contains(s, "State         live since 09:45:04") {
		t.Errorf("a re-list moved live since:\n%s", s)
	}
	*now = now.Add(time.Minute)
	feed(m, backoffWhy(reasonReset, 5*time.Second))
	// `last live` is when the live connection ended, not when it began;
	// on a later day with the day before it.
	if s := panelText(m); !strings.Contains(s, "State         reconnecting · last live 09:51:00") {
		t.Errorf("not live:\n%s", s)
	}
	*now = now.Add(24 * time.Hour)
	if s := panelText(m); !strings.Contains(s, "State         reconnecting · last live Fri 4 Dec 09:51:00") {
		t.Errorf("not live since yesterday:\n%s", s)
	}
	*now = now.Add(-24 * time.Hour)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11}}})
	if s := panelText(m); !strings.Contains(s, "Title         none") || !strings.Contains(s, "Protocol      apron 11 ") {
		t.Errorf("a frame without title or agent:\n%s", s)
	}
	keys(m, "tab")
	s = panelText(m)
	for _, want := range []string{"Address       wss://home.example:8443/ws", "Title         not yet", "Protocol      not yet", "State         signed out "} {
		if !strings.Contains(s, want) {
			t.Errorf("Home Lab: no %q:\n%s", want, s)
		}
	}
	feed(m, tea.WindowSizeMsg{Width: 44, Height: 26})
	rows := strings.Split(panelText(m), "\n")
	i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "Address") })
	if i < 0 || !strings.Contains(rows[i+1], "  wss://home.example:8443/ws") || strings.Contains(rows[i], "wss") {
		t.Errorf("narrow: the value under its label:\n%s", strings.Join(rows, "\n"))
	}
	for label, value := range map[string]string{"Account": "  signed out", "Capabilities": "  not yet", "Files": "  ~/.local/state"} {
		i := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(strings.Trim(r, "│ "), label) })
		if i < 0 || !strings.Contains(rows[i+1], value) || strings.TrimSpace(strings.Trim(rows[i], "│")) != label {
			t.Errorf("narrow: %s's value is not under it:\n%s", label, strings.Join(rows, "\n"))
		}
	}
	feed(m, serverMsg{0, client.ServerChanged{Server: panelFrame}})
	keys(m, "tab", "g")
	rows = strings.Split(panelText(m), "\n")
	i = slices.IndexFunc(rows, func(r string) bool { return strings.TrimSpace(strings.Trim(r, "│")) == "Description" })
	if i < 0 || !strings.HasPrefix(strings.TrimLeft(rows[i+1], "│"), "   A friendly place") {
		t.Errorf("narrow: the description is not under its label:\n%s", strings.Join(rows, "\n"))
	}
}

// C8: an address with a query shows without it in the top, the first
// row and the `server:` line.
func TestServerPanelHidesQuery(t *testing.T) {
	m, _ := logShell()
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Apron: 11}}})
	keys(m, "f3")
	s := panelText(m)
	for _, want := range []string{"wss://chat.example/ws", "server: wss://chat.example/ws, apron 11", "chat.example/ws · connecting"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "s3cr3t") || strings.Contains(s, "token") {
		t.Errorf("the query on screen:\n%s", s)
	}
}

// C13, B5: each line is its local time and its text, wrapped under the
// text; a day separator goes before an entry of another day, the first
// entry's included when it is not today's (the user, 2026-12-13).
func TestServerPanelLines(t *testing.T) {
	m, now := logShell()
	m.loc = time.FixedZone("UTC+3", 3*3600)
	feed(m, serverMsg{0, client.Warning{Text: strings.Repeat("word ", 30)}})
	*now = now.Add(24 * time.Hour)
	feed(m, st(client.Connecting))
	keys(m, "f3", "g")
	rows := strings.Split(panelText(m), "\n")
	i := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "12:50:00  warning: word") })
	if i < 0 {
		t.Fatalf("no first line at the local time:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[i+1], "│           word word") {
		t.Errorf("not wrapped under the text: %q", rows[i+1])
	}
	j := slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "12:50:00  connecting") })
	if j < 0 || !strings.Contains(rows[j-1], "─ Today ─") {
		t.Errorf("no day separator before the next day's entry:\n%s", strings.Join(rows, "\n"))
	}
	// The first entry is yesterday's: a separator goes before it too.
	if !strings.Contains(rows[i-1], "─ Yesterday ─") {
		t.Errorf("no separator before the first entry of another day:\n%s", strings.Join(rows, "\n"))
	}
}

// C15, B8, S-M11: every line kind and every row of the top, fed hostile
// text in each server-supplied string, draw no control, escape or bidi
// character, and the marker after the payload is drawn.
func TestServerPanelHostile(t *testing.T) {
	run := func(p string, w int) *Shell {
		m := NewShell([]Server{{Address: "wss://evil.example/" + p + "END?token=" + p, Session: &client.Session{}}}, Options{})
		m.now, m.loc = func() time.Time { return paneNow }, time.UTC
		feed(m, tea.WindowSizeMsg{Width: w, Height: 120})
		for _, ev := range hostileEvents(p + "END") {
			feed(m, ev)
		}
		// C9 (slice M2.4e3): the description and a capability too.
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: p + "END", Apron: 11, Agent: p + "END",
			Description: "*" + p + "END*", Capabilities: []string{p + "END"}}}})
		// The events end signed out, which clears the Account row: the
		// account's user_id comes from a sign-in after them.
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: p + "END"}, Scheme: "token"}})
		keys(m, "f3", "g")
		return m
	}
	for _, w := range []int{100, 44} {
		plain := screen(run("plain", w))
		m := run(hostile.All, w)
		s := screen(m)
		hostile.Check(t, "server panel "+strconv.Itoa(w), s, hostile.Styles(plain))
		text := ansi.Strip(s)
		for _, want := range []string{"Title", "Protocol", "Account", "Capabilities", "server: ", "signed in as @", "identity changed: now @", "warning: ", "history unavailable: ", "signed out: ", "disconnected: "} {
			row := screenRow(m, want)
			if row == "" || !strings.Contains(row, "END") && !strings.Contains(nextRow(text, row), "END") {
				t.Errorf("%d: %q: the marker is not drawn: %q", w, want, row)
			}
		}
		// The description wraps over more rows: the marker is on one of
		// them, before the Protocol row.
		i, j := strings.Index(text, "Description"), strings.Index(text, "Protocol")
		if i < 0 || j <= i {
			t.Errorf("%d: no Description row before the Protocol row (%d, %d):\n%s", w, i, j, text)
			continue
		}
		if desc := text[i:j]; !strings.Contains(strings.ReplaceAll(desc, "│", ""), "END") {
			t.Errorf("%d: the description's marker is not drawn:\n%s", w, desc)
		}
		if strings.Contains(text, "token=") {
			t.Errorf("%d: the query on screen", w)
		}
	}
}

// nextRow is the row after row in text.
func nextRow(text, row string) string {
	rows := strings.Split(text, "\n")
	if i := slices.Index(rows, row); i >= 0 && i+1 < len(rows) {
		return rows[i+1]
	}
	return ""
}

// C16, B9: the room under the open panel is not read.
func TestServerPanelNotRead(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	m.chosen = true
	keys(m, "f3")
	if m.inView() {
		t.Error("the room is in view, and read, under the panel")
	}
	keys(m, "esc")
	if !m.inView() {
		t.Error("the room is not in view after the panel closed")
	}
}

// C17, B10: at the log's end the panel follows new entries; scrolled up,
// the same lines stay on screen, also when the ring drops its oldest.
func TestServerPanelFollows(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	for i := range 60 {
		feed(m, serverMsg{0, client.Warning{Text: fmt.Sprint("early ", i)}})
	}
	keys(m, "f3")
	feed(m, serverMsg{0, client.Warning{Text: "newest"}})
	if s := panelText(m); !strings.Contains(s, "warning: newest") {
		t.Errorf("at the end, the new entry is not on screen:\n%s", s)
	}
	keys(m, "k", "k", "k")
	before := panelBody(m)
	feed(m, serverMsg{0, client.Warning{Text: "newer"}})
	if got := panelBody(m); got != before {
		t.Errorf("scrolled up, the page moved:\n%s\nwas:\n%s", got, before)
	}
	// The ring drops the entries before the page, and some after.
	n := len(m.servers[0].log.entries)
	for i := range logMax - n + 3 {
		feed(m, serverMsg{0, client.Warning{Text: fmt.Sprint("filler ", i)}})
	}
	if m.servers[0].log.dropped != 3 {
		t.Fatalf("dropped %d", m.servers[0].log.dropped)
	}
	if got := panelBody(m); got != before {
		t.Errorf("after the ring dropped entries, the page moved:\n%s\nwas:\n%s", got, before)
	}
	// The entry it kept dropped: the page starts at the oldest entry.
	for i := range logMax {
		feed(m, serverMsg{0, client.Warning{Text: fmt.Sprint("more ", i)}})
	}
	if got := strings.Split(panelBody(m), "\n")[0]; !strings.Contains(got, "warning: more 0 ") {
		t.Errorf("after its entry dropped, the page starts at %q", got)
	}
}

// panelBody is the page of the open panel as drawn, without its first
// row and its keys.
func panelBody(m *Shell) string {
	g := m.panelGeom(m.width, m.height)
	rows := strings.Split(panelText(m), "\n")
	var out []string
	for _, r := range rows[g.row0+2 : g.row0+g.rows-1] {
		out = append(out, string([]rune(r)[g.col:g.col+g.inner]))
	}
	return strings.Join(out, "\n")
}

// wrapSafe: no line wider than the width, but a single cluster wider than
// it; every character kept, in order; with words longer than the width,
// width 1, and wide runes.
func TestWrapSafeProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	parts := []string{"a", "word", "longerwordthanmost", " ", " ", "漢", "字字", "é", "🙂", "x"}
	for range 3000 {
		var b strings.Builder
		for range r.IntN(30) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		in := sanitize.Line(b.String())
		w := r.IntN(25) + 1
		if r.IntN(10) == 0 {
			w = r.IntN(3) - 1 // 1 and below
		}
		lines := wrapSafe(in, w)
		var got strings.Builder
		for _, l := range lines {
			n := 0
			sanitize.Clusters(l.String(), func(string, int) bool { n++; return true })
			if l.Width() > max(w, 1) && n > 1 {
				t.Fatalf("width %d: %q is %d cells (from %q)", w, l.String(), l.Width(), in.String())
			}
			got.WriteString(l.String())
		}
		if strip := func(s string) string { return strings.ReplaceAll(s, " ", "") }; strip(got.String()) != strip(in.String()) {
			t.Fatalf("width %d: %q from %q", w, got.String(), in.String())
		}
	}
}

// B10 (the code review's C2): scrolled up into an entry with a day
// separator, the page stays put when the ring drops the entry before it,
// which takes that separator away.
func TestServerPanelFollowsDaySep(t *testing.T) {
	m, now := panelShell(Options{}, 100, 30)
	l := &m.servers[0].log
	*l = serverLog{}
	l.add(logEntry{at: now.Add(-24 * time.Hour), text: sanitize.Line("yesterday")})
	long := strings.Repeat("aaaa ", 25) + "MARK " + strings.Repeat("cccc ", 25) + "end"
	l.add(logEntry{at: *now, text: sanitize.Line(long)})
	for i := range logMax - 2 {
		l.add(logEntry{at: *now, text: sanitize.Line(fmt.Sprint("today ", i))})
	}
	keys(m, "f3")
	g := m.panelGeom(m.width, m.height)
	rows, refs := m.panelRows(g.inner)
	maxTop := max(len(rows)-(g.rows-3), 0)
	top := slices.IndexFunc(rows, func(r line) bool { return strings.Contains(ansi.Strip(r.styled(true, false)), "MARK") })
	if top < 0 {
		t.Fatal("no row with MARK")
	}
	m.setPanelTop(top, refs, maxTop)
	before := panelBody(m)
	if !strings.Contains(strings.Split(before, "\n")[0], "MARK") {
		t.Fatalf("the page does not start at MARK:\n%s", before)
	}
	feed(m, serverMsg{0, client.Warning{Text: "newest"}})
	if l.dropped != 1 {
		t.Fatalf("dropped %d", l.dropped)
	}
	if got := panelBody(m); got != before {
		t.Errorf("after the separator went with the dropped entry, the page moved:\n%s\nwas:\n%s", got, before)
	}
}

// B3 (the code review's C9): on a phone the keys row drops whole keys
// from its start, so that `Esc close`, the way out, stays.
func TestServerPanelKeysFit(t *testing.T) {
	m, _ := panelShell(Options{}, 44, 26)
	keys(m, "f3")
	s := panelText(m)
	if !strings.Contains(s, "g top · G end · Tab next · Esc close") || strings.Contains(s, "j/k scroll") {
		t.Errorf("the keys row on a phone:\n%s", s)
	}
}

// The Title row after a server frame without a title, or with nothing
// visible in it: `none`, dim (the user, 2026-12-13, after the code and
// spec reviews' C7, P3); the first row names the address (§3.1).
func TestServerPanelUntitled(t *testing.T) {
	for _, title := range []string{"", "\u200b\u2060"} {
		m, _ := panelShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: title, Apron: 11}}})
		keys(m, "f3", "g")
		g := m.panelGeom(m.width, m.height)
		rows, _ := m.panelRows(g.inner)
		i := slices.IndexFunc(rows, func(r line) bool { return strings.HasPrefix(ansi.Strip(r.styled(true, false)), "Title") })
		if i < 0 {
			t.Fatalf("%q: no Title row", title)
		}
		r := rows[i]
		if got := strings.TrimRight(ansi.Strip(r.styled(true, false)), " "); got != "Title         none" || r[1].st != stFaint {
			t.Errorf("%q: the Title row is %q (style %v)", title, got, r[1].st)
		}
		if s := panelText(m); !strings.Contains(s, "│ chat.example/ws · live") {
			t.Errorf("%q: the first row does not name the address:\n%s", title, s)
		}
	}
}

// N93 with the panel open on another server: the status bar shows the
// panel's server, so the sidebar marks the other servers' errors,
// the current one's among them, and not the panel's.
func TestServerPanelSidebarErrors(t *testing.T) {
	m, _ := panelShell(Options{}, 100, 30)
	m.servers[0].lastErr, m.servers[1].lastErr = "server error: rate limited", "server error: denied"
	keys(m, "f3", "tab")
	if m.panelSrv != 1 {
		t.Fatalf("Tab: server %d", m.panelSrv)
	}
	rows, _, _ := m.sideRows(30)
	var s strings.Builder
	for _, r := range rows {
		for _, g := range r {
			s.WriteString(g.text.String())
		}
		s.WriteString("\n")
	}
	if !strings.Contains(s.String(), "rate limited") || strings.Contains(s.String(), "denied") {
		t.Errorf("the sidebar's server errors with the panel on Home Lab:\n%s", s.String())
	}
}
