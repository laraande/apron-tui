package client

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// wantRelayBytes is written out, so that a changed constant fails the test.
const wantRelayBytes = 64 << 20

// bigApplied is a MessageApplied whose record takes 7 MiB, so that it counts
// as 14 MiB: its raw JSON times two (docs/DESIGN.md §4.6).
func bigApplied(i int) MessageApplied {
	raw := jsontext.Value(`"` + strings.Repeat("x", 7<<20-2) + `"`)
	return MessageApplied{Message: proto.Message{MessageID: strconv.Itoa(i)}, Raw: raw}
}

// Relay stops taking events once 64 MiB of them wait, and passes all of them
// on, in order, once its user takes them again.
func TestRelayByteBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const events = 9
		in, gate := make(chan Event), make(chan struct{})
		var got []string
		done := make(chan struct{})
		go func() {
			defer close(done)
			Relay(t.Context(), in, func(e Event) {
				<-gate
				got = append(got, e.(MessageApplied).Message.MessageID)
			})
		}()
		taken := 0
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			for i := range events {
				in <- bigApplied(i)
				taken++
			}
			close(in)
		}()
		synctest.Wait()
		// One waits in send and is not counted. Of the rest, the fifth
		// reaches the bound: 5 x 14 MiB.
		if want := 1 + 5; taken != want {
			t.Errorf("%d events taken, %d MiB held, want %d events: none once %d MiB wait", taken, (taken-1)*14, want, wantRelayBytes>>20)
		}
		close(gate)
		<-sent
		<-done
		if want := []string{"0", "1", "2", "3", "4", "5", "6", "7", "8"}; !slices.Equal(got, want) {
			t.Errorf("sent %q, want %q", got, want)
		}
	})
}

// The session keeps no events of its own while nobody takes them: what waits
// is in Relay, where its bytes count.
func TestSessionHoldsNoEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const events = 9
		s, err := New(Config{Address: "wss://x.example/ws"})
		if err != nil {
			t.Fatal(err)
		}
		emitted := 0
		go func() {
			for i := range events {
				s.emit(t.Context(), bigApplied(i))
				emitted++
			}
		}()
		synctest.Wait()
		if emitted != 0 {
			t.Errorf("the session went on past %d events nobody took, %d MiB", emitted, emitted*14)
		}
		for i := range events {
			if id := (<-s.Events()).(MessageApplied).Message.MessageID; id != strconv.Itoa(i) {
				t.Errorf("event %d is %q", i, id)
			}
		}
	})
}

// relay holds a session's events while the shell does not take them (an
// editor has the terminal, slice M2.2h2), up to relayCap, and passes them
// on in order once it does; past relayCap the session waits.
func TestRelayHoldsEvents(t *testing.T) {
	defer func(n int) { relayCap = n }(relayCap)
	relayCap = 3
	in := make(chan Event)
	gate := make(chan struct{})
	var got []Event
	done := make(chan struct{})
	go func() {
		defer close(done)
		Relay(t.Context(), in, func(ev Event) { <-gate; got = append(got, ev) })
	}()
	// One event waits in send, relayCap in the queue: all taken at once.
	for i := range relayCap + 1 {
		select {
		case in <- Unread{RoomID: strconv.Itoa(i)}:
		case <-time.After(5 * time.Second):
			t.Fatalf("event %d not taken while the shell is busy", i)
		}
	}
	select {
	case in <- Unread{RoomID: "over"}:
		t.Fatal("taken past relayCap")
	case <-time.After(50 * time.Millisecond):
	}
	close(gate) // the shell takes events again
	in <- Unread{RoomID: "over"}
	close(in)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not return after in closed")
	}
	var ids []string
	for _, ev := range got {
		ids = append(ids, ev.(Unread).RoomID)
	}
	if want := []string{"0", "1", "2", "3", "over"}; !slices.Equal(ids, want) {
		t.Errorf("sent %q, want %q", ids, want)
	}
}

// relay returns when its context ends, with events still held.
func TestRelayStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	in := make(chan Event, 1)
	in <- Unread{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		Relay(ctx, in, func(Event) { <-ctx.Done() })
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not return")
	}
}

// While the shell does not take events, a room's views are coalesced: a
// RoomView is the whole room, so only the latest of each room is held,
// after the events that came before it (the spec review). Ten thousand
// views of a busy room, past relayCap, hold one and never fill the queue.
func TestRelayCoalescesViews(t *testing.T) {
	in := make(chan Event)
	gate := make(chan struct{})
	var got []Event
	done := make(chan struct{})
	go func() {
		defer close(done)
		Relay(t.Context(), in, func(ev Event) { <-gate; got = append(got, ev) })
	}()
	in <- Unread{RoomID: "first"} // waits in send
	for i := range 10000 {
		in <- RoomView{RoomID: "a", You: strconv.Itoa(i)}
		if i%10 == 0 {
			in <- MessageApplied{}
		}
		if i == 5000 {
			in <- RoomView{RoomID: "b", You: "b"}
		}
	}
	close(gate)
	close(in)
	<-done
	var views []string
	applied := 0
	for _, ev := range got[1:] {
		switch ev := ev.(type) {
		case RoomView:
			views = append(views, ev.RoomID+ev.You)
		case MessageApplied:
			applied++
		}
	}
	if want := []string{"bb", "a9999"}; !slices.Equal(views, want) {
		t.Errorf("views %q, want %q", views, want)
	}
	if applied != 1000 {
		t.Errorf("%d other events, want 1000", applied)
	}
	if _, last := got[len(got)-2].(MessageApplied); !last {
		t.Error("the order changed: the last MessageApplied is not just before the last view")
	}
}

// Quotes tells every named message anew, so only the latest is held: a
// message that is edited again and again beside many quoted ones reaches
// neither bound while the shell takes nothing. The held one still counts,
// and what counted for those it replaced is given back.
func TestRelayCoalescesQuotes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := startGatedRelay(t)
		r.in <- Unread{RoomID: "sending"} // waits in send
		quotes := func(i int) Quotes {
			return Quotes{Messages: []QuotedMessage{{Name: strconv.Itoa(i), Msg: store.Message{Raw: make([]byte, 1<<20)}}}}
		}
		for i := range 200 { // 200 MiB in all
			taken := r.offer(quotes(i))
			if !taken() {
				t.Fatalf("event %d was not taken", i)
			}
			if i == 100 {
				r.in <- MessageApplied{RoomTitle: "between"}
			}
		}
		for range 63 { // with the quotes held: the byte bound
			r.in <- MessageApplied{Raw: make([]byte, 1<<19)}
		}
		over := r.offer(Unread{RoomID: "over"})
		if over() {
			t.Error("the held quotes count for nothing")
		}
		close(r.release)
		if !over() {
			t.Error("not taken once the others are sent")
		}
		close(r.in)
		<-r.done
		var last []string
		for _, e := range r.got {
			if q, ok := e.(Quotes); ok {
				last = append(last, q.Messages[0].Name)
			}
		}
		if !slices.Equal(last, []string{"199"}) {
			t.Errorf("quotes sent: %v", last)
		}
	})
}
