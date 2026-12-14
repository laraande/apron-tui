package ui

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/config"
)

// noFile is Preferences without a config.toml whose e makes the starter
// file (created: true) and runs "true", and whose reloads answer next().
func noFile(created bool, next func() PrefsReload) Options {
	o := reloadable(next)
	o.Prefs.Found, o.Prefs.NotifyAbout, o.Prefs.IdleAfter = false, nil, 0
	o.IdleAfter = 0
	o.Prefs.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("true"), created, nil }
	return o
}

// starter is what a reload of the starter file gives: a file, nothing
// set, read at 09:55.
func starter() PrefsReload {
	p := &Prefs{Path: "~/.config/apron-tui/config.toml", Found: true, ReadAt: paneNow.Add(5 * time.Minute)}
	return PrefsReload{Opts: Options{Prefs: p, Status: true}}
}

// The overlay lists every key of the table the starter file is built
// from, with what it does (slice M2.2h6: the two say the same thing).
func TestPrefsListsEverySetting(t *testing.T) {
	m := prefsShell(noFile(true, starter), 100, 30)
	keys(m, "f2")
	s := prose(m)
	for _, st := range config.Settings {
		if !strings.Contains(s, " "+st.Key+" ") || !strings.Contains(s, strings.Join(strings.Fields(st.Does), " ")) {
			t.Errorf("%s, or what it does, is not in the overlay:\n%s", st.Key, s)
		}
		if !strings.Contains(s, "\n"+st.Section) && !strings.Contains(s, " "+st.Section+" ") {
			t.Errorf("no section %q", st.Section)
		}
	}
	if strings.Contains(s, " ? ") {
		t.Errorf("a key the overlay does not draw:\n%s", s)
	}
}

// e without a config.toml (slice M2.2h6): the hint says what it does; on
// the editor's return, the notice says the file was created, and what it
// applied; a status other than 0 says that the file stays, and e then
// edits it; a file that e did not create (a symlink to a missing one)
// reads as before.
func TestPrefsEditCreates(t *testing.T) {
	m := prefsShell(noFile(true, starter), 100, 30)
	keys(m, "f2")
	if s := prose(m); !strings.Contains(s, "To change: e creates it, every setting commented out, and opens it in nano.") {
		t.Errorf("no hint:\n%s", s)
	}
	applied := func() PrefsReload { r := starter(); r.Opts = edited(); return r }
	// crash_reports uncommented: read at the start only (the re-check).
	crash := func() PrefsReload {
		r := starter()
		p := *r.Opts.Prefs
		yes := true
		p.CrashReports = &yes
		r.Opts.Prefs = &p
		return r
	}
	for _, tc := range []struct {
		name    string
		created bool
		next    func() PrefsReload
		err     error
		d       time.Duration
		want    []string
		not     []string
	}{
		{"untouched", true, starter, nil, time.Minute,
			[]string{"Created at 09:55: no setting changed.", "To change: e edits it in nano;"}, []string{"returned at once"}},
		{"quick", true, starter, nil, 200 * time.Millisecond,
			[]string{"Created at 09:55: no setting changed.", "Your editor (nano) returned at once."}, nil},
		{"crash", true, crash, nil, time.Minute,
			[]string{"! Created at 09:55: crash_reports changes when apron-tui restarts."}, []string{"no setting changed"}},
		{"crashquick", true, crash, nil, 200 * time.Millisecond,
			[]string{"! Created at 09:55: crash_reports changes when apron-tui restarts.", "Your editor (nano) returned at once."}, []string{"no setting changed"}},
		{"applied", true, applied, nil, time.Minute,
			[]string{"Created at 09:55 and applied: notify, notify_about, idle_after, ascii."}, nil},
		{"cq", true, starter, exec.Command("/bin/sh", "-c", "exit 1").Run(), time.Minute,
			[]string{"! Your editor (nano) exited with status 1: nothing applied. config.toml was created, every setting commented out.",
				"To change: e edits it in nano;"}, []string{"e creates it"}},
		{"link", false, starter, nil, time.Minute,
			[]string{"Read again at 09:55: no setting changed."}, []string{"Created"}},
		{"linkcq", false, starter, exec.Command("/bin/sh", "-c", "exit 1").Run(), time.Minute,
			[]string{"exited with status 1: nothing applied.", "e creates it"}, []string{"was created"}},
		// Saved, but it does not load: the file stays, and e edits it
		// (the code review).
		{"broken", true, func() PrefsReload { return PrefsReload{Err: "line 1: expected a value"} }, nil, time.Minute,
			[]string{"! Not applied: line 1: expected a value. In effect: the defaults. config.toml was created. e edits it again.",
				"To change: e edits it in nano;"}, []string{"e creates it"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := prefsShell(noFile(tc.created, tc.next), 100, 30)
			fakeExec(m, tc.err, tc.d)
			run(m, keys(m, "f2", "e"))
			s := prose(m)
			for _, w := range tc.want {
				if !strings.Contains(s, w) {
					t.Errorf("no %q:\n%s", w, s)
				}
			}
			for _, w := range tc.not {
				if strings.Contains(s, w) {
					t.Errorf("%q:\n%s", w, s)
				}
			}
			if m.prefsCreated {
				t.Error("created stays for the next editor")
			}
		})
	}
	// After the reload, a later e that finds the file says nothing of
	// creating it.
	m = prefsShell(noFile(true, starter), 100, 30)
	fakeExec(m, nil, time.Minute)
	run(m, keys(m, "f2", "e"))
	m.opts.Prefs.Edit = func() (*exec.Cmd, bool, error) { return exec.Command("true"), false, nil }
	fakeExec(m, nil, time.Minute)
	run(m, keys(m, "e"))
	if s := prose(m); strings.Contains(s, "Created") || !strings.Contains(s, "Read again") {
		t.Errorf("the second e:\n%s", s)
	}
}

// TestPrefsCreateGolden pins the overlay without a config.toml before e,
// after the starter file came back untouched, and after an editor that
// failed, on the phone too; and a config.toml that is a link to a missing
// file.
func TestPrefsCreateGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		keys []string
		err  error
	}{
		{"before", 100, 30, []string{"f2"}, nil},
		{"created", 100, 30, []string{"f2", "e"}, nil},
		{"failed", 100, 30, []string{"f2", "e"}, exec.Command("/bin/sh", "-c", "exit 1").Run()},
		{"phone", 44, 26, []string{"f2", "e"}, nil},
		{"link", 100, 30, []string{"f2"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := noFile(true, starter)
			if tc.name == "link" {
				o.Prefs.Link = "~/dotfiles/apron.toml"
			}
			m := prefsShell(o, tc.w, tc.h)
			fakeExec(m, tc.err, time.Minute)
			var cmd tea.Cmd
			for _, k := range tc.keys {
				cmd = keys(m, k)
				if k == "f2" {
					rechecked(m)
					cmd = nil
				}
			}
			run(m, cmd)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// config.toml a symlink to a missing file: the hint says e opens it, and
// names the link's target, until a file is read (the code review).
func TestPrefsDanglingLink(t *testing.T) {
	o := noFile(false, starter)
	o.Prefs.Link = "~/dotfiles/apron.toml"
	m := prefsShell(o, 100, 30)
	keys(m, "f2")
	if s := prose(m); !strings.Contains(s, "To change: e opens it in nano. config.toml is a link to ~/dotfiles/apron.toml, which is missing.") {
		t.Errorf("no hint:\n%s", s)
	}
}

// The values of the starter file's commented-out lines are the defaults in
// effect, so uncommenting one changes nothing (the spec review); ascii has
// none (the locale's).
func TestSettingsTableDefaults(t *testing.T) {
	for _, s := range config.Settings {
		var want string
		switch s.Key {
		case "notify":
			continue // cmd/apron-tui's TestSettingsNotifyDefault: the default is cmd's
		case "notify_about":
			var names []string
			for _, w := range []struct {
				name string
				why  client.NotifyWhy
			}{{"mentions", client.WhyMention}, {"replies", client.WhyReply}, {"private", client.WhyPrivate}, {"joined", client.WhyJoined}} {
				if DefaultNotifyAbout&w.why != 0 {
					names = append(names, `"`+w.name+`"`)
				}
			}
			want = "[" + strings.Join(names, ", ") + "]"
		case "away_after":
			want = `"` + duration(defaultAwayAfter) + `"`
		case "idle_after":
			want = `"` + duration(defaultIdleAfter) + `"`
		case "ascii":
			continue
		case "mouse":
			want = "true" // Options.MouseOff false (slice M2.4g)
		case "return_key":
			want = `"cr"` // Options.ReturnLF false (slice M2.3a)
		case "input_history_mib":
			// Options.InputHistory 0 (slice M2.3e).
			want = fmt.Sprint(defaultHistory >> 20)
			if want != fmt.Sprint(config.DefaultInputHistoryMiB) {
				t.Errorf("the UI's default %s MiB, config's %d", want, config.DefaultInputHistoryMiB)
			}
		case "crash_reports":
			want = "false" // opt-in: off unless config.toml turns it on
		default:
			t.Fatalf("%s: no default checked here", s.Key)
		}
		if s.Value != want {
			t.Errorf("%s = %s in the starter file; the default is %s", s.Key, s.Value, want)
		}
	}
}

// After e on a link to a missing file, or once a recheck finds the file
// changed, the hint no longer says the link's target is missing (the
// re-check).
func TestPrefsDanglingLinkStale(t *testing.T) {
	o := noFile(false, func() PrefsReload { return PrefsReload{Err: "line 1: expected a value"} })
	o.Prefs.Link = "~/dotfiles/apron.toml"
	m := prefsShell(o, 100, 30)
	fakeExec(m, nil, time.Minute)
	run(m, keys(m, "f2", "e"))
	if s := prose(m); strings.Contains(s, "which is missing") || !strings.Contains(s, "e edits it") {
		t.Errorf("after e:\n%s", s)
	}
	o = noFile(false, starter)
	o.Prefs.Link = "~/dotfiles/apron.toml"
	o.Prefs.Recheck = func() PrefsChange { return PrefsChange{Changed: true, At: paneNow} }
	m = prefsShell(o, 100, 30)
	keys(m, "f2")
	rechecked(m)
	if s := prose(m); strings.Contains(s, "which is missing") {
		t.Errorf("after a recheck:\n%s", s)
	}
}
