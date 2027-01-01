package ui

import (
	"slices"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
)

// C17: the quit question counts the files that wait as it does the running
// ones (slice M4.2b2, B13), also with their rows (M4.2b3, B1).
func TestQuitCountsAWaitingFile(t *testing.T) {
	m, s := rowShell(Options{}, 80, 24)
	view := viewOf(rec{id: adaMsg, from: "ada", name: "Ada"})
	view.RoomID = "general"
	feed(m, serverMsg{0, view})
	run, wait := write(1, "a.png", 820, adaMsg), write(1, "b.png", 820, adaMsg)
	wait.Place, wait.Waiting = 1, true
	s[1] = 5
	// The session has no bytes for a waiting one.
	m.uploadSent = func(_ int, key uint64, place int) (int64, bool) {
		n, ok := s[key]
		return n, ok && place == run.Place
	}
	feed(m, writes(run))
	if got := m.uploading(); got != 1 {
		t.Fatalf("%d uploading", got)
	}
	feed(m, writes(run, wait))
	if q, _ := m.quitQuestion(); q != "quit and stop 2 uploads? y/N" {
		t.Errorf("asks %q", q)
	}
	pass(m, 2*time.Second)
	want := []string{"  ↑ a.png  5 of 820 B", "  ↑ b.png  waiting its turn"}
	if got := uploadsShown(m); !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	if q, _ := m.quitQuestion(); q != "quit and stop 2 uploads? y/N" {
		t.Errorf("with rows, asks %q", q)
	}
}

// A cancel names the file of the message whose row it is on, by its place
// (slice M4.2b2, B7, B8).
func TestCancelNamesTheFilesPlace(t *testing.T) {
	m, s := rowShell(Options{}, 80, 24)
	second := write(1, "b.png", 820, 0) // the first one's write has ended
	second.Place = 1
	s[1] = 5
	var got []client.UploadRef
	m.uploadCancel = func(_ int, key uint64, place int) bool {
		got = append(got, client.UploadRef{Key: key, Place: place})
		return true
	}
	running(m, s, second)
	keys(m, "up")
	if n := selName(m); n != "b.png" {
		t.Fatalf("on %q", n)
	}
	past(m)
	keys(m, "d")
	if !slices.Equal(got, []client.UploadRef{{Key: 1, Place: 1}}) {
		t.Errorf("cancelled %v", got)
	}
}
