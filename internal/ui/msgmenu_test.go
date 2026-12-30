package ui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// menuCell is the cell of the first letter of s on the screen.
func menuCell(t *testing.T, m *Shell, s string) (x, y int) {
	t.Helper()
	for y, l := range strings.Split(plainScreen(m), "\n") {
		if before, _, ok := strings.Cut(l, s); ok {
			return ansi.StringWidth(before), y
		}
	}
	t.Fatalf("no %q on the screen:\n%s", s, plainScreen(m))
	return 0, 0
}

// tapRow taps the open menu's row that holds words.
func tapRow(t *testing.T, m *Shell, words string) tea.Cmd {
	t.Helper()
	x, y := menuCell(t, m, words)
	return feed(m, tapAt(x, y)...)
}

// menuWords are the open menu's rows.
func menuWords(m *Shell) []string {
	if m.msgMenu == nil {
		return nil
	}
	var out []string
	for _, r := range m.msgMenu.rows {
		out = append(out, r.words)
	}
	return out
}

// choose chooses the open menu's row that holds words, by its place.
func choose(t *testing.T, m *Shell, words string) tea.Cmd {
	t.Helper()
	i := slices.Index(menuWords(m), words)
	if i < 0 {
		t.Fatalf("no row %q: %q\n%s", words, menuWords(m), plainScreen(m))
	}
	for range len(m.msgMenu.rows) {
		keys(m, "up")
	}
	for range i {
		keys(m, "down")
	}
	return keys(m, "enter")
}

func skNamed(t *testing.T, name string) skRow {
	t.Helper()
	for _, r := range skRows() {
		if r.name == name {
			return r
		}
	}
	t.Fatalf("no row %q", name)
	return skRow{}
}

// menuOn is a shell with the menu open on row name.
func menuOn(t *testing.T, reading bool, name string, more func(*Shell)) (*Shell, *skFx) {
	t.Helper()
	m, f := skShell(t, reading, skNamed(t, name), more)
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Fatalf("no menu on %s:\n%s", name, plainScreen(m))
	}
	return m, f
}

// C1 (B1): the rows Enter opens the menu on, and the rows it leaves to
// their own Enter.
func TestMessageMenuOpens(t *testing.T) {
	// M4.1e4: every row but those Enter tries again on at once.
	again := []string{"retry notice", "failed", "retry after", "failure", "no row"}
	for _, reading := range []bool{false, true} {
		for _, r := range skRows() {
			m, _ := skShell(t, reading, r, nil)
			keys(m, "enter")
			if want := !slices.Contains(again, r.name); (m.msgMenu != nil) != want {
				t.Errorf("reading %v, %s: menu %v, want %v:\n%s", reading, r.name, m.msgMenu != nil, want, plainScreen(m))
			}
		}
	}
}

// C2 (B1, B5): Enter twice does the first row.
func TestMessageMenuTwice(t *testing.T) {
	m, _ := menuOn(t, false, "folding", nil)
	keys(m, "enter")
	if len(m.unfolded) != 1 || m.msgMenu != nil {
		t.Errorf("not unfolded:\n%s", plainScreen(m))
	}
	m, _ = menuOn(t, false, "their message", nil)
	keys(m, "enter")
	if m.reply == nil || m.top() != modeInput {
		t.Errorf("no reply:\n%s", plainScreen(m))
	}
}

// C3 (B1): a first tap selects; a tap on the selected message opens the
// menu, also from the room list; the reply quote, the reactions and a
// card's hint keep their taps.
func TestMessageMenuTapOpens(t *testing.T) {
	quoted := rec{id: at(4, 14, 40), from: "carol", name: "Carol", text: "quoting now",
		extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(bobRec.id)}}}
	m, _, _ := reactShell(Options{}, 100, 30, nil, adaRec, bobRec, quoted)
	tapText(t, m, "quoting now")
	if m.msgMenu != nil || m.selItem() == nil || m.selItem().key.id != store.LogID(quoted.id) {
		t.Fatalf("the first tap:\n%s", plainScreen(m))
	}
	tapText(t, m, "quoting now")
	if m.msgMenu == nil {
		t.Fatalf("the second tap:\n%s", plainScreen(m))
	}
	keys(m, "esc", "left")
	if !m.inRooms() {
		t.Fatal("not in the room list")
	}
	tapText(t, m, "quoting now")
	if m.msgMenu == nil {
		t.Errorf("from the room list:\n%s", plainScreen(m))
	}
	keys(m, "esc")
	tapText(t, m, "↪ ")
	if m.msgMenu != nil || m.selItem().key.id != store.LogID(bobRec.id) {
		t.Errorf("the reply quote:\n%s", plainScreen(m))
	}
	p, _ := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
	keys(p, "up")
	x, y := menuCell(t, p, "p: preview")
	feed(p, tapAt(x, y)...)
	if p.msgMenu != nil || len(p.previews) != 1 {
		t.Errorf("the card's hint: menu %v, %d open:\n%s", p.msgMenu != nil, len(p.previews), plainScreen(p))
	}
	b := rec{id: at(4, 14, 41), from: "bob", name: "Bob", text: "liked",
		reactions: map[string][]string{"bob": {"👍"}}}
	m, _, _ = reactShell(Options{}, 100, 30, nil, adaRec, b)
	keys(m, "up")
	if strings.Contains(plainScreen(m), "👍") {
		x, y := menuCell(t, m, "👍")
		feed(m, tapAt(x, y)...)
		if m.msgMenu != nil {
			t.Errorf("a reaction:\n%s", plainScreen(m))
		}
	} else {
		t.Errorf("no reaction drawn:\n%s", plainScreen(m))
	}
}

// C4 (B2): the message and the room are your choice once the menu opens.
func TestMessageMenuIsYourChoice(t *testing.T) {
	m, _ := skShell(t, false, skNamed(t, "their message"), nil)
	m.pv.moved, m.pv.late, m.moved = false, true, false
	keys(m, "enter")
	if !m.pv.moved || m.pv.late || !m.moved {
		t.Errorf("moved %v, late %v, room chosen %v", m.pv.moved, m.pv.late, m.moved)
	}
	// The view that brings the unread messages, which selects the first of
	// them without the menu (TestSwitchLateWaitsForUnread).
	var now time.Time
	m, recs := staleOps(t, &now)
	enterOps(t, m)
	if !m.pv.late {
		t.Fatal("no view is awaited")
	}
	sel := m.pv.sel
	now = now.Add(enterAgain) // not the Enter that went there, held (B10)
	keys(m, "enter")
	feed(m, opsView(recs))
	if m.msgMenu == nil || m.pv.sel != sel {
		t.Errorf("a late view: menu %v, selected %+v, was %+v", m.msgMenu != nil, m.pv.sel, sel)
	}
	// A room list whose first row takes the view without the menu
	// (TestKeysThatChangeNothingDoNotChooseTheRoom).
	for _, open := range []bool{false, true} {
		m, _ := inputShell(Options{}, 100, 30)
		cur := m.cur
		feed(m, serverMsg{0, skViewOf(cur.id, bobRec)})
		keys(m, "esc")
		if open {
			keys(m, "enter")
		}
		joinAardvark(m)
		if (m.cur == cur) != open || (m.msgMenu != nil) != open {
			t.Errorf("a room list, menu %v: view %v, was %v, menu open %v", open, m.cur, cur, m.msgMenu != nil)
		}
	}
}

// C5 (B5, B7): every row, its order, words and letter.
func TestMessageMenuRows(t *testing.T) {
	letters := map[string]string{"Unfold": "", "View picture": "v", "Show picture in the room": "p", "Open link": "o",
		"Reply": "r", "React…": "+", "Start a thread": "t", "Copy text": "c", "Edit": "e", "Delete": "d",
		"Read as plain text": "", "Copy link to message": "", "Move to another room…": "", "Read the room again": ""}
	for _, tc := range []struct {
		reading bool
		row     string
		want    []string
	}{
		{false, "your message", []string{"Open link", "Reply", "React…", "Start a thread", "Copy text", "Edit", "Delete", "Read as plain text", "Copy link to message", "Move to another room…"}},
		{false, "folding", []string{"Unfold", "Reply", "React…", "Start a thread", "Copy text", "Edit", "Delete", "Read as plain text", "Copy link to message", "Move to another room…"}},
		{false, "with a file", []string{"View picture", "Show picture in the room", "Open link", "Reply", "React…", "Start a thread", "Copy text", "Read as plain text", "Copy link to message", "Move to another room…"}},
		{false, "server notice", []string{"Open link", "Copy text", "Read as plain text"}},
		{false, "deleted", []string{"Read as plain text", "Copy link to message"}},
		{true, "deleted", []string{"Read as plain text", "Copy link to message", "Read the room again"}},
		{true, "their message", []string{"Reply", "React…", "Start a thread", "Copy text", "Read as plain text", "Copy link to message", "Read the room again"}},
	} {
		m, _ := menuOn(t, tc.reading, tc.row, nil)
		if got := menuWords(m); !slices.Equal(got, tc.want) {
			t.Errorf("reading %v, %s: %q, want %q", tc.reading, tc.row, got, tc.want)
		}
		for _, r := range m.msgMenu.rows {
			want, ok := letters[r.words]
			// Read as plain text is v where the menu has no View picture (M4.1e3, B3).
			if r.words == "Read as plain text" && !slices.Contains(menuWords(m), "View picture") {
				want = "v"
			}
			if !ok || r.letter != want {
				t.Errorf("%q: letter %q, want %q", r.words, r.letter, want)
			}
		}
	}
	// ASCII writes `...`.
	m, _ := menuOn(t, false, "their message", func(m *Shell) { m.opts.ASCII = true })
	if got := menuWords(m); !slices.Contains(got, "React...") || !slices.Contains(got, "Move to another room...") {
		t.Errorf("ascii: %q", got)
	}
}

// C6, C30 (B5, B6, B8): the picture's rows follow the picture.
func TestMessageMenuPictureRows(t *testing.T) {
	m, _ := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
	keys(m, "up", "enter")
	has := func(step, row, view string) {
		t.Helper()
		got := menuWords(m)
		if !slices.Contains(got, row) || !slices.Contains(got, view) {
			t.Errorf("%s: %q, want %q and %q", step, got, row, view)
		}
	}
	has("closed", "Show picture in the room", "View picture") // M4.1e3, B1
	choose(t, m, "Show picture in the room")
	keys(m, "k", "j", "enter")
	has("loading", "Close picture in the room", "View picture") // as v: the picture
	at := slices.Index(menuWords(m), "Close picture in the room")
	picFail(t, m, "no answer")
	has("failed", "Try the picture again", "View picture")
	if got := slices.Index(menuWords(m), "Try the picture again"); got != at {
		t.Errorf("the row moved: %d, was %d", got, at)
	}
	choose(t, m, "Try the picture again")
	picAnswer(t, m, pictureSize)
	keys(m, "k", "j", "enter")
	has("drawn", "Close picture in the room", "View picture")
	if got := menuWords(m); got[0] != "View picture" || !slices.Contains(got, "Read as plain text") {
		t.Errorf("drawn: %q", got)
	}
	choose(t, m, "Close picture in the room")
	if len(m.previews) != 0 {
		t.Errorf("%d open", len(m.previews))
	}
}

// C30 (B6, B8): with the menu open, a picture that loads keeps the words,
// one that closes, its file replaced by an edit, changes them, and the
// choice does what they say.
func TestMessageMenuPictureChangesUnderIt(t *testing.T) {
	open := func() *Shell {
		m, _ := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
		keys(m, "up", "p", "enter")
		if m.msgMenu == nil || !slices.Contains(menuWords(m), "Close picture in the room") {
			t.Fatalf("rows %q", menuWords(m))
		}
		return m
	}
	m := open()
	was := menuWords(m)
	picAnswer(t, m, pictureSize)
	if got := menuWords(m); stateOf(m, "a") != "drawn" || !slices.Equal(got, was) || got[0] != "View picture" {
		t.Errorf("loaded: %s, %q, was %q", stateOf(m, "a"), got, was)
	}
	choose(t, m, "Close picture in the room")
	if len(m.previews) != 0 {
		t.Errorf("after Close: %d open", len(m.previews))
	}

	m = open()
	picAnswer(t, m, pictureSize)
	edited := picRec(1, "one", pics("b")...)
	edited.log = edited.id + 5000
	feed(m, serverMsg{0, viewOf(edited)})
	got := menuWords(m)
	if len(m.previews) != 0 || len(got) != len(was) || got[0] != "View picture" || got[1] != "Show picture in the room" {
		t.Errorf("closed: %d open, %q", len(m.previews), got)
	}
	choose(t, m, "Show picture in the room")
	if stateOf(m, "b") != "asked" {
		t.Errorf("after Show: %s", stateOf(m, "b"))
	}

	// M4.1e3, B4: both rows keep their words and what they do while the menu
	// is open, whatever the message has become.
	const none = "no preview in this message"
	const cannot = "no preview: this terminal can't show one"
	edit := func(files []map[string]any) func(*Shell) {
		return func(m *Shell) {
			r := picRec(1, "one", files...)
			r.log = r.id + 5000
			feed(m, serverMsg{0, viewOf(r)})
		}
	}
	for name, tc := range map[string]struct {
		change  func(*Shell)
		said    string // what View picture says, "" for the picture or nothing
		picture bool
		before  string // a key pressed before the menu opens
	}{
		"nothing": {change: func(*Shell) {}, picture: true},
		"the message is deleted": {change: func(m *Shell) {
			r := picRec(1, "one", pics("a")...)
			r.log, r.extra = r.id+5000, map[string]any{"deleted": true}
			feed(m, serverMsg{0, viewOf(r)})
		}, said: none},
		"the address is listed no more": {change: func(m *Shell) {
			m.hasPreview = func(int, string) bool { return false }
		}, said: none},
		"the picture fails in the room": {change: func(m *Shell) { picFail(t, m, "404") }, picture: true, before: "p"},
		"the picture goes":              {change: edit(nil), said: none},
		"another file type":             {change: edit([]map[string]any{upl("a.txt", "https://example.invalid/a.txt", nil)}), said: none},
		"ASCII from Preferences":        {change: func(m *Shell) { m.opts.ASCII = true }, said: cannot},
		"no colors":                     {change: func(m *Shell) { m.opts.NoColor = true }, said: cannot},
		"the screen is too small":       {change: func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 10, Height: 2}) }},
	} {
		for _, row := range []string{"View picture", "Read as plain text"} {
			m, f := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
			keys(m, "up")
			if tc.before != "" {
				keys(m, tc.before)
			}
			keys(m, "enter")
			tc.change(m)
			if m.msgMenu == nil || !slices.Contains(menuWords(m), "View picture") {
				t.Fatalf("%s: rows %q", name, menuWords(m))
			}
			choose(t, m, row)
			if m.msgMenu != nil {
				t.Errorf("%s, %s: menu still open", name, row)
			}
			if row == "Read as plain text" {
				if m.top() != modeView || m.viewer.pic.on || len(f.large) != 0 {
					t.Errorf("%s: plain text: %s, %d fetches", name, badges(m), len(f.large))
				}
				if deleted := strings.Contains(plainScreen(m), "message deleted"); deleted != (name == "the message is deleted") {
					t.Errorf("%s: plain text: message deleted %v:\n%s", name, deleted, plainScreen(m))
				}
				continue
			}
			shown := m.top() == modeView && m.viewer.pic.on
			if noteText(m) != tc.said || shown != tc.picture || tc.picture != (len(f.large) == 1) {
				t.Errorf("%s: View picture: bar %q, %s, %d fetches", name, noteText(m), badges(m), len(f.large))
			}
		}
	}

	// A file that comes while the menu is open adds no View picture: the
	// text, by the row and by v, and nothing fetched.
	for _, key := range []string{"v", "row"} {
		m, f := picShell(Options{}, 100, 60, picRec(1, "one"))
		keys(m, "up", "enter")
		edit(pics("a"))(m)
		if m.msgMenu == nil || slices.Contains(menuWords(m), "View picture") {
			t.Fatalf("an upload finishes: rows %q", menuWords(m))
		}
		if key == "v" {
			keys(m, "v")
		} else {
			choose(t, m, "Read as plain text")
		}
		if m.top() != modeView || m.viewer.pic.on || len(f.large) != 0 {
			t.Errorf("an upload finishes, %s: %s, %d fetches", key, badges(m), len(f.large))
		}
	}

	// A sign-out or another account closes the menu.
	for name, msg := range map[string]client.Event{
		"signed out":      client.StateChanged{State: client.SignedOut},
		"another account": client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"},
	} {
		m, f := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
		keys(m, "up", "enter")
		feed(m, serverMsg{0, msg})
		if m.msgMenu != nil || len(f.large) != 0 {
			t.Errorf("%s: menu %v, %d fetches", name, m.msgMenu != nil, len(f.large))
		}
	}
}

// C30 (B6, B8): a message that no longer folds says so.
func TestMessageMenuNoLongerFolds(t *testing.T) {
	para := rec{id: at(0, 9, 20), from: "alice", name: "Alice", text: strings.TrimSpace(strings.Repeat("word ", 400))}
	m := paneShell(Options{}, 44, 24, para)
	keys(m, "esc", "enter")
	feed(m, tea.WindowSizeMsg{Width: 200, Height: 24})
	if got := menuWords(m); len(got) == 0 || got[0] != "Unfold" {
		t.Fatalf("rows %q", got)
	}
	keys(m, "enter")
	if noteText(m) != "this message no longer folds" || m.msgMenu != nil || len(m.unfolded) != 0 {
		t.Errorf("bar %q, menu %v", noteText(m), m.msgMenu != nil)
	}
}

// C31 (B6): a room open to read, joined while the menu is open.
func TestMessageMenuJoinedMeanwhile(t *testing.T) {
	m, f := menuOn(t, true, "their message", nil)
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true}))
	if m.msgMenu == nil || m.reading() {
		t.Fatalf("menu %v, reading %v:\n%s", m.msgMenu != nil, m.reading(), plainScreen(m))
	}
	choose(t, m, "Read the room again")
	if noteText(m) != "only in a room not joined" || len(f.reads.reads) != 0 {
		t.Errorf("bar %q, reads %v", noteText(m), f.reads.reads)
	}
}

// C7 (B6): each row, by its letter or place and by a tap, leaves the shell
// as its key on the message does.
func TestMessageMenuDoesTheKey(t *testing.T) {
	// Copy link, Move and Read the room again have no key (M4.1e3, B8): their
	// action is run.
	keyOf := map[action]string{actView: "v", actPreview: "p", actLinks: "o", actReply: "r", actReact: "+",
		actThreadFrom: "t", actCopy: "c", actEditPost: "e", actDelete: "d"}
	diff := func(a, b []string) string { return strings.Join(a, "  ") + "\n" + strings.Join(b, "  ") }
	for _, reading := range []bool{false, true} {
		for _, row := range []string{"your message", "their message", "folding", "with a file", "deleted", "server notice"} {
			m, _ := menuOn(t, reading, row, nil)
			for i, r := range m.msgMenu.rows {
				byKey, kf := skShell(t, reading, skNamed(t, row), nil)
				switch {
				case r.text:
					byKey.openView(false, true)
				case r.act == actLoad:
					byKey.toggleFold()
				case keyOf[r.act] != "":
					keys(byKey, keyOf[r.act])
				default:
					// The command's answer is not run, as keys does not run one.
					byKey.do(r.act, "", tea.KeyPressMsg{})
				}
				want := skSnap(byKey, kf)

				menu, mf := menuOn(t, reading, row, nil)
				if r.letter != "" {
					keys(menu, r.letter)
				} else {
					choose(t, menu, r.words)
				}
				if got := skSnap(menu, mf); !slices.Equal(got, want) || menu.msgMenu != nil {
					t.Errorf("reading %v, %s, %q (row %d) by key:\n%s", reading, row, r.words, i, diff(got, want))
				}

				menu, mf = menuOn(t, reading, row, nil)
				tapRow(t, menu, r.words)
				if got := skSnap(menu, mf); !slices.Equal(got, want) || menu.msgMenu != nil {
					t.Errorf("reading %v, %s, %q by a tap:\n%s", reading, row, r.words, diff(got, want))
				}
			}
		}
	}
}

// C7 (B6): `View picture`, by its letter, its place and a tap, is v on the
// message.
func TestMessageMenuViewsThePicture(t *testing.T) {
	shell := func() (*Shell, *fetcher) {
		m, f := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		return m, f
	}
	want, wf := shell()
	keys(want, "v")
	if want.top() != modeView || !want.viewer.pic.on {
		t.Fatalf("v shows no picture:\n%s", plainScreen(want))
	}
	for name, do := range map[string]func(m *Shell){
		"v":     func(m *Shell) { keys(m, "v") },
		"Enter": func(m *Shell) { choose(t, m, "View picture") },
		"a tap": func(m *Shell) { tapRow(t, m, "View picture") },
	} {
		m, f := shell()
		keys(m, "enter")
		do(m)
		if m.msgMenu != nil || badges(m) != badges(want) || !m.viewer.pic.on || len(f.large) != len(wf.large) ||
			plainScreen(m) != plainScreen(want) {
			t.Errorf("%s: menu %v, %s, picture %v, %d asks, want %d:\n%s", name, m.msgMenu != nil, badges(m),
				m.viewer.pic.on, len(f.large), len(wf.large), plainScreen(m))
		}
	}
}

// C9 (B7): what is refused only for now is in the menu, and says why.
func TestMessageMenuRefusedForNow(t *testing.T) {
	m, _ := menuOn(t, false, "their message", func(m *Shell) { m.edit = &editDraft{} })
	keys(m, "r")
	if noteText(m) != "finish or Esc the edit first" {
		t.Errorf("reply: %q", noteText(m))
	}
	offline := skStates[1].set
	m, _ = menuOn(t, true, "their message", offline)
	keys(m, "+")
	if !strings.Contains(noteText(m), "not connected") || m.react != nil {
		t.Errorf("react: %q", noteText(m))
	}
}

// C10 (B8): edited, then deleted, while the menu is open.
func TestMessageMenuDeletedMeanwhile(t *testing.T) {
	m, _ := menuOn(t, false, "your message", nil)
	rows := menuWords(m)
	mine, other, long, file, gone := skMessages()
	edited := mine
	edited.log, edited.text = mine.id+5000, "edited now"
	feed(m, serverMsg{0, skViewOf(m.cur.id, edited, other, long, file, gone)})
	deleted := edited
	deleted.log, deleted.extra = mine.id+6000, map[string]any{"deleted": true}
	feed(m, serverMsg{0, skViewOf(m.cur.id, deleted, other, long, file, gone)})
	if got := menuWords(m); !slices.Equal(got, rows) {
		t.Fatalf("rows %q, were %q", got, rows)
	}
	choose(t, m, "Reply")
	if noteText(m) != "can't reply to a deleted message" || m.reply != nil {
		t.Errorf("bar %q", noteText(m))
	}
}

// C11 (B4): the menu closes by itself, and the keys meant for it wait.
func TestMessageMenuCloses(t *testing.T) {
	mine, other, long, file, gone := skMessages()
	for name, do := range map[string]func(m *Shell){
		"trimmed": func(m *Shell) { feed(m, serverMsg{0, skViewOf(m.cur.id, other, long, file, gone)}) },
		"moved away": func(m *Shell) {
			feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeMoved, Message: proto.Message{
				MessageID: fmt.Sprint(mine.id), LogID: fmt.Sprint(gone.id + 1), RoomID: "elsewhere"}}},
				serverMsg{0, skViewOf(m.cur.id, other, long, file, gone)})
		},
		"another room": func(m *Shell) { feed(m, roomsLeave(m.cur.srv, m.cur.id)) },
		"signed out": func(m *Shell) {
			m.servers[0].signedOut = true
			feed(m, serverMsg{0, client.NotJoined{}})
		},
		"another account": func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		},
		"a new user ID": func(m *Shell) {
			v := skViewOf(m.cur.id, mine, other, long, file, gone)
			v.You = "lars2"
			feed(m, serverMsg{0, v})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := menuOn(t, false, "your message", nil)
			now := paneNow
			m.now = func() time.Time { return now }
			do(m)
			if m.msgMenu != nil {
				t.Fatalf("still open:\n%s", plainScreen(m))
			}
			before := skSnap(m, f)
			now = now.Add(settleTime - time.Millisecond)
			for _, k := range []string{"j", "k", "r", "d", "e", "+", "1", "9", "enter", "esc", "up", "down", "ctrl+p", "ctrl+n"} {
				keys(m, k)
				if got := skSnap(m, f); !slices.Equal(got, before) {
					t.Errorf("%s within 500 ms: %v", k, got)
				}
			}
		})
	}
	// The time ends at the first key not meant for the menu, and holds only
	// in MESSAGES: what is typed in the switcher or a command loses no letter.
	trimmed := func(t *testing.T) *Shell {
		m, _ := menuOn(t, false, "your message", nil)
		feed(m, serverMsg{0, skViewOf(m.cur.id, other, long, file, gone)})
		if m.msgMenu != nil {
			t.Fatal("still open")
		}
		return m
	}
	m := trimmed(t)
	keys(m, "ctrl+o")
	keys(m, typed("gen1")...)
	if m.top() != modeSwitch || string(m.query) != "gen1" {
		t.Errorf("in the switcher: mode %s, query %q", badges(m), string(m.query))
	}
	if keys(m, "esc"); m.top() != modeSelection {
		t.Errorf("Esc did not close the switcher: %s", badges(m))
	}
	if keys(m, "enter"); m.msgMenu == nil {
		t.Error("Enter back in MESSAGES still waits")
	}
	m = trimmed(t)
	keys(m, "/")
	keys(m, typed("log")...)
	if string(m.draft) != "/log" {
		t.Errorf("the command line holds %q", string(m.draft))
	}
	// A question that comes takes its keys.
	m = trimmed(t)
	feed(m, outboxOf(skPost(client.Queued, nil)(m.cur.id)))
	keys(m, "ctrl+c")
	if m.confirm == nil {
		t.Fatal("no question")
	}
	if keys(m, "n"); m.confirm != nil {
		t.Error("n did not answer the question")
	}
	// A tap on the messages was meant for the menu too: a press in the time
	// is enough. The wheel scrolls, and a tap on a room goes there.
	m = trimmed(t)
	was := m.pv.sel
	x, y := menuCell(t, m, "p: preview")
	feed(m, tapAt(x, y)...)
	if len(m.previews) != 0 || m.pv.sel != was {
		t.Errorf("a tap at once: previews %d, selection %v, was %v", len(m.previews), m.pv.sel, was)
	}
	feed(m, tapAt(x, y)[0])
	step(m, settleTime)
	feed(m, tapAt(x, y)[1])
	if len(m.previews) != 0 || m.pv.sel != was {
		t.Errorf("a press at once: previews %d, selection %v, was %v", len(m.previews), m.pv.sel, was)
	}
	feed(m, tapAt(x, y)...)
	if len(m.previews) != 1 {
		t.Errorf("a tap after the time: previews %d", len(m.previews))
	}
	m = trimmed(t)
	was = m.pv.sel
	if feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}); m.pv.sel == was {
		t.Error("the wheel did not scroll")
	}
	m = trimmed(t)
	x, y = menuCell(t, m, "random")
	if feed(m, tapAt(x, y)...); m.cur.id != "random" {
		t.Errorf("a tap on a room at once: %v", m.cur)
	}
	// d on an unsent row waits its second: the last message goes, and the
	// selection lands on the row under it.
	m, f := menuOn(t, false, "deleted", nil)
	now := m.now()
	m.now = func() time.Time { return now }
	feed(m, outboxOf(skPost(client.Queued, nil)(m.cur.id)))
	if m.msgMenu == nil {
		t.Fatal("an unsent post closed the menu")
	}
	feed(m, serverMsg{0, skViewOf(m.cur.id, mine, other, long, file)})
	if m.msgMenu != nil || m.selOut() == nil {
		t.Fatalf("menu %v, not on the unsent row:\n%s", m.msgMenu != nil, plainScreen(m))
	}
	m.cameAt = time.Time{} // B4 alone, without the guard of a row that came (M4.1a1, B20)
	now = now.Add(settleTime + time.Millisecond)
	keys(m, "d")
	if len(f.outbox.discards) != 0 {
		t.Errorf("d discarded within a second")
	}
	now = now.Add(discardWait)
	keys(m, "d")
	if len(f.outbox.discards) != 1 {
		t.Errorf("d after a second: %v\n%s", f.outbox.discards, plainScreen(m))
	}
}

// C12 (B3, B4): a question over the menu stays; the menu is there after a
// no, or closes under it.
func TestMessageMenuUnderQuestion(t *testing.T) {
	_, other, long, file, gone := skMessages()
	for _, closes := range []bool{false, true} {
		m, _ := menuOn(t, false, "your message", nil)
		feed(m, outboxOf(skPost(client.Queued, nil)(m.cur.id)))
		keys(m, "ctrl+c")
		if m.confirm == nil || m.msgMenu == nil {
			t.Fatalf("no question over the menu:\n%s", plainScreen(m))
		}
		if closes {
			feed(m, serverMsg{0, skViewOf(m.cur.id, other, long, file, gone)})
			if m.confirm == nil || m.msgMenu != nil {
				t.Errorf("question %v, menu %v", m.confirm != nil, m.msgMenu != nil)
			}
			continue
		}
		keys(m, "n")
		if m.confirm != nil || m.msgMenu == nil {
			t.Errorf("after no: question %v, menu %v", m.confirm != nil, m.msgMenu != nil)
		}
	}
}

// C14 (B9).
func TestMessageMenuKeys(t *testing.T) {
	m, f := menuOn(t, false, "your message", nil)
	n := len(m.msgMenu.rows)
	sel := func(k string, want int) {
		t.Helper()
		keys(m, k)
		if m.msgMenu == nil || m.msgMenu.sel != want {
			t.Fatalf("%s: menu %v, want row %d", k, m.msgMenu, want)
		}
	}
	sel("up", 0)
	sel("down", 1)
	sel("j", 2)
	sel("ctrl+n", 3)
	sel("k", 2)
	sel("ctrl+p", 1)
	sel("J", 2)
	sel("K", 1)
	for range n {
		keys(m, "down")
	}
	sel("down", n-1)
	before := skSnap(m, f)
	for _, k := range []string{"L", "M", "l", "m", "x", "S", "z", "p", "0", "space", "tab", "?", "i", "ctrl+j"} {
		sel(k, n-1)
		if got := skSnap(m, f); !slices.Equal(got, before) {
			t.Errorf("%s did %v", k, got)
		}
	}
	for _, tc := range []struct{ key, words string }{{"R", "Reply"}, {"y", "Copy text"}, {"Y", "Copy text"}, {"1", "Open link"}, {"9", "Copy link to message"}} {
		a, af := menuOn(t, false, "your message", nil)
		b, bf := menuOn(t, false, "your message", nil)
		keys(a, tc.key)
		choose(t, b, tc.words)
		if got, want := skSnap(a, af), skSnap(b, bf); !slices.Equal(got, want) || a.msgMenu != nil {
			t.Errorf("%s: %v, want %v", tc.key, got, want)
		}
	}
	q, _ := menuOn(t, false, "your message", nil)
	if keys(q, "Q"); q.msgMenu != nil {
		t.Error("Q did not close")
	}
	lf, _ := menuOn(t, false, "their message", func(m *Shell) { m.returnSet = returnLF })
	step(lf, time.Second) // not the \n of the Enter that opened it
	if keys(lf, "ctrl+j"); lf.msgMenu != nil || lf.reply == nil {
		t.Errorf("ctrl+j with Return lf:\n%s", plainScreen(lf))
	}
}

// messageMenuKeysAnywhere is TestMenuKeysAnywhere's message menu (M4.1e2,
// C13, B3).
func messageMenuKeysAnywhere(t *testing.T) {
	for _, k := range []string{"esc", "q"} {
		m, f := menuOn(t, false, "your message", nil)
		before := skSnap(m, f)
		if keys(m, k); m.msgMenu != nil || !slices.Equal(skSnap(m, f), before) {
			t.Errorf("%s: menu %v, %v", k, m.msgMenu != nil, skSnap(m, f))
		}
	}
	for _, k := range []string{"ctrl+o", "ctrl+k"} {
		m, _ := menuOn(t, false, "your message", nil)
		if keys(m, k); m.msgMenu != nil || m.top() != modeSwitch {
			t.Errorf("%s: menu %v, stack %s", k, m.msgMenu != nil, badges(m))
		}
	}
	m, _ := menuOn(t, false, "your message", nil)
	var asked []int
	m.reconnect = func(i int) { asked = append(asked, i) }
	mouse := m.mouseOff
	if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) {
		t.Error("ctrl+l did not redraw")
	}
	keys(m, "ctrl+y")
	keys(m, "ctrl+t")
	feed(m, tea.PasteMsg{Content: "r"})
	// M4.1d1, B17: Ctrl+Y leaves the mouse as it was.
	if m.msgMenu == nil || m.mouseOff != mouse || len(asked) == 0 || len(m.draft) != 0 || m.reply != nil {
		t.Errorf("menu %v, mouse %v, reconnects %v, draft %q", m.msgMenu != nil, m.mouseOff, asked, string(m.draft))
	}
	if cmd := keys(m, "ctrl+c"); cmd == nil {
		t.Error("ctrl+c did nothing")
	}
}

// C15 (B10): a held Enter goes no further than the row it chose.
func TestMessageMenuHeldEnter(t *testing.T) {
	for _, row := range []string{"Open link", "Delete"} {
		m, f := menuOn(t, false, "your message", nil)
		now := paneNow
		m.now = func() time.Time { return now }
		choose(t, m, row)
		before := skSnap(m, f)
		for range 5 {
			now = now.Add(900 * time.Millisecond)
			keys(m, "enter")
			if got := skSnap(m, f); !slices.Equal(got, before) {
				t.Errorf("%s: a held Enter: %v", row, got)
			}
		}
		now = now.Add(enterAgain)
		keys(m, "enter")
		if row == "Open link" && slices.Equal(skSnap(m, f), before) {
			t.Errorf("%s: Enter a second later did nothing", row)
		}
	}
	// Another key ends it.
	m, _ := menuOn(t, false, "their message", nil)
	keys(m, "enter")
	keys(m, "h", "enter")
	if len(m.draft) != 0 {
		t.Errorf("a reply typed at once was not sent: %q", string(m.draft))
	}
	// So do a paste, a click and the wheel: Enter then sends the reply, or
	// after the wheel, which selects, opens the menu.
	for name, msg := range map[string]tea.Msg{
		"paste": tea.PasteMsg{Content: "ok"},
		"click": tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft},
		"wheel": tea.MouseWheelMsg{X: 60, Y: 5, Button: tea.MouseWheelUp},
	} {
		m, f := menuOn(t, false, "their message", nil)
		keys(m, "enter")
		if name != "paste" {
			m.draft = []rune("ok")
		}
		feed(m, msg)
		keys(m, "enter")
		if name == "wheel" && m.msgMenu == nil || name != "wheel" && len(f.outbox.posts) != 1 {
			t.Errorf("Enter after a %s: menu %v, posts %v", name, m.msgMenu != nil, f.outbox.posts)
		}
	}
	// A letter starts no such time.
	m, _ = menuOn(t, false, "your message", nil)
	keys(m, "d")
	if !m.menuEnter.IsZero() {
		t.Error("a letter started the time")
	}
}

// C15 (B10): an Enter held down that went to a room, came to the messages
// from a question or the picker, or closed another menu over them, opens no
// menu there.
func TestMessageMenuHeldEnterGoes(t *testing.T) {
	// In MESSAGES in #general; #ops and #Lab, open to read, are the rooms to
	// go to, each with a message.
	shell := func(t *testing.T, w int) *Shell {
		m, _, _ := readingShell(t, Options{}, w, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat",
			Capabilities: []string{"rooms", "history", "command", "edit", "reactions", "status"}}}}, labView("in the lab"))
		m.goTo(roomRef{0, "general"})
		feed(m, serverMsg{0, skViewOf("general", rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine"})})
		keys(m, "esc")
		m.setMute = func(int, string, client.Mute) bool { return true }
		m.reactSend = func(int, store.LogID, string, []string, []string) (uint64, error) { return 1, nil }
		return m
	}
	general := roomRef{0, "general"}
	// press presses ks, the last one the Enter that is then held. A menu
	// opened from ROOMS is over MESSAGES once the terminal is too narrow for
	// the sidebar.
	press := func(t *testing.T, m *Shell, ks []string) {
		t.Helper()
		last := len(ks) - 1
		keys(m, ks[:last]...)
		if m.menu != nil {
			feed(m, tea.WindowSizeMsg{Width: 50, Height: 30})
			if m.menu == nil || m.top() != modeSelection {
				t.Fatalf("no menu over MESSAGES, mode %s:\n%s", badges(m), plainScreen(m))
			}
		}
		if m.inMessages() {
			t.Fatalf("in MESSAGES before the Enter:\n%s", plainScreen(m))
		}
		keys(m, ks[last])
	}
	for name, tc := range map[string]struct {
		w      int
		before []string
		to     roomRef
	}{
		"ROOMS, the room in view":    {100, []string{"left", "enter"}, general},
		"the switcher":               {100, append(append([]string{"ctrl+k"}, typed("ops")...), "enter"), roomRef{0, "ops"}},
		"the switcher over ROOMS":    {100, append(append([]string{"left", "ctrl+k"}, typed("ops")...), "enter"), roomRef{0, "ops"}},
		"Left in a narrow terminal":  {50, append(append([]string{"left"}, typed("ops")...), "enter"), roomRef{0, "ops"}},
		"the switcher, to read":      {100, append(append([]string{"ctrl+k"}, typed("lab")...), "enter"), labRef},
		"a question answered no":     {100, []string{"d", "enter"}, general},
		"a reaction picked by Enter": {100, append(append([]string{"+"}, typed(":eyes")...), "enter"), general},
		"a mute menu, narrowed":      {100, []string{"left", "m", "enter"}, general},
	} {
		t.Run(name, func(t *testing.T) {
			for _, held := range []string{"enter", "ctrl+j"} {
				m := shell(t, tc.w)
				if held == "ctrl+j" {
					m.returnSet = returnLF
				}
				press(t, m, tc.before)
				if m.cur != tc.to || !m.inMessages() {
					t.Fatalf("view %v, mode %s:\n%s", m.cur, badges(m), plainScreen(m))
				}
				if tc.to != general {
					v := skViewOf(tc.to.id, rec{id: at(4, 9, 1), from: "bob", name: "Bob", text: "theirs"})
					feed(m, serverMsg{0, v})
				}
				for range 5 {
					step(m, 900*time.Millisecond)
					if keys(m, held); m.msgMenu != nil || m.reply != nil || m.top() != modeSelection {
						t.Fatalf("a held %s: menu %v, mode %s", held, m.msgMenu != nil, badges(m))
					}
				}
				step(m, enterAgain)
				if keys(m, held); m.msgMenu == nil {
					t.Fatalf("%s a second later opened no menu:\n%s", held, plainScreen(m))
				}
			}
			// Another key, a paste, a click and the wheel end it.
			for what, msg := range map[string]tea.Msg{
				"key":   key("k"),
				"paste": tea.PasteMsg{Content: "ok"},
				"click": tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft},
				"wheel": tea.MouseWheelMsg{X: 45, Y: 5, Button: tea.MouseWheelUp},
			} {
				m := shell(t, tc.w)
				press(t, m, tc.before)
				if tc.to != general {
					feed(m, serverMsg{0, skViewOf(tc.to.id, rec{id: at(4, 9, 1), from: "bob", name: "Bob", text: "theirs"})})
				}
				feed(m, msg)
				if keys(m, "enter"); m.msgMenu == nil {
					t.Errorf("Enter after a %s opened no menu:\n%s", what, plainScreen(m))
				}
			}
		})
	}
	// From the input the switcher goes back to the input, where Enter is not
	// held: a short message typed at once is sent. A tap and a digit that go
	// to a room hold nothing.
	m, s, _ := joinShell(Options{}, 100, 30)
	keys(m, "ctrl+k")
	keys(m, typed("ops")...)
	keys(m, "enter")
	m.draft = []rune("ok")
	if keys(m, "enter"); m.top() != modeInput || len(s.posts) != 1 {
		t.Errorf("from the input: mode %s, posts %v", badges(m), s.posts)
	}
	m = shell(t, 100)
	keys(m, "left", "1")
	feed(m, serverMsg{0, skViewOf(m.cur.id, rec{id: at(4, 9, 1), from: "bob", name: "Bob", text: "theirs"})})
	if keys(m, "enter"); m.msgMenu == nil {
		t.Errorf("a digit held Enter:\n%s", plainScreen(m))
	}
}

// C17 (B11): taps and the wheel.
func TestMessageMenuTaps(t *testing.T) {
	m, f := menuOn(t, false, "your message", nil)
	before := skSnap(m, f)
	b, _, _ := m.msgMenuPlace(m.width, m.height)
	feed(m, tapAt(b.x, b.y)...)
	feed(m, tapAt(b.x+3, b.y)...)
	if m.msgMenu == nil {
		t.Fatal("a tap on the border closed it")
	}
	x, y := menuCell(t, m, "Reply")
	feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	feed(m, tea.MouseReleaseMsg{X: x, Y: y + 1, Button: tea.MouseLeft})
	if m.msgMenu == nil || !slices.Equal(skSnap(m, f), before) {
		t.Fatalf("a press and release on two rows: %v", skSnap(m, f))
	}
	feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
	if m.msgMenu.sel != 1 {
		t.Errorf("wheel: row %d", m.msgMenu.sel)
	}
	feed(m, tapAt(0, 0)...)
	if m.msgMenu != nil || !slices.Equal(skSnap(m, f), before) {
		t.Errorf("a tap outside: menu %v, %v", m.msgMenu != nil, skSnap(m, f))
	}
	// Past the window's end.
	m, _ = menuOn(t, false, "your message", nil)
	feed(m, tea.WindowSizeMsg{Width: 60, Height: 8})
	for range 20 {
		feed(m, tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelDown})
	}
	last := m.msgMenu.rows[len(m.msgMenu.rows)-1].words
	if m.msgMenu.sel != len(m.msgMenu.rows)-1 || !strings.Contains(plainScreen(m), last) {
		t.Errorf("row %d, no %q:\n%s", m.msgMenu.sel, last, plainScreen(m))
	}
	// Mouse off.
	m, f = menuOn(t, false, "your message", nil)
	x, y = menuCell(t, m, "Reply")
	m.mouseOff = true
	before = skSnap(m, f)
	feed(m, tapAt(x, y)...)
	feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
	if m.msgMenu == nil || m.msgMenu.sel != 0 || !slices.Equal(skSnap(m, f), before) {
		t.Errorf("mouse off: %v", skSnap(m, f))
	}
}

// C19 (B12, B13): every size from 4 rows and the least width.
func TestMessageMenuFits(t *testing.T) {
	m, _ := menuOn(t, false, "folding", nil)
	rows := len(m.msgMenu.rows)
	for h := max(minHeight, 4); h <= 24; h++ {
		for _, w := range []int{minWidth, 44, 59, 60, 72, 100} {
			feed(m, tea.WindowSizeMsg{Width: w, Height: h})
			for sel := range rows {
				m.msgMenu.sel = sel
				b, top, k := m.msgMenuPlace(w, h)
				if b.x < 0 || b.x+b.bw > w || b.y < 0 || b.y+1+k > h-1 || sel < top || sel >= top+k {
					t.Fatalf("%dx%d, row %d: box %+v, rows %d from %d", w, h, sel, b, k, top)
				}
				screen := strings.Split(plainScreen(m), "\n")
				got := screen[b.y+1+sel-top]
				r := m.msgMenu.rows[sel]
				if !strings.Contains(got, "▶") || r.letter != "" && !strings.Contains(got, r.letter+" │") {
					t.Fatalf("%dx%d, row %d %q: %q", w, h, sel, r.words, got)
				}
				count := fmt.Sprintf("%d–%d of %d", top+1, top+k, rows)
				if (k < rows) != strings.Contains(screen[b.y], count) {
					t.Fatalf("%dx%d, row %d: %q on %q", w, h, sel, count, screen[b.y])
				}
			}
		}
	}
}

// C20 (S-M11): hostile names and texts come out clean.
func TestMessageMenuHostile(t *testing.T) {
	run := func(h string) *Shell {
		m := paneShell(Options{}, 100, 30, rec{id: at(0, 9, 20), from: "mal", name: h + "MARK", text: h + " TEXTMARK https://a.example/"})
		keys(m, "esc", "enter")
		return m
	}
	plain := screen(run(""))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m := run(h)
		if m.msgMenu == nil {
			t.Fatal("no menu")
		}
		s := screen(m)
		if !strings.Contains(ansi.Strip(s), "MARK's message") && !strings.Contains(ansi.Strip(s), "…'s message") {
			t.Errorf("no title:\n%s", ansi.Strip(s))
		}
		hostile.Check(t, "menu", s, hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
	}
}

// C21 (B7, B8): the largest message's links are searched when the menu
// opens and not at each draw, and its body is not rendered again.
func TestMessageMenuWorkBound(t *testing.T) {
	m := paneShell(Options{}, 100, 30, foldRecs(5000)...)
	p := m.panes[m.cur]
	w, _ := m.paneSize()
	it := &p.items[len(p.items)-1]
	body := m.body(p, it, w)
	keys(m, "esc")
	n := m.linkSearches
	keys(m, "enter")
	if got := m.linkSearches - n; got > 2 {
		t.Errorf("opening searched the links %d times", got)
	}
	n = m.linkSearches
	for range 10 {
		keys(m, "down")
		m.View()
	}
	if got := m.linkSearches - n; got != 0 {
		t.Errorf("drawing searched the links %d times", got)
	}
	if again := m.body(p, it, w); &again[0] != &body[0] {
		t.Error("the body was rendered again")
	}
}

// editCaps is a server frame that lets the message be edited.
var editCaps = serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat",
	Capabilities: []string{"rooms", "history", "command", "edit", "reactions"}}}}

// C32 (B17): a /join and an /add-server wait while the menu is open.
func TestMessageMenuFollowWaits(t *testing.T) {
	for name, tc := range followsUnderMenu(t) {
		for _, row := range []string{"", "Copy text", "Reply", "Edit", "Start a thread"} {
			for _, tap := range []bool{false, true} {
				if row == "" && tap {
					continue
				}
				m := tc.open()
				switch {
				case row == "":
					keys(m, "esc")
				case tap:
					tapRow(t, m, row)
				default:
					choose(t, m, row)
				}
				moved := row == "" || row == "Copy text"
				if (m.cur == tc.to) != moved {
					t.Errorf("%s, %q, tap %v: view %v:\n%s", name, row, tap, m.cur, plainScreen(m))
				}
			}
		}
	}
}

// followUnderMenu is a line whose room is there and waits for the menu open
// on your message in #general.
type followUnderMenu struct {
	open func() *Shell
	to   roomRef
}

func followsUnderMenu(t *testing.T) map[string]followUnderMenu {
	join := func() *Shell {
		t.Helper()
		m, _, _ := joinShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
		joinLineRun(m, "/join late")
		askBegins(m)
		feed(m, serverMsg{0, skViewOf("general", rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine"})})
		feed(m, editCaps)
		keys(m, "esc", "enter")
		if m.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(m))
		}
		feed(m, roomsPut(0, client.Room{ID: "late", Title: "Late"}), listing(0))
		if m.cur.id != "general" || m.msgMenu == nil {
			t.Fatalf("moved under the menu: %v", m.cur)
		}
		return m
	}
	add := func() *Shell {
		m := addedShell(t)
		feed(m, serverMsg{0, skViewOf("general", rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine"})})
		feed(m, editCaps)
		keys(m, "esc", "enter")
		if m.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(m))
		}
		feed(m, newRooms()...)
		if m.cur.id != "general" || m.msgMenu == nil {
			t.Fatalf("moved under the menu: %v", m.cur)
		}
		return m
	}
	return map[string]followUnderMenu{"/join": {join, roomRef{0, "late"}}, "/add-server": {add, roomRef{2, "lobby"}}}
}

// B17: a choice that is refused began nothing, so the room of a waiting
// line still opens, and the refusal is what the bar says, not the
// `created #x` of a /create whose wait ended.
func TestMessageMenuRefusedKeepsWait(t *testing.T) {
	mine := rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine"}
	gone := mine
	gone.log, gone.extra = mine.id+5000, map[string]any{"deleted": true}
	for row, why := range map[string]string{
		"Reply":          "can't reply to a deleted message",
		"Edit":           "can't edit a deleted message",
		"Start a thread": "can't start a thread from a deleted message",
	} {
		for _, tap := range []bool{false, true} {
			m, _, _ := createQueued(t, "/create vault", false)
			feed(m, createEnd(501, "vault", nil), outboxOf())
			feed(m, serverMsg{0, skViewOf("general", mine)}, editCaps)
			keys(m, "esc", "enter")
			if m.msgMenu == nil || m.jf == nil {
				t.Fatalf("menu %v, follow %+v:\n%s", m.msgMenu != nil, m.jf, plainScreen(m))
			}
			feed(m, serverMsg{0, skViewOf("general", gone)})
			if tap {
				tapRow(t, m, row)
			} else {
				choose(t, m, row)
			}
			if noteText(m) != why || m.jf == nil {
				t.Errorf("%s, tap %v: bar %q, follow %+v", row, tap, noteText(m), m.jf)
			}
			feed(m, roomsPut(0, vaultRoom))
			if m.cur != (roomRef{0, "vault"}) {
				t.Errorf("%s, tap %v: the room did not open: %v", row, tap, m.cur)
			}
			// A /join and an /add-server whose room is there already.
			for name, tc := range followsUnderMenu(t) {
				m := tc.open()
				feed(m, serverMsg{0, skViewOf("general", gone)})
				if m.msgMenu == nil {
					t.Fatalf("%s: the menu closed", name)
				}
				if tap {
					tapRow(t, m, row)
				} else {
					choose(t, m, row)
				}
				if noteText(m) != why || m.cur != tc.to {
					t.Errorf("%s, %s, tap %v: bar %q, view %v", name, row, tap, noteText(m), m.cur)
				}
			}
		}
	}
}

// N86 (docs/DESIGN.md §4.3; B12): the title cuts a name, not the ID that
// tells its account from another, as the pane's header does.
func TestN86_MessageMenuTitleKeepsID(t *testing.T) {
	const uuid = "0b9d6c4e-1f2a-4b3c-8d7e-9a0b1c2d3e4f"
	long := "Alexandra Konstantinopoulou"
	for _, tc := range []struct {
		w             int
		uid, name     string
		twin          bool
		title, header string
	}{
		{100, "u_7f3a9c21", long, true, "Alexandra Kon… (@u_7f3a9c21)'s message", long + " (@u_7f3a9c21)"},
		{100, uuid, "Mark", true, "Mark (@0b9d6c4e-1f2a-4b3c-8d7e-9a0b1…)", "Mark (@" + uuid + ")"},
		{100, "u_7f3a9c21", "Mark", true, "Mark (@u_7f3a9c21)'s message", "Mark (@u_7f3a9c21)"},
		{100, "u_7f3a9c21", long + " Smith", false, "Alexandra Konstantinopoulou…'s message", long + " Smith"},
	} {
		recs := []rec{{id: at(0, 9, 20), from: tc.uid, name: tc.name, text: "hi"}}
		if tc.twin {
			recs = append([]rec{{id: at(0, 9, 10), from: "other", name: tc.name, text: "ho"}}, recs...)
		}
		m := paneShell(Options{}, tc.w, 30, recs...)
		keys(m, "esc", "enter")
		if s := plainScreen(m); !strings.Contains(s, " "+tc.title+" ") || !strings.Contains(s, tc.header+"  09:20") {
			t.Errorf("%s of %s: no title %q:\n%s", tc.name, tc.uid, tc.title, s)
		}
		checkGrid(t, m, tc.w, 30)
	}
	// Two of one name are told apart on a narrow terminal.
	for uid, title := range map[string]string{"u_7f3a9c21": "Alexand… (@u_7f3a9c21)", "u_9e551b02": "Alexand… (@u_9e551b02)"} {
		m := paneShell(Options{}, 32, 30, rec{id: at(0, 9, 10), from: "other", name: "Alexandra", text: "ho"},
			rec{id: at(0, 9, 20), from: uid, name: "Alexandra", text: "hi"})
		keys(m, "esc", "enter")
		if s := plainScreen(m); !strings.Contains(s, " "+title+" ") {
			t.Errorf("%s: no title %q:\n%s", uid, title, s)
		}
	}
	// In every narrower box the title is whole: one ellipsis for each cut, a
	// parenthesis closed, and the ID from the 12 cells it takes with a name
	// (authorIn; 14 in ASCII), as long as it is there without `'s message`, so
	// that a wider title never shows less of it.
	for _, tc := range []struct {
		o         Options
		name, uid string
		other     string // another's ID, of the same name
	}{
		{Options{}, long, "u_7f3a9c21", "u_9e551b02"},
		{Options{ASCII: true}, long, "u_7f3a9c21", "u_9e551b02"},
		{Options{}, "Alexandra", "u_7f3a9c21", "u_9e551b02"},
		{Options{}, "Alexandra", uuid, "0b9d6c4e-1f2a-4b3c-8d7e-9a0b1c2d3e50"},
		{Options{ASCII: true}, "Alexandra", uuid, "0b9d6c4e-1f2a-77aa-8d7e-9a0b1c2d3e4f"},
	} {
		o := tc.o
		open := func(uid, twin string) *Shell {
			m := paneShell(o, 100, 30, rec{id: at(0, 9, 10), from: twin, name: tc.name, text: "ho"},
				rec{id: at(0, 9, 20), from: uid, name: tc.name, text: "hi"})
			keys(m, "esc", "enter")
			return m
		}
		m, m2 := open(tc.uid, tc.other), open(tc.other, tc.uid)
		ell, least := m.glyphs().ell, 12
		if o.ASCII {
			least = 14
		}
		whole := func(where, got string, room int) {
			t.Helper()
			if n := ansi.StringWidth(got); n > room {
				t.Errorf("%s: %q is %d cells, over %d", where, got, n, room)
			}
			if strings.Contains(got, ell+ell) || strings.Contains(got, ell+" "+ell) || strings.Count(got, "(") != strings.Count(got, ")") {
				t.Errorf("%s: %q", where, got)
			}
			if room >= least && !strings.Contains(got, " (@"+tc.uid[:1]) {
				t.Errorf("%s: no ID in %q", where, got)
			}
			// alone is the title without `'s message`.
			alone := m.panes[m.cur].authorIn(m.selItem().m.From, room, 0, ell).String()
			if ansi.StringWidth(alone) <= room && idIn(got) != idIn(alone) {
				t.Errorf("%s: %q shows less of the ID than %q", where, got, alone)
			}
		}
		shown := 0
		for room := 4; room <= 70; room++ {
			got, got2 := m.msgMenuTitle(room).String(), m2.msgMenuTitle(room).String()
			whole(fmt.Sprintf("%d cells", room), got, room)
			n := len(strings.TrimSuffix(idIn(got), ell))
			if n < shown {
				t.Errorf("%d cells: %q shows %d of the ID, a narrower title %d", room, got, n, shown)
			}
			shown = n
			alone := m.panes[m.cur].authorIn(m.selItem().m.From, room, 0, ell)
			alone2 := m2.panes[m2.cur].authorIn(m2.selItem().m.From, room, 0, ell)
			if alone.Width() <= room && alone.String() != alone2.String() && got == got2 {
				t.Errorf("%d cells: both titles are %q, not told apart", room, got)
			}
		}
		if shown != len(tc.uid) {
			t.Errorf("70 cells show %d of the ID %s", shown, tc.uid)
		}
		// As drawn, from the narrowest terminal: with all the rows, and with
		// the label of a window of 13, which takes room from the title.
		for _, h := range []int{30, 11} {
			if h == 11 {
				for len(m.msgMenu.rows) < 13 {
					m.msgMenu.rows = append(m.msgMenu.rows, msgRow{words: "a row"})
				}
			}
			for w := minWidth; w <= 100; w++ {
				feed(m, tea.WindowSizeMsg{Width: w, Height: h})
				b, _, _ := m.msgMenuPlace(w, h)
				border := []rune(strings.Split(plainScreen(m), "\n")[b.y])
				room := b.bw - 6
				if h == 11 {
					label := " 1–9 of 13 "
					if o.ASCII {
						label = " 1-9 of 13 "
					}
					room -= ansi.StringWidth(label)
					if !strings.Contains(string(border), label) {
						t.Fatalf("%dx%d: no %q in %q", w, h, label, string(border))
					}
				}
				title := m.msgMenuTitle(room).String()
				if !strings.Contains(string(border), " "+title+" ") {
					t.Errorf("%dx%d: no title %q in %q", w, h, title, string(border))
				}
				whole(fmt.Sprintf("%dx%d", w, h), title, room)
			}
		}
	}
}

// idIn is the user_id that a title shows after a name, its cut included.
func idIn(title string) string {
	_, id, _ := strings.Cut(title, " (@")
	id, _, _ = strings.Cut(id, ")")
	return id
}

// C33 (B1, B13): a screen too small to draw.
func TestMessageMenuTinyScreen(t *testing.T) {
	m, _ := skShell(t, false, skNamed(t, "their message"), nil)
	feed(m, tea.WindowSizeMsg{Width: minWidth - 1, Height: 40})
	if keys(m, "enter"); m.msgMenu != nil {
		t.Error("opened on a tiny screen")
	}
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
	keys(m, "enter")
	feed(m, tea.WindowSizeMsg{Width: minWidth - 1, Height: 2}, tea.WindowSizeMsg{Width: 100, Height: 40})
	if m.msgMenu == nil {
		t.Error("closed by a resize there and back")
	}
}

// C22 (B14): the badge and hint, and the other menus as before.
func TestMessageMenuBar(t *testing.T) {
	m, _ := menuOn(t, false, "their message", nil)
	for _, tc := range []struct {
		w    int
		want string
	}{{100, "↑↓ move · Enter · Esc"}, {44, "Esc"}, {20, ""}} {
		got := strings.TrimRight(bar(m, tc.w), " ")
		if !strings.HasPrefix(got, " MENU ") || !strings.HasSuffix(got, tc.want) {
			t.Errorf("%d columns: %q", tc.w, got)
		}
	}
	mm, _ := muteShell(Options{}, 100, 24, false)
	toCursor(t, mm, "general")
	keys(mm, "m")
	if got := bar(mm, 100); strings.Contains(got, " MENU ") || !strings.Contains(got, "Esc back") {
		t.Errorf("mute menu: %q", got)
	}
}

// C23 (B15): the selection hint on a row with a menu.
func TestMessageMenuHint(t *testing.T) {
	const full = "Enter actions · i write · ? help · j/k move · ← rooms"
	for _, tc := range []struct {
		row  string
		want string
	}{{"their message", full + " · r reply"}, {"server notice", full}, {"deleted", full}} {
		m, _ := skShell(t, false, skNamed(t, tc.row), nil)
		g := unicodeShell
		h := m.selectionHints(g, true, false)
		if h[0] != tc.want && !strings.HasPrefix(h[0], tc.want+" · ") {
			t.Errorf("%s: %q, want %q", tc.row, h[0], tc.want)
		}
		if last := h[len(h)-1]; last != "Enter actions" {
			t.Errorf("%s: shortest %q", tc.row, last)
		}
		if got := m.selectionHints(g, false, false)[0]; strings.Contains(got, "rooms") {
			t.Errorf("%s without rooms: %q", tc.row, got)
		}
		if got, want := m.selectionHints(g, true, true), []string{"Enter actions · F3 log · i write", "Enter actions · F3 log", "F3 log"}; !slices.Equal(got, want) {
			t.Errorf("%s with a notice: %q", tc.row, got)
		}
	}
}

// C18, C5 (B12, B13): where the box is drawn and how it looks.
func TestMessageMenuGolden(t *testing.T) {
	full := rec{id: at(0, 9, 30), from: "lars", name: "Lars", text: "a link https://example.org/a"}
	long := rec{id: at(0, 9, 31), from: "bob", name: "Bob With A Very Long Display Name Indeed", text: lines(29)}
	short := rec{id: at(0, 9, 1), from: "bob", name: "Bob", text: "short"}
	fill := func(n int) []rec {
		var out []rec
		for i := range n {
			out = append(out, rec{id: at(0, 8, i), from: "carol", name: "Carol", text: fmt.Sprintf("line %d", i)})
		}
		return out
	}
	for name, tc := range map[string]struct {
		o    Options
		w, h int
		recs []rec
		keys []string
	}{
		"under100":  {Options{}, 100, 30, append([]rec{short}, fill(20)...), []string{"esc", "g", "enter"}},
		"above100":  {Options{}, 100, 30, append(fill(20), full), nil},
		"over100":   {Options{}, 100, 24, []rec{long}, nil},
		"over72":    {Options{}, 72, 24, []rec{long}, nil},
		"compact44": {Options{}, 44, 30, append(fill(5), long), nil},
		"ascii72":   {Options{ASCII: true, NoColor: true}, 72, 30, []rec{long}, nil},
		"window60":  {Options{}, 60, 6, append(fill(5), full), []string{"down", "down", "down", "down", "down"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := paneShell(tc.o, tc.w, tc.h, tc.recs...)
			keys(m, "esc", "enter")
			if len(tc.keys) > 0 && tc.keys[0] == "esc" {
				m.menuEnter = time.Time{}
			}
			keys(m, tc.keys...)
			if m.msgMenu == nil {
				t.Fatal("no menu")
			}
			golden.RequireEqual(t, screen(m))
			checkGrid(t, m, tc.w, tc.h)
		})
	}
}

// C8 (B7; M4.1e4, B9): every reason offers() gives an action of a row with
// a menu is sorted, as for good or for now.
func TestMessageMenuRefusals(t *testing.T) {
	want := map[string]sorting{
		"can't reply to a deleted message":                                   forGood,
		"can't react to a deleted message":                                   forGood,
		"can't start a thread from a deleted message":                        forGood,
		"can't edit a deleted message":                                       forGood,
		"can't edit someone else's message":                                  forGood,
		"already deleted":                                                    forGood,
		"can't delete someone else's message":                                forGood,
		"can't move a deleted message":                                       forGood,
		"can't copy a deleted message":                                       forGood,
		"no text to copy":                                                    forGood,
		"no links in this message":                                           forGood,
		"no preview in this message":                                         forGood,
		"no preview: this terminal can't show one":                           forGood,
		"a notice has no link":                                               forGood,
		"this server doesn't allow reactions":                                forGood,
		"this server doesn't allow editing":                                  forGood,
		"this server doesn't allow deleting":                                 forGood,
		"this server doesn't allow moving":                                   forGood,
		"can't react: this message has more reactions than the client keeps": forGood,
		"Example Chat has no rooms":                                          forGood,
		"no other room to move to":                                           forGood,
		"not connected yet":                                                  forNow,
		"! not connected, nothing sent":                                      forNow,
		"! Example Chat is not signed in: nothing sent":                      forNow,
		"Example Chat is not signed in: nothing sent":                        forNow,
		"finish or Esc the command first":                                    forNow,
		"finish or Esc the edit first":                                       forNow,
		"finish or Esc the thread title first":                               forNow,
		"still saving your edit":                                             forNow,
		"still deleting this message":                                        forNow,
		"still moving this message":                                          forNow,
		"may be deleted already — d on the row under it discards the delete": forNow,
		"still streaming; edit when it ends":                                 forNow,
		reactBehind:                                                          forNow,
		strandedText:                                                         forNow,
		"too large to copy; press v":                                         forNow,
		"too large to copy; Enter, then Read as plain text":                  forNow, // M4.1e3, B7
		// The other rows' (M4.1e4, B9).
		"a command has no link":                             forGood,
		"not sent yet: no thread can start from it":         forNow,
		"not sent yet: no link":                             forNow,
		"not sent — d discards it":                          forNow,
		"can't edit it while it is being sent":              forNow,
		tryingText:                                          forNow,
		"discard the failed one made as another user first": forNow,
		"the one above is sent again in 5s":                 forNow,
	}
	// A move in a room open to read is left out whatever its words are.
	moveWords := map[string]bool{}
	seen := map[string]bool{}
	walk := func(name string, m *Shell) {
		t.Helper()
		if it := m.selItem(); it == nil || m.retriesAtOnce(it) {
			return
		}
		for _, o := range m.offers() {
			if o.act == actMarkRead {
				continue // no row of the menu
			}
			for _, c := range o.refused {
				r := c()
				switch {
				case r == nil:
				case o.act == actMove && m.reading():
					moveWords[r.why] = true
					if r.sort != forGood {
						t.Errorf("%s: a move in a room open to read is sorted %v", name, r.sort)
					}
				case want[r.why] == unsorted || r.sort != want[r.why]:
					t.Errorf("%s: %v refuses %q, sorted %v, want %v", name, o.words, r.why, r.sort, want[r.why])
				default:
					seen[r.why] = true
				}
			}
		}
	}
	for _, c := range skCases() {
		m, _ := skShell(t, c.reading, c.row, c.more)
		walk(c.name, m)
	}
	// What no row of skCases meets.
	mine := at(4, 9, 1)
	save := func(kind client.SaveKind, st client.EntryState, posted bool) func(*Shell) {
		return func(m *Shell) {
			e := client.OutboxEntry{Key: 3, Method: proto.MethodMessage, State: st, MayBePosted: posted,
				Save: &client.SaveInfo{Kind: kind, Message: proto.LogID(mine), Text: "x", Room: "ops", From: m.cur.id}}
			feed(m, outboxOf(e))
		}
	}
	caps := func(c ...string) func(*Shell) {
		return func(m *Shell) {
			feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: c}}})
		}
	}
	each := func(f func(it *item)) func(*Shell) {
		return func(m *Shell) {
			p := m.panes[m.cur]
			for k := range p.items {
				f(&p.items[k])
			}
		}
	}
	for name, more := range map[string]func(*Shell){
		"saving":    save(client.SaveEdit, client.Queued, false),
		"deleting":  save(client.SaveDelete, client.Queued, false),
		"moving":    save(client.SaveMove, client.Queued, false),
		"maybe":     save(client.SaveDelete, client.Failed, true),
		"no caps":   caps("history"),
		"no status": func(m *Shell) { m.servers[0].hasStatusKnown = false },
		"ascii":     func(m *Shell) { m.opts.ASCII = true },
		"cut":       each(func(it *item) { it.row.Mine.Cut = true }),
		"behind":    each(func(it *item) { it.row.Mine.Behind = true }),
		"streaming": each(func(it *item) {
			it.m.Body = &proto.Body{Embeds: proto.Some([]json.RawMessage{json.RawMessage(`{"kind":"append"}`)})}
		}),
		"large": each(func(it *item) { it.m.Body = &proto.Body{Text: proto.Some(strings.Repeat("a", notify.MaxCopy+1))} }),
		"one room": func(m *Shell) {
			for _, row := range slices.Clone(m.order) {
				if row.ref != m.cur {
					feed(m, roomsLeave(row.ref.srv, row.ref.id))
				}
			}
		},
		"stranded": func(m *Shell) {
			if m.peek != nil {
				m.peek.room.parent = "elsewhere"
			}
		},
		"signed out": func(m *Shell) { m.servers[0].signedOut = true },
	} {
		for _, reading := range []bool{false, true} {
			for _, row := range []string{"your message", "their message", "with a file"} {
				m, _ := skShell(t, reading, skNamed(t, row), more)
				walk(fmt.Sprintf("%s, %s, reading %v", name, row, reading), m)
			}
		}
	}
	theirs := delOf(1, client.Failed)
	theirs.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
	waits := post(1, "first", client.Queued)
	clock, _ := outShell(Options{}, 100, 30)
	waits.RetryAt = clock.clock().Add(5 * time.Second)
	for name, es := range map[string][]client.OutboxEntry{
		"behind another's delete": {theirs, mineFailed(2)},
		"behind one that waits":   {waits, behind(2)},
	} {
		m, _ := queueShell(es...)
		selectKey(t, m, 2)
		walk(name, m)
	}
	for why := range want {
		if !seen[why] {
			t.Errorf("never met: %q", why)
		}
	}
	if len(moveWords) == 0 {
		t.Error("no move in a room open to read was walked")
	}
	// The first reason for good goes first (B7).
	m, _ := menuOn(t, false, "their message", func(m *Shell) { m.edit = &editDraft{} })
	if slices.Contains(menuWords(m), "Edit") {
		t.Errorf("someone else's message has Edit with an edit open: %q", menuWords(m))
	}
	m, _ = menuOn(t, true, "deleted", skStates[1].set)
	if slices.Contains(menuWords(m), "React…") {
		t.Errorf("a deleted message has React while not connected: %q", menuWords(m))
	}
}
