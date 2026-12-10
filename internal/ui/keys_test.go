package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

// clock is a fake clock that the test moves.
type clock struct{ t time.Time }

func (c *clock) now() time.Time            { return c.t }
func (c *clock) step(d time.Duration)      { c.t = c.t.Add(d) }
func newClock() *clock                     { return &clock{t: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)} }
func press(code rune, text string) tea.Msg { return tea.KeyPressMsg{Code: code, Text: text} }
func mod(code rune, m tea.KeyMod) tea.Msg  { return tea.KeyPressMsg{Code: code, Mod: m} }
func wheel(b tea.MouseButton) tea.Msg      { return tea.MouseWheelMsg{X: 3, Y: 4, Button: b} }
func send(m *KeysModel, msgs ...tea.Msg) {
	for _, x := range msgs {
		m.Update(x)
	}
}

// session is the hand check of docs/DESIGN.md §12 M1 in rex, scripted: a
// phone word with its Return in one burst, the extras, a paste, the mouse,
// and focus.
func session(c *clock) *KeysModel {
	m := NewKeysModel(c.now)
	send(m, tea.WindowSizeMsg{Width: 80, Height: 24}, tea.KeyboardEnhancementsMsg{Flags: 0}, tea.WindowSizeMsg{Width: 72, Height: 30})
	c.step(time.Second)
	for _, r := range "Hi you" {
		send(m, press(r, string(r)))
		c.step(time.Millisecond)
	}
	send(m, press(tea.KeyEnter, ""), lineBreaksMsg{CR: 1, TextReturn: 1})
	c.step(2 * time.Second)
	send(m, press('x', "x"))
	c.step(400 * time.Millisecond)
	send(m, press('y', "y")) // a separate burst: a new text line
	c.step(time.Second)
	send(m, tea.KeyPressMsg{Code: 'x', Mod: tea.ModAlt})
	c.step(time.Second)
	send(m, mod(tea.KeyEnter, tea.ModShift), mod(tea.KeyF1, 0), mod(tea.KeyPgUp, 0), mod(tea.KeyPgDown, 0))
	c.step(time.Second)
	send(m, tea.PasteMsg{Content: "first line\r\nsecond\nthird\rfourth"})
	c.step(time.Second)
	for range 3 {
		send(m, wheel(tea.MouseWheelDown))
		c.step(20 * time.Millisecond)
	}
	send(m, wheel(tea.MouseWheelUp))
	c.step(time.Second)
	send(m, tea.MouseClickMsg{X: 10, Y: 2, Button: tea.MouseLeft, Mod: tea.ModCtrl})
	send(m, tea.MouseMotionMsg{X: 11, Y: 2, Button: tea.MouseLeft})
	send(m, tea.MouseMotionMsg{X: 12, Y: 2, Button: tea.MouseLeft})
	send(m, tea.MouseReleaseMsg{X: 12, Y: 2, Button: tea.MouseLeft})
	c.step(5 * time.Second)
	send(m, tea.BlurMsg{})
	c.step(90 * time.Second)
	send(m, tea.FocusMsg{}, mod('y', tea.ModCtrl), tea.WindowSizeMsg{Width: 72, Height: 30})
	return m
}

func TestKeysSessionView(t *testing.T) {
	m := session(newClock())
	v := m.View()
	golden.RequireEqual(t, v.Content)
	if !v.AltScreen || !v.ReportFocus {
		t.Errorf("view: AltScreen %v, ReportFocus %v; want both", v.AltScreen, v.ReportFocus)
	}
	// Ctrl+Y at the end turned mouse capture off.
	if v.MouseMode != tea.MouseModeNone {
		t.Errorf("MouseMode = %v after Ctrl+Y, want none", v.MouseMode)
	}
}

func TestKeysSessionSummary(t *testing.T) {
	golden.RequireEqual(t, strings.Join(session(newClock()).Summary(), "\n")+"\n")
}

func TestKeysFreshSummary(t *testing.T) {
	m := NewKeysModel(newClock().now)
	golden.RequireEqual(t, m.View().Content+"\n--\n"+strings.Join(m.Summary(), "\n")+"\n")
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Error("mouse capture is not on at the start")
	}
}

// TestKeysReturnLF: a lone LF from Return gives the return_key hint
// (docs/DESIGN.md §8.3 "Line endings"); CR alone or CR LF does not.
func TestKeysReturnLF(t *testing.T) {
	for _, c := range []struct {
		counts lineBreaksMsg
		hint   bool
	}{
		{lineBreaksMsg{LF: 2}, true},
		{lineBreaksMsg{CR: 1}, false},
		{lineBreaksMsg{CRLF: 1}, false},
		{lineBreaksMsg{LF: 1, CR: 1}, false},
	} {
		m := NewKeysModel(newClock().now)
		send(m, press('j', ""), c.counts)
		got := strings.Contains(strings.Join(m.Summary(), "\n"), `return_key = "lf"`)
		if got != c.hint {
			t.Errorf("%+v: hint %v, want %v", c.counts, got, c.hint)
		}
	}
}

// TestKeysEnterAsEscape: enter without a CR or LF byte arrived as an escape
// sequence.
func TestKeysEnterAsEscape(t *testing.T) {
	m := NewKeysModel(newClock().now)
	send(m, press(tea.KeyEnter, ""))
	if got := m.returnText(); !strings.Contains(got, "escape sequence") {
		t.Errorf("returnText = %q", got)
	}
}

func TestKeysEnhancements(t *testing.T) {
	for flags, want := range map[int]string{
		0:                                 "none (legacy keys)",
		ansi.KittyDisambiguateEscapeCodes: "disambiguate",
		ansi.KittyAllFlags:                "disambiguate, event types, alternate keys, all keys as escapes, associated text",
	} {
		if got := enhancements(flags); got != want {
			t.Errorf("enhancements(%d) = %q, want %q", flags, got, want)
		}
	}
}

// TestKeysHostileInput: a paste and key text that hold escape sequences,
// controls, and bidi overrides reach the screen without them (CLAUDE.md
// security rules; docs/DESIGN.md §9.1).
func TestKeysHostileInput(t *testing.T) {
	c := newClock()
	m := NewKeysModel(c.now)
	hostile := "\x1b]0;title\x07\x1b]52;c;aGk=\x07\u202Eevil\u202C\x1b[2J\x9b31m\x00\x07end"
	send(m, tea.PasteMsg{Content: hostile + "\nline two"})
	c.step(time.Second)
	send(m, press('a', hostile), tea.KeyPressMsg{Code: tea.KeyF5, Text: hostile})
	c.step(time.Second)
	send(m, tea.KeyReleaseMsg{Code: 'b', Text: hostile})
	content := m.View().Content
	for _, r := range content {
		if r == '\n' {
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			t.Fatalf("screen holds %U:\n%q", r, content)
		}
	}
	if strings.Contains(content, "title") && strings.Contains(content, "]0;") {
		t.Errorf("an OSC survived: %q", content)
	}
	if !strings.Contains(content, "paste ") || !strings.Contains(content, "evil") {
		t.Errorf("the paste is not described: %q", content)
	}
	for _, l := range m.Summary() {
		if strings.ContainsAny(l, "\x1b\u202e") {
			t.Errorf("summary line %q", l)
		}
	}
}

// TestKeysScreenFits: every line fits the width, the log shows the newest
// events, and the log is bounded.
func TestKeysScreenFits(t *testing.T) {
	c := newClock()
	m := NewKeysModel(c.now)
	send(m, tea.WindowSizeMsg{Width: 30, Height: 8})
	for i := range maxLog + 50 {
		c.step(time.Second)
		send(m, tea.KeyPressMsg{Code: tea.KeyF1 + rune(i%12)})
	}
	if len(m.log) != maxLog {
		t.Errorf("log holds %d events, want %d", len(m.log), maxLog)
	}
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != 8 {
		t.Errorf("%d lines on an 8-row screen", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 30 {
			t.Errorf("line %q is %d cells wide", l, w)
		}
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, fmt.Sprintf("f%d", (maxLog+49)%12+1)) {
		t.Errorf("last line %q is not the newest event", last)
	}
}

// TestKeysCtrlCQuits runs the model in a Bubble Tea program: Ctrl+C ends it
// and the final model has the keys in the order they were pressed.
func TestKeysCtrlCQuits(t *testing.T) {
	tm := teatest.NewTestModel(t, NewKeysModel(time.Now), teatest.WithInitialTermSize(80, 24))
	tm.Send(press('a', "a"))
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	fm, ok := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*KeysModel)
	if !ok {
		t.Fatal("final model is not *KeysModel")
	}
	a, c := loggedAt(fm.log, `text "a"`), loggedAt(fm.log, "key ctrl+c")
	if a < 0 || c < 0 || a > c {
		t.Errorf("want text \"a\" logged, then key ctrl+c: %v", fm.log)
	}
}

// loggedAt: the index of the first event in log that reads what, or -1.
// Ctrl+C need not be the last event: tea.Quit's QuitMsg comes from a
// command that runs asynchronously, so a message the program received
// before that QuitMsg (the initial window size, the keyboard enhancements
// reply) may be handled, and logged, after Ctrl+C.
func loggedAt(log []keyEvent, what string) int {
	for i, e := range log {
		if e.what == what {
			return i
		}
	}
	return -1
}

// TestKeysCtrlCThenLateMessage: a deterministic stand-in for the teatest
// race above, driving the model without a program. A message handled after
// Ctrl+C leaves Ctrl+C in the log and the quit command in place.
func TestKeysCtrlCThenLateMessage(t *testing.T) {
	m := NewKeysModel(newClock().now)
	m.Update(press('a', "a"))
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("no command on ctrl+c")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("ctrl+c does not quit")
	}
	m.Update(tea.KeyboardEnhancementsMsg{})
	// The setup check: this order is the one that broke the old "Ctrl+C is
	// the last event" assertion, so the scenario must end with the late event.
	if got := m.log[len(m.log)-1].what; got == "key ctrl+c" {
		t.Fatalf("setup: the late message did not end the log: %v", m.log)
	}
	if loggedAt(m.log, "key ctrl+c") < 0 {
		t.Errorf("no key ctrl+c in the log: %v", m.log)
	}
}

func TestKeysInterruptQuits(t *testing.T) {
	m := NewKeysModel(newClock().now)
	if _, cmd := m.Update(tea.InterruptMsg{}); cmd == nil {
		t.Fatal("no command on interrupt")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("interrupt does not quit")
	}
}

func TestFmtGap(t *testing.T) {
	for d, want := range map[time.Duration]string{
		3 * time.Millisecond:    "3ms",
		1500 * time.Millisecond: "1.5s",
		90 * time.Second:        "1m",
	} {
		if got := fmtGap(d); got != want {
			t.Errorf("fmtGap(%v) = %q, want %q", d, got, want)
		}
	}
}

// TestKeysPhoneWidth: on a 40×15 phone screen the header wraps and keeps
// all its words.
func TestKeysPhoneWidth(t *testing.T) {
	c := newClock()
	m := session(c)
	send(m, tea.WindowSizeMsg{Width: 40, Height: 15})
	golden.RequireEqual(t, m.View().Content)
	if !strings.Contains(m.View().Content, "(Ctrl+Y)") || !strings.Contains(m.View().Content, "switching away.") {
		t.Error("the header lost words on a phone screen")
	}
}

func TestDescribePasteLines(t *testing.T) {
	for in, want := range map[string]string{
		"":          "0 lines",
		"one":       "1 line",
		"one\n":     "1 line",
		"a\r\nb":    "2 lines",
		"a\rb\nc\n": "3 lines",
	} {
		if got := describePaste(in); !strings.Contains(got, " "+want+":") && !strings.Contains(got, " "+want+" (") {
			t.Errorf("describePaste(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestKeysSummaryPasteShape: the summary says how the last paste arrived
// (size, lines, line-break bytes), never its text, so a paste can be
// checked after quitting (found checking rex's paste).
func TestKeysSummaryPasteShape(t *testing.T) {
	m := NewKeysModel(newClock().now)
	send(m, tea.PasteMsg{Content: "line one\nline two\n"}, tea.PasteMsg{Content: "secret one\r\nsecret two"})
	sum := strings.Join(m.Summary(), "\n")
	if !strings.Contains(sum, "bracketed paste: arrived ×2, last: 22 bytes, 2 lines (CR LF ×1)") {
		t.Errorf("summary:\n%s", sum)
	}
	if strings.Contains(sum, "secret") {
		t.Error("the summary shows the pasted text")
	}
}
