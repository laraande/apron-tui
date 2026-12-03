package client

import (
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The I2 and I4 property (docs/DESIGN.md §6.1, §11): a model server holds
// one room's log and plays a random script against the real session:
// commits delivered live, history requests answered late, in pages of
// random size, sometimes compacted, frames that report the head, and
// dropped connections. After every action:
//
//   - I1 for the tip: every record of the log in [lo, C] is applied (the
//     store's snapshot of its message is at least as new);
//   - C never passes the log's head;
//   - no change of a message is reported twice.
//
// At rest, after every request is answered, C is the head and every
// message whose newest record lies in the tip is exactly the model's.
func TestRecoveryProperty(t *testing.T) {
	for _, mode := range []StartMode{StartNewest, StartFromFloor, StartAtHead} {
		for seed := range uint64(25) {
			t.Run(fmt.Sprint(mode, "/", seed), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { propertyRun(t, mode, seed) })
			})
		}
	}
}

type modelRec struct {
	log, msg store.LogID
	deleted  bool
}

type model struct {
	t      *testing.T
	r      *rand.Rand
	h      *harness
	c      *fakeserver.Conn
	log    []modelRec
	floor  store.LogID // F: the server keeps the records from it on (§4.3.3)
	signed bool        // the current connection's auth was answered
	seen   map[string]int
	// onEvent, when set, sees every event in order, before the checks.
	onEvent func(Event)
}

func (m *model) head() store.LogID {
	if len(m.log) == 0 {
		return 1 // the room record
	}
	return m.log[len(m.log)-1].log
}

func (m *model) recJSON(x modelRec) string {
	if x.deleted {
		return fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"a","deleted":true}`, x.msg, x.log)
	}
	return fmt.Sprintf(`{"message_id":"%d","log_id":"%d","room_id":"a","from":{"user_id":"u"},"body":{"text":"v%d"}}`, x.msg, x.log, x.log)
}

func (m *model) roomJSON() string {
	return fmt.Sprintf(`{"room_id":"a","log_id":"1","latest_log_id":"%d","history_log_id":"%d"}`, m.head(), m.floor)
}

// retain discards the history below a new floor, at most up to the head.
func (m *model) retain() {
	m.floor = max(m.floor, m.floor+store.LogID(m.r.IntN(int(m.head()-m.floor)+2)))
}

func (m *model) commit() {
	x := modelRec{log: m.head() + 1}
	x.msg = x.log
	if len(m.log) > 0 && m.r.IntN(3) == 0 {
		old := m.log[m.r.IntN(len(m.log))]
		x.msg, x.deleted = old.msg, m.r.IntN(3) == 0
	}
	m.log = append(m.log, x)
	if m.signed {
		m.c.Notify("message", m.recJSON(x))
	}
}

func (m *model) connect() {
	m.c = m.h.srv.Accept()
	m.signed = false
	m.c.SendServer(histServer)
}

// serve answers one pending request, if any; false when none.
func (m *model) serve() bool {
	synctest.Wait()
	if f, ok := m.c.TryTake("auth", ""); ok {
		m.c.Reply(f.ID, `{"you":{"user_id":"ada"}}`)
		m.signed = true
		return true
	}
	if f, ok := m.c.TryTake("room_list", ""); ok {
		m.c.Reply(f.ID, `{"joined":[`+m.roomJSON()+`]}`)
		return true
	}
	f, ok := m.c.TryTake("history", "")
	if !ok {
		return false
	}
	var p proto.History
	json.Unmarshal(f.Params, &p)
	m.c.Reply(f.ID, m.page(p))
	return true
}

// page answers a history request from the model log: forward with after,
// backward without; random page sizes and compaction (§4.3.2, §4.3.4).
func (m *model) page(p proto.History) string {
	after, _ := proto.ParseLogID(p.After)
	before, _ := proto.ParseLogID(p.Before)
	if before == 0 {
		before = m.head()
	}
	var in []modelRec
	if p.After != "" && after < m.floor {
		// Overtaken: the slice starts at the floor (§4.3.3).
		after = m.floor
	}
	for _, x := range m.log {
		if x.log >= m.floor && x.log <= before && (p.After == "" || x.log >= after) {
			in = append(in, x)
		}
	}
	k := 1 + m.r.IntN(4)
	more := len(in) > k
	var slice []modelRec
	var first, last store.LogID
	if p.After != "" {
		slice = in[:min(k, len(in))]
		if len(slice) > 0 {
			first, last = after, slice[len(slice)-1].log
		}
		if !more && len(slice) > 0 {
			last = before
		}
	} else {
		slice = in[max(len(in)-k, 0):]
		if len(slice) > 0 {
			first, last = slice[0].log, before
		}
	}
	recs := slice
	if m.r.IntN(2) == 0 { // compacted: the last record per message
		newest := map[store.LogID]modelRec{}
		for _, x := range slice {
			newest[x.msg] = x
		}
		recs = nil
		for _, x := range slice {
			if newest[x.msg] == x {
				recs = append(recs, x)
			}
		}
	}
	var msgs []string
	for _, x := range recs {
		msgs = append(msgs, m.recJSON(x))
	}
	b := `{"messages":[` + strings.Join(msgs, ",") + `]`
	if first != 0 {
		b += fmt.Sprintf(`,"first_log_id":"%d","last_log_id":"%d"`, first, last)
	}
	return b + fmt.Sprintf(`,"more":%v,"latest_log_id":"%d","history_log_id":"%d"}`, more, m.head(), m.floor)
}

// check asserts the invariants now; atRest adds the ones that hold once
// every request is answered.
func (m *model) check(step int, atRest bool) {
	m.t.Helper()
	synctest.Wait()
	for {
		select {
		case e := <-m.h.events:
			if m.onEvent != nil {
				m.onEvent(e)
			}
			if ma, ok := e.(MessageApplied); ok {
				k := ma.Message.MessageID + "@" + ma.Message.LogID
				m.seen[k]++
				if m.seen[k] > 1 {
					m.t.Fatalf("step %d: %s reported twice", step, k)
				}
			}
			continue
		default:
		}
		break
	}
	// Failures are collected on the loop and reported here: Fatalf must
	// run on the test goroutine.
	var fail string
	inspect(m.h, func(s *store.Store) {
		segs := s.Segments("a")
		if len(segs) == 0 {
			if atRest {
				fail = fmt.Sprintf("step %d: no tip at rest", step)
				return
			}
			return
		}
		tip := segs[len(segs)-1]
		if tip.Hi > m.head() {
			fail = fmt.Sprintf("step %d: C %d past the head %d", step, tip.Hi, m.head())
			return
		}
		ri, _ := s.Room("a")
		lo := max(tip.Lo, ri.Floor)
		newest := map[store.LogID]modelRec{}
		for _, x := range m.log {
			if x.log >= lo && x.log <= tip.Hi {
				if got, ok := s.Message(x.msg); !ok || got.Log < x.log {
					fail = fmt.Sprintf("step %d: I1: record %+v in tip %+v not applied (store %+v)", step, x, tip, got)
					return
				}
			}
			newest[x.msg] = x
		}
		if !atRest {
			return
		}
		if tip.Hi != m.head() {
			fail = fmt.Sprintf("step %d: at rest C %d, head %d", step, tip.Hi, m.head())
			return
		}
		if ri.Floor != m.floor {
			fail = fmt.Sprintf("step %d: at rest F %d, the server's %d", step, ri.Floor, m.floor)
			return
		}
		for id, x := range newest {
			got, ok := s.Message(id)
			if x.log >= lo && (!ok || got.Log != x.log || got.Deleted != x.deleted) {
				fail = fmt.Sprintf("step %d: message %d: store %+v, model %+v", step, id, got, x)
				return
			}
			// N5: nothing below the floor stays.
			if ok && got.Log < m.floor {
				fail = fmt.Sprintf("step %d: message %d at %d below the floor %d", step, id, got.Log, m.floor)
				return
			}
		}
	})
	if fail != "" {
		m.t.Fatal(fail)
	}
}

func propertyRun(t *testing.T, mode StartMode, seed uint64) {
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(c *Config) { c.Start, c.Rebuild = mode, StartFromFloor })
	m := &model{t: t, r: rand.New(rand.NewPCG(seed, 7)), h: h, seen: map[string]int{}, floor: 1}
	for range 3 {
		m.commit()
	}
	m.connect()
	for step := range 120 {
		switch n := m.r.IntN(10); {
		case n < 4:
			m.commit()
		case n < 8:
			m.serve()
		case n < 9:
			if m.r.IntN(3) == 0 {
				m.retain()
			}
			if m.signed {
				m.c.Notify("room_update", `{"updated":[`+m.roomJSON()+`]}`)
			}
		default:
			m.c.Close()
			for range m.r.IntN(4) {
				m.commit() // sent while the client is away
			}
			if m.r.IntN(2) == 0 {
				m.retain() // a floor past C: step 2
			}
			m.connect()
		}
		m.check(step, false)
	}
	// At rest: a frame with the head and floor, and every request answered.
	if m.signed {
		m.c.Notify("room_update", `{"updated":[`+m.roomJSON()+`]}`)
	}
	for i := 0; m.serve(); i++ {
		if i > 10000 {
			t.Fatal("the client keeps asking")
		}
	}
	m.check(-1, true)
	h.cancel()
	<-h.done
}
