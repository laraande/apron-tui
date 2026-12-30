package ui

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
)

// endedStates are the states a session ends in for good with the
// server's rooms still in view: Closed (fix-session-state-gate, F2). A
// SignedOut takes them out of view, so a retry reaches no row there; the
// builder's walk test covers that state at the gate (C4).
var endedStates = []client.State{client.Closed}

// Enter on a failed outbox row of a server whose session ended retries
// nothing: no RetrySend, the row stays failed, and the status bar says
// `<server> is not signed in: nothing sent` (fix-session-state-gate, F2;
// the Bugs entry "`R` after a closed session retries into the ended
// session").
func TestRetryPostAfterSessionEnds(t *testing.T) {
	for _, st := range endedStates {
		t.Run(st.String(), func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			feed(m, outboxOf(denied(post(1, "first", client.Failed))))
			keys(m, "up")
			if !strings.Contains(linePlain(m.status(100)), "Enter retry") {
				t.Fatalf("the failed row offers no R before the end: %q", linePlain(m.status(100)))
			}
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			pressRetry(m)
			if len(s.retries) != 0 {
				t.Errorf("R after %s retried %v", st, s.retries)
			}
			if o := m.selOut(); o == nil || !o.retry {
				t.Errorf("R after %s: the row no longer offers R", st)
			}
			want := m.servers[0].name().String() + " is not signed in: nothing sent"
			if got := noticeText(m); got != "! "+want {
				t.Errorf("notice %q, want %q", got, "! "+want)
			}
		})
	}
}

// Enter on the failure notice of a server whose session ended asks that
// session nothing: no "retrying" mark, the retry stays offered, and the bar says
// `<server> is not signed in: nothing sent` (fix-session-state-gate, F2).
// statesShell's session is never run, so before the fix the ended
// session's queue takes the Retry and no notice comes: that is the bug.
func TestRetryFailureRowAfterSessionEnds(t *testing.T) {
	for _, st := range endedStates {
		t.Run(st.String(), func(t *testing.T) {
			m := statesShell(Options{}, 72, 24, failedView(), failedEv)
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			keys(m, "esc")
			if !m.selRetry() {
				t.Fatalf("the failure notice is not selected first:\n%s", plainScreen(m))
			}
			pressRetry(m)
			if s := plainScreen(m); strings.Contains(s, "retrying") {
				t.Errorf("R after %s marked the row:\n%s", st, s)
			}
			if !m.selRetry() {
				t.Errorf("R after %s: the row no longer offers R", st)
			}
			want := m.servers[0].name().String() + " is not signed in: nothing sent"
			if got := noticeText(m); got != "! "+want {
				t.Errorf("notice %q, want %q", got, "! "+want)
			}
		})
	}
}

// N95: after the session ended, Enter on the failure notice or the failure row
// asks nothing, even with the ended session's queue full: the gate comes
// before the too-busy answer, so the bar says `<server> is not signed in:
// nothing sent` and not `not retried: too busy; press Enter again`, and the row
// keeps offering the retry (fix-session-state-gate, F2, C7).
func TestN95_RetryAfterSessionEnds(t *testing.T) {
	for _, st := range endedStates {
		for _, form := range []string{"notice", "row"} {
			t.Run(st.String()+"/"+form, func(t *testing.T) {
				m := statesShell(Options{}, 72, 24, failedView(), failedEv)
				sess := m.servers[m.cur.srv].session
				n := 0
				for ; sess.Retry("g"); n++ {
					if n > 1000 {
						t.Fatal("Retry never found the queue full")
					}
				}
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				keys(m, "esc")
				if !m.selRetry() {
					t.Fatalf("the failure notice is not selected first:\n%s", plainScreen(m))
				}
				if form == "row" {
					keys(m, "k", "k", "k") // the two live messages, then the row
					if it := m.items()[index(m.items(), m.pv.sel)]; it.local == nil || it.local.kind != store.RowFailure {
						t.Fatalf("k k k selected %+v", it.key)
					}
				}
				pressRetry(m)
				if s := plainScreen(m); strings.Contains(s, "retrying") {
					t.Errorf("R after %s marked the row:\n%s", st, s)
				}
				if !m.selRetry() {
					t.Errorf("R after %s: the row no longer offers R", st)
				}
				want := "! " + m.servers[0].name().String() + " is not signed in: nothing sent"
				if got := noticeText(m); got != want {
					t.Errorf("notice %q, want %q", got, want)
				} else if m.notice.st != stWarn {
					t.Errorf("notice style %v, want the warning style", m.notice.st)
				}
			})
		}
	}
}

// In Backoff (and while connecting) Enter on a failed post row still hands the
// entry to the session (fix-session-state-gate, C3).
func TestRetryPostBetweenConnections(t *testing.T) {
	for _, st := range []client.State{client.Backoff, client.Connecting} {
		t.Run(st.String(), func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			feed(m, outboxOf(denied(post(1, "first", client.Failed))))
			keys(m, "up")
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			pressRetry(m)
			if len(s.retries) != 1 {
				t.Errorf("R in %s retried %v", st, s.retries)
			}
			if n := noticeText(m); n != "" {
				t.Errorf("R in %s said %q", st, n)
			}
		})
	}
}

// gateWant is the table of the brief (fix-session-state-gate), written out
// again: a class's answer in each state, in gateState order.
var gateWant = map[gateClass][gateStates]verdict{
	gcWrite:   {vAllow, vAllow, vAllow, vRefuse, vRefuse, vRefuse},
	gcRequest: {vRefuse, vAllow, vRefuse, vRefuse, vRefuse, vRefuse},
	gcRetry:   {vAllow, vAllow, vAllow, vRefuse, vRefuse, vQuiet},
}

// gateServer is a server in state g, with a session unless it has none.
func gateServer(g gateState) *server {
	s := &server{}
	switch g {
	case gsConnecting:
		s.state, s.session = client.Listing, &client.Session{}
	case gsLive:
		s.state, s.live, s.session = client.Live, true, &client.Session{}
	case gsReconnecting:
		s.state, s.session = client.Backoff, &client.Session{}
	case gsEnded:
		s.state, s.session = client.Closed, &client.Session{}
	case gsSignedOut:
		s.state, s.signedOut = client.SignedOut, true
	case gsNotConnected:
		s.state = client.Idle
	}
	return s
}

// TestGateWalk runs every action through every state and wants the
// table's answer (fix-session-state-gate, F3, C4). An action with no class,
// or a class with no row, fails here.
func TestGateWalk(t *testing.T) {
	for a := gateAct(0); a < gateActs; a++ {
		c, ok := gateClassOf[a]
		if !ok {
			t.Errorf("action %d has no class in the table", a)
			continue
		}
		want, ok := gateWant[c]
		if !ok {
			t.Errorf("action %d: class %d has no row", a, c)
			continue
		}
		for g := gateState(0); g < gateStates; g++ {
			if got := gateOf(gateServer(g), false, a); got != want[g] {
				t.Errorf("action %d in %s: %d, want %d", a, g, got, want[g])
			}
		}
	}
	if len(gateClassOf) != int(gateActs) {
		t.Errorf("%d classes for %d actions", len(gateClassOf), gateActs)
	}
	// A stub stands in for the session, but never for a sign-in or an end.
	if g := gateStateOf(&server{state: client.Idle}, true); g != gsConnecting {
		t.Errorf("stubbed, idle: %s", g)
	}
	if g := gateStateOf(&server{state: client.Closed}, true); g != gsEnded {
		t.Errorf("stubbed, closed: %s", g)
	}
	if g := gateStateOf(&server{signedOut: true}, true); g != gsSignedOut {
		t.Errorf("stubbed, signed out: %s", g)
	}
}

// lastClientState is the last client.State that State.String names, so a
// state added after Backoff is walked too.
func lastClientState() client.State {
	named := func(st client.State) (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		_ = st.String()
		return true
	}
	st := client.Idle
	for named(st + 1) {
		st++
	}
	return st
}

// gateStateOf reads every client state to its row: with a session (or a
// test's stand-in for one), without one, and with no stored account
// (fix-session-state-gate, F1, C4).
func TestGateStateOfEveryState(t *testing.T) {
	withSession := map[client.State]gateState{
		client.Idle: gsConnecting, client.Connecting: gsConnecting,
		client.AwaitServer: gsConnecting, client.SigningIn: gsConnecting,
		client.Listing: gsConnecting, client.Live: gsLive,
		client.SignedOut: gsSignedOut, client.Closed: gsEnded,
		client.Backoff: gsReconnecting,
	}
	for st := client.Idle; st <= lastClientState(); st++ {
		want, ok := withSession[st]
		if !ok {
			t.Errorf("client state %s has no row here", st)
			continue
		}
		if g := gateStateOf(&server{state: st, session: &client.Session{}}, false); g != want {
			t.Errorf("%s with a session: %s, want %s", st, g, want)
		}
		if g := gateStateOf(&server{state: st}, true); g != want {
			t.Errorf("%s stubbed: %s, want %s", st, g, want)
		}
		noSession := gsNotConnected
		if st == client.SignedOut || st == client.Closed {
			noSession = want
		}
		if g := gateStateOf(&server{state: st}, false); g != noSession {
			t.Errorf("%s with no session: %s, want %s", st, g, noSession)
		}
		if g := gateStateOf(&server{state: st, signedOut: true, session: &client.Session{}}, true); g != gsSignedOut {
			t.Errorf("%s with no stored account: %s, want signed out", st, g)
		}
	}
}

// Each action's test hook stands in for the session at the gate, and
// only that action's (fix-session-state-gate, F1): with its hook set and
// no session, an idle server is connecting for it; with none, not
// connected.
func TestGateStubHooks(t *testing.T) {
	hooks := map[gateAct]func(m *Shell){
		gaMessage:  func(m *Shell) { m.send = func(int, client.Post) (uint64, error) { return 0, nil } },
		gaCommand:  func(m *Shell) { m.sendCmd = func(int, client.Command) (uint64, error) { return 0, nil } },
		gaHelp:     func(m *Shell) { m.sendCmd = func(int, client.Command) (uint64, error) { return 0, nil } },
		gaNick:     func(m *Shell) { m.sendName = func(int, string) (uint64, error) { return 0, nil } },
		gaJoin:     func(m *Shell) { m.joinRoom = func(int, string) (uint64, error) { return 0, nil } },
		gaCreate:   func(m *Shell) { m.createRoom = func(int, client.NewRoom) (uint64, error) { return 0, nil } },
		gaLeave:    func(m *Shell) { m.leaveRoom = func(int, string) (uint64, error) { return 0, nil } },
		gaRename:   func(m *Shell) { m.updateRoom = func(int, string, client.RoomFields) (uint64, error) { return 0, nil } },
		gaInvite:   func(m *Shell) { m.writeMember = func(int, string, string, bool) (uint64, error) { return 0, nil } },
		gaMarkRead: func(m *Shell) { m.markHook = func(int, client.MarkAsk) bool { return true } },
		gaEditSave: func(m *Shell) {
			m.editSave = func(int, store.Message, string, *[]string) (uint64, error) { return 0, nil }
		},
		gaDeleteSave: func(m *Shell) {
			m.deleteSave = func(int, store.Message) (uint64, error) { return 0, nil }
		},
		gaMoveSave: func(m *Shell) {
			m.moveSave = func(int, store.Message, string) (uint64, error) { return 0, nil }
		},
		gaStatus: func(m *Shell) { m.setStatus = func(int, string) bool { return true } },
		gaMute:   func(m *Shell) { m.setMute = func(int, string, client.Mute) bool { return true } },
		gaPause:  func(m *Shell) { m.setMute = func(int, string, client.Mute) bool { return true } },
		gaRetryPost: func(m *Shell) {
			m.retrySend = func(int, uint64, client.RetryFor) bool { return true }
		},
	}
	// These ask no hook: the state alone decides, or the session itself.
	stateOnly := map[gateAct]bool{gaCommandList: true, gaListRooms: true}
	for a := gateAct(0); a < gateActs; a++ {
		set, ok := hooks[a]
		switch {
		case stateOnly[a]:
			if !(&Shell{}).gateStub(a) {
				t.Errorf("action %d: not decided from the state alone", a)
			}
			continue
		case !ok:
			if (&Shell{}).gateStub(a) {
				t.Errorf("action %d: stubbed with no hook set", a)
			}
			continue
		}
		bare, hooked := &Shell{}, &Shell{}
		set(hooked)
		srv := &server{state: client.Idle}
		if g := gateStateOf(srv, bare.gateStub(a)); g != gsNotConnected {
			t.Errorf("action %d with no hook: %s, want not connected", a, g)
		}
		if g := gateStateOf(srv, hooked.gateStub(a)); g != gsConnecting {
			t.Errorf("action %d with its hook: %s, want connecting", a, g)
		}
	}
}

// An edit saved after the session ended saves nothing: no EditMessage,
// and the status bar says `<server> is not signed in: nothing saved`
// (fix-session-state-gate; the edit save is a write in the table). Before
// the edit save asked the table, it went to the ended session.
func TestEditSaveAfterSessionEnds(t *testing.T) {
	for _, st := range endedStates {
		t.Run(st.String(), func(t *testing.T) {
			m, _, l := editShell(Options{}, 100, 30)
			editOnAda(m)
			if !m.editing() {
				t.Fatalf("not editing")
			}
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			keys(m, typed(" more")...)
			keys(m, "enter")
			if len(l.calls) != 0 {
				t.Errorf("saved after %s: %+v", st, l.calls)
			}
			want := m.servers[0].name().String() + " is not signed in: nothing saved"
			if got := noticeText(m); got != "! "+want {
				t.Errorf("notice %q, want %q", got, "! "+want)
			}
		})
	}
}

// An edit saved between connections is queued, as a write is
// (fix-session-state-gate).
func TestEditSaveBetweenConnections(t *testing.T) {
	for _, st := range []client.State{client.Backoff, client.Connecting} {
		t.Run(st.String(), func(t *testing.T) {
			m, _, l := editShell(Options{}, 100, 30)
			editOnAda(m)
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			keys(m, typed(" more")...)
			keys(m, "enter")
			if len(l.calls) != 1 {
				t.Errorf("edit saved in %s: %+v", st, l.calls)
			}
			if n := noticeText(m); n != "" {
				t.Errorf("edit saved in %s said %q", st, n)
			}
		})
	}
}
