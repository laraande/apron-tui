//go:build integration

package client

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/sendfile"
)

// startAprond builds and runs ../apron-server-go with a memory store, and
// returns its address. It skips when the checkout is missing
// (docs/DESIGN.md §11 "Integration").
func startAprond(t *testing.T) string {
	t.Helper()
	addr, _ := startAprondWith(t)
	return addr
}

// aprondLog is aprond's log, written as it runs.
type aprondLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *aprondLog) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(b)
}

func (l *aprondLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// startAprondWith is startAprond with more flags; it returns aprond's log
// too.
func startAprondWith(t *testing.T, args ...string) (string, *aprondLog) {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", "..", "apron-server-go"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "cmd", "aprond")); err != nil {
		t.Skipf("no apron-server-go checkout at %s", src)
	}
	bin := filepath.Join(t.TempDir(), "aprond")
	build := exec.Command("go", "build", "-o", bin, "./cmd/aprond")
	build.Dir = src
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build aprond: %v\n%s", err, b)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	// At start aprond deletes the files in its upload folder that its store
	// doesn't know: never the default folder, which may be the user's own.
	cmd := exec.Command(bin, append([]string{"--addr=" + addr, "--store=memory", "--upload.dir=" + t.TempDir()}, args...)...)
	log := &aprondLog{}
	cmd.Stderr = log
	if testing.Verbose() {
		cmd.Stderr = io.MultiWriter(os.Stderr, log)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if c, err := net.Dial("tcp", addr); err == nil {
			c.Close()
			return "ws://" + addr + "/ws", log
		}
	}
	t.Fatal("aprond did not start")
	return "", nil
}

// readEvents reads s's events into a large channel from the start, as
// Relay does for the UI and tail: a session holds none itself, so one with
// no reader waits at its next event, also while the test waits for another
// connection. The channel is closed once Run returned and all is read.
func readEvents(s *Session) <-chan Event {
	ch := make(chan Event, 1<<12)
	go func() {
		defer close(ch)
		for e := range s.Events() {
			ch <- e
		}
	}()
	return ch
}

// A guest signs in, lists rooms, and receives a message that another
// connection posts.
func TestIntegrationGuestTail(t *testing.T) {
	addr := startAprond(t)
	s, err := New(Config{Address: addr, Name: "Tail", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)

	var room string
	for room == "" {
		select {
		case e := <-events:
			switch e := e.(type) {
			case RoomsListed:
				if len(e.Joined) > 0 {
					room = e.Joined[0].ID
				}
			case StateChanged:
				if e.State == Live && room == "" {
					t.Fatal("live without a joined room")
				}
				if e.State == Closed || e.State == SignedOut {
					t.Fatalf("%v: %s", e.State, e.Reason)
				}
			}
		case <-ctx.Done():
			t.Fatal("no room list")
		}
	}

	// A second guest posts with a raw WebSocket.
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send := func(s string) {
		if err := ws.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"method":"auth","id":"a","params":{"scheme":"guest","name":"Poster"}}`)
	send(`{"method":"message","id":"m","params":{"room_id":"` + room + `","body":{"text":"hello from integration"}}}`)
	go func() {
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case e := <-events:
			if m, ok := e.(MessageApplied); ok && m.Message.Body != nil {
				if txt, _ := m.Message.Body.Text.Get(); strings.Contains(txt, "hello from integration") {
					if m.Change != ChangeNew {
						t.Errorf("change %v", m.Change)
					}
					cancel()
					<-done
					return
				}
			}
		case <-ctx.Done():
			t.Fatal("message not received")
		}
	}
}

// A message is posted with an upload over a raw WebSocket, the file is
// written to its write_url, and the next snapshot has the embed's url
// (M4.2a1; docs/DESIGN.md §8.7, steps 1, 4 and 5).
func TestIntegrationUploadWrite(t *testing.T) {
	addr := startAprond(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, addr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send := func(s string) {
		if err := ws.Write(ctx, websocket.MessageText, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	read := func() proto.Frame {
		_, b, err := ws.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f, err := proto.DecodeFrame(b)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	reply := func(id string) proto.Frame {
		for {
			if f := read(); f.ID == id {
				if f.Error != nil {
					t.Fatalf("%s: %s", id, f.Error.Message)
				}
				return f
			}
		}
	}
	send(`{"method":"auth","id":"a","params":{"scheme":"guest","name":"Sender"}}`)
	reply("a")
	send(`{"method":"message","id":"m","params":{"room_id":"general","body":{"text":"","embeds":[{"kind":"upload","title":"note.txt"}]}}}`)
	res, err := proto.DecodeResult[proto.MessageResult](reply("m").Result)
	if err != nil || len(res.Embeds) != 1 || res.Embeds[0].Kind != "upload" || res.Embeds[0].ID == "" || res.Embeds[0].WriteURL == "" {
		t.Fatalf("result: %v, %d embeds", err, len(res.Embeds))
	}

	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("a file to send\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := sendfile.Open(path, sendfile.Env{Own: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	defer f.File.Close()
	var progress safeget.Progress
	if err := safeget.Put(ctx, addr, res.Embeds[0].WriteURL, f.File, f.Size,
		safeget.PutOptions{ContentType: sendfile.ContentType(f.Name)}, &progress); err != nil {
		t.Fatal(err)
	}
	// The answer can come a moment before the last write is counted (N206).
	for end := time.Now().Add(5 * time.Second); progress.Sent() < f.Size && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if progress.Sent() != f.Size || !progress.Began() {
		t.Errorf("sent %d of %d", progress.Sent(), f.Size)
	}

	for {
		frame := read()
		if frame.Method != "message" {
			continue
		}
		m, err := proto.DecodeParams[proto.Message](frame)
		if err != nil {
			t.Fatal(err)
		}
		if m.MessageID != res.MessageID || m.Body == nil {
			continue
		}
		embeds, _ := m.Body.Embeds.Get()
		if len(embeds) == 1 && proto.ReadEmbed(embeds[0]).URL != "" {
			return
		}
		if len(embeds) == 0 {
			t.Fatal("the upload was dropped")
		}
	}
}
