package ui

import (
	"bytes"
	"os"
	"path/filepath"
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
	r.press("\x08\x08") // Tab arrived as two Ctrl+H
	r.fire(waitFirst)   // Esc: nothing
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
