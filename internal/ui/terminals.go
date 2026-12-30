package ui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Terminal recordings (docs/TERMINALS.md): `apron-tui keys --record` saves
// the bytes a terminal sends for a fixed list of keys, and a test replays
// every recording through the decoder Bubble Tea uses. A step of the
// legacy-safe set of docs/DESIGN.md §8.3 that does not decode as expected
// fails CI, unless the gap is listed with a reason in knownGaps.

// stepKind says how a step's bytes are judged.
type stepKind uint8

const (
	stepKey   stepKind = iota // exactly one key press, one of want
	stepText                  // key presses whose text is want[0]
	stepPaste                 // a bracketed paste
	stepFocus                 // focus out and focus in
	stepWheel                 // a wheel event
	stepClick                 // a mouse click
)

type keyStep struct {
	id       string
	prompt   string
	kind     stepKind
	want     []string // stepKey: accepted keystrokes; stepText: the text
	required bool     // in the legacy-safe set (§8.3): CI fails without it
}

// keySteps is the recording script. Ids are file keys: never rename one;
// add new steps at the end of their group. Old recordings show a new step
// as not recorded.
var keySteps = []keyStep{
	// Legacy-safe (§8.3 "Always arrives"): every action has one of these, a
	// slash command, or a key counted as always arriving whose step is not
	// required yet (assumedKeys of TestBindingTable, Delete among them), but
	// the four that the test names (extrasOnly).
	{"enter", "Press Return", stepKey, []string{"enter"}, true},
	{"tab", "Press Tab", stepKey, []string{"tab"}, true},
	{"esc", "Press Esc", stepKey, []string{"esc"}, true},
	{"up", "Press the Up arrow", stepKey, []string{"up"}, true},
	{"down", "Press the Down arrow", stepKey, []string{"down"}, true},
	{"left", "Press the Left arrow", stepKey, []string{"left"}, true},
	{"right", "Press the Right arrow", stepKey, []string{"right"}, true},
	// ^H counts as Backspace: the input deletes backward on Ctrl+H too.
	{"backspace", "Press Backspace (Delete on a Mac keyboard)", stepKey, []string{"backspace", "ctrl+h"}, true},
	{"space", "Press Space", stepKey, []string{"space"}, true},
	// Every plain key §8.3 binds; each text starts with a digit, so a phone
	// keyboard has no first letter to capitalize.
	{"text", "Type these 7 keys: 1jkgG?+", stepText, []string{"1jkgG?+"}, true},
	{"text2", "Type these 20 keys: 2bmerdtyovxR/3456789", stepText, []string{"2bmerdtyovxR/3456789"}, true},
	{"ctrl+j", "Press Ctrl+J", stepKey, []string{"ctrl+j"}, true},
	{"ctrl+k", "Press Ctrl+K", stepKey, []string{"ctrl+k"}, true},
	{"ctrl+n", "Press Ctrl+N", stepKey, []string{"ctrl+n"}, true},
	{"ctrl+p", "Press Ctrl+P", stepKey, []string{"ctrl+p"}, true},
	{"ctrl+u", "Press Ctrl+U", stepKey, []string{"ctrl+u"}, true},
	{"ctrl+t", "Press Ctrl+T", stepKey, []string{"ctrl+t"}, true},
	{"ctrl+y", "Press Ctrl+Y", stepKey, []string{"ctrl+y"}, true},
	{"ctrl+r", "Press Ctrl+R", stepKey, []string{"ctrl+r"}, true},
	{"ctrl+l", "Press Ctrl+L", stepKey, []string{"ctrl+l"}, true},
	{"ctrl+c", "Press Ctrl+C (here it does not quit)", stepKey, []string{"ctrl+c"}, true},
	// i (back to the input from selection mode, docs/DESIGN.md §8.2) came
	// with the binding table (M2.2b), after the terminals were recorded. Not
	// required until they are recorded again (docs/BACKLOG.md "Record the
	// terminals again for i, h and l"); until then the binding table test lists it as
	// assumed (TestBindingTable).
	{"text3", "Type these 2 keys: 4i", stepText, []string{"4i"}, false},
	// h and l (the sidebar cursor, M2.2d4), assumed like i until the
	// terminals are recorded again.
	{"text4", "Type these 3 keys: 5hl", stepText, []string{"5hl"}, false},
	// , (the Preferences, M2.2h1), assumed like i.
	{"text5", "Type these 2 keys: 6,", stepText, []string{"6,"}, false},
	// p (the pause in the Preferences, M2.2h3), assumed like i.
	{"text6", "Type these 2 keys: 7p", stepText, []string{"7p"}, false},
	// s (your status on a server's heading, M2.2h5), assumed like i.
	{"text7", "Type these 2 keys: 8s", stepText, []string{"8s"}, false},
	// S and M, keys until M4.1e3; the step stays until the terminals are
	// recorded again.
	{"text8", "Type these 3 keys: 9SM", stepText, []string{"9SM"}, false},
	// L, a key until M4.1e3, likewise.
	{"text9", "Type these 2 keys: 0L", stepText, []string{"0L"}, false},
	// The keys of M4.1 (docs/KEYS.md), those of later slices too, so that
	// the terminals are recorded once for all of them. Ctrl+O, n, c,
	// Ctrl+A, Ctrl+E, Ctrl+W, Ctrl+Z and Delete are bound now and assumed
	// like i;
	// Home, End and the word keys are bound now as extras.
	{"ctrl+o", "Press Ctrl+O", stepKey, []string{"ctrl+o"}, false},
	{"ctrl+a", "Press Ctrl+A", stepKey, []string{"ctrl+a"}, false},
	{"ctrl+e", "Press Ctrl+E", stepKey, []string{"ctrl+e"}, false},
	{"ctrl+w", "Press Ctrl+W", stepKey, []string{"ctrl+w"}, false},
	{"ctrl+x", "Press Ctrl+X", stepKey, []string{"ctrl+x"}, false},
	{"ctrl+z", "Press Ctrl+Z", stepKey, []string{"ctrl+z"}, false},
	{"ctrl+g", "Press Ctrl+G", stepKey, []string{"ctrl+g"}, false},
	{"text10", "Type these 3 keys: 1nc", stepText, []string{"1nc"}, false},
	// Extras (§8.3 "Extra, where the terminal reports it").
	{"shift+enter", "Press Shift+Return", stepKey, []string{"shift+enter"}, false},
	{"alt+enter", "Press Alt+Return (Option+Return on a Mac)", stepKey, []string{"alt+enter"}, false},
	{"alt+x", "Press Alt+x (Option+x on a Mac)", stepKey, []string{"alt+x"}, false},
	{"alt+1", "Press Alt+1 (Option+1 on a Mac)", stepKey, []string{"alt+1"}, false},
	{"alt+up", "Press Alt+Up (Option+Up on a Mac)", stepKey, []string{"alt+up"}, false},
	{"alt+down", "Press Alt+Down (Option+Down on a Mac)", stepKey, []string{"alt+down"}, false},
	{"shift+tab", "Press Shift+Tab", stepKey, []string{"shift+tab"}, false},
	{"shift+up", "Press Shift+Up", stepKey, []string{"shift+up"}, false},
	{"shift+down", "Press Shift+Down", stepKey, []string{"shift+down"}, false},
	{"f1", "Press F1 (fn+F1 on a Mac laptop)", stepKey, []string{"f1"}, false},
	{"pgup", "Press Page Up (fn+Up on a Mac laptop)", stepKey, []string{"pgup"}, false},
	{"pgdown", "Press Page Down (fn+Down on a Mac laptop)", stepKey, []string{"pgdown"}, false},
	{"home", "Press Home (fn+Left on a Mac laptop)", stepKey, []string{"home"}, false},
	{"end", "Press End (fn+Right on a Mac laptop)", stepKey, []string{"end"}, false},
	{"f2", "Press F2 (fn+F2 on a Mac laptop)", stepKey, []string{"f2"}, false},
	{"f3", "Press F3 (fn+F3 on a Mac laptop)", stepKey, []string{"f3"}, false},
	// Terminals without keyboard enhancements send Ctrl+/ as Ctrl+_, and
	// Option+Left and Right as Alt+b and Alt+f.
	{"ctrl+/", "Press Ctrl+/", stepKey, []string{"ctrl+/", "ctrl+_"}, false},
	{"alt+a", "Press Alt+a (Option+a on a Mac)", stepKey, []string{"alt+a"}, false},
	{"alt+b", "Press Alt+b (Option+b on a Mac)", stepKey, []string{"alt+b"}, false},
	{"alt+f", "Press Alt+f (Option+f on a Mac)", stepKey, []string{"alt+f"}, false},
	{"alt+left", "Press Alt+Left (Option+Left on a Mac)", stepKey, []string{"alt+left", "alt+b"}, false},
	{"alt+right", "Press Alt+Right (Option+Right on a Mac)", stepKey, []string{"alt+right", "alt+f"}, false},
	{"ctrl+left", "Press Ctrl+Left", stepKey, []string{"ctrl+left"}, false},
	{"ctrl+right", "Press Ctrl+Right", stepKey, []string{"ctrl+right"}, false},
	{"alt+backspace", "Press Alt+Backspace (Option+Delete on a Mac)", stepKey, []string{"alt+backspace"}, false},
	{"delete", "Press Delete (fn+Delete on a Mac laptop)", stepKey, []string{"delete"}, false},
	{"paste", "Paste two lines of any text (saved as x's, never the text). Clipboard empty? Copy two lines from any window, then paste here", stepPaste, nil, false},
	{"focus", "Switch to another window or app, then back", stepFocus, nil, false},
	{"wheel", "Scroll with the mouse wheel or trackpad (or swipe)", stepWheel, nil, false},
	{"click", "Click anywhere in this window", stepClick, nil, false},
}

func stepByID(id string) (keyStep, bool) {
	i := slices.IndexFunc(keySteps, func(s keyStep) bool { return s.id == id })
	if i < 0 {
		return keyStep{}, false
	}
	return keySteps[i], true
}

// Recording is one terminal's answers to the script.
type Recording struct {
	Terminal     string // e.g. "Ghostty 1.2.3"
	Term         string // $TERM
	Recorded     string // date, YYYY-MM-DD
	Version      string // apron-tui version that recorded it
	Enhancements int    // kitty keyboard flags the terminal granted
	Startup      []byte // replies to Bubble Tea's queries at start
	Steps        map[string]recordedStep
}

type recordedStep struct {
	missing bool // nothing arrived
	bytes   []byte
}

const recordingFormat = 1

// Marshal writes the recording as text: one "key: value" line each, byte
// strings Go-quoted, so a diff of a recording is readable.
func (r *Recording) Marshal() []byte {
	var b bytes.Buffer
	b.WriteString("# apron-tui keys --record; see docs/TERMINALS.md\n")
	fmt.Fprintf(&b, "format: %d\n", recordingFormat)
	fmt.Fprintf(&b, "terminal: %s\n", strconv.Quote(r.Terminal))
	fmt.Fprintf(&b, "term: %s\n", strconv.Quote(r.Term))
	fmt.Fprintf(&b, "recorded: %s\n", strconv.Quote(r.Recorded))
	fmt.Fprintf(&b, "version: %s\n", strconv.Quote(r.Version))
	fmt.Fprintf(&b, "enhancements: %d\n", r.Enhancements)
	fmt.Fprintf(&b, "startup: %s\n", strconv.Quote(string(r.Startup)))
	for _, s := range keySteps {
		st, ok := r.Steps[s.id]
		switch {
		case !ok:
		case st.missing:
			fmt.Fprintf(&b, "step %s: missing\n", s.id)
		default:
			fmt.Fprintf(&b, "step %s: %s\n", s.id, strconv.Quote(string(st.bytes)))
		}
	}
	return b.Bytes()
}

// maxRecording bounds a recording file.
const maxRecording = 64 << 10

// ParseRecording reads a recording written by Marshal. Unknown step ids
// are an error: the script only grows, so one means a typo.
func ParseRecording(data []byte) (*Recording, error) {
	if len(data) > maxRecording {
		return nil, errors.New("recording too large")
	}
	r := &Recording{Steps: map[string]recordedStep{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 4096), maxRecording)
	seenFormat := false
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		key, val, ok := strings.Cut(text, ": ")
		if !ok {
			return nil, fmt.Errorf("line %d: no \": \"", line)
		}
		str := func() (string, error) {
			s, err := strconv.Unquote(val)
			if err != nil {
				return "", fmt.Errorf("line %d: %s: not a quoted string", line, key)
			}
			return s, nil
		}
		var err error
		switch {
		case key == "format":
			if val != strconv.Itoa(recordingFormat) {
				return nil, fmt.Errorf("line %d: format %s; this version reads %d", line, val, recordingFormat)
			}
			seenFormat = true
		case key == "terminal":
			r.Terminal, err = str()
		case key == "term":
			r.Term, err = str()
		case key == "recorded":
			r.Recorded, err = str()
		case key == "version":
			r.Version, err = str()
		case key == "enhancements":
			r.Enhancements, err = strconv.Atoi(val)
			if err != nil || r.Enhancements < 0 || r.Enhancements > 31 {
				err = fmt.Errorf("line %d: enhancements %q", line, val)
			}
		case key == "startup":
			var s string
			s, err = str()
			r.Startup = []byte(s)
		case strings.HasPrefix(key, "step "):
			id := strings.TrimPrefix(key, "step ")
			if _, ok := stepByID(id); !ok {
				return nil, fmt.Errorf("line %d: unknown step %q", line, id)
			}
			if _, dup := r.Steps[id]; dup {
				return nil, fmt.Errorf("line %d: step %q twice", line, id)
			}
			if val == "missing" {
				r.Steps[id] = recordedStep{missing: true}
				break
			}
			var s string
			if s, err = str(); err == nil {
				r.Steps[id] = recordedStep{bytes: []byte(s)}
			}
		default:
			return nil, fmt.Errorf("line %d: unknown key %q", line, key)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !seenFormat {
		return nil, errors.New("no format line")
	}
	if r.Terminal == "" {
		return nil, errors.New("no terminal name")
	}
	return r, nil
}

// decodeInput turns bytes into events with the reader Bubble Tea uses
// (ultraviolet's TerminalReader for $TERM), so a replay sees what the
// program would.
func decodeInput(b []byte, term string) []uv.Event {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r := uv.NewTerminalReader(io.NopCloser(bytes.NewReader(b)), term)
	ch := make(chan uv.Event, 16)
	done := make(chan struct{})
	var events []uv.Event
	go func() {
		defer close(done)
		for ev := range ch {
			events = append(events, ev)
		}
	}()
	_ = r.StreamEvents(ctx, ch) // ends at EOF, after flushing a lone ESC
	close(ch)
	<-done
	return events
}

// stepResult is how one step came out in one terminal.
type stepResult struct {
	state resultState
	got   string // what arrived instead (sanitized), for stateOther
}

type resultState uint8

const (
	stateNotRecorded resultState = iota
	stateOK
	stateOther
	stateMissing
)

// judge decodes a step's bytes and compares them with what the step wants.
func judge(s keyStep, st recordedStep, recorded bool, term string) stepResult {
	if !recorded {
		return stepResult{state: stateNotRecorded}
	}
	if st.missing {
		return stepResult{state: stateMissing}
	}
	events := decodeInput(st.bytes, term)
	var keys []string
	var text strings.Builder
	var paste, wheel, click bool
	var focusSeq []bool // focus reports in order: true in, false out
	for _, ev := range events {
		switch e := ev.(type) {
		case uv.KeyPressEvent:
			keys = append(keys, uv.Key(e).Keystroke())
			text.WriteString(uv.Key(e).String())
		case uv.PasteEvent:
			paste = true
		case uv.FocusEvent:
			focusSeq = append(focusSeq, true)
		case uv.BlurEvent:
			focusSeq = append(focusSeq, false)
		case uv.MouseWheelEvent:
			wheel = true
		case uv.MouseClickEvent:
			click = true
		}
	}
	ok := false
	switch s.kind {
	case stepKey:
		ok = len(keys) == 1 && slices.Contains(s.want, keys[0])
		// §8.3: a \n that directly follows a \r is the same key press.
		if s.id == "enter" && bytes.Equal(st.bytes, []byte("\r\n")) {
			ok = true
		}
	case stepText:
		ok = text.String() == s.want[0]
	case stepPaste:
		ok = paste
	case stepFocus:
		// Away and back: a focus out, and the last report is focus in.
		n := len(focusSeq)
		ok = n >= 2 && focusSeq[n-1] && slices.Contains(focusSeq[:n-1], false)
	case stepWheel:
		ok = wheel
	case stepClick:
		ok = click
	}
	if ok {
		return stepResult{state: stateOK}
	}
	return stepResult{state: stateOther, got: describeEvents(events)}
}

// describeEvents names decoded events for the table: "ctrl+h", "esc x",
// "typed text", "focus in".
func describeEvents(events []uv.Event) string {
	var parts []string
	for _, ev := range events {
		var p string
		switch e := ev.(type) {
		case uv.KeyPressEvent:
			p = uv.Key(e).String() // the text, or the keystroke of a special key
		case uv.PasteEvent:
			p = "paste"
		case uv.FocusEvent:
			p = "focus in"
		case uv.BlurEvent:
			p = "focus out"
		case uv.MouseWheelEvent:
			p = "wheel"
		case uv.MouseClickEvent:
			p = "click"
		case uv.MouseReleaseEvent, uv.MouseMotionEvent, uv.PasteStartEvent, uv.PasteEndEvent:
			continue
		default:
			p = "unknown"
		}
		if n := len(parts); n > 0 && parts[n-1] == p {
			continue
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return "nothing decoded"
	}
	s := strings.Join(parts, " ")
	return sanitize.Fit(sanitize.Line(s), min(sanitize.Line(s).Width(), 24)).String()
}

// cell is a result as a table cell.
func (r stepResult) cell() string {
	switch r.state {
	case stateOK:
		return "✓"
	case stateOther:
		return "→ " + mdCell(r.got)
	case stateMissing:
		return "missing"
	}
	return "not recorded"
}

// matrix renders the table of docs/TERMINALS.md for the recordings, in
// the order given.
func matrix(recs []*Recording) string {
	var b strings.Builder
	b.WriteString("| Key | Required |")
	for _, r := range recs {
		b.WriteString(" " + mdCell(r.Terminal) + " |")
	}
	b.WriteString("\n|---|---|")
	b.WriteString(strings.Repeat("---|", len(recs)))
	b.WriteString("\n")
	for _, s := range keySteps {
		req := ""
		if s.required {
			req = "yes"
		}
		fmt.Fprintf(&b, "| `%s` | %s |", s.id, req)
		for _, r := range recs {
			st, ok := r.Steps[s.id]
			b.WriteString(" " + judge(s, st, ok, r.Term).cell() + " |")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n| Recording | `TERM` | Keyboard enhancements | Recorded | apron-tui |\n|---|---|---|---|---|\n")
	for _, r := range recs {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n",
			mdCell(r.Terminal), mdCell(r.Term), enhancements(r.Enhancements), mdCell(r.Recorded), mdCell(r.Version))
	}
	return b.String()
}

// mdCell is text for a Markdown table cell: sanitized, with \, |, and `
// escaped so the text cannot end the cell or open code.
func mdCell(s string) string {
	t := sanitize.Line(s).String()
	return strings.NewReplacer("\\", "\\\\", "|", "\\|", "`", "\\`").Replace(t)
}

// maskPaste keeps only the paste markers, CR, and LF of a paste step and
// replaces every other byte with 'x', inside the markers or not: the step is
// judged by its markers alone, so nothing of the text needs to be saved,
// also when the text holds a marker of its own or the terminal has no
// bracketed paste.
func maskPaste(b []byte) []byte {
	markers := [][]byte{[]byte("\x1b[200~"), []byte("\x1b[201~")}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		if j := slices.IndexFunc(markers, func(m []byte) bool { return bytes.HasPrefix(b[i:], m) }); j >= 0 {
			out = append(out, markers[j]...)
			i += len(markers[j])
			continue
		}
		if b[i] == '\r' || b[i] == '\n' {
			out = append(out, b[i])
		} else {
			out = append(out, 'x')
		}
		i++
	}
	return out
}
