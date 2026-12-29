package ui

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The reaction picker (slice M3.6a2, docs/briefs/M3.6a2.md): `+`, the REACT
// mode, the pick, the pending and failure rows, the help and the hint.

type reactCall struct {
	id            store.LogID
	room          string
	adds, removes []string
}

type reactLog struct {
	calls []reactCall
	err   error
}

// mineOf sets my set on message id of a view: its emojis, and whether the
// session holds it cut.
func mineOf(id int64, cut bool, emojis ...string) func(*client.RoomView) {
	return func(v *client.RoomView) {
		for i := range v.Rows {
			if v.Rows[i].Msg.ID == proto.LogID(id) {
				v.Rows[i].Mine = client.MySet{Emojis: emojis, Cut: cut}
			}
		}
	}
}

// behindOf is mineOf for a set that may be behind (N179).
func behindOf(id int64) func(*client.RoomView) {
	return func(v *client.RoomView) {
		for i := range v.Rows {
			if v.Rows[i].Msg.ID == proto.LogID(id) {
				v.Rows[i].Mine = client.MySet{Behind: true}
			}
		}
	}
}

// reactShell is outShell on a server that lists reactions, with the
// session's React recorded in place of the real one. mod changes the view.
func reactShell(o Options, w, h int, mod func(*client.RoomView), recs ...rec) (*Shell, *outbox, *reactLog) {
	m, s := outShell(o, w, h)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command", "reactions"}}}})
	if len(recs) == 0 {
		recs = []rec{adaRec, bobRec}
	}
	v := viewOf(recs...)
	v.RoomID = m.cur.id
	if mod != nil {
		mod(&v)
	}
	feed(m, serverMsg{0, v})
	l := &reactLog{}
	m.reactSend = func(i int, id store.LogID, room string, adds, removes []string) (uint64, error) {
		if l.err != nil {
			return 0, l.err
		}
		l.calls = append(l.calls, reactCall{id, room, adds, removes})
		return uint64(len(l.calls)), nil
	}
	return m, s, l
}

// reactEntry is a reaction of bob's message in the outbox.
func reactEntry(key uint64, st client.EntryState, adds, removes []string) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodReactions, State: st,
		React: &client.ReactInfo{Message: proto.LogID(bobRec.id), Adds: adds, Removes: removes, Room: "general"}}
}

// selBob selects bob's message, past the reaction rows under it.
func selBob(m *Shell) {
	keys(m, "up")
	for range 10 {
		if m.selOut() == nil {
			return
		}
		keys(m, "k")
	}
}

func noteIs(t *testing.T, m *Shell, want string) {
	t.Helper()
	if got := noteText(m); got != want {
		t.Errorf("note %q, want %q", got, want)
	}
}

// C1, C9 (B1, B5): `+` opens the picker: the badge, the title with the
// author, the recent line, the hint with `: search` (M3.6a3, B10).
func TestReactOpens(t *testing.T) {
	for _, w := range []int{100, 44} {
		m, _, l := reactShell(Options{}, w, 24, nil)
		keys(m, "up", "+")
		if m.top() != modeReact || !m.selecting() || m.react == nil || badges(m) != "WRITE>MESSAGES>REACT" {
			t.Fatalf("width %d: stack %s", w, badges(m))
		}
		s := plainScreen(m)
		flat := strings.Join(strings.Fields(strings.ReplaceAll(s, "\uFE0F", "")), " ")
		for _, want := range []string{"react to Bob", "Esc close", "1 👍 2 ❤ 3 😂 4 🎉 5 👀"} {
			if !strings.Contains(flat, want) {
				t.Errorf("width %d: no %q:\n%s", w, want, s)
			}
		}
		if st := lastRow(m); !strings.Contains(st, " REACT ") || w >= 60 && !strings.Contains(st, "1–5 pick · : search · Esc close") {
			t.Errorf("width %d: status %q", w, st)
		}
		if len(l.calls) != 0 {
			t.Error("`+` sent something")
		}
		checkGrid(t, m, w, 24)
		keys(m, "esc")
		if m.top() != modeSelection || m.react != nil || strings.Contains(plainScreen(m), "react to") {
			t.Errorf("width %d: Esc: %s", w, badges(m))
		}
	}
}

// C2: the goldens, at the mockup's widths, with marks, and in ASCII.
func TestReactPickerGolden(t *testing.T) {
	mine := mineOf(bobRec.id, false, "👍", "🎉")
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		mod  func(*client.RoomView)
		run  func(m *Shell)
	}{
		{"open44", Options{}, 44, 19, nil, nil},
		{"open72", Options{}, 72, 19, nil, nil},
		{"marks44", Options{}, 44, 19, mine, nil},
		{"marks72", Options{}, 72, 19, mine, nil},
		{"ascii72", Options{ASCII: true, NoColor: true}, 72, 19, mine, nil},
		{"pending72", Options{}, 72, 19, mine, func(m *Shell) {
			feed(m, outboxOf(reactEntry(1, client.Queued, []string{"❤️"}, nil), reactEntry(2, client.Queued, nil, []string{"👍"})))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := reactShell(tc.o, tc.w, tc.h, tc.mod)
			keys(m, "up", "+")
			if tc.run != nil {
				tc.run(m)
			}
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C3, C4 (B4): a digit sends the emoji as an add, closes the picker and
// leaves the selection on the message; the pick moves to the front of the
// recent list, with no repeats, and the list is the shell's for every
// server.
func TestReactPick(t *testing.T) {
	m, _, l := reactShell(Options{}, 100, 24, nil)
	keys(m, "up")
	sel := m.pv.sel
	keys(m, "+", "3")
	if len(l.calls) != 1 || l.calls[0].id != proto.LogID(bobRec.id) || !slices.Equal(l.calls[0].adds, []string{"😂"}) || len(l.calls[0].removes) != 0 || l.calls[0].room != "g" {
		t.Fatalf("calls %+v", l.calls)
	}
	if m.top() != modeSelection || m.react != nil || m.pv.sel != sel || strings.Contains(plainScreen(m), "react to") {
		t.Errorf("after the pick: %s, selection moved %v", badges(m), m.pv.sel != sel)
	}
	if want := []string{"😂", "👍", "❤️", "🎉", "👀"}; !slices.Equal(m.reactRecent, want) {
		t.Errorf("recent %q", m.reactRecent)
	}
	keys(m, "+", "4") // 🎉 is now fourth
	keys(m, "+", "1") // and 🎉 is first
	if want := []string{"🎉", "😂", "👍", "❤️", "👀"}; !slices.Equal(m.reactRecent, want) {
		t.Errorf("recent %q", m.reactRecent)
	}
	if len(l.calls) != 3 || !slices.Equal(l.calls[2].adds, []string{"🎉"}) {
		t.Errorf("calls %+v", l.calls)
	}
	// A refused pick moves nothing in the list.
	keys(m, "+")
	m.servers[0].caps = []string{"rooms"}
	keys(m, "5")
	if len(l.calls) != 3 || m.reactRecent[0] != "🎉" {
		t.Errorf("refused pick: calls %d, recent %q", len(l.calls), m.reactRecent)
	}
}

// C5 (B4): the marks show my set as it will be: a pending add is marked, a
// pending remove is not; a marked emoji is removed by its digit.
func TestReactMarksAndRemove(t *testing.T) {
	mark := func(m *Shell) string {
		for _, l := range strings.Split(plainScreen(m), "\n") {
			if strings.Contains(l, "1 ") && strings.Contains(l, "👀") {
				return strings.ReplaceAll(l, "\uFE0F", "")
			}
		}
		return ""
	}
	m, _, l := reactShell(Options{}, 100, 24, mineOf(bobRec.id, false, "👍", "🎉"))
	feed(m, outboxOf(reactEntry(1, client.Queued, []string{"👀"}, nil), reactEntry(2, client.Sending, nil, []string{"🎉"}),
		failed(reactEntry(3, client.Failed, []string{"😂"}, nil), client.Rejected)))
	selBob(m)
	keys(m, "+")
	if got := mark(m); !strings.Contains(got, "1 [👍]") || !strings.Contains(got, "3 😂") || !strings.Contains(got, "4 🎉") || !strings.Contains(got, "5 [👀]") {
		t.Errorf("recent line %q", got)
	}
	pick := func(e string) {
		t.Helper()
		keys(m, "+", strconv.Itoa(slices.Index(m.reactRecent, e)+1))
	}
	pick("👍") // marked: a remove
	if len(l.calls) != 1 || len(l.calls[0].adds) != 0 || !slices.Equal(l.calls[0].removes, []string{"👍"}) {
		t.Errorf("calls %+v", l.calls)
	}
	pick("👀") // marked by a pending add: a remove
	if len(l.calls) != 2 || !slices.Equal(l.calls[1].removes, []string{"👀"}) {
		t.Errorf("calls %+v", l.calls)
	}
	pick("🎉") // removed by a pending remove: an add again
	if len(l.calls) != 3 || !slices.Equal(l.calls[2].adds, []string{"🎉"}) {
		t.Errorf("calls %+v", l.calls)
	}
}

// C7 (B2): each refusal, in its order, says so in the bar and changes
// nothing else.
func TestReactRefusals(t *testing.T) {
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		recs []rec
		mod  func(*client.RoomView)
		prep func(m *Shell)
		want string
	}{
		{"deleted", []rec{adaRec, gone}, nil, nil, "can't react to a deleted message"},
		{"deleted before the server", []rec{adaRec, gone}, nil, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "can't react to a deleted message"},
		{"not connected yet", nil, nil, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "not connected yet"},
		{"no reactions", nil, nil, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow reactions"},
		{"cut", nil, mineOf(bobRec.id, true), nil, "can't react: this message has more reactions than the client keeps"},
		{"no reactions and cut", nil, mineOf(bobRec.id, true), func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow reactions"},
		{"behind", nil, behindOf(bobRec.id), nil, "can't react: later history isn't loaded"},
		{"cut and behind", nil, func(v *client.RoomView) {
			behindOf(bobRec.id)(v)
			for i := range v.Rows {
				v.Rows[i].Mine.Cut = v.Rows[i].Mine.Behind
			}
		}, nil, "can't react: this message has more reactions than the client keeps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := reactShell(Options{}, 100, 24, tc.mod, tc.recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, "up", "+")
			noteIs(t, m, tc.want)
			if m.top() != modeSelection || m.react != nil || len(l.calls) != 0 || len(m.draft) != 0 {
				t.Errorf("mode %s, calls %d", badges(m), len(l.calls))
			}
		})
	}
}

// C7 (B2): `+` does nothing on a row that is no message; with a reaction
// pending on the message, it opens the picker.
func TestReactNothingOnOtherRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		outs []client.OutboxEntry
		sel  []string
	}{
		{"unsent post", []client.OutboxEntry{post(1, "waiting", client.Queued)}, []string{"up"}},
		{"save row", []client.OutboxEntry{saveOf(1, "new words", client.Queued)}, []string{"up", "k"}},
		{"pending reaction", []client.OutboxEntry{reactEntry(1, client.Queued, []string{"👍"}, nil)}, []string{"up"}},
		{"failed reaction", []client.OutboxEntry{failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Rejected)}, []string{"up"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := reactShell(Options{}, 100, 24, nil)
			feed(m, outboxOf(tc.outs...))
			keys(m, tc.sel...)
			keys(m, "+")
			if m.top() != modeSelection || m.react != nil || noteText(m) != "" {
				t.Errorf("mode %s, note %q", badges(m), noteText(m))
			}
		})
	}
	m, _, _ := reactShell(Options{}, 100, 24, nil)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up", "+")
	if m.top() != modeSelection || noteText(m) != "" {
		t.Errorf("notice: mode %s, note %q", badges(m), noteText(m))
	}
	// A second reaction while one is pending is allowed.
	m, _, _ = reactShell(Options{}, 100, 24, nil)
	feed(m, outboxOf(reactEntry(1, client.Queued, []string{"👍"}, nil)))
	selBob(m)
	keys(m, "+")
	if m.top() != modeReact {
		t.Errorf("a second reaction: mode %s", badges(m))
	}
}

// C8 (B3): the pick checks again, closes the picker either way, and a
// refused pick sends nothing.
func TestReactRechecks(t *testing.T) {
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		prep func(m *Shell)
		want string
	}{
		{"deleted meanwhile", func(m *Shell) { feed(m, replyView(m, adaRec, gone)) }, "can't react to a deleted message"},
		{"capability lost", func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow reactions"},
		{"cut meanwhile", func(m *Shell) {
			v := viewOf(adaRec, bobRec)
			v.RoomID = m.cur.id
			mineOf(bobRec.id, true)(&v)
			feed(m, serverMsg{0, v})
		}, "can't react: this message has more reactions than the client keeps"},
		{"behind meanwhile", func(m *Shell) {
			v := viewOf(adaRec, bobRec)
			v.RoomID = m.cur.id
			behindOf(bobRec.id)(&v)
			feed(m, serverMsg{0, v})
		}, "can't react: later history isn't loaded"},
		{"another account", func(m *Shell) { m.panes[m.cur].view.You = "carol" }, "nothing sent: you are signed in as another account now"},
		{"signed out", func(m *Shell) { m.reactSend = nil; m.servers[0].session = nil }, "Example Chat is not signed in: nothing sent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := reactShell(Options{}, 100, 24, nil)
			keys(m, "up", "+")
			tc.prep(m)
			keys(m, "2")
			if got := strings.TrimPrefix(noteText(m), "! "); got != tc.want {
				t.Errorf("note %q, want %q", got, tc.want)
			}
			if m.top() != modeSelection || m.react != nil || len(l.calls) != 0 || m.reactRecent != nil && m.reactRecent[0] != "👍" {
				t.Errorf("mode %s, calls %d, recent %q", badges(m), len(l.calls), m.reactRecent)
			}
		})
	}
}

// A sending error says so and closes the picker.
func TestReactSendError(t *testing.T) {
	m, _, l := reactShell(Options{}, 100, 24, nil)
	l.err = &proto.TooLargeError{Size: 3 << 20}
	keys(m, "up", "+", "1")
	if m.top() != modeSelection || !strings.Contains(noteText(m), "too long to send") {
		t.Errorf("mode %s, note %q", badges(m), noteText(m))
	}
	l.err = client.ErrNoReaction
	keys(m, "+", "1")
	if m.top() != modeSelection || !strings.Contains(noteText(m), "not sent") {
		t.Errorf("mode %s, note %q", badges(m), noteText(m))
	}
}

// C9 (B5): on the recent line every key but 1–5, `:` (M3.6a3) and Esc does
// nothing, and a tap does nothing.
func TestReactKeys(t *testing.T) {
	m, _, l := reactShell(Options{}, 100, 24, nil)
	keys(m, "up", "+")
	before := screen(m)
	for _, k := range []string{"?", "a", "j", "k", "up", "down", "enter", "tab", "6", "0", "+", "r", "e", "x", "d", "M", "g", "G", "space", "backspace", "left", "right", "ctrl+k", "f1", "f2", "f3", "shift+up", "pgup"} {
		keys(m, k)
		if m.top() != modeReact || len(l.calls) != 0 || m.react == nil {
			t.Fatalf("key %q: mode %s, calls %d", k, badges(m), len(l.calls))
		}
	}
	if len(m.draft) != 0 || screen(m) != before {
		t.Errorf("a key changed the screen")
	}
	x, y, ok := paneCell(m, "deploy is done")
	if !ok {
		t.Fatal("no pane row")
	}
	feed(m, tapAt(x, y)...)
	if m.top() != modeReact || len(l.calls) != 0 {
		t.Errorf("tap: mode %s", badges(m))
	}
	keys(m, "esc")
	if m.top() != modeSelection {
		t.Errorf("Esc: mode %s", badges(m))
	}
}

// C10 (B6): the pending rows under the message, with their words and keys,
// and no `e`; d discards.
func TestReactPendingRows(t *testing.T) {
	stalled := reactEntry(1, client.Sending, []string{"👍"}, nil)
	stalled.NoReply, stalled.Stalled = true, true
	rate := reactEntry(1, client.Queued, []string{"👍"}, nil)
	rate.RetryAt = time.Now().Add(time.Hour)
	held := reactEntry(1, client.Queued, []string{"👍"}, nil)
	held.Held = true
	maybe := reactEntry(1, client.Queued, nil, []string{"👍"})
	maybe.MayBePosted = true
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		words string
		keys  string
		off   bool // the server is not live
	}{
		{"adding", reactEntry(1, client.Sending, []string{"👍"}, nil), "adding 👍…", "d discard", false},
		{"removing", reactEntry(1, client.Queued, nil, []string{"🎉"}), "removing 🎉…", "d discard", false},
		{"offline", reactEntry(1, client.Queued, []string{"👍"}, nil), "adding 👍… (offline)", "d discard", true},
		{"maybe", maybe, "removing 👍… — it may have been removed already", "d discard", false},
		{"stalled", stalled, "adding 👍: no reply yet", "R retry · d discard", false},
		{"held", held, "waiting for the message above", "R retry the one above · d discard", false},
		{"rate limited", rate, "rate limited — sending again", "d discard", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := reactShell(Options{}, 100, 30, nil)
			if !tc.off {
				m.servers[0].state = client.Live
			} else {
				m.servers[0].state = client.Backoff
			}
			feed(m, outboxOf(tc.e))
			keys(m, "up")
			rows := strings.Split(plainScreen(m), "\n")
			found := false
			for i, l := range rows {
				if strings.Contains(strings.ReplaceAll(l, "\uFE0F", ""), strings.ReplaceAll(tc.words, "\uFE0F", "")) {
					found = true
					if i == 0 || !strings.Contains(strings.Join(rows[:i], "\n"), "all quiet on #ops") {
						t.Errorf("not under the message:\n%s", plainScreen(m))
					}
				}
			}
			if !found {
				t.Fatalf("no row %q:\n%s", tc.words, plainScreen(m))
			}
			// The row is selected; its keys are the bar's, never `e`.
			if st := lastRow(m); !strings.Contains(st, tc.keys) || strings.Contains(st, "e edit") {
				t.Errorf("status %q, want %q", st, tc.keys)
			}
			if st := lastRow(m); strings.Contains(st, "R retry") != strings.Contains(tc.keys, "R retry") {
				t.Errorf("status %q, want R as in %q", st, tc.keys)
			}
			o := m.selOut()
			if o == nil || o.edit {
				t.Fatalf("selected row %+v", o)
			}
			keys(m, "e")
			if m.editing() || len(m.draft) != 0 {
				t.Error("e edited a reaction")
			}
			s.discards = nil
			m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
				s.discards = append(s.discards, key)
				return tc.e, true
			}
			keys(m, "x")
			if !slices.Equal(s.discards, []uint64{1}) {
				t.Errorf("discards %v", s.discards)
			}
			if strings.Contains(plainScreen(m), "adding") || strings.Contains(plainScreen(m), "removing") {
				t.Errorf("the row stayed:\n%s", plainScreen(m))
			}
		})
	}
}

// A key as long as a server may send, which the `:` search can pick, is
// cut in the row of its reaction, pending and failed: not wrapped over the
// pane (found by the code review of M3.6a3).
func TestReactLongKeyRow(t *testing.T) {
	long := strings.Repeat("a", 500)
	stalled := reactEntry(1, client.Sending, []string{long}, nil)
	stalled.NoReply, stalled.Stalled = true, true
	gone := failed(reactEntry(1, client.Failed, nil, []string{long}), client.Rejected)
	gone.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	gone.React.Message = 1 // no message of the view: at the room's bottom
	for _, tc := range []struct {
		name string
		e    client.OutboxEntry
		want string // what the row still says after the key
	}{
		{"adding", reactEntry(1, client.Sending, []string{long}, nil), ""},
		{"removing", reactEntry(1, client.Queued, nil, []string{long}), ""},
		{"stalled", stalled, "no reply yet"},
		{"failed at the bottom", gone, "failed: no (denied)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := reactShell(Options{}, 100, 30, nil)
			feed(m, outboxOf(tc.e))
			s := plainScreen(m)
			if n := strings.Count(s, "a"); !strings.Contains(s, strings.Repeat("a", 40)) || n > 150 {
				t.Errorf("%d a's:\n%s", n, s)
			}
			if !strings.Contains(strings.Join(strings.Fields(s), " "), tc.want) {
				t.Errorf("no %q:\n%s", tc.want, s)
			}
		})
	}
}

// C11 (B7): each failure's words and keys.
func TestReactFailureRows(t *testing.T) {
	rej := failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Rejected)
	rej.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no reactions here"}
	withMaybe := func(e client.OutboxEntry) client.OutboxEntry { e.MayBePosted = true; return e }
	other := failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.OtherUser)
	other.Failure.MadeAs = "carol"
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		words string
		keys  string
	}{
		{"server", rej, "failed: no reactions here (denied)", "R retry · d discard"},
		{"cut", failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.SetCut), "can't react: this message has more reactions than the client keeps", "d discard"},
		{"no reactions", failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.NoReactions), "failed: this server doesn't allow reactions now", "d discard"},
		{"no reactions maybe", withMaybe(failed(reactEntry(1, client.Failed, nil, []string{"👍"}), client.NoReactions)), "failed: this server doesn't allow reactions now; it may have been removed already", "d discard"},
		{"changed", failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Changed), "failed: deleted meanwhile", "d discard"},
		{"expired", withMaybe(failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Expired)), "may not have been sent: no answer before the connection dropped", "R retry · d discard"},
		{"invalid reply", withMaybe(failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.InvalidReply)), "may not have been sent: the server's answer was not understood", "R retry · d discard"},
		{"other user", other, "failed: signed in as another user", "d discard"},
		{"behind", failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.SetBehind), "can't react: later history isn't loaded", "R retry · d discard"},
		{"behind maybe added", withMaybe(failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.SetBehind)), "can't react: later history isn't loaded; it may have been added already", "R retry · d discard"},
		{"behind maybe removed", withMaybe(failed(reactEntry(1, client.Failed, nil, []string{"👍"}), client.SetBehind)), "can't react: later history isn't loaded; it may have been removed already", "R retry · d discard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := reactShell(Options{}, 120, 30, nil)
			m.servers[0].youID = "lars"
			feed(m, outboxOf(tc.e))
			keys(m, "up")
			if !strings.Contains(plainScreen(m), tc.words) {
				t.Fatalf("no %q:\n%s", tc.words, plainScreen(m))
			}
			if st := lastRow(m); !strings.Contains(st, tc.keys) || strings.Contains(st, "e edit") || tc.keys == "d discard" && strings.Contains(st, "R retry") {
				t.Errorf("status %q, want %q", st, tc.keys)
			}
			if o := m.selOut(); o == nil || o.edit || o.retry != strings.Contains(tc.keys, "R retry") {
				t.Errorf("row %+v", o)
			}
		})
	}
}

// C12 (B8): a reaction whose message the pane lacks is a row at the
// bottom, with d discard only.
func TestReactBottomRow(t *testing.T) {
	m, _, _ := reactShell(Options{}, 120, 30, nil)
	e := reactEntry(1, client.Queued, []string{"👍"}, nil)
	e.React.Message = 999
	feed(m, outboxOf(e))
	if !strings.Contains(plainScreen(m), "adding 👍 to a message no longer loaded…") {
		t.Fatalf("no bottom row:\n%s", plainScreen(m))
	}
	keys(m, "up")
	if o := m.selOut(); o == nil || o.under || o.retry || o.edit {
		t.Fatalf("row %+v", o)
	}
	if st := lastRow(m); !strings.Contains(st, "d discard") || strings.Contains(st, "R retry") {
		t.Errorf("status %q", st)
	}
	f := failed(e, client.Rejected)
	f.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	feed(m, outboxOf(f))
	if !strings.Contains(plainScreen(m), "adding 👍 to a message no longer loaded — failed: no (denied)") {
		t.Errorf("failed bottom row:\n%s", plainScreen(m))
	}
	if st := lastRow(m); !strings.Contains(st, "d discard") || strings.Contains(st, "R retry") {
		t.Errorf("status %q", st)
	}
	// Each waiting state says it is a reaction too (found by the second
	// code review: rate limited or held, the row had only the wait's words).
	rate, held, stalled := e, e, e
	rate.RetryAt = time.Now().Add(time.Hour)
	held.Held = true
	stalled.State, stalled.NoReply, stalled.Stalled = client.Sending, true, true
	for _, tc := range []struct {
		e     client.OutboxEntry
		words string
	}{
		{rate, "adding 👍 to a message no longer loaded — rate limited — sending again"},
		{held, "adding 👍 to a message no longer loaded — waiting for the message above"},
		{stalled, "adding 👍 to a message no longer loaded: no reply yet"},
	} {
		feed(m, outboxOf(tc.e))
		if !strings.Contains(plainScreen(m), tc.words) {
			t.Errorf("no %q:\n%s", tc.words, plainScreen(m))
		}
		if st := lastRow(m); !strings.Contains(st, "d discard") || strings.Contains(st, "R retry") {
			t.Errorf("%q: status %q", tc.words, st)
		}
	}
}

// C13: the reactions row does not change until the server's record comes:
// a pending reaction draws a row, and the totals row is what it was.
func TestReactRowUnchanged(t *testing.T) {
	bob := bobRec
	bob.reactions = map[string][]string{"carol": {"👍"}}
	m, _, _ := reactShell(Options{}, 100, 30, nil, adaRec, bob)
	row := func() string {
		for _, l := range strings.Split(plainScreen(m), "\n") {
			if strings.Contains(l, "👍") && strings.Contains(l, "1") {
				return l
			}
		}
		return ""
	}
	before := row()
	if before == "" {
		t.Fatalf("no reactions row:\n%s", plainScreen(m))
	}
	feed(m, outboxOf(reactEntry(1, client.Queued, []string{"👍"}, nil)))
	if got := row(); got != before {
		t.Errorf("reactions row %q, was %q", got, before)
	}
}

// C14: the help lists `+` only while the focused server lists reactions.
func TestReactHelpGating(t *testing.T) {
	lists := func(m *Shell) bool {
		for _, l := range m.helpRows(80) {
			if strings.Contains(ansi.Strip(l.styled(true, true)), "React to the message") {
				return true
			}
		}
		return false
	}
	m, _, _ := reactShell(Options{}, 100, 30, nil)
	if !lists(m) {
		t.Error("not listed with reactions")
	}
	m.servers[0].caps = []string{"rooms"}
	if lists(m) {
		t.Error("listed without reactions")
	}
	m.servers[0].hasStatusKnown = false
	m.servers[0].caps = nil
	if lists(m) {
		t.Error("listed before a server frame")
	}
}

// C15: the selection hint has `+ react` after `r reply`, only with
// reactions and on a message `+` works on.
func TestReactSelectionHint(t *testing.T) {
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	m, _, _ := reactShell(Options{}, 100, 30, nil)
	keys(m, "up")
	if st := lastRow(m); !strings.Contains(st, "r reply · + react · j/k move") {
		t.Errorf("status %q", st)
	}
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "j")
	if st := lastRow(m); strings.Contains(st, "+ react") {
		t.Errorf("on an unsent post: %q", st)
	}
	m, _, _ = reactShell(Options{}, 100, 30, nil)
	m.servers[0].caps = []string{"rooms"}
	keys(m, "up")
	if st := lastRow(m); strings.Contains(st, "+ react") || !strings.Contains(st, "r reply") {
		t.Errorf("without reactions: %q", st)
	}
	m, _, _ = reactShell(Options{}, 100, 30, nil, adaRec, gone)
	keys(m, "up")
	if st := lastRow(m); strings.Contains(st, "+ react") || strings.Contains(st, "r reply") {
		t.Errorf("on a tombstone: %q", st)
	}
	// My set held cut (N37): `+` is refused, so the hint lacks it.
	m, _, _ = reactShell(Options{}, 100, 30, mineOf(bobRec.id, true))
	keys(m, "up")
	if st := lastRow(m); strings.Contains(st, "+ react") || !strings.Contains(st, "r reply") {
		t.Errorf("on a cut set: %q", st)
	}
	// Too narrow for both: `r reply` stays, as it did without reactions.
	m, _, _ = reactShell(Options{}, 60, 24, nil)
	keys(m, "up")
	if st := lastRow(m); strings.Contains(st, "+ react") || !strings.Contains(st, "r reply · ? help · i write") {
		t.Errorf("at 60 columns: %q", st)
	}
	// On a message that folds, a bar too narrow for all three drops
	// `+ react` first: the fold hint stays where it fitted before (found
	// by the second code review).
	long := bobRec
	long.text = lines(40)
	for _, tc := range []struct {
		w    int
		want string
	}{
		{74, "Enter unfold · r reply · ? help · i write"},
		{78, "Enter unfold · r reply · ? help · i write"},
		{100, "Enter unfold · r reply · + react · "},
	} {
		m, _, _ = reactShell(Options{}, tc.w, 30, nil, adaRec, long)
		keys(m, "up")
		if st := lastRow(m); !strings.Contains(st, tc.want) {
			t.Errorf("a long message at %d columns: %q, want %q", tc.w, st, tc.want)
		}
		keys(m, "enter")
		if st, want := lastRow(m), strings.Replace(tc.want, "unfold", "fold", 1); !strings.Contains(st, want) {
			t.Errorf("unfolded at %d columns: %q, want %q", tc.w, st, want)
		}
	}
}

// The title names the author as the pane does, a message without a `from`
// too (found by the second code review: it named nobody).
func TestReactTitleNoFrom(t *testing.T) {
	anon := bobRec
	anon.extra = map[string]any{"from": nil}
	m, _, _ := reactShell(Options{}, 100, 30, nil, adaRec, anon)
	keys(m, "up", "+")
	if s := plainScreen(m); !strings.Contains(s, " react to ? ") {
		t.Errorf("title:\n%s", s)
	}
}

// Closing the picker puts the pane back where it was, when the box had
// scrolled it to keep the message in view (found by the second code
// review: Esc left it three rows further down).
func TestReactPutsViewBack(t *testing.T) {
	var recs []rec
	for i := range 30 {
		recs = append(recs, rec{id: at(0, 9, i), from: "bob", name: "Bob", text: "line " + strconv.Itoa(i)})
	}
	newer := rec{id: at(0, 9, 40), from: "bob", name: "Bob", text: "just came"}
	view := func(m *Shell, recs ...rec) {
		v := viewOf(recs...)
		v.RoomID = m.cur.id
		feed(m, serverMsg{0, v})
	}
	// open has the lowest message that `j` reaches from the top without
	// scrolling selected (line 11, a blank row below it), and the picker
	// open, which moves the view.
	open := func(t *testing.T) (*Shell, *reactLog, string) {
		m, _, l := reactShell(Options{}, 100, 20, nil, recs...)
		keys(m, "up", "g")
		w, n := m.paneSize()
		top := m.pv
		for {
			was := plainScreen(m)
			sel := m.pv.sel
			keys(m, "j")
			if m.pv.anchor != top.anchor || m.pv.delta != top.delta {
				keys(m, "g")
				for m.pv.sel != sel {
					keys(m, "j")
				}
				if plainScreen(m) != was {
					t.Fatalf("not back at the top:\n%s", plainScreen(m))
				}
				break
			}
		}
		want := strings.Join(paneText(m, w, n), "\n")
		keys(m, "+")
		if m.top() != modeReact || m.pv.anchor == top.anchor && m.pv.delta == top.delta {
			t.Fatalf("the picker did not move the view:\n%s", plainScreen(m))
		}
		return m, l, want
	}
	now := func(m *Shell) string {
		w, n := m.paneSize()
		return strings.Join(paneText(m, w, n), "\n")
	}
	t.Run("esc", func(t *testing.T) {
		m, _, want := open(t)
		keys(m, "esc")
		if got := now(m); got != want {
			t.Errorf("after Esc:\n%s\nwant\n%s", got, want)
		}
	})
	t.Run("a pick that sends nothing", func(t *testing.T) {
		m, l, want := open(t)
		l.err = errors.New("no")
		keys(m, "1")
		if got := now(m); got != want {
			t.Errorf("after the pick:\n%s\nwant\n%s", got, want)
		}
	})
	t.Run("a message came, then esc", func(t *testing.T) {
		m, _, want := open(t)
		view(m, append(slices.Clone(recs), newer)...)
		keys(m, "esc")
		if got := now(m); got != want {
			t.Errorf("after Esc:\n%s\nwant\n%s", got, want)
		}
	})
	t.Run("the message went, then esc", func(t *testing.T) {
		m, _, _ := open(t)
		sel := m.pv.sel
		view(m, slices.DeleteFunc(slices.Clone(recs), func(r rec) bool { return store.LogID(r.id) == sel.id })...)
		at := now(m)
		keys(m, "esc")
		if got := now(m); m.pv.sel == sel || !strings.HasPrefix(got, strings.TrimRight(at, "\n ")) {
			t.Errorf("after Esc:\n%s\nwas\n%s", got, at)
		}
	})
	t.Run("a resize, then esc", func(t *testing.T) {
		m, _, _ := open(t)
		sel := m.pv.sel
		feed(m, tea.WindowSizeMsg{Width: 72, Height: 14})
		keys(m, "esc")
		if m.pv.sel != sel || !strings.Contains(now(m), m.selItem().m.Body.Text.V) {
			t.Errorf("the selected message left the view:\n%s", now(m))
		}
		checkGrid(t, m, 72, 14)
	})
	// At the newest rows, a message near the pane's top selected: the
	// picker leaves them, and Esc ends as if it had never opened. One row
	// below the first in view, the selection lets a new message scroll in,
	// so the pane goes on following.
	for _, c := range []struct {
		name  string
		below int
		came  bool
	}{
		{"first in view", 0, false},
		{"first in view, a message came", 0, true},
		{"second in view, a message came", 1, true},
	} {
		t.Run("at the newest rows: "+c.name, func(t *testing.T) {
			run := func(picker bool) string {
				m, _, _ := reactShell(Options{}, 100, 20, nil, recs...)
				keys(m, "up")
				up := 0
				for ; m.pv.bottom; up++ {
					keys(m, "k")
				}
				keys(m, "G")
				for range up - 1 - c.below {
					keys(m, "k")
				}
				if !m.pv.bottom {
					t.Fatal("not at the newest rows")
				}
				if picker {
					keys(m, "+")
					if m.pv.bottom {
						t.Fatal("the picker left the pane at the newest rows")
					}
				}
				if c.came {
					view(m, append(slices.Clone(recs), newer)...)
				}
				if picker {
					keys(m, "esc")
				}
				return plainScreen(m)
			}
			if got, want := run(true), run(false); got != want {
				t.Errorf("after Esc:\n%s\nwant, as without the picker,\n%s", got, want)
			}
		})
	}
	// A reaction that is sent keeps the rows the box showed: its own row
	// comes under the message, in view.
	t.Run("a pick", func(t *testing.T) {
		m, _, l := reactShell(Options{}, 100, 20, nil, recs...)
		keys(m, "up", "g")
		for range 13 {
			keys(m, "j")
		}
		w, n := m.paneSize()
		if rows := paneText(m, w, n); len(rows) != n || !strings.Contains(rows[n-1], "line 13") {
			t.Fatalf("line 13 is not on the last pane row:\n%s", plainScreen(m))
		}
		keys(m, "+", "1")
		if len(l.calls) != 1 {
			t.Fatalf("calls %+v", l.calls)
		}
		e := reactEntry(1, client.Sending, []string{"👍"}, nil)
		e.React.Message = proto.LogID(m.pv.sel.id)
		feed(m, outboxOf(e))
		if !strings.Contains(plainScreen(m), "adding 👍…") {
			t.Errorf("the reaction's row is out of view:\n%s", plainScreen(m))
		}
	})
}

// paneText is the pane's rows as plain text, without the selection's marks.
func paneText(m *Shell, w, n int) []string {
	var out []string
	c, top, _, _ := m.paneWindow(w, n)
	for _, r := range c.rows[top:min(top+n, len(c.rows))] {
		out = append(out, ansi.Strip(r.l.styled(true, true)))
	}
	return out
}

// C16: the pane keeps the message in view above the box, scrolling if it
// must, at the shortest heights the box fits.
func TestReactKeepsMessageInView(t *testing.T) {
	for _, h := range []int{24, 14, 12, 10} {
		m, _, _ := reactShell(Options{}, 72, h, nil)
		keys(m, "up", "+")
		s := plainScreen(m)
		if !strings.Contains(s, "all quiet on #ops") || !strings.Contains(s, "react to Bob") {
			t.Errorf("height %d:\n%s", h, s)
		}
		checkGrid(t, m, 72, h)
		keys(m, "esc")
		if !strings.Contains(plainScreen(m), "all quiet on #ops") {
			t.Errorf("height %d after Esc:\n%s", h, plainScreen(m))
		}
	}
	// A message above, with a taller one under it: selected, the first stays.
	m, _, _ := reactShell(Options{}, 44, 14, nil)
	keys(m, "up", "k", "+")
	if s := plainScreen(m); !strings.Contains(s, "deploy is done") {
		t.Errorf("older message:\n%s", s)
	}
}

// C17 (S-M11): a hostile author name draws nothing unsafe in the title,
// and the marker after it shows.
func TestReactHostile(t *testing.T) {
	run := func(h string) *Shell {
		var f struct {
			From proto.User `json:"from"`
		}
		frame := `{"from":{"user_id":"mal","name":"` + hostile.JSON(h) + `MARK"}}`
		if err := proto.Unmarshal([]byte(frame), &f); err != nil {
			t.Fatal(err)
		}
		target := rec{id: at(4, 14, 28), from: "mal", name: f.From.Name.V, text: "hello"}
		m, _, _ := reactShell(Options{}, 100, 30, nil, adaRec, target)
		keys(m, "up", "+")
		return m
	}
	plain := screen(run(""))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m := run(h)
		s := screen(m)
		var title string
		for _, l := range strings.Split(ansi.Strip(s), "\n") {
			if strings.Contains(l, "react to") {
				title = l
			}
		}
		if title == "" || !strings.Contains(title, "MARK") && h != hostile.All {
			t.Errorf("title %q", title)
		}
		hostile.Check(t, "react", s, hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
	}
}

// The picker goes with the one box: the stack and the key table know it.
func TestReactGateRow(t *testing.T) {
	if gateClassOf[gaReactSend] != gcWrite {
		t.Error("gaReactSend is not a write")
	}
	if got := modeReact.badge(); got != "REACT" || badgeStyle(modeReact) != badgeInput {
		t.Errorf("badge %q", got)
	}
}

// C4: one recent list for the run and every server: a pick on one server
// is first in the picker of another. It is the shell's memory only: a new
// run starts with the default list, and nothing is written.
func TestReactRecentAcrossServers(t *testing.T) {
	dirs := []string{t.TempDir(), t.TempDir(), t.TempDir()}
	t.Setenv("HOME", dirs[0])
	t.Setenv("XDG_CONFIG_HOME", dirs[1])
	t.Setenv("XDG_STATE_HOME", dirs[2])
	m, _, l := reactShell(Options{}, 100, 24, nil)
	keys(m, "up", "+", "3", "esc") // 😂 on the first server
	feed(m, serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home Lab", Capabilities: []string{"history", "reactions"}}}})
	m.goTo(roomRef{1, "rm-4f2a91"})
	v := viewOf(adaRec, bobRec)
	v.RoomID = m.cur.id
	feed(m, serverMsg{1, v})
	keys(m, "up", "+")
	if m.cur.srv != 1 || m.react == nil {
		t.Fatalf("no picker on the second server: %+v, %s", m.cur, badges(m))
	}
	if s := strings.ReplaceAll(plainScreen(m), "\uFE0F", ""); !strings.Contains(s, "1 😂") || !strings.Contains(s, "2 👍") {
		t.Errorf("the second server's list:\n%s", s)
	}
	keys(m, "1")
	if len(l.calls) != 2 || !slices.Equal(l.calls[1].adds, []string{"😂"}) {
		t.Errorf("calls %+v", l.calls)
	}
	for _, d := range dirs {
		if es, err := os.ReadDir(d); err != nil || len(es) != 0 {
			t.Errorf("written to disk: %v, %v", es, err)
		}
	}
	if again, _, _ := reactShell(Options{}, 100, 24, nil); !slices.Equal(again.recentEmojis(), recentDefault) {
		t.Errorf("a new run's list %q", again.recentEmojis())
	}
}

// C7 (B2): `+` does nothing on the other rows that are no message: a gap,
// an older row and a state row, a sent row and a command's. The unread
// divider is no row the selection lands on (it is drawn as part of the
// first unread message's lines, partDivider).
func TestReactNothingOnStateRows(t *testing.T) {
	check := func(t *testing.T, m *Shell, l *reactLog) {
		t.Helper()
		keys(m, "+")
		if m.top() != modeSelection || m.react != nil || noteText(m) != "" || len(l.calls) != 0 {
			t.Errorf("mode %s, note %q, calls %d", badges(m), noteText(m), len(l.calls))
		}
	}
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _, l := reactShell(Options{}, 100, 30, func(v *client.RoomView) {
			v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		}, adaRec)
		keys(m, "up", "k")
		if selKind(m) != k {
			t.Fatalf("row %v is not selected", k)
		}
		check(t, m, l)
	}
	for _, tc := range []struct {
		ev   serverMsg
		sent bool
	}{
		{serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1,
			Post: client.Post{RoomID: "general", Text: "sent words"}, MessageID: strconv.FormatInt(at(4, 14, 40), 10)}}}}, true},
		{outboxOf(command(1, "/kick @bob", client.Queued)), false},
	} {
		m, _, l := reactShell(Options{}, 100, 30, nil)
		feed(m, tc.ev)
		keys(m, "up")
		if it := m.selItem(); it == nil || it.out == nil || it.out.sent != tc.sent {
			t.Fatalf("sent %v: selected %+v", tc.sent, it)
		}
		check(t, m, l)
	}
}

// The room of the picker goes while it is open (you were removed from it):
// the picker closes with it, and a digit sends nothing (found by the code
// review: it stayed over the next room, and its pick was sent).
func TestReactRoomGone(t *testing.T) {
	m, _, l := reactShell(Options{}, 100, 24, nil)
	keys(m, "up", "+")
	if m.react == nil {
		t.Fatal("no picker")
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "ops", Title: "ops", Tracked: true}}}})
	if m.cur.id == "general" {
		t.Fatalf("still in the room: %+v", m.cur)
	}
	if m.react != nil || slices.Contains(m.stack, modeReact) || strings.Contains(plainScreen(m), "react to") {
		t.Errorf("the picker stayed: %s\n%s", badges(m), plainScreen(m))
	}
	keys(m, "1")
	if len(l.calls) != 0 {
		t.Errorf("sent %+v", l.calls)
	}
}

// B7: another user's failed reaction takes R from its queue's failed and
// held rows, as such a delete does: RetrySend sends every failed entry of
// the queue again, as you (found by the reviews). Discarded, or made as
// you, it takes nothing.
func TestReactOtherUserBlocksRetry(t *testing.T) {
	re := failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.OtherUser)
	re.Failure.MadeAs = "carol"
	own := failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Rejected)
	p := failed(post(2, "my words", client.Failed), client.Rejected)
	p.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	held := post(3, "behind", client.Queued)
	held.Held = true
	mine := failed(reactEntry(4, client.Failed, []string{"🎉"}, nil), client.Rejected)
	mine.Failure.Err = p.Failure.Err
	for _, tc := range []struct {
		name  string
		outs  []client.OutboxEntry
		retry bool
	}{
		{"another user's reaction", []client.OutboxEntry{re, p, held, mine}, false},
		{"discarded", []client.OutboxEntry{p, held, mine}, true},
		{"your own reaction", []client.OutboxEntry{own, p, held, mine}, true},
	} {
		for _, key := range []uint64{2, 3, 4} {
			t.Run(tc.name+" "+strconv.FormatUint(key, 10), func(t *testing.T) {
				m, s, _ := reactShell(Options{}, 160, 30, nil)
				m.retrySend = func(i int, key uint64) { s.retries = append(s.retries, key) }
				feed(m, outboxOf(tc.outs...))
				keys(m, "up")
				for range 10 {
					if o := m.selOut(); o != nil && o.e.Key == key {
						break
					}
					keys(m, "k")
				}
				o := m.selOut()
				if o == nil || o.e.Key != key || o.retry != tc.retry {
					t.Fatalf("selected %+v", o)
				}
				keys(m, "R")
				if got := len(s.retries) != 0; got != tc.retry {
					t.Errorf("R retried %v", s.retries)
				}
			})
		}
	}
}

// Opening the picker is no resize: after `+` and Esc, or a pick, folding a
// message again still puts the view back (docs/GUIDE.md, "Long messages"; found
// by the code review: it forgot where the view was).
func TestReactKeepsFoldBack(t *testing.T) {
	for _, k := range []string{"esc", "1"} {
		recs := fillRecs()
		for i := range 20 { // newer ones, so that the pane is not at its end
			recs = append(recs, rec{id: at(0, 9, 30+i), from: "bob", name: "Bob", text: "newer " + strconv.Itoa(i)})
		}
		m := paneShell(Options{}, 100, 30, recs...)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "reactions"}}}})
		m.reactSend = func(int, store.LogID, string, []string, []string) (uint64, error) { return 1, nil }
		keys(m, "esc")
		for range 25 {
			if it := m.selItem(); it != nil && it.userID == "alice" {
				break
			}
			keys(m, "k")
		}
		keys(m, "k", "k", "j", "j") // its header lower in the pane
		want := plainScreen(m)
		keys(m, "enter")
		if plainScreen(m) == want {
			t.Fatal("not unfolded")
		}
		keys(m, "+")
		if m.top() != modeReact {
			t.Fatalf("no picker: %s", badges(m))
		}
		keys(m, k, "enter")
		if got := plainScreen(m); got != want {
			t.Errorf("after %q, folded again:\n%s\nwant\n%s", k, got, want)
		}
	}
}

// N180: Ctrl+C and Ctrl+L work in the REACT mode as anywhere: the redraw
// leaves the picker open, and the quit asks first with posts unsent.
func TestN180_QuitAndRedrawWorkInReact(t *testing.T) {
	m, _, l := reactShell(Options{}, 100, 24, nil)
	keys(m, "up", "+")
	if cmd := keys(m, "ctrl+l"); !isClearScreen(cmd) || m.top() != modeReact {
		t.Errorf("Ctrl+L: redraw %v, mode %s", isClearScreen(cmd), badges(m))
	}
	cmd := keys(m, "ctrl+c")
	if cmd == nil {
		t.Fatal("Ctrl+C did nothing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+C did not quit")
	}
	m, _, _ = reactShell(Options{}, 100, 24, nil)
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	selBob(m)
	keys(m, "+", "ctrl+c")
	if !m.asking() || !strings.Contains(plainScreen(m), "react to Bob") {
		t.Errorf("Ctrl+C with a post unsent: %s\n%s", badges(m), plainScreen(m))
	}
	if len(l.calls) != 0 {
		t.Errorf("sent %+v", l.calls)
	}
}

// N180: on a pane under four rows no box is drawn, over the input and the
// status bar neither (found by the code review); the badge says the mode,
// and its keys work. A pane of four rows has the box.
func TestN180_ShortPaneNoBox(t *testing.T) {
	for _, w := range []int{44, 72} {
		for h := minHeight; h <= 12; h++ {
			for _, draft := range []string{"", "one\ntwo"} {
				m, _, l := reactShell(Options{}, w, h, nil)
				m.draft = []rune(draft)
				keys(m, "esc")
				_, n := m.paneSize()
				before := strings.Split(plainScreen(m), "\n")
				keys(m, "+")
				s := plainScreen(m)
				rows := strings.Split(s, "\n")
				if got := strings.Contains(s, "react to"); m.top() != modeReact || got != (n >= 4) {
					t.Errorf("%dx%d, a pane of %d rows, draft %q: box %v:\n%s", w, h, n, draft, got, s)
				}
				if st := lastRow(m); !strings.Contains(st, " REACT ") || !strings.Contains(st, "Esc close") {
					t.Errorf("%dx%d: status %q", w, h, st)
				}
				// What is under the pane, less the status bar, is as it was.
				under := m.replyBarHeight() + m.inputHeight() + m.ruleRows()
				if a, b := rows[h-1-under:h-1], before[h-1-under:h-1]; !slices.Equal(a, b) {
					t.Errorf("%dx%d: under the pane %q, was %q", w, h, a, b)
				}
				checkGrid(t, m, w, h)
				keys(m, "2")
				if len(l.calls) != 1 || m.top() != modeSelection {
					t.Errorf("%dx%d: calls %+v, %s", w, h, l.calls, badges(m))
				}
			}
		}
	}
}

// N180: where the recent line is wider than the box its spaces go, so that
// each emoji a digit picks is drawn whole, down to the least width.
func TestN180_NarrowRecentLine(t *testing.T) {
	for _, mod := range []func(*client.RoomView){nil, mineOf(bobRec.id, false, "👍"), mineOf(bobRec.id, false, recentDefault...)} {
		for w := minWidth; w <= 46; w++ {
			m, _, _ := reactShell(Options{}, w, 24, mod)
			keys(m, "up", "+")
			s := strings.ReplaceAll(plainScreen(m), "\uFE0F", "")
			line := ""
			for _, r := range strings.Split(s, "\n") {
				if strings.Contains(r, "👍") {
					line = r
				}
			}
			for i, e := range recentDefault {
				e = strings.ReplaceAll(e, "\uFE0F", "")
				if _, rest, ok := strings.Cut(line, strconv.Itoa(i+1)); !ok || !strings.Contains(rest, e) {
					t.Errorf("width %d: no %d %s in %q", w, i+1, e, line)
				}
			}
			if got := strings.Count(line, "["); got != strings.Count(line, "]") {
				t.Errorf("width %d: a cut mark in %q", w, line)
			}
			checkGrid(t, m, w, 24)
		}
	}
}

// F4 (N179): `+` on a message whose set may be behind says why and opens
// nothing: the long text where it fits, the short one whole where it does
// not, and no `+ react` in the hint.
func TestN179_ReactRefusedBehind(t *testing.T) {
	for _, tc := range []struct {
		w    int
		want string
	}{
		{100, "can't react: later history isn't loaded"},
		{44, "can't react: history not loaded"},
	} {
		m, _, l := reactShell(Options{}, tc.w, 19, behindOf(bobRec.id))
		keys(m, "up")
		if st := lastRow(m); strings.Contains(st, "+ react") {
			t.Errorf("width %d: hint %q", tc.w, st)
		}
		keys(m, "+")
		if st := lastRow(m); !strings.Contains(st, tc.want) {
			t.Errorf("width %d: status %q, want %q", tc.w, st, tc.want)
		}
		if m.react != nil || len(l.calls) != 0 {
			t.Errorf("width %d: stack %s, calls %d", tc.w, badges(m), len(l.calls))
		}
		checkGrid(t, m, tc.w, 19)
		if tc.w == 44 {
			golden.RequireEqual(t, screen(m))
		}
	}
}

// F5 (N179): the failed row at 44 columns wraps whole.
func TestN179_ReactFailedBehindGolden(t *testing.T) {
	m, _, _ := reactShell(Options{}, 44, 19, behindOf(bobRec.id))
	e := failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.SetBehind)
	e.MayBePosted = true
	feed(m, outboxOf(e))
	keys(m, "up")
	checkGrid(t, m, 44, 19)
	golden.RequireEqual(t, screen(m))
}
