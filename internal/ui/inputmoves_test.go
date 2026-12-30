package ui

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Up, Down and a tap in the input (slice M4.1c, docs/briefs/M4.1c.md).

// moveShell is a shell 40 columns wide, 38 cells of text, with draft in the
// input, its cursor where the | is.
func moveShell(draft string) *Shell {
	m, _ := inputShell(Options{}, 40, 30)
	before, after, _ := strings.Cut(draft, "|")
	m.replaceText([]rune(before + after))
	m.setPos(utf8.RuneCountInString(before))
	return m
}

// cursorAt presses names and reports the cursor's row and column.
func cursorAt(t *testing.T, m *Shell, row, col int, names ...string) {
	t.Helper()
	keys(m, names...)
	_, cr, cc, _ := m.inputShape(m.width, m.height)
	if cr != row || cc != col || badges(m) != "WRITE" {
		t.Errorf("after %v: (%d,%d) %s, want (%d,%d); %q", names, cr, cc, badges(m), row, col, shownDraft(m))
	}
}

// showMessages gives the room in view some messages, and messageArrives
// one more, as the session does: the message, then the room's view.
func showMessages(m *Shell) {
	feed(m, serverMsg{m.cur.srv, inRoom(m.cur.id, sampleRecs())})
}

func messageArrives(t *testing.T, m *Shell) {
	t.Helper()
	const text = "one more"
	if strings.Contains(plainScreen(m), text) {
		t.Fatal("the message is there before it arrives")
	}
	recs := append(sampleRecs(), rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: text})
	feed(m, serverMsg{m.cur.srv, client.MessageApplied{Message: proto.Message{RoomID: m.cur.id}}},
		serverMsg{m.cur.srv, inRoom(m.cur.id, recs)})
	if !strings.Contains(plainScreen(m), text) {
		t.Fatalf("no message arrived:\n%s", plainScreen(m))
	}
}

var (
	ten  = "abcdefghij"
	long = strings.Repeat("abcd ", 20) // rows of seven words, 35 cells
)

// C9 (B5).
func TestUpDownByRows(t *testing.T) {
	// One long line.
	m := moveShell(long + "|")
	cursorAt(t, m, 2, 30)
	cursorAt(t, m, 1, 30, "up")
	cursorAt(t, m, 0, 30, "up")
	cursorAt(t, m, 0, 30, "up") // stays
	cursorAt(t, m, 1, 30, "down")
	cursorAt(t, m, 2, 30, "down")
	cursorAt(t, m, 2, 30, "down") // stays
	// Several lines, one of them wrapped.
	m = moveShell(ten + "\n" + strings.Repeat("a", 45) + "\nbbbbbbb|")
	cursorAt(t, m, 2, 7, "up")
	cursorAt(t, m, 1, 7, "up")
	cursorAt(t, m, 0, 7, "up")
	cursorAt(t, m, 1, 7, "down")
	cursorAt(t, m, 2, 7, "down")
	cursorAt(t, m, 3, 7, "down")
	// Off the empty row after a full last one, Down stays.
	m = moveShell(strings.Repeat("a", 38) + "|")
	cursorAt(t, m, 1, 0)
	cursorAt(t, m, 0, 0, "up")
	cursorAt(t, m, 0, 0, "down")
	// With a line under it, Down then goes there.
	m = moveShell(strings.Repeat("a", 38) + "|\nbcd")
	cursorAt(t, m, 1, 0)
	cursorAt(t, m, 0, 0, "up")
	cursorAt(t, m, 1, 0, "down")
	// An emptied edit and title: Up goes to MESSAGES.
	for _, open := range [][]string{{"up", "k", "e"}, {"up", "t"}} {
		m, _, _ := editShell(Options{}, 100, 30)
		keys(m, open...)
		for range 10 {
			keys(m, "ctrl+u")
		}
		if (!m.editing() && !m.titling()) || len(m.draft) != 0 {
			t.Fatalf("%v: editing %v titling %v draft %q", open, m.editing(), m.titling(), string(m.draft))
		}
		keys(m, "up")
		if m.top() != modeSelection {
			t.Errorf("%v: %s", open, badges(m))
		}
	}
}

// C10 (B6): the column is kept over a shorter and an empty row, counted in
// cells, and past a row's text the cursor goes where End does.
func TestUpDownColumn(t *testing.T) {
	m := moveShell("abcdefghijklmnop|\nab\n\nabcdefghijklmnop")
	cursorAt(t, m, 1, 2, "down")
	cursorAt(t, m, 2, 0, "down")
	cursorAt(t, m, 3, 16, "down")
	cursorAt(t, m, 2, 0, "up")
	cursorAt(t, m, 1, 2, "up")
	cursorAt(t, m, 0, 16, "up")
	// Wide characters: a column in the second half of one is before it.
	m = moveShell("abcde|\n中中中中")
	cursorAt(t, m, 1, 4, "down")
	cursorAt(t, m, 0, 5, "up")
	// A tab covers its cells.
	m = moveShell("ab|\n\tcd")
	cursorAt(t, m, 1, 0, "down")
	m = moveShell("abcde|\n\tcd")
	cursorAt(t, m, 1, 5, "down")
	// Where the line goes on, past the row's text is before its last
	// character, as End: here the space at the break.
	m = moveShell(strings.Repeat("a", 30) + " " + strings.Repeat("b", 20) + "\n" + strings.Repeat("c", 36) + "|")
	cursorAt(t, m, 1, 20, "up")
	cursorAt(t, m, 0, 30, "up")
	cursorAt(t, m, 1, 20, "down")
	cursorAt(t, m, 2, 36, "down")
}

// C11: what keeps the column and what ends it. The draft has a long line, a
// short one and a long one; the cursor starts at column 8 of the last, goes
// Up to the end of the short one (column 2), and Up again shows whether the
// column was kept (8) or taken anew (2).
func TestUpDownColumnEnds(t *testing.T) {
	const draft = "abcdefghij\nab\nabcdefgh|ij"
	start := func() *Shell {
		m := moveShell(draft)
		showMessages(m)
		cursorAt(t, m, 1, 2, "up")
		return m
	}
	for _, c := range []struct {
		name string
		do   func(m *Shell)
		col  int
	}{
		{"nothing", func(*Shell) {}, 8},
		{"a message arrives", func(m *Shell) { messageArrives(t, m) }, 8},
		{"a room is listed", func(m *Shell) {
			feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true}))
		}, 8},
		{"a resize of the height", func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 40, Height: 25}) }, 8},
		{"left then right", func(m *Shell) { keys(m, "left", "right") }, 2},
		{"a key that does nothing", func(m *Shell) { keys(m, "ctrl+l") }, 2},
		{"a paste", func(m *Shell) { feed(m, tea.PasteMsg{}) }, 2},
		{"a press", func(m *Shell) { feed(m, tea.MouseClickMsg{X: 1, Y: 0, Button: tea.MouseLeft}) }, 2},
		{"a right press", func(m *Shell) { feed(m, tea.MouseClickMsg{X: 1, Y: 0, Button: tea.MouseRight}) }, 2},
		{"the wheel and back", func(m *Shell) {
			feed(m, wheel(tea.MouseWheelUp))
			if m.top() != modeSelection {
				t.Fatalf("the wheel: %s", badges(m))
			}
			keys(m, "down")
		}, 2},
		{"another width and back", func(m *Shell) {
			feed(m, tea.WindowSizeMsg{Width: 41, Height: 30}, tea.WindowSizeMsg{Width: 40, Height: 30})
		}, 2},
		{"another room and back", func(m *Shell) {
			cur := m.cur
			m.goTo(roomRef{0, "ops"})
			feed(m, nil)
			m.goTo(cur)
			feed(m, nil)
		}, 2},
		{"another text", func(m *Shell) {
			m.replaceText([]rune("abcdefghij\nab\nabcdefghij"))
			m.setPos(13)
		}, 2},
	} {
		m := start()
		c.do(m)
		rows, cr, _, _ := m.inputShape(m.width, m.height)
		if cr != 1 || len(rows) != 3 {
			t.Fatalf("%s: row %d of %d", c.name, cr, len(rows))
		}
		keys(m, "up")
		if _, cr, cc, _ := m.inputShape(m.width, m.height); cr != 0 || cc != c.col {
			t.Errorf("%s: (%d,%d), want (0,%d)", c.name, cr, cc, c.col)
		}
	}
	// A list that opens by itself and takes Down, then goes by itself: the
	// server's commands come with one that the cursor stands after, and go.
	// The first row's end is column 7, and the run aimed at 10.
	m, _, _ := cmdShell(Options{}, 40, 30)
	keys(m, "/")
	m.replaceText([]rune("/zz all " + strings.Repeat("y", 38)))
	m.setPos(18)
	m.compUntyped()
	feed(m, nil)
	cursorAt(t, m, 1, 10)
	cursorAt(t, m, 0, 7, "up")
	answer(m, 0, 1, sc("zz all", "", ""), sc("zz allow", "", ""))
	if !m.compShown() {
		t.Fatalf("no list opened by itself: %+v\n%s", m.compSet(), plainScreen(m))
	}
	keys(m, "down")
	if m.pos() != 7 || m.comp.sel != 1 {
		t.Fatalf("the list did not take Down: cursor %d, choice %d", m.pos(), m.comp.sel)
	}
	srvFrame(m, 0, "Example Chat", "rooms")
	if m.compShown() {
		t.Fatal("the list stayed")
	}
	cursorAt(t, m, 1, 7, "down")
	// Up on the first row, or Down on the last, then the other: the cursor
	// stayed, short of the column, which is kept.
	m = moveShell("ab\nabcdefgh|ij")
	cursorAt(t, m, 0, 2, "up")
	cursorAt(t, m, 0, 2, "up")
	cursorAt(t, m, 1, 8, "down")
	m = moveShell("abcdefgh|ij\nab")
	cursorAt(t, m, 1, 2, "down")
	cursorAt(t, m, 1, 2, "down")
	cursorAt(t, m, 0, 8, "up")
	m = start()
	cursorAt(t, m, 0, 8, "up")
	cursorAt(t, m, 0, 8, "up")
	cursorAt(t, m, 1, 2, "down")
	cursorAt(t, m, 2, 8, "down")
	cursorAt(t, m, 2, 8, "down")
	cursorAt(t, m, 1, 2, "up")
	// Off the empty row after a full last row, Down stays: the row is gone.
	m = moveShell("abc\n" + strings.Repeat("a", 38) + "|")
	cursorAt(t, m, 1, 0, "up")
	cursorAt(t, m, 1, 0, "down")
}

// C12 (B5, B6): over any draft and any run of Up and Down, the text is
// unchanged and the cursor is where a character starts or at the end.
func FuzzUpDown(f *testing.F) {
	f.Add("abcd efgh    ij\n\n中中中中 a\tb \u0301x\nlast", uint8(9), uint8(3), []byte{0, 0, 1, 0, 1, 1, 1})
	f.Add(strings.Repeat("a", 38), uint8(40), uint8(38), []byte{0, 1})
	f.Fuzz(func(t *testing.T, s string, w, pos uint8, presses []byte) {
		m, _ := inputShell(Options{}, int(w)%60+10, 30)
		if len(s) > 2000 || len(presses) > 40 {
			t.Skip("too long")
		}
		run := func(how string) {
			if len(m.draft) == 0 {
				return
			}
			text := string(m.draft)
			b := m.bounds()
			m.setPos(b[int(pos)%len(b)])
			for _, p := range presses {
				m.inputs++
				m.upDown(2*int(p%2) - 1)
				if string(m.draft) != text || !slices.Contains(b, m.pos()) {
					t.Fatalf("%s %q w %d: text %q, cursor at %d of %v", how, s, m.width, string(m.draft), m.pos(), b)
				}
			}
		}
		m.insert(s)
		run("typed")
		// As an edit loads it: its tabs stay.
		m.replaceText([]rune(sanitize.Load(s)))
		run("loaded")
	})
}

// inputCell is the screen cell at column col of row row of the input's rows
// in view, col counted from the screen's left.
func inputCell(m *Shell, col, row int) (int, int) {
	return col, m.bodyHeight() + m.ruleRows() + m.replyBarHeight() + row
}

// tapInputAt taps column col of row row of the input.
func tapInputAt(m *Shell, col, row int) {
	x, y := inputCell(m, col, row)
	feed(m, tapAt(x, y)...)
}

// C13 (B7): the cursor goes before the character in the tapped cell.
func TestTapPlacesCursor(t *testing.T) {
	// Rows: "abcd 中 e\tf " | "abcd…" | the empty row. The prompt is two
	// cells, so column x of the screen is cell x-2 of the text.
	const first = "abcd 中 e\tf"
	for _, c := range []struct {
		name, draft string
		col, row    int
		want        int
	}{
		{"a character", "one two|", 4, 0, 2},
		{"a wide one's first half", first + "|", 7, 0, 5},
		{"its second half", first + "|", 8, 0, 5},
		{"a tab", first + "|", 13, 0, 8},
		{"after the tab", first + "|", 14, 0, 9},
		{"the prompt", "one two|", 0, 0, 0},
		{"the prompt's space", "one two|", 1, 0, 0},
		{"the indent", "one\ntwo|", 1, 1, 4},
		{"past the text", "one|\ntwo", 30, 1, 7},
		{"past a line", "one\ntwo|", 30, 0, 3},
		{"past a row that goes on", strings.Repeat("a", 30) + " " + strings.Repeat("b", 20) + "|", 39, 0, 30},
		{"the empty row after a full one", strings.Repeat("a", 38) + "|", 20, 1, 38},
	} {
		for _, h := range []int{30, 4} {
			m := moveShell(c.draft)
			feed(m, tea.WindowSizeMsg{Width: 40, Height: h})
			row := c.row
			if h == 4 {
				// One row of input: the cursor's.
				rows, cr, _, _ := m.inputShape(m.width, m.height)
				if len(rows) > 1 && cr != c.row {
					continue
				}
				row = 0
			}
			tapInputAt(m, c.col, row)
			if m.pos() != c.want || badges(m) != "WRITE" {
				t.Errorf("%s at height %d: %d (%s), want %d", c.name, h, m.pos(), badges(m), c.want)
			}
		}
	}
	// A draft scrolled in the input.
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = "line " + string(rune('a'+i))
	}
	m := moveShell(strings.Join(lines, "\n") + "|")
	_, _, _, top := m.inputShape(m.width, m.height)
	if top == 0 {
		t.Fatal("not scrolled")
	}
	tapInputAt(m, 4, 1)
	if want := (top+1)*7 + 2; m.pos() != want {
		t.Errorf("scrolled: %d, want %d (top %d)", m.pos(), want, top)
	}
	// The narrow layout, and with a reply bar.
	m2, _ := replyShell(Options{}, 44, 26)
	keys(m2, "up", "r")
	keys(m2, typed("one two")...)
	if m2.reply == nil || m2.replyBarHeight() == 0 {
		t.Fatalf("no reply: %s", badges(m2))
	}
	tapInputAt(m2, 6, 0)
	if m2.pos() != 4 || m2.reply == nil {
		t.Errorf("with a reply bar: %d, reply %v", m2.pos(), m2.reply)
	}
}

// C14: tapping where the cursor is drawn puts it back where it was, but
// before a space that is not drawn.
func TestTapRoundTrip(t *testing.T) {
	for _, d := range []string{
		"hello world, this is a draft that wraps over several rows of the input ok",
		strings.Repeat("a", 38),
		strings.Repeat("a", 38) + "    " + strings.Repeat("b", 80) + "\n\n中中\tx \u200by",
		strings.Repeat("中 ", 40) + "👨‍👩‍👧 e\u0301",
	} {
		m, _ := inputShell(Options{}, 40, 30)
		m.replaceText([]rune(d))
		for _, p := range m.bounds() {
			m.setPos(p)
			_, x, row := m.inputLines(m.width, m.height)
			rows, cr, cc, top := m.inputShape(m.width, m.height)
			r := rows[cr]
			undrawn := p-r.off >= utf8.RuneCountInString(r.drawn()) && p-r.off < utf8.RuneCountInString(r.text)
			if undrawn || cr-top != row || cc+2 != x {
				if !undrawn {
					t.Errorf("%q at %d: cursor drawn at %d,%d, laid out %d,%d", d, p, x, row, cc+2, cr-top)
				}
				continue
			}
			tapInputAt(m, x, row)
			// A zero-width character shares its cell with the next.
			if m.pos() != p && !(p < len(m.draft) && m.draft[p] == '\u200b') {
				t.Errorf("%q: tap on the cursor at %d moved it to %d", d, p, m.pos())
			}
		}
	}
}

// C15 (B7).
func TestTapPlacesFromModes(t *testing.T) {
	for name, names := range map[string][]string{"MESSAGES": {"esc"}, "ROOMS": {"esc", "left"}} {
		m, _ := inputShell(Options{}, 100, 30)
		feed(m, tea.PasteMsg{Content: "one two three"})
		keys(m, names...)
		if badges(m) == "WRITE" {
			t.Fatalf("%s: still writing", name)
		}
		tapInputAt(m, 6, 0)
		if badges(m) != "WRITE" || m.pos() != 4 {
			t.Errorf("%s: %s, cursor %d", name, badges(m), m.pos())
		}
	}
	// From ROOMS while /join waits to open its room: in the draft left.
	m, _ := joinQueuedShell(t)
	m.replaceText([]rune("one two"))
	keys(m, "esc", "left")
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf())
	left := m.cur
	if m.top() != modeRooms || m.jf == nil || left == (roomRef{0, "lab"}) {
		t.Fatalf("not waiting: %s, %v, %+v", badges(m), m.cur, m.jf)
	}
	tapInputAt(m, 6, 0)
	if d := m.drafts[left]; m.cur != (roomRef{0, "lab"}) || d.text.pos() != 4 || len(m.draft) != 0 {
		t.Errorf("/join: in %v, left at %d, opened %q", m.cur, d.text.pos(), string(m.draft))
	}
	// An edit, a title and the command line.
	for _, open := range [][]string{{"up", "k", "e"}, {"up", "t"}} {
		m, _, _ := editShell(Options{}, 100, 30)
		keys(m, open...)
		for range 10 {
			keys(m, "ctrl+u")
		}
		keys(m, typed("one two")...)
		keys(m, "esc")
		if !m.editing() && !m.titling() {
			// Esc ended it: open again from the input.
			keys(m, "esc")
			keys(m, open[1:]...)
			keys(m, typed("one two")...)
		}
		editing, titling := m.editing(), m.titling()
		tapInputAt(m, 6, 0)
		if m.editing() != editing || m.titling() != titling || m.pos() != 4 {
			t.Errorf("%v: editing %v, titling %v, cursor %d in %q", open, m.editing(), m.titling(), m.pos(), string(m.draft))
		}
	}
	m, _ = inputShell(Options{}, 100, 30)
	keys(m, "esc", "/")
	keys(m, typed("nick bob")...)
	if m.slash == nil {
		t.Fatalf("no command line: %s", badges(m))
	}
	tapInputAt(m, 6, 0)
	if m.slash == nil || m.pos() != 4 {
		t.Errorf("command line: open %v, cursor %d in %q", m.slash != nil, m.pos(), string(m.draft))
	}
}

// C16 (B7, B8): what comes between a press and its release.
func TestTapInputChangedBetween(t *testing.T) {
	const d = "one two three"
	for _, c := range []struct {
		name    string
		between func(m *Shell)
		mode    string
		pos     int
	}{
		{"nothing", func(*Shell) {}, "WRITE", 4},
		{"a message arrives", func(m *Shell) { messageArrives(t, m) }, "WRITE", 4},
		{"a room is listed", func(m *Shell) {
			feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true}))
		}, "WRITE", 4},
		{"the text changes", func(m *Shell) { m.replaceText([]rune(d + "!")) }, "WRITE", len(d) + 1},
		{"the room changes", func(m *Shell) {
			m.goTo(roomRef{0, "ops"})
			feed(m, nil)
			m.replaceText([]rune(d))
		}, "WRITE", len(d)},
		{"the rows in view change", func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 41, Height: 30}) }, "", -1},
		{"a list opens", func(m *Shell) {
			m.replaceText([]rune("/jo"))
			m.compUntyped()
			feed(m, nil)
			m.comp.waiting = false
			if !m.compShown() {
				panic("no list")
			}
		}, "", -1},
		{"a question opens", func(m *Shell) { keys(m, "ctrl+c") }, "", -1},
		{"an overlay opens", func(m *Shell) { keys(m, "f1") }, "", -1},
	} {
		// From MESSAGES, so that going back to the input shows.
		m, s := inputShell(Options{}, 100, 30)
		showMessages(m)
		m.replaceText([]rune(d))
		if c.name == "a question opens" {
			s.posts = nil
			m.servers[0].outbox = []client.OutboxEntry{{Key: 1, Method: "message.post", Room: "general", State: client.Queued}}
		}
		if c.name != "a list opens" {
			keys(m, "esc")
		}
		x, y := inputCell(m, 6, 0)
		feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		c.between(m)
		if c.name == "a question opens" && m.confirm == nil {
			t.Fatal("no question")
		}
		mode, pos := badges(m), m.pos()
		feed(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		switch {
		case c.mode == "" && c.name == "the rows in view change":
			if badges(m) != "WRITE" || m.pos() != len(d) {
				t.Errorf("%s: %s, cursor %d", c.name, badges(m), m.pos())
			}
		case c.mode == "":
			if badges(m) != mode || m.pos() != pos {
				t.Errorf("%s: %s %d, want %s %d", c.name, badges(m), m.pos(), mode, pos)
			}
		default:
			if badges(m) != c.mode || m.pos() != c.pos {
				t.Errorf("%s: %s, cursor %d, want %s %d", c.name, badges(m), m.pos(), c.mode, c.pos)
			}
		}
	}
	// The rows scrolled between: back to the input only.
	m := moveShell(strings.Repeat("abc\n", 20) + "|")
	x, y := inputCell(m, 3, 0)
	keys(m, "esc")
	feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	m.inTop = 0
	m.setPos(0)
	feed(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if badges(m) != "WRITE" || m.pos() != 0 {
		t.Errorf("scrolled: %s, cursor %d", badges(m), m.pos())
	}
	// A press while a question, an overlay or a list is open, which closes
	// before the release: nothing.
	for _, c := range []struct {
		name  string
		open  func(m *Shell) bool
		close func(m *Shell)
	}{
		{"an overlay", func(m *Shell) bool { keys(m, "f1"); return m.top() == modeHelp }, func(m *Shell) { keys(m, "esc") }},
		{"a question", func(m *Shell) bool {
			m.servers[0].outbox = []client.OutboxEntry{{Key: 1, Method: "message.post", Room: "general", State: client.Queued}}
			keys(m, "ctrl+c")
			return m.confirm != nil
		}, func(m *Shell) { keys(m, "n") }},
		{"a list", func(m *Shell) bool {
			m.replaceText(nil)
			keys(m, typed("/jo")...)
			return m.compShown()
		}, func(m *Shell) { keys(m, "esc") }},
	} {
		m, _ := inputShell(Options{}, 100, 30)
		m.replaceText([]rune(d))
		if !c.open(m) {
			t.Fatalf("%s: not open: %s", c.name, badges(m))
		}
		x, y := inputCell(m, 3, 0)
		feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
		c.close(m)
		pos := m.pos()
		if badges(m) != "WRITE" || m.compShown() || m.confirm != nil || pos == 1 {
			t.Fatalf("%s: not closed: %s, cursor %d", c.name, badges(m), pos)
		}
		if got := m.tapTarget(x, y); got.region != "input" || got.at != 1 {
			t.Fatalf("%s: the cell holds %+v", c.name, got)
		}
		feed(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		if badges(m) != "WRITE" || m.pos() != pos {
			t.Errorf("%s closed: %s, cursor %d, want %d", c.name, badges(m), m.pos(), pos)
		}
	}
	// A press right after a message's menu closed by itself.
	m, _ = inputShell(Options{}, 100, 30)
	m.replaceText([]rune(d))
	keys(m, "esc")
	m.menuGone = m.clock()
	tapInputAt(m, 6, 0)
	if badges(m) != "WRITE" || m.pos() != len(d) {
		t.Errorf("menu just gone: %s, cursor %d", badges(m), m.pos())
	}
	// A press on the input, the release on something else.
	m, _ = inputShell(Options{}, 100, 30)
	m.replaceText([]rune(d))
	keys(m, "esc")
	x, y = inputCell(m, 6, 0)
	feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	mode := badges(m)
	if mode == "WRITE" || m.tapTarget(x, y).region == "input" {
		t.Fatalf("layout moved: %s, the cell holds %+v", mode, m.tapTarget(x, y))
	}
	feed(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if badges(m) != mode || m.pos() != len(d) {
		t.Errorf("layout moved: %s, cursor %d, want %s", badges(m), m.pos(), mode)
	}
	// Two taps: each places the cursor in what its cell holds then. The
	// first takes the cursor off the empty row after a full one, so the
	// rows move down by one, and the same cell holds the row above.
	m = moveShell("abc\n" + strings.Repeat("a", 38) + "|")
	x, y = inputCell(m, 4, 1)
	feed(m, tapAt(x, y)...)
	if m.pos() != 6 {
		t.Errorf("the first tap: cursor %d", m.pos())
	}
	feed(m, tapAt(x, y)...)
	if m.pos() != 2 {
		t.Errorf("the second tap: cursor %d", m.pos())
	}
	feed(m, tapAt(x+1, y)...)
	if m.pos() != 3 {
		t.Errorf("a third, one cell on: cursor %d", m.pos())
	}
}

// C17 (B9): where Up, Down and a tap do as before.
func TestRowsElsewhere(t *testing.T) {
	const d = "one two"
	// tapped is a tap on the input that must do nothing.
	nothing := func(name string, m *Shell, x, y int) {
		t.Helper()
		mode, pos := badges(m), m.pos()
		feed(m, tapAt(x, y)...)
		if badges(m) != mode || m.pos() != pos {
			t.Errorf("%s: tap: %s %d, want %s %d", name, badges(m), m.pos(), mode, pos)
		}
	}
	// still is Up and Down, which must change nothing here.
	still := func(name string, m *Shell) {
		t.Helper()
		for _, k := range []string{"up", "down"} {
			mode, pos, shown := badges(m), m.pos(), plainScreen(m)
			keys(m, k)
			if badges(m) != mode || m.pos() != pos || plainScreen(m) != shown {
				t.Errorf("%s: %s: %s %d, want %s %d:\n%s", name, k, badges(m), m.pos(), mode, pos, plainScreen(m))
			}
		}
	}
	// A list: Up and Down move its choice.
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	keys(m, typed("hi @b")...)
	if !m.compShown() {
		t.Fatal("no list")
	}
	pos, sel := m.pos(), m.comp.sel
	keys(m, "down")
	if m.pos() != pos || m.comp.sel == sel {
		t.Errorf("list: cursor %d, choice %d", m.pos(), m.comp.sel)
	}
	x, y := inputCell(m, 2, 0)
	nothing("a list", m, x, y)
	// A list that only says it asks.
	m, _, _ = cmdShell(Options{}, 100, 30)
	keys(m, typed("/zz")...)
	if !m.compShown() || !m.compSet().asking || len(m.compSet().rows) != 0 {
		t.Fatalf("not only asking: %+v\n%s", m.compSet(), plainScreen(m))
	}
	x, y = inputCell(m, 2, 0)
	still("asking", m)
	nothing("asking", m, x, y)
	// A question.
	m, _ = inputShell(Options{}, 100, 30)
	feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	if m.confirm == nil {
		t.Fatal("no question")
	}
	still("a question", m)
	x, y = inputCell(m, 2, 0) // a row of the paste, which is not in the draft
	if !strings.Contains(strings.Split(plainScreen(m), "\n")[y], "x") {
		t.Fatalf("no text in the tapped row:\n%s", plainScreen(m))
	}
	nothing("a question", m, x, y)
	if m.confirm == nil {
		t.Error("a question: the tap answered it")
	}
	// The same over a draft that a tap could move in.
	m = moveShell(d + "|")
	feed(m, tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	if m.confirm == nil {
		t.Fatal("no question over a draft")
	}
	still("a question over a draft", m)
	for row := range m.inputHeight() {
		x, y = inputCell(m, 2, row)
		nothing("a question over a draft", m, x, y)
	}
	// An overlay, the welcome screen, the mouse off.
	m = moveShell("one\ntwo|")
	keys(m, "f1")
	x, y = inputCell(m, 2, 0)
	for _, k := range []string{"down", "up"} {
		if keys(m, k); m.top() != modeHelp || m.pos() != 7 {
			t.Errorf("help: %s: %s, cursor %d", k, badges(m), m.pos())
		}
	}
	nothing("help", m, x, y)
	w := NewShell(nil, Options{})
	feed(w, tea.WindowSizeMsg{Width: 80, Height: 24})
	keys(w, typed("chat")...)
	still("welcome", w)
	nothing("welcome", w, 2, 22)
	m = moveShell("one\ntwo|")
	m.mouseOff = true
	cursorAt(t, m, 0, 3, "up")
	x, y = inputCell(m, 2, 0)
	nothing("mouse off", m, x, y)
	// The empty input: the cursor's only place, and Up selects.
	m, _ = inputShell(Options{}, 100, 30)
	tapInputAt(m, 20, 0)
	if badges(m) != "WRITE" || m.pos() != 0 {
		t.Errorf("empty: %s", badges(m))
	}
	m, _, _ = editShell(Options{}, 100, 30)
	keys(m, "down")
	if badges(m) != "WRITE" {
		t.Errorf("empty, Down: %s", badges(m))
	}
	keys(m, "up")
	if m.top() != modeSelection || !m.pv.hasSel {
		t.Errorf("empty, Up: %s", badges(m))
	}
	// A screen too small to draw: Up moves, unseen; a tap does nothing.
	m = moveShell("one\ntwo|")
	feed(m, tea.WindowSizeMsg{Width: 10, Height: 3})
	keys(m, "up")
	if m.pos() != 3 {
		t.Errorf("too small: cursor %d", m.pos())
	}
	nothing("too small", m, 2, 1)
	// A message's menu over the input takes the keys and the tap.
	for _, c := range []struct {
		name, region string
		x            func(b box) int
		open         bool // the menu after the tap
	}{
		{"a row", "menurow", func(b box) int { return b.x + 2 }, false},
		{"the border", "menuborder", func(b box) int { return b.x }, true},
		{"outside", "menuout", func(b box) int { return b.x + b.bw + 1 }, false},
	} {
		m, _, _ := editShell(Options{}, 100, 8)
		m.replaceText([]rune(d))
		keys(m, "esc", "enter")
		if m.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(m))
		}
		sel := m.msgMenu.sel
		keys(m, "down")
		if m.msgMenu == nil || m.msgMenu.sel != sel+1 || m.pos() != len(d) {
			t.Fatalf("menu, Down: %+v, cursor %d", m.msgMenu, m.pos())
		}
		keys(m, "up")
		if m.msgMenu == nil || m.msgMenu.sel != sel || m.pos() != len(d) {
			t.Fatalf("menu, Up: %+v, cursor %d", m.msgMenu, m.pos())
		}
		b, _, _ := m.msgMenuPlace(m.width, m.height)
		_, y := inputCell(m, 0, 0)
		if got := m.tapTarget(c.x(b), y).region; got != c.region {
			t.Fatalf("menu, %s: the cell holds %q", c.name, got)
		}
		feed(m, tapAt(c.x(b), y)...)
		if (m.msgMenu != nil) != c.open || m.pos() != len(d) {
			t.Errorf("menu, %s: open %v, cursor %d", c.name, m.msgMenu != nil, m.pos())
		}
	}
}

// C18 (B10): the three are moves.
func TestRowMovesAreMoves(t *testing.T) {
	moves := map[string]func(m *Shell){
		"up":   func(m *Shell) { keys(m, "up") },
		"down": func(m *Shell) { keys(m, "down") },
		"tap":  func(m *Shell) { tapInputAt(m, 5, 0) },
	}
	for name, do := range moves {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("one two")...)
		press41(m, "ctrl+j")
		keys(m, typed("three")...)
		handed := hookTyping(m)
		m.following = true
		do(m)
		if got := handed(); len(got) != 0 || !m.following {
			t.Errorf("%s: handed %q, following %v", name, got, m.following)
		}
	}
	// No move opens a list; typing in the word does. A `/` word is on the
	// draft's one line: Up reaches it from the line's next row.
	long := " " + strings.Repeat("y", 100)
	for _, c := range []struct {
		move, draft, typed string
		at, col            int // where the cursor starts; a tap's screen column
	}{
		{"up", "x #ge\nsecond", "n", 11, 0},
		{"up", "x @bo\nsecond", "b", 11, 0},
		{"up", "/jo" + long, "i", 101, 0},
		{"down", "first\nx #ge", "n", 5, 0},
		{"down", "first\nx @bo", "b", 5, 0},
		{"tap", "x #ge\nsecond", "n", 12, 2 + 5},
		{"tap", "x @bo\nsecond", "b", 12, 2 + 5},
		{"tap", "/jo" + long, "i", 104, 2 + 3},
	} {
		m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
		m.replaceText([]rune(c.draft))
		m.setPos(c.at)
		m.compUntyped()
		feed(m, nil)
		if c.move == "tap" {
			tapInputAt(m, c.col, 0)
		} else {
			keys(m, c.move)
		}
		if _, rows, ok := m.compState(); !ok || len(rows) == 0 || m.compShown() {
			t.Errorf("%s: list %v, word %v with %d rows at %q", c.move, m.compShown(), ok, len(rows), shownDraft(m))
			continue
		}
		keys(m, c.typed)
		if !m.compShown() {
			t.Errorf("%s: typing %q at %q opens no list", c.move, c.typed, shownDraft(m))
		}
	}
	m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
	m.replaceText([]rune("x @bob and"))
	m.setPos(4)
	m.compUntyped()
	feed(m, nil)
	tapInputAt(m, 2+5, 0)
	if m.compShown() {
		t.Error("a tap in WRITE opened a list")
	}
	keys(m, "backspace")
	if !m.compShown() {
		t.Errorf("typing in the word opens none:\n%s", plainScreen(m))
	}
	// A list that a return to the input shows today still shows after a
	// tap that leaves the cursor in its word.
	for col, want := range map[int]bool{5: true, 6: true, 0: false} {
		m, _ = inputShell(Options{}, 100, 30)
		keys(m, typed("/jo")...)
		if !m.compShown() {
			t.Fatal("no list")
		}
		m.enterSelect()
		feed(m, nil)
		tapInputAt(m, col, 0)
		if m.compShown() != want {
			t.Errorf("tap at %d: list %v, want %v (%q)", col, m.compShown(), want, shownDraft(m))
		}
	}
	// A word with no row showed no list: a tap further left in it, where
	// some match, opens none (found by the code review).
	for _, c := range []struct {
		draft string
		col   int
	}{{"hi @bobx", 2 + 6}, {"/nickk", 2 + 5}, {"hi #genx", 2 + 7}, {"hi :smilezz", 2 + 7}} {
		for back, in := range map[string]mode{"MESSAGES": modeSelection, "ROOMS": modeRooms} {
			m, _ := atShell(Options{}, 100, 30, generalIndex(roomPeople...))
			keys(m, typed(c.draft)...)
			if m.compShown() {
				t.Fatalf("%s: a list", c.draft)
			}
			m.enterSelect()
			feed(m, nil)
			if back == "ROOMS" {
				keys(m, "left")
			}
			if m.top() != in {
				t.Fatalf("%s: %s, want %s", c.draft, badges(m), back)
			}
			tapInputAt(m, c.col, 0)
			if _, rows, _ := m.compState(); len(rows) == 0 || badges(m) != "WRITE" {
				t.Fatalf("%s from %s: no rows at %q", c.draft, back, shownDraft(m))
			}
			if m.compShown() {
				t.Errorf("%s: a tap from %s opened a list at %q", c.draft, back, shownDraft(m))
			}
		}
	}
	// A tap whose return opens the room that /join waits for: that room's
	// own `/` draft shows its list, as after a return by key (found by the
	// code review).
	for _, how := range []string{"key", "tap"} {
		m, _ := joinQueuedShell(t)
		m.replaceText([]rune("hi @bob and"))
		keys(m, "esc", "left")
		m.drafts[roomRef{0, "lab"}] = draftState{text: draftText{draft: []rune("/jo")}}
		feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf())
		if how == "tap" {
			tapInputAt(m, 2+5, 0)
		} else {
			keys(m, "i")
		}
		if m.cur != (roomRef{0, "lab"}) || string(m.draft) != "/jo" || badges(m) != "WRITE" {
			t.Fatalf("%s: in %v, %s, %q", how, m.cur, badges(m), shownDraft(m))
		}
		if !m.compShown() {
			t.Errorf("%s: the opened room's list is hidden", how)
		}
	}
}
