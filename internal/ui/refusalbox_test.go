package ui

import (
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/proto"
)

// A refused join is said in a box above the input until it is acknowledged:
// letters go to the draft under it, the Enter that closes it sends nothing,
// and another one, later, sends.
func TestRefusalBoxStaysUntilAcknowledged(t *testing.T) {
	m, s, _ := leaveShell(Options{}, 100, 24)
	feed(m, joinEnd(7, "lab", &proto.Error{Code: proto.CodeDenied, Message: "This room is by invitation only"}))
	step(m, settleTime)
	keys(m, typed("hello")...)
	got := text(m)
	for _, want := range []string{"not joined: ", "This room is by invitation only", "Enter ok"} {
		if !strings.Contains(got, want) {
			t.Errorf("after typing, the screen lacks %q:\n%s", want, got)
		}
	}
	if string(m.draft) != "hello" {
		t.Errorf("draft %q", string(m.draft))
	}
	keys(m, "enter")
	if len(s.posts) != 0 || string(m.draft) != "hello" {
		t.Errorf("the Enter that closes the box: sent %v, draft %q", s.posts, string(m.draft))
	}
	if strings.Contains(text(m), "invitation only") {
		t.Error("the box is still there after Enter")
	}
	step(m, enterAgain) // a press of its own, not the first one held down
	keys(m, "enter")
	if len(s.posts) != 1 {
		t.Errorf("the second Enter: sent %v", s.posts)
	}
}
