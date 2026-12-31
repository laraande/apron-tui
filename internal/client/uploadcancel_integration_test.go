//go:build integration

package client

import (
	"context"
	"testing"
	"time"
)

// A write cancelled in the middle, against aprond (M4.2a3, B10; N109): the
// message stays with its caption, and aprond fails the write, so that its
// next snapshot has no file.
func TestN109_CancelAgainstAprond(t *testing.T) {
	addr := startAprond(t)
	s, err := New(Config{Address: addr, Name: "Ada", Agent: "apron-tui/test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	events := readEvents(s)

	var room, message string
	var ends []UploadEnd
	embeds := -1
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
					ends = append(ends, e.Uploaded...)
				case MessageApplied:
					if b := e.Message.Body; b != nil {
						if txt, _ := b.Text.Get(); txt == "the caption" {
							list, _ := b.Embeds.Get()
							message, embeds = e.Message.MessageID, len(list)
						}
					}
				}
			case <-tick.C:
			case <-ctx.Done():
				t.Fatalf("waiting for %s: %v", what, ctx.Err())
			}
		}
	}
	until("a room", func() bool { return room != "" })

	// The file's second half is never read, so the write is in its middle.
	half := make(chan struct{})
	defer close(half)
	f := &halfFile{testFile: testFile{data: make([]byte, 4<<20)}, gate: half}
	k, err := s.Send(Post{RoomID: room, Text: "the caption", Files: []PostFile{{File: f, Name: "big.bin", Size: 4 << 20}}})
	if err != nil {
		t.Fatal(err)
	}
	until("the card and some bytes", func() bool {
		n, ok := s.UploadSent(k, 0)
		return ok && n > 0 && embeds == 1
	})
	id := message
	if !s.CancelUpload(k, 0) {
		t.Fatal("no write runs")
	}
	until("the card to go", func() bool { return embeds == 0 && len(ends) == 1 })
	if message != id || !ends[0].Cancelled || ends[0].Taken || ends[0].Err == nil {
		t.Errorf("message %s, was %s; end %+v", message, id, ends[0])
	}
	cancel()
	<-done
}

// halfFile is a file whose reads past its first half wait for gate.
type halfFile struct {
	testFile
	gate chan struct{}
}

func (f *halfFile) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(f.data))/2 {
		<-f.gate
	}
	return f.testFile.ReadAt(p, off)
}
