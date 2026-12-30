//go:build integration

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"

	"github.com/coder/websocket"

	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
)

// deafConn, once deaf, closes itself at its next read: what the server
// sent after that is lost.
type deafConn struct {
	net.Conn
	deaf atomic.Bool
}

func (c *deafConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if c.deaf.Load() {
		c.Conn.Close()
		return 0, net.ErrClosed
	}
	return n, err
}

// The outbox against aprond (M2.3b1 hand check): posts go in order and
// leave the outbox when their result comes; a post to a room that does
// not exist fails and keeps its text; a post whose result is lost with the
// connection is sent again with the same id after the reconnect, as the
// same user, and is posted once (N4: aprond deduplicates).
func TestIntegrationOutbox(t *testing.T) {
	// Email sign-in, with the code in aprond's log: an account whose token
	// signs the reconnect in as the same user (a guest is a new user on
	// each connection here).
	addr, alog := startAprondWith(t, "--email.enable", "--email.sender", "log", "--messages-per-minute", "100000")
	tok := emailToken(t, addr, alog)
	var mu sync.Mutex
	var lostOnce bool
	var cur *deafConn
	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		c, err := (&net.Dialer{}).DialContext(ctx, network, a)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		cur = &deafConn{Conn: c}
		return cur, nil
	}
	// The post "lost result" is written, and nothing comes back after it.
	var lostIDs []string // the request ids of each write of "lost result"
	frames := func(dir string, f []byte) {
		if dir == "send" && bytes.Contains(f, []byte(`"lost result"`)) && bytes.Contains(f, []byte(`"message"`)) {
			var fr struct {
				ID string `json:"id"`
			}
			json.Unmarshal(f, &fr)
			mu.Lock()
			lostIDs = append(lostIDs, fr.ID)
			if !lostOnce {
				lostOnce = true
				cur.deaf.Store(true)
			}
			mu.Unlock()
		}
	}
	s, err := New(Config{Address: addr, Agent: "apron-tui/test", DialContext: dial, Frames: frames, Credentials: auth.Ephemeral(addr, auth.Account{Scheme: "token", Token: tok})})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)

	var room, me string
	var ob []OutboxEntry
	posted := map[string]map[string]bool{} // text -> message_ids
	var order []string
	confirmed := map[string]Confirmed{}
	until := func(what string, cond func() bool) {
		t.Helper()
		for !cond() {
			select {
			case e := <-events:
				switch e := e.(type) {
				case SignedIn:
					t.Logf("signed in as %s (previous %q)", e.You.UserID, e.Previous)
					me = e.You.UserID
				case RoomsListed:
					if room == "" && len(e.Joined) > 0 {
						room = e.Joined[0].ID
					}
				case StateChanged:
					t.Logf("state %v %s", e.State, e.Reason)
					if e.State == SignedOut {
						t.Fatalf("signed out: %s", e.Reason)
					}
				case OutboxChanged:
					ob = e.Entries
					for _, d := range e.Confirmed {
						t.Logf("  confirmed %q message_id=%s resent=%v", d.Post.Text, d.MessageID, d.Resent)
						confirmed[d.Post.Text] = d
					}
					for _, x := range ob {
						t.Logf("  outbox %d %q %v noreply=%v fail=%+v", x.Key, x.Post.Text, x.State, x.NoReply, x.Failure)
					}
				case MessageApplied:
					if e.Message.From.UserID != me || e.Message.Body == nil {
						break
					}
					txt, _ := e.Message.Body.Text.Get()
					if posted[txt] == nil {
						posted[txt] = map[string]bool{}
					}
					if !posted[txt][e.Message.MessageID] {
						order = append(order, txt)
					}
					posted[txt][e.Message.MessageID] = true
				}
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v; outbox %+v", what, ctx.Err(), ob)
			}
		}
	}
	until("a room", func() bool { return room != "" })

	// Two posts in a row: in order, and both leave the outbox.
	for _, txt := range []string{"first", "second"} {
		if _, err := s.Send(Post{RoomID: room, Text: txt}); err != nil {
			t.Fatal(err)
		}
	}
	until("two posts", func() bool { return len(posted["second"]) == 1 && len(ob) == 0 })
	if strings.Join(order, ",") != "first,second" {
		t.Errorf("order %v", order)
	}

	// A room that does not exist: failed, with its text and the server's
	// code; DiscardSend takes it out.
	k, _ := s.Send(Post{RoomID: "no-such-room", Text: "nowhere"})
	until("a failure", func() bool { return len(ob) == 1 && ob[0].State == Failed })
	t.Logf("rejected: %+v", ob[0].Failure.Err)
	if ob[0].Post.Text != "nowhere" || ob[0].Failure.Cause != Rejected {
		t.Errorf("failed entry %+v", ob[0])
	}
	s.DiscardSend(k)
	until("the discard", func() bool { return len(ob) == 0 })

	// A lost result: the connection is lost right after the write. The
	// post is unconfirmed, sent again with the same id after the
	// reconnect as the same user, and posted once.
	first := me
	if _, err := s.Send(Post{RoomID: room, Text: "lost result"}); err != nil {
		t.Fatal(err)
	}
	until("unconfirmed", func() bool { return len(ob) == 1 && ob[0].State == Unconfirmed })
	until("the resend's result", func() bool { return len(ob) == 0 })
	if me != first {
		t.Fatalf("signed in again as %s, was %s", me, first)
	}
	// The recovery or the resend's broadcast shows it; give a duplicate
	// time to show too.
	if _, err := s.Send(Post{RoomID: room, Text: "after"}); err != nil {
		t.Fatal(err)
	}
	until("after", func() bool { return len(posted["after"]) == 1 && len(ob) == 0 })
	if n := len(posted["lost result"]); n != 1 {
		t.Errorf("lost result posted %d times, want once", n)
	}
	// N115: the deduplicated result names the message that was posted.
	if d := confirmed["lost result"]; !d.Resent || !posted["lost result"][d.MessageID] {
		t.Errorf("lost result confirmed %+v, posted %v", d, posted["lost result"])
	}
	mu.Lock()
	if len(lostIDs) != 2 || lostIDs[0] != lostIDs[1] {
		t.Errorf("writes of the lost post: ids %v, want two equal", lostIDs)
	}
	mu.Unlock()
	t.Logf("order %v", order)
	cancel()
	<-done
}

// emailToken signs in by email on a raw WebSocket and returns the session
// token (the code is in aprond's log, as handcheck.conf's code-match).
func emailToken(t *testing.T, addr string, alog *aprondLog) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	call := func(id, params string) map[string]json.RawMessage {
		t.Helper()
		if err := ws.Write(ctx, websocket.MessageText, []byte(`{"method":"auth","id":"`+id+`","params":`+params+`}`)); err != nil {
			t.Fatal(err)
		}
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var f map[string]json.RawMessage
			json.Unmarshal(b, &f)
			if string(f["id"]) == `"`+id+`"` {
				if f["error"] != nil {
					t.Fatalf("auth %s: %s", id, f["error"])
				}
				return f
			}
		}
	}
	call("e1", `{"scheme":"email","email":"outbox@example.com"}`)
	re := regexp.MustCompile(`email sign-in code.*\bcode=(\S+)`)
	var code string
	for code == "" {
		if m := re.FindStringSubmatch(alog.String()); m != nil {
			code = strings.Trim(m[1], `"`)
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("no sign-in code in aprond's log")
		case <-time.After(50 * time.Millisecond):
		}
	}
	f := call("e2", `{"scheme":"email","token":"`+code+`"}`)
	var res struct {
		Token string `json:"token"`
	}
	json.Unmarshal(f["result"], &res)
	if res.Token == "" {
		t.Fatalf("no token: %s", f["result"])
	}
	return res.Token
}
