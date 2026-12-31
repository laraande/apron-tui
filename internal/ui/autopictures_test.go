package ui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Pictures downloaded by themselves (slice M4.3a, docs/briefs/M4.3a.md).
// The fetches are fakes, answered by hand, as in previews_test.go.

type autoFetch struct {
	*fetcher
	auto []picAsk
}

// autoURLs are the names asked for by themselves, in order.
func (f *autoFetch) autoURLs() []string {
	var out []string
	for _, a := range f.auto {
		out = append(out, strings.TrimPrefix(a.url, picOrigin))
	}
	return out
}

func (f *autoFetch) liveAuto(srv int) int {
	n := 0
	for _, a := range f.auto {
		if a.srv == srv && a.ctx.Err() == nil {
			n++
		}
	}
	return n
}

// autoHooks makes m's sessions fakes that also load by themselves.
func autoHooks(m *Shell, f *autoFetch) {
	m.fetchAuto = func(i int, ctx context.Context, url string) func() (client.Preview, int64, error) {
		f.auto = append(f.auto, picAsk{i, url, ctx})
		return func() (client.Preview, int64, error) { return client.Preview{}, 0, nil }
	}
}

// autoShell is picShell with auto_pictures = "download", before the first
// key: nothing has started.
func autoShell(o Options, w, h int, recs ...rec) (*Shell, *autoFetch) {
	o.AutoDownload = true
	m, pf := picShell(o, w, h, recs...)
	f := &autoFetch{fetcher: pf}
	autoHooks(m, f)
	return m, f
}

// chosenShell is autoShell after a key.
func chosenShell(o Options, w, h int, recs ...rec) (*Shell, *autoFetch) {
	m, f := autoShell(o, w, h, recs...)
	keys(m, "right")
	return m, f
}

// update is an update that changes nothing.
func update(m *Shell) { feed(m, noteTickMsg{}) }

// autoAnswer answers server 0's ask, of whichever kind, with bytes of a
// body and err, or with a picture of size.
func autoAnswer(t *testing.T, m *Shell, bytes int64, err error) {
	t.Helper()
	a := m.previewAsks[0]
	if a == nil {
		t.Fatalf("no ask to answer:\n%s", plainScreen(m))
	}
	msg := previewMsg{srv: 0, n: a.n, bytes: bytes, err: err}
	if err == nil {
		msg.p = client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 320, 180)), Size: pictureSize}
	}
	feed(m, msg)
}

func arrive(t *testing.T, m *Shell) { t.Helper(); autoAnswer(t, m, 100, nil) }

// known is what is known of the picture called name: the open preview's
// state, or none, loading, ready, dropped, held, failed or away.
func picKnown(m *Shell, name string) string {
	for _, o := range m.previews {
		if o.url == picOrigin+name {
			return stateOf(m, name)
		}
	}
	for k, e := range m.auto {
		if e.url != picOrigin+name {
			continue
		}
		switch {
		case e.state == autoLoading:
			return "loading"
		case m.held(k, e):
			return "held"
		case e.state == autoReady:
			if _, ok := m.pictures.Get(k); !ok {
				return "dropped"
			}
			return "ready"
		case e.state == autoFailed:
			return "failed"
		}
		return "away"
	}
	return "none"
}

func wantKnown(t *testing.T, step string, m *Shell, want map[string]string) {
	t.Helper()
	for name, w := range want {
		if got := picKnown(m, name); got != w {
			t.Errorf("%s: %s is %s, want %s\n%s", step, name, got, w, plainScreen(m))
		}
	}
}

func wantAsked(t *testing.T, step string, f *autoFetch, want ...string) {
	t.Helper()
	if got := f.autoURLs(); !slices.Equal(got, want) {
		t.Errorf("%s: asked by itself %v, want %v", step, got, want)
	}
}

// C5: the topmost first, one at a time, and only the first ten.
func TestAutoPicturesTopmostOneAtATime(t *testing.T) {
	m, f := autoShell(Options{}, 100, 60, picRec(1, "one", pics("a", "b")...), picRec(2, "two", pics("c")...))
	wantAsked(t, "before a key", f) // C6
	keys(m, "right")
	wantAsked(t, "a key", f, "a")
	if f.liveAuto(0) != 1 {
		t.Fatalf("%d live", f.liveAuto(0))
	}
	arrive(t, m)
	wantAsked(t, "a came", f, "a", "b")
	arrive(t, m)
	arrive(t, m)
	wantAsked(t, "all", f, "a", "b", "c")
	wantKnown(t, "all", m, map[string]string{"a": "ready", "b": "ready", "c": "ready"})

	names := []string{}
	for i := range 12 {
		names = append(names, fmt.Sprint("p", i))
	}
	m, f = chosenShell(Options{}, 100, 100, picRec(1, "many", pics(names...)...))
	for m.previewAsks[0] != nil {
		arrive(t, m)
	}
	wantAsked(t, "first ten", f, names[:10]...)
}

// C5: none out of view, under a fold or in a room open to read; a server
// notice's loads.
func TestAutoPicturesOnlyInView(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("far")...)}
	for i := range 40 {
		recs = append(recs, picRec(2+i, "later"))
	}
	m, f := chosenShell(Options{}, 100, 20, recs...)
	wantAsked(t, "out of view", f)
	feed(m, picNotice("n"))
	wantAsked(t, "a notice", f, "n")

	r := foldedPic(40, "under")
	_, f = chosenShell(Options{}, 100, 60, r)
	wantAsked(t, "under a fold", f)

	peekM, _, _ := readingShell(t, Options{AutoDownload: true}, 100, 30)
	pf := &autoFetch{fetcher: &fetcher{}}
	autoHooks(peekM, pf)
	peekM.hasPreview = func(int, string) bool { return true }
	rr := picRec(1, "x", pics("a")...)
	rr.room = peekM.cur.id
	feed(peekM, readingEv(peekM.cur.id, client.ReadUpToDate), serverMsg{peekM.cur.srv, peekView(rr, peekM.cur.id)})
	keys(peekM, "esc", "up")
	wantAsked(t, "open to read", pf)
}

// C4: with the setting off, nothing is asked for without a key.
func TestAutoPicturesOff(t *testing.T) {
	m, f := picShell(Options{}, 100, 30, picRec(1, "one", pics("a")...))
	af := &autoFetch{fetcher: f}
	autoHooks(m, af)
	for i, k := range []string{"right", "esc", "up", "g", "G", "ctrl+n", "ctrl+p", "j", "k", "i"} {
		keys(m, k)
		feed(m, serverMsg{0, viewOf(picRec(1, "one", pics("a")...), picRec(2+i, "more", pics("b")...))})
	}
	if len(f.asks)+len(af.auto)+len(f.large) != 0 || len(m.auto) != 0 || m.imageSupportAsked {
		t.Errorf("%d asks, %d by itself", len(f.asks), len(af.auto))
	}
}

// C6: none starts while the room does not count as being read; one that
// runs goes on.
func TestAutoPicturesWaitForReading(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b")...)}
	for name, block := range map[string]struct{ on, off func(m *Shell) }{
		"focus away": {func(m *Shell) { feed(m, tea.BlurMsg{}) }, func(m *Shell) { feed(m, tea.FocusMsg{}) }},
		"idle": {func(m *Shell) { m.now = func() time.Time { return paneNow.Add(time.Hour) }; update(m) },
			func(m *Shell) { m.now = func() time.Time { return paneNow }; keys(m, "right") }},
		"help":     overlay(modeHelp),
		"switcher": overlay(modeSwitch),
		"prefs":    overlay(modePrefs),
		"history":  overlay(modeHistory),
		"server":   overlay(modeServer),
		"view":     overlay(modeView),
	} {
		t.Run(name, func(t *testing.T) {
			m, f := autoShell(Options{}, 100, 30, recs...)
			m.chosen = true
			block.on(m)
			update(m)
			wantAsked(t, "blocked", f)
			block.off(m)
			update(m)
			wantAsked(t, "back", f, "a")
			block.on(m)
			update(m)
			if f.liveAuto(0) != 1 {
				t.Error("the running one was cancelled")
			}
			arrive(t, m)
			wantKnown(t, "came", m, map[string]string{"a": "ready", "b": "none"})
			wantAsked(t, "blocked again", f, "a")
		})
	}
	t.Run("scroll and room switch", func(t *testing.T) {
		for i := range 40 {
			recs = append(recs, picRec(2+i, "later"))
		}
		m, f := chosenShell(Options{}, 100, 20, recs...)
		keys(m, "up", "g")
		wantAsked(t, "at the top", f, "a")
		keys(m, "G", "ctrl+n")
		update(m)
		if f.liveAuto(0) != 1 {
			t.Errorf("cancelled: %v", f.autoURLs())
		}
		arrive(t, m)
		wantKnown(t, "came", m, map[string]string{"a": "ready"})
	})
}

func overlay(md mode) struct{ on, off func(m *Shell) } {
	return struct{ on, off func(m *Shell) }{
		func(m *Shell) {
			if m.top() != md {
				m.push(md)
			}
		},
		func(m *Shell) {
			if m.top() == md {
				m.pop()
			}
		},
	}
}

// C7: not while the connection is not live, from a ws:// server elsewhere,
// or where no picture can be shown.
func TestAutoPicturesCannotStart(t *testing.T) {
	r := picRec(1, "one", pics("a")...)
	for name, tc := range map[string]struct {
		o    Options
		make func(m *Shell)
	}{
		"backoff": {make: func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}) }},
		"ws":      {make: func(m *Shell) { m.servers[0].addr = "ws://chat.example/" }},
		"ascii":   {o: Options{ASCII: true}},
		"NoColor": {o: Options{NoColor: true}},
		"no colors": {make: func(m *Shell) {
			feed(m, tea.ColorProfileMsg{Profile: 2})
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m, f := autoShell(tc.o, 100, 30, r)
			if tc.make != nil {
				tc.make(m)
			}
			keys(m, "right")
			wantAsked(t, name, f)
			off, _ := picShell(tc.o, 100, 30, r)
			if tc.make != nil {
				tc.make(off)
			}
			keys(off, "right")
			if m.View().Content != off.View().Content {
				t.Errorf("the screen differs from off:\n%s\n%s", plainScreen(m), plainScreen(off))
			}
		})
	}
}

// C8: yours, by p or v, cancels the one that loads by itself; it loads again
// after. With yours ready it goes on.
func TestAutoPicturesYoursFirst(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...), picRec(2, "two", pics("b")...)}
	for _, key := range []string{"p", "v"} {
		t.Run(key, func(t *testing.T) {
			m, f := chosenShell(Options{}, 100, 40, recs...)
			wantAsked(t, "a", f, "a")
			keys(m, "up", key) // message 2
			if f.liveAuto(0) != 0 {
				t.Fatal("a was not cancelled")
			}
			if key == "p" && len(f.asks) != 1 || key == "v" && len(f.large) != 1 {
				t.Fatalf("yours not asked: %d, %d", len(f.asks), len(f.large))
			}
			wantKnown(t, "cancelled", m, map[string]string{"a": "none"})
			if key == "p" {
				picAnswer(t, m, pictureSize)
			} else {
				keys(m, "q")
			}
			wantAsked(t, "again", f, "a", "a")
		})
	}
	t.Run("yours ready", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		keys(m, "up", "p")
		picAnswer(t, m, pictureSize)
		wantAsked(t, "a after b", f, "a", "a")
		keys(m, "k", "j")
		if f.liveAuto(0) != 1 {
			t.Errorf("cancelled with nothing of yours to fetch")
		}
	})
}

// C9: p on the one that loads goes on; one too large for itself is asked
// again under your limits; v cancels it.
func TestAutoPicturesMadeYours(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	open := func() (*Shell, *autoFetch) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		keys(m, "up", "p")
		wantKnown(t, "yours", m, map[string]string{"a": "asked"})
		if len(f.asks) != 0 || f.liveAuto(0) != 1 {
			t.Fatalf("a second request: %d", len(f.asks))
		}
		return m, f
	}
	m, f := open()
	arrive(t, m)
	wantKnown(t, "came", m, map[string]string{"a": "drawn"})
	if len(f.asks) != 0 {
		t.Errorf("%d asks of yours", len(f.asks))
	}

	m, f = open()
	autoAnswer(t, m, 5<<20+1, client.ErrOverBytes)
	has(t, "second", m, "loading the preview")
	hasNot(t, "second", m, "no preview")
	if len(f.asks) != 1 {
		t.Fatalf("%d asks of yours", len(f.asks))
	}
	picAnswer(t, m, pictureSize)
	wantKnown(t, "came", m, map[string]string{"a": "drawn"})
	if m.autoBytes != 5<<20+1 {
		t.Errorf("counted %d", m.autoBytes)
	}

	m, _ = open()
	autoAnswer(t, m, 100, client.ErrTooLarge)
	has(t, "pixels, yours", m, "no preview: too large")

	m, f = open()
	autoAnswer(t, m, 100, errors.New("no answer"))
	has(t, "failed, yours", m, "no preview: no answer", "p: try again")
	if len(f.asks) != 0 {
		t.Errorf("failed, yours: asked again %d times", len(f.asks))
	}

	m, _ = chosenShell(Options{}, 100, 40, recs...)
	autoAnswer(t, m, 100, client.ErrTooLarge)
	wantKnown(t, "pixels", m, map[string]string{"a": "held"})
	has(t, "held", m, "▤ a  p: preview · large · o: link")
	keys(m, "up", "p")
	picFail(t, m, "too large")
	has(t, "p", m, "no preview: too large")

	// v on the view waits: the view's goes first, the second ask follows.
	m, f = open()
	keys(m, "v")
	autoAnswer(t, m, 5<<20+1, client.ErrOverBytes)
	if len(f.large) != 1 || len(f.asks) != 0 {
		t.Fatalf("the view's %d, yours %d", len(f.large), len(f.asks))
	}
	keys(m, "q")
	update(m)
	if len(f.asks) != 1 {
		t.Errorf("after the view: %d asks of yours", len(f.asks))
	}

	m, f = chosenShell(Options{}, 100, 40, recs...)
	keys(m, "up", "v")
	if f.liveAuto(0) != 0 || len(f.large) != 1 {
		t.Errorf("v: %d live, %d large", f.liveAuto(0), len(f.large))
	}
	wantKnown(t, "v", m, map[string]string{"a": "none"})
}

// C11, C12: the total counts every body, over two servers; past it none
// starts, and the words come once.
func TestAutoPicturesTotal(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b", "c", "d")...)}
	m, f := chosenShell(Options{}, 100, 60, recs...)
	arrive(t, m)                                  // 100
	autoAnswer(t, m, 10, errors.New("no answer")) // failed
	autoAnswer(t, m, 1000, client.ErrTooLarge)    // too large
	keys(m, "up", "p")                            // d, loading, made yours
	autoAnswer(t, m, 10000, client.ErrOverBytes)  // and asked again
	for m.previewAsks[0] != nil {
		picAnswer(t, m, pictureSize) // yours is not counted
	}
	feed(m, previewMsg{srv: 1, n: 99, bytes: 100000}) // another server's, its answer dropped
	if m.autoBytes != 111110 {
		t.Errorf("counted %d", m.autoBytes)
	}
	asked := len(f.auto)

	m.autoBytes = autoTotal
	two := []rec{recs[0], picRec(2, "two", pics("f")...)}
	feed(m, serverMsg{0, viewOf(two...)})
	if len(f.auto) != asked {
		t.Fatalf("asked after the total: %v", f.autoURLs())
	}
	if noteText(m) != "200 MiB of pictures loaded: p loads the next" {
		t.Errorf("note %q", noteText(m))
	}
	m.notice = nil
	update(m)
	if noteText(m) != "" {
		t.Errorf("said twice: %q", noteText(m))
	}
	has(t, "hint", m, "▤ f  p: preview · o: link")
	// A sign-out does not start the count again, nor does a reload.
	m.dropPanes(0)
	m.applyOptions(Options{})
	m.applyOptions(Options{AutoDownload: true})
	update(m)
	if len(f.auto) != asked || m.autoBytes != autoTotal {
		t.Errorf("%d asks, %d bytes", len(f.auto), m.autoBytes)
	}

	// Ready ones still draw with no request.
	m, _ = chosenShell(Options{}, 100, 60, recs...)
	arrive(t, m)
	m.autoBytes = autoTotal
	for m.previewAsks[0] != nil {
		arrive(t, m)
	}
	keys(m, "up", "p")
	wantKnown(t, "ready", m, map[string]string{"a": "drawn", "b": "drawn"})
}

// C3: r turns it on and off at once.
func TestAutoPicturesReload(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b", "c", "d")...)}
	m, f := chosenShell(Options{}, 100, 60, recs...)
	arrive(t, m)
	autoAnswer(t, m, 5, errors.New("no answer"))
	autoAnswer(t, m, 5, client.ErrTooLarge)
	has(t, "on", m, "p: try again")
	off, _ := picShell(Options{}, 100, 60, recs...)
	keys(off, "right")

	ready := picKey(m, "a")
	if _, kept := m.pictures.Get(ready); !kept {
		t.Fatal("a is not kept")
	}
	m.applyOptions(Options{})
	update(m)
	if _, kept := m.pictures.Get(ready); kept {
		t.Error("off: the ready picture is not freed")
	}
	if f.liveAuto(0) != 0 || len(m.auto) != 0 || len(m.previewAsks) != 0 {
		t.Errorf("off: %d live, %d known", f.liveAuto(0), len(m.auto))
	}
	if m.View().Content != off.View().Content {
		t.Errorf("the cards are not as with off:\n%s", plainScreen(m))
	}
	bytes := m.autoBytes
	n := len(f.auto)
	m.applyOptions(Options{AutoDownload: true})
	update(m)
	if len(f.auto) != n+1 || m.autoBytes != bytes {
		t.Errorf("on again: %v, %d bytes", f.autoURLs(), m.autoBytes)
	}

	// An open preview, also one made yours, stays.
	keys(m, "up", "p")
	m.applyOptions(Options{})
	update(m)
	if len(m.previews) != 4 || f.liveAuto(0) != 1 {
		t.Fatalf("%d open, %d live", len(m.previews), f.liveAuto(0))
	}
	arrive(t, m)
	keys(m, "p")
	if len(m.auto) != 0 || len(m.previews) != 0 {
		t.Errorf("closed with off: %d known", len(m.auto))
	}

	// Off forgets why one was held back, also one that is open since.
	m, _ = chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
	autoAnswer(t, m, 5, client.ErrTooLarge)
	keys(m, "up", "p")
	m.applyOptions(Options{})
	update(m)
	m.applyOptions(Options{AutoDownload: true})
	update(m)
	keys(m, "p")
	wantKnown(t, "held, opened, off and on, closed", m, map[string]string{"a": "away"})
	has(t, "no reason", m, "▤ a  p: preview · o: link")
}

// C16: while one loads and once it is ready, the screen is as with off.
func TestAutoPicturesChangeNothing(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...), picRec(2, "two")}
	for _, w := range []int{44, 100} {
		off, _ := picShell(Options{}, w, 20, recs...)
		keys(off, "right")
		m, _ := chosenShell(Options{}, w, 20, recs...)
		if m.View().Content != off.View().Content {
			t.Errorf("%d loading:\n%s", w, plainScreen(m))
		}
		arrive(t, m)
		if m.View().Content != off.View().Content || len(m.View().Images) != 0 {
			t.Errorf("%d ready:\n%s", w, plainScreen(m))
		}
	}
}

// C17: the reason on the held card alone, never after p: close, and as part
// of the hint for a tap.
func TestAutoPicturesReason(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b")...)}
	m, _ := chosenShell(Options{}, 100, 40, recs...)
	autoAnswer(t, m, 100, client.ErrTooLarge)
	arrive(t, m)
	has(t, "a held", m, "▤ a  p: preview · large · o: link", "▤ b  p: preview · o: link")
	keys(m, "up")
	if got := m.previewStatus(); got != "p preview" {
		t.Errorf("status %q", got)
	}
	keys(m, "enter")
	has(t, "the menu", m, "Show picture in the room")
	plain, _ := picShell(Options{}, 100, 40, recs...)
	keys(plain, "up", "enter")
	if got, want := menuWords(m), menuWords(plain); len(got) == 0 || !slices.Equal(got, want) {
		t.Errorf("the menu has %q, without a reason %q", got, want)
	}
	keys(m, "esc")
	y := rowWith(m, "▤ a")
	x := len([]rune(screenRows(m)[y][:strings.Index(screenRows(m)[y], "large")]))
	tap(t, m, x, y)
	wantKnown(t, "tapped the reason", m, map[string]string{"a": "asked"})
	hasNot(t, "open", m, "large")
	picFail(t, m, "no answer")
	keys(m, "p")
	has(t, "closed", m, "▤ a  p: preview · large · o: link")
}

// C17, C23: a session that ends puts a held picture's open preview away, and
// its card says the reason at once, also with the message's header out of
// view, where the rows are laid out while the preview closes.
func TestAutoPicturesReasonHeaderOutOfView(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("line\n", 29), "\n")
	m, _ := chosenShell(Options{}, 100, 20, picRec(1, long, pics("a")...), picRec(2, "two"))
	autoAnswer(t, m, 100, client.ErrTooLarge)
	keys(m, "up", "g", "p", "space")
	wantKnown(t, "opened", m, map[string]string{"a": "asked"})
	w, n := m.paneSize()
	if c, _, head := m.heldAt(w, n); c == nil || head >= 0 || m.pv.bottom {
		t.Fatalf("the header is in view, or the newest rows are:\n%s", plainScreen(m))
	}
	before := screenRows(m)
	y := rowWith(m, "▤ a")
	autoAnswer(t, m, 0, context.Canceled)
	wantKnown(t, "ended", m, map[string]string{"a": "held"})
	has(t, "ended", m, "▤ a  p: preview · large · o: link")
	after := screenRows(m)
	if !slices.Equal(after[:y], before[:y]) || rowWith(m, "▤ a") != y {
		t.Errorf("the pane moved:\n%s\n\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
	}
}

// C18: one that fails by itself has no line, and p: try again; nothing but p
// asks again.
func TestAutoPicturesFailed(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b")...)}
	m, f := chosenShell(Options{}, 100, 40, recs...)
	autoAnswer(t, m, 0, errors.New("no answer"))
	arrive(t, m)
	has(t, "failed", m, "▤ a  p: try again · o: link", "▤ b  p: try again · o: link")
	hasNot(t, "failed", m, "no preview")
	keys(m, "ctrl+n")
	update(m)
	keys(m, "ctrl+p")
	update(m)
	wantKnown(t, "back in the room", m, map[string]string{"a": "failed", "b": "ready"})
	wantAsked(t, "a room switch", f, "a", "b")
	keys(m, "esc", "up", "g", "G")
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}}, serverMsg{0, client.StateChanged{State: client.Live}}, serverMsg{0, viewOf(recs...)})
	update(m)
	wantAsked(t, "no retry", f, "a", "b")
	keys(m, "up", "p")
	if len(f.asks) != 1 {
		t.Fatalf("%d asks", len(f.asks))
	}
	picFail(t, m, "no answer")
	has(t, "again", m, "no preview: no answer")
}

// C19: the terminal is asked once, when the first loads by itself.
func TestAutoPicturesAsksTheTerminal(t *testing.T) {
	m, _ := autoShell(Options{}, 100, 30, picRec(1, "x"))
	m.imageSupportAsked = false
	keys(m, "right")
	if m.imageSupportAsked {
		t.Error("asked with nothing to load")
	}
	r := picRec(1, "x", pics("a")...)
	r.log = r.id + 1
	feed(m, serverMsg{0, viewOf(r)})
	if !m.imageSupportAsked {
		t.Error("not asked")
	}
}

// C20: closing.
func TestAutoPicturesClose(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a", "b")...)}
	m, f := chosenShell(Options{}, 100, 40, recs...)
	arrive(t, m)
	keys(m, "up", "p") // a drawn at once, b made yours
	arrive(t, m)
	keys(m, "p")
	wantKnown(t, "closed drawn", m, map[string]string{"a": "ready", "b": "ready"})
	n := len(f.asks) + len(f.auto)
	keys(m, "p")
	wantKnown(t, "again", m, map[string]string{"a": "drawn", "b": "drawn"})
	if len(f.asks)+len(f.auto) != n {
		t.Error("a request for a kept one")
	}

	// Closed while it loads or waits: put away until p.
	m, f = chosenShell(Options{}, 100, 40, recs...)
	keys(m, "up", "p")
	keys(m, "p")
	wantKnown(t, "closed loading", m, map[string]string{"a": "away", "b": "away"})
	update(m)
	wantAsked(t, "put away", f, "a")

	// Closed once failed: p: preview, not loaded again.
	m, _ = chosenShell(Options{}, 100, 40, recs...)
	autoAnswer(t, m, 0, errors.New("no answer"))
	arrive(t, m)
	keys(m, "up", "p")
	picFail(t, m, "no answer")
	keys(m, "p")
	wantKnown(t, "closed failed", m, map[string]string{"a": "away"})
	has(t, "hint", m, "▤ a  p: preview · o: link")

	// A dropped one closed: put away.
	m, _ = chosenShell(Options{}, 100, 40, recs...)
	keys(m, "up", "p")
	arrive(t, m)
	for k := range m.previews {
		m.pictures.Drop(k)
	}
	m.closeByKey(picKey(m, "a"))
	wantKnown(t, "closed dropped", m, map[string]string{"a": "away"})
	// In a room open to read, and with off, closing frees it.
	m, _ = picShell(Options{}, 100, 40, recs...)
	keys(m, "up", "p")
	picAnswer(t, m, pictureSize)
	keys(m, "p")
	if len(m.auto) != 0 {
		t.Errorf("%d known with off", len(m.auto))
	}
}

// C20: a p that closes leaves the message's others loading or ready.
func TestAutoPicturesCloseLeavesTheOthers(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	m, _ := chosenShell(Options{}, 100, 60, recs...)
	keys(m, "up", "p")
	arrive(t, m)
	// A second file finishes: it loads by itself.
	feed(m, serverMsg{0, viewOf(func() rec { r := picRec(1, "one", pics("a", "b")...); r.log = r.id + 1; return r }())})
	wantKnown(t, "b", m, map[string]string{"a": "drawn", "b": "loading"})
	m.closeByKey(picKey(m, "a"))
	wantKnown(t, "closed", m, map[string]string{"a": "ready", "b": "loading"})
}

func picKey(m *Shell, name string) previewKey {
	for k, o := range m.previews {
		if o.url == picOrigin+name {
			return k
		}
	}
	for k, e := range m.auto {
		if e.url == picOrigin+name {
			return k
		}
	}
	return previewKey{}
}

// C21: a ready one in view is never dropped; a dropped one loads again and
// counts again; an open one dropped comes back and does not count.
func TestAutoPicturesDropped(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	for i := range 40 {
		recs = append(recs, picRec(2+i, "later"))
	}
	m, f := chosenShell(Options{}, 100, 20, recs...)
	keys(m, "up", "g")
	arrive(t, m)
	big := client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 4096, 4096)), Size: image.Pt(4096, 4096)}
	m.pictures.Add(previewKey{id: "other"}, big)
	wantKnown(t, "in view", m, map[string]string{"a": "ready"})
	keys(m, "G")
	m.pictures.Add(previewKey{id: "another"}, big)
	wantKnown(t, "out of view", m, map[string]string{"a": "dropped"})
	wantAsked(t, "out of view", f, "a")
	keys(m, "g")
	wantAsked(t, "back", f, "a", "a")
	arrive(t, m)
	if m.autoBytes != 200 {
		t.Errorf("counted %d", m.autoBytes)
	}
	keys(m, "p")
	m.pictures.Drop(picKey(m, "a"))
	update(m)
	if len(f.asks) != 1 {
		t.Fatalf("the open one: %d asks", len(f.asks))
	}
	picAnswer(t, m, pictureSize)
	if m.autoBytes != 200 {
		t.Errorf("counted %d", m.autoBytes)
	}
}

// C22: p on a ready one draws it in the same update; v shows one kept at its
// own size with no request, and fetches a larger one.
func TestAutoPicturesDrawsAndViews(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	m, f := chosenShell(Options{}, 100, 40, recs...)
	arrive(t, m)
	keys(m, "up", "p")
	if len(m.View().Images) != 1 || len(f.asks) != 0 {
		t.Errorf("%d images, %d asks", len(m.View().Images), len(f.asks))
	}
	m, f = chosenShell(Options{}, 100, 40, recs...)
	arrive(t, m)
	keys(m, "up", "v")
	if len(f.large) != 0 || m.viewer.pic.img == nil {
		t.Errorf("%d large asks", len(f.large))
	}
	m, f = chosenShell(Options{}, 100, 40, recs...)
	a := m.previewAsks[0]
	feed(m, previewMsg{srv: 0, n: a.n, p: client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 800, 480)), Size: image.Pt(1600, 960)}})
	keys(m, "up", "v")
	if len(f.large) != 1 {
		t.Errorf("%d large asks", len(f.large))
	}
}

// C23: each state against each way it goes.
func TestAutoPicturesStates(t *testing.T) {
	recs := func() []rec { return []rec{picRec(1, "one", pics("a")...)} }
	states := map[string]func(t *testing.T, m *Shell){
		"not asked": func(_ *testing.T, m *Shell) {
			m.cancelByItself(0)
			m.chosen = false
		},
		"loading":    func(*testing.T, *Shell) {},
		"made yours": func(_ *testing.T, m *Shell) { keys(m, "up", "p") },
		"ready":      func(t *testing.T, m *Shell) { arrive(t, m) },
		"dropped": func(t *testing.T, m *Shell) {
			arrive(t, m)
			m.chosen = false
			m.pictures.Drop(picKey(m, "a"))
		},
		"held":               func(t *testing.T, m *Shell) { autoAnswer(t, m, 1, client.ErrTooLarge) },
		"held, your network": ownNet,
		"failed":             func(t *testing.T, m *Shell) { autoAnswer(t, m, 1, errors.New("no answer")) },
		"away": func(_ *testing.T, m *Shell) {
			keys(m, "up", "p")
			keys(m, "p")
		},
	}
	edit := func(m *Shell, mod func(r *rec)) {
		all := recs()
		mod(&all[0])
		all[0].log = all[0].id + 100
		feed(m, serverMsg{0, viewOf(all...)})
	}
	goes := map[string]func(m *Shell){
		"message deleted": func(m *Shell) { edit(m, func(r *rec) { r.extra["deleted"] = true }) },
		"message gone":    func(m *Shell) { feed(m, serverMsg{0, viewOf(picRec(9, "other"))}) },
		"file gone":       func(m *Shell) { edit(m, func(r *rec) { *r = picRec(1, "one") }) },
		"URL changes":     func(m *Shell) { edit(m, func(r *rec) { *r = picRec(1, "one", pics("a2")...) }) },
		"listing": func(m *Shell) {
			m.hasPreview = func(int, string) bool { return false }
			m.servers[0].listsMedia = true
			feed(m, serverMsg{0, client.ServerChanged{}})
		},
		"sign-out":        func(m *Shell) { m.dropPanes(0) },
		"another account": func(m *Shell) { feed(m, anotherAccount) },
		"room gone":       func(m *Shell) { feed(m, roomsLeft("o")) },
		"no pictures": func(m *Shell) {
			feed(m, tea.ColorProfileMsg{Profile: 2})
		},
		"setting off": func(m *Shell) { m.applyOptions(Options{}) },
	}
	for state, set := range states {
		for way, do := range goes {
			t.Run(state+"/"+way, func(t *testing.T) {
				m, f := chosenShell(Options{}, 100, 40, recs()...)
				set(t, m)
				do(m)
				update(m)
				// The setting off leaves an open one (B3); a URL that
				// changed lets the new one load.
				if state == "made yours" && way == "setting off" {
					wantKnown(t, way, m, map[string]string{"a": "asked"})
					return
				}
				// After a sign-out the room in view keeps its rows, and
				// the picture may load again (B23).
				account := way == "sign-out" || way == "another account"
				if got := picKnown(m, "a"); got != "none" && !(account && got == "loading") {
					t.Errorf("a is %s:\n%s", got, plainScreen(m))
				}
				// Whatever ran before is cancelled or answered.
				live := 0
				for i, a := range f.auto {
					// One of a new URL or after a sign-out is a new ask.
					fresh := (account || way == "URL changes") && i == len(f.auto)-1 && i > 0
					if a.ctx.Err() == nil && !fresh && !(way == "URL changes" && a.url == picOrigin+"a2") {
						live++
					}
				}
				if live != 0 {
					t.Errorf("%d still loading", live)
				}
			})
		}
	}
	// The session's end.
	for state, want := range map[string]string{"loading": "away", "made yours": "away", "ready": "ready", "held": "held", "held, your network": "held", "failed": "failed", "away": "away"} {
		t.Run(state+"/session ends", func(t *testing.T) {
			m, f := chosenShell(Options{}, 100, 40, recs()...)
			states[state](t, m)
			if m.previewAsks[0] != nil {
				autoAnswer(t, m, 1, context.Canceled)
			}
			n := len(f.auto)
			update(m)
			update(m)
			wantKnown(t, state, m, map[string]string{"a": want})
			if len(f.auto) != n {
				t.Errorf("asked again: %v", f.autoURLs())
			}
		})
	}
	// The same URL in a new snapshot keeps the state.
	for state, want := range map[string]string{"loading": "loading", "ready": "ready", "held": "held", "held, your network": "held", "failed": "failed", "away": "away"} {
		t.Run(state+"/new snapshot", func(t *testing.T) {
			m, _ := chosenShell(Options{}, 100, 40, recs()...)
			states[state](t, m)
			edit(m, func(*rec) {})
			wantKnown(t, state, m, map[string]string{"a": want})
		})
	}
}

// anotherAccount is server 0's sign-in as another one, as a guest without a
// token has at each reconnect.
var anotherAccount = serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "ada", NewIdentity: true}}

// roomsLeft is server 0's list of rooms with only the ids named.
func roomsLeft(ids ...string) serverMsg {
	var rows []client.RoomRow
	for _, id := range ids {
		rows = append(rows, client.RoomRow{Room: client.Room{ID: id, Title: id}})
	}
	return serverMsg{0, client.RoomList{Listed: true, Rooms: rows}}
}

// C23: the orders of events.
func TestAutoPicturesOrders(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...), picRec(2, "two", pics("b")...)}
	t.Run("p on another, then the old answer", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		old := m.previewAsks[0]
		keys(m, "up", "p")
		feed(m, previewMsg{srv: 0, n: old.n, bytes: 7, err: context.Canceled})
		wantKnown(t, "dropped", m, map[string]string{"a": "none", "b": "asked"})
		picAnswer(t, m, pictureSize)
		wantAsked(t, "after b", f, "a", "a")
		if m.autoBytes != 7 {
			t.Errorf("counted %d", m.autoBytes)
		}
	})
	t.Run("off then on, then the old answer", func(t *testing.T) {
		m, _ := chosenShell(Options{}, 100, 40, recs...)
		old := m.previewAsks[0]
		m.applyOptions(Options{})
		update(m)
		m.applyOptions(Options{AutoDownload: true})
		update(m)
		feed(m, previewMsg{srv: 0, n: old.n, bytes: 7, err: context.Canceled})
		wantKnown(t, "again", m, map[string]string{"a": "loading"})
		if m.autoBytes != 7 {
			t.Errorf("counted %d", m.autoBytes)
		}
	})
	t.Run("p closes before the second ask", func(t *testing.T) {
		// The first message's picture, asked for too, goes before a's
		// second ask, which so waits.
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("first")...), picRec(2, "two", pics("a")...))
		autoAnswer(t, m, 1, errors.New("no answer"))
		keys(m, "up", "p") // a, made yours
		keys(m, "up", "p") // the first, behind it
		autoAnswer(t, m, 9, client.ErrOverBytes)
		wantKnown(t, "waits", m, map[string]string{"first": "asked", "a": "waits"})
		if len(f.asks) != 1 || f.asks[0].url != picOrigin+"first" {
			t.Fatalf("asked %v", f.asks)
		}
		keys(m, "down", "p")
		picAnswer(t, m, pictureSize)
		update(m)
		wantKnown(t, "closed", m, map[string]string{"first": "drawn", "a": "away"})
		if len(f.asks) != 1 || len(f.auto) != 2 {
			t.Errorf("asked again: %d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
	t.Run("p on the message of the one that loads", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a", "b")...))
		keys(m, "up", "p")
		if len(f.asks) != 0 || f.liveAuto(0) != 1 {
			t.Fatalf("%d of yours, %d by itself", len(f.asks), f.liveAuto(0))
		}
		arrive(t, m)
		wantKnown(t, "a came", m, map[string]string{"a": "drawn", "b": "asked"})
		if len(f.asks) != 1 || f.asks[0].url != picOrigin+"b" {
			t.Fatalf("then %v", f.asks)
		}
		wantAsked(t, "a came", f, "a")
	})
	t.Run("a guest without a token reconnects", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("held", "failed")...), picRec(2, "two", pics("away")...))
		autoAnswer(t, m, 1, client.ErrTooLarge)
		autoAnswer(t, m, 1, errors.New("no answer"))
		keys(m, "up", "p", "p")
		wantKnown(t, "before", m, map[string]string{"held": "held", "failed": "failed", "away": "away"})
		feed(m, anotherAccount)
		update(m)
		wantAsked(t, "after", f, "held", "failed", "away", "held")
		arrive(t, m)
		arrive(t, m)
		arrive(t, m)
		wantAsked(t, "all again", f, "held", "failed", "away", "held", "failed", "away")
		wantKnown(t, "all again", m, map[string]string{"held": "ready", "failed": "ready", "away": "ready"})
	})
	t.Run("the session ends with one held back opened", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, picRec(1, "one", pics("a")...))
		autoAnswer(t, m, 1, client.ErrTooLarge)
		keys(m, "up", "p")
		autoAnswer(t, m, 0, context.Canceled)
		update(m)
		wantKnown(t, "closed", m, map[string]string{"a": "held"})
		has(t, "closed", m, "▤ a  p: preview · large · o: link")
		if len(f.asks) != 1 || len(f.auto) != 1 {
			t.Errorf("asked again: %d of yours, %v by itself", len(f.asks), f.autoURLs())
		}
	})
	t.Run("a room left, the message deleted", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		keys(m, "ctrl+n")
		feed(m, serverMsg{0, viewOf(picRec(2, "two", pics("b")...))})
		arrive(t, m)
		wantKnown(t, "kept", m, map[string]string{"a": "ready"})
		keys(m, "ctrl+p")
		feed(m, serverMsg{0, viewOf(picRec(2, "two", pics("b")...))})
		wantKnown(t, "freed", m, map[string]string{"a": "none"})
		_ = f
	})
	t.Run("the eleventh", func(t *testing.T) {
		names := []string{}
		for i := range 10 {
			names = append(names, fmt.Sprint("p", i))
		}
		// Each file has an id, which a new one before it does not change.
		many := func(names ...string) rec {
			r := picRec(1, "many", pics(names...)...)
			for i, e := range r.extra["body"].(map[string]any)["embeds"].([]any) {
				e.(map[string]any)["embed_id"] = names[i]
			}
			return r
		}
		for _, last := range []string{"loading", "ready"} {
			m, f := chosenShell(Options{}, 100, 100, many(names...))
			for range 9 {
				arrive(t, m)
			}
			if last == "ready" {
				arrive(t, m)
			}
			wantKnown(t, "before", m, map[string]string{"p9": last})
			k := picKey(m, "p9")
			r := many(append([]string{"new"}, names...)...)
			r.log = r.id + 1
			feed(m, serverMsg{0, viewOf(r)})
			wantKnown(t, last, m, map[string]string{"p9": "none", "p8": "ready", "new": "loading"})
			if f.auto[9].ctx.Err() == nil {
				t.Errorf("%s: p9's fetch goes on", last)
			}
			if _, kept := m.pictures.Get(k); kept {
				t.Errorf("%s: p9's picture is kept", last)
			}
		}
	})
}

// C24: a session that ended gets no more asks, and nothing is held after
// many pictures came and went.
func TestAutoPicturesNothingHeld(t *testing.T) {
	m, f := chosenShell(Options{}, 100, 30, picRec(1, "x", pics("a")...))
	autoAnswer(t, m, 0, context.Canceled)
	for range 50 {
		update(m)
	}
	wantAsked(t, "ended", f, "a")

	var came []previewKey
	for i := range 1000 {
		feed(m, serverMsg{0, viewOf(picRec(i+2, "x", pics(fmt.Sprint("p", i))...))})
		if m.previewAsks[0] != nil {
			came = append(came, picKey(m, fmt.Sprint("p", i)))
			arrive(t, m)
		}
		switch i % 100 {
		case 0:
			feed(m, anotherAccount)
		case 50: // the room goes, and you join it again
			feed(m, roomsLeft("o"))
			if len(m.auto) != 0 {
				t.Fatalf("%d known of a room that went", len(m.auto))
			}
			feed(m, roomsLeft("g", "o"))
			m.goTo(roomRef{0, "g"})
			keys(m, "right")
		}
	}
	if len(came) < 900 {
		t.Fatalf("only %d came", len(came))
	}
	feed(m, serverMsg{0, viewOf(picRec(5000, "end"))})
	if len(m.auto) != 0 || len(m.previewAsks) != 0 {
		t.Errorf("%d known, %d asks", len(m.auto), len(m.previewAsks))
	}
	for _, k := range came {
		if _, ok := m.pictures.Get(k); ok {
			t.Errorf("a picture held: %v", k)
		}
	}
}

// C25: an update that changes nothing looks at no more files than the pane
// shows.
func TestAutoPicturesWork(t *testing.T) {
	var recs []rec
	for i := range 5000 {
		recs = append(recs, picRec(i, "x", pics(fmt.Sprint("p", i))...))
	}
	m, _ := chosenShell(Options{}, 100, 30, recs...)
	for m.previewAsks[0] != nil {
		arrive(t, m)
	}
	for range 20 {
		keys(m, "up")
		for m.previewAsks[0] != nil {
			arrive(t, m)
		}
	}
	update(m)
	looked, walked := m.autoLooked, m.filesWalked
	update(m)
	if n := m.autoLooked - looked; n > 30 {
		t.Errorf("%d looked at, %d known", n, len(m.auto))
	}
	if m.filesWalked != walked {
		t.Errorf("walked %d", m.filesWalked-walked)
	}
}

// C26: over random runs, a server never has two asks that are not
// cancelled, none by itself runs while yours in view waits, and once all is
// answered each picture in view is known.
func TestAutoPicturesRandomRun(t *testing.T) {
	var recs []rec
	for i := range 30 {
		recs = append(recs, picRec(i, "x", pics(fmt.Sprint("a", i), fmt.Sprint("b", i))...))
	}
	for seed := range 30 {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		m, f := chosenShell(Options{}, 100, 20, recs...)
		check := func(step string) {
			if n := f.liveAuto(0) + f.live(0); n > 1 {
				t.Fatalf("seed %d %s: %d live", seed, step, n)
			}
			a := m.previewAsks[0]
			if a != nil && a.byItself && !m.viewer.pic.on {
				for _, k := range m.previewsInView {
					o := m.previews[k]
					if _, kept := m.pictures.Get(k); o != nil && o.failed == "" && !(o.got && kept) {
						t.Fatalf("seed %d %s: by itself while yours waits", seed, step)
					}
				}
			}
		}
		for step := range 120 {
			switch r.IntN(9) {
			case 0:
				keys(m, []string{"up", "down", "g", "G", "j", "k"}[r.IntN(6)])
			case 1:
				keys(m, "p")
			case 2:
				keys(m, "v")
				keys(m, "q")
			case 3, 4:
				if m.previewAsks[0] != nil {
					autoAnswer(t, m, 10, []error{nil, nil, errors.New("no"), client.ErrTooLarge, client.ErrOverBytes, client.ErrOwnNetwork}[r.IntN(6)])
				}
			case 5:
				feed(m, tea.BlurMsg{})
			case 6:
				feed(m, tea.FocusMsg{})
			case 7:
				m.applyOptions(Options{AutoDownload: r.IntN(3) > 0})
				update(m)
			case 8:
				if m.viewer.pic.on && len(f.large) > 0 && m.viewer.pic.ask != nil {
					feed(m, pictureMsg{n: m.viewer.pic.ask.n, err: errors.New("no")})
				}
			}
			check(fmt.Sprint("step ", step))
		}
		m.applyOptions(Options{AutoDownload: true})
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
			if _, kept := m.pictures.Get(k); o == nil && e == nil || o != nil && o.failed == "" && !(o.got && kept) {
				t.Fatalf("seed %d: in view and not known:\n%s", seed, plainScreen(m))
			}
		}
	}
}

// C27: hostile data in what the server names, all loaded by itself.
func TestAutoPicturesHostile(t *testing.T) {
	run := func(bad string) []string {
		e := upl(bad+"T", picOrigin+"a", og(map[string]any{"image": map[string]any{"url": picOrigin + bad}}))
		r := picRec(1, "x", e)
		r.extra["body"].(map[string]any)["embeds"].([]any)[0].(map[string]any)["embed_id"] = bad
		m, f := chosenShell(Options{}, 160, 40, r, picRec(2, "after the card"))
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

// peekView is the view of a room open to read that holds r.
func peekView(r rec, room string) client.RoomView {
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(r.json()))
	return roomViewOf(st, room, "ada")
}

// C23: p and v on a picture that was dropped, held back, failed or put away.
func TestAutoPicturesKeys(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	for state, set := range map[string]func(t *testing.T, m *Shell){
		"dropped": func(t *testing.T, m *Shell) {
			arrive(t, m)
			m.chosen = false
			m.pictures.Drop(picKey(m, "a"))
		},
		"held":               func(t *testing.T, m *Shell) { autoAnswer(t, m, 1, client.ErrTooLarge) },
		"held, your network": ownNet,
		"failed":             func(t *testing.T, m *Shell) { autoAnswer(t, m, 1, errors.New("no answer")) },
		"away": func(_ *testing.T, m *Shell) {
			keys(m, "up", "p")
			keys(m, "p")
		},
	} {
		t.Run(state+"/p", func(t *testing.T) {
			m, f := chosenShell(Options{}, 100, 40, recs...)
			set(t, m)
			keys(m, "up", "p")
			wantKnown(t, "opened", m, map[string]string{"a": "asked"})
			// A dropped one in view loads by itself again with the first
			// key, and p makes that fetch yours (B9, B21).
			if len(f.asks) == 0 && state != "dropped" {
				t.Error("not asked as yours")
			}
		})
		t.Run(state+"/v", func(t *testing.T) {
			m, f := chosenShell(Options{}, 100, 40, recs...)
			set(t, m)
			before := picKnown(m, "a")
			keys(m, "up", "v")
			if len(f.large) != 1 {
				t.Errorf("%d large asks", len(f.large))
			}
			if got := picKnown(m, "a"); state != "dropped" && got != before {
				t.Errorf("a was %s, is %s", before, got)
			}
		})
	}
}

// C2: the Preferences say the value in effect.
func TestAutoPicturesPrefs(t *testing.T) {
	for _, on := range []bool{false, true} {
		o := noFile(true, starter)
		o.AutoDownload = on
		want := "auto_pictures off default"
		if on {
			o.Prefs.AutoPictures, o.Prefs.Found = "download", true
			want = "auto_pictures download config.toml"
		}
		m := prefsShell(o, 100, 100)
		keys(m, "f2")
		if s := strings.Join(strings.Fields(plainScreen(m)), " "); !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, plainScreen(m))
		}
	}
}

// C17 (B16, B17): the cards of a held and of a failed picture; M4.3a2 C8:
// of one on your own network.
func TestAutoPicturesGolden(t *testing.T) {
	for name, w := range map[string]int{"wide": 72, "phone": 44} {
		t.Run(name, func(t *testing.T) {
			m, _ := chosenShell(Options{}, w, 20, picRec(1, "one", pics("large.png", "ok.png")...), picRec(2, "two", pics("broken.png")...), picRec(3, "three", pics("lan.png")...))
			autoAnswer(t, m, 1, client.ErrTooLarge)
			arrive(t, m)
			autoAnswer(t, m, 1, errors.New("no answer"))
			ownNet(t, m)
			golden.RequireEqual(t, []byte(plainScreen(m)))
		})
	}
}

// C23: the orders that need the terminal, the list or a second server.
func TestAutoPicturesMoreOrders(t *testing.T) {
	recs := []rec{picRec(1, "one", pics("a")...)}
	t.Run("ready, then the terminal's answer", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		m.cell = image.Point{}
		arrive(t, m)
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		if len(m.View().Images) != 0 {
			t.Error("shown without p")
		}
		keys(m, "up", "p")
		if len(m.View().Images) != 1 || len(f.asks) != 0 {
			t.Errorf("%d images, %d asks", len(m.View().Images), len(f.asks))
		}
	})
	t.Run("p before the terminal's answer", func(t *testing.T) {
		m, _ := chosenShell(Options{}, 100, 40, recs...)
		m.cell = image.Point{}
		arrive(t, m)
		keys(m, "up", "p")
		has(t, "waits", m, "loading the preview")
		feed(m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20})
		if len(m.View().Images) != 1 {
			t.Errorf("not drawn:\n%s", plainScreen(m))
		}
	})
	t.Run("the list drops the address before its turn", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		m.hasPreview = func(int, string) bool { return false }
		autoAnswer(t, m, 0, client.ErrNoPreview)
		wantKnown(t, "forgotten", m, map[string]string{"a": "none"})
		wantAsked(t, "no other", f, "a")
	})
	t.Run("two servers", func(t *testing.T) {
		m, f := chosenShell(Options{}, 100, 40, recs...)
		feed(m, serverMsg{1, client.StateChanged{State: client.Live}},
			serverMsg{1, client.ServerChanged{Server: proto.Server{Title: "Home"}}},
			serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}})
		m.servers[1].addr = "wss://home.example/ws"
		m.goTo(roomRef{1, "g"})
		m.chosen = true
		feed(m, serverMsg{1, viewOf(picRec(1, "x", pics("b")...))})
		if f.liveAuto(0) != 1 || f.liveAuto(1) != 1 {
			t.Errorf("live %d and %d: %v", f.liveAuto(0), f.liveAuto(1), f.autoURLs())
		}
	})
}

// C20: in a room open to read, closing frees the picture.
func TestAutoPicturesCloseOpenToRead(t *testing.T) {
	m, _, _ := readingShell(t, Options{AutoDownload: true}, 100, 30)
	pf := &fetcher{}
	autoHooks(m, &autoFetch{fetcher: pf})
	m.hasPreview = func(int, string) bool { return true }
	m.fetchPreview = func(i int, ctx context.Context, url string) func() (client.Preview, error) {
		pf.asks = append(pf.asks, picAsk{i, url, ctx})
		return func() (client.Preview, error) { return client.Preview{}, nil }
	}
	r := picRec(1, "x", pics("a")...)
	r.room = m.cur.id
	feed(m, readingEv(m.cur.id, client.ReadUpToDate), serverMsg{m.cur.srv, peekView(r, m.cur.id)})
	keys(m, "esc", "up", "p")
	a := m.previewAsks[m.cur.srv]
	if a == nil {
		t.Fatalf("not asked:\n%s", plainScreen(m))
	}
	feed(m, previewMsg{srv: m.cur.srv, n: a.n, p: client.Preview{Image: image.NewRGBA(image.Rect(0, 0, 8, 8)), Size: image.Pt(8, 8)}})
	var k previewKey
	for open := range m.previews {
		k = open
	}
	keys(m, "p")
	if _, kept := m.pictures.Get(k); kept || len(m.auto) != 0 || len(m.previews) != 0 {
		t.Errorf("kept %v, %d known, %d open", kept, len(m.auto), len(m.previews))
	}
}

// C27: hostile data as the picture's bytes, loaded by itself.
func TestAutoPicturesHostilePicture(t *testing.T) {
	run := func(body string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		defer s.Close()
		sess, err := client.New(client.Config{Address: "ws" + strings.TrimPrefix(s.URL, "http") + "/ws"})
		if err != nil {
			t.Fatal(err)
		}
		url := s.URL + "/pic.png"
		e := upl("pic.png", url, og(map[string]any{"image": map[string]any{"url": url}}))
		m, _ := chosenShell(Options{}, 100, 30)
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
	for name, body := range map[string]string{"alone": hostile.All, "after a PNG's first bytes": "\x89PNG\r\n\x1a\n" + hostile.All} {
		got := run(body)
		hostile.Check(t, name, got, hostile.Styles(plain))
		if got != plain {
			t.Errorf("%s: the screen shows more:\n%s", name, ansi.Strip(got))
		}
	}
}
