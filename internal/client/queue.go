package client

import (
	"errors"
	"sync"

	"github.com/laraande/apron-tui/internal/proto"
)

// QueueBytesMax is the most bytes of server frames that wait for the loop
// together, beside the places of its queue (docs/DESIGN.md §4.6). A frame
// is at most ReadLimit, and always goes in when nothing waits.
const QueueBytesMax = 32 << 20

// queueBytes counts the bytes of the frames queued for one connection's
// loop. Only the connection's reader takes, and waits; the loop gives back.
type queueBytes struct {
	mu    sync.Mutex
	held  int
	freed chan struct{} // holds one token after a give
}

func newQueueBytes() *queueBytes {
	return &queueBytes{freed: make(chan struct{}, 1)}
}

// take counts n bytes once they fit; false when done closed first.
func (q *queueBytes) take(n int, done <-chan struct{}) bool {
	for {
		q.mu.Lock()
		fits := q.held == 0 || q.held+n <= QueueBytesMax
		if fits {
			q.held += n
		}
		q.mu.Unlock()
		if fits {
			return true
		}
		select {
		case <-q.freed:
		case <-done:
			return false
		}
	}
}

// give frees n bytes that were taken.
func (q *queueBytes) give(n int) {
	if n == 0 {
		return
	}
	q.mu.Lock()
	q.held -= n
	q.mu.Unlock()
	select {
	case q.freed <- struct{}{}:
	default:
	}
}

// frameSize is what a message of the server's keeps in memory while it
// waits: its decoded parts (DecodeFrame copies them out of the frame). It
// is 0 for the session's own messages, which wait for a place only.
func frameSize(m any) int {
	switch m := m.(type) {
	case frameMsg:
		return len(m.f.ID) + len(m.f.Method) + len(m.f.Params)
	case replyMsg:
		res, err := m.call.Result()
		n := len(res)
		var pe *proto.Error
		if errors.As(err, &pe) {
			n += len(pe.Message) + len(pe.Data)
		}
		return n
	case connErrMsg:
		return len(m.e.Message) + len(m.e.Data)
	}
	return 0
}
