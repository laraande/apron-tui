package ui

import (
	"errors"
	"fmt"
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
	cmds     []client.Command
	cmdSrv   []int
	srv      []int
	discards []uint64
	retries  []uint64
	err      error // what the next send returns
	// states are what the session holds for a key, when not what the
	// shell's last OutboxChanged said.
	states map[uint64]client.EntryState
	// gone are the keys the session holds no more (dropped or ended
	// already): discard reports false for them.
	gone map[uint64]bool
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
	m.sendCmd = func(i int, c client.Command) (uint64, error) {
		if err := s.err; err != nil {
			s.err = nil
			return 0, err
		}
		s.cmds, s.cmdSrv = append(s.cmds, c), append(s.cmdSrv, i)
		return uint64(100 + len(s.cmds)), nil
	}
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		if s.gone[key] {
			return client.OutboxEntry{}, false
		}
		srv := &m.servers[i]
		for _, e := range srv.outbox {
			if e.Key == key {
				if st, ok := s.states[key]; ok {
					e.State, e.OpenWrite = st, st == client.Sending
				}
				return e, true
			}
		}
		return client.OutboxEntry{}, false
	}
	m.retrySend = func(_ int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	return m, s
}

// cmdTexts are the commands' texts.
func (s *outbox) cmdTexts() []string {
	var out []string
	for _, c := range s.cmds {
		out = append(out, c.Text)
	}
	return out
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

// mentionDraft is the draft of TestInputGolden's mention cases: a member
// is highlighted, a name, a non-member, a role and a URL's @ are not.
const mentionDraft = "hi @bob and @Bob, @dave, @&ops, https://x.example/@carol @carol"

// Enter sends the draft to the current room through the outbox, as
// markdown and without a mentions field (the text names no member), and clears the input at once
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
	keys(m, "backspace", "backspace", "backspace")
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

// A line that starts with one / goes to the server as a command, in the
// current room, through the outbox (slice M3.1b2, B1, B2): the draft
// clears, the history saves it, and nothing is sent as a message. /set
// return with a bad value is local: its usage warning, the draft kept.
func TestSlashLineGoesToServer(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	keys(m, typed("/motd hello")...)
	keys(m, "enter")
	if len(s.posts) != 0 || len(m.draft) != 0 || !slices.Equal(s.cmdTexts(), []string{"/motd hello"}) {
		t.Fatalf("posts %q, commands %q, draft %q", s.texts(), s.cmdTexts(), string(m.draft))
	}
	if c := s.cmds[0]; c.RoomID != m.cur.id || len(c.Mentions) != 0 || s.cmdSrv[0] != m.cur.srv {
		t.Errorf("command %+v to server %d", c, s.cmdSrv[0])
	}
	if !slices.Equal(m.historyHere(), []string{"/motd hello"}) {
		t.Errorf("history %q", m.historyHere())
	}
	keys(m, typed("/set return x")...)
	keys(m, "enter")
	if bar := ansi.Strip(m.status(100).styled(false, true)); !strings.Contains(bar, "/set return cr|lf") || len(s.posts) != 0 || len(s.cmds) != 1 {
		t.Errorf("status bar %q, sent %q", bar, s.texts())
	}
}

// N116 (B12): a /set line other than /set return goes to the server as a
// command, its line breaks kept (B4); only a line whose first two words
// are /set return runs here.
func TestN116_OtherSetGoesToServer(t *testing.T) {
	for _, line := range []string{"/set", "/set theme dark", "/set\ntheme dark", "/setx return", "/set returns lf", "/set  theme"} {
		m, s := inputShell(Options{}, 100, 30)
		m.draft = []rune(line)
		if feed(m); m.compShown() {
			keys(m, "esc") // "/set" starts "/set return": Enter would choose it (M3.1c1, B5)
		}
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{line}) || len(m.draft) != 0 || m.returnSet != returnFromConfig {
			t.Errorf("%q: commands %q, draft %q, return %v", line, s.cmdTexts(), string(m.draft), m.returnSet)
		}
	}
	m, s := inputShell(Options{}, 100, 30)
	m.draft = []rune("/set return lf")
	keys(m, "enter")
	if len(s.cmds) != 0 || m.returnSet != returnLF {
		t.Errorf("/set return lf: commands %q, return %v", s.cmdTexts(), m.returnSet)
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
	if badges(m) != "WRITE>MESSAGES" || m.pv.sel != want2 || len(m.draft) != 0 {
		t.Errorf("Alt+k: stack %s, sel %v (want %v), draft %q", badges(m), m.pv.sel, want2, string(m.draft))
	}
	keys(m, "i", "alt+2")
	if badges(m) != "WRITE" || m.index(m.cur) != 1 {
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
// rows on screen (M4.1c; here each line is one row), Backspace a whole cluster, Ctrl+U to the line's start; Up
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
	if got := string(m.draft); got != "ab\nXef\ngh" {
		t.Errorf("ctrl+u: %q", got)
	}
	keys(m, "down", "ctrl+u") // at the line's start: the break before it stays
	if got := string(m.draft); got != "ab\nXef\ngh" {
		t.Errorf("ctrl+u at a line's start: %q", got)
	}
	keys(m, "right", "right", "ctrl+u")
	if got := string(m.draft); got != "ab\nXef\n" || badges(m) != "WRITE" {
		t.Errorf("ctrl+u last line: %q, %s", got, badges(m))
	}
	m.clearText()
	keys(m, "ctrl+u", "up") // empty: nothing, then selection
	if badges(m) != "WRITE>MESSAGES" {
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
		{"mention100", Options{}, 100, 30, append(typed(mentionDraft), "esc"), nil},
		{"mention44", Options{}, 44, 26, append(typed(mentionDraft), "esc"), nil},
		{"mentionNocolor", Options{NoColor: true}, 100, 30, append(typed(mentionDraft), "esc"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := inputShell(tc.o, tc.w, tc.h)
			feed(m, tc.ev...)
			if strings.HasPrefix(tc.name, "mention") {
				// #general, whose members are bob and carol (slice M3.3a1, B7).
				m.goTo(roomRef{0, "general"})
				withMembers(m, "bob", "carol")
			}
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// FuzzInputLayout: whatever is typed or pasted, and whatever a failed
// post brings back (S-M11), the draft holds no control character but \n
// and no bidirectional control, every row fits its width as drawn, and the
// cursor is on a row, within it, where the drawn character it is in or
// before starts; a tap there agrees, and End (placesAsDrawn).
func FuzzInputLayout(f *testing.F) {
	for _, s := range []string{"", "hello", "a\r\nb\rc\n", "\x1b[2J\u202e\u009b\t", "\U0001F468\u200d\U0001F469\u200d\U0001F467中文", strings.Repeat("中", 50) + "\n\n", "\u0301\u0301e\u0301"} {
		f.Add(s, uint8(10), uint8(3))
	}
	f.Add("abcd efgh    ij", uint8(2), uint8(4))
	f.Add("\U0001F3FC0 00", uint8(1), uint8(0)) // a skin tone alone
	// Marks that are not drawn, U+2028 and U+FEFF (fix-arabic-sign-cursor-cell).
	for _, s := range []string{"ab\u06dd12 \u060034", "ab\u2028cd\u2028ef", "\U0001F1FA\uFEFF\U0001F1F8 a\uFEFF\u0301", "\U0001F468\u200d\u06dd\U0001F469\u2029\u0301 \u0d4e",
		"\U0001F1FA\uFEFF" + strings.Repeat("\U0001F1FA", 12), "abcd  \uFEFF  ef", "abcd\u2028ef"} {
		f.Add(s, uint8(2), uint8(3))
		f.Add(s, uint8(30), uint8(5))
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
		if cr < 0 || cr >= len(rows) || cc < 0 || cc >= width {
			t.Fatalf("%q w %d at %d: cursor %d,%d in %d rows", s, width, pos, cr, cc, len(rows))
		}
		if err := wholeRows(rows, m.draft); err != "" {
			t.Fatalf("%q w %d: %s", s, width, err)
		}
		for _, r := range rows {
			if n := dimRange(r, 0, 0, nil).width(); n > width && drawnClusters(r) > 1 {
				t.Fatalf("%q w %d: row %q draws %d cells", s, width, r.text, n)
			}
		}
		rows, _, _ = inputLayout(m.draft, -1, width)
		if err := placesAsDrawn(m.draft, b, rows, min(cr, len(rows)-1), width); err != "" {
			t.Fatalf("%q w %d: %s", s, width, err)
		}
		if len(b) > 200 {
			return
		}
		// Through the draft, the cursor never goes back.
		lr, lc := 0, 0
		for _, p := range b {
			_, cr, cc := inputLayout(m.draft, p, width)
			if cr < lr || cr == lr && cc < lc {
				t.Fatalf("%q w %d: cursor at %d,%d for rune %d, after %d,%d", s, width, cr, cc, p, lr, lc)
			}
			lr, lc = cr, cc
		}
	})
}

// placesAsDrawn says what is wrong with the places of row k, "" for nothing
// (F3). The cursor before each of bounds shows where the drawn cluster that
// covers the place starts, by the drawn row alone; a tap on a cluster gives
// the first place that shows there, or where none does the one before; End
// is the last of those places. The draft holds no tab.
func placesAsDrawn(draft []rune, bounds []int, rows []inputRow, k, width int) string {
	r := rows[k]
	text := []rune(r.text)
	if len(text) > 300 {
		return "" // a row of spaces not drawn
	}
	whole := drawnText(inputRow{text: r.text})
	starts, cells := []int{0}, []int{0} // of the drawn clusters, and the end
	sanitize.Clusters(whole, func(c string, w int) bool {
		starts = append(starts, starts[len(starts)-1]+len(c))
		cells = append(cells, cells[len(cells)-1]+w)
		return true
	})
	first := map[int]int{} // the first place in each cluster
	far := 0               // the last cluster End may be at
	for _, p := range bounds {
		if p < r.off || p >= r.off+len(text) {
			continue
		}
		// The x keeps what is dropped only at a row's end.
		before := strings.TrimSuffix(drawnText(inputRow{text: string(text[:p-r.off]) + "x"}), "x")
		i := len(starts) - 1
		for starts[i] > len(before) {
			i--
		}
		if _, ok := first[i]; !ok {
			first[i] = p
		}
		want := min(cells[i], width-1)
		if _, cr, cc := inputLayout(draft, p, width); cr != k || cc != want {
			return fmt.Sprintf("rune %d shows at %d,%d, not %d,%d", p, cr, cc, k, want)
		}
		if cells[i] < max(cells[len(cells)-1], width) { // else the row is full, and nothing is drawn after it
			far = i
		}
	}
	for x := range min(cells[len(cells)-1], width) {
		i := len(cells) - 1
		for cells[i] > x {
			i--
		}
		for {
			if _, ok := first[i]; ok {
				break
			}
			i--
		}
		if got := rowPlace(rows, k, x); got != first[i] {
			return fmt.Sprintf("a tap on %d,%d gives rune %d, not %d", k, x, got, first[i])
		}
	}
	if _, end := rowEnds(rows, k); k+1 < len(rows) && rows[k+1].off == r.off+len(text) && end != first[far] {
		return fmt.Sprintf("End of row %d at rune %d, not %d", k, end, first[far])
	}
	return ""
}

// drawnClusters is how many grapheme clusters with cells row r draws: one
// alone may be wider than the row.
func drawnClusters(r inputRow) int {
	n := 0
	sanitize.Clusters(drawnText(r), func(_ string, w int) bool {
		if w > 0 {
			n++
		}
		return true
	})
	return n
}

// wholeRows says what is wrong with rows as draft's, "" for nothing: every
// character is in exactly one row, each row starting where the one before
// it ends or after a line break, and what a row leaves out is the space
// bar's spaces, and characters not drawn (M4.1c, B2; F4 of
// fix-arabic-sign-cursor-cell).
func wholeRows(rows []inputRow, draft []rune) string {
	var all strings.Builder
	next := 0
	for i, r := range rows {
		if r.off == next+1 {
			all.WriteByte('\n')
			next++
		}
		if r.off != next {
			return fmt.Sprintf("row %d starts at %d, not %d", i, r.off, next)
		}
		all.WriteString(r.text)
		next += utf8.RuneCountInString(r.text)
		if rest := r.text[len(r.drawn()):]; strings.Trim(lineDrawn(rest), " ") != "" || strings.ContainsAny(rest, "\u2028\u2029") {
			return fmt.Sprintf("row %q leaves out %q", r.text, rest)
		}
	}
	if all.String() != string(draft) {
		return fmt.Sprintf("rows hold %q of %q", all.String(), string(draft))
	}
	return ""
}

// N116: the client runs exactly /set return cr|lf and /add-server itself
// (slice M2.3f); every other / line, another /set included, goes to the
// server as a command (§4.1; slice M3.1b2, B12). /add-server is never
// sent (B9).
func TestN116_SetReturnAndAddServerAreLocal(t *testing.T) {
	const (
		ran      = iota // /set return ran: the draft is cleared
		signIn          // /add-server ran its sign-in
		usage           // /add-server ran, and gave its usage warning (B2)
		kept            // not run: /set return's usage; the draft stays
		toServer        // sent as a command: the draft is cleared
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
		{"/set theme dark", toServer},
		{"/set", toServer},
		{"/settings", toServer},
		{"/add-servers chat2.example", toServer},
		{"/me waves", toServer},
	} {
		m, s := inputShell(Options{}, 100, 30)
		fa := withAccounts(m, SignInOutcome{Cancelled: true})
		keys(m, typed(tc.line)...)
		if m.compShown() {
			keys(m, "esc") // "/set" starts "/set return": Enter would choose it (M3.1c1, B5)
		}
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
			ok = string(m.draft) == tc.line && len(fa.runs) == 0 && notice == "/set return cr|lf" && len(s.cmds) == 0
		case toServer:
			ok = len(m.draft) == 0 && len(fa.runs) == 0 && slices.Equal(s.cmdTexts(), []string{tc.line})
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
	feed(m, tea.PasteMsg{Content: strings.Repeat("a", maxDraft)})
	if len(m.draft) != maxDraft || m.notice != nil {
		t.Errorf("exactly the limit: draft %d runes, notice %+v", len(m.draft), m.notice)
	}
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("a", maxDraft+1)})
	if len(m.draft) != maxDraft || m.notice == nil || !strings.Contains(m.notice.text.String(), "the input holds at most 256 KiB: the rest was left out") {
		t.Errorf("one past: draft %d runes, notice %+v", len(m.draft), m.notice)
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

// Return sent as \r\n chooses in the Ctrl+K switcher or the Ctrl+R
// history popup once: the \r chooses, and the \n that follows it is the
// same press, not a line break in the input it lands in, with keyboard
// enhancements or without. A Ctrl+J a moment later is a new line again.
func TestCRLFEnterInPopups(t *testing.T) {
	for _, enhanced := range []bool{false, true} {
		for _, tc := range []struct {
			name  string
			shell func() *Shell
			open  []string
			want  string // the draft after the Enter
		}{
			{"switcher", func() *Shell {
				m, _ := inputShell(Options{}, 100, 26)
				return m
			}, append([]string{"ctrl+k"}, typed("rand")...), ""},
			{"history popup", func() *Shell {
				return histShellAt(Options{}, 100, 24, sample...)
			}, []string{"ctrl+r"}, "lunch?"},
		} {
			m := tc.shell()
			if enhanced {
				feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
			}
			was := m.cur
			keys(m, tc.open...)
			keys(m, "enter", "ctrl+j")
			if tc.name == "switcher" && m.cur == was {
				t.Errorf("%s, enhanced %v: still in %q; want another room", tc.name, enhanced, was.id)
			}
			if badges(m) != "WRITE" || string(m.draft) != tc.want || m.lfHint {
				t.Errorf("%s, enhanced %v: Enter then its \\n: stack %s, draft %q, lf hint %v; want WRITE, %q, no hint",
					tc.name, enhanced, badges(m), string(m.draft), m.lfHint, tc.want)
			}
			step(m, time.Second)
			keys(m, "ctrl+j") // a real Ctrl+J, later: a new line
			if string(m.draft) != tc.want+"\n" {
				t.Errorf("%s, enhanced %v: Ctrl+J later: draft %q; want %q", tc.name, enhanced, string(m.draft), tc.want+"\n")
			}
		}
	}
}

// Return then its \n, in each mode that has an Enter: no line break lands
// in any draft, and the \n has no effect of its own (F1), with keyboard
// enhancements or without. Each case checks first that its mode is open,
// and that its Enter is marked, also where a \n would do nothing there.
func TestCRLFEnterEveryMode(t *testing.T) {
	type outcome struct {
		draft, stack string
		mutes        int
		cur, cursor  roomRef // the room shown, the sidebar cursor's
		top          int     // the view overlay's scroll
	}
	for _, enhanced := range []bool{false, true} {
		input := func() (*Shell, *[]sent) {
			m, _ := inputShell(Options{}, 100, 26)
			return m, &[]sent{}
		}
		mute := func() (*Shell, *[]sent) { return muteShell(Options{}, 100, 26, false) }
		view := func() (*Shell, *[]sent) { return paneShell(Options{}, 80, 20, sampleRecs()...), &[]sent{} }
		for _, tc := range []struct {
			name  string
			shell func() (*Shell, *[]sent) // the menus' records what they send
			open  func(m *Shell)
			top   string // the stack before the Enter
		}{
			{"input", input, func(m *Shell) {}, "WRITE"},
			{"selection", input, func(m *Shell) { keys(m, "esc") }, "WRITE>MESSAGES"},
			{"sidebar cursor", input, func(m *Shell) { keys(m, "esc", "left", "j") }, "WRITE>MESSAGES>ROOMS"},
			{"switcher", input, func(m *Shell) { keys(m, "ctrl+k") }, "WRITE>SWITCH"},
			{"history popup", input, func(m *Shell) { keys(m, "ctrl+r") }, "WRITE>HISTORY"},
			{"menu", mute, func(m *Shell) { keys(m, "esc", "left", "m") }, "WRITE>MESSAGES>ROOMS"},
			{"question", input, func(m *Shell) {
				m.ask(&confirmState{question: "go? y/N", no: func() tea.Cmd { return nil }})
			}, "WRITE>"}, // a question has no badge
			{"help", input, func(m *Shell) { m.openHelp() }, "WRITE>HELP"},
			{"preferences", input, func(m *Shell) { m.openPrefs() }, "WRITE>PREFS"},
			{"server panel", input, func(m *Shell) { m.openServer() }, "WRITE>SERVER"},
			{"view overlay", view, func(m *Shell) { keys(m, "esc", "v") }, "WRITE>MESSAGES>VIEW"},
		} {
			m, got := tc.shell()
			if enhanced {
				feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
			}
			tc.open(m)
			if badges(m) != tc.top || (tc.name == "menu") != (m.menu != nil) {
				t.Fatalf("%s, enhanced %v: stack %s, menu %v; want %s open", tc.name, enhanced, badges(m), m.menu != nil, tc.top)
			}
			keys(m, "enter")
			if !m.justCR || !m.lastEnter.Equal(m.clock()) {
				t.Errorf("%s, enhanced %v: Enter not marked as a \\r", tc.name, enhanced)
			}
			now := func() outcome {
				return outcome{string(m.draft), badges(m), len(*got), m.cur, m.cursor, m.viewer.top}
			}
			want := now()
			keys(m, "ctrl+j")
			if have := now(); have != want || strings.Contains(have.draft, "\n") || m.lfHint {
				t.Errorf("%s, enhanced %v: after Enter %+v, after its \\n %+v, hint %v",
					tc.name, enhanced, want, have, m.lfHint)
			}
		}
	}
}

// The welcome screen's question (N79) takes its keys before the welcome
// screen: Enter answers it and is marked, and the \n after it does
// nothing on the welcome screen (F1, F4; the second code review).
func TestCRLFEnterWelcomeQuestion(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	at := time.Now()
	m.now = func() time.Time { return at }
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://chat.example/ws")...)
	keys(m, "enter")
	if !m.asking() {
		t.Fatal("no question")
	}
	keys(settled(m), "enter")
	if m.asking() || !m.justCR || !m.lastEnter.Equal(m.clock()) {
		t.Fatalf("Enter on the question: asking %v, justCR %v; want it answered and marked", m.asking(), m.justCR)
	}
	says := slices.Clone(m.welcomeSays)
	keys(m, "ctrl+j")
	if !m.welcome || m.asking() || string(m.addr) != "ws://chat.example/ws" || len(fa.runs) != 0 || !slices.Equal(m.welcomeSays, says) {
		t.Errorf("its \n: welcome %v, asking %v, addr %q, runs %d, says %q", m.welcome, m.asking(), string(m.addr), len(fa.runs), m.welcomeSays)
	}
}

// In legacy mode a \r in a popup ends the /set return lf hint; the \n
// that selection mode remaps to Enter (return_key = "lf") is no \r and
// stays unmarked (F2, F1).
func TestCRInPopupEndsLFHint(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 26)
	keys(m, "ctrl+j") // a lone \n in the input: the hint shows
	if !m.lfHint || m.sawCR {
		t.Fatalf("a lone \\n: hint %v, sawCR %v; want the hint", m.lfHint, m.sawCR)
	}
	step(m, time.Second)
	keys(m, "ctrl+k", "enter")
	if m.lfHint || !m.sawCR {
		t.Errorf("a \\r in the switcher: hint %v, sawCR %v; want it gone", m.lfHint, m.sawCR)
	}
	step(m, time.Second)
	keys(m, "ctrl+j")
	if m.lfHint {
		t.Errorf("a \\n after a \\r in the switcher brought the hint back")
	}
	m, _ = inputShell(Options{ReturnLF: true}, 100, 26)
	keys(m, "esc", "ctrl+j")
	if m.sawCR || m.justCR {
		t.Errorf("remapped \\n in selection mode marked as a \\r: sawCR %v, justCR %v", m.sawCR, m.justCR)
	}
}

// Bubble Tea takes the \n of a \r\n only after the \r's Update and the
// frame drawn after it, and a room switch and its first frame may take
// longer than crlfWindow on the Pi: the window counts from the end of
// that frame. A later frame moves nothing (the second code review).
func TestCRLFEnterSlowFrame(t *testing.T) {
	for _, enhanced := range []bool{false, true} {
		open := func() *Shell {
			m, _ := inputShell(Options{}, 100, 26)
			if enhanced {
				feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
			}
			keys(m, "ctrl+k")
			keys(m, typed("rand")...)
			keys(m, "enter")
			return m
		}
		m := open()
		step(m, 100*time.Millisecond) // the switch and its frame
		m.View()
		keys(m, "ctrl+j")
		if string(m.draft) != "" || m.lfHint {
			t.Errorf("enhanced %v: a slow switch, then its \\n: draft %q, hint %v; want \"\", no hint", enhanced, string(m.draft), m.lfHint)
		}
		m = open()
		m.View()
		step(m, time.Second)
		m.View() // a later frame: a record came
		keys(m, "ctrl+j")
		if string(m.draft) != "\n" {
			t.Errorf("enhanced %v: Ctrl+J a second after the frame: draft %q; want a new line", enhanced, string(m.draft))
		}
	}
}

// Esc then Return, typed quickly through a multiplexer, arrives as
// Alt+Enter, ESC and a \r (V-UX-8): its \r is a Return like any other,
// and the \n of a \r\n after it is the same press (the second code
// review).
func TestCRLFAltEnter(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 26)
	keys(m, typed("hi")...)
	feed(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	keys(m, "ctrl+j")
	if string(m.draft) != "hi\n" || m.lfHint || !m.sawCR {
		t.Errorf("Alt+Enter then its \\n: draft %q, hint %v, sawCR %v; want \"hi\\n\", no hint, a \\r seen", string(m.draft), m.lfHint, m.sawCR)
	}
	step(m, time.Second)
	keys(m, "ctrl+j")
	if string(m.draft) != "hi\n\n" {
		t.Errorf("Ctrl+J later: draft %q; want \"hi\\n\\n\"", string(m.draft))
	}
}

// In legacy mode the Return that signs in on the welcome screen is a \r
// too: after the sign-in, a Ctrl+J in a room's input makes a new line
// and shows no /set return lf hint (docs/DESIGN.md §8.3, "The hint").
func TestWelcomeReturnEndsLFHint(t *testing.T) {
	hint := "Return made a new line? /set return lf"
	m := shellWith(Options{}, 100, 30, nil)
	at := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m.now, m.loc = func() time.Time { return at }, time.UTC
	withAccounts(m, SignInOutcome{User: ada()})
	keys(m, typed("chat.example")...)
	finish(t, m, keys(m, "enter"))
	if m.welcome {
		t.Fatal("still on the welcome screen after the sign-in")
	}
	feed(m,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history"}}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}}}},
		serverMsg{0, client.RoomRecovered{RoomID: "general"}},
	)
	at = at.Add(time.Second)
	keys(m, typed("hi")...)
	keys(m, "ctrl+j")
	bar := ansi.Strip(m.status(100).styled(false, true))
	if string(m.draft) != "hi\n" || m.lfHint || strings.Contains(bar, hint) {
		t.Errorf("Ctrl+J after a Return on the welcome screen: draft %q, hint %v, bar %q; want a new line and no hint",
			string(m.draft), m.lfHint, bar)
	}
}

// Any Return on the welcome screen is a \r in legacy mode, also one under
// an address that does not parse (no sign-in starts), and so is Alt+Enter
// (a real one, or Esc then Return typed quickly: docs/DESIGN.md §8.3); a
// \r clears a hint already showing. Alt+Enter signs in as Return does:
// Esc does nothing on the welcome screen. With keyboard enhancements
// Return is no \r and marks nothing, as past the welcome screen.
func TestWelcomeReturnMarksCR(t *testing.T) {
	for _, tc := range []struct {
		name     string
		enhanced bool
		addr     string
		key      string
		hint     bool // the /set return lf hint showing before the key
		want     bool
		signIn   bool // a sign-in starts
	}{
		{"legacy, no address", false, "", "enter", false, true, false},
		{"legacy, an address that does not parse", false, "ws://[", "enter", false, true, false},
		{"legacy, a hint showing", false, "", "enter", true, true, false},
		{"legacy, Alt+Enter", false, "", "alt+enter", true, true, false},
		{"legacy, Alt+Enter under an address", false, "chat.example", "alt+enter", false, true, true},
		{"enhanced, an address", true, "chat.example", "enter", false, false, true},
		{"enhanced, Alt+Enter under an address", true, "chat.example", "alt+enter", false, false, true},
	} {
		m := shellWith(Options{}, 72, 18, nil)
		at := time.Now()
		m.now = func() time.Time { return at }
		m.enhanced = tc.enhanced
		m.lfHint = tc.hint
		withAccounts(m, SignInOutcome{Cancelled: true})
		keys(m, typed(tc.addr)...)
		feed(m, ckey(tc.key))
		if !m.justCR || !m.lastEnter.Equal(at) {
			// In either mode: the \n of a \r\n after it is dropped.
			t.Errorf("%s: justCR %v, lastEnter %v; want it marked as a press", tc.name, m.justCR, m.lastEnter)
		}
		if m.sawCR != tc.want || m.lfHint {
			t.Errorf("%s: sawCR %v, hint %v; want sawCR %v, no hint", tc.name, m.sawCR, m.lfHint, tc.want)
		}
		if m.signing != tc.signIn || !m.welcome {
			t.Errorf("%s: signing in %v, welcome screen %v; want signing in %v, the welcome screen", tc.name, m.signing, m.welcome, tc.signIn)
		}
	}
}

// With return_key = "lf", in legacy mode, a \n on the welcome screen signs
// in as Return does, and is no \r: it leaves the hint's state alone
// (docs/DESIGN.md §8.3). With "cr", or with keyboard enhancements, it does
// nothing there. The \n of a \r\n is the Return's press, dropped.
func TestWelcomeLFSignsIn(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lf       bool
		enhanced bool
		signIn   bool
	}{
		{"legacy, lf", true, false, true},
		{"legacy, cr", false, false, false},
		{"enhanced, lf", true, true, false},
	} {
		m := shellWith(Options{ReturnLF: tc.lf}, 72, 18, nil)
		m.enhanced = tc.enhanced
		m.lfHint = true // no \r: the hint's state stays as it was
		fa := withAccounts(m, SignInOutcome{Cancelled: true})
		keys(m, typed("chat.example")...)
		feed(m, ckey("ctrl+j"))
		if m.signing != tc.signIn || len(fa.runs) != 0 && !tc.signIn {
			t.Errorf("%s: signing in %v; want %v", tc.name, m.signing, tc.signIn)
		}
		if m.sawCR || !m.lfHint || string(m.addr) != "chat.example" {
			t.Errorf("%s: sawCR %v, hint %v, addr %q; want no \\r, the hint kept, the address kept", tc.name, m.sawCR, m.lfHint, string(m.addr))
		}
	}

	// The \n of a \r\n after a Return that answered the welcome
	// screen's question is dropped: with "lf" it would sign in again and
	// ask again.
	m := shellWith(Options{ReturnLF: true}, 72, 18, nil)
	at := time.Now()
	m.now = func() time.Time { return at }
	fa := withAccounts(m, SignInOutcome{Cancelled: true})
	keys(m, typed("ws://chat.example/ws")...)
	keys(m, "enter")
	if !m.asking() {
		t.Fatal("no question")
	}
	keys(settled(m), "enter") // no
	says := slices.Clone(m.welcomeSays)
	keys(m, "ctrl+j")
	if m.asking() || len(fa.runs) != 0 || !slices.Equal(m.welcomeSays, says) {
		t.Errorf("the \\n of the answer's \\r\\n with lf: asking %v, runs %d, says %q; want it dropped",
			m.asking(), len(fa.runs), m.welcomeSays)
	}
	// A \n with no \r just before it is Return: it asks again.
	at = at.Add(time.Second)
	keys(m, "ctrl+j")
	if !m.asking() {
		t.Errorf("a later \\n with lf on the welcome screen asked nothing")
	}
}
