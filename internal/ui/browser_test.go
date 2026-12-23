package ui

import (
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// $BROWSER in the links view (slice M3.10c, docs/briefs/M3.10c.md).

// envRuns is a $BROWSER that notes what it got; each run ends when the test
// sends its status.
type envRuns struct {
	got   []string
	ended []chan int
	err   error
}

func (e *envRuns) option() *EnvBrowser {
	return &EnvBrowser{Start: func(u string) (<-chan int, error) {
		e.got = append(e.got, u)
		if e.err != nil {
			return nil, e.err
		}
		c := make(chan int, 1)
		e.ended = append(e.ended, c)
		return c, nil
	}}
}

// watchOf is the command in cmd that watches a run; nil for none.
func watchOf(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	name := runtime.FuncForPC(reflect.ValueOf(cmd).Pointer()).Name()
	if strings.Contains(name, "ui.watchRun.") {
		return cmd
	}
	if strings.Contains(name, "bubbletea/v2.Tick") {
		return nil
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			if w := watchOf(c); w != nil {
				return w
			}
		}
	}
	return nil
}

// end ends run n with status code, and gives the shell what its watch says.
func (e *envRuns) end(t *testing.T, m *Shell, n int, watch tea.Cmd, code int) {
	t.Helper()
	if watch == nil {
		t.Fatal("no watch")
	}
	e.ended[n] <- code
	if msg := watch(); msg != nil {
		m.Update(msg)
	}
}

const (
	page    = "https://a.example/?q=$(id)&x=';"
	started = "copied, and started $BROWSER"
)

func envOn(t *testing.T, e *envRuns, w int, dests ...string) *Shell {
	t.Helper()
	return apronOn(t, Options{EnvBrowser: e.option()}, w, 30, dests...)
}

// C1, C9, B1: the address is passed once, as copied; the local browser is
// not started, though there is one; the words and the hint.
func TestEnvBrowserEnter(t *testing.T) {
	e, local := &envRuns{}, &browser{}
	m := linksOn(t, Options{EnvBrowser: e.option(), Browser: local.option()}, 100, 30, mdRec("see "+page))
	if bar := barText(m, 100); !strings.Contains(bar, "Enter open · y copy · q close") {
		t.Errorf("hint %q", bar)
	}
	text := m.links.list[0].address.String()
	cmd := keys(m, "enter")
	copies(t, cmd, text)
	if !slices.Equal(e.got, []string{text}) || len(local.got) != 0 {
		t.Errorf("got %q, local %q", e.got, local.got)
	}
	if noteText(m) != started || m.notice.st != stPlain || watchOf(cmd) == nil || m.top() != modeView {
		t.Errorf("note %q", noteText(m))
	}
	// Failing, it starts no local browser either (C3).
	e.end(t, m, 0, watchOf(cmd), 1)
	if len(local.got) != 0 {
		t.Errorf("local %q", local.got)
	}

	// Headless: the same hint and words (B10).
	e = &envRuns{}
	m = linksOn(t, Options{EnvBrowser: e.option()}, 100, 30, mdRec("https://a.example/"))
	copies(t, keys(m, "enter"), "https://a.example/")
	if len(e.got) != 1 || noteText(m) != started {
		t.Errorf("headless: %q, %q", e.got, noteText(m))
	}
}

// C5, C6, B5, B10: a value that is not supported, and one that can't be
// started.
func TestEnvBrowserNotStarted(t *testing.T) {
	m := linksOn(t, Options{EnvBrowser: &EnvBrowser{Unsupported: true}, Browser: (&browser{}).option()}, 100, 30,
		mdRec("https://a.example/ https://chat.example@evil.example/"))
	if bar := barText(m, 100); !strings.Contains(bar, "Enter copy · q close") || strings.Contains(bar, "Enter open") {
		t.Errorf("hint %q", bar)
	}
	cmd := keys(m, "enter")
	copies(t, cmd, "https://a.example/")
	if noteText(m) != "copied; $BROWSER can't hold quotes or %s" || m.notice.st != stWarn || watchOf(cmd) != nil {
		t.Errorf("note %q", noteText(m))
	}
	keys(m, "j")
	keys(m, "enter")
	if noteText(m) != "copied — if nothing was copied, select it here" {
		t.Errorf("suspicious: %q", noteText(m))
	}

	e := &envRuns{err: errors.New("no such file")}
	m = envOn(t, e, 100, "https://a.example/")
	cmd = keys(m, "enter")
	copies(t, cmd, "https://a.example/")
	if noteText(m) != "copied; could not start $BROWSER" || m.notice.st != stWarn || watchOf(cmd) != nil {
		t.Errorf("note %q", noteText(m))
	}
	if bar := barText(m, 100); !strings.Contains(bar, "could not start") {
		t.Errorf("bar %q", bar)
	}
	// B10: the hint stays the open one.
	keys(m, "j")
	if bar := barText(m, 100); !strings.Contains(bar, "Enter open · y copy · q close") {
		t.Errorf("hint %q", bar)
	}
	// B3: a repeat within a second tries nothing; later it is tried again.
	step(m, time.Second)
	keys(m, "enter")
	keys(m, "enter")
	if len(e.got) != 2 || noteText(m) != "copied; could not start $BROWSER" {
		t.Errorf("got %q, note %q", e.got, noteText(m))
	}
	step(m, time.Second)
	keys(m, "enter")
	if len(e.got) != 3 {
		t.Errorf("got %q", e.got)
	}
}

// C5, B5: the warning about quotes and %s in full, or in its short form
// where that has no room, also after a repeated Enter.
func TestEnvBrowserUnsupportedNarrow(t *testing.T) {
	const long, short = "copied; $BROWSER can't hold quotes or %s", "copied; $BROWSER: no quotes or %s"
	for w, want := range map[int]string{100: long, 40: short} {
		m := apronOn(t, Options{EnvBrowser: &EnvBrowser{Unsupported: true}}, w, 30, "https://a.example/")
		for _, what := range []string{"enter", "a repeat"} {
			cmd := keys(m, "enter")
			if what == "enter" {
				copies(t, cmd, "https://a.example/")
			} else {
				silent(t, cmd)
			}
			got := strings.TrimSpace(strings.TrimPrefix(barText(m, w), " VIEW "))
			if got != want && !strings.HasPrefix(got, want+"  ") {
				t.Errorf("%d columns, %s: %q, want %q", w, what, got, want)
			}
			if m.notice == nil || m.notice.st != stWarn {
				t.Errorf("%d columns, %s: notice %+v, want a warning", w, what, m.notice)
			}
		}
	}
}

// C7, B3: what never reaches $BROWSER.
func TestEnvBrowserRefused(t *testing.T) {
	for _, dest := range []string{
		"https://chat.example@evil.example/", "javascript:alert(1)", "file:///etc/passwd", "--flag",
		"apron:?server=x&room=1",
	} {
		e := &envRuns{}
		m := envOn(t, e, 100, dest)
		if bar := barText(m, 100); strings.Contains(bar, "Enter open") {
			t.Errorf("%s: hint %q", dest, bar)
		}
		keys(m, "enter")
		if len(e.got) != 0 || strings.Contains(noteText(m), "$BROWSER") {
			t.Errorf("%s: got %q, note %q", dest, e.got, noteText(m))
		}
	}
	e := &envRuns{}
	m := envOn(t, e, 100, "https://a.example/")
	copies(t, keys(m, "y"), "https://a.example/")
	if len(e.got) != 0 {
		t.Errorf("y: got %q", e.got)
	}
	long := "https://a.example/" + strings.Repeat("p", 100<<10)
	m = linksOn(t, Options{EnvBrowser: e.option()}, 100, 30, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: long})
	silent(t, keys(m, "enter"))
	if len(e.got) != 0 || noteText(m) != "too large to copy; select it here" {
		t.Errorf("large: %d, %q", len(e.got), noteText(m))
	}
}

// N193 (C7, B3; A.4): no address on the Apron links' host reaches
// $BROWSER, which may hand it to another device; one on another host does.
func TestN193_EnvBrowserNeverGetsTheApronHost(t *testing.T) {
	for dest, runs := range map[string]bool{
		"https://link.apron.chat/#room=1":            false,
		"https://link.apron.chat/#token=abc":         false,
		"https://LINK.APRON.CHAT:443/#token=a":       false,
		"http://link.apron.chat./x":                  false,
		"https://link.apron.chat/path?q=1#token=abc": false,
		"https://link.apron.chat.example/#room=1":    true,
	} {
		e := &envRuns{}
		m := envOn(t, e, 100, dest)
		if bar := barText(m, 100); strings.Contains(bar, "Enter open") != runs {
			t.Errorf("%s: hint %q", dest, bar)
		}
		keys(m, "enter")
		if (len(e.got) != 0) != runs || strings.Contains(noteText(m), "$BROWSER") != runs {
			t.Errorf("%s: got %q, note %q", dest, e.got, noteText(m))
		}
	}
}

// C10, B6: the words of a failure.
func TestEnvBrowserFailed(t *testing.T) {
	for _, tc := range []struct {
		w, code int
		want    string
	}{
		{100, 3, "$BROWSER failed (exit 3): the page may not have opened"},
		{44, 3, "$BROWSER failed (exit 3)"},
		{100, -1, "$BROWSER failed: the page may not have opened"},
		{44, -1, "$BROWSER failed"},
		{100, 0, started},
	} {
		e := &envRuns{}
		m := envOn(t, e, tc.w, "https://secret.example/path")
		watch := watchOf(keys(m, "enter"))
		e.end(t, m, 0, watch, tc.code)
		got := strings.TrimSpace(strings.TrimPrefix(barText(m, tc.w), " VIEW "))
		if got != tc.want && !strings.HasPrefix(got, tc.want+"  ") {
			t.Errorf("%d columns, %d: %q", tc.w, tc.code, got)
		}
		if strings.Contains(got, "secret") {
			t.Errorf("address in %q", got)
		}
		if tc.code != 0 && m.notice.st != stWarn {
			t.Errorf("style %v", m.notice.st)
		}
	}
}

// C11: a run that ends after the watch says nothing.
func TestEnvBrowserPastWatch(t *testing.T) {
	if NewShell(nil, Options{}).browserWait != 15*time.Second {
		t.Error("the watch is not 15 s")
	}
	e := &envRuns{}
	m := envOn(t, e, 100, "https://a.example/")
	m.browserWait = time.Millisecond
	watch := watchOf(keys(m, "enter"))
	if msg := watch(); msg != nil {
		t.Fatalf("watch said %v", msg)
	}
	e.ended[0] <- 3 // taken with nothing reading it
	if noteText(m) != started {
		t.Errorf("note %q", noteText(m))
	}
}

// lastFailure is the long words of a run that ended with 3.
const lastFailure = "$BROWSER failed (exit 3): the page may not have opened"

// C12, B7: the failure is said wherever the user is by then, and nothing
// else of the screen changes.
func TestEnvBrowserFailureAnywhere(t *testing.T) {
	above := func(m *Shell) string {
		rows := strings.Split(plainScreen(m), "\n")
		return strings.Join(rows[:len(rows)-1], "\n")
	}
	for name, do := range map[string]func(m *Shell){
		"view open":   func(*Shell) {},
		"another key": func(m *Shell) { keys(m, "j", "k") },
		"closed":      func(m *Shell) { keys(m, "esc") },
		"opened again": func(m *Shell) {
			keys(m, "esc", "o")
			plainScreen(m)
		},
		"help on top": func(m *Shell) { keys(m, "esc", "?") },
		"menu on top": func(m *Shell) { m.menu = &muteMenu{title: line{glyph("Menu", stBold)}} },
		"signed out": func(m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := &envRuns{}
			m := envOn(t, e, 100, "https://a.example/")
			watch := watchOf(keys(m, "enter"))
			do(m)
			was := above(m)
			e.end(t, m, 0, watch, 3)
			if noteText(m) != lastFailure || !strings.Contains(lastRow(m), lastFailure) {
				t.Errorf("note %q, bar %q", noteText(m), lastRow(m))
			}
			if got := above(m); got != was {
				t.Errorf("the screen changed:\n%s\nwas:\n%s", got, was)
			}
		})
	}
}

// C12, B7: beside a status-bar question, and before a sign-in's result.
func TestEnvBrowserFailureBesideAsking(t *testing.T) {
	const question = "quit with 1 unsent message? y/N"
	for _, tc := range []struct {
		w    int
		want string
	}{
		{120, lastFailure},
		{80, "$BROWSER failed (exit 3)"},
		{50, ""},
	} {
		e := &envRuns{}
		m := envOn(t, e, tc.w, "https://a.example/")
		watch := watchOf(keys(m, "enter"))
		m.ask(&confirmState{question: question})
		e.end(t, m, 0, watch, 3)
		bar := barText(m, tc.w)
		if !strings.Contains(bar, question) {
			t.Errorf("%d: %q", tc.w, bar)
		}
		switch {
		case tc.want == "" && strings.Contains(bar, "$BROWSER"):
			t.Errorf("%d: %q", tc.w, bar)
		case tc.want != "" && !strings.HasSuffix(strings.TrimRight(bar, " "), tc.want):
			t.Errorf("%d: %q", tc.w, bar)
		}
	}

	// One that comes just before a sign-in's result gives way to it, also
	// one that was waiting while the sign-in had the terminal.
	e := &envRuns{}
	m := envOn(t, e, 100, "https://a.example/")
	watch := watchOf(keys(m, "enter"))
	m.signing = true
	m.handOver()
	e.end(t, m, 0, watch, 3)
	m.Update(signInDone{i: 0, out: SignInOutcome{Cancelled: true}})
	if noteText(m) != "sign-in cancelled" {
		t.Errorf("note %q", noteText(m))
	}
}

// C13, B3, B8: two runs in flight.
func TestEnvBrowserTwoRuns(t *testing.T) {
	const b = "https://b.example/"
	two := func(t *testing.T) (*envRuns, *Shell, [2]tea.Cmd) {
		t.Helper()
		e := &envRuns{}
		m := envOn(t, e, 100, "https://a.example/", b)
		var w [2]tea.Cmd
		w[0] = watchOf(keys(m, "enter"))
		keys(m, "j")
		w[1] = watchOf(keys(m, "enter"))
		return e, m, w
	}
	repeat := func(t *testing.T, e *envRuns, m *Shell, want string) {
		t.Helper()
		silent(t, keys(m, "enter"))
		if noteText(m) != want || len(e.got) != 2 {
			t.Errorf("after a repeat: %q, want %q (%q)", noteText(m), want, e.got)
		}
	}
	t.Run("the earlier first", func(t *testing.T) {
		e, m, w := two(t)
		e.end(t, m, 0, w[0], 2)
		if noteText(m) != "$BROWSER failed (exit 2): the page may not have opened" {
			t.Errorf("first: %q", noteText(m))
		}
		repeat(t, e, m, started) // the earlier link's gives way
		e.end(t, m, 1, w[1], 3)
		if noteText(m) != lastFailure {
			t.Errorf("second: %q", noteText(m))
		}
		repeat(t, e, m, lastFailure)
	})
	t.Run("the latest first", func(t *testing.T) {
		e, m, w := two(t)
		e.end(t, m, 1, w[1], 3)
		repeat(t, e, m, lastFailure)
		e.end(t, m, 0, w[0], 2)
		if noteText(m) != "$BROWSER failed (exit 2): the page may not have opened" {
			t.Errorf("second: %q", noteText(m))
		}
		repeat(t, e, m, lastFailure) // its own run's
	})
	t.Run("y between", func(t *testing.T) {
		e, m, w := two(t)
		keys(m, "y")
		said := noteText(m)
		e.end(t, m, 1, w[1], 3)
		if noteText(m) != lastFailure {
			t.Errorf("failure: %q", noteText(m))
		}
		repeat(t, e, m, said)
	})
	t.Run("y after the failure", func(t *testing.T) {
		e, m, w := two(t)
		e.end(t, m, 1, w[1], 3)
		keys(m, "y")
		repeat(t, e, m, noteText(m))
		if !strings.HasPrefix(noteText(m), "copied —") {
			t.Errorf("note %q", noteText(m))
		}
	})
}
