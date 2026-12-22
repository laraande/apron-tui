package client

import (
	"math/rand/v2"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// idleSrv lists status alone, so a sign-in asks for nothing else.
const idleSrv = `{"apron":11,"auth":["guest"],"capabilities":["status"],"status":["dnd","invisible"]}`

// idleSession starts a session against a server frame and signs it in.
// prep runs before Run, as the UI's first handover may.
func idleSession(t *testing.T, server string, prep func(*Session)) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := startWith(t, srv, nil, prep)
	c := idleSignIn(t, srv, server)
	return srv, h, c
}

// idleSignIn accepts the next connection and signs it in.
func idleSignIn(t *testing.T, srv *fakeserver.Server, server string) *fakeserver.Conn {
	t.Helper()
	c := srv.Accept()
	c.SendServer(server)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"ada","status":"online"}}`)
	synctest.Wait()
	return c
}

// attendNow says an input came now.
func attendNow(h *harness) { h.s.SetIdle(time.Now(), false, false); synctest.Wait() }

// idleFor says idle_after passed, the last input secs ago.
func idleFor(h *harness, secs int) {
	h.s.SetIdle(time.Now().Add(-time.Duration(secs)*time.Second), true, false)
	synctest.Wait()
}

// focusLost says focus went out, idle_after not passed: the last input
// stays.
func focusLost(h *harness) {
	h.s.SetIdle(h.s.idleInput().input, false, true)
	synctest.Wait()
}

// report takes the next status request, whose params are exactly want.
func report(t *testing.T, c *fakeserver.Conn, want string) string {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake("status", "")
	if !ok {
		t.Fatalf("no status request, want %s", want)
	}
	if string(f.Params) != want {
		t.Fatalf("status %s, want %s", f.Params, want)
	}
	return f.ID
}

func done(c *fakeserver.Conn, id string) { c.Reply(id, `{}`); synctest.Wait() }

func refuseWait(c *fakeserver.Conn, id string, secs int) {
	c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Too Many Requests","data":{"retry_after":` + strconv.Itoa(secs) + `}}}`)
	synctest.Wait()
}

func otherError(c *fakeserver.Conn, id string) {
	c.ReplyError(id, proto.CodeDenied, "no")
	synctest.Wait()
}

func nothing(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	noRequest(t, c, "status")
}

func pass(d time.Duration) { time.Sleep(d); synctest.Wait() }

// §4.5.3, B1: idle goes once, as whole seconds and nothing else; focus
// lost alone sends nothing, and with focus out it goes at idle_after too.
func TestIdleReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		nothing(t, c)
		focusLost(h)
		nothing(t, c)
		pass(301500 * time.Millisecond)
		h.s.SetIdle(time.Now().Add(-301500*time.Millisecond), true, true)
		done(c, report(t, c, `{"idle":301}`))
		h.s.SetIdle(time.Now().Add(-301500*time.Millisecond), true, true)
		nothing(t, c)
		pass(time.Hour)
		nothing(t, c)
	})
}

// §4.5.3, B2: the input sends idle: false once where the server was told
// idle, and nothing where it was not.
func TestIdleEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		attendNow(h)
		nothing(t, c)
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		attendNow(h)
		done(c, report(t, c, `{"idle":false}`))
		pass(time.Second)
		attendNow(h)
		nothing(t, c)
	})
}

// B3: a new connection that starts unattended, by focus or by time, is
// told right after the sign-in and before room_list; an attended one is
// told nothing; idle_after passing later sends nothing more.
func TestIdleOnNewConnection(t *testing.T) {
	for _, tc := range []struct {
		name           string
		idle, focusOut bool
		ago            int
		want           string
	}{
		{"attended", false, false, 3, ""},
		{"focus out", false, true, 3, `{"idle":3}`},
		{"idle", true, false, 400, `{"idle":400}`},
		{"idle, focus out", true, true, 400, `{"idle":400}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				at := time.Now().Add(-time.Duration(tc.ago) * time.Second)
				h := startWith(t, srv, nil, func(s *Session) { s.SetIdle(at, tc.idle, tc.focusOut) })
				c := srv.Accept()
				c.SendServer(bothServer)
				a := c.Expect("auth")
				c.Reply(a.ID, `{"you":{"user_id":"ada","status":"online"}}`)
				synctest.Wait()
				if tc.want != "" {
					f := c.Next
					got, ok := f()
					if !ok || got.Method != "status" || string(got.Params) != tc.want {
						t.Fatalf("after sign-in: %s", got.Raw)
					}
					c.Reply(got.ID, `{}`)
				}
				rl := c.Expect("room_list")
				c.Reply(rl.ID, listing(roomRec("a", "100", "1")))
				h.s.SetIdle(at, true, tc.focusOut) // idle_after passes
				if tc.want == "" {
					done(c, report(t, c, `{"idle":`+strconv.Itoa(tc.ago)+`}`))
				}
				nothing(t, c)
				// A reconnect is told again, with the seconds by then.
				pass(10 * time.Second)
				c.Close()
				c = srv.Accept()
				c.SendServer(idleSrv)
				a = c.Expect("auth")
				c.Reply(a.ID, `{"you":{"user_id":"ada","status":"online"}}`)
				synctest.Wait()
				f, ok := c.TryTake("status", "")
				if !ok {
					t.Fatal("no status after the reconnect")
				}
				secs := int(time.Since(at) / time.Second)
				if string(f.Params) != `{"idle":`+strconv.Itoa(secs)+`}` {
					t.Errorf("after the reconnect %s, want idle %d", f.Params, secs)
				}
				nothing(t, c)
			})
		})
	}
}

// B4: invisible holds nothing back.
func TestIdleWhileInvisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		c := srv.Accept()
		c.SendServer(idleSrv)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada","status":"invisible"}}`)
		synctest.Wait()
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		// Choosing invisible while idle sends nothing.
		c.Notify("user", `{"you":{"user_id":"ada","status":"online"}}`)
		c.Notify("user", `{"you":{"user_id":"ada","status":"invisible"}}`)
		nothing(t, c)
		attendNow(h)
		done(c, report(t, c, `{"idle":false}`))
	})
}

// B6: a retry_after is waited out, and the state then goes, or nothing
// where it is what the server was told; 5 refusals in a row stop it until
// a change.
func TestIdleRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		idleFor(h, 300)
		refuseWait(c, report(t, c, `{"idle":300}`), 5)
		pass(4 * time.Second)
		nothing(t, c)
		pass(time.Second)
		done(c, report(t, c, `{"idle":305}`))

		// idle: false refused, still attended at the end: again; focus lost
		// meanwhile changes nothing.
		attendNow(h)
		refuseWait(c, report(t, c, `{"idle":false}`), 5)
		focusLost(h)
		pass(5 * time.Second)
		done(c, report(t, c, `{"idle":false}`))

		// idle refused, input before the end: nothing.
		idleFor(h, 300)
		refuseWait(c, report(t, c, `{"idle":300}`), 5)
		attendNow(h)
		pass(time.Minute)
		nothing(t, c)

		// idle: false refused, idle again at the end: idle with new seconds.
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		attendNow(h)
		refuseWait(c, report(t, c, `{"idle":false}`), 5)
		idleFor(h, 100)
		pass(5 * time.Second)
		done(c, report(t, c, `{"idle":105}`))

		// The wait is clamped.
		attendNow(h)
		refuseWait(c, report(t, c, `{"idle":false}`), 1000000)
		pass(MaxRetryAfter - time.Second)
		nothing(t, c)
		pass(time.Second)
		done(c, report(t, c, `{"idle":false}`))

		// Five in a row, then nothing until a change.
		idleFor(h, 300)
		for i := range 5 {
			refuseWait(c, report(t, c, `{"idle":`+strconv.Itoa(300+i*5)+`}`), 5)
			pass(5 * time.Second)
		}
		nothing(t, c)
		pass(time.Hour)
		nothing(t, c)
		focusLost(h) // no change of the state (B1)
		nothing(t, c)
		idleFor(h, 100)
		done(c, report(t, c, `{"idle":100}`))
	})
}

// §1.2: a report sent again after its retry_after keeps its id while its
// params are the same; a report that is a new operation has a new one.
func TestIdleRetryKeepsID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		// The seconds changed: a new operation.
		idleFor(h, 300)
		first := report(t, c, `{"idle":300}`)
		refuseWait(c, first, 5)
		pass(5 * time.Second)
		id := report(t, c, `{"idle":305}`)
		if id == first {
			t.Error("the id was used again with other params")
		}
		done(c, id)

		// The same params: the same id, for each refusal.
		attendNow(h)
		first = report(t, c, `{"idle":false}`)
		for range 2 {
			refuseWait(c, first, 5)
			pass(5 * time.Second)
			if id := report(t, c, `{"idle":false}`); id != first {
				t.Errorf("sent again with id %s, want %s", id, first)
			}
		}

		// Idle at the end of the wait: a new operation, and so is the
		// idle: false after it.
		refuseWait(c, first, 5)
		idleFor(h, 100)
		pass(5 * time.Second)
		done(c, report(t, c, `{"idle":105}`))
		attendNow(h)
		if id = report(t, c, `{"idle":false}`); id == first {
			t.Error("a later idle: false has the id of the one refused")
		}
		done(c, id)

		// Refused, dropped by an input, then idle for as many seconds with
		// a later last input: a new operation.
		idleFor(h, 300)
		first = report(t, c, `{"idle":300}`)
		refuseWait(c, first, 5)
		attendNow(h)
		pass(time.Minute)
		idleFor(h, 300)
		if id = report(t, c, `{"idle":300}`); id == first {
			t.Error("a new idle has the id of the one refused")
		}
		done(c, id)
	})
}

// N186: a connection that starts with focus out reports the seconds since
// the last input, not since focus left, which came later.
func TestN186_FocusOutAtSignInCountsFromLastInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		pass(240 * time.Second)
		focusLost(h)
		nothing(t, c)
		c.Close()
		pass(10 * time.Second)
		since := h.s.idleInput().input
		c = idleSignIn(t, srv, idleSrv)
		secs := int(time.Since(since) / time.Second)
		if secs < 250 {
			t.Fatalf("signed in %d s after the last input, want 250 or more", secs)
		}
		done(c, report(t, c, `{"idle":`+strconv.Itoa(secs)+`}`))
	})
}

// B7: another error and no answer are not asked again; the next change
// goes; a late answer changes nothing; more keys send nothing.
func TestIdleRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		idleFor(h, 300)
		otherError(c, report(t, c, `{"idle":300}`))
		pass(time.Hour)
		nothing(t, c)
		// Told attended still: the input sends nothing.
		attendNow(h)
		nothing(t, c)
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		attendNow(h)
		otherError(c, report(t, c, `{"idle":false}`))
		attendNow(h)
		nothing(t, c)

		// No answer: not asked again, told not known.
		pass(time.Second)
		idleFor(h, 300)
		id := report(t, c, `{"idle":300}`)
		pass(MuteTimeout)
		nothing(t, c)
		attendNow(h) // whatever was told, the change goes
		last := report(t, c, `{"idle":false}`)
		done(c, id) // the late {} changes nothing
		nothing(t, c)
		pass(MuteTimeout)
		nothing(t, c)
		attendNow(h)
		nothing(t, c)
		done(c, last)
		nothing(t, c)

		// A change that waited for the answer goes at once.
		pass(time.Second)
		idleFor(h, 300)
		report(t, c, `{"idle":300}`)
		attendNow(h)
		pass(MuteTimeout)
		done(c, report(t, c, `{"idle":false}`))
	})
}

// B7: after a write that fails nothing more is sent.
func TestIdleWriteFailed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		onLoop(h, func(l *loop) {
			l.conn.Close()
			h.s.SetIdle(time.Now().Add(-time.Minute), true, false)
			l.idleStep()
			if !l.idle.dead || l.idle.reqID != "" {
				t.Errorf("after a failed write: %+v", l.idle)
			}
		})
		c.ExpectClosed()
	})
}

// B9: nothing without status; one request at a time; the tables' orders
// of events; status dropped with a report in flight and listed again; a
// report while rooms are listed.
func TestIdleOrders(t *testing.T) {
	noStatus := `{"apron":11,"auth":["guest"],"capabilities":[]}`
	start := func(s *Session) { s.SetIdle(time.Now(), false, false) }
	run := func(name, server string, prep func(*Session), steps func(*testing.T, *harness, *fakeserver.Conn)) {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := idleSession(t, server, prep)
				steps(t, h, c)
			})
		})
	}
	run("no status", noStatus, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		attendNow(h)
		idleFor(h, 300)
		nothing(t, c)
	})
	run("one at a time, then input", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		id := report(t, c, `{"idle":300}`)
		attendNow(h)
		idleFor(h, 300)
		attendNow(h)
		nothing(t, c)
		done(c, id)
		done(c, report(t, c, `{"idle":false}`))
		nothing(t, c)
	})
	run("idle: false in flight, idle begins", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		attendNow(h)
		id := report(t, c, `{"idle":false}`)
		idleFor(h, 200)
		nothing(t, c)
		done(c, id)
		done(c, report(t, c, `{"idle":200}`))
	})
	run("idle: false in flight, idle begins, error", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		attendNow(h)
		id := report(t, c, `{"idle":false}`)
		idleFor(h, 200)
		otherError(c, id)
		done(c, report(t, c, `{"idle":200}`))
	})
	run("idle in flight, input, error", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		id := report(t, c, `{"idle":300}`)
		attendNow(h)
		otherError(c, id)
		nothing(t, c)
	})
	run("idle again, a later last input", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 400)
		done(c, report(t, c, `{"idle":400}`))
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
	})
	run("idle at a sign-in with focus out, refused", idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, true) },
		func(t *testing.T, _ *harness, c *fakeserver.Conn) {
			refuseWait(c, report(t, c, `{"idle":0}`), 5)
			pass(5 * time.Second)
			done(c, report(t, c, `{"idle":5}`))
		})
	run("status first listed by a later frame", noStatus, func(s *Session) { s.SetIdle(time.Now(), false, true) },
		func(t *testing.T, _ *harness, c *fakeserver.Conn) {
			nothing(t, c)
			c.SendServer(idleSrv)
			done(c, report(t, c, `{"idle":0}`))
		})
	run("dropped in flight, listed again", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		id := report(t, c, `{"idle":300}`)
		c.SendServer(noStatus)
		synctest.Wait()
		done(c, id) // dropped: told is not known
		attendNow(h)
		nothing(t, c)
		c.SendServer(idleSrv)
		done(c, report(t, c, `{"idle":false}`))
	})
	run("dropped after told", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		done(c, report(t, c, `{"idle":300}`))
		c.SendServer(noStatus)
		synctest.Wait()
		c.SendServer(idleSrv)
		nothing(t, c) // what was told is kept
	})
	run("dropped in a wait", idleSrv, start, func(t *testing.T, h *harness, c *fakeserver.Conn) {
		idleFor(h, 300)
		refuseWait(c, report(t, c, `{"idle":300}`), 5)
		c.SendServer(noStatus)
		pass(time.Minute)
		nothing(t, c)
	})
	t.Run("while rooms are listed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := idleSession(t, bothServer, start)
			c.Expect("room_list") // not answered
			idleFor(h, 300)
			done(c, report(t, c, `{"idle":300}`))
		})
	})
}

// B10: nothing within an id-less retry_after; the state goes after it.
func TestIdleIdlessRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
		c.Send(`{"error":{"code":-32002,"message":"slow down","data":{"retry_after":30}}}`)
		synctest.Wait() // the session has the error
		idleFor(h, 300)
		nothing(t, c)
		pass(29 * time.Second)
		nothing(t, c)
		pass(2 * time.Second)
		done(c, report(t, c, `{"idle":330}`))
	})
}

// B2, B6, B9: in any order of idle, input, focus, answers, errors, waits
// and reconnects, at most one report is in flight, none repeats what the
// server was told, and once all is answered with no error the server was
// told the state as it is.
func TestIdleProperty(t *testing.T) {
	for seed := range uint64(150) {
		synctest.Test(t, func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 9))
			srv, h, c := idleSession(t, idleSrv, func(s *Session) { s.SetIdle(time.Now(), false, false) })
			last, idle, focusOut := time.Now(), false, false
			told, known := false, true // as the server has it
			var toldAt time.Time
			flight, asked := "", false
			var askedAt, sentAt, held time.Time
			holding := false
			hand := func() { h.s.SetIdle(last, idle, focusOut); synctest.Wait() }
			// expire drops a report whose 30 s passed: what was told is then
			// not known.
			expire := func() {
				if flight != "" && time.Since(sentAt) >= MuteTimeout {
					flight, known = "", false
				}
			}
			take := func() {
				expire()
				f, ok := c.TryTake("status", "")
				if !ok {
					return
				}
				if flight != "" {
					t.Fatalf("seed %d: two in flight: %s", seed, f.Raw)
				}
				flight, sentAt = f.ID, time.Now()
				asked = string(f.Params) != `{"idle":false}`
				askedAt = last
				if known && asked == told && (!asked || askedAt.Equal(toldAt)) {
					t.Fatalf("seed %d: repeats what was told: %s", seed, f.Raw)
				}
				if _, again := c.TryTake("status", ""); again {
					t.Fatalf("seed %d: two requests", seed)
				}
			}
			answer := func(ok bool) {
				if expire(); flight == "" {
					return
				}
				if ok {
					done(c, flight)
					told, known, toldAt = asked, true, askedAt
				} else if r.IntN(2) == 0 {
					refuseWait(c, flight, 1+r.IntN(3))
				} else {
					otherError(c, flight)
				}
				flight = ""
			}
			for range 60 {
				switch r.IntN(8) {
				case 0: // input
					last, idle, focusOut = time.Now(), false, false
					hand()
				case 1: // idle_after passes
					idle = true
					hand()
				case 2:
					focusOut = true
					hand()
				case 3:
					if flight != "" {
						answer(true)
					}
				case 4:
					if flight != "" {
						answer(false)
					}
				case 5:
					pass(time.Duration(1+r.IntN(5)) * time.Second)
				case 6:
					if r.IntN(4) == 0 {
						c.Close()
						flight, told, known = "", false, true
						c = idleSignIn(t, srv, idleSrv)
						holding, held = idle || focusOut, last
					}
				case 7:
					pass(100 * time.Millisecond)
				}
				take()
			}
			// Answer all, with no more errors, past any wait, with changes
			// that lift a state that was given up or went unanswered.
			settle := func() {
				pass(time.Hour)
				for range 3 {
					take()
					if flight != "" {
						answer(true)
					}
				}
			}
			settle()
			for range 2 {
				pass(time.Second)
				idle = true
				hand()
				settle()
				pass(time.Second)
				last, idle, focusOut = time.Now(), false, false
				hand()
				settle()
			}
			if r.IntN(2) == 0 {
				idle = true
				hand()
				settle()
			}
			want := idle || holding && last.Equal(held)
			if !known || told != want {
				t.Fatalf("seed %d: told %v (known %v), the state is %v", seed, told, known, want)
			}
		})
	}
}
