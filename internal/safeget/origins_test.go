package safeget

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// originCases are a list of one entry and a URL, asked of wss://chat.example.
var originCases = []struct {
	name, entry, url string
	counts           bool
}{
	{"plain", "https://media.example", "https://media.example/a", true},
	{"other port", "https://media.example:8443", "https://media.example:8443/a", true},
	{"default port written", "https://media.example:443", "https://media.example/a", true},
	{"default port left out", "https://media.example", "https://media.example:443/a", true},
	{"case", "HTTPS://Media.EXAMPLE", "https://media.example/a", true},
	{"international", "https://bücher.example", "https://xn--bcher-kva.example/a", true},
	{"IPv6", "https://[2001:DB8:0::1]", "https://[2001:db8::1]:443/a", true},
	{"IPv6 port", "https://[2001:db8::1]:8443", "https://[2001:db8::1]:8443/a", true},
	{"slash", "https://media.example/", "https://media.example/a", false},
	{"path", "https://media.example/files", "https://media.example/files/a", false},
	{"query", "https://media.example?a=1", "https://media.example/a", false},
	{"empty query", "https://media.example?", "https://media.example/a", false},
	{"fragment", "https://media.example#f", "https://media.example/a", false},
	{"empty fragment", "https://media.example#", "https://media.example/a", false},
	{"user", "https://u@media.example", "https://media.example/a", false},
	{"password", "https://u:p@media.example", "https://media.example/a", false},
	{"wildcard", "https://*.media.example", "https://a.media.example/a", false},
	{"star", "https://*", "https://media.example/a", false},
	{"empty port", "https://media.example:", "https://media.example/a", false},
	{"port 0", "https://media.example:0", "https://media.example/a", false},
	{"port past 65535", "https://media.example:65536", "https://media.example/a", false},
	{"port no number", "https://media.example:x", "https://media.example/a", false},
	{"no scheme", "media.example", "https://media.example/a", false},
	{"relative scheme", "//media.example", "https://media.example/a", false},
	{"opaque", "https:media.example", "https://media.example/a", false},
	{"websocket scheme", "wss://media.example", "https://media.example/a", false},
	{"ftp", "ftp://media.example", "https://media.example/a", false},
	{"no host", "https://", "https://media.example/a", false},
	{"IPv6 bare", "https://2001:db8::1", "https://[2001:db8::1]/a", false},
	{"zone", "https://[fe80::1%25en0]", "https://[fe80::1]/a", false},
	{"trailing dot", "https://media.example.", "https://media.example/a", false},
	{"space", " https://media.example", "https://media.example/a", false},
	{"empty", "", "https://media.example/a", false},
	{"other port listed", "https://media.example:8443", "https://media.example/a", false},
	{"other scheme in URL", "https://media.example", "http://media.example/a", false},
	{"subdomain", "https://media.example", "https://a.media.example/a", false},
}

// soundElsewhere are the originCases whose entry is an origin, and only the
// URL is not on it.
var soundElsewhere = []string{"other port listed", "other scheme in URL", "subdomain"}

// M3.12d, B1: each form that is no scheme, host and at most a port is ignored
// alone; the good entry beside it still counts.
func TestOriginEntries(t *testing.T) {
	const server = "wss://chat.example/ws"
	for _, tc := range originCases {
		t.Run(tc.name, func(t *testing.T) {
			list := NewOrigins([]string{tc.entry, "https://good.example"})
			want := error(ErrNoPreview)
			if tc.counts {
				want = nil
			}
			if err := Check(server, tc.url, list); !errors.Is(err, want) {
				t.Errorf("Check(%q) with %q = %v, want %v", tc.url, tc.entry, err, want)
			}
			if err := Check(server, "https://good.example/a", list); err != nil {
				t.Errorf("the good entry beside %q: %v", tc.entry, err)
			}
			// A URL that doesn't match would hide an entry that was taken.
			sound := tc.counts || slices.Contains(soundElsewhere, tc.name)
			if _, ok := parseOrigin(tc.entry); ok != sound {
				t.Errorf("parseOrigin(%q) took it: %v, want %v", tc.entry, ok, sound)
			}
		})
	}
}

// M3.12d, B1: what is dialed is the entry's host and port, as normalized.
func TestDialsTheListedHost(t *testing.T) {
	for _, tc := range []struct{ entry, url, want string }{
		{"https://Media.example:443", "https://MEDIA.example/a", "media.example:443"},
		{"https://bücher.example:8443", "https://bücher.example:8443/a", "xn--bcher-kva.example:8443"},
		{"https://[2001:DB8:0::1]", "https://[2001:db8::0:1]/a", "[2001:db8::1]:443"},
	} {
		var got []string
		o := options()
		o.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
			got = append(got, address)
			return nil, errDialed
		}
		_, _ = Get(t.Context(), "wss://chat.example/", tc.url, NewOrigins([]string{tc.entry}), o)
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("Get(%q) with %q dialed %q, want %q", tc.url, tc.entry, s, tc.want)
		}
	}
}

// M3.12d, B2 and B3: a loopback entry counts only from a loopback server,
// with http or https; http counts for no other host; another literal that
// reaches this machine never counts; from a ws:// server of another machine
// nothing is fetched.
func TestLoopbackEntries(t *testing.T) {
	loopback := []string{
		"127.0.0.1", "127.9.9.9", "[::1]", "localhost", "media.localhost",
	}
	for _, server := range []struct {
		address string
		local   bool
	}{
		{"wss://chat.example/", false},
		{"wss://localhost:8443/", true},
		{"ws://127.0.0.1:8080/", true},
	} {
		for _, host := range loopback {
			for _, scheme := range []string{"http", "https"} {
				entry := scheme + "://" + host + ":9000"
				err := Check(server.address, entry+"/a", NewOrigins([]string{entry}))
				if server.local && err != nil || !server.local && !errors.Is(err, ErrNoPreview) {
					t.Errorf("%s from %s: %v", entry, server.address, err)
				}
			}
		}
		for _, entry := range []string{"http://media.example", "http://10.0.0.1", "http://[2001:db8::1]"} {
			if err := Check(server.address, entry+"/a", NewOrigins([]string{entry})); !errors.Is(err, ErrNoPreview) {
				t.Errorf("%s from %s: %v", entry, server.address, err)
			}
		}
		// Other literals that reach this machine count from no server.
		for _, host := range []string{
			"[::ffff:127.0.0.1]", "[::ffff:7f09:909]", "0.0.0.0", "[::]", "[::ffff:0.0.0.0]",
		} {
			for _, scheme := range []string{"http", "https"} {
				entry := scheme + "://" + host + ":9000"
				if err := Check(server.address, entry+"/a", NewOrigins([]string{entry})); !errors.Is(err, ErrNoPreview) {
					t.Errorf("%s from %s: %v", entry, server.address, err)
				}
			}
		}
		if err := Check(server.address, "https://[::ffff:10.0.0.1]/a", NewOrigins([]string{"https://[::ffff:10.0.0.1]"})); err != nil {
			t.Errorf("a mapped address elsewhere from %s: %v", server.address, err)
		}
		if err := Check(server.address, "https://media.example/a", NewOrigins([]string{"https://media.example"})); err != nil {
			t.Errorf("https from %s: %v", server.address, err)
		}
	}
	var dials atomic.Int32
	o := options()
	o.DialContext = func(context.Context, string, string) (net.Conn, error) {
		dials.Add(1)
		return nil, errDialed
	}
	list := NewOrigins([]string{"https://media.example"})
	_, err := Get(t.Context(), "ws://chat.example/", "https://media.example/a", list, o)
	if !errors.Is(err, ErrNotSecure) || dials.Load() != 0 {
		t.Errorf("ws elsewhere: %v, %d dials", err, dials.Load())
	}
}

// N201: og media is also loaded from an address that ext.media.origins lists
// (ext:media), and only from one of those; no relative URL is resolved.
func TestN201_PreviewFromAListedOrigin(t *testing.T) {
	const server = "wss://chat.example/ws"
	list := NewOrigins([]string{"https://media.chat.example"})
	for url, want := range map[string]error{
		"https://media.chat.example/f/abc": nil,
		"https://chat.example/f/abc":       nil, // needs no entry
		"https://files.chat.example/f/abc": ErrNoPreview,
		"/f/abc":                           ErrNoPreview,
	} {
		if err := Check(server, url, list); !errors.Is(err, want) {
			t.Errorf("Check(%q) = %v, want %v", url, err, want)
		}
	}
	var dials atomic.Int32
	o := options()
	o.DialContext = func(context.Context, string, string) (net.Conn, error) {
		dials.Add(1)
		return nil, errDialed
	}
	_, err := Get(t.Context(), server, "https://files.chat.example/a", list, o)
	if !errors.Is(err, ErrNoPreview) || dials.Load() != 0 {
		t.Errorf("unlisted: %v, %d dials", err, dials.Load())
	}
}

// M3.12d, B5: a redirect to a listed address, or from one, is refused with no
// second request, and a listed address gets no cookie, token or Referer.
func TestListedOriginRedirectsAndHeaders(t *testing.T) {
	var second atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { second.Add(1) }))
	defer other.Close()
	var headers []http.Header
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers = append(headers, r.Header.Clone())
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, other.URL+"/a", http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "s3cr3t"})
		_, _ = io.WriteString(w, "ok")
	}))
	defer media.Close()
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, media.URL+"/a", http.StatusFound)
	}))
	defer own.Close()
	server := "ws" + strings.TrimPrefix(own.URL, "http") + "/ws?token=s3cr3t"
	list := NewOrigins([]string{media.URL, other.URL})
	for _, url := range []string{own.URL + "/a", media.URL + "/moved"} {
		if _, err := Get(t.Context(), server, url, list, options()); !errors.Is(err, ErrRedirect) {
			t.Errorf("%s: %v", url, err)
		}
	}
	if second.Load() != 0 || len(headers) != 1 {
		t.Errorf("%d requests at the other, %d at the listed one", second.Load(), len(headers))
	}
	for range 2 {
		if got, err := Get(t.Context(), server, media.URL+"/a", list, options()); err != nil || string(got) != "ok" {
			t.Fatalf("%q, %v", got, err)
		}
	}
	for _, h := range headers {
		for _, name := range []string{"Cookie", "Authorization", "Referer", "Proxy-Authorization"} {
			if h.Get(name) != "" {
				t.Errorf("%s: %q", name, h.Get(name))
			}
		}
		for name, v := range h {
			if strings.Contains(strings.Join(v, " "), "s3cr3t") {
				t.Errorf("the token in %s", name)
			}
		}
	}
}
