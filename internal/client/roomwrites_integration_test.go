//go:build integration

package client

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/proto"
)

// itSession is a session of TestIntegrationRoomWrites and what its events
// said so far.
type itSession struct {
	t        *testing.T
	ctx      context.Context
	s        *Session
	events   <-chan Event
	you      string
	rows     []RoomRow
	live     bool
	roomSets []RoomSetDone
	members  []MemberDone
}

func newItSession(t *testing.T, ctx context.Context, addr, name string) (*itSession, <-chan error) {
	t.Helper()
	s, err := New(Config{Address: addr, Name: name, Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	x := &itSession{t: t, ctx: ctx, s: s, events: readEvents(s)}
	x.until("a live connection", func() bool { return x.live && len(x.rows) > 0 && x.you != "" })
	return x, done
}

// until reads events until ok.
func (x *itSession) until(what string, ok func() bool) {
	x.t.Helper()
	for !ok() {
		select {
		case e := <-x.events:
			switch e := e.(type) {
			case SignedIn:
				x.you = e.You.UserID
			case RoomList:
				x.rows = e.Rooms
			case OutboxChanged:
				x.roomSets = append(x.roomSets, e.RoomSets...)
				x.members = append(x.members, e.Members...)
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

func (x *itSession) row(id string) (RoomRow, bool) {
	for _, r := range x.rows {
		if r.ID == id {
			return r, true
		}
	}
	return RoomRow{}, false
}

// roomSet waits for the create or change of key k to end.
func (x *itSession) roomSet(k uint64) RoomSetDone {
	x.t.Helper()
	var d RoomSetDone
	x.until("a room_set to end", func() bool {
		i := slices.IndexFunc(x.roomSets, func(d RoomSetDone) bool { return d.Key == k })
		if i >= 0 {
			d = x.roomSets[i]
		}
		return i >= 0
	})
	return d
}

func (x *itSession) member(k uint64) MemberDone {
	x.t.Helper()
	var d MemberDone
	x.until("an add or remove to end", func() bool {
		i := slices.IndexFunc(x.members, func(d MemberDone) bool { return d.Key == k })
		if i >= 0 {
			d = x.members[i]
		}
		return i >= 0
	})
	return d
}

// TestIntegrationRoomWrites is the hand check of slice M3.2a1 (it draws
// nothing new), against aprond: a created room and a private one join the
// session's RoomList, a rename and a description reach the room's record
// (seen by a member who is added), a cleared description goes, another
// user is added and removed, and a remove by someone who did not create
// the room ends with denied.
func TestIntegrationRoomWrites(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	// Maker is a member we only read from: it sees the room's record.
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	write := func(frame string) {
		t.Helper()
		if err := ws.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
			t.Fatal(err)
		}
	}
	// read returns the next frame for which pick finds something.
	read := func(pick func(f map[string]json.RawMessage) any) any {
		t.Helper()
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var f map[string]json.RawMessage
			if json.Unmarshal(b, &f) != nil {
				continue
			}
			if v := pick(f); v != nil {
				return v
			}
		}
	}
	write(`{"method":"auth","id":"a","params":{"scheme":"guest","name":"Maker"}}`)
	makerID := read(func(f map[string]json.RawMessage) any {
		var id string
		if string(f["id"]) != `"a"` {
			return nil
		}
		var r struct {
			You struct {
				UserID string `json:"user_id"`
			} `json:"you"`
		}
		if json.Unmarshal(f["result"], &r) != nil || r.You.UserID == "" {
			t.Fatalf("auth: %s", f["error"])
		}
		id = r.You.UserID
		return id
	}).(string)
	// record returns the next record of room in a room_update's joined or
	// updated, as a map.
	record := func(room, which string) map[string]any {
		return read(func(f map[string]json.RawMessage) any {
			var p map[string][]map[string]any
			if string(f["method"]) != `"room_update"` || json.Unmarshal(f["params"], &p) != nil {
				return nil
			}
			for _, r := range p[which] {
				if r["room_id"] == room {
					return r
				}
			}
			return nil
		}).(map[string]any)
	}

	ada, adaDone := newItSession(t, ctx, addr, "Ada")
	cy, cyDone := newItSession(t, ctx, addr, "Cy")

	// A created room, and a private one.
	kc, _ := ada.s.CreateRoom(NewRoom{RoomFields: RoomFields{Title: sp("Lobby of a1")}})
	d := ada.roomSet(kc)
	if d.Err != nil || !d.Create || d.Room == "" {
		t.Fatalf("create ended %+v", d)
	}
	lobby := d.Room
	ada.until("the room's row", func() bool { _, ok := ada.row(lobby); return ok })
	if r, _ := ada.row(lobby); r.Title != "Lobby of a1" || r.Private {
		t.Fatalf("row %+v", r)
	}
	kp, _ := ada.s.CreateRoom(NewRoom{Private: true, RoomFields: RoomFields{Title: sp("Secret of a1")}})
	d = ada.roomSet(kp)
	if d.Err != nil || d.Room == "" {
		t.Fatalf("private create ended %+v", d)
	}
	ada.until("the private room's row", func() bool { r, ok := ada.row(d.Room); return ok && r.Private })

	// A rename and a description reach the record: Maker, added, reads it.
	kr, _ := ada.s.UpdateRoom(lobby, RoomFields{Title: sp("Lounge of a1"), Description: sp("Chat here")})
	if d := ada.roomSet(kr); d.Err != nil || d.Holds || d.Room != lobby {
		t.Fatalf("update ended %+v", d)
	}
	ada.until("the new title", func() bool { r, _ := ada.row(lobby); return r.Title == "Lounge of a1" })
	// The same again holds: nothing is sent.
	kh, _ := ada.s.UpdateRoom(lobby, RoomFields{Title: sp("Lounge of a1")})
	if d := ada.roomSet(kh); d.Err != nil || !d.Holds {
		t.Fatalf("holding update ended %+v", d)
	}

	// Adding someone: Maker and Cy.
	ka, _ := ada.s.AddMember(lobby, makerID)
	if d := ada.member(ka); d.Err != nil || !d.Add || d.User != makerID || d.Room != lobby {
		t.Fatalf("add ended %+v", d)
	}
	rec := record(lobby, "joined")
	if rec["title"] != "Lounge of a1" || rec["description"] != "Chat here" {
		t.Fatalf("Maker's record %v", rec)
	}
	kc2, _ := ada.s.AddMember(lobby, cy.you)
	if d := ada.member(kc2); d.Err != nil {
		t.Fatalf("add Cy ended %+v", d)
	}
	cy.until("the lobby", func() bool { _, ok := cy.row(lobby); return ok })

	// A cleared description goes from the record.
	kd, _ := ada.s.UpdateRoom(lobby, RoomFields{Description: sp("")})
	if d := ada.roomSet(kd); d.Err != nil || d.Holds {
		t.Fatalf("clear ended %+v", d)
	}
	rec = record(lobby, "updated")
	if v, ok := rec["description"]; ok && v != "" {
		t.Fatalf("description after the clear: %v", rec)
	}

	// Cy did not create the room: removing Ada is denied. The creator
	// removes Maker.
	kx, _ := cy.s.RemoveMember(lobby, ada.you)
	d2 := cy.member(kx)
	if d2.Err == nil || d2.Err.Code != proto.CodeDenied {
		t.Fatalf("remove by a non-creator ended %+v", d2)
	}
	t.Logf("aprond says: %s", d2.Err.Message)
	kmr, _ := ada.s.RemoveMember(lobby, makerID)
	if d := ada.member(kmr); d.Err != nil || d.Add {
		t.Fatalf("remove ended %+v", d)
	}

	cancel()
	<-adaDone
	<-cyDone
}
