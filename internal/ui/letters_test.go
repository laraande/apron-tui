package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The letters that went (slice M4.1e3, docs/briefs/M4.1e3.md), and `v`
// showing a picture at once.

var goneLetters = []string{"L", "M", "R", "x", "S", "m"}

// B8: on a message, L, M, R, x, S and m change nothing, say nothing and ask
// nothing, joined or open to read; so do they with no row, and L and S in
// the room list.
func TestLettersThatWent(t *testing.T) {
	still := func(t *testing.T, name string, m *Shell, f *skFx, k string) {
		t.Helper()
		before, screen := skSnap(m, f), plainScreen(m)
		cmd := keys(m, k)
		if got := skSnap(m, f); cmd != nil || !slices.Equal(got, before) || plainScreen(m) != screen {
			t.Errorf("%s, %s: command %v, %v", name, k, cmd != nil, got)
		}
	}
	for _, k := range goneLetters {
		for _, reading := range []bool{false, true} {
			for _, row := range []string{"your message", "their message", "with a file", "deleted", "server notice"} {
				m, f := skShell(t, reading, skNamed(t, row), nil)
				still(t, row, m, f, k)
			}
		}
		// A room open to read with no row.
		m, _, rec := readingShell(t, Options{}, 100, 30)
		keys(m, "esc")
		rec.reads = nil
		screen := plainScreen(m)
		if cmd := keys(m, k); cmd != nil || plainScreen(m) != screen || noteText(m) != "" || len(rec.reads) != 0 {
			t.Errorf("no row, %s: %q, reads %v:\n%s", k, noteText(m), rec.reads, plainScreen(m))
		}
	}
	for _, k := range []string{"L", "S"} {
		m, f := skShell(t, false, skNamed(t, "their message"), nil)
		keys(m, "left")
		if m.top() != modeRooms {
			t.Fatalf("not in the room list: %s", badges(m))
		}
		still(t, "room list", m, f, k)
	}
}

// B8: Alt with a letter is Esc and then the letter, so from the empty input
// it does nothing on the message, and with a reply open it drops the reply
// and types the letter.
func TestAltWithALetterThatWent(t *testing.T) {
	for _, k := range goneLetters {
		m, f := skShell(t, false, skNamed(t, "their message"), nil)
		keys(m, "i")
		cmd := keys(m, "alt+"+k)
		if m.top() != modeSelection || cmd != nil || noteText(m) != "" || len(f.calls)+len(f.outbox.discards) != 0 ||
			m.move != nil || m.confirm != nil || len(m.draft) != 0 {
			t.Errorf("alt+%s: %s, bar %q, calls %v", k, badges(m), noteText(m), f.calls)
		}

		m, _ = menuOn(t, false, "their message", nil)
		keys(m, "r")
		if m.reply == nil {
			t.Fatal("no reply")
		}
		keys(m, "alt+"+k)
		if m.reply != nil || string(m.draft) != k || m.top() != modeInput {
			t.Errorf("alt+%s with a reply: reply %v, draft %q, %s", k, m.reply != nil, string(m.draft), badges(m))
		}
	}
}

// B9: in the message menu the letters act as before: a capital as the small
// letter, so R is Reply, and one without a row does nothing.
func TestMessageMenuLettersThatWent(t *testing.T) {
	m, _ := menuOn(t, false, "their message", nil)
	keys(m, "R")
	if m.msgMenu != nil || m.reply == nil {
		t.Errorf("R: menu %v, reply %v", m.msgMenu != nil, m.reply != nil)
	}
	for _, k := range []string{"L", "M", "x", "S", "m"} {
		m, f := menuOn(t, false, "their message", nil)
		before := skSnap(m, f)
		keys(m, k)
		if got := skSnap(m, f); m.msgMenu == nil || !slices.Equal(got, before) {
			t.Errorf("%s: %v", k, got)
		}
	}
}

// B1, B6: `v` with nothing open in the room, then whatever happens while the
// view loads.
func TestViewFromNothingOpen(t *testing.T) {
	open := func(t *testing.T) (*Shell, *fetcher) {
		t.Helper()
		m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...), picRec(2, "y", pics("b")...))
		keys(m, "up", "k", "v")
		wantView(t, "v", m, "asked", "a")
		if len(f.large) != 1 || len(f.asks) != 0 || len(m.previews) != 0 {
			t.Fatalf("%d view asks, %d room asks, %d previews", len(f.large), len(f.asks), len(m.previews))
		}
		return m, f
	}
	late := func(m *Shell, n uint64) { feed(m, pictureMsg{n: n, err: errors.New("late")}) }

	m, _ := open(t)
	viewAnswer(t, m, largeSize)
	wantView(t, "the picture", m, "shown", "a")

	m, f := open(t)
	viewFail(t, m, errors.New("no answer"))
	wantView(t, "failed", m, "failed", "a")
	keys(m, "enter")
	wantView(t, "Enter", m, "asked", "a")
	if len(f.large) != 2 {
		t.Errorf("%d asks", len(f.large))
	}

	for _, k := range []string{"v", "q", "esc"} {
		m, f := open(t)
		n := m.viewer.pic.ask.n
		keys(m, k)
		if m.top() != modeSelection || f.large[0].ctx.Err() == nil {
			t.Errorf("%s: %s, cancelled %v", k, badges(m), f.large[0].ctx.Err() != nil)
		}
		late(m, n)
		if m.top() != modeSelection || noteText(m) != "" || len(m.previews) != 0 {
			t.Errorf("%s, then the answer: %s %q", k, badges(m), noteText(m))
		}
	}

	m, f = open(t)
	keys(m, "p")
	wantView(t, "p while loading", m, "text", "")
	if f.large[0].ctx.Err() == nil {
		t.Error("p: not cancelled")
	}

	m, _ = open(t)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	wantView(t, "a dropped connection", m, "asked", "a")

	m, f = open(t)
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	wantView(t, "signed out", m, "text", "")
	if f.large[0].ctx.Err() == nil {
		t.Error("signed out: not cancelled")
	}

	// Another preview of the server is being fetched: the view waits, then
	// fetches.
	m, f = picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...), picRec(2, "y", pics("b")...))
	keys(m, "up", "p", "k", "v")
	wantView(t, "another fetching", m, "waits", "a")
	if len(f.large) != 0 {
		t.Errorf("asked while another runs: %d", len(f.large))
	}
	picAnswer(t, m, pictureSize)
	wantView(t, "its turn", m, "asked", "a")
}

// B6: `v` again fetches again, unless the room keeps the picture at its own
// size; Enter twice on a message with a picture opens it, also held down,
// and on one that folds unfolds it.
func TestViewAgainAndHeldEnter(t *testing.T) {
	m, f := picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
	keys(m, "up", "v")
	viewAnswer(t, m, largeSize)
	keys(m, "q", "v")
	wantView(t, "again", m, "asked", "a")
	if len(f.large) != 2 {
		t.Errorf("%d asks", len(f.large))
	}

	m, f = viewShell(t, Options{}, 100, 40, pictureSize, "a")
	asks := len(f.asks) + len(f.large)
	keys(m, "v", "q", "v")
	wantView(t, "kept", m, "shown", "a")
	if len(f.asks)+len(f.large) != asks {
		t.Errorf("fetched a kept picture")
	}

	m, f = picShell(Options{}, 100, 40, picRec(1, "x", pics("a")...))
	now := paneNow
	m.now = func() time.Time { return now }
	keys(m, "up", "enter", "enter")
	for range 5 {
		now = now.Add(100 * time.Millisecond)
		keys(m, "enter")
	}
	wantView(t, "Enter held", m, "asked", "a")
	if len(f.asks)+len(f.large) != 1 {
		t.Errorf("%d fetches", len(f.asks)+len(f.large))
	}

	m, f = picShell(Options{}, 100, 60, foldedPic(40, "a"))
	keys(m, "up", "enter", "enter")
	if len(m.unfolded) != 1 || m.top() != modeSelection || len(f.asks)+len(f.large) != 0 {
		t.Errorf("folded: unfolded %d, %s, %d fetches", len(m.unfolded), badges(m), len(f.asks)+len(f.large))
	}
}

// B12: after a failed read the bar says /refresh tries again, but not while
// an edit or a thread's title is open; typed after `/` on a message, with a
// draft that stays, it reads.
func TestRefreshAfterAFailedRead(t *testing.T) {
	failed := func(t *testing.T, more func(m *Shell)) (*Shell, *joinRec) {
		t.Helper()
		m, _, rec := readingShell(t, Options{}, 100, 30)
		feed(m, labView("hi"))
		if more != nil {
			more(m)
		}
		rec.reads = nil
		feed(m, readingEv("lab", client.ReadFailed, func(r *client.RoomReading) { r.Message = "nope" }))
		return m, rec
	}
	const said, plain = "can't read #Lab: nope · /refresh tries again", "can't read #Lab: nope"
	m, rec := failed(t, nil)
	if got := noteText(m); got != said {
		t.Errorf("bar %q", got)
	}
	refresh(m)
	if len(rec.reads) != 1 {
		t.Errorf("empty input: reads %v", rec.reads)
	}

	for name, more := range map[string]func(m *Shell){
		"an edit": func(m *Shell) { m.edit = &editDraft{} },
		"a title": func(m *Shell) { keys(m, "esc", "t") },
	} {
		m, _ := failed(t, more)
		if name == "a title" && !m.titling() {
			t.Fatalf("no title: %s %q", badges(m), noteText(m))
		}
		if got := noteText(m); got != plain {
			t.Errorf("%s: bar %q", name, got)
		}
	}

	m, rec = failed(t, func(m *Shell) { keys(m, typed("draft")...) })
	keys(m, "esc")
	keys(m, typed("/refresh")...)
	keys(m, "enter")
	if len(rec.reads) != 1 || string(m.draft) != "draft" {
		t.Errorf("after / on a message: reads %v, draft %q", rec.reads, string(m.draft))
	}
}

// B4: a `View picture` or `Read as plain text` chosen by a tap does what
// its letter or place does, and the text's choice asks the terminal
// nothing.
func TestReadAsPlainTextByEveryWay(t *testing.T) {
	for name, do := range map[string]func(m *Shell) tea.Cmd{
		"its place": func(m *Shell) tea.Cmd { return choose(t, m, "Read as plain text") },
		"a tap":     func(m *Shell) tea.Cmd { return tapRow(t, m, "Read as plain text") },
		"its number": func(m *Shell) tea.Cmd {
			n := slices.Index(menuWords(m), "Read as plain text")
			return keys(m, string(rune('1'+n)))
		},
	} {
		m, f := picShell(Options{}, 100, 60, picRec(1, "one", pics("a")...))
		keys(m, "up", "enter")
		cmd := do(m)
		if viewStateOf(m) != "text" || m.msgMenu != nil || cmd != nil || m.imageSupportAsked ||
			len(f.asks)+len(f.large) != 0 || !strings.Contains(plainScreen(m), "one") {
			t.Errorf("%s: %s, asked %v, %d fetches", name, viewStateOf(m), m.imageSupportAsked, len(f.asks)+len(f.large))
		}
	}
}
