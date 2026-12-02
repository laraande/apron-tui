package client

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

type harness struct {
	t      *testing.T
	srv    *fakeserver.Server
	s      *Session
	events chan Event
	done   chan error
	cancel context.CancelFunc
}

// start runs a session against srv. mut may change the config.
func start(t *testing.T, srv *fakeserver.Server, mut func(*Config)) *harness {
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
	ctx, cancel := context.WithCancel(t.Context())
	h := &harness{t: t, srv: srv, s: s, events: make(chan Event, 1024), done: make(chan error, 1), cancel: cancel}
	go func() { h.done <- s.Run(ctx) }()
	go func() {
		for e := range s.Events() {
			h.events <- e
		}
		close(h.events)
	}()
	t.Cleanup(cancel)
	return h
}

func (h *harness) next() Event {
	h.t.Helper()
	select {
	case e, ok := <-h.events:
		if !ok {
			h.t.Fatal("events closed")
		}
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
			if sc.State == Closed || sc.State == SignedOut {
				h.t.Fatalf("state %v (%s), want %v", sc.State, sc.Reason, st)
			}
		}
	}
}

// waitEnd waits for Run to return and checks its end state.
func (h *harness) waitEnd(st State) *EndError {
	h.t.Helper()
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
	case <-time.After(time.Hour):
		h.t.Fatal("Run did not return")
		return nil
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

const guestServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`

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
	json.Unmarshal(a.Params, &p)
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

	if sc := waitFor[ServerChanged](h); sc.Server.Title != "Fake" || sc.OtherVersion {
		t.Errorf("server %+v", sc)
	}
	if m := waitFor[MessageApplied](h); m.Change != ChangeNotice {
		t.Errorf("welcome %+v", m)
	}
	if si := waitFor[SignedIn](h); si.You.UserID != "guest_1" || !si.NewIdentity {
		t.Errorf("signed in %+v", si)
	}
	if rs := waitFor[RoomsListed](h); len(rs.Joined) != 1 || rs.Joined[0] != (Room{"general", "General"}) {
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

// docs/DESIGN.md §5.2: frames up to 1 MiB are read; a larger one closes
// the connection.
func TestReadLimit(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	big := strings.Repeat("x", 900<<10)
	c.Notify("message", `{"message_id":"5","log_id":"5","room_id":"r","from":{"user_id":"a"},"body":{"text":"`+big+`"}}`)
	if m := waitFor[MessageApplied](h); m.Message.MessageID != "5" {
		t.Errorf("900 KiB frame: %+v", m.Change)
	}
	c.Notify("message", `{"body":{"text":"`+strings.Repeat("x", 1100<<10)+`"}}`)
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
		h.waitEnd(Closed)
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
	c.Notify("message", `{"message_id":"60","log_id":"60","room_id":"new","from":{"user_id":"a"},"body":{"text":"x"}}`)
	if m := waitFor[MessageApplied](h); m.RoomTitle != "New Room" {
		t.Errorf("title %q", m.RoomTitle)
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

func TestAuthResultWithoutIdentity(t *testing.T) {
	srv := fakeserver.Start(t)
	h := start(t, srv, nil)
	c := srv.Accept()
	c.SendServer(guestServer)
	a := c.Expect("auth")
	c.Reply(a.ID, `{}`)
	if ee := h.waitEnd(Closed); !strings.Contains(ee.Reason, "no identity") {
		t.Errorf("reason %q", ee.Reason)
	}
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
