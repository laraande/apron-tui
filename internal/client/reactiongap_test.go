package client

import (
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The fix docs/briefs/fix-reaction-gap-stale-set.md: a reaction carries my
// complete set (spec 4.7), so one is not built where a change of my set may
// lie in history that is not loaded (N179).

// failsUnsent checks that reaction k was not written and is a failed entry
// that no server ran.
func failsUnsent(t *testing.T, h *harness, c *fakeserver.Conn, k uint64) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake("reactions", ""); ok {
		t.Fatalf("reactions written: %s", f.Params)
	}
	if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.MayBePosted {
		t.Fatalf("entry %+v", e)
	}
}

// F1, one device: message 50 shows through its edit at 95, above the
// history not loaded, where my 👍 at 60 lies. A reaction is not sent from an
// empty set; once the older page is in, a retry sends it with the 👍.
func TestN179_ReactionOnOldEditedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signInUser(t, c, reactServer, "guest_1", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
		h.waitState(Live)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, page("90", "100", true, "100", "1", m("50", "95", "general")))
		wantSegs(t, h, "general", "[90 100]")

		k, err := h.s.React(50, "general", []string{"🎉"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		failsUnsent(t, h, c, k)

		h.s.LoadOlder("general", 90)
		hr = c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, `{"messages":[],"reactions":[`+reacRecOn("60", "50", "general", "guest_1", "👍")+`],"first_log_id":"1","last_log_id":"89","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		wantSegs(t, h, "general", "[1 100]")
		h.s.RetrySend(k)
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"50","emojis":["👍","🎉"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// F1, two devices: my 👍 on message 102 is held at 103; the resume after a
// drop stops at its page cap, and another device's change of my set lies in
// the gap. Queued offline, the reaction is not sent from the 👍.
func TestN179_ReactionAboveGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(cfg *Config) { cfg.PageCap = func(string) int { return 1 } })
		c := srv.Accept()
		liveReact(h, c)
		c.Notify("reactions", reacRec("103", "guest_1", "👍"))
		synctest.Wait()
		c.Close()
		synctest.Wait() // the client knows: the reaction is not tried on c
		k := react(t, h, "general", []string{"🎉"}, nil)
		h.outbox() // past the Backoff
		n := srv.Accept()
		signInUser(t, n, reactServer, "guest_1", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"1000","history_log_id":"1"}]}`)
		h.waitState(Live)
		hr := n.Take("history", `{"room_id":"general","before":"1000"}`)
		n.Reply(hr.ID, page("104", "300", true, "1000", "1", m("300", "300", "general")))
		hr = n.Take("history", `{"room_id":"general","before":"1000"}`)
		n.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("1000", "1000", "general")))
		wantSegs(t, h, "general", "[1 300] [801 1000]")
		failsUnsent(t, h, n, k)
		h.cancel()
		h.runEnded()
	})
}

// gapDrop closes c, h.s reconnecting and recovering general to the segments
// [1 300] [801 1000], with whatever the outbox writes left on the new
// connection.
func gapDrop(t *testing.T, h *harness, srv *fakeserver.Server, c *fakeserver.Conn) *fakeserver.Conn {
	t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := srv.Accept()
	signInUser(t, n, reactServer, "guest_1", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"1000","history_log_id":"1"}]}`)
	h.waitState(Live)
	hr := n.Take("history", `{"room_id":"general","before":"1000"}`)
	n.Reply(hr.ID, page("104", "300", true, "1000", "1", m("300", "300", "general")))
	hr = n.Take("history", `{"room_id":"general","before":"1000"}`)
	n.Reply(hr.ID, page("801", "1000", true, "1000", "1", m("1000", "1000", "general")))
	wantSegs(t, h, "general", "[1 300] [801 1000]")
	return n
}

// gapReact is a session with my set held on message 102 as given in a
// record at 103, and a page cap that makes a resume leave a gap.
func gapReact(t *testing.T, set ...string) (*harness, *fakeserver.Server, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, func(cfg *Config) { cfg.PageCap = func(string) int { return 1 } })
	c := srv.Accept()
	liveReact(h, c)
	c.Notify("reactions", reacRec("103", "guest_1", set...))
	synctest.Wait()
	return h, srv, c
}

// F2: behind, a remove fails too, and one whose stale set already holds the
// add fails rather than being done; a cut set still fails SetCut and a
// tombstone Changed.
func TestN179_ReactionBehindFails(t *testing.T) {
	var many []string
	for i := range 300 {
		many = append(many, string(rune(0x1F300+i)))
	}
	for _, tc := range []struct {
		name          string
		set           []string
		adds, removes []string
		deleted       bool
		cause         FailCause
	}{
		{"add already held", []string{"👍"}, []string{"👍"}, nil, false, SetBehind},
		{"remove", []string{"👍"}, nil, []string{"👍"}, false, SetBehind},
		{"cut", many, []string{"🎉"}, nil, false, SetCut},
		{"deleted", []string{"👍"}, []string{"🎉"}, nil, true, Changed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, srv, c := gapReact(t, tc.set...)
				n := gapDrop(t, h, srv, c)
				if tc.deleted {
					n.Notify("message", `{"message_id":"102","log_id":"1001","room_id":"general","deleted":true,"from":{"user_id":"u"}}`)
					synctest.Wait()
				}
				k := react(t, h, "general", tc.adds, tc.removes)
				failsUnsent(t, h, n, k)
				if got := h.entryOf(k).Failure.Cause; got != tc.cause {
					t.Errorf("cause %v, want %v", got, tc.cause)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// F2: written with no answer, then a reconnect that leaves the set behind:
// failed with MayBePosted, not sent again.
func TestN179_ReactionWrittenThenBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, srv, c := gapReact(t, "👍")
		k := react(t, h, "general", []string{"🎉"}, nil)
		takeReact(t, c)
		n := gapDrop(t, h, srv, c)
		synctest.Wait()
		noReact(t, n, "behind after the reconnect")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != SetBehind || !e.MayBePosted {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// F1: a live record of my set on a message below the tip makes the next
// reaction go, built from it.
func TestN179_LiveRecordLiftsBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, srv, c := gapReact(t, "👍")
		n := gapDrop(t, h, srv, c)
		n.Notify("reactions", reacRec("1001", "guest_1", "🚀"))
		synctest.Wait()
		react(t, h, "general", []string{"🎉"}, nil)
		if f := takeReact(t, n); !jsonEq(t, f.Params, `{"message_id":"102","emojis":["🚀","🎉"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// F3: a set in the list of my sets is current though the store's record was
// trimmed and the message's history is not loaded.
func TestN179_ListedSetNotBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		c.Notify("reactions", reacRec("103", "guest_1", "x"))
		synctest.Wait()
		for _, r := range [][2][]string{{nil, {"x"}}, {{"🎉"}, nil}} {
			react(t, h, "general", r[0], r[1])
			f := takeReact(t, c)
			c.Reply(f.ID, `{}`)
			synctest.Wait()
		}
		c.Notify("message", m("300", "300", "general"))
		synctest.Wait()
		onLoop(h, func(l *loop) {
			l.store.Trim("general", 200)
			if !l.store.SetBehind(102, "guest_1", "general") {
				t.Error("the store's set is not behind")
			}
		})
		react(t, h, "general", []string{"👀"}, nil)
		if f := takeReact(t, c); !jsonEq(t, f.Params, `{"message_id":"102","emojis":["🎉","👀"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// oldEdited is a session holding message 50 through its edit at 95, with
// [90 100] loaded.
func oldEdited(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signInUser(t, c, reactServer, "guest_1", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
	h.waitState(Live)
	hr := c.Take("history", `{"room_id":"general"}`)
	c.Reply(hr.ID, page("90", "100", true, "100", "1", m("50", "95", "general")))
	wantSegs(t, h, "general", "[90 100]")
	return h, c
}

// F1: a message the store does not hold, with no record of mine, is judged
// in the room the reaction names.
func TestN179_UnheldMessageBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := oldEdited(t)
		k, err := h.s.React(60, "general", []string{"🎉"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		failsUnsent(t, h, c, k)
		if got := h.entryOf(k).Failure.Cause; got != SetBehind {
			t.Errorf("cause %v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// N179: a reaction failed as behind holds the post after it, as any failed
// entry does (docs/DESIGN.md §5.4, "Order"), also after a retry, until it is
// discarded.
func TestN179_BehindHoldsQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, srv, c := gapReact(t, "👍")
		c.Close()
		synctest.Wait() // the client knows: the reaction is not tried on c
		k := react(t, h, "general", []string{"🎉"}, nil)
		p := send(t, h, "general", "after")
		n := gapDrop(t, h, srv, c)
		failsUnsent(t, h, n, k)
		h.s.RetrySend(k)
		failsUnsent(t, h, n, k)
		noPost(t, n, "behind the failed reaction")
		if e := h.entryOf(p); !e.Held {
			t.Errorf("the post is not held: %+v", e)
		}
		h.s.DiscardSend(k)
		takePost(t, n, "after")
		h.cancel()
		h.runEnded()
	})
}

// F6: where history cannot be loaded, a reaction is sent from the set as
// held, on a message whose history is not loaded: no history from the
// start, history dropped while the room keeps its segments, a room not
// tracked, and one with no segment.
func TestN179_HeldSetSentWithoutHistory(t *testing.T) {
	const noHist = `{"apron":11,"auth":["guest"],"capabilities":["rooms","command","reactions"],"title":"Fake"}`
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T) (*harness, *fakeserver.Conn)
	}{
		{"no history from the start", func(t *testing.T) (*harness, *fakeserver.Conn) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			signInUser(t, c, noHist, "guest_1", generalList)
			h.waitState(Live)
			c.Notify("message", m("50", "95", "general"))
			synctest.Wait()
			return h, c
		}},
		{"history dropped", func(t *testing.T) (*harness, *fakeserver.Conn) {
			h, c := oldEdited(t)
			c.SendServer(noHist)
			synctest.Wait()
			return h, c
		}},
		{"not tracked", func(t *testing.T) (*harness, *fakeserver.Conn) {
			h, c := oldEdited(t)
			onLoop(h, func(l *loop) { l.store.SetTracked("general", false) })
			return h, c
		}},
		{"no segment", func(t *testing.T) (*harness, *fakeserver.Conn) {
			h, c := oldEdited(t)
			onLoop(h, func(l *loop) { l.store.ClearCoverage("general") })
			return h, c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := tc.setup(t)
				if _, err := h.s.React(50, "general", []string{"🎉"}, nil); err != nil {
					t.Fatal(err)
				}
				if f := takeReact(t, c); !jsonEq(t, f.Params, `{"message_id":"50","emojis":["🎉"]}`) {
					t.Fatalf("params %s", f.Params)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}
