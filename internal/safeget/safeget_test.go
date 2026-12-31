package safeget

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/addr"
)

func options() Options { return Options{MaxBytes: 1 << 20, Timeout: 10 * time.Second} }

// tlsServer is an HTTPS server, the Apron address whose origin it is, and
// the options that trust it.
func tlsServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, string, Options) {
	t.Helper()
	s := httptest.NewTLSServer(h)
	t.Cleanup(s.Close)
	o := options()
	o.RootCAs = x509.NewCertPool()
	o.RootCAs.AddCert(s.Certificate())
	return s, "wss" + strings.TrimPrefix(s.URL, "https") + "/ws", o
}

func TestGet(t *testing.T) {
	s, server, o := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "body of "+r.URL.RequestURI())
	})
	for url, want := range map[string]string{
		"/p?k=1#frag":          "body of /p?k=1",
		"/a b?name=my photo&x": "body of /a%20b?name=my%20photo&x",
	} {
		got, err := Get(t.Context(), server, s.URL+url, Origins{}, o)
		if err != nil || string(got) != want {
			t.Errorf("Get(%q) = %q, %v", url, got, err)
		}
	}
}

var checkCases = []struct {
	name, server, url string
	want              error
}{
	{"same origin", "wss://chat.example/ws", "https://chat.example/a.png", nil},
	{"default port written", "wss://chat.example/ws", "https://chat.example:443/a", nil},
	{"port with a zero", "wss://chat.example/ws", "https://chat.example:0443/a", nil},
	{"same other port", "wss://chat.example:8443/", "https://chat.example:8443/a", nil},
	{"host in another case", "wss://chat.example/", "HTTPS://Chat.EXAMPLE/a", nil},
	{"international host", "wss://xn--bcher-kva.example/", "https://bücher.example/a", nil},
	{"IPv6", "wss://[2001:db8::1]/", "https://[2001:DB8:0::1]:443/a", nil},
	{"http to loopback", "ws://localhost:8080/ws", "http://localhost:8080/a", nil},
	{"other scheme", "wss://chat.example/", "http://chat.example/a", ErrNoPreview},
	{"http for wss on loopback", "wss://localhost:8443/", "http://localhost:8443/a", ErrNoPreview},
	{"https for ws", "ws://localhost:8080/", "https://localhost:8080/a", ErrNoPreview},
	{"websocket scheme", "wss://chat.example/", "wss://chat.example/a", ErrNoPreview},
	{"other host", "wss://chat.example/", "https://other.example/a", ErrNoPreview},
	{"other port", "wss://chat.example/", "https://chat.example:8443/a", ErrNoPreview},
	{"default port for another", "wss://chat.example:8443/", "https://chat.example/a", ErrNoPreview},
	{"no port number", "wss://chat.example/", "https://chat.example:99999/a", ErrNoPreview},
	{"subdomain", "wss://chat.example/", "https://cdn.chat.example/a", ErrNoPreview},
	{"parent domain", "wss://cdn.chat.example/", "https://chat.example/a", ErrNoPreview},
	{"trailing dot", "wss://chat.example/", "https://chat.example./a", ErrNoPreview},
	{"other loopback name", "ws://localhost:8080/", "http://127.0.0.1:8080/a", ErrNoPreview},
	{"user name", "wss://chat.example/", "https://u@chat.example/a", ErrNoPreview},
	{"password", "wss://chat.example/", "https://u:p@chat.example/a", ErrNoPreview},
	{"relative", "wss://chat.example/", "/a.png", ErrNoPreview},
	{"no scheme", "wss://chat.example/", "//chat.example/a", ErrNoPreview},
	{"opaque", "wss://chat.example/", "https:chat.example/a", ErrNoPreview},
	{"empty", "wss://chat.example/", "", ErrNoPreview},
	{"unparsable", "wss://chat.example/", "https://chat.example/%zz", ErrNoPreview},
	{"data URL", "wss://chat.example/", "data:image/png;base64,AAAA", ErrNoPreview},
	{"ws elsewhere, its own origin", "ws://chat.example/", "http://chat.example/a", ErrNotSecure},
	{"ws elsewhere, https", "ws://chat.example/", "https://chat.example/a", ErrNotSecure},
	{"ws elsewhere, another origin", "ws://192.168.1.4:8080/", "https://other.example/a", ErrNotSecure},
	{"ws elsewhere, relative", "ws://chat.example/", "/a", ErrNotSecure},
	{"ws elsewhere, user name", "ws://chat.example/", "http://u@chat.example/a", ErrNotSecure},
	{"ws elsewhere, empty", "ws://chat.example/", "", ErrNoPreview},
	{"ws elsewhere, unparsable", "ws://chat.example/", "http://chat.example/%zz", ErrNoPreview},
}

// N201: from a server that lists no media address, og media is loaded from
// its own origin only, that of its WebSocket address, and a relative URL is
// not resolved.
func TestN201_PreviewOnlyFromTheServersOwnOrigin(t *testing.T) {
	const server = "wss://chat.example/ws"
	for url, want := range map[string]error{
		"https://chat.example/f/abc":       nil,
		"https://chat.example:443/f/abc":   nil,
		"/f/abc":                           ErrNoPreview,
		"f/abc":                            ErrNoPreview,
		"//chat.example/f/abc":             ErrNoPreview,
		"https://files.chat.example/f/abc": ErrNoPreview,
		"https://chat.example:8443/f/abc":  ErrNoPreview,
	} {
		if err := Check(server, url, Origins{}); !errors.Is(err, want) {
			t.Errorf("Check(%q) = %v, want %v", url, err, want)
		}
	}
}

// errDialed marks a request that reached the dialer.
var errDialed = errors.New("dialed")

func TestCheck(t *testing.T) {
	for _, tc := range checkCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Check(tc.server, tc.url, Origins{}); !errors.Is(got, tc.want) {
				t.Errorf("Check = %v, want %v", got, tc.want)
			}
			var dials atomic.Int32
			o := options()
			o.DialContext = func(context.Context, string, string) (net.Conn, error) {
				dials.Add(1)
				return nil, errDialed
			}
			want := tc.want
			if want == nil {
				want = ErrNoAnswer
			}
			if _, err := Get(t.Context(), tc.server, tc.url, Origins{}, o); !errors.Is(err, want) {
				t.Errorf("Get = %v, want %v", err, want)
			}
			if tc.want != nil && dials.Load() != 0 {
				t.Errorf("%d dials for a URL that may not be fetched", dials.Load())
			}
		})
	}
}

// What is dialed is the server's own host and port, whatever the URL's
// spelling.
func TestDialsTheServersHost(t *testing.T) {
	for _, tc := range []struct{ server, url, want string }{
		{"wss://chat.example/", "https://CHAT.example:443/a", "chat.example:443"},
		{"wss://xn--bcher-kva.example:8443/", "https://bücher.example:8443/a", "xn--bcher-kva.example:8443"},
		{"ws://localhost:8080/", "http://LocalHost:8080/a", "127.0.0.1:8080 [::1]:8080"},
		{"ws://a.localhost:8080/", "http://a.localhost:8080/a", "127.0.0.1:8080 [::1]:8080"},
		{"ws://127.0.0.2:8080/", "http://127.0.0.2:8080/a", "127.0.0.2:8080"},
		{"ws://[::1]:8080/", "http://[::1]:8080/a", "[::1]:8080"},
	} {
		var got []string
		o := options()
		o.DialContext = func(_ context.Context, _, address string) (net.Conn, error) {
			got = append(got, address)
			return nil, errDialed
		}
		_, _ = Get(t.Context(), tc.server, tc.url, Origins{}, o)
		if s := strings.Join(got, " "); s != tc.want {
			t.Errorf("Get(%q) dialed %q, want %q", tc.url, s, tc.want)
		}
	}
}

// B3: http is fetched from a loopback server, over a real connection; a
// localhost name needs no resolver.
func TestLoopbackHTTP(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer s.Close()
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"127.0.0.1", "localhost", "x.localhost"} {
		got, err := Get(t.Context(), "ws://"+host+":"+port+"/ws", "http://"+host+":"+port+"/a", Origins{}, options())
		if err != nil || string(got) != "ok" {
			t.Errorf("%s: Get = %q, %v", host, got, err)
		}
	}
}

func TestRequestCarriesNothing(t *testing.T) {
	var headers []http.Header
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { proxied.Add(1) }))
	defer proxy.Close()
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "ALL_PROXY"} {
		t.Setenv(name, proxy.URL)
	}
	s, _, o := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		headers = append(headers, r.Header.Clone())
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "s3cr3t"})
	})
	// The test certificate is for example.com, which is not loopback, so a
	// proxy from the environment would be used for it.
	o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != "example.com:443" {
			t.Errorf("dialed %q", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
	}
	for range 2 {
		if _, err := Get(t.Context(), "wss://example.com/ws", "https://example.com/a", Origins{}, o); err != nil {
			t.Fatal(err)
		}
	}
	if len(headers) != 2 || proxied.Load() != 0 {
		t.Fatalf("%d requests, %d to the proxy", len(headers), proxied.Load())
	}
	for _, h := range headers {
		for _, name := range []string{"Cookie", "Authorization", "Proxy-Authorization", "Referer", "Accept-Encoding", "Origin"} {
			if v := h.Get(name); v != "" {
				t.Errorf("%s: %q", name, v)
			}
		}
	}
}

func TestRedirectsNotFollowed(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		var target atomic.Int32
		s, server, o := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/a" {
				target.Add(1)
				return
			}
			http.Redirect(w, r, "/elsewhere", code)
		})
		if _, err := Get(t.Context(), server, s.URL+"/a", Origins{}, o); !errors.Is(err, ErrRedirect) {
			t.Errorf("%d: %v", code, err)
		}
		if target.Load() != 0 {
			t.Errorf("%d: the redirect was followed", code)
		}
	}
}

type counting struct {
	r io.Reader
	n int
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

func TestReadBodyLimit(t *testing.T) {
	const max = 1000
	for _, tc := range []struct {
		name   string
		body   io.Reader
		stated int64
		err    error
		read   int
	}{
		{"stated over", endless{}, max + 1, ErrTooLarge, 0},
		{"no length", endless{}, -1, ErrTooLarge, max + 1},
		{"a false length", endless{}, 10, ErrTooLarge, max + 1},
		{"exactly the limit", strings.NewReader(strings.Repeat("x", max)), max, nil, max},
		{"exactly, no length", strings.NewReader(strings.Repeat("x", max)), -1, nil, max},
		{"one over", strings.NewReader(strings.Repeat("x", max+1)), -1, ErrTooLarge, max + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &counting{r: tc.body}
			got, err := readBody(c, tc.stated, max)
			if !errors.Is(err, tc.err) || c.n != tc.read {
				t.Errorf("err %v after %d bytes, want %v after %d", err, c.n, tc.err, tc.read)
			}
			if tc.err == nil && len(got) != tc.read {
				t.Errorf("%d bytes returned", len(got))
			}
		})
	}
}

func TestLimitsOverTheWire(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		size int
		long bool // state the length
		want string
	}{
		{"at the limit", 200, 100, true, ""},
		{"stated over", 200, 101, true, "too large"},
		{"over, no length", 200, 101, false, "too large"},
		{"status first", 404, 101, true, "the server says 404"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, server, o := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.long {
					w.Header().Set("Content-Length", strconv.Itoa(tc.size))
				}
				w.WriteHeader(tc.code)
				if !tc.long {
					w.(http.Flusher).Flush()
				}
				_, _ = w.Write(bytes.Repeat([]byte("x"), tc.size))
			})
			o.MaxBytes = 100
			_, err := Get(t.Context(), server, s.URL+"/a", Origins{}, o)
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tc.want {
				t.Errorf("err %q, want %q", got, tc.want)
			}
		})
	}
}

// An answer's headers are held in memory before anything of it is looked at:
// they have a limit of their own.
func TestHeaderLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		size int
		want error
	}{
		{"ordinary", 200, 32 << 10, nil},
		{"too many", 200, 2 * maxHeaderBytes, ErrNoAnswer},
		{"too many, no 200", 404, 2 * maxHeaderBytes, ErrNoAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, server, o := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) {
				for i := range tc.size / 10 { // "h12345: \r\n"
					w.Header().Set("H"+strconv.Itoa(10000+i), "")
				}
				w.WriteHeader(tc.code)
			})
			if _, err := Get(t.Context(), server, s.URL+"/a", Origins{}, o); !errors.Is(err, tc.want) {
				t.Errorf("err %v, want %v", err, tc.want)
			}
		})
	}
}

func TestCallerContext(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	s, server, o := tlsServer(t, func(http.ResponseWriter, *http.Request) {
		started <- struct{}{}
		<-release
	})
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-started
		cancel()
	}()
	if _, err := Get(ctx, server, s.URL+"/a", Origins{}, o); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
	// The caller's own deadline is the caller's context ending too.
	short, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	if _, err := Get(short, server, s.URL+"/a", Origins{}, o); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
}

func TestRedact(t *testing.T) {
	inner := errors.New("parse /s3cr3t?key=k: bad")
	for _, tc := range []struct {
		name string
		err  error
		want string
		is   error
	}{
		{"a URL error", &url.Error{Op: "Get", URL: "https://u:p@chat.example/s3cr3t?key=k", Err: inner}, "Get https://chat.example: failed", nil},
		{"wrapped", errors.Join(errors.New("x"), &url.Error{Op: "Put", URL: "https://chat.example/s3cr3t", Err: inner}), "Put https://chat.example: failed", nil},
		{"a cancel", &url.Error{Op: "Get", URL: "https://chat.example/s3cr3t", Err: context.Canceled}, "Get https://chat.example: context canceled", context.Canceled},
		{"unparsable", &url.Error{Op: "parse", URL: "https://[s3cr3t", Err: inner}, "parse a server: failed", nil},
		{"relative", &url.Error{Op: "Get", URL: "/s3cr3t", Err: inner}, "Get a server: failed", nil},
		{"another error", ErrNoAnswer, "no answer", ErrNoAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.err)
			if got.Error() != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
			if tc.is != nil && !errors.Is(got, tc.is) {
				t.Errorf("is not %v", tc.is)
			}
			for e := got; e != nil; e = errors.Unwrap(e) {
				if strings.Contains(e.Error(), "s3cr3t") {
					t.Errorf("holds the path: %q", e)
				}
			}
		})
	}
	if Redact(nil) != nil {
		t.Error("nil")
	}
}

func FuzzCheck(f *testing.F) {
	for _, tc := range checkCases {
		f.Add(tc.server, "https://media.example\nhttp://localhost:8081", tc.url)
	}
	for _, tc := range originCases {
		f.Add("wss://chat.example/ws", tc.entry, tc.url)
	}
	f.Add("ws://127.0.0.1:8080/", "http://localhost:8081", "http://localhost:8081/a")
	f.Add("wss://chat.example/", "https://[2001:db8::1]:8443", "https://[2001:db8:0::1]:8443/a")
	f.Fuzz(func(t *testing.T, server, entries, raw string) {
		lines := strings.Split(entries, "\n")
		list := NewOrigins(lines)
		u, own, err := target(server, raw, list)
		if err != nil {
			if !errors.Is(err, ErrNoPreview) && !errors.Is(err, ErrNotSecure) {
				t.Fatalf("error %v", err)
			}
			return
		}
		// What may be fetched goes to the server's own host or to a listed
		// one that counts, without credentials, over https unless it and
		// the server are loopback.
		s, perr := url.Parse(server)
		if perr != nil || u.User != nil {
			t.Fatalf("target(%q, %q) = %q", server, raw, u)
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && addr.IsLoopback(u.Hostname()) && addr.IsLoopback(s.Hostname())) {
			t.Fatalf("scheme %q for %q", u.Scheme, server)
		}
		if addr.IsLoopback(u.Hostname()) && !addr.IsLoopback(s.Hostname()) && u.Host != s.Host {
			t.Fatalf("loopback %q for %q", u, server)
		}
		atOwn := u.Host == s.Host && u.Scheme == map[string]string{"wss": "https", "ws": "http"}[s.Scheme]
		if own != atOwn {
			t.Fatalf("target(%q, %q, %q) = %q, own %v", server, entries, raw, u, own)
		}
		if own {
			return
		}
		got, ok := parseOrigin(u.Scheme + "://" + u.Host)
		listed := false
		for _, e := range lines {
			k, ok := parseOrigin(e)
			listed = listed || ok && k == got
		}
		if !ok || !listed {
			t.Fatalf("target(%q, %q, %q) = %q, not listed", server, entries, raw, u)
		}
	})
}
