package client

import (
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// Your own typing (§4.6; docs/DESIGN.md §8.9 "Send typing"; slice M3.9b2,
// docs/briefs/M3.9b2.md, its times and the cap in
// docs/briefs/fix-typing-send-limit.md). The UI says when the message draft
// changes and when it ends (SetTyping); the loop keeps which room the server
// was told of, and writes the activity notifications. Nothing is queued: a
// change that cannot be sent is dropped, and there is no timer.

const (
	// typingFor is the `typing` of a start, in seconds.
	typingFor = 15
	// typingAgain is how long after a start the next change sends one.
	typingAgain = 12 * time.Second
	// typingCap is how many updates, starts and stops together, go in any
	// typingWindow. N196: a server may limit them, and the spec gives it no
	// way to say so.
	typingCap    = 8
	typingWindow = time.Minute
)

// typedTimes are when the last typingCap updates were written, oldest
// first, a zero time for one not written. They are the session's, not one
// connection's or one account's.
type typedTimes [typingCap]time.Time

func (u *typedTimes) add(at time.Time) {
	copy(u[:], u[1:])
	u[typingCap-1] = at
}

// full says that a start written at now would leave no place for its own
// stop: the last typingCap-1 updates are all within typingWindow.
func (u *typedTimes) full(now time.Time) bool {
	return now.Sub(u[1]) < typingWindow
}

// typingDraft is what the UI said of the message draft since the loop
// last looked.
type typingDraft struct {
	// room is the draft's room with a change not yet looked at, "" for
	// none; gen is Session.liveGen at that change.
	room string
	gen  uint64
	// ends counts the drafts that ended. An end drops the change before
	// it, so no start made before an end goes after its stop.
	ends uint64
}

// typingTold is what one connection told the server.
type typingTold struct {
	// room was last told, at at; "" for none.
	room string
	at   time.Time
	// ends is typingDraft.ends as last looked at.
	ends uint64
	// dead: a write failed; the connection is ending.
	dead bool
}

// SetTyping says that the message draft of room changed, or, with "",
// that the message draft ended: sent, cleared, turned into something
// else, or left for another room. It never blocks, and the latest wins
// (§4.6).
func (s *Session) SetTyping(room string) {
	s.typingMu.Lock()
	s.typingIn.room = room
	if room == "" {
		s.typingIn.ends++
	} else {
		s.typingIn.gen = s.liveGen.Load()
	}
	s.typingMu.Unlock()
	select {
	case s.typingPoke <- struct{}{}:
	default:
	}
}

// takeDraft is what SetTyping said, its change consumed. With inOrder it
// takes nothing, and says false, while asks of the UI wait in cmds: a
// change made after an ask (SetStatus) must not overtake it (B5). What was
// said is seen under the mutex, so an ask made before it is seen too.
func (s *Session) takeDraft(inOrder bool) (typingDraft, bool) {
	s.typingMu.Lock()
	defer s.typingMu.Unlock()
	if inOrder && len(s.cmds) > 0 {
		return typingDraft{}, false
	}
	d := s.typingIn
	s.typingIn.room = ""
	return d, true
}

// typingSendStep forgets what no longer stands, sends the stop and the
// start that are due, and drops the rest. It runs after each turn of the
// loop.
func (l *loop) typingSendStep() {
	t := &l.told
	d, ok := l.s.takeDraft(true)
	if !ok {
		d.ends = t.ends // the turn that runs the last ask looks again
	}
	ended := d.ends != t.ends
	t.ends = d.ends
	now := time.Now()
	can := !t.dead && l.state == Live && l.server.HasCapability("activity") && l.retryLeft() == 0
	// Forgotten, with no stop: the 15 s are over, or the connection, the
	// room or an id-less retry_after since the start took it (B6, B7).
	if t.room != "" && (!can || now.Sub(t.at) >= typingFor*time.Second || !l.takesActivity(t.room) ||
		l.retry > 0 && !l.retryAt.Before(t.at)) {
		t.room = ""
	}
	if !can {
		return
	}
	// N191: nothing while invisible, but a told room gets its stop.
	invisible := l.invisible()
	if t.room != "" && (ended || invisible) {
		l.writeTyping(t.room, 0)
		t.room = ""
	}
	if t.dead || invisible || d.room == "" || d.gen != l.s.liveGen.Load() || !l.takesActivity(d.room) {
		return
	}
	// A start goes only where its stop fits too, so no stop is ever held
	// back. A held one is dropped, and a told room stays told.
	if t.room == d.room && now.Sub(t.at) < typingAgain || l.st.typed.full(now) {
		return
	}
	if l.writeTyping(d.room, typingFor) {
		t.room, t.at = d.room, now
	}
}

// writeTyping writes one activity notification; false when it could not.
func (l *loop) writeTyping(room string, seconds int) bool {
	err := l.notify(proto.MethodActivity, proto.TypingNotice{RoomID: room, Typing: seconds})
	if err != nil {
		l.s.log.Debug("typing write failed", "err", err.Error())
		l.told.dead = true
		return false
	}
	l.st.typed.add(time.Now())
	return true
}
