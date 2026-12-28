package client

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/preview"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// pictureServer is an Apron server's origin that only serves pictures: its
// WebSocket address answers 503, so a session against it is never up.
func pictureServer(t *testing.T, pic http.HandlerFunc) (address, origin string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	mux.HandleFunc("/", pic)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return "ws" + strings.TrimPrefix(s.URL, "http") + "/ws", s.URL
}

func writePicture(w http.ResponseWriter, _ *http.Request) {
	m := image.NewGray(image.Rect(0, 0, 1000, 8))
	m.SetGray(0, 0, color.Gray{Y: 255})
	_ = png.Encode(w, m)
}

func previewSession(t *testing.T, address string) *Session {
	t.Helper()
	s, err := New(Config{Address: address})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type fetched struct {
	p   Preview
	err error
}

func run(f func() (Preview, error)) <-chan fetched {
	c := make(chan fetched, 1)
	go func() {
		p, err := f()
		c <- fetched{p, err}
	}()
	return c
}

func got(t *testing.T, c <-chan fetched) fetched {
	t.Helper()
	select {
	case r := <-c:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("no answer")
		return fetched{}
	}
}

// fetchCall is one fetch of a fake fetcher: it ends when the test sends its
// error to end, or, unless deaf, when its context ends.
type fetchCall struct {
	url  string
	ctx  context.Context
	deaf bool // goes on after a cancel, as a decoder does until it stops
	end  chan error
}

// fakeFetch replaces s's fetcher. Every call shows up on the channel.
func fakeFetch(s *Session, deaf bool) <-chan *fetchCall {
	calls := make(chan *fetchCall, 64)
	s.previews.fetch = func(ctx context.Context, _, url string, _ preview.Origins) (image.Image, image.Point, error) {
		c := &fetchCall{url: url, ctx: ctx, deaf: deaf, end: make(chan error, 1)}
		calls <- c
		done := ctx.Done()
		if c.deaf {
			done = nil
		}
		select {
		case err := <-c.end:
			if err != nil {
				return nil, image.Point{}, err
			}
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), image.Pt(1, 1), nil
		case <-done:
			return nil, image.Point{}, ctx.Err()
		}
	}
	return calls
}

func nextCall(t *testing.T, calls <-chan *fetchCall) *fetchCall {
	t.Helper()
	select {
	case c := <-calls:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("no fetch")
		return nil
	}
}

func noCall(t *testing.T, calls <-chan *fetchCall) {
	t.Helper()
	select {
	case c := <-calls:
		t.Fatalf("a fetch of %s", c.url)
	case <-time.After(20 * time.Millisecond):
	}
}

const fakeAddress = "wss://chat.example/ws"

func picURL(name string) string { return "https://chat.example/" + name }

// The asks of one server run one at a time in the order asked, whatever the
// order their functions are run in; two servers fetch at once.
func TestPreviewsOneAtATimeInTheOrderAsked(t *testing.T) {
	var mu sync.Mutex
	var order []string
	var running, most atomic.Int32
	address, origin := pictureServer(t, func(w http.ResponseWriter, r *http.Request) {
		if n := running.Add(1); n > most.Load() {
			most.Store(n)
		}
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		running.Add(-1)
		writePicture(w, r)
	})
	s := previewSession(t, address)
	var asks []func() (Preview, error)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		asks = append(asks, s.FetchPreview(t.Context(), origin+"/"+name))
	}
	var answers []<-chan fetched
	for i := len(asks) - 1; i >= 0; i-- {
		answers = append(answers, run(asks[i]))
	}
	for _, c := range answers {
		r := got(t, c)
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.p.Size != image.Pt(1000, 8) || r.p.Image.Bounds() != image.Rect(0, 0, 800, 6) {
			t.Errorf("size %v, bounds %v", r.p.Size, r.p.Image.Bounds())
		}
	}
	if j := strings.Join(order, " "); j != "/a /b /c /d /e" || most.Load() != 1 {
		t.Errorf("order %q, %d at once", j, most.Load())
	}

	var both sync.WaitGroup
	both.Add(2)
	meet := func(w http.ResponseWriter, r *http.Request) {
		both.Done()
		both.Wait() // ends only with both fetching
		writePicture(w, r)
	}
	var two []<-chan fetched
	for range 2 {
		address, origin := pictureServer(t, meet)
		two = append(two, run(previewSession(t, address).FetchPreview(t.Context(), origin+"/a")))
	}
	for _, c := range two {
		if r := got(t, c); r.err != nil {
			t.Error(r.err)
		}
	}
}

// Three slow pictures of one server and one of another: the decoder, one
// picture at a time in the whole program, takes the other's second at the
// latest.
func TestPreviewsOfAnotherServerNotBehindAll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow, other := previewSession(t, fakeAddress), previewSession(t, fakeAddress)
		// The decoder: one at a time, its turns in the order waited for.
		turn := make(chan struct{}, 1)
		var mu sync.Mutex
		var decoded []string
		waiting := make(chan string, 8)
		release := make(chan struct{})
		fetch := func(_ context.Context, _, url string, _ preview.Origins) (image.Image, image.Point, error) {
			waiting <- url
			turn <- struct{}{}
			defer func() { <-turn }()
			mu.Lock()
			decoded = append(decoded, url)
			mu.Unlock()
			<-release
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), image.Pt(1, 1), nil
		}
		slow.previews.fetch, other.previews.fetch = fetch, fetch
		var answers []<-chan fetched
		for _, name := range []string{"a1", "a2", "a3"} {
			answers = append(answers, run(slow.FetchPreview(t.Context(), picURL(name))))
		}
		synctest.Wait() // a1 has the decoder
		<-waiting
		answers = append(answers, run(other.FetchPreview(t.Context(), picURL("b"))))
		<-waiting       // b: a2 and a3 are not fetched yet
		synctest.Wait() // b waits for the decoder
		close(release)
		for _, c := range answers {
			if r := got(t, c); r.err != nil {
				t.Error(r.err)
			}
		}
		if len(decoded) != 4 || decoded[1] != picURL("b") {
			t.Errorf("decoded in order %v", decoded)
		}
	})
}

// Each state of one preview against its context ending and the session
// ending.
func TestPreviewStatesAgainstEnds(t *testing.T) {
	ends := map[string]func(*Session, context.CancelFunc){
		"context": func(_ *Session, cancel context.CancelFunc) { cancel() },
		"session": func(s *Session, _ context.CancelFunc) { s.previews.stop() },
	}
	for end, stop := range ends {
		// An ask that waits behind another, its function run or not: it
		// leaves the order and the one behind it moves up.
		for _, ran := range []bool{false, true} {
			t.Run(end+"/waiting, run "+map[bool]string{false: "no", true: "yes"}[ran], func(t *testing.T) {
				s := previewSession(t, fakeAddress)
				calls := fakeFetch(s, false)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				first := run(s.FetchPreview(t.Context(), picURL("first")))
				a := nextCall(t, calls)
				target := s.FetchPreview(ctx, picURL("target"))
				behind := run(s.FetchPreview(t.Context(), picURL("behind")))
				var answer <-chan fetched
				if ran {
					answer = run(target)
					time.Sleep(5 * time.Millisecond)
				}
				stop(s, cancel)
				if !ran {
					answer = run(target)
				}
				if r := got(t, answer); !errors.Is(r.err, context.Canceled) {
					t.Errorf("err %v", r.err)
				}
				if end == "context" {
					noCall(t, calls)
					a.end <- nil
					got(t, first)
					b := nextCall(t, calls)
					if b.url != picURL("behind") {
						t.Errorf("fetch of %s", b.url)
					}
					b.end <- nil
					if r := got(t, behind); r.err != nil {
						t.Error(r.err)
					}
					return
				}
				for _, c := range []<-chan fetched{first, behind} {
					if r := got(t, c); !errors.Is(r.err, context.Canceled) {
						t.Errorf("err %v", r.err)
					}
				}
				noCall(t, calls)
			})
		}
		// An ask that has the turn, its function not run: the turn goes on.
		t.Run(end+"/the turn, not run", func(t *testing.T) {
			s := previewSession(t, fakeAddress)
			calls := fakeFetch(s, false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			target := s.FetchPreview(ctx, picURL("target"))
			behind := run(s.FetchPreview(t.Context(), picURL("behind")))
			noCall(t, calls) // the turn alone starts nothing
			stop(s, cancel)
			if end == "context" {
				b := nextCall(t, calls)
				b.end <- nil
				if r := got(t, behind); r.err != nil || b.url != picURL("behind") {
					t.Error(b.url, r.err)
				}
			} else if r := got(t, behind); !errors.Is(r.err, context.Canceled) {
				t.Errorf("err %v", r.err)
			}
			if r := got(t, run(target)); !errors.Is(r.err, context.Canceled) {
				t.Errorf("err %v", r.err)
			}
			noCall(t, calls)
		})
		// A fetch that runs. All but a decoder stop at once when the fetch's
		// context ends: internal/preview has a test of each (TestCancel, on
		// the GET, TestCancelWhileWaiting, on the wait for the decode, and
		// TestShrinkCancel). A decoder runs on until it stops, and the next
		// has its turn only then.
		for state, deaf := range map[string]bool{"a fetch that stops at once": false, "decoding": true} {
			t.Run(end+"/"+state, func(t *testing.T) {
				s := previewSession(t, fakeAddress)
				calls := fakeFetch(s, deaf)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				target := run(s.FetchPreview(ctx, picURL("target")))
				a := nextCall(t, calls)
				behind := run(s.FetchPreview(t.Context(), picURL("behind")))
				stop(s, cancel)
				if a.ctx.Err() == nil {
					t.Error("the fetch goes on")
				}
				if deaf {
					noCall(t, calls)
					a.end <- nil // the decoder stops
				}
				if r := got(t, target); !errors.Is(r.err, context.Canceled) {
					t.Errorf("err %v", r.err)
				}
				if end == "session" {
					if r := got(t, behind); !errors.Is(r.err, context.Canceled) {
						t.Errorf("err %v", r.err)
					}
					noCall(t, calls)
					return
				}
				b := nextCall(t, calls)
				b.end <- nil
				if r := got(t, behind); r.err != nil {
					t.Error(r.err)
				}
			})
		}
	}
	t.Run("asked after the end", func(t *testing.T) {
		s := previewSession(t, fakeAddress)
		calls := fakeFetch(s, false)
		s.previews.stop()
		if r := got(t, run(s.FetchPreview(t.Context(), picURL("a")))); !errors.Is(r.err, context.Canceled) {
			t.Errorf("err %v", r.err)
		}
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()
		if r := got(t, run(s.FetchPreview(ctx, picURL("a")))); !errors.Is(r.err, context.DeadlineExceeded) {
			t.Errorf("err %v", r.err)
		}
		noCall(t, calls)
	})
	// The context's own error, when it ended first.
	t.Run("a deadline", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) { // the time passes only once the fetch waits
			s := previewSession(t, fakeAddress)
			calls := fakeFetch(s, false)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			r := got(t, run(s.FetchPreview(ctx, picURL("a"))))
			nextCall(t, calls)
			if !errors.Is(r.err, context.DeadlineExceeded) {
				t.Errorf("err %v", r.err)
			}
		})
	})
}

// The context ending as the turn comes: no request without a turn, and no
// turn is lost.
func TestPreviewCancelAsTheTurnComes(t *testing.T) {
	s := previewSession(t, fakeAddress)
	var atOnce atomic.Int32
	var bad atomic.Bool
	calls := make(chan string, 1000)
	s.previews.fetch = func(ctx context.Context, _, url string, _ preview.Origins) (image.Image, image.Point, error) {
		if atOnce.Add(1) != 1 {
			bad.Store(true)
		}
		defer atOnce.Add(-1)
		calls <- url
		return image.NewRGBA(image.Rect(0, 0, 1, 1)), image.Pt(1, 1), ctx.Err()
	}
	for i := range 200 {
		first := s.FetchPreview(t.Context(), picURL("first"))
		ctx, cancel := context.WithCancel(t.Context())
		target := s.FetchPreview(ctx, picURL("target"))
		last := s.FetchPreview(t.Context(), picURL("last"))
		c, l := run(target), run(last)
		if i%2 == 0 {
			// Before the turn comes: never a request.
			cancel()
			got(t, run(first))
		} else {
			f := run(first)
			cancel()
			got(t, f)
		}
		if r := got(t, c); r.err != nil && !errors.Is(r.err, context.Canceled) {
			t.Fatal(r.err)
		}
		if r := got(t, l); r.err != nil {
			t.Fatal("the turn was lost:", r.err)
		}
		for len(calls) > 0 {
			if <-calls == picURL("target") && i%2 == 0 {
				t.Fatal("a request after the cancel")
			}
		}
		cancel()
	}
	if bad.Load() {
		t.Error("two fetches at once")
	}
}

// A cancel wins over a failure that comes as it does: no words.
func TestPreviewCancelWinsOverFailure(t *testing.T) {
	for _, fail := range []error{preview.ErrRedirect, preview.ErrNoAnswer} {
		s := previewSession(t, fakeAddress)
		ctx, cancel := context.WithCancel(t.Context())
		s.previews.fetch = func(context.Context, string, string, preview.Origins) (image.Image, image.Point, error) {
			cancel()
			return nil, image.Point{}, fail
		}
		if r := got(t, run(s.FetchPreview(ctx, picURL("a")))); !errors.Is(r.err, context.Canceled) {
			t.Errorf("%v: err %v", fail, r.err)
		}
	}
	for _, code := range []int{http.StatusNotFound, http.StatusFound} {
		ctx, cancel := context.WithCancel(t.Context())
		address, origin := pictureServer(t, func(w http.ResponseWriter, _ *http.Request) {
			cancel()
			w.WriteHeader(code)
		})
		r := got(t, run(previewSession(t, address).FetchPreview(ctx, origin+"/a")))
		if !errors.Is(r.err, context.Canceled) {
			t.Errorf("%d: err %v", code, r.err)
		}
	}
}

// A fetch needs no WebSocket: before Run and while the session reconnects.
func TestPreviewWithoutAConnection(t *testing.T) {
	var requests atomic.Int32
	address, origin := pictureServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		writePicture(w, r)
	})
	s := previewSession(t, address)
	if r := got(t, run(s.FetchPreview(t.Context(), origin+"/before"))); r.err != nil {
		t.Fatal(r.err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	backoff := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Run(ctx)
	}()
	go func() {
		seen := false
		for e := range s.Events() {
			if sc, ok := e.(StateChanged); ok && sc.State == Backoff && !seen {
				seen = true
				close(backoff)
			}
		}
	}()
	<-backoff
	requests.Store(0)
	f := s.FetchPreview(t.Context(), origin+"/down")
	if r := got(t, run(f)); r.err != nil {
		t.Fatal(r.err)
	}
	if r := got(t, run(f)); !errors.Is(r.err, context.Canceled) || requests.Load() != 1 {
		t.Errorf("err %v, %d requests", r.err, requests.Load())
	}
	cancel()
	<-done
}

func TestHasPreview(t *testing.T) {
	for _, tc := range []struct {
		server, url string
		want        bool
	}{
		{"wss://chat.example/ws", "https://chat.example/a", true},
		{"wss://chat.example/ws", "https://other.example/a", false},
		{"wss://chat.example/ws", "http://chat.example/a", false},
		{"wss://chat.example/ws", "://", false},
		{"ws://127.0.0.1:9000/ws", "http://127.0.0.1:9000/a", true},
		{"ws://chat.example/ws", "http://chat.example/a", true},
		{"ws://chat.example/ws", "http://other.example/a", true},
		{"ws://chat.example/ws", "http://%zz", false},
	} {
		s, err := New(Config{Address: tc.server, Insecure: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := s.HasPreview(tc.url); got != tc.want {
			t.Errorf("%s from %s: %v", tc.url, tc.server, got)
		}
	}
}

func TestPreviewNoneTakesNoPlace(t *testing.T) {
	s := previewSession(t, fakeAddress)
	calls := fakeFetch(s, false)
	holds := s.FetchPreview(t.Context(), picURL("a"))
	_ = holds // never run: it keeps the turn
	none := s.FetchPreview(t.Context(), "https://other.example/a")
	if r := got(t, run(none)); !errors.Is(r.err, ErrNoPreview) {
		t.Errorf("err %v", r.err)
	}
	if r := got(t, run(none)); !errors.Is(r.err, context.Canceled) {
		t.Errorf("run again: %v", r.err)
	}
	if len(s.previews.asks) != 1 {
		t.Errorf("%d places", len(s.previews.asks))
	}
	noCall(t, calls)
}

// A failure has preview's words, once; neither a log nor the frame log of a
// live session gets the address.
func TestPreviewFailureNotRetriedOrLogged(t *testing.T) {
	var mu sync.Mutex
	var log bytes.Buffer
	write := writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return log.Write(p)
	})
	srv := fakeserver.Start(t) // answers a GET that is no WebSocket with 426
	h := start(t, srv, func(c *Config) {
		c.Log = slog.New(slog.NewTextHandler(write, &slog.HandlerOptions{Level: slog.LevelDebug}))
		c.Frames = func(_ string, frame []byte) { _, _ = write.Write(frame) }
	})
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	hits := srv.Hits()
	url := "http" + strings.TrimPrefix(srv.URL, "ws") + "s3cr3tpath?key=s3cr3tquery"
	r := got(t, run(h.s.FetchPreview(t.Context(), url)))
	if r.err == nil || r.err.Error() != "the server says 426" || srv.Hits() != hits+1 {
		t.Errorf("err %v, %d requests", r.err, srv.Hits()-hits)
	}
	h.cancel()
	h.runEnded()
	mu.Lock()
	defer mu.Unlock()
	if log.Len() == 0 || strings.Contains(log.String(), "s3cr3t") {
		t.Errorf("logged: %s", log.String())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// endless is a context of another package's kind that never ends. It counts
// what is registered on it and not taken back.
type endless struct {
	context.Context
	done chan struct{}
	mu   sync.Mutex
	held int
}

func (e *endless) Done() <-chan struct{} { return e.done }

func (e *endless) AfterFunc(func()) func() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.held++
	return sync.OnceValue(func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.held--
		return true
	})
}

// The fetches are cancelled before the event that tells of the sign-out is
// taken, while Run waits to send it. Once Run has returned, its context, which
// in the UI lasts longer, holds nothing of the session.
func TestPreviewsEndBeforeTheSignOutIsSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		s, err := New(Config{Address: srv.URL, DialContext: srv.Dial})
		if err != nil {
			t.Fatal(err)
		}
		calls := fakeFetch(s, false)
		ctx := &endless{Context: context.Background(), done: make(chan struct{})}
		ended := make(chan error, 1)
		go func() { ended <- s.Run(ctx) }()
		live := make(chan struct{})
		go func() {
			defer close(live)
			for e := range s.Events() {
				if sc, ok := e.(StateChanged); ok && sc.State == Live {
					return
				}
			}
		}()
		c := srv.Accept()
		signIn(t, c, guestServer, `{"joined":[]}`)
		<-live
		fetching := run(s.FetchPreview(t.Context(), "http://localhost/a"))
		a := nextCall(t, calls)
		c.Send(`{"error":{"code":-32001,"message":"Banned"}}`)
		for signedOut := false; !signedOut; {
			synctest.Wait() // Run waits to send the next event
			cancelled := a.ctx.Err() != nil
			e, ok := <-s.Events()
			if !ok {
				t.Fatal("no sign-out")
			}
			if sc, is := e.(StateChanged); is && sc.State == SignedOut {
				signedOut = true
				if !cancelled {
					t.Error("the sign-out is sent with the fetch going on")
				}
			}
		}
		if r := got(t, fetching); !errors.Is(r.err, context.Canceled) {
			t.Errorf("err %v", r.err)
		}
		var ee *EndError
		if err := <-ended; !errors.As(err, &ee) || ee.State != SignedOut {
			t.Errorf("Run = %v", err)
		}
		synctest.Wait()
		ctx.mu.Lock()
		defer ctx.mu.Unlock()
		if ctx.held != 0 {
			t.Errorf("Run's context still holds %d functions", ctx.held)
		}
	})
}

// Once a sign-out is reported, and once Run's context has ended, every fetch
// is cancelled and none starts. (That the cancel comes first:
// TestPreviewsEndBeforeTheSignOutIsSent.)
func TestPreviewsEndWithTheSession(t *testing.T) {
	for _, how := range []string{"a sign-out", "a quit"} {
		t.Run(how, func(t *testing.T) {
			srv := fakeserver.Start(t)
			var calls <-chan *fetchCall
			h := startWith(t, srv, nil, func(s *Session) { calls = fakeFetch(s, false) })
			c := srv.Accept()
			signIn(t, c, guestServer, `{"joined":[]}`)
			h.waitState(Live)
			url := "http" + strings.TrimPrefix(srv.URL, "ws") + "a"
			fetching := run(h.s.FetchPreview(t.Context(), url))
			nextCall(t, calls)
			waits := run(h.s.FetchPreview(t.Context(), url))
			unrun := h.s.FetchPreview(t.Context(), url)
			if how == "a quit" {
				h.cancel()
			} else {
				c.Send(`{"error":{"code":-32001,"message":"Banned"}}`)
				h.waitState(SignedOut)
			}
			if r := got(t, run(h.s.FetchPreview(t.Context(), url))); !errors.Is(r.err, context.Canceled) {
				t.Errorf("a later ask: %v", r.err)
			}
			for _, ch := range []<-chan fetched{fetching, waits, run(unrun)} {
				if r := got(t, ch); !errors.Is(r.err, context.Canceled) {
					t.Errorf("err %v", r.err)
				}
			}
			noCall(t, calls)
			h.runEnded()
		})
	}
}

// M3.12e1, B10: FetchPicture keeps the picture at its own size, where
// FetchPreview makes it small.
func TestFetchPictureKeepsItsSize(t *testing.T) {
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewGray(image.Rect(0, 0, 1000, 600))); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body.Bytes())
	}))
	t.Cleanup(server.Close)
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	s, err := New(Config{Address: "wss" + strings.TrimPrefix(server.URL, "https") + "/ws", RootCAs: pool})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fetch func() (Preview, error)
		size  image.Point
	}{
		{s.FetchPreview(t.Context(), server.URL+"/p"), image.Pt(800, 480)},
		{s.FetchPicture(t.Context(), server.URL+"/p"), image.Pt(1000, 600)},
	} {
		r := got(t, run(tc.fetch))
		if r.err != nil || r.p.Image.Bounds().Size() != tc.size || r.p.Size != image.Pt(1000, 600) {
			t.Errorf("%v of %v, %v, want %v", r.p.Image, r.p.Size, r.err, tc.size)
		}
	}
}
