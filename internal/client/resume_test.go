package client

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// tail --resume in the client (docs/DESIGN.md §6.2): saved positions seed
// an empty tip at the auth result (G7), C moves page by page during a
// forward fill (I2d), and CheckpointMoved reports every move.

// drained is what the events so far say: applied messages ("id@log") and
// checkpoints ("room=C"), in order.
type drained struct {
	applied, moved, all []string
	restarted           []string
}

func drain(h *harness) drained {
	synctest.Wait()
	var d drained
	for {
		select {
		case e := <-h.events:
			switch e := e.(type) {
			case MessageApplied:
				s := e.Message.MessageID + "@" + e.Message.LogID
				d.applied = append(d.applied, s)
				d.all = append(d.all, s)
			case CheckpointMoved:
				s := fmt.Sprintf("%s=%d", e.RoomID, e.C)
				if e.UserID != "ada" {
					s += " for " + e.UserID
				}
				d.moved = append(d.moved, s)
				d.all = append(d.all, s)
			case RoomRestarted:
				d.restarted = append(d.restarted, e.RoomID)
			}
		default:
			return d
		}
	}
}

// resumeCfg is tail's configuration with saved positions for ada.
func resumeCfg(pos map[string]map[string]proto.LogID) func(*Config) {
	return func(c *Config) {
		c.Start, c.Rebuild, c.OpenThreads = StartAtHead, StartFromFloor, true
		c.Positions, c.Checkpoints = pos, true
	}
}

// G7 and I2d: a room with a saved C0 buffers from the auth result, so a
// live record before the listing does not print ahead of the catch-up;
// it pages forward from C0 + 1 to H, and each page moves C to its
// last_log_id, reported after the page's records.
func TestResumePagesForwardFromSavedPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": 100}}))
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "200", "1")), func() {
			c.Notify("message", m("150", "150", "a")) // live, before the listing
		})
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"200"}`)
		if d := drain(h); len(d.applied) != 0 {
			t.Fatalf("applied before the catch-up: %v", d.applied)
		}
		c.Reply(hr.ID, page("101", "140", true, "200", "1", m("120", "120", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"141","before":"200"}`)
		c.Notify("message", m("210", "210", "a")) // live, after H
		c.Reply(hr.ID, page("141", "200", false, "210", "1", m("150", "150", "a"), m("160", "160", "a")))
		want := []string{"120@120", "a=140", "150@150", "160@160", "210@210", "a=210"}
		if d := drain(h); !slices.Equal(d.all, want) {
			t.Errorf("events %v, want %v", d.all, want)
		}
		c.Notify("message", m("220", "220", "a"))
		if d := drain(h); !slices.Equal(d.all, []string{"220@220", "a=220"}) {
			t.Errorf("live: %v", d.all)
		}
		// A reconnect resumes from this process's C, not from C0 again.
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "230", "1")), nil)
		c.Take("history", `{"room_id":"a","after":"221","before":"230"}`)
	})
}

// A position saved for another user_id is not used: the room starts at
// its head (N63), with no request.
func TestResumeOtherUserPositionUnused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"bob": {"a": 100}}))
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "200", "1")), nil)
		noRequest(t, c, "history")
		if d := drain(h); !slices.Equal(d.moved, []string{"a=200"}) {
			t.Errorf("moved %v", d.moved)
		}
	})
}

// N3: a saved position above the room's head is another log. The room
// starts again at its head, and says so.
func TestN3_ResumeHeadBelowSavedPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": 500}}))
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "300", "1")), nil)
		noRequest(t, c, "history")
		d := drain(h)
		if !slices.Equal(d.restarted, []string{"a"}) || !slices.Equal(d.moved, []string{"a=300"}) {
			t.Errorf("restarted %v, moved %v", d.restarted, d.moved)
		}
	})
}

// History discarded past the saved position (§4.3.5 last paragraph): the
// room prints what the server kept, from its floor (N20, Config.Rebuild),
// and the saved value is not lowered meanwhile.
func TestResumeFloorPastSavedPosition(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": 100}}))
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "200", "150")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"150","before":"200"}`)
		if d := drain(h); len(d.moved) != 0 {
			t.Errorf("moved before the catch-up: %v", d.moved)
		}
		c.Reply(hr.ID, page("150", "200", false, "200", "150", m("170", "170", "a")))
		if d := drain(h); !slices.Equal(d.all, []string{"170@170", "a=200"}) {
			t.Errorf("events %v", d.all)
		}
	})
}

// A saved room that is not joined now is forgotten (C = 0), and asks for
// nothing; a room the user leaves is forgotten too.
func TestResumeForgetsRoomsNotJoined(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"gone": 100, "a": 100}}))
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1")), nil)
		noRequest(t, c, "history")
		d := drain(h)
		if !slices.Contains(d.moved, "gone=0") || slices.Contains(d.moved, "a=0") {
			t.Errorf("moved %v", d.moved)
		}
		var tip bool
		onLoop(h, func(l *loop) { _, tip = l.tip("gone") })
		if tip {
			t.Error("a room not joined kept its seeded tip")
		}
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		if d := drain(h); !slices.Equal(d.moved, []string{"a=0"}) {
			t.Errorf("after leaving: %v", d.moved)
		}
	})
}

// Without Checkpoints nothing is reported; without history nothing is
// seeded, and no room buffers.
func TestResumeQuietAndWithoutHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) {
			c.Start = StartAtHead
			c.Positions = map[string]map[string]proto.LogID{"ada": {"a": 100}}
		})
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		rl := c.Take("room_list", "")
		c.Notify("message", m("150", "150", "a"))
		c.Reply(rl.ID, listing(roomRec("a", "200", "1")))
		d := drain(h)
		if !slices.Equal(d.applied, []string{"150@150"}) || len(d.moved) != 0 {
			t.Errorf("applied %v, moved %v", d.applied, d.moved)
		}
		if p := phaseOf(h, "a"); p != PhaseDirect {
			t.Errorf("phase %v", p)
		}
	})
}

// The I3 property across a restart (docs/DESIGN.md §6.1, §6.2): the model
// server of TestRecoveryProperty plays a random script against a session
// with a saved position. At each CheckpointMoved(C), the newest record up
// to C of every message, from the start position and the floor on, was
// reported before it: a saved C never runs ahead of what printed. The
// session is then killed, and a new one starts from the last reported C.
// At rest, the two runs together reported every message's newest record:
// nothing is skipped across the restart.
func TestResumeProperty(t *testing.T) {
	for seed := range uint64(40) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { resumePropertyRun(t, seed) })
		})
	}
}

func resumePropertyRun(t *testing.T, seed uint64) {
	srv := fakeserver.StartMem(t)
	r := rand.New(rand.NewPCG(seed, 11))
	m := &model{t: t, r: r, seen: map[string]int{}, floor: 1}
	for range 3 {
		m.commit()
	}
	const c0 = store.LogID(1) // the whole log is owed
	saved := c0
	reported := map[store.LogID]store.LogID{} // message -> newest reported log_id
	// owed checks that the newest record up to c of each message, from
	// the start and the floor on, was reported.
	owed := func(c store.LogID) string {
		newest := map[store.LogID]modelRec{}
		for _, x := range m.log {
			if x.log > c0 && x.log >= m.floor && x.log <= c {
				newest[x.msg] = x
			}
		}
		for id, x := range newest {
			// A delete of a message this run never held reports nothing.
			if !x.deleted && reported[id] < x.log {
				return fmt.Sprintf("message %d: record at %d not reported (newest %d) up to C %d", id, x.log, reported[id], c)
			}
		}
		return ""
	}
	m.onEvent = func(e Event) {
		switch e := e.(type) {
		case MessageApplied:
			id, _ := proto.ParseLogID(e.Message.MessageID)
			lg, _ := proto.ParseLogID(e.Message.LogID)
			reported[id] = max(reported[id], lg)
		case CheckpointMoved:
			if e.RoomID != "a" || e.C == 0 {
				return
			}
			if f := owed(e.C); f != "" {
				t.Fatalf("I3: %s", f)
			}
			saved = e.C
		}
	}
	run := func(steps int) {
		m.h = start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": saved}}))
		m.seen = map[string]int{} // a restart may print again (I3)
		m.connect()
		for step := range steps {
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
					m.commit()
				}
				m.connect()
			}
			m.check(step, false)
		}
	}
	run(20 + r.IntN(80))
	// Killed: whatever was not reported is owed to the next run.
	m.h.cancel()
	m.h.runEnded()
	m.signed = false
	for range m.r.IntN(5) {
		m.commit() // sent while tail was not running
	}
	run(40)
	if m.signed {
		m.c.Notify("room_update", `{"updated":[`+m.roomJSON()+`]}`)
	}
	for i := 0; m.serve(); i++ {
		if i > 10000 {
			t.Fatal("the client keeps asking")
		}
	}
	m.check(-1, true)
	if saved != m.head() {
		t.Errorf("at rest the saved C is %d, the head %d", saved, m.head())
	}
	if f := owed(m.head()); f != "" {
		t.Errorf("across the restart: %s", f)
	}
	m.h.cancel()
	m.h.runEnded()
}

// N67 (I2d): C moves to each forward page's last_log_id. A recovery that
// fails after the first page keeps that C, and the next one resumes after
// it instead of fetching the page again.
func TestN67_CheckpointMovesPageByPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, func(c *Config) { c.Checkpoints = true })
		drain(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "300", "1")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"300"}`)
		c.Reply(hr.ID, page("101", "150", true, "300", "1", m("120", "120", "a")))
		hr = c.Take("history", `{"room_id":"a","after":"151","before":"300"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 150 {
			t.Errorf("C %d after the first page, want 150", tip.Hi)
		}
		c.ReplyError(hr.ID, -32603, "db down")
		if d := drain(h); !slices.Equal(d.all, []string{"120@120", "a=150"}) {
			t.Errorf("events %v", d.all)
		}
		if p := phaseOf(h, "a"); p != PhaseFailed {
			t.Errorf("phase %v", p)
		}
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "300", "1")), nil)
		c.Take("history", `{"room_id":"a","after":"151","before":"300"}`)
	})
}

// I3 at shutdown: once the session's context is done, emit may drop a
// MessageApplied, so no CheckpointMoved may follow it (a saved C past a
// record that never printed). Found by the code review.
func TestCheckpointNotReportedAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := &Session{cfg: Config{Checkpoints: true}, events: make(chan Event, 4)}
	l := &loop{s: s, ctx: ctx, store: store.New(store.Config{}),
		st: &sessionState{userID: "ada", tracks: map[string]*track{"a": {phase: PhaseLive}}}}
	l.store.Cover("a", 1, 10)
	l.moved("a")
	l.forget("a")
	if len(s.events) != 0 {
		t.Errorf("%d events after cancel: %v", len(s.events), <-s.events)
	}
}

// identityHarness signs in as user with a listing of room a at head.
func signInAs(t *testing.T, c *fakeserver.Conn, user, head string) {
	t.Helper()
	c.SendServer(histServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"`+user+`"}}`)
	rl := c.Take("room_list", "")
	c.Reply(rl.ID, listing(roomRec("a", head, "1")))
}

// A new identity resumes a shared room from its own saved position, not
// from the previous identity's C; and an identity that comes back resumes
// from the C it reached in this process, not from the file read at start.
// Found by the code review.
func TestResumeAcrossIdentityChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": 100}, "bob": {"a": 50}}))
		c := srv.Accept()
		signInAs(t, c, "ada", "200")
		hr := c.Take("history", `{"room_id":"a","after":"101","before":"200"}`)
		c.Reply(hr.ID, page("101", "200", false, "200", "1"))
		c.Notify("message", m("300", "300", "a"))
		if tip := tipOf(t, h, "a"); tip.Hi != 300 {
			t.Fatalf("ada's C %d", tip.Hi)
		}
		c.Close()

		c = srv.Accept()
		signInAs(t, c, "bob", "400")
		hr = c.Take("history", `{"room_id":"a","after":"51","before":"400"}`)
		c.Reply(hr.ID, page("51", "400", false, "400", "1"))
		drain(h)
		c.Close()

		c = srv.Accept()
		signInAs(t, c, "ada", "500")
		c.Take("history", `{"room_id":"a","after":"301","before":"500"}`)
	})
}
