package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

type harness struct {
	t      *testing.T
	srv    *fakeserver.Server
	s      *Session
	events chan Event
	done   chan error
	cancel context.CancelFunc
	// ob is the latest OutboxChanged that next or outbox passed.
	ob []OutboxEntry
	// last is its Last.
	last uint64
	// confirmed are every OutboxChanged's Confirmed, in order.
	confirmed []Confirmed
	commands  []CommandDone
	names     []NameDone
	// memberships are the joins and leaves that ended; notJoined the
	// NotJoined events, in order.
	memberships []MembershipDone
	roomSets    []RoomSetDone
	joinsFailed []JoinFailed
	members     []MemberDone
	// refused are every OutboxChanged's Ended.
	refused     []OutboxEntry
	notJoined   []NotJoined
	roomThreads []RoomThreads
	youUpd      []YouUpdated
	// obs are the OutboxChanged events, in order.
	obs []OutboxChanged
	// changed are the threads the RoomLists read so far marked changed
	// (threadpos_test.go).
	changed map[string]bool
	// epochs are the log epochs the Unread events named (epoch.go), by
	// room, for the Reads a test makes.
	mu     sync.Mutex
	epochs map[string]uint64
}

// read is Session.Read at the room's epoch as the session last sent it.
func (h *harness) read(user, room string, id store.LogID) {
	h.t.Helper()
	h.s.Read(user, room, id, h.epoch(room))
}

// mark is Session.MarkRead as ada, at the room's epoch as the session
// last sent it.
func (h *harness) mark(a MarkAsk) bool {
	h.t.Helper()
	if a.User == "" {
		a.User = "ada"
	}
	if a.Epoch == 0 {
		a.Epoch = h.epoch(a.Room)
	}
	return h.s.MarkRead(a)
}

// epoch is the room's log epoch of the last Unread the session sent.
func (h *harness) epoch(room string) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.epochs[room]
}

// note keeps what tests read later from an event that goes by.
func (h *harness) note(e Event) {
	if oc, ok := e.(OutboxChanged); ok {
		h.ob, h.last = oc.Entries, oc.Last
		h.obs = append(h.obs, oc)
		h.confirmed = append(h.confirmed, oc.Confirmed...)
		h.commands = append(h.commands, oc.Commands...)
		h.names = append(h.names, oc.Names...)
		h.memberships = append(h.memberships, oc.Memberships...)
		h.joinsFailed = append(h.joinsFailed, oc.JoinsFailed...)
		h.roomSets = append(h.roomSets, oc.RoomSets...)
		h.members = append(h.members, oc.Members...)
		h.refused = append(h.refused, oc.Ended...)
	}
	if n, ok := e.(NotJoined); ok {
		h.notJoined = append(h.notJoined, n)
	}
	if n, ok := e.(RoomThreads); ok {
		h.roomThreads = append(h.roomThreads, n)
	}
	if y, ok := e.(YouUpdated); ok {
		h.youUpd = append(h.youUpd, y)
	}
}

// start runs a session against srv. mut may change the config.
func start(t *testing.T, srv *fakeserver.Server, mut func(*Config)) *harness {
	t.Helper()
	return startWith(t, srv, mut, nil)
}

// startWith is start, with before run on the session before Run.
func startWith(t *testing.T, srv *fakeserver.Server, mut func(*Config), before func(*Session)) *harness {
	t.Helper()
	cfg := Config{Address: srv.URL, Agent: "apron-tui/test", DialContext: nil}
	if srv.URL == "ws://localhost/" {
		cfg.DialContext = srv.Dial
	}
	if mut != nil {
		mut(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.rand = func() float64 { return 0.5 } // the middle of each backoff range
	if before != nil {
		before(s)
	}
	// The buffer holds a start with thousands of rooms (a RoomRecovered
	// each): a test reads its events after the loop has run.
	ctx, cancel := context.WithCancel(t.Context())
	h := &harness{t: t, srv: srv, s: s, events: make(chan Event, 1<<14), done: make(chan error, 1), cancel: cancel}
	go func() { h.done <- s.Run(ctx) }()
	go func() {
		for e := range s.Events() {
			if u, ok := e.(Unread); ok {
				h.mu.Lock()
				if h.epochs == nil {
					h.epochs = map[string]uint64{}
				}
				h.epochs[u.RoomID] = u.Epoch
				h.mu.Unlock()
			}
			h.events <- e
		}
		close(h.events)
	}()
	t.Cleanup(cancel)
	return h
}

// runEnded waits for Run to return. The tests check what a session did
// through its events; Run's error (a cancel, or the failure a test
// provokes) is logged, not checked.
func (h *harness) runEnded() {
	if err := <-h.done; err != nil {
		h.t.Logf("Run: %v", err)
	}
}

func (h *harness) next() Event {
	h.t.Helper()
	select {
	case e, ok := <-h.events:
		if !ok {
			h.t.Fatal("events closed")
		}
		h.note(e)
		return e
	case <-time.After(time.Hour):
		h.t.Fatal("no event")
		return nil
	}
}

// waitState skips events until the state is st.
func (h *harness) waitState(st State) StateChanged {
	h.t.Helper()
	for {
		if sc, ok := h.next().(StateChanged); ok {
			if sc.State == st {
				return sc
			}
			if sc.State == Closed || sc.State == SignedOut || sc.State == Backoff {
				h.t.Fatalf("state %v (%s), want %v", sc.State, sc.Reason, st)
			}
		}
	}
}

// waitEnd waits for the connection to end with st. For Closed, a Backoff
// (the session going to reconnect) counts too: the harness then stops the
// session, and the EndError carries the Backoff's reason.
func (h *harness) waitEnd(st State) *EndError {
	h.t.Helper()
	events := h.events
	for {
		select {
		case err := <-h.done:
			var ee *EndError
			if !errors.As(err, &ee) {
				h.t.Fatalf("Run = %v, want an EndError", err)
			}
			if ee.State != st {
				h.t.Fatalf("Run ended %v (%s), want %v", ee.State, ee.Reason, st)
			}
			return ee
		case e, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if sc, isSC := e.(StateChanged); isSC && sc.State == Backoff && st == Closed {
				h.cancel()
				h.runEnded()
				return &EndError{State: Closed, Reason: sc.Reason, RetryAfter: sc.RetryAfter, Err: sc.Err}
			}
		case <-time.After(time.Hour):
			h.t.Fatal("Run did not return")
			return nil
		}
	}
}

func waitFor[T Event](h *harness) T {
	h.t.Helper()
	for {
		if e, ok := h.next().(T); ok {
			return e
		}
	}
}

const guestServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command"],"title":"Fake"}`

// signIn plays the server side of a guest sign-in and the room listing.
func signIn(t *testing.T, c *fakeserver.Conn, server string, rooms string) {
	t.Helper()
	c.SendServer(server)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Guest 1"}}`)
	if strings.Contains(server, `"rooms"`) {
		rl := c.Expect("room_list")
		c.Reply(rl.ID, rooms)
	}
}

// answerEmpty answers the next history request with an empty last page:
// the room has nothing before H, and its recovery completes.
func answerEmpty(t *testing.T, c *fakeserver.Conn) {
	t.Helper()
	hr := c.Expect("history")
	var p struct {
		Before string `json:"before"`
	}
	unmarshalT(t, hr.Params, &p)
	c.Reply(hr.ID, `{"more":false,"latest_log_id":"`+p.Before+`","history_log_id":"1"}`)
}

func TestGuestSignInAndLive(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, func(c *Config) { c.Name = "Ada" })
	c := srv.Accept()
	// §4.12.4: an app sends no Origin.
	if o := c.Header.Get("Origin"); o != "" {
		t.Errorf("Origin header %q", o)
	}
	c.SendServer(guestServer)
	a := c.Expect("auth")
	var p map[string]any
	unmarshalT(t, a.Params, &p)
	if p["scheme"] != "guest" || p["name"] != "Ada" || p["agent"] != "apron-tui/test" || p["token"] != nil {
		t.Errorf("auth params %s", a.Params)
	}
	// A welcome notice before the result is shown (B.1).
	c.Notify("message", `{"from":{"user_id":"~server"},"body":{"text":"welcome"}}`)
	c.Reply(a.ID, `{"you":{"user_id":"guest_1","name":"Ada"}}`)
	rl := c.Expect("room_list")
	if string(rl.Params) != `{"filter":"joined","members":true}` {
		t.Errorf("room_list params %s", rl.Params)
	}
	c.Reply(rl.ID, `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
	answerEmpty(t, c)

	if sc := waitFor[ServerChanged](h); sc.Server.Title != "Fake" || sc.OtherVersion {
		t.Errorf("server %+v", sc)
	}
	if m := waitFor[MessageApplied](h); m.Change != ChangeNotice {
		t.Errorf("welcome %+v", m)
	}
	if si := waitFor[SignedIn](h); si.You.UserID != "guest_1" || !si.NewIdentity || si.Scheme != "guest" {
		t.Errorf("signed in %+v", si)
	}
	if rs := waitFor[RoomsListed](h); len(rs.Joined) != 1 || rs.Joined[0] != (Room{ID: "general", Title: "General", Tracked: true}) {
		t.Errorf("rooms %+v", rs)
	}
	h.waitState(Live)

	msg := func(id, log, extra string) string {
		return `{"message_id":"` + id + `","log_id":"` + log + `","room_id":"general","from":{"user_id":"bob"}` + extra + `}`
	}
	c.Notify("message", msg("200", "200", `,"body":{"text":"hi"}`))
	c.Notify("message", msg("200", "200", `,"body":{"text":"hi"}`)) // duplicate: nothing
	c.Notify("message", msg("200", "210", `,"body":{"text":"hi!"}`))
	c.Notify("message", msg("200", "220", `,"deleted":true`))
	c.Notify("message", msg("200", "215", `,"body":{"text":"stale"}`)) // older: nothing
	for _, want := range []Change{ChangeNew, ChangeEdited, ChangeDeleted} {
		m := waitFor[MessageApplied](h)
		if m.Change != want || m.RoomTitle != "General" || m.Message.MessageID != "200" {
			t.Errorf("got %v %+v, want %v", m.Change, m.Message, want)
		}
	}
	// The stale and duplicate snapshots produced nothing; a new one proves it.
	c.Notify("message", msg("300", "300", `,"body":{"text":"next"}`))
	if m := waitFor[MessageApplied](h); m.Message.MessageID != "300" {
		t.Errorf("after stale: %+v", m)
	}
	h.cancel()
	if err := <-h.done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v", err)
	}
}

// V-P-9: when the server does not offer guest, no auth is sent and the
// state is SignedOut with the reason.
func TestNoGuestNoAuth(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(`{"apron":11,"auth":["token","webauthn"]}`)
	ee := h.waitEnd(SignedOut)
	if !strings.Contains(ee.Reason, "guest") {
		t.Errorf("reason %q", ee.Reason)
	}
	c.ExpectClosed() // fails on any frame but ping, auth included
}

// §3.2: a scheme in signup only is offered too.
func TestGuestInSignupOnly(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, `{"apron":11,"auth":["token"],"signup":["guest"]}`, "")
	h.waitState(Live)
}

// S-M6: a 302 on dial fails the dial, and neither host gets an auth.
func TestRedirectRefused(t *testing.T) {
	other := fakeserver.Start(t)
	srv := fakeserver.Start(t)
	srv.Redirect(strings.Replace(other.URL, "ws://", "http://", 1))
	h := start(t, srv, nil)
	ee := h.waitEnd(Closed)
	if !strings.Contains(ee.Reason, "redirect") {
		t.Errorf("reason %q", ee.Reason)
	}
	if srv.Hits() != 1 || other.Hits() != 0 {
		t.Errorf("hits: %d on the first host, %d on the redirect target", srv.Hits(), other.Hits())
	}
}

// docs/DESIGN.md §9.5: localhost is dialed as 127.0.0.1, then ::1, without
// a resolver; a server on ::1 only is reached.
func TestLocalhostFallsBackToIPv6(t *testing.T) {
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback")
	}
	srv := fakeserver.StartListener(t, l)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, `{"apron":11,"auth":["guest"]}`, "")
	h.waitState(Live)
}

func TestDialRefused(t *testing.T) {
	srv := fakeserver.Start(t)
	addr := srv.URL
	h := start(t, &fakeserver.Server{URL: "ws://127.0.0.1:1/"}, nil)
	ee := h.waitEnd(Closed)
	if ee.Reason != "connection refused" {
		t.Errorf("reason %q (%s)", ee.Reason, addr)
	}
}

func TestDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.ReplyError(a.ID, -32001, "Guests are closed today")
	if ee := h.waitEnd(SignedOut); ee.Reason != "Guests are closed today" {
		t.Errorf("reason %q", ee.Reason)
	}
}

func TestConnErrorDenied(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Send(`{"error":{"code":-32001,"message":"Banned"}}`)
	if ee := h.waitEnd(SignedOut); ee.Reason != "Banned" {
		t.Errorf("reason %q", ee.Reason)
	}
}

// S-L6: retry_after 0 waits 1 s; a huge one waits 1 h.
func TestRetryAfterClamped(t *testing.T) {
	for _, tt := range []struct {
		data string
		want time.Duration
	}{
		{`{"retry_after":0}`, time.Second},
		{`{"retry_after":1e9}`, time.Hour},
		{`{"retry_after":30}`, 30 * time.Second},
	} {
		srv := fakeserver.Start(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Send(`{"id":"` + a.ID + `","error":{"code":-32002,"message":"busy","data":` + tt.data + `}}`)
		if ee := h.waitEnd(Closed); ee.RetryAfter != tt.want {
			t.Errorf("%s: RetryAfter %v, want %v", tt.data, ee.RetryAfter, tt.want)
		}
	}
	if got := ClampRetryAfter(0); got != time.Second {
		t.Errorf("ClampRetryAfter(0) = %v", got)
	}
}

func TestUnexpectedFirstFrame(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.Notify("message", `{"body":{"text":"hello"}}`)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "not an Apron server") {
		t.Errorf("reason %q", ee.Reason)
	}
}

func TestOtherVersionWarns(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, `{"apron":12,"auth":["guest"]}`, "")
	if sc := waitFor[ServerChanged](h); !sc.OtherVersion {
		t.Error("apron 12 gives no warning")
	}
	h.waitState(Live) // and the client continues (§3.1)
}

// docs/DESIGN.md §5.2: frames up to ReadLimit are read; a larger one closes
// the connection.
func TestReadLimit(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	big := strings.Repeat("x", ReadLimit-1<<10)
	c.Notify("message", `{"message_id":"5","log_id":"5","room_id":"r","from":{"user_id":"a"},"body":{"text":"`+big+`"}}`)
	if m := waitFor[MessageApplied](h); m.Message.MessageID != "5" {
		t.Errorf("frame just under ReadLimit: %+v", m.Change)
	}
	c.Notify("message", `{"body":{"text":"`+strings.Repeat("x", ReadLimit+1<<10)+`"}}`)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "too large") {
		t.Errorf("reason %q", ee.Reason)
	}
}

func TestInsecureRule(t *testing.T) {
	for addr, ok := range map[string]bool{
		"ws://chat.example/":     false,
		"ws://127.0.0.1.nip.io/": false,
		"ws://localhost:8080/":   true,
		"ws://127.0.0.1:8080/":   true,
		"ws://[::1]:8080/":       true,
		"wss://chat.example/":    true,
		"https://chat.example/":  false,
	} {
		if _, err := New(Config{Address: addr}); (err == nil) != ok {
			t.Errorf("New(%s) = %v", addr, err)
		}
	}
	if _, err := New(Config{Address: "ws://chat.example/", Insecure: true}); err != nil {
		t.Errorf("--insecure: %v", err)
	}
}

// N19: a server frame after sign-in that adds rooms gets the room listed.
func TestN19_LaterServerFrameAddsRooms(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, `{"apron":11,"auth":["guest"]}`, "")
	h.waitState(Live)
	c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms"]}`)
	rl := c.Expect("room_list")
	c.Reply(rl.ID, `{"joined":[{"room_id":"general"}]}`)
	if rs := waitFor[RoomsListed](h); len(rs.Joined) != 1 {
		t.Errorf("rooms %+v", rs)
	}
	h.waitState(Live)
}

// The tests below use the fake clock of testing/synctest.

// S-L6: server.ping 0.01 gives pings 5 s apart, starting before auth (§1).
func TestPingClamped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"ping":0.01}`)
		t0 := time.Now()
		a := c.Expect("auth") // pings before it are skipped
		var gaps []time.Duration
		last := t0
		for range 3 {
			f, ok := c.Next()
			if !ok {
				t.Fatal("closed")
			}
			if string(f.Raw) != `{"method":"ping"}` {
				t.Fatalf("frame %s, want exactly {\"method\":\"ping\"}", f.Raw)
			}
			gaps = append(gaps, time.Since(last))
			last = time.Now()
			c.Send(`{"method":"pong"}`)
		}
		for _, g := range gaps {
			if g != 5*time.Second {
				t.Errorf("ping gaps %v, want 5s", gaps)
				break
			}
		}
		_ = a
	})
}

func TestPingClampHigh(t *testing.T) {
	if got := clampPing(1e12); got != MaxPing {
		t.Errorf("clampPing(1e12) = %v", got)
	}
	if got := clampPing(30); got != 30*time.Second {
		t.Errorf("clampPing(30) = %v", got)
	}
}

// docs/DESIGN.md §5.2 step 3: no frame at all for 2 × interval + 10 s
// means the connection is dead.
func TestDeadAfterSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"],"ping":5}`, "")
		h.waitState(Live)
		t0 := time.Now()
		// Frames keep it alive: one at 15 s.
		time.Sleep(15 * time.Second)
		c.Send(`{"method":"pong"}`)
		ee := h.waitEnd(Closed)
		if d := time.Since(t0); d != 35*time.Second {
			t.Errorf("dead after %v, want 35s (15 s + 2 × 5 s + 10 s)", d)
		}
		if ee.Reason != "the server stopped answering" {
			t.Errorf("reason %q", ee.Reason)
		}
	})
}

// docs/DESIGN.md §5.2 step 3: without server.ping, WebSocket pings every
// 30 s; one without a pong ends the connection.
func TestWebSocketPingWithoutServerPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"]}`, "")
		h.waitState(Live)
		t0 := time.Now()
		// The fake server answers pings while it reads; an hour of silence
		// in frames is fine.
		time.Sleep(time.Hour)
		select {
		case err := <-h.done:
			t.Fatalf("Run ended after %v of answered pings: %v", time.Since(t0), err)
		default:
		}
		c.StopPongs()
		ee := h.waitEnd(Closed)
		if ee.Reason != "the server stopped answering" {
			t.Errorf("reason %q", ee.Reason)
		}
		if d := time.Since(t0) - time.Hour; d > WSPingInterval+WSPingInterval+10*time.Second {
			t.Errorf("noticed after %v", d)
		}
	})
}

func TestServerFrameTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		srv.Accept()
		t0 := time.Now()
		ee := h.waitEnd(Closed)
		if time.Since(t0) != ServerTimeout || !strings.Contains(ee.Reason, "within 10 s") {
			t.Errorf("after %v: %q", time.Since(t0), ee.Reason)
		}
	})
}

// V-P-9, P-m3 (read): a room_list without a reply for 30 s closes the
// connection. (The backoff that follows arrives with M2.1.)
func TestRoomListTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Expect("room_list")
		t0 := time.Now()
		ee := h.waitEnd(Closed)
		if time.Since(t0) != ReadTimeout || ee.Reason != "no room list from the server" {
			t.Errorf("after %v: %q", time.Since(t0), ee.Reason)
		}
		c.ExpectClosed()
		c.Reply(rl.ID, `{"joined":[]}`) // late: nobody listens
	})
}

func TestAuthTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(guestServer)
		c.Expect("auth")
		t0 := time.Now()
		_ = h.waitEnd(Closed)
		if time.Since(t0) != ReadTimeout {
			t.Errorf("after %v", time.Since(t0))
		}
	})
}

// N41: server.ping 0 is no ping: no ping frames, and the WebSocket-level
// check keeps the connection alive.
func TestN41_PingZeroIsNoPing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"],"ping":0}`, "")
		h.waitState(Live)
		frames := make(chan string, 16)
		go func() {
			for {
				f, ok := c.Next()
				if !ok {
					return
				}
				frames <- string(f.Raw)
			}
		}()
		time.Sleep(10 * time.Minute)
		select {
		case f := <-frames:
			t.Errorf("frame %s with ping 0", f)
		case err := <-h.done:
			t.Errorf("Run ended: %v", err)
		default:
		}
		h.cancel()
	})
}

// §1.1: an id-less retry_after or other error does not end the session; it
// is shown as a notice.
func TestConnErrorNotice(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Send(`{"error":{"code":-32002,"message":"Slow down","data":{"retry_after":5}}}`)
	c.Send(`{"error":{"code":-32000,"message":"Maintenance at noon"}}`)
	if n := waitFor[Notice](h); n.Text != "Slow down" {
		t.Errorf("notice %q", n.Text)
	}
	if n := waitFor[Notice](h); n.Text != "Maintenance at noon" {
		t.Errorf("notice %q", n.Text)
	}
}

// §4.2.3: a room_update gives a later message its room's title.
func TestRoomUpdateTitle(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Notify("room_update", `{"joined":[{"room_id":"new","title":"New Room","log_id":"50"}]}`)
	answerEmpty(t, c)
	c.Notify("message", `{"message_id":"60","log_id":"60","room_id":"new","from":{"user_id":"a"},"body":{"text":"x"}}`)
	if m := waitFor[MessageApplied](h); m.RoomTitle != "New Room" {
		t.Errorf("title %q", m.RoomTitle)
	}
}

// N29, C6/C7: a room whose record holds a lone surrogate (with an ESC
// sequence, a C1 control and U+202E in the title) is kept. The title reaches
// the UI with U+FFFD for the surrogate and the controls as sent. The
// sidebar's room (roomOf) shows it whether or not the store kept the record,
// as roomOf falls back to the frame's object; the listing's title
// (roomTitle) reads only the store, so its check is the one that shows the
// record is kept. sanitize.Ident, which the sidebar draws the title with,
// removes the controls (drawn in TestN29_SidebarDrawsOddTitle in
// internal/ui).
func TestN29_RoomTitleWithLoneSurrogate(t *testing.T) {
	const want = "a\uFFFDb\x1b[31m\u0085\u202eZ"
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Notify("room_update", `{"joined":[{"room_id":"odd","title":"a\ud800b\u001b[31m\u0085\u202eZ","log_id":"50"}]}`)
	if u := waitFor[RoomList](h); len(u.Rooms) != 1 || u.Rooms[0].Title != want {
		t.Errorf("sidebar room %+v, want title %q", u.Rooms, want)
	}
	answerEmpty(t, c)
	c.Notify("message", `{"message_id":"60","log_id":"60","room_id":"odd","from":{"user_id":"a"},"body":{"text":"x"}}`)
	m := waitFor[MessageApplied](h)
	if m.RoomTitle != want {
		t.Errorf("title %q, want %q", m.RoomTitle, want)
	}
	if got := sanitize.Ident(m.RoomTitle).String(); got != "a\uFFFDbZ" {
		t.Errorf("sanitized title %q keeps a control", got)
	}
}

func TestRoomListRefused(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
	rl := c.Expect("room_list")
	c.ReplyError(rl.ID, -32603, "db down")
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "db down") {
		t.Errorf("reason %q", ee.Reason)
	}
}

func TestInvalidFirstServerFrame(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(`{"apron":"eleven","auth":["guest"]}`)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "invalid server frame") {
		t.Errorf("reason %q", ee.Reason)
	}
}

// N42: an auth result without you and without an error signs out; nothing
// retries it on its own.
func TestN42_AuthResultWithoutIdentitySignsOut(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{}`)
	if ee := h.waitEnd(SignedOut); !strings.Contains(ee.Reason, "no identity") {
		t.Errorf("reason %q", ee.Reason)
	}
}

// N43: an id-less error before the server frame is a notice, not a wrong
// first frame; §1.1: its retry_after reaches the caller when the server
// then closes.
func TestN43_CapacityErrorThenClose(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.Send(`{"error":{"code":-32002,"message":"Server at capacity","data":{"retry_after":30}}}`)
	if n := waitFor[Notice](h); n.Text != "Server at capacity" {
		t.Errorf("notice %q", n.Text)
	}
	c.Close()
	// N61: what is left of it when the connection closes (real time).
	if ee := h.waitEnd(Closed); ee.RetryAfter > 30*time.Second || ee.RetryAfter < 25*time.Second {
		t.Errorf("retry after %v, want about 30s", ee.RetryAfter)
	}
}

// §1.1: a rejected guest name would be rejected again: signed out.
func TestAuthInvalidParamsSignsOut(t *testing.T) {
	for _, code := range []int{-32602, -32003} {
		srv := fakeserver.Start(t)
		h := start(t, srv, func(c *Config) { c.Name = "x" })
		c := srv.Accept()
		c.SendServer(guestServer)
		a := c.Expect("auth")
		c.ReplyError(a.ID, code, "name too long")
		if ee := h.waitEnd(SignedOut); ee.Reason != "name too long" {
			t.Errorf("%d: reason %q", code, ee.Reason)
		}
	}
}

func TestRoomListRetryAfter(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{"you":{"user_id":"g"}}`)
	rl := c.Expect("room_list")
	c.Send(`{"id":"` + rl.ID + `","error":{"code":-32002,"message":"busy","data":{"retry_after":7200}}}`)
	if ee := h.waitEnd(Closed); ee.RetryAfter != time.Hour {
		t.Errorf("retry after %v, want 1h (clamped)", ee.RetryAfter)
	}
}

func TestRunTwice(t *testing.T) {
	s, err := New(Config{Address: "ws://127.0.0.1:1/"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_ = s.Run(ctx)
	if err := s.Run(ctx); err == nil {
		t.Error("second Run did not fail")
	}
}

// §2.3, §3.5.4: a resent message whose only news is a newer reply_to
// snapshot reports the reply target, not the message again; a stale outer
// snapshot is not reported.
func TestReplyToSnapshotEvents(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[{"room_id":"r","title":"R","log_id":"1"}]}`)
	answerEmpty(t, c)
	h.waitState(Live)
	a := `{"message_id":"100","log_id":"100","room_id":"r","from":{"user_id":"u"},"body":{"text":"a"}}`
	a2 := `{"message_id":"100","log_id":"250","room_id":"r","from":{"user_id":"u"},"body":{"text":"a, edited"}}`
	b := func(lg, reply string) string {
		return `{"message_id":"200","log_id":"` + lg + `","room_id":"r","from":{"user_id":"u"},"body":{"text":"b"},"reply_to":` + reply + `}`
	}
	c.Notify("message", a)
	c.Notify("message", b("300", a))
	c.Notify("message", b("300", a2)) // same B, newer A
	c.Notify("message", b("200", a))  // stale B
	c.Notify("message", `{"message_id":"301","log_id":"301","room_id":"r","from":{"user_id":"u"},"body":{"text":"end"}}`)
	var got []string
	for {
		m := waitFor[MessageApplied](h)
		got = append(got, m.Message.MessageID+"@"+m.Message.LogID+":"+m.Change.String())
		if m.Message.MessageID == "301" {
			break
		}
	}
	want := "100@100:new 200@300:edited 100@250:edited 301@301:new" // N7: log_id != message_id
	if g := strings.Join(got, " "); g != want {
		t.Errorf("events\n got %s\nwant %s", g, want)
	}
}

// docs/DESIGN.md §5.2 step 3: without server.ping, frames alone keep the
// connection alive although pongs stop.
func TestWebSocketPingFramesKeepAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		signIn(t, c, `{"apron":11,"auth":["guest"]}`, "")
		h.waitState(Live)
		c.StopPongs()
		for range 20 {
			time.Sleep(20 * time.Second)
			c.Send(`{"error":{"code":-32000,"message":"tick"}}`)
			waitFor[Notice](h)
		}
		select {
		case err := <-h.done:
			t.Fatalf("Run ended: %v", err)
		default:
		}
	})
}

func TestServerClosesConnection(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Close()
	ee := h.waitEnd(Closed)
	var err error = ee
	if ee.Reason == "" || !strings.Contains(err.Error(), "disconnected") {
		t.Errorf("end %v", err)
	}
}

// A bare address is wss://; a local server without TLS gets a reason that
// says to write ws://.
func TestDialPlainServerWithTLS(t *testing.T) {
	hs := httptest.NewServer(http.NotFoundHandler())
	defer hs.Close()
	h := start(t, &fakeserver.Server{URL: "wss://" + hs.Listener.Addr().String() + "/"}, nil)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "write the address with ws://") {
		t.Errorf("reason %q", ee.Reason)
	}
}

// An HTTP answer that is not a WebSocket upgrade.
func TestDialNotWebSocket(t *testing.T) {
	hs := httptest.NewServer(http.NotFoundHandler())
	defer hs.Close()
	h := start(t, &fakeserver.Server{URL: "ws://" + hs.Listener.Addr().String() + "/"}, nil)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "HTTP 404") {
		t.Errorf("reason %q", ee.Reason)
	}
}

func TestStrings(t *testing.T) {
	if Live.String() != "live" || Listing.String() != "syncing" || SignedOut.String() != "signed out" {
		t.Error("State.String")
	}
	if ChangeEdited.String() != "edited" || ChangeNotice.String() != "notice" {
		t.Error("Change.String")
	}
	de := &DialError{Reason: "r", Err: errRedirect}
	if de.Error() != "r" || !errors.Is(de, errRedirect) {
		t.Error("DialError")
	}
}

// N93, docs/DESIGN.md §4.6: every id-less error but denied is reported as
// a Notice, before the connection ends, also when the server closes right
// after it (§1.1) and when it comes before the server frame (N43); an
// id-less denied ends the session with its message, and is no notice.
func TestN93_ServerErrorsReported(t *testing.T) {
	// until collects the notices until the connection ends.
	until := func(h *harness) (notices []string, end StateChanged) {
		for {
			switch e := h.next().(type) {
			case Notice:
				notices = append(notices, e.Text)
			case StateChanged:
				if e.State == Backoff || e.State == Closed || e.State == SignedOut {
					return notices, e
				}
			}
		}
	}
	for _, tc := range []struct {
		name    string
		live    bool
		send    []string
		close   bool
		notices []string
		state   State
	}{
		{"live, then close", true, []string{`{"error":{"code":-32000,"message":"restarting for an upgrade"}}`}, true,
			[]string{"restarting for an upgrade"}, Backoff},
		{"unknown code", true, []string{`{"error":{"code":-31999,"message":"now signed in as @x"}}`, `{"error":{"code":-32002,"message":"full","data":{"retry_after":0}}}`}, true,
			[]string{"now signed in as @x", "full"}, Backoff},
		{"before the server frame", false, []string{`{"error":{"code":-32002,"message":"server at capacity","data":{"retry_after":30}}}`}, true,
			[]string{"server at capacity"}, Backoff},
		{"denied", true, []string{`{"error":{"code":-32001,"message":"your token was revoked"}}`}, false,
			nil, SignedOut},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeserver.Start(t)
			h := start(t, srv, nil)
			c := srv.Accept()
			if tc.live {
				signIn(t, c, guestServer, `{"joined":[]}`)
				h.waitState(Live)
			}
			for _, f := range tc.send {
				c.Send(f)
			}
			if tc.close {
				c.Close()
			}
			notices, end := until(h)
			if !slices.Equal(notices, tc.notices) {
				t.Errorf("notices %q, want %q", notices, tc.notices)
			}
			if end.State != tc.state {
				t.Errorf("ended %v (%s), want %v", end.State, end.Reason, tc.state)
			}
			if tc.state == SignedOut && end.Reason != "your token was revoked" {
				t.Errorf("reason %q", end.Reason)
			}
			h.cancel()
		})
	}
}

// endedOf is the action with key that ended (F1), as its one report held it;
// it is in the outbox no more.
func (h *harness) endedOf(key uint64) OutboxEntry {
	h.t.Helper()
	var got []OutboxEntry
	for _, e := range h.outbox() {
		if e.Key == key {
			h.t.Fatalf("still in the outbox: %+v %+v", e, e.Failure)
		}
	}
	for _, e := range h.refused {
		if e.Key == key {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0].Failure == nil {
		h.t.Fatalf("ended %d times, want once: %+v", len(got), got)
	}
	return got[0]
}

// failedEntry is the entry with key as it failed: in the outbox, or, an
// action that ended (F1), as it was reported. An action that no write of
// may have run does not stay.
func (h *harness) failedEntry(key uint64) OutboxEntry {
	h.t.Helper()
	for _, e := range h.outbox() {
		if e.Key == key {
			action := e.React != nil || e.Save != nil && e.Save.Kind != SaveEdit
			if action && e.State == Failed && !e.MayBePosted {
				h.t.Fatalf("an action that stayed: %+v %+v", e, e.Failure)
			}
			return e
		}
	}
	return h.endedOf(key)
}
