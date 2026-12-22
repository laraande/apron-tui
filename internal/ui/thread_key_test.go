package ui

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// `t`, a thread from a message (slice M3.7a2, docs/briefs/M3.7a2.md): the
// title prompt, its bar, what it sets aside and what Enter sends.

// titleShell is createShell with a view of #general: ada's and bob's
// messages by default, bob's the newer, and a server that lists edit.
func titleShell(o Options, w, h int, recs ...rec) (*Shell, *outbox, *createRec) {
	m, s, r := createShell(o, w, h)
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command", "edit")
	if len(recs) == 0 {
		recs = []rec{adaRec, bobRec}
	}
	feed(m, replyView(m, recs...))
	return m, s, r
}

// onBob selects the newest message and presses t.
func onBob(m *Shell) {
	if m.top() != modeSelection {
		m.enterSelect()
	}
	keys(m, "G", "t")
}

const bobTitle = "all quiet on #ops"

// titled reports the prompt as it should be: the badge, the title, no
// selection.
func titled(t *testing.T, m *Shell, title string) {
	t.Helper()
	if !m.titling() || m.top() != modeInput || string(m.draft) != title || m.pos() != len(m.draft) {
		t.Fatalf("titling %v, mode %v, draft %q at %d, bar %q", m.titling(), m.top(), string(m.draft), m.pos(), noteText(m))
	}
}

// C1 (B1, B4): `t` on your own and on another's message.
func TestThreadKeyOpens(t *testing.T) {
	for _, tc := range []struct {
		up    []string
		title string
	}{
		{[]string{"up"}, bobTitle},
		{[]string{"up", "k"}, "deploy is done; anyone seeing errors?"},
	} {
		m, _, r := titleShell(Options{}, 100, 30)
		m.youIn(m.cur)
		keys(m, append(tc.up, "t")...)
		titled(t, m, tc.title)
		rows := strings.Split(plainScreen(m), "\n")
		n := len(rows)
		if !strings.Contains(rows[n-1], " THREAD ") || !strings.Contains(rows[n-1], "Enter create · Esc cancel") {
			t.Errorf("status %q", rows[n-1])
		}
		if got := barRow(m); got != "↳ new thread in #general (Esc cancels)" {
			t.Errorf("bar %q", got)
		}
		if !strings.HasPrefix(rows[n-2], "› "+tc.title) || !strings.Contains(rows[n-3], "(Esc cancels)") {
			t.Errorf("screen:\n%s", plainScreen(m))
		}
		if len(r.rooms) != 0 {
			t.Errorf("creates %v", r.rooms)
		}
		checkGrid(t, m, 100, 30)
	}
}

// C2 (B1): each refusal with its words, in its order, changing nothing;
// and the rows where `t` does nothing.
func TestThreadKeyRefusals(t *testing.T) {
	deleted := bobRec
	deleted.log, deleted.extra = at(4, 14, 41), map[string]any{"deleted": true}
	unsent := func(m *Shell) {
		feed(m, outboxOf(post(1, "waiting", client.Queued)))
		keys(m, "up")
	}
	for _, tc := range []struct {
		name  string
		recs  []rec
		setup func(m *Shell)
		want  string
	}{
		{"an unsent post", nil, unsent, "not sent yet: no thread can start from it"},
		{"unsent before no rooms", nil, func(m *Shell) { unsent(m); srvFrame(m, 0, "Example Chat", "history", "command") }, "not sent yet: no thread can start from it"},
		{"an edit open", nil, func(m *Shell) { keys(m, "up", "k", "e", "esc"); keys(m, "up", "k", "e"); m.toInput(); m.enterSelect() }, "finish or Esc the edit first"},
		{"a title open", nil, func(m *Shell) { onBob(m); keys(m, "ctrl+u", "up") }, "finish or Esc the thread title first"},
		{"an edit open, on an unsent post", nil, func(m *Shell) {
			keys(m, "up", "k", "e")
			feed(m, outboxOf(post(1, "waiting", client.Queued)))
			m.enterSelect()
			keys(m, "G")
			if m.selOut() == nil {
				t.Fatal("no unsent row selected")
			}
		}, "finish or Esc the edit first"},
		{"an edit open, on a tombstone", []rec{adaRec, deleted}, func(m *Shell) {
			keys(m, "up", "k", "e")
			m.enterSelect()
			keys(m, "G")
			if it := m.selItem(); it == nil || !it.row.Msg.Deleted {
				t.Fatal("no tombstone selected")
			}
		}, "finish or Esc the edit first"},
		{"a tombstone", []rec{adaRec, deleted}, func(m *Shell) { keys(m, "up") }, "can't start a thread from a deleted message"},
		{"a tombstone before no rooms", []rec{adaRec, deleted}, func(m *Shell) { srvFrame(m, 0, "Example Chat", "history", "command"); keys(m, "up") }, "can't start a thread from a deleted message"},
		{"no rooms", nil, func(m *Shell) {
			keys(m, "up")
			m.servers[0].hasRooms, m.servers[0].hasCommandKnown = false, true
		}, "Example Chat has no rooms"},
		{"no rooms before signed out", nil, func(m *Shell) {
			keys(m, "up")
			m.servers[0].hasRooms, m.servers[0].hasCommandKnown = false, true
			m.servers[0].signedOut = true
		}, "Example Chat has no rooms"},
		{"signed out", nil, func(m *Shell) { keys(m, "up"); m.servers[0].session, m.createRoom = nil, nil }, "Example Chat is not signed in: nothing sent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, r := titleShell(Options{}, 100, 30, tc.recs...)
			tc.setup(m)
			m.notice = nil
			edit, draft := m.edit, string(m.draft)
			keys(m, "t")
			if noteText(m) != tc.want || m.notice.st != stWarn {
				t.Errorf("bar %q, want %q", noteText(m), tc.want)
			}
			if m.edit != edit || string(m.draft) != draft || m.top() != modeSelection || len(r.rooms) != 0 {
				t.Errorf("edit %v, draft %q, mode %v", m.edit, string(m.draft), m.top())
			}
		})
	}
	stateRow := func(k store.RowKind) func(m *Shell) {
		return func(m *Shell) {
			v := viewOf(adaRec)
			v.RoomID = m.cur.id
			v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
			feed(m, serverMsg{0, v})
			keys(m, "up", "k")
			if selKind(m) != k {
				t.Fatalf("selected %v, not %v", selKind(m), k)
			}
		}
	}
	// The unread divider is drawn as part of a message's lines and is no
	// row the selection reaches (TestReplyWhereRows).
	for name, setup := range map[string]func(m *Shell){
		"a gap":     stateRow(store.RowGap),
		"older":     stateRow(store.RowOlder),
		"a failure": stateRow(store.RowFailure),
		"a notice": func(m *Shell) {
			feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
				RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
			keys(m, "up")
			if it := m.selItem(); it == nil || !it.notice {
				t.Fatal("no notice selected")
			}
		},
		"a command's echo": func(m *Shell) {
			feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 9, Command: client.Command{RoomID: "general", Text: "/kick @bob"}}}}})
			keys(m, "up")
			if it := m.selItem(); it == nil || it.echo == nil {
				t.Fatal("no echo selected")
			}
		},
		"a reaction": func(m *Shell) {
			feed(m, outboxOf(reactEntry(1, client.Queued, []string{"🎉"}, nil)))
			keys(m, "up")
			if e := m.selOut(); e == nil {
				t.Fatal("no reaction row selected")
			}
		},
		"a save": func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))); keys(m, "up", "k") },
		"a command": func(m *Shell) {
			feed(m, outboxOf(client.OutboxEntry{Key: 3, Method: proto.MethodCommand, State: client.Queued, Command: client.Command{RoomID: "general", Text: "/kick"}}))
			keys(m, "up")
		},
		"a sent post the view lacks": func(m *Shell) {
			e := post(1, "hello", client.Sending)
			feed(m, outboxOf(e))
			feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: e.Post, MessageID: strconv.FormatInt(at(4, 14, 30), 10), User: "lars"}}}})
			keys(m, "up")
			if it := m.selItem(); it == nil || it.out == nil || !it.out.sent {
				t.Fatal("no sent row selected")
			}
		},
		"nothing selected": func(m *Shell) { m.enterSelect(); m.pv.hasSel = false },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := titleShell(Options{}, 100, 30)
			setup(m)
			m.notice = nil
			keys(m, "t")
			if m.notice != nil || m.edit != nil {
				t.Errorf("bar %q, edit %v", noteText(m), m.edit)
			}
		})
	}
	// Not offline, nor before the first server frame (B1).
	m, _, _ := titleShell(Options{}, 100, 30)
	m.servers[0].live, m.servers[0].hasCommandKnown, m.servers[0].hasRooms = false, false, false
	onBob(m)
	titled(t, m, bobTitle)
}

// C3 (B2, B3): the prefill.
func TestThreadPrefill(t *testing.T) {
	long := strings.Repeat("x", 80)
	words := strings.Repeat("word ", 20)
	for _, tc := range []struct{ name, text, want string }{
		{"first line", "one\ntwo", "one"},
		{"blank lines", "\n\n  \nreal", "real"},
		{"a heading", "## Deploy *now*", "Deploy now"},
		{"a bullet", "- the first\n- second", "the first"},
		{"a numbered list", "1. the first", "the first"},
		{"a quote", "> quoted words", "quoted words"},
		{"a fence", "```go\nfunc x() {}\ny\n```", "func x() {}"},
		{"only marks", "---\n```\n```\nafter", "after"},
		{"code span and strike", "run `make` ~~now~~", "run make now"},
		{"a link", "see [the docs](https://example.com/a)", "see the docs https://example.com/a"},
		{"a table", "a | b\n--|--\n1 | 2", "a b"},
		{"a whole word", words, strings.TrimSpace(strings.Repeat("word ", 13))},
		{"a word to the edge", strings.Repeat("a", 60) + " bbb cc", strings.Repeat("a", 60) + " bbb"},
		{"one long word", long, long[:64]},
		{"a long second word", "hi " + long, "hi"},
		{"wide characters", strings.Repeat("日", 40), strings.Repeat("日", 32)},
		{"a wide character at the edge", "a" + strings.Repeat("日", 40), "a" + strings.Repeat("日", 31)},
		{"nothing", "", ""},
		{"blank", "   \n ", ""},
		{"a mention", "@bob look", "@bob look"},
		// What the client adds is not the message's text (N177's rule).
		{"a suspicious link", "see https://user@evil.example/x, then", "see https://user@evil.example/x, then"},
		{"an escape sequence", "a\x1b[31mb red", "ab red"},
		{"a leading escape sequence", "\x1b]0;title\x07after", "after"},
		{"only an escape sequence", "\x1b[31m\nreal", "real"},
		{"a mark with no base", "\u0301x", "\u0301x"},
		{"a mark after an escape sequence", "a \x1b[31m\u0301x", "a \u0301x"},
		{"its own ␛ and ◌", "␛ and ◌", "␛ and ◌"},
	} {
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "bob", name: "Bob", markdown: true, text: tc.text})
		onBob(m)
		if string(m.draft) != tc.want || !m.titling() {
			t.Errorf("%s: %q, want %q", tc.name, string(m.draft), tc.want)
		}
	}
	for _, tc := range []struct{ text, want string }{
		{"see https://user@evil.example/x", "see https://user@evil.example/x"},
		{"a\x1b[31mb red", "ab red"},
	} {
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: tc.text})
		onBob(m)
		if string(m.draft) != tc.want {
			t.Errorf("plain %q: %q, want %q", tc.text, string(m.draft), tc.want)
		}
	}
	// B3: an embed and no text.
	r := bobRec
	r.text, r.extra = "", map[string]any{"body": map[string]any{"embeds": []any{map[string]any{"kind": "upload", "url": "https://example.com/f", "title": "f.txt"}}}}
	m, _, _ := titleShell(Options{}, 100, 30, adaRec, r)
	onBob(m)
	titled(t, m, "")
	// Plain text keeps its marks: they are the message's own.
	m, _, _ = titleShell(Options{}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: "# not a heading"})
	onBob(m)
	titled(t, m, "# not a heading")
}

// C4 (S-M11; item 9; B2, B4): a hostile message and room title.
func TestThreadPrefillHostile(t *testing.T) {
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All, "\u200b\u200d\ufeff"} {
		var f struct {
			Text string `json:"text"`
		}
		if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(h)+`MARK"}`), &f); err != nil {
			t.Fatal(err)
		}
		// One line, so that the marker is on the line the title is from.
		f.Text = strings.NewReplacer("\r", "", "\n", "", "\v", "", "\f", "").Replace(f.Text)
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: f.Text})
		feed(m, roomsPut(0, client.Room{ID: "general", Title: "Gen" + f.Text}))
		onBob(m)
		if !m.titling() || !strings.Contains(string(m.draft), "MARK") {
			t.Fatalf("%q: titling %v, draft %q", h, m.titling(), string(m.draft))
		}
		for _, c := range string(m.draft) {
			// Ident drops an invisible character, and keeps a mark after a base.
			if unicode.IsControl(c) || c == '␛' || !sanitize.IdentUnchanged("a"+string(c)+"a") {
				t.Errorf("%q: draft holds %U", h, c)
			}
		}
		if got := barRow(m); !strings.Contains(got, "MARK") {
			t.Errorf("%q: bar %q", h, got)
		}
		plain, _, _ := titleShell(Options{}, 100, 30)
		onBob(plain)
		hostile.Check(t, "title", screen(m), hostile.Styles(screen(plain)))
		checkGrid(t, m, 100, 30)
	}
}

// C5 (B2; S-M11): only the first bytes of a long message are rendered, and
// the title is one clean line within 64 columns.
func FuzzThreadPrefill(f *testing.F) {
	for _, s := range []string{"", "one\ntwo", "```go\nx\n```", hostile.All, strings.Repeat("word ", 30), "👨\u200d👩\u200d👧 " + strings.Repeat("日", 40), "\u0301x", "> - # `a`", "|a|b|\n|-|-|\n|1|2|"} {
		f.Add(s, true)
		f.Add(s, false)
	}
	m, _, _ := titleShell(Options{}, 100, 30)
	prefill := func(text string, md bool) string {
		b := &proto.Body{Text: proto.Some(text)}
		if md {
			b.Format = proto.Some("markdown")
		}
		return string(m.threadPrefill(&item{m: proto.Message{Body: b}}))
	}
	f.Fuzz(func(t *testing.T, text string, md bool) {
		got := prefill(text, md)
		if sanitize.StringWidth(got) > titleWidth {
			t.Errorf("%q: %q is %d cells", text, got, sanitize.StringWidth(got))
		}
		for _, c := range got {
			if unicode.IsControl(c) || c == '\u2028' || c == '\u2029' || sanitize.Outgoing(string(c)) == "" {
				t.Errorf("%q: %q holds %U", text, got, c)
			}
		}
		// What follows the rendered bytes changes nothing.
		head := strings.Repeat("\n", 1024)
		if after := prefill(head+text, md); after != "" {
			t.Errorf("%q: rendered past the bound: %q", text, after)
		}
	})
}

// B2: over random text and widths, cutTitle gives a start of the text
// within the width, whole words where the first one fits, and as much as
// fits. (A space with a mark on it is one character, and parts no words.)
func TestTitleCutProperty(t *testing.T) {
	alphabet := []string{"a", "b", "xyz", " ", " ", "日", "👨\u200d👩\u200d👧", "e\u0301", strings.Repeat("w", 9), "語語"}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range rng.IntN(14) {
			b.WriteString(alphabet[rng.IntN(len(alphabet))])
		}
		s := strings.Join(strings.Fields(b.String()), " ")
		w := 1 + rng.IntN(20)
		got := cutTitle(s, w)
		if sanitize.StringWidth(got) > w || !strings.HasPrefix(s, got) {
			t.Fatalf("%q at %d: %q", s, w, got)
		}
		if sanitize.StringWidth(s) <= w {
			if got != s {
				t.Fatalf("%q at %d fits, got %q", s, w, got)
			}
			continue
		}
		rest := s[len(got):]
		if first, _, _ := strings.Cut(s, " "); sanitize.StringWidth(first) <= w {
			next, _, _ := strings.Cut(strings.TrimPrefix(rest, " "), " ")
			if !strings.HasPrefix(rest, " ") || sanitize.StringWidth(got+" "+next) <= w {
				t.Fatalf("%q at %d: %q is not its last whole word", s, w, got)
			}
			continue
		}
		sanitize.Clusters(rest, func(c string, cw int) bool {
			if sanitize.StringWidth(got)+cw <= w {
				t.Fatalf("%q at %d: %q leaves out %q", s, w, got, c)
			}
			return false
		})
	}
}

// C6 (B4): the bar.
func TestThreadBar(t *testing.T) {
	for _, tc := range []struct {
		view, want string
		o          Options
		w          int
	}{
		{"general", "↳ new thread in #general (Esc cancels)", Options{}, 100},
		{"o1", "↳ new thread in #ops (Esc cancels)", Options{}, 100},
		{"sec", "↳ new thread in 🔒 ops (Esc cancels)", Options{}, 100},
		{"lost", "↳ new thread in gone (Esc cancels)", Options{}, 100},
		{"general", "new thread in #general (Esc cancels)", Options{ASCII: true, NoColor: true}, 100},
		{"general", "↳ new thread in… (Esc cancels)", Options{}, 30},
	} {
		m, _, _ := titleShell(tc.o, tc.w, 24)
		feed(m, roomsPut(0, secretRoom, client.Room{ID: "lost", Title: "lost", Parent: "gone"}))
		m.cur = roomRef{0, tc.view}
		m.swapDraft()
		feed(m, replyView(m, bobRec))
		onBob(m)
		if got := barRow(m); got != tc.want {
			t.Errorf("%s at %d: bar %q, want %q", tc.view, tc.w, got, tc.want)
		}
		checkGrid(t, m, tc.w, 24)
	}
	m, _, _ := titleShell(Options{}, 100, 30)
	onBob(m)
	feed(m, roomsPut(0, client.Room{ID: "general", Title: "lobby"}))
	if got := barRow(m); got != "↳ new thread in #lobby (Esc cancels)" {
		t.Errorf("after a rename: %q", got)
	}
}

// C7 (item 12; UX-4; B4): the goldens.
func TestThreadPromptGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
	}{
		{"bar100", Options{}, 100, 30},
		{"bar44", Options{}, 44, 24},
		{"bar100nocolor", Options{NoColor: true}, 100, 30},
		{"bar44nocolor", Options{NoColor: true}, 44, 24},
		{"bar100ascii", Options{ASCII: true, NoColor: true}, 100, 30},
		{"bar44ascii", Options{ASCII: true, NoColor: true}, 44, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := titleShell(tc.o, tc.w, tc.h)
			onBob(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

var (
	altEnter   = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	shiftEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
)

// C8 (B5): the title is one line.
func TestThreadTitleOneLine(t *testing.T) {
	m, _, r := titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "ctrl+u")
	var lines []string
	for i := range 30 {
		lines = append(lines, "l"+strconv.Itoa(i))
	}
	feed(m, tea.PasteMsg{Content: strings.Join(lines, "\r\n\n")})
	if m.confirm != nil || string(m.draft) != strings.Join(lines, " ") {
		t.Errorf("paste: question %v, draft %q", m.confirm, string(m.draft))
	}
	m.Update(altEnter)
	m.Update(shiftEnter)
	if string(m.draft) != strings.Join(lines, " ") || len(r.rooms) != 0 {
		t.Errorf("Alt+Enter: draft %q, creates %v", string(m.draft), r.rooms)
	}
	// History: two lines of one entry, by Ctrl+R and by Alt+Up.
	for _, ks := range [][]string{{"ctrl+r", "enter"}, {"alt+up"}} {
		m, _, _ = titleShell(Options{}, 100, 30)
		m.draft = []rune("one\n\ntwo")
		m.comp.closed = true
		keys(m, "enter")
		onBob(m)
		keys(m, ks...)
		if !m.titling() || string(m.draft) != "one two" {
			t.Errorf("%v: titling %v, draft %q", ks, m.titling(), string(m.draft))
		}
	}
	// A recalled `/thread <title>` comes in as its title, once; look-alikes
	// and a line with no title stay whole. The history keeps the line, and
	// the walk goes on from it.
	for _, tc := range []struct{ line, want string }{
		{"/thread Deploy", "Deploy"},
		{"/thread   Deploy  it ", "Deploy  it"},
		{"/thread #ops", "#ops"},
		{"/thread /thread x", "/thread x"},
		{"/thread one\n\ntwo", "one two"},
		{"/thread", "/thread"},
		{"/thread  ", "/thread  "},
		{"/threadx y", "/threadx y"},
		{"//thread y", "//thread y"},
		{"/Thread y", "/Thread y"},
		{" /thread y", " /thread y"},
		{"/topic y", "/topic y"},
	} {
		for _, ks := range [][]string{{"ctrl+r", "enter"}, {"alt+up"}} {
			m, _, _ = titleShell(Options{}, 100, 30)
			m.remember("older")
			m.remember(tc.line)
			onBob(m)
			keys(m, ks...)
			if !m.titling() || string(m.draft) != tc.want || m.back != 0 {
				t.Errorf("%q by %v: titling %v, draft %q", tc.line, ks, m.titling(), string(m.draft))
			}
			if h := m.historyHere(); !slices.Equal(h, []string{tc.line, "older"}) {
				t.Errorf("%q by %v: history %q", tc.line, ks, h)
			}
		}
		keys(m, "alt+up")
		if string(m.draft) != "older" {
			t.Errorf("%q: Alt+Up on: %q", tc.line, string(m.draft))
		}
		keys(m, "alt+down")
		if string(m.draft) != tc.want {
			t.Errorf("%q: Alt+Down back: %q", tc.line, string(m.draft))
		}
		keys(m, "alt+down")
		if !m.titling() || string(m.draft) != bobTitle {
			t.Errorf("%q: Alt+Down past it: titling %v, draft %q", tc.line, m.titling(), string(m.draft))
		}
	}
	// One typed or pasted stays whole.
	for name, put := range map[string]func(m *Shell){
		"typed":  func(m *Shell) { keys(m, typed("/thread x")...) },
		"pasted": func(m *Shell) { feed(m, tea.PasteMsg{Content: "/thread x"}) },
	} {
		m, _, r := titleShell(Options{}, 100, 30)
		onBob(m)
		keys(m, "ctrl+u")
		put(m)
		if string(m.draft) != "/thread x" {
			t.Errorf("%s: draft %q", name, string(m.draft))
		}
		keys(m, "enter")
		if len(r.rooms) != 1 || *r.rooms[0].Title != "/thread x" {
			t.Errorf("%s: creates %+v", name, r.rooms)
		}
	}
	// With no title open, and in an edit, recall is unchanged.
	for _, ks := range [][]string{{"ctrl+r", "enter"}, {"alt+up"}} {
		for _, edit := range []bool{false, true} {
			m, _, _ = titleShell(Options{}, 100, 30)
			m.remember("/thread Deploy")
			if edit {
				m.youIn(m.cur)
				keys(m, "up", "k", "e")
			}
			keys(m, ks...)
			if m.editing() != edit || string(m.draft) != "/thread Deploy" {
				t.Errorf("edit %v, %v: editing %v, draft %q", edit, ks, m.editing(), string(m.draft))
			}
		}
	}
	// A create that failed, its title recalled and sent again.
	for _, ks := range [][]string{{"ctrl+r", "enter"}, {"alt+up"}} {
		m, _, r := titleShell(Options{}, 100, 30)
		onBob(m)
		keys(m, "ctrl+u")
		keys(m, typed("Deploy")...)
		keys(m, "enter")
		feed(m, outboxOf(threadEntry(501, "general", "Deploy", false, client.Queued)))
		feed(m, createEnd(501, "", &proto.Error{Code: proto.CodeDenied, Message: "no"}), outboxOf())
		onBob(m)
		keys(m, ks...)
		titled(t, m, "Deploy")
		keys(m, "enter")
		if len(r.rooms) != 2 || *r.rooms[1].Title != "Deploy" || !slices.Equal(m.historyHere(), []string{"/thread Deploy"}) {
			t.Errorf("%v: creates %+v, history %q", ks, r.rooms, m.historyHere())
		}
	}
	// Ctrl+J.
	for _, tc := range []struct {
		name     string
		o        Options
		enhanced bool
		creates  int
	}{
		{"enhanced", Options{}, true, 0},
		{"legacy", Options{}, false, 1},
		{"return_key lf", Options{ReturnLF: true}, false, 1},
	} {
		m, _, r := titleShell(tc.o, 100, 30)
		m.enhanced = tc.enhanced
		onBob(m)
		keys(m, "ctrl+j")
		if len(r.rooms) != tc.creates || strings.ContainsRune(string(m.draft), '\n') || m.lfHint {
			t.Errorf("%s: creates %v, draft %q", tc.name, r.rooms, string(m.draft))
		}
	}
	// A paste question asked before the title came into view.
	for _, a := range []string{"y", "n"} {
		m, _, _ := titleShell(Options{}, 100, 30)
		feed(m, tea.PasteMsg{Content: strings.Repeat("p\n", 25)})
		if m.confirm == nil {
			t.Fatal("no question")
		}
		q := m.confirm
		m.answer(false)
		m.draft = nil
		onBob(m)
		keys(m, "ctrl+u")
		m.ask(q)
		q.settle = false
		keys(m, a)
		got := string(m.draft)
		if !m.titling() || strings.ContainsAny(got, "\n`") || !strings.HasPrefix(got, "p p p") {
			t.Errorf("%s: titling %v, draft %q", a, m.titling(), got)
		}
	}
}

// C9 (B6): a title is plain text.
func TestThreadTitlePlain(t *testing.T) {
	m, s, r := titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "ctrl+u")
	for _, word := range []string{"/", "@", "#"} {
		keys(m, "ctrl+u", word)
		if m.compShown() {
			t.Errorf("%q: a popup", word)
		}
		keys(m, "tab")
		if m.compShown() {
			t.Errorf("%q: a popup on Tab", word)
		}
	}
	keys(m, "ctrl+u")
	keys(m, typed(":ta")...)
	if !m.compShown() || m.compSet().kind != kindEmoji {
		t.Error("no emoji popup on a typed word")
	}
	keys(m, "esc", "ctrl+u")
	keys(m, typed("/leave")...)
	keys(m, "enter")
	if len(r.rooms) != 1 || *r.rooms[0].Title != "/leave" || len(s.cmds) != 0 {
		t.Errorf("creates %+v, commands %q", r.rooms, s.cmdTexts())
	}
	// No mention color.
	m, _, _ = titleShell(Options{}, 100, 30)
	withMembers(m, "ada")
	keys(m, typed("@ada hi")...)
	if got := m.mentionSpans(m.draft); len(got) != 1 {
		t.Fatalf("no mention in a message: %v", got)
	}
	keys(m, "esc")
	onBob(m)
	keys(m, "ctrl+u")
	keys(m, typed("@ada hi")...)
	if got := m.mentionSpans(m.draft); got != nil {
		t.Errorf("mentions %v", got)
	}
	// Neither a prefill nor the draft that comes back opens a popup.
	for _, word := range []string{":ta", "@ad", "#ge"} {
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: "x " + word})
		keys(m, typed("y "+word)...)
		keys(m, "esc", "esc")
		m.toInput()
		m.enterSelect()
		keys(m, "t")
		titled(t, m, "x "+word)
		if m.compShown() {
			t.Errorf("%s: a popup on the prefill", word)
		}
		keys(m, "esc")
		if m.titling() || string(m.draft) != "y "+word || m.compShown() {
			t.Errorf("%s: draft %q, popup %v", word, string(m.draft), m.compShown())
		}
	}
	// Nor a `/` draft, whose popup Esc had closed; Tab opens it.
	m, _, _ = titleShell(Options{}, 100, 30)
	keys(m, typed("/re")...)
	keys(m, "esc", "esc")
	onBob(m)
	keys(m, "esc")
	if m.titling() || string(m.draft) != "/re" || m.compShown() {
		t.Errorf("/re: draft %q, popup %v", string(m.draft), m.compShown())
	}
	keys(m, "tab")
	if !m.compShown() {
		t.Error("/re: no popup on Tab")
	}
	// The popup's state is the one from before `t`: `/re`, closed by Esc,
	// stays closed as the draft is edited; `/zz`, which had none to close,
	// opens it at `/`; one a room switch had opened afresh, unseen, opens
	// on typing. The same with the title parked in another room meanwhile.
	for _, tc := range []struct {
		name, draft string
		before      []string
		edit        []string
		shown       bool
	}{
		{"closed by Esc", "/re", []string{"esc", "esc"}, []string{"backspace"}, false},
		{"no popup to close", "/zz", []string{"esc"}, []string{"backspace", "backspace"}, true},
		{"afresh after a switch", "/re", []string{"esc", "esc", "ctrl+n", "ctrl+p"}, []string{"a"}, true},
	} {
		for _, end := range []string{"esc", "enter"} {
			for _, parked := range []bool{false, true} {
				m, _, _ := titleShell(Options{}, 100, 30)
				keys(m, typed(tc.draft)...)
				keys(m, tc.before...)
				if m.top() != modeSelection || m.cur.id != "general" {
					t.Fatalf("%s: mode %v in %v", tc.name, m.top(), m.cur)
				}
				onBob(m)
				titled(t, m, bobTitle)
				if parked {
					keys(m, "ctrl+n", "ctrl+p")
					titled(t, m, bobTitle)
				}
				keys(m, end)
				if m.titling() || string(m.draft) != tc.draft || m.compShown() {
					t.Errorf("%s, %s, parked %v: draft %q, popup %v", tc.name, end, parked, string(m.draft), m.compShown())
				}
				keys(m, tc.edit...)
				if m.compShown() != tc.shown {
					t.Errorf("%s, %s, parked %v: draft %q, popup %v, want %v", tc.name, end, parked, string(m.draft), m.compShown(), tc.shown)
				}
			}
		}
	}
}

// B6: the `/` draft that comes back from a title waits for typing; another
// room's `/` draft, a recalled line, and the draft itself after a switch
// away and back do not: each popup is as in the same steps without `t`.
func TestThreadTitleWaitEnds(t *testing.T) {
	for _, tc := range []struct {
		name, draft string
		after       []string // from the input, the draft in it
		gone        bool     // the title's room goes, the title open
		want        string
		shown       bool
	}{
		{"another room", "/re", []string{"ctrl+n"}, false, "/re", true},
		{"away and back", "/re", []string{"ctrl+n", "ctrl+p"}, false, "/re", true},
		{"recall", "/zz", []string{"alt+up"}, false, "/read", true},
		{"recall after Esc on the popup", "/re", []string{"alt+up"}, false, "/read", false},
		{"the room goes", "/re", nil, true, "/re", true},
		{"the room goes, no popup on its draft", "/zz", nil, true, "/re", true},
	} {
		for _, titled := range []bool{false, true} {
			m, _, _ := titleShell(Options{}, 100, 30)
			m.remember("/read")
			m.drafts = map[roomRef]draftState{}
			for _, id := range []string{"ops", "o1", "dm"} {
				m.drafts[roomRef{0, id}] = draftState{text: []rune("/re")}
			}
			keys(m, typed(tc.draft)...)
			keys(m, "esc")
			if m.top() == modeInput {
				keys(m, "esc")
			}
			switch {
			case !titled:
				keys(m, "i")
			case tc.gone:
				onBob(m)
			default:
				onBob(m)
				keys(m, "esc")
			}
			if m.top() != modeInput || m.titling() != (titled && tc.gone) || m.compShown() {
				t.Fatalf("%s, titled %v: mode %v, titling %v, popup %v", tc.name, titled, m.top(), m.titling(), m.compShown())
			}
			if tc.gone {
				feed(m, roomsLeave(0, "general"))
			} else {
				keys(m, tc.after...)
			}
			if m.titling() || string(m.draft) != tc.want || m.compShown() != tc.shown {
				t.Errorf("%s, titled %v: in %v, draft %q, popup %v, want %q, %v", tc.name, titled, m.cur, string(m.draft), m.compShown(), tc.want, tc.shown)
			}
		}
	}
}

// C10 (B7): a blank title.
func TestThreadTitleBlank(t *testing.T) {
	for _, title := range []string{"", "   ", "🔒", "🔕 🔒", "\u200b", "\u200b\u200d"} {
		m, _, r := titleShell(Options{}, 100, 30)
		onBob(m)
		m.draft = []rune(title)
		keys(m, "enter")
		if noteText(m) != "a thread needs a title" || m.notice.st != stWarn || !m.titling() || len(r.rooms) != 0 || string(m.draft) != title {
			t.Errorf("%q: bar %q, titling %v, creates %v", title, noteText(m), m.titling(), r.rooms)
		}
	}
}

// C11 (B8, B15): Enter is /thread.
func TestThreadKeyCreates(t *testing.T) {
	for _, tc := range []struct {
		view, parent, name string
		private, offline   bool
	}{
		{view: "general", parent: "general", name: "#general › Deploy"},
		{view: "o1", parent: "ops", name: "#ops › Deploy"},
		{view: "sec", parent: "sec", name: "🔒 ops › Deploy", private: true},
		{view: "general", parent: "general", name: "#general › Deploy", offline: true},
	} {
		m, _, r := titleShell(Options{}, 100, 30)
		feed(m, roomsPut(0, secretRoom))
		m.cur = roomRef{0, tc.view}
		m.swapDraft()
		feed(m, replyView(m, bobRec))
		if tc.offline {
			m.servers[0].live, m.servers[0].hasCommandKnown = false, false
		}
		onBob(m)
		keys(m, "ctrl+u")
		keys(m, typed("Deploy")...)
		keys(m, "enter")
		if len(r.rooms) != 1 || r.rooms[0].Parent != tc.parent || r.rooms[0].Private != tc.private || *r.rooms[0].Title != "Deploy" {
			t.Fatalf("%s: %+v", tc.view, r.rooms)
		}
		if h := m.historyHere(); !slices.Equal(h, []string{"/thread Deploy"}) {
			t.Errorf("%s: history %q", tc.view, h)
		}
		if noteText(m) != "creating "+tc.name+"…" || m.titling() || m.jf == nil || !m.jf.keyed {
			t.Errorf("%s: bar %q, titling %v, follow %+v", tc.view, noteText(m), m.titling(), m.jf)
		}
	}
	// The prefill unchanged creates as any title.
	m, _, r := titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "enter")
	if len(r.rooms) != 1 || *r.rooms[0].Title != bobTitle || !slices.Equal(m.historyHere(), []string{"/thread " + bobTitle}) {
		t.Errorf("creates %+v, history %q", r.rooms, m.historyHere())
	}
}

// C12 (B8): a refusal keeps the prompt.
func TestThreadEnterRefused(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		break_     func(m *Shell)
	}{
		{"signed out", "! Example Chat is not signed in: nothing sent", func(m *Shell) { m.servers[0].session, m.createRoom = nil, nil }},
		{"no rooms", "Example Chat has no rooms", func(m *Shell) { m.servers[0].hasRooms, m.servers[0].hasCommandKnown = false, true }},
		{"refused", "! not sent: ", func(m *Shell) {
			m.createRoom = func(int, client.NewRoom) (uint64, error) { return 0, &proto.TooLargeError{} }
		}},
	} {
		m, _, r := titleShell(Options{}, 100, 30)
		keys(m, typed("half")...)
		keys(m, "esc")
		onBob(m)
		tc.break_(m)
		keys(m, "enter")
		if !strings.HasPrefix(noteText(m), tc.want) || len(r.rooms) != 0 || len(m.historyHere()) != 0 {
			t.Errorf("%s: bar %q, creates %v, history %q", tc.name, noteText(m), r.rooms, m.historyHere())
		}
		titled(t, m, bobTitle)
		if string(m.edit.aside.text) != "half" {
			t.Errorf("%s: aside %q", tc.name, string(m.edit.aside.text))
		}
	}
}

// C13 (B9; UX-4): the draft, its cursor and its reply come back.
func TestThreadDraftBack(t *testing.T) {
	for _, end := range []string{"enter", "esc"} {
		m, _, _ := titleShell(Options{}, 100, 30)
		keys(m, "up", "r")
		keys(m, typed("half a thought")...)
		keys(m, "left", "left")
		reply := m.reply
		keys(m, "shift+up", "t")
		titled(t, m, bobTitle)
		if m.reply != nil || m.replying() {
			t.Error("the reply stayed")
		}
		keys(m, end)
		if m.titling() || string(m.draft) != "half a thought" || m.back != 2 || m.reply != reply || m.top() != modeInput {
			t.Errorf("%s: draft %q back %d reply %v mode %v", end, string(m.draft), m.back, m.reply, m.top())
		}
	}
	// A draft that is `/thread Deploy` comes back after a title Deploy.
	m, _, r := titleShell(Options{}, 100, 30)
	m.draft = []rune("/thread Deploy")
	m.comp.closed = true
	keys(m, "esc")
	onBob(m)
	keys(m, "ctrl+u")
	keys(m, typed("Deploy")...)
	keys(m, "enter")
	if len(r.rooms) != 1 || string(m.draft) != "/thread Deploy" {
		t.Errorf("creates %v, draft %q", r.rooms, string(m.draft))
	}
	// The thread then opens; a key typed first ends the follow.
	for _, typing := range []bool{false, true} {
		m, _, _ = titleShell(Options{}, 100, 30)
		keys(m, typed("half")...)
		keys(m, "esc")
		onBob(m)
		keys(m, "ctrl+u")
		keys(m, typed("Deploy")...)
		keys(m, "enter")
		feed(m, outboxOf(threadEntry(501, "general", "Deploy", false, client.Queued)))
		if typing {
			keys(m, "x")
			if m.jf != nil {
				t.Errorf("follow %+v", m.jf)
			}
		}
		feed(m, roomsPut(0, deployThread), createEnd(501, "dep", nil), outboxOf())
		if typing {
			if m.cur != (roomRef{0, "general"}) || noteText(m) != "created #general › Deploy" {
				t.Errorf("view %v, bar %q", m.cur, noteText(m))
			}
		} else if m.cur != (roomRef{0, "dep"}) {
			t.Errorf("view %v, bar %q", m.cur, noteText(m))
		}
	}
	// Esc with the popup shown closes only that.
	m, _, _ = titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "ctrl+u")
	keys(m, typed(":ta")...)
	keys(m, "esc")
	if !m.titling() || m.compShown() {
		t.Errorf("titling %v, popup %v", m.titling(), m.compShown())
	}
	// Alt+x is Esc, then x.
	m, _, _ = titleShell(Options{}, 100, 30)
	keys(m, typed("half")...)
	keys(m, "esc")
	onBob(m)
	keys(m, "alt+x")
	if m.titling() || string(m.draft) != "halfx" {
		t.Errorf("titling %v, draft %q", m.titling(), string(m.draft))
	}
	// Alt+Up with no history is Esc, then Up.
	m, _, _ = titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "alt+up")
	if m.titling() {
		t.Error("Alt+Up with no history left the title")
	}
}

// C14 (B10, B19): the prompt stays with its room.
func TestThreadPromptStays(t *testing.T) {
	m, _, r := titleShell(Options{}, 100, 30)
	keys(m, typed("half")...)
	keys(m, "esc")
	onBob(m)
	keys(m, "ctrl+n")
	if m.titling() || m.cur == (roomRef{0, "general"}) || string(m.draft) != "" || barRow(m) != "" {
		t.Errorf("away: titling %v, draft %q", m.titling(), string(m.draft))
	}
	keys(m, "ctrl+p")
	titled(t, m, bobTitle)
	for _, ks := range [][]string{{"f1", "esc"}, {"f2", "esc"}, {"f3", "esc"}, {"ctrl+k", "esc"}, {"ctrl+r", "esc"}, {"shift+up", "esc"}, {"shift+up", "h", "esc"}} {
		keys(m, ks...)
		titled(t, m, bobTitle)
	}
	// The view overlay and the reaction picker, from selection mode.
	srvFrame(m, 0, "Example Chat", "rooms", "history", "command", "edit", "reactions")
	for k, over := range map[string]mode{"v": modeView, "+": modeReact} {
		keys(m, "shift+up", k)
		if m.top() != over || !m.titling() || string(m.draft) != bobTitle {
			t.Errorf("%s: mode %v, titling %v, draft %q", k, m.top(), m.titling(), string(m.draft))
		}
		keys(m, "esc", "esc")
		titled(t, m, bobTitle)
	}
	keys(m, "ctrl+u", "up")
	if m.top() != modeSelection || !m.titling() || len(m.draft) != 0 {
		t.Errorf("Up: mode %v, titling %v, draft %q", m.top(), m.titling(), string(m.draft))
	}
	keys(m, "esc")
	titled(t, m, "")
	keys(m, typed("Mine")...)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	titled(t, m, "Mine")
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "other", Name: proto.Some("Other")}}})
	titled(t, m, "Mine")
	cmd := keys(m, "ctrl+c")
	if m.confirm != nil || cmd == nil {
		t.Errorf("quit asked %+v", m.confirm)
	}
	keys(m, "enter")
	if len(r.rooms) != 1 || *r.rooms[0].Title != "Mine" {
		t.Errorf("creates %+v", r.rooms)
	}
}

// C15 (B11): the room goes, a sign-out, and typed text arriving.
func TestThreadPromptEnds(t *testing.T) {
	const want = "your thread title in #general was not used"
	for _, tc := range []struct {
		name string
		end  func(m *Shell)
	}{
		{"the list", func(m *Shell) { feed(m, roomsLeave(0, "general")) }},
		{"the list, under help", func(m *Shell) { keys(m, "f1"); feed(m, roomsLeave(0, "general")) }},
		{"sign-out", func(m *Shell) {
			feed(m, serverMsg{0, client.NotJoined{Lost: client.LostSignedOut}}, serverMsg{0, client.StateChanged{State: client.SignedOut}},
				roomsLeave(0, "general", "ops", "o1", "dm"))
		}},
	} {
		m, _, _ := titleShell(Options{}, 100, 30)
		keys(m, typed("half")...)
		keys(m, "esc")
		onBob(m)
		tc.end(m)
		if m.edit != nil || noteText(m) != want || m.notice.st != stWarn {
			t.Errorf("%s: edit %v, bar %q", tc.name, m.edit, noteText(m))
		}
		d, ok := m.drafts[roomRef{0, "general"}]
		if m.draftAt == (roomRef{0, "general"}) {
			d, ok = draftState{text: m.draft, edit: m.edit}, true
		}
		if !ok || d.edit != nil || string(d.text) != "half" {
			t.Errorf("%s: draft %q (%v)", tc.name, string(d.text), ok)
		}
	}
	// Renamed while another room was in view, and gone right after the
	// switch back: the name it had last.
	m, _, _ := titleShell(Options{}, 100, 30)
	onBob(m)
	keys(m, "ctrl+n")
	feed(m, roomsPut(0, client.Room{ID: "general", Title: "lobby"}))
	keys(m, "ctrl+p")
	titled(t, m, bobTitle)
	feed(m, roomsLeave(0, "general"))
	if m.edit != nil || noteText(m) != "your thread title in #lobby was not used" {
		t.Errorf("renamed: edit %v, bar %q", m.edit, noteText(m))
	}
	// Text typed where there was no room arrives in a room with a title.
	m, _, _ = titleShell(Options{}, 100, 30)
	m.drafts = map[roomRef]draftState{{0, "ops"}: {text: []rune("Prefill"), edit: &editDraft{thread: true, aside: draftState{text: []rune("kept")}}}}
	m.cur = roomRef{0, ""}
	m.swapDraft()
	keys(m, typed("typed")...)
	m.cur = roomRef{0, "ops"}
	m.swapDraft()
	if m.edit != nil || noteText(m) != "your thread title in #ops was not used" || string(m.draft) != "kept\ntyped" {
		t.Errorf("edit %v, bar %q, draft %q", m.edit, noteText(m), string(m.draft))
	}
}

// C16 (B12): what happens to the message changes nothing.
func TestThreadSourceChanges(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(m *Shell)
	}{
		{"edited", func(m *Shell) {
			r := bobRec
			r.text, r.log = "other", at(4, 14, 30)
			feed(m, replyView(m, adaRec, r))
		}},
		{"deleted", func(m *Shell) {
			r := bobRec
			r.log, r.extra = at(4, 14, 41), map[string]any{"deleted": true}
			feed(m, replyView(m, adaRec, r))
		}},
		{"gone", func(m *Shell) { feed(m, replyView(m, adaRec)) }},
	} {
		m, _, r := titleShell(Options{}, 100, 30)
		onBob(m)
		tc.do(m)
		titled(t, m, bobTitle)
		keys(m, "enter")
		if len(r.rooms) != 1 {
			t.Errorf("%s: creates %v", tc.name, r.rooms)
		}
	}
	// d and M on it work as before.
	for _, tc := range []struct{ key string }{{"d"}, {"M"}} {
		mine := rec{id: at(4, 14, 26), from: "ada", name: "Ada", text: "mine"}
		m, _, _ := titleShell(Options{}, 100, 30, adaRec, mine)
		onBob(m)
		keys(m, "shift+up", tc.key)
		if tc.key == "d" && m.confirm == nil || tc.key == "M" && m.move == nil {
			t.Errorf("%s: bar %q", tc.key, noteText(m))
		}
	}
}

// C17 (B13): one at a time.
func TestThreadBusy(t *testing.T) {
	const busy = "finish or Esc the thread title first"
	for _, tc := range []struct {
		name  string
		setup func(m *Shell)
		key   string
		want  string
	}{
		{"t", func(m *Shell) { keys(m, "shift+up") }, "t", busy},
		{"r", func(m *Shell) { keys(m, "shift+up") }, "r", busy},
		{"e on a message", func(m *Shell) { keys(m, "shift+up", "k") }, "e", busy},
		{"e on an unsent row", func(m *Shell) {
			feed(m, outboxOf(post(1, "waiting", client.Queued)))
			keys(m, "shift+up", "G")
		}, "e", busy},
		{"e on a failed save", func(m *Shell) {
			feed(m, outboxOf(failed(saveOf(1, "words", client.Failed), client.Rejected)))
			keys(m, "shift+up", "k")
		}, "e", busy},
		{"e on a written post", func(m *Shell) {
			feed(m, outboxOf(post(1, "written", client.Unconfirmed)))
			keys(m, "shift+up", "G")
		}, "e", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := titleShell(Options{}, 100, 30)
			keys(m, "up", "k", "t")
			m.cur = roomRef{0, "general"}
			tc.setup(m)
			m.notice = nil
			n := len(m.servers[0].outbox)
			keys(m, tc.key)
			if noteText(m) != tc.want || !m.titling() || len(m.servers[0].outbox) != n || len(s.discards) != 0 {
				t.Errorf("bar %q, titling %v, discards %v", noteText(m), m.titling(), s.discards)
			}
		})
	}
	m, _, _ := titleShell(Options{UpEditsLast: true}, 100, 30, adaRec, rec{id: at(4, 14, 26), from: "ada", name: "Ada", text: "mine"})
	onBob(m)
	keys(m, "ctrl+u", "up")
	if m.editing() || !m.titling() || m.top() != modeSelection {
		t.Errorf("up_edits_last: editing %v, titling %v, mode %v", m.editing(), m.titling(), m.top())
	}
}

// C18 (B17, B10): the lines that wait in the draft set aside.
func TestThreadAsideLines(t *testing.T) {
	open := func(aside string) *Shell {
		m, _, _ := titleShell(Options{}, 100, 30)
		m.draft = []rune(aside)
		m.comp.closed = true
		keys(m, "esc")
		onBob(m)
		return m
	}
	m := open("/join #lab")
	m.joinAccepted(joinWait{ref: m.cur, text: "/join #lab"})
	titled(t, m, bobTitle)
	if len(m.edit.aside.text) != 0 {
		t.Errorf("join: aside %q", string(m.edit.aside.text))
	}
	m = open("/add-server chat.example.org")
	m.addDone(&addLine{text: "/add-server chat.example.org", at: m.draftAt}, -1, SignInOutcome{})
	titled(t, m, bobTitle)
	if len(m.edit.aside.text) != 0 {
		t.Errorf("add-server: aside %q", string(m.edit.aside.text))
	}
	fail := func(m *Shell) {
		e := client.OutboxEntry{Key: 9, Method: proto.MethodCommand, Command: client.Command{RoomID: "general", Text: "/kick @bob"}}
		feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: e.Key, Command: e.Command, Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}}}})
	}
	for _, tc := range []struct{ name, aside, title, wantAside, wantTitle string }{
		{"empty aside", "", bobTitle, "/kick @bob", bobTitle},
		{"a full aside", "half", bobTitle, "half", bobTitle},
		{"an emptied title", "", "", "/kick @bob", ""},
	} {
		m := open(tc.aside)
		m.draft = []rune(tc.title)
		fail(m)
		if string(m.draft) != tc.wantTitle || string(m.edit.aside.text) != tc.wantAside {
			t.Errorf("%s: title %q, aside %q", tc.name, string(m.draft), string(m.edit.aside.text))
		}
		keys(m, "esc")
		if string(m.draft) != tc.wantAside {
			t.Errorf("%s: back %q", tc.name, string(m.draft))
		}
	}
}

// C19 (B16): the help lists `t` only with rooms; SELECT's hint does not.
func TestThreadKeyHelp(t *testing.T) {
	const words = "Start a thread from the message"
	listed := func(m *Shell) bool {
		keys(m, "f1", "/")
		keys(m, typed("thread from")...)
		s := plainScreen(m)
		return strings.Contains(s, words)
	}
	m, _, _ := titleShell(Options{}, 100, 30)
	if !listed(m) {
		t.Error("not listed with rooms")
	}
	m, _, _ = titleShell(Options{}, 100, 30)
	m.servers[0].hasRooms = false
	m.servers[0].caps = []string{"history"}
	if listed(m) {
		t.Error("listed without rooms")
	}
	m, _, _ = titleShell(Options{}, 200, 30)
	keys(m, "up")
	if got := lastRow(m); !strings.Contains(got, " SELECT ") || strings.Contains(got, "thread") {
		t.Errorf("status %q", got)
	}
}

// C1 (M3.7a4, B1, B3; N12): a second `t` on the message makes another thread;
// nothing is sent before it, and the thread opens replying to the message:
// its first post is the link.
func TestN12_ThreadOpensReplying(t *testing.T) {
	m, s, r := titleShell(Options{}, 100, 30)
	for range 2 {
		onBob(m)
		keys(m, "enter")
	}
	if len(r.rooms) != 2 || *r.rooms[0].Title != *r.rooms[1].Title {
		t.Fatalf("creates %+v", r.rooms)
	}
	for _, n := range r.rooms {
		if n.Description != nil || n.Parent != "general" {
			t.Errorf("%+v", n)
		}
	}
	if len(s.posts) != 0 || len(s.cmds) != 0 || m.reply != nil {
		t.Errorf("posts %v, commands %v, reply %v", s.posts, s.cmds, m.reply)
	}
	feed(m, roomsPut(0, deployThread, dep2Thread), createEnd(501, "dep", nil), createEnd(502, "dep2", nil), outboxOf())
	feed(m, replyView(m))
	if m.cur.id != "dep2" || m.top() != modeInput || len(m.draft) != 0 || len(s.posts) != 0 || len(s.cmds) != 0 {
		t.Fatalf("view %v, mode %v, draft %q, posts %v", m.cur, m.top(), string(m.draft), s.posts)
	}
	if got, want := barRow(m), "↪ reply to Bob: “all quiet on #ops…” (Esc cancels)"; got != want {
		t.Errorf("bar %q, want %q", got, want)
	}
	if !strings.Contains(lastRow(m), "REPLY → Bob") {
		t.Errorf("badge %q", lastRow(m))
	}
	for _, text := range []string{"one", "two"} {
		keys(m, typed(text)...)
		keys(m, "enter")
	}
	if len(s.posts) != 2 || s.posts[0].ReplyTo != bobID || s.posts[0].RoomID != "dep2" || s.posts[1].ReplyTo != "" {
		t.Errorf("posts %+v", s.posts)
	}
}

// C24 (B18): `t` ends an older follow and keeps the room in view; Esc ends
// one begun meanwhile.
func TestThreadKeyEndsFollow(t *testing.T) {
	r := bobRec
	r.text = ""
	m, _, _ := titleShell(Options{}, 100, 30, adaRec, r)
	m.following, m.moved = true, false
	f := m.startJoinFollow(0)
	f.keyed, f.key = true, 7
	onBob(m)
	titled(t, m, "")
	if m.jf != nil || m.following || !m.moved {
		t.Errorf("follow %+v, following %v, moved %v", m.jf, m.following, m.moved)
	}
	f = m.startJoinFollow(0)
	f.keyed, f.key = true, 8
	keys(m, "esc")
	if m.jf != nil || m.titling() {
		t.Errorf("follow %+v, titling %v", m.jf, m.titling())
	}
	// An /add-server follow begun while the title is open ends at Esc too,
	// also with the title and the draft both empty.
	keys(m, "esc")
	onBob(m)
	titled(t, m, "")
	m.following = true
	keys(m, "esc")
	if m.following || m.titling() {
		t.Errorf("following %v, titling %v", m.following, m.titling())
	}
	// An edit's Esc is as before: it ends the follow as a change of the
	// draft, and leaves it when the edit, emptied, and the draft are alike.
	for _, emptied := range []bool{false, true} {
		m, _, _ := titleShell(Options{}, 100, 30)
		keys(m, "up", "k", "e")
		if !m.editing() {
			t.Fatalf("no edit, bar %q", noteText(m))
		}
		if emptied {
			keys(m, "ctrl+u")
		}
		m.following = true
		keys(m, "esc")
		if m.editing() || m.following != emptied {
			t.Errorf("emptied %v: editing %v, following %v", emptied, m.editing(), m.following)
		}
	}
}
