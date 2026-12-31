package ui

import (
	"slices"
	"strconv"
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

// The server's word on a file, and the cleanup, on screen (slice M4.2a8,
// docs/briefs/M4.2a8.md).

// fileCame is an OutboxChanged where nothing runs and the files of the
// writes keys came.
func fileCame(keys ...uint64) serverMsg {
	var came []client.UploadRef
	for _, k := range keys {
		came = append(came, client.UploadRef{Key: k})
	}
	return serverMsg{0, client.OutboxChanged{Came: came}}
}

// C3 (B2): the red row goes and the bar says the file was sent after all,
// wherever you are.
func TestUploadSentAfterAll(t *testing.T) {
	for _, room := range []string{"general", "ops"} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "shot.png", 0, errFull), writeFailed(6, "general", "b.png", 0, errFull))
		m.goTo(roomRef{0, room})
		m.notice = nil
		feed(m, fileCame(5))
		if got := noteText(m); got != "shot.png was sent after all" || len(m.failed) != 1 || m.failed[0].key != 6 {
			t.Errorf("%s: %q, %d rows", room, got, len(m.failed))
		}
	}
	// A key with no row, discarded or cancelled, says nothing.
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, fileCame(9))
	if noteText(m) != "" {
		t.Errorf("no row: %q", noteText(m))
	}
}

// C3 (B2): the words wait for a question, give way to a failure, replace
// that write's unsaid failure and are the last of several.
func TestUploadSentAfterAllSaid(t *testing.T) {
	up := func(key uint64, name string) client.Upload {
		return client.Upload{Key: key, RoomID: "ops", Name: name}
	}
	t.Run("waits", func(t *testing.T) {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		feed(m, writeFailed(5, "ops", "shot.png", 0, errFull), fileCame(5))
		if m.confirm == nil || strings.Contains(noteText(m), "after all") || len(m.unsaid) != 1 {
			t.Fatalf("asked %q, %d wait", askedText(m), len(m.unsaid))
		}
		past(m)
		keys(m, "n")
		if got := noteText(m); got != "shot.png was sent after all" {
			t.Errorf("%q", got)
		}
	})
	t.Run("a failure goes first", func(t *testing.T) {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", 0, errFull))
		feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 5}},
			Uploaded: []client.UploadEnd{{Upload: up(6, "b.png"), Err: errFull}}}})
		if got := noteText(m); !strings.HasPrefix(got, "b.png was not sent to #ops") || len(m.failed) != 1 {
			t.Errorf("%q", got)
		}
	})
	t.Run("with the other left to its row", func(t *testing.T) {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", 0, errFull))
		feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 5}},
			Uploaded: []client.UploadEnd{{Upload: client.Upload{Key: 6, RoomID: "general", Name: "b.png"}, Err: errFull}}}})
		if got := noteText(m); got != "a.png was sent after all" {
			t.Errorf("%q", got)
		}
	})
	t.Run("the last of two", func(t *testing.T) {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", 0, errFull), writeFailed(6, "general", "b.png", 0, errFull))
		feed(m, fileCame(5, 6))
		if got := noteText(m); got != "b.png was sent after all" || len(m.failed) != 0 {
			t.Errorf("%q, %d rows", got, len(m.failed))
		}
	})
	t.Run("narrow", func(t *testing.T) {
		m, _ := rowShell(Options{}, 40, 30)
		name := strings.Repeat("n", 80) + ".png"
		feed(m, writeFailed(5, "general", name, 0, errFull))
		m.notice = nil
		feed(m, fileCame(5))
		if bar := strings.TrimSpace(statusBar(m)); !strings.HasSuffix(bar, " was sent after all") || !strings.Contains(bar, "  nnnn") {
			t.Errorf("%q", bar)
		}
	})
	t.Run("nothing visible", func(t *testing.T) {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "\u2800", 0, errFull), fileCame(5))
		if got := noteText(m); got != "the file was sent after all" {
			t.Errorf("%q", got)
		}
	})
}

// C5 (B4): with the file there as the end is told, no row, no count and no
// words after a failure; a cancel says it was sent before the cancel.
func TestUploadThereAlready(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 5, RoomID: "ops", Name: "a.png"},
			Err: errFull, Cancelled: cancelled, Came: true}))
		want := ""
		if cancelled {
			want = "a.png was sent before the cancel"
		}
		if noteText(m) != want || len(m.failed) != 0 || len(m.countLine()) != 0 {
			t.Errorf("cancelled %v: %q, %d rows", cancelled, noteText(m), len(m.failed))
		}
	}
}

// C4 (B3): the row that goes keeps the pane's top row, gives a selection to
// the nearest row with d held, closes its menu and takes one from the count.
func TestUploadRowGoesAsItCame(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull), writeFailed(6, "general", "b.png", 0, errFull))
	onRow(t, m) // the newest, b.png
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Fatalf("no menu:\n%s", plainScreen(m))
	}
	feed(m, fileCame(6))
	it := m.selItem()
	if m.msgMenu != nil || it == nil || it.lost == nil || it.lost.key != 5 || linePlain(m.countLine()) != "1 failed" {
		t.Fatalf("menu %v:\n%s", m.msgMenu, plainScreen(m))
	}
	keys(m, "d")
	if len(m.failed) != 1 {
		t.Error("d acted at once")
	}
	past(m)
	keys(m, "d")
	if len(m.failed) != 0 {
		t.Errorf("d after a wait:\n%s", plainScreen(m))
	}

	s, _, recs := longShell(t, 16)
	feed(s, writeFailed(5, "general", "a.png", recs[9].id, errFull))
	keys(s, "up", "g")
	w, n := s.paneSize()
	c := s.viewLayout(w, n)
	s.setTop(c, rowOfPart(c, 3, partHeader))
	s.pv.sel = itemKey{store.LogID(recs[4].id), 0, 0}
	s.pv.bottom = false
	feed(s, nil)
	was := shownRows(s)[0]
	feed(s, fileCame(5))
	if got := shownRows(s)[0]; got != was || len(s.failed) != 0 {
		t.Errorf("top row %q, was %q", got, was)
	}
}

// C6 (B5): where the server drops the file, the red row stays as it was,
// until d.
func TestUploadRowStaysWithoutTheFile(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	id := at(4, 14, 26)
	show := func(r rec) {
		v := viewOf(r)
		v.RoomID = "general"
		feed(m, serverMsg{0, v}, serverMsg{0, client.OutboxChanged{}})
	}
	show(rec{id: id, from: "ada", name: "Ada", extra: map[string]any{"body": map[string]any{
		"text": "the caption", "embeds": []any{map[string]any{"embed_id": "e", "kind": "upload", "title": "a.png"}}}}})
	feed(m, writeFailed(5, "general", "a.png", id, errFull))
	row := func() string {
		rows := failRows(m)
		if len(rows) != 1 {
			t.Fatalf("%d red rows:\n%s", len(rows), plainScreen(m))
		}
		return rows[0].lost.words(m.cur).String()
	}
	was := row()
	show(rec{id: id, log: id + 1, from: "ada", name: "Ada", text: "the caption"})
	if got := row(); got != was || linePlain(m.countLine()) != "1 failed" {
		t.Errorf("row %q, was %q; count %q", got, was, linePlain(m.countLine()))
	}
}

// C15 (B4, B6): d on the red row leaves the deletion to be asked for.
func TestUploadCleanupAfterTheRowsDiscard(t *testing.T) {
	m, id, asked := larsShell(t)
	feed(m, writeFailed(5, "general", "a.png", id, errFull))
	onRow(t, m)
	keys(m, "d")
	if len(m.failed) != 0 {
		t.Fatalf("the row stays:\n%s", plainScreen(m))
	}
	feed(m, due(5, id))
	if !slices.Equal(*asked, []uint64{5}) {
		t.Errorf("asked %v", *asked)
	}
}

// emptied is an entry of the deletion of a message left empty.
func emptied(key uint64, id int64, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: st,
		Save: &client.SaveInfo{Kind: client.SaveDelete, Message: store.LogID(id), From: "general", Cleanup: true}}
}

// larsShell is a shell with a message of yours, and the deletions asked for.
func larsShell(t *testing.T) (m *Shell, id int64, asked *[]uint64) {
	t.Helper()
	m, _ = rowShell(Options{}, 100, 30)
	id = at(4, 14, 26)
	v := viewOf(rec{id: at(4, 14, 21), from: "bob", name: "Bob", text: "hi"}, rec{id: id, from: "ada", name: "Ada", text: "mine"})
	v.RoomID = "general"
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command", "edit"}}}}, serverMsg{0, v})
	asked = new([]uint64)
	m.deleteEmptied = func(_ int, key uint64) (client.OutboxEntry, bool) {
		*asked = append(*asked, key)
		return emptied(100+key, id, client.Queued), true
	}
	return m, id, asked
}

func due(key uint64, id int64) serverMsg {
	return serverMsg{0, client.OutboxChanged{Due: []client.Due{{Key: key, Message: store.LogID(id)}}}}
}

// C11 (B9): a message being edited, in view or left open in another room, is
// not asked about until the edit is closed.
func TestUploadCleanupWaitsForTheEdit(t *testing.T) {
	for _, away := range []bool{false, true} {
		m, id, asked := larsShell(t)
		keys(m, "esc", "e")
		if m.edit == nil {
			t.Fatalf("no edit:\n%s", plainScreen(m))
		}
		if away {
			m.goTo(roomRef{0, "ops"})
			feed(m, nil)
			if m.edit != nil {
				t.Fatal("the edit came along")
			}
		}
		feed(m, due(5, id))
		if len(*asked) != 0 {
			t.Fatalf("away %v: asked while edited", away)
		}
		if away {
			m.goTo(roomRef{0, "general"})
			feed(m, nil)
		}
		past(m)
		keys(m, "esc")
		if !slices.Equal(*asked, []uint64{5}) {
			t.Errorf("away %v: asked %v after Esc:\n%s", away, *asked, plainScreen(m))
		}
	}
	// A thread's title is no edit of the message.
	m, id, asked := larsShell(t)
	m.edit = &editDraft{base: store.Message{ID: store.LogID(id)}, thread: true}
	m.draftAt = m.cur
	m.askEmptied()
	m.servers[0].due = []client.Due{{Key: 5, Message: store.LogID(id)}}
	m.askEmptied()
	if len(*asked) != 1 {
		t.Errorf("a title: asked %v", *asked)
	}
}

// C12, C14 (B10, B11): the row `deleting…` under the message, its d, d and e
// on the message, and nothing said of it.
func TestUploadCleanupRow(t *testing.T) {
	m, id, asked := larsShell(t)
	feed(m, due(5, id))
	if len(*asked) != 1 || !strings.Contains(plainScreen(m), "deleting…") || noteText(m) != "" {
		t.Fatalf("asked %v, bar %q:\n%s", *asked, noteText(m), plainScreen(m))
	}
	// At once, before the next event: d and e find it.
	keys(m, "esc")
	for it := m.selItem(); it != nil && it.row.Msg.ID != store.LogID(id); it = m.selItem() {
		keys(m, "up")
	}
	past(m)
	keys(m, "d")
	if got := noteText(m); got != "still deleting this message" {
		t.Errorf("d: %q", got)
	}
	past(m)
	keys(m, "e")
	if got := noteText(m); got != "still deleting this message" {
		t.Errorf("e: %q", got)
	}
	// Stalled: its row says so, and the status bar nothing.
	now := m.clock()
	stalled := written(emptied(105, id, client.Sending), now.Add(-time.Minute))
	stalled.NoReply, stalled.Stalled = true, true
	m.notice = nil
	feed(m, outboxOf(stalled))
	if !strings.Contains(plainScreen(m), "no reply yet") {
		t.Errorf("row:\n%s", plainScreen(m))
	}
	if bar := statusBar(m); strings.Contains(bar, "no reply") || strings.Contains(bar, "unsent") {
		t.Errorf("bar %q", bar)
	}
}

// C13 (B10): the counts, `no reply`, the quit question and the words of a
// sign-in as another user leave a cleanup out.
func TestUploadCleanupCountedNowhere(t *testing.T) {
	m, id, _ := larsShell(t)
	stalled := emptied(3, id, client.Sending)
	stalled.NoReply, stalled.MayBePosted = true, true
	feed(m, outboxOf(stalled))
	if l := linePlain(m.countLine()); l != "" {
		t.Errorf("count %q", l)
	}
	if cmd := m.quit(); m.confirm != nil || cmd == nil {
		t.Errorf("quit asked %q", askedText(m))
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("no quit")
	}
	feed(m, outboxOf(stalled, post(4, "x", client.Queued)))
	if l := linePlain(m.countLine()); l != "1 unsent" {
		t.Errorf("count %q", l)
	}
	m.quit()
	if got := askedText(m); got != "quit and drop 1 unsent? y/N" {
		t.Errorf("quit %q", got)
	}
	past(m)
	keys(m, "n")
	for _, tc := range []struct {
		entries []client.OutboxEntry
		want    string
	}{
		{[]client.OutboxEntry{stalled}, ""},
		{[]client.OutboxEntry{stalled, post(4, "x", client.Queued)}, "1 queued message of @lars was dropped: signed in as another user"},
	} {
		m, _, _ := larsShell(t)
		m.servers[0].session = ended(t, "wss://chat.example/")
		feed(m, outboxOf(tc.entries...))
		next, err := client.New(client.Config{Address: "wss://chat.example/"})
		if err != nil {
			t.Fatal(err)
		}
		got := m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: next}, SignInOutcome{User: &proto.User{UserID: "eve"}})
		if got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// C18 (B2, S-M11): a hostile name is safe in the bar's words.
func TestUploadSentAfterAllHostile(t *testing.T) {
	screens := func(bad string) []string {
		var out []string
		for _, w := range []int{200, 40} {
			m, _ := rowShell(Options{}, w, 30)
			feed(m, writeFailed(5, "general", bad+"NAME", 0, errFull))
			m.notice = nil
			feed(m, fileCame(5))
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), "was sent after all") {
				t.Errorf("%d:\n%s", w, ansi.Strip(got))
			}
			if w == 200 && !strings.Contains(ansi.Strip(got), "NAME was sent after all") {
				t.Errorf("marker:\n%s", ansi.Strip(got))
			}
			out = append(out, got)
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}
