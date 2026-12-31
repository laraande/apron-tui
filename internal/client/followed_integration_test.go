//go:build integration

package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/safeget"
)

// A refused file against aprond (M4.2a8, B6, B12): without a caption the
// message ends as a tombstone; with one it keeps its text, and no save is
// sent.
func TestUploadOutcomeAgainstAprond(t *testing.T) {
	addr, _ := startAprondWith(t, "--upload.max-mb", "1")
	s, err := New(Config{Address: addr, Name: "Ada", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)

	var room string
	posted := map[uint64]string{}
	msgs := map[string]proto.Message{}
	ends, dues, saves := map[uint64]UploadEnd{}, map[uint64]bool{}, 0
	until := func(what string, cond func() bool) {
		t.Helper()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for !cond() {
			select {
			case e := <-events:
				switch e := e.(type) {
				case RoomsListed:
					if room == "" && len(e.Joined) > 0 {
						room = e.Joined[0].ID
					}
				case OutboxChanged:
					for _, c := range e.Confirmed {
						posted[c.Key] = c.MessageID
					}
					for _, u := range e.Uploaded {
						ends[u.Key] = u
					}
					for _, d := range e.Due {
						dues[d.Key] = true
						s.DeleteEmptied(d.Key)
					}
					for _, o := range e.Entries {
						if o.Save != nil {
							saves++
						}
					}
				case MessageApplied:
					msgs[e.Message.MessageID] = e.Message
				}
			case <-tick.C:
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v", what, ctx.Err())
			}
		}
	}
	until("a room", func() bool { return room != "" })
	send := func(text string) uint64 {
		t.Helper()
		f := &testFile{data: make([]byte, 2<<20)}
		k, err := s.Send(Post{RoomID: room, Text: text, Files: []PostFile{{File: f, Name: "big.bin", Size: 2 << 20}}})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	// Whether the message's snapshot lacks the upload.
	lacks := func(k uint64) bool {
		m, ok := msgs[posted[k]]
		if !ok || m.Body == nil {
			return false
		}
		list, _ := m.Body.Embeds.Get()
		return len(list) == 0
	}

	captioned := send("the caption")
	until("the card to go", func() bool { _, ok := ends[captioned]; return ok && lacks(captioned) })
	if ends[captioned].Err == nil || dues[captioned] || saves != 0 {
		t.Errorf("end %+v, due %v, %d saves", ends[captioned], dues[captioned], saves)
	}

	empty := send("")
	until("a tombstone", func() bool { return isDeleted(msgs[posted[empty]]) })
	if !dues[empty] || dues[captioned] {
		t.Errorf("due %v", dues)
	}
	if isDeleted(msgs[posted[captioned]]) {
		t.Error("the captioned message is deleted")
	}
	cancel()
	<-done
}

func isDeleted(m proto.Message) bool {
	d, _ := m.Deleted.Get()
	return d
}

// Three files in one message all get their url (slice M4.2b2, C19), each under
// its own title (N18: the addresses are in the request's order); with a total
// too small for the third, that one ends with 413 and the message keeps the
// others.
func TestIntegrationSeveralFiles(t *testing.T) {
	addr, _ := startAprondWith(t, "--upload.max-message-mb", "1")
	s, err := New(Config{Address: addr, Name: "Ada", Agent: "apron-tui/test"})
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

	var room string
	posted := map[uint64]string{}
	msgs := map[string]proto.Message{}
	ends := map[uint64]map[int]UploadEnd{}
	until := func(what string, cond func() bool) {
		t.Helper()
		for !cond() {
			select {
			case e := <-events:
				switch e := e.(type) {
				case RoomsListed:
					if room == "" && len(e.Joined) > 0 {
						room = e.Joined[0].ID
					}
				case OutboxChanged:
					for _, c := range e.Confirmed {
						posted[c.Key] = c.MessageID
					}
					for _, u := range e.Uploaded {
						if ends[u.Key] == nil {
							ends[u.Key] = map[int]UploadEnd{}
						}
						ends[u.Key][u.Place] = u
					}
				case MessageApplied:
					msgs[e.Message.MessageID] = e.Message
				}
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v", what, ctx.Err())
			}
		}
	}
	until("a room", func() bool { return room != "" })
	send := func(size int) uint64 {
		t.Helper()
		p := Post{RoomID: room, Text: "three"}
		for _, name := range []string{"a.bin", "b.bin", "c.bin"} {
			p.Files = append(p.Files, PostFile{File: &testFile{data: bytes.Repeat([]byte(name[:1]), size)}, Name: name, Size: int64(size), Type: "application/octet-stream"})
		}
		k, err := s.Send(p)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	// How many of the message's embeds have a url, and how many there are.
	urls := func(k uint64) (with, all int) {
		m, ok := msgs[posted[k]]
		if !ok || m.Body == nil {
			return 0, 0
		}
		list, _ := m.Body.Embeds.Get()
		for _, e := range list {
			if proto.ReadEmbed(e).URL != "" {
				with++
			}
		}
		return with, len(list)
	}

	all := send(100 << 10)
	until("three urls", func() bool { with, n := urls(all); return len(ends[all]) == 3 && with == 3 && n == 3 })
	for i, e := range ends[all] {
		if e.Err != nil {
			t.Errorf("file %d: %v", i, e.Err)
		}
	}

	m := msgs[posted[all]]
	list, _ := m.Body.Embeds.Get()
	for i, raw := range list {
		var e struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		}
		if err := proto.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		want := []string{"a", "b", "c"}[i]
		if e.Title != want+".bin" {
			t.Errorf("embed %d has the title %q", i, e.Title)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || string(body) != strings.Repeat(want, 100<<10) {
			t.Errorf("%s: %s, %d bytes that start %.3q, %v", e.Title, res.Status, len(body), body, err)
		}
	}

	over := send(400 << 10)
	until("two urls", func() bool { with, n := urls(over); return len(ends[over]) == 3 && with == 2 && n == 2 })
	var refused *safeget.RefusedError
	if ends[over][0].Err != nil || ends[over][1].Err != nil ||
		!errors.As(ends[over][2].Err, &refused) || refused.Code != 413 {
		t.Errorf("%+v", ends[over])
	}
}
