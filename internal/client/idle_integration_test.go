//go:build integration

package client

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// statusOf waits for the watcher to be sent user's shown status want.
func (p *wsPeer) statusOf(user, want string) {
	p.t.Helper()
	for {
		select {
		case b, ok := <-p.in:
			if !ok {
				p.t.Fatalf("closed before %s was shown %s", user, want)
			}
			var f struct {
				Method string `json:"method"`
				Params struct {
					New struct {
						UserID string  `json:"user_id"`
						Status *string `json:"status"`
					} `json:"new"`
				} `json:"params"`
			}
			if json.Unmarshal(b, &f) != nil || f.Method != "user" || f.Params.New.UserID != user || f.Params.New.Status == nil {
				continue
			}
			if *f.Params.New.Status == want {
				return
			}
		case <-p.ctx.Done():
			p.t.Fatalf("timed out: %s was not shown %s", user, want)
		}
	}
}

// TestIntegrationIdle is slice M3.9a against aprond: another user in the
// room is sent your status idle after a report, online after the next
// input, and idle again after a reconnect while idle (§4.5.3, B1, B3).
func TestIntegrationIdle(t *testing.T) {
	// An email account: the admin token's is held attended by aprond's own
	// extension, and a guest has no token to reconnect with.
	direct, alog := startAprondWith(t, "--email.enable", "--email.sender", "log")
	token := emailToken(t, direct, alog)
	addr, proxy := startProxy(t, direct)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	watcher := dialPeer(t, ctx, direct)
	watcher.call("a", "auth", `{"scheme":"guest","name":"Watcher"}`)
	x, _ := newReader(t, ctx, addr, token)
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
	go func() {
		for range x.s.Events() {
		}
	}()
	watcher.statusOf(you, "online")

	since := time.Now().Add(-5 * time.Minute)
	x.s.SetIdle(since, true, false)
	watcher.statusOf(you, "idle")

	x.s.SetIdle(time.Now(), false, false)
	watcher.statusOf(you, "online")

	x.s.SetIdle(since, true, false)
	watcher.statusOf(you, "idle")
	proxy.cut()
	watcher.statusOf(you, "offline")
	watcher.statusOf(you, "idle")
}
