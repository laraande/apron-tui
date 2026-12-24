package proto

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// pipe is an in-memory Transport. The test plays the server: it reads what
// the client wrote from written, and sends frames with send.
type pipe struct {
	in      chan []byte
	written chan []byte
	closed  chan struct{}
	once    sync.Once

	mu       sync.Mutex
	writeErr error
	onWrite  func([]byte) // runs inside WriteFrame, before it returns
	writing  bool         // detects concurrent WriteFrame calls
}

func newPipe() *pipe {
	return &pipe{in: make(chan []byte, 64), written: make(chan []byte, 1024), closed: make(chan struct{})}
}

func (p *pipe) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case b := <-p.in:
		return b, nil
	case <-p.closed:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *pipe) WriteFrame(ctx context.Context, b []byte) error {
	p.mu.Lock()
	if p.writing {
		p.mu.Unlock()
		panic("concurrent WriteFrame")
	}
	p.writing = true
	err, hook := p.writeErr, p.onWrite
	p.mu.Unlock()
	defer func() { p.mu.Lock(); p.writing = false; p.mu.Unlock() }()
	if err != nil {
		return err
	}
	p.written <- append([]byte(nil), b...)
	if hook != nil {
		hook(b)
	}
	return nil
}

func (p *pipe) Close() error { p.once.Do(func() { close(p.closed) }); return nil }

func (p *pipe) send(s string) { p.in <- []byte(s) }

type sent struct {
	Method string `json:"method"`
	ID     string `json:"id"`
	Params any    `json:"params"`
}

func (p *pipe) next(t *testing.T) sent {
	t.Helper()
	select {
	case b := <-p.written:
		var s sent
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatalf("client wrote invalid JSON %s: %v", b, err)
		}
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no frame written")
	}
	return sent{}
}

// recorder is a Handler that records what it receives, in order.
type recorder struct {
	mu     sync.Mutex
	frames []Frame
	errs   []*Error
	got    chan struct{}
}

func newRecorder() *recorder { return &recorder{got: make(chan struct{}, 1024)} }

func (r *recorder) Notification(f Frame) {
	r.mu.Lock()
	r.frames = append(r.frames, f)
	r.mu.Unlock()
	r.got <- struct{}{}
}

func (r *recorder) ConnError(e *Error) {
	r.mu.Lock()
	r.errs = append(r.errs, e)
	r.mu.Unlock()
	r.got <- struct{}{}
}

func (r *recorder) wait(t *testing.T, n int) {
	t.Helper()
	for range n {
		select {
		case <-r.got:
		case <-time.After(5 * time.Second):
			t.Fatal("handler not called")
		}
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type harness struct {
	p    *pipe
	h    *recorder
	c    *Conn
	logs *syncBuffer
	done chan error
}

func start(t *testing.T) *harness {
	t.Helper()
	hs := &harness{p: newPipe(), h: newRecorder(), logs: &syncBuffer{}, done: make(chan error, 1)}
	log := slog.New(slog.NewTextHandler(hs.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	hs.c = NewConn(hs.p, hs.h, log)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { hs.done <- hs.c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = hs.c.Close()
		if err := <-hs.done; err != nil { // how Run ends varies: EOF, cancel
			t.Logf("Run ended: %v", err)
		}
	})
	return hs
}

func ctx5(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestCallResult(t *testing.T) {
	hs := start(t)
	type res struct {
		v   string
		err error
	}
	out := make(chan res, 1)
	go func() {
		r, err := hs.c.Call(ctx5(t), MethodAuth, Auth{Scheme: "guest"})
		out <- res{string(r), err}
	}()
	req := hs.p.next(t)
	if req.Method != "auth" || len(req.ID) != 26 {
		t.Fatalf("request = %+v", req)
	}
	hs.p.send(`{"id":"` + req.ID + `","result":{"you":{"user_id":"guest_1"}}}`)
	r := <-out
	if r.err != nil || r.v != `{"you":{"user_id":"guest_1"}}` {
		t.Errorf("got %q, %v", r.v, r.err)
	}
}

func TestCallErrorReply(t *testing.T) {
	hs := start(t)
	out := make(chan error, 1)
	go func() { _, err := hs.c.Call(ctx5(t), MethodMessage, nil); out <- err }()
	req := hs.p.next(t)
	hs.p.send(`{"id":"` + req.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":3}}}`)
	err := <-out
	var pe *Error
	if !errors.As(err, &pe) || pe.Code != CodeRetryAfter || pe.Message != "slow down" {
		t.Fatalf("err = %v", err)
	}
	if d, ok := pe.RetryAfter(); !ok || d != 3*time.Second {
		t.Errorf("RetryAfter = %v, %v", d, ok)
	}
}

// Replies come in any order (§1); each resolves its own request.
func TestRepliesInAnyOrder(t *testing.T) {
	hs := start(t)
	const n = 20
	calls := make([]*Call, n)
	for i := range n {
		c, err := hs.c.Start(ctx5(t), fmt.Sprintf("r%d", i), "history", map[string]int{"n": i})
		if err != nil {
			t.Fatal(err)
		}
		calls[i] = c
		hs.p.next(t)
	}
	for i := n - 1; i >= 0; i-- {
		hs.p.send(fmt.Sprintf(`{"id":"r%d","result":{"n":%d}}`, i, i))
	}
	for i, c := range calls {
		r, err := c.Wait(ctx5(t))
		if err != nil || string(r) != fmt.Sprintf(`{"n":%d}`, i) {
			t.Errorf("call %d: %s, %v", i, r, err)
		}
	}
}

// Notifications reach the handler in arrival order, interleaved with
// replies (§1: clients apply frames in the order they arrive).
func TestNotificationsInOrder(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "c1", MethodMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	hs.p.next(t)
	hs.p.send(`{"method":"message","params":{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"a"}}}`)
	hs.p.send(`{"method":"future","params":{}}`)
	hs.p.send(`{"id":"c1","result":{"message_id":"1"}}`)
	hs.p.send(`{"error":{"code":-32001,"message":"bye"}}`)
	hs.p.send(`{"method":"pong"}`)
	hs.h.wait(t, 4)
	if _, err := call.Wait(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	hs.h.mu.Lock()
	defer hs.h.mu.Unlock()
	var methods []string
	for _, f := range hs.h.frames {
		methods = append(methods, f.Method)
	}
	if strings.Join(methods, ",") != "message,future,pong" {
		t.Errorf("notifications = %v", methods)
	}
	if len(hs.h.errs) != 1 || hs.h.errs[0].Code != CodeDenied {
		t.Errorf("conn errors = %+v", hs.h.errs)
	}
}

// A reply to an unknown id is logged and dropped (docs/DESIGN.md §5.3), and
// the log never holds the frame's content: an auth result carries a token.
func TestUnknownReplyDroppedWithoutContent(t *testing.T) {
	hs := start(t)
	hs.p.send(`{"id":"nobody","result":{"you":{"user_id":"a"},"token":"SECRET-TOKEN"}}`)
	hs.p.send(`{"id":"nobody","result":"SECRET-TOKEN"}`)
	hs.p.send(`{"method":"x","params":"SECRET-TOKEN"}`)
	hs.p.send(`{"method":"pong"}`)
	hs.h.wait(t, 1)
	logs := hs.logs.String()
	if !strings.Contains(logs, "dropped reply to unknown id") || !strings.Contains(logs, "dropped invalid frame") {
		t.Errorf("drops not logged: %s", logs)
	}
	if strings.Contains(logs, "SECRET") {
		t.Errorf("log leaks frame content: %s", logs)
	}
}

// The pending entry exists before the frame is written, so a reply that
// arrives while WriteFrame is still running is matched.
func TestReplyRacesWrite(t *testing.T) {
	hs := start(t)
	hs.p.onWrite = func(b []byte) {
		var s sent
		_ = json.Unmarshal(b, &s)
		hs.p.send(`{"id":"` + s.ID + `","result":{}}`)
		time.Sleep(10 * time.Millisecond) // the reader handles it before Write returns
	}
	if _, err := hs.c.Call(ctx5(t), "me", nil); err != nil {
		t.Fatal(err)
	}
}

// §1.2: a retry keeps the id, method, and params. Writing it again while the
// first attempt is pending shares the call; a result resolves it and the
// second one is dropped.
func TestRetrySameID(t *testing.T) {
	hs := start(t)
	params := Message{RoomID: "r", Body: &Body{Text: Some("hi")}}
	a, err := hs.c.Start(ctx5(t), "op1", MethodMessage, params)
	if err != nil {
		t.Fatal(err)
	}
	b, err := hs.c.Start(ctx5(t), "op1", MethodMessage, params)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Error("retry did not share the pending call")
	}
	if x, y := hs.p.next(t), hs.p.next(t); x.ID != "op1" || y.ID != "op1" {
		t.Errorf("written ids %q %q", x.ID, y.ID)
	}
	hs.p.send(`{"id":"op1","result":{"message_id":"5"}}`)
	hs.p.send(`{"id":"op1","result":{"message_id":"5"}}`)
	if r, err := a.Wait(ctx5(t)); err != nil || string(r) != `{"message_id":"5"}` {
		t.Errorf("got %s, %v", r, err)
	}

	// A different operation must not reuse a pending id.
	if _, err := hs.c.Start(ctx5(t), "op2", MethodMessage, params); err != nil {
		t.Fatal(err)
	}
	hs.p.next(t)
	other := Message{RoomID: "r", Body: &Body{Text: Some("other")}}
	if _, err := hs.c.Start(ctx5(t), "op2", MethodMessage, other); !errors.Is(err, ErrIDInUse) {
		t.Errorf("err = %v, want ErrIDInUse", err)
	}
	if _, err := hs.c.Start(ctx5(t), "op2", MethodReactions, params); !errors.Is(err, ErrIDInUse) {
		t.Errorf("err = %v, want ErrIDInUse", err)
	}
}

// N198 (§1.2): an error answers one write of a request written twice under its
// id: the other's reply still reaches the handler, and no third one does.
func TestN198_ErrorThenOtherReply(t *testing.T) {
	p := newPipe()
	h := &orderHandler{got: make(chan struct{}, 64)}
	c := NewConn(p, h, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Run(ctx) }()
	defer c.Close()
	for range 2 {
		if _, err := c.Start(ctx5(t), "a1", "command", nil); err != nil {
			t.Fatal(err)
		}
	}
	p.send(`{"id":"a1","error":{"code":-32002,"message":"slow"}}`)
	p.send(`{"id":"a1","error":{"code":-32002,"message":"slow"}}`)
	p.send(`{"id":"a1","error":{"code":-32002,"message":"slow"}}`)
	p.send(`{"method":"pong"}`)
	for range 3 {
		select {
		case <-h.got:
		case <-time.After(5 * time.Second):
			t.Fatal("timeout")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if got := strings.Join(h.seq, ","); got != "r:a1:true,r:a1:true,n:pong" {
		t.Errorf("order = %s", got)
	}
}

// A read that times out is forgotten; its late reply is dropped
// (docs/DESIGN.md §5.3).
func TestCallTimeoutForgets(t *testing.T) {
	hs := start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := hs.c.Call(ctx, "history", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	req := hs.p.next(t)
	hs.p.send(`{"id":"` + req.ID + `","result":{}}`)
	hs.p.send(`{"method":"pong"}`)
	hs.h.wait(t, 1)
	if !strings.Contains(hs.logs.String(), "dropped reply to unknown id") {
		t.Error("late reply not dropped")
	}
}

// A write keeps its call when the caller stops waiting; a late result still
// resolves it (docs/DESIGN.md §5.3).
func TestStartWaitTimeoutKeepsCall(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "w1", MethodMessage, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := call.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if _, err := call.Result(); err == nil {
		t.Error("Result before done must fail")
	}
	hs.p.send(`{"id":"w1","result":{"message_id":"9"}}`)
	if r, err := call.Wait(ctx5(t)); err != nil || string(r) != `{"message_id":"9"}` {
		t.Errorf("late result: %s, %v", r, err)
	}
	if r, err := call.Result(); err != nil || r == nil {
		t.Errorf("Result after done: %s, %v", r, err)
	}
}

func TestForget(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "f1", "history", nil)
	if err != nil {
		t.Fatal(err)
	}
	hs.c.Forget("f1")
	hs.c.Forget("unknown")
	if _, err := call.Wait(ctx5(t)); !errors.Is(err, ErrForgotten) {
		t.Errorf("err = %v", err)
	}
}

// N27: a malformed reply fails the request it names instead of leaving it
// to time out, also when the error is deep inside its result.
func TestN27_InvalidReplyFailsPendingCall(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "c1", "history", nil)
	if err != nil {
		t.Fatal(err)
	}
	hs.p.send(`{"id":"c1","result":"not an object"}`)
	if _, err := call.Wait(ctx5(t)); !errors.Is(err, ErrInvalidReply) {
		t.Errorf("err = %v", err)
	}
	for i, bad := range []string{
		`{"id":"d%d","result":{"messages":[{"body":{"text":}}]}}`, // syntax error deep in the result
		`{"id":"d%d","result":[1]}`,                               // result not an object
		`{"id":"d%d","error":{"message":"no code"}}`,
	} {
		id := fmt.Sprintf("d%d", i)
		call, err := hs.c.Start(ctx5(t), id, "history", nil)
		if err != nil {
			t.Fatal(err)
		}
		hs.p.send(fmt.Sprintf(bad, i))
		if _, err := call.Wait(ctx5(t)); !errors.Is(err, ErrInvalidReply) {
			t.Errorf("%s: err = %v", bad, err)
		}
	}
	// One for an unknown id is only dropped.
	hs.p.send(`{"id":"c2","result":7}`)
	hs.p.send(`{"method":"pong"}`)
	hs.h.wait(t, 1)
}

func TestConnClosed(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "c1", "history", nil)
	if err != nil {
		t.Fatal(err)
	}
	hs.p.Close() // the transport is lost
	if err := <-hs.done; !errors.Is(err, io.EOF) {
		t.Errorf("Run = %v", err)
	}
	hs.done <- nil // for Cleanup
	if _, err := call.Wait(ctx5(t)); !errors.Is(err, ErrClosed) || !errors.Is(err, io.EOF) {
		t.Errorf("pending call err = %v, want ErrClosed wrapping the cause", err)
	}
	if _, err := hs.c.Start(ctx5(t), "", "history", nil); !errors.Is(err, ErrClosed) {
		t.Errorf("Start after close = %v", err)
	}
	if err := hs.c.Notify(ctx5(t), MethodPing, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("Notify after close = %v", err)
	}
}

func TestWriteErrorUnregisters(t *testing.T) {
	hs := start(t)
	boom := errors.New("boom")
	hs.p.writeErr = boom
	if _, err := hs.c.Start(ctx5(t), "c1", "history", nil); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	hs.p.writeErr = nil
	// The id is free again, also for another frame.
	if _, err := hs.c.Start(ctx5(t), "c1", "room_list", nil); err != nil {
		t.Errorf("id still taken: %v", err)
	}
	// Encode errors are returned before anything is registered.
	big := strings.Repeat("a", MaxFrameSize)
	var tl *TooLargeError
	if _, err := hs.c.Start(ctx5(t), "c3", MethodMessage, Message{Body: &Body{Text: Some(big)}}); !errors.As(err, &tl) {
		t.Errorf("err = %v, want TooLargeError", err)
	}
	if err := hs.c.Notify(ctx5(t), "", nil); err == nil {
		t.Error("Notify without method accepted")
	}
}

func TestPing(t *testing.T) {
	hs := start(t)
	if err := hs.c.Notify(ctx5(t), MethodPing, nil); err != nil {
		t.Fatal(err)
	}
	if b := <-hs.p.written; string(b) != `{"method":"ping"}` {
		t.Errorf("ping = %s", b)
	}
}

// Retrying params that hold a map gives the same bytes, so the retry
// shares the pending call (§1.2: key order does not matter).
func TestRetryWithMapParams(t *testing.T) {
	hs := start(t)
	params := map[string]any{}
	for i := range 20 {
		params[fmt.Sprintf("k%d", i)] = i
	}
	a, err := hs.c.Start(ctx5(t), "m1", "x", params)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		b, err := hs.c.Start(ctx5(t), "m1", "x", params)
		if err != nil || a != b {
			t.Fatalf("retry: %v", err)
		}
	}
}

func TestCloseErrorNotDoubled(t *testing.T) {
	hs := start(t)
	call, err := hs.c.Start(ctx5(t), "c1", "history", nil)
	if err != nil {
		t.Fatal(err)
	}
	hs.c.Close()
	_, err = call.Wait(ctx5(t))
	if !errors.Is(err, ErrClosed) || err.Error() != ErrClosed.Error() {
		t.Errorf("err = %q", err)
	}
}

func TestLongUnknownIDTruncatedInLog(t *testing.T) {
	hs := start(t)
	hs.p.send(`{"id":"` + strings.Repeat("x", 5000) + `","result":{}}`)
	hs.p.send(`{"method":"pong"}`)
	hs.h.wait(t, 1)
	if l := hs.logs.String(); strings.Contains(l, strings.Repeat("x", 41)) || !strings.Contains(l, "id_len=5000") {
		t.Errorf("log: %.200s", l)
	}
}

// orderHandler records notifications and replies in the order Conn hands
// them over.
type orderHandler struct {
	mu  sync.Mutex
	seq []string
	got chan struct{}
}

func (o *orderHandler) add(s string) {
	o.mu.Lock()
	o.seq = append(o.seq, s)
	o.mu.Unlock()
	o.got <- struct{}{}
}
func (o *orderHandler) Notification(f Frame) { o.add("n:" + f.Method) }
func (o *orderHandler) ConnError(e *Error)   { o.add("e") }
func (o *orderHandler) Reply(c *Call) {
	_, err := c.Result() // done before Reply is called
	o.add(fmt.Sprintf("r:%s:%v", c.ID, err != nil))
}

// A ReplyHandler gets each reply in arrival order with the notifications,
// so the sign-in's notifications are applied after the auth result
// (§1, §3.2.2).
func TestReplyHandlerOrder(t *testing.T) {
	p := newPipe()
	h := &orderHandler{got: make(chan struct{}, 64)}
	c := NewConn(p, h, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = c.Run(ctx) }()
	defer c.Close()
	if _, err := c.Start(ctx5(t), "a1", MethodAuth, Auth{Scheme: "guest"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Start(ctx5(t), "a2", "room_list", nil); err != nil {
		t.Fatal(err)
	}
	p.send(`{"method":"message","params":{}}`)
	p.send(`{"id":"a1","result":{"you":{"user_id":"g"}}}`)
	p.send(`{"method":"user","params":{"you":{"user_id":"g","name":"x"}}}`)
	p.send(`{"id":"a2","error":{"code":-32001,"message":""}}`)
	p.send(`{"id":"zz","result":{}}`) // unknown: no Reply
	p.send(`{"method":"pong"}`)
	for range 5 {
		select {
		case <-h.got:
		case <-time.After(5 * time.Second):
			t.Fatal("timeout")
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if got := strings.Join(h.seq, ","); got != "n:message,r:a1:false,n:user,r:a2:true,n:pong" {
		t.Errorf("order = %s", got)
	}
}

// Many goroutines call at once; run with -race. Writes never overlap (the
// pipe panics if they do).
func TestConcurrentCalls(t *testing.T) {
	hs := start(t)
	go func() { // echo server
		for b := range hs.p.written {
			var s sent
			_ = json.Unmarshal(b, &s)
			hs.p.send(`{"id":"` + s.ID + `","result":{"echo":"` + s.ID + `"}}`)
		}
	}()
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 10 {
				r, err := hs.c.Call(ctx5(t), "me", nil)
				if err != nil || !strings.Contains(string(r), "echo") {
					t.Errorf("got %s, %v", r, err)
				}
			}
		})
	}
	wg.Wait()
}
