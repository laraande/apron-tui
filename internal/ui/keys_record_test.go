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

// TestRecordReplays feeds each recording's bytes through the model, step
// by step: the model must produce the same recording. A recording with
// steps that are not as expected is saved from the review with s.
func TestRecordReplays(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "terminals", "*.txt"))
	if len(files) == 0 {
		t.Fatal("no recordings")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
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
			r.m.rec.Enhancements = want.Enhancements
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
			if r.m.reviewing {
				last = r.send(tea.KeyPressMsg{Code: 's', Text: "s"})
			}
			if !isQuit(last) || !r.m.done {
				t.Error("the last step does not end the recording")
			}
			got := r.m.rec
			got.Recorded, got.Version = want.Recorded, want.Version
			if !bytes.Equal(got.Marshal(), want.Marshal()) {
				t.Errorf("recording differs:\n%s\n---\n%s", got.Marshal(), want.Marshal())
			}
		})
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

// TestRecordTypingProgress: a typing step shows the next key in a slot
// that stays in place, and the text in a fixed row.
func TestRecordTypingProgress(t *testing.T) {
	r := newRecorder(t, onlyStep("text")...)
	r.send(tea.WindowSizeMsg{Width: 80, Height: 12})
	r.start("")
	if v := plain(r.m.View().Content); !strings.Contains(v, "Next ▐ 1 ▌") || !strings.Contains(v, "1 j k g G ? +") {
		t.Errorf("no next key before typing:\n%s", v)
	}
	r.send(rawMsg("1jkgG"))
	v := r.m.View().Content
	if !strings.Contains(plain(v), "Next ▐ ? ▌") {
		t.Errorf("next key not shown:\n%s", plain(v))
	}
	if !strings.Contains(v, "\x1b[1;7m ? \x1b[m") {
		t.Errorf("next key not bold and reversed:\n%q", v)
	}
	r.send(rawMsg("+"))
	if v := plain(r.m.View().Content); !strings.Contains(v, "Next ▐ Backspace ▌") || !strings.Contains(v, "expected ?, got +") {
		t.Errorf("wrong key not shown:\n%s", v)
	}
}

// plain drops the SGR sequences of a view.
func plain(v string) string {
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == 0x1b {
			for i < len(v) && v[i] != 'm' {
				i++
			}
			continue
		}
		b.WriteByte(v[i])
	}
	return b.String()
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

// TestRecordBack: Ctrl+B goes back one step and records it again.
func TestRecordBack(t *testing.T) {
	for _, ctrlB := range []string{"\x02", "\x1b[98;5u"} {
		r := newRecorder(t, slices.DeleteFunc(StepIDs(), func(id string) bool { return id == "enter" || id == "tab" })...)
		r.start("")
		if r.send(rawMsg(ctrlB)) == nil || r.m.current().id != "enter" || len(r.m.buf) != 0 {
			t.Fatalf("%q at the first step: step %s, buf %q", ctrlB, r.m.current().id, r.m.buf)
		}
		r.press("j") // a typo at the Return step
		if r.m.current().id != "tab" {
			t.Fatalf("at %s, want tab", r.m.current().id)
		}
		if r.send(rawMsg(ctrlB)) == nil {
			t.Fatalf("%q: no wait after going back", ctrlB)
		}
		if r.m.current().id != "enter" || len(r.m.rec.Steps) != 0 || len(r.m.results) != 0 {
			t.Fatalf("%q: not back at enter: step %s, steps %v, results %v", ctrlB, r.m.current().id, r.m.rec.Steps, r.m.results)
		}
		r.press("\r")
		if !isQuit(r.press("\t")) {
			t.Fatalf("%q: no quit after the last step", ctrlB)
		}
		if string(r.m.rec.Steps["enter"].bytes) != "\r" || !r.m.done {
			t.Errorf("%q: enter = %q, done %v", ctrlB, r.m.rec.Steps["enter"].bytes, r.m.done)
		}
	}
}

// TestRecordReview: steps that are not as expected are listed at the end;
// the marked ones are recorded again, s saves as it is.
func TestRecordReview(t *testing.T) {
	r := newRecorder(t, slices.DeleteFunc(StepIDs(), func(id string) bool { return id == "f1" || id == "pgup" })...)
	r.send(tea.WindowSizeMsg{Width: 60, Height: 14})
	r.start("")
	r.press("1")             // F1 step: a typo
	cmd := r.press("\x1bOP") // F1 arrives at the Page Up step
	if isQuit(cmd) || !r.m.reviewing {
		t.Fatal("no review after two wrong steps")
	}
	golden.RequireEqual(t, []byte(r.m.View().Content))
	r.send(tea.KeyPressMsg{Code: tea.KeyDown})
	r.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) // unmark pgup
	if cmd := r.send(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil || r.m.reviewing || r.m.current().id != "f1" {
		t.Fatalf("Enter did not start the redo at f1 (reviewing %v)", r.m.reviewing)
	}
	if _, ok := r.m.rec.Steps["f1"]; ok {
		t.Error("the old f1 stays while it is recorded again")
	}
	r.press("\x1bOP")
	if !r.m.reviewing { // pgup is still wrong
		t.Fatal("no second review")
	}
	if !isQuit(r.send(tea.KeyPressMsg{Code: 's', Text: "s"})) || !r.m.done {
		t.Fatal("s does not save")
	}
	if got := string(r.m.rec.Steps["f1"].bytes); got != "\x1bOP" {
		t.Errorf("f1 = %q", got)
	}
	if got := string(r.m.rec.Steps["pgup"].bytes); got != "\x1bOP" {
		t.Errorf("pgup = %q, want the wrong one kept", got)
	}
}

func TestRecordReviewNoneMarkedSaves(t *testing.T) {
	r := newRecorder(t, onlyStep("f1")...)
	r.start("")
	r.press("1")
	r.send(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if !isQuit(r.send(tea.KeyPressMsg{Code: tea.KeyEnter})) || !r.m.done {
		t.Error("Enter with nothing marked does not save")
	}
}

// Ctrl+C on the review screen quits without saving (and does not panic).
func TestRecordReviewCtrlC(t *testing.T) {
	r := newRecorder(t, onlyStep("f1")...)
	r.start("")
	r.press("1")
	if !isQuit(r.send(rawMsg("\x03"))) || !r.m.aborted || r.m.done {
		t.Error("Ctrl+C on the review screen does not quit without saving")
	}
}

func TestKeyLabel(t *testing.T) {
	for id, want := range map[string]string{
		"enter": "Return", "ctrl+j": "Ctrl+J", "alt+x": "Alt+X", "alt+up": "Alt+Up",
		"shift+enter": "Shift+Return", "pgup": "Page Up", "f1": "F1", "space": "Space",
		"delete": "Delete",
		"paste":  "", "text": "",
	} {
		s, _ := stepByID(id)
		if got := keyLabel(s); got != want {
			t.Errorf("keyLabel(%s) = %q, want %q", id, got, want)
		}
	}
}

// TestRecordBackUndoesLatest: Ctrl+B while the current step has input
// starts that step over; it goes to the step before only when the current
// one has none yet (found driving it in rex).
func TestRecordBackUndoesLatest(t *testing.T) {
	r := newRecorder(t, slices.DeleteFunc(StepIDs(), func(id string) bool { return id == "enter" || id == "f1" })...)
	r.start("")
	r.press("\r")
	r.send(rawMsg("1")) // F1 step: a typo, still waiting for quiet
	r.send(rawMsg("\x02"))
	if r.m.current().id != "f1" || len(r.m.buf) != 0 {
		t.Fatalf("at %s with %q, want f1 started over", r.m.current().id, r.m.buf)
	}
	if string(r.m.rec.Steps["enter"].bytes) != "\r" {
		t.Error("the step before was dropped")
	}
	r.send(rawMsg("\x02")) // nothing typed now: back to Return
	if r.m.current().id != "enter" {
		t.Errorf("at %s, want enter", r.m.current().id)
	}
}
