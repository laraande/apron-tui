package ui

import (
	"fmt"
	"math/rand/v2"
	"regexp"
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

// pageRoom is a room whose message i has heights[i] lines, `m<i>-<line>`
// each, from two people in turn, two messages a day. texts are all the lines,
// oldest first.
func pageRoom(heights []int) (recs []rec, texts []string) {
	for i, h := range heights {
		var ls []string
		for j := range h {
			ls = append(ls, fmt.Sprintf("m%d-%d", i, j+1))
		}
		texts = append(texts, ls...)
		recs = append(recs, rec{id: at(i/2-len(heights)/2-1, 8, 0) + int64(i)*60_000,
			from: []string{"bob", "alice"}[i%2], text: strings.Join(ls, "\n")})
	}
	return recs, texts
}

var pageLine = regexp.MustCompile(`m\d+-\d+`)

// pageShown is the first and last of texts on the screen, and fails where
// none is, or where they are not in one piece.
func pageShown(t *testing.T, m *Shell, texts []string) (first, last int) {
	t.Helper()
	got := pageLine.FindAllString(plainScreen(m), -1)
	if len(got) == 0 {
		t.Fatalf("no text in view:\n%s", plainScreen(m))
	}
	first = slices.Index(texts, got[0])
	last = first + len(got) - 1
	if first < 0 || last >= len(texts) || !slices.Equal(texts[first:last+1], got) {
		t.Fatalf("the view is not in one piece:\n%s", plainScreen(m))
	}
	return first, last
}

// pageSel fails unless the selected message has a marked row in view.
func pageSel(t *testing.T, m *Shell, name string) {
	t.Helper()
	if !strings.Contains(plainScreen(m), "▶") {
		t.Errorf("%s: no ▶ in view:\n%s", name, plainScreen(m))
	}
}

// A message that starts in the page Space shows, but does not fit there, is
// selected and shows its start: the view moves a page less two lines, never
// past lines that were not on the screen.
func TestPageDownShowsStartOfTallMessage(t *testing.T) {
	recs, texts := pageRoom([]int{1, 13, 10, 1})
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000 // one day
	}
	var m *Shell
	for h := 10; h < 24; h++ {
		m = paneShell(Options{}, 72, h, recs...)
		if _, n := m.paneSize(); n == 13 {
			break
		}
	}
	keys(m, "esc", "g")
	if _, last := pageShown(t, m, texts); texts[last] != "m1-8" {
		t.Fatalf("g shows up to %s, want m1-8:\n%s", texts[last], plainScreen(m))
	}
	keys(m, "space")
	if first, _ := pageShown(t, m, texts); texts[first] != "m1-7" {
		t.Errorf("Space shows from %s, want m1-7, two lines of the page before:\n%s", texts[first], plainScreen(m))
	}
	if k := index(m.items(), m.pv.sel); k != 2 {
		t.Errorf("Space selected message %d, want 2, which starts in view", k)
	}
	pageSel(t, m, "Space")
}

// b moves a page up also where the message that starts in that page does not
// fit there: it is shown from its start, and the view does not go back down
// to its end, where every b would leave it.
func TestPageUpPassesTallMessage(t *testing.T) {
	recs, texts := pageRoom([]int{20, 14, 1})
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000 // one day
	}
	m := paneShell(Options{}, 72, 16, recs...)
	keys(m, "esc")
	for i := 0; ; i++ {
		first, _ := pageShown(t, m, texts)
		if first == 0 {
			return
		}
		keys(m, "b")
		pageSel(t, m, fmt.Sprintf("b %d", i))
		if now, _ := pageShown(t, m, texts); now >= first {
			t.Fatalf("b %d: the view starts at %s, and did at %s:\n%s", i, texts[now], texts[first], plainScreen(m))
		}
	}
}

// b in a pane of 4 rows gets past a message's upload rows with a day
// separator after them: no nearer view than one row past the page has a ▶.
func TestPageUpPassesUploads(t *testing.T) {
	recs, texts := pageRoom([]int{9, 1, 7}) // two messages a day
	var m *Shell
	for h := 4; h < 14; h++ {
		m = paneShell(Options{}, 72, h, recs...)
		if _, n := m.paneSize(); n == 4 {
			break
		}
	}
	m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
	feed(m, writes(pageUpload(5, recs[1].id), pageUpload(6, recs[1].id)))
	pass(m, time.Second)
	keys(m, "esc")
	for i := range len(texts) + 20 {
		if first, _ := pageShown(t, m, texts); first == 0 {
			return
		}
		keys(m, "b")
		pageSel(t, m, fmt.Sprintf("b %d", i))
	}
	t.Fatalf("b does not reach the oldest line:\n%s", plainScreen(m))
}

// Space from the oldest message to the newest, and b back, over rooms of
// messages of any height, in panes of 4 rows and more: every line is on the
// screen on the way, every press moves the view, and the selected message is
// marked in it. Also with messages that came meanwhile (the newer row covers
// a row) and with the rows of running uploads. From room 300 on messages in a
// row may be of one author, with no header between them, most are short, and
// there are more uploads; from room 400 on there are failed uploads' rows too,
// and their lines count as the messages' do.
func TestPageKeysProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 500 {
		groups := i >= 300
		heights := make([]int, 3+r.IntN(6))
		for k := range heights {
			heights[k] = 1 + r.IntN(1+r.IntN(25))
		}
		came, uploads, h := 0, r.IntN(3), 6+r.IntN(18)
		if r.IntN(2) == 0 {
			came = 1 + r.IntN(4)
		}
		var from []string
		if groups {
			uploads = r.IntN(6)
			for k := range heights {
				heights[k] = 1 + r.IntN(1+r.IntN(4))
			}
			for range len(heights) + came {
				from = append(from, []string{"bob", "alice"}[r.IntN(2)])
			}
		}
		recs, _ := pageRoom(heights)
		for k := range from[:min(len(from), len(recs))] {
			recs[k].from = from[k]
		}
		m := paneShell(Options{}, 72, h, recs...)
		if _, n := m.paneSize(); n < 4 {
			continue
		}
		m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
		var up []client.Upload
		for k := range uploads {
			// Under a message of the room, or at the room's end: of a
			// message it does not have.
			id := recs[r.IntN(len(recs))].id
			if r.IntN(3) == 0 || k > 1 {
				id = 0 // more than two under one message leave no ▶ (F4)
			}
			up = append(up, pageUpload(5+uint64(k), id))
			up[k].Name = fmt.Sprintf("shot%d.png", k) // a view of these alone
		}
		// lost is the text of the failed uploads' rows under message k; of
		// the ones at the room's end, at -1.
		lost, fails := map[int]string{}, 0
		var ends []client.UploadEnd
		if i >= 400 {
			fails = 1 + r.IntN(3)
		}
		for k := range fails {
			// The first ones come before the running uploads' rows.
			end, at := pageUpload([]uint64{1, 2, 20}[k], 0), r.IntN(len(recs)+1)-1
			if at >= 0 {
				end.MessageID = fmt.Sprint(recs[at].id)
			}
			end.Name = fmt.Sprintf("m%d-0", 90+k)
			var words []string
			for j := range 1 + r.IntN(10) {
				words = append(words, fmt.Sprintf("m%d-%d is why", 90+k, j+1))
			}
			ends = append(ends, client.UploadEnd{Upload: end, Err: &safeget.RefusedError{Code: 413, Reason: strings.Join(words, " ")}})
			lost[at] += end.Name + " " + strings.Join(words, " ") + " "
		}
		feed(m, uploadEnds(up, ends...))
		past(m) // the status bar says it no more
		pass(m, time.Second)
		if got := len(failRows(m)); got != fails {
			t.Fatalf("%d failed uploads have a row, want %d", got, fails)
		}
		if got := len(m.writeRows(m.cur)); got != uploads {
			t.Fatalf("%d uploads have a row, want %d", got, uploads)
		}
		keys(m, "esc", "g")
		for range came {
			if groups {
				heights = append(heights, 1+r.IntN(3))
			} else {
				heights = append(heights, 1+r.IntN(20))
			}
		}
		// The dates of the first ones must not move with the count.
		all, _ := pageRoom(heights)
		var texts []string
		for k := range all {
			texts = append(texts, pageLine.FindAllString(all[k].text+" "+lost[k], -1)...)
			all[k].id = recs[0].id + int64(k/2)*86_400_000 + int64(k)*60_000
			if groups {
				all[k].from = from[k]
			}
		}
		texts = append(texts, pageLine.FindAllString(lost[-1], -1)...)
		feed(m, serverMsg{0, viewOf(all...)})
		name := fmt.Sprintf("room %d: height %d, messages of %v lines, of %v, %d came, %d uploads, failed %v", i, h, heights, from, came, uploads, lost)

		// shown is pageShown, or line at twice where only the rows of running
		// uploads are in view, which are no message's lines.
		shown := func(at int) (first, last int) {
			if len(pageTexts(m)) == 0 && fails > 0 && len(uploadsShown(m)) > 0 {
				return at, at
			}
			return pageShown(t, m, texts)
		}
		_, read := pageShown(t, m, texts)
		for n := 0; !m.pv.bottom; n++ {
			before := plainScreen(m)
			if n > len(texts)+20 {
				t.Fatalf("%s: Space does not reach the bottom:\n%s", name, before)
			}
			keys(m, "space")
			pageSelOr(t, m, fmt.Sprintf("%s: Space %d", name, n))
			first, last := shown(read)
			if first > read+1 {
				t.Fatalf("%s: Space %d skips %s to %s:\n%s\nthen\n%s", name, n, texts[read+1], texts[first-1], before, plainScreen(m))
			}
			if plainScreen(m) == before {
				t.Fatalf("%s: Space %d moves nothing:\n%s", name, n, before)
			}
			read = max(read, last)
			if !m.pv.bottom {
				pageFirst(t, m, fmt.Sprintf("%s: Space %d", name, n))
			}
		}
		if read != len(texts)-1 {
			t.Fatalf("%s: at the bottom, read up to %s:\n%s", name, texts[read], plainScreen(m))
		}
		first, _ := shown(read)
		for n := 0; first > 0; n++ {
			before, was := plainScreen(m), first
			if n > len(texts)+20 {
				t.Fatalf("%s: b does not reach the oldest line:\n%s", name, before)
			}
			keys(m, "b")
			pageSelOr(t, m, fmt.Sprintf("%s: b %d", name, n))
			now, last := shown(first)
			if last < was-1 {
				t.Fatalf("%s: b %d skips %s to %s:\n%s\nthen\n%s", name, n, texts[last+1], texts[was-1], before, plainScreen(m))
			}
			if plainScreen(m) == before || now > was {
				t.Fatalf("%s: b %d does not move up:\n%s\nthen\n%s", name, n, before, plainScreen(m))
			}
			first = now
			pageFirst(t, m, fmt.Sprintf("%s: b %d", name, n))
		}
	}
}

// pageSelOr is pageSel, but where no row in view can have a ▶: only later lines
// of failed uploads' rows, running uploads' rows, and the rows that are no
// message's or a header (F4).
func pageSelOr(t *testing.T, m *Shell, name string) {
	t.Helper()
	w, n := m.paneSize()
	items := m.items()
	c, top, _, newer := m.paneWindow(w, n)
	for r := top; r < min(top+n-b2i(newer > 0), len(c.rows)); r++ {
		switch rw := c.rows[r]; {
		case rw.item < 0, rw.part == partHeader, rw.part == partUpload:
		case items[rw.item].lost != nil && r > c.first[rw.item]:
		default:
			pageSel(t, m, name)
			return
		}
	}
}

// pageFirst fails unless the selected message is the first one that starts in
// the view and draws a ▶ there when selected, or, where none does, one that
// started above it (F3). It tries each message that starts in the view.
func pageFirst(t *testing.T, m *Shell, name string) {
	t.Helper()
	w, n := m.paneSize()
	items := m.items()
	c := m.viewLayout(w, n)
	top, sel, seen := m.paneTop(c, n), m.pv.sel, m.pv.seen
	defer func() { m.pv.sel, m.pv.seen = sel, seen }()
	screen := plainScreen(m)
	for i := c.start; i < min(c.end, len(items)); i++ {
		if !items[i].selectable() || c.first[i] < top || c.first[i] >= top+n {
			continue
		}
		if items[i].key == sel {
			return
		}
		m.pv.sel, m.pv.seen = items[i].key, seen
		m.pv.seen.add(items[i].key)
		if strings.Contains(plainScreen(m), "▶") {
			t.Fatalf("%s: message %d starts in the view and is not the selected one:\n%s", name, i, screen)
		}
	}
	if f := c.first[index(items, sel)]; f >= top && f < top+n {
		t.Fatalf("%s: the selected message starts at row %d, in the view from %d, and was not found", name, f, top)
	}
}

// pagePane is a room of one day whose messages have heights lines, after esc
// and g, in a pane of rows rows.
func pagePane(t *testing.T, rows int, heights ...int) (m *Shell, recs []rec, texts []string) {
	t.Helper()
	recs, texts = pageRoom(heights)
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000
	}
	for h := rows; h < rows+10; h++ {
		m = paneShell(Options{}, 72, h, recs...)
		if _, n := m.paneSize(); n == rows {
			keys(m, "esc", "g")
			return m, recs, texts
		}
	}
	t.Fatalf("no height gives a pane of %d rows", rows)
	return nil, nil, nil
}

// pageCame brings a message of one line after those of recs.
func pageCame(m *Shell, recs []rec) {
	feed(m, serverMsg{0, viewOf(append(slices.Clone(recs),
		rec{id: recs[len(recs)-1].id + 60_000, from: "carol", text: "one more"})...)})
}

// pageReactions makes the server take reactions.
func pageReactions(m *Shell) {
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat",
		Capabilities: []string{"rooms", "history", "reactions"}}}})
}

// pageUpload is a running upload of message id in pageRoom's room.
func pageUpload(key uint64, id int64) client.Upload {
	u := write(key, "shot.png", 820, id)
	u.RoomID = "g"
	return u
}

// pageTexts are the lines of text on the screen.
func pageTexts(m *Shell) []string { return pageLine.FindAllString(plainScreen(m), -1) }

// PgDn and PgUp in selection mode are Space and b.
func TestPageKeysExtras(t *testing.T) {
	a, _, _ := pagePane(t, 13, 20, 14, 1)
	b, _, _ := pagePane(t, 13, 20, 14, 1)
	for _, k := range [][2]string{{"space", "pgdown"}, {"space", "pgdown"}, {"space", "pgdown"}, {"space", "pgdown"},
		{"b", "pgup"}, {"b", "pgup"}, {"b", "pgup"}, {"b", "pgup"}} {
		keys(a, k[0])
		keys(b, k[1])
		if got, want := plainScreen(b), plainScreen(a); got != want {
			t.Fatalf("%s:\n%s\n%s:\n%s", k[1], got, k[0], want)
		}
	}
}

// Where the page's last rows show only a message's header, or only the newer
// row would cover its first marked row, the message above stays selected and
// the view moves the whole page (F4).
func TestPageSelectsTheMessageAbove(t *testing.T) {
	const n = 12
	// Row 0 is the day separator, the second message's text starts at row
	// 5, and Space shows from row n-2.
	for _, tc := range []struct {
		name string
		h1   int // the third message's header is at row 6+h1
		came bool
	}{
		{"only a header", 2*n - 9, false},    // the view's last row
		{"newer row covers", 2*n - 10, true}, // its text's first is the last row
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, recs, texts := pagePane(t, n, 1, tc.h1, 3*n, 1)
			if tc.came {
				pageCame(m, recs)
			}
			keys(m, "space")
			// Row n-2 is the second message's line n-6.
			if first, _ := pageShown(t, m, texts); texts[first] != fmt.Sprintf("m1-%d", n-6) {
				t.Errorf("the view starts at %s:\n%s", texts[first], plainScreen(m))
			}
			if k := index(m.items(), m.pv.sel); k != 1 {
				t.Errorf("selected message %d, want 1:\n%s", k, plainScreen(m))
			}
			pageSel(t, m, "Space")
		})
	}
}

// Where no message would have a marked row in the page's view, it moves less
// by as few rows as give one (F4).
func TestPageMovesLessForAMarkedRow(t *testing.T) {
	// Two messages a day. A page of 2 rows from the top comes to row 8: a
	// blank row, the day separator, the third message's header, and its
	// first line, which the newer row covers.
	recs, _ := pageRoom([]int{1, 3, 2, 9})
	var m *Shell
	for h := 4; h < 14; h++ {
		m = paneShell(Options{}, 72, h, recs[:3]...)
		if _, n := m.paneSize(); n == 4 {
			break
		}
	}
	keys(m, "esc", "g")
	feed(m, serverMsg{0, viewOf(recs...)})
	for range 4 {
		keys(m, "space")
		pageSel(t, m, "Space")
	}
	if got := pageTexts(m); !slices.Equal(got, []string{"m1-3"}) {
		t.Errorf("shows %v, want m1-3, a row short of the page:\n%s", got, plainScreen(m))
	}
}

// What Space left, showing only a message's start, stays when messages and
// uploads come, but moves a row where the newer row covers the only marked
// one; a resize shows the selected message (F5).
func TestPageViewStays(t *testing.T) {
	const n = 12
	// The third message's header is at row 5 of the view.
	start := func(t *testing.T) (*Shell, []rec) {
		m, recs, texts := pagePane(t, n, 1, n-3, 2*n, 1)
		keys(m, "space")
		if k := index(m.items(), m.pv.sel); k != 2 {
			t.Fatalf("selected message %d, want 2:\n%s", k, plainScreen(m))
		}
		if _, last := pageShown(t, m, texts); texts[last] != "m2-6" {
			t.Fatalf("shows up to %s, want m2-6:\n%s", texts[last], plainScreen(m))
		}
		return m, recs
	}
	t.Run("message", func(t *testing.T) {
		m, recs := start(t)
		before := pageTexts(m)
		pageCame(m, recs)
		if got := pageTexts(m); !slices.Equal(got, before[:len(before)-1]) {
			t.Errorf("shows %v, want %v but the last:\n%s", got, before, plainScreen(m))
		}
		pageSel(t, m, "a message came")
	})
	t.Run("upload", func(t *testing.T) {
		m, recs := start(t)
		m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
		before := pageTexts(m)
		feed(m, writes(pageUpload(5, recs[2].id)))
		pass(m, time.Second)
		if len(m.writeRows(m.cur)) != 1 {
			t.Fatal("the upload has no row")
		}
		if got := pageTexts(m); !slices.Equal(got, before) {
			t.Errorf("shows %v, want %v:\n%s", got, before, plainScreen(m))
		}
	})
	t.Run("only marked row", func(t *testing.T) {
		m, recs, texts := pagePane(t, n, 1, 2*n-10, 2*n, 1)
		keys(m, "space")
		first, last := pageShown(t, m, texts)
		if texts[last] != "m2-1" || index(m.items(), m.pv.sel) != 2 {
			t.Fatalf("m2-1 is not the only marked row:\n%s", plainScreen(m))
		}
		pageCame(m, recs)
		if now, end := pageShown(t, m, texts); now != first+1 || end != last {
			t.Errorf("shows %s to %s, want one row down:\n%s", texts[now], texts[end], plainScreen(m))
		}
		pageSel(t, m, "a message came")
	})
	// The picker makes the pane shorter and shows the message above it;
	// closed, the view is the page's again.
	t.Run("picker", func(t *testing.T) {
		m, _ := start(t)
		pageReactions(m)
		before := pageTexts(m)
		keys(m, "+")
		if m.react == nil {
			t.Fatalf("no picker:\n%s", plainScreen(m))
		}
		keys(m, "esc")
		if got := pageTexts(m); !slices.Equal(got, before) {
			t.Errorf("shows %v, want %v:\n%s", got, before, plainScreen(m))
		}
	})
	// So it is where the newest message ends just below the view, and the
	// shorter pane comes to its bottom.
	t.Run("picker at the bottom", func(t *testing.T) {
		m, _, texts := pagePane(t, 8, 1, 5, 3)
		pageReactions(m)
		keys(m, "space")
		if _, last := pageShown(t, m, texts); texts[last] != "m2-2" || !m.onNewest() {
			t.Fatalf("Space does not end a row short of the newest message's last:\n%s", plainScreen(m))
		}
		before := pageTexts(m)
		keys(m, "+")
		pass(m, time.Second)
		if got := pageTexts(m); m.react == nil || !slices.Contains(got, "m2-3") {
			t.Fatalf("the picker does not show all of the message:\n%s", plainScreen(m))
		}
		keys(m, "esc")
		if got := pageTexts(m); !slices.Equal(got, before) {
			t.Errorf("shows %v, want %v:\n%s", got, before, plainScreen(m))
		}
		// A reaction sent leaves the picker's view, at the bottom, and the
		// pane follows what comes.
		m.reactSend = func(int, store.LogID, string, []string, []string) (uint64, error) { return 1, nil }
		keys(m, "+")
		pass(m, time.Second)
		keys(m, "1")
		if got := pageTexts(m); !m.pv.bottom || !slices.Contains(got, "m2-3") {
			t.Errorf("a reaction does not leave the message in view:\n%s", plainScreen(m))
		}
		feed(m, writes(pageUpload(5, 0)))
		m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
		pass(m, time.Second)
		if len(uploadsShown(m)) != 1 {
			t.Errorf("the pane does not follow:\n%s", plainScreen(m))
		}
	})
	t.Run("unfold and fold", func(t *testing.T) {
		m, _, _ := pagePane(t, n, 1, n-3, 40, 1)
		keys(m, "space")
		before := pageTexts(m)
		for _, what := range []string{"unfold", "fold"} {
			keys(m, "enter", "enter")
			if got := pageTexts(m); !slices.Equal(got, before) {
				t.Errorf("%s: shows %v, want %v:\n%s", what, got, before, plainScreen(m))
			}
		}
	})
	t.Run("resize", func(t *testing.T) {
		m, _ := start(t)
		h := m.height
		feed(m, tea.WindowSizeMsg{Width: 72, Height: h + 1})
		if got := pageTexts(m); len(got) == 0 || got[0] != "m2-1" {
			t.Errorf("shows %v, want from m2-1:\n%s", got, plainScreen(m))
		}
	})
}

// After a Space that shows a message's start, j and k show all of the message
// they select, and Space on to the bottom selects the newest and follows
// (F6).
func TestPageThenMoveShowsAll(t *testing.T) {
	const n = 12
	m, recs, texts := pagePane(t, n, 1, n-3, n-3, 3)
	keys(m, "space")
	if _, last := pageShown(t, m, texts); texts[last] != "m2-6" {
		t.Fatalf("shows up to %s, want m2-6:\n%s", texts[last], plainScreen(m))
	}
	keys(m, "j", "k")
	got := pageTexts(m)
	for i := range n - 3 {
		if l := fmt.Sprintf("m2-%d", i+1); !slices.Contains(got, l) {
			t.Errorf("j then k does not show %s:\n%s", l, plainScreen(m))
		}
	}
	for range 10 {
		keys(m, "space")
	}
	if !m.pv.bottom || index(m.items(), m.pv.sel) != 3 {
		t.Fatalf("not at the bottom on the newest:\n%s", plainScreen(m))
	}
	pageCame(m, recs)
	if !strings.Contains(plainScreen(m), "one more") {
		t.Errorf("the pane does not follow:\n%s", plainScreen(m))
	}
}

// After a Space that shows only the start of the newest message, a key that
// has nothing newer to select shows all of it (F6).
func TestPageThenNewestShowsAll(t *testing.T) {
	for _, k := range []string{"G", "j"} {
		m, _, texts := pagePane(t, 12, 1, 9, 9)
		keys(m, "space")
		if _, last := pageShown(t, m, texts); last == len(texts)-1 || !m.onNewest() {
			t.Fatalf("Space does not select the newest message with its end out of view:\n%s", plainScreen(m))
		}
		keys(m, k)
		if _, last := pageShown(t, m, texts); last != len(texts)-1 {
			t.Errorf("%s shows up to %s, want all of the newest message:\n%s", k, texts[last], plainScreen(m))
		}
	}
}

// A reply whose header and quote row only would show is not selected: the
// quote row keeps its ↪ and has no ▶ (F4).
func TestPageSkipsReplyWithoutMark(t *testing.T) {
	const n = 12
	recs, _ := pageRoom([]int{1, 2*n - 10, 9, 1})
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000
	}
	recs[2].extra = map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(recs[0].id)}}
	var m *Shell
	for h := n; h < n+10; h++ {
		m = paneShell(Options{}, 72, h, recs...)
		if _, rows := m.paneSize(); rows == n {
			break
		}
	}
	keys(m, "esc", "g", "space")
	if rows := shownRows(m); !strings.Contains(rows[n-1], "↪") {
		t.Fatalf("the quote row is not the last one in view:\n%s", plainScreen(m))
	}
	if k := index(m.items(), m.pv.sel); k != 1 {
		t.Errorf("selected message %d, want 1:\n%s", k, plainScreen(m))
	}
	pageSel(t, m, "Space")
}

// The command line opened after a Space and cancelled leaves the view (F5).
func TestPageViewStaysAfterCommandLine(t *testing.T) {
	m, _, _ := pagePane(t, 13, 1, 13, 10, 1)
	keys(m, "space")
	before := pageTexts(m)
	keys(m, "/")
	if m.slash == nil {
		t.Fatalf("no command line:\n%s", plainScreen(m))
	}
	keys(m, "esc")
	if got := pageTexts(m); !m.selecting() || !slices.Equal(got, before) {
		t.Errorf("shows %v, want %v:\n%s", got, before, plainScreen(m))
	}
}

// A command's echo with more lines than the pane has a mark on its first
// only: Space and b read through it all the same.
func TestPageThroughTallEcho(t *testing.T) {
	const n = 12
	m, held, texts := pagePane(t, n, 1, 1, 1)
	p := m.panes[m.cur]
	text := "/x"
	for i := range 40 {
		text += fmt.Sprintf("\nm9-%d", i+1)
		texts = append(texts, fmt.Sprintf("m9-%d", i+1))
	}
	m.seq++
	p.echoes = append(p.echoes, echoNote{key: itemKey{store.LogID(held[2].id), m.seq, 0}, at: m.clock(), text: text})
	p.dirty = true
	recs, more := pageRoom([]int{1, 1, 1, 30})
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000
	}
	texts = append(texts, more[3:]...)
	feed(m, serverMsg{0, viewOf(recs...)})
	keys(m, "g")
	_, read := pageShown(t, m, texts)
	for i := 0; !m.pv.bottom; i++ {
		keys(m, "space")
		first, last := pageShown(t, m, texts)
		if first > read+1 || last <= read {
			t.Fatalf("Space %d shows %s to %s after %s:\n%s", i, texts[first], texts[last], texts[read], plainScreen(m))
		}
		read = last
	}
	first, _ := pageShown(t, m, texts)
	for i := 0; first > 0; i++ {
		keys(m, "b")
		now, last := pageShown(t, m, texts)
		if now >= first || last < first-1 {
			t.Fatalf("b %d shows %s to %s before %s:\n%s", i, texts[now], texts[last], texts[first], plainScreen(m))
		}
		first = now
	}
}

// A message that came, of the author above it, whose first line would be the
// view's last row: selected, it is not newer, so no row covers it and the
// view moves the full page.
func TestPageSelectsTheMessageThatCame(t *testing.T) {
	const n = 12
	m, recs, texts := pagePane(t, n, 1, 2*n-8)
	// Its only line in view is the last row, n-2 rows on.
	came := rec{id: recs[1].id + 60_000, from: recs[1].from, text: "m2-1\nm2-2\nm2-3\nm2-4"}
	texts = append(texts, "m2-1", "m2-2", "m2-3", "m2-4")
	feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), came)...)})
	keys(m, "space")
	first, last := pageShown(t, m, texts)
	if texts[first] != fmt.Sprintf("m1-%d", n-6) || texts[last] != "m2-1" {
		t.Errorf("shows %s to %s, want m1-%d to m2-1:\n%s", texts[first], texts[last], n-6, plainScreen(m))
	}
	if k := index(m.items(), m.pv.sel); k != 2 {
		t.Errorf("selected message %d, want 2:\n%s", k, plainScreen(m))
	}
}

// A gap row that Space landed on goes as its page comes: the view stays, at
// that update and the ones after it, for the message selected in its place,
// or for the one above it where that one has no ▶ in view; and the next
// Space reads on (F9).
func TestPageViewStaysWhenTheGapFills(t *testing.T) {
	const n = 12
	day := func(d int, i int64) int64 { return at(d, 8, 0) + i*60_000 }
	for _, tc := range []struct {
		name string
		// in is the heights of the messages that the page brings.
		in []int
		// after is the day of the message under the gap.
		after int
	}{
		{"nothing in it", nil, 0},
		{"a tall message in it", []int{2 * n}, 0},
		{"short messages in it", []int{1, 1, 1}, 0},
		{"nothing in it, another day", nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			landed, above := 0, 0
			for h := 1; h <= 2*n; h++ {
				heights := append(append([]int{1, h}, tc.in...), 2*n, 1)
				all, texts := pageRoom(heights)
				for i := range all {
					all[i].id = day(0, int64(i))
					if i >= 2+len(tc.in) {
						all[i].id = day(tc.after, 60+int64(i))
					}
				}
				end := all[len(all)-1].id
				held := append(slices.Clone(all[:2]), all[2+len(tc.in):]...)
				m, asks := pagingShell(72, 20, segView([][2]int64{{day(0, -60), day(0, 1)}, {all[2+len(tc.in)].id, end}}, nil, held))
				for h := 20; ; h-- {
					if _, rows := m.paneSize(); rows == n {
						break
					}
					feed(m, tea.WindowSizeMsg{Width: 72, Height: h})
				}
				keys(m, "esc", "g", "space")
				if selKind(m) != store.RowGap || len(*asks) == 0 {
					continue
				}
				landed++
				w, _ := m.paneSize()
				c := m.viewLayout(w, n)
				// The rows above the gap row, which its page does not change.
				before := shownRows(m)[:c.first[index(m.items(), m.pv.sel)]-m.paneTop(c, n)]
				filled := func(more ...rec) client.RoomView {
					return segView([][2]int64{{day(0, -60), end + 3_600_000}}, nil, append(slices.Clone(all), more...))
				}
				bare := func(rows []string) []string {
					out := slices.Clone(rows)
					for i := range out {
						out[i] = strings.TrimLeft(out[i], "▶▏ ")
					}
					return out
				}
				// down: the view may be one row further down, for the newer
				// row that came (F5).
				same := func(step string, down bool) {
					t.Helper()
					got := bare(shownRows(m))
					if want := bare(before); !slices.Equal(got[:len(want)], want) &&
						(!down || !slices.Equal(got[:len(want)-1], want[1:])) {
						t.Errorf("m1 of %d lines: %s: the view moved from\n%s\nto\n%s", h, step, strings.Join(before, "\n"), plainScreen(m))
					}
					pageSel(t, m, fmt.Sprintf("m1 of %d lines: %s", h, step))
				}
				feed(m, serverMsg{0, filled()})
				if hasKind(m, store.RowGap) {
					t.Fatalf("the gap is not filled:\n%s", plainScreen(m))
				}
				same("the fill", false)
				if index(m.items(), m.pv.sel) <= 2 && len(before) > 0 {
					above++
				}
				pass(m, time.Second)
				same("the next update", false)
				feed(m, serverMsg{0, filled(rec{id: end + 60_000, from: "carol", text: "one more"})})
				same("a message", len(before) > 0)
				_, read := pageShown(t, m, texts)
				keys(m, "space")
				if first, _ := pageShown(t, m, texts); first > read+1 {
					t.Errorf("m1 of %d lines: Space skips %s to %s:\n%s", h, texts[read+1], texts[first-1], plainScreen(m))
				}
			}
			if landed < 5 || above == 0 {
				t.Errorf("Space landed on the gap row in %d rooms, %d times with the message above selected after", landed, above)
			}
		})
	}
}

// Where no message has a ▶ in the view that Space left, inside a command's
// echo taller than the pane, the view stays there: it does not go back to
// the echo's end, where every Space would leave it (F4).
func TestPageStaysWhereNothingIsMarked(t *testing.T) {
	for lines := 8; lines < 14; lines++ {
		m, held, _ := pagePane(t, 4, 1, 1, 9)
		p := m.panes[m.cur]
		text := "/x"
		for i := range lines {
			text += fmt.Sprintf("\nm9-%d", i+1)
		}
		m.seq++
		p.echoes = append(p.echoes, echoNote{key: itemKey{store.LogID(held[1].id), m.seq, 0}, at: m.clock(), text: text})
		p.dirty = true
		pageCame(m, held)
		keys(m, "g")
		for i := 0; !m.pv.bottom; i++ {
			before := plainScreen(m)
			keys(m, "space")
			if plainScreen(m) == before {
				t.Fatalf("an echo of %d lines more: Space %d moves nothing:\n%s", lines, i, before)
			}
		}
	}
}

// b from the bottom of a short pane, with uploads' rows after the newest
// message and more above it: no view that shows the newest row is an answer,
// as the pane would follow back to where it was (F2).
func TestPageUpLeavesTheBottom(t *testing.T) {
	m, recs, texts := pagePane(t, 4, 2, 18, 6, 4, 4, 1)
	m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
	feed(m, writes(pageUpload(5, 0), pageUpload(6, recs[4].id), pageUpload(7, recs[4].id)))
	pass(m, time.Second)
	keys(m, "G")
	if got := pageTexts(m); !m.pv.bottom || !slices.Equal(got, []string{"m5-1"}) || len(uploadsShown(m)) != 1 {
		t.Fatalf("not at the bottom, on m5-1 with an upload's row under it:\n%s", plainScreen(m))
	}
	for i := 0; ; i++ {
		before := plainScreen(m)
		keys(m, "b")
		if plainScreen(m) == before || m.pv.bottom {
			t.Fatalf("b %d does not move up:\n%s\nthen\n%s", i, before, plainScreen(m))
		}
		if slices.Contains(pageTexts(m), texts[0]) {
			return
		}
	}
}

// p on a file message of which Space left only the start in view shows the
// picture, and it stays whole in view, also when a message comes, whose newer
// row takes the pane's last row.
func TestPageThenPreviewShowsPicture(t *testing.T) {
	tried := 0
	for h := 1; h < 30; h++ {
		recs := []rec{picRec(0, "start"), picRec(1, strings.TrimSuffix(strings.Repeat("line\n", h), "\n")),
			picRec(2, "the file", pics("a")...)}
		for i := 3; i < 40; i++ {
			recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
		}
		m, _ := picShell(Options{}, 100, 20, recs...)
		keys(m, "esc", "g", "space")
		if _, b, top, n := selRows(t, m); index(m.items(), m.pv.sel) != 2 || b < top+n {
			continue
		}
		tried++
		whole := func(step string, over int) {
			t.Helper()
			if a, b, top, n := selRows(t, m); a < top || b >= top+n-over {
				t.Errorf("%d lines above: %s: rows %d to %d, the view from %d has %d:\n%s", h, step, a, b, top, n-over, plainScreen(m))
			}
		}
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		whole("the picture", 0)
		if len(m.View().Images) != 1 {
			t.Fatalf("no picture:\n%s", plainScreen(m))
		}
		feed(m, tea.FocusMsg{})
		whole("the next update", 0)
		feed(m, serverMsg{0, viewOf(append(slices.Clone(recs), picRec(41, "one more"))...)})
		has(t, "a message", m, "1 newer message")
		whole("a message", 1)
	}
	if tried == 0 {
		t.Error("Space never left only the start of the file's message in view")
	}
}

// Two messages that came, of one author, with the newer row over the first
// and the second right under it, and uploads' rows after them: Space shows
// the first before the pane goes to its bottom, where the uploads fill it
// (F1). So it does the first of two lines of the newest message, and the
// header of one.
func TestPageShowsTheRowUnderTheNewerRow(t *testing.T) {
	const n = 4
	for _, tc := range []struct {
		name   string
		h      int // the lines of the message above
		author int // of the ones that came: that one's (1), or another
		texts  []string
		first  string // on the row under the newer row
		came   bool   // a message comes then, no Space
	}{
		{"two messages", 6, 1, []string{"m2-1", "m3-1"}, "m2-1", false},
		{"two messages, then one more", 6, 1, []string{"m2-1", "m3-1"}, "m2-1", true},
		{"two lines", 5, 1, []string{"m2-1", "m3-1\nm3-2"}, "m3-1", false},
		{"a header", 5, 0, []string{"m2-1"}, "bob", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The view from g is rows 0 to 3; Space goes on by 2 rows, until
			// what came is one row under it.
			m, recs, _ := pagePane(t, n, 1, tc.h)
			m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
			feed(m, writes(pageUpload(5, 0), pageUpload(6, 0), pageUpload(7, 0)))
			pass(m, time.Second)
			for i, s := range tc.texts {
				recs = append(recs, rec{id: at(0, 8, 2+i), from: recs[tc.author].from, text: s})
			}
			feed(m, serverMsg{0, viewOf(recs...)})
			covered := false
			for i := 0; !m.pv.bottom && i < 20; i++ {
				w, _ := m.paneSize()
				c := m.viewLayout(w, n)
				top := m.paneTop(c, n)
				covered = m.newerIn(c, top, n) > 0 && ownRowsEnd(c, m.items()) == top+n
				keys(m, "space")
			}
			if !covered || !m.pv.bottom {
				t.Fatalf("the bottom was not one row under a view with a newer row: %v\n%s", covered, plainScreen(m))
			}
			if rows := strings.Join(shownRows(m), "\n"); !strings.Contains(rows, tc.first) {
				t.Errorf("Space skips the row with %s:\n%s", tc.first, plainScreen(m))
			}
			pageSel(t, m, "Space")
			if !m.onNewest() {
				t.Errorf("the newest message is not selected:\n%s", plainScreen(m))
			}
			before := shownRows(m)
			pageReactions(m)
			keys(m, "+")
			if m.react == nil {
				t.Fatalf("no picker:\n%s", plainScreen(m))
			}
			pass(m, time.Second)
			keys(m, "esc")
			if got := shownRows(m); !slices.Equal(got, before) {
				t.Errorf("the reaction picker moved the view:\n%s", plainScreen(m))
			}
			feed(m, writes(pageUpload(5, 0), pageUpload(6, 0), pageUpload(7, 0), pageUpload(8, 0)))
			pass(m, time.Second)
			if got := shownRows(m); !slices.Equal(got, before) {
				t.Errorf("an upload's row that came moved the view:\n%s", plainScreen(m))
			}
			// The next Space goes on to the uploads' rows, as many as fit
			// under the newest line; so does a message that comes, to it.
			if tc.came {
				pageCame(m, recs)
				if rows := strings.Join(shownRows(m), "\n"); !strings.Contains(rows, "one more") {
					t.Errorf("the pane does not follow:\n%s", plainScreen(m))
				}
				return
			}
			keys(m, "space")
			if rows := shownRows(m); !strings.Contains(rows[0], pageTexts(m)[0]) || len(uploadsShown(m)) == 0 || !m.pv.bottom {
				t.Errorf("not at the pane's bottom:\n%s", plainScreen(m))
			}
		})
	}
}

// A blank row under the newer row is no row to read: Space goes on to the
// pane's bottom, the upload's row in view, and does not stop at the header
// after the blank row.
func TestPageSkipsBlankRowUnderTheNewerRow(t *testing.T) {
	const n = 4
	// The views are from rows 0, 2, 4, 6 and 8, whose last is row 11: blank,
	// after the second message's line in row 10.
	m, recs, _ := pagePane(t, n, 1, 6)
	m.uploadSent = func(int, uint64) (int64, bool) { return 1, true }
	feed(m, writes(pageUpload(5, 0)))
	pass(m, time.Second)
	feed(m, serverMsg{0, viewOf(append(recs, rec{id: at(0, 8, 2), from: "bob", text: "m2-1"})...)})
	keys(m, "space", "space", "space", "space")
	w, _ := m.paneSize()
	c := m.viewLayout(w, n)
	if r := m.paneTop(c, n) + n - 1; c.rows[r].part != partNone || c.first[2] != r+1 || m.newerIn(c, r-n+1, n) == 0 {
		t.Fatalf("no blank row under the newer row, right above the newest message:\n%s", plainScreen(m))
	}
	keys(m, "space")
	if got := pageTexts(m); !m.pv.bottom || !slices.Equal(got, []string{"m2-1"}) || len(uploadsShown(m)) != 1 {
		t.Errorf("not at the pane's bottom:\n%s", plainScreen(m))
	}
}
