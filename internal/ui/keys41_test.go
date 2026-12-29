package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The keys of slice M4.1a1 (docs/briefs/M4.1a1.md).

// manual gives m a clock the test moves.
func manual(m *Shell) *time.Time {
	now := m.clock()
	m.now = func() time.Time { return now }
	return &now
}

// modeSetups makes a shell with each of the modes of the slice's table on
// top.
func modeSetups() map[string]func() *Shell {
	out := func(keysAfter ...string) *Shell {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, keysAfter...)
		return m
	}
	return map[string]func() *Shell{
		"input":     func() *Shell { return out() },
		"popup":     func() *Shell { return out("/", "r", "e") },
		"selection": func() *Shell { return out("esc") },
		"rooms":     func() *Shell { return out("esc", "left") },
		"help":      func() *Shell { return out("f1") },
		"prefs":     func() *Shell { return out("esc", ",") },
		"server":    func() *Shell { return out("esc", "S") },
		"switcher":  func() *Shell { return out("ctrl+k") },
		"picker": func() *Shell {
			m, _, _ := mvShell(Options{}, 100, 30)
			keys(m, "up", "M")
			return m
		},
		"history": func() *Shell { return out("h", "i", "enter", "ctrl+r") },
		"view":    func() *Shell { return out("up", "v") },
		"links":   func() *Shell { return out("up", "o") },
		"react": func() *Shell {
			m, _, _ := reactShell(Options{}, 100, 30, nil)
			selBob(m)
			keys(m, "+")
			return m
		},
		"menu": func() *Shell {
			m, _ := muteShell(Options{}, 100, 30, false)
			keys(m, "esc", "left", "m")
			return m
		},
		"question": func() *Shell {
			m := out()
			m.ask(&confirmState{question: "really? y/N", no: func() tea.Cmd { return nil }})
			return m
		},
		"welcome": func() *Shell {
			m := NewShell(nil, Options{})
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
			return m
		},
	}
}

// C2 (B2): Ctrl+O does what Ctrl+K does, with each mode on top.
func TestCtrlOIsTheSwitcher(t *testing.T) {
	switches := []string{"input", "popup", "selection", "rooms", "help", "prefs", "server", "history", "menu"}
	closes := []string{"switcher", "picker"}
	for name, setup := range modeSetups() {
		o, k := setup(), setup()
		if name == "switcher" || name == "picker" {
			if o.top() != modeSwitch {
				t.Fatalf("%s: stack %s", name, badges(o))
			}
		}
		keys(o, "ctrl+o")
		keys(k, "ctrl+k")
		if badges(o) != badges(k) || plainScreen(o) != plainScreen(k) {
			t.Errorf("%s: Ctrl+O gives %s, Ctrl+K %s\n%s", name, badges(o), badges(k), plainScreen(o))
		}
		if slices.Contains(switches, name) && o.top() != modeSwitch {
			t.Errorf("%s: no switcher: %s", name, badges(o))
		}
		if slices.Contains(closes, name) && o.top() == modeSwitch {
			t.Errorf("%s: still open: %s", name, badges(o))
		}
	}
}

// C3 (B2): no code outside the binding table and the recording script
// names the switcher's keys.
func TestSwitcherKeysFromTheTable(t *testing.T) {
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		name := f.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || name == "bindings.go" || name == "terminals.go" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		seen++
		ast.Inspect(file, func(n ast.Node) bool {
			if l, ok := n.(*ast.BasicLit); ok && l.Kind == token.STRING {
				if s, _ := strconv.Unquote(l.Value); s == "ctrl+k" || s == "ctrl+o" {
					t.Errorf("%s: %s", name, l.Value)
				}
			}
			return true
		})
	}
	if seen < 20 {
		t.Errorf("read %d files", seen)
	}
}

// nextShell is the M2.2f mockup's rooms (unreadEvs) in #general, with
// #random unread but its count not known (…), and a thread with ◦.
func nextShell(ev ...tea.Msg) *Shell {
	m, _ := histShell(Options{})
	feed(m, unreadEvs()...)
	feed(m, serverMsg{0, client.Unread{RoomID: "random", R: 10, Count: 4}})
	m.roomOf(roomRef{0, "o2"}).changed = true
	feed(m, ev...)
	feed(m, tea.BlurMsg{}) // unattended: the room in view keeps its marks
	return m
}

// visits is where n goes, one press after another.
func visits(m *Shell, n int) []string {
	keys(m, "esc")
	var got []string
	for range n {
		keys(m, "n")
		got = append(got, m.cur.id)
	}
	return got
}

// C5 (B4): the first unread room after the one in view, over two servers
// and wrapping around; a count not known and a ◦ don't count.
func TestNextUnread(t *testing.T) {
	want := []string{"ops", "rm-4f2a91", "dm", "design", "ops"}
	if got := visits(nextShell(), 5); !slices.Equal(got, want) {
		t.Errorf("n: %v, want %v", got, want)
	}
	m := nextShell()
	for _, w := range want {
		feed(m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
		if m.cur.id != w || m.top() != modeInput {
			t.Fatalf("Alt+A: %v in %s, want %s", m.cur, badges(m), w)
		}
	}
	// The room in view never counts.
	m = nextShell(serverMsg{0, client.Unread{RoomID: "general", Count: 9}})
	if got := visits(m, 1); !slices.Equal(got, []string{"ops"}) {
		t.Errorf("unread in view: %v", got)
	}
	// From a room open to read the search starts at its own row.
	r, _, _ := readingShell(t, Options{}, 100, 30)
	feed(r, serverMsg{0, client.Unread{RoomID: "general", Count: 1}},
		serverMsg{1, client.Unread{RoomID: "rm-4f2a91", Count: 1}})
	keys(r, "esc", "n")
	if r.cur.id != "rm-4f2a91" {
		t.Errorf("from the open room: %v, order %v", r.cur, r.order)
	}
}

// C6 (B5): a muted room, and its thread, is passed over unless it holds a
// mention; a pause changes nothing.
func TestNextUnreadMuted(t *testing.T) {
	thread := []tea.Msg{
		serverMsg{0, client.Unread{RoomID: "o1", Count: 2}},
		serverMsg{0, client.RoomScope{RoomID: "o1", Joined: true, Muted: true}},
	}
	m := nextShell(append(thread, mutedRoom("design", 0), mutedRoom("ops", 0))...)
	// #ops holds mentions: visited. #design and the thread don't.
	if got := visits(m, 3); !slices.Equal(got, []string{"ops", "rm-4f2a91", "dm"}) {
		t.Errorf("muted: %v", got)
	}
	if keys(m, "n"); m.cur.id != "ops" {
		t.Errorf("muted, wrapping: %v", m.cur)
	}
	m = nextShell(append(thread, serverMsg{0, client.Unread{RoomID: "o1", Count: 2, Mentions: 1}})...)
	if got := visits(m, 2); !slices.Equal(got, []string{"ops", "o1"}) {
		t.Errorf("a muted thread with a mention: %v", got)
	}
	m = nextShell(serverMsg{0, client.Quiet{On: true, Paused: true, Until: paneNow.Add(time.Hour)}})
	if got := visits(m, 2); !slices.Equal(got, []string{"ops", "rm-4f2a91"}) {
		t.Errorf("paused: %v", got)
	}
	m = nextShell(serverMsg{0, client.Quiet{On: true, DND: true}})
	if got := visits(m, 2); !slices.Equal(got, []string{"ops", "rm-4f2a91"}) {
		t.Errorf("dnd: %v", got)
	}
}

// C7 (B6): with nothing to go to, nothing moves and the bar says why.
func TestNextUnreadNone(t *testing.T) {
	quiet := []tea.Msg{}
	for _, id := range []string{"design", "dm", "ops"} {
		quiet = append(quiet, serverMsg{0, client.Unread{RoomID: id, R: 10}})
	}
	quiet = append(quiet, serverMsg{1, client.Unread{RoomID: "rm-4f2a91", R: 10}})
	for _, tc := range []struct {
		ev   []tea.Msg
		want string
	}{
		{quiet, "no other unread room"},
		{append(slices.Clone(quiet), serverMsg{0, client.Unread{RoomID: "design", R: 10, Count: 1}}, mutedRoom("design", 0)), "only muted rooms are unread"},
	} {
		m := nextShell(tc.ev...)
		keys(m, "esc", "n")
		if m.cur.id != "general" || m.top() != modeSelection || noteText(m) != tc.want || m.notice.st != stPlain {
			t.Errorf("%v %s %q, want %q", m.cur, badges(m), noteText(m), tc.want)
		}
	}
	m, _ := outShell(Options{}, 100, 30)
	m.order = nil
	m.nextUnread()
	if noteText(m) != "no other unread room" {
		t.Errorf("no room: %q", noteText(m))
	}
}

// C8 (B7): n from the room list ends in selection mode, Alt+A in the input
// stays there with the draft in its room; the search starts at the room in
// view; a move ends /add-server's follow.
func TestNextUnreadOpens(t *testing.T) {
	m := nextShell()
	keys(m, "esc", "left", "j", "j", "j", "j", "n")
	if m.cur.id != "ops" || badges(m) != "WRITE>MESSAGES" {
		t.Errorf("from the list: %v %s", m.cur, badges(m))
	}
	m = nextShell()
	keys(m, typed("half")...)
	feed(m, tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt})
	if m.cur.id != "ops" || m.top() != modeInput || len(m.draft) != 0 || string(m.drafts[roomRef{0, "general"}].text.draft) != "half" {
		t.Errorf("Alt+A: %v %s draft %q", m.cur, badges(m), string(m.draft))
	}
	m = nextShell()
	m.following = true
	keys(m, "esc", "n")
	if m.following {
		t.Error("the follow did not end")
	}
}

// C9 (B4, B7): n and Alt+A in each mode do what the slice's table says.
func TestNextUnreadModes(t *testing.T) {
	alt := tea.KeyPressMsg{Code: 'a', Mod: tea.ModAlt}
	for _, tc := range []struct {
		name     string
		keys     []string
		n, altA  bool // the key changes the room
		typesInN string
	}{
		{"input", nil, false, true, "n"},
		{"popup", []string{"/", "r", "e"}, false, true, "/ren"},
		{"selection", []string{"esc"}, true, true, ""},
		{"rooms", []string{"esc", "left"}, true, true, ""},
		{"help", []string{"f1"}, false, false, ""},
		{"prefs", []string{"esc", ","}, false, false, ""},
		{"server", []string{"esc", "S"}, false, false, ""},
		{"switcher", []string{"ctrl+k"}, false, false, ""},
		{"history", []string{"h", "i", "enter", "ctrl+r"}, false, false, ""},
		{"view", []string{"esc", "v"}, false, false, ""},
		{"links", []string{"esc", "o"}, false, false, ""},
		{"filter", []string{"f1", "/"}, false, false, ""},
	} {
		setup := func() *Shell {
			m := nextShell()
			v := viewOf(rec{id: at(4, 14, 21), from: "ada", name: "Ada", text: "see https://example.com"})
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			keys(m, tc.keys...)
			return m
		}
		m := setup()
		keys(m, "n")
		if moved := m.cur.id != "general"; moved != tc.n {
			t.Errorf("%s: n moved %v (%s)", tc.name, moved, badges(m))
		}
		if tc.typesInN != "" && string(m.draft) != tc.typesInN {
			t.Errorf("%s: n typed %q", tc.name, string(m.draft))
		}
		m = setup()
		feed(m, alt)
		if moved := m.cur.id != "general"; moved != tc.altA {
			t.Errorf("%s: Alt+A moved %v (%s)", tc.name, moved, badges(m))
		}
	}
	// A menu, the move's picker, the reaction picker, a question and the
	// welcome screen, with an unread room to go to but on the last.
	for _, name := range []string{"menu", "picker", "react", "question", "welcome"} {
		for _, press := range []tea.Msg{key("n"), alt} {
			m := modeSetups()[name]()
			if name != "welcome" {
				feed(m, serverMsg{0, client.Unread{RoomID: "design", Count: 1}})
				if m.cur.id == "design" || !m.roomOf(roomRef{0, "design"}).unreadName() {
					t.Fatalf("%s: no unread room to go to", name)
				}
			}
			cur, top := m.cur, m.top()
			feed(m, press)
			if m.cur != cur {
				t.Errorf("%s: moved on %v", name, press)
			}
			if name == "picker" && press != tea.Msg(alt) && string(m.query) != "n" {
				t.Errorf("picker: n typed %q", string(m.query))
			}
			if name != "question" && m.top() != top {
				t.Errorf("%s: %v left %s", name, press, badges(m))
			}
		}
	}
}

// C10 (B8): Alt+Up and Alt+Down are the previous and next room.
func TestAltArrowsAreRooms(t *testing.T) {
	for name, ks := range map[string][]string{
		"input": nil, "popup": {"/", "r", "e"}, "selection": {"esc"}, "rooms": {"esc", "left"},
	} {
		m, _ := histShell(Options{})
		m.remember("sent")
		keys(m, ks...)
		from := m.cur
		keys(m, "alt+down")
		to := m.cur
		keys(m, "alt+up")
		if to == from || m.cur != from {
			t.Errorf("%s: %v, %v, %v", name, from, to, m.cur)
		}
		if name == "rooms" && m.cursor != from {
			t.Errorf("the cursor did not follow: %v", m.cursor)
		}
		if name == "input" && len(m.draft) != 0 {
			t.Errorf("a history entry: %q", string(m.draft))
		}
	}
	for name, setup := range modeSetups() {
		switch name {
		case "input", "popup", "selection", "rooms":
			continue
		}
		for _, k := range []string{"alt+up", "alt+down"} {
			m := setup()
			cur, stack := m.cur, badges(m)
			keys(m, k)
			if m.cur != cur || badges(m) != stack {
				t.Errorf("%s: %s gives %v %s", name, k, m.cur, badges(m))
			}
		}
	}
}

// C11 (B9): Down on the newest row goes to the input; the other keys don't.
func TestDownToInput(t *testing.T) {
	shell := func() *Shell {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("draft")...)
		keys(m, "esc")
		return m
	}
	m := shell()
	keys(m, "k", "down")
	if m.top() != modeSelection {
		t.Fatalf("one above: %s", badges(m))
	}
	keys(m, "down")
	if m.top() != modeInput || string(m.draft) != "draft" {
		t.Errorf("on the newest: %s %q", badges(m), string(m.draft))
	}
	for _, k := range []string{"j", "space", "G", "pgdown"} {
		m = shell()
		keys(m, k)
		if m.top() != modeSelection {
			t.Errorf("%s left selection mode", k)
		}
	}
	m = shell()
	feed(m, tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 50, Y: 10})
	if m.top() != modeSelection {
		t.Errorf("shift+down or the wheel: %s", badges(m))
	}
	// A room with no row to select.
	m, _ = histShell(Options{})
	keys(m, "esc", "down")
	if m.top() != modeInput {
		t.Errorf("empty room: %s", badges(m))
	}
	// None selected yet: it selects the newest.
	m = shell()
	m.pv.hasSel = false
	m.do(actScrollDown, "down", tea.KeyPressMsg{})
	items := m.items()
	if m.top() != modeSelection || !m.pv.hasSel || m.pv.sel != items[len(items)-1].key {
		t.Errorf("none selected: %s, selected %v %v", badges(m), m.pv.hasSel, m.pv.sel)
	}
}

// C12 (B10): c copies as y does, in the links view too; in the room list
// it copies a link instead (M4.1e1, B5).
func TestCopyWithC(t *testing.T) {
	m, _ := copyShell(Options{}, 100, 30, adaRec)
	keys(m, "up")
	cmd := keys(m, "c")
	copies(t, cmd, adaRec.text)
	if noteText(m) != copiedHint {
		t.Errorf("note %q", noteText(m))
	}
	m, _ = copyShell(Options{}, 100, 30, mdRec("one\ntwo"))
	keys(m, "up", "c")
	if m.confirm == nil {
		t.Fatal("no question for two lines")
	}
	if keys(m, "c"); m.confirm == nil {
		t.Error("c answered the question")
	}
	m, _ = copyShell(Options{}, 100, 30, mdRec("see https://example.com/x"))
	keys(m, "up", "o")
	cmd = keys(m, "c")
	copies(t, cmd, "https://example.com/x")
	m, _ = outShell(Options{}, 100, 30)
	keys(m, "esc", "left")
	if cmd := keys(m, "c"); cmd == nil || noteText(m) != "copied a link to #general" || m.top() != modeRooms {
		t.Errorf("room list: note %q, %s", noteText(m), badges(m))
	}
}

// discardable is the edit shell with one unsent entry, selected.
func discardable(e client.OutboxEntry) (*Shell, *outbox) {
	m, s, _ := delShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command", "edit", "reactions"}}}})
	m.discard = func(_ int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return e, true
	}
	feed(m, outboxOf(e))
	keys(m, "up")
	for range 5 {
		if m.selOut() != nil {
			break
		}
		keys(m, "k")
	}
	return m, s
}

// C13 (B11): d drops an unsent row at once, of every kind.
func TestDiscardWithD(t *testing.T) {
	move := delOf(1, client.Queued)
	move.Save = &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), From: "general"}
	lone := func(e client.OutboxEntry) client.OutboxEntry {
		e.Save.Message = proto.LogID(at(1, 1, 1)) // a message not held: a row of its own
		return e
	}
	for name, e := range map[string]client.OutboxEntry{
		"post":     post(1, "words", client.Queued),
		"command":  command(1, "/motd", client.Queued),
		"save":     lone(saveOf(1, "new", client.Queued)),
		"deletion": lone(delOf(1, client.Queued)),
		"move":     lone(move),
		"reaction": reactEntry(1, client.Queued, []string{"👍"}, nil),
		"sending":  post(1, "words", client.Sending),
	} {
		for _, k := range []string{"d", "x"} {
			m, s := discardable(e)
			if m.selOut() == nil {
				t.Errorf("%s: no unsent row selected", name)
				continue
			}
			keys(m, k)
			want := "discarded"
			if name == "sending" {
				want = "discarded; it may still be posted"
			}
			if m.confirm != nil || !slices.Equal(s.discards, []uint64{1}) || noteText(m) != want {
				t.Errorf("%s by %s: discards %v, note %q", name, k, s.discards, noteText(m))
			}
		}
	}
	// On your own sent message it asks.
	m, _, _ := delShell(Options{}, 100, 30)
	deleteOnAda(m)
	if m.confirm == nil {
		t.Error("no question on your message")
	}
	// A row of a post that was sent does nothing.
	m, s := discardable(post(1, "words", client.Queued))
	o := m.selOut()
	o.sent = true
	m.deleteKey()
	if len(s.discards) != 0 || noteText(m) != "" {
		t.Errorf("sent row: %v %q", s.discards, noteText(m))
	}
	// One the session let go already.
	m, s = discardable(post(1, "words", client.Queued))
	s.gone = map[uint64]bool{1: true}
	m.discard = func(int, uint64) (client.OutboxEntry, bool) { return client.OutboxEntry{}, false }
	keys(m, "d")
	if noteText(m) != "" {
		t.Errorf("let go: %q", noteText(m))
	}
}

// C14 (B12): the help lists d for an unsent message on every server, and x
// as the same.
func TestHelpListsDiscard(t *testing.T) {
	var got []string
	for _, g := range helpGroupsFor(func(string) bool { return false }) {
		for _, e := range g.entries {
			for _, b := range e.keys {
				if b.key == "d" || b.key == "x" {
					got = append(got, b.key+" "+e.name)
				}
			}
		}
	}
	if want := []string{"d Discard unsent message", "x Discard, as d does"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// C14 (B12): `e` on an unsent post, and on a save of a message not held,
// whose text does not fit in the input names d.
func TestNoRoomNamesD(t *testing.T) {
	save := saveOf(1, "new words", client.Queued)
	save.Save.Message = proto.LogID(at(1, 1, 1)) // not held: `e` puts it back
	for name, e := range map[string]client.OutboxEntry{"post": post(1, "words", client.Queued), "save": save} {
		m, s := discardable(e)
		if m.selOut() == nil {
			t.Fatalf("%s: no unsent row selected", name)
		}
		m.draft = []rune(strings.Repeat("a", maxDraft))
		keys(m, "e")
		if noteText(m) != "! no room in the input for it: d discards it" || len(s.discards) != 0 {
			t.Errorf("%s: note %q, discards %v", name, noteText(m), s.discards)
		}
	}
}

// C15 (B13): Ctrl+/, also as Ctrl+_, opens the help and closes it.
func TestHelpWithCtrlSlash(t *testing.T) {
	for _, k := range []string{"ctrl+/", "ctrl+_"} {
		for name, ks := range map[string][]string{"input": nil, "selection": {"esc"}, "rooms": {"esc", "left"}} {
			m, _ := outShell(Options{}, 100, 30)
			keys(m, ks...)
			before := badges(m)
			keys(m, k)
			if m.top() != modeHelp {
				t.Fatalf("%s from %s: %s", k, name, badges(m))
			}
			keys(m, "f1")
			if m.top() != modeHelp {
				t.Errorf("F1 closed it")
			}
			keys(m, k)
			if badges(m) != before {
				t.Errorf("%s from %s, again: %s", k, name, badges(m))
			}
			// While a filter is typed, and with one kept.
			keys(m, k, "/", "s", "?")
			if m.top() != modeHelp || string(m.filter) != "s?" {
				t.Errorf("? in the filter: %s %q", badges(m), string(m.filter))
			}
			keys(m, k)
			if badges(m) != before {
				t.Errorf("%s while filtering: %s", k, badges(m))
			}
			keys(m, k, "/", "s", "enter", "?")
			if badges(m) != before {
				t.Errorf("? with a filter kept: %s", badges(m))
			}
		}
	}
	// With the completion popup shown it closes it, then opens the help, as
	// F1 does.
	for _, k := range []string{"ctrl+/", "ctrl+_", "f1"} {
		m := modeSetups()["popup"]()
		if !m.compShown() {
			t.Fatal("no popup")
		}
		keys(m, k)
		if m.compShown() || m.top() != modeHelp || string(m.draft) != "/re" {
			t.Errorf("%s on the popup: %s, popup %v, draft %q", k, badges(m), m.compShown(), string(m.draft))
		}
	}
	m, _ := outShell(Options{}, 100, 60)
	keys(m, "f1")
	// Once as a key, and once in the note under Anywhere (B3).
	if s := plainScreen(m); strings.Count(s, "F1, Ctrl+/ ") != 1 || strings.Count(s, "Ctrl+/") != 2 || strings.Contains(s, "Ctrl+_") {
		t.Errorf("the help:\n%s", s)
	}
}

// C16 (B14), N116: /prefs opens the Preferences and is never sent.
func TestN116_PrefsIsLocal(t *testing.T) {
	m, s, _ := cmdShell(Options{}, 100, 30)
	answer(m, 0, 1, sc("prefs", "", "the server's own"))
	keys(m, typed("/prefs")...)
	keys(m, "esc", "enter")
	if m.top() != modePrefs || len(s.cmds) != 0 || len(s.posts) != 0 || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/prefs"}) {
		t.Errorf("stack %s, sent %v %v, draft %q, history %q", badges(m), s.cmds, s.posts, string(m.draft), m.historyHere())
	}
	keys(m, "esc")
	if m.top() != modeInput {
		t.Errorf("Esc: %s", badges(m))
	}
	keys(m, typed("/prefs now")...)
	keys(m, "enter")
	if m.top() != modeInput || string(m.draft) != "/prefs now" || noteText(m) != "/prefs takes nothing after it" || len(s.cmds) != 0 {
		t.Errorf("a word after it: %s %q %q", badges(m), string(m.draft), noteText(m))
	}
	r, rs, _ := readingShell(t, Options{}, 100, 30)
	keys(r, typed("/prefs")...)
	keys(r, "esc", "enter")
	if r.top() != modePrefs || len(rs.cmds) != 0 {
		t.Errorf("open to read: %s %q", badges(r), noteText(r))
	}
}

// C30 (B20): d drops only the row the user chose.
func TestDiscardOnlyTheChosenRow(t *testing.T) {
	posts := []client.OutboxEntry{post(1, "one", client.Queued), post(2, "two", client.Queued), post(3, "three", client.Queued)}
	shell := func() (*Shell, *outbox, *time.Time) {
		m, s := outShell(Options{}, 100, 30)
		now := manual(m)
		feed(m, outboxOf(posts...))
		keys(m, "up")
		return m, s, now
	}
	m, s, now := shell()
	keys(m, "d", "d")
	if !slices.Equal(s.discards, []uint64{3}) {
		t.Fatalf("two at once: %v", s.discards)
	}
	*now = now.Add(discardWait - time.Millisecond)
	keys(m, "d")
	if len(s.discards) != 1 {
		t.Errorf("just before the time: %v", s.discards)
	}
	*now = now.Add(time.Millisecond)
	keys(m, "d")
	if len(s.discards) != 1 {
		t.Errorf("just after a d that did nothing: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{3, 2}) {
		t.Errorf("later: %v", s.discards)
	}
	// A d held down, its first repeat late (660 ms is common on Linux) and
	// the others 40 ms apart: each that does nothing starts the time again.
	hold := func(m *Shell, now *time.Time) {
		keys(m, "d")
		*now = now.Add(660 * time.Millisecond)
		keys(m, "d")
		for range 50 {
			*now = now.Add(40 * time.Millisecond)
			keys(m, "d")
		}
	}
	m, s, now = shell()
	hold(m, now)
	if !slices.Equal(s.discards, []uint64{3}) {
		t.Errorf("held: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{3, 2}) {
		t.Errorf("held, after a pause: %v", s.discards)
	}
	// k ends it, also after a d that did nothing.
	m, s, now = shell()
	hold(m, now)
	keys(m, "k", "d")
	if !slices.Equal(s.discards, []uint64{3, 1}) {
		t.Errorf("held, after k: %v", s.discards)
	}
	// The same when the d that is held closed a question (B22), n waiting
	// for no longer than its own time.
	closed := func() (*Shell, *outbox, *time.Time) {
		m, s, now := shell()
		m.ask(&confirmState{question: "really? y/N", anyNo: true, no: func() tea.Cmd { return nil }})
		return m, s, now
	}
	m, s, now = closed()
	hold(m, now)
	if m.confirm != nil {
		t.Fatal("the question stayed")
	}
	if len(s.discards) != 0 || m.justClosed() {
		t.Errorf("held after a question: %v, just closed %v", s.discards, m.justClosed())
	}
	*now = now.Add(discardWait)
	hold(m, now)
	if !slices.Equal(s.discards, []uint64{3}) {
		t.Errorf("held after a question, after a pause: %v", s.discards)
	}
	m, s, now = closed()
	hold(m, now)
	keys(m, "k", "d")
	if !slices.Equal(s.discards, []uint64{2}) {
		t.Errorf("held after a question, after k: %v", s.discards)
	}
	// Just after a question closed k does not end the wait.
	m, s, _ = closed()
	keys(m, "d", "k", "d")
	if len(s.discards) != 0 {
		t.Errorf("after a question, k at once: %v", s.discards)
	}
	// On the row of a post that was sent a d starts no time.
	m, s = outShell(Options{}, 100, 30)
	manual(m)
	feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: client.Post{RoomID: "general", Text: "one"}, MessageID: strconv.FormatInt(at(4, 14, 29), 10)}}}})
	keys(m, "up")
	if it := m.selItem(); it == nil || it.out == nil || !it.out.sent {
		t.Fatalf("no sent row selected:\n%s", plainScreen(m))
	}
	m.ask(&confirmState{question: "really? y/N", no: func() tea.Cmd { return nil }})
	keys(m, "n", "d")
	if len(s.discards) != 0 || !m.justClosed() || m.within(m.cameAt, discardWait) {
		t.Errorf("on a sent row: %v, %v", s.discards, m.cameAt)
	}
	// A key that moves the selection ends it, also back and forth.
	m, s, _ = shell()
	keys(m, "d", "k", "d")
	if !slices.Equal(s.discards, []uint64{3, 1}) {
		t.Errorf("after k: %v", s.discards)
	}
	m, s, _ = shell()
	keys(m, "d", "k", "j", "d")
	if !slices.Equal(s.discards, []uint64{3, 2}) {
		t.Errorf("after k, j: %v", s.discards)
	}
	// The row left by itself: it was sent.
	m, s, now = shell()
	feed(m, outboxOf(posts[:2]...))
	keys(m, "d")
	if len(s.discards) != 0 {
		t.Errorf("after it left: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{2}) {
		t.Errorf("later: %v", s.discards)
	}
	// The room left by itself, in selection mode with a message selected:
	// the first room came into view, its newest row an unsent post.
	other, older := post(7, "elsewhere", client.Queued), post(6, "before it", client.Queued)
	other.Post.RoomID, older.Post.RoomID = "dm", "dm"
	left := func() (*Shell, *outbox, *time.Time) {
		m, s := outShell(Options{}, 100, 30)
		now := manual(m)
		feed(m, outboxOf(older, other))
		keys(m, "up")
		*now = now.Add(time.Minute)
		feed(m, roomsLeave(0, "general"))
		if o := m.selOut(); m.cur.id != "dm" || m.top() != modeSelection || o == nil || o.e.Key != 7 {
			t.Fatalf("after the room left: %v %s %+v", m.cur, badges(m), o)
		}
		return m, s, now
	}
	m, s, now = left()
	keys(m, "d")
	if len(s.discards) != 0 {
		t.Errorf("after the room left: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{7}) {
		t.Errorf("the room left, later: %v", s.discards)
	}
	m, s, _ = left()
	keys(m, "k", "j", "d")
	if !slices.Equal(s.discards, []uint64{7}) {
		t.Errorf("the room left, after k, j: %v", s.discards)
	}
	// An event that leaves the selection where the user put it.
	m, s, _ = shell()
	feed(m, serverMsg{0, client.Unread{RoomID: "dm", Count: 1}})
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{3}) {
		t.Errorf("after an event elsewhere: %v", s.discards)
	}
	// A room the user went to by a key: its newest row, as in any room.
	m, s = outShell(Options{}, 100, 30)
	manual(m)
	feed(m, outboxOf(other), serverMsg{0, client.Unread{RoomID: "dm", Count: 1}})
	keys(m, "esc", "n", "d")
	if m.cur.id != "dm" || !slices.Equal(s.discards, []uint64{7}) {
		t.Errorf("after n: %v %v", m.cur, s.discards)
	}
}

// C31 (B21): Alt+D is Esc, then d, and drops nothing; Alt+N and Alt+C are
// Esc, then the key.
func TestAltDDropsNothing(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "words", client.Queued)))
	feed(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	if m.top() != modeSelection || m.selOut() == nil || len(s.discards) != 0 || m.confirm != nil {
		t.Errorf("Alt+D: %s, %v", badges(m), s.discards)
	}
	m = nextShell()
	feed(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModAlt})
	if m.cur.id != "ops" || m.top() != modeSelection {
		t.Errorf("Alt+N: %v %s", m.cur, badges(m))
	}
	c, _ := copyShell(Options{}, 100, 30, adaRec)
	cmd := feed(c, tea.KeyPressMsg{Code: 'c', Mod: tea.ModAlt})
	copies(t, cmd, adaRec.text)
}

// C32 (B22): an n or a d just after a question closed, or after the
// reaction picker closed by itself, was meant for it.
func TestLateKeyAfterClose(t *testing.T) {
	no := func() *confirmState {
		return &confirmState{question: "really? y/N", no: func() tea.Cmd { return nil }}
	}
	// A question answered.
	m := nextShell()
	now := manual(m)
	keys(m, "esc")
	m.ask(no())
	keys(m, "n", "n")
	if m.cur.id != "general" {
		t.Errorf("a second n: %v", m.cur)
	}
	*now = now.Add(settleTime)
	keys(m, "n")
	if m.cur.id != "ops" {
		t.Errorf("a later n: %v", m.cur)
	}
	// d after an answer.
	d, s := outShell(Options{}, 100, 30)
	now = manual(d)
	feed(d, outboxOf(post(1, "words", client.Queued)))
	keys(d, "up")
	d.ask(no())
	keys(d, "n", "d")
	if len(s.discards) != 0 {
		t.Errorf("d after an answer: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(d, "d")
	if len(s.discards) != 1 {
		t.Errorf("a later d: %v", s.discards)
	}
	// The quit question closes by itself once nothing is unsent.
	q := nextShell(outboxOf(post(1, "words", client.Queued)))
	now = manual(q)
	keys(q, "esc", "ctrl+c")
	if q.confirm == nil {
		t.Fatal("no quit question")
	}
	feed(q, outboxOf())
	if q.confirm != nil {
		t.Fatal("the question stayed")
	}
	keys(q, "n")
	if q.cur.id != "general" {
		t.Errorf("n after the quit question: %v", q.cur)
	}
	*now = now.Add(settleTime)
	keys(q, "n")
	if q.cur.id != "ops" {
		t.Errorf("later: %v", q.cur)
	}
	// d there: nothing is unsent as the question closes, so the row is one
	// that came right after.
	q, s = discardable(post(1, "words", client.Queued))
	now = manual(q)
	keys(q, "ctrl+c")
	if q.confirm == nil {
		t.Fatal("no quit question, for d")
	}
	feed(q, outboxOf())
	if q.confirm != nil {
		t.Fatal("the question stayed, for d")
	}
	feed(q, outboxOf(post(2, "more", client.Queued)))
	if keys(q, "G"); q.selOut() == nil {
		t.Fatal("no unsent row selected")
	}
	keys(q, "d")
	if len(s.discards) != 0 {
		t.Errorf("d after the quit question: %v", s.discards)
	}
	*now = now.Add(discardWait)
	keys(q, "d")
	if !slices.Equal(s.discards, []uint64{2}) {
		t.Errorf("d after the quit question, later: %v", s.discards)
	}
	// The reaction picker closes with its room.
	r, _, _ := reactShell(Options{}, 100, 30, nil)
	now = manual(r)
	feed(r, serverMsg{0, client.Unread{RoomID: "design", Count: 1}})
	selBob(r)
	keys(r, "+")
	feed(r, roomsLeave(0, "general"))
	if r.react != nil || r.top() != modeSelection {
		t.Fatalf("the picker: %s", badges(r))
	}
	cur := r.cur
	keys(r, "n")
	if r.cur != cur {
		t.Errorf("n after the picker: %v", r.cur)
	}
	*now = now.Add(settleTime)
	keys(r, "n")
	if r.cur == cur {
		t.Errorf("later: still %v (%q)", r.cur, noteText(r))
	}
	// d there: the room that came into view has an unsent post, selected.
	r, rs, _ := reactShell(Options{}, 100, 30, nil)
	now = manual(r)
	e := post(1, "words", client.Queued)
	e.Post.RoomID = "dm"
	feed(r, outboxOf(e))
	selBob(r)
	keys(r, "+")
	feed(r, roomsLeave(0, "general"))
	if r.react != nil || r.selOut() == nil {
		t.Fatalf("the picker, for d: %s in %v", badges(r), r.cur)
	}
	r.cameAt = time.Time{} // B22 alone, without B20's guard
	keys(r, "d")
	if len(rs.discards) != 0 {
		t.Errorf("d after the picker: %v", rs.discards)
	}
	*now = now.Add(discardWait)
	keys(r, "d")
	if len(rs.discards) != 1 {
		t.Errorf("d after the picker, later: %v", rs.discards)
	}
}
