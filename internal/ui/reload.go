package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Reload and edit in the Preferences (docs/DESIGN.md §8.14; slice M2.2h2,
// the M2.2h2 mockup's agreed options): r reads config.toml again and
// applies it, and e runs the editor on it and applies it when the editor
// exits with status 0 (decision 1A). Every setting of config.toml but
// crash_reports (read at the start only) applies at once; a file that
// does not load keeps every setting and says why. The overlay stays open
// and marks the settings that changed (3A); a file changed since it was
// read is applied only by r, never by opening the overlay (4A). Without
// a config.toml, e first creates the starter file, every setting
// commented out (slice M2.2h6); the program never rewrites it
// (docs/DESIGN.md §7.1).

// quickEditor is how soon an editor that exits leaves the file unchanged
// before the Preferences say it may not wait (EDITOR=code, without -w).
const quickEditor = time.Second

// prefsNotice is one line the last reload or edit left at the top of the
// Preferences: an error, a hint, or what was applied (✓).
type prefsNotice struct {
	kind noticeKind
	text string
}

type noticeKind uint8

const (
	noticeErr  noticeKind = iota // red, !: nothing was applied
	noticeWarn                   // yellow, !: a hint
	noticeOK                     // green, ✓: read, and applied
)

// prefsReloadMsg is reload n's answer; quick: it follows an editor that
// exited within quickEditor.
type prefsReloadMsg struct {
	n     int
	r     PrefsReload
	quick bool
}

// prefsEditedMsg says the editor exited: err as tea.ExecProcess gave it,
// after start.
type prefsEditedMsg struct {
	err   error
	start time.Time
}

// reloadPrefs reads config.toml again, off the update loop.
func (m *Shell) reloadPrefs(quick bool) tea.Cmd {
	p := m.opts.Prefs
	if p == nil || p.Reload == nil {
		return nil
	}
	// Each reload runs on its own: only the last one asked for is applied,
	// so an older file never lands last (found by the code review).
	m.prefsReloads++
	n, reload := m.prefsReloads, p.Reload
	return func() tea.Msg { return prefsReloadMsg{n, reload(), quick} }
}

// editPrefs gives the terminal to the editor on config.toml.
func (m *Shell) editPrefs() tea.Cmd {
	p := m.opts.Prefs
	if p == nil || p.Edit == nil {
		return nil
	}
	c, created, err := p.Edit()
	m.prefsCreated = created
	// A link to a missing file: the editor may create its target, so
	// from now on e edits it (the re-check).
	m.prefsMade = m.prefsMade || created || p.Link != ""
	if err != nil {
		m.prefsNotices = []prefsNotice{{text: "The editor did not run: " + err.Error()}}
		m.prefsApplied = nil
		return nil
	}
	start := m.clock()
	run := m.exec
	if run == nil {
		run = tea.ExecProcess
	}
	return run(c, func(err error) tea.Msg { return prefsEditedMsg{err, start} })
}

// prefsEdited takes the editor's exit: status 0 reloads, any other
// applies nothing, as git commit does.
func (m *Shell) prefsEdited(msg prefsEditedMsg) tea.Cmd {
	// N107: coming back from the editor is input, so the terminal is not
	// idle on return (docs/DESIGN.md §4.5). Nothing is read by it: the
	// Preferences still cover the pane until a key closes them. (An
	// editor in a window of its own, code -w, may have kept the user
	// elsewhere; Bubble Tea reports no focus while the editor runs.)
	m.lastInput = m.clock()
	m.prefsApplied = nil
	if msg.err != nil {
		name := "Your editor"
		if p := m.opts.Prefs; p != nil && p.Editor != "" {
			name += " (" + p.Editor + ")"
		}
		var exit *exec.ExitError
		switch {
		case errors.As(msg.err, &exit) && exit.ExitCode() == 127:
			// sh: the command was not found.
			m.prefsNotices = []prefsNotice{{text: name + " was not found: nothing applied. Set $VISUAL or $EDITOR."}}
		case errors.As(msg.err, &exit) && exit.ExitCode() > 0:
			m.prefsNotices = []prefsNotice{{text: fmt.Sprintf("%s exited with status %d: nothing applied.", name, exit.ExitCode())}}
		case errors.As(msg.err, &exit):
			// -1: a signal ended it (the code review).
			m.prefsNotices = []prefsNotice{{text: name + " was stopped (" + exit.String() + "): nothing applied."}}
		default:
			// It did not start, or it ran and the terminal could not be
			// taken back: what it saved, r applies (the code review).
			m.prefsNotices = []prefsNotice{{text: name + " did not run, or the terminal could not be restored after it: " +
				strings.TrimSuffix(msg.err.Error(), ".") + ". Nothing applied; r applies the file."}}
		}
		if m.prefsCreated {
			// The starter file stays, and sets nothing (the M2.2h6
			// mockup's decision 4A).
			m.prefsCreated = false
			m.prefsNotices[0].text += " config.toml was created, every setting commented out."
		}
		return nil
	}
	return m.reloadPrefs(m.clock().Sub(msg.start) < quickEditor)
}

// prefsReloaded applies a reload's answer: the new settings, or why not.
func (m *Shell) prefsReloaded(msg prefsReloadMsg) tea.Cmd {
	if msg.n != m.prefsReloads {
		return nil // a later reload was asked for
	}
	r := msg.r
	created := m.prefsCreated
	m.prefsCreated = false
	m.prefsApplied = nil
	m.prefsChange = PrefsChange{}
	// A recheck still in flight compares with the file as it was: its
	// answer is not taken (found by the code review).
	m.prefsOpen++
	if r.Err != "" {
		var at string
		if p := m.opts.Prefs; p != nil && p.Found {
			at = " In effect: as read at " + m.when(p.ReadAt) + "."
		} else {
			at = " In effect: the defaults."
		}
		if created {
			// The file stays, as the editor left it: e edits it, and
			// the hint says so (prefsMade stays; the code review).
			at += " config.toml was created."
		}
		m.prefsNotices = []prefsNotice{{text: "Not applied: " + r.Err + "." + at + m.editAgain()}}
		return nil
	}
	m.prefsMade = false
	was := m.opts.Prefs
	cmd := m.applyOptions(r.Opts)
	now := m.when(m.clock())
	if p := m.opts.Prefs; p != nil && !p.ReadAt.IsZero() {
		now = m.when(p.ReadAt)
	}
	changed := prefsDiff(was, m.opts.Prefs)
	// crash_reports is read at the start only: never applied here, and
	// said so when the file now differs from what is in effect (the code
	// review; set back, nothing waits for a restart).
	restart := false
	if p := m.opts.Prefs; p != nil && slices.Contains(changed, "crash_reports") {
		restart = (p.CrashReports != nil && *p.CrashReports) != p.CrashReportsOn
	}
	changed = slices.DeleteFunc(changed, func(s string) bool { return s == "crash_reports" })
	const atRestart = ": crash_reports changes when apron-tui restarts."
	quick := func() prefsNotice {
		editor := "Your editor"
		if p := m.opts.Prefs; p != nil && p.Editor != "" {
			editor += " (" + p.Editor + ")"
		}
		return prefsNotice{kind: noticeWarn, text: editor + ` returned at once. If it opens a window, set $VISUAL to a command that waits for it, such as "code -w".`}
	}
	switch {
	case created && len(changed) == 0:
		// The starter file, as made (slice M2.2h6), or with only
		// crash_reports set.
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Created at " + now + ": no setting changed."}}
		if restart {
			m.prefsNotices[0] = prefsNotice{kind: noticeWarn, text: "Created at " + now + atRestart}
			restart = false
		}
		if msg.quick {
			m.prefsNotices = append(m.prefsNotices, quick())
		}
	case created:
		m.prefsApplied = changed
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Created at " + now + " and applied: " + strings.Join(changed, ", ") + "."}}
	case r.Same && msg.quick:
		m.prefsNotices = []prefsNotice{
			{kind: noticeOK, text: "Read again at " + now + ": nothing has changed."},
			quick(),
		}
	case r.Same:
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Read again at " + now + ": nothing has changed."}}
	case len(changed) == 0 && restart:
		m.prefsNotices = []prefsNotice{{kind: noticeWarn, text: "Read again at " + now + atRestart}}
		restart = false
	case len(changed) == 0:
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Read again at " + now + ": no setting changed."}}
	default:
		m.prefsApplied = changed
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Applied at " + now + ": " + strings.Join(changed, ", ") + "."}}
	}
	if restart {
		m.prefsNotices = append(m.prefsNotices, prefsNotice{kind: noticeWarn, text: "crash_reports changes when apron-tui restarts."})
	}
	if n := m.opts.Note; n != "" && m.opts.Prefs != nil && (was == nil || !slices.Equal(was.Notify, m.opts.Prefs.Notify)) {
		// What notify asks for that this build cannot do yet (osc9, osc777).
		m.prefsNotices = append(m.prefsNotices, prefsNotice{kind: noticeWarn, text: n})
	}
	return cmd
}

// editAgain is the hint after a file that does not load: " e edits it
// again.", when there is an editor.
func (m *Shell) editAgain() string {
	if p := m.opts.Prefs; p != nil && p.Edit != nil {
		return " e edits it again."
	}
	return ""
}

// applyOptions puts in effect what config.toml sets in n: the glyphs, the
// attended times, the outputs and what rings, return_key, mouse, and the
// input history's limit; the environment's
// (NO_COLOR) stays. The status record goes when notify leaves "status"
// out, and the terminal is asked again when it is put back. The timers
// and the counts follow on their own: the update that ends here sets the
// attended tick from the new times, and the record counts again under the
// new notify_about.
func (m *Shell) applyOptions(n Options) tea.Cmd {
	was := m.opts
	m.opts.ASCII, m.opts.AwayAfter, m.opts.IdleAfter = n.ASCII, n.AwayAfter, n.IdleAfter
	m.opts.Bell, m.opts.Status, m.opts.NotifyAbout = n.Bell, n.Status, n.NotifyAbout
	m.opts.Note, m.opts.Prefs = n.Note, n.Prefs
	if n.InputHistory != was.InputHistory {
		// A lower limit drops the oldest entries at once (history.go, B4).
		m.opts.InputHistory = n.InputHistory
		m.history.trim(m.historyLimit())
	}
	if n.MouseOff != was.MouseOff || prefMouse(n) != prefMouse(was) {
		// B9 of slice M2.4g: the file changed mouse: it wins over Ctrl+Y
		// and /mouse; a reload that leaves it keeps their toggle.
		m.opts.MouseOff, m.mouseOff = n.MouseOff, n.MouseOff
	}
	if n.ReturnLF != was.ReturnLF || prefReturn(n) != prefReturn(was) {
		// The file changed return_key: it wins over /set return (input.go).
		m.opts.ReturnLF, m.returnSet = n.ReturnLF, returnFromConfig
	}
	switch {
	case was.Status && !n.Status:
		st := &m.record
		if st.answer == statusYes {
			st.shown = &tea.ProgramStatus{State: tea.ProgramStateClear, ID: StatusID}
			st.at = time.Time{}
		}
		st.answer, st.shownCounts = statusNo, statusCounts{}
	case !was.Status && n.Status:
		return m.statusQuery()
	}
	return nil
}

// prefsDiff names the settings of config.toml that differ between a and
// b, in the overlay's order.
func prefsDiff(a, b *Prefs) []string {
	if a == nil {
		a = &Prefs{}
	}
	if b == nil {
		b = &Prefs{}
	}
	list := func(v []string) string {
		if v == nil {
			return "unset"
		}
		return tomlList(v)
	}
	ascii := func(v *bool) string {
		if v == nil {
			return "unset"
		}
		return fmt.Sprint(*v)
	}
	mib := func(v *int) string {
		if v == nil {
			return "unset"
		}
		return fmt.Sprint(*v)
	}
	var out []string
	for _, d := range []struct {
		name string
		x, y string
	}{
		{"notify", list(a.Notify), list(b.Notify)},
		{"notify_about", list(a.NotifyAbout), list(b.NotifyAbout)},
		{"away_after", a.AwayAfter.String(), b.AwayAfter.String()},
		{"idle_after", a.IdleAfter.String(), b.IdleAfter.String()},
		{"ascii", ascii(a.ASCII), ascii(b.ASCII)},
		{"mouse", ascii(a.Mouse), ascii(b.Mouse)},
		{"return_key", a.ReturnKey, b.ReturnKey},
		{"input_history_mib", mib(a.InputHistoryMiB), mib(b.InputHistoryMiB)},
		{"crash_reports", ascii(a.CrashReports), ascii(b.CrashReports)},
	} {
		if d.x != d.y {
			out = append(out, d.name)
		}
	}
	return out
}

// prefMouse is mouse as config.toml sets it: "" when unset, so that a
// file that comes to set true wins over Ctrl+Y too (slice M2.4g, B9).
func prefMouse(o Options) string {
	if o.Prefs == nil || o.Prefs.Mouse == nil {
		return ""
	}
	return fmt.Sprint(*o.Prefs.Mouse)
}

// prefReturn is return_key as config.toml sets it: "" when unset, so that
// a file that comes to set "cr" wins over /set return lf too.
func prefReturn(o Options) string {
	if o.Prefs == nil {
		return ""
	}
	return o.Prefs.ReturnKey
}
