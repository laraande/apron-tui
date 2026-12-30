package ui

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/sendfile"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// pathShell is a shell on a server that takes files, whose disk holds
// shells, profile, protocols, ssh/ with one file, .hidden, My Pictures/ and
// the files of uploadShell; it lists them with the real lister.
func pathShell(t *testing.T, w, h int) (*Shell, *outbox, *disk) {
	t.Helper()
	m, s, d := uploadShell(t, Options{}, w, h)
	for _, dir := range []string{"etc", "etc/ssh", "etc/My Pictures"} {
		if err := os.Mkdir(filepath.Join(d.dir, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"etc/shells", "etc/profile", "etc/protocols", "etc/ssh/config", "etc/.hidden"} {
		d.write(t, f, 1)
	}
	useLister(m, d)
	return m, s, d
}

func useLister(m *Shell, d *disk) {
	f := m.opts.Files
	f.List = func(folder string) (sendfile.Listing, error) { return sendfile.List(folder, d.env) }
	f.Folder = func(folder string) string { return sendfile.FolderName(folder, d.env) }
	f.Home = true
}

// reads ends every read that runs, with what the disk holds.
func reads(m *Shell) {
	for len(m.pathReads) > 0 {
		for _, f := range slices.Sorted(maps.Keys(m.pathReads)) {
			l, err := m.opts.Files.List(f)
			m.Update(pathReadMsg{f, l, err})
		}
	}
}

// setLine puts s in the input, the cursor where its | is, else at its end.
func setLine(m *Shell, s string) {
	before, after, _ := strings.Cut(s, "|")
	setLineAt(m, before, after)
}

// setLineAt puts before and after in the input, the cursor between them.
func setLineAt(m *Shell, before, after string) {
	m.draft, m.back = []rune(before+after), 0
	m.setPos(utf8.RuneCountInString(before))
	m.comp = completion{}
	m.pathc = nil
}

// got is the input with the cursor marked.
func got(m *Shell) string {
	return string(m.draft[:m.pos()]) + "|" + string(m.draft[m.pos():])
}

// tabAt puts s in the input, presses Tab and ends the reads.
func tabAt(m *Shell, s string) {
	setLine(m, s)
	keys(m, "tab")
	reads(m)
}

// pathRowsShown is the names of the rows of the list, nil while none is drawn.
func pathRowsShown(m *Shell) []string {
	if !m.compShown() {
		return nil
	}
	names, _ := compNames(m)
	return names
}

func chosenRow(m *Shell) string {
	_, c := compNames(m)
	return c
}

var etcRows = []string{"My Pictures/", "profile", "protocols", "shells", "ssh/"}

// C1 (B1): typing a path opens nothing and reads nothing; Tab does, at its
// start, in it and at its end, in the input and on the command line, signed
// out and without a session; not in an edit, a title, the caption or a
// draft with a line break.
func TestPathTabOpens(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	keys(m, typed("/upload etc/")...)
	if m.compShown() || len(m.pathReads) != 0 || m.pathc != nil {
		t.Fatalf("typing opened a list: %v %v", pathRowsShown(m), m.pathReads)
	}
	for _, s := range []string{"/upload |", "/upload   |", "/upload et|c/", "/upload etc/|", "/upload etc/|shells", "/upload 'etc/|"} {
		tabAt(m, s)
		if m.pathc == nil {
			t.Errorf("%q: no list, bar %q, draft %q", s, noteText(m), got(m))
		}
	}
	for _, s := range []string{"/upload|", "/uplo|ad etc/", "/upload etc/shells |", "/upload etc/shells cap|", "/upload etc/\n|", "/topic etc/|", "etc/|", "//upload etc/|"} {
		setLine(m, s)
		keys(m, "tab")
		if m.pathc != nil || len(m.pathReads) != 0 {
			t.Errorf("%q: a list", s)
		}
	}
	for name, set := range map[string]func(m *Shell){
		"edit":       func(m *Shell) { m.edit = &editDraft{} },
		"title":      func(m *Shell) { m.edit = &editDraft{thread: true} },
		"signed out": func(m *Shell) { m.servers[0].signedOut = true },
		"no session": func(m *Shell) { m.servers[0].session, m.send = nil, nil },
		"closed":     func(m *Shell) { m.servers[0].state = client.Closed },
	} {
		m, _, _ := pathShell(t, 100, 30)
		set(m)
		tabAt(m, "/upload etc/|")
		if want := name != "edit" && name != "title"; (m.pathc != nil) != want {
			t.Errorf("%s: list %v, want %v", name, m.pathc != nil, want)
		}
	}
	// On the command line.
	m, _, _ = pathShell(t, 100, 30)
	m.openSlash()
	keys(m, typed("upload etc/")...)
	keys(m, "tab")
	reads(m)
	if m.slash == nil || !slices.Equal(pathRowsShown(m), etcRows) {
		t.Errorf("command line: %q", pathRowsShown(m))
	}
}

// C2 (B1, N116): nothing of a completed path reaches the server.
func TestN116_CompletedPathStaysLocal(t *testing.T) {
	m, s, _ := pathShell(t, 100, 30)
	handed := hookTyping(m)
	tabAt(m, "/upload etc/shel|") // one name, filled in
	if got(m) != "/upload etc/shells |" {
		t.Fatalf("filled in: %q", got(m))
	}
	keys(m, typed("x")...)
	tabAt(m, "/upload etc/p|") // a file chosen
	keys(m, "enter")
	if got(m) != "/upload etc/profile |" {
		t.Fatalf("chosen: %q", got(m))
	}
	tabAt(m, "/upload etc/|") // a folder chosen
	keys(m, "enter", "esc")
	if typing := handed(); len(s.cmds) != 0 || len(s.posts) != 0 || len(typing) != 0 {
		t.Errorf("sent %q %q, typing %q", s.cmdTexts(), s.texts(), typing)
	}
}

// C3 (B2): the folder and the text.
func TestPathWord(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	for _, tc := range []struct {
		line, folder, text, from string
		q                        rune
	}{
		{"/upload |", "", "", "/upload |", 0},
		{"/upload ab|", "", "ab", "/upload |", 0},
		{"/upload a/b/c|d", "a/b/", "c", "/upload a/b/|", 0},
		{"/upload /x|", "/", "x", "/upload /|", 0},
		{"/upload ~/x|", "~/", "x", "/upload ~/|", 0},
		{"/upload a/..|", "a/", "..", "/upload a/|", 0},
		{`/upload My\ Pic|`, "", "My Pic", "/upload |", 0},
		{`/upload My\ Pic/sh\ |`, "My Pic/", "sh ", `/upload My\ Pic/|`, 0},
		{`/upload a\|`, "", "a", "/upload |", 0},
		{`/upload "a\|`, "", "a", `/upload "|`, '"'},
		{`/upload "a\\|`, "", `a\`, `/upload "|`, '"'},
		{`/upload 'a\|`, "", `a\`, "/upload '|", '\''},
		{"/upload 'My P/sh|", "My P/", "sh", "/upload 'My P/|", '\''},
		{`/upload "My P"/sh|`, "My P/", "sh", `/upload "My P"/|`, 0},
		{`/upload dir/'na|`, "dir/", "na", `/upload dir/'|`, '\''},
		{"/upload a|b/c", "", "a", "/upload |", 0},
	} {
		setLine(m, tc.line)
		w, ok := m.pathWord()
		before, _, _ := strings.Cut(tc.from, "|")
		if !ok || w.folder != tc.folder || w.text != tc.text || w.q != tc.q || w.from != utf8.RuneCountInString(before) {
			t.Errorf("%q: %v %+v", tc.line, ok, w)
		}
	}
	// `~` alone and `..` become folders at a Tab.
	for _, tc := range [][2]string{
		{"/upload ~|", "/upload ~/|"},
		{"/upload '~|", "/upload '~/|"},
		{"/upload ..|", "/upload ../|"},
		{"/upload etc/..|", "/upload etc/../|"},
		{"/upload ~|/x", "/upload ~/|x"},
		{"/upload etc/~|", "/upload etc/~|"},
		// A `\` before the cursor goes: in double quotes `\/` is two characters.
		{`/upload "..\|`, `/upload "../|`},
		{`/upload "..\|/x`, `/upload "../|x`},
		{`/upload ..\|`, "/upload ../|"},
		{`/upload ~\|`, "/upload ~/|"},
	} {
		tabAt(m, tc[0])
		if got(m) != tc[1] {
			t.Errorf("%q: %q, want %q", tc[0], got(m), tc[1])
		}
	}
	// Without a known home `~` is a name.
	m.opts.Files.Home = false
	tabAt(m, "/upload ~|")
	if got(m) != "/upload ~|" || !strings.Contains(noteText(m), `nothing in ~ starts with "~"`) {
		t.Errorf("%q, bar %q", got(m), noteText(m))
	}
	// Typed, or left by a Backspace, in an open list they are text.
	m.opts.Files.Home = true
	tabAt(m, "/upload |")
	keys(m, "~")
	if got(m) != "/upload ~|" {
		t.Errorf("typed: %q", got(m))
	}
	keys(m, typed("..")...)
	keys(m, "backspace", "backspace")
	if got(m) != "/upload ~|" {
		t.Errorf("after Backspace: %q", got(m))
	}
	for _, steps := range [][]string{{".", "."}, {".", ".", "a", "backspace"}} {
		for _, folder := range []string{"", "etc/"} {
			tabAt(m, "/upload "+folder+"|")
			keys(m, steps...)
			w := mustWord(t, m)
			if got(m) != "/upload "+folder+"..|" || m.pathc == nil || m.pathc.folder != folder || w.text != ".." || len(m.pathReads) != 0 {
				t.Errorf("%q %q: %q, list %v, word %+v", folder, steps, got(m), m.pathc != nil, w)
			}
		}
	}
}

// C4 (B3): one name is filled in, a folder then listed also with one name in
// it; not after a change or under a question; a marked one is listed.
func TestPathFill(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	tabAt(m, "/upload etc/shel|")
	if got(m) != "/upload etc/shells |" || m.pathc != nil {
		t.Fatalf("file: %q", got(m))
	}
	tabAt(m, "/upload etc/ss|")
	if got(m) != "/upload etc/ssh/|" || !slices.Equal(pathRowsShown(m), []string{"config"}) {
		t.Fatalf("folder: %q %q", got(m), pathRowsShown(m))
	}
	// The `/` is there already: only the cursor moves, and the folder is
	// listed all the same.
	tabAt(m, "/upload etc/ss|/")
	if got(m) != "/upload etc/ssh/|" || !slices.Equal(pathRowsShown(m), []string{"config"}) {
		t.Errorf("folder before a slash: %q %q", got(m), pathRowsShown(m))
	}
	tabAt(m, "/upload etc/ssh|/")
	if got(m) != "/upload etc/ssh/|" || !slices.Equal(pathRowsShown(m), []string{"config"}) {
		t.Errorf("folder in full before a slash: %q %q", got(m), pathRowsShown(m))
	}
	for name, change := range map[string]func(m *Shell){
		"typed":    func(m *Shell) { keys(m, "l") },
		"cursor":   func(m *Shell) { m.setPos(m.pos() - 1) },
		"question": func(m *Shell) { m.ask(&confirmState{question: "q? y/N", short: "q?", anyNo: true}) },
		"history":  func(m *Shell) { m.remember("x"); keys(m, "ctrl+r") },
		"ctrl+x":   func(m *Shell) { m.opts.Prefs = nil; m.editorWait = m.clock() },
	} {
		m, _, _ := pathShell(t, 100, 30)
		setLine(m, "/upload etc/she|")
		keys(m, "tab")
		change(m)
		before := got(m)
		reads(m)
		if got(m) != before {
			t.Errorf("%s: %q filled in", name, got(m))
		}
		if name == "question" || name == "ctrl+x" || name == "history" {
			if m.pathc == nil || len(m.pathc.rows) != 1 {
				t.Errorf("%s: not listed", name)
			}
		}
	}
	// Another room.
	m, _, _ = pathShell(t, 100, 30)
	setLine(m, "/upload etc/she|")
	keys(m, "tab")
	m.goTo(roomRef{0, "random"})
	m.Update(tea.BackgroundColorMsg{})
	reads(m)
	if m.pathc != nil || strings.Contains(string(m.draft), "shells") {
		t.Errorf("room: %q", got(m))
	}
	// A Tab while it is read takes the line as it is then.
	m, _, _ = pathShell(t, 100, 30)
	setLine(m, "/upload etc/sh|")
	keys(m, "tab", "e", "tab")
	if len(m.pathReads) != 1 {
		t.Fatalf("reads %v", m.pathReads)
	}
	reads(m)
	if got(m) != "/upload etc/shells |" {
		t.Errorf("newest Tab: %q", got(m))
	}
	// A marked name is listed.
	m, _, d := pathShell(t, 100, 30)
	d.write(t, "bad\u202ename", 1)
	tabAt(m, "/upload bad|")
	if got(m) != "/upload bad|" || !m.compShown() || len(pathRowsShown(m)) != 1 {
		t.Errorf("marked: %q %q", got(m), pathRowsShown(m))
	}
}

// C4 (B3, B13): the one match of a folder with names left unread is listed,
// not filled in: another may match. Enter chooses it as any row.
func TestPathFillNotPartlyRead(t *testing.T) {
	for _, tc := range []struct {
		dir       bool
		row, line string
	}{{false, "shells", "/upload shells |"}, {true, "shells/", "/upload shells/|"}} {
		for _, more := range []bool{true, false} {
			m, _, _ := pathShell(t, 100, 30)
			m.opts.Files.List = func(folder string) (sendfile.Listing, error) {
				if folder != "" {
					return sendfile.Listing{Entries: []sendfile.Entry{{Name: "in"}}}, nil
				}
				return sendfile.Listing{Entries: []sendfile.Entry{{Name: "other"}, {Name: "shells", Dir: tc.dir}}, More: more}, nil
			}
			tabAt(m, "/upload sh|")
			if more {
				if got(m) != "/upload sh|" || !slices.Equal(pathRowsShown(m), []string{tc.row}) || m.notice != nil {
					t.Errorf("%s: %q, rows %q, bar %q", tc.row, got(m), pathRowsShown(m), noteText(m))
				}
				keys(m, "enter")
			}
			if got(m) != tc.line {
				t.Errorf("%s, more %v: %q, want %q", tc.row, more, got(m), tc.line)
			}
		}
	}
}

// C5 (B4): the keys of the list, and what closes it, drawn or not; Tab after
// that reads anew.
func TestPathListKeys(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	tabAt(m, "/upload etc/|")
	if !slices.Equal(pathRowsShown(m), etcRows) || chosenRow(m) != "My Pictures/" {
		t.Fatalf("%q %q", pathRowsShown(m), chosenRow(m))
	}
	for _, step := range [][2]string{
		{"tab", "profile"}, {"down", "protocols"}, {"ctrl+n", "shells"}, {"up", "protocols"},
		{"ctrl+p", "profile"}, {"shift+tab", "My Pictures/"}, {"up", "ssh/"}, {"down", "My Pictures/"},
	} {
		m.Update(keyOf(step[0]))
		if chosenRow(m) != step[1] {
			t.Errorf("%s: %q, want %q", step[0], chosenRow(m), step[1])
		}
	}
	keys(m, "esc")
	if m.pathc != nil || got(m) != "/upload etc/|" {
		t.Errorf("esc: %q", got(m))
	}
	closers := map[string]func(m *Shell){
		"left":     func(m *Shell) { keys(m, "left") },
		"ctrl+a":   func(m *Shell) { keys(m, "ctrl+a") },
		"paste":    func(m *Shell) { m.Update(tea.PasteMsg{Content: "p"}) },
		"undo":     func(m *Shell) { keys(m, "p", "ctrl+z") },
		"help":     func(m *Shell) { openOver(t, m, modeHelp, tea.KeyPressMsg{Code: tea.KeyF1}) },
		"switcher": func(m *Shell) { openOver(t, m, modeSwitch, key("ctrl+k")) },
		"ctrl+o":   func(m *Shell) { openOver(t, m, modeSwitch, key("ctrl+o")) },
		"recall": func(m *Shell) {
			m.remember("/upload etc/")
			keys(m, "ctrl+r", "enter")
		},
		"room": func(m *Shell) {
			m.goTo(roomRef{0, "random"})
			m.Update(tea.BackgroundColorMsg{})
			m.goTo(roomRef{0, "general"})
		},
		"space":    func(m *Shell) { m.Update(key("space")) },
		"tap":      func(m *Shell) { m.tapInput(m.pos()) },
		"path out": func(m *Shell) { keys(m, "ctrl+u") },
		"editor": func(m *Shell) {
			edShell(t, m)
			keys(m, "ctrl+x", "ctrl+e")
		},
	}
	for name, closeIt := range closers {
		// Drawn, and with no name that fits.
		for _, typedMore := range []string{"", "zz"} {
			m, _, _ := pathShell(t, 100, 30)
			tabAt(m, "/upload etc/|")
			keys(m, typed(typedMore)...)
			if m.pathc == nil {
				t.Fatalf("%s %q: closed early", name, typedMore)
			}
			closeIt(m)
			m.Update(tea.BackgroundColorMsg{})
			if m.pathc != nil {
				t.Errorf("%s %q: still open, %q", name, typedMore, got(m))
			}
			if tabAt(m, "/upload etc/|"); !slices.Equal(pathRowsShown(m), etcRows) {
				t.Errorf("%s %q: Tab after: %q", name, typedMore, pathRowsShown(m))
			}
		}
	}
	// A text back from an edit or a title has no list, also one closed by
	// Esc before.
	for i := range 4 {
		escFirst, thread := i&1 != 0, i&2 != 0
		m, _, _ := pathShell(t, 100, 30)
		tabAt(m, "/upload etc/|")
		if escFirst {
			keys(m, "esc")
		}
		m.edit = &editDraft{thread: thread, aside: draftState{m.draftText, nil, nil}}
		m.replaceText([]rune("title"))
		m.Update(tea.BackgroundColorMsg{})
		m.endEdit()
		m.Update(tea.BackgroundColorMsg{})
		if m.pathc != nil || m.compShown() {
			t.Errorf("back (esc %v, thread %v): %q", escFirst, thread, pathRowsShown(m))
		}
	}
	// So has one back from another room, until a Tab.
	for _, escFirst := range []bool{false, true} {
		m, _, _ := pathShell(t, 100, 30)
		tabAt(m, "/upload etc/|")
		if escFirst {
			keys(m, "esc")
		}
		goRoom(m, roomRef{0, "random"})
		if len(m.draft) != 0 {
			t.Fatalf("the text went along: %q", got(m))
		}
		goRoom(m, roomRef{0, "general"})
		if got(m) != "/upload etc/|" || m.pathc != nil || m.compShown() || len(m.pathReads) != 0 {
			t.Errorf("room (esc %v): %q %q", escFirst, got(m), pathRowsShown(m))
		}
		keys(m, "tab")
		reads(m)
		if !slices.Equal(pathRowsShown(m), etcRows) {
			t.Errorf("room (esc %v): Tab after: %q", escFirst, pathRowsShown(m))
		}
	}
}

// openOver opens the mode md over the input with key k, and closes it.
func openOver(t *testing.T, m *Shell, md mode, k tea.KeyPressMsg) {
	t.Helper()
	m.Update(k)
	if m.top() != md {
		t.Fatalf("%s: top %v", k, m.top())
	}
	if m.pathc != nil {
		t.Errorf("%s: the list is open under it", k)
	}
	keys(m, "esc")
	if m.top() != modeInput {
		t.Fatalf("%s, Esc: top %v", k, m.top())
	}
}

func keyOf(name string) tea.KeyPressMsg {
	switch name {
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	}
	return key(name)
}

// C6 (B4): Enter on a file typed in full runs the line, on a folder it lists
// it; with a.png and A.png the ▶ is on the one typed; else it chooses. A
// line that runs closes the list, also when refused.
func TestPathEnter(t *testing.T) {
	for _, tc := range []struct {
		line, typed, want string
		runs              bool
	}{
		{"/upload etc/ssh/|", "a.png", "/upload etc/ssh/a.png|", true},
		{"/upload etc/ssh/| cap", "a.png", "/upload etc/ssh/a.png| cap", true},
		{"/upload etc/ssh/|", "a.p", "/upload etc/ssh/a.png |", false},
		{"/upload 'etc/ssh/|", "a.png", "/upload 'etc/ssh/a.png' |", false},
		{"/upload etc/ssh/|x", "a.png", "/upload etc/ssh/a.png |x", false},
		{"/upload etc/|", "ssh", "/upload etc/ssh/|", false},
	} {
		m, _, d := pathShell(t, 100, 30)
		d.write(t, "etc/ssh/a.png", 1)
		d.write(t, "etc/ssh/a.png2", 1)
		tabAt(m, tc.line)
		keys(m, typed(tc.typed)...)
		cmd := keys(m, "enter")
		if tc.runs {
			lookDone(t, m, cmd)
			if m.pathc != nil || len(d.asked) != 1 {
				t.Errorf("%q: not run, %q", tc.line, got(m))
			}
		} else if len(d.asked) != 0 {
			t.Errorf("%q: ran", tc.line)
		}
		if got(m) != tc.want {
			t.Errorf("%q %q: %q, want %q", tc.line, tc.typed, got(m), tc.want)
		}
		if tc.typed == "ssh" {
			reads(m)
			if rows := pathRowsShown(m); !slices.Equal(rows, []string{"a.png", "a.png2", "config"}) {
				t.Errorf("the chosen folder lists %q", rows)
			}
		}
	}
	// A folder chosen before a `/` that is there already is listed too.
	m, _, d := pathShell(t, 100, 30)
	d.write(t, "etc/sshx", 1)
	tabAt(m, "/upload etc/ssh|/con")
	keys(m, "enter")
	reads(m)
	if got(m) != "/upload etc/ssh/|con" || !slices.Equal(pathRowsShown(m), []string{"config"}) {
		t.Errorf("before a slash: %q %q", got(m), pathRowsShown(m))
	}
	// The ▶ is on the name as typed; moved, Enter chooses the row.
	twins := func(string) (sendfile.Listing, error) {
		return sendfile.Listing{Entries: []sendfile.Entry{{Name: "A.png"}, {Name: "a.png"}, {Name: "a.png2"}}}, nil
	}
	for _, name := range []string{"a.png", "A.png"} {
		m, _, _ := pathShell(t, 100, 30)
		m.opts.Files.List = twins
		tabAt(m, "/upload |")
		keys(m, typed(name)...)
		if chosenRow(m) != name {
			t.Errorf("%q: ▶ on %q of %q", name, chosenRow(m), pathRowsShown(m))
		}
		keys(m, "down")
		other := chosenRow(m)
		keys(m, "enter")
		if other == name || string(m.draft) != "/upload "+other+" " {
			t.Errorf("%q moved: %q, row %q", name, got(m), other)
		}
	}
	// A refused line closes the list, in a draft and on the command line.
	m, _, _ = pathShell(t, 100, 30)
	m.servers[0].takesFiles = false
	setLine(m, "/upload etc/shells|")
	keys(m, "tab", "enter")
	if m.pathc != nil || noteText(m) != "this server doesn't take files" {
		t.Errorf("refused: list %v, bar %q", m.pathc != nil, noteText(m))
	}
	m, _, _ = pathShell(t, 100, 30)
	m.servers[0].takesFiles = false
	m.openSlash()
	keys(m, typed("upload etc/shell")...)
	keys(m, "tab")
	keys(m, "s", "enter")
	if m.pathc != nil || noteText(m) != "this server doesn't take files" || m.slash == nil {
		t.Errorf("command line: list %v, bar %q", m.pathc != nil, noteText(m))
	}
}

func mustWord(t *testing.T, m *Shell) pathWord {
	t.Helper()
	w, ok := m.pathWord()
	if !ok {
		t.Fatalf("no path in %q", got(m))
	}
	return w
}

// C7 (B5): a chosen file has one space after it, before a caption too, one
// undo takes it back, and at the input's limit nothing is inserted.
func TestPathChooseFile(t *testing.T) {
	m, s, d := pathShell(t, 100, 30)
	for _, tc := range [][2]string{
		{"/upload etc/pr|", "/upload etc/profile |"},
		{"/upload etc/pr| the caption", "/upload etc/profile |the caption"},
		{"/upload etc/pr|\tthe caption", "/upload etc/profile\t|the caption"},
	} {
		tabAt(m, tc[0])
		keys(m, "enter")
		if got(m) != tc[1] || m.pathc != nil {
			t.Errorf("%q: %q", tc[0], got(m))
		}
		keys(m, "ctrl+z")
		if got(m) != tc[0] {
			t.Errorf("%q: after undo %q", tc[0], got(m))
		}
	}
	if len(s.posts) != 0 || len(s.cmds) != 0 || len(d.asked) != 0 {
		t.Errorf("sent or opened: %q", d.asked)
	}
	long := "/upload etc/pr| " + strings.Repeat("x", maxDraft-len("/upload etc/pr "))
	tabAt(m, long)
	before := len(m.draft)
	keys(m, "enter")
	if len(m.draft) != before || noteText(m) != "! the input is full; not inserted" || !m.compShown() {
		t.Errorf("len %d, bar %q", len(m.draft)-before, noteText(m))
	}
	// The `/` that a Tab puts after `~` or `..` too.
	for _, word := range []string{"~", ".."} {
		start := "/upload " + word
		m.notice = nil
		tabAt(m, start+"| "+strings.Repeat("x", maxDraft-len(start)-1))
		if len(m.draft) != maxDraft || m.pos() != len(start) || m.pathc != nil || noteText(m) != "! the input is full; not inserted" {
			t.Errorf("%s: len %d, at %d, list %v, bar %q", word, len(m.draft), m.pos(), m.pathc != nil, noteText(m))
		}
	}
}

// B2, B5: a `\` before the cursor gives its place to the `/`, so a full
// input takes `../` for `..\`.
func TestPathDotsFullEscaped(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	const start = `/upload ..\`
	tail := " " + strings.Repeat("x", maxDraft-len(start)-1)
	tabAt(m, start+"|"+tail)
	if got(m) != "/upload ../|"+tail || len(m.draft) != maxDraft || m.pathc == nil {
		t.Errorf("len %d, at %d, %q, list %v, bar %q", len(m.draft), m.pos(), string(m.draft[:12]), m.pathc != nil, noteText(m))
	}
}

// B2, B5: a Tab on `~` or `..` typed while a folder is still being read says
// that the input is full, and its command, which ends the words, runs.
func TestPathFullWhileReading(t *testing.T) {
	for _, word := range []string{"~", ".."} {
		m, _, _ := pathShell(t, 100, 30)
		hung(t, m)
		setLine(m, "/upload | "+strings.Repeat("x", maxDraft-len("/upload  ")-len(word)))
		keys(m, "tab")
		keys(m, typed(word)...)
		if m.pathc == nil || m.pathc.loaded || len(m.draft) != maxDraft || m.notice != nil {
			t.Fatalf("%s: list %v, len %d, bar %q", word, m.pathc != nil, len(m.draft), noteText(m))
		}
		cmd := keys(m, "tab")
		if cmd == nil || noteText(m) != "! the input is full; not inserted" || len(m.draft) != maxDraft {
			t.Errorf("%s: command %v, len %d, bar %q", word, cmd != nil, len(m.draft), noteText(m))
		}
	}
}

// B2, B5: where the `/` is there already a Tab on `..` only moves the
// cursor: that is no step of undo.
func TestPathDotsBeforeSlashNoUndo(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	setLine(m, "/upload |/x")
	keys(m, typed("..")...)
	steps := len(m.past.steps)
	keys(m, "tab")
	reads(m)
	if got(m) != "/upload ../|x" || len(m.past.steps) != steps {
		t.Errorf("%q, %d steps of undo, want %d", got(m), len(m.past.steps), steps)
	}
	keys(m, "ctrl+z")
	if got(m) != "/upload |/x" {
		t.Errorf("after undo: %q", got(m))
	}
}

// C8 (B6): the list narrows, comes back after a Backspace, follows a typed
// `/` and a deleted one, and closes at a space outside quotes.
func TestPathNarrows(t *testing.T) {
	m, _, d := pathShell(t, 100, 30)
	tabAt(m, "/upload etc/|")
	keys(m, "p")
	if !slices.Equal(pathRowsShown(m), []string{"profile", "protocols"}) {
		t.Errorf("p: %q", pathRowsShown(m))
	}
	keys(m, "z")
	if pathRowsShown(m) != nil || m.pathc == nil || noteText(m) != "" {
		t.Errorf("pz: %q, bar %q", pathRowsShown(m), noteText(m))
	}
	keys(m, "backspace", "backspace")
	if !slices.Equal(pathRowsShown(m), etcRows) {
		t.Errorf("back: %q", pathRowsShown(m))
	}
	keys(m, typed("ssh/")...)
	reads(m)
	if !slices.Equal(pathRowsShown(m), []string{"config"}) || got(m) != "/upload etc/ssh/|" {
		t.Errorf("slash: %q %q", got(m), pathRowsShown(m))
	}
	keys(m, "backspace")
	reads(m)
	if !slices.Equal(pathRowsShown(m), []string{"ssh/"}) {
		t.Errorf("deleted slash: %q %q", got(m), pathRowsShown(m))
	}
	keys(m, "ctrl+w")
	if got(m) != "/upload |" || m.pathc == nil {
		t.Errorf("ctrl+w: %q %v", got(m), m.pathc != nil)
	}
	tabAt(m, "/upload etc/|")
	m.Update(key("space"))
	if m.pathc != nil {
		t.Errorf("space: open")
	}
	d.write(t, "etc/My Pictures/x.png", 1)
	tabAt(m, "/upload 'etc/My|")
	if got(m) != "/upload 'etc/My Pictures/|" {
		t.Fatalf("%q", got(m))
	}
	m.Update(key("space"))
	if m.pathc == nil {
		t.Errorf("a space in quotes closed it")
	}
}

// C9 (B7): the dot names only after a dot, and case ignored.
func TestPathMatches(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	tabAt(m, "/upload etc/.|")
	if got(m) != "/upload etc/.hidden |" {
		t.Errorf("dot: %q", got(m))
	}
	tabAt(m, "/upload etc/PR|")
	if !slices.Equal(pathRowsShown(m), []string{"profile", "protocols"}) {
		t.Errorf("case: %q", pathRowsShown(m))
	}
	tabAt(m, "/upload etc/my|")
	if got(m) != `/upload etc/My\ Pictures/|` {
		t.Errorf("name's case: %q", got(m))
	}
}

// B7: an accented letter matches however the disk and the text write it, as
// one character or as a letter and its accent, and the name goes in as the
// disk has it.
func TestPathAccents(t *testing.T) {
	const one, two = "R\u00e9sum\u00e9.pdf", "Re\u0301sume\u0301.pdf"
	for _, name := range []string{one, two} {
		for _, text := range []string{"R\u00e9s", "Re\u0301s", "r\u00c9S", "Re\u0301", one, two} {
			m, _, _ := pathShell(t, 100, 30)
			m.opts.Files.List = func(string) (sendfile.Listing, error) {
				return sendfile.Listing{Entries: []sendfile.Entry{{Name: "other"}, {Name: name}}}, nil
			}
			tabAt(m, "/upload "+text+"|")
			if got(m) != "/upload "+name+" |" {
				t.Errorf("%+q for %+q: %+q", text, name, got(m))
			}
		}
	}
	// The ▶ starts on the name typed in full, the same bytes first; Enter
	// runs the line only on those, else it puts the disk's name in.
	for _, tc := range []struct {
		names      []string
		typed, row string
		runs       bool
	}{
		{[]string{"R\u00c9sum\u00e9.pdf", two}, one, two, false},
		{[]string{two, one}, one, one, true},
		{[]string{one, two}, two, two, true},
	} {
		m, _, d := pathShell(t, 100, 30)
		m.opts.Files.List = func(string) (sendfile.Listing, error) {
			var l sendfile.Listing
			for _, n := range tc.names {
				l.Entries = append(l.Entries, sendfile.Entry{Name: n})
			}
			return l, nil
		}
		tabAt(m, "/upload "+tc.typed+"|")
		if chosenRow(m) != tc.row {
			t.Errorf("%+q of %+q: ▶ on %+q", tc.typed, tc.names, chosenRow(m))
		}
		cmd := keys(m, "enter")
		if tc.runs {
			lookDone(t, m, cmd)
		} else if got(m) != "/upload "+tc.row+" |" {
			t.Errorf("%+q: chosen %+q", tc.typed, got(m))
		}
		if (len(d.asked) != 0) != tc.runs {
			t.Errorf("%+q of %+q: opened %+q", tc.typed, tc.names, d.asked)
		}
	}
}

// A name that Tab fills in is the user's edit of the draft, as a typed
// letter is: the view does not move by itself after it. A read that changes
// nothing is none.
func TestPathFillEndsFollow(t *testing.T) {
	for _, tc := range []struct {
		line string
		ends bool
	}{{"/upload etc/shel|", true}, {"/upload etc/p|", false}, {"/upload etc/zz|", false}} {
		m, _ := joinQueuedShell(t)
		_, _, d := pathShell(t, 100, 30)
		m.opts.Files = d.files()
		useLister(m, d)
		setLine(m, tc.line)
		keys(m, "tab")
		m.following, m.moved = true, false
		jf := m.jf
		if jf == nil {
			t.Fatal("no /join followed")
		}
		reads(m)
		if m.following == tc.ends || m.moved != tc.ends || (m.jf != jf) != tc.ends {
			t.Errorf("%q: %q, following %v, moved %v, /join followed %v", tc.line, got(m), m.following, m.moved, m.jf == jf)
		}
	}
}

// C12 (B8): long names cut in the middle with the end shown, the edge with
// the folder, a long one cut at its start.
func TestPathBox(t *testing.T) {
	long := "Screenshot 2026-12-30 at 2.15.03\u202fPM.png"
	for _, tc := range []struct {
		name     string
		w        int
		ascii    bool
		folder   string
		contains []string
	}{
		{"wide", 100, false, "desk", []string{long, "─ desk ─"}},
		{"narrow", 40, false, "desk", []string{"…", "15.03\u202fPM.png", " desk "}},
		{"ascii", 40, true, "desk", []string{"...", "15.03\u202fPM.png", " desk "}},
		{"long folder", 40, false, "desk/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/theend", []string{"…", "/theend "}},
		{"wide characters", 40, false, "写真写真写真写真写真写真写真写真写真写真", []string{"…", "写真 "}},
	} {
		m, _, d := pathShell(t, tc.w, 20)
		m.opts.ASCII = tc.ascii
		if err := os.MkdirAll(filepath.Join(d.dir, tc.folder), 0o700); err != nil {
			t.Fatal(err)
		}
		d.write(t, tc.folder+"/"+long, 1)
		d.write(t, tc.folder+"/写真写真写真写真写真写真写真写真写真写真写真写真写真写真写真写真写真写真.jpg", 1)
		tabAt(m, "/upload "+tc.folder+"/|")
		out := ansi.Strip(screen(m))
		for _, c := range tc.contains {
			if tc.ascii {
				c = strings.ReplaceAll(c, "…", "...")
			}
			if !strings.Contains(out, c) {
				t.Errorf("%s: %q not drawn:\n%s", tc.name, c, out)
			}
		}
		for _, l := range strings.Split(out, "\n") {
			if sanitize.StringWidth(l) > tc.w {
				t.Errorf("%s: line wider than %d: %q", tc.name, tc.w, l)
			}
		}
		if tc.name == "wide" || tc.name == "narrow" {
			t.Run(tc.name, func(t *testing.T) { golden.RequireEqual(t, []byte(screen(m))) })
		}
	}
	for _, s := range []string{"a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "写真写真写真写真写真写真", "👨‍👩‍👧‍👦👨‍👩‍👧‍👦👨‍👩‍👧‍👦.png"} {
		for cells := 1; cells < 30; cells++ {
			if w := cutNameMiddle(sanitize.Line(s), cells, "…").Width(); w > cells {
				t.Errorf("cutNameMiddle(%q, %d) is %d wide", s, cells, w)
			}
			if w := cutStart(s, cells, "…").Width(); w > cells {
				t.Errorf("cutStart(%q, %d) is %d wide", s, cells, w)
			}
		}
	}
}

// C13 (B9): a name the input can't hold is marked and inserts nothing; one
// with U+202F and an emoji of several parts go in exactly.
func TestPathMarkedNames(t *testing.T) {
	for _, name := range []string{"a\x01b", "a\x7fb", "a\u0085b", "a\u202eb", "a\u200eb", "a\u061cb", "a\nb", "a\u2028b", "a\tb", "a\xffb", "\u200b", "\u00a0", " "} {
		if !pathBad(name) {
			t.Errorf("%q: not marked", name)
		}
	}
	good := []string{"a\u202fPM.png", "👨‍👩‍👧.png", "a b'\"\\c"}
	for _, name := range good {
		if pathBad(name) {
			t.Errorf("%q: marked", name)
		}
		m, _, d := pathShell(t, 100, 30)
		d.write(t, "etc/ssh/"+name, 1)
		if err := os.Remove(filepath.Join(d.dir, "etc/ssh/config")); err != nil {
			t.Fatal(err)
		}
		tabAt(m, "/upload etc/ssh/|")
		path, _, _, why := parseUpload(m.draft)
		if why != "" || path != "etc/ssh/"+name {
			t.Errorf("%q: %q %q", name, path, why)
		}
	}
	m, _, d := pathShell(t, 100, 30)
	d.write(t, "etc/ssh/a\tb", 1)
	d.write(t, "etc/ssh/a\u202eb", 1)
	tabAt(m, "/upload etc/ssh/a|")
	if !strings.Contains(ansi.Strip(screen(m)), "[≈] a") {
		t.Errorf("no mark:\n%s", ansi.Strip(screen(m)))
	}
	keys(m, "enter")
	if got(m) != "/upload etc/ssh/a|" || noteText(m) != "! this name holds characters that cannot be typed safely; not inserted" || !m.compShown() {
		t.Errorf("%q, bar %q", got(m), noteText(m))
	}
	m.opts.ASCII = true
	tabAt(m, "/upload etc/ssh/a|")
	if !strings.Contains(ansi.Strip(screen(m)), "[~=] a") {
		t.Errorf("no ASCII mark")
	}
}

// chosenReadsBack chooses name, a file or a folder, at the cursor of
// "/upload "+before and checks what parseUpload reads.
func chosenReadsBack(t *testing.T, folder, open, name, caption string, dir bool) {
	t.Helper()
	q := map[string]rune{"": 0, "'": '\'', `"`: '"'}[open]
	src := open + writeName(folder, q, true, false)
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	m.opts.Files.Home, m.opts.Files.Folder = true, func(s string) string { return s }
	after := ""
	if caption != "" {
		after = open + " " + caption
	}
	setLineAt(m, "/upload "+src, after) // a name may hold a |
	w := mustWord(t, m)
	if w.folder != folder || w.text != "" {
		t.Fatalf("%q: word %+v", got(m), w)
	}
	entry := name
	if dir {
		entry += "/"
	}
	m.openPath(w, nil)
	s := compSet{rows: []compRow{{name: entry}}, meta: []compMeta{{id: name}}}
	if !m.pathChoose(w, sendfile.Listing{}, s, 0) {
		t.Fatal("full")
	}
	read := string(m.draft)
	if dir && open != "" && caption == "" {
		read += open // the quote stays open after a folder
	}
	path, capt, _, why := parseUpload([]rune(read))
	want := folder + name
	if dir {
		want += "/"
	}
	// `~` as a name at the start is written ./~
	if folder == "" && name == "~" {
		want = "./" + want
	}
	if why != "" || path != want {
		t.Errorf("folder %q, open %q, name %q: %q reads as %q %q, want %q", folder, open, name, read, path, why, want)
	}
	if !dir && capt != strings.TrimSpace(caption) {
		t.Errorf("%q: caption %q, want %q", read, capt, caption)
	}
}

// C14, C15 (B10): the line after a choice reads back as the folder and the
// name, with the caption unchanged.
func FuzzPathChoose(f *testing.F) {
	for _, s := range []string{"a.png", "My Pictures", `a'b"c\d`, " lead", "trail ", `\`, "'", `"`, "~", "a\u00a0b", "\u202f", "-x", "..."} {
		f.Add("", s, "cap", uint8(0), false)
		f.Add("d ir/", s, "", uint8(1), true)
		f.Add("~/", s, "the 'caption'", uint8(2), false)
	}
	f.Add("|/", "a|b", "c|d", uint8(2), true)
	f.Fuzz(func(t *testing.T, folder, name, caption string, quote uint8, dir bool) {
		caption = strings.TrimSpace(caption)
		if folder != "" {
			folder = strings.TrimSuffix(folder, "/") + "/"
		}
		bad := func(s string) bool {
			return !utf8.ValidString(s) || cleanTyped(s) != s || strings.ContainsAny(s, pathBreaks+"\t")
		}
		if name == "" || strings.ContainsRune(name, '/') || bad(name) || bad(folder) || bad(caption) || len(folder)+len(name)+len(caption) > 1000 {
			return
		}
		chosenReadsBack(t, folder, []string{"", "'", `"`}[quote%3], name, caption, dir)
	})
}

// C3, C14, C15 (B2, B10): in any /upload line, the cursor anywhere in its
// path, a choice changes only the name around the cursor, and a path that is
// complete then reads back as the folder and the name.
func FuzzPathWordChoose(f *testing.F) {
	for _, s := range []string{
		"etc/pro|", "etc/pro|file cap", "a/b|c/d e", `My\ Pic|`, `a\|`, `a\|b c`, `"a\|`, `"a\|"b`, `'a\|' x`,
		"'My P/sh|", "'My P/sh|' cap", `"d/n|" the "cap"`, `dir/'na|`, `dir/'na|'`, `dir/n'a|`, `dir/n'a'|b`, `dir/n"a|"/x`,
		`d'i/r'n|a`, `''|`, `a/''b|`, `'it'\''s|'`, "~|", "..|/x", "|", " \u00a0|x", "a|\tcap", `a\/b|`,
	} {
		before, after, _ := strings.Cut(s, "|")
		line, at := "/upload "+before+after, uint16(utf8.RuneCountInString("/upload "+before))
		f.Add(line, at, "profile", false)
		f.Add(line, at, `a 'b"\ c`, true)
		f.Add(line, at, "~", false)
	}
	f.Add("/uplo etc", uint16(3), "a", false)
	f.Fuzz(func(t *testing.T, line string, at uint16, name string, dir bool) {
		if !utf8.ValidString(line) || name == "" || strings.ContainsRune(name, '/') || pathBad(name) || len(line)+len(name) > 1000 {
			return
		}
		m := &Shell{opts: Options{Files: &Files{Home: true, Folder: func(s string) string { return s }}}}
		m.draft = []rune(line)
		m.setPos(min(int(at), len(m.draft)))
		w, ok := m.pathWord()
		if !ok {
			return
		}
		d := slices.Clone(m.draft)
		if w.from < len("/upload ") || w.from > w.to || w.to != m.pos() || strings.Contains(w.text, "/") || w.folder != "" && !strings.HasSuffix(w.folder, "/") {
			t.Fatalf("%q at %d: %+v", line, at, w)
		}
		m.openPath(w, nil)
		row, want := name, name
		if w.folder == "" && name == "~" {
			want = "./~"
		}
		want = w.folder + want
		if dir {
			row, want = row+"/", want+"/"
		}
		if !m.pathChoose(w, sendfile.Listing{}, compSet{rows: []compRow{{name: row}}, meta: []compMeta{{id: name}}}, 0) {
			t.Fatal("full")
		}
		p := m.pos()
		// Before the name nothing changes, after the cursor only what the
		// choice wrote itself: a closing quote, and the `/`, space or tab.
		rest, tail := string(d[w.to:]), string(m.draft[p:])
		used, kept := strings.CutSuffix(rest, tail)
		switch used {
		case "", "'", `"`, " ", "\t", "/", "' ", `" `, "'\t", "\"\t", "'/", `"/`:
		default:
			kept = false
		}
		if !kept || !slices.Equal(m.draft[:w.from], d[:w.from]) {
			t.Fatalf("%q at %d, %q: %q, the text around it changed", line, at, name, got(m))
		}
		if !dir {
			path, caption, _, why := parseUpload(m.draft)
			if why != "" || path != want || caption != strings.TrimSpace(tail) {
				t.Fatalf("%q at %d, %q: %q reads as %q %q %q, want %q", line, at, name, got(m), path, caption, why, want)
			}
			return
		}
		// A folder's path goes on: it is complete once its quote is closed.
		read := string(m.draft[:p])
		if w.q != 0 {
			read += string(w.q)
		}
		if path, _, _, why := parseUpload([]rune(read)); why != "" || path != want {
			t.Fatalf("%q at %d, %q: %q reads as %q %q, want %q", line, at, name, read, path, why, want)
		}
		if path, _, _, why := parseUpload(m.draft); why == "" && !strings.HasPrefix(path, want) {
			t.Fatalf("%q at %d, %q: %q reads as %q, want %q first", line, at, name, got(m), path, want)
		}
	})
}

// C15 (B10): the forms themselves.
func TestPathForms(t *testing.T) {
	for _, tc := range []struct{ line, name, want string }{
		{"/upload |", "My Pictures/", `/upload My\ Pictures/|`},
		{"/upload '|", "My Pictures/", "/upload 'My Pictures/|"},
		{`/upload "|`, "My Pictures/", `/upload "My Pictures/|`},
		{`/upload "|"`, "a b", `/upload "a b" |`},
		{"/upload '|", "a b", "/upload 'a b' |"},
		{"/upload '|'", "a b", "/upload 'a b' |"},
		{"/upload 'x/|'", "d/", "/upload 'x/d/|'"},
		{"/upload '|", "it's", `/upload 'it'\''s' |`},
		{"/upload |", "~", "/upload ./~ |"},
		{"/upload x/|", "~", "/upload x/~ |"},
		{"/upload |/y", "d/", "/upload d/|y"},
		{`/upload a"b|"`, "abc", "/upload abc |"},
	} {
		m, _, _ := pathShell(t, 100, 30)
		setLine(m, tc.line)
		w := mustWord(t, m)
		m.openPath(w, nil)
		name := strings.TrimSuffix(tc.name, "/")
		if !m.pathChoose(w, sendfile.Listing{}, compSet{rows: []compRow{{name: tc.name}}, meta: []compMeta{{id: name}}}, 0) || got(m) != tc.want {
			t.Errorf("%q %q: %q, want %q", tc.line, tc.name, got(m), tc.want)
		}
	}
}

// hung is a lister whose reads end only when the test ends.
func hung(t *testing.T, m *Shell) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	m.opts.Files.List = func(string) (sendfile.Listing, error) {
		<-release
		return sendfile.Listing{}, nil
	}
}

// C16 (B11): with a read that never ends the UI draws, takes keys and quits;
// Enter runs the line and Esc ends the wait.
func TestPathNeverRead(t *testing.T) {
	m, _, d := pathShell(t, 100, 20)
	hung(t, m)
	setLine(m, "/upload etc/|")
	keys(m, "tab")
	if !m.compShown() || !strings.Contains(ansi.Strip(screen(m)), "reading etc…") {
		t.Fatalf("no reading row:\n%s", ansi.Strip(screen(m)))
	}
	golden.RequireEqual(t, []byte(screen(m)))
	m.Update(keyOf("tab"))
	keys(m, "up", "down", "ctrl+n", "ctrl+p")
	if got(m) != "/upload etc/|" || len(m.pathReads) != 1 {
		t.Errorf("%q, reads %v", got(m), m.pathReads)
	}
	keys(m, "s")
	if got(m) != "/upload etc/s|" || m.pathc == nil {
		t.Errorf("typing: %q", got(m))
	}
	keys(m, "esc")
	if m.pathc != nil || got(m) != "/upload etc/s|" {
		t.Errorf("esc: %q", got(m))
	}
	keys(m, "tab")
	lookDone(t, m, keys(m, "enter"))
	if m.pathc != nil || !slices.Equal(d.asked, []string{"etc/s"}) {
		t.Errorf("enter: asked %q", d.asked)
	}
	keys(m, "tab")
	if m.pathc == nil || len(m.pathReads) == 0 {
		t.Fatal("no read under way")
	}
	done := make(chan bool, 1)
	go func() { done <- quits(keys(m, "ctrl+c")) }()
	select {
	case quit := <-done:
		if !quit {
			t.Errorf("Ctrl+C did not quit: asked %q", askedText(m))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("quit blocked")
	}
}

// The command Tab starts ends with the read's message.
func TestPathReadCommand(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	setLine(m, "/upload etc/shel|")
	cmd := keys(m, "tab")
	got := make(chan pathReadMsg, 1)
	var run func(tea.Cmd)
	run = func(c tea.Cmd) {
		if c == nil {
			return
		}
		go func() {
			switch msg := c().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case pathReadMsg:
				got <- msg
			}
		}()
	}
	run(cmd)
	select {
	case msg := <-got:
		m.Update(msg)
	case <-time.After(10 * time.Second):
		t.Fatal("no read ended")
	}
	if string(m.draft) != "/upload etc/shells " {
		t.Errorf("%q", string(m.draft))
	}
}

// C17 (B12, B13): the words, once; none while typing on, after a typed `/`
// whose names don't fit, or under a question or the input history.
func TestPathWords(t *testing.T) {
	m, _, d := pathShell(t, 100, 30)
	if err := os.Mkdir(filepath.Join(d.dir, "none"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{
		{"/upload etc/sx|", `nothing in etc starts with "sx"`},
		{"/upload nope/|", "no such folder: nope"},
		{"/upload etc/shells/|", "etc/shells is not a folder"},
		{"/upload none/|", "nothing to list in none"},
		{"/upload none/a|", `nothing in none starts with "a"`},
		{"/upload zz|", `nothing in ~ starts with "zz"`},
		{"/upload ~/zz/|", "no such folder: ~/zz"},
	} {
		m.notice = nil
		tabAt(m, tc[0])
		if noteText(m) != tc[1] || m.notice.st != stWarn || m.pathc != nil {
			t.Errorf("%q: bar %q, want %q", tc[0], noteText(m), tc[1])
		}
	}
	denied := func(string) (sendfile.Listing, error) { return sendfile.Listing{}, syscall.EACCES }
	list := m.opts.Files.List
	m.opts.Files.List = denied
	tabAt(m, "/upload root/|")
	if noteText(m) != "can't read root: permission denied" {
		t.Errorf("bar %q", noteText(m))
	}
	m.opts.Files.List = list
	d.env.Start = ""
	useLister(m, d)
	tabAt(m, "/upload Pictures/|")
	if noteText(m) != "can't read Pictures: the directory apron-tui started in is not known" {
		t.Errorf("bar %q", noteText(m))
	}
	// The first 20000 names.
	m.opts.Files.List = func(string) (sendfile.Listing, error) { return sendfile.Listing{More: true}, nil }
	tabAt(m, "/upload big/sh|")
	if noteText(m) != `nothing among the first 20000 names in big starts with "sh"` {
		t.Errorf("bar %q", noteText(m))
	}
	// A long folder is cut at its start in a narrow bar.
	narrow, _, _ := pathShell(t, 50, 20)
	tabAt(narrow, "/upload "+strings.Repeat("a", 80)+"/end/|")
	if out := ansi.Strip(screen(narrow)); !strings.Contains(out, "no such folder: …") || !strings.Contains(out, "a/end") {
		t.Errorf("narrow:\n%s", out)
	}
	// None while typing on, or after a typed `/` whose names don't fit.
	m, _, _ = pathShell(t, 100, 30)
	tabAt(m, "/upload etc/|")
	keys(m, typed("qq")...)
	if noteText(m) != "" {
		t.Errorf("typing: %q", noteText(m))
	}
	tabAt(m, "/upload |")
	setLine(m, "/upload |")
	keys(m, "tab")
	keys(m, typed("etc/qq")...)
	m.pathc.fill = nil
	reads(m)
	if noteText(m) != "" || m.pathc == nil || m.compShown() {
		t.Errorf("after a slash: %q, list %v", noteText(m), m.pathc != nil)
	}
	// Nor of a folder that holds only dot names, where it was chosen, filled
	// in or typed: a `.` shows them. A Tab says it.
	for name, enter := range map[string]func(m *Shell){
		"filled in": func(m *Shell) { tabAt(m, "/upload dot|") },
		"typed":     func(m *Shell) { tabAt(m, "/upload |"); keys(m, typed("dots/")...); reads(m) },
	} {
		m, _, d := pathShell(t, 100, 30)
		if err := os.Mkdir(filepath.Join(d.dir, "dots"), 0o700); err != nil {
			t.Fatal(err)
		}
		d.write(t, "dots/.env", 1)
		enter(m)
		if got(m) != "/upload dots/|" || m.pathc == nil || m.compShown() || noteText(m) != "" {
			t.Errorf("dot names, %s: %q, list %v, bar %q", name, got(m), m.pathc != nil, noteText(m))
		}
		keys(m, ".")
		if !slices.Equal(pathRowsShown(m), []string{".env"}) {
			t.Errorf("dot names, %s: a dot lists %q", name, pathRowsShown(m))
		}
		if tabAt(m, "/upload dots/|"); m.pathc != nil || noteText(m) != "nothing to list in dots" {
			t.Errorf("dot names, Tab: list %v, bar %q", m.pathc != nil, noteText(m))
		}
	}
	// Under a question or the history the list closes unsaid.
	for name, open := range map[string]func(m *Shell){
		"question": func(m *Shell) { m.ask(&confirmState{question: "q? y/N", short: "q?", anyNo: true}) },
		"history":  func(m *Shell) { m.remember("x"); keys(m, "ctrl+r") },
	} {
		for _, path := range []string{"etc/sx", "nope/", "none/"} {
			m, _, d := pathShell(t, 100, 30)
			if err := os.Mkdir(filepath.Join(d.dir, "none"), 0o700); err != nil {
				t.Fatal(err)
			}
			setLine(m, "/upload "+path+"|")
			keys(m, "tab")
			open(m)
			m.notice = nil
			reads(m)
			if m.pathc != nil || strings.Contains(noteText(m), "nothing") || strings.Contains(noteText(m), "folder") {
				t.Errorf("%s %s: bar %q", name, path, noteText(m))
			}
		}
	}
}

// C18 (B13): 201 matches give 200 rows, drawing works out nothing again, a
// folder being read is not read twice and the ninth read is refused.
func TestPathBounds(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	var entries []sendfile.Entry
	for i := range compPaths + 1 {
		entries = append(entries, sendfile.Entry{Name: "f" + strconv.Itoa(1000+i)})
	}
	m.opts.Files.List = func(string) (sendfile.Listing, error) { return sendfile.Listing{Entries: entries}, nil }
	tabAt(m, "/upload |")
	set := m.compSet()
	if len(set.rows) != compPaths || !set.more || !strings.Contains(ansi.Strip(screen(m)), "of 200+") {
		t.Errorf("%d rows, more %v", len(set.rows), set.more)
	}
	worked := m.pathc.worked
	screen(m)
	screen(m)
	keys(m, "down", "up")
	if m.pathc.worked != worked || worked != 1 {
		t.Errorf("worked %d, then %d", worked, m.pathc.worked)
	}
	// Truncated, with fewer matches: the `+` too.
	m.opts.Files.List = func(string) (sendfile.Listing, error) {
		return sendfile.Listing{Entries: entries[:12], More: true}, nil
	}
	tabAt(m, "/upload |")
	if !strings.Contains(ansi.Strip(screen(m)), "of 12+") {
		t.Errorf("no + :\n%s", ansi.Strip(screen(m)))
	}

	// And where all rows fit, on a narrow box and with one row too.
	for _, tc := range []struct {
		w, h, rows int
		ascii      bool
		want       string
	}{
		{100, 30, 3, false, " 1–3 of 3+ ─┘"},
		{100, 30, 3, true, " 1-3 of 3+ -+"},
		{100, 30, 8, false, " 1–8 of 8+ ─┘"},
		{100, 30, 9, false, " 1–8 of 9+ ─┘"},
		{100, 30, 1, false, " 1–1 of 1+ ─┘"},
		{30, 20, 3, false, " 1–3 of 3+ ─┘"},
		{30, 20, 1, false, " 1–1 of 1+ ─┘"},
		// The short form, which has no bottom edge.
		{44, 4, 3, false, " 1 of 3+ · Esc close ─┐"},
		{44, 4, 1, false, " 1 of 1+ · Esc close ─┐"},
	} {
		for _, more := range []bool{true, false} {
			m, _, _ := pathShell(t, tc.w, tc.h)
			m.opts.ASCII = tc.ascii
			m.opts.Files.List = func(string) (sendfile.Listing, error) {
				return sendfile.Listing{Entries: entries[:tc.rows], More: more}, nil
			}
			setLine(m, "/upload |")
			keys(m, "tab", "f") // typed on, so one name is listed
			reads(m)
			out := ansi.Strip(screen(m))
			if strings.Contains(out, tc.want) != more {
				t.Errorf("%dx%d, %d rows, more %v: want %q %v:\n%s", tc.w, tc.h, tc.rows, more, tc.want, more, out)
			}
			if fits := tc.rows <= compRowsMax && tc.h > 4; !more && fits && strings.Contains(out, " of ") {
				t.Errorf("%dx%d, %d rows, all read: a count:\n%s", tc.w, tc.h, tc.rows, out)
			}
			checkGrid(t, m, tc.w, tc.h)
		}
	}

	// Eight reads, from a Tab each; the same folder is one.
	m, _, _ = pathShell(t, 100, 30)
	hung(t, m)
	for i := range pathReadsMax {
		setLine(m, "/upload d"+strconv.Itoa(i)+"/|")
		keys(m, "tab")
		keys(m, "esc", "tab")
	}
	if len(m.pathReads) != pathReadsMax {
		t.Fatalf("reads %v", m.pathReads)
	}
	setLine(m, "/upload d0/|")
	keys(m, "tab")
	if m.pathc == nil {
		t.Error("a running folder was refused")
	}
	for name, ninth := range map[string]func(m *Shell){
		"tab": func(m *Shell) { setLine(m, "/upload x/|"); keys(m, "tab") },
		"typed slash": func(m *Shell) {
			m.pathReads = map[string]bool{}
			setLine(m, "/upload d0|")
			keys(m, "tab")
			m.pathReads = full()
			delete(m.pathReads, "busy0/")
			m.pathReads[""] = true
			keys(m, "x", "/")
		},
		"deleted slash": func(m *Shell) {
			m.pathReads = map[string]bool{}
			setLine(m, "/upload a/b/|")
			keys(m, "tab")
			m.pathReads = full()
			keys(m, "backspace")
		},
		"chosen folder": func(m *Shell) {
			m.pathReads = map[string]bool{}
			useLister(m, &disk{env: sendfile.Env{Start: os.TempDir()}})
			m.opts.Files.List = func(string) (sendfile.Listing, error) {
				return sendfile.Listing{Entries: []sendfile.Entry{{Name: "p", Dir: true}, {Name: "q"}}}, nil
			}
			tabAt(m, "/upload |")
			m.pathReads = full()
			keys(m, "enter")
			if got(m) != "/upload p/|" {
				t.Errorf("chosen folder: %q", got(m))
			}
		},
	} {
		m.pathReads = full()
		m.notice = nil
		ninth(m)
		if m.pathc != nil || !strings.HasSuffix(noteText(m), ": other folders are still being read") || len(m.pathReads) > pathReadsMax {
			t.Errorf("%s: bar %q, list %v", name, noteText(m), m.pathc != nil)
		}
	}
}

// B13: only the path's list has a count where all its rows fit; the edges of
// the other lists are as they were, whatever more says.
func TestCompMorePathOnly(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	for _, tc := range []struct {
		rows, lines int
		more        bool
		others      string
		path        string
	}{
		{3, 3, false, "", ""},
		{3, 3, true, "", " 1–3 of 3+ "},
		{1, 1, true, "", " 1–1 of 1+ "},
		{3, 8, true, "", " 1–3 of 3+ "}, // fewer rows than lines
		{0, 1, true, "", ""},
		{9, 8, false, " 1–8 of 9 ", " 1–8 of 9 "},
		{9, 8, true, " 1–8 of 9+ ", " 1–8 of 9+ "},
	} {
		set := compSet{rows: make([]compRow, tc.rows), more: tc.more}
		for _, kind := range []rune{kindCommand, kindRoom, kindPerson, kindEmoji, kindPath} {
			want := tc.others
			if kind == kindPath {
				want = tc.path
			}
			set.kind = kind
			if edge := m.compMore(set, 0, tc.lines); edge != want {
				t.Errorf("%q, %d rows on %d lines, more %v: %q, want %q", kind, tc.rows, tc.lines, tc.more, edge, want)
			}
			wantRight := " Esc close "
			if tc.rows > 1 || tc.rows == 1 && tc.more && kind == kindPath {
				wantRight = " 1 of " + compTotal(set) + " · Esc close "
			}
			if right := m.compOpenRight(set, 0, 60, " t "); right != wantRight {
				t.Errorf("%q, %d rows, more %v, the short form: %q, want %q", kind, tc.rows, tc.more, right, wantRight)
			}
		}
	}
}

// A long text with separate accents is put in its other form once, not for
// each name of the folder.
func TestPathMatchLongText(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	text := strings.Repeat("e\u0301", 50_000)
	pc := &pathList{}
	for i := range 2000 {
		pc.listing.Entries = append(pc.listing.Entries, sendfile.Entry{Name: "e\u0301" + strconv.Itoa(i)})
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	m.pathMatch(pc, text)
	runtime.ReadMemStats(&after)
	// Once is a few times the text's 150 kB, for each name 200 MB and more.
	if n := after.TotalAlloc - before.TotalAlloc; n > 20<<20 || len(pc.rows) != 0 {
		t.Errorf("%d bytes allocated, %d rows", n, len(pc.rows))
	}
}

func full() map[string]bool {
	out := map[string]bool{}
	for i := range pathReadsMax {
		out["busy"+strconv.Itoa(i)+"/"] = true
	}
	return out
}

// C19 (the first table): each state against each input.
func TestPathStates(t *testing.T) {
	// The states, each from the line /upload etc/.
	states := map[string]func(t *testing.T, m *Shell){
		"reading after Tab": func(t *testing.T, m *Shell) { setLine(m, "/upload etc/p|"); keys(m, "tab") },
		"reading after slash": func(t *testing.T, m *Shell) {
			setLine(m, "/upload |")
			keys(m, "tab")
			keys(m, typed("etc/p")...)
			delete(m.pathReads, "")
		},
		"drawn":  func(t *testing.T, m *Shell) { tabAt(m, "/upload etc/p|") },
		"no fit": func(t *testing.T, m *Shell) { tabAt(m, "/upload etc/p|"); keys(m, "z") },
	}
	end := func(m *Shell) {
		l, err := m.opts.Files.List("etc/")
		m.Update(pathReadMsg{"etc/", l, err})
	}
	for name, enter := range states {
		reading := strings.HasPrefix(name, "reading")
		check := func(in string, do func(m *Shell, d *disk), want func(m *Shell, d *disk) bool) {
			m, _, d := pathShell(t, 100, 30)
			enter(t, m)
			do(m, d)
			if !want(m, d) {
				t.Errorf("%s, %s: %q, list %v %q, bar %q", name, in, got(m), m.pathc != nil, pathRowsShown(m), noteText(m))
			}
		}
		if reading {
			check("names", func(m *Shell, _ *disk) { end(m) }, func(m *Shell, _ *disk) bool {
				return slices.Equal(pathRowsShown(m), []string{"profile", "protocols"})
			})
			check("failure", func(m *Shell, _ *disk) {
				m.Update(pathReadMsg{"etc/", sendfile.Listing{}, fs.ErrPermission})
			}, func(m *Shell, _ *disk) bool {
				return m.pathc == nil && strings.HasPrefix(noteText(m), "can't read etc: ")
			})
			check("none fit", func(m *Shell, _ *disk) { keys(m, "z"); end(m) }, func(m *Shell, _ *disk) bool {
				if name == "reading after Tab" {
					return m.pathc == nil && noteText(m) == `nothing in etc starts with "pz"`
				}
				return m.pathc != nil && !m.compShown() && noteText(m) == ""
			})
			check("one, after a choice or a Tab", func(m *Shell, _ *disk) { keys(m, "r", "o", "f"); end(m) }, func(m *Shell, _ *disk) bool {
				return slices.Equal(pathRowsShown(m), []string{"profile"}) // the line changed: listed
			})
		} else {
			check("typing", func(m *Shell, _ *disk) { m.pathReads = map[string]bool{}; keys(m, "r", "o", "f") }, func(m *Shell, _ *disk) bool {
				if name == "no fit" {
					return !m.compShown() && m.pathc != nil // pzrof
				}
				return slices.Equal(pathRowsShown(m), []string{"profile"})
			})
			if name == "no fit" {
				check("typing back", func(m *Shell, _ *disk) { keys(m, "backspace") }, func(m *Shell, _ *disk) bool {
					return len(pathRowsShown(m)) == 2
				})
			}
		}
		check("new folder", func(m *Shell, _ *disk) { keys(m, "ctrl+w"); keys(m, typed("etc/ssh/")...) }, func(m *Shell, _ *disk) bool {
			// The old folder's result is dropped.
			end(m)
			return m.pathc != nil && m.pathc.folder == "etc/ssh/" && !m.pathc.loaded && m.pathReads["etc/ssh/"]
		})
		check("tab", func(m *Shell, _ *disk) { m.Update(keyOf("tab")) }, func(m *Shell, _ *disk) bool {
			switch name {
			case "drawn":
				return chosenRow(m) == "protocols"
			case "no fit":
				return m.pathc != nil && !m.pathc.loaded && m.pathReads["etc/"] // reads anew
			}
			return m.pathc != nil && m.pathc.fill != nil && len(m.pathReads) == 1
		})
		check("enter", func(m *Shell, _ *disk) { keys(m, "enter") }, func(m *Shell, _ *disk) bool {
			if name == "drawn" {
				return got(m) == "/upload etc/profile |" && m.pathc == nil
			}
			return m.pathc == nil // the line runs
		})
		check("esc", func(m *Shell, _ *disk) { keys(m, "esc") }, func(m *Shell, _ *disk) bool {
			// With no name that fits, Esc also does what it does from
			// the input: here to the messages.
			return m.pathc == nil && (m.top() == modeSelection) == (name == "no fit") && strings.HasPrefix(string(m.draft), "/upload etc/p")
		})
		check("cursor", func(m *Shell, _ *disk) { keys(m, "left") }, func(m *Shell, _ *disk) bool { return m.pathc == nil })
	}
	// A closed list's old read is dropped, and a Tab takes it.
	m, _, _ := pathShell(t, 100, 30)
	setLine(m, "/upload nope/|")
	keys(m, "tab", "esc")
	m.Update(pathReadMsg{"nope/", sendfile.Listing{}, fs.ErrPermission})
	if noteText(m) != "" || m.pathc != nil || len(m.pathReads) != 0 {
		t.Errorf("old read: bar %q", noteText(m))
	}
	setLine(m, "/upload etc/shel|")
	keys(m, "tab", "esc", "tab")
	if len(m.pathReads) != 1 {
		t.Fatalf("reads %v", m.pathReads)
	}
	reads(m)
	if got(m) != "/upload etc/shells |" {
		t.Errorf("taken read: %q", got(m))
	}
}

// C20 (the second table).
func TestPathOtherInputs(t *testing.T) {
	open := func(t *testing.T) (*Shell, *disk) {
		t.Helper()
		m, _, d := pathShell(t, 100, 30)
		tabAt(m, "/upload etc/p|")
		return m, d
	}
	// The list is of this machine.
	m, _ := open(t)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	m.applyOptions(Options{ASCII: true})
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("dropped connection, reload: %q", pathRowsShown(m))
	}
	// A sign-out that leaves the room in view keeps it; one that takes it
	// closes the list.
	m, _ = open(t)
	m.servers[0].signedOut = true
	m.Update(tea.BackgroundColorMsg{})
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("sign-out: %q", pathRowsShown(m))
	}
	m, _ = open(t)
	room := m.cur
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}, serverMsg{0, client.RoomList{Listed: true}})
	if m.cur == room || m.pathc != nil {
		t.Errorf("sign-out took the room: view %v, list %v", m.cur, m.pathc != nil)
	}
	// The room in view changes by itself.
	m, _ = open(t)
	m.goTo(roomRef{0, "random"})
	m.Update(tea.BackgroundColorMsg{})
	if m.pathc != nil {
		t.Error("room gone: open")
	}
	// A paste that asks.
	m, _ = open(t)
	m.Update(tea.PasteMsg{Content: strings.Repeat("x\n", 30)})
	if m.confirm == nil || m.pathc != nil {
		t.Errorf("paste: confirm %v, list %v", m.confirm != nil, m.pathc != nil)
	}
	// The question and the history leave it under them; a chosen line
	// closes it.
	m, _ = open(t)
	m.ask(&confirmState{question: "q? y/N", short: "q?", anyNo: true, yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
	m.Update(tea.BackgroundColorMsg{})
	if m.pathc == nil {
		t.Error("question: closed")
	}
	keys(m, "n")
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("after the question: %q", pathRowsShown(m))
	}
	// The quit question, with a post that waits.
	m, _ = open(t)
	feed(m, outboxOf(command(101, "/kick @bob", client.Queued)))
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit || m.pathc == nil {
		t.Errorf("quit: confirm %+v, list %v", m.confirm, m.pathc != nil)
	}
	keys(m, "n")
	if m.confirm != nil || len(pathRowsShown(m)) != 2 {
		t.Errorf("after the quit question: %q", pathRowsShown(m))
	}
	// Help, the switcher and the editor close it.
	for name, k := range map[mode]string{modeHelp: "f1", modeSwitch: "ctrl+o"} {
		m, _ = open(t)
		cpress(m, k)
		if m.top() != name || m.pathc != nil {
			t.Errorf("%s: top %v, list %v", k, m.top(), m.pathc != nil)
		}
	}
	m, _ = open(t)
	edShell(t, m)
	keys(m, "ctrl+x", "ctrl+e")
	if m.draftJob == nil || m.pathc != nil {
		t.Errorf("editor: open %v, list %v", m.draftJob != nil, m.pathc != nil)
	}
	m, _ = open(t)
	m.remember("hello")
	keys(m, "ctrl+r")
	if m.pathc == nil {
		t.Error("history: closed")
	}
	keys(m, "esc")
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("after the history: %q", pathRowsShown(m))
	}
	keys(m, "ctrl+r", "enter")
	if m.pathc != nil || string(m.draft) != "hello" {
		t.Errorf("chosen: %q", string(m.draft))
	}
	// Ctrl+X: it stays; an Esc ends the Ctrl+X first.
	m, _ = open(t)
	m.editorWait = m.clock()
	keys(m, "esc")
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("ctrl+x esc: %q", pathRowsShown(m))
	}
	// A tap and the wheel do nothing while it is drawn, or its reading row.
	for _, read := range []bool{true, false} {
		m, _, _ := pathShell(t, 100, 30)
		setLine(m, "/upload etc/p|")
		keys(m, "tab")
		if !read {
			reads(m)
		}
		feed(m, tea.MouseWheelMsg{X: 3, Y: 3, Button: tea.MouseWheelUp}, tea.MouseClickMsg{X: 3, Y: 3, Button: tea.MouseLeft})
		if m.pathc == nil || m.top() != modeInput {
			t.Errorf("mouse, read %v: top %v", read, m.top())
		}
	}
	// Too small a window: a read goes on, one name is filled in, more are
	// listed once there is room.
	m, _, _ = pathShell(t, 100, 30)
	m.reply = &replyDraft{id: proto.LogID(adaRec.id)}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 4})
	tabAt(m, "/upload etc/p|")
	if m.compShown() || m.pathc == nil {
		t.Fatalf("small: shown %v, list %v", m.compShown(), m.pathc != nil)
	}
	m.Update(keyOf("tab"))
	if m.compSel(2) != 0 {
		t.Error("small: Tab moved a row")
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(pathRowsShown(m)) != 2 {
		t.Errorf("large again: %q", pathRowsShown(m))
	}
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 4})
	keys(m, "esc")
	if m.pathc != nil {
		t.Error("small: Esc left it")
	}
	tabAt(m, "/upload etc/shel|")
	if got(m) != "/upload etc/shells |" {
		t.Errorf("small: %q", got(m))
	}
}

// C20: the first room arrives and the text goes with it.
func TestPathFirstRoomCloses(t *testing.T) {
	m, _, _ := pathShell(t, 100, 30)
	tabAt(m, "/upload etc/p|")
	m.draftAt = roomRef{0, ""}
	m.pathc.ref = m.draftAt
	m.cur = m.draftAt
	m.Update(tea.BackgroundColorMsg{})
	m.cur = roomRef{0, "general"}
	m.Update(tea.BackgroundColorMsg{})
	if m.pathc != nil {
		t.Error("open")
	}
}

// C21 (B14): a held file waits while the list shows and asks once it is
// closed on an unchanged line; a filled in name ends the look.
func TestPathHoldsLook(t *testing.T) {
	for _, read := range []bool{false, true} {
		m, _, d := pathShell(t, 100, 30)
		setLine(m, "/upload a.png|")
		m.comp.closed = true
		cmd := keys(m, "enter")
		m.comp = completion{}
		keys(m, "tab")
		if read {
			// Typed in full: listed with a second name.
			d.write(t, "a.png2", 1)
			reads(m)
		}
		lookDone(t, m, cmd)
		if !m.compShown() || strings.HasPrefix(askedText(m), "send ") || m.look == nil {
			t.Fatalf("read %v: asked %q, shown %v", read, askedText(m), m.compShown())
		}
		keys(m, "esc")
		if !strings.HasPrefix(askedText(m), "send a.png ") {
			t.Errorf("read %v: asked %q, bar %q", read, askedText(m), noteText(m))
		}
	}
	// The file "not" is looked at; gone, one name fits, which Tab fills in.
	m, _, d := pathShell(t, 100, 30)
	d.write(t, "not", 1)
	setLine(m, "/upload not|")
	m.comp.closed = true
	cmd := keys(m, "enter")
	m.comp = completion{}
	keys(m, "tab")
	lookDone(t, m, cmd)
	if err := os.Remove(filepath.Join(d.dir, "not")); err != nil {
		t.Fatal(err)
	}
	reads(m)
	if m.look != nil || got(m) != "/upload notes.txt |" || m.confirm != nil {
		t.Errorf("look %v, %q, asked %q", m.look, got(m), askedText(m))
	}
	d.closed(t, 0)
}

// C22 (S-M11): hostile names, a hostile folder in the edge, the reading row
// and each notice are drawn safely.
func TestPathHostile(t *testing.T) {
	screens := func(bad string) []string {
		m, _, _ := pathShell(t, 200, 30)
		m.opts.Files.Folder = func(string) string { return bad + "MARK" }
		var out []string
		draw := func(want string) {
			s := screen(m)
			if !strings.Contains(ansi.Strip(s), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(s))
			}
			out = append(out, s)
		}
		set := func() { setLine(m, "/upload d/") }
		m.opts.Files.List = func(string) (sendfile.Listing, error) {
			return sendfile.Listing{Entries: []sendfile.Entry{{Name: bad + "NAMEMARK"}, {Name: "plain"}}}, nil
		}
		set()
		keys(m, "tab")
		draw("MARK…")
		reads(m)
		draw("NAMEMARK")
		for _, err := range []error{errors.New("boom"), nil} {
			m.opts.Files.List = func(string) (sendfile.Listing, error) { return sendfile.Listing{}, err }
			set()
			keys(m, "tab")
			reads(m)
			draw("MARK")
		}
		// Nothing starts with the text.
		for _, more := range []bool{false, true} {
			m.opts.Files.List = func(string) (sendfile.Listing, error) { return sendfile.Listing{More: more}, nil }
			setLine(m, "/upload d/sh")
			keys(m, "tab")
			reads(m)
			want := "nothing in "
			if more {
				want = "nothing among the first 20000 names in "
			}
			draw(want)
			draw(`MARK starts with "`)
		}
		// The words of the lister's own failures.
		env := sendfile.Env{Start: t.TempDir()}
		if err := os.WriteFile(filepath.Join(env.Start, "file"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			folder, words string
			env           sendfile.Env
		}{
			{"nope/", "no such folder: ", env},
			{"file/", "MARK is not a folder", env},
			{"d/", "the directory apron-tui started in is not known", sendfile.Env{}},
		} {
			m.opts.Files.List = func(string) (sendfile.Listing, error) {
				_, err := sendfile.List(tc.folder, tc.env)
				var fe *sendfile.FolderError
				if !errors.As(err, &fe) {
					t.Fatalf("%s: %v", tc.folder, err)
				}
				fe.Folder = bad + "MARK"
				return sendfile.Listing{}, fe
			}
			set()
			keys(m, "tab")
			reads(m)
			draw(tc.words)
			draw("MARK")
		}
		m.pathReads = full()
		set()
		keys(m, "tab")
		draw("still being read")
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}
