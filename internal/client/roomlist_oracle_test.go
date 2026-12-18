package client

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
)

// roomOracle checks RoomList against the rooms the UI kept from the
// other events before RoomList (internal/ui/rooms.go's rules, without
// what only draws them): each RoomList must equal those rooms once the
// event after it has applied, since a RoomList comes just before the
// event that changed the rooms. The harness runs it over every event of
// every session it starts.
type roomOracle struct {
	rooms                  map[string]*RoomRow
	listed, live, hasRooms bool
	pending                *RoomList
	n                      int // the events seen, for the report
	// ended reports that the session's context is done: from then on
	// emit may drop any event, so nothing more is checked.
	ended func() bool

	mu       sync.Mutex
	problems []string
}

func (o *roomOracle) forget() {
	for _, r := range o.rooms {
		r.Ready, r.Changed = r.Failed, false
	}
}

func (o *roomOracle) untrackAll() {
	for _, r := range o.rooms {
		r.Tracked = false
	}
}

func (o *roomOracle) add(c Room) {
	if o.rooms == nil {
		o.rooms = map[string]*RoomRow{}
	}
	o.rooms[c.ID] = &RoomRow{Room: c}
}

// apply is the UI's step of each event that changed its rooms.
func (o *roomOracle) apply(e Event) {
	switch ev := e.(type) {
	case StateChanged:
		o.live = ev.State == Live
		switch ev.State {
		case Live:
			if !o.listed {
				o.untrackAll()
			}
		case Listing:
		case SignedOut:
			o.listed = false
			o.rooms = nil
		default:
			o.listed = false
		}
	case ServerChanged:
		o.hasRooms = ev.Server.HasCapability("rooms")
		if !ev.Server.HasCapability("history") {
			o.untrackAll()
		}
	case SignedIn:
		if ev.Previous != "" && ev.Previous != ev.You.UserID {
			o.forget()
		}
	case IdentityChanged:
		if !ev.SameAccount {
			o.forget()
		}
	case RoomsListed:
		if ev.Partial {
			for _, c := range ev.Joined {
				if o.rooms[c.ID] == nil {
					o.add(c)
				}
			}
			return
		}
		old := o.rooms
		o.rooms, o.listed = map[string]*RoomRow{}, true
		for _, c := range ev.Joined {
			r := &RoomRow{Room: c}
			if p := old[c.ID]; p != nil {
				r.Ready, r.Failed, r.Changed = p.Ready, p.Failed, p.Changed
			}
			o.rooms[c.ID] = r
		}
	case RoomsUpdated:
		for _, c := range slices.Concat(ev.Joined, ev.Updated) {
			p := o.rooms[c.ID]
			if p == nil && !slices.Contains(ev.Joined, c) {
				continue
			}
			r := &RoomRow{Room: c}
			if p != nil {
				r.Ready, r.Failed, r.Changed = p.Ready, p.Failed, p.Changed
			}
			if o.rooms == nil {
				o.rooms = map[string]*RoomRow{}
			}
			o.rooms[c.ID] = r
		}
		for _, id := range ev.Left {
			delete(o.rooms, id)
		}
	case RoomRecovered:
		if r := o.rooms[ev.RoomID]; r != nil {
			r.Failed, r.Ready = false, true
		}
	case RoomRecovery:
		if r := o.rooms[ev.RoomID]; r != nil && ev.Phase == PhaseFailed {
			r.Failed, r.Ready = true, true
		}
	case MessageApplied:
		id := ev.Message.RoomID
		learns := !o.hasRooms || (o.live && !o.listed)
		if learns && ev.Change != ChangeNotice && proto.ValidOpaqueID(id) && o.rooms[id] == nil {
			o.add(Room{ID: id, Title: ev.RoomTitle})
		}
	case ThreadChanged:
		if r := o.rooms[ev.RoomID]; r != nil {
			r.Changed = ev.Changed
		}
	}
}

// see takes the session's next event.
func (o *roomOracle) see(e Event) {
	o.n++
	if rl, ok := e.(RoomList); ok {
		o.check()
		o.pending = &rl
		return
	}
	o.apply(e)
	o.check()
}

// check compares the pending RoomList, if any, with the rooms now.
func (o *roomOracle) check() {
	if o.pending == nil {
		return
	}
	got := *o.pending
	o.pending = nil
	if o.ended() {
		return
	}
	want := RoomList{Listed: o.listed}
	for _, r := range o.rooms {
		want.Rooms = append(want.Rooms, *r)
	}
	slices.SortFunc(want.Rooms, func(a, b RoomRow) int { return strings.Compare(a.ID, b.ID) })
	if !sameRoomList(got, want) {
		o.mu.Lock()
		o.problems = append(o.problems, fmt.Sprintf("event %d: RoomList\n got %s\nwant %s", o.n, showRooms(got), showRooms(want)))
		o.mu.Unlock()
	}
}

func showRooms(rl RoomList) string {
	var b strings.Builder
	fmt.Fprintf(&b, "listed=%v", rl.Listed)
	for _, r := range rl.Rooms {
		fmt.Fprintf(&b, " [%s %q parent=%q private=%v tracked=%v ready=%v failed=%v changed=%v",
			r.ID, r.Title, r.Parent, r.Private, r.Tracked, r.Ready, r.Failed, r.Changed)
		if r.People != nil {
			fmt.Fprintf(&b, " people=%+v", *r.People)
		}
		b.WriteString("]")
	}
	return b.String()
}

// watchRooms runs a roomOracle over the events that go through the
// returned function, until done is called, and reports what it found
// when the test ends. ctx is the session's; cancel ends it, so that its
// events end.
func watchRooms(t testing.TB, ctx context.Context, cancel func()) (see func(Event), done func()) {
	o := &roomOracle{ended: func() bool { return ctx.Err() != nil }}
	fin := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() {
		cancel()
		select {
		case <-fin:
		case <-time.After(5 * time.Second):
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		for _, p := range o.problems {
			t.Errorf("roomOracle: %s", p)
		}
	})
	return o.see, func() {
		once.Do(func() {
			// A RoomList always comes before an event; one left without
			// it lost that event to the end of the session (emit drops
			// events once its context is done), so it is not checked.
			close(fin)
		})
	}
}
