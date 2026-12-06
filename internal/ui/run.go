package ui

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// RunShell runs the UI on the terminal in and out until the user quits or
// ctx ends. Each server's session runs while the UI does; its events reach
// the shell as messages (docs/DESIGN.md §3). RunShell returns when every
// session has stopped.
func RunShell(parent context.Context, in *os.File, out io.Writer, servers []Server, o Options) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	m := NewShell(servers, o)
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out))
	var wg sync.WaitGroup
	for i, s := range servers {
		if s.Session == nil {
			continue
		}
		wg.Go(func() { s.Session.Run(ctx) })
		wg.Go(func() {
			for ev := range s.Session.Events() {
				p.Send(serverMsg{i, ev})
			}
		})
	}
	_, err := p.Run()
	cancel()
	wg.Wait()
	if m.record.answer == statusYes {
		// A done record outlives the program: it goes on every exit, a
		// quit, a signal, or an error (docs/DESIGN.md §8.11).
		_, _ = io.WriteString(out, ClearStatus)
	}
	switch {
	case err == nil:
	case errors.Is(err, tea.ErrProgramPanic):
		return err // a bug, never a clean end
	case errors.Is(err, tea.ErrInterrupted):
		// SIGINT from outside (kill -INT): a quit, as Ctrl+C is.
	case errors.Is(err, tea.ErrProgramKilled) && parent.Err() != nil:
		// The caller ended the UI (main's signal context). The check is on
		// parent, not ctx: cancel above has ended ctx in every case.
	default:
		return err
	}
	return nil
}

// ASCIILocale reports whether the locale is not UTF-8, so the UI draws
// ASCII glyphs (docs/DESIGN.md §8.1). The first of LC_ALL, LC_CTYPE, and
// LANG that is set decides, as in POSIX; none set is the C locale.
func ASCIILocale(getenv func(string) string) bool {
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := getenv(k); v != "" {
			v = strings.ToLower(v)
			return !strings.Contains(v, "utf-8") && !strings.Contains(v, "utf8")
		}
	}
	return true
}
