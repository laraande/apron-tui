package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// The keys of selection mode on every kind of selected row (M4.1e1, B1, B2,
// C1, docs/briefs/M4.1e1.md): what each says or does, recorded as a golden
// that the refactor to one list of offers did not change.

// skKeys are the keys of M3.10j2a B1, and S; L, M, R, x, S and m do
// nothing on any row (M4.1e3, B8).
var skKeys = []string{"r", "+", "t", "e", "d", "x", "c", "y", "o", "v", "p", "L", "M", "R", "S", "m", "enter"}

// skFx are what a key did that no screen shows: the session's calls.
type skFx struct {
	outbox *outbox
	reads  *joinRec
	calls  []string
}

func (f *skFx) reset() {
	f.calls = nil
	f.outbox.posts, f.outbox.cmds, f.outbox.discards, f.outbox.retries = nil, nil, nil, nil
	f.reads.reads, f.reads.rooms = nil, nil
}

// skRow is one kind of selected row: the events that make it, and which
// item of the pane it is (nil: no row is selected).
type skRow struct {
	name string
	feed func(t *testing.T, m *Shell, room string)
	is   func(it *item) bool
}

// skViewOf is a view of room that holds recs.
func skViewOf(room string, recs ...rec) client.RoomView {
	st := store.New(store.Config{History: true})
	for _, r := range recs {
		r.room = room
		st.ApplyMessage([]byte(r.json()))
	}
	return roomViewOf(st, room, "lars")
}

// skMessages are the messages every row's view holds.
func skMessages() (mine, other, long, file, gone rec) {
	mine = rec{id: at(4, 9, 1), from: "lars", name: "Lars", text: "mine, with a link https://example.org/a"}
	other = rec{id: at(4, 9, 2), from: "bob", name: "Bob", text: "theirs\non two lines"}
	long = rec{id: at(4, 9, 3), from: "lars", name: "Lars", text: lines(40)}
	file = embedRec("a file", upl("a.png", picOrigin+"a.png", og(map[string]any{"image": map[string]any{"url": picOrigin + "a.png"}})))
	file.id, file.from, file.name = at(4, 9, 4), "bob", "Bob"
	gone = rec{id: at(4, 9, 5), log: at(4, 9, 6), from: "lars", name: "Lars", text: "gone", extra: map[string]any{"deleted": true}}
	return mine, other, long, file, gone
}

// skView puts the five messages into the room.
func skView(m *Shell, room string) {
	mine, other, long, file, gone := skMessages()
	feed(m, serverMsg{0, skViewOf(room, mine, other, long, file, gone)})
}

// skIsMsg reports the message of rec r.
func skIsMsg(r rec) func(it *item) bool {
	return func(it *item) bool { return !it.block() && !it.notice && it.key.id == store.LogID(r.id) }
}

// skEntry puts the messages and outbox entry e of room into the pane, and
// reports the row of the entry.
func skEntry(e func(room string) client.OutboxEntry) (func(*testing.T, *Shell, string), func(*item) bool) {
	return func(t *testing.T, m *Shell, room string) {
		skView(m, room)
		feed(m, outboxOf(e(room)))
	}, func(it *item) bool { return it.out != nil && !it.out.sent && it.out.e.Key == 7 }
}

// skPost is a post of room that is in state st.
func skPost(st client.EntryState, mod func(*client.OutboxEntry)) func(string) client.OutboxEntry {
	return func(room string) client.OutboxEntry {
		e := client.OutboxEntry{Key: 7, Post: client.Post{RoomID: room, Text: "an unsent line", Format: "markdown"}, State: st}
		if mod != nil {
			mod(&e)
		}
		return e
	}
}

// skStore is room's view from a store set up by setup, holding the messages
// of gapRecs.
func skStore(room string, setup func(st *store.Store)) client.RoomView {
	st := store.New(store.Config{History: true})
	setup(st)
	for _, r := range gapRecs() {
		r.room = room
		st.ApplyMessage([]byte(r.json()))
	}
	v := roomViewOf(st, room, "lars")
	return v
}

func skGap(room string) client.RoomView {
	return skStore(room, func(st *store.Store) {
		st.SetTracked(room, true)
		st.Cover(room, store.LogID(at(0, 7, 0)), gapFrom-1)
		st.Cover(room, gapTo+1, store.LogID(at(0, 9, 45)))
	})
}

func skFailed(room string) client.RoomView {
	return skStore(room, func(st *store.Store) {
		st.SetTracked(room, true)
		st.Cover(room, store.LogID(at(0, 7, 0)), store.LogID(at(0, 9, 45)))
		st.SetFailed(room, true)
	})
}

func localKind(k store.RowKind) func(it *item) bool {
	return func(it *item) bool { return it.local != nil && it.local.kind == k }
}

func skRows() []skRow {
	mine, other, long, file, gone := skMessages()
	msg := func(name string, r rec) skRow {
		return skRow{name, func(_ *testing.T, m *Shell, room string) { skView(m, room) }, skIsMsg(r)}
	}
	entry := func(name string, e func(string) client.OutboxEntry) skRow {
		f, is := skEntry(e)
		return skRow{name, f, is}
	}
	rows := []skRow{
		msg("your message", mine),
		msg("their message", other),
		msg("folding", long),
		msg("with a file", file),
		msg("deleted", gone),
		{"server notice", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			n := noticeMsg(room, "~server", "a notice https://example.org/n")
			feed(m, n)
		}, func(it *item) bool { return it.notice && !it.own }},
		{"own notice", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			m.addOwn(m.cur, "something happened", false, true)
		}, func(it *item) bool { return it.own }},
		{"retry notice", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			m.addOwn(m.cur, "history failed", true, true)
		}, func(it *item) bool { return it.own && it.retry }},
		entry("failed", skPost(client.Failed, func(e *client.OutboxEntry) {
			e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}
		})),
		entry("queued", skPost(client.Queued, nil)),
		entry("sending", skPost(client.Sending, nil)),
		{"held", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			e := skPost(client.Queued, func(e *client.OutboxEntry) { e.Held = true })(room)
			feed(m, outboxOf(withHolder(e)...))
		}, func(it *item) bool { return it.out != nil && it.out.e.Key == 7 }},
		entry("no reply", skPost(client.Sending, func(e *client.OutboxEntry) {
			e.Written, e.NoReply, e.Stalled = paneNow.Add(-30*time.Second), true, true
		})),
		entry("retry after", skPost(client.Failed, func(e *client.OutboxEntry) {
			e.Failure = &client.Failure{Cause: client.RateLimited}
			e.RetryAt = time.Date(2026, 12, 8, 14, 30, 5, 0, time.UTC)
		})),
		entry("command", func(room string) client.OutboxEntry {
			return client.OutboxEntry{Key: 7, Method: proto.MethodCommand, Command: client.Command{RoomID: room, Text: "/me waves"}, State: client.Queued}
		}),
		{"save under", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			feed(m, outboxOf(client.OutboxEntry{Key: 7, Method: proto.MethodMessage, State: client.Queued,
				Save: &client.SaveInfo{Kind: client.SaveEdit, Message: proto.LogID(mine.id), Text: "new words", From: room}}))
		}, func(it *item) bool { return it.out != nil && it.under() }},
		{"reaction under", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			feed(m, outboxOf(client.OutboxEntry{Key: 7, Method: proto.MethodReactions, State: client.Queued,
				React: &client.ReactInfo{Message: proto.LogID(other.id), Adds: []string{"👍"}, Room: room}}))
		}, func(it *item) bool { return it.out != nil && it.under() }},
		{"sent", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			p := m.paneOf(m.cur)
			m.seq++
			p.sent = append(p.sent, sentNote{key: itemKey{store.LogID(at(4, 9, 30)), m.seq, 0}, at: m.clock(),
				id: store.LogID(at(4, 9, 30)), room: room, text: "posted line"})
			p.dirty = true
		}, func(it *item) bool { return it.out != nil && it.out.sent }},
		{"echo", func(_ *testing.T, m *Shell, room string) {
			skView(m, room)
			p := m.paneOf(m.cur)
			m.seq++
			p.echoes = append(p.echoes, echoNote{key: itemKey{m.noticeAfter(p), m.seq, 0}, at: m.clock(), text: "/me waves"})
			p.dirty = true
		}, func(it *item) bool { return it.echo != nil }},
		{"gap", func(_ *testing.T, m *Shell, room string) { feed(m, serverMsg{0, skGap(room)}) }, localKind(store.RowGap)},
		{"older", func(_ *testing.T, m *Shell, room string) { feed(m, serverMsg{0, skGap(room)}) }, localKind(store.RowOlder)},
		{"failure", func(_ *testing.T, m *Shell, room string) { feed(m, serverMsg{0, skFailed(room)}) }, localKind(store.RowFailure)},
		{"failure retrying", func(_ *testing.T, m *Shell, room string) {
			feed(m, serverMsg{0, skFailed(room)})
			p := m.paneOf(m.cur)
			p.retrying, p.dirty = true, true
		}, localKind(store.RowFailure)},
		{"no row", func(_ *testing.T, m *Shell, room string) {
			v := client.RoomView{RoomID: room, You: "lars"}
			feed(m, serverMsg{0, v})
		}, nil},
	}
	return rows
}

// skState is a state of the room's server.
type skState struct {
	name string
	set  func(m *Shell)
}

var skStates = []skState{
	{"live", func(*Shell) {}},
	{"offline", func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) }},
	{"ended", func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Closed}}) }},
}

// skShell is a shell with row r selected in a joined room or, with
// reading, in one open to read; then more sets the state.
func skShell(t *testing.T, reading bool, r skRow, more func(m *Shell)) (*Shell, *skFx) {
	t.Helper()
	var m *Shell
	var s *outbox
	var jr *joinRec
	if reading {
		m, s, jr = readingShell(t, Options{}, 100, 40)
	} else {
		m, s, jr = joinShell(Options{}, 100, 40)
	}
	f := &skFx{outbox: s, reads: jr}
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat",
		Capabilities: []string{"rooms", "history", "command", "edit", "reactions"}}}})
	session, err := client.New(client.Config{Address: "wss://chat.example/"})
	if err != nil {
		t.Fatal(err)
	}
	m.servers[0].session = session
	rec := func(format string, a ...any) { f.calls = append(f.calls, fmt.Sprintf(format, a...)) }
	m.loadPage = func(_ int, a loadAsk) { rec("page %s", a.room) }
	m.markHook = func(_ int, a client.MarkAsk) bool { rec("mark"); return true }
	m.retrySend = func(_ int, k uint64, _ client.RetryFor) bool { rec("retry %d", k); return true }
	m.retryJoin = func(_ int, k uint64, _ client.RetryFor) bool { rec("retry joining %d", k); return true }
	m.editSave = func(int, store.Message, string, *[]string) (uint64, error) { rec("save"); return 1, nil }
	m.deleteSave = func(int, store.Message) (uint64, error) { rec("delete"); return 1, nil }
	m.reactSend = func(int, store.LogID, string, []string, []string) (uint64, error) { rec("react"); return 1, nil }
	m.hasPreview = func(int, string) bool { return true }
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	r.feed(t, m, m.cur.id)
	keys(m, "esc")
	if r.is != nil {
		found := false
		for range 100 {
			if it := m.selItem(); it != nil && r.is(it) {
				found = true
				break
			}
			keys(m, "k")
		}
		if !found {
			t.Fatalf("%s (reading %v): no such row\n%s", r.name, reading, plainScreen(m))
		}
	}
	if more != nil {
		more(m)
	}
	m.notice = nil
	f.reset()
	return m, f
}

// skSnap is what a key can change.
func skSnap(m *Shell, f *skFx) []string {
	var out []string
	add := func(name, v string) { out = append(out, name+"="+v) }
	add("mode", badges(m))
	note := ""
	if n := m.notice; n != nil {
		note = strconv.Itoa(int(n.st)) + " " + n.text.String() + " / " + n.short.String()
	}
	add("note", note)
	ask := ""
	if c := m.confirm; c != nil {
		ask = c.question
	}
	add("ask", ask)
	add("draft", strconv.Quote(string(m.draft)))
	add("reply", strconv.FormatBool(m.reply != nil))
	add("edit", strconv.FormatBool(m.edit != nil))
	add("menu", strconv.FormatBool(m.menu != nil))
	add("react", strconv.FormatBool(m.react != nil))
	add("move", strconv.FormatBool(m.move != nil))
	add("links", strconv.FormatBool(m.links != nil))
	add("previews", strconv.Itoa(len(m.previews)))
	add("unfolded", strconv.Itoa(len(m.unfolded)))
	p := m.panes[m.cur]
	add("retrying", strconv.FormatBool(p != nil && p.retrying))
	var calls []string
	calls = append(calls, f.calls...)
	if n := len(f.outbox.discards); n > 0 {
		calls = append(calls, fmt.Sprint("discard ", f.outbox.discards))
	}
	if n := len(f.reads.reads); n > 0 {
		calls = append(calls, fmt.Sprint("read ", f.reads.reads))
	}
	add("calls", strings.Join(calls, ";"))
	return out
}

// skOutcome is what key k did to m: the parts of skSnap it changed.
func skOutcome(m *Shell, f *skFx, k string) string {
	before := skSnap(m, f)
	keys(m, k)
	after := skSnap(m, f)
	var diff []string
	for i := range after {
		if after[i] != before[i] {
			diff = append(diff, after[i])
		}
	}
	if m.msgMenu != nil {
		var rows []string
		for _, r := range m.msgMenu.rows {
			rows = append(rows, r.words)
		}
		diff = append(diff, "menu: "+strings.Join(rows, ", "))
	}
	if len(diff) == 0 {
		return "-"
	}
	return strings.Join(diff, "  ")
}

// skCase is one row in one room and state.
type skCase struct {
	reading bool
	row     skRow
	state   skState
	more    func(m *Shell)
	name    string
}

// skCases are every row in a joined room and in one open to read; a few
// rows also while offline, ended, and with an edit, a thread's title or the command
// line open.
func skCases() []skCase {
	var out []skCase
	for _, reading := range []bool{false, true} {
		kind := "joined"
		if reading {
			kind = "reading"
		}
		for _, r := range skRows() {
			for _, st := range skStates {
				if st.name != "live" && !slices.Contains([]string{"their message", "your message", "failed", "failure", "retry notice", "no row"}, r.name) {
					continue
				}
				out = append(out, skCase{reading, r, st, st.set, kind + ", " + r.name + ", " + st.name})
			}
			if !slices.Contains([]string{"your message", "their message", "deleted", "failed", "save under"}, r.name) {
				continue
			}
			for _, o := range []struct {
				name string
				more func(m *Shell)
			}{
				{"editing", func(m *Shell) { m.edit = &editDraft{} }},
				{"title", func(m *Shell) { m.edit = &editDraft{thread: true} }},
				{"command line", func(m *Shell) { m.slash = &slashLine{} }},
			} {
				out = append(out, skCase{reading, r, skStates[0], o.more, kind + ", " + r.name + ", " + o.name})
			}
		}
	}
	return out
}

func TestSelectedRowKeys(t *testing.T) {
	var b strings.Builder
	for _, c := range skCases() {
		m, _ := skShell(t, c.reading, c.row, c.more)
		m.width = 200
		fmt.Fprintf(&b, "## %s\nhint: %s\n", c.name, strings.TrimRight(lastRow(m), " "))
		for _, k := range skKeys {
			m, f := skShell(t, c.reading, c.row, c.more)
			fmt.Fprintf(&b, "%-5s %s\n", k, skOutcome(m, f, k))
		}
	}
	golden.RequireEqual(t, []byte(b.String()))
}
