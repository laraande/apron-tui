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

// Cancelling an upload (slice M4.2a3, docs/briefs/M4.2a3.md).

// cancels are the keys of the writes the screen asked to stop.
type cancels []uint64

// cancelShell is rowShell where a cancel reaches the writes that sending
// lists.
func cancelShell(o Options, w, h int) (*Shell, sending, *cancels) {
	m, s := rowShell(o, w, h)
	c := &cancels{}
	m.uploadCancel = func(_ int, key uint64, _ int) bool {
		if _, ok := s[key]; !ok {
			return false
		}
		*c = append(*c, key)
		return true
	}
	return m, s, c
}

// running feeds the writes ups and gives them their rows.
func running(m *Shell, s sending, ups ...client.Upload) {
	for _, u := range ups {
		if _, ok := s[u.Key]; !ok {
			s[u.Key] = 1
		}
	}
	feed(m, writes(ups...))
	pass(m, time.Second)
}

// cancelled is the end of write u that the user cancelled.
func cancelled(u client.Upload, err error, taken bool) client.UploadEnd {
	return client.UploadEnd{Upload: u, Err: err, Cancelled: true, Taken: taken}
}

// C1, C2 (B1, B5): the selected row under its message and alone, in colors and
// without, at 100 and 40 columns, one line never wider than the pane; its
// numbers change while it is selected and while its menu is open.
func TestUploadCancelSelected(t *testing.T) {
	long := "a-very-long-name-of-a-screenshot-from-the-other-day.png"
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		for _, w := range []int{100, 40} {
			for _, id := range []int64{adaMsg, 0} {
				m, s, _ := cancelShell(o, w, 30)
				running(m, s, write(5, long, 2_100_000, id))
				keys(m, "up")
				if id != 0 {
					keys(m, "k")
				}
				for range 3 {
					if selName(m) == long {
						break
					}
					keys(m, "j")
				}
				mark := m.glyphs().mark
				row := func() []string {
					var out []string
					for _, l := range strings.Split(plainScreen(m), "\n") {
						if i := strings.Index(l, mark+m.glyphs().up); i >= 0 {
							out = append(out, l[i:])
						}
					}
					return out
				}
				got := row()
				pw, _ := m.paneSize()
				if selName(m) != long || len(got) != 1 || sanitize.StringWidth(got[0]) > pw || !strings.Contains(got[0], "of 2.1 MB") {
					t.Fatalf("%+v width %d id %d: %q\n%s", o, w, id, got, plainScreen(m))
				}
				for _, menu := range []bool{false, true} {
					if menu {
						keys(m, "enter")
					}
					s[5] += 500_000
					pass(m, time.Second)
					want := sentWords(s[5], "2.1 MB")
					if menu != (m.msgMenu != nil) || !strings.Contains(plainScreen(m), want+" of 2.1 MB") {
						t.Errorf("width %d, menu %v: want %s:\n%s", w, menu, want, plainScreen(m))
					}
				}
			}
		}
	}
}

// C1, C11 (B1, B5): the selected row and its menu.
func TestUploadCancelGolden(t *testing.T) {
	for name, tc := range map[string]struct {
		w    int
		menu bool
	}{"selected 100": {100, false}, "selected 40": {40, false}, "menu": {100, true}} {
		t.Run(name, func(t *testing.T) {
			m, s, _ := cancelShell(Options{}, tc.w, 24)
			s[5] = 1_200_000
			running(m, s, write(5, "shot.png", 2_100_000, adaMsg))
			keys(m, "up", "k")
			if tc.menu {
				keys(m, "enter")
			}
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}

// C3 (B2): G, j, Esc and Up land on the row where it is the newest; with
// up_edits_last Up edits your last message; with a held divider Up goes to the
// first unread message.
func TestUploadCancelLanding(t *testing.T) {
	for _, k := range []string{"esc", "up"} {
		m, s, _ := cancelShell(Options{}, 100, 30)
		running(m, s, write(5, "a.png", 820, 0))
		keys(m, k)
		if selName(m) != "a.png" {
			t.Errorf("%s:\n%s", k, plainScreen(m))
		}
		keys(m, "g", "G")
		if selName(m) != "a.png" {
			t.Errorf("G after %s:\n%s", k, plainScreen(m))
		}
	}
	m, _, _ := delShell(Options{UpEditsLast: true}, 100, 30)
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	feed(m, writes(write(5, "a.png", 820, 0)))
	pass(m, time.Second)
	if got := statusBar(m); strings.Contains(got, "retry or discard") || m.outAttention() {
		t.Errorf("hint: %q", got)
	}
	if keys(m, "up"); !m.editing() {
		t.Errorf("Up:\n%s", plainScreen(m))
	}
	var now time.Time
	u, recs := unreadShell(t, 50, 16, 30, 0, &now)
	u.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	u.roomOf(u.cur).read = readState{}
	u.pv = paneView{ref: u.cur}
	feed(u, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[20].id), Count: 9}})
	a := write(5, "a.png", 820, 0)
	a.RoomID = u.cur.id
	feed(u, writes(a))
	now = now.Add(time.Second)
	feed(u, outTickMsg{})
	u.pv = paneView{ref: u.cur}
	feed(u, nil)
	if len(u.writeRows(u.cur)) != 1 || !u.pv.held {
		t.Fatalf("not held:\n%s", plainScreen(u))
	}
	keys(u, "up")
	if u.pv.sel.id != store.LogID(recs[21].id) {
		t.Errorf("sel %v:\n%s", u.pv.sel, plainScreen(u))
	}
}

// C3 (B2): unread messages known only after Esc take the selection from the
// row and close its menu; after a tap or j both stay.
func TestUploadCancelLateUnread(t *testing.T) {
	for _, how := range []string{"esc", "menu", "tap", "j"} {
		var now time.Time
		m, recs := unreadShell(t, 50, 16, 30, 0, &now)
		m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
		m.pv = paneView{ref: m.cur}
		m.roomOf(m.cur).read = readState{}
		a := write(5, "a.png", 820, 0)
		a.RoomID = m.cur.id
		feed(m, writes(a))
		now = now.Add(time.Second)
		feed(m, outTickMsg{})
		switch how {
		case "tap":
			tapText(t, m, "a.png")
		case "j":
			keys(m, "esc", "k", "j")
		default:
			keys(m, "esc")
		}
		if selName(m) != "a.png" {
			t.Fatalf("%s:\n%s", how, plainScreen(m))
		}
		if how == "menu" {
			keys(m, "enter")
		}
		feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[20].id), Count: 9}})
		moved := how == "esc" || how == "menu"
		if moved != (m.pv.sel.id == store.LogID(recs[21].id)) || moved == (selName(m) == "a.png") || moved && m.msgMenu != nil {
			t.Errorf("%s: sel %v:\n%s", how, m.pv.sel, plainScreen(m))
		}
	}
}

// C4 (B2): at the bottom the pane shows the row and follows new messages, with
// a message selected too, which stays in view; the row is no newer message.
func TestUploadCancelFollows(t *testing.T) {
	for _, sel := range []string{"row", "message"} {
		m, s, _ := cancelShell(Options{}, 100, 16)
		var recs []rec
		for i := range 30 {
			recs = append(recs, rec{id: at(4, 14, 26) + int64(i)*100_000, from: "bob", name: "Bob", text: "msg" + strconv.Itoa(i)})
		}
		v := viewOf(recs...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		keys(m, "up")
		running(m, s, write(5, "shot.png", 820, 0))
		if !m.pv.bottom || len(uploadsShown(m)) != 1 || strings.Contains(plainScreen(m), "newer") {
			t.Fatalf("%s: came:\n%s", sel, plainScreen(m))
		}
		if sel == "row" {
			keys(m, "j")
		}
		more := append(slices.Clone(recs), rec{id: at(4, 14, 26) + 100_000*31, from: "bob", name: "Bob", text: "and more"})
		v = viewOf(more...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		got := plainScreen(m)
		if !strings.Contains(got, "▶") || !strings.Contains(got, "and more") || strings.Contains(got, "newer") || !m.pv.bottom {
			t.Errorf("%s: bottom %v:\n%s", sel, m.pv.bottom, got)
		}
	}
}

// C5 (B2): scrolled up, a progress row that moves because its message comes
// into the view or leaves it moves the pane as the red row does.
func TestUploadCancelMovesScrolledUp(t *testing.T) {
	for _, k := range []int{25, 8, 0} {
		var got [2][]string
		for run := range 2 {
			m, s, _ := cancelShell(Options{}, 100, 16)
			var recs []rec
			for i := range 30 {
				recs = append(recs, rec{id: at(4, 14, 26) + int64(i)*100_000, from: "bob", name: "Bob", text: "msg" + strconv.Itoa(i)})
			}
			with, without := allView(recs), allView(slices.Delete(slices.Clone(recs), k, k+1))
			feed(m, serverMsg{0, without})
			u := write(5, "shot.png", 820, recs[k].id)
			if run == 0 {
				redShell(m, u)
			} else {
				running(m, s, u)
			}
			keys(m, "up", "g")
			for range 10 {
				keys(m, "j")
			}
			for _, v := range []client.RoomView{with, without} {
				feed(m, serverMsg{0, v})
				top, sel := tops(m)
				got[run] = append(got[run], top+" "+sel.id.String())
			}
		}
		if !slices.Equal(got[0], got[1]) {
			t.Errorf("message %d: %q, with a red row %q", k, got[1], got[0])
		}
	}
}

// C5 (B2): a progress row that is the pane's top row and moves, because its
// message leaves the view (it goes to the room's bottom) or comes (it goes up
// from there). Selected, it gives its place at the top to the row after it;
// with a row below it selected, that one keeps its screen row (keepSel). Both
// as with a red row.
func TestUploadCancelTopRowMoves(t *testing.T) {
	const k = 10 // the write's message
	for _, comes := range []bool{false, true} {
		for _, red := range []bool{false, true} {
			for _, below := range []int{0, 2} { // the selected row, from the top one
				name := fmt.Sprintf("comes %v, red %v, selected %d below", comes, red, below)
				m, s, recs := longShell(t, 16)
				with, without := viewOf(recs...), viewOf(slices.Delete(slices.Clone(recs), k, k+1)...)
				with.RoomID, without.RoomID = "general", "general"
				before, after, next := with, without, "msg11"
				ups := []client.Upload{write(5, "shot.png", 820, recs[k].id)}
				if comes {
					before, after, next = without, with, "other0.png"
					for o := range 20 { // the rows below it, at the bottom
						ups = append(ups, write(uint64(6+o), fmt.Sprintf("other%d.png", o), 820, 0))
					}
				}
				feed(m, serverMsg{0, before})
				if red {
					redShell(m, ups...)
				} else {
					running(m, s, ups...)
				}
				keys(m, "up", "g")
				w, n := m.paneSize()
				items := m.items()
				row := slices.IndexFunc(items, func(it item) bool { return it.uploadGoes() })
				c := m.layoutAround(w, row, n, 3*n)
				m.setTop(c, c.first[row])
				m.pv.sel, m.pv.bottom = items[row+below].key, false
				feed(m, nil)
				marked := func() int {
					return slices.IndexFunc(strings.Split(plainScreen(m), "\n"), func(r string) bool { return strings.Contains(r, "│ ▶ ") })
				}
				sel, at := m.pv.sel, marked()
				if got := shownRows(m)[0]; !strings.Contains(got, "shot.png") || m.pv.bottom || (at == 0) != (below == 0) {
					t.Fatalf("%s: top %q, selected on row %d:\n%s", name, got, at, plainScreen(m))
				}
				feed(m, serverMsg{0, after})
				if marked() != at || m.pv.bottom || (m.pv.sel == sel) != (below > 0) {
					t.Errorf("%s: on row %d, was %d:\n%s", name, marked(), at, plainScreen(m))
				}
				if got := shownRows(m)[0]; below == 0 && !strings.Contains(got, next) {
					t.Errorf("%s: top %q, want %s", name, got, next)
				}
			}
		}
	}
}

// C7 (B3): the selected row that ends well, or moves, gives the selection to
// the nearest row and closes its menu; a d within a second does nothing there
// where that row is an unsent message's, a red one or another upload's; on a
// message it asks.
func TestUploadCancelRowGoes(t *testing.T) {
	a, b := write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)
	for name, tc := range map[string]struct {
		below func(m *Shell, s sending)
		goes  serverMsg
		kept  func(m *Shell, c *cancels) bool
	}{
		"another upload": {
			func(m *Shell, s sending) { running(m, s, a, b) },
			writes(a),
			func(_ *Shell, c *cancels) bool { return len(*c) == 0 },
		},
		"a red row": {
			func(m *Shell, s sending) {
				feed(m, writeFailed(3, "general", "red.png", 0, errFull))
				running(m, s, b)
			},
			writes(),
			func(m *Shell, _ *cancels) bool { return len(m.failed) == 1 },
		},
		"an unsent row": {
			func(m *Shell, s sending) {
				feed(m, outboxOf(post(3, "not sent", client.Queued)))
				s[6] = 1
				feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{post(3, "not sent", client.Queued)}, Uploads: []client.Upload{b}, Last: 6}})
				pass(m, time.Second)
			},
			serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{post(3, "not sent", client.Queued)}, Last: 6}},
			func(m *Shell, _ *cancels) bool { return len(m.servers[0].outbox) == 1 },
		},
	} {
		for _, menu := range []bool{false, true} {
			m, s, c := cancelShell(Options{}, 100, 30)
			tc.below(m, s)
			keys(m, "up")
			for range 3 {
				if selName(m) != "b.png" {
					keys(m, "j")
				}
			}
			if selName(m) != "b.png" {
				t.Fatalf("%s: %s\n%s", name, selName(m), plainScreen(m))
			}
			past(m)
			if menu {
				keys(m, "enter")
			}
			feed(m, tc.goes)
			if m.msgMenu != nil || selName(m) == "b.png" || m.selItem() == nil {
				t.Fatalf("%s: menu %v, on %s:\n%s", name, m.msgMenu != nil, selName(m), plainScreen(m))
			}
			step(m, settleTime) // the closed menu's keys
			keys(m, "d")
			if !tc.kept(m, c) || m.confirm != nil {
				t.Errorf("%s menu %v: d acted:\n%s", name, menu, plainScreen(m))
			}
		}
	}
	// The row under its message ends: on the message d asks, any other key a no.
	m, s, _ := cancelShell(Options{}, 100, 30)
	m.servers[0].hasStatusKnown = true
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "edit"}}}})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}})
	running(m, s, write(5, "a.png", 820, adaMsg))
	keys(m, "up", "g", "j")
	past(m)
	feed(m, writes())
	if selName(m) == "a.png" || m.selItem() == nil {
		t.Fatalf("after the end: %s", selName(m))
	}
	keys(m, "g", "d")
	if askedText(m) != deleteAsk {
		t.Errorf("asked %q, bar %q:\n%s", askedText(m), noteText(m), plainScreen(m))
	}
	// The row moves as its message leaves the view: the nearest row, and the
	// menu closes.
	for _, menu := range []bool{false, true} {
		m, s, c := cancelShell(Options{}, 100, 30)
		running(m, s, write(5, "a.png", 820, adaMsg))
		keys(m, "up", "k")
		past(m)
		if selName(m) != "a.png" {
			t.Fatalf("on %s", selName(m))
		}
		if menu {
			keys(m, "enter")
		}
		v := viewOf(bobRec)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		if len(uploadsShown(m)) != 1 || m.pv.sel.id != store.LogID(bobRec.id) {
			t.Errorf("moved, menu %v: sel %v, not Bob's message:\n%s", menu, m.pv.sel, plainScreen(m))
		}
		step(m, settleTime)
		keys(m, "d")
		if m.msgMenu != nil || len(*c) != 0 {
			t.Errorf("moved: menu %v, cancels %v:\n%s", m.msgMenu != nil, *c, plainScreen(m))
		}
	}
}

// C8 (B3): the write fails with its row selected: the red row is selected, a
// d and the menu's Discard within a second leave it, one after discards it,
// and the progress row's menu closes.
func TestUploadCancelTurnsRed(t *testing.T) {
	u := write(5, "a.png", 820, 0)
	for _, menu := range []bool{false, true} {
		m, s, c := cancelShell(Options{}, 100, 30)
		running(m, s, u)
		keys(m, "up")
		past(m)
		if menu {
			keys(m, "enter")
		}
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: u, Err: errFull}))
		if m.msgMenu != nil || selName(m) != "red" {
			t.Fatalf("menu %v: on %s:\n%s", menu, selName(m), plainScreen(m))
		}
		step(m, settleTime)
		keys(m, "d")
		if len(m.failed) != 1 || len(*c) != 0 {
			t.Fatalf("d at once: %d red", len(m.failed))
		}
		keys(m, "enter", "d")
		if len(m.failed) != 1 || noteText(m) != "not discarded: choose it again" {
			t.Errorf("Discard at once: %d red, %q", len(m.failed), noteText(m))
		}
		past(m)
		keys(m, "d")
		if len(m.failed) != 0 {
			t.Errorf("d after: %d red", len(m.failed))
		}
	}
}

// C9 (B4): d cancels that write alone, once, in every state and in a room open
// to read, with no question and no message deleted; not within a second of the
// selection coming by itself or a question closing. The row then reads
// cancelling…, and a second d does nothing, also once the write has ended.
func TestUploadCancelKey(t *testing.T) {
	a, b := write(5, "a.png", 2_100_000, adaMsg), write(6, "b.png", 820, 0)
	for _, st := range []client.State{client.Live, client.Connecting, client.SigningIn} {
		m, s, c := cancelShell(Options{}, 100, 30)
		running(m, s, a, b)
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		keys(m, "up", "k", "k")
		if selName(m) != "a.png" {
			t.Fatalf("%v: %s\n%s", st, selName(m), plainScreen(m))
		}
		keys(m, "d")
		if !slices.Equal(*c, cancels{5}) || m.confirm != nil {
			t.Fatalf("%v: cancels %v, asked %q", st, *c, askedText(m))
		}
		if got := uploadsShown(m); len(got) != 2 || !strings.Contains(plainScreen(m), "▶ ↑ a.png  cancelling…") {
			t.Errorf("%v: %q\n%s", st, got, plainScreen(m))
		}
		past(m)
		keys(m, "d")
		delete(s, 5) // ended, its event still on its way
		keys(m, "d")
		if len(*c) != 1 || m.notice != nil && strings.Contains(noteText(m), "too late") {
			t.Errorf("%v: again %v, %q", st, *c, noteText(m))
		}
		if got := statusBar(m); strings.Contains(got, "delete") {
			t.Errorf("%q", got)
		}
	}
	// Within the second.
	m, s, c := cancelShell(Options{}, 100, 30)
	running(m, s, a)
	keys(m, "up", "k")
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	if keys(m, "d"); len(*c) != 0 {
		t.Error("cancelled right after the selection came")
	}
	past(m)
	m.closedAt = m.clock()
	if keys(m, "d"); len(*c) != 0 {
		t.Error("cancelled right after a question closed")
	}
	past(m)
	if keys(m, "d"); len(*c) != 1 {
		t.Error("not cancelled after the wait")
	}
	// Alt+d in the input selects the row and cancels nothing.
	m, s, c = cancelShell(Options{}, 100, 30)
	running(m, s, write(5, "a.png", 820, 0))
	past(m)
	feed(m, tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt})
	if selName(m) != "a.png" || len(*c) != 0 {
		t.Errorf("Alt+d: %s, %v", selName(m), *c)
	}
	// 40 columns and ASCII: the name is cut first.
	for _, o := range []Options{{}, {ASCII: true}} {
		m, s, _ = cancelShell(o, 40, 30)
		running(m, s, write(5, strings.Repeat("name", 20)+".png", 820, 0))
		keys(m, "up")
		keys(m, "d")
		if got := plainScreen(m); !strings.Contains(got, "  cancelling"+m.glyphs().ell) {
			t.Errorf("%+v:\n%s", o, got)
		}
		if rows := uploadsShown(m); len(rows) != 1 {
			t.Errorf("rows %q", rows)
		}
	}
	// A room open to read.
	r, _, _, _ := uploadReading(t)
	var got cancels
	r.uploadCancel = func(_ int, key uint64, _ int) bool { got = append(got, key); return true }
	r.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	x := write(5, "a.png", 820, 0)
	x.RoomID = r.cur.id
	feed(r, writes(x))
	pass(r, time.Second)
	keys(r, "esc")
	if selName(r) != "a.png" {
		t.Fatalf("open to read: %s\n%s", selName(r), plainScreen(r))
	}
	past(r)
	keys(r, "d")
	if !slices.Equal(got, cancels{5}) || r.confirm != nil {
		t.Errorf("open to read: %v, asked %q", got, askedText(r))
	}
}

// C10 (B4): a first d on the row of a write that has ended says so, and a
// failure's red row then comes, held as ever.
func TestUploadCancelTooLate(t *testing.T) {
	u := write(5, "a.png", 820, 0)
	m, s, c := cancelShell(Options{}, 100, 30)
	running(m, s, u)
	keys(m, "up")
	past(m)
	delete(s, 5)
	keys(m, "d")
	if noteText(m) != "too late to cancel: the upload has ended" || len(*c) != 0 {
		t.Fatalf("%q", noteText(m))
	}
	feed(m, uploadEnds(nil, client.UploadEnd{Upload: u, Err: errFull}))
	if len(m.failed) != 1 || selName(m) != "red" {
		t.Fatalf("%d red:\n%s", len(m.failed), plainScreen(m))
	}
	// The failure's event first: the red row stays.
	if keys(m, "d"); len(m.failed) != 1 {
		t.Error("d right after the failure discarded it")
	}
}

// C11, C12 (B5): the menu, a tap, its wait and its refusals; the copies, the
// name whole in a narrow pane.
func TestUploadCancelMenu(t *testing.T) {
	name := strings.Repeat("screen", 8) + ".png"
	m, s, c := cancelShell(Options{}, 100, 30)
	s[5] = 1_200_000
	running(m, s, write(5, name, 2_100_000, 0))
	tapText(t, m, "of 2.1 MB")
	if selName(m) != name || m.msgMenu != nil {
		t.Fatalf("a tap:\n%s", plainScreen(m))
	}
	past(m)
	tapText(t, m, "of 2.1 MB")
	if got := menuWords(m); !slices.Equal(got, []string{"Copy text", "Cancel upload"}) || !strings.Contains(plainScreen(m), "your upload") {
		t.Fatalf("menu %q:\n%s", got, plainScreen(m))
	}
	keys(m, "esc")
	// Just after it came by itself.
	keys(m, "enter")
	m.cameSel, m.cameAt = m.pv.sel, m.clock()
	keys(m, "d")
	if len(*c) != 0 || noteText(m) != "not cancelled: choose it again" {
		t.Errorf("%v, %q", *c, noteText(m))
	}
	for _, w := range []int{100, 40} {
		feed(m, tea.WindowSizeMsg{Width: w, Height: 30})
		want := name + "  1.2 of 2.1 MB"
		for _, k := range []string{"c", "y"} {
			past(m)
			if got := copied(t, keys(m, k)); got != want {
				t.Errorf("%d %s: %q", w, k, got)
			}
		}
		keys(m, "enter")
		past(m)
		if got := copied(t, keys(m, "c")); got != want {
			t.Errorf("%d menu: %q", w, got)
		}
	}
	past(m)
	keys(m, "enter", "d")
	if !slices.Equal(*c, cancels{5}) {
		t.Fatalf("Cancel upload: %v", *c)
	}
	keys(m, "enter", "d")
	if len(*c) != 1 || noteText(m) != "already cancelling" {
		t.Errorf("again: %v, %q", *c, noteText(m))
	}
	past(m)
	if got := copied(t, keys(m, "c")); got != name+"  cancelling…" {
		t.Errorf("copy while cancelling: %q", got)
	}
	r, _, _, _ := uploadReading(t)
	r.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	x := write(5, "a.png", 820, 0)
	x.RoomID = r.cur.id
	feed(r, writes(x))
	pass(r, time.Second)
	keys(r, "esc", "enter")
	if got := menuWords(r); !slices.Equal(got, []string{"Copy text", "Cancel upload"}) {
		t.Errorf("open to read: %q", got)
	}
}

// C13 (B6): the hint at 100 and 40 columns; every other key of the messages
// sends nothing, opens nothing and changes no message.
func TestUploadCancelOtherKeys(t *testing.T) {
	m, o := outShell(Options{}, 100, 30)
	s, c := sending{}, &cancels{}
	m.uploadSent = func(_ int, key uint64, _ int) (int64, bool) { n, ok := s[key]; return n, ok }
	m.uploadCancel = func(_ int, key uint64, _ int) bool { *c = append(*c, key); return true }
	running(m, s, write(5, "a.png", 820, 0))
	keys(m, "up")
	if got := statusBar(m); !strings.Contains(got, "Enter actions · d cancel") {
		t.Errorf("hint: %q", got)
	}
	// At 40 columns the mode and the server leave no room for a hint.
	feed(m, tea.WindowSizeMsg{Width: 40, Height: 30})
	if got := statusBar(m); strings.Contains(got, "d cancel") || sanitize.StringWidth(got) > 40 {
		t.Errorf("bar at 40: %q", got)
	}
	feed(m, tea.WindowSizeMsg{Width: 46, Height: 30})
	if got := statusBar(m); !strings.Contains(got, "Enter actions") {
		t.Errorf("hint at 46: %q", got)
	}
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	for _, k := range []string{"e", "r", "o", "v", "t", "+", "m", "p", "R"} {
		past(m)
		keys(m, k)
		if m.confirm != nil || m.msgMenu != nil || !m.selecting() || m.editing() || m.reply != nil ||
			len(o.posts)+len(o.cmds)+len(o.discards)+len(o.retries) != 0 || len(*c) != 0 || selName(m) != "a.png" || len(m.draft) != 0 {
			t.Fatalf("%s acted (%q):\n%s", k, noteText(m), plainScreen(m))
		}
	}
}

// C14, C15 (B7, B8): what a cancelled write's end says, and that no red row,
// no count and no card change come of it.
func TestUploadCancelEnds(t *testing.T) {
	u := write(5, "shot.png", 820, 0)
	refused := &safeget.RefusedError{Code: 413}
	for name, tc := range map[string]struct {
		end  client.UploadEnd
		want string
	}{
		"stopped":           {cancelled(u, context.Canceled, false), "shot.png cancelled"},
		"refused":           {cancelled(u, refused, true), "shot.png cancelled"},
		"unreadable":        {cancelled(u, safeget.ErrFileRead, false), "shot.png cancelled"},
		"no answer, partly": {cancelled(u, safeget.ErrNoAnswer, false), "shot.png cancelled"},
		"taken":             {cancelled(u, context.Canceled, true), "shot.png cancelled, but the server may have it already"},
		"taken, no answer":  {cancelled(u, safeget.ErrNoAnswer, true), "shot.png cancelled, but the server may have it already"},
		"sent":              {cancelled(u, nil, true), "shot.png was sent before the cancel"},
		"sent, partly":      {cancelled(u, nil, false), "shot.png was sent before the cancel"},
	} {
		m, s, _ := cancelShell(Options{}, 100, 30)
		running(m, s, u)
		keys(m, "up")
		past(m)
		keys(m, "d")
		feed(m, uploadEnds(nil, tc.end))
		if noteText(m) != tc.want || len(m.failed) != 0 || len(uploadsShown(m)) != 0 || strings.Contains(statusBar(m), "failed") {
			t.Errorf("%s: %q, %d red:\n%s", name, noteText(m), len(m.failed), plainScreen(m))
		}
	}
}

// C16 (B9): the words wait for a question, give way to a failure said at once,
// are the last cancel's, fit a narrow bar with the name cut first, and an
// editor's words wait for them.
func TestUploadCancelSaid(t *testing.T) {
	a, b := write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)
	m, _, _ := cancelShell(Options{}, 100, 30)
	feed(m, uploadEnds(nil, cancelled(a, context.Canceled, false), cancelled(b, context.Canceled, false)))
	if noteText(m) != "b.png cancelled" {
		t.Errorf("two: %q", noteText(m))
	}
	feed(m, uploadEnds(nil, client.UploadEnd{Upload: a, Err: errFull}, cancelled(b, context.Canceled, false)))
	if !strings.HasPrefix(noteText(m), "a.png was not sent") && len(m.failed) != 1 {
		t.Errorf("with a failure: %q", noteText(m))
	}
	// On screen, the failure is left to its row, and the cancel is said.
	if noteText(m) != "b.png cancelled" {
		t.Errorf("failure on screen: %q", noteText(m))
	}
	m, _, _ = cancelShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, uploadEnds(nil, client.UploadEnd{Upload: a, Err: errFull}, cancelled(b, context.Canceled, false)))
	if got := noteText(m); !strings.HasPrefix(got, "a.png was not sent") || strings.Contains(got, "cancel") {
		t.Errorf("failure said: %q", got)
	}
	// A question.
	m, _, _ = cancelShell(Options{}, 100, 30)
	m.ask(&confirmState{question: "sure? y/N", anyNo: true, no: func() tea.Cmd { return nil }})
	feed(m, uploadEnds(nil, cancelled(a, context.Canceled, false)))
	if strings.Contains(noteText(m), "cancelled") {
		t.Error("said over a question")
	}
	keys(m, "n")
	feed(m, nil)
	if noteText(m) != "a.png cancelled" || m.failSaid != m.notice {
		t.Errorf("after the question: %q", noteText(m))
	}
	// 40 columns, the keys on the input and on the messages, where d leaves
	// them: every form whole, the name cut first.
	long := write(5, strings.Repeat("long", 20)+".png", 820, 0)
	for _, tc := range []struct {
		end             client.UploadEnd
		input, messages string
	}{
		{cancelled(long, context.Canceled, false), "… cancelled", "… cancelled"},
		{cancelled(long, context.Canceled, true), "… cancelled; may be sent", "… cancelled; may be sent"},
		{cancelled(a, context.Canceled, true), "a.png cancelled; may be sent", "a.png cancelled; may be sent"},
		{cancelled(long, nil, true), "… was sent before the cancel", "… sent before the cancel"},
	} {
		for _, selecting := range []bool{false, true} {
			m, _, _ = cancelShell(Options{}, 40, 30)
			want := tc.input
			if selecting {
				want = tc.messages
				keys(m, "up")
			}
			feed(m, uploadEnds(nil, tc.end))
			bar := statusBar(m)
			if !strings.HasSuffix(strings.TrimRight(bar, " "), want) || m.selecting() != selecting {
				t.Errorf("40, selecting %v: %q, want %q", selecting, bar, want)
			}
		}
	}
	// Where the long words fit beside the cut name, they are said.
	m, _, _ = cancelShell(Options{}, 70, 30)
	feed(m, uploadEnds(nil, cancelled(long, context.Canceled, true)))
	if bar := statusBar(m); !strings.Contains(bar, "… cancelled, but the server may have it already") {
		t.Errorf("70: %q", bar)
	}
	// Ctrl+C's question closes with the last write, and the words are said.
	m, s, _ := cancelShell(Options{}, 100, 30)
	running(m, s, a)
	m.quit()
	if m.confirm == nil {
		t.Fatal("not asked")
	}
	feed(m, uploadEnds(nil, cancelled(a, context.Canceled, false)))
	feed(m, nil)
	if m.confirm != nil || noteText(m) != "a.png cancelled" {
		t.Errorf("quit question: %q, bar %q", askedText(m), noteText(m))
	}
	// With another write running it stays, and the words wait for its answer.
	m, s, _ = cancelShell(Options{}, 100, 30)
	running(m, s, a, b)
	m.quit()
	feed(m, writes(b), uploadEnds([]client.Upload{b}, cancelled(a, context.Canceled, false)))
	if askedText(m) != "quit and stop 1 upload? y/N" || noteText(m) != "" {
		t.Errorf("asked %q, bar %q", askedText(m), noteText(m))
	}
	keys(m, "n")
	feed(m, nil)
	if noteText(m) != "a.png cancelled" {
		t.Errorf("after the answer: %q", noteText(m))
	}
}

// C16 (B9; STANDARDS): over random names, wide runes among them, and widths
// from 40 columns, the bar with a cancel's end is never over-wide and the
// outcome's words are whole, in their long or their short form.
func TestUploadCancelSaidProperty(t *testing.T) {
	alphabet := []rune{'a', 'b', ' ', '-', '世', '界', '👀', 'é', '.'}
	ends := []struct {
		err         error
		taken       bool
		long, short string
	}{
		{context.Canceled, false, " cancelled", " cancelled"},
		{context.Canceled, true, " cancelled, but the server may have it already", " cancelled; may be sent"},
		{safeget.ErrNoAnswer, true, " cancelled, but the server may have it already", " cancelled; may be sent"},
		{nil, true, " was sent before the cancel", " sent before the cancel"},
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		var b strings.Builder
		for range r.IntN(80) {
			b.WriteRune(alphabet[r.IntN(len(alphabet))])
		}
		width, e, selecting := 40+r.IntN(101), ends[r.IntN(len(ends))], r.IntN(2) == 0
		m, _, _ := cancelShell(Options{}, width, 30)
		if selecting {
			keys(m, "up")
		}
		feed(m, uploadEnds(nil, cancelled(write(5, b.String(), 820, 0), e.err, e.taken)))
		bar := statusBar(m)
		if n := ansi.StringWidth(bar); n > width {
			t.Fatalf("%q at %d, selecting %v: %d cells: %q", b.String(), width, selecting, n, bar)
		}
		if !strings.Contains(bar, e.long) && !strings.Contains(bar, e.short) {
			t.Fatalf("%q at %d, selecting %v: words cut: %q", b.String(), width, selecting, bar)
		}
	}
}

// C20 (B3, B4, B7, B9): the selected row and its menu against its message
// coming, its room going, a sign-out, another user and quitting.
func TestUploadCancelStates(t *testing.T) {
	general := client.Room{ID: "general", Title: "general", Tracked: true}
	ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
	open := func(room string, menu, cancel bool, id int64) (*Shell, *cancels, client.Upload) {
		m, s, c := cancelShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general, ops}}})
		m.goTo(roomRef{0, room})
		feed(m, nil)
		u := write(5, "a.png", 820, id)
		u.RoomID = room
		running(m, s, u)
		keys(m, "esc")
		if selName(m) != "a.png" {
			t.Fatalf("%s: %s\n%s", room, selName(m), plainScreen(m))
		}
		past(m)
		if cancel {
			keys(m, "d")
		}
		if menu {
			keys(m, "enter")
		}
		return m, c, u
	}
	for _, menu := range []bool{false, true} {
		for _, cancel := range []bool{false, true} {
			name := "menu " + strconv.FormatBool(menu) + " cancel " + strconv.FormatBool(cancel)
			// The room goes: the view opens the next; it comes back with it.
			m, _, _ := open("ops", menu, cancel, 0)
			feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general}}})
			if m.msgMenu != nil || m.cur.id != "general" || len(uploadsShown(m)) != 0 {
				t.Errorf("%s: room gone:\n%s", name, plainScreen(m))
			}
			feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{general, ops}}})
			m.goTo(roomRef{0, "ops"})
			feed(m, nil)
			if len(uploadsShown(m)) != 1 || cancel != strings.Contains(plainScreen(m), "cancelling") {
				t.Errorf("%s: room back:\n%s", name, plainScreen(m))
			}
			// A sign-out that stops the writes: a failure, or cancelled.
			m, _, u := open("ops", menu, cancel, 0)
			end := client.UploadEnd{Upload: u, Err: context.Canceled, Cancelled: cancel}
			feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut, Reason: "denied"}}, uploadEnds(nil, end))
			if m.msgMenu != nil || cancel == (len(m.failed) == 1) {
				t.Errorf("%s: sign-out: menu %v, %d red", name, m.msgMenu != nil, len(m.failed))
			}
			if cancel && !strings.Contains(noteText(m), "a.png cancelled") {
				t.Errorf("%s: sign-out: %q", name, noteText(m))
			}
			// Another user signs in: the row goes, nothing is said.
			m, _, _ = open("ops", menu, cancel, 0)
			m.notice = nil
			m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: &client.Session{}}, SignInOutcome{User: &proto.User{UserID: "eve"}})
			feed(m, nil)
			if len(uploadsShown(m)) != 0 || strings.Contains(noteText(m), "a.png") || m.msgMenu != nil {
				t.Errorf("%s: another user: %q\n%s", name, noteText(m), plainScreen(m))
			}
			// The end was told before, behind a question: it is still said.
			if cancel && !menu {
				m, _, u = open("ops", menu, cancel, 0)
				m.ask(&confirmState{question: "sure? y/N", anyNo: true, no: func() tea.Cmd { return nil }})
				feed(m, uploadEnds(nil, cancelled(u, context.Canceled, false)))
				m.dropOtherUsers(0, Server{Address: m.servers[0].addr, Session: &client.Session{}}, SignInOutcome{User: &proto.User{UserID: "eve"}})
				if m.confirm != nil {
					keys(m, "n")
				}
				feed(m, nil)
				if noteText(m) != "a.png cancelled" {
					t.Errorf("%s: another user, the end told before: %q", name, noteText(m))
				}
			}
			// Quit: asked about; with a menu open it takes Ctrl+C.
			m, _, _ = open("ops", menu, cancel, 0)
			feed(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
			if got := askedText(m); got != "quit and stop 1 upload? y/N" {
				t.Errorf("%s: quit asked %q", name, got)
			}
		}
	}
	// Its message comes into the view: the row goes under it, cancelling… too,
	// and the menu closes. The nearest row is that one, in its new place: a d
	// at once does nothing there, one after a second does.
	for _, menu := range []bool{false, true} {
		for _, cancel := range []bool{false, true} {
			m, c, _ := open("general", menu, cancel, at(4, 14, 40))
			v := viewOf(adaRec, bobRec, rec{id: at(4, 14, 40), from: "ada", name: "Ada", text: "the file"})
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			rows := uploadsShown(m)
			if len(rows) != 1 || cancel != strings.Contains(rows[0], "a.png  cancelling…") ||
				m.pv.sel.id != store.LogID(at(4, 14, 40)) || selName(m) != "a.png" || m.msgMenu != nil {
				t.Errorf("message came, menu %v cancel %v: sel %v, rows %q:\n%s", menu, cancel, m.pv.sel, rows, plainScreen(m))
			}
			step(m, settleTime) // the closed menu's keys
			keys(m, "d")
			if want := b2i(cancel); len(*c) != want || m.confirm != nil {
				t.Errorf("message came, menu %v cancel %v: d at once: cancels %v, asked %q", menu, cancel, *c, askedText(m))
			}
			past(m)
			keys(m, "d")
			if len(*c) != 1 || m.confirm != nil {
				t.Errorf("message came, menu %v cancel %v: d later: cancels %v, asked %q", menu, cancel, *c, askedText(m))
			}
		}
	}
}

// C30 (B11): a new user ID in the session, by a reconnect and by a rename:
// the row stays, d cancels, an open menu closes.
func TestUploadCancelNewUserID(t *testing.T) {
	for name, ev := range map[string]serverMsg{
		"reconnect": {0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}},
		"rename":    {0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}},
	} {
		for _, menu := range []bool{false, true} {
			m, s, c := cancelShell(Options{}, 100, 30)
			running(m, s, write(5, "a.png", 820, 0))
			keys(m, "up")
			past(m)
			if menu {
				keys(m, "enter")
			}
			feed(m, ev)
			if m.msgMenu != nil || len(uploadsShown(m)) != 1 {
				t.Errorf("%s: menu %v:\n%s", name, m.msgMenu != nil, plainScreen(m))
			}
			past(m)
			if selName(m) != "a.png" {
				keys(m, "G")
			}
			keys(m, "d")
			if !slices.Equal(*c, cancels{5}) {
				t.Errorf("%s: cancels %v:\n%s", name, *c, plainScreen(m))
			}
		}
	}
}

// C21 (B9, S-M11): a hostile file name is sanitized in the selected row, the
// menu, the copy and each of the bar's words, the marker after it drawn.
func TestUploadCancelHostile(t *testing.T) {
	screens := func(bad string) []string {
		var out []string
		draw := func(m *Shell, want string) {
			got := screen(m)
			if !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		name := bad + "END"
		m, s, _ := cancelShell(Options{}, 200, 30)
		running(m, s, write(5, name, 820, 0))
		keys(m, "up")
		draw(m, "END  1 of 820 B")
		past(m)
		keys(m, "enter")
		draw(m, "your upload")
		text := copied(t, keys(m, "c"))
		if !strings.Contains(text, "END  1 of 820 B") || strings.ContainsAny(text, "\x1b\n\r\u202e") {
			t.Errorf("copy %q", text)
		}
		past(m)
		keys(m, "d")
		draw(m, "END  cancelling")
		u := write(5, name, 820, 0)
		for _, end := range []client.UploadEnd{
			cancelled(u, context.Canceled, false), cancelled(u, context.Canceled, true),
			cancelled(u, nil, true), cancelled(u, errors.New("x"), false),
		} {
			m.notice = nil
			feed(m, uploadEnds(nil, end))
			draw(m, "END ")
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}
