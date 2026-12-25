package signin

import (
	"time"

	"github.com/laraande/apron-tui/internal/auth"
)

// pasteEvent is what a prompt has after a pasteInput read its keys.
type pasteEvent int

const (
	// pasteReading: nothing complete yet.
	pasteReading pasteEvent = iota
	// pasteDone: a paste is complete. Its text is empty for Enter alone, and
	// for a paste of which nothing is kept (blanks, non-ASCII).
	pasteDone
	// pasteCancelled: a cancel key (docs/DESIGN.md §7.1, V-UX-1).
	pasteCancelled
	// pasteEnded: the input ended with nothing read.
	pasteEnded
)

// pasteInput is where a prompt takes pasted text from the keys of a
// terminal in raw mode, or from stdin: the paste reader, its quiet timer,
// the keys channel, and the end of input. The prompt selects on input and
// quietC, beside what else it waits for, and hands what it receives to
// read and quietDone. Call stop when the prompt ends.
type pasteInput struct {
	keys  <-chan []byte
	pr    auth.PasteReader
	quiet *time.Timer
	ended bool // the input has ended
}

func newPasteInput(keys <-chan []byte) *pasteInput {
	quiet := time.NewTimer(time.Hour)
	quiet.Stop()
	return &pasteInput{keys: keys, quiet: quiet}
}

func (p *pasteInput) stop() { p.quiet.Stop() }

// input is the keys channel; nil once leave was called.
func (p *pasteInput) input() <-chan []byte { return p.keys }

// quietC fires when a held line break or Esc has had its quiet time; nil
// while neither is held.
func (p *pasteInput) quietC() <-chan time.Time {
	if !p.pr.Pending() {
		return nil
	}
	return p.quiet.C
}

// read takes what input gave. echo is what a prompt that shows the paste
// writes. A closed channel is the end of the input: what was read is the
// paste, but a lone Esc held after text cancels, and with nothing read it is
// pasteEnded, each time it is read.
func (p *pasteInput) read(b []byte, ok bool) (echo []byte, text string, ev pasteEvent) {
	if !ok {
		p.ended = true
		st := p.pr.End()
		if p.pr.Text() == "" {
			return nil, "", pasteEnded
		}
		text, ev = p.take(st)
		return nil, text, ev
	}
	echo, st := p.pr.Feed(b)
	if p.pr.Pending() {
		p.quiet.Reset(auth.QuietTime)
	}
	text, ev = p.take(st)
	return echo, text, ev
}

// quietDone takes what quietC gave.
func (p *pasteInput) quietDone() (text string, ev pasteEvent) {
	return p.take(p.pr.Timeout())
}

// take turns the reader's status into an event. A complete paste is taken
// out of the reader, which starts a new one.
func (p *pasteInput) take(st auth.PasteStatus) (string, pasteEvent) {
	switch st {
	case auth.Cancelled:
		return "", pasteCancelled
	case auth.Reading:
		return "", pasteReading
	}
	text := p.pr.Text()
	p.pr.Reset()
	return text, pasteDone
}

// typing reports text that is there and not yet submitted.
func (p *pasteInput) typing() bool { return p.pr.Text() != "" }

// leave stops reading the input, for a prompt that goes on without it once
// it has ended.
func (p *pasteInput) leave() { p.keys = nil }
