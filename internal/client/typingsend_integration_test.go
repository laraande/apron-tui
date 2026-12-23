//go:build integration

package client

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// typingOf waits for the next typing notification of user and checks its
// room and seconds.
func (p *wsPeer) typingOf(user, room string, seconds float64) {
	p.t.Helper()
	for {
		select {
		case b, ok := <-p.in:
			if !ok {
				p.t.Fatalf("closed before %s typed %v", user, seconds)
			}
			var f struct {
				Method string `json:"method"`
				Params struct {
					RoomID string   `json:"room_id"`
					Typing *float64 `json:"typing"`
					From   struct {
						UserID string `json:"user_id"`
					} `json:"from"`
				} `json:"params"`
			}
			if json.Unmarshal(b, &f) != nil || f.Method != "activity" || f.Params.From.UserID != user || f.Params.Typing == nil {
				continue
			}
			if f.Params.RoomID != room || *f.Params.Typing != seconds {
				p.t.Fatalf("typing %v in %q, want %v in %q", *f.Params.Typing, f.Params.RoomID, seconds, room)
			}
			return
		case <-p.ctx.Done():
			p.t.Fatalf("timed out: %s typing %v", user, seconds)
		}
	}
}

// TestIntegrationTypingSent is slice M3.9b2 against aprond (§4.6): another
// user's connection gets typing 15 (typingFor) when a draft starts, and 0 at
// a clear and at a room switch.
func TestIntegrationTypingSent(t *testing.T) {
	// aprond gives a guest no token: the session is the admin's.
	tokenFile := filepath.Join(t.TempDir(), "token")
	direct, _ := startAprondWith(t, "--admin-token-file="+tokenFile)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	watcher := dialPeer(t, ctx, direct)
	watcher.call("a", "auth", `{"scheme":"guest","name":"Watcher"}`)
	var rooms struct {
		Joined []struct {
			RoomID string `json:"room_id"`
		} `json:"joined"`
	}
	if err := json.Unmarshal(watcher.call("l", "room_list", `{}`), &rooms); err != nil || len(rooms.Joined) == 0 {
		t.Fatalf("no joined room: %v", err)
	}
	room := rooms.Joined[0].RoomID

	// The session's user joins a second room of the watcher's by itself.
	var second struct {
		RoomID string `json:"room_id"`
	}
	if err := json.Unmarshal(watcher.call("s", "room_set", `{"title":"Second"}`), &second); err != nil || second.RoomID == "" {
		t.Fatalf("room_set: %v, %+v", err, second)
	}

	x, _ := newReader(t, ctx, direct, strings.TrimSpace(string(raw)))
	x.s.Watch(room)
	var you string
	for you == "" {
		select {
		case e := <-x.s.Events():
			if in, ok := e.(SignedIn); ok {
				you = in.You.UserID
			}
		case <-ctx.Done():
			t.Fatal("no sign-in")
		}
	}
	x.until(room, "the first recovery", func(Unread) bool { return true })
	if _, err := x.s.JoinRoom(second.RoomID); err != nil {
		t.Fatal(err)
	}
	x.until(second.RoomID, "the join", func(Unread) bool { return true })
	go func() {
		for range x.s.Events() {
		}
	}()

	x.s.SetTyping(room)
	watcher.typingOf(you, room, typingFor)
	x.s.SetTyping("") // the draft is cleared
	watcher.typingOf(you, room, 0)
	x.s.SetTyping(room)
	watcher.typingOf(you, room, typingFor)
	// Another room is current, and its draft changes.
	x.s.SetTyping("")
	x.s.SetTyping(second.RoomID)
	watcher.typingOf(you, room, 0)
	watcher.typingOf(you, second.RoomID, typingFor)
}
