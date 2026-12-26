//go:build integration

package client

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/store"
)

// wsPeer is a raw connection to aprond: another client, of the same
// account or another.
type wsPeer struct {
	t   *testing.T
	ctx context.Context
	ws  *websocket.Conn
	mu  sync.Mutex
	got []string
	in  chan []byte
}

func dialPeer(t *testing.T, ctx context.Context, addr string) *wsPeer {
	t.Helper()
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	ws.SetReadLimit(1 << 24)
	p := &wsPeer{t: t, ctx: ctx, ws: ws, in: make(chan []byte, 1024)}
	go func() {
		for {
			_, b, err := ws.Read(ctx)
			if err != nil {
				close(p.in)
				return
			}
			if strings.Contains(string(b), `"activity"`) {
				p.mu.Lock()
				p.got = append(p.got, string(b))
				p.mu.Unlock()
			}
			select {
			case p.in <- b:
			default:
			}
		}
	}()
	return p
}

func (p *wsPeer) write(s string) {
	p.t.Helper()
	if err := p.ws.Write(p.ctx, websocket.MessageText, []byte(s)); err != nil {
		p.t.Fatal(err)
	}
}

// call sends a request and returns its result.
func (p *wsPeer) call(id, method, params string) json.RawMessage {
	p.t.Helper()
	p.write(`{"method":"` + method + `","id":"` + id + `","params":` + params + `}`)
	for b := range p.in {
		var f struct {
			ID     string          `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(b, &f) != nil || f.ID != id {
			continue
		}
		if f.Error != nil {
			p.t.Fatalf("%s: %s", method, f.Error)
		}
		return f.Result
	}
	p.t.Fatalf("no result for %s", method)
	return nil
}

// cutProxy forwards to addr's host; cut drops its connections.
type cutProxy struct {
	mu    sync.Mutex
	conns []net.Conn
}

func (p *cutProxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.Close()
	}
	p.conns = nil
}

func startProxy(t *testing.T, addr string) (string, *cutProxy) {
	t.Helper()
	host := strings.TrimSuffix(strings.TrimPrefix(addr, "ws://"), "/ws")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &cutProxy{}
	t.Cleanup(func() { l.Close(); p.cut() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", host)
			if err != nil {
				in.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, in, out)
			p.mu.Unlock()
			pipe := func(dst, src net.Conn) {
				defer dst.Close()
				buf := make([]byte, 32<<10)
				for {
					n, err := src.Read(buf)
					if n > 0 {
						if _, werr := dst.Write(buf[:n]); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}
			go pipe(out, in)
			go pipe(in, out)
		}
	}()
	return "ws://" + l.Addr().String() + "/ws", p
}

// readerSession is apron-tui signed in with token; nothing is saved.
type readerSession struct {
	t      *testing.T
	ctx    context.Context
	s      *Session
	events <-chan Event
	last   map[string]Unread
}

func newReader(t *testing.T, ctx context.Context, addr, token string) (*readerSession, context.CancelFunc) {
	t.Helper()
	s, err := New(Config{Address: addr, Agent: "apron-tui/test",
		Credentials: auth.Ephemeral(addr, auth.Account{Scheme: "token", Token: token})})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return &readerSession{t: t, ctx: ctx, s: s, events: readEvents(s), last: map[string]Unread{}}, cancel
}

// until waits for room's Unread to hold ok.
func (x *readerSession) until(room, what string, ok func(Unread) bool) {
	x.t.Helper()
	for {
		if u, seen := x.last[room]; seen && ok(u) {
			return
		}
		select {
		case e := <-x.events:
			if u, is := e.(Unread); is {
				x.last[u.RoomID] = u
			}
		case <-x.ctx.Done():
			x.t.Fatalf("timed out: %s: %+v", what, x.last[room])
		}
	}
}

// TestIntegrationReadCursor is the check of slice M3.8a1 against aprond
// (N14): a second connection of one account sends a cursor, and apron-tui
// takes it live, after a reconnect, and in a new session with nothing
// saved.
func TestIntegrationReadCursor(t *testing.T) {
	// aprond gives a guest no token: the account is its admin's, whose
	// token it writes to a file.
	tokenFile := filepath.Join(t.TempDir(), "token")
	direct, _ := startAprondWith(t, "--admin-token-file="+tokenFile)
	addr, proxy := startProxy(t, direct)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	other := dialPeer(t, ctx, direct)
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(raw))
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

	x, _ := newReader(t, ctx, addr, token)
	x.until(room, "the first recovery", func(Unread) bool { return true })

	poster := dialPeer(t, ctx, direct)
	poster.call("a", "auth", `{"scheme":"guest","name":"Poster"}`)
	var ids []string
	for _, n := range []string{"1", "2", "3", "4"} {
		var r struct {
			MessageID string `json:"message_id"`
		}
		if err := json.Unmarshal(poster.call("m"+n, "message", `{"room_id":"`+room+`","body":{"text":"m`+n+`"}}`), &r); err != nil || r.MessageID == "" {
			t.Fatalf("post: %v", err)
		}
		ids = append(ids, r.MessageID)
	}
	at := func(i int) store.LogID {
		n := store.LogID(0)
		for _, c := range ids[i] {
			n = n*10 + store.LogID(c-'0')
		}
		return n
	}
	send := func(i int) {
		other.write(`{"method":"activity","params":{"room_id":"` + room + `","read_message_id":"` + ids[i] + `"}}`)
	}
	x.until(room, "four unread", func(u Unread) bool { return u.Count == 4 })

	send(1) // live
	x.until(room, "the cursor, live", func(u Unread) bool { return u.R == at(1) && u.Count == 2 })

	proxy.cut()
	send(2) // while apron-tui is away
	x.until(room, "the cursor, after a reconnect", func(u Unread) bool { return u.R == at(2) && u.Count == 1 })

	y, _ := newReader(t, ctx, direct, token)
	y.until(room, "the cursor, in a new session", func(u Unread) bool { return u.R == at(2) && u.Count == 1 })

	other.mu.Lock()
	defer other.mu.Unlock()
	for _, f := range other.got {
		t.Logf("aprond sent %s", f)
	}
}

// cursorFrom is the read_message_id of each activity frame the peer got
// from user.
func (p *wsPeer) cursorFrom(user string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, f := range p.got {
		var a struct {
			Params struct {
				From struct {
					UserID string `json:"user_id"`
				} `json:"from"`
				ReadMessageID string `json:"read_message_id"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(f), &a) == nil && a.Params.From.UserID == user && a.Params.ReadMessageID != "" {
			out = append(out, a.Params.ReadMessageID)
		}
	}
	return out
}

// received waits until the peer got id as user's cursor.
func (p *wsPeer) received(user, id, what string) {
	p.t.Helper()
	for !slices.Contains(p.cursorFrom(user), id) {
		select {
		case <-p.ctx.Done():
			p.t.Fatalf("timed out: %s: got %v, want %s", what, p.cursorFrom(user), id)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// TestIntegrationReadCursorSent is the check of slice M3.8a2 against
// aprond: a second connection of the account receives a live read, one
// made offline after the reconnect, and one unsent at a quit from the next
// session with the same saved positions.
func TestIntegrationReadCursorSent(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "token")
	direct, _ := startAprondWith(t, "--admin-token-file="+tokenFile)
	addr, proxy := startProxy(t, direct)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()

	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.TrimSpace(string(raw))
	other := dialPeer(t, ctx, direct)
	var me struct {
		You struct {
			UserID string `json:"user_id"`
		} `json:"you"`
	}
	if err := json.Unmarshal(other.call("a", "auth", `{"scheme":"token","token":"`+token+`"}`), &me); err != nil || me.You.UserID == "" {
		t.Fatalf("auth: %v", err)
	}
	var rooms struct {
		Joined []struct {
			RoomID string `json:"room_id"`
		} `json:"joined"`
	}
	if err := json.Unmarshal(other.call("l", "room_list", `{}`), &rooms); err != nil || len(rooms.Joined) == 0 {
		t.Fatalf("no joined room: %v", err)
	}
	room := rooms.Joined[0].RoomID
	// The peer's replies and frames are not read after this: drain them.
	poster := dialPeer(t, ctx, direct)
	poster.call("a", "auth", `{"scheme":"guest","name":"Poster"}`)
	n := 0
	post := func() (string, store.LogID) {
		t.Helper()
		n++
		var r struct {
			MessageID string `json:"message_id"`
		}
		id := strconv.Itoa(n)
		if err := json.Unmarshal(poster.call("m"+id, "message", `{"room_id":"`+room+`","body":{"text":"m`+id+`"}}`), &r); err != nil || r.MessageID == "" {
			t.Fatalf("post: %v", err)
		}
		v, err := strconv.ParseInt(r.MessageID, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return r.MessageID, store.LogID(v)
	}

	saved := &memSaved{}
	start := func() (*readerSession, context.CancelFunc, <-chan error) {
		t.Helper()
		s, err := New(Config{Address: addr, Agent: "apron-tui/test", Saved: saved,
			Credentials: auth.Ephemeral(addr, auth.Account{Scheme: "token", Token: token})})
		if err != nil {
			t.Fatal(err)
		}
		rctx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- s.Run(rctx) }()
		t.Cleanup(stop)
		return &readerSession{t: t, ctx: ctx, s: s, events: readEvents(s), last: map[string]Unread{}}, stop, done
	}
	x, stop, done := start()
	x.until(room, "the first recovery", func(Unread) bool { return true })
	read := func(id store.LogID) {
		x.s.Read(me.You.UserID, room, id, x.last[room].Epoch)
	}

	s1, v1 := post()
	x.until(room, "one unread", func(u Unread) bool { return u.Count == 1 })
	read(v1)
	other.received(me.You.UserID, s1, "a live read")

	s2, v2 := post()
	x.until(room, "one unread", func(u Unread) bool { return u.Count == 1 && u.R == v1 })
	proxy.cut()
	for backoff := false; !backoff; {
		select {
		case e := <-x.events:
			sc, ok := e.(StateChanged)
			backoff = ok && sc.State == Backoff
		case <-ctx.Done():
			t.Fatal("the connection was not lost")
		}
	}
	read(v2)
	other.received(me.You.UserID, s2, "a read made offline")

	s3, v3 := post()
	s4, v4 := post()
	x.until(room, "two unread", func(u Unread) bool { return u.Count == 2 })
	read(v3)
	other.received(me.You.UserID, s3, "the read before the quit")
	read(v4) // waits for its second
	x.until(room, "read", func(u Unread) bool { return u.R == v4 })
	stop()
	for range x.events {
	}
	<-done
	if got := other.cursorFrom(me.You.UserID); slices.Contains(got, s4) {
		t.Fatalf("sent before the quit: %v", got)
	}

	y, _, _ := start()
	y.until(room, "the next session", func(Unread) bool { return true })
	other.received(me.You.UserID, s4, "the read unsent at a quit")
}
