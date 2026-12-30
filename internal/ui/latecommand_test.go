package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// A late answer of a command with a room that d or e ended (brief
// docs/briefs/fix-late-command-answer.md).

// nextTakes sends /topic-x in #general as key, with a ~private notice while
// it is written, ends it with the server's result, and reports whether the
// notice went under its log entry. The notice always shows in the room.
func nextTakes(t *testing.T, m *Shell, key uint64) bool {
	t.Helper()
	before := len(m.paneOf(m.cur).notices)
	e := command(key, "/topic-x", client.Sending)
	m.noteCommand(0, key, e.Command, true)
	feed(m, outboxOf(written(e, m.clock())), privateTo("general", "a notice"), doneMsg(done(e, nil)), outboxOf())
	if n := len(m.paneOf(m.cur).notices); n != before+1 {
		t.Errorf("%d notices in the room, want %d", n, before+1)
	}
	got := cmdEntries(m)
	i := len(got) - 1
	linked := got[i] == "  | a notice"
	if linked {
		i--
	}
	if got[i] != "#general › /topic-x" {
		t.Fatalf("log %q: want /topic-x last", got)
	}
	return linked
}

// N145: d or e on a command with a write open on this connection frees the
// room's queue while its answer may still come: a notice while the room's
// next command is written is not that command's answer. Once the server
// answered that one, the link is back. One written only on an earlier
// connection (unconfirmed, expired) holds nothing: no answer comes on this
// one.
func TestN145_NoLinkToNextAfterDiscard(t *testing.T) {
	stalled := func(m *Shell) client.OutboxEntry {
		return stalledAt(command(101, "/kick @bob", client.Sending), m.clock())
	}
	expired := func(m *Shell) client.OutboxEntry {
		e := written(command(101, "/kick @bob", client.Failed), m.clock())
		e.Failure, e.MayBePosted = &client.Failure{Cause: client.Expired}, true
		return e
	}
	invalid := func(m *Shell) client.OutboxEntry {
		e := expired(m)
		e.Failure, e.OpenWrite = &client.Failure{Cause: client.InvalidReply}, true
		return e
	}
	queued := func(*Shell) client.OutboxEntry { return command(101, "/kick @bob", client.Queued) }
	unconfirmed := func(m *Shell) client.OutboxEntry {
		return written(command(101, "/kick @bob", client.Unconfirmed), m.clock())
	}
	for _, tc := range []struct {
		name, key string
		entry     func(*Shell) client.OutboxEntry
		sent      bool // written since the row was drawn
		linked    bool // no hold
	}{
		{"d stalled", "d", stalled, false, false},
		{"d unconfirmed", "d", unconfirmed, false, true},
		{"d expired", "d", expired, false, true},
		{"e expired", "e", expired, false, true},
		{"d answer not understood", "d", invalid, false, false},
		{"e answer not understood", "e", invalid, false, false},
		{"d queued, being written", "d", queued, true, false},
		{"e queued, being written", "e", queued, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			sendLine(m, 101, "/kick @bob")
			feed(m, outboxOf(tc.entry(m)))
			if tc.sent {
				s.states = map[uint64]client.EntryState{101: client.Sending}
			}
			keys(m, "up", tc.key)
			if !slices.Equal(s.discards, []uint64{101}) {
				t.Fatalf("discards %v, want the /kick's", s.discards)
			}
			feed(m, outboxOf())
			if got := nextTakes(t, m, 102); got != tc.linked {
				t.Errorf("the notice is under the next command: %v, want %v: %q", got, tc.linked, cmdEntries(m))
			}
			if !nextTakes(t, m, 103) {
				t.Errorf("no link once the server answered: %q", cmdEntries(m))
			}
		})
	}
}

// N145: only the server's answer to a command sent after the discarded one
// ends the hold: not the end of an older one, in an event in flight at the
// d, nor of one never written (the client's own error).
func TestN145_DiscardHoldKept(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  uint64
		err  *proto.Error
	}{
		{"an older one's result", 100, nil},
		{"never written", 102, &proto.Error{Message: client.ErrNoCommands}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			sendLine(m, 101, "/kick @bob")
			keys(m, "up", "d")
			if !slices.Equal(s.discards, []uint64{101}) {
				t.Fatalf("discards %v, want the /kick's", s.discards)
			}
			feed(m, doneMsg(done(command(tc.key, "/other", client.Sending), tc.err)), outboxOf())
			if nextTakes(t, m, 103) {
				t.Errorf("the late notice is under the next command: %q", cmdEntries(m))
			}
		})
	}
}

// cmdIn sends text as key in room, written and with no answer.
func cmdIn(m *Shell, key uint64, room, text string) client.OutboxEntry {
	e := command(key, text, client.Sending)
	e.Command.RoomID = room
	m.noteCommand(0, key, e.Command, true)
	feed(m, outboxOf(written(e, m.clock())))
	return e
}

// linksIn sends /topic-x in room as key, with a ~private notice while it
// is written, ends it with the server's result, and reports whether the
// notice went under its log entry.
func linksIn(t *testing.T, m *Shell, key uint64, room string) bool {
	t.Helper()
	e := cmdIn(m, key, room, "/topic-x")
	text := fmt.Sprintf("answer %d", key)
	feed(m, privateTo(room, text), doneMsg(done(e, nil)), outboxOf())
	got := cmdEntries(m)
	return len(got) > 0 && got[len(got)-1] == "  | "+text
}

// discardKick sends /kick @bob in #general as key and ends it with d.
func discardKick(t *testing.T, m *Shell, s *outbox, key uint64) {
	t.Helper()
	sendLine(m, key, "/kick @bob")
	keys(m, "up", "d")
	if !slices.Contains(s.discards, key) {
		t.Fatalf("discards %v, want %d", s.discards, key)
	}
	feed(m, outboxOf())
	keys(m, "esc") // out of the selection, so that up finds the next row
}

// N145: a notice held back in a room that is not in the sidebar is an
// entry of its own in the server's log.
func TestN145_HeldNoticeOfAGoneRoom(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	cmdIn(m, 101, "gone", "/kick @bob")
	m.goTo(m.postRoom(0, "gone")) // where its row shows
	keys(m, "up", "d")
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Fatalf("discards %v", s.discards)
	}
	feed(m, outboxOf())
	if linksIn(t, m, 102, "gone") {
		t.Errorf("linked: %q", cmdEntries(m))
	}
	if !slices.ContainsFunc(logTexts(m, 0), func(l string) bool { return strings.Contains(l, "~private: answer 102") }) {
		t.Errorf("no entry of its own: %q", logTexts(m, 0))
	}
}

// N145: d or e on a command whose answer cannot still come (never written,
// or each write answered retry_after, also when it is marked as one that
// may have run) sets no hold, and leaves one that is on as it is.
func TestN145_NoHoldWithoutAWrite(t *testing.T) {
	queued := func(m *Shell) client.OutboxEntry { return command(102, "/kick @carol", client.Queued) }
	refused := func(m *Shell) client.OutboxEntry {
		e := written(command(102, "/kick @carol", client.Failed), m.clock())
		e.Failure = &client.Failure{Cause: client.RateLimited, Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "slow down"}}
		return e
	}
	marked := func(m *Shell) client.OutboxEntry {
		e := written(command(102, "/kick @carol", client.Queued), m.clock())
		e.MayBePosted = true
		return e
	}
	for _, tc := range []struct {
		name, key string
		entry     func(*Shell) client.OutboxEntry
	}{
		{"d never written", "d", queued},
		{"e never written", "e", queued},
		{"d marked, no write open", "d", marked},
		{"d refused", "d", refused},
		{"e refused", "e", refused},
	} {
		for _, held := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, held %v", tc.name, held), func(t *testing.T) {
				m, s := outShell(Options{}, 100, 30)
				if held {
					discardKick(t, m, s, 101)
				}
				e := tc.entry(m)
				m.noteCommand(0, e.Key, e.Command, true)
				feed(m, outboxOf(e))
				keys(m, "up", tc.key)
				if !slices.Contains(s.discards, 102) {
					t.Fatalf("discards %v", s.discards)
				}
				feed(m, outboxOf())
				m.draft = nil
				if got := linksIn(t, m, 103, "general"); got == held {
					t.Errorf("linked %v with held %v: %q", got, held, cmdEntries(m))
				}
			})
		}
	}
}

// N145: a hold is for one room: another room's command, and one with no
// room, take their notices; a roomless command's hold leaves a room's be.
func TestN145_HoldIsOneRooms(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	discardKick(t, m, s, 101)
	if !linksIn(t, m, 102, "ops") {
		t.Errorf("#ops not linked: %q", cmdEntries(m))
	}
	if !linksIn(t, m, 103, "") {
		t.Errorf("roomless not linked: %q", cmdEntries(m))
	}
	// Another account named on the same connection: the hold stays.
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "ada"}, Previous: m.servers[0].acct.id}})
	if linksIn(t, m, 104, "general") {
		t.Errorf("the hold went with the account: %q", cmdEntries(m))
	}

	m, _ = outShell(Options{}, 100, 30)
	m.servers[0].roomlessHeld = true
	if !linksIn(t, m, 105, "general") {
		t.Errorf("#general not linked under roomlessHeld: %q", cmdEntries(m))
	}
}

// N145: d and e on a command queued again by a retry_after to one of two
// writes (a retry of a stalled one) hold too: the other is open.
func TestN145_HoldAfterQueuedAgain(t *testing.T) {
	for _, key := range []string{"d", "e"} {
		t.Run(key, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			sendLine(m, 101, "/kick @bob")
			e := command(101, "/kick @bob", client.Queued)
			e.MayBePosted, e.OpenWrite = true, true
			feed(m, outboxOf(e))
			keys(m, "up", key)
			if !slices.Equal(s.discards, []uint64{101}) {
				t.Fatalf("discards %v", s.discards)
			}
			feed(m, outboxOf())
			if linksIn(t, m, 102, "general") {
				t.Errorf("linked: %q", cmdEntries(m))
			}
		})
	}
}

// N145: d on a second written command moves the hold to that one: the
// result of a command between the two, in an event in flight at the d,
// does not end it; the result of one after both does.
func TestN145_HoldMovesToTheNewest(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	discardKick(t, m, s, 101)
	discardKick(t, m, s, 103)
	feed(m, doneMsg(done(command(102, "/other", client.Sending), nil)), outboxOf())
	if linksIn(t, m, 104, "general") {
		t.Errorf("the hold stayed on the first: %q", cmdEntries(m))
	}
	if !linksIn(t, m, 105, "general") {
		t.Errorf("no link once the server answered: %q", cmdEntries(m))
	}
}

// N145: the end of the connection ends the hold, as a late answer comes on
// that connection only (A.1); a relist on it does not.
func TestN145_ConnectionEndEndsHold(t *testing.T) {
	for _, tc := range []struct {
		state  client.State
		linked bool
	}{{client.Backoff, true}, {client.SignedOut, true}, {client.Listing, false}} {
		t.Run(tc.state.String(), func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			discardKick(t, m, s, 101)
			feed(m, serverMsg{0, client.StateChanged{State: tc.state}}, serverMsg{0, client.StateChanged{State: client.Live}})
			if got := linksIn(t, m, 102, "general"); got != tc.linked {
				t.Errorf("linked %v, want %v: %q", got, tc.linked, cmdEntries(m))
			}
		})
	}
}

// N145: a sign-in whose session takes the outbox over (client.Session.Adopt)
// ends both holds: it is a new connection
// (TestStalledStateGoesWithTheOutbox has the sign-ins that drop the
// outbox).
func TestN145_NoHoldAfterATakeover(t *testing.T) {
	m, s, _ := localShell(true)
	discardKick(t, m, s, 2)
	srv := &m.servers[0]
	srv.roomlessHeld = true
	srv.session = ended(t, srv.addr)
	next, err := client.New(client.Config{Address: srv.addr})
	if err != nil {
		t.Fatal(err)
	}
	m.connect(0, Server{Address: srv.addr, Session: next})
	if srv.session != next || strings.Contains(noteText(m), "could not be kept") {
		t.Fatalf("not taken over: bar %q", noteText(m))
	}
	if !linksIn(t, m, 3, "general") || !linksIn(t, m, 4, "") {
		t.Errorf("held after the takeover: %q", cmdEntries(m))
	}
}

// N145: d on the row of a command whose room is gone, shown in another
// room, holds the command's room and not that one.
func TestN145_HoldIsTheCommandsRoom(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	cmdIn(m, 101, "gone", "/kick @bob")
	m.goTo(m.postRoom(0, "gone"))
	if m.cur.id == "gone" || m.cur.id == "" {
		t.Fatalf("the row shows in %v", m.cur)
	}
	keys(m, "up", "d")
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Fatalf("discards %v", s.discards)
	}
	feed(m, outboxOf())
	if !linksIn(t, m, 102, m.cur.id) {
		t.Errorf("the room it showed in is held: %q", cmdEntries(m))
	}
	if linksIn(t, m, 103, "gone") {
		t.Errorf("its own room is not held: %q", cmdEntries(m))
	}
}

// N145: only a command's end ends the hold: not the next command going
// back to queued by retry_after, nor failing with a reply of no known
// shape. Its result, after a retry, does.
func TestN145_HoldKeptByRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(*Shell, *client.OutboxEntry)
	}{
		{"retry_after", func(m *Shell, e *client.OutboxEntry) {
			e.State, e.RetryAt, e.OpenWrite = client.Queued, m.clock(), false
		}},
		{"no known shape", func(_ *Shell, e *client.OutboxEntry) {
			e.State, e.Failure, e.MayBePosted = client.Failed, &client.Failure{Cause: client.InvalidReply}, true
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			discardKick(t, m, s, 101)
			e := cmdIn(m, 102, "general", "/topic-x")
			again := written(e, m.clock())
			tc.end(m, &again)
			feed(m, outboxOf(again), outboxOf(written(e, m.clock())), privateTo("general", "a late answer"))
			feed(m, doneMsg(done(e, nil)), outboxOf())
			if slices.Contains(cmdEntries(m), "  | a late answer") {
				t.Errorf("linked: %q", cmdEntries(m))
			}
			if !linksIn(t, m, 103, "general") {
				t.Errorf("the result did not end the hold: %q", cmdEntries(m))
			}
		})
	}
}

// N113: a command or post answered retry_after while an earlier write of
// it has no answer (MayBePosted) says that it may have run: in its row once
// the wait is over, and at d and e. The wait's own words, and those of the
// third retry_after, stay as they are.
func TestN113_MarkedByRetryAfterWords(t *testing.T) {
	for _, tc := range []struct {
		name, did string
		entry     client.OutboxEntry
	}{
		{"command", "run", command(101, "/kick @bob", client.Queued)},
		{"post", "been posted", post(101, "rolling back", client.Queued)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.entry
			e.MayBePosted, e.OpenWrite = true, true
			shell := func(e client.OutboxEntry) *Shell {
				m, _ := outShell(Options{}, 100, 30)
				e.Written = m.clock()
				feed(m, outboxOf(e))
				return m
			}
			row := func(e client.OutboxEntry) string {
				m := shell(e)
				return m.outRowOf(0, m.postsAt(m.cur)[0], m.clock()).words
			}
			if got, want := row(e), "queued — it may have "+tc.did+" already"; got != want {
				t.Errorf("queued: %q, want %q", got, want)
			}
			w := e
			m := shell(w)
			w.RetryAt = m.clock().Add(5 * time.Second)
			if got, want := row(w), "rate limited — sending again in 5s"; got != want {
				t.Errorf("in the wait: %q, want %q", got, want)
			}
			f := w
			f.State, f.Failure = client.Failed, &client.Failure{Cause: client.RateLimited, Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "slow"}}
			if got, want := row(f), "failed: rate limited three times in a row"; got != want {
				t.Errorf("the third: %q, want %q", got, want)
			}
			for _, e := range []client.OutboxEntry{e, w, f} {
				for key, want := range map[string]string{
					"d": "discarded; it may have " + tc.did,
					"e": "it may have " + tc.did + ": check the room before sending it again",
				} {
					m := shell(e)
					keys(m, "up", key)
					if got := noteText(m); got != want {
						t.Errorf("%s on %v: %q, want %q", key, e.State, got, want)
					}
				}
			}
		})
	}
}
