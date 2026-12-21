package ui

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The server's commands in the `/` popup (slice M3.1c4,
// docs/briefs/M3.1c4.md, B1–B10).

// asks records the requests the shell makes in place of its sessions.
type asks struct {
	n   uint64
	srv []int
}

// cmdCaps is a server frame's capabilities with ext:command_list and
// command.
var cmdCaps = []string{"rooms", "history", "command", "ext:command_list"}

// cmdShell is compShell with the command list asked through a recorder
// and server 0's frame listing ext:command_list (it is live and signed
// in as lars).
func cmdShell(o Options, w, h int) (*Shell, *outbox, *asks) {
	m, s := outShell(o, w, h)
	a := &asks{}
	m.askCmds = func(i int) (uint64, bool) {
		a.n++
		a.srv = append(a.srv, i)
		return a.n, true
	}
	srvFrame(m, 0, "Example Chat", cmdCaps...)
	return m, s, a
}

// srvFrame is server i's frame with title and caps.
func srvFrame(m *Shell, i int, title string, caps ...string) {
	feed(m, serverMsg{i, client.ServerChanged{Server: proto.Server{Title: title, Capabilities: caps}}})
}

// sc is a server command.
func sc(name, hint, desc string) client.ServerCommand {
	return client.ServerCommand{Name: name, Hint: hint, Description: desc}
}

// answer is the CommandList event of request seq of server i.
func answer(m *Shell, i int, seq uint64, cmds ...client.ServerCommand) {
	feed(m, serverMsg{i, client.CommandList{Seq: seq, Commands: cmds}})
}

// fail is a failed CommandList of request seq of server 0.
func fail(m *Shell, ev client.CommandList) { feed(m, serverMsg{0, ev}) }

// typeFresh clears the draft and types text.
func typeFresh(m *Shell, text string) {
	m.draft, m.back = nil, 0
	m.compSync()
	keys(m, typed(text)...)
}

// lastLog is the text of server 0's last log entry.
func lastLog(m *Shell) string {
	es := m.servers[0].log.entries
	return es[len(es)-1].text.String()
}

// commandRows are the popup's rows as names.
func commandRows(m *Shell) []string {
	names, _ := compNames(m)
	return names
}

// An answer that the tests of several items use.
var answerList = []client.ServerCommand{
	sc("help", "", "List the commands that you can use"),
	sc("embed-terminal", "[<title>]", "Get a link to stream a terminal into this room"),
	sc("embed-append", "[<markdown>]", "Get a link to append to a message"),
}

// C1 (B2): with the list answered, `/` shows the local rows, then the
// server's in its order, each with its hint and description, and `/help`
// once.
func TestCompletionServerRows(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	if a.n != 1 {
		t.Fatalf("asked %d times", a.n)
	}
	answer(m, 0, 1, answerList...)
	want := append(slices.Clone(helpOrder), "/embed-terminal", "/embed-append")
	if got := commandRows(m); !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	_, rows, _ := m.compState()
	last := rows[len(rows)-2]
	if last.hint != "[<title>]" || last.desc != "Get a link to stream a terminal into this room" {
		t.Errorf("row %+v", last)
	}
	help := 0
	for _, r := range rows {
		if r.name == "/help" {
			help++
			if r.desc != helpTextOf(t, "/help") || r.hint != "" {
				t.Errorf("/help is not the local row: %+v", r)
			}
		}
	}
	if help != 1 {
		t.Errorf("/help listed %d times", help)
	}
	// Narrowed by what is typed, in the server's order.
	keys(m, typed("em")...)
	if got := commandRows(m); !slices.Equal(got, []string{"/embed-terminal", "/embed-append"}) {
		t.Errorf("/em: %q", got)
	}
	scr := ansi.Strip(screen(m))
	for _, w := range []string{"/embed-terminal [<title>]", "Get a link to stream a term", "/embed-append [<markdown>]"} {
		if !strings.Contains(scr, w) {
			t.Errorf("screen lacks %q:\n%s", w, scr)
		}
	}
}

// helpTextOf is the help's text of the local row for name.
func helpTextOf(t *testing.T, name string) string {
	t.Helper()
	for _, r := range compCommands() {
		if r.name == name {
			return r.desc
		}
	}
	t.Fatalf("no local row %s", name)
	return ""
}

// C2 (B1): the names apron-tui runs itself, upload, notify and set return
// are not listed; the local rows' names once; their other forms listed.
func TestCompletionServerHidden(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	var cmds []client.ServerCommand
	for _, n := range []string{"keys", "quit", "mouse", "reconnect", "read", "read all", "add-server", "nick", "nick ada",
		"upload", "notify", "notify on", "set return", "set return cr", "help", "status", "mute", "unmute",
		"set", "help topics", "keys2", "readall", "settle"} {
		cmds = append(cmds, sc(n, "", "server "+n))
	}
	answer(m, 0, 1, cmds...)
	got := commandRows(m)
	want := append(slices.Clone(helpOrder), "/set", "/help topics", "/keys2", "/readall", "/settle")
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	_, rows, _ := m.compState()
	for _, r := range rows {
		if strings.HasPrefix(r.desc, "server ") && slices.Contains(helpOrder, r.name) {
			t.Errorf("%s drawn with the server's text: %+v", r.name, r)
		}
	}
}

// C2 (B1): the hidden names follow the bindings and localRow: a first
// word of a binding's command that localRow always runs here is hidden;
// one it may send on (localMaySend) is listed, and goes to a server that
// has commands and lacks status. A new local command is hidden with no
// change to hiddenCommand (found by the code and spec reviews).
func TestCompletionServerHiddenFollowsLocalRow(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30) // commands, no status
	if !m.helpToServer() || !m.statusToServer() {
		t.Fatalf("help to the server %v, status %v", m.helpToServer(), m.statusToServer())
	}
	// /leave goes to a server whose frame lacks rooms (M3.1d2, B2).
	norooms, _, _ := cmdShell(Options{}, 100, 30)
	srvFrame(norooms, 0, "Example Chat", "history", "command")
	for i := range bindings {
		if bindings[i].run == nil {
			continue
		}
		for _, c := range bindings[i].commands {
			w, _, _ := strings.Cut(c, " ")
			mays := slices.Contains(localMaySend, w)
			mk := m
			if w == "/leave" || w == "/join" || w == "/create" || w == "/create-private" || w == "/rename" || w == "/topic" || w == "/invite" || w == "/remove" {
				mk = norooms
			}
			if sends := mk.localRow(w, []string{w, "x"}) == nil; sends != mays {
				t.Errorf("%s: localRow sends %v, in localMaySend %v", w, sends, mays)
			}
			if hidden := hiddenCommand(w[1:] + " x"); hidden == mays {
				t.Errorf("%s x: hidden %v", w, hidden)
			}
		}
	}
	for _, w := range localMaySend {
		if commandRow(w) == nil {
			t.Errorf("%s in localMaySend has no local row", w)
		}
	}
	for _, w := range []string{"upload", "notify on"} {
		if !hiddenCommand(w) || !keptBack("/"+strings.Fields(w)[0]) {
			t.Errorf("%s not kept back", w)
		}
	}
}

// C3 (B2): a name sanitize would change is marked [≈], and Enter on it
// inserts nothing and says why; the hint and description lose their
// controls and line breaks.
func TestCompletionServerEntries(t *testing.T) {
	m, s, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, sc("kick", "@user", "Remove"), sc("ki\u200bck", "@user", "Remove quietly"),
		sc("note", "a\nb\tc", "line one\nline two\x1b[2J"))
	keys(m, typed("k")...)
	// Local /keys, then /kick, then the marked one.
	if got := commandRows(m); !slices.Equal(got, []string{"/keys", "/kick", "/ki\u200bck"}) {
		t.Fatalf("rows %q", got)
	}
	scr := ansi.Strip(screen(m))
	if !strings.Contains(scr, "[≈] /kick @user") {
		t.Errorf("no mark:\n%s", scr)
	}
	cpress(m, "down", "down")
	cpress(m, "enter")
	if string(m.draft) != "/k" || m.notice == nil || !strings.Contains(m.notice.text.String(), "this command's name holds characters that cannot be typed safely; not inserted") || len(s.cmds) != 0 {
		t.Errorf("draft %q, notice %v, sent %q", string(m.draft), m.notice, s.cmdTexts())
	}
	if !m.compShown() {
		t.Error("the popup closed on a refused row")
	}
	// A plain row inserts, and its hint and description are one line.
	typeFresh(m, "/no")
	_, rows, _ := m.compState()
	if len(rows) != 1 || rows[0].hint != "a b c" || rows[0].desc != "line one line two" {
		t.Errorf("rows %+v", rows)
	}
	// ASCII: the mark is [~=].
	a, _, _ := cmdShell(Options{ASCII: true}, 100, 30)
	keys(a, "/")
	answer(a, 0, 1, sc("ki\u200bck", "", ""))
	keys(a, typed("ki")...)
	if scr := ansi.Strip(screen(a)); !strings.Contains(scr, "[~=] /kick") {
		t.Errorf("ASCII mark:\n%s", scr)
	}
}

// C4 (B2): 1,000 commands keep 200, listed after the local rows, and
// `/w` says `of 200+` in the edge; a 100 KB hint and description are cut
// to 200 characters once, so no row holds more.
func TestCompletionServerCap(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	big := strings.Repeat("d", 100<<10)
	var cmds []client.ServerCommand
	for i := range 1000 {
		cmds = append(cmds, sc("w"+strconv.Itoa(i), big, big))
	}
	answer(m, 0, 1, cmds...)
	cl := &m.servers[0].cl
	if len(cl.rows) != compServerMax || len(cl.over) != 1000-compServerMax {
		t.Fatalf("kept %d, %d left out", len(cl.rows), len(cl.over))
	}
	for _, r := range cl.rows {
		if utf8.RuneCountInString(r.desc) > compTextMax || utf8.RuneCountInString(r.hint) > compTextMax {
			t.Fatalf("row %q holds %d and %d characters", r.name, utf8.RuneCountInString(r.desc), utf8.RuneCountInString(r.hint))
		}
	}
	if got, want := len(commandRows(m)), len(helpOrder)+compServerMax; got != want {
		t.Errorf("%d rows listed, want %d", got, want)
	}
	typeFresh(m, "/w") // no local row starts with it
	if scr := ansi.Strip(screen(m)); !strings.Contains(scr, "of 200+") {
		t.Errorf("the edge:\n%s", scr)
	}
	// Narrowed: only the entries kept can match, not the thousand.
	typeFresh(m, "/w9")
	for _, r := range commandRows(m) {
		if !strings.HasPrefix(r, "/w9") {
			t.Errorf("row %q", r)
		}
	}
}

// C4 (B2, c2's `+`): the 200 are the server's entries, not the rows
// with apron-tui's: 199 commands are all listed after the local rows,
// with no `+`; after 1,000, `+` says that an entry left out matches the
// word, so `/w19` (w19, w190–w199 kept, none left out) has none (found
// by the code review).
func TestCompletionServerCapEdge(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	var cmds []client.ServerCommand
	for i := range 199 {
		cmds = append(cmds, sc("w"+strconv.Itoa(i), "", ""))
	}
	answer(m, 0, 1, cmds...)
	if got, want := len(commandRows(m)), len(helpOrder)+199; got != want {
		t.Errorf("199: %d rows listed, want %d", got, want)
	}
	if scr := ansi.Strip(screen(m)); !strings.Contains(scr, "of "+strconv.Itoa(len(helpOrder)+199)+" ") {
		t.Errorf("199: the edge:\n%s", scr)
	}

	// One past the cap: the 201st is left out.
	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, "/")
	cmds = nil
	for i := range compServerMax + 1 {
		cmds = append(cmds, sc("w"+strconv.Itoa(i), "", ""))
	}
	answer(m, 0, 1, cmds...)
	if cl := &m.servers[0].cl; len(cl.rows) != compServerMax || !slices.Equal(cl.over, []string{"/w" + strconv.Itoa(compServerMax)}) {
		t.Errorf("201: kept %d, left out %v", len(cl.rows), cl.over)
	}
	if scr := ansi.Strip(screen(m)); !strings.Contains(scr, "of "+strconv.Itoa(len(helpOrder)+compServerMax)+"+") {
		t.Errorf("201 at /: the edge:\n%s", scr)
	}

	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, "/")
	cmds = nil
	for i := range 1000 {
		cmds = append(cmds, sc("w"+strconv.Itoa(i), "", ""))
	}
	answer(m, 0, 1, cmds...)
	if scr := ansi.Strip(screen(m)); !strings.Contains(scr, "of "+strconv.Itoa(len(helpOrder)+compServerMax)+"+") {
		t.Errorf("1,000 at /: the edge:\n%s", scr)
	}
	for _, tc := range []struct {
		word string
		rows int
		plus bool
	}{
		{"/w", compServerMax, true},
		{"/w1", 111, false}, // w1, w10–w19, w100–w199 kept; none left out
		{"/w19", 11, false},
		{"/w2", 11, true}, // w2, w20–w29 kept; w200–w299 left out
	} {
		typeFresh(m, tc.word)
		if got := len(commandRows(m)); got != tc.rows {
			t.Errorf("%s: %d rows, want %d", tc.word, got, tc.rows)
		}
		want := "of " + strconv.Itoa(tc.rows)
		if tc.plus {
			want += "+"
		} else {
			want += " "
		}
		if scr := ansi.Strip(screen(m)); !strings.Contains(scr, want) {
			t.Errorf("%s: the edge has no %q:\n%s", tc.word, want, scr)
		}
	}

	// Past the 200, a hidden name (B1) and a local row's name are
	// skipped before the cap, so they are not left out: their prefixes
	// show no `+`, while /x, whose x160–x199 are left out, does.
	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, "/")
	cmds = nil
	for i := range 20 {
		cmds = append(cmds, sc("re"+strconv.Itoa(i), "", ""), sc("st"+strconv.Itoa(i), "", ""))
	}
	for i := range 200 {
		cmds = append(cmds, sc("x"+strconv.Itoa(i), "", ""))
	}
	cmds = append(cmds, sc("reconnect", "", ""), sc("read", "", ""), sc("status", "", ""))
	answer(m, 0, 1, cmds...)
	for _, tc := range []struct {
		word string
		plus bool
	}{{"/re", false}, {"/st", false}, {"/x", true}} {
		typeFresh(m, tc.word)
		want := "of " + strconv.Itoa(len(commandRows(m)))
		if tc.plus {
			want += "+"
		} else {
			want += " "
		}
		if scr := ansi.Strip(screen(m)); !strings.Contains(scr, want) {
			t.Errorf("skipped past the 200, %s: the edge has no %q:\n%s", tc.word, want, scr)
		}
	}
}

// C5 (S-M11): a name, hint and description holding the hostile payloads
// draw nothing of them, and the marker after each is drawn; a name that
// sanitize changes is marked and inserts nothing.
func TestCompletionServerHostile(t *testing.T) {
	base, _, _ := cmdShell(Options{}, 100, 30)
	keys(base, "/")
	answer(base, 0, 1, sc("plain", "", ""))
	keys(base, typed("pl")...)
	plain := screen(base)
	for _, p := range []string{hostile.All, hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi} {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("ok"+p+"NAME", "hint"+p+"HINT", "desc"+p+"DESC"), sc("x"+p, "", ""))
		keys(m, typed("o")...)
		if !m.compShown() {
			t.Fatal("not shown")
		}
		s := screen(m)
		hostile.Check(t, "server commands popup", s, hostile.Styles(plain))
		scr := ansi.Strip(s)
		for _, mk := range []string{"NAME", "HINT", "DESC"} {
			if !strings.Contains(scr, mk) {
				t.Errorf("no marker %s:\n%s", mk, scr)
			}
		}
		// The asking row's server name too.
		cpress(m, "enter")
		for _, r := range string(m.draft) {
			if r < ' ' || r == 0x7f || strings.ContainsRune(hostile.Bidi, r) {
				t.Errorf("draft %q holds %U", string(m.draft), r)
			}
		}
		if string(m.draft) != "/o" {
			t.Errorf("a hostile name inserted: %q", string(m.draft))
		}
	}
	// The server's name in the asking row.
	m, _, _ := cmdShell(Options{}, 100, 30)
	srvFrame(m, 0, "Chat"+hostile.All+"MARK", cmdCaps...)
	keys(m, typed("/zz")...)
	s := screen(m)
	hostile.Check(t, "asking row", s, hostile.Styles(plain))
	if !strings.Contains(ansi.Strip(s), "MARK") {
		t.Errorf("no marker:\n%s", ansi.Strip(s))
	}
}

// C7 (B3): the first typed or Tab'd `/` on a live connection asks once; a
// second `/` on it asks nothing; a recalled draft, another room's draft
// and a cursor move ask nothing until it is typed in; a paste asks
// nothing until Tab.
func TestCompletionServerAsk(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, typed("/re")...)
	if a.n != 1 || !slices.Equal(a.srv, []int{0}) {
		t.Fatalf("asked %v", a.srv)
	}
	typeFresh(m, "/")
	cpress(m, "esc")
	typeFresh(m, "/")
	if a.n != 1 {
		t.Errorf("a second / asked: %d", a.n)
	}

	// A recalled draft asks nothing; typing in it asks.
	m, _, a = cmdShell(Options{}, 100, 30)
	m.draft = []rune("/re")
	m.setPos(3)
	m.compUntyped()
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if a.n != 0 {
		t.Errorf("a recalled draft asked %d", a.n)
	}
	keys(m, "a")
	if a.n != 1 {
		t.Errorf("typing in it asked %d", a.n)
	}

	// A cursor move closes the popup: nothing asked until Tab.
	m, _, a = cmdShell(Options{}, 100, 30)
	m.draft = []rune("/re")
	m.setPos(3)
	m.compUntyped()
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	cpress(m, "left", "right")
	if a.n != 0 {
		t.Errorf("a cursor move asked %d", a.n)
	}
	cpress(m, "tab")
	if a.n != 1 {
		t.Errorf("Tab after a cursor move asked %d", a.n)
	}

	// Tab asks, after a paste held the popup closed.
	m, _, a = cmdShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: "/re"})
	if a.n != 0 || m.compShown() {
		t.Fatalf("a paste: asked %d, shown %v", a.n, m.compShown())
	}
	cpress(m, "tab")
	if a.n != 1 || !m.compShown() {
		t.Errorf("Tab: asked %d, shown %v", a.n, m.compShown())
	}

	// Tab on a word that matches no row asks, and shows the asking row.
	m, _, a = cmdShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: "/emb"})
	cpress(m, "tab")
	if a.n != 1 || !m.compShown() {
		t.Errorf("Tab on /emb: asked %d, shown %v", a.n, m.compShown())
	}

	// A message that is no command asks nothing.
	m, _, a = cmdShell(Options{}, 100, 30)
	keys(m, typed("hello /re")...)
	keys(m, typed("//")...)
	if a.n != 0 {
		t.Errorf("a message asked %d", a.n)
	}
}

// C8 (B3, B8): not live, a frame without ext:command_list, or with it
// and without command: no request and no asking row; once live, the next
// `/` asks.
func TestCompletionServerNotAsked(t *testing.T) {
	for _, tc := range []struct {
		name string
		caps []string
	}{
		{"neither", []string{"rooms", "history", "command"}},
		{"no command", []string{"rooms", "history", "ext:command_list"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, a := cmdShell(Options{}, 100, 30)
			srvFrame(m, 0, "Example Chat", tc.caps...)
			keys(m, typed("/emb")...)
			if a.n != 0 || strings.Contains(ansi.Strip(screen(m)), "asking") || m.compShown() {
				t.Errorf("asked %d, shown %v", a.n, m.compShown())
			}
			// A frame that lists both: the next `/` asks.
			srvFrame(m, 0, "Example Chat", cmdCaps...)
			typeFresh(m, "/emb")
			if a.n != 1 || !strings.Contains(ansi.Strip(screen(m)), "asking") {
				t.Errorf("with both: asked %d", a.n)
			}
		})
	}
	m, _, a := cmdShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, typed("/emb")...)
	if a.n != 0 || strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Errorf("not live: asked %d", a.n)
	}
	// Live again: the next `/` asks.
	reconnect(m, "lars", "lars")
	typeFresh(m, "/emb")
	if a.n != 1 || !strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Errorf("live: asked %d", a.n)
	}
	// Signed out asks nothing; once signed in and live, the next `/` does.
	m, _, a = cmdShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	// The sign-out took server 0's rooms (the view moved to server 1's);
	// server 0 is not one to ask.
	keys(m, typed("/emb")...)
	if a.n != 0 || m.servers[0].askable() {
		t.Errorf("signed out: asked %d", a.n)
	}
	reconnect(m, "lars", "") // and its room back
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}}}})
	m.goTo(roomRef{0, "general"})
	v := viewOf()
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	if m.currentIndex() != 0 {
		t.Fatalf("signed in: the popup's server is %d", m.currentIndex())
	}
	typeFresh(m, "/emb")
	if a.n != 1 || !slices.Equal(a.srv, []int{0}) || !strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Errorf("signed in: asked %d, of %v", a.n, a.srv)
	}
}

// C9 (B4): while it waits `asking <server>…` is the last row, under the
// matching local rows or alone; the ▶ skips it; alone, Enter sends the
// draft as typed, Tab and the arrows do nothing, Esc closes.
func TestCompletionServerAsking(t *testing.T) {
	m, s, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	scr := ansi.Strip(screen(m))
	if !strings.Contains(scr, "asking Example Chat…") {
		t.Fatalf("no asking row:\n%s", scr)
	}
	// Not counted: len(helpOrder) rows, not one more, and the ▶ wraps
	// over the local rows.
	if want := "1–7 of " + strconv.Itoa(len(helpOrder)); !strings.Contains(scr, want) {
		t.Errorf("the edge:\n%s", scr)
	}
	for range len(helpOrder) {
		cpress(m, "down")
	}
	if _, chosen := compNames(m); chosen != "/keys" {
		t.Errorf("the ▶ wrapped to %q", chosen)
	}
	cpress(m, "up")
	if _, chosen := compNames(m); chosen != "/quit" {
		t.Errorf("up: %q", chosen)
	}

	// Alone.
	typeFresh(m, "/emb")
	scr = ansi.Strip(screen(m))
	if !m.compShown() || len(commandRows(m)) != 0 || !strings.Contains(scr, "asking Example Chat…") {
		t.Fatalf("alone: shown %v, rows %q:\n%s", m.compShown(), commandRows(m), scr)
	}
	for _, k := range []string{"tab", "shift+tab", "up", "down", "ctrl+n", "ctrl+p"} {
		cpress(m, k)
		if !m.compShown() || string(m.draft) != "/emb" {
			t.Errorf("%s: shown %v, draft %q", k, m.compShown(), string(m.draft))
		}
	}
	cpress(m, "esc")
	if m.compShown() || string(m.draft) != "/emb" {
		t.Errorf("Esc: shown %v, draft %q", m.compShown(), string(m.draft))
	}
	typeFresh(m, "/emb")
	cpress(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/emb"}) || len(m.draft) != 0 {
		t.Errorf("Enter: sent %q, draft %q", s.cmdTexts(), string(m.draft))
	}
}

// C10 (B5): the answer while the popup is open on `/` adds the rows and
// keeps the ▶ on its row; closed by Esc it stays closed; on a `#` word or
// a non-`/` draft the list is kept for the next `/`; under a question the
// popup is back after the answer with the new rows.
func TestCompletionServerAnswerStates(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	cpress(m, "down", "down")
	if _, c := compNames(m); c != "/mute" {
		t.Fatalf("▶ on %q", c)
	}
	answer(m, 0, 1, answerList...)
	if _, c := compNames(m); c != "/mute" || !m.compShown() {
		t.Errorf("after the answer: ▶ on %q, shown %v", c, m.compShown())
	}
	if strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Error("the asking row stayed")
	}
	if n := len(commandRows(m)); n != len(helpOrder)+2 {
		t.Errorf("%d rows", n)
	}

	// Closed by Esc: stays closed.
	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, typed("/emb")...)
	cpress(m, "esc")
	answer(m, 0, 1, answerList...)
	if m.compShown() {
		t.Error("the answer opened a closed popup")
	}
	cpress(m, "tab")
	if !m.compShown() || len(commandRows(m)) != 2 {
		t.Errorf("Tab: shown %v, rows %q", m.compShown(), commandRows(m))
	}

	// Closed by a choice.
	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, typed("/rea")...)
	cpress(m, "enter")
	answer(m, 0, 1, answerList...)
	if m.compShown() || string(m.draft) != "/read " {
		t.Errorf("after a choice: shown %v, draft %q", m.compShown(), string(m.draft))
	}

	// A `#` word, and a draft that is no `/` word: the list is kept.
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	typeFresh(m, "#o")
	answer(m, 0, 1, answerList...)
	if !m.servers[0].cl.have || strings.Contains(ansi.Strip(screen(m)), "embed-terminal") {
		t.Errorf("have %v", m.servers[0].cl.have)
	}
	typeFresh(m, "/emb")
	if got := commandRows(m); !slices.Equal(got, []string{"/embed-terminal", "/embed-append"}) || a.n != 1 {
		t.Errorf("rows %q, asked %d", got, a.n)
	}

	// Under a status-bar question the popup is back after the answer.
	m, _, _ = cmdShell(Options{}, 100, 30)
	feed(m, outboxOf(written(post(1, "a", client.Sending), m.clock()), post(2, "b", client.Queued)))
	keys(m, typed("/emb")...)
	cpress(m, "ctrl+c")
	if m.confirm == nil {
		t.Fatal("no question")
	}
	answer(m, 0, 1, answerList...)
	cpress(m, "n")
	if m.confirm != nil || !m.compShown() || !slices.Equal(commandRows(m), []string{"/embed-terminal", "/embed-append"}) {
		t.Errorf("after the question: shown %v, rows %q", m.compShown(), commandRows(m))
	}
}

// C11 (B6): an error reply, no reply in 30 s and a malformed result each
// give local rows only, one log line, and no second request on the
// connection; a late answer for the same request is dropped.
func TestCompletionServerFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   client.CommandList
		want string
	}{
		{"error", client.CommandList{Seq: 1, Err: &proto.Error{Code: 5, Message: "denied"}}, "command list failed (5): apron-tui's commands only until the next connection"},
		{"timeout", client.CommandList{Seq: 1, NoAnswer: true}, "command list failed (no reply in 30 s): apron-tui's commands only until the next connection"},
		{"bad", client.CommandList{Seq: 1, Bad: true}, "command list failed (bad result): apron-tui's commands only until the next connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, a := cmdShell(Options{}, 100, 30)
			keys(m, typed("/emb")...)
			n := len(m.servers[0].log.entries)
			fail(m, tc.ev)
			if lastLog(m) != tc.want || len(m.servers[0].log.entries) != n+1 {
				t.Errorf("log %q (%d entries, was %d)", lastLog(m), len(m.servers[0].log.entries), n)
			}
			if m.compShown() || strings.Contains(ansi.Strip(screen(m)), "asking") {
				t.Error("the popup stayed")
			}
			keys(m, "/")
			typeFresh(m, "/")
			if got := commandRows(m); !slices.Equal(got, helpOrder) || a.n != 1 {
				t.Errorf("rows %q, asked %d", got, a.n)
			}
			// A late answer: dropped, no second line.
			answer(m, 0, 1, answerList...)
			if len(commandRows(m)) != len(helpOrder) || len(m.servers[0].log.entries) != n+1 {
				t.Error("a late answer was applied")
			}
			// The next connection asks again.
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Live}})
			typeFresh(m, "/")
			if a.n != 2 {
				t.Errorf("next connection: asked %d", a.n)
			}
		})
	}
	// One bad entry is skipped by the client (TestCommandListEntries); here
	// an answer of nothing but hidden names is an answer.
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, sc("keys", "", ""))
	typeFresh(m, "/")
	if a.n != 1 || !m.servers[0].cl.have {
		t.Errorf("asked %d, have %v", a.n, m.servers[0].cl.have)
	}
}

// C12 (B6): the connection lost while waiting: no log line, and the next
// connection's first `/` asks again; the answer of the lost request is
// dropped.
func TestCompletionServerConnLost(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, typed("/emb")...)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	n := len(m.servers[0].log.entries)
	for _, e := range m.servers[0].log.entries {
		if strings.Contains(e.text.String(), "command list") {
			t.Errorf("a line: %q", e.text.String())
		}
	}
	// The reply of the lost request never comes; a stray one is ignored.
	answer(m, 0, 1, answerList...)
	if m.servers[0].cl.have || len(m.servers[0].log.entries) != n {
		t.Error("the lost request's answer was applied")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}}, serverMsg{0, client.StateChanged{State: client.Live}})
	typeFresh(m, "/emb")
	if a.n != 2 || !strings.Contains(ansi.Strip(screen(m)), "asking Example Chat…") {
		t.Errorf("asked %d", a.n)
	}
	answer(m, 0, 2, answerList...)
	if got := commandRows(m); len(got) != 2 {
		t.Errorf("rows %q", got)
	}
}

// reconnect is a reconnect of server 0 as the same user: the states, the
// frame and the sign-in, up to Live.
func reconnect(m *Shell, id, previous string) {
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}},
		serverMsg{0, client.StateChanged{State: client.Connecting}})
	srvFrame(m, 0, "Example Chat", cmdCaps...)
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: id}, Previous: previous}},
		serverMsg{0, client.StateChanged{State: client.Live}})
}

// N149 (interim): a list is kept for one user_id: after a reconnect as
// the same user the kept rows show with no asking row, the new answer
// replaces them, and a failure keeps them, with its log line.
func TestN149_KeptForOneUserID(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, answerList...)
	reconnect(m, "lars", "lars")
	typeFresh(m, "/emb")
	if a.n != 2 {
		t.Fatalf("asked %d", a.n)
	}
	if got := commandRows(m); !slices.Equal(got, []string{"/embed-terminal", "/embed-append"}) {
		t.Errorf("kept rows %q", got)
	}
	if strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Error("an asking row over a kept list")
	}
	answer(m, 0, 2, sc("embed-terminal", "[<new>]", "New text"))
	if _, rows, _ := m.compState(); len(rows) != 1 || rows[0].hint != "[<new>]" {
		t.Errorf("replaced: %+v", rows)
	}
	// A failure keeps the list.
	reconnect(m, "lars", "lars")
	typeFresh(m, "/emb")
	fail(m, client.CommandList{Seq: 3, NoAnswer: true})
	if _, rows, _ := m.compState(); len(rows) != 1 || !strings.HasPrefix(lastLog(m), "command list failed (no reply in 30 s)") {
		t.Errorf("after a failure: %+v, log %q", rows, lastLog(m))
	}
	// Another user_id drops it.
	reconnect(m, "ada", "lars")
	typeFresh(m, "/emb")
	if m.servers[0].cl.have {
		t.Error("kept for another user")
	}
}

// C14 (B8): an identity change, a tokenless guest's new connection,
// sign-out, the account's removal, and a frame dropping ext:command_list or command drop the
// list and a waiting answer; a frame adding them back asks at the next
// `/`.
func TestCompletionServerDropped(t *testing.T) {
	have := func(t *testing.T) (*Shell, *asks) {
		m, _, a := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, answerList...)
		if !m.servers[0].cl.have {
			t.Fatal("no list")
		}
		return m, a
	}
	waiting := func(t *testing.T) (*Shell, *asks) {
		m, _, a := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		return m, a
	}
	events := map[string]func(m *Shell){
		"identity": func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: "lars"}})
		},
		"guest": func(m *Shell) {
			reconnect(m, "guest-9", "lars")
		},
		"sign-out": func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}) },
		"account removal": func(m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut,
				Reason: client.AccountRemovedReason, Err: client.ErrAccountRemoved}})
		},
		"frame without the extension": func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "rooms", "history", "command")
		},
		"frame without command": func(m *Shell) {
			srvFrame(m, 0, "Example Chat", "rooms", "history", "ext:command_list")
		},
	}
	for name, ev := range events {
		t.Run(name+" drops the list", func(t *testing.T) {
			m, _ := have(t)
			ev(m)
			if m.servers[0].cl.have {
				t.Error("the list stayed")
			}
		})
		t.Run(name+" drops the answer", func(t *testing.T) {
			m, _ := waiting(t)
			ev(m)
			answer(m, 0, 1, answerList...)
			if m.servers[0].cl.have {
				t.Error("the answer was applied")
			}
		})
	}
	// A frame that adds them back: asked at the next `/`.
	m, a := have(t)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command")
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	srvFrame(m, 0, "Example Chat", cmdCaps...)
	if a.n != 1 {
		t.Fatalf("asked %d before the next /", a.n)
	}
	typeFresh(m, "/emb")
	if a.n != 2 || !strings.Contains(ansi.Strip(screen(m)), "asking") {
		t.Errorf("asked %d", a.n)
	}
	// A frame with ext:command_list and without command is never asked.
	m, a = have(t)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "ext:command_list")
	typeFresh(m, "/emb")
	if a.n != 1 {
		t.Errorf("asked %d", a.n)
	}
}

// C15 (B9): two servers keep their own lists; moving to the other
// server's room shows its rows, asked there first.
func TestCompletionServerTwoServers(t *testing.T) {
	m, _, a := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, sc("alpha", "", "from one"))
	// Server 1 has its own room, frame and sign-in.
	srvFrame(m, 1, "Home Lab", cmdCaps...)
	feed(m, serverMsg{1, client.SignedIn{You: proto.User{UserID: "lars"}}}, serverMsg{1, client.StateChanged{State: client.Live}})
	var other roomRef
	for _, r := range m.order {
		if r.ref.srv == 1 {
			other = r.ref
			break
		}
	}
	if other.id == "" {
		t.Fatal("no room on server 1")
	}
	m.goTo(other)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	typeFresh(m, "/al")
	if !slices.Equal(a.srv, []int{0, 1}) {
		t.Fatalf("asked %v", a.srv)
	}
	if got := commandRows(m); len(got) != 0 || !strings.Contains(ansi.Strip(screen(m)), "asking Home Lab…") {
		t.Errorf("server 1: rows %q", got)
	}
	answer(m, 1, 2, sc("beta", "", "from two"))
	typeFresh(m, "/")
	if got := commandRows(m); !slices.Contains(got, "/beta") || slices.Contains(got, "/alpha") {
		t.Errorf("server 1 rows %q", got)
	}
	m.goTo(roomRef{0, "general"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	typeFresh(m, "/")
	if got := commandRows(m); !slices.Contains(got, "/alpha") || slices.Contains(got, "/beta") || a.n != 2 {
		t.Errorf("server 0 rows %q, asked %d", got, a.n)
	}
}

// N116 (M3.1c4, B10): a line that is a strict start of a listed server
// name completes on Enter and sends nothing; the name in full sends it.
func TestN116_StartOfServerNameCompletes(t *testing.T) {
	m, s, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/")
	answer(m, 0, 1, answerList...)
	keys(m, typed("emb")...)
	cpress(m, "enter")
	if string(m.draft) != "/embed-terminal " || len(s.cmds) != 0 || len(s.posts) != 0 {
		t.Errorf("Enter: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
	typeFresh(m, "/embed-terminal")
	cpress(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/embed-terminal"}) || len(m.draft) != 0 {
		t.Errorf("in full: draft %q, commands %q", string(m.draft), s.cmdTexts())
	}
}

// B10 (found by the second code review): a server name typed in full
// sends with Enter wherever the server lists it, also after a longer
// name that starts with it, and when the answer comes after the typing.
// A local row that the word starts keeps the ▶ (N116): `/set` completes
// to `/set return ` though the server lists `set`.
func TestCompletionServerTypedInFull(t *testing.T) {
	list := []client.ServerCommand{
		sc("server title", "[<text>]", "Set this server's title"),
		sc("server", "", "Show this server"),
		sc("set", "<name> <value>", "A setting"),
	}
	for _, tc := range []struct {
		name, text, draft string
		after             bool // the answer comes after the typing
		sent              []string
	}{
		{"listed second", "/server", "", false, []string{"/server"}},
		{"answer after the typing", "/server", "", true, []string{"/server"}},
		{"start of the longer", "/server t", "/server title ", false, nil},
		{"local row first", "/set", "/set return ", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := cmdShell(Options{}, 100, 30)
			if tc.after {
				keys(m, typed(tc.text)...)
				answer(m, 0, 1, list...)
			} else {
				keys(m, "/")
				answer(m, 0, 1, list...)
				typeFresh(m, tc.text)
			}
			cpress(m, "enter")
			if string(m.draft) != tc.draft || !slices.Equal(s.cmdTexts(), tc.sent) {
				t.Errorf("Enter on %q: draft %q, commands %q; want %q, %q",
					tc.text, string(m.draft), s.cmdTexts(), tc.draft, tc.sent)
			}
		})
	}
}

// C1, C9: the popup with the server's commands and the asking row, at
// 100×30 and 44×24.
func TestCompletionServerGolden(t *testing.T) {
	list := []client.ServerCommand{
		sc("server", "", "Show this server's title, description, and avatar"),
		sc("server title", "[<text>]", "Set this server's title, or clear it"),
		sc("set", "<name> <value>", "A setting"),
		sc("ki\u200bck", "@user", "Remove a user, quietly"),
		sc("kick", "@user [<reason>]", "Remove a user from this room"),
		sc("embed-terminal", "[<title>]", "Get a link to stream a terminal into this room, such as a build"),
		sc("embed-append", "[<markdown>]", "Get a link to append to a message"),
	}
	for _, tc := range []struct {
		name   string
		draft  string
		answer bool
		keys   []string
	}{
		{"rows", "/s", true, nil},
		{"marked", "/k", true, []string{"down", "down"}},
		{"embed", "/e", true, nil},
		{"asking", "/s", false, nil},
		{"askingAlone", "/emb", false, nil},
		{"askingScrolled", "/", false, []string{"up"}},
	} {
		for _, sz := range []struct{ w, h int }{{100, 30}, {44, 24}} {
			t.Run(tc.name+"_"+strconv.Itoa(sz.w)+"x"+strconv.Itoa(sz.h), func(t *testing.T) {
				m, _, _ := cmdShell(Options{}, sz.w, sz.h)
				m.draft = []rune(tc.draft)
				m.setPos(len(m.draft))
				m.compSync() // as after a key: the word is typed
				if tc.answer {
					answer(m, 0, 1, list...)
				}
				cpress(m, tc.keys...)
				if !m.compShown() {
					t.Fatal("not shown")
				}
				checkGrid(t, m, sz.w, sz.h)
				golden.RequireEqual(t, screen(m))
			})
		}
	}
}

// c4, B7: a new answer while the `/` word shows keeps the ▶ on its
// command by name, not by index; a name that is gone falls back to the
// typed word's row (B10), so a name typed in full still sends.
func TestCompletionServerAnswerReorders(t *testing.T) {
	t.Run("typed in full", func(t *testing.T) {
		m, s, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show this server"), sc("server title", "[<text>]", "Set the title"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/server")
		if _, c := compNames(m); c != "/server" {
			t.Fatalf("▶ on %q", c)
		}
		answer(m, 0, 2, sc("server title", "[<text>]", "Set the title"), sc("server", "", "Show this server"))
		cpress(m, "enter")
		if string(m.draft) != "" || !slices.Equal(s.cmdTexts(), []string{"/server"}) {
			t.Errorf("draft %q, commands %q", string(m.draft), s.cmdTexts())
		}
	})
	t.Run("moved with Down", func(t *testing.T) {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show"), sc("server title", "[<text>]", "Set"), sc("sound", "", "Sound"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/s")
		for i := 0; i < 20; i++ {
			if _, c := compNames(m); c == "/server title" {
				break
			}
			cpress(m, "down")
		}
		if _, c := compNames(m); c != "/server title" {
			t.Fatalf("▶ on %q", c)
		}
		answer(m, 0, 2, sc("sound", "", "Sound"), sc("server", "", "Show"), sc("server title", "[<text>]", "Set"))
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("after the answer ▶ on %q", c)
		}
	})
	t.Run("name gone", func(t *testing.T) {
		m, s, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server x", "", "X"), sc("server", "", "Show"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/server")
		cpress(m, "down")
		if _, c := compNames(m); c != "/server x" {
			t.Fatalf("▶ on %q", c)
		}
		answer(m, 0, 2, sc("server title", "", "Set"), sc("server", "", "Show"))
		if _, c := compNames(m); c != "/server" {
			t.Errorf("▶ on %q", c)
		}
		cpress(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{"/server"}) {
			t.Errorf("commands %q", s.cmdTexts())
		}
	})
	t.Run("closed by Esc", func(t *testing.T) {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show"), sc("server title", "", "Set"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/s")
		for i := 0; i < 20; i++ {
			if _, c := compNames(m); c == "/server title" {
				break
			}
			cpress(m, "down")
		}
		cpress(m, "esc")
		answer(m, 0, 2, sc("server title", "", "Set"), sc("a", "", "a"), sc("server", "", "Show"))
		if m.compShown() {
			t.Error("shown after the answer")
		}
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("▶ on %q", c)
		}
		cpress(m, "tab")
		if !m.compShown() {
			t.Fatal("Tab did not show it")
		}
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("after Tab ▶ on %q", c)
		}
	})
	t.Run("failure", func(t *testing.T) {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show"), sc("server title", "", "Set"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/s")
		for i := 0; i < 20; i++ {
			if _, c := compNames(m); c == "/server title" {
				break
			}
			cpress(m, "down")
		}
		fail(m, client.CommandList{Seq: 2, NoAnswer: true})
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("▶ on %q", c)
		}
	})
	t.Run("under a question", func(t *testing.T) {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show"), sc("server title", "", "Set"))
		reconnect(m, "lars", "lars")
		typeFresh(m, "/s")
		for i := 0; i < 20; i++ {
			if _, c := compNames(m); c == "/server title" {
				break
			}
			cpress(m, "down")
		}
		m.ask(&confirmState{question: "go? y/N", no: func() tea.Cmd { return nil }})
		answer(m, 0, 2, sc("a", "", "a"), sc("server title", "", "Set"), sc("server", "", "Show"))
		keys(m, "n")
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("▶ on %q", c)
		}
	})
	t.Run("another server's answer", func(t *testing.T) {
		m, _, _ := cmdShell(Options{}, 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("server", "", "Show"), sc("server title", "", "Set"))
		srvFrame(m, 1, "Home Lab", cmdCaps...)
		feed(m, serverMsg{1, client.SignedIn{You: proto.User{UserID: "lars"}}}, serverMsg{1, client.StateChanged{State: client.Live}})
		typeFresh(m, "/s")
		for i := 0; i < 20; i++ {
			if _, c := compNames(m); c == "/server title" {
				break
			}
			cpress(m, "down")
		}
		answer(m, 1, 1, sc("zzz", "", "z"))
		if _, c := compNames(m); c != "/server title" {
			t.Errorf("▶ on %q", c)
		}
	})
}

// c4, B7: the ▶ is placed by one rule everywhere (compSel): a row kept
// past the end of the rows shown is the last row, so a new answer finds
// the ▶ on that row's name, not on the bare index.
func TestCompletionServerSelPastRows(t *testing.T) {
	m, _, _ := cmdShell(Options{}, 100, 30)
	keys(m, "/s") // asked of server 0, waiting
	srvFrame(m, 1, "Home Lab", cmdCaps...)
	feed(m, serverMsg{1, client.SignedIn{You: proto.User{UserID: "lars"}}}, serverMsg{1, client.StateChanged{State: client.Live}})
	var other roomRef
	for _, r := range m.order {
		if r.ref.srv == 1 {
			other = r.ref
			break
		}
	}
	m.goTo(other)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	typeFresh(m, "/s")
	var many []client.ServerCommand
	for _, n := range []string{"s1", "s2", "s3", "s4", "s5", "s6", "s7"} {
		many = append(many, sc(n, "", n))
	}
	answer(m, 1, 2, many...)
	cpress(m, slices.Repeat([]string{"down"}, 5)...)
	m.goTo(roomRef{0, "general"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.draft = []rune("/s")
	m.setPos(2)
	m.compSync()
	_, before := compNames(m)
	if got := commandRows(m); len(got) > 3 || before == "" {
		t.Fatalf("rows %q, ▶ on %q", got, before)
	}
	answer(m, 0, 1, sc("s0", "", "s0"), sc("s1", "", "s1"), sc("s2", "", "s2"), sc("s3", "", "s3"), sc("s4", "", "s4"), sc("s5", "", "s5"), sc("s6", "", "s6"))
	if _, c := compNames(m); c != before {
		t.Errorf("▶ on %q, was on %q", c, before)
	}
}

// c4, B4 (the second code review): with room for one list line, a row
// goes before the `asking` row: the ▶ row shows, the edge counts the
// rows (never ` 2–1 of N`) and the window of rows is clamped. The popup
// is drawn over a screen of six lines (a room too short for more),
// which a real terminal's height leaves only with a tall input.
func TestCompletionServerAskingOneLine(t *testing.T) {
	for _, down := range []int{0, 1} {
		m, _, _ := cmdShell(Options{}, 44, 8)
		m.draft = []rune("/s")
		m.setPos(2)
		m.compSync() // two local rows, /status and /set return, and the wait
		cpress(m, slices.Repeat([]string{"down"}, down)...)
		_, chosen := compNames(m)
		out := make([]line, 6)
		m.overlayComplete(out, 44, 6)
		var scr []string
		for _, l := range out {
			scr = append(scr, strings.TrimRight(ansi.Strip(l.styled(true, false)), " "))
		}
		got := strings.Join(scr, "\n")
		if strings.Contains(got, "asking") {
			t.Errorf("down %d: the asking row shows:\n%s", down, got)
		}
		if !strings.Contains(got, "▶ "+chosen) {
			t.Errorf("down %d: no ▶ row for %q:\n%s", down, chosen, got)
		}
		f := regexp.MustCompile(`(\d+)–(\d+) of 2 `).FindStringSubmatch(got)
		if f == nil || f[1] != f[2] || f[1] != strconv.Itoa(down+1) {
			t.Errorf("down %d: the edge:\n%s", down, got)
		}
	}
}
