package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The server's word on a file, and the cleanup after it (slice M4.2a8,
// docs/briefs/M4.2a8.md).

// cleanFrame is uploadServer with edit.
var cleanFrame = strings.Replace(uploadServer, `"command",`, `"command","edit",`, 1)

// The embeds of message 200 as its snapshots have them.
const (
	eOurs = `{"embed_id":"embed_1","kind":"upload","title":"shot.png"}`
	eCame = `{"embed_id":"embed_1","kind":"upload","title":"shot.png","url":"http://localhost/f"}`
)

// snap200 is a snapshot of message 200 by guest_1 with the body members body.
func snap200(lg, room, body string) string {
	return `{"message_id":"200","log_id":"` + lg + `","room_id":"` + room + `","from":{"user_id":"guest_1"},"body":{` + body + `}}`
}

// listAt is generalList with general's newest record at lg.
func listAt(lg string) string {
	return strings.Replace(generalList, `"latest_log_id":"100"`, `"latest_log_id":"`+lg+`"`, 1)
}

// noHeads is generalList as a server without history sends it: no record
// says where its room's log is (§4.3.3).
const noHeads = `{"joined":[{"room_id":"general","title":"General"},{"room_id":"other","title":"Other"}]}`

// movedHere is snapshot, moved from general.
func movedHere(snapshot string) string {
	return strings.Replace(snapshot, `"from"`, `"prev_room_id":"general","from"`, 1)
}

func embeds(e ...string) string { return `"text":"","embeds":[` + strings.Join(e, ",") + `]` }

// startClean signs guest_1 in on a server with frame, general and other
// joined and recovered.
func startClean(t *testing.T, frame string, mut func(*Config)) *uploadTest {
	t.Helper()
	u := startUploads(t, mut)
	if frame != uploadServer {
		u.c.SendServer(frame)
		synctest.Wait()
	}
	return u
}

func (u *uploadTest) show(snapshot string) {
	u.c.Notify("message", snapshot)
	synctest.Wait()
}

// posted sends a file with caption and answers its result, and returns the
// key and the PUT.
func (u *uploadTest) posted(t *testing.T, caption string) (uint64, *gotPut) {
	t.Helper()
	k := u.send(t, newFile("png").post("general", caption))
	u.result(u.take(t).ID, "w/a")
	return k, nextPut(t, u.puts)
}

// failed posts a file with no caption, shows its message and has the write
// refused.
func (u *uploadTest) failed(t *testing.T) uint64 {
	t.Helper()
	k, p := u.posted(t, "")
	u.show(snap200("200", "general", embeds(eOurs)))
	p.refuse(413, "too big")
	synctest.Wait()
	return k
}

// dues are the deletions due as the latest event says.
func (u *uploadTest) dues() []Due {
	u.h.outbox()
	if len(u.h.obs) == 0 {
		return nil
	}
	return u.h.obs[len(u.h.obs)-1].Due
}

func (u *uploadTest) came() []uint64 {
	u.h.outbox()
	var ks []uint64
	for _, oc := range u.h.obs {
		for _, c := range oc.Came {
			ks = append(ks, c.Key)
		}
	}
	return ks
}

// ask asks for every deletion that is due, as the UI does.
func (u *uploadTest) ask() (n int) {
	for _, d := range u.dues() {
		if _, ok := u.h.s.DeleteEmptied(d.Key); ok {
			n++
		}
	}
	synctest.Wait()
	return n
}

// serveRoomsAt answers each room's recovery with nothing new, the newest
// record of the log at lg.
func (u *uploadTest) serveRoomsAt(lg string) {
	for {
		synctest.Wait()
		hr, ok := u.c.TryTake("history", "")
		if !ok {
			return
		}
		u.c.Reply(hr.ID, `{"more":false,"latest_log_id":"`+lg+`","history_log_id":"1"}`)
	}
}

// deletion takes the delete frame the client wrote.
func (u *uploadTest) deletion(t *testing.T) fakeserver.Frame {
	t.Helper()
	synctest.Wait()
	f, ok := u.c.TryTake("message", `{"deleted":true}`)
	if !ok {
		t.Fatal("no delete frame")
	}
	return f
}

func (u *uploadTest) noFrame(t *testing.T, where string) {
	t.Helper()
	synctest.Wait()
	if f, ok := u.c.TryTake("message", ""); ok {
		t.Errorf("%s: sent %s", where, f.Raw)
	}
}

// cleanups are the outbox's cleanup entries.
func (u *uploadTest) cleanups() []OutboxEntry {
	var out []OutboxEntry
	for _, e := range u.h.outbox() {
		if e.Save != nil && e.Save.Cleanup {
			out = append(out, e)
		}
	}
	return out
}

// waitedFor reports whether the connection still waits for an answer to the
// request id: another request can't take the id then.
func (u *uploadTest) waitedFor(id string) bool {
	var err error
	done := make(chan struct{})
	u.h.s.cmds <- func(l *loop) {
		_, err = l.conn.Start(l.ctx, id, "ping", struct{}{})
		close(done)
	}
	<-done
	return errors.Is(err, proto.ErrIDInUse)
}

// noneFailed checks that no event showed a cleanup as failed.
func (u *uploadTest) noneFailed(t *testing.T) {
	t.Helper()
	u.h.outbox()
	for _, oc := range u.h.obs {
		for _, e := range oc.Entries {
			if e.Save != nil && e.Save.Cleanup && e.State == Failed {
				t.Errorf("a cleanup shows as failed: %+v", e)
			}
		}
	}
}

// C1: the message's snapshot tells that a failed write's file came.
func TestN109_LaterSnapshotTakesFailureBack(t *testing.T) {
	other := `{"embed_id":"embed_9","kind":"upload","url":"http://localhost/o"}`
	for name, tc := range map[string]struct {
		result string
		shows  []string
		came   bool
	}{
		"its url":                {shows: []string{snap200("201", "general", embeds(eCame))}, came: true},
		"with other uploads":     {shows: []string{snap200("201", "general", embeds(other, eCame))}, came: true},
		"another upload's url":   {shows: []string{snap200("201", "general", embeds(other, eOurs))}},
		"moved to another room":  {shows: []string{movedHere(snap200("201", "other", embeds(eCame)))}, came: true},
		"without url":            {shows: []string{snap200("201", "general", embeds(eOurs))}},
		"an older one":           {shows: []string{snap200("199", "general", embeds(eCame))}},
		"the same again":         {shows: []string{snap200("200", "general", embeds(eCame))}},
		"no embed_id, one":       {result: "none", shows: []string{snap200("201", "general", embeds(eCame))}, came: true},
		"no embed_id, of two":    {result: "none", shows: []string{snap200("201", "general", embeds(other, eCame))}},
		"said once, then gone":   {shows: []string{snap200("201", "general", embeds(eCame)), snap200("202", "general", embeds()), snap200("203", "general", embeds(eCame))}, came: true},
		"then the url's missing": {shows: []string{snap200("201", "general", embeds()), snap200("202", "general", embeds(eCame))}, came: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				k := u.send(t, newFile("png").post("general", ""))
				f := u.take(t)
				if tc.result == "none" {
					u.c.Reply(f.ID, `{"message_id":"200","embeds":[{"kind":"upload","write_url":"http://localhost/w"}]}`)
				} else {
					u.result(f.ID, "w/a")
				}
				p := nextPut(t, u.puts)
				u.show(snap200("200", "general", embeds(eOurs)))
				p.refuse(413, "too big")
				synctest.Wait()
				for _, s := range tc.shows {
					u.show(s)
				}
				var want []uint64
				if tc.came {
					want = []uint64{k}
				}
				if got := u.came(); !slices.Equal(got, want) {
					t.Errorf("came %v, want %v", got, want)
				}
				if e := u.oneEnd(t); e.Came {
					t.Error("the end says the file was there")
				}
				u.end(t)
			})
		})
	}
}

// C1: a recovery brings the snapshot too.
func TestUploadOutcomeCameByRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startClean(t, cleanFrame, nil)
		k := u.failed(t)
		u.c.Close()
		u.h.outbox()
		u.c = u.srv.Accept()
		signInUser(t, u.c, cleanFrame, "guest_1", listAt("201"))
		u.h.waitState(Live)
		hr := u.c.Take("history", `{"room_id":"general"}`)
		u.c.Reply(hr.ID, page("201", "201", false, "201", "1", snap200("201", "general", embeds(eCame))))
		synctest.Wait()
		if got := u.came(); !slices.Equal(got, []uint64{k}) {
			t.Errorf("came %v", got)
		}
		u.end(t)
	})
}

// C2: a write that is not followed deletes nothing later.
func TestUploadOutcomeNotFollowed(t *testing.T) {
	gone := snap200("202", "general", embeds())
	for name, run := range map[string]func(*testing.T, *uploadTest){
		"a 2xx": func(t *testing.T, u *uploadTest) {
			_, p := u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			p.ok(t)
		},
		"a result with no usable message_id": func(t *testing.T, u *uploadTest) {
			u.send(t, newFile("png").post("general", ""))
			u.c.Reply(u.take(t).ID, `{"message_id":"abc","embeds":[{"embed_id":"embed_1","kind":"upload","write_url":"http://localhost/w"}]}`)
			u.show(snap200("200", "general", embeds(eOurs)))
			nextPut(t, u.puts).refuse(413, "too big")
		},
		"deleted while the write ran": func(t *testing.T, u *uploadTest) {
			_, p := u.posted(t, "")
			u.show(strings.Replace(snap200("201", "general", `"text":""`), `"from"`, `"deleted":true,"from"`, 1))
			p.refuse(413, "too big")
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				run(t, u)
				synctest.Wait()
				u.show(gone)
				if d := u.dues(); len(d) != 0 {
					t.Errorf("due %v", d)
				}
				if n := len(u.h.s.ob.followed); n != 0 {
					t.Errorf("%d followed", n)
				}
				u.end(t)
			})
		})
	}
	t.Run("cancelled too late", func(t *testing.T) {
		var ob outbox
		ob.finish(&upload{Upload: Upload{Key: 1, MessageID: "200"}, cancelled: true}, nil)
		if len(ob.followed) != 0 || !ob.uploaded[0].Cancelled {
			t.Errorf("followed %d, ended %+v", len(ob.followed), ob.uploaded)
		}
	})
}

// C5: a file the snapshot shows as the end is told is no failure.
func TestUploadOutcomeThereAlready(t *testing.T) {
	for name, tc := range map[string]struct {
		cancel, between bool
	}{"a failure": {}, "a cancel": {cancel: true}, "told between connections": {between: true}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				k, p := u.posted(t, "")
				u.show(snap200("201", "general", embeds(eCame)))
				if tc.between {
					u.c.Close()
					u.h.outbox()
				}
				if tc.cancel {
					u.h.s.CancelUpload(k, 0)
				} else {
					p.refuse(413, "too big")
				}
				synctest.Wait()
				if e := u.oneEnd(t); !e.Came || e.Cancelled != tc.cancel {
					t.Errorf("end %+v", e)
				}
				if got := u.came(); len(got) != 0 {
					t.Errorf("came %v", got)
				}
				u.end(t)
			})
		})
	}
	// A file that comes later for a cancelled write is told by its key, and
	// the UI, which has no row, says nothing of it.
	t.Run("later, after a cancel", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			k, _ := u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			u.h.s.CancelUpload(k, 0)
			synctest.Wait()
			u.show(snap200("201", "general", embeds(eCame)))
			if e := u.oneEnd(t); e.Came {
				t.Errorf("end %+v", e)
			}
			if got := u.came(); !slices.Equal(got, []uint64{k}) {
				t.Errorf("came %v", got)
			}
			u.end(t)
		})
	})
}

// C6: with a caption nothing is sent, also where the write never started.
func TestUploadOutcomeCaptionKept(t *testing.T) {
	for name, result := range map[string]string{
		"refused":        "",
		"never started":  `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload"}]}`,
		"another origin": `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload","write_url":"http://other.example/w"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.send(t, newFile("png").post("general", "the caption"))
				f := u.take(t)
				if result == "" {
					u.result(f.ID, "w/a")
					nextPut(t, u.puts).refuse(413, "too big")
				} else {
					u.c.Reply(f.ID, result)
				}
				u.show(snap200("200", "general", `"text":"the caption","embeds":[`+eOurs+`]`))
				u.show(snap200("201", "general", `"text":"the caption","embeds":[]`))
				if d := u.dues(); len(d) != 0 {
					t.Errorf("due %v", d)
				}
				u.noFrame(t, name)
				// The red row stays: its failure is told once, and nothing
				// takes it back.
				if e := u.oneEnd(t); e.Err == nil || e.Came || len(u.came()) != 0 {
					t.Errorf("end %+v, came %v", e, u.came())
				}
				u.end(t)
			})
		})
	}
}

// C7 (item 6a): an empty message is deleted once, and when it should be.
func TestN106_EmptiedMessageDeleted(t *testing.T) {
	var noDial atomic.Bool
	var blockDial atomic.Bool
	dialer := func(c *Config) {
		old := c.DialContext
		c.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			switch {
			case noDial.Load():
				return nil, errors.New("no route")
			case blockDial.Load():
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return old(ctx, network, address)
		}
	}
	gone := snap200("202", "general", embeds())
	// atOnce: the write never started, so the deletion is due while the
	// snapshot still has the upload.
	for name, tc := range map[string]struct {
		atOnce bool
		run    func(*testing.T, *uploadTest)
	}{
		"a refusal": {run: func(t *testing.T, u *uploadTest) { u.failed(t) }},
		"no answer": {run: func(t *testing.T, u *uploadTest) {
			_, p := u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			p.answer <- func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
		}},
		"a cancel in the middle": {run: func(t *testing.T, u *uploadTest) {
			k, _ := u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			u.h.s.CancelUpload(k, 0)
		}},
		"no write_url": {atOnce: true, run: func(t *testing.T, u *uploadTest) {
			u.send(t, newFile("png").post("general", ""))
			u.c.Reply(u.take(t).ID, `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload"}]}`)
			u.show(snap200("200", "general", embeds(eOurs)))
		}},
		"another origin": {atOnce: true, run: func(t *testing.T, u *uploadTest) {
			u.send(t, newFile("png").post("general", ""))
			u.c.Reply(u.take(t).ID, `{"message_id":"200","embeds":[{"embed_id":"embed_1","kind":"upload","write_url":"http://other.example/w"}]}`)
			u.show(snap200("200", "general", embeds(eOurs)))
		}},
		"a failed dial": {atOnce: true, run: func(t *testing.T, u *uploadTest) {
			u.send(t, newFile("png").post("general", ""))
			f := u.take(t)
			noDial.Store(true)
			u.result(f.ID, "w/a")
			u.show(snap200("200", "general", embeds(eOurs)))
		}},
		"a cancel before the headers": {atOnce: true, run: func(t *testing.T, u *uploadTest) {
			k := u.send(t, newFile("png").post("general", ""))
			f := u.take(t)
			blockDial.Store(true)
			u.result(f.ID, "w/a")
			u.show(snap200("200", "general", embeds(eOurs)))
			u.h.s.CancelUpload(k, 0)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				noDial.Store(false)
				blockDial.Store(false)
				u := startClean(t, cleanFrame, dialer)
				tc.run(t, u)
				synctest.Wait()
				if !tc.atOnce {
					if d := u.dues(); len(d) != 0 {
						t.Errorf("due while the snapshot has the upload: %v", d)
					}
					u.show(gone)
				}
				if n := u.ask(); n != 1 {
					t.Fatalf("asked %d times, due %v", n, u.dues())
				}
				u.deletion(t)
				if n := u.ask(); n != 0 {
					t.Error("asked again")
				}
				u.show(snap200("203", "general", embeds()))
				if d := u.dues(); len(d) != 0 {
					t.Errorf("due again: %v", d)
				}
				u.noFrame(t, name)
				u.end(t)
			})
		})
	}
	// The session's end: the write is stopped, and the next session of the
	// same user deletes the message.
	t.Run("the session's end", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			n := u.again(t, cleanFrame, "guest_1")
			n.show(snap200("202", "general", embeds()))
			if asked := n.ask(); asked != 1 {
				t.Fatalf("asked %d", asked)
			}
			n.deletion(t)
			n.end(t)
		})
	})
}

// again ends u's session signed out and starts another that adopts its
// outbox, signed in as uid.
func (u *uploadTest) again(t *testing.T, frame, uid string) *uploadTest {
	t.Helper()
	u.signOut(t)
	synctest.Wait()
	u.h.outbox()
	n := &uploadTest{srv: u.srv, puts: u.puts}
	n.h = startWith(t, u.srv, nil, func(s *Session) {
		if err := s.Adopt(u.h.s); err != nil {
			t.Fatal(err)
		}
	})
	n.c = u.srv.Accept()
	signInUser(t, n.c, frame, uid, generalList)
	n.h.waitState(Live)
	recoverFirst(t, n.c)
	recoverFirst(t, n.c)
	return n
}

// C8: what keeps a message, and what does not.
func TestUploadOutcomeEmpty(t *testing.T) {
	for name, tc := range map[string]struct {
		body, more string
		deleted    bool
	}{
		"nothing":             {body: embeds(), deleted: true},
		"no body members":     {body: ``, deleted: true},
		"text":                {body: `"text":"hi","embeds":[]`},
		"white space":         {body: `"text":" \n","embeds":[]`},
		"another embed":       {body: embeds(`{"kind":"card"}`)},
		"another upload":      {body: embeds(`{"embed_id":"embed_9","kind":"upload"}`)},
		"an unreadable one":   {body: embeds(`7`)},
		"a reply":             {body: embeds(), more: `"reply_to":{"message_id":"90"},`, deleted: true},
		"reactions, a thread": {body: embeds(), more: `"reactions":{"+1":["u"]},"thread_room_id":"t1",`, deleted: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.failed(t)
				u.show(strings.Replace(snap200("201", "general", tc.body), `"from"`, tc.more+`"from"`, 1))
				if got := u.ask() == 1; got != tc.deleted {
					t.Errorf("deleted %v, want %v", got, tc.deleted)
				}
				if tc.deleted {
					// C9: the frame.
					want := `{"message_id":"200","room_id":"general","deleted":true}`
					if strings.Contains(tc.more, "reply_to") {
						want = `{"message_id":"200","room_id":"general","reply_to":{"message_id":"90"},"deleted":true}`
					}
					if f := u.deletion(t); string(f.Params) != want {
						t.Errorf("params %s, want %s", f.Params, want)
					}
				}
				u.end(t)
			})
		})
	}
}

// blocked puts a failed text post ahead in general, so that a cleanup waits
// behind it, and returns its key.
func (u *uploadTest) blocked(t *testing.T) uint64 {
	t.Helper()
	k := u.send(t, Post{RoomID: "general", Text: "stuck"})
	u.c.ReplyError(u.take(t).ID, proto.CodeDenied, "no")
	synctest.Wait()
	return k
}

// C9: a message that is no longer empty as the deletion's turn comes gets
// no frame.
func TestUploadOutcomeLookedAtAgain(t *testing.T) {
	for name, body := range map[string]string{
		"text":          `"text":"hi"`,
		"another embed": embeds(`{"kind":"card"}`),
		"its file":      embeds(eCame),
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				k := u.failed(t)
				u.show(snap200("201", "general", embeds()))
				head := u.blocked(t)
				if u.ask() != 1 {
					t.Fatal("not asked")
				}
				u.noFrame(t, "behind the failed post")
				u.show(snap200("202", "general", body))
				u.h.s.DiscardSend(head)
				u.noFrame(t, name)
				if c := u.cleanups(); len(c) != 0 {
					t.Errorf("cleanups %+v", c)
				}
				if name == "its file" && !slices.Equal(u.came(), []uint64{k}) {
					t.Errorf("came %v", u.came())
				}
				u.noneFailed(t)
				u.end(t)
			})
		})
	}
}

// C9: the frame names the room the message is in now, moved before the
// deletion was asked for or while it waited.
func TestUploadOutcomeCurrentRoom(t *testing.T) {
	want := `{"message_id":"200","room_id":"other","deleted":true}`
	for _, queued := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			gone := movedHere(snap200("202", "other", embeds()))
			if queued {
				u.show(snap200("201", "general", embeds()))
				head := u.blocked(t)
				u.ask()
				u.show(gone)
				u.noFrame(t, "behind the failed post")
				u.h.s.DiscardSend(head)
			} else {
				u.show(gone)
				u.ask()
			}
			if f := u.deletion(t); string(f.Params) != want {
				t.Errorf("queued %v: params %s, want %s", queued, f.Params, want)
			}
			u.end(t)
		})
	}
}

// C10: what the deletion waits for.
func TestUploadOutcomeWaits(t *testing.T) {
	gone := snap200("201", "general", embeds())
	t.Run("the connection and the recovery, and the same user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			_, p := u.posted(t, "")
			u.show(snap200("200", "general", embeds(eOurs)))
			u.c.Close()
			u.h.outbox()
			p.refuse(413, "too big")
			synctest.Wait()
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due between connections: %v", d)
			}
			u.c = u.srv.Accept()
			signInUser(t, u.c, cleanFrame, "guest_2", generalList)
			u.h.waitState(Live)
			u.serveRooms(t)
			u.show(gone)
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due as another user: %v", d)
			}
			u.c.Close()
			u.h.outbox()
			u.c = u.srv.Accept()
			signInUser(t, u.c, cleanFrame, "guest_1", listAt("202"))
			u.h.waitState(Live)
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due before the recovery: %v", d)
			}
			u.serveRooms(t)
			if u.ask() != 1 {
				t.Fatalf("not due: %v", u.dues())
			}
			u.deletion(t)
			if _, ok := u.c.TryTake("room_join", ""); ok {
				t.Error("joined a room")
			}
			u.end(t)
		})
	})
	t.Run("a room not joined", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.show(movedHere(snap200("201", "elsewhere", embeds())))
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due in a room not joined: %v", d)
			}
			if _, ok := u.c.TryTake("room_join", ""); ok {
				t.Error("joined a room")
			}
			// Joined later: what came before says nothing of the records
			// missed meanwhile, and the page loaded is past them.
			u.c.Notify("room_update", `{"joined":[{"room_id":"elsewhere","title":"E","log_id":"300","latest_log_id":"300","history_log_id":"1"}]}`)
			hr := u.c.Take("history", `{"room_id":"elsewhere"}`)
			u.c.Reply(hr.ID, page("300", "300", true, "300", "1", m("300", "300", "elsewhere")))
			synctest.Wait()
			if _, held := u.h.s.st.store.Message(200); !held {
				t.Fatal("the message is not held")
			}
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due from before the join: %v", d)
			}
			u.show(snap200("301", "elsewhere", embeds()))
			if d := u.dues(); len(d) != 1 {
				t.Errorf("not due once joined and shown again: %v", d)
			}
			u.end(t)
		})
	})
	// The result of a post made as one user, under an id that a retry as
	// another replaced: the message is the first user's.
	t.Run("a message of another user", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			k := u.send(t, newFile("png").post("general", ""))
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			u.c.Notify("user", `{"you":{"user_id":"guest_2"},"old":{"user_id":"guest_1"}}`)
			synctest.Wait()
			u.h.s.RetrySend(k) // fails as another user's
			u.h.outbox()
			u.h.s.RetrySend(k) // sent as a new post
			u.serveRooms(t)
			u.take(t)
			u.result(id, "w/a")
			nextPut(t, u.puts).refuse(413, "too big")
			u.show(gone)
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due as another user: %v", d)
			}
			u.end(t)
		})
	})
	t.Run("a room left and joined again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.c.Notify("room_update", `{"left":[{"room_id":"general"}]}`)
			synctest.Wait()
			if _, held := u.h.s.st.store.Message(200); held {
				t.Fatal("held after the leave")
			}
			u.c.Notify("room_update", `{"joined":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"100","history_log_id":"1"}]}`)
			u.serveRooms(t)
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due with no snapshot: %v", d)
			}
			u.show(gone)
			if u.ask() != 1 {
				t.Fatalf("not due: %v", u.dues())
			}
			u.deletion(t)
			u.end(t)
		})
	})
	t.Run("a server without rooms", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.c.SendServer(strings.Replace(cleanFrame, `"rooms",`, "", 1))
			synctest.Wait()
			u.failed(t)
			u.show(gone)
			if u.ask() != 1 {
				t.Fatalf("not due: %v", u.dues())
			}
			u.deletion(t)
			u.end(t)
		})
	})
	// A snapshot from before a drop, in a room that did not recover since.
	noHistory := strings.Replace(cleanFrame, `"history",`, "", 1)
	for name, tc := range map[string]struct {
		frame, rooms string
		fail         bool
	}{"no history": {frame: noHistory, rooms: noHeads}, "a failed recovery": {frame: cleanFrame, rooms: listAt("201"), fail: true}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				if tc.frame != cleanFrame {
					u.c.SendServer(tc.frame)
					synctest.Wait()
				}
				_, p := u.posted(t, "")
				u.show(snap200("200", "general", embeds()))
				u.c.Close()
				u.h.outbox()
				p.refuse(413, "too big")
				u.c = u.srv.Accept()
				signInUser(t, u.c, tc.frame, "guest_1", tc.rooms)
				u.h.waitState(Live)
				if tc.fail {
					hr := u.c.Take("history", `{"room_id":"general"}`)
					u.c.ReplyError(hr.ID, proto.CodeDenied, "no")
					synctest.Wait()
				}
				if _, held := u.h.s.st.store.Message(200); !held {
					t.Fatal("the message is not held")
				}
				if d := u.dues(); len(d) != 0 {
					t.Errorf("due from before the drop: %v", d)
				}
				u.noFrame(t, name)
				// A snapshot that comes on this connection is current, but
				// not while the room's recovery failed.
				u.show(snap200("202", "general", embeds()))
				if tc.fail {
					if d := u.dues(); len(d) != 0 {
						t.Errorf("due with the recovery failed: %v", d)
					}
				} else {
					if u.ask() != 1 {
						t.Errorf("not due: %v", u.dues())
					}
				}
				u.end(t)
			})
		})
	}
	t.Run("no edit, for good", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil) // uploadServer has no edit
			u.failed(t)
			u.show(gone)
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due without edit: %v", d)
			}
			u.c.SendServer(cleanFrame)
			synctest.Wait()
			u.show(snap200("202", "general", embeds()))
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due after edit came: %v", d)
			}
			u.end(t)
		})
	})
}

// missed has the server report records of general up to 500 that it did not
// deliver on this connection: a second recovery starts.
func (u *uploadTest) missed() {
	u.c.Notify("room_update", `{"updated":[{"room_id":"general","title":"General","log_id":"100","latest_log_id":"500","history_log_id":"1"}]}`)
	synctest.Wait()
}

// capped answers that recovery: it stops at its page limit after 300, and
// its newest page begins at 401. A gap lies between them.
func (u *uploadTest) capped() {
	hr := u.c.Take("history", `{"room_id":"general","after":"202"}`)
	u.c.Reply(hr.ID, page("202", "300", true, "500", "1"))
	hr = u.c.Take("history", `{"room_id":"general","before":"500"}`)
	u.c.Reply(hr.ID, page("401", "500", true, "500", "1"))
	synctest.Wait()
}

// caughtUp answers that recovery in full: no gap is left.
func (u *uploadTest) caughtUp() {
	hr := u.c.Take("history", `{"room_id":"general","after":"202"}`)
	u.c.Reply(hr.ID, page("202", "500", false, "500", "1"))
	synctest.Wait()
}

// overflows shows first and then so many edits of another message, up to
// from+BufferMax, that general's buffer is dropped with all of them (V-P-4).
func (u *uploadTest) overflows(first string, from int) {
	u.c.Notify("message", first)
	for i := range BufferMax {
		u.c.Notify("message", m("300", strconv.Itoa(from+1+i), "general"))
		if i%100 == 0 {
			u.h.outbox()
		}
	}
	u.h.outbox()
}

// toThread joins the thread t1, which is not opened, and moves the message
// into it.
func (u *uploadTest) toThread() {
	u.c.Notify("room_update", `{"joined":[{"room_id":"t1","title":"T","parent_room_id":"general","log_id":"202","latest_log_id":"202","history_log_id":"1"}]}`)
	synctest.Wait()
	u.show(movedHere(snap200("203", "t1", embeds())))
}

// firstPage answers the restarted recovery's first page, past the head the
// room record named: C is 550, and more follows.
func (u *uploadTest) firstPage() {
	hr := u.c.Take("history", `{"room_id":"general","after":"202","before":"10600"}`)
	u.c.Reply(hr.ID, page("202", "550", true, "10600", "1"))
	synctest.Wait()
}

// C10: a snapshot that came on this connection is not current once a later
// recovery on it left a gap after it.
func TestUploadOutcomeGap(t *testing.T) {
	noHistory := strings.Replace(cleanFrame, `"history",`, "", 1)
	withText := snap200("350", "general", `"text":"hi","embeds":[]`)
	dropped := snap200("600", "general", `"text":"hi","embeds":[]`)
	oneCap := func(c *Config) { c.PageCap = func(string) int { return 1 } }
	for name, tc := range map[string]struct {
		// noCap: a recovery pages to the head.
		noCap bool
		run   func(*testing.T, *uploadTest)
		// again: due again after run.
		again bool
	}{
		"a gap": {run: func(_ *testing.T, u *uploadTest) { u.missed(); u.capped() }},
		"a gap, then a newer snapshot": {again: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.capped()
			u.show(snap200("501", "general", embeds()))
		}},
		"the gap loaded, with text in it": {run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.capped()
			u.h.s.LoadGap("general", 301, FromAbove)
			u.c.Reply(u.c.Take("history", "").ID, page("301", "400", false, "500", "1", withText))
		}},
		"the gap loaded, with nothing in it": {again: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.capped()
			u.h.s.LoadGap("general", 301, FromAbove)
			u.c.Reply(u.c.Take("history", "").ID, page("301", "400", false, "500", "1"))
		}},
		// The room is not recovered any more, and the gap is still there.
		"a gap, then no history": {run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.capped()
			u.c.SendServer(noHistory)
		}},
		"no history while it recovers": {run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.c.SendServer(noHistory)
		}},
		"no history while it recovers, then a newer snapshot": {again: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.c.SendServer(noHistory)
			synctest.Wait()
			u.show(snap200("501", "general", embeds()))
		}},
		// What came live before history went counts no more, also where
		// nothing was missed.
		"caught up, then no history": {run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.caughtUp()
			u.c.SendServer(noHistory)
		}},
		"caught up, then no history, then a newer snapshot": {again: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.caughtUp()
			u.c.SendServer(noHistory)
			synctest.Wait()
			u.show(snap200("501", "general", embeds()))
		}},
		// The tip vouches for it again.
		"no history, then history again": {again: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.caughtUp()
			u.c.SendServer(noHistory)
			synctest.Wait()
			u.c.SendServer(cleanFrame)
			u.c.Reply(u.c.Take("room_list", "").ID, listAt("500"))
			u.serveRoomsAt("500")
		}},
		// The change back drops what the room buffered as guest_2.
		"another user ID and back, then no history": {run: func(_ *testing.T, u *uploadTest) {
			u.c.Notify("user", `{"old":{"user_id":"guest_1"},"new":{"user_id":"guest_2"},"you":{"user_id":"guest_2"}}`)
			u.show(dropped)
			u.c.Notify("user", `{"old":{"user_id":"guest_2"},"new":{"user_id":"guest_1"},"you":{"user_id":"guest_1"}}`)
			synctest.Wait()
			u.c.SendServer(noHistory)
			synctest.Wait()
			for { // the listing for guest_2 too, whose answer is dropped
				rl, ok := u.c.TryTake("room_list", "")
				if !ok {
					break
				}
				u.c.Reply(rl.ID, noHeads)
				synctest.Wait()
			}
		}},
		// A joined thread that was not opened is not recovered.
		"in a thread not opened": {again: true, run: func(_ *testing.T, u *uploadTest) { u.toThread() }},
		"in a thread not opened, with a head past it": {run: func(_ *testing.T, u *uploadTest) {
			u.toThread()
			u.c.Notify("room_update", `{"updated":[{"room_id":"t1","title":"T","parent_room_id":"general","log_id":"500","latest_log_id":"500","history_log_id":"1"}]}`)
		}},
		// Only the recovery knows of the text that the full buffer dropped.
		"no history after a full buffer": {noCap: true, run: func(_ *testing.T, u *uploadTest) {
			u.missed()
			u.overflows(dropped, 600)
			u.firstPage()
			u.c.SendServer(noHistory)
		}},
		"no history after the buffer filled too often": {noCap: true, run: func(t *testing.T, u *uploadTest) {
			u.missed()
			u.overflows(dropped, 600)
			u.firstPage()
			for i := range MaxRestarts {
				from := 600 + (i+1)*(BufferMax+1)
				u.overflows(m("300", strconv.Itoa(from), "general"), from)
			}
			if p := phaseOf(u.h, "general"); p != PhaseFailed {
				t.Fatalf("phase %v", p)
			}
			u.c.SendServer(noHistory)
		}},
		// A reply in general quotes it as moved to other, whose log is held
		// only up to 100.
		"a quoted snapshot past what its room holds": {run: func(_ *testing.T, u *uploadTest) {
			u.show(`{"message_id":"203","log_id":"203","room_id":"general","from":{"user_id":"u"},"reply_to":` +
				snap200("202", "other", embeds()) + `,"body":{"text":"hm"}}`)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				limit := oneCap
				if tc.noCap {
					limit = nil
				}
				u := startClean(t, cleanFrame, limit)
				u.failed(t)
				u.show(snap200("201", "general", embeds()))
				if len(u.dues()) != 1 {
					t.Fatalf("due %v", u.dues())
				}
				tc.run(t, u)
				synctest.Wait()
				if _, held := u.h.s.st.store.Message(200); !held {
					t.Fatal("the message is not held")
				}
				if n := u.ask(); n != 0 != tc.again {
					t.Errorf("asked %d times, due again %v", n, tc.again)
				}
				if tc.again {
					u.deletion(t)
				}
				u.noFrame(t, name)
				u.end(t)
			})
		})
	}
	// B10: one in the outbox goes for good.
	t.Run("the deletion in the outbox", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, oneCap)
			u.failed(t)
			u.show(snap200("201", "general", embeds()))
			head := u.blocked(t)
			if u.ask() != 1 {
				t.Fatal("not asked")
			}
			u.missed()
			u.capped()
			u.h.s.DiscardSend(head)
			u.noFrame(t, "with a gap after the snapshot")
			if c := u.cleanups(); len(c) != 0 {
				t.Errorf("cleanups %+v", c)
			}
			u.noneFailed(t)
			u.show(snap200("501", "general", embeds()))
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due again %v", d)
			}
			u.end(t)
		})
	})
}

// C11: what you do with the message goes first.
func TestUploadOutcomeKept(t *testing.T) {
	base := func(u *uploadTest) store.Message {
		return store.Message{ID: 200, Log: 200, RoomID: "general", Raw: jsontext.Value(snap200("200", "general", embeds(eOurs)))}
	}
	for name, do := range map[string]func(*testing.T, *uploadTest) uint64{
		"an edit saved": func(t *testing.T, u *uploadTest) uint64 {
			k, err := u.h.s.EditMessage(base(u), "new", nil)
			if err != nil {
				t.Fatal(err)
			}
			return k
		},
		"a deletion of yours": func(t *testing.T, u *uploadTest) uint64 {
			k, err := u.h.s.DeleteMessage(base(u))
			if err != nil {
				t.Fatal(err)
			}
			return k
		},
	} {
		for _, when := range []string{"before the write ends", "after"} {
			for _, ends := range []string{"refused", "discarded"} {
				t.Run(name+" "+when+" "+ends, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						u := startClean(t, cleanFrame, nil)
						_, p := u.posted(t, "")
						u.show(snap200("200", "general", embeds(eOurs)))
						if when == "after" {
							p.refuse(413, "too big")
							synctest.Wait()
						}
						k := do(t, u)
						f := u.take(t)
						if ends == "refused" {
							u.c.ReplyError(f.ID, proto.CodeDenied, "no")
							synctest.Wait()
						}
						u.h.s.DiscardSend(k)
						if when != "after" {
							p.refuse(413, "too big")
						}
						u.show(snap200("201", "general", embeds()))
						if d := u.dues(); len(d) != 0 {
							t.Errorf("due %v", d)
						}
						u.end(t)
					})
				})
			}
		}
	}
	// Saved between the offer and the UI's ask.
	t.Run("saved before the ask", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.show(snap200("201", "general", embeds()))
			d := u.dues()
			if _, err := u.h.s.EditMessage(base(u), "new", nil); err != nil {
				t.Fatal(err)
			}
			if _, ok := u.h.s.DeleteEmptied(d[0].Key); ok {
				t.Error("asked")
			}
			u.end(t)
		})
	})
}

// C12: the deletion out: its row, and everything that ends it.
func TestUploadOutcomeDeletionEnds(t *testing.T) {
	// back drops the connection and signs uid in again with rooms listed.
	back := func(u *uploadTest, frame, uid, rooms string) {
		u.c.Close()
		u.h.outbox()
		u.c = u.srv.Accept()
		signInUser(t, u.c, frame, uid, rooms)
		u.h.waitState(Live)
	}
	for name, tc := range map[string]struct {
		// queued: the deletion waits behind a failed post, which is
		// discarded after end; else it is written, as id.
		queued bool
		// gone: the message is not held after end.
		gone bool
		// forgotten: its request was written, and no answer to it is waited
		// for any more.
		forgotten bool
		end       func(t *testing.T, u *uploadTest, id string)
	}{
		"d": {end: func(t *testing.T, u *uploadTest, _ string) {
			if _, ok := u.h.s.DiscardSend(u.cleanups()[0].Key); !ok {
				t.Error("not discarded")
			}
		}},
		"an error": {end: func(_ *testing.T, u *uploadTest, id string) { u.c.ReplyError(id, proto.CodeDenied, "no") }},
		"no shape": {end: func(_ *testing.T, u *uploadTest, id string) { u.c.Send(`{"id":"` + id + `"}`) }},
		"a third retry_after": {end: func(t *testing.T, u *uploadTest, id string) {
			for range 2 {
				u.retryAfter(id)
				synctest.Wait()
				if len(u.cleanups()) != 1 {
					t.Fatal("gone after a retry_after")
				}
				time.Sleep(time.Minute)
				id = u.deletion(t).ID
			}
			u.retryAfter(id)
		}},
		"edit gone": {queued: true, end: func(_ *testing.T, u *uploadTest, _ string) { u.c.SendServer(uploadServer) }},
		// Written and not answered for long, then a retry of it by hand.
		"edit gone, retried": {forgotten: true, end: func(t *testing.T, u *uploadTest, _ string) {
			time.Sleep(StalledAfter + time.Second)
			u.c.SendServer(uploadServer)
			synctest.Wait()
			u.h.s.RetrySend(u.cleanups()[0].Key)
		}},
		"another user ID, retried": {forgotten: true, end: func(t *testing.T, u *uploadTest, _ string) {
			time.Sleep(StalledAfter + time.Second)
			u.c.Notify("user", `{"old":{"user_id":"guest_1"},"new":{"user_id":"guest_2"},"you":{"user_id":"guest_2"}}`)
			synctest.Wait()
			u.h.s.RetrySend(u.cleanups()[0].Key)
			u.c.Reply(u.c.Take("room_list", "").ID, listAt("201"))
			u.serveRoomsAt("201")
		}},
		"another user": {queued: true, end: func(t *testing.T, u *uploadTest, _ string) {
			back(u, cleanFrame, "guest_2", listAt("201"))
			u.serveRoomsAt("201")
		}},
		"a failed recovery": {end: func(_ *testing.T, u *uploadTest, _ string) {
			back(u, cleanFrame, "guest_1", listAt("202"))
			hr := u.c.Take("history", `{"room_id":"general"}`)
			u.c.ReplyError(hr.ID, proto.CodeDenied, "no")
		}},
		// N62: live without a listing, so whether the room is joined is
		// never known on this connection.
		"no listing": {end: func(_ *testing.T, u *uploadTest, _ string) {
			u.c.Close()
			u.h.outbox()
			u.c = u.srv.Accept()
			u.c.SendServer(cleanFrame)
			u.c.Reply(u.c.Expect("auth").ID, `{"you":{"user_id":"guest_1"}}`)
			u.c.ReplyError(u.c.Expect("room_list").ID, proto.CodeUnsupported, "no lists")
			u.h.waitState(Live)
		}},
		// The snapshot held is from before the drop, and nothing recovers.
		"not known to be current": {queued: true, end: func(_ *testing.T, u *uploadTest, _ string) {
			back(u, strings.Replace(cleanFrame, `"history",`, "", 1), "guest_1", noHeads)
		}},
		"a room left": {queued: true, gone: true, end: func(_ *testing.T, u *uploadTest, _ string) {
			u.c.Notify("room_update", `{"left":[{"room_id":"general"}]}`)
		}},
		// N3: the room's log starts over.
		"the message not held": {queued: true, gone: true, end: func(t *testing.T, u *uploadTest, _ string) {
			back(u, cleanFrame, "guest_1", generalList)
			u.serveRooms(t)
		}},
		"deleted elsewhere": {queued: true, end: func(_ *testing.T, u *uploadTest, _ string) {
			u.show(strings.Replace(snap200("202", "general", `"text":""`), `"from"`, `"deleted":true,"from"`, 1))
		}},
		"the 60 s rule": {end: func(t *testing.T, u *uploadTest, _ string) {
			time.Sleep(61 * time.Second)
			back(u, cleanFrame, "guest_1", listAt("201"))
			u.serveRoomsAt("201")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.failed(t)
				u.show(snap200("201", "general", embeds()))
				var head uint64
				if tc.queued {
					head = u.blocked(t)
				}
				if u.ask() != 1 {
					t.Fatal("not asked")
				}
				c := u.cleanups()
				if len(c) != 1 || c[0].Save.Kind != SaveDelete || c[0].Save.Message != 200 {
					t.Fatalf("cleanups %+v", c)
				}
				var id string
				if !tc.queued {
					id = u.deletion(t).ID
				}
				tc.end(t, u, id)
				synctest.Wait()
				if _, held := u.h.s.st.store.Message(200); held == tc.gone {
					t.Fatalf("held %v", held)
				}
				if tc.queued {
					u.h.s.DiscardSend(head)
					synctest.Wait()
				}
				if c := u.cleanups(); len(c) != 0 {
					t.Errorf("cleanups %+v", c)
				}
				u.noneFailed(t)
				if d := u.dues(); len(d) != 0 {
					t.Errorf("due again %v", d)
				}
				if _, ok := u.c.TryTake("message", `{"deleted":true}`); ok {
					t.Error("sent again")
				}
				// The room's next message goes at once.
				u.send(t, Post{RoomID: "general", Text: "next"})
				synctest.Wait()
				if _, ok := u.c.TryTake("message", `{"body":{"text":"next"}}`); !ok {
					t.Error("the next message waits")
				}
				if tc.forgotten && u.waitedFor(id) {
					t.Error("its answer is still waited for")
				}
				u.end(t)
			})
		})
	}
}

// C14: after a quit nothing is deleted, with the deletion due or queued.
func TestUploadOutcomeQuit(t *testing.T) {
	for _, queued := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.show(snap200("201", "general", embeds()))
			if len(u.dues()) != 1 {
				t.Fatalf("due %v", u.dues())
			}
			if queued {
				u.blocked(t)
				u.ask()
				if len(u.cleanups()) != 1 {
					t.Fatal("not queued")
				}
			}
			u.end(t)
			u.noFrame(t, "after the quit")
		})
	}
}

// C15: what is left of the tables' cells: the written deletion goes again
// after a short drop, and a new session adopts it.
func TestUploadOutcomeAcrossConnections(t *testing.T) {
	t.Run("written again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.show(snap200("201", "general", embeds()))
			u.ask()
			id := u.deletion(t).ID
			u.c.Close()
			u.h.outbox()
			u.c = u.srv.Accept()
			signInUser(t, u.c, cleanFrame, "guest_1", listAt("201"))
			u.h.waitState(Live)
			u.serveRooms(t)
			if f := u.deletion(t); f.ID != id {
				t.Errorf("id %s, was %s", f.ID, id)
			}
			u.end(t)
		})
	})
	t.Run("adopted", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.show(snap200("201", "general", embeds()))
			u.blocked(t)
			u.ask()
			n := u.again(t, cleanFrame, "guest_1")
			if c := n.cleanups(); len(c) != 1 {
				t.Fatalf("cleanups %+v", c)
			}
			n.end(t)
		})
	})
	t.Run("the outbox dropped", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.failed(t)
			u.signOut(t)
			synctest.Wait()
			if !u.h.s.DropOutbox() || len(u.h.s.ob.followed) != 0 {
				t.Errorf("%d followed", len(u.h.s.ob.followed))
			}
		})
	})
	// A renamed account: nothing while the ID is another, due again when
	// the sender's is back.
	t.Run("another user ID", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			k := u.failed(t)
			u.c.Notify("user", `{"old":{"user_id":"guest_1"},"new":{"user_id":"guest_2"},"you":{"user_id":"guest_2"}}`)
			u.serveRooms(t)
			u.show(snap200("201", "general", embeds()))
			if d := u.dues(); len(d) != 0 {
				t.Errorf("due under another ID: %v", d)
			}
			u.c.Notify("user", `{"old":{"user_id":"guest_2"},"new":{"user_id":"guest_1"},"you":{"user_id":"guest_1"}}`)
			u.serveRooms(t)
			u.show(snap200("202", "general", embeds()))
			if d := u.dues(); len(d) != 1 || d[0].Key != k {
				t.Errorf("due %v", d)
			}
			u.end(t)
		})
	})
}

// C16: over random orders of the write's end, snapshots, an edit, a drop
// and a sign-in, no message with text or a file, nor one with an edit saved,
// is deleted, an empty one at most once, and each file is told to have come at most once.
func TestUploadOutcomeOrders(t *testing.T) {
	steps := []string{"refuse", "gone", "text", "file", "drop", "edit", "as another", "ask", "ask"}
	rng := rand.New(rand.NewPCG(1, 8))
	var deleted, came int
	for i := range 150 {
		order := slices.Clone(steps)
		rng.Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })
		order = order[:3+rng.IntN(len(order)-2)]
		name := strconv.Itoa(i) + " " + strings.Join(order, ",")
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				k, p := u.posted(t, "")
				lg, body, refused, edited := 200, embeds(eOurs), false, false
				var id string // the deletion's, once it was sent
				u.show(snap200("200", "general", body))
				change := func(b string) {
					lg++
					body = b
					u.show(snap200(strconv.Itoa(lg), "general", body))
				}
				reconnect := func(uid string) {
					u.c.Close()
					u.h.outbox()
					u.c = u.srv.Accept()
					signInUser(t, u.c, cleanFrame, uid, listAt(strconv.Itoa(lg)))
					u.h.waitState(Live)
					u.serveRoomsAt(strconv.Itoa(lg))
				}
				look := func(step string) {
					synctest.Wait()
					for {
						f, ok := u.c.TryTake("message", `{"deleted":true}`)
						if !ok {
							return
						}
						// Written again after a drop it keeps its id: another
						// one is a second deletion.
						if id != "" && f.ID != id {
							t.Errorf("after %s: a second deletion, %s after %s", step, f.ID, id)
						}
						id = f.ID
						if edited {
							t.Errorf("after %s: deleted after an edit was saved", step)
						}
						if body != embeds() {
							t.Errorf("after %s: deleted %s with the body %s", step, f.Params, body)
						}
					}
				}
				for _, step := range order {
					switch step {
					case "refuse":
						if !refused {
							refused = true
							p.refuse(413, "too big")
						}
					case "gone":
						if body == embeds(eOurs) {
							change(embeds())
						}
					case "text":
						change(`"text":"hi"`)
					case "file":
						if body == embeds(eOurs) {
							change(embeds(eCame))
						}
					case "drop":
						reconnect("guest_1")
					case "as another":
						reconnect("guest_2")
						reconnect("guest_1")
					case "edit":
						if !edited {
							edited = true
							m := store.Message{ID: 200, Log: store.LogID(lg), RoomID: "general", Raw: jsontext.Value(snap200(strconv.Itoa(lg), "general", body))}
							if _, err := u.h.s.EditMessage(m, "mine", nil); err != nil {
								t.Fatal(err)
							}
						}
					case "ask":
						u.ask()
					}
					look(step)
				}
				told := 0
				for _, c := range u.came() {
					if c == k {
						told++
					}
				}
				if told > 1 {
					t.Errorf("came told %d times", told)
				}
				if id != "" {
					deleted++
				}
				came += told
				u.end(t)
			})
		})
	}
	if deleted == 0 || came == 0 {
		t.Errorf("the orders never deleted (%d) or never saw a file come (%d)", deleted, came)
	}
}

// C17: a change to other messages reads no followed one again.
func TestUploadOutcomeReadsOnlyNewSnapshots(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	var ob outbox
	const n = 200
	for i := range n {
		id := strconv.Itoa(1000 + i)
		ob.finish(&upload{Upload: Upload{Key: uint64(i), MessageID: id}}, safeget.ErrNoAnswer)
		st.store.ApplyMessage(jsontext.Value(`{"message_id":"` + id + `","log_id":"` + id + `","room_id":"general","body":{"text":"x"}}`))
	}
	ob.look(st, nil)
	if ob.reads != n {
		t.Fatalf("%d reads", ob.reads)
	}
	st.store.ApplyMessage(jsontext.Value(`{"message_id":"5000","log_id":"5000","room_id":"general","body":{"text":"y"}}`))
	ob.look(st, nil)
	if ob.reads != n {
		t.Errorf("%d reads after another message", ob.reads)
	}
}

// C18: bad, repeated and wrongly typed members fail nothing and never say
// that the file is gone.
func TestUploadReadSight(t *testing.T) {
	for name, tc := range map[string]struct {
		raw         string
		came, lacks bool
		empty       bool
	}{
		"not an object":          {raw: `7`},
		"body a string":          {raw: `{"body":"x"}`},
		"embeds an object":       {raw: `{"body":{"embeds":{}}}`},
		"an element a number":    {raw: `{"body":{"embeds":[7]}}`},
		"an embed_id a number":   {raw: `{"body":{"embeds":[{"embed_id":1,"kind":"upload"}]}}`},
		"a kind a number":        {raw: `{"body":{"embeds":[{"embed_id":"x","kind":1}]}}`},
		"a text a number":        {raw: `{"body":{"text":1,"embeds":[]}}`, lacks: false},
		"a url a number":         {raw: `{"body":{"embeds":[{"embed_id":"embed_1","url":1}]}}`},
		"a url empty":            {raw: `{"body":{"embeds":[{"embed_id":"embed_1","url":""}]}}`},
		"a url null":             {raw: `{"body":{"embeds":[{"embed_id":"embed_1","url":null}]}}`, empty: true},
		"a repeated url":         {raw: `{"body":{"embeds":[{"embed_id":"embed_1","url":"u","url":null}]}}`, empty: true},
		"a repeated embeds":      {raw: `{"body":{"embeds":[],"embeds":[{"embed_id":"embed_1","url":"u"}]}}`, came: true},
		"no body":                {raw: `{}`, lacks: true, empty: true},
		"a null body":            {raw: `{"body":null}`, lacks: true, empty: true},
		"a good one beside junk": {raw: `{"body":{"embeds":[7,{"embed_id":"embed_1","url":"u"}]}}`, came: true},
	} {
		s := readSight(jsontext.Value(tc.raw), "embed_1")
		if s.came != tc.came || s.lacks != tc.lacks || s.empty != tc.empty {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func FuzzUploadSight(f *testing.F) {
	for _, s := range []string{snap200("200", "general", embeds(eOurs)), snap200("201", "general", embeds(eCame)), `{"body":{"text":"a","embeds":[7,{}]}}`, `{"body":[]}`, `{`} {
		f.Add(s, "embed_1")
		f.Add(s, "")
	}
	f.Fuzz(func(t *testing.T, raw, embed string) {
		s := readSight(jsontext.Value(raw), embed)
		if s.lacks && s.came {
			t.Errorf("%q: lacks and came", raw)
		}
		p := proto.ReadParts(jsontext.Value(raw))
		if s.empty && (p.Text || p.Unread) || s.lacks && p.Unread {
			t.Errorf("%q: %+v of %+v", raw, s, p)
		}
	})
}
