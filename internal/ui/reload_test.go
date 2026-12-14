package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// edited is the Options a reload of samplePrefs's file makes once it
// also sets notify to the bell and ascii to true; read at 09:55.
func edited() Options {
	t := true
	p := &Prefs{Path: "~/.config/apron-tui/config.toml", Found: true, ReadAt: paneNow.Add(5 * time.Minute),
		NotifyAbout: []string{"mentions", "private"}, IdleAfter: 15 * time.Minute,
		Notify: []string{"status", "bell"}, ASCII: &t}
	return Options{Prefs: p, IdleAfter: 15 * time.Minute, Status: true, Bell: true, ASCII: true}
}

// reloadable makes samplePrefs reloadable: each reload answers next(),
// and e runs "true" (fakeExec stands in for the terminal's handover).
func reloadable(next func() PrefsReload) Options {
	p, o := samplePrefs()
	p.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("true"), false, nil }
	p.Editor = "nano"
	// The Preferences a reload makes reload and edit as these do.
	var reload func() PrefsReload
	reload = func() PrefsReload {
		r := next()
		if r.Opts.Prefs != nil {
			cp := *r.Opts.Prefs
			cp.Reload, cp.Edit, cp.Editor = reload, p.Edit, p.Editor
			r.Opts.Prefs = &cp
		}
		return r
	}
	p.Reload = reload
	return o
}

// run runs cmd, and feeds the shell what it answers, until none is left;
// a batch is not run (none of these is one).
func run(m *Shell, cmd tea.Cmd) {
	for cmd != nil {
		msg := cmd()
		if msg == nil {
			return
		}
		cmd = feed(m, msg)
	}
}

// fakeExec has the shell's e answer err after the editor took d.
func fakeExec(m *Shell, err error, d time.Duration) {
	m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg {
			t := m.clock().Add(d)
			m.now = func() time.Time { return t }
			return fn(err)
		}
	}
}

func text(m *Shell) string { return ansi.Strip(m.View().Content) }

// prose is the Preferences' rows at 72 columns as one line of words, so
// that a check does not depend on where a notice wraps.
func prose(m *Shell) string {
	var b strings.Builder
	for _, l := range m.prefsRows(72) {
		for _, sg := range l {
			b.WriteString(sg.text.String())
		}
		b.WriteString(" ")
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// TestPrefsReloadGolden pins what r and e show (the M2.2h2 mockup's agreed
// options): the settings a reload applied, marked, in the glyphs it put
// in effect (ASCII here); a file that does not load; the notices of a
// recheck that r can apply; the unknown keys; an editor that returned at
// once; and the footer on the phone.
func TestPrefsReloadGolden(t *testing.T) {
	applied := func() PrefsReload { return PrefsReload{Opts: edited()} }
	broken := func() PrefsReload {
		return PrefsReload{Err: `idle_after must be a time such as "10s" or "5m", above 0 and at most 24h`}
	}
	same := func() PrefsReload { _, o := samplePrefs(); return PrefsReload{Opts: o, Same: true} }
	withCheck := func(ch PrefsChange) Options {
		o := reloadable(same)
		o.Prefs.Recheck = func() PrefsChange { return ch }
		return o
	}
	unknown := reloadable(same)
	unknown.Prefs.Unknown = []string{"notfy", "theme"}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
		exec func(m *Shell)
	}{
		{"applied", reloadable(applied), 100, 30, []string{"f2", "r"}, nil},
		{"notapplied", reloadable(broken), 100, 26, []string{"f2", "r"}, nil},
		{"changed", withCheck(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute)}), 100, 26, []string{"f2"}, nil},
		{"wontload", withCheck(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute), Settings: true,
			Err: `idle_after must be a time such as "10s" or "5m", above 0 and at most 24h`}), 100, 26, []string{"f2"}, nil},
		{"serversbroken", withCheck(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute),
			Err: `~/.config/apron-tui/servers.toml: unknown key servers`}), 100, 26, []string{"f2"}, nil},
		{"unknown", unknown, 100, 26, []string{"f2"}, nil},
		{"quickeditor", reloadable(same), 100, 26, []string{"f2", "e"}, func(m *Shell) { fakeExec(m, nil, 200*time.Millisecond) }},
		{"phone", reloadable(same), 44, 26, []string{"f2"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := prefsShell(tc.o, tc.w, tc.h)
			if tc.exec != nil {
				tc.exec(m)
			}
			var cmd tea.Cmd
			for _, k := range tc.keys {
				cmd = keys(m, k)
				if k == "f2" {
					rechecked(m)
					cmd = nil
				}
			}
			run(m, cmd)
			if m.top() != modePrefs {
				t.Fatalf("the Preferences are not open: %s", badges(m))
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// r applies the new settings in place: the glyphs, the bell, the times
// and what rings; the environment's NO_COLOR stays; the settings that
// changed are marked until the overlay opens again.
func TestPrefsReloadApplies(t *testing.T) {
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: edited()} }), 100, 30)
	m.opts.NoColor = true
	run(m, keys(m, "f2", "r"))
	if !m.opts.ASCII || !m.opts.Bell || !m.opts.Status || !m.opts.NoColor || m.opts.Prefs.ReadAt != paneNow.Add(5*time.Minute) {
		t.Errorf("not applied: %+v", m.opts)
	}
	if !slices.Equal(m.prefsApplied, []string{"notify", "ascii"}) {
		t.Errorf("marked %q", m.prefsApplied)
	}
	if s := text(m); !strings.Contains(s, "* Applied at 09:55: notify, ascii.") || !strings.Contains(s, "* notify ") {
		t.Errorf("no marks:\n%s", s)
	}
	keys(m, "esc", "f2")
	if m.prefsApplied != nil || m.prefsNotices != nil {
		t.Error("the marks stayed after the overlay opened again")
	}
	// The overlay's keys only: r in selection mode is not a reload.
	m = prefsShell(reloadable(func() PrefsReload { t.Fatal("reloaded"); return PrefsReload{} }), 100, 30)
	if cmd := keys(m, "esc", "r"); cmd != nil {
		run(m, cmd)
	}
}

// A file that does not load keeps every setting as it was, says why and
// that e edits it again, and leaves no marks.
func TestPrefsReloadRefused(t *testing.T) {
	o := reloadable(func() PrefsReload { return PrefsReload{Err: "line 2: expected a value"} })
	m := prefsShell(o, 100, 26)
	was := m.opts
	run(m, keys(m, "f2", "r"))
	if m.opts != was {
		t.Errorf("the settings changed: %+v", m.opts)
	}
	if s := prose(m); !strings.Contains(s, "! Not applied: line 2: expected a value. In effect: as read at 09:00. e edits it again.") {
		t.Errorf("no notice:\n%s", s)
	}
	// Without an editor, no hint to use one.
	o = reloadable(func() PrefsReload { return PrefsReload{Err: "bad"} })
	o.Prefs.Edit = nil
	m = prefsShell(o, 100, 26)
	run(m, keys(m, "f2", "r"))
	if s := text(m); strings.Contains(s, "e edits") || strings.Contains(s, "e edit ·") {
		t.Errorf("an editor offered without one:\n%s", s)
	}
}

// "status" taken out of notify clears the record at once (as on exit),
// and put back asks the terminal again (docs/DESIGN.md §8.11).
func TestPrefsReloadStatus(t *testing.T) {
	off := edited()
	off.Status, off.Prefs.Notify = false, []string{"bell"}
	next := off
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: next} }), 100, 26)
	m.record.answer = statusYes
	m.record.shown = &tea.ProgramStatus{State: tea.ProgramStateDone, ID: StatusID, App: statusApp, Message: "1 mention"}
	run(m, keys(m, "f2", "r"))
	if m.record.answer != statusNo || m.record.shown == nil || m.record.shown.State != tea.ProgramStateClear {
		t.Errorf("the record stays: %+v", m.record)
	}
	if v := m.View(); v.ProgramStatus == nil || v.ProgramStatus.State != tea.ProgramStateClear {
		t.Errorf("the view keeps %+v", v.ProgramStatus)
	}
	if s := text(m); !strings.Contains(s, `notify leaves out "status".`) {
		t.Errorf("the row:\n%s", s)
	}
	next = edited()
	cmd := keys(m, "r")
	msg := cmd()
	if again := feed(m, msg); again == nil || m.record.answer != statusAsking {
		t.Errorf("not asked again: %v, %+v", again, m.record)
	}
}

// The attended times apply at once, measured from the last input: a
// shorter idle_after can make the terminal idle on the spot.
func TestPrefsReloadTimes(t *testing.T) {
	short := edited()
	short.IdleAfter, short.Prefs.IdleAfter = 5*time.Minute, 5*time.Minute
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: short} }), 100, 26)
	cmd := keys(m, "f2", "r")
	m.lastInput = paneNow.Add(-6 * time.Minute)
	if !m.attended() {
		t.Fatal("not attended under idle_after 15m")
	}
	run(m, cmd)
	if m.attended() || m.idleAfter() != 5*time.Minute {
		t.Errorf("attended under idle_after 5m, 6 minutes after the last key")
	}
}

// What rings follows notify_about at once.
func TestPrefsReloadNotifyAbout(t *testing.T) {
	joined := edited()
	joined.NotifyAbout = client.WhyJoined
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: joined} }), 100, 26)
	run(m, keys(m, "f2", "r"))
	m.bellEvent(0, client.Notify{RoomID: "r", Why: client.WhyJoined})
	if !m.ring {
		t.Error("a joined room's message did not ring under notify_about = [\"joined\"]")
	}
}

// e: the editor's status 0 reloads; any other status, or an editor that
// is not found (sh's 127), applies nothing and says so; coming back is
// input, so the terminal is not idle; an editor that returned at once
// with the file as it was gets the hint about one that does not wait.
func TestPrefsEdit(t *testing.T) {
	reloads := 0
	o := reloadable(func() PrefsReload { reloads++; return PrefsReload{Opts: edited()} })
	exitErr := func(code string) error {
		err := exec.Command("/bin/sh", "-c", "exit "+code).Run()
		if err == nil {
			t.Fatal("no exit error")
		}
		return err
	}
	for _, tc := range []struct {
		name    string
		err     error
		reloads int
		want    string
	}{
		{"saved", nil, 1, "Applied at 09:55: notify, ascii."},
		{"cq", exitErr("1"), 0, "Your editor (nano) exited with status 1: nothing applied."},
		{"missing", exitErr("127"), 0, "Your editor (nano) was not found: nothing applied. Set $VISUAL or $EDITOR."},
		{"norun", errors.New("no terminal"), 0, "Your editor (nano) did not run, or the terminal could not be restored after it: no terminal. Nothing applied; r applies the file."},
		{"signal", signalled(t), 0, "Your editor (nano) was stopped (signal: terminated): nothing applied."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reloads = 0
			m := prefsShell(o, 100, 26)
			fakeExec(m, tc.err, 10*time.Minute)
			m.lastInput = paneNow
			run(m, keys(m, "f2", "e"))
			if reloads != tc.reloads {
				t.Errorf("%d reloads", reloads)
			}
			if !strings.Contains(prose(m), tc.want) {
				t.Errorf("no %q:\n%s", tc.want, text(m))
			}
			if !m.attended() {
				t.Error("idle after coming back from the editor")
			}
		})
	}
	// An Edit that fails before the editor runs (the directory).
	o = reloadable(nil)
	o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return nil, false, errors.New("mkdir: permission denied") }
	m := prefsShell(o, 100, 26)
	if cmd := keys(m, "f2", "e"); cmd != nil {
		t.Error("ran without a command")
	}
	if s := text(m); !strings.Contains(s, "The editor did not run: mkdir: permission denied") {
		t.Errorf("no notice:\n%s", s)
	}
}

// A reload that finds the file as it was, or with only comments changed,
// applies nothing new and marks nothing.
func TestPrefsReloadNothingChanged(t *testing.T) {
	for _, tc := range []struct {
		same bool
		want string
	}{{true, "Read again at 09:00: nothing has changed."}, {false, "Read again at 09:00: no setting changed."}} {
		_, o := samplePrefs()
		m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: o, Same: tc.same} }), 100, 26)
		run(m, keys(m, "f2", "r"))
		if m.prefsApplied != nil || !strings.Contains(text(m), tc.want) {
			t.Errorf("same %v: %q\n%s", tc.same, m.prefsApplied, text(m))
		}
	}
}

// The unknown-keys notice names at most five.
func TestUnknownKeys(t *testing.T) {
	for _, tc := range []struct {
		u    []string
		want string
	}{
		{[]string{"notfy"}, "Unknown key notfy: ignored (a typo, or a newer apron-tui's)."},
		{[]string{"a", "b"}, "Unknown keys a, b: ignored (typos, or a newer apron-tui's)."},
		{[]string{"a", "b", "c", "d", "e", "f", "g"}, "Unknown keys a, b, c, d, e and 2 more: ignored (typos, or a newer apron-tui's)."},
	} {
		if got := unknownKeys(tc.u); got != tc.want {
			t.Errorf("%q: %q", tc.u, got)
		}
	}
}

// e and r are keys of the Preferences only (the mockup's decision 1A).
func TestPrefsKeysScope(t *testing.T) {
	for _, md := range []mode{modeInput, modeSelection, modeRooms, modeHelp, modeSwitch} {
		for _, k := range []string{"e", "r"} {
			if a := lookup(k, md, true); a == actPrefsEdit || a == actPrefsReload {
				t.Errorf("%q in %s is %d", k, md.badge(), a)
			}
		}
	}
	if lookup("e", modePrefs, false) != actPrefsEdit || lookup("r", modePrefs, false) != actPrefsReload {
		t.Error("e and r do not work in the Preferences")
	}
}

// signalled is the error of a command a signal ended.
func signalled(t *testing.T) error {
	err := exec.Command("/bin/sh", "-c", "kill -TERM $$").Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != -1 {
		t.Fatalf("not ended by a signal: %v", err)
	}
	return err
}

// Only the last reload asked for is applied: two in flight may answer in
// either order, and an older file must not land last (the code review).
// A recheck in flight when a reload lands is not taken either.
func TestPrefsReloadOrder(t *testing.T) {
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: edited()} }), 100, 26)
	keys(m, "f2")
	check := m.opts.Prefs.Recheck
	m.opts.Prefs.Recheck = func() PrefsChange { return PrefsChange{Changed: true, At: paneNow} }
	recheck := prefsCheckMsg{m.prefsOpen, m.opts.Prefs.Recheck()}
	m.opts.Prefs.Recheck = check
	keys(m, "r") // reload 1, still in flight
	newer := keys(m, "r")
	feed(m, newer())
	if !m.opts.Bell {
		t.Fatal("the last reload was not applied")
	}
	_, o := samplePrefs()
	feed(m, prefsReloadMsg{n: 1, r: PrefsReload{Opts: o}}) // reload 1 answers last
	if !m.opts.Bell || !m.opts.ASCII {
		t.Error("an older reload's answer was applied after a later one")
	}
	feed(m, recheck)
	if m.prefsChange.Changed {
		t.Error("a recheck from before the reload was taken")
	}
}

// A wait for an earlier query of the terminal does not end a later one:
// status taken out of notify and put back within the wait (the code
// review).
func TestStatusStaleWait(t *testing.T) {
	off := edited()
	off.Status, off.Prefs.Notify = false, []string{"bell"}
	next := off
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: next} }), 100, 26)
	m.opts.Status = true
	m.statusQuery() // the start's query: 1
	run(m, keys(m, "f2", "r"))
	next = edited()
	feed(m, keys(m, "r")()) // asks again: 2
	if m.record.answer != statusAsking || m.record.query != 2 {
		t.Fatalf("not asking again: %+v", m.record)
	}
	feed(m, statusWaitMsg{1})
	if m.record.answer != statusAsking {
		t.Error("the first query's wait ended the second")
	}
	feed(m, statusWaitMsg{2})
	if m.record.answer != statusNo {
		t.Error("the second query's wait did not end it")
	}
}

// N107: coming back from the editor is input, so the terminal is attended
// on return however long the edit took; but nothing is read by it, as the
// Preferences still cover the pane, until a key closes them.
func TestN107_EditorReturnIsInputButReadsNothing(t *testing.T) {
	_, o := samplePrefs()
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: o, Same: true} }), 100, 26)
	m.chosen = true
	fakeExec(m, nil, 30*time.Minute) // longer than idle_after
	run(m, keys(m, "f2", "e"))
	if !m.attended() {
		t.Error("idle on coming back from the editor")
	}
	if m.inView() {
		t.Error("the room is in view, and read, under the Preferences")
	}
	keys(m, "esc")
	if !m.inView() {
		t.Error("the room is not in view after the key that closes them")
	}
}

// crash_reports is read at the start only: a reload that changes it in
// config.toml leaves the row at what is in effect (reports on or off in
// this run), says a restart applies it, and marks nothing as applied.
func TestPrefsReloadCrashReportsAtRestart(t *testing.T) {
	for _, on := range []bool{false, true} {
		_, o := samplePrefs()
		file := !on
		next := o
		cp := *o.Prefs
		cp.CrashReports, cp.CrashReportsOn = &file, on
		next.Prefs = &cp
		rel := reloadable(func() PrefsReload { return PrefsReload{Opts: next} })
		rel.Prefs.CrashReportsOn = on
		m := prefsShell(rel, 100, 26)
		run(m, keys(m, "f2", "r"))
		s := prose(m)
		if want := fmt.Sprintf("crash_reports %v restart to apply", on); !strings.Contains(s, want) {
			t.Errorf("on %v: no %q:\n%s", on, want, s)
		}
		if !strings.Contains(s, "! Read again at 09:00: crash_reports changes when apron-tui restarts.") || strings.Contains(s, "no setting changed") {
			t.Errorf("on %v: notice:\n%s", on, s)
		}
		if slices.Contains(m.prefsApplied, "crash_reports") {
			t.Errorf("on %v: marked applied: %q", on, m.prefsApplied)
		}
	}
	// Set back to what is in effect: nothing waits for a restart.
	_, o := samplePrefs()
	yes := true
	files := []*bool{&yes, nil}
	m := prefsShell(reloadable(func() PrefsReload {
		n := o
		p := *o.Prefs
		p.CrashReports, files = files[0], files[1:]
		n.Prefs = &p
		return PrefsReload{Opts: n}
	}), 100, 26)
	run(m, keys(m, "f2", "r"))
	run(m, keys(m, "r"))
	if s := prose(m); !strings.Contains(s, "Read again at 09:00: no setting changed.") || strings.Contains(s, "restart") {
		t.Errorf("set back:\n%s", s)
	}
	// With another setting applied, the restart is a notice of its own
	// (edited() turns ASCII glyphs on).
	next := edited()
	next.Prefs.CrashReports = &yes
	m = prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: next} }), 100, 30)
	run(m, keys(m, "f2", "r"))
	if s := prose(m); !strings.Contains(s, "* Applied at 09:55: notify, ascii. ! crash_reports changes when apron-tui restarts.") {
		t.Errorf("with others:\n%s", s)
	}
}
