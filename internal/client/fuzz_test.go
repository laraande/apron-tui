package client

import (
	"context"
	"encoding/json/jsontext"
	"log/slog"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// FuzzApplyMessage feeds two message notifications from the server through
// the store and classify. Neither may panic, and every reported change is
// for a snapshot the store now shows.
func FuzzApplyMessage(f *testing.F) {
	a := `{"message_id":"100","log_id":"100","room_id":"r","from":{"user_id":"u"},"body":{"text":"a"}}`
	a2 := `{"message_id":"100","log_id":"250","room_id":"r","prev_room_id":"q","from":{"user_id":"u"},"body":{"text":"a","embeds":[{"kind":"append","url":"https://x/"}]}}`
	b := `{"message_id":"200","log_id":"300","room_id":"r","from":{"user_id":"u"},"body":{"text":"b"},"reply_to":` + a2 + `}`
	f.Add(a, a2)
	f.Add(b, a)
	f.Add(a2, `{"message_id":"100","log_id":"400","room_id":"r","deleted":true}`)
	f.Add(`{"room_id":"r","body":{"text":"notice"}}`, `{"reply_to":{"reply_to":{}}}`)
	f.Fuzz(func(t *testing.T, x, y string) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		log := slog.New(slog.DiscardHandler)
		// A server with rooms: no message adds one (RoomList).
		l := &loop{s: &Session{log: log, events: make(chan Event, 8)}, ctx: ctx, st: &sessionState{side: sidebar{hasRooms: true}}}
		l.store = store.New(store.Config{History: true, Logger: log})
		for _, raw := range []string{x, y} {
			l.applyMessage(jsontext.Value(raw))
			for len(l.s.events) > 0 {
				e := (<-l.s.events).(MessageApplied)
				if e.Change == ChangeNotice {
					continue
				}
				id, err := parseIDs(e.Message.MessageID, e.Message.LogID)
				if err != nil {
					t.Fatalf("reported a message with invalid ids: %+v", e.Message)
				}
				if cur, ok := l.store.Message(id[0]); !ok || cur.Log != id[1] || !cur.Delivered {
					t.Fatalf("reported %s@%s, store shows %+v", e.Message.MessageID, e.Message.LogID, cur)
				}
			}
		}
	})
}

func parseIDs(id, lg string) ([2]store.LogID, error) {
	a, err := proto.ParseLogID(id)
	if err != nil {
		return [2]store.LogID{}, err
	}
	b, err := proto.ParseLogID(lg)
	return [2]store.LogID{a, b}, err
}
