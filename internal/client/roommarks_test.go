package client

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Rooms that catch up change only their marks: the whole list is not sent
// again for each (fix-sidebar-row-marks F3). With n rooms it was n lists
// of n rows.
func TestRoomMarksNoListPerRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const n = 20
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		var recs []string
		for i := range n {
			recs = append(recs, roomRec(fmt.Sprintf("r%02d", i), "100", "1"))
		}
		connect(t, c, listing(recs...), nil)
		h.waitState(Live)
		var evs []Event
		for range n {
			hr := c.Take("history", "")
			c.Reply(hr.ID, page("", "", false, "100", "1"))
		}
		evs = collect(h)
		if got := len(eventsOf[RoomRecovered](evs)); got != n {
			t.Fatalf("%d rooms recovered, want %d", got, n)
		}
		if got := len(eventsOf[RoomList](evs)); got != 0 {
			t.Errorf("%d room lists for %d recoveries, want none", got, n)
		}
	})
}

// A step that changes no row and not Listed builds no RoomList
// (fix-sidebar-row-marks F4). Each step runs on rows it could change, set
// so that it doesn't.
func TestRoomListSameMarksStayClean(t *testing.T) {
	for _, tc := range []struct {
		name string
		step func(sb *sidebar)
	}{
		{"recovered again", func(sb *sidebar) { sb.recovered("ok") }},
		{"failed again", func(sb *sidebar) { sb.recoveryFailed("bad") }},
		{"thread mark again", func(sb *sidebar) { sb.threadChanged("news", true) }},
		{"thread without a mark", func(sb *sidebar) { sb.threadChanged("direct", false) }},
		{"live, listed", func(sb *sidebar) { sb.state(Live) }},
		{"listing again", func(sb *sidebar) { sb.state(Listing) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sb sidebar
			sb.listing([]Room{{ID: "ok", Tracked: true}, {ID: "bad", Tracked: true}, {ID: "news"}, {ID: "direct"}}, false)
			sb.recovered("ok")
			sb.recoveryFailed("bad")
			sb.threadChanged("news", true)
			checkClean(t, &sb, tc.step)
		})
	}
	// The same records again, as a listing or a room_update brings them,
	// and as resendPeople does for each page with memberships: People is
	// made anew each time.
	recs := func() []Room {
		return []Room{
			{ID: "ok", Title: "Ok", Tracked: true},
			{ID: "priv", Private: true, Tracked: true, People: &People{Known: true, Others: []Person{{"ken", "Ken"}}}},
		}
	}
	for _, tc := range []struct {
		name string
		step func(sb *sidebar)
	}{
		{"same listing", func(sb *sidebar) { sb.listing(recs(), false) }},
		{"same rooms joined", func(sb *sidebar) { sb.update(recs(), nil, nil) }},
		{"same records updated", func(sb *sidebar) { sb.update(nil, recs(), nil) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sb sidebar
			sb.listing(recs(), false)
			sb.recovered("ok")
			sb.recoveryFailed("priv")
			sb.threadChanged("ok", true)
			checkClean(t, &sb, tc.step)
		})
	}
	direct := func() *sidebar {
		sb := &sidebar{}
		sb.listing([]Room{{ID: "a"}, {ID: "b"}}, false)
		return sb
	}
	t.Run("no history, all direct", func(t *testing.T) {
		checkClean(t, direct(), func(sb *sidebar) { sb.server(&proto.Server{Capabilities: []string{"rooms"}}) })
	})
	t.Run("another account, no marks", func(t *testing.T) {
		checkClean(t, direct(), (*sidebar).newAccount)
	})
	t.Run("connecting, not listed", func(t *testing.T) {
		sb := direct()
		sb.state(Backoff)
		checkClean(t, sb, func(sb *sidebar) { sb.state(Connecting) })
	})
}

// checkClean checks that step leaves nothing to send: sent is set to what
// would differ, so a list that is built is sent.
func checkClean(t *testing.T, sb *sidebar, step func(*sidebar)) {
	t.Helper()
	sent(sb)
	step(sb)
	if sb.dirty || len(sb.marked) != 0 {
		t.Errorf("left to send: dirty %v, marked %v", sb.dirty, sb.marked)
	}
	sb.sent = RoomList{Listed: !sb.listed}
	if got := sent(sb); len(got) != 0 {
		t.Errorf("a list was built: %v", rowsOf(got[0]))
	}
}

// sentAll is every event sb sends now.
func sentAll(sb *sidebar) []Event {
	var out []Event
	sb.send(func(e Event) { out = append(out, e) })
	return out
}

// onlyMarks is the marks of evs, which must be one RoomMarks.
func onlyMarks(t *testing.T, evs []Event) []string {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("sent %+v, want one RoomMarks", evs)
	}
	rm, ok := evs[0].(RoomMarks)
	if !ok {
		t.Fatalf("sent %+v, want a RoomMarks", evs[0])
	}
	return marksOf(rm)
}

func threeRows() *sidebar {
	sb := &sidebar{}
	sb.listing([]Room{{ID: "c"}, {ID: "b", Tracked: true}, {ID: "a", Tracked: true}}, false)
	sentAll(sb)
	return sb
}

// A change of marks alone sends the rows that changed, sorted, and nothing
// else (fix-sidebar-row-marks F3).
func TestRoomMarksOnlyChangedRows(t *testing.T) {
	sb := threeRows()
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"recovered", func() { sb.recovered("a") }, []string{"a:r"}},
		{"failed", func() { sb.recoveryFailed("b") }, []string{"b:rf"}},
		{"thread mark", func() { sb.threadChanged("c", true) }, []string{"c:c"}},
		{"two at once", func() { sb.threadChanged("c", false); sb.recovered("b") }, []string{"b:r", "c:"}},
		{"another account", sb.newAccount, []string{"a:", "b:"}},
		{"listing again", func() {
			sb.listing([]Room{{ID: "a", Tracked: true}, {ID: "b", Tracked: true}, {ID: "c"}}, false)
			sb.recovered("a")
		}, []string{"a:r"}},
	} {
		step.do()
		if got := onlyMarks(t, sentAll(sb)); !slices.Equal(got, step.want) {
			t.Errorf("%s: %v, want %v", step.name, got, step.want)
		}
	}
}

// A row that comes again with other marks alone sends just those: here the
// room is held back (N13) meanwhile. One that comes with other people, or
// a listing that leaves a room out, sends the list (F3).
func TestRoomMarksRowComesAgain(t *testing.T) {
	sb := threeRows()
	held := ""
	sb.held = func(id string) bool { return id == held }
	held = "a"
	sb.update(nil, []Room{{ID: "a", Tracked: true}, {ID: "b", Tracked: true}}, nil)
	if got := onlyMarks(t, sentAll(sb)); !slices.Equal(got, []string{"a:rf"}) {
		t.Errorf("held: %v", got)
	}
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"people", func() { sb.update(nil, []Room{{ID: "c", People: &People{More: 1}}}, nil) }, []string{"a:trf", "b:t", "c:"}},
		{"a room gone", func() { sb.listing([]Room{{ID: "a", Tracked: true}, {ID: "b", Tracked: true}}, false) }, []string{"a:trf", "b:t"}},
	} {
		step.do()
		evs := sentAll(sb)
		if len(evs) != 1 {
			t.Fatalf("%s: sent %+v", step.name, evs)
		}
		if rl, ok := evs[0].(RoomList); !ok || !slices.Equal(rowsOf(rl), step.want) {
			t.Errorf("%s: sent %+v", step.name, evs[0])
		}
	}
}

// A row that changed and changed back between two sends, with a mark that
// stays, sends the mark alone (F3).
func TestRoomMarksRowSetBack(t *testing.T) {
	sb := threeRows()
	sb.update(nil, []Room{{ID: "c", Title: "C"}}, nil)
	sb.update(nil, []Room{{ID: "c"}}, nil)
	sb.recovered("a")
	if got := onlyMarks(t, sentAll(sb)); !slices.Equal(got, []string{"a:r"}) {
		t.Errorf("sent %v", got)
	}
}

// Marks with a row that came go in one RoomList, with no RoomMarks (F3).
func TestRoomMarksWithANewRowOneList(t *testing.T) {
	sb := threeRows()
	sb.recovered("a")
	sb.update([]Room{{ID: "d"}}, nil, nil)
	sb.threadChanged("d", true)
	evs := sentAll(sb)
	if len(evs) != 1 {
		t.Fatalf("sent %+v", evs)
	}
	rl, ok := evs[0].(RoomList)
	if !ok || !slices.Equal(rowsOf(rl), []string{"a:tr", "b:t", "c:", "d:c"}) {
		t.Errorf("sent %+v", evs[0])
	}
}

// Sending one mark looks at one row, however many there are (F4).
func TestRoomMarksSendVisitsMarkedRows(t *testing.T) {
	const n = 1000
	var sb sidebar
	sb.max = n
	var rooms []Room
	for i := range n {
		rooms = append(rooms, Room{ID: fmt.Sprintf("r%04d", i), Tracked: true})
	}
	sb.listing(rooms, false)
	sentAll(&sb)
	if sb.visited != n {
		t.Fatalf("a list visited %d rows", sb.visited)
	}
	sb.recovered("r0500")
	if got := onlyMarks(t, sentAll(&sb)); !slices.Equal(got, []string{"r0500:r"}) || sb.visited != 1 {
		t.Errorf("sent %v, visited %d rows", got, sb.visited)
	}
}

// A mark set and set back between two sends sends nothing (F4).
func TestRoomMarksSetBackSendsNothing(t *testing.T) {
	sb := threeRows()
	sb.threadChanged("c", true)
	sb.threadChanged("c", false)
	if evs := sentAll(sb); len(evs) != 0 {
		t.Errorf("sent %+v", evs)
	}
}

// A later mark does not write into the rows of a RoomList sent before (F6).
func TestRoomMarksLeaveSentListAlone(t *testing.T) {
	var sb sidebar
	sb.listing([]Room{{ID: "a", Tracked: true}}, false)
	first := sentAll(&sb)[0].(RoomList)
	sb.recovered("a")
	marks := sentAll(&sb)[0].(RoomMarks)
	sb.threadChanged("a", true)
	sentAll(&sb)
	if got := rowsOf(first); !slices.Equal(got, []string{"a:t"}) {
		t.Errorf("the list changed: %v", got)
	}
	if got := marksOf(marks); !slices.Equal(got, []string{"a:r"}) {
		t.Errorf("the marks changed: %v", got)
	}
}

// N62: a relisting refused as unsupported sends one RoomList with Listed false
// before Live, also when every row was direct already (F3).
func TestN62_RefusedRelistingAllDirectSendsList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		c.SendServer(roomsServer)
		a := c.Expect("auth")
		c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
		c.Reply(c.Take("room_list", "").ID, listing(roomRec("a", "100", "1")))
		h.waitState(Live)
		collect(h)
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":[]}`)
		c.SendServer(roomsServer)
		c.ReplyError(c.Take("room_list", "").ID, -32601, "no")
		evs := collect(h)
		live := slices.IndexFunc(evs, func(e Event) bool { sc, ok := e.(StateChanged); return ok && sc.State == Live })
		if live < 0 {
			t.Fatalf("not live: %+v", evs)
		}
		rls := eventsOf[RoomList](evs[:live])
		if len(rls) != 1 || rls[0].Listed || !slices.Equal(rowsOf(rls[0]), []string{"a:"}) {
			t.Errorf("lists before Live %+v", rls)
		}
	})
}

// N13: a close on an oversized frame with the request at the least limit sends
// the failed mark before its RoomRecovery (F3).
func TestN13_FailedMarkBeforeTooLargeReport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		onLoop(h, func(*loop) { h.s.st.setLimit("a", MinPageLimit) })
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", "")
		collect(h)
		c.Reply(hr.ID, page("101", "120", false, "120", "1", big("110")))
		c.ExpectClosed()
		evs := collect(h)
		failed := func(e Event) bool { rr, ok := e.(RoomRecovery); return ok && rr.Reason == TooLargeReason }
		if got := marksBefore(evs, failed); !slices.Equal(got, []string{"a:rf"}) {
			t.Errorf("before the failure: %v (%+v)", got, evs)
		}
	})
}
