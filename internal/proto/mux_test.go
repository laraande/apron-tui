package proto

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestMux(t *testing.T) {
	var logs bytes.Buffer
	m := NewMux(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	var got []string
	On(m, MethodMessage, func(msg Message) { got = append(got, "message:"+msg.MessageID) })
	On(m, MethodServer, func(s Server) { got = append(got, "server") })
	m.Handle(MethodPong, func(Frame) { got = append(got, "pong") })
	var connErr *Error
	m.HandleConnError(func(e *Error) { connErr = e })

	for _, in := range []string{
		`{"method":"message","params":{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a"}}}`,
		`{"method":"unknown_method","params":{"x":1}}`,   // ignored (§1)
		`{"method":"message","params":{"message_id":5}}`, // invalid params: dropped
		`{"method":"pong"}`,
		`{"method":"server","params":{"apron":10,"auth":["guest"],"new_field":{}}}`,
	} {
		f, err := DecodeFrame([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		m.Notification(f)
	}
	if strings.Join(got, ",") != "message:1,pong,server" {
		t.Errorf("dispatched %v", got)
	}
	if !strings.Contains(logs.String(), "invalid params") {
		t.Errorf("invalid params not logged: %s", logs.String())
	}
	m.ConnError(&Error{Code: CodeDenied})
	if connErr == nil || connErr.Code != CodeDenied {
		t.Errorf("conn error = %+v", connErr)
	}
	// Without a conn error handler, nothing happens.
	NewMux(nil).ConnError(&Error{Code: 1})
	NewMux(nil).Notification(Frame{Method: "x"})
}

// A Mux plugs into a Conn as its Handler.
func TestMuxAsHandler(t *testing.T) {
	var _ Handler = NewMux(nil)
}
