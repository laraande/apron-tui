package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/safeopen"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Ctrl+X Ctrl+E and Ctrl+G: the input's text in the editor (slice M4.1d2,
// docs/briefs/M4.1d2.md; docs/DESIGN.md §8.3). The text goes to draft.md in
// a folder of its own, the editor runs on it as the Preferences' does
// (runEditor), and a changed file comes back into the input where the text
// came from, else to Ctrl+Y. Nothing is sent.

const (
	draftFileName = "draft.md"
	// draftFileBytes is the most bytes a text that can come back holds:
	// four for each character of the input's limit (B9).
	draftFileBytes = 4 * maxDraft
	// returnGap is the longest time between two Returns of a key held down
	// (B17).
	returnGap = 200 * time.Millisecond
)

// draftJob is one run of the editor on the input's text: where the text
// was, and its file.
type draftJob struct {
	// ref, edit and slash say which text it was: the room's draft, the edit
	// or thread's title, or the command line (B8); roomless: no room was in
	// view.
	ref      roomRef
	roomless bool
	out      []rune // the text that went out
	picks    []string
	edit     *editDraft
	slash    *slashLine
	// keepTabs and title say how what comes back is cleaned (B7).
	keepTabs, title bool

	dir, path string
	written   []byte // the file as made
	// kept: the file stays, whatever it holds (B9).
	kept bool
	// ended: the editor's run is over, its return perhaps not taken (B17).
	ended bool
}

// editorReturnMsg says job's editor exited: err as tea.ExecProcess gave it,
// after start.
type editorReturnMsg struct {
	job   *draftJob
	err   error
	start time.Time
}

// barWords are a notice's words with their short form.
type barWords struct {
	text, short string
	st          style
}

// editorWords are what a return says (sayEditor). job is set where the text
// did not go back in: Ctrl+Y puts text in, and job's folder goes once the
// bar has said so (B8, B16).
type editorWords struct {
	barWords
	job  *draftJob
	text []rune
}

// sayLater has sayEditor say w at the end of this update, or later.
func (m *Shell) sayLater(w barWords) { m.editorSay = &editorWords{barWords: w} }

// sayEditor says the words of a return: once no question is open, in place
// of the answer's own words (B8), and once those of an upload that failed
// or was cancelled are gone (B19). Where apron-tui is ending they are not said, and the file
// stays (B16). While another editor is asked for or runs they wait too: its
// text may take this one's place in Ctrl+Y, and this one's file then stays.
func (m *Shell) sayEditor() tea.Cmd {
	w := m.editorSay
	if w == nil || m.confirm != nil || m.draftJob != nil || m.ending() || m.failSaid != nil && m.notice == m.failSaid {
		return nil
	}
	m.editorSay = nil
	if w.job != nil {
		// Again: the key that ended the wait may have been a Ctrl+K.
		m.yankFrom(w.job, w.text)
		m.draftFiles = slices.DeleteFunc(m.draftFiles, func(j *draftJob) bool { return j == w.job })
		w.job.remove()
	}
	return m.sayWords(w.barWords)
}

// yankFrom has Ctrl+Y put in text, which came back from j's editor; a Ctrl+K
// joins nothing to it.
func (m *Shell) yankFrom(j *draftJob, text []rune) {
	m.yank, m.yankLeft = text, nil
	m.yankPicks, m.yankRef = j.picks, j.ref
}

// ending reports that apron-tui was told to end, by the user or from
// outside: what goes into the input now goes with it (B13, B16).
func (m *Shell) ending() bool { return m.quitting || m.stopping != nil && m.stopping() }

// endNow ends apron-tui.
func (m *Shell) endNow() tea.Cmd {
	m.quitting = true
	return tea.Quit
}

// strayReturn reports that the key k is a Return meant for the editor, such
// as the second Enter of :wq (B17): one within discardWait of the editor's
// end, since a held key's first repeat can come 660 ms after the press, one
// held down since, and any before the return is taken. A \n is one too, also
// with keyboard enhancements: a Return typed before the terminal is raw again
// arrives as that.
func (m *Shell) strayReturn(k string) bool {
	return (k == "enter" || k == "ctrl+j") &&
		(m.within(m.editorEnd, discardWait) || m.within(m.strayAt, returnGap) || m.draftJob != nil && m.draftJob.ended)
}

// sayWords shows w.
func (m *Shell) sayWords(w barWords) tea.Cmd {
	cmd := m.say(w.text, w.st)
	m.notice.short = sanitize.Line(w.short)
	return cmd
}

// editorPrefix is Ctrl+X (B2): the next key may be Ctrl+E.
func (m *Shell) editorPrefix() tea.Cmd {
	cmd := m.sayWords(barWords{"Ctrl+X" + m.glyphs().sep + "then Ctrl+E for your editor", "Ctrl+E: editor", stPlain})
	m.editorWait = m.clock()
	return cmd
}

// editorKey is the key k while the input waits after Ctrl+X (B2, B3). done
// is false for a key that does its own work.
func (m *Shell) editorKey(msg tea.KeyPressMsg, k string) (cmd tea.Cmd, done bool) {
	switch {
	case k == "ctrl+e":
		return m.openDraftEditor(), true
	case k == "esc":
		return nil, true
	case msg.Mod&tea.ModAlt != 0 && lookup(k, modeInput, len(m.draft) == 0) == 0:
		// The Esc only ends the wait, and the key alone does its work.
		plain := withoutAlt(msg)
		switch plain.String() {
		case "ctrl+x", "ctrl+e", "ctrl+g":
			return nil, true
		}
		return m.key(plain), true
	}
	return nil, false
}

// openDraftEditor gives the terminal to the editor on the input's text
// (B1). A second one before the first has the terminal does nothing (B12).
func (m *Shell) openDraftEditor() tea.Cmd {
	p := m.opts.Prefs
	if p == nil || p.Draft == nil || m.draftJob != nil {
		return nil
	}
	m.closePath() // M4.2a5, B4: drawn or not
	if m.compShown() {
		m.comp.closed = true // B4
	}
	j := &draftJob{ref: m.draftAt, roomless: m.viewRoom(m.cur) == nil, out: m.draft, picks: m.picks, edit: m.edit, slash: m.slash,
		keepTabs: m.editing(), title: m.titling(), written: []byte(string(m.draft) + "\n")}
	if err := j.makeFile(); err != nil {
		return m.sayWords(barWords{"! can't open the editor: " + err.Error(), "! can't open the editor", stWarn})
	}
	m.draftJob = j // B10: nothing is read until the return is taken (inView)
	return m.runEditor(p.Draft(j.path), func(err error, start time.Time) tea.Msg {
		// Bubble Tea calls this on its event loop, as it does Update, before
		// it takes another message: also a key read since the terminal is
		// back finds these set (B17).
		j.ended, m.editorEnd = true, m.clock()
		return editorReturnMsg{j, err, start}
	})
}

// makeFile writes the text to draft.md, mode 0600, in a new folder of mode
// 0700, whatever the umask (B11).
func (j *draftJob) makeFile() (err error) {
	if j.dir, err = os.MkdirTemp("", "apron-tui-draft-"); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			j.remove()
		}
	}()
	if err := os.Chmod(j.dir, 0o700); err != nil {
		return err
	}
	j.path = filepath.Join(j.dir, draftFileName)
	f, err := os.OpenFile(j.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	_, err = f.Write(j.written)
	return errors.Join(err, f.Close())
}

// remove removes the folder, with what the editor left in it (B11).
func (j *draftJob) remove() { _ = os.RemoveAll(j.dir) }

// stays is what may hold a text of the user's: what is at the file's path
// or, where nothing is, the folder if something else is in it (B18); "" for
// neither.
func (j *draftJob) stays() string {
	if _, err := os.Lstat(j.path); err == nil {
		return j.path
	}
	in, err := os.ReadDir(j.dir)
	if len(in) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return j.dir
	}
	return ""
}

// read reads the file back, without waiting on a named pipe: a symlink or
// another file that is not ordinary is refused.
func (j *draftJob) read() ([]byte, error) {
	f, _, err := safeopen.Open(j.path, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readDraft(f, len(j.written))
}

// readDraft reads at most one byte more than a text can hold, or than the
// file held as written: what is cut short is too long, or changed (B9).
func readDraft(r io.Reader, written int) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, int64(max(draftFileBytes, written))+1))
}

// comesBack is the file's text as the input takes it (B7): cleaned as a
// paste is, one line break at its end dropped, a title in one line.
func (j *draftJob) comesBack(data []byte) []rune {
	s := string(data)
	if j.keepTabs {
		s = cleanKeepTabs(s)
	} else {
		s = cleanTyped(s)
	}
	s = strings.TrimSuffix(s, "\n")
	if j.title {
		s = oneTitleLine(s)
	}
	return []rune(s)
}

// takes is comesBack for a file within the limits of what can come back (B9).
func (j *draftJob) takes(data []byte) (text []rune, ok bool) {
	if len(data) > draftFileBytes {
		return nil, false
	}
	text = j.comesBack(data)
	return text, len(text) <= maxDraft
}

// textStill reports that j's text is still in the input, with no question
// open about it (B8).
func (m *Shell) textStill(j *draftJob) bool {
	return m.confirm == nil && m.cur == j.ref && m.draftAt == j.ref && m.edit == j.edit && m.slash == j.slash &&
		slices.Equal(m.draft, j.out) && !(j.roomless && m.viewRoom(m.cur) != nil)
}

// editorName is what the bar calls the editor.
func (m *Shell) editorName() string {
	if p := m.opts.Prefs; p != nil && p.Editor != "" {
		return "Your editor (" + p.Editor + ")"
	}
	return "Your editor"
}

// editorReturned takes the editor's exit (B5–B11, B14); sayEditor says its
// words.
func (m *Shell) editorReturned(msg editorReturnMsg) {
	// N107: the return is input, but reads nothing: that waits for the next
	// key, as after a sign-in (B10).
	m.resumed()
	m.chosen = false
	j := msg.job
	if m.draftJob == j {
		m.draftJob = nil
	}
	data, err := j.read()
	if err != nil {
		if j.stays() != "" {
			m.keepFile(j)
		} else {
			j.remove()
		}
		m.sayLater(barWords{"! can't read the text back: " + err.Error(), "! can't read the text back", stWarn})
		return
	}
	if bytes.Equal(data, j.written) {
		m.editorUnchanged(j, msg)
		return
	}
	text, ok := j.takes(data)
	if !ok {
		m.keepFile(j)
		m.sayLater(barWords{"! too long for the input: kept in " + j.path, "! too long: quit shows its file", stWarn})
		return
	}
	if m.ending() {
		m.keepFile(j)
		return
	}
	if !m.textStill(j) {
		if len(text) == 0 {
			j.remove()
			return // N207: nothing to put in: Ctrl+Y keeps what it held
		}
		m.yankFrom(j, text)
		m.draftFiles = append(m.draftFiles, j) // until the words are said (B16)
		m.editorSay = &editorWords{barWords{"your text did not go back in" + m.glyphs().sep + "Ctrl+Y puts it here", "Ctrl+Y puts your text in", stPlain}, j, text}
		return
	}
	j.remove()
	was := m.draft
	m.change(undoOwn, 0, len(m.draft), text)
	m.setPos(len(m.draft))
	changed := first(was) != first(m.draft) || len(was) != len(m.draft)
	if changed {
		m.wrote = true
		m.compPasted() // B4
		m.userEmptiedSlash()
	}
	m.editorFailedWith(msg.err, changed && !(j.slash != nil && len(m.draft) == 0))
}

// editorFailedWith is what the bar says when changed text went into the
// input after an editor that did not end well (B6, B14); undo: Ctrl+Z takes
// it back.
func (m *Shell) editorFailedWith(err error, undo bool) {
	if err == nil {
		return
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		m.sayLater(barWords{"! the terminal could not be restored after your editor: " + err.Error(), "! terminal not restored", stWarn})
		return
	}
	what, short := " was stopped", "! editor stopped"
	if code := exit.ExitCode(); code > 0 {
		what, short = fmt.Sprintf(" exited with status %d", code), fmt.Sprintf("! editor: status %d", code)
	}
	text := "! " + m.editorName() + what
	if undo {
		text, short = text+m.glyphs().sep+"Ctrl+Z takes its text back", "Ctrl+Z takes it back"
	}
	m.sayLater(barWords{text, short, stWarn})
}

// editorUnchanged is a return with the file as it was (B11, B14): after
// status 0 the folder stays until the end, for an editor that did not wait.
func (m *Shell) editorUnchanged(j *draftJob, msg editorReturnMsg) {
	name := m.editorName()
	if msg.err == nil {
		m.draftFiles = append(m.draftFiles, j)
		if m.clock().Sub(msg.start) < quickEditor {
			m.sayLater(barWords{"! " + name + ` returned at once: it must wait, as "code -w" does`, "! the editor did not wait", stWarn})
		}
		return
	}
	j.remove()
	var exit *exec.ExitError
	var w barWords
	switch {
	case !errors.As(msg.err, &exit):
		w = barWords{text: "! " + name + " did not run, or the terminal could not be restored: " + msg.err.Error(), short: "! the editor did not run"}
	case exit.ExitCode() == 127: // sh: the command was not found
		w = barWords{text: "! " + name + " was not found: set $VISUAL or $EDITOR", short: "! no editor: set $EDITOR"}
	case exit.ExitCode() > 0:
		w = barWords{text: fmt.Sprintf("! %s exited with status %d: nothing changed", name, exit.ExitCode()), short: fmt.Sprintf("! editor: status %d", exit.ExitCode())}
	default:
		w = barWords{text: "! " + name + " was stopped: nothing changed", short: "! editor stopped"}
	}
	w.st = stWarn
	m.sayLater(w)
}

// keepFile keeps j's file, to be named when apron-tui ends (B9).
func (m *Shell) keepFile(j *draftJob) {
	j.kept = true
	m.draftFiles = append(m.draftFiles, j)
}

// endDraftFiles settles the folders still there when apron-tui ends, an
// editor's whose return was not taken, or whose words were not said, among
// them (B11, B13, B16), and gives the paths of what stays: a file, or its
// folder where only other files are in it (B18).
func (m *Shell) endDraftFiles() []string {
	jobs := m.draftFiles
	if m.draftJob != nil {
		jobs = append(jobs, m.draftJob)
	}
	m.draftFiles, m.draftJob = nil, nil
	var paths []string
	for _, j := range jobs {
		path := ""
		if data, err := j.read(); j.kept || err != nil || !bytes.Equal(data, j.written) {
			path = j.stays()
		}
		if path != "" {
			paths = append(paths, path)
		} else {
			j.remove()
		}
	}
	return paths
}
