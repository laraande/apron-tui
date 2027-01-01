package ui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// A row for each file of a message (slice M4.2b3, docs/briefs/M4.2b3.md).

// filesShell is rowShell where the bytes and the cancels are told by write
// and place: a ref that sent lacks runs no more, or waits.
type filesShell struct {
	*Shell
	sent      map[client.UploadRef]int64
	asked     []client.UploadRef // UploadSent's calls
	cancelled []client.UploadRef
}

func newFilesShell(o Options, w, h int) *filesShell {
	m, _ := rowShell(o, w, h)
	f := &filesShell{Shell: m, sent: map[client.UploadRef]int64{}}
	f.wire()
	return f
}

func (f *filesShell) wire() {
	f.uploadSent = func(_ int, key uint64, place int) (int64, bool) {
		ref := client.UploadRef{Key: key, Place: place}
		f.asked = append(f.asked, ref)
		n, ok := f.sent[ref]
		return n, ok
	}
	f.uploadCancel = func(_ int, key uint64, place int) bool {
		f.cancelled = append(f.cancelled, client.UploadRef{Key: key, Place: place})
		return true
	}
}

// fileUp is the write of the file at place of post key in #general, of
// message id (0: none).
func fileUp(key uint64, place int, name string, id int64, waiting bool) client.Upload {
	u := write(key, name, 820, id)
	u.Place, u.Waiting = place, waiting
	return u
}

// threeFiles are a.png, running, and b.png and c.png, waiting, of post 1.
func threeFiles(id int64) []client.Upload {
	return []client.Upload{fileUp(1, 0, "a.png", id, false), fileUp(1, 1, "b.png", id, true), fileUp(1, 2, "c.png", id, true)}
}

func failedEnd(u client.Upload, err error) client.UploadEnd {
	u.Waiting = false
	return client.UploadEnd{Upload: u, Err: err}
}

// start lists ups and gives them their rows.
func (f *filesShell) start(ups ...client.Upload) {
	for _, u := range ups {
		if !u.Waiting {
			f.sent[client.UploadRef{Key: u.Key, Place: u.Place}] = 5
		}
	}
	feed(f.Shell, writes(ups...))
	pass(f.Shell, time.Second)
}

// red are the pane's red rows' first lines, in order.
func red(m *Shell) []string {
	var out []string
	for _, l := range shownRows(m) {
		if strings.Contains(l, "was not sent") || strings.Contains(l, "may not have been sent") {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

// fileRows are the pane's rows of files, running, waiting and red, by name.
func fileRows(m *Shell) []string {
	var out []string
	for _, it := range m.items() {
		switch {
		case it.write != nil:
			out = append(out, it.write.Name)
		case it.lost != nil:
			out = append(out, "red "+it.lost.name.String())
		}
	}
	return out
}

func (f *filesShell) selectFile(t *testing.T, name string) {
	t.Helper()
	past(f.Shell)
	if !f.selecting() {
		keys(f.Shell, "up")
	}
	keys(f.Shell, "G")
	for range 60 {
		it := f.selItem()
		if it != nil && (it.write != nil && it.write.Name == name || it.lost != nil && it.lost.name.String() == name) {
			past(f.Shell)
			return
		}
		keys(f.Shell, "k")
	}
	t.Fatalf("no row of %s:\n%s", name, plainScreen(f.Shell))
}

// C1 (B1, B2): three rows after a second, none before; a message done within
// it has none; one ended and not told yet holds up no other.
func TestFileRowsComeTogether(t *testing.T) {
	f := newFilesShell(Options{}, 100, 30)
	f.sent[client.UploadRef{Key: 1}] = 5
	feed(f.Shell, writes(threeFiles(adaMsg)...))
	pass(f.Shell, 900*time.Millisecond)
	if got := uploadsShown(f.Shell); len(got) != 0 {
		t.Fatalf("before a second: %q", got)
	}
	pass(f.Shell, 100*time.Millisecond)
	want := []string{"  ↑ a.png  5 of 820 B", "  ↑ b.png  waiting its turn", "  ↑ c.png  waiting its turn"}
	if got := uploadsShown(f.Shell); !slices.Equal(got, want) {
		t.Errorf("after a second: %q", got)
	}

	f = newFilesShell(Options{}, 100, 30)
	feed(f.Shell, writes(threeFiles(adaMsg)...))
	feed(f.Shell, writes())
	pass(f.Shell, 2*time.Second)
	if got := uploadsShown(f.Shell); len(got) != 0 {
		t.Errorf("all done within the second: %q", got)
	}

	// The first has ended in the session, its end not told: no bytes.
	f = newFilesShell(Options{}, 100, 30)
	feed(f.Shell, writes(threeFiles(adaMsg)...))
	pass(f.Shell, time.Second)
	if got := uploadsShown(f.Shell); !slices.Equal(got, want[1:]) {
		t.Errorf("the first ended: %q", got)
	}
}

// C2 (B2, B3, B6): the rows under their message and at the bottom, one red.
func TestFileRowsGolden(t *testing.T) {
	for _, w := range []int{100, 40} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			f := newFilesShell(Options{}, w, 30)
			under, bottom := threeFiles(adaMsg), threeFiles(0)
			for k := range bottom {
				bottom[k].Key, bottom[k].Name = 2, "d"+bottom[k].Name
			}
			under[0].Waiting, under[1].Waiting = false, false
			f.start(append(slices.Clone(under), bottom...)...)
			feed(f.Shell, uploadEnds(append([]client.Upload{under[0], under[2]}, bottom[1:]...),
				failedEnd(under[1], errFull), failedEnd(bottom[0], errFull)))
			if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png", "red b.png", "c.png", "red da.png", "db.png", "dc.png"}) {
				t.Errorf("order %q", got)
			}
			checkGrid(t, f.Shell, w, 30)
			golden.RequireEqual(t, []byte(screen(f.Shell)))
		})
	}
}

// C3 (B2): the short words and the cut name at every width, and no row is
// wider than the pane.
func TestFileRowWaitingWidths(t *testing.T) {
	long := "a-very-long-name-of-a-screenshot.png"
	m := &Shell{}
	for _, name := range []string{long, "b.png", "1234567.png", "世界世界世界世界世界.png"} {
		w := &upWrite{Upload: client.Upload{Name: name, Size: 2_100_000, Waiting: true}}
		for width := 1; width <= 80; width++ {
			l := m.uploadRowLine(w, width)
			if got := l.fit(width).width(); got != width {
				t.Fatalf("%q at %d: %d cells", name, width, got)
			}
			// Below 4 cells the two cells of the margin are all there is.
			if width >= 4 && l.width() > width {
				t.Errorf("%q at %d: %d cells", name, width, l.width())
			}
			drawn := linePlain(l)
			short := strings.HasSuffix(drawn, "  waiting")
			left := width - 2 - 2 - 2 - len("waiting its turn")
			nameW := sanitize.StringWidth(name)
			// From 17 cells on, 4 are left for the name beside `waiting`.
			switch wantShort := nameW > left && left < 8; {
			case wantShort && width >= 17 && !short:
				t.Errorf("%q at %d: not the short words: %q", name, width, drawn)
			case !wantShort && !strings.HasSuffix(drawn, "  waiting its turn"):
				t.Errorf("%q at %d: not the long words: %q", name, width, drawn)
			}
		}
	}
	for width, want := range map[int]string{
		60: "  ↑ a-very-long-name-of-a-screenshot.png  waiting its turn",
		30: "  ↑ a-very-…  waiting its turn",
		29: "  ↑ a-very-long-nam…  waiting",
		17: "  ↑ a-v…  waiting",
		16: "  ↑ a-very-long…",
	} {
		w := &upWrite{Upload: client.Upload{Name: long, Size: 2_100_000, Waiting: true}}
		if got := linePlain(m.uploadRowLine(w, width)); got != want {
			t.Errorf("%d: %q, want %q", width, got, want)
		}
	}
}

// C4 (B2): a file that starts keeps the waiting words until its bytes were
// read, then says them at once, on the same row.
func TestFileRowStarts(t *testing.T) {
	f := newFilesShell(Options{}, 100, 30)
	f.start(threeFiles(adaMsg)...)
	f.selectFile(t, "b.png")
	sel := f.pv.sel
	next := []client.Upload{fileUp(1, 1, "b.png", adaMsg, false), fileUp(1, 2, "c.png", adaMsg, true)}
	feed(f.Shell, writes(next...))
	want := []string{"▶ ↑ b.png  waiting its turn"}
	if got := markedRows(f.Shell); !slices.Equal(got, want) || f.pv.sel != sel {
		t.Fatalf("started, not read: %q", got)
	}
	f.sent[client.UploadRef{Key: 1, Place: 1}] = 7
	feed(f.Shell, outTickMsg{}) // no second to wait again
	if got := markedRows(f.Shell); !slices.Equal(got, []string{"▶ ↑ b.png  7 of 820 B"}) || f.pv.sel != sel {
		t.Errorf("read: %q", got)
	}
}

// C5 (B3): no two rows share a key, over many keys and all ten places, and
// they sort by entry, then place.
func TestFileRowKeys(t *testing.T) {
	msg := store.LogID(adaMsg)
	var keyList []uint64
	for k := range 200 {
		keyList = append(keyList, uint64(k+1))
	}
	keyList = append(keyList, 1000, 65536, 1_000_000)
	p := &paneData{parsed: map[store.LogID]parsedMsg{msg: {}}}
	for _, key := range keyList {
		e := client.OutboxEntry{Key: key, Save: &client.SaveInfo{Kind: client.SaveEdit, Message: msg}}
		if key%2 == 0 {
			e = client.OutboxEntry{Key: key, React: &client.ReactInfo{Message: msg}}
		}
		if key%3 == 0 {
			e = post(key, "x", client.Queued) // at the bottom
		}
		p.outs = append(p.outs, outRow{e: e})
		for place := range client.MaxFiles {
			// A key is one post's: its files stand under the message or,
			// without one, at the bottom. Saves' keys are not posts'.
			if key%3 == 0 {
				continue
			}
			u := client.Upload{Key: key + 2_000_000, Place: place}
			if key%2 == 0 {
				u.MessageID = strconv.FormatInt(adaMsg, 10)
			}
			p.ups = append(p.ups, upWrite{Upload: u})
			p.fails = append(p.fails, &failedUpload{key: key + 3_000_000, place: place, msg: msg})
		}
	}
	items := append(p.outItems(), p.uploadItems()...)
	seen := map[itemKey]bool{}
	for _, it := range items {
		if seen[it.key] {
			t.Fatalf("shared key %+v", it.key)
		}
		seen[it.key] = true
		if it.key.id == msg && it.key.sub >= stateSub {
			t.Fatalf("past the state rows: %+v", it.key)
		}
	}
	// By entry, then place, where two rows stand in one place.
	for _, at := range []func(int) itemKey{bottomRow, func(n int) itemKey { return underRow(msg, n) }} {
		last := at(math.MinInt32)
		for _, key := range keyList {
			for _, n := range append([]int{entryAt(key)}, fileAt(key, 0), fileAt(key, 1), fileAt(key, client.MaxFiles-1)) {
				k := at(n)
				if last.cmp(k) >= 0 {
					t.Fatalf("out of order at %d: %+v after %+v", key, k, last)
				}
				last = k
			}
		}
	}
}

// C6 (B4): d and the menu cancel the file of the row alone; a deleted
// message's waiting rows go.
func TestFileRowCancel(t *testing.T) {
	for _, how := range []string{"d", "menu"} {
		f := newFilesShell(Options{}, 100, 30)
		f.start(threeFiles(adaMsg)...)
		f.selectFile(t, "b.png")
		if how == "d" {
			keys(f.Shell, "d")
		} else {
			keys(f.Shell, "enter")
			past(f.Shell)
			keys(f.Shell, "d")
		}
		if !slices.Equal(f.cancelled, []client.UploadRef{{Key: 1, Place: 1}}) {
			t.Fatalf("%s: cancelled %v", how, f.cancelled)
		}
		want := []string{"  ↑ a.png  5 of 820 B", "  ↑ b.png  cancelling…", "  ↑ c.png  waiting its turn"}
		if got := strings.Join(shownRows(f.Shell), "\n"); !strings.Contains(got, strings.Join(want, "\n")) {
			t.Errorf("%s: %s", how, got)
		}
		up := threeFiles(adaMsg)
		feed(f.Shell, uploadEnds([]client.Upload{up[0], up[2]}, cancelled(up[1], context.Canceled, false)))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png", "c.png"}) || noteText(f.Shell) != "b.png cancelled" {
			t.Errorf("%s: rows %q, bar %q", how, got, noteText(f.Shell))
		}
	}
	// The message is deleted: its waiting files end as cancelled ones.
	f := newFilesShell(Options{}, 100, 30)
	up := threeFiles(adaMsg)
	f.start(up...)
	feed(f.Shell, uploadEnds(up[:1], cancelled(up[1], context.Canceled, false), cancelled(up[2], context.Canceled, false)))
	if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png"}) || noteText(f.Shell) != "c.png cancelled" || len(red(f.Shell)) != 0 {
		t.Errorf("deleted: rows %q, bar %q", got, noteText(f.Shell))
	}
}

// C7 (B5): the selection is a file's row: what happens to the others leaves
// it and its menu; its own row going or moving does not.
func TestFileRowSelection(t *testing.T) {
	open := func(name string, id int64) *filesShell {
		f := newFilesShell(Options{}, 100, 30)
		f.start(threeFiles(id)...)
		f.selectFile(t, name)
		keys(f.Shell, "enter")
		if f.msgMenu == nil {
			t.Fatalf("no menu:\n%s", plainScreen(f.Shell))
		}
		return f
	}
	up := threeFiles(adaMsg)
	f := open("c.png", adaMsg)
	sel := f.pv.sel
	feed(f.Shell, uploadEnds(up[1:])) // the first ends
	feed(f.Shell, uploadEnds(up[2:], failedEnd(up[1], errFull)))
	if f.msgMenu == nil || f.pv.sel != sel {
		t.Errorf("menu %v, sel %v:\n%s", f.msgMenu != nil, f.pv.sel != sel, plainScreen(f.Shell))
	}
	if got := fileRows(f.Shell); !slices.Equal(got, []string{"red b.png", "c.png"}) {
		t.Errorf("rows %q", got)
	}

	// Its own row goes, or moves as the message leaves the view or comes
	// into it, as the newest one: the nearest row is the next file's, or, of
	// rows that moved up, the last.
	later := at(4, 15, 0)
	view := func(recs ...rec) func(f *filesShell) {
		return func(f *filesShell) {
			v := viewOf(recs...)
			v.RoomID = "general"
			feed(f.Shell, serverMsg{0, v})
		}
	}
	for name, tc := range map[string]struct {
		id   int64
		do   func(f *filesShell)
		want string
	}{
		"goes":   {adaMsg, func(f *filesShell) { feed(f.Shell, uploadEnds([]client.Upload{up[0], up[2]})) }, "c.png"},
		"leaves": {adaMsg, view(), "a.png"},
		"comes":  {later, view(rec{id: later, from: "ada", name: "Ada", text: "here it is"}), "c.png"},
	} {
		f := open("b.png", tc.id)
		sel := f.pv.sel
		tc.do(f)
		if f.msgMenu != nil || f.pv.sel == sel {
			t.Errorf("%s: menu %v, sel kept %v", name, f.msgMenu != nil, f.pv.sel == sel)
		}
		step(f.Shell, settleTime)
		if it := f.selItem(); it != nil && it.write != nil && it.write.Name == tc.want {
			n := len(f.cancelled)
			m := f.pv.sel
			keys(f.Shell, "d")
			if len(f.cancelled) != n || f.pv.sel != m {
				t.Errorf("%s: a held d cancelled %v", name, f.cancelled)
			}
			step(f.Shell, 2*discardWait)
			keys(f.Shell, "d")
			if len(f.cancelled) != n+1 {
				t.Errorf("%s: d after the wait did nothing", name)
			}
		} else {
			t.Errorf("%s: not on %s:\n%s", name, tc.want, plainScreen(f.Shell))
		}
	}
}

// C8 (B3, B5): scrolled up, the top row and the selection stay as one file's
// row of several goes, comes or turns red.
func TestFileRowsScrolledUp(t *testing.T) {
	for _, at := range []struct {
		name string
		msg  int
	}{{"below", 25}, {"in the view", 2}, {"above", 0}, {"bottom", -1}} {
		m, _, recs := longShell(t, 16)
		m.uploadSent = func(int, uint64, int) (int64, bool) { return 1, true }
		keys(m, "up", "g")
		for range 4 {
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
		top, sel := tops(m)
		check := func(when string) {
			t.Helper()
			gotTop, gotSel := tops(m)
			if gotTop != top || gotSel != sel || strings.Contains(plainScreen(m), "newer") {
				t.Errorf("%s, %s: top %q want %q, sel %v\n%s", at.name, when, gotTop, top, gotSel != sel, plainScreen(m))
			}
		}
		up := threeFiles(id)
		feed(m, writes(up...))
		pass(m, time.Second)
		check("came")
		feed(m, uploadEnds(up[1:]))
		check("one went")
		feed(m, uploadEnds(up[2:], failedEnd(up[1], errors.New("too big"))))
		check("one turned red")
		feed(m, writes(up[2:]...), writes(append(slices.Clone(up[2:]), fileUp(1, 3, "d.png", id, true))...))
		pass(m, time.Second)
		check("one came")
	}
}

// C9 (B6): each failed file has its red row, d and its own coming.
func TestFileRowsFailed(t *testing.T) {
	f := newFilesShell(Options{}, 100, 30)
	up := threeFiles(adaMsg)[:2]
	f.start(up...)
	feed(f.Shell, uploadEnds(nil, failedEnd(up[0], errFull), failedEnd(up[1], errFull)))
	if got := red(f.Shell); len(got) != 2 || !strings.HasPrefix(got[0], "a.png was") || !strings.HasPrefix(got[1], "b.png was") {
		t.Fatalf("red rows %q", got)
	}
	if got := plainScreen(f.Shell); !strings.Contains(got, "2 failed") {
		t.Errorf("count:\n%s", got)
	}
	f.selectFile(t, "a.png")
	keys(f.Shell, "d")
	if got := fileRows(f.Shell); !slices.Equal(got, []string{"red b.png"}) {
		t.Errorf("after d: %q", got)
	}

	f = newFilesShell(Options{}, 100, 30)
	f.start(up...)
	feed(f.Shell, uploadEnds(nil, failedEnd(up[0], errFull), failedEnd(up[1], errFull)))
	f.notice = nil
	feed(f.Shell, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 1, Place: 1}}}})
	if got := fileRows(f.Shell); !slices.Equal(got, []string{"red a.png"}) || noteText(f.Shell) != "b.png was sent after all" {
		t.Errorf("came: %q, %q", got, noteText(f.Shell))
	}
}

// C10 (B7): Try again on the second of three red rows sends the second file
// alone, and the words of its first try coming after all name it alone.
func TestFileRowTryAgain(t *testing.T) {
	m, s, d := uploadShell(t, Options{}, 100, 30)
	for _, n := range []string{"b.png", "c.png"} {
		d.write(t, n, 820)
	}
	names := []string{"a.png", "b.png", "c.png"}
	var ends []client.UploadEnd
	var lines []string
	for place, n := range names {
		lines = append(lines, "/upload "+n)
		ends = append(ends, client.UploadEnd{Upload: client.Upload{Key: 7, Place: place, RoomID: "general", Name: n, Size: 820}, Err: errFull, User: "lars"})
	}
	m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 7}: {lines: lines}}
	feed(m, uploadEnds(nil, ends...))
	past(m)
	keys(m, "esc")
	keys(m, "G")
	keys(m, "k")
	if it := m.selItem(); it == nil || it.lost == nil || it.lost.place != 1 {
		t.Fatalf("not on the second:\n%s", plainScreen(m))
	}
	past(m)
	keys(m, "enter")
	past(m)
	lookDone(t, m, chooseTry(m))
	answerY(m)
	if got := opens(d); !slices.Equal(got, []string{"b.png"}) {
		t.Errorf("opened %q", got)
	}
	if len(s.posts) != 1 || s.posts[0].Text != "" || len(s.posts[0].Files) != 1 || s.posts[0].Files[0].Name != "b.png" {
		t.Fatalf("posts %+v, bar %q", s.posts, noteText(m))
	}
	if got := fileRows(m); !slices.Equal(got, []string{"red a.png", "red c.png"}) {
		t.Errorf("rows %q", got)
	}
	// Another place of the first message is not the one tried again.
	m.notice = nil
	feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 7}}}})
	if noteText(m) != "a.png was sent after all" {
		t.Errorf("the first place: %q", noteText(m))
	}
	m.notice = nil
	feed(m, serverMsg{0, client.OutboxChanged{Came: []client.UploadRef{{Key: 7, Place: 1}}}})
	if noteText(m) != "the first b.png was sent after all" {
		t.Errorf("the tried one: %q", noteText(m))
	}
}

// tenFiles is a post of ten files.
func tenFiles(key uint64, caption string, st client.EntryState) client.OutboxEntry {
	e := post(key, caption, st)
	for k := range 10 {
		e.Post.Files = append(e.Post.Files, client.PostFile{Name: fmt.Sprintf("f%d.png", k), Size: 820, Type: "image/png"})
	}
	return e
}

// C11 (B8): an unsent and a sent row list every file, and a copy takes them
// all; without a caption no empty line.
func TestFileRowsUnsent(t *testing.T) {
	var lines []string
	for k := range 10 {
		lines = append(lines, fmt.Sprintf("▤ f%d.png (820 B)", k))
	}
	list := strings.Join(lines, "\n")
	for _, caption := range []string{"the shots", ""} {
		want := list
		if caption != "" {
			want = caption + "\n" + list
		}
		m, _ := outShell(Options{}, 80, 40)
		feed(m, outboxOf(tenFiles(1, caption, client.Queued)))
		keys(m, "up")
		if got := m.copyText(m.selItem()); got != want {
			t.Errorf("unsent %q: copy %q", caption, got)
		}
		check := func(when string) {
			t.Helper()
			got := plainScreen(m)
			last := -1
			for _, l := range lines {
				at := strings.Index(got, l)
				if at <= last || strings.Count(got, l) != 1 {
					t.Errorf("%s %q: %q out of place:\n%s", when, caption, l, got)
					return
				}
				last = at
			}
		}
		check("unsent")
		if caption != "" {
			golden.RequireEqual(t, []byte(screen(m)))
		}
		m, _ = outShell(Options{}, 80, 40)
		e := tenFiles(1, caption, client.Sending)
		feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: e.Post, MessageID: proto.LogID(at(4, 15, 0)).String()}}, Last: 1}})
		check("sent")
		keys(m, "up")
		if got := m.copyText(m.selItem()); got != want {
			t.Errorf("sent %q: copy %q", caption, got)
		}
	}
}

// C12, N106 (B9): of several files, the one the limits refuse is named.
func TestN106_RefusedFileNamed(t *testing.T) {
	m, _, _ := uploadShell(t, Options{}, 100, 30)
	long := strings.Repeat("n", 100) + ".png"
	three := []client.PostFile{{Name: "a.png"}, {Name: "b.png"}, {Name: long}}
	large := &proto.UploadTooLargeError{Max: 1_000_000}
	for _, tc := range []struct {
		files []client.PostFile
		f     client.Failure
		may   bool
		want  string
	}{
		{three, client.Failure{Limit: large, Place: 1}, false, "failed: b.png: too large for the server now, at most 1.0 MB"},
		{three, client.Failure{Limit: proto.ErrUploadType, Place: 1}, false, "failed: b.png: the server doesn't take this type of file now"},
		{three, client.Failure{Limit: large, Place: 1}, true, "failed: b.png: too large for the server now, at most 1.0 MB; it may have been posted already"},
		{three, client.Failure{Limit: proto.ErrUploadType, Place: 1}, true, "failed: b.png: the server doesn't take this type of file now; it may have been posted already"},
		{three, client.Failure{Limit: proto.ErrUploadType, Place: 2}, false, "failed: " + strings.Repeat("n", 63) + "…: the server doesn't take this type of file now"},
		{three[1:2], client.Failure{Limit: large}, false, "failed: too large for the server now, at most 1.0 MB"},
		{three[1:2], client.Failure{Limit: proto.ErrUploadType}, false, "failed: the server doesn't take this type of file now"},
	} {
		e := post(1, "x", client.Failed)
		e.Post.Files = tc.files
		tc.f.Cause = client.FileRefused
		e.Failure, e.MayBePosted = &tc.f, tc.may
		if got := m.failWords(e); got != tc.want {
			t.Errorf("%q, want %q", got, tc.want)
		}
	}
}

// C13 (B1 to B7): the states of a file's row against what happens.
func TestFileRowStates(t *testing.T) {
	up := threeFiles(adaMsg)
	running := up[0]
	waits := up[1]
	drop := serverMsg{0, client.StateChanged{State: client.Backoff}}
	identity := serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}}

	t.Run("no second yet", func(t *testing.T) {
		f := newFilesShell(Options{}, 100, 30)
		feed(f.Shell, writes(running, waits))
		pass(f.Shell, 900*time.Millisecond)
		feed(f.Shell, drop, identity)
		if got := fileRows(f.Shell); len(got) != 0 {
			t.Errorf("a dropped connection gives rows: %q", got)
		}
		// Both go on, and their second with them.
		f.sent[client.UploadRef{Key: 1}] = 5
		pass(f.Shell, 100*time.Millisecond)
		if got := uploadsShown(f.Shell); !slices.Equal(got, []string{"  ↑ a.png  5 of 820 B", "  ↑ b.png  waiting its turn"}) {
			t.Errorf("after a dropped connection: %q", got)
		}

		f = newFilesShell(Options{}, 100, 30)
		feed(f.Shell, writes(running, waits))
		feed(f.Shell, writes(running))
		pass(f.Shell, 100*time.Millisecond)
		feed(f.Shell, writes())
		if got := fileRows(f.Shell); len(got) != 0 {
			t.Errorf("ended with no row: %q", got)
		}
		feed(f.Shell, writes(running, waits))
		feed(f.Shell, uploadEnds(nil, failedEnd(running, errFull), failedEnd(waits, context.Canceled)))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"red a.png", "red b.png"}) || !strings.Contains(red(f.Shell)[1], "the session ended") {
			t.Errorf("failed: %q %q", got, red(f.Shell))
		}
	})

	t.Run("shown", func(t *testing.T) {
		f := newFilesShell(Options{}, 100, 30)
		f.start(up...)
		feed(f.Shell, drop, identity)
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png", "b.png", "c.png"}) {
			t.Errorf("a dropped connection: %q", got)
		}
		feed(f.Shell, uploadEnds(nil, failedEnd(up[0], context.Canceled), failedEnd(up[1], context.Canceled), failedEnd(up[2], context.Canceled)))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"red a.png", "red b.png", "red c.png"}) {
			t.Errorf("the session ends, in place: %q", got)
		}
		feed(f.Shell, drop, identity)
		if len(red(f.Shell)) != 3 {
			t.Errorf("red rows go: %q", red(f.Shell))
		}
		f.dropUploads(0, nil)
		feed(f.Shell, nil)
		if got := fileRows(f.Shell); len(got) != 0 {
			t.Errorf("dropped: %q", got)
		}
	})

	t.Run("red, the rooms gone", func(t *testing.T) {
		f := newFilesShell(Options{}, 100, 30)
		two := []client.Upload{fileUp(2, 0, "d.png", 0, false), fileUp(2, 1, "e.png", 0, true)}
		f.start(append(threeFiles(adaMsg), two...)...)
		// The ends are told in another order than the rows'.
		var ends []client.UploadEnd
		for _, u := range []client.Upload{two[1], up[2], up[0], two[0], up[1]} {
			ends = append(ends, failedEnd(u, context.Canceled))
		}
		feed(f.Shell, uploadEnds(nil, ends...))
		// No room on the other server either, so that the pane is this one's.
		feed(f.Shell, serverMsg{1, client.StateChanged{State: client.SignedOut, Reason: "denied"}})
		feed(f.Shell, serverMsg{0, client.RoomsListed{}})
		if f.cur != (roomRef{0, ""}) {
			t.Fatalf("not in the server's own pane: %+v", f.cur)
		}
		var want []string
		for _, n := range []string{"a", "b", "c", "d", "e"} {
			want = append(want, n+".png was not sent to #general: the session ended")
		}
		if got := red(f.Shell); !slices.Equal(got, want) {
			t.Errorf("rows %q", got)
		}
	})

	t.Run("cancelling", func(t *testing.T) {
		f := newFilesShell(Options{}, 100, 30)
		f.start(up...)
		f.selectFile(t, "b.png")
		keys(f.Shell, "d")
		keys(f.Shell, "d")
		if len(f.cancelled) != 1 {
			t.Errorf("d again: %v", f.cancelled)
		}
		keys(f.Shell, "enter")
		past(f.Shell)
		keys(f.Shell, "d")
		if noteText(f.Shell) != "already cancelling" || len(f.cancelled) != 1 {
			t.Errorf("the menu: %q", noteText(f.Shell))
		}
		feed(f.Shell, drop, identity)
		feed(f.Shell, uploadEnds([]client.Upload{running}, cancelled(up[1], context.Canceled, false), failedEnd(up[2], errFull)))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png", "red c.png"}) {
			t.Errorf("ended: %q", got)
		}
	})

	t.Run("orders", func(t *testing.T) {
		// The second ends before the first.
		f := newFilesShell(Options{}, 100, 30)
		f.start(up...)
		feed(f.Shell, writes(up[0], up[2]))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"a.png", "c.png"}) {
			t.Errorf("between: %q", got)
		}
		// The first turns red and the next starts in one event.
		f = newFilesShell(Options{}, 100, 30)
		f.start(up...)
		next := fileUp(1, 1, "b.png", adaMsg, false)
		f.sent[client.UploadRef{Key: 1, Place: 1}] = 9
		feed(f.Shell, uploadEnds([]client.Upload{next, up[2]}, failedEnd(up[0], errFull)))
		want := []string{"  ↑ b.png  9 of 820 B", "  ↑ c.png  waiting its turn"}
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"red a.png", "b.png", "c.png"}) || !slices.Equal(uploadsShown(f.Shell), want) {
			t.Errorf("red, then started: %q %q", got, uploadsShown(f.Shell))
		}
		// All fail in one event, in another room's view.
		f = newFilesShell(Options{}, 100, 30)
		f.start(up...)
		f.goTo(roomRef{0, "ops"})
		feed(f.Shell, uploadEnds(nil, failedEnd(up[0], safeget.ErrNoWriteURL), failedEnd(up[1], safeget.ErrNoWriteURL), failedEnd(up[2], safeget.ErrNoWriteURL)))
		if got := noteText(f.Shell); !strings.HasPrefix(got, "3 uploads failed; the last: c.png") {
			t.Errorf("all fail: %q", got)
		}
		// d on a waiting file as it ends otherwise.
		f = newFilesShell(Options{}, 100, 30)
		f.start(up...)
		f.selectFile(t, "b.png")
		f.uploadCancel = func(int, uint64, int) bool { return false }
		keys(f.Shell, "d")
		if noteText(f.Shell) != "too late to cancel: the upload has ended" {
			t.Errorf("too late: %q", noteText(f.Shell))
		}
		// The message's room goes: nothing runs on screen, the red rows go to
		// the first room.
		f = newFilesShell(Options{}, 100, 30)
		ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
		roomGeneral := client.Room{ID: "general", Title: "general", Tracked: true}
		feed(f.Shell, serverMsg{0, client.RoomsListed{Joined: []client.Room{roomGeneral, ops}}})
		gone := threeFiles(0)
		for k := range gone {
			gone[k].RoomID = "ops"
		}
		f.goTo(roomRef{0, "ops"})
		f.start(gone...)
		feed(f.Shell, serverMsg{0, client.RoomsListed{Joined: []client.Room{roomGeneral}}})
		if got := fileRows(f.Shell); len(got) != 0 {
			t.Errorf("room gone: %q", got)
		}
		feed(f.Shell, uploadEnds(gone[1:], failedEnd(gone[0], errFull)))
		if got := fileRows(f.Shell); !slices.Equal(got, []string{"red a.png"}) {
			t.Errorf("room gone, red: %q", got)
		}
		// d as the waiting file starts stops it.
		f = newFilesShell(Options{}, 100, 30)
		f.start(up...)
		f.selectFile(t, "b.png")
		feed(f.Shell, writes(fileUp(1, 1, "b.png", adaMsg, false), up[2]))
		keys(f.Shell, "d")
		if got := markedRows(f.Shell); !slices.Equal(f.cancelled, []client.UploadRef{{Key: 1, Place: 1}}) || !slices.Equal(got, []string{"▶ ↑ b.png  cancelling…"}) {
			t.Errorf("d as it starts: %v %q", f.cancelled, got)
		}
		// A shown waiting file starts and ends before its bytes were read.
		f = newFilesShell(Options{}, 100, 30)
		f.start(up...)
		feed(f.Shell, writes(fileUp(1, 1, "b.png", adaMsg, false), up[2]))
		pass(f.Shell, 2*time.Second)
		if got := uploadsShown(f.Shell); !slices.Equal(got, []string{"  ↑ b.png  waiting its turn", "  ↑ c.png  waiting its turn"}) {
			t.Errorf("never read: %q", got)
		}
		// The message comes into the view: all its rows move together.
		f = newFilesShell(Options{}, 100, 30)
		later := at(4, 15, 0)
		f.start(threeFiles(later)...)
		v := viewOf(rec{id: later, from: "ada", name: "Ada", text: "here it is"}, rec{id: later + 1, from: "bob", name: "Bob", text: "after"})
		v.RoomID = "general"
		feed(f.Shell, serverMsg{0, v})
		got := strings.Join(shownRows(f.Shell), "\n")
		if !strings.Contains(got, "here it is\n  ↑ a.png  5 of 820 B\n  ↑ b.png  waiting its turn\n  ↑ c.png  waiting its turn") {
			t.Errorf("came into view:\n%s", got)
		}
	})

	t.Run("red under another user ID", func(t *testing.T) {
		m, _, _ := uploadShell(t, Options{}, 100, 30)
		m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 7}: {lines: []string{"/upload a.png", "/upload a.png"}}}
		var ends []client.UploadEnd
		for place := range 2 {
			ends = append(ends, client.UploadEnd{Upload: client.Upload{Key: 7, Place: place, RoomID: "general", Name: "a.png"}, Err: errFull, User: "lars"})
		}
		feed(m, uploadEnds(nil, ends...))
		feed(m, identity)
		openMenu(t, m)
		if got := menuWords(m); len(got) == 0 || got[0] != "Try again as @eve" {
			t.Errorf("menu %q", got)
		}
	})

	t.Run("tried one after another", func(t *testing.T) {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		d.write(t, "b.png", 820)
		m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 7}: {lines: []string{"/upload a.png", "/upload b.png"}}}
		var ends []client.UploadEnd
		for place, n := range []string{"a.png", "b.png"} {
			ends = append(ends, client.UploadEnd{Upload: client.Upload{Key: 7, Place: place, RoomID: "general", Name: n, Size: 820}, Err: errFull, User: "lars"})
		}
		feed(m, uploadEnds(nil, ends...))
		for range 2 {
			openMenu(t, m)
			lookDone(t, m, chooseTry(m))
			answerY(m)
		}
		var sent []string
		for _, p := range s.posts {
			sent = append(sent, p.Files[0].Name)
		}
		if !slices.Equal(sent, []string{"b.png", "a.png"}) || len(m.failed) != 0 {
			t.Errorf("sent %q, %d rows", sent, len(m.failed))
		}
	})

	t.Run("a look ends the one still open", func(t *testing.T) {
		m, s, d := uploadShell(t, Options{}, 100, 30)
		d.write(t, "b.png", 820)
		m.uploadNotes = map[replyCopyKey]*uploadNote{{0, 7}: {lines: []string{"/upload a.png", "/upload b.png"}}}
		var ends []client.UploadEnd
		for place, n := range []string{"a.png", "b.png"} {
			ends = append(ends, client.UploadEnd{Upload: client.Upload{Key: 7, Place: place, RoomID: "general", Name: n, Size: 820}, Err: errFull, User: "lars"})
		}
		feed(m, uploadEnds(nil, ends...))
		openMenu(t, m) // b.png's
		first := chooseTry(m)
		past(m)
		keys(m, "k", "enter")
		past(m)
		second := chooseTry(m)
		if m.look == nil || m.look.try == nil || m.look.try.place != 0 {
			t.Fatalf("no look at a.png: bar %q", noteText(m))
		}
		lookDone(t, m, first)
		if m.confirm != nil {
			t.Errorf("the ended look asked %q", askedText(m))
		}
		d.closed(t, len(d.opened)-1)
		lookDone(t, m, second)
		answerY(m)
		if len(s.posts) != 1 || s.posts[0].Files[0].Name != "a.png" {
			t.Errorf("posts %+v", s.posts)
		}
		if got := fileRows(m); !slices.Equal(got, []string{"red b.png"}) {
			t.Errorf("rows %q", got)
		}
	})
}

// C15 (B1, B2): a second asks for the running file's bytes only, once, and a
// waiting row alone builds the pane no second time.
func TestFileRowsWork(t *testing.T) {
	f := newFilesShell(Options{}, 100, 40)
	var ups []client.Upload
	for k := range 10 {
		ups = append(ups, fileUp(1, k, fmt.Sprintf("f%d.png", k), adaMsg, k > 0))
	}
	f.sent[client.UploadRef{Key: 1}] = 5
	feed(f.Shell, writes(ups...))
	f.asked = nil
	pass(f.Shell, time.Second)
	want := []client.UploadRef{{Key: 1}}
	if !slices.Equal(f.asked, want) {
		t.Errorf("asked %v", f.asked)
	}
	keys(f.Shell, "up", "k", "j", "esc")
	if !slices.Equal(f.asked, want) {
		t.Errorf("within the second asked %v", f.asked)
	}
	f.asked = nil
	pass(f.Shell, time.Second)
	if !slices.Equal(f.asked, want) {
		t.Errorf("the next second asked %v", f.asked)
	}

	f = newFilesShell(Options{}, 100, 30)
	feed(f.Shell, writes(fileUp(1, 1, "b.png", adaMsg, true)))
	pass(f.Shell, time.Second)
	rev := f.panes[f.cur].rev
	for range 3 {
		pass(f.Shell, time.Second)
	}
	if got := f.panes[f.cur].rev; got != rev || len(f.asked) != 0 || len(uploadsShown(f.Shell)) != 1 {
		t.Errorf("built %d times more, asked %v", got-rev, f.asked)
	}
}

// C16 (B2, B8, B9; S-M11): a hostile name in a waiting row, in the refusal's
// words and in each line of the unsent row.
func TestFileRowsHostile(t *testing.T) {
	screens := func(bad string) []string {
		var out []string
		draw := func(m *Shell, want string) {
			got := screen(m)
			if n := strings.Count(ansi.Strip(got), "END"); n < 1 || !strings.Contains(ansi.Strip(got), want) {
				t.Errorf("%q not on screen:\n%s", want, ansi.Strip(got))
			}
			out = append(out, got)
		}
		name := bad + "END"
		f := newFilesShell(Options{}, 200, 30)
		f.start(fileUp(1, 0, "a.png", 0, false), fileUp(1, 1, name, 0, true))
		draw(f.Shell, "END  waiting its turn")
		m, _ := outShell(Options{}, 200, 30)
		e := post(1, "", client.Failed)
		e.Post.Files = []client.PostFile{{Name: name, Size: 820}, {Name: name, Size: 820}}
		e.Failure = &client.Failure{Cause: client.FileRefused, Limit: proto.ErrUploadType, Place: 1}
		feed(m, outboxOf(e))
		draw(m, "END: the server doesn't take")
		if n := strings.Count(plainScreen(m), "END (820 B)"); n != 2 {
			t.Errorf("%d lines of files:\n%s", n, plainScreen(m))
		}
		return out
	}
	plain, hard := screens(""), screens(hostile.All)
	for i := range hard {
		hostile.Check(t, "screen "+strconv.Itoa(i), hard[i], hostile.Styles(plain[i]))
	}
}

// orderFile is a file of TestFileRowsOrders, as the session has it.
type orderFile struct {
	u     client.Upload
	state byte // 'w'aits, 'r'uns, 'f'ailed, 0 gone
}

// C14 (B1, B3, B5, B6): over random starts, ends, cancels, files that came,
// room changes and sign-outs, each listed file has one row, each failed one
// a red row until it goes, no two items share a key, and the selection leaves
// a file's row only when that row goes or moves or a key moves it.
func TestFileRowsOrders(t *testing.T) {
	roomGeneral := client.Room{ID: "general", Title: "general", Tracked: true}
	ops := client.Room{ID: "ops", Title: "ops", Tracked: true}
	for seed := range 60 {
		r := rand.New(rand.NewPCG(uint64(seed), 3))
		f := newFilesShell(Options{}, 100, 30)
		feed(f.Shell, serverMsg{0, client.RoomsListed{Joined: []client.Room{roomGeneral, ops}}})
		var files []*orderFile
		var key uint64
		opsThere, adaThere := true, true
		keys(f.Shell, "up")
		pick := func(states string) *orderFile {
			var of []*orderFile
			for _, o := range files {
				if o.state != 0 && strings.IndexByte(states, o.state) >= 0 {
					of = append(of, o)
				}
			}
			if len(of) == 0 {
				return nil
			}
			return of[r.IntN(len(of))]
		}
		send := func(came []client.UploadRef, ends ...client.UploadEnd) {
			var run []client.Upload
			for _, o := range files {
				if o.state == 'w' || o.state == 'r' {
					u := o.u
					u.Waiting = o.state == 'w'
					run = append(run, u)
				}
			}
			feed(f.Shell, serverMsg{0, client.OutboxChanged{Uploads: run, Uploaded: ends, Came: came}})
		}
		end := func(o *orderFile, state byte, err error, cancel bool) client.UploadEnd {
			o.state = state
			e := failedEnd(o.u, err)
			e.Cancelled = cancel
			return e
		}
		var log []string
		for step := range 50 {
			// The selected file's row before the step.
			var was *itemKey
			if it := f.selItem(); it != nil && it.uploadGoes() {
				k := it.key
				was = &k
			}
			moved := false
			op := r.IntN(10)
			log = append(log, fmt.Sprint(op))
			switch op {
			case 0:
				key++
				room, id := "general", []int64{0, adaMsg, bobMsg}[r.IntN(3)]
				if opsThere && r.IntN(4) == 0 {
					room, id = "ops", 0
				}
				for place := range 1 + r.IntN(client.MaxFiles) {
					u := fileUp(key, place, fmt.Sprintf("f%d-%d.png", key, place), id, place > 0)
					u.RoomID = room
					state := byte('w')
					if place == 0 {
						state = 'r'
						f.sent[client.UploadRef{Key: key}] = 5
					}
					files = append(files, &orderFile{u, state})
				}
				send(nil)
			case 1:
				if o := pick("w"); o != nil {
					o.state = 'r'
					f.sent[client.UploadRef{Key: o.u.Key, Place: o.u.Place}] = 6
					send(nil)
				}
			case 2:
				if o := pick("r"); o != nil {
					send(nil, end(o, 0, nil, false))
				}
			case 3:
				if o := pick("rw"); o != nil {
					send(nil, end(o, 'f', errFull, false))
				}
			case 4:
				if o := pick("rw"); o != nil {
					send(nil, end(o, 0, context.Canceled, true))
				}
			case 5:
				if o := pick("f"); o != nil {
					o.state = 0
					send([]client.UploadRef{{Key: o.u.Key, Place: o.u.Place}})
				}
			case 6:
				opsThere = !opsThere
				rooms := []client.Room{roomGeneral}
				if opsThere {
					rooms = append(rooms, ops)
				}
				feed(f.Shell, serverMsg{0, client.RoomsListed{Joined: rooms}})
			case 7:
				adaThere = !adaThere
				recs := []rec{{id: bobMsg, from: "bob", name: "Bob", text: "all quiet on #ops"}}
				if adaThere {
					recs = append([]rec{{id: adaMsg, from: "ada", name: "Ada", text: "deploy is done"}}, recs...)
				}
				v := viewOf(recs...)
				v.RoomID = "general"
				feed(f.Shell, serverMsg{0, v})
			case 8:
				// The session ends, and at times the outbox is dropped.
				var ends []client.UploadEnd
				for _, o := range files {
					if o.state == 'w' || o.state == 'r' {
						ends = append(ends, end(o, 'f', context.Canceled, false))
					}
				}
				send(nil, ends...)
				if r.IntN(2) == 0 {
					f.dropUploads(0, nil)
					feed(f.Shell, nil)
					files = nil
				}
			case 9:
				moved = true
				past(f.Shell)
				keys(f.Shell, []string{"k", "j", "G"}[r.IntN(3)])
			}
			pass(f.Shell, time.Second)
			if f.cur != (roomRef{0, "general"}) || !f.selecting() {
				t.Fatalf("seed %d: left the pane: %v", seed, log)
			}

			rows := map[client.UploadRef]string{}
			seen := map[itemKey]bool{}
			stays := false
			for _, it := range f.items() {
				if seen[it.key] {
					t.Fatalf("seed %d step %d: shared key %+v (%v)", seed, step, it.key, log)
				}
				seen[it.key] = true
				stays = stays || was != nil && it.key == *was && it.uploadGoes()
				var ref client.UploadRef
				var kind string
				switch {
				case it.write != nil:
					ref, kind = client.UploadRef{Key: it.write.Key, Place: it.write.Place}, "write"
				case it.lost != nil:
					ref, kind = client.UploadRef{Key: it.lost.key, Place: it.lost.place}, "red"
				default:
					continue
				}
				if rows[ref] != "" {
					t.Fatalf("seed %d step %d: two rows of %+v (%v)", seed, step, ref, log)
				}
				rows[ref] = kind
			}
			want := map[client.UploadRef]string{}
			for _, o := range files {
				ref := client.UploadRef{Key: o.u.Key, Place: o.u.Place}
				switch {
				case (o.state == 'w' || o.state == 'r') && o.u.RoomID == "general":
					want[ref] = "write"
				case o.state == 'f' && (o.u.RoomID == "general" || !opsThere):
					want[ref] = "red"
				}
			}
			if !maps.Equal(rows, want) {
				t.Fatalf("seed %d step %d: rows %v, want %v (%v)", seed, step, rows, want, log)
			}
			if stays && !moved && f.pv.sel != *was {
				t.Fatalf("seed %d step %d: the selection left %+v for %+v (%v)", seed, step, *was, f.pv.sel, log)
			}
		}
	}
}
