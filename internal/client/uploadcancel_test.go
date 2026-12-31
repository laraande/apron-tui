package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/safeget"
)

// The cancel of a write (slice M4.2a3, docs/briefs/M4.2a3.md).

// C17 (B10): the cancel ends the PUT of its key alone, the end is told once
// and as cancelled, the file is closed once, no frame is sent and a next
// message goes; a key with no running write reports false.
func TestN109_CancelSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		if u.h.s.CancelUpload(1, 0) {
			t.Error("a key with no write")
		}
		a, b := newFile("data"), newFile("more")
		ka := u.send(t, a.post("general", ""))
		u.result(u.take(t).ID, "w/a")
		nextPut(t, u.puts)
		kb := u.send(t, b.post("general", ""))
		u.result(u.take(t).ID, "w/b")
		putB := nextPut(t, u.puts)
		if u.h.s.CancelUpload(99, 0) {
			t.Error("an unknown key")
		}
		if !u.h.s.CancelUpload(ka, 0) {
			t.Fatal("the running write is not cancelled")
		}
		synctest.Wait()
		select {
		case <-putB.r.Context().Done():
			t.Error("the other PUT ended")
		default:
		}
		end := u.oneEnd(t)
		if end.Key != ka || !end.Cancelled || !errors.Is(end.Err, context.Canceled) {
			t.Errorf("%+v", end)
		}
		a.closed(t, 1, "cancelled")
		b.closed(t, 0, "the other")
		if u.h.s.CancelUpload(ka, 0) {
			t.Error("an ended key")
		}
		if got := len(u.ended()); got != 1 {
			t.Errorf("%d ends", got)
		}
		for _, m := range []string{"message", "room_list", "history"} {
			if f, ok := u.c.TryTake(m, ""); ok {
				t.Errorf("sent for a cancel: %+v", f)
			}
		}
		send(t, u.h, "general", "next")
		takePost(t, u.c, "next")
		if got := putB.ok(t); got != "more" {
			t.Errorf("body %q", got)
		}
		ends := u.ended()
		if len(ends) != 2 || ends[1].Key != kb || ends[1].Cancelled || ends[1].Err != nil || !ends[1].Taken {
			t.Errorf("%+v", ends)
		}
		u.end(t)
	})
}

// C18 (B7, B8): a cancel at each stage of the write has one end, which says
// whether the whole file was taken and whether an answer came first.
func TestUploadCancelStages(t *testing.T) {
	const size = 4 << 20
	for _, tc := range []struct {
		name string
		size int
		// serve acts on the PUT and returns when the cancel is due.
		dialHangs, readHangs bool
		serve                func(t *testing.T, p *gotPut, done <-chan struct{})
		taken                bool
		ok                   bool
	}{
		{name: "before it connects", size: 4, dialHangs: true},
		{name: "in the middle of the file", size: size, serve: func(_ *testing.T, p *gotPut, done <-chan struct{}) {
			p.answer <- func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.ReadFull(r.Body, make([]byte, 64<<10))
				<-done
			}
		}},
		{name: "all bytes out", size: size, taken: true, serve: func(_ *testing.T, p *gotPut, done <-chan struct{}) {
			p.answer <- func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				<-done
			}
		}},
		{name: "an empty file", size: 0, taken: true, serve: func(*testing.T, *gotPut, <-chan struct{}) {}},
		// The 2xx comes while a read of the file hangs: the write is not
		// ended until that read has had its short wait.
		{name: "the answer's headers are there", size: 4, ok: true, readHangs: true, serve: func(_ *testing.T, p *gotPut, done <-chan struct{}) {
			p.answer <- func(w http.ResponseWriter, _ *http.Request) {
				_ = http.NewResponseController(w).EnableFullDuplex()
				w.Header().Set("Content-Length", "10")
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				<-done
			}
		}},
		{name: "a read of the file that hangs", size: 4, readHangs: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var hang atomic.Bool
				u := startUploads(t, func(c *Config) {
					dial := c.DialContext
					c.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
						if hang.Load() {
							<-ctx.Done()
							return nil, ctx.Err()
						}
						return dial(ctx, n, a)
					}
				})
				u.c.SendServer(uploadFrame(`"*/*":{}`))
				synctest.Wait()
				f := &testFile{data: bytes.Repeat([]byte("x"), tc.size)}
				if tc.readHangs {
					f.readGate = make(chan struct{})
				}
				k := u.send(t, f.post("general", ""))
				hang.Store(tc.dialHangs)
				u.result(u.take(t).ID, "w/a")
				done := make(chan struct{})
				defer close(done)
				if !tc.dialHangs {
					p := nextPut(t, u.puts)
					if tc.serve != nil {
						tc.serve(t, p, done)
					}
				}
				synctest.Wait()
				at := time.Now()
				if !u.h.s.CancelUpload(k, 0) {
					t.Fatal("no write runs")
				}
				for len(u.ended()) == 0 && time.Since(at) < 5*time.Second {
					time.Sleep(100 * time.Millisecond)
				}
				end := u.oneEnd(t)
				if d := time.Since(at); d > 2*time.Second {
					t.Errorf("took %v", d)
				}
				if !end.Cancelled || end.Taken != tc.taken {
					t.Errorf("cancelled %v, taken %v, want %v", end.Cancelled, end.Taken, tc.taken)
				}
				if tc.ok != (end.Err == nil) || !tc.ok && !errors.Is(end.Err, context.Canceled) {
					t.Errorf("err %v", end.Err)
				}
				if tc.readHangs {
					close(f.readGate)
				}
				f.closed(t, 1, tc.name)
				if tc.dialHangs {
					noPut(t, u.puts, tc.name)
				}
				u.end(t)
			})
		})
	}
}

// C18 (B7): a cancel right before the session ends, and one right after it
// began to stop its writes, each give one end, told as cancelled.
func TestUploadCancelAsTheSessionEnds(t *testing.T) {
	t.Run("right before a sign-out", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			f := newFile("data")
			k := u.send(t, f.post("general", ""))
			u.result(u.take(t).ID, "w/a")
			nextPut(t, u.puts)
			refuse := u.signingOut(t)
			if !u.h.s.CancelUpload(k, 0) {
				t.Fatal("no write runs")
			}
			refuse()
			u.h.waitState(SignedOut)
			if end := u.oneEnd(t); !end.Cancelled || !errors.Is(end.Err, context.Canceled) {
				t.Errorf("%+v", end)
			}
			f.closed(t, 1, "signed out")
			u.end(t)
		})
	})
	for name, silent := range map[string]bool{"the write ends": false, "the write says nothing": true} {
		t.Run("after a sign-out began, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := &Session{uploadDone: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), uploadStop: func() {}}
				cancelled := false
				w := &upload{Upload: Upload{Key: 7}, cancel: func() { cancelled = true }}
				s.ob.uploads = []*upload{w}
				done := make(chan struct{})
				go func() { s.stopUploads(t.Context()); close(done) }()
				synctest.Wait()
				if !s.CancelUpload(7, 0) || !cancelled {
					t.Fatal("no write runs")
				}
				if !silent {
					s.uploadEnded(w, safeget.ErrNoAnswer)
				}
				<-done
				s.uploadEnded(w, nil)
				ev, _ := s.ob.snapshot(time.Now())
				if len(ev.Uploaded) != 1 || !ev.Uploaded[0].Cancelled || ev.Uploaded[0].Err == nil {
					t.Errorf("%+v", ev.Uploaded)
				}
				if s.CancelUpload(7, 0) {
					t.Error("an ended write")
				}
			})
		})
	}
}
