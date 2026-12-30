package client

import (
	"errors"
	"fmt"
	"hash/maphash"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The reaction write of slice M3.6a1 (docs/briefs/M3.6a1.md; spec 4.7;
// docs/DESIGN.md §5.4).

// reactServer lists the reactions capability, as guestServer does not.
const reactServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","reactions"],"title":"Fake"}`

// reacRec is a reactions record of one user's set on message 102.
func reacRec(log, user string, emojis ...string) string {
	return reacRecOn(log, "102", "general", user, emojis...)
}

func reacRecOn(log, msg, room, user string, emojis ...string) string {
	q := make([]string, len(emojis))
	for i, e := range emojis {
		q[i] = `"` + e + `"`
	}
	return `{"log_id":"` + log + `","message_id":"` + msg + `","room_id":"` + room + `","reactions":[{"from":{"user_id":"` + user + `"},"emojis":[` + strings.Join(q, ",") + `]}]}`
}

// liveReact signs guest_1 in on a server with reactions, completes both
// recoveries and holds message 102 in general.
func liveReact(h *harness, c *fakeserver.Conn) {
	h.t.Helper()
	signInUser(h.t, c, reactServer, "guest_1", generalList)
	h.waitState(Live)
	recoverFirst(h.t, c)
	recoverFirst(h.t, c)
	c.Notify("message", m("102", "102", "general"))
	synctest.Wait()
}

func startReact(t *testing.T) (*harness, *fakeserver.Conn) {
	t.Helper()
	srv := fakeserver.StartMem(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	liveReact(h, c)
	return h, c
}

// reconnectReact is reconnectWith to a server with reactions.
func reconnectReact(h *harness, c *fakeserver.Conn, rooms string) *fakeserver.Conn {
	h.t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := h.srv.Accept()
	signInUser(h.t, n, reactServer, "guest_1", rooms)
	h.waitState(Live)
	return n
}

func react(t *testing.T, h *harness, room string, adds, removes []string) uint64 {
	t.Helper()
	k, err := h.s.React(102, room, adds, removes)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// takeReact takes the reactions request and returns its params.
func takeReact(t *testing.T, c *fakeserver.Conn) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := c.TryTake("reactions", "")
	if !ok {
		t.Fatal("no reactions request written")
	}
	return f
}

func noReact(t *testing.T, c *fakeserver.Conn, where string) {
	t.Helper()
	noWrite(t, c, "reactions", where)
}

// C1, C2 (B1): an add puts the emoji at the end of my set in the form
// given, a remove takes it out whatever its stored form, emojis compared
// without U+FE0F; several adds and removes go in one request.
func TestReactionBuild(t *testing.T) {
	const heart, heartVS = "\u2764", "\u2764\ufe0f"
	for _, tc := range []struct {
		name          string
		set           []string
		adds, removes []string
		want          string
	}{
		{"add to empty", nil, []string{"👍"}, nil, `{"message_id":"102","emojis":["👍"]}`},
		{"add at the end", []string{"👍"}, []string{"🎉"}, nil, `{"message_id":"102","emojis":["👍","🎉"]}`},
		{"remove", []string{"👍", "🎉"}, nil, []string{"👍"}, `{"message_id":"102","emojis":["🎉"]}`},
		{"remove the last", []string{"👍"}, nil, []string{"👍"}, `{"message_id":"102","emojis":[]}`},
		{"remove, stored with the selector", []string{heartVS, "🎉"}, nil, []string{heart}, `{"message_id":"102","emojis":["🎉"]}`},
		{"remove, given with the selector", []string{heart}, nil, []string{heartVS}, `{"message_id":"102","emojis":[]}`},
		{"several", []string{"👍", "🎉"}, []string{"👀", "🚀"}, []string{"👍"}, `{"message_id":"102","emojis":["🎉","👀","🚀"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startReact(t)
				if tc.set != nil {
					c.Notify("reactions", reacRec("103", "guest_1", tc.set...))
					synctest.Wait()
				}
				k := react(t, h, "general", tc.adds, tc.removes)
				f := takeReact(t, c)
				if !jsonEq(t, f.Params, tc.want) {
					t.Fatalf("params %s\nwant %s", f.Params, tc.want)
				}
				if e := h.entryOf(k); e.Method != proto.MethodReactions || e.React == nil || e.React.Message != 102 || e.Post.Text != "" {
					t.Fatalf("entry %+v", e)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C3 (B2; V-P-6): an intent that already holds is done, nothing sent and
// nothing reported.
func TestReactionHolds(t *testing.T) {
	for _, tc := range []struct {
		name          string
		adds, removes []string
	}{
		{"add present", []string{"👍"}, nil},
		{"remove absent", nil, []string{"🎉"}},
		{"both", []string{"👍"}, []string{"🎉"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startReact(t)
				c.Notify("reactions", reacRec("103", "guest_1", "👍"))
				synctest.Wait()
				k := react(t, h, "general", tc.adds, tc.removes)
				noReact(t, c, "holds")
				if ob := h.outbox(); len(ob) != 0 {
					t.Fatalf("outbox %+v", ob)
				}
				if h.last != k {
					t.Fatalf("the event says %d was the last entry, not %d", h.last, k)
				}
				if len(h.confirmed) != 0 {
					t.Fatalf("reported %+v", h.confirmed)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C4 (B3; P-M2): a reaction queued offline, after another client of mine
// changed my set on the message, is built from the newer set and sent,
// never failing changed.
func TestReactionQueuedAppliesToCurrentSet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		k := react(t, h, "general", []string{"🎉"}, nil)
		signInUser(t, c, reactServer, "guest_1", generalNew)
		h.waitState(Live)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, `{"messages":[`+m("102", "101", "general")+`],"reactions":[`+reacRec("101", "guest_1", "👍")+`],"first_log_id":"101","last_log_id":"101","more":false,"latest_log_id":"101","history_log_id":"1"}`)
		recoverFirst(t, c)
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🎉"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		if e := h.entryOf(k); e.State != Sending {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// C5 (V-P-6; B2): written, the connection dropped before the result, the
// server having applied it: after the room's recovery the entry is done,
// nothing is sent again, no failure.
func TestReactionLostResultDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		k := react(t, h, "general", []string{"👍"}, nil)
		takeReact(t, c)
		n := reconnectReact(h, c, generalNew)
		hr := n.Take("history", `{"room_id":"general"}`)
		n.Reply(hr.ID, `{"messages":[`+m("102", "101", "general")+`],"reactions":[`+reacRec("101", "guest_1", "👍")+`],"first_log_id":"101","last_log_id":"101","more":false,"latest_log_id":"101","history_log_id":"1"}`)
		noReact(t, n, "after the recovery")
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("entry %+v still in the outbox", e)
			}
		}
		h.cancel()
		h.runEnded()
	})
}

// C6 (B4; N37): my set cut at the emoji cap, or counted but not kept past
// the set limit, fails an add and a remove with SetCut, not sent.
func TestN37_ReactionCutSetFails(t *testing.T) {
	cutAtCap := func(c *fakeserver.Conn) {
		var many []string
		for i := 0; i < 300; i++ {
			many = append(many, string(rune(0x1F300+i)))
		}
		c.Notify("reactions", reacRec("103", "guest_1", many...))
	}
	pastSetLimit := func(c *fakeserver.Conn) {
		// store.DefaultLimits' ReactionSets other users fill the message.
		var sets []string
		for i := range store.DefaultLimits().ReactionSets {
			sets = append(sets, fmt.Sprintf(`{"from":{"user_id":"u%d"},"emojis":["👍"]}`, i))
		}
		c.Notify("reactions", `{"log_id":"103","message_id":"102","room_id":"general","reactions":[`+strings.Join(sets, ",")+`]}`)
		c.Notify("reactions", reacRec("104", "guest_1", "🚀"))
	}
	for _, set := range []struct {
		name string
		send func(*fakeserver.Conn)
	}{{"cut", cutAtCap}, {"past the set limit", pastSetLimit}} {
		for _, tc := range []struct {
			name          string
			adds, removes []string
		}{
			{"add", []string{"🎉"}, nil},
			{"remove", nil, []string{"🚀"}},
		} {
			t.Run(set.name+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					h, c := startReact(t)
					set.send(c)
					synctest.Wait()
					k := react(t, h, "general", tc.adds, tc.removes)
					noReact(t, c, set.name)
					if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != SetCut || e.MayBePosted {
						t.Fatalf("entry %+v", e)
					}
					h.cancel()
					h.runEnded()
				})
			})
		}
	}
}

// C7 (B5; N171): a reaction whose message is a tombstone fails changed and
// is not sent.
func TestN171_ReactionOfDeletedFailsChanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		c.Notify("message", `{"message_id":"102","log_id":"103","room_id":"general","from":{"user_id":"u"},"deleted":true}`)
		synctest.Wait()
		k := react(t, h, "general", []string{"👍"}, nil)
		noReact(t, c, "tombstone")
		if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != Changed {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// C8 (B6): a reaction to a message the session does not hold is sent,
// built from my set as held, which is empty when none.
func TestReactionUnheldMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		if _, err := h.s.React(999, "", []string{"👍"}, nil); err != nil {
			t.Fatal(err)
		}
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"999","emojis":["👍"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		// Only my set's record held: built from it.
		c.Notify("reactions", reacRecOn("104", "998", "general", "guest_1", "🎉"))
		synctest.Wait()
		if _, err := h.s.React(998, "general", []string{"👍"}, nil); err != nil {
			t.Fatal(err)
		}
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"998","emojis":["🎉","👍"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// C9 (B6): a reaction waits behind the unsent posts of its room; with no
// room known it is written at once.
func TestReactionQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		send(t, h, "general", "first")
		react(t, h, "general", []string{"👍"}, nil)
		if _, err := h.s.React(999, "", []string{"🎉"}, nil); err != nil {
			t.Fatal(err)
		}
		liveReact(h, c)
		synctest.Wait()
		// The post is unanswered: the reaction of its room waits.
		takePost(t, c, "first")
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"999","emojis":["🎉"]}`) {
			t.Fatalf("no-room reaction: params %s", f.Params)
		}
		noReact(t, c, "behind the post")
		h.cancel()
		h.runEnded()
	})
}

// C10 (B7; N178): 👍 then 🎉 on one message, the first's result arriving
// before its broadcast: the second sends both. The set kept is dropped when
// a record of my set arrives, and when the connection ends.
func TestN178_ResultBeforeBroadcast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		react(t, h, "general", []string{"👍"}, nil)
		f := takeReact(t, c)
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		react(t, h, "general", []string{"🎉"}, nil)
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🎉"]}`) {
			t.Fatalf("second: params %s", f.Params)
		}
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		// A record of my set arrives: the store's counts, not the kept set.
		c.Notify("reactions", reacRec("100", "guest_1", "👀"))
		synctest.Wait()
		react(t, h, "general", []string{"🚀"}, nil)
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👀","🚀"]}`) {
			t.Fatalf("after a record: params %s", f.Params)
		}
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		// The connection ends: the kept set goes with it; the store's set
		// (the record above) is what counts.
		n := reconnectReact(h, c, generalList)
		hr := n.Take("history", `{"room_id":"general"}`)
		n.Reply(hr.ID, `{"messages":[`+m("102", "99", "general")+`],"reactions":[`+reacRec("100", "guest_1", "👀")+`],"first_log_id":"99","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		synctest.Wait()
		react(t, h, "general", []string{"🎯"}, nil)
		f = takeReact(t, n)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👀","🎯"]}`) {
			t.Fatalf("after the connection ended: params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// C11 (B8): never written to a connection whose server frame lacks
// reactions: queued, it fails NoReactions; written before and unanswered,
// it fails NoReactions marked as maybe posted.
func TestReactionNeedsCapability(t *testing.T) {
	t.Run("queued", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			k := react(t, h, "general", []string{"👍"}, nil)
			liveRooms(h, c, "guest_1")
			noReact(t, c, "no capability")
			if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != NoReactions || e.MayBePosted {
				t.Fatalf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("stalled then R", func(t *testing.T) {
		// A retry of a stalled reaction after a server frame dropped reactions
		// (§3.1 replaces the last): not written again, NoReactions as the
		// UI sees it, maybe posted.
		synctest.Test(t, func(t *testing.T) {
			h, c := startReact(t)
			k := react(t, h, "general", []string{"👍"}, nil)
			takeReact(t, c)
			time.Sleep(StalledAfter)
			c.SendServer(guestServer)
			synctest.Wait()
			h.s.RetrySend(k)
			noReact(t, c, "R after a frame without reactions")
			if e := h.entryOf(k); e.State != Failed || !e.MayBePosted || e.Failure == nil || e.Failure.Cause != NoReactions {
				t.Fatalf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
	t.Run("written before", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, c := startReact(t)
			k := react(t, h, "general", []string{"👍"}, nil)
			takeReact(t, c)
			c.Close()
			h.outbox()
			n := h.srv.Accept()
			signInUser(t, n, guestServer, "guest_1", generalList)
			h.waitState(Live)
			recoverFirst(t, n)
			noReact(t, n, "no capability")
			if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != NoReactions || !e.MayBePosted {
				t.Fatalf("entry %+v", e)
			}
			h.cancel()
			h.runEnded()
		})
	})
}

// C12 (B9): an unconfirmed reaction inside its 60 s is sent again with the
// same id; built again under a new id when a newer record of my set
// arrived since it was built.
func TestReactionResend(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rooms string
		rec   string // a record of my set the recovery brings; "" for none
		same  bool
		want  string
	}{
		{"unchanged", generalList, "", true, `{"message_id":"102","emojis":["👍"]}`},
		{"newer record", generalNew, reacRec("101", "guest_1", "🎉"), false, `{"message_id":"102","emojis":["🎉","👍"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, c := startReact(t)
				react(t, h, "general", []string{"👍"}, nil)
				first := takeReact(t, c)
				n := reconnectReact(h, c, tc.rooms)
				if tc.rec != "" {
					hr := n.Take("history", `{"room_id":"general"}`)
					n.Reply(hr.ID, `{"messages":[`+m("102", "101", "general")+`],"reactions":[`+tc.rec+`],"first_log_id":"101","last_log_id":"101","more":false,"latest_log_id":"101","history_log_id":"1"}`)
				} else {
					recoverFirst(t, n)
				}
				second := takeReact(t, n)
				if (second.ID == first.ID) != tc.same {
					t.Fatalf("ids %q then %q, same id wanted: %v", first.ID, second.ID, tc.same)
				}
				if !jsonEq(t, second.Params, tc.want) {
					t.Fatalf("params %s\nwant %s", second.Params, tc.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// C13 (B10): the server's error fails the reaction as a post (Rejected); a
// retry builds it again from the current set under a new id, a discard takes it
// out, and a result ends it with no event of its own.
func TestReactionFailsAsPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		k := react(t, h, "general", []string{"👍"}, nil)
		f := takeReact(t, c)
		c.ReplyError(f.ID, proto.CodeInvalidParams, "Unknown message")
		e := h.entryOf(k)
		if e.State != Failed || e.Failure == nil || e.Failure.Cause != Rejected {
			t.Fatalf("entry %+v", e)
		}
		h.s.RetrySend(k)
		g := takeReact(t, c)
		if g.ID == f.ID || !jsonEq(t, g.Params, `{"message_id":"102","emojis":["👍"]}`) {
			t.Fatalf("retry: %s %s", g.ID, g.Params)
		}
		c.ReplyError(g.ID, proto.CodeInvalidParams, "Unknown message")
		if e := h.entryOf(k); e.State != Failed {
			t.Fatalf("entry %+v", e)
		}
		if _, ok := h.s.DiscardSend(k); !ok {
			t.Fatal("not discarded")
		}
		// A result ends it: no entry, no event of its own.
		k = react(t, h, "general", []string{"🎉"}, nil)
		f = takeReact(t, c)
		c.Reply(f.ID, `{}`)
		for _, e := range h.outbox() {
			if e.Key == k {
				t.Fatalf("entry %+v after its result", e)
			}
		}
		if len(h.confirmed) != 0 || len(h.commands) != 0 {
			t.Fatalf("events %+v %+v", h.confirmed, h.commands)
		}
		h.cancel()
		h.runEnded()
	})
}

// A reaction with no message or nothing to do is refused.
func TestReactionRefused(t *testing.T) {
	s := &Session{}
	for _, tc := range []struct {
		msg           proto.LogID
		room          string
		adds, removes []string
	}{
		{0, "general", []string{"👍"}, nil},
		{5, "general", nil, nil},
		{5, "general", []string{""}, []string{""}},
		{5, "general", []string{"\ufe0f"}, []string{"\ufe0f\ufe0f"}},
	} {
		if _, err := s.React(tc.msg, tc.room, tc.adds, tc.removes); !errors.Is(err, ErrNoReaction) {
			t.Errorf("%+v: error %v", tc, err)
		}
	}
	if _, err := s.React(5, "bad room!", []string{"👍"}, nil); !errors.Is(err, ErrBadRoomID) {
		t.Errorf("bad room: error %v", err)
	}
}

// B7 (N178): a record of my set that arrives between the write and its
// result is the server's answer; the set sent does not override it.
func TestN178_RecordBeforeResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		react(t, h, "general", []string{"👍"}, nil)
		f := takeReact(t, c)
		// Another of my clients sets my set before this one's result.
		c.Notify("reactions", reacRec("105", "guest_1", "❤️"))
		synctest.Wait()
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		react(t, h, "general", []string{"🎉"}, nil)
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["❤️","🎉"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// C10 (B7; N178): three quick picks on a server that answers before it
// broadcasts. 👍's broadcast lands while 🎉 is in flight: it is 👍's echo,
// and 🎉, answered, stays my set, so 🚀 sends all three.
func TestN178_ThreeQuickPicks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		react(t, h, "general", []string{"👍"}, nil)
		react(t, h, "general", []string{"🎉"}, nil)
		f := takeReact(t, c)
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🎉"]}`) {
			t.Fatalf("second: params %s", f.Params)
		}
		c.Notify("reactions", reacRec("103", "guest_1", "👍")) // 👍's echo
		synctest.Wait()
		react(t, h, "general", []string{"🚀"}, nil)
		c.Reply(f.ID, `{}`)
		f = takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🎉","🚀"]}`) {
			t.Fatalf("third: params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// B7 (N178): a record equal to a set past the list's oldest is that set's
// echo: it and the sets before it leave the list, and the newer ones stay
// mine.
func TestN178_EchoOfLaterSet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		for _, e := range []string{"👍", "🎉", "🚀"} {
			react(t, h, "general", []string{e}, nil)
			f := takeReact(t, c)
			c.Reply(f.ID, `{}`)
			synctest.Wait()
		}
		// 🎉's echo, with 👍's never seen.
		c.Notify("reactions", reacRec("103", "guest_1", "👍", "🎉\ufe0f"))
		synctest.Wait()
		react(t, h, "general", []string{"🎯"}, nil)
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🎉","🚀","🎯"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// B7 (N178): each record of my set is looked at as it arrives, so the
// list is empty once its echoes are in: a later record from another of my
// clients that equals an old set of the list is not read as my echo (found
// by the re-check: the phone's remove of 🎉 came back).
func TestN178_OtherClientAfterEchoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		for _, e := range []string{"👍", "🎉"} {
			react(t, h, "general", []string{e}, nil)
			f := takeReact(t, c)
			c.Reply(f.ID, `{}`)
			synctest.Wait()
		}
		c.Notify("reactions", reacRec("103", "guest_1", "👍"))      // 👍's echo
		c.Notify("reactions", reacRec("104", "guest_1", "👍", "🎉")) // 🎉's echo
		c.Notify("reactions", reacRec("105", "guest_1", "👍"))      // my phone removes 🎉
		synctest.Wait()
		react(t, h, "general", []string{"🚀"}, nil)
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["👍","🚀"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// B7 (N178): a set written and not answered yet is not my set: a reaction
// to the message in another queue is built from the store's.
func TestN178_UnansweredNotMine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		react(t, h, "general", []string{"👍"}, nil)
		takeReact(t, c) // no answer
		if _, err := h.s.React(102, "", []string{"🎉"}, nil); err != nil {
			t.Fatal(err)
		}
		f := takeReact(t, c)
		if !jsonEq(t, f.Params, `{"message_id":"102","emojis":["🎉"]}`) {
			t.Fatalf("params %s", f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// B7 (N178; B4, N37): my echo counted past the set limit leaves my set
// not known; the list yields to it, and a reaction fails SetCut.
func TestN178_ListYieldsToCutSet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		react(t, h, "general", []string{"👍"}, nil)
		f := takeReact(t, c)
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		var sets []string
		for i := range store.DefaultLimits().ReactionSets {
			sets = append(sets, fmt.Sprintf(`{"from":{"user_id":"u%d"},"emojis":["👀"]}`, i))
		}
		c.Notify("reactions", `{"log_id":"103","message_id":"102","room_id":"general","reactions":[`+strings.Join(sets, ",")+`]}`)
		c.Notify("reactions", reacRec("104", "guest_1", "👍"))
		synctest.Wait()
		k := react(t, h, "general", []string{"🎉"}, nil)
		noReact(t, c, "a set not known")
		if e := h.entryOf(k); e.State != Failed || e.Failure == nil || e.Failure.Cause != SetCut {
			t.Fatalf("entry %+v", e)
		}
		h.cancel()
		h.runEnded()
	})
}

// An intent that adds and removes one emoji adds it: the remove is left
// out, so the intent can hold (B2). An emoji whose key is empty is left out
// as the store leaves it out.
func TestReactionIntentNormalized(t *testing.T) {
	w := newReactWrite(5, "r", []string{"👍", "\ufe0f"}, []string{"👍\ufe0f", "x", ""})
	if !slices.Equal(w.adds, []string{"👍"}) || !slices.Equal(w.removes, []string{"x"}) {
		t.Fatalf("adds %q, removes %q", w.adds, w.removes)
	}
	if got := w.apply([]string{"x"}); !w.holdsIn(got) {
		t.Fatalf("built %q does not hold", got)
	}
}

// C6 (M3.6a2, B4): my set as it will be is the held set with the pending
// reactions of the message applied in order; a failed one, another
// message's and a non-reaction are not applied.
func TestMySetWillBe(t *testing.T) {
	pend := func(msg proto.LogID, st EntryState, adds, removes []string) OutboxEntry {
		return OutboxEntry{State: st, React: &ReactInfo{Message: msg, Adds: adds, Removes: removes}}
	}
	held := MySet{Emojis: []string{"👍", "❤️"}}
	got := held.WillBe(102, []OutboxEntry{
		pend(102, Queued, []string{"🎉"}, nil),
		pend(102, Sending, nil, []string{"❤"}), // compared without U+FE0F
		pend(102, Failed, []string{"🚀"}, nil),
		pend(103, Queued, []string{"👀"}, nil),
		{State: Queued},
		pend(102, Queued, []string{"❤️"}, nil),
	})
	if want := []string{"👍", "🎉", "❤️"}; !slices.Equal(got, want) {
		t.Errorf("will be %q, want %q", got, want)
	}
	if got := held.WillBe(102, nil); !slices.Equal(got, held.Emojis) {
		t.Errorf("no entries: %q", got)
	}
	held.WillBe(102, []OutboxEntry{pend(102, Queued, []string{"🎉"}, nil)})
	if len(held.Emojis) != 2 {
		t.Errorf("held set changed: %q", held.Emojis)
	}
}

// C6: a RoomView's rows carry my set: the store's, the set a result left
// kept (N178), and cut when the store holds it cut.
func TestRoomViewRowsCarryMySet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := startReact(t)
		h.s.Watch("general")
		mine := func() MySet {
			t.Helper()
			var vs []RoomView
			for range 3 {
				time.Sleep(ViewEvery)
				vs = append(vs, views(h)...)
			}
			if len(vs) == 0 {
				t.Fatal("no view")
			}
			rows := msgRows(vs[len(vs)-1])
			if len(rows) != 1 {
				t.Fatalf("rows %+v", rows)
			}
			return rows[0].Mine
		}
		if got := mine(); len(got.Emojis) != 0 || got.Cut {
			t.Errorf("before a reaction: %+v", got)
		}
		c.Notify("reactions", reacRec("103", "guest_1", "👍"))
		if got := mine(); !slices.Equal(got.Emojis, []string{"👍"}) || got.Cut {
			t.Errorf("a record of my set: %+v", got)
		}
		react(t, h, "general", []string{"🎉"}, nil)
		f := takeReact(t, c)
		c.Reply(f.ID, `{}`)
		synctest.Wait()
		if got := mine(); !slices.Equal(got.Emojis, []string{"👍", "🎉"}) {
			t.Errorf("a result, no record yet (N178): %+v", got)
		}
		h.cancel()
		h.runEnded()
	})
}

// N179: the row says that my set may be behind, and no longer once the
// history up to the tip is loaded; a view where only that changed is a new
// one (viewSum).
func TestN179_RoomViewRowSaysBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, c := oldEdited(t)
		h.s.Watch("general")
		mine := func() MySet {
			t.Helper()
			var vs []RoomView
			for range 3 {
				time.Sleep(ViewEvery)
				vs = append(vs, views(h)...)
			}
			if len(vs) == 0 {
				t.Fatal("no view")
			}
			rows := msgRows(vs[len(vs)-1])
			if len(rows) != 1 {
				t.Fatalf("rows %+v", rows)
			}
			return rows[0].Mine
		}
		if got := mine(); !got.Behind {
			t.Errorf("below the tip: %+v", got)
		}
		h.s.LoadOlder("general", 90)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, page("1", "89", false, "100", "1"))
		wantSegs(t, h, "general", "[1 100]")
		if got := mine(); got.Behind {
			t.Errorf("loaded: %+v", got)
		}
		seed := maphash.MakeSeed()
		v := RoomView{Rows: []ViewRow{{}}}
		sum := viewSum(seed, v)
		v.Rows[0].Mine.Behind = true
		if viewSum(seed, v) == sum {
			t.Error("viewSum does not tell a set that may be behind")
		}
		h.cancel()
		h.runEnded()
	})
}
