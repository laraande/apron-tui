// Package out is the only writer of the CLI commands to stdout and stderr
// (docs/DESIGN.md §2, V-S-5). Server data reaches it only as sanitize.Safe;
// the program's own text passes through sanitize.Block too, so nothing that
// it writes can hold an escape sequence or a bidirectional control.
package out

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// Printer writes lines to one stream. It is safe for concurrent use.
type Printer struct {
	mu sync.Mutex
	w  io.Writer
}

// New returns a Printer on w.
func New(w io.Writer) *Printer { return &Printer{w: w} }

// Printf formats a line of the program's own. format is a constant of this
// program; every argument is sanitized text. A line break is added.
func (p *Printer) Printf(format string, args ...sanitize.Safe) {
	a := make([]any, len(args))
	for i, s := range args {
		a[i] = s.String()
	}
	p.write(fmt.Sprintf(format, a...))
}

// Println writes sanitized parts joined by a space, and a line break.
func (p *Printer) Println(parts ...sanitize.Safe) {
	s := make([]string, len(parts))
	for i, x := range parts {
		s[i] = x.String()
	}
	p.write(strings.Join(s, " "))
}

// JSON writes one ASCII-only JSON line (sanitize.JSON).
func (p *Printer) JSON(v sanitize.Safe) { p.write(v.String()) }

// Writer returns an io.Writer for text of the program's own that a library
// writes, such as the usage of a flag set. The text is cleaned as a Block.
func (p *Printer) Writer() io.Writer { return blockWriter{p} }

type blockWriter struct{ p *Printer }

func (b blockWriter) Write(s []byte) (int, error) {
	b.p.mu.Lock()
	defer b.p.mu.Unlock()
	if _, err := io.WriteString(b.p.w, sanitize.Block(string(s)).String()); err != nil {
		return 0, err
	}
	return len(s), nil
}

func (p *Printer) write(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// The final pass is belt and braces: the parts are safe already, and
	// the program's own text holds no escape.
	io.WriteString(p.w, sanitize.Block(line).String()+"\n")
}
