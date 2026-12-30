package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Marking read on purpose (docs/DESIGN.md §4.5; slice M2.4b).

// markAsks records the MarkRead asks m makes, by server.
type markAsks struct {
	srv  []int
	asks []client.MarkAsk
	drop bool // the hook drops the asks, as MarkRead past maxMarks
}

func recordMarks(m *Shell) *markAsks {
	r := &markAsks{}
	m.markHook = func(i int, a client.MarkAsk) bool {
		r.srv, r.asks = append(r.srv, i), append(r.asks, a)
		return !r.drop
	}
	return r
}

// noticeText is the status bar's notice, "" for none.
func noticeText(m *Shell) string {
	if m.notice == nil {
		return ""
	}
	return m.notice.text.String()
}

// markPick marks read on the selected gap, older or failure row as the user
// does (M4.1e3, B8, B13): the menu's row, or /read where Enter tries the row
// again.
func markPick(t *testing.T, m *Shell) {
	t.Helper()
	if m.retriesAtOnce(m.selItem()) {
		keys(m, typed("/read")...)
		keys(m, "enter")
		return
	}
	m.menuEnter = time.Time{} // as time passing: Enter opens a menu again
	keys(m, "enter")
	choose(t, m, "Mark read past them")
	m.menuEnter = time.Time{}
}

// pressRetry does what R did (M4.1e3, B8): Enter where it tries the selected
// row at once, else the menu's row for it; on a row with neither it runs the
// action, so that its refusal, or its silence, is still pinned.
func pressRetry(m *Shell) tea.Cmd {
	// As time passing: Enter acts again, also on a row the selection came to.
	m.menuEnter, m.triedAt, m.cameAt, m.notice = time.Time{}, time.Time{}, time.Time{}, nil
	if it := m.selItem(); it != nil && m.top() == modeSelection {
		if m.retriesAtOnce(it) {
			return keys(m, "enter")
		}
		keys(m, "enter")
		if m.msgMenu != nil {
			for n, r := range m.msgMenu.rows {
				if r.act != actRetry {
					continue
				}
				for range m.msgMenu.rows {
					keys(m, "up")
				}
				for range n {
					keys(m, "down")
				}
				cmd := keys(m, "enter")
				m.menuEnter = time.Time{}
				return cmd
			}
			keys(m, "esc")
		}
	}
	cmd, _ := m.do(actRetry, "", tea.KeyPressMsg{})
	return tea.Batch(cmd, feed(m, nil))
}

// C9, B4: the mark on a selected gap row, older row and failure row (the
// menu's, or /read where Enter retries) asks to mark the current room read; a
// page that is loading keeps loading (the mark asks for no page and cancels
// none). The session's answer is said:
// "marked read", and R is saved.
func TestMarkReadOnRows(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    client.RoomView
		keys []string
		kind store.RowKind
	}{
		{"gap", gapView(true, nil), []string{"esc", "k", "k"}, store.RowGap},
		{"gap loading", gapView(true, gapLoad(false, 0)), []string{"esc", "k", "k"}, store.RowGap},
		{"gap not available", gapView(false, nil), []string{"esc", "k", "k"}, store.RowGap},
		{"older", gapView(true, nil), []string{"esc", "k", "k", "k", "k", "k"}, store.RowOlder},
		{"older loading", gapView(true, olderLoad(false, 0)), []string{"esc", "k", "k", "k", "k", "k"}, store.RowOlder},
		{"failure", failedView(), []string{"esc", "k", "k"}, store.RowFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, pages := pagingShell(100, 40, tc.v)
			rec := recordMarks(m)
			keys(m, tc.keys...)
			if selKind(m) != tc.kind {
				t.Fatalf("selected %v, want %v", selKind(m), tc.kind)
			}
			before := len(*pages)
			load := m.paneOf(m.cur).view.Load
			markPick(t, m)
			if len(rec.asks) != 1 || rec.asks[0].Room != "g" || rec.asks[0].All || rec.srv[0] != 0 {
				t.Fatalf("asks %+v", rec.asks)
			}
			if len(*pages) != before || m.paneOf(m.cur).view.Load != load {
				t.Errorf("m changed the page load: asks %+v", (*pages)[before:])
			}
			feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{"g": 42})})
			if got := noticeText(m); got != "marked read" {
				t.Errorf("notice %q", got)
			}
		})
	}
}

// C10, B4, B11: m on a selected message does nothing; m in the sidebar
// cursor still mutes: it gives the mute's own answer.
func TestMarkReadKeyElsewhere(t *testing.T) {
	m, _ := pagingShell(100, 40, gapView(true, nil))
	rec := recordMarks(m)
	keys(m, "esc", "m")
	if selKind(m) != -1 || len(rec.asks) != 0 || m.notice != nil {
		t.Errorf("m on a message: selected %v, asks %+v, notice %q", selKind(m), rec.asks, noticeText(m))
	}

	servers, ev := roomServers()
	m = shellWith(Options{}, 100, 22, servers, ev...)
	rec = recordMarks(m)
	toCursor(t, m, "general")
	keys(m, "m")
	// The mute's own answer: this server has no mutes (no status).
	if got := noticeText(m); !strings.Contains(got, "has no mutes") || len(rec.asks) != 0 {
		t.Errorf("m in the cursor: notice %q, asks %+v", got, rec.asks)
	}
}

// C12, C13, B5, B6: /read asks to mark the current room, clears the
// draft, and says the answer: "marked read", or "nothing unread" when the
// session changed nothing. An answer to an earlier ask saves its R but
// says nothing.
func TestMarkReadCommand(t *testing.T) {
	m, s := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	cur := m.cur
	keys(m, typed("/read")...)
	keys(m, "enter")
	if len(rec.asks) != 1 || rec.asks[0] != (client.MarkAsk{ID: rec.asks[0].ID, Room: cur.id}) || len(m.draft) != 0 {
		t.Fatalf("asks %+v, draft %q", rec.asks, string(m.draft))
	}
	feed(m, serverMsg{0, client.Marked{ID: rec.asks[0].ID}})
	if got := noticeText(m); got != "nothing unread" {
		t.Errorf("nothing changed: notice %q", got)
	}
	// K2: R moved only past posts of yours: nothing unread (the session
	// saved it: client.TestSessionSavesMarkedRooms).
	keys(m, typed("/read")...)
	keys(m, "enter")
	feed(m, serverMsg{0, client.Marked{ID: rec.asks[1].ID, Rooms: map[string]store.LogID{cur.id: 5}}})
	if got := noticeText(m); got != "nothing unread" {
		t.Errorf("no mark shown: notice %q", got)
	}
	rec.asks = rec.asks[:1] // so the asks below are asks[1] and asks[2], as before this case
	keys(m, typed("/read")...)
	keys(m, "enter")
	keys(m, typed("/read")...)
	keys(m, "enter")
	feed(m, serverMsg{0, marked(rec.asks[1].ID, map[string]store.LogID{cur.id: 7})})
	if m.notice != nil {
		t.Errorf("an earlier answer: notice %q", noticeText(m))
	}
	feed(m, serverMsg{0, marked(rec.asks[2].ID, map[string]store.LogID{cur.id: 9})})
	if got := noticeText(m); got != "marked read" {
		t.Errorf("notice %q", got)
	}
	if len(s.posts) != 0 {
		t.Errorf("sent %q", s.texts())
	}
}

// C14, B6: /read all asks to mark every room of the current room's
// server, and says how many rooms changed, on which server.
func TestMarkReadAllCommand(t *testing.T) {
	for _, tc := range []struct {
		rooms   map[string]store.LogID
		cleared map[string]bool // nil: every room of rooms showed a mark
		want    string
	}{
		{map[string]store.LogID{"general": 5, "o1": 6, "dm": 7}, nil, "marked read: 3 rooms on Example Chat"},
		{map[string]store.LogID{"dm": 7}, nil, "marked read: 1 room on Example Chat"},
		// A room the UI does not list is not counted (P4 of the spec review).
		{map[string]store.LogID{"dm": 7, "not-listed": 8}, nil, "marked read: 1 room on Example Chat"},
		// K2: rooms whose R moved only past posts of yours are saved, not counted.
		{map[string]store.LogID{"general": 5, "o1": 6, "dm": 7}, map[string]bool{"dm": true}, "marked read: 1 room on Example Chat"},
		{nil, nil, "nothing unread"},
	} {
		m, _ := inputShell(Options{}, 100, 30)
		rec := recordMarks(m)
		keys(m, typed("/read all")...)
		keys(m, "enter")
		if len(rec.asks) != 1 || !rec.asks[0].All || rec.srv[0] != m.cur.srv {
			t.Fatalf("asks %+v", rec.asks)
		}
		// Another server's answer is not this ask's.
		feed(m, serverMsg{1, marked(rec.asks[0].ID, map[string]store.LogID{"rm-4f2a91": 3})})
		if m.notice != nil {
			t.Errorf("another server's answer said %q", noticeText(m))
		}
		ans := marked(rec.asks[0].ID, tc.rooms)
		if tc.cleared != nil {
			ans.Cleared = tc.cleared
		}
		feed(m, serverMsg{0, ans})
		if got := noticeText(m); got != tc.want {
			t.Errorf("notice %q, want %q", got, tc.want)
		}
		if !strings.Contains(plainScreen(m), tc.want) {
			t.Errorf("not drawn:\n%s", plainScreen(m))
		}
	}
}

// C15, B6: any other line whose first word is /read warns in the warning
// color and keeps the draft; with no room open, /read and /read all say
// "no room open" and keep it.
func TestMarkReadUsage(t *testing.T) {
	for _, line := range []string{"/read foo", "/read all now", "/read  all  x", "/read ALL"} {
		m, s := inputShell(Options{}, 100, 30)
		rec := recordMarks(m)
		keys(m, typed(line)...)
		keys(m, "enter")
		if noticeText(m) != "/read or /read all" || m.notice.st != stWarn || string(m.draft) != line || len(rec.asks) != 0 || len(s.posts) != 0 {
			t.Errorf("%q: notice %q, draft %q, asks %+v, sent %q", line, noticeText(m), string(m.draft), rec.asks, s.texts())
		}
	}
	for _, line := range []string{"/read", "/read all"} {
		m := NewShell(oneServer(), Options{})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
		rec := recordMarks(m)
		if m.roomOf(m.cur) != nil {
			t.Fatal("a room is open")
		}
		keys(m, typed(line)...)
		keys(m, "enter")
		if noticeText(m) != "no room open" || string(m.draft) != line || len(rec.asks) != 0 {
			t.Errorf("%q: notice %q, draft %q, asks %+v", line, noticeText(m), string(m.draft), rec.asks)
		}
	}
}

// C16, N116, B7: /read and /read all run locally and are never sent as
// a command or a message; //read sends a message that starts with /read.
func TestN116_ReadIsLocal(t *testing.T) {
	for _, line := range []string{"/read", "/read all", "/read foo", "/read all now"} {
		m, s := inputShell(Options{}, 100, 30)
		recordMarks(m)
		keys(m, typed(line)...)
		keys(m, "enter")
		if len(s.posts) != 0 || len(s.cmds) != 0 { // M3.8a2 B15: no command
			t.Errorf("%q sent %q, commands %+v", line, s.texts(), s.cmds)
		}
	}
	m, s := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	keys(m, typed("//read all")...)
	keys(m, "enter")
	if !slices.Equal(s.texts(), []string{"/read all"}) || len(rec.asks) != 0 {
		t.Errorf("//read all: sent %q, asks %+v", s.texts(), rec.asks)
	}
}

// C17, B8: marking read works while the terminal is not attended: the
// ask is made, and its answer is said. The session saves each room's R
// to state.json (client.TestSessionSavesMarkedRooms): the shell saves
// nothing for it.
func TestMarkReadNotAttended(t *testing.T) {
	st := &fakeState{}
	m := stateShell(t, st, false, sixRecs()...)
	rec := recordMarks(m)
	keys(m, "alt+1") // choose g
	keys(m, typed("/read all")...)
	feed(m, tea.BlurMsg{})
	keys(m, "enter")
	feed(m, tea.BlurMsg{})
	if m.attended() || len(rec.asks) != 1 {
		t.Fatalf("attended %v, asks %+v", m.attended(), rec.asks)
	}
	st.sets = nil
	feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{"g": 900, "o": 800})})
	if len(st.sets) != 0 || noticeText(m) != "marked read: 2 rooms on Example Chat" {
		t.Errorf("saved %v, notice %q", st.sets, noticeText(m))
	}
}

// C19, S-M11: /read all's message names the server as its heading does:
// a hostile title is drawn sanitized, and a marker after it is drawn.
func TestMarkReadSanitizesServer(t *testing.T) {
	run := func(h string) *Shell {
		m, _ := inputShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Chat" + h + "END", Capabilities: []string{"rooms", "history"}}}})
		rec := recordMarks(m)
		keys(m, typed("/read all")...)
		keys(m, "enter")
		feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{"general": 5, "dm": 7})})
		return m
	}
	plain := screen(run(""))
	if !strings.Contains(ansi.Strip(plain), "marked read: 2 rooms on ChatEND") {
		t.Fatalf("not drawn:\n%s", ansi.Strip(plain))
	}
	m := run(hostile.All)
	s := screen(m)
	hostile.Check(t, "read all", s, hostile.Styles(plain))
	if got := noticeText(m); !strings.HasPrefix(got, "marked read: 2 rooms on Chat") || !strings.HasSuffix(got, "END") {
		t.Errorf("notice %q", got)
	}
	if row := screenRow(m, "marked read"); !strings.Contains(row, "END") {
		t.Errorf("marker not drawn after the name: %q", row)
	}
}

// C11, B5: after a mark, the session's counts clear the room's marks and
// N99's edited mention; the divider stays where it is while the room is
// current; a message that comes after counts as unread.
func TestMarkReadKeepsDivider(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 5, 2, &now)
	feed(m, tea.BlurMsg{}) // not attended: nothing reads it on its own
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[1].id), Count: 4, Mentions: 1, Edited: store.LogID(recs[0].id), EditedMentions: 1}})
	p := m.paneOf(m.cur)
	if !p.hasDiv || p.div != store.LogID(recs[1].id) {
		t.Fatalf("divider %v at %d", p.hasDiv, p.div)
	}
	asks := recordMarks(m)
	m.markRead(false)
	newest := store.LogID(recs[4].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest}}, serverMsg{0, marked(asks.asks[0].ID, map[string]store.LogID{"g": newest})})
	if got := readOf(m, "g"); got.r != newest || got.unread != 0 || got.mentions != 0 || got.edited != 0 {
		t.Errorf("after the mark: %+v", got)
	}
	if !p.hasDiv || p.div != store.LogID(recs[1].id) || !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("the divider moved: %v at %d\n%s", p.hasDiv, p.div, plainScreen(m))
	}
	if mk, ok := m.markOnly(m.roomOf(m.cur), true); ok {
		t.Errorf("a mark after marking read: %q", mk.text.String())
	}
	more := append(recs, rec{id: at(0, 9, 0), from: "bob", text: "after the mark"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: newest, Count: 1}})
	if got := readOf(m, "g"); got.unread != 1 {
		t.Errorf("a message after: %+v, want unread", got)
	}
}

// C15, B6: on the welcome screen /read is a server address, not a
// command (the user, 2026-12-12): Enter reads it as one (it is not a
// valid address), and nothing is marked. A signed-out server with no room open says "no room open".
func TestMarkReadWelcomeAndSignedOut(t *testing.T) {
	m := shellWith(Options{}, 72, 18, nil)
	withAccounts(m, SignInOutcome{Reason: "connection refused"})
	rec := recordMarks(m)
	keys(m, typed("/read")...)
	keys(m, "enter")
	if s := plainScreen(m); len(rec.asks) != 0 || m.notice != nil || !strings.Contains(s, "not an address") || !strings.Contains(s, "Address › /read") {
		t.Errorf("welcome: asks %+v, notice %q\n%s", rec.asks, noticeText(m), s)
	}

	m = NewShell(oneServer(), Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24})
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	rec = recordMarks(m)
	keys(m, typed("/read")...)
	keys(m, "enter")
	if noticeText(m) != "no room open" || len(rec.asks) != 0 {
		t.Errorf("signed out: notice %q, asks %+v", noticeText(m), rec.asks)
	}
}

// C28, B12: on a server with no session, /read, /read all and the menu's mark
// say "not connected" and keep the draft, saving nothing to the input history.
func TestMarkReadNotConnected(t *testing.T) {
	for _, line := range []string{"/read", "/read all"} {
		m, s := inputShell(Options{}, 100, 30)
		m.servers[m.cur.srv].session = nil
		m.servers[m.cur.srv].youID = "u-ada" // the history is kept
		keys(m, typed(line)...)
		keys(m, "enter")
		if noticeText(m) != "not connected" || string(m.draft) != line || len(s.posts) != 0 {
			t.Errorf("%q: notice %q, draft %q, sent %q", line, noticeText(m), string(m.draft), s.texts())
		}
		if h := m.historyHere(); len(h) != 0 {
			t.Errorf("%q: saved to the history: %q", line, h)
		}
		// Once it can be asked, the same line runs and is saved.
		recordMarks(m)
		keys(m, "enter")
		if h := m.historyHere(); len(m.draft) != 0 || !slices.Equal(h, []string{line}) {
			t.Errorf("%q asked: draft %q, history %q", line, string(m.draft), h)
		}
	}
	m, _ := pagingShell(100, 40, gapView(true, nil))
	m.servers[m.cur.srv].session = nil
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v", selKind(m))
	}
	markPick(t, m)
	if got := noticeText(m); got != "not connected" {
		t.Errorf("m: notice %q", got)
	}
}

// C28, B12: an ask MarkRead drops is not waited on: the status bar still
// answers the last ask queued.
func TestMarkReadDroppedNotWaited(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	cur := m.cur
	keys(m, typed("/read")...)
	keys(m, "enter")
	rec.drop = true
	keys(m, typed("/read all")...)
	keys(m, "enter")
	if len(rec.asks) != 2 || len(m.draft) != 0 {
		t.Fatalf("asks %+v, draft %q", rec.asks, string(m.draft))
	}
	feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{cur.id: 9})})
	if got := noticeText(m); got != "marked read" {
		t.Errorf("notice %q", got)
	}
}

// fix-read-dropped-mark, F1-F2: an ask MarkRead drops is said at once,
// whether or not an earlier ask waits; the earlier one is still waited
// on, and its answer is still said when it comes.
func TestMarkReadDroppedSaysSo(t *testing.T) {
	const one, all = "not marked: too busy; mark it again", "not marked: too busy; mark them again"
	for _, line := range []string{"/read", "/read all"} {
		want := one
		if line == "/read all" {
			want = all
		}
		// Nothing waits: the drop is the only answer.
		m, _ := inputShell(Options{}, 100, 30)
		m.servers[m.cur.srv].youID = "u-ada" // the history is kept
		rec := recordMarks(m)
		rec.drop = true
		keys(m, typed(line)...)
		keys(m, "enter")
		if len(rec.asks) != 1 {
			t.Fatalf("%q: asks %+v", line, rec.asks)
		}
		if got := noticeText(m); got != want {
			t.Errorf("%q, nothing waits: notice %q, want %q", line, got, want)
		}
		if m.marking != (markAsk{}) {
			t.Errorf("%q: waits on the dropped ask: %+v", line, m.marking)
		}
		// F3: the line is saved to the input history and the draft cleared.
		if h := m.historyHere(); len(m.draft) != 0 || !slices.Equal(h, []string{line}) || m.notice.st != stPlain {
			t.Errorf("%q dropped: draft %q, history %q, style %v", line, string(m.draft), h, m.notice.st)
		}
		// An earlier ask waits: the drop is said, and the earlier answer
		// still comes (B12 of M2.4b).
		m, _ = inputShell(Options{}, 100, 30)
		m.servers[m.cur.srv].youID = "u-ada"
		rec = recordMarks(m)
		cur := m.cur
		keys(m, typed("/read")...)
		keys(m, "enter")
		rec.drop = true
		keys(m, typed(line)...)
		keys(m, "enter")
		if got := noticeText(m); got != want || m.notice.st != stPlain {
			t.Errorf("%q, one waits: notice %q, want %q", line, got, want)
		}
		if h := m.historyHere(); len(m.draft) != 0 || len(h) == 0 || h[0] != line {
			t.Errorf("%q, one waits: draft %q, history %q", line, string(m.draft), h)
		}
		feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{cur.id: 9})})
		if got := noticeText(m); got != "marked read" {
			t.Errorf("%q: the earlier answer: notice %q", line, got)
		}
	}
	// The menu's mark on a gap row says the same as /read.
	m, _ := pagingShell(100, 40, gapView(true, nil))
	rec := recordMarks(m)
	rec.drop = true
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v", selKind(m))
	}
	markPick(t, m)
	if got := noticeText(m); len(rec.asks) != 1 || got != one || m.notice.st != stPlain {
		t.Errorf("m: asks %d, notice %q, want %q", len(rec.asks), got, one)
	}
	// A mark while an earlier one waits: the drop is said, and the earlier
	// answer still comes.
	m, _ = pagingShell(100, 40, gapView(true, nil))
	rec = recordMarks(m)
	cur := m.cur
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v", selKind(m))
	}
	markPick(t, m)
	rec.drop = true
	markPick(t, m)
	if got := noticeText(m); len(rec.asks) != 2 || got != one {
		t.Errorf("m, one waits: asks %d, notice %q, want %q", len(rec.asks), got, one)
	}
	feed(m, serverMsg{0, marked(rec.asks[0].ID, map[string]store.LogID{cur.id: 9})})
	if got := noticeText(m); got != "marked read" {
		t.Errorf("m: the earlier answer: notice %q", got)
	}
}

// marked is the session's answer to a mark whose rooms all showed a mark.
func marked(id uint64, rooms map[string]store.LogID) client.Marked {
	cleared := map[string]bool{}
	for room := range rooms {
		cleared[room] = true
	}
	return client.Marked{ID: id, Rooms: rooms, Cleared: cleared}
}

// N3 (docs/DESIGN.md §4.5): a mark of the current room names
// the user_id the UI acts as and the log epoch of the view its pane was
// built from; /read all names the user_id. A Marked that says the session
// dropped the ask (the room's log started over, or the account changed,
// before it applied) is said, asking to mark again.
func TestMarkDroppedSaysMarkAgain(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	cur := m.cur
	m.servers[cur.srv].youID = "u-ada"
	feed(m, serverMsg{cur.srv, client.Unread{RoomID: cur.id, R: 0, Count: 2, Reset: true, Epoch: 7}})
	feed(m, serverMsg{cur.srv, client.RoomView{RoomID: cur.id, Mode: store.Covered, Epoch: 7}})
	keys(m, typed("/read")...)
	keys(m, "enter")
	if want := (client.MarkAsk{ID: rec.asks[0].ID, Room: cur.id, User: "u-ada", Epoch: 7}); len(rec.asks) != 1 || rec.asks[0] != want {
		t.Fatalf("asks %+v, want %+v", rec.asks, want)
	}
	feed(m, serverMsg{cur.srv, client.Marked{ID: rec.asks[0].ID, Dropped: true}})
	if got, want := noticeText(m), "not marked: the room changed; mark it again"; got != want {
		t.Errorf("room: notice %q, want %q", got, want)
	}
	keys(m, typed("/read all")...)
	keys(m, "enter")
	if a := rec.asks[1]; !a.All || a.User != "u-ada" {
		t.Fatalf("all: ask %+v", a)
	}
	feed(m, serverMsg{cur.srv, client.Marked{ID: rec.asks[1].ID, Dropped: true}})
	if got, want := noticeText(m), "not marked: the rooms changed; mark them again"; got != want {
		t.Errorf("all: notice %q, want %q", got, want)
	}
}

// N3, C8: a Dropped answer to an earlier ask says nothing, as other earlier
// answers; the latest ask's answer is said.
func TestMarkDroppedEarlierAskSaysNothing(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	cur := m.cur
	feed(m, serverMsg{cur.srv, client.Unread{RoomID: cur.id, R: 0, Count: 2, Reset: true, Epoch: 7}})
	feed(m, serverMsg{cur.srv, client.RoomView{RoomID: cur.id, Mode: store.Covered, Epoch: 7}})
	keys(m, typed("/read")...)
	keys(m, "enter")
	keys(m, typed("/read all")...)
	keys(m, "enter")
	if len(rec.asks) != 2 {
		t.Fatalf("asks %+v", rec.asks)
	}
	before := noticeText(m)
	feed(m, serverMsg{cur.srv, client.Marked{ID: rec.asks[0].ID, Dropped: true}})
	if got := noticeText(m); got != before {
		t.Errorf("the earlier ask's Dropped answer said %q", got)
	}
	feed(m, serverMsg{cur.srv, client.Marked{ID: rec.asks[1].ID, Dropped: true}})
	if got, want := noticeText(m), "not marked: the rooms changed; mark them again"; got != want {
		t.Errorf("the latest ask: notice %q, want %q", got, want)
	}
}

// N3, F5: before the pane has a view, a mark of the current room sends the
// epoch of the room's last Unread.
func TestMarkWithoutViewSendsTheUnreadsEpoch(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	rec := recordMarks(m)
	cur := m.cur
	if p := m.panes[cur]; p != nil && p.view != nil {
		t.Fatalf("the pane has a view already: %+v", p.view)
	}
	feed(m, serverMsg{cur.srv, client.Unread{RoomID: cur.id, R: 0, Count: 2, Reset: true, Epoch: 5}})
	keys(m, typed("/read")...)
	keys(m, "enter")
	if len(rec.asks) != 1 || rec.asks[0].Epoch != 5 {
		t.Errorf("asks %+v, want one at epoch 5", rec.asks)
	}
}

// N3, F5 (found by the second code review of this fix): the menu's mark on a
// selected row, the third form of the mark, names the user_id the UI acts as
// and the epoch of the view the pane shows, and its Dropped answer is said.
func TestMarkKeyDroppedSaysMarkAgain(t *testing.T) {
	v := gapView(true, nil)
	v.Epoch = 9
	m, _ := pagingShell(100, 40, v)
	rec := recordMarks(m)
	m.servers[m.cur.srv].youID = "u-ada"
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v", selKind(m))
	}
	markPick(t, m)
	if want := (client.MarkAsk{ID: rec.asks[0].ID, Room: m.cur.id, User: "u-ada", Epoch: 9}); len(rec.asks) != 1 || rec.asks[0] != want {
		t.Fatalf("asks %+v, want %+v", rec.asks, want)
	}
	feed(m, serverMsg{m.cur.srv, client.Marked{ID: rec.asks[0].ID, Dropped: true}})
	if got, want := noticeText(m), "not marked: the room changed; mark it again"; got != want {
		t.Errorf("notice %q, want %q", got, want)
	}
}

// fix-signed-out-send-gates, F3: after StateChanged{Closed} the room stays
// in view and the UI keeps the ended session (the hook stands in for it),
// so /read and /read all (the gate m shares) say "not connected" and ask
// nothing, the draft kept and not saved, as with no session (B12). After
// {SignedOut} the server's rooms leave the view: "no room open"
// (TestMarkReadWelcomeAndSignedOut).
func TestMarkReadAfterClosed(t *testing.T) {
	for _, line := range []string{"/read", "/read all"} {
		m, _ := inputShell(Options{}, 100, 30)
		m.goTo(roomRef{0, "general"})
		feed(m, serverMsg{0, client.StateChanged{State: client.Closed}})
		rec := recordMarks(m)
		keys(m, typed(line)...)
		keys(m, "enter")
		if len(rec.asks) != 0 || noticeText(m) != "not connected" || string(m.draft) != line || len(m.historyHere()) != 0 {
			t.Errorf("%q: asks %+v, notice %q, draft %q, history %q", line, rec.asks, noticeText(m), string(m.draft), m.historyHere())
		}
	}
}

// fix-signed-out-send-gates, F3: the menu's mark on a selected gap row after
// Closed shares /read's gate: "not connected", nothing asked.
func TestMarkKeyAfterClosed(t *testing.T) {
	m, _ := pagingShell(100, 40, gapView(true, nil))
	rec := recordMarks(m)
	feed(m, serverMsg{m.cur.srv, client.StateChanged{State: client.Closed}})
	keys(m, "esc", "k", "k")
	if selKind(m) != store.RowGap {
		t.Fatalf("selected %v", selKind(m))
	}
	markPick(t, m)
	if len(rec.asks) != 0 || noticeText(m) != "not connected" {
		t.Errorf("asks %+v, notice %q", rec.asks, noticeText(m))
	}
}

// fix-signed-out-send-gates, F4: while offline (Idle, Connecting,
// Backoff) or before the first sign-in (AwaitServer, SigningIn, Listing)
// the session is alive, so /read and /read all still ask.
func TestMarkReadStillAsksInBackoff(t *testing.T) {
	states := []client.State{client.Idle, client.Connecting, client.AwaitServer, client.SigningIn, client.Listing, client.Backoff}
	for _, st := range states {
		for _, line := range []string{"/read", "/read all"} {
			t.Run(st.String()+" "+line, func(t *testing.T) {
				m, _ := inputShell(Options{}, 100, 30)
				m.goTo(roomRef{0, "general"})
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				rec := recordMarks(m)
				keys(m, typed(line)...)
				keys(m, "enter")
				if len(rec.asks) != 1 {
					t.Errorf("asks %+v, notice %q", rec.asks, noticeText(m))
				}
			})
		}
	}
}
