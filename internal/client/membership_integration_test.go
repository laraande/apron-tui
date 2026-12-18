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

// TestIntegrationJoinLeave is the hand check of slice M3.1d1 (it draws
// nothing new): against aprond, a room another user made is in the
// snapshot with its member count; joining it adds its RoomList row and
// takes it out of the snapshot; leaving removes the row; joining an
// unknown room_id ends with invalid_params.
func TestIntegrationJoinLeave(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	// Another guest makes a room with room_set (§4.2.4), and stays in it.
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	call := func(id, method, params string) json.RawMessage {
		t.Helper()
		if err := ws.Write(ctx, websocket.MessageText, []byte(`{"method":"`+method+`","id":"`+id+`","params":`+params+`}`)); err != nil {
			t.Fatal(err)
		}
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var f struct {
				ID     string          `json:"id"`
				Result json.RawMessage `json:"result"`
				Error  json.RawMessage `json:"error"`
			}
			if json.Unmarshal(b, &f) != nil || f.ID != id {
				continue
			}
			if f.Error != nil {
				t.Fatalf("%s: %s", method, f.Error)
			}
			return f.Result
		}
	}
	call("a", "auth", `{"scheme":"guest","name":"Maker"}`)
	var made struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(call("r", "room_set", `{"title":"Lobby of d1"}`), &made); err != nil || made.RoomID == "" {
		t.Fatalf("room_set: %v, %+v", err, made)
	}

	s, err := New(Config{Address: addr, Name: "Joiner", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	var rows []RoomRow
	var snap NotJoined
	var ends []MembershipDone
	live := false
	// until reads events until ok.
	until := func(what string, ok func() bool) {
		t.Helper()
		for !ok() {
			select {
			case e := <-s.Events():
				switch e := e.(type) {
				case RoomList:
					rows = e.Rooms
				case NotJoined:
					snap = e
				case OutboxChanged:
					ends = append(ends, e.Memberships...)
				case StateChanged:
					live = e.State == Live
					if e.State == Closed || e.State == SignedOut {
						t.Fatalf("%v: %s", e.State, e.Reason)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timed out: %s", what)
			}
		}
	}
	hasRow := func() bool {
		return slices.ContainsFunc(rows, func(r RoomRow) bool { return r.ID == made.RoomID })
	}
	inSnap := func() (NotJoinedRoom, bool) {
		for _, r := range snap.Rooms {
			if r.ID == made.RoomID {
				return r, true
			}
		}
		return NotJoinedRoom{}, false
	}
	until("a live connection", func() bool { return live && len(rows) > 0 })
	if hasRow() {
		t.Fatal("the room is joined already")
	}
	s.AskNotJoined()
	until("the snapshot", func() bool { _, ok := inSnap(); return ok && !snap.Waiting })
	if r, _ := inSnap(); r.Title != "Lobby of d1" || r.Members < 1 {
		t.Fatalf("snapshot room %+v", r)
	}

	if _, err := s.JoinRoom(made.RoomID); err != nil {
		t.Fatal(err)
	}
	until("the join", func() bool { _, ok := inSnap(); return hasRow() && !ok && len(ends) == 1 })
	if ends[0].Err != nil || !ends[0].Join || ends[0].Room != made.RoomID {
		t.Fatalf("join ended %+v", ends[0])
	}

	if _, err := s.LeaveRoom(made.RoomID); err != nil {
		t.Fatal(err)
	}
	until("the leave", func() bool { return !hasRow() && len(ends) == 2 })
	if ends[1].Err != nil || ends[1].Join {
		t.Fatalf("leave ended %+v", ends[1])
	}

	if _, err := s.JoinRoom("no-such-room"); err != nil {
		t.Fatal(err)
	}
	until("the failed join", func() bool { return len(ends) == 3 })
	if e := ends[2].Err; e == nil || e.Code != proto.CodeInvalidParams {
		t.Fatalf("unknown room ended %+v", ends[2])
	} else {
		t.Logf("aprond says: %s", e.Message)
	}
	cancel()
	<-done
}
