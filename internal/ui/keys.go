// Package ui holds the Bubble Tea models (docs/DESIGN.md §2). Everything it
// draws is sanitize.Safe.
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
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The keys diagnostic (docs/DESIGN.md §8.3, §12 M1 [UX-3, V-UX-3]): it shows
// each key, paste, mouse, and focus event as it arrives, the keyboard
// enhancements the terminal granted, and which bytes Return sends. It is how
// rex is checked by hand.

const (
	// burstGap: input closer than this arrived together. Printable keys
	// handled this close are shown as one text line; that is timed when
	// Update runs, so it is approximate (a slow event loop can split or
	// join lines). The exact count, text and its Return in one read, comes
	// from the tap. The tap also takes a pause this long as the end of a
	// key (a lone CR, a lone Esc).
	burstGap = 10 * time.Millisecond
	// repeatGap: wheel and motion events of one kind closer than this are
	// counted on one line.
	repeatGap  = time.Second
	maxLog     = 500 // events kept for the screen
	previewMax = 32  // cells of a paste preview
)

type eventKind uint8

const (
	evKey eventKind = iota
	evText
	evPaste
	evMouse
	evFocus
	evSize
	evEnhance
)

type keyEvent struct {
	gap   time.Duration // since the previous input event; -1 for the first
	kind  eventKind
	what  string // the line, without time and gap; built from sanitized parts
	text  string // evText: the text so far (sanitized)
	group string // evMouse: wheel or motion kind that repeats collapse on
	count int
}

// seen is what the summary reports as arrived or not.
type seen struct {
	alt, shiftEnter, f1, pgUp, pgDown      bool
	paste, focus, blur, wheel, click, drag bool
	pastes                                 int
	lastPaste                              string // its shape, never its text
	enter, ctrlJ                           int
	enhanceReported                        bool
	enhanceFlags                           int
}

// KeysModel is the model of `apron-tui keys`.
type KeysModel struct {
	now    func() time.Time
	last   time.Time // previous input event
	width  int
	height int
	mouse  bool
	log    []keyEvent
	seen   seen
	breaks lineBreakCounts
}

// NewKeysModel returns the model with the clock now (time.Now in use).
func NewKeysModel(now func() time.Time) *KeysModel {
	return &KeysModel{now: now, width: 80, height: 24, mouse: true}
}

func (m *KeysModel) Init() tea.Cmd { return nil }

func (m *KeysModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		m.key(msg)
		switch msg.Keystroke() {
		case "ctrl+c":
			return m, tea.Quit
		case "ctrl+y":
			m.mouse = !m.mouse
		}
	case tea.KeyReleaseMsg:
		m.add(evKey, "release "+keyName(tea.Key(msg)), "")
	case tea.PasteMsg:
		m.seen.paste = true
		m.seen.pastes++
		m.seen.lastPaste = pasteShape(msg.Content)
		m.add(evPaste, describePaste(msg.Content), "")
	case tea.MouseClickMsg:
		m.seen.click = true
		m.add(evMouse, "mouse "+mouseText(tea.Mouse(msg), "click"), "")
	case tea.MouseReleaseMsg:
		m.add(evMouse, "mouse "+mouseText(tea.Mouse(msg), "release"), "")
	case tea.MouseWheelMsg:
		m.seen.wheel = true
		g := tea.Mouse(msg).Button.String() // wheelup, wheeldown, ...
		m.add(evMouse, "mouse "+g, g)
	case tea.MouseMotionMsg:
		g := "motion"
		if msg.Button != tea.MouseNone {
			m.seen.drag = true
			g = "drag " + msg.Button.String()
		}
		m.add(evMouse, "mouse "+g, g)
	case tea.FocusMsg:
		m.seen.focus = true
		m.add(evFocus, "focus in", "")
	case tea.BlurMsg:
		m.seen.blur = true
		m.add(evFocus, "focus out", "")
	case tea.KeyboardEnhancementsMsg:
		m.seen.enhanceReported = true
		m.seen.enhanceFlags = msg.Flags
		m.addAt(evEnhance, "keyboard enhancements: "+enhancements(msg.Flags), "", m.now())
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		what := fmt.Sprintf("window %d×%d", msg.Width, msg.Height)
		// A new size replaces the last one when no input came between.
		for i := len(m.log) - 1; i >= 0 && (m.log[i].kind == evSize || m.log[i].kind == evEnhance); i-- {
			if m.log[i].kind == evSize {
				m.log[i].what = what
				return m, nil
			}
		}
		m.addAt(evSize, what, "", m.now())
	case lineBreaksMsg:
		m.breaks = lineBreakCounts(msg)
	case tea.InterruptMsg:
		return m, tea.Quit
	}
	return m, nil
}

// key logs a key press; printable keys of one burst join into one text line.
func (m *KeysModel) key(msg tea.KeyPressMsg) {
	k := tea.Key(msg)
	if k.Mod&tea.ModAlt != 0 {
		m.seen.alt = true
	}
	switch msg.Keystroke() {
	case "shift+enter":
		m.seen.shiftEnter = true
	case "enter":
		m.seen.enter++
	case "ctrl+j":
		m.seen.ctrlJ++
	}
	switch k.Code {
	case tea.KeyF1:
		m.seen.f1 = true
	case tea.KeyPgUp:
		m.seen.pgUp = true
	case tea.KeyPgDown:
		m.seen.pgDown = true
	}

	now := m.now()
	printable := k.Text != "" && k.Mod&^(tea.ModShift|tea.ModCapsLock|tea.ModNumLock) == 0
	if printable {
		t := sanitize.Line(k.Text).String()
		if n := len(m.log); n > 0 && m.log[n-1].kind == evText && now.Sub(m.last) < burstGap {
			e := &m.log[n-1]
			e.text += t
			e.what = "text \"" + e.text + "\""
			m.last = now
			return
		}
		m.addAt(evText, "text \""+t+"\"", "", now)
		m.log[len(m.log)-1].text = t
		return
	}
	m.addAt(evKey, "key "+keyName(k), "", now)
}

func (m *KeysModel) add(kind eventKind, what, group string) {
	m.addAt(kind, what, group, m.now())
}

// addAt appends an event at now. An event of a repeating group (wheel,
// motion) right after one of the same group counts on that line.
func (m *KeysModel) addAt(kind eventKind, what, group string, now time.Time) {
	gap := time.Duration(-1)
	if !m.last.IsZero() {
		gap = now.Sub(m.last)
	}
	if kind == evSize || kind == evEnhance {
		// Not input: no gap.
		gap = -1
	} else {
		m.last = now
	}
	if n := len(m.log); group != "" && n > 0 && m.log[n-1].group == group && gap >= 0 && gap < repeatGap {
		m.log[n-1].count++
		return
	}
	m.log = append(m.log, keyEvent{gap: gap, kind: kind, what: what, group: group, count: 1})
	if len(m.log) > maxLog {
		m.log = append(m.log[:0], m.log[len(m.log)-maxLog:]...)
	}
}

func (m *KeysModel) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.ReportFocus = true
	if m.mouse {
		v.MouseMode = tea.MouseModeCellMotion
	}
	return v
}

// render draws the screen: a header, then as many of the newest events as
// fit. Every line is sanitized and cut to the width.
func (m *KeysModel) render() string {
	w := max(m.width, 20)
	// The header wraps, so a phone in rex (40 columns or fewer) sees all of
	// it; log lines are cut.
	var lines []string
	for _, h := range []string{
		"apron-tui keys · Ctrl+C quits · mouse " + onOff(m.mouse) + " (Ctrl+Y)",
		"Press Return, then try Alt+x, Shift+Enter, F1, PgUp, a paste, the wheel or a swipe, and switching away.",
		"Return: " + m.returnText(),
		"Enhancements: " + m.enhanceText(),
	} {
		lines = append(lines, wrap(sanitize.Line(h).String(), w)...)
	}
	// On a screen too short for the header, keep its start, the rule, and
	// one log row.
	if limit := max(m.height-2, 1); len(lines) > limit {
		lines = lines[:limit]
	}
	lines = append(lines, strings.Repeat("─", w))
	rows := max(m.height-len(lines), 1)
	from := max(len(m.log)-rows, 0)
	for _, e := range m.log[from:] {
		lines = append(lines, e.line())
	}
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.TrimRight(sanitize.Fit(sanitize.Line(l), w).String(), " "))
	}
	return b.String()
}

// wrap breaks s at spaces into lines of at most w cells; a word wider than
// w stays whole (Fit cuts it when drawn).
func wrap(s string, w int) []string {
	var lines []string
	var cur string
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case sanitize.Line(cur+" "+word).Width() <= w:
			cur += " " + word
		default:
			lines = append(lines, cur)
			cur = word
		}
	}
	return append(lines, cur)
}

func (e keyEvent) line() string {
	gap := ""
	if e.gap >= 0 {
		gap = "+" + fmtGap(e.gap)
	}
	what := e.what
	if e.count > 1 {
		what += fmt.Sprintf(" ×%d", e.count)
	}
	return fmt.Sprintf("%6s %s", gap, what)
}

// fmtGap is a gap as "3ms", "1.2s", or "5m".
func fmtGap(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func (m *KeysModel) returnText() string {
	b := m.breaks
	if b == (lineBreakCounts{}) {
		if m.seen.enter > 0 {
			return "arrives as an escape sequence (keyboard enhancements)"
		}
		return "not pressed yet"
	}
	var parts []string
	for _, p := range []struct {
		n    int
		name string
	}{{b.CR, "CR (\\r)"}, {b.LF, "LF (\\n)"}, {b.CRLF, "CR LF"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%s ×%d", p.name, p.n))
		}
	}
	return strings.Join(parts, ", ")
}

func (m *KeysModel) enhanceText() string {
	if !m.seen.enhanceReported {
		return "none reported"
	}
	return enhancements(m.seen.enhanceFlags)
}

// enhancements names the granted kitty keyboard flags.
func enhancements(flags int) string {
	if flags == 0 {
		return "none (legacy keys)"
	}
	var names []string
	for _, f := range []struct {
		bit  int
		name string
	}{
		{ansi.KittyDisambiguateEscapeCodes, "disambiguate"},
		{ansi.KittyReportEventTypes, "event types"},
		{ansi.KittyReportAlternateKeys, "alternate keys"},
		{ansi.KittyReportAllKeysAsEscapeCodes, "all keys as escapes"},
		{ansi.KittyReportAssociatedKeys, "associated text"},
	} {
		if flags&f.bit != 0 {
			names = append(names, f.name)
		}
	}
	return strings.Join(names, ", ")
}

// keyName is the keystroke of a key, and its text when that differs, both
// sanitized.
func keyName(k tea.Key) string {
	s := sanitize.Line(k.Keystroke()).String()
	if k.Text != "" && k.Text != k.Keystroke() {
		s += " \"" + sanitize.Line(k.Text).String() + "\""
	}
	return s
}

// mouseText is "click ctrl+left at 3,4": the button with its modifiers.
func mouseText(m tea.Mouse, what string) string {
	return fmt.Sprintf("%s %s at %d,%d", what, sanitize.Line(m.String()).String(), m.X, m.Y)
}

// describePaste is a paste's length, line breaks, and the start of its first
// line (docs/DESIGN.md §8.3: \r, \n, and \r\n are each one line break).
func describePaste(s string) string {
	first := s
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		first = s[:i]
	}
	preview := sanitize.Line(first)
	if preview.Width() > previewMax {
		preview = sanitize.Fit(preview, previewMax)
	}
	return "paste " + pasteShape(s) + ": \"" + preview.String() + "\""
}

// pasteShape is a paste's length, lines, and line-break bytes, without its
// text.
func pasteShape(s string) string {
	var cr, lf, crlf int
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				crlf++
				i++
			} else {
				cr++
			}
		case '\n':
			lf++
		}
	}
	lines := cr + lf + crlf
	if s != "" && s[len(s)-1] != '\r' && s[len(s)-1] != '\n' {
		lines++ // the last line has no break of its own
	}
	unit := "lines"
	if lines == 1 {
		unit = "line"
	}
	d := fmt.Sprintf("%d bytes, %d %s", len(s), lines, unit)
	if cr+lf+crlf > 0 {
		var ends []string
		for _, p := range []struct {
			n    int
			name string
		}{{crlf, "CR LF"}, {cr, "CR"}, {lf, "LF"}} {
			if p.n > 0 {
				ends = append(ends, fmt.Sprintf("%s ×%d", p.name, p.n))
			}
		}
		d += " (" + strings.Join(ends, ", ") + ")"
	}
	return d
}

// pasteText is the summary of the pastes: how many, and the shape of the
// last one.
func (m *KeysModel) pasteText() string {
	if m.seen.pastes == 0 {
		return "not seen"
	}
	return fmt.Sprintf("arrived ×%d, last: %s", m.seen.pastes, m.seen.lastPaste)
}

// Summary is what the diagnostic found, as lines of the program's own text,
// for the caller to print after the screen is restored.
func (m *KeysModel) Summary() []string {
	s := m.seen
	yes := func(b bool) string {
		if b {
			return "arrived"
		}
		return "not seen"
	}
	lines := []string{
		"keyboard enhancements: " + m.enhanceText(),
		"Return: " + m.returnText() + fmt.Sprintf(" (enter ×%d, ctrl+j ×%d)", s.enter, s.ctrlJ),
	}
	// M2.3: when the UI has return_key, name /set return lf here too
	// (docs/DESIGN.md §8.3 "The hint") and drop "coming UI".
	if b := m.breaks; b.LF > 0 && b.CR == 0 && b.CRLF == 0 {
		lines = append(lines, "  if Return sent the LF, this terminal needs return_key = \"lf\" (a setting of the coming UI)")
	}
	lines = append(lines,
		fmt.Sprintf("text and its Return in one write: %d", m.breaks.TextReturn),
		"alt: "+yes(s.alt)+" · shift+enter: "+yes(s.shiftEnter)+" · f1: "+yes(s.f1)+
			" · pgup: "+yes(s.pgUp)+" · pgdown: "+yes(s.pgDown),
		"bracketed paste: "+m.pasteText()+" · focus in: "+yes(s.focus)+" · focus out: "+yes(s.blur),
		"mouse click: "+yes(s.click)+" · wheel: "+yes(s.wheel)+" · drag: "+yes(s.drag),
	)
	return lines
}

// ErrNotTerminal is the error for a caller that finds input or output is
// not a terminal; RunKeys does not check, so the caller must.
var ErrNotTerminal = errors.New("keys needs a terminal")

// RunKeys runs the keys diagnostic on the terminal in and out until Ctrl+C
// or ctx ends, and returns the summary.
func RunKeys(ctx context.Context, in *os.File, out io.Writer) ([]string, error) {
	tap := &tapFile{File: in}
	m := NewKeysModel(time.Now)
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(tap), tea.WithOutput(out))
	tap.send = func(msg any) { p.Send(msg) }
	final, err := p.Run()
	if fm, ok := final.(*KeysModel); ok && fm != nil {
		m = fm
	}
	if err != nil && !(errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil) {
		return m.Summary(), err
	}
	return m.Summary(), nil
}
