package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/preview"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// mediaServer is a server frame that lists origins (ext:media).
func mediaServer(origins ...string) string {
	list := make([]string, len(origins))
	for i, o := range origins {
		list[i] = fmt.Sprintf("%q", o)
	}
	return `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","ext:media"],"title":"Fake",` +
		`"ext":{"media":{"origins":[` + strings.Join(list, ",") + `]}}}`
}

// runSession runs s and hands on each ServerChanged and state until ctx
// ends; the returned function ends the run.
func runSession(t *testing.T, s *Session) (frames <-chan struct{}, states <-chan State, stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	f, st := make(chan struct{}, 64), make(chan State, 64)
	go func() {
		defer close(done)
		_ = s.Run(ctx)
	}()
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for e := range s.Events() {
			switch ev := e.(type) {
			case ServerChanged:
				f <- struct{}{}
			case StateChanged:
				select {
				case st <- ev.State:
				default:
				}
			}
		}
	}()
	return f, st, func() {
		cancel()
		<-done
		<-drained
	}
}

const mediaURL = "https://media.example/a"

// M3.12d, B6: no list before the first frame; each frame replaces it, also
// with none; an invalid one leaves it; it stays while the connection is down;
// another session's list counts for nothing.
func TestMediaListOfASession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		s, err := New(Config{Address: srv.URL, DialContext: srv.Dial})
		if err != nil {
			t.Fatal(err)
		}
		other, err := New(Config{Address: srv.URL, DialContext: srv.Dial})
		if err != nil {
			t.Fatal(err)
		}
		has := func(step string, want bool) {
			t.Helper()
			synctest.Wait()
			if got := s.HasPreview(mediaURL); got != want {
				t.Errorf("%s: HasPreview = %v", step, got)
			}
			if other.HasPreview(mediaURL) {
				t.Errorf("%s: the other session has it", step)
			}
		}
		has("before the first frame", false)
		_, _, stop := runSession(t, s)
		defer stop()
		c := srv.Accept()
		signIn(t, c, mediaServer("https://media.example"), `{"joined":[]}`)
		has("listed", true)
		c.SendServer(mediaServer("https://other.example"))
		has("replaced", false)
		c.SendServer(mediaServer("https://media.example"))
		has("listed again", true)
		c.SendServer(`{"apron":"nope","capabilities":["ext:media"]}`)
		has("after an invalid frame", true)
		c.SendServer(mediaServer())
		has("an empty list", false)
		c.SendServer(mediaServer("https://media.example"))
		has("listed", true)
		c.SendServer(guestServer)
		has("no ext:media", false)
		c.SendServer(mediaServer("https://media.example"))
		has("listed", true)
		c.Close()
		has("the connection down", true)
	})
}

// M3.12d, B9: an ask made while its URL was listed, its turn coming after a
// frame dropped it, makes no request, and the next ask has its turn.
func TestMediaDroppedBeforeItsTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		var media, own atomic.Int32
		dial := func(ctx context.Context, network, address string) (net.Conn, error) {
			switch address {
			case "media.example:443":
				media.Add(1)
				return nil, errors.New("refused")
			case "files.example:443":
				own.Add(1)
				return nil, errors.New("refused")
			}
			return srv.Dial(ctx, network, address)
		}
		s, err := New(Config{Address: srv.URL, DialContext: dial})
		if err != nil {
			t.Fatal(err)
		}
		_, _, stop := runSession(t, s)
		defer stop()
		c := srv.Accept()
		signIn(t, c, mediaServer("https://media.example", "https://files.example"), `{"joined":[]}`)
		synctest.Wait()

		ctx, cancel := context.WithCancel(t.Context())
		s.FetchPreview(ctx, "https://files.example/first") // holds the turn
		second := s.FetchPreview(t.Context(), mediaURL)
		third := s.FetchPreview(t.Context(), "https://files.example/third")
		c.SendServer(mediaServer("https://files.example"))
		synctest.Wait()
		cancel()
		if r := got(t, run(second)); !errors.Is(r.err, ErrNoPreview) || media.Load() != 0 {
			t.Errorf("err %v, %d requests", r.err, media.Load())
		}
		if r := got(t, run(third)); r.err == nil || own.Load() != 1 {
			t.Errorf("err %v, %d requests", r.err, own.Load())
		}
	})
}

// M3.12d over real connections: the picture comes from the second server that
// the frame lists, and after a frame without it there is no preview.
func TestMediaOverRealConnections(t *testing.T) {
	var requests atomic.Int32
	pics := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		writePicture(w, r)
	}))
	defer pics.Close()
	srv := fakeserver.Start(t)
	s, err := New(Config{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	frames, _, stop := runSession(t, s)
	defer stop()
	c := srv.Accept()
	signIn(t, c, mediaServer(pics.URL), `{"joined":[]}`)
	<-frames
	url := pics.URL + "/a"
	if !s.HasPreview(url) {
		t.Fatal("no preview for the listed address")
	}
	r := got(t, run(s.FetchPreview(t.Context(), url)))
	if r.err != nil || r.p.Size.X != 1000 || requests.Load() != 1 {
		t.Fatalf("%v, %v, %d requests", r.err, r.p.Size, requests.Load())
	}
	c.SendServer(mediaServer())
	<-frames
	if s.HasPreview(url) {
		t.Error("a preview for a dropped address")
	}
	if r := got(t, run(s.FetchPreview(t.Context(), url))); !errors.Is(r.err, ErrNoPreview) || requests.Load() != 1 {
		t.Errorf("%v, %d requests", r.err, requests.Load())
	}
}

// M3.12d, B9: frames change the list while previews are asked about and
// fetched (run with -race).
func TestMediaListChangesUnderUse(t *testing.T) {
	pics := httptest.NewServer(http.HandlerFunc(writePicture))
	defer pics.Close()
	srv := fakeserver.Start(t)
	s, err := New(Config{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	frames, _, stop := runSession(t, s)
	defer stop()
	c := srv.Accept()
	signIn(t, c, mediaServer(pics.URL), `{"joined":[]}`)
	<-frames
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				s.HasPreview(pics.URL + "/a")
				_, err := s.FetchPreview(context.Background(), pics.URL+"/a")()
				if err != nil && !errors.Is(err, ErrNoPreview) {
					t.Error(err)
				}
			}
		}()
	}
	for i := range 40 {
		if i%2 == 0 {
			c.SendServer(mediaServer())
		} else {
			c.SendServer(mediaServer(pics.URL))
		}
		<-frames
	}
	wg.Wait()
}

// M3.12d, B10: the entries of a frame are read once, whatever is asked of
// the list after.
func TestMediaListReadOncePerFrame(t *testing.T) {
	const n = 10_000
	entries := make([]string, n)
	for i := range entries {
		entries[i] = fmt.Sprintf("https://media%d.example", i)
	}
	srv := fakeserver.Start(t)
	s, err := New(Config{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	var reads, read atomic.Int64
	s.previews.read = func(list []string) preview.Origins {
		reads.Add(1)
		read.Add(int64(len(list)))
		return preview.NewOrigins(list)
	}
	frames, _, stop := runSession(t, s)
	defer stop()
	c := srv.Accept()
	signIn(t, c, mediaServer(entries...), `{"joined":[]}`)
	<-frames
	for i := range n {
		if !s.HasPreview(fmt.Sprintf("https://media%d.example/a", i)) {
			t.Fatalf("file %d", i)
		}
	}
	if reads.Load() != 1 || read.Load() != n {
		t.Errorf("%d reads of %d entries", reads.Load(), read.Load())
	}
}
