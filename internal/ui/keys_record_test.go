package ui

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
)

// recorder drives a recordModel without a program: it sends messages and
// fires the model's pending wait itself.
type recorder struct {
	t *testing.T
	m *recordModel
}

func newRecorder(t *testing.T, skip ...string) *recorder {
	m := newRecordModel(newClock().now, "Test Term", "xterm-256color", skip)
	if m.Init() == nil {
		t.Fatal("Init returns no command")
	}
	return &recorder{t: t, m: m}
}

func (r *recorder) send(msg tea.Msg) tea.Cmd { _, cmd := r.m.Update(msg); return cmd }

// fire ends the current wait, as its tick would.
func (r *recorder) fire(kind recWait) tea.Cmd { return r.send(recTick{gen: r.m.gen, kind: kind}) }

func (r *recorder) start(startup string) {
	if startup != "" {
		r.send(rawMsg(startup))
	}
	r.send(tea.KeyboardEnhancementsMsg{Flags: 1})
	r.fire(waitStartup)
}

// press sends one step's bytes in one read and lets its wait run out.
func (r *recorder) press(b string) tea.Cmd {
	if r.send(rawMsg(b)) == nil {
		r.t.Fatalf("no wait after %q", b)
	}
	return r.fire(waitQuiet)
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// TestRecordReplaysRex feeds the rex recording's bytes through the model,
// step by step: the model must produce the same recording.
func TestRecordReplaysRex(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "terminals", "rex-send-key.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := ParseRecording(data)
	if err != nil {
		t.Fatal(err)
	}
	var skip []string
	for _, s := range keySteps {
		if _, ok := want.Steps[s.id]; !ok {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.m.rec.Terminal, r.m.rec.Term = want.Terminal, want.Term
	r.start(string(want.Startup))
	var last tea.Cmd
	for _, s := range keySteps {
		if st, ok := want.Steps[s.id]; ok {
			if st.missing {
				last = r.fire(waitFirst)
			} else {
				last = r.press(string(st.bytes))
			}
		}
	}
	if !isQuit(last) {
		t.Error("the last step does not quit")
	}
	got := r.m.rec
	got.Recorded, got.Version = want.Recorded, want.Version
	if !bytes.Equal(got.Marshal(), want.Marshal()) {
		t.Errorf("recording differs:\n%s\n---\n%s", got.Marshal(), want.Marshal())
	}
}

func TestRecordMissingAndStaleTick(t *testing.T) {
	r := newRecorder(t)
	r.start("")
	stale := r.m.gen
	r.send(rawMsg("j")) // Return step: "j" is not Return, so it waits for quiet
	if r.m.step != 0 {
		t.Fatal("a wrong key ended the step at once")
	}
	r.send(recTick{gen: stale, kind: waitFirst}) // the earlier wait: ignored
	if r.m.step != 0 {
		t.Fatal("a stale tick ended the step")
	}
	r.fire(waitQuiet)
	if st := r.m.rec.Steps["enter"]; string(st.bytes) != "j" {
		t.Errorf("enter step = %+v", st)
	}
	r.fire(waitFirst) // nothing for Tab
	if st := r.m.rec.Steps["tab"]; !st.missing {
		t.Errorf("tab step = %+v, want missing", st)
	}
}

func TestRecordCtrlC(t *testing.T) {
	r := newRecorder(t)
	r.start("")
	if !isQuit(r.send(rawMsg("\x03"))) || !r.m.aborted {
		t.Fatal("Ctrl+C at the Return step does not abort")
	}
	r = newRecorder(t)
	r.start("")
	r.send(rawMsg("\x1b[99;5u")) // kitty Ctrl+C aborts too
	if !r.m.aborted {
		t.Fatal("kitty Ctrl+C does not abort")
	}

	// At the Ctrl+C step it is recorded.
	var skip []string
	for _, s := range keySteps {
		if s.id != "ctrl+c" {
			skip = append(skip, s.id)
		}
	}
	r = newRecorder(t, skip...)
	r.start("")
	if isQuit(r.send(rawMsg("\x03"))) || r.m.aborted {
		t.Fatal("Ctrl+C at its own step aborts")
	}
	if !isQuit(r.fire(waitGrace)) {
		t.Error("the only step done, but no quit")
	}
	if st := r.m.rec.Steps["ctrl+c"]; string(st.bytes) != "\x03" {
		t.Errorf("ctrl+c step = %+v", st)
	}

	if !isQuit(newRecorder(t).send(tea.InterruptMsg{})) {
		t.Error("an interrupt does not quit")
	}
}

func TestRecordPasteMasked(t *testing.T) {
	var skip []string
	for _, s := range keySteps {
		if s.id != "paste" {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.start("")
	r.send(rawMsg("\x1b[200~my password\r\n"))
	r.send(rawMsg("hunter2\x1b[201~"))
	r.fire(waitGrace)
	got := string(r.m.rec.Steps["paste"].bytes)
	if want := "\x1b[200~xxxxxxxxxxx\r\nxxxxxxx\x1b[201~"; got != want {
		t.Errorf("paste saved as %q, want %q", got, want)
	}
}

func TestRecordFocusWaitsForBoth(t *testing.T) {
	var skip []string
	for _, s := range keySteps {
		if s.id != "focus" {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.start("")
	if got := r.m.firstWait(); got != focusWait {
		t.Errorf("focus waits %v for the first byte, want %v", got, focusWait)
	}
	r.send(rawMsg("\x1b[O"))
	if len(r.m.rec.Steps) != 0 {
		t.Fatal("focus out alone ended the step")
	}
	r.send(rawMsg("\x1b[I"))
	r.fire(waitGrace)
	focus, _ := stepByID("focus")
	if got := judge(focus, r.m.rec.Steps["focus"], true, ""); got.state != stateOK {
		t.Errorf("focus step %+v", r.m.rec.Steps["focus"])
	}
}

func TestRecordSkipAll(t *testing.T) {
	r := newRecorder(t, StepIDs()...)
	if !isQuit(r.fire(waitStartup)) {
		t.Error("nothing to record, but no quit after the start")
	}
	if len(r.m.rec.Steps) != 0 {
		t.Error("skipped steps were recorded")
	}
}

func TestRecordView(t *testing.T) {
	r := newRecorder(t)
	r.send(tea.WindowSizeMsg{Width: 60, Height: 12})
	r.start("\x1b[?1u")
	r.press("\r")
	r.press("\x1b[Z") // Tab arrived as Shift+Tab
	r.fire(waitFirst) // Esc: nothing
	r.send(rawMsg("\x1b["))
	v := r.m.View()
	golden.RequireEqual(t, v.Content)
	if !v.AltScreen || !v.ReportFocus || v.MouseMode != tea.MouseModeCellMotion {
		t.Errorf("view modes: %+v", v)
	}
	if got := string(r.m.rec.Startup); got != "\x1b[?1u" {
		t.Errorf("startup %q", got)
	}
}

// TestRecordStrayInput: input of another kind does not end a key step or
// shift the script (code and spec review).
func TestRecordStrayInput(t *testing.T) {
	r := newRecorder(t)
	r.start("")
	// At the Return step: a late reply, a focus report, a click, a paste.
	for _, b := range []string{"\x1b[?2026;2$y", "\x1b[I", "\x1b[<0;3;4M\x1b[<0;3;4m", "\x1b[200~secret\x1b[201~"} {
		if cmd := r.send(rawMsg(b)); cmd != nil {
			t.Errorf("%q armed a wait at a key step", b)
		}
	}
	if len(r.m.buf) != 0 {
		t.Errorf("stray input kept: %q", r.m.buf)
	}
	if got := string(r.m.rec.Startup); got != "\x1b[?2026;2$y" {
		t.Errorf("startup %q, want the late reply only", got)
	}
	r.press("\r")
	if st := r.m.rec.Steps["enter"]; string(st.bytes) != "\r" {
		t.Errorf("enter = %q", st.bytes)
	}
	if bytes.Contains(r.m.rec.Marshal(), []byte("secret")) {
		t.Error("a paste at a key step was saved")
	}
}

// TestRecordSlowTyping: a pause in the middle of a typing step does not
// end it while the text so far is a prefix of the wanted text.
func TestRecordSlowTyping(t *testing.T) {
	var skip []string
	for _, s := range keySteps {
		if s.id != "text" {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.start("")
	r.send(rawMsg("1jkg"))
	r.send(rawMsg("G"))
	r.send(rawMsg("?"))
	r.send(rawMsg("+"))
	r.fire(waitGrace)
	if st := r.m.rec.Steps["text"]; string(st.bytes) != "1jkgG?+" {
		t.Errorf("text = %q", st.bytes)
	}
}

// TestRecordWheelMomentum: wheel events after the wheel step do not reach
// the click step, and the wheel step ends only once they stop.
func TestRecordWheelMomentum(t *testing.T) {
	var skip []string
	for _, s := range keySteps {
		if s.id != "wheel" && s.id != "click" {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.start("")
	r.send(rawMsg("\x1b[<65;3;4M"))
	if r.m.current().id != "wheel" {
		t.Fatal("the wheel step ended on its first event")
	}
	r.fire(waitQuiet)
	if r.send(rawMsg("\x1b[<65;3;4M\x1b[<65;3;4M")) != nil || len(r.m.buf) != 0 {
		t.Error("wheel momentum reached the click step")
	}
	r.send(rawMsg("\x1b[<0;3;4M\x1b[<0;3;4m"))
	if !isQuit(r.fire(waitGrace)) {
		t.Error("no quit after the last step")
	}
	if got := judge(keySteps[len(keySteps)-1], r.m.rec.Steps["click"], true, ""); got.state != stateOK {
		t.Errorf("click = %q", r.m.rec.Steps["click"].bytes)
	}
}

func TestRecordCtrlCAtStart(t *testing.T) {
	r := newRecorder(t)
	if !isQuit(r.send(rawMsg("\x03"))) || !r.m.aborted {
		t.Error("Ctrl+C while starting does not abort")
	}
	if len(r.m.rec.Startup) != 0 {
		t.Errorf("Ctrl+C saved in startup: %q", r.m.rec.Startup)
	}
}

func TestRecordUnknownSkip(t *testing.T) {
	_, err := RunKeysRecord(t.Context(), os.Stdin, &bytes.Buffer{}, "T", "xterm", []string{"nope"})
	if !errors.Is(err, ErrUnknownStep) {
		t.Errorf("err = %v, want ErrUnknownStep", err)
	}
}

func TestRecordViewStarting(t *testing.T) {
	r := newRecorder(t)
	r.send(tea.WindowSizeMsg{Width: 60, Height: 8})
	golden.RequireEqual(t, r.m.View().Content)
}

func TestRecordViewWaiting(t *testing.T) {
	r := newRecorder(t)
	r.send(tea.WindowSizeMsg{Width: 60, Height: 8})
	r.start("")
	golden.RequireEqual(t, r.m.View().Content)
}

func TestRecordViewDone(t *testing.T) {
	var skip []string
	for _, s := range keySteps {
		if s.id != "enter" {
			skip = append(skip, s.id)
		}
	}
	r := newRecorder(t, skip...)
	r.send(tea.WindowSizeMsg{Width: 60, Height: 8})
	r.start("")
	r.press("\r")
	golden.RequireEqual(t, r.m.View().Content)
}

// TestRecordPasteWaits: the paste step gives time to find something to copy
// (the start screen asks to copy it before), and switching windows to copy
// does not end it.
func TestRecordPasteWaits(t *testing.T) {
	r := newRecorder(t, slices.DeleteFunc(StepIDs(), func(id string) bool { return id == "paste" })...)
	r.send(tea.WindowSizeMsg{Width: 80, Height: 10})
	r.start("")
	if got := r.m.firstWait(); got != pasteWait {
		t.Errorf("paste waits %v, want %v", got, pasteWait)
	}
	if !strings.Contains(r.m.View().Content, "copy two lines") {
		t.Error("the screen does not say to copy text first")
	}
	if r.send(rawMsg("\x1b[O")) != nil || r.send(rawMsg("\x1b[I")) != nil {
		t.Error("switching away to copy armed a wait")
	}
}

// TestRecordRepeatsNotSaved: wheel momentum after the first wheel event is
// absorbed but not saved (a Ghostty trackpad sent 31 KB).
func TestRecordRepeatsNotSaved(t *testing.T) {
	r := newRecorder(t, slices.DeleteFunc(StepIDs(), func(id string) bool { return id == "wheel" })...)
	r.start("")
	ev := "\x1b[<65;47;36M"
	r.send(rawMsg(ev))
	if r.send(rawMsg(strings.Repeat(ev, 500))) == nil {
		t.Error("momentum did not extend the wait")
	}
	r.fire(waitQuiet)
	if got := string(r.m.rec.Steps["wheel"].bytes); got != ev {
		t.Errorf("wheel saved %d bytes, want the first event only", len(got))
	}
}

func onlyStep(id string) []string {
	return slices.DeleteFunc(StepIDs(), func(s string) bool { return s == id })
}

// TestRecordTypingProgress: a typing step shows what was typed and the
// next key, so a skipped key shows at once.
func TestRecordTypingProgress(t *testing.T) {
	r := newRecorder(t, onlyStep("text")...)
	r.send(tea.WindowSizeMsg{Width: 80, Height: 10})
	r.start("")
	if v := r.m.View().Content; !strings.Contains(v, "next: 1") {
		t.Errorf("no next key before typing:\n%s", v)
	}
	r.send(rawMsg("1jkgG"))
	if v := r.m.View().Content; !strings.Contains(v, "typed: 1 j k g G · next: ?") {
		t.Errorf("progress not shown:\n%s", v)
	}
	r.send(rawMsg("+"))
	if v := r.m.View().Content; !strings.Contains(v, "expected ?") || !strings.Contains(v, "Backspace") {
		t.Errorf("wrong key not shown:\n%s", v)
	}
}

// TestRecordTypingBackspace: after a wrong key, Backspace starts the
// typing step over, and only the second try is saved.
func TestRecordTypingBackspace(t *testing.T) {
	for _, bs := range []string{"\x7f", "\x08", "\x1b[127u"} {
		r := newRecorder(t, onlyStep("text")...)
		r.start("")
		r.send(rawMsg("1jkgG+"))
		if r.send(rawMsg(bs)) == nil {
			t.Fatalf("%q: no wait after Backspace", bs)
		}
		if len(r.m.buf) != 0 || len(r.m.rec.Steps) != 0 {
			t.Fatalf("%q: Backspace did not start over: buf %q", bs, r.m.buf)
		}
		r.send(rawMsg("1jkgG?+"))
		r.fire(waitGrace)
		if got := string(r.m.rec.Steps["text"].bytes); got != "1jkgG?+" {
			t.Errorf("%q: text saved as %q", bs, got)
		}
	}
}

func TestTypingProgress(t *testing.T) {
	for _, c := range []struct {
		typed []string
		want  string
	}{
		{nil, "typed: nothing yet · next: a · then: b c"},
		{[]string{"a"}, "typed: a · next: b · then: c"},
		{[]string{"a", "b"}, "typed: a b · next: c"},
		{[]string{"a", "b", "c"}, "typed: a b c ✓"},
		{[]string{"a", "c"}, "typed: a c · expected b where you typed c · Backspace starts this step over"},
		{[]string{"a", "b", "c", "d"}, "typed: a b c d · expected nothing more where you typed d · Backspace starts this step over"},
	} {
		if got := typingProgress("abc", c.typed); got != c.want {
			t.Errorf("%q: %q, want %q", c.typed, got, c.want)
		}
	}
}
