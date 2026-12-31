//go:build integration

package client

import (
	"context"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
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
		k, err := s.Send(Post{RoomID: room, Text: text, File: &PostFile{File: f, Name: "big.bin", Size: 2 << 20}})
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
