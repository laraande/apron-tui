package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The view's picture larger than whole (slice M3.12e2,
// docs/briefs/M3.12e2.md). A cell is 10 by 20 pixels (picShell).

// bigSize has three sizes at 100 by 20: the whole 0.4, the full width 0.625
// and actual size, 160 by 45 cells.
var bigSize = image.Pt(1600, 900)

// sized is the view on a picture of size at w by h, of two files.
func sized(t *testing.T, w, h int, size image.Point) *Shell {
	t.Helper()
	m, _ := viewShell(t, Options{}, w, h, size, "a.png", "b.png")
	keys(m, "v")
	if m.viewer.pic.ask != nil {
		viewAnswer(t, m, size)
	}
	return m
}

// geom is the picture on screen.
func geom(t *testing.T, m *Shell) picGeom {
	t.Helper()
	g, ok := m.pictureGeom()
	if !ok {
		t.Fatalf("no picture on screen:\n%s", plainScreen(m))
	}
	return g
}

// atSize presses Enter until the picture is at z.
func atSize(t *testing.T, m *Shell, z zoom) {
	t.Helper()
	for range 3 {
		if geom(t, m).zoom == z {
			return
		}
		keys(m, "enter")
	}
	t.Fatalf("no size %v in %v", z, geom(t, m).sizes)
}

func wantPlace(t *testing.T, step string, m *Shell, z zoom, x, y int) {
	t.Helper()
	if g := geom(t, m); g.zoom != z || g.x != x || g.y != y {
		t.Errorf("%s: %v at %d,%d, want %v at %d,%d", step, g.zoom, g.x, g.y, z, x, y)
	}
}

// C1.
func TestPictureSizes(t *testing.T) {
	cell := image.Pt(10, 20)
	all := []zoom{zoomWhole, zoomWidth, zoomActual}
	two := []zoom{zoomWhole, zoomActual}
	one := []zoom{zoomWhole}
	for _, tc := range []struct {
		name string
		size image.Point
		w, h int
		want []zoom
	}{
		{"fits", image.Pt(800, 300), 100, 20, one},
		{"three", bigSize, 100, 20, all},
		{"two, the width limits the whole", bigSize, 44, 20, two},
		{"full width 1.1 times the whole", image.Pt(2000, 792), 100, 20, two},
		{"full width over 1.1 times the whole", image.Pt(2000, 793), 100, 20, all},
		{"actual 1.1 times the full width", image.Pt(1100, 3600), 100, 20, two},
		{"actual over 1.1 times the full width", image.Pt(1101, 3600), 100, 20, all},
		{"actual 1.1 times the whole", image.Pt(1100, 300), 100, 20, one},
		{"actual over 1.1 times the whole", image.Pt(1101, 300), 100, 20, two},
		{"smaller than a cell", image.Pt(1, 1), 100, 20, one},
		{"1 by 25 million", image.Pt(1, 25_000_000), 100, 20, two},
		{"25 million by 1", image.Pt(25_000_000, 1), 100, 20, two},
		{"past 297 cells", image.Pt(3500, 100), 400, 30, two},
	} {
		got := pictureSizes(tc.size, cell, tc.w, tc.h)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		// None is larger than actual size.
		if slices.Contains(got, zoomWidth) && tc.w*cell.X >= tc.size.X {
			t.Errorf("%s: the full width enlarges", tc.name)
		}
	}
}

// C2.
func TestViewSmallerByLittle(t *testing.T) {
	m := sized(t, 100, 20, image.Pt(1100, 300))
	has(t, "label", m, "whole picture")
	hasNot(t, "bar", m, "Enter")
	before := plainScreen(m)
	keys(m, "enter")
	if plainScreen(m) != before || m.viewer.pic.zoom != zoomWhole {
		t.Errorf("Enter changed it:\n%s", plainScreen(m))
	}
}

// C3.
func TestViewEnterRound(t *testing.T) {
	for _, ret := range []string{"enter", "ctrl+j"} {
		m := sized(t, 100, 20, bigSize)
		m.opts.ReturnLF, m.enhanced = true, false
		wantPlace(t, "opens", m, zoomWhole, 0, 0)
		keys(m, ret)
		wantPlace(t, "full width", m, zoomWidth, 0, 0)
		keys(m, "G")
		wantPlace(t, "moved", m, zoomWidth, 0, 11)
		keys(m, ret)
		// Row 11 of the picture at 0.625 is row 17.6 of it at actual size.
		wantPlace(t, "actual", m, zoomActual, 0, 18)
		keys(m, "l", ret)
		wantPlace(t, "whole", m, zoomWhole, 0, 0)
		keys(m, ret, ret)
		wantPlace(t, "round again", m, zoomActual, 0, 0)
	}
}

// C4.
func TestViewMoveKeys(t *testing.T) {
	// 160 by 45 cells on 100 by 18: 60 columns and 27 rows to move.
	m := sized(t, 100, 20, bigSize)
	atSize(t, m, zoomActual)
	for _, tc := range []struct {
		key  string
		x, y int
	}{
		{"k", 0, 0}, {"up", 0, 0}, {"h", 0, 0}, {"left", 0, 0}, {"b", 0, 0}, {"pgup", 0, 0}, {"g", 0, 0},
		{"j", 0, 2}, {"down", 0, 4}, {"k", 0, 2}, {"up", 0, 0},
		{"l", 4, 0}, {"right", 8, 0}, {"h", 4, 0}, {"left", 0, 0},
		{"space", 0, 16}, {"b", 0, 0}, {"pgdown", 0, 16}, {"pgup", 0, 0},
		{"l", 4, 0}, {"G", 4, 27}, {"j", 4, 27}, {"down", 4, 27}, {"space", 4, 27}, {"pgdown", 4, 27}, {"g", 4, 0},
	} {
		keys(m, tc.key)
		wantPlace(t, tc.key, m, zoomActual, tc.x, tc.y)
	}
	for range 20 {
		keys(m, "l")
	}
	wantPlace(t, "right edge", m, zoomActual, 60, 0)
	keys(m, "right")
	wantPlace(t, "at the edge", m, zoomActual, 60, 0)
	// One way: only across, and only down.
	wide := sized(t, 100, 20, image.Pt(4000, 200))
	atSize(t, wide, zoomActual)
	keys(wide, "j", "space", "G", "l")
	wantPlace(t, "across only", wide, zoomActual, 4, 0)
	tall := sized(t, 100, 20, bigSize)
	atSize(t, tall, zoomWidth)
	keys(tall, "l", "right", "j")
	wantPlace(t, "down only", tall, zoomWidth, 0, 2)
	// Larger and fitting, and the whole: nothing moves.
	for _, m := range []*Shell{sized(t, 400, 30, image.Pt(3500, 100)), sized(t, 100, 20, bigSize)} {
		if geom(t, m).zoom == zoomWhole && m.width == 400 {
			atSize(t, m, zoomActual)
		}
		z := geom(t, m).zoom
		keys(m, "j", "l", "space", "G")
		wantPlace(t, "fits", m, z, 0, 0)
	}
	// The picture rows less two are at least one.
	low := sized(t, 100, 4, bigSize)
	atSize(t, low, zoomActual)
	keys(low, "space")
	wantPlace(t, "two rows", low, zoomActual, 0, 1)
}

// C5.
func TestViewPlaceStaysInside(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 2))
	m := sized(t, 100, 20, bigSize)
	names := []string{"j", "k", "h", "l", "space", "b", "g", "G", "enter"}
	for round := range 600 {
		size := image.Pt(1+rng.IntN(6000), 1+rng.IntN(6000))
		m.cell = image.Pt(1+rng.IntN(20), 1+rng.IntN(40))
		m.viewer.pic.size = size
		resize(m, 30+rng.IntN(500), 4+rng.IntN(200))
		for range 20 {
			keys(m, names[rng.IntN(len(names))])
			g := geom(t, m)
			if g.x < 0 || g.y < 0 || g.x > g.maxX() || g.y > g.maxY() {
				t.Fatalf("%d: %v outside: %+v", round, size, g)
			}
		}
		keys(m, "G")
		for range 2000 {
			if g := geom(t, m); g.x == g.maxX() {
				break
			}
			keys(m, "l")
		}
		g := geom(t, m)
		if g.x != g.maxX() || g.y != g.maxY() || g.zoom != zoomWhole && (g.cols-g.x > g.viewW || g.rows-g.y > g.viewH) {
			t.Fatalf("%d: the last row and column: %+v", round, g)
		}
		// A move and its opposite, away from the edges.
		for _, p := range [][2]string{{"j", "k"}, {"l", "h"}, {"space", "b"}} {
			keys(m, "g")
			for range 3 {
				keys(m, "j", "l")
			}
			g := geom(t, m)
			keys(m, p[0], p[1])
			page := max(g.viewH-2, 1)
			away := p[0] == "j" && g.y+2 <= g.maxY() || p[0] == "l" && g.x+4 <= g.maxX() || p[0] == "space" && g.y+page <= g.maxY()
			if back := geom(t, m); away && (back.x != g.x || back.y != g.y) {
				t.Fatalf("%d: %v from %d,%d ends at %d,%d", round, p, g.x, g.y, back.x, back.y)
			}
		}
	}
}

// C6.
func TestViewPercent(t *testing.T) {
	g := picGeom{zoom: zoomActual, viewW: 100, viewH: 18, cols: 400, rows: 318}
	for _, tc := range []struct {
		cols, rows, x, y int
		long, short      string
	}{
		{100, 318, 0, 0, "actual size · 0% down", "0%↓"},
		{400, 18, 0, 0, "actual size · 0% across", "0%→"},
		{400, 318, 0, 0, "actual size · 0% down, 0% across", "0%↓ 0%→"},
		{400, 318, 1, 1, "actual size · 1% down, 1% across", "1%↓ 1%→"},
		{400, 318, 299, 299, "actual size · 99% down, 99% across", "99%↓ 99%→"},
		{400, 318, 300, 300, "actual size · 100% down, 100% across", "100%↓ 100%→"},
		{400, 318, 150, 120, "actual size · 40% down, 50% across", "40%↓ 50%→"},
		{100, 18, 0, 0, "", ""},
	} {
		g.cols, g.rows, g.x, g.y = tc.cols, tc.rows, tc.x, tc.y
		if long, short := pictureFar(g, " · "); long != tc.long || short != tc.short {
			t.Errorf("%+v: %q %q", tc, long, short)
		}
	}
	m := sized(t, 100, 20, bigSize)
	atSize(t, m, zoomActual)
	has(t, "start", m, "actual size · 0% down, 0% across")
	keys(m, "G")
	has(t, "end", m, "actual size · 100% down, 0% across")
}

// C7.
func TestViewTitleMoving(t *testing.T) {
	const name = "deploys-of-monday-with-errors.png"
	const long, short = "actual size · 0% down, 0% across", "0%↓ 0%→"
	for _, half := range []bool{false, true} {
		reason, coarse := "", ""
		if half {
			reason, coarse = " · coarse: no graphics in this terminal", " · coarse"
		}
		for _, names := range [][]string{{name}, {name, "b"}} {
			of := ""
			if len(names) > 1 {
				of = " · 1 of 2"
			}
			forms := [][2]string{
				{"Bob  Today 09:01 · " + name + of + reason, long},
				{"Bob  Today 09:01 · " + name + of + reason, short},
				{"Bob  Today 09:01 · " + name + of + coarse, short},
				{"Bob · " + name + of + coarse, short},
				{name + of + coarse, short},
			}
			m, _ := viewShell(t, Options{}, 120, 30, image.Pt(4000, 4000), names...)
			m.halfBlocks = half
			keys(m, "v")
			viewAnswer(t, m, image.Pt(4000, 4000))
			atSize(t, m, zoomActual)
			for w := 140; w >= minWidth; w-- {
				resize(m, w, 30)
				for i, row := range screenRows(m) {
					if n := len([]rune(row)); n > w {
						t.Fatalf("%d: row %d is %d cells", w, i, n)
					}
				}
				got := strings.TrimRight(screenRows(m)[0], " ")
				i := slices.IndexFunc(forms, func(f [2]string) bool { return len([]rune(f[0]+f[1]))+2 <= w })
				if i < 0 {
					if !strings.HasSuffix(got, "  "+short) || !strings.Contains(got, "…") {
						t.Errorf("%v %d: %q, want the name cut and %q", names, w, got, short)
					}
					continue
				}
				f := forms[i]
				want := f[0] + strings.Repeat(" ", w-len([]rune(f[0]+f[1]))) + f[1]
				if got != want {
					t.Errorf("%d: %q, want %q", w, got, want)
				}
			}
		}
	}
}

// C8.
func TestViewSizeHints(t *testing.T) {
	m := sized(t, 100, 20, bigSize)
	g := m.glyphs()
	want := func(step string, w ...string) {
		t.Helper()
		if got := m.viewHints(g); !slices.Equal(got, w) {
			t.Errorf("%s: %q, want %q", step, got, w)
		}
	}
	want("whole", "Enter full width · Tab next · p text · q close", "Enter full width · p text · q close",
		"Enter full width · q close", "q close")
	keys(m, "enter")
	want("full width", "j/k move · Enter actual size · Tab next · p text · q close",
		"j/k move · Enter actual size · p text · q close", "j/k move · Enter actual size · q close",
		"j/k · Enter actual size · q close", "Enter actual size · Tab next · p text · q close",
		"Enter actual size · p text · q close", "Enter actual size · q close", "q close")
	keys(m, "enter")
	want("actual", "h/j/k/l move · Enter whole · Tab next · p text · q close",
		"h/j/k/l move · Enter whole · p text · q close", "h/j/k/l move · Enter whole · q close",
		"h/j/k/l · Enter whole · q close", "Enter whole · Tab next · p text · q close",
		"Enter whole · p text · q close", "Enter whole · q close", "q close")
	one, _ := viewShell(t, Options{}, 100, 20, bigSize, "a")
	m = one
	keys(m, "v")
	viewAnswer(t, m, bigSize)
	atSize(t, m, zoomActual)
	want("one file", "h/j/k/l move · Enter whole · p text · q close", "h/j/k/l move · Enter whole · q close",
		"h/j/k/l · Enter whole · q close", "Enter whole · p text · q close", "Enter whole · q close", "q close")
	// Wide enough for the hints beside the location, down to 44 columns.
	for w := 100; w >= 44; w-- {
		resize(m, w, 20)
		rows := screenRows(m)
		bar := rows[len(rows)-1]
		if len([]rune(bar)) > w || !strings.Contains(bar, "q close") {
			t.Errorf("%d: %q", w, bar)
		}
	}
}

// C9.
func TestViewSizeGolden(t *testing.T) {
	for _, w := range []int{44, 100} {
		for _, z := range []zoom{zoomWidth, zoomActual} {
			t.Run(fmt.Sprintf("%v %d", z.next(), w), func(t *testing.T) {
				size := image.Pt(1600, 2400)
				m, _ := viewShell(t, Options{}, w, 20, size, "deploys.png", "b.png")
				m.halfBlocks = true
				keys(m, "v")
				viewAnswer(t, m, size)
				atSize(t, m, z)
				keys(m, "space", "l")
				rows := screenRows(m)
				for _, row := range rows[1 : len(rows)-1] {
					if strings.TrimSpace(row) != "" {
						t.Errorf("row under the picture holds %q", row)
					}
				}
				golden.RequireEqual(t, []byte(plainScreen(m)))
			})
		}
	}
}

// C27 (B17): at phone width the guest mark, the server's name and `live` make
// way for a hint that names the move and Enter.
func TestViewHintAtPhoneWidth(t *testing.T) {
	// tall moves only down at full width and both ways at actual size; narrow
	// moves only down at actual size; small has one size and does not move.
	tall, narrow, small := image.Pt(1600, 2400), image.Pt(400, 4000), image.Pt(200, 100)
	type setup struct {
		name  string
		size  image.Point
		state string // how the view stands: "" whole, or see below
		set   func(m *Shell)
		w     int
		want  string // the bar, its run of blanks before the hint as "|"
	}
	guest := func(m *Shell) { m.servers[0].guest = true }
	dnd := func(m *Shell) {
		s := &m.servers[0]
		s.hasStatus, s.statusKnown, s.status = true, true, client.StatusDND
	}
	unsent := func(m *Shell) { feed(m, outboxOf(post(1, "hello", client.Queued))) }
	for _, tc := range []setup{
		{"moves down, full width", tall, "width", nil, 44, " VIEW|j/k · Enter actual size · q close"},
		{"moves down, full width, as narrow as its hint", tall, "width", nil, 41, " VIEW|j/k · Enter actual size · q close"},
		{"moves down, full width, a cell too narrow for its hint", tall, "width", nil, 40, " VIEW  live · Example Chat|q close"},
		{"moves both ways", tall, "actual", nil, 44, " VIEW  live|h/j/k/l · Enter whole · q close"},
		{"moves down, actual size", narrow, "actual", nil, 44, " VIEW  live|j/k · Enter whole · q close"},
		{"whole, more sizes", tall, "", nil, 44, " VIEW  live|Enter full width · q close"},
		{"failed", tall, "failed", nil, 44, " VIEW  live|Enter try again · q close"},
		{"one size", small, "", nil, 44, " VIEW  live · Example Chat|p text · q close"},
		{"loading", tall, "loading", nil, 44, " VIEW  live · Example Chat|p text · q close"},
		{"the text", tall, "text", nil, 44, " VIEW  live · Example Chat|q close"},
		{"wide", tall, "actual", nil, 100, " VIEW  live · Example Chat|h/j/k/l move · Enter whole · Tab next · p text · q close"},
		{"wide enough for the name", tall, "actual", nil, 59, " VIEW  live · Example Chat|h/j/k/l · Enter whole · q close"},
		{"one cell short of the name", tall, "actual", nil, 58, " VIEW  live|h/j/k/l move · Enter whole · p text · q close"},
		{"guest", tall, "actual", guest, 44, " VIEW  live|h/j/k/l · Enter whole · q close"},
		{"guest, room for the name", tall, "actual", guest, 60, " VIEW  live · Example Chat|h/j/k/l · Enter whole · q close"},
		{"guest, room for both", tall, "actual", guest, 100, " VIEW  live · Example Chat · guest (new identity)|h/j/k/l move · Enter whole · p text · q close"},
		{"guest, one size", small, "", guest, 44, " VIEW  live · Example Chat|"},
		{"dnd stays", tall, "actual", dnd, 44, " VIEW  dnd|h/j/k/l · Enter whole · q close"},
		{"the outbox's count stays, live goes", tall, "actual", unsent, 48, " VIEW  1 unsent|h/j/k/l · Enter whole · q close"},
		{"the outbox's count stays, the name goes", tall, "actual", unsent, 57, " VIEW  live · 1 unsent|h/j/k/l · Enter whole · q close"},
		{"paused stays", tall, "actual", func(m *Shell) {
			m.servers[0].hasStatus = true
			m.servers[0].quiet = client.Quiet{Paused: true, Until: paneNow.Add(time.Hour)}
		}, 60, " VIEW  paused until 10:50|h/j/k/l · Enter whole · q close"},
		{"connecting", tall, "failed", func(m *Shell) { m.servers[0].state = client.Connecting }, 44, " VIEW  connecting · Example Chat|q close"},
		{"reconnected", tall, "actual", func(m *Shell) { m.servers[0].conn.againAt = paneNow }, 44, " VIEW  reconnected 09:50 · Example Chat|"},
		{"a reason", tall, "actual", func(m *Shell) { m.servers[0].lastErr = "server error: no" }, 44, " VIEW  live · Example Chat · server error: …|"},
		{"a notice", tall, "actual", func(m *Shell) { m.say("copied the whole message", stPlain) }, 44, " VIEW  copied the whole message|q close"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names := []string{"a.png", "b.png"}
			m, _ := viewShell(t, Options{}, 100, 20, tc.size, names...)
			keys(m, "v")
			switch tc.state {
			case "loading":
			case "failed":
				viewFail(t, m, errors.New("no answer"))
			default:
				if m.viewer.pic.ask != nil {
					viewAnswer(t, m, tc.size)
				}
			}
			resize(m, tc.w, 20)
			switch tc.state {
			case "width":
				atSize(t, m, zoomWidth)
			case "actual":
				atSize(t, m, zoomActual)
			case "text":
				keys(m, "p")
			}
			if tc.set != nil {
				tc.set(m)
			}
			rows := screenRows(m)
			bar := strings.TrimRight(rows[len(rows)-1], " ")
			left, hint, _ := strings.Cut(tc.want, "|")
			gap := strings.TrimSuffix(strings.TrimPrefix(bar, left), hint)
			ok := strings.HasPrefix(bar, left) && strings.HasSuffix(bar, hint) && strings.TrimSpace(gap) == ""
			if hint == "" {
				ok = bar == left
			} else {
				ok = ok && len(gap) >= 2
			}
			if !ok {
				t.Errorf("%q, want %q", bar, tc.want)
			}
			if len([]rune(bar)) > tc.w {
				t.Errorf("%d cells: %q", len([]rune(bar)), bar)
			}
		})
	}
}

// C10.
func TestViewMouseOnlyWhileMoving(t *testing.T) {
	m := sized(t, 100, 20, bigSize)
	want := func(step string, on bool) {
		t.Helper()
		mode := tea.MouseModeNone
		if on {
			mode = tea.MouseModeCellMotion
		}
		if got := m.View().MouseMode; got != mode {
			t.Errorf("%s: mouse %v", step, got)
		}
	}
	want("whole", false)
	keys(m, "enter")
	want("full width", true)
	keys(m, "enter")
	want("actual", true)
	m.mouseOff = true
	want("capture off", false)
	keys(m, "ctrl+y")
	want("Ctrl+Y does nothing", false)
	m.mouseOff = false
	resize(m, 20, 3)
	want("too small", false)
	resize(m, 100, 20)
	keys(m, "p")
	want("text", false)
	keys(m, "p")
	want("loading", false)
	viewFail(t, m, errors.New("no answer"))
	want("failed", false)
	keys(m, "enter")
	viewAnswer(t, m, bigSize)
	want("again", true)
	keys(m, "esc")
	want("closed", true) // the room's
	if m.top() == modeView {
		t.Fatal("still open")
	}
	keys(m, "o")
	want("o's view", false)
	keys(m, "esc", "v")
	viewAnswer(t, m, bigSize)
	atSize(t, m, zoomActual)
	r := picRec(1, "x")
	r.log = r.id + 100
	feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
	want("the picture went", false)
	fits := sized(t, 400, 30, image.Pt(3500, 100))
	atSize(t, fits, zoomActual)
	m = fits
	want("fits", false)
}

// C11.
func TestViewWheel(t *testing.T) {
	m := sized(t, 100, 20, bigSize)
	atSize(t, m, zoomActual)
	send := func(b tea.MouseButton, mods tea.KeyMod) {
		feed(m, tea.MouseWheelMsg{X: 3, Y: 4, Button: b, Mod: mods})
	}
	send(tea.MouseWheelDown, 0)
	wantPlace(t, "down", m, zoomActual, 0, 2)
	send(tea.MouseWheelRight, 0)
	wantPlace(t, "right", m, zoomActual, 4, 2)
	send(tea.MouseWheelUp, 0)
	wantPlace(t, "up", m, zoomActual, 4, 0)
	send(tea.MouseWheelLeft, 0)
	wantPlace(t, "left", m, zoomActual, 0, 0)
	for _, mods := range []tea.KeyMod{tea.ModShift, tea.ModCtrl, tea.ModAlt} {
		send(tea.MouseWheelDown, mods)
		send(tea.MouseWheelRight, mods)
		wantPlace(t, "modifier", m, zoomActual, 0, 0)
	}
	feed(m, tapAt(10, 5)...)
	feed(m, tea.MouseClickMsg{X: 10, Y: 5, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 14, Y: 9, Button: tea.MouseLeft},
		tea.MouseReleaseMsg{X: 14, Y: 9})
	wantPlace(t, "clicks and drags", m, zoomActual, 0, 0)
	if m.top() != modeView {
		t.Fatal("a tap closed it")
	}
	m.confirm = &confirmState{question: "Quit? y/N"}
	m.push(modeConfirm)
	send(tea.MouseWheelDown, 0)
	wantPlace(t, "under a question", m, zoomActual, 0, 0)
	m.pop()
	m.confirm = nil
	m.mouseOff = true
	send(tea.MouseWheelDown, 0)
	wantPlace(t, "capture off", m, zoomActual, 0, 0)
	m.mouseOff = false
	// After the mouse was given back.
	keys(m, "p")
	send(tea.MouseWheelDown, 0)
	keys(m, "p")
	viewAnswer(t, m, bigSize)
	wantPlace(t, "given back", m, zoomActual, 0, 0)
	// A press on the picture, q, the release in the same cell.
	room := sized(t, 100, 20, bigSize)
	atSize(t, room, zoomActual)
	feed(room, tea.MouseClickMsg{X: 40, Y: 5, Button: tea.MouseLeft})
	keys(room, "q")
	before := plainScreen(room)
	feed(room, tea.MouseReleaseMsg{X: 40, Y: 5, Button: tea.MouseLeft})
	if room.pressed != nil || plainScreen(room) != before {
		t.Errorf("a tap in the room:\n%s", plainScreen(room))
	}
}

// C26.
func TestViewWheelAfterClose(t *testing.T) {
	recs := []rec{picRec(1, "x"), picRec(2, "y", pics("a")...), picRec(3, "last")}
	open := func(t *testing.T, z zoom, size image.Point) (*Shell, *time.Time) {
		t.Helper()
		m, _ := picShell(Options{}, 100, 20, recs...)
		now := paneNow
		m.now = func() time.Time { return now }
		keys(m, "up", "k", "v", "p")
		viewAnswer(t, m, size)
		atSize(t, m, z)
		return m, &now
	}
	up := tea.MouseWheelMsg{X: 3, Y: 4, Button: tea.MouseWheelUp}
	for _, closer := range []string{"q", "esc", "v"} {
		m, now := open(t, zoomActual, bigSize)
		keys(m, closer)
		sel := m.pv.sel
		for range 5 {
			*now = now.Add(250 * time.Millisecond)
			feed(m, up)
		}
		feed(m, tea.MouseWheelMsg{X: 3, Y: 4, Button: tea.MouseWheelUp, Mod: tea.ModShift})
		if m.pv.sel != sel {
			t.Errorf("%s: the swing moved the room", closer)
		}
		*now = now.Add(300 * time.Millisecond)
		feed(m, up)
		if m.pv.sel == sel {
			t.Errorf("%s: not after a rest", closer)
		}
	}
	for name, step := range map[string]func(m *Shell){
		"a key":   func(m *Shell) { keys(m, "?"); keys(m, "esc") },
		"a click": func(m *Shell) { feed(m, tea.MouseClickMsg{X: 99, Y: 19, Button: tea.MouseLeft}) },
	} {
		m, _ := open(t, zoomActual, bigSize)
		keys(m, "q")
		sel := m.pv.sel
		step(m)
		feed(m, up)
		if m.pv.sel == sel {
			t.Errorf("after %s: dropped", name)
		}
	}
	for name, do := range map[string]func(m *Shell){
		"the text":        func(m *Shell) { keys(m, "p", "q") },
		"a whole picture": func(m *Shell) { keys(m, "enter", "q") },
	} {
		m, _ := open(t, zoomActual, bigSize)
		do(m)
		sel := m.pv.sel
		feed(m, up)
		if m.pv.sel == sel {
			t.Errorf("after closing %s: dropped", name)
		}
	}
}

// C12.
func TestViewSizeAcrossResizes(t *testing.T) {
	moved := func(t *testing.T, z zoom) *Shell {
		t.Helper()
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, z)
		keys(m, "j", "j", "l", "l")
		return m
	}
	m := moved(t, zoomActual)
	wantPlace(t, "before", m, zoomActual, 8, 4)
	resize(m, 90, 25)
	wantPlace(t, "kept", m, zoomActual, 8, 4)
	keys(m, "G")
	for range 30 {
		keys(m, "l")
	}
	resize(m, 140, 40)
	wantPlace(t, "to the edge", m, zoomActual, 20, 7)
	resize(m, 90, 25)
	wantPlace(t, "as remembered", m, zoomActual, 70, 22)
	// A key that moves nothing keeps what is remembered; one that moves makes
	// what is on screen the remembered.
	for _, tc := range []struct {
		key  string
		x, y int
	}{{"l", 70, 22}, {"h", 16, 7}} {
		resize(m, 90, 25)
		resize(m, 140, 40)
		keys(m, tc.key)
		resize(m, 90, 25)
		wantPlace(t, "after "+tc.key, m, zoomActual, tc.x, tc.y)
	}
	// Another cell size: the same pixels of the picture.
	m = moved(t, zoomActual)
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 20, CellHeight: 40})
	wantPlace(t, "cells twice as large, and it fits across", m, zoomActual, 0, 2)
	feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
	wantPlace(t, "and back", m, zoomActual, 8, 4)
	// Cells so large that the chosen size is no longer one of the sizes.
	cells := func(m *Shell, w, h int) {
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: w, CellHeight: h})
	}
	m = moved(t, zoomWidth)
	cells(m, 20, 40)
	wantPlace(t, "full width, wider than the picture", m, zoomActual, 0, 3)
	cells(m, 10, 20)
	wantPlace(t, "full width at the old cells", m, zoomWidth, 0, 4)
	// With a key between, what was then on screen is the remembered: row 5
	// at 40 pixels a row is row 10 at 20.
	cells(m, 20, 40)
	keys(m, "j")
	wantPlace(t, "moved between", m, zoomActual, 0, 5)
	cells(m, 10, 20)
	wantPlace(t, "actual size at the old cells", m, zoomActual, 0, 10)
	m = moved(t, zoomActual)
	cells(m, 40, 80)
	wantPlace(t, "actual size, and the whole is as large", m, zoomWhole, 0, 0)
	keys(m, "j") // changes nothing
	cells(m, 10, 20)
	wantPlace(t, "actual size again", m, zoomActual, 8, 4)
	// Narrower than the picture by 1.15, past the 1.1: the whole. A screen of
	// 4 rows makes the full width one of the sizes to begin with.
	m = sized(t, 100, 4, image.Pt(1150, 300))
	atSize(t, m, zoomWidth)
	resize(m, 100, 20)
	wantPlace(t, "full width, narrower than the picture by 1.15", m, zoomWhole, 0, 0)
	// The full width in a window wider than the picture, or nearly as wide.
	for _, w := range []int{170, 150} {
		m = moved(t, zoomWidth)
		resize(m, w, 20)
		if g := geom(t, m); g.zoom != zoomActual {
			t.Errorf("%d: %v", w, g.zoom)
		}
		resize(m, 100, 20)
		wantPlace(t, "full width again", m, zoomWidth, 0, 4)
		resize(m, w, 20)
		keys(m, "j")
		y := geom(t, m).y
		resize(m, 100, 20)
		if g := geom(t, m); g.zoom != zoomActual || g.y != y {
			t.Errorf("%d: %v at %d after j, want actual at %d", w, g.zoom, g.y, y)
		}
	}
	// The one width at which actual size is exactly 1.1 times the full width,
	// which is no size of its own there (TestPictureSizes): not the whole, a
	// tenth as large.
	m = sized(t, 99, 20, image.Pt(1100, 3600))
	atSize(t, m, zoomWidth)
	resize(m, 100, 20)
	wantPlace(t, "exactly 1.1 times", m, zoomActual, 0, 0)
	// Full width where the screen is high enough for the whole to be as large.
	m = moved(t, zoomWidth)
	resize(m, 100, 60)
	if g := geom(t, m); g.zoom != zoomWhole {
		t.Errorf("high: %v", g.zoom)
	}
	// Actual size where the picture fits: the last of the sizes.
	m = moved(t, zoomActual)
	resize(m, 200, 60)
	if g := geom(t, m); g.zoom != zoomWhole {
		t.Errorf("fits: %v", g.zoom)
	}
	resize(m, 100, 20)
	wantPlace(t, "fits, then not", m, zoomActual, 8, 4)
	// Resized while the text is shown.
	m = moved(t, zoomActual)
	keys(m, "p")
	resize(m, 90, 25)
	keys(m, "p")
	viewAnswer(t, m, bigSize)
	wantPlace(t, "from the text", m, zoomActual, 8, 4)
}

// C13.
func TestViewSizeKept(t *testing.T) {
	moved := func(t *testing.T) *Shell {
		t.Helper()
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		keys(m, "j", "l")
		return m
	}
	m := moved(t)
	keys(m, "p", "p")
	viewAnswer(t, m, bigSize)
	wantPlace(t, "fetched again", m, zoomActual, 4, 2)
	keys(m, "p", "p")
	viewFail(t, m, errors.New("no answer"))
	keys(m, "enter")
	viewAnswer(t, m, bigSize)
	wantPlace(t, "tried again", m, zoomActual, 4, 2)
	// From the room's copy: a small picture on a small screen.
	small := sized(t, 30, 8, image.Pt(800, 480))
	atSize(t, small, zoomActual)
	keys(small, "j", "l")
	keys(small, "p", "p")
	if small.viewer.pic.img == nil {
		t.Fatal("not the room's copy")
	}
	wantPlace(t, "the room's copy", small, zoomActual, 4, 2)
	for name, do := range map[string]func(m *Shell){
		"Tab":       func(m *Shell) { keys(m, "tab", "shift+tab") },
		"Shift+Tab": func(m *Shell) { keys(m, "shift+tab", "tab") },
		"v again":   func(m *Shell) { keys(m, "q", "v") },
		"other dimensions": func(m *Shell) {
			keys(m, "p", "p")
			viewAnswer(t, m, image.Pt(1601, 900))
		},
		"another URL": func(m *Shell) {
			keys(m, "p")
			r := picRec(1, "x", pics("z", "b.png")...)
			r.log = r.id + 100
			feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
			keys(m, "p")
		},
		"another file": func(m *Shell) {
			keys(m, "p")
			r := picRec(1, "x", pics("b.png")...)
			r.log = r.id + 100
			feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
			keys(m, "p")
		},
	} {
		m := moved(t)
		do(m)
		if m.viewer.pic.img == nil {
			if m.viewer.pic.ask == nil {
				t.Fatalf("%s: no ask:\n%s", name, plainScreen(m))
			}
			viewAnswer(t, m, bigSize)
		}
		if g := geom(t, m); g.zoom != zoomWhole || m.viewer.pic.atY != 0 {
			t.Errorf("%s: %v", name, g.zoom)
		}
	}
	// A terminal too small.
	m = moved(t)
	resize(m, 29, 20)
	keys(m, "enter", "j", "l", "g", "G")
	if v := m.viewer.pic; v.zoom != zoomActual || v.atX != 40 || v.atY != 40 {
		t.Errorf("changed: %v %v %v", v.zoom, v.atX, v.atY)
	}
	resize(m, 100, 20)
	wantPlace(t, "as before", m, zoomActual, 4, 2)
}

// C14: the states and orders that the other tests do not reach.
func TestViewSizeStates(t *testing.T) {
	t.Run("waiting and failed", func(t *testing.T) {
		m, _ := viewShell(t, Options{}, 100, 20, bigSize, "a", "b")
		keys(m, "v")
		for _, step := range []string{"asked", "failed"} {
			keys(m, "j", "l", "space", "G")
			feed(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			if v := m.viewer.pic; v.zoom != zoomWhole || v.atY != 0 || m.capturing() {
				t.Errorf("%s: %v %v", step, v.zoom, v.atY)
			}
			if step == "asked" {
				keys(m, "enter")
				wantView(t, "enter", m, "asked", "a")
				viewFail(t, m, errors.New("no answer"))
			}
		}
	})
	t.Run("the text scrolls and keeps the place", func(t *testing.T) {
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		keys(m, "j", "p", "j", "h", "l", "left", "right", "enter")
		feed(m, tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		wantView(t, "text", m, "text", "")
		keys(m, "p")
		viewAnswer(t, m, bigSize)
		wantPlace(t, "back", m, zoomActual, 0, 2)
	})
	t.Run("the picture goes", func(t *testing.T) {
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		m.View()
		r := picRec(1, "x")
		r.extra["deleted"], r.log = true, r.id+100
		feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
		wantView(t, "text", m, "text", "")
		if m.capturing() || len(m.View().Images) != 0 || m.viewer.pic.parts.held != nil {
			t.Error("kept")
		}
		keys(m, "p")
		has(t, "p", m, "no preview in this message")
	})
	t.Run("the frame drops its address", func(t *testing.T) {
		dropped := serverMsg{0, client.ServerChanged{Server: proto.Server{Capabilities: []string{"ext:media"}}}}
		// The room keeps it at its own size: the same file, kept.
		m := sized(t, 30, 8, image.Pt(800, 480))
		atSize(t, m, zoomActual)
		keys(m, "j")
		m.hasPreview = func(int, string) bool { return false }
		feed(m, dropped)
		keys(m, "p", "p")
		wantPlace(t, "kept", m, zoomActual, 0, 2)
		// Else another, whole, or no preview.
		for _, listed := range []string{"b.png", ""} {
			m := sized(t, 100, 20, bigSize)
			atSize(t, m, zoomActual)
			m.hasPreview = func(_ int, url string) bool { return url == picOrigin+listed }
			feed(m, dropped)
			wantPlace(t, "still shown", m, zoomActual, 0, 0)
			keys(m, "p", "p")
			if listed == "" {
				has(t, "none", m, "no preview in this message")
				continue
			}
			viewAnswer(t, m, bigSize)
			wantView(t, "another", m, "shown", "b.png")
			wantPlace(t, "another, whole", m, zoomWhole, 0, 0)
		}
	})
	t.Run("far off and back", func(t *testing.T) {
		m := shownWith(t, 40, 14, patterned{size: image.Pt(4000, 4000)})
		atSize(t, m, zoomActual)
		first := m.View().Images[0].Image
		held := func() bool {
			return slices.ContainsFunc(m.View().Images, func(im tea.Image) bool { return im.Image == first })
		}
		keys(m, "l", "l", "l", "h", "h", "h")
		if !held() {
			t.Error("let go within a screen")
		}
		for range 30 {
			keys(m, "space")
			m.View()
		}
		if held() {
			t.Error("kept past a screen")
		}
		keys(m, "g")
		if held() {
			t.Error("the same value again")
		}
	})
	t.Run("a terminal too small", func(t *testing.T) {
		for _, k := range []string{"p", "tab"} {
			m := sized(t, 100, 20, bigSize)
			atSize(t, m, zoomActual)
			keys(m, "j")
			resize(m, 29, 3)
			if m.View().MouseMode != tea.MouseModeNone || len(m.View().Images) != 0 {
				t.Errorf("%s: mouse or picture", k)
			}
			keys(m, k)
			resize(m, 100, 20)
			if k == "p" {
				keys(m, "p")
				viewAnswer(t, m, bigSize)
				wantPlace(t, "p", m, zoomActual, 0, 2)
				continue
			}
			viewAnswer(t, m, bigSize)
			wantPlace(t, "tab", m, zoomWhole, 0, 0)
		}
	})
	t.Run("a question over it", func(t *testing.T) {
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		m.confirm = &confirmState{question: "Quit? y/N"}
		m.push(modeConfirm)
		if !m.capturing() || len(m.View().Images) == 0 {
			t.Error("the picture went")
		}
		keys(m, "j")
		if m.viewer.pic.atY != 0 {
			t.Error("a key moved under the question")
		}
	})
	t.Run("the connection", func(t *testing.T) {
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		keys(m, "j")
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		wantPlace(t, "nothing changes", m, zoomActual, 0, 2)
	})
	t.Run("the connection is back", func(t *testing.T) {
		m, f := viewShell(t, Options{}, 100, 20, bigSize, "a.png", "b.png")
		keys(m, "v")
		viewAnswer(t, m, bigSize)
		atSize(t, m, zoomActual)
		keys(m, "j", "l")
		before, room, large := m.View().Images, len(f.asks), len(f.large)
		feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Live}})
		// Recovery sends the message again: a later snapshot, the same files.
		r := picRec(1, "x", pics("a.png", "b.png")...)
		r.log = r.id + 100
		feed(m, serverMsg{0, viewOf(r, picRec(2, "last"))})
		wantView(t, "still shown", m, "shown", "a.png")
		wantPlace(t, "back", m, zoomActual, 4, 2)
		if len(f.asks) != room || len(f.large) != large || m.viewer.pic.ask != nil {
			t.Errorf("asked again: %d and %d, were %d and %d", len(f.asks), len(f.large), room, large)
		}
		after := m.View().Images
		if !slices.EqualFunc(before, after, func(a, b tea.Image) bool { return a.Image == b.Image }) {
			t.Errorf("other pieces: %d, were %d", len(after), len(before))
		}
	})
	t.Run("larger, and it fits", func(t *testing.T) {
		wide := image.Pt(3500, 100)
		open := func(t *testing.T) *Shell {
			t.Helper()
			m := sized(t, 400, 30, wide)
			atSize(t, m, zoomActual)
			if geom(t, m).moves() {
				t.Fatal("it moves")
			}
			return m
		}
		m := open(t)
		keys(m, "enter")
		wantPlace(t, "Enter", m, zoomWhole, 0, 0)
		m = open(t)
		keys(m, "p", "p")
		viewAnswer(t, m, wide)
		wantPlace(t, "p", m, zoomActual, 0, 0)
		m = open(t)
		keys(m, "tab")
		viewAnswer(t, m, wide)
		wantView(t, "Tab", m, "shown", "b.png")
		wantPlace(t, "Tab", m, zoomWhole, 0, 0)
		m = open(t)
		resize(m, 380, 25)
		wantPlace(t, "a resize", m, zoomActual, 0, 0)
		if geom(t, m).moves() {
			t.Error("it moves at 380")
		}
	})
	// The size and place remembered while there is no picture to draw.
	busy := func(m *Shell) { m.previewAsks[0] = &previewAsk{cancel: func() {}} }
	for _, state := range []string{"waits", "asked", "failed"} {
		t.Run(state+", with a size remembered", func(t *testing.T) {
			open := func(t *testing.T) *Shell {
				t.Helper()
				m := sized(t, 100, 20, bigSize)
				atSize(t, m, zoomActual)
				keys(m, "j", "l", "p")
				if state == "waits" {
					busy(m) // behind an ask of the room's
				}
				keys(m, "p")
				if state == "failed" {
					viewFail(t, m, errors.New("no answer"))
				}
				wantView(t, "open", m, state, "a.png")
				return m
			}
			answer := func(t *testing.T, m *Shell) {
				t.Helper()
				if m.viewer.pic.failed != "" {
					keys(m, "enter")
				}
				delete(m.previewAsks, 0)
				feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
				viewAnswer(t, m, bigSize)
			}
			m := open(t)
			keys(m, "p")
			wantView(t, "p", m, "text", "")
			keys(m, "p")
			answer(t, m)
			wantPlace(t, "p and back", m, zoomActual, 4, 2)
			m = open(t)
			keys(m, "tab")
			answer(t, m)
			wantView(t, "Tab", m, "shown", "b.png")
			wantPlace(t, "Tab", m, zoomWhole, 0, 0)
			m = open(t)
			resize(m, 90, 25)
			answer(t, m)
			wantPlace(t, "a resize", m, zoomActual, 4, 2)
			m = open(t)
			resize(m, 200, 60) // actual size is none of the sizes
			answer(t, m)
			wantPlace(t, "a resize to where it fits", m, zoomWhole, 0, 0)
			resize(m, 100, 20)
			wantPlace(t, "and back", m, zoomActual, 4, 2)
		})
	}
	t.Run("the window smaller, a key, larger again", func(t *testing.T) {
		// Full width at 100 columns: 75 rows, the last place row 57. At 44:
		// 33 rows, the last place row 15.
		tall := image.Pt(1600, 2400)
		m := sized(t, 100, 20, tall)
		atSize(t, m, zoomWidth)
		keys(m, "G")
		wantPlace(t, "the end", m, zoomWidth, 0, 57)
		resize(m, 44, 20)
		wantPlace(t, "smaller, at the edge", m, zoomWidth, 0, 15)
		keys(m, "j")
		wantPlace(t, "j at the edge", m, zoomWidth, 0, 15)
		resize(m, 100, 20)
		wantPlace(t, "the place from before", m, zoomWidth, 0, 57)
		// A place far from the end of the smaller window's: j makes a new one.
		keys(m, "g")
		for range 10 {
			keys(m, "j")
		}
		wantPlace(t, "row 20", m, zoomWidth, 0, 20)
		resize(m, 44, 20)
		wantPlace(t, "smaller", m, zoomWidth, 0, 9)
		keys(m, "j")
		resize(m, 100, 20)
		wantPlace(t, "the place j made", m, zoomWidth, 0, 25)
	})
	t.Run("resized in the text to where the size is no longer one", func(t *testing.T) {
		for _, tc := range []struct {
			from zoom
			w, h int
			want zoom
		}{{zoomWidth, 170, 20, zoomActual}, {zoomWidth, 100, 60, zoomWhole}, {zoomActual, 200, 60, zoomWhole}} {
			m := sized(t, 100, 20, bigSize)
			atSize(t, m, tc.from)
			keys(m, "j", "j", "p")
			resize(m, tc.w, tc.h)
			keys(m, "p")
			viewAnswer(t, m, bigSize)
			if g := geom(t, m); g.zoom != tc.want {
				t.Errorf("%v at %dx%d: %v, want %v", tc.from, tc.w, tc.h, g.zoom, tc.want)
			}
			resize(m, 100, 20)
			wantPlace(t, "as remembered", m, tc.from, 0, 4)
		}
	})
}

// patterned is a picture of size whose pixels differ, counting its reads.
type patterned struct {
	size  image.Point
	reads *int
}

func (p patterned) ColorModel() color.Model { return color.RGBA64Model }
func (p patterned) Bounds() image.Rectangle { return image.Rectangle{Max: p.size} }
func (p patterned) At(x, y int) color.Color { return p.RGBA64At(x, y) }
func (p patterned) RGBA64At(x, y int) color.RGBA64 {
	if p.reads != nil {
		*p.reads++
	}
	if x < 0 || y < 0 || x >= p.size.X || y >= p.size.Y {
		return color.RGBA64{}
	}
	return color.RGBA64{R: uint16(x*7+y) * 257 % 65535, G: uint16(x+y*13) * 131, B: uint16((x^y)%256) * 257, A: 0xffff} //nolint:gosec // any value
}

// shownWith is the view on img at w by h.
func shownWith(t *testing.T, w, h int, img image.Image) *Shell {
	t.Helper()
	size := img.Bounds().Size()
	m, _ := viewShell(t, Options{}, w, h, image.Pt(1600, 900), "a")
	keys(m, "v")
	feed(m, pictureMsg{n: m.viewer.pic.ask.n, p: client.Preview{Image: img, Size: size}})
	return m
}

// onScreen are the pixels of the picture rows, as the images of a frame
// cover them: of each cell, how many images show it.
func onScreen(t *testing.T, m *Shell) (*image.RGBA64, []int) {
	t.Helper()
	g := geom(t, m)
	cw, ch := g.cell.X, g.cell.Y
	out := image.NewRGBA64(image.Rect(0, 0, g.viewW*cw, g.viewH*ch))
	times := make([]int, g.viewW*g.viewH)
	for _, im := range m.View().Images {
		box := image.Rect(im.X, im.Y, im.X+im.Width, im.Y+im.Height)
		vis := box.Intersect(*im.Clip)
		for y := vis.Min.Y; y < vis.Max.Y; y++ {
			for x := vis.Min.X; x < vis.Max.X; x++ {
				times[(y-1)*g.viewW+x]++
				for j := range ch {
					for i := range cw {
						r := im.Image.(image.RGBA64Image)
						out.SetRGBA64(x*cw+i, (y-1)*ch+j, r.RGBA64At((x-im.X)*cw+i, (y-im.Y)*ch+j))
					}
				}
			}
		}
	}
	return out, times
}

// scaledPixel is pixel x, y of src drawn w by h, as Bubble Tea's fitImage
// smooths it: the mean of at most 3 by 3 samples.
func scaledPixel(src patterned, x, y int, w, h float64) color.RGBA64 {
	fx, fy := float64(src.size.X)/w, float64(src.size.Y)/h
	nx, ny := min(max(int(math.Ceil(fx)), 1), 3), min(max(int(math.Ceil(fy)), 1), 3)
	var r, g, b, a, n uint64
	for j := range ny {
		for i := range nx {
			sx, sy := (float64(x)+(float64(i)+0.5)/float64(nx))*fx, (float64(y)+(float64(j)+0.5)/float64(ny))*fy
			if sx >= float64(src.size.X) || sy >= float64(src.size.Y) {
				continue
			}
			c := src.RGBA64At(int(sx), int(sy))
			r, g, b, a, n = r+uint64(c.R), g+uint64(c.G), b+uint64(c.B), a+uint64(c.A), n+1
		}
	}
	if n == 0 {
		return color.RGBA64{}
	}
	return color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(b / n), A: uint16(a / n)} //nolint:gosec // means
}

// wantPixels checks that each cell of the picture on screen is shown once,
// with the pixels of src drawn w by h at the place it is at. A cell is 10 by
// 20 pixels.
func wantPixels(t *testing.T, m *Shell, src patterned, w, h float64) {
	t.Helper()
	g := geom(t, m)
	got, times := onScreen(t, m)
	for y := range got.Rect.Dy() {
		for x := range got.Rect.Dx() {
			px, py := g.x*10+x, g.y*20+y
			covered := px/10 < g.cols && py/20 < g.rows
			if n := times[y/20*g.viewW+x/10]; covered && n != 1 || !covered && n != 0 {
				t.Fatalf("%v %v: cell %d,%d shown %d times", src.size, g.zoom, x/10, y/20, n)
			}
			if want := scaledPixel(src, px, py, w, h); covered && got.RGBA64At(x, y) != want {
				t.Fatalf("%v %v at %d,%d: pixel %d,%d is %v, want %v", src.size, g.zoom, g.x, g.y, px, py, got.RGBA64At(x, y), want)
			}
		}
	}
}

// C16.
func TestViewPiecesMeet(t *testing.T) {
	// The second is more than twice as wide as the screen: at the full width
	// it takes 3 samples a side.
	for _, size := range []image.Point{{637, 489}, {1003, 1205}} {
		src := patterned{size: size}
		for _, z := range []zoom{zoomWidth, zoomActual} {
			m := shownWith(t, 41, 13, src)
			atSize(t, m, z) // fails where z is not one of the sizes
			w, h := float64(size.X), float64(size.Y)
			if z == zoomWidth {
				w, h = 410, h*410/w
			}
			for _, move := range [][]string{{}, {"l", "j"}, {"space"}, {"G", "l", "l", "l"}} {
				keys(m, move...)
				wantPixels(t, m, src, w, h)
			}
		}
	}
}

// C15: the work of a random walk on a picture of 25 million pixels.
func TestViewPiecesBound(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 4))
	names := []string{"j", "k", "h", "l", "space", "b", "g", "G", "l", "j", "l", "j"}
	for _, screen := range []image.Point{{100, 30}, {1300, 60}, {44, 5}, {31, 90}} {
		reads := 0
		m := shownWith(t, screen.X, screen.Y, patterned{image.Pt(20000, 1250), &reads})
		atSize(t, m, zoomActual)
		seen := map[image.Image]bool{}
		var before map[image.Point]image.Image
		for step := range 1500 {
			keys(m, names[rng.IntN(len(names))])
			g := geom(t, m)
			ims := m.View().Images
			times := make([]int, g.viewW*g.viewH)
			out, listed := 0, map[image.Point]image.Image{}
			for _, im := range ims {
				if im.Width > 297 || im.Height > 297 || im.Width > (g.viewW+3)/4 || im.Height > (g.viewH+3)/4 {
					t.Fatalf("%v %d: a piece of %dx%d cells", screen, step, im.Width, im.Height)
				}
				at := image.Pt(im.X+g.x, im.Y-1+g.y) // in the picture
				if _, twice := listed[at]; twice {
					t.Fatalf("%v %d: %v listed twice", screen, step, at)
				}
				listed[at] = im.Image
				if im.Clip.Empty() {
					out += im.Width * im.Height
					if !seen[im.Image] {
						t.Fatalf("%v %d: listed before it was on screen", screen, step)
					}
					continue
				}
				seen[im.Image] = true
				vis := image.Rect(im.X, im.Y, im.X+im.Width, im.Y+im.Height).Intersect(*im.Clip)
				for y := vis.Min.Y; y < vis.Max.Y; y++ {
					for x := vis.Min.X; x < vis.Max.X; x++ {
						times[(y-1)*g.viewW+x]++
					}
				}
			}
			for i, n := range times {
				if covered := i%g.viewW < g.cols-g.x && i/g.viewW < g.rows-g.y; covered && n != 1 || !covered && n != 0 {
					t.Fatalf("%v %d: cell %d shown %d times", screen, step, i, n)
				}
			}
			if out > g.viewW*g.viewH {
				t.Fatalf("%v %d: %d cells out of sight", screen, step, out)
			}
			for at, img := range listed {
				if was, ok := before[at]; ok && was != img {
					t.Fatalf("%v %d: %v listed anew while it was kept", screen, step, at)
				}
			}
			before = listed
		}
		if reads != 0 {
			t.Errorf("%v: %d pixels read", screen, reads)
		}
		keys(m, "p")
		if len(m.View().Images) != 0 || m.viewer.pic.parts.held != nil {
			t.Errorf("%v: listed after it was let go", screen)
		}
	}
}

// C17.
func TestViewPiecesSameValue(t *testing.T) {
	reads := 0
	m := shownWith(t, 100, 20, patterned{bigSize, &reads})
	atSize(t, m, zoomActual)
	first := m.View().Images
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	again := m.View().Images
	if len(first) != len(again) {
		t.Fatalf("%d, then %d", len(first), len(again))
	}
	for i := range first {
		if first[i].Image != again[i].Image {
			t.Errorf("piece %d is another value", i)
		}
	}
	if reads != 0 {
		t.Errorf("%d reads", reads)
	}
}

// C18.
func TestViewCutOut(t *testing.T) {
	for _, p := range []tea.ImageProtocol{tea.ImageProtocolSixel, tea.ImageProtocolITerm2} {
		m := sized(t, 100, 20, bigSize)
		feed(m, tea.ImageSupportMsg{Protocol: p, CellWidth: 10, CellHeight: 20})
		atSize(t, m, zoomActual)
		one := func() tea.Image {
			t.Helper()
			ims := m.View().Images
			if len(ims) != 1 || ims[0].Width != 100 || ims[0].Height != 18 || ims[0].X != 0 || ims[0].Y != 1 {
				t.Fatalf("%v: %+v", p, ims)
			}
			return ims[0]
		}
		a := one()
		if one().Image != a.Image {
			t.Errorf("%v: another value over frames", p)
		}
		keys(m, "j")
		b := one()
		if b.Image == a.Image || one().Image != b.Image {
			t.Errorf("%v: after a move", p)
		}
		if got := b.Image.Bounds().Size(); got != image.Pt(1000, 360) {
			t.Errorf("%v: %v pixels", p, got)
		}
		// Its pixels are the picture's at the place it was moved to.
		src := patterned{size: image.Pt(637, 1289)}
		m = shownWith(t, 41, 13, src)
		feed(m, tea.ImageSupportMsg{Protocol: p, CellWidth: 10, CellHeight: 20})
		for _, z := range []zoom{zoomWidth, zoomActual} {
			atSize(t, m, z)
			w, h := float64(src.size.X), float64(src.size.Y)
			if z == zoomWidth {
				w, h = 410, h*410/w
			}
			for _, move := range [][]string{{"g"}, {"j", "l"}, {"space"}, {"G", "l", "l", "l", "l", "l", "l"}} {
				keys(m, move...)
				if n := len(m.View().Images); n != 1 {
					t.Fatalf("%v: %d images", p, n)
				}
				wantPixels(t, m, src, w, h)
			}
		}
	}
	// The terminal's late answer, another way to draw: the place stays. At
	// 0,0 too, where only the way to draw tells the pieces from the cut-out.
	for _, at := range []struct {
		keys []string
		y    int
	}{{nil, 0}, {[]string{"j"}, 2}} {
		m := sized(t, 100, 20, bigSize)
		atSize(t, m, zoomActual)
		keys(m, at.keys...)
		drawn := func(step string, p tea.ImageProtocol, cutOut bool) {
			t.Helper()
			feed(m, tea.ImageSupportMsg{Protocol: p, CellWidth: 10, CellHeight: 20})
			wantPlace(t, step, m, zoomActual, 0, at.y)
			ims := m.View().Images
			if cutOut != (len(ims) == 1) {
				t.Errorf("%s at %d: %d images", step, at.y, len(ims))
			}
			for _, im := range ims {
				if got, want := im.Image.Bounds().Size(), image.Pt(im.Width*10, im.Height*20); got != want {
					t.Errorf("%s at %d: %v pixels, want %v", step, at.y, got, want)
				}
			}
		}
		drawn("in pieces at first", tea.ImageProtocolKitty, false)
		drawn("drawn anew", tea.ImageProtocolSixel, true)
		drawn("in pieces again", tea.ImageProtocolKitty, false)
	}
}
