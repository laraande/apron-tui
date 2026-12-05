package notify

import "time"

// The bell (docs/DESIGN.md §8.11): the terminal's BEL, the default output
// of `notify`. OSC 9 and OSC 777 come with M4.

// Bell is the sequence that rings the terminal's bell.
const Bell = "\a"

// The rate rule of docs/DESIGN.md §8.11 [S-L7]: at most one ring per room
// in RoomEvery, and one in Every overall.
const (
	RoomEvery = 10 * time.Second
	Every     = time.Second
)

// Limiter applies the rate rule. The zero value is ready.
type Limiter struct {
	rang map[string]time.Time // each room's last ring
	last time.Time            // the last ring of all
}

// Allow reports whether a ring for room may sound at now, and notes it
// when it may. One held back is not rung later: it would only repeat the
// next.
func (l *Limiter) Allow(room string, now time.Time) bool {
	if !l.last.IsZero() && now.Sub(l.last) < Every {
		return false
	}
	if t, ok := l.rang[room]; ok && now.Sub(t) < RoomEvery {
		return false
	}
	if l.rang == nil {
		l.rang = map[string]time.Time{}
	}
	if len(l.rang) >= 64 {
		// Rooms that rang long ago no longer hold anything back.
		for k, t := range l.rang {
			if now.Sub(t) >= RoomEvery {
				delete(l.rang, k)
			}
		}
	}
	l.rang[room], l.last = now, now
	return true
}
