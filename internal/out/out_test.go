package out

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

func TestPrinter(t *testing.T) {
	var b bytes.Buffer
	p := New(&b)
	evil := "\x1b]0;pwned\x07a\u202eb\x1b[2J"
	p.Printf("server %s (%s)", sanitize.Ident(evil), sanitize.Line("wss://x/"))
	p.Println(sanitize.Ident("ada"), sanitize.Line(evil))
	js, err := sanitize.JSON([]byte("{\"t\":\"\u202e\"}"))
	if err != nil {
		t.Fatal(err)
	}
	p.JSON(js)
	fmt.Fprintf(p.Writer(), "usage: %s\n", evil)
	got := b.String()
	if strings.ContainsAny(got, "\x1b\x07\u202e") {
		t.Errorf("unsafe output %q", got)
	}
	if strings.Count(got, "\n") != 4 {
		t.Errorf("lines: %q", got)
	}
	if !strings.HasPrefix(got, "server ab (wss://x/)\nada ab\n") {
		t.Errorf("output %q", got)
	}
}

// In raw mode a line ends with \r\n, also from Writer.
func TestPrinterRaw(t *testing.T) {
	var b bytes.Buffer
	p := New(&b)
	p.SetRaw(true)
	p.Printf("a %s", sanitize.Line("b"))
	if _, err := io.WriteString(p.Writer(), "c\nd\n"); err != nil {
		t.Fatal(err)
	}
	p.SetRaw(false)
	p.Printf("e")
	if got := b.String(); got != "a b\r\nc\r\nd\r\ne\n" {
		t.Errorf("output %q", got)
	}
}

func TestPrinterPrompt(t *testing.T) {
	var b bytes.Buffer
	p := New(&b)
	p.Prompt(sanitize.Block("wait\nx\x1b[2J\u202e > "))
	if got := b.String(); got != "\rwait x\u241b > \x1b[K" {
		t.Errorf("prompt %q", got)
	}
}

func TestPrinterEcho(t *testing.T) {
	var b bytes.Buffer
	p := New(&b)
	p.Echo([]byte("ab\x1b[2J\r\n\x07\u00e9c\b \bd\b\x7f"))
	if got := b.String(); got != "ab[2Jc\b \bd" {
		t.Errorf("echo %q", got)
	}
	b.Reset()
	p.Echo([]byte("\x01"))
	if b.Len() != 0 {
		t.Errorf("echo of nothing wrote %q", b.String())
	}
}

func TestPrinterBracketedPaste(t *testing.T) {
	var b bytes.Buffer
	p := New(&b)
	p.BracketedPaste(true)
	p.BracketedPaste(false)
	if got := b.String(); got != "\x1b[?2004h\x1b[?2004l" {
		t.Errorf("output %q", got)
	}
}

func TestLines(t *testing.T) {
	o := render.Options{Width: 40}
	lines := render.Markdown("**bold** and [a link](https://example.org/x)\n\n- item", o)
	t.Run("terminal", func(t *testing.T) {
		var b bytes.Buffer
		New(&b).Lines(lines, o, true)
		var want string
		for _, l := range lines {
			want += l.Styled(o) + "\n"
		}
		// For clean text the spans draw what Line.Styled does.
		if b.String() != want {
			t.Errorf("got %q\nwant %q", b.String(), want)
		}
		if !strings.Contains(b.String(), "\x1b[1mbold\x1b[m") {
			t.Errorf("no bold: %q", b.String())
		}
	})
	// A style that ends just before a combining mark or a joiner in the
	// markdown: render keeps the joined cluster in one span (é in bold;
	// the joiner case forms no bold at all), and the final pass over the
	// whole line passes it unchanged, so the line is drawn exactly as
	// render made it.
	t.Run("joiner at a style edge", func(t *testing.T) {
		for _, md := range []string{"**e**\u0301 ok", "**\U0001F468**\u200d\U0001F469 ok"} {
			ls := render.Markdown(md, o)
			var b bytes.Buffer
			New(&b).Lines(ls, o, true)
			var want string
			for _, l := range ls {
				want += l.Styled(o) + "\n"
			}
			if b.String() != want {
				t.Errorf("%q: got %q\nwant %q", md, b.String(), want)
			}
		}
	})
	t.Run("raw", func(t *testing.T) {
		var b bytes.Buffer
		p := New(&b)
		p.SetRaw(true)
		p.Lines(lines, o, true)
		if strings.Contains(strings.ReplaceAll(b.String(), "\r\n", ""), "\n") || !strings.HasSuffix(b.String(), "\r\n") {
			t.Errorf("line ends: %q", b.String())
		}
	})
	t.Run("not a terminal", func(t *testing.T) {
		var b bytes.Buffer
		p := New(&b)
		p.SetRaw(true)
		p.Lines(lines, o, false)
		if strings.Contains(b.String(), "\x1b") || !strings.HasPrefix(b.String(), "bold and a link <https://example.org/x>\r\n") {
			t.Errorf("got %q", b.String())
		}
	})
}
