package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/quick"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// refusals are the refusals not acknowledged, each as
// `title|second row|reason`, oldest first.
func refusals(m *Shell) []string {
	var out []string
	for _, n := range m.refusals.list {
		out = append(out, n.title.String()+"|"+n.second.String()+"|"+n.reason.String())
	}
	return out
}

// endedMsg reports each of es as an action of server 0 that ended.
func endedMsg(es ...client.OutboxEntry) serverMsg {
	return serverMsg{0, client.OutboxChanged{Ended: es}}
}

// endedMove, endedDelete and endedReact are actions on message id of
// #general that ended with f.
func endedMove(key uint64, id int64, f client.Failure) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: client.Failed, Failure: &f,
		Save: &client.SaveInfo{Kind: client.SaveMove, Message: store.LogID(id), From: "general", Room: "ops"}}
}

func endedDelete(key uint64, id int64, f client.Failure) client.OutboxEntry {
	e := endedMove(key, id, f)
	e.Save = &client.SaveInfo{Kind: client.SaveDelete, Message: store.LogID(id), From: "general"}
	return e
}

func endedReact(key uint64, id int64, adds, removes []string, f client.Failure) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodReactions, State: client.Failed, Failure: &f,
		React: &client.ReactInfo{Room: "general", Message: store.LogID(id), Adds: adds, Removes: removes}}
}

func saidNo(msg string) client.Failure {
	return client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: msg}}
}

// refusalShell is a shell in #general with recs, on a clock that step
// moves.
func refusalShell(o Options, w, h int, recs ...rec) (*Shell, *outbox) {
	m, s, _ := leaveShell(o, w, h)
	v := viewOf(recs...)
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	m.servers[0].saveMoves = map[uint64]string{1: "#ops"} // as the picker named it
	return m, s
}

var quietRec = rec{id: at(4, 15, 1), from: "bob", text: "\nall quiet on #ops\nsecond line"}

// C12 (F9): each title and second row, from what the room holds as the
// refusal comes.
func TestRefusalWords(t *testing.T) {
	file := embedRec("", map[string]any{"type": "file", "url": "https://x/a.png"})
	mine := rec{id: at(4, 15, 3), from: "ada", text: "by me"}
	why := saidNo("no")
	for _, tc := range []struct {
		name string
		e    client.OutboxEntry
		want string
	}{
		{"move", endedMove(1, quietRec.id, why), "not moved to #ops|bob in #general: “all quiet on #ops”"},
		{"deletion", endedDelete(2, quietRec.id, why), "not deleted|bob in #general: “all quiet on #ops”"},
		{"reaction", endedReact(3, quietRec.id, []string{"👍"}, nil, why), "👍 not added|bob in #general: “all quiet on #ops”"},
		{"removal", endedReact(4, quietRec.id, nil, []string{"👍"}, why), "👍 not removed|bob in #general: “all quiet on #ops”"},
		{"file", endedDelete(5, file.id, why), "not deleted|Bob in #general: a file"},
		{"own", endedDelete(6, mine.id, why), "not deleted|your message in #general: “by me”"},
		{"not known", endedDelete(7, at(4, 9, 0), why), "not deleted|a message in #general"},
	} {
		m, _ := refusalShell(Options{}, 100, 24, quietRec, file, mine)
		// The server's user_id is ahead of the room's view, which still
		// draws ada as you: the box says what the pane does (youIn).
		m.servers[0].youID = "guest_2"
		m.servers[0].saveMoves = map[uint64]string{1: "#ops"} // as the picker named it
		// Refused between two events: no event listed it before.
		feed(m, endedMsg(tc.e))
		if got := refusals(m); len(got) != 1 || got[0] != tc.want+"|Example Chat: no" {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	// The words are as they were when the refusal came.
	m, _ := refusalShell(Options{}, 100, 24, quietRec)
	feed(m, endedMsg(endedDelete(1, quietRec.id, why)))
	was := refusals(m)
	feed(m, roomsLeave(0, "general"))
	m.servers[0].title = "Renamed"
	if got := refusals(m); !slices.Equal(got, was) {
		t.Errorf("after the room left: %q, was %q", got, was)
	}
}

// C13 (F10): each reason.
func TestRefusalReasons(t *testing.T) {
	server := func(code int64, msg string) *proto.Error { return &proto.Error{Code: code, Message: msg} }
	for name, tc := range map[string]struct {
		f    client.Failure
		want string
	}{
		"server's":     {saidNo("Only the author may"), "Example Chat: Only the author may"},
		"no message":   {client.Failure{Cause: client.Rejected, Err: server(proto.CodeDenied, "")}, "Example Chat: (denied)"},
		"unknown code": {client.Failure{Cause: client.Rejected, Err: server(4711, "")}, "Example Chat: (error 4711)"},
		"too large":    {client.Failure{Cause: client.TooLarge}, "too large for the server"},
		"rate limited": {client.Failure{Cause: client.RateLimited, Err: server(proto.CodeRetryAfter, "slow")}, "rate limited three times in a row"},
		"changed":      {client.Failure{Cause: client.Changed}, "deleted meanwhile"},
		"unavailable":  {client.Failure{Cause: client.Unavailable}, "the message is no longer loaded"},
		"no edit":      {client.Failure{Cause: client.NoEdit}, "this server doesn't allow moving now"},
		"join":         {client.Failure{Cause: client.JoinRefused, Err: server(proto.CodeDenied, "invited only")}, "could not join #general: invited only"},
		"join, silent": {client.Failure{Cause: client.JoinRefused}, "could not join #general: no reply in 30 s"},
		"join, slowed": {client.Failure{Cause: client.JoinRefused, Err: server(proto.CodeRetryAfter, "slow")}, "could not join #general: rate limited three times in a row"},
		"other user":   {client.Failure{Cause: client.OtherUser, MadeAs: "eve"}, "signed in as another user"},
		"new user id":  {client.Failure{Cause: client.OtherUser, SameAccount: true}, "your account's user id changed"},
	} {
		// Written or not, one that ended did not run.
		for _, written := range []time.Time{{}, time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)} {
			m, _ := refusalShell(Options{}, 100, 24, quietRec)
			e := endedMove(1, quietRec.id, tc.f)
			e.Written = written
			feed(m, endedMsg(e))
			if got := refusals(m); len(got) != 1 || !strings.HasSuffix(got[0], "”|"+tc.want) {
				t.Errorf("%s, written %v: %q, want reason %q", name, !written.IsZero(), got, tc.want)
			}
		}
	}
}

// C14 (S-M11): hostile text in the message, the server's words, the room,
// the name and the emoji is drawn sanitized and within the box.
func TestRefusalHostile(t *testing.T) {
	bad := rec{id: at(4, 15, 1), from: "eve", name: "n" + hostile.All, text: "t" + hostile.All + strings.Repeat("x", 500)}
	for _, w := range []int{44, 100} {
		for _, ascii := range []bool{false, true} {
			m, _ := refusalShell(Options{ASCII: ascii}, w, 24, bad)
			m.servers[0].title = "s" + hostile.All
			feed(m, endedMsg(endedReact(1, bad.id, []string{"e" + hostile.All}, nil, saidNo(strings.Repeat(hostile.All, 30)))),
				joinEnd(9, "r"+hostile.All, &proto.Error{Code: proto.CodeDenied, Message: hostile.All}))
			for range 2 {
				out := screen(m)
				hostile.Check(t, "box", out, hostile.Styles(out))
				checkGrid(t, m, w, 24)
				if !strings.Contains(plainScreen(m), "Enter ok") {
					t.Errorf("%d: no box:\n%s", w, plainScreen(m))
				}
				step(m, settleTime)
				keys(m, "esc")
			}
		}
	}
}

// C11 (F8): the box at 44 and 100 columns, and in ASCII.
func TestRefusalGolden(t *testing.T) {
	long := rec{id: at(4, 15, 2), from: "bob", text: strings.Repeat("a long line of words ", 8)}
	move := endedMove(1, quietRec.id, saidNo("Only the author may edit, move, or delete this message"))
	for _, tc := range []struct {
		name string
		o    Options
		w    int
		msgs []tea.Msg
	}{
		{"move44", Options{}, 44, []tea.Msg{endedMsg(move)}},
		{"move100", Options{}, 100, []tea.Msg{endedMsg(move)}},
		{"react44", Options{}, 44, []tea.Msg{endedMsg(endedReact(1, quietRec.id, []string{"👍"}, nil, saidNo("Reactions are off")))}},
		{"join100", Options{}, 100, []tea.Msg{joinEnd(7, "lab", &proto.Error{Code: proto.CodeDenied, Message: "This room is by invitation only"})}},
		{"two44", Options{}, 44, []tea.Msg{endedMsg(move, endedDelete(2, quietRec.id, saidNo("no")))}},
		{"long44", Options{}, 44, []tea.Msg{endedMsg(endedDelete(1, long.id, saidNo(strings.Repeat("a reason that goes on and on ", 8))))}},
		{"title44", Options{}, 44, []tea.Msg{joinEnd(7, "a-room-with-a-very-long-name-that-goes-on", &proto.Error{Code: proto.CodeDenied, Message: "no"})}},
		{"ascii44", Options{ASCII: true, NoColor: true}, 44, []tea.Msg{endedMsg(move, endedDelete(2, long.id, saidNo("no")))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := refusalShell(tc.o, tc.w, 24, quietRec, long)
			m.now = func() time.Time { return time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC) }
			feed(m, tc.msgs...)
			checkGrid(t, m, tc.w, 24)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C19 (F15): a pane short of rows: the reason's rows go first, then the
// second row, then the box, and the status bar says it.
func TestRefusalShortGolden(t *testing.T) {
	move := endedMove(1, quietRec.id, saidNo(strings.Repeat("a reason that goes on and on ", 6)))
	for _, tc := range []struct {
		name  string
		w, h  int
		draft int
	}{
		{"rows7", 44, 7, 0}, {"rows8", 44, 8, 0}, {"rows9", 44, 9, 0}, {"rows12", 44, 12, 0},
		{"draft", 44, 24, 30}, {"bar60", 60, 6, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := refusalShell(Options{}, tc.w, tc.h, quietRec)
			m.now = func() time.Time { return time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC) }
			for range tc.draft {
				keys(m, "a", "shift+enter")
			}
			feed(m, endedMsg(move))
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// F15: in the status bar `1 of 2` goes before the title is cut; Enter closes
// it, a notice shows after, and a taller terminal shows the box.
func TestRefusalInBar(t *testing.T) {
	m, s := refusalShell(Options{}, 44, 7, quietRec)
	join := func(room string) tea.Msg {
		return joinEnd(7, room, &proto.Error{Code: proto.CodeDenied, Message: "no"})
	}
	feed(m, join("lab"), join("a-room-with-a-very-long-name-that-goes-on"))
	if got := lastRow(m); !strings.Contains(got, "not joined: lab") || !strings.Contains(got, "1 of 2 · Enter ok") {
		t.Errorf("bar %q", got)
	}
	m.say("a notice", stPlain)
	keys(m, "x")
	if got := lastRow(m); strings.Contains(got, "a notice") || string(m.draft) != "x" {
		t.Errorf("the notice over the title: %q, draft %q", got, string(m.draft))
	}
	step(m, settleTime)
	keys(m, "enter")
	if got := lastRow(m); !strings.Contains(got, "not joined: ") || !strings.Contains(got, m.glyphs().ell) || !strings.Contains(got, "Enter ok") || strings.Contains(got, "2 of 2") {
		t.Errorf("long title: %q", got)
	}
	// The box comes where the rows are, the time it takes its keys not
	// begun again.
	step(m, settleTime)
	feed(m, tea.WindowSizeMsg{Width: 44, Height: 24})
	if p := plainScreen(m); !strings.Contains(p, "┌─ not joined:") {
		t.Errorf("no box:\n%s", p)
	}
	keys(m, "esc")
	if len(m.refusals.list) != 0 || len(s.posts) != 0 || string(m.draft) != "x" {
		t.Errorf("boxes %q, posts %v, draft %q", refusals(m), s.posts, string(m.draft))
	}
}

// C15 (F11): one box at a time, oldest first, counted since the box last
// went, the same in every room.
func TestRefusalOrder(t *testing.T) {
	m, _ := refusalShell(Options{}, 100, 24, quietRec)
	no := func(room string) tea.Msg {
		return joinEnd(7, room, &proto.Error{Code: proto.CodeDenied, Message: "no"})
	}
	shows := func(title, count string) {
		t.Helper()
		p := text(m)
		if !strings.Contains(p, "┌─ not joined: "+title+" ") || strings.Contains(p, " of ") != (count != "") || !strings.Contains(p, count) {
			t.Errorf("want %q %q:\n%s", title, count, p)
		}
	}
	feed(m, no("a"))
	shows("a", "")
	feed(m, no("b"))
	shows("a", "1 of 2")
	step(m, settleTime)
	keys(m, "esc")
	shows("b", "2 of 2")
	keys(m, "ctrl+n")
	feed(m, no("c"))
	shows("b", "2 of 3")
	for range 2 {
		step(m, settleTime)
		keys(m, "esc")
	}
	feed(m, no("d"))
	shows("d", "")
}

// C16, C17 (F12, F13): the keys and the tap, early and late, over each mode
// and what else may be open.
func TestRefusalKeys(t *testing.T) {
	no := joinEnd(7, "lab", &proto.Error{Code: proto.CodeDenied, Message: "no"})
	start := func(o Options) (*Shell, *outbox) {
		m, s := refusalShell(o, 100, 24, quietRec)
		feed(m, no)
		return m, s
	}
	open := func(m *Shell) bool { return len(m.refusals.list) == 1 }
	for _, k := range []string{"enter", "esc", "ctrl+j"} {
		m, s := start(Options{})
		keys(m, "h")
		keys(m, k)
		if !open(m) || len(s.posts) != 0 || string(m.draft) != "h" {
			t.Errorf("early %s: %q, posts %v, draft %q", k, refusals(m), s.posts, string(m.draft))
		}
		step(m, enterAgain)
		keys(m, k)
		if open(m) || len(s.posts) != 0 || string(m.draft) != "h" || m.top() != modeInput {
			t.Errorf("%s: %q, posts %v, draft %q, mode %v", k, refusals(m), s.posts, string(m.draft), m.top())
		}
	}
	// The \n of a \r\n is the same press; Esc after Ctrl+X is the box's.
	m, _ := start(Options{})
	feed(m, no)
	step(m, settleTime)
	keys(m, "enter", "ctrl+j")
	if len(m.refusals.list) != 1 || len(m.draft) != 0 {
		t.Errorf("\\r\\n: %q, draft %q", refusals(m), string(m.draft))
	}
	step(m, enterAgain)
	keys(m, "ctrl+x", "esc")
	if len(m.refusals.list) != 0 {
		t.Errorf("Esc after Ctrl+X: %q", refusals(m))
	}
	// A held Enter closes one box at most and sends nothing, also where
	// Return arrives as \n and return_key is not set.
	for _, k := range []string{"enter", "ctrl+j"} {
		m, s := start(Options{})
		feed(m, no)
		keys(m, "h")
		step(m, settleTime)
		for range 40 {
			keys(m, k)
			step(m, 50*time.Millisecond)
		}
		if len(m.refusals.list) != 1 || len(s.posts) != 0 || string(m.draft) != "h" {
			t.Errorf("held %s: %q, posts %v, draft %q", k, refusals(m), s.posts, string(m.draft))
		}
	}
	m, s := start(Options{})
	keys(m, typed("/leave ")...)
	step(m, settleTime)
	keys(m, "ctrl+j", "ctrl+j")
	if open(m) || string(m.draft) != "/leave " || len(s.cmds) != 0 || m.notice != nil {
		t.Errorf("\\n twice: %q, draft %q, bar %q", refusals(m), string(m.draft), noteText(m))
	}
	// Alt+Enter is another key; Alt with a letter is Esc, then the letter.
	m, _ = refusalShell(Options{}, 100, 24, quietRec)
	keys(m, "esc")
	feed(m, no)
	step(m, settleTime)
	feed(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if !open(m) {
		t.Errorf("alt+enter in MESSAGES closed it: %q", refusals(m))
	}
	m, _ = start(Options{})
	step(m, settleTime)
	keys(m, "alt+x")
	if open(m) || !strings.HasSuffix(string(m.draft), "x") {
		t.Errorf("alt+x: %q, draft %q", refusals(m), string(m.draft))
	}
	// From MESSAGES and ROOMS, the mode stays.
	for _, ks := range [][]string{{"esc"}, {"esc", "h"}} {
		m, _ := refusalShell(Options{}, 100, 24, quietRec)
		keys(m, ks...)
		top := m.top()
		feed(m, no)
		step(m, settleTime)
		keys(m, "enter")
		if open(m) || m.top() != top {
			t.Errorf("%v: %q, mode %v, was %v", ks, refusals(m), m.top(), top)
		}
	}
	// Under an overlay it waits, not drawn, and comes to show anew.
	for _, k := range []string{"ctrl+k", "ctrl+r"} {
		m, _ := refusalShell(Options{}, 100, 24, quietRec)
		keys(m, "o", "k")
		keys(m, "enter")
		step(m, enterAgain)
		keys(m, k)
		feed(m, no)
		step(m, settleTime)
		if strings.Contains(text(m), "not joined:") {
			t.Errorf("%s: drawn over it:\n%s", k, text(m))
		}
		keys(m, "esc")
		if !open(m) || !strings.Contains(text(m), "not joined:") {
			t.Errorf("%s: after it: %q\n%s", k, refusals(m), text(m))
		}
		keys(m, "esc")
		if !open(m) {
			t.Errorf("%s: closed at once", k)
		}
	}
	// A completion list has its keys first; an Enter it lets through closes
	// it alone.
	m, _ = refusalShell(Options{}, 100, 24, quietRec)
	keys(m, "/")
	feed(m, no)
	step(m, settleTime)
	keys(m, "esc")
	if !open(m) || m.compShown() {
		t.Errorf("list's esc: %q, shown %v", refusals(m), m.compShown())
	}
	keys(m, "esc")
	if !open(m) {
		t.Error("closed within settleTime of the list")
	}
	step(m, settleTime)
	keys(m, "esc")
	if open(m) || string(m.draft) != "/" {
		t.Errorf("after the list: %q, draft %q", refusals(m), string(m.draft))
	}
	m, s = refusalShell(Options{}, 100, 24, quietRec)
	keys(m, typed("/help")...)
	feed(m, no)
	step(m, settleTime)
	keys(m, "enter")
	if !open(m) || len(s.cmds) != 0 || len(s.posts) != 0 || m.top() != modeInput {
		t.Errorf("enter over the list: %q, commands %v, mode %v", refusals(m), s.cmdTexts(), m.top())
	}
	keys(m, "enter")
	if !open(m) || len(s.cmds) != 0 || m.top() != modeInput {
		t.Errorf("and again at once: %q, mode %v", refusals(m), m.top())
	}
	// Ctrl+C quits as with nothing unsent, and the box outlives a sign-out.
	m, _ = start(Options{})
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if !open(m) {
		t.Error("gone at sign-out")
	}
	if cmd := keys(m, "ctrl+c"); cmd == nil || m.confirm != nil {
		t.Errorf("ctrl+c asked: %v", m.confirm)
	}
}

// C16, C20 (F13): a tap on the box closes it, the press and the release both
// late and on the same one; the selected message stays in view.
func TestRefusalTap(t *testing.T) {
	var recs []rec
	for i := range 30 {
		recs = append(recs, rec{id: at(4, 15, i), from: "bob", text: fmt.Sprint("line ", i)})
	}
	no := joinEnd(7, "lab", &proto.Error{Code: proto.CodeDenied, Message: "no"})
	m, _ := refusalShell(Options{}, 100, 24, recs...)
	keys(m, "esc")
	feed(m, no, no)
	if p := plainScreen(m); !strings.Contains(p, "line 29") || selText(m) != "line 29" {
		t.Fatalf("selected %q:\n%s", selText(m), p)
	}
	_, n := m.paneRoom()
	b := m.boxAt(m.boxHeight(n) - 2)
	x, y := b.x+3, b.y+1
	press := tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
	release := tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft}
	feed(m, press)
	step(m, settleTime)
	feed(m, release)
	if len(m.refusals.list) != 2 {
		t.Errorf("an early press closed it")
	}
	feed(m, press)
	keys(m, "esc")
	feed(m, release)
	if len(m.refusals.list) != 1 {
		t.Errorf("press, Esc, release on the next: %q", refusals(m))
	}
	step(m, settleTime)
	// Above the box a tap hits the row drawn there.
	row := strings.Split(plainScreen(m), "\n")[b.y-2]
	tap(t, m, b.x+20, b.y-2)
	if !strings.Contains(row, selText(m)) || len(m.refusals.list) != 1 {
		t.Errorf("tapped %q, selected %q", row, selText(m))
	}
	feed(m, press, release)
	if len(m.refusals.list) != 0 {
		t.Errorf("tap: %q", refusals(m))
	}
	// Another refusal between the press and the release: the first closes.
	feed(m, joinEnd(7, "a", nope))
	step(m, settleTime)
	feed(m, press, joinEnd(8, "b", nope), release)
	if got := refusals(m); len(got) != 1 || !strings.HasPrefix(got[0], "not joined: b|") {
		t.Errorf("a second between: %q", got)
	}
}

// C22 (F17): a refused move says neither `moved to` nor that the server
// kept the message.
func TestRefusedMoveSaysNothingElse(t *testing.T) {
	m, _ := refusalShell(Options{}, 100, 24, quietRec)
	e := endedMove(1, quietRec.id, saidNo("no"))
	e.State, e.Failure = client.Sending, nil
	feed(m, outboxOf(e))
	feed(m, serverMsg{0, client.OutboxChanged{Ended: []client.OutboxEntry{endedMove(1, quietRec.id, saidNo("no"))}}})
	step(m, movedGrace+time.Second)
	if got := noteText(m); got != "" || len(m.movedWait) != 0 {
		t.Errorf("bar %q, moves %v", got, m.movedWait)
	}
}

// C11 (F8): the box's rows fit its width and its most rows, and end in the
// ellipsis where the reason was cut, for any text and width.
func TestRefusalRowsProperty(t *testing.T) {
	words := []string{"a", "word", "界界界", "👩‍👩‍👧", "averyveryveryveryveryverylongword", "\n", " "}
	for _, ell := range []string{"…", "..."} {
		f := func(second, reason []uint8, width, pane uint8) bool {
			text := func(ix []uint8) string {
				var b strings.Builder
				for _, i := range ix {
					b.WriteString(words[int(i)%len(words)] + " ")
				}
				return b.String()
			}
			w, n := 10+int(width)%70, int(pane)%14
			note := refusalNote{second: sanitize.Line(text(second)), reason: sanitize.Line(text(reason))}
			sec, rows := refusalRows(note, n, w, ell)
			if rows == nil {
				return n < 4
			}
			h := 2 + len(rows) + b2i(sec.Width() > 0)
			if n-h < 1 || len(rows) > refusalReasons || sec.Width() > w {
				return false
			}
			for _, r := range rows {
				if r.Width() > w {
					return false
				}
			}
			all := wrapWords(note.reason.String(), w)
			return len(all) <= len(rows) || strings.HasSuffix(rows[len(rows)-1].String(), ell)
		}
		if err := quick.Check(f, &quick.Config{MaxCount: 2000}); err != nil {
			t.Error(err)
		}
	}
}

// C16 (F13): with a reply, an edit, a thread's title or a command line
// open, Esc and Enter close the box alone.
func TestRefusalKeysOverModes(t *testing.T) {
	mine := rec{id: at(4, 15, 2), from: "lars", text: "by me"}
	for name, open := range map[string][]string{
		"reply":        {"esc", "r"},
		"edit":         {"esc", "e"},
		"title":        {"esc", "t"},
		"command line": {"esc", "/", "x", "y"},
	} {
		for _, k := range []string{"esc", "enter"} {
			m, s, l := editShell(Options{}, 100, 24, bobRec, mine)
			m.servers[0].youID = "lars"
			keys(m, open...)
			top, draft, height := m.top(), string(m.draft), m.inputHeight()
			feed(m, joinEnd(7, "lab", &proto.Error{Code: proto.CodeDenied, Message: "no"}))
			step(m, settleTime)
			if !m.boxShows() {
				t.Fatalf("%s: no box:\n%s", name, plainScreen(m))
			}
			keys(m, k)
			if len(m.refusals.list) != 0 || m.top() != top || string(m.draft) != draft || m.inputHeight() != height ||
				len(s.posts) != 0 || len(s.cmds) != 0 || len(l.calls) != 0 {
				t.Errorf("%s, %s: %q, mode %v (was %v), draft %q, posts %v", name, k, refusals(m), m.top(), top, string(m.draft), s.posts)
			}
		}
	}
}

// C15 (F11): refusals of two servers are one queue.
func TestRefusalTwoServers(t *testing.T) {
	servers, ev := twoServers()
	m := shellWith(Options{}, 100, 24, servers, ev...)
	now := time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	no := func(i int, room string) tea.Msg {
		msg := joinEnd(7, room, &proto.Error{Code: proto.CodeDenied, Message: "no"})
		msg.i = i
		return msg
	}
	feed(m, no(0, "a"), no(1, "b"))
	step(m, settleTime)
	keys(m, "esc")
	feed(m, no(0, "c"))
	if got := refusals(m); len(got) != 2 || !strings.HasPrefix(got[0], "not joined: b|") || strings.HasPrefix(got[0], "not joined: b||Example Chat") {
		t.Errorf("%q", got)
	}
	if m.boxCount() != "2 of 3" {
		t.Errorf("count %q", m.boxCount())
	}
}

// C17 (F13): an Enter held down since before the box came closes nothing
// until it is let go for enterAgain.
func TestRefusalHeldSinceBefore(t *testing.T) {
	for _, k := range []string{"enter", "ctrl+j"} {
		m, s := refusalShell(Options{ReturnLF: k == "ctrl+j"}, 100, 24, quietRec)
		keys(m, "h", "i")
		keys(m, k)
		if len(s.posts) != 1 {
			t.Fatalf("%s: posts %v", k, s.posts)
		}
		step(m, 50*time.Millisecond)
		feed(m, joinEnd(7, "lab", nope))
		for range 60 {
			keys(m, k)
			step(m, 50*time.Millisecond)
		}
		if len(m.refusals.list) != 1 || len(s.posts) != 1 || len(m.draft) != 0 {
			t.Errorf("held %s: %q, posts %v, draft %q", k, refusals(m), s.posts, string(m.draft))
		}
		step(m, enterAgain)
		keys(m, k)
		if len(m.refusals.list) != 0 {
			t.Errorf("%s let go and pressed: %q", k, refusals(m))
		}
	}
}

// C17: a key that an earlier guard drops does nothing to the box, long on
// the screen; the same key after the guard's time closes it.
func TestRefusalGuardsFirst(t *testing.T) {
	for name, tc := range map[string]struct {
		mode  []string
		guard func(m *Shell)
		keys  []string
	}{
		"after a link":        {[]string{"esc"}, func(m *Shell) { m.goEnter = m.clock() }, []string{"enter"}},
		"meant for an editor": {nil, func(m *Shell) { m.editorEnd = m.clock() }, []string{"enter", "ctrl+j"}},
		"a command just ran":  {nil, func(m *Shell) { m.ranAt = m.clock() }, []string{"enter", "ctrl+j"}},
		"a menu just closed":  {[]string{"esc"}, func(m *Shell) { m.menuGone = m.clock() }, []string{"enter", "esc"}},
	} {
		for _, k := range tc.keys {
			m, s := refusalShell(Options{}, 100, 24, quietRec)
			keys(m, "h")
			keys(m, tc.mode...)
			feed(m, joinEnd(7, "lab", nope))
			step(m, time.Minute)
			tc.guard(m)
			top := m.top()
			keys(m, k)
			if len(m.refusals.list) != 1 || len(s.posts) != 0 || m.top() != top {
				t.Errorf("%s, %s: %q, posts %v, mode %v", name, k, refusals(m), s.posts, m.top())
			}
			step(m, time.Minute)
			keys(m, k)
			if len(m.refusals.list) != 0 || len(s.posts) != 0 || m.top() != top {
				t.Errorf("%s, %s later: %q, posts %v, mode %v", name, k, refusals(m), s.posts, m.top())
			}
		}
	}
}

// C16 (F13): a paste with the box open goes into the draft, and the box
// stays; it is another key, so the Enter after it closes the box.
func TestRefusalPaste(t *testing.T) {
	m, s := refusalShell(Options{}, 100, 24, quietRec)
	feed(m, joinEnd(7, "lab", nope))
	step(m, settleTime)
	feed(m, tea.PasteMsg{Content: "pasted words"})
	if string(m.draft) != "pasted words" || !m.boxShows() || len(m.refusals.list) != 1 {
		t.Errorf("draft %q, boxes %q", string(m.draft), refusals(m))
	}
	keys(m, "enter")
	if len(m.refusals.list) != 0 || string(m.draft) != "pasted words" || len(s.posts) != 0 {
		t.Errorf("Enter: boxes %q, draft %q, posts %v", refusals(m), string(m.draft), s.posts)
	}
}

// C16 (F12): a menu or a question opened with the box on the screen covers
// it and has the keys; the box comes to show anew once that one closed.
func TestRefusalUnderMenuAndQuestion(t *testing.T) {
	for name, tc := range map[string]struct {
		open   []string
		opened func(m *Shell) bool
	}{
		"menu":     {[]string{"esc", "h", "m"}, func(m *Shell) bool { return m.menu != nil }},
		"question": {[]string{"ctrl+c"}, func(m *Shell) bool { return m.confirm != nil }},
	} {
		m, _ := refusalShell(Options{}, 100, 24, quietRec)
		srvFrame(m, 0, "Example Chat", "rooms", "history", "command", "status")
		keys(m, tc.open[:len(tc.open)-1]...)
		feed(m, joinEnd(7, "lab", nope), outboxOf(post(1, "waits", client.Queued)))
		step(m, settleTime)
		if !strings.Contains(text(m), "not joined:") {
			t.Fatalf("%s: no box:\n%s", name, text(m))
		}
		keys(m, tc.open[len(tc.open)-1])
		if !tc.opened(m) || strings.Contains(text(m), "not joined:") {
			t.Fatalf("%s: not open, or the box is drawn:\n%s", name, text(m))
		}
		step(m, time.Minute)
		keys(m, "esc")
		if tc.opened(m) || len(m.refusals.list) != 1 || !strings.Contains(text(m), "not joined:") {
			t.Errorf("%s closed: %q\n%s", name, refusals(m), text(m))
		}
		keys(m, "esc")
		if len(m.refusals.list) != 1 {
			t.Errorf("%s: the box closed at once", name)
		}
		step(m, settleTime)
		keys(m, "esc")
		if len(m.refusals.list) != 0 {
			t.Errorf("%s: after settleTime %q", name, refusals(m))
		}
	}
}

// C18 (F14): the usual hints are back once the box closed.
func TestRefusalHintsBack(t *testing.T) {
	for _, mode := range [][]string{nil, {"esc"}, {"esc", "h"}} {
		m, _ := refusalShell(Options{}, 100, 24, quietRec)
		keys(m, mode...)
		was := lastRow(m)
		feed(m, joinEnd(7, "lab", nope))
		if got := lastRow(m); !strings.Contains(got, "Enter ok") || strings.Contains(was, "Enter ok") {
			t.Errorf("%v: with the box %q, was %q", mode, got, was)
		}
		step(m, settleTime)
		keys(m, "enter")
		if got := lastRow(m); got != was {
			t.Errorf("%v: after it %q, want %q", mode, got, was)
		}
	}
}

// C10 (F7): the third retry_after of a /nick is a refusal.
func TestRefusalNickRateLimited(t *testing.T) {
	m, s, _ := localShell(true)
	enterLine(m, "/nick Ada")
	feed(m, outboxOf(failedWith(nickEntry(201, "Ada", client.Failed), client.Failure{Cause: client.RateLimited}, false)))
	if got := refusals(m); !slices.Equal(got, []string{"name not changed|/nick Ada|rate limited three times in a row"}) || m.notice != nil || !slices.Equal(s.discards, []uint64{201}) {
		t.Errorf("boxes %q, bar %q, discards %v", got, noteText(m), s.discards)
	}
}

// C10 (F7): what the client itself says of each kind of room write (an
// error with no code, a failure of the outbox's other causes) is the
// status bar's, never a box.
func TestRefusalNotForClientsOwn(t *testing.T) {
	own := &proto.Error{Message: client.ErrNoRooms}
	title, topic := client.RoomFields{Title: strp("x")}, client.RoomFields{Description: strp("x")}
	member := func(line string) func(t *testing.T) *Shell {
		return func(t *testing.T) *Shell { m, _, _ := inviteQueued(t, line); return m }
	}
	change := func(line string, f client.RoomFields) func(t *testing.T) *Shell {
		return func(t *testing.T) *Shell { m, _, _ := changeQueued(t, line, f); return m }
	}
	plain := func(*testing.T) *Shell { m, _ := refusalShell(Options{}, 100, 30, quietRec); return m }
	for name, tc := range map[string]struct {
		m      func(t *testing.T) *Shell
		end    tea.Msg
		failed client.OutboxEntry
	}{
		"join":   {plain, joinEnd(401, "lab", own), joinEntry(401, "lab", client.Failed)},
		"leave":  {plain, memberMsg(301, "ops", own), leaveEntry(301, "ops", client.Failed)},
		"create": {plain, createEnd(501, "", own), createEntry(501, "vault", false, client.Failed)},
		"nick": {plain, serverMsg{0, client.OutboxChanged{Names: []client.NameDone{{Key: 201, Name: "Ada", Err: own}}}},
			nickEntry(201, "Ada", client.Failed)},
		"invite": {member("/invite @carol"), memberEnd(701, true, "carol", own), memberEntry(701, true, "carol", client.Failed)},
		"remove": {member("/remove @carol"), memberEnd(701, false, "carol", own), memberEntry(701, false, "carol", client.Failed)},
		"rename": {change("/rename x", title), changeEnd(601, "ops", false, own), changeEntry(601, "ops", title, client.Failed)},
		"topic":  {change("/topic x", topic), changeEnd(601, "ops", false, own), changeEntry(601, "ops", topic, client.Failed)},
	} {
		for what, ev := range map[string]tea.Msg{
			"own error": tc.end,
			"too large": outboxOf(failedWith(tc.failed, client.Failure{Cause: client.TooLarge}, false)),
			"no answer": outboxOf(failedWith(tc.failed, client.Failure{Cause: client.Expired}, true)),
		} {
			m := tc.m(t)
			feed(m, ev)
			if got := refusals(m); got != nil || m.notice == nil || m.notice.st != stWarn {
				t.Errorf("%s, %s: boxes %q, bar %q", name, what, got, noteText(m))
			}
		}
	}
}
