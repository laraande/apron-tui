package ui

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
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
	editFails := func(f func() PrefsReload, msg string) Options {
		o := reloadable(f)
		o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return nil, false, errors.New(msg) }
		return o
	}
	// config's words for a servers.toml with a key it does not know.
	const unknownKeyList = "~/.config/apron-tui/servers.toml is not a valid server list: " +
		"it holds an unknown key; each server is a [[server]] table with an address"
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
			Err: unknownKeyList}), 100, 26, []string{"f2"}, nil},
		{"serversphone", withCheck(PrefsChange{Changed: true, At: paneNow.Add(-10 * time.Minute),
			Err: unknownKeyList}), 44, 26, []string{"f2"}, nil},
		{"unknown", unknown, 100, 26, []string{"f2"}, nil},
		{"quickeditor", reloadable(same), 100, 26, []string{"f2", "e"}, func(m *Shell) { fakeExec(m, nil, 200*time.Millisecond) }},
		{"phone", reloadable(same), 44, 26, []string{"f2"}, nil},
		{"editpipe", editFails(same, "unsafe config: /home/u/.config/apron-tui/config.toml is not a regular file (a named pipe)"), 44, 26, []string{"f2", "e"}, nil},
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

// up_edits_last (slice M3.5a3, B9): r applies it without a restart, and
// the Preferences show it, with where it comes from.
func TestPrefsReloadUpEditsLast(t *testing.T) {
	on := true
	next := func() PrefsReload {
		p, o := samplePrefs()
		p.UpEditsLast = &on
		o.UpEditsLast, o.Prefs = true, p
		return PrefsReload{Opts: o}
	}
	m := prefsShell(reloadable(next), 100, 50)
	if m.opts.UpEditsLast {
		t.Fatal("on at the start")
	}
	if s := text(m); strings.Contains(s, "up_edits_last") {
		t.Errorf("the closed overlay shows it:\n%s", s)
	}
	keys(m, "f2")
	if s := text(m); !strings.Contains(s, "up_edits_last  false") && !strings.Contains(s, "up_edits_last false") {
		t.Errorf("not shown as false:\n%s", s)
	}
	run(m, keys(m, "r"))
	if !m.opts.UpEditsLast || !slices.Equal(m.prefsApplied, []string{"up_edits_last"}) {
		t.Errorf("not applied: %v, marked %q", m.opts.UpEditsLast, m.prefsApplied)
	}
	if s := text(m); !strings.Contains(s, "Applied at") || !strings.Contains(s, "up_edits_last") {
		t.Errorf("no mark:\n%s", s)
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

// r on the file that was just applied says when it was applied and what,
// and keeps the marks: after e, and after r, however often it is pressed.
func TestPrefsReloadAfterApplied(t *testing.T) {
	for _, first := range []string{"e", "r"} {
		t.Run(first, func(t *testing.T) {
			reads := 0
			m := prefsShell(reloadable(func() PrefsReload {
				// The first read applies, at 09:55; the later ones, at
				// 10:05 and 10:15, find the file as it was.
				o := edited()
				p := *o.Prefs
				p.ReadAt = p.ReadAt.Add(time.Duration(reads) * 10 * time.Minute)
				o.Prefs = &p
				reads++
				return PrefsReload{Opts: o, Same: reads > 1}
			}), 100, 30)
			fakeExec(m, nil, 5*time.Second)
			keys(m, "f2")
			run(m, keys(m, first))
			if s := prose(m); !strings.Contains(s, "* Applied at 09:55: notify, ascii.") {
				t.Fatalf("not applied first:\n%s", s)
			}
			for i := range 2 {
				run(m, keys(m, "r"))
				if reads != i+2 {
					t.Fatalf("read %d times, want %d", reads, i+2)
				}
				s := prose(m)
				if !strings.Contains(s, "* Already applied at 09:55: notify, ascii.") || strings.Contains(s, "nothing has changed") {
					t.Errorf("r number %d:\n%s", i+1, s)
				}
				if !slices.Equal(m.prefsApplied, []string{"notify", "ascii"}) {
					t.Errorf("r number %d: marked %q", i+1, m.prefsApplied)
				}
			}
		})
	}
}

// applies answers the first read with o, read at 09:55, each read in
// between with then, and the later ones with the same file, read 10
// minutes after the one before.
func applies(o func() Options, then ...PrefsReload) Options {
	reads := 0
	return reloadable(func() PrefsReload {
		n := o()
		p := *n.Prefs
		p.ReadAt = paneNow.Add(5*time.Minute + time.Duration(reads)*10*time.Minute)
		n.Prefs = &p
		i := reads
		reads++
		switch {
		case i == 0:
			return PrefsReload{Opts: n}
		case i <= len(then):
			return then[i-1]
		}
		return PrefsReload{Opts: n, Same: true}
	})
}

// An e that created the starter file and applied a setting from it leaves
// marks that r keeps (F2 of fix-preferences-r-after-e).
func TestPrefsReloadAfterCreated(t *testing.T) {
	o := applies(edited)
	o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("true"), true, nil }
	m := prefsShell(o, 100, 30)
	fakeExec(m, nil, 5*time.Second)
	run(m, keys(m, "f2", "e"))
	if s := prose(m); !strings.Contains(s, "* Created at 09:55 and applied: notify, ascii.") {
		t.Fatalf("not created and applied:\n%s", s)
	}
	run(m, keys(m, "r"))
	if s := prose(m); !strings.Contains(s, "* Already applied at 09:55: notify, ascii.") {
		t.Errorf("no line:\n%s", s)
	}
	if !slices.Equal(m.prefsApplied, []string{"notify", "ascii"}) {
		t.Errorf("marked %q", m.prefsApplied)
	}
}

// With no marks showing, r on the file as it was says nothing has
// changed: in an overlay opened again, after an answer that cleared them,
// and after an e that applied nothing.
func TestPrefsReloadSameWithoutMarks(t *testing.T) {
	comments := edited()
	for _, tc := range []struct {
		name string
		then []PrefsReload
		keys []string
		edit error  // of Edit: the editor did not start
		exit error  // of the editor
		says string // after keys, before the last r
	}{
		{name: "reopened", keys: []string{"esc", "f2"}},
		{name: "notloaded", then: []PrefsReload{{Err: "line 2: expected a value"}}, keys: []string{"r"}, says: "Not applied"},
		{name: "comments", then: []PrefsReload{{Opts: comments}}, keys: []string{"r"}, says: "no setting changed"},
		{name: "editorfailed", keys: []string{"e"}, exit: errors.New("no terminal"), says: "Nothing applied"},
		{name: "editornotstarted", keys: []string{"e"}, edit: errors.New("mkdir: permission denied"), says: "The editor did not run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := applies(edited, tc.then...)
			o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("true"), false, tc.edit }
			m := prefsShell(o, 100, 30)
			fakeExec(m, tc.exit, 5*time.Second)
			run(m, keys(m, "f2", "r"))
			if len(m.prefsApplied) == 0 {
				t.Fatal("not applied first")
			}
			for _, k := range tc.keys {
				run(m, keys(m, k))
			}
			if s := prose(m); !strings.Contains(s, tc.says) {
				t.Fatalf("no %q:\n%s", tc.says, s)
			}
			run(m, keys(m, "r"))
			s := prose(m)
			if !strings.Contains(s, "nothing has changed.") || strings.Contains(s, "Already applied") {
				t.Errorf("line:\n%s", s)
			}
			if m.prefsApplied != nil {
				t.Errorf("marked %q", m.prefsApplied)
			}
		})
	}
}

// An e that leaves the applied file as it was says nothing has changed,
// without marks; one back within a second adds the hint (F4 of
// fix-preferences-r-after-e).
func TestPrefsEditAfterApplied(t *testing.T) {
	for _, tc := range []struct {
		name  string
		d     time.Duration
		quick bool
	}{{"slow", 5 * time.Second, false}, {"quick", 200 * time.Millisecond, true}} {
		t.Run(tc.name, func(t *testing.T) {
			m := prefsShell(applies(edited), 100, 30)
			fakeExec(m, nil, tc.d)
			run(m, keys(m, "f2", "r"))
			if len(m.prefsApplied) == 0 {
				t.Fatal("not applied first")
			}
			run(m, keys(m, "e"))
			s := prose(m)
			if !strings.Contains(s, "nothing has changed.") || strings.Contains(s, "Already applied") {
				t.Errorf("line:\n%s", s)
			}
			if got := strings.Contains(s, "returned at once"); got != tc.quick {
				t.Errorf("hint %v:\n%s", got, s)
			}
			if m.prefsApplied != nil {
				t.Errorf("marked %q", m.prefsApplied)
			}
		})
	}
}

// The line on the phone's width, wrapped, with the marks of three
// settings.
func TestPrefsReloadAppliedGolden(t *testing.T) {
	m := prefsShell(applies(func() Options {
		p, o := samplePrefs()
		p.Notify, p.IdleAfter, p.AutoPictures = []string{"status", "bell"}, 5*time.Minute, "download"
		o.Bell, o.IdleAfter, o.AutoDownload = true, 5*time.Minute, true
		return o
	}), 44, 116)
	run(m, keys(m, "f2", "r"))
	run(m, keys(m, "r"))
	golden.RequireEqual(t, screen(m))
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

// N107, M3.8a2 B15: the return from the editor sends no read cursor: the
// message that came meanwhile is read only after the key that closes the
// Preferences over it.
func TestN107_EditorReturnSendsNoCursor(t *testing.T) {
	_, o := samplePrefs()
	m := prefsShell(reloadable(func() PrefsReload { return PrefsReload{Opts: o, Same: true} }), 100, 26)
	m.chosen = true
	var reads []store.LogID
	m.readHook = func(_ int, _ string, id store.LogID, _ uint64) { reads = append(reads, id) }
	recs := sixRecs()
	feed(m, serverMsg{0, viewOf(recs[:5]...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[4].id)}})
	fakeExec(m, nil, time.Minute)
	keys(m, "f2")
	cmd := keys(m, "e")
	// It comes while the editor has the terminal.
	feed(m, serverMsg{0, viewOf(recs...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[4].id), Count: 1}})
	reads = nil
	run(m, cmd)
	if len(reads) != 0 {
		t.Errorf("read on the return: %v", reads)
	}
	keys(m, "esc")
	if !slices.Equal(reads, []store.LogID{store.LogID(recs[5].id)}) {
		t.Errorf("read after closing: %v", reads)
	}
}

// TestEditorStdin pins which Stdin the editor of e gets (F1, F3 of
// fix-editor-gets-terminal): the terminal RunShell was given, unless the
// command had a Stdin already, and nothing (left to Bubble Tea) when the
// shell has no terminal file.
func TestEditorStdin(t *testing.T) {
	term, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	own := strings.NewReader("")
	for _, tc := range []struct {
		name  string
		term  *os.File
		stdin io.Reader
		want  io.Reader
	}{
		{"terminal", term, nil, term},
		{"kept", term, own, own},
		{"noterminal", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := reloadable(func() PrefsReload { _, o := samplePrefs(); return PrefsReload{Opts: o, Same: true} })
			o.Prefs.Edit = func() (*exec.Cmd, bool, error) {
				c := exec.Command("true")
				c.Stdin = tc.stdin
				return c, false, nil
			}
			m := prefsShell(o, 100, 26)
			m.term = tc.term
			var got *exec.Cmd
			m.exec = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
				got = c
				return func() tea.Msg { return fn(nil) }
			}
			run(m, keys(m, "f2", "e"))
			if got == nil {
				t.Fatal("the editor was not run")
			}
			if got.Stdin != tc.want {
				t.Errorf("Stdin = %#v, want %#v", got.Stdin, tc.want)
			}
		})
	}
}

// TestPrefsEditorIgnoresInterrupt pins the SIGINT hook of e (F1, F2): in
// force before the command goes to Bubble Tea, undone before the editor's
// exit reaches Update, on each path out; not set when Edit fails.
func TestPrefsEditorIgnoresInterrupt(t *testing.T) {
	status1 := exec.Command("/bin/sh", "-c", "exit 1").Run()
	if status1 == nil {
		t.Fatal("no exit error")
	}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"exit0", nil},
		{"status1", status1},
		{"signal", signalled(t)},
		{"execerror", errors.New("no terminal")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var set, undone int
			o := reloadable(func() PrefsReload { _, o := samplePrefs(); return PrefsReload{Opts: o, Same: true} })
			o.Prefs.IgnoreInterrupt = func() func() { set++; return func() { undone++ } }
			m := prefsShell(o, 100, 26)
			inForce := false
			m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
				inForce = set == 1 && undone == 0 // before the command is returned
				return func() tea.Msg {
					if undone != 0 {
						t.Error("undone before the editor ended")
					}
					return fn(tc.err)
				}
			}
			cmd := keys(m, "f2", "e")
			if !inForce {
				t.Error("the hook was not in force when the command was made")
			}
			msg := cmd()
			if undone != 1 {
				t.Errorf("undone %d times before the message reached Update", undone)
			}
			feed(m, msg)
			if set != 1 || undone != 1 {
				t.Errorf("set %d, undone %d", set, undone)
			}
		})
	}
	var set int
	o := reloadable(nil)
	o.Prefs.IgnoreInterrupt = func() func() { set++; return func() {} }
	o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return nil, false, errors.New("mkdir: permission denied") }
	m := prefsShell(o, 100, 26)
	run(m, keys(m, "f2", "e"))
	if set != 0 {
		t.Error("the hook was set although Edit failed")
	}
}

// TestPrefsUndoEachIgnore pins the undo RunShell calls when the program
// ends before Bubble Tea takes the exec (F2): after two e presses whose
// execs never ran, it lifts both ignores, and an ignore the exec's
// callback already lifted is not lifted again.
func TestPrefsUndoEachIgnore(t *testing.T) {
	for _, ran := range []int{0, 1, 2} {
		t.Run("ran"+strconv.Itoa(ran), func(t *testing.T) {
			var set, undone int
			o := reloadable(func() PrefsReload { _, o := samplePrefs(); return PrefsReload{Opts: o, Same: true} })
			o.Prefs.IgnoreInterrupt = func() func() { set++; return func() { undone++ } }
			m := prefsShell(o, 100, 26)
			var callbacks []tea.ExecCallback
			m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
				callbacks = append(callbacks, fn)
				return func() tea.Msg { return nil }
			}
			keys(m, "f2", "e")
			keys(m, "e")
			if set != 2 || len(callbacks) != 2 {
				t.Fatalf("set %d, execs %d, want 2 and 2", set, len(callbacks))
			}
			for _, fn := range callbacks[:ran] {
				fn(nil)
			}
			if m.prefsUndo == nil {
				t.Fatal("no undo kept")
			}
			m.prefsUndo()
			m.prefsUndo()
			if undone != 2 {
				t.Errorf("undone %d, want 2", undone)
			}
		})
	}
}
