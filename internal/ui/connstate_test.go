package ui

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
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
		// B5: reconnected, with the drop's reason and without one.
		{"reconnected", []tea.Msg{backoff(time.Second, "1012 service restart"), liveMsg}},
		{"reconnectednoreason", []tea.Msg{backoff(time.Second, ""), liveMsg}},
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

// N120 (B12 of slice M2.4d): the held hint waits for the `reconnected`
// minute to end.
func TestN120_HeldHintWaitsForReconnected(t *testing.T) {
	r := store.LogID(gapRecs()[1].id)
	m := heldShell(80, 40, gapView(true, nil), r, 2)
	now := paneNow
	m.now = func() time.Time { return now }
	if !m.heldHint(modeInput) {
		t.Fatal("no held hint while live")
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Brief: "reset", Delay: time.Second}}, liveMsg)
	if m.heldHint(modeInput) {
		t.Error("held hint during the reconnected minute")
	}
	now = now.Add(reconnectedFor)
	if !m.heldHint(modeInput) {
		t.Error("no held hint after the minute")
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
		hint := strings.Contains(bar, "Esc messages")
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
	if feed(m, serverMsg{0, client.StateChanged{State: client.Live}}); !m.connDue.IsZero() {
		t.Fatal("ticking while live")
	}
	feed(m, backoff(3*time.Second, "reset"))
	if m.connDue.IsZero() {
		t.Fatal("no tick in Backoff")
	}
	keys(m, "esc", "?")
	if m.top() != modeHelp {
		t.Fatalf("help not open: %s", badges(m))
	}
	for i, want := range []string{"in 2s", "in 1s"} {
		now = now.Add(time.Second)
		feed(m, connTickMsg{m.connDue})
		if m.connDue.IsZero() {
			t.Fatalf("tick %d under help: not asked again", i)
		}
		if bar := statusBar(m); !strings.Contains(bar, want) {
			t.Errorf("tick %d: %q, want %q", i, bar, want)
		}
	}
	now = now.Add(time.Second)
	feed(m, connTickMsg{m.connDue})
	if !m.connDue.IsZero() {
		t.Error("ticking after the wait")
	}
	feed(m, backoff(3*time.Second, "reset"))
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	feed(m, connTickMsg{m.connDue})
	if !m.connDue.IsZero() {
		t.Error("ticking after Backoff ended")
	}
}

// B3: the countdown's tick is due when the time left reaches a whole
// second, so that a late one skips no number.
func TestCountdownTickWholeSeconds(t *testing.T) {
	m := connShell(100)
	m.ticking = true
	feed(m, backoff(2500*time.Millisecond, "reset"))
	if want := paneNow.Add(500 * time.Millisecond); m.connDue != want {
		t.Errorf("tick due %v, want %v", m.connDue, want)
	}
}

// connTickWithin reports whether what cmd yields holds a connTickMsg
// within d, and returns it: every command of its batches runs, as Bubble
// Tea runs them, and a tick of a later second is not waited for.
func connTickWithin(cmd tea.Cmd, d time.Duration) (tea.Msg, bool) {
	got := make(chan tea.Msg, 64)
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		go func() {
			switch msg := c().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					if c != nil {
						run(c)
					}
				}
			case connTickMsg:
				got <- msg
			}
		}()
	}
	if cmd == nil {
		return nil, false
	}
	run(cmd)
	select {
	case msg := <-got:
		return msg, true
	case <-time.After(d):
		return nil, false
	}
}

// B3, B5: a drop within the `reconnected` minute starts the one-second
// countdown at once (the tick comes in a second; 10 s is slack for a busy
// machine, far short of the minute's 50 s left); the tick of the minute's end, on its way, does not
// hold it up, and when it comes it asks for nothing new.
func TestCountdownAfterReconnected(t *testing.T) {
	now := paneNow
	m := connShell(100)
	m.now = func() time.Time { return now }
	m.ticking = true
	feed(m, backoff(0, "reset"))
	feed(m, liveMsg) // the minute's tick is on its way
	now = now.Add(10 * time.Second)
	msg, ok := connTickWithin(feed(m, backoff(30*time.Second, "1012 service restart")), 10*time.Second)
	if !ok {
		t.Fatalf("no one-second tick after a drop in the minute: %q", statusBar(m))
	}
	now = now.Add(time.Second)
	feed(m, msg)
	if bar := statusBar(m); !strings.Contains(bar, "reconnecting in 29s") {
		t.Errorf("after a second: %q", bar)
	}
	due := m.connDue
	if feed(m, connTickMsg{paneNow.Add(reconnectedFor)}); m.connDue != due {
		t.Errorf("the minute's stale tick moved the next one: %v, want %v", m.connDue, due)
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

// N61: during a server's own id-less retry_after wait (to the UI, a
// Backoff whose short reason is the server's message) the status bar
// still offers the skip, and /reconnect asks for it (interim: a user's
// reconnect may skip the wait). Ctrl+T asks whatever the state; the
// session decides.
func TestN61_RetryAfterWaitOffersSkip(t *testing.T) {
	wait := serverMsg{0, client.StateChanged{State: client.Backoff, Reason: "long", Brief: "Server at capacity",
		Delay: 30 * time.Second, RetryAfter: 30 * time.Second}}
	m := connShell(100, wait)
	if got, want := statusBar(m), "reconnecting in 30s · Example Chat · Server at capacity · Ctrl+T now"; !strings.Contains(got, want) {
		t.Errorf("status %q, want %q in it", got, want)
	}
	for _, in := range [][]string{{"ctrl+t"}, append(typed("/reconnect"), "enter")} {
		m, _, got := reconnectShell(t, false)
		feed(m, wait)
		keys(m, in...)
		if !slices.Contains(*got, 0) {
			t.Errorf("%q: asked %v", in, *got)
		}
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

// liveMsg is server 0's Live.
var liveMsg = serverMsg{0, client.StateChanged{State: client.Live}}

// B5: `reconnected 09:50 (<reason>)` for 60 s after a session that had
// reached Live goes Live again, with the reason of the drop that ended
// the live connection, not of the failed attempts after it; then `live`.
func TestReconnected(t *testing.T) {
	now := paneNow
	m := connShell(100)
	m.now = func() time.Time { return now }
	feed(m, backoff(time.Second, `1012 service restart: "deploy"`))
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}})
	feed(m, backoff(2*time.Second, "connection refused"))
	now = now.Add(3 * time.Minute)
	feed(m, serverMsg{0, client.StateChanged{State: client.Listing}}, serverMsg{0, client.RoomsListed{}}, liveMsg)
	want := `reconnected 09:53 (1012 service restart: "deploy") · Example Chat`
	if bar := statusBar(m); !strings.Contains(bar, want) {
		t.Errorf("%q, want %q", bar, want)
	}
	// A re-list on the liveMsg connection keeps the minute.
	now = now.Add(30 * time.Second)
	feed(m, serverMsg{0, client.StateChanged{State: client.Listing}}, serverMsg{0, client.RoomsListed{}}, liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, want) {
		t.Errorf("after a re-list: %q, want %q", bar, want)
	}
	now = now.Add(30*time.Second - time.Nanosecond)
	if bar := statusBar(m); !strings.Contains(bar, "reconnected") {
		t.Errorf("before the minute ended: %q", bar)
	}
	now = now.Add(time.Nanosecond)
	if bar := statusBar(m); !strings.Contains(bar, "live · Example Chat") || strings.Contains(bar, "reconnected") {
		t.Errorf("after the minute: %q", bar)
	}
}

// B5: without a Brief, `reconnected 09:50` alone; the first Live of a
// session is `live`.
func TestReconnectedNoReason(t *testing.T) {
	servers, _ := twoServers()
	m := NewShell(servers, Options{})
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 10}, liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, "live · ") {
		t.Fatalf("first Live: %q", bar)
	}
	feed(m, backoff(time.Second, ""), liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, "reconnected 09:50 · ") || strings.Contains(bar, "(") {
		t.Errorf("no reason: %q", bar)
	}
}

// B5: a drop during the minute shows the countdown; the next Live starts
// a new minute with its own time and reason. A new sign-in after
// SignedOut is a new session: `live`.
func TestReconnectedEnds(t *testing.T) {
	now := paneNow
	m := connShell(100, backoff(time.Second, "reset"), liveMsg)
	m.now = func() time.Time { return now }
	now = now.Add(20 * time.Second)
	feed(m, backoff(5*time.Second, "timed out"))
	if bar := statusBar(m); !strings.Contains(bar, "reconnecting in 5s · Example Chat · timed out") {
		t.Errorf("a drop in the minute: %q", bar)
	}
	now = now.Add(5 * time.Minute)
	feed(m, liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, "reconnected 09:55 (timed out)") {
		t.Errorf("a new minute: %q", bar)
	}

	m = connShell(100, state(client.SignedOut, "denied"))
	m.connect(0, Server{Address: "wss://chat.example/", Session: &client.Session{}})
	m.notice = nil // the zero session cannot take the outbox over
	feed(m, liveMsg)
	if bar := statusBar(m); !strings.Contains(bar, "live · Example Chat") || strings.Contains(bar, "reconnected") {
		t.Errorf("a new session after SignedOut: %q", bar)
	}
}

// B6: after a recovery capped by the page cap (gap rows left), the
// status bar reads as after an uncapped one.
func TestReconnectedCapped(t *testing.T) {
	whole := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
	}, gapRecs()...)
	m := statesShell(Options{}, 100, 30, whole)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Brief: "1012 service restart", Delay: time.Second}}, liveMsg)
	before := statusBar(m)
	if !strings.Contains(before, "reconnected 09:50 (1012 service restart)") {
		t.Fatalf("status bar %q", before)
	}
	feed(m, serverMsg{0, gapView(true, nil)}, serverMsg{0, client.RoomRecovered{RoomID: "g"}})
	if !hasKind(m, store.RowGap) {
		t.Fatal("no gap row")
	}
	if after := statusBar(m); after != before {
		t.Errorf("capped: %q, uncapped: %q", after, before)
	}
}

// B9: the count's `no reply` shows beside `reconnected`, not in its place.
func TestReconnectedNoReply(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	m.now = func() time.Time { return paneNow }
	slow := post(1, "slow", client.Sending)
	slow.NoReply = true
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Brief: "reset", Delay: time.Second}}, liveMsg, outboxOf(slow))
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "reconnected 09:50 (reset) · Example Chat · 1 unsent · no reply") {
		t.Errorf("bar %q", bar)
	}
}

// B5: a tick ends the minute, also under help.
func TestReconnectedTick(t *testing.T) {
	now := paneNow
	m := connShell(100)
	m.now = func() time.Time { return now }
	m.ticking = true
	feed(m, backoff(time.Second, "reset"))
	feed(m, liveMsg)
	feed(m, connTickMsg{m.connDue}) // the Backoff's second, on its way
	if m.connDue != now.Add(reconnectedFor) {
		t.Fatalf("tick due %v, want the minute's end", m.connDue)
	}
	keys(m, "esc", "?")
	now = now.Add(reconnectedFor)
	feed(m, connTickMsg{m.connDue})
	if !m.connDue.IsZero() {
		t.Error("ticking after the minute")
	}
	if bar := statusBar(m); strings.Contains(bar, "reconnected") {
		t.Errorf("under help after the minute: %q", bar)
	}
}

// S-M11: hostile server text in a StateChanged's Brief, shown in
// Backoff, `reconnected`, signed out and disconnected, leaves no control,
// escape or bidi override on screen. The Briefs are made up in the
// shapes the client gives them: a close reason after its code (raw here,
// worse than lostReason's quoting), and raw text as an id-less
// retry_after's or denied's message is; the client's side is
// TestStateBrief and TestStateBriefSignedOut.
func TestConnStateSanitizes(t *testing.T) {
	evil := "x\x1b]0;pwned\x07\u202ey\x1b[2J\u2066z\u009b31m"
	for _, ev := range [][]tea.Msg{
		{backoff(12*time.Second, `4000: "`+evil+`"`)},
		{backoff(12*time.Second, evil)},
		{backoff(time.Second, evil), liveMsg},
		{state(client.SignedOut, evil)},
		{state(client.Closed, evil)},
	} {
		for _, w := range []int{100, 59} {
			m := connShell(w, ev...)
			for _, sg := range m.status(w) {
				for _, r := range sg.text.String() {
					if r < 0x20 || r >= 0x7f && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
						t.Errorf("%d: %U in the status bar %q", w, r, statusBar(m))
					}
				}
			}
			if !strings.Contains(statusBar(m), "x") {
				t.Errorf("%d: reason gone: %q", w, statusBar(m))
			}
		}
	}
}

// B5: a long reason after `reconnected` is cut to the room the title
// leaves, or left out; it never pushes the title out.
func TestReconnectedLongReason(t *testing.T) {
	long := strings.Repeat("restart ", 25)
	for w := 41; w <= 120; w++ {
		m := connShell(w, backoff(time.Second, long), liveMsg)
		bar := ansi.Strip(m.status(w).styled(false, true))
		if ansi.StringWidth(bar) != w || !strings.Contains(bar, "reconnected 09:50") || !strings.Contains(bar, "Example Chat") {
			t.Errorf("%d: %q", w, bar)
		}
		if i := strings.Index(bar, "("); i >= 0 {
			j := strings.Index(bar, ")")
			if ansi.StringWidth(bar[i+1:j]) < minReason {
				t.Errorf("%d: reason under minReason: %q", w, bar)
			}
		}
	}
}

// B5, B1: a reason narrower than minReason is drawn whenever it fits
// whole beside the title, after `reconnected` and in the reason slot.
func TestShortReasonFits(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		ev         []tea.Msg
	}{
		{"reconnected", " (reset)", []tea.Msg{backoff(time.Second, "reset"), liveMsg}},
		{"backoff", " · reset", []tea.Msg{backoff(0, "reset")}},
	} {
		for w := 30; w <= 100; w++ {
			bar := ansi.Strip(connShell(w, tc.ev...).status(w).styled(false, true))
			free := len(bar) - len(strings.TrimRight(bar, " "))
			if strings.Contains(bar, "Example Chat") && !strings.Contains(bar, tc.want) && free >= len(tc.want) {
				t.Errorf("%s %d: %d cells free, reason left out: %q", tc.name, w, free, bar)
			}
		}
	}
}

// fitStatus with the reasons of slice M2.4d, over random reasons (wide
// runes, words longer than the width) and widths down to 1: the status
// bar is exactly w cells, and where the badge, the state and the title
// fit, they are all drawn.
func TestStatusFitProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 2))
	words := []string{"connection", "refused", "日本語の理由", "x", strings.Repeat("y", 150), "🙂🙂", "1012", "é"}
	for range 3000 {
		var b strings.Builder
		for range r.IntN(8) {
			b.WriteString(words[r.IntN(len(words))])
			if r.IntN(3) > 0 {
				b.WriteString(" ")
			}
		}
		why := b.String()
		var ev []tea.Msg
		switch r.IntN(4) {
		case 0:
			ev = []tea.Msg{backoff(time.Duration(r.IntN(3000))*time.Second, why)}
		case 1:
			ev = []tea.Msg{backoff(time.Second, why), liveMsg}
		case 2:
			ev = []tea.Msg{state(client.SignedOut, why)}
		default:
			ev = []tea.Msg{state(client.Closed, why)}
		}
		w := 1 + r.IntN(140)
		m := connShell(100, ev...)
		bar := ansi.Strip(m.status(w).styled(false, true))
		if got := ansi.StringWidth(bar); got != w {
			t.Fatalf("%d columns, %q: %d cells: %q", w, why, got, bar)
		}
		st, _ := m.stateWords(m.servers[0])
		if w >= 8+1+ansi.StringWidth(st)+3+len("Example Chat") && (!strings.Contains(bar, st) || !strings.Contains(bar, "Example Chat")) {
			t.Fatalf("%d columns, %q: state or title gone: %q", w, why, bar)
		}
	}
}
