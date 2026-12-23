package ui

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// $BROWSER in the links view (docs/DESIGN.md §9.3 "Opening"; slice M3.10c,
// brief docs/briefs/M3.10c.md). The program is started by the caller
// (cmd/apron-tui); here is what the bar says of it.

// browserWatch is how long a run of $BROWSER is watched for its end (B6).
const browserWatch = 15 * time.Second

// EnvBrowser is $BROWSER as read at the start.
type EnvBrowser struct {
	// Unsupported: the value holds %s or a quote, and nothing is started
	// (B2); Start is then nil.
	Unsupported bool
	// Start starts the program with url as its last argument. ended gets,
	// once, the exit status it ended with, or -1 for a signal; the channel
	// takes it with nothing reading it, so that the program is always
	// reaped.
	Start func(url string) (ended <-chan int, err error)
}

// browserEnded is a run of $BROWSER that failed within the watch.
type browserEnded struct{ run, code int }

// runBrowser starts b on address and watches the run; said is the bar's
// words, watch the command that reports its failure (B5, B6, B8).
func (m *Shell) runBrowser(b *EnvBrowser, address string) (said, watch tea.Cmd) {
	if b.Unsupported {
		said = m.say("copied; $BROWSER can't hold quotes or %s", stWarn)
		m.notice.short = sanitize.Line("copied; $BROWSER: no quotes or %s")
		return said, nil
	}
	ended, err := b.Start(address)
	if err != nil {
		return m.say("copied; could not start $BROWSER", stWarn), nil
	}
	m.browserRuns++
	m.links.run = m.browserRuns
	return m.say("copied, and started $BROWSER", stPlain), watchRun(m.browserRuns, ended, m.browserWait)
}

// watchRun waits for the end of run, at most wait: nothing is said of a
// run that ends with status 0, or later (B6). Bubble Tea does not wait
// for it when the program ends (B9).
func watchRun(run int, ended <-chan int, wait time.Duration) tea.Cmd {
	return func() tea.Msg {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case code := <-ended:
			if code != 0 {
				return browserEnded{run, code}
			}
		case <-t.C:
		}
		return nil
	}
}

// browserFailed says that a run failed, wherever the user is by then (B7).
// While a sign-in has the terminal it is dropped: the sign-in's result is
// said in its place. The address is never in it (B6).
func (m *Shell) browserFailed(f browserEnded) tea.Cmd {
	if m.signing {
		return nil
	}
	short := "$BROWSER failed"
	if f.code >= 0 {
		short += " (exit " + strconv.Itoa(f.code) + ")"
	}
	cmd := m.say(short+": the page may not have opened", stWarn)
	m.notice.short = sanitize.Line(short)
	if m.links != nil && m.links.run == f.run {
		// B8: a repeat of the latest Enter keeps its own run's failure.
		m.links.said = m.notice
	}
	return cmd
}
