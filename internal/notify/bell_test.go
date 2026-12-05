package notify

import (
	"strconv"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	var l Limiter
	t0 := time.Unix(1000, 0)
	steps := []struct {
		room string
		at   time.Duration
		want bool
	}{
		{"a", 0, true},
		{"b", 500 * time.Millisecond, false}, // one a second overall
		{"b", time.Second, true},
		{"a", 5 * time.Second, false}, // a rang under 10 s ago
		{"a", 10 * time.Second, true},
		{"b", 10*time.Second + 500*time.Millisecond, false},
		{"c", 11 * time.Second, true},
	}
	for i, s := range steps {
		if got := l.Allow(s.room, t0.Add(s.at)); got != s.want {
			t.Errorf("step %d (%s at %v): %v, want %v", i, s.room, s.at, got, s.want)
		}
	}
}

// A thousand mentions in a minute ring at most six times per room
// (docs/DESIGN.md §12 M4, S-L7; the full test with the UI stays in M4).
func TestLimiterBusyRoom(t *testing.T) {
	var l Limiter
	t0 := time.Unix(1000, 0)
	n := 0
	for i := range 1000 {
		if l.Allow("a", t0.Add(time.Duration(i)*time.Minute/1000)) {
			n++
		}
	}
	if n > 6 {
		t.Errorf("%d rings in a minute", n)
	}
}

func TestLimiterManyRooms(t *testing.T) {
	var l Limiter
	t0 := time.Unix(1000, 0)
	for i := range 500 {
		l.Allow("r"+strconv.Itoa(i), t0.Add(time.Duration(i)*time.Second))
	}
	if len(l.rang) > 64 {
		t.Errorf("%d rooms kept", len(l.rang))
	}
}
