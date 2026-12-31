package client

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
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

// A message with several files (slice M4.2b2, docs/briefs/M4.2b2.md).

// several is a post of n files, file i holding `file-i`, of type
// `test/i`, and the files.
func several(n int, room, text string) ([]*testFile, Post) {
	p := Post{RoomID: room, Text: text}
	var fs []*testFile
	for i := range n {
		f := newFile(fmt.Sprint("file-", i))
		fs = append(fs, f)
		p.Files = append(p.Files, PostFile{File: f, Name: fmt.Sprintf("/home/ada/f%d.png", i), Size: int64(len(f.data)), Type: fmt.Sprint("test/", i)})
	}
	return fs, p
}

// writeEmbed is a result's embed for file i, written to /w/i.
func writeEmbed(i int) string {
	return fmt.Sprintf(`{"embed_id":"embed_%d","kind":"upload","write_url":"http://localhost/w/%d"}`, i, i)
}

// writeEmbeds are n of them.
func writeEmbeds(n int) []string {
	var es []string
	for i := range n {
		es = append(es, writeEmbed(i))
	}
	return es
}

// sameAddress are three of them, the second with the address second, which
// may be the first's.
func sameAddress(second string) []string {
	es := writeEmbeds(3)
	es[1] = strings.Replace(es[1], "http://localhost/w/1", second, 1)
	return es
}

func resultOf(embeds ...string) string {
	return `{"message_id":"200","embeds":[` + strings.Join(embeds, ",") + `]}`
}

// shot is embed i as a snapshot has it, with its url if it came.
func shot(i int, came bool) string {
	url := ""
	if came {
		url = `,"url":"http://localhost/o"`
	}
	return fmt.Sprintf(`{"embed_id":"embed_%d","kind":"upload"%s}`, i, url)
}

// deletedSnap is message 200, deleted.
func deletedSnap(lg string) string {
	return strings.Replace(snap200(lg, "general", `"text":""`), `"from"`, `"deleted":true,"from"`, 1)
}

// sent sends a post of n files with caption, answers result (nil for n
// addresses), and returns the files and the key.
func (u *uploadTest) sent(t *testing.T, n int, caption string, result ...string) ([]*testFile, uint64) {
	t.Helper()
	fs, p := several(n, "general", caption)
	k := u.send(t, p)
	if result == nil {
		result = writeEmbeds(n)
	}
	u.c.Reply(u.take(t).ID, resultOf(result...))
	synctest.Wait()
	return fs, k
}

// endPlaces are the places of the ends told, in order.
func (u *uploadTest) endPlaces() (ps []int) {
	for _, e := range u.ended() {
		ps = append(ps, e.Place)
	}
	return ps
}

// listed are the writes the latest event lists, as `place` or `place waiting`.
func (u *uploadTest) listed() []string {
	u.h.outbox()
	if len(u.h.obs) == 0 {
		return nil
	}
	var out []string
	for _, x := range u.h.obs[len(u.h.obs)-1].Uploads {
		s := fmt.Sprintf("%d/%d", x.Key, x.Place)
		if x.Waiting {
			s += " waiting"
		}
		out = append(out, s)
	}
	return out
}

// othersPost makes the post k, whose write is out, fail as another user's,
// and returns the id of that write, which got no answer.
func (u *uploadTest) othersPost(t *testing.T, k uint64) string {
	t.Helper()
	id := u.take(t).ID
	time.Sleep(StalledAfter + time.Second)
	u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
	synctest.Wait()
	u.h.s.RetrySend(k)
	if e := u.h.entryOf(k); e.State != Failed || e.Failure.Cause != OtherUser {
		t.Fatalf("%+v", e)
	}
	return id
}

// requeued is othersPost, then a retry: the post is queued under a new id,
// and waits for its room.
func (u *uploadTest) requeued(t *testing.T, k uint64) string {
	t.Helper()
	id := u.othersPost(t, k)
	u.h.s.RetrySend(k)
	if e := u.h.entryOf(k); e.State != Queued {
		t.Fatalf("%+v", e)
	}
	return id
}

func path(p *gotPut) string { return p.r.URL.Path }

func TestSeveralFilesFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		fs, p := several(10, "general", "ten")
		u.send(t, p)
		var got struct {
			Body struct {
				Embeds []uploadEmbed `json:"embeds"`
			} `json:"body"`
		}
		if err := proto.Unmarshal(u.take(t).Params, &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Body.Embeds) != 10 {
			t.Fatalf("%d embeds", len(got.Body.Embeds))
		}
		for i, e := range got.Body.Embeds {
			if e.Kind != "upload" || e.Title != fmt.Sprintf("f%d.png", i) {
				t.Errorf("embed %d: %+v", i, e)
			}
		}
		u.send(t, newFile("data").post("general", ""))
		u.end(t)
		u.h.s.ob.mu.Lock()
		defer u.h.s.ob.mu.Unlock()
		b := u.h.s.ob.entries[len(u.h.s.ob.entries)-1].params.Body
		if len(b.Embeds) != 1 || b.Embeds[0] != (uploadEmbed{Kind: "upload", Title: "shot.png"}) {
			t.Errorf("one file: %+v", b.Embeds)
		}
		for _, f := range fs {
			f.closed(t, 0, "waiting for its result")
		}
	})
}

func TestSeveralFilesRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		many, tooMany := several(11, "general", "x")
		closed, one := several(3, "general", "x")
		one.Files[1].File = nil
		for _, tc := range []struct {
			p    Post
			want error
		}{{tooMany, ErrTooManyFiles}, {one, ErrNoFile}} {
			if _, err := u.h.s.Send(tc.p); !errors.Is(err, tc.want) {
				t.Errorf("Send: %v, want %v", err, tc.want)
			}
		}
		synctest.Wait()
		if _, ok := u.c.TryTake("message", ""); ok || len(u.h.outbox()) != 0 {
			t.Error("something was queued")
		}
		for _, f := range append(many, closed...) {
			f.closed(t, 0, "refused")
		}
		u.end(t)
	})
}

func TestSeveralFilesClosedOnce(t *testing.T) {
	type env struct {
		u *uploadTest
		k uint64
	}
	discard := func(t *testing.T, e env) {
		if _, ok := e.u.h.s.DiscardSend(e.k); !ok {
			t.Fatal("not discarded")
		}
	}
	answer := func(t *testing.T, e env, embeds ...string) {
		e.u.c.Reply(e.u.take(t).ID, resultOf(embeds...))
		synctest.Wait()
	}
	for name, run := range map[string]func(*testing.T, env){
		"discarded while sending": func(t *testing.T, e env) {
			e.u.take(t)
			discard(t, e)
		},
		"discarded while unconfirmed": func(t *testing.T, e env) {
			e.u.take(t)
			e.u.c.Close()
			e.u.h.outbox()
			discard(t, e)
		},
		"discarded after a refusal": func(t *testing.T, e env) {
			e.u.c.ReplyError(e.u.take(t).ID, proto.CodeDenied, "no")
			synctest.Wait()
			discard(t, e)
		},
		"discarded while stalled": func(t *testing.T, e env) {
			e.u.take(t)
			time.Sleep(StalledAfter + time.Second)
			discard(t, e)
		},
		"a result without addresses": func(t *testing.T, e env) { answer(t, e) },
		"each end of a write": func(t *testing.T, e env) {
			answer(t, e, writeEmbeds(3)...)
			nextPut(t, e.u.puts).ok(t)
			nextPut(t, e.u.puts).refuse(413, "no")
			synctest.Wait()
			if !e.u.h.s.CancelUpload(e.k, 2) {
				t.Fatal("no third")
			}
		},
		"a waiting one cancelled": func(t *testing.T, e env) {
			answer(t, e, writeEmbeds(3)...)
			p := nextPut(t, e.u.puts)
			e.u.h.s.CancelUpload(e.k, 1)
			p.ok(t)
			nextPut(t, e.u.puts).ok(t)
		},
		"the session ends": func(t *testing.T, e env) {
			answer(t, e, writeEmbeds(3)...)
			nextPut(t, e.u.puts)
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
		},
		"the program ends": func(t *testing.T, e env) {
			answer(t, e, writeEmbeds(3)...)
			nextPut(t, e.u.puts)
			e.u.end(t)
			e.u.over = true
		},
		"the outbox dropped": func(t *testing.T, e env) {
			e.u.c.ReplyError(e.u.take(t).ID, proto.CodeDenied, "no")
			e.u.signOut(t)
			e.u.h.waitState(SignedOut)
			e.u.h.runEnded()
			e.u.over = true
			if !e.u.h.s.DropOutbox() {
				t.Fatal("not dropped")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				fs, p := several(3, "general", "")
				run(t, env{u, u.send(t, p)})
				for i, f := range fs {
					f.closed(t, 1, fmt.Sprint(name, ", file ", i))
				}
				u.end(t)
			})
		})
	}
	t.Run("discarded while queued", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			send(t, u.h, "general", "ahead")
			ahead := takePost(t, u.c, "ahead")
			fs, p := several(3, "general", "")
			k := u.send(t, p)
			for _, f := range fs {
				f.closed(t, 0, "queued")
			}
			if e := u.h.entryOf(k); e.State != Queued {
				t.Fatalf("%+v", e)
			}
			discard(t, env{u, k})
			for _, f := range fs {
				f.closed(t, 1, "discarded")
			}
			u.c.Reply(ahead.ID, `{}`)
			u.noFrame(t, "discarded")
			u.end(t)
		})
	})
	t.Run("discarded while queued under a new id", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, p := several(3, "general", "")
			k := u.send(t, p)
			id := u.requeued(t, k)
			for _, f := range fs {
				f.closed(t, 0, "queued again")
			}
			discard(t, env{u, k})
			for _, f := range fs {
				f.closed(t, 1, "discarded")
			}
			u.c.Reply(id, resultOf(writeEmbeds(3)...))
			noPut(t, u.puts, "a late result to the older id")
			for _, f := range fs {
				f.closed(t, 1, "after the late result")
			}
			if ends := u.ended(); len(ends) != 0 {
				t.Errorf("ends %+v", ends)
			}
			u.end(t)
		})
	})
	t.Run("none while it waits, is failed or was refused", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, p := several(3, "general", "")
			u.send(t, p)
			id := u.take(t).ID
			for _, f := range fs {
				f.closed(t, 0, "waiting for the result")
			}
			u.c.ReplyError(id, proto.CodeDenied, "no")
			synctest.Wait()
			refused, big := several(2, "general", strings.Repeat("x", proto.MaxFrameSize))
			var tooLarge *proto.TooLargeError
			if _, err := u.h.s.Send(big); !errors.As(err, &tooLarge) {
				t.Fatal(err)
			}
			for _, f := range append(fs, refused...) {
				f.closed(t, 0, "failed or refused")
			}
			u.end(t)
		})
	})
}

func TestSeveralFilesLimits(t *testing.T) {
	sizes := func(p *Post) { // the second is the one that a limit of 6 breaks
		for i := range p.Files {
			f := p.Files[i].File.(*testFile)
			if i == 1 {
				f.data = []byte("a much longer file")
			}
			p.Files[i].Size = int64(len(f.data))
		}
	}
	low, high := uploadFrame(`"*/*":{"max_bytes":6}`), uploadFrame(`"*/*":{"max_bytes":1000}`)
	t.Run("over it, its room not joined", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, p := several(3, "lab", "")
			sizes(&p)
			p.Join = true
			u.c.SendServer(low)
			synctest.Wait()
			k := u.send(t, p)
			synctest.Wait()
			if _, ok := u.c.TryTake("room_join", ""); ok {
				t.Fatal("a room was joined")
			}
			u.noFrame(t, "over the limit")
			e := u.h.entryOf(k)
			if e.State != Failed || e.Failure.Cause != FileRefused || e.Failure.Place != 1 {
				t.Fatalf("%+v %+v", e, e.Failure)
			}
			for _, f := range fs {
				f.closed(t, 0, "failed")
			}
			u.c.SendServer(high)
			synctest.Wait()
			u.h.s.RetrySend(k)
			takeJoin(t, u.c)
			u.end(t)
		})
	})
	t.Run("retried under a higher limit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			_, p := several(3, "general", "")
			sizes(&p)
			u.c.SendServer(low)
			synctest.Wait()
			k := u.send(t, p)
			u.noFrame(t, "over the limit")
			u.c.SendServer(high)
			synctest.Wait()
			u.h.s.RetrySend(k)
			if raw := string(u.take(t).Params); strings.Count(raw, `"kind":"upload"`) != 3 {
				t.Errorf("sent %s", raw)
			}
			u.end(t)
		})
	})
	t.Run("sent again under an unanswered id", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			_, p := several(3, "general", "")
			sizes(&p)
			u.send(t, p)
			id := u.take(t).ID
			u.reconnect(t, "guest_1", low)
			if again := u.take(t).ID; again != id {
				t.Errorf("sent under %s, was %s", again, id)
			}
			u.end(t)
		})
	})
}

// The limit comes down while the post waits behind another.
func TestSeveralFilesLimitLoweredBehindAPost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		send(t, u.h, "general", "ahead")
		ahead := takePost(t, u.c, "ahead")
		fs, p := several(3, "general", "")
		p.Files[1].Size = 100
		k := u.send(t, p)
		u.c.SendServer(uploadFrame(`"*/*":{"max_bytes":10}`))
		synctest.Wait()
		u.c.Reply(ahead.ID, `{}`)
		u.noFrame(t, "over the limit")
		if e := u.h.entryOf(k); e.State != Failed || e.Failure.Place != 1 {
			t.Fatalf("%+v %+v", e, e.Failure)
		}
		for _, f := range fs {
			f.closed(t, 0, "failed")
		}
		u.end(t)
	})
}

func TestN18_SeveralFilesAddresses(t *testing.T) {
	type put struct{ path, typ, body string }
	read := func(t *testing.T, u *uploadTest) put {
		p := nextPut(t, u.puts)
		x := put{path: path(p), typ: p.r.Header.Get("Content-Type")}
		x.body = p.ok(t)
		synctest.Wait()
		return x
	}
	t.Run("three for three", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.sent(t, 3, "", writeEmbed(0), `{"kind":"append","write_url":"http://localhost/a"}`, writeEmbed(1), writeEmbed(2))
			for i := range 3 {
				want := put{fmt.Sprint("/w/", i), fmt.Sprint("test/", i), fmt.Sprint("file-", i)}
				if got := read(t, u); got != want {
					t.Errorf("%+v, want %+v", got, want)
				}
			}
			noPut(t, u.puts, "after three")
			u.end(t)
		})
	})
	for name, uploads := range map[string][]string{
		"two for three": writeEmbeds(2), "four for three": writeEmbeds(4), "none": nil,
		"two of three the same":     sameAddress("http://localhost/w/0"),
		"the same but a fragment":   sameAddress("http://localhost/w/0#x"),
		"the same but host, port":   sameAddress("http://LOCALHOST:80/w/0"),
		"the same but the scheme":   sameAddress("HTTP://localhost/w/0"),
		"the same, percent-encoded": sameAddress("http://localhost/%77/0"),
	} {
		result := append(uploads, `{"kind":"append"}`)
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				hits := u.srv.Hits()
				fs, _ := u.sent(t, 3, "", result...)
				noPut(t, u.puts, name)
				ends := u.ended()
				if len(ends) != 3 || u.srv.Hits() != hits {
					t.Fatalf("%d ends, %d requests", len(ends), u.srv.Hits()-hits)
				}
				for i, e := range ends {
					if !errors.Is(e.Err, safeget.ErrNoWriteURL) || e.Place != i || e.EmbedID != "" || e.Waiting {
						t.Errorf("%+v", e)
					}
				}
				for _, f := range fs {
					f.closed(t, 1, name)
				}
				u.end(t)
			})
		})
	}
	t.Run("the same but the query", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.sent(t, 3, "", sameAddress("http://localhost/w/0?part=2")...)
			for i, want := range []string{"/w/0", "/w/0?part=2", "/w/2"} {
				p := nextPut(t, u.puts)
				if got := p.r.URL.RequestURI(); got != want {
					t.Errorf("file %d to %s, want %s", i, got, want)
				}
				p.ok(t)
				synctest.Wait()
			}
			u.end(t)
		})
	})
	noURL := `{"embed_id":"embed_x","kind":"upload"}`
	for name, place := range map[string]int{"the second alone": 1, "the first": 0} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				es := writeEmbeds(3)
				es[place] = noURL
				u.sent(t, 3, "", es...)
				if ps := u.endPlaces(); !slices.Equal(ps, []int{place}) {
					t.Errorf("ends %v", ps)
				}
				var got []string
				for range 2 {
					got = append(got, read(t, u).path)
				}
				want := []string{"/w/1", "/w/2"}
				if place == 1 {
					want = []string{"/w/0", "/w/2"}
				}
				if !slices.Equal(got, want) {
					t.Errorf("%v", got)
				}
				u.end(t)
			})
		})
	}
	t.Run("two without one", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.sent(t, 3, "", noURL, `{"embed_id":"embed_y","kind":"upload"}`, writeEmbed(2))
			if ps := u.endPlaces(); !slices.Equal(ps, []int{0, 1}) {
				t.Errorf("ends %v", ps)
			}
			if got := read(t, u).path; got != "/w/2" {
				t.Errorf("%s", got)
			}
			u.end(t)
		})
	})
	for name, result := range map[string][]string{
		"one file, two addresses":      writeEmbeds(2),
		"one file, the same one twice": sameAddress("http://localhost/w/0")[:2],
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				u.sent(t, 1, "", result...)
				if got := read(t, u).path; got != "/w/0" {
					t.Errorf("%s", got)
				}
				noPut(t, u.puts, "a second")
				u.end(t)
			})
		})
	}
}

// failDial is a config whose dials fail while set.
func failDial(off *atomic.Bool) func(*Config) {
	return func(c *Config) {
		old := c.DialContext
		c.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			if off.Load() {
				return nil, errors.New("no route")
			}
			return old(ctx, network, address)
		}
	}
}

func TestSeveralFilesInTurn(t *testing.T) {
	for name, end := range map[string]func(*testing.T, *uploadTest, uint64, *gotPut){
		"a 2xx":     func(t *testing.T, _ *uploadTest, _ uint64, p *gotPut) { p.ok(t) },
		"a refusal": func(_ *testing.T, _ *uploadTest, _ uint64, p *gotPut) { p.refuse(413, "no") },
		"a cancel":  func(_ *testing.T, u *uploadTest, k uint64, _ *gotPut) { u.h.s.CancelUpload(k, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				_, k := u.sent(t, 3, "")
				first := nextPut(t, u.puts)
				noPut(t, u.puts, "beside the first")
				want := []string{fmt.Sprintf("%d/0", k), fmt.Sprintf("%d/1 waiting", k), fmt.Sprintf("%d/2 waiting", k)}
				if got := u.listed(); !slices.Equal(got, want) {
					t.Errorf("listed %v, want %v", got, want)
				}
				if _, ok := u.h.s.UploadSent(k, 1); ok {
					t.Error("a waiting file has bytes")
				}
				end(t, u, k, first)
				if p := nextPut(t, u.puts); path(p) != "/w/1" {
					t.Errorf("then %s", path(p))
				}
				noPut(t, u.puts, "beside the second")
				u.end(t)
			})
		})
	}
	t.Run("a failed dial", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var off atomic.Bool
			u := startUploads(t, failDial(&off))
			off.Store(true)
			u.sent(t, 3, "")
			if ps := u.endPlaces(); !slices.Equal(ps, []int{0, 1, 2}) {
				t.Errorf("ends %v", ps)
			}
			u.end(t)
		})
	})
	t.Run("a waiting one cancelled beside a running one", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			_, k := u.sent(t, 3, "")
			p := nextPut(t, u.puts)
			u.h.s.CancelUpload(k, 1)
			noPut(t, u.puts, "the cancel")
			p.ok(t)
			if p := nextPut(t, u.puts); path(p) != "/w/2" {
				t.Errorf("then %s", path(p))
			}
			u.end(t)
		})
	})
	t.Run("two messages", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			_, a := u.sent(t, 2, "")
			nextPut(t, u.puts)
			_, b := u.sent(t, 2, "")
			nextPut(t, u.puts)
			want := []string{fmt.Sprintf("%d/0", a), fmt.Sprintf("%d/1 waiting", a), fmt.Sprintf("%d/0", b), fmt.Sprintf("%d/1 waiting", b)}
			if got := u.listed(); !slices.Equal(got, want) {
				t.Errorf("listed %v, want %v", got, want)
			}
			u.end(t)
		})
	})
}

// The files that still wait start a minute after the result, so that none
// waits past the server's limit on starting a write (B5).
func TestN109_SeveralFilesStartWithinAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		u.sent(t, 4, "")
		ps := []*gotPut{nextPut(t, u.puts)}
		time.Sleep(uploadStartAllAfter - time.Second)
		noPut(t, u.puts, "before the minute")
		time.Sleep(time.Second)
		synctest.Wait()
		// The writes run side by side, so neither the channel nor the
		// listing, which is by place, says in what order they started.
		var got []string
		for range 3 {
			p := nextPut(t, u.puts)
			ps = append(ps, p)
			got = append(got, path(p))
		}
		slices.Sort(got)
		if !slices.Equal(got, []string{"/w/1", "/w/2", "/w/3"}) {
			t.Errorf("%v", got)
		}
		noPut(t, u.puts, "once")
		if got := u.listed(); !slices.Equal(got, []string{"1/0", "1/1", "1/2", "1/3"}) {
			t.Errorf("listed %v", got)
		}
		// An end after the minute starts nothing.
		ps[0].ok(t)
		noPut(t, u.puts, "an end")
		u.end(t)
	})
}

func TestSeveralFilesCancelWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		fs, k := u.sent(t, 3, "")
		p := nextPut(t, u.puts)
		if !u.h.s.CancelUpload(k, 1) {
			t.Fatal("not cancelled")
		}
		if u.h.s.CancelUpload(k, 1) {
			t.Error("cancelled twice")
		}
		e := u.oneEnd(t)
		if e.Place != 1 || !e.Cancelled || !errors.Is(e.Err, context.Canceled) || e.Taken || e.Waiting {
			t.Errorf("%+v", e)
		}
		fs[1].closed(t, 1, "cancelled")
		time.Sleep(uploadStartAllAfter)
		if p2 := nextPut(t, u.puts); path(p2) != "/w/2" {
			t.Errorf("then %s", path(p2))
		} else {
			p2.ok(t)
		}
		p.ok(t)
		noPut(t, u.puts, "the cancelled one")
		if n := len(u.ended()); n != 3 {
			t.Errorf("%d ends", n)
		}
		u.end(t)
	})
}

func TestSeveralFilesAcrossConnections(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		u.sent(t, 3, "")
		p := nextPut(t, u.puts)
		u.c.Close()
		u.h.outbox()
		p.ok(t)
		nextPut(t, u.puts).ok(t) // between the connections
		u.c = u.srv.Accept()
		signInUser(t, u.c, uploadServer, "guest_1", generalList)
		u.h.waitState(Live)
		u.serveRooms(t)
		u.c.Notify("user", `{"you":{"user_id":"ada2"},"old":{"user_id":"guest_1"}}`)
		synctest.Wait()
		p = nextPut(t, u.puts)
		if path(p) != "/w/2" {
			t.Errorf("then %s", path(p))
		}
		p.ok(t)
		if ends := u.ended(); len(ends) != 3 || ends[2].Err != nil {
			t.Errorf("%+v", ends)
		}
		u.end(t)
	})
}

func TestSeveralFilesSessionEnds(t *testing.T) {
	for name, hang := range map[string]bool{"signed out": false, "a read hangs": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				fs, p := several(3, "general", "")
				if hang {
					fs[0].readGate = make(chan struct{})
				}
				u.send(t, p)
				u.c.Reply(u.take(t).ID, resultOf(writeEmbeds(3)...))
				nextPut(t, u.puts)
				refuse := u.signingOut(t)
				refuse()
				at := time.Now()
				u.h.waitState(SignedOut)
				if d := time.Since(at); d > uploadStopWait {
					t.Errorf("took %v", d)
				}
				ends := u.ended()
				if len(ends) != 3 {
					t.Fatalf("%+v", ends)
				}
				for _, e := range ends {
					if !errors.Is(e.Err, context.Canceled) || e.Cancelled {
						t.Errorf("%+v", e)
					}
				}
				time.Sleep(uploadStartAllAfter)
				noPut(t, u.puts, name)
				if hang {
					close(fs[0].readGate)
				}
				for _, f := range fs {
					f.closed(t, 1, name)
				}
				u.end(t)
			})
		})
	}
	t.Run("the program ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, _ := u.sent(t, 3, "")
			nextPut(t, u.puts)
			u.end(t)
			u.over = true
			time.Sleep(uploadStartAllAfter)
			noPut(t, u.puts, "after the end")
			for _, f := range fs {
				f.closed(t, 1, "quit")
			}
			// The running one's end may still get out, as today; no
			// waiting one is told.
			if ends := u.ended(); slices.ContainsFunc(ends, func(e UploadEnd) bool { return e.Place != 0 }) {
				t.Errorf("told %+v", ends)
			}
		})
	})
}

func TestSeveralFilesDeleted(t *testing.T) {
	ends := func(t *testing.T, u *uploadTest, want ...int) {
		t.Helper()
		synctest.Wait()
		var got []int
		for _, e := range u.ended() {
			if e.Cancelled {
				got = append(got, e.Place)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("cancelled %v, want %v", got, want)
		}
	}
	t.Run("with files waiting", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			_, k := u.sent(t, 3, "")
			p := nextPut(t, u.puts)
			u.show(deletedSnap("201"))
			ends(t, u, 1, 2)
			if _, ok := u.h.s.UploadSent(k, 0); !ok {
				t.Error("the running one stopped")
			}
			p.ok(t)
			noPut(t, u.puts, "deleted")
			u.end(t)
		})
	})
	t.Run("before its result", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			_, p := several(3, "general", "")
			u.send(t, p)
			id := u.take(t).ID
			u.show(deletedSnap("201"))
			u.c.Reply(id, resultOf(writeEmbeds(3)...))
			nextPut(t, u.puts)
			ends(t, u, 1, 2)
			u.end(t)
		})
	})
	t.Run("an embed taken out elsewhere", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 3, "x")
			p := nextPut(t, u.puts)
			u.show(snap200("201", "general", embeds(shot(0, false))))
			p.ok(t)
			nextPut(t, u.puts)
			ends(t, u)
			u.end(t)
		})
	})
}

// refuseAll refuses the writes of a message of n files, one after another.
func (u *uploadTest) refuseAll(t *testing.T, n int) {
	t.Helper()
	for range n {
		nextPut(t, u.puts).refuse(413, "no")
		synctest.Wait()
	}
}

func TestN204_SeveralFilesWithoutTheirOwnEmbedID(t *testing.T) {
	missing := `{"kind":"upload","write_url":"http://localhost/w/1"}`
	shared := `{"embed_id":"embed_0","kind":"upload","write_url":"http://localhost/w/1"}`
	left := `{"kind":"upload","url":"http://localhost/o"}`
	for name, tc := range map[string]struct {
		second string
		shows  string
		came   []UploadRef
	}{
		"its own":            {second: writeEmbed(1), shows: embeds(shot(1, true)), came: []UploadRef{{1, 1}}},
		"a missing embed_id": {second: missing, shows: embeds(left)},
		"a shared embed_id":  {second: shared, shows: embeds(shot(0, true))},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.sent(t, 3, "", writeEmbed(0), tc.second, writeEmbed(2))
				u.show(snap200("200", "general", embeds(shot(0, false), shot(1, false), shot(2, false))))
				u.refuseAll(t, 3)
				u.show(snap200("201", "general", tc.shows))
				u.h.outbox()
				var got []UploadRef
				for _, oc := range u.h.obs {
					got = append(got, oc.Came...)
				}
				if name == "a shared embed_id" {
					// The first shares it too: neither is told.
					if len(got) != 0 {
						t.Errorf("came %v", got)
					}
				} else if !slices.Equal(got, tc.came) {
					t.Errorf("came %v, want %v", got, tc.came)
				}
				if n := u.ask(); n != 0 {
					t.Errorf("asked %d with an embed there", n)
				}
				u.end(t)
			})
		})
	}
}

// The third table of the brief: what a message with no text is after its
// files.
func TestSeveralFilesCleanup(t *testing.T) {
	all := embeds(shot(0, false), shot(1, false), shot(2, false))
	gone := embeds()
	for name, tc := range map[string]struct {
		caption string
		result  []string
		// writes are the answers of the writes, in order: 'f' refused, 'o' 2xx.
		writes string
		shows  []string
		due    bool
	}{
		"all failed and gone":          {writes: "fff", shows: []string{gone}, due: true},
		"some still there":             {writes: "fff", shows: []string{embeds(shot(1, false))}},
		"one arrived, never its url":   {writes: "ffo", shows: []string{gone}},
		"one shown after all":          {writes: "fff", shows: []string{embeds(shot(1, true)), gone}},
		"another added an embed":       {writes: "fff", shows: []string{embeds(`{"embed_id":"else","kind":"upload"}`)}},
		"another added text":           {writes: "fff", shows: []string{`"text":"hi","embeds":[]`}},
		"with a caption":               {caption: "hi", writes: "fff", shows: []string{`"text":"hi","embeds":[]`}},
		"no address, deleted at once":  {result: []string{`{"embed_id":"embed_0","kind":"upload"}`, `{"embed_id":"embed_1","kind":"upload"}`, `{"embed_id":"embed_2","kind":"upload"}`}, shows: []string{all}, due: true},
		"a wrong count, the card left": {result: writeEmbeds(2), shows: []string{embeds(shot(0, false))}},
		"a wrong count, none left":     {result: writeEmbeds(2), shows: []string{gone}, due: true},
		"a shared write_url, left":     {result: sameAddress("http://localhost/w/0"), shows: []string{all}},
		"a shared write_url, gone":     {result: sameAddress("http://localhost/w/0"), shows: []string{all, gone}, due: true},
		"a missing embed_id, left":     {result: []string{`{"kind":"upload"}`, writeEmbed(1), writeEmbed(2)}, writes: "ff", shows: []string{embeds(`{"kind":"upload"}`)}},
		"a missing embed_id, gone":     {result: []string{`{"kind":"upload"}`, writeEmbed(1), writeEmbed(2)}, writes: "ff", shows: []string{gone}, due: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				if tc.result == nil {
					tc.result = writeEmbeds(3)
				}
				u.sent(t, 3, tc.caption, tc.result...)
				u.show(snap200("200", "general", all))
				for i, w := range tc.writes {
					if d := u.dues(); len(d) != 0 {
						t.Fatalf("due before write %d: %v", i, d)
					}
					p := nextPut(t, u.puts)
					if w == 'o' {
						p.ok(t)
					} else {
						p.refuse(413, "no")
					}
					synctest.Wait()
				}
				for i, s := range tc.shows {
					u.show(snap200(strconv.Itoa(201+i), "general", s))
				}
				want := 0
				if tc.due {
					want = 1
				}
				if n := u.ask(); n != want {
					t.Fatalf("asked %d, want %d", n, want)
				}
				if tc.due {
					u.deletion(t)
				}
				if n := u.ask(); n != 0 {
					t.Error("asked again")
				}
				u.noFrame(t, name)
				u.end(t)
			})
		})
	}
	t.Run("the last failure after the snapshot", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 2, "")
			u.show(snap200("200", "general", embeds(shot(0, false), shot(1, false))))
			nextPut(t, u.puts).refuse(413, "no")
			p := nextPut(t, u.puts)
			u.show(snap200("201", "general", gone))
			if n := u.ask(); n != 0 {
				t.Fatal("asked while one runs")
			}
			p.refuse(413, "no")
			synctest.Wait()
			if n := u.ask(); n != 1 {
				t.Errorf("asked %d", n)
			}
			u.end(t)
		})
	})
	t.Run("none started", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			// The first's dial hangs, then fails; the others are cancelled
			// while they wait. The server still lists all three.
			var hold atomic.Bool
			gate := make(chan struct{})
			u := startClean(t, cleanFrame, func(c *Config) {
				old := c.DialContext
				c.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
					if hold.Load() {
						<-gate
						return nil, errors.New("no route")
					}
					return old(ctx, network, address)
				}
			})
			hold.Store(true)
			_, k := u.sent(t, 3, "")
			u.show(snap200("200", "general", all))
			for _, place := range []int{1, 2} {
				if !u.h.s.CancelUpload(k, place) {
					t.Fatalf("no file %d", place)
				}
			}
			synctest.Wait()
			if n := u.ask(); n != 0 {
				t.Fatal("asked while the first runs")
			}
			close(gate)
			synctest.Wait()
			if n := u.ask(); n != 1 {
				t.Fatalf("asked %d", n)
			}
			u.deletion(t)
			u.end(t)
		})
	})
	for name, do := range map[string]func(*Session, store.Message) (uint64, error){
		"an edit saved":       func(s *Session, m store.Message) (uint64, error) { return s.EditMessage(m, "new", nil) },
		"a deletion of yours": func(s *Session, m store.Message) (uint64, error) { return s.DeleteMessage(m) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.sent(t, 3, "")
				shown := snap200("200", "general", all)
				u.show(shown)
				k, err := do(u.h.s, store.Message{ID: 200, Log: 200, RoomID: "general", Raw: jsontext.Value(shown)})
				if err != nil {
					t.Fatal(err)
				}
				u.c.ReplyError(u.take(t).ID, proto.CodeDenied, "no")
				synctest.Wait()
				u.h.s.DiscardSend(k)
				u.refuseAll(t, 3)
				u.show(snap200("201", "general", gone))
				if n := u.ask(); n != 0 {
					t.Errorf("asked %d", n)
				}
				u.noFrame(t, name)
				u.end(t)
			})
		})
	}
	t.Run("the session ended, the same user again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 3, "")
			u.show(snap200("200", "general", all))
			n := u.again(t, cleanFrame, "guest_1")
			n.show(snap200("202", "general", gone))
			if asked := n.ask(); asked != 1 {
				t.Fatalf("asked %d", asked)
			}
			n.deletion(t)
			n.end(t)
		})
	})
}

func TestSeveralFilesCleanupAtItsTurn(t *testing.T) {
	for name, then := range map[string]string{
		"a file came": embeds(shot(1, true)),
		"text added":  `"text":"hi","embeds":[]`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startClean(t, cleanFrame, nil)
				u.sent(t, 3, "")
				u.show(snap200("200", "general", embeds(shot(0, false), shot(1, false), shot(2, false))))
				u.refuseAll(t, 3)
				u.show(snap200("201", "general", embeds()))
				head := u.blocked(t)
				if n := u.ask(); n != 1 {
					t.Fatalf("asked %d", n)
				}
				u.show(snap200("202", "general", then))
				// The post ahead is discarded: the deletion's turn.
				u.h.s.DiscardSend(head)
				u.noFrame(t, name)
				if c := u.cleanups(); len(c) != 0 {
					t.Errorf("still queued: %+v", c)
				}
				u.end(t)
			})
		})
	}
}

func TestSeveralFilesReadsOnlyNewSnapshots(t *testing.T) {
	st := &sessionState{store: store.New(store.Config{})}
	var ob outbox
	of := &followed{key: 1, msg: 100, several: true, open: 10}
	for i := range 10 {
		ob.finish(&upload{Upload: Upload{Key: 1, Place: i, MessageID: "100", EmbedID: fmt.Sprint("embed_", i)}, of: of}, safeget.ErrNoAnswer)
	}
	st.store.ApplyMessage(jsontext.Value(`{"message_id":"100","log_id":"100","room_id":"general","body":{"text":"x"}}`))
	ob.look(st, nil)
	n := ob.reads
	if n < 1 || n > 10 {
		t.Fatalf("%d reads", n)
	}
	ob.look(st, nil)
	if ob.reads != n {
		t.Fatalf("%d reads with nothing new, after %d", ob.reads, n)
	}
	st.store.ApplyMessage(jsontext.Value(`{"message_id":"100","log_id":"101","room_id":"general","body":{"text":"y"}}`))
	ob.look(st, nil)
	again := ob.reads
	if again <= n || again > n+10 {
		t.Errorf("%d reads after %d", again, n)
	}
	ob.look(st, nil)
	if ob.reads != again {
		t.Errorf("%d reads with nothing new, after %d", ob.reads, again)
	}
}

// Names and refusals with hostile text, for a second file (S-M7).
func TestSeveralFilesHostileNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		u := startUploads(t, nil)
		hostile := "a\x1b]0;t\x07\u202e.png"
		_, p := several(2, "general", "")
		p.Files[1].Name = hostile
		u.send(t, p)
		f := u.take(t)
		if strings.Contains(string(f.Params), "\u202e") {
			t.Errorf("a bidi override sent: %q", f.Params)
		}
		u.c.Reply(f.ID, resultOf(writeEmbed(0), writeEmbed(1)))
		nextPut(t, u.puts).ok(t)
		nextPut(t, u.puts).refuse(413, hostile)
		synctest.Wait()
		ends := u.ended()
		if len(ends) != 2 || ends[1].Name != title(hostile) {
			t.Fatalf("%+v", ends)
		}
		for _, oc := range u.h.obs {
			if s := fmt.Sprintf("%+v %v", oc, ends[1].Err); strings.Contains(s, "/w/1") {
				t.Errorf("an address: %s", s)
			}
		}
		u.end(t)
	})
}

// Over random orders of ends, the limit, cancels, drops, snapshots and the
// session's end, for messages of 1 to 10 files: each file starts at most
// once, has one end and is closed once, and a message with text or a file
// that arrived is never deleted.
func TestSeveralFilesOrders(t *testing.T) {
	var deleted int
	for seed := range uint64(150) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rnd := rand.New(rand.NewPCG(seed, 3))
				u := startClean(t, cleanFrame, nil)
				n := 1 + rnd.IntN(10)
				caption := []string{"", "", "", "hi"}[rnd.IntN(4)]
				fs, k := u.sent(t, n, caption)
				lg := 200
				text, came := caption != "", false
				var cards []string
				for i := range n {
					cards = append(cards, shot(i, false))
				}
				show := func() {
					body := `"text":""`
					if text {
						body = `"text":"hi"`
					}
					lg++
					u.show(snap200(strconv.Itoa(lg), "general", body+`,"embeds":[`+strings.Join(cards, ",")+`]`))
				}
				show()
				started := map[string]int{}
				var running []*gotPut
				takePuts := func() {
					synctest.Wait()
					for {
						select {
						case p := <-u.puts:
							started[path(p)]++
							running = append(running, p)
						default:
							return
						}
					}
				}
				check := func(step string) {
					synctest.Wait()
					for {
						if _, ok := u.c.TryTake("message", `{"deleted":true}`); !ok {
							return
						}
						deleted++
						card := slices.ContainsFunc(cards, func(c string) bool { return strings.Contains(c, "url") })
						if text || came || card {
							t.Errorf("seed %d, after %s: deleted with text %v, a file arrived %v", seed, step, text, came)
						}
					}
				}
				for range 30 {
					takePuts()
					step := ""
					switch rnd.IntN(9) {
					case 0:
						if len(running) > 0 {
							i := rnd.IntN(len(running))
							ok := rnd.IntN(12) == 0
							running[i].answer <- func(w http.ResponseWriter, r *http.Request) {
								_, err := io.Copy(io.Discard, r.Body)
								if !ok && err == nil {
									w.WriteHeader(http.StatusInternalServerError)
								}
							}
							running = slices.Delete(running, i, i+1)
							step = fmt.Sprint("an end ", ok)
							if ok {
								synctest.Wait()
								for _, e := range u.ended() {
									came = came || e.Err == nil
								}
							}
						}
					case 1:
						u.h.s.CancelUpload(k, rnd.IntN(n))
						step = "cancel"
					case 2:
						time.Sleep(time.Duration(rnd.IntN(40)) * time.Second)
						step = "time"
					case 3:
						if len(cards) > 0 {
							i := rnd.IntN(len(cards))
							cards = slices.Delete(cards, i, i+1)
							show()
							step = "a card gone"
						}
					case 4:
						if rnd.IntN(3) == 0 && len(cards) > 0 {
							i := rnd.IntN(len(cards))
							if !strings.Contains(cards[i], "url") {
								cards[i] = strings.Replace(cards[i], `}`, `,"url":"http://localhost/o"}`, 1)
								// A url that comes while the file's write runs may
								// go again without a trace; after a failure the
								// client has seen it.
								for _, e := range u.ended() {
									came = came || strings.Contains(cards[i], fmt.Sprintf(`"embed_%d"`, e.Place))
								}
								show()
								step = "a url"
							}
						}
					case 5:
						if rnd.IntN(4) == 0 {
							text = true
							show()
							step = "text"
						}
					case 6:
						u.ask()
						step = "ask"
					case 7:
						if rnd.IntN(3) == 0 {
							u.c.Close()
							u.h.outbox()
							u.c = u.srv.Accept()
							signInUser(t, u.c, cleanFrame, "guest_1", listAt(strconv.Itoa(lg)))
							u.h.waitState(Live)
							u.serveRoomsAt(strconv.Itoa(lg))
							step = "drop"
						}
					case 8:
						u.ask()
						step = "ask"
					}
					check(step)
				}
				takePuts()
				u.signOut(t)
				u.h.waitState(SignedOut)
				u.h.runEnded()
				u.over = true
				ends := map[int]int{}
				for _, e := range u.ended() {
					ends[e.Place]++
				}
				for i, f := range fs {
					if ends[i] != 1 {
						t.Errorf("seed %d: file %d has %d ends", seed, i, ends[i])
					}
					if c := started[fmt.Sprint("/w/", i)]; c > 1 {
						t.Errorf("seed %d: file %d started %d times", seed, i, c)
					}
					f.closed(t, 1, fmt.Sprint("seed ", seed, " file ", i))
				}
				u.end(t)
			})
		})
	}
	if deleted == 0 {
		t.Error("no order deleted a message")
	}
}

// What is left of the brief's two tables and its orders of events.
func TestSeveralFilesCells(t *testing.T) {
	t.Run("the result under two ids", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			_, p := several(3, "general", "")
			k := u.send(t, p)
			id := u.requeued(t, k)
			u.serveRooms(t)
			id2 := u.take(t).ID
			if id2 == id {
				t.Fatal("the same id")
			}
			u.c.Reply(id, resultOf(writeEmbeds(3)...))
			first := nextPut(t, u.puts)
			u.c.Reply(id2, resultOf(writeEmbeds(3)...))
			noPut(t, u.puts, "a second result")
			if got := u.listed(); len(got) != 3 {
				t.Errorf("listed %v", got)
			}
			first.ok(t)
			for range 2 {
				nextPut(t, u.puts).ok(t)
			}
			noPut(t, u.puts, "each written once")
			if ps := u.endPlaces(); !slices.Equal(ps, []int{0, 1, 2}) {
				t.Errorf("ends %v", ps)
			}
			u.end(t)
		})
	})
	// The result, or a late one, takes every file whatever state the post is
	// in. Each returns the id that it answers.
	for name, reach := range map[string]func(*testing.T, *uploadTest, uint64) string{
		"stalled": func(t *testing.T, u *uploadTest, _ uint64) string {
			id := u.take(t).ID
			time.Sleep(StalledAfter + time.Second)
			return id
		},
		"failed as another user's": func(t *testing.T, u *uploadTest, k uint64) string {
			return u.othersPost(t, k)
		},
		"queued under a new id": func(t *testing.T, u *uploadTest, k uint64) string {
			return u.requeued(t, k)
		},
		"queued under a new id, after a late error": func(t *testing.T, u *uploadTest, k uint64) string {
			id := u.requeued(t, k)
			u.c.ReplyError(id, proto.CodeDenied, "late")
			synctest.Wait()
			if e := u.h.entryOf(k); e.State != Queued {
				t.Fatalf("%+v", e)
			}
			u.serveRooms(t)
			return u.take(t).ID
		},
		"unconfirmed, then written again": func(t *testing.T, u *uploadTest, k uint64) string {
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
		"adopted by a new session": func(t *testing.T, u *uploadTest, _ uint64) string {
			id := u.take(t).ID
			u.signOut(t)
			u.h.waitState(SignedOut)
			u.h.runEnded()
			u.h = adopt(t, u.h)
			u.c = u.srv.Accept()
			u.live(t, "guest_1")
			if again := u.take(t).ID; again != id {
				t.Errorf("adopted: id %s, want %s", again, id)
			}
			return id
		},
	} {
		t.Run("a result, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				fs, p := several(3, "general", "")
				k := u.send(t, p)
				id := reach(t, u, k)
				for _, f := range fs {
					f.closed(t, 0, name)
				}
				u.c.Reply(id, resultOf(writeEmbeds(3)...))
				for i := range fs {
					p := nextPut(t, u.puts)
					noPut(t, u.puts, "beside another")
					if body := p.ok(t); path(p) != fmt.Sprint("/w/", i) || body != fmt.Sprint("file-", i) {
						t.Errorf("file %d: %q at %s", i, body, path(p))
					}
				}
				if ob := u.h.outbox(); len(ob) != 0 {
					t.Errorf("still %+v", ob)
				}
				for _, f := range fs {
					f.closed(t, 1, name)
				}
				u.end(t)
			})
		})
	}
	t.Run("the minute comes as a file ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, _ := u.sent(t, 3, "")
			p := nextPut(t, u.puts)
			time.Sleep(uploadStartAllAfter)
			p.refuse(413, "no") // at the timer's own instant
			got := []string{}
			for range 2 {
				p := nextPut(t, u.puts)
				got = append(got, path(p))
				p.refuse(413, "no")
			}
			slices.Sort(got)
			if !slices.Equal(got, []string{"/w/1", "/w/2"}) {
				t.Errorf("started %v", got)
			}
			time.Sleep(uploadStartAllAfter)
			noPut(t, u.puts, "started again")
			ps := u.endPlaces()
			slices.Sort(ps)
			if !slices.Equal(ps, []int{0, 1, 2}) {
				t.Errorf("ends %v", ps)
			}
			for _, f := range fs {
				f.closed(t, 1, "ended")
			}
			u.end(t)
		})
	})
	for name, starts := range map[string]func(p *gotPut){
		"the file before it ends": func(p *gotPut) { p.refuse(413, "no") },
		"the minute":              func(*gotPut) { time.Sleep(uploadStartAllAfter) },
	} {
		t.Run("a cancel of a waiting file as it starts, "+name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				u := startUploads(t, nil)
				fs, k := u.sent(t, 3, "")
				starts(nextPut(t, u.puts))
				if !u.h.s.CancelUpload(k, 1) {
					t.Fatal("not cancelled")
				}
				synctest.Wait()
				third := false
				for more := true; more; {
					select {
					case p := <-u.puts:
						third = third || path(p) == "/w/2"
					default:
						more = false
					}
				}
				if !third {
					t.Error("the third did not start")
				}
				var ends []UploadEnd
				for _, e := range u.ended() {
					if e.Place == 1 {
						ends = append(ends, e)
					}
				}
				if len(ends) != 1 || !ends[0].Cancelled || !errors.Is(ends[0].Err, context.Canceled) {
					t.Errorf("%+v", ends)
				}
				fs[1].closed(t, 1, "cancelled")
				u.end(t)
			})
		})
	}
	t.Run("deleted, then a file ends before the session looks", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 3, "")
			first := nextPut(t, u.puts)
			var second *gotPut
			u.h.s.cmds <- func(l *loop) { // the session looks once this returns
				l.store.ApplyMessage(jsontext.Value(deletedSnap("201")))
				first.refuse(413, "no")
				second = <-u.puts
			}
			synctest.Wait()
			if second == nil || path(second) != "/w/1" {
				t.Fatalf("second %+v", second)
			}
			second.ok(t)
			noPut(t, u.puts, "deleted")
			ends := map[int]UploadEnd{}
			for _, e := range u.ended() {
				ends[e.Place] = e
			}
			if len(ends) != 3 || ends[0].Cancelled || ends[1].Cancelled || ends[1].Err != nil || !ends[2].Cancelled {
				t.Errorf("%+v", ends)
			}
			u.end(t)
		})
	})
	t.Run("a file ends as the session ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := &Session{uploadDone: make(chan struct{}, 1), obPoke: make(chan struct{}, 1), uploadStop: func() {}, uploadCtx: t.Context()}
			fs := []*testFile{newFile("b"), newFile("c")}
			u := &upload{Upload: Upload{Key: 7}}
			s.ob.uploads = []*upload{u,
				{Upload: Upload{Key: 7, Place: 1, Waiting: true}, file: fs[0]},
				{Upload: Upload{Key: 7, Place: 2, Waiting: true}, file: fs[1]}}
			go func() {
				time.Sleep(uploadStopWait / 2)
				s.uploadEnded(u, nil)
			}()
			s.stopUploads(t.Context())
			s.startWaiting(7) // the minute, late
			ev, _ := s.ob.snapshot(time.Now())
			var got []string
			for _, e := range ev.Uploaded {
				got = append(got, fmt.Sprint(e.Place, " ", e.Err))
			}
			if want := []string{"1 context canceled", "2 context canceled", "0 <nil>"}; !slices.Equal(got, want) || len(ev.Uploads) != 0 {
				t.Errorf("ends %q, listed %+v", got, ev.Uploads)
			}
			for _, f := range fs {
				f.closed(t, 1, "the session's end")
			}
		})
	})
	// The program's end waits for no write, so one can end after another
	// session took the outbox over.
	t.Run("a file ends after an adoption", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, p := several(3, "general", "")
			fs[0].readGate = make(chan struct{})
			u.send(t, p)
			u.c.Reply(u.take(t).ID, resultOf(writeEmbeds(3)...))
			nextPut(t, u.puts)
			u.h.cancel()
			u.h.runEnded()
			if len(u.h.s.ob.uploads) != 1 {
				t.Fatal("the running one has ended")
			}
			s2, err := New(u.h.s.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := s2.Adopt(u.h.s); err != nil {
				t.Fatal(err)
			}
			close(fs[0].readGate)
			time.Sleep(uploadStopWait)
			fs[0].closed(t, 1, "ended")
			if g := s2.ob.followed; len(g) != 1 || len(g[0].failed) != 2 || g[0].open != 1 {
				t.Errorf("the adopted record changed: %+v", g[0])
			}
		})
	})
	t.Run("a cancel of a running one whose read hangs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			fs, p := several(2, "general", "")
			fs[0].readGate = make(chan struct{})
			k := u.send(t, p)
			u.c.Reply(u.take(t).ID, resultOf(writeEmbeds(2)...))
			nextPut(t, u.puts)
			u.h.s.CancelUpload(k, 0)
			time.Sleep(2 * time.Second) // Put waits a short while for the read
			if p := nextPut(t, u.puts); path(p) != "/w/1" {
				t.Errorf("then %s", path(p))
			}
			close(fs[0].readGate)
			u.end(t)
		})
	})
	t.Run("a hanging read and the minute", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.h.s.uploadWait = time.Second // read by the loop at the result, after this
			fs, p := several(2, "general", "")
			fs[0].readGate = make(chan struct{})
			u.send(t, p)
			u.c.Reply(u.take(t).ID, resultOf(writeEmbeds(2)...))
			nextPut(t, u.puts)
			time.Sleep(time.Second)
			if p := nextPut(t, u.puts); path(p) != "/w/1" {
				t.Errorf("then %s", path(p))
			}
			close(fs[0].readGate)
			u.end(t)
		})
	})
	t.Run("no address for the second while the first runs", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startUploads(t, nil)
			u.sent(t, 3, "", writeEmbed(0), `{"kind":"upload"}`, writeEmbed(2))
			p := nextPut(t, u.puts)
			noPut(t, u.puts, "beside the first")
			p.ok(t)
			if p := nextPut(t, u.puts); path(p) != "/w/2" {
				t.Errorf("then %s", path(p))
			}
			u.end(t)
		})
	})
	t.Run("two ends in one event, in the order they ended", func(t *testing.T) {
		var ob outbox
		of := &followed{key: 1, msg: 200, several: true, open: 3}
		for _, place := range []int{2, 0} {
			ob.finish(&upload{Upload: Upload{Key: 1, Place: place, MessageID: "200"}, of: of}, safeget.ErrNoAnswer)
		}
		ev, ok := ob.snapshot(time.Now())
		if !ok {
			ob.dirty = true
			ev, _ = ob.snapshot(time.Now())
		}
		if len(ev.Uploaded) != 2 || ev.Uploaded[0].Place != 2 || ev.Uploaded[1].Place != 0 {
			t.Errorf("%+v", ev.Uploaded)
		}
	})
	t.Run("shown before the end is told", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 2, "")
			u.show(snap200("201", "general", embeds(shot(0, true), shot(1, false))))
			nextPut(t, u.puts).refuse(413, "no")
			synctest.Wait()
			if e := u.oneEnd(t); !e.Came {
				t.Errorf("%+v", e)
			}
			nextPut(t, u.puts).refuse(413, "no")
			u.show(snap200("202", "general", embeds()))
			if n := u.ask(); n != 0 {
				t.Errorf("asked %d for a file that came", n)
			}
			u.end(t)
		})
	})
	t.Run("shown while it runs, gone, then failed", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 2, "")
			p := nextPut(t, u.puts)
			u.show(snap200("201", "general", embeds(shot(0, true), shot(1, false))))
			u.show(snap200("202", "general", embeds()))
			p.refuse(413, "no")
			nextPut(t, u.puts).refuse(413, "no")
			synctest.Wait()
			if n := u.ask(); n != 1 {
				t.Errorf("asked %d, as for one that never came", n)
			}
			u.end(t)
		})
	})
	t.Run("asked, then a file comes before its turn", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 2, "")
			u.show(snap200("200", "general", embeds(shot(0, false), shot(1, false))))
			u.refuseAll(t, 2)
			u.show(snap200("201", "general", embeds()))
			head := u.blocked(t)
			u.ask()
			u.show(snap200("202", "general", embeds(shot(0, true))))
			u.show(snap200("203", "general", embeds()))
			u.h.s.DiscardSend(head)
			u.noFrame(t, "a file came meanwhile")
			u.end(t)
		})
	})
	t.Run("asked, then a file comes after its turn", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			u := startClean(t, cleanFrame, nil)
			u.sent(t, 2, "")
			u.show(snap200("200", "general", embeds(shot(0, false), shot(1, false))))
			u.refuseAll(t, 2)
			u.show(snap200("201", "general", embeds()))
			u.ask()
			id := u.deletion(t).ID
			u.show(snap200("202", "general", embeds(shot(1, true))))
			if len(u.cleanups()) != 1 {
				t.Error("the deletion that is out is gone")
			}
			u.c.ReplyError(id, proto.CodeDenied, "no") // the server decides
			synctest.Wait()
			if c := u.cleanups(); len(c) != 0 {
				t.Errorf("still %+v", c)
			}
			if n := u.ask(); n != 0 {
				t.Errorf("asked %d again", n)
			}
			u.noFrame(t, "a file came")
			u.end(t)
		})
	})
	t.Run("closed for good", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			srv := fakeserver.StartMem(t)
			fs := []*testFile{newFile("a"), newFile("b")}
			h := startWith(t, srv, nil, func(s *Session) {
				s.ob.uploads = []*upload{
					{Upload: Upload{Key: 7}},
					{Upload: Upload{Key: 7, Place: 1, Waiting: true}, file: fs[0]},
					{Upload: Upload{Key: 7, Place: 2, Waiting: true}, file: fs[1]},
				}
			})
			srv.Accept().Notify("user", `{}`)
			h.waitState(Closed)
			var ends []UploadEnd
			for _, oc := range h.obs {
				ends = append(ends, oc.Uploaded...)
			}
			if len(ends) != 3 {
				t.Errorf("before the last state: %+v", ends)
			}
			h.runEnded()
			for _, f := range fs {
				f.closed(t, 1, "closed for good")
			}
		})
	})
}
