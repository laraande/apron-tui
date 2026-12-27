package client

import (
	"cmp"
	"context"
	"errors"
	"image"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/laraande/apron-tui/internal/preview"
)

// A server's image previews, the og.image of a file card (§4.8.1), are
// fetched one at a time, in the order asked (docs/DESIGN.md §8.10). The
// fetch is an HTTP GET of its own: it needs no connection, and goes on while
// the session reconnects. Nothing is retried, and nothing is logged: a
// preview's address may be secret (§9.6).

// Preview is a preview's picture as the client hands it out.
type Preview struct {
	// Image is the picture made small: at most 800 by 480 pixels of 4
	// bytes each, its bounds starting at (0,0).
	Image image.Image
	// Size is the picture's own, upright, before it was made small.
	Size image.Point
}

// ErrNoPreview is the answer for an address that has no preview: it is not
// fetched, and there is nothing to show (HasPreview). Every other error of a
// fetch has the words that follow "no preview: ", but for a context's, which
// is a cancel and no failure.
var ErrNoPreview = preview.ErrNoPreview

// previewQueue is a session's asks for previews, in the order made.
type previewQueue struct {
	mu   sync.Mutex
	asks []*previewAsk // asks[0] has the turn
	// ended: the session is over (stop). run is Run's context once it runs,
	// which is looked at too, since its end reaches stop a moment later.
	ended bool
	run   context.Context
	// release takes stop off Run's context, which may outlive the session.
	release func() bool
	// fetch is preview.Fetcher.Fetch with the session's roots and dialer;
	// tests replace it.
	fetch func(ctx context.Context, server, url string) (image.Image, image.Point, error)
}

type previewAsk struct {
	ctx     context.Context // ends with the caller's and with the session
	cancel  context.CancelFunc
	turn    chan struct{} // closed when the ask is the first
	started bool          // its fetch runs, so only its function removes it
}

// HasPreview says, with no request, whether url, named by this session's
// server, has a preview. A ws:// server of another machine does for every
// address that parses: the fetch then fails and says why (§9.5).
func (s *Session) HasPreview(url string) bool {
	return !errors.Is(preview.Check(s.cfg.Address, url), preview.ErrNoPreview)
}

// FetchPreview takes a place in the order of the session's previews, without
// blocking, and returns the function that waits for the turn, fetches the
// picture at url and returns it. It blocks, so a command runs it. The turn
// alone starts nothing: an ask whose function is never run holds its place
// until ctx or the session ends. When either ends, the function returns that
// context's error (context.Canceled for the session's), also when a failure
// came with it. Run a second time it returns context.Canceled, and takes and
// gives no turn. An address without a preview, asked before either ends,
// takes no place: the function returns ErrNoPreview at once, whatever has
// ended since the ask.
func (s *Session) FetchPreview(ctx context.Context, url string) func() (Preview, error) {
	var called atomic.Bool
	q := &s.previews
	a, err := q.ask(ctx, s.HasPreview(url))
	return func() (Preview, error) {
		if !called.CompareAndSwap(false, true) {
			return Preview{}, context.Canceled
		}
		if err != nil {
			return Preview{}, err
		}
		select {
		case <-a.turn:
		case <-a.ctx.Done():
		}
		defer q.done(a)
		if err := q.start(a); err != nil {
			return Preview{}, err
		}
		img, size, err := q.fetch(a.ctx, s.cfg.Address, url)
		// A cancel is no failure, and wins over one that came with it.
		if cancelled := q.cancelled(a); cancelled != nil {
			return Preview{}, cancelled
		}
		if err != nil {
			return Preview{}, err
		}
		return Preview{Image: img, Size: size}, nil
	}
}

// ask puts a new ask at the end of the order, or says why none is made.
func (q *previewQueue) ask(ctx context.Context, has bool) (*previewAsk, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.over() {
		return nil, cmp.Or(ctx.Err(), context.Canceled)
	}
	if !has {
		return nil, ErrNoPreview
	}
	a := &previewAsk{turn: make(chan struct{})}
	a.ctx, a.cancel = context.WithCancel(ctx)
	q.asks = append(q.asks, a)
	if len(q.asks) == 1 {
		close(a.turn)
	}
	// An ask that waits, or whose function is not run, leaves the order
	// when its context ends.
	context.AfterFunc(a.ctx, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		if !a.started {
			q.remove(a)
		}
	})
	return a, nil
}

// over says whether the session has ended. q.mu is held.
func (q *previewQueue) over() bool {
	return q.ended || (q.run != nil && q.run.Err() != nil)
}

// cancelled is the error of an ask whose context or session has ended.
func (q *previewQueue) cancelled(a *previewAsk) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	if q.over() {
		return context.Canceled
	}
	return nil
}

// start begins a's fetch, once its turn came or its context ended.
func (q *previewQueue) start(a *previewAsk) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := a.ctx.Err(); err != nil {
		return err
	}
	if q.over() {
		return context.Canceled
	}
	a.started = true
	return nil
}

// done gives a's place up.
func (q *previewQueue) done(a *previewAsk) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.remove(a)
	a.cancel()
}

// remove takes a out of the order, if it is in it, and gives the turn on.
// q.mu is held.
func (q *previewQueue) remove(a *previewAsk) {
	i := slices.Index(q.asks, a)
	if i < 0 {
		return
	}
	q.asks = slices.Delete(q.asks, i, i+1)
	if i == 0 && len(q.asks) > 0 {
		close(q.asks[0].turn)
	}
}

// running notes Run's context: its end ends the session's previews.
func (q *previewQueue) running(ctx context.Context) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.run = ctx
	q.release = context.AfterFunc(ctx, q.stop)
}

// stop ends the session's previews: the fetch and all that wait are
// cancelled before it returns, and no other starts.
func (q *previewQueue) stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ended = true
	if q.release != nil {
		q.release()
	}
	for _, a := range q.asks {
		a.cancel()
	}
	q.asks = nil
}
