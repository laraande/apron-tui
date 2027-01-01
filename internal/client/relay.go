package client

import (
	"context"
	"reflect"
	"slices"
	"time"
)

// relayCap is how many of a session's events wait while its user does not
// take them: the UI while an editor run from the Preferences
// (tea.ExecProcess, slice M2.2h2) holds the program's loop, and p.Send
// with it, or tail while its output is paused. With the events held here,
// the session goes on reading its connection and answering pings
// meanwhile. Past relayCap the session waits, as it does past
// relayBytesMax: memory stays bounded. A variable for tests.
var relayCap = 4096

// relayBytesMax is the byte bound beside relayCap (docs/DESIGN.md §4.6):
// Relay takes no more events while those it holds take this much or more.
// The event that reaches it is taken, since its size is known only then.
// Not counted: the part of that event past the bound, the one in send, and
// the one the session waits with.
const relayBytesMax = 64 << 20

// sizeOf is eventSize; tests count the calls.
var sizeOf = eventSize

// Relay passes in's events to send, in order, holding up to relayCap of
// them and relayBytesMax of server data while send blocks. A RoomView is a
// whole room, and the UI uses only the latest of a room: a new one
// replaces the one held for its room and goes last, so at most one view
// per room is held, and a busy room fills neither the queue nor memory. So
// does a Quotes, which tells every named message and author anew: one is
// held. A MemberList is whole too: one is held.
// It returns once in is closed and every event is sent, or when ctx ends,
// dropping what it holds. A Session holds no events itself, so its user
// reads it through Relay.
func Relay(ctx context.Context, in <-chan Event, send func(Event)) {
	out := make(chan Event)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ev := range out {
			send(ev)
		}
	}()
	defer func() { close(out); <-done }()
	// held is an event that waits, with its size, worked out once.
	type held struct {
		ev   Event
		size int
	}
	var q []held
	bytes := 0 // the sizes in q
	for in != nil || len(q) > 0 {
		var recv <-chan Event
		if len(q) < relayCap && bytes < relayBytesMax {
			recv = in
		}
		var next chan Event
		var head Event
		if len(q) > 0 {
			next, head = out, q[0].ev
		}
		select {
		case ev, ok := <-recv:
			if !ok {
				in = nil
				continue
			}
			q = slices.DeleteFunc(q, func(h held) bool {
				if !replaces(ev, h.ev) {
					return false
				}
				bytes -= h.size
				return true
			})
			n := sizeOf(ev)
			bytes += n
			q = append(q, held{ev, n})
		case next <- head:
			bytes -= q[0].size
			q[0] = held{}
			q = q[1:]
		case <-ctx.Done():
			return
		}
	}
}

// replaces reports whether ev says all that old, an earlier event, does.
func replaces(ev, old Event) bool {
	switch ev := ev.(type) {
	case RoomView:
		v, ok := old.(RoomView)
		return ok && v.RoomID == ev.RoomID
	case Quotes:
		_, ok := old.(Quotes)
		return ok
	case MemberList:
		_, ok := old.(MemberList)
		return ok
	}
	return false
}

// eventSize is what an event counts for in Relay: the server data it holds.
func eventSize(e Event) int {
	switch e := e.(type) {
	case MessageApplied:
		// The store's rule for a record, its raw JSON times two
		// (docs/DESIGN.md §4.6), or the raw JSON and the decoded message
		// when that is more: a list of many small entries takes far more
		// decoded than as JSON.
		raw := len(e.Raw)
		return raw + max(raw, dataSize(reflect.ValueOf(e.Message))) + len(e.RoomTitle)
	case RoomView:
		// At most one per room is held, and its messages are the store's
		// own, which has its budget.
		return 0
	}
	return dataSize(reflect.ValueOf(e))
}

// dataSize is the length of each string and raw JSON value in v, at any
// depth, plus the size of the entries of its lists and maps, and of what
// each of its pointers leads to: a message's nested replies take memory
// even when each is empty. Strings and structs that the session holds too
// count in full. The unused capacity of a list does not count; for a
// decoded one it is up to about half of what the list counts. Nor does
// the own size of a value in an interface, always an error: one in a
// StateChanged, and in an OutboxChanged one for each write of a file that
// ended (UploadEnd.Err) and each entry whose file was refused
// (Failure.Limit): at most one for each file of the user's own posts, and
// one for each post. A time.Time counts for nothing: its Location is the
// program's.
func dataSize(v reflect.Value) int {
	n := 0
	switch v.Kind() {
	case reflect.String:
		return v.Len()
	case reflect.Pointer:
		if !v.IsNil() {
			return int(v.Type().Elem().Size()) + dataSize(v.Elem())
		}
	case reflect.Interface:
		if !v.IsNil() {
			return dataSize(v.Elem())
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			return 0
		}
		for i := range v.NumField() {
			n += dataSize(v.Field(i))
		}
	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice {
			n = v.Len() * int(v.Type().Elem().Size())
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return n // raw bytes, such as a jsontext.Value
		}
		for i := range v.Len() {
			n += dataSize(v.Index(i))
		}
	case reflect.Map:
		n = v.Len() * int(v.Type().Key().Size()+v.Type().Elem().Size())
		for it := v.MapRange(); it.Next(); {
			n += dataSize(it.Key()) + dataSize(it.Value())
		}
	}
	return n
}
