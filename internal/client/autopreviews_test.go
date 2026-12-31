package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/laraande/apron-tui/internal/preview"
)

// N201: with nobody asking, a listed address is loaded from as the server's
// own is, but for one on your own network.
// M4.3a2 C5 (B4, B7): the server's own address, on loopback, loads by itself
// with no judging and counts its bytes; another port of it, listed, gets no
// connection by itself, and yours does fetch it.
// M4.3a2 C1 (B1): a listed address elsewhere loads by itself.
func TestN201_ListedAddressesLoadByThemselvesButYourOwnNetwork(t *testing.T) {
	address, origin := pictureServer(t, writePicture)
	var contacted atomic.Int32
	other := httptest.NewUnstartedServer(http.HandlerFunc(writePicture))
	other.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			contacted.Add(1)
		}
	}
	other.Start()
	t.Cleanup(other.Close)
	elsewhere := httptest.NewTLSServer(http.HandlerFunc(writePicture))
	t.Cleanup(elsewhere.Close)
	port := elsewhere.URL[strings.LastIndex(elsewhere.URL, ":")+1:]
	public := "https://example.com:" + port
	s := previewSession(t, address)
	s.previews.list([]string{other.URL, public})
	roots := elsewhere.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	var lookups atomic.Int32
	f := &preview.Fetcher{
		RootCAs: roots,
		Resolve: func(context.Context, string) ([]netip.Addr, error) {
			lookups.Add(1)
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
		Interfaces: func() ([]net.Addr, error) { return nil, nil },
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address == "93.184.216.34:"+port {
				address = elsewhere.Listener.Addr().String()
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		},
	}
	s.previews.byItself = f.FetchByItself

	p, n, err := s.FetchByItself(context.Background(), origin+"/a.png")()
	if err != nil || n == 0 || p.Image == nil || lookups.Load() != 0 {
		t.Errorf("own: %d bytes, %d lookups, %v", n, lookups.Load(), err)
	}
	_, n, err = s.FetchByItself(context.Background(), other.URL+"/a.png")()
	if !errors.Is(err, ErrOwnNetwork) || n != 0 || contacted.Load() != 0 {
		t.Errorf("another port: %d bytes, %d connections, %v", n, contacted.Load(), err)
	}
	if _, err := s.FetchPreview(context.Background(), other.URL+"/a.png")(); err != nil || contacted.Load() != 1 {
		t.Errorf("yours: %d connections, %v", contacted.Load(), err)
	}
	p, n, err = s.FetchByItself(context.Background(), public+"/a.png")()
	if err != nil || n == 0 || p.Image == nil || lookups.Load() != 1 {
		t.Errorf("elsewhere: %d bytes, %d lookups, %v", n, lookups.Load(), err)
	}
}
