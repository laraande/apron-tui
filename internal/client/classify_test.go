package client

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

func mustMsg(t *testing.T, raw string) *proto.Message {
	t.Helper()
	var m proto.Message
	if err := proto.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

const (
	created  = `{"message_id":"100","log_id":"100","room_id":"a","from":{"user_id":"u"},"body":{"text":"hi"}}`
	edited   = `{"message_id":"100","log_id":"200","room_id":"a","from":{"user_id":"u"},"body":{"text":"hi!"}}`
	moved    = `{"message_id":"100","log_id":"200","room_id":"b","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"hi"}}`
	movedEd  = `{"message_id":"100","log_id":"200","room_id":"b","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"changed"}}`
	deleted  = `{"message_id":"100","log_id":"300","room_id":"a","from":{"user_id":"u"},"deleted":true}`
	notice   = `{"from":{"user_id":"~server"},"body":{"text":"hello"}}`
	termLive = `{"message_id":"100","log_id":"200","room_id":"a","from":{"user_id":"u"},"body":{"text":"","embeds":[{"kind":"terminal","title":"make"}]}}`
	termDone = `{"message_id":"100","log_id":"300","room_id":"a","from":{"user_id":"u"},"body":{"text":"done"}}`
)

// N7: "(edited)" for a later snapshot, except moves and live embeds.
func TestN7_ClassifyLaterSnapshots(t *testing.T) {
	tests := []struct {
		name      string
		msg, prev string
		want      Change
	}{
		{"creation", created, "", ChangeNew},
		{"edit", edited, created, ChangeEdited},
		{"edit of an unseen message", edited, "", ChangeEdited},
		{"tombstone", deleted, edited, ChangeDeleted},
		{"transient notice", notice, "", ChangeNotice},
		{"move, body unchanged", moved, created, ChangeMoved},
		{"move of an unseen message", moved, "", ChangeMoved},
		{"move with a new body is an edit", movedEd, created, ChangeEdited},
		{"live embed grows", termLive, "", ChangeUpdated},
		{"snapshot after a live embed", termDone, termLive, ChangeUpdated},
	}
	for _, tt := range tests {
		var prev jsontext.Value
		if tt.prev != "" {
			prev = jsontext.Value(tt.prev)
		}
		if got := classify(mustMsg(t, tt.msg), prev); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
