package render

import (
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// drawnIs checks what in is drawn as, in one line, in the pane.
func drawnIs(t *testing.T, m Message, want string) []Line {
	t.Helper()
	got := Body(m, Options{Width: 300})
	if s := linesText(got); s != "▏ "+want+"\n" {
		t.Errorf("%q, markdown %v: drew %q, want %q", m.Text, m.Markdown, s, want)
	}
	return got
}

// TestURLHostClosing: what follows the last letter of a host in running text
// is not part of it, and stays as written, where the host is only shown; one
// inside a host is (fix-unopenable-url-host, F4, C14).
func TestURLHostClosing(t *testing.T) {
	for in, want := range map[string]string{
		// ASCII hosts: nothing changes.
		"\x1b[1m\u201chttps://example.com\u201d\x1b[m": "␛\u201chttps://example.com\u201d␛",
		"https://example.com\u2026\x1b[m":              "https://example.com\u2026␛",
		"https://example.com\u3002\x1b[m":              "https://example.com\u3002␛",
		"https://example.com:80\u201d\x1b[m":           "https://example.com:80\u201d␛",
		"https://example.com\u201d.\x1b[m":             "https://example.com\u201d.␛",
		"www.example.com\u201d\x1b[m":                  "www.example.com\u201d␛",
		"ftp://example.com\u201d z":                    "ftp://example.com\u201d z",
		"wss://example.com\u2026 z":                    "wss://example.com\u2026 z",
		"\"wss://a.example\"\u8fde z":                  "\"wss://a.example\"\u8fde z",
		// A host IDNA would split, by its closing colon or question mark.
		"see https://example.com\uff1a z": "see https://example.com\uff1a z",
		// Look-alike hosts.
		"ftp://ex\u0430mple.com\u201d z":            "ftp://xn--exmple-4nf.com\u201d z",
		"(wss://b\u0430nk.\u0440\u0444) z":          "(wss://xn--bnk-6cd.xn--p1ai) z",
		"https://ex\u0430mple.com\u2026:80\x1b[m z": "https://xn--exmple-4nf.com\u2026:80␛ z",
	} {
		for _, md := range []bool{false, true} {
			drawnIs(t, Message{Text: in, Markdown: md}, want)
		}
	}
	// Inside a host it is part of it.
	got := linesText(Body(Message{Text: "https://ex\u0430mple\u2014see\x1b[m"}, Options{Width: 300}))
	if !strings.HasPrefix(got, "▏ https://xn--") || strings.ContainsAny(got, "\u2014\u0430") {
		t.Errorf("drew %q", got)
	}
}

// TestURLRunStays: in running text, what only looks like F6's forms, and what
// was found as a URL or not before, stays (fix-unopenable-url-host, F8, C12,
// C18).
func TestURLRunStays(t *testing.T) {
	const evil = "ex\u0430mple.com"
	for _, tc := range []struct {
		in, want string
		links    []string
	}{
		{in: "a // \u00e9 b"},
		{in: "a: // \u00e9 b"},
		{in: "see https:/" + evil + "/ z"},
		{in: "see https:// " + evil + "/ z"},
		{in: "see //" + evil + "/ z"},
		{in: "see " + evil + "/ z"},
		{in: "see file:///\u00e9/x z"},
		{in: "me@www." + evil + " z"},
		{in: "me@WWW." + evil + " z"},
		{in: "see apron:?server=wss://" + evil + "/ws&room=ops z"},
		{in: "see Apron:?server=https://" + evil + "/\x1b[m z", want: "see Apron:?server=https://" + evil + "/␛ z"},
		{in: "https://link.apron.chat/#server=wss://" + evil + "/\x1b[m z", want: "https://link.apron.chat/#server=wss://" + evil + "/␛ z"},
		{"git+https://b\u0430nk.example/ z", "git+https://xn--bnk-6cd.example/ z", []string{"https://xn--bnk-6cd.example/"}},
		// Not after an apron link, nor in a word that only ends as one.
		{in: "apron:?room=a wss://" + evil + "/ z", want: "apron:?room=a wss://xn--exmple-4nf.com/ z"},
		{in: "xapron:?server=wss://" + evil + "/ z", want: "xapron:?server=wss://xn--exmple-4nf.com/ z"},
	} {
		if tc.want == "" {
			tc.want = tc.in
		}
		for _, md := range []bool{false, true} {
			m := Message{Text: tc.in, Markdown: md}
			drawnIs(t, m, tc.want)
			if got := linkTexts(m); !slices.Equal(got, tc.links) {
				t.Errorf("%q, markdown %v: listed %q, want %q", tc.in, md, got, tc.links)
			}
		}
	}
}

// TestURLRunRemoved: a character that sanitizing removes hides no host after
// a "://" that the reader sees, and shows after the host in the v view
// (fix-unopenable-url-host, F3, F8).
func TestURLRunRemoved(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	for in, want := range map[string][2]string{
		"see https:\u202e//" + evil + "/ z":  {"see https://" + safe + "/ z", "see https:⟨U+202E⟩//" + safe + "/ z"},
		"see wss://\u202e" + evil + ":21/ z": {"see wss://" + safe + ":21/ z", "see wss://" + safe + "⟨U+202E⟩:21/ z"},
		"see wss:/\u200b/" + evil + "/ z":    {"see wss:/\u200b/" + safe + "/ z", "see wss:/\u200b/" + safe + "/ z"},
		"see wss://" + evil + "\u202e:2\u200e1 z": {
			"see wss://" + safe + ":21 z", "see wss://" + safe + "⟨U+202E⟩:2⟨U+200E⟩1 z",
		},
		"see wss://\u00e9\u202e@" + evil + "/ z": {"see wss://xn--9ca@" + safe + "/ z", "see wss://xn--9ca⟨U+202E⟩@" + safe + "/ z"},
		"see ftp://\u00e9\u202e:x@" + evil + "/ z": {
			"see ftp://xn--9ca:x@" + safe + "/ z", "see ftp://xn--9ca⟨U+202E⟩:x@" + safe + "/ z",
		},
		"see wss://a\u202e.example/\u00e9 z": {"see wss://a.example/\u00e9 z", "see wss://a⟨U+202E⟩.example/\u00e9 z"},
		"see wss://ex\x1b[m\u0430mple z":     {"see wss://ex␛\u0430mple z", "see wss://ex⟨ESC⟩[m\u0430mple z"},
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: in, Markdown: md}
			drawnIs(t, m, want[0])
			if got := linesText(Body(m, Options{Width: 300, Placeholders: true})); got != "▏ "+want[1]+"\n" {
				t.Errorf("%q, markdown %v: view %q, want %q", in, md, got, want[1])
			}
		}
	}
}

// TestURLHostMentionAlike: a mention that runs into a changed host loses its
// look-alike mark with its style, by its Info and as an unlisted token; one
// beside it keeps it (fix-unopenable-url-host, F4, C16).
func TestURLHostMentionAlike(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	for name, men := range map[string]*Mentions{
		"by its ID":   {IDs: []string{"ex"}, Info: func(string) MentionInfo { return MentionInfo{Alike: true} }},
		"by its mark": {Alike: func(id string) bool { return id == "ex" }},
	} {
		for in, want := range map[string]string{
			"ftp://@" + evil + "/\x1b[m":     "ftp://@" + safe + "/␛",
			"wss://@" + evil + "/ z":         "wss://@" + safe + "/ z",
			"@ex ftp://@" + evil + "/\x1b[m": "[≈] @ex ftp://@" + safe + "/␛",
			"wss://@" + evil + "/@ex z":      "wss://@" + safe + "/[≈] @ex z",
		} {
			got := Body(Message{Text: in, Mentions: men}, Options{Width: 300})
			if s := linesText(got); s != "▏ "+want+"\n" {
				t.Errorf("%s: %q: drew %q, want %q", name, in, s, want)
			}
		}
	}
}

// TestURLHostMentionKept: a mention whose ID holds a URL with an ASCII host
// keeps its style and name before an escape, though its path is not ASCII or
// a later host changes (fix-unopenable-url-host, F4, C16).
func TestURLHostMentionKept(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	men := &Mentions{
		IDs:  []string{"https://id.example/\u00e9", "ftp://a.example/"},
		Info: func(string) MentionInfo { return MentionInfo{Name: sanitize.Ident("N")} },
	}
	for in, want := range map[string]string{
		"@https://id.example/\u00e9\x1b[m z":           "@https://id.example/\u00e9 (N)␛ z",
		"@ftp://a.example/?u=ftp://" + evil + "\x1b[m": "@ftp://a.example/ (N)?u=ftp://" + safe + "␛",
	} {
		if got := drawnIs(t, Message{Text: in, Mentions: men}, want); !hasAttr(got, attrMention) {
			t.Errorf("%q: no mention style", in)
		}
	}
}

// TestURLHostLabelKeepsOpening: a link whose label is a URL that opens, to a
// destination that is only text and shows the same, is drawn once, and the
// one that opens is listed (fix-unopenable-url-host, F5, C15).
func TestURLHostLabelKeepsOpening(t *testing.T) {
	const bank, apron = "https://xn--bnk-6cd.example/", "https://link.apron.chat/#room=ops"
	for in, want := range map[string]string{
		"[https://b\u0430nk.example/](https://b\u0430nk.example/&#7;)":     bank,
		"[https://a.example/](https://a.example/&#7;)":                     "https://a.example/",
		"[" + apron + "](&#27;[31mhttps://\uff4cink.apron.chat/#room=ops)": apron,
	} {
		m := Message{Text: in, Markdown: true}
		drawnIs(t, m, want)
		if got := Links(m); len(got) != 1 || got[0].Text().String() != want || !got[0].CanOpen() {
			t.Errorf("%q: listed %+v", in, got)
		}
	}
	// Two in running text: the one that opens, in either order.
	for _, in := range []string{"[x](&#27;[31mhttps://a.example/) https://a.example/", "https://a.example/ [x](&#27;[31mhttps://a.example/)"} {
		if got := Links(Message{Text: in, Markdown: true}); len(got) != 1 || !got[0].CanOpen() {
			t.Errorf("%q: listed %+v", in, got)
		}
	}
}

// TestURLHostLabelIsDestinationForms: a link whose label is its destination
// is drawn once, wherever the escape stands (fix-unopenable-url-host, F5,
// C15).
func TestURLHostLabelIsDestinationForms(t *testing.T) {
	for _, u := range []string{
		"https://ex\u0430mple.com&#27;[m", "https://ex\u0430mple.com&#27;[m/x", "https://ex\u0430mple.com/&#27;[m",
		"ftp://ex\u0430mple.com&#27;[m", "ftp://ex\u0430mple.com\u201d",
	} {
		for _, ph := range []bool{false, true} {
			got := linesText(Body(Message{Text: "[" + u + "](" + u + ")", Markdown: true}, Options{Width: 300, Placeholders: ph}))
			if strings.Count(got, "xn--exmple-4nf.") != 1 || strings.Contains(got, "\u0430") {
				t.Errorf("%q, placeholders %v: drew %q", u, ph, got)
			}
		}
	}
}

// TestURLHostViewKeepsForms: the view's kept text is the pane's for each form
// that names a host, as a destination and in text, also with a port and
// characters removed from the host and from the userinfo
// (fix-unopenable-url-host, F3, C5).
func TestURLHostViewKeepsForms(t *testing.T) {
	const evil = "ex\u0430mple.com"
	for _, u := range []string{
		"https:///" + evil + "/", "https:/" + evil + "/", "https:" + evil + "/", `https:\\` + evil + "/", "//" + evil + "/",
		`\\` + evil + "/", "www." + evil, "WWW." + evil + "/\u00e9", "https:\u200b//" + evil + "/", "https:/\u200b/" + evil + "/",
		"https:// " + evil + "/", "ftp://a.example/,https://" + evil + "/", "ftp://" + evil + "/,https://" + evil + "/",
		"?https://" + evil + "/", "x:#https://" + evil + "/", "ftp://a.example/?u=https://" + evil + "/",
		"ftp://" + evil + "@evil.example/", "https://" + evil + ":x@evil.example/",
		"ftp://\u0430\u202e\u0301:\u200ex@\u202e" + evil + "\u200f:2\u200e1/\u202e\u00e9",
	} {
		dest := strings.ReplaceAll(u, `\`, `\\`)
		for _, m := range []Message{{Text: "[a](<" + dest + ">)", Markdown: true}, {Text: "[a](<&#27;[m" + dest + ">)", Markdown: true}, {Text: "see " + u + " z"}, {Text: u + "\x1b[m z"}} {
			pane := linesText(Body(m, Options{Width: 300}))
			var kept strings.Builder
			for _, l := range Body(m, Options{Width: 300, Placeholders: true}) {
				for _, s := range l.spans {
					if s.attr&attrShown == 0 {
						kept.WriteString(s.text)
					}
				}
				kept.WriteString("\n")
			}
			if strings.ReplaceAll(pane, escMark, "") != strings.ReplaceAll(kept.String(), escMark, "") {
				t.Errorf("%q: pane %q, view keeps %q", m.Text, pane, kept.String())
			}
			if m.Markdown && strings.Contains(pane, "\u0430") {
				t.Errorf("%q: drew %q", m.Text, pane)
			}
		}
	}
	const port = "[a](ftp://\u0430\u202e:\u200ex@\u202e" + evil + "\u200f:2\u200e1/)"
	const want = "a <ftp://xn--80a⟨U+202E⟩:⟨U+200E⟩x@xn--exmple-4nf.com⟨U+202E⟩⟨U+200F⟩:2⟨U+200E⟩1/>"
	if got := linesText(Body(Message{Text: port, Markdown: true}, Options{Width: 300, Placeholders: true})); got != "▏ "+want+"\n" {
		t.Errorf("drew %q, want %q", got, want)
	}
}

// TestURLSchemeCapitals: a scheme in capitals starts a URL where a small one
// does: after the marks linkify takes one after, with what is markdown inside
// it left alone, in code, and with no mention inside it
// (fix-unopenable-url-host, F8, C17).
func TestURLSchemeCapitals(t *testing.T) {
	for in, want := range map[string]string{
		"*Https://A.example/x*":         "https://a.example/x",
		"_HTTPS://A.example/x_":         "https://a.example/x",
		"(HTTP://A.example/x)":          "http://a.example/x",
		"HTTPS://A.example/_x_/*y*/z":   "https://a.example/_x_/*y*/z",
		"`HTTPS://A.example/x`":         "https://a.example/x",
		"```\nHttps://A.example/x\n```": "https://a.example/x",
		"FTP://A.example/_x_z":          "FTP://A.example/_x_z",
	} {
		m := Message{Text: in, Markdown: true}
		if got := linkTexts(m); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: listed %q, want %q", in, got, want)
		}
		if small := strings.NewReplacer("HTTP", "http", "Http", "http", "FTP", "ftp", "S:", "s:").Replace(in); !strings.EqualFold(
			linesText(Body(m, Options{Width: 300})), linesText(Body(Message{Text: small, Markdown: true}, Options{Width: 300}))) {
			t.Errorf("%q is not drawn as %q", in, small)
		}
	}
	// ſ folds into s, but is no letter of a scheme.
	if got := linkTexts(Message{Text: "http\u017f://a.example/"}); len(got) != 0 {
		t.Errorf("listed %q", got)
	}
	got := Body(Message{Text: "HTTPS://a.example/@bob", Mentions: &Mentions{IDs: []string{"bob"}}}, Options{Width: 300})
	if hasAttr(got, attrMention) || !hasAttr(got, attrURL) {
		t.Errorf("drew %+v", got)
	}
}

// TestURLHostRunMemory: many hosts in running text, each after a "://" that
// starts no URL, take memory in proportion to the text. It does not bound the
// time (fix-unopenable-url-host, C10).
func TestURLHostRunMemory(t *testing.T) {
	for name, one := range map[string]string{
		"hosts apart":         "wss://ex\u0430mple.com/ ",
		"hosts in one":        "wss://ex\u0430mple.com/",
		"many :":              "\u0430:",
		"into an escape":      "ftp://\u0430/,ftp://\u0430/\x1b[m ",
		"apron link":          "apron:?server=wss://\u0430/ ",
		"no host after a ://": "://\u201d",
	} {
		bytes := func(n int) uint64 {
			s := "x://" + strings.Repeat(one, n)
			least := ^uint64(0)
			for range 3 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				textSpans(s, 0, Options{})
				runtime.ReadMemStats(&after)
				least = min(least, after.TotalAlloc-before.TotalAlloc)
			}
			return least
		}
		small, big := bytes(1000), bytes(4000)
		// The race detector makes sync.Pool drop items at random, so regexp
		// may allocate its memory again in all 3 tries: measure again.
		for i := 0; i < 5 && big > 6*small; i++ {
			big = min(big, bytes(4000))
		}
		if big > 6*small {
			t.Errorf("%s: %d bytes for 1000, %d for 4000", name, small, big)
		}
	}
}

// TestURLAfterCapitalWWW: a "www." in capitals takes no URL that follows it
// with no white space between: that one is listed and opens as after any text
// (fix-unopenable-url-host, F8).
func TestURLAfterCapitalWWW(t *testing.T) {
	const evil, safe = "ex\u0430mple.com", "xn--exmple-4nf.com"
	for in, want := range map[string]string{
		"WWW.EXAMPLE.COM\uff0chttps://chat.example/a":   "WWW.EXAMPLE.COM\uff0chttps://chat.example/a",
		"WWW.a.example,https://chat.example/a":          "WWW.a.example,https://chat.example/a",
		"me@WWW.a.example,https://chat.example/a":       "me@WWW.a.example,https://chat.example/a",
		"WWW." + evil + ",https://chat.example/a":       "WWW." + safe + ",https://chat.example/a",
		"(WWW." + evil + "\uff0cHttps://chat.example/a": "(WWW." + safe + "\uff0chttps://chat.example/a",
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: in, Markdown: md}
			got := drawnIs(t, m, want)
			if l := Links(m); len(l) != 1 || l[0].Text().String() != "https://chat.example/a" || !l[0].CanOpen() || !hasAttr(got, attrURL) {
				t.Errorf("%q, markdown %v: listed %+v, URL style %v", in, md, l, hasAttr(got, attrURL))
			}
		}
	}
}

// TestURLRunCarriageReturn: a carriage return ends a host in the view, where
// it shows, as in the pane, where it is a line end; it is not passed over
// before a host (fix-unopenable-url-host, F3).
func TestURLRunCarriageReturn(t *testing.T) {
	for _, tc := range []struct{ in, pane, view string }{
		{"wss://chat.example\r\u043f\u0440\u0438 z", "▏ wss://chat.example\n▏ \u043f\u0440\u0438 z\n", "▏ wss://chat.example⟨U+000D⟩\u043f\u0440\u0438 z\n"},
		{"wss://\rex\u0430mple.com z", "▏ wss://\n▏ ex\u0430mple.com z\n", "▏ wss://⟨U+000D⟩ex\u0430mple.com z\n"},
		{"wss:\r//ex\u0430mple.com z", "▏ wss:\n▏ //ex\u0430mple.com z\n", "▏ wss:⟨U+000D⟩//ex\u0430mple.com z\n"},
		{"x\rwww.\u0430.example z", "▏ x\n▏ http://www.xn--80a.example z\n", "▏ x⟨U+000D⟩http://www.xn--80a.example z\n"},
		{"x\rWWW.\u0430.example z", "▏ x\n▏ WWW.xn--80a.example z\n", "▏ x⟨U+000D⟩WWW.xn--80a.example z\n"},
		{"wss://\u0430.example\r\n\u0438 z", "▏ wss://xn--80a.example\n▏ \u0438 z\n", "▏ wss://xn--80a.example\n▏ \u0438 z\n"},
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: tc.in, Markdown: md}
			if got := linesText(Body(m, Options{Width: 300})); got != tc.pane {
				t.Errorf("%q, markdown %v: pane %q, want %q", tc.in, md, got, tc.pane)
			}
			if got := linesText(Body(m, Options{Width: 300, Placeholders: true})); got != tc.view {
				t.Errorf("%q, markdown %v: view %q, want %q", tc.in, md, got, tc.view)
			}
		}
	}
}

// TestURLRunReturnReference: a &#13; in markdown is no line end but a
// character that is removed, so it hides no host, as a &#7; does not: the pane
// shows the host in ASCII, and no URL that is cut there opens
// (fix-unopenable-url-host, F3, F4, F8).
func TestURLRunReturnReference(t *testing.T) {
	const safe = "xn--exmple-4nf.com"
	for in, want := range map[string][2]string{
		"see wss://ex&#13;\u0430mple.com/ z":            {"see wss://" + safe + "/ z", "see wss://" + safe + "⟨U+000D⟩/ z"},
		"see wss://&#13;ex\u0430mple.com/ z":            {"see wss://" + safe + "/ z", "see wss://" + safe + "⟨U+000D⟩/ z"},
		"https:&#13;//b\u0430nk.example z":              {"https://xn--bnk-6cd.example z", "https:⟨U+000D⟩//xn--bnk-6cd.example z"},
		"see WWW.ex&#13;\u0430mple.com/ z":              {"see WWW." + safe + "/ z", "see WWW." + safe + "⟨U+000D⟩/ z"},
		"\u201chttps://ex&#13;\u0430mple.com/ z":        {"\u201chttps://" + safe + "/ z", "\u201chttps://" + safe + "⟨U+000D⟩/ z"},
		"\u201chttps://ex&#13;\u0430mple.com/&#27;[m z": {"\u201chttps://" + safe + "/␛ z", "\u201chttps://" + safe + "⟨U+000D⟩/⟨ESC⟩[m z"},
		// Beside one: an ASCII host, a word before a www., a sequence with one.
		"see wss://a&#13;b.example/ z":                         {"see wss://ab.example/ z", "see wss://a⟨U+000D⟩b.example/ z"},
		"x&#13;www.\u0430.example z":                           {"xwww.\u0430.example z", "x⟨U+000D⟩www.\u0430.example z"},
		"&#27;]0;t&#13;&#7;b wss://\u0430&#13;/ z":             {"␛b wss://xn--80a/ z", ""},
		"[ftp://\u0430&#13;&#27;[m](ftp://\u0430&#13;&#27;[m)": {"ftp://xn--80a", ""},
	} {
		m := Message{Text: in, Markdown: true}
		drawnIs(t, m, want[0])
		if got := linesText(Body(m, Options{Width: 300, Placeholders: true})); want[1] != "" && got != "▏ "+want[1]+"\n" {
			t.Errorf("%q: view %q, want %q", in, got, want[1])
		}
		for _, l := range Links(m) {
			if l.CanOpen() {
				t.Errorf("%q: %q opens", in, l.Text())
			}
		}
	}
	// A reference and a raw \r, which is a line end in the pane.
	m := Message{Text: "wss://\u0430&#13;.example\r\u0438 z", Markdown: true}
	if got, want := linesText(Body(m, Options{Width: 300})), "▏ wss://xn--80a.example\n▏ \u0438 z\n"; got != want {
		t.Errorf("pane %q, want %q", got, want)
	}
	if got, want := linesText(Body(m, Options{Width: 300, Placeholders: true})), "▏ wss://xn--80a.example⟨U+000D⟩⟨U+000D⟩\u0438 z\n"; got != want {
		t.Errorf("view %q, want %q", got, want)
	}
}

// TestURLLinkifyCarriageReturn: a lone \r ends a URL that markdown finds in
// the view too, as it does in the pane (fix-unopenable-url-host, F3).
func TestURLLinkifyCarriageReturn(t *testing.T) {
	for in, want := range map[string][2]string{
		"https://chat.example\r\u043f\u0440\u0438 z": {"▏ https://chat.example\n▏ \u043f\u0440\u0438 z\n", "▏ https://chat.example⟨U+000D⟩\u043f\u0440\u0438 z\n"},
		"https://chat.example\rapron:?server=wss://\u00e9/": {
			"▏ https://chat.example\n▏ apron:?server=wss://\u00e9/\n", "▏ https://chat.example⟨U+000D⟩apron:?server=wss://\u00e9/\n",
		},
		"Https://A.example\rz":            {"▏ https://a.example\n▏ z\n", "▏ https://a.example⟨U+000D⟩z\n"},
		"www.\u0430.example\rz":           {"▏ http://www.xn--80a.example\n▏ z\n", "▏ http://www.xn--80a.example⟨U+000D⟩z\n"},
		"a\rb https://chat.example/x_y z": {"▏ a\n▏ b https://chat.example/x_y z\n", "▏ a⟨U+000D⟩b https://chat.example/x_y z\n"},
	} {
		m := Message{Text: in, Markdown: true}
		pane, view := Body(m, Options{Width: 300}), Body(m, Options{Width: 300, Placeholders: true})
		if got := linesText(pane); got != want[0] {
			t.Errorf("%q: pane %q, want %q", in, got, want[0])
		}
		if got := linesText(view); got != want[1] {
			t.Errorf("%q: view %q, want %q", in, got, want[1])
		}
		if !hasAttr(pane, attrURL) || !hasAttr(view, attrURL) {
			t.Errorf("%q: not in the URL style", in)
		}
	}
}

// TestURLHostEnd: an emoji at the end of a host in running text, with its
// marks, is not part of it; a character that reads as a letter is
// (fix-unopenable-url-host, F4).
func TestURLHostEnd(t *testing.T) {
	for _, tail := range []string{
		"\u2764\ufe0f", "\u2714\ufe0f", "\u2764\ufe0f\u2764\ufe0f", "1\ufe0f\u20e3", "\U0001F469\u200d\U0001F4BB",
		"\U0001F937\U0001F3FD\u200d\u2642\ufe0f", "\U0001F170\ufe0f", "\u2139\ufe0f", "\u2122", "\u2122\ufe0f", "\u2120", "\u201d\u0301", "\u2026\u201d", "\u3002",
	} {
		drawnIs(t, Message{Text: "wss://chat.example" + tail + " z"}, "wss://chat.example"+tail+" z")
		drawnIs(t, Message{Text: "ftp://files.example" + tail + " z"}, "ftp://files.example"+tail+" z")
		drawnIs(t, Message{Text: "wss://\u0430.example" + tail + " z"}, "wss://xn--80a.example"+tail+" z")
	}
	for in, want := range map[string]string{
		"wss://bank.co\u217f:443/ z":    "wss://bank.com:443/ z",
		"ftp://bank.on\u212e/ z":        "ftp://bank.xn--on-fru/ z",
		"wss://bank.\u2139/ z":          "wss://bank.i/ z", // no emoji without U+FE0F
		"wss://bank.co\u24dc/ z":        "wss://bank.com/ z",
		"wss://bank.come\u0301\ufe0f z": "wss://bank.xn--com-dma z",
	} {
		got := linesText(Body(Message{Text: in}, Options{Width: 300}))
		if got != "▏ "+want+"\n" {
			t.Errorf("%q: drew %q, want %q", in, got, want)
		}
	}
}

// TestURLFormFeed: a form feed in a URL is as any other control character: the
// URL is only text, its look-alike host in ASCII, where it was drawn joined
// and opened as another (fix-unopenable-url-host, F1).
func TestURLFormFeed(t *testing.T) {
	for in, want := range map[string]string{
		"see https://ex\f\u0430mple.com/ z": "see https://xn--exmple-4nf.com/ z",
		"see www.ex\f\u0430mple.com z":      "see http://www.xn--exmple-4nf.com z",
	} {
		for _, md := range []bool{false, true} {
			for _, c := range []string{"\f", "\a"} {
				m := Message{Text: strings.ReplaceAll(in, "\f", c), Markdown: md}
				drawnIs(t, m, want)
				if l := Links(m); len(l) != 1 || l[0].CanOpen() {
					t.Errorf("%q, markdown %v: listed %+v", m.Text, md, l)
				}
			}
		}
	}
}

// TestURLRunNoApron: what only ends as an Apron link starts is none, and names
// its hosts; one after a bracket or a quote is (fix-unopenable-url-host, F8).
func TestURLRunNoApron(t *testing.T) {
	for _, pre := range []string{"x-", "web+", "\u00e9", "x.", "x:", "/", "a\u0301"} {
		drawnIs(t, Message{Text: "see " + pre + "apron:?server=wss://\u0430.example/ z"}, "see "+pre+"apron:?server=wss://xn--80a.example/ z")
	}
	for _, pre := range []string{"", "(", "\"", "\u201c", "*"} {
		in := "see " + pre + "apron:?server=wss://\u0430.example/ z"
		drawnIs(t, Message{Text: in}, in)
	}
}

// TestURLLabelDrawnBesideMention: a mention right after a link that is drawn
// as its URL alone is read beside that URL, also when the label is written
// otherwise than it is drawn (fix-unopenable-url-host, F5).
func TestURLLabelDrawnBesideMention(t *testing.T) {
	men := &Mentions{IDs: []string{"bob"}}
	for in, want := range map[string]string{
		"[HTTPS://A.example](https://a.example)@bob":                      "https://a.example@bob",
		"[https://\u0430.example](https://xn--80a.example)@bob":           "https://xn--80a.example@bob",
		"[ftp://\u0430.example&#27;[m](ftp://xn--80a.example&#27;[m)@bob": "ftp://xn--80a.example@bob",
	} {
		if got := drawnIs(t, Message{Text: in, Markdown: true, Mentions: men}, want); hasAttr(got, attrMention) {
			t.Errorf("%q: @bob in the mention style", in)
		}
	}
	// A label that is not its URL: `<url>` comes before the mention.
	if got := drawnIs(t, Message{Text: "[HTTPS://A.example](https://b.example)@bob", Markdown: true, Mentions: men},
		"https://a.example <https://b.example>@bob"); !hasAttr(got, attrMention) {
		t.Error("no mention")
	}
}

// The finder of FuzzRunHosts, apart from sanitize.Hosts: a host in the pane's
// text, what follows its last letter or digit, its port, an Apron link.
var (
	runHost = regexp.MustCompile(`://[^/?#\\\s\p{Z}<>"'` + "`" + `␛]*`)
	runTail = regexp.MustCompile(`(?:[0-9]\p{M}*\x{20E3}\p{M}*|[ℹⓂ🅰🅱🅾🅿]\x{FE0F}\p{M}*|` +
		`[^\p{L}\p{M}\p{Nd}\p{Nl}\x{2100}-\x{211F}\x{2121}\x{2123}-\x{214F}\x{24B6}-\x{24E9}\x{1F130}-\x{1F149}\x{1F150}-\x{1F169}\x{1F170}-\x{1F189}]\p{M}*)*$`)
	runPort  = regexp.MustCompile(`:[0-9]*$`)
	runNext  = regexp.MustCompile(`\b(?:[hH][tT][tT][pP][sS]?|[fF][tT][pP])://|[(*~]\b[wW]{3}\.`) // where text that is no part of the host before it starts
	runApron = regexp.MustCompile(`(?i)(?:apron:\?|https://link\.apron\.chat/?#)[^\s<>"'` + "`" + `]*`)
)

// FuzzRunHosts: in plain text, the host after each "://" in the pane is ASCII,
// what follows its last letter and Apron links aside, and the view keeps the
// pane's text (fix-unopenable-url-host, F3, F4, F8).
func FuzzRunHosts(f *testing.F) {
	for _, s := range []string{
		"see wss://ex\u0430mple.com/ z", "x://\u0430@b:\u0430/ WWW.\u0430", "a://b://\u0430\u201d", "apron:?server=wss://\u0430/ x://\u0430",
		"WWW.EXAMPLE.COM\uff0chttps://chat.example/a", "WWW.\u0430,https://\u0430/ me@WWW.a,ftp://\u0430",
		"wss://chat.example\r\u043f\u0440\u0438", "wss://\rex\u0430mple.com", "wss://\u0430\r\n\u0430", "\rwww.0",
		"wss://chat.example\u2764\ufe0f z", "ftp://\u0430\u2714\ufe0f", "wss://a1\ufe0f\u20e3 z", "wss://\u0430\U0001F170\ufe0f",
		"wss://bank.co\u217f:443/", "ftp://bank.on\u212e/", "https://ex\f\u0430mple.com/", "www.ex\f\u0430mple.com",
		"x-apron:?wss://\u0430/", "web+apron:?server=wss://\u0430/", "\u00e9apron:?server=wss://\u0430/",
		"://A\u20e3", "wss://a\u2122", "wss://a\u2139\ufe0f", "\U000111c3\x100", "://\uff0chttp://0", "wss://\u202e\u0430\u0301:2\u200e1 https://\u0430\x1b[m/ wss:/\u200b/\u0430",
	} {
		f.Add(s)
	}
	// What joins the character before it is left out of the comparison: after a
	// placeholder it stands on a ◌ of the view's. So is a placeholder's ⟨, which
	// can join the character before it (U+111C3).
	letters := func(s string) string {
		return strings.Map(func(r rune) rune {
			if strings.ContainsRune("▏⟨ \n"+escMark+dottedCircle+"\u0e33\u0eb3\uff9e\uff9f", r) || unicode.In(r, unicode.M, unicode.Cf) || r >= 0x1f3fb && r <= 0x1f3ff {
				return -1
			}
			return r
		}, s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if len(text) > 300 || !utf8.ValidString(text) {
			return
		}
		o := Options{Width: 20*len(text) + 100}
		pane := linesText(Body(Message{Text: text}, o))
		for _, h := range runHost.FindAllString(runNext.ReplaceAllString(runApron.ReplaceAllString(pane, " "), " $0"), -1) {
			h = strings.TrimLeftFunc(strings.TrimPrefix(h, "://"), func(r rune) bool {
				return unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) || r >= 0xfff9 && r <= 0xfffb
			})
			h = runTail.ReplaceAllString(runPort.ReplaceAllString(runTail.ReplaceAllString(h, ""), ""), "")
			if strings.TrimLeftFunc(h, unicode.IsMark) != "" && strings.ContainsFunc(h, func(r rune) bool { return r >= utf8.RuneSelf }) {
				t.Fatalf("%q drew %q: host %q", text, pane, h)
			}
		}
		if strings.Contains(text, "\r") && len(sanitize.EscapeRanges(text)) > 0 {
			return // a \r ends an open sequence in the pane, not in the view
		}
		o.Placeholders = true
		var kept strings.Builder
		for _, l := range Body(Message{Text: text}, o) {
			for _, s := range l.spans {
				if s.attr&attrShown == 0 {
					kept.WriteString(s.text)
				}
			}
		}
		if p, v := letters(pane), letters(kept.String()); p != v {
			t.Fatalf("%q: pane %q, view keeps %q", text, p, v)
		}
	})
}
