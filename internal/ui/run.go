package ui

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// RunShell runs the UI on the terminal in and out until the user quits or
// ctx ends. Each server's session runs while the UI does; its events reach
// the shell as messages (docs/DESIGN.md §3). RunShell returns when every
// session has stopped.
//
// SIGINT and SIGTERM are the caller's: it ends ctx for them, except a
// SIGINT during a sign-in, which cancels the sign-in only (cmd/apron-tui
// signals.go; docs/DESIGN.md §7.1, V-UX-1), and a SIGINT while the
// Preferences' editor runs, which it ignores (Prefs.IgnoreInterrupt). Bubble Tea's own handler is
// off: it would quit on a SIGINT that comes while tea.Exec hands the
// terminal back after a sign-in, after it stops ignoring signals and
// before the terminal is raw again (found by the M2.3d2 code review).
func RunShell(parent context.Context, in *os.File, out io.Writer, servers []Server, o Options) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	m := NewShell(servers, o)
	m.term = in
	// The tap finds a paste in a terminal without bracketed paste
	// (paste_tap.go; docs/DESIGN.md §8.3, UX-9).
	program := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(&pasteTap{File: in}), tea.WithOutput(out),
		tea.WithoutSignalHandler()}
	if o.Kitty {
		program = append(program, tea.WithImageProtocol(tea.ImageProtocolKitty)) // M3.12c2, B18
	}
	p := tea.NewProgram(m, program...)
	var wg sync.WaitGroup
	run := func(i int, s *client.Session) {
		wg.Go(func() { _ = s.Run(ctx) }) // how it ended reaches the shell as events
		wg.Go(func() {
			client.Relay(ctx, s.Events(), func(ev client.Event) { p.Send(serverMsg{i, ev}) })
		})
	}
	for i, s := range servers {
		if s.Session != nil {
			run(i, s.Session)
		}
	}
	// A session added while the UI runs: after a sign-in from inside it,
	// or a yes to the N79 question (signin.go). The shell calls it from
	// its own goroutine, before Run returns, so wg.Wait below waits for
	// it too.
	m.start = run
	_, err := p.Run()
	cancel()
	if m.prefsUndo != nil {
		// An e whose exec Bubble Tea never took: SIGINT ends the program
		// again, and the next one kills a stalled shutdown (F2 of
		// fix-editor-ctrl-c-quits).
		m.prefsUndo()
	}
	if m.record.answer == statusYes {
		// A done record outlives the program: it goes on every exit, a
		// quit, a signal, or an error (docs/DESIGN.md §8.11).
		_, _ = io.WriteString(out, ClearStatus)
	}
	if o.Restored != nil {
		(*o.Restored)()
	}
	wg.Wait()
	switch {
	case err == nil:
	case errors.Is(err, tea.ErrProgramPanic):
		return err // a bug, never a clean end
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
