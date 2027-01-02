package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Reload and edit in the Preferences (docs/DESIGN.md §8.14; slice M2.2h2,
// the M2.2h2 mockup's agreed options): r reads config.toml again and
// applies it, and e runs the editor on it and applies it when the editor
// exits with status 0 (decision 1A). Every setting of config.toml applies
// at once; a file that does not load keeps every setting and says why.
// The overlay stays open and marks the settings that changed (3A); a file
// changed since it was read is applied only by r, never by opening the
// overlay (4A). Without a config.toml, e first creates the starter file,
// every setting commented out (slice M2.2h6); the program never rewrites
// it (docs/DESIGN.md §7.1).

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
	return m.runEditor(c, func(err error, start time.Time) tea.Msg { return prefsEditedMsg{err, start} })
}

// runEditor gives the terminal to the editor's command c, for the
// Preferences' e and for the input's text (drafteditor.go); done makes the
// message of its exit.
func (m *Shell) runEditor(c *exec.Cmd, done func(error, time.Time) tea.Msg) tea.Cmd {
	// The editor reads the terminal itself, not the paste tap around it
	// (see Shell.term); a Stdin the command already has is kept.
	if c.Stdin == nil && m.term != nil {
		c.Stdin = m.term
	}
	start := m.clock()
	run := m.exec
	if run == nil {
		run = tea.ExecProcess
	}
	// F1: a SIGINT is the editor's from here until its exit is reported,
	// including the moment before it takes the terminal raw.
	undo := func() {}
	if p := m.opts.Prefs; p != nil && p.IgnoreInterrupt != nil {
		undo = sync.OnceFunc(p.IgnoreInterrupt())
		// An earlier editor whose exec Bubble Tea has not taken yet keeps its
		// undo too: RunShell lifts each ignore still in force.
		prev, this := m.prefsUndo, undo
		m.prefsUndo = func() {
			if prev != nil {
				prev()
			}
			this()
		}
	}
	m.handOver()
	return run(c, func(err error) tea.Msg {
		undo()
		return done(err, start)
	})
}

// prefsEdited takes the editor's exit: status 0 reloads, any other
// applies nothing, as git commit does.
func (m *Shell) prefsEdited(msg prefsEditedMsg) tea.Cmd {
	// N107: coming back from the editor is input, so the terminal is not
	// idle on return (docs/DESIGN.md §4.5). Nothing is read by it: the
	// Preferences still cover the pane until a key closes them. (An
	// editor in a window of its own, code -w, may have kept the user
	// elsewhere; Bubble Tea reports no focus while the editor runs.)
	m.resumed()
	m.prefsApplied = nil
	if msg.err != nil {
		name := m.editorName()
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
	// The marks of an apply, kept only when the file is as it was (an
	// editor's exit has cleared them already).
	applied := m.prefsApplied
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
	read := m.clock()
	if p := m.opts.Prefs; p != nil && !p.ReadAt.IsZero() {
		read = p.ReadAt
	}
	now := m.when(read)
	changed := prefsDiff(was, m.opts.Prefs)
	quick := func() prefsNotice {
		return prefsNotice{kind: noticeWarn, text: m.editorName() + ` returned at once. If it opens a window, set $VISUAL to a command that waits for it, such as "code -w".`}
	}
	switch {
	case created && len(changed) == 0:
		// The starter file, as made (slice M2.2h6).
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Created at " + now + ": no setting changed."}}
		if msg.quick {
			m.prefsNotices = append(m.prefsNotices, quick())
		}
	case created:
		m.prefsApplied, m.prefsAt = changed, read
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Created at " + now + " and applied: " + strings.Join(changed, ", ") + "."}}
	case r.Same && len(applied) > 0:
		// The edit is in effect: "nothing has changed" would read as if
		// it were lost.
		m.prefsApplied = applied
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Already applied at " + m.when(m.prefsAt) + ": " + strings.Join(applied, ", ") + "."}}
	case r.Same && msg.quick:
		m.prefsNotices = []prefsNotice{
			{kind: noticeOK, text: "Read again at " + now + ": nothing has changed."},
			quick(),
		}
	case r.Same:
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Read again at " + now + ": nothing has changed."}}
	case len(changed) == 0:
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Read again at " + now + ": no setting changed."}}
	default:
		m.prefsApplied, m.prefsAt = changed, read
		m.prefsNotices = []prefsNotice{{kind: noticeOK, text: "Applied at " + now + ": " + strings.Join(changed, ", ") + "."}}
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
// attended times, the outputs and what rings, title_unread, return_key, mouse, and the
// input history's limit; the environment's
// (NO_COLOR) stays. The status record goes when notify leaves "status"
// out, and the terminal is asked again when it is put back; its name, for
// the banner, is asked once in a run (bannerQuery). The timers
// and the counts follow on their own: the update that ends here sets the
// attended tick from the new times, and the record counts again under the
// new notify_about.
func (m *Shell) applyOptions(n Options) tea.Cmd {
	was := m.opts
	// M4.3a, B3, M4.3b, B3, B10: at once, holding the pane's place, which the
	// rows of pictures opened by themselves change in ASCII mode too.
	m.holdRows(was.AutoShow || n.AutoShow, func() {
		m.opts.ASCII, m.opts.AutoDownload, m.opts.AutoShow = n.ASCII, n.AutoDownload, n.AutoShow
		if n.AutoDownload != was.AutoDownload || n.AutoShow != was.AutoShow {
			m.autoChanged(n.AutoDownload)
		}
	})
	m.opts.AwayAfter, m.opts.IdleAfter = n.AwayAfter, n.IdleAfter
	m.opts.Bell, m.opts.Status, m.opts.NotifyAbout = n.Bell, n.Status, n.NotifyAbout
	m.opts.Banner, m.opts.Prefs = n.Banner, n.Prefs
	m.opts.TitleUnread = n.TitleUnread // M3.11a, B8: at once
	if n.TitleUnread != was.TitleUnread {
		// On: the count that ends this update shows at once. Off: the plain
		// title, and nothing held.
		m.winTitle = titleState{fresh: n.TitleUnread}
	}
	m.opts.UpEditsLast = n.UpEditsLast // M3.5a3, B9: applies without a restart
	m.opts.LinksOff = n.LinksOff       // M3.10l, B9: the next frame has it
	if n.ASCII != was.ASCII {
		// The ellipsis a long room title is cut with changed (M3.10g, B3).
		for i := range m.servers {
			m.servers[i].learned.changed = true
			m.noteTitles(i)
		}
	}
	if n.InputHistory != was.InputHistory {
		// A lower limit drops the oldest entries at once (history.go, B4).
		m.opts.InputHistory = n.InputHistory
		m.history.trim(m.historyLimit())
	}
	if n.MouseOff != was.MouseOff || prefMouse(n) != prefMouse(was) {
		// B9 of slice M2.4g: the file changed mouse: it wins over /mouse;
		// a reload that leaves it keeps its toggle.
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
		return tea.Batch(m.statusQuery(), m.bannerQuery())
	}
	return m.bannerQuery()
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
		{"title_unread", ascii(a.TitleUnread), ascii(b.TitleUnread)},
		{"away_after", a.AwayAfter.String(), b.AwayAfter.String()},
		{"idle_after", a.IdleAfter.String(), b.IdleAfter.String()},
		{"ascii", ascii(a.ASCII), ascii(b.ASCII)},
		{"mouse", ascii(a.Mouse), ascii(b.Mouse)},
		{"terminal_links", ascii(a.TerminalLinks), ascii(b.TerminalLinks)},
		{"auto_pictures", a.AutoPictures, b.AutoPictures},
		{"return_key", a.ReturnKey, b.ReturnKey},
		{"input_history_mib", mib(a.InputHistoryMiB), mib(b.InputHistoryMiB)},
		{"up_edits_last", ascii(a.UpEditsLast), ascii(b.UpEditsLast)},
	} {
		if d.x != d.y {
			out = append(out, d.name)
		}
	}
	return out
}

// prefMouse is mouse as config.toml sets it: "" when unset, so that a
// file that comes to set true wins over /mouse too (slice M2.4g, B9).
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
