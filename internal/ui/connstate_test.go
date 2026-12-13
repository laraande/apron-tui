package ui

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// connShell is twoServers' shell at w columns on paneNow's clock, live,
// with evs fed after.
func connShell(w int, evs ...tea.Msg) *Shell {
	servers, ev := twoServers()
	m := NewShell(servers, Options{})
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: w, Height: 10})
	feed(m, ev...)
	feed(m, evs...)
	return m
}

// statusBar is the last row of m's screen, without styles.
func statusBar(m *Shell) string {
	rows := strings.Split(ansi.Strip(m.View().Content), "\n")
	return rows[len(rows)-1]
}

// state is server 0's StateChanged.
func state(st client.State, brief string) serverMsg {
	return serverMsg{0, client.StateChanged{State: st, Reason: "long: " + brief, Brief: brief}}
}

// The status bar in each connection state of slice M2.4d, at 100 and 59
// columns.
func TestConnStateGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		ev   []tea.Msg
	}{
		// B7: a signed out server's reason, an empty one's words, and a
		// disconnected server's reason.
		{"signedout", []tea.Msg{state(client.SignedOut, "Account suspended")}},
		{"signedoutempty", []tea.Msg{state(client.SignedOut, "")}},
		{"closed", []tea.Msg{state(client.Closed, "no Apron server answered within 10 s")}},
		// B1, B2: the countdown, the reason and Ctrl+T now; the clock
		// time past ten minutes; the wait over.
		{"backoff", []tea.Msg{backoff(12*time.Second, "1012 service restart")}},
		{"backoffat", []tea.Msg{backoff(62*time.Minute, "1013 try again later")}},
		{"backoffover", []tea.Msg{backoff(0, "connection refused")}},
	} {
		for _, w := range []int{100, 59} {
			t.Run(tc.name+strconv.Itoa(w), func(t *testing.T) {
				m := connShell(w, tc.ev...)
				checkGrid(t, m, w, 10)
				golden.RequireEqual(t, screen(m))
			})
		}
	}
}

// B7: a signed out or disconnected server shows its reason; an empty one
// reads `the server signed you out`. One signed out from the start has
// none.
func TestStateReasonSignedOut(t *testing.T) {
	for _, tt := range []struct {
		ev   serverMsg
		want string
	}{
		{state(client.SignedOut, "Account suspended"), "signed out · Example Chat · Account suspended"},
		{state(client.SignedOut, ""), "signed out · Example Chat · the server signed you out"},
		{state(client.Closed, "connection refused"), "disconnected · Example Chat · connection refused"},
	} {
		if bar := statusBar(connShell(100, tt.ev)); !strings.Contains(bar, tt.want) {
			t.Errorf("%+v: status bar %q, want %q", tt.ev.ev, bar, tt.want)
		}
	}
	m := shellWith(Options{}, 100, 10, []Server{{Address: "wss://chat.example/"}})
	if bar := statusBar(m); !strings.Contains(bar, "signed out") || strings.Contains(bar, signedOutWhy) {
		t.Errorf("signed out from the start: %q", bar)
	}
}

// N93 (B8 of slice M2.4d): a server error that waits for a room shows in
// the reason slot only while the state gives no reason of its own.
func TestN93_StateReasonBeforeServerError(t *testing.T) {
	m := connShell(100, serverMsg{0, client.Notice{Text: "boom"}})
	if bar := statusBar(m); !strings.Contains(bar, "server error: boom") {
		t.Fatalf("N93 alone: %q", bar)
	}
	feed(m, state(client.SignedOut, "Account suspended"))
	if bar := statusBar(m); !strings.Contains(bar, "Account suspended") || strings.Contains(bar, "boom") {
		t.Errorf("state reason before N93's: %q", bar)
	}
}

// N79 (B8 of slice M2.4d): N79's problem comes before the state's reason
// in the reason slot.
func TestN79_ProblemBeforeStateReason(t *testing.T) {
	m := connShell(100, state(client.SignedOut, "Account suspended"))
	m.servers[0].problem = "not allowed"
	if bar := statusBar(m); !strings.Contains(bar, "not allowed") || strings.Contains(bar, "Account suspended") {
		t.Errorf("N79's problem first: %q", bar)
	}
}

// B8: connecting, signing in, syncing and live give no reason of their
// own.
func TestStateReasonOnlyWhenDown(t *testing.T) {
	for _, st := range []client.State{client.Connecting, client.AwaitServer, client.SigningIn, client.Listing, client.Live} {
		m := connShell(100, state(client.Closed, "connection refused"), serverMsg{0, client.StateChanged{State: st, Reason: "x", Brief: "x"}})
		bar := statusBar(m)
		if strings.Contains(bar, "connection refused") || strings.Contains(bar, " · x") {
			t.Errorf("%v: status bar %q gives a reason", st, bar)
		}
	}
}

// backoff is server 0's Backoff of delay d with the short reason brief.
func backoff(d time.Duration, brief string) serverMsg {
	return serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "long: " + brief, Brief: brief, Delay: d}}
}

// B2: the countdown follows untilWords; with Delay 0, or once the wait is
// over, `reconnecting` alone, without `Ctrl+T now`.
func TestCountdownWords(t *testing.T) {
	for _, tt := range []struct {
		d, later time.Duration
		want     string
	}{
		{12 * time.Second, 0, "reconnecting in 12s · Example Chat · connection refused · Ctrl+T now"},
		{12 * time.Second, 1500 * time.Millisecond, "reconnecting in 11s · "},
		{65 * time.Second, 0, "reconnecting in 1m 05s · "},
		{10 * time.Minute, 0, "reconnecting in 10m 00s · "},
		{62 * time.Minute, 0, "reconnecting at 10:52 · "},
		{12 * time.Second, 12 * time.Second, "reconnecting · Example Chat · connection refused"},
		{0, 0, "reconnecting · Example Chat · connection refused"},
	} {
		now := paneNow
		m := connShell(100)
		m.now = func() time.Time { return now }
		feed(m, backoff(tt.d, "connection refused"))
		now = now.Add(tt.later)
		bar := statusBar(m)
		if !strings.Contains(bar, tt.want) {
			t.Errorf("%v, %v later: %q, want %q", tt.d, tt.later, bar, tt.want)
		}
		if waits := tt.d > tt.later; strings.Contains(bar, "Ctrl+T now") != waits {
			t.Errorf("%v, %v later: %q: Ctrl+T now shown %v, want %v", tt.d, tt.later, bar, !waits, waits)
		}
	}
}

// B3: at narrow widths the key hint goes, then `Ctrl+T now`, then the
// reason is cut down to minReason and then left out; the countdown and
// the title stay.
func TestCountdownDropOrder(t *testing.T) {
	m := connShell(100, backoff(12*time.Second, "connection refused"))
	for w := 110; w >= 30; w-- {
		bar := ansi.Strip(m.status(w).styled(false, true))
		if ansi.StringWidth(bar) != w {
			t.Fatalf("%d: %d cells", w, ansi.StringWidth(bar))
		}
		hint := strings.Contains(bar, "Esc select")
		now := strings.Contains(bar, "Ctrl+T now")
		whole := strings.Contains(bar, "connection refused")
		cut := !whole && strings.Contains(bar, "connection")
		switch {
		case !strings.Contains(bar, "reconnecting in 12s"):
			t.Errorf("%d: countdown gone: %q", w, bar)
		case w >= 50 && !strings.Contains(bar, "Example Chat"):
			t.Errorf("%d: title gone: %q", w, bar)
		case hint && (!now || !whole):
			t.Errorf("%d: the hint outlived Ctrl+T now or the reason: %q", w, bar)
		case now && !whole:
			t.Errorf("%d: Ctrl+T now outlived the whole reason: %q", w, bar)
		}
		if cut {
			if r := bar[strings.Index(bar, "connection"):]; ansi.StringWidth(strings.TrimRight(r, " ")) < minReason {
				t.Errorf("%d: reason cut below minReason: %q", w, bar)
			}
		}
	}
	for _, tt := range []struct {
		w          int
		now, whole bool
	}{{100, true, true}, {80, true, true}, {72, false, true}, {59, false, false}} {
		bar := ansi.Strip(m.status(tt.w).styled(false, true))
		if strings.Contains(bar, "Ctrl+T now") != tt.now || strings.Contains(bar, "connection refused") != tt.whole {
			t.Errorf("%d: %q", tt.w, bar)
		}
	}
}

// B3: the countdown ticks once a second while the current server waits,
// also under help, and stops when the wait is over or the server is no
// longer in Backoff.
func TestCountdownTick(t *testing.T) {
	now := paneNow
	m := connShell(100)
	m.now = func() time.Time { return now }
	m.ticking = true
	if feed(m, serverMsg{0, client.StateChanged{State: client.Live}}); m.connTicking {
		t.Fatal("ticking while live")
	}
	feed(m, backoff(3*time.Second, "reset"))
	if !m.connTicking {
		t.Fatal("no tick in Backoff")
	}
	keys(m, "esc", "?")
	if m.top() != modeHelp {
		t.Fatalf("help not open: %s", badges(m))
	}
	for i, want := range []string{"in 2s", "in 1s"} {
		now = now.Add(time.Second)
		feed(m, connTickMsg{})
		if !m.connTicking {
			t.Fatalf("tick %d under help: not asked again", i)
		}
		if bar := statusBar(m); !strings.Contains(bar, want) {
			t.Errorf("tick %d: %q, want %q", i, bar, want)
		}
	}
	now = now.Add(time.Second)
	feed(m, connTickMsg{})
	if m.connTicking {
		t.Error("ticking after the wait")
	}
	feed(m, backoff(3*time.Second, "reset"))
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	feed(m, connTickMsg{})
	if m.connTicking {
		t.Error("ticking after Backoff ended")
	}
}

// reconnectShell is inputShell's shell with server 1 in Backoff when wait
// is set, and the servers ReconnectNow is called on.
func reconnectShell(t *testing.T, wait bool) (*Shell, *outbox, *[]int) {
	t.Helper()
	m, s := outShell(Options{}, 100, 30)
	if wait {
		feed(m, serverMsg{1, client.StateChanged{State: client.Backoff, Brief: "reset", Delay: 30 * time.Second}})
	}
	var got []int
	m.reconnect = func(i int) { got = append(got, i) }
	return m, s, &got
}

// B10: /reconnect asks every server's session to connect at once when one
// waits, as Ctrl+T does: saved to the input history, the draft cleared,
// no notice. With none waiting it says so and keeps the draft, unsaved;
// with a word after it, it says it takes none.
func TestReconnectCommand(t *testing.T) {
	m, s, got := reconnectShell(t, true)
	keys(m, typed("/reconnect")...)
	keys(m, "enter")
	if !slices.Equal(*got, []int{0, 1}) || len(m.draft) != 0 || m.notice != nil || len(s.posts) != 0 {
		t.Errorf("waiting: asked %v, draft %q, notice %+v, sent %q", *got, string(m.draft), m.notice, s.texts())
	}
	if h := m.historyHere(); !slices.Equal(h, []string{"/reconnect"}) {
		t.Errorf("history %q", h)
	}

	m, _, got = reconnectShell(t, false)
	keys(m, typed("/reconnect")...)
	keys(m, "enter")
	if len(*got) != 0 || string(m.draft) != "/reconnect" || m.notice == nil ||
		m.notice.text.String() != "no server is waiting to reconnect" || m.notice.st != stPlain || len(m.historyHere()) != 0 {
		t.Errorf("none waiting: asked %v, draft %q, notice %+v, history %q", *got, string(m.draft), m.notice, m.historyHere())
	}

	m, _, got = reconnectShell(t, true)
	keys(m, typed("/reconnect now")...)
	keys(m, "enter")
	if len(*got) != 0 || string(m.draft) != "/reconnect now" || m.notice == nil ||
		m.notice.text.String() != "/reconnect takes nothing after it" || m.notice.st != stWarn || len(m.historyHere()) != 0 {
		t.Errorf("a word after: asked %v, draft %q, notice %+v", *got, string(m.draft), m.notice)
	}

	// Ctrl+T asks the same, and stays silent when none waits.
	m, _, got = reconnectShell(t, false)
	keys(m, "ctrl+t")
	if !slices.Equal(*got, []int{0, 1}) || m.notice != nil {
		t.Errorf("Ctrl+T: asked %v, notice %+v", *got, m.notice)
	}
}

// N116: /reconnect is local, never sent as a command or a message, in
// any form; //reconnect sends a message.
func TestN116_ReconnectIsLocal(t *testing.T) {
	for _, wait := range []bool{true, false} {
		for _, line := range []string{"/reconnect", "/reconnect now"} {
			m, s, _ := reconnectShell(t, wait)
			keys(m, typed(line)...)
			keys(m, "enter")
			if len(s.posts) != 0 {
				t.Errorf("%q (waiting %v) sent %q", line, wait, s.texts())
			}
		}
	}
	m, s, got := reconnectShell(t, true)
	keys(m, typed("//reconnect")...)
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"/reconnect"}) || len(*got) != 0 {
		t.Errorf("//reconnect: sent %q, asked %v", s.texts(), *got)
	}
}

// B11: on the welcome screen /reconnect is typed as an address, as today:
// not a valid one, so Enter runs nothing, and the line under the field
// says why.
func TestReconnectOnWelcomeIsAddress(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	fa := withAccounts(m, SignInOutcome{Reason: "host not found"})
	var got []int
	m.reconnect = func(i int) { got = append(got, i) }
	keys(m, typed("/reconnect")...)
	cmd := keys(m, "enter")
	if !m.welcome || string(m.addr) != "/reconnect" || len(got) != 0 || m.notice != nil || cmd != nil || len(fa.runs) != 0 {
		t.Fatalf("welcome %v, addr %q, asked %v, notice %+v, cmd %v, sign-ins %+v", m.welcome, string(m.addr), got, m.notice, cmd != nil, fa.runs)
	}
	if !strings.Contains(screen(m), "/reconnect") {
		t.Errorf("the field lost the address:\n%s", screen(m))
	}
}
