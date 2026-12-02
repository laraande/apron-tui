package client

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The reason of a lost connection names the close code, or what happened
// to the socket, so that a planned restart can be told from a drop.
func TestLostReason(t *testing.T) {
	reset := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}
	pipe := &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}
	for _, tt := range []struct {
		err  error
		want string
	}{
		{websocket.CloseError{Code: websocket.StatusServiceRestart, Reason: "deploy"}, `the server closed the connection (1012 service restart: "deploy")`},
		{fmt.Errorf("read: %w", websocket.CloseError{Code: websocket.StatusGoingAway}), "the server closed the connection (1001 going away)"},
		{websocket.CloseError{Code: 4000, Reason: "bye\x1b"}, `the server closed the connection (4000: "bye\x1b")`},
		{websocket.CloseError{Code: websocket.StatusMessageTooBig}, "a frame from the server was too large"},
		{fmt.Errorf("failed to read: %w", io.EOF), "connection lost (closed without a close frame)"},
		{io.ErrUnexpectedEOF, "connection lost (closed without a close frame)"},
		{fmt.Errorf("failed to get reader: %w", reset), "connection lost (reset)"},
		{pipe, "connection lost (broken pipe)"},
		{os.NewSyscallError("read", syscall.ETIMEDOUT), "connection lost (timed out)"},
		{errors.New("something else"), "connection lost"},
		{nil, "connection lost"},
	} {
		if got := lostReason(tt.err); got != tt.want {
			t.Errorf("lostReason(%v) = %q; want %q", tt.err, got, tt.want)
		}
	}
}

// syncBuffer is a log sink for a session's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// endEntry is the "connection ended" line of the log.
func endEntry(t *testing.T, log string) map[string]any {
	t.Helper()
	for line := range strings.Lines(log) {
		var m map[string]any
		if json.Unmarshal([]byte(line), &m) == nil && m["msg"] == "connection ended" {
			return m
		}
	}
	t.Fatalf("no connection ended line in:\n%s", log)
	return nil
}

// A server that closes with a code (a planned restart) ends the session
// with the code in the reason, and the log says when and how.
func TestCloseCodeLoggedAndShown(t *testing.T) {
	srv := fakeserver.Start(t)
	var log syncBuffer
	h := start(t, srv, func(c *Config) { c.Log = slog.New(slog.NewJSONHandler(&log, nil)) })
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.CloseWith(websocket.StatusServiceRestart, "restarting")
	ee := h.waitEnd(Closed)
	if want := `the server closed the connection (1012 service restart: "restarting")`; ee.Reason != want {
		t.Errorf("reason %q; want %q", ee.Reason, want)
	}
	m := endEntry(t, log.String())
	if m["close_code"] != float64(1012) || m["close_reason"] != "restarting" || m["state"] != "disconnected" {
		t.Errorf("logged %v", m)
	}
	for _, k := range []string{"time", "connected_for", "since_last_frame", "err"} {
		if _, ok := m[k]; !ok {
			t.Errorf("no %s in %v", k, m)
		}
	}
}

// A connection dropped without a close frame says so, in the reason and
// in the log, without a close code.
func TestDropLogged(t *testing.T) {
	srv := fakeserver.Start(t)
	var log syncBuffer
	h := start(t, srv, func(c *Config) { c.Log = slog.New(slog.NewJSONHandler(&log, nil)) })
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.Close()
	ee := h.waitEnd(Closed)
	if !strings.HasPrefix(ee.Reason, "connection lost") {
		t.Errorf("reason %q", ee.Reason)
	}
	m := endEntry(t, log.String())
	if _, ok := m["close_code"]; ok {
		t.Errorf("a close code for a drop: %v", m)
	}
	if m["err"] == nil || m["since_last_frame"] == nil {
		t.Errorf("logged %v", m)
	}
}
