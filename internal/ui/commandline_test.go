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
	"github.com/laraande/apron-tui/internal/store"
)

// The command line of slice M4.1a2 (docs/briefs/M4.1a2.md).

// slashShell is a room's shell with draft typed and the line opened from
// selection mode, its clock in the test's hand.
func slashShell(draft string) (*Shell, *outbox, *time.Time) {
	m, s := outShell(Options{}, 100, 30)
	now := manual(m)
	keys(m, typed(draft)...)
	keys(m, "esc", "/")
	return m, s, now
}

// upd runs one update, for what a test changed by hand.
func upd(m *Shell) { m.Update(struct{}{}) }

// altKey is Alt with code, or with a letter.
func altKey(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: tea.ModAlt} }

var ctrlU = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}

// bareShell is a shell with a server's own row and no room.
func bareShell(o Options, w, h int) *Shell {
	m := NewShell(oneServer(), o)
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m.now, m.loc = func() time.Time { return now }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// C1, C2 (B1): the draft with its cursor, reply and popup state comes back
// after Esc and after a run; a command takes its words in the line.
func TestCommandLineKeepsDraft(t *testing.T) {
	for _, end := range []string{"esc", "run"} {
		m, s := outShell(Options{}, 100, 30)
		keys(m, "esc", "r") // a reply
		keys(m, typed("/re half")...)
		cpress(m, "esc") // the popup closed
		keys(m, "left", "left")
		reply, comp := m.reply, m.comp
		keys(m, "shift+up", "/") // Esc would drop the reply
		if m.slash == nil || string(m.draft) != "/" || m.pos() != 1 || m.reply != nil || !m.compShown() || m.top() != modeInput {
			t.Fatalf("%s: draft %q, reply %v, shown %v, stack %s", end, string(m.draft), m.reply, m.compShown(), badges(m))
		}
		if end == "esc" {
			cpress(m, "esc")
		} else {
			keys(m, typed("mouse")...)
			cpress(m, "enter")
		}
		if m.slash != nil || string(m.draft) != "/re half" || m.back != 2 || m.reply != reply || m.comp.closed != comp.closed || m.compShown() {
			t.Errorf("%s: draft %q, back %d, reply %v, closed %v", end, string(m.draft), m.back, m.reply != nil, m.comp.closed)
		}
		if len(s.posts) != 0 {
			t.Errorf("%s: sent %q", end, s.texts())
		}
	}
	m, _, _ := slashShell("hello")
	keys(m, typed("statu")...)
	cpress(m, "enter")
	if string(m.draft) != "/status " || m.slash == nil {
		t.Fatalf("draft %q", string(m.draft))
	}
	m, s, _ := slashShell("hello")
	keys(m, typed("kick")...)
	keys(m, " ")
	keys(m, typed("bob")...)
	cpress(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/kick bob"}) || m.slash != nil || string(m.draft) != "hello" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("commands %q, draft %q, stack %s", s.cmdTexts(), string(m.draft), badges(m))
	}
}

// C3 (B2): where the line opens, and where `/` does not open it.
func TestCommandLineOpens(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	if m.slash == nil {
		t.Fatal("not with an empty draft")
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "left", "g", "/")
	if m.slash == nil {
		t.Fatal("not from the room list's heading")
	}
	m = bareShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	if m.slash == nil || m.viewRoom(m.cur) != nil {
		t.Fatal("not with no room")
	}
	m, _, _ = readingShell(t, Options{}, 100, 30)
	keys(m, "esc", "/")
	if m.slash == nil || !m.reading() {
		t.Fatal("not in a room open to read")
	}
	m, _, _ = editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "shift+up", "/")
	if m.slash != nil || noteText(m) != "finish or Esc the edit first" {
		t.Errorf("edit: %q", noteText(m))
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "t")
	m.enterSelect()
	keys(m, "/")
	if m.edit == nil || m.slash != nil || noteText(m) != "finish or Esc the thread title first" {
		t.Errorf("title: %q", noteText(m))
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "?", "/")
	if m.slash != nil || !m.filtering {
		t.Error("the help's / no longer filters")
	}
	// Alt+/ is Esc, then /.
	alt := tea.KeyPressMsg{Code: '/', Mod: tea.ModAlt}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, typed("hi")...)
	feed(m, alt)
	if m.slash == nil || string(m.slash.aside.text.draft) != "hi" {
		t.Error("Alt+/ on a plain draft did not open the line")
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "r")
	feed(m, alt)
	if m.slash != nil || m.reply != nil || string(m.draft) != "/" {
		t.Errorf("Alt+/ with a reply: draft %q", string(m.draft))
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "#")
	feed(m, alt)
	if m.slash != nil || string(m.draft) != "#/" {
		t.Errorf("Alt+/ with a popup: draft %q", string(m.draft))
	}
}

// C4 (B3): what works on a `/` draft works on the line, and no typing
// notice is sent.
func TestCommandLineIsASlashDraft(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	var typings []string
	m.setTyping = func(_ int, room string) { typings = append(typings, room) }
	keys(m, "esc", "/")
	keys(m, typed("kick #o")...)
	if set := m.compSet(); set.kind != kindRoom || !m.compShown() {
		t.Fatalf("kind %q", set.kind)
	}
	cpress(m, "enter")
	if string(m.draft) != "/kick #ops " {
		t.Fatalf("draft %q", string(m.draft))
	}
	feed(m, tea.PasteMsg{Content: "now"})
	if string(m.draft) != "/kick #ops now" {
		t.Fatalf("pasted: draft %q", string(m.draft))
	}
	cpress(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/kick #ops now"}) || !slices.Equal(m.historyHere(), []string{"/kick #ops now"}) {
		t.Fatalf("commands %q, history %q", s.cmdTexts(), m.historyHere())
	}
	keys(m, "/", "ctrl+r")
	if m.top() != modeHistory {
		t.Fatal("no history popup")
	}
	cpress(m, "enter")
	if string(m.draft) != "/kick #ops now" || m.slash == nil {
		t.Errorf("recalled %q", string(m.draft))
	}
	if len(typings) != 0 {
		t.Errorf("typing notices %q", typings)
	}
	// An `@` word: the first Esc closes its list only, Tab opens it again.
	m, s = atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, "esc", "/")
	keys(m, typed("kick @ali")...)
	if set := m.compSet(); set.kind != kindPerson || !m.compShown() {
		t.Fatalf("@: kind %q, shown %v", set.kind, m.compShown())
	}
	cpress(m, "esc")
	if m.slash == nil || m.compShown() || string(m.draft) != "/kick @ali" {
		t.Errorf("@, Esc: draft %q, shown %v", string(m.draft), m.compShown())
	}
	cpress(m, "tab", "enter")
	if string(m.draft) != "/kick @alice " || m.slash == nil || len(s.cmds) != 0 {
		t.Errorf("@: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
}

// C5 (B4): the ways the line ends.
func TestCommandLineEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
	}{
		{"esc", func(m *Shell) { cpress(m, "esc") }},
		{"esc, list closed", func(m *Shell) { m.comp.closed = true; cpress(m, "esc") }},
		{"backspace", func(m *Shell) { keys(m, "backspace") }},
		{"ctrl+u", func(m *Shell) { feed(m, ctrlU) }},
	} {
		m, _, _ := slashShell("keep")
		tc.do(m)
		if m.slash != nil || string(m.draft) != "keep" || badges(m) != "WRITE>MESSAGES" || !m.ranAt.IsZero() {
			t.Errorf("%s: draft %q, stack %s", tc.name, string(m.draft), badges(m))
		}
	}
	m, _, _ := slashShell("keep")
	keys(m, typed("kick #")...)
	if !m.compShown() {
		t.Fatal("no # list")
	}
	cpress(m, "esc")
	if m.slash == nil || m.compShown() {
		t.Error("the first Esc closes the # list alone")
	}
	cpress(m, "esc")
	if m.slash != nil {
		t.Error("the second Esc ends the line")
	}
}

// C6 (B5): the line never sends a message.
func TestCommandLineSendsNoMessage(t *testing.T) {
	for _, text := range []string{"status", "//x", "a message", "  "} {
		m, s, _ := slashShell("keep")
		m.draft, m.back = []rune(text), 0
		upd(m)
		cpress(m, "enter")
		if noteText(m) != "a command starts with one /" || string(m.draft) != text || len(s.posts)+len(s.cmds) != 0 {
			t.Errorf("%q: %q, draft %q", text, noteText(m), string(m.draft))
		}
	}
	m, s, _ := slashShell("keep")
	m.comp.closed = true
	cpress(m, "enter")
	if string(m.draft) != "/" || len(s.posts)+len(s.cmds) != 0 || m.notice != nil {
		t.Errorf("/ alone: draft %q, %q", string(m.draft), noteText(m))
	}
}

// C7 (B6): which rows run with one Enter.
func TestListEnterRunsOrChooses(t *testing.T) {
	want := []string{"/keys", "/help", "/prefs", "/notify test", "/log", "/members", "/mouse", "/reconnect", "/refresh", "/unmute", "/read", "/read all"}
	var got []string
	for _, r := range compCommands() {
		if r.atOnce {
			got = append(got, r.name)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("at once %q, want %q", got, want)
	}
	for i, r := range compCommands() {
		m, s, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		for range i {
			cpress(m, "down")
		}
		cpress(m, "enter")
		chosen := string(m.draft) == r.name+" "
		if chosen == r.atOnce || r.atOnce && string(m.draft) == r.name && m.notice == nil {
			t.Errorf("%s: draft %q, at once %v, sent %q", r.name, string(m.draft), r.atOnce, s.cmdTexts())
		}
	}
	// A server's row only puts its name in.
	m, s, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, sc("embed", "", "x"))
	keys(m, typed("emb")...)
	cpress(m, "enter")
	if string(m.draft) != "/embed " || len(s.cmds) != 0 {
		t.Errorf("server row: draft %q", string(m.draft))
	}
	// /refresh's row runs it at one Enter, and a second Enter within 500 ms
	// does nothing (M4.1e1, B10).
	r, sent, rec := readingShell(t, Options{}, 100, 30)
	rec.reads = nil
	keys(r, typed("/ref")...)
	cpress(r, "enter")
	cpress(r, "enter")
	if len(rec.reads) != 1 || len(r.draft) != 0 || len(sent.cmds)+len(sent.posts) != 0 || noteText(r) != readingAgain {
		t.Errorf("/refresh: reads %v, draft %q, bar %q", rec.reads, string(r.draft), noteText(r))
	}
}

// C8 (B7): the same in an empty input.
func TestListEnterInAnEmptyInput(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, typed("/ke")...)
	cpress(m, "enter")
	if m.top() != modeHelp || len(m.draft) != 0 {
		t.Errorf("stack %s, draft %q", badges(m), string(m.draft))
	}
	m, _ = outShell(Options{}, 100, 30)
	m.draft = []rune("/ke and")
	m.setPos(3)
	upd(m)
	cpress(m, "enter")
	if string(m.draft) != "/keys  and" || m.top() != modeInput {
		t.Errorf("text after the cursor: draft %q", string(m.draft))
	}
	m, _, _ = readingShell(t, Options{}, 100, 30)
	keys(m, typed("/unm")...)
	cpress(m, "enter")
	if string(m.draft) != "/unmute" || m.notice == nil || m.compShown() || !m.ranAt.IsZero() {
		t.Errorf("refused: draft %q, shown %v", string(m.draft), m.compShown())
	}
	// A refused /reconnect: chosen in an empty input's list, and in the
	// command line chosen and typed in full.
	for _, line := range []string{"/rec", "esc /rec", "esc /reconnect"} {
		m, _, got := reconnectShell(t, false)
		text, inLine := strings.CutPrefix(line, "esc ")
		if inLine {
			keys(m, "esc")
		}
		keys(m, typed(text)...)
		if !m.compShown() {
			t.Fatalf("%s: no list", line)
		}
		cpress(m, "enter")
		if string(m.draft) != "/reconnect" || noteText(m) != "no server is waiting to reconnect" || m.compShown() || len(*got) != 0 || !m.ranAt.IsZero() {
			t.Errorf("%s refused: draft %q, bar %q, shown %v", line, string(m.draft), noteText(m), m.compShown())
		}
	}
}

// N116 (M4.1a2, B6): a strict start of the name of a command that takes no
// words runs it on Enter, as its name in full does: /reconnect and /refresh
// here, and /help and /unmute as the server's own commands where it has
// those.
func TestN116_StartOfNoWordsCommandRuns(t *testing.T) {
	m, s, got := reconnectShell(t, true)
	keys(m, typed("/rec")...)
	cpress(m, "enter")
	if len(*got) == 0 || len(m.draft) != 0 || len(s.cmds) != 0 {
		t.Errorf("/rec: asked %v, draft %q, commands %q", *got, string(m.draft), s.cmdTexts())
	}
	m, s, rec := refreshShell(t) // M4.1e1, B10
	keys(m, typed("/ref")...)
	cpress(m, "enter")
	if len(rec.reads) != 1 || len(m.draft) != 0 || len(s.cmds) != 0 {
		t.Errorf("/ref: reads %v, draft %q, commands %q", rec.reads, string(m.draft), s.cmdTexts())
	}
	for _, tc := range []struct {
		start, sent string
		caps        []string
	}{
		{"/he", "/help", []string{"command", "status"}},
		{"/unm", "/unmute", []string{"command"}},
	} {
		m, s := outShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", tc.caps...)
		keys(m, typed(tc.start)...)
		cpress(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{tc.sent}) || len(m.draft) != 0 {
			t.Errorf("%s: commands %q, draft %q", tc.start, s.cmdTexts(), string(m.draft))
		}
	}
}

// C9 (B8): a second Enter does nothing for settleTime after a command ran.
func TestSecondEnterAfterRun(t *testing.T) {
	for _, from := range []string{"rooms", "selection"} {
		m, _ := outShell(Options{}, 100, 30)
		now := manual(m)
		keys(m, "esc")
		if from == "rooms" {
			keys(m, "left", "down")
		}
		keys(m, "/")
		keys(m, typed("mouse")...)
		cpress(m, "enter")
		cur, stack := m.cur, badges(m)
		cpress(m, "enter")
		if m.cur != cur || badges(m) != stack {
			t.Errorf("%s: a second Enter acted: stack %s", from, badges(m))
		}
		if from == "rooms" {
			*now = now.Add(settleTime)
			cpress(m, "enter")
			if m.cur == cur {
				t.Error("rooms: Enter after the wait does nothing")
			}
		}
	}
	// An empty input with a server to sign in to.
	m := NewShell(oneServer(), Options{})
	now := manual(m)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.signInTarget() < 0 {
		t.Fatal("no server to sign in to")
	}
	keys(m, typed("/mou")...)
	cpress(m, "enter")
	if len(m.draft) != 0 {
		t.Fatalf("draft %q", string(m.draft))
	}
	cpress(m, "enter", "ctrl+j")
	if m.signing || len(m.draft) != 0 {
		t.Errorf("signing %v, draft %q", m.signing, string(m.draft))
	}
	*now = now.Add(settleTime)
	if !m.enterWaits() || m.within(m.ranAt, settleTime) {
		t.Error("Enter still waits")
	}
	// After your Esc, at once.
	m2, _, _ := slashShell("")
	cpress(m2, "esc")
	if !m2.ranAt.IsZero() {
		t.Error("Esc made Enter wait")
	}
	// n waits settleTime, d discardWait.
	m3, _, now3 := slashShell("")
	keys(m3, typed("mouse")...)
	cpress(m3, "enter")
	if !m3.justClosed() || !m3.within(m3.closedAt, discardWait) {
		t.Error("n and d do not wait")
	}
	*now3 = now3.Add(discardWait)
	if m3.within(m3.closedAt, discardWait) {
		t.Error("d waits for ever")
	}
}

// C10, C12 (B9, B10): from the room list with another row under the
// cursor, the command acts on the room in view, which the bar names.
func TestCommandLineActsOnTheRoomInView(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	srvFrame(m, 0, "Example Chat", "rooms")
	var mutes []string
	m.setMute = func(_ int, room string, _ client.Mute) bool { mutes = append(mutes, room); return true }
	keys(m, "esc", "left", "down", "/")
	if m.cur.id != "general" || barRow(m) != "command in "+m.roomName(0, "general").String()+" (Esc cancels)" {
		t.Fatalf("room %q, bar %q", m.cur.id, barRow(m))
	}
	srvFrame(m, 0, "Example Chat", "rooms", "status")
	keys(m, typed("mute")...)
	cpress(m, "enter")
	if !slices.Equal(mutes, []string{"general"}) {
		t.Errorf("muted %q", mutes)
	}
}

// C11 (B9): the view going to another room drops the line, and the draft
// stays with its room.
func TestCommandLineDroppedOnMove(t *testing.T) {
	m, _, _ := slashShell("mine")
	m.comp.closed = true
	feed(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.slash != nil || m.cur.id == "general" || len(m.draft) != 0 || string(m.drafts[roomRef{0, "general"}].text.draft) != "mine" || m.notice != nil {
		t.Errorf("by a key: slash %v, draft %q, %q", m.slash != nil, string(m.draft), noteText(m))
	}
	// By a key with more than `/` typed: no words, and the reply stays with
	// its room.
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "r")
	keys(m, typed("mine")...)
	reply, ref := m.reply, m.cur
	keys(m, "shift+up", "/")
	keys(m, typed("me")...)
	m.comp.closed = true
	feed(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if d := m.drafts[ref]; reply == nil || m.slash != nil || m.cur == ref || m.notice != nil || m.reply != nil || string(d.text.draft) != "mine" || d.reply != reply {
		t.Errorf("by a key, more typed: room %v, %q, parked %q, its reply %v", m.cur, noteText(m), string(d.text.draft), d.reply != nil)
	}
	for _, typedMore := range []string{"", "me"} {
		m, _ = outShell(Options{}, 100, 30)
		keys(m, "esc", "r")
		keys(m, typed("mine")...)
		reply := m.reply
		keys(m, "shift+up", "/")
		keys(m, typed(typedMore)...)
		name := m.roomName(0, "general").String()
		feed(m, roomsLeave(0, "general"))
		want := ""
		if typedMore != "" {
			want = "your command in " + name + " ended, not run"
		}
		if d := m.drafts[roomRef{0, "general"}]; m.slash != nil || noteText(m) != want || string(d.text.draft) != "mine" || reply == nil || d.reply != reply {
			t.Errorf("room gone, %q: slash %v, %q", typedMore, m.slash != nil, noteText(m))
		}
	}
	// From a placeholder pane the draft goes with the view, the line not.
	m = bareShell(Options{}, 100, 30)
	keys(m, typed("typed")...)
	keys(m, "esc", "/")
	feed(m, listOne("general"))
	if m.slash != nil || m.cur.id != "general" || string(m.draft) != "typed" {
		t.Errorf("placeholder: room %q, draft %q", m.cur.id, string(m.draft))
	}
}

func listOne(id string) serverMsg {
	return serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: id, Title: id, Tracked: true}}}}
}

// C13 (B10): a hostile name in the bar is drawn clean.
func TestCommandLineBarSanitizes(t *testing.T) {
	m := bareShell(Options{}, 100, 30)
	srvFrame(m, 0, "Evil\x1b]0;pwned\x07\u202eChat\x1b[2J", "rooms")
	keys(m, "esc", "/")
	bar := barRow(m)
	if strings.ContainsAny(bar, "\x1b\x07\u202e") || strings.Contains(bar, "pwned") || bar != "command for EvilChat (Esc cancels)" {
		t.Errorf("bar %q", bar)
	}
	m, _ = outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "a\x1b[2J\u202eEND", Tracked: true}}}})
	keys(m, "esc", "/")
	bar = barRow(m)
	if strings.ContainsAny(bar, "\x1b\u202e") || !strings.Contains(bar, "END (Esc cancels)") {
		t.Errorf("bar %q", bar)
	}
}

// C12, C22 (B10, B17).
func TestCommandLineGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		list bool
	}{
		{"list100", 100, 14, true},
		{"nolist100", 100, 14, false},
		{"narrow40", 40, 14, true},
		{"rows4", 72, 4, true},
		{"server", 72, 12, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(Options{}, tc.w, tc.h)
			if tc.name == "server" {
				m = bareShell(Options{}, tc.w, tc.h)
			}
			keys(m, "esc", "/")
			if !tc.list {
				m.comp.closed = true
			}
			if tc.name == "rows4" && m.compShown() {
				t.Error("a list with no row for it")
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
	m, _, _ := slashShell("")
	srvFrame(m, 0, "Example Chat", "rooms")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "renamed", Tracked: true}}}})
	if got := barRow(m); got != "command in #renamed (Esc cancels)" {
		t.Errorf("after a rename: %q", got)
	}
}

// C14 (B11): the mode after the line.
func TestCommandLineReturns(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "esc", "k")
	sel := m.pv.sel
	keys(m, "/")
	cpress(m, "esc")
	if badges(m) != "WRITE>MESSAGES" || m.pv.sel != sel {
		t.Errorf("selection: stack %s, row %v want %v", badges(m), m.pv.sel, sel)
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "left", "down")
	cursor := m.cursor
	keys(m, "/")
	cpress(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != cursor {
		t.Errorf("rooms: stack %s, cursor %v", badges(m), m.cursor)
	}
	// The cursor's row went: the room in view's.
	keys(m, "/")
	feed(m, roomsLeave(0, cursor.id))
	cpress(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" || m.cursor != m.cur {
		t.Errorf("row gone: stack %s, cursor %v", badges(m), m.cursor)
	}
	// The help from the line: Esc there goes back.
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "left", "/")
	keys(m, typed("keys")...)
	cpress(m, "enter")
	if m.top() != modeHelp {
		t.Fatalf("stack %s", badges(m))
	}
	cpress(m, "esc")
	if badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("after the help: %s", badges(m))
	}
	// The sidebar went.
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	keys(m, "/")
	feed(m, tea.WindowSizeMsg{Width: 40, Height: 30})
	cpress(m, "esc")
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("no sidebar: %s", badges(m))
	}
	// Under selection mode the row the user is on stays.
	m, _, _ = slashShell("")
	keys(m, "shift+up", "k")
	sel = m.pv.sel
	stack := badges(m)
	feed(m, ctrlU) // nothing in selection mode
	m.draft = nil
	upd(m)
	if badges(m) != stack || m.pv.sel != sel || m.slash != nil {
		t.Errorf("under selection: stack %s, row %v", badges(m), m.pv.sel)
	}
}

// C14 (B11): /join of a joined room goes to the input; a /join or /create
// that waits leaves selection mode in place of the room list.
func TestCommandLineReturnsAfterFollow(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	keys(m, "esc", "left", "/")
	other := m.order[1].ref
	m.draft = []rune("/join " + other.id)
	m.comp.closed = true
	upd(m)
	cpress(m, "enter")
	if m.cur != other || badges(m) != "WRITE" || m.slash != nil {
		t.Errorf("joined room: room %v, stack %s", m.cur, badges(m))
	}
	m, _, rec := joinShell(Options{}, 100, 30)
	keys(m, "esc", "left", "/")
	m.draft, m.comp.closed = []rune("/join lab"), true
	upd(m)
	cpress(m, "enter")
	if len(rec.rooms) != 1 || badges(m) != "WRITE>MESSAGES" || m.slash != nil {
		t.Errorf("waiting join: %v, stack %s", rec.rooms, badges(m))
	}
	// Its room opens once it is joined, and so does one /create makes.
	feed(m, joinEnd(401, "lab", nil), roomsPut(0, client.Room{ID: "lab", Title: "Lab"}), outboxOf())
	if m.cur != (roomRef{0, "lab"}) || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("joined: room %v, stack %s", m.cur, badges(m))
	}
	m, _, made := createShell(Options{}, 100, 30)
	keys(m, "esc", "left", "/")
	joinLineRun(m, "/create vault")
	if len(made.rooms) != 1 || badges(m) != "WRITE>MESSAGES" || m.slash != nil {
		t.Fatalf("waiting create: %v, stack %s", made.rooms, badges(m))
	}
	feed(m, outboxOf(createEntry(501, "vault", false, client.Queued)))
	feed(m, roomsPut(0, vaultRoom), createEnd(501, "vault", nil), outboxOf())
	openedVault(t, m)
	if badges(m) != "WRITE>MESSAGES" {
		t.Errorf("created: stack %s", badges(m))
	}
}

// C14 (B11): the selection you moved is still yours after the line: a read
// state that comes then takes neither the row nor the side a gap loads from
// (found by the code review).
func TestCommandLineKeepsMovedSelection(t *testing.T) {
	for _, line := range []bool{false, true} {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, "esc", "k")
		sel, side, up := m.pv.sel, m.pv.side, m.pv.up
		if !m.pv.moved || side != client.FromBelow || !up {
			t.Fatalf("not moved: %+v", m.pv)
		}
		if line {
			keys(m, "/")
			cpress(m, "esc")
		}
		if m.pv.side != side || m.pv.up != up {
			t.Errorf("line %v: side %v, up %v", line, m.pv.side, m.pv.up)
		}
		feed(m, serverMsg{0, client.Unread{RoomID: "general", R: store.LogID(at(4, 14, 21)), Count: 1}})
		if m.pv.sel != sel {
			t.Errorf("line %v: the read state moved the selection to %+v", line, m.pv.sel)
		}
	}
	// A selection never moved still goes to the first unread message.
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	cpress(m, "esc")
	feed(m, serverMsg{0, client.Unread{RoomID: "general", R: store.LogID(at(4, 14, 0)), Count: 2}})
	if m.pv.sel.id != store.LogID(at(4, 14, 21)) {
		t.Errorf("not moved: selected %+v", m.pv.sel)
	}
}

// C15 (B12): a command of the line has no reply_to.
func TestCommandLineHasNoReply(t *testing.T) {
	for _, line := range []string{"kick bob", "mouse"} {
		m, s := outShell(Options{}, 100, 30)
		keys(m, "esc", "r", "x")
		reply := m.reply
		m.enterSelect()
		keys(m, "/")
		m.draft, m.comp.closed = []rune("/"+line), true
		upd(m)
		cpress(m, "enter")
		for _, c := range s.cmds {
			if c.ReplyTo != "" {
				t.Errorf("reply_to %q", c.ReplyTo)
			}
		}
		if m.reply != reply || string(m.draft) != "x" {
			t.Errorf("%s: reply %v, draft %q", line, m.reply != nil, string(m.draft))
		}
	}
}

// C16 (B13): a join or an add that finishes late takes its own text only.
func TestCommandLineLateEnd(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	w := joinWait{ref: m.cur, text: "/join lab"}
	keys(m, "esc", "/")
	m.draft = []rune("/join lab")
	m.openHelp()
	upd(m)
	m.joinAccepted(w)
	upd(m)
	if m.slash != nil || badges(m) != "WRITE>MESSAGES>HELP" {
		t.Errorf("under an overlay: stack %s", badges(m))
	}
	// After Esc another draft stays.
	m, _, _ = slashShell("other")
	cpress(m, "esc")
	m.joinAccepted(w)
	if string(m.draft) != "other" {
		t.Errorf("draft %q", string(m.draft))
	}
	// A draft set aside that holds the text is cleared.
	m, _, _ = slashShell("/join lab")
	m.joinAccepted(w)
	cpress(m, "esc")
	if len(m.draft) != 0 {
		t.Errorf("aside: %q", string(m.draft))
	}
	// A line in another room stays.
	m, _, _ = slashShell("")
	m.draft = []rune("/join lab")
	m.joinAccepted(joinWait{ref: roomRef{0, "elsewhere"}, text: "/join lab"})
	if string(m.draft) != "/join lab" || m.slash == nil {
		t.Errorf("another room: %q", string(m.draft))
	}
	// /add-server.
	m, _, _ = slashShell("x")
	add := &addLine{text: "/add-server wss://x.example", at: m.draftAt}
	m.draft = []rune(add.text)
	m.addDone(add, -1, SignInOutcome{})
	upd(m)
	if m.slash != nil || string(m.draft) != "x" {
		t.Errorf("add-server: %q", string(m.draft))
	}
}

// C17 (B13): /leave, /invite and /remove keep the room's draft and reply.
func TestCommandLineLeaveKeepsDraft(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	keys(m, "esc", "r")
	keys(m, typed("keep")...)
	reply := m.reply
	m.enterSelect()
	keys(m, "/")
	m.draft, m.comp.closed = []rune("/leave"), true
	upd(m)
	cpress(m, "enter")
	if len(rec.rooms) != 1 || string(m.draft) != "keep" || m.reply != reply || m.slash != nil {
		t.Errorf("leave: %v, draft %q", rec.rooms, string(m.draft))
	}
	for _, line := range []string{"/invite @bob", "/remove @bob"} {
		m, _, rec := inviteShell(Options{}, 100, 30)
		keys(m, "esc", "r")
		keys(m, typed("keep")...)
		reply := m.reply
		keys(m, "shift+up", "/")
		joinLineRun(m, line)
		if m.top() == modeConfirm {
			keys(m, "y")
		}
		if len(rec.rec) != 1 || string(m.draft) != "keep" || reply == nil || m.reply != reply || m.slash != nil {
			t.Errorf("%s: %v, draft %q, reply %v, stack %s", line, rec.rec, string(m.draft), m.reply != nil, badges(m))
		}
	}
	// The yes after the view moved, and after it moved and came back.
	for _, back := range []bool{false, true} {
		m, _, _ = leaveShell(Options{}, 100, 30)
		keys(m, "esc", "r")
		keys(m, typed("keep")...)
		ref, reply := m.cur, m.reply
		keys(m, "shift+up", "/")
		m.draft, m.comp.closed = []rune("/leave"), true
		upd(m)
		m.step(1)
		upd(m)
		if back {
			m.goTo(ref)
			upd(m)
		}
		m.queueLeave(0, "general", m.roomName(0, "general"), "/leave")
		got, gotReply := string(m.drafts[ref].text.draft), m.drafts[ref].reply
		if back {
			got, gotReply = string(m.draft), m.reply
		}
		if got != "keep" || reply == nil || gotReply != reply {
			t.Errorf("back %v: draft %q, reply %v", back, got, gotReply != nil)
		}
	}
	// A thread's link goes with the room.
	m, _, _ = leaveShell(Options{}, 100, 30)
	m.reply = &replyDraft{link: true}
	m.enterSelect()
	keys(m, "/")
	m.queueLeave(0, "general", m.roomName(0, "general"), "/leave")
	cpress(m, "esc")
	if m.reply != nil {
		t.Error("the link stays")
	}
}

// C18 (B14): a late failure goes to the draft set aside, never the line.
func TestCommandLineLateFailure(t *testing.T) {
	bad := &proto.Error{Code: proto.CodeDenied, Message: "no"}
	for _, aside := range []string{"", "full"} {
		m, s := outShell(Options{}, 100, 30)
		enterLine(m, "/kick bob")
		keys(m, typed(aside)...)
		m.enterSelect()
		keys(m, "/")
		feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: s.cmds[0], Err: bad}}}})
		if string(m.draft) != "/" {
			t.Errorf("%q: line %q", aside, string(m.draft))
		}
		cpress(m, "esc")
		want := aside
		if aside == "" {
			want = "/kick bob"
		}
		if string(m.draft) != want {
			t.Errorf("%q: draft %q", aside, string(m.draft))
		}
	}
	// A new thread's link is left out, also with the line's text just gone.
	for _, text := range []string{"/", ""} {
		m, _, _ := slashShell("")
		m.draft = []rune(text)
		m.parkLink(m.cur, &replyDraft{link: true})
		if m.reply != nil || m.slash.aside.reply != nil {
			t.Errorf("%q: a link under the line", text)
		}
	}
}

// C19 (B15): selection mode over the line.
func TestCommandLineSelectionOver(t *testing.T) {
	for _, back := range []string{"/", "i", "esc"} {
		m, _, _ := slashShell("keep")
		cpress(m, "esc")
		keys(m, "i", "esc", "/")
		m.comp.closed = true
		feed(m, wheel(tea.MouseWheelUp))
		if badges(m) != "WRITE>MESSAGES" || m.slash == nil || string(m.draft) != "/" {
			t.Fatalf("wheel: stack %s", badges(m))
		}
		for _, k := range []string{"r", "e", "t"} {
			keys(m, k)
			if noteText(m) != "finish or Esc the command first" || badges(m) != "WRITE>MESSAGES" {
				t.Errorf("%s: %q", k, noteText(m))
			}
		}
		keys(m, back)
		if badges(m) != "WRITE" || m.slash == nil || string(m.draft) != "/" {
			t.Errorf("%s: stack %s, draft %q", back, badges(m), string(m.draft))
		}
	}
}

// C20 (B16): opening the line and Esc on it end a follow.
func TestCommandLineEndsFollow(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "esc")
	m.following = true
	keys(m, "/")
	if m.following {
		t.Error("open")
	}
	m.following = true
	cpress(m, "esc")
	if m.following {
		t.Error("Esc")
	}
}

// C21 (B4, B11): a question's no keeps the text, its yes ends the line.
func TestCommandLineQuestions(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "esc", "left", "/")
	keys(m, typed("quit")...)
	cpress(m, "enter")
	if m.top() != modeConfirm || m.slash != nil {
		t.Fatalf("stack %s", badges(m))
	}
	keys(m, "n")
	if badges(m) != "WRITE>MESSAGES>ROOMS" {
		t.Errorf("after no: %s", badges(m))
	}
	m, _, _ = leaveShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Private: true, Tracked: true}}}})
	keys(m, "esc", "/")
	keys(m, typed("leave")...)
	if !m.compShown() {
		t.Fatal("no list")
	}
	cpress(m, "enter")
	if m.top() != modeConfirm {
		t.Fatalf("no question: %s", badges(m))
	}
	keys(m, "n")
	if m.slash == nil || string(m.draft) != "/leave" || m.compShown() {
		t.Errorf("no: draft %q", string(m.draft))
	}
	cpress(m, "enter")
	keys(m, "y")
	if m.slash != nil {
		t.Error("yes left the line")
	}
	m, _, _ = slashShell("keep")
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	if m.slash == nil {
		t.Error("a dropped connection ended the line")
	}
}

// C23 (B18): the list's hint says what Enter does.
func TestCommandListHint(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "/")
	for _, tc := range []struct{ typed, want string }{
		{"ke", "Enter run"}, {"ni", "Enter choose"}, {"nick", "Enter run"},
	} {
		m.draft = []rune("/" + tc.typed)
		m.setPos(len(m.draft))
		m.comp.closed = false
		upd(m)
		if got := statusBar(m); !strings.Contains(got, tc.want) {
			t.Errorf("%q: %q", tc.typed, got)
		}
	}
}

// C30 (B21): what was opened on the line's text goes with it.
func TestCommandLineTakesItsPopups(t *testing.T) {
	m, _, _ := slashShell("keep")
	keys(m, "ctrl+r")
	m.draft = nil
	upd(m)
	if m.slash != nil || slices.Contains(m.stack, modeHistory) || string(m.draft) != "keep" {
		t.Errorf("history: stack %s, draft %q", badges(m), string(m.draft))
	}
	m, _, _ = slashShell("keep")
	feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	if m.top() != modeConfirm {
		t.Fatal("no question")
	}
	m.draft = nil
	upd(m)
	if m.confirm != nil || string(m.draft) != "keep" || noteText(m) != "paste dropped: the command ended" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("paste: draft %q, %q, stack %s", string(m.draft), noteText(m), badges(m))
	}
	// The command that waits is accepted while the paste asks; the room is
	// still there.
	m, _, _ = joinShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	joinLineRun(m, "/join new")
	feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	if m.slash == nil || m.top() != modeConfirm {
		t.Fatalf("no question over the waiting line: stack %s", badges(m))
	}
	askBegins(m)
	feed(m, listing(0, client.NotJoinedRoom{ID: "new", Title: "New", Members: -1}))
	if m.slash != nil || m.confirm != nil || len(m.draft) != 0 || noteText(m) != "paste dropped: the command ended" {
		t.Errorf("join accepted: draft %q, %q, stack %s", string(m.draft), noteText(m), badges(m))
	}
	// The view moves with the room: today's words.
	m, _, _ = slashShell("keep")
	feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	feed(m, roomsLeave(0, "general"))
	if m.slash != nil || m.confirm != nil || noteText(m) != "paste dropped: its room is gone" {
		t.Errorf("room gone: %q, stack %s", noteText(m), badges(m))
	}
}

// C11 (B9): a command that ran and still waits did run, so the line goes
// without the words; a text edited after it ran is not that wait's.
func TestCommandLineDroppedWhileItsCommandWaits(t *testing.T) {
	const ended = "your command in #general ended, not run"
	for _, tc := range []struct {
		name, line, more string
		ended            bool
	}{
		{"join", "/join new", "", false},
		{"join, a space after it", "/join new", " ", false},
		{"join, edited", "/join new", "er", true},
		{"add-server", "/add-server chat2.example", "", false},
		{"add-server, edited", "/add-server chat2.example", "x", true},
	} {
		m, _, _ := joinShell(Options{}, 100, 30)
		withAccounts(m, SignInOutcome{Cancelled: true})
		keys(m, "esc", "/")
		m.draft, m.comp.closed = []rune(tc.line), true
		keys(m, "enter")
		keys(m, typed(tc.more)...)
		if m.slash == nil || string(m.draft) != tc.line+tc.more {
			t.Fatalf("%s: does not wait: draft %q, %q", tc.name, string(m.draft), noteText(m))
		}
		feed(m, roomsLeave(0, "general"))
		if m.slash != nil || m.cur.id == "general" || (noteText(m) == ended) != tc.ended {
			t.Errorf("%s: room %v, %q", tc.name, m.cur, noteText(m))
		}
		if tc.line == "/join new" && len(m.servers[0].joins) != 1 {
			t.Errorf("%s: the wait ended", tc.name)
		}
		if tc.line != "/join new" && !m.signing {
			t.Errorf("%s: the sign-in ended", tc.name)
		}
	}
	// After the sign-in failed, the line is a command that did not run.
	m, _, _ := addShell(t, SignInOutcome{Cancelled: true})
	keys(m, "esc", "/")
	m.draft, m.comp.closed = []rune("/add-server chat2.example"), true
	finish(t, m, keys(m, "enter"))
	feed(m, roomsLeave(0, "general"))
	if noteText(m) != ended {
		t.Errorf("after a cancelled sign-in: %q", noteText(m))
	}
}

// C31 (B22): an Alt key without a binding ends the line, and does nothing
// where it began.
func TestCommandLineAltKey(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{altKey('k'), {Code: 'x', Text: "x", Mod: tea.ModAlt}} {
		m, s := outShell(Options{}, 100, 30)
		feed(m, outboxOf(post(1, "waiting", client.Queued)))
		keys(m, "esc", "/")
		feed(m, k)
		if m.slash != nil || badges(m) != "WRITE>MESSAGES" || len(s.discards) != 0 {
			t.Errorf("%s: stack %s, discards %v", k.String(), badges(m), s.discards)
		}
	}
}

// C11 (B9): nor do the words show while the question that the line's
// command asked is open, which a yes still runs; another question, asked
// over the line, is not the command's.
func TestCommandLineDroppedWhileItsCommandAsks(t *testing.T) {
	const line = "/add-server ws://lab.example/ws"
	for _, quit := range []bool{false, true} {
		m, _, fa := addShell(t, SignInOutcome{User: ada()})
		keys(m, "esc", "/")
		keys(m, typed(line[1:])...)
		keys(m, "enter")
		if quit { // Ctrl+C's question over it, whose no brings it back
			feed(m, outboxOf(post(1, "unsent", client.Queued)))
			keys(m, "ctrl+c")
		}
		if !m.asking() || m.confirm.quit != quit || m.slash == nil {
			t.Fatalf("quit %v: asking %v, stack %s", quit, m.asking(), badges(m))
		}
		feed(m, roomsLeave(0, "general"))
		if m.slash != nil || m.cur.id == "general" || !m.asking() || strings.Contains(noteText(m), "ended") {
			t.Errorf("quit %v: room %v, asking %v, %q", quit, m.cur, m.asking(), noteText(m))
		}
		if quit {
			keys(settled(m), "n")
		}
		finish(t, m, keys(settled(m), "y"))
		if len(fa.runs) != 1 {
			t.Errorf("quit %v: a yes ran %d sign-ins", quit, len(fa.runs))
		}
	}
	const ended = "your command in #general ended, not run"
	// Ctrl+C's question over a line that did not run.
	m, _, _ := slashShell("keep")
	keys(m, typed("status dnd")...)
	feed(m, outboxOf(post(1, "unsent", client.Queued)))
	keys(m, "ctrl+c")
	if !m.asking() || !m.confirm.quit {
		t.Fatal("no quit question")
	}
	feed(m, roomsLeave(0, "general"))
	if noteText(m) != ended {
		t.Errorf("under Ctrl+C's question: %q", noteText(m))
	}
	// A question asked from selection mode over the line.
	m, _, _ = slashShell("keep")
	keys(m, typed("status dnd")...)
	feed(m, tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if m.slash == nil || m.top() != modeSelection {
		t.Fatalf("no selection over the line: stack %s", badges(m))
	}
	m.ask(&confirmState{question: "delete? y/N", yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
	feed(m, roomsLeave(0, "general"))
	if noteText(m) != ended {
		t.Errorf("under a message's question: %q", noteText(m))
	}
}

// B19, C24: `/ commands` in the hint only while the input is empty and
// nobody in the room is typing.
func TestInputHintNamesCommands(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	bar := func(w int) string { return ansi.Strip(m.status(w).styled(false, true)) }
	if got := bar(100); !strings.Contains(got, "Esc messages · Ctrl+O rooms · / commands") {
		t.Errorf("empty: %q", got)
	}
	if got := bar(60); !strings.Contains(got, "Ctrl+O rooms") || strings.Contains(got, "/ commands") {
		t.Errorf("narrow: %q", got)
	}
	// Not while someone in the room types, whose name it could shorten.
	typingNow(m, tAda)
	if got := bar(100); !strings.Contains(got, "Ada is typing…") || strings.Contains(got, "/ commands") {
		t.Errorf("Ada types: %q", got)
	}
	typingNow(m)
	if got := bar(100); !strings.Contains(got, "/ commands") {
		t.Errorf("after the typing: %q", got)
	}
	m.say("noted", stWarn)
	if got := bar(100); strings.Contains(got, "/ commands") {
		t.Errorf("beside a notice: %q", got)
	}
	keys(m, "a")
	if got := bar(100); strings.Contains(got, "/ commands") {
		t.Errorf("with text: %q", got)
	}
}

// C4 (B3): the line asks for the server's commands, and Ctrl+J works in
// it.
func TestCommandLineAsksAndBreaks(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	if a.n != 1 {
		t.Errorf("asks %d", a.n)
	}
	keys(m, typed("topic x")...)
	m.enhanced = true
	cpress(m, "ctrl+j")
	if string(m.draft) != "/topic x\n" || m.slash == nil {
		t.Errorf("draft %q", string(m.draft))
	}
}

// C11 (B9): a follow moves the view while the line is open.
func TestCommandLineDroppedByFollow(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "esc", "r")
	keys(m, typed("mine")...)
	reply := m.reply
	keys(m, "shift+up", "/")
	keys(m, typed("me")...)
	name := m.roomName(0, "general").String()
	m.follow, m.following, m.followDue = 0, true, true
	upd(m)
	if d := m.drafts[roomRef{0, "general"}]; m.cur.id == "general" || m.slash != nil || noteText(m) != "your command in "+name+" ended, not run" ||
		string(d.text.draft) != "mine" || reply == nil || d.reply != reply {
		t.Errorf("room %v, slash %v, %q", m.cur, m.slash != nil, noteText(m))
	}
}

// C19 (B15): a tap goes to selection mode with the line kept.
func TestCommandLineTap(t *testing.T) {
	m, _, _ := slashShell("keep")
	m.comp.closed = true
	tapText(t, m, "all quiet")
	if badges(m) != "WRITE>MESSAGES" || m.slash == nil || string(m.draft) != "/" {
		t.Errorf("stack %s, draft %q", badges(m), string(m.draft))
	}
}

// C20 (B16): a /join under way still ends as today.
func TestCommandLineLeavesJoinRunning(t *testing.T) {
	m, _, _ := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	keys(m, "esc", "/")
	if m.jf != nil {
		t.Error("the follow lasts")
	}
	cpress(m, "esc")
	feed(m, joinEnd(401, "lab", nil))
	if !strings.HasPrefix(noteText(m), "joined ") {
		t.Errorf("bar %q", noteText(m))
	}
}
