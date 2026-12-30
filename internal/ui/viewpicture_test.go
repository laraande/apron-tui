package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The view's picture (slice M3.12e1, docs/briefs/M3.12e1.md). The room's
// asks and the view's are both fakes, answered by hand.

// largeSize is a picture the room keeps smaller, so the view fetches its
// own.
var largeSize = image.Pt(1600, 900)

// viewAnswer gives the view's ask a picture of size, at its own size.
func viewAnswer(t *testing.T, m *Shell, size image.Point) {
	t.Helper()
	a := m.viewer.pic.ask
	if a == nil {
		t.Fatalf("the view has no ask:\n%s", plainScreen(m))
	}
	feed(m, pictureMsg{n: a.n, p: client.Preview{Image: image.NewRGBA(image.Rectangle{Max: size}), Size: size}})
}

func viewFail(t *testing.T, m *Shell, err error) {
	t.Helper()
	a := m.viewer.pic.ask
	if a == nil {
		t.Fatalf("the view has no ask:\n%s", plainScreen(m))
	}
	feed(m, pictureMsg{n: a.n, err: err})
}

// viewStateOf is closed, text, shown, asked, failed or waits.
func viewStateOf(m *Shell) string {
	v := m.viewer.pic
	switch {
	case m.top() != modeView:
		return "closed"
	case !v.on:
		return "text"
	case v.failed != "":
		return "failed"
	case v.img != nil:
		return "shown"
	case v.ask != nil:
		return "asked"
	}
	return "waits"
}

// viewName is the file the view is at, by its title.
func viewName(m *Shell) string { return strings.TrimPrefix(m.viewer.pic.url, picOrigin) }

func wantView(t *testing.T, step string, m *Shell, state, name string) {
	t.Helper()
	got := ""
	if m.viewer.pic.on {
		got = viewName(m)
	}
	if s := viewStateOf(m); s != state || got != name {
		t.Errorf("%s: %s %q, want %s %q\n%s", step, s, got, state, name, plainScreen(m))
	}
}

// viewShell is a shell on a message with the files of names, previews open,
// every room preview answered with a picture of size, so that `v` opens the
// view.
func viewShell(t *testing.T, o Options, w, h int, size image.Point, names ...string) (*Shell, *fetcher) {
	t.Helper()
	m, f := picShell(o, w, h, picRec(1, "x", pics(names...)...), picRec(2, "last"))
	keys(m, "up", "k", "p")
	for m.previewAsks[0] != nil {
		picAnswer(t, m, size)
	}
	return m, f
}

// C1.
func TestViewPictureGolden(t *testing.T) {
	for _, w := range []int{44, 100} {
		for _, tc := range []struct {
			name string
			half bool
			do   func(t *testing.T) *Shell
		}{
			{"shown", false, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, largeSize, "deploys.png", "b.png")
				keys(m, "v")
				viewAnswer(t, m, largeSize)
				return m
			}},
			{"loading", false, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, largeSize, "deploys.png", "b.png")
				keys(m, "v")
				return m
			}},
			{"failed", false, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, largeSize, "deploys.png", "b.png")
				keys(m, "v")
				viewFail(t, m, errors.New("no answer"))
				return m
			}},
			{"one file", false, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, pictureSize, "deploys.png")
				keys(m, "v")
				return m
			}},
			{"half blocks", true, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, largeSize, "deploys.png", "b.png")
				m.halfBlocks = true
				keys(m, "v")
				viewAnswer(t, m, largeSize)
				return m
			}},
			{"text", false, func(t *testing.T) *Shell {
				m, _ := viewShell(t, Options{}, w, 20, pictureSize, "deploys.png")
				keys(m, "v", "p")
				return m
			}},
		} {
			t.Run(fmt.Sprintf("%s %d", tc.name, w), func(t *testing.T) {
				m := tc.do(t)
				if ims := m.View().Images; len(ims) == 1 {
					c := ims[0].Clip
					rows := screenRows(m)
					for y := c.Min.Y; y < c.Max.Y; y++ {
						if s := strings.TrimSpace(rows[y]); s != "" {
							t.Errorf("row %d under the picture holds %q", y, s)
						}
					}
				}
				golden.RequireEqual(t, []byte(plainScreen(m)))
			})
		}
	}
}

// readPlain opens the selected message's text where `v` would show a picture:
// the menu's `Read as plain text` (M4.1e3, B3).
func readPlain(t *testing.T, m *Shell) tea.Cmd {
	t.Helper()
	m.menuEnter = time.Time{} // as time passing: Enter opens a menu again
	keys(m, "enter")
	cmd := choose(t, m, "Read as plain text")
	m.menuEnter = time.Time{}
	return cmd
}

// C2: what v opens (M4.1e3, B1, B2: the picture wherever the terminal can
// show one and the message has a file to show, opened before or not).
func TestViewOpens(t *testing.T) {
	recs := []rec{picRec(1, "x", pics("a", "b")...), picRec(2, "last")}
	for _, tc := range []struct {
		name    string
		do      func(t *testing.T) *Shell
		picture bool
	}{
		{"closed", func(*testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs...)
			keys(m, "up", "k")
			return m
		}, true},
		{"loading", func(*testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs...)
			keys(m, "up", "k", "p")
			return m
		}, true},
		{"drawn", func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a", "b")
			return m
		}, true},
		{"all failed", func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs...)
			keys(m, "up", "k", "p")
			picFail(t, m, "no answer")
			picFail(t, m, "no answer")
			return m
		}, true},
		{"some of each", func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs...)
			keys(m, "up", "k", "p")
			picFail(t, m, "no answer")
			return m
		}, true},
		{"the open one is hidden by the fold", func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 60, foldedPic(40, "a"))
			keys(m, "up", "p", "enter", "1")
			return m
		}, true},
		{"a failed one shown, a loading one hidden", func(t *testing.T) *Shell {
			embeds := []map[string]any{pics("a")[0]}
			for i := range 35 {
				embeds = append(embeds, map[string]any{"kind": "x", "title": fmt.Sprintf("label %d", i)})
			}
			m, _ := picShell(Options{}, 100, 80, picRec(1, "", append(embeds, pics("b")[0])...))
			keys(m, "up", "p")
			picFail(t, m, "no answer")
			keys(m, "enter", "1")
			wantStates(t, "folded", m, map[string]string{"a": "failed", "b": "asked"})
			return m
		}, true},
		{"a terminal too small", func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
			feed(m, tea.WindowSizeMsg{Width: 20, Height: 3})
			return m
		}, false},
		{"ASCII", func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
			m.opts.ASCII = true
			feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
			return m
		}, false},
		{"no colors", func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
			m.noColors = true
			return m
		}, false},
		{"a server notice", func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 30)
			feed(m, picNotice("a"))
			keys(m, "up", "p")
			return m
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.do(t)
			keys(m, "v")
			if m.viewer.pic.on != tc.picture {
				t.Errorf("picture %v, want %v:\n%s", m.viewer.pic.on, tc.picture, plainScreen(m))
			}
		})
	}
	// M4.1e3, B1: the picture at once, with one fetch; nothing opens, closes
	// or unfolds in the room.
	failed := map[string]string{"a": "failed", "b": "failed"}
	for name, tc := range map[string]struct {
		do     []string
		states map[string]string // the room's previews, nil for none
		recs   []rec
	}{
		"never opened":       {do: []string{"up", "k"}, recs: recs},
		"closed again":       {do: []string{"up", "k", "p", "p"}, recs: recs},
		"all failed":         {do: []string{"up", "k", "p"}, states: failed, recs: recs},
		"hidden by the fold": {do: []string{"up"}, recs: []rec{foldedPic(40, "a")}},
	} {
		m, f := picShell(Options{}, 100, 40, tc.recs...)
		keys(m, tc.do...)
		for range tc.states {
			picFail(t, m, "no answer")
		}
		wantStates(t, name, m, tc.states)
		if name == "hidden by the fold" && !strings.Contains(plainScreen(m), "more lines") {
			t.Fatalf("%s: not folded:\n%s", name, plainScreen(m))
		}
		previews, folded, asks, before := len(m.previews), len(m.unfolded), len(f.asks), plainScreen(m)
		keys(m, "v")
		wantView(t, name, m, "asked", "a")
		if len(f.asks) != asks || len(f.large) != 1 {
			t.Errorf("%s: %d room asks, %d before, and %d view asks", name, len(f.asks), asks, len(f.large))
		}
		wantStates(t, name+", in the view", m, tc.states)
		if len(m.previews) != previews || len(m.unfolded) != folded {
			t.Errorf("%s: previews %d, unfolded %d", name, len(m.previews), len(m.unfolded))
		}
		keys(m, "q")
		if plainScreen(m) != before {
			t.Errorf("%s: the room changed:\n%s", name, plainScreen(m))
		}
		wantStates(t, name+", closed", m, tc.states)
		if len(m.unfolded) != folded || len(f.asks) != asks || len(f.large) != 1 {
			t.Errorf("%s, closed: unfolded %d, %d room asks, %d view asks", name, len(m.unfolded), len(f.asks), len(f.large))
		}
	}
	// M4.1e3, B3: Read as plain text fetches nothing and asks the terminal
	// nothing.
	m, f := picShell(Options{}, 100, 40, recs...)
	keys(m, "up", "k")
	if cmd := readPlain(t, m); cmd != nil || m.imageSupportAsked {
		t.Errorf("plain text: command %v, terminal asked %v", cmd != nil, m.imageSupportAsked)
	}
	wantView(t, "text", m, "text", "")
	if len(f.asks)+len(f.large) != 0 {
		t.Errorf("asked %v", f.asks)
	}
}

// M4.1e3, B2: where `v` opens the text it fetches nothing and asks the
// terminal nothing. A ws:// server that is not on this machine is one such
// case; on this machine it shows the picture.
func TestViewTextWhereNoPicture(t *testing.T) {
	for name, tc := range map[string]struct {
		shell   func() (*Shell, *fetcher)
		picture bool
	}{
		"no file": {func() (*Shell, *fetcher) { return picShell(Options{}, 100, 40, picRec(1, "x")) }, false},
		"address not listed": {func() (*Shell, *fetcher) {
			m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			m.hasPreview = func(int, string) bool { return false }
			return m, f
		}, false},
		"ASCII": {func() (*Shell, *fetcher) {
			return picShell(Options{ASCII: true}, 100, 40, picRec(1, "x", pics("a")...))
		}, false},
		"no colors": {func() (*Shell, *fetcher) {
			return picShell(Options{NoColor: true}, 100, 40, picRec(1, "x", pics("a")...))
		}, false},
		"a screen too small": {func() (*Shell, *fetcher) {
			m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			keys(m, "up")
			feed(m, tea.WindowSizeMsg{Width: 20, Height: 3})
			return m, f
		}, false},
		"ws to another machine": {func() (*Shell, *fetcher) {
			m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			m.servers[0].addr = "ws://chat.example.com/ws"
			return m, f
		}, false},
		"ws to this machine": {func() (*Shell, *fetcher) {
			m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			m.servers[0].addr = "ws://127.0.0.1:8080/ws"
			return m, f
		}, true},
	} {
		m, f := tc.shell()
		keys(m, "up")
		cmd := keys(m, "v")
		if tc.picture {
			if !m.viewer.pic.on || len(f.large)+len(f.asks) != 1 {
				t.Errorf("%s: %s, %d fetches", name, viewStateOf(m), len(f.large)+len(f.asks))
			}
			continue
		}
		if viewStateOf(m) != "text" || len(f.asks)+len(f.large) != 0 || cmd != nil || m.imageSupportAsked {
			t.Errorf("%s: %s, %d fetches, terminal asked %v", name, viewStateOf(m), len(f.asks)+len(f.large), m.imageSupportAsked)
		}
	}
}

// C3: a tap on the reactions opens the text at who reacted.
func TestViewReactionTapIsText(t *testing.T) {
	// Longer than the screen, so that the text has to scroll to who reacted.
	r := picRec(1, strings.Repeat("line\n\n", 13), pics("a")...)
	r.reactions = map[string][]string{"bob": {"🎉"}}
	m, _ := picShell(Options{}, 100, 20, r, picRec(2, "last"))
	keys(m, "up", "k", "p")
	keys(m, "down") // the message's end, its card and reactions, into view
	picAnswer(t, m, pictureSize)
	y := rowWith(m, "🎉")
	if y < 0 {
		t.Fatalf("no reactions:\n%s", plainScreen(m))
	}
	tap(t, m, m.width-sidebarWidth(m.width)/2-30, y)
	wantView(t, "tap", m, "text", "")
	if rowWith(m, "🎉 bob") < 0 {
		t.Fatalf("who reacted is not on screen:\n%s", plainScreen(m))
	}
	keys(m, "g")
	if rowWith(m, "🎉 bob") >= 0 {
		t.Errorf("on screen at the top too:\n%s", plainScreen(m))
	}
}

// C4: p in the text.
func TestViewTextP(t *testing.T) {
	m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a", "b")...), picRec(2, "last"))
	keys(m, "up", "k")
	readPlain(t, m)
	keys(m, "p")
	wantView(t, "p with none open", m, "asked", "a")
	viewAnswer(t, m, largeSize)
	keys(m, "tab", "p")
	wantView(t, "back", m, "text", "")
	keys(m, "p")
	wantView(t, "the file shown last", m, "asked", "b")
	keys(m, "esc")
	if len(m.previews) != 0 || len(f.asks) != 0 {
		t.Errorf("the room's previews opened: %d", len(m.previews))
	}
	// The scroll is kept.
	long := picRec(1, strings.Repeat("line\n\n", 40), pics("a")...)
	m, _ = picShell(Options{}, 100, 20, long)
	keys(m, "up")
	readPlain(t, m)
	keys(m, "G")
	top := m.viewer.top
	keys(m, "p", "p")
	if m.viewer.top != top || top == 0 {
		t.Errorf("top %d, was %d", m.viewer.top, top)
	}
	// The two sentences.
	m, _ = picShell(Options{}, 100, 30, picRec(1, "x"))
	keys(m, "up", "v", "p")
	has(t, "no files", m, "no preview in this message")
	m, _ = picShell(Options{ASCII: true}, 100, 30, picRec(1, "x", pics("a")...))
	keys(m, "up", "v", "p")
	has(t, "ascii", m, "no preview: this terminal can't show one")
}

// C5: Tab and Shift+Tab, and closing.
func TestViewTab(t *testing.T) {
	m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a", "b", "c")
	before := plainScreen(m)
	keys(m, "v")
	wantView(t, "first", m, "shown", "a")
	for _, want := range []string{"b", "c", "a"} {
		keys(m, "tab")
		wantView(t, "tab", m, "shown", want)
	}
	keys(m, "shift+tab")
	wantView(t, "back", m, "shown", "c")
	for _, k := range []string{"esc", "q", "v"} {
		keys(m, k)
		if m.top() != modeSelection || len(m.previews) != 3 || plainScreen(m) != before {
			t.Errorf("%s: mode %v, %d previews:\n%s", k, m.top(), len(m.previews), plainScreen(m))
		}
		keys(m, "v")
	}
	one, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
	keys(one, "v", "tab", "shift+tab")
	wantView(t, "one file", one, "shown", "a")
	hasNot(t, "one file", one, "Tab next", "of 1")
	var names []string
	for i := range 12 {
		names = append(names, fmt.Sprintf("f%02d", i))
	}
	many, _ := viewShell(t, Options{}, 100, 60, pictureSize, names...)
	keys(many, "v")
	has(t, "ten", many, "1 of 10")
	keys(many, "shift+tab")
	wantView(t, "last of ten", many, "asked", "f09")
}

// C6: the first line by width: each part goes in its turn and stays gone.
func TestViewTitle(t *testing.T) {
	const name = "deploys-of-monday-with-errors.png"
	type form struct {
		from        int // the narrowest window that shows it
		left, right string
	}
	for _, tc := range []struct {
		title string
		names []string
		half  bool
		forms []form
		tail  string // what follows the cut name in a narrower window
	}{
		{"one file", []string{name}, false, []form{
			{65, "Bob  Today 09:01 · " + name, "actual size"},
			{52, "Bob  Today 09:01 · " + name, ""},
			{39, "Bob · " + name, ""},
			{33, name, ""},
		}, ""},
		{"two files", []string{name, "b"}, false, []form{
			{74, "Bob  Today 09:01 · " + name + " · 1 of 2", "actual size"},
			{61, "Bob  Today 09:01 · " + name + " · 1 of 2", ""},
			{48, "Bob · " + name + " · 1 of 2", ""},
			{42, name + " · 1 of 2", ""},
		}, " · 1 of 2"},
		{"one file, half-blocks", []string{name}, true, []form{
			{104, "Bob  Today 09:01 · " + name + " · coarse: no graphics in this terminal", "actual size"},
			{91, "Bob  Today 09:01 · " + name + " · coarse: no graphics in this terminal", ""},
			{61, "Bob  Today 09:01 · " + name + " · coarse", ""},
			{48, "Bob · " + name + " · coarse", ""},
			{42, name + " · coarse", ""},
		}, " · coarse"},
		{"two files, half-blocks", []string{name, "b"}, true, []form{
			{113, "Bob  Today 09:01 · " + name + " · 1 of 2 · coarse: no graphics in this terminal", "actual size"},
			{100, "Bob  Today 09:01 · " + name + " · 1 of 2 · coarse: no graphics in this terminal", ""},
			{70, "Bob  Today 09:01 · " + name + " · 1 of 2 · coarse", ""},
			{57, "Bob · " + name + " · 1 of 2 · coarse", ""},
			{51, name + " · 1 of 2 · coarse", ""},
		}, " · 1 of 2 · coarse"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			// A picture that fits every width, so that its size stays.
			m, _ := viewShell(t, Options{}, 120, 30, image.Pt(200, 100), tc.names...)
			m.halfBlocks = tc.half
			keys(m, "v")
			for w := 120; w >= 30; w-- {
				feed(m, tea.WindowSizeMsg{Width: w, Height: 30})
				rows := screenRows(m)
				for i, row := range rows {
					if n := len([]rune(row)); n > w {
						t.Fatalf("%d: row %d is %d cells", w, i, n)
					}
				}
				got := strings.TrimRight(rows[0], " ")
				i := slices.IndexFunc(tc.forms, func(f form) bool { return w >= f.from })
				if i < 0 {
					cut, ok := strings.CutSuffix(got, "…"+tc.tail)
					if !ok || cut == "" || !strings.HasPrefix(name, cut) {
						t.Errorf("%d: %q, want the name cut and %q", w, got, tc.tail)
					}
					continue
				}
				want := tc.forms[i].left
				if r := tc.forms[i].right; r != "" {
					want += strings.Repeat(" ", w-len([]rune(want))-len(r)) + r
				}
				if got != want {
					t.Errorf("%d: %q, want %q", w, got, want)
				}
			}
		})
	}
}

// C7: the box.
func TestViewBox(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 1))
	m, f := viewShell(t, Options{}, 100, 40, largeSize, "a")
	keys(m, "v")
	viewAnswer(t, m, largeSize)
	asks := len(f.large)
	for range 3000 {
		m.viewer.pic.size = image.Pt(1+rng.IntN(5000), 1+rng.IntN(5000))
		m.cell = image.Pt(1+rng.IntN(20), 1+rng.IntN(40))
		w, h := 30+rng.IntN(700), 4+rng.IntN(500)
		size := m.viewer.pic.size
		cols, rows, smaller := m.pictureBox(w, h)
		maxC, maxR := min(w, maxBoxCells), min(h-2, maxBoxCells)
		if cols < 1 || rows < 1 || cols > maxC || rows > maxR {
			t.Fatalf("%v in %dx%d: box %dx%d", size, w, h, cols, rows)
		}
		cw, ch := m.cell.X, m.cell.Y
		// Never enlarged: the box contains the picture at a scale of at
		// most 1 in one side.
		scale := min(float64(cols*cw)/float64(size.X), float64(rows*ch)/float64(size.Y))
		if scale > 1 && (size.X >= cw || size.Y >= ch) {
			t.Fatalf("%v cell %v: enlarged %v in %dx%d", size, m.cell, scale, cols, rows)
		}
		// In shape to a cell: at this scale, each side is within a cell.
		s := min(1, min(float64(maxC*cw)/float64(size.X), float64(maxR*ch)/float64(size.Y)))
		if d := float64(cols*cw) - float64(size.X)*s; d > float64(cw) || d < -float64(cw) {
			t.Fatalf("%v cell %v: cols %d off by %v", size, m.cell, cols, d)
		}
		if d := float64(rows*ch) - float64(size.Y)*s; d > float64(ch) || d < -float64(ch) {
			t.Fatalf("%v cell %v: rows %d off by %v", size, m.cell, rows, d)
		}
		if smaller != (size.X > maxC*cw || size.Y > maxR*ch) {
			t.Fatalf("smaller %v for %v", smaller, size)
		}
	}
	m.viewer.pic.size, m.cell = largeSize, image.Pt(10, 20)
	feed(m, tea.WindowSizeMsg{Width: 60, Height: 20}, tea.ImageSupportMsg{CellWidth: 8, CellHeight: 16})
	if len(f.large) != asks {
		t.Errorf("a resize asked: %d", len(f.large))
	}
}

// C8: the loading line until the terminal's answer.
func TestViewWaitsForTheTerminal(t *testing.T) {
	recs := []rec{picRec(1, "x", pics("a")...)}
	// M4.1e3, B5: the first v, View picture or p that opens one asks, once.
	for name, open := range map[string]func(m *Shell) tea.Cmd{
		"v": func(m *Shell) tea.Cmd { return keys(m, "v") },
		"View picture": func(m *Shell) tea.Cmd {
			keys(m, "enter")
			return choose(t, m, "View picture")
		},
		"p": func(m *Shell) tea.Cmd { return keys(m, "p") },
	} {
		m, _ := picShell(Options{}, 100, 30, recs...)
		m.cell = image.Point{}
		keys(m, "up")
		if !asksTerminal(open(m)) {
			t.Fatalf("%s: the terminal is not asked", name)
		}
		if name != "p" {
			viewAnswer(t, m, largeSize)
			has(t, name, m, "loading the preview…")
			if len(m.View().Images) != 0 {
				t.Errorf("%s: a picture before the answer", name)
			}
			feed(m, tea.ImageSupportMsg{CellWidth: 10, CellHeight: 20})
			if len(m.View().Images) != 1 {
				t.Errorf("%s: no picture:\n%s", name, plainScreen(m))
			}
			keys(m, "q")
			m.menuEnter = time.Time{}
		}
		for _, again := range []string{"v", "p"} {
			if asksTerminal(keys(m, again)) {
				t.Errorf("%s, then %s: asked twice", name, again)
			}
			keys(m, "q")
		}
	}
}

// asksTerminal reports whether cmd, or one it is made of, asks the terminal
// how it draws images.
func asksTerminal(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		return slices.ContainsFunc(batch, asksTerminal)
	}
	return reflect.TypeOf(msg) == reflect.TypeOf(tea.RequestImageSupport())
}

// C9: the hints.
func TestViewHints(t *testing.T) {
	m, _ := viewShell(t, Options{}, 100, 30, largeSize, "a", "b")
	keys(m, "v")
	g := m.glyphs()
	want := func(step string, w []string) {
		t.Helper()
		if got := m.viewHints(g); !slices.Equal(got, w) {
			t.Errorf("%s: %q, want %q", step, got, w)
		}
	}
	want("loading", []string{"Tab next · p text · q close", "p text · q close", "q close"})
	viewFail(t, m, errors.New("no answer"))
	want("failed", []string{"Enter try again · Tab next · p text · q close", "Enter try again · p text · q close",
		"Enter try again · q close", "q close"})
	keys(m, "p")
	want("text", []string{"p picture · q close", "q close"})
	m.noColors = true
	want("no pictures", []string{"q close"})
	one, _ := viewShell(t, Options{}, 100, 30, pictureSize, "a")
	m = one
	keys(m, "v")
	want("one file", []string{"p text · q close", "q close"})
	none, _ := picShell(Options{}, 100, 30, picRec(1, "x"))
	m = none
	keys(m, "up", "v")
	want("no file", []string{"q close"})
}

// C10.
func TestViewTakesNoMouse(t *testing.T) {
	m, _ := viewShell(t, Options{}, 100, 30, pictureSize, "a")
	keys(m, "v")
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("picture: %v", got)
	}
	keys(m, "p")
	if got := m.View().MouseMode; got != tea.MouseModeNone {
		t.Errorf("text: %v", got)
	}
}

// C13: a picture at its own size in the room is shown from there.
func TestViewRoomCopy(t *testing.T) {
	m, f := viewShell(t, Options{}, 100, 30, image.Pt(800, 480), "a")
	keys(m, "v")
	wantView(t, "800x480", m, "shown", "a")
	if len(f.large) != 0 {
		t.Errorf("asked %v", f.large)
	}
	m, f = viewShell(t, Options{}, 100, 30, image.Pt(801, 480), "a")
	keys(m, "v")
	wantView(t, "801x480", m, "asked", "a")
	if len(f.large) != 1 {
		t.Errorf("asked %v", f.large)
	}
}

// C14: the turn.
func TestViewTurn(t *testing.T) {
	m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a", "b", "c")...))
	keys(m, "up", "p", "v")
	wantView(t, "waits", m, "waits", "a")
	if len(f.large) != 0 || f.live(0) != 1 || f.asks[0].ctx.Err() != nil {
		t.Errorf("%d large, %d live", len(f.large), f.live(0))
	}
	picAnswer(t, m, largeSize)
	wantView(t, "asked", m, "asked", "a")
	if m.previewAsks[0] != nil || len(f.asks) != 1 {
		t.Errorf("the room asked for another: %v", f.urls())
	}
	viewAnswer(t, m, largeSize)
	if len(f.asks) != 1 {
		t.Errorf("asked %v", f.urls())
	}
	keys(m, "p")
	if got := f.urls(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("text: asked %v", got)
	}
}

// C16: the files of the view.
func TestViewFiles(t *testing.T) {
	listed := func(m *Shell, names ...string) {
		m.hasPreview = func(_ int, url string) bool {
			return slices.Contains(names, strings.TrimPrefix(url, picOrigin))
		}
	}
	frame := serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"ext:media"}}}}
	t.Run("listed no more", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b", "c")
		keys(m, "v")
		viewAnswer(t, m, largeSize)
		listed(m, "b", "c")
		feed(m, frame)
		wantView(t, "shown stays", m, "shown", "a")
		has(t, "count", m, "1 of 3")
		keys(m, "tab")
		wantView(t, "next", m, "asked", "b")
		has(t, "count", m, "1 of 2")
	})
	t.Run("listed no more, the room closed", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a", "b")...))
		keys(m, "up", "v")
		viewAnswer(t, m, largeSize)
		listed(m, "b")
		feed(m, frame)
		wantView(t, "shown stays", m, "shown", "a")
		has(t, "count", m, "1 of 2")
	})
	t.Run("a loading and a failed one", func(t *testing.T) {
		for _, fail := range []bool{false, true} {
			m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			keys(m, "up", "v")
			if fail {
				viewFail(t, m, errors.New("no answer"))
			}
			listed(m)
			feed(m, frame)
			wantView(t, "gone", m, "text", "")
		}
	})
	t.Run("kept at its own size", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a", "b")
		listed(m, "b")
		feed(m, frame)
		keys(m, "v")
		wantView(t, "a kept", m, "shown", "a")
		has(t, "count", m, "1 of 2")
	})
	t.Run("the eleventh the view is at", func(t *testing.T) {
		var names []string
		for i := range 11 {
			names = append(names, fmt.Sprintf("f%02d", i))
		}
		r := picRec(1, "x", pics(names[1:]...)...)
		m, _ := picShell(Options{}, 100, 60, r)
		keys(m, "up", "v", "shift+tab")
		wantView(t, "tenth", m, "asked", "f10")
		more := picRec(1, "x", pics(names...)...)
		more.log = more.id + 1
		for i, e := range more.extra["body"].(map[string]any)["embeds"].([]any) {
			// Each file keeps its id of its own.
			e.(map[string]any)["embed_id"] = fmt.Sprintf("e%d", i-1)
		}
		feed(m, serverMsg{0, viewOf(more)})
		wantView(t, "eleventh", m, "asked", "f10")
		has(t, "count", m, "11 of 11")
	})
	t.Run("another room", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
		keys(m, "v")
		m.goTo(roomRef{0, "o"})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
		wantView(t, "text", m, "text", "")
		if got := m.viewHints(m.glyphs()); !slices.Equal(got, []string{"q close"}) {
			t.Errorf("hints %q", got)
		}
		keys(m, "p")
		has(t, "p", m, "no preview in this message")
	})
	t.Run("Return as \\n", func(t *testing.T) {
		m, _ := viewShell(t, Options{ReturnLF: true}, 100, 40, largeSize, "a")
		keys(m, "v")
		viewFail(t, m, errors.New("no answer"))
		m.enhanced = false
		keys(m, "ctrl+j")
		wantView(t, "again", m, "asked", "a")
	})
	t.Run("no preview before the frame", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a")
		keys(m, "v")
		viewFail(t, m, client.ErrNoPreview)
		wantView(t, "text", m, "text", "")
		hasNot(t, "no line", m, "no preview: no preview")
		has(t, "before the frame", m, "p picture · q close")
		listed(m)
		feed(m, frame)
		wantView(t, "after the frame", m, "text", "")
		hasNot(t, "after the frame", m, "p picture")
	})
	t.Run("drawn small in the room, listed no more", func(t *testing.T) {
		for _, names := range [][]string{{"a", "b"}, {"a"}} {
			m, f := viewShell(t, Options{}, 100, 40, largeSize, names...)
			listed(m, "b")
			feed(m, frame)
			if len(m.previews) != len(names) {
				t.Fatalf("%d previews open in the room", len(m.previews))
			}
			keys(m, "v")
			if len(names) == 1 {
				wantView(t, "no other", m, "text", "")
				if len(f.large) != 0 {
					t.Errorf("asked %v", f.large)
				}
				continue
			}
			wantView(t, "another", m, "asked", "b")
			hasNot(t, "count", m, " of ")
		}
	})
}

// C15: the states against the inputs, and the orders of events.
func TestViewStates(t *testing.T) {
	recs := func() []rec { return []rec{picRec(1, "x", pics("a", "b")...), picRec(2, "last")} }
	// Each state is on message 1; a is the file of the states with one.
	states := map[string]func(t *testing.T) *Shell{
		"text": func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs()...)
			keys(m, "up", "k", "v", "p") // its ask is cancelled
			return m
		},
		// Its file went while it was asked for.
		"text, no files": func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a")
			keys(m, "v")
			r := picRec(1, "x")
			r.log = r.id + 50
			feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
			return m
		},
		"waits": func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 40, recs()...)
			keys(m, "up", "k", "p", "v")
			return m
		},
		"asked": func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b")
			keys(m, "v")
			return m
		},
		"shown": func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b")
			keys(m, "v")
			viewAnswer(t, m, largeSize)
			return m
		},
		"failed": func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b")
			keys(m, "v")
			viewFail(t, m, errors.New("no answer"))
			return m
		},
	}
	changed := func(m *Shell, mod func(r *rec)) {
		all := recs()
		mod(&all[0])
		all[0].log = all[0].id + 100
		feed(m, serverMsg{0, viewOf(all...)})
	}
	inputs := map[string]func(t *testing.T, m *Shell){
		"p":         func(_ *testing.T, m *Shell) { keys(m, "p") },
		"tab":       func(_ *testing.T, m *Shell) { keys(m, "tab") },
		"shift+tab": func(_ *testing.T, m *Shell) { keys(m, "shift+tab") },
		"enter":     func(_ *testing.T, m *Shell) { keys(m, "enter") },
		"esc":       func(_ *testing.T, m *Shell) { keys(m, "esc") },
		"q":         func(_ *testing.T, m *Shell) { keys(m, "q") },
		"v":         func(_ *testing.T, m *Shell) { keys(m, "v") },
		// The answer to the last ask of all, which only "asked" still waits
		// for.
		"its picture": func(_ *testing.T, m *Shell) {
			feed(m, pictureMsg{n: m.askCount, p: client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 2, 2)), Size: image.Pt(2, 2)}})
		},
		"its failure": func(_ *testing.T, m *Shell) { feed(m, pictureMsg{n: m.askCount, err: errors.New("late")}) },
		"deleted":     func(_ *testing.T, m *Shell) { changed(m, func(r *rec) { r.extra["deleted"] = true }) },
		// A tombstone may keep the log_id (§4.4, store.wins).
		"deleted at the same log_id": func(_ *testing.T, m *Shell) {
			all := recs()
			all[0].extra["deleted"] = true
			feed(m, serverMsg{0, viewOf(all...)})
		},
		"session over": func(_ *testing.T, m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Closed}}) },
		"file gone": func(_ *testing.T, m *Shell) {
			changed(m, func(r *rec) { r.extra["body"].(map[string]any)["embeds"] = []any{} })
		},
		"signed out": func(_ *testing.T, m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}) },
		"another account": func(_ *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "ada", NewIdentity: true}})
		},
		"dropped address": func(_ *testing.T, m *Shell) {
			m.hasPreview = func(int, string) bool { return false }
			feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"ext:media"}}}})
		},
		"connection": func(_ *testing.T, m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) },
	}
	// want is each cell: state and file.
	want := map[string]map[string]string{}
	all := func(s string) map[string]string {
		m := map[string]string{}
		for in := range inputs {
			m[in] = s
		}
		return m
	}
	with := func(base string, over map[string]string) map[string]string {
		m := all(base)
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	gone := map[string]string{"deleted": "text", "deleted at the same log_id": "text", "session over": "text", "file gone": "text", "signed out": "text", "another account": "text", "dropped address": "text"}
	merge := func(a, b map[string]string) map[string]string {
		for k, v := range b {
			a[k] = v
		}
		return a
	}
	closes := map[string]string{"esc": "closed", "q": "closed", "v": "closed"}
	want["text"] = with("text", merge(map[string]string{"p": "asked a"}, closes))
	want["text, no files"] = with("text", merge(map[string]string{}, closes))
	want["waits"] = with("waits a", merge(merge(map[string]string{"p": "text", "tab": "waits b", "shift+tab": "waits b"}, closes), gone))
	want["asked"] = with("asked a", merge(merge(map[string]string{"p": "text", "tab": "asked b", "shift+tab": "asked b", "its picture": "shown a", "its failure": "failed a"}, closes), gone))
	want["shown"] = with("shown a", merge(merge(map[string]string{"p": "text", "tab": "asked b", "shift+tab": "asked b"}, closes),
		map[string]string{"deleted": "text", "deleted at the same log_id": "text", "session over": "text", "file gone": "text", "signed out": "text", "another account": "text"}))
	want["failed"] = with("failed a", merge(merge(map[string]string{"p": "text", "tab": "asked b", "shift+tab": "asked b", "enter": "asked a"}, closes), gone))
	for sn, state := range states {
		for in, input := range inputs {
			t.Run(sn+" "+in, func(t *testing.T) {
				m := state(t)
				input(t, m)
				w := strings.Fields(want[sn][in])
				name := ""
				if len(w) > 1 {
					name = w[1]
				}
				wantView(t, in, m, w[0], name)
				if m.viewer.pic.img != nil && viewStateOf(m) != "shown" {
					t.Error("a picture held")
				}
				if sn == "text, no files" && in == "p" {
					has(t, "why", m, "no preview in this message")
				}
			})
		}
	}
}

// C15: the orders of events.
func TestViewOrders(t *testing.T) {
	t.Run("the room's fetch of the same file", func(t *testing.T) {
		for _, size := range []image.Point{pictureSize, largeSize} {
			m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
			keys(m, "up", "p", "v")
			picAnswer(t, m, size)
			if size == pictureSize {
				wantView(t, "small", m, "shown", "a")
			} else {
				wantView(t, "large", m, "asked", "a")
			}
		}
	})
	t.Run("the room's fails", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
		keys(m, "up", "p", "v")
		picFail(t, m, "no answer")
		wantView(t, "asked", m, "asked", "a")
		keys(m, "esc")
		has(t, "room's line", m, "no preview: no answer")
	})
	t.Run("the room's fetch ends as the view closes", func(t *testing.T) {
		m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a", "b")...))
		keys(m, "up", "p", "v", "esc")
		picAnswer(t, m, pictureSize)
		if got := f.urls(); !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("asked %v", got)
		}
	})
	t.Run("Tab round before the first answer", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b")
		keys(m, "v")
		first := m.viewer.pic.ask.n
		keys(m, "tab", "tab")
		feed(m, pictureMsg{n: first, err: errors.New("old")})
		wantView(t, "second counts", m, "asked", "a")
	})
	t.Run("Esc, v on another message, then the first answer", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...), picRec(2, "y", pics("b")...))
		keys(m, "up", "k", "v")
		first := m.viewer.pic.ask.n
		keys(m, "esc", "j", "v")
		feed(m, pictureMsg{n: first, p: client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 2, 2)), Size: image.Pt(2, 2)}})
		wantView(t, "dropped", m, "asked", "b")
	})
	t.Run("a new snapshot with the same file", func(t *testing.T) {
		m, f := viewShell(t, Options{}, 100, 40, largeSize, "a")
		keys(m, "v")
		r := picRec(1, "edited", pics("a")...)
		r.log = r.id + 100
		feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
		wantView(t, "goes on", m, "asked", "a")
		if f.large[0].ctx.Err() != nil {
			t.Error("cancelled")
		}
	})
	t.Run("another url", func(t *testing.T) {
		m, f := viewShell(t, Options{}, 100, 40, largeSize, "a")
		keys(m, "v")
		r := picRec(1, "x", pics("b")...)
		r.log = r.id + 100
		feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
		wantView(t, "text", m, "text", "")
		keys(m, "p")
		wantView(t, "new", m, "asked", "b")
		if f.large[0].ctx.Err() == nil {
			t.Error("not cancelled")
		}
	})
	t.Run("the message goes, then p", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
		keys(m, "v")
		r := picRec(1, "x")
		r.extra["deleted"], r.log = true, r.id+100
		feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
		has(t, "tombstone", m, "message deleted")
		keys(m, "p")
		has(t, "p", m, "no preview in this message")
	})
	t.Run("the room's preview is dropped", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, pictureSize, "a")
		keys(m, "v")
		for k := range m.previews {
			m.pictures.Drop(k)
		}
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 40})
		wantView(t, "stays", m, "shown", "a")
	})
	t.Run("the frame drops the shown one, then Tab", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a", "b")
		keys(m, "v")
		viewAnswer(t, m, largeSize)
		m.hasPreview = func(_ int, url string) bool { return url == picOrigin+"b" }
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"ext:media"}}}})
		keys(m, "tab")
		wantView(t, "b", m, "asked", "b")
		hasNot(t, "count", m, "of 2")
	})
	t.Run("the session is replaced", func(t *testing.T) {
		m, f := viewShell(t, Options{}, 100, 40, largeSize, "a")
		keys(m, "v")
		old := m.viewer.pic.ask.n
		m.connect(0, Server{Session: &client.Session{}})
		feed(m, pictureMsg{n: old, err: errors.New("old")})
		if m.viewer.pic.on || f.large[0].ctx.Err() == nil {
			t.Error("kept")
		}
	})
	t.Run("a session that ends", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 40, largeSize, "a")
		keys(m, "v")
		viewFail(t, m, context.Canceled)
		wantView(t, "text", m, "text", "")
	})
}

// C15, N204: the view's picture of a file without an id of its own belongs to
// the file's place, so an upload added before it takes the view to the text,
// and `p` then starts whole at the top left.
func TestN204_ViewPictureFollowsThePlace(t *testing.T) {
	files := pics("a", "b")
	r := picRec(1, "x", files...)
	for _, e := range r.extra["body"].(map[string]any)["embeds"].([]any) {
		delete(e.(map[string]any), "embed_id")
	}
	m, _ := picShell(Options{}, 100, 40, r)
	keys(m, "up", "v")
	viewAnswer(t, m, largeSize)
	atSize(t, m, zoomActual)
	keys(m, "j", "l")
	if g := geom(t, m); g.x == 0 || g.y == 0 {
		t.Fatalf("not moved: %d,%d", g.x, g.y)
	}
	moved := picRec(1, "x", pics("z", "a", "b")...)
	for _, e := range moved.extra["body"].(map[string]any)["embeds"].([]any) {
		delete(e.(map[string]any), "embed_id")
	}
	moved.log = r.id + 100
	feed(m, serverMsg{0, viewOf(moved)})
	wantView(t, "text", m, "text", "")
	keys(m, "p")
	viewAnswer(t, m, largeSize)
	wantPlace(t, "after p", m, zoomWhole, 0, 0)
}

// C12: at no moment two large pictures, none while closed or in the text.
func TestViewHoldsOne(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 9))
	recs := []rec{picRec(1, "x", pics("a", "b", "c")...), picRec(2, "y", pics("d")...), picRec(3, "last")}
	for range 40 {
		m, _ := picShell(Options{}, 100, 40, recs...)
		keys(m, "up")
		for step := range 200 {
			switch rng.IntN(14) {
			case 0:
				keys(m, "p")
			case 1:
				keys(m, "v")
			case 2:
				keys(m, "tab")
			case 3:
				keys(m, "enter")
			case 4:
				keys(m, "esc")
			case 5:
				keys(m, "k")
			case 6:
				keys(m, "j")
			case 7:
				if m.previewAsks[0] != nil {
					picAnswer(t, m, largeSize)
				}
			case 8, 9:
				if m.viewer.pic.ask != nil {
					viewAnswer(t, m, largeSize)
				}
			case 10:
				if m.viewer.pic.ask != nil {
					viewFail(t, m, errors.New("no answer"))
				}
			case 11:
				r := picRec(1, "x", pics("a", "b")...)
				r.log = r.id + int64(step) + 100
				r.extra["deleted"] = rng.IntN(2) == 0
				feed(m, serverMsg{0, viewOf(r, recs[1], recs[2])})
			case 12:
				m.hasPreview = func(_ int, url string) bool { return rng.IntN(2) == 0 }
				feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"ext:media"}}}})
			case 13:
				if rng.IntN(20) == 0 {
					feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
				}
			}
			v := m.viewer.pic
			if v.img != nil && (!v.on || m.top() != modeView) {
				t.Fatalf("step %d: a picture held with no picture view", step)
			}
			if v.ask != nil && (!v.on || v.img != nil) {
				t.Fatalf("step %d: an ask with a picture or no view", step)
			}
		}
		for m.top() == modeView {
			keys(m, "esc")
		}
		if m.viewer.pic.img != nil || m.viewer.pic.ask != nil {
			t.Fatal("held after closing")
		}
	}
}

// pixelCounter is a picture that counts the reads of its pixels.
type pixelCounter struct {
	*image.RGBA
	reads *int
}

func (p pixelCounter) At(x, y int) color.Color { *p.reads++; return p.RGBA.At(x, y) }

// C17: the same value over frames, none of its pixels read.
func TestViewSameValue(t *testing.T) {
	m, _ := viewShell(t, Options{}, 100, 30, largeSize, "a")
	keys(m, "v")
	reads := 0
	img := pixelCounter{image.NewRGBA(image.Rectangle{Max: largeSize}), &reads}
	feed(m, pictureMsg{n: m.viewer.pic.ask.n, p: client.Preview{Image: img, Size: largeSize}})
	first := m.View().Images[0].Image
	feed(m, tea.WindowSizeMsg{Width: 90, Height: 30})
	if m.View().Images[0].Image != first || first != image.Image(img) || reads != 0 {
		t.Errorf("another value, or %d reads", reads)
	}
}

// C18: y's words.
func TestViewCopyWords(t *testing.T) {
	// M4.1e3, B7: where v would show a picture, the words name the menu,
	// whatever state the room's preview is in.
	const long, short = "copied — if nothing was copied, press Enter, then Read as plain text", "copied — no paste? try Enter"
	for name, do := range map[string]func(t *testing.T) *Shell{
		"open": func(t *testing.T) *Shell {
			m, _ := viewShell(t, Options{}, 100, 30, pictureSize, "a")
			return m
		},
		"never opened": func(*testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
			keys(m, "up")
			return m
		},
		"loading": func(*testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
			keys(m, "up", "p")
			return m
		},
		"failed": func(t *testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
			keys(m, "up", "p")
			picFail(t, m, "no answer")
			return m
		},
		"closed again": func(*testing.T) *Shell {
			m, _ := picShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
			keys(m, "up", "p", "p")
			return m
		},
	} {
		m := do(t)
		keys(m, "y")
		has(t, name, m, long)
		feed(m, tea.WindowSizeMsg{Width: 44, Height: 30})
		keys(m, "y")
		has(t, name+", narrow", m, short)
	}
	big, _ := picShell(Options{}, 100, 30, picRec(1, strings.Repeat("y", notify.MaxCopy+1), pics("a")...))
	keys(big, "up", "y")
	if got := big.notice.text.String(); got != "too large to copy; Enter, then Read as plain text" {
		t.Errorf("%q", got)
	}
	ascii, _ := picShell(Options{ASCII: true}, 100, 30, picRec(1, "x", pics("a")...))
	keys(ascii, "up", "y")
	has(t, "ascii", ascii, "press v")
	hasNot(t, "ascii", ascii, "Read as plain text")
}

// C20: hostile data in the title, og.image's URL, the author's name and as
// the failure's words, each with a marker after it that is drawn.
func TestViewHostileData(t *testing.T) {
	run := func(bad string) []string {
		e1 := upl(bad+"TITLE", picOrigin+"a", og(map[string]any{"image": map[string]any{"url": picOrigin + bad}}))
		e2 := upl("b", picOrigin+"b", og(map[string]any{"image": map[string]any{"url": picOrigin + "b"}}))
		r := picRec(1, "x", e1, e2)
		r.name = bad + "NAME"
		m, _ := picShell(Options{}, 160, 40, r)
		keys(m, "up", "p")
		picFail(t, m, "bad "+bad)
		picFail(t, m, "bad "+bad)
		// M4.1e3: v alone opens the picture view, with a new fetch.
		keys(m, "v")
		out := []string{m.View().Content}
		has(t, "count", m, "1 of 2")
		has(t, "the file's name", m, "TITLE")
		viewFail(t, m, errors.New("bad "+bad+"WHY"))
		has(t, "the failure's words", m, "WHY")
		has(t, "the file's name, failed", m, "TITLE")
		out = append(out, m.View().Content)
		keys(m, "enter")
		viewAnswer(t, m, pictureSize)
		has(t, "the file's name, shown", m, "TITLE")
		out = append(out, m.View().Content)
		keys(m, "p")
		has(t, "the author's name", m, "NAME")
		return append(out, m.View().Content)
	}
	plain := run("name")
	for i, s := range run(hostile.All) {
		hostile.Check(t, fmt.Sprint(i), s, hostile.Styles(plain[i]))
	}
}
