package ui

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The image previews (slice M3.12c2, docs/briefs/M3.12c2.md). The fetch is
// a fake: a test answers a server's ask by hand, so that every order of
// events can be built.

const picOrigin = "https://chat.example/files/"

// picAsk is one ask the fake fetcher took.
type picAsk struct {
	srv int
	url string
	ctx context.Context
}

type fetcher struct {
	asks []picAsk
	// large are the asks for the view's picture (M3.12e1).
	large []picAsk
}

func (f *fetcher) urls() []string {
	var out []string
	for _, a := range f.asks {
		out = append(out, strings.TrimPrefix(a.url, picOrigin))
	}
	return out
}

// live counts server srv's asks that are not cancelled.
func (f *fetcher) live(srv int) int {
	n := 0
	for _, a := range f.asks {
		if a.srv == srv && a.ctx.Err() == nil {
			n++
		}
	}
	return n
}

// picShell is paneShell with a fake fetcher, the terminal's answer given,
// and recs' view.
func picShell(o Options, w, h int, recs ...rec) (*Shell, *fetcher) {
	m := paneShell(o, w, h)
	f := &fetcher{}
	m.hasPreview = func(_ int, url string) bool { return strings.HasPrefix(url, picOrigin) }
	m.fetchPreview = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		f.asks = append(f.asks, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	m.fetchPicture = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		f.large = append(f.large, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	feed(m, serverMsg{0, viewOf(recs...)})
	return m, f
}

// pics is the embeds of files with a preview, one per name.
func pics(names ...string) []map[string]any {
	var out []map[string]any
	for _, n := range names {
		out = append(out, upl(n, picOrigin+n, og(map[string]any{"image": map[string]any{"url": picOrigin + n}})))
	}
	return out
}

// picRec is message n of bob's, with the files of embeds.
func picRec(n int, text string, embeds ...map[string]any) rec {
	r := embedRec(text, embeds...)
	r.id = at(0, 9, n)
	return r
}

// picAnswer gives server 0's ask a picture of size, shrunk as the client
// shrinks one.
func picAnswer(t *testing.T, m *Shell, size image.Point) {
	t.Helper()
	a := m.previewAsks[0]
	if a == nil {
		t.Fatal("no ask to answer")
	}
	img := image.NewRGBA(image.Rect(0, 0, min(size.X, 800), min(size.Y, 480)))
	feed(m, previewMsg{srv: 0, n: a.n, p: client.Preview{Image: img, Size: size}})
}

var pictureSize = image.Pt(320, 180)

func picFail(t *testing.T, m *Shell, why string) {
	t.Helper()
	a := m.previewAsks[0]
	if a == nil {
		t.Fatal("no ask to fail")
	}
	feed(m, previewMsg{srv: 0, n: a.n, err: errors.New(why)})
}

// stateOf is what the preview of the file called name is: closed, waits,
// asked, drawn, dropped or failed.
func stateOf(m *Shell, name string) string {
	for k, o := range m.previews {
		if o.url != picOrigin+name {
			continue
		}
		asking := m.previewAsks[k.ref.srv] != nil && m.previewAsks[k.ref.srv].key == k
		_, held := m.pictures.Get(k)
		switch {
		case o.failed != "":
			return "failed"
		case asking:
			return "asked"
		case o.got && held:
			return "drawn"
		case o.got:
			return "dropped"
		}
		return "waits"
	}
	return "closed"
}

func wantStates(t *testing.T, step string, m *Shell, want map[string]string) {
	t.Helper()
	for name, w := range want {
		if got := stateOf(m, name); got != w {
			t.Errorf("%s: %s is %s, want %s\n%s", step, name, got, w, plainScreen(m))
		}
	}
}

func has(t *testing.T, step string, m *Shell, want ...string) {
	t.Helper()
	s := plainScreen(m)
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("%s: no %q:\n%s", step, w, s)
		}
	}
}

func hasNot(t *testing.T, step string, m *Shell, not ...string) {
	t.Helper()
	s := plainScreen(m)
	for _, w := range not {
		if strings.Contains(s, w) {
			t.Errorf("%s: %q shown:\n%s", step, w, s)
		}
	}
}

// screenRows are the finished screen's rows, unstyled.
func screenRows(m *Shell) []string { return strings.Split(plainScreen(m), "\n") }

// rowWith is the screen row that holds s, -1 for none.
func rowWith(m *Shell, s string) int {
	return slices.IndexFunc(screenRows(m), func(l string) bool { return strings.Contains(l, s) })
}

// C1: a message with text and two pictures, in each state, at 44 and 100
// columns; the rows a picture takes are blank behind the gutter.
func TestPreviewGolden(t *testing.T) {
	r := picRec(1, "before and after", pics("before.png", "after.png")...)
	for _, w := range []int{44, 100} {
		for _, tc := range []struct {
			name string
			do   func(t *testing.T, m *Shell)
		}{
			{"closed", func(*testing.T, *Shell) {}},
			{"loading", func(_ *testing.T, m *Shell) { keys(m, "p") }},
			{"failed and drawn", func(t *testing.T, m *Shell) {
				keys(m, "p")
				picFail(t, m, "the server says 404")
				picAnswer(t, m, pictureSize)
			}},
			{"all failed", func(t *testing.T, m *Shell) {
				keys(m, "p")
				picFail(t, m, "too large")
				picFail(t, m, "no answer")
			}},
			{"both drawn", func(t *testing.T, m *Shell) {
				keys(m, "p")
				picAnswer(t, m, pictureSize)
				picAnswer(t, m, pictureSize)
			}},
		} {
			t.Run(fmt.Sprintf("%d %s", w, tc.name), func(t *testing.T) {
				m, _ := picShell(Options{}, w, 40, r)
				keys(m, "up")
				tc.do(t, m)
				golden.RequireEqual(t, plainScreen(m))
				rows := screenRows(m)
				v := m.View()
				for _, im := range v.Images {
					for y := im.Clip.Min.Y; y < im.Clip.Max.Y; y++ {
						cells := ansi.Cut(rows[y], im.Clip.Min.X, im.Clip.Max.X)
						if strings.TrimSpace(cells) != "" {
							t.Errorf("row %d under a picture holds %q", y, cells)
						}
					}
				}
			})
		}
	}
}

// C2: the hint and what p does, over each mix of two files (B1).
func TestPreviewHintAndKey(t *testing.T) {
	states := []string{"closed", "loading", "drawn", "dropped", "failed"}
	for _, a := range states {
		for _, b := range states {
			t.Run(a+" "+b, func(t *testing.T) {
				m, _ := picShell(Options{}, 100, 60, picRec(1, "x", pics("a", "b")...))
				keys(m, "up")
				p := m.panes[m.cur]
				for i, f := range m.filesOf(p, m.selItem()) {
					switch s := []string{a, b}[i]; s {
					case "loading":
						m.previews[f.key] = &openPreview{url: f.url}
					case "drawn", "dropped":
						m.previews[f.key] = &openPreview{url: f.url, got: true, size: pictureSize}
						if s == "drawn" {
							m.pictures.SetView([]previewKey{f.key})
							m.pictures.Add(f.key, client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 8, 8)), Size: pictureSize})
						}
					case "failed":
						m.previews[f.key] = &openPreview{url: f.url, failed: "no answer"}
					}
				}
				m.lay = nil
				live := a != "closed" && a != "failed" || b != "closed" && b != "failed"
				want := "p: preview"
				switch {
				case live:
					want = "p: close"
				case a == "failed" || b == "failed":
					want = "p: try again"
				}
				has(t, "cards", m, want+" · o: link")
				pSays(t, "cards", m, strings.Replace(want, ":", "", 1))
				if n := strings.Count(plainScreen(m), want+" · o: link"); n != 2 {
					t.Errorf("%d cards with %q", n, want)
				}
				keys(m, "p")
				open := 2
				if live {
					open = 0
				}
				if len(m.previews) != open {
					t.Errorf("%d open after p, want %d", len(m.previews), open)
				}
				for _, o := range m.previews {
					if o.failed != "" {
						t.Error("p left a failed one")
					}
				}
			})
		}
	}
}

// C3: one p opens the first ten files that have a preview; one that
// finishes is not fetched by itself (B2).
func TestPreviewFirstTen(t *testing.T) {
	var names []string
	for i := range 11 {
		names = append(names, fmt.Sprintf("a%02d", i))
	}
	all := pics(names...)
	bare := upl("bare", picOrigin+"bare", nil)
	all = slices.Insert(all, 2, bare)
	pending := slices.Clone(all)
	pending[0] = upl("a00", "", og(map[string]any{"image": map[string]any{"url": picOrigin + "a00"}}))
	m, _ := picShell(Options{}, 100, 200, picRec(1, "x", all...))
	keys(m, "up", "p")
	if len(m.previews) != 10 || stateOf(m, "a10") != "closed" || stateOf(m, "bare") != "closed" {
		t.Errorf("%d open, a10 %s", len(m.previews), stateOf(m, "a10"))
	}
	has(t, "eleventh", m, "▤ a10  o: link", "▤ bare  o: link", "▤ a00  p: close · o: link")
	keys(m, "p")

	// a00 finishes while the others are open.
	r2 := picRec(1, "x", pending...)
	var f *fetcher
	m, f = picShell(Options{}, 100, 200, r2)
	keys(m, "up", "p")
	r3 := picRec(1, "x", all...)
	r3.log = r2.id + 1
	feed(m, serverMsg{0, viewOf(r3)})
	for range 20 {
		if m.previewAsks[0] == nil {
			break
		}
		picAnswer(t, m, image.Pt(8, 8))
	}
	if slices.Contains(f.urls(), "a00") {
		t.Errorf("a00 asked for by itself: %v", f.urls())
	}
	// a10 is now the eleventh and stays, with the hint.
	wantStates(t, "a10 past ten", m, map[string]string{"a00": "closed", "a10": "drawn"})
	has(t, "a10 past ten", m, "▤ a10  p: close · o: link", "▤ a00  p: close · o: link")
	keys(m, "p")
	if len(m.previews) != 0 {
		t.Errorf("p left %d open", len(m.previews))
	}
	has(t, "closed", m, "▤ a10  o: link", "▤ a00  p: preview · o: link")
	keys(m, "p")
	wantStates(t, "p twice", m, map[string]string{"a00": "asked", "a10": "closed"})
}

// C4: where there is nothing to preview p says so, and on state, outbox
// and command rows it does nothing (B3).
func TestPreviewNoPreviewHere(t *testing.T) {
	const words = "no preview in this message"
	deleted := picRec(1, "x", pics("a")...)
	deleted.extra["deleted"] = true
	for name, r := range map[string]rec{
		"no file":      picRec(1, "hello"),
		"no preview":   picRec(1, "x", upl("a", picOrigin+"a", nil)),
		"other origin": picRec(1, "x", upl("a", "https://o.example/a", og(map[string]any{"image": map[string]any{"url": "https://o.example/a"}}))),
		"pending":      picRec(1, "x", upl("a", "", og(map[string]any{"image": map[string]any{"url": picOrigin + "a"}}))),
		"deleted":      deleted,
	} {
		t.Run(name, func(t *testing.T) {
			m, f := picShell(Options{}, 100, 30, r)
			keys(m, "up", "p")
			if noteText(m) != words || len(m.previews) != 0 || len(f.asks) != 0 {
				t.Errorf("note %q, %d open", noteText(m), len(m.previews))
			}
		})
	}
	t.Run("the client's notice", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, picRec(1, "hello"))
		p := m.paneOf(m.cur)
		p.own = append(p.own, ownNote{key: itemKey{store64(at(0, 9, 30)), 1, 0}, at: paneNow, text: "lost"})
		p.dirty = true
		keys(m, "up", "G", "p")
		if it := m.selItem(); it == nil || !it.own {
			t.Fatalf("not on the notice:\n%s", plainScreen(m))
		}
		if noteText(m) != words {
			t.Errorf("note %q", noteText(m))
		}
	})
	t.Run("outbox row", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{post(1, "hi", client.Queued)}}})
		keys(m, "up")
		if it := m.selItem(); it == nil || !it.block() {
			t.Fatalf("not on a block:\n%s", plainScreen(m))
		}
		if cmd := keys(m, "p"); cmd != nil || noteText(m) != "" {
			t.Errorf("note %q", noteText(m))
		}
	})
	t.Run("command echo", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, picRec(1, "hello"))
		p := m.paneOf(m.cur)
		m.seq++
		p.echoes = append(p.echoes, echoNote{key: itemKey{m.noticeAfter(p), m.seq, 0}, at: paneNow, text: "/me waves"})
		p.dirty = true
		keys(m, "up", "G")
		if it := m.selItem(); it == nil || !it.block() {
			t.Fatalf("not on the echo:\n%s", plainScreen(m))
		}
		if cmd := keys(m, "p"); cmd != nil || noteText(m) != "" {
			t.Errorf("note %q", noteText(m))
		}
	})
	for name, tc := range map[string]struct {
		view client.RoomView
		kind store.RowKind
	}{
		"gap row":              {gapView(true, nil), store.RowGap},
		"earlier messages row": {gapView(true, nil), store.RowOlder},
		"failure row":          {failedView(), store.RowFailure},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := picShell(Options{}, 100, 30)
			feed(m, serverMsg{0, tc.view})
			keys(m, "up", "G")
			for i := 0; selKind(m) != tc.kind; i++ {
				if i > 40 {
					t.Fatalf("not on the row:\n%s", plainScreen(m))
				}
				keys(m, "k")
			}
			before := m.View().Content
			if cmd := keys(m, "p"); cmd != nil || noteText(m) != "" || len(f.asks) != 0 || m.View().Content != before {
				t.Errorf("note %q, %d asks:\n%s", noteText(m), len(f.asks), plainScreen(m))
			}
		})
	}
	t.Run("server notice", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30)
		feed(m, picNotice("a"))
		keys(m, "up", "p")
		wantStates(t, "notice", m, map[string]string{"a": "asked"})
		picAnswer(t, m, pictureSize)
		if len(m.View().Images) != 1 {
			t.Errorf("no picture:\n%s", plainScreen(m))
		}
	})
}

// picNotice is a server notice in the room with a file.
func picNotice(name string) serverMsg {
	n := privateNotice("look")
	ev := n.ev.(client.MessageApplied)
	raw, _ := json.Marshal(pics(name)[0])
	ev.Message.Body.Embeds = proto.Some([]jsontext.Value{raw})
	n.ev = ev
	return n
}

// C5: where no picture can be shown there is no hint and no request, and
// ASCII mode closes what is open (B4).
func TestPreviewNoColors(t *testing.T) {
	const words = "no preview: this terminal can't show one"
	r := picRec(1, "x", pics("a", "b")...)
	for name, o := range map[string]Options{"ascii": {ASCII: true}, "NO_COLOR": {NoColor: true}, "no colors": {}} {
		t.Run(name, func(t *testing.T) {
			m, f := picShell(o, 100, 30, r)
			if name == "no colors" {
				feed(m, tea.ColorProfileMsg{Profile: 2})
			}
			keys(m, "up")
			hasNot(t, name, m, "p: ")
			keys(m, "p")
			if noteText(m) != words || len(f.asks) != 0 || len(m.previews) != 0 {
				t.Errorf("note %q, %d asks", noteText(m), len(f.asks))
			}
		})
	}
	t.Run("turned on", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 60, picRec(1, "x", pics("a", "b", "c", "d")...))
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		picFail(t, m, "no answer")
		wantStates(t, "before", m, map[string]string{"a": "drawn", "b": "failed", "c": "asked", "d": "waits"})
		m.opts.ASCII = true
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 60})
		if len(m.previews) != 0 || len(m.previewAsks) != 0 || f.live(0) != 0 || len(m.View().Images) != 0 {
			t.Errorf("%d open, %d live", len(m.previews), f.live(0))
		}
		hasNot(t, "ascii", m, "loading", "no preview", "p: ")
		m.opts.ASCII = false
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 60})
		has(t, "off", m, "▤ a  p: preview · o: link")
	})
}

// foldedPic is a message of lines of text and then the files.
func foldedPic(lines int, names ...string) rec {
	return picRec(1, strings.TrimSuffix(strings.Repeat("line\n\n", lines), "\n\n"), pics(names...)...)
}

// C6: the fold (B5).
func TestPreviewFold(t *testing.T) {
	// 6 paragraphs are 11 body lines: the first card is shown (the fold
	// is over 30), so the message is made long by cards' text before.
	long := func(before int) rec {
		r := picRec(1, "", pics("a", "b")...)
		body := r.extra["body"].(map[string]any)
		text := strings.Repeat("top\n", before)
		body["text"], body["format"] = strings.TrimSuffix(text, "\n"), "plain"
		return r
	}
	moreLines := func(m *Shell) string {
		s := screenRows(m)
		i := rowWith(m, "more lines")
		if i < 0 {
			return ""
		}
		return s[i][strings.Index(s[i], "…"):]
	}
	t.Run("opening unfolds, closing leaves it", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 60, long(40))
		keys(m, "up", "g")
		has(t, "folded", m, "more lines")
		keys(m, "p")
		hasNot(t, "open", m, "more lines")
		wantStates(t, "open", m, map[string]string{"a": "asked", "b": "waits"})
		keys(m, "p")
		hasNot(t, "closed", m, "more lines")
		if len(m.previews) != 0 {
			t.Error("still open")
		}
	})
	t.Run("folding hides without a request", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 60, long(40))
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		picAnswer(t, m, pictureSize)
		keys(m, "enter", "1")
		has(t, "hidden", m, "more lines")
		pSays(t, "hidden", m, "p preview")
		if n := len(m.View().Images); n != 0 || len(m.previews) != 2 {
			t.Errorf("%d images, %d open", n, len(m.previews))
		}
		if got := strings.TrimSpace(moreLines(m)); got != "… 32 more lines · Enter" {
			t.Errorf("marker %q: the preview's rows are counted", got)
		}
		asks := len(f.asks)
		keys(m, "enter", "1")
		if len(m.View().Images) != 2 || len(f.asks) != asks {
			t.Errorf("%d images, %d asks:\n%s", len(m.View().Images), len(f.asks), plainScreen(m))
		}
		// All open ones hidden: p unfolds and closes nothing.
		keys(m, "enter", "1", "p")
		hasNot(t, "p", m, "more lines")
		wantStates(t, "p", m, map[string]string{"a": "drawn", "b": "drawn"})
		has(t, "p", m)
		pSays(t, "p", m, "p close")
	})
	t.Run("a shown card closes", func(t *testing.T) {
		names := []string{"a"}
		for i := range 30 {
			names = append(names, fmt.Sprintf("x%d", i))
		}
		r := picRec(1, "", pics(names...)...)
		m, _ := picShell(Options{}, 100, 100, r)
		keys(m, "up", "p")
		keys(m, "enter", "1")
		has(t, "folded", m, "more lines", "▤ a  p: close")
		pSays(t, "folded", m, "p close")
		keys(m, "p")
		has(t, "closed", m, "more lines", "▤ a  p: preview")
		if len(m.previews) != 0 {
			t.Error("still open")
		}
	})
	t.Run("hidden by a narrower width", func(t *testing.T) {
		r := picRec(1, strings.Repeat("word ", 500), pics("a")...)
		m, _ := picShell(Options{}, 140, 80, r)
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		hasNot(t, "wide", m, "more lines")
		feed(m, tea.WindowSizeMsg{Width: 88, Height: 80})
		has(t, "narrow", m, "more lines")
		pSays(t, "narrow", m, "p preview")
		keys(m, "p")
		hasNot(t, "unfolded", m, "more lines")
		wantStates(t, "unfolded", m, map[string]string{"a": "drawn"})
	})
}

// C7: what is asked for, and when (B6).
func TestPreviewAsksWhatIsInView(t *testing.T) {
	var names []string
	for i := range 10 {
		names = append(names, fmt.Sprintf("p%d", i))
	}
	m, f := picShell(Options{}, 100, 10, picRec(1, "x", pics(names...)...))
	keys(m, "up")
	if len(f.asks) != 0 {
		t.Fatalf("asked before p: %v", f.urls())
	}
	keys(m, "p")
	// The header is at the top: the topmost is asked for first, alone.
	if got := f.urls(); !slices.Equal(got, []string{"p0"}) {
		t.Fatalf("asked %v", got)
	}
	answer := func() { picAnswer(t, m, image.Pt(8, 8)) }
	answer()
	if got := f.urls(); !slices.Equal(got, []string{"p0", "p1"}) || f.live(0) != 1 {
		t.Fatalf("asked %v", got)
	}
	// Scrolled to the end, the running fetch goes on, and those passed by
	// are not asked for.
	keys(m, "space", "space", "space", "space", "space")
	if f.live(0) != 1 || len(f.asks) != 2 {
		t.Errorf("asked %v", f.urls())
	}
	answer()
	for m.previewAsks[0] != nil {
		answer()
	}
	for _, passed := range []string{"p2", "p3"} {
		if slices.Contains(f.urls(), passed) {
			t.Errorf("%s was not in view after its turn: %v\n%s", passed, f.urls(), plainScreen(m))
		}
	}
	keys(m, "b", "b")
	for m.previewAsks[0] != nil {
		answer()
	}
	if !slices.Contains(f.urls(), "p2") {
		t.Errorf("p2 is back in view and not asked: %v\n%s", f.urls(), plainScreen(m))
	}

	t.Run("the reaction picker", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 24, picRec(1, "x", pics("a", "b")...))
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"reactions"}}}})
		keys(m, "up", "p")
		before := slices.Clone(m.previewsInView)
		keys(m, "+")
		if m.top() == modeReact && len(m.previewsInView) > len(before) {
			t.Errorf("in view grew: %d", len(m.previewsInView))
		}
		keys(m, "esc")
		if !slices.Equal(m.previewsInView, before) || f.live(0) != 1 {
			t.Errorf("in view %v, live %d", m.previewsInView, f.live(0))
		}
	})
}

// C8: at no moment two asks that are not cancelled, and once all is
// answered each open preview in view is drawn or failed (B6, B7, B8).
func TestPreviewRandomRun(t *testing.T) {
	for seed := range 30 {
		rng := rand.New(rand.NewPCG(uint64(seed), 1))
		m, f := picShell(Options{}, 100, 24,
			picRec(1, "one", pics("a", "b", "c")...), picRec(2, "two", pics("d", "e")...), picRec(3, "three"))
		keys(m, "up")
		answered := map[*picAsk]bool{}
		for step := range 120 {
			switch rng.IntN(9) {
			case 0, 1:
				keys(m, []string{"j", "k", "space", "b", "g", "G", "enter"}[rng.IntN(7)])
				// M4.1e2: Enter's menu folds or unfolds, and else closes
				// (its other rows leave the pane).
				if m.msgMenu != nil {
					keys(m, map[bool]string{true: "1", false: "esc"}[m.foldHint() != ""])
				}
			case 2:
				keys(m, "p")
			case 3, 4:
				if m.previewAsks[0] != nil {
					answered[&f.asks[len(f.asks)-1]] = true
					f.asks[len(f.asks)-1].ctx = canceled()
					picAnswer(t, m, image.Pt(1+rng.IntN(900), 1+rng.IntN(600)))
				}
			case 5:
				if m.previewAsks[0] != nil {
					f.asks[len(f.asks)-1].ctx = canceled()
					picFail(t, m, "no answer")
				}
			case 6:
				feed(m, tea.WindowSizeMsg{Width: 30 + rng.IntN(100), Height: 3 + rng.IntN(40)})
			case 7:
				for k := range m.previews {
					m.pictures.Drop(k)
					break
				}
				feed(m, tea.WindowSizeMsg{Width: m.width, Height: m.height})
			case 8:
				keys(m, "up")
			}
			if n := f.live(0); n > 1 {
				t.Fatalf("seed %d step %d: %d live asks", seed, step, n)
			}
		}
		for i := 0; m.previewAsks[0] != nil; i++ {
			if i > 40 {
				t.Fatalf("seed %d: asks without end", seed)
			}
			picAnswer(t, m, pictureSize)
		}
		for _, k := range m.previewsInView {
			o := m.previews[k]
			if _, held := m.pictures.Get(k); o.failed == "" && (!o.got || !held) {
				t.Fatalf("seed %d: in view and neither drawn nor failed: %+v", seed, o)
			}
		}
	}
}

func canceled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// C9: a dropped picture comes back when in view, in the same rows (B7).
func TestPreviewDroppedComesBack(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	for i := range 30 {
		recs = append(recs, picRec(2+i, fmt.Sprintf("later %d", i)))
	}
	setup := func(t *testing.T) (*Shell, previewKey) {
		m, _ := picShell(Options{}, 100, 30, recs...)
		keys(m, "up", "g", "p")
		picAnswer(t, m, pictureSize)
		var k previewKey
		for k = range m.previews {
		}
		keys(m, "G")
		m.pictures.Drop(k)
		return m, k
	}
	m, _ := setup(t)
	if m.previewAsks[0] != nil {
		t.Fatal("asked out of view")
	}
	m.lay = nil
	keys(m, "g")
	rows := screenRows(m)
	a, after := rowWith(m, "▤ a"), rowWith(m, "later 0")
	has(t, "dropped", m, "loading the preview…")
	if rowWith(m, "loading the preview…") != a+1 || m.previewAsks[0] == nil {
		t.Errorf("loading row, ask:\n%s", strings.Join(rows, "\n"))
	}
	picAnswer(t, m, pictureSize)
	if rowWith(m, "▤ a") != a || rowWith(m, "later 0") != after {
		t.Errorf("rows moved:\n%s", plainScreen(m))
	}
	hasNot(t, "back", m, "loading")

	m, _ = setup(t)
	keys(m, "g")
	picFail(t, m, "too large")
	if i := rowWith(m, "no preview: too large"); i != rowWith(m, "▤ a")+1 || rowWith(m, "later 0") >= after {
		t.Errorf("one line in place of the rows:\n%s", plainScreen(m))
	}

	// A picture that the store drops at once keeps its rows, and is asked
	// for when in view.
	m, _ = picShell(Options{}, 100, 30, recs...)
	keys(m, "up", "g", "p")
	n := m.previewAsks[0].n
	keys(m, "G")
	feed(m, previewMsg{srv: 0, n: n, p: client.Preview{Image: &hugeImage{}, Size: pictureSize}})
	wantStates(t, "dropped at once", m, map[string]string{"a": "dropped"})
	keys(m, "g")
	wantStates(t, "back", m, map[string]string{"a": "asked"})
}

// hugeImage is over the pictures' limit by itself.
type hugeImage struct{ image.RGBA }

func (hugeImage) Bounds() image.Rectangle { return image.Rect(0, 0, 5000, 5000) }

// C10: a failed preview is asked for again by p alone (B8).
func TestPreviewFailedStays(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	for i := range 30 {
		recs = append(recs, picRec(2+i, "later"))
	}
	m, f := picShell(Options{}, 100, 30, recs...)
	keys(m, "up", "g", "p")
	picFail(t, m, "no answer")
	keys(m, "G", "g")
	m.goTo(roomRef{0, "o"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.goTo(roomRef{0, "g"})
	keys(m, "up", "g")
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, viewOf(recs...)})
	if len(f.asks) != 1 {
		t.Errorf("asked %v", f.urls())
	}
	wantStates(t, "after", m, map[string]string{"a": "failed"})
}

// C11: each state against each input (B9, B10).
func TestPreviewStates(t *testing.T) {
	recs := func() []rec {
		out := []rec{picRec(1, "one", pics("a", "b")...)}
		for i := range 30 {
			out = append(out, picRec(2+i, "later"))
		}
		return out
	}
	// Each state is of file a, which waits where b's ask is the server's.
	states := map[string]func(t *testing.T, m *Shell){
		"closed": func(*testing.T, *Shell) {},
		"asked":  func(_ *testing.T, m *Shell) { keys(m, "p") },
		"waits": func(_ *testing.T, m *Shell) {
			keys(m, "p")
			// a's turn has not come: b's ask is the server's.
			k := m.previewAsks[0].key
			for other := range m.previews {
				if other != k {
					m.previewAsks[0].key = other
				}
			}
		},
		"drawn": func(t *testing.T, m *Shell) {
			keys(m, "p")
			picAnswer(t, m, pictureSize)
			picAnswer(t, m, pictureSize)
		},
		"dropped": func(t *testing.T, m *Shell) {
			keys(m, "p")
			picAnswer(t, m, pictureSize)
			picAnswer(t, m, pictureSize)
			keys(m, "G")
			for k := range m.previews {
				m.pictures.Drop(k)
			}
		},
		"failed": func(t *testing.T, m *Shell) {
			keys(m, "p")
			picFail(t, m, "no answer")
			picFail(t, m, "no answer")
		},
	}
	changed := func(m *Shell, mod func(r *rec)) {
		all := recs()
		mod(&all[0])
		all[0].log = all[0].id + 100
		feed(m, serverMsg{0, viewOf(all...)})
	}
	body := func(r *rec) map[string]any { return r.extra["body"].(map[string]any) }
	inputs := map[string]func(t *testing.T, m *Shell){
		"deleted": func(_ *testing.T, m *Shell) { changed(m, func(r *rec) { r.extra["deleted"] = true }) },
		"file gone": func(_ *testing.T, m *Shell) {
			changed(m, func(r *rec) { body(r)["embeds"] = []any{} })
		},
		"url changed": func(_ *testing.T, m *Shell) {
			changed(m, func(r *rec) {
				for _, e := range body(r)["embeds"].([]any) {
					img := e.(map[string]any)["og"].(map[string]any)["image"].(map[string]any)
					img["url"] = img["url"].(string) + "2"
				}
			})
		},
		"room gone": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "o", Title: "ops"}}}}})
		},
		"signed out": func(_ *testing.T, m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}) },
		"another account": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "ada", NewIdentity: true}})
		},
		"ascii": func(_ *testing.T, m *Shell) {
			m.opts.ASCII = true
			feed(m, tea.WindowSizeMsg{Width: m.width, Height: m.height})
		},
	}
	for sn, state := range states {
		for in, input := range inputs {
			t.Run(sn+" "+in, func(t *testing.T) {
				m, f := picShell(Options{}, 100, 30, recs()...)
				keys(m, "up", "g")
				state(t, m)
				open := slices.Collect(maps.Keys(m.previews))
				held := 0
				for _, k := range open {
					if _, ok := m.pictures.Get(k); ok {
						held++
					}
				}
				if (held == 2) != (sn == "drawn") {
					t.Fatalf("%d pictures held before", held)
				}
				input(t, m)
				for _, k := range open {
					if _, ok := m.pictures.Get(k); ok {
						t.Errorf("the picture of %s is not freed", k.id)
					}
				}
				if len(m.previews) != 0 || f.live(0) != 0 || len(m.previewAsks) != 0 {
					t.Errorf("%d open, %d live:\n%s", len(m.previews), f.live(0), plainScreen(m))
				}
			})
		}
		t.Run(sn+" same url", func(t *testing.T) {
			m, f := picShell(Options{}, 100, 30, recs()...)
			keys(m, "up", "g")
			state(t, m)
			n, live := len(m.previews), f.live(0)
			changed(m, func(r *rec) { body(r)["text"] = "edited" })
			if len(m.previews) != n || f.live(0) != live {
				t.Errorf("%d open, %d live", len(m.previews), f.live(0))
			}
		})
		t.Run(sn+" p", func(t *testing.T) {
			m, f := picShell(Options{}, 100, 30, recs()...)
			keys(m, "up", "g")
			state(t, m)
			keys(m, "g", "p")
			switch sn {
			case "closed", "failed":
				if len(m.previews) != 2 || f.live(0) != 1 {
					t.Errorf("%d open, %d live", len(m.previews), f.live(0))
				}
			default:
				if len(m.previews) != 0 || f.live(0) != 0 {
					t.Errorf("%d open, %d live", len(m.previews), f.live(0))
				}
			}
		})
		t.Run(sn+" session ends", func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 30, recs()...)
			keys(m, "up", "g")
			state(t, m)
			keys(m, "g")
			for a := m.previewAsks[0]; a != nil; a = m.previewAsks[0] {
				feed(m, previewMsg{srv: 0, n: a.n, err: context.Canceled})
			}
			want := map[string]int{"drawn": 2, "failed": 2}[sn]
			if len(m.previews) != want {
				t.Errorf("%d open, want %d", len(m.previews), want)
			}
			hasNot(t, "ended", m, "canceled", "loading")
		})
	}
}

// C11: the orders of events.
func TestPreviewOrders(t *testing.T) {
	one := picRec(1, "one", pics("a")...)
	t.Run("p p p before the first answer", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 30, one)
		keys(m, "up", "p")
		first := m.previewAsks[0].n
		keys(m, "p", "p")
		feed(m, previewMsg{srv: 0, n: first, err: errors.New("old")})
		wantStates(t, "old dropped", m, map[string]string{"a": "asked"})
		if f.asks[0].ctx.Err() == nil || f.live(0) != 1 {
			t.Error("the first ask was not cancelled")
		}
		picAnswer(t, m, pictureSize)
		wantStates(t, "second", m, map[string]string{"a": "drawn"})
		var k previewKey
		for k = range m.previews {
		}
		keys(m, "p")
		if _, held := m.pictures.Get(k); held || len(m.previews) != 0 {
			t.Error("not freed")
		}
	})
	t.Run("p closes, then the picture comes", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, one)
		keys(m, "up", "p")
		n := m.previewAsks[0].n
		var k previewKey
		for k = range m.previews {
		}
		keys(m, "p")
		feed(m, previewMsg{srv: 0, n: n, p: client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 2, 2)), Size: image.Pt(2, 2)}})
		if _, held := m.pictures.Get(k); held || len(m.previews) != 0 {
			t.Error("kept")
		}
	})
	t.Run("a picture moves those that wait out of view", func(t *testing.T) {
		recs := []rec{picRec(1, "one", pics("a", "b", "c", "d")...)}
		for i := range 30 {
			recs = append(recs, picRec(2+i, "later"))
		}
		m, f := picShell(Options{}, 100, 20, recs...)
		keys(m, "up", "g", "p")
		if len(m.previewsInView) != 4 {
			t.Fatalf("%d in view:\n%s", len(m.previewsInView), plainScreen(m))
		}
		picAnswer(t, m, pictureSize)
		picAnswer(t, m, pictureSize)
		wantStates(t, "moved out", m, map[string]string{"a": "drawn", "b": "drawn", "c": "waits", "d": "waits"})
		if got := f.urls(); !slices.Equal(got, []string{"a", "b"}) || f.live(0) != 0 || len(m.previewAsks) != 0 {
			t.Errorf("asked %v:\n%s", got, plainScreen(m))
		}
		keys(m, "space")
		wantStates(t, "back", m, map[string]string{"c": "asked", "d": "waits"})
	})
	t.Run("another url while it loads", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 30, one)
		keys(m, "up", "p")
		old := m.previewAsks[0].n
		r := picRec(1, "one", pics("b")...)
		r.log = r.id + 1
		feed(m, serverMsg{0, viewOf(r)})
		if len(m.previews) != 0 || f.live(0) != 0 {
			t.Fatalf("%d open, %d live", len(m.previews), f.live(0))
		}
		keys(m, "p")
		feed(m, previewMsg{srv: 0, n: old, err: errors.New("old")})
		if got := f.urls(); !slices.Equal(got, []string{"a", "b"}) || f.live(0) != 1 {
			t.Errorf("asked %v, %d live", got, f.live(0))
		}
		wantStates(t, "the new one", m, map[string]string{"b": "asked"})
	})
	t.Run("deleted while its room is out of view", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 30, one)
		keys(m, "up", "p")
		m.goTo(roomRef{0, "o"})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		if f.live(0) != 1 || len(m.previews) != 1 {
			t.Errorf("%d live, %d open", f.live(0), len(m.previews))
		}
		gone := picRec(1, "one", pics("a")...)
		gone.extra["deleted"], gone.log = true, gone.id+1
		m.goTo(roomRef{0, "g"})
		feed(m, serverMsg{0, viewOf(gone)})
		if f.live(0) != 0 || len(m.previews) != 0 {
			t.Errorf("%d live, %d open", f.live(0), len(m.previews))
		}
	})
	t.Run("a picture comes before the terminal answers", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, one)
		m.cell = image.Point{}
		cmd := keys(m, "up", "p")
		if cmd == nil {
			t.Fatal("the terminal is not asked")
		}
		picAnswer(t, m, pictureSize)
		has(t, "waiting", m, "loading the preview…")
		if len(m.View().Images) != 0 {
			t.Error("a picture before the answer")
		}
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		if len(m.View().Images) != 1 {
			t.Errorf("no picture:\n%s", plainScreen(m))
		}
		before := m.View().Images[0]
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 8, CellHeight: 16})
		after := m.View().Images[0]
		if before.Width == after.Width && before.Height == after.Height {
			t.Errorf("box %dx%d for both cell sizes", before.Width, before.Height)
		}
		if m.previewAsks[0] != nil {
			t.Error("a request for another cell size")
		}
	})
}

// C12: previews close with what they are of, and nothing is held for
// them (B10).
func TestPreviewNothingHeld(t *testing.T) {
	m, f := picShell(Options{}, 100, 30)
	for i := range 1000 {
		r := picRec(1, "x", pics(fmt.Sprintf("f%d", i))...)
		r.id = at(0, 9, 1) + int64(i)
		feed(m, serverMsg{0, viewOf(r)})
		keys(m, "esc", "up", "G", "p")
		if len(m.previews) != 1 {
			t.Fatalf("%d: %d open", i, len(m.previews))
		}
		if i%2 == 0 {
			picAnswer(t, m, image.Pt(8, 8))
		}
	}
	feed(m, serverMsg{0, viewOf(picRec(1, "x"))})
	if len(m.previews) != 0 || len(m.previewAsks) != 0 || f.live(0) != 0 || len(m.previewsInView) != 0 {
		t.Errorf("%d open, %d asks, %d live, %d in view", len(m.previews), len(m.previewAsks), f.live(0), len(m.previewsInView))
	}
	if p := m.panes[m.cur]; len(p.files) > 1 {
		t.Errorf("%d items' files held", len(p.files))
	}
	for i := range 1000 {
		if _, held := m.pictures.Get(previewKey{ref: m.cur, item: itemKey{store64(at(0, 9, 1) + int64(i)), 0, 0}, id: "e0", place: -1}); held {
			t.Fatalf("picture %d held", i)
		}
	}
}

// C12: a room open to read, left, takes its previews with it.
func TestPreviewPeekLeft(t *testing.T) {
	m, _, _ := readingShell(t, Options{}, 100, 30)
	f := &fetcher{}
	m.hasPreview = func(int, string) bool { return true }
	m.fetchPreview = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		f.asks = append(f.asks, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	peek := m.cur
	r := picRec(1, "x", pics("a")...)
	r.room = peek.id
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(r.json()))
	v := roomViewOf(st, peek.id, "ada")
	feed(m, readingEv(peek.id, client.ReadUpToDate), serverMsg{peek.srv, v})
	keys(m, "esc", "up", "p")
	if len(m.previews) != 1 {
		t.Fatalf("%d open:\n%s", len(m.previews), plainScreen(m))
	}
	m.goTo(roomRef{0, "general"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	if len(m.previews) != 0 || f.live(peek.srv) != 0 {
		t.Errorf("%d open", len(m.previews))
	}
}

// M4.1e2, B15: the bar of a message with a card names no `p`, at any
// width; the menu's row says what p would do (B8).
func TestPreviewStatusHint(t *testing.T) {
	for _, tc := range []struct {
		hint, words string
		do          func(t *testing.T, m *Shell)
	}{
		{"p preview", "Show picture in the room", func(*testing.T, *Shell) {}},
		{"p close", "Close picture in the room", func(_ *testing.T, m *Shell) { keys(m, "p") }},
		{"p try again", "Try the picture again", func(t *testing.T, m *Shell) { keys(m, "p"); picFail(t, m, "no answer") }},
	} {
		t.Run(tc.hint, func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 60, foldedPic(20, "a"))
			keys(m, "up", "g")
			tc.do(t, m)
			pSays(t, tc.hint, m, tc.hint)
			keys(m, "enter")
			if m.msgMenu == nil || !strings.Contains(plainScreen(m), tc.words) {
				t.Errorf("no %q:\n%s", tc.words, plainScreen(m))
			}
			keys(m, "esc")
			for w := 160; w >= minWidth; w-- {
				feed(m, tea.WindowSizeMsg{Width: w, Height: 60})
				rows := screenRows(m)
				if bar := rows[len(rows)-1]; strings.Contains(bar, "p "+strings.TrimPrefix(tc.hint, "p ")) {
					t.Fatalf("at %d columns: %q", w, bar)
				}
			}
		})
	}
}

// pSays checks what p would do on the selected message, "" for nothing
// (the menu's p row follows it: M4.1e2, B8).
func pSays(t *testing.T, what string, m *Shell, want string) {
	t.Helper()
	if got := m.previewStatus(); got != want {
		t.Errorf("%s: p says %q, want %q", what, got, want)
	}
}

// C15: a preview stands below the card's description, above the next
// card, and the quotes and reactions below them all (B13).
func TestPreviewOrderOfRows(t *testing.T) {
	e := pics("a", "b")
	e[0]["og"].(map[string]any)["description"] = "about a"
	r := picRec(1, "look "+linkTo("ops", at(0, 8, 2)), e...)
	r.reactions = map[string][]string{"carol": {"👀"}}
	m, _ := quoteShell(Options{}, 100, 60, nil)
	m.hasPreview = func(int, string) bool { return true }
	m.fetchPreview = func(int, context.Context, string) func() (client.Preview, error) {
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	showRecs(m, r)
	tell(m, 0, daveMsg)
	keys(m, "esc", "p")
	picFail(t, m, "too large")
	picFail(t, m, "no answer")
	last := -1
	for _, s := range []string{"▤ a", "about a", "no preview: too large", "▤ b", "no preview: no answer", "↗ #ops · Dave", "👀 1"} {
		i := rowWith(m, s)
		if i <= last {
			t.Fatalf("%q out of order:\n%s", s, plainScreen(m))
		}
		last = i
	}
	if i := rowWith(m, "no preview: too large"); !strings.Contains(screenRows(m)[i], "▏   no preview") && !strings.Contains(screenRows(m)[i], "▶   no preview") {
		t.Errorf("not behind the gutter and two blanks: %q", screenRows(m)[i])
	}
}

// C16: the boxes (B14).
func TestPreviewBox(t *testing.T) {
	cells := []image.Point{{10, 20}, {8, 16}, {16, 34}}
	for _, size := range []image.Point{{1600, 1200}, {320, 180}, {32, 32}, {1, 1}, {4000, 100}, {100, 4000},
		{25, 15}, {88, 31}, {5, 90}, {15, 25}, {90, 5}, {3, 7}} {
		for _, cell := range cells {
			for _, w := range []int{20, 44, 100} {
				cols, rows := previewBox(size, cell, w)
				name := fmt.Sprintf("%v at %v in %d: %dx%d", size, cell, w, cols, rows)
				if cols < 1 || rows < 1 || cols > min(40, w-4) || rows > 12 {
					t.Error("out of the box: " + name)
				}
				pw, ph := float64(cols*cell.X), float64(rows*cell.Y)
				// The picture as Bubble Tea fits it in the box.
				scale := min(pw/float64(size.X), ph/float64(size.Y))
				// A picture under a cell both ways takes the one cell there is.
				if scale > 1 && (size.X >= cell.X || size.Y >= cell.Y) {
					t.Error("enlarged: " + name)
				}
				// In shape, to a cell: one side is filled to half a cell.
				if fx, fy := pw-float64(size.X)*scale, ph-float64(size.Y)*scale; cols > 1 && rows > 1 &&
					(fx > float64(cell.X) || fy > float64(cell.Y)) {
					t.Error("out of shape: " + name)
				}
			}
		}
	}
	m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
	keys(m, "up", "p")
	picAnswer(t, m, image.Pt(1600, 1200))
	wide := m.View().Images[0]
	feed(m, tea.WindowSizeMsg{Width: 30, Height: 40})
	narrow := m.View().Images[0]
	if narrow.Width >= wide.Width || len(f.asks) != 1 {
		t.Errorf("%d then %d columns, %d asks", wide.Width, narrow.Width, len(f.asks))
	}
}

// drawnPics is a shell whose newest message is as many drawn pictures.
func drawnPics(t *testing.T, w, h int) *Shell {
	t.Helper()
	recs := []rec{}
	for i := range 6 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	recs[5].from, recs[5].name = "ada", "Ada" // yours, for the question before a deletion
	recs = append(recs, picRec(20, "x", pics("a", "b")...))
	m, _ := picShell(Options{}, w, h, recs...)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"reactions", "edit"}}}})
	m.servers[0].hasStatus = true
	keys(m, "up", "p")
	picAnswer(t, m, pictureSize)
	picAnswer(t, m, pictureSize)
	return m
}

// cellsOf are the screen cells the images are seen in.
func cellsOf(ims []tea.Image) map[image.Point]bool {
	out := map[image.Point]bool{}
	for _, im := range ims {
		c := im.Clip.Intersect(image.Rect(im.X, im.Y, im.X+im.Width, im.Y+im.Height))
		for y := c.Min.Y; y < c.Max.Y; y++ {
			for x := c.Min.X; x < c.Max.X; x++ {
				out[image.Pt(x, y)] = true
			}
		}
	}
	return out
}

// frameIn is the framed box on the screen, by its corners.
func frameIn(rows []string) (image.Rectangle, bool) {
	var r image.Rectangle
	for y, l := range rows {
		if i := strings.Index(l, "┌"); i >= 0 && r.Min == (image.Point{}) {
			r.Min = image.Pt(ansi.StringWidth(l[:i]), y)
		}
		if i := strings.Index(l, "┘"); i >= 0 {
			r.Max = image.Pt(ansi.StringWidth(l[:i])+1, y+1)
		}
	}
	return r, !r.Empty()
}

// C17: no picture's visible cells meet what the finished screen draws
// otherwise, and the cells beside stay (B15).
func TestPreviewClippedByOverlays(t *testing.T) {
	for _, w := range []int{44, 100} {
		base := drawnPics(t, w, 40)
		all := cellsOf(base.View().Images)
		if len(all) == 0 {
			t.Fatalf("%d: no pictures:\n%s", w, plainScreen(base))
		}
		for name, ks := range map[string][]string{
			"help": {"?"}, "switcher": {"ctrl+k"}, "prefs": {"f2"}, "server panel": {"f3"}, "view": {"v"},
			"links view": {"o"}, "reaction picker": {"+"}, "history": {"esc", "ctrl+r"}, "completion": {"esc", "/"},
			"pause menu": {"f2", "p"}, "mute menu": {"left", "m"}, "question": {"k", "d"},
		} {
			if name == "mute menu" && w < 60 {
				continue // no sidebar, and so no menu of its rows
			}
			t.Run(fmt.Sprintf("%d %s", w, name), func(t *testing.T) {
				m := drawnPics(t, w, 40)
				keys(m, ks...)
				opened := m.top() != modeSelection
				switch name {
				case "completion":
					opened = m.compShown()
				case "pause menu", "mute menu":
					opened = m.menu != nil
				case "question":
					opened = m.asking()
				}
				if !opened {
					t.Fatalf("not open:\n%s", plainScreen(m))
				}
				got := cellsOf(m.View().Images)
				rows := screenRows(m)
				for c := range got {
					if ch := ansi.Cut(rows[c.Y], c.X, c.X+1); ch != " " {
						t.Fatalf("picture over %q at %v:\n%s", ch, c, plainScreen(m))
					}
				}
				box, ok := frameIn(rows)
				if !ok {
					return
				}
				for c := range got {
					if c.In(box) {
						t.Fatalf("picture in the box %v at %v:\n%s", box, c, plainScreen(m))
					}
				}
				if name == "reaction picker" || name == "completion" || name == "pause menu" && w < 60 {
					return // the pane is shorter, or moved, or under the Preferences
				}
				for c := range all {
					if !c.In(box) && !got[c] {
						t.Fatalf("%v beside the box %v is gone:\n%s", c, box, plainScreen(m))
					}
				}
			})
		}
		// The newer row covers the last row of the pane, where a picture
		// goes on under it.
		t.Run(fmt.Sprintf("%d newer row", w), func(t *testing.T) {
			recs := []rec{picRec(1, "x", pics("a", "b")...)}
			for i := range 20 {
				recs = append(recs, picRec(2+i, "later"))
			}
			m, _ := picShell(Options{}, w, 21, recs...)
			keys(m, "up", "g", "p")
			picAnswer(t, m, pictureSize)
			picAnswer(t, m, pictureSize)
			last := m.bodyHeight() - 1
			under := func() bool {
				return slices.ContainsFunc(slices.Collect(maps.Keys(cellsOf(m.View().Images))), func(c image.Point) bool { return c.Y == last })
			}
			if !under() {
				t.Fatalf("no picture on the pane's last row:\n%s", plainScreen(m))
			}
			feed(m, serverMsg{0, viewOf(append(recs, picRec(40, "new one"))...)})
			if rowWith(m, "newer message") != last {
				t.Fatalf("no newer row at %d:\n%s", last, plainScreen(m))
			}
			ims := m.View().Images
			if len(ims) != 2 || under() {
				t.Errorf("%d images, on the newer row %v:\n%s", len(ims), under(), plainScreen(m))
			}
			if !slices.ContainsFunc(ims, func(im tea.Image) bool { return im.Clip.Max.Y == last }) {
				t.Errorf("the rows above the newer row are gone:\n%s", plainScreen(m))
			}
		})
	}
}

// C18: every image has a clip inside the pane, and there are at most two
// for each of its rows (B15).
func TestPreviewClipsInPane(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	m := drawnPics(t, 100, 30)
	all := []string{"j", "k", "space", "b", "g", "G", "?", "esc", "ctrl+k", "+", "enter", "ctrl+p", "v", "f2"}
	for step := range 600 {
		if rng.IntN(8) == 0 {
			feed(m, tea.WindowSizeMsg{Width: 30 + rng.IntN(120), Height: 4 + rng.IntN(40)})
		} else {
			keys(m, all[rng.IntN(len(all))])
		}
		for m.previewAsks[0] != nil {
			picAnswer(t, m, pictureSize)
		}
		if len(m.previews) == 0 {
			keys(m, "esc", "esc", "up", "G", "p")
			continue
		}
		pw, ph := m.paneSize()
		x := m.width - pw
		pane := image.Rect(x, 0, m.width, m.height-2)
		ims := m.View().Images
		if m.viewer.pic.on {
			// M3.12e1, B6: the view's picture is over all but the first
			// line and the status bar.
			screen := image.Rect(0, 1, m.width, m.height-1)
			if len(ims) != 1 || ims[0].Clip == nil || !ims[0].Clip.In(screen) {
				t.Fatalf("step %d: %d images in the view:\n%s", step, len(ims), plainScreen(m))
			}
			continue
		}
		if len(ims) > 2*ph {
			t.Fatalf("step %d: %d images in %d rows", step, len(ims), ph)
		}
		for _, im := range ims {
			if im.Clip == nil || im.Clip.Empty() || !im.Clip.In(pane) {
				t.Fatalf("step %d: clip %v outside %v:\n%s", step, im.Clip, pane, plainScreen(m))
			}
		}
	}
}

// C19: where the pane is when a preview's rows change in number (B16).
func TestPreviewPaneMoves(t *testing.T) {
	recs := []rec{}
	for i := range 20 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	recs[5] = picRec(5, "message 5", pics("a")...)
	recs[19] = picRec(19, "message 19", pics("z")...)
	setup := func(t *testing.T, ks ...string) *Shell {
		m, _ := picShell(Options{}, 100, 30, recs...)
		keys(m, ks...)
		return m
	}
	selected := func(m *Shell) int { return rowWith(m, "▶ message") }
	whole := func(t *testing.T, m *Shell, name string) {
		t.Helper()
		ims := m.View().Images
		for _, im := range ims {
			if im.Clip.Dy() == im.Height {
				return
			}
		}
		t.Errorf("%s: no picture whole in view:\n%s", name, plainScreen(m))
	}
	t.Run("newest, newest selected", func(t *testing.T) {
		m := setup(t, "up")
		keys(m, "p")
		picAnswer(t, m, pictureSize)
		has(t, "open", m, "message 19", "▤ z")
		whole(t, m, "p")
		keys(m, "p")
		has(t, "closed", m, "message 19")
	})
	t.Run("newest, older selected", func(t *testing.T) {
		m := setup(t, "up")
		for range 14 {
			keys(m, "k")
		}
		keys(m, "p")
		if selected(m) < 0 {
			t.Fatalf("selected out of view:\n%s", plainScreen(m))
		}
		picAnswer(t, m, pictureSize)
		if selected(m) < 0 {
			t.Fatalf("selected out of view:\n%s", plainScreen(m))
		}
		whole(t, m, "older")
	})
	t.Run("scrolled back the header stays", func(t *testing.T) {
		m := setup(t, "up", "g")
		for range 5 {
			keys(m, "j")
		}
		keys(m, "p")
		row := selected(m)
		picAnswer(t, m, pictureSize)
		if selected(m) != row {
			t.Errorf("header moved %d to %d:\n%s", row, selected(m), plainScreen(m))
		}
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 8, CellHeight: 40})
		if selected(m) != row {
			t.Errorf("header moved %d to %d at another cell size", row, selected(m))
		}
		keys(m, "p")
		if selected(m) != row {
			t.Errorf("header moved %d to %d on close", row, selected(m))
		}
		keys(m, "p")
		picFail(t, m, "no answer")
		if selected(m) != row {
			t.Errorf("header moved %d to %d on a failure", row, selected(m))
		}
	})
	t.Run("inside a tall message", func(t *testing.T) {
		// A card and then labels, so that rows stand below the picture.
		embeds := pics("a")
		for i := range 30 {
			embeds = append(embeds, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
		}
		after := []rec{picRec(1, "x", embeds...)}
		for i := range 20 {
			after = append(after, picRec(2+i, "later"))
		}
		for name, down := range map[string]int{"the picture below the top row": 0, "above it": 1} {
			m, _ := picShell(Options{}, 100, 14, after...)
			keys(m, "up", "g", "p")
			for range down {
				keys(m, "space")
			}
			if m.previewAsks[0] == nil {
				t.Fatalf("%s: not asked", name)
			}
			// The header is at the top or out of view: the top row stays.
			top := screenRows(m)[0]
			picAnswer(t, m, pictureSize)
			if got := screenRows(m)[0]; got != top {
				t.Errorf("%s: top %q to %q\n%s", name, top, got, plainScreen(m))
			}
		}
	})
	// Held in the input at an unread message, as open leaves it: the top
	// row stays, with the preview above, in and below the view.
	for name, k := range map[string]int{"above": 12, "in view": 6, "below": 2} {
		t.Run("in the input, the picture "+name, func(t *testing.T) {
			recs := slices.Clone(recs)
			for i := range 30 {
				recs = append(recs, picRec(20+i, fmt.Sprintf("message %d", 20+i)))
			}
			m, _ := picShell(Options{}, 100, 10, recs...)
			keys(m, "up", "g", "j", "j", "j", "j", "j", "p")
			keys(m, "esc")
			w, n := m.paneSize()
			m.placeAt(w, n, k)
			feed(m, tea.FocusMsg{})
			if !m.pv.held || m.selecting() || m.previewAsks[0] == nil {
				t.Fatalf("held %v, selecting %v:\n%s", m.pv.held, m.selecting(), plainScreen(m))
			}
			if in := rowWith(m, "▤ a") >= 0; in != (name == "in view") {
				t.Fatalf("the card in view: %v\n%s", in, plainScreen(m))
			}
			top := screenRows(m)[0]
			stays := func(step string) {
				t.Helper()
				got := screenRows(m)[0]
				if step == "closed" { // the card has another hint
					got = strings.Replace(got, "  o: link           ", "  p: close · o: link", 1)
				}
				if got != top {
					t.Errorf("%s: top %q to %q:\n%s", step, top, got, plainScreen(m))
				}
			}
			picAnswer(t, m, pictureSize)
			stays("the picture")
			feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 8, CellHeight: 40})
			stays("another cell size")
			gone := slices.Clone(recs)
			gone[5] = picRec(5, "message 5", upl("a", picOrigin+"a", nil))
			gone[5].log = gone[5].id + 1
			feed(m, serverMsg{0, viewOf(gone...)})
			if len(m.previews) != 0 {
				t.Fatal("still open")
			}
			stays("closed")
		})
	}
}

// C20: a p or a picture after an unfold leaves the header on its row, also
// after the Enter that folds again (B17).
func TestPreviewAfterUnfold(t *testing.T) {
	recs := []rec{}
	for i := range 6 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	long := foldedPic(20, "a")
	long.id = at(0, 9, 10)
	recs = append(recs, long)
	for i := range 30 {
		recs = append(recs, picRec(20+i, "after"))
	}
	for _, what := range []string{"p", "picture"} {
		t.Run(what, func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 60, recs...)
			keys(m, "up")
			for range 30 {
				keys(m, "k")
			}
			head := func() int { return rowWith(m, "▶ line") }
			if what == "picture" {
				// Opened and folded again before its picture comes, so
				// that the unfold finds it loading.
				keys(m, "p", "enter", "1")
			}
			keys(m, "enter", "1")
			hasNot(t, "unfolded", m, "more lines")
			if what == "p" {
				keys(m, "p")
			}
			row := head()
			if row <= 0 {
				t.Fatalf("the header is out of view, or at the top:\n%s", plainScreen(m))
			}
			picAnswer(t, m, pictureSize)
			if head() != row {
				t.Errorf("the picture: header %d to %d:\n%s", row, head(), plainScreen(m))
			}
			if len(m.View().Images) != 1 {
				t.Fatalf("no picture:\n%s", plainScreen(m))
			}
			keys(m, "enter", "1")
			has(t, "folded", m, "more lines")
			if head() != row {
				t.Errorf("Enter: header %d to %d:\n%s", row, head(), plainScreen(m))
			}
		})
	}
}

// B17 where the newest rows are in view: right after the unfold the whole
// message fits, its picture does not, and the header keeps its row (found
// by the second code review: no test reached it).
func TestPreviewAfterUnfoldAtNewest(t *testing.T) {
	recs := []rec{}
	for i := range 6 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	long := foldedPic(20, "a")
	long.id = at(0, 9, 10)
	m, _ := picShell(Options{}, 100, 54, append(recs, long)...)
	keys(m, "up", "p", "enter", "1", "enter", "1")
	hasNot(t, "unfolded", m, "more lines")
	row := rowWith(m, "▶ line")
	if row <= 0 || !m.pv.bottom || !m.foldBack.ok {
		t.Fatalf("header on row %d, bottom %v, after an unfold %v:\n%s", row, m.pv.bottom, m.foldBack.ok, plainScreen(m))
	}
	picAnswer(t, m, pictureSize)
	if got := rowWith(m, "▶ line"); got != row {
		t.Errorf("header %d to %d:\n%s", row, got, plainScreen(m))
	}
}

// A new snapshot that takes a picture from above the pane's top row, in the
// same message, leaves the top row where it is (B16; found by the second
// code review: by then the picture's rows were gone from the layout, and
// the row was held too far down). The input holds the pane at an unread
// message; in selection mode the tall message's header is above the view.
func TestPreviewGoneAboveTopRow(t *testing.T) {
	labels := []map[string]any{}
	for i := range 15 {
		labels = append(labels, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
	}
	recs := func(log int64, embeds ...map[string]any) []rec {
		var out []rec
		for i := range 40 {
			out = append(out, picRec(i, fmt.Sprintf("message %d", i)))
		}
		out[5] = picRec(5, "message 5", append(embeds, labels...)...)
		out[5].log = out[5].id + log
		return out
	}
	for _, tt := range []struct {
		name   string
		embeds []map[string]any
		want   string // the label on the top row
		open   int
	}{
		{"no preview", []map[string]any{upl("a", picOrigin+"a", nil)}, "label 4", 0},
		// The card's own row goes too: one label fewer above, as with any
		// edit of the message.
		{"the file gone", nil, "label 5", 0},
		// Nothing closes, on the same way through the code.
		{"unchanged", pics("a"), "label 4", 1},
	} {
		for _, mode := range []string{"input", "selection"} {
			t.Run(tt.name+", "+mode, func(t *testing.T) {
				m, _ := picShell(Options{}, 100, 10, recs(0, pics("a")...)...)
				keys(m, "up", "g", "j", "j", "j", "j", "j", "p")
				picAnswer(t, m, pictureSize)
				w, n := m.paneSize()
				if mode == "input" {
					keys(m, "esc")
					m.placeAt(w, n, 5)
				}
				for r, row := range m.viewLayout(w, n).rows {
					if strings.Contains(ansi.Strip(row.l.styled(true, false)), "label 4") {
						m.setTop(m.viewLayout(w, n), r)
					}
				}
				feed(m, tea.FocusMsg{})
				top := screenRows(m)[0]
				if !strings.Contains(top, "label 4") || m.selecting() != (mode == "selection") {
					t.Fatalf("the top row:\n%s", plainScreen(m))
				}
				feed(m, serverMsg{0, viewOf(recs(1, tt.embeds...)...)})
				if len(m.previews) != tt.open {
					t.Fatalf("%d open", len(m.previews))
				}
				if got := screenRows(m)[0]; !strings.Contains(got, tt.want+"  x") {
					t.Errorf("top %q to %q, want %s:\n%s", top, got, tt.want, plainScreen(m))
				}
			})
		}
	}
}

// A card that the fold cuts, its title shown and its description not, is
// hidden (B5): p unfolds and closes nothing, and the card and the status
// bar say so (found by the second code review: they said close, with no
// picture on screen).
func TestPreviewFoldCutsCard(t *testing.T) {
	msg := func(before int) rec {
		var embeds []map[string]any
		for i := range before + 30 {
			if i == before {
				embeds = append(embeds, upl("a", picOrigin+"a", og(map[string]any{
					"description": "about a", "image": map[string]any{"url": picOrigin + "a"}})))
			}
			embeds = append(embeds, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
		}
		return picRec(1, "", embeds...)
	}
	for _, tt := range []struct {
		name   string
		before int
		hint   string
	}{
		{"whole", 8, "p: close"},
		{"cut", 9, "p: preview"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 70, msg(tt.before))
			keys(m, "up", "p")
			picAnswer(t, m, pictureSize)
			has(t, "open", m, "▤ a  p: close")
			pSays(t, "open", m, "p close")
			keys(m, "enter", "1")
			has(t, "folded", m, "more lines", "▤ a  "+tt.hint+" · o: link")
			pSays(t, "folded", m, strings.Replace(tt.hint, ":", "", 1))
			keys(m, "p")
			if tt.name == "whole" {
				has(t, "closed", m, "more lines", "▤ a  p: preview")
				wantStates(t, "closed", m, map[string]string{"a": "closed"})
				return
			}
			hasNot(t, "unfolded", m, "more lines")
			has(t, "unfolded", m, "▤ a  p: close")
			pSays(t, "unfolded", m, "p close")
			wantStates(t, "unfolded", m, map[string]string{"a": "drawn"})
		})
	}
	t.Run("failed", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 70, msg(9))
		keys(m, "up", "p")
		picFail(t, m, "no answer")
		keys(m, "enter", "1")
		has(t, "folded", m, "more lines", "▤ a  p: try again")
		pSays(t, "folded", m, "p try again")
	})
}

// B5 asks for the open ones' cards: a file that finishes above the fold,
// shown and closed, does not make p close an open one that the fold hides
// (found by the last review: the status bar said close with no picture on
// screen).
func TestPreviewFoldHidesTheOpenOne(t *testing.T) {
	// File a at the top, b past the fold; the one named waiting still
	// uploads.
	msg := func(log int64, waiting string) rec {
		file := func(name string) map[string]any {
			if name == waiting {
				return upl(name, "", nil)
			}
			return pics(name)[0]
		}
		embeds := []map[string]any{file("a")}
		for i := range 35 {
			embeds = append(embeds, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
		}
		r := picRec(1, "", append(embeds, file("b"))...)
		r.log = r.id + log
		return r
	}
	t.Run("the open one hidden", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 80, msg(0, "a"))
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		has(t, "open", m, "▤ b  p: close")
		pSays(t, "open", m, "p close")
		keys(m, "enter", "1")
		feed(m, serverMsg{0, viewOf(msg(1, ""))})
		has(t, "finished", m, "more lines", "▤ a  p: preview")
		pSays(t, "finished", m, "p preview")
		hasNot(t, "finished", m, "p: close")
		wantStates(t, "finished", m, map[string]string{"a": "closed", "b": "drawn"})
		asks := len(f.asks)
		keys(m, "p")
		hasNot(t, "p", m, "more lines")
		has(t, "p", m, "▤ a  p: close", "▤ b  p: close")
		pSays(t, "p", m, "p close")
		wantStates(t, "p", m, map[string]string{"a": "asked", "b": "drawn"})
		if n := len(f.asks) - asks; n != 1 {
			t.Errorf("%d asks, want a's alone", n)
		}
	})
	t.Run("the open one shown", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 80, msg(0, "b"))
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		keys(m, "enter", "1")
		feed(m, serverMsg{0, viewOf(msg(1, ""))})
		has(t, "finished", m, "more lines", "▤ a  p: close")
		pSays(t, "finished", m, "p close")
		keys(m, "p")
		has(t, "p", m, "more lines", "▤ a  p: preview")
		pSays(t, "p", m, "p preview")
		wantStates(t, "p", m, map[string]string{"a": "closed", "b": "closed"})
	})
	// The hint follows which files are open, with no new snapshot.
	t.Run("the shown one closes by itself", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 80, msg(0, ""))
		keys(m, "up", "p", "enter", "1")
		has(t, "folded", m, "more lines", "▤ a  p: close")
		pSays(t, "folded", m, "p close")
		feed(m, previewMsg{srv: 0, n: m.previewAsks[0].n, err: client.ErrNoPreview})
		wantStates(t, "closed", m, map[string]string{"a": "closed", "b": "waits"})
		has(t, "closed", m, "more lines", "▤ a  p: preview")
		pSays(t, "closed", m, "p preview")
	})
	// A failure's line on screen is closed with the hidden picture (B1).
	t.Run("the shown one failed", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 80, msg(0, ""))
		keys(m, "up", "p")
		picFail(t, m, "no answer")
		picAnswer(t, m, pictureSize)
		keys(m, "enter", "1")
		has(t, "folded", m, "more lines", "no preview: no answer", "▤ a  p: close")
		pSays(t, "folded", m, "p close")
		keys(m, "p")
		has(t, "p", m, "more lines", "▤ a  p: preview")
		pSays(t, "p", m, "p preview")
		wantStates(t, "p", m, map[string]string{"a": "closed", "b": "closed"})
	})
}

// DESIGN §9.10: the files past the first ten are walked when a preview
// opens or closes and at a new snapshot, for an open one among them, not
// at a draw or a key.
func TestPreviewWorkBounds(t *testing.T) {
	const files = 2000
	var names []string
	for i := range files {
		names = append(names, fmt.Sprintf("f%d", i))
	}
	r := picRec(1, "", pics(names...)...)
	m, _ := picShell(Options{}, 100, 30, picRec(0, "before"), r, picRec(2, "after"))
	keys(m, "up", "k", "p")
	plainScreen(m)
	if m.filesWalked == 0 || m.filesWalked > 3*files {
		t.Fatalf("%d files walked by the first p", m.filesWalked)
	}
	before := m.filesWalked
	for _, k := range []string{"j", "k", "space", "b", "enter", "enter"} {
		keys(m, k)
		plainScreen(m)
	}
	picAnswer(t, m, pictureSize)
	plainScreen(m)
	if n := m.filesWalked - before; n != 0 {
		t.Errorf("%d files walked by draws and keys", n)
	}
}

// C22 is in TestPreviewOrders; C23: v shows the picture, and p there the text
// with no card hint and no picture (M3.12e1); a tap on a picture's rows acts
// as one on the card (B19).
func TestPreviewViewAndTap(t *testing.T) {
	m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...), picRec(2, "last"))
	keys(m, "up", "k", "p")
	picAnswer(t, m, pictureSize)
	keys(m, "v")
	has(t, "view", m, "p text")
	if ims := m.View().Images; len(ims) != 1 || ims[0].Y != 1 {
		t.Errorf("no picture in the view:\n%s", plainScreen(m))
	}
	keys(m, "p")
	hasNot(t, "text", m, "p: ")
	if len(m.View().Images) != 0 {
		t.Error("a picture in the text")
	}
	keys(m, "esc")
	im := m.View().Images[0]
	keys(m, "j")
	sel := m.pv.sel
	tap(t, m, im.Clip.Min.X+1, im.Clip.Min.Y+1)
	if m.pv.sel == sel {
		t.Errorf("a tap on the picture selects nothing:\n%s", plainScreen(m))
	}
	tap(t, m, im.Clip.Min.X+1, im.Clip.Min.Y+1)
	if m.top() != modeSelection || len(m.previews) != 1 {
		t.Errorf("a second tap: mode %v", m.top())
	}
}

// C24: hostile data in og.image's URL, embed_id and title, and a failure's
// words, reach the screen only cleaned.
func TestPreviewHostileData(t *testing.T) {
	run := func(bad string) []string {
		e := upl(bad+"T", picOrigin+"a", og(map[string]any{"image": map[string]any{"url": picOrigin + bad}}))
		r := picRec(1, "x", e)
		r.extra["body"].(map[string]any)["embeds"].([]any)[0].(map[string]any)["embed_id"] = bad
		m, _ := picShell(Options{}, 160, 40, r, picRec(2, "after the card"))
		keys(m, "up", "k", "p")
		out := []string{m.View().Content}
		picFail(t, m, "bad "+bad)
		has(t, "after", m, "after the card")
		return append(out, m.View().Content)
	}
	plain := run("name")
	for i, s := range run(hostile.All) {
		hostile.Check(t, fmt.Sprint(i), s, hostile.Styles(plain[i]))
	}
}

// store64 is a message_id as the pane keys it.
func store64(id int64) store.LogID { return store.LogID(id) }

// tap is a tap on the cell x, y.
func tap(t *testing.T, m *Shell, x, y int) {
	t.Helper()
	feed(m, tapAt(x, y)...)
}

// C12: a notice the client drops from memory takes its previews with it.
func TestPreviewNoticeDropped(t *testing.T) {
	m, f := picShell(Options{}, 100, 30)
	feed(m, picNotice("a"))
	keys(m, "up", "p")
	wantStates(t, "open", m, map[string]string{"a": "asked"})
	for i := range maxNotices {
		feed(m, privateNotice(fmt.Sprint("later ", i)))
	}
	if len(m.previews) != 0 || f.live(0) != 0 {
		t.Errorf("%d open, %d live", len(m.previews), f.live(0))
	}
}

// scrolledPics is a room scrolled back with message 25 of 40, which has a
// picture, selected on the pane's last rows, and its picture come after a
// move away and back, so that the header is held where it is.
func scrolledPics(t *testing.T) *Shell {
	t.Helper()
	recs := []rec{}
	for i := range 40 {
		recs = append(recs, picRec(i, fmt.Sprintf("message %d", i)))
	}
	recs[25] = picRec(25, "message 25", pics("a")...)
	m, _ := picShell(Options{}, 100, 30, recs...)
	keys(m, "up", "g")
	for range 25 {
		keys(m, "j")
	}
	keys(m, "p", "k", "j")
	picAnswer(t, m, pictureSize)
	if !m.pv.stay.ok {
		t.Fatalf("the header is not held:\n%s", plainScreen(m))
	}
	return m
}

// The header a picture's rows hold is let go by a tap on another message
// and by a jump to a linked one, as by any move (B16; found by the code
// review: the message stayed cut off at the pane's bottom).
func TestPreviewStayEndsWithAMove(t *testing.T) {
	whole := func(t *testing.T, m *Shell) {
		t.Helper()
		if a, b, top, n := selRows(t, m); a < top || b >= top+n {
			t.Errorf("rows %d to %d, the view from %d has %d:\n%s", a, b, top, n, plainScreen(m))
		}
	}
	t.Run("tap", func(t *testing.T) {
		m := scrolledPics(t)
		tap(t, m, 60, rowWith(m, "message 20"))
		if m.selItem().key.id != store64(at(0, 9, 20)) {
			t.Fatalf("message 20 is not selected:\n%s", plainScreen(m))
		}
		tap(t, m, 60, rowWith(m, "message 25"))
		whole(t, m)
	})
	t.Run("linked message", func(t *testing.T) {
		m := scrolledPics(t)
		m.msgWait = &msgWait{ref: m.cur, id: store64(at(0, 9, 25))}
		feed(m, tea.FocusMsg{})
		if m.msgWait != nil || m.pv.stay.ok {
			t.Fatalf("waits %v, held %v", m.msgWait != nil, m.pv.stay.ok)
		}
		whole(t, m)
	})
}

// A preview of another room changes no row of the pane in view, which it
// leaves as it is: what comes, fails, closes or gets another box there
// (found by the code review: it held the header of the room in view).
func TestPreviewOfAnotherRoomMovesNothing(t *testing.T) {
	ops := func(reacted bool) client.RoomView {
		st := store.New(store.Config{History: true})
		for i := range 40 {
			r := picRec(i, fmt.Sprintf("ops %d", i))
			r.room = "o"
			st.ApplyMessage([]byte(r.json()))
		}
		if reacted {
			st.ApplyReactions(fmt.Appendf(nil, `{"log_id":"%d","message_id":"%d","room_id":"o","reactions":[{"from":{"user_id":"carol"},"emojis":["👀"]}]}`,
				at(0, 10, 0), at(0, 9, 30)))
		}
		return roomViewOf(st, "o", "ada")
	}
	for name, input := range map[string]func(t *testing.T, m *Shell){
		"comes": func(t *testing.T, m *Shell) { picAnswer(t, m, pictureSize) },
		"fails": func(t *testing.T, m *Shell) { picFail(t, m, "no answer") },
		"closes": func(_ *testing.T, m *Shell) {
			feed(m, previewMsg{srv: 0, n: m.previewAsks[0].n, err: context.Canceled})
		},
		"cell size": func(t *testing.T, m *Shell) {
			picAnswer(t, m, pictureSize)
			feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 8, CellHeight: 40})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
			keys(m, "up", "p")
			m.goTo(roomRef{0, "o"})
			feed(m, serverMsg{0, ops(false)})
			keys(m, "esc", "up", "g")
			for range 30 {
				keys(m, "j")
			}
			if a, b, top, n := selRows(t, m); a < top || b != top+n-1 {
				t.Fatalf("the selected message is not at the bottom:\n%s", plainScreen(m))
			}
			input(t, m)
			if m.pv.stay.ok {
				t.Error("the header is held")
			}
			feed(m, serverMsg{0, ops(true)})
			has(t, "the reaction's row", m, "👀 1")
		})
	}
}

// The terminal's colors, told after the pane was laid out, take the hint
// from the cards (B4), and the numbers they are told by are the ones the
// shell compares without importing the indirect module.
func TestPreviewColorProfileLate(t *testing.T) {
	m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
	has(t, "before", m, "p: preview")
	feed(m, tea.ColorProfileMsg{Profile: 2})
	hasNot(t, "no colors", m, "p: preview")
	feed(m, tea.ColorProfileMsg{Profile: 3})
	has(t, "colors", m, "p: preview")
	if a, b := (tea.ColorProfileMsg{Profile: 2}).Profile.String(), (tea.ColorProfileMsg{Profile: 3}).Profile.String(); a != "Ascii" || b != "ANSI" {
		t.Errorf("profile 2 is %s, 3 is %s", a, b)
	}
}

// C24: a server that answers with hostile data as the picture: nothing of
// it is on the screen, and the row after the card is.
func TestPreviewHostilePicture(t *testing.T) {
	run := func(body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		defer s.Close()
		sess, err := client.New(client.Config{Address: "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"})
		if err != nil {
			t.Fatal(err)
		}
		url := s.URL + "/pic.png"
		e := upl("pic.png", url, og(map[string]any{"image": map[string]any{"url": url}}))
		m, _ := picShell(Options{}, 100, 30)
		m.hasPreview = func(_ int, url string) bool { return sess.HasPreview(url) }
		var fetch func() (client.Preview, error)
		m.fetchPreview = func(_ int, ctx context.Context, url string) func() (client.Preview, error) {
			fetch = sess.FetchPreview(ctx, url)
			return fetch
		}
		feed(m, serverMsg{0, viewOf(picRec(1, "x", e), picRec(2, "after the card"))})
		keys(m, "up", "k", "p")
		if fetch == nil {
			t.Fatal("not asked")
		}
		p, err := fetch()
		feed(m, previewMsg{srv: 0, n: m.previewAsks[0].n, p: p, err: err})
		has(t, "answered", m, "no preview: not a picture I can read", "after the card")
		return m.View().Content
	}
	plain := run("name")
	for name, body := range map[string]string{"alone": hostile.All, "after a PNG's first bytes": "\x89PNG\r\n\x1a\n" + hostile.All} {
		got := run(body)
		hostile.Check(t, name, got, hostile.Styles(plain))
		if got != plain {
			t.Errorf("%s: the screen shows more:\n%s", name, ansi.Strip(got))
		}
	}
}

// N204: files without an embed_id, or with one that another has too, are
// told apart by their place: each has its own preview and picture.
func TestN204_FilesWithoutTheirOwnID(t *testing.T) {
	for name, ids := range map[string][]any{
		"no ids":           {nil, nil},
		"the same id":      {"e", "e"},
		"a number":         {7, 8},
		"one without":      {"e", nil},
		"empty":            {"", ""},
		"a label's id too": {"label", "e"},
	} {
		t.Run(name, func(t *testing.T) {
			r := picRec(1, "x", append(pics("a", "b"), map[string]any{"kind": "x", "title": "label"})...)
			list := r.extra["body"].(map[string]any)["embeds"].([]any)
			for i, id := range append(ids, "label") {
				e := list[i].(map[string]any)
				if e["embed_id"] = id; id == nil {
					delete(e, "embed_id")
				}
			}
			m, f := picShell(Options{}, 100, 60, r)
			keys(m, "up", "p")
			wantStates(t, "opened", m, map[string]string{"a": "asked", "b": "waits"})
			picAnswer(t, m, pictureSize)
			wantStates(t, "one came", m, map[string]string{"a": "drawn", "b": "asked"})
			picAnswer(t, m, image.Pt(32, 32))
			wantStates(t, "both came", m, map[string]string{"a": "drawn", "b": "drawn"})
			ims := m.View().Images
			if len(ims) != 2 || ims[0].Image == ims[1].Image || ims[0].Height == ims[1].Height || !slices.Equal(f.urls(), []string{"a", "b"}) {
				t.Errorf("%d images, asked %v:\n%s", len(ims), f.urls(), plainScreen(m))
			}
			keys(m, "p")
			if len(m.previews) != 0 {
				t.Errorf("%d open after p", len(m.previews))
			}
		})
	}
}

// N205: the preview's `alt` and its stated size are not used: the card says
// nothing of them, whatever its preview's state, and the box is worked out
// from the picture that came.
func TestN205_PreviewAltAndSizeNotUsed(t *testing.T) {
	e := pics("a")
	e[0]["og"].(map[string]any)["image"] = map[string]any{"url": picOrigin + "a", "alt": "a red barn", "width": 10, "height": 4000}
	m, _ := picShell(Options{}, 100, 40, picRec(1, "x", e...))
	keys(m, "up")
	hasNot(t, "closed", m, "red barn")
	keys(m, "p")
	hasNot(t, "loading", m, "red barn")
	picFail(t, m, "no answer")
	hasNot(t, "failed", m, "red barn")
	keys(m, "p")
	picAnswer(t, m, pictureSize)
	hasNot(t, "drawn", m, "red barn")
	cols, rows := previewBox(pictureSize, m.cell, 100)
	if im := m.View().Images[0]; im.Width != cols || im.Height != rows {
		t.Errorf("box %dx%d, want %dx%d", im.Width, im.Height, cols, rows)
	}
}

// C19: scrolled back with the selected message on the pane's last rows, a
// picture that the last p asked for comes whole into view, or the header at
// the top of the pane where the message is taller (B16; the user,
// 2026-12-27: 1 row of 9 was in view). After a move of the user's, and for
// any other change of a preview's rows, the header keeps its row.
func TestPreviewAskedComesIntoView(t *testing.T) {
	recs := func(room string, names ...string) []rec {
		var out []rec
		for i := range 40 {
			r := picRec(i, fmt.Sprintf("message %d", i))
			if i == 25 {
				r = picRec(i, "message 25", pics(names...)...)
			}
			r.room = room
			out = append(out, r)
		}
		return out
	}
	to25 := func(m *Shell) {
		keys(m, "up", "g")
		for range 25 {
			keys(m, "j")
		}
	}
	setup := func(t *testing.T, names ...string) *Shell {
		t.Helper()
		m, _ := picShell(Options{}, 100, 30, recs("", names...)...)
		to25(m)
		if _, b, top, n := selRows(t, m); b != top+n-1 {
			t.Fatalf("message 25 is not on the last rows:\n%s", plainScreen(m))
		}
		return m
	}
	header := func(t *testing.T, m *Shell) int {
		t.Helper()
		a, _, top, _ := selRows(t, m)
		return a - top
	}
	shown := func(t *testing.T, step string, m *Shell) {
		t.Helper()
		a, b, top, n := selRows(t, m)
		if b-a+1 > n {
			if a != top {
				t.Errorf("%s: the header is on row %d of the pane, not at the top:\n%s", step, a-top, plainScreen(m))
			}
			return
		}
		if a < top || b >= top+n {
			t.Errorf("%s: rows %d to %d, the view from %d has %d:\n%s", step, a, b, top, n, plainScreen(m))
		}
		for _, im := range m.View().Images {
			if im.Clip.Dy() != im.Height {
				t.Errorf("%s: %d rows of %d in view:\n%s", step, im.Clip.Dy(), im.Height, plainScreen(m))
			}
		}
	}
	// stays runs step, after which the header is on the row it was on.
	stays := func(t *testing.T, name string, m *Shell, step func()) {
		t.Helper()
		row := header(t, m)
		step()
		if got := header(t, m); got != row {
			t.Errorf("%s: header %d to %d:\n%s", name, row, got, plainScreen(m))
		}
	}
	answerAll := func(t *testing.T, m *Shell, each func(i int)) {
		t.Helper()
		for i := 0; m.previewAsks[0] != nil; i++ {
			picAnswer(t, m, pictureSize)
			each(i)
		}
	}

	for name, names := range map[string][]string{
		"one picture": {"a"}, "two": {"a", "b"}, "taller than the pane": {"a", "b", "c", "d"},
	} {
		t.Run(name, func(t *testing.T) {
			m := setup(t, names...)
			keys(m, "p")
			came := 0
			answerAll(t, m, func(i int) { came++; shown(t, fmt.Sprint("picture ", i), m) })
			if came < min(len(names), 2) {
				t.Errorf("%d pictures came", came)
			}
			if len(m.View().Images) == 0 {
				t.Errorf("no picture:\n%s", plainScreen(m))
			}
		})
	}
	t.Run("after a failure", func(t *testing.T) {
		m := setup(t, "a", "b")
		keys(m, "p")
		stays(t, "the failure", m, func() { picFail(t, m, "no answer") })
		picAnswer(t, m, pictureSize)
		shown(t, "the picture", m)
	})
	t.Run("messages and a snapshot in between", func(t *testing.T) {
		m := setup(t, "a")
		keys(m, "p")
		more := append(recs("", "a"), picRec(40, "new"))
		more[25].log = more[25].id + 1
		feed(m, serverMsg{0, viewOf(more...)})
		picAnswer(t, m, pictureSize)
		shown(t, "the picture", m)
	})
	t.Run("with the reaction picker open", func(t *testing.T) {
		m := setup(t, "a")
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"reactions"}}}})
		keys(m, "p", "+")
		if m.react == nil {
			t.Fatal("no picker")
		}
		picAnswer(t, m, pictureSize)
		shown(t, "the picture", m)
	})
	t.Run("before the terminal's first answer", func(t *testing.T) {
		m := setup(t, "a")
		m.cell = image.Point{}
		keys(m, "p")
		stays(t, "the picture", m, func() { picAnswer(t, m, pictureSize) })
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		if len(m.View().Images) != 1 {
			t.Fatalf("no picture:\n%s", plainScreen(m))
		}
		shown(t, "the answer", m)
		stays(t, "another cell size", m, func() {
			feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 15})
		})
	})

	for name, move := range map[string]func(t *testing.T, m *Shell){
		"keys": func(_ *testing.T, m *Shell) { keys(m, "k", "j") },
		"wheel": func(_ *testing.T, m *Shell) {
			feed(m, tea.MouseWheelMsg{X: 60, Y: 5, Button: tea.MouseWheelUp})
			keys(m, "j")
		},
		"taps": func(t *testing.T, m *Shell) {
			tap(t, m, 60, rowWith(m, "message 20"))
			tap(t, m, 60, rowWith(m, "message 25"))
		},
		"a linked message": func(_ *testing.T, m *Shell) {
			m.msgWait = &msgWait{ref: m.cur, id: store64(at(0, 9, 25))}
			feed(m, tea.FocusMsg{})
		},
		"selection mode left": func(_ *testing.T, m *Shell) { keys(m, "esc"); to25(m) },
		"another size": func(_ *testing.T, m *Shell) {
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 28})
		},
	} {
		t.Run("a move: "+name, func(t *testing.T) {
			m := setup(t, "a", "b", "c")
			keys(m, "p")
			move(t, m)
			if m.selItem().key.id != store64(at(0, 9, 25)) {
				t.Fatalf("message 25 is not selected:\n%s", plainScreen(m))
			}
			came := 0
			stays(t, "the pictures", m, func() { answerAll(t, m, func(int) { came++ }) })
			if came == 0 {
				t.Error("no picture came")
			}
		})
	}
	t.Run("a move: fold and unfold", func(t *testing.T) {
		all := recs("")
		long := foldedPic(20, "a")
		long.id = at(0, 9, 25)
		all[25] = long
		m, _ := picShell(Options{}, 100, 50, all...)
		to25(m)
		keys(m, "p", "enter", "1", "enter", "1")
		hasNot(t, "unfolded", m, "more lines")
		stays(t, "the picture", m, func() { picAnswer(t, m, pictureSize) })
		if _, b, top, n := selRows(t, m); b < top+n {
			t.Errorf("the message fits, so nothing had to move:\n%s", plainScreen(m))
		}
	})
	t.Run("dropped and fetched again", func(t *testing.T) {
		m := setup(t, "a")
		keys(m, "p")
		picAnswer(t, m, image.Pt(10, 20)) // one row
		for k := range m.previews {
			m.pictures.Drop(k)
		}
		feed(m, tea.FocusMsg{})
		wantStates(t, "dropped", m, map[string]string{"a": "asked"})
		stays(t, "back, larger", m, func() { picAnswer(t, m, pictureSize) })
	})
	t.Run("closed and another cell size", func(t *testing.T) {
		m := setup(t, "a")
		keys(m, "p")
		picAnswer(t, m, image.Pt(320, 40))
		stays(t, "another cell size", m, func() {
			feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 5})
		})
		stays(t, "closed", m, func() { keys(m, "p") })
	})
	t.Run("for another room", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, recs("", "a")...)
		to25(m)
		keys(m, "p")
		st := store.New(store.Config{History: true})
		for _, r := range recs("o", "b") {
			st.ApplyMessage([]byte(r.json()))
		}
		m.goTo(roomRef{0, "o"})
		feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
		keys(m, "esc")
		to25(m)
		keys(m, "p")
		wantStates(t, "both open", m, map[string]string{"a": "asked", "b": "waits"})
		stays(t, "the other room's", m, func() { picAnswer(t, m, pictureSize) })
		picAnswer(t, m, pictureSize)
		shown(t, "this room's", m)
	})
}
