package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The end of a rowless entry with no answer (brief
// docs/briefs/fix-stalled-command-no-row.md): a command with no room, a
// name write, a leave, a join, a create, a change of a room or an add or
// remove of someone, written and with no answer for client.StalledAfter,
// is dropped as a failure is: it has no row to retry or discard.

const stallWords = ": dropped, no reply in 30 s; the server may still do it"

// stalledAt is e written 30 s before now and marked as the client marks
// it at client.StalledAfter, with the server heard since its write (F8).
func stalledAt(e client.OutboxEntry, now time.Time) client.OutboxEntry {
	e = stalledUnheard(e, now)
	e.HeardSince = true
	return e
}

// stalledUnheard is stalledAt with nothing heard from the server since the
// write: the link may have died silently.
func stalledUnheard(e client.OutboxEntry, now time.Time) client.OutboxEntry {
	e.State, e.Written = client.Sending, now.Add(-client.StalledAfter)
	e.NoReply, e.Stalled, e.OpenWrite = true, true, true
	return e
}

// F8 (C14): a rowless entry stalled with nothing heard since its write is
// not dropped, said or logged: on a silently dead link it waits for the
// reconnect, to be sent again (N4). Once the server is heard it is.
func TestStalledUnheardNotDropped(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 402, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 402, c, true)
	feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledUnheard(e, m.clock())))
	if len(s.discards) != 0 || strings.Contains(noteText(m), "dropped") || len(cmdEntries(m)) != 0 {
		t.Fatalf("dropped unheard: discards %v, bar %q, log %q", s.discards, noteText(m), cmdEntries(m))
	}
	if n, _, _, _ := m.unsent(); n != 1 {
		t.Errorf("%d unsent, want 1", n)
	}
	feed(m, outboxOf(stalledAt(e, m.clock())))
	if !slices.Equal(s.discards, []uint64{402}) || noteText(m) != "/help"+stallWords+"; it is in the input history" {
		t.Errorf("once heard: discards %v, bar %q", s.discards, noteText(m))
	}
}

// F1, F2: a name write with no answer for 30 s leaves the outbox, the
// session's too, and the bar says so; it no longer counts as unsent.
func TestStalledNickDropped(t *testing.T) {
	m, s, _ := localShell(true)
	enterLine(m, "/nick Ada")
	e := nickEntry(201, "Ada", client.Sending)
	feed(m, outboxOf(written(e, m.clock())))
	if len(s.discards) != 0 {
		t.Fatalf("discarded before the stall: %v", s.discards)
	}
	feed(m, outboxOf(stalledAt(e, m.clock())))
	want := "/nick Ada" + stallWords + "; it is in the input history"
	if noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	if !slices.Equal(s.discards, []uint64{201}) {
		t.Errorf("discards %v", s.discards)
	}
	if n, _, _, _ := m.unsent(); n != 0 {
		t.Errorf("still %d unsent", n)
	}
}

// F1, F3: a command with no room gets its server-log entry, and a stall
// is said once: the same entry listed again before the session drops it
// is not discarded again.
func TestStalledRoomlessCommandDropped(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledAt(e, m.clock())))
	if want := "/help" + stallWords + "; it is in the input history"; noteText(m) != want || m.notice.st != stWarn {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
	want := []string{"(no room) › /help — dropped, no reply in 30 s"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	m.notice = nil
	feed(m, outboxOf(stalledAt(e, m.clock())))
	if !slices.Equal(s.discards, []uint64{401}) || m.notice != nil {
		t.Errorf("discards %v, bar %q", s.discards, noteText(m))
	}
	if n, _, _, _ := m.unsent(); n != 0 {
		t.Errorf("listed again: %d unsent", n)
	}
}

// F1: a stalled entry the session holds no more (its answer came as the
// stall's event was on its way) is not said or logged as dropped, and its
// end shows as usual when its event comes.
func TestStalledEntryAnsweredMeanwhile(t *testing.T) {
	t.Run("nick", func(t *testing.T) {
		m, s, _ := localShell(true)
		enterLine(m, "/nick Ada")
		e := nickEntry(201, "Ada", client.Sending)
		feed(m, outboxOf(written(e, m.clock())))
		s.gone = map[uint64]bool{201: true}
		m.notice = nil
		feed(m, outboxOf(stalledAt(e, m.clock())))
		if m.notice != nil && strings.Contains(noteText(m), "dropped") {
			t.Errorf("bar %q", noteText(m))
		}
		feed(m, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Got: "Ada", Named: true}}}})
		if want := "Example Chat: your name is Ada."; noteText(m) != want {
			t.Errorf("bar %q, want %q", noteText(m), want)
		}
	})
	t.Run("roomless", func(t *testing.T) {
		m, s := outShell(Options{}, 100, 30)
		c := client.Command{Text: "/help"}
		e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
		m.noteCommand(0, 401, c, true)
		feed(m, outboxOf(written(e, m.clock())), privateTo("", "the answer"))
		s.gone = map[uint64]bool{401: true}
		m.notice = nil
		feed(m, outboxOf(stalledAt(e, m.clock())))
		if m.notice != nil && strings.Contains(noteText(m), "dropped") {
			t.Errorf("bar %q", noteText(m))
		}
		feed(m, doneMsg(client.CommandDone{Key: 401, Command: c}), outboxOf())
		want := []string{"(no room) › /help", "  | the answer"}
		if got := cmdEntries(m); !slices.Equal(got, want) {
			t.Errorf("log %q, want %q", got, want)
		}
	})
}

// F1, F2: an unsaved line (no user_id yet) does not say the history.
func TestStalledUnsavedLine(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, false)
	feed(m, outboxOf(stalledAt(e, m.clock())))
	if want := "/help" + stallWords; noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}

// F1: every rowless kind is dropped at the stall, with the same words
// after its line.
func TestStalledRowlessKindsDropped(t *testing.T) {
	title := "vault"
	for _, tc := range []struct {
		name string
		e    client.OutboxEntry
	}{
		{"name", nickEntry(501, "Ada", client.Sending)},
		{"leave", leaveEntry(501, "general", client.Sending)},
		{"join", joinEntry(501, "lab", client.Sending)},
		{"create", createEntry(501, "vault", false, client.Sending)},
		{"change", changeEntry(501, "general", client.RoomFields{Title: &title}, client.Sending)},
		{"add", memberEntry(501, true, "bob", client.Sending)},
		{"remove", memberEntry(501, false, "bob", client.Sending)},
	} {
		m, s := outShell(Options{}, 100, 30)
		feed(m, outboxOf(written(tc.e, m.clock())), outboxOf(stalledAt(tc.e, m.clock())))
		if !strings.Contains(noteText(m), stallWords) || m.notice.st != stWarn {
			t.Errorf("%s: bar %q", tc.name, noteText(m))
		}
		if !slices.Equal(s.discards, []uint64{501}) || len(m.servers[0].outbox) != 0 {
			t.Errorf("%s: discards %v, outbox %v", tc.name, s.discards, m.servers[0].outbox)
		}
		if got := refusals(m); got != nil {
			t.Errorf("%s: a box for a dropped line: %q", tc.name, got)
		}
	}
}

// F4: a stalled join ends its follow, as its failure does.
func TestStalledJoinEndsFollow(t *testing.T) {
	m, _ := joinQueuedShell(t)
	feed(m, outboxOf(stalledAt(joinEntry(401, "lab", client.Sending), m.clock())))
	if m.jf != nil {
		t.Errorf("follow %+v", m.jf)
	}
	feed(m, roomsPut(0, labRoom))
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("view %v: the dropped join opened its room", m.cur)
	}
}

// F4: a stalled create ends its follow too.
func TestStalledCreateEndsFollow(t *testing.T) {
	m, _, _ := createQueued(t, "/create vault", false)
	feed(m, outboxOf(stalledAt(createEntry(501, "vault", false, client.Sending), m.clock())))
	if m.jf != nil {
		t.Errorf("follow %+v", m.jf)
	}
	feed(m, roomsPut(0, vaultRoom))
	if m.cur == (roomRef{0, "vault"}) {
		t.Errorf("view %v: the dropped create opened its room", m.cur)
	}
}

// F5 (N145): a roomless `~private` notice after the drop is no longer
// linked to the dropped command: it is not under its entry.
func TestN145_NoLinkAfterStallDrop(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())), privateTo("", "the answer"), outboxOf(stalledAt(e, m.clock())), privateTo("", "later"))
	want := []string{"(no room) › /help — dropped, no reply in 30 s", "  | the answer"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

// F6: an entry with a row (a post, a command with a room) keeps it at the
// stall, for a retry and d: `no reply yet`, nothing discarded.
func TestStalledRowEntriesKept(t *testing.T) {
	for _, e := range []client.OutboxEntry{
		post(1, "rolling back now", client.Sending),
		command(101, "/kick @bob", client.Sending),
	} {
		m, s := outShell(Options{}, 100, 30)
		feed(m, outboxOf(stalledAt(e, m.clock())))
		if len(s.discards) != 0 || len(m.servers[0].outbox) != 1 {
			t.Errorf("%s: discards %v, outbox %v", e.Method, s.discards, m.servers[0].outbox)
		}
		if rows := m.postsAt(m.cur); len(rows) != 1 || m.outRowOf(0, rows[0], m.clock()).words != "no reply yet" {
			t.Errorf("%s: rows %+v", e.Method, rows)
		}
	}
}

// F7 (N142): once the stalled name write is dropped, none waits: a /nick
// of the name already held says so, nothing sent.
func TestN142_NickAfterStallDrop(t *testing.T) {
	m, _, rec := localShell(true)
	enterLine(m, "/nick Ada")
	feed(m, outboxOf(stalledAt(nickEntry(201, "Ada", client.Sending), m.clock())))
	enterLine(m, "/nick Lars")
	if want := "your name on Example Chat is already Lars; nothing sent"; noteText(m) != want || len(rec.names) != 1 {
		t.Errorf("bar %q, want %q; names %q", noteText(m), want, rec.names)
	}
}

// N145: a roomless command dropped at its stall frees the roomless queue
// while its answer may still come. A roomless notice while the next
// roomless command is written is then no answer of that command's, but an
// entry of its own; once that command ends, the link is back.
func TestN145_NoLinkToNextAfterStallDrop(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	help := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: help, State: client.Sending}
	m.noteCommand(0, 401, help, true)
	feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledAt(e, m.clock())))
	x := client.Command{Text: "/status-x"}
	n := client.OutboxEntry{Key: 402, Method: proto.MethodCommand, Command: x, State: client.Sending}
	m.noteCommand(0, 402, x, true)
	feed(m, outboxOf(written(n, m.clock())), privateTo("", "help's late answer"),
		doneMsg(client.CommandDone{Key: 402, Command: x}), outboxOf())
	want := []string{"(no room) › /help — dropped, no reply in 30 s", "(no room) › /status-x"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	if !slices.ContainsFunc(logTexts(m, 0), func(l string) bool { return strings.Contains(l, "help's late answer") }) {
		t.Errorf("the late answer is no entry of its own: %q", logTexts(m, 0))
	}
	y := client.Command{Text: "/status-y"}
	o := client.OutboxEntry{Key: 403, Method: proto.MethodCommand, Command: y, State: client.Sending}
	m.noteCommand(0, 403, y, true)
	feed(m, outboxOf(written(o, m.clock())), privateTo("", "y's answer"),
		doneMsg(client.CommandDone{Key: 403, Command: y}), outboxOf())
	want = append(want, "(no room) › /status-y", "  | y's answer")
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

// N145: a roomless command that ends with a write still open on this
// connection may be answered late, as a dropped one may: it sets the hold,
// or keeps it, and so does one ended never written (the client's own
// error). The end of the connection ends the hold, and one that expired,
// written on an earlier connection, sets none and leaves one as it is.
func TestN145_HoldKeptAfterFailure(t *testing.T) {
	failed := func(m *Shell, key uint64, cause client.FailCause, open bool) {
		c := client.Command{Text: "/x"}
		e := client.OutboxEntry{Key: key, Method: proto.MethodCommand, Command: c, State: client.Sending}
		m.noteCommand(0, key, c, true)
		feed(m, outboxOf(written(e, m.clock())))
		e = written(e, m.clock())
		e.State, e.Failure, e.MayBePosted, e.OpenWrite = client.Failed, &client.Failure{Cause: cause}, true, open
		feed(m, outboxOf(e))
	}
	stalled := func(m *Shell) {
		c := client.Command{Text: "/help"}
		e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
		m.noteCommand(0, 401, c, true)
		feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledAt(e, m.clock())))
	}
	for _, tc := range []struct {
		name   string
		before func(*Shell)
		linked bool
	}{
		{"failed with a write open", func(m *Shell) { failed(m, 402, client.InvalidReply, true) }, false},
		{"rate limited with a write open", func(m *Shell) { failed(m, 402, client.RateLimited, true) }, false},
		{"expired", func(m *Shell) { failed(m, 402, client.Expired, false) }, true},
		{"expired after a drop", func(m *Shell) { stalled(m); failed(m, 402, client.Expired, false) }, false},
		{"the connection ended after a drop", func(m *Shell) {
			stalled(m)
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Live}})
		}, true},
		{"a relist after a drop", func(m *Shell) {
			stalled(m)
			feed(m, serverMsg{0, client.StateChanged{State: client.Listing}}, serverMsg{0, client.StateChanged{State: client.Live}})
		}, false},
		{"never written after a drop", func(m *Shell) {
			stalled(m)
			c := client.Command{Text: "/x"}
			m.noteCommand(0, 402, c, true)
			feed(m, doneMsg(client.CommandDone{Key: 402, Command: c, Err: &proto.Error{Message: client.ErrNoCommands}}), outboxOf())
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			tc.before(m)
			if got := linksIn(t, m, 403, ""); got != tc.linked {
				t.Errorf("linked to the next: %v, want %v: %q", got, tc.linked, cmdEntries(m))
			}
		})
	}
}

// N145: a written roomless command that fails with the server's answer
// (three retry_after, N113; or an error of the server's) can have no late
// answer: it sets no hold, and the next command's answer goes under its
// line.
func TestN145_NoHoldAfterServerAnswer(t *testing.T) {
	for _, tc := range []struct {
		name string
		fail client.Failure
	}{
		{"rate limited", client.Failure{Cause: client.RateLimited, Err: &proto.Error{Code: proto.CodeRetryAfter, Message: "slow down"}}},
		{"rejected", client.Failure{Cause: client.Rejected, Err: &proto.Error{Message: "no"}}},
	} {
		m, _ := outShell(Options{}, 100, 30)
		c := client.Command{Text: "/x"}
		e := client.OutboxEntry{Key: 402, Method: proto.MethodCommand, Command: c, State: client.Sending}
		m.noteCommand(0, 402, c, true)
		feed(m, outboxOf(written(e, m.clock())))
		w := written(e, m.clock())
		w.State, w.Failure, w.OpenWrite = client.Failed, &tc.fail, false
		feed(m, outboxOf(w))
		h := client.Command{Text: "/help"}
		o := client.OutboxEntry{Key: 403, Method: proto.MethodCommand, Command: h, State: client.Sending}
		m.noteCommand(0, 403, h, true)
		feed(m, outboxOf(written(o, m.clock())), privateTo("", "the answer"),
			doneMsg(client.CommandDone{Key: 403, Command: h}), outboxOf())
		if got := cmdEntries(m); !slices.Contains(got, "  | the answer") {
			t.Errorf("%s: answer not under its line: %q", tc.name, got)
		}
	}
}

// The shell's record of entries said and dropped, and N145's holds, go
// with the outbox they belong to when a sign-in drops it (signed in as
// another user, or a new session that cannot take it over): the new
// session numbers its keys from 1 again, so an old key would hide its
// entry's end, and no late answer of the old session's commands is linked
// (found by the second code review).
func TestStalledStateGoesWithTheOutbox(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, m *Shell)
	}{
		{"signed in as another user", func(t *testing.T, m *Shell) {
			s := &m.servers[0]
			s.session = ended(t, s.addr)
			next := ended(t, s.addr)
			m.dropOtherUsers(0, Server{Address: s.addr, Session: next}, SignInOutcome{User: ada()})
			s.session = next
		}},
		{"the outbox not taken over", func(t *testing.T, m *Shell) {
			s := &m.servers[0]
			s.session = ended(t, s.addr)
			next, err := client.New(client.Config{Address: s.addr})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := next.SetName("x"); err != nil {
				t.Fatal(err)
			}
			m.connect(0, Server{Address: s.addr, Session: next}) // Adopt after Send fails
			if !strings.Contains(noteText(m), "could not be kept") {
				t.Fatalf("Adopt did not fail: bar %q", noteText(m))
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := localShell(true)
			// The old session: a command of #general ended with d while
			// written, and a roomless command dropped at its stall,
			// listed again by an event in flight.
			discardKick(t, m, s, 2)
			c := client.Command{Text: "/help"}
			e := client.OutboxEntry{Key: 3, Method: proto.MethodCommand, Command: c, State: client.Sending}
			m.noteCommand(0, 3, c, true)
			feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledAt(e, m.clock())), outboxOf(stalledAt(e, m.clock())))
			tc.drop(t, m)
			m.notice, s.discards = nil, nil
			// The new session's key 3 is a name write that stalls.
			n := nickEntry(3, "Ada", client.Sending)
			feed(m, outboxOf(written(n, m.clock())), outboxOf(stalledAt(n, m.clock())))
			if !strings.Contains(noteText(m), "/nick Ada"+stallWords) || !slices.Equal(s.discards, []uint64{3}) {
				t.Errorf("bar %q, discards %v", noteText(m), s.discards)
			}
			// Its roomless command's answer goes under its line.
			h := client.Command{Text: "/status-y"}
			o := client.OutboxEntry{Key: 4, Method: proto.MethodCommand, Command: h, State: client.Sending}
			m.noteCommand(0, 4, h, true)
			feed(m, outboxOf(written(o, m.clock())), privateTo("", "the answer"),
				doneMsg(client.CommandDone{Key: 4, Command: h}), outboxOf())
			if got := cmdEntries(m); !slices.Contains(got, "  | the answer") {
				t.Errorf("answer not under its line: %q", got)
			}
			// And one of #general takes its notice.
			if !linksIn(t, m, 5, "general") {
				t.Errorf("#general still held: %q", cmdEntries(m))
			}
		})
	}
}
