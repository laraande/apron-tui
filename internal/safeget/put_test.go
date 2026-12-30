package safeget

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// memFile is a File in memory. size, when not 0, is what Stat says instead
// of the data's length; read, when set, stands in for the file's ReadAt.
type memFile struct {
	data  []byte
	size  atomic.Int64
	reads atomic.Int64
	read  func(p []byte, off int64) (int, error)
	stat  func() // runs before Stat answers
}

func newMem(n int) *memFile {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i % 251)
	}
	return &memFile{data: b}
}

func (f *memFile) ReadAt(p []byte, off int64) (int, error) {
	f.reads.Add(1)
	if f.read != nil {
		return f.read(p, off)
	}
	return bytes.NewReader(f.data).ReadAt(p, off)
}

func (f *memFile) Stat() (fs.FileInfo, error) {
	if f.stat != nil {
		f.stat()
	}
	n := f.size.Load()
	if n == 0 {
		n = int64(len(f.data))
	}
	return fakeInfo{n}, nil
}

type fakeInfo struct{ n int64 }

func (i fakeInfo) Name() string     { return "f" }
func (i fakeInfo) Size() int64      { return i.n }
func (fakeInfo) Mode() fs.FileMode  { return 0o600 }
func (fakeInfo) ModTime() time.Time { return time.Time{} }
func (fakeInfo) IsDir() bool        { return false }
func (fakeInfo) Sys() any           { return nil }

// short are limits a test can wait for; long enough not to end a write that
// works on a busy machine.
func short() PutOptions {
	return PutOptions{ConnectTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second,
		ReasonTimeout: 5 * time.Second, AnswerWait: 500 * time.Millisecond}
}

const secretPath = "/w/4c7a9e1b-secret-token"
const secretQuery = "sig=Zr8Tq1abcdef&x=1"

// put sends f to the server and gives the error.
func put(t *testing.T, ctx context.Context, server, url string, f File, o PutOptions, p *Progress) error {
	t.Helper()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return Put(ctx, server, url, f, fi.Size(), o, p)
}

// sentAll is p's count once it reaches size, or after 5 s: a 2xx can come a
// moment before the last write is counted (N206).
func sentAll(p *Progress, size int64) int64 {
	for end := time.Now().Add(5 * time.Second); p.Sent() < size && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	return p.Sent()
}

// httpPut is an HTTP server on loopback, its Apron address and a write URL.
func httpPut(t *testing.T, h http.HandlerFunc) (server, writeURL string) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http") + "/ws", s.URL + secretPath + "?" + secretQuery
}

// rawPut is a server that hands each connection to h, with the request's
// headers read, over TLS or not.
func rawPut(t *testing.T, h func(c net.Conn, r *bufio.Reader)) (server, writeURL string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return rawPutOn(t, l, h)
}

// rawPutOn is rawPut on the listener l, which it closes.
func rawPutOn(t *testing.T, l net.Listener, h func(c net.Conn, r *bufio.Reader)) (server, writeURL string) {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if line == "\r\n" {
						break
					}
				}
				h(c, r)
			}()
		}
	}()
	a := l.Addr().String()
	return "ws://" + a + "/ws", "http://" + a + secretPath + "?" + secretQuery
}

// answerAll reads the body of n bytes and writes the answer.
func answerAll(n int, answer string) func(net.Conn, *bufio.Reader) {
	return func(c net.Conn, r *bufio.Reader) {
		if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
			return
		}
		_, _ = io.WriteString(c, answer)
		_, _ = io.Copy(io.Discard, r)
	}
}

// drain holds the connection, reading what comes, and never answers.
func drain(_ net.Conn, r *bufio.Reader) { _, _ = io.Copy(io.Discard, r) }

func reply(status, contentType, body string) string {
	return fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		status, contentType, len(body), body)
}

// countingDial counts the dials and refuses them.
func countingDial(n *atomic.Int32) func(context.Context, string, string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) {
		n.Add(1)
		return nil, errDialed
	}
}

// longURL is a write URL on chat.example of n bytes.
func longURL(n int) string {
	const start = "https://chat.example/w/"
	return start + strings.Repeat("a", n-len(start))
}

// N23 (B12): a write goes to the server's own origin only; anything else is
// refused with nothing dialed.
func TestN23_WriteOnlyToTheServersOwnOrigin(t *testing.T) {
	other := func(origin string) error { return &OtherOriginError{origin} }
	for _, tc := range []struct {
		name, server, url string
		want              error // nil: dialed
	}{
		{"own origin", "wss://chat.example/ws", "https://chat.example/w/a", nil},
		{"own origin, port written", "wss://chat.example/ws", "https://chat.example:443/w/a", nil},
		{"loopback http", "ws://localhost:8080/ws", "http://localhost:8080/w/a", nil},
		{"other host", "wss://chat.example/ws", "https://uploads.example/w/a", other("https://uploads.example")},
		{"an ext:media origin", "wss://chat.example/ws", "https://media.chat.example/w/a", other("https://media.chat.example")},
		{"other port", "wss://chat.example/ws", "https://chat.example:8443/w/a", other("https://chat.example:8443")},
		{"other scheme", "wss://chat.example/ws", "http://chat.example/w/a", other("http://chat.example")},
		{"other loopback name", "ws://localhost:8080/ws", "http://127.0.0.1:8080/w/a", other("http://127.0.0.1:8080")},
		{"https for ws", "ws://localhost:8080/ws", "https://localhost:8080/w/a", other("https://localhost:8080")},
		{"relative", "wss://chat.example/ws", "/w/a", ErrNoWriteURL},
		{"scheme-relative", "wss://chat.example/ws", "//chat.example/w/a", ErrNoWriteURL},
		{"user name", "wss://chat.example/ws", "https://u@chat.example/w/a", ErrNoWriteURL},
		{"user name elsewhere", "wss://chat.example/ws", "https://u:p@other.example/w/a", ErrNoWriteURL},
		{"empty", "wss://chat.example/ws", "", ErrNoWriteURL},
		{"not http", "wss://chat.example/ws", "file:///etc/passwd", ErrNoWriteURL},
		{"websocket", "wss://chat.example/ws", "wss://chat.example/w/a", ErrNoWriteURL},
		{"opaque", "wss://chat.example/ws", "https:chat.example/w/a", ErrNoWriteURL},
		{"bad port", "wss://chat.example/ws", "https://chat.example:99999/w/a", ErrNoWriteURL},
		{"http from a remote ws server", "ws://chat.example/ws", "http://chat.example/w/a", ErrNotSecure},
		{"as long as may be", "wss://chat.example/ws", longURL(maxWriteURL), nil},
		{"too long", "wss://chat.example/ws", longURL(maxWriteURL + 1), ErrNoWriteURL},
		{"too long, elsewhere", "wss://chat.example/ws", "https://uploads.example/w/" + strings.Repeat("a", maxWriteURL), ErrNoWriteURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dials atomic.Int32
			o := short()
			o.DialContext = countingDial(&dials)
			var p Progress
			err := Put(t.Context(), tc.server, tc.url, newMem(3), 3, o, &p)
			if tc.want == nil {
				if dials.Load() == 0 || !errors.Is(err, ErrNoAnswer) {
					t.Errorf("%d dials, %v; want dialed", dials.Load(), err)
				}
				return
			}
			var oo *OtherOriginError
			if dials.Load() != 0 || p.Began() {
				t.Errorf("%d dials for a refused URL", dials.Load())
			}
			if errors.As(tc.want, &oo) {
				var got *OtherOriginError
				if !errors.As(err, &got) || *got != *oo {
					t.Errorf("%v, want %v", err, tc.want)
				}
			} else if !errors.Is(err, tc.want) {
				t.Errorf("%v, want %v", err, tc.want)
			}
		})
	}
}

func TestPutOtherOriginNamesNoPath(t *testing.T) {
	err := Put(t.Context(), "wss://chat.example/ws",
		"https://uploads.example:8443"+secretPath+"?"+secretQuery+"#frag", newMem(1), 1, short(), nil)
	if want := "the server wants the file at https://uploads.example:8443"; err == nil || err.Error() != want {
		t.Errorf("%v, want %q", err, want)
	}
}

type request struct {
	method string
	header http.Header
	length int64
	coding []string
	body   []byte
}

func TestPutRequest(t *testing.T) {
	for _, tc := range []struct {
		name, contentType string
		size              int
	}{
		{"a file", "image/png", 100 << 10},
		{"no type", "", 10},
		{"an empty file", "text/plain", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := make(chan request, 1)
			s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				got <- request{r.Method, r.Header, r.ContentLength, r.TransferEncoding, b}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer s.Close()
			o := short()
			o.ContentType = tc.contentType
			o.RootCAs = x509.NewCertPool()
			o.RootCAs.AddCert(s.Certificate())
			f := newMem(tc.size)
			var p Progress
			err := put(t, t.Context(), "wss"+strings.TrimPrefix(s.URL, "https")+"/ws", s.URL+secretPath, f, o, &p)
			if err != nil {
				t.Fatal(err)
			}
			r := <-got
			if r.method != http.MethodPut || !bytes.Equal(r.body, f.data) || r.length != int64(tc.size) || len(r.coding) != 0 {
				t.Errorf("%s, %d bytes, length %d, coding %q", r.method, len(r.body), r.length, r.coding)
			}
			if got := r.header.Get("Content-Length"); got != strconv.Itoa(tc.size) {
				t.Errorf("Content-Length %q", got)
			}
			if ct, ok := r.header["Content-Type"]; tc.contentType == "" && ok || tc.contentType != "" && (!ok || ct[0] != tc.contentType) {
				t.Errorf("Content-Type %q, want %q", ct, tc.contentType)
			}
			for _, h := range []string{"Cookie", "Authorization", "Referer", "Expect", "Accept-Encoding", "Proxy-Authorization"} {
				if v, ok := r.header[h]; ok {
					t.Errorf("sent %s: %q", h, v)
				}
			}
			if n := sentAll(&p, int64(tc.size)); n != int64(tc.size) || !p.Began() {
				t.Errorf("sent %d, begun %v", n, p.Began())
			}
		})
	}
}

func TestPutCertificate(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer s.Close()
	var p Progress
	err := Put(t.Context(), "wss"+strings.TrimPrefix(s.URL, "https")+"/ws", s.URL+secretPath, newMem(5), 5, short(), &p)
	if !errors.Is(err, ErrCertificate) || p.Began() {
		t.Errorf("%v, begun %v", err, p.Began())
	}
}

func TestPutRedirectNotFollowed(t *testing.T) {
	var elsewhere atomic.Int32
	to := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer to.Close()
	for _, code := range []int{301, 302, 303, 307, 308, 300, 304} {
		var hits atomic.Int32
		server, u := httpPut(t, func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			w.Header().Set("Location", to.URL+"/other")
			w.WriteHeader(code)
		})
		err := put(t, t.Context(), server, u, newMem(10), short(), nil)
		if !errors.Is(err, ErrRedirect) || hits.Load() != 1 {
			t.Errorf("%d: %v, %d requests", code, err, hits.Load())
		}
	}
	if n := elsewhere.Load(); n != 0 {
		t.Errorf("%d requests to where the redirect pointed", n)
	}
}

// watched is a connection that counts what it takes, a little at a time when
// slow.
type watched struct {
	net.Conn
	taken *atomic.Int64
	slow  time.Duration
}

func (c watched) Write(p []byte) (int, error) {
	time.Sleep(c.slow)
	n, err := c.Conn.Write(p)
	c.taken.Add(int64(n))
	return n, err
}

func watchedDial(taken *atomic.Int64, slow time.Duration) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return watched{c, taken, slow}, nil
	}
}

// C17 (B13): the file is read as it is sent.
func TestPutReadsAsItSends(t *testing.T) {
	const size = 32 << 20
	server, u := httpPut(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
	f := newMem(size)
	var taken atomic.Int64
	var ahead atomic.Int64
	f.read = func(p []byte, off int64) (int, error) {
		if d := off + int64(len(p)) - taken.Load(); d > ahead.Load() {
			ahead.Store(d)
		}
		return bytes.NewReader(f.data).ReadAt(p, off)
	}
	o := short()
	o.DialContext = watchedDial(&taken, 0)
	if err := put(t, t.Context(), server, u, f, o, nil); err != nil {
		t.Fatal(err)
	}
	if a := ahead.Load(); a > 256<<10 {
		t.Errorf("read %d bytes ahead of the connection", a)
	}
}

// C18 (B14): a file that changes size while it is sent fails, and the server
// never gets the whole length.
func TestPutFileChanges(t *testing.T) {
	const size = 1 << 20
	for _, tc := range []struct {
		name string
		to   int64
		cut  bool // the data itself ends early
		fail bool // the read fails
		want error
	}{
		{"grows", size + 1, false, false, ErrFileChanged},
		{"shrinks", size / 2, true, false, ErrFileChanged},
		{"cannot be read", size, false, true, ErrFileRead},
	} {
		for _, n := range []int{size, 100} {
			t.Run(fmt.Sprintf("%s, %d bytes", tc.name, n), func(t *testing.T) {
				got := make(chan int64, 1)
				server, u := httpPut(t, func(w http.ResponseWriter, r *http.Request) {
					m, _ := io.Copy(io.Discard, r.Body)
					got <- m
				})
				f := newMem(n)
				f.read = func(p []byte, off int64) (int, error) {
					switch {
					case tc.fail:
						return 0, errors.New("input/output error")
					case tc.cut:
						f.size.Store(int64(n / 2))
						return bytes.NewReader(f.data[:n/2]).ReadAt(p, off)
					}
					f.size.Store(int64(n) + tc.to - size)
					return bytes.NewReader(f.data).ReadAt(p, off)
				}
				var p Progress
				err := Put(t.Context(), server, u, f, int64(n), short(), &p)
				if !errors.Is(err, tc.want) {
					t.Fatalf("%v, want %v", err, tc.want)
				}
				if p.Sent() >= int64(n) {
					t.Errorf("sent %d of %d", p.Sent(), n)
				}
				select {
				case m := <-got:
					if m >= int64(n) {
						t.Errorf("the server got %d of %d bytes", m, n)
					}
				case <-time.After(time.Second):
				}
			})
		}
	}
	for _, n := range []int{10, 0} {
		var dials atomic.Int32
		o := short()
		o.DialContext = countingDial(&dials)
		f := newMem(n)
		f.size.Store(int64(n + 1))
		err := Put(t.Context(), "ws://localhost:1/ws", "http://localhost:1/w", f, int64(n), o, nil)
		if !errors.Is(err, ErrFileChanged) || dials.Load() != 0 {
			t.Errorf("changed before the start, %d bytes: %v, %d dials", n, err, dials.Load())
		}
	}
}

// within runs a write and fails the test when it takes over 20 s.
func within(t *testing.T, f func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("the write did not end")
		return nil
	}
}

// blockedDial never connects.
func blockedDial(ctx context.Context, _, _ string) (net.Conn, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// C19 (B15).
func TestPutTimeLimits(t *testing.T) {
	const big = 64 << 20
	t.Run("connecting", func(t *testing.T) {
		o := short()
		o.ConnectTimeout, o.DialContext = 100*time.Millisecond, blockedDial
		var p Progress
		err := within(t, func() error {
			return Put(t.Context(), "ws://localhost:1/ws", "http://localhost:1/w", newMem(1), 1, o, &p)
		})
		if !errors.Is(err, ErrNoAnswer) || p.Began() {
			t.Errorf("%v, begun %v", err, p.Began())
		}
	})
	t.Run("a handshake that stalls", func(t *testing.T) {
		server, u := rawPut(t, drain)
		o := short()
		o.ConnectTimeout = 100 * time.Millisecond
		err := within(t, func() error {
			return Put(t.Context(), "wss"+strings.TrimPrefix(server, "ws"), "https"+strings.TrimPrefix(u, "http"), newMem(1), 1, o, nil)
		})
		if !errors.Is(err, ErrNoAnswer) {
			t.Error(err)
		}
	})
	t.Run("a server that stops taking bytes", func(t *testing.T) {
		release := make(chan struct{})
		server, u := rawPut(t, func(net.Conn, *bufio.Reader) { <-release })
		defer close(release)
		o := short()
		o.IdleTimeout = 300 * time.Millisecond
		err := within(t, func() error { return put(t, t.Context(), server, u, newMem(big), o, nil) })
		if !errors.Is(err, ErrNoAnswer) {
			t.Error(err)
		}
	})
	t.Run("no answer", func(t *testing.T) {
		server, u := rawPut(t, drain)
		o := short()
		o.IdleTimeout = 300 * time.Millisecond
		err := within(t, func() error { return put(t, t.Context(), server, u, newMem(10), o, nil) })
		if !errors.Is(err, ErrNoAnswer) {
			t.Error(err)
		}
	})
	t.Run("only 1xx answers", func(t *testing.T) {
		server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
			for range 1000 {
				if _, err := io.WriteString(c, "HTTP/1.1 102 Processing\r\n\r\n"); err != nil {
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
		o := short()
		o.IdleTimeout = 300 * time.Millisecond
		err := within(t, func() error { return put(t, t.Context(), server, u, newMem(10), o, nil) })
		if !errors.Is(err, ErrNoAnswer) {
			t.Error(err)
		}
	})
	t.Run("a 1xx then the answer", func(t *testing.T) {
		server, u := rawPut(t, answerAll(10, "HTTP/1.1 100 Continue\r\n\r\n"+reply("413 Too Large", "text/plain", "no")))
		var re *RefusedError
		if err := put(t, t.Context(), server, u, newMem(10), short(), nil); !errors.As(err, &re) || re.Code != 413 || re.Reason != "no" {
			t.Error(err)
		}
	})
	t.Run("a slow server that keeps taking", func(t *testing.T) {
		server, u := httpPut(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
		o := short()
		o.IdleTimeout = 500 * time.Millisecond
		var taken atomic.Int64
		o.DialContext = watchedDial(&taken, 60*time.Millisecond)
		start := time.Now()
		if err := within(t, func() error { return put(t, t.Context(), server, u, newMem(1<<20), o, nil) }); err != nil {
			t.Error(err)
		}
		if d := time.Since(start); d < o.IdleTimeout {
			t.Errorf("took %v, not longer than the limit", d)
		}
	})
	t.Run("a reason a byte at a time", func(t *testing.T) {
		server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
			_, _ = io.WriteString(c, "HTTP/1.1 413 No\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\n")
			for range 100 {
				time.Sleep(50 * time.Millisecond)
				if _, err := io.WriteString(c, "x"); err != nil {
					return
				}
			}
		})
		o := short()
		o.ReasonTimeout = 300 * time.Millisecond
		var re *RefusedError
		err := within(t, func() error { return put(t, t.Context(), server, u, newMem(10), o, nil) })
		if !errors.As(err, &re) || re.Code != 413 || re.Reason != "" {
			t.Error(err)
		}
	})
}

// C19 (B15): a server on a slow line that reads steadily gets the whole file,
// though the connection has taken the last of it long before. The time limit
// is counted from what the connection takes, so what it holds must be
// bounded. The server reads 1 MiB each second by the clock, making up for a
// pause of the machine: what may be on its way (512 KiB held, and up to about
// as much below it) takes 1 of the 3 seconds. All of the file would take 4.
// On Linux it may pass without the bound: TestPutSendBuffer is the guard there.
func TestPutSlowLine(t *testing.T) {
	const size, perSecond = 4 << 20, 1 << 20
	// A small receive buffer, set before the connection is made, so that its
	// window is small from the start.
	lc := net.ListenConfig{Control: func(_, _ string, rc syscall.RawConn) error {
		var serr error
		err := rc.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 64<<10)
		})
		return errors.Join(err, serr)
	}}
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var got atomic.Int64
	server, u := rawPutOn(t, l, func(c net.Conn, r *bufio.Reader) {
		for start := time.Now(); got.Load() < size; time.Sleep(10 * time.Millisecond) {
			due := min(int64(time.Since(start).Seconds()*perSecond), size)
			n, err := io.CopyN(io.Discard, r, due-got.Load())
			if got.Add(n); err != nil {
				return
			}
		}
		_, _ = io.WriteString(c, "HTTP/1.1 204 No Content\r\n\r\n")
	})
	o := short()
	o.IdleTimeout = 3 * time.Second
	o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err == nil && runtime.GOOS == "darwin" {
			// As large as macOS lets it grow by itself on a real line, but
			// not over loopback. On Linux a buffer set here could only be
			// smaller than the one it starts with.
			err = c.(*net.TCPConn).SetWriteBuffer(4 << 20)
		}
		return c, err
	}
	if err := within(t, func() error { return put(t, t.Context(), server, u, newMem(size), o, nil) }); err != nil {
		t.Errorf("%v; the server had read %d of %d and was reading on", err, got.Load(), size)
	}
}

// buffered is a TCP connection that notes the send buffer it is given.
type buffered struct {
	*net.TCPConn
	set *atomic.Int64
	err error
}

func (c buffered) SetWriteBuffer(n int) error {
	c.set.Store(int64(n))
	if c.err != nil {
		return c.err
	}
	return c.TCPConn.SetWriteBuffer(n)
}

// C19 (B15): the write's connection has a bounded send buffer, under TLS too,
// and one that can't be set does not fail the write.
func TestPutSendBuffer(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
	plain, secure := httptest.NewServer(ok), httptest.NewTLSServer(ok)
	defer plain.Close()
	defer secure.Close()
	roots := x509.NewCertPool()
	roots.AddCert(secure.Certificate())
	for _, tc := range []struct {
		name string
		s    *httptest.Server
		err  error
	}{
		{"http", plain, nil}, {"https", secure, nil}, {"not set", plain, errors.New("no buffer space")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var set atomic.Int64
			o := short()
			o.RootCAs = roots
			o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, address)
				if err != nil {
					return nil, err
				}
				return buffered{c.(*net.TCPConn), &set, tc.err}, nil
			}
			err := put(t, t.Context(), "ws"+strings.TrimPrefix(tc.s.URL, "http")+"/ws", tc.s.URL+secretPath, newMem(100), o, nil)
			if err != nil || set.Load() != 512<<10 {
				t.Errorf("%v, a send buffer of %d", err, set.Load())
			}
		})
	}
}

// C20 (B16). N206: a reason only from text/plain, 101 a refusal.
func TestN206_PutAnswers(t *testing.T) {
	long := strings.Repeat("a", maxReason+1)
	full := strings.Repeat("a", maxReason)
	refused := func(code int, reason string) error { return &RefusedError{code, reason} }
	for _, tc := range []struct {
		name, answer string
		want         error
	}{
		{"200", reply("200 OK", "text/plain", "body not read"), nil},
		{"201", reply("201 Created", "text/plain", ""), nil},
		{"204", "HTTP/1.1 204 No Content\r\n\r\n", nil},
		{"299", reply("299 Fine", "text/plain", ""), nil},
		{"413", reply("413 Too Large", "text/plain; charset=utf-8", "This upload is limited to 5 bytes\n"), refused(413, "This upload is limited to 5 bytes\n")},
		{"invalid UTF-8", reply("500 No", "text/plain", "a\xffb"), refused(500, "a\uFFFDb")},
		{"HTML", reply("502 Bad Gateway", "text/html", "<p>nginx</p>"), refused(502, "")},
		{"no type", "HTTP/1.1 403 No\r\nContent-Length: 2\r\n\r\nno", refused(403, "")},
		{"as long as may be", reply("500 No", "text/plain", full), refused(500, full)},
		{"over 4 KiB", reply("500 No", "text/plain", long), refused(500, "")},
		{"cut off", "HTTP/1.1 500 No\r\nContent-Type: text/plain\r\nContent-Length: 50\r\n\r\ncut", refused(500, "")},
		{"a chunk cut off", "HTTP/1.1 500 No\r\nContent-Type: text/plain\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nab", refused(500, "")},
		{"101", "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: x\r\nContent-Type: text/plain\r\n\r\nhi", refused(101, "")},
		{"101 without an upgrade", "HTTP/1.1 101 Switching Protocols\r\nContent-Type: text/plain\r\n\r\nhi", refused(101, "")},
		{"not HTTP", "nonsense\r\n\r\n", ErrNoAnswer},
		{"a bad header", "HTTP/1.1 200 OK\r\nbad header\r\n\r\n", ErrNoAnswer},
		{"headers over the limit", "HTTP/1.1 200 OK\r\nX: " + strings.Repeat("a", maxHeaderBytes) + "\r\n\r\n", ErrNoAnswer},
		{"nothing", "", ErrNoAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 10)
				_, _ = io.WriteString(c, tc.answer)
			})
			err := within(t, func() error { return put(t, t.Context(), server, u, newMem(10), short(), nil) })
			var want *RefusedError
			if errors.As(tc.want, &want) {
				var got *RefusedError
				if !errors.As(err, &got) || *got != *want {
					t.Errorf("%v %+v, want %+v", err, got, want)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Errorf("%v, want %v", err, tc.want)
			}
		})
	}
}

// refusing is a connection that takes the headers and no more, with the
// answer, if any, there to read.
type refusing struct {
	mu     sync.Mutex
	answer *strings.Reader
	writes int
	closed chan struct{}
	once   sync.Once
}

func (c *refusing) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writes++; c.writes == 1 {
		return len(p), nil
	}
	return 0, errors.New("write: broken pipe")
}

func (c *refusing) Read(p []byte) (int, error) {
	if c.answer == nil {
		<-c.closed
		return 0, net.ErrClosed
	}
	// The answer is read after the write has failed.
	time.Sleep(time.Duration(rand.IntN(3)) * time.Millisecond)
	c.mu.Lock()
	defer c.mu.Unlock()
	n, err := c.answer.Read(p)
	return n, err
}

func (c *refusing) Close() error                   { c.once.Do(func() { close(c.closed) }); return nil }
func (*refusing) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (*refusing) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (*refusing) SetDeadline(time.Time) error      { return nil }
func (*refusing) SetReadDeadline(time.Time) error  { return nil }
func (*refusing) SetWriteDeadline(time.Time) error { return nil }

// C21 (B20).
func TestPutAnswerWhenNoMoreIsTaken(t *testing.T) {
	run := func(answer string, o PutOptions) error {
		o.DialContext = func(context.Context, string, string) (net.Conn, error) {
			c := &refusing{closed: make(chan struct{})}
			if answer != "" {
				c.answer = strings.NewReader(answer)
			}
			return c, nil
		}
		return Put(t.Context(), "ws://localhost:1/ws", "http://localhost:1/w", newMem(1<<20), 1<<20, o, nil)
	}
	for i := range 200 {
		err := run(reply("413 Too Large", "text/plain", "too large"), short())
		var re *RefusedError
		if !errors.As(err, &re) || re.Code != 413 || re.Reason != "too large" {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	o := short()
	o.AnswerWait = 200 * time.Millisecond
	start := time.Now()
	err := within(t, func() error { return run("", o) })
	if d := time.Since(start); !errors.Is(err, ErrNoAnswer) || d < o.AnswerWait {
		t.Errorf("%v after %v", err, d)
	}
}

// answering is a connection that takes all it is given and answers while the
// body is sent. A write it took after the headers returns only once the
// answer was read, so that the body is asked for more after that.
type answering struct {
	refusing
	sending, read chan struct{}
	sent, readOne sync.Once
}

func (c *answering) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.writes++
	first := c.writes == 1
	c.mu.Unlock()
	if !first {
		c.sent.Do(func() { close(c.sending) })
		<-c.read
		time.Sleep(20 * time.Millisecond)
	}
	return len(p), nil
}

func (c *answering) Read(p []byte) (int, error) {
	<-c.sending
	defer c.readOne.Do(func() { close(c.read) })
	return c.answer.Read(p)
}

// B15, B16: an early answer that Go's transport cannot read is no answer, and
// does not leave the write without an end. One that it can read, over the same
// connection, counts.
func TestPutEarlyUnreadableAnswer(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		code         int
	}{
		{"a bad length", "HTTP/1.1 413 Too Large\r\nContent-Length: abc\r\n\r\n", 0},
		{"a line with no colon", "HTTP/1.1 413 Too Large\r\nbad header\r\n\r\n", 0},
		{"an unknown coding", "HTTP/1.1 413 Too Large\r\nTransfer-Encoding: gzip\r\n\r\n", 0},
		{"a good one", reply("413 Too Large", "text/plain", "no"), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := short()
			// Longer than within waits: what ends the write is the short
			// grace after the connection closes, not this limit.
			o.IdleTimeout = time.Minute
			o.DialContext = func(context.Context, string, string) (net.Conn, error) {
				return &answering{refusing: refusing{closed: make(chan struct{}), answer: strings.NewReader(tc.answer)},
					sending: make(chan struct{}), read: make(chan struct{})}, nil
			}
			err := within(t, func() error {
				return Put(t.Context(), "ws://localhost:1/ws", "http://localhost:1/w", newMem(1<<20), 1<<20, o, nil)
			})
			var re *RefusedError
			switch {
			case tc.code == 0 && !errors.Is(err, ErrNoAnswer):
				t.Error(err)
			case tc.code != 0 && (!errors.As(err, &re) || re.Code != tc.code || re.Reason != "no"):
				t.Error(err)
			}
		})
	}
}

// B14, B19: the look at the file before the dial can hang too (a network
// mount). It holds up neither a cancel nor the time limit, and nothing is
// dialed.
func TestPutHungFirstLook(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
		want   error
	}{{"canceled", true, context.Canceled}, {"timed out", false, ErrFileRead}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := make(chan struct{})
			defer close(release)
			f := newMem(10)
			f.stat = func() {
				if tc.cancel {
					cancel()
				}
				<-release
			}
			var dials atomic.Int32
			o := short()
			o.DialContext = countingDial(&dials)
			if !tc.cancel {
				o.IdleTimeout = 100 * time.Millisecond
			}
			var p Progress
			err := within(t, func() error { return Put(ctx, "ws://localhost:1/ws", "http://localhost:1/w", f, 10, o, &p) })
			if !errors.Is(err, tc.want) || dials.Load() != 0 || p.Began() {
				t.Errorf("%v, want %v; %d dials, begun %v", err, tc.want, dials.Load(), p.Began())
			}
		})
	}
}

// B15: the idle limit is counted on the monotonic clock, so that setting the
// machine's time while a file is sent changes nothing.
func TestPutIdleIsMonotonic(t *testing.T) {
	w := newWrite(t.Context(), newMem(1), 1, &Progress{}, short())
	defer w.abort()
	w.took([]byte("x"))
	// Only a time with a monotonic reading prints one.
	if at := w.movedAt(); !strings.Contains(at.String(), " m=") || time.Since(at) > time.Minute {
		t.Errorf("%v has no monotonic reading", at)
	}
}

// N206: a 2xx counts also where it comes before the whole file is sent, and
// Progress says that it did.
func TestN206_EarlySuccess(t *testing.T) {
	const size = 64 << 20
	server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
		_, _ = io.CopyN(io.Discard, r, 100<<10)
		_, _ = io.WriteString(c, reply("200 OK", "text/plain", ""))
		time.Sleep(200 * time.Millisecond)
	})
	var p Progress
	err := within(t, func() error { return put(t, t.Context(), server, u, newMem(size), short(), &p) })
	if err != nil || p.Sent() == 0 || p.Sent() >= size {
		t.Errorf("%v, sent %d of %d", err, p.Sent(), size)
	}
}

// C22 (B17).
func TestPutReasonHoldingTheURL(t *testing.T) {
	const u = "https://chat.example/w/4c7a9e1b%2Dtok/file%20name-long/s?sig=Zr8Tq1%2Fabcdef&n=short&flagflagflag"
	parsed, err := writeTarget("wss://chat.example/ws", u)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{
		"/w/4c7a9e1b%2Dtok/file%20name-long/s",
		"/w/4c7a9e1b-tok/file name-long/s",
		"sig=Zr8Tq1%2Fabcdef&n=short&flagflagflag",
		"sig=Zr8Tq1/abcdef&n=short&flagflagflag",
		"4c7a9e1b%2Dtok", "4c7a9e1b-tok", "file%20name-long", "file name-long",
		"Zr8Tq1%2Fabcdef", "Zr8Tq1/abcdef", "flagflagflag",
	} {
		if got := reason("no write at "+leak+" now", u, parsed); got != "" {
			t.Errorf("%q is kept: %q", leak, got)
		}
	}
	for _, fine := range []string{
		"This upload is limited to 5 bytes", "the file is short", "/w/", "a/b", "sig", "n=other", "chat.example", "",
	} {
		if got := reason(fine, u, parsed); got != fine {
			t.Errorf("%q is dropped", fine)
		}
	}
	for _, bare := range []string{"https://chat.example/", "https://chat.example"} {
		p, err := writeTarget("wss://chat.example/ws", bare)
		if err != nil {
			t.Fatal(err)
		}
		if got := reason("a/b", bare, p); got != "a/b" {
			t.Errorf("%s: dropped for %q", bare, got)
		}
	}
	// Over the wire.
	for _, text := range []string{secretPath, "/w/4c7a\x1b[0m9e1b-secret-token"} {
		server, w := rawPut(t, answerAll(1, reply("403 No", "text/plain", "expired: "+text)))
		var re *RefusedError
		if err := put(t, t.Context(), server, w, newMem(1), short(), nil); !errors.As(err, &re) || re.Reason != "" || re.Code != 403 {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// C22 (B17): a secret that the caller's sanitizing would join again is found,
// whatever splits it and whichever way the caller draws the text.
func TestPutReasonSplitSecret(t *testing.T) {
	const u = "https://chat.example/w/4c7a9e1b-tok/file%20name-long?sig=Zr8Tq1abcdef"
	parsed, err := writeTarget("wss://chat.example/ws", u)
	if err != nil {
		t.Fatal(err)
	}
	padding := strings.Repeat("padding ", 200) // more than Line draws
	for name, split := range map[string]string{
		"SGR": "\x1b[0m", "OSC": "\x1b]0;title\a", "C1 CSI": "\u009b1m", "NUL": "\x00", "a lone CR": "\r",
		"DEL": "\x7f", "bidi": "\u202e", "BOM": "\ufeff", "zero width space": "\u200b", "a soft hyphen": "\u00ad",
		"two": "\x1b[1m\x1b[0m",
	} {
		for _, text := range []string{
			"no write at /w/4c7a" + split + "9e1b-tok/file%20n" + split + "ame-long now",
			"4c7a9e" + split + "1b-tok", "file name" + split + "-long",
			"sig=Zr8T" + split + "q1abcdef", padding + "Zr8" + split + "Tq1abcdef",
		} {
			if got := reason(text, u, parsed); got != "" {
				t.Errorf("%s: %q is kept", name, text)
			}
		}
		// Without a secret it is kept, as the server sent it.
		if fine := "too" + split + " large\tby\nfar"; reason(fine, u, parsed) != fine {
			t.Errorf("%s: %q is dropped", name, fine)
		}
	}
	// A tab is drawn as a space, which can make the unescaped form.
	if got := reason("file\tname-long", u, parsed); got != "" {
		t.Errorf("a tab: %q is kept", got)
	}
	// Two spaces in a row, which every form of one line makes one, and the
	// split past the cells of Line: only Block draws it whole.
	const spaced = "https://chat.example/w/my%20%20holiday.png"
	parsed, err = writeTarget("wss://chat.example/ws", spaced)
	if err != nil {
		t.Fatal(err)
	}
	far := strings.Repeat("padding ", 70)
	for name, text := range map[string]string{
		"a lone CR": far + "my  holi\rday.png", "SGR": far + "my  holi\x1b[0mday.png",
		"a CR and SGR": far + "my  ho\rli\x1b[0mday.png",
	} {
		if got := reason(text, spaced, parsed); got != "" {
			t.Errorf("two spaces, %s: %q is kept", name, got)
		}
	}
	// A mark after a sequence: Block draws a dotted circle before it.
	const marked = "https://chat.example/w/my%20%20cafe%CC%81.png"
	if parsed, err = writeTarget("wss://chat.example/ws", marked); err != nil {
		t.Fatal(err)
	}
	if got := reason(far+"my  cafe\x1b[0m\u0301.png", marked, parsed); got != "" {
		t.Errorf("two spaces, a mark: %q is kept", got)
	}
}

// S-M7 (B18): no error of a write holds the URL's path or query.
func TestPutErrorsHoldNoURL(t *testing.T) {
	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", name)
			return
		}
		for e := err; e != nil; e = errors.Unwrap(e) {
			s := e.Error() + fmt.Sprintf("%v %+v", e, e)
			for _, secret := range []string{"4c7a9e1b", "secret-token", "Zr8Tq1", "sig=", "/w/"} {
				if strings.Contains(s, secret) {
					t.Errorf("%s: %q holds %q", name, s, secret)
				}
			}
		}
	}
	run := func(server, u string, f *memFile, o PutOptions) error {
		return within(t, func() error { return Put(t.Context(), server, u, f, int64(len(f.data)), o, nil) })
	}
	u := "https://localhost:1" + secretPath + "?" + secretQuery
	check("other origin", run("wss://chat.example/ws", u, newMem(1), short()))
	check("not secure", run("ws://chat.example/ws", u, newMem(1), short()))
	check("bad URL", run("wss://localhost:1/ws", u+"\x7f", newMem(1), short()))
	o := short()
	o.DialContext = countingDial(new(atomic.Int32))
	check("refused dial", run("wss://localhost:1/ws", u, newMem(1), o))
	o = short()
	o.ConnectTimeout, o.DialContext = 50*time.Millisecond, blockedDial
	check("connect timeout", run("wss://localhost:1/ws", u, newMem(1), o))
	f := newMem(5)
	f.size.Store(6)
	check("changed", run("wss://localhost:1/ws", u, f, short()))
	f = newMem(5)
	f.read = func([]byte, int64) (int, error) { return 0, errors.New("boom " + secretPath) }
	server, w := rawPut(t, drain)
	check("read", run(server, w, f, short()))
	for _, answer := range []string{
		reply("403 No", "text/plain", secretPath), "HTTP/1.1 302 Found\r\nLocation: " + secretPath + "\r\n\r\n",
		"garbage " + secretPath + "\r\n\r\n", "HTTP/1.1 200 OK\r\n" + secretPath + "\r\n\r\n", "",
	} {
		server, w := rawPut(t, func(c net.Conn, r *bufio.Reader) {
			_, _ = io.CopyN(io.Discard, r, 3)
			_, _ = io.WriteString(c, answer)
		})
		check(fmt.Sprintf("answer %.20q", answer), run(server, w, newMem(3), short()))
	}
	ts := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer ts.Close()
	check("certificate", run("wss"+strings.TrimPrefix(ts.URL, "https")+"/ws", ts.URL+secretPath+"?"+secretQuery, newMem(1), short()))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check("canceled", Put(ctx, "wss://localhost:1/ws", u, newMem(1), 1, short(), nil))
}

// C24 (B17): the reason is kept apart, and the error's text holds the number
// alone.
func TestPutHostileReason(t *testing.T) {
	server, u := rawPut(t, answerAll(1, reply("413 No", "text/plain", hostile.All)))
	var re *RefusedError
	err := put(t, t.Context(), server, u, newMem(1), short(), nil)
	if !errors.As(err, &re) || re.Reason != strings.ToValidUTF8(hostile.All, "\uFFFD") {
		t.Fatalf("%v", err)
	}
	if got := err.Error(); got != "the server says 413" {
		t.Errorf("%q", got)
	}
	hostile.Check(t, "the error", err.Error(), nil)
}

// C25 (B19): the count only grows, and "begun" says whether the headers were
// written.
func TestPutProgress(t *testing.T) {
	const size = 4 << 20
	server, u := httpPut(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
	var p Progress
	stop := make(chan struct{})
	var sampled sync.WaitGroup
	sampled.Add(1)
	go func() {
		defer sampled.Done()
		var last int64
		for {
			n := p.Sent()
			if n < last || n > size {
				t.Errorf("sent %d after %d", n, last)
			}
			last = n
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	err := put(t, t.Context(), server, u, newMem(size), short(), &p)
	sentAll(&p, size)
	close(stop)
	sampled.Wait()
	if n := sentAll(&p, size); err != nil || n != size || !p.Began() {
		t.Errorf("%v, sent %d, begun %v", err, n, p.Began())
	}

	var refused Progress
	o := short()
	o.DialContext = countingDial(new(atomic.Int32))
	if err := put(t, t.Context(), server, u, newMem(10), o, &refused); !errors.Is(err, ErrNoAnswer) || refused.Began() || refused.Sent() != 0 {
		t.Errorf("refused dial: %v, begun %v, sent %d", err, refused.Began(), refused.Sent())
	}

	ctx, cancel := context.WithCancel(t.Context())
	var connecting Progress
	o = short()
	o.DialContext = func(c context.Context, _, _ string) (net.Conn, error) {
		cancel()
		<-c.Done()
		return nil, c.Err()
	}
	if err := put(t, ctx, server, u, newMem(10), o, &connecting); !errors.Is(err, context.Canceled) || connecting.Began() {
		t.Errorf("canceled connecting: %v, begun %v", err, connecting.Began())
	}

	server, u = rawPut(t, func(c net.Conn, r *bufio.Reader) { _, _ = io.CopyN(io.Discard, r, size/4) })
	var cut Progress
	o = short()
	o.AnswerWait = 100 * time.Millisecond
	err = within(t, func() error { return put(t, t.Context(), server, u, newMem(32<<20), o, &cut) })
	if !errors.Is(err, ErrNoAnswer) || !cut.Began() || cut.Sent() == 0 || cut.Sent() >= 32<<20 {
		t.Errorf("cut: %v, begun %v, sent %d", err, cut.Began(), cut.Sent())
	}
}

// C26 (B19, B20): after the return the file is read no more and is open.
func TestPutReadsNothingAfterItReturns(t *testing.T) {
	const size = 32 << 20
	settled := func(t *testing.T, f *memFile) {
		t.Helper()
		n := f.reads.Load()
		time.Sleep(100 * time.Millisecond)
		if got := f.reads.Load(); got != n {
			t.Errorf("%d reads after the return", got-n)
		}
		if _, err := f.Stat(); err != nil {
			t.Error(err)
		}
	}
	t.Run("an early answer", func(t *testing.T) {
		server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
			_, _ = io.CopyN(io.Discard, r, 100<<10)
			_, _ = io.WriteString(c, reply("413 No", "text/plain", "no"))
			time.Sleep(200 * time.Millisecond)
		})
		f := newMem(size)
		var p Progress
		var re *RefusedError
		if err := within(t, func() error { return put(t, t.Context(), server, u, f, short(), &p) }); !errors.As(err, &re) || re.Reason != "no" {
			t.Fatal(err)
		}
		if p.Sent() >= size {
			t.Error("the whole file was sent")
		}
		settled(t, f)
	})
	t.Run("an early answer, the body still taken", func(t *testing.T) {
		server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
			_, _ = io.CopyN(io.Discard, r, 100<<10)
			_, _ = io.WriteString(c, "HTTP/1.1 413 No\r\nContent-Type: text/plain\r\nContent-Length: 2\r\n\r\n")
			go func() { _, _ = io.Copy(io.Discard, r) }()
			time.Sleep(500 * time.Millisecond)
			_, _ = io.WriteString(c, "no")
			time.Sleep(200 * time.Millisecond)
		})
		f := newMem(size)
		// Slow, so that most of the file is still to come at the answer.
		f.read = func(p []byte, off int64) (int, error) {
			time.Sleep(time.Millisecond)
			return bytes.NewReader(f.data).ReadAt(p, off)
		}
		var p Progress
		var re *RefusedError
		if err := within(t, func() error { return put(t, t.Context(), server, u, f, short(), &p) }); !errors.As(err, &re) || re.Reason != "no" {
			t.Fatal(err)
		}
		// At 32 KiB a read and 1 ms each, reading on would take far more.
		if p.Sent() > size/4 {
			t.Errorf("%d bytes sent: the file was read on after the answer", p.Sent())
		}
		settled(t, f)
	})
	t.Run("a cancel", func(t *testing.T) {
		server, u := rawPut(t, drain)
		ctx, cancel := context.WithCancel(t.Context())
		f := newMem(size)
		f.read = func(p []byte, off int64) (int, error) {
			if off > 1<<20 {
				cancel()
				time.Sleep(10 * time.Millisecond)
			}
			return bytes.NewReader(f.data).ReadAt(p, off)
		}
		if err := within(t, func() error { return put(t, ctx, server, u, f, short(), nil) }); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		settled(t, f)
	})
	for name, ending := range map[string]struct {
		cancel bool
		want   error
	}{"a read that hangs, canceled": {true, context.Canceled}, "a read that hangs, timed out": {false, ErrFileRead}} {
		t.Run(name, func(t *testing.T) {
			server, u := rawPut(t, drain)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := make(chan struct{})
			var closed atomic.Bool
			f := newMem(size)
			f.read = func(p []byte, off int64) (int, error) {
				if off == 0 {
					return bytes.NewReader(f.data).ReadAt(p, off)
				}
				if ending.cancel {
					cancel()
				}
				<-release
				closed.Store(true)
				return 0, fs.ErrClosed
			}
			o := short()
			if !ending.cancel {
				o.IdleTimeout = 200 * time.Millisecond
			}
			err := within(t, func() error { return put(t, ctx, server, u, f, o, nil) })
			if !errors.Is(err, ending.want) || closed.Load() {
				t.Errorf("%v, want %v", err, ending.want)
			}
			close(release) // as a close of the file would end it
			settled(t, f)
		})
	}
}

// C27 (B15, B16, B22): a cancel in each state, and the orders of events.
func TestPutCancel(t *testing.T) {
	t.Run("before the start", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var dials atomic.Int32
		o := short()
		o.DialContext = countingDial(&dials)
		var p Progress
		err := Put(ctx, "ws://localhost:1/ws", "http://localhost:1/w", newMem(1), 1, o, &p)
		if !errors.Is(err, context.Canceled) || dials.Load() != 0 || p.Began() {
			t.Errorf("%v, %d dials", err, dials.Load())
		}
		// The URL is looked at first.
		err = Put(ctx, "ws://localhost:1/ws", "http://other.example/w", newMem(1), 1, o, nil)
		var oo *OtherOriginError
		if !errors.As(err, &oo) {
			t.Error(err)
		}
	})
	const big = 64 << 20
	for _, tc := range []struct {
		name   string
		size   int
		server func(cancel func()) func(net.Conn, *bufio.Reader)
		check  func(t *testing.T, err error, p *Progress)
	}{
		{"sending", big, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 1<<20)
				cancel()
				time.Sleep(time.Second)
			}
		}, canceledBegun},
		{"all sent, no answer yet", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				cancel()
				_, _ = io.Copy(io.Discard, r)
			}
		}, canceledBegun},
		{"reading the reason", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				_, _ = io.WriteString(c, "HTTP/1.1 413 No\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\nabc")
				time.Sleep(200 * time.Millisecond)
				cancel()
				_, _ = io.Copy(io.Discard, r)
			}
		}, numberAlone},
		{"the answer's headers, then a cancel", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				_, _ = io.WriteString(c, "HTTP/1.1 413 No\r\n\r\n")
				time.Sleep(200 * time.Millisecond)
				cancel()
			}
		}, numberAlone},
		{"a success, then a cancel", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				_, _ = io.WriteString(c, "HTTP/1.1 204 No\r\n\r\n")
				time.Sleep(200 * time.Millisecond)
				cancel()
			}
		}, func(t *testing.T, err error, _ *Progress) {
			if err != nil {
				t.Error(err)
			}
		}},
		{"a cancel, then the answer", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				cancel()
				time.Sleep(200 * time.Millisecond)
				_, _ = io.WriteString(c, reply("413 No", "text/plain", "late"))
			}
		}, canceledBegun},
		{"a cancel, then the connection fails", 100, func(cancel func()) func(net.Conn, *bufio.Reader) {
			return func(c net.Conn, r *bufio.Reader) {
				_, _ = io.CopyN(io.Discard, r, 100)
				cancel()
				c.Close()
			}
		}, canceledBegun},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server, u := rawPut(t, tc.server(cancel))
			var p Progress
			err := within(t, func() error { return put(t, ctx, server, u, newMem(tc.size), short(), &p) })
			tc.check(t, err, &p)
		})
	}
}

func canceledBegun(t *testing.T, err error, p *Progress) {
	t.Helper()
	if !errors.Is(err, context.Canceled) || !p.Began() {
		t.Errorf("%v, begun %v", err, p.Began())
	}
}

func numberAlone(t *testing.T, err error, _ *Progress) {
	t.Helper()
	var re *RefusedError
	if !errors.As(err, &re) || re.Code != 413 || re.Reason != "" {
		t.Error(err)
	}
}

// closeHook is a connection that runs closing before its close.
type closeHook struct {
	net.Conn
	closing func()
}

func (c closeHook) Close() error {
	c.closing()
	return c.Conn.Close()
}

// C27 (B22): a time limit ends the write, then the caller cancels, before the
// write has returned: the limit's words stand. The write closes its
// connection only once the limit has passed, and the cancel comes with that.
func TestPutTimeLimitThenCancel(t *testing.T) {
	for _, tc := range []struct {
		name string
		hang bool // a read of the file hangs
		want error
	}{{"no answer", false, ErrNoAnswer}, {"a read that hangs", true, ErrFileRead}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			release := make(chan struct{})
			defer close(release)
			f := newMem(100)
			if tc.hang {
				f.read = func([]byte, int64) (int, error) {
					<-release
					return 0, fs.ErrClosed
				}
			}
			server, u := rawPut(t, drain)
			o := short()
			o.IdleTimeout = 200 * time.Millisecond
			o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, address)
				return closeHook{c, cancel}, err
			}
			err := within(t, func() error { return put(t, ctx, server, u, f, o, nil) })
			if !errors.Is(err, tc.want) || ctx.Err() == nil {
				t.Errorf("%v, want %v; canceled: %v", err, tc.want, ctx.Err())
			}
		})
	}
}

// B22: the first cause stands, whatever comes after it.
func TestPutFirstCause(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := newMem(100)
	f.read = func([]byte, int64) (int, error) { return 0, errors.New("boom") }
	server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
		// The cut body is refused once the client has let go.
		_, _ = io.Copy(io.Discard, r)
		_, _ = io.WriteString(c, reply("400 No", "text/plain", "cut"))
		cancel()
	})
	if err := within(t, func() error { return put(t, ctx, server, u, f, short(), nil) }); !errors.Is(err, ErrFileRead) {
		t.Error(err)
	}
}

// C33 (B21): what a server sends before the request is not read until the
// headers are written, and never reaches Go's standard logger.
func TestPutEarlyBytes(t *testing.T) {
	var logged lockedBuffer
	old := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(old)
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	for _, secure := range []bool{false, true} {
		for _, early := range []string{
			"nonsense before the request\r\n\r\n", "HTTP/1.1 408 Request Timeout\r\n\r\n",
			reply("413 No", "text/plain", "early"),
		} {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			if secure {
				l = tls.NewListener(l, &tls.Config{Certificates: cert.TLS.Certificates})
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				_, _ = io.WriteString(c, early)
				_ = c.SetDeadline(time.Now().Add(time.Second))
				_, _ = io.Copy(io.Discard, c)
			}()
			a := l.Addr().String()
			server, u := "ws://"+a+"/ws", "http://"+a+"/w"
			if secure {
				server, u = "wss://"+a+"/ws", "https://"+a+"/w"
			}
			o := short()
			o.RootCAs = roots
			var order orderConn
			if !secure {
				o.DialContext = order.dial
			}
			_ = within(t, func() error { return put(t, t.Context(), server, u, newMem(10), o, nil) })
			if order.readFirst.Load() {
				t.Errorf("%q: read before the headers were written", early)
			}
			l.Close()
			<-done
		}
	}
	if s := logged.String(); s != "" {
		t.Errorf("logged %q", s)
	}
}

// C33 (B21): over TLS and not, a read of the write's connection reaches the
// one below it only once the request's headers are written, though the server
// has sent something by then.
func TestPutReadsNothingBeforeTheHeaders(t *testing.T) {
	cert := httptest.NewTLSServer(http.NotFoundHandler())
	defer cert.Close()
	roots := x509.NewCertPool()
	roots.AddCert(cert.Certificate())
	for _, scheme := range []string{"http", "https"} {
		t.Run(scheme, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			if scheme == "https" {
				l = tls.NewListener(l, &tls.Config{Certificates: cert.TLS.Certificates})
			}
			go func() {
				c, err := l.Accept()
				if err != nil {
					return
				}
				defer c.Close()
				_, _ = io.WriteString(c, "early")
				_, _ = io.Copy(io.Discard, c)
			}()
			var reads atomic.Int32
			o := short()
			o.RootCAs = roots
			o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, address)
				return countedReads{c, &reads}, err
			}
			w := newWrite(t.Context(), newMem(1), 1, &Progress{}, o)
			defer w.abort()
			tr := w.transport(&url.URL{Scheme: scheme}, o)
			dial := tr.DialContext
			if scheme == "https" {
				dial = tr.DialTLSContext
			}
			c, err := dial(t.Context(), "tcp", l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			before := reads.Load() // the handshake's
			got := make(chan string, 1)
			go func() {
				b := make([]byte, 16)
				n, _ := c.Read(b)
				got <- string(b[:n])
			}()
			time.Sleep(100 * time.Millisecond)
			if n := reads.Load(); n != before {
				t.Errorf("%d reads before the headers were written", n-before)
			}
			if _, err := io.WriteString(c, "PUT /w HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
				t.Fatal(err)
			}
			select {
			case s := <-got:
				if s != "early" {
					t.Errorf("read %q", s)
				}
			case <-time.After(5 * time.Second):
				t.Error("nothing read after the headers were written")
			}
		})
	}
}

// countedReads counts the reads begun.
type countedReads struct {
	net.Conn
	reads *atomic.Int32
}

func (c countedReads) Read(p []byte) (int, error) {
	c.reads.Add(1)
	return c.Conn.Read(p)
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// orderConn says whether a connection was read before anything was written.
type orderConn struct {
	net.Conn
	wrote     atomic.Bool
	readFirst atomic.Bool
}

func (o *orderConn) dial(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := (&net.Dialer{}).DialContext(ctx, network, address)
	o.Conn = c
	return o, err
}

func (o *orderConn) Write(p []byte) (int, error) {
	o.wrote.Store(true)
	return o.Conn.Write(p)
}

func (o *orderConn) Read(p []byte) (int, error) {
	if !o.wrote.Load() {
		o.readFirst.Store(true)
	}
	return o.Conn.Read(p)
}

// C28: no write URL goes anywhere but the server's origin, no refusal's words
// hold more than an origin, and no kept reason holds part of the URL.
func FuzzWriteURL(f *testing.F) {
	for _, s := range [][2]string{
		{"https://chat.example/w/4c7a9e1b?sig=abcdefghij", "no /w/4c7a9e1b"},
		{"https://other.example/w/a", "a"},
		{"/w/a", ""},
		{"https://chat.example:443/a%2Fb/c d?q=%zz&x", "a b"},
		{"https://u:p@chat.example/", "4c7a9e1b"},
		{"https://[::1%25en0]/a", "\xff"},
		{"https://chat.example/w/4c7a9e1b", "no /w/4c7a\x1b[0m9e1b"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, raw, text string) {
		u, err := writeTarget("wss://chat.example/ws", raw)
		if err != nil {
			var oo *OtherOriginError
			switch {
			case errors.As(err, &oo):
				_, rest, ok := strings.Cut(oo.Origin, "://")
				if !ok || strings.ContainsAny(rest, "/?#@") {
					t.Fatalf("%q: origin %q", raw, oo.Origin)
				}
			case !errors.Is(err, ErrNoWriteURL) && !errors.Is(err, ErrNotSecure):
				t.Fatalf("%q: %v", raw, err)
			}
			return
		}
		if u.Scheme != "https" || u.User != nil || u.Host != "chat.example" {
			t.Fatalf("%q: %v", raw, u)
		}
		got := reason(text, raw, u)
		if got == "" {
			return
		}
		if path := u.EscapedPath(); path != "" && path != "/" && strings.Contains(got, path) {
			t.Fatalf("%q: reason %q holds the path", raw, got)
		}
		for _, drawn := range []sanitize.Safe{sanitize.Line(got), sanitize.Ident(got), sanitize.Block(got)} {
			if path := u.EscapedPath(); path != "" && path != "/" && strings.Contains(drawn.String(), path) {
				t.Fatalf("%q: reason %q draws the path", raw, got)
			}
		}
		if _, err := url.Parse(raw); err == nil && u.RawQuery != "" && strings.Contains(got, u.RawQuery) {
			t.Fatalf("%q: reason %q holds the query", raw, got)
		}
	})
}

// C27: while a read of the file hangs, a connection that fails and an answer
// still count.
func TestPutHungRead(t *testing.T) {
	for _, tc := range []struct {
		name, answer string
		code         int // 0: no answer
	}{
		{"the connection fails", "", 0},
		{"an answer comes", reply("413 No", "text/plain", "no"), 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hung := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			server, u := rawPut(t, func(c net.Conn, r *bufio.Reader) {
				<-hung
				_, _ = io.WriteString(c, tc.answer)
				if tc.code != 0 {
					time.Sleep(500 * time.Millisecond)
				}
				c.Close()
			})
			f := newMem(1 << 20)
			var once sync.Once
			f.read = func(p []byte, off int64) (int, error) {
				if off == 0 {
					return bytes.NewReader(f.data).ReadAt(p, off)
				}
				once.Do(func() { close(hung) })
				<-release
				return 0, fs.ErrClosed
			}
			err := within(t, func() error { return put(t, t.Context(), server, u, f, short(), nil) })
			var re *RefusedError
			switch {
			case tc.code == 0 && !errors.Is(err, ErrNoAnswer):
				t.Error(err)
			case tc.code != 0 && (!errors.As(err, &re) || re.Code != tc.code || re.Reason != "no"):
				t.Error(err)
			}
		})
	}
}
