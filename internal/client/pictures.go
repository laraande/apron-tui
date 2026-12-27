package client

import (
	"container/list"
	"sync"
)

// MaxPictureBytes is the most the preview pictures kept take, all servers
// together, counted by their pixels, 4 bytes each (docs/DESIGN.md §4.6).
const MaxPictureBytes = 64 << 20

// Pictures keeps the preview pictures of all sessions, in memory only, within
// MaxPictureBytes. Over it, those longest out of view are dropped first; one
// in view is never dropped, also when that leaves the limit passed, which the
// screen's size bounds. A key is the caller's. Safe for use from several
// goroutines.
type Pictures[K comparable] struct {
	mu    sync.Mutex
	max   int64 // MaxPictureBytes; tests set it
	bytes int64 // of the pictures held
	held  map[K]*keptPicture
	// view and viewed are the last list of the keys in view, as a set and
	// in its order, also those of pictures not held.
	view   map[K]bool
	viewed []K
	// out are the keys of the pictures held that are not in view, the
	// longest out first.
	out *list.List
}

type keptPicture struct {
	p   Preview
	out *list.Element // nil while in view
}

// NewPictures returns an empty store of pictures.
func NewPictures[K comparable]() *Pictures[K] {
	return &Pictures[K]{max: MaxPictureBytes, held: map[K]*keptPicture{}, out: list.New()}
}

func pictureBytes(p Preview) int64 {
	if p.Image == nil {
		return 0
	}
	b := p.Image.Bounds()
	return 4 * int64(b.Dx()) * int64(b.Dy())
}

// Add keeps p under k, in place of the one held there. Under a key that is
// not in view it counts as the latest gone out of view, and is dropped at
// once when those in view leave it no room.
func (s *Pictures[K]) Add(k K, p Preview) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.held[k]
	switch {
	case e == nil:
		e = &keptPicture{}
		s.held[k] = e
		if !s.view[k] {
			e.out = s.out.PushBack(k)
		}
	default:
		s.bytes -= pictureBytes(e.p)
		if e.out != nil {
			s.out.MoveToBack(e.out)
		}
	}
	e.p = p
	s.bytes += pictureBytes(p)
	s.trim()
}

// Get is the picture held under k; false for one never added or dropped.
func (s *Pictures[K]) Get(k K) (Preview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.held[k]; e != nil {
		return e.p, true
	}
	return Preview{}, false
}

// Drop frees the picture under k. The key stays in view if it was.
func (s *Pictures[K]) Drop(k K) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.held[k]
	if e == nil {
		return
	}
	if e.out != nil {
		s.out.Remove(e.out)
	}
	s.bytes -= pictureBytes(e.p)
	delete(s.held, k)
}

// SetView takes the whole list of the keys in view, each time it changes,
// also those of pictures not there yet. Of the pictures that go out of view
// with it, the first in the list before counts as longest out.
func (s *Pictures[K]) SetView(keys []K) {
	s.mu.Lock()
	defer s.mu.Unlock()
	view := make(map[K]bool, len(keys))
	var viewed []K
	for _, k := range keys {
		if view[k] {
			continue
		}
		view[k] = true
		viewed = append(viewed, k)
		if e := s.held[k]; e != nil && e.out != nil {
			s.out.Remove(e.out)
			e.out = nil
		}
	}
	for _, k := range s.viewed {
		if e := s.held[k]; e != nil && !view[k] {
			e.out = s.out.PushBack(k)
		}
	}
	s.view, s.viewed = view, viewed
	s.trim()
}

// trim drops the longest out of view until the limit holds or none is left
// but those in view. s.mu is held.
func (s *Pictures[K]) trim() {
	for s.bytes > s.max && s.out.Len() > 0 {
		k := s.out.Remove(s.out.Front()).(K)
		s.bytes -= pictureBytes(s.held[k].p)
		delete(s.held, k)
	}
}
