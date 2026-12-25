package addr

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"wss://chat.example/ws", "wss://chat.example/ws"},
		// RFC 3986 §6.2.3: the default port goes, an empty path becomes "/".
		{"wss://Chat.Example:443", "wss://chat.example/"},
		{"WSS://chat.example/", "wss://chat.example/"},
		{"ws://localhost:80/x", "ws://localhost/x"},
		{"ws://localhost:8080/ws", "ws://localhost:8080/ws"},
		{"wss://chat.example:8443/", "wss://chat.example:8443/"},
		// A bare host name becomes wss://host/ (docs/DESIGN.md §7.1).
		{"chat.example", "wss://chat.example/"},
		{"  chat.example/ws  ", "wss://chat.example/ws"},
		// §6.2.2: dot segments, escapes.
		{"wss://chat.example/a/./b/../ws", "wss://chat.example/a/ws"},
		{"wss://chat.example/%7euser/%2f", "wss://chat.example/~user/%2F"},
		{"wss://chat.example/..", "wss://chat.example/"},
		{"wss://chat.example/a/.", "wss://chat.example/a/"},
		{"wss://chat.example/ws?b=1", "wss://chat.example/ws?b=1"},
		// International host names become punycode.
		{"wss://BÜCHER.example/", "wss://xn--bcher-kva.example/"},
		{"ws://[::1]:8080/", "ws://[::1]:8080/"},
		{"ws://127.0.0.1:8080", "ws://127.0.0.1:8080/"},
		// N40: leading zeros of a port fold; the query is escaped.
		{"wss://chat.example:0443/", "wss://chat.example/"},
		{"ws://localhost:080/", "ws://localhost/"},
		{"wss://chat.example:08443/", "wss://chat.example:8443/"},
		{"wss://chat.example/?\u00e9=1", "wss://chat.example/?%C3%A9=1"},
		{"wss://chat.example/?%c3%a9=1", "wss://chat.example/?%C3%A9=1"},
		{"wss://chat.example/?a\u202eb", "wss://chat.example/?a%E2%80%AEb"},
		{"wss://chat.example/?", "wss://chat.example/?"},
		// A scheme is a prefix; "://" later in a bare address is data.
		{"chat.example/ws?x=a://b", "wss://chat.example/ws?x=a://b"},
	}
	for _, tt := range tests {
		got, err := Normalize(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("Normalize(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}

func TestNormalizeSameKey(t *testing.T) {
	// docs/DESIGN.md §7.6: one server, one key; ws and wss are two.
	a, _ := Normalize("wss://Chat.Example:443")
	b, _ := Normalize("wss://chat.example/")
	if a != b {
		t.Errorf("%q != %q", a, b)
	}
	c, _ := Normalize("ws://chat.example/")
	if c == b {
		t.Errorf("ws and wss share the key %q", c)
	}
	d, _ := Normalize("wss://chat.example/ws")
	if d == b {
		t.Errorf("paths / and /ws share the key %q", d)
	}
}

// A host named apron stays an address: only apron:? starts a link (A.4).
func TestNormalizeHostNamedApron(t *testing.T) {
	for in, want := range map[string]string{
		"apron":                           "wss://apron/",
		"apron:8080":                      "wss://apron:8080/",
		"apron/ws?server=x":               "wss://apron/ws?server=x",
		"ws://apron:?server=x":            "ws://apron/?server=x",
		"chat.example/?l=apron:?server=x": "wss://chat.example/?l=apron:?server=x",
	} {
		if got, err := Normalize(in); got != want || err != nil {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestNormalizeRejects(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"https://chat.example/", ErrScheme},
		{"ftp://chat.example/", ErrScheme},
		// An Apron link (A.4) is no address: not a host named apron.
		{"apron:?server=wss://chat.example/ws", ErrScheme},
		{" APRON:?room=ops&token=abc", ErrScheme},
		{"apron:?", ErrScheme},
		{"wss://user:pw@chat.example/", ErrUserinfo},
		{"wss://chat.example/#x", ErrFragment},
		{"wss://chat.example/#", ErrFragment},
		{"wss:///ws", ErrHost},
		{"wss://chat.example:99999/", ErrHost},
		{"wss://chat.example:0/", ErrHost},
		{"wss://[fe80::1%25en0]/", ErrHost},
		{"wss://%zz/", ErrInvalid},
		// N40: names a resolver may read as IP addresses.
		{"wss://127.1/", ErrHost},
		{"wss://2130706433/", ErrHost},
		{"wss://0x7f.0.0.1/", ErrHost},
		{"wss://1.2.3.4.5/", ErrHost},
		// N40: refused, pinned: a trailing dot and an underscore.
		{"wss://chat.example./", ErrHost},
		{"wss://a_b.example/", ErrHost},
	}
	for _, tt := range tests {
		got, err := Normalize(tt.in)
		if !errors.Is(err, tt.want) {
			t.Errorf("Normalize(%q) = %q, %v; want %v", tt.in, got, err, tt.want)
		}
	}
}

func TestHasScheme(t *testing.T) {
	for raw, want := range map[string]bool{
		"wss://chat.example":              true,
		"  WS://localhost:8080  ":         true,
		"https://x.example":               true,
		"git+ssh://x.example":             true,
		"chat.example":                    false,
		"chat.example/ws?r=https://b":     false,
		"ann:pw@x.example/ws?r=https://b": false,
		"1ws://x.example":                 false,
		"wss:x.example":                   false,
		"":                                false,
	} {
		if got := HasScheme(raw); got != want {
			t.Errorf("HasScheme(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestIsLoopback(t *testing.T) {
	yes := []string{"127.0.0.1", "127.1.2.3", "::1", "[::1]", "localhost", "LOCALHOST", "a.localhost", "localhost."}
	// S-L12: nothing is resolved.
	// docs/DESIGN.md §9.5 says "exactly": no IPv4-mapped form, no empty label.
	no := []string{"127.0.0.1.nip.io", "localhost.evil", "evil-localhost", "10.0.0.1", "chat.example", "", "0.0.0.0", "::",
		"::ffff:127.0.0.1", ".localhost", "a..localhost"}
	for _, h := range yes {
		if !IsLoopback(h) {
			t.Errorf("IsLoopback(%q) = false", h)
		}
	}
	for _, h := range no {
		if IsLoopback(h) {
			t.Errorf("IsLoopback(%q) = true", h)
		}
	}
}

func TestLoopbackDialAddrs(t *testing.T) {
	tests := map[string]string{
		"localhost:8080":     "127.0.0.1:8080 [::1]:8080",
		"chat.localhost:443": "127.0.0.1:443 [::1]:443",
		"localhost":          "127.0.0.1 ::1", // no port: still never resolved
		"[::1]:8080":         "[::1]:8080",
		"127.0.0.1:1":        "127.0.0.1:1",
		"chat.example:443":   "chat.example:443",
		"no-port":            "no-port",
	}
	for in, want := range tests {
		if got := strings.Join(LoopbackDialAddrs(in), " "); got != want {
			t.Errorf("LoopbackDialAddrs(%q) = %q; want %q", in, got, want)
		}
	}
}

func FuzzNormalize(f *testing.F) {
	for _, s := range []string{"wss://chat.example/ws", "chat.example", "ws://[::1]:80/a/../b", "wss://x/%7e?q#f", "apron:?server=wss://x/&token=y"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		n, err := Normalize(s)
		if err != nil {
			return
		}
		// Idempotent: a key normalizes to itself.
		m, err := Normalize(n)
		if err != nil || m != n {
			t.Fatalf("Normalize(%q) = %q; again = %q, %v", s, n, m, err)
		}
	})
}

// N40: one server, one key: forms that RFC 3986 §6.2.2/§6.2.3 leave open
// map to one key, and hosts that could alias another are refused.
func TestN40_OneKeyPerServer(t *testing.T) {
	same := [][]string{
		{"wss://chat.example/", "wss://chat.example:0443", "WSS://CHAT.EXAMPLE:443/", "chat.example"},
		{"wss://chat.example/?%C3%A9", "wss://chat.example/?é", "wss://chat.example/?%c3%a9"},
		{"wss://xn--bcher-kva.example/", "wss://BÜCHER.example/", "wss://bücher.example/"},
	}
	for _, group := range same {
		want, err := Normalize(group[0])
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range group[1:] {
			if got, err := Normalize(a); err != nil || got != want {
				t.Errorf("Normalize(%q) = %q, %v; want %q", a, got, err, want)
			}
		}
	}
	for _, a := range []string{"wss://127.1/", "wss://0x7f.0.0.1/", "wss://chat.example./"} {
		if got, err := Normalize(a); err == nil {
			t.Errorf("Normalize(%q) = %q; want refused", a, got)
		}
	}
}

func TestIsInsecure(t *testing.T) {
	for addr, want := range map[string]bool{
		"ws://chat.example/":      true,
		"ws://192.168.1.10:8080/": true,
		"ws://[fe80::1]/":         true,
		"ws://localhost/":         false,
		"ws://127.0.0.1:9/":       false,
		"ws://[::1]/":             false,
		"wss://chat.example/":     false,
		"%zz":                     false,
	} {
		if got := IsInsecure(addr); got != want {
			t.Errorf("IsInsecure(%q) = %v", addr, got)
		}
	}
}

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{
		"wss://chat.example/ws?token=s3cr3t":  "wss://chat.example/ws",
		"wss://chat.example/ws?":              "wss://chat.example/ws",
		"wss://chat.example/ws":               "wss://chat.example/ws",
		"wss://chat.example/ws?a=1#frag":      "wss://chat.example/ws#frag",
		"wss://chat.example/%zz?token=x":      "wss://chat.example/%zz",
		"wss://chat.example/a%3Fb":            "wss://chat.example/a%3Fb",
		"wss://chat.example/a%3Fb?key=s3cr3t": "wss://chat.example/a%3Fb",
		"::not a url?key=s3cr3t":              "::not a url",
	} {
		if got := Label(in); got != want {
			t.Errorf("Label(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCommandLabel(t *testing.T) {
	for _, tt := range []struct {
		in, want string
		hidden   bool
	}{
		{"wss://chat.example/ws?key=s3cr3t", "wss://chat.example/ws?…", true},
		{"wss://chat.example/ws?", "wss://chat.example/ws?…", true},
		{"wss://chat.example/ws", "wss://chat.example/ws", false},
		{"wss://chat.example/a%3Fb", "wss://chat.example/a%3Fb", false},
		{"::not a url?key=s3cr3t", "::not a url?…", true},
	} {
		if got, hidden := CommandLabel(tt.in); got != tt.want || hidden != tt.hidden {
			t.Errorf("CommandLabel(%q) = %q, %v, want %q, %v", tt.in, got, hidden, tt.want, tt.hidden)
		}
	}
}
