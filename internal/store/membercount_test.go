package store

import (
	"encoding/json/jsontext"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

type rec struct {
	log    LogID
	joined bool
	ids    []string
}

func (m rec) raw() jsontext.Value {
	e := make([]string, len(m.ids))
	for i, id := range m.ids {
		e[i] = fmt.Sprintf(`{"user":{"user_id":%q},"joined":%v}`, id, m.joined)
	}
	return jsontext.Value(fmt.Sprintf(`{"log_id":"%d","room_id":"r","members":[%s]}`, m.log, strings.Join(e, ",")))
}

type listFrame struct {
	pos   LogID
	count int
	ids   []string
}

func (f listFrame) raw() jsontext.Value {
	e := make([]string, len(f.ids))
	for i, id := range f.ids {
		e[i] = fmt.Sprintf(`{"user_id":%q}`, id)
	}
	return jsontext.Value(fmt.Sprintf(`{"room_id":"r","latest_log_id":"%d","member_count":%d,"members":[%s]}`, f.pos, f.count, strings.Join(e, ",")))
}

// own is the newest user_id where no account has two.
func own(uid string) string { return uid }

// N35 (M4.4a1 B9, B10): over random memberships in random order, some twice,
// with a list somewhere among them and sometimes a later one, held and total
// are those of the same records in log_id order, and the total is who is in
// the room, never below held. A list comes after at most one record above its
// position for each user: a server sends it before what is newer than it.
func TestN35_TotalAnyOrder(t *testing.T) {
	const pos = LogID(100)
	for seed := range 3000 {
		rnd := rand.New(rand.NewPCG(uint64(seed), 7))
		ids := []string{"a", "b", "c", "d", "e"}
		// The truth at pos: who is in, of whom the list names all but some.
		var named []string
		unnamed := 0
		in := map[string]bool{}
		for _, id := range ids {
			switch rnd.IntN(3) {
			case 0:
				named, in[id] = append(named, id), true
			case 1:
				unnamed, in[id] = unnamed+1, true
			}
		}
		list := listFrame{pos: pos, count: len(named) + unnamed, ids: named}
		var recs []rec
		now := map[string]bool{}
		for id, v := range in {
			now[id] = v
		}
		lg := pos
		for range rnd.IntN(7) {
			lg += LogID(1 + rnd.IntN(5))
			id := ids[rnd.IntN(len(ids))]
			// A person joins when out and leaves when in.
			now[id] = !now[id]
			recs = append(recs, rec{lg, now[id], []string{id}})
		}
		// A second list, as of one of the records.
		var later *listFrame
		cut := 0
		if len(recs) > 0 && rnd.IntN(2) == 0 {
			cut = 1 + rnd.IntN(len(recs))
			then := map[string]bool{}
			for id, v := range in {
				then[id] = v
			}
			for _, m := range recs[:cut] {
				then[m.ids[0]] = m.joined
			}
			later = &listFrame{pos: recs[cut-1].log}
			for _, id := range ids {
				if then[id] {
					later.count++
					if rnd.IntN(2) == 0 {
						later.ids = append(later.ids, id)
					}
				}
			}
		}
		apply := func(s *Store, order []rec, at, at2 int) (int, int) {
			for i := 0; i <= len(order); i++ {
				if i == at {
					s.ApplyRoom(list.raw(), FromFrame)
				}
				if i == at2 && later != nil {
					s.ApplyRoom(later.raw(), FromFrame)
				}
				if i < len(order) {
					s.ApplyMembership(order[i].raw())
				}
			}
			held, total := s.Accounts("r", own)
			return len(held), total
		}
		wantHeld, wantTotal := apply(New(Config{}), recs, 0, cut)
		order := append([]rec(nil), recs...)
		for _, m := range recs {
			if rnd.IntN(4) == 0 {
				order = append(order, m)
			}
		}
		rnd.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		// place is where a list of pos may come, at limit at the latest.
		place := func(pos LogID, limit int) int {
			above := map[string]LogID{}
			for i, m := range order[:limit] {
				if id := m.ids[0]; m.log <= pos {
					continue
				} else if above[id] == 0 {
					above[id] = m.log
				} else if above[id] != m.log {
					return i
				}
			}
			return limit
		}
		at, at2 := place(pos, rnd.IntN(len(order)+1)), 0
		if later != nil {
			at2 = place(later.pos, at+rnd.IntN(len(order)+1-at))
		}
		held, total := apply(New(Config{}), order, at, at2)
		if held != wantHeld || total != wantTotal {
			t.Fatalf("seed %d: held %d total %d, want %d %d\nlist %+v at %d, then %+v at %d\nrecords %+v\norder %+v", seed, held, total, wantHeld, wantTotal, list, at, later, at2, recs, order)
		}
		truth := 0
		for _, v := range now {
			if v {
				truth++
			}
		}
		if wantTotal != truth {
			t.Fatalf("seed %d: total %d, %d are in the room\nlist %+v\nrecords %+v", seed, wantTotal, truth, list, recs)
		}
	}
}

// N37, N35 (M4.4a1 B10): a membership dropped past the member limit moves
// neither the held count nor the total.
func TestN37_DroppedMembershipMovesNoCount(t *testing.T) {
	s := New(Config{Limits: Limits{Members: 2}})
	s.ApplyRoom(listFrame{pos: 100, count: 10, ids: []string{"a", "b"}}.raw(), FromFrame)
	s.ApplyMembership(rec{101, true, []string{"c"}}.raw())
	s.ApplyMembership(rec{102, true, []string{"d"}}.raw())
	s.ApplyMembership(rec{103, false, []string{"e"}}.raw()) // past the limit
	if held, total := s.Accounts("r", own); total != 12 || len(held) != 4 {
		t.Errorf("held %d total %d, want 4 12", len(held), total)
	}
}
