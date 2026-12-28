package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The tap on the preview hint (slice M3.12c3, docs/briefs/M3.12c3.md). The
// cells are read from the screen, as a person sees it.

// cellOf is the cell where the nth (from 0) occurrence of s on screen
// starts, failing t when there is none.
func cellOf(t *testing.T, m *Shell, s string, nth int) (x, y int) {
	t.Helper()
	for y, l := range screenRows(m)[:m.bodyHeight()] {
		for at := 0; ; {
			i := strings.Index(l[at:], s)
			if i < 0 {
				break
			}
			if nth == 0 {
				return ansi.StringWidth(l[:at+i]), y
			}
			nth--
			at += i + len(s)
		}
	}
	t.Fatalf("no %q:\n%s", s, plainScreen(m))
	return 0, 0
}

// tapWords taps the first cell of the first s on screen.
func tapWords(t *testing.T, m *Shell, s string) tea.Cmd {
	t.Helper()
	x, y := cellOf(t, m, s, 0)
	return feed(m, tapAt(x, y)...)
}

func pressAt(m *Shell, x, y int) {
	feed(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func releaseAt(m *Shell, x, y int) tea.Cmd {
	return feed(m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// tapRecs is a message with two pictures and later ones after it.
func tapRecs(later int) []rec {
	out := []rec{picRec(1, "pictures", pics("a", "b")...)}
	for i := range later {
		out = append(out, picRec(2+i, fmt.Sprintf("later %d", i)))
	}
	return out
}

// previewsNow says what each preview is, for comparing before and after.
func previewsNow(m *Shell) string {
	var out []string
	for k, o := range m.previews {
		out = append(out, fmt.Sprintf("%v %s %v %q", k, o.url, o.got, o.failed))
	}
	slices.Sort(out)
	return strings.Join(out, ";")
}

// C1, C2 (B1): one tap on the hint of a message that is not selected
// selects it and opens all its counted previews, from each mode; the first
// asks the terminal how it draws images.
func TestPreviewTapOpens(t *testing.T) {
	for _, w := range []int{100, 44} {
		for from, ks := range tapFrom {
			if w == 44 && from == "ROOMS" {
				continue // narrow, the switcher covers the pane
			}
			t.Run(fmt.Sprint(w, " ", from), func(t *testing.T) {
				m, f := picShell(Options{}, w, 40, tapRecs(2)...)
				keys(m, typed("draft")...)
				keys(m, ks...)
				if from != "INSERT" && selText(m) == "pictures" {
					t.Fatal("already selected")
				}
				cmd := tapWords(t, m, "p: preview")
				if selText(m) != "pictures" || m.top() != modeSelection || string(m.draft) != "draft" {
					t.Errorf("selected %q, mode %v, draft %q", selText(m), m.top(), string(m.draft))
				}
				wantStates(t, "tap", m, map[string]string{"a": "asked", "b": "waits"})
				if !asksTerminal(cmd) {
					t.Error("the terminal is not asked")
				}
				if len(f.asks) != 1 {
					t.Errorf("asked %v", f.urls())
				}
				if asksTerminal(tapWords(t, m, "p: close")) {
					t.Error("closing asks the terminal")
				}
				if asksTerminal(tapWords(t, m, "p: preview")) {
					t.Error("asked twice")
				}
			})
		}
	}
}

// C3 (B1): a tap on `p: close` closes, a fetch under way cancelled; on
// `p: try again` it asks again for the failed ones.
func TestPreviewTapCloseAndRetry(t *testing.T) {
	m, f := picShell(Options{}, 100, 40, tapRecs(2)...)
	tapWords(t, m, "p: preview")
	ctx := f.asks[0].ctx
	tapWords(t, m, "p: close")
	if len(m.previews) != 0 || ctx.Err() == nil {
		t.Errorf("%d open, ask %v", len(m.previews), ctx.Err())
	}
	tapWords(t, m, "p: preview")
	picFail(t, m, "no answer")
	picFail(t, m, "no answer")
	asks := len(f.asks)
	tapWords(t, m, "p: try again")
	wantStates(t, "again", m, map[string]string{"a": "asked", "b": "waits"})
	if len(f.asks) != asks+1 {
		t.Errorf("asked %v", f.urls())
	}
}

// C4, C6 (B1, B2): a tap on the hint of a folded message unfolds it and
// opens; on the selected message it is p and never Enter, so two taps in a
// cell open and close and the message stays unfolded.
func TestPreviewTapFolded(t *testing.T) {
	names := []string{"a"}
	for i := range 30 {
		names = append(names, fmt.Sprintf("x%d", i))
	}
	m, _ := picShell(Options{}, 100, 100, picRec(1, "", pics(names...)...))
	has(t, "folded", m, "more lines", "▤ a  p: preview")
	tapWords(t, m, "p: preview")
	hasNot(t, "unfolded", m, "more lines")
	wantStates(t, "open", m, map[string]string{"a": "asked"})
	tapWords(t, m, "p: close")
	hasNot(t, "closed", m, "more lines")
	if len(m.previews) != 0 {
		t.Error("still open")
	}

	m, _ = picShell(Options{}, 100, 40, tapRecs(0)...)
	keys(m, "up")
	x, y := cellOf(t, m, "p: preview", 0)
	feed(m, tapAt(x, y)...)
	wantStates(t, "first", m, map[string]string{"a": "asked", "b": "waits"})
	feed(m, tapAt(x, y)...)
	if len(m.previews) != 0 {
		t.Errorf("the second tap did not close:\n%s", plainScreen(m))
	}
}

// C5 (B1): a server notice's card acts the same.
func TestPreviewTapNotice(t *testing.T) {
	m, _ := picShell(Options{}, 100, 30)
	feed(m, picNotice("a"))
	tapWords(t, m, "p: preview")
	wantStates(t, "open", m, map[string]string{"a": "asked"})
	tapWords(t, m, "p: close")
	wantStates(t, "closed", m, map[string]string{"a": "closed"})
}

// C7 (B3): of all the screen's cells only the hint's own hold it, and its
// first and last act; a tap on each other part of the card selects alone:
// with a sidebar and without, also behind a title of wide characters.
func TestPreviewTapCells(t *testing.T) {
	recs := func(title string) []rec {
		e := pics("a")[0]
		e["title"] = title
		e["og"].(map[string]any)["description"] = "a description"
		e["og"].(map[string]any)["video"] = map[string]any{"type": "video/mp4"}
		return []rec{picRec(1, "", e), picRec(2, "later")}
	}
	const hint = "p: preview"
	for _, w := range []int{100, 44} {
		for _, title := range []string{"zz", "写真の名前"} {
			open := func(t *testing.T, find string, dx, dy int) *Shell {
				t.Helper()
				m, _ := picShell(Options{}, w, 30, recs(title)...)
				keys(m, "up")
				x, y := cellOf(t, m, find, 0)
				feed(m, tapAt(x+dx, y+dy)...)
				return m
			}
			t.Run(fmt.Sprint(w, " ", title), func(t *testing.T) {
				ref, _ := picShell(Options{}, w, 30, recs(title)...)
				hx, hy := cellOf(t, ref, hint, 0)
				for y := range ref.height {
					for x := range ref.width {
						in := y == hy && x >= hx && x < hx+len(hint)
						if got := ref.tapTarget(x, y).hint; (got == hint) != in || !in && got != "" {
							t.Errorf("cell %d, %d holds %q, the hint is at %d, %d", x, y, got, hx, hy)
						}
					}
				}
				for name, dx := range map[string]int{"first": 0, "last": len(hint) - 1} {
					if m := open(t, hint, dx, 0); len(m.previews) != 1 {
						t.Errorf("%s cell did not act", name)
					}
				}
				for name, c := range map[string]struct {
					find string
					dx   int
				}{
					"before": {hint, -1}, "after": {hint, len(hint)}, "o: link": {"o: link", 0},
					"title": {title, 0}, "type": {"video/mp4", 0}, "description": {"a description", 0},
				} {
					if name == "type" && w == 44 {
						continue // no room for it there
					}
					m := open(t, c.find, c.dx, 0)
					if len(m.previews) != 0 || selText(m) != "" || m.selItem() == nil {
						t.Errorf("%s: %d open, selected %q", name, len(m.previews), selText(m))
					}
				}
				// The picture's rows: the card's, with the preview open.
				m := open(t, hint, 0, 0)
				picAnswer(t, m, pictureSize)
				x, y := cellOf(t, m, "p: close", 0)
				before := previewsNow(m)
				keys(m, "j")
				if selText(m) != "later" {
					t.Fatalf("selected %q", selText(m))
				}
				feed(m, tapAt(x, y+2)...)
				if previewsNow(m) != before || m.selItem() == nil || selText(m) != "" {
					t.Errorf("a tap on the picture acted, or did not select:\n%s", plainScreen(m))
				}
			})
		}
	}
}

// C8 (B3): the cells come from where the hint was drawn, not from a search
// of the row's text.
func TestPreviewTapFileNamedAsTheHint(t *testing.T) {
	named := func(e map[string]any) rec { e["title"] = "p: preview"; return picRec(1, "", e) }
	m, _ := picShell(Options{}, 100, 30, named(pics("a")[0]), picRec(2, "later"))
	keys(m, "up")
	tapWords(t, m, "p: preview") // the name, the first on the row
	if len(m.previews) != 0 {
		t.Error("the name acted")
	}
	x, y := cellOf(t, m, "p: preview", 1)
	feed(m, tapAt(x, y)...)
	if len(m.previews) != 1 {
		t.Errorf("the hint did not act:\n%s", plainScreen(m))
	}

	m, _ = picShell(Options{}, 100, 30, named(upl("a", picOrigin+"a", nil)), picRec(2, "later"))
	_, y = cellOf(t, m, "p: preview", 0)
	for x := range m.width {
		if h := m.tapTarget(x, y).hint; h != "" {
			t.Fatalf("cell %d acts: %q", x, h)
		}
	}
}

// C9 (B3, S-M11): with a hostile file name the screen holds no terminal
// bytes of its own, and the cells that act are those where the hint is.
func TestPreviewTapHostileName(t *testing.T) {
	const hint = "p: preview"
	for _, w := range []int{160, 100, 72, 44, 30} {
		shell := func(title string) *Shell {
			e := pics("a")[0]
			e["title"] = title
			m, _ := picShell(Options{}, w, 40, picRec(1, "", e), picRec(2, "after the card"))
			return m
		}
		plain := shell("name").View().Content
		m := shell(hostile.All)
		hostile.Check(t, fmt.Sprint(w), m.View().Content, hostile.Styles(plain))
		var acts []string
		for y := range m.bodyHeight() {
			for x := range m.width {
				if m.tapTarget(x, y).hint != "" {
					acts = append(acts, fmt.Sprint(x, ",", y))
				}
			}
		}
		var want []string
		if strings.Contains(plainScreen(m), hint) {
			x, y := cellOf(t, m, hint, 0)
			for i := range len(hint) {
				want = append(want, fmt.Sprint(x+i, ",", y))
			}
		}
		if !slices.Equal(acts, want) {
			t.Errorf("%d columns: cells %v, the hint at %v\n%s", w, acts, want, plainScreen(m))
		}
		if w >= 100 && want == nil {
			t.Errorf("%d columns: no hint:\n%s", w, plainScreen(m))
		}
	}
}

// C10 (B4): the release does nothing when the cell's hint changed since
// the press.
func TestPreviewTapChangedCell(t *testing.T) {
	changed := func(m *Shell, recs []rec, mod func(r *rec)) {
		mod(&recs[0])
		recs[0].log = recs[0].id + 100
		feed(m, serverMsg{0, viewOf(recs...)})
	}
	type setup func(t *testing.T, m *Shell, recs []rec)
	nothing := setup(func(*testing.T, *Shell, []rec) {})
	cases := map[string]struct {
		before setup
		find   string
		change setup
	}{
		"the only open one failed": {
			before: func(t *testing.T, m *Shell, _ []rec) { keys(m, "up", "g", "p") },
			find:   "p: close",
			change: func(t *testing.T, m *Shell, _ []rec) { picFail(t, m, "no answer") },
		},
		"p on the same message": {
			before: func(_ *testing.T, m *Shell, _ []rec) { keys(m, "up", "g") },
			find:   "p: preview",
			change: func(_ *testing.T, m *Shell, _ []rec) { keys(m, "p") },
		},
		"the card moved": {
			before: nothing, find: "p: preview",
			change: func(_ *testing.T, m *Shell, recs []rec) {
				feed(m, serverMsg{0, viewOf(append(recs, picRec(90, "new"))...)})
			},
		},
		"the message went": {
			before: nothing, find: "p: preview",
			change: func(_ *testing.T, m *Shell, recs []rec) {
				changed(m, recs, func(r *rec) { r.extra["deleted"] = true })
			},
		},
		"its file went": {
			before: nothing, find: "p: preview",
			change: func(_ *testing.T, m *Shell, recs []rec) {
				changed(m, recs, func(r *rec) { r.extra["body"].(map[string]any)["embeds"] = []any{} })
			},
		},
		"another room": {
			before: nothing, find: "p: preview",
			change: func(_ *testing.T, m *Shell, _ []rec) { m.goTo(roomRef{0, "o"}) },
		},
		"signed out": {
			before: nothing, find: "p: preview",
			change: func(_ *testing.T, m *Shell, _ []rec) {
				feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			},
		},
		"another account": {
			before: func(_ *testing.T, m *Shell, _ []rec) { keys(m, "up", "g", "p") },
			find:   "p: close",
			change: func(_ *testing.T, m *Shell, _ []rec) {
				feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "ada", NewIdentity: true}})
			},
		},
	}
	// One file, so that each case's words are its own.
	one := func() []rec {
		out := []rec{picRec(1, "pictures", pics("a")...)}
		for i := range 8 {
			out = append(out, picRec(2+i, fmt.Sprintf("later %d", i)))
		}
		return out
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recs := one()
			m, _ := picShell(Options{}, 100, 30, recs...)
			tc.before(t, m, recs)
			x, y := cellOf(t, m, tc.find, 0)
			pressAt(m, x, y)
			tc.change(t, m, recs)
			sel, top, open := m.pv.sel, m.top(), previewsNow(m)
			releaseAt(m, x, y)
			if m.pv.sel != sel || m.top() != top || previewsNow(m) != open {
				t.Errorf("acted: sel %v want %v, mode %v want %v, %s want %s\n%s",
					m.pv.sel, sel, m.top(), top, previewsNow(m), open, plainScreen(m))
			}
		})
	}
	// No hint at the press: the file finished between the two.
	t.Run("a hint at the release only", func(t *testing.T) {
		pending := upl("a", "", og(map[string]any{"image": map[string]any{"url": picOrigin + "a"}}))
		recs := []rec{picRec(1, "", pending), picRec(2, "later")}
		m, _ := picShell(Options{}, 100, 30, recs...)
		// Where the finished card has its hint.
		done, _ := picShell(Options{}, 100, 30, picRec(1, "", pics("a")...), picRec(2, "later"))
		x, y := cellOf(t, done, "p: preview", 0)
		pressAt(m, x, y)
		if m.tapTarget(x, y).region != "pane" {
			t.Fatalf("the press is on no card:\n%s", plainScreen(m))
		}
		recs = []rec{picRec(1, "", pics("a")...), picRec(2, "later")}
		recs[0].log = recs[0].id + 100
		feed(m, serverMsg{0, viewOf(recs...)})
		if m.tapTarget(x, y).hint == "" {
			t.Fatalf("no hint came:\n%s", plainScreen(m))
		}
		releaseAt(m, x, y)
		if len(m.previews) != 0 || m.selecting() {
			t.Errorf("acted: %d open", len(m.previews))
		}
	})
}

// C11 (B4): the release acts when the cell holds the same words of the same
// message.
func TestPreviewTapSameWords(t *testing.T) {
	// tapOver presses on find, applies change and releases, and returns
	// what the previews were before the release.
	tapOver := func(t *testing.T, m *Shell, find string, change func()) string {
		t.Helper()
		x, y := cellOf(t, m, find, 0)
		pressAt(m, x, y)
		change()
		if got := m.tapTarget(x, y).hint; got != find {
			t.Fatalf("the cell holds %q:\n%s", got, plainScreen(m))
		}
		before := previewsNow(m)
		releaseAt(m, x, y)
		return before
	}
	acted := func(t *testing.T, m *Shell, before string) {
		t.Helper()
		if previewsNow(m) == before {
			t.Errorf("did nothing:\n%s", plainScreen(m))
		}
	}
	t.Run("the picture arrived", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 30, tapRecs(40)...)
		keys(m, "up", "g", "p")
		before := tapOver(t, m, "p: close", func() { picAnswer(t, m, pictureSize) })
		acted(t, m, before)
		if len(m.previews) != 0 {
			t.Errorf("%d open", len(m.previews))
		}
	})
	t.Run("one of two failed", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, tapRecs(0)...)
		keys(m, "up", "g", "p")
		acted(t, m, tapOver(t, m, "p: close", func() { picFail(t, m, "no answer") }))
		if len(m.previews) != 0 {
			t.Errorf("%d open", len(m.previews))
		}
	})
	t.Run("another card moved in", func(t *testing.T) {
		recs := tapRecs(0)
		m, _ := picShell(Options{}, 100, 40, recs...)
		keys(m, "up")
		x, y := cellOf(t, m, "p: preview", 0)
		was := screenRows(m)[y]
		pressAt(m, x, y)
		// A new message below moves card b up into card a's row.
		feed(m, serverMsg{0, viewOf(append(recs, picRec(2, "new"))...)})
		if screenRows(m)[y] == was || m.tapTarget(x, y).hint != "p: preview" {
			t.Fatalf("no other card in the cell:\n%s", plainScreen(m))
		}
		releaseAt(m, x, y)
		wantStates(t, "release", m, map[string]string{"a": "asked", "b": "waits"})
	})
	t.Run("p on another message", func(t *testing.T) {
		recs := []rec{picRec(1, "older", pics("z")...), picRec(2, "pictures", pics("a")...)}
		m, _ := picShell(Options{}, 100, 40, recs...)
		keys(m, "up", "k")
		if selText(m) != "older" {
			t.Fatalf("selected %q", selText(m))
		}
		x, y := cellOf(t, m, "p: preview", 1)
		pressAt(m, x, y)
		keys(m, "p")
		x2, y2 := cellOf(t, m, "p: preview", 0)
		if x2 != x || y2 != y {
			t.Fatalf("the card moved:\n%s", plainScreen(m))
		}
		releaseAt(m, x, y)
		if selText(m) != "pictures" || stateOf(m, "a") == "closed" || stateOf(m, "z") == "closed" {
			t.Errorf("selected %q, a %s, z %s", selText(m), stateOf(m, "a"), stateOf(m, "z"))
		}
	})
	t.Run("an overlay came and went", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, tapRecs(0)...)
		keys(m, "up")
		acted(t, m, tapOver(t, m, "p: preview", func() { keys(m, "?", "esc") }))
	})
	t.Run("the connection dropped", func(t *testing.T) {
		m, _ := picShell(Options{}, 100, 40, tapRecs(0)...)
		acted(t, m, tapOver(t, m, "p: preview", func() {
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
		}))
	})
	t.Run("another account", func(t *testing.T) {
		// Scrolled back, so that the sign-in's notice moves no row.
		m, _ := picShell(Options{}, 100, 30, tapRecs(40)...)
		keys(m, "up", "g")
		acted(t, m, tapOver(t, m, "p: preview", func() {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "ada", NewIdentity: true}})
		}))
	})
}

// C12 (B5): where taps do nothing they do nothing on the hint, also when
// that began between the press and the release; without colors and in ASCII mode there is no hint and a tap there selects.
func TestPreviewTapWhereNothing(t *testing.T) {
	recs := tapRecs(8)
	ref, _ := picShell(Options{}, 100, 30, recs...)
	x, y := cellOf(t, ref, "p: preview", 0)
	for name, set := range map[string]func(t *testing.T, m *Shell){
		"mouse off": func(_ *testing.T, m *Shell) { keys(m, "ctrl+y") },
		"help":      func(_ *testing.T, m *Shell) { keys(m, "esc", "?") },
		"question": func(_ *testing.T, m *Shell) {
			feed(m, tea.PasteMsg{Content: strings.Repeat("line\n", 30)})
		},
		"completion": func(t *testing.T, m *Shell) {
			keys(m, "/")
			if !m.compShown() {
				t.Fatal("no popup")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := picShell(Options{}, 100, 30, recs...)
			set(t, m)
			top, sel := m.top(), m.pv.sel
			feed(m, tapAt(x, y)...)
			if len(m.previews) != 0 || m.top() != top || m.pv.sel != sel {
				t.Errorf("acted: %d open, mode %v", len(m.previews), m.top())
			}
		})
		t.Run(name+" after the press", func(t *testing.T) {
			// Enough cards that one is in the cell also when the rows move.
			m, _ := picShell(Options{}, 100, 30, picRec(1, "pictures", pics("a", "b", "c", "d", "e", "f", "g", "h", "i", "j")...))
			x, y := cellOf(t, m, "p: preview", 0)
			pressAt(m, x, y)
			set(t, m)
			// The pane's row holds the hint still: only the state stops
			// the tap.
			if got := m.paneTarget(x-sidebarWidth(m.width)-2, y).hint; got != "p: preview" {
				t.Fatalf("the cell holds %q:\n%s", got, plainScreen(m))
			}
			top, sel := m.top(), m.pv.sel
			releaseAt(m, x, y)
			if len(m.previews) != 0 || m.top() != top || m.pv.sel != sel {
				t.Errorf("acted: %d open, mode %v", len(m.previews), m.top())
			}
		})
	}
	for name, o := range map[string]Options{"ascii": {ASCII: true}, "NO_COLOR": {NoColor: true}} {
		t.Run(name, func(t *testing.T) {
			m, _ := picShell(o, 100, 30, recs...)
			feed(m, tapAt(x, y)...)
			if len(m.previews) != 0 || selText(m) != "pictures" {
				t.Errorf("%d open, selected %q:\n%s", len(m.previews), selText(m), plainScreen(m))
			}
		})
	}
}

// C13 (B7): a tap on `p: try again` also opens a file that finished after
// the first p, and a notice in the status bar stays.
func TestPreviewTapRetryOpensFinished(t *testing.T) {
	pending := upl("b", "", og(map[string]any{"image": map[string]any{"url": picOrigin + "b"}}))
	recs := []rec{picRec(1, "x", pics("a")[0], pending)}
	m, _ := picShell(Options{}, 100, 40, recs...)
	tapWords(t, m, "p: preview")
	picFail(t, m, "no answer")
	recs = []rec{picRec(1, "x", pics("a", "b")...)}
	recs[0].log = recs[0].id + 100
	feed(m, serverMsg{0, viewOf(recs...)})
	wantStates(t, "finished", m, map[string]string{"a": "failed", "b": "closed"})
	m.say("a notice", stPlain)
	tapWords(t, m, "p: try again")
	wantStates(t, "again", m, map[string]string{"a": "asked", "b": "waits"})
	if noteText(m) != "a notice" {
		t.Errorf("notice %q", noteText(m))
	}
}
