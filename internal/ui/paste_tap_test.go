package ui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// arrival is one write of the terminal, at a time after the start.
type arrival struct {
	at time.Duration
	b  string
}

// scripted is terminal input on a fake clock: each Read takes from the
// next write, and the clock moves to its time.
type scripted struct {
	writes []arrival
	now    time.Duration
}

func (s *scripted) Read(p []byte) (int, error) {
	if len(s.writes) == 0 {
		return 0, io.EOF
	}
	w := &s.writes[0]
	s.now = max(s.now, w.at)
	n := copy(p, w.b)
	w.b = w.b[n:]
	if w.b == "" {
		s.writes = s.writes[1:]
	}
	return n, nil
}

// ready: the next write is there, or comes within d.
func (s *scripted) ready(d time.Duration) bool {
	return len(s.writes) > 0 && s.writes[0].at <= s.now+d
}

// tapRun reads the writes through a pasteTap in reads of size bufSize, as
// Bubble Tea does, and returns what it handed on.
func tapRun(t testing.TB, bufSize int, writes ...arrival) string {
	t.Helper()
	s := &scripted{writes: slices.Clone(writes)}
	start := time.Unix(0, 0)
	tap := &pasteTap{src: s, ready: s.ready, now: func() time.Time { return start.Add(s.now) }}
	var out bytes.Buffer
	p := make([]byte, bufSize)
	for range 10000 {
		if len(s.writes) == 0 && !tap.open {
			return out.String()
		}
		n, err := tap.Read(p)
		if n > len(p) {
			t.Fatalf("read %d bytes into %d", n, len(p))
		}
		out.Write(p[:n])
		if err != nil {
			return out.String()
		}
	}
	t.Fatal("the tap does not end")
	return ""
}

const (
	ps = pasteStartSeq
	pe = pasteEndSeq
)

// one is a single write, at time 0.
func one(b string) []arrival { return []arrival{{0, b}} }

// byHand is one write per byte, 100 ms apart: a person typing.
func byHand(b string) []arrival {
	var w []arrival
	for i := range len(b) {
		w = append(w, arrival{time.Duration(i) * 100 * time.Millisecond, b[i : i+1]})
	}
	return w
}

var pasteTapCases = []struct {
	name   string
	writes []arrival
	want   string
}{
	// The bursts of docs/DESIGN.md §12 M2 (V-UX-3): a line break at the end
	// only is Return, after typed text.
	{"hello cr sends", one("hello\r"), "hello\r"},
	{"hello lf", one("hello\n"), "hello\n"},
	{"hello crlf once", one("hello\r\n"), "hello\r\n"},
	{"a lf b lf is a paste", one("a\nb\n"), ps + "a\nb" + pe},
	{"crlf breaks", one("a\r\nb\r\n"), ps + "a\r\nb" + pe},
	{"no break at the end", one("a\nb"), ps + "a\nb" + pe},
	{"three lines", one("one\ntwo\nthree\n"), ps + "one\ntwo\nthree" + pe},
	{"two breaks at the end", one("a\n\n"), ps + "a\n" + pe},
	{"typed", byHand("hi\r"), "hi\r"},
	{"typed lines", byHand("a\rb\r"), "a\rb\r"},
	{"a tab is text", one("a\tb\nc"), ps + "a\tb\nc" + pe},
	{"utf-8", one("héllo\nwörld\n"), ps + "héllo\nwörld" + pe},
	// A long paste in several reads is one paste.
	{"two reads", []arrival{{0, "a\nb\nc"}, {time.Millisecond, "d\ne\n"}}, ps + "a\nb\ncd\ne" + pe},
	{"a break between reads stays", []arrival{{0, "a\nb\n"}, {time.Millisecond, "c\n"}}, ps + "a\nb\nc" + pe},
	{"crlf across reads", []arrival{{0, "a\nb\r"}, {time.Millisecond, "\nc\r\n"}}, ps + "a\nb\r\nc" + pe},
	{"later input is keys", []arrival{{0, "a\nb\n"}, {time.Second, "x\r"}}, ps + "a\nb" + pe + "x\r"},
	{"just past the gap", []arrival{{0, "a\nb\n"}, {pasteGap + time.Millisecond, "c\r"}}, ps + "a\nb" + pe + "c\r"},
	{"escapes inside are dropped", []arrival{{0, "a\nb"}, {time.Millisecond, "\x1b[201~c\n"}}, ps + "a\nb[201~c" + pe},
	// Keys, never a paste.
	{"an arrow in the read", one("\x1b[Aa\nb"), "\x1b[Aa\nb"},
	{"alt+enter", one("\x1b\rb"), "\x1b\rb"},
	{"after a part of an escape", []arrival{{0, "\x1b"}, {time.Millisecond, "a\nb\n"}}, "\x1ba\nb\n"},
	{"after a lone esc", []arrival{{0, "\x1b"}, {time.Second, "a\nb\n"}}, "\x1b" + ps + "a\nb" + pe},
	// Found by the M2.3c code review.
	{"first read ends at a line break", []arrival{{0, "line1\r"}, {0, "line2\rline3\r"}}, ps + "line1\rline2\rline3" + pe},
	{"waiting input is an escape", []arrival{{0, "ok\r"}, {0, "\x1b[<65;10;5M"}}, "ok\r\x1b[<65;10;5M"},
	{"waiting input is a Return", []arrival{{0, "ok\r"}, {0, "\r"}}, "ok\r\r"},
	{"a form feed inside", one("a\fb\nc\n"), ps + "a\fb\nc" + pe},
	{"a control key inside", one("a\x15\nb"), ps + "a\x15\nb" + pe},
	{"backspace inside", one("a\x7f\nb"), ps + "a\x7f\nb" + pe},
	{"only line breaks", one("\r\r"), "\r\r"},
	{"only crlfs", one("\r\n\r\n"), "\r\n\r\n"},
	{"a word, then Return, typed later", []arrival{{0, "ok\r"}, {time.Second, "next"}}, "ok\rnext"},
	{"inside a real paste", []arrival{{0, ps + "x"}, {time.Millisecond, "a\nb\n"}, {2 * time.Millisecond, pe}}, ps + "xa\nb\n" + pe},
	{"after a real paste", []arrival{{0, ps + "x" + pe}, {time.Second, "a\nb\n"}}, ps + "x" + pe + ps + "a\nb" + pe},
}

// TestPasteTap pins the burst rule of docs/DESIGN.md §8.3 at the input:
// which reads go on as a bracketed paste, and which as keys.
func TestPasteTap(t *testing.T) {
	for _, c := range pasteTapCases {
		t.Run(c.name, func(t *testing.T) {
			if got := tapRun(t, 4096, c.writes...); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestPasteTapCasesRunTwice: tapRun leaves the case table as it was, so each
// case comes out the same when run a second time in one process. That is
// what a rerun of TestPasteTap (go test -count=2 or more) needed: the first
// run used to empty every case's writes. The tap runs on a fake clock, so a
// run with -count=1 never met this; a failure there has another cause.
func TestPasteTapCasesRunTwice(t *testing.T) {
	for _, c := range pasteTapCases {
		for run := 1; run <= 2; run++ {
			if got := tapRun(t, 4096, c.writes...); got != c.want {
				t.Errorf("%s, run %d: got %q\nwant %q", c.name, run, got, c.want)
			}
		}
	}
}

// TestPasteTapKeepsWrites: a case's writes hold the same bytes after tapRun
// ran them, so FuzzPasteTap's seeds, built from the table, are not empty.
func TestPasteTapKeepsWrites(t *testing.T) {
	for _, c := range pasteTapCases {
		before := slices.Clone(c.writes)
		tapRun(t, 4096, c.writes...)
		if !slices.Equal(before, c.writes) {
			t.Errorf("%s: writes changed: %q, was %q", c.name, arrivalBytes(c.writes), arrivalBytes(before))
		}
	}
}

// arrivalBytes gives each write's bytes, for a message that prints them
// escaped (%q): the cases hold escape sequences.
func arrivalBytes(ws []arrival) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.b
	}
	return out
}

// TestPasteTapSmallReads: a paste longer than a read stays one paste, and
// its last line break is dropped also when a read ends on it. The first read
// holds a line break and the byte after it, as Bubble Tea's 4096 bytes do.
func TestPasteTapSmallReads(t *testing.T) {
	line := "line of text\n"
	text := strings.Repeat(line, 30)
	want := ps + strings.TrimSuffix(text, "\n") + pe
	for size := pasteMarks + len(line) + 1; size < 80; size++ {
		if got := tapRun(t, size, one(text)...); got != want {
			t.Fatalf("reads of %d: got %q\nwant %q", size, got, want)
		}
	}
}

// TestPasteTapTinyReads: a reader too small for the markers gets the input
// unchanged.
func TestPasteTapTinyReads(t *testing.T) {
	if got := tapRun(t, pasteMarks, one("a\nb\n")...); got != "a\nb\n" {
		t.Errorf("got %q", got)
	}
}

// FuzzPasteTap: any input, in any writes and reads, comes through with
// only the tap's markers added and, in a paste, ESC and line breaks at its
// end taken out; and every paste the tap opens, it ends.
func FuzzPasteTap(f *testing.F) {
	for _, c := range pasteTapCases {
		var b []byte
		for _, w := range c.writes {
			b = append(b, w.b...)
		}
		f.Add(b, []byte{3, 0, 200}, uint8(40))
	}
	f.Add([]byte("a\nb\nc\nd\ne\nf\n"), []byte{2, 1, 2, 1}, uint8(15))
	f.Fuzz(func(t *testing.T, in, gaps []byte, size uint8) {
		// Cut in into writes: each gap byte is a write's length and, in
		// ms, the pause before the next.
		var writes []arrival
		at := time.Duration(0)
		rest := in
		for i := 0; len(rest) > 0; i++ {
			n := len(rest)
			if i < len(gaps) && gaps[i] > 0 {
				n = min(n, int(gaps[i]))
				at += time.Duration(gaps[i]) * time.Millisecond / 8
			}
			writes = append(writes, arrival{at, string(rest[:n])})
			rest = rest[n:]
		}
		out := tapRun(t, int(size)+1, writes...)
		if bytes.Contains(in, []byte{0x1b}) {
			return // the escape rules are TestPasteTap's
		}
		// Without ESC in the input, every marker is the tap's: they
		// alternate, start first, and the last paste is ended.
		var got []byte
		open := false
		for s := out; s != ""; {
			switch {
			case strings.HasPrefix(s, ps):
				if open {
					t.Fatalf("a paste opened inside a paste: %q", out)
				}
				open, s = true, s[len(ps):]
			case strings.HasPrefix(s, pe):
				if !open {
					t.Fatalf("an end without a start: %q", out)
				}
				open, s = false, s[len(pe):]
			default:
				got, s = append(got, s[0]), s[1:]
			}
		}
		if open {
			t.Fatalf("a paste never ended: %q", out)
		}
		// What is left is the input, less some line breaks.
		j := 0
		for _, c := range in {
			if j < len(got) && got[j] == c {
				j++
			} else if c != '\r' && c != '\n' {
				t.Fatalf("byte %q lost: in %q, out %q", c, in, out)
			}
		}
		if j != len(got) {
			t.Fatalf("bytes added: in %q, out %q", in, out)
		}
	})
}

// TestPasteTapThroughBubbleTea: Bubble Tea, reading through the tap, gets
// a burst with a line break inside as one PasteMsg, and Return after a
// word as Enter. The input is a pipe, so fdReady waits on a real fd.
func TestPasteTapThroughBubbleTea(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"one\ntwo\nthree\n", []string{"paste \"one\\ntwo\\nthree\""}},
		{"hello\r", []string{"key h", "key e", "key l", "key l", "key o", "key enter"}},
		// The rest of the §12 M2 bursts (V-UX-3): the shell then takes
		// enter, ctrl+j as one press (TestBurstCRLFOnceEnhanced and the
		// legacy \r\n test), and ctrl+j as Return with return_key = "lf".
		{"hello\r\n", []string{"key h", "key e", "key l", "key l", "key o", "key enter", "key ctrl+j"}},
		{"hello\n", []string{"key h", "key e", "key l", "key l", "key o", "key ctrl+j"}},
		{"a\nb\n", []string{`paste "a\nb"`}},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			// Only the writer is closed: Bubble Tea's input goroutine can
			// outlive Run, still asking r for its fd, and the EOF ends it.
			// Closing r here was a data race (CI, linux/arm64).
			defer w.Close()
			rec := &msgRecorder{want: len(c.want)}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p := tea.NewProgram(rec, tea.WithContext(ctx), tea.WithInput(&pasteTap{File: r}), tea.WithOutput(io.Discard))
			if _, err := w.WriteString(c.in); err != nil {
				t.Fatal(err)
			}
			if _, err := p.Run(); err != nil {
				t.Fatal(err)
			}
			if strings.Join(rec.got, "|") != strings.Join(c.want, "|") {
				t.Errorf("got %q, want %q", rec.got, c.want)
			}
		})
	}
}

// msgRecorder keeps the keys and pastes it gets, and quits after want.
type msgRecorder struct {
	got  []string
	want int
}

func (r *msgRecorder) Init() tea.Cmd { return nil }

func (r *msgRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		r.got = append(r.got, "key "+msg.String())
	case tea.PasteMsg:
		r.got = append(r.got, fmt.Sprintf("paste %q", msg.Content))
	default:
		return r, nil
	}
	if len(r.got) >= r.want {
		return r, tea.Quit
	}
	return r, nil
}

func (r *msgRecorder) View() tea.View { return tea.NewView("") }
