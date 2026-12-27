package client

import (
	"image"
	"math/rand/v2"
	"slices"
	"testing"
)

func picture(w, h int) Preview {
	return Preview{Image: image.NewRGBA(image.Rect(0, 0, w, h)), Size: image.Pt(w, h)}
}

// kept returns the store's keys, those out of view in their order, and
// checks what it counts.
func kept(t *testing.T, s *Pictures[string]) (held, out []string) {
	t.Helper()
	var bytes int64
	for k, e := range s.held {
		held = append(held, k)
		bytes += pictureBytes(e.p)
		if (e.out == nil) != s.view[k] {
			t.Fatalf("%q: out %v, in view %v", k, e.out != nil, s.view[k])
		}
	}
	if bytes != s.bytes {
		t.Fatalf("%d bytes counted, %d held", s.bytes, bytes)
	}
	slices.Sort(held)
	for e := s.out.Front(); e != nil; e = e.Next() {
		out = append(out, e.Value.(string))
	}
	return held, out
}

// Each cell of the table of the pictures kept, with room for three of one
// pixel.
func TestPicturesKept(t *testing.T) {
	one := picture(1, 1)
	three := func(view ...string) *Pictures[string] {
		s := NewPictures[string]()
		s.max = 12
		s.SetView(view)
		return s
	}
	add := func(s *Pictures[string], keys ...string) {
		for _, k := range keys {
			s.Add(k, one)
		}
	}
	for name, tc := range map[string]struct {
		do        func() *Pictures[string]
		held, out []string
	}{
		"added, in the list": {func() *Pictures[string] {
			s := three("a")
			add(s, "a", "b", "c", "d")
			return s
		}, []string{"a", "c", "d"}, []string{"c", "d"}},
		"added, not in the list, no room": {func() *Pictures[string] {
			s := three("a", "b", "c")
			add(s, "a", "b", "c", "d")
			return s
		}, []string{"a", "b", "c"}, nil},
		"replaced in the list": {func() *Pictures[string] {
			s := three("a")
			add(s, "a", "b", "c")
			s.Add("a", picture(1, 1))
			return s
		}, []string{"a", "b", "c"}, []string{"b", "c"}},
		"replaced out of the list, latest gone": {func() *Pictures[string] {
			s := three()
			add(s, "a", "b", "a")
			return s
		}, []string{"a", "b"}, []string{"b", "a"}},
		"dropped, added again in the list": {func() *Pictures[string] {
			s := three("a")
			add(s, "a")
			s.Drop("a")
			if _, ok := s.Get("a"); ok {
				t.Error("dropped, still there")
			}
			add(s, "a", "b", "c", "d")
			return s
		}, []string{"a", "c", "d"}, []string{"c", "d"}},
		"dropped, not in the list": {func() *Pictures[string] {
			s := three()
			add(s, "a", "b")
			s.Drop("a")
			s.Drop("unknown")
			return s
		}, []string{"b"}, []string{"b"}},
		"a new list names it": {func() *Pictures[string] {
			s := three()
			add(s, "a", "b", "c")
			s.SetView([]string{"a", "a", "not yet there"})
			add(s, "d")
			return s
		}, []string{"a", "c", "d"}, []string{"c", "d"}},
		"a new list does not: the first in the old list is longest out": {func() *Pictures[string] {
			s := three("b", "a")
			add(s, "a", "b", "c")
			s.SetView(nil)
			return s
		}, []string{"a", "b", "c"}, []string{"c", "b", "a"}},
		"already out, keeps its place": {func() *Pictures[string] {
			s := three("a")
			add(s, "a", "b", "c")
			s.SetView([]string{})
			s.SetView([]string{})
			return s
		}, []string{"a", "b", "c"}, []string{"b", "c", "a"}},
		"the limit passed, those in view stay": {func() *Pictures[string] {
			s := three("a", "b", "c", "d")
			add(s, "old", "a", "b", "c", "d")
			return s
		}, []string{"a", "b", "c", "d"}, nil},
		"a list that lets one go over the limit": {func() *Pictures[string] {
			s := three("a", "b", "c", "d")
			add(s, "a", "b", "c", "d")
			s.SetView([]string{"b", "c", "d"})
			return s
		}, []string{"b", "c", "d"}, nil},
		"the longest out goes first": {func() *Pictures[string] {
			s := three()
			add(s, "a", "b", "c", "d")
			return s
		}, []string{"b", "c", "d"}, []string{"b", "c", "d"}},
	} {
		t.Run(name, func(t *testing.T) {
			held, out := kept(t, tc.do())
			if !slices.Equal(held, tc.held) || !slices.Equal(out, tc.out) {
				t.Errorf("held %v, out %v; want %v, %v", held, out, tc.held, tc.out)
			}
		})
	}
}

// 64 MiB holds 43 of the largest.
func TestPicturesLimit(t *testing.T) {
	s := NewPictures[int]()
	p := picture(800, 480)
	for i := range 50 {
		s.Add(i, p)
	}
	if len(s.held) != 43 || s.bytes > MaxPictureBytes {
		t.Errorf("%d held, %d bytes", len(s.held), s.bytes)
	}
	if _, ok := s.Get(6); ok {
		t.Error("the longest out is held")
	}
	if _, ok := s.Get(7); !ok {
		t.Error("a later one is gone")
	}
}

func TestPicturesProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	keys := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for range 300 {
		s := NewPictures[string]()
		s.max = int64(4 * (1 + r.IntN(20)))
		for range 100 {
			k := keys[r.IntN(len(keys))]
			switch r.IntN(4) {
			case 0, 1:
				s.Add(k, picture(1+r.IntN(3), 1+r.IntN(3)))
			case 2:
				s.Drop(k)
			case 3:
				var view []string
				for range r.IntN(5) {
					view = append(view, keys[r.IntN(len(keys))])
				}
				s.SetView(view)
			}
			held, out := kept(t, s)
			var inView int64
			for _, k := range held {
				if s.view[k] {
					inView += pictureBytes(s.held[k].p)
				}
			}
			if s.bytes > s.max && s.bytes != inView {
				t.Fatalf("%d bytes over %d, %d in view, out %v", s.bytes, s.max, inView, out)
			}
		}
	}
}

func TestPicturesKeepNoMoreThanTheyHold(t *testing.T) {
	s := NewPictures[int]()
	s.max = 4 * 10
	p := picture(1, 1)
	for i := range 100_000 {
		s.SetView([]int{i})
		s.Add(i, p)
		if i%3 == 0 {
			s.Drop(i)
		}
	}
	if len(s.held) > 11 || s.out.Len() > len(s.held) || len(s.view) != 1 || len(s.viewed) != 1 {
		t.Errorf("%d held, %d out, %d and %d viewed", len(s.held), s.out.Len(), len(s.view), len(s.viewed))
	}
}
