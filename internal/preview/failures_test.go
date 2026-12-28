package preview

import (
	"bufio"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/safeget"
)

const secret = "/s3cr3tpath?key=s3cr3tquery"

// raw is a loopback TCP server that reads a request's head and then sends
// whatever answer writes; it holds the connection until the client leaves.
// Its Apron address is ws://, so the fetch is plain http.
func raw(t *testing.T, answer func(net.Conn)) (server, url string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var open sync.WaitGroup
	open.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			open.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(20 * time.Second))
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
				answer(c)
			})
		}
	})
	t.Cleanup(func() {
		l.Close()
		open.Wait()
	})
	host := l.Addr().String()
	return "ws://" + host + "/ws", "http://" + host + secret
}

func send(s string) func(net.Conn) {
	return func(c net.Conn) { _, _ = io.WriteString(c, s) }
}

// stall sends s and then nothing, until the client leaves.
func stall(s string) func(net.Conn) {
	return func(c net.Conn) {
		_, _ = io.WriteString(c, s)
		_, _ = io.Copy(io.Discard, c)
	}
}

const hostile = "\x1b]52;c;cHduZWQ=\x07\x1b[2J\u202egnp.exe " + "/s3cr3tpath"

// checkError asserts err's words, and that no layer of it holds the URL.
func checkError(t *testing.T, err error, words string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %q", words)
	}
	if err.Error() != words {
		t.Errorf("error %q, want %q", err, words)
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		for _, s := range []string{e.Error(), fmt.Sprintf("%+v %#v", e, e)} {
			for _, bad := range []string{"s3cr3t", "\x1b", "\u202e", "gnp.exe"} {
				if strings.Contains(s, bad) {
					t.Errorf("the error holds %q: %q", bad, s)
				}
			}
		}
	}
}

func TestFailureWords(t *testing.T) {
	whole := string(pngOf(t, gradient(4, 4)))
	ok := func(length int, body string) string {
		return "HTTP/1.1 200 OK\r\nContent-Length: " + strconv.Itoa(length) + "\r\nX-Note: " + hostile[len(hostile)-11:] + "\r\n\r\n" + body
	}
	status := func(code int) func(net.Conn) {
		return send(fmt.Sprintf("HTTP/1.1 %d %s\r\nLocation: http://other/%s\r\nX-Note: s3cr3t\r\nContent-Length: %d\r\n\r\n%s",
			code, hostile, "s3cr3t", len(hostile), hostile))
	}
	for _, tc := range []struct {
		name   string
		answer func(net.Conn)
		words  string
		is     error
	}{
		{"204", status(204), "the server says 204", nil},
		{"404", status(404), "the server says 404", nil},
		{"503", status(503), "the server says 503", nil},
		{"302", status(302), "the server sent another address", ErrRedirect},
		{"307 without a Location", send("HTTP/1.1 307 x\r\nContent-Length: 0\r\n\r\n"), "the server sent another address", ErrRedirect},
		{"a Location that is no URL", send("HTTP/1.1 301 x\r\nLocation: http://%zz/s3cr3tpath\r\nContent-Length: 0\r\n\r\n"), "the server sent another address", ErrRedirect},
		{"stated too large", send(ok(MaxBytes+1, "")), "too large", ErrTooLarge},
		{"too many pixels", send(ok(len(pngHeader(6000, 6000)), string(pngHeader(6000, 6000)))), "too large", ErrTooLarge},
		{"not a picture", send(ok(len(hostile), hostile)), "not a picture I can read", ErrNotPicture},
		{"an empty answer", send(ok(0, "")), "not a picture I can read", ErrNotPicture},
		{"headers never come", stall(""), "no answer", ErrNoAnswer},
		{"the headers stall", stall("HTTP/1.1 200 OK\r\nX-"), "no answer", ErrNoAnswer},
		{"the body stalls", stall(ok(1000, whole[:10])), "no answer", ErrNoAnswer},
		{"the body cut short", send(ok(1000, whole[:10])), "no answer", ErrNoAnswer},
		{"chunks cut short", send("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nab"), "no answer", ErrNoAnswer},
		{"closed at once", send(""), "no answer", ErrNoAnswer},
		{"not HTTP", send(hostile + "\r\n\r\n"), "no answer", ErrNoAnswer},
		{"a bad header", send("HTTP/1.1 200 OK\r\n" + hostile + "\r\n\r\n"), "no answer", ErrNoAnswer},
		{"a bad length", send("HTTP/1.1 200 OK\r\nContent-Length: " + hostile + "\r\n\r\n"), "no answer", ErrNoAnswer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, url := raw(t, tc.answer)
			f := new(Fetcher)
			if strings.Contains(tc.name, "stall") || strings.Contains(tc.name, "never") {
				f.Timeout = 500 * time.Millisecond // the others end by themselves
			}
			_, _, err := f.Fetch(t.Context(), server, url, Origins{})
			checkError(t, err, tc.words)
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("is not %v", tc.is)
			}
			var st *safeget.StatusError
			if strings.HasPrefix(tc.words, "the server says") && !errors.As(err, &st) {
				t.Errorf("%T", err)
			}
		})
	}
	t.Run("no length, a clean end", func(t *testing.T) {
		server, url := raw(t, send("HTTP/1.0 200 OK\r\n\r\n"+whole))
		if _, _, err := new(Fetcher).Fetch(t.Context(), server, url, Origins{}); err != nil {
			t.Error(err)
		}
	})
}

func TestFailureWordsOfConnections(t *testing.T) {
	t.Run("a refused connection", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		host := l.Addr().String()
		l.Close()
		_, _, err = new(Fetcher).Fetch(t.Context(), "wss://"+host+"/", "https://"+host+secret, Origins{})
		checkError(t, err, "no answer")
	})
	t.Run("an invalid certificate", func(t *testing.T) {
		p := serve(t, bodyOf(nil))
		p.f.RootCAs = x509.NewCertPool()
		_, err := p.fetch(t.Context())
		checkError(t, err, "the server's certificate is not valid")
	})
	t.Run("an answer without TLS", func(t *testing.T) {
		s := httptest.NewServer(bodyOf(nil))
		defer s.Close()
		host := s.Listener.Addr().String()
		_, _, err := new(Fetcher).Fetch(t.Context(), "wss://"+host+"/", "https://"+host+secret, Origins{})
		checkError(t, err, "no answer")
	})
	t.Run("time up while connecting", func(t *testing.T) {
		f := &Fetcher{Timeout: 100 * time.Millisecond, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		_, _, err := f.Fetch(t.Context(), "wss://chat.example/", "https://chat.example"+secret, Origins{})
		checkError(t, err, "no answer")
	})
	t.Run("not secure", func(t *testing.T) {
		_, _, err := new(Fetcher).Fetch(t.Context(), "ws://chat.example/", "http://chat.example"+secret, Origins{})
		checkError(t, err, "the connection is not secure")
	})
	t.Run("time up while decoding", func(t *testing.T) {
		p := serve(t, bodyOf(pngOf(t, gradient(4, 4))))
		var c clock
		p.f.now = c.now
		p.f.formats = []format{{formats[0].magic, png.DecodeConfig, func(r io.Reader) (image.Image, error) {
			c.pass()
			return png.Decode(r)
		}}}
		_, err := p.fetch(t.Context())
		checkError(t, err, "too large")
		if len(slot) != 0 {
			t.Error("the slot was kept")
		}
	})
}

// A cancel returns the context's error and leaves no goroutine.
func TestCancel(t *testing.T) {
	data := pngOf(t, gradient(4, 4))
	before := runtime.NumGoroutine()
	for name, run := range map[string]func(*testing.T, context.Context, context.CancelFunc) error{
		"connecting": func(t *testing.T, ctx context.Context, cancel context.CancelFunc) error {
			f := &Fetcher{DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
				cancel()
				<-dctx.Done()
				return nil, dctx.Err()
			}}
			_, _, err := f.Fetch(ctx, "wss://chat.example/", "https://chat.example"+secret, Origins{})
			return err
		},
		"waiting for headers": func(t *testing.T, ctx context.Context, cancel context.CancelFunc) error {
			server, url := raw(t, func(c net.Conn) {
				cancel()
				_, _ = io.Copy(io.Discard, c)
			})
			_, _, err := new(Fetcher).Fetch(ctx, server, url, Origins{})
			return err
		},
		"reading the body": func(t *testing.T, ctx context.Context, cancel context.CancelFunc) error {
			server, url := raw(t, func(c net.Conn) {
				_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nab")
				time.Sleep(20 * time.Millisecond)
				cancel()
				_, _ = io.Copy(io.Discard, c)
			})
			_, _, err := new(Fetcher).Fetch(ctx, server, url, Origins{})
			return err
		},
		"waiting for the slot": func(t *testing.T, ctx context.Context, cancel context.CancelFunc) error {
			p := serve(t, bodyOf(data))
			defer p.Close()
			slot <- struct{}{}
			defer func() { <-slot }()
			p.f.waiting = cancel
			_, err := p.fetch(ctx)
			return err
		},
		"decoding": func(t *testing.T, ctx context.Context, cancel context.CancelFunc) error {
			p := serve(t, bodyOf(data))
			defer p.Close()
			p.f.formats = []format{{formats[0].magic, png.DecodeConfig, func(r io.Reader) (image.Image, error) {
				cancel()
				return png.Decode(r)
			}}}
			_, err := p.fetch(ctx)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			// The context's own error, bare: one that wraps it could have words.
			if err := run(t, ctx, cancel); err != context.Canceled { //nolint:errorlint // see above
				t.Errorf("err %v", err)
			}
		})
	}
	http.DefaultClient.CloseIdleConnections()
	for wait := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			buf := make([]byte, 1<<16)
			t.Fatalf("%d goroutines, %d before:\n%s", runtime.NumGoroutine(), before, buf[:runtime.Stack(buf, true)])
		}
	}
}
