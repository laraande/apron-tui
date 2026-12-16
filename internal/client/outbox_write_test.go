package client

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The outbox's writes other than posts (docs/DESIGN.md §5.4). No slice
// sends one yet, so these are stand-ins: a creating write shaped as
// §4.1's command, and a write that sets state, a room's title.

// testCommand is a creating write: §4.1's command.
type testCommand struct{ room, text string }

type commandParams struct {
	RoomID string      `json:"room_id,omitzero"`
	Body   commandBody `json:"body"`
}

type commandBody struct {
	Text string `json:"text"`
}

func (c testCommand) method() string            { return "command" }
func (c testCommand) queue() string             { return c.room }
func (testCommand) creates() bool               { return true }
func (testCommand) check(*sessionState) verdict { panic("a creating write is never checked") }
func (c testCommand) build(st *sessionState) any {
	if st != nil {
		panic("a creating write is built once, by enqueue")
	}
	return commandParams{RoomID: c.room, Body: commandBody{Text: c.text}}
}

// testTitle sets a room's title: an intent based on the record at base.
// Its params carry the title it replaces, as it is when built, so a test
// sees when it was built.
type testTitle struct {
	room, title string
	base        store.LogID
}

type titleParams struct {
	RoomID string `json:"room_id"`
	Title  string `json:"title"`
	Was    string `json:"was"`
}

// current is the room's title and the log_id of its record.
func (w testTitle) current(st *sessionState) (string, store.LogID) {
	info, ok := st.store.Room(w.room)
	if !ok || info.Record == nil {
		return "", 0
	}
	var r struct {
		Title string `json:"title"`
	}
	_ = proto.Unmarshal(info.Record, &r) // a test record
	return r.Title, info.Log
}

func (w testTitle) method() string { return "room_set" }
func (w testTitle) queue() string  { return w.room }
func (testTitle) creates() bool    { return false }

func (w testTitle) check(st *sessionState) verdict {
	title, log := w.current(st)
	switch {
	case title == w.title:
		return holds
	case log > w.base:
		return changed
	}
	return sendIt
}

func (w testTitle) build(st *sessionState) any {
	was, _ := w.current(st)
	return titleParams{RoomID: w.room, Title: w.title, Was: was}
}

func enqueueT(t *testing.T, h *harness, w write) uint64 {
	t.Helper()
	k, err := h.s.enqueue(w)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// noWrite fails on any frame of method written.
func noWrite(t *testing.T, c *fakeserver.Conn, method, where string) {
	t.Helper()
	synctest.Wait()
	if f, ok := c.TryTake(method, ""); ok {
		t.Fatalf("%s: wrote %s", where, f.Raw)
	}
}

// A creating write other than a post goes through the outbox as a post
// does (docs/DESIGN.md §5.4): queued offline, written once its room
// recovered, after the post ahead of it, sent again with its id, method and
// params after a drop within 60 s (N4), and gone at its result.
func TestOutboxSendsACommand(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		pk := send(t, h, "general", "first")
		k := enqueueT(t, h, testCommand{room: "general", text: "/kick @bob"})
		if e := h.entryOf(k); e.State != Queued || e.Method != "command" || e.Post.Text != "" {
			t.Fatalf("queued: %+v", e)
		}
		if e := h.entryOf(pk); e.Method != proto.MethodMessage {
			t.Fatalf("a post's method: %q", e.Method)
		}
		signInUser(t, c, guestServer, "guest_1", generalList)
		h.waitState(Live)
		noWrite(t, c, "command", "before the recovery")
		recoverFirst(t, c)
		recoverFirst(t, c)
		p := takePost(t, c, "first")
		noWrite(t, c, "command", "behind the post")
		c.Reply(p.ID, `{"message_id":"102"}`)
		synctest.Wait()
		f := c.Take("command", "")
		if want := `{"room_id":"general","body":{"text":"/kick @bob"}}`; string(f.Params) != want {
			t.Fatalf("params %s\nwant %s", f.Params, want)
		}
		if e := h.entryOf(k); e.State != Sending {
			t.Fatalf("written: %+v", e)
		}
		c = reconnectAs(h, c, "guest_1")
		resumeGeneral(t, c)
		g := c.Take("command", "")
		if g.ID != f.ID || string(g.Params) != string(f.Params) {
			t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
		}
		c.Reply(g.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		if len(h.confirmed) != 1 || h.confirmed[0].Key != pk {
			t.Fatalf("confirmed %+v: only the post is", h.confirmed)
		}
		h.cancel()
		h.runEnded()
	})
}

// A creating write too large to send is not queued (P-m8).
func TestOutboxCommandTooLarge(t *testing.T) {
	s, err := New(Config{Address: "wss://chat.example/ws"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.enqueue(testCommand{room: "general", text: strings.Repeat("x", proto.MaxFrameSize)})
	var tl *proto.TooLargeError
	if !errors.As(err, &tl) {
		t.Fatalf("err %v", err)
	}
	if len(s.ob.entries) != 0 {
		t.Fatalf("queued: %+v", s.ob.entries)
	}
}

// A write that sets state is checked against the current state before it
// is written (docs/DESIGN.md §5.4, V-P-6): one that already holds is done,
// with nothing sent or reported; one whose record changed since its base
// fails with Changed, not sent; otherwise it is built from the state as it
// is then, and written.
func TestOutboxIntentChecked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w     testTitle
		write string // the params written; "" for none
		cause FailCause
	}{
		{"already holds", testTitle{"general", "General", 90}, "", 0},
		{"changed meanwhile", testTitle{"general", "Mine", 90}, "", Changed},
		{"sent", testTitle{"general", "Mine", 100}, `{"room_id":"general","title":"Mine","was":"General"}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				// Made offline: built when written, from the room's record
				// as recovery left it.
				k := enqueueT(t, h, tc.w)
				behind := send(t, h, "general", "behind")
				liveRooms(h, c, "guest_1")
				synctest.Wait()
				f, wrote := c.TryTake("room_set", "")
				switch {
				case tc.write == "" && wrote:
					t.Fatalf("wrote %s", f.Raw)
				case tc.write != "" && !wrote:
					t.Fatal("not written")
				case wrote && string(f.Params) != tc.write:
					t.Fatalf("params %s\nwant %s", f.Params, tc.write)
				}
				if wrote {
					c.Reply(f.ID, `{}`)
				}
				ob := h.outbox()
				switch {
				case tc.cause != 0:
					if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != tc.cause || e.MayBePosted {
						t.Fatalf("entry %+v", e)
					}
					// A failed head holds its queue.
					noPost(t, c, "behind a failed head")
				default:
					if len(ob) != 1 || ob[0].Key != behind {
						t.Fatalf("outbox %+v: the intent is done", ob)
					}
					takePost(t, c, "behind")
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

// generalWith is generalNew with general's record at log with title.
func generalWith(title, log string) string {
	return strings.Replace(generalNew, `"title":"General","log_id":"100"`, `"title":"`+title+`","log_id":"`+log+`"`, 1)
}

// reconnectWith drops c, and signs uid in on the next connection with
// rooms; general's resume is left to the caller.
func reconnectWith(h *harness, c *fakeserver.Conn, uid, rooms string) *fakeserver.Conn {
	h.t.Helper()
	c.Close()
	h.outbox() // past the Backoff
	n := h.srv.Accept()
	signInUser(h.t, n, guestServer, uid, rooms)
	h.waitState(Live)
	return n
}

// A write that sets state, written and unconfirmed, is checked again once
// its room recovered (docs/DESIGN.md §5.4, N4), before the 60 s rule,
// which is step 3's: one that already holds is done, nothing sent or
// reported, however late (V-P-6); one changed meanwhile fails, and may
// have been applied before the change; one that neither holds nor
// changed is sent again with its id within 60 s, and expires after.
func TestN4_UnconfirmedIntentChecked(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after time.Duration
		rooms string
		want  string // "done", "changed", "resent", "expired"
	}{
		{"holds", 10 * time.Second, generalWith("Mine", "101"), "done"},
		{"holds, late", 90 * time.Second, generalWith("Mine", "101"), "done"},
		{"changed", 10 * time.Second, generalWith("Theirs", "101"), "changed"},
		{"changed, late", 90 * time.Second, generalWith("Theirs", "101"), "changed"},
		{"neither", 10 * time.Second, generalNew, "resent"},
		{"neither, late", 90 * time.Second, generalNew, "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				k := enqueueT(t, h, testTitle{"general", "Mine", 100})
				synctest.Wait()
				f := c.Take("room_set", "")
				time.Sleep(tc.after)
				c = reconnectWith(h, c, "guest_1", tc.rooms)
				if e := h.entryOf(k); e.State != Unconfirmed {
					t.Fatalf("at the sign-in, before the recovery: %+v", e)
				}
				resumeGeneral(t, c)
				synctest.Wait()
				g, wrote := c.TryTake("room_set", "")
				if wrote != (tc.want == "resent") {
					t.Fatalf("written %v: %s", wrote, g.Raw)
				}
				switch tc.want {
				case "done":
					if ob := h.outbox(); len(ob) != 0 {
						t.Fatalf("outbox %+v", ob)
					}
				case "changed", "expired":
					cause := map[string]FailCause{"changed": Changed, "expired": Expired}[tc.want]
					if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != cause || !e.MayBePosted {
						t.Fatalf("entry %+v %+v", e, e.Failure)
					}
				case "resent":
					if g.ID != f.ID || string(g.Params) != string(f.Params) {
						t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
					}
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

// A write that sets state answered with retry_after goes again after the
// wait with the same id and params (N113, N141, §1.2).
func TestN141_IntentResentUnchangedAfterWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := enqueueT(t, h, testTitle{"general", "Mine", 100})
		synctest.Wait()
		f := c.Take("room_set", "")
		c.Send(`{"id":"` + f.ID + `","error":{"code":-32002,"message":"Slow down"}}`)
		if e := h.entryOf(k); e.State != Queued || e.RetryAt.IsZero() {
			t.Fatalf("after retry_after: %+v", e)
		}
		time.Sleep(MinRetryAfter)
		synctest.Wait()
		g := c.Take("room_set", "")
		if g.ID != f.ID || string(g.Params) != string(f.Params) {
			t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
		}
		h.cancel()
		h.runEnded()
	})
}

// R on a write that sets state checks it and builds it again from the
// current state, under a new id (docs/DESIGN.md §5.4 "R on a failed
// entry").
func TestOutboxIntentRetriedRebuilt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := enqueueT(t, h, testTitle{"general", "Mine", 200})
		synctest.Wait()
		f := c.Take("room_set", "")
		c.ReplyError(f.ID, proto.CodeDenied, "not yours")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Rejected {
			t.Fatalf("after the error: %+v", e)
		}
		// Renamed since, by a record older than the intent's base.
		c = reconnectWith(h, c, "guest_1", generalWith("Renamed", "101"))
		resumeGeneral(t, c)
		noWrite(t, c, "room_set", "failed, before R")
		h.s.RetrySend(k)
		synctest.Wait()
		r := c.Take("room_set", "")
		if r.ID == f.ID {
			t.Fatalf("R kept the id %s", r.ID)
		}
		if want := `{"room_id":"general","title":"Mine","was":"Renamed"}`; string(r.Params) != want {
			t.Fatalf("params %s\nwant %s", r.Params, want)
		}
		c.Reply(r.ID, `{}`)
		if ob := h.outbox(); len(ob) != 0 {
			t.Fatalf("after the result: %+v", ob)
		}
		h.cancel()
		h.runEnded()
	})
}

// R on a write failed as another user's sends it as a new operation under
// the current identity (docs/DESIGN.md §5.4 "Identity"): a creating write
// with the params it was made with, a write that sets state built from the
// current state.
func TestOutboxWriteRetriedAsOtherUser(t *testing.T) {
	for _, tc := range []struct {
		name   string
		w      write
		method string
		want   string
	}{
		{"command", testCommand{room: "general", text: "/kick @bob"}, "command", `{"room_id":"general","body":{"text":"/kick @bob"}}`},
		{"intent", testTitle{"general", "Mine", 100}, "room_set", `{"room_id":"general","title":"Mine","was":"General"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				liveRooms(h, c, "guest_1")
				c.Close()
				h.outbox()
				k := enqueueT(t, h, tc.w)
				c = srv.Accept()
				signInUser(t, c, guestServer, "guest_2", generalNew)
				h.waitState(Live)
				resumeGeneral(t, c)
				if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
					t.Fatalf("as guest_2: %+v", e)
				}
				noWrite(t, c, tc.method, "another user's")
				h.s.RetrySend(k)
				synctest.Wait()
				f := c.Take(tc.method, "")
				if string(f.Params) != tc.want {
					t.Fatalf("params %s\nwant %s", f.Params, tc.want)
				}
				h.cancel()
				h.runEnded()
			})
		})
	}
}

// A write that sets state too large to write when built fails as too
// large, and is not written (P-m8).
func TestOutboxIntentTooLarge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := enqueueT(t, h, testTitle{"general", strings.Repeat("x", proto.MaxFrameSize), 100})
		noWrite(t, c, "room_set", "too large")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != TooLarge {
			t.Fatalf("entry %+v", e)
		}
		// Its params go: back in the queue by any path, it is built and
		// measured again (found by the second code review).
		h.s.ob.mu.Lock()
		built := h.s.ob.entries[0].built
		h.s.ob.mu.Unlock()
		if built != nil {
			t.Fatal("kept its params")
		}
		h.cancel()
		h.runEnded()
	})
}

// A write that sets state whose write found the connection closed was
// never written: it drops its params, for writable to build them again at
// its next write (docs/DESIGN.md §5.4 step 3); one written before under
// its id keeps them (§1.2).
func TestOutboxIntentClosedRebuilt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		written bool
		kept    bool
	}{
		{"never written", false, false},
		{"written before", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
			l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
			l.life = t.Context()
			l.conn = proto.NewConn(failingTransport{}, nil, nil)
			l.conn.Close()
			e := &entry{key: 1, w: testTitle{"general", "Mine", 100}, built: titleParams{Title: "Mine"}, reqID: "r1", state: Queued}
			if tc.written {
				e.written, e.writtenWall = time.Now(), time.Now()
			}
			s.ob.entries = []*entry{e}
			l.write(e)
			if e.state != Queued || (e.built != nil) != tc.kept {
				t.Errorf("state %v built %v, want kept %v", e.state, e.built, tc.kept)
			}
		})
	}
}

// The 60 s rule only marks an unconfirmed write that sets state, for its
// check to run first (docs/DESIGN.md §5.4, N4), also when its user comes
// back after another's sign-in; a post expires at once. R gives it a new
// id, and clears the mark: it was never written under that one.
func TestN4_LateIntentMarkedNotExpired(t *testing.T) {
	s := &Session{obPoke: make(chan struct{}, 1), log: slog.New(slog.DiscardHandler)}
	l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
	long := time.Now().Add(-90 * time.Second)
	other := func() *Failure { return &Failure{Cause: OtherUser, MadeAs: "guest_1", Now: "guest_2"} }
	intent := &entry{key: 1, w: testTitle{"general", "Mine", 100}, built: titleParams{Title: "Mine"}, reqID: "r1", user: "guest_1", state: Failed, fail: other(), written: long, writtenWall: long}
	post := &entry{key: 2, post: Post{RoomID: "other", Text: "x"}, params: paramsOf(Post{RoomID: "other", Text: "x", Format: "plain"}), reqID: "r2", user: "guest_1", state: Failed, fail: other(), written: long, writtenWall: long}
	s.ob.user = "guest_2"
	s.ob.entries = []*entry{intent, post}
	l.outboxIdentity("guest_1", false)
	if intent.state != Unconfirmed || !intent.late || intent.fail != nil {
		t.Fatalf("intent back: %v late %v fail %+v", intent.state, intent.late, intent.fail)
	}
	if post.state != Failed || post.fail.Cause != Expired {
		t.Fatalf("post back: %v %+v", post.state, post.fail)
	}
	// Failed as another user's again, then R as that user.
	l.outboxIdentity("guest_2", false)
	s.RetrySend(1)
	if intent.state != Queued || intent.late || intent.built != nil || intent.reqID == "r1" {
		t.Fatalf("after R: %v late %v built %v id %s", intent.state, intent.late, intent.built, intent.reqID)
	}
}

// N143: a write that sets state waits while its room's recovery failed:
// its check would read the state from before the drop. A post behind it
// waits too. The next recovery that completes lets it go.
func TestN143_IntentWaitsOnFailedRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := enqueueT(t, h, testTitle{"general", "Mine", 100})
		synctest.Wait()
		f := c.Take("room_set", "")
		send(t, h, "general", "behind")
		c = reconnectWith(h, c, "guest_1", generalNew)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.ReplyError(hr.ID, proto.CodeDenied, "No history for you")
		noWrite(t, c, "room_set", "after a failed recovery")
		noPost(t, c, "behind it")
		if e := h.entryOf(k); e.State != Unconfirmed {
			t.Fatalf("entry %+v", e)
		}
		c = reconnectWith(h, c, "guest_1", generalNew)
		resumeGeneral(t, c)
		g := c.Take("room_set", "")
		if g.ID != f.ID || string(g.Params) != string(f.Params) {
			t.Fatalf("sent again as %s %s, want %s %s", g.ID, g.Params, f.ID, f.Params)
		}
		c.Reply(g.ID, `{}`)
		takePost(t, c, "behind")
		h.cancel()
		h.runEnded()
	})
}

// N143, N4: a write that sets state that waited past the 60 s on a failed
// recovery fails as Expired when a recovery on the same connection lets
// it go and its check finds it neither done nor changed.
func TestN143_WaitPastWindowExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		liveRooms(h, c, "guest_1")
		k := enqueueT(t, h, testTitle{"general", "Mine", 100})
		synctest.Wait()
		c.Take("room_set", "")
		c = reconnectWith(h, c, "guest_1", generalNew)
		hr := c.Take("history", `{"room_id":"general"}`)
		c.ReplyError(hr.ID, proto.CodeDenied, "No history for you")
		synctest.Wait()
		time.Sleep(90 * time.Second)
		// A room record lets the room recover on this connection.
		c.Notify("room_update", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"102","history_log_id":"1"}]}`)
		hr = c.Take("history", `{"room_id":"general"}`)
		c.Reply(hr.ID, page("101", "102", false, "102", "1", m("101", "101", "general"), m("102", "102", "general")))
		noWrite(t, c, "room_set", "past the 60 s")
		if e := h.entryOf(k); e.State != Failed || e.Failure.Cause != Expired || !e.MayBePosted {
			t.Fatalf("entry %+v %+v", e, e.Failure)
		}
		h.cancel()
		h.runEnded()
	})
}
