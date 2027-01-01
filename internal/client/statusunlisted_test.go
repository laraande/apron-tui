package client

import (
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// rings checks that a mention of you in room a rings, not muted.
func rings(t *testing.T, h *harness, send func()) {
	t.Helper()
	send()
	want := []Notify{{RoomID: "a", Why: WhyMention | WhyJoined, UserID: "bob"}}
	if got := bellEvents2(h); !slices.Equal(got, want) {
		t.Errorf("a mention rings %+v, want %+v", got, want)
	}
}

// N159 (c), §3.1, §4: once a server frame dropped status, a mute or a
// chosen status that still comes changes nothing: SetMute and SetStatus
// could not undo it. Each case sends one after the drop.
func TestN159_StatusIgnoredWhenNotListed(t *testing.T) {
	for _, tc := range []struct{ name, method, frame string }{
		{"pause", "status", `{"mute":true}`},
		{"timed pause", "status", `{"mute":3600}`},
		{"room mute", "status", `{"room_id":"a","mute":true}`},
		{"your status", "user", `{"you":{"user_id":"ada","status":"dnd"}}`},
		{"your status null", "user", `{"you":{"user_id":"ada","status":null}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","status":"online"}`)
				c.SendServer(histServer)
				statusEvents(h)
				c.Notify(tc.method, tc.frame)
				if _, yours, q := statusEvents(h); len(yours) != 0 || len(q) != 0 {
					t.Errorf("after the drop: your status %+v, quiet %+v, want nothing sent", yours, q)
				}
				rings(t, h, func() { c.Notify("message", from("110", "a", "bob", "ada")) })
			})
		})
	}
}

// N159 (c): a rename sent before the drop and answered after it keeps
// the name its you carries, not the status.
func TestN159_RenameReplySetsNoStatus(t *testing.T) {
	for _, status := range []string{`"dnd"`, `null`} { // null: N112
		t.Run(status, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada","status":"online"}`)
				if _, err := h.s.SetName("Ada B"); err != nil {
					t.Fatal(err)
				}
				f := c.Take("me", `{"name":"Ada B"}`)
				c.SendServer(histServer)
				statusEvents(h)
				c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada B","status":`+status+`}}`)
				if _, yours, q := statusEvents(h); len(yours) != 0 || len(q) != 0 {
					t.Errorf("after the reply: your status %+v, quiet %+v, want nothing sent", yours, q)
				}
				onLoop(h, func(l *loop) {
					if n, _ := l.yourName(); n != "Ada B" {
						t.Errorf("your name %q, want the reply's", n)
					}
				})
				rings(t, h, func() { c.Notify("message", from("110", "a", "bob", "ada")) })
			})
		})
	}
}

// N159 (c): the sign-in's you follows the same rule: on a server that
// lists no status, its status leaves yours not known.
func TestN159_SignInSetsNoStatus(t *testing.T) {
	for _, status := range []string{`"dnd"`, `null`} { // null: N112
		t.Run(status, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveAs(t, histServer, false, `{"user_id":"ada","status":`+status+`}`)
				onLoop(h, func(l *loop) {
					if l.st.statusKnown || l.st.dnd {
						t.Errorf("known %v, dnd %v, want neither", l.st.statusKnown, l.st.dnd)
					}
				})
				bellEvents(h)
				rings(t, h, func() { c.Notify("message", from("110", "a", "bob", "ada")) })
			})
		})
	}
}

// N159 (c): after the drop, mutes past the room limit are not looked at:
// none is kept and no limit line is logged.
func TestN159_IgnoredMutesLogNoLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logger, log := syncLog()
		_, h, c := liveAt100On(t, statusServer, func(cfg *Config) {
			cfg.Limits = store.Limits{Rooms: 1}
			cfg.Log = logger
		})
		c.SendServer(histServer)
		statusEvents(h)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Notify("status", `{"room_id":"b","mute":true}`)
		c.Notify("status", `{"room_id":"c","mute":true}`)
		if got := mutedRooms(h); len(got) != 0 {
			t.Errorf("muted rooms %q, want none", keysOf(got))
		}
		if strings.Contains(log.String(), "muted rooms reached the limit") {
			t.Errorf("a limit line was logged: %s", log.String())
		}
	})
}

// N159 (c): the you of a user notification after the drop applies but for
// its status: the name, and another account, whose status is not known.
func TestN159_UserNoticeKeepsTheRest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada","status":"online"}`)
		c.SendServer(histServer)
		statusEvents(h)
		c.Notify("user", `{"you":{"user_id":"ada","name":"Ada B","status":"dnd"}}`)
		if _, yours, q := statusEvents(h); len(yours) != 0 || len(q) != 0 {
			t.Errorf("same account: your status %+v, quiet %+v, want nothing sent", yours, q)
		}
		onLoop(h, func(l *loop) {
			if n, _ := l.yourName(); n != "Ada B" {
				t.Errorf("your name %q, want Ada B", n)
			}
		})
		c.Notify("user", `{"you":{"user_id":"bea","status":"dnd"}}`)
		if _, yours, q := statusEvents(h); len(yours) != 0 || len(q) != 0 {
			t.Errorf("another account: your status %+v, quiet %+v, want nothing sent", yours, q)
		}
		onLoop(h, func(l *loop) {
			if l.st.userID != "bea" || l.st.statusKnown || l.st.dnd {
				t.Errorf("you %q, known %v, dnd %v, want bea and neither", l.st.userID, l.st.statusKnown, l.st.dnd)
			}
		})
	})
}

// N159 (c): once a frame lists status again, what was ignored is not
// remembered; a new mute applies, and so does the status in the reply of
// a rename that waited over both frames.
func TestN159_ListedAgainApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAs(t, bothServer, false, `{"user_id":"ada","name":"Ada","status":"online"}`)
		if _, err := h.s.SetName("Ada B"); err != nil {
			t.Fatal(err)
		}
		f := c.Take("me", `{"name":"Ada B"}`)
		c.SendServer(histServer)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.SendServer(bothServer)
		statusEvents(h)
		rings(t, h, func() { c.Notify("message", from("110", "a", "bob", "ada")) })
		c.Reply(f.ID, `{"you":{"user_id":"ada","name":"Ada B","status":"dnd"}}`)
		if _, yours, q := statusEvents(h); !slices.Equal(yours, []YourStatus{{Value: "dnd", Known: true}}) ||
			!slices.Equal(q, []Quiet{{On: true, DND: true}}) {
			t.Errorf("after the reply: your status %+v, quiet %+v, want dnd", yours, q)
		}
		c.Notify("status", `{"mute":true}`)
		if _, _, q := statusEvents(h); !slices.Equal(q, []Quiet{{On: true, DND: true, Paused: true}}) {
			t.Errorf("a new pause: quiet %+v", q)
		}
	})
}

// N159 (c): the frame in force when the auth reply is handled decides
// whether its status is set, whatever the frame was at the request.
func TestN159_SignInReadsTheLatestFrame(t *testing.T) {
	for _, tc := range []struct {
		name, first, second string
		known               bool
	}{
		{"listed while awaited", histServer, bothServer, true},
		{"dropped while awaited", bothServer, histServer, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				c.SendServer(tc.first)
				a := c.Expect("auth")
				c.SendServer(tc.second)
				c.Reply(a.ID, `{"you":{"user_id":"ada","status":"dnd"}}`)
				c.Take("room_list", "")
				synctest.Wait()
				onLoop(h, func(l *loop) {
					if l.st.statusKnown != tc.known || l.st.dnd != tc.known {
						t.Errorf("known %v, dnd %v, want both %v", l.st.statusKnown, l.st.dnd, tc.known)
					}
				})
			})
		})
	}
}

// N159 (c): a SetMute ended at the drop, whose echo comes once status is
// listed again, is the server's word: the mute applies, and SetMute can
// undo it.
func TestN159_LateEchoListedAgainApplies(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, statusServer, false)
		muteEvents(h)
		h.s.SetMute("a", Mute{On: true})
		f := c.Take("status", `{"room_id":"a","mute":true}`)
		c.SendServer(histServer)
		if res, _, _ := muteEvents(h); len(res) != 1 || res[0].NotSent != NoMutes {
			t.Fatalf("at the drop: %+v, want NoMutes", res)
		}
		c.SendServer(statusServer)
		c.Notify("status", `{"room_id":"a","mute":true}`)
		c.Reply(f.ID, `{}`)
		res, scopes, _ := muteEvents(h)
		if len(res) != 0 || !scopes["a"].Muted {
			t.Errorf("after the echo: results %+v, scope %+v, want none, muted", res, scopes["a"])
		}
		h.s.SetMute("a", Mute{})
		f = c.Take("status", `{"room_id":"a","mute":false}`)
		c.Notify("status", `{"room_id":"a","mute":false}`)
		c.Reply(f.ID, `{}`)
		if _, scopes, _ := muteEvents(h); scopes["a"].Muted {
			t.Errorf("unmuted: scope %+v", scopes["a"])
		}
	})
}

// N159 (c): however many are ignored or held on a connection, one debug
// line, with no room ID and no status value, whichever comes first; even
// params that don't decode count.
func TestN159_IgnoredLoggedOnce(t *testing.T) {
	const mute, status = `{"room_id":"secretroom","mute":true}`, `{"you":{"user_id":"ada","status":"dnd"}}`
	for _, tc := range []struct {
		name    string
		dropped bool        // a frame listed status, and one dropped it: ignored, not held
		notes   [][2]string // method and params, in order
	}{
		{"held, a mute first", false, [][2]string{{"status", mute}, {"user", status}, {"status", `{"mute":true}`}}},
		{"held, your status first", false, [][2]string{{"user", status}, {"status", mute}}},
		{"ignored, a mute first", true, [][2]string{{"status", mute}, {"user", status}, {"status", `{"mute":true}`}}},
		{"ignored, your status first", true, [][2]string{{"user", status}, {"status", mute}}},
		{"ignored, not decoded first", true, [][2]string{{"status", `{"room_id":"secretroom","mute":"nonsense"}`}, {"user", status}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				log := &syncBuffer{}
				server := histServer
				if tc.dropped {
					server = bothServer
				}
				_, h, c := liveAt100On(t, server, func(cfg *Config) {
					cfg.Log = slog.New(slog.NewJSONHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug}))
				})
				if tc.dropped {
					c.SendServer(histServer)
				}
				for _, n := range tc.notes {
					c.Notify(n[0], n[1])
				}
				synctest.Wait()
				onLoop(h, func(*loop) {})
				var lines []string
				for line := range strings.Lines(log.String()) {
					if strings.Contains(line, "mute or status not applied") {
						lines = append(lines, line)
					}
				}
				if len(lines) != 1 {
					t.Fatalf("%d lines, want 1: %q", len(lines), lines)
				}
				if strings.Contains(lines[0], "secretroom") || strings.Contains(lines[0], "dnd") {
					t.Errorf("the line holds a value: %s", lines[0])
				}
			})
		})
	}
}

// N159 (c): an invisible that is ignored holds no read cursor back.
func TestN159_IgnoredInvisibleSendsReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actDirectOn(t, activityStatusServer, 100)
		x.c.SendServer(activityServer)
		x.status("invisible")
		x.post("1000", "r")
		x.view(t, "r", 1000)
		x.wantSent(t, "r:1000")
	})
}

// N159 (c), §4.5.4: a status notification between a new connection's
// first frame and the auth result. The mutes kept from the last
// connection take it when the frame lists status, and stay as they are
// when it lists none; the sign-in drops them either way.
func TestN159_BeforeTheSignIn(t *testing.T) {
	for _, tc := range []struct {
		name, server string
		notes        []string
		paused       bool
		rooms        []string
	}{
		{"listed, mute", statusServer, []string{`{"room_id":"b","mute":true}`}, true, []string{"a", "b"}},
		{"listed, unmute", statusServer, []string{`{"mute":false}`, `{"room_id":"a","mute":false}`}, false, nil},
		{"not listed, mute", histServer, []string{`{"room_id":"b","mute":true}`}, true, []string{"a"}},
		{"not listed, unmute", histServer, []string{`{"mute":false}`, `{"room_id":"a","mute":false}`}, true, []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := liveAt100On(t, statusServer, nil)
				c.Notify("status", `{"mute":true}`)
				c.Notify("status", `{"room_id":"a","mute":true}`)
				scopeEvents(h)
				c.Close()
				h.nextBackoff()
				c = srv.Accept()
				c.SendServer(tc.server)
				a := c.Expect("auth")
				for _, n := range tc.notes {
					c.Notify("status", n)
				}
				check := func(when string, paused bool, rooms []string) {
					t.Helper()
					synctest.Wait()
					onLoop(h, func(l *loop) {
						got := slices.Sorted(maps.Keys(l.st.mutes.rooms))
						if p := l.st.mutes.everything != nil; p != paused || !slices.Equal(got, rooms) {
							t.Errorf("%s: paused %v, muted rooms %q, want %v, %q", when, p, got, paused, rooms)
						}
					})
				}
				check("before the auth result", tc.paused, tc.rooms)
				c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
				c.Take("room_list", "")
				check("after it", false, nil)
			})
		})
	}
}

// signInHeld is a sign-in as ada with you, on a server whose first frame
// lists no status; the mutes come before its room list is answered. The
// session is live in rooms a and b, and lists t, a thread of a.
func signInHeld(t *testing.T, mut func(*Config), you string, mutes ...string) (*fakeserver.Server, *harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, mut)
	c := srv.Accept()
	c.SendServer(histServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":`+you+`}`)
	for _, m := range mutes {
		c.Notify("status", m)
	}
	rl := c.Take("room_list", "")
	c.Reply(rl.ID, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1"),
		`{"room_id":"t","log_id":"1","title":"T","parent_room_id":"a","latest_log_id":"100","history_log_id":"1"}`))
	for range 2 {
		hr := c.Take("history", "")
		c.Reply(hr.ID, page("", "", false, "100", "1"))
	}
	return srv, h, c
}

// inForce checks your status, the pause and the muted rooms in force, by
// the clock.
func inForce(t *testing.T, h *harness, when string, want YourStatus, paused bool, rooms ...string) {
	t.Helper()
	synctest.Wait()
	onLoop(h, func(l *loop) {
		st, now := l.st, time.Now()
		got := []string{}
		for _, r := range slices.Sorted(maps.Keys(st.mutes.rooms)) {
			if st.mutes.room(r, now) {
				got = append(got, r)
			}
		}
		if y := (YourStatus{Value: st.status, Known: st.statusKnown}); y != want || st.dnd != (y.Value == StatusDND) {
			t.Errorf("%s: your status %+v, dnd %v, want %+v", when, y, st.dnd, want)
		}
		if p := st.mutes.all(now); p != paused || !slices.Equal(got, rooms) {
			t.Errorf("%s: paused %v, muted rooms %q, want %v, %q", when, p, got, paused, rooms)
		}
	})
}

// allEvents are the YourStatus, Quiet and RoomScope events so far, in one
// pass, and whether a ServerChanged came before the first YourStatus.
func allEvents(h *harness) (yours []YourStatus, quiet []Quiet, scopes map[string]RoomScope, serverFirst bool) {
	scopes = map[string]RoomScope{}
	server := false
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			switch e := e.(type) {
			case ServerChanged:
				server = true
			case YourStatus:
				if len(yours) == 0 {
					serverFirst = server
				}
				yours = append(yours, e)
			case Quiet:
				quiet = append(quiet, e)
			case RoomScope:
				scopes[e.RoomID] = e
			}
		default:
			return yours, quiet, scopes, serverFirst
		}
	}
}

// N159 (c), §3.1: a server that lists status only in a frame after the
// sign-in. Your status and the mutes it sent before are not in force
// until that frame, also over another frame without status, and all of
// them are at it.
func TestN159_HeldUntilListed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		frames []string // before the one that lists status
	}{
		{"the next frame", nil},
		{"over another without status", []string{histServer, histServer}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := signInHeld(t, nil, `{"user_id":"ada","status":"dnd"}`,
					`{"room_id":"a","mute":true}`, `{"mute":true}`)
				for _, f := range tc.frames {
					c.SendServer(f)
				}
				yours, quiet, scopes, _ := allEvents(h)
				if len(yours) != 0 || slices.ContainsFunc(quiet, func(q Quiet) bool { return q.On }) || scopes["a"].Muted {
					t.Errorf("before the frame: your status %+v, quiet %+v, a %+v, want nothing", yours, quiet, scopes["a"])
				}
				inForce(t, h, "before the frame", YourStatus{}, false)
				rings(t, h, func() { c.Notify("message", from("110", "a", "bob", "ada")) })

				c.SendServer(bothServer)
				yours, quiet, scopes, serverFirst := allEvents(h)
				if !slices.Equal(yours, []YourStatus{{Value: StatusDND, Known: true}}) || !serverFirst {
					t.Errorf("at the frame: your status %+v (after ServerChanged: %v), want dnd after it", yours, serverFirst)
				}
				if !slices.Equal(quiet, []Quiet{{On: true, DND: true, Paused: true}}) {
					t.Errorf("at the frame: quiet %+v, want dnd and paused", quiet)
				}
				if !scopes["a"].Muted || !scopes["t"].Muted || scopes["b"].Muted {
					t.Errorf("at the frame: scopes %+v, want a and its thread muted, b not", scopes)
				}
				inForce(t, h, "at the frame", YourStatus{StatusDND, true}, true, "a")
				c.Notify("message", from("120", "a", "bob", "ada"))
				if got := bellEvents2(h); len(got) != 0 {
					t.Errorf("a mention rings %+v, want nothing", got)
				}
			})
		})
	}
}

// N159 (c): a held invisible holds no read cursor back until a frame
// lists status, and does from then on.
func TestN159_HeldInvisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actDirectOn(t, activityServer, 100)
		x.status("invisible")
		x.post("1000", "r")
		x.view(t, "r", 1000)
		x.wantSent(t, "r:1000")
		x.c.SendServer(activityStatusServer)
		x.post("1010", "r")
		x.view(t, "r", 1010)
		tick(time.Minute)
		x.wantSent(t) // nothing more
	})
}

// N159 (c), N102: a frame that lists status between the auth result and
// Live puts what is held in force at once; the mutes go out at Live, as
// the sign-in's do, over whatever the last connection had.
func TestN159_HeldListedBeforeLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100On(t, statusServer, nil)
		scopeEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, histServer, listing(roomRec("a", "100", "1")), func() {
			c.Notify("status", `{"room_id":"a","mute":true}`)
			c.Notify("status", `{"mute":true}`)
			c.SendServer(statusServer)
			if scopes, q, _ := scopeEvents(h); len(q) != 0 || len(scopes) != 0 {
				t.Errorf("before Live: quiet %+v, scopes %+v, want nothing", q, scopes)
			}
			inForce(t, h, "before Live", YourStatus{}, true, "a")
		})
		scopes, q, _ := scopeEvents(h)
		if !slices.Equal(q, []Quiet{{On: true, Paused: true}}) || !scopes["a"].Muted {
			t.Errorf("at Live: quiet %+v, a %+v, want paused, muted", q, scopes["a"])
		}
	})
}

// N159 (c): while it is held, the latest your status and each mute count,
// as if they were in force.
func TestN159_HeldLatestWins(t *testing.T) {
	const dnd = `{"user_id":"ada","name":"Ada","status":"dnd"}`
	user := func(you string) func(*testing.T, *harness, *fakeserver.Conn) {
		return func(_ *testing.T, _ *harness, c *fakeserver.Conn) { c.Notify("user", `{"you":`+you+`}`) }
	}
	rename := func(you string) func(*testing.T, *harness, *fakeserver.Conn) {
		return func(t *testing.T, h *harness, c *fakeserver.Conn) {
			if _, err := h.s.SetName("Ada B"); err != nil {
				t.Fatal(err)
			}
			c.Reply(c.Take("me", `{"name":"Ada B"}`).ID, `{"you":`+you+`}`)
		}
	}
	mutes := func(ps ...string) func(*testing.T, *harness, *fakeserver.Conn) {
		return func(_ *testing.T, _ *harness, c *fakeserver.Conn) {
			for _, p := range ps {
				c.Notify("status", p)
			}
		}
	}
	held := YourStatus{StatusDND, true}
	for _, tc := range []struct {
		name   string
		do     func(*testing.T, *harness, *fakeserver.Conn)
		want   YourStatus
		paused bool
		rooms  []string
	}{
		{"a user notification", user(`{"user_id":"ada","status":"invisible"}`), YourStatus{"invisible", true}, true, []string{"a"}},
		{"null is None (N112)", user(`{"user_id":"ada","status":null}`), YourStatus{"", true}, true, []string{"a"}},
		{"a you without status", user(`{"user_id":"ada","name":"Ada C"}`), held, true, []string{"a"}},
		{"a rename's reply", rename(`{"user_id":"ada","name":"Ada B","status":"online"}`), YourStatus{"online", true}, true, []string{"a"}},
		{"a rename's reply without status", rename(`{"user_id":"ada","name":"Ada B"}`), held, true, []string{"a"}},
		{"unmutes", mutes(`{"mute":false}`, `{"room_id":"a","mute":false}`), held, false, nil},
		{"another room", mutes(`{"room_id":"b","mute":true}`), held, true, []string{"a", "b"}},
		{"timed mutes that ended", func(t *testing.T, h *harness, c *fakeserver.Conn) {
			mutes(`{"mute":60}`, `{"room_id":"a","mute":60}`, `{"room_id":"b","mute":120}`)(t, h, c)
			synctest.Wait()
			tick(90 * time.Second)
		}, held, false, []string{"b"}},
		{"an invalid room_id", mutes(`{"room_id":"","mute":false}`, `{"room_id":null,"mute":false}`), held, true, []string{"a"}},
		{"the same account renamed", func(_ *testing.T, _ *harness, c *fakeserver.Conn) {
			c.Notify("user", `{"old":{"user_id":"ada"},"new":{"user_id":"ada2"}}`)
		}, held, true, []string{"a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := signInHeld(t, nil, dnd, `{"mute":true}`, `{"room_id":"a","mute":true}`)
				allEvents(h)
				tc.do(t, h, c)
				inForce(t, h, "held", YourStatus{}, false)
				c.SendServer(bothServer)
				inForce(t, h, "listed", tc.want, tc.paused, tc.rooms...)
			})
		})
	}
}

// N159 (c): what is not held: a mute before the auth result, and anything
// on a connection where an earlier frame listed status.
func TestN159_NotHeld(t *testing.T) {
	const pause, you = `{"mute":true}`, `{"you":{"user_id":"ada","status":"dnd"}}`
	for _, tc := range []struct {
		name          string
		before, after []string // frames before the auth result, and after it
		early         bool     // the mute comes before the auth result
		want          YourStatus
	}{
		{"a mute before the auth result", []string{histServer}, nil, true, YourStatus{StatusDND, true}},
		{"a drop before the auth result", []string{bothServer, histServer}, nil, false, YourStatus{}},
		{"a drop after it", []string{bothServer}, []string{histServer}, false, YourStatus{}},
		{"held, listed, dropped", []string{histServer}, []string{bothServer, histServer}, false, YourStatus{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				for _, f := range tc.before {
					c.SendServer(f)
				}
				a := c.Expect("auth")
				if tc.early {
					c.Notify("status", pause)
				}
				c.Reply(a.ID, you)
				c.Take("room_list", "")
				for _, f := range tc.after {
					c.SendServer(f)
				}
				if !tc.early {
					c.Notify("status", pause)
					c.Notify("user", you)
				}
				inForce(t, h, "before the frame", YourStatus{}, false)
				c.SendServer(bothServer)
				inForce(t, h, "listed", tc.want, false)
			})
		})
	}
}

// N159 (c), §3.3.3: another account drops what is held of the previous
// one; its own status and the mutes sent since are held.
func TestN159_HeldOfAnotherAccount(t *testing.T) {
	for _, tc := range []struct {
		name, you string
		want      YourStatus
	}{
		{"with a status", `{"user_id":"bea","status":"online"}`, YourStatus{"online", true}},
		{"without one", `{"user_id":"bea"}`, YourStatus{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := signInHeld(t, nil, `{"user_id":"ada","status":"dnd"}`, `{"mute":true}`, `{"room_id":"a","mute":true}`)
				c.Notify("user", `{"you":`+tc.you+`}`)
				c.Notify("status", `{"room_id":"b","mute":true}`)
				allEvents(h)
				c.SendServer(bothServer)
				inForce(t, h, "listed", tc.want, false, "b")
			})
		})
	}
}

// N159 (c): what is held ends with its connection.
func TestN159_HeldEndsWithTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := signInHeld(t, nil, `{"user_id":"ada","status":"dnd"}`, `{"mute":true}`, `{"room_id":"a","mute":true}`)
		allEvents(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		connectOn(t, c, histServer, listing(roomRec("a", "100", "1")), nil)
		c.SendServer(bothServer)
		inForce(t, h, "the next connection", YourStatus{}, false)
	})
}

// N159 (c), N160: held mutes have the limits of those in force, by rooms
// and by id bytes, with one line, also once they are in force.
func TestN159_HeldMutesCapped(t *testing.T) {
	long := func(c string) string { return strings.Repeat(c, maxMuteIDBytes/2) }
	for _, tc := range []struct {
		name  string
		limit int
		ids   []string
		want  []string
	}{
		{"rooms", 2, []string{"r1", "r2", "r3", "r4"}, []string{"r1", "r2"}},
		{"id bytes", 100, []string{long("x"), long("y"), "z", "zz"}, []string{long("x"), long("y")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				logger, log := syncLog()
				_, h, c := signInHeld(t, func(cfg *Config) {
					cfg.Limits = store.Limits{Rooms: tc.limit}
					cfg.Log = logger
				}, `{"user_id":"ada"}`)
				for _, id := range tc.ids {
					statusIn(h, `{"room_id":"`+id+`","mute":true}`)
				}
				c.SendServer(bothServer)
				synctest.Wait()
				statusIn(h, `{"room_id":"late","mute":true}`)
				if got := slices.Sorted(maps.Keys(mutedRooms(h))); !slices.Equal(got, tc.want) {
					t.Errorf("%d muted rooms, want the first %d", len(got), len(tc.want))
				}
				if n := strings.Count(log.String(), "muted rooms reached the limit"); n != 1 {
					t.Errorf("%d limit lines, want 1", n)
				}
			})
		})
	}
}
