package client

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// TestWireWriteCtx: a write is bounded by the connection's life and by
// ReadTimeout, never by anything else.
func TestWireWriteCtx(t *testing.T) {
	life, end := context.WithCancel(context.Background())
	w := &wire{life: life}
	wctx, cancel := w.writeCtx()
	defer cancel()
	dl, ok := wctx.Deadline()
	if !ok || time.Until(dl) > ReadTimeout || time.Until(dl) < ReadTimeout-time.Second {
		t.Fatalf("deadline in %v, want about %v", time.Until(dl), ReadTimeout)
	}
	end()
	select {
	case <-wctx.Done():
	case <-time.After(time.Second):
		t.Fatal("the write's context outlived the connection")
	}
}

// TestWireWriteErr: a failed write is told apart by whether it ran into
// writeCtx's deadline; its text is the library's.
func TestWireWriteErr(t *testing.T) {
	w := &wire{life: context.Background()}
	if err := w.writeErr(context.Background(), nil); err != nil {
		t.Fatalf("writeErr(nil) = %v", err)
	}
	cause := errors.New("broken pipe")
	err := w.writeErr(context.Background(), cause)
	if !errors.Is(err, cause) || err.Error() != cause.Error() || writeTimedOut(err) {
		t.Fatalf("lost write: %v (timed out %v)", err, writeTimedOut(err))
	}
	expired, cancel := context.WithTimeout(context.Background(), -time.Second)
	defer cancel()
	if err := w.writeErr(expired, cause); !writeTimedOut(err) {
		t.Fatalf("write past its deadline: %v, not timed out", err)
	}
	canceled, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if err := w.writeErr(canceled, cause); writeTimedOut(err) {
		t.Fatal("a write ended with the connection counts as timed out")
	}
	if writeTimedOut(cause) {
		t.Fatal("a plain error counts as a timed-out write")
	}
}

// TestWireSilence: dead after 2 × the ping interval + 10 s of silence
// (docs/DESIGN.md §5.2 step 3), and the WebSocket interval for ping 0 or
// NaN (N41).
func TestWireSilence(t *testing.T) {
	for _, tt := range []struct {
		sec  float64
		want time.Duration
	}{
		{20, 50 * time.Second},
		{1, 2*MinPing + 10*time.Second},
		{1e9, 2*MaxPing + 10*time.Second},
		{0, 2*WSPingInterval + 10*time.Second},
		{-1, 2*WSPingInterval + 10*time.Second},
		{math.NaN(), 2*WSPingInterval + 10*time.Second},
	} {
		w := &wire{life: context.Background(), base: time.Now()}
		w.setPing(tt.sec)
		if got := time.Duration(w.limit.Load()); got != tt.want {
			t.Errorf("setPing(%v): limit %v, want %v", tt.sec, got, tt.want)
		}
		if (w.pingTick() != nil) != (tt.sec > 0) {
			t.Errorf("setPing(%v): app pings %v", tt.sec, w.pingTick() != nil)
		}
		w.stopPing()
		if w.pingTick() != nil || w.stopWS != nil {
			t.Errorf("setPing(%v): pings still running after stopPing", tt.sec)
		}

		w.heard()
		if w.silent() || w.deadIn() <= tt.want-time.Second {
			t.Errorf("setPing(%v): just heard, but silent (dead in %v)", tt.sec, w.deadIn())
		}
		w.last.Store(int64(time.Since(w.base) - tt.want - time.Second))
		if !w.silent() {
			t.Errorf("setPing(%v): silent for longer than %v, not silent", tt.sec, tt.want)
		}
	}
}

// TestWireLostReasonPing: a failed ping is kept for lostReason until a good one.
func TestWireLostReasonPing(t *testing.T) {
	w := &wire{}
	if got, _ := w.lostReason(nil); got != "connection lost" {
		t.Fatalf("no ping failed: %q", got)
	}
	w.failedPing.Store(&pingFailure{&errWrite{err: context.DeadlineExceeded, timedOut: true}})
	if got, want := first(w.lostReason(nil)), "connection lost (a ping could not be sent: write timed out)"; got != want {
		t.Fatalf("after a failed ping: %q, want %q", got, want)
	}
	w.failedPing.Store(nil)
	if w.lastPingErr() != nil {
		t.Fatal("a good ping did not clear the failed one")
	}
}

// TestWireOnlyWriter: every request and notification in the package is
// written through the wire, so every write gets writeCtx (BACKLOG "One wire
// layer for Session and Bare").
func TestWireOnlyWriter(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	direct := regexp.MustCompile(`\.conn\.(Start|Notify|Call)\(|\bws\.(Write|Writer|Ping)\(`)
	for _, f := range files {
		if f == "wire.go" || strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if direct.MatchString(line) {
				t.Errorf("%s:%d writes past the wire: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// TestWireDeadCheck: when the dead timer fires, the connection is dead
// only if nothing came within the limit and nothing came since the timer
// was armed. A frame read while the loop was busy past the limit keeps it
// for a whole limit from now, as the loop did before the wire layer.
func TestWireDeadCheck(t *testing.T) {
	const limit = 20 * time.Second
	base := time.Now()
	t0 := base.Add(1000 * time.Second)
	for _, tt := range []struct {
		name             string
		last, armed, now time.Time
		wantWait         time.Duration
		wantDead         bool
	}{
		{"silent since armed", t0, t0, t0.Add(limit), 0, true},
		{"frame since, within the limit", t0.Add(5 * time.Second), t0, t0.Add(limit), 5 * time.Second, false},
		{"busy loop: frame since armed, limit passed", t0.Add(18 * time.Second), t0, t0.Add(50 * time.Second), limit, false},
		{"busy loop: last frame before armed", t0.Add(-time.Second), t0, t0.Add(50 * time.Second), 0, true},
	} {
		w := &wire{base: base}
		w.limit.Store(int64(limit))
		w.last.Store(int64(tt.last.Sub(base)))
		wait, dead := w.deadCheck(tt.armed, tt.now)
		if wait != tt.wantWait || dead != tt.wantDead {
			t.Errorf("%s: deadCheck = %v, %v; want %v, %v", tt.name, wait, dead, tt.wantWait, tt.wantDead)
		}
	}
}

// TestWireSilenceMonotonic: the silence check runs on the monotonic clock,
// so a step of the wall clock (NTP on a Pi soon after boot) neither ends a
// healthy connection nor hides a dead one (found by the code review).
func TestWireSilenceMonotonic(t *testing.T) {
	w := &wire{base: time.Now()}
	w.heard()
	if s := w.lastHeard().String(); !strings.Contains(s, "m=") {
		t.Fatalf("lastHeard %s has no monotonic reading", s)
	}
}

type nopHandler struct{}

func (nopHandler) Notification(proto.Frame) {}
func (nopHandler) ConnError(*proto.Error)   {}

// TestWireOpenIsHeard: a wire counts as heard from when it opens, so the
// silence check never starts from "never heard" (found by the code review).
func TestWireOpenIsHeard(t *testing.T) {
	w := &wire{}
	w.open(context.Background(), nil, nil, nopHandler{}, nil)
	w.setPing(5)
	defer w.stopPing()
	if w.lastHeard().IsZero() || w.silent() {
		t.Fatalf("just opened, but lastHeard %v, silent %v", w.lastHeard(), w.silent())
	}
}
