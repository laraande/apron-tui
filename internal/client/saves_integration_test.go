//go:build integration

package client

import (
	"context"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/store"
)

// svSession is a session of TestIntegrationSaves: what its events said so
// far.
type svSession struct {
	t      *testing.T
	ctx    context.Context
	s      *Session
	events <-chan Event
	you    string
	live   bool
	rows   []RoomRow
	views  map[string]RoomView
	outbox []OutboxEntry
	sets   []RoomSetDone
}

func newSvSession(t *testing.T, ctx context.Context, addr, name string) (*svSession, <-chan error) {
	t.Helper()
	s, err := New(Config{Address: addr, Name: name, Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	x := &svSession{t: t, ctx: ctx, s: s, events: readEvents(s), views: map[string]RoomView{}}
	x.until("a live connection", func() bool { return x.live && len(x.rows) > 0 && x.you != "" })
	return x, done
}

func (x *svSession) until(what string, ok func() bool) {
	x.t.Helper()
	for !ok() {
		select {
		case e := <-x.events:
			switch e := e.(type) {
			case SignedIn:
				x.you = e.You.UserID
			case RoomList:
				x.rows = e.Rooms
			case RoomView:
				x.views[e.RoomID] = e
			case OutboxChanged:
				x.outbox = e.Entries
				x.sets = append(x.sets, e.RoomSets...)
			case StateChanged:
				x.live = e.State == Live
				if e.State == Closed || e.State == SignedOut {
					x.t.Fatalf("%v: %s", e.State, e.Reason)
				}
			}
		case <-x.ctx.Done():
			x.t.Fatalf("timed out: %s", what)
		}
	}
}

// message is the latest snapshot of message id in room's view, if shown.
func (x *svSession) message(room string, id store.LogID) (store.Message, bool) {
	for _, r := range x.views[room].Rows {
		if r.Kind == store.RowMessage && r.Msg.ID == id {
			return r.Msg, true
		}
	}
	return store.Message{}, false
}

// post sends text to room and returns the message once it is shown.
func (x *svSession) post(room, text string) store.Message {
	x.t.Helper()
	if _, err := x.s.Send(Post{RoomID: room, Text: text}); err != nil {
		x.t.Fatal(err)
	}
	var m store.Message
	x.until("the post "+text, func() bool { m = x.byText(room, text); return m.ID != 0 })
	return m
}

func (x *svSession) byText(room, text string) store.Message {
	for _, r := range x.views[room].Rows {
		if r.Kind != store.RowMessage {
			continue
		}
		if s, _ := readSnap(r.Msg.Raw); s.text() == text && !r.Msg.Deleted {
			return r.Msg
		}
	}
	return store.Message{}
}

// failed waits until entry k is failed, and returns it.
func (x *svSession) failed(k uint64) OutboxEntry {
	x.t.Helper()
	var last OutboxEntry
	x.until("the save to fail", func() bool {
		for _, e := range x.outbox {
			if e.Key == k && e.State == Failed {
				last = e
				return true
			}
		}
		return false
	})
	return last
}

// noFailure fails the test on a failed entry.
func (x *svSession) noFailure() {
	x.t.Helper()
	for _, e := range x.outbox {
		if e.State == Failed {
			x.t.Fatalf("a failed entry: %+v", e)
		}
	}
}

// TestIntegrationSaves is the hand check of slice M3.5a1 (it draws
// nothing), against aprond: an edit, a move to a thread and a delete reach
// the server and come back as snapshots (the move with prev_room_id, the
// delete as a tombstone), and an edit of another user's message ends
// rejected.
func TestIntegrationSaves(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	ada, adaDone := newSvSession(t, ctx, addr, "Ada")
	cy, cyDone := newSvSession(t, ctx, addr, "Cy")

	k, _ := ada.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Saves")}})
	ada.until("the room", func() bool { return len(ada.sets) > 0 })
	lobby := ada.sets[0].Room
	if ada.sets[0].Key != k || ada.sets[0].Err != nil || lobby == "" {
		t.Fatalf("create ended %+v", ada.sets)
	}
	kt, _ := ada.s.CreateRoom(NewRoom{Parent: lobby, RoomFields: RoomFields{Title: sp("Side")}})
	ada.until("the thread", func() bool { return len(ada.sets) > 1 })
	thread := ada.sets[1].Room
	if ada.sets[1].Key != kt || ada.sets[1].Err != nil || thread == "" {
		t.Fatalf("thread create ended %+v", ada.sets)
	}
	ada.until("the thread's row", func() bool {
		for _, r := range ada.rows {
			if r.ID == thread {
				return true
			}
		}
		return false
	})
	ada.s.Watch(lobby)

	// An edit.
	m := ada.post(lobby, "first draft")
	_, err := ada.s.EditMessage(m, "second draft", nil)
	if err != nil {
		t.Fatal(err)
	}
	ada.until("the edited snapshot", func() bool { return ada.byText(lobby, "second draft").ID == m.ID })

	// A move to the thread: the snapshot comes back in it, with
	// prev_room_id.
	m = ada.byText(lobby, "second draft")
	_, err = ada.s.MoveMessage(m, thread)
	if err != nil {
		t.Fatal(err)
	}
	ada.s.Watch(thread)
	var moved store.Message
	ada.until("the moved snapshot", func() bool { moved, _ = ada.message(thread, m.ID); return moved.ID != 0 && moved.RoomID == thread })
	var prev struct {
		Prev string `json:"prev_room_id"`
	}
	unmarshalT(t, moved.Raw, &prev)
	if prev.Prev != lobby {
		t.Fatalf("prev_room_id %q in %s, want %q", prev.Prev, moved.Raw, lobby)
	}

	// A delete: a tombstone.
	_, err = ada.s.DeleteMessage(moved)
	if err != nil {
		t.Fatal(err)
	}
	ada.until("the tombstone", func() bool { x, _ := ada.message(thread, m.ID); return x.Deleted })
	ada.noFailure()

	// Another user's message: the server refuses the edit.
	ada.s.AddMember(lobby, cy.you)
	cy.until("the room", func() bool {
		for _, r := range cy.rows {
			if r.ID == lobby {
				return true
			}
		}
		return false
	})
	cy.s.Watch(lobby)
	theirs := cy.post(lobby, "Cy's words")
	ada.s.Watch(lobby)
	var seen store.Message
	ada.until("Cy's message", func() bool { seen = ada.byText(lobby, "Cy's words"); return seen.ID == theirs.ID })
	kx, _ := ada.s.EditMessage(seen, "mine now", nil)
	e := ada.failed(kx)
	if e.Failure == nil || e.Failure.Cause != Rejected || e.Failure.Err == nil {
		t.Fatalf("edit of another's message: %+v", e)
	}
	t.Logf("aprond says: %s", e.Failure.Err.Message)

	cancel()
	<-adaDone
	<-cyDone
}

// reactions is the totals of message id in room's view, as users hold them:
// emoji by the user_ids that hold it.
func (x *svSession) reactions(room string, id store.LogID) map[string][]string {
	out := map[string][]string{}
	for _, r := range x.views[room].Rows {
		if r.Kind == store.RowMessage && r.Msg.ID == id {
			for _, re := range r.Reactions {
				out[re.Emoji] = re.UserIDs
			}
		}
	}
	return out
}

// TestIntegrationReactions is the hand check of slice M3.6a1 (it draws
// nothing), against aprond: a react, a change and a clear reach the server
// and come back as reactions records with my set, and a reaction to an
// unknown message ends rejected.
func TestIntegrationReactions(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	ada, adaDone := newSvSession(t, ctx, addr, "Ada")
	k, _ := ada.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Reactions")}})
	ada.until("the room", func() bool { return len(ada.sets) > 0 })
	lobby := ada.sets[0].Room
	if ada.sets[0].Key != k || ada.sets[0].Err != nil || lobby == "" {
		t.Fatalf("create ended %+v", ada.sets)
	}
	ada.s.Watch(lobby)
	m := ada.post(lobby, "ship it?")
	mine := func(want ...string) func() bool {
		return func() bool {
			got := ada.reactions(lobby, m.ID)
			n := 0
			for _, users := range got {
				for _, u := range users {
					if u == ada.you {
						n++
					}
				}
			}
			if n != len(want) {
				return false
			}
			for _, e := range want {
				if len(got[e]) == 0 {
					return false
				}
			}
			return true
		}
	}
	// A react, a change (remove 👍, add 👀) and a clear.
	if _, err := ada.s.React(m.ID, lobby, []string{"👍"}, nil); err != nil {
		t.Fatal(err)
	}
	ada.until("my 👍", mine("👍"))
	if _, err := ada.s.React(m.ID, lobby, []string{"👀"}, []string{"👍"}); err != nil {
		t.Fatal(err)
	}
	ada.until("my 👀 instead", mine("👀"))
	if _, err := ada.s.React(m.ID, lobby, nil, []string{"👀"}); err != nil {
		t.Fatal(err)
	}
	ada.until("my set cleared", mine())
	ada.noFailure()

	// An unknown message: the server refuses it.
	kx, err := ada.s.React(999999, "", []string{"👍"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e := ada.failed(kx)
	if e.Failure == nil || e.Failure.Cause != Rejected || e.Failure.Err == nil {
		t.Fatalf("reaction to an unknown message: %+v", e)
	}
	t.Logf("aprond says: %s", e.Failure.Err.Message)

	cancel()
	<-adaDone
}
