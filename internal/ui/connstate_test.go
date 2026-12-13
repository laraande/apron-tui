package ui

import (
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
