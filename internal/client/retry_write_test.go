package client

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/proto"
)

// newWriteFailLoop is a loop whose connection fails every write
// (failingTransport), so a request's end comes from its write.
func newWriteFailLoop(t *testing.T) *loop {
	t.Helper()
	s := &Session{log: slog.New(slog.DiscardHandler), events: make(chan Event, 16)}
	l := &loop{s: s, ctx: t.Context(), st: &sessionState{}}
	l.life = t.Context()
	l.conn = proto.NewConn(failingTransport{}, nil, nil)
	return l
}

// writeFailPaths are the three requests whose failed write ends the
// connection: the sign-in's auth, the room_list after it, and the history
// probe of a server without rooms (otherwise probe returns before it
// writes).
var writeFailPaths = []struct {
	name string
	run  func(t *testing.T, l *loop) error
}{
	{"auth", func(t *testing.T, l *loop) error {
		l.server = &proto.Server{Auth: []string{"token"}}
		g, err := auth.Ephemeral("ws://example.test/", auth.Account{Scheme: "token", Token: "t"}).Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return l.granted(g, nil)
	}},
	{"room_list", func(t *testing.T, l *loop) error {
		l.server = &proto.Server{Capabilities: []string{"rooms"}}
		return l.list()
	}},
	{"history probe", func(t *testing.T, l *loop) error {
		l.server = &proto.Server{Capabilities: []string{"history"}}
		return l.probe()
	}},
}

// A request whose write fails within the wait of an id-less retry_after
// ends the connection with what is left of that wait and its message as
// the Brief, as the close and the dead-connection ends do (B4 of slice
// M2.4d, N61): the sign-in's auth, the room_list after it, and the
// history probe of a server without rooms. Each case writes through a
// transport whose every write fails, so the end comes from that path.
func TestN61_FailedWriteWithinRetryAfterWaits(t *testing.T) {
	const why = "Server at capacity"
	for _, tc := range writeFailPaths {
		t.Run(tc.name, func(t *testing.T) {
			l := newWriteFailLoop(t)
			l.retry, l.retryAt, l.retryWhy = 30*time.Second, time.Now(), why
			var ee *EndError
			if err := tc.run(t, l); !errors.As(err, &ee) {
				t.Fatalf("end %v, want an *EndError", err)
			}
			if ee.State != Closed || ee.Brief != why || ee.RetryAfter <= 0 || ee.RetryAfter > 30*time.Second {
				t.Errorf("State %v, Reason %q, Brief %q, RetryAfter %v; want Closed, Brief %q, the wait left",
					ee.State, ee.Reason, ee.Brief, ee.RetryAfter, why)
			}
		})
	}
}

// With the retry_after's wait over (N61: it counts from when the error
// came), or with none received, a failed write ends as before: no wait,
// and its Reason as the Brief.
func TestN61_FailedWriteAfterRetryAfterExpired(t *testing.T) {
	for _, st := range []struct {
		name string
		set  func(l *loop)
	}{
		{"expired", func(l *loop) {
			l.retry, l.retryAt, l.retryWhy = 30*time.Second, time.Now().Add(-time.Minute), "Server at capacity"
		}},
		{"none received", func(*loop) {}},
	} {
		for _, tc := range writeFailPaths {
			t.Run(st.name+"/"+tc.name, func(t *testing.T) {
				l := newWriteFailLoop(t)
				st.set(l)
				wantLostNoWait(t, tc.run(t, l))
			})
		}
	}
}

// N60: a retry_after of 0 leaves no wait for a failed write either, and
// the Brief is the Reason, not the error's message.
func TestN60_FailedWriteAfterRetryAfterZeroNoWait(t *testing.T) {
	for _, tc := range writeFailPaths {
		t.Run(tc.name, func(t *testing.T) {
			l := newWriteFailLoop(t)
			l.retry, l.retryAt, l.retryNow, l.retryWhy = 0, time.Now(), true, "restarting"
			wantLostNoWait(t, tc.run(t, l))
		})
	}
}

// wantLostNoWait checks an end with no wait: Closed, with Reason and
// Brief "connection lost".
func wantLostNoWait(t *testing.T, err error) {
	t.Helper()
	var ee *EndError
	if !errors.As(err, &ee) {
		t.Fatalf("end %v, want an *EndError", err)
	}
	if ee.State != Closed || ee.RetryAfter != 0 || ee.Reason != "connection lost" || ee.Brief != "connection lost" {
		t.Errorf("State %v, Reason %q, Brief %q, RetryAfter %v; want Closed, connection lost, no wait",
			ee.State, ee.Reason, ee.Brief, ee.RetryAfter)
	}
}

// The grant is released when the auth write fails (brief item F3).
func TestFailedAuthWriteReleasesGrant(t *testing.T) {
	l := newWriteFailLoop(t)
	_ = writeFailPaths[0].run(t, l)
	if l.grant != nil {
		t.Error("grant still held after a failed auth write")
	}
}
