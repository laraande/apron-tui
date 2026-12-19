// Package out is the only writer of the CLI commands to stdout and stderr
// (docs/DESIGN.md §2, V-S-5). Server data reaches it only as sanitize.Safe,
// or as a render.Line (Lines), which render builds from sanitize.Safe text
// and its own glyphs. Every line's text passes through sanitize.Block once
// more, so what it writes holds no bidirectional control, and no escape
// sequence but its own: the SGR of render's fixed styles (Lines), the
// prompt's erase to the end of the line, and bracketed paste on and off.
package out

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// Printer writes lines to one stream. It is safe for concurrent use.
type Printer struct {
	mu  sync.Mutex
	w   io.Writer
	raw bool  // the terminal is in raw mode: a line ends with \r\n
	err error // the first write that failed

	once map[string]bool // what Once has answered for
}

// Once reports true the first time it is called with key on this printer,
// false after: a note a run says once.
func (p *Printer) Once(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.once[key] {
		return false
	}
	if p.once == nil {
		p.once = map[string]bool{}
	}
	p.once[key] = true
	return true
}

// Err returns the first error of a line write, or nil: a line that was
// not written, such as on a full disk.
func (p *Printer) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// SetRaw tells the printer whether the terminal is in raw mode, where a
// line break does not return the cursor: lines then end with \r\n.
func (p *Printer) SetRaw(raw bool) {
	p.mu.Lock()
	p.raw = raw
	p.mu.Unlock()
}

// Prompt redraws the current line as s: a carriage return, s, and an erase
// to the end of the line. No line break is written.
func (p *Printer) Prompt(s sanitize.Safe) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = io.WriteString(p.w, "\r"+oneLine(s.String())+"\x1b[K")
}

// BracketedPaste turns the terminal's bracketed paste mode on or off, so
// that a paste arrives between markers (docs/DESIGN.md §7.3 "The paste").
func (p *Printer) BracketedPaste(on bool) {
	seq := "\x1b[?2004l"
	if on {
		seq = "\x1b[?2004h"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = io.WriteString(p.w, seq)
}

// Echo writes what the user typed or pasted: printable ASCII, and the
// backspace sequence "\b \b". Anything else is dropped.
func (p *Printer) Echo(b []byte) {
	var keep []byte
	for i := 0; i < len(b); i++ {
		switch {
		case b[i] > 0x20 && b[i] < 0x7f:
			keep = append(keep, b[i])
		case b[i] == '\b' && i+2 < len(b) && b[i+1] == ' ' && b[i+2] == '\b':
			keep = append(keep, "\b \b"...)
			i += 2
		}
	}
	if len(keep) == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, _ = p.w.Write(keep)
}

// oneLine is s with each line break as a space.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		return r
	}, sanitize.Block(s).String())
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

// Lines writes rendered lines (docs/DESIGN.md §2, §7.2). With styled (the
// stream is a terminal) each line is drawn from its spans: the line's text
// goes through the final sanitize.Block pass as a whole, like every line of
// out, is cut by span with sanitize.Split, as Line.Spans does, and each
// piece is wrapped in its span's SGR from render's fixed style table; the
// finished Line.Styled string is never written, as it would skip that
// pass. Render keeps a mark in its base's span, so no span it makes is
// known to start with a mark; the whole-line pass is a second guard, as a
// span made safe alone would get a U+25CC there. If Block would change the
// line (no render output is known to), each span's text is made safe
// alone instead. Without styled it writes each line's plain text, with no
// SGR.
func (p *Printer) Lines(lines []render.Line, o render.Options, styled bool) {
	for _, l := range lines {
		if !styled {
			p.write(l.Text())
			continue
		}
		p.writeRaw(drawSpans(l.Spans(), o.NoColor))
	}
}

// drawSpans is Lines' styled line: the spans' text made safe as a whole
// and cut by span, or each span's text alone if Block would change the
// whole, each piece in its span's SGR.
func drawSpans(spans []render.Span, noColor bool) string {
	texts := make([]sanitize.Safe, len(spans))
	var whole strings.Builder
	for _, s := range spans {
		whole.WriteString(s.Text.String())
	}
	if safe := sanitize.Block(whole.String()); safe.String() == whole.String() && len(spans) > 0 {
		sizes := make([]int, len(spans)-1)
		for i := range sizes {
			sizes[i] = len(spans[i].Text.String())
		}
		copy(texts, sanitize.Split(safe, sizes))
	} else {
		for i, s := range spans {
			texts[i] = sanitize.Block(s.Text.String())
		}
	}
	var b strings.Builder
	for i, s := range spans {
		b.WriteString(s.Style.SGR(noColor).Styled(texts[i].String()))
	}
	return b.String()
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
	if _, err := io.WriteString(b.p.w, b.p.lineEnds(sanitize.Block(string(s)).String())); err != nil {
		return 0, err
	}
	return len(s), nil
}

func (p *Printer) write(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// The final pass is belt and braces: the parts are safe already, and
	// the program's own text holds no escape.
	if _, err := io.WriteString(p.w, p.lineEnds(sanitize.Block(line).String()+"\n")); err != nil && p.err == nil {
		p.err = err
	}
}

// writeRaw writes a line whose SGR is render's own; the text in it has
// passed sanitize.Block already.
func (p *Printer) writeRaw(line string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := io.WriteString(p.w, p.lineEnds(line+"\n")); err != nil && p.err == nil {
		p.err = err
	}
}

// lineEnds turns each \n into \r\n in raw mode. Call it with mu held.
func (p *Printer) lineEnds(s string) string {
	if !p.raw {
		return s
	}
	return strings.ReplaceAll(s, "\n", "\r\n")
}
