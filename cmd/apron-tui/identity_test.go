package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Changes of identity (docs/DESIGN.md §5.7) and a server without a room
// list (§6.7, N6) in tail.

// N70: the same account under a new user_id: tail says so, and the saved
// positions move on under the new user_id.
func TestN70_TailCopiesPositionsToNewUserID(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}
	bob := `{"user_id":"bob"}`
	r := startTailWith(t, opts, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("1724803200000"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("1724803200042", "1724803200042", "general", bob, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	c.Notify("user", `{"you":{"user_id":"ada2","name":"Ada"},"old":{"user_id":"ada"}}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[`+generalAt("1724803200042")+`]}`)
	c.Notify("message", msg("1724803300000", "1724803300000", "general", bob, `,"body":{"text":"two"}`))
	waitFor(t, r.stdout, "two")
	waitCheckpoint(t, state, srv.URL, "default", "ada2", "general", "1724803300000")
	r.cancel()
	r.wait(t)
	for _, line := range []string{
		"tail: now signed in as Ada (@ada2)",
		"tail: the server changed this account's user id from @ada",
	} {
		if !strings.Contains(r.stderr.String(), line) {
			t.Errorf("stderr lacks %q:\n%s", line, r.stderr)
		}
	}
	if strings.Count(r.stderr.String(), "no saved position") != 1 {
		t.Errorf("start reported again for the new user_id:\n%s", r.stderr)
	}
	f := tailFile(t, state, srv.URL, "default")
	if !strings.Contains(f, `"ada2": {`) || !strings.Contains(f, `"checkpoint": "1724803300000"`) {
		t.Errorf("file:\n%s", f)
	}
}

// N71: the server removed the account: tail ends, and the account's saved
// positions go.
func TestN71_TailAccountRemoved(t *testing.T) {
	srv := fakeserver.Start(t)
	state := filepath.Join(t.TempDir(), "state")
	opts := tailOpts{stateDir: state, env: map[string]string{"APRON_TOKEN": "tok"}}
	r := startTailWith(t, opts, "--resume", srv.URL)
	c := srv.Accept()
	resumeSignIn(c, generalAt("1724803200000"))
	waitFor(t, r.stderr, "tail: live")
	c.Notify("message", msg("1724803200042", "1724803200042", "general", `{"user_id":"bob"}`, `,"body":{"text":"one"}`))
	waitFor(t, r.stdout, "one")
	c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`)
	if code := r.wait(t); code == 0 {
		t.Errorf("exit 0")
	}
	if !strings.Contains(r.stderr.String(), "your account was removed by the server") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
	if strings.Contains(r.stderr.String(), "reconnecting") {
		t.Errorf("reconnects:\n%s", r.stderr)
	}
	if f := tailFile(t, state, srv.URL, "default"); strings.Contains(f, `"ada"`) {
		t.Errorf("file:\n%s", f)
	}
}

// A change of identity of another account: tail says it is no longer
// signed in as the previous user_id.
func TestTailerIdentityChanged(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC}
	tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
	tl.event(client.IdentityChanged{You: proto.User{UserID: "bob\x1b[2J"}, Previous: "ada"})
	want := "tail: signed in as ada (@ada)\n" +
		"tail: now signed in as bob (@bob)\n" +
		"tail: no longer signed in as @ada\n"
	if eb.String() != want {
		t.Errorf("got\n%q\nwant\n%q", eb.String(), want)
	}
	if tl.user != "bob\x1b[2J" {
		t.Errorf("user %q", tl.user)
	}
}

// N6: after a reconnect to a server with history and without a room list,
// tail says the missed messages are not loaded.
func TestTailerReconnectNoRoomList(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC}
	tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Title: "X", Capabilities: []string{"history"}}})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.StateChanged{State: client.Backoff, Reason: "lost", Delay: 2 * time.Second})
	tl.event(client.StateChanged{State: client.Live})
	want := "tail: X (wss://x/)\n" +
		"tail: live at 09:00:00\n" +
		"tail: reconnecting in 2s at 09:00:00: lost\n" +
		"tail: live at 09:00:00\n" +
		"tail: this server has no room list; messages sent while disconnected are not loaded\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// N6: the rooms of a history page without room_id are not a full listing:
// a room missing from a later one is not reported as left. Found by the
// code review.
func TestTailerPartialListingNoLostRoom(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: "a"}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a"}}, Partial: true})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "b"}}, Partial: true})
	if want := "tail: printing #a\n"; eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// N71: with a stored account, tail says how to remove its dead token.
func TestTailerAccountRemovedHint(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, storedToken: true}
	tl.event(client.StateChanged{State: client.SignedOut, Reason: client.AccountRemovedReason, Err: client.ErrAccountRemoved})
	want := "tail: signed out at 09:00:00: your account was removed by the server\n" +
		"tail: to remove the stored account and this server's local state: apron-tui logout wss://x/\n"
	if eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
}

// N19: "no room list" at Live does not keep the listing that follows on
// the same connection from saying where the rooms start. Found by the
// spec review.
func TestTailerRoomsAfterNoRoomList(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC,
		res: &resumer{name: "default", c0: map[string]map[string]proto.LogID{"ada": {"a": 5}}, told: map[string]bool{}}}
	tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"history"}}})
	tl.event(client.SignedIn{You: proto.User{UserID: "ada"}})
	tl.event(client.StateChanged{State: client.Live})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a"}}, Partial: true})
	if strings.Contains(eb.String(), "resuming") {
		// N6: nothing recovers the probe's rooms.
		t.Errorf("resuming said for a probe's rooms:\n%s", eb.String())
	}
	tl.event(client.ServerChanged{Server: proto.Server{Apron: 11, Capabilities: []string{"rooms", "history"}}})
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a"}}})
	got := eb.String()
	for _, line := range []string{
		"tail: this server has no room list; --resume prints from now\n",
		"tail: resuming 1 room from the positions saved by --resume=default\n",
	} {
		if strings.Count(got, line) != 1 {
			t.Errorf("not once %q:\n%s", line, got)
		}
	}
}

// F18: a listing names every joined room, with and without a row. tail
// '#title' finds its room among all of them, and watches the one that has
// no row, so the session gives it a row, a recovery and --resume.
func TestTailerFindsRoomWithoutRowAndWatchesIt(t *testing.T) {
	var eb syncBuf
	at := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	var watched []string
	tl := &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: "deploys",
		watch: func(id string) { watched = append(watched, id) }}
	tl.event(client.RoomsListed{
		Joined: []client.Room{{ID: "a", Title: "general"}, {ID: "z9", Title: "deploys"}},
		NoRow:  []string{"z9"},
	})
	if want := "tail: printing #deploys (room id z9)\n"; eb.String() != want {
		t.Errorf("got\n%s\nwant\n%s", eb.String(), want)
	}
	if len(watched) != 1 || watched[0] != "z9" {
		t.Errorf("watched %v, want z9", watched)
	}
	// A room with a row is not watched.
	watched = nil
	tl = &tailer{e: out.New(&eb), addr: "wss://x/", titles: map[string]string{}, now: at, loc: time.UTC, want: "general",
		watch: func(id string) { watched = append(watched, id) }}
	tl.event(client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general"}, {ID: "z9", Title: "deploys"}}, NoRow: []string{"z9"}})
	if len(watched) != 0 {
		t.Errorf("watched %v, want none", watched)
	}
}
