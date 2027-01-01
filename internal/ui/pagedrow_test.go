package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/store"
)

// bottomUploads gives the room run running and failed failed uploads, of
// messages it does not hold, so that their rows are at its bottom.
func bottomUploads(m *Shell, run int, failed ...string) {
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	var up []client.Upload
	for k := range run {
		up = append(up, pageUpload(uint64(5+k), 0))
	}
	var ends []client.UploadEnd
	for k, why := range failed {
		ends = append(ends, client.UploadEnd{Upload: pageUpload(uint64(20+k), 0),
			Err: &safeget.RefusedError{Code: 413, Reason: why}})
	}
	feed(m, uploadEnds(up, ends...))
	past(m)
	pass(m, time.Second)
}

// textCame brings a message of n lines after those of recs, and gives them all.
func textCame(m *Shell, recs []rec, n int) []rec {
	all := append(slices.Clone(recs), rec{id: recs[len(recs)-1].id + 60_000, from: "carol",
		text: strings.TrimSpace(strings.Repeat("new\n", n))})
	feed(m, serverMsg{0, viewOf(all...)})
	return all
}

// plainRows are the pane's rows in view without the selection's mark.
func plainRows(m *Shell) []string {
	rows := shownRows(m)
	for k := range rows {
		rows[k] = strings.TrimRight(strings.NewReplacer("▶", " ", "▏", " ").Replace(rows[k]), " ")
	}
	return rows
}

// onPagedRow reports that a page, off the bottom, left the view with a row
// selected that stands below every message, and how many rows are above it,
// but for the blank one right above.
func onPagedRow(t *testing.T, m *Shell) (above int, ok bool) {
	t.Helper()
	it := m.selItem()
	if it == nil || it.key.n < postBase || !m.pv.paged.ok || m.pv.bottom {
		return 0, false
	}
	a, _, top, _ := selRows(t, m)
	return a - top - 1, true
}

// stayed fails unless the first above rows of the view are those of before,
// a row with ▶ is in view, and the next update moves nothing.
func stayed(t *testing.T, m *Shell, name string, before []string, above int) {
	t.Helper()
	if got := plainRows(m); !slices.Equal(got[:above], before[:above]) {
		t.Fatalf("%s: the view moves:\n%s\nthen\n%s", name, strings.Join(before, "\n"), plainScreen(m))
	}
	pageSel(t, m, name)
	screen := plainScreen(m)
	m.settle()
	if got := plainScreen(m); got != screen {
		t.Fatalf("%s: the next update moves the view:\n%s\nthen\n%s", name, screen, got)
	}
}

// unsentPosts gives the room n posts of yours that failed, and the uploads up.
func unsentPosts(m *Shell, n int, up ...client.Upload) {
	var es []client.OutboxEntry
	for k := range n {
		es = append(es, client.OutboxEntry{Key: uint64(5 + k), State: client.Failed,
			Failure: &client.Failure{Cause: client.Expired}, Post: client.Post{RoomID: "g", Text: "unsent"}})
	}
	feed(m, serverMsg{0, client.OutboxChanged{Entries: es, Uploads: up}})
}

// A message that comes goes above the upload's row that Space selected, and
// the text above that row stays where it is. Where the message pushes the row
// out of view, a message in view is selected.
func TestPagedViewStaysOnUploadRow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		n, h   int // the pane's rows, and the last message's
		run    int
		failed []string
		came   int  // the lines of the message that comes
		leaves bool // the row leaves the view
	}{
		{"a running one stays in view", 11, 8, 3, nil, 1, false},
		{"a running one leaves", 9, 4, 3, nil, 5, true},
		{"a failed one leaves", 9, 4, 0, []string{"why", "why", "why"}, 5, true},
		{"a message of several panes", 5, 3, 3, nil, 60, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, tc.n, 3, tc.h)
			bottomUploads(m, tc.run, tc.failed...)
			above, ok := 0, false
			keys(m, "g")
			for range 10 {
				keys(m, "space")
				if above, ok = onPagedRow(t, m); ok {
					break
				}
			}
			if !ok || above < 1 {
				t.Fatalf("Space does not leave the view on an upload's row:\n%s", plainScreen(m))
			}
			before, was := plainRows(m), m.pv.sel
			textCame(m, recs, tc.came)
			stayed(t, m, "a message came", before, above)
			switch it := m.selItem(); {
			case tc.leaves && (it == nil || !it.message()):
				t.Errorf("no message is selected:\n%s", plainScreen(m))
			case !tc.leaves && m.pv.sel != was:
				t.Errorf("the upload's row is in view and not selected:\n%s", plainScreen(m))
			}
		})
	}
}

// The same in random rooms, with Space and b and more messages between them.
func TestPagedViewStaysOnUploadRowProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	met := 0
	for range 600 {
		heights := make([]int, 2+r.IntN(4))
		for k := range heights {
			heights[k] = 1 + r.IntN(1+r.IntN(25))
		}
		m, recs, _ := pagePane(t, 4+r.IntN(12), heights...)
		failed := make([]string, r.IntN(3))
		for k := range failed {
			failed[k] = strings.Repeat("why ", 1+r.IntN(60))
		}
		bottomUploads(m, r.IntN(4), failed...)
		keys(m, "g")
		for range 40 {
			key := "space"
			if r.IntN(4) == 0 {
				key = "b"
			}
			keys(m, key)
			above, ok := onPagedRow(t, m)
			if !ok || above < 1 {
				continue
			}
			met++
			before := plainRows(m)
			recs = textCame(m, recs, 1+r.IntN(1+r.IntN(40)))
			stayed(t, m, key, before, above)
		}
	}
	if met < 500 {
		t.Fatalf("only %d pages ended on an upload's row", met)
	}
}

// An unsent post's row stands at the room's bottom as an upload's does, and
// the view stays in the same way.
func TestPagedViewStaysOnUnsentPost(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 4)
	unsentPosts(m, 3)
	keys(m, "g", "space")
	above, ok := onPagedRow(t, m)
	if !ok || above < 2 {
		t.Fatalf("Space does not leave the view on an unsent post:\n%s", plainScreen(m))
	}
	before := plainRows(m)
	textCame(m, recs, 5)
	stayed(t, m, "a message came", before, above)
	if it := m.selItem(); it == nil || !it.message() {
		t.Errorf("no message is selected:\n%s", plainScreen(m))
	}
}

// spaceOnto pages down from the top until Space leaves the view on a row at the
// room's bottom with more than text rows above it, and gives how many.
func spaceOnto(t *testing.T, m *Shell, text int) int {
	t.Helper()
	keys(m, "g")
	for range 40 {
		keys(m, "space")
		if above, ok := onPagedRow(t, m); ok && above >= text {
			return above
		}
	}
	t.Fatalf("Space does not leave the view on a row at the bottom:\n%s", plainScreen(m))
	return 0
}

// Once the selected row has left the view, the page's view holds for the
// message selected in its place: the next message moves nothing either.
func TestPagedViewStaysAfterTheRowLeft(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 4)
	bottomUploads(m, 3)
	above := spaceOnto(t, m, 1)
	before := plainRows(m)
	recs = textCame(m, recs, 5)
	stayed(t, m, "a message came", before, above)
	it := m.selItem()
	if it == nil || !it.message() {
		t.Fatalf("no message is selected:\n%s", plainScreen(m))
	}
	was, sel := plainRows(m), it.key
	textCame(m, recs, 2)
	if got := plainRows(m); !slices.Equal(got[:len(got)-1], was[:len(was)-1]) || m.pv.sel != sel {
		t.Errorf("a second message moves the view:\n%s\nthen\n%s", strings.Join(was, "\n"), plainScreen(m))
	}
}

// A command not sent stands at the room's bottom too.
func TestPagedViewStaysOnUnsentCommand(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 4)
	var es []client.OutboxEntry
	for k := range 3 {
		es = append(es, client.OutboxEntry{Key: uint64(5 + k), Method: proto.MethodCommand, State: client.Failed,
			Failure: &client.Failure{Cause: client.Expired}, Command: client.Command{RoomID: "g", Text: "/kick bob"}})
	}
	feed(m, serverMsg{0, client.OutboxChanged{Entries: es}})
	above := spaceOnto(t, m, 1)
	before := plainRows(m)
	textCame(m, recs, 5)
	stayed(t, m, "a message came", before, above)
}

// ownCame gives the room run running uploads, the first of the message that
// then comes, of n lines, with the view left by a page on that first row.
// It gives how many cancels were asked for, by upload.
func ownCame(t *testing.T, rows, run, n, text int, heights ...int) (m *Shell, before []string, above int, cancelled *[]uint64) {
	t.Helper()
	m, recs, _ := pagePane(t, rows, heights...)
	id := recs[len(recs)-1].id + 60_000
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	cancelled = new([]uint64)
	m.uploadCancel = func(_ int, key uint64, _ int) bool { *cancelled = append(*cancelled, key); return true }
	up := []client.Upload{pageUpload(5, id)}
	for k := 1; k < run; k++ {
		up = append(up, pageUpload(uint64(5+k), 0))
	}
	feed(m, writes(up...))
	pass(m, time.Second)
	above = spaceOnto(t, m, text)
	if it := m.selItem(); it.write == nil || it.write.Key != 5 {
		t.Fatalf("the upload's own row is not selected:\n%s", plainScreen(m))
	}
	before = plainRows(m)
	textCame(m, recs, n)
	return m, before, above, cancelled
}

// The upload's own message takes the upload's row under it: the text stays.
// The row that takes the selected one's place is selected where it is in
// view, and a d just after cancels nothing; else a row that a page selects.
func TestPagedViewStaysOnOwnMessage(t *testing.T) {
	t.Run("another upload's row takes its place", func(t *testing.T) {
		m, before, above, cancelled := ownCame(t, 7, 6, 1, 1, 3, 4)
		stayed(t, m, "its message came", before, above)
		if it := m.selItem(); it.write == nil || it.write.Key != 6 {
			t.Fatalf("the next upload's row is not selected:\n%s", plainScreen(m))
		}
		keys(m, "d")
		if len(*cancelled) != 0 {
			t.Errorf("a d at once cancels %v", *cancelled)
		}
		step(m, 2*discardWait)
		keys(m, "d")
		if !slices.Equal(*cancelled, []uint64{6}) {
			t.Errorf("a d later cancels %v", *cancelled)
		}
	})
	t.Run("none takes its place", func(t *testing.T) {
		m, before, above, _ := ownCame(t, 7, 3, 1, 1, 3, 5)
		stayed(t, m, "its message came", before, above)
		if it := m.selItem(); it == nil || !it.message() {
			t.Errorf("no message is selected:\n%s", plainScreen(m))
		}
	})
}

// Where the upload's row is the top one, and moves, there is no row to keep:
// a row with ▶ is in view all the same, and nothing moves after.
func TestPagedViewOnOwnMessageAtTheTop(t *testing.T) {
	met := 0
	for rows := 4; rows <= 12; rows++ {
		for h := 1; h <= 8; h++ {
			m, recs, _ := pagePane(t, rows, 3, h)
			id := recs[len(recs)-1].id + 60_000
			m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
			up := []client.Upload{pageUpload(5, id)}
			for k := 1; k < 9; k++ {
				up = append(up, pageUpload(uint64(5+k), 0))
			}
			feed(m, writes(up...))
			pass(m, time.Second)
			keys(m, "g")
			for range 40 {
				keys(m, "space")
				if it := m.selItem(); it.write == nil || it.write.Key != 5 || !m.pv.paged.ok || m.pv.bottom {
					continue
				}
				if a, _, top, _ := selRows(t, m); a == top {
					met++
					textCame(m, recs, 2)
					stayed(t, m, "its message came", nil, 0)
				}
				break
			}
		}
	}
	if met == 0 {
		t.Fatal("no page leaves the upload's row at the top")
	}
}

// A row selected with j, not by a page, keeps its screen row as before.
func TestSelectedUploadRowKeepsItsPlace(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 4)
	bottomUploads(m, 8)
	keys(m, "g")
	for range 10 {
		keys(m, "j")
		if it := m.selItem(); it.write != nil {
			break
		}
	}
	a, _, top, _ := selRows(t, m)
	sel := m.pv.sel
	if sel.n < postBase || m.pv.paged.ok || m.pv.bottom {
		t.Fatalf("j does not select an upload's row off the bottom:\n%s", plainScreen(m))
	}
	textCame(m, recs, 2)
	if a2, _, top2, _ := selRows(t, m); a2-top2 != a-top || m.pv.sel != sel {
		t.Errorf("the row moves from %d to %d:\n%s", a-top, a2-top2, plainScreen(m))
	}
}

// In a large room a message that comes to such a view lays out windows, not
// the room.
func TestPagedViewOnUploadRowBigRoomBounded(t *testing.T) {
	const total = 3000
	recs := bigRoom(total)
	m := paneShell(Options{}, 72, 24, recs...)
	_, n := m.paneSize()
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	var up []client.Upload
	for k := range 40 { // more rows than two pages: a page ends among them
		u := pageUpload(uint64(5+k), 0)
		u.RoomID = "g"
		up = append(up, u)
	}
	keys(m, "esc")
	feed(m, writes(up...))
	pass(m, time.Second)
	keys(m, "G", "b", "b", "b", "b")
	ok := false
	for range 6 {
		keys(m, "space")
		if _, ok = onPagedRow(t, m); ok {
			break
		}
	}
	if !ok {
		t.Fatalf("Space does not leave the view on an upload's row:\n%s", plainScreen(m))
	}
	m.View()
	p := m.panes[m.cur]
	before := plainRows(m)
	rendered := len(p.bodies)
	textCame(m, recs, 2)
	m.View()
	if d := len(p.bodies) - rendered; d > 6*n {
		t.Errorf("rendered %d bodies, bound %d", d, 6*n)
	}
	stayed(t, m, "a message came", before, 1)
}

// The menu of an upload's or an unsent row stays open when a message comes:
// its row keeps its screen row there, and stays selected.
func TestPagedRowKeepsItsMenu(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows func(*Shell)
	}{
		{"an upload's", func(m *Shell) { bottomUploads(m, 3) }},
		{"an unsent post's", func(m *Shell) {
			unsentPosts(m, 3)
			for k := range m.panes[m.cur].outs {
				m.panes[m.cur].outs[k].retry = false // Enter opens its menu
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, 9, 3, 4)
			tc.rows(m)
			spaceOnto(t, m, 1)
			keys(m, "enter")
			if m.msgMenu == nil {
				t.Fatalf("Enter opens no menu:\n%s", plainScreen(m))
			}
			a, _, top, _ := selRows(t, m)
			was := m.pv.sel
			textCame(m, recs, 5)
			if a2, _, top2, _ := selRows(t, m); m.msgMenu == nil || m.pv.sel != was || a2-top2 != a-top {
				t.Errorf("menu open %v, selected %v, want %v, on row %d, want %d:\n%s",
					m.msgMenu != nil, m.pv.sel, was, a2-top2, a-top, plainScreen(m))
			}
		})
	}
}

// Where the item at the top of the pane goes with the new view, there is no
// row to keep: the selected row keeps its place, and the view does not jump.
func TestPagedViewWhereTheTopItemGoes(t *testing.T) {
	// onUpload pages down to the first of the uploads, below rows of one item.
	onUpload := func(t *testing.T, m *Shell) {
		t.Helper()
		spaceOnto(t, m, 2)
		if it := m.selItem(); it.write == nil || it.write.Key != 5 {
			t.Fatalf("the first upload's row is not selected:\n%s", plainScreen(m))
		}
	}
	t.Run("a sent post's row, for its message", func(t *testing.T) {
		m, recs, _ := pagePane(t, 11, 3, 2)
		id := recs[len(recs)-1].id + 60_000
		text := strings.TrimSpace(strings.Repeat("mine\n", 10))
		p := m.panes[m.cur]
		m.seq++
		p.sent = append(p.sent, sentNote{key: itemKey{store.LogID(id), m.seq, 0}, id: store.LogID(id),
			at: m.clock(), room: "g", text: text})
		p.dirty = true
		bottomUploads(m, 8)
		onUpload(t, m)
		before, was := plainRows(m), m.pv.sel
		feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), rec{id: id, from: "ada", text: text})...)})
		stayed(t, m, "its message came", before, len(before)-1)
		if m.pv.sel != was {
			t.Errorf("another row is selected:\n%s", plainScreen(m))
		}
	})
	t.Run("a message that left the room", func(t *testing.T) {
		m, recs, _ := pagePane(t, 11, 3, 8)
		bottomUploads(m, 8)
		onUpload(t, m)
		a, _, top, _ := selRows(t, m)
		was := m.pv.sel
		feed(m, serverMsg{0, viewOf(recs[:1]...)})
		if a2, _, top2, _ := selRows(t, m); m.pv.sel != was || m.pv.bottom || a2-top2 != min(a-top, a2) {
			t.Errorf("the row moves from %d to %d, selected %v:\n%s", a-top, a2-top2, m.pv.sel, plainScreen(m))
		}
	})
}

// An Enter just after the selection came by itself to an unsent post's row
// sends nothing again; one later does.
func TestPagedRowHoldsEnter(t *testing.T) {
	m, recs, _ := pagePane(t, 13, 3, 8)
	id := recs[len(recs)-1].id + 60_000
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	var retries []uint64
	m.retrySend = func(_ int, key uint64, _ client.RetryFor) bool { retries = append(retries, key); return true }
	unsentPosts(m, 3, pageUpload(4, id))
	pass(m, time.Second)
	above := spaceOnto(t, m, 1)
	if it := m.selItem(); it.write == nil {
		t.Fatalf("the upload's row is not selected:\n%s", plainScreen(m))
	}
	before := plainRows(m)
	textCame(m, recs, 1)
	stayed(t, m, "its message came", before, above)
	if it := m.selItem(); it.out == nil || it.out.e.Key != 5 {
		t.Fatalf("the unsent post's row is not selected:\n%s", plainScreen(m))
	}
	keys(m, "enter")
	if len(retries) != 0 {
		t.Errorf("an Enter at once sends %v again", retries)
	}
	step(m, 2*discardWait)
	keys(m, "enter")
	if !slices.Equal(retries, []uint64{5}) {
		t.Errorf("an Enter later sends %v again", retries)
	}
}

// sentPost gives the room the sent row of post id of text, whose message it
// lacks.
func sentPost(m *Shell, id int64, text string) {
	p := m.panes[m.cur]
	m.seq++
	p.sent = append(p.sent, sentNote{key: itemKey{store.LogID(id), m.seq, 0}, id: store.LogID(id),
		at: m.clock(), room: "g", text: text})
	p.dirty = true
}

// A sent post's row at the top of the pane gives its place to its message: the
// same line of text stays on top, also where the selected row is the post's own
// upload, which goes under that message, and where the message has no header,
// or reactions below its text.
func TestPagedViewStaysOnSentPost(t *testing.T) {
	for _, tc := range []struct {
		name    string
		n, h    int  // the pane's rows, and the post's lines
		last    int  // the lines of the message before it
		own     bool // the selected row is the post's own upload
		grouped bool // the message before is yours: no header
		reacts  bool
	}{
		{"its own upload selected", 11, 24, 2, true, false, false},
		{"in a low pane", 7, 10, 5, true, false, false},
		{"another's upload selected", 11, 24, 2, false, false, false},
		{"without a header", 11, 24, 2, true, true, false},
		{"without a header, another's upload", 11, 24, 2, false, true, false},
		{"with reactions", 11, 24, 2, true, false, true},
		{"with reactions, another's upload", 11, 24, 2, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, tc.n, 3, tc.last)
			id := recs[1].id + 60_000
			if tc.grouped {
				recs[1].from, recs[1].log = "ada", recs[1].id+1
				feed(m, serverMsg{0, viewOf(recs...)})
			}
			var ls []string
			for k := range tc.h {
				ls = append(ls, fmt.Sprintf("mine%d", k+1))
			}
			mine := rec{id: id, from: "ada", text: strings.Join(ls, "\n")}
			sentPost(m, id, mine.text)
			m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
			var up []client.Upload
			for k := range 8 {
				up = append(up, pageUpload(uint64(5+k), 0))
			}
			if tc.own {
				up[0] = pageUpload(5, id)
			}
			feed(m, writes(up...))
			pass(m, time.Second)
			above := spaceOnto(t, m, 2)
			if it := m.selItem(); it.write == nil || it.write.Key != 5 {
				t.Fatalf("the first upload's row is not selected:\n%s", plainScreen(m))
			}
			before := plainRows(m)
			if !strings.Contains(before[0], "mine") {
				t.Fatalf("the post is not on top:\n%s", plainScreen(m))
			}
			if tc.reacts {
				mine.reactions = map[string][]string{"bob": {"👍"}}
			}
			feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), mine)...)})
			stayed(t, m, "its message came", before, above)
			if head := m.panes[m.cur].grouped.head[messageAt(m.items(), store.LogID(id))]; head == tc.grouped {
				t.Errorf("the message has a header: %v", head)
			}
		})
	}
}

// The message of a sent post of over 30 lines folds, and the line on top may
// be hidden: its last row is on top then, and nothing moves after.
func TestPagedViewOnSentPostThatFolds(t *testing.T) {
	m, recs, _ := pagePane(t, 11, 3, 2)
	id := recs[1].id + 60_000
	text := strings.TrimSpace(strings.Repeat("mine\n", 40))
	sentPost(m, id, text)
	bottomUploads(m, 20)
	spaceOnto(t, m, 2)
	feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), rec{id: id, from: "ada", text: text})...)})
	if got := plainRows(m); !strings.Contains(got[0], "30 more lines") {
		t.Errorf("the fold's row is not on top:\n%s", plainScreen(m))
	}
	stayed(t, m, "its message came", nil, 0)
}

// Where that message comes with rows below the fold's, a reaction's or a link
// quote's, the fold's row is on top all the same.
func TestPagedViewOnSentPostThatFoldsAboveOtherRows(t *testing.T) {
	link := linkTo("o", at(0, 7, 2))
	for _, tc := range []struct {
		name, first string // the post's first line
		reactions   map[string][]string
		below       string // the row below the fold's
	}{
		{"a reaction", "mine", map[string][]string{"bob": {"👍"}}, "👍"},
		{"a link quote", link, nil, "↗ #ops"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, _ := pagePane(t, 11, 3, 2)
			// An edit with the link, so that the quote is held before the post's message comes.
			recs[0].text, recs[0].log = recs[0].text+"\n"+link, recs[0].id+1
			feed(m, serverMsg{0, viewOf(recs...)})
			tell(m, 0, qm("o", at(0, 7, 2), "dave", "Dave", "pager"))
			id := recs[1].id + 60_000
			mine := rec{id: id, from: "ada", text: tc.first + strings.Repeat("\nmine", 39), reactions: tc.reactions}
			sentPost(m, id, mine.text)
			bottomUploads(m, 20)
			spaceOnto(t, m, 2)
			if got := plainRows(m); !strings.Contains(got[0], "mine") {
				t.Fatalf("the post is not on top:\n%s", plainScreen(m))
			}
			feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), mine)...)})
			if got := plainRows(m); !strings.Contains(got[0], " more lines") || !strings.Contains(got[1], tc.below) {
				t.Errorf("the fold's row is not on top:\n%s", plainScreen(m))
			}
			stayed(t, m, "its message came", nil, 0)
		})
	}
}

// Where the message that comes pushes the selected row out of view and no row
// in view can have a mark, as inside a command's tall echo with only a blank
// row and the newer row below it, the echo is selected, and nothing moves
// after.
func TestPagedViewInsideATallEcho(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 2)
	p := m.panes[m.cur]
	text := "/me"
	for k := range 13 {
		text += fmt.Sprintf("\nme%d", k+1)
	}
	m.seq++
	p.echoes = append(p.echoes, echoNote{key: itemKey{store.LogID(recs[1].id), m.seq, 0}, at: m.clock(), text: text})
	p.dirty = true
	bottomUploads(m, 8)
	above := spaceOnto(t, m, 1)
	before := plainRows(m)
	textCame(m, recs, 5)
	if strings.Contains(plainScreen(m), "▶") {
		t.Fatalf("a row in view has a mark:\n%s", plainScreen(m))
	}
	if it := m.selItem(); it == nil || it.echo == nil {
		t.Errorf("the echo is not selected:\n%s", plainScreen(m))
	}
	screen := plainScreen(m)
	m.settle()
	if got := plainRows(m); !slices.Equal(got[:above], before[:above]) || plainScreen(m) != screen {
		t.Errorf("the view moves:\n%s\nthen\n%s", strings.Join(before, "\n"), plainScreen(m))
	}
}

// Where the top item is a failed upload's row that goes under its message and
// another such row is selected, that one keeps its place, and the lines of the
// first stay above it.
func TestPagedViewWhereAnotherUploadGoes(t *testing.T) {
	m, recs, _ := pagePane(t, 9, 3, 4)
	id := recs[1].id + 60_000
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	var ends []client.UploadEnd
	for k := range 8 {
		u := pageUpload(uint64(20+k), 0)
		if k == 0 {
			u = pageUpload(20, id)
		}
		ends = append(ends, client.UploadEnd{Upload: u,
			Err: &safeget.RefusedError{Code: 413, Reason: strings.Repeat("why ", 60)}})
	}
	feed(m, uploadEnds(nil, ends...))
	past(m)
	pass(m, time.Second)
	spaceOnto(t, m, 1)
	keys(m, "space")
	a, _, top, _ := selRows(t, m)
	if it := m.selItem(); it.lost == nil || it.lost.key != 21 || a-top < 2 || m.pv.bottom {
		t.Fatalf("the second failed row is not selected below the first:\n%s", plainScreen(m))
	}
	before, was := plainRows(m), m.pv.sel
	textCame(m, recs, 2)
	stayed(t, m, "the first one's message came", before, len(before))
	if m.pv.sel != was {
		t.Errorf("another row is selected:\n%s", plainScreen(m))
	}
}

// Where Space stops inside a failed upload's row taller than the pane, no row
// in view has a mark: a message that comes moves nothing, and the row stays
// selected.
func TestPagedViewInsideATallRow(t *testing.T) {
	m, recs, _ := pagePane(t, 4, 3, 4)
	feed(m, tea.WindowSizeMsg{Width: 40, Height: m.height})
	var why []string
	for k := range 200 {
		why = append(why, fmt.Sprintf("why%d", k))
	}
	bottomUploads(m, 0, strings.Join(why, " "), "why")
	keys(m, "g")
	for range 10 {
		keys(m, "space")
		if !strings.Contains(plainScreen(m), "▶") {
			break
		}
	}
	if it := m.selItem(); it.lost == nil || m.pv.bottom || strings.Contains(plainScreen(m), "▶") {
		t.Fatalf("Space does not stop inside the failed row:\n%s", plainScreen(m))
	}
	before, was := plainRows(m), m.pv.sel
	for range 2 {
		textCame(m, recs, 2)
		if got := plainRows(m); !slices.Equal(got, before) || m.pv.sel != was {
			t.Errorf("selected %v, want %v:\n%s\nthen\n%s", m.pv.sel, was, strings.Join(before, "\n"), plainScreen(m))
		}
	}
}

// Under the help, which hides a refusal's box, a message that comes leaves the
// view as it was once the help closes. An upload's row that comes, fails or
// goes there does to the view what it does without the help, near the room's
// end too.
func TestPagedViewStaysUnderHelp(t *testing.T) {
	ups := func(n int) (up []client.Upload) {
		for k := range n {
			up = append(up, pageUpload(uint64(5+k), 0))
		}
		return up
	}
	for _, tc := range []struct {
		name string
		came func(m *Shell, recs []rec, run int)
	}{
		{"a message", func(m *Shell, recs []rec, _ int) { textCame(m, recs, 1) }},
		{"an upload's row comes", func(m *Shell, _ []rec, run int) {
			feed(m, writes(ups(run+1)...))
			pass(m, 2*time.Second)
		}},
		{"an upload's row goes", func(m *Shell, _ []rec, run int) { feed(m, writes(ups(run-1)...)) }},
		{"an upload fails", func(m *Shell, _ []rec, run int) {
			feed(m, uploadEnds(ups(run-1), client.UploadEnd{Upload: pageUpload(uint64(4+run), 0),
				Err: &safeget.RefusedError{Code: 413, Reason: "why"}}))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			met := 0
			for k := range 19 * 5 {
				h, run := 1+k/5, 2+k%5
				var after []string
				for _, help := range []bool{false, true} {
					m, recs, _ := boxedPane(t, 8, 3, h)
					bottomUploads(m, run)
					above, ok := 0, false
					keys(m, "g")
					for range 10 {
						keys(m, "space")
						if above, ok = onPagedRow(t, m); ok {
							break
						}
					}
					if !ok || above < 1 {
						break
					}
					before := plainRows(m)
					if help {
						keys(m, "?")
						if m.boxDrawn() {
							t.Fatalf("no help:\n%s", plainScreen(m))
						}
					}
					tc.came(m, recs, run)
					if help {
						keys(m, "esc")
					}
					if !m.boxDrawn() {
						t.Fatalf("no box:\n%s", plainScreen(m))
					}
					if tc.name == "a message" {
						stayed(t, m, fmt.Sprintf("help %v, %d lines, %d uploads", help, h, run), before, above)
					}
					if !help {
						after = plainRows(m)
					} else if got := plainRows(m); !slices.Equal(got, after) {
						t.Errorf("%d lines, %d uploads: without the help\n%s\nwith it\n%s", h, run, strings.Join(after, "\n"), plainScreen(m))
					} else {
						met++
					}
				}
			}
			if met == 0 {
				t.Error("Space never leaves the view on an upload's row")
			}
		})
	}
}
