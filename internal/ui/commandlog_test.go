package ui

import (
	"encoding/json/jsontext"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The command log (slice M3.1b4, brief docs/briefs/M3.1b4.md; docs/DESIGN.md
// §8.13): one entry per command that ended, with the answer under it.

// cmdEntries is server 0's log entries that are commands' or their answers'
// own lines: each entry's text, then its lines under it as `  | text`.
func cmdEntries(m *Shell) []string {
	var out []string
	for _, e := range m.servers[0].log.entries {
		if !strings.Contains(e.text.String(), m.glyphs().prompt[:len(m.glyphs().prompt)-1]) {
			continue
		}
		out = append(out, e.text.String())
		for _, u := range e.under {
			out = append(out, "  | "+u.text.String())
		}
	}
	return out
}

// sendLine types text and sends it as a command; the fake session names
// it key 100+n, and its outbox entry is written (Sending).
func sendLine(m *Shell, key uint64, text string) client.OutboxEntry {
	keys(m, typed(text)...)
	keys(m, "enter")
	e := command(key, text, client.Sending)
	feed(m, outboxOf(written(e, m.clock())))
	return e
}

func privateTo(room, text string) serverMsg {
	return serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: room, From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some(text)}}}}
}

// C1, C2, C3 (B1, B2): a result adds `<room> › <line>`, plain; an error
// adds ` — words`, warning style; several lines show as the first with the
// ellipsis; a command with no room is `(no room)`.
func TestCommandLogResultAndError(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e1 := sendLine(m, 101, "/kick @bob")
	feed(m, doneMsg(done(e1, nil)), outboxOf())
	e2 := sendLine(m, 102, "/kick @carol")
	feed(m, doneMsg(done(e2, &proto.Error{Code: proto.CodeDenied, Message: "Only moderators can kick"})), outboxOf())
	e3 := command(103, "/set a\nb", client.Sending)
	m.noteCommand(0, 103, e3.Command, true)
	feed(m, doneMsg(done(e3, nil)))
	e4 := client.OutboxEntry{Key: 104, Method: proto.MethodCommand, Command: client.Command{Text: "/kick @dan"}, State: client.Sending}
	m.noteCommand(0, 104, e4.Command, true)
	feed(m, doneMsg(done(e4, nil)))
	want := []string{"#general › /kick @bob", "#general › /kick @carol — Only moderators can kick",
		"#general › /set a…", "(no room) › /kick @dan"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log:\n%q\nwant\n%q", got, want)
	}
	es := m.servers[0].log.entries
	if es[len(es)-4].st != stPlain || es[len(es)-3].st != stWarn {
		t.Errorf("styles %v %v", es[len(es)-4].st, es[len(es)-3].st)
	}
	// B2: a command with no room whose error is B8's words.
	e5 := client.OutboxEntry{Key: 105, Method: proto.MethodCommand, Command: client.Command{Text: "/help"}}
	feed(m, doneMsg(done(e5, &proto.Error{Message: "this server has no commands"})))
	if got := cmdEntries(m); got[len(got)-1] != "(no room) › /help — this server has no commands" {
		t.Errorf("last %q", got[len(got)-1])
	}
}

// C1 (B1): the room is named as when the command was queued, and cut to
// 24 cells with the ellipsis.
func TestCommandLogRoomAtQueueTime(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := sendLine(m, 101, "/kick @bob")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "renamed", Tracked: true}}}})
	feed(m, doneMsg(done(e, nil)))
	if got := cmdEntries(m); !slices.Equal(got, []string{"#general › /kick @bob"}) {
		t.Errorf("log %q", got)
	}
	long := sanitize.Line("a-very-long-room-name-that-does-not-fit")
	for _, w := range []int{1, 2, 5, 24} {
		got := cutCells(long, w, "…")
		if got.Width() > w || (w > 1 && !strings.HasSuffix(got.String(), "…")) {
			t.Errorf("width %d: %q", w, got)
		}
	}
	if got := cutCells(sanitize.Line("日本語日本語日本語日本語日本語日本語"), 24, "…"); got.Width() > 24 {
		t.Errorf("wide: %q", got)
	}
	c := client.Command{RoomID: "averyveryverylongroomidthatdoesnotfit1", Text: "/help"}
	m.noteCommand(0, 9, c, true)
	feed(m, doneMsg(client.CommandDone{Key: 9, Command: c}))
	if got := cmdEntries(m); !strings.HasPrefix(got[len(got)-1], "averyveryverylongroomid… › ") {
		t.Errorf("long room: %q", got)
	}
}

// C4 (B2): d and e add their words, faint; the words are the status bar's.
func TestCommandLogDiscardAndEdit(t *testing.T) {
	for _, tc := range []struct {
		name, key, want string
		may             bool
		failed          bool
	}{
		{"d written", "d", "#general › /kick @bob — discarded; it may still run", false, false},
		{"d maybe", "d", "#general › /kick @bob — discarded; it may have run", true, true},
		{"d failed", "d", "#general › /kick @bob — discarded", false, true},
		{"e written", "e", "#general › /kick @bob — back in the input; it may still run", false, false},
		{"e maybe", "e", "#general › /kick @bob — back in the input; it may have run", true, true},
		{"e failed", "e", "#general › /kick @bob — back in the input", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := outShell(Options{}, 100, 30)
			sendLine(m, 101, "/kick @bob")
			e := command(101, "/kick @bob", client.Sending)
			if tc.failed {
				e.State, e.Failure, e.MayBePosted = client.Failed, &client.Failure{Cause: client.Rejected, Err: &proto.Error{Message: "no"}}, tc.may
				if tc.may {
					e.Failure = &client.Failure{Cause: client.Expired}
				}
				feed(m, outboxOf(e))
			} else {
				e = written(e, m.clock())
				if tc.key == "e" {
					// e is not offered on a written row: it was written since the row was drawn.
					e.State = client.Failed
					e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Message: "no"}}
					feed(m, outboxOf(e))
					s.states = map[uint64]client.EntryState{101: client.Sending}
				}
			}
			keys(m, "up", tc.key)
			got := cmdEntries(m)
			if !slices.Equal(got, []string{tc.want}) {
				t.Fatalf("log %q, want %q", got, tc.want)
			}
			if st := m.servers[0].log.entries[len(m.servers[0].log.entries)-1].st; st != stFaint {
				t.Errorf("style %v", st)
			}
			// A late result for the key is ignored: the note is gone.
			if _, ok := m.servers[0].cmds[101]; ok {
				t.Errorf("note kept")
			}
		})
	}
}

// C5, C6 (B2): a failed command with no room gets `failed:`; a failed row
// with a room has no entry until it ends, and a retry then a result adds one.
func TestCommandLogFailedRows(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	sendLine(m, 101, "/kick @bob")
	f := command(101, "/kick @bob", client.Failed)
	f.Failure = &client.Failure{Cause: client.Expired}
	f.MayBePosted = true
	feed(m, outboxOf(f))
	if got := cmdEntries(m); len(got) != 0 {
		t.Fatalf("a failed row has an entry: %q", got)
	}
	feed(m, outboxOf(command(101, "/kick @bob", client.Queued)), doneMsg(done(f, nil)), outboxOf())
	if got := cmdEntries(m); !slices.Equal(got, []string{"#general › /kick @bob"}) {
		t.Errorf("after R and a result: %q", got)
	}
	// No room: it fails and is removed at once.
	n := client.OutboxEntry{Key: 201, Method: proto.MethodCommand, Command: client.Command{Text: "/kick @carol"}, State: client.Queued}
	m.noteCommand(0, 201, n.Command, true)
	n.State, n.Failure = client.Failed, &client.Failure{Cause: client.Expired}
	feed(m, outboxOf(n))
	got := cmdEntries(m)
	if got[len(got)-1] != "(no room) › /kick @carol — failed: may not have been sent: no answer before the connection dropped" {
		t.Errorf("no room: %q", got)
	}
}

// C7 (B3, B4): a name write and a local command get no entry.
func TestCommandLogLocalCommandsGetNone(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	n := client.OutboxEntry{Key: 301, Method: proto.MethodMe, Name: "ada", State: client.Failed, Failure: &client.Failure{Cause: client.Expired}}
	m.servers[0].cmds = map[uint64]cmdNote{301: {name: true}}
	feed(m, outboxOf(n))
	keys(m, typed("/keys")...)
	keys(m, "enter", "esc")
	if got := cmdEntries(m); len(got) != 0 {
		t.Errorf("entries %q", got)
	}
	// /status, /mute and /unmute on their local paths (the s and m menus'
	// requests) get none.
	for _, line := range []string{"/status dnd", "/mute 5m", "/unmute"} {
		m, s, rec := localShell(true)
		enterLine(m, line)
		if len(s.cmds) != 0 || line != "/unmute" && len(rec.statuses)+len(rec.mutes) != 1 {
			t.Fatalf("%q not local: statuses %q, mutes %v", line, rec.statuses, rec.mutes)
		}
		if got := cmdEntries(m); len(got) != 0 {
			t.Errorf("%q: entries %q", line, got)
		}
	}
}

// C7 (B3): /status, /mute and /unmute that fall back to a command each get
// one entry; the `apron-tui keys:` line after /help gets none.
func TestCommandLogStatusFallbackAndHelp(t *testing.T) {
	for _, line := range []string{"/status dnd", "/mute 5m", "/unmute", "/help"} {
		m, s, _ := localShell(false)
		enterLine(m, line)
		if !slices.Equal(s.cmdTexts(), []string{line}) {
			t.Fatalf("%q: commands %q", line, s.cmdTexts())
		}
		e := command(101, line, client.Sending)
		feed(m, outboxOf(written(e, m.clock())), doneMsg(done(e, nil)), outboxOf())
		if got := cmdEntries(m); !slices.Equal(got, []string{"#general › " + line}) {
			t.Errorf("%q: entries %q", line, got)
		}
		for _, l := range logTexts(m, 0) {
			if strings.Contains(l, "apron-tui keys") {
				t.Errorf("%q: the keys line is logged: %q", line, l)
			}
		}
	}
}

// C8, C9 (B5): a ~private notice is linked while its command is written
// with no result; one before the write, after the result, from another
// sender, of another room or while a post is written is not. It still shows
// in its room.
func TestN145_PrivateNoticeWhileWritten(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	// Before the write: the command is queued.
	keys(m, typed("/help")...)
	keys(m, "enter")
	e := command(101, "/help", client.Queued)
	feed(m, outboxOf(e), privateTo("general", "before the write"))
	e = written(command(101, "/help", client.Sending), m.clock())
	feed(m, outboxOf(e),
		privateTo("general", "answer one"),
		serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{RoomID: "general",
			From: &proto.User{UserID: "~server"}, Body: &proto.Body{Text: proto.Some("from the server")}}}},
		privateTo("ops", "another room"))
	feed(m, doneMsg(done(e, nil)), outboxOf(), privateTo("general", "after the result"))
	if got := cmdEntries(m); !slices.Equal(got, []string{"#general › /help", "  | answer one"}) {
		t.Errorf("log %q", got)
	}
	if n := len(m.paneOf(m.cur).notices); n != 4 {
		t.Errorf("room notices %d, want the 4 for this room still in it", n)
	}
	// While a post is written: not linked. The command is shown as written
	// too, after the post, so that the post, the room's first written
	// entry, is what decides it.
	m2, _ := outShell(Options{}, 100, 30)
	keys(m2, typed("/help")...)
	keys(m2, "enter")
	h := written(command(101, "/help", client.Sending), m2.clock())
	feed(m2, outboxOf(written(post(50, "hello", client.Sending), m2.clock()), h), privateTo("general", "while a post"))
	feed(m2, doneMsg(done(h, nil)), outboxOf())
	if got := cmdEntries(m2); !slices.Equal(got, []string{"#general › /help"}) {
		t.Errorf("post case: %q", got)
	}
}

// C10 (B6): the first 3 lines show under the line, then the count with
// the room; two notices count together.
func TestCommandLogAnswerLines(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := sendLine(m, 101, "/help")
	feed(m, privateTo("general", "one\ntwo"), privateTo("general", "three\nfour\nfive"))
	feed(m, doneMsg(done(e, nil)), outboxOf())
	want := []string{"#general › /help", "  | one", "  | two", "  | three", "  | … 2 more lines in #general"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q", got)
	}
	m, _ = outShell(Options{}, 100, 30)
	e = sendLine(m, 101, "/help")
	feed(m, privateTo("general", "a\nb\nc\nd\n\n"))
	feed(m, doneMsg(done(e, nil)), outboxOf())
	if got := cmdEntries(m); got[len(got)-1] != "  | … 1 more line in #general" {
		t.Errorf("one more: %q", got)
	}
	// It shows in the panel under the line, wrapped and indented.
	keys(m, "f3")
	p := panelText(m)
	i, j := strings.Index(p, "#general › /help"), strings.Index(p, "… 1 more line in #general")
	if i < 0 || j < i {
		t.Errorf("panel:\n%s", p)
	}
}

// C11 (B7): a linked notice with no room is no entry of its own, shows
// under its command's line with no room in the count, and in the status
// bar.
func TestN145_RoomlessAnswerUnderItsLine(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())), privateTo("", "1\n2\n3\n4\n5"))
	if bar := statusBar(m); !strings.Contains(bar, "~private: 1 2 3 4 5") {
		t.Errorf("bar %q", bar)
	}
	feed(m, doneMsg(client.CommandDone{Key: 401, Command: c}), outboxOf())
	want := []string{"(no room) › /help", "  | 1", "  | 2", "  | 3", "  | … 2 more lines"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q", got)
	}
	for _, l := range logTexts(m, 0) {
		if strings.Contains(l, "~private") {
			t.Errorf("an entry of its own: %q", l)
		}
	}
	// With no command written, a roomless notice is an entry of its own (N89).
	feed(m, privateTo("", "alone"))
	if got := logTexts(m, 0); !strings.HasSuffix(got[len(got)-1], "~private: alone") {
		t.Errorf("alone: %q", got[len(got)-1])
	}
}

// C12 (B8): the line and its answer are one entry of the ring: dropped
// together.
func TestCommandLogOneEntryOfTheRing(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := sendLine(m, 101, "/help")
	feed(m, privateTo("general", "a\nb"), doneMsg(done(e, nil)), outboxOf())
	before := len(m.servers[0].log.entries)
	last := m.servers[0].log.entries[before-1]
	if len(last.under) != 2 {
		t.Fatalf("under %d", len(last.under))
	}
	for range logMax {
		m.logLine(0, "filler", stPlain)
	}
	if got := cmdEntries(m); len(got) != 0 {
		t.Errorf("after %d more entries: %q", logMax, got)
	}
}

// C13 (B8): a server that answers with many long notices adds a bounded
// amount: 3 lines, a count, and no note grows.
func TestCommandLogAnswerBounded(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := sendLine(m, 101, "/help")
	long := strings.Repeat("word ", 100000)
	for range 50 {
		feed(m, privateTo("general", long+"\nsecond\nthird\nfourth\nfifth"))
	}
	n := m.servers[0].cmds[101].answer
	if len(n.lines) != answerLines || n.more != 50*5-answerLines {
		t.Fatalf("kept %d lines, %d more", len(n.lines), n.more)
	}
	for _, l := range n.lines {
		if l.Width() > sanitize.MaxLineWidth {
			t.Errorf("line of %d cells", l.Width())
		}
	}
	feed(m, doneMsg(done(e, nil)), outboxOf())
	es := m.servers[0].log.entries
	if got := len(es[len(es)-1].under); got != answerLines+1 {
		t.Errorf("under %d lines", got)
	}
}

// C14 (S-M11): hostile text in the room's name, the error and the
// notice's lines is drawn safe, and a marker after each is drawn.
func TestCommandLogHostile(t *testing.T) {
	run := func(p string) string {
		m, _ := outShell(Options{}, 120, 40)
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "R" + p + "END0", Tracked: true}}}})
		e := sendLine(m, 101, "/kick "+p+"END1")
		feed(m, privateTo("general", p+"END2\n"+p+"END3"))
		feed(m, doneMsg(done(e, &proto.Error{Code: proto.CodeDenied, Message: p + "END4"})), outboxOf())
		keys(m, "f3")
		return screen(m)
	}
	plain := run("plain ")
	out := run(hostile.All)
	hostile.Check(t, "log", out, hostile.Styles(plain))
	for _, mark := range []string{"END1", "END2", "END3", "END4"} {
		if !strings.Contains(ansi.Strip(out), mark) {
			t.Errorf("marker %s lost:\n%s", mark, ansi.Strip(out))
		}
	}
}

// C14 (B1): a room's hostile name is cut to its cells, safe.
func TestCommandLogHostileRoomName(t *testing.T) {
	m, _ := outShell(Options{}, 120, 40)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: hostile.All + "END0", Tracked: true}}}})
	e := sendLine(m, 101, "/help")
	feed(m, doneMsg(done(e, nil)), outboxOf())
	es := m.servers[0].log.entries
	text := es[len(es)-1].text
	if text.Width() == 0 || strings.ContainsAny(text.String(), "\x1b\u202e") {
		t.Errorf("entry %q", text)
	}
}

// C5, C11 (B2, B7): a command with no room whose answer came while it was
// written, and which then fails, keeps the answer under its `failed:` line.
func TestN145_RoomlessAnswerKeptOnFailure(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())), privateTo("", "the answer"))
	e.State, e.Failure = client.Failed, &client.Failure{Cause: client.Expired}
	feed(m, outboxOf(e))
	want := []string{"(no room) › /help — failed: may not have been sent: no answer before the connection dropped", "  | the answer"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

// C11 (B5, B7): a name write written at the same time (its own queue) does
// not keep a roomless command from its answer.
func TestN145_RoomlessAnswerWithNameWritten(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	nick := client.OutboxEntry{Key: 300, Method: proto.MethodMe, Name: "ada", State: client.Sending}
	m.servers[0].cmds = map[uint64]cmdNote{300: {name: true}}
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(nick, m.clock()), written(e, m.clock())), privateTo("", "the answer"))
	feed(m, doneMsg(client.CommandDone{Key: 401, Command: c}), outboxOf(written(nick, m.clock())))
	want := []string{"(no room) › /help", "  | the answer"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

// A top-level create written at the same time (its own queue, M3.2a2) does
// not keep a roomless command from its answer (found by the spec review).
func TestN145_RoomlessAnswerWithCreateWritten(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	title := "vault"
	cr := client.OutboxEntry{Key: 300, Method: proto.MethodRoomSet, Create: true, Fields: client.RoomFields{Title: &title}, State: client.Sending}
	m.servers[0].cmds = map[uint64]cmdNote{300: {create: true}}
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(cr, m.clock()), written(e, m.clock())), privateTo("", "the answer"))
	feed(m, doneMsg(client.CommandDone{Key: 401, Command: c}), outboxOf(written(cr, m.clock())))
	want := []string{"(no room) › /help", "  | the answer"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

// C10 (B6, B7): when the command's room left the sidebar before its answer
// came, the answer is in no room, so the count names none.
func TestN145_AnswerAfterTheRoomLeft(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := sendLine(m, 101, "/part")
	feed(m, serverMsg{0, client.RoomsListed{}})
	if m.inSidebar(0, "general") {
		t.Fatal("general still in the sidebar")
	}
	feed(m, privateTo("general", "1\n2\n3\n4"))
	// DESIGN 8.13: it still goes to the status bar (with the sidebar
	// empty, the bar shows its hint over it, so its note is checked).
	if l := m.servers[0].latest; l == nil || l.text.String() != "~private: 1 2 3 4" {
		t.Errorf("bar note %v", l)
	}
	feed(m, doneMsg(done(e, nil)), outboxOf())
	want := []string{"#general › /part", "  | 1", "  | 2", "  | 3", "  | … 1 more line"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	// DESIGN 8.13: the linked notice is no entry of its own.
	for _, l := range logTexts(m, 0) {
		if strings.Contains(l, "~private") {
			t.Errorf("an entry of its own: %q", l)
		}
	}
}

// B1: cutCells over random text and widths, with wide runes, words longer
// than the width, and widths from 0 up, for the one-cell and the ASCII
// three-cell ellipsis: never wider than n, unchanged when it fits, a
// prefix of the text, and ending in the ellipsis when it was cut and the
// ellipsis fits.
func TestCutCellsProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(14, 5))
	parts := []string{"a", "general", "日本語", "🙂", "é", " ", strings.Repeat("z", 40), "ｗｉｄｅ"}
	for range 5000 {
		var b strings.Builder
		for range r.IntN(8) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		text := sanitize.Line(b.String())
		n := r.IntN(30)
		for _, ell := range []string{"…", "..."} {
			got := cutCells(text, n, ell)
			switch {
			case got.Width() > n:
				t.Fatalf("%q at %d with %q: %q is %d cells", text, n, ell, got, got.Width())
			case text.Width() <= n && got != text:
				t.Fatalf("%q at %d: changed to %q", text, n, got)
			case text.Width() > n && n >= sanitize.StringWidth(ell) && !strings.HasSuffix(got.String(), ell):
				t.Fatalf("%q at %d: %q has no %q", text, n, got, ell)
			}
			if !strings.HasPrefix(text.String(), strings.TrimSuffix(got.String(), ell)) {
				t.Fatalf("%q at %d: %q is no prefix", text, n, got)
			}
		}
	}
}

// B8 (CLAUDE.md, fuzz tests for server bytes): cmdAnswer.add takes any
// notice body, text or embeds, any number of times, and keeps at most
// answerLines lines, each one safe line of at most sanitize.MaxLineWidth
// cells, and a count that never goes down.
func FuzzCmdAnswer(f *testing.F) {
	for _, s := range []struct {
		text, embed string
		n           uint8
	}{
		{"one\ntwo", "", 1},
		{"a\nb\nc\nd\n\n", "", 3},
		{"", `{"kind":"image","title":"x"}`, 2},
		{"\x1b]0;pwned\x07\u202eevil\r\n\x9b31m", `{"kind":"\x1b[2J"}`, 4},
		{strings.Repeat("中", 700) + "\n" + strings.Repeat("a", 3000), "not json", 5},
		{"\n\n\n", "", 1},
	} {
		f.Add(s.text, s.embed, s.n)
	}
	f.Fuzz(func(t *testing.T, text, embed string, n uint8) {
		body := &proto.Body{Text: proto.Some(text)}
		if embed != "" {
			body.Embeds = proto.Some([]jsontext.Value{jsontext.Value(embed)})
		}
		var a cmdAnswer
		more := 0
		for range int(n)%6 + 1 {
			a.add(proto.Message{Body: body})
			if len(a.lines) > answerLines || a.more < more {
				t.Fatalf("%d lines, %d more after %d", len(a.lines), a.more, more)
			}
			more = a.more
		}
		for _, l := range a.lines {
			if l.Width() > sanitize.MaxLineWidth || strings.ContainsFunc(l.String(), func(r rune) bool {
				return r < 0x20 || r >= 0x7f && r < 0xa0 || r >= 0x202a && r <= 0x202e
			}) {
				t.Fatalf("line %q", l)
			}
		}
	})
}

// A failed roomless command is said once: listed Failed again by an event
// already on its way after the session dropped it, it is not logged or
// said again, and it counts as unsent no more.
func TestFailedRowlessSaidOnce(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/x"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())))
	e.State, e.Failure = client.Failed, &client.Failure{Cause: client.Expired}
	feed(m, outboxOf(e))
	if len(cmdEntries(m)) != 1 || m.notice == nil {
		t.Fatalf("log %q, bar %q", cmdEntries(m), noteText(m))
	}
	s.gone = map[uint64]bool{401: true}
	m.notice = nil
	feed(m, outboxOf(e))
	if got := cmdEntries(m); len(got) != 1 || m.notice != nil {
		t.Errorf("said again: log %q, bar %q", got, noteText(m))
	}
	if n, _, _, _ := m.unsent(); n != 0 {
		t.Errorf("%d unsent", n)
	}
}

// A failed roomless command the session ended itself meanwhile (its late
// answer came after the event that lists it Failed was on its way) is not
// said, and its note is kept: the done in the next event logs it with its
// linked answer.
func TestFailedRowlessAnsweredMeanwhile(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/help"}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(written(e, m.clock())), privateTo("", "the answer"))
	s.gone = map[uint64]bool{401: true}
	m.notice = nil
	e.State, e.Failure, e.MayBePosted = client.Failed, &client.Failure{Cause: client.Expired}, true
	feed(m, outboxOf(e))
	if m.notice != nil || len(cmdEntries(m)) != 0 {
		t.Errorf("said: log %q, bar %q", cmdEntries(m), noteText(m))
	}
	feed(m, doneMsg(client.CommandDone{Key: 401, Command: c}), outboxOf())
	want := []string{"(no room) › /help", "  | the answer"}
	if got := cmdEntries(m); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}
