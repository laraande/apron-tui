package client

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/debuglog"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The reason of a lost connection names the close code, or what happened
// to the socket, so that a planned restart can be told from a drop; its
// brief is what the parentheses hold, or the reason itself (slice M2.4d).
func TestLostReason(t *testing.T) {
	reset := &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}
	pipe := &net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}
	for _, tt := range []struct {
		err, pingErr error
		want, brief  string
	}{
		{websocket.CloseError{Code: websocket.StatusServiceRestart, Reason: "deploy"}, nil, `the server closed the connection (1012 service restart: "deploy")`, `1012 service restart: "deploy"`},
		{fmt.Errorf("read: %w", websocket.CloseError{Code: websocket.StatusGoingAway}), nil, "the server closed the connection (1001 going away)", "1001 going away"},
		{websocket.CloseError{Code: 4000, Reason: "bye\x1b"}, nil, `the server closed the connection (4000: "bye\x1b")`, `4000: "bye\x1b"`},
		{fmt.Errorf("failed to read: %w", io.EOF), nil, "connection lost (closed without a close frame)", "closed without a close frame"},
		{io.ErrUnexpectedEOF, nil, "connection lost (closed without a close frame)", "closed without a close frame"},
		{fmt.Errorf("failed to get reader: %w", reset), nil, "connection lost (reset)", "reset"},
		{pipe, nil, "connection lost (broken pipe)", "broken pipe"},
		{os.NewSyscallError("read", syscall.ETIMEDOUT), nil, "connection lost (timed out)", "timed out"},
		{errors.New("something else"), nil, "connection lost", "connection lost"},
		{nil, nil, "connection lost", "connection lost"},
		// A 1009 close from the server is about a frame of ours.
		{websocket.CloseError{Code: websocket.StatusMessageTooBig}, nil, "the server closed the connection (1009 message too big)", "1009 message too big"},
		{fmt.Errorf("read: %w", websocket.ErrMessageTooBig), nil, "a frame from the server was too large", "a frame from the server was too large"},
		// A write that timed out closed the socket: the read says nothing,
		// the failed ping does.
		{net.ErrClosed, fmt.Errorf("failed to write: %w", context.DeadlineExceeded), "connection lost (a ping could not be sent: write timed out)", "a ping could not be sent: write timed out"},
		{net.ErrClosed, pipe, "connection lost (a ping could not be sent: broken pipe)", "a ping could not be sent: broken pipe"},
		{net.ErrClosed, errors.New("other"), "connection lost (a ping could not be sent)", "a ping could not be sent"},
		// What the read says comes first.
		{reset, pipe, "connection lost (reset)", "reset"},
	} {
		got, brief := lostReason(tt.err, tt.pingErr)
		if got != tt.want || brief != tt.brief {
			t.Errorf("lostReason(%v, %v) = %q, %q; want %q, %q", tt.err, tt.pingErr, got, brief, tt.want, tt.brief)
		}
	}
}

// first is the first of two strings.
func first(a, _ string) string { return a }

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
	if m["close_code"] != float64(1012) || m["close_reason"] != "restarting" || m["conn_state"] != "disconnected" {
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

// A session stopped by the program also logs its end, once.
func TestStopLogged(t *testing.T) {
	srv := fakeserver.Start(t)
	var log syncBuffer
	h := start(t, srv, func(c *Config) { c.Log = slog.New(slog.NewJSONHandler(&log, nil)) })
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	h.cancel()
	h.runEnded()
	m := endEntry(t, log.String())
	if m["conn_state"] != "stopped" || m["connected_for"] == nil {
		t.Errorf("logged %v", m)
	}
	if n := strings.Count(log.String(), `"connection ended"`); n != 1 {
		t.Errorf("%d end lines", n)
	}
}

// A bare connection (login, keys) that the server closes before its
// server frame names the close code, and logs the end.
func TestBareCloseCode(t *testing.T) {
	srv := fakeserver.Start(t)
	var log syncBuffer
	done := make(chan error, 1)
	go func() {
		_, err := DialBare(t.Context(), Config{Address: srv.URL, Agent: "apron-tui/test", Log: slog.New(slog.NewJSONHandler(&log, nil))})
		done <- err
	}()
	srv.Accept().CloseWith(websocket.StatusGoingAway, "")
	err := <-done
	var de *DialError
	if !errors.As(err, &de) || de.Reason != "the server closed the connection (1001 going away)" {
		t.Errorf("DialBare = %v", err)
	}
	if m := endEntry(t, log.String()); m["close_code"] != float64(1001) || m["conn_state"] != "disconnected" {
		t.Errorf("logged %v", m)
	}
}

// docs/DESIGN.md §9.6: the "connection ended" line, written through the
// real debug log and its redaction, keeps the connection state readable
// (it was logged as "state", which the log redacts as an OAuth state).
func TestConnStateReadableInDebugLog(t *testing.T) {
	srv := fakeserver.Start(t)
	dl, err := debuglog.OpenServer(filepath.Join(t.TempDir(), "state"), "wss://a.example/")
	if err != nil {
		t.Fatal(err)
	}
	defer dl.Close()
	h := start(t, srv, func(c *Config) { c.Log = dl.Logger() })
	c := srv.Accept()
	signIn(t, c, guestServer, `{"joined":[]}`)
	h.waitState(Live)
	c.CloseWith(websocket.StatusServiceRestart, "restarting")
	_ = h.waitEnd(Closed)
	b, err := os.ReadFile(dl.Path())
	if err != nil {
		t.Fatal(err)
	}
	if m := endEntry(t, string(b)); m["conn_state"] != "disconnected" {
		t.Errorf("logged %v", m)
	}
}
