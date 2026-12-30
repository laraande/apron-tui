package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Slice M4.1d2 (docs/briefs/M4.1d2.md): Ctrl+X Ctrl+E and Ctrl+G, the
// input's text in the editor.

// fakeEd stands in for the editor: it notes what each run found, and ret
// does what the editor did and hands the shell its exit.
type fakeEd struct {
	m       *Shell
	now     *time.Time
	paths   []string
	found   []string
	pending []tea.ExecCallback
	tmp     string
	sigint  int // ignores in force
}

// edShell puts a fake editor in m, its files under a folder of the test's.
func edShell(t *testing.T, m *Shell) *fakeEd {
	t.Helper()
	e := &fakeEd{m: m, tmp: t.TempDir()}
	t.Setenv("TMPDIR", e.tmp)
	e.now = manual(m)
	m.opts.Prefs = &Prefs{Editor: "vi",
		Draft: func(path string) *exec.Cmd { return exec.Command("editor", path) },
		IgnoreInterrupt: func() func() {
			e.sigint++
			return func() { e.sigint-- }
		},
	}
	m.exec = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		path := c.Args[1]
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		e.paths, e.found, e.pending = append(e.paths, path), append(e.found, string(b)), append(e.pending, fn)
		return nil
	}
	return e
}

// inEditor is a shell of #general with text typed and a fake editor.
func inEditor(t *testing.T, text string) (*Shell, *fakeEd, *outbox) {
	t.Helper()
	m, s := outShell(Options{}, 100, 30)
	e := edShell(t, m)
	keys(m, typed(text)...)
	return m, e, s
}

func (e *fakeEd) path() string { return e.paths[len(e.paths)-1] }

// save writes text to the last run's file.
func (e *fakeEd) save(text string) {
	if err := os.WriteFile(e.path(), []byte(text), 0o600); err != nil {
		panic(err)
	}
}

// exit ends the oldest editor still running, with err.
func (e *fakeEd) exit(err error) {
	fn := e.pending[0]
	e.pending = e.pending[1:]
	*e.now = e.now.Add(2 * quickEditor)
	feed(e.m, fn(err))
}

// ret saves text and ends the editor well.
func (e *fakeEd) ret(text string) { e.save(text); e.exit(nil) }

// folders are the draft folders that are there.
func (e *fakeEd) folders(t *testing.T) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(e.tmp, "apron-tui-draft-*"))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

var errStatus1 = exec.Command("/bin/sh", "-c", "exit 1").Run()

// short is the notice's short form.
func shortNote(m *Shell) string {
	if m.notice == nil {
		return ""
	}
	return m.notice.short.String()
}

// wholeOnBar checks a notice at 100 columns, and its short form at 44.
func wholeOnBar(t *testing.T, m *Shell, long, short string) {
	t.Helper()
	if noteText(m) != long || shortNote(m) != short {
		t.Errorf("bar %q / %q, want %q / %q", noteText(m), shortNote(m), long, short)
		return
	}
	if short == "" {
		return
	}
	at44 := linePlain(m.status(44))
	if !strings.Contains(at44, short) && !strings.Contains(at44, long) {
		t.Errorf("at 44: %q, want %q whole", at44, short)
	}
	if sanitize.StringWidth(long) <= 80 {
		if at100 := linePlain(m.status(100)); !strings.Contains(at100, long) {
			t.Errorf("at 100: %q, want %q", at100, long)
		}
	}
}

// C1 (B1).
func TestDraftEditorOpens(t *testing.T) {
	check := func(t *testing.T, m *Shell, e *fakeEd) {
		t.Helper()
		want := string(m.draft) + "\n"
		for _, seq := range [][]string{{"ctrl+x", "ctrl+e"}, {"ctrl+g"}} {
			keys(m, seq...)
			if len(e.pending) != 1 || e.found[len(e.found)-1] != want {
				t.Fatalf("%v: %d runs, file %q, want %q", seq, len(e.pending), e.found, want)
			}
			e.exit(nil) // unchanged
		}
	}
	for name, setup := range map[string]func() *Shell{
		"draft":        func() *Shell { m, _ := outShell(Options{}, 100, 30); keys(m, typed("hi there")...); return m },
		"empty":        func() *Shell { m, _ := outShell(Options{}, 100, 30); return m },
		"reply":        func() *Shell { m, _ := replyShell(Options{}, 100, 30); keys(m, "up", "r", "o", "k"); return m },
		"edit":         func() *Shell { m, _, _ := editShell(Options{}, 100, 30); editOnAda(m); return m },
		"title":        func() *Shell { m, _, _ := titleShell(Options{}, 100, 30); onBob(m); return m },
		"command line": func() *Shell { m, _, _ := slashShell("x"); return m },
		"no room":      func() *Shell { return bareShell(Options{}, 100, 30) },
		"open to read": func() *Shell { m, _, _ := readingShell(t, Options{}, 100, 30); keys(m, "h", "i"); return m },
	} {
		t.Run(name, func(t *testing.T) {
			m := setup()
			reply := m.reply
			check(t, m, edShell(t, m))
			if m.reply != reply {
				t.Error("the reply went")
			}
		})
	}
}

// C2 (B2).
func TestEditorKeyWait(t *testing.T) {
	opened := func(m *Shell, e *fakeEd) int {
		keys(m, "ctrl+e")
		return len(e.pending)
	}
	for _, tc := range []struct {
		name string
		do   func(m *Shell, e *fakeEd)
		want int // runs after a ctrl+e that follows
		pos  int // the cursor after it, when it opened nothing
		text string
	}{
		{"ctrl+x again", func(m *Shell, e *fakeEd) {
			*e.now = e.now.Add(9 * time.Second)
			keys(m, "ctrl+x")
			*e.now = e.now.Add(9 * time.Second)
		}, 1, 0, "abc"},
		{"ctrl+g", func(m *Shell, _ *fakeEd) { keys(m, "ctrl+g") }, 1, 0, "abc"},
		{"esc", func(m *Shell, _ *fakeEd) { keys(m, "esc") }, 0, 3, "abc"},
		{"another key", func(m *Shell, _ *fakeEd) { keys(m, "d", "ctrl+a") }, 0, 4, "abcd"},
		{"a bound alt key", func(m *Shell, _ *fakeEd) { press41(m, "alt+b") }, 0, 3, "abc"},
		{"an unbound alt key", func(m *Shell, _ *fakeEd) { m.Update(altKey('j')) }, 0, 4, "abcj"},
		{"ctrl+alt+x", func(m *Shell, _ *fakeEd) { m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt | tea.ModCtrl}) }, 0, 3, "abc"},
		{"ctrl+alt+e", func(m *Shell, _ *fakeEd) { m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModAlt | tea.ModCtrl}) }, 0, 3, "abc"},
		{"ctrl+alt+g", func(m *Shell, _ *fakeEd) { m.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt | tea.ModCtrl}) }, 0, 3, "abc"},
		{"a paste", func(m *Shell, _ *fakeEd) { m.Update(tea.PasteMsg{Content: "zz"}) }, 0, 5, "abczz"},
		{"a click", func(m *Shell, _ *fakeEd) { m.Update(tea.MouseClickMsg{X: 90, Y: 2, Button: tea.MouseLeft}) }, 0, 3, "abc"},
		{"the wheel", func(m *Shell, _ *fakeEd) {
			m.Update(tea.MouseWheelMsg{X: 50, Y: 5, Button: tea.MouseWheelUp})
			m.toInput()
		}, 0, 3, "abc"},
		{"ten seconds", func(m *Shell, e *fakeEd) { *e.now = e.now.Add(noticeFor) }, 0, 3, "abc"},
		{"nine seconds", func(m *Shell, e *fakeEd) { *e.now = e.now.Add(9 * time.Second) }, 1, 0, "abc"},
		{"another notice", func(m *Shell, _ *fakeEd) { m.say("something else", stPlain) }, 1, 0, "abc"},
		{"an event changes the text", func(m *Shell, _ *fakeEd) { m.replaceText([]rune("new")) }, 1, 0, "new"},
		{"an event changes the room", func(m *Shell, _ *fakeEd) {
			m.drafts = map[roomRef]draftState{{0, "ops"}: {text: draftText{draft: []rune("for ops")}}}
			feed(m, roomsLeave(0, "general"))
			goRoom(m, roomRef{0, "ops"})
		}, 1, 0, "for ops"},
		{"a question opens", func(m *Shell, _ *fakeEd) {
			m.ask(&confirmState{question: "q? y/N", yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
		}, 0, 3, "abc"},
		{"the input is taken", func(m *Shell, _ *fakeEd) { m.openHelp() }, 0, 3, "abc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "abc")
			keys(m, "ctrl+x")
			tc.do(m, e)
			if got := opened(m, e); got != tc.want {
				t.Fatalf("%d runs, want %d", got, tc.want)
			}
			if tc.want == 1 && e.found[0] != tc.text+"\n" {
				t.Errorf("file %q", e.found[0])
			}
			if string(m.draft) != tc.text || tc.want == 0 && m.top() == modeInput && m.pos() != tc.pos {
				t.Errorf("draft %q at %d, want %q at %d", string(m.draft), m.pos(), tc.text, tc.pos)
			}
		})
	}
	// Esc keeps an edit, a reply and a list.
	m, _, _ := editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+x", "esc")
	if !m.editing() || m.top() != modeInput {
		t.Error("esc ended the edit")
	}
	m, _ = replyShell(Options{}, 100, 30)
	keys(m, "up", "r", "ctrl+x", "esc")
	if m.reply == nil {
		t.Error("esc dropped the reply")
	}
	m.Update(altKey('j')) // Esc then j, without a wait: the reply goes
	if m.reply != nil {
		t.Error("the reply stayed without a wait")
	}
	m, _ = replyShell(Options{}, 100, 30)
	keys(m, "up", "r", "ctrl+x")
	m.Update(altKey('j'))
	if m.reply == nil || string(m.draft) != "j" {
		t.Errorf("alt+j in the wait: reply %v, draft %q", m.reply, string(m.draft))
	}
	m, _ = compShell()
	keys(m, "/", "r", "e", "ctrl+x", "esc")
	if !m.compShown() {
		t.Error("esc closed the list")
	}
	m, _, _ = slashShell("x")
	keys(m, "ctrl+x", "esc")
	if m.slash == nil {
		t.Error("esc ended the command line")
	}
	// So does the Esc of an Alt key without a binding, whose key types.
	ed, _, _ := editShell(Options{}, 100, 30)
	editOnAda(ed)
	cp, _ := compShell()
	keys(cp, "/", "r", "e")
	sl, _, _ := slashShell("x")
	for name, m := range map[string]*Shell{"edit": ed, "list": cp, "command line": sl} {
		was, edit, line, list := string(m.draft), m.edit, m.slash, m.compShown()
		keys(m, "ctrl+x")
		m.Update(altKey('j'))
		if string(m.draft) != was+"j" || m.edit != edit || m.slash != line || name == "list" && (!list || m.comp.closed) {
			t.Errorf("%s: alt+j in the wait: draft %q, was %q, edit %v, line %v", name, string(m.draft), was, m.edit, m.slash)
		}
	}
	// After ten seconds Ctrl+E moves to the line's end.
	m, e, _ := inEditor(t, "abc")
	keys(m, "ctrl+a", "ctrl+x")
	*e.now = e.now.Add(noticeFor)
	keys(m, "ctrl+e")
	if atCursor(m) != "abc|" || len(e.paths) != 0 {
		t.Errorf("ctrl+e after ten seconds: %q, %d runs", atCursor(m), len(e.paths))
	}
	// Ctrl+C quits, and the wait is over.
	m, _, _ = inEditor(t, "abc")
	if cmd := keys(m, "ctrl+x", "ctrl+c"); !quits(cmd) || !m.editorWait.IsZero() {
		t.Errorf("ctrl+c in the wait: quits %v, wait %v", quits(cmd), m.editorWait)
	}
	// A click and the wheel do what they do without the wait.
	for name, act := range map[string]func(m *Shell){
		"click": func(m *Shell) { tapSideText(t, m, "ops") },
		"wheel": func(m *Shell) { feed(m, tea.MouseWheelMsg{X: 50, Y: 5, Button: tea.MouseWheelUp}) },
	} {
		m, _, _ := inEditor(t, "abc")
		plain, _, _ := inEditor(t, "abc")
		state := func(m *Shell) string { return badges(m) + " " + m.cur.id + " " + atCursor(m) }
		before := state(m)
		keys(m, "ctrl+x")
		act(m)
		act(plain)
		got, want := state(m), state(plain)
		if got != want || want == before || !m.editorWait.IsZero() {
			t.Errorf("%s in the wait: %q, want %q (before %q)", name, got, want, before)
		}
	}
}

// C3 (B2): the wait's words, whole or short, never cut. Beside WRITE the
// long ones still fit 44 columns; beside a reply's badge they do not.
func TestEditorKeyWords(t *testing.T) {
	const long, short = "Ctrl+X · then Ctrl+E for your editor", "Ctrl+E: editor"
	m, _, _ := inEditor(t, "abc")
	keys(m, "ctrl+x")
	wholeOnBar(t, m, long, short)
	if at := linePlain(m.status(100)); !strings.Contains(at, long) {
		t.Errorf("at 100: %q", at)
	}
	rp, _ := replyShell(Options{}, 100, 30)
	keys(rp, "up", "r", "ctrl+x")
	for name, m := range map[string]*Shell{"write at 43": m, "reply at 44": rp} {
		w := 44
		if name == "write at 43" {
			w = 43
		}
		if at := linePlain(m.status(w)); !strings.Contains(at, short) || strings.Contains(at, long[:20]) {
			t.Errorf("%s: %q", name, at)
		}
	}
}

// C4 (B3).
func TestEditorKeysElsewhere(t *testing.T) {
	for name, setup := range modeSetups() {
		if name == "input" || name == "popup" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			m, plain := setup(), setup()
			e := edShell(t, m)
			keys(m, "ctrl+x", "ctrl+e", "ctrl+g")
			if len(e.paths) != 0 {
				t.Errorf("an editor ran")
			}
			// What the keys do today: as a key with no binding does.
			keys(plain, "ctrl+q", "ctrl+q", "ctrl+q")
			if badges(m) != badges(plain) || string(m.draft) != string(plain.draft) {
				t.Errorf("stack %s draft %q, want %s %q", badges(m), string(m.draft), badges(plain), string(plain.draft))
			}
		})
	}
	// A question that any key but y answers no.
	for _, k := range []string{"ctrl+x", "ctrl+e", "ctrl+g"} {
		m, e, _ := inEditor(t, "abc")
		noes := 0
		m.ask(&confirmState{question: "really? y/N", anyNo: true, no: func() tea.Cmd { noes++; return nil }})
		keys(m, k)
		if noes != 1 || m.confirm != nil || len(e.paths) != 0 || !m.editorWait.IsZero() {
			t.Errorf("%s at an anyNo question: %d noes, open %v, %d runs", k, noes, m.confirm != nil, len(e.paths))
		}
	}
	m, e, _ := inEditor(t, "abc")
	keys(m, "ctrl+a", "ctrl+e")
	if m.pos() != 3 || len(e.paths) != 0 {
		t.Errorf("ctrl+e alone: cursor %d, %d runs", m.pos(), len(e.paths))
	}
	for _, code := range []rune{'x', 'g'} {
		alt := tea.KeyPressMsg{Code: code, Mod: tea.ModAlt | tea.ModCtrl}
		ed, _, _ := editShell(Options{}, 100, 30)
		editOnAda(ed)
		rp, _ := replyShell(Options{}, 100, 30)
		keys(rp, "up", "r")
		cp, _ := compShell()
		keys(cp, "/", "r", "e")
		for name, m := range map[string]*Shell{"edit": ed, "reply": rp, "list": cp} {
			e := edShell(t, m)
			m.Update(alt)
			if len(e.paths) != 0 || m.editorWait != (time.Time{}) || m.top() != modeInput {
				t.Errorf("%s %c: more than the Esc", name, code)
			}
			if name == "edit" && m.editing() || name == "reply" && m.reply != nil || name == "list" && m.compShown() {
				t.Errorf("%s %c: the Esc did nothing", name, code)
			}
		}
	}
}

// C5 (B4).
func TestDraftEditorCompletion(t *testing.T) {
	m, _ := compShell()
	e := edShell(t, m)
	keys(m, "/", "r", "e", "ctrl+x")
	if !m.compShown() {
		t.Fatal("ctrl+x closed the list")
	}
	keys(m, "ctrl+e")
	if m.compShown() || len(e.pending) != 1 {
		t.Fatalf("list shown %v, runs %d", m.compShown(), len(e.pending))
	}
	e.exit(nil)
	if m.compShown() {
		t.Error("the list opened on return")
	}
	for _, text := range []string{"hi @a", "/jo"} {
		m, _ := compShell()
		publish(m, client.NewPeopleIndexRooms(map[string][]client.Person{"general": {{UserID: "ada", Name: "Ada"}}}, nil))
		e := edShell(t, m)
		keys(m, "ctrl+g")
		e.ret(text + "\n")
		if string(m.draft) != text || m.compShown() {
			t.Errorf("%q: draft %q, list shown %v", text, string(m.draft), m.compShown())
		}
	}
}

// C6 (B5).
func TestDraftEditorReturn(t *testing.T) {
	m, e, s := inEditor(t, "hello")
	keys(m, "left", "left", "ctrl+g")
	e.ret("hello\nworld\n")
	if atCursor(m) != "hello\nworld|" || len(s.posts) != 0 || noteText(m) != "" {
		t.Errorf("%q, %d posts, bar %q", atCursor(m), len(s.posts), noteText(m))
	}
	undone(t, m, "hel|lo")
	if len(e.folders(t)) != 0 {
		t.Errorf("folders %v", e.folders(t))
	}
	steps := len(m.past.steps)
	keys(m, "left", "ctrl+g")
	at := atCursor(m)
	e.exit(nil)
	if atCursor(m) != at || len(m.past.steps) != steps || noteText(m) != "" {
		t.Errorf("unchanged: %q, %d steps, bar %q", atCursor(m), len(m.past.steps), noteText(m))
	}
}

// C7 (B6, B14): a status or a signal with changed text.
func TestDraftEditorFailedWithText(t *testing.T) {
	for _, tc := range []struct {
		name        string
		err         error
		long, short string
	}{
		{"status", errStatus1, "! Your editor (vi) exited with status 1 · Ctrl+Z takes its text back", "Ctrl+Z takes it back"},
		{"signal", signalled(t), "! Your editor (vi) was stopped · Ctrl+Z takes its text back", "Ctrl+Z takes it back"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "old")
			keys(m, "ctrl+g")
			e.save("new\n")
			e.exit(tc.err)
			if string(m.draft) != "new" {
				t.Fatalf("draft %q", string(m.draft))
			}
			wholeOnBar(t, m, tc.long, tc.short)
			undone(t, m, "old|")
		})
	}
	// The command line emptied: no Ctrl+Z.
	m, _, _ := slashShell("x")
	e := edShell(t, m)
	keys(m, "ctrl+g")
	e.save("\n")
	e.exit(errStatus1)
	if m.slash != nil || string(m.draft) != "x" {
		t.Fatalf("line %v, draft %q", m.slash, string(m.draft))
	}
	wholeOnBar(t, m, "! Your editor (vi) exited with status 1", "! editor: status 1")
	// Place gone and over the limit: B8's and B9's words alone.
	m, e, _ = inEditor(t, "old")
	keys(m, "ctrl+g", "x")
	e.save("new\n")
	e.exit(errStatus1)
	wholeOnBar(t, m, "your text did not go back in · Ctrl+Y puts it here", "Ctrl+Y puts your text in")
	m, e, _ = inEditor(t, "old")
	keys(m, "ctrl+g")
	e.save(strings.Repeat("a", maxDraft+1))
	e.exit(errStatus1)
	if !strings.HasPrefix(noteText(m), "! too long for the input") {
		t.Errorf("bar %q", noteText(m))
	}
}

// C8 (B7).
func TestDraftEditorCleans(t *testing.T) {
	thirty := strings.Repeat("line\n", 30)
	for _, tc := range []struct{ name, file, want string }{
		{"controls", "a\x1b[31mb\x07\u202ec\n", "a[31mbc"},
		{"crlf", "one\r\ntwo\r\n", "one\ntwo"},
		{"utf8", "a\xffb\n", "a�b"},
		{"tab", "a\tb\n", "a b"},
		{"one break dropped", "a\n\n", "a\n"},
		{"thirty lines", thirty, strings.TrimSuffix(thirty, "\n")},
		{"empty file", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "x")
			keys(m, "ctrl+g")
			e.ret(tc.file)
			if string(m.draft) != tc.want || m.confirm != nil {
				t.Errorf("draft %q, want %q", string(m.draft), tc.want)
			}
		})
	}
	m, _, _ := editShell(Options{}, 100, 30)
	e := edShell(t, m)
	editOnAda(m)
	keys(m, "ctrl+g")
	e.ret("a\tb\n")
	if string(m.draft) != "a\tb" {
		t.Errorf("edit: %q", string(m.draft))
	}
	m, _, _ = titleShell(Options{}, 100, 30)
	onBob(m)
	e = edShell(t, m)
	keys(m, "ctrl+g")
	e.ret("one\ntwo\n\nthree\n")
	if string(m.draft) != "one two three" {
		t.Errorf("title: %q", string(m.draft))
	}
	m, _, _ = slashShell("x")
	e = edShell(t, m)
	keys(m, "ctrl+g")
	e.ret("")
	if m.slash != nil || string(m.draft) != "x" || m.ranAt != (time.Time{}) {
		t.Errorf("command line: %v, draft %q", m.slash, string(m.draft))
	}
}

// C9 (B7, B9).
func FuzzDraftEditorText(f *testing.F) {
	for _, s := range []string{"", "a\n", "a\r\nb\t\x1b]0;t\x07", "\xff\u202e\u2028", hostile.All, "\n\n"} {
		f.Add(s, false, false)
		f.Add(s, true, false)
		f.Add(s, false, true)
	}
	f.Add(strings.Repeat("€", maxDraft), false, false)
	f.Add(strings.Repeat("a", maxDraft+1), false, false)
	f.Fuzz(func(t *testing.T, s string, keepTabs, title bool) {
		j := &draftJob{keepTabs: keepTabs && !title, title: title}
		// A file saved as it was written gives the same text, over any text
		// the input holds.
		text := j.comesBack([]byte(s))
		again := j.comesBack([]byte(string(text) + "\n"))
		if !slices.Equal(again, text) {
			t.Fatalf("%q came back as %q", string(text), string(again))
		}
		for _, r := range text {
			bad := unicode.IsControl(r) && r != '\n' && (r != '\t' || !j.keepTabs)
			if bad || title && r == '\n' || sanitize.Outgoing(string(r)) == "" && r != '\n' && r != '\t' {
				t.Fatalf("%U in %q", r, string(text))
			}
		}
		// What goes into the input is that text, within its limit.
		if in, ok := j.takes([]byte(s)); ok && (len(in) > maxDraft || !slices.Equal(in, text)) || !ok && len(text) <= maxDraft && len(s) <= draftFileBytes {
			t.Fatalf("taken %v: %d characters of %d bytes", ok, len(in), len(s))
		}
		b, err := readDraft(strings.NewReader(s), 0)
		if err != nil || len(b) > draftFileBytes+1 {
			t.Fatalf("read %d, %v", len(b), err)
		}
	})
}

// C10 (B8): the text's place is gone.
func TestDraftEditorPlaceGone(t *testing.T) {
	const long = notBackIn
	lost := func(t *testing.T, m *Shell, e *fakeEd) {
		t.Helper()
		in := atCursor(m)
		e.ret("changed\n")
		if atCursor(m) != in || noteText(m) != long || len(e.folders(t)) != 0 {
			t.Fatalf("input %q was %q, bar %q, folders %v", atCursor(m), in, noteText(m), e.folders(t))
		}
		m.toInput()
		keys(m, "ctrl+y")
		if !strings.Contains(string(m.draft), "changed") {
			t.Fatalf("ctrl+y: %q", string(m.draft))
		}
	}
	for name, do := range map[string]func(m *Shell){
		"a key changes the text": func(m *Shell) { keys(m, "!") },
		"a key sends the text":   func(m *Shell) { keys(m, "enter") },
		"the room goes": func(m *Shell) {
			feed(m, roomsLeave(0, "general"))
		},
		"the view moves by itself": func(m *Shell) { m.goTo(roomRef{0, "ops"}); m.settle(); upd(m) },
		"signed out":               func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}); keys(m, "ctrl+u") },
		"another user signed in": func(m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
			keys(m, "ctrl+u")
		},
		"a refused command's line comes back": func(m *Shell) {
			keys(m, "ctrl+u")
			feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101,
				Command: client.Command{RoomID: "general", Text: "/kick @bob"}, Err: nope}}}})
			if string(m.draft) != "/kick @bob" {
				t.Errorf("not put back: %q", string(m.draft))
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, e, _ := inEditor(t, "draft")
			keys(m, "ctrl+g")
			do(m)
			lost(t, m, e)
		})
	}
	t.Run("another user, the draft still there", func(t *testing.T) {
		m, e, _ := inEditor(t, "draft")
		keys(m, "ctrl+g")
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		e.ret("changed\n")
		if string(m.draft) != "changed" {
			t.Errorf("draft %q", string(m.draft))
		}
	})
	t.Run("the other room's draft stays", func(t *testing.T) {
		m, e, _ := inEditor(t, "draft")
		goRoom(m, roomRef{0, "ops"})
		keys(m, typed("for ops")...)
		goRoom(m, roomRef{0, "general"})
		keys(m, "ctrl+g")
		goRoom(m, roomRef{0, "ops"})
		e.ret("changed\n")
		if string(m.draft) != "for ops" || string(m.yank) != "changed" || noteText(m) != long {
			t.Errorf("draft %q, yank %q, bar %q", string(m.draft), string(m.yank), noteText(m))
		}
		goRoom(m, roomRef{0, "general"})
		if string(m.draft) != "draft" {
			t.Errorf("the parked draft %q", string(m.draft))
		}
	})
	t.Run("both drafts empty", func(t *testing.T) {
		m, e, _ := inEditor(t, "")
		keys(m, "ctrl+g", "ctrl+n")
		lost(t, m, e)
	})
	t.Run("no room, then a room", func(t *testing.T) {
		m := bareShell(Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, "ctrl+g")
		feed(m, roomsPut(0, client.Room{ID: "a", Title: "a"}))
		lost(t, m, e)
	})
	t.Run("a command line that ended", func(t *testing.T) {
		m, _, _ := slashShell("x")
		e := edShell(t, m)
		keys(m, "ctrl+g", "esc")
		lost(t, m, e)
	})
	t.Run("an edit that ended", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		e := edShell(t, m)
		editOnAda(m)
		keys(m, "ctrl+g", "esc")
		lost(t, m, e)
	})
	t.Run("a question of a room open to read", func(t *testing.T) {
		m, _, _, _ := joiningShell(t, Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, "h", "i", "ctrl+g", "enter")
		if m.confirm == nil {
			t.Fatal("no question")
		}
		e.ret("changed\n")
		if noteText(m) == long || string(m.draft) != "hi" {
			t.Fatalf("said under the question: %q, draft %q", noteText(m), string(m.draft))
		}
		step(m, settleTime)
		keys(m, "n")
		if noteText(m) != long || string(m.draft) != "hi" || string(m.yank) != "changed" {
			t.Fatalf("after the answer: %q, draft %q, yank %q", noteText(m), string(m.draft), string(m.yank))
		}
	})
	t.Run("y sends what was asked about", func(t *testing.T) {
		m, _, _, _ := joiningShell(t, Options{}, 100, 30)
		var sent []string
		m.send = func(_ int, p client.Post) (uint64, error) { sent = append(sent, p.Text); return 1, nil }
		e := edShell(t, m)
		keys(m, "h", "i", "ctrl+g", "enter")
		e.ret("changed\n")
		joinYes(m)
		if !slices.Equal(sent, []string{"hi"}) || noteText(m) != long {
			t.Fatalf("sent %q, bar %q", sent, noteText(m))
		}
	})
	t.Run("ctrl+k joins nothing to it", func(t *testing.T) {
		// The cursor is where the last deletion left it, so that without
		// the return this Ctrl+K joins it.
		m, e, _ := inEditor(t, "abcdef")
		keys(m, "left", "left", "left", "ctrl+g", "ctrl+u")
		e.ret("changed\n")
		keys(m, "ctrl+k")
		if string(m.yank) != "def" {
			t.Errorf("yank %q", string(m.yank))
		}
	})
	t.Run("unchanged says nothing", func(t *testing.T) {
		m, e, _ := inEditor(t, "abc")
		keys(m, "ctrl+a", "ctrl+k")
		keys(m, "d", "ctrl+g", "e")
		e.exit(nil)
		if string(m.yank) != "abc" || noteText(m) != "" {
			t.Errorf("yank %q, bar %q", string(m.yank), noteText(m))
		}
	})
}

// C11 (B5, B8): what keeps the text's place.
func TestDraftEditorOrders(t *testing.T) {
	for name, do := range map[string]func(m *Shell){
		"messages":           func(m *Shell) { keys(m, "esc") },
		"pgup":               func(m *Shell) { keys(m, "pgup") },
		"help":               func(m *Shell) { keys(m, "f1") },
		"history":            func(m *Shell) { keys(m, "ctrl+r") },
		"switcher":           func(m *Shell) { keys(m, "ctrl+o") },
		"away and back":      func(m *Shell) { keys(m, "ctrl+n"); keys(m, "ctrl+p") },
		"a message arrives":  func(m *Shell) { feed(m, replyView(m, adaRec, bobRec)) },
		"the room's renamed": func(m *Shell) { feed(m, roomsPut(0, client.Room{ID: "general", Title: "renamed"})) },
	} {
		t.Run(name, func(t *testing.T) {
			m, e, _ := inEditor(t, "draft")
			if k, ok := m.histKeyOf(m.cur); ok {
				m.history.add(k, "older", m.historyLimit())
			}
			keys(m, "ctrl+g")
			do(m)
			stack := badges(m)
			e.ret("changed\n")
			if string(m.draft) != "changed" || badges(m) != stack || noteText(m) != "" {
				t.Errorf("draft %q, stack %s (want %s), bar %q", string(m.draft), badges(m), stack, noteText(m))
			}
		})
	}
	t.Run("then the room goes", func(t *testing.T) {
		m, e, _ := inEditor(t, "draft")
		keys(m, "ctrl+g")
		e.ret("changed\n")
		feed(m, roomsLeave(0, "general"))
		if string(m.drafts[roomRef{0, "general"}].text.draft) != "changed" && string(m.draft) != "changed" {
			t.Error("the draft is not kept")
		}
	})
	t.Run("then the room of an edit goes", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		e := edShell(t, m)
		editOnAda(m)
		keys(m, "ctrl+g")
		e.ret("changed\n")
		if string(m.draft) != "changed" || !m.editing() {
			t.Fatalf("draft %q, editing %v", string(m.draft), m.editing())
		}
		feed(m, roomsLeave(0, m.cur.id))
		if m.edit != nil || !strings.Contains(noteText(m), "ended, not saved") {
			t.Errorf("edit %v, bar %q", m.edit, noteText(m))
		}
	})
	t.Run("then the command line ends", func(t *testing.T) {
		m, _, _ := slashShell("x")
		e := edShell(t, m)
		keys(m, "ctrl+g")
		e.ret("/nick bo\n")
		if m.slash == nil || string(m.draft) != "/nick bo" {
			t.Fatalf("line %v, draft %q", m.slash, string(m.draft))
		}
		feed(m, roomsLeave(0, m.cur.id))
		goRoom(m, roomRef{0, "ops"})
		if m.slash != nil || strings.Contains(string(m.draft), "/nick") {
			t.Errorf("line %v, draft %q", m.slash, string(m.draft))
		}
	})
	t.Run("a text then chosen from the history", func(t *testing.T) {
		m := histShellAt(Options{}, 100, 30, "older")
		e := edShell(t, m)
		keys(m, typed("draft")...)
		keys(m, "ctrl+g", "ctrl+r")
		e.ret("changed\n")
		step(m, discardWait) // B17
		keys(m, "enter")
		if string(m.draft) != "older" {
			t.Fatalf("draft %q, stack %s", string(m.draft), badges(m))
		}
		undone(t, m, "changed|", "draft|")
	})
	t.Run("the edited message deleted", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		e := edShell(t, m)
		editOnAda(m)
		keys(m, "ctrl+g")
		gone := adaRec
		gone.text = ""
		feed(m, replyView(m, gone, bobRec))
		e.ret("changed\n")
		if string(m.draft) != "changed" || !m.editing() {
			t.Errorf("draft %q, editing %v", string(m.draft), m.editing())
		}
	})
}

// C12 (B9).
func TestDraftEditorKeepsFile(t *testing.T) {
	// replace puts what mk makes in the file's place.
	replace := func(mk func(string, uint32) error) func(string) error {
		return func(p string) error { return errors.Join(os.Remove(p), mk(p, 0o700)) }
	}
	write := func(n int) func(string) error {
		return func(p string) error { return os.WriteFile(p, bytes.Repeat([]byte("a"), n), 0o600) }
	}
	for _, tc := range []struct {
		name  string
		make  func(path string) error
		words string
		short string
		stays bool
	}{
		{"over the limit", write(maxDraft + 1),
			"! too long for the input: kept in ", "! too long: quit shows its file", true},
		{"over the bytes", write(draftFileBytes + 100),
			"! too long for the input: kept in ", "! too long: quit shows its file", true},
		{"a folder", replace(func(p string, mode uint32) error { return os.Mkdir(p, os.FileMode(mode)) }),
			"! can't read the text back: ", "! can't read the text back", true},
		{"a named pipe", replace(syscall.Mkfifo), "! can't read the text back: ", "! can't read the text back", true},
		{"nothing", os.Remove, "! can't read the text back: ", "! can't read the text back", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "draft")
			keys(m, "ctrl+g")
			if err := tc.make(e.path()); err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { defer close(done); e.exit(nil) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("waited")
			}
			if string(m.draft) != "draft" || !strings.HasPrefix(noteText(m), tc.words) || shortNote(m) != tc.short {
				t.Fatalf("draft %q, bar %q / %q", string(m.draft), noteText(m), shortNote(m))
			}
			if !strings.Contains(linePlain(m.status(44)), tc.short) {
				t.Errorf("at 44: %q", linePlain(m.status(44)))
			}
			want := []string(nil)
			if tc.stays {
				want = []string{e.path()}
			}
			if got := m.endDraftFiles(); !slices.Equal(got, want) {
				t.Errorf("printed %q, want %q", got, want)
			}
			if !tc.stays && len(e.folders(t)) != 0 {
				t.Errorf("folders %v", e.folders(t))
			}
		})
	}
	big := strings.Repeat("€", 100_000)
	m, e, _ := inEditor(t, "")
	keys(m, "ctrl+g")
	e.ret(big + "\n")
	if string(m.draft) != big {
		t.Errorf("%d runes", len(m.draft))
	}
	r := &counted{r: strings.NewReader(strings.Repeat("a", draftFileBytes+1000))}
	if _, err := readDraft(r, 10); err != nil || r.n != draftFileBytes+1 {
		t.Errorf("read %d, %v", r.n, err)
	}
}

type counted struct {
	r io.Reader
	n int
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// C13 (B10; N107).
func TestN107_DraftEditorReadsNothing(t *testing.T) {
	for _, tc := range []struct {
		file    string
		changed bool
		before  []string // keys before the editor has the terminal (C32)
	}{{"changed\n", true, nil}, {"draft\n", false, nil}, {"changed\n", true, []string{"left"}}, {"draft\n", false, []string{"left", "f1", "esc"}}} {
		m, e, _ := inEditor(t, "draft")
		var reads []store.LogID
		m.readHook = func(_ int, _ string, id store.LogID, _ uint64) { reads = append(reads, id) }
		handed := hookTyping(m)
		recs := sixRecs()
		feed(m, serverMsg{0, viewIn("general", recs[:5]...)}, serverMsg{0, client.Unread{RoomID: "general", R: store.LogID(recs[4].id)}})
		keys(m, "ctrl+g")
		keys(m, tc.before...)
		handed()
		reads = nil
		feed(m, serverMsg{0, viewIn("general", recs...)}, serverMsg{0, client.Unread{RoomID: "general", R: store.LogID(recs[4].id), Count: 1}})
		m.following, m.moved = true, false
		e.ret(tc.file)
		if got := handed(); (len(got) > 0) != tc.changed || m.following == tc.changed || m.moved != tc.changed {
			t.Errorf("%q: typing %q, following %v, moved %v", tc.file, got, m.following, m.moved)
		}
		if len(reads) != 0 || m.inView() || !m.attended() {
			t.Errorf("%q: reads %v, in view %v", tc.file, reads, m.inView())
		}
		keys(m, "enter") // the editor's (B17): it reads nothing either
		if len(reads) != 0 {
			t.Errorf("%q: reads at a stray Return %v", tc.file, reads)
		}
		keys(m, "left")
		if len(reads) != 1 {
			t.Errorf("%q: reads after a key %v", tc.file, reads)
		}
		if tc.changed {
			m.following = false
			feed(m, roomsPut(0, client.Room{ID: "0", Title: "0"}))
			if m.cur.id != "general" || string(m.draft) != "changed" {
				t.Errorf("view %v, draft %q", m.cur, string(m.draft))
			}
		}
	}
}

// viewIn is viewOf for room.
func viewIn(room string, recs ...rec) client.RoomView {
	v := viewOf(recs...)
	v.RoomID = room
	return v
}

// C14 (B11).
func TestDraftEditorFile(t *testing.T) {
	m, e, _ := inEditor(t, "draft")
	e.tmp = filepath.Join(e.tmp, `a "b' c`)
	if err := os.Mkdir(e.tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", e.tmp)
	old := syscall.Umask(0o777)
	keys(m, "ctrl+g")
	syscall.Umask(old)
	dir := filepath.Dir(e.path())
	for p, want := range map[string]fs.FileMode{dir: 0o700, e.path(): 0o600} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", p, fi.Mode(), err)
		}
	}
	if filepath.Base(e.path()) != "draft.md" || e.sigint != 1 {
		t.Errorf("%s, sigint %d", e.path(), e.sigint)
	}
	if err := os.WriteFile(filepath.Join(dir, ".draft.md.swp"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.ret("changed\n")
	if len(e.folders(t)) != 0 || e.sigint != 0 || string(m.draft) != "changed" {
		t.Errorf("folders %v, sigint %d, draft %q", e.folders(t), e.sigint, string(m.draft))
	}
	for _, later := range []bool{false, true} {
		m, e, _ := inEditor(t, "draft")
		keys(m, "ctrl+g")
		e.exit(nil)
		if len(e.folders(t)) != 1 {
			t.Fatalf("folders %v", e.folders(t))
		}
		if later {
			e.save("saved later\n")
		}
		got := m.endDraftFiles()
		if later && (!slices.Equal(got, []string{e.path()}) || len(e.folders(t)) != 1) || !later && (got != nil || len(e.folders(t)) != 0) {
			t.Errorf("later %v: printed %q, folders %v", later, got, e.folders(t))
		}
	}
}

// C17 (B14): no folder can be made: no editor runs, and the bar says why.
func TestDraftEditorFileNoFolder(t *testing.T) {
	m, e, _ := inEditor(t, "draft")
	t.Setenv("TMPDIR", filepath.Join(e.tmp, "not there"))
	keys(m, "ctrl+g")
	if len(e.paths) != 0 || string(m.draft) != "draft" {
		t.Fatalf("ran %v", e.paths)
	}
	if !strings.HasPrefix(noteText(m), "! can't open the editor: ") || shortNote(m) != "! can't open the editor" {
		t.Errorf("bar %q / %q", noteText(m), shortNote(m))
	}
	for _, w := range []int{44, 100} {
		bar := linePlain(m.status(w))
		if !strings.Contains(bar, shortNote(m)) || strings.Contains(bar, shortNote(m)+":") && !strings.Contains(bar, noteText(m)) {
			t.Errorf("at %d, cut: %q", w, bar)
		}
	}
}

// C15 (B12).
func TestDraftEditorOnce(t *testing.T) {
	m, e, _ := inEditor(t, "draft")
	keys(m, "ctrl+g", "ctrl+g", "ctrl+x", "ctrl+e")
	if len(e.pending) != 1 || len(e.folders(t)) != 1 {
		t.Fatalf("%d runs, %v", len(e.pending), e.folders(t))
	}
	e.ret("draft\n")
	keys(m, "ctrl+g")
	if len(e.pending) != 1 || len(e.paths) != 2 {
		t.Errorf("no second run: %v", e.paths)
	}
}

// C16 (B13).
func TestDraftEditorEndsFirst(t *testing.T) {
	for _, changed := range []bool{true, false} {
		m, e, _ := inEditor(t, "draft")
		keys(m, "ctrl+g")
		if e.sigint != 1 {
			t.Fatal("SIGINT not ignored")
		}
		if changed {
			e.save("changed\n")
		}
		got := m.endDraftFiles() // no return was taken
		if changed && !slices.Equal(got, []string{e.path()}) || !changed && (got != nil || len(e.folders(t)) != 0) {
			t.Errorf("changed %v: printed %q, folders %v", changed, got, e.folders(t))
		}
	}
	// A return taken on the way out keeps the changed text, its place in the
	// input gone or not: the input goes with the program.
	for _, then := range [][]string{{"!"}, nil} {
		m, e, _ := inEditor(t, "draft")
		m.stopping = func() bool { return true }
		keys(m, "ctrl+g")
		keys(m, then...)
		e.ret("changed\n")
		if got := m.endDraftFiles(); !slices.Equal(got, []string{e.path()}) {
			t.Errorf("after %q: printed %q", then, got)
		}
	}
}

// C30 (B18): draft.md is gone: its folder stays, and is named, where
// something else is in it, and goes where nothing is.
func TestDraftEditorFileGone(t *testing.T) {
	for name, before := range map[string]func(e *fakeEd){
		"at the return":                 nil,
		"a kept file":                   func(e *fakeEd) { e.ret(strings.Repeat("a", maxDraft+1)) },
		"an editor that did not wait":   func(e *fakeEd) { e.exit(nil) },
		"a return that was never taken": func(*fakeEd) {},
	} {
		for _, other := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, another file %v", name, other), func(t *testing.T) {
				m, e, _ := inEditor(t, "draft")
				keys(m, "ctrl+g")
				if before != nil {
					before(e)
				}
				dir := filepath.Dir(e.path())
				if err := os.Remove(e.path()); err != nil {
					t.Fatal(err)
				}
				if other {
					if err := os.WriteFile(filepath.Join(dir, "part1.md"), []byte("part 1"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if before == nil {
					e.exit(nil)
					if got := len(e.folders(t)); (got == 1) != other || shortNote(m) != "! can't read the text back" {
						t.Errorf("at the return: %d folders, bar %q", got, noteText(m))
					}
				}
				want := []string(nil)
				if other {
					want = []string{dir}
				}
				if got := m.endDraftFiles(); !slices.Equal(got, want) || len(e.folders(t)) != len(want) {
					t.Errorf("printed %q, want %q; folders %v", got, want, e.folders(t))
				}
			})
		}
	}
}

const notBackIn = "your text did not go back in · Ctrl+Y puts it here"

// C27 (B16, B8): changed text and an end of apron-tui.
func TestDraftEditorQuitKeepsText(t *testing.T) {
	unsent := func(m *Shell) { feed(m, outboxOf(post(1, "a", client.Queued))) }
	pasted := func(m *Shell) { m.Update(tea.PasteMsg{Content: strings.Repeat("line\n", pasteAsk+1)}) }
	ask := func(c confirmState) func(m *Shell) {
		return func(m *Shell) {
			c.question = "q? y/N"
			c.yes, c.no = func() tea.Cmd { return nil }, func() tea.Cmd { return nil }
			m.ask(&c)
		}
	}
	for _, tc := range []struct {
		name string
		open func(m *Shell) // after Ctrl+G
		then []string       // after the return; the last key ends apron-tui, or not
		ends bool
	}{
		{"y", func(m *Shell) { unsent(m); keys(m, "ctrl+c") }, []string{"y"}, true},
		{"ctrl+c twice", func(m *Shell) { unsent(m); keys(m, "ctrl+c") }, []string{"ctrl+c"}, true},
		{"n", func(m *Shell) { unsent(m); keys(m, "ctrl+c") }, []string{"n"}, false},
		{"n, then a quit", func(m *Shell) { unsent(m); keys(m, "ctrl+c") }, []string{"n", "ctrl+c", "n"}, false},
		{"a paste's question", pasted, []string{"ctrl+c"}, true},
		{"a paste's question, unsent", func(m *Shell) { unsent(m); pasted(m) }, []string{"ctrl+c", "y"}, true},
		{"a question that settles", ask(confirmState{settle: true}), []string{"ctrl+c"}, true},
		{"a question any key answers no", ask(confirmState{anyNo: true}), []string{"ctrl+c"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "draft")
			keys(m, "ctrl+g")
			tc.open(m)
			if m.confirm == nil {
				t.Fatal("no question")
			}
			e.ret("changed\n")
			if len(e.folders(t)) != 1 || noteText(m) == notBackIn {
				t.Fatalf("under the question: folders %v, bar %q", e.folders(t), noteText(m))
			}
			if got := quits(keys(m, tc.then...)); got != tc.ends {
				t.Fatalf("ends %v, want %v", got, tc.ends)
			}
			upd(m) // an event before the program is gone
			want := []string(nil)
			if tc.ends {
				want = []string{e.path()}
			} else if noteText(m) != notBackIn && tc.name != "n, then a quit" || string(m.yank) != "changed" || len(e.folders(t)) != 0 {
				t.Errorf("bar %q, yank %q, folders %v", noteText(m), string(m.yank), e.folders(t))
			}
			if got := m.endDraftFiles(); !slices.Equal(got, want) || len(e.folders(t)) != len(want) {
				t.Errorf("printed %q, want %q", got, want)
			}
		})
	}
	// The end was asked for before the return: Ctrl+C with nothing unsent,
	// or a y; the return is taken after it, or never.
	for _, first := range [][]string{{"ctrl+c"}, {"ctrl+c", "y"}} {
		for _, file := range []string{"changed\n", "draft\n"} {
			for _, taken := range []bool{true, false} {
				m, e, _ := inEditor(t, "draft")
				keys(m, "ctrl+g")
				if len(first) > 1 {
					unsent(m)
				}
				if !quits(keys(m, first...)) {
					t.Fatalf("%v: no end", first)
				}
				e.save(file)
				if taken {
					e.exit(nil)
					upd(m)
				}
				want := []string(nil)
				if file == "changed\n" {
					want = []string{e.path()}
				}
				if got := m.endDraftFiles(); !slices.Equal(got, want) || len(e.folders(t)) != len(want) {
					t.Errorf("%v, %q, return taken %v: printed %q, folders %v", first, file, taken, got, e.folders(t))
				}
			}
		}
	}
	// Unchanged under a question: nothing is said, and no folder stays.
	m, e, _ := inEditor(t, "draft")
	keys(m, "ctrl+g")
	unsent(m)
	keys(m, "ctrl+c")
	e.exit(nil)
	keys(m, "y")
	if got := m.endDraftFiles(); got != nil || len(e.folders(t)) != 0 {
		t.Errorf("unchanged: printed %q, folders %v", got, e.folders(t))
	}
}

// C29 (B17).
func TestDraftEditorStrayReturn(t *testing.T) {
	for _, file := range []string{"changed\n", "draft\n"} {
		for _, ret := range []string{"enter", "ctrl+j"} {
			t.Run(strings.TrimSpace(file)+" "+ret, func(t *testing.T) {
				m, e, s := inEditor(t, "draft")
				keys(m, "ctrl+g")
				e.save(file)
				*e.now = e.now.Add(2 * quickEditor)
				back := e.pending[0](nil) // the terminal is back, the return on its way
				keys(m, ret)
				feed(m, back)
				keys(m, ret)
				*e.now = e.now.Add(discardWait - time.Millisecond)
				keys(m, ret)
				want := strings.TrimSpace(file)
				if len(s.posts) != 0 || string(m.draft) != want {
					t.Fatalf("sent %v, draft %q", s.posts, string(m.draft))
				}
				// Held down past the second.
				*e.now = e.now.Add(returnGap - time.Millisecond)
				keys(m, ret)
				if len(s.posts) != 0 || string(m.draft) != want {
					t.Fatalf("held: sent %v, draft %q", s.posts, string(m.draft))
				}
				*e.now = e.now.Add(returnGap)
				keys(m, "enter")
				if len(s.posts) != 1 || s.posts[0].Text != want {
					t.Errorf("a later Return: sent %v", s.posts)
				}
			})
		}
	}
	t.Run("held, the first repeat 660 ms after", func(t *testing.T) {
		m, e, s := inEditor(t, "draft")
		keys(m, "ctrl+g")
		e.ret("changed\n")
		*e.now = e.now.Add(660 * time.Millisecond)
		for range 20 { // past the second
			keys(m, "enter")
			*e.now = e.now.Add(90 * time.Millisecond)
		}
		if len(s.posts) != 0 || string(m.draft) != "changed" {
			t.Errorf("sent %v, draft %q", s.posts, string(m.draft))
		}
	})
	t.Run("a second after", func(t *testing.T) {
		m, e, s := inEditor(t, "draft")
		keys(m, "ctrl+g")
		e.ret("changed\n")
		*e.now = e.now.Add(discardWait)
		keys(m, "enter")
		if len(s.posts) != 1 {
			t.Errorf("sent %v", s.posts)
		}
	})
	t.Run("another key types", func(t *testing.T) {
		m, e, _ := inEditor(t, "draft")
		keys(m, "ctrl+g")
		e.ret("changed\n")
		keys(m, "!")
		if string(m.draft) != "changed!" {
			t.Errorf("draft %q", string(m.draft))
		}
	})
	t.Run("a question stays", func(t *testing.T) {
		m, _, _, _ := joiningShell(t, Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, "h", "i", "ctrl+g", "enter")
		step(m, settleTime)
		e.now = manual(m)
		e.ret("changed\n")
		keys(m, "enter")
		if m.confirm == nil {
			t.Error("the Return answered it")
		}
	})
}

// C31 (B19): an upload that failed and the editor's words wait for one
// question.
func TestDraftEditorUploadFails(t *testing.T) {
	const failed = "a.png was not sent: the session ended"
	start := func(t *testing.T) (*Shell, *fakeEd) {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, typed("draft")...)
		keys(m, "ctrl+g")
		m.ask(&confirmState{question: "q? y/N", yes: func() tea.Cmd { return nil }, no: func() tea.Cmd { return nil }})
		e.ret("changed\n")
		feed(m, uploadEnds(nil, uploadEnd("general", context.Canceled)))
		keys(m, "n")
		if noteText(m) != failed {
			t.Fatalf("bar %q", noteText(m))
		}
		upd(m)
		if noteText(m) != failed || len(e.folders(t)) != 1 {
			t.Fatalf("after an event: bar %q, folders %v", noteText(m), e.folders(t))
		}
		return m, e
	}
	for name, next := range map[string]func(m *Shell){
		"a key":              func(m *Shell) { keys(m, "left") },
		"a key that deletes": func(m *Shell) { keys(m, "ctrl+u") },
		"its time":           func(m *Shell) { feed(m, noticeTick{m.notice.at}) },
	} {
		t.Run(name, func(t *testing.T) {
			m, e := start(t)
			next(m)
			if noteText(m) != notBackIn || string(m.yank) != "changed" || len(e.folders(t)) != 0 {
				t.Errorf("bar %q, yank %q, folders %v", noteText(m), string(m.yank), e.folders(t))
			}
		})
	}
	t.Run("a quit", func(t *testing.T) {
		m, e := start(t)
		if !quits(keys(m, "ctrl+c")) {
			t.Fatal("no end")
		}
		if got := m.endDraftFiles(); !slices.Equal(got, []string{e.path()}) {
			t.Errorf("printed %q", got)
		}
	})
	// The next key opens another editor: the first one's words wait for its
	// return, and its file stays till they are said (B16).
	for name, second := range map[string]struct {
		before      []string // keys before the second editor has the terminal
		file        string
		yank, draft string
		said        bool // the first run's words were said, and its file went
	}{
		"its text has no place":  {[]string{"!"}, "second\n", "second", "draft!", false},
		"its text goes back in":  {nil, "second\n", "changed", "second", true},
		"its file was unchanged": {nil, "draft\n", "changed", "draft", true},
	} {
		t.Run("another editor, "+name, func(t *testing.T) {
			m, e := start(t)
			first := e.path()
			keys(m, "ctrl+g")
			if noteText(m) == notBackIn || len(e.folders(t)) != 2 {
				t.Errorf("before the second return: bar %q, folders %v", noteText(m), e.folders(t))
			}
			keys(m, second.before...)
			e.ret(second.file)
			if noteText(m) != notBackIn || string(m.yank) != second.yank || string(m.draft) != second.draft {
				t.Errorf("bar %q, yank %q, draft %q", noteText(m), string(m.yank), string(m.draft))
			}
			want := []string{first}
			if second.said {
				want = nil
			}
			if got := m.endDraftFiles(); !slices.Equal(got, want) || len(e.folders(t)) != len(want) {
				t.Errorf("printed %q, want %q; folders %v", got, want, e.folders(t))
			}
		})
	}
	t.Run("said before the return", func(t *testing.T) {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, typed("draft")...)
		keys(m, "ctrl+g", "!")
		feed(m, uploadEnds(nil, uploadEnd("general", context.Canceled)))
		e.ret("changed\n")
		if noteText(m) != failed {
			t.Errorf("bar %q", noteText(m))
		}
		keys(m, "left")
		if noteText(m) != notBackIn {
			t.Errorf("then %q", noteText(m))
		}
	})
}

// C28 (B13, B16): the caller ends the UI, as a SIGTERM does, while the
// editor runs. The return may be handled or not: the path is printed.
func TestRunShellEndsDuringDraftEditor(t *testing.T) {
	for range 3 {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		t.Setenv("TMPDIR", t.TempDir())
		dir := t.TempDir()
		ran, end := filepath.Join(dir, "ran"), filepath.Join(dir, "end")
		p, o := samplePrefs()
		p.Draft = func(path string) *exec.Cmd {
			return exec.Command("/bin/sh", "-c", `echo changed > "$1"; touch "$2"; while [ ! -e "$3" ]; do sleep 0.02; done`, "sh", path, ran, end)
		}
		var out lockedBuffer
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- RunShell(ctx, r, &out, []Server{{Address: "wss://home.example:8443/ws"}}, o) }()
		time.Sleep(200 * time.Millisecond) // the program reads its input
		if _, err := io.WriteString(w, "\x07"); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(ran); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the editor never ran")
			}
		}
		cancel()
		if err := os.WriteFile(end, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("RunShell: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("RunShell did not return")
		}
		if n := strings.Count(out.String(), "apron-tui: the text from your editor is in "); n != 1 {
			t.Errorf("%d lines printed", n)
		}
	}
}

// C16: RunShell prints a line for each file kept, on the way out.
func TestDraftEditorPrintsOnExit(t *testing.T) {
	m, e, _ := inEditor(t, "draft")
	keys(m, "ctrl+g")
	e.save("changed\n")
	var b bytes.Buffer
	printDraftFiles(&b, m.endDraftFiles())
	if want := "apron-tui: the text from your editor is in " + e.path() + "\n"; b.String() != want {
		t.Errorf("%q, want %q", b.String(), want)
	}
}

// C16 (B9): the path is printed before Restored, after which a signal may
// kill a shutdown that a session stalls. Runs the real RunShell on a pipe.
func TestRunShellPrintsDraftFilesFirst(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	t.Setenv("TMPDIR", t.TempDir())
	ran := filepath.Join(t.TempDir(), "ran")
	p, o := samplePrefs()
	p.Draft = func(path string) *exec.Cmd {
		return exec.Command("/bin/sh", "-c", `head -c "$3" /dev/zero | tr '\0' a > "$1"; touch "$2"`, "sh", path, ran, strconv.Itoa(maxDraft+1))
	}
	const line = "apron-tui: the text from your editor is in "
	var out lockedBuffer
	printed := false
	restored := func() { printed = strings.Contains(out.String(), line) }
	o.Restored = &restored
	done := make(chan error, 1)
	go func() { done <- RunShell(t.Context(), r, &out, []Server{{Address: "wss://home.example:8443/ws"}}, o) }()
	time.Sleep(200 * time.Millisecond) // the program reads its input
	if _, err := io.WriteString(w, "\x07"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(ran); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the editor never ran")
		}
	}
	if _, err := io.WriteString(w, "\x03"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("RunShell: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("RunShell did not return")
	}
	if !printed || strings.Count(out.String(), line) != 1 {
		t.Errorf("printed before Restored %v, %d lines", printed, strings.Count(out.String(), line))
	}
}

// C17 (B14).
func TestDraftEditorFails(t *testing.T) {
	status127 := exec.Command("/bin/sh", "-c", "exit 127").Run()
	for _, tc := range []struct {
		name        string
		err         error
		quick       bool
		long, short string
		folders     int
	}{
		{"not found", status127, false, "! Your editor (vi) was not found: set $VISUAL or $EDITOR", "! no editor: set $EDITOR", 0},
		{"status", errStatus1, false, "! Your editor (vi) exited with status 1: nothing changed", "! editor: status 1", 0},
		{"signal", signalled(t), false, "! Your editor (vi) was stopped: nothing changed", "! editor stopped", 0},
		{"quick", nil, true, `! Your editor (vi) returned at once: it must wait, as "code -w" does`, "! the editor did not wait", 1},
		{"did not run", errors.New("no tty"), false, "! Your editor (vi) did not run, or the terminal could not be restored: no tty", "! the editor did not run", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, e, _ := inEditor(t, "draft")
			keys(m, "ctrl+g")
			if tc.quick {
				feed(m, e.pending[0](tc.err))
			} else {
				e.exit(tc.err)
			}
			if string(m.draft) != "draft" || len(e.folders(t)) != tc.folders {
				t.Errorf("draft %q, folders %v", string(m.draft), e.folders(t))
			}
			wholeOnBar(t, m, tc.long, tc.short)
		})
	}
	m, e, _ := inEditor(t, "draft")
	keys(m, "ctrl+g")
	e.save("changed\n")
	e.exit(errors.New("no tty"))
	if string(m.draft) != "changed" {
		t.Errorf("draft %q", string(m.draft))
	}
	wholeOnBar(t, m, "! the terminal could not be restored after your editor: no tty", "! terminal not restored")
}

// C19 (S-M11; B7).
func TestDraftEditorHostile(t *testing.T) {
	m, _, _ := editShell(Options{UpEditsLast: true}, 100, 30,
		rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "a" + hostile.All + "END"})
	e := edShell(t, m)
	plain := screen(mouseShell(Options{}, 100, 30))
	check := func(step string) {
		t.Helper()
		hostile.Check(t, step, screen(m), hostile.Styles(plain))
	}
	keys(m, "up")
	keys(m, "ctrl+g")
	e.ret(e.found[0] + "more\n")
	m.notice = nil
	check("back in the edit")
	keys(m, "ctrl+g")
	e.ret("x" + hostile.All + "y\n")
	check("saved in the editor")
	m.opts.Prefs.Editor = "vi" + hostile.All
	keys(m, "ctrl+g")
	e.exit(errStatus1)
	check("the editor's name")
	keys(m, "ctrl+g")
	e.exit(errors.New("why " + hostile.All))
	check("an error's text")
}

// C10, C11 (B5, B8): a command that waits, or looks at its file, with its
// line in the input.
func TestDraftEditorWaitingLine(t *testing.T) {
	join := func(t *testing.T) (*Shell, *fakeEd) {
		m, _, _ := joinShell(Options{}, 100, 30)
		e := edShell(t, m)
		joinLineRun(m, "/join zed")
		askBegins(m)
		keys(m, "ctrl+g")
		return m, e
	}
	zed := listing(0, client.NotJoinedRoom{ID: "zed", Title: "zed", Members: 1})
	t.Run("the join's answer first", func(t *testing.T) {
		m, e := join(t)
		feed(m, zed)
		if len(m.draft) != 0 {
			t.Fatalf("line %q", string(m.draft))
		}
		e.ret("/join other\n")
		if len(m.draft) != 0 || string(m.yank) != "/join other" {
			t.Errorf("draft %q, yank %q", string(m.draft), string(m.yank))
		}
	})
	t.Run("the return first", func(t *testing.T) {
		m, e := join(t)
		e.ret("/join other\n")
		feed(m, zed)
		if string(m.draft) != "/join other" {
			t.Errorf("draft %q", string(m.draft))
		}
	})
	upload := func(t *testing.T) (*Shell, *fakeEd, tea.Cmd) {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		e := edShell(t, m)
		m.draft = []rune("/upload a.png")
		m.setPos(len(m.draft))
		m.comp.closed = true
		cmd := keys(m, "enter")
		keys(m, "ctrl+g")
		return m, e, cmd
	}
	t.Run("the upload's question", func(t *testing.T) {
		m, e, cmd := upload(t)
		lookDone(t, m, cmd)
		if m.confirm == nil {
			t.Fatal("no question")
		}
		e.ret("changed\n")
		if string(m.draft) != "/upload a.png" || m.confirm == nil {
			t.Fatalf("draft %q", string(m.draft))
		}
		step(m, settleTime)
		keys(m, "n")
		if string(m.yank) != "changed" || !strings.HasPrefix(noteText(m), "your text did not go back in") {
			t.Errorf("yank %q, bar %q", string(m.yank), noteText(m))
		}
	})
	t.Run("the upload's line changed", func(t *testing.T) {
		m, e, cmd := upload(t)
		e.ret("/upload notes.txt\n")
		lookDone(t, m, cmd)
		if m.confirm != nil || string(m.draft) != "/upload notes.txt" {
			t.Errorf("confirm %v, draft %q", m.confirm, string(m.draft))
		}
	})
	t.Run("a reply's message deleted", func(t *testing.T) {
		m, _ := replyShell(Options{}, 100, 30)
		e := edShell(t, m)
		keys(m, "up", "r", "o", "k", "ctrl+g")
		gone := bobRec
		gone.text = ""
		feed(m, replyView(m, adaRec, gone))
		e.ret("changed\n")
		if string(m.draft) != "changed" {
			t.Errorf("draft %q", string(m.draft))
		}
	})
}

// N207: an emptied file whose text's place is gone leaves what Ctrl+Y holds,
// and says nothing.
func TestN207_EmptiedTextNowhereToGo(t *testing.T) {
	m, e, _ := inEditor(t, "abc")
	keys(m, "ctrl+a", "ctrl+k")
	keys(m, "d", "ctrl+g", "e")
	e.ret("\n")
	if string(m.yank) != "abc" || string(m.draft) != "de" || noteText(m) != "" || len(e.folders(t)) != 0 {
		t.Errorf("yank %q, draft %q, bar %q", string(m.yank), string(m.draft), noteText(m))
	}
}
