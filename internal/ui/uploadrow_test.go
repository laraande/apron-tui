package ui

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The upload's row (slice M4.2a6, docs/briefs/M4.2a6.md).

// sending is the bytes the test's writes have sent, by key.
type sending map[uint64]int64

// rowShell is outShell with the writes' bytes as the test says them: #general
// holds ada's and bob's messages, and is in view.
func rowShell(o Options, w, h int) (*Shell, sending) {
	m, _ := outShell(o, w, h)
	s := sending{}
	m.uploadSent = func(_ int, key uint64, _ int) (int64, bool) {
		n, ok := s[key]
		return n, ok
	}
	return m, s
}

var (
	adaMsg = at(4, 14, 21)
	bobMsg = at(4, 14, 25)
)

// write is a write of #general's message id (0: none the room has), of a
// file of size bytes named name.
func write(key uint64, name string, size, id int64) client.Upload {
	u := client.Upload{Key: key, RoomID: "general", Name: name, Size: size}
	if id != 0 {
		u.MessageID = strconv.FormatInt(id, 10)
	}
	return u
}

// writes is an OutboxChanged that lists u as running.
func writes(u ...client.Upload) serverMsg {
	return serverMsg{0, client.OutboxChanged{Uploads: u}}
}

// pass moves the clock by d and redraws, as outTick's message does.
func pass(m *Shell, d time.Duration) {
	step(m, d)
	feed(m, outTickMsg{})
}

// shownRows are the pane's rows in view, trimmed at the right.
func shownRows(m *Shell) []string {
	w, n := m.paneSize()
	out := paneText(m, w, n)
	for k := range out {
		out[k] = strings.TrimRight(out[k], " ")
	}
	return out
}

// uploadsShown are the writes' rows in view.
func uploadsShown(m *Shell) []string {
	var out []string
	for _, l := range shownRows(m) {
		if s := strings.TrimSpace(l); strings.HasPrefix(s, "↑ ") || strings.HasPrefix(s, "^ ") {
			out = append(out, l)
		}
	}
	return out
}

// tops is the pane's top row and the selection.
func tops(m *Shell) (string, itemKey) {
	return shownRows(m)[0], m.pv.sel
}

// C1 (B1): the sent part in the total's unit, rounded down.
func TestUploadRowWords(t *testing.T) {
	for _, tc := range []struct {
		sent, size int64
		want       string
	}{
		{0, 820, "0 of 820 B"},
		{120, 820, "120 of 820 B"},
		{819, 820, "819 of 820 B"},
		{0, 14_000, "0 of 14 KB"},
		{8_999, 14_000, "8 of 14 KB"},
		{13_999, 14_000, "13 of 14 KB"},
		{0, 2_100_000, "0.0 of 2.1 MB"},
		{1_299_999, 2_100_000, "1.2 of 2.1 MB"},
		{2_099_999, 2_100_000, "2.0 of 2.1 MB"},
		{0, 1_200_000_000, "0.0 of 1.2 GB"},
		{199_999_999, 1_200_000_000, "0.1 of 1.2 GB"},
		{1_199_999_999, 1_200_000_000, "1.1 of 1.2 GB"},
		{999_000, 999_999, "0.9 of 1.0 MB"},
		{1_500_000_000_000, 2_000_000_000_000, "1.5 of 2.0 TB"},
	} {
		m := &Shell{}
		if got := m.uploadWords(&upWrite{Upload: client.Upload{Size: tc.size}, sent: tc.sent}, false); got != tc.want {
			t.Errorf("%d of %d: %q, want %q", tc.sent, tc.size, got, tc.want)
		}
	}
}

// C2 (B2): with all bytes out, and for an empty file, the waiting words.
func TestUploadRowWaiting(t *testing.T) {
	for name, tc := range map[string]struct {
		o          Options
		sent, size int64
		want       string
	}{
		"all out": {Options{}, 2_100_000, 2_100_000, "  ↑ shot.png  2.1 MB, waiting for the server…"},
		"empty":   {Options{}, 0, 0, "  ↑ shot.png  0 B, waiting for the server…"},
		"ascii":   {Options{ASCII: true}, 820, 820, "  ^ shot.png  820 B, waiting for the server..."},
	} {
		m, s := rowShell(tc.o, 100, 30)
		s[5] = tc.sent
		feed(m, writes(write(5, "shot.png", tc.size, 0)))
		pass(m, time.Second)
		if got := uploadsShown(m); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// C3 (B1 to B3): the name is cut, never the numbers, the short words come,
// and the row is one line, never wider than the pane.
func TestUploadRowNarrow(t *testing.T) {
	long := "a-very-long-name-of-a-screenshot-from-the-other-day-at-noon.png"
	row := func(o Options, width int, sent int64) string {
		m := &Shell{opts: o}
		l := m.uploadRowLine(&upWrite{Upload: client.Upload{Name: long, Size: 2_100_000}, sent: sent}, width).fit(width)
		if l.width() != width {
			t.Fatalf("width %d: %d cells", width, l.width())
		}
		var b strings.Builder
		for _, s := range l {
			b.WriteString(s.text.String())
		}
		return strings.TrimRight(b.String(), " ")
	}
	for _, tc := range []struct {
		width int
		sent  int64
		want  string
	}{
		{100, 2_100_000, "  ↑ " + long + "  2.1 MB, waiting for the server…"},
		{40, 1_200_000, "  ↑ a-very-long-name-of-…  1.2 of 2.1 MB"},
		// 8 cells left for the name with the long words: they stay. 7: not.
		{45, 2_100_000, "  ↑ a-very-…  2.1 MB, waiting for the server…"},
		{44, 2_100_000, "  ↑ a-very-long-name-of-a…  2.1 MB, waiting…"},
		// 4 cells left with the short words: the name is cut; 3: the line.
		{26, 2_100_000, "  ↑ a-v…  2.1 MB, waiting…"},
		{25, 2_100_000, "  ↑ a-very-long-name-of-…"},
		{23, 1_200_000, "  ↑ a-v…  1.2 of 2.1 MB"},
		{22, 1_200_000, "  ↑ a-very-long-name-…"},
	} {
		if got := row(Options{}, tc.width, tc.sent); got != tc.want {
			t.Errorf("%d: %q, want %q", tc.width, got, tc.want)
		}
	}
	for w := 1; w <= 120; w++ {
		for _, sent := range []int64{0, 2_100_000} {
			if w < 6 {
				continue
			}
			got := row(Options{ASCII: true}, w, sent)
			if i := strings.IndexFunc(got, func(r rune) bool { return r > 126 }); i >= 0 {
				t.Errorf("ASCII at %d: %q", w, got)
			}
		}
	}
}

// B3 (STANDARDS): over random names, wide runes among them, and widths, the
// row is never wider than the pane, and the numbers are whole while 4 cells
// are left for the name.
func TestUploadRowLineProperty(t *testing.T) {
	alphabet := []rune{'a', 'b', ' ', '-', '世', '界', '👀', 'é', '.'}
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var b strings.Builder
		for range r.IntN(80) {
			b.WriteRune(alphabet[r.IntN(len(alphabet))])
		}
		size := r.Int64N(3_000_000)
		w := &upWrite{Upload: client.Upload{Name: b.String(), Size: size}, sent: r.Int64N(size + 1),
			cancelled: r.IntN(4) == 0} // M4.2a3, B4: `cancelling…`
		width := 1 + r.IntN(100)
		m := &Shell{}
		l := m.uploadRowLine(w, width)
		if got := l.fit(width).width(); got != width {
			t.Fatalf("%q at %d: %d cells", b.String(), width, got)
		}
		if l.width() > width && width >= 2 {
			t.Fatalf("%q at %d: %d cells before the fit", b.String(), width, l.width())
		}
		short, long := m.uploadWords(w, true), m.uploadWords(w, false)
		got := l[1].text.String()
		if width >= 2+2+4+2+sanitize.StringWidth(short) && !strings.HasSuffix(got, short) && !strings.HasSuffix(got, long) {
			t.Fatalf("%q at %d: numbers cut: %q", b.String(), width, got)
		}
	}
}

// C3, C6 (B1 to B5): the pane at 100 and 40 columns and in ASCII, with a row
// under a message and two at the bottom.
func TestUploadRowGolden(t *testing.T) {
	long := "a-very-long-name-of-a-screenshot-from-the-other-day-at-noon.png"
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
	}{
		{"full100", Options{}, 100, 20},
		{"narrow40", Options{}, 40, 24},
		{"ascii", Options{ASCII: true, NoColor: true}, 72, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s := rowShell(tc.o, tc.w, tc.h)
			s[5], s[6], s[7] = 1_200_000, 2_100_000, 8_000
			feed(m, writes(write(5, "shot.png", 2_100_000, adaMsg), write(6, long, 2_100_000, 0),
				write(7, "notes.txt", 14_000, 0)))
			pass(m, time.Second)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C4 (B4, B11): no row before a second; with the redraw after it, also when
// the room is viewed only later, with numbers read at the switch.
func TestUploadRowAfterASecond(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 100
	feed(m, writes(write(5, "shot.png", 820, 0)))
	pass(m, 999*time.Millisecond)
	if got := uploadsShown(m); len(got) != 0 {
		t.Fatalf("before the second: %q", got)
	}
	feed(m, uploadEnds(nil))
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 0 {
		t.Errorf("a quick upload: %q", got)
	}

	// Viewed only later: the numbers are those at the switch.
	m, s = rowShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	feed(m, writes(write(5, "shot.png", 820, 0)))
	s[5] = 100
	pass(m, 3*time.Second)
	s[5] = 500
	keys(m, "ctrl+p")
	if got := uploadsShown(m); m.cur.id != "general" || !slices.Equal(got, []string{"  ↑ shot.png  500 of 820 B"}) {
		t.Fatalf("at the switch, in %q: %q", m.cur.id, got)
	}
	// Left and returned to: read again where a second old, not before.
	keys(m, "ctrl+n")
	s[5] = 600
	keys(m, "ctrl+p")
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ shot.png  500 of 820 B"}) {
		t.Errorf("back within the second: %q", got)
	}
	keys(m, "ctrl+n")
	pass(m, 2*time.Second)
	keys(m, "ctrl+p")
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ shot.png  600 of 820 B"}) {
		t.Errorf("back after two seconds: %q", got)
	}
}

// C5 (B4, B11): between two reads, keys, resizes and events change no number,
// and the pane is not built again for the row.
func TestUploadRowSteady(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 100
	feed(m, writes(write(5, "shot.png", 820, 0)))
	pass(m, time.Second)
	want := []string{"  ↑ shot.png  100 of 820 B"}
	if got := uploadsShown(m); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	rev := m.panes[m.cur].rev
	s[5] = 700
	step(m, 900*time.Millisecond)
	keys(m, "up", "j", "k", "esc", "i", "a", "backspace")
	feed(m, tea.WindowSizeMsg{Width: 90, Height: 28}, writes(write(5, "shot.png", 820, 0)), outTickMsg{})
	if got := uploadsShown(m); !slices.Equal(got, want) || m.panes[m.cur].rev != rev {
		t.Errorf("within the second: %q, built %d times more", got, m.panes[m.cur].rev-rev)
	}
	step(m, 100*time.Millisecond)
	keys(m, "a")
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ shot.png  700 of 820 B"}) {
		t.Errorf("after the second: %q", got)
	}
}

// C6 (B5): under its loaded message, after the card and reactions, under a
// deleted one; else at the bottom among the unsent in the order sent; it
// moves as the message comes and goes.
func TestUploadRowPlace(t *testing.T) {
	m, s := rowShell(Options{}, 100, 40)
	card := rec{id: at(4, 14, 26), from: "ada", name: "Ada", reactions: map[string][]string{"bob": {"👍"}},
		extra: map[string]any{"body": map[string]any{"text": "a file", "embeds": []any{map[string]any{"embed_id": "e0", "kind": "upload", "title": "shot.png"}}}}}
	gone := rec{id: at(4, 14, 27), from: "ada", name: "Ada", extra: map[string]any{"deleted": true}}
	view := func(recs ...rec) {
		v := viewOf(recs...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
	}
	view(card, gone)
	s[5], s[6], s[7] = 1, 2, 3
	feed(m, outboxOf(post(8, "not sent yet", client.Queued)))
	ev := outboxOf(post(8, "not sent yet", client.Queued)).ev.(client.OutboxChanged)
	ev.Uploads = []client.Upload{
		write(5, "card.png", 820, card.id), write(6, "gone.png", 820, gone.id), write(9, "later.png", 820, at(4, 15, 0)),
		write(7, "none.png", 820, 0),
	}
	feed(m, serverMsg{0, ev})
	s[9] = 4
	pass(m, time.Second)
	rows := strings.Join(shownRows(m), "\n")
	order := []string{"▤ shot.png", "👍", "↑ card.png", "message deleted", "↑ gone.png", "↑ none.png", "not sent yet", "↑ later.png"}
	last := -1
	for _, part := range order {
		at := strings.Index(rows, part)
		if at <= last {
			t.Fatalf("%q out of place:\n%s", part, rows)
		}
		last = at
	}
	lines := shownRows(m)
	for k, l := range lines {
		switch {
		case strings.Contains(l, "↑ card.png"), strings.Contains(l, "↑ gone.png"):
			if lines[k-1] == "" {
				t.Errorf("a blank row above %q:\n%s", l, rows)
			}
		case strings.Contains(l, "↑ none.png"), strings.Contains(l, "↑ later.png"):
			if lines[k-1] != "" {
				t.Errorf("no blank row above %q:\n%s", l, rows)
			}
		}
	}
	// The message comes into the view, and leaves it.
	later := rec{id: at(4, 15, 0), from: "ada", name: "Ada", text: "here it is"}
	view(card, gone, later)
	rows = strings.Join(shownRows(m), "\n")
	if strings.Index(rows, "here it is") > strings.Index(rows, "↑ later.png") || strings.Index(rows, "↑ later.png") > strings.Index(rows, "not sent yet") {
		t.Errorf("the message came:\n%s", rows)
	}
	view(gone)
	rows = strings.Join(shownRows(m), "\n")
	if strings.Index(rows, "↑ card.png") < strings.Index(rows, "↑ gone.png") {
		t.Errorf("the message left:\n%s", rows)
	}
}

// C7 (B5, B10): two writes have a row each, and one's end takes its own.
func TestUploadRowsTwo(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5], s[6] = 1, 2
	a, b := write(5, "a.png", 820, adaMsg), write(6, "b.png", 820, 0)
	feed(m, writes(a, b))
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 2 {
		t.Fatalf("%q", got)
	}
	feed(m, writes(b))
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ b.png  2 of 820 B"}) {
		t.Errorf("after a's end: %q", got)
	}
}

// C8 (B6): only the pane of the room sent to; a closed or gone one shows it
// nowhere; a room back has it again.
func TestUploadRowRooms(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 1
	listed := func(rooms ...client.Room) {
		feed(m, serverMsg{0, client.RoomsListed{Joined: rooms}})
	}
	general := client.Room{ID: "general", Title: "general", Tracked: true}
	ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
	thread := client.Room{ID: "t1", Title: "plans", Parent: "general", Tracked: true}
	listed(general, ops, thread)
	u := write(5, "shot.png", 820, 0)
	u.RoomID = "t1"
	feed(m, writes(u))
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 0 {
		t.Errorf("the thread's write in #general: %q", got)
	}
	m.goTo(roomRef{0, "t1"})
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 1 {
		t.Fatalf("in the thread:\n%s", plainScreen(m))
	}
	listed(general, ops)
	pass(m, time.Second)
	for _, id := range []string{"general", "ops"} {
		m.goTo(roomRef{0, id})
		pass(m, time.Second)
		if got := uploadsShown(m); len(got) != 0 {
			t.Errorf("thread gone, in %s: %q", id, got)
		}
	}
	listed(general, ops, thread)
	m.goTo(roomRef{0, "t1"})
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 1 {
		t.Errorf("the room back:\n%s", plainScreen(m))
	}

	// Without a room: the server's first, and nothing while it has none.
	m, s = rowShell(Options{}, 100, 30)
	s[5] = 1
	u.RoomID = ""
	feed(m, writes(u))
	first, _ := m.firstRoom(0)
	m.goTo(first)
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 1 {
		t.Errorf("first %+v, cur %+v: %q", first, m.cur, got)
	}
	m.goTo(roomRef{0, "ops"})
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 0 || first.id == "ops" {
		t.Errorf("not the first room %q: %q", first.id, got)
	}
	servers, ev := twoServers()
	m = NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	feed(m, writes(u))
	pass(m, time.Second)
	if strings.Contains(plainScreen(m), "shot.png") {
		t.Errorf("no room yet:\n%s", plainScreen(m))
	}
}

// C8 (B6): a room that is open to read shows it, and closed shows it nowhere.
func TestUploadRowOpenRoom(t *testing.T) {
	m, _, _, _ := uploadReading(t)
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	open := m.cur
	u := write(5, "shot.png", 820, 0)
	u.RoomID = open.id
	feed(m, writes(u))
	pass(m, time.Second)
	if got := uploadsShown(m); !m.reading() || len(got) != 1 {
		t.Fatalf("open %v:\n%s", m.reading(), plainScreen(m))
	}
	m.goTo(roomRef{0, "general"})
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 0 || m.peek != nil {
		t.Errorf("closed, peek %v: %q", m.peek != nil, got)
	}
}

// C8 (B6): a room still loading draws the row, not `loading…`.
func TestUploadRowLoading(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.RoomView{RoomID: "ops", Mode: store.Loading}})
	m.goTo(roomRef{0, "ops"})
	feed(m, nil)
	if !strings.Contains(plainScreen(m), "loading…") {
		t.Fatalf("no loading:\n%s", plainScreen(m))
	}
	s[5] = 1
	u := write(5, "shot.png", 820, 0)
	u.RoomID = "ops"
	feed(m, writes(u))
	pass(m, 500*time.Millisecond)
	if !strings.Contains(plainScreen(m), "loading…") {
		t.Errorf("within the second:\n%s", plainScreen(m))
	}
	pass(m, 500*time.Millisecond)
	if got := plainScreen(m); strings.Contains(got, "loading…") || !strings.Contains(got, "↑ shot.png") {
		t.Errorf("after it:\n%s", got)
	}
}

// outside is the screen but the pane: the sidebar and the lines under it.
func outside(m *Shell) string {
	lines := strings.Split(plainScreen(m), "\n")
	_, n := m.paneSize()
	var out []string
	for k, l := range lines {
		if k < n {
			side, _, _ := strings.Cut(l, "│")
			out = append(out, side)
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// C9 (B7): the sidebar and the status bar are as without.
func TestUploadRowCountsNothing(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	before := outside(m)
	s[5] = 1
	feed(m, writes(write(5, "shot.png", 820, 0)))
	pass(m, time.Second)
	if got := outside(m); got != before || len(uploadsShown(m)) != 1 {
		t.Errorf("changed:\n%s\nwas\n%s", got, before)
	}
}

// M4.2a3, B1: the selection stops on the row, under its message and at the
// bottom (M4.2a6's B8 passed it); it has the mark, and a tap selects it.
func TestUploadRowSelected(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5], s[6] = 1, 2
	feed(m, writes(write(5, "a.png", 820, adaMsg), write(6, "b.png", 820, 0)))
	pass(m, time.Second)
	keys(m, "up")
	for _, step := range []struct{ key, want string }{
		{"", "b.png"}, {"k", "bob"}, {"k", "a.png"}, {"k", "ada"}, {"k", "ada"},
		{"j", "a.png"}, {"j", "bob"}, {"j", "b.png"}, {"j", "b.png"}, {"g", "ada"}, {"G", "b.png"},
	} {
		if step.key != "" {
			keys(m, step.key)
		}
		if got := selName(m); got != step.want {
			t.Fatalf("after %q: %s, want %s:\n%s", step.key, got, step.want, plainScreen(m))
		}
	}
	if got := markedRows(m); !slices.Equal(got, []string{"▶ ↑ b.png  2 of 820 B"}) {
		t.Errorf("marked %q:\n%s", got, plainScreen(m))
	}
	keys(m, "g")
	w, n := m.paneSize()
	c, top, pad, _ := m.paneWindow(w, n)
	feed(m, tapAt(40, pad+rowOfWrite(m, c, top))...)
	if got := selName(m); got != "a.png" || m.msgMenu != nil {
		t.Errorf("a tap selected %s:\n%s", got, plainScreen(m))
	}
}

// selName names the selected item: a write's file, else its sender.
func selName(m *Shell) string {
	it := m.selItem()
	switch {
	case it == nil:
		return ""
	case it.write != nil:
		return it.write.Name
	case it.lost != nil:
		return "red"
	case it.out != nil:
		return "out"
	}
	return it.userID
}

// markedRows are the screen's rows with the selection mark, from the mark.
func markedRows(m *Shell) []string {
	var out []string
	for _, l := range strings.Split(plainScreen(m), "\n") {
		if i := strings.Index(l, "▶ "); i >= 0 {
			out = append(out, strings.TrimRight(l[i:], " "))
		}
	}
	return out
}

// redShell makes m hold a red row where each of ups would have its progress
// row: M4.2a3's B2 moves the pane by the red row's rules.
func redShell(m *Shell, ups ...client.Upload) {
	var ends []client.UploadEnd
	for _, u := range ups {
		ends = append(ends, client.UploadEnd{Upload: u, Err: errors.New("x")}) // one line
	}
	feed(m, uploadEnds(nil, ends...))
}

// rowOfPart is the first row of part pt at or after top, from top.
func rowOfPart(c *paneLayout, top int, pt part) int {
	for r := top; r < len(c.rows); r++ {
		if c.rows[r].part == pt {
			return r - top
		}
	}
	return -1
}

// rowOfWrite is the first row of a running write at or after top, from top.
func rowOfWrite(m *Shell, c *paneLayout, top int) int {
	items := m.items()
	for r := top; r < len(c.rows); r++ {
		if k := c.rows[r].item; k >= 0 && items[k].write != nil {
			return r - top
		}
	}
	return -1
}

// C11 (B8), M4.2a3's B2: a room that holds nothing but the row draws it,
// entering selects it, and no key but d and its menu's acts on it.
func TestUploadRowAlone(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	s[5] = 1
	u := write(5, "shot.png", 820, 0)
	u.RoomID = "ops"
	feed(m, writes(u))
	pass(m, time.Second)
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ shot.png  1 of 820 B"}) {
		t.Fatalf("%q\n%s", got, plainScreen(m))
	}
	keys(m, "up")
	if !m.selecting() || selName(m) != "shot.png" || len(markedRows(m)) != 1 {
		t.Fatalf("mode %v:\n%s", m.top(), plainScreen(m))
	}
	for _, k := range []string{"k", "j", "g", "G", "e", "r", "o", "v", "t", "+", "m", "R"} {
		keys(m, k)
		if m.confirm != nil || m.msgMenu != nil || !m.selecting() || m.editing() || m.reply != nil || len(uploadsShown(m)) != 1 {
			t.Fatalf("%s acted:\n%s", k, plainScreen(m))
		}
	}
}

// longShell is rowShell with a #general of many messages, scrolled up in
// selection mode. A write of key 5 is of message 2, one of 6 of no message.
func longShell(t *testing.T, h int) (*Shell, sending, []rec) {
	t.Helper()
	m, s := rowShell(Options{}, 100, h)
	var recs []rec
	for i := range 30 {
		recs = append(recs, rec{id: at(4, 14, 26) + int64(i), from: "ada", name: "Ada", text: fmt.Sprint("msg", i)})
	}
	v := viewOf(recs...)
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	s[5], s[6] = 1, 2
	return m, s, recs
}

// C12 (B9): scrolled up, the row's coming, change and end keep the top row and
// the selection, below the view, in it, above it and as its top row, and the
// newer row does not count it.
func TestUploadRowScrolledUp(t *testing.T) {
	for _, at := range []struct {
		name string
		msg  int // the write's message; -1 for none, at the bottom
	}{{"below", 25}, {"in the view", 4}, {"above", 0}, {"bottom", -1}} {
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
		top, sel := tops(m)
		if m.pv.bottom {
			t.Fatalf("%s: at the bottom", at.name)
		}
		var id int64
		if at.msg >= 0 {
			id = recs[at.msg].id
		}
		check := func(when string) {
			t.Helper()
			gotTop, gotSel := tops(m)
			if gotTop != top || gotSel != sel || strings.Contains(plainScreen(m), "newer") {
				t.Errorf("%s, %s: top %q want %q, sel %v\n%s", at.name, when, gotTop, top, gotSel != sel, plainScreen(m))
			}
		}
		feed(m, writes(write(5, "shot.png", 2_100_000, id)))
		pass(m, time.Second)
		check("came")
		s[5] = 1_500_000
		pass(m, time.Second)
		check("changed")
		feed(m, writes())
		check("ended")
	}
}

// C12 (B9): the top row is the row itself: the next that stays takes its
// place, also where the row above it, of a second write, goes with it.
func TestUploadRowTopGoes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		n     int // the writes under msg3; the last one is the top row
		stay  []uint64
		want  string
		under int // the message they are of
	}{
		{"one", 1, nil, "▏ msg4", 3},
		{"two, both end", 2, nil, "▏ msg4", 3},
		{"two, the top one ends", 2, []uint64{5}, "", 3},
		{"three, all end", 3, nil, "▏ msg4", 3},
		{"three, the first stays", 3, []uint64{5}, "", 3},
	} {
		m, _, recs := longShell(t, 16)
		m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
		var all, left []client.Upload
		for k := range tc.n {
			u := write(5+uint64(k), "shot.png", 2_100_000, recs[tc.under].id)
			all = append(all, u)
			if slices.Contains(tc.stay, u.Key) {
				left = append(left, u)
			}
		}
		feed(m, writes(all...))
		pass(m, time.Second)
		keys(m, "up", "g")
		w, n := m.paneSize()
		c := m.viewLayout(w, n)
		m.setTop(c, rowOfWrite(m, c, 0)+tc.n-1)
		m.pv.sel = itemKey{store.LogID(recs[5].id), 0, 0}
		feed(m, nil)
		rows := shownRows(m)
		if !strings.Contains(rows[0], "↑ ") || strings.Contains(rows[1], "↑ ") {
			t.Fatalf("%s: the top row:\n%s", tc.name, strings.Join(rows, "\n"))
		}
		next := rows[1] // the blank row over msg4's header, while a write stays
		feed(m, writes(left...))
		want := tc.want
		if len(left) > 0 {
			want = next
		}
		// With no write left msg4 loses the header the row gave it.
		if got := shownRows(m)[0]; got != want {
			t.Errorf("%s: top %q, want %q:\n%s", tc.name, got, want, plainScreen(m))
		}
	}
}

// C12 (B9): scrolled up by one row, the row's end leaves the pane at the
// bottom; at the bottom the pane shows it and follows.
func TestUploadRowAtBottom(t *testing.T) {
	m, _, _ := longShell(t, 16)
	keys(m, "up")
	feed(m, writes(write(5, "shot.png", 2_100_000, 0)))
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 1 || !m.pv.bottom {
		t.Fatalf("bottom %v:\n%s", m.pv.bottom, plainScreen(m))
	}
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	m.setTop(c, len(c.rows)-n-1)
	m.pv.bottom = false
	feed(m, writes())
	c = m.viewLayout(w, n)
	if !m.pv.bottom || m.paneTop(c, n) != len(c.rows)-n {
		t.Errorf("bottom %v:\n%s", m.pv.bottom, plainScreen(m))
	}
}

// C13 (B12): from scrolled up, G and j to the newest message show the row
// after it, under it and at the bottom, and a message that comes scrolls in
// and is not counted as newer.
func TestUploadRowEndShows(t *testing.T) {
	for _, under := range []bool{true, false} {
		for _, how := range []string{"G", "j"} {
			m, _, recs := longShell(t, 16)
			var id int64
			if under {
				id = recs[29].id
			}
			feed(m, writes(write(5, "shot.png", 2_100_000, id)))
			pass(m, time.Second)
			keys(m, "up", "g")
			if len(uploadsShown(m)) != 0 {
				t.Fatalf("in view from the top:\n%s", plainScreen(m))
			}
			if how == "G" {
				keys(m, "G")
			} else {
				for range 40 {
					keys(m, "j")
				}
			}
			name := fmt.Sprint(how, " under=", under)
			if len(uploadsShown(m)) != 1 || !m.pv.bottom {
				t.Fatalf("%s: bottom %v:\n%s", name, m.pv.bottom, plainScreen(m))
			}
			more := append(slices.Clone(recs), rec{id: at(4, 14, 26) + 100, from: "bob", name: "Bob", text: "and more"})
			v := viewOf(more...)
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			if got := plainScreen(m); !strings.Contains(got, "and more") || strings.Contains(got, "newer") {
				t.Errorf("%s: the message:\n%s", name, got)
			}
		}
	}
}

// C13 (B12): G shows the row and follows from every place of the view (found
// by the code review: a window that ended at the newest message hid it).
func TestUploadRowEndShowsFromAnywhere(t *testing.T) {
	for _, h := range []int{10, 12, 16} {
		for _, under := range []bool{true, false} {
			for down := range 30 {
				m, _, recs := longShell(t, h)
				var id int64
				if under {
					id = recs[29].id
				}
				feed(m, writes(write(5, "shot.png", 2_100_000, id)))
				pass(m, time.Second)
				keys(m, "up", "g")
				for range down {
					keys(m, "j")
				}
				keys(m, "G")
				if len(uploadsShown(m)) != 1 || !m.pv.bottom {
					t.Errorf("height %d, under %v, %d down: bottom %v:\n%s", h, under, down, m.pv.bottom, plainScreen(m))
				}
			}
		}
	}
}

// C12 (B9), M4.2a3's B2: however few rows the pane has, the writes' rows move
// it as red rows do, the selected message staying in view (found by the code
// review: the reaction picker hid the message).
func TestUploadRowShortPane(t *testing.T) {
	for h := 4; h <= 16; h++ {
		for _, tc := range []struct {
			name string
			ids  []int64
		}{{"under", []int64{bobRec.id}}, {"bottom", []int64{0}}, {"two at the bottom", []int64{0, 0}}, {"both", []int64{bobRec.id, 0}}} {
			for _, picker := range []bool{false, true} {
				var seen [2][]string
				for k := range 2 {
					m, _, _ := reactShell(Options{}, 50, h, nil)
					m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
					var up []client.Upload
					for k, id := range tc.ids {
						up = append(up, write(5+uint64(k), "shot.png", 820, id))
					}
					if k == 0 {
						redShell(m, up...)
					} else {
						feed(m, writes(up...))
						pass(m, time.Second)
					}
					keys(m, "up")
					for range len(up) {
						if m.pv.sel.id != store.LogID(bobRec.id) || m.selItem() != nil && m.selItem().uploadGoes() {
							keys(m, "k")
						}
					}
					if picker {
						keys(m, "+") // a pane of fewer than 4 rows keeps them all
					}
					if picker != slices.Contains(m.stack, modeReact) {
						t.Fatalf("height %d: the picker: %v", h, m.stack)
					}
					note := func(when string) {
						seen[k] = append(seen[k], fmt.Sprintf("%s: marked %v, bottom %v", when, strings.Contains(plainScreen(m), "▶"), m.pv.bottom))
					}
					note("at once")
					pass(m, time.Second)
					note("a second later")
					if picker {
						keys(m, "esc")
					}
					v := viewOf(adaRec, bobRec, rec{id: bobRec.id + 1000, from: "ada", name: "Ada", text: "and more"})
					v.RoomID = "general"
					feed(m, serverMsg{0, v})
					note("a message came")
				}
				name := fmt.Sprintf("height %d, %s, picker %v", h, tc.name, picker)
				if !slices.Equal(seen[0], seen[1]) {
					t.Errorf("%s: %q, with red rows %q", name, seen[1], seen[0])
				}
				for _, got := range seen[1][:2] {
					// Under the picker a pane of one row may show the
					// message's header alone, which has no mark.
					if !picker && !strings.Contains(got, "marked true") {
						t.Errorf("%s: the selected message is out of view: %s", name, got)
					}
				}
			}
		}
	}
}

// C12 (B9): once a write's row, or an unsent message, was in view at the
// bottom, a notice that comes below the view still counts as newer (found by
// the code review).
func TestUploadRowNoticeStillNewer(t *testing.T) {
	for name, ev := range map[string]serverMsg{
		"writes": writes(write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)),
		"unsent": outboxOf(post(8, "not sent yet", client.Queued)),
	} {
		m, _, _ := longShell(t, 16)
		feed(m, ev)
		pass(m, time.Second)
		keys(m, "up", "g")
		m.addNotice(0, proto.Message{RoomID: "general", Body: &proto.Body{Text: proto.Some("going down soon")}})
		feed(m, nil)
		if got := plainScreen(m); !strings.Contains(got, "1 newer message") {
			t.Errorf("%s: seen %+v:\n%s", name, m.pv.seen, got)
		}
	}
}

// M4.2a3, B2: G and j land on the row after the newest message, under it or
// at the bottom, also where the message is taller than the pane: the pane is at
// its bottom and the row shows.
func TestUploadRowTallMessage(t *testing.T) {
	for _, tc := range []struct {
		lines int
		how   string
	}{{8, "G"}, {8, "j"}, {40, "G"}, {40, "j"}} {
		for _, under := range []bool{true, false} {
			lines := tc.lines
			m, _, recs := longShell(t, 14)
			tall := rec{id: at(4, 14, 26) + 100, from: "bob", name: "Bob", text: strings.Repeat("line\n", lines) + "END"}
			v := viewOf(append(slices.Clone(recs), tall)...)
			v.RoomID = "general"
			feed(m, serverMsg{0, v})
			var id int64
			if under {
				id = tall.id
			}
			feed(m, writes(write(5, "shot.png", 2_100_000, id)))
			pass(m, time.Second)
			if keys(m, "up", "g"); tc.how == "G" {
				keys(m, "G")
			} else {
				for range 80 {
					keys(m, "j")
				}
			}
			_, n := m.paneSize()
			name := fmt.Sprint(tc.how, " under=", under, " lines=", lines, " pane=", n)
			if len(uploadsShown(m)) != 1 || !m.pv.bottom || selName(m) != "shot.png" {
				t.Errorf("%s: bottom %v, selected %s:\n%s", name, m.pv.bottom, selName(m), plainScreen(m))
			}
		}
	}
}

// noWrites is longShell's room at height h, with n red rows at its bottom and
// with n writes there.
func noWrites(t *testing.T, h, n int) (plain, m *Shell, recs []rec) {
	t.Helper()
	plain, _, _ = longShell(t, h)
	m, _, recs = longShell(t, h)
	m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
	var up []client.Upload
	for k := range n {
		up = append(up, write(5+uint64(k), "shot.png", 820, 0))
	}
	feed(m, writes(up...))
	pass(m, time.Second)
	redShell(plain, up...)
	return plain, m, recs
}

// M4.2a3, B2: after Space, b, k and j at the bottom, and Space down to it, the
// pane moves and follows a message that comes exactly as with red rows,
// however short it is (found by the re-check: Space ended the following).
func TestUploadRowFollows(t *testing.T) {
	for h := 6; h <= 16; h++ {
		for n := 1; n <= 3; n++ {
			for _, ks := range [][]string{
				{"up"}, {"up", "space"}, {"up", "space", "space"}, {"up", "j"}, {"up", "k"}, {"up", "k", "k", "j"},
				{"up", "k", "space"}, {"up", "b", "G"}, {"up", "b"}, {"up", "g", "G", "space"}, {"up", "g"},
			} {
				plain, m, recs := noWrites(t, h, n)
				keys(plain, ks...)
				keys(m, ks...)
				name := fmt.Sprintf("height %d, %d writes, %q", h, n, ks)
				if m.pv.bottom != plain.pv.bottom || m.pv.sel != plain.pv.sel {
					t.Errorf("%s: bottom %v, without %v; selected %v, without %v:\n%s", name, m.pv.bottom, plain.pv.bottom, m.pv.sel, plain.pv.sel, plainScreen(m))
					continue
				}
				v := viewOf(append(recs, rec{id: at(4, 14, 26) + 100, from: "bob", name: "Bob", text: "and more"})...)
				v.RoomID = "general"
				feed(plain, serverMsg{0, v})
				feed(m, serverMsg{0, v})
				if m.pv.sel != plain.pv.sel || (m.pv.bottom != plain.pv.bottom || strings.Contains(plainScreen(m), "and more") != strings.Contains(plainScreen(plain), "and more")) {
					t.Errorf("%s, a message: bottom %v, without %v:\n%s", name, m.pv.bottom, plain.pv.bottom, plainScreen(m))
				}
			}
		}
	}
}

// M4.2a3, B2: a room opened with unread messages while a file is written shows
// the divider and follows what comes as it does with red rows there, in the
// input and in selection mode, however short the pane is.
func TestUploadRowOpenedAtDivider(t *testing.T) {
	var now time.Time
	for h := 6; h <= 24; h++ {
		for unread := 1; unread <= 12; unread++ {
			for _, sel := range []bool{false, true} {
				var got [2]string
				var scr [2]string
				for k := range 2 {
					m, recs := unreadShell(t, 50, h, 30, 0, &now)
					m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
					m.pv = paneView{ref: m.cur}
					m.roomOf(m.cur).read = readState{}
					a, b := write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)
					a.RoomID, b.RoomID = m.cur.id, m.cur.id
					if k == 0 {
						redShell(m, a, b)
					} else {
						feed(m, writes(a, b))
						now = now.Add(time.Second)
						feed(m, outTickMsg{})
						if len(m.writeRows(m.cur)) != 2 {
							t.Fatal("no rows")
						}
					}
					if sel {
						keys(m, "up")
						m.pv.moved = false
					}
					feed(m, tea.BlurMsg{}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[29-unread].id), Count: unread}})
					got[k] = fmt.Sprintf("divider %v, selected %+v", strings.Contains(plainScreen(m), "new messages"), m.pv.sel)
					scr[k] = plainScreen(m)
					more := append(slices.Clone(recs), rec{id: at(0, 9, 0), from: "bob", text: "and more"})
					feed(m, serverMsg{0, viewOf(more...)})
					got[k] += fmt.Sprintf(", follows %v", m.pv.bottom)
				}
				if got[0] != got[1] {
					t.Errorf("height %d, %d unread, selecting %v: %s, with red rows %s:\n%s\n%s",
						h, unread, sel, got[1], got[0], scr[1], scr[0])
				}
			}
		}
	}
}

// M4.2a6, B12: Space from the top reads every message on its way to the bottom, and
// b leaves the bottom, whatever rows the writes take in a short pane.
func TestUploadRowSpaceSkipsNothing(t *testing.T) {
	for h := 6; h <= 16; h++ {
		for n := 1; n <= 3; n++ {
			_, m, recs := noWrites(t, h, n)
			keys(m, "up", "g")
			seen := map[string]bool{}
			for range 60 {
				for _, r := range shownRows(m) {
					for _, rc := range recs {
						if strings.HasSuffix(r, " "+rc.text) {
							seen[rc.text] = true
						}
					}
				}
				if m.pv.bottom {
					break
				}
				keys(m, "space")
			}
			if !m.pv.bottom || len(seen) != len(recs) {
				t.Errorf("height %d, %d writes: bottom %v, read %d of %d", h, n, m.pv.bottom, len(seen), len(recs))
			}
			if keys(m, "b"); m.pv.bottom {
				t.Errorf("height %d, %d writes: b left the pane at its bottom:\n%s", h, n, plainScreen(m))
			}
		}
	}
}

// C12 (B9): a header that a write's row gives the selected message at the
// pane's top row, or takes from it, moves no text, nor ends the following at
// the bottom (found by the code review).
func TestUploadRowHeaderAtTop(t *testing.T) {
	rowOf := func(m *Shell, text string) int {
		return slices.IndexFunc(shownRows(m), func(r string) bool { return strings.HasSuffix(r, " "+text) })
	}
	t.Run("comes", func(t *testing.T) {
		m, s, recs := longShell(t, 16)
		keys(m, "up")
		for range 23 {
			keys(m, "k")
		}
		before := shownRows(m)
		if !strings.HasSuffix(before[0], " msg6") || m.pv.sel.id != store.LogID(recs[6].id) || m.pv.bottom {
			t.Fatalf("msg6 is not the selected top row:\n%s", plainScreen(m))
		}
		feed(m, writes(write(5, "shot.png", 2_100_000, recs[5].id)))
		for when, do := range []func(){
			func() { pass(m, time.Second) },
			func() { s[5] = 1_500_000; pass(m, time.Second) },
			func() { feed(m, tea.WindowSizeMsg{Width: 100, Height: 16}) },
			func() { feed(m, writes()) },
		} {
			if do(); !slices.Equal(shownRows(m), before) {
				t.Errorf("step %d moved the view:\n%s", when, plainScreen(m))
			}
		}
	})
	t.Run("goes", func(t *testing.T) {
		m, _, recs := longShell(t, 16)
		feed(m, writes(write(5, "shot.png", 2_100_000, recs[5].id)))
		pass(m, time.Second)
		keys(m, "up")
		for range 23 {
			keys(m, "k")
		}
		if rowOf(m, "msg6") != 1 {
			t.Fatalf("msg6's header is not the top row:\n%s", plainScreen(m))
		}
		below := shownRows(m)[1:]
		if feed(m, writes()); !slices.Equal(shownRows(m)[1:], below) {
			t.Errorf("the end moved the view:\n%s", plainScreen(m))
		}
	})
	t.Run("at the bottom", func(t *testing.T) {
		m, _, recs := longShell(t, 16)
		keys(m, "up")
		for !m.pv.bottom || rowOf(m, "msg"+strconv.Itoa(index(m.items(), m.pv.sel))) != 0 {
			if keys(m, "k"); !m.pv.bottom {
				t.Fatalf("no selected top row at the bottom:\n%s", plainScreen(m))
			}
		}
		before, k := shownRows(m), index(m.items(), m.pv.sel)
		feed(m, writes(write(5, "shot.png", 2_100_000, recs[k-1].id)))
		pass(m, time.Second)
		if !slices.Equal(shownRows(m), before) || !m.pv.bottom {
			t.Errorf("bottom %v:\n%s", m.pv.bottom, plainScreen(m))
		}
	})
}

// C12 (B9): a write's row gives a header to the item right after it alone:
// the groups after that stay as they are, so the row's coming and its end move
// no text further down, and the pane still follows at its bottom (found by the
// re-check).
func TestUploadRowMovesNoGroup(t *testing.T) {
	shell := func(h int) (*Shell, []rec) {
		m, s := rowShell(Options{}, 100, h)
		var recs []rec
		for i := range 30 {
			recs = append(recs, rec{id: at(4, 14, 26) + int64(i)*100_000, from: "ada", name: "Ada", text: fmt.Sprint("msg", i)})
		}
		v := viewOf(recs...)
		v.RoomID = "general"
		feed(m, serverMsg{0, v})
		s[5] = 1
		return m, recs
	}
	// heads says which messages have a header, in order.
	heads := func(m *Shell) []bool {
		p := m.panes[m.cur]
		_, head := m.groups(p)
		var out []bool
		for k := range p.items {
			if p.items[k].write == nil {
				out = append(out, head[k])
			}
		}
		return out
	}
	// textAt is the screen row of each message's text in view.
	textAt := func(m *Shell) map[string]int {
		out := map[string]int{}
		for r, l := range shownRows(m) {
			if i := strings.LastIndex(l, " msg"); i >= 0 {
				out[l[i+1:]] = r
			}
		}
		return out
	}
	for _, h := range []int{16, 30} {
		for ups := range 30 {
			name := fmt.Sprintf("height %d, %d up", h, ups)
			m, recs := shell(h)
			keys(m, "up")
			for range ups {
				keys(m, "k")
			}
			sel := "msg" + strconv.Itoa(29-ups)
			before, plain, bottom := textAt(m), heads(m), m.pv.bottom
			check := func(when string) {
				t.Helper()
				if got := textAt(m); got[sel] != before[sel] || m.pv.bottom != bottom {
					t.Errorf("%s, %s: %s on row %d, was %d; bottom %v, was %v:\n%s", name, when, sel, got[sel], before[sel], m.pv.bottom, bottom, plainScreen(m))
				}
			}
			feed(m, writes(write(5, "shot.png", 2_100_000, recs[4].id)))
			pass(m, time.Second)
			check("came")
			want := slices.Clone(plain)
			want[5] = true
			if got := heads(m); len(m.writeRows(m.cur)) != 1 || !slices.Equal(got, want) {
				t.Errorf("%s: headers with the row %v, want %v", name, got, want)
			}
			feed(m, writes())
			check("ended")
			if got := heads(m); !slices.Equal(got, plain) {
				t.Errorf("%s: headers after the end %v, want %v", name, got, plain)
			}
		}
	}
}

// B12: p on the newest message, where its preview and the write's row don't
// fit the pane together, leaves the pane at its bottom, as without the write
// (found by the code review); from scrolled up it goes there.
func TestUploadRowPreview(t *testing.T) {
	for h := 14; h <= 30; h++ {
		for _, up := range []bool{false, true} {
			for _, under := range []bool{false, true} {
				var bottoms, newer [2]bool
				for k := range 2 {
					var recs []rec
					for i := range 30 {
						recs = append(recs, picRec(i, fmt.Sprint("msg", i)))
					}
					pic := picRec(30, "x", pics("a")...)
					m, _ := picShell(Options{}, 100, h, append(recs, pic)...)
					m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
					u := write(5, "shot.png", 820, 0)
					u.RoomID = m.cur.id
					if under {
						u.MessageID = strconv.FormatInt(pic.id, 10)
					}
					if k == 0 {
						redShell(m, u)
					} else {
						feed(m, writes(u))
						pass(m, time.Second)
						if len(uploadsShown(m)) != 1 {
							t.Fatalf("no row:\n%s", plainScreen(m))
						}
					}
					if keys(m, "up"); up {
						keys(m, "g", "G")
					}
					keys(m, "k") // from the row to the message
					keys(m, "p")
					picAnswer(t, m, pictureSize)
					if len(m.previews) != 1 {
						t.Fatal("no preview")
					}
					bottoms[k] = m.pv.bottom
					more := append(append([]rec{}, recs...), pic, picRec(31, "and more"))
					feed(m, serverMsg{0, viewOf(more...)})
					newer[k] = strings.Contains(plainScreen(m), "newer")
				}
				if bottoms[0] != bottoms[1] || newer[0] != newer[1] {
					t.Errorf("height %d, scrolled %v, under %v: bottom %v, a message counted as newer %v, with a red row %v, %v",
						h, up, under, bottoms[1], newer[1], bottoms[0], newer[0])
				}
			}
		}
	}
}

// B4, B10: a write that ended before its numbers were ever read gets no row;
// one shown keeps its last numbers (TestUploadRowLasts).
func TestUploadRowEndedUnread(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 7
	feed(m, writes(write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)))
	pass(m, 3*time.Second)
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ a.png  7 of 820 B"}) {
		t.Errorf("%q", got)
	}
}

// C14 (B10): an end, good or failed, takes the row; a failure's words are
// its red row's (M4.2a7).
func TestUploadRowEnds(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errors.New("the server is full"), "a.png was not sent: the server is full"},
		{safeget.ErrNoAnswer, "a.png may not have been sent: no answer from the server"},
	} {
		m, s := rowShell(Options{}, 100, 30)
		s[9] = 5
		u := write(9, "a.png", 820, 0)
		feed(m, writes(u))
		pass(m, time.Second)
		if len(uploadsShown(m)) != 1 {
			t.Fatal("no row")
		}
		feed(m, uploadEnds(nil, client.UploadEnd{Upload: u, Err: tc.err}))
		// M4.2a7, B12: the red row says it, and the status bar does not.
		if got := uploadsShown(m); len(got) != 0 || noteText(m) != "" || !strings.Contains(flatScreen(m), tc.want) {
			t.Errorf("%v: rows %q, bar %q:\n%s", tc.err, got, noteText(m), plainScreen(m))
		}
	}
}

// C15 (B4, B10): the row stays over a drop and a reconnect, goes when the
// outbox is dropped, and a new session's write with the same key starts its
// own second.
func TestUploadRowLasts(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 1
	u := write(5, "shot.png", 820, 0)
	feed(m, writes(u))
	pass(m, time.Second)
	for _, st := range []client.State{client.Connecting, client.SigningIn, client.Live} {
		feed(m, serverMsg{0, client.StateChanged{State: st}})
		s[5]++
		pass(m, time.Second)
		if got := uploadsShown(m); !slices.Equal(got, []string{fmt.Sprintf("  ↑ shot.png  %d of 820 B", s[5])}) {
			t.Errorf("%v: %q", st, got)
		}
	}
	// The write ended and its event has not come: the last numbers stay.
	delete(s, 5)
	pass(m, time.Second)
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ shot.png  4 of 820 B"}) {
		t.Errorf("ended, no event yet: %q", got)
	}
	m.dropUploads(0, nil)
	feed(m, nil)
	if got := uploadsShown(m); len(got) != 0 {
		t.Errorf("dropped: %q", got)
	}
	// The same key from a new session: its own second.
	s[5] = 1
	feed(m, writes(u))
	pass(m, time.Second)
	m.connect(0, Server{Address: m.servers[0].addr, Session: &client.Session{}})
	feed(m, writes(u))
	if got := uploadsShown(m); len(got) != 0 {
		t.Errorf("a new session's write, at once: %q", got)
	}
}

// C15 (B10): the session's end takes the row.
func TestUploadRowSessionEnds(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5] = 1
	u := write(5, "shot.png", 820, 0)
	feed(m, writes(u))
	pass(m, time.Second)
	feed(m, serverMsg{0, client.StateChanged{State: client.Closed}},
		uploadEnds(nil, client.UploadEnd{Upload: u, Err: errors.New("x")}))
	if got := uploadsShown(m); len(got) != 0 {
		t.Errorf("after the end: %q", got)
	}
}

// tickAsked reports whether the next update asks for an outTickMsg.
func tickAsked(m *Shell, msg tea.Msg) bool {
	was := m.outTicking
	feed(m, msg)
	return !was && m.outTicking
}

// C16 (B11): no tick with no write in the room in view, one at a time with
// several, and none after the last ends or the room is left.
func TestUploadRowTicks(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	s[5], s[6] = 1, 2
	if feed(m, nil); m.outTicking {
		t.Fatal("a tick with no write")
	}
	a, b := write(5, "a.png", 820, 0), write(6, "b.png", 820, 0)
	if !tickAsked(m, writes(a, b)) {
		t.Fatal("no tick for a write")
	}
	if tickAsked(m, writes(a, b)) || tickAsked(m, tea.WindowSizeMsg{Width: 90, Height: 30}) {
		t.Error("a second tick while one is on its way")
	}
	step(m, time.Second)
	if _, cmd := m.Update(outTickMsg{}); cmd == nil || !m.outTicking {
		t.Error("no next tick")
	}
	feed(m, writes(b))
	m.outTicking = false // as its message arriving
	if !tickAsked(m, nil) {
		t.Error("no tick while one write runs")
	}
	feed(m, writes())
	m.outTicking = false
	if tickAsked(m, nil) {
		t.Error("a tick after the last write")
	}
	m.outTicking = false
	m.goTo(roomRef{0, "ops"})
	feed(m, writes(a))
	if m.outTicking {
		t.Error("a tick for a write of a room not in view")
	}
}

// C17 (B11): a second's redraw renders no message body again.
func TestUploadRowRendersNothing(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	var recs []rec
	for i := range 5000 {
		recs = append(recs, rec{id: at(4, 14, 26) + int64(i), from: "ada", name: "Ada", text: fmt.Sprint("msg", i)})
	}
	v := viewOf(recs...)
	v.RoomID = "general"
	feed(m, serverMsg{0, v})
	s[5] = 1
	feed(m, writes(write(5, "shot.png", 2_100_000, recs[4999].id)))
	pass(m, time.Second)
	keys(m, "esc") // the row selected (M4.2a3)
	builds, parses := m.messageBuilds, m.panes[m.cur].parses
	s[5] = 500_000
	pass(m, time.Second)
	if got := uploadsShown(m); len(got) != 1 || selName(m) != "shot.png" || m.messageBuilds != builds || m.panes[m.cur].parses != parses {
		t.Errorf("rows %q, %d bodies built, %d parsed", got, m.messageBuilds-builds, m.panes[m.cur].parses-parses)
	}
}

// C18 (B3, S-M11): a hostile file name is sanitized in the row.
func TestUploadRowHostileName(t *testing.T) {
	m, s := rowShell(Options{}, 100, 30)
	plain := screen(m)
	s[5] = 1
	feed(m, writes(write(5, hostile.All+"END", 820, 0)))
	pass(m, time.Second)
	out := m.View().Content
	hostile.Check(t, "the row", out, hostile.Styles(plain))
	if !strings.Contains(plainScreen(m), "END") {
		t.Errorf("no marker:\n%s", plainScreen(m))
	}
	m, s = rowShell(Options{}, 100, 30)
	s[5] = 1
	feed(m, writes(write(5, "\u200b\x1b[1m", 820, 0)))
	pass(m, time.Second)
	if got := uploadsShown(m); !slices.Equal(got, []string{"  ↑ the file  1 of 820 B"}) {
		t.Errorf("nothing visible: %q", got)
	}
}

// C19: the height counted for a row is the height drawn, under a message and
// at the bottom.
func TestUploadRowHeights(t *testing.T) {
	for _, w := range []int{100, 72, 44, 30, 20} {
		m, s := rowShell(Options{}, w, 30)
		s[5], s[6] = 1, 2
		feed(m, writes(write(5, strings.Repeat("x", 80), 820, adaMsg), write(6, "b.png", 820, 0)))
		pass(m, time.Second)
		pw, _ := m.paneSize()
		p := m.layoutPane()
		newDay, head := m.groups(p)
		c := m.layout(pw, 1000)
		rows := 0
		for k := range p.items {
			rows += len(m.itemRows(p, pw, k, newDay, head))
		}
		if rows != len(c.rows) {
			t.Errorf("%d: %d rows counted, %d drawn", w, rows, len(c.rows))
		}
		for k, it := range p.items {
			if it.write != nil && (c.first[k] != c.last[k] || c.first[k] < 0) {
				t.Errorf("%d: item %d rows %d–%d", w, k, c.first[k], c.last[k])
			}
		}
	}
}
