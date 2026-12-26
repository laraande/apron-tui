package ui

import "github.com/laraande/apron-tui/internal/client"

// readEvents reads s's events into a large channel from the start, as
// client.Relay does in RunShell: a session holds none itself, so without a
// reader it waits before it connects. The test takes them when it likes.
func readEvents(s *client.Session) <-chan client.Event {
	ch := make(chan client.Event, 1<<12)
	go func() {
		defer close(ch)
		for e := range s.Events() {
			ch <- e
		}
	}()
	return ch
}
