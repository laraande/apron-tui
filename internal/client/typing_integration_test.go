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

// TestIntegrationTyping is slice M3.9b1 against aprond (§4.6, P-n6):
// another user's typing reaches the session, their stop and their message
// end it, and your own from a second connection doesn't show.
func TestIntegrationTyping(t *testing.T) {
	// aprond gives a guest no token: the account is its admin's, whose
	// token it writes to a file.
	tokenFile := filepath.Join(t.TempDir(), "token")
	direct, _ := startAprondWith(t, "--admin-token-file="+tokenFile)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(raw))
	other := dialPeer(t, ctx, direct)
	other.call("a", "auth", `{"scheme":"token","token":"`+token+`"}`)
	var rooms struct {
		Joined []struct {
			RoomID string `json:"room_id"`
		} `json:"joined"`
	}
	if err := json.Unmarshal(other.call("l", "room_list", `{}`), &rooms); err != nil || len(rooms.Joined) == 0 {
		t.Fatalf("no joined room: %v", err)
	}
	room := rooms.Joined[0].RoomID

	x, _ := newReader(t, ctx, direct, token)
	x.s.Watch(room)
	x.until(room, "the first recovery", func(Unread) bool { return true })

	bob := dialPeer(t, ctx, direct)
	var me struct {
		You struct {
			UserID string `json:"user_id"`
		} `json:"you"`
	}
	if err := json.Unmarshal(bob.call("a", "auth", `{"scheme":"guest","name":"Bob"}`), &me); err != nil || me.You.UserID == "" {
		t.Fatalf("auth: %v", err)
	}
	typing := func(p *wsPeer, seconds string) {
		p.write(`{"method":"activity","params":{"room_id":"` + room + `","typing":` + seconds + `}}`)
	}
	// want waits for the next Typing with somebody, or with nobody, and
	// checks that it names only bob.
	want := func(what string, some bool) {
		t.Helper()
		for {
			select {
			case e := <-x.s.Events():
				ty, ok := e.(Typing)
				if !ok {
					continue
				}
				if len(ty.Who) == 0 && some {
					continue // the watch's
				}
				if some && (len(ty.Who) != 1 || ty.Who[0] != (Typist{UserID: me.You.UserID, Name: "Bob"})) || !some && len(ty.Who) != 0 {
					t.Fatalf("%s: %+v", what, ty)
				}
				return
			case <-ctx.Done():
				t.Fatalf("timed out: %s", what)
			}
		}
	}

	typing(other, "30") // your own, first: it would name you before bob
	typing(bob, "30")
	want("bob types", true)
	typing(bob, "0")
	want("bob stops", false)
	typing(bob, "30")
	want("bob types again", true)
	bob.call("m", "message", `{"room_id":"`+room+`","body":{"text":"here"}}`)
	want("bob's message", false)
}
