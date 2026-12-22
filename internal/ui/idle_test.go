package ui

import (
	"context"
	"os/exec"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// handing is one call of Shell.setIdle.
type handing struct {
	i              int
	at             time.Time
	idle, focusOut bool
}

// hookIdle records what m hands server 0's session.
func hookIdle(m *Shell) *[]handing {
	var got []handing
	m.setIdle = func(i int, at time.Time, idle, focusOut bool) {
		if i == 0 {
			got = append(got, handing{i, at, idle, focusOut})
		}
	}
	return &got
}

// idleTicked moves the clock past idle_after and lets the tick come.
func idleTicked(m *Shell, now *time.Time) {
	*now = now.Add(m.idleAfter())
	feed(m, attendTick{at: m.tickAt})
}

// §4.5.3, M3.9a: each kind of input ends idle, once; a FocusIn without a
// FocusOut before it is no input.
func TestIdleEnds(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  tea.Msg
	}{
		{"key", key("x")},
		{"paste", tea.PasteMsg{Content: "x"}},
		{"click", tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft}},
		{"wheel", tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelUp}},
		{"focus back", tea.FocusMsg{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			m, _ := unreadShell(t, 100, 24, 3, 1, &now)
			got := hookIdle(m)
			if tc.name == "focus back" {
				feed(m, tea.BlurMsg{})
			}
			idleTicked(m, &now)
			if h := (*got)[len(*got)-1]; !h.idle {
				t.Fatalf("not idle: %+v", *got)
			}
			n := len(*got)
			now = now.Add(time.Second)
			feed(m, tc.msg)
			feed(m, tc.msg)
			if len(*got) != n+1 {
				t.Fatalf("handed %+v", (*got)[n:])
			}
			if h := (*got)[n]; h.idle || h.focusOut || !h.at.Equal(now) {
				t.Errorf("handed %+v, want input at %v", h, now)
			}
		})
	}
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 1, &now)
	got := hookIdle(m)
	idleTicked(m, &now)
	n := len(*got)
	feed(m, tea.FocusMsg{})
	if len(*got) != n {
		t.Errorf("a FocusIn without a FocusOut handed %+v", (*got)[n:])
	}
}

// B1: a key while attended wakes no session; idle and focus changes do,
// and a session that is new is handed the state.
func TestIdleWakesOnChange(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 1, &now)
	got := hookIdle(m)
	m.servers[0].idle = nil // not handed anything yet
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	if len(*got) != 1 {
		t.Fatalf("first handover: %+v", *got)
	}
	for range 3 {
		now = now.Add(time.Second)
		keys(m, "x")
	}
	if len(*got) != 1 {
		t.Errorf("keys woke the session: %+v", (*got)[1:])
	}
	feed(m, tea.BlurMsg{})
	if len(*got) != 2 || !(*got)[1].focusOut || (*got)[1].idle || !(*got)[1].at.Equal(now) {
		t.Errorf("focus out: %+v", *got)
	}
	idleTicked(m, &now)
	if len(*got) != 3 || !(*got)[2].idle {
		t.Errorf("idle: %+v", *got)
	}
	// A session that is new.
	m.servers[0].session = &client.Session{}
	feed(m, attendTick{})
	if len(*got) != 4 {
		t.Errorf("a new session: %+v", *got)
	}
}

// idleLive is a shell with a real session on a server with status, signed
// in, and its connection; its editor takes d of fake time.
func idleLive(t *testing.T, d time.Duration) (*Shell, *fakeserver.Server, *fakeserver.Conn) {
	t.Helper()
	fs := fakeserver.StartMem(t)
	s, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
	if err != nil {
		t.Fatal(err)
	}
	_, o := samplePrefs()
	o = reloadable(func() PrefsReload { return PrefsReload{Opts: o, Same: true} })
	m := NewShell([]Server{{Address: fs.URL, Session: s}}, o)
	m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { time.Sleep(d); return fn(nil) }
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = s.Run(ctx) }()
	go func() {
		for range s.Events() {
		}
	}()
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	return m, fs, idleAccept(t, fs)
}

func idleAccept(t *testing.T, fs *fakeserver.Server) *fakeserver.Conn {
	t.Helper()
	c := fs.Accept()
	c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["status"]}`)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
	synctest.Wait()
	return c
}

// wantIdle takes the status request whose params are want; "" for none.
func wantIdle(t *testing.T, c *fakeserver.Conn, want string) string {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake("status", "")
	switch {
	case want == "" && ok:
		t.Fatalf("unexpected %s", f.Raw)
	case want != "" && (!ok || string(f.Params) != want):
		t.Fatalf("status %q, want %s", f.Raw, want)
	}
	return f.ID
}

// M3.9a B5: an editor open past idle_after sends nothing, also over a
// reconnect, a tick, a focus loss and a server's event; its return sends
// idle: false only where the server was told idle; what was owed before
// still goes.
func TestN107_EditorReturnAndIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, fs, c := idleLive(t, 30*time.Minute) // past idle_after, 15m here
		cmd := keys(m, "f2", "e")
		if cmd == nil {
			t.Fatal("no editor")
		}
		// The editor is open: what reaches the UI before its return.
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		time.Sleep(m.idleAfter() + time.Minute)
		feed(m, attendTick{at: m.tickAt}, tea.BlurMsg{}, serverMsg{0, client.StateChanged{State: client.Live}})
		wantIdle(t, c, "")
		c.Close()
		c = idleAccept(t, fs)
		wantIdle(t, c, "")
		feed(m, <-done)
		wantIdle(t, c, "")
		if m.focusOut || !m.attended() {
			t.Error("the return did not end the loss of focus")
		}
		// Told idle before the key that opens the editor: idle: false goes.
		time.Sleep(m.idleAfter())
		feed(m, attendTick{at: m.tickAt})
		id := wantIdle(t, c, `{"idle":900}`)
		c.Reply(id, `{}`)
		synctest.Wait()
		keys(m, "esc")
		id = wantIdle(t, c, `{"idle":false}`)
		c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"x","data":{"retry_after":5}}}`)
		synctest.Wait()
		cmd = keys(m, "f2", "e")
		go func() { done <- cmd() }()
		time.Sleep(6 * time.Second)
		id = wantIdle(t, c, `{"idle":false}`) // owed before it opened
		c.Reply(id, `{}`)
		feed(m, <-done)
		wantIdle(t, c, "")
	})
}

// M3.9a B12: a sign-in inside the UI longer than idle_after, signed in or
// failed: no server is told idle, the bar does not say idle after it, and
// no room is read until a key.
func TestSignInReturnIsInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  SignInOutcome
	}{
		{"signed in", SignInOutcome{User: ada()}},
		{"failed", SignInOutcome{Reason: "refused"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := signedOutShell(t, tc.out)
			now := paneNow
			m.now = func() time.Time { return now }
			got := hookIdle(m)
			var reads []store.LogID
			m.readHook = func(_ int, _ string, id store.LogID, _ uint64) { reads = append(reads, id) }
			cmd := keys(m, "enter")
			if cmd == nil {
				t.Fatal("no sign-in")
			}
			n := len(*got)
			now = now.Add(2 * defaultIdleAfter)
			feed(m, attendTick{at: m.tickAt}, tea.BlurMsg{})
			if len(*got) != n {
				t.Fatalf("handed while signing in: %+v", (*got)[n:])
			}
			reads = nil
			finish(t, m, cmd)
			if slices.ContainsFunc(*got, func(h handing) bool { return h.idle }) {
				t.Errorf("told idle: %+v", *got)
			}
			if a := m.away(); a != "" || m.focusOut {
				t.Errorf("away %q after the return", a)
			}
			if m.chosen || m.inView() || len(reads) != 0 {
				t.Errorf("a room is read on the return: chosen %v, reads %v", m.chosen, reads)
			}
		})
	}
}

// M3.9a B5: a fast double `e` queues two editor runs. The first one's
// return can be handled before the second takes the terminal, which stops
// the event loop; once the second exits, a tick or a server's event can be
// handled before its return. Nothing is handed over until that return. A
// return without a start (as tests feed) leaves nothing behind that lets a
// later editor through.
func TestIdleWaitsForEachEditor(t *testing.T) {
	_, o := samplePrefs()
	o = reloadable(func() PrefsReload { return PrefsReload{Opts: o, Same: true} })
	m := NewShell([]Server{{Address: "wss://chat.example/ws"}}, o)
	now := paneNow
	m.now = func() time.Time { return now }
	m.exec = func(_ *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(nil) }
	}
	got := hookIdle(m)
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24}, prefsEditedMsg{start: now})
	first := keys(m, "f2", "e")
	second := keys(m, "e")
	if first == nil || second == nil {
		t.Fatal("not two editor runs")
	}
	n := len(*got)
	if n == 0 {
		t.Fatal("nothing handed over before the editor")
	}
	idleTicked(m, &now)
	feed(m, first())
	idleTicked(m, &now)
	if len(*got) != n {
		t.Fatalf("handed over before the second editor's return: %+v", (*got)[n:])
	}
	feed(m, second())
	if !m.attended() || len(*got) != n {
		t.Errorf("the last return: attended %v, handed %+v", m.attended(), (*got)[n:])
	}
	// Nothing is stuck: idle is handed over again.
	idleTicked(m, &now)
	if len(*got) != n+1 || !(*got)[n].idle {
		t.Errorf("idle after both returns: %+v", (*got)[n:])
	}
}
