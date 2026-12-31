package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// N201: with nobody asking, only the server's own scheme, host and port.
// M4.3a C15 (B15): that address, on loopback, loads by itself and counts its
// bytes; another port of it, listed, is not contacted by itself, and yours
// does fetch it.
func TestN201_OnlyTheServersOwnAddressLoadsByItself(t *testing.T) {
	address, origin := pictureServer(t, writePicture)
	other := httptest.NewServer(http.HandlerFunc(writePicture))
	t.Cleanup(other.Close)
	s := previewSession(t, address)
	s.previews.list([]string{other.URL})
	if !s.LoadsByItself(origin+"/a.png") || s.LoadsByItself(other.URL+"/a.png") || !s.HasPreview(other.URL+"/a.png") {
		t.Fatal("LoadsByItself")
	}
	p, n, err := s.FetchByItself(context.Background(), origin+"/a.png")()
	if err != nil || n == 0 || p.Image == nil {
		t.Errorf("own: %d bytes, %v", n, err)
	}
	_, n, err = s.FetchByItself(context.Background(), other.URL+"/a.png")()
	if !errors.Is(err, ErrNoPreview) || n != 0 {
		t.Errorf("another port: %d bytes, %v", n, err)
	}
	if _, err := s.FetchPreview(context.Background(), other.URL+"/a.png")(); err != nil {
		t.Errorf("yours: %v", err)
	}
}
