package client

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The message with a file (slice M4.2a2, docs/briefs/M4.2a2.md).

// uploadServer is guestServer with uploads: at most 1000 bytes of any type.
var uploadServer = uploadFrame(`"*/*":{"max_bytes":1000}`)

// uploadFrame is a server frame with embed:upload and the limits patterns.
func uploadFrame(patterns string) string {
	return `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","embed:upload","ext:media"],"ext":{"media":{"upload":{` + patterns + `}}},"title":"Fake"}`
}

// testFile is an open file of data.
type testFile struct {
	data   []byte
	closes atomic.Int32
	// closeGate and readGate, when set, hold a Close or a read until they
	// are closed.
	closeGate, readGate chan struct{}
}

func (f *testFile) ReadAt(p []byte, off int64) (int, error) {
	if f.readGate != nil {
		<-f.readGate
	}
	return bytes.NewReader(f.data).ReadAt(p, off)
}

func (f *testFile) Stat() (fs.FileInfo, error) { return fileInfo(len(f.data)), nil }

func (f *testFile) Close() error {
	f.closes.Add(1)
	if f.closeGate != nil {
		<-f.closeGate
	}
	return nil
}

type fileInfo int

func (fileInfo) Name() string       { return "f" }
func (i fileInfo) Size() int64      { return int64(i) }
func (fileInfo) Mode() fs.FileMode  { return 0o600 }
func (fileInfo) ModTime() time.Time { return time.Time{} }
func (fileInfo) IsDir() bool        { return false }
func (fileInfo) Sys() any           { return nil }

func newFile(text string) *testFile { return &testFile{data: []byte(text)} }

func (f *testFile) post(room, text string) Post {
	return Post{RoomID: room, Text: text, Files: []PostFile{{File: f, Name: "/home/ada/shot.png", Size: int64(len(f.data)), Type: "image/png"}}}
}

// closed checks how often f was closed, once the session is idle.
func (f *testFile) closed(t *testing.T, n int, where string) {
	t.Helper()
	synctest.Wait()
	if got := f.closes.Load(); int(got) != n {
		t.Errorf("%s: closed %d times, want %d", where, got, n)
	}
}

// put is a PUT the server got; answer runs in its handler, and ends it.
type gotPut struct {
	r      *http.Request
	answer chan func(http.ResponseWriter, *http.Request)
}

// ok reads the body and answers 200, and returns the body.
func (p *gotPut) ok(t *testing.T) string {
	t.Helper()
	body := make(chan string, 1)
	p.answer <- func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error("body:", err)
		}
		body <- string(b)
	}
	return <-body
}

// refuse reads the body and answers code with reason as text/plain.
func (p *gotPut) refuse(code int, reason string) {
	p.answer <- func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, reason)
	}
}

// puts makes srv hand its PUTs to the test.
func puts(t *testing.T, srv *fakeserver.Server) <-chan *gotPut {
	t.Helper()
	got := make(chan *gotPut, 16)
	end := make(chan struct{})
	t.Cleanup(func() { close(end) })
	srv.HandlePut(func(w http.ResponseWriter, r *http.Request) {
		p := &gotPut{r: r, answer: make(chan func(http.ResponseWriter, *http.Request), 1)}
		got <- p
		select {
		case f := <-p.answer:
			f(w, r)
		case <-end:
		}
	})
	return got
}

func nextPut(t *testing.T, got <-chan *gotPut) *gotPut {
	t.Helper()
	synctest.Wait()
	select {
	case p := <-got:
		return p
	default:
		t.Fatal("no PUT")
		return nil
	}
}

func noPut(t *testing.T, got <-chan *gotPut, where string) {
	t.Helper()
	synctest.Wait()
	select {
	case p := <-got:
		t.Fatalf("%s: a PUT of %s", where, p.r.URL)
	default:
	}
}

type uploadTest struct {
	srv  *fakeserver.Server
	h    *harness
	c    *fakeserver.Conn
	puts <-chan *gotPut
	over bool // Run returned
}

// startUploads signs uid in on a server with uploads, general and other
// joined.
func startUploads(t *testing.T, mut func(*Config)) *uploadTest {
	t.Helper()
	srv := fakeserver.StartMem(t)
	u := &uploadTest{srv: srv, puts: puts(t, srv)}
	u.h = start(t, srv, mut)
	u.c = srv.Accept()
	u.live(t, "guest_1")
	return u
}

func (u *uploadTest) live(t *testing.T, uid string) {
	t.Helper()
	signInUser(t, u.c, uploadServer, uid, generalList)
	u.h.waitState(Live)
	recoverFirst(t, u.c)
	recoverFirst(t, u.c)
}

// reconnect drops the connection and signs uid in again with frame.
func (u *uploadTest) reconnect(t *testing.T, uid, frame string) {
	t.Helper()
	u.c.Close()
	u.h.outbox()
	u.c = u.srv.Accept()
	signInUser(t, u.c, frame, uid, generalNew)
	u.h.waitState(Live)
	resumeGeneral(t, u.c)
}

func (u *uploadTest) send(t *testing.T, p Post) uint64 {
	t.Helper()
	k, err := u.h.s.Send(p)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (u *uploadTest) take(t *testing.T) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := u.c.TryTake("message", "")
	if !ok {
		t.Fatal("no post")
	}
	return f
}

func (u *uploadTest) result(id, path string) {
	u.c.Reply(id, `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload","write_url":"http://localhost/`+path+`"}]}`)
}

func (u *uploadTest) retryAfter(id string) {
	u.c.Send(`{"id":"` + id + `","error":{"code":-32002,"message":"Slow down"}}`)
}

// serveRooms answers what the session asks of the rooms: the listing and
// history.
func (u *uploadTest) serveRooms(t *testing.T) {
	t.Helper()
	for {
		synctest.Wait()
		if rl, ok := u.c.TryTake("room_list", ""); ok {
			u.c.Reply(rl.ID, generalList)
			continue
		}
		hr, ok := u.c.TryTake("history", "")
		if !ok {
			return
		}
		u.c.Reply(hr.ID, `{"more":false,"latest_log_id":"100","history_log_id":"1"}`)
	}
}

func (u *uploadTest) end(t *testing.T) {
	t.Helper()
	u.h.cancel()
	if !u.over {
		u.h.runEnded()
	}
}

// ended are the writes' ends the events so far told.
func (u *uploadTest) ended() []UploadEnd {
	u.h.outbox()
	var ends []UploadEnd
	for _, oc := range u.h.obs {
		ends = append(ends, oc.Uploaded...)
	}
	return ends
}

func (u *uploadTest) oneEnd(t *testing.T) UploadEnd {
	t.Helper()
	ends := u.ended()
	if len(ends) != 1 {
		t.Fatalf("%d ends: %+v", len(ends), ends)
	}
	return ends[0]
}

// signOut ends the session signed out on a new connection.
func (u *uploadTest) signOut(t *testing.T) {
	t.Helper()
	u.signingOut(t)()
}

// signingOut is signOut up to the refusal of the sign-in, which the
// function it returns sends.
func (u *uploadTest) signingOut(t *testing.T) func() {
	t.Helper()
	u.c.Close()
	u.h.outbox()
	n := u.srv.Accept()
	n.SendServer(uploadServer)
	id := n.Expect("auth").ID
	return func() { n.ReplyError(id, proto.CodeDenied, "signed out") }
}

func TestUploadPostFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		if _, err := u.h.s.Send(Post{RoomID: "general"}); !errors.Is(err, ErrEmptyPost) {
			t.Errorf("neither text nor file: %v", err)
		}
		if _, err := u.h.s.Send(Post{RoomID: "general", Files: []PostFile{{Name: "x"}}}); !errors.Is(err, ErrNoFile) {
			t.Errorf("a file not open: %v", err)
		}
		u.send(t, newFile("png").post("general", ""))
		f := u.take(t)
		want := `{"room_id":"general","body":{"text":"","format":"plain","embeds":[{"kind":"upload","title":"shot.png"}]}}`
		if string(f.Params) != want {
			t.Errorf("params %s, want %s", f.Params, want)
		}
		u.c.Reply(f.ID, `{}`)
		p := newFile("png").post("general", "Before the fix:")
		p.Mentions, p.ReplyTo, p.Files[0].Name = []string{"ada"}, "90", "before.png"
		u.send(t, p)
		f = u.take(t)
		want = `{"room_id":"general","body":{"text":"Before the fix:","format":"plain","mentions":["ada"],"embeds":[{"kind":"upload","title":"before.png"}]},"reply_to":{"message_id":"90"}}`
		if string(f.Params) != want {
			t.Errorf("params %s, want %s", f.Params, want)
		}
		u.end(t)
	})
}

func TestUploadTitle(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{"shot.png", "shot.png"},
		{"/home/ada/pics/shot.png", "shot.png"},
		{"../x/y.txt", "y.txt"},
		{"a\u202eb\x07c\n.txt", "ab\x07c\n.txt"}, // what sanitize.Outgoing leaves
		{"/dir/\u202e\u2066", ""},
		{"/dir/", ""},
		{"", ""},
		{"bad\xff.txt", "bad\ufffd.txt"},
	} {
		pp := paramsOf(Post{Files: []PostFile{{Name: tc.name}}})
		if got := pp.Body.Embeds[0].Title; got != tc.want {
			t.Errorf("title of %q is %q, want %q", tc.name, got, tc.want)
		}
		b, err := proto.EncodeRequest("i", proto.MethodMessage, pp)
		if err != nil {
			t.Errorf("%q: %v", tc.name, err)
		}
		if tc.want == "" && strings.Contains(string(b), "title") {
			t.Errorf("%q: %s has a title", tc.name, b)
		}
	}
}

// takenWhenGone checks that what carries no file is still taken by s, whose
// outbox is gone: it gets a key and no error, as before slice M4.2a2.
func takenWhenGone(t *testing.T, s *Session) {
	t.Helper()
	if k, err := s.Send(Post{RoomID: "general", Text: "hi"}); k == 0 || err != nil {
		t.Errorf("a post without a file to a gone outbox: key %d, %v", k, err)
	}
	if k, err := s.SendCommand(Command{RoomID: "general", Text: "/help"}); k == 0 || err != nil {
		t.Errorf("a command to a gone outbox: key %d, %v", k, err)
	}
}

// No write goes to a server reached by ws:// from another machine
// (safeget.ErrNotSecure), so the message is not posted for it either.
func TestUploadNotSecure(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    error
	}{
		{"ws://chat.example/", safeget.ErrNotSecure},
		{"ws://192.168.1.4:8080/ws", safeget.ErrNotSecure},
		{"ws://localhost/", nil},
		{"ws://127.0.0.1:8080/ws", nil},
		{"ws://[::1]/", nil},
		{"wss://chat.example/", nil},
	} {
		t.Run(tc.address, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, err := New(Config{Address: tc.address, Insecure: true})
				if err != nil {
					t.Fatal(err)
				}
				f := newFile("data")
				k, err := s.Send(f.post("general", "look"))
				if !errors.Is(err, tc.want) || (k == 0) != (tc.want != nil) {
					t.Errorf("a file: key %d, %v, want %v", k, err, tc.want)
				}
				f.closed(t, 0, "sent")
				ev, changed := s.ob.snapshot(time.Now())
				if (len(ev.Entries) == 1) != (tc.want == nil) || changed != (tc.want == nil) {
					t.Errorf("a file: changed %v, entries %+v", changed, ev.Entries)
				}
				if k, err := s.Send(Post{RoomID: "general", Text: "hi"}); k == 0 || err != nil {
					t.Errorf("no file: key %d, %v", k, err)
				}
			})
		})
	}
}

// C3: closed exactly once when the outbox is done with it, and not before.
func TestUploadFileClosedOnce(t *testing.T) {
	type env struct {
		u *uploadTest
		f *testFile
		k uint64
	}
	discard := func(t *testing.T, e env) {
		if _, ok := e.u.h.s.DiscardSend(e.k); !ok {
			t.Fatal("not discarded")
		}
	}
	for name, run := range map[string]func(*testing.T, env){
		"a 2xx": func(t *testing.T, e env) {
			e.u.result(e.u.take(t).ID, "w/a")
			e.f.closed(t, 0, "while written")
			nextPut(t, e.u.puts).ok(t)
		},
		"a refusal": func(t *testing.T, e env) {
			e.u.result(e.u.take(t).ID, "w/a")
			nextPut(t, e.u.puts).refuse(413, "too big")
		},
		"a result without an address": func(t *testing.T, e env) {
			e.u.c.Reply(e.u.take(t).ID, `{"message_id":"200"}`)
		},
		"discarded while sending": func(t *testing.T, e env) {
			id := e.u.take(t).ID
			discard(t, e)
			e.f.closed(t, 1, "discarded")
			e.u.result(id, "w/a")
			noPut(t, e.u.puts, "a late result")
		},
		"discarded while unconfirmed": func(t *testing.T, e env) {
			e.u.take(t)
			e.u.c.Close()
			e.u.h.outbox()
			e.f.closed(t, 0, "unconfirmed")
			discard(t, e)
		},
		"discarded after a refusal": func(t *testing.T, e env) {
			e.u.c.ReplyError(e.u.take(t).ID, proto.CodeDenied, "no")
			e.f.closed(t, 0, "failed")
			discard(t, e)
		},
		"discarded in a wait": func(t *testing.T, e env) {
			e.u.retryAfter(e.u.take(t).ID)
			e.f.closed(t, 0, "waiting")
			discard(t, e)
		},
		"discarded while stalled": func(t *testing.T, e env) {
			e.u.take(t)
			time.Sleep(StalledAfter + time.Second)
			e.f.closed(t, 0, "stalled")
			discard(t, e)
		},
		"the session ends during the write": func(t *testing.T, e env) {
			e.u.result(e.u.take(t).ID, "w/a")
			nextPut(t, e.u.puts)
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
		},
		"an ended session's outbox dropped": func(t *testing.T, e env) {
			e.u.c.ReplyError(e.u.take(t).ID, proto.CodeDenied, "no")
			if e.u.h.s.DropOutbox() {
				t.Error("DropOutbox on a running session says it dropped")
			}
			e.f.closed(t, 0, "DropOutbox on a running session")
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
			e.u.h.runEnded()
			e.u.over = true
			e.f.closed(t, 0, "ended, not dropped")
			if !e.u.h.s.DropOutbox() {
				t.Error("DropOutbox on an ended session says it did not")
			}
			e.f.closed(t, 1, "dropped")
			e.u.h.s.DropOutbox()
			late := newFile("late")
			if _, err := e.u.h.s.Send(late.post("general", "")); !errors.Is(err, ErrOutboxGone) {
				t.Errorf("a file sent after the drop: %v", err)
			}
			late.closed(t, 0, "refused after the drop")
			takenWhenGone(t, e.u.h.s)
		},
		"adopted by a session that never ran, then dropped": func(t *testing.T, e env) {
			e.u.take(t)
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
			e.u.h.runEnded()
			e.u.over = true
			s2, err := New(e.u.h.s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := s2.Adopt(e.u.h.s); err != nil {
				t.Fatal(err)
			}
			late := newFile("late")
			if _, err := e.u.h.s.Send(late.post("general", "")); !errors.Is(err, ErrOutboxGone) {
				t.Errorf("a file sent to the session whose outbox was adopted: %v", err)
			}
			late.closed(t, 0, "refused after the adoption")
			takenWhenGone(t, e.u.h.s)
			e.u.h.s.DropOutbox()
			e.f.closed(t, 0, "adopted")
			if !s2.DropOutbox() {
				t.Error("DropOutbox on a session that never ran says it did not")
			}
		},
		"adopted by a session dropped before it ran": func(t *testing.T, e env) {
			e.u.take(t)
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
			e.u.h.runEnded()
			e.u.over = true
			s2, err := New(e.u.h.s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			s2.DropOutbox()
			if err := s2.Adopt(e.u.h.s); err != nil {
				t.Fatal(err)
			}
			late := newFile("late")
			if _, err := s2.Send(late.post("general", "")); err != nil {
				t.Errorf("a file sent to the session that adopted: %v", err)
			}
			late.closed(t, 0, "taken")
			s2.DropOutbox()
			late.closed(t, 1, "dropped")
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				f := newFile("data")
				run(t, env{u, f, u.send(t, f.post("general", ""))})
				f.closed(t, 1, name)
				u.end(t)
			})
		})
	}
	t.Run("discarded before any write", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			first := u.send(t, Post{RoomID: "general", Text: "ahead"})
			f := newFile("data")
			k := u.send(t, f.post("general", ""))
			f.closed(t, 0, "queued")
			if _, ok := u.h.s.DiscardSend(k); !ok {
				t.Fatal("not discarded")
			}
			u.h.s.DiscardSend(first)
			f.closed(t, 1, "discarded")
			u.end(t)
		})
	})
	for name, frame := range map[string]string{"the limit lowered": uploadFrame(`"*/*":{"max_bytes":2}`), "embed:upload gone": noUploadServer} {
		t.Run("discarded while queued, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				send(t, u.h, "general", "ahead")
				takePost(t, u.c, "ahead")
				f := newFile("data")
				k := u.send(t, f.post("general", ""))
				u.c.SendServer(frame)
				f.closed(t, 0, "queued")
				if e := u.h.entryOf(k); e.State != Queued {
					t.Fatalf("not at its turn yet: %+v", e)
				}
				if _, ok := u.h.s.DiscardSend(k); !ok {
					t.Fatal("not discarded")
				}
				f.closed(t, 1, "discarded")
				u.end(t)
			})
		})
	}
	t.Run("discarded while waiting for a join", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("data")
			p := f.post("lab", "")
			p.Join = true
			k := u.send(t, p)
			takeJoin(t, u.c)
			f.closed(t, 0, "joining")
			u.h.s.DiscardSend(k)
			f.closed(t, 1, "discarded")
			u.end(t)
		})
	})
	t.Run("refused by the outbox", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("data")
			var tooLarge *proto.TooLargeError
			if _, err := u.h.s.Send(f.post("general", strings.Repeat("x", proto.MaxFrameSize))); !errors.As(err, &tooLarge) {
				t.Fatalf("Send: %v", err)
			}
			f.closed(t, 0, "refused")
			u.end(t)
		})
	})
}

// C4.
func TestUploadBlockedCloseHoldsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		gate := make(chan struct{})
		t.Cleanup(func() { close(gate) })
		a, b := newFile("a"), newFile("b")
		a.closeGate, b.closeGate = gate, gate
		k := u.send(t, a.post("general", ""))
		u.take(t)
		u.h.s.DiscardSend(k) // returns, or the test hangs
		u.send(t, b.post("general", ""))
		u.c.Reply(u.take(t).ID, `{}`) // no address: closed by the loop's path
		send(t, u.h, "general", "next")
		takePost(t, u.c, "next")
		a.closed(t, 1, "a")
		b.closed(t, 1, "b")
		u.signOut(t)
		u.h.waitState(SignedOut)
		u.h.runEnded()
		u.h.s.DropOutbox()
	})
}

// C5: the same open file is written whole, however its post got through.
func TestUploadSentAgainKeepsTheFile(t *testing.T) {
	for name, run := range map[string]func(*testing.T, *uploadTest, uint64) string{
		"after a drop": func(t *testing.T, u *uploadTest, _ uint64) string {
			id := u.take(t).ID
			u.reconnect(t, "guest_1", uploadServer)
			f := u.take(t)
			if f.ID != id {
				t.Errorf("sent again with %s, want %s", f.ID, id)
			}
			return f.ID
		},
		"a failed one retried": func(t *testing.T, u *uploadTest, k uint64) string {
			u.c.ReplyError(u.take(t).ID, proto.CodeDenied, "no")
			u.h.outbox()
			u.h.s.RetrySend(k)
			return u.take(t).ID
		},
		"retried as another user": func(t *testing.T, u *uploadTest, k uint64) string {
			id := u.take(t).ID
			u.reconnect(t, "guest_2", uploadServer)
			u.c.ReplyError(id, proto.CodeDenied, "stale")
			u.h.outbox()
			u.h.s.RetrySend(k)
			f := u.take(t)
			if f.ID == id {
				t.Errorf("another user's post kept the id %s", id)
			}
			return f.ID
		},
		"adopted": func(t *testing.T, u *uploadTest, _ uint64) string {
			id := u.take(t).ID
			u.signOut(t)
			u.h.waitState(SignedOut)
			u.h.runEnded()
			u.h = adopt(t, u.h)
			u.c = u.srv.Accept()
			u.live(t, "guest_1")
			f := u.take(t)
			if f.ID != id {
				t.Errorf("adopted: id %s, want %s", f.ID, id)
			}
			return f.ID
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				f := newFile("the whole file")
				k := u.send(t, f.post("general", ""))
				u.result(run(t, u, k), "w/a")
				if got := nextPut(t, u.puts).ok(t); got != "the whole file" {
					t.Errorf("the PUT had %q", got)
				}
				f.closed(t, 1, name)
				u.end(t)
			})
		})
	}
	t.Run("its join refused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("the whole file")
			p := f.post("lab", "")
			p.Join = true
			k := u.send(t, p)
			u.c.ReplyError(takeJoin(t, u.c).ID, proto.CodeDenied, "nope")
			if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != JoinRefused {
				t.Fatalf("after the refusal: %+v", e)
			}
			f.closed(t, 0, "failed")
			u.h.s.RetrySend(k)
			u.c.Reply(takeJoin(t, u.c).ID, `{}`)
			u.result(u.take(t).ID, "w/a")
			if got := nextPut(t, u.puts).ok(t); got != "the whole file" {
				t.Errorf("the PUT had %q", got)
			}
			u.end(t)
		})
	})
}

const noUploadServer = guestServer

// C6.
func TestN146_UploadWithoutCapability(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		u.c.SendServer(noUploadServer)
		synctest.Wait()
		f := newFile("data")
		k := u.send(t, f.post("general", "caption"))
		k2 := send(t, u.h, "general", "behind")
		noPost(t, u.c, "without embed:upload")
		e := u.h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != NoUploads || e.MayBePosted || e.Post.Text != "caption" || e.Post.Files[0].File != nil {
			t.Fatalf("never written: %+v %+v", e, e.Failure)
		}
		if !u.h.entryOf(k2).Held {
			t.Error("the next post is not held")
		}
		f.closed(t, 0, "failed")
		u.h.s.RetrySend(k)
		noPost(t, u.c, "retried without it")
		u.c.SendServer(uploadServer)
		synctest.Wait()
		u.h.s.RetrySend(k)
		u.c.Reply(u.take(t).ID, `{}`)
		takePost(t, u.c, "behind")
		u.end(t)
	})
	for name, again := range map[string]func(*testing.T, *uploadTest, uint64){
		"unconfirmed": func(t *testing.T, u *uploadTest, _ uint64) {
			u.reconnect(t, "guest_1", noUploadServer)
		},
		"stalled, retried": func(t *testing.T, u *uploadTest, k uint64) {
			time.Sleep(StalledAfter + time.Second)
			u.c.SendServer(noUploadServer)
			synctest.Wait()
			u.h.s.RetrySend(k)
		},
		"expired, retried": func(t *testing.T, u *uploadTest, k uint64) {
			time.Sleep(ResendWindow + time.Second)
			u.reconnect(t, "guest_1", noUploadServer)
			if e := u.h.entryOf(k); e.Failure == nil || e.Failure.Cause != Expired {
				t.Fatalf("%+v", e)
			}
			u.h.s.RetrySend(k)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				k := u.send(t, newFile("data").post("general", ""))
				u.take(t)
				again(t, u, k)
				noPost(t, u.c, name)
				if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != NoUploads || !e.MayBePosted {
					t.Fatalf("%+v %+v", e, e.Failure)
				}
				u.end(t)
			})
		})
	}
}

// C7.
func TestN106_LimitsBeforeTheWrite(t *testing.T) {
	small := uploadFrame(`"*/*":{"max_bytes":2}`)
	noType := uploadFrame(`"text/plain":{}`)
	refused := func(t *testing.T, u *uploadTest, k uint64, want error) {
		t.Helper()
		noPost(t, u.c, "over the limits")
		e := u.h.entryOf(k)
		if e.State != Failed || e.Failure.Cause != FileRefused || !errors.Is(e.Failure.Limit, want) {
			t.Fatalf("%+v %+v", e, e.Failure)
		}
	}
	lower := func(u *uploadTest, frame string) {
		u.c.SendServer(frame)
		synctest.Wait()
	}
	for name, tc := range map[string]struct {
		frame string
		want  error
	}{"lowered": {small, proto.ErrUploadTooLarge}, "type gone": {noType, proto.ErrUploadType}} {
		t.Run(name+" while it waits", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				send(t, u.h, "general", "ahead")
				k := u.send(t, newFile("data").post("general", ""))
				id := takePost(t, u.c, "ahead").ID
				lower(u, tc.frame)
				u.c.Reply(id, `{}`)
				refused(t, u, k, tc.want)
				u.end(t)
			})
		})
	}
	t.Run("an unanswered write goes again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.send(t, newFile("data").post("general", ""))
			id := u.take(t).ID
			u.reconnect(t, "guest_1", small)
			f := u.take(t)
			if f.ID != id {
				t.Errorf("id %s, want %s", f.ID, id)
			}
			u.end(t)
		})
	})
	t.Run("told to wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			k := u.send(t, newFile("data").post("general", ""))
			u.retryAfter(u.take(t).ID)
			lower(u, small)
			time.Sleep(MinRetryAfter)
			refused(t, u, k, proto.ErrUploadTooLarge)
			u.end(t)
		})
	})
	t.Run("refused and retried", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			k := u.send(t, newFile("data").post("general", ""))
			u.c.ReplyError(u.take(t).ID, proto.CodeDenied, "no")
			lower(u, small)
			u.h.s.RetrySend(k)
			refused(t, u, k, proto.ErrUploadTooLarge)
			u.end(t)
		})
	})
	t.Run("retried as another user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			k := u.send(t, newFile("data").post("general", ""))
			u.take(t)
			u.reconnect(t, "guest_2", small)
			u.h.outbox()
			u.h.s.RetrySend(k)
			refused(t, u, k, proto.ErrUploadTooLarge)
			if !u.h.entryOf(k).MayBePosted {
				t.Error("the first write may have run")
			}
			u.end(t)
		})
	})
	for _, tc := range []struct {
		name, frame string
		cause       FailCause
	}{{"joins first, over the limit", small, FileRefused}, {"joins first, no uploads", noUploadServer, NoUploads}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				lower(u, tc.frame)
				p := newFile("data").post("lab", "")
				p.Join = true
				k := u.send(t, p)
				noJoin(t, u.c, tc.name)
				if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != tc.cause {
					t.Fatalf("%+v %+v", e, e.Failure)
				}
				u.end(t)
			})
		})
	}
}

// C8.
func TestUploadStartsForAResultInAnyState(t *testing.T) {
	for name, run := range map[string]func(*testing.T, *uploadTest, uint64) string{
		"sending": func(t *testing.T, u *uploadTest, _ uint64) string { return u.take(t).ID },
		"stalled": func(t *testing.T, u *uploadTest, k uint64) string {
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			if !u.h.entryOf(k).Stalled {
				t.Fatal("not stalled")
			}
			return id
		},
		"failed by an identity change": func(t *testing.T, u *uploadTest, k uint64) string {
			// Its write is out as the user's ID changes, and a retry of
			// the stalled post fails it.
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
			synctest.Wait()
			u.h.s.RetrySend(k)
			if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
				t.Fatalf("%+v", e)
			}
			return id
		},
		"queued again by a retry_after": func(t *testing.T, u *uploadTest, k uint64) string {
			// Written twice with one id: one answer says to wait, the
			// other is the result.
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			u.h.s.RetrySend(k)
			if got := u.take(t).ID; got != id {
				t.Fatalf("rewritten with %s", got)
			}
			u.retryAfter(id)
			if e := u.h.entryOf(k); e.State != Queued {
				t.Fatalf("%+v", e)
			}
			return id
		},
		"queued again by a retry": func(t *testing.T, u *uploadTest, k uint64) string {
			// Its first write stays open; the later ones are told to wait
			// until it fails. The retry waits out the last delay, queued.
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			u.h.s.RetrySend(k)
			for range MaxRetryAfters {
				u.retryAfter(u.take(t).ID)
				synctest.Wait()
				if u.h.entryOf(k).State != Failed {
					time.Sleep(MinRetryAfter)
				}
			}
			if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != RateLimited {
				t.Fatalf("%+v", e)
			}
			u.h.s.RetrySend(k)
			if e := u.h.entryOf(k); e.State != Queued {
				t.Fatalf("%+v", e)
			}
			return id
		},
		"unconfirmed, then written again": func(t *testing.T, u *uploadTest, k uint64) string {
			// Its result comes on the next connection, to the same id.
			id := u.take(t).ID
			u.c.Close()
			u.h.outbox()
			u.c = u.srv.Accept()
			signInUser(t, u.c, uploadServer, "guest_1", generalNew)
			u.h.waitState(Live)
			if e := u.h.entryOf(k); e.State != Unconfirmed {
				t.Fatalf("%+v", e)
			}
			resumeGeneral(t, u.c)
			u.take(t)
			return id
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				f := newFile("data")
				k := u.send(t, f.post("general", ""))
				id := run(t, u, k)
				u.result(id, "w/a")
				p := nextPut(t, u.puts)
				u.result(id, "w/b")
				noPut(t, u.puts, "a second result")
				p.ok(t)
				if ob := u.h.outbox(); len(ob) != 0 {
					t.Fatalf("still %+v", ob)
				}
				f.closed(t, 1, name)
				u.end(t)
			})
		})
	}
	t.Run("unconfirmed", func(t *testing.T) {
		// Handed to the loop directly: the connection's end marks the post
		// unconfirmed, and no reply is read after it.
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			got := puts(t, srv)
			s, err := New(Config{Address: srv.URL, Agent: "apron-tui/test", DialContext: srv.Dial})
			if err != nil {
				t.Fatal(err)
			}
			s.uploadCtx = t.Context()
			l := &loop{s: s, st: &sessionState{store: store.New(store.Config{})}}
			f := newFile("data")
			if _, err := s.Send(f.post("general", "")); err != nil {
				t.Fatal(err)
			}
			e := s.ob.entries[0]
			e.state = Sending
			e.sent(e.reqID)
			s.outboxLost()
			if e.state != Unconfirmed {
				t.Fatalf("%v", e.state)
			}
			res := `{"message_id":"200","embeds":[{"embed_id":"e","kind":"upload","write_url":"http://localhost/w/a"}]}`
			if !l.outboxReply(e.reqID, jsontext.Value(res), nil) {
				t.Fatal("not taken")
			}
			if body := nextPut(t, got).ok(t); body != "data" {
				t.Errorf("body %q", body)
			}
			f.closed(t, 1, "written")
			if ev, _ := s.ob.snapshot(time.Now()); len(ev.Entries) != 0 || len(ev.Uploaded) != 1 || ev.Uploaded[0].Err != nil {
				t.Errorf("%+v", ev)
			}
		})
	})
	t.Run("two ids", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			k := u.send(t, newFile("data").post("general", ""))
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
			synctest.Wait()
			u.h.s.RetrySend(k) // fails as another user's
			u.h.outbox()
			u.h.s.RetrySend(k) // sent as a new post
			u.serveRooms(t)
			id2 := u.take(t).ID
			if id2 == id {
				t.Fatal("the same id")
			}
			u.result(id, "w/a")
			p := nextPut(t, u.puts)
			u.result(id2, "w/b")
			noPut(t, u.puts, "the other id's result")
			p.ok(t)
			if ends := u.ended(); len(ends) != 1 {
				t.Errorf("ends %+v", ends)
			}
			u.end(t)
		})
	})
}

// C9.
func TestN18_UploadWithoutWriteURL(t *testing.T) {
	for name, result := range map[string]string{
		"no embeds":    `{"message_id":"200"}`,
		"no upload":    `{"message_id":"200","embeds":[{"embed_id":"e","kind":"append","write_url":"http://localhost/w"}]}`,
		"no write_url": `{"message_id":"200","embeds":[{"embed_id":"e","kind":"upload"}]}`,
		"no list":      `{"message_id":"200","embeds":7}`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				f := newFile("data")
				u.send(t, f.post("general", ""))
				hits := u.srv.Hits()
				u.c.Reply(u.take(t).ID, result)
				noPut(t, u.puts, name)
				if end := u.oneEnd(t); !errors.Is(end.Err, safeget.ErrNoWriteURL) || end.MessageID != "200" {
					t.Errorf("%+v", end)
				}
				if u.srv.Hits() != hits {
					t.Error("a request was made")
				}
				f.closed(t, 1, name)
				u.end(t)
			})
		})
	}
}

// C10, C17, C18.
func TestUploadPut(t *testing.T) {
	const path = "w/secret-capability-token"
	hostile := "no\x1b]52;c;eHg=\x07\u202ethanks"
	for _, tc := range []struct {
		name, url string
		serve     func(*testing.T, *gotPut)
		check     func(*testing.T, error)
	}{
		{"written", "http://localhost/" + path, func(t *testing.T, p *gotPut) {
			if p.r.URL.Path != "/"+path || p.r.ContentLength != 4 || p.r.Header.Get("Content-Type") != "image/png" || p.r.Header.Get("Authorization") != "" {
				t.Errorf("%s %d %v", p.r.URL, p.r.ContentLength, p.r.Header)
			}
			if got := p.ok(t); got != "data" {
				t.Errorf("body %q", got)
			}
		}, func(t *testing.T, err error) {
			if err != nil {
				t.Error(err)
			}
		}},
		{"refused", "http://localhost/" + path, func(_ *testing.T, p *gotPut) { p.refuse(413, hostile) }, func(t *testing.T, err error) {
			var r *safeget.RefusedError
			if !errors.As(err, &r) || r.Code != 413 || r.Reason != hostile {
				t.Fatalf("%#v", err)
			}
			if got := err.Error(); got != "the server says 413" {
				t.Errorf("Error() = %q", got)
			}
		}},
		{"another origin", "http://elsewhere.example/" + path, nil, func(t *testing.T, err error) {
			var o *safeget.OtherOriginError
			if !errors.As(err, &o) {
				t.Errorf("%v", err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var log lockedBuffer
				var dials atomic.Int32
				u := startUploads(t, func(c *Config) {
					c.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
					dial := c.DialContext
					c.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
						dials.Add(1)
						return dial(ctx, n, a)
					}
				})
				u.send(t, newFile("data").post("general", ""))
				before := dials.Load()
				u.c.Reply(u.take(t).ID, `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload","write_url":"`+tc.url+`"}]}`)
				if tc.serve != nil {
					tc.serve(t, nextPut(t, u.puts))
				} else {
					noPut(t, u.puts, tc.name)
					if dials.Load() != before {
						t.Error("dialed")
					}
				}
				end := u.oneEnd(t)
				tc.check(t, end.Err)
				want := Upload{Key: 1, RoomID: "general", MessageID: "200", EmbedID: "embed_1", Name: "shot.png", Size: 4}
				if end.Upload != want {
					t.Errorf("%+v, want %+v", end.Upload, want)
				}
				u.end(t)
				said := log.String()
				for _, e := range u.h.obs {
					said += fmt.Sprintf("%+v", e)
					for _, x := range e.Uploaded {
						said += fmt.Sprintf("%+v %v", x.Err, x.Err)
					}
				}
				if strings.Contains(said, "secret-capability") {
					t.Errorf("the write_url's path is told: %s", said)
				}
			})
		})
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// C11, C12.
func TestUploadGoesOnAcrossConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		k := u.send(t, newFile("data").post("general", ""))
		u.result(u.take(t).ID, "w/a")
		p := nextPut(t, u.puts)
		send(t, u.h, "general", "behind")
		u.c.Reply(takePost(t, u.c, "behind").ID, `{}`)
		if _, ok := u.h.s.UploadSent(k, 0); !ok {
			t.Fatal("not running")
		}
		u.c.Close()
		u.h.outbox()
		p.ok(t)
		synctest.Wait()
		// Told between the connections: none is accepted yet.
		if end := u.oneEnd(t); end.Err != nil {
			t.Fatalf("%+v", end)
		}
		send(t, u.h, "general", "queued")
		u.c = u.srv.Accept()
		signInUser(t, u.c, uploadServer, "guest_1", generalNew)
		u.h.waitState(Live)
		resumeGeneral(t, u.c)
		u.c.Reply(takePost(t, u.c, "queued").ID, `{}`)

		// Running across a drop, it ends after the next sign-in.
		k = u.send(t, newFile("data").post("general", ""))
		u.result(u.take(t).ID, "w/c")
		p = nextPut(t, u.puts)
		u.c.Close()
		u.h.outbox()
		u.c = u.srv.Accept()
		signInUser(t, u.c, uploadServer, "guest_1", generalList)
		u.h.waitState(Live)
		u.serveRooms(t)
		if _, ok := u.h.s.UploadSent(k, 0); !ok {
			t.Fatal("stopped by the new sign-in")
		}
		if got := p.ok(t); got != "data" {
			t.Errorf("body %q", got)
		}
		if ends := u.ended(); len(ends) != 2 || ends[1].Key != k || ends[1].Err != nil {
			t.Fatalf("after the next sign-in: %+v", ends)
		}

		k = u.send(t, newFile("data").post("general", ""))
		u.result(u.take(t).ID, "w/b")
		p = nextPut(t, u.puts)
		u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		if _, ok := u.h.s.UploadSent(k, 0); !ok {
			t.Fatal("stopped by a change of the user's ID")
		}
		p.ok(t)
		if ends := u.ended(); len(ends) != 3 || ends[2].Err != nil {
			t.Fatalf("%+v", ends)
		}
		u.end(t)
	})
}

// C13.
func TestUploadStoppedAtTheSessionsEnd(t *testing.T) {
	for name, answered := range map[string]bool{"no answer": false, "answered": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				f := newFile("data")
				k := u.send(t, f.post("general", ""))
				u.result(u.take(t).ID, "w/a")
				p := nextPut(t, u.puts)
				send(t, u.h, "general", "stays")
				takePost(t, u.c, "stays")
				refuse := u.signingOut(t)
				if answered {
					// The answer is there before the session ends.
					p.ok(t)
					synctest.Wait()
				}
				refuse()
				at := time.Now()
				// Events up to the last state.
				for {
					if sc, ok := u.h.next().(StateChanged); ok && sc.State == SignedOut {
						break
					}
				}
				if d := time.Since(at); d > uploadStopWait {
					t.Errorf("took %v", d)
				}
				var ends []UploadEnd
				for _, oc := range u.h.obs {
					ends = append(ends, oc.Uploaded...)
				}
				if len(ends) != 1 || ends[0].Key != k {
					t.Fatalf("before the last state: %+v", ends)
				}
				if answered != (ends[0].Err == nil) || !answered && !errors.Is(ends[0].Err, context.Canceled) {
					t.Errorf("err %v", ends[0].Err)
				}
				u.h.runEnded()
				f.closed(t, 1, name)
				u.h = adopt(t, u.h)
				u.c = u.srv.Accept()
				u.live(t, "guest_1")
				u.h.outbox()
				for _, oc := range u.h.obs {
					if len(oc.Uploads)+len(oc.Uploaded) > 0 {
						t.Errorf("the new session tells of a write: %+v", oc)
					}
				}
				u.end(t)
			})
		})
	}
	t.Run("the program ends with a read that hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("data")
			f.readGate = make(chan struct{})
			u.send(t, f.post("general", ""))
			u.result(u.take(t).ID, "w/a")
			nextPut(t, u.puts)
			at := time.Now()
			u.end(t)
			if d := time.Since(at); d > time.Second {
				t.Errorf("Run took %v", d)
			}
			close(f.readGate)
			f.closed(t, 1, "quit")
		})
	})
	t.Run("sign-out with a read that hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("data")
			f.readGate = make(chan struct{})
			u.send(t, f.post("general", ""))
			u.result(u.take(t).ID, "w/a")
			nextPut(t, u.puts)
			u.signOut(t)
			at := time.Now()
			// The rooms go after the end is told: no signed-out screen
			// waits for a write.
			for {
				e := u.h.next()
				if rl, ok := e.(RoomList); ok && len(rl.Rooms) == 0 {
					break
				}
			}
			told := 0
			for _, oc := range u.h.obs {
				told += len(oc.Uploaded)
			}
			if told != 1 {
				t.Errorf("%d ends told before the rooms went", told)
			}
			u.h.waitState(SignedOut)
			if d := time.Since(at); d > uploadStopWait {
				t.Errorf("took %v", d)
			}
			if end := u.oneEnd(t); !errors.Is(end.Err, context.Canceled) {
				t.Errorf("%v", end.Err)
			}
			close(f.readGate)
			f.closed(t, 1, "signed out")
		})
	})
}

// C13: a session closed for good tells the end of a write before its last
// state too. Only a failure before the first sign-in closes one for good, and
// no post gets a result before it, so the write is put there by hand.
func TestUploadStoppedWhenClosedForGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := startWith(t, srv, nil, func(s *Session) {
			s.ob.uploads = []*upload{{Upload: Upload{Key: 7}}}
		})
		at := time.Now()
		srv.Accept().Notify("user", `{}`) // no Apron server: a permanent failure
		h.waitState(Closed)
		if d := time.Since(at); d > uploadStopWait {
			t.Errorf("took %v", d)
		}
		var ends []UploadEnd
		for _, oc := range h.obs {
			ends = append(ends, oc.Uploaded...)
		}
		if len(ends) != 1 || ends[0].Key != 7 || !errors.Is(ends[0].Err, context.Canceled) {
			t.Errorf("before the last state: %+v", ends)
		}
		h.runEnded()
	})
}

// B10: an answer that comes while the end of the session waits is told as it
// is, and nothing is waited for after it.
func TestUploadStopTellsAnAnswerInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Session{uploadDone: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), uploadStop: func() {}}
		u := &upload{Upload: Upload{Key: 7}}
		s.ob.uploads = []*upload{u}
		at := time.Now()
		go func() {
			time.Sleep(uploadStopWait / 2)
			s.uploadEnded(u, nil)
		}()
		s.stopUploads(t.Context())
		if d := time.Since(at); d != uploadStopWait/2 {
			t.Errorf("waited %v", d)
		}
		ev, _ := s.ob.snapshot(time.Now())
		if len(ev.Uploads) != 0 || len(ev.Uploaded) != 1 || ev.Uploaded[0].Err != nil {
			t.Errorf("%+v", ev)
		}
	})
}

// B10: one that says nothing within the 2 s ends with the context's error,
// and says nothing more when it does.
func TestUploadStopGivesUpAfterTwoSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Session{uploadDone: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), uploadStop: func() {}}
		u := &upload{Upload: Upload{Key: 7}}
		s.ob.uploads = []*upload{u}
		at := time.Now()
		s.stopUploads(t.Context())
		if d := time.Since(at); d != uploadStopWait {
			t.Errorf("waited %v", d)
		}
		s.uploadEnded(u, nil)
		ev, _ := s.ob.snapshot(time.Now())
		if len(ev.Uploads) != 0 || len(ev.Uploaded) != 1 || !errors.Is(ev.Uploaded[0].Err, context.Canceled) {
			t.Errorf("%+v", ev)
		}
	})
}

// C14.
func TestUploadsRunAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		keys := func(us []Upload) (ks []uint64) {
			for _, x := range us {
				ks = append(ks, x.Key)
			}
			return ks
		}
		var ps []*gotPut
		var ks []uint64
		for i := range 3 {
			ks = append(ks, u.send(t, newFile("data").post("general", "")))
			u.result(u.take(t).ID, fmt.Sprint("w/", i))
			ps = append(ps, nextPut(t, u.puts))
			u.h.outbox()
			// The event that confirms the post lists its write.
			i := slices.IndexFunc(u.h.obs, func(oc OutboxChanged) bool {
				return slices.ContainsFunc(oc.Confirmed, func(c Confirmed) bool { return c.Key == ks[len(ks)-1] })
			})
			if i < 0 {
				t.Fatalf("no event confirms the post %d", ks[len(ks)-1])
			}
			if !slices.Equal(keys(u.h.obs[i].Uploads), ks) {
				t.Fatalf("the confirming event lists %+v, want %v", u.h.obs[i].Uploads, ks)
			}
		}
		left := slices.Clone(ks)
		for _, i := range []int{1, 2, 0} {
			seen := len(u.h.obs)
			ps[i].ok(t)
			u.h.outbox()
			left = slices.DeleteFunc(left, func(k uint64) bool { return k == ks[i] })
			oc := u.h.obs[len(u.h.obs)-1]
			if len(u.h.obs) == seen || len(oc.Uploaded) != 1 || oc.Uploaded[0].Key != ks[i] || !slices.Equal(keys(oc.Uploads), left) {
				t.Errorf("after %d ended: %+v %+v", i, oc.Uploads, oc.Uploaded)
			}
		}
		u.end(t)
	})
}

// C15, and M4.2a3's C19: whatever the order of cancel, result, end, drop,
// discard and the session's end, a write has at most one end, is in no later list of the running, and
// its file is closed once.
func TestUploadOrders(t *testing.T) {
	for seed := range uint64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rnd := rand.New(rand.NewPCG(seed, 1))
				u := startUploads(t, nil)
				var files []*testFile
				var keys []uint64
				var ids []string
				var running []*gotPut
				cancelled := map[uint64]bool{}
				takeAll := func() {
					synctest.Wait()
					for {
						f, ok := u.c.TryTake("message", "")
						if !ok {
							break
						}
						ids = append(ids, f.ID)
					}
					for {
						select {
						case p := <-u.puts:
							running = append(running, p)
							continue
						default:
						}
						break
					}
				}
				for range 12 {
					takeAll()
					switch rnd.IntN(7) {
					case 0:
						f := newFile("data")
						files = append(files, f)
						keys = append(keys, u.send(t, f.post([]string{"general", "other"}[rnd.IntN(2)], "")))
					case 1:
						if len(ids) > 0 {
							u.result(ids[rnd.IntN(len(ids))], "w/a")
						}
					case 2:
						if len(running) > 0 {
							i := rnd.IntN(len(running))
							if rnd.IntN(2) == 0 {
								// A cancelled one's body ends early.
								running[i].answer <- func(_ http.ResponseWriter, r *http.Request) {
									_, _ = io.Copy(io.Discard, r.Body)
								}
							} else {
								running[i].refuse(500, "no")
							}
							running = slices.Delete(running, i, i+1)
						}
					case 3:
						if len(keys) > 0 {
							u.h.s.DiscardSend(keys[rnd.IntN(len(keys))])
						}
					case 4:
						u.c.Close()
						u.h.outbox()
						u.c = u.srv.Accept()
						signInUser(t, u.c, uploadServer, "guest_1", generalList)
						u.h.waitState(Live)
					case 5:
						time.Sleep(time.Duration(rnd.IntN(5)) * time.Second)
					case 6:
						if len(keys) > 0 {
							k := keys[rnd.IntN(len(keys))]
							cancelled[k] = u.h.s.CancelUpload(k, 0) || cancelled[k]
						}
					}
					u.serveRooms(t)
				}
				takeAll()
				u.signOut(t)
				u.h.waitState(SignedOut)
				u.h.runEnded()
				u.h.outbox()
				ended := map[uint64]bool{}
				for _, oc := range u.h.obs {
					for _, x := range oc.Uploaded {
						if ended[x.Key] {
							t.Errorf("seed %d: %d ended twice", seed, x.Key)
						}
						ended[x.Key] = true
						if x.Cancelled != cancelled[x.Key] {
							t.Errorf("seed %d: %d cancelled %v, want %v", seed, x.Key, x.Cancelled, cancelled[x.Key])
						}
					}
					for _, x := range oc.Uploads {
						if ended[x.Key] {
							t.Errorf("seed %d: %d runs after its end", seed, x.Key)
						}
					}
				}
				for _, oc := range u.h.obs {
					for _, x := range oc.Uploads {
						if !ended[x.Key] {
							t.Errorf("seed %d: %d never ended", seed, x.Key)
						}
					}
				}
				u.h.s.DropOutbox()
				synctest.Wait()
				for i, f := range files {
					if n := f.closes.Load(); n != 1 {
						t.Errorf("seed %d: file %d closed %d times", seed, i, n)
					}
				}
			})
		})
	}
}

// C16.
func TestUploadSent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		if _, ok := u.h.s.UploadSent(1, 0); ok {
			t.Error("a key with no write")
		}
		size := int64(4 << 20)
		f := &testFile{data: bytes.Repeat([]byte("x"), int(size))}
		p := f.post("general", "")
		uploadBig := uploadFrame(`"*/*":{}`)
		u.c.SendServer(uploadBig)
		synctest.Wait()
		k := u.send(t, p)
		u.result(u.take(t).ID, "w/a")
		put := nextPut(t, u.puts)
		u.h.outbox()
		events := len(u.h.obs)
		read := make(chan struct{})
		done := make(chan struct{})
		put.answer <- func(w http.ResponseWriter, r *http.Request) {
			buf := make([]byte, 64<<10)
			for {
				_, err := r.Body.Read(buf)
				if err != nil {
					break
				}
			}
			close(read)
			<-done
		}
		var last int64
		for {
			n, ok := u.h.s.UploadSent(k, 0)
			if !ok || n < last || n > size {
				t.Fatalf("sent %d after %d, %v", n, last, ok)
			}
			last = n
			synctest.Wait()
			select {
			case <-read:
			default:
				continue
			}
			break
		}
		if n, _ := u.h.s.UploadSent(k, 0); n != size {
			t.Errorf("sent %d of %d", n, size)
		}
		u.h.outbox()
		if len(u.h.obs) != events {
			t.Errorf("%d events while bytes went", len(u.h.obs)-events)
		}
		close(done)
		synctest.Wait()
		if _, ok := u.h.s.UploadSent(k, 0); ok {
			t.Error("still running")
		}
		u.end(t)
	})
}

// M4.2a9, B2: an end names the user whose entry the post was as its result
// came, also where it had been retried as another one before.
func TestUploadEndUser(t *testing.T) {
	for name, want := range map[string]string{"as sent": "guest_1", "retried as another": "ada2"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				k := u.send(t, newFile("data").post("general", ""))
				id := u.take(t).ID
				if want == "ada2" {
					time.Sleep(StalledAfter + time.Second)
					u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
					synctest.Wait()
					u.h.s.RetrySend(k) // fails it: made as another user
					u.h.outbox()
					u.h.s.RetrySend(k) // and sends it as ada2
					u.serveRooms(t)
					id = u.take(t).ID
				}
				u.result(id, "w/a")
				nextPut(t, u.puts).ok(t)
				synctest.Wait()
				if e := u.oneEnd(t); e.User != want {
					t.Errorf("user %q, want %q", e.User, want)
				}
				u.end(t)
			})
		})
	}
}
