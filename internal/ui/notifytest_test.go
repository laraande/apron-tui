package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/sanitize"
)

// /notify test (slice M4.5b, docs/briefs/M4.5b.md).

// testShellOf is bannerShell with an empty draft: #general in view on two
// servers, the clock *now.
func testShellOf(t *testing.T, o Options, now *time.Time) *Shell {
	t.Helper()
	m := bannerShell(t, o, now)
	m.draft = nil
	return m
}

// rexBell is rex with "bell" in notify.
func rexBell() Options {
	o := rex()
	o.Bell = true
	return o
}

// runTest types line and presses Enter, with the completion list closed.
func runTest(m *Shell, line string) {
	m.draft, m.back = []rune(line), 0
	m.comp.closed = true
	keys(m, "enter")
}

// comeDue moves the clock to the countdown's end and ticks: what was
// written to the terminal.
func comeDue(m *Shell, now *time.Time) string {
	*now = m.test.due
	return rawOf(feed(m, notifyTickMsg{m.test.n}))
}

// resultBar is the status bar without its badge and outer spaces.
func resultBar(m *Shell) string {
	s := strings.TrimSpace(statusBar(m))
	_, rest, _ := strings.Cut(s, " ")
	return strings.TrimSpace(rest)
}

func aClick() tea.Msg   { return tea.MouseClickMsg{X: 40, Y: 3, Button: tea.MouseLeft} }
func aWheel() tea.Msg   { return tea.MouseWheelMsg{X: 40, Y: 3, Button: tea.MouseWheelUp} }
func aRelease() tea.Msg { return tea.MouseReleaseMsg{X: 40, Y: 3, Button: tea.MouseLeft} }
func aMotion() tea.Msg  { return tea.MouseMotionMsg{X: 41, Y: 3} }

const (
	sentBoth = "test sent: banner (OSC 777) and bell"
	osc777   = "\x1b]777;notify;apron-tui;This is a test\a"
)

// C1, C11 (B1, B7): with nothing that can be sent the bar says so at once,
// long or short, and nothing is sent later.
func TestNotifyTestNothingToSend(t *testing.T) {
	var now time.Time
	for _, tc := range []struct {
		name        string
		o           Options
		wait        bool // the terminal is being asked
		long, short string
	}{
		{"nothing on", Options{Banner: BannerOptions{Env: notify.OSC777}}, false, nothingOnText, nothingOnShort},
		{"terminal not known", Options{Banner: BannerOptions{Desktop: true}}, false, unknownText, unknownShort},
	} {
		m := testShellOf(t, tc.o, &now)
		runTest(m, "/notify test")
		if noteText(m) != tc.long || m.notice.st != stWarn || m.notice.short.String() != tc.short || m.test.state != testNone {
			t.Errorf("%s: %q %q, state %v", tc.name, noteText(m), m.notice.short, m.test.state)
		}
		feed(m, tea.WindowSizeMsg{Width: 70, Height: 24})
		if got := resultBar(m); !strings.Contains(got, tc.short) || strings.Contains(got, "switch") {
			t.Errorf("%s at 70 columns: %q", tc.name, got)
		}
		now = now.Add(testWait)
		if got := rawOf(feed(m, notifyTickMsg{m.test.n})); got != "" || m.banners.sent != 0 {
			t.Errorf("%s: sent %q", tc.name, got)
		}
	}
	// Being asked, or with the bell on, it counts down.
	m := testShellOf(t, Options{Banner: BannerOptions{Desktop: true}}, &now)
	m.banners.waiting = true
	runTest(m, "/notify test")
	if m.test.state != testCounting || noteText(m) != "" {
		t.Errorf("asking: %q, state %v", noteText(m), m.test.state)
	}
	m = testShellOf(t, Options{Bell: true, Banner: BannerOptions{Desktop: true}}, &now)
	runTest(m, "/notify test")
	if m.test.state != testCounting || noteText(m) != "" {
		t.Errorf("bell on: %q, state %v", noteText(m), m.test.state)
	}

	// A B1 answer ends a countdown, and a result.
	for _, done := range []bool{false, true} {
		m := testShellOf(t, rex(), &now)
		runTest(m, "/notify test")
		n := m.test.n
		if done {
			comeDue(m, &now)
		}
		m.opts.Banner = BannerOptions{}
		runTest(m, "/notify test")
		if noteText(m) != nothingOnText || m.test.state != testNone {
			t.Errorf("done %v: %q, state %v", done, noteText(m), m.test.state)
		}
		now = now.Add(testWait)
		if got := rawOf(feed(m, notifyTickMsg{n})); got != "" || m.test.state != testNone {
			t.Errorf("done %v: the old tick sent %q", done, got)
		}
	}
}

// C2 (B2; N116): /notify is apron-tui's own in every state, never sent;
// alone or with other words it says /notify test and keeps the draft.
func TestN116_NotifyIsLocal(t *testing.T) {
	outbox := func(o Options) (*Shell, *outbox) { return outShell(o, 100, 30) }
	states := map[string]func() (*Shell, func() int){
		"joined": func() (*Shell, func() int) {
			m, s := outbox(rex())
			return m, func() int { return len(s.cmds) + len(s.posts) }
		},
		"signed out": func() (*Shell, func() int) {
			m, s := outbox(rex())
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			return m, func() int { return len(s.cmds) + len(s.posts) }
		},
		"open to read": func() (*Shell, func() int) {
			m, s, _ := readingShell(t, rex(), 100, 30)
			return m, func() int { return len(s.cmds) + len(s.posts) }
		},
		"no room": func() (*Shell, func() int) {
			m := NewShell(oneServer(), rex())
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
			return m, func() int { return 0 }
		},
	}
	for name, build := range states {
		m, sent := build()
		before := sent()
		runTest(m, "/notify test")
		// The history is kept by user_id: saved where one is known (B12
		// of slice M2.3e).
		_, kept := m.histKeyOf(m.cur)
		if sent() != before || len(m.draft) != 0 || m.test.state != testCounting || kept != slices.Contains(m.historyHere(), "/notify test") {
			t.Errorf("%s: sent %d, draft %q, state %v, history %q", name, sent()-before, string(m.draft), m.test.state, m.historyHere())
		}
		for _, line := range []string{"/notify", "/notify on", "/notify test now", "/notify Test", "/notify\n"} {
			m, sent := build()
			before := sent()
			runTest(m, line)
			if noteText(m) != "/notify test" || m.notice.st != stWarn || string(m.draft) != line || sent() != before ||
				len(m.historyHere()) != 0 || m.test.state != testNone {
				t.Errorf("%s, %q: %q, draft %q", name, line, noteText(m), string(m.draft))
			}
		}
		m, sent = build()
		before = sent()
		runTest(m, "/notify\ntest")
		if noteText(m) != "/notify takes one line" || string(m.draft) != "/notify\ntest" || sent() != before {
			t.Errorf("%s, a line break: %q, draft %q", name, noteText(m), string(m.draft))
		}
	}
	m, s := outbox(rex())
	runTest(m, "//notify test")
	if got := s.texts(); len(got) != 1 || got[0] != "/notify test" || m.test.state != testNone {
		t.Errorf("//notify: posts %q, state %v", got, m.test.state)
	}
}

// C3 (B3): Enter on the list's row runs the test, also after /notify alone
// and a start of the word; a server's /notify is not listed.
func TestNotifyTestFromTheList(t *testing.T) {
	for _, start := range []string{"/", "/notify", "/notify t"} {
		m, s, _ := cmdShell(rex(), 100, 30)
		keys(m, "/")
		answer(m, 0, 1, sc("notify", "", "the server's"))
		keys(m, typed(strings.TrimPrefix(start, "/"))...)
		for {
			_, chosen := compNames(m)
			if chosen == "/notify test" {
				break
			}
			cpress(m, "down")
		}
		names, _ := compNames(m)
		if i := slices.Index(names, "/notify"); i >= 0 {
			t.Errorf("%q: the server's /notify is listed: %q", start, names)
		}
		cpress(m, "enter")
		if m.test.state != testCounting || len(s.cmds) != 0 || len(m.draft) != 0 {
			t.Errorf("%q: state %v, sent %q, draft %q", start, m.test.state, s.cmdTexts(), string(m.draft))
		}
	}
}

// C4 (B4): the countdown, and what does not stop it.
func TestNotifyTestCountdown(t *testing.T) {
	var now time.Time
	m := testShellOf(t, rexBell(), &now)
	runTest(m, "/notify test")
	for s := 5; s >= 1; s-- {
		want := "test in " + string(rune('0'+s)) + " s: switch to another app"
		if got := resultBar(m); !strings.Contains(got, want) {
			t.Errorf("%d s left: %q", s, got)
		}
		now = now.Add(time.Second)
		if s > 1 {
			if feed(m, notifyTickMsg{m.test.n}); m.banners.sent != 0 || m.test.state != testCounting {
				t.Fatalf("sent early, %d s left", s-1)
			}
		}
	}

	m = testShellOf(t, rexBell(), &now)
	feed(m, tea.WindowSizeMsg{Width: 38, Height: 24})
	runTest(m, "/notify test")
	if got := resultBar(m); !strings.Contains(got, "test in 5 s") || strings.Contains(got, "switch") {
		t.Errorf("narrow: %q", got)
	}
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	due := m.test.due
	keys(m, "a", "esc", "i")
	feed(m, tea.PasteMsg{Content: "pasted"}, aClick(), aWheel(), tea.BlurMsg{}, tea.FocusMsg{})
	if m.test.state != testCounting || !m.test.due.Equal(due) {
		t.Fatalf("an input stopped it: %v", m.test.state)
	}
	keys(m, "i") // the click selected a message
	// A notice covers it, and it shows again after.
	m.say("a notice", stFaint)
	if got := resultBar(m); !strings.Contains(got, "a notice") || strings.Contains(got, "test in") {
		t.Errorf("under a notice: %q", got)
	}
	feed(m, noticeTick{m.notice.at})
	if got := resultBar(m); !strings.Contains(got, "test in") {
		t.Errorf("after the notice: %q", got)
	}
	// A server's notice without a room waits.
	m.servers[0].latest = &barNote{text: sanitize.Line("maintenance at noon"), at: now}
	if got := resultBar(m); strings.Contains(got, "maintenance") || !strings.Contains(got, "test in") {
		t.Errorf("a server's notice: %q", got)
	}
	// A question keeps its keys in view.
	m.draft = nil
	feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
	if got := resultBar(m); m.confirm == nil || !strings.Contains(got, "y yes") || strings.Contains(got, "test in") {
		t.Errorf("a question: %q", got)
	}
	keys(m, "n")
	if got := resultBar(m); !strings.Contains(got, "test in") {
		t.Errorf("after the question: %q", got)
	}
	comeDue(m, &now)
	if got := resultBar(m); strings.Contains(got, "maintenance") {
		t.Errorf("under the result: %q", got)
	}
	keys(m, "x")
	if got := resultBar(m); !strings.Contains(got, "maintenance") {
		t.Errorf("after the result, within its minute: %q", got)
	}

	// A second test: one banner, 5 s after the second; the first's tick
	// does nothing.
	m = testShellOf(t, rexBell(), &now)
	runTest(m, "/notify test")
	first := m.test.n
	now = now.Add(3 * time.Second)
	runTest(m, "/notify test")
	if got := resultBar(m); !strings.Contains(got, "test in 5 s") {
		t.Errorf("started again: %q", got)
	}
	now = now.Add(2 * time.Second)
	if got := rawOf(feed(m, notifyTickMsg{first})); got != "" || m.banners.sent != 0 {
		t.Errorf("the first test's tick: %q", got)
	}
	if got := comeDue(m, &now); strings.Count(got, osc777) != 1 || m.banners.sent != 1 {
		t.Errorf("the second: %q", got)
	}
	// The tick of a test that ended does nothing.
	n := m.test.n
	keys(m, "x")
	if got := rawOf(feed(m, notifyTickMsg{n})); got != "" || m.test.state != testNone {
		t.Errorf("after its end: %q", got)
	}
}

// C5 (B5; [UX-22]): due, one banner and the bell, whatever is paused,
// muted, attended or on screen.
func TestNotifyTestSendsRegardless(t *testing.T) {
	var now time.Time
	all := rexBell()
	all.Banner.Forced = notify.OSC777 // as "osc777" and "osc9" with "desktop"
	for name, set := range map[string]func(*Shell){
		"in front":   func(*Shell) {},
		"away":       func(m *Shell) { feed(m, tea.BlurMsg{}) },
		"idle":       func(*Shell) { now = now.Add(time.Hour) },
		"paused":     func(m *Shell) { m.servers[0].quiet.Paused = true },
		"dnd":        func(m *Shell) { m.servers[0].status, m.servers[0].statusKnown = "dnd", true },
		"muted room": func(m *Shell) { feed(m, serverMsg{0, client.Notify{RoomID: "g", Muted: true}}) },
		"help":       func(m *Shell) { keys(m, "f1") },
		"question": func(m *Shell) {
			feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
		},
		"too small": func(m *Shell) { feed(m, tea.WindowSizeMsg{Width: 10, Height: 2}) },
	} {
		m := testShellOf(t, all, &now)
		runTest(m, "/notify test")
		set(m)
		out := comeDue(m, &now)
		if strings.Count(out, "\x1b]777;") != 1 || strings.Contains(out, "\x1b]9;") || strings.Count(out, osc777) != 1 {
			t.Errorf("%s: banner %q", name, out)
		}
		if got := strings.Count(strings.ReplaceAll(out, osc777, ""), notify.Bell); got != 1 {
			t.Errorf("%s: %d rings in %q", name, got, out)
		}
	}
}

// C6 (B5): the test neither asks the limits nor counts in them.
func TestNotifyTestOutsideTheLimits(t *testing.T) {
	var now time.Time
	m := testShellOf(t, rexBell(), &now)
	feed(m, tea.BlurMsg{})
	// The five of the flood limit (M4.5c, B2), and a ring.
	for range 5 {
		if banners(m, mention("o")) != 1 {
			t.Fatal("no banner to start with")
		}
	}
	if m.rang != 1 || banners(m, mention("o")) != 0 {
		t.Fatal("not at the limits to start with")
	}
	feed(m, tea.FocusMsg{})
	runTest(m, "/notify test")
	m.test.due = now // due at once: within the limits' windows
	if out := comeDue(m, &now); !strings.Contains(out, osc777) || !strings.HasSuffix(strings.ReplaceAll(out, osc777, ""), notify.Bell) {
		t.Errorf("right after five banners and a ring: %q", out)
	}
	// The other way round.
	now = now.Add(time.Minute)
	m = testShellOf(t, rexBell(), &now)
	runTest(m, "/notify test")
	comeDue(m, &now)
	feed(m, tea.BlurMsg{})
	rang, n := m.rang, 0
	for range 5 {
		n += banners(m, mention("o"))
	}
	if n != 5 || m.rang != rang+1 {
		t.Errorf("held back by the test: %d banners, rang %d", n, m.rang-rang)
	}
}

// C7 (B5): what is on when it is due counts.
func TestNotifyTestWhatIsOnWhenDue(t *testing.T) {
	var now time.Time
	for _, tc := range []struct {
		name  string
		from  Options
		at    func(*Shell)
		want  string // the result
		wants int    // banners
	}{
		{"desktop taken out", rexBell(), func(m *Shell) { m.opts.Banner.Desktop = false }, "test sent: bell", 0},
		{"desktop put in", Options{Bell: true, Banner: BannerOptions{Env: notify.OSC777}},
			func(m *Shell) { m.opts.Banner.Desktop = true }, sentBoth, 1},
		{"all taken out", rexBell(), func(m *Shell) { m.opts.Bell, m.opts.Banner.Desktop = false, false },
			"test not sent: notify in config.toml has neither desktop nor bell", 0},
		{"name answered", Options{Banner: BannerOptions{Desktop: true}},
			func(m *Shell) { feed(m, tea.TerminalVersionMsg{Name: "rex 1.0.1"}) }, "test sent: banner (OSC 777)", 1},
		{"still asked", Options{Banner: BannerOptions{Desktop: true}}, func(*Shell) {},
			`test not sent: this terminal is not known; "osc777" or "osc9" in notify forces one`, 0},
	} {
		m := testShellOf(t, tc.from, &now)
		m.banners.waiting = tc.from.Banner.Env == notify.NoProtocol
		runTest(m, "/notify test")
		tc.at(m)
		comeDue(m, &now)
		if got := m.test.text.String(); got != tc.want || m.banners.sent != tc.wants {
			t.Errorf("%s: %q, %d banners", tc.name, got, m.banners.sent)
		}
	}
}

// doneShell is testShellOf with a test's result in the bar.
func doneShell(t *testing.T, now *time.Time) *Shell {
	t.Helper()
	m := testShellOf(t, rexBell(), now)
	runTest(m, "/notify test")
	comeDue(m, now)
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Fatalf("result %q", got)
	}
	return m
}

// C8 (B6): the result stays until the first key, paste, click or wheel that
// sees it.
func TestNotifyTestResultStays(t *testing.T) {
	var now time.Time
	m := doneShell(t, &now)
	now = now.Add(time.Hour)
	feed(m, tea.BlurMsg{}, tea.FocusMsg{}, aMotion(), aRelease(), notifyTickMsg{m.test.n})
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Errorf("after an hour, focus and a mouse move: %q", got)
	}
	for name, msg := range map[string]tea.Msg{
		"key": key("a"), "esc": key("esc"), "paste": tea.PasteMsg{Content: "p"}, "click": aClick(), "wheel": aWheel(),
	} {
		m := doneShell(t, &now)
		now = now.Add(time.Hour)
		feed(m, msg)
		if m.test.state != testNone || strings.Contains(resultBar(m), "test sent") {
			t.Errorf("%s: the result stays: %q", name, resultBar(m))
		}
	}

	// A click or the wheel that brings focus back, or within 1 s after it,
	// by each way back. While an editor or a sign-in has the terminal no
	// FocusOut is reported, nor, maybe, one before the FocusIn after it.
	for name, back := range map[string]func(*Shell){
		"the terminal": func(m *Shell) { feed(m, tea.FocusMsg{}) },
		"the click":    func(m *Shell) { feed(m, aClick()) },
		"the wheel":    func(m *Shell) { feed(m, aWheel()) },
		"an editor":    func(m *Shell) { m.handOver(); feed(m, prefsEditedMsg{start: now}) },
		"a sign-in":    func(m *Shell) { m.handOver(); feed(m, signInDone{i: 0, out: SignInOutcome{Cancelled: true}}) },
	} {
		for _, lost := range []bool{true, false} {
			if !lost && (name == "the click" || name == "the wheel") {
				continue // these bring nothing back, and count: above
			}
			m := doneShell(t, &now)
			if lost {
				feed(m, tea.BlurMsg{})
			}
			back(m)
			m.notice = nil // a sign-in says how it ended
			now = now.Add(999 * time.Millisecond)
			feed(m, aClick(), aWheel(), aWheel(), aWheel())
			if m.test.state != testDone {
				t.Errorf("%s, a FocusOut before %v: taken", name, lost)
			}
			now = now.Add(time.Millisecond)
			feed(m, aWheel())
			if m.test.state != testNone {
				t.Errorf("%s, a FocusOut before %v: not taken after 1 s", name, lost)
			}
		}
	}

	// Under a notice, a question and on a screen too small nothing takes
	// it, whatever is pressed, and it shows after.
	every := func(m *Shell) {
		feed(m, tea.PasteMsg{Content: "p"}, aClick(), aWheel())
	}
	m = doneShell(t, &now)
	m.say("a notice", stFaint)
	every(m)
	keys(m, "a") // ends the notice, and leaves the result
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Errorf("after a notice's key: %q", got)
	}
	m.say("a notice", stFaint)
	m.Update(tea.KeyPressMsg{Code: 'q', Mod: tea.ModAlt}) // Esc, then the key
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Errorf("after Alt+q over a notice: %q", got)
	}

	m = doneShell(t, &now)
	m.draft = nil
	m.confirm = &confirmState{question: "sure?"}
	m.push(modeConfirm)
	every(m)
	keys(m, "z")
	if m.test.state != testDone {
		t.Errorf("a question: taken")
	}
	m.pop()
	m.confirm = nil
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Errorf("after the question: %q", got)
	}

	m = doneShell(t, &now)
	feed(m, tea.WindowSizeMsg{Width: 20, Height: 3})
	every(m)
	keys(m, "a")
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	if got := resultBar(m); !strings.Contains(got, sentBoth) {
		t.Errorf("after a screen too small: %q", got)
	}

	// Enter and Esc that close a refusal's box leave it; another key takes it
	// where the box is in the pane, but not where the refusal is in the bar,
	// over the result.
	for _, h := range []int{24, 7} {
		for _, k := range []string{"enter", "esc", "a"} {
			m = doneShell(t, &now)
			feed(m, tea.WindowSizeMsg{Width: 100, Height: h}, joinEnd(7, "lab", nope))
			if !m.boxShows() || m.boxInBar() != (h == 7) {
				t.Fatalf("height %d: shows %v, in the bar %v", h, m.boxShows(), m.boxInBar())
			}
			now = now.Add(settleTime)
			keys(m, k)
			if closed := len(m.refusals.list) == 0; closed != (k != "a") {
				t.Errorf("height %d, %s: closed %v", h, k, closed)
			}
			if stays := m.test.state == testDone; stays != (k != "a" || h == 7) {
				t.Errorf("height %d, %s on a refusal: stays %v", h, k, stays)
			}
			if got := resultBar(m); k != "a" && !strings.Contains(got, sentBoth) {
				t.Errorf("height %d, after %s: %q", h, k, got)
			}
		}
	}

	// So does a tap on the box, which closes it; a press beside it, and a
	// turn of the wheel over it, take the result and leave the box.
	for _, tc := range []struct {
		name          string
		dx            int
		wheel         bool
		closed, stays bool
	}{
		{"a tap on the box", 3, false, true, true},
		{"a tap beside it", -1, false, false, false},
		{"the wheel over it", 3, true, false, false},
	} {
		m = doneShell(t, &now)
		feed(m, joinEnd(7, "lab", nope))
		now = now.Add(settleTime)
		_, n := m.paneRoom()
		b := m.boxAt(m.boxHeight(n) - 2)
		x, y := b.x+tc.dx, b.y+1
		if tc.wheel {
			feed(m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		} else {
			feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
		}
		if closed := len(m.refusals.list) == 0; closed != tc.closed {
			t.Errorf("%s: closed %v", tc.name, closed)
		}
		if stays := strings.Contains(resultBar(m), sentBoth); stays != tc.stays || stays != (m.test.state == testDone) {
			t.Errorf("%s: stays %v: %q", tc.name, stays, resultBar(m))
		}
	}

	// A dropped key leaves it: the \n of a \r\n.
	m = doneShell(t, &now)
	m.afterCR, m.justCR, m.lastEnter = false, true, now
	keys(m, "ctrl+j")
	if m.test.state != testDone {
		t.Errorf("a dropped key took it")
	}
}

// C9 (B7): each row, long and short, by sequence and through tmux.
func TestNotifyTestWords(t *testing.T) {
	var now time.Time
	for _, tc := range []struct {
		name        string
		o           Options
		atDue       func(*Shell)
		long, short string
		st          style
	}{
		{"banner 777", rex(), nil, "test sent: banner (OSC 777)", "test sent: banner", stPlain},
		{"banner 9", Options{Banner: BannerOptions{Forced: notify.OSC9}}, nil, "test sent: banner (OSC 9)", "test sent: banner", stPlain},
		{"banner 99", Options{Banner: BannerOptions{Desktop: true, Env: notify.OSC99}}, nil, "test sent: banner (OSC 99)", "test sent: banner", stPlain},
		{"banner and bell", rexBell(), nil, sentBoth, "test sent: banner and bell", stPlain},
		{"through tmux", Options{Banner: BannerOptions{Desktop: true, Env: notify.OSC777, Tmux: true}}, nil,
			"test sent: banner (OSC 777, through tmux)", "test sent: banner", stPlain},
		{"bell", Options{Bell: true}, nil, "test sent: bell", "test sent: bell", stPlain},
		{"bell, not known", Options{Bell: true, Banner: BannerOptions{Desktop: true}}, nil,
			"test sent: bell; no banner: this terminal is not known", "test sent: bell, no banner", stPlain},
		{"not known", Options{Bell: true, Banner: BannerOptions{Desktop: true}}, func(m *Shell) { m.opts.Bell = false },
			`test not sent: this terminal is not known; "osc777" or "osc9" in notify forces one`, "test not sent: terminal not known", stWarn},
		{"words gone", rex(), func(m *Shell) { m.opts.Banner = BannerOptions{} },
			"test not sent: notify in config.toml has neither desktop nor bell", "test not sent: no desktop or bell", stWarn},
		{"terminal in use", rex(), func(m *Shell) { m.handOver() },
			"test not sent: the terminal was in use by an editor or a sign-in", "test not sent: terminal in use", stWarn},
	} {
		m := testShellOf(t, tc.o, &now)
		runTest(m, "/notify test")
		if tc.atDue != nil {
			tc.atDue(m)
		}
		comeDue(m, &now)
		if m.handovers > 0 {
			m.resumed()
		}
		text, short, st := m.testLine()
		if m.test.state != testDone || text.String() != tc.long || short.String() != tc.short || st != tc.st {
			t.Errorf("%s: %q %q %v", tc.name, text, short, st)
		}
		feed(m, tea.WindowSizeMsg{Width: 200, Height: 24})
		if got := resultBar(m); !strings.Contains(got, tc.long) {
			t.Errorf("%s, wide: %q", tc.name, got)
		}
	}
}

// C9: the countdown and the results as drawn.
func TestNotifyTestGolden(t *testing.T) {
	var now time.Time
	var b strings.Builder
	for _, w := range []int{100, 44} {
		m := testShellOf(t, rexBell(), &now)
		feed(m, tea.WindowSizeMsg{Width: w, Height: 12})
		runTest(m, "/notify test")
		b.WriteString(screen(m))
		comeDue(m, &now)
		b.WriteString(screen(m))
		m = testShellOf(t, Options{Banner: BannerOptions{Desktop: true, Env: notify.OSC777}}, &now)
		feed(m, tea.WindowSizeMsg{Width: w, Height: 12})
		runTest(m, "/notify test")
		m.opts.Banner.Env = notify.NoProtocol
		comeDue(m, &now)
		b.WriteString(screen(m))
	}
	golden.RequireEqual(t, []byte(b.String()))
}

// C10 (B8): a test due while an editor has the terminal is not sent, said
// once after the return.
func TestNotifyTestWithTheTerminalTaken(t *testing.T) {
	var now time.Time
	const inUse = "test not sent: the terminal was in use by an editor or a sign-in"
	back := func(m *Shell) { feed(m, prefsEditedMsg{start: now}) }
	for _, tickFirst := range []bool{true, false} {
		m := testShellOf(t, rexBell(), &now)
		runTest(m, "/notify test")
		n := m.test.n
		m.handOver()
		now = now.Add(time.Minute)
		var out string
		if tickFirst {
			out += rawOf(feed(m, notifyTickMsg{n}))
			keys(m, "a") // before the return: takes nothing
			back(m)
		} else {
			back(m)
			out += rawOf(feed(m, notifyTickMsg{n}))
		}
		if out != "" || m.banners.sent != 0 || m.rang != 0 || m.test.text.String() != inUse {
			t.Errorf("tick first %v: wrote %q, %q", tickFirst, out, m.test.text)
		}
		if got := rawOf(feed(m, notifyTickMsg{n})); got != "" || m.test.state != testDone {
			t.Errorf("tick first %v: a second tick: %q, %v", tickFirst, got, m.test.state)
		}
		keys(m, "esc")
		if m.test.state != testNone {
			t.Errorf("tick first %v: the next key leaves it", tickFirst)
		}
	}
	// Not yet due at the return: it is sent in time.
	m := testShellOf(t, rexBell(), &now)
	runTest(m, "/notify test")
	m.handOver()
	now = now.Add(2 * time.Second)
	back(m)
	if m.test.state != testCounting {
		t.Fatalf("state %v", m.test.state)
	}
	if out := comeDue(m, &now); !strings.Contains(out, osc777) {
		t.Errorf("not sent: %q", out)
	}
	// Two editors: said once, after the second.
	m = testShellOf(t, rexBell(), &now)
	runTest(m, "/notify test")
	m.handOver()
	m.handOver()
	now = now.Add(time.Minute)
	back(m)
	if got := rawOf(feed(m, notifyTickMsg{m.test.n})); got != "" {
		t.Errorf("sent under the second editor: %q", got)
	}
	back(m)
	if m.test.text.String() != inUse || m.banners.sent != 0 {
		t.Errorf("%q", m.test.text)
	}
	// A /notify test handled just before the return counts down.
	m = testShellOf(t, rexBell(), &now)
	m.handOver()
	runTest(m, "/notify test")
	back(m)
	if m.test.state != testCounting {
		t.Errorf("state %v", m.test.state)
	}
}

// C11 (B5): quitting in the wait, by Ctrl+C or /quit, ends apron-tui at
// once: it sends nothing and asks nothing.
func TestNotifyTestQuit(t *testing.T) {
	for _, line := range []string{"", "/quit"} { // Ctrl+C, and the command
		var now time.Time
		m := testShellOf(t, rexBell(), &now)
		runTest(m, "/notify test")
		var cmd tea.Cmd
		if line == "" {
			cmd = keys(m, "ctrl+c")
		} else {
			m.draft, m.back, m.comp.closed = []rune(line), 0, true
			cmd = keys(m, "enter")
		}
		if !m.quitting || m.confirm != nil || !quits(cmd) {
			t.Errorf("%q: quitting %v, a question %v", line, m.quitting, m.confirm != nil)
		}
		if out := rawOf(cmd); out != "" || m.banners.sent != 0 || m.rang != 0 {
			t.Errorf("%q: sent %q", line, out)
		}
	}
}

// B2: /notify test sends no line, so a room that still waits for its unread
// messages is placed at them when they come, as after /prefs; the line is
// saved and the draft cleared all the same.
func TestNotifyTestKeepsTheLatePlacement(t *testing.T) {
	var now time.Time
	m, recs := staleOps(t, &now)
	m.opts.Bell, m.servers[0].youID = true, "ada"
	keys(m, "ctrl+n")
	feed(m, opsView(recs[:3])) // the store's view at the switch
	if !m.pv.late {
		t.Fatal("the first view ended the wait")
	}
	runTest(m, "/notify test")
	if m.test.state != testCounting || len(m.draft) != 0 || !slices.Contains(m.historyHere(), "/notify test") {
		t.Errorf("state %v, draft %q, history %q", m.test.state, string(m.draft), m.historyHere())
	}
	feed(m, opsView(recs))
	if m.pv.moved || !m.pv.held || !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("moved %v, held %v; want the divider in view:\n%s", m.pv.moved, m.pv.held, plainScreen(m))
	}
}

// C12 (B9; [UX-22]): in tmux every banner is wrapped, and the bell
// is not.
func TestBannerThroughTmux(t *testing.T) {
	var now time.Time
	for _, tmux := range []bool{false, true} {
		o := rexBell()
		o.Banner.Tmux = tmux
		m := testShellOf(t, o, &now)
		feed(m, tea.BlurMsg{})
		msg := rawOf(feed(m, mention("o")))
		feed(m, tea.FocusMsg{})
		now = now.Add(time.Minute)
		runTest(m, "/notify test")
		test := comeDue(m, &now)
		for name, out := range map[string]string{"a message": msg, "the test": test} {
			wrapped := strings.Count(out, "\x1bPtmux;\x1b\x1b]777;")
			if (wrapped == 1) != tmux || strings.Count(out, "\x1b\\") != b2i(tmux) {
				t.Errorf("tmux %v, %s: %q", tmux, name, out)
			}
			// The bell stands outside the wrapper.
			rest := out
			if i := strings.Index(out, "\x1b\\"); i >= 0 {
				rest = out[:strings.Index(out, "\x1bP")] + out[i+2:]
			} else if i := strings.Index(out, "\x1b]777;"); i >= 0 {
				rest = out[:i] + out[i+strings.Index(out[i:], "\a")+1:]
			}
			if rest != notify.Bell {
				t.Errorf("tmux %v, %s: beside the banner %q", tmux, name, rest)
			}
		}
	}
}

// C13 (B10): the Preferences' banner row in tmux.
func TestBannerRowInTmux(t *testing.T) {
	var b strings.Builder
	for _, o := range []BannerOptions{
		{Desktop: true, Env: notify.OSC777},
		{Desktop: true, Forced: notify.OSC9},
		{Env: notify.OSC777},
		{Desktop: true},
	} {
		for _, tmux := range []bool{false, true} {
			o.Tmux = tmux
			m := NewShell(oneServer(), Options{Banner: o})
			v, does := m.bannerRow()
			b.WriteString(linePlain(v) + " | " + does + "\n")
		}
	}
	golden.RequireEqual(t, []byte(b.String()))
}
