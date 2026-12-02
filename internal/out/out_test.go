package out

import (
	"bytes"
	"fmt"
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
