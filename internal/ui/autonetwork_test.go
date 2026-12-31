package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Pictures at listed addresses and your own network (slice M4.3a2,
// docs/briefs/M4.3a2.md). The session's answer for one on your own network
// is a fake's, as every answer in autopictures_test.go.

// elsewhere is the embed of a file whose picture is at a listed address.
func elsewhere(names ...string) []map[string]any {
	var out []map[string]any
	for _, n := range names {
		url := "https://media.example/" + n
		out = append(out, upl(n, url, og(map[string]any{"image": map[string]any{"url": url}})))
	}
	return out
}

func ownNet(t *testing.T, m *Shell) { t.Helper(); autoAnswer(t, m, 0, client.ErrOwnNetwork) }

// C1: a listed picture loads by itself, the topmost first, one at a time, and
// none with the setting off.
func TestAutoPicturesListed(t *testing.T) {
	recs := []rec{picRec(1, "one", elsewhere("a", "b")...)}
	for _, on := range []bool{false, true} {
		m, pf := picShell(Options{AutoDownload: on}, 100, 40)
		f := &autoFetch{fetcher: pf}
		autoHooks(m, f)
		m.hasPreview = func(int, string) bool { return true }
		feed(m, serverMsg{0, viewOf(recs...)})
		keys(m, "right")
		var want []string
		if on {
			want = []string{"https://media.example/a"}
		}
		wantAsked(t, fmt.Sprint("on ", on), f, want...)
		if on {
			arrive(t, m)
			wantAsked(t, "then", f, "https://media.example/a", "https://media.example/b")
		}
	}
}

// C8: the reason on that card alone, after `p: try again` too and never after
// `p: close`; a tap on it, the status bar and the menu.
func TestAutoPicturesYourNetworkHint(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b", "c")...)}
	m, _ := chosenShell(Options{}, 100, 40, recs...)
	ownNet(t, m)
	arrive(t, m)
	has(t, "held", m, "▤ a  p: preview · your network · o: link", "▤ b  p: preview · o: link")
	autoAnswer(t, m, 0, errors.New("no answer"))
	has(t, "another failed", m, "▤ a  p: try again · your network · o: link", "▤ b  p: try again · o: link")
	keys(m, "up")
	if got := m.previewStatus(); got != "p try again" {
		t.Errorf("status %q", got)
	}
	keys(m, "enter")
	// The same, but that a has no reason.
	plain, _ := chosenShell(Options{}, 100, 40, recs...)
	autoAnswer(t, plain, 0, errors.New("no answer"))
	arrive(t, plain)
	autoAnswer(t, plain, 0, errors.New("no answer"))
	keys(plain, "up", "enter")
	if got, want := menuWords(m), menuWords(plain); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("the menu has %q, want %q", got, want)
	}
	keys(m, "esc")
	y := rowWith(m, "▤ a")
	row := screenRows(m)[y]
	tap(t, m, len([]rune(row[:strings.Index(row, "your network")])), y)
	wantKnown(t, "tapped the reason", m, map[string]string{"a": "asked"})
	hasNot(t, "open", m, "your network")
}

// C9: p on the one that loads, which is on your own network.
func TestAutoPicturesMadeYoursOnYourNetwork(t *testing.T) {
	const loading = "loading the preview"
	t.Run("asked again", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
		keys(m, "up", "p")
		if len(f.asks) != 0 {
			t.Fatalf("%d of yours", len(f.asks))
		}
		ownNet(t, m)
		if len(f.asks) != 1 || len(f.auto) != 1 || f.asks[0].url != picOrigin+"a" {
			t.Fatalf("%d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
		has(t, "asked again", m, loading)
		hasNot(t, "asked again", m, "your network", "no preview")
		picAnswer(t, m, pictureSize)
		wantKnown(t, "came", m, map[string]string{"a": "drawn"})
		k := picKey(m, "a")
		keys(m, "p")
		m.chosen = false
		m.pictures.Drop(k)
		update(m)
		wantKnown(t, "dropped", m, map[string]string{"a": "held"})
		keys(m, "right")
		has(t, "dropped", m, "▤ a  p: preview · your network")
		if len(f.asks) != 1 || len(f.auto) != 1 {
			t.Errorf("asked again: %d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
	t.Run("the second ask fails", func(t *testing.T) {
		for name, err := range map[string]error{"no answer": errors.New("no answer"), "too large": errors.New("too large")} {
			m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
			keys(m, "up", "p")
			ownNet(t, m)
			picFail(t, m, err.Error())
			has(t, name, m, "no preview: "+err.Error())
			// p tries again, as yours, and closes while that loads.
			keys(m, "p")
			keys(m, "p")
			has(t, name+", then closed", m, "▤ a  p: preview · your network")
			if len(f.asks) != 2 || len(f.auto) != 1 {
				t.Errorf("%s: %d of yours", name, len(f.asks))
			}
		}
	})
	t.Run("p closes during the second ask", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
		keys(m, "up", "p")
		ownNet(t, m)
		keys(m, "p")
		update(m)
		has(t, "closed", m, "▤ a  p: preview · your network")
		if len(f.asks) != 1 || f.asks[0].ctx.Err() == nil || len(f.auto) != 1 {
			t.Errorf("%d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
	t.Run("p closes before the second ask", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("first")...), picRec(2, "two", pics("a")...))
		autoAnswer(t, m, 1, errors.New("no answer"))
		keys(m, "up", "p") // a, made yours
		keys(m, "up", "p") // the first, behind it
		ownNet(t, m)
		keys(m, "down", "p")
		picAnswer(t, m, pictureSize)
		update(m)
		has(t, "closed", m, "▤ a  p: preview · your network")
		if len(f.asks) != 1 || len(f.auto) != 2 {
			t.Errorf("asked again: %d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
	t.Run("v waits", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
		keys(m, "up", "p", "v")
		if len(f.large) != 0 {
			t.Fatal("v did not wait")
		}
		ownNet(t, m)
		if len(f.large) != 1 || len(f.asks) != 0 {
			t.Fatalf("%d large, %d of yours", len(f.large), len(f.asks))
		}
		feed(m, pictureMsg{n: m.viewer.pic.ask.n, err: errors.New("no")})
		keys(m, "q")
		if len(f.asks) != 1 || len(f.auto) != 1 {
			t.Errorf("%d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
}

// C10: the setting and what is held on your own network, and the orders of
// events that the states of autopictures_test.go don't hold.
func TestAutoPicturesYourNetworkOrders(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...), picRec(2, "two", pics("b")...)}
	t.Run("off while made yours, then on", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		keys(m, "up", "up", "p")
		m.applyOptions(Options{})
		update(m)
		ownNet(t, m)
		if len(f.asks) != 1 {
			t.Fatalf("%d of yours", len(f.asks))
		}
		m.applyOptions(Options{AutoDownload: true})
		keys(m, "p")
		hasNot(t, "forgotten", m, "your network")
	})
	t.Run("off then on, then the old answer", func(t *testing.T) {
		m, _ := chosenShell(Options{}, 100, 40, recs...)
		old := m.previewAsks[0]
		m.applyOptions(Options{})
		update(m)
		m.applyOptions(Options{AutoDownload: true})
		update(m)
		feed(m, previewMsg{srv: 0, n: old.n, err: client.ErrOwnNetwork})
		wantKnown(t, "again", m, map[string]string{"a": "loading"})
	})
	t.Run("p on the message of a held one and another", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a", "b")...))
		ownNet(t, m)
		arrive(t, m)
		keys(m, "up", "p")
		wantKnown(t, "both open", m, map[string]string{"a": "asked", "b": "drawn"})
		if len(f.asks) != 1 || f.asks[0].url != picOrigin+"a" {
			t.Errorf("asked %v", f.asks)
		}
	})
	t.Run("held, drawn by p, dropped", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs[0])
		ownNet(t, m)
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		k := picKey(m, "a")
		keys(m, "p")
		m.chosen = false
		m.pictures.Drop(k)
		keys(m, "right")
		wantKnown(t, "held again", m, map[string]string{"a": "held"})
		has(t, "held again", m, "▤ a  p: preview · your network")
		if len(f.auto) != 1 {
			t.Errorf("looked up again: %v", f.autoURLs())
		}
	})
	t.Run("the session ends", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs[0])
		keys(m, "up", "p")
		ownNet(t, m)
		autoAnswer(t, m, 0, context.Canceled)
		update(m)
		has(t, "closed", m, "▤ a  p: preview · your network")
		if len(f.asks) != 1 || len(f.auto) != 1 {
			t.Errorf("asked again: %d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
}

// C11: at the total no listed picture is asked for, so none is looked up, and
// the words come once, also for one that would be on your own network.
func TestAutoPicturesTotalLooksUpNothing(t *testing.T) {
	m, f := autoShell(Options{}, 100, 40, picRec(1, "one", pics("a", "b")...))
	m.autoBytes = autoTotal
	keys(m, "right")
	if noteText(m) != autoTotalWords {
		t.Errorf("note %q", noteText(m))
	}
	m.notice = nil
	update(m)
	wantAsked(t, "at the total", f)
	if noteText(m) != "" {
		t.Errorf("said twice: %q", noteText(m))
	}
}

// C12: an update that changes nothing asks no session about a URL, and an
// address that left the list is not asked for by itself again, before the
// server's frame.
func TestAutoPicturesUpdateParsesNoURL(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("ready", "held", "loading", "waiting")...)}
	counted := func(m *Shell) *int {
		n := new(int)
		was := m.hasPreview
		m.hasPreview = func(i int, url string) bool { *n++; return was(i, url) }
		return n
	}
	for _, total := range []bool{false, true} {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		arrive(t, m)
		ownNet(t, m)
		if total {
			m.autoBytes = autoTotal
			arrive(t, m)
		}
		// The last waits: for the ask of the one before, or at the total.
		known := map[string]string{"ready": "ready", "held": "held", "loading": "loading", "waiting": "none"}
		if total {
			known["loading"] = "ready"
		}
		wantKnown(t, "set up", m, known)
		update(m)
		n, asked := counted(m), len(f.auto)
		for range 20 {
			update(m)
		}
		if *n != 0 || len(f.auto) != asked {
			t.Errorf("total %v: asked about %d URLs, %v", total, *n, f.autoURLs())
		}
		wantKnown(t, "after the updates", m, known)
	}

	// Each leaves "a" with an ask, drops the address from the session's list
	// and then answers or closes.
	one := []rec{picRec(1, "one", pics("a")...)}
	for name, leave := range map[string]func(t *testing.T, m *Shell, drop func()){
		"its answer by itself": func(t *testing.T, m *Shell, drop func()) {
			drop()
			autoAnswer(t, m, 0, client.ErrNoPreview)
		},
		"its answer as yours": func(t *testing.T, m *Shell, drop func()) {
			keys(m, "up", "p")
			drop()
			autoAnswer(t, m, 0, client.ErrNoPreview)
		},
		"its answer as the second ask": func(t *testing.T, m *Shell, drop func()) {
			keys(m, "up", "p")
			ownNet(t, m)
			drop()
			autoAnswer(t, m, 0, client.ErrNoPreview)
		},
		"its answer as the view's": func(t *testing.T, m *Shell, drop func()) {
			keys(m, "up", "v")
			if m.viewer.pic.ask == nil {
				t.Fatal("v asked nothing")
			}
			n := m.viewer.pic.ask.n
			drop()
			feed(m, pictureMsg{n: n, err: client.ErrNoPreview})
			keys(m, "q")
		},
		"an update before its answer as the view's": func(t *testing.T, m *Shell, drop func()) {
			keys(m, "up", "v")
			n := m.viewer.pic.ask.n
			drop()
			update(m)
			feed(m, pictureMsg{n: n, err: client.ErrNoPreview})
			if m.viewer.pic.on {
				t.Error("the view still shows the picture")
			}
			keys(m, "q")
		},
		"q closes the view": func(_ *testing.T, m *Shell, drop func()) {
			keys(m, "up", "v")
			drop()
			keys(m, "q")
		},
		"p closes it": func(_ *testing.T, m *Shell, drop func()) {
			keys(m, "up", "p")
			drop()
			keys(m, "p")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := chosenShell(Options{}, 100, 40, one...)
			listed := true
			m.hasPreview = func(int, string) bool { return listed }
			var asked int
			asks := func() int { return len(f.auto) + len(f.asks) + len(f.large) }
			leave(t, m, func() { listed = false })
			asked = asks()
			for range 20 {
				update(m)
			}
			keys(m, "esc", "right")
			if asks() != asked || len(f.auto) != 1 || m.previewAsks[0] != nil {
				t.Errorf("asked again: %d, was %d; %v", asks(), asked, f.autoURLs())
			}
		})
	}
}

// B10: one that yours cancels after its address left the list is not asked
// for again by itself either; one still listed is.
func TestAutoPicturesUnlistedThenCancelled(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...), picRec(2, "two", pics("b")...)}
	for _, key := range []string{"p", "v"} {
		for _, gone := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, gone %v", key, gone), func(t *testing.T) {
				m, f := chosenShell(Options{}, 100, 40, recs...)
				m.hasPreview = func(_ int, url string) bool { return !gone || url != picOrigin+"a" }
				keys(m, "up", key) // on b
				if f.liveAuto(0) != 0 || len(f.asks)+len(f.large) != 1 {
					t.Fatalf("a was not cancelled for b: %d, %d", f.liveAuto(0), len(f.asks)+len(f.large))
				}
				if key == "p" {
					picAnswer(t, m, pictureSize)
				} else {
					feed(m, pictureMsg{n: m.viewer.pic.ask.n, err: errors.New("no answer")})
					keys(m, "q")
				}
				update(m)
				n := 0
				for _, name := range f.autoURLs() {
					if name == "a" {
						n++
					}
				}
				if want := map[bool]int{true: 1, false: 2}[gone]; n != want {
					t.Errorf("a asked for %d times, want %d: %v", n, want, f.autoURLs())
				}
			})
		}
	}
	// The open one that comes into view, and cancels a, is of a's message and
	// left the list too: it closes, and neither is asked for.
	t.Run("both of one message", func(t *testing.T) {
		view := func(files ...string) serverMsg {
			all := pics("x", "b")
			for i := range 30 {
				all = append(all, map[string]any{"kind": "x", "title": fmt.Sprint("label ", i)})
			}
			r := picRec(1, "one", append(all, pics(files...)...)...)
			r.log = r.id + int64(len(files))
			return serverMsg{0, viewOf(r)}
		}
		m, f := autoShell(Options{}, 100, 14)
		feed(m, view())
		keys(m, "up", "g", "p") // x is asked for, b waits
		keys(m, "space", "space", "space", "space")
		picFail(t, m, "no answer")
		feed(m, view("a"))
		keys(m, "space")
		wantAsked(t, "a in view", f, "x", "a")
		wantStates(t, "a in view", m, map[string]string{"x": "failed", "b": "waits"})
		m.hasPreview = func(int, string) bool { return false }
		n := len(f.asks)
		keys(m, "b", "b", "b", "b", "b")
		if len(m.previews) != 0 || len(f.asks) != n || m.previewAsks[0] != nil {
			t.Errorf("%d open, %d asks, were %d", len(m.previews), len(f.asks), n)
		}
		wantAsked(t, "back at b", f, "x", "a")
		update(m)
		wantAsked(t, "then", f, "x", "a")
	})
}

// The message's other open preview stays when the files are read again: a
// drawn one whose address left the list too (docs/briefs/M3.12d.md, B7), and
// a failed one still listed.
func TestAutoPicturesUnlistedKeepsOthers(t *testing.T) {
	noPreview := func(t *testing.T, m *Shell) { t.Helper(); autoAnswer(t, m, 0, client.ErrNoPreview) }
	for name, leave := range map[string]func(t *testing.T, m *Shell, drop func()){
		"by itself": func(t *testing.T, m *Shell, drop func()) { drop(); noPreview(t, m) },
		"yours": func(t *testing.T, m *Shell, drop func()) {
			p := m.panes[m.cur]
			m.openCard(m.countedFiles(p, m.selItem())[1])
			drop()
			noPreview(t, m)
		},
		"the view's": func(t *testing.T, m *Shell, drop func()) {
			keys(m, "v", "tab")
			if v := m.viewer.pic; v.url != picOrigin+"c" || v.ask == nil {
				t.Fatalf("the view is at %q", v.url)
			}
			drop()
			feed(m, pictureMsg{n: m.viewer.pic.ask.n, err: client.ErrNoPreview})
			keys(m, "q")
		},
		"cancelled by the view": func(t *testing.T, m *Shell, drop func()) {
			drop()
			keys(m, "v", "q")
			if m.previewAsks[0] != nil { // b is drawn: v fetches nothing, and c goes on
				noPreview(t, m)
			}
		},
	} {
		for _, state := range []string{"drawn", "failed"} {
			t.Run(name+", "+state, func(t *testing.T) {
				m, _ := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("b")...), picRec(2, "two"))
				keys(m, "up", "k", "p")
				if state == "drawn" {
					picAnswer(t, m, pictureSize)
				} else {
					picFail(t, m, "no answer")
				}
				one := picRec(1, "one", pics("b", "c")...)
				one.log = one.id + 100
				feed(m, serverMsg{0, viewOf(one, picRec(2, "two"))})
				wantKnown(t, "c", m, map[string]string{"b": state, "c": "loading"})
				row := rowWith(m, "▶ one")
				leave(t, m, func() {
					m.hasPreview = func(_ int, url string) bool { return state == "failed" && url == picOrigin+"b" }
				})
				update(m)
				wantKnown(t, "after", m, map[string]string{"b": state, "c": "none"})
				if got := rowWith(m, "▶ one"); got != row || m.previewAsks[0] != nil {
					t.Errorf("header %d to %d, an ask %v:\n%s", row, got, m.previewAsks[0] != nil, plainScreen(m))
				}
			})
		}
	}
}

// C14: hostile data in a listed picture that is held back.
func TestAutoPicturesHostileHeld(t *testing.T) {
	run := func(bad string) string {
		e := upl(bad+"T", picOrigin+"a", og(map[string]any{"image": map[string]any{"url": picOrigin + bad}}))
		r := picRec(1, "x", e)
		r.extra["body"].(map[string]any)["embeds"].([]any)[0].(map[string]any)["embed_id"] = bad
		m, f := chosenShell(Options{}, 160, 40, r, picRec(2, "after the card"))
		if len(f.auto) != 1 {
			t.Fatalf("%d asked", len(f.auto))
		}
		ownNet(t, m)
		has(t, "held", m, "p: preview · your network", "after the card")
		return m.View().Content
	}
	plain := run("name")
	got := run(hostile.All)
	hostile.Check(t, "held", got, hostile.Styles(plain))
}

// The list drops the address of all of a message's pictures. Whichever comes
// first, the answer that says so or the server's frame, the pane holds its
// place when the lines of the message's other open preview go: the selected
// message's header keeps its row, and where it is out of view the top row
// stays (M4.3a2, B10; docs/briefs/M3.12c2.md, B16; found by the second code
// review).
func TestAutoPicturesUnlistedHoldsThePane(t *testing.T) {
	frame := func(m *Shell) {
		m.servers[0].listsMedia = true
		feed(m, mediaFrameEvent())
	}
	answer := func(err error) func(*testing.T, *Shell) {
		return func(t *testing.T, m *Shell) { t.Helper(); autoAnswer(t, m, 0, err) }
	}
	view := func(do func(m *Shell, n uint64)) func(*testing.T, *Shell) {
		return func(t *testing.T, m *Shell) {
			t.Helper()
			if m.viewer.pic.ask == nil {
				t.Fatal("v asked nothing")
			}
			do(m, m.viewer.pic.ask.n)
			if m.viewer.pic.on {
				t.Error("the view still shows the picture")
			}
			keys(m, "q")
		}
	}
	// b is open and failed; c loads by itself, or is yours with b waiting
	// behind it, or the view is open on b and c was cancelled.
	const byItself, yours, viewed = 0, 1, 2
	ways := map[string]struct {
		c  int
		do func(t *testing.T, m *Shell)
	}{
		"the frame first":         {byItself, func(_ *testing.T, m *Shell) { frame(m) }},
		"by itself":               {byItself, answer(client.ErrNoPreview)},
		"yours, the frame first":  {yours, func(_ *testing.T, m *Shell) { frame(m) }},
		"yours":                   {yours, answer(client.ErrNoPreview)},
		"yours, the session ends": {yours, answer(context.Canceled)},
		"the view's":              {viewed, view(func(m *Shell, n uint64) { feed(m, pictureMsg{n: n, err: client.ErrNoPreview}) })},
		"the view's, an update first": {viewed, view(func(m *Shell, n uint64) {
			update(m)
			feed(m, pictureMsg{n: n, err: client.ErrNoPreview})
		})},
	}
	const later = 12 // labels after b's card
	for name, way := range ways {
		for _, tall := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, tall %v", name, tall), func(t *testing.T) {
				one := func(files ...string) rec {
					all := pics(files...)
					if tall {
						// Labels follow each card, so that b's line is above
						// the top row and rows stand below c's card.
						var spread []map[string]any
						for _, e := range all {
							spread = append(spread, e)
							for i := range later {
								spread = append(spread, map[string]any{"kind": "x", "title": fmt.Sprint("label ", i, " of ", e["title"])})
							}
						}
						all = spread
					}
					return picRec(25, "message 25", all...)
				}
				recs := []rec{}
				for i := range 40 {
					recs = append(recs, picRec(i, fmt.Sprint("message ", i)))
				}
				recs[25] = one("b")
				h := 30
				if tall {
					h = 14
				}
				m, f := autoShell(Options{}, 100, h, recs...)
				keys(m, "up", "g")
				for range 25 {
					keys(m, "j")
				}
				if !tall {
					keys(m, "j", "j", "j", "k", "k", "k") // room for c below
				}
				keys(m, "p")
				picFail(t, m, "no answer")
				wantStates(t, "b", m, map[string]string{"b": "failed"})
				has(t, "b", m, "no preview: no answer")
				recs[25] = one("b", "c")
				recs[25].log = recs[25].id + 100
				feed(m, serverMsg{0, viewOf(recs...)})
				if tall {
					keys(m, "space")
				}
				wantAsked(t, "c", f, "b", "c")
				if way.c == yours {
					// Said by hand: p shows the whole message again.
					p := m.panes[m.cur]
					it := &m.items()[index(m.items(), m.pv.sel)]
					for _, file := range m.countedFiles(p, it) {
						m.openCard(file)
					}
					m.lay, m.quotesFrom = nil, nil
					update(m)
					wantStates(t, "yours", m, map[string]string{"b": "waits", "c": "asked"})
				}
				if !tall && way.c != viewed {
					keys(m, "j") // a message below
				}
				header, top := rowWith(m, "▶ message"), screenRows(m)[0]
				if m.pv.bottom || tall != (header < 0) || tall && !strings.Contains(top, "label") {
					t.Fatalf("header on row %d, bottom %v:\n%s", header, m.pv.bottom, plainScreen(m))
				}
				if way.c == viewed {
					keys(m, "v")
				}
				m.hasPreview = func(int, string) bool { return false }
				way.do(t, m)
				for _, step := range []string{"at once", "after the frame"} {
					if step != "at once" {
						frame(m)
					}
					if len(m.previews) != 0 {
						t.Errorf("%s: %d still open", step, len(m.previews))
					}
					hasNot(t, step, m, "no preview", "loading")
					if got := rowWith(m, "▶ message"); got != header {
						t.Errorf("%s: header %d to %d:\n%s", step, header, got, plainScreen(m))
					}
					if got := screenRows(m)[0]; tall && got != top {
						t.Errorf("%s: top row %q to %q:\n%s", step, top, got, plainScreen(m))
					}
				}
			})
		}
	}
}
