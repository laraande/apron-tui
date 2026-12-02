package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// `apron-tui keys --record` (docs/TERMINALS.md): it walks through
// keySteps and keeps the raw bytes of each step. The steps are cut by
// time: a step ends when its bytes judge as expected (after a short grace
// for trailing bytes), when the input has been quiet for stepQuiet after
// the first byte, or as missing when nothing arrives in stepWait. Ctrl+C
// quits without saving, except at the Ctrl+C step; it is recognized in the
// raw bytes, so it does not race with the step that is being cut.

const (
	startupWait = 700 * time.Millisecond // replies to Bubble Tea's queries
	stepWait    = 15 * time.Second
	stepQuiet   = 1500 * time.Millisecond
	stepGrace   = 150 * time.Millisecond
	focusWait   = 30 * time.Second // switching away and back takes a while
)

// rawMsg is a read of the terminal input, from the tap.
type rawMsg []byte

// recTick ends a wait; gen tells a stale tick from the current one.
type recTick struct {
	gen  int
	kind recWait
}

type recWait uint8

const (
	waitStartup recWait = iota
	waitFirst           // no byte yet: stepWait, then missing
	waitQuiet           // bytes came: stepQuiet after the last one
	waitGrace           // judged complete: stepGrace for trailing bytes
)

type recordModel struct {
	now     func() time.Time
	rec     Recording
	step    int // index into keySteps; len(keySteps) when done
	started bool
	buf     []byte
	gen     int
	results []string // lines shown for finished steps
	aborted bool
	width   int
	height  int
	skip    map[string]bool // steps left out (not recorded)
}

func newRecordModel(now func() time.Time, terminal, term string, skip []string) *recordModel {
	m := &recordModel{
		now:    now,
		rec:    Recording{Terminal: terminal, Term: term, Steps: map[string]recordedStep{}},
		width:  80,
		height: 24,
		skip:   map[string]bool{},
	}
	for _, id := range skip {
		m.skip[id] = true
	}
	m.skipAhead()
	return m
}

// skipAhead moves past skipped steps.
func (m *recordModel) skipAhead() {
	for m.step < len(keySteps) && m.skip[keySteps[m.step].id] {
		m.step++
	}
}

func (m *recordModel) Init() tea.Cmd { return m.wait(waitStartup, startupWait) }

func (m *recordModel) wait(kind recWait, d time.Duration) tea.Cmd {
	m.gen++
	gen := m.gen
	return tea.Tick(d, func(time.Time) tea.Msg { return recTick{gen: gen, kind: kind} })
}

func (m *recordModel) current() keyStep { return keySteps[m.step] }

func (m *recordModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyboardEnhancementsMsg:
		m.rec.Enhancements = msg.Flags
	case tea.InterruptMsg:
		m.aborted = true
		return m, tea.Quit
	case rawMsg:
		return m, m.raw([]byte(msg))
	case recTick:
		if msg.gen != m.gen {
			return m, nil
		}
		switch msg.kind {
		case waitStartup:
			m.started = true
			if m.step == len(keySteps) {
				return m, tea.Quit
			}
			return m, m.wait(waitFirst, m.firstWait())
		case waitFirst:
			m.finish(recordedStep{missing: true})
		default:
			m.finish(recordedStep{bytes: m.buf})
		}
		if m.step == len(keySteps) {
			return m, tea.Quit
		}
		return m, m.wait(waitFirst, m.firstWait())
	}
	return m, nil
}

func (m *recordModel) firstWait() time.Duration {
	if m.current().kind == stepFocus {
		return focusWait
	}
	return stepWait
}

// raw takes a read of the input.
func (m *recordModel) raw(b []byte) tea.Cmd {
	if !m.started || m.step == len(keySteps) {
		m.rec.Startup = append(m.rec.Startup, b...)
		return nil
	}
	s := m.current()
	if s.id != "ctrl+c" && isCtrlC(b, m.rec.Term) {
		m.aborted = true
		return tea.Quit
	}
	m.buf = append(m.buf, b...)
	if judge(s, recordedStep{bytes: m.buf}, true, m.rec.Term).state == stateOK {
		return m.wait(waitGrace, stepGrace)
	}
	if s.kind == stepFocus {
		// Focus out comes first, focus in maybe much later: wait for both.
		return m.wait(waitQuiet, focusWait)
	}
	return m.wait(waitQuiet, stepQuiet)
}

func isCtrlC(b []byte, term string) bool {
	for _, ev := range decodeInput(b, term) {
		if k, ok := ev.(uv.KeyPressEvent); ok && uv.Key(k).Keystroke() == "ctrl+c" {
			return true
		}
	}
	return false
}

// finish records the current step and moves to the next.
func (m *recordModel) finish(st recordedStep) {
	s := m.current()
	if s.kind == stepPaste && !st.missing {
		st.bytes = maskPaste(st.bytes)
	}
	m.rec.Steps[s.id] = st
	r := judge(s, st, true, m.rec.Term)
	m.results = append(m.results, fmt.Sprintf("%-12s %s", s.id, plainCell(r)))
	m.buf = nil
	m.step++
	m.skipAhead()
}

// plainCell is a result for the screen (no Markdown).
func plainCell(r stepResult) string {
	switch r.state {
	case stateOK:
		return "✓"
	case stateOther:
		return "arrived as: " + r.got
	}
	return "missing"
}

func (m *recordModel) View() tea.View {
	w := max(m.width, 20)
	var lines []string
	head := fmt.Sprintf("apron-tui keys --record · step %d of %d · Ctrl+C quits without saving", min(m.step+1, len(keySteps)), len(keySteps))
	lines = append(lines, wrap(head, w)...)
	switch {
	case !m.started:
		lines = append(lines, "Starting…")
	case m.step < len(keySteps):
		s := m.current()
		lines = append(lines, wrap("» "+s.prompt, w)...)
		if len(m.buf) > 0 {
			lines = append(lines, "  got something; waiting for the rest…")
		} else {
			lines = append(lines, fmt.Sprintf("  waiting (nothing in %d s counts as missing)", int(m.firstWait().Seconds())))
		}
	default:
		lines = append(lines, "Done.")
	}
	lines = append(lines, strings.Repeat("─", w))
	rows := max(m.height-len(lines), 1)
	from := max(len(m.results)-rows, 0)
	lines = append(lines, m.results[from:]...)
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.TrimRight(sanitize.Fit(sanitize.Line(l), w).String(), " "))
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

// ErrUnknownStep is returned by RunKeysRecord for a skip id that is not a
// step.
var ErrUnknownStep = errors.New("unknown step")

// StepIDs lists the ids of the recording script, for --skip.
func StepIDs() []string {
	ids := make([]string, len(keySteps))
	for i, s := range keySteps {
		ids[i] = s.id
	}
	return ids
}

// ErrRecordAborted is returned by RunKeysRecord when the user quit before
// the last step; nothing is to be saved.
var ErrRecordAborted = errors.New("recording stopped before the last step")

// RunKeysRecord runs the recording script on the terminal in and out and
// returns the recording; terminal names the terminal and term is $TERM.
// Steps in skip are not run and stay out of the recording.
// The caller adds the date and version and saves it.
func RunKeysRecord(ctx context.Context, in *os.File, out io.Writer, terminal, term string, skip []string) (*Recording, error) {
	for _, id := range skip {
		if _, ok := stepByID(id); !ok {
			return nil, fmt.Errorf("%w %q", ErrUnknownStep, id)
		}
	}
	tap := &tapFile{File: in}
	m := newRecordModel(time.Now, terminal, term, skip)
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(tap), tea.WithOutput(out))
	tap.raw = func(b []byte) { p.Send(rawMsg(b)) }
	final, err := p.Run()
	if fm, ok := final.(*recordModel); ok && fm != nil {
		m = fm
	}
	if err != nil && !(errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil) {
		return nil, err
	}
	if m.aborted || m.step < len(keySteps) {
		return nil, ErrRecordAborted
	}
	return &m.rec, nil
}
