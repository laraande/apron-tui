package ui

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Pictures that open by themselves (slice M4.3b, docs/briefs/M4.3b.md).

// showShell is autoShell with auto_pictures = "show", before the first key.
func showShell(w, h int, recs ...rec) (*Shell, *autoFetch) {
	return autoShell(Options{AutoShow: true}, w, h, recs...)
}

// shownShell is showShell after a key.
func shownShell(w, h int, recs ...rec) (*Shell, *autoFetch) {
	m, f := showShell(w, h, recs...)
	keys(m, "right")
	return m, f
}

// statedAs is pics with og.image's width and height as given; nil leaves one
// out.
func statedAs(width, height any, names ...string) []map[string]any {
	var out []map[string]any
	for _, n := range names {
		img := map[string]any{"url": picOrigin + n}
		if width != nil {
			img["width"] = width
		}
		if height != nil {
			img["height"] = height
		}
		out = append(out, upl(n, picOrigin+n, og(map[string]any{"image": img})))
	}
	return out
}

// stated is statedAs with the size that arrive answers with: a box of 32 by 9.
func stated(names ...string) []map[string]any { return statedAs(320, 180, names...) }

// rowsOf counts the rows of the whole room that are of the picture called
// name, under its card.
func rowsOf(m *Shell, name string) int {
	p := m.panes[m.cur]
	var k previewKey
	found := false
	items := m.items()
	for i := range items {
		for _, f := range m.filesOf(p, &items[i]) {
			if f.url == picOrigin+name {
				k, found = f.key, true
			}
		}
	}
	w, _ := m.paneSize()
	if !found || w <= 0 {
		return 0
	}
	newDay, head := m.groups(p)
	lay := m.lay
	n := 0
	for _, r := range m.layoutItems(p, w, 0, len(p.items), newDay, head, nil, m.clock()).rows {
		if r.preview() && r.file.key == k {
			n++
		}
	}
	m.lay = lay
	return n
}

// picIs is what a picture is: yours as stateOf says, else as picKnown does,
// "+closed" for a closed one, and its rows.
func picIs(m *Shell, name string) string {
	s := picKnown(m, name)
	for _, o := range m.previews {
		if o.url == picOrigin+name {
			s = "yours " + stateOf(m, name)
		}
	}
	if p := m.panes[m.cur]; p != nil && p.view != nil {
		items := m.items()
		for i := range items {
			if items[i].hasFiles() {
				eachFile(p, &items[i], func(f previewFile) {
					if f.url == picOrigin+name && m.isClosed(f.key, f.url) {
						s += "+closed"
					}
				})
			}
		}
	}
	return fmt.Sprintf("%s/%d", s, rowsOf(m, name))
}

func wantIs(t *testing.T, step string, m *Shell, want map[string]string) {
	t.Helper()
	for name, w := range want {
		if got := picIs(m, name); got != w {
			t.Errorf("%s: %s is %s, want %s\n%s", step, name, got, w, plainScreen(m))
		}
	}
}

// C4: the first ten of a message and a notice's open with no key; none under
// a fold, open to read, from ws:// elsewhere or where none can be shown.
func TestAutoShowOpens(t *testing.T) {
	var names []string
	for i := range 12 {
		names = append(names, fmt.Sprint("p", i))
	}
	m, _ := showShell(100, 200, picRec(1, "many", stated(names...)...))
	for i, n := range names {
		want := "none/9"
		if i >= 10 {
			want = "none/0"
		}
		wantIs(t, "before a key", m, map[string]string{n: want})
	}
	m, _ = shownShell(100, 60)
	feed(m, picNotice("n"))
	wantIs(t, "notice", m, map[string]string{"n": "loading/1"})

	m, f := shownShell(100, 60, foldedPic(40, "under"))
	wantAsked(t, "fold", f)
	wantIs(t, "fold", m, map[string]string{"under": "none/0"})

	for name, o := range map[string]Options{"ascii": {AutoShow: true, ASCII: true}, "nocolor": {AutoShow: true, NoColor: true}} {
		m, f := autoShell(o, 100, 30, picRec(1, "x", stated("a")...))
		keys(m, "right")
		wantAsked(t, name, f)
		wantIs(t, name, m, map[string]string{"a": "none/0"})
	}
	m, f = showShell(100, 30, picRec(1, "x", stated("a")...))
	m.servers[0].addr = "ws://chat.example/"
	m.lay = nil
	keys(m, "right")
	wantAsked(t, "ws", f)
	wantIs(t, "ws", m, map[string]string{"a": "none/0"})

	peek, _, _ := readingShell(t, Options{AutoDownload: true, AutoShow: true}, 100, 30)
	pf := &autoFetch{fetcher: &fetcher{}}
	autoHooks(peek, pf)
	peek.hasPreview = func(int, string) bool { return true }
	rr := picRec(1, "x", stated("a")...)
	rr.room = peek.cur.id
	feed(peek, readingEv(peek.cur.id, client.ReadUpToDate), serverMsg{peek.cur.srv, peekView(rr, peek.cur.id)})
	keys(peek, "esc", "up")
	wantAsked(t, "open to read", pf)
	wantIs(t, "open to read", peek, map[string]string{"a": "none/0"})
}

// C5: the rows are there before a picture is in view, none is asked for
// before a row of its card or box is, and no message moves when it comes.
func TestAutoShowScrollBack(t *testing.T) {
	var recs []rec
	for i := range 12 {
		recs = append(recs, picRec(1+2*i, fmt.Sprint("text ", i), stated(fmt.Sprint("p", i))...), picRec(2+2*i, "between"))
	}
	for _, key := range []string{"up", "pgup"} {
		m, f := shownShell(100, 24, recs...)
		for m.previewAsks[0] != nil {
			arrive(t, m)
		}
		if key == "pgup" {
			keys(m, "up")
		}
		for i := range 9 { // above the view, and never in it yet
			wantIs(t, "before it is in view", m, map[string]string{fmt.Sprint("p", i): "none/9"})
		}
		seen := len(f.auto)
		// inView fails for an ask made now whose picture has no row in view.
		inView := func() {
			t.Helper()
			if len(f.auto) == seen {
				return
			}
			seen = len(f.auto)
			k := m.previewAsks[0].key
			w, n := m.paneSize()
			c, top, _, _ := m.paneWindow(w, n)
			if !slices.ContainsFunc(c.rows[top:min(top+n, len(c.rows))], func(r prow) bool { return r.file != nil && r.file.key == k }) {
				t.Fatalf("%s: asked for one out of view after %d asks", key, seen)
			}
		}
		for range 40 {
			keys(m, key)
			inView()
			if m.previewAsks[0] == nil {
				continue
			}
			before := screenRows(m)
			arrive(t, m)
			inView()
			after := screenRows(m)
			for y := range before {
				if strings.Contains(before[y], "text ") && !strings.Contains(after[y], "text ") {
					t.Fatalf("%s: row %d moved: %q to %q", key, y, before[y], after[y])
				}
			}
		}
	}
}

// C6: the stated size keeps the rows; one that does not count keeps one.
func TestN205_StatedSizeKeepsRows(t *testing.T) {
	for name, tc := range map[string]struct {
		w, h any
		rows int
	}{
		"landscape": {640, 360, 11}, "portrait": {300, 900, 12}, "tiny": {10, 20, 1},
		"very large": {100000, 100000, 12}, "zero": {0, 100, 1}, "negative": {-5, 100, 1},
		"fraction": {10.5, 100, 1}, "string": {"640", 360, 1}, "no width": {nil, 360, 1},
		"no height": {640, nil, 1}, "past 64 bits": {hugeNumber, hugeNumber, 1},
		"with a point":    {jsontext.Value("640.0"), jsontext.Value("360.0"), 11},
		"an exponent":     {jsontext.Value("6.4e2"), jsontext.Value("3.6E+2"), 11},
		"below one":       {jsontext.Value("0.0"), jsontext.Value("5e-1"), 1},
		"a huge exponent": {jsontext.Value("1e40"), jsontext.Value("1e999999"), 1},
		"max int64":       {9223372036854775807, 9223372036854775807, 12},
	} {
		m, _ := showShell(100, 40, picRec(1, "x", statedAs(tc.w, tc.h, "a")...))
		if got := rowsOf(m, "a"); got != tc.rows {
			t.Errorf("%s: %d rows, want %d", name, got, tc.rows)
		}
		for _, r := range m.layout(78, 40).rows {
			if r.file != nil && (r.file.cols > 40 || r.file.rows > 12) {
				t.Errorf("%s: box %dx%d", name, r.file.cols, r.file.rows)
			}
		}
	}
}

var hugeNumber = jsontext.Value("1" + strings.Repeat("0", 40))

// C7, C11: another size than stated, and none stated, gets its own box when
// it comes, at the bottom, scrolled back and in the input; a picture opened
// by itself moves neither the selection nor the view to its message.
func TestAutoShowPlaceHeld(t *testing.T) {
	for _, size := range []any{nil, 40} {
		for _, where := range []string{"input", "bottom", "scrolled"} {
			recs := []rec{picRec(1, "one", statedAs(size, size, "a")...)}
			for i := range 30 {
				recs = append(recs, picRec(2+i, fmt.Sprint("later ", i)))
			}
			if where != "scrolled" {
				recs = []rec{picRec(1, "zero"), picRec(2, "one", statedAs(size, size, "a")...), picRec(3, "last")}
			}
			m, _ := shownShell(100, 30, recs...)
			switch where {
			case "bottom":
				keys(m, "up")
			case "scrolled":
				keys(m, "up", "g")
				keys(m, "j")
			}
			before := screenRows(m)
			sel := m.pv.sel
			arrive(t, m)
			after := screenRows(m)
			if m.pv.sel != sel {
				t.Errorf("%v %s: the selection moved", size, where)
			}
			if got := rowsOf(m, "a"); got != 9 {
				t.Errorf("%v %s: %d rows", size, where, got)
			}
			held := "last" // the newest message stays at the bottom
			if where == "scrolled" {
				held = "later 0" // the selected message stays
			}
			if rowWith(m, held) != slices.IndexFunc(before, func(l string) bool { return strings.Contains(l, held) }) {
				t.Errorf("%v %s: %q moved:\n%s\n%s", size, where, held, strings.Join(before, "\n"), strings.Join(after, "\n"))
			}
		}
	}
}

// C8: p with "show" keeps the rows free; with off, download and in a room
// open to read it is as before.
func TestAutoShowYoursKeepsRows(t *testing.T) {
	recs := []rec{picRec(1, "one", stated("a")...)}
	for name, tc := range map[string]struct {
		o    Options
		rows int
	}{
		"off": {Options{}, 1}, "download": {Options{AutoDownload: true}, 1},
		"show": {Options{AutoDownload: true, AutoShow: true}, 9},
	} {
		m, pf := picShell(tc.o, 100, 40, recs...)
		f := &autoFetch{fetcher: pf}
		autoHooks(m, f)
		m.chosen = true
		keys(m, "up")
		if tc.o.AutoShow {
			m.closeByItself(m.filesOf(m.panes[m.cur], &m.items()[0])[0])
			m.lay = nil
		} else if m.previewAsks[0] != nil {
			m.cancelByItself(0)
		}
		keys(m, "p")
		if got := rowsOf(m, "a"); got != tc.rows {
			t.Errorf("%s: %d rows, want %d\n%s", name, got, tc.rows, plainScreen(m))
		}
	}
	// Open to read, with "show": one line until the picture comes.
	m, _ := peekShell(t, picRec(1, "one", stated("a")...))
	keys(m, "esc", "up", "p")
	wantIs(t, "open to read", m, map[string]string{"a": "yours asked/1"})
	has(t, "open to read", m, "loading the preview")
	picAnswer(t, m, pictureSize)
	wantIs(t, "open to read, came", m, map[string]string{"a": "yours drawn/9"})
}

// peekShell is a room open to read, with "show", that holds recs.
func peekShell(t *testing.T, recs ...rec) (*Shell, *autoFetch) {
	t.Helper()
	m, _, _ := readingShell(t, Options{AutoDownload: true, AutoShow: true}, 100, 60)
	pf := &fetcher{}
	f := &autoFetch{fetcher: pf}
	autoHooks(m, f)
	m.hasPreview = func(int, string) bool { return true }
	m.fetchPreview = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		pf.asks = append(pf.asks, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20},
		readingEv(m.cur.id, client.ReadUpToDate), serverMsg{m.cur.srv, peekRecs(m.cur.id, recs...)})
	return m, f
}

// peekRecs is peekView of more than one message.
func peekRecs(room string, recs ...rec) client.RoomView {
	st := store.New(store.Config{History: true})
	for _, r := range recs {
		r.room = room
		st.ApplyMessage([]byte(r.json()))
	}
	return roomViewOf(st, room, "ada")
}

// C9: the first row has the words while the picture loads or waits for its
// turn, and is blank while none may start; each change comes with no key.
func TestAutoShowWords(t *testing.T) {
	words := "loading the preview"
	for _, size := range []any{nil, 320} {
		m, _ := showShell(100, 40, picRec(1, "one", statedAs(size, size, "a", "b")...))
		hasNot(t, "before a key", m, words)
		keys(m, "right")
		if n := strings.Count(plainScreen(m), words); n != 2 {
			t.Errorf("%v: %d words:\n%s", size, n, plainScreen(m))
		}
		for name, block := range map[string]struct{ on, off func() }{
			"focus": {func() { feed(m, tea.BlurMsg{}) }, func() { feed(m, tea.FocusMsg{}) }},
			"idle": {func() { m.now = func() time.Time { return paneNow.Add(time.Hour) }; update(m) },
				func() { m.now = func() time.Time { return paneNow }; keys(m, "right") }},
			"down": {func() { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) },
				func() { feed(m, serverMsg{0, client.StateChanged{State: client.Live}}) }},
		} {
			block.on()
			if n := strings.Count(plainScreen(m), words); n != 1 {
				t.Errorf("%v %s: %d words, the one being fetched keeps its own:\n%s", size, name, n, plainScreen(m))
			}
			block.off()
			if n := strings.Count(plainScreen(m), words); n != 2 {
				t.Errorf("%v %s back: %d words:\n%s", size, name, n, plainScreen(m))
			}
		}
	}
}

// C10: the terminal is asked once, when the first rows are kept free, also
// before a key; its answer works the boxes out again; with no picture it is
// not asked.
func TestAutoShowAsksTheTerminal(t *testing.T) {
	m, _ := showShell(100, 40, picRec(1, "one"))
	update(m)
	if m.imageSupportAsked {
		t.Error("asked with no picture")
	}
	m, _ = showShell(100, 40)
	m.cell, m.imageSupportAsked = image.Point{}, false
	feed(m, serverMsg{0, viewOf(picRec(1, "one", stated("a")...))})
	if !m.imageSupportAsked {
		t.Fatal("not asked before a key")
	}
	if m.askImageSupport() != nil {
		t.Error("asked twice")
	}
	if got := rowsOf(m, "a"); got != 9 {
		t.Errorf("%d rows with 10x20", got)
	}
	keys(m, "right")
	arrive(t, m)
	has(t, "waits for the answer", m, "loading the preview")
	if len(m.View().Images) != 0 {
		t.Error("drawn before the answer")
	}
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 40})
	if got := rowsOf(m, "a"); got != 5 || len(m.View().Images) != 1 {
		t.Errorf("%d rows, %d images\n%s", got, len(m.View().Images), plainScreen(m))
	}
}

// C12: one held back or failed gives its rows back, and says why.
func TestAutoShowHeldAndFailed(t *testing.T) {
	m, _ := shownShell(100, 60, picRec(1, "one", stated("a", "b", "c")...))
	autoAnswer(t, m, 1, client.ErrTooLarge)
	ownNet(t, m)
	autoAnswer(t, m, 1, errors.New("no answer"))
	wantIs(t, "all", m, map[string]string{"a": "held/0", "b": "held/0", "c": "failed/0"})
	has(t, "cards", m, "▤ a  p: try again · large", "▤ b  p: try again · your network", "▤ c  p: try again")
	if noteText(m) != "" {
		t.Errorf("a line: %q", noteText(m))
	}
}

func TestAutoShowGolden(t *testing.T) {
	for name, w := range map[string]int{"wide": 72, "phone": 44} {
		t.Run("held "+name, func(t *testing.T) {
			m, _ := shownShell(w, 30, picRec(1, "one", stated("large.png", "ok.png")...), picRec(2, "two", statedAs(nil, nil, "broken.png")...))
			autoAnswer(t, m, 1, client.ErrTooLarge)
			arrive(t, m)
			autoAnswer(t, m, 1, errors.New("no answer"))
			golden.RequireEqual(t, []byte(plainScreen(m)))
		})
	}
}

// C13: at the total the rows kept free go in one update, one being fetched
// is shown, shown ones stay, a dropped one closes, a ready one opens, and
// the words come once.
func TestAutoShowTotal(t *testing.T) {
	m, f := shownShell(100, 200, picRec(1, "one", stated("a", "b", "c", "d")...))
	arrive(t, m) // a shown
	// b is being fetched; its body passes the total while c and d wait.
	autoAnswer(t, m, autoTotal, client.ErrTooLarge)
	wantIs(t, "total", m, map[string]string{"a": "ready/9", "b": "held/0", "c": "none/0", "d": "none/0"})
	if noteText(m) != autoTotalWords {
		t.Errorf("note %q", noteText(m))
	}
	m.notice = nil
	update(m)
	if noteText(m) != "" || len(f.auto) != 2 {
		t.Errorf("said twice or asked: %q, %v", noteText(m), f.autoURLs())
	}
	m.pictures.Drop(picKey(m, "a"))
	update(m)
	wantIs(t, "dropped", m, map[string]string{"a": "none/0"})

	// One being fetched as the total is reached elsewhere is shown.
	m, _ = shownShell(100, 200, picRec(1, "one", stated("a", "b")...))
	feed(m, previewMsg{srv: 1, n: 99, bytes: autoTotal})
	wantIs(t, "being fetched", m, map[string]string{"a": "loading/9", "b": "none/0"})
	arrive(t, m)
	wantIs(t, "shown", m, map[string]string{"a": "ready/9", "b": "none/0"})

	// A ready one that was closed opens.
	keys(m, "up", "p", "p")
	wantIs(t, "opened", m, map[string]string{"a": "yours drawn/9"})
}

// C14: at 7 rows none opened by itself has rows, at 8 they are back with no
// request; yours stays; the input's height does not count.
func TestAutoShowShortTerminal(t *testing.T) {
	m, f := shownShell(100, 30, picRec(1, "zero"), picRec(2, "one", stated("a", "b")...))
	arrive(t, m)
	arrive(t, m)
	keys(m, "up")
	resize := func(h int) { feed(m, tea.WindowSizeMsg{Width: 100, Height: h}) }
	resize(7)
	wantIs(t, "7", m, map[string]string{"a": "ready/0", "b": "ready/0"})
	has(t, "hint", m, "p: preview")
	n := len(f.auto) + len(f.asks)
	resize(8)
	wantIs(t, "8", m, map[string]string{"a": "ready/9", "b": "ready/9"})
	if len(f.auto)+len(f.asks) != n {
		t.Error("asked again")
	}
	resize(7)
	keys(m, "p")
	resize(30)
	wantIs(t, "yours", m, map[string]string{"a": "yours drawn/9"})

	m, _ = shownShell(100, 9, picRec(1, "one", stated("a")...))
	keys(m, "x")
	keys(m, "ctrl+j", "ctrl+j")
	if got := rowsOf(m, "a"); got != 9 {
		t.Errorf("a tall input: %d rows", got)
	}
}

// C3: r between each two values, with pictures kept free, loading, shown,
// yours and closed: each outcome, the pane's place held, and no request for
// one in memory.
func TestAutoShowReload(t *testing.T) {
	opts := map[string]Options{"off": {}, "download": {AutoDownload: true}, "show": {AutoDownload: true, AutoShow: true}}
	values := []string{"off", "download", "show"}
	names := []string{"closed", "yours", "shown", "load", "kept"}
	for _, from := range values {
		for _, to := range values {
			if from == to {
				continue
			}
			t.Run(from+" to "+to, func(t *testing.T) {
				var recs []rec
				for i := range 100 { // the pane is full
					recs = append(recs, picRec(i, "filler"))
				}
				for i, n := range names {
					recs = append(recs, picRec(200+i, n+" text", stated(n)...))
				}
				recs = append(recs, picRec(300, "last line"))
				m, pf := picShell(opts[from], 100, 200, recs...)
				f := &autoFetch{fetcher: pf}
				autoHooks(m, f)
				keys(m, "right")
				if from != "off" {
					arrive(t, m)
					arrive(t, m)
					arrive(t, m)
				}
				// Yours: p, and its picture where it has to be fetched.
				open := func(name string) {
					if !m.selecting() {
						keys(m, "up")
					}
					m.tapSelect(len(m.items())-len(names)-1+slices.Index(names, name), false)
					keys(m, "p")
				}
				open("yours")
				if from == "show" {
					keys(m, "p") // p closed it: open it again
				}
				if from == "off" {
					picAnswer(t, m, pictureSize)
				}
				open("closed")
				switch from {
				case "off":
					picAnswer(t, m, pictureSize)
					keys(m, "p")
				case "download":
					keys(m, "p")
				}
				asks, auto := len(f.asks), len(f.auto)
				row := rowWith(m, "last line")
				m.applyOptions(opts[to])
				update(m)
				if got := rowWith(m, "last line"); got != row {
					t.Errorf("the newest row moved from row %d to %d:\n%s", row, got, plainScreen(m))
				}
				want := map[string]int{"closed": 0, "yours": 9, "shown": 0, "load": 0, "kept": 0}
				if to == "show" {
					want["shown"], want["load"], want["kept"] = 9, 9, 9
					if from == "off" {
						want["closed"] = 9 // off records nothing
					}
				}
				for name, n := range want {
					if got := rowsOf(m, name); got != n {
						t.Errorf("%s: %d rows, want %d\n%s", name, got, n, plainScreen(m))
					}
				}
				if len(f.asks) != asks || from != "off" && len(f.auto) != auto {
					t.Errorf("a request for one in memory: %v, %v", f.urls(), f.autoURLs())
				}
				switch {
				case to == "off":
					if len(m.auto) != 0 || len(m.closedPics) != 0 || f.liveAuto(0) != 0 {
						t.Errorf("off keeps %d and %d", len(m.auto), len(m.closedPics))
					}
				case from != "off":
					if f.liveAuto(0) != 1 {
						t.Errorf("the one that loads: %d live", f.liveAuto(0))
					}
				}
			})
		}
	}
}

// C15: a closed one stays closed, until p.
func TestAutoShowClosedStays(t *testing.T) {
	recs := []rec{picRec(1, "zero"), picRec(2, "one", stated("a")...)}
	for name, close := range map[string]func(t *testing.T, m *Shell){
		"p": func(_ *testing.T, m *Shell) { keys(m, "up", "p") },
		"tap": func(t *testing.T, m *Shell) {
			y := rowWith(m, "p: close")
			x := strings.Index(screenRows(m)[y], "p: close")
			tap(t, m, ansi.StringWidth(screenRows(m)[y][:x]), y)
		},
		"menu": func(_ *testing.T, m *Shell) {
			keys(m, "up", "enter")
			keys(m, "p")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := shownShell(100, 60, recs...)
			arrive(t, m)
			close(t, m)
			wantIs(t, "closed", m, map[string]string{"a": "ready+closed/0"})
			m.pictures.Drop(picKey(m, "a"))
			update(m)
			// Each step lays the room out anew: it stays closed, with no ask.
			still := func(step, name string) {
				t.Helper()
				if got := rowsOf(m, name); got != 0 || len(f.auto) != 1 || len(f.asks) != 0 {
					t.Errorf("%s: %d rows, asked %v %v:\n%s", step, got, f.autoURLs(), f.urls(), plainScreen(m))
				}
				has(t, step, m, "p: preview")
			}
			log := 100
			edit := func(name string) {
				log++
				one := picRec(2, "one", stated(name)...)
				one.log = one.id + int64(log)
				feed(m, serverMsg{0, viewOf(picRec(1, "zero"), one)})
			}
			still("dropped", "a")
			keys(m, "esc", "ctrl+n")
			keys(m, "ctrl+p")
			still("another room and back", "a")
			edit("a")
			still("a new snapshot", "a")
			edit("a2") // N204: it has an embed_id
			still("a new address", "a2")
			edit("a")
			feed(m, serverMsg{0, viewOf(picRec(1, "zero"))})
			feed(m, serverMsg{0, viewOf(recs...)})
			still("out of memory and back", "a")
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
			feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
			still("a reconnect", "a")
			m.applyOptions(Options{AutoDownload: true})
			m.applyOptions(Options{AutoDownload: true, AutoShow: true})
			update(m)
			still("the setting there and back", "a")
		})
	}
	t.Run("held, opened, closed", func(t *testing.T) {
		m, _ := shownShell(100, 60, recs...)
		autoAnswer(t, m, 1, client.ErrTooLarge)
		keys(m, "up", "p", "p")
		wantIs(t, "closed", m, map[string]string{"a": "held+closed/0"})
		has(t, "reason", m, "p: preview · large")
	})
	t.Run("open to read then joined", func(t *testing.T) {
		all := []rec{picRec(1, "one", stated("closed")...), picRec(2, "two", stated("yours")...), picRec(3, "three", stated("new")...)}
		m, f := peekShell(t, all...)
		keys(m, "esc", "up", "p")
		picAnswer(t, m, pictureSize)
		keys(m, "up", "p", "p")
		wantIs(t, "open to read", m, map[string]string{"closed": "none+closed/0", "yours": "yours drawn/9", "new": "none/0"})
		ref := m.cur
		feed(m, serverMsg{ref.srv, client.RoomList{Listed: true, Rooms: []client.RoomRow{
			{Room: client.Room{ID: "g", Title: "general"}}, {Room: client.Room{ID: ref.id, Title: "Lab"}}}}},
			serverMsg{ref.srv, peekRecs(ref.id, all...)})
		if m.roomOf(ref) == nil {
			t.Fatal("not joined")
		}
		wantIs(t, "joined", m, map[string]string{"closed": "none+closed/0", "yours": "yours drawn/9", "new": "loading/9"})
		wantAsked(t, "joined", f, "new")
	})
	t.Run("p opens with none where in memory", func(t *testing.T) {
		m, f := shownShell(100, 60, recs...)
		arrive(t, m)
		keys(m, "up", "p", "p")
		wantIs(t, "opened", m, map[string]string{"a": "yours drawn/9"})
		if len(f.asks) != 0 || len(f.auto) != 1 {
			t.Errorf("asked: %d, %v", len(f.asks), f.autoURLs())
		}
	})
}

// C16: what was closed is forgotten by off, a sign-out and another account;
// of 1,001 the first; one with no embed_id and another address opens.
func TestAutoShowForgets(t *testing.T) {
	recs := []rec{picRec(1, "one", stated("a")...)}
	for name, do := range map[string]func(m *Shell){
		"off": func(m *Shell) {
			m.applyOptions(Options{})
			m.applyOptions(Options{AutoDownload: true, AutoShow: true})
		},
		"sign-out":        func(m *Shell) { m.dropPanes(0) },
		"another account": func(m *Shell) { feed(m, anotherAccount) },
	} {
		m, _ := shownShell(100, 60, recs...)
		keys(m, "up", "p")
		do(m)
		update(m)
		if len(m.closedPics) != 0 || len(m.closedOrder) != 0 {
			t.Errorf("%s: %d closed", name, len(m.closedPics))
		}
	}
	m, _ := shownShell(100, 60, recs...)
	arrive(t, m)
	keys(m, "up", "p")
	first := picKey(m, "a")
	for i := range maxClosedPictures - 1 {
		m.markClosed(previewKey{id: fmt.Sprint(i), place: -1}, "u")
	}
	wantIs(t, "1,000", m, map[string]string{"a": "ready+closed/0"})
	m.markClosed(previewKey{id: "more", place: -1}, "u")
	update(m)
	m.lay = nil
	if m.isClosed(first, picOrigin+"a") || len(m.closedPics) != maxClosedPictures || rowsOf(m, "a") != 9 {
		t.Errorf("the first is kept: %d, %d rows", len(m.closedPics), rowsOf(m, "a"))
	}
}

// C16: nothing of what you closed is on disk: no code of autoshow.go saves
// or writes, and the saved state doesn't name it (as TestHistoryNotOnDisk).
func TestAutoShowClosedNotOnDisk(t *testing.T) {
	src, err := os.ReadFile("autoshow.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"\"os\"", "State.", "persist", "WriteFile", "Create("} {
		if strings.Contains(string(src), bad) {
			t.Errorf("autoshow.go uses %s", bad)
		}
	}
	m, _ := shownShell(100, 60, picRec(1, "one", stated("secret.png")...))
	var saved []string
	m.servers[0].saved = recordState{set: func(s string) { saved = append(saved, s) }}
	keys(m, "up", "p", "esc", "ctrl+n")
	keys(m, "ctrl+p")
	if len(m.closedPics) != 1 {
		t.Fatalf("%d closed", len(m.closedPics))
	}
	for _, s := range saved {
		if strings.Contains(s, "secret.png") {
			t.Errorf("saved state holds it: %q", s)
		}
	}
}

// B14: with "download" a mark changes nothing: past the last 1,000 the first
// one is still put away, so it is not contacted again by itself.
func TestAutoShowForgottenUnderDownload(t *testing.T) {
	m, f := chosenShell(Options{}, 100, 60, picRec(1, "one", stated("a")...))
	keys(m, "up", "p", "p")
	for i := range maxClosedPictures {
		m.markClosed(previewKey{id: fmt.Sprint(i), place: -1}, "u")
	}
	update(m)
	wantIs(t, "download", m, map[string]string{"a": "away/0"})
	wantAsked(t, "download", f, "a")
}

// D§4.6: a closed picture is remembered in a few bytes, however long its
// address and its id are.
func TestAutoShowClosedBytes(t *testing.T) {
	heap := func() uint64 {
		runtime.GC()
		var s runtime.MemStats
		runtime.ReadMemStats(&s)
		return s.HeapAlloc
	}
	m, _ := shownShell(100, 60)
	before := heap()
	for i := range 64 {
		long := strings.Repeat(fmt.Sprintf("%08d", i), 1<<17) // 1 MiB
		m.markClosed(previewKey{item: itemKey{n: i + 1}, id: long, place: -1}, long)
		m.markClosed(previewKey{item: itemKey{n: i + 1}, place: 0}, long+"x")
	}
	if n := int64(heap()) - int64(before); n > 4<<20 || len(m.closedPics) != 128 {
		t.Errorf("%d closed keep %d bytes", len(m.closedPics), n)
	}
	runtime.KeepAlive(m)
}

// N204: a closed picture is told by its embed_id, whatever its address
// becomes; with none of its own, by its place and its address.
func TestN204_ClosedPictureWithoutItsOwnID(t *testing.T) {
	msg := func(log int64, own bool, name string) rec {
		r := picRec(1, "one", stated(name)...)
		r.log = r.id + log
		if !own {
			delete(r.extra["body"].(map[string]any)["embeds"].([]any)[0].(map[string]any), "embed_id")
		}
		return r
	}
	for _, own := range []bool{true, false} {
		m, _ := shownShell(100, 60, msg(0, own, "a"))
		keys(m, "up", "p")
		feed(m, serverMsg{0, viewOf(msg(1, own, "a"))})
		wantIs(t, fmt.Sprint(own, " the same address"), m, map[string]string{"a": "away+closed/0"})
		feed(m, serverMsg{0, viewOf(msg(2, own, "b"))})
		want := "loading/9"
		if own {
			want = "none+closed/0"
		}
		wantIs(t, fmt.Sprint(own, " another address"), m, map[string]string{"b": want})
	}
}

// scrolledBack is a room of 90 messages scrolled back, with the message
// "target" selected in mid-pane and the pictures of names above it on screen.
func scrolledBack(t *testing.T, o Options, names ...string) (*Shell, *autoFetch) {
	t.Helper()
	var recs []rec
	for i := range 90 {
		recs = append(recs, picRec(i, fmt.Sprint("message ", i)))
	}
	recs[65] = picRec(65, "pictures", stated(names...)...)
	recs[67] = picRec(67, "target")
	m, f := chosenShell(o, 100, 50, recs...)
	keys(m, "up", "g")
	for m.pv.sel != (itemKey{id: store.LogID(at(0, 9, 67))}) {
		keys(m, "down")
	}
	if m.pv.bottom || rowWith(m, "target") < 0 || rowWith(m, "▤ "+names[0]) < 0 {
		t.Fatalf("not scrolled back:\n%s", plainScreen(m))
	}
	return m, f
}

// B10: a server frame that takes the address of a picture opened by itself
// from the list, or puts it back, moves no message.
func TestAutoShowListHoldsThePane(t *testing.T) {
	for _, came := range []bool{false, true} {
		m, _ := scrolledBack(t, Options{AutoShow: true}, "a", "b")
		if came {
			arrive(t, m) // a stays when its address goes
		}
		listed := m.hasPreview
		row := rowWith(m, "target")
		frame := func(step string, want map[string]string) {
			t.Helper()
			m.servers[0].listsMedia = true
			feed(m, mediaFrameEvent())
			wantIs(t, step, m, want)
			if got := rowWith(m, "target"); got != row {
				t.Errorf("%v %s: the selected message moved from row %d to %d:\n%s", came, step, row, got, plainScreen(m))
			}
		}
		a := "none/0"
		if came {
			a = "ready/9"
		}
		m.hasPreview = func(int, string) bool { return false }
		frame("unlisted", map[string]string{"a": a, "b": "none/0"})
		m.hasPreview = listed
		if came {
			frame("listed", map[string]string{"a": a, "b": "loading/9"})
		} else {
			frame("listed", map[string]string{"a": "loading/9", "b": "none/9"})
		}
	}
}

// B10: turning ASCII mode on or off takes the pictures' rows, or brings them
// back, and moves no message.
func TestAutoShowASCIIHoldsThePane(t *testing.T) {
	show := Options{AutoDownload: true, AutoShow: true}
	ascii := show
	ascii.ASCII = true
	m, _ := scrolledBack(t, show, "a", "b")
	arrive(t, m)
	row := rowWith(m, "target")
	for step, o := range []Options{ascii, show, {ASCII: true}, show} {
		m.applyOptions(o)
		update(m)
		if got := rowWith(m, "target"); got != row {
			t.Errorf("step %d: the selected message moved from row %d to %d:\n%s", step, row, got, plainScreen(m))
		}
		want := 9
		if o.ASCII {
			want = 0
		}
		if got := rowsOf(m, "a"); got != want {
			t.Errorf("step %d: %d rows, want %d", step, got, want)
		}
	}
}

// A shown picture whose address left the list is no longer offered once the
// setting closed it, nor asked for by itself.
func TestAutoShowUnlistedThenTheSetting(t *testing.T) {
	for name, o := range map[string]Options{"off": {}, "download": {AutoDownload: true}} {
		m, f := shownShell(100, 60, picRec(1, "one", stated("a")...))
		arrive(t, m)
		unlist(m)
		wantIs(t, name+", shown", m, map[string]string{"a": "ready/9"})
		m.applyOptions(o)
		update(m)
		hasNot(t, name, m, "p: preview", "p: close")
		wantIs(t, name, m, map[string]string{"a": "none/0"})
		wantAsked(t, name, f, "a")
	}
}

// D§9.10: laying the room out judges no address of a dropped picture again.
func TestAutoShowDroppedJudgesNoAddress(t *testing.T) {
	m, _ := shownShell(100, 100, picRec(1, "one", stated("a", "b", "c")...))
	for range 3 {
		arrive(t, m)
	}
	feed(m, tea.BlurMsg{})
	for _, n := range []string{"a", "b", "c"} {
		m.pictures.Drop(picKey(m, n))
	}
	listed, asked := m.hasPreview, 0
	m.hasPreview = func(i int, url string) bool { asked++; return listed(i, url) }
	for range 3 {
		m.lay, m.panes[m.cur].bodies = nil, map[itemKey]paneBody{}
		update(m)
		plainScreen(m)
	}
	wantIs(t, "dropped", m, map[string]string{"a": "dropped/9", "b": "dropped/9", "c": "dropped/9"})
	if asked != 0 {
		t.Errorf("%d addresses judged", asked)
	}
}

// boxOnly makes the terminal so low that, at the newest messages, rows of the
// box of the picture called name are in view and its card is not.
func boxOnly(t *testing.T, m *Shell, name string) {
	t.Helper()
	k := picKey(m, name)
	for h := 40; h >= 12; h-- {
		feed(m, tea.WindowSizeMsg{Width: 100, Height: h})
		w, n := m.paneSize()
		c, top, _, _ := m.paneWindow(w, n)
		card, box := false, false
		for _, r := range c.rows[top:min(top+n, len(c.rows))] {
			if r.file != nil && r.file.key == k {
				card, box = card || !r.preview(), box || r.preview()
			}
		}
		if box && !card {
			return
		}
	}
	t.Fatalf("the box of %s is never in view alone:\n%s", name, plainScreen(m))
}

// B8: a dropped picture keeps its rows, by its own size, also where only its
// box is in view: with the focus away, asked for again and shown again. Where
// it can't be fetched again they go (B11, B12), and it is not asked for.
func TestAutoShowDroppedOnlyTheBoxInView(t *testing.T) {
	for name, size := range map[string][2]any{"right": {320, 180}, "none": {nil, nil}, "wrong": {180, 320}} {
		t.Run(name, func(t *testing.T) {
			start := func() (*Shell, *autoFetch) {
				m, f := shownShell(100, 40, picRec(1, "one", statedAs(size[0], size[1], "a")...), picRec(2, "two"), picRec(3, "last"))
				arrive(t, m)
				boxOnly(t, m, "a")
				wantIs(t, "shown", m, map[string]string{"a": "ready/9"})
				return m, f
			}
			m, f := start()
			row := rowWith(m, "last")
			feed(m, tea.BlurMsg{})
			m.pictures.Drop(picKey(m, "a"))
			update(m)
			wantIs(t, "focus away", m, map[string]string{"a": "dropped/9"})
			feed(m, tea.FocusMsg{})
			wantIs(t, "asked again", m, map[string]string{"a": "loading/9"})
			arrive(t, m)
			wantIs(t, "shown again", m, map[string]string{"a": "ready/9"})
			wantAsked(t, "shown again", f, "a", "a")
			if got := rowWith(m, "last"); got != row {
				t.Errorf("the last message moved from row %d to %d", row, got)
			}

			m, f = start()
			m.autoBytes, m.autoSaid = autoTotal, true
			m.pictures.Drop(picKey(m, "a"))
			update(m)
			wantIs(t, "after the total", m, map[string]string{"a": "none/0"})
			wantAsked(t, "after the total", f, "a")

			m, f = start()
			unlist(m)
			wantIs(t, "unlisted", m, map[string]string{"a": "ready/9"})
			m.pictures.Drop(picKey(m, "a"))
			update(m)
			wantIs(t, "unlisted, dropped", m, map[string]string{"a": "none/0"})
			wantAsked(t, "unlisted, dropped", f, "a")
		})
	}
}

// unlist is a server frame whose list has no address any more.
func unlist(m *Shell) {
	m.hasPreview = func(int, string) bool { return false }
	m.servers[0].listsMedia = true
	feed(m, mediaFrameEvent())
}

// B11: a shown picture whose address left the list is forgotten once it is
// dropped: it is not asked for again, nor is the total said for it.
func TestAutoShowUnlistedDroppedNotAsked(t *testing.T) {
	for _, total := range []bool{false, true} {
		m, f := shownShell(100, 60, picRec(1, "one", stated("a")...))
		arrive(t, m)
		unlist(m)
		if total {
			m.autoBytes = autoTotal
		}
		m.pictures.Drop(picKey(m, "a"))
		update(m)
		wantIs(t, "dropped", m, map[string]string{"a": "none/0"})
		wantAsked(t, "dropped", f, "a")
		if m.previewAsks[0] != nil || m.autoSaid {
			t.Errorf("total %v: asked %v, the total said %v", total, m.previewAsks[0] != nil, m.autoSaid)
		}
	}
}

// B5, B11: where the rows of a dropped picture go and bring another one into
// view, that one is asked for in the same update: at the newest messages it
// comes from above, scrolled back to the oldest from below.
func TestAutoShowRowsGoneBringTheNextIntoView(t *testing.T) {
	inView := func(m *Shell, name string) bool {
		w, n := m.paneSize()
		c, top, _, _ := m.paneWindow(w, n)
		return slices.ContainsFunc(c.rows[top:min(top+n, len(c.rows))], func(r prow) bool {
			return r.file != nil && r.file.url == picOrigin+name
		})
	}
	for _, above := range []bool{true, false} {
		for _, why := range []string{"", heldLarge} { // unlisted; held once
			came := 0
			for h := 10; h <= 40; h++ {
				a, b := picRec(20, "one", stated("a")...), picRec(21, "two", stated("b")...)
				if above {
					a, b = picRec(21, "one", stated("a")...), picRec(20, "two", stated("b")...)
				}
				recs := []rec{a, b}
				if above {
					recs = []rec{b, a, picRec(22, "last")}
				} else {
					for i := range 30 {
						recs = append(recs, picRec(22+i, fmt.Sprint("message ", i)))
					}
				}
				m, f := shownShell(100, h, recs...)
				if !above {
					keys(m, "up", "g")
				}
				if !slices.Equal(f.autoURLs(), []string{"a"}) {
					continue
				}
				arrive(t, m)
				if inView(m, "b") || m.previewAsks[0] != nil {
					continue
				}
				k := picKey(m, "a")
				if m.auto[k].why = why; why == "" {
					m.hasPreview = func(_ int, url string) bool { return url != picOrigin+"a" }
					m.servers[0].listsMedia = true
					feed(m, mediaFrameEvent())
				}
				m.pictures.Drop(k)
				update(m)
				if !inView(m, "b") {
					continue
				}
				came++
				step := fmt.Sprintf("above %v, why %q, height %d", above, why, h)
				wantIs(t, step, m, map[string]string{"b": "loading/9"})
				wantAsked(t, step, f, "a", "b")
			}
			if came == 0 {
				t.Errorf("above %v, why %q: b never came into view", above, why)
			}
		}
	}
}

// B11, B15: where the open pictures are all under the fold, the hint is that
// of the cards above it, and p unfolds and does what it says.
func TestAutoShowOpenUnderTheFold(t *testing.T) {
	for _, tc := range []struct {
		err             error
		card, bar, menu string
	}{
		{errors.New("no"), "▤ a  p: try again", "p try again", "Try the picture again"},
		{client.ErrTooLarge, "▤ a  p: preview · large", "p preview", "Show picture in the room"},
	} {
		m, _ := shownShell(100, 100, aboveTheFold())
		keys(m, "up")
		autoAnswer(t, m, 1, tc.err)
		has(t, "folded", m, "more lines", tc.card)
		pSays(t, "folded", m, tc.bar)
		if got := m.previewWords(); got != tc.menu {
			t.Errorf("the menu says %q, want %q", got, tc.menu)
		}
		keys(m, "p")
		hasNot(t, "p", m, "more lines")
		wantIs(t, "p", m, map[string]string{"a": "yours asked/9", "b": "yours waits/9"})
		pSays(t, "p", m, "p close")
	}
	// With "download" and with "off" as before: no picture opens by itself.
	m, _ := chosenShell(Options{}, 100, 100, aboveTheFold())
	keys(m, "up")
	autoAnswer(t, m, 1, errors.New("no"))
	pSays(t, "download", m, "p try again")
	m, _ = shownShell(100, 100, aboveTheFold())
	keys(m, "up")
	m.applyOptions(Options{})
	update(m)
	pSays(t, "off", m, "p preview")
}

// C17: one shown and one held or failed: p opens the rest, then closes all.
func TestAutoShowRest(t *testing.T) {
	for _, tc := range []struct {
		err  error
		hint string
		word string
	}{
		{client.ErrTooLarge, "p: preview · large", "p preview"},
		{errors.New("no"), "p: try again", "p try again"},
	} {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a", "b", "c")...))
		arrive(t, m)
		autoAnswer(t, m, 1, tc.err) // b; c loads
		keys(m, "up")
		has(t, "hint", m, tc.hint)
		hasNot(t, "not close", m, "p: close")
		if got := m.previewStatus(); got != tc.word {
			t.Errorf("status %q", got)
		}
		if got := m.previewWords(); got != map[string]string{"p preview": "Show picture in the room", "p try again": "Try the picture again"}[tc.word] {
			t.Errorf("the menu says %q", got)
		}
		n := len(f.auto)
		y := rowWith(m, tc.hint)
		x := strings.Index(screenRows(m)[y], "p: ")
		tap(t, m, ansi.StringWidth(screenRows(m)[y][:x]), y)
		if len(f.auto) != n {
			t.Error("a second request by itself")
		}
		has(t, "all open", m, "p: close")
		if len(m.previews) != 3 {
			t.Fatalf("%d yours", len(m.previews))
		}
		picAnswer(t, m, pictureSize) // b
		keys(m, "p")
		for _, name := range []string{"a", "b", "c"} {
			if got := rowsOf(m, name); got != 0 {
				t.Errorf("%s: %d rows", name, got)
			}
		}
	}
	// Beside a closed one alone, p closes.
	m, _ := shownShell(100, 100, picRec(1, "one", stated("a", "b")...))
	arrive(t, m)
	autoAnswer(t, m, 1, client.ErrTooLarge)
	m.markClosed(picKey(m, "b"), picOrigin+"b")
	m.lay, m.panes[m.cur].bodies = nil, map[itemKey]paneBody{}
	update(m)
	keys(m, "up")
	if got := m.previewStatus(); got != "p close" {
		t.Errorf("beside a closed one: %q", got)
	}
	// With the held card under a fold p closes the shown one alone.
	m, _ = shownShell(100, 100, aboveTheFold())
	keys(m, "up")
	arrive(t, m)
	keys(m, "enter", "1") // unfolded: b is fetched
	autoAnswer(t, m, 1, client.ErrTooLarge)
	pSays(t, "unfolded", m, "p preview")
	keys(m, "enter", "1")
	has(t, "folded", m, "more lines", "▤ a  p: close")
	hasNot(t, "folded", m, "▤ b")
	pSays(t, "folded", m, "p close")
	keys(m, "p")
	wantIs(t, "folded, p", m, map[string]string{"a": "ready+closed/0", "b": "held/0"})
	has(t, "folded, p", m, "more lines")
	// Under 8 rows as with "download": p opens all of them as yours.
	m, _ = shownShell(100, 100, picRec(1, "one", stated("a", "b")...))
	arrive(t, m)
	autoAnswer(t, m, 1, client.ErrTooLarge)
	keys(m, "up")
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 7})
	pSays(t, "7 rows", m, "p preview")
	wantIs(t, "7 rows", m, map[string]string{"a": "ready/0", "b": "held/0"})
	keys(m, "p")
	pSays(t, "7 rows, p", m, "p close")
	wantIs(t, "7 rows, p", m, map[string]string{"a": "yours drawn/9", "b": "yours waits/1"})
	keys(m, "p")
	wantIs(t, "7 rows, p twice", m, map[string]string{"a": "ready+closed/0", "b": "held+closed/0"})
	// With download as before.
	m, _ = chosenShell(Options{}, 100, 100, picRec(1, "one", stated("a", "b")...))
	autoAnswer(t, m, 1, client.ErrTooLarge)
	arrive(t, m)
	keys(m, "up", "p")
	if len(m.previews) != 2 {
		t.Errorf("%d", len(m.previews))
	}
}

// aboveTheFold is a message that folds, with the card of a above the fold
// and that of b under it.
func aboveTheFold() rec {
	all := stated("a")
	for i := range 35 {
		all = append(all, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
	}
	return picRec(1, "", append(all, stated("b")...)...)
}

func TestAutoShowRestGolden(t *testing.T) {
	for name, w := range map[string]int{"wide": 72, "phone": 44} {
		t.Run(name, func(t *testing.T) {
			m, _ := shownShell(w, 30, picRec(1, "one", stated("shown.png", "large.png")...))
			arrive(t, m)
			autoAnswer(t, m, 1, client.ErrTooLarge)
			keys(m, "up")
			golden.RequireEqual(t, []byte(plainScreen(m)))
		})
	}
}

// C18: each state of the two tables against each input there. z, above a,
// holds the server's ask until a state needs a's.
func TestAutoShowStates(t *testing.T) {
	setUp := map[string]func(t *testing.T, m *Shell){
		"kept":     func(*testing.T, *Shell) {},
		"fetching": func(t *testing.T, m *Shell) { arrive(t, m) },
		"shown":    func(t *testing.T, m *Shell) { arrive(t, m); arrive(t, m) },
		"dropped": func(t *testing.T, m *Shell) {
			arrive(t, m)
			arrive(t, m)
			feed(m, tea.BlurMsg{})
			m.pictures.Drop(picKey(m, "a"))
		},
		"held":   func(t *testing.T, m *Shell) { arrive(t, m); autoAnswer(t, m, 1, client.ErrTooLarge) },
		"failed": func(t *testing.T, m *Shell) { arrive(t, m); autoAnswer(t, m, 1, errors.New("no")) },
		"closed": func(t *testing.T, m *Shell) { arrive(t, m); arrive(t, m); keys(m, "up", "p") },
		"away":   func(t *testing.T, m *Shell) { arrive(t, m); autoAnswer(t, m, 1, context.Canceled) },
		"yours loading": func(t *testing.T, m *Shell) {
			arrive(t, m)
			keys(m, "up", "p", "p")
		},
		"yours drawn": func(t *testing.T, m *Shell) {
			arrive(t, m)
			arrive(t, m)
			keys(m, "up", "p", "p")
		},
		"yours failed": func(t *testing.T, m *Shell) {
			arrive(t, m)
			keys(m, "up", "p", "p")
			picFail(t, m, "no")
		},
	}
	start := map[string]string{
		"kept": "none/9", "fetching": "loading/9", "shown": "ready/9", "dropped": "dropped/9",
		"held": "held/0", "failed": "failed/0", "closed": "ready+closed/0", "away": "away/0",
		"yours loading": "yours asked/9", "yours drawn": "yours drawn/9", "yours failed": "yours failed/1",
	}
	key := func(k ...string) func(t *testing.T, m *Shell) {
		return func(_ *testing.T, m *Shell) { keys(m, k...) }
	}
	answer := func(err error) func(t *testing.T, m *Shell) {
		return func(t *testing.T, m *Shell) {
			if m.previewAsks[0] == nil || m.previewAsks[0].key != picKey(m, "a") {
				t.Skip("no ask")
			}
			if err == nil {
				arrive(t, m)
				return
			}
			autoAnswer(t, m, 1, err)
		}
	}
	options := func(o Options) func(t *testing.T, m *Shell) {
		return func(_ *testing.T, m *Shell) { m.applyOptions(o); update(m) }
	}
	zed := picRec(1, "zed", stated("z")...)
	again := func(r rec) rec { r.log = r.id + 100; return r }
	toZed := func(m *Shell) {
		if !m.selecting() {
			keys(m, "up")
		}
		keys(m, "up")
	}
	inputs := map[string]func(t *testing.T, m *Shell){
		"p": func(_ *testing.T, m *Shell) {
			if !m.selecting() {
				keys(m, "up") // a's message, the newest
			}
			keys(m, "p")
		},
		"v": func(_ *testing.T, m *Shell) {
			if !m.selecting() {
				keys(m, "up")
			}
			keys(m, "v", "q")
		},
		"away":    func(_ *testing.T, m *Shell) { feed(m, tea.BlurMsg{}) },
		"room":    key("esc", "ctrl+n", "ctrl+p"),
		"comes":   answer(nil),
		"large":   answer(client.ErrTooLarge),
		"network": answer(client.ErrOwnNetwork),
		"fails":   answer(errors.New("no")),
		"ends":    answer(context.Canceled),
		"total": func(_ *testing.T, m *Shell) {
			feed(m, previewMsg{srv: 1, n: 99, bytes: autoTotal})
		},
		"short":    func(_ *testing.T, m *Shell) { feed(m, tea.WindowSizeMsg{Width: 100, Height: 7}) },
		"download": options(Options{AutoDownload: true}),
		"off":      options(Options{}),
		"sign-out": func(_ *testing.T, m *Shell) { m.dropPanes(0); update(m) },
		"p on another": func(_ *testing.T, m *Shell) {
			toZed(m)
			keys(m, "p") // closed
			m.pictures.Drop(picKey(m, "z"))
			keys(m, "p") // yours, to be fetched
		},
		"v on another": func(_ *testing.T, m *Shell) {
			toZed(m)
			m.pictures.Drop(picKey(m, "z"))
			keys(m, "v")
		},
		"down": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		},
		"idle": func(_ *testing.T, m *Shell) {
			m.now = func() time.Time { return paneNow.Add(time.Hour) }
			update(m)
		},
		"list": func(_ *testing.T, m *Shell) {
			m.hasPreview = func(int, string) bool { return false }
			m.servers[0].listsMedia = true
			feed(m, mediaFrameEvent())
		},
		"message goes": func(_ *testing.T, m *Shell) { feed(m, serverMsg{0, viewOf(zed)}) },
		"file goes": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, viewOf(zed, again(picRec(2, "one")))})
		},
		"address goes": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, viewOf(zed, again(picRec(2, "one", stated("a2")...)))})
		},
		"room goes":   func(_ *testing.T, m *Shell) { feed(m, roomsLeft("o")) },
		"no pictures": options(Options{AutoDownload: true, AutoShow: true, ASCII: true}),
	}
	// What makes a's picture go in every state, what you closed staying so.
	goes := []string{"message goes", "file goes", "address goes", "room goes", "no pictures"}
	// What a becomes; "" where the table says it stays as it was.
	want := map[string]map[string]string{
		"kept": {"list": "none/0", "p": "none+closed/0", "total": "none/0", "short": "none/0", "download": "none/0", "off": "none/0", "sign-out": "-"},
		"fetching": {"list": "none/0", "p on another": "none/9", "v on another": "none/9", "p": "away+closed/0", "comes": "ready/9", "large": "held/0", "network": "held/0",
			"fails": "failed/0", "ends": "away/0", "short": "loading/0", "download": "loading/0", "off": "none/0", "sign-out": "-"},
		"shown": {"p": "ready+closed/0", "short": "ready/0", "download": "ready/0", "off": "none/0", "sign-out": "-"},
		"dropped": {"p": "away+closed/0", // the key has it fetched first
			"total": "none/0", "short": "none/0", "download": "none/0",
			"off": "none/0", "sign-out": "-", "v": "loading/9", "room": "loading/9", "list": "none/0"},
		"held":   {"list": "none/0", "p": "yours asked/9", "off": "none/0", "sign-out": "-"},
		"failed": {"list": "none/0", "p": "yours asked/9", "off": "none/0", "sign-out": "-"},
		"closed": {"list": "none+closed/0", "p": "yours drawn/9", "off": "none/0", "sign-out": "-", "room": ""},
		"away":   {"list": "none/0", "p": "yours asked/9", "off": "none/0", "sign-out": "-"},
		"yours loading": {"list": "none/0", "p": "away+closed/0", "comes": "yours drawn/9", "large": "yours failed/1",
			"network": "yours failed/1", "fails": "yours failed/1", "ends": "away/0",
			"short": "yours asked/1", "download": "yours asked/1", "off": "yours asked/1", "sign-out": "-"},
		"yours drawn": {"p": "ready+closed/0", "short": "yours drawn/9", "download": "yours drawn/9",
			"off": "yours drawn/9", "sign-out": "-"},
		"yours failed": {"list": "none/0", "p": "yours asked/9", // tried again
			"off": "yours failed/1", "sign-out": "-"},
	}
	for state, set := range setUp {
		for name, do := range inputs {
			t.Run(state+"/"+name, func(t *testing.T) {
				m, _ := shownShell(100, 100, picRec(1, "zed", stated("z")...), picRec(2, "one", stated("a")...))
				set(t, m)
				before := picIs(m, "a")
				if before != start[state] {
					t.Fatalf("set up %s, want %s\n%s", before, start[state], plainScreen(m))
				}
				k := picKey(m, "a")
				do(t, m)
				if slices.Contains(goes, name) {
					o, e := m.previews[k], m.auto[k]
					if o != nil && o.url == picOrigin+"a" || e != nil && e.url == picOrigin+"a" {
						t.Errorf("still known:\n%s", plainScreen(m))
					}
					if _, kept := m.pictures.Get(k); kept {
						t.Error("its picture is kept")
					}
					if got := m.isClosed(k, picOrigin+"a"); got != (state == "closed") {
						t.Errorf("closed %v", got)
					}
					rows := 9
					if state == "closed" {
						rows = 0
					}
					if got := rowsOf(m, "a2"); name == "address goes" && got != rows {
						t.Errorf("at its new address %d rows, want %d", got, rows)
					}
					return
				}
				w, ok := want[state][name]
				if !ok || w == "" {
					w = before
				}
				if w == "-" {
					// Forgotten; the room in view may open it again.
					if len(m.closedPics) != 0 || len(m.previews) != 0 {
						t.Errorf("kept:\n%s", plainScreen(m))
					}
					return
				}
				if got := picIs(m, "a"); got != w {
					t.Errorf("a is %s, want %s\n%s", got, w, plainScreen(m))
				}
			})
		}
	}
}

// C18: the orders of events.
func TestAutoShowOrders(t *testing.T) {
	two := []rec{picRec(1, "zed", stated("z")...), picRec(2, "one", stated("a")...)}
	t.Run("p on another while one is fetched", func(t *testing.T) {
		m, f := shownShell(100, 100, two...)
		keys(m, "up", "up", "p") // z, fetching: closed
		wantIs(t, "z", m, map[string]string{"z": "away+closed/0", "a": "loading/9"})
		keys(m, "p")
		wantIs(t, "yours", m, map[string]string{"z": "yours asked/9", "a": "none/9"})
		if f.liveAuto(0) != 0 {
			t.Error("a goes on")
		}
		picAnswer(t, m, pictureSize)
		wantIs(t, "again", m, map[string]string{"a": "loading/9"})
	})
	t.Run("an uploading file finishes", func(t *testing.T) {
		r := picRec(1, "one", upl("a", "", nil))
		m, _ := shownShell(100, 60, r)
		wantIs(t, "pending", m, map[string]string{"a": "none/0"})
		done := picRec(1, "one", stated("a")...)
		done.log = done.id + 1
		feed(m, serverMsg{0, viewOf(done)})
		wantIs(t, "finished", m, map[string]string{"a": "loading/9"})
	})
	t.Run("closed, then a later file finishes", func(t *testing.T) {
		m, _ := shownShell(100, 100, picRec(1, "one", stated("a")...))
		arrive(t, m)
		keys(m, "up", "p")
		r := picRec(1, "one", stated("a", "b")...)
		r.log = r.id + 1
		feed(m, serverMsg{0, viewOf(r)})
		wantIs(t, "b", m, map[string]string{"a": "ready+closed/0", "b": "loading/9"})
		has(t, "about b", m, "p: close")
		keys(m, "p")
		wantIs(t, "b closed", m, map[string]string{"b": "away+closed/0"})
		keys(m, "p")
		wantIs(t, "both", m, map[string]string{"a": "yours drawn/9", "b": "yours asked/9"})
	})
	t.Run("B failed as yours, then C held", func(t *testing.T) {
		// C's file still uploads when B is opened.
		r := picRec(1, "one", append(stated("b"), upl("c", "", nil))...)
		m, _ := shownShell(100, 100, r)
		keys(m, "up", "p", "p")
		picFail(t, m, "no answer")
		done := picRec(1, "one", stated("b", "c")...)
		done.log = done.id + 1
		feed(m, serverMsg{0, viewOf(done)})
		autoAnswer(t, m, 1, client.ErrTooLarge)
		wantIs(t, "held", m, map[string]string{"b": "yours failed/1", "c": "held/0"})
		pSays(t, "held", m, "p try again")
		keys(m, "p")
		wantIs(t, "p", m, map[string]string{"b": "yours asked/9", "c": "yours waits/9"})
		pSays(t, "p", m, "p close")
	})
	t.Run("folded, all hidden", func(t *testing.T) {
		m, _ := shownShell(100, 200, foldedPic(40, "a", "b"))
		keys(m, "up", "p")
		if len(m.previews) != 2 {
			t.Errorf("%d yours", len(m.previews))
		}
	})
	t.Run("folded and unfolded", func(t *testing.T) {
		m, f := shownShell(100, 200, picRec(1, strings.TrimSuffix(strings.Repeat("line\n\n", 40), "\n\n"), stated("a")...))
		keys(m, "up")
		fold := foldKey{m.cur, m.pv.sel}
		unfold := func(on bool) {
			m.unfolded = map[foldKey]bool{fold: on}
			m.lay = nil
			update(m)
		}
		unfold(true)
		wantIs(t, "unfolded", m, map[string]string{"a": "loading/9"})
		arrive(t, m)
		unfold(false)
		wantIs(t, "folded", m, map[string]string{"a": "ready/0"})
		unfold(true)
		wantIs(t, "again", m, map[string]string{"a": "ready/9"})
		wantAsked(t, "once", f, "a")
	})
	t.Run("A above the fold, B hidden", func(t *testing.T) {
		m, f := shownShell(100, 100, aboveTheFold())
		keys(m, "up")
		wantIs(t, "folded", m, map[string]string{"a": "loading/9", "b": "none/0"})
		arrive(t, m)
		wantAsked(t, "folded", f, "a")
		pSays(t, "folded", m, "p close")
		keys(m, "p")
		has(t, "closed", m, "more lines")
		wantIs(t, "closed", m, map[string]string{"a": "ready+closed/0", "b": "none/0"})
		keys(m, "enter", "1")
		hasNot(t, "unfolded", m, "more lines")
		wantIs(t, "unfolded", m, map[string]string{"a": "ready+closed/0", "b": "loading/9"})
	})
	t.Run("both shown, then folded; p", func(t *testing.T) {
		m, f := shownShell(100, 100, aboveTheFold())
		keys(m, "up", "enter", "1")
		arrive(t, m)
		arrive(t, m)
		keys(m, "enter", "1")
		wantIs(t, "folded", m, map[string]string{"a": "ready/9", "b": "ready/0"})
		keys(m, "p") // b is not open: it stays as it is
		wantIs(t, "closed", m, map[string]string{"a": "ready+closed/0", "b": "ready/0"})
		keys(m, "enter", "1")
		wantIs(t, "unfolded", m, map[string]string{"a": "ready+closed/0", "b": "ready/9"})
		wantAsked(t, "once each", f, "a", "b")
	})
	t.Run("A shown, B held; p, then B fails as yours", func(t *testing.T) {
		m, _ := shownShell(100, 100, picRec(1, "one", stated("a", "b")...))
		arrive(t, m)
		autoAnswer(t, m, 1, client.ErrTooLarge)
		keys(m, "up", "p")
		picFail(t, m, "no answer")
		has(t, "failed", m, "no preview: no answer")
		pSays(t, "failed", m, "p close")
		keys(m, "p")
		wantIs(t, "both closed", m, map[string]string{"a": "ready+closed/0", "b": "held+closed/0"})
		hasNot(t, "both closed", m, "no preview")
	})
	t.Run("the eleventh", func(t *testing.T) {
		var names []string
		for i := range 10 {
			names = append(names, fmt.Sprint("p", i))
		}
		many := func(names ...string) rec {
			r := picRec(1, "many", stated(names...)...)
			for i, e := range r.extra["body"].(map[string]any)["embeds"].([]any) {
				e.(map[string]any)["embed_id"] = names[i]
			}
			return r
		}
		m, f := shownShell(100, 200, many(names...))
		for range 9 {
			arrive(t, m)
		}
		r := many(append([]string{"new"}, names...)...)
		r.log = r.id + 1
		feed(m, serverMsg{0, viewOf(r)})
		wantIs(t, "p9", m, map[string]string{"p9": "none/0", "new": "loading/9"})
		if f.auto[9].ctx.Err() == nil {
			t.Error("p9's fetch goes on")
		}
	})
	t.Run("the list drops the address before the frame", func(t *testing.T) {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a")...))
		m.hasPreview = func(int, string) bool { return false }
		autoAnswer(t, m, 0, client.ErrNoPreview)
		wantIs(t, "forgotten", m, map[string]string{"a": "none/0"})
		update(m)
		wantAsked(t, "once", f, "a")
	})
	t.Run("shown, then the list drops the address", func(t *testing.T) {
		m, _ := shownShell(100, 100, picRec(1, "one", stated("a")...))
		arrive(t, m)
		m.hasPreview = func(int, string) bool { return false }
		m.servers[0].listsMedia = true
		feed(m, serverMsg{0, client.ServerChanged{}})
		wantIs(t, "stays", m, map[string]string{"a": "ready/9"})
		feed(m, tea.BlurMsg{})
		m.pictures.Drop(picKey(m, "a"))
		update(m)
		wantIs(t, "dropped", m, map[string]string{"a": "none/0"})
	})
	t.Run("kept free, then another size, or none", func(t *testing.T) {
		m, _ := showShell(100, 100, picRec(1, "one", stated("a")...))
		for size, rows := range map[int]int{40: 2, 0: 1} {
			r := picRec(1, "one", statedAs(size, size, "a")...)
			r.log = r.id + int64(size) + 1
			feed(m, serverMsg{0, viewOf(r)})
			wantIs(t, "size", m, map[string]string{"a": fmt.Sprint("none/", rows)})
		}
	})
	t.Run("held, opened, closed beside a shown one", func(t *testing.T) {
		m, _ := shownShell(100, 100, picRec(1, "one", stated("a", "b")...))
		arrive(t, m)
		autoAnswer(t, m, 1, client.ErrTooLarge)
		keys(m, "up", "p")
		m.holdRows(true, func() { m.closeByKey(picKey(m, "b")) })
		update(m)
		wantIs(t, "b closed", m, map[string]string{"a": "yours drawn/9", "b": "held+closed/0"})
		has(t, "beside a shown one", m, "p: close")
		hasNot(t, "no reason", m, "large")
	})
	t.Run("closed while it loads, then the old answer", func(t *testing.T) {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a")...))
		old := m.previewAsks[0]
		keys(m, "up", "p")
		feed(m, previewMsg{srv: 0, n: old.n, bytes: 7, err: context.Canceled})
		wantIs(t, "closed", m, map[string]string{"a": "away+closed/0"})
		if m.autoBytes != 7 || f.liveAuto(0) != 0 {
			t.Errorf("counted %d", m.autoBytes)
		}
	})
	t.Run("under 8 rows while it loads", func(t *testing.T) {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a")...))
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 7})
		arrive(t, m)
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 100})
		wantIs(t, "open", m, map[string]string{"a": "ready/9"})
		wantAsked(t, "once", f, "a")
	})
	t.Run("leave the room and come back", func(t *testing.T) {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a")...))
		arrive(t, m)
		keys(m, "ctrl+n")
		keys(m, "ctrl+p")
		wantIs(t, "there", m, map[string]string{"a": "ready/9"})
		wantAsked(t, "once", f, "a")
	})
}

// C18: a shown one that was dropped is fetched again in view: shown in the
// same rows, held, failed, or put away.
func TestAutoShowDroppedAgain(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "ready/9"}, {client.ErrTooLarge, "held/0"}, {client.ErrOwnNetwork, "held/0"},
		{errors.New("no"), "failed/0"}, {context.Canceled, "away/0"},
	} {
		m, f := shownShell(100, 100, picRec(1, "one", stated("a")...))
		arrive(t, m)
		feed(m, tea.BlurMsg{})
		m.pictures.Drop(picKey(m, "a"))
		update(m)
		wantIs(t, "dropped", m, map[string]string{"a": "dropped/9"})
		hasNot(t, "blank", m, "loading the preview")
		feed(m, tea.FocusMsg{})
		wantIs(t, "asked", m, map[string]string{"a": "loading/9"})
		if tc.err == nil {
			arrive(t, m)
		} else {
			autoAnswer(t, m, 1, tc.err)
		}
		wantIs(t, fmt.Sprint(tc.err), m, map[string]string{"a": tc.want})
		wantAsked(t, "twice", f, "a", "a")
	}
}

// C21: hostile data as the bytes of a picture that opens by itself.
func TestAutoShowHostilePicture(t *testing.T) {
	run := func(body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		defer s.Close()
		sess, err := client.New(client.Config{Address: "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"})
		if err != nil {
			t.Fatal(err)
		}
		url := s.URL + "/pic.png"
		e := upl("pic.png", url, og(map[string]any{"image": map[string]any{"url": url, "width": 320, "height": 180}}))
		m, _ := shownShell(100, 30)
		m.hasPreview = func(_ int, url string) bool { return sess.HasPreview(url) }
		var fetch func() (client.Preview, int64, error)
		m.fetchAuto = func(_ int, ctx context.Context, url string) func() (client.Preview, int64, error) {
			fetch = sess.FetchByItself(ctx, url)
			return fetch
		}
		feed(m, serverMsg{0, viewOf(picRec(1, "x", e), picRec(2, "after the card"))})
		if fetch == nil {
			t.Fatal("not asked")
		}
		p, n, err := fetch()
		feed(m, previewMsg{srv: 0, n: m.previewAsks[0].n, p: p, bytes: n, err: err})
		has(t, "answered", m, "p: try again", "after the card")
		return m.View().Content
	}
	plain := run("name")
	hostile.Check(t, "bytes", run(hostile.All), hostile.Styles(plain))
}

// C19: an update that changes nothing looks at no more files than the laid
// out messages have, and nothing is kept for the others.
func TestAutoShowWork(t *testing.T) {
	var recs []rec
	for i := range 5000 {
		recs = append(recs, picRec(i, "x", stated(fmt.Sprint("p", i))...))
	}
	m, _ := shownShell(100, 30, recs...)
	for m.previewAsks[0] != nil {
		arrive(t, m)
	}
	update(m)
	looked, walked := m.autoLooked, m.filesWalked
	update(m)
	if n := m.autoLooked - looked; n > 30 || m.filesWalked != walked {
		t.Errorf("%d looked at, %d walked", n, m.filesWalked-walked)
	}
	if len(m.auto) > 30 || len(m.closedPics) != 0 || len(m.previews) != 0 {
		t.Errorf("%d known", len(m.auto))
	}
}

// C20: random runs with heights under and over 8, closes, setting changes
// and stated sizes right, wrong and missing.
func TestAutoShowRandomRun(t *testing.T) {
	var recs []rec
	for i := range 30 {
		size := []any{nil, 320, 40}[i%3]
		recs = append(recs, picRec(i, "x", statedAs(size, size, fmt.Sprint("a", i), fmt.Sprint("b", i))...))
	}
	opts := []Options{{}, {AutoDownload: true}, {AutoDownload: true, AutoShow: true}}
	for seed := range 30 {
		r := rand.New(rand.NewPCG(uint64(seed), 2))
		m, f := shownShell(100, 20, recs...)
		asked := map[string]bool{}
		seen := 0
		check := func(step string) {
			if n := f.liveAuto(0) + f.live(0); n > 1 {
				t.Fatalf("seed %d %s: %d live", seed, step, n)
			}
			if a := m.previewAsks[0]; a != nil && a.byItself && !m.viewer.pic.on {
				for _, k := range m.previewsInView {
					o := m.previews[k]
					if _, kept := m.pictures.Get(k); o != nil && o.failed == "" && !(o.got && kept) {
						t.Fatalf("seed %d %s: by itself while yours waits", seed, step)
					}
				}
			}
			for ; seen < len(f.auto); seen++ {
				a := f.auto[seen]
				if m.showActs() && strings.Contains(picIs(m, strings.TrimPrefix(a.url, picOrigin)), "+closed") {
					t.Fatalf("seed %d %s: a closed one asked for %s", seed, step, a.url)
				}
				asked[a.url] = true
			}
			w, n := m.paneSize()
			if w > 0 && n > 0 && m.showActs() {
				c, top, _, _ := m.paneWindow(w, n)
				for _, row := range c.rows[top:min(top+n, len(c.rows))] {
					if x := row.file; x != nil && x.auto && m.isClosed(x.key, x.url) {
						t.Fatalf("seed %d %s: a closed one drawn", seed, step)
					}
				}
			}
		}
		for step := range 150 {
			atBottom := m.pv.bottom
			switch r.IntN(10) {
			case 0:
				keys(m, []string{"up", "down", "g", "G", "j", "k"}[r.IntN(6)])
			case 1:
				keys(m, "p")
			case 2:
				feed(m, tea.WindowSizeMsg{Width: 100, Height: []int{5, 7, 8, 20}[r.IntN(4)]})
			case 3, 4, 5:
				if m.previewAsks[0] != nil {
					autoAnswer(t, m, 10, []error{nil, nil, errors.New("no"), client.ErrTooLarge, client.ErrOverBytes, client.ErrOwnNetwork}[r.IntN(6)])
				}
				if atBottom && !m.pv.bottom {
					t.Fatalf("seed %d step %d: left the bottom", seed, step)
				}
			case 6:
				feed(m, tea.BlurMsg{})
			case 7:
				feed(m, tea.FocusMsg{})
			case 8:
				m.applyOptions(opts[r.IntN(3)])
				update(m)
			}
			check(fmt.Sprint("step ", step))
		}
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 20})
		m.applyOptions(opts[2])
		feed(m, tea.FocusMsg{})
		keys(m, "i", "right")
		for range 200 {
			if m.previewAsks[0] == nil {
				break
			}
			arrive(t, m)
		}
		for _, k := range m.previewsInView {
			o, e := m.previews[k], m.auto[k]
			closed := m.isClosed(k, "") // each file has its embed_id
			if _, kept := m.pictures.Get(k); o == nil && e == nil && !closed || o != nil && o.failed == "" && !(o.got && kept) {
				t.Fatalf("seed %d: in view and not known:\n%s", seed, plainScreen(m))
			}
		}
	}
}

// C21: hostile data in what the server names, all opened by itself.
func TestAutoShowHostile(t *testing.T) {
	run := func(bad string) []string {
		e := upl(bad+"T", picOrigin+"a", og(map[string]any{"image": map[string]any{"url": picOrigin + bad, "width": bad, "height": bad}}))
		r := picRec(1, "x", e)
		r.extra["body"].(map[string]any)["embeds"].([]any)[0].(map[string]any)["embed_id"] = bad
		m, f := shownShell(160, 40, r, picRec(2, "after the card"))
		if len(f.auto) != 1 {
			t.Fatalf("%d asked", len(f.auto))
		}
		out := []string{m.View().Content}
		autoAnswer(t, m, 1, errors.New("bad "+bad))
		has(t, "after", m, "after the card")
		return append(out, m.View().Content)
	}
	plain := run("name")
	for i, s := range run(hostile.All) {
		hostile.Check(t, fmt.Sprint(i), s, hostile.Styles(plain[i]))
	}
}

// C2: the Preferences show the value "show".
func TestAutoShowPrefs(t *testing.T) {
	o := noFile(true, starter)
	o.AutoDownload, o.AutoShow = true, true
	o.Prefs.AutoPictures, o.Prefs.Found = "show", true
	m := prefsShell(o, 100, 100)
	keys(m, "f2")
	want := "auto_pictures show config.toml"
	if s := strings.Join(strings.Fields(plainScreen(m)), " "); !strings.Contains(s, want) {
		t.Errorf("no %q:\n%s", want, plainScreen(m))
	}
}
