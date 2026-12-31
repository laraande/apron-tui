package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Server commands in the UI (slice M3.1b2; docs/DESIGN.md §5.4, §8.7).

// command is an outbox entry of #general for a command.
func command(key uint64, text string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodCommand, Command: client.Command{RoomID: "general", Text: text}, State: st}
}

// done is a command's end: its result, or err.
func done(e client.OutboxEntry, err *proto.Error) client.CommandDone {
	return client.CommandDone{Key: e.Key, Command: e.Command, Err: err}
}

func doneMsg(d ...client.CommandDone) serverMsg {
	return serverMsg{0, client.OutboxChanged{Commands: d}}
}

// C3 (B2): a queued command is in the input history, the draft clears, it
// counts in `N unsent`, and quitting asks about it as about a post.
func TestCommandQueuedLikeAPost(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	keys(m, typed("/kick @bob spamming")...)
	keys(m, "enter")
	if len(m.draft) != 0 || !slices.Equal(s.cmdTexts(), []string{"/kick @bob spamming"}) || !slices.Equal(m.historyHere(), []string{"/kick @bob spamming"}) {
		t.Fatalf("draft %q, commands %q, history %q", string(m.draft), s.cmdTexts(), m.historyHere())
	}
	feed(m, outboxOf(command(101, "/kick @bob spamming", client.Queued)))
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
		t.Errorf("bar %q", bar)
	}
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit || !strings.Contains(m.confirm.question, "quit and drop 1 unsent") {
		t.Errorf("quit question %+v", m.confirm)
	}
}

// C4 (B3): the waiting row of a command has a post's states, its failures
// are failed rows with a retry, d and e, and the words that say posted say run.
func TestCommandRowStates(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m, _ := outShell(Options{}, 100, 30)
	held := command(2, "/kick @carol", client.Queued)
	held.Held = true
	maybe := command(3, "/kick @dan", client.Queued)
	maybe.MayBePosted = true
	expired := command(4, "/kick @eve", client.Failed)
	expired.Failure, expired.MayBePosted = &client.Failure{Cause: client.Expired}, true
	gone := command(7, "/kick @hal", client.Failed)
	gone.Failure, gone.MayBePosted = &client.Failure{Cause: client.NoCommands}, true
	stalled := written(command(5, "/kick @fay", client.Sending), now)
	stalled.Stalled = true
	feed(m, outboxOf(withHolder(held)...))
	for _, tc := range []struct {
		e      client.OutboxEntry
		words  string
		retry  bool
		edit   bool
		attend bool
	}{
		{command(1, "/kick @bob", client.Queued), "queued", false, true, false},
		{held, "waiting for the message above", true, true, false},
		{maybe, "queued" + " — it may have run already", false, true, false},
		{expired, "may not have been sent: no answer before the connection dropped", true, true, true},
		{gone, "failed: this server has no commands now; it may have run already", true, true, true},
		{stalled, "no reply yet", true, false, true},
		{written(command(6, "/kick @gus", client.Sending), now), "sending…", false, false, false},
	} {
		o := m.outRowOf(0, tc.e, now)
		if !strings.Contains(o.words, strings.TrimPrefix(tc.words, "queued")) || o.retry != tc.retry || o.edit != tc.edit || o.attention != tc.attend {
			t.Errorf("%q: words %q, retry %v, edit %v, attention %v", tc.e.Command.Text, o.words, o.retry, o.edit, o.attention)
		}
	}
}

// C4 (B3, B9): the words of a discard and of e say run for a command.
func TestCommandDiscardAndEditWords(t *testing.T) {
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		keyEd string // "d" or "e"
		want  string // "e written": set below, from the session's state
	}{
		{"d written", written(command(1, "/kick @bob", client.Sending), time.Now()), "d", "discarded; it may still run"},
		{"d maybe", func() client.OutboxEntry {
			e := command(1, "/kick @bob", client.Failed)
			e.Failure, e.MayBePosted = &client.Failure{Cause: client.Expired}, true
			return e
		}(), "d", "discarded; it may have run"},
		{"e maybe", func() client.OutboxEntry {
			e := command(1, "/kick @bob", client.Failed)
			e.Failure, e.MayBePosted = &client.Failure{Cause: client.InvalidReply}, true
			return e
		}(), "e", "it may have run: check the room before sending it again"},
		{"e written", func() client.OutboxEntry {
			e := command(1, "/kick @bob", client.Failed)
			e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Message: "no"}}
			return e
		}(), "e", "back in the input; it may still run: check the room before sending it again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			feed(m, outboxOf(tc.e))
			if tc.name == "e written" {
				s.states = map[uint64]client.EntryState{1: client.Sending} // written since the row was drawn
			}
			keys(m, "up", tc.keyEd)
			if m.notice == nil || m.notice.text.String() != tc.want {
				t.Errorf("notice %+v, want %q", m.notice, tc.want)
			}
		})
	}
}

// C5 (B3): e on a failed command row puts the line back as typed, its
// slash not doubled and its line breaks kept; Enter retries.
func TestCommandEditAndRetry(t *testing.T) {
	e := command(1, "/kick @bob\nspamming", client.Failed)
	e.Failure = &client.Failure{Cause: client.Expired}
	m, s := outShell(Options{}, 100, 30)
	feed(m, outboxOf(e))
	keys(m, "up", "enter")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("retries %v", s.retries)
	}
	keys(m, "e")
	if string(m.draft) != "/kick @bob\nspamming" || m.top() != modeInput || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("draft %q, stack %s, discards %v", string(m.draft), badges(m), s.discards)
	}
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/kick @bob\nspamming"}) {
		t.Errorf("sent again as %q", s.cmdTexts())
	}
}

// C6 (B4, N144): a command keeps its line breaks and loses the spaces and
// line breaks at its end.
func TestN144_CommandKeepsLineBreaks(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	m.draft = []rune("/motd  a\n\nb  \n \n")
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/motd  a\n\nb"}) {
		t.Errorf("sent %q", s.cmdTexts())
	}
	// A local command stays one line (b1).
	m.draft = []rune("/mouse\nx")
	keys(m, "enter")
	if len(s.cmds) != 1 || m.notice == nil || m.notice.text.String() != "/mouse takes one line" {
		t.Errorf("/mouse with a line break: commands %q, notice %+v", s.cmdTexts(), m.notice)
	}
}

// C7 (B5): on its result the row becomes a dim echo of every line, placed
// after the newest message the room had when the command was queued, so
// what came while it waited shows under it.
func TestCommandEchoPlacement(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := command(101, "/kick @bob\nspamming", client.Queued)
	m.draft = []rune("/kick @bob\nspamming")
	keys(m, "enter")
	feed(m, outboxOf(e))
	if !strings.Contains(plainScreen(m), "┆ /kick @bob") {
		t.Errorf("the waiting row:\n%s", plainScreen(m))
	}
	// A newer message came while it waited.
	v := viewOf(rec{id: at(4, 14, 21), from: "ada", name: "Ada", text: "deploy is done; anyone seeing errors?"},
		rec{id: at(4, 14, 25), from: "bob", name: "Bob", text: "all quiet on #ops"},
		rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "bob was kicked"})
	v.RoomID = m.cur.id
	feed(m, serverMsg{0, v}, doneMsg(done(e, nil)), outboxOf())
	s := plainScreen(m)
	if m.servers[0].outbox != nil || strings.Contains(s, "queued") {
		t.Errorf("the row stays:\n%s", s)
	}
	i, j, k := strings.Index(s, "all quiet on #ops"), strings.Index(s, "› /kick @bob"), strings.Index(s, "bob was kicked")
	if !(i >= 0 && j > i && k > j) || !strings.Contains(s, "  spamming") {
		t.Errorf("the echo is not between the messages (%d, %d, %d):\n%s", i, j, k, s)
	}
}

// Goldens (B3, B5, B6): the waiting row, the echo, and the echo with an
// error, in colors and in ASCII.
func TestCommandGolden(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	waiting := command(1, "/kick @bob spamming", client.Queued)
	long := command(2, "/motd first line\nsecond line", client.Queued)
	failed := command(3, "/kick @carol", client.Failed)
	failed.Failure, failed.MayBePosted = &client.Failure{Cause: client.Expired}, true
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		ev   []tea.Msg
	}{
		{"waiting", Options{}, 100, 30, []tea.Msg{outboxOf(waiting, long)}},
		{"waitingASCII", Options{ASCII: true, NoColor: true}, 72, 24, []tea.Msg{outboxOf(waiting, long)}},
		{"failed", Options{}, 100, 30, []tea.Msg{outboxOf(written(failed, now))}},
		{"echo", Options{}, 100, 30, []tea.Msg{outboxOf(waiting, long), doneMsg(done(waiting, nil), done(long, nil)), outboxOf()}},
		{"echoASCII", Options{ASCII: true, NoColor: true}, 72, 24, []tea.Msg{outboxOf(waiting, long), doneMsg(done(waiting, nil), done(long, nil)), outboxOf()}},
		{"error", Options{}, 100, 30, []tea.Msg{outboxOf(waiting), doneMsg(done(waiting, &proto.Error{Code: proto.CodeDenied, Message: "Only moderators can kick"})), outboxOf()}},
		{"error44", Options{}, 44, 26, []tea.Msg{outboxOf(waiting), doneMsg(done(waiting, &proto.Error{Code: proto.CodeDenied, Message: "Only moderators can kick"})), outboxOf()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(tc.o, tc.w, tc.h)
			feed(m, tc.ev...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C8 (B6): an error result ends the entry with no failed row; its
// message follows the echo's last line; with the input empty the line goes
// back into it, with a draft there it is left as it is.
func TestCommandErrorOnEcho(t *testing.T) {
	denied := &proto.Error{Code: proto.CodeDenied, Message: "Only moderators can kick"}
	e := command(1, "/kick @bob spamming", client.Queued)
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(e), doneMsg(done(e, denied)), outboxOf())
	if s := plainScreen(m); !strings.Contains(s, "› /kick @bob spamming — Only moderators can kick") || strings.Contains(s, "failed") {
		t.Errorf("screen:\n%s", s)
	}
	if string(m.draft) != "/kick @bob spamming" {
		t.Errorf("draft %q", string(m.draft))
	}
	m, _ = outShell(Options{}, 100, 30)
	keys(m, typed("typing")...)
	feed(m, outboxOf(e), doneMsg(done(e, denied)), outboxOf())
	if string(m.draft) != "typing" {
		t.Errorf("a draft there: %q", string(m.draft))
	}
	// fix/failed-post-resent: a command another user wrote, refused after
	// the connection changed user, keeps its echo and error, but its line
	// does not go into this user's input, where Enter would run it as them.
	m, _ = outShell(Options{}, 100, 30)
	other := done(e, denied)
	other.OtherUser = true
	feed(m, outboxOf(e), doneMsg(other), outboxOf())
	if s := plainScreen(m); !strings.Contains(s, "› /kick @bob spamming — Only moderators can kick") {
		t.Errorf("another user's, screen:\n%s", s)
	}
	if len(m.draft) != 0 {
		t.Errorf("another user's: draft %q, want empty", string(m.draft))
	}
	// A success leaves the input alone.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(e), doneMsg(done(e, nil)), outboxOf())
	if len(m.draft) != 0 {
		t.Errorf("after a result: draft %q", string(m.draft))
	}
}

// C9 (B6, B9, S-M11): a server's error message on the echo and in the
// status bar is sanitized, and a marker after it is drawn.
func TestCommandErrorHostile(t *testing.T) {
	run := func(p string) (echo, bar string) {
		e := command(1, "/kick @bob", client.Queued)
		m, _ := outShell(Options{}, 100, 30)
		feed(m, outboxOf(e), doneMsg(done(e, &proto.Error{Code: proto.CodeDenied, Message: p})), outboxOf())
		echo = screen(m)
		// No room: the bar.
		m, _ = outShell(Options{}, 100, 30)
		m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
		r := client.CommandDone{Key: 2, Command: client.Command{Text: "/kick @bob"}, Err: &proto.Error{Code: proto.CodeDenied, Message: p}}
		feed(m, doneMsg(r))
		bar = m.status(100).styled(false, true)
		return echo, bar
	}
	plainEcho, plainBar := run("plain END")
	echo, bar := run(hostile.All + "END")
	hostile.Check(t, "echo", echo, hostile.Styles(plainEcho))
	hostile.Check(t, "bar", bar, hostile.Styles(plainBar))
	for where, s := range map[string]string{"echo": echo, "bar": bar} {
		if !strings.Contains(ansi.Strip(s), "END") {
			t.Errorf("%s: marker lost: %q", where, ansi.Strip(s))
		}
	}
}

// C10 (B7): without the command capability a would-be command says so,
// nothing is sent, the draft is kept and not saved; // sends a message.
func TestCommandWithoutCapability(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history"}}}})
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	if m.notice == nil || m.notice.text.String() != "this server has no commands (// sends it as a message)" || m.notice.st != stWarn {
		t.Errorf("notice %+v", m.notice)
	}
	if string(m.draft) != "/kick @bob" || len(s.cmds) != 0 || len(s.posts) != 0 || len(m.historyHere()) != 0 {
		t.Errorf("draft %q, commands %q, posts %q, history %q", string(m.draft), s.cmdTexts(), s.texts(), m.historyHere())
	}
	keys(m, "home")
	m.draft = []rune("//kick @bob")
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"/kick @bob"}) {
		t.Errorf("// sent %q", s.texts())
	}
}

// C11 (B8): a command typed before any server frame is queued; the client
// ends it as an error when its connection lacks commands, and its echo
// says so. (/help is the exception: see TestCommandHelpWithoutSessionOrFrame.)
func TestCommandCapabilityUnknownThenMissing(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	m.servers[0].hasCommand, m.servers[0].hasCommandKnown = false, false
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/kick @bob"}) {
		t.Fatalf("not queued: %q", s.cmdTexts())
	}
	e := command(101, "/kick @bob", client.Queued)
	feed(m, outboxOf(e), doneMsg(done(e, &proto.Error{Message: client.ErrNoCommands})), outboxOf())
	if p := plainScreen(m); !strings.Contains(p, "› /kick @bob — this server has no commands") {
		t.Errorf("screen:\n%s", p)
	}
}

// B1 (the user's answer, 2026-12-16): /help with no session on the current
// server, or before its server frame, opens the local help overlay as
// without command: saved, the draft cleared, nothing queued, no warning.
func TestCommandHelpWithoutSessionOrFrame(t *testing.T) {
	for _, tc := range []string{"no frame", "no session"} {
		t.Run(tc, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			if tc == "no frame" {
				m.servers[0].hasCommand, m.servers[0].hasCommandKnown = false, false
			} else {
				m.sendCmd = nil
				m.servers[0].session = nil
			}
			keys(m, typed("/help")...)
			keys(m, "enter")
			if len(s.cmds) != 0 || m.top() != modeHelp || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/help"}) {
				t.Errorf("stack %s, commands %q, draft %q, history %q", badges(m), s.cmdTexts(), string(m.draft), m.historyHere())
			}
			if m.notice != nil && strings.Contains(m.notice.text.String(), "not signed in") {
				t.Errorf("notice %+v", m.notice)
			}
		})
	}
}

// Found by the re-check: /help with words after it goes the way of any
// command unless the server is known to have no commands (B10): signed
// out it says the server is not signed in, before the server frame it is
// queued (B8); only without command does it say it takes nothing after it.
func TestCommandHelpWordsEachState(t *testing.T) {
	for _, tc := range []struct {
		state, notice string
		queued        bool
	}{
		{"no frame", "", true},
		{"no session", "is not signed in: nothing sent", false},
		{"no command", "/help takes nothing after it", false},
	} {
		t.Run(tc.state, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			switch tc.state {
			case "no frame":
				m.servers[0].hasCommand, m.servers[0].hasCommandKnown = false, false
			case "no session":
				m.sendCmd = nil
				m.servers[0].session = nil
			case "no command":
				m.servers[0].hasCommand, m.servers[0].hasCommandKnown = false, true
			}
			keys(m, typed("/help kick")...)
			keys(m, "enter")
			if got := len(s.cmds) == 1 && s.cmds[0].Text == "/help kick"; got != tc.queued {
				t.Errorf("commands %q", s.cmdTexts())
			}
			if m.top() == modeHelp {
				t.Errorf("the help opened")
			}
			if tc.notice != "" && (m.notice == nil || !strings.Contains(m.notice.text.String(), tc.notice)) {
				t.Errorf("notice %+v, want %q", m.notice, tc.notice)
			}
		})
	}
}

// C12 (B9): a command with no room goes without room_id, has no row or
// echo, and the status bar shows it, its result and its error; its failure
// says its words and discards it.
func TestCommandWithoutRoom(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""} // a server with no room
	m.servers[1].hasCommand, m.servers[1].hasCommandKnown = true, true
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	if len(s.cmds) != 1 || s.cmds[0].RoomID != "" || s.cmdSrv[0] != 1 {
		t.Fatalf("commands %+v to %v", s.cmds, s.cmdSrv)
	}
	if m.notice == nil || m.notice.text.String() != "› /kick @bob" || m.notice.st != stPlain {
		t.Errorf("waiting: %+v", m.notice)
	}
	e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, Command: client.Command{Text: "/kick @bob"}, State: client.Queued}
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{e}}})
	if n := len(m.postsAt(m.cur)); n != 0 {
		t.Errorf("a row: %d", n)
	}
	if bar := linePlain(m.status(100)); !strings.Contains(bar, "1 unsent") {
		t.Errorf("count: %q", bar)
	}
	feed(m, serverMsg{1, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: e.Command}}}})
	if m.notice == nil || m.notice.text.String() != "› /kick @bob" || m.notice.st != stPlain {
		t.Errorf("result: %+v", m.notice)
	}
	feed(m, serverMsg{1, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: e.Command, Err: &proto.Error{Message: "Only moderators can kick"}}}}})
	if m.notice == nil || m.notice.text.String() != "› /kick @bob — Only moderators can kick" || m.notice.st != stWarn {
		t.Errorf("error: %+v", m.notice)
	}
	// A failure: its words, and the entry is discarded.
	f := e
	f.State, f.Failure = client.Failed, &client.Failure{Cause: client.Expired}
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{f}}})
	want := "/kick @bob failed: may not have been sent: no answer before the connection dropped; it is in the input history"
	if m.notice == nil || m.notice.text.String() != want || m.notice.st != stWarn {
		t.Errorf("failure: %+v", m.notice)
	}
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Errorf("discards %v", s.discards)
	}
	// Discarded: it no longer counts, and quitting asks nothing about it
	// (found by the code review).
	if n, _, _, _ := m.unsent(); n != 0 || len(m.servers[1].outbox) != 0 {
		t.Errorf("after the failure: %d unsent, outbox %+v", n, m.servers[1].outbox)
	}
}

// C13 (B10): /help with the capability goes to the server, and on its
// result the local /keys line follows; with words after it, as typed.
// Without the capability it opens the help overlay, saved to the history.
func TestCommandHelp(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	keys(m, typed("/help")...)
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/help"}) || m.top() != modeInput {
		t.Fatalf("commands %q, stack %s", s.cmdTexts(), badges(m))
	}
	e := command(101, "/help", client.Queued)
	feed(m, outboxOf(e), doneMsg(done(e, nil)), outboxOf())
	p := plainScreen(m)
	if !strings.Contains(p, "› /help") || !strings.Contains(p, helpKeysLine) || strings.Index(p, helpKeysLine) < strings.Index(p, "› /help") {
		t.Errorf("screen:\n%s", p)
	}
	keys(m, typed("/help kick")...)
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/help", "/help kick"}) {
		t.Errorf("/help kick: %q", s.cmdTexts())
	}

	m, s = outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"rooms"}}}})
	keys(m, typed("/help")...)
	keys(m, "enter")
	if len(s.cmds) != 0 || m.top() != modeHelp || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/help"}) {
		t.Errorf("without commands: stack %s, commands %q, draft %q, history %q", badges(m), s.cmdTexts(), string(m.draft), m.historyHere())
	}
	keys(m, "esc")
	keys(m, typed("/help kick")...)
	keys(m, "enter")
	if m.notice == nil || m.notice.text.String() != "/help takes nothing after it" || string(m.draft) != "/help kick" || len(s.cmds) != 0 {
		t.Errorf("/help kick without commands: %+v, draft %q", m.notice, string(m.draft))
	}
}

// C14 (B11): /keys opens the help overlay and /quit acts as Ctrl+C,
// neither sent; words after them are refused, the draft kept.
func TestCommandKeysAndQuit(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	keys(m, typed("/keys")...)
	keys(m, "enter")
	if m.top() != modeHelp || len(m.draft) != 0 || len(s.cmds) != 0 || !slices.Equal(m.historyHere(), []string{"/keys"}) {
		t.Errorf("/keys: stack %s, draft %q, commands %q", badges(m), string(m.draft), s.cmdTexts())
	}
	keys(m, "esc")
	keys(m, typed("/quit")...)
	cmd := keys(m, "enter")
	if cmd == nil || len(s.cmds) != 0 || len(m.draft) != 0 {
		t.Errorf("/quit: cmd %v, draft %q", cmd, string(m.draft))
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Errorf("/quit with nothing unsent did not quit: %T", cmd())
	}
	// With entries waiting it asks first.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "waits", client.Queued)))
	keys(m, typed("/quit")...)
	keys(m, "enter")
	if m.confirm == nil || !m.confirm.quit {
		t.Errorf("/quit with an unsent post: %+v", m.confirm)
	}
	for _, w := range []string{"/keys", "/quit"} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(w + " now")
		keys(m, "enter")
		if m.notice == nil || m.notice.text.String() != w+" takes nothing after it" || string(m.draft) != w+" now" || len(s.cmds) != 0 || m.top() != modeInput {
			t.Errorf("%s now: %+v, draft %q", w, m.notice, string(m.draft))
		}
		m.draft = []rune(w + "\nx")
		keys(m, "enter")
		if m.notice == nil || m.notice.text.String() != w+" takes one line" {
			t.Errorf("%s\\nx: %+v", w, m.notice)
		}
	}
}

// C16 (B13): /notify is kept back until M4: never sent, the draft kept and
// not saved, a line break inside does not change that. (/upload runs here
// since slice M4.2a4: upload_test.go.)
func TestCommandKeptBackUntilM4(t *testing.T) {
	for _, line := range []string{"/notify on", "/notify", "/notify\nx", "/notify\n"} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(line)
		keys(m, "enter")
		w := strings.Fields(line)[0]
		if m.notice == nil || m.notice.text.String() != w+" comes with M4" || m.notice.st != stWarn || string(m.draft) != line ||
			len(s.cmds) != 0 || len(s.posts) != 0 || len(m.historyHere()) != 0 {
			t.Errorf("%q: notice %+v, draft %q, commands %q", line, m.notice, string(m.draft), s.cmdTexts())
		}
	}
}

// C17 (B14): the names that become local in later slices go as a command
// (/leave became local in slice M3.1d2: leave_test.go; /join in slice
// M3.1d3: join_test.go).
func TestCommandLaterNamesGoToServer(t *testing.T) {
	for _, w := range []string{"/members", "/server title x"} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(w)
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{w}) || len(m.draft) != 0 {
			t.Errorf("%q: commands %q, draft %q", w, s.cmdTexts(), string(m.draft))
		}
	}
}

// C15 (slice M3.2a1, B8): /invite and /remove go to a server whose frame
// lacks rooms as a command (slice M3.2a4, B2, N116: with rooms they are
// local, TestN116_InviteRemoveLocal), and the client's room writes change
// nothing here.
func TestRoomCommandsGoToServer(t *testing.T) {
	for _, w := range []string{"/invite @bob", "/remove @bob"} {
		m, s := outShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", "history", "command")
		m.draft = []rune(w)
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{w}) || len(m.draft) != 0 {
			t.Errorf("%q: commands %q, draft %q", w, s.cmdTexts(), string(m.draft))
		}
	}
}

// C18 (B15): the help lists the commands that run here.
func TestHelpListsLocalCommands(t *testing.T) {
	var cmds []string
	for _, g := range helpGroups() {
		if g.title != "Commands" {
			continue
		}
		for _, e := range g.entries {
			for _, b := range e.keys {
				cmds = append(cmds, b.key)
			}
		}
	}
	for _, w := range []string{"/keys", "/help", "/quit", "/read", "/set return", "/mouse", "/reconnect", "/add-server", "/log"} {
		if !slices.Contains(cmds, w) {
			t.Errorf("%s is not listed: %q", w, cmds)
		}
	}
	for _, w := range []string{"/nick", "/mute", "/unmute", "/status", "/join", "/create", "/create-private", "/thread", "/leave", "/rename", "/topic", "/invite", "/remove"} {
		if !slices.Contains(cmds, w) {
			t.Errorf("%s is not listed (M3.1b3, B12; M3.1d2, B9): %q", w, cmds)
		}
	}
	for _, w := range []string{"/members", "/server"} {
		if slices.Contains(cmds, w) {
			t.Errorf("%s is listed, and goes to the server", w)
		}
	}
}

// C19 (B16): a ~private answer shows in its room as a notice of the room,
// as today's notices do, and is not stored.
func TestCommandAnswerIsANotice(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, typed("/help")...)
	keys(m, "enter") // its echo's place is taken here (B5)
	e := command(101, "/help", client.Queued)
	feed(m, outboxOf(e), serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private", Name: proto.Some("Only you")},
		Body: &proto.Body{Text: proto.Some("- /kick @user: remove someone")}}}}, doneMsg(done(e, nil)), outboxOf())
	p := plainScreen(m)
	i, j := strings.Index(p, "› /help"), strings.Index(p, "remove someone")
	if i < 0 || j < i {
		t.Fatalf("want the answer under the echo:\n%s", p)
	}
	if len(m.paneOf(m.cur).notices) != 1 {
		t.Errorf("notices %d", len(m.paneOf(m.cur).notices))
	}
}

// echoLines breaks an echo and its error to the pane's width: no row is
// wider than w but a lone cluster wider than it, at any width from the
// smallest, with wide runes, words longer than the width and a long error.
func TestEchoLinesProperty(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	parts := []string{"a", "b", " ", "日", "本", "é", "/kick", "averylongwordthatneverfits", "\n"}
	r := rand.New(rand.NewPCG(3, 1))
	gen := func(n int) string {
		var b strings.Builder
		for range r.IntN(n) + 1 {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		return b.String()
	}
	clusters := func(s string) int {
		n := 0
		sanitize.Clusters(s, func(string, int) bool { n++; return true })
		return n
	}
	for range 2000 {
		text, err := "/"+gen(12), ""
		if r.IntN(2) == 0 {
			err = strings.ReplaceAll(gen(30), "\n", " ")
		}
		w := r.IntN(12) + 1
		it := &item{echo: &echoNote{text: text, err: err}}
		for _, row := range m.echoLines(it, w) {
			plain := ansi.Strip(row.styled(true, false))
			if rw := row.width(); rw > w && clusters(plain) != 1 {
				t.Fatalf("%q (%q) at %d: row %q is %d wide", text, err, w, plain, rw)
			}
		}
	}
}

// A command discarded or taken back with e leaves no note behind (found
// by the code review: the notes grew for a whole session).
func TestCommandNoteGoesWithItsRow(t *testing.T) {
	for _, k := range []string{"d", "e"} {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("/kick @bob")...)
		keys(m, "enter")
		if len(m.servers[0].cmds) != 1 {
			t.Fatalf("notes %v", m.servers[0].cmds)
		}
		e := command(101, "/kick @bob", client.Failed)
		e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Message: "no"}}
		feed(m, outboxOf(e))
		keys(m, "up", k)
		if len(m.servers[0].cmds) != 0 {
			t.Errorf("%s: notes left %v", k, m.servers[0].cmds)
		}
	}
}

// A command with no room typed before the user_id is known is not in the
// input history, and its failure does not say it is (found by the code
// review).
func TestCommandWithoutRoomUnsavedFailure(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
	m.servers[1].hasCommand, m.servers[1].hasCommandKnown = true, true
	m.servers[1].youID = ""
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	if h := m.historyHere(); len(h) != 0 {
		t.Fatalf("history %q", h)
	}
	e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, Command: client.Command{Text: "/kick @bob"}, State: client.Queued}
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{e}}})
	e.State, e.Failure = client.Failed, &client.Failure{Cause: client.Expired}
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{e}}})
	want := "/kick @bob failed: may not have been sent: no answer before the connection dropped"
	if m.notice == nil || m.notice.text.String() != want {
		t.Errorf("failure: %+v, want %q", m.notice, want)
	}
}

// A command with no room, written and dropped with no answer, that then
// meets a connection without the command capability says in the status
// bar that it may have run, and is discarded (N146; found by the re-check
// of the fixes: the room form's row was tested, not this one).
func TestN146_CommandWithoutRoomCapabilityGone(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m, s := outShell(Options{}, 100, 30)
	m.cur, m.draftAt = roomRef{1, ""}, roomRef{1, ""}
	m.servers[1].hasCommand, m.servers[1].hasCommandKnown = true, true
	m.servers[1].youID = "lars" // the history is kept
	keys(m, typed("/kick @bob")...)
	keys(m, "enter")
	if h := m.historyHere(); !slices.Equal(h, []string{"/kick @bob"}) {
		t.Fatalf("history %q", h)
	}
	e := written(client.OutboxEntry{Key: 101, Method: proto.MethodCommand, Command: client.Command{Text: "/kick @bob"}, State: client.Sending}, now)
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{e}}})
	e.State, e.MayBePosted, e.Failure = client.Failed, true, &client.Failure{Cause: client.NoCommands}
	feed(m, serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{e}}})
	want := "/kick @bob failed: this server has no commands now; it may have run already; it is in the input history"
	if m.notice == nil || m.notice.text.String() != want || m.notice.st != stWarn {
		t.Errorf("failure: %+v, want %q", m.notice, want)
	}
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Errorf("discards %v", s.discards)
	}
	if n, _, _, _ := m.unsent(); n != 0 || len(m.servers[1].outbox) != 0 {
		t.Errorf("after the failure: %d unsent, outbox %+v", n, m.servers[1].outbox)
	}
}
