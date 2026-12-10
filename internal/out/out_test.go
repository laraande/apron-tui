package out

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"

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
