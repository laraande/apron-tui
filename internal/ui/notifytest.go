package ui

import (
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /notify test (docs/DESIGN.md §8.11; slice M4.5b, docs/briefs/M4.5b.md):
// testWait after Enter, what notify has turned on goes, a banner and the
// bell, whether or not the terminal is attended and whatever is paused or
// muted, and the status bar says what was sent. It belongs to no server. The
// countdown and the result stand where a notice would, under one, and are
// kept apart from Shell.notice: a notice ends after 10 s and at any key, and
// the result waits for the first key, click or wheel that sees it.

// testWait is the time from Enter to the test.
const testWait = 5 * time.Second

// testState is where /notify test is.
type testState uint8

const (
	testNone     testState = iota
	testCounting           // Enter was pressed; due is ahead, or the return is
	testDone               // the result is in the bar
)

// notifyTest is the test under way, or its result.
type notifyTest struct {
	state testState
	// n numbers the countdown: a tick of another one does nothing.
	n   int
	due time.Time
	// missed: due came while an editor or a sign-in had the terminal, so
	// that the test is not sent (B8); said once the return is handled.
	missed bool
	// text and short are the result's words, and st their color.
	text, short sanitize.Safe
	st          style
}

// notifyTickMsg is a step of countdown n.
type notifyTickMsg struct{ n int }

// The words of B1 and B7: long and short.
const (
	nothingOnText  = "nothing to test: notify in config.toml has neither desktop nor bell"
	nothingOnShort = "nothing to test: no desktop or bell in notify"
	unknownText    = `nothing to test: this terminal is not known; "osc777" or "osc9" in notify forces one`
	unknownShort   = "nothing to test: terminal not known"
)

// notifyLine is /notify test (B1, B2), run here and never sent (N116).
func (m *Shell) notifyLine(text string, f []string) tea.Cmd {
	if len(f) != 2 || f[1] != "test" {
		return m.say("/notify test", stWarn)
	}
	// Not accepted: nothing is sent, so a late placement goes on.
	m.remember(text)
	m.clearText()
	m.inTop = 0
	o := m.opts.Banner
	switch {
	case m.opts.Bell:
	case !o.Desktop && o.Forced == notify.NoProtocol:
		return m.nothingToTest(nothingOnText, nothingOnShort)
	case m.bannerInUse() == notify.NoProtocol && !m.banners.waiting:
		return m.nothingToTest(unknownText, unknownShort)
	}
	t := &m.test
	*t = notifyTest{state: testCounting, n: t.n + 1, due: m.clock().Add(testWait)}
	return m.testTick()
}

// nothingToTest is B1's answer, at once: a notice, which ends any test.
func (m *Shell) nothingToTest(long, short string) tea.Cmd {
	m.endTest()
	cmd := m.say(long, stWarn)
	m.notice.short = sanitize.Line(short)
	return cmd
}

// endTest takes the countdown or the result away.
func (m *Shell) endTest() { m.test = notifyTest{n: m.test.n} }

// testTick wakes the shell when the countdown's number changes, and at due.
func (m *Shell) testTick() tea.Cmd {
	d := m.test.due.Sub(m.clock()) % time.Second
	if d <= 0 {
		d = time.Second
	}
	n := m.test.n
	return tea.Tick(d, func(time.Time) tea.Msg { return notifyTickMsg{n} })
}

// notifyTicked is a step of countdown n: the next one, or the test once it
// is due (B4, B5, B8).
func (m *Shell) notifyTicked(n int) tea.Cmd {
	t := &m.test
	switch {
	case t.state != testCounting || t.n != n || t.missed:
		return nil
	case m.clock().Before(t.due):
		return m.testTick()
	case m.handovers > 0:
		t.missed = true
		return nil
	}
	m.sendTest()
	return nil
}

// testReturned is B8 at the return of an editor or a sign-in: a test that
// came due meanwhile is not sent, and the bar says so.
func (m *Shell) testReturned() {
	t := &m.test
	if m.handovers > 0 || t.state != testCounting || !t.missed && m.clock().Before(t.due) {
		return
	}
	m.testResult("test not sent: the terminal was in use by an editor or a sign-in",
		"test not sent: terminal in use", stWarn)
}

// testResult puts the words of what happened in the bar.
func (m *Shell) testResult(long, short string, st style) {
	m.test = notifyTest{state: testDone, n: m.test.n, text: sanitize.Line(long), short: sanitize.Line(short), st: st}
}

// sendTest sends what notify has on now, one banner and one ring, and says
// what went (B5, B7). It neither asks the limits of the banner and the bell
// nor counts in them.
func (m *Shell) sendTest() {
	o, p, bell := m.opts.Banner, m.bannerInUse(), m.opts.Bell
	desktop := o.Desktop || o.Forced != notify.NoProtocol
	if p != notify.NoProtocol {
		m.writeBanner(p, "apron-tui", "This is a test")
	}
	if bell {
		m.ring = true
	}
	seq := p.String()
	if o.Tmux {
		seq += ", through tmux"
	}
	switch {
	case p != notify.NoProtocol && bell:
		m.testResult("test sent: banner ("+seq+") and bell", "test sent: banner and bell", stPlain)
	case p != notify.NoProtocol:
		m.testResult("test sent: banner ("+seq+")", "test sent: banner", stPlain)
	case bell && desktop:
		m.testResult("test sent: bell; no banner: this terminal is not known", "test sent: bell, no banner", stPlain)
	case bell:
		m.testResult("test sent: bell", "test sent: bell", stPlain)
	case desktop:
		m.testResult(`test not sent: this terminal is not known; "osc777" or "osc9" in notify forces one`,
			"test not sent: terminal not known", stWarn)
	default:
		m.testResult("test not sent: notify in config.toml has neither desktop nor bell",
			"test not sent: no desktop or bell", stWarn)
	}
}

// testLine is what the bar shows of the test, long and short, and its style.
func (m *Shell) testLine() (text, short sanitize.Safe, st style) {
	t := &m.test
	if t.state == testDone {
		return t.text, t.short, t.st
	}
	secs := max(int((t.due.Sub(m.clock())+time.Second-1)/time.Second), 1)
	in := "test in " + strconv.Itoa(secs) + " s"
	return sanitize.Line(in + ": switch to another app"), sanitize.Line(in), stPlain
}

// resultShown reports that the bar shows the test's result (B6): not under a
// notice, a question or a refusal's title, nor on a screen too small to draw.
func (m *Shell) resultShown() bool {
	return m.test.state == testDone && m.width >= minWidth && m.height >= minHeight &&
		!m.asking() && !m.boxInBar() && m.notice == nil
}
