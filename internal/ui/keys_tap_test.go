package ui

import (
	"os"
	"testing"
	"time"
)

var lineBreakCases = []struct {
	name string
	in   string
	want lineBreakCounts
}{
	{"cr", "\r", lineBreakCounts{CR: 1}},
	{"lf", "\n", lineBreakCounts{LF: 1}},
	{"crlf", "\r\n", lineBreakCounts{CRLF: 1}},
	{"cr cr", "\r\r", lineBreakCounts{CR: 2}},
	{"lf cr", "\n\r", lineBreakCounts{CR: 1, LF: 1}},
	{"word and return", "hello\r", lineBreakCounts{CR: 1, TextReturn: 1}},
	{"cr then text", "\rab", lineBreakCounts{CR: 1}},
	{"alt+enter", "\x1b\r", lineBreakCounts{}},
	{"alt+ctrl+j", "\x1b\n", lineBreakCounts{}},
	{"kitty enter", "\x1b[13u", lineBreakCounts{}},
	{"kitty shift+enter then cr", "\x1b[13;2u\r", lineBreakCounts{CR: 1}},
	{"ss3 f1 then cr", "\x1bOP\r", lineBreakCounts{CR: 1}},
	{"osc reply bel", "\x1b]11;rgb:0000/0000/0000\x07\n", lineBreakCounts{LF: 1}},
	{"osc reply st", "\x1b]11;rgb:0\r\n\x1b\\\n", lineBreakCounts{LF: 1}},
	{"dcs reply", "\x1bP>|xterm\r\x1b\\\r", lineBreakCounts{CR: 1}},
	{"paste", "\x1b[200~a\r\nb\nc\r\x1b[201~", lineBreakCounts{}},
	{"paste then return", "\x1b[200~a\r\n\x1b[201~\r", lineBreakCounts{CR: 1}},
	{"paste with escapes", "\x1b[200~\x1b[20\x1b[201\x1b\x1b[201~\n", lineBreakCounts{LF: 1}},
	{"esc esc", "\x1b\x1b[A\r", lineBreakCounts{CR: 1}},
	{"csi interrupted", "\x1b[1\x1b[A\n", lineBreakCounts{LF: 1}},
	{"long csi", "\x1b[" + "1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1;1" + "u\r", lineBreakCounts{CR: 1}},
	{"200 with long params is not a paste", "\x1b[200;" + "0000000000000000" + "~\r", lineBreakCounts{CR: 1}},
}

// TestLineBreaks checks the counts on each case whole and split at every
// byte, so a read boundary changes nothing (docs/DESIGN.md §8.3: a \n that
// follows a \r is the same key press, also across reads).
func TestLineBreaks(t *testing.T) {
	for _, c := range lineBreakCases {
		t.Run(c.name, func(t *testing.T) {
			var whole lineBreaks
			whole.feed([]byte(c.in))
			if got := whole.counts(); got != c.want {
				t.Fatalf("whole: %+v, want %+v", got, c.want)
			}
			for i := range len(c.in) + 1 {
				var l lineBreaks
				l.feed([]byte(c.in[:i]))
				l.feed([]byte(c.in[i:]))
				if got := l.counts(); got != c.want {
					t.Errorf("split at %d: %+v, want %+v", i, got, c.want)
				}
			}
		})
	}
}

// FuzzLineBreaks: no panic, and feeding byte by byte or in two parts gives
// the counts of feeding the whole.
func FuzzLineBreaks(f *testing.F) {
	for _, c := range lineBreakCases {
		f.Add([]byte(c.in), uint8(len(c.in)/2))
	}
	f.Fuzz(func(t *testing.T, b []byte, cut uint8) {
		var whole, bytewise, split lineBreaks
		whole.feed(b)
		for _, c := range b {
			bytewise.feed([]byte{c})
		}
		i := min(int(cut), len(b))
		split.feed(b[:i])
		split.feed(b[i:])
		w := whole.counts()
		if g := bytewise.counts(); g != w {
			t.Fatalf("byte by byte %+v, whole %+v", g, w)
		}
		if g := split.counts(); g != w {
			t.Fatalf("split at %d %+v, whole %+v", i, g, w)
		}
		if n := w.CR + w.LF + 2*w.CRLF; n > len(b) {
			t.Fatalf("counted %d line-break bytes in %d bytes", n, len(b))
		}
		if len(whole.csi) > csiMax {
			t.Fatalf("csi buffer grew to %d", len(whole.csi))
		}
	})
}

// TestTapFileCountsReads reads through the tap from a pipe: the bytes pass
// through unchanged and each change of the counts is sent once.
func TestTapFileCountsReads(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	var got []lineBreakCounts
	c := newClock()
	tap := &tapFile{File: r, now: c.now, send: func(m any) { got = append(got, lineBreakCounts(m.(lineBreaksMsg))) }}

	buf := make([]byte, 64)
	// The LF right after the CR completes it; the CR and the LF a second
	// apart are two presses.
	for _, step := range []struct {
		chunk string
		after time.Duration
	}{{"ab", 0}, {"\r", 0}, {"\n", time.Millisecond}, {"x\n", 0}, {"\r", 0}, {"\n", time.Second}} {
		c.step(step.after)
		chunk := step.chunk
		if _, err := w.WriteString(chunk); err != nil {
			t.Fatal(err)
		}
		n, err := tap.Read(buf)
		if err != nil {
			t.Fatal(err)
		}
		if string(buf[:n]) != chunk {
			t.Fatalf("read %q, want %q", buf[:n], chunk)
		}
	}
	want := []lineBreakCounts{{CR: 1}, {CRLF: 1}, {LF: 1, CRLF: 1, TextReturn: 1}, {CR: 1, LF: 1, CRLF: 1, TextReturn: 1}, {CR: 1, LF: 2, CRLF: 1, TextReturn: 1}}
	if len(got) != len(want) {
		t.Fatalf("sent %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if tap.Fd() != r.Fd() {
		t.Error("the tap hides the file descriptor; Bubble Tea would not see a terminal")
	}
}

// TestTapLoneEscThenReturn: a lone Esc and a Return pressed later are two
// keys; Alt+Enter (ESC CR) arrives in one write. Without the reset the CR
// was taken as Alt+Enter and not counted.
func TestTapLoneEscThenReturn(t *testing.T) {
	c := newClock()
	tap := &tapFile{now: c.now}
	tap.observe([]byte("\x1b"))
	c.step(3 * time.Second)
	if got, _ := tap.observe([]byte("\r")); got != (lineBreakCounts{CR: 1}) {
		t.Errorf("Esc, 3 s, CR: %+v, want one CR", got)
	}
	tap.observe([]byte("\x1b\r")) // Alt+Enter in one write
	if got := tap.lb.counts(); got != (lineBreakCounts{CR: 1}) {
		t.Errorf("after Alt+Enter: %+v, want still one CR", got)
	}
}

// TestTapIdleEndsEveryEscape: Alt+[, Alt+], Alt+O, Alt+P, Alt+_ typed alone
// leave the scanner inside what looks like a sequence; after a pause the
// next Returns count. A paste is not ended by a pause.
func TestTapIdleEndsEveryEscape(t *testing.T) {
	for _, start := range []string{"\x1b", "\x1b[", "\x1b[1;", "\x1b]", "\x1bP", "\x1b_", "\x1b^", "\x1bX", "\x1bO", "\x1b]x\x1b"} {
		c := newClock()
		tap := &tapFile{now: c.now}
		tap.observe([]byte(start))
		c.step(time.Second)
		tap.observe([]byte("\r"))
		c.step(time.Second)
		if got, _ := tap.observe([]byte("\r")); got != (lineBreakCounts{CR: 2}) {
			t.Errorf("%q, pause, CR, pause, CR: %+v, want two CRs", start, got)
		}
	}
	c := newClock()
	tap := &tapFile{now: c.now}
	tap.observe([]byte("\x1b[200~a"))
	c.step(time.Second)
	if got, _ := tap.observe([]byte("\r\x1b[201~")); got != (lineBreakCounts{}) {
		t.Errorf("slow paste: %+v, want nothing counted", got)
	}
}

// TestTapTextWithReturn counts reads that hold text and then a Return: a
// phone keyboard sends a composed word with its Return in one write.
func TestTapTextWithReturn(t *testing.T) {
	c := newClock()
	tap := &tapFile{now: c.now}
	for _, chunk := range []string{"hello\r", "x", "\r", "\x1b[A\r", "ab\r\ncd\n"} {
		c.step(time.Second)
		tap.observe([]byte(chunk))
	}
	if got := tap.lb.counts().TextReturn; got != 3 {
		t.Errorf("TextReturn = %d, want 3 (hello, ab, cd)", got)
	}
}
