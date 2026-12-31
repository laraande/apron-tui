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

// A session posts a message with a file: its write ends without an error,
// and the message's next snapshot has the embed's url (M4.2a2; docs/DESIGN.md
// §8.7, steps 1 and 3 to 5).
func TestIntegrationUploadWrite(t *testing.T) {
	addr := startAprond(t)
	s, err := New(Config{Address: addr, Name: "Sender", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)
	defer func() {
		cancel()
		<-done
	}()

	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("a file to send\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := sendfile.Open(path, sendfile.Env{Own: []string{t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	// The session closes the file.
	if _, err := s.Send(Post{RoomID: "general", Files: []PostFile{{File: f.File, Name: f.Name, Size: f.Size, Type: sendfile.ContentType(f.Name)}}}); err != nil {
		t.Fatal(err)
	}

	var posted string // the message_id of the result
	var written bool
	urls := map[string]bool{} // the messages whose embed has a url
	for posted == "" || !written || !urls[posted] {
		select {
		case e := <-events:
			switch e := e.(type) {
			case OutboxChanged:
				for _, c := range e.Confirmed {
					posted = c.MessageID
				}
				for _, u := range e.Uploaded {
					if u.Err != nil || u.MessageID != posted {
						t.Fatalf("the write of %s ended with %v", u.MessageID, u.Err)
					}
					written = true
				}
			case MessageApplied:
				if e.Message.Body == nil {
					continue
				}
				embeds, _ := e.Message.Body.Embeds.Get()
				if len(embeds) == 1 && proto.ReadEmbed(embeds[0]).URL != "" {
					urls[e.Message.MessageID] = true
				}
				if posted != "" && e.Message.MessageID == posted && len(embeds) == 0 {
					t.Fatal("the upload was dropped")
				}
			}
		case <-ctx.Done():
			t.Fatalf("posted %q, written %v, urls %v", posted, written, urls)
		}
	}
}
