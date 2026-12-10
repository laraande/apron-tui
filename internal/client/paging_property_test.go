package client

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// C16, UX-8: I1 for every segment (docs/DESIGN.md §6.1). The model server
// of TestRecoveryProperty plays a random script against a session whose
// recoveries stop at one forward page, so that gaps form, while the
// script asks page loads of random rows (LoadGap from either side,
// LoadOlder, LoadNewer), also between connections. After every action
// every record of the log in each segment, above the floor, is applied;
// at rest the recovery invariants of TestRecoveryProperty hold too.
func TestPagingKeepsI1(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { pagingRun(t, seed) })
		})
	}
}

// load asks a random page load of room a, from the segments the session
// holds now.
func (m *model) load() {
	var segs []store.Segment
	inspect(m.h, func(s *store.Store) {
		if s != nil {
			segs = s.Segments("a")
		}
	})
	if len(segs) == 0 {
		m.h.s.LoadOlder("a", 0)
		return
	}
	i := m.r.IntN(len(segs))
	switch m.r.IntN(4) {
	case 0:
		m.h.s.LoadOlder("a", 0)
	case 1:
		m.h.s.LoadOlder("a", segs[i].Lo)
	case 2:
		m.h.s.LoadNewer("a", segs[i].Hi)
	default:
		m.h.s.LoadGap("a", segs[i].Hi+1, Side(m.r.IntN(2)))
	}
}

// checkSegments asserts I1 for every segment.
func (m *model) checkSegments(step int) {
	m.t.Helper()
	synctest.Wait()
	var fail string
	inspect(m.h, func(s *store.Store) {
		if s == nil {
			return
		}
		ri, _ := s.Room("a")
		segs := s.Segments("a")
		for k, g := range segs {
			if k > 0 && g.Lo <= segs[k-1].Hi+1 {
				fail = fmt.Sprintf("step %d: segments %+v touch", step, segs)
				return
			}
			lo := max(g.Lo, ri.Floor)
			for _, x := range m.log {
				if x.log < lo || x.log > g.Hi {
					continue
				}
				if got, ok := s.Message(x.msg); !ok || got.Log < x.log {
					fail = fmt.Sprintf("step %d: I1: record %+v in segment %+v of %+v not applied (store %+v)", step, x, g, segs, got)
					return
				}
			}
		}
	})
	if fail != "" {
		m.t.Fatal(fail)
	}
}

func pagingRun(t *testing.T, seed uint64) {
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(c *Config) { c.PageCap = func(string) int { return 1 } })
	m := &model{t: t, r: rand.New(rand.NewPCG(seed, 11)), h: h, seen: map[string]int{}, floor: 1}
	for range 3 {
		m.commit()
	}
	m.connect()
	for step := range 200 {
		switch n := m.r.IntN(12); {
		case n < 4:
			m.commit()
		case n < 7:
			m.serve()
		case n < 9:
			m.load()
		case n < 10:
			if m.r.IntN(4) == 0 {
				m.retain()
			}
			if m.signed {
				m.c.Notify("room_update", `{"updated":[`+m.roomJSON()+`]}`)
			}
		default:
			m.c.Close()
			for range m.r.IntN(12) {
				m.commit() // past the cap: a gap
			}
			synctest.Wait()
			if m.r.IntN(2) == 0 {
				m.load() // held until the room is live (B3)
			}
			m.connect()
		}
		m.check(step, false)
		m.checkSegments(step)
	}
	if m.signed {
		m.c.Notify("room_update", `{"updated":[`+m.roomJSON()+`]}`)
	}
	for i := 0; m.serve(); i++ {
		if i > 10000 {
			t.Fatal("the client keeps asking")
		}
	}
	m.check(-1, true)
	m.checkSegments(-1)
	h.cancel()
	if err := <-h.done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
}
