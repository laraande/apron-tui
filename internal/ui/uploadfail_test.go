package ui

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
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
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The failed upload's row (slice M4.2a7, docs/briefs/M4.2a7.md).

var errFull = &safeget.RefusedError{Code: 413, Reason: "This upload is limited to 1048576 bytes"}

// writeFailed is an OutboxChanged where nothing runs and the write of key to
// room, of the file name in message id (0: none), ended in err.
func writeFailed(key uint64, room, name string, id int64, err error) serverMsg {
	u := client.Upload{Key: key, RoomID: room, Name: name, Size: 820}
	if id != 0 {
		u.MessageID = strconv.FormatInt(id, 10)
	}
	return uploadEnds(nil, client.UploadEnd{Upload: u, Err: err})
}

// failRows are the items of the pane's red rows.
func failRows(m *Shell) []item {
	var out []item
	for _, it := range m.items() {
		if it.lost != nil {
			out = append(out, it)
		}
	}
	return out
}

// onRow puts the selection on the newest row of #general, the red one.
func onRow(t *testing.T, m *Shell) {
	t.Helper()
	keys(m, "esc")
	if it := m.selItem(); it == nil || it.lost == nil {
		t.Fatalf("not on the red row:\n%s", plainScreen(m))
	}
	step(m, 2*discardWait)
}

// past is past every wait of the status bar and of d.
func past(m *Shell) { step(m, 2*discardWait) }

// C1 (B1): the words of each way a write fails.
func TestFailedUploadWords(t *testing.T) {
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("long ", 100)}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errFull, "a.png was not sent: the server says 413: This upload is limited to 1048576 bytes"},
		{&safeget.RefusedError{Code: 500}, "a.png was not sent: the server says 500"},
		{context.Canceled, "a.png was not sent: the session ended"},
		{safeget.ErrNoAnswer, "a.png may not have been sent: no answer from the server"},
		{errors.New("unexpected EOF"), "a.png was not sent: unexpected EOF"},
	} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", 0, tc.err))
		if got := failRows(m); len(got) != 1 || got[0].lost.words(m.cur).String() != tc.want {
			t.Errorf("%v: %d rows:\n%s", tc.err, len(got), plainScreen(m))
		}
	}
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, long))
	got := failRows(m)[0].lost.words(m.cur)
	if got.Width() > len("a.png was not sent: ")+maxReasonCells {
		t.Errorf("%d cells", got.Width())
	}
}

// C2 (B1): red, wrapped between words, two cells in, never wider than the
// pane; in ASCII no other glyph.
func TestFailedUploadDrawn(t *testing.T) {
	name := "Screenshot 2026-12-29 at 10.12.33 PM and more of it, long enough to be cut at its end.png"
	for _, o := range []Options{{}, {ASCII: true}} {
		for _, w := range []int{100, 40} {
			m, _ := rowShell(o, w, 30)
			feed(m, writeFailed(5, "general", name, adaMsg, errFull))
			pw, _ := m.paneSize()
			p := m.layoutPane()
			lines := m.failLines(p, failRows(m)[0].lost, pw)
			var words []string
			for _, l := range lines {
				s := linePlain(l)
				if !strings.HasPrefix(s, "  ") || strings.HasPrefix(s, "   ") || l.width() > pw {
					t.Errorf("%d: %q", w, s)
				}
				if l[len(l)-1].st != stFailed {
					t.Errorf("%d: not red", w)
				}
				words = append(words, strings.Fields(s)...)
				if o.ASCII && strings.ContainsFunc(s, func(r rune) bool { return r > 127 }) {
					t.Errorf("ASCII: %q", s)
				}
			}
			if got, want := strings.Join(words, " "), failRows(m)[0].lost.words(m.cur).String(); got != want {
				t.Errorf("%d: broken in a word: %q, want %q", w, got, want)
			}
			checkGrid(t, m, w, 30)
			if !o.ASCII {
				t.Run(strconv.Itoa(w), func(t *testing.T) { golden.RequireEqual(t, []byte(screen(m))) })
			}
		}
	}
}

// C2, C3 (B2): in ASCII a name that fits is whole, a longer one ends in ...,
// and a message without a room names none (found by the code review: every
// name got the ...).
func TestFailedUploadASCII(t *testing.T) {
	m, _ := rowShell(Options{ASCII: true}, 100, 30)
	feed(m, writeFailed(5, "general", "shot.png", 0, errFull), writeFailed(6, "", "shot.png", 0, errFull),
		writeFailed(7, "general", strings.Repeat("n", 64), 0, errFull), writeFailed(8, "general", strings.Repeat("n", 65), 0, errFull))
	const why = ": the server says 413: This upload is limited to 1048576 bytes"
	for k, want := range []struct{ here, elsewhere string }{
		{"shot.png was not sent" + why, "shot.png was not sent to #general" + why},
		{"shot.png was not sent" + why, "shot.png was not sent" + why},
		{strings.Repeat("n", 64) + " was not sent" + why, strings.Repeat("n", 64) + " was not sent to #general" + why},
		{strings.Repeat("n", 61) + "... was not sent" + why, strings.Repeat("n", 61) + "... was not sent to #general" + why},
	} {
		if f := m.failed[k]; f.here.String() != want.here || f.elsewhere.String() != want.elsewhere {
			t.Errorf("%d: %q and %q", k, f.here, f.elsewhere)
		}
	}
}

// C2 (B1): over random names, rooms and reasons, with wide characters and
// words longer than the row, no line is wider than the width, from 4 cells
// on, and no character is lost.
func TestFailLinesProperty(t *testing.T) {
	parts := []string{"a", "b", " ", "-", "世", "界", "👀", "é", ".", "alongwordthatdoesnotfitinanarrowpane"}
	r := rand.New(rand.NewPCG(4, 27))
	gen := func(n int) string {
		var b strings.Builder
		for range r.IntN(n) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		return b.String()
	}
	squeeze := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	for range 3000 {
		m := &Shell{opts: Options{ASCII: r.IntN(2) == 0}, now: time.Now}
		f := uploadFailure{name: sanitize.Line(gen(30) + "x"), room: sanitize.Line("#" + gen(20)), reason: sanitize.Line(gen(60)).String(), noAnswer: r.IntN(4) == 0}
		row := m.newFailedRow(0, client.UploadEnd{Upload: client.Upload{Key: 1, RoomID: "general"}}, f)
		p := &paneData{ref: roomRef{0, []string{"general", "ops"}[r.IntN(2)]}}
		w := 4 + r.IntN(100)
		var got strings.Builder
		for _, l := range m.failLines(p, row, w) {
			if l.width() > w {
				t.Fatalf("%q at %d: %d cells", linePlain(l), w, l.width())
			}
			got.WriteString(linePlain(l))
		}
		if want := row.words(p.ref).String(); squeeze(got.String()) != squeeze(want) {
			t.Fatalf("at %d: %q, want %q", w, got.String(), want)
		}
	}
}

// B1: the red row and the status bar give a file one name, one that shows
// nothing or holds runs of spaces too (found by the spec review).
func TestFailedUploadOneName(t *testing.T) {
	for raw, want := range map[string]string{"\u2800": "the file", "a  b.png": "a b.png", "": "the file"} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", raw, 0, context.Canceled)) // said in both
		if row := m.failed[0].here.String(); row != want+" was not sent: the session ended" || noteText(m) != row {
			t.Errorf("%q: row %q, bar %q", raw, row, noteText(m))
		}
	}
}

// C3 (B2): the room is named where the pane is not its own, as at the yes;
// names are cut at 64 cells; a name with nothing visible is `the file`.
func TestFailedUploadNames(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	long := strings.Repeat("n", 200)
	feed(m, writeFailed(5, "general", long, 0, errFull))
	row := failRows(m)[0].lost
	here, away := row.words(roomRef{0, "general"}).String(), row.words(roomRef{0, "ops"}).String()
	if want := strings.Repeat("n", 63) + "… was not sent: "; !strings.HasPrefix(here, want) {
		t.Errorf("name: %q", here)
	}
	if !strings.Contains(away, "… was not sent to #general: the server") {
		t.Errorf("elsewhere: %q", away)
	}
	m, _ = rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "", "a.png", 0, errFull), writeFailed(6, "general", "\u200b\x1b[1m\u2800", 0, errFull))
	if got := m.failed[0].words(roomRef{0, "ops"}).String(); !strings.HasPrefix(got, "a.png was not sent: ") {
		t.Errorf("without a room: %q", got)
	}
	if got := m.failed[1].words(roomRef{0, "general"}).String(); !strings.HasPrefix(got, "the file was not sent: ") {
		t.Errorf("nothing visible: %q", got)
	}
	// A room renamed since the yes, and then gone, is named as it was; one
	// with a long name is cut.
	u, _, _ := uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, u, "/upload a.png")
	answerY(u)
	feed(u, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "lobby", Tracked: true}, {ID: "ops", Title: "ops", Tracked: true}}}})
	if got := u.roomName(0, "general").String(); !strings.Contains(got, "lobby") {
		t.Fatalf("not renamed: %q", got)
	}
	feed(u, roomsLeave(0, "general"))
	feed(u, writeFailed(1, "general", "a.png", 0, errFull))
	if got := failRows(u); len(got) != 1 || !strings.Contains(got[0].lost.words(u.cur).String(), "a.png was not sent to #general: ") {
		t.Errorf("gone:\n%s", plainScreen(u))
	}
	m, _ = rowShell(Options{}, 100, 30)
	m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 7}: {room: sanitize.Line("#" + long)}}
	feed(m, writeFailed(7, "general", "a.png", 0, errFull))
	if got := failRows(m)[0].lost.words(roomRef{0, "ops"}).String(); !strings.Contains(got, " to #"+strings.Repeat("n", 62)+"…: ") {
		t.Errorf("long room: %q", got)
	}
}

// C4 (B3): selected, the mark is on the row's first line, under a message and
// at the bottom, without colors too.
func TestFailedUploadSelected(t *testing.T) {
	for _, o := range []Options{{}, {NoColor: true}} {
		for _, id := range []int64{0, bobMsg} {
			m, _ := rowShell(o, 44, 30)
			feed(m, writeFailed(5, "general", "a.png", id, errFull))
			onRow(t, m)
			rows := strings.Split(plainScreen(m), "\n")
			k := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, "▶ a.png was") })
			if k < 0 || strings.Contains(rows[k+1], "▶") {
				t.Errorf("id %d:\n%s", id, strings.Join(rows, "\n"))
			}
			if !o.NoColor {
				t.Run(fmt.Sprint(id), func(t *testing.T) { golden.RequireEqual(t, []byte(screen(m))) })
			}
		}
	}
}

// C5 (B4): under its message after the card and reactions, under a deleted
// one, else at the bottom in the order sent; it moves with its message.
func TestFailedUploadPlace(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 40)
	card := rec{id: at(4, 14, 26), from: "ada", name: "Ada", reactions: map[string][]string{"bob": {"👍"}},
		extra: map[string]any{"body": map[string]any{"text": "a file", "embeds": []any{map[string]any{"embed_id": "e0", "kind": "upload", "title": "shot.png"}}}}}
	gone := rec{id: at(4, 14, 27), from: "ada", name: "Ada", extra: map[string]any{"deleted": true}}
	view := func(recs ...rec) {
		v := viewOf(recs...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
	}
	view(card, gone)
	feed(m, writeFailed(5, "general", "card.png", card.id, errFull), writeFailed(6, "general", "gone.png", gone.id, errFull),
		writeFailed(9, "general", "later.png", at(4, 15, 0), errFull), writeFailed(7, "general", "none.png", 0, errFull))
	order := func(when string, parts ...string) {
		t.Helper()
		rows, last := strings.Join(shownRows(m), "\n"), -1
		for _, part := range parts {
			at := strings.Index(rows, part)
			if at <= last {
				t.Fatalf("%s: %q out of place:\n%s", when, part, rows)
			}
			last = at
		}
	}
	order("first", "▤ shot.png", "👍", "card.png was", "message deleted", "gone.png was", "none.png was", "later.png was")
	rows := shownRows(m)
	for k, l := range rows {
		if strings.Contains(l, "none.png was") && rows[k-1] != "" {
			t.Error("no blank row above a row at the bottom")
		}
		if strings.Contains(l, "card.png was") && rows[k-1] == "" {
			t.Error("a blank row above a row under its message")
		}
	}
	golden.RequireEqual(t, []byte(screen(m)))
	later := rec{id: at(4, 15, 0), from: "ada", name: "Ada", text: "here it is"}
	view(card, gone, later)
	order("came", "here it is", "later.png was", "none.png was")
	view(gone)
	order("left", "gone.png was", "card.png was", "none.png was", "later.png was")

	// A selected one's selection goes to the nearest row, and its menu closes.
	view(card)
	onRow(t, m)
	keys(m, "enter")
	if m.msgMenu == nil {
		t.Fatalf("no menu:\n%s", plainScreen(m))
	}
	was := m.pv.sel
	view(card, gone, later)
	// The nearest row to where it stood, the bottom, is the other one there.
	nearest := itemKey{lastKey, postBase + 7, 0}
	if m.msgMenu != nil || was != (itemKey{lastKey, postBase + 9, 0}) || m.pv.sel != nearest {
		t.Errorf("menu %v, sel %v:\n%s", m.msgMenu, m.pv.sel, plainScreen(m))
	}
}

// C6 (B5): a thread's in the thread; a room gone sends it to the first room,
// where d removes it; with no room, and signed out, it is in the placeholder.
func TestFailedUploadRooms(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	general := client.Room{ID: "general", Title: "general", Tracked: true}
	ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
	thread := client.Room{ID: "t1", Title: "plans", Parent: "general", Tracked: true}
	listed := func(rooms ...client.Room) { feed(m, serverMsg{0, client.RoomsListed{Joined: rooms}}) }
	in := func(id string) bool {
		m.goTo(roomRef{0, id})
		feed(m, nil)
		return len(failRows(m)) == 1
	}
	listed(general, ops, thread)
	feed(m, writeFailed(5, "t1", "a.png", 0, errFull))
	if in("general") || in("ops") || !in("t1") {
		t.Error("not the thread's alone")
	}
	listed(general, ops)
	first, _ := m.firstRoom(0)
	if !in(first.id) || !strings.Contains(flatScreen(m), "a.png was not sent to ") {
		t.Fatalf("gone:\n%s", plainScreen(m))
	}
	listed(general, ops, thread)
	if in(first.id) || !in("t1") {
		t.Error("the room back")
	}
	// Another room becomes the first.
	listed(general, ops)
	listed(ops)
	if !in("ops") {
		t.Errorf("first is ops:\n%s", plainScreen(m))
	}
	onRow(t, m)
	keys(m, "d")
	if len(m.failed) != 0 || noteText(m) != "discarded" {
		t.Errorf("d in the first room: %d, %q", len(m.failed), noteText(m))
	}
	// No joined room on any server: the placeholder, for it alone.
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	feed(m, writeFailed(6, "general", "b.png", 0, errFull))
	m.push(modeHelp)
	m.pop()
	listed()
	if m.cur != (roomRef{0, ""}) || !m.hasPane() || len(failRows(m)) != 1 || !strings.Contains(flatScreen(m), "b.png was not sent to ") {
		t.Errorf("no room, cur %+v:\n%s", m.cur, plainScreen(m))
	}
	// Signed out.
	m, _ = rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull))
	feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}},
		serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
	if len(failRows(m)) != 1 || !strings.Contains(flatScreen(m), "a.png was not sent to ") || !strings.Contains(statusBar(m), "1 failed") {
		t.Errorf("signed out, cur %+v:\n%s", m.cur, plainScreen(m))
	}
	// Back in its room after the sign-in.
	m.connect(0, Server{Address: m.servers[0].addr})
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	listed(general, ops)
	if !in("general") || !strings.Contains(flatScreen(m), "a.png was not sent: ") {
		t.Errorf("signed in again, cur %+v:\n%s", m.cur, plainScreen(m))
	}
	// Another server's room in view: nowhere, but counted.
	servers, ev := twoServers()
	m = NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general}}})
	feed(m, serverMsg{1, client.OutboxChanged{Uploaded: []client.UploadEnd{{Upload: client.Upload{Key: 1, Name: "a.png"}, Err: errFull}}}})
	if len(failRows(m)) != 0 || !strings.Contains(statusBar(m), "1 failed") || !strings.Contains(noteText(m), "a.png was not sent") {
		t.Errorf("other server's: bar %q\n%s", statusBar(m), plainScreen(m))
	}
	// That server's rooms come back: in its first one.
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "den", Title: "den", Tracked: true}}}})
	m.goTo(roomRef{1, "den"})
	feed(m, nil)
	if len(failRows(m)) != 1 {
		t.Errorf("other server's, back:\n%s", plainScreen(m))
	}
}

// C6 (B5): a room still loading draws the row, not `loading…`.
func TestFailedUploadLoading(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomView{RoomID: "ops", Mode: store.Loading}})
	m.goTo(roomRef{0, "ops"})
	feed(m, nil)
	feed(m, writeFailed(5, "ops", "a.png", 0, errFull))
	if got := plainScreen(m); strings.Contains(got, "loading…") || !strings.Contains(got, "a.png was not sent") {
		t.Errorf("%s", got)
	}
	if noteText(m) != "" {
		t.Errorf("said %q with the row on screen", noteText(m))
	}
}

// C7, C8 (B6, B7): a progress row that fails turns red in one step; no
// header comes or goes, and scrolled up the top row and the selection stay,
// however the row comes and goes.
func TestFailedUploadScrolledUp(t *testing.T) {
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("too big ", 20)}
	for _, at := range []struct {
		name string
		msg  int // the write's message; -1 for none, at the bottom
	}{{"below", 25}, {"in the view", 8}, {"above", 0}, {"bottom", -1}} {
		for _, progress := range []bool{false, true} {
			m, s, recs := longShell(t, 16)
			keys(m, "up", "g")
			for range 6 {
				keys(m, "j")
			}
			if at.name == "above" {
				for range 14 {
					keys(m, "j")
				}
			}
			var id int64
			if at.msg >= 0 {
				id = recs[at.msg].id
			}
			s[5] = 1
			if progress {
				feed(m, writes(write(5, "shot.png", 820, id)))
				pass(m, time.Second)
			}
			top, sel := tops(m)
			check := func(when string) {
				t.Helper()
				gotTop, gotSel := tops(m)
				if gotTop != top || gotSel != sel || strings.Contains(plainScreen(m), "newer") {
					t.Errorf("%s, progress %v, %s: top %q want %q, sel moved %v\n%s", at.name, progress, when, gotTop, top, gotSel != sel, plainScreen(m))
				}
			}
			feed(m, writeFailed(5, "general", "shot.png", id, long))
			check("came")
			past(m)
			m.holdUploadRows(func() { m.failed = nil })
			feed(m, nil)
			check("went")
		}
	}
}

// C8 (B7): the top row is the progress row, or the red one: the red row's
// first line takes the progress row's place, and the next row the red one's.
func TestFailedUploadTopRow(t *testing.T) {
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("too big ", 25)}
	for line := range 2 {
		m, s, recs := longShell(t, 16)
		s[5] = 1
		feed(m, writes(write(5, "shot.png", 820, recs[3].id)))
		pass(m, time.Second)
		keys(m, "up", "g")
		w, n := m.paneSize()
		c := m.viewLayout(w, n)
		m.setTop(c, rowOfWrite(m, c, 0))
		m.pv.sel = itemKey{store.LogID(recs[5].id), 0, 0}
		feed(m, nil)
		feed(m, writeFailed(5, "general", "shot.png", recs[3].id, long))
		if got := shownRows(m); !strings.Contains(got[0], "shot.png was not sent") || strings.TrimSpace(got[1]) == "" {
			t.Fatalf("the red row's first line:\n%s", plainScreen(m))
		}
		c = m.viewLayout(w, n)
		m.setTop(c, m.paneTop(c, n)+line)
		past(m)
		m.discardFailed(m.failed[0])
		feed(m, nil)
		if got := shownRows(m)[0]; !strings.Contains(got, "msg4") {
			t.Errorf("line %d: top %q:\n%s", line, got, plainScreen(m))
		}
	}
}

// C8 (B7): scrolled up, a row that moves, because its message comes into the
// view or leaves it, keeps the pane's top row and the selection: its message
// below the view, in it, right before the top row, and above it, and before a
// top row that the move gives a header. Between the top row and the selected
// message, the message itself pushes up the rows above it, as any that a page
// brings there (keepSel), and the selected one keeps its screen row.
func TestFailedUploadMovesScrolledUp(t *testing.T) {
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("too big ", 20)}
	for name, of := range map[string]func(top int) int{
		"below":      func(int) int { return 28 },
		"in view":    func(top int) int { return top + 7 },
		"between":    func(top int) int { return top + 3 },
		"before top": func(top int) int { return top - 1 },
		"above":      func(top int) int { return top - 4 },
	} {
		for _, atTop := range []bool{false, true} { // the selected row is the top one
			if atTop && name == "between" {
				continue // nothing is between them
			}
			m, _, recs := longShell(t, 16)
			keys(m, "up")
			for range 20 {
				keys(m, "k")
			}
			if !atTop {
				keys(m, "j", "j", "j", "j", "j")
			}
			topMsg := slices.IndexFunc(recs, func(r rec) bool { return strings.HasSuffix(shownRows(m)[0], " "+r.text) })
			if topMsg < 5 || m.pv.bottom {
				t.Fatalf("top is msg%d:\n%s", topMsg, plainScreen(m))
			}
			k := of(topMsg)
			without := viewOf(slices.Delete(slices.Clone(recs), k, k+1)...)
			without.RoomID = "general"
			feed(m, serverMsg{0, without})
			feed(m, writeFailed(5, "general", "shot.png", recs[k].id, long))
			top, sel := tops(m)
			selRow := func() int {
				return slices.IndexFunc(shownRows(m), func(r string) bool { return strings.HasPrefix(r, "▶ ") })
			}
			at := selRow()
			check := func(when string, under bool) {
				t.Helper()
				if rows := failRows(m); len(rows) != 1 || rows[0].writeUnder != under {
					t.Fatalf("%s, %s: not where it belongs", name, when)
				}
				gotTop, gotSel := tops(m)
				if name == "between" {
					gotTop = top
				}
				if gotTop != top || gotSel != sel || selRow() != at || strings.Contains(plainScreen(m), "newer") {
					t.Errorf("%s, at top %v, %s: top %q want %q, sel moved %v\n%s", name, atTop, when, gotTop, top, gotSel != sel, plainScreen(m))
				}
			}
			check("before", false)
			with := viewOf(recs...)
			with.RoomID = "general"
			feed(m, serverMsg{0, with})
			check("came", true)
			feed(m, serverMsg{0, without})
			check("left", false)
		}
	}
}

// holeView is #general with recs but for number k, a gap row in its place.
func holeView(recs []rec, k int) client.RoomView {
	v := stateView(true, func(st *store.Store) {
		st.SetTracked("g", true)
		st.Cover("g", store.LogID(recs[0].id), store.LogID(recs[k-1].id))
		st.Cover("g", store.LogID(recs[k+1].id), store.LogID(recs[len(recs)-1].id))
	}, slices.Delete(slices.Clone(recs), k, k+1)...)
	v.RoomID = "general"
	return v
}

// allView is #general with recs, none missing between them.
func allView(recs []rec) client.RoomView {
	v := viewOf(recs...)
	v.RoomID = "general"
	return v
}

// selectRec selects r with k from the bottom, and with below scrolls on, so
// that r is not the pane's top row.
func selectRec(t *testing.T, m *Shell, r rec, below bool) {
	t.Helper()
	keys(m, "up")
	for range 30 {
		if m.pv.sel.id == store.LogID(r.id) {
			break
		}
		keys(m, "k")
	}
	if below {
		keys(m, "k", "k", "k", "k", "k", "k")
		for range 30 {
			if m.pv.sel.id == store.LogID(r.id) {
				break
			}
			keys(m, "j")
		}
	}
	if m.pv.sel.id != store.LogID(r.id) || m.pv.bottom {
		t.Fatalf("%s is not selected, scrolled up:\n%s", r.text, plainScreen(m))
	}
}

// textRow is the pane's row that ends in r's text, -1 for none.
func textRow(m *Shell, r rec) int {
	return slices.IndexFunc(shownRows(m), func(s string) bool { return strings.HasSuffix(s, " "+r.text) })
}

// C8 (B7): the selected message has a header of its own, after a gap row or
// another author's message; the upload's message comes in between, with its red
// row, or leaves. The header's reason changes, but not the header, and no row
// from it down moves (found by the re-check: it was taken for one that came or
// went, and the text jumped a row).
func TestFailedUploadMovesOwnHeader(t *testing.T) {
	const k = 12 // the upload's message; the selected one is the next
	for _, before := range []string{"gap", "author"} {
		for _, below := range []bool{false, true} { // not the pane's top row
			for _, there := range []bool{false, true} { // the message is there first
				t.Run(fmt.Sprintf("%s, below %v, there %v", before, below, there), func(t *testing.T) {
					m, _, recs := longShell(t, 16)
					with := allView(recs)
					without := holeView(recs, k)
					if before == "author" {
						recs[k-1].from, recs[k-1].name = "bob", "Bob"
						recs[k-1].log = recs[len(recs)-1].id + 1 // a new snapshot: the pane keeps what it read of each
						with = allView(recs)
						without = allView(slices.Delete(slices.Clone(recs), k, k+1))
					}
					show := func(there bool) {
						t.Helper()
						v := without
						if there {
							v = with
						}
						feed(m, serverMsg{0, v})
						if rows := failRows(m); len(rows) != 1 || rows[0].writeUnder != there {
							t.Fatalf("the red row is not where it belongs:\n%s", plainScreen(m))
						}
					}
					feed(m, writeFailed(5, "general", "shot.png", recs[k].id, errFull))
					show(there)
					selectRec(t, m, recs[k+1], below)
					at := textRow(m, recs[k+1])
					if at < 1 || (at == 1) == below || !strings.Contains(shownRows(m)[at-1], "Ada ") {
						t.Fatalf("text at row %d:\n%s", at, plainScreen(m))
					}
					want := shownRows(m)[at-1:]
					for i := range 4 {
						there = !there
						show(there)
						if got := textRow(m, recs[k+1]); got != at || !slices.Equal(shownRows(m)[at-1:], want) || m.pv.sel.id != store.LogID(recs[k+1].id) {
							t.Errorf("change %d, there %v: text at row %d, was %d:\n%s", i, there, got, at, plainScreen(m))
						}
					}
				})
			}
		}
	}
}

// C8 (B7): the pane's top row is the selected message's text, its header out of
// view since a red row, or a progress row, gave it one. The text stays there
// when the header becomes the message's own, or a red row's, and when it goes;
// j k shows the header.
func TestFailedUploadHiddenHeaderStays(t *testing.T) {
	const k = 12
	check := func(t *testing.T, m *Shell, r rec, when string, head bool) {
		t.Helper()
		_, heads := m.groups(m.layoutPane())
		if got := heads[index(m.items(), m.pv.sel)]; textRow(m, r) != 0 || got != head {
			t.Errorf("%s: text at row %d, header %v:\n%s", when, textRow(m, r), got, plainScreen(m))
		}
	}
	m, _, recs := longShell(t, 16)
	with, gap, none := allView(recs), holeView(recs, k), allView(slices.Delete(slices.Clone(recs), k, k+1))
	feed(m, writeFailed(5, "general", "shot.png", recs[k].id, errFull), serverMsg{0, none})
	selectRec(t, m, recs[k+1], false)
	check(t, m, recs[k+1], "none", false)
	for range 2 {
		feed(m, serverMsg{0, with})
		check(t, m, recs[k+1], "the red row's", true)
		feed(m, serverMsg{0, gap})
		check(t, m, recs[k+1], "its own", true)
		feed(m, serverMsg{0, with})
		check(t, m, recs[k+1], "the red row's again", true)
		feed(m, serverMsg{0, none})
		check(t, m, recs[k+1], "gone", false)
	}
	feed(m, serverMsg{0, with})
	feed(m, serverMsg{0, gap})
	keys(m, "j", "k")
	if got := shownRows(m); !strings.Contains(got[0], "Ada ") || textRow(m, recs[k+1]) != 1 {
		t.Errorf("no header after j k:\n%s", plainScreen(m))
	}

	// A progress row under the message before gave it, then the failed one's
	// message comes in between.
	m, s, recs := longShell(t, 16)
	feed(m, writeFailed(6, "general", "shot.png", recs[k].id, errFull), serverMsg{0, none})
	selectRec(t, m, recs[k+1], false)
	s[5] = 1
	feed(m, writes(write(5, "a.png", 820, recs[k-1].id)))
	pass(m, time.Second)
	check(t, m, recs[k+1], "the progress row's", true)
	feed(m, serverMsg{0, with})
	check(t, m, recs[k+1], "the red row's after it", true)
}

// C8 (B7): a header of the selected message's own that the user scrolled off is
// not one that a red row lent: the message is one row taller than the pane, its
// header alone out of view, and the upload's message comes in above it with its
// red row. The text stays on its row, and a taller window shows the header, as
// it does with no such change (found by the re-check and the code review).
func TestFailedUploadScrolledOffHeader(t *testing.T) {
	const k = 12 // the upload's message; the selected one is the next
	for _, loads := range []bool{false, true} {
		m, _, recs := longShell(t, 13)
		w, n := m.paneSize()
		recs[k-1].from, recs[k-1].name = "bob", "Bob"
		recs[k-1].log = recs[len(recs)-1].id + 1 // new snapshots, as in TestFailedUploadMovesOwnHeader
		recs[k+1].text = "first" + strings.Repeat("\nmore", n-1)
		recs[k+1].log = recs[len(recs)-1].id + 2
		with, without := allView(recs), allView(slices.Delete(slices.Clone(recs), k, k+1))
		feed(m, writeFailed(5, "general", "shot.png", recs[k].id, errFull), serverMsg{0, without})
		selectRec(t, m, recs[k+1], true)
		c := m.viewLayout(w, n)
		m.setTop(c, m.paneTop(c, n)+1)
		feed(m, nil)
		first := func() int {
			return slices.IndexFunc(shownRows(m), func(s string) bool { return strings.HasSuffix(s, " first") })
		}
		if head, byRow := m.selHeader(); first() != 0 || !head || byRow {
			t.Fatalf("the header alone is not scrolled off:\n%s", plainScreen(m))
		}
		if loads {
			feed(m, serverMsg{0, with})
			if _, byRow := m.selHeader(); first() != 0 || !byRow {
				t.Fatalf("text at row %d, byRow %v after the load:\n%s", first(), byRow, plainScreen(m))
			}
		}
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 21})
		if got := shownRows(m); first() != 1 || !strings.Contains(got[0], "Ada ") {
			t.Errorf("loads %v: text at row %d in the taller window:\n%s", loads, first(), plainScreen(m))
		}
	}
}

// C8 (B7): a selected gap row stays on its screen row when the upload's message
// comes in under it, or above it, with its red row, and when it leaves.
func TestFailedUploadGapSelected(t *testing.T) {
	const k = 12
	for _, side := range []string{"under", "above"} {
		m, _, recs := longShell(t, 16)
		// Two messages are missing; the upload's comes, the other does not.
		missing, up := k-1, k
		if side == "above" {
			missing, up = k, k-1
		}
		without := stateView(true, func(st *store.Store) {
			st.SetTracked("g", true)
			st.Cover("g", store.LogID(recs[0].id), store.LogID(recs[k-2].id))
			st.Cover("g", store.LogID(recs[k+1].id), store.LogID(recs[29].id))
		}, slices.Delete(slices.Clone(recs), k-1, k+1)...)
		without.RoomID = "general"
		with := holeView(recs, missing)
		feed(m, writeFailed(5, "general", "shot.png", recs[up].id, errFull), serverMsg{0, without})
		keys(m, "up")
		for range 30 {
			if selKind(m) == store.RowGap {
				break
			}
			keys(m, "k")
		}
		gapRow := func() int {
			return slices.IndexFunc(shownRows(m), func(r string) bool { return strings.Contains(r, "not loaded") })
		}
		at := gapRow()
		for i, v := range []client.RoomView{with, without, with} {
			feed(m, serverMsg{0, v})
			if selKind(m) != store.RowGap || at < 0 || gapRow() != at {
				t.Errorf("%s, change %d: gap at row %d, was %d:\n%s", side, i, gapRow(), at, plainScreen(m))
			}
		}
	}
}

// B4: a message selected with k past a red row shows whole, its author line
// too, also where the red row gives a header to a message between them, and
// where the message is the one right after the red row (found by the code
// review: a header that a lasting row gives was given up as one that a
// progress row lends).
func TestFailedUploadSelectedPast(t *testing.T) {
	for _, h := range []int{12, 13, 14, 15, 16} {
		m, _ := rowShell(Options{}, 100, h)
		var recs []rec
		for i := range 30 {
			// Each its own header, but the one after the red row's message.
			from := []string{"ada", "bob"}[i%2]
			if i == 28 {
				from = "bob"
			}
			recs = append(recs, rec{id: at(4, 14, 26) + int64(i), from: from, name: from, text: fmt.Sprint("msg", i)})
		}
		v := viewOf(recs...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		feed(m, writeFailed(5, "general", "shot.png", recs[27].id, errFull))
		keys(m, "up")
		for range 20 {
			keys(m, "k")
			it := m.selItem()
			if it == nil || it.lost != nil {
				continue
			}
			k := index(m.items(), it.key)
			w, n := m.paneSize()
			c := m.viewLayout(w, n)
			if top := m.paneTop(c, n); c.first[k] < top || c.last[k] >= top+n {
				t.Errorf("height %d: %v rows %d to %d, pane from %d:\n%s", h, it.key, c.first[k], c.last[k], top, plainScreen(m))
			}
		}
	}
	// Scrolled up, onto the message right after the red row.
	m, _, recs := longShell(t, 16)
	feed(m, writeFailed(5, "general", "shot.png", recs[5].id, errFull))
	keys(m, "up")
	for m.selItem() != nil && m.pv.sel.id != store.LogID(recs[6].id) {
		keys(m, "k")
	}
	if got := shownRows(m); !strings.Contains(got[0], "Ada ") || !strings.HasSuffix(got[1], " msg6") {
		t.Errorf("msg6 without its header:\n%s", plainScreen(m))
	}
}

// C8 (B7): a red row that gives the selected message at the pane's top row a
// header moves nothing, scrolled up or at the bottom; the header shows when
// the selection comes back to it.
func TestFailedUploadHeaderAtTop(t *testing.T) {
	for _, progress := range []bool{false, true} {
		m, s, recs := longShell(t, 16)
		keys(m, "up")
		for range 23 {
			keys(m, "k")
		}
		before := shownRows(m)
		if !strings.HasSuffix(before[0], " msg6") || m.pv.sel.id != store.LogID(recs[6].id) || m.pv.bottom {
			t.Fatalf("msg6 is not the selected top row:\n%s", plainScreen(m))
		}
		if s[5] = 1; progress {
			feed(m, writes(write(5, "shot.png", 820, recs[5].id)))
			pass(m, time.Second)
		}
		feed(m, writeFailed(5, "general", "shot.png", recs[5].id, errFull))
		feed(m, nil)
		if !slices.Equal(shownRows(m), before) {
			t.Errorf("progress %v: the view moved:\n%s", progress, plainScreen(m))
		}
		keys(m, "j", "k")
		if got := shownRows(m); !strings.Contains(got[0], "Ada ") {
			t.Errorf("progress %v: no header after j k:\n%s", progress, plainScreen(m))
		}

		m, s, recs = longShell(t, 16)
		keys(m, "up")
		k := len(recs) - 1
		for ; !strings.HasSuffix(shownRows(m)[0], " "+recs[k].text); k-- {
			if keys(m, "k"); !m.pv.bottom {
				t.Fatalf("no selected top row at the bottom:\n%s", plainScreen(m))
			}
		}
		before = shownRows(m)
		if s[5] = 1; progress {
			feed(m, writes(write(5, "shot.png", 820, recs[k-1].id)))
			pass(m, time.Second)
		}
		feed(m, writeFailed(5, "general", "shot.png", recs[k-1].id, errFull))
		if !slices.Equal(shownRows(m), before) || !m.pv.bottom {
			t.Errorf("progress %v: at the bottom, bottom %v:\n%s", progress, m.pv.bottom, plainScreen(m))
		}
	}
}

// C7 (B6): the message after a red row has its header, and loses it after d
// where it had none before; a progress row that fails changes no header.
func TestFailedUploadHeaders(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	recs := []rec{{id: at(4, 14, 26), from: "ada", name: "Ada", text: "one"}, {id: at(4, 14, 26) + 1, from: "ada", name: "Ada", text: "two"}}
	v := viewOf(recs...)
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	heads := func() int { return strings.Count(strings.Join(shownRows(m), "\n"), "Ada ") }
	s[5] = 1
	if heads() != 1 {
		t.Fatalf("\n%s", plainScreen(m))
	}
	feed(m, writes(write(5, "shot.png", 820, recs[0].id)))
	pass(m, time.Second)
	if heads() != 2 {
		t.Fatalf("progress:\n%s", plainScreen(m))
	}
	feed(m, writeFailed(5, "general", "shot.png", recs[0].id, errFull))
	if heads() != 2 {
		t.Errorf("red:\n%s", plainScreen(m))
	}
	keys(m, "up")
	m.discardFailed(m.failed[0])
	feed(m, nil)
	if heads() != 1 {
		t.Errorf("after d:\n%s", plainScreen(m))
	}
}

// C8 (B7): at the bottom the pane shows the row and follows.
func TestFailedUploadAtBottom(t *testing.T) {
	for _, sel := range []bool{false, true} {
		m, _, recs := longShell(t, 16)
		if sel {
			keys(m, "up")
		}
		feed(m, writeFailed(5, "general", "shot.png", 0, errFull))
		if !strings.Contains(flatScreen(m), "shot.png was not sent") || !m.pv.bottom {
			t.Errorf("selecting %v:\n%s", sel, plainScreen(m))
		}
		recs = append(recs, rec{id: at(4, 15, 0), from: "bob", text: "and more"})
		feed(m, serverMsg{0, viewOf(recs...)})
		if !strings.Contains(flatScreen(m), "shot.png was not sent") {
			t.Errorf("selecting %v, a message:\n%s", sel, plainScreen(m))
		}
	}
}

// C9 (B7): no news: not counted as newer, no divider, unread or cursor.
func TestFailedUploadIsNoNews(t *testing.T) {
	m, _, _ := longShell(t, 16)
	keys(m, "up", "g")
	p := m.panes[m.cur]
	before, div, read := m.status(100), p.divK, m.roomOf(m.cur).read
	seen := m.pv.seen
	feed(m, writeFailed(5, "general", "shot.png", 0, errFull))
	if strings.Contains(plainScreen(m), "newer") || p.divK != div || m.roomOf(m.cur).read != read || m.pv.seen != seen {
		t.Errorf("%s", plainScreen(m))
	}
	if strings.Contains(linePlain(before), "failed") {
		t.Error("failed before")
	}
	keys(m, "G")
	if m.roomOf(m.cur).read != read {
		t.Errorf("the cursor moved: %+v", m.roomOf(m.cur).read)
	}
}

// C10 (B8): Esc and Up land on the newest red row; with up_edits_last Up
// edits your last message; the input never offers a retry for it.
func TestFailedUploadEntered(t *testing.T) {
	for _, k := range []string{"esc", "up"} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", 0, errFull))
		keys(m, k)
		if it := m.selItem(); it == nil || it.lost == nil {
			t.Errorf("%s:\n%s", k, plainScreen(m))
		}
	}
	m, _, _ := delShell(Options{UpEditsLast: true}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull))
	if got := statusBar(m); strings.Contains(got, "retry or discard") || m.outAttention() {
		t.Errorf("hint: %q", got)
	}
	keys(m, "up")
	if !m.editing() {
		t.Errorf("Up:\n%s", plainScreen(m))
	}
	// A held divider: Up goes to the first unread message.
	var now time.Time
	u, recs := unreadShell(t, 50, 16, 30, 0, &now)
	u.roomOf(u.cur).read = readState{}
	u.pv = paneView{ref: u.cur}
	feed(u, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[20].id), Count: 9}})
	feed(u, writeFailed(5, u.cur.id, "a.png", 0, errFull))
	u.pv = paneView{ref: u.cur}
	feed(u, nil)
	if rows := failRows(u); !u.pv.held || len(rows) != 1 || !rows[0].selectable() {
		t.Fatalf("not held:\n%s", plainScreen(u))
	}
	keys(u, "up")
	if u.pv.sel.id != store.LogID(recs[21].id) {
		t.Errorf("sel %v:\n%s", u.pv.sel, plainScreen(u))
	}
}

// C10, C23 (B8): unread messages that become known after Esc take the
// selection from the red row, and close its menu.
func TestFailedUploadLateUnread(t *testing.T) {
	for _, menu := range []bool{false, true} {
		var now time.Time
		m, recs := unreadShell(t, 50, 16, 30, 0, &now)
		m.pv = paneView{ref: m.cur}
		m.roomOf(m.cur).read = readState{}
		feed(m, serverMsg{0, client.OutboxChanged{Uploaded: []client.UploadEnd{{Upload: client.Upload{Key: 5, RoomID: m.cur.id, Name: "a.png"}, Err: errFull}}}})
		keys(m, "esc")
		if it := m.selItem(); it == nil || it.lost == nil {
			t.Fatalf("esc:\n%s", plainScreen(m))
		}
		if menu {
			keys(m, "enter")
		}
		feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[20].id), Count: 9}})
		if m.pv.sel.id != store.LogID(recs[21].id) || m.msgMenu != nil {
			t.Errorf("menu %v: sel %v, %v:\n%s", menu, m.pv.sel, m.msgMenu, plainScreen(m))
		}
	}
}

// C11 (B9): d removes the row alone and never asks, in every state; within
// a second of the selection coming by itself, or a question closing, it does
// nothing; Alt+d in the input selects it and discards nothing.
func TestFailedUploadDiscard(t *testing.T) {
	for _, st := range []client.State{client.Live, client.Connecting, client.SignedOut} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", bobMsg, errFull))
		feed(m, serverMsg{0, client.StateChanged{State: st, Reason: "denied"}})
		if st == client.SignedOut {
			// No other server's room to show: the server's placeholder.
			feed(m, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
		}
		onRow(t, m)
		keys(m, "d")
		if len(m.failed) != 0 || m.confirm != nil || noteText(m) != "discarded" {
			t.Errorf("%v: %d rows, asked %q, bar %q", st, len(m.failed), askedText(m), noteText(m))
		}
		if st == client.Live && !strings.Contains(plainScreen(m), "all quiet on #ops") {
			t.Errorf("the message went:\n%s", plainScreen(m))
		}
	}
	m, _, _, _ := uploadReading(t)
	feed(m, writeFailed(5, m.cur.id, "a.png", 0, errFull))
	onRow(t, m)
	keys(m, "d")
	if !m.reading() || len(m.failed) != 0 || m.confirm != nil {
		t.Errorf("open to read: %d rows, asked %q", len(m.failed), askedText(m))
	}
	// After an earlier d the selection came by itself to the next row.
	m, _ = rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull), writeFailed(6, "general", "b.png", 0, errFull))
	onRow(t, m)
	keys(m, "d", "d")
	if len(m.failed) != 1 {
		t.Errorf("%d rows after d d", len(m.failed))
	}
	past(m)
	keys(m, "d")
	if len(m.failed) != 0 {
		t.Errorf("%d rows", len(m.failed))
	}
	// A question that closed.
	m, _ = rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull))
	onRow(t, m)
	m.closedAt = m.clock()
	keys(m, "d")
	if len(m.failed) != 1 {
		t.Error("d just after a question closed")
	}
	// Alt+d.
	m, _ = rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull))
	feed(m, mod('d', tea.ModAlt))
	if it := m.selItem(); len(m.failed) != 1 || it == nil || it.lost == nil {
		t.Errorf("Alt+d: %d rows:\n%s", len(m.failed), plainScreen(m))
	}
}

// C12, C13 (B10): the menu, its title and Discard's hold, in a room open to
// read too; a tap selects and a second opens it; the hint; the copy.
func TestFailedUploadMenu(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	// The typed line, which `Try again` opens anew (M4.2a9, B1).
	m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 5}: {line: "/upload a.png"}}
	feed(m, writeFailed(5, "general", "a.png", 0, errFull))
	want := "a.png was not sent: the server says 413: This upload is limited to 1048576 bytes"
	tapText(t, m, "a.png was")
	if it := m.selItem(); it == nil || it.lost == nil || m.msgMenu != nil {
		t.Fatalf("a tap:\n%s", plainScreen(m))
	}
	past(m)
	tapText(t, m, "a.png was")
	if got := menuWords(m); !slices.Equal(got, []string{"Try again", "Copy text", "Discard"}) || !strings.Contains(plainScreen(m), "your upload") {
		t.Fatalf("menu %q:\n%s", got, plainScreen(m))
	}
	golden.RequireEqual(t, []byte(screen(m)))
	keys(m, "esc")
	for _, w := range []int{100, 60, 40} {
		feed(m, tea.WindowSizeMsg{Width: w, Height: 30})
		past(m)
		m.notice = nil
		// At 40 columns the count leaves no room for a hint.
		if bar := statusBar(m); w > 40 != strings.Contains(bar, "Enter actions") || w == 100 && !strings.Contains(bar, "Enter actions · d discard") {
			t.Errorf("%d: %q", w, bar)
		}
	}
	for _, k := range []string{"c", "y"} {
		feed(m, nil)
		past(m)
		cmd := keys(m, k)
		if got := copied(t, cmd); got != want {
			t.Errorf("%s copied %q", k, got)
		}
	}
	keys(m, "enter")
	past(m)
	if got := copied(t, keys(m, "c")); got != want {
		t.Errorf("menu copied %q", got)
	}
	// Discard from the menu just after it came by itself.
	keys(m, "enter")
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	keys(m, "d")
	if len(m.failed) != 1 {
		t.Error("Discard without a wait")
	}
	past(m)
	keys(m, "enter", "d")
	if len(m.failed) != 0 {
		t.Errorf("Discard: %d rows:\n%s", len(m.failed), plainScreen(m))
	}
	r, _, _, _ := uploadReading(t)
	feed(r, writeFailed(5, r.cur.id, "a.png", 0, errFull))
	onRow(t, r)
	keys(r, "enter")
	if got := menuWords(r); !slices.Equal(got, []string{"Copy text", "Discard"}) {
		t.Errorf("open to read: %q", got)
	}
}

// C14 (B11): every other key does nothing to the message above, sends and
// opens nothing.
func TestFailedUploadOtherKeys(t *testing.T) {
	for _, id := range []int64{0, bobMsg} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, writeFailed(5, "general", "a.png", id, errFull))
		onRow(t, m)
		sel := m.pv.sel
		for _, k := range []string{"r", "R", "+", "t", "e", "m", "p", "o", "v"} {
			past(m)
			m.notice = nil
			keys(m, k)
			if m.confirm != nil || m.msgMenu != nil || m.editing() || m.reply != nil || m.react != nil || m.links != nil ||
				m.move != nil || m.top() != modeSelection || m.pv.sel != sel || len(m.failed) != 1 || len(m.servers[0].outbox) != 0 {
				t.Errorf("id %d, %s acted: %q\n%s", id, k, noteText(m), plainScreen(m))
			}
		}
		for _, a := range []action{actMarkRead, actRetry, actReply, actReact, actEditPost, actThreadFrom, actPreview, actLinks, actView} {
			m.do(a, "", tea.KeyPressMsg{})
		}
		if m.confirm != nil || m.top() != modeSelection || m.editing() || m.reply != nil {
			t.Errorf("id %d: an action acted", id)
		}
		m.do(actCopyLink, "", tea.KeyPressMsg{})
		if noteText(m) != "a failed upload has no link" {
			t.Errorf("link: %q", noteText(m))
		}
		m.do(actMove, "", tea.KeyPressMsg{})
		if noteText(m) != "not sent — d discards it" {
			t.Errorf("move: %q", noteText(m))
		}
	}
}

// C15 (B12): on screen the bar says nothing; scrolled out, in another room or
// under something over the messages it does.
func TestFailedUploadSaid(t *testing.T) {
	for _, tc := range []struct {
		name string
		put  func(m *Shell)
		said bool
	}{
		{"on screen", func(*Shell) {}, false},
		{"in the messages", func(m *Shell) { keys(m, "up") }, false},
		{"the sidebar", func(m *Shell) { keys(m, "up", "left") }, false},
		{"scrolled away", func(m *Shell) { keys(m, "up", "g") }, true},
		{"another room", func(m *Shell) { m.goTo(roomRef{0, "ops"}) }, true},
		{"help", func(m *Shell) { m.push(modeHelp) }, true},
		{"switcher", func(m *Shell) { m.push(modeSwitch) }, true},
		{"prefs", func(m *Shell) { m.push(modePrefs) }, true},
		{"menu", func(m *Shell) { keys(m, "up", "enter") }, true},
		{"completion", func(m *Shell) { m.draft = []rune("/"); m.setPos(1); feed(m, nil) }, true},
	} {
		m, _, _ := longShell(t, 16)
		tc.put(m)
		feed(m, writeFailed(5, "general", "a.png", 0, errFull))
		if got := noteText(m) != ""; got != tc.said {
			t.Errorf("%s: said %q:\n%s", tc.name, noteText(m), plainScreen(m))
		}
		// Decided once: scrolled away or come back to, nothing more.
		m.notice = nil
		feed(m, nil)
		if noteText(m) != "" {
			t.Errorf("%s: said late %q", tc.name, noteText(m))
		}
	}
	// The first line above the pane's top, the rest in it.
	long := &safeget.RefusedError{Code: 413, Reason: strings.Repeat("too big ", 25)}
	m, _, recs := longShell(t, 16)
	keys(m, "up", "g")
	u := client.UploadEnd{Upload: client.Upload{Key: 5, RoomID: "general", Name: "a.png", MessageID: strconv.FormatInt(recs[2].id, 10)}, Err: long}
	row := m.newFailedRow(0, u, uploadFailure{reason: "x"})
	m.failed = []*failedUpload{row}
	row.here = sanitize.Line(long.Error() + " " + long.Reason)
	feed(m, nil)
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	first := rowOfPart(c, 0, partLocal)
	for _, tc := range []struct {
		top  int
		want bool
	}{{first, true}, {first + 1, false}} {
		m.setTop(c, tc.top)
		m.pv.sel = itemKey{store.LogID(recs[3].id), 0, 0}
		m.pv.bottom = false
		if got := m.failShown(row); got != tc.want {
			t.Errorf("top %d: shown %v", tc.top-first, got)
		}
	}
}

// C16 (B12): two in one event count only those off screen; two that wait for
// a question are said or not once it is gone.
func TestUploadFailuresTogetherOnScreen(t *testing.T) {
	both := func(a, b string) serverMsg {
		return uploadEnds(nil, client.UploadEnd{Upload: client.Upload{Key: 5, RoomID: a, Name: "a.png"}, Err: errFull},
			client.UploadEnd{Upload: client.Upload{Key: 6, RoomID: b, Name: "b.png"}, Err: safeget.ErrNoAnswer})
	}
	for _, tc := range []struct {
		a, b, want string
	}{
		{"general", "general", ""},
		{"general", "ops", "b.png may not have been sent to #ops: no answer from the server"},
		{"ops", "general", "a.png was not sent to #ops: the server says 413: This upload is limited to 1048576 bytes"},
		{"ops", "ops", "2 uploads failed; the last: b.png may not have been sent to #ops: no answer from the server"},
	} {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, both(tc.a, tc.b))
		if noteText(m) != tc.want || len(m.failed) != 2 {
			t.Errorf("%s %s: %q, want %q", tc.a, tc.b, noteText(m), tc.want)
		}
	}
	for _, away := range []bool{false, true} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		uploadEnter(t, m, "/upload a.png")
		if away {
			feed(m, both("ops", "ops"))
		} else {
			feed(m, both("general", "general"))
		}
		if m.confirm == nil || len(m.unsaid) != 2 {
			t.Fatalf("asked %q, %d wait", askedText(m), len(m.unsaid))
		}
		past(m)
		keys(m, "n")
		if away != strings.HasPrefix(noteText(m), "2 uploads failed") || !away && noteText(m) != nothingSent {
			t.Errorf("away %v: %q", away, noteText(m))
		}
	}
}

// C17 (B13): the session's end, and the write that closes the quit question,
// are said with the row on screen; a question under it comes back first.
func TestFailedUploadSaidAnyway(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, context.Canceled))
	if !strings.Contains(plainScreen(m), "a.png was not sent: the session ended") || noteText(m) != "a.png was not sent: the session ended" {
		t.Errorf("%q", noteText(m))
	}
	up := client.Upload{Key: 5, RoomID: "general", Name: "a.png"}
	for _, under := range []bool{false, true} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		if under {
			uploadEnter(t, m, "/upload a.png")
		}
		feed(m, writes(up))
		m.quit()
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: up, Err: errFull}))
		if under {
			if m.confirm == nil || strings.Contains(noteText(m), "not sent:") {
				t.Fatalf("under: asked %q, bar %q", askedText(m), noteText(m))
			}
			past(m)
			keys(m, "n")
		}
		if got := noteText(m); !strings.HasPrefix(got, "a.png was not sent: the server says 413") || len(failRows(m)) != 1 {
			t.Errorf("under %v: %q", under, got)
		}
	}
}

// C18 (B14): each red row counts in `1 failed`, on whatever server, never in
// unsent; quitting does not ask about them.
func TestFailedUploadCount(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	feed(m, writeFailed(5, "general", "a.png", 0, errFull), writeFailed(6, "general", "b.png", 0, errFull))
	count := func() string { return linePlain(m.countLine()) }
	if count() != "2 failed" {
		t.Errorf("%q", count())
	}
	golden.RequireEqual(t, []byte(screen(m)))
	if cmd := m.quit(); m.confirm != nil || cmd == nil {
		t.Errorf("quit asked %q", askedText(m))
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("no quit")
	}
	feed(m, outboxOf(post(8, "x", client.Queued), denied(post(9, "y", client.Failed))))
	if count() != "2 unsent · 3 failed" {
		t.Errorf("%q", count())
	}
	m.quit()
	if got := askedText(m); got != "quit and drop 2 unsent? y/N" {
		t.Errorf("%q", got)
	}
	keys(m, "n")
	feed(m, outboxOf())
	onRow(t, m)
	keys(m, "d")
	if count() != "1 failed" {
		t.Errorf("after d: %q", count())
	}
}

// C19 (B15): the row stays over a drop, a sign-out and a sign-in as the same
// user, and a change of identity; it goes at a sign-in as another and after a
// failed Adopt, where the new session's same key has its own row.
func TestFailedUploadLasts(t *testing.T) {
	signIn := func(m *Shell, user string, next *client.Session) {
		srv := Server{Address: m.servers[0].addr, Session: next}
		m.dropOtherUsers(0, srv, SignInOutcome{User: &proto.User{UserID: user}})
		m.connect(0, srv)
		feed(m, nil)
	}
	start := func() *Shell {
		m, _ := rowShell(Options{}, 100, 30)
		m.servers[0].session = ended(t, "wss://chat.example/")
		feed(m, writeFailed(5, "general", "a.png", 0, errFull))
		return m
	}
	m := start()
	for _, msg := range []any{
		client.StateChanged{State: client.Connecting}, client.StateChanged{State: client.Live},
		client.StateChanged{State: client.SignedOut, Reason: "denied"},
		client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"},
		client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"},
	} {
		feed(m, serverMsg{0, msg.(client.Event)})
		if len(m.failed) != 1 {
			t.Fatalf("%#v dropped it", msg)
		}
	}
	fresh := func() *client.Session {
		sn, err := client.New(client.Config{Address: "wss://chat.example/"})
		if err != nil {
			t.Fatal(err)
		}
		return sn
	}
	m = start()
	signIn(m, "lars", fresh())
	if len(m.failed) != 1 {
		t.Errorf("the same user: %q", noteText(m))
	}
	m = start()
	signIn(m, "eve", fresh())
	if len(m.failed) != 0 || len(failRows(m)) != 0 {
		t.Errorf("another user: %d rows", len(m.failed))
	}
	// A failed Adopt: the old session has not ended.
	m = start()
	m.servers[0].session = fresh()
	m.connect(0, Server{Address: m.servers[0].addr, Session: fresh()})
	feed(m, writeFailed(5, "general", "b.png", 0, errFull))
	if len(m.failed) != 1 || !strings.Contains(m.failed[0].here.String(), "b.png") {
		t.Errorf("failed Adopt: %d rows", len(m.failed))
	}
}

// C20 (B16): with 200 red rows in a room of 5,000 messages, a key that
// changes nothing builds no pane again, and a failure renders no body again.
func TestFailedUploadWork(t *testing.T) {
	m, _ := rowShell(Options{}, 100, 30)
	var recs []rec
	for i := range 5000 {
		recs = append(recs, rec{id: at(4, 14, 26) + int64(i), from: "ada", name: "Ada", text: fmt.Sprint("msg", i)})
	}
	v := viewOf(recs...)
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	for k := range 200 {
		feed(m, writeFailed(uint64(k+1), "general", "a.png", recs[4999-k].id, errFull))
	}
	keys(m, "up")
	p := m.panes[m.cur]
	rev, builds := p.rev, m.messageBuilds
	keys(m, "j")
	if p.rev != rev || m.messageBuilds != builds {
		t.Errorf("a key: %d panes built, %d bodies", p.rev-rev, m.messageBuilds-builds)
	}
	parses := p.parses
	feed(m, writeFailed(999, "general", "b.png", 0, errFull))
	if m.messageBuilds != builds || p.parses != parses {
		t.Errorf("a failure: %d bodies, %d parsed", m.messageBuilds-builds, p.parses-parses)
	}
}

// C21 (B2, S-M11): a hostile file name, room name and reason are safe in the
// row, the menu and the copy, a marker after each.
func TestFailedUploadHostile(t *testing.T) {
	screens := func(bad string) []string {
		m, _ := rowShell(Options{}, 200, 30)
		m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 5}: {room: sanitize.Line(bad + "ROOM")}}
		feed(m, writeFailed(5, "gone", bad+"NAME", 0, &safeget.RefusedError{Code: 4, Reason: bad + "WHY"}))
		first, _ := m.firstRoom(0)
		m.goTo(first)
		feed(m, nil)
		var out []string
		draw := func(want string) {
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		for _, want := range []string{"NAME", "ROOM", "WHY"} {
			draw(want)
		}
		onRow(t, m)
		keys(m, "enter")
		draw("your upload")
		text := copied(t, keys(m, "c"))
		for _, want := range []string{"NAME", "ROOM", "WHY"} {
			if !strings.Contains(text, want) || strings.ContainsAny(text, "\x1b\n\r\u202e") {
				t.Errorf("copy %q", text)
			}
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}

// C22 (B1, B7): the height counted is the height drawn.
func TestFailedUploadHeights(t *testing.T) {
	for _, w := range []int{100, 72, 44, 30, 20} {
		m, _ := rowShell(Options{}, w, 30)
		feed(m, writeFailed(5, "general", strings.Repeat("x", 80), adaMsg, errFull), writeFailed(6, "general", "b.png", 0, errFull))
		pw, _ := m.paneSize()
		p := m.layoutPane()
		newDay, head := m.groups(p)
		c := m.layout(pw, 1000)
		rows := 0
		for k := range p.items {
			rows += m.itemRows(p, pw, k, newDay, head)
		}
		if rows != len(c.rows) {
			t.Errorf("%d: %d rows counted, %d drawn", w, rows, len(c.rows))
		}
		for k, it := range p.items {
			if it.lost != nil && c.last[k]-c.first[k]+1 != len(m.failLines(p, it.lost, pw)) {
				t.Errorf("%d: item %d rows %d–%d", w, k, c.first[k], c.last[k])
			}
		}
	}
}

// C23: the failure that was never listed as running, a room that goes under
// the selected row and one that comes back, and an open menu against a
// sign-out, a room that goes and another identity; the waiting words against
// d, Enter, a tap, a room that goes, a new user and quit.
func TestFailedUploadStates(t *testing.T) {
	general := client.Room{ID: "general", Title: "general", Tracked: true}
	ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
	open := func(room string) *Shell {
		m, _ := rowShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general, ops}}})
		m.goTo(roomRef{0, room})
		feed(m, nil)
		feed(m, writeFailed(5, room, "a.png", 0, errFull))
		onRow(t, m)
		keys(m, "enter")
		if m.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(m))
		}
		return m
	}
	for name, msg := range map[string]serverMsg{
		"signed out": {0, client.StateChanged{State: client.SignedOut, Reason: "denied"}},
		"room gone":  {0, client.RoomsListed{Joined: []client.Room{general}}},
		"identity":   {0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}},
	} {
		m := open("ops")
		feed(m, msg)
		if m.msgMenu != nil || len(m.failed) != 1 {
			t.Errorf("%s: menu %v, %d rows", name, m.msgMenu != nil, len(m.failed))
		}
		// The room goes: the view opens the next, where the row is its
		// newest, selected with the second's wait.
		if name == "room gone" {
			if it := m.selItem(); it == nil || it.lost == nil {
				t.Errorf("not selected:\n%s", plainScreen(m))
			}
			keys(m, "esc", "esc", "d")
		}
	}
	m := open("ops")
	keys(m, "esc")
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general}}})
	keys(m, "d")
	if len(m.failed) != 1 {
		t.Error("d within the second of the row coming by itself")
	}
	// The selected row's room comes back: the row leaves the first room, and
	// the selection goes to the nearest row.
	past(m)
	keys(m, "esc", "esc")
	if it := m.selItem(); it == nil || it.lost == nil || m.cur.id != "general" {
		t.Fatalf("not on the row in the first room:\n%s", plainScreen(m))
	}
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general, ops}}})
	if it := m.selItem(); it == nil || !it.message() || it.key.id != store.LogID(bobMsg) || len(m.failed) != 1 || len(failRows(m)) != 0 {
		t.Errorf("the room back:\n%s", plainScreen(m))
	}
	// The words wait for a question: what is left of it after each input,
	// and what the bar says then. gone: the question is closed at once.
	const said = "b.png was not sent"
	for _, tc := range []struct {
		name string
		act  func(m *Shell)
		gone bool
		rows int
		bar  string // what the bar says once the question is gone
	}{
		// The room is in view, and its row says it.
		{"tap", func(m *Shell) { tapText(t, m, "all quiet on #ops") }, false, 1, nothingSent},
		{"d", func(m *Shell) { keys(m, "d") }, true, 1, nothingSent}, // any key but y is a no
		{"enter", func(m *Shell) { keys(m, "enter") }, true, 1, nothingSent},
		// The row goes with the new user, its words are said all the same.
		{"new user", func(m *Shell) {
			m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: &client.Session{}}, SignInOutcome{User: &proto.User{UserID: "eve"}})
		}, false, 0, said},
		{"room gone", func(m *Shell) { feed(m, roomsLeave(0, "general")) }, false, 1, nothingSent},
	} {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		m.servers[0].session = &client.Session{}
		uploadEnter(t, m, "/upload a.png")
		asked := askedText(m)
		feed(m, writeFailed(9, "general", "b.png", 0, errFull))
		if m.confirm == nil || strings.Contains(noteText(m), "not sent:") {
			t.Fatalf("%s: asked %q, bar %q", tc.name, askedText(m), noteText(m))
		}
		past(m)
		tc.act(m)
		if (m.confirm == nil) != tc.gone || !tc.gone && (askedText(m) != asked || len(m.unsaid) != 1) {
			t.Errorf("%s: asked %q, %d wait", tc.name, askedText(m), len(m.unsaid))
		}
		if m.confirm != nil {
			keys(m, "n")
		}
		feed(m, nil)
		if len(m.unsaid) != 0 || len(m.failed) != tc.rows || !strings.HasPrefix(noteText(m), tc.bar) {
			t.Errorf("%s: %d wait, %d rows, bar %q", tc.name, len(m.unsaid), len(m.failed), noteText(m))
		}
	}
	// Ctrl+C at that question is a no, as any key, and then quits: the red
	// row is not asked about.
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	ctrlC := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	m, _, _ = uploadShell(t, Options{}, 100, 30)
	uploadEnter(t, m, "/upload a.png")
	feed(m, writeFailed(9, "general", "b.png", 0, errFull))
	past(m)
	feed(m, ctrlC)
	if m.confirm != nil || len(m.failed) != 1 || len(m.unsaid) != 0 {
		t.Errorf("Ctrl+C: asked %q, %d rows, %d wait", askedText(m), len(m.failed), len(m.unsaid))
	}
	if cmd := m.quit(); !quits(cmd) || m.confirm != nil {
		t.Errorf("Ctrl+C again asked %q", askedText(m))
	}
	// At the quit question, which an unsent message keeps open, the words
	// wait and its counts don't change; a second Ctrl+C quits.
	m, _, _ = uploadShell(t, Options{}, 100, 30)
	feed(m, outboxOf(post(8, "x", client.Queued)))
	m.quit()
	asked := askedText(m)
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{post(8, "x", client.Queued)},
		Uploaded: []client.UploadEnd{{Upload: client.Upload{Key: 9, RoomID: "general", Name: "b.png"}, Err: errFull}}}})
	if asked != "quit and drop 1 unsent? y/N" || askedText(m) != asked || len(m.unsaid) != 1 {
		t.Errorf("asked %q, then %q, %d wait", asked, askedText(m), len(m.unsaid))
	}
	if !quits(m.confirmKey(ctrlC, "ctrl+c")) {
		t.Error("the second Ctrl+C did not quit")
	}
}

// copied is the text cmd writes to the clipboard.
func copied(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	text, _ := payloadOf(t, cmd)
	return text
}
