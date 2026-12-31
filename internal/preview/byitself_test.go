package preview

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
)

// M4.3a C10 (B10): by itself a body over 5 MiB is refused, by its stated
// length unread and else one byte past the limit, and counted; a fetch you
// ask for takes it. M4.3a2 (B4, B7): a listed address on your own network is
// not contacted, one elsewhere is.
func TestFetchByItselfLimit(t *testing.T) {
	over := make([]byte, AutoBytes+1000)
	copy(over, "\x89PNG\r\n\x1a\n")
	for name, tc := range map[string]struct {
		h        http.HandlerFunc
		received int64
	}{
		"stated": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(over)))
			_, _ = w.Write(over)
		}, 0},
		"streamed": {func(w http.ResponseWriter, _ *http.Request) {
			w.(http.Flusher).Flush()
			_, _ = w.Write(over)
		}, AutoBytes + 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := serve(t, tc.h)
			_, _, n, err := p.f.FetchByItself(t.Context(), p.server, p.URL+"/p", Origins{})
			if !errors.Is(err, ErrOverBytes) || !errors.Is(err, ErrTooLarge) || err.Error() != "too large" || n != tc.received {
				t.Errorf("received %d, err %v", n, err)
			}
			if _, err := p.fetch(t.Context()); errors.Is(err, ErrTooLarge) {
				t.Errorf("yours: %v", err)
			}
		})
	}
	t.Run("counted when it came", func(t *testing.T) {
		data := pngOf(t, gradient(30, 20))
		p := serve(t, bodyOf(data))
		_, size, n, err := p.f.FetchByItself(t.Context(), p.server, p.URL+"/p", Origins{})
		if err != nil || n != int64(len(data)) || size.X != 30 {
			t.Errorf("received %d of %d, %v, %v", n, len(data), size, err)
		}
	})
	t.Run("another address", func(t *testing.T) {
		p := serve(t, bodyOf(pngOf(t, gradient(30, 20))))
		other := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("contacted") })
		p.f.RootCAs.AddCert(other.Certificate())
		list := NewOrigins([]string{other.URL})
		_, _, _, err := p.f.FetchByItself(t.Context(), p.server, other.URL+"/p", list)
		if !errors.Is(err, ErrOwnNetwork) {
			t.Errorf("err %v", err)
		}
	})
	t.Run("another address, not on your network", func(t *testing.T) {
		data := pngOf(t, gradient(30, 20))
		p := serve(t, bodyOf(data))
		other := serve(t, bodyOf(data))
		p.f.RootCAs.AddCert(other.Certificate())
		port := other.URL[strings.LastIndex(other.URL, ":")+1:]
		p.f.Resolve = func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
		p.f.Interfaces = func() ([]net.Addr, error) { return nil, nil }
		p.f.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, other.Listener.Addr().String())
		}
		origin := "https://example.com:" + port
		_, _, n, err := p.f.FetchByItself(t.Context(), p.server, origin+"/p", NewOrigins([]string{origin}))
		if err != nil || n != int64(len(data)) {
			t.Errorf("received %d, err %v", n, err)
		}
	})
}
