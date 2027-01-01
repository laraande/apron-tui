//go:build integration

package client

import (
	"context"
	"slices"
	"testing"
	"time"
)

// Slice M4.4a4 against aprond: two people in a joined room, both online, one
// of whom chooses invisible and is told as offline with a seen (§4.5.1).
func TestIntegrationMemberList(t *testing.T) {
	// A closed connection can't give offline here: a guest of aprond is
	// retired when its last connection closes, and the account of
	// --admin-token-file is a bot, whose own connection inside aprond stays
	// open, so it never goes offline.
	addr, _ := startAprondWith(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	type person struct {
		s      *Session
		events <-chan Event
		done   chan error
		list   MemberList
		live   bool
		made   string
	}
	join := func(name string) *person {
		s, err := New(Config{Address: addr, Name: name, Agent: "apron-tui/test"})
		if err != nil {
			t.Fatal(err)
		}
		p := &person{s: s, done: make(chan error, 1)}
		go func() { p.done <- s.Run(ctx) }()
		p.events = readEvents(s)
		return p
	}
	until := func(p *person, what string, ok func() bool) {
		t.Helper()
		for !ok() {
			select {
			case e := <-p.events:
				switch e := e.(type) {
				case MemberList:
					p.list = e
				case OutboxChanged:
					for _, d := range e.RoomSets {
						if d.Err != nil {
							t.Fatalf("create: %+v", d.Err)
						}
						p.made = d.Room
					}
				case StateChanged:
					p.live = e.State == Live
					if e.State == Closed || e.State == SignedOut {
						t.Fatalf("%v: %s", e.State, e.Reason)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timed out: %s; the list is %+v", what, p.list)
			}
		}
	}
	other := func(p *person) (ListedMember, bool) {
		for _, x := range p.list.People {
			if !x.You {
				return x, true
			}
		}
		return ListedMember{}, false
	}
	maker := join("Maker")
	until(maker, "a live connection", func() bool { return maker.live })
	if _, err := maker.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Both of a4")}}); err != nil {
		t.Fatal(err)
	}
	until(maker, "the room made", func() bool { return maker.made != "" })

	watcher := join("Watcher")
	until(watcher, "a live connection", func() bool { return watcher.live })
	if _, err := watcher.s.JoinRoom(maker.made); err != nil {
		t.Fatal(err)
	}
	watcher.s.ShowMembers(maker.made)
	until(watcher, "the two of the room, online", func() bool {
		x, ok := other(watcher)
		return ok && watcher.list.Source == MembersListed && watcher.list.Held == 2 && watcher.list.Total == 2 &&
			x.Status == StatusOnline && x.Group == MembersHere && !slices.ContainsFunc(watcher.list.People, func(p ListedMember) bool { return p.Status != StatusOnline })
	})

	before := time.Now().Add(-time.Minute)
	if !maker.s.SetStatus(StatusInvisible) {
		t.Fatal("not queued")
	}
	until(watcher, "the maker offline", func() bool {
		x, ok := other(watcher)
		return ok && x.Status == statusOffline && x.Group == MembersOffline
	})
	if x, _ := other(watcher); x.Seen.Before(before) {
		t.Errorf("seen %v", x.Seen)
	}
	cancel()
	<-maker.done
	<-watcher.done
}

// Slice M4.4a5 against aprond: the people of a room not joined, with a
// status, and the reason for a room it does not know.
func TestIntegrationMembersAsked(t *testing.T) {
	addr, _ := startAprondWith(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	type person struct {
		s      *Session
		events <-chan Event
		done   chan error
		list   MemberList
		live   bool
		made   string
	}
	join := func(name string) *person {
		s, err := New(Config{Address: addr, Name: name, Agent: "apron-tui/test"})
		if err != nil {
			t.Fatal(err)
		}
		p := &person{s: s, done: make(chan error, 1)}
		go func() { p.done <- s.Run(ctx) }()
		p.events = readEvents(s)
		return p
	}
	until := func(p *person, what string, ok func() bool) {
		t.Helper()
		for !ok() {
			select {
			case e := <-p.events:
				switch e := e.(type) {
				case MemberList:
					p.list = e
				case OutboxChanged:
					for _, d := range e.RoomSets {
						if d.Err != nil {
							t.Fatalf("create: %+v", d.Err)
						}
						p.made = d.Room
					}
				case StateChanged:
					p.live = e.State == Live
					if e.State == Closed || e.State == SignedOut {
						t.Fatalf("%v: %s", e.State, e.Reason)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timed out: %s; the list is %+v", what, p.list)
			}
		}
	}
	maker := join("Maker")
	until(maker, "a live connection", func() bool { return maker.live })
	if _, err := maker.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Asked of a5")}}); err != nil {
		t.Fatal(err)
	}
	until(maker, "the room made", func() bool { return maker.made != "" })

	watcher := join("Watcher")
	until(watcher, "a live connection", func() bool { return watcher.live })
	watcher.s.ShowMembers(maker.made)
	until(watcher, "the people of the room", func() bool {
		return watcher.list.RoomID == maker.made && watcher.list.Source == MembersAsked && !watcher.list.Asking
	})
	if l := watcher.list; l.Held != 1 || l.Total != 1 || l.Failed != MembersOK || l.People[0].You ||
		l.People[0].Status != StatusOnline || l.People[0].Group != MembersHere || l.People[0].Name != "Maker" {
		t.Errorf("the list is %+v", l)
	}
	watcher.s.ShowMembers("no-such-room-of-a5")
	until(watcher, "a reason", func() bool {
		return watcher.list.RoomID == "no-such-room-of-a5" && watcher.list.Failed != MembersOK
	})
	t.Logf("reason %d, error %+v", watcher.list.Failed, watcher.list.Err)
	cancel()
	<-maker.done
	<-watcher.done
}
