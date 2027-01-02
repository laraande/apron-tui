package notify

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Slice M4.5a, C3 (B3): the environment names the terminal, the first
// match in order.
func TestEnvProtocol(t *testing.T) {
	for _, tc := range []struct {
		env  map[string]string
		want Protocol
	}{
		{nil, NoProtocol},
		{map[string]string{"TERM_PROGRAM": "rex"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "REX"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "ghostty"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "Ghostty"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "WezTerm"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "wezterm"}, OSC777},
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, OSC9},
		{map[string]string{"TERM_PROGRAM": "iterm.APP"}, OSC9},
		{map[string]string{"TERM": "xterm-kitty"}, OSC99},
		{map[string]string{"TERM": "xterm-ghostty"}, OSC777},
		{map[string]string{"TERM": "foot"}, OSC777},
		{map[string]string{"TERM": "foot-extra"}, OSC777},
		{map[string]string{"KITTY_WINDOW_ID": "1"}, OSC99},
		{map[string]string{"KITTY_WINDOW_ID": ""}, NoProtocol},
		{map[string]string{"GHOSTTY_RESOURCES_DIR": "/x"}, OSC777},
		{map[string]string{"WEZTERM_EXECUTABLE": "/x"}, OSC777},
		{map[string]string{"LC_TERMINAL": "iTerm2"}, OSC9},
		{map[string]string{"LC_TERMINAL": "other"}, NoProtocol},
		// Rex started from Kitty is Rex: TERM_PROGRAM comes first.
		{map[string]string{"TERM_PROGRAM": "rex", "TERM": "xterm-kitty", "KITTY_WINDOW_ID": "1"}, OSC777},
		// TERM before the variables; Kitty's before the others.
		{map[string]string{"TERM": "foot", "KITTY_WINDOW_ID": "1"}, OSC777},
		{map[string]string{"KITTY_WINDOW_ID": "1", "GHOSTTY_RESOURCES_DIR": "/x"}, OSC99},
		{map[string]string{"GHOSTTY_RESOURCES_DIR": "/x", "LC_TERMINAL": "iTerm2"}, OSC777},
		// Not in the agreed list: VTE, urxvt, Windows Terminal.
		{map[string]string{"VTE_VERSION": "7600"}, NoProtocol},
		{map[string]string{"TERM": "rxvt-unicode-256color"}, NoProtocol},
		{map[string]string{"WT_SESSION": "x"}, NoProtocol},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, NoProtocol},
		{map[string]string{"TERM_PROGRAM": "tmux"}, NoProtocol},
	} {
		if got := EnvProtocol(func(k string) string { return tc.env[k] }); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.env, got, tc.want)
		}
	}
}

// C4 (B4): Apple's Terminal is never asked; each answer's name counts by
// its first word.
func TestNameProtocol(t *testing.T) {
	for program, want := range map[string]bool{"Apple_Terminal": false, "": true, "tmux": true, "rex": true} {
		if got := MayAsk(func(string) string { return program }); got != want {
			t.Errorf("MayAsk with %q: %v", program, got)
		}
	}
	for name, want := range map[string]Protocol{
		"rex 1.0.1":         OSC777,
		"Rex":               OSC777,
		"ghostty 1.2.0":     OSC777,
		"WezTerm 20240203":  OSC777,
		"foot(1.16)":        OSC777,
		"FOOT":              OSC777,
		"iTerm2 3.5.0":      OSC9,
		"kitty(0.30)":       OSC99,
		"kitty 0.40":        OSC99,
		"XTerm(390)":        NoProtocol,
		"tmux 3.4":          NoProtocol,
		"rexx 1":            NoProtocol,
		"kitty-like 1":      NoProtocol,
		"":                  NoProtocol,
		"( )":               NoProtocol,
		"VTE(7600) foot(1)": NoProtocol,
	} {
		if got := NameProtocol(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

// C6 (B6): the bytes of each sequence for one title and body.
func TestBannerBytes(t *testing.T) {
	const title, body = "apron-tui · #ops", "Ada mentioned you"
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	for p, want := range map[Protocol]string{
		NoProtocol: "",
		OSC777:     "\x1b]777;notify;apron-tui · #ops;Ada mentioned you\a",
		OSC9:       "\x1b]9;apron-tui · #ops: Ada mentioned you\a",
		OSC99: "\x1b]99;i=apron-tui-1:e=1:d=0;" + b64(title) + "\a" +
			"\x1b]99;i=apron-tui-1:e=1:p=body;" + b64(body) + "\a",
	} {
		if got := Banner(p, title, body, "apron-tui-1"); got != want {
			t.Errorf("%q: %q, want %q", p, got, want)
		}
	}
	a, b := Banner(OSC99, title, body, "apron-tui-1"), Banner(OSC99, title, body, "apron-tui-2")
	if a == b || !strings.Contains(b, "i=apron-tui-2:") {
		t.Errorf("two banners share an id: %q %q", a, b)
	}
	if got := Banner(OSC99, title, body, "a;b:c\a\x1b=d"); !strings.HasPrefix(got, "\x1b]99;i=abcd:e=1:") {
		t.Errorf("id not cleaned: %q", got)
	}
}

// N1: a banner's text is drawn outside the terminal's cells, by a desktop
// that does apply the bidirectional algorithm. It gets what the screen
// gets: every bidirectional control removed, isolates too, none added.
func TestN1_BannerHasNoBidiControls(t *testing.T) {
	bidi := "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u200e\u200f\u061c"
	for _, name := range []string{"שלום", "a" + bidi + "b"} {
		for _, p := range []Protocol{OSC9, OSC777} {
			got := Banner(p, "#"+name, name+" mentioned you", "x")
			if strings.ContainsAny(got, bidi) || !strings.Contains(got, strings.NewReplacer("a"+bidi+"b", "ab").Replace(name)+" mentioned you") {
				t.Errorf("%s: %q", p, got)
			}
		}
	}
}

// clean fails t unless seq holds nothing but its own framing around title
// and body with no control and none of Reserved.
func clean(t *testing.T, p Protocol, seq string) (title, body string) {
	t.Helper()
	var ok bool
	switch p {
	case OSC777:
		rest, found := strings.CutPrefix(seq, "\x1b]777;notify;")
		rest, ok = strings.CutSuffix(rest, "\a")
		if !found || !ok || strings.Count(rest, ";") != 1 {
			t.Fatalf("framing: %q", seq)
		}
		title, body, _ = strings.Cut(rest, ";")
	case OSC9:
		rest, found := strings.CutPrefix(seq, "\x1b]9;")
		rest, ok = strings.CutSuffix(rest, "\a")
		if !found || !ok {
			t.Fatalf("framing: %q", seq)
		}
		title = rest
	case OSC99:
		parts := strings.Split(strings.TrimSuffix(seq, "\a"), "\a")
		if len(parts) != 2 {
			t.Fatalf("framing: %q", seq)
		}
		dec := func(s string) string {
			raw := s[strings.LastIndex(s, ";")+1:]
			d, err := base64.StdEncoding.DecodeString(raw)
			if err != nil {
				t.Fatalf("payload %q: %v", raw, err)
			}
			return string(d)
		}
		title, body = dec(parts[0]), dec(parts[1])
	}
	for _, s := range []string{title, body} {
		if strings.ContainsAny(s, Reserved) || strings.ContainsFunc(s, unicode.IsControl) || !utf8.ValidString(s) {
			t.Fatalf("%q holds a control or a reserved character", s)
		}
		hostile.Check(t, "banner", s, nil)
	}
	return title, body
}

// C16 (B15): hostile title and body leave only clean text, whoever calls,
// and a marker after the payload is there.
func TestBannerHostile(t *testing.T) {
	for _, p := range []Protocol{OSC9, OSC99, OSC777} {
		title, body := clean(t, p, Banner(p, hostile.All+";<&MARK1", hostile.All+"&<;MARK2", "x"))
		if all := title + body; !strings.Contains(all, "MARK1") || !strings.Contains(all, "MARK2") {
			t.Errorf("%q: the marker is gone: %q %q", p, title, body)
		}
	}
}

func FuzzBanner(f *testing.F) {
	for _, s := range []string{"", "Ada", ";<&", hostile.All, "\x1b]777;notify;a;b\a", "a\u202eb", "\x1b", "\x9b31m", "\u0301;x"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, title, body string) {
		for _, p := range []Protocol{OSC9, OSC99, OSC777} {
			clean(t, p, Banner(p, title, body, title))
		}
	})
}

// Slice M4.5b, C12 (B9): the sequence for tmux to hand on, each ESC of it
// doubled; nothing for nothing.
func TestTmuxPassthrough(t *testing.T) {
	for _, tc := range []struct {
		p    Protocol
		want string
	}{
		{OSC9, "\x1bPtmux;\x1b\x1b]9;T: B\a\x1b\\"},
		{OSC777, "\x1bPtmux;\x1b\x1b]777;notify;T;B\a\x1b\\"},
		{OSC99, "\x1bPtmux;\x1b\x1b]99;i=x:e=1:d=0;VA==\a\x1b\x1b]99;i=x:e=1:p=body;Qg==\a\x1b\\"},
		{NoProtocol, ""},
	} {
		if got := TmuxPassthrough(Banner(tc.p, "T", "B", "x")); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.p, got, tc.want)
		}
	}
}

// M4.5c B2 (S-L7): at most five in any 10 s; one held back is not noted.
func TestBannerLimit(t *testing.T) {
	var l BannerLimit
	t0 := time.Unix(1000, 0)
	steps := []struct {
		at   time.Duration
		want bool
	}{
		{0, true},
		{0, true},
		{time.Second, true},
		{2 * time.Second, true},
		{3 * time.Second, true},
		{4 * time.Second, false},
		{10*time.Second - time.Millisecond, false},
		{10 * time.Second, true}, // 10 s after the first
		{10 * time.Second, true}, // and the second
		{10 * time.Second, false},
		{11 * time.Second, true},
		{11 * time.Second, false},
	}
	for i, s := range steps {
		if got := l.Allow(t0.Add(s.at)); got != s.want {
			t.Errorf("step %d (at %v): %v, want %v", i, s.at, got, s.want)
		}
	}
}
