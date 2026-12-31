package ui

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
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

// Enter on the rows that are no message (M4.1e4,
// docs/briefs/M4.1e4.md).

// barKeys is what the status bar says on an unsent row of entry e whose
// keys are keys (B14): Enter for the retry (`R`), which on a failed row
// tries again at once and on another opens the menu.
func barKeys(keys string, e client.OutboxEntry) string {
	var rest []string
	enter := "Enter actions"
	for _, p := range strings.Split(keys, " · ") {
		switch {
		case p == "R retry" && e.State == client.Failed:
			enter = "Enter retry"
		case strings.HasPrefix(p, "R "):
		default:
			rest = append(rest, p)
		}
	}
	slices.SortStableFunc(rest, func(a, b string) int { return strings.Compare(a[:1], b[:1]) }) // d, then e
	return strings.Join(append([]string{enter}, rest...), " · ")
}

// atOnce are skRows' rows Enter tries again on at once (B2).
var atOnce = []string{"retry notice", "failed", "retry after", "failure"}

// otherRows are skRows' rows that are no message and no notice.
var otherRows = []string{"failed", "queued", "sending", "held", "no reply", "retry after", "command", "save under",
	"reaction under", "sent", "echo", "gap", "older", "failure", "failure retrying"}

var allCaps = serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat",
	Capabilities: []string{"rooms", "history", "command", "edit", "reactions"}}}}

// queueShell is outShell with entries in #general's outbox, and the
// retries recorded.
func queueShell(es ...client.OutboxEntry) (*Shell, *outbox) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, allCaps)
	m.retrySend = func(_ int, k uint64, _ client.RetryFor) bool { s.retries = append(s.retries, k); return true }
	feed(m, outboxOf(es...))
	return m, s
}

// selectKey selects the unsent row of entry key.
func selectKey(t *testing.T, m *Shell, key uint64) {
	t.Helper()
	keys(m, "esc", "G")
	for range 200 {
		if o := m.selOut(); o != nil && o.e.Key == key {
			m.notice = nil
			return
		}
		keys(m, "k")
	}
	t.Fatalf("no row %d:\n%s", key, plainScreen(m))
}

// mineFailed is a failed post of yours; theirsFailed one made as @guest;
// behind one that waits for the one above.
func mineFailed(key uint64) client.OutboxEntry {
	return denied(post(key, fmt.Sprintf("mine %d", key), client.Failed))
}

func theirsFailed(key uint64) client.OutboxEntry {
	e := post(key, fmt.Sprintf("theirs %d", key), client.Failed)
	e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
	return e
}

func behind(key uint64) client.OutboxEntry {
	e := post(key, fmt.Sprintf("behind %d", key), client.Queued)
	e.Held = true
	return e
}

// withHolder is e, a held one behind a post with no reply that holds it.
func withHolder(e client.OutboxEntry) []client.OutboxEntry {
	if !e.Held {
		return []client.OutboxEntry{e}
	}
	head := stalledPost(0)
	if room := entryRoom(e); room != "" {
		head.Post.RoomID = room
	}
	return []client.OutboxEntry{head, e}
}

func stalledPost(key uint64) client.OutboxEntry {
	e := post(key, "stalled", client.Sending)
	e.Stalled, e.NoReply = true, true
	return e
}

// tapSel is a second tap on the selected row.
func tapSel(m *Shell) tea.Cmd { return m.tapSelect(index(m.items(), m.pv.sel), true) }

// untrackedFailRow is the failure row of a room that is no longer tracked.
var untrackedFailRow = skRow{"untracked failure", func(_ *testing.T, m *Shell, room string) {
	feed(m, serverMsg{0, skStore(room, func(st *store.Store) {
		st.SetTracked(room, true)
		st.Cover(room, store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
		st.SetFailed(room, true)
		st.SetTracked(room, false)
	})})
}, localKind(store.RowFailure)}

// C1 (B1, B2, B4): Enter, and a second tap, on each row, in a joined room
// and in one open to read; a first tap on a gap loads.
func TestRowEnter(t *testing.T) {
	for _, reading := range []bool{false, true} {
		for _, r := range append(skRows(), untrackedFailRow) {
			for name, act := range map[string]func(m *Shell){
				"Enter": func(m *Shell) { keys(m, "enter") },
				"tap":   func(m *Shell) { tapSel(m) },
			} {
				m, f := skShell(t, reading, r, nil)
				act(m)
				again := slices.Contains(atOnce, r.name)
				want := !again && r.name != "no row"
				if (m.msgMenu != nil) != want {
					t.Errorf("%s, reading %v, %s: menu %v, want %v:\n%s", name, reading, r.name, m.msgMenu != nil, want, plainScreen(m))
				}
				// The retry notice's session is skShell's own, never run.
				tried := len(f.calls) > 0 || len(f.reads.reads) > 0 || m.panes[m.cur].retrying
				if tried != again && r.name != "retry notice" && r.name != "failure retrying" {
					t.Errorf("%s, reading %v, %s: tried %v, want %v", name, reading, r.name, tried, again)
				}
			}
		}
	}
	m, asks := pagingShell(100, 40, gapView(true, nil))
	tapText(t, m, "not loaded")
	if len(*asks) != 1 || m.msgMenu != nil {
		t.Errorf("first tap on a gap: asks %+v, menu %v", *asks, m.msgMenu != nil)
	}
	tapText(t, m, "not loaded")
	if m.msgMenu == nil || len(*asks) != 1 {
		t.Errorf("second tap on a gap: asks %+v, menu %v", *asks, m.msgMenu != nil)
	}
}

// C2 (B2): Enter that tries again leaves the shell as the retry does, in every
// state of every such row.
func TestRowEnterDoesTheRetry(t *testing.T) {
	n := 0
	for _, c := range skCases() {
		m, f := skShell(t, c.reading, c.row, c.more)
		if !m.retriesAtOnce(m.selItem()) {
			continue
		}
		n++
		pressRetry(m)
		byR := skSnap(m, f)
		m, f = skShell(t, c.reading, c.row, c.more)
		keys(m, "enter")
		if got := skSnap(m, f); !slices.Equal(got, byR) {
			t.Errorf("%s:\nEnter %q\nR     %q", c.name, got, byR)
		}
	}
	if n < 10 {
		t.Errorf("only %d cases", n)
	}
	// A room open to read joins first.
	m, f := skShell(t, true, skNamed(t, "failed"), nil)
	keys(m, "enter")
	if !slices.Equal(f.calls, []string{"retry joining 7"}) {
		t.Errorf("reading: %q", f.calls)
	}
}

// C3 (B3): with another account's failed post in the queue Enter sends
// nothing on any of its rows and opens the menu; another room's queue
// changes nothing.
func TestRowEnterNeverSendsAsAnother(t *testing.T) {
	for _, key := range []uint64{1, 2, 3, 4} {
		m, s := queueShell(mineFailed(1), theirsFailed(2), mineFailed(3), behind(4))
		selectKey(t, m, key)
		keys(m, "enter")
		if len(s.retries) != 0 || m.msgMenu == nil {
			t.Errorf("row %d: retried %v, menu %v:\n%s", key, s.retries, m.msgMenu != nil, plainScreen(m))
		}
	}
	other := theirsFailed(2)
	other.Post.RoomID = "ops"
	m, s := queueShell(mineFailed(1), other)
	selectKey(t, m, 1)
	keys(m, "enter")
	if !slices.Equal(s.retries, []uint64{1}) || m.msgMenu != nil {
		t.Errorf("another queue: retried %v, menu %v", s.retries, m.msgMenu != nil)
	}
}

// C4 (B5): held down, Enter tries again once and opens no menu; after a
// second it opens one; on a row the selection came to by itself it does
// nothing until a second without one; the same by taps.
func TestRowEnterHeld(t *testing.T) {
	queued := post(1, "mine 1", client.Queued)
	m, s := queueShell(mineFailed(1), mineFailed(2))
	selectKey(t, m, 1)
	keys(m, "enter")
	feed(m, outboxOf(queued, mineFailed(2)))
	for range 3 {
		step(m, 700*time.Millisecond)
		keys(m, "enter")
	}
	if !slices.Equal(s.retries, []uint64{1}) || m.msgMenu != nil {
		t.Fatalf("held: retried %v, menu %v", s.retries, m.msgMenu != nil)
	}
	step(m, time.Second)
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Errorf("no menu after a second:\n%s", plainScreen(m))
	}

	m, s = queueShell(mineFailed(1))
	selectKey(t, m, 1)
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	for range 3 {
		step(m, 700*time.Millisecond)
		keys(m, "enter")
	}
	if len(s.retries) != 0 || m.msgMenu != nil {
		t.Fatalf("came by itself: retried %v, menu %v", s.retries, m.msgMenu != nil)
	}
	step(m, time.Second)
	keys(m, "enter")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("after a second: retried %v", s.retries)
	}

	// The same by taps on that row.
	m, s = queueShell(mineFailed(1))
	selectKey(t, m, 1)
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	for range 3 {
		step(m, 700*time.Millisecond)
		tapText(t, m, "mine 1")
	}
	if len(s.retries) != 0 || m.msgMenu != nil {
		t.Fatalf("came by itself, taps: retried %v, menu %v", s.retries, m.msgMenu != nil)
	}
	step(m, time.Second)
	tapText(t, m, "mine 1")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("after a second, a tap: retried %v", s.retries)
	}

	// Taps: the second tap tries again, the next does nothing.
	m, s = queueShell(mineFailed(1), mineFailed(2))
	selectKey(t, m, 1)
	tapText(t, m, "mine 1")
	feed(m, outboxOf(queued, mineFailed(2)))
	step(m, 500*time.Millisecond)
	tapText(t, m, "mine 1")
	keys(m, "enter")
	if !slices.Equal(s.retries, []uint64{1}) || m.msgMenu != nil {
		t.Fatalf("taps: retried %v, menu %v:\n%s", s.retries, m.msgMenu != nil, plainScreen(m))
	}
	// A tap elsewhere acts at once.
	tapText(t, m, "mine 2")
	tapText(t, m, "mine 2")
	if !slices.Equal(s.retries, []uint64{1, 2}) {
		t.Errorf("a tap elsewhere: retried %v", s.retries)
	}
	step(m, time.Second)
	tapText(t, m, "mine 1")
	tapText(t, m, "mine 1")
	if m.msgMenu == nil {
		t.Errorf("no menu after a second:\n%s", plainScreen(m))
	}
}

// C5 (B6): a held Enter never sends as another account or marks read.
func TestRowMenuHeldEnter(t *testing.T) {
	m, s := queueShell(theirsFailed(1))
	selectKey(t, m, 1)
	keys(m, "enter")
	if got := menuWords(m); got[0] != "Send as @lars" {
		t.Fatalf("rows %q", got)
	}
	for range 3 {
		step(m, 700*time.Millisecond)
		keys(m, "enter")
	}
	if len(s.retries) != 0 || m.msgMenu == nil {
		t.Fatalf("held: retried %v", s.retries)
	}
	step(m, time.Second)
	keys(m, "enter")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("after a second: %v", s.retries)
	}
	m, s = queueShell(theirsFailed(1))
	selectKey(t, m, 1)
	keys(m, "enter", "down", "up", "enter")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("after another key: %v", s.retries)
	}

	// The wheel is another key, and so is one that the menu passes on: on a
	// gap with `Mark read past them` alone.
	for name, act := range map[string]func(m *Shell){
		"the wheel": func(m *Shell) { feed(m, wheel(tea.MouseWheelDown)) },
		"Ctrl+Y":    func(m *Shell) { keys(m, "ctrl+y") },
		"Ctrl+L":    func(m *Shell) { keys(m, "ctrl+l") },
	} {
		m, _ := pagingShell(100, 40, gapView(false, nil))
		marks := recordMarks(m)
		keys(m, "esc", "k", "k", "enter")
		act(m)
		if m.msgMenu == nil {
			t.Fatalf("%s closed the menu", name)
		}
		keys(m, "enter")
		if len(marks.asks) != 1 || m.msgMenu != nil {
			t.Errorf("after %s: %+v", name, marks.asks)
		}
	}

	m, _ = pagingShell(100, 40, gapView(false, nil))
	marks := recordMarks(m)
	keys(m, "esc", "k", "k", "enter")
	if got := menuWords(m); !slices.Equal(got, []string{"Mark read past them"}) {
		t.Fatalf("untracked gap: %q", got)
	}
	keys(m, "enter", "enter")
	if len(marks.asks) != 0 {
		t.Errorf("held Enter marked %+v", marks.asks)
	}
	step(m, time.Second)
	keys(m, "enter")
	if len(marks.asks) != 1 {
		t.Errorf("after a second: %+v", marks.asks)
	}

	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "k", "k")
	*asks = nil
	keys(m, "enter", "enter")
	if len(*asks) != 1 || m.msgMenu != nil {
		t.Errorf("Load them: asks %+v", *asks)
	}
}

// reactOn is a reaction to bob's message in outShell's view; reactEntry's
// is to one it does not hold.
func reactOn(key uint64, st client.EntryState) client.OutboxEntry {
	e := reactEntry(key, st, []string{"👍"}, nil)
	e.React.Message = proto.LogID(at(4, 14, 25))
	return e
}

// rowCases are the outbox entries of each kind in each state, under key 5.
func rowCases() map[string]client.OutboxEntry {
	kinds := map[string]client.OutboxEntry{
		"post":     post(5, "a line", client.Queued),
		"edit":     saveOf(5, "new words", client.Queued),
		"deletion": delOf(5, client.Queued),
		"move": {Key: 5, Method: proto.MethodMessage, State: client.Queued,
			Save: &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), From: "general", Room: "ops"}},
		"reaction": reactOn(5, client.Queued),
		// Its message is not loaded.
		"far reaction": reactEntry(5, client.Queued, []string{"👍"}, nil),
		"command": {Key: 5, Method: proto.MethodCommand, State: client.Queued,
			Command: client.Command{RoomID: "general", Text: "/me waves"}},
	}
	states := map[string]func(e *client.OutboxEntry){
		"queued":  func(*client.OutboxEntry) {},
		"sending": func(e *client.OutboxEntry) { e.State = client.Sending },
		"joining": func(e *client.OutboxEntry) { e.Joining = true },
		"held":    func(e *client.OutboxEntry) { e.Held = true },
		"waiting": func(e *client.OutboxEntry) { e.RetryAt = paneNow.Add(time.Hour) },
		"no reply": func(e *client.OutboxEntry) {
			e.State, e.Stalled, e.NoReply = client.Sending, true, true
		},
		"failed": func(e *client.OutboxEntry) {
			e.State = client.Failed
			e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}
		},
		"made as another": func(e *client.OutboxEntry) {
			e.State, e.Failure = client.Failed, &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
		},
		"changed": func(e *client.OutboxEntry) {
			e.State, e.Failure = client.Failed, &client.Failure{Cause: client.Changed}
		},
	}
	out := map[string]client.OutboxEntry{}
	for kind, e := range kinds {
		for st, set := range states {
			c := e
			set(&c)
			out[kind+", "+st] = c
		}
	}
	return out
}

// menuRank is B7's order of the rows.
func menuRank(words string) int {
	for i, p := range [][]string{{"Load them"}, {"Try", "Send"}, {"Mark read"}, {"Edit"}, {"Copy text"}, {"Start a thread"},
		{"Copy link"}, {"Move to"}, {"Discard"}, {"Read the room"}} {
		for _, s := range p {
			if strings.HasPrefix(words, s) {
				return i
			}
		}
	}
	return -1
}

func checkMenuRows(t *testing.T, name string, m *Shell) {
	t.Helper()
	words := menuWords(m)
	if len(words) == 0 || words[0] == "Discard" {
		t.Errorf("%s: rows %q", name, words)
	}
	for i := 1; i < len(words); i++ {
		if menuRank(words[i-1]) >= menuRank(words[i]) {
			t.Errorf("%s: order %q", name, words)
		}
	}
}

// C6 (B7, B9): the rows on every row and state, in B7's order, never
// empty, never starting with Discard.
func TestRowMenuRows(t *testing.T) {
	var b strings.Builder
	cases := rowCases()
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		m, _ := queueShell(withHolder(cases[name])...)
		selectKey(t, m, 5)
		m.openMsgMenu(true)
		fmt.Fprintf(&b, "%s: %s\n", name, strings.Join(menuWords(m), ", "))
		checkMenuRows(t, name, m)
	}
	untracked := skRow{"untracked gap", func(_ *testing.T, m *Shell, room string) {
		feed(m, serverMsg{0, skStore(room, func(st *store.Store) {
			st.Cover(room, store.LogID(at(0, 7, 0)), gapFrom-1)
			st.Cover(room, gapTo+1, store.LogID(at(0, 9, 45)))
		})})
	}, localKind(store.RowGap)}
	for _, reading := range []bool{false, true} {
		for _, r := range append(skRows(), untracked, untrackedFailRow) {
			if !slices.Contains(otherRows, r.name) && r.name != untracked.name && r.name != untrackedFailRow.name {
				continue
			}
			m, _ := skShell(t, reading, r, nil)
			m.openMsgMenu(true)
			name := fmt.Sprintf("reading %v, %s", reading, r.name)
			fmt.Fprintf(&b, "%s: %s\n", name, strings.Join(menuWords(m), ", "))
			checkMenuRows(t, name, m)
		}
	}
	golden.RequireEqual(t, []byte(b.String()))
}

// C6, C14 (B7, B13): the menus at 100 and 44 columns.
func TestRowMenuGolden(t *testing.T) {
	long := theirsFailed(1)
	long.Failure.MadeAs = "a-very-long-user-id-that-the-title-has-no-room-for-at-all"
	noReply := reactOn(1, client.Sending)
	noReply.Stalled, noReply.NoReply = true, true
	cases := map[string][]client.OutboxEntry{
		"post":     {post(1, "a line", client.Queued)},
		"edit":     {saveOf(1, "new words", client.Queued)},
		"deletion": {delOf(1, client.Queued)},
		"reaction": {noReply},
		"command": {{Key: 1, Method: proto.MethodCommand, State: client.Queued,
			Command: client.Command{RoomID: "general", Text: "/me waves"}}},
		"made-as": {long},
		"try-all": {mineFailed(1), theirsFailed(2)},
	}
	for _, w := range []int{100, 44} {
		for _, name := range slices.Sorted(maps.Keys(cases)) {
			t.Run(fmt.Sprintf("%s%d", name, w), func(t *testing.T) {
				m, _ := outShell(Options{}, w, 30)
				feed(m, allCaps, outboxOf(cases[name]...))
				selectKey(t, m, 1)
				keys(m, "enter")
				golden.RequireEqual(t, screen(m))
				checkGrid(t, m, w, 30)
			})
		}
		t.Run(fmt.Sprintf("gap%d", w), func(t *testing.T) {
			m, _ := pagingShell(w, 30, gapView(true, nil))
			keys(m, "esc", "k", "k", "enter")
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C14 (B13): each title, cut at its end.
func TestRowMenuTitles(t *testing.T) {
	for _, r := range skRows() {
		want := map[string]string{"gap": "these messages", "older": "these messages", "failure retrying": "these messages",
			"queued": "your message", "sent": "your message", "save under": "your edit", "reaction under": "your reaction",
			"command": "your command", "echo": "your command"}[r.name]
		if want == "" {
			continue
		}
		m, _ := skShell(t, false, r, nil)
		keys(m, "enter")
		if got := m.msgMenuTitle(100).String(); got != want {
			t.Errorf("%s: %q, want %q", r.name, got, want)
		}
	}
	for name, e := range map[string]client.OutboxEntry{"your deletion": rowCases()["deletion, queued"],
		"your move": rowCases()["move, queued"], "made as @guest": theirsFailed(5)} {
		e.Key = 5
		m, _ := queueShell(e)
		selectKey(t, m, 5)
		keys(m, "enter")
		if got := m.msgMenuTitle(100).String(); got != name {
			t.Errorf("%q, want %q", got, name)
		}
		if got := m.msgMenuTitle(8).String(); got != ansi.Truncate(name, 8, "…") {
			t.Errorf("cut: %q", got)
		}
	}
}

// C7 (B8): the retry row's words, also as the queue changes under the menu.
func TestRowMenuRetryWords(t *testing.T) {
	for _, tc := range []struct {
		name string
		es   []client.OutboxEntry
		want string
	}{
		{"no reply", []client.OutboxEntry{stalledPost(1)}, "Try again"},
		{"held", []client.OutboxEntry{stalledPost(0), behind(1)}, "Try the one above again"},
		{"made as another", []client.OutboxEntry{theirsFailed(1)}, "Send as @lars"},
		{"another in the queue", []client.OutboxEntry{mineFailed(1), theirsFailed(2)}, "Try all again as @lars"},
		{"held behind another", []client.OutboxEntry{stalledPost(0), behind(1), theirsFailed(2)}, "Send the one above as @lars"},
	} {
		m, _ := queueShell(tc.es...)
		selectKey(t, m, 1)
		keys(m, "enter")
		if got := menuWords(m)[0]; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	m, _ := queueShell(stalledPost(0), behind(1), mineFailed(2))
	selectKey(t, m, 1)
	keys(m, "enter")
	feed(m, outboxOf(stalledPost(0), behind(1), theirsFailed(2)))
	if got := menuWords(m)[0]; got != "Send the one above as @lars" {
		t.Errorf("changed: %q", got)
	}
	feed(m, outboxOf(stalledPost(0), behind(1)))
	if got := menuWords(m)[0]; got != "Try the one above again" {
		t.Errorf("changed back: %q", got)
	}
}

// C8 (B9): what is left out, and what stays and says why, by the menu and
// by the letter.
func TestRowMenuRefusals(t *testing.T) {
	signOut := func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Closed}}) }
	gap := func(v client.RoomView, more func(*Shell)) (*Shell, *[]loadAsk) {
		m, asks := pagingShell(100, 40, v)
		keys(m, "esc", "G")
		for it := m.selItem(); it != nil && (it.local == nil || it.local.kind != store.RowGap); it = m.selItem() {
			keys(m, "k")
		}
		if more != nil {
			more(m)
		}
		*asks, m.notice = nil, nil
		return m, asks
	}
	load := func(name string, v client.RoomView, more func(*Shell), want string) {
		t.Helper()
		m, asks := gap(v, more)
		keys(m, "enter")
		if m.msgMenu == nil || m.selOut() != nil || m.selItem().local == nil {
			t.Fatalf("%s: not on the gap: %q\n%s", name, noteText(m), plainScreen(m))
		}
		choose(t, m, "Load them")
		if noteText(m) != want || len(*asks) != 0 {
			t.Errorf("%s: %q, asks %+v, want %q", name, noteText(m), *asks, want)
		}
	}
	load("loading", gapView(true, gapLoad(false, 0)), nil, "already loading")
	load("held for the server's wait", gapView(true, gapLoad(false, 5*time.Second)), nil, "already loading")
	// B9: it still keeps the pane loading.
	kept, _ := gap(gapView(true, gapLoad(false, 0)), nil)
	keys(kept, "enter")
	kept.pv.ahead.has = false
	choose(t, kept, "Load them")
	if a := kept.pv.ahead; !a.has || a.target != refOf(kept.selItem().local) {
		t.Errorf("already loading: the pane loads no further: %+v", a)
	}
	load("ended", gapView(true, nil), signOut, "! Example Chat is not signed in: nothing sent")
	load("failed room", stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover("g", gapTo+1, store.LogID(at(0, 9, 45)))
		st.SetFailed("g", true)
	}, gapRecs()...), nil, "the room's history is unavailable")
	m, asks := pagingShell(100, 40, limited(olderView()))
	keys(m, "esc", "g")
	*asks = nil
	keys(m, "enter")
	choose(t, m, "Load them")
	if noteText(m) != "memory limit reached" || len(*asks) != 0 {
		t.Errorf("limit: %q %+v", noteText(m), *asks)
	}
	m, _ = gap(gapView(false, nil), nil)
	keys(m, "enter")
	if got := menuWords(m); slices.Contains(got, "Load them") {
		t.Errorf("untracked: %q", got)
	}

	// Try again, by the retry itself and by the menu.
	blocked := delOf(1, client.Failed)
	blocked.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
	clock, _ := outShell(Options{}, 100, 30)
	waits := post(1, "first", client.Queued)
	waits.RetryAt = clock.clock().Add(5 * time.Second)
	for _, tc := range []struct {
		name string
		es   []client.OutboxEntry
		row  uint64
		more func(*Shell)
		word string
		want string
	}{
		{"signed out", []client.OutboxEntry{theirsFailed(1)}, 1, signOut, "Send as @lars", "! Example Chat is not signed in: nothing sent"},
		{"blocked", []client.OutboxEntry{blocked, mineFailed(2)}, 2, nil, "Try all again as @lars", "discard the failed one made as another user first"},
		{"held", []client.OutboxEntry{waits, behind(2)}, 2, nil, "Try the one above again", "the one above is sent again in 5s"},
	} {
		m, s := queueShell(tc.es...)
		selectKey(t, m, tc.row)
		if tc.more != nil {
			tc.more(m)
		}
		m.notice = nil
		pressRetry(m)
		if noteText(m) != tc.want || len(s.retries) != 0 {
			t.Errorf("%s by R: %q, %v, want %q", tc.name, noteText(m), s.retries, tc.want)
		}
		m.notice = nil
		keys(m, "enter")
		if m.msgMenu == nil {
			t.Fatalf("%s: no menu: %q", tc.name, noteText(m))
		}
		choose(t, m, tc.word)
		if noteText(m) != tc.want || len(s.retries) != 0 {
			t.Errorf("%s by the menu: %q, %v, want %q", tc.name, noteText(m), s.retries, tc.want)
		}
	}
	// A move ahead in a room open to read.
	ahead := skRow{"behind a command", func(_ *testing.T, m *Shell, room string) {
		skView(m, room)
		cmd := client.OutboxEntry{Key: 6, Method: proto.MethodCommand, State: client.Queued,
			Command: client.Command{RoomID: room, Text: "/me waves"}}
		e := skPost(client.Failed, func(e *client.OutboxEntry) { e.Failure = &client.Failure{Cause: client.TooLarge} })(room)
		feed(m, outboxOf(cmd, e))
	}, func(it *item) bool { return it.out != nil && it.out.e.Key == 7 }}
	r, f := skShell(t, true, ahead, nil)
	const first = "discard the move or command above first"
	pressRetry(r)
	if noteText(r) != first || len(f.calls) != 0 {
		t.Errorf("move ahead by R: %q %q", noteText(r), f.calls)
	}
	r.notice = nil
	keys(r, "enter")
	choose(t, r, "Try again")
	if noteText(r) != first || len(f.calls) != 0 {
		t.Errorf("move ahead by the menu: %q %q", noteText(r), f.calls)
	}

	// Left out: what a retry never sends again.
	for _, name := range []string{"edit, changed", "deletion, made as another", "reaction, made as another", "reaction, changed", "far reaction, failed", "edit, held"} {
		m, _ := queueShell(withHolder(rowCases()[name])...)
		selectKey(t, m, 5)
		keys(m, "enter")
		if got := menuWords(m); slices.ContainsFunc(got, func(w string) bool { return menuRank(w) == 1 }) {
			t.Errorf("%s: %q", name, got)
		}
	}
	// An untracked failure row; a retry says nothing there.
	u, uf := skShell(t, false, untrackedFailRow, nil)
	pressRetry(u)
	if noteText(u) != "" || len(uf.calls) != 0 || u.panes[u.cur].retrying {
		t.Errorf("R on an untracked failure row: %q %q", noteText(u), uf.calls)
	}
	keys(u, "enter")
	if got := menuWords(u); !slices.Equal(got, []string{"Mark read past them"}) {
		t.Errorf("untracked failure row: %q", got)
	}
	// A failure row whose retry runs.
	q, _ := skShell(t, false, skNamed(t, "failure retrying"), nil)
	pressRetry(q)
	if noteText(q) != tryingText {
		t.Errorf("R while retrying: %q", noteText(q))
	}
	q.notice = nil
	keys(q, "enter")
	choose(t, q, "Try again")
	if noteText(q) != tryingText {
		t.Errorf("Try again while retrying: %q", noteText(q))
	}
	// Mark read while not connected.
	m, _ = gap(gapView(true, nil), func(m *Shell) { m.markHook, m.servers[m.cur.srv].session = nil, nil })
	keys(m, "enter")
	choose(t, m, "Mark read past them")
	if noteText(m) != "not connected" {
		t.Errorf("mark: %q", noteText(m))
	}
	// The unsent post's other rows.
	for word, tc := range map[string]struct {
		e    client.OutboxEntry
		key  string
		want string
	}{
		"Edit":                  {post(1, "x", client.Sending), "e", "can't edit it while it is being sent"},
		"Start a thread":        {post(1, "x", client.Queued), "t", "not sent yet: no thread can start from it"},
		"Copy link to message":  {post(1, "x", client.Queued), "", "not sent yet: no link"},
		"Move to another room…": {post(1, "x", client.Queued), "", "not sent — d discards it"},
	} {
		m, _ := queueShell(tc.e)
		selectKey(t, m, 1)
		if tc.key != "" {
			keys(m, tc.key)
			if noteText(m) != tc.want {
				t.Errorf("%s by %s: %q", word, tc.key, noteText(m))
			}
		}
		m.notice = nil
		keys(m, "enter")
		choose(t, m, word)
		if noteText(m) != tc.want {
			t.Errorf("%s: %q, want %q", word, noteText(m), tc.want)
		}
	}
}

// B9: a failed deletion, move or reaction of yours that its queue refuses
// for now has the retry row while its message is in the view, and none once
// the message is not loaded, however often it leaves and comes back.
func TestRowMenuRetryFollowsMessage(t *testing.T) {
	theirs := delOf(1, client.Failed)
	theirs.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
	about := rec{id: at(4, 14, 23), from: "lars", name: "Lars", text: "about this"}
	for _, kind := range []string{"deletion", "move", "reaction"} {
		e := rowCases()[kind+", failed"]
		id := proto.LogID(about.id)
		if e.Save != nil {
			e.Save.Message = id
		} else {
			e.React.Message = id
		}
		m, s := queueShell(theirs, e)
		show := func(rs ...rec) {
			v := viewOf(rs...)
			v.RoomID = m.cur.id
			feed(m, serverMsg{0, v})
		}
		for range 2 {
			for _, there := range []bool{true, false} {
				if show(adaRec); there {
					show(adaRec, about)
				}
				selectKey(t, m, 5)
				step(m, 2*time.Second)
				keys(m, "enter")
				got := menuWords(m)
				if has := slices.Contains(got, "Try all again as @lars"); len(got) == 0 || has != there {
					t.Errorf("%s, message in view %v: %q", kind, there, got)
				}
				if there {
					choose(t, m, "Try all again as @lars")
					if want := "discard the failed one made as another user first"; noteText(m) != want {
						t.Errorf("%s: %q, want %q", kind, noteText(m), want)
					}
				}
				m.msgMenu = nil
				m.toInput()
			}
		}
		if len(s.retries) != 0 {
			t.Errorf("%s: retried %v", kind, s.retries)
		}
	}
}

// C9 (B7, B9): a row chosen by its letter and by a tap does what the
// row's key does, or, without one (M4.1e3, B8), what its action does.
func TestRowMenuDoesTheKey(t *testing.T) {
	keyOf := func(words string) string {
		switch {
		case strings.HasPrefix(words, "Edit"):
			return "e"
		case words == "Copy text":
			return "c"
		case words == "Start a thread":
			return "t"
		case words == "Discard":
			return "d"
		}
		return ""
	}
	noKey := func(a action) bool {
		return a == actRetry || a == actMarkRead || a == actCopyLink || a == actMove
	}
	done := 0
	for _, c := range skCases() {
		// An open command line is no state Enter meets on a row.
		if !slices.Contains(otherRows, c.row.name) || strings.HasSuffix(c.name, "command line") {
			continue
		}
		m, _ := skShell(t, c.reading, c.row, c.more)
		if m.retriesAtOnce(m.selItem()) {
			continue
		}
		keys(m, "enter")
		if m.msgMenu == nil {
			continue
		}
		for _, row := range slices.Clone(m.msgMenu.rows) {
			k := keyOf(row.words)
			if k == "" && !noKey(row.act) {
				continue // Load them has no letter: TestPagingEnter
			}
			m, f := skShell(t, c.reading, c.row, c.more)
			if k != "" {
				keys(m, k)
			} else {
				// The command's answer is not run, as keys does not run one.
				m.do(row.act, "", tea.KeyPressMsg{})
			}
			want := skSnap(m, f)
			m, f = skShell(t, c.reading, c.row, c.more)
			keys(m, "enter")
			tapRow(t, m, row.words)
			if got := skSnap(m, f); !slices.Equal(got, want) {
				t.Errorf("%s, tap %q:\n%q\nkey %s:\n%q", c.name, row.words, diff(got, want), k, diff(want, got))
			}
			if row.letter != "" {
				m, f = skShell(t, c.reading, c.row, c.more)
				keys(m, "enter", row.letter)
				if got := skSnap(m, f); !slices.Equal(got, want) {
					t.Errorf("%s, letter %q:\n%q\nkey:\n%q", c.name, row.letter, got, want)
				}
			}
			done++
		}
	}
	if done < 40 {
		t.Errorf("only %d rows", done)
	}
}

// C10 (B10): a row that changed under the menu says why, and Discard on a
// row that came by itself keeps it.
func TestRowMenuChoiceChecked(t *testing.T) {
	m, s := queueShell(post(1, "x", client.Queued))
	selectKey(t, m, 1)
	keys(m, "enter")
	feed(m, outboxOf(post(1, "x", client.Sending)))
	choose(t, m, "Edit")
	if noteText(m) != "can't edit it while it is being sent" || len(s.discards) != 0 {
		t.Errorf("edit: %q", noteText(m))
	}

	m, s = queueShell(theirsFailed(1))
	selectKey(t, m, 1)
	keys(m, "enter")
	feed(m, outboxOf(post(1, "theirs 1", client.Queued)))
	choose(t, m, "Send as @lars")
	if noteText(m) != tryingText || len(s.retries) != 0 {
		t.Errorf("try again: %q %v", noteText(m), s.retries)
	}

	m, asks := pagingShell(100, 40, gapView(true, nil))
	keys(m, "esc", "k", "k", "enter")
	*asks = nil
	feed(m, serverMsg{0, gapView(false, nil)})
	choose(t, m, "Load them")
	if noteText(m) != "not available" || len(*asks) != 0 {
		t.Errorf("load: %q %+v", noteText(m), *asks)
	}

	m, s = queueShell(post(1, "x", client.Queued))
	selectKey(t, m, 1)
	keys(m, "enter")
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	choose(t, m, "Discard")
	if noteText(m) != "not discarded: choose it again" || len(s.discards) != 0 {
		t.Errorf("discard: %q %v", noteText(m), s.discards)
	}
}

// C11 (B11): a /join and an /add-server wait while the menu of an unsent
// row is open; `Edit` ends the wait, `Discard` does not.
func TestRowMenuFollowWaits(t *testing.T) {
	unsent := func(m *Shell) {
		e := post(1, "an unsent line", client.Queued)
		feed(m, allCaps, outboxOf(e))
		selectKey(t, m, 1)
		keys(m, "enter")
		if m.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(m))
		}
	}
	view := serverMsg{0, skViewOf("general", rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine"})}
	opens := map[string]followUnderMenu{
		"/join": {func() *Shell {
			m, _, _ := joinShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
			joinLineRun(m, "/join late")
			askBegins(m)
			feed(m, view)
			unsent(m)
			feed(m, roomsPut(0, client.Room{ID: "late", Title: "Late"}), listing(0))
			return m
		}, roomRef{0, "late"}},
		"/add-server": {func() *Shell {
			m := addedShell(t)
			feed(m, view)
			unsent(m)
			feed(m, newRooms()...)
			return m
		}, roomRef{2, "lobby"}},
	}
	for name, tc := range opens {
		for row, moved := range map[string]bool{"Edit": false, "Discard": true} {
			m := tc.open()
			if m.cur.id != "general" || m.msgMenu == nil {
				t.Fatalf("%s: moved under the menu:\n%s", name, plainScreen(m))
			}
			choose(t, m, row)
			if (m.cur == tc.to) != moved {
				t.Errorf("%s, %q: view %v:\n%s", name, row, m.cur, plainScreen(m))
			}
		}
	}
}

// C12 (B12): the menu stays with a gap whose page lands from above and
// from below, and `Load them` loads what is left.
func TestRowMenuStaysWithGap(t *testing.T) {
	const part = 60_000
	for name, cover := range map[string][2][2]store.LogID{
		"from above": {{store.LogID(at(0, 7, 0)), gapFrom + part}, {gapTo + 1, store.LogID(at(0, 9, 45))}},
		"from below": {{store.LogID(at(0, 7, 0)), gapFrom - 1}, {gapTo - part, store.LogID(at(0, 9, 45))}},
	} {
		m, asks := pagingShell(100, 40, gapView(true, nil))
		keys(m, "esc", "k", "k", "enter")
		feed(m, serverMsg{0, stateView(true, func(st *store.Store) {
			st.SetTracked("g", true)
			for _, c := range cover {
				st.Cover("g", c[0], c[1])
			}
		}, gapRecs()...)})
		if m.msgMenu == nil {
			t.Fatalf("%s: closed:\n%s", name, plainScreen(m))
		}
		*asks = nil
		choose(t, m, "Load them")
		if len(*asks) != 1 {
			t.Fatalf("%s: asks %+v", name, *asks)
		}
		if l := m.selItem().local; (*asks)[0].from != l.from {
			t.Errorf("%s: asked from %d, the gap is from %d", name, (*asks)[0].from, l.from)
		}
	}
}

// C13 (B12): it closes by itself when the row is gone or is another kind,
// and the next Enter and d do nothing.
func TestRowMenuCloses(t *testing.T) {
	full := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
	}, gapRecs()...)
	gapMenu := func(sel ...string) func() *Shell {
		return func() *Shell {
			m, _ := pagingShell(100, 40, gapView(true, nil))
			keys(m, "esc")
			keys(m, sel...)
			keys(m, "enter")
			return m
		}
	}
	retrying := func() *Shell {
		m := statesShell(Options{}, 100, 30, failedView(), failedEv)
		keys(m, "esc", "k", "k", "k")
		p := m.paneOf(m.cur)
		p.retrying, p.dirty = true, true
		keys(m, "enter")
		return m
	}
	sk := func(name string) func() *Shell {
		return func() *Shell {
			m, _ := skShell(t, false, skNamed(t, name), nil)
			keys(m, "enter")
			return m
		}
	}
	for name, tc := range map[string]struct {
		open func() *Shell
		do   func(m *Shell)
	}{
		"gap loaded": {gapMenu("k", "k"), func(m *Shell) { feed(m, serverMsg{0, full}) }},
		"older goes": {gapMenu("g"), func(m *Shell) {
			feed(m, serverMsg{0, stateView(true, func(st *store.Store) {
				st.SetTracked("g", true)
				st.Cover("g", 1, store.LogID(at(0, 9, 45)))
			}, gapRecs()...)})
		}},
		"recovered": {retrying, func(m *Shell) {
			feed(m, serverMsg{0, stateView(true, nil, releasesRecs()...)}, serverMsg{0, client.RoomRecovered{RoomID: "g"}})
		}},
		"post sent": {func() *Shell {
			m, _ := queueShell(post(1, "x", client.Queued))
			selectKey(t, m, 1)
			keys(m, "enter")
			return m
		}, func(m *Shell) { feed(m, outboxOf()) }},
		"the row turns into its message": {sk("sent"), func(m *Shell) {
			mine, other, long, file, gone := skMessages()
			posted := rec{id: at(4, 9, 30), from: "lars", name: "Lars", text: "posted line"}
			feed(m, serverMsg{0, skViewOf(m.cur.id, mine, other, long, file, gone, posted)})
		}},
		"a save's message leaves": {sk("save under"), func(m *Shell) {
			_, other, long, file, gone := skMessages()
			feed(m, serverMsg{0, skViewOf(m.cur.id, other, long, file, gone)})
		}},
		"a save's message comes": {func() *Shell {
			e := saveOf(1, "x", client.Queued)
			e.Save.Message = proto.LogID(at(4, 14, 23))
			m, _ := queueShell(e)
			selectKey(t, m, 1)
			keys(m, "enter")
			return m
		}, func(m *Shell) {
			v := viewOf(rec{id: at(4, 14, 23), from: "lars", name: "Lars", text: "it comes"})
			v.RoomID = m.cur.id
			feed(m, serverMsg{0, v})
		}},
		"a gap takes the failure row's place": {retrying, func(m *Shell) {
			// After a recovery that stopped at its page limit.
			key := m.selItem().key
			feed(m, serverMsg{0, stateView(true, func(st *store.Store) {
				st.SetTracked("g", true)
				st.Cover("g", store.LogID(at(0, 13, 0)), store.LogID(at(0, 14, 0)))
				st.Cover("g", store.LogID(at(0, 14, 20)), store.LogID(at(0, 14, 50)))
			}, releasesRecs()...)})
			if it := m.selItem(); it == nil || it.key != key || it.local == nil || it.local.kind != store.RowGap {
				t.Fatalf("no gap under the failure row's key:\n%s", plainScreen(m))
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := tc.open()
			if m.msgMenu == nil {
				t.Fatalf("no menu:\n%s", plainScreen(m))
			}
			tc.do(m)
			m.Update(serverMsg{0, client.StateChanged{State: client.Live}})
			if m.msgMenu != nil {
				t.Fatalf("still open:\n%s", plainScreen(m))
			}
			before := fmt.Sprint(m.pv.sel, noteText(m))
			if x, y, ok := paneCell(m, "▶"); ok {
				for _, msg := range tapAt(x, y) {
					m.Update(msg)
				}
			}
			keys(m, "enter", "d")
			if got := fmt.Sprint(m.pv.sel, noteText(m)); got != before || m.msgMenu != nil {
				t.Errorf("after it closed: %s, was %s", got, before)
			}
		})
	}
}

// C15 (S-M11): hostile data on an unsent row, its menu and its title.
func TestRowMenuHostile(t *testing.T) {
	run := func(h string) *Shell {
		e := post(1, h+" POSTMARK", client.Failed)
		e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: h + "IDMARK"}
		f := mineFailed(2)
		f.Failure.Err.Message = h + " ERRMARK"
		m, _ := queueShell(e, f)
		selectKey(t, m, 1)
		keys(m, "enter")
		return m
	}
	plain := screen(run(""))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m := run(h)
		if m.msgMenu == nil {
			t.Fatal("no menu")
		}
		s := screen(m)
		for _, mark := range []string{"made as @", "IDMARK", "POSTMARK", "ERRMARK"} {
			if !strings.Contains(ansi.Strip(s), mark) && h != hostile.All {
				t.Errorf("no %s:\n%s", mark, ansi.Strip(s))
			}
		}
		styles := hostile.Styles(plain)
		for c := 31; c <= 36; c++ { // a sender's color goes by its id
			styles[fmt.Sprintf("\x1b[1;%dm", c)] = true
		}
		hostile.Check(t, "menu", s, styles)
		checkGrid(t, m, 100, 30)
	}
}

// C16 (B14): the hint on each row, its parts dropped from the right; no
// width names the letter `R`; the wait counts down.
func TestRowHints(t *testing.T) {
	for name, tc := range map[string]struct {
		e    client.OutboxEntry
		want string
	}{
		"queued":  {post(1, "x", client.Queued), "Enter actions · d discard · e edit"},
		"sending": {post(1, "x", client.Sending), "Enter actions · d discard"},
		"failed":  {mineFailed(1), "Enter retry · d discard · e edit"},
		"other":   {theirsFailed(1), "Enter actions · d discard · e edit"},
		"changed": {failed(saveOf(1, "x", client.Failed), client.Changed), "Enter actions · d discard · e edit again"},
	} {
		m, _ := queueShell(tc.e)
		selectKey(t, m, 1)
		hints := m.selectionHints(m.glyphs(), true, false)
		parts := strings.Split(tc.want, " · ")
		if len(hints) != len(parts) {
			t.Fatalf("%s: %q", name, hints)
		}
		for i, h := range hints {
			if want := strings.Join(parts[:len(parts)-i], " · "); h != want {
				t.Errorf("%s: %q, want %q", name, h, want)
			}
		}
		for w := minWidth; w <= 100; w++ {
			m.width = w
			if bar := statusBar(m); strings.Contains(bar, "R ") {
				t.Errorf("%s at %d: %q", name, w, bar)
			}
		}
	}
	e := mineFailed(1)
	clock, _ := outShell(Options{}, 100, 30)
	e.RetryAt = clock.clock().Add(5 * time.Second)
	m, _ := queueShell(e)
	selectKey(t, m, 1)
	for _, want := range []string{"Enter retry in 5s", "Enter retry in 3s"} {
		if bar := statusBar(m); !strings.Contains(bar, want) {
			t.Errorf("no %q: %q", want, bar)
		}
		step(m, 2*time.Second)
		m.Update(outTickMsg{})
	}
	for _, r := range []string{"gap", "older", "echo", "sent", "failure retrying"} {
		m, _ := skShell(t, false, skNamed(t, r), nil)
		if got := m.selectionHints(m.glyphs(), true, false)[0]; !strings.HasPrefix(got, "Enter actions · i write") || strings.Contains(got, "r reply") {
			t.Errorf("%s: %q", r, got)
		}
	}
}

// C18 (B2, B15): Enter in a room open to read keeps the wait for a linked
// message and says a read runs; on a tiny screen it retries nothing.
func TestRowEnterReadingAndTiny(t *testing.T) {
	m, _ := skShell(t, true, skNamed(t, "failure"), nil)
	m.msgWait = &msgWait{ref: m.cur, id: 1}
	keys(m, "enter")
	if m.msgWait == nil {
		t.Error("Enter ended the wait for the message")
	}
	m.peek.running, m.peek.byKey = true, false
	step(m, 2*time.Second)
	m.notice = nil
	keys(m, "enter")
	if got := noteText(m); got != "reading again…" {
		t.Errorf("a running read: %q", got)
	}

	// An Enter or a tap that could ask nothing holds none after it: each
	// says why, and once it can ask, the next one does.
	for _, tc := range []struct {
		name, want string
		set, clear func(m *Shell, f *skFx)
	}{
		{"too busy", "not read: too busy; try again",
			func(_ *Shell, f *skFx) { f.reads.noRead = true },
			func(_ *Shell, f *skFx) { f.reads.noRead = false }},
		{"too busy, not connected", "not read: too busy; try again",
			func(m *Shell, f *skFx) {
				f.reads.noRead = true
				feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
			},
			func(_ *Shell, f *skFx) { f.reads.noRead = false }},
		{"no history", unavailableText,
			func(m *Shell, _ *skFx) { m.peek.unavailable = true },
			func(m *Shell, _ *skFx) { m.peek.unavailable = false }},
		{"the server's wait", "",
			func(m *Shell, _ *skFx) { m.peek.waitTo = m.clock().Add(5 * time.Second) },
			func(m *Shell, _ *skFx) { m.peek.waitTo = time.Time{} }},
	} {
		for by, act := range map[string]func(m *Shell){
			"Enter": func(m *Shell) { keys(m, "enter") },
			"tap":   func(m *Shell) { tapSel(m) },
		} {
			m, f := skShell(t, true, skNamed(t, "failure"), nil)
			tc.set(m, f)
			want := tc.want
			if want == "" {
				want = m.waitText()
			}
			for range 2 {
				m.notice = nil
				act(m)
				if got := noteText(m); got != want || m.msgMenu != nil {
					t.Errorf("%s, %s: %q, want %q", tc.name, by, got, want)
				}
			}
			// The next one asks, and holds the one after it; the action itself
			// ("R") has no hold.
			tc.clear(m, f)
			before := len(f.reads.reads)
			act(m)
			if by != "R" {
				act(m)
			}
			if n := len(f.reads.reads) - before; n != 1 {
				t.Errorf("%s, %s, once it can: %d reads", tc.name, by, n)
			}
		}
	}

	m, s := queueShell(mineFailed(1))
	selectKey(t, m, 1)
	m.width = minWidth - 1
	keys(m, "enter")
	if len(s.retries) != 0 || m.msgMenu != nil {
		t.Errorf("tiny: %v", s.retries)
	}
}

// C21 (B3, B8): one look at the queue per draw, however long the pane.
func TestRowMenuWorkBound(t *testing.T) {
	var es []client.OutboxEntry
	for k := uint64(1); k < 60; k++ {
		es = append(es, mineFailed(k))
	}
	m, _ := queueShell(es...)
	selectKey(t, m, 1)
	for _, w := range []int{100, 44} {
		m.width = w
		n := m.queueScans
		m.View()
		if got := m.queueScans - n; got != 1 {
			t.Errorf("%d columns: %d looks in one draw", w, got)
		}
	}
}

// C26 (B17): a retry says which user the screen knows and which it showed as
// another's entry in the queue, and one the session refuses says so, by
// Enter and the menu.
func TestRetryForAnotherUserSendsNothing(t *testing.T) {
	const said = "not sent: you are signed in as another account now"
	refusing := func(es ...client.OutboxEntry) (*Shell, *[]client.RetryFor) {
		m, _ := queueShell(es...)
		var on []client.RetryFor
		m.retrySend = func(_ int, _ uint64, by client.RetryFor) bool { on = append(on, by); return false }
		selectKey(t, m, 1)
		return m, &on
	}
	check := func(name string, m *Shell, on []client.RetryFor, want client.RetryFor) {
		t.Helper()
		if noteText(m) != said || !reflect.DeepEqual(on, []client.RetryFor{want}) {
			t.Errorf("%s: %q on %+v, want %+v", name, noteText(m), on, want)
		}
	}
	{
		m, on := refusing(mineFailed(1))
		keys(m, "enter")
		check("enter", m, *on, client.RetryFor{User: "lars"})
	}
	// One shown as another's and one not yet: only the first is named.
	m, on := refusing(mineFailed(1), theirsFailed(2), mineFailed(3), behind(4))
	pressRetry(m)
	check("beside another's", m, *on, client.RetryFor{User: "lars", Others: []uint64{2}})
	// Both shown, the one in another room's queue apart.
	ops := theirsFailed(4)
	ops.Post.RoomID = "ops"
	m, on = refusing(mineFailed(1), theirsFailed(2), theirsFailed(3), ops)
	pressRetry(m)
	check("beside two of another's", m, *on, client.RetryFor{User: "lars", Others: []uint64{2, 3}})
	m, on = refusing(theirsFailed(1))
	keys(m, "enter", "down", "up")
	choose(t, m, "Send as @lars")
	check("Send as", m, *on, client.RetryFor{User: "lars", Others: []uint64{1}})
	m, on = refusing(stalledPost(1))
	keys(m, "enter")
	choose(t, m, "Try again")
	check("menu", m, *on, client.RetryFor{User: "lars"})

	// The new sign-in is shown, the entries' failure as another's not yet.
	m, on = refusing(mineFailed(1))
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob", Name: proto.Some("Bob")}}})
	keys(m, "enter")
	check("before the outbox's news", m, *on, client.RetryFor{User: "bob"})
	// The same beside one that the screen shows as another's already.
	m, on = refusing(mineFailed(1), theirsFailed(2))
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob", Name: proto.Some("Bob")}}})
	pressRetry(m)
	check("before the outbox's news, beside another's", m, *on, client.RetryFor{User: "bob", Others: []uint64{2}})

	// In a room open to read, those that join first.
	m, _ = skShell(t, true, skNamed(t, "failed"), nil)
	room := m.cur.id
	es := []client.OutboxEntry{mineFailed(7), theirsFailed(8), theirsFailed(9)}
	for k := range es {
		es[k].Post.RoomID = room
	}
	es[2].Method, es[2].Command, es[2].Post = proto.MethodCommand, client.Command{RoomID: room, Text: "/me waves"}, client.Post{}
	feed(m, outboxOf(es...))
	var as []client.RetryFor
	m.retryJoin = func(_ int, _ uint64, by client.RetryFor) bool { as = append(as, by); return false }
	pressRetry(m)
	check("a room open to read", m, as, client.RetryFor{User: m.servers[0].youID, Others: []uint64{8}})
}

func diff(a, b []string) []string {
	var out []string
	for i, s := range a {
		if i >= len(b) || b[i] != s {
			out = append(out, s)
		}
	}
	return out
}
