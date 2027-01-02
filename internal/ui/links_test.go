package ui

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The links view, `o` (slice M3.10a2, docs/briefs/M3.10a2.md).

// browser is a browser's start that notes what it got.
type browser struct {
	got []string
	err error
}

func (b *browser) option() *func(string) error {
	f := func(u string) error {
		b.got = append(b.got, u)
		return b.err
	}
	return &f
}

func embedRec(text string, embeds ...map[string]any) rec {
	r := mdRec(text)
	list := []any{}
	for i, e := range embeds {
		e["embed_id"] = fmt.Sprintf("e%d", i)
		list = append(list, e)
	}
	r.extra = map[string]any{"body": map[string]any{"text": text, "format": "markdown", "embeds": list}}
	return r
}

func file(title, url string) map[string]any {
	return map[string]any{"kind": "upload", "title": title, "url": url}
}

// linksOn is a shell with r selected and `o` pressed.
func linksOn(t *testing.T, o Options, w, h int, r rec) *Shell {
	t.Helper()
	m, _ := copyShell(o, w, h, r)
	keys(m, "up", "o")
	if m.top() != modeView || m.links == nil {
		t.Fatalf("no links view:\n%s", plainScreen(m))
	}
	plainScreen(m) // drawn, as the program draws after a key
	return m
}

func listed(m *Shell) []string {
	var out []string
	for _, l := range m.links.list {
		s := l.address.String()
		if n := l.name.String(); n != "" {
			s += " (" + n + ")"
		}
		out = append(out, s)
	}
	return out
}

// C1: the five, in order, once each; one alone opens too.
func TestLinksList(t *testing.T) {
	m := linksOn(t, Options{}, 100, 30, mdRec("[d](https://a.example/x) ![c](https://b.example/c.png) <https://c.example/> "+
		"https://d.example/y www.e.example https://a.example/x"))
	want := []string{"https://a.example/x", "https://b.example/c.png", "https://c.example/", "https://d.example/y", "http://www.e.example"}
	if got := listed(m); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	m = linksOn(t, Options{}, 100, 30, mdRec("https://one.example"))
	if got := listed(m); !slices.Equal(got, []string{"https://one.example"}) {
		t.Errorf("got %q", got)
	}
}

// C4 (B5): shared files after the text's links; no other embed, nor a
// pending upload; a file the text has is once, at the text's place.
func TestLinksUploads(t *testing.T) {
	m := linksOn(t, Options{}, 100, 30, embedRec("https://a.example/ https://f.example/in-text",
		file("notes.txt", "https://f.example/notes"),
		map[string]any{"kind": "upload", "title": "pending"},
		map[string]any{"kind": "iframe", "url": "https://no.example/1"},
		map[string]any{"kind": "append", "url": "https://no.example/2"},
		map[string]any{"kind": "mystery", "url": "https://no.example/3"},
		file("in.png", "https://f.example/in-text"),
		file("", "https://f.example/untitled")))
	// M4.6a, B12: every embed but an `append` has its address listed.
	want := []string{"https://a.example/", "https://f.example/in-text (in.png)", "https://f.example/notes (notes.txt)",
		"https://no.example/1", "https://no.example/3", "https://f.example/untitled"}
	if got := listed(m); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
	screen := plainScreen(m)
	for _, w := range []string{"f.example · in.png", "f.example · notes.txt"} {
		if !strings.Contains(screen, w) {
			t.Errorf("no %q:\n%s", w, screen)
		}
	}
}

// A link that is only text, its look-alike host shown as punycode, shares its
// row with a file or link written as that text, which is the one that opens
// (fix-unopenable-url-host, F5).
func TestLinksChangedHostSharesRow(t *testing.T) {
	const changed, plain = "[x](&#27;[31mhttps://ex\u0430mple.com/)", "https://xn--exmple-4nf.com/"
	for name, tc := range map[string]struct {
		r    rec
		row  string
		open bool
	}{
		"alone":        {mdRec(changed), plain, false},
		"with a link":  {mdRec(changed + " " + plain), plain, true},
		"with a file":  {embedRec(changed, file("a.png", plain)), plain + " (a.png)", true},
		"a file alike": {embedRec(changed, file("a.png", "\x1b[mhttps://ex\u0430mple.com/")), plain + " (a.png)", false},
	} {
		m := linksOn(t, Options{}, 100, 30, tc.r)
		if got := listed(m); !slices.Equal(got, []string{tc.row}) || m.links.list[0].link.CanOpen() != tc.open {
			t.Errorf("%s: got %q, opens %v", name, got, m.links.list[0].link.CanOpen())
		}
	}
}

// C5 (B2).
func TestLinksNone(t *testing.T) {
	tomb := mdRec("https://gone.example")
	tomb.log, tomb.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for name, r := range map[string]rec{
		"none":    mdRec("no links here, a@b.example"),
		"pending": embedRec("", map[string]any{"kind": "upload", "title": "x"}),
		// An address of white space only is none.
		"blank":   embedRec("[x](< >) [y](<\u00a0>)", file("a.png", " "), file("b.png", "\n")),
		"deleted": tomb,
	} {
		m, _ := copyShell(Options{}, 100, 30, r)
		keys(m, "up")
		silent(t, keys(m, "o"))
		if m.top() != modeSelection || noteText(m) != "no links in this message" || m.notice.st != stWarn {
			t.Errorf("%s: mode %v, note %q", name, m.top(), noteText(m))
		}
	}
}

// C6 (B1): the rows `o` opens on, and those it does nothing on.
func TestLinksOpensOn(t *testing.T) {
	opened := func(t *testing.T, m *Shell, want string) {
		t.Helper()
		keys(m, "o")
		if m.top() != modeView || m.links == nil || !slices.Equal(listed(m), []string{want}) {
			t.Fatalf("mode %v:\n%s", m.top(), plainScreen(m))
		}
	}
	m, _ := copyShell(Options{}, 100, 30, adaRec)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("see https://notice.example")}}}})
	keys(m, "up")
	opened(t, m, "https://notice.example")
	keys(m, "q")
	m.addOwn(m.cur, "see https://own.example", true, true)
	keys(m, "esc", "up")
	opened(t, m, "https://own.example")

	long := mdRec(strings.Repeat("line\n\n", 40) + "https://deep.example")
	m, _ = copyShell(Options{}, 100, 30, long)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	keys(m, "up")
	if strings.Contains(plainScreen(m), "deep.example") {
		t.Fatalf("not folded:\n%s", plainScreen(m))
	}
	opened(t, m, "https://deep.example")

	nothing := func(t *testing.T, m *Shell) {
		t.Helper()
		m.notice = nil
		top := m.top()
		silent(t, keys(m, "o"))
		if m.top() != top || noteText(m) != "" {
			t.Errorf("mode %v, note %q:\n%s", m.top(), noteText(m), plainScreen(m))
		}
	}
	const typedURL = "https://mine.example"
	for name, sel := range copyOwnRows(typedURL) {
		t.Run(name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			sel(m)
			if it := m.selItem(); it == nil || !it.block() {
				t.Fatal("no row of yours selected")
			}
			nothing(t, m)
		})
	}
	t.Run("command and echo", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, typed("/kick "+typedURL)...)
		keys(m, "enter")
		e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, State: client.Queued,
			Command: client.Command{RoomID: "general", Text: "/kick " + typedURL}}
		feed(m, outboxOf(e))
		keys(m, "up")
		nothing(t, m)
		keys(m, "esc")
		feed(m, outboxOf(), doneMsg(done(e, nil)))
		keys(m, "up")
		if it := m.selItem(); it == nil || it.echo == nil {
			t.Fatal("no echo")
		}
		nothing(t, m)
	})
	react := client.OutboxEntry{Key: 1, Method: proto.MethodReactions, State: client.Queued,
		React: &client.ReactInfo{Message: proto.LogID(adaRec.id), Adds: []string{"👍"}, Room: "general"}}
	for name, e := range map[string]client.OutboxEntry{"save": saveOf(1, "see "+typedURL, client.Queued), "reaction": react} {
		t.Run(name, func(t *testing.T) {
			m, _, _ := editShell(Options{}, 100, 30)
			feed(m, outboxOf(e))
			keys(m, "up", "k")
			if o := m.selOut(); o == nil || !o.under {
				t.Fatalf("no row under the message:\n%s", plainScreen(m))
			}
			nothing(t, m)
		})
	}
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _ := copyShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if it := m.selItem(); it == nil || it.local == nil {
			t.Fatalf("row %v not selected", k)
		}
		nothing(t, m)
	}
	t.Run("no row", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, replyView(m))
		keys(m, "esc")
		nothing(t, m)
	})
}

// threeLinks are a web address, a suspicious link and a mailto: one.
var threeLinks = mdRec("[a](https://github.com/o/r/pull/7) [b](https://chat.example@evil.example/x) [c](mailto:ops@example.org)")

// C7 (B6, B7).
func TestLinksGolden(t *testing.T) {
	for _, w := range []int{100, 44} {
		for name, o := range map[string]Options{"color": {}, "nocolor": {NoColor: true}, "ascii": {ASCII: true}} {
			t.Run(fmt.Sprintf("%s%d", name, w), func(t *testing.T) {
				m := linksOn(t, o, w, 14, threeLinks)
				checkGrid(t, m, w, 14)
				golden.RequireEqual(t, screen(m))
			})
		}
	}
}

// linkText is the rows of link i: its host line's and, after it, the rest.
// It fails on a row between them that is empty or not the link's (C8).
func linkText(t *testing.T, m *Shell, i int) (head, rest []string) {
	t.Helper()
	s := m.links
	for at, r := range s.rows[s.starts[i]:s.ends[i]] {
		text := linePlain(r.text)
		if r.link != i || strings.TrimSpace(text) == "" || r.head && len(rest) > 0 {
			t.Errorf("link %d: row %d is %q, of link %d", i, at, text, r.link)
		}
		if r.head {
			head = append(head, text)
		} else {
			rest = append(rest, text)
		}
	}
	return head, rest
}

// C8 (B6): a long address's rows are exactly it; a wide host is whole; the
// name is cut or left out.
func TestLinksLongAddress(t *testing.T) {
	host := strings.Repeat("abcdefghij.", 8) + "example"
	address := "https://" + host + "/" + strings.Repeat("p", 500)
	m := linksOn(t, Options{}, 100, 30, embedRec("", file("a-rather-long-file-name.tar.gz", address)))
	for _, w := range []int{1, 30, 44, 200} {
		m.layoutLinks(w)
		head, rest := linkText(t, m, 0)
		if got := strings.Join(rest, ""); got != address {
			t.Errorf("width %d: rows joined %q", w, got)
		}
		joined := strings.Join(head, "")
		if !strings.HasPrefix(joined, host) {
			t.Errorf("width %d: host %q", w, head)
		}
		for _, r := range append(head, rest...) {
			if w > 1 && len([]rune(r)) > w {
				t.Errorf("width %d: row %q", w, r)
			}
		}
		switch tail := strings.TrimPrefix(joined, host); w {
		case 1:
			if tail != "" {
				t.Errorf("width 1: name %q", tail)
			}
		case 200:
			if tail != " · a-rather-long-file-name.tar.gz" {
				t.Errorf("width 200: name %q", tail)
			}
		default:
			if tail != "" && !strings.HasSuffix(tail, "…") && !strings.HasSuffix(tail, ".gz") {
				t.Errorf("width %d: name %q", w, tail)
			}
		}
	}
	// A row with room for part of the name cuts it; with none, leaves it out.
	m = linksOn(t, Options{}, 100, 30, embedRec("", file("abcdefghij.txt", "https://h.example/")))
	for w, want := range map[int]string{9: "h.example", 12: "h.example", 14: "h.example · a…", 40: "h.example · abcdefghij.txt"} {
		m.layoutLinks(w)
		if head, _ := linkText(t, m, 0); !slices.Equal(head, []string{want}) {
			t.Errorf("width %d: %q, want %q", w, head, want)
		}
	}
}

// The STANDARDS wrap property for pieces and hostRows: no row wider than
// the width, but a single cluster wider than it; an address's rows are
// exactly it, and the host is whole, before a name that may be cut.
func TestLinksWrapProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	parts := []string{"a", "word", "longerwordthanmost", " ", "漢", "字字", "é", "🙂", "🇺🇸", "%", "."}
	hosts := []string{"a", "word.", "longerwordthanmost", "é", "7", "-b."}
	strip := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	g := (&Shell{}).glyphs()
	kinds := map[string]int{}
	for range 4000 {
		w := max(wrapWidth(r), 1)
		raw := wrapText(r, parts)
		switch r.IntN(3) {
		case 0:
			raw = "https://" + wrapText(r, hosts) + "/" + raw
		case 1:
			raw = "https://u@" + wrapText(r, hosts) + "/" + raw
		}
		l := sanitize.URL(raw)
		var rows []string
		for _, p := range pieces(l.Text(), w) {
			rows = append(rows, p.String())
		}
		checkWidth(t, "pieces", raw, w, rows)
		if got := strings.Join(rows, ""); got != l.Text().String() {
			t.Fatalf("pieces width %d: %q from %q", w, rows, l.Text())
		}

		name := sanitize.Ident(wrapText(r, parts))
		rows = nil
		for _, row := range hostRows(linkItem{link: l, name: name}, w, g) {
			rows = append(rows, linePlain(row))
		}
		checkWidth(t, "hostRows", raw, w, rows)
		kind, host := "other", "not a web link"
		if l.CanOpen() {
			kind, host = "web", l.Host().String()
		} else if l.Suspicious() {
			kind, host = "suspicious", l.Host().String()+"[suspicious link]"
		}
		tail, ok := strings.CutPrefix(strip(strings.Join(rows, "")), strip(host))
		if !ok {
			t.Fatalf("hostRows width %d: %q lacks %q", w, rows, host)
		}
		if tail != "" {
			kind += " named"
			cut, isCut := strings.CutSuffix(strings.TrimPrefix(tail, "·"), "…")
			if whole := strip(name.String()); !strings.HasPrefix(whole, cut) || !isCut && cut != whole {
				t.Fatalf("hostRows width %d: name %q of %q", w, tail, name)
			}
		}
		kinds[kind]++
	}
	if len(kinds) != 6 {
		t.Errorf("the property saw too few forms: %v", kinds)
	}
}

// C9 (B8; V-S-7).
func TestLinksShellWarning(t *testing.T) {
	const web = "contains shell characters: paste it into a browser, not a shell"
	const other = "contains shell characters: don't paste it into a shell"
	warned := func(t *testing.T, dest string) string {
		t.Helper()
		m := linksOn(t, Options{}, 200, 30, mdRec("[l](<"+dest+">)"))
		_, rest := linkText(t, m, 0)
		all := strings.Join(rest, "\n")
		for _, w := range []string{web, other} {
			if strings.Contains(all, w) {
				return w
			}
		}
		return ""
	}
	if got := warned(t, "https://e.example/$(id)"); got != web {
		t.Errorf("$(id): %q", got)
	}
	// What sanitize.URL percent-encodes in a path stays in a query.
	for _, c := range shellChars {
		dest := "https://e.example/?q=a" + string(c) + "b"
		if c == '<' || c == '>' || c == '\\' {
			dest = "https://e.example/?q=a\\" + string(c) + "b"
		}
		m := linksOn(t, Options{}, 200, 30, mdRec("[l](<"+dest+">)"))
		text := m.links.list[0].link.Text().String()
		if !strings.ContainsRune(text, c) {
			// Percent-encoded by sanitize.URL: nothing for a shell.
			if got := warned(t, dest); strings.ContainsAny(text, shellChars) != (got != "") {
				t.Errorf("%q as %q: %q", c, text, got)
			}
			continue
		}
		if got := warned(t, dest); got != web {
			t.Errorf("%q: %q", c, got)
		}
	}
	// None of the characters: no line.
	if got := warned(t, "https://e.example/plain?a=1#b"); got != "" {
		t.Errorf("plain: %q", got)
	}
	// Not for a browser: no web address, a suspicious link, and an Apron
	// link, which may hold a token (B8, B12).
	for _, dest := range []string{"javascript:alert(1)", "https://chat.example@evil.example/?a=1&b=2",
		"https://link.apron.chat/#room=1&token=abc", "https://LINK.APRON.CHAT:443/#room=1&log=2"} {
		if got := warned(t, dest); got != other {
			t.Errorf("%s: %q", dest, got)
		}
	}
}

// drawnAddress is the selected link's address as the screen shows it.
func drawnAddress(m *Shell) string {
	rows := strings.Split(plainScreen(m), "\n")
	s := m.links
	var drawn string
	for at := s.starts[s.sel]; at < s.ends[s.sel]; at++ {
		// The host line's rows and the warning's (dim) are ours.
		if !s.rows[at].head && s.rows[at].text[0].st != stFaint {
			drawn += strings.TrimRight(rows[at-s.top], " ")
		}
	}
	return drawn
}

// C10 (S-M4, B11): drawn, copied and opened are the same string.
func TestLinksSameString(t *testing.T) {
	b := &browser{}
	r := mdRec("https://ex\u0430mple.com/p%20q?x=a b [u](<https://h.example/a b/\u00e9?q=$(x)>) www.w.example/" + strings.Repeat("z", 80))
	m := linksOn(t, Options{Browser: b.option()}, 44, 40, r)
	if len(m.links.list) != 3 {
		t.Fatalf("listed %q", listed(m))
	}
	for i := range m.links.list {
		if i > 0 {
			keys(m, "j")
		}
		drawn := drawnAddress(m)
		text := m.links.list[i].link.Text().String()
		if drawn != text {
			t.Errorf("drawn %q, listed %q", drawn, text)
		}
		step(m, time.Second)
		copies(t, keys(m, "enter"), drawn)
		copies(t, keys(m, "y"), drawn)
		if len(b.got) != i+1 || b.got[i] != drawn {
			t.Errorf("browser got %q, want %q", b.got, drawn)
		}
	}
}

// C31 (S-M4, B16): in an address that is no web address, what a terminal
// without mode 2027 would get as a stand-in is percent-encoded when the view
// opens; the rest, and all of it with the mode, is as sent. The mode reported
// later leaves the open list as it is (B9).
func TestLinksStandInsEncoded(t *testing.T) {
	const flag, heart, family = "\U0001F1FA\U0001F1F8", "\u2764\ufe0f", "\U0001F468\u200d\U0001F469\u200d\U0001F467"
	unicodeMode := tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet}
	r := embedRec("[a](<mailto:\u00e9"+flag+"@x.example>) [b](<mailto:a"+heart+"\u00e9@x.example>) [c](<mailto:#\ufe0f\u20e3>) [d](https://w.example/"+flag+")",
		file("p.png", "/f/\u00e9"+family+".png"))
	const web = "https://w.example/%F0%9F%87%BA%F0%9F%87%B8" // printable ASCII either way
	sent := []string{"mailto:\u00e9" + flag + "@x.example", "mailto:a" + heart + "\u00e9@x.example", "mailto:#\ufe0f\u20e3", web, "/f/\u00e9" + family + ".png"}
	encoded := []string{
		"mailto:\u00e9%F0%9F%87%BA%F0%9F%87%B8@x.example",
		"mailto:a%E2%9D%A4%EF%B8%8F\u00e9@x.example",
		"mailto:#%EF%B8%8F%E2%83%A3", // its ASCII # stays: %23 would be another address
		web,
		"/f/\u00e9%F0%9F%91%A8%E2%80%8D%F0%9F%91%A9%E2%80%8D%F0%9F%91%A7.png",
	}
	check := func(t *testing.T, m *Shell, want []string) {
		t.Helper()
		if len(m.links.list) != len(want) {
			t.Fatalf("listed %q", listed(m))
		}
		keys(m, "g")
		for i, w := range want {
			if i > 0 {
				keys(m, "j")
			}
			if got := drawnAddress(m); got != w {
				t.Errorf("drawn %q, want %q", got, w)
			}
			step(m, time.Second)
			copies(t, keys(m, "enter"), w)
			copies(t, keys(m, "y"), w)
		}
	}
	m := linksOn(t, Options{}, 100, 30, r)
	check(t, m, encoded)
	feed(m, unicodeMode)
	check(t, m, encoded)
	keys(m, "q", "o") // opened again, with the mode
	check(t, m, sent)

	// The 100 KiB limit is on the encoded string (B13).
	m = linksOn(t, Options{}, 100, 30, embedRec("", file("p.png", "/f/"+strings.Repeat(flag, 5000))))
	silent(t, keys(m, "y"))
	if noteText(m) != "too large to copy; select it here" {
		t.Errorf("long: note %q", noteText(m))
	}
}

// B16 over random text: what is listed without mode 2027 is drawn with no
// stand-in, is safe text, and decodes to what was sent.
func TestLinksEncodedProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	parts := []string{"a", "#", "\u00e9", "e\u0301", "\u6f22", "\U0001F642", "\U0001F1FA\U0001F1F8", "\U0001F1FA", "\u2764\ufe0f",
		"\U0001F468\u200d\U0001F469", "\u200d", "\u200b", "\u2060", "1\ufe0f\u20e3", "\U0001F3FD", "\U0001F44D\U0001F3FD", "\u1100\u1161", "\u0e33",
		"\u0915\u094d\u0937", "\ufe0f", "\u20e3", "\U0001F3F4\U000E0067\U000E007F", "\u0301", "\u00ad", "\ufffd"}
	m := &Shell{}
	changed := 0
	for range 20000 {
		raw := "x:"
		for range 1 + r.IntN(8) {
			if r.IntN(3) == 0 {
				raw += string(rune(0xa0 + r.IntN(0x20000)))
			} else {
				raw += parts[r.IntN(len(parts))]
			}
		}
		sent := sanitize.URL(raw).Text()
		got := m.addressOf(sanitize.URL(raw))
		if got != sent {
			changed++
		}
		if back, err := url.PathUnescape(got.String()); err != nil || back != sent.String() {
			t.Fatalf("%q: %q decodes to %q (%v), want %q", raw, got, back, err, sent)
		}
		if drawn := (line{sp(got, stPlain)}).styled(true, false); drawn != got.String() {
			t.Fatalf("%q: %q is drawn %q", raw, got, drawn)
		}
	}
	if changed < 1000 {
		t.Errorf("only %d encoded", changed)
	}
}

// C12 (B11, B13).
func TestLinksEnter(t *testing.T) {
	r := mdRec("https://a.example/")
	b := &browser{}
	m := linksOn(t, Options{Browser: b.option()}, 100, 30, r)
	copies(t, keys(m, "enter"), "https://a.example/")
	if !slices.Equal(b.got, []string{"https://a.example/"}) || noteText(m) != "copied, and opened in a browser" || m.top() != modeView {
		t.Errorf("got %q, note %q", b.got, noteText(m))
	}
	copies(t, keys(m, "y"), "https://a.example/")
	if len(b.got) != 1 || noteText(m) != "copied — if nothing was copied, select it here" {
		t.Errorf("y: got %q, note %q", b.got, noteText(m))
	}

	// One right after an escape sequence is opened like any other, though the
	// pane draws it as plain text (B4).
	b = &browser{}
	m = linksOn(t, Options{Browser: b.option()}, 100, 30, mdRec("see \x1b[1mhttps://e.example/x"))
	copies(t, keys(m, "enter"), "https://e.example/x")
	if !slices.Equal(b.got, []string{"https://e.example/x"}) {
		t.Errorf("after an escape: opened %q", b.got)
	}

	m = linksOn(t, Options{}, 100, 30, r)
	copies(t, keys(m, "enter"), "https://a.example/")
	if noteText(m) != "copied — if nothing was copied, select it here" {
		t.Errorf("no browser: note %q", noteText(m))
	}

	b = &browser{err: errors.New("none")}
	m = linksOn(t, Options{Browser: b.option()}, 100, 30, r)
	copies(t, keys(m, "enter"), "https://a.example/")
	if noteText(m) != "copied; could not start a browser" || m.notice.st != stWarn {
		t.Errorf("failed: note %q", noteText(m))
	}
}

// onlyCopied fails unless the hint on r's first link offers a copy only,
// and Enter copies it and starts no browser, though there is one.
func onlyCopied(t *testing.T, r rec) {
	t.Helper()
	b := &browser{}
	m := linksOn(t, Options{Browser: b.option()}, 100, 30, r)
	text := m.links.list[0].link.Text().String()
	if bar := lastRow(m); !strings.Contains(bar, "Enter copy") || strings.Contains(bar, "Enter open") {
		t.Errorf("%q: %q", text, bar)
	}
	copies(t, keys(m, "enter"), text)
	if len(b.got) != 0 {
		t.Errorf("%q: opened %q", text, b.got)
	}
}

// C13 (B11): what is no web address, and a suspicious link.
func TestLinksOnlyCopied(t *testing.T) {
	for _, dest := range []string{
		"https://chat.example@evil.example/", "javascript:alert(1)", "file:///etc/passwd", "ftp://f.example/x",
		"apron:?server=x&room=1", "--flag", "../relative", "relative/path",
	} {
		onlyCopied(t, mdRec("[l](<"+dest+">)"))
	}
}

// N193 (C13, B12; A.4): an http or https address on the Apron links' host
// that is not written as in A.4, or holds a token, is only copied; one on
// another host opens. The spec's form is followed
// (TestN193_OnlyTheSpecFormIsFollowed).
func TestN193_AnyAddressOnTheApronHostIsOnlyCopied(t *testing.T) {
	for _, dest := range []string{
		"https://LINK.APRON.CHAT/#token=abc", "https://link.apron.chat:443/#room=1", "http://link.apron.chat/#x",
		"https://link.apron.chat./#token=abc", "https://link.apron.chat/path?q=1#token=abc",
	} {
		onlyCopied(t, mdRec("[l](<"+dest+">)"))
	}
	for _, dest := range []string{"https://apron.chat/#room=1", "https://link.apron.chat.example/#x", "https://xlink.apron.chat/"} {
		b := &browser{}
		m := linksOn(t, Options{Browser: b.option()}, 100, 30, mdRec("[l](<"+dest+">)"))
		copies(t, keys(m, "enter"), dest)
		if !slices.Equal(b.got, []string{dest}) {
			t.Errorf("%q: opened %q", dest, b.got)
		}
	}
}

// N194 (B5; §4.8.4): an upload's url is listed whatever its origin; a
// relative one is no web link and is only copied. TestLinksNone has the
// ones that count as pending.
func TestN194_UploadAddressListedAsSent(t *testing.T) {
	b := &browser{}
	m := linksOn(t, Options{Browser: b.option()}, 100, 30, embedRec("",
		file("a.png", "https://elsewhere.example/a"), file("b.png", "/f/abc")))
	if got := listed(m); !slices.Equal(got, []string{"https://elsewhere.example/a (a.png)", "/f/abc (b.png)"}) {
		t.Errorf("got %q", got)
	}
	screen := plainScreen(m)
	for _, w := range []string{"elsewhere.example · a.png", "not a web link · b.png"} {
		if !strings.Contains(screen, w) {
			t.Errorf("no %q:\n%s", w, screen)
		}
	}
	copies(t, keys(m, "enter"), "https://elsewhere.example/a")
	if !slices.Equal(b.got, []string{"https://elsewhere.example/a"}) {
		t.Errorf("opened %q", b.got)
	}
	onlyCopied(t, embedRec("", file("b.png", "/f/abc")))
}

// C14 (B11): a held Enter opens one page.
func TestLinksHeldEnter(t *testing.T) {
	b := &browser{}
	m := linksOn(t, Options{Browser: b.option()}, 100, 30, mdRec("https://a.example/ https://b.example/"))
	copies(t, keys(m, "enter"), "https://a.example/")
	for range 4 {
		step(m, 100*time.Millisecond)
		silent(t, keys(m, "enter"))
		if noteText(m) != "copied, and opened in a browser" {
			t.Errorf("note %q", noteText(m))
		}
	}
	if len(b.got) != 1 {
		t.Fatalf("opened %q", b.got)
	}
	// The first repeat of a slow keyboard, and the last moment.
	for _, d := range []time.Duration{660, 999} {
		step(m, d*time.Millisecond)
		silent(t, keys(m, "enter"))
	}
	if len(b.got) != 1 {
		t.Fatalf("opened %q", b.got)
	}
	step(m, time.Second)
	copies(t, keys(m, "enter"), "https://a.example/")
	keys(m, "j")
	copies(t, keys(m, "enter"), "https://b.example/")
	if len(b.got) != 3 {
		t.Errorf("opened %q", b.got)
	}
}

// C16 (B13; V-S-7): 100 KiB is copied, one byte more neither copied nor
// opened.
func TestLinksLimit(t *testing.T) {
	const head = "https://a.example/"
	for over, n := range map[bool]int{false: 100 << 10, true: 100<<10 + 1} {
		address := head + strings.Repeat("p", n-len(head))
		b := &browser{}
		m := linksOn(t, Options{Browser: b.option()}, 100, 30, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: address})
		for _, k := range []string{"enter", "y"} {
			step(m, time.Second)
			cmd := keys(m, k)
			if !over {
				copies(t, cmd, address)
				continue
			}
			silent(t, cmd)
			if noteText(m) != "too large to copy; select it here" || m.notice.st != stWarn {
				t.Errorf("%s: note %q", k, noteText(m))
			}
		}
		if over != (len(b.got) == 0) {
			t.Errorf("over %v: opened %d", over, len(b.got))
		}
	}
}

// C17 (B13).
func TestLinksNoteFits(t *testing.T) {
	for w, want := range map[int]string{100: "copied — if nothing was copied, select it here", 44: "copied — no paste? select it"} {
		m := linksOn(t, Options{}, w, 30, mdRec("https://a.example/"))
		keys(m, "y")
		got := strings.TrimSpace(strings.TrimPrefix(barText(m, w), " VIEW "))
		if got != want && !strings.HasPrefix(got, want+"  ") {
			t.Errorf("%d columns: %q", w, got)
		}
	}
}

// C18 (B9): the list stays as it was.
func TestLinksListFixed(t *testing.T) {
	r := mdRec("https://first.example/")
	m := linksOn(t, Options{}, 100, 30, r)
	check := func(what string) {
		t.Helper()
		screen := plainScreen(m)
		if m.top() != modeView || !strings.Contains(screen, "https://first.example/") || strings.Contains(screen, "second.example") {
			t.Fatalf("%s:\n%s", what, screen)
		}
		copies(t, keys(m, "enter"), "https://first.example/")
		step(m, time.Second)
	}
	r.log, r.text = at(4, 14, 40), "https://second.example/"
	feed(m, replyView(m, r))
	check("edited")
	r.log, r.extra = at(4, 14, 41), map[string]any{"deleted": true}
	feed(m, replyView(m, r))
	check("deleted")
	m.goTo(roomRef{0, "random"})
	check("room changed")
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}, serverMsg{0, client.RoomList{Listed: true}})
	check("signed out")
}

// C19 (B10).
func TestLinksKeys(t *testing.T) {
	r := mdRec("https://a.example/ https://b.example/ https://c.example/")
	m := linksOn(t, Options{}, 100, 30, r)
	sel := func(k string, want int) {
		t.Helper()
		keys(m, k)
		if m.links.sel != want || m.top() != modeView {
			t.Errorf("%q: selected %d, mode %v", k, m.links.sel, m.top())
		}
	}
	sel("k", 0)
	sel("j", 1)
	sel("down", 2)
	sel("j", 2)
	sel("up", 1)
	sel("g", 0)
	sel("G", 2)
	for _, k := range []string{"v", "x", "i", "?", ",", "1", "tab", "ctrl+k", "ctrl+n", "ctrl+y", "f1", "f3", "ctrl+r"} {
		silent(t, keys(m, k))
		sel(k, 2)
		if m.top() != modeView || m.links == nil || m.mouseOff {
			t.Fatalf("%q: %v", k, m.top())
		}
	}
	silent(t, feed(m, tea.PasteMsg{Content: "q"}))
	if m.top() != modeView || len(m.draft) != 0 || m.asking() {
		t.Errorf("paste: mode %v, draft %q", m.top(), string(m.draft))
	}
	keys(m, "enter", "y")
	if m.top() != modeView {
		t.Error("closed by Enter or y")
	}
	for _, k := range []string{"esc", "q", "o"} {
		m := linksOn(t, Options{}, 100, 30, r)
		at := m.pv.sel
		keys(m, k)
		if m.top() != modeSelection || m.pv.sel != at {
			t.Errorf("%q: mode %v", k, m.top())
		}
		// `v` then opens the message, not the list.
		keys(m, "v")
		if m.links != nil || !strings.Contains(plainScreen(m), "Bob") {
			t.Errorf("v after %q:\n%s", k, plainScreen(m))
		}
	}
	// Return where it sends \n.
	m = linksOn(t, Options{ReturnLF: true}, 100, 30, r)
	copies(t, keys(m, "ctrl+j"), "https://a.example/")
	m = linksOn(t, Options{}, 100, 30, r)
	silent(t, keys(m, "ctrl+j"))
}

// C20 (B10): after any key or resize a row of the selected link is in
// view; after j, k, g or G all of it, or its host line at the top.
func TestLinksSelectionProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	ks := []string{"j", "k", "g", "G", "space", "pgdown", "b", "pgup"}
	for trial := range 150 {
		var text []string
		for i := range 1 + rng.IntN(12) {
			n := rng.IntN(60)
			if rng.IntN(6) == 0 {
				n = 200 + rng.IntN(600)
			}
			text = append(text, fmt.Sprintf("https://h%d.example/%s", i, strings.Repeat("$", n%3)+strings.Repeat("p", n)))
		}
		m := linksOn(t, Options{}, 30+rng.IntN(70), 4+rng.IntN(20), rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: strings.Join(text, " ")})
		for step := range 60 {
			k := "resize"
			if rng.IntN(7) == 0 {
				feed(m, tea.WindowSizeMsg{Width: 30 + rng.IntN(70), Height: 4 + rng.IntN(20)})
			} else {
				k = ks[rng.IntN(len(ks))]
				keys(m, k)
			}
			plainScreen(m)
			s, page := m.links, m.linkPage()
			from, to := s.starts[s.sel], s.ends[s.sel]
			fail := from >= s.top+page || to <= s.top
			if k == "j" || k == "k" || k == "g" || k == "G" || k == "resize" {
				if to-from > page {
					fail = fail || s.top != from
				} else {
					fail = fail || from < s.top || to > s.top+page
				}
			}
			if fail {
				t.Fatalf("trial %d step %d %q: link %d rows %d-%d, top %d, page %d", trial, step, k, s.sel, from, to, s.top, page)
			}
		}
	}
}

// C21 (B14).
func TestLinksMode(t *testing.T) {
	b := &browser{}
	r := mdRec("https://a.example/ [m](mailto:a@b.example)")
	m := linksOn(t, Options{Browser: b.option()}, 100, 30, r)
	if m.View().MouseMode != tea.MouseModeNone || m.inView() {
		t.Errorf("mouse %v, in view %v", m.View().MouseMode, m.inView())
	}
	if bar := barText(m, 100); !strings.HasPrefix(bar, " VIEW ") || !strings.Contains(bar, "Enter open · y copy · q close") {
		t.Errorf("status %q", bar)
	}
	keys(m, "j")
	if bar := barText(m, 100); !strings.Contains(bar, "Enter copy · q close") || strings.Contains(bar, "Enter open") {
		t.Errorf("status %q", bar)
	}
	m = linksOn(t, Options{}, 100, 30, r)
	if bar := barText(m, 100); !strings.Contains(bar, "Enter copy · q close") || strings.Contains(bar, "Enter open") {
		t.Errorf("no browser: status %q", bar)
	}
	m = linksOn(t, Options{Browser: b.option()}, 44, 30, r)
	if bar := barText(m, 44); !strings.Contains(bar, "q close") || strings.Contains(bar, "Enter") {
		t.Errorf("narrow: status %q", bar)
	}
}

// C22: the text is searched and laid out once; a draw or a key converts no
// more rows than the screen has.
func TestLinksWork(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 256<<10; i++ {
		fmt.Fprintf(&b, "http://h%d.io ", i)
	}
	m := linksOn(t, Options{}, 100, 30, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: b.String()})
	if len(m.links.list) < 10000 {
		t.Fatalf("%d links", len(m.links.list))
	}
	plainScreen(m)
	for _, k := range []string{"j", "G", "k", "b", "space", "g"} {
		before := m.linkDrawn
		keys(m, k)
		plainScreen(m)
		if n := m.linkDrawn - before; n > 29 {
			t.Errorf("%q: %d rows", k, n)
		}
	}
	if m.linkSearches != 1 || m.linkLayouts != 1 {
		t.Errorf("searched %d, laid out %d", m.linkSearches, m.linkLayouts)
	}
}

// C23 (S-M11, B6).
func TestLinksHostile(t *testing.T) {
	var f struct {
		Text string `json:"text"`
	}
	if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(hostile.All)+`"}`), &f); err != nil {
		t.Fatal(err)
	}
	// A marker ends each hostile string that the view draws.
	marks := []string{"1MARK", "2MARK", "3MARK", "4MARK", "5MARK", "6MARK", "7MARK"}
	view := func(h string, w int) *Shell {
		d := strings.ReplaceAll(h, "\r", "") // a line end, which would end the link
		r := embedRec(h+" https://a.example/"+h+" [l](<https://d.example/"+d+"1MARK>) [n](<x:"+d+"2MARK>) [s](<https://u@s.example/"+d+"3MARK>)",
			file(h+"4MARK", "https://f.example/"+h+"5MARK"), file("u"+h+"6MARK", h+"7MARK"))
		return linksOn(t, Options{}, w, 60, r)
	}
	// The styles the view draws itself, from plain text in the same places.
	allowed := hostile.Styles("")
	for _, w := range []int{100, 30} {
		m := view("p", w)
		for range len(m.links.list) {
			for sgr := range hostile.Styles(m.View().Content) {
				allowed[sgr] = true
			}
			keys(m, "j")
		}
	}
	for name, h := range map[string]string{"raw": hostile.All, "frame": f.Text} {
		for _, w := range []int{100, 30} {
			m := view(h, w)
			if len(m.links.list) != 5 {
				t.Errorf("%s: listed %q", name, listed(m))
			}
			for range len(m.links.list) {
				hostile.Check(t, name, m.View().Content, allowed)
				for _, mark := range marks {
					if screen := plainScreen(m); !strings.Contains(screen, mark) {
						t.Errorf("%s, %d columns: no %s:\n%s", name, w, mark, screen)
					}
				}
				got, ok := payloadOf(t, keys(m, "y"))
				if !ok || got == "" {
					t.Fatalf("%s: copied %q", name, got)
				}
				hostile.Check(t, name, got, nil)
				keys(m, "j")
			}
		}
	}
}

// C24 (B15): the help lists `o` for any server; the selection hint has
// none.
func TestLinksHelpAndHint(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	m.servers[0].caps = nil
	found := false
	for _, l := range m.helpRows(80) {
		found = found || strings.Contains(l.styled(true, true), "List the links")
	}
	if !found {
		t.Error("the help lacks List the links")
	}
	keys(m, "up")
	if bar := lastRow(m); strings.Contains(bar, "o link") || strings.Contains(bar, " o ") {
		t.Errorf("status %q", bar)
	}
}

// Where the terminal sends Return as \r\n, the \n is the same press
// (docs/DESIGN.md §8.3): it keeps the notice that the Enter set, in the
// links view and in the input, with keyboard enhancements or without. A
// Ctrl+J a moment later is a key of its own, and clears it.
func TestCRLFKeepsNotice(t *testing.T) {
	for _, enhanced := range []bool{false, true} {
		b := &browser{}
		view := linksOn(t, Options{Browser: b.option()}, 100, 30, mdRec("https://a.example/"))
		input, _ := inputShell(Options{}, 100, 30)
		keys(input, typed("/set return maybe")...)
		for name, m := range map[string]*Shell{"links view": view, "input": input} {
			if enhanced {
				feed(m, tea.KeyboardEnhancementsMsg{Flags: 1})
			}
			keys(m, "enter")
			said, was := noteText(m), m.notice
			if said == "" || m == view && said != "copied, and opened in a browser" {
				t.Fatalf("%s: Enter said %q", name, said)
			}
			silent(t, keys(m, "ctrl+j"))
			if noteText(m) != said {
				t.Errorf("%s, enhanced %v: after the \\n of \\r\\n the note is %q, want %q", name, enhanced, noteText(m), said)
			}
			step(m, time.Second)
			keys(m, "ctrl+j")
			if m.notice == was { // in the input it may run the line again, and say so anew
				t.Errorf("%s, enhanced %v: a later Ctrl+J left %q", name, enhanced, noteText(m))
			}
		}
		if len(b.got) != 1 {
			t.Errorf("opened %q", b.got)
		}
	}
}
