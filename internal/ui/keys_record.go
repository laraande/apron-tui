package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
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
// raw bytes, so it does not race with the step that is being cut. Ctrl+B
// (no step asks for it) goes back one step. At the end, a review lists the
// steps that are not as expected, to record them again or save as they are.

const (
	startupWait = 700 * time.Millisecond // replies to Bubble Tea's queries
	stepWait    = 15 * time.Second
	stepQuiet   = 1500 * time.Millisecond
	stepGrace   = 150 * time.Millisecond
	focusWait   = 30 * time.Second // switching away and back takes a while
	pasteWait   = 60 * time.Second // time to find text to copy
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
	step    int   // index into keySteps of the current step; len(keySteps) when none
	queue   []int // steps after the current one, in order
	history []int // steps finished, in order, for Ctrl+B
	started bool
	buf     []byte
	gen     int
	results []result // finished steps, shown below the line
	aborted bool
	done    bool // finished and to be saved
	width   int
	height  int
	skip    map[string]bool // steps left out (not recorded)
	inPaste bool            // between the paste markers, across reads

	reviewing bool  // on the review screen
	review    []int // steps not as expected, in script order
	marked    map[int]bool
	cursor    int
}

type result struct {
	step int
	line string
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
	for i, st := range keySteps {
		if !m.skip[st.id] {
			m.queue = append(m.queue, i)
		}
	}
	m.next()
	return m
}

// next makes the first queued step the current one.
func (m *recordModel) next() {
	m.buf, m.inPaste = nil, false
	if len(m.queue) == 0 {
		m.step = len(keySteps)
		return
	}
	m.step, m.queue = m.queue[0], m.queue[1:]
}

// running reports whether a step is being recorded.
func (m *recordModel) running() bool { return m.started && m.step < len(keySteps) }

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
	case tea.KeyPressMsg:
		if m.reviewing {
			return m, m.reviewKey(msg)
		}
	case recTick:
		if msg.gen != m.gen {
			return m, nil
		}
		switch msg.kind {
		case waitStartup:
			m.started = true
			if m.step == len(keySteps) {
				return m, m.end()
			}
			return m, m.wait(waitFirst, m.firstWait())
		case waitFirst:
			m.finish(recordedStep{missing: true})
		default:
			m.finish(recordedStep{bytes: m.buf})
		}
		if m.step == len(keySteps) {
			return m, m.end()
		}
		return m, m.wait(waitFirst, m.firstWait())
	}
	return m, nil
}

func (m *recordModel) firstWait() time.Duration {
	switch m.current().kind {
	case stepFocus:
		return focusWait
	case stepPaste:
		return pasteWait
	}
	return stepWait
}

// raw takes a read of the input. The read is cut into events first, and
// the current step keeps only its own kind (filter): a late reply to the
// start-up queries, a focus report, a click, or wheel momentum cannot fill
// a key step and shift the rest of the script.
func (m *recordModel) raw(b []byte) tea.Cmd {
	keep, reply, ctrlC, back := m.filter(b)
	m.rec.Startup = append(m.rec.Startup, reply...)
	if ctrlC && !(m.running() && m.current().id == "ctrl+c") {
		m.aborted = true
		return tea.Quit
	}
	if back && m.running() {
		return m.back()
	}
	if !m.running() || len(keep) == 0 {
		return nil
	}
	s := m.current()
	if s.kind == stepText && slices.ContainsFunc(typedKeys(keep, m.rec.Term), isBackspace) {
		// A wrong key: Backspace starts the typing step over.
		m.buf = nil
		return m.wait(waitFirst, stepWait)
	}
	repeats := s.kind == stepWheel || s.kind == stepFocus
	if repeats && judge(s, recordedStep{bytes: m.buf}, true, m.rec.Term).state == stateOK {
		// Wheel momentum and repeated focus reports: absorbed, not saved
		// (a trackpad flick is hundreds of events); end once they stop.
		return m.wait(waitQuiet, stepQuiet)
	}
	m.buf = append(m.buf, keep...)
	ok := judge(s, recordedStep{bytes: m.buf}, true, m.rec.Term).state == stateOK
	switch {
	case ok && repeats:
		return m.wait(waitQuiet, stepQuiet)
	case ok:
		return m.wait(waitGrace, stepGrace)
	case s.kind == stepText:
		// Still typing (maybe looking for ? on another keyboard layer), or
		// a wrong key and time to press Backspace.
		return m.wait(waitQuiet, stepWait)
	case s.kind == stepFocus:
		// Focus out comes first, focus in maybe much later.
		return m.wait(waitQuiet, focusWait)
	}
	return m.wait(waitQuiet, stepQuiet)
}

// typedKeys is the key presses in b, as uv names them ("j", "?", "enter").
func typedKeys(b []byte, term string) []string {
	var keys []string
	for _, ev := range decodeInput(b, term) {
		if k, ok := ev.(uv.KeyPressEvent); ok {
			keys = append(keys, uv.Key(k).String())
		}
	}
	return keys
}

func isBackspace(k string) bool { return k == "backspace" || k == "ctrl+h" }

// filter cuts b into events and returns the bytes the current step keeps,
// the bytes of replies to queries (for Startup), and whether Ctrl+C or
// Ctrl+B was pressed (outside a paste; Ctrl+B is never kept). Before the
// first step and after the last, nothing is kept. A paste is kept only at
// the paste step: anywhere else its text is dropped, never saved. The paste
// state lasts across reads.
func (m *recordModel) filter(b []byte) (keep, reply []byte, ctrlC, back bool) {
	kind := stepKind(255) // none
	if m.running() {
		kind = m.current().kind
	}
	var d uv.EventDecoder
	for len(b) > 0 {
		n, ev := d.Decode(b)
		if n <= 0 {
			n = len(b)
		}
		piece := b[:n]
		b = b[n:]
		var want bool
		switch e := ev.(type) {
		case uv.PasteStartEvent:
			m.inPaste = true
			want = kind == stepPaste
		case uv.PasteEndEvent:
			m.inPaste = false
			want = kind == stepPaste
		case uv.FocusEvent, uv.BlurEvent:
			want = kind == stepFocus
		case uv.MouseWheelEvent:
			want = kind == stepWheel
		case uv.MouseClickEvent, uv.MouseReleaseEvent:
			want = kind == stepClick
		case uv.MouseMotionEvent:
		case uv.KeyPressEvent, uv.MultiEvent, uv.UnknownEvent, uv.UnknownCsiEvent, uv.UnknownSs3Event, nil:
			if m.inPaste {
				want = kind == stepPaste
				break
			}
			if k, ok := e.(uv.KeyPressEvent); ok {
				switch uv.Key(k).Keystroke() {
				case "ctrl+c":
					ctrlC = true
				case "ctrl+b":
					back = true
					continue
				}
			}
			want = kind == stepKey || kind == stepText || kind == stepPaste
		default:
			if !m.inPaste {
				reply = append(reply, piece...) // mode reports, device attributes, ...
			}
		}
		if want {
			keep = append(keep, piece...)
		}
	}
	return keep, reply, ctrlC, back
}

// finish records the current step and moves to the next.
func (m *recordModel) finish(st recordedStep) {
	s := m.current()
	if s.kind == stepPaste && !st.missing {
		st.bytes = maskPaste(st.bytes)
	}
	m.rec.Steps[s.id] = st
	r := judge(s, st, true, m.rec.Term)
	m.results = append(m.results, result{m.step, fmt.Sprintf("%-12s %s", s.id, plainCell(r))})
	m.history = append(m.history, m.step)
	m.next()
}

// forget drops what was recorded for step i.
func (m *recordModel) forget(i int) {
	delete(m.rec.Steps, keySteps[i].id)
	m.results = slices.DeleteFunc(m.results, func(r result) bool { return r.step == i })
}

// back (Ctrl+B) undoes the latest thing: when the current step has input,
// it starts that step over; else it records the previous step again, then
// the current one. At the first step it starts that step over.
func (m *recordModel) back() tea.Cmd {
	cur, started := m.step, len(m.buf) > 0
	m.buf, m.inPaste = nil, false
	if n := len(m.history); n > 0 && !started {
		prev := m.history[n-1]
		m.history = m.history[:n-1]
		m.forget(prev)
		m.queue = append([]int{cur}, m.queue...)
		m.step = prev
	}
	return m.wait(waitFirst, m.firstWait())
}

// end follows the last step: the review when a step is not as expected,
// else done.
func (m *recordModel) end() tea.Cmd {
	m.review, m.marked, m.cursor = nil, map[int]bool{}, 0
	for i, s := range keySteps {
		if st, ok := m.rec.Steps[s.id]; ok && judge(s, st, true, m.rec.Term).state != stateOK {
			m.review = append(m.review, i)
			m.marked[i] = true
		}
	}
	if len(m.review) == 0 {
		return m.save()
	}
	m.reviewing = true
	m.gen++ // no wait is pending on the review screen
	return nil
}

func (m *recordModel) save() tea.Cmd {
	m.reviewing, m.done = false, true
	return tea.Quit
}

// reviewKey handles a key on the review screen.
func (m *recordModel) reviewKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(m.review)-1)
	case "space":
		i := m.review[m.cursor]
		m.marked[i] = !m.marked[i]
	case "s":
		return m.save()
	case "enter":
		m.queue = nil
		for _, i := range m.review {
			if m.marked[i] {
				m.forget(i)
				m.queue = append(m.queue, i)
			}
		}
		if len(m.queue) == 0 {
			return m.save()
		}
		m.reviewing, m.history = false, nil
		m.next()
		return m.wait(waitFirst, m.firstWait())
	}
	return nil
}

// plainCell is a result for the screen (no Markdown).
func plainCell(r stepResult) string {
	switch r.state {
	case stateOK:
		return "✓"
	case stateOther:
		return "arrived as: " + r.got
	case stateNotRecorded:
		return "not recorded"
	}
	return "missing"
}

// span is a piece of a screen line with its SGR attributes ("" = none).
type span struct{ text, sgr string }

const (
	sgrNext = "1;7" // bold, reversed: the key to press
	sgrDone = "2"   // dim: typed already
)

func spans(lines ...string) [][]span {
	out := make([][]span, len(lines))
	for i, l := range lines {
		out[i] = []span{{text: l}}
	}
	return out
}

// renderLine draws a line in w cells: every piece of text is sanitized and
// fitted, and only SGR attributes are added around it.
func renderLine(l []span, w int) string {
	var b strings.Builder
	left := w
	for i, sp := range l {
		t := sp.text
		if i == len(l)-1 && sp.sgr == "" {
			t = strings.TrimRight(t, " ")
		}
		line := sanitize.Line(t)
		safe := sanitize.Fit(line, min(line.Width(), left)) // cut, never padded
		if safe.String() == "" {
			continue
		}
		left -= safe.Width()
		if sp.sgr == "" {
			b.WriteString(safe.String())
		} else {
			b.WriteString("\x1b[" + sp.sgr + "m" + safe.String() + "\x1b[m")
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// keyLabel names the key of a key step as a keyboard shows it.
func keyLabel(s keyStep) string {
	if s.kind != stepKey {
		return ""
	}
	names := map[string]string{
		"ctrl": "Ctrl", "alt": "Alt", "shift": "Shift", "enter": "Return",
		"esc": "Esc", "tab": "Tab", "up": "Up", "down": "Down", "left": "Left",
		"right": "Right", "backspace": "Backspace", "space": "Space", "f1": "F1",
		"pgup": "Page Up", "pgdown": "Page Down", "home": "Home", "end": "End",
		"delete": "Delete",
	}
	parts := strings.Split(s.id, "+")
	for i, p := range parts {
		if n, ok := names[p]; ok {
			parts[i] = n
		} else {
			parts[i] = strings.ToUpper(p)
		}
	}
	return strings.Join(parts, "+")
}

// typingState is how far a typing step is: the keys typed as expected, and
// the first wrong key ("" when none).
func typingState(want string, typed []string) (ok int, wrong string) {
	keys := strings.Split(want, "")
	for i, k := range typed {
		if i >= len(keys) || k != keys[i] {
			return i, k
		}
	}
	return len(typed), ""
}

// slot is the fixed place that names the key to press.
func slot(label, key string) []span {
	return []span{{text: "   " + label + " ▐"}, {text: " " + key + " ", sgr: sgrNext}, {text: "▌"}}
}

// stepLines are the lines of the current step: the prompt, then the slot
// with the next key, and for a typing step the whole text in a fixed row.
func (m *recordModel) stepLines(w int) [][]span {
	s := m.current()
	lines := spans(wrap("» "+s.prompt, w)...)
	switch {
	case s.kind == stepText:
		keys := strings.Split(s.want[0], "")
		ok, wrong := typingState(s.want[0], typedKeys(m.buf, m.rec.Term))
		lines = append(lines, nil)
		switch {
		case wrong != "":
			exp := "nothing more"
			if ok < len(keys) {
				exp = keys[ok]
			}
			sl := slot("Next", "Backspace")
			sl = append(sl, span{text: "  expected " + exp + ", got " + wrong + "; Backspace starts this step over"})
			lines = append(lines, sl)
		case ok < len(keys):
			lines = append(lines, slot("Next", keys[ok]))
		default:
			lines = append(lines, []span{{text: "   ✓"}})
		}
		lines = append(lines, nil)
		row := []span{{text: "   "}}
		for i, k := range keys {
			if i > 0 {
				row = append(row, span{text: " "})
			}
			switch {
			case i < ok:
				row = append(row, span{text: k, sgr: sgrDone})
			case i == ok:
				row = append(row, span{text: k, sgr: sgrNext})
			default:
				row = append(row, span{text: k})
			}
		}
		lines = append(lines, row)
		if ok < len(keys) {
			lines = append(lines, []span{{text: strings.Repeat(" ", 3+2*ok) + "▲"}})
		} else {
			lines = append(lines, nil)
		}
	case keyLabel(s) != "":
		lines = append(lines, nil, slot("Press", keyLabel(s)), nil)
	}
	if len(m.buf) > 0 && s.kind != stepText {
		lines = append(lines, []span{{text: "  got something; waiting for the rest…"}})
	} else if len(m.buf) == 0 {
		lines = append(lines, []span{{text: fmt.Sprintf("  waiting (nothing in %d s counts as missing)", int(m.firstWait().Seconds()))}})
	}
	return lines
}

// reviewLines are the review screen: the steps not as expected, marked to
// be recorded again.
func (m *recordModel) reviewLines(w int) [][]span {
	n := 0
	for _, s := range keySteps {
		if !m.skip[s.id] {
			n++
		}
	}
	lines := spans(wrap(fmt.Sprintf("Done: %d of %d ✓. Not as expected:", n-len(m.review), n), w)...)
	lines = append(lines, nil)
	for j, i := range m.review {
		s := keySteps[i]
		cur, box := "  ", "[ ]"
		if j == m.cursor {
			cur = "> "
		}
		if m.marked[i] {
			box = "[x]"
		}
		l := []span{{text: cur}}
		text := fmt.Sprintf("%s %-12s %s", box, s.id, plainCell(judge(s, m.rec.Steps[s.id], true, m.rec.Term)))
		if j == m.cursor {
			l = append(l, span{text: text, sgr: "1"})
		} else {
			l = append(l, span{text: text})
		}
		lines = append(lines, l)
	}
	lines = append(lines, nil)
	lines = append(lines, spans(wrap("Space marks · Enter records the marked steps again (none marked: saves) · s saves as it is · Ctrl+C quits without saving", w)...)...)
	return lines
}

func (m *recordModel) View() tea.View {
	w := max(m.width, 20)
	total := 0
	for _, s := range keySteps {
		if !m.skip[s.id] {
			total++
		}
	}
	head := fmt.Sprintf("apron-tui keys --record · step %d of %d · Ctrl+B back · Ctrl+C quits without saving", min(len(m.rec.Steps)+1, total), total)
	if m.reviewing {
		head = "apron-tui keys --record · review"
	}
	lines := spans(wrap(head, w)...)
	// The name comes from $TERM_PROGRAM, which inside a multiplexer may name
	// the outer terminal: show it, so a wrong one is caught before the end.
	lines = append(lines, spans(wrap("Saving as: "+m.rec.Terminal+" (--name changes it)", w)...)...)
	if _, pasted := m.rec.Steps["paste"]; !m.skip["paste"] && !pasted && !m.reviewing {
		lines = append(lines, spans(wrap("Near the end you paste: copy two lines of any text now.", w)...)...)
	}
	switch {
	case m.reviewing:
		lines = append(lines, m.reviewLines(w)...)
	case !m.started:
		lines = append(lines, []span{{text: "Starting…"}})
	case m.step < len(keySteps):
		lines = append(lines, m.stepLines(w)...)
	default:
		lines = append(lines, []span{{text: "Done."}})
	}
	lines = append(lines, []span{{text: strings.Repeat("─", w)}})
	if !m.reviewing {
		rows := max(m.height-len(lines), 1)
		for _, r := range m.results[max(len(m.results)-rows, 0):] {
			lines = append(lines, []span{{text: r.line}})
		}
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(renderLine(l, w))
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
	if m.aborted || !m.done {
		return nil, ErrRecordAborted
	}
	return &m.rec, nil
}
