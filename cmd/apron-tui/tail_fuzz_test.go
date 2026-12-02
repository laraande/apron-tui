package main

import (
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/out"
	"github.com/laraande/apron-tui/internal/proto"
)

// FuzzTailLine feeds a message record from the server, a room title, and a
// filter through tailer.message for every change. Each change prints at
// most one line, with no control character, escape, or bidi control.
func FuzzTailLine(f *testing.F) {
	f.Add(`{"message_id":"1","log_id":"1","room_id":"r","from":{"user_id":"u","name":"A"},"body":{"text":"hi\nthere","embeds":[{"kind":"append","title":"t"},{}]}}`, "Room", "")
	f.Add(`{"message_id":"1","log_id":"9","room_id":"r","prev_room_id":"q","from":{"user_id":"u"},"body":{"text":"\u001b[2Jx\u202e"}}`, "\u202e", "q")
	f.Add(`{"room_id":"","body":{"text":"notice"}}`, "", "r")
	f.Fuzz(func(t *testing.T, raw, title, want string) {
		var m proto.Message
		if proto.Unmarshal([]byte(raw), &m) != nil {
			return
		}
		var ob syncBuf
		tl := &tailer{o: out.New(&ob), e: out.New(&ob), want: want, titles: map[string]string{m.PrevRoomID: title},
			now: func() time.Time { return time.Unix(0, 0) }, loc: time.UTC}
		changes := []client.Change{client.ChangeNew, client.ChangeEdited, client.ChangeMoved, client.ChangeDeleted, client.ChangeUpdated, client.ChangeNotice}
		for _, ch := range changes {
			tl.message(client.MessageApplied{Change: ch, Message: m, Raw: []byte(raw), RoomTitle: title})
		}
		got := ob.String()
		if n := strings.Count(got, "\n"); n > len(changes) {
			t.Fatalf("%d lines for %d changes:\n%q", n, len(changes), got)
		}
		for _, r := range got {
			if (r < 0x20 && r != '\n') || (r >= 0x7f && r <= 0x9f) || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
				t.Fatalf("control %U in output:\n%q", r, got)
			}
		}
	})
}
