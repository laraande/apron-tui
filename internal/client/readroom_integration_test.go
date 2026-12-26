//go:build integration

package client

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/store"
)

// TestIntegrationReadRoom is slice M3.10h against aprond: Ada reads Bo's
// room and a thread of it without joining either. She is in no member
// list and gets nothing live; reading again shows Bo's new post; joining
// recovers what Bo posted between; a room that does not exist is refused.
func TestIntegrationReadRoom(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	n := 0
	call := func(method, params string) json.RawMessage {
		t.Helper()
		n++
		id := "c" + string(rune('a'+n))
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
	makeRoom := func(params string) string {
		t.Helper()
		var made struct {
			RoomID string `json:"room_id"`
		}
		if err := json.Unmarshal(call("room_set", params), &made); err != nil || made.RoomID == "" {
			t.Fatalf("room_set: %v, %+v", err, made)
		}
		return made.RoomID
	}
	post := func(room, text string) {
		t.Helper()
		call("message", `{"room_id":"`+room+`","body":{"text":"`+text+`"}}`)
	}
	call("auth", `{"scheme":"guest","name":"Bo"}`)
	room := makeRoom(`{"title":"Room of h"}`)
	thread := makeRoom(`{"parent_room_id":"` + room + `","title":"Thread of h"}`)
	post(room, "one")
	post(thread, "in the thread")

	s, err := New(Config{Address: addr, Name: "Ada", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)
	defer func() { cancel(); <-done }()

	var view RoomView
	var read RoomReading
	var live []string // the rooms of live messages
	var you string
	until := func(what string, ok func() bool) {
		t.Helper()
		for !ok() {
			select {
			case e := <-events:
				switch e := e.(type) {
				case RoomView:
					view = e
				case RoomReading:
					read = e
				case SignedIn:
					you = e.You.UserID
				case StateChanged:
					if e.State == Closed || e.State == SignedOut {
						t.Fatalf("%v: %s", e.State, e.Reason)
					}
				}
			case <-ctx.Done():
				t.Fatalf("timed out: %s", what)
			}
		}
	}
	// texts is the message texts of the room's view.
	texts := func(id string) (out []string) {
		if view.RoomID != id {
			return nil
		}
		for _, r := range view.Rows {
			if r.Kind != store.RowMessage {
				continue
			}
			var m struct {
				Body struct {
					Text string `json:"text"`
				} `json:"body"`
			}
			if err := json.Unmarshal(r.Msg.Raw, &m); err != nil {
				t.Fatal(err)
			}
			out = append(out, m.Body.Text)
		}
		return out
	}
	open := func(id string, want ...string) {
		t.Helper()
		read = RoomReading{}
		s.Watch(id)
		if !s.ReadRoom(id) {
			t.Fatal("ask refused")
		}
		until("reading "+id, func() bool {
			return read.RoomID == id && read.State == ReadUpToDate && slices.Equal(texts(id), want)
		})
	}
	open(room, "one")
	open(thread, "in the thread")
	open(room, "one")

	var listed struct {
		Joined []struct {
			RoomID  string `json:"room_id"`
			Members []struct {
				UserID string `json:"user_id"`
				Name   string `json:"name"`
			} `json:"members"`
		} `json:"joined"`
	}
	if err := json.Unmarshal(call("room_list", `{"members":true}`), &listed); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range listed.Joined {
		if r.RoomID != room && r.RoomID != thread {
			continue // the server's own rooms
		}
		seen++
		for _, m := range r.Members {
			if m.Name == "Ada" || (you != "" && m.UserID == you) {
				t.Errorf("Ada is a member of %s", r.RoomID)
			}
		}
	}

	if seen != 2 {
		t.Fatalf("Bo's list holds %d of the two rooms", seen)
	}

	// Nothing live: a post reaches her only when she reads again.
	post(room, "two")
	time.Sleep(time.Second)
	for drained := false; !drained; {
		select {
		case e := <-events:
			if m, ok := e.(MessageApplied); ok && m.Message.RoomID == room {
				live = append(live, m.Message.RoomID)
			}
			if v, ok := e.(RoomView); ok {
				view = v
			}
		default:
			drained = true
		}
	}
	if len(live) != 0 || !slices.Equal(texts(room), []string{"one"}) {
		t.Fatalf("live %v, view %v", live, texts(room))
	}
	open(room, "one", "two")

	post(room, "three")
	if _, err := s.JoinRoom(room); err != nil {
		t.Fatal(err)
	}
	until("the join's recovery", func() bool { return slices.Equal(texts(room), []string{"one", "two", "three"}) })

	// A room that does not exist.
	read = RoomReading{}
	s.Watch("no-such-room")
	s.ReadRoom("no-such-room")
	until("the refusal", func() bool { return read.RoomID == "no-such-room" && read.State == ReadFailed })
	t.Logf("aprond says: %q (%s)", read.Message, read.Reason)
}
