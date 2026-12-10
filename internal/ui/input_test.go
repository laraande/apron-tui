package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// outbox is what a test shell sent, by server.
type outbox struct {
	posts    []client.Post
	srv      []int
	discards []uint64
	retries  []uint64
	err      error // what the next send returns
	// states are what the session holds for a key, when not what the
	// shell's last OutboxChanged said.
	states map[uint64]client.EntryState
}

// inputShell is the rooms' shell (roomServers) at w×h with a fake clock,
// whose sends and discards are recorded in place of the sessions.
func inputShell(o Options, w, h int) (*Shell, *outbox) {
	servers, ev := roomServers()
	m := shellWith(o, w, h, servers, ev...)
	at := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m.now, m.loc = func() time.Time { return at }, time.UTC
	s := &outbox{}
	m.send = func(i int, p client.Post) (uint64, error) {
		if err := s.err; err != nil {
			s.err = nil
			return 0, err
		}
		s.posts, s.srv = append(s.posts, p), append(s.srv, i)
		return uint64(len(s.posts)), nil
	}
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		srv := &m.servers[i]
		for _, e := range srv.outbox {
			if e.Key == key {
				if st, ok := s.states[key]; ok {
					e.State = st
				}
				return e, true
			}
		}
		return client.OutboxEntry{}, false
	}
	m.retrySend = func(_ int, key uint64) { s.retries = append(s.retries, key) }
	return m, s
}

// texts are the posts' texts.
func (s *outbox) texts() []string {
	var out []string
	for _, p := range s.posts {
		out = append(out, p.Text)
	}
	return out
}

// step moves the fake clock on by d.
func step(m *Shell, d time.Duration) {
	at := m.now().Add(d)
	m.now = func() time.Time { return at }
}

// Enter sends the draft to the current room through the outbox, as
// markdown and without mentions (M3), and clears the input at once
// (docs/DESIGN.md §5.4); a draft of spaces and line breaks sends nothing,
// line breaks at its end go, and // sends a line that starts with /.
func TestSendDraft(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("hello there")...)
	keys(m, "enter")
	if len(m.draft) != 0 || !slices.Equal(s.texts(), []string{"hello there"}) {
		t.Fatalf("draft %q, sent %q", string(m.draft), s.texts())
	}
	if p := s.posts[0]; p.RoomID != m.cur.id || p.Format != "markdown" || p.Mentions != nil || s.srv[0] != 0 {
		t.Errorf("post %+v to server %d, current %v", p, s.srv[0], m.cur)
	}
	keys(m, " ", "ctrl+j", " ", "enter")
	if len(s.posts) != 1 || string(m.draft) != " \n " {
		t.Errorf("blank draft: sent %q, draft %q", s.texts(), string(m.draft))
	}
	keys(m, "ctrl+u", "ctrl+u")
	keys(m, typed("a")...)
	keys(m, "ctrl+j")
	keys(m, typed("b")...)
	keys(m, "ctrl+j", "ctrl+j", "enter")
	keys(m, typed("//topic")...)
	keys(m, "enter")
	if want := []string{"hello there", "a\nb", "/topic"}; !slices.Equal(s.texts(), want) {
		t.Errorf("sent %q, want %q", s.texts(), want)
	}
}

// A line that starts with one / is not sent (commands are M3; the M2.3a
// mockup's decision 6A): the status bar says so, and the draft stays.
func TestSlashLineNotSent(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("/topic hello")...)
	keys(m, "enter")
	if len(s.posts) != 0 || string(m.draft) != "/topic hello" {
		t.Fatalf("sent %q, draft %q", s.texts(), string(m.draft))
	}
	if bar := ansi.Strip(m.status(100).styled(false, true)); !strings.Contains(bar, "/topic not sent: commands come with M3 (// sends it)") {
		t.Errorf("status bar %q", bar)
	}
	keys(m, "ctrl+u")
	keys(m, typed("/set return x")...)
	keys(m, "enter")
	if bar := ansi.Strip(m.status(100).styled(false, true)); !strings.Contains(bar, "/set return cr|lf is the one setting") || len(s.posts) != 0 {
		t.Errorf("status bar %q, sent %q", bar, s.texts())
	}
}

// /set return lf (docs/DESIGN.md §8.3): until quit, a note in the room
// gives the line for config.toml, the draft clears, nothing is sent, and
// the Preferences say where it comes from.
func TestSetReturn(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("/set return lf")...)
	keys(m, "enter")
	if !m.returnLF() || len(m.draft) != 0 || len(s.posts) != 0 {
		t.Fatalf("lf %v, draft %q, sent %q", m.returnLF(), string(m.draft), s.texts())
	}
	if scr := plainScreen(m); !strings.Contains(scr, "Return sends now, until apron-tui quits") || !strings.Contains(scr, `return_key = "lf"`) {
		t.Errorf("no note:\n%s", scr)
	}
	keys(m, typed("/set return cr")...)
	keys(m, "enter")
	if m.returnLF() || m.returnKeyName() != "cr" {
		t.Errorf("cr: lf %v", m.returnLF())
	}
}

// V-UX-3, typed line endings, in a terminal without keyboard enhancements:
// Return (\r) sends; Ctrl+J (\n) is a new line, and the hint names /set
// return lf while no \r came; a \n right after a \r is the same key press;
// with return_key = "lf" a \n sends; a \n on a one-line command runs it;
// with enhancements Ctrl+J is a new line whatever return_key says. Drafts
// and sent text hold \n only.
func TestTypedLineEndings(t *testing.T) {
	hint := "Return made a new line? /set return lf"
	bar := func(m *Shell) string { return ansi.Strip(m.status(100).styled(false, true)) }

	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("hi")...)
	keys(m, "ctrl+j") // a phone terminal's Return
	if string(m.draft) != "hi\n" || !strings.Contains(bar(m), hint) || len(s.posts) != 0 {
		t.Fatalf("lone \\n: draft %q, sent %q, bar %q", string(m.draft), s.texts(), bar(m))
	}
	keys(m, "backspace")
	keys(m, "ctrl+u")
	keys(m, typed("/set return lf")...)
	keys(m, "ctrl+j") // runs: a command is one line
	if !m.returnLF() || strings.Contains(bar(m), hint) {
		t.Fatalf("/set on \\n: lf %v, bar %q", m.returnLF(), bar(m))
	}
	keys(m, typed("sent by lf")...)
	keys(m, "ctrl+j")
	if !slices.Equal(s.texts(), []string{"sent by lf"}) {
		t.Errorf("lf: sent %q", s.texts())
	}

	// \r\n is one press: one send, no line break.
	m, s = inputShell(Options{}, 100, 30)
	keys(m, typed("one")...)
	keys(m, "enter", "ctrl+j")
	keys(m, typed("two")...)
	keys(m, "enter")
	step(m, time.Second)
	keys(m, "ctrl+j") // a real Ctrl+J, later: a new line, and no hint after a \r
	if !slices.Equal(s.texts(), []string{"one", "two"}) || string(m.draft) != "\n" || strings.Contains(bar(m), hint) {
		t.Errorf("\\r\\n: sent %q, draft %q, bar %q", s.texts(), string(m.draft), bar(m))
	}

	// With keyboard enhancements Return and Ctrl+J are different keys.
	m, s = inputShell(Options{ReturnLF: true}, 100, 30)
	feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
	keys(m, typed("a")...)
	keys(m, "ctrl+j")
	keys(m, typed("b")...)
	feed(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	feed(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	keys(m, typed("c")...)
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"a\nb\n\nc"}) || strings.Contains(bar(m), hint) {
		t.Errorf("enhanced: sent %q, bar %q", s.texts(), bar(m))
	}

	// A paste's line breaks, of any kind, are \n in the draft.
	m, s = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: "x\r\ny\rz\n"})
	keys(m, "enter")
	if string(m.draft) != "" || !slices.Equal(s.texts(), []string{"x\ny\nz"}) {
		t.Errorf("paste: draft %q, sent %q", string(m.draft), s.texts())
	}
}

// V-UX-8: in the input, an Alt+key without a binding is Esc, then the key
// (docs/DESIGN.md §8.2): Alt+k enters selection mode and moves up one; a
// bound Alt key (Alt+1) keeps its binding.
func TestAltKeyIsEscThenKey(t *testing.T) {
	m, _ := paneShellRooms()
	keys(m, "esc")
	want := m.pv.sel
	keys(m, "k")
	want2 := m.pv.sel
	keys(m, "i")
	if want == want2 {
		t.Fatal("k did not move: the fixture needs two messages")
	}
	keys(m, "alt+k")
	if badges(m) != "INSERT>SELECT" || m.pv.sel != want2 || len(m.draft) != 0 {
		t.Errorf("Alt+k: stack %s, sel %v (want %v), draft %q", badges(m), m.pv.sel, want2, string(m.draft))
	}
	keys(m, "i", "alt+2")
	if badges(m) != "INSERT" || m.index(m.cur) != 1 {
		t.Errorf("Alt+2: stack %s, room %d", badges(m), m.index(m.cur))
	}
}

// paneShellRooms is the rooms' shell with two messages in the current
// room.
func paneShellRooms() (*Shell, *outbox) {
	m, s := inputShell(Options{}, 100, 30)
	v := viewOf(rec{id: at(0, 9, 0), from: "bob", name: "Bob", text: "one"}, rec{id: at(0, 9, 5), from: "ada", name: "Ada", text: "two"})
	v.RoomID = m.cur.id
	feed(m, serverMsg{0, v})
	return m, s
}

// The draft is per room, in memory (docs/DESIGN.md §8.2, §4.6): it stays
// with its room while another is current, with its cursor.
func TestDraftPerRoom(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	first := m.cur
	keys(m, typed("for the first")...)
	keys(m, "left", "left")
	keys(m, "ctrl+n")
	if m.cur == first || len(m.draft) != 0 {
		t.Fatalf("ctrl+n: current %v, draft %q", m.cur, string(m.draft))
	}
	keys(m, typed("second")...)
	keys(m, "ctrl+p")
	keys(m, "X")
	if m.cur != first || string(m.draft) != "for the firXst" {
		t.Errorf("back: current %v, draft %q", m.cur, string(m.draft))
	}
	keys(m, "ctrl+n")
	if string(m.draft) != "second" {
		t.Errorf("second room's draft %q", string(m.draft))
	}
}

// The input's editing keys (the M2.3a mockup's smaller choices): Left and
// Right by grapheme cluster and over line breaks, Up and Down by the
// draft's lines, Backspace a whole cluster, Ctrl+U the cursor's line; Up
// in an empty input is still selection mode.
func TestEditingKeys(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	family := "\U0001F468\u200d\U0001F469\u200d\U0001F467"
	feed(m, tea.PasteMsg{Content: "ab" + family + "\ncdef\ngh"})
	keys(m, "up") // to line 2, column 2 (from the end of "gh")
	keys(m, "X")
	if got := string(m.draft); got != "ab"+family+"\ncdXef\ngh" {
		t.Fatalf("up: %q", got)
	}
	keys(m, "up", "right", "backspace") // the family as one cluster
	if got := string(m.draft); got != "ab\ncdXef\ngh" {
		t.Errorf("cluster backspace: %q", got)
	}
	keys(m, "down", "ctrl+u")
	if got := string(m.draft); got != "ab\ngh" {
		t.Errorf("ctrl+u: %q", got)
	}
	keys(m, "down", "ctrl+u")
	if got := string(m.draft); got != "ab" {
		t.Errorf("ctrl+u last line: %q", got)
	}
	keys(m, "ctrl+u")
	if len(m.draft) != 0 || badges(m) != "INSERT" {
		t.Errorf("ctrl+u one line: %q, %s", string(m.draft), badges(m))
	}
	keys(m, "ctrl+u", "up") // empty: the member list (M4, nothing), then selection
	if badges(m) != "INSERT>SELECT" {
		t.Errorf("up in an empty input: %s", badges(m))
	}
}

// Typed and pasted text loses its control characters and bidirectional
// controls (S-M11: the widget's part); a tab is a space.
func TestTypedControlsDropped(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: "a\x1b[2J\tb\u202ec\u009b31m\x07"})
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"a[2J bc31m"}) {
		t.Errorf("sent %q", s.texts())
	}
}

// P-m8: a post too large for a frame is not sent; the text stays.
func TestSendTooLarge(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("big")...)
	s.err = &proto.TooLargeError{Size: 300 << 10}
	keys(m, "enter")
	if string(m.draft) != "big" || len(s.posts) != 0 {
		t.Errorf("draft %q, sent %q", string(m.draft), s.texts())
	}
	if bar := ansi.Strip(m.status(100).styled(false, true)); !strings.Contains(bar, "too long to send: 300 KiB, at most 256 KiB") {
		t.Errorf("bar %q", bar)
	}
	s.err = errors.New("boom")
	keys(m, "enter")
	if string(m.draft) != "big" {
		t.Errorf("error: draft %q", string(m.draft))
	}
}

// inputLayout wraps by cells, starts a row at each line break, and puts a
// cursor at the end of a full row at the start of the next.
func TestInputLayout(t *testing.T) {
	for _, tc := range []struct {
		draft  string
		pos, w int
		rows   []string
		cr, cc int
	}{
		{"", 0, 5, []string{""}, 0, 0},
		{"abcde", 5, 5, []string{"abcde", ""}, 1, 0},
		{"abcdef", 3, 5, []string{"abcde", "f"}, 0, 3},
		{"ab\ncd", 3, 5, []string{"ab", "cd"}, 1, 0},
		{"中中中", 3, 4, []string{"中中", "中"}, 1, 2},
		{"a\n", 2, 5, []string{"a", ""}, 1, 0},
	} {
		rows, cr, cc := inputLayout([]rune(tc.draft), tc.pos, tc.w)
		var got []string
		for _, r := range rows {
			got = append(got, r.text)
		}
		if !slices.Equal(got, tc.rows) || cr != tc.cr || cc != tc.cc || !rows[0].first {
			t.Errorf("%q at %d, w %d: %q (%d,%d), want %q (%d,%d)", tc.draft, tc.pos, tc.w, got, cr, cc, tc.rows, tc.cr, tc.cc)
		}
	}
}

// UX-7 and UX-4: the input grows with its text to a third of the screen,
// then scrolls with the cursor, and the rule says what is out of view
// (decisions 1A and 2A); at the four sizes of docs/DESIGN.md §8.1, in
// ASCII, with the line-ending hint, the count and Ctrl+C's warning.
func TestInputGolden(t *testing.T) {
	lines := func(n int) []string {
		var out []string
		for i := range n {
			if i > 0 {
				out = append(out, "ctrl+j")
			}
			out = append(out, typed("line "+string(rune('a'+i))+" of the release notes")...)
		}
		return out
	}
	long := typed(strings.Repeat("a long line that wraps ", 6))
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
		ev   []tea.Msg
	}{
		{"three100", Options{}, 100, 30, append([]string{"enter"}, lines(3)...), nil},
		{"wrap72", Options{}, 72, 24, append([]string{"enter"}, long...), nil},
		{"full100", Options{}, 100, 30, append(append([]string{"enter"}, lines(14)...), "up", "up", "up", "up", "up", "up", "up", "up"), nil},
		{"full60", Options{}, 60, 20, append([]string{"enter"}, lines(10)...), nil},
		{"phone44", Options{}, 44, 26, append([]string{"enter"}, lines(10)...), nil},
		{"ascii", Options{ASCII: true}, 72, 24, append(append([]string{"enter"}, lines(12)...), "up", "up", "up"), nil},
		{"hint", Options{}, 100, 30, append(typed("hi"), "ctrl+j"), nil},
		{"select", Options{}, 72, 24, append(append([]string{"enter"}, lines(3)...), "esc"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := inputShell(tc.o, tc.w, tc.h)
			feed(m, tc.ev...)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// FuzzInputLayout: whatever is typed or pasted, and whatever a failed
// post brings back (S-M11), the draft holds no control character but \n
// and no bidirectional control, every row fits its width, and the cursor
// is on a row, within it.
func FuzzInputLayout(f *testing.F) {
	for _, s := range []string{"", "hello", "a\r\nb\rc\n", "\x1b[2J\u202e\u009b\t", "\U0001F468\u200d\U0001F469\u200d\U0001F467中文", strings.Repeat("中", 50) + "\n\n", "\u0301\u0301e\u0301"} {
		f.Add(s, uint8(10), uint8(3))
	}
	f.Fuzz(func(t *testing.T, s string, w, at uint8) {
		width := int(w)%80 + 2
		m := NewShell(oneServer(), Options{})
		m.insert(s)
		for _, r := range m.draft {
			if r != '\n' && (unicode.IsControl(r) || sanitize.Outgoing(string(r)) == "") {
				t.Fatalf("%q kept %U", s, r)
			}
		}
		b := m.bounds()
		pos := b[int(at)%len(b)]
		rows, cr, cc := inputLayout(m.draft, pos, width)
		if cr < 0 || cr >= len(rows) || cc < 0 || cc > width {
			t.Fatalf("%q w %d at %d: cursor %d,%d in %d rows", s, width, pos, cr, cc, len(rows))
		}
		for _, r := range rows {
			if sanitize.StringWidth(r.text) > width && utf8.RuneCountInString(r.text) > 1 {
				t.Fatalf("%q w %d: row %q is %d cells", s, width, r.text, sanitize.StringWidth(r.text))
			}
		}
	})
}

// N116: the client runs exactly /set return cr|lf and /add-server itself
// (slice M2.3f); every other / line, another /set included, is not sent
// until M3, when it goes to the server as a command (§4.1). /add-server is
// never sent, now or after M3 (B9).
func TestN116_SetReturnAndAddServerAreLocal(t *testing.T) {
	const (
		ran    = iota // /set return ran: the draft is cleared
		signIn        // /add-server ran its sign-in
		usage         // /add-server ran, and gave its usage warning (B2)
		kept          // not run: the M3 notice, or /set's own; the draft stays
	)
	for _, tc := range []struct {
		line string
		want int
	}{
		{"/set return lf", ran},
		{"/set  return   cr ", ran},
		{"/add-server chat2.example", signIn},
		{"/add-server", usage},
		{"/add-server a b", usage},
		{"/set return LF", kept},
		{"/set return lf now", kept},
		{"/set theme dark", kept},
		{"/settings", kept},
		{"/add-servers chat2.example", kept},
		{"/me waves", kept},
	} {
		m, s := inputShell(Options{}, 100, 30)
		fa := withAccounts(m, SignInOutcome{Cancelled: true})
		keys(m, typed(tc.line)...)
		keys(m, "enter")
		notice := ""
		if m.notice != nil {
			notice = m.notice.text.String()
		}
		var ok bool
		switch tc.want {
		case ran:
			ok = len(m.draft) == 0 && m.notice == nil
		case signIn:
			ok = len(fa.runs) == 1 && fa.runs[0].addr == "wss://chat2.example/"
		case usage:
			ok = notice == addUsage && len(fa.runs) == 0
		case kept:
			ok = string(m.draft) == tc.line && len(fa.runs) == 0 &&
				(strings.Contains(notice, "commands come with M3") || strings.Contains(notice, "is the one setting for now"))
		}
		if !ok || len(s.posts) != 0 {
			t.Errorf("%q: draft %q, notice %q, sign-ins %d, sent %q; want outcome %d",
				tc.line, string(m.draft), notice, len(fa.runs), s.texts(), tc.want)
		}
	}
}

// A draft of the same length as the last one measured, but with other
// lines, gets its own height: the height is not taken from a stale cache
// (found in the M2.3a code review: the pane's and the view's heights
// disagreed, and the view indexed past the pane).
func TestInputHeightNotStale(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	keys(m, typed("a")...)
	for _, c := range "bcd" {
		keys(m, "ctrl+j")
		keys(m, typed(string(c))...)
	}
	if h := m.inputHeight(); h != 4 {
		t.Fatalf("height %d, want 4", h)
	}
	keys(m, "enter")
	if len(s.posts) != 1 {
		t.Fatalf("posts %q", s.texts())
	}
	feed(m, tea.PasteMsg{Content: "abc\ndef"})
	if h := m.inputHeight(); h != 2 {
		t.Errorf("height %d, want 2", h)
	}
	if got := strings.Count(m.View().Content, "\n") + 1; got != 30 {
		t.Errorf("view has %d lines, want 30", got)
	}
}

// A post from a server's own row goes to that server, never to the first
// (found in the M2.3a code review).
func TestSendKeepsServer(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
	keys(m, typed("hi")...)
	keys(m, "enter")
	if !slices.Equal(s.srv, []int{1}) || s.posts[0].RoomID != "" {
		t.Errorf("sent to %v: %+v", s.srv, s.posts)
	}
}

// A config.toml that sets return_key = "cr" where it was unset wins over
// /set return lf, as any change of the setting does (found in the M2.3a
// code review).
func TestReloadReturnKeyWins(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	keys(m, typed("/set return lf")...)
	keys(m, "enter")
	if !m.returnLF() {
		t.Fatal("/set return lf did not take")
	}
	m.applyOptions(Options{Prefs: &Prefs{ReturnKey: "cr"}})
	if m.returnLF() || m.returnSet != returnFromConfig {
		t.Errorf("after reload: lf %v, set %v", m.returnLF(), m.returnSet)
	}
}

// The cursor in a cluster that an insert made, such as a ZWJ joining two
// emoji, is drawn where the cluster starts, not at the input's start
// (found in the M2.3a code review).
func TestInputLayoutCursorInCluster(t *testing.T) {
	d := []rune("ab\ncd\U0001F468\u200d\U0001F469")
	_, cr, cc := inputLayout(d, 7, 20) // after the ZWJ, before 👩
	if cr != 1 || cc != 2 {
		t.Errorf("cursor (%d,%d), want (1,2)", cr, cc)
	}
}

// A paste past the draft's limit keeps what fits and says the rest was
// left out (found in the M2.3a code review).
func TestPasteCutSaysSo(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("a", maxDraft+10)})
	if len(m.draft) != maxDraft || m.notice == nil || !strings.Contains(m.notice.text.String(), "left out") {
		t.Errorf("draft %d runes, notice %+v", len(m.draft), m.notice)
	}
}

// A long draft is laid out once per edit: an update that does not change
// it, and the view, use the cached layout (found in the M2.3a code review:
// a 256K draft was laid out three times per frame on the Pi).
func TestInputLayoutCached(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("word ", 2000)})
	m.settleInput()
	if n := testing.AllocsPerRun(10, func() {
		m.settleInput()
		_ = m.inputHeight()
	}); n > 2 { // the prompt's width; a layout makes thousands

		t.Errorf("%v allocations with the draft unchanged", n)
	}
}

// The burst hello\r\n sends hello once, and leaves no line break in the
// input, also where the terminal granted keyboard enhancements (§12 M2,
// V-UX-3). There Ctrl+J is an escape sequence, so a bare \n right after a
// \r is the same Return; found by the M2.3c hand check in rex, which
// grants them.
func TestBurstCRLFOnceEnhanced(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
	keys(m, typed("hello")...)
	keys(m, "enter", "ctrl+j")
	if len(s.posts) != 1 || s.posts[0].Text != "hello" || len(m.draft) != 0 {
		t.Errorf("sent %q, draft %q", s.texts(), string(m.draft))
	}
	step(m, time.Second)
	keys(m, "ctrl+j") // a real Ctrl+J, later: a new line
	if string(m.draft) != "\n" {
		t.Errorf("Ctrl+J later: draft %q", string(m.draft))
	}
}
