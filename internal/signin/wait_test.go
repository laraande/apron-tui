package signin

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/out"
)

// holdAt is a syncBuf that stops the sign-in at its write of the line that
// holds sub, until release is closed.
type holdAt struct {
	syncBuf
	sub              string
	reached, release chan struct{}
}

func (h *holdAt) Write(p []byte) (int, error) {
	n, err := h.syncBuf.Write(p)
	if strings.Contains(string(p), h.sub) {
		close(h.reached)
		<-h.release
	}
	return n, err
}

var stateRe = regexp.MustCompile(`[?&]state=([A-Za-z0-9_-]+)`)

// Without a terminal, with the time up, stdin's end and a browser's
// redirect can both be ready, and select picks either: the redirect is
// taken first whichever it picks, and a redirect that does not end the wait
// is shown before it fails (docs/DESIGN.md §7.3 step 7).
func TestWaitStdinEndsWithRedirectReady(t *testing.T) {
	for _, tt := range []struct {
		name, query, code string
		lines             []string
		err               string
	}{
		{name: "good", query: "code=C&", code: "C"},
		{name: "declined", query: "error=access_denied&", err: "the sign-in was declined"},
		{name: "no code", err: "the time is up, and stdin has ended", lines: []string{"the address holds no code"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Each run is a coin toss for select.
			for range 40 {
				l, err := auth.Listen(0)
				if err != nil {
					t.Fatal(err)
				}
				defer l.Close()
				keys := make(chan []byte)
				e := &holdAt{sub: "The time is up", reached: make(chan struct{}), release: make(chan struct{})}
				s := &pageSignIn{env: Env{Wait: time.Millisecond}, e: out.New(e), addr: "wss://chat.example/", keys: keys}
				type result struct {
					a    *auth.Attempt
					code string
					err  error
				}
				done := make(chan result, 1)
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				go func() {
					a, code, err := s.wait(ctx, auth.External{URL: "https://chat.example/passkey?action=login"}, l)
					done <- result{a, code, err}
				}()
				select {
				case <-e.reached:
				case <-ctx.Done():
					t.Fatalf("the time was not up:\n%s", e.String())
				}
				m := stateRe.FindStringSubmatch(e.String())
				if m == nil {
					t.Fatalf("no state:\n%s", e.String())
				}
				resp, err := http.Get(l.RedirectURI() + "?" + tt.query + "state=" + url.QueryEscape(m[1]))
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				close(keys)
				close(e.release)
				got := <-done
				msg := ""
				if got.err != nil {
					msg = got.err.Error()
				}
				if got.code != tt.code || msg != tt.err {
					t.Fatalf("code %q, err %v:\n%s", got.code, got.err, e.String())
				}
				// The finish takes its verifier from the attempt.
				if tt.code != "" && (got.a == nil || !got.a.HasState(m[1])) {
					t.Fatalf("not the attempt of the link: %+v", got.a)
				}
				for _, line := range tt.lines {
					if !strings.Contains(e.String(), line) {
						t.Fatalf("output lacks %q:\n%s", line, e.String())
					}
				}
			}
		})
	}
}

// On a terminal, input that ends with nothing read cancels at the redirect
// prompt, with time left and once the time is up.
func TestWaitTerminalEnds(t *testing.T) {
	for _, tt := range []struct {
		name  string
		limit time.Duration
		after string // close the input once this is shown
	}{
		{"time left", time.Hour, "state="},
		{"time up", time.Millisecond, "The time is up"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, err := auth.Listen(0)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			keys := make(chan []byte)
			e := &holdAt{sub: tt.after, reached: make(chan struct{}), release: make(chan struct{})}
			s := &pageSignIn{env: Env{Wait: tt.limit}, e: out.New(e), addr: "wss://chat.example/", keys: keys, raw: true}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, _, err := s.wait(ctx, auth.External{URL: "https://chat.example/passkey?action=login"}, l)
				done <- err
			}()
			select {
			case <-e.reached:
			case <-ctx.Done():
				t.Fatalf("output lacks %q:\n%s", tt.after, e.String())
			}
			close(keys)
			close(e.release)
			if err := <-done; !errors.Is(err, ErrCancelled) {
				t.Errorf("err %v, want cancelled:\n%s", err, e.String())
			}
		})
	}
}
