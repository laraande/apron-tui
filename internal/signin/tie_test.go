package signin

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
)

// Without a terminal, stdin ended first; then the time is up and a
// browser's redirect is ready in the same instant, and select picks either:
// the redirect is taken, as in the other order
// (TestWaitStdinEndsWithRedirectReady).
func TestWaitTimeUpWithRedirectReady(t *testing.T) {
	// Each run is a toss for select.
	for i := range 200 {
		l, err := auth.Listen(0)
		if err != nil {
			t.Fatal(err)
		}
		keys := make(chan []byte)
		close(keys)
		e := &holdAt{sub: "Paste the address and press Enter:", reached: make(chan struct{}), release: make(chan struct{})}
		s := &pageSignIn{env: Env{Wait: time.Nanosecond}, e: out.New(e), addr: "wss://chat.example/", keys: keys}
		type result struct {
			code string
			err  error
		}
		done := make(chan result, 1)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		go func() {
			_, code, err := s.wait(ctx, auth.External{URL: "https://chat.example/passkey?action=login"}, l)
			done <- result{code, err}
		}()
		select {
		case <-e.reached:
		case <-ctx.Done():
			t.Fatalf("no prompt:\n%s", e.String())
		}
		m := stateRe.FindStringSubmatch(e.String())
		if m == nil {
			t.Fatalf("no state:\n%s", e.String())
		}
		resp, err := http.Get(l.RedirectURI() + "?code=C&state=" + url.QueryEscape(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		close(e.release)
		got := <-done
		cancel()
		l.Close()
		if got.code != "C" || got.err != nil {
			t.Fatalf("run %d: code %q, err %v, want the redirect's code:\n%s", i, got.code, got.err, e.String())
		}
	}
}
