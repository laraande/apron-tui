//go:build integration

package client

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestIntegrationAskRooms is checklist item C21 of slice M3.10e against
// aprond: a thread Bo makes is not joined by Ada, whose ask for its ID gives
// its title and room; Bo renames it, and Ada is told the new title; an
// unknown ID gives nothing.
func TestIntegrationAskRooms(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	ada, adaDone := newItSession(t, ctx, addr, "Ada")
	bo, boDone := newItSession(t, ctx, addr, "Bo")

	k, err := bo.s.CreateRoom(NewRoom{Parent: "general", RoomFields: RoomFields{Title: sp("Deploy Friday")}})
	if err != nil {
		t.Fatal(err)
	}
	d := bo.roomSet(k)
	if d.Err != nil || d.Room == "" {
		t.Fatalf("create ended %+v", d)
	}
	thread := d.Room
	bo.until("the thread's row", func() bool { _, ok := bo.row(thread); return ok })

	// told reads Ada's events until one passes ok; no other room may teach.
	told := func(what string, ok func(RoomsNamed) bool) RoomsNamed {
		t.Helper()
		for {
			select {
			case e := <-ada.s.Events():
				if rl, is := e.(RoomList); is {
					ada.rows = rl.Rooms // for ada.row below
				}
				n, is := e.(RoomsNamed)
				if !is {
					continue
				}
				if n.Teach && (len(n.Rooms) != 1 || n.Rooms[0].ID != thread) {
					t.Fatalf("an ask taught %+v", n)
				}
				if ok(n) {
					return n
				}
			case <-ctx.Done():
				t.Fatalf("timed out: %s", what)
			}
		}
	}
	ada.s.AskRooms([]string{"nope", thread})
	n := told("the answer", func(n RoomsNamed) bool { return n.Teach })
	if n.Rooms[0].Title != "Deploy Friday" || n.Rooms[0].Parent != "general" {
		t.Fatalf("answer %+v", n)
	}
	if _, ok := ada.row(thread); ok {
		t.Fatal("the ask joined the thread")
	}

	if _, err := bo.s.UpdateRoom(thread, RoomFields{Title: sp("Deploy Monday")}); err != nil {
		t.Fatal(err)
	}
	told("the rename", func(n RoomsNamed) bool {
		return !n.Teach && slices.ContainsFunc(n.Rooms, func(r NamedRoom) bool { return r.ID == thread && r.Title == "Deploy Monday" })
	})

	cancel()
	<-adaDone
	<-boDone
}
