package render

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// TestUnopenableURLHost: a URL that cannot be opened shows a look-alike host
// (a Cyrillic а, U+0430) as punycode, in the pane and in the v view, in each
// place a URL is drawn, and stays plain text (fix-unopenable-url-host, F1 to
// F4).
func TestUnopenableURLHost(t *testing.T) {
	const evil, safe = "https://ex\u0430mple.com/", "https://xn--exmple-4nf.com/"
	for _, tc := range []struct {
		name, in   string
		plain      bool
		pane, view string
	}{
		{"a destination after an escape", "[a](&#27;[31m" + evil + ")", false,
			"a <" + safe + ">", "a <⟨ESC⟩[31m" + safe + ">"},
		{"an image after an escape", "![a](&#27;[31m" + evil + ")", false,
			"[image: a] <" + safe + ">", "[image: a] <⟨ESC⟩[31m" + safe + ">"},
		{"a BEL in the path", "see " + evil + "\x07y z", true,
			"see " + safe + "y z", "see " + safe + "⟨U+0007⟩y z"},
		{"ftp", "see ftp://ex\u0430mple.com/ z", true,
			"see ftp://xn--exmple-4nf.com/ z", "see ftp://xn--exmple-4nf.com/ z"},
		// What is removed from the host shows right after it, as for a URL
		// that opens.
		{"a bidi override in the host", "see ftp://ex\u202E\u0430mple.com/ z", true,
			"see ftp://xn--exmple-4nf.com/ z", "see ftp://xn--exmple-4nf.com⟨U+202E⟩/ z"},
		// A bare URL that runs into an escape sequence.
		{"into an escape, plain", evil + "\x1b[m z", true,
			safe + "␛ z", safe + "⟨ESC⟩[m z"},
		{"into an escape, markdown", evil + "&#27;[m z", false,
			safe + "␛ z", safe + "⟨ESC⟩[m z"},
		{"the host into an escape", "https://ex\u0430\x1b[mmple.com/ z", true,
			"https://xn--ex-8kc␛mple.com/ z", "https://xn--ex-8kc⟨ESC⟩[mmple.com/ z"},
		{"www. into an escape", "www.ex\u0430mple.com/\x1b[m z", true,
			"www.xn--exmple-4nf.com/␛ z", "www.xn--exmple-4nf.com/⟨ESC⟩[m z"},
	} {
		m := Message{Text: tc.in, Markdown: !tc.plain}
		for _, ph := range []bool{false, true} {
			want := tc.pane
			if ph {
				want = tc.view
			}
			got := Body(m, Options{Width: 200, Placeholders: ph})
			if s := linesText(got); s != "▏ "+want+"\n" || strings.Contains(s, "\u0430") {
				t.Errorf("%s, placeholders %v: drew %q, want %q", tc.name, ph, s, want)
			}
			if hasAttr(got, attrURL) {
				t.Errorf("%s, placeholders %v: in the style of a URL that opens", tc.name, ph)
			}
		}
	}
}

// TestURLHostViewKeeps: the view's kept text is the pane's, and what is
// removed from a host comes before its port (fix-unopenable-url-host, F3).
func TestURLHostViewKeeps(t *testing.T) {
	const evil = "https://ex\u0430mple.com/"
	port := "see ftp://ex\u0430\u202E\u0301mp\u200Ele.com:21/ z"
	for _, in := range []string{
		"[a](&#27;[31m" + evil + ")", "![a](&#27;[31m" + evil + ")", "see " + evil + "\x07y z",
		"see ftp://ex\u0430mple.com/ z", "see ftp://ex\u202E\u0430mple.com/ z", evil + "\x1b[m z",
		evil + "&#27;[m z", "https://ex\u0430\x1b[mmple.com/ z", "www.ex\u0430mple.com/\x1b[m z", port,
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: in, Markdown: md}
			pane := linesText(Body(m, Options{Width: 200}))
			var kept strings.Builder
			for _, l := range Body(m, Options{Width: 200, Placeholders: true}) {
				for _, s := range l.spans {
					if s.attr&attrShown == 0 {
						kept.WriteString(s.text)
					}
				}
				kept.WriteString("\n")
			}
			// The pane's ␛ is a placeholder in the view.
			if strings.ReplaceAll(pane, escMark, "") != strings.ReplaceAll(kept.String(), escMark, "") {
				t.Errorf("%q, markdown %v: pane %q, view keeps %q", in, md, pane, kept.String())
			}
		}
	}
	got := linesText(Body(Message{Text: port}, Options{Width: 200, Placeholders: true}))
	_, after, ok := strings.Cut(got, ".com")
	if !ok || !strings.HasPrefix(after, "⟨U+202E⟩⟨U+200E⟩:21/ z") {
		t.Errorf("drew %q", got)
	}
}

// TestURLHostIntoEscapeNotListed: a URL that runs into an escape sequence is
// no URL, whatever its host (fix-unopenable-url-host, F4).
func TestURLHostIntoEscapeNotListed(t *testing.T) {
	for _, in := range []string{
		"https://example.com/\x1b[m z", "https://ex\u0430mple.com/\x1b[m z", "www.ex\u0430mple.com\x1b[m z",
		"https://chat.example@ex\u0430mple.com/\x1b[m z",
	} {
		for _, md := range []bool{false, true} {
			m := Message{Text: in, Markdown: md}
			if got := linkTexts(m); len(got) != 0 {
				t.Errorf("%q: listed %q", in, got)
			}
			got := linesText(Body(m, Options{Width: 200}))
			if strings.Contains(got, "suspicious") || strings.Contains(got, "http://") || strings.Contains(got, "\u0430") {
				t.Errorf("%q: drew %q", in, got)
			}
		}
	}
}

// TestURLHostAsBefore: an address after @ and a code span are drawn as
// written, and a mention in a URL that runs into an escape is found as it was
// (fix-unopenable-url-host, F4, F5).
func TestURLHostAsBefore(t *testing.T) {
	for _, tc := range []struct {
		in    string
		plain bool
		want  string
	}{
		{"me@www.ex\u0430mple.com\x1b[m z", true, "me@www.ex\u0430mple.com␛ z"},
		{"`https://ex\u0430mple.com/`", false, "`https://ex\u0430mple.com/`"},
		{"`https://ex\u0430mple.com/&#27;[m`", false, "`https://ex\u0430mple.com/␛`"},
	} {
		got := linesText(Body(Message{Text: tc.in, Markdown: !tc.plain}, Options{Width: 200}))
		if got != "▏ "+tc.want+"\n" {
			t.Errorf("%q: drew %q, want %q", tc.in, got, tc.want)
		}
	}
	mentions := &Mentions{IDs: []string{"bob"}}
	got := Body(Message{Text: "ftp://ex\u0430mple.com/ @bob\x1b[m ftp://a.\u00e9/@bob\x1b[m", Mentions: mentions}, Options{Width: 200})
	if s := linesText(got); strings.Count(s, "@bob") != 2 || !hasAttr(got, attrMention) || strings.Contains(s, "\u0430") {
		t.Errorf("drew %q", s)
	}
}

// TestURLHostMention: a mention that runs into a host that changes is plain
// text, without its name, since the ID it named is not what is drawn; one
// before or after the host, and in an ASCII host, is drawn as in any text
// (fix-unopenable-url-host, F1, F4).
func TestURLHostMention(t *testing.T) {
	mentions := &Mentions{
		IDs: []string{"ex", "bob", "ftp://\u00e9.example/u"},
		Info: func(id string) MentionInfo {
			return MentionInfo{Name: sanitize.Ident("N-" + id[:1])}
		},
	}
	for _, tc := range []struct {
		in, want string
		styled   bool
	}{
		{"ftp://@ex\u0430mple.com/\x1b[m", "ftp://@xn--exmple-4nf.com/␛", false},
		{"ftp://@ex\u0430mple.com/@bob\x1b[m", "ftp://@xn--exmple-4nf.com/@bob (N-b)␛", true},
		{"@bob ftp://@ex\u0430mple.com/\x1b[m", "@bob (N-b) ftp://@xn--exmple-4nf.com/␛", true},
		{"ftp://@ex/\u00e9\x1b[m", "ftp://@ex (N-e)/\u00e9␛", true},
		// An ID that holds a URL: its host shows in ASCII all the same.
		{"@ftp://\u00e9.example/u\x1b[m", "@ftp://xn--9ca.example/u␛", false},
	} {
		got := Body(Message{Text: tc.in, Mentions: mentions}, Options{Width: 200})
		if s := linesText(got); s != "▏ "+tc.want+"\n" || hasAttr(got, attrMention) != tc.styled {
			t.Errorf("%q: drew %q, mention style %v", tc.in, s, hasAttr(got, attrMention))
		}
	}
}

// TestURLHostHoleAtStart: what is removed from the very start of a host
// comes after it too (fix-unopenable-url-host, F3).
func TestURLHostHoleAtStart(t *testing.T) {
	for in, want := range map[string]string{
		"ftp://\u202Eex\u0430mple.com/ z":         "ftp://xn--exmple-4nf.com⟨U+202E⟩/ z",
		"ftp://a@\u202Eex\u0430mple.com:21/ z":    "ftp://a@xn--exmple-4nf.com⟨U+202E⟩:21/ z",
		"https://\u202Eex\u0430mple.com/\x1b[m z": "https://xn--exmple-4nf.com⟨U+202E⟩/⟨ESC⟩[m z",
		"ftp://\u202Eexample.com/ z":              "ftp://⟨U+202E⟩example.com/ z", // ASCII: in its place
	} {
		if got := linesText(Body(Message{Text: in}, Options{Width: 200, Placeholders: true})); got != "▏ "+want+"\n" {
			t.Errorf("%q: drew %q, want %q", in, got, want)
		}
	}
}

// TestURLHostSameTextListed: of a link whose host was changed and one written
// as that text, Links gives the second, in either order
// (fix-unopenable-url-host, F5).
func TestURLHostSameTextListed(t *testing.T) {
	const changed, opens = "[a](&#27;[31mhttps://ex\u0430mple.com/)", "https://ex\u0430mple.com/"
	for in, open := range map[string]bool{
		changed + " " + opens:                    true,
		opens + " " + changed:                    true,
		changed + " https://xn--exmple-4nf.com/": true,
		changed + " " + changed:                  false,
	} {
		got := Links(Message{Text: in, Markdown: true})
		if len(got) != 1 || got[0].Text().String() != "https://xn--exmple-4nf.com/" || got[0].CanOpen() != open {
			t.Errorf("%q: %d links, %+v", in, len(got), got)
		}
	}
}

// TestURLHostLabelIsDestination: a link whose label is its destination, both
// running into an escape, is still drawn once (fix-unopenable-url-host, F1,
// F4).
func TestURLHostLabelIsDestination(t *testing.T) {
	const u = "https://ex\u0430mple.com/&#27;[m"
	for _, ph := range []bool{false, true} {
		got := linesText(Body(Message{Text: "[" + u + "](" + u + ")", Markdown: true}, Options{Width: 200, Placeholders: ph}))
		if strings.Count(got, "xn--exmple-4nf.com") != 1 {
			t.Errorf("placeholders %v: drew %q", ph, got)
		}
	}
}

// TestURLHostWork: many URLs that each run into an escape take memory in
// proportion to the text. It does not bound the time
// (fix-unopenable-url-host, C10).
func TestURLHostWork(t *testing.T) {
	bytes := func(n int) uint64 {
		s := strings.Repeat("https://ex\u0430mple.com/\x1b[m ", n)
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
	if small, big := bytes(500), bytes(2000); big > 6*small {
		t.Errorf("%d bytes for 500 URLs, %d for 2000", small, big)
	}
	if !slices.ContainsFunc(textSpans("https://ex\u0430mple.com/\x1b[m", 0, Options{}), func(s span) bool {
		return strings.HasPrefix(s.text, "xn--")
	}) {
		t.Error("the URLs measured are not the case")
	}
}
