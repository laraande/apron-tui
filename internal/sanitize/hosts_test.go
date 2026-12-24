package sanitize

import (
	"runtime"
	"strings"
	"testing"
)

// TestURLHostStillOpens: a host that F7 does not name opens as it did, shown
// one way (fix-unopenable-url-host, F7, C13).
func TestURLHostStillOpens(t *testing.T) {
	for in, want := range map[string][2]string{
		"https://dev_box.example/":        {"https://dev_box.example/", "dev_box.example"},
		"https://b\u0430nk.example/":      {"https://xn--bnk-6cd.example/", "xn--bnk-6cd.example"},
		"https://a<b.example/":            {"https://a<b.example/", "a<b.example"},
		"https://[::1]/":                  {"https://[::1]/", "[::1]"},
		"https://a\u3002example/":         {"https://a.example/", "a.example"},
		"https://a\uff0eexample/":         {"https://a.example/", "a.example"},
		"HTTPS://Link.Apron.Chat/#room=o": {"https://link.apron.chat/#room=o", "link.apron.chat"},
	} {
		for name, l := range map[string]Link{"URL": URL(in), "RunURL": RunURL(in)} {
			if l.Text().String() != want[0] || l.Host().String() != want[1] || !l.CanOpen() {
				t.Errorf("%s(%q) = %q, host %q, opens %v; want %q", name, in, l.Text(), l.Host(), l.CanOpen(), want)
			}
		}
	}
}

// TestURLSplitHostEscaped: a host written with percent signs that decodes to
// one IDNA would split does not open either (fix-unopenable-url-host, F7).
func TestURLSplitHostEscaped(t *testing.T) {
	const in = "https://a%EF%BC%8Fb.example/"
	if l := URL(in); l.CanOpen() || l.Text().String() != in {
		t.Errorf("URL(%q) = %q, opens %v", in, l.Text(), l.CanOpen())
	}
}

// TestURLHostRefusedOnceMapped: a host whose ASCII form IDNA refuses is text
// only, as that form is: it breaks a rule for right-to-left names, which IDNA
// checks before it maps the ℵ to a Hebrew letter (FuzzURL found it).
func TestURLHostRefusedOnceMapped(t *testing.T) {
	const in, mapped = "http://0\u2135/", "http://xn--0-0hc/"
	if l := URL(in); l.CanOpen() || l.Text().String() != "http://xn--0-rxn/" || URL(mapped).CanOpen() {
		t.Errorf("URL(%q) = %q, opens %v; %q opens %v", in, l.Text(), l.CanOpen(), mapped, URL(mapped).CanOpen())
	}
}

// TestURLHostMappedToBrace: a host mapped to one with a character that net/url
// takes in none is text only: Text and Host would show it two ways (FuzzURL
// found it).
func TestURLHostMappedToBrace(t *testing.T) {
	for _, r := range "\uff5b\uff5d\uff40" {
		in := "http://a" + string(r) + "b.example/"
		if l := URL(in); l.CanOpen() || !strings.HasPrefix(l.Text().String(), "http://xn--ab-") {
			t.Errorf("URL(%q) = %q, opens %v", in, l.Text(), l.CanOpen())
		}
	}
	if URL("http://a{b.example/").CanOpen() {
		t.Error("an ASCII brace opens")
	}
}

// TestHosts: which texts name a host, where, in each kind of text
// (fix-unopenable-url-host, F1, F4, F6, F8). A - stands for a part changed.
func TestHosts(t *testing.T) {
	for _, c := range []struct {
		text                  string
		alone, inRun, run, ww string
	}{
		{"ftp://\u00e9/x", "ftp://-/x", "ftp://-/x", "ftp://-/x", "ftp://-/x"},
		{"wss:/\u00e9", "wss:/-", "wss:/-", "wss:/\u00e9", "wss:/\u00e9"},
		{"wxy:/\u00e9", "wxy:/\u00e9", "wxy:/\u00e9", "wxy:/\u00e9", "wxy:/\u00e9"},
		{"news:/\u00e9", "news:/\u00e9", "news:/\u00e9", "news:/\u00e9", "news:/\u00e9"},
		{"a+http:\\\u00e9", "a+http:\\-", "a+http:\\-", "a+http:\\\u00e9", "a+http:\\\u00e9"},
		{" \u200b//\u00e9", " \u200b//-", " \u200b//-", " \u200b//\u00e9", " \u200b//\u00e9"},
		{"wxy: / / \u00e9", "wxy: / / -", "wxy: / / -", "wxy: / / \u00e9", "wxy: / / \u00e9"},
		{"www.\u00e9", "www.-", "www.-", "www.\u00e9", "www.-"},
		{"x www.\u00e9", "x www.\u00e9", "x www.\u00e9", "x www.\u00e9", "x www.\u00e9"},
		{"ftp://\u00e9\u201d/", "ftp://-/", "ftp://-\u201d/", "ftp://-\u201d/", "ftp://-\u201d/"},
		{"ftp://\u201d", "ftp://-", "ftp://\u201d", "ftp://\u201d", "ftp://\u201d"},
		{"ftp://\u00e9\u0301\u0661\u2026", "ftp://-", "ftp://-\u2026", "ftp://-\u2026", "ftp://-\u2026"},
		{"ftp://a:\u00e9@b:1", "ftp://a:-@b:1", "ftp://a:-@b:1", "ftp://a:-@b:1", "ftp://a:-@b:1"},
		{"ftp://\u00e9@\u00e9@\u00e9:1", "ftp://-@-:1", "ftp://-@-:1", "ftp://-@-:1", "ftp://-@-:1"},
		{"wxy://a\"\u00e9", "wxy://-", "wxy://-", "wxy://a\"\u00e9", "wxy://a\"\u00e9"},
		{"wxy://\u00e9://\u00e9", "wxy://-://-", "wxy://-://-", "wxy://-://-", "wxy://-://-"},
		// What a host becomes counts: "http:/" names one.
		{"wxy://\uff48ttp:/\u00e9", "wxy://-:/-", "wxy://-:/-", "wxy://-:/\u00e9", "wxy://-:/\u00e9"},
		// A : inside a host (FuzzURL found it).
		{"//\u034c:\ufffd!http", "//-", "//-", "//\u034c:\ufffd!http", "//\u034c:\ufffd!http"},
		{"apron:?s=wss://\u00e9", "apron:?s=wss://\u00e9", "apron:?s=wss://\u00e9", "apron:?s=wss://-", "apron:?s=wss://-"},
	} {
		for in, want := range map[HostsIn]string{URLAlone: c.alone, URLInRun: c.inRun, Run: c.run, WWWInRun: c.ww} {
			var b strings.Builder
			last := 0
			for _, p := range Hosts(c.text, in) {
				if p.From < last || p.To <= p.From || !isASCII(p.ASCII.String()) {
					t.Fatalf("%q, kind %d: %+v", c.text, in, p)
				}
				b.WriteString(c.text[last:p.From] + "-")
				last = p.To
			}
			if got := b.String() + c.text[last:]; got != want {
				t.Errorf("%q, kind %d: %q, want %q", c.text, in, got, want)
			}
		}
	}
}

// TestSupersedes: of links with one text, the one that opens is kept, then one
// that was written so (fix-unopenable-url-host, F5).
func TestSupersedes(t *testing.T) {
	const text = "https://xn--exmple-4nf.com/"
	opens, written, changed := URL(text), URL("\x1b[m"+text), URL("\x1b[mhttps://ex\u0430mple.com/")
	order := []Link{changed, written, opens}
	for i, old := range order {
		if old.Text().String() != text {
			t.Fatalf("%d: %q", i, old.Text())
		}
		for j, l := range order {
			if got := Supersedes(l, old); got != (j > i) {
				t.Errorf("%d over %d: %v", j, i, got)
			}
		}
	}
}

// TestURLHostsMemory: one URL that names many hosts takes memory in
// proportion to its length. It does not bound the time
// (fix-unopenable-url-host, C10).
func TestURLHostsMemory(t *testing.T) {
	for _, one := range []string{"https://\u0430/,", "https://\u0430:x@\u0430:1/", "https:\u200b", "\u0430:", "\u0430@"} {
		bytes := func(n int) uint64 {
			s := "ftp://" + strings.Repeat(one, n)
			least := ^uint64(0)
			for range 3 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				URL(s)
				runtime.ReadMemStats(&after)
				least = min(least, after.TotalAlloc-before.TotalAlloc)
			}
			return least
		}
		if small, big := bytes(2000), bytes(8000); big > 6*small {
			t.Errorf("%q: %d bytes for 2000, %d for 8000", one, small, big)
		}
	}
}
