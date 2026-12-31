package safeget

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// M4.3a C11 (B11): the bytes of a body that is cancelled, or breaks off, on
// its way are counted.
func TestReceivedOfABodyCutShort(t *testing.T) {
	const part = 1000
	for name, tc := range map[string]struct {
		cancels bool
		want    error
	}{
		"cancelled":  {true, context.Canceled},
		"breaks off": {false, ErrNoAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "5000")
				_, _ = w.Write(make([]byte, part))
				w.(http.Flusher).Flush()
				if tc.cancels {
					<-r.Context().Done()
					return
				}
				panic(http.ErrAbortHandler)
			}))
			defer s.Close()
			var n int64
			o := options()
			o.Received = &n
			o.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, network, address)
				if !tc.cancels || err != nil {
					return c, err
				}
				return &cutAfter{Conn: c, body: part, cut: cancel}, nil
			}
			_, err := Get(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+"/ws", s.URL+"/a", Origins{}, o)
			if !errors.Is(err, tc.want) || n != part {
				t.Errorf("received %d, err %v", n, err)
			}
		})
	}
}

// cutAfter calls cut when more is read after body bytes of an answer's body:
// those before have been read by then.
type cutAfter struct {
	net.Conn
	got  []byte
	body int
	cut  func()
}

func (c *cutAfter) Read(p []byte) (int, error) {
	if _, body, ok := strings.Cut(string(c.got), "\r\n\r\n"); ok && len(body) >= c.body {
		c.cut()
	}
	n, err := c.Conn.Read(p)
	c.got = append(c.got, p[:n]...)
	return n, err
}
