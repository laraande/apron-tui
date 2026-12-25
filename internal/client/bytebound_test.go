package client

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Byte bounds of the live records that wait (docs/DESIGN.md §4.6, §6.3):
// the recovery buffers of a session together, and its frame queue. The
// values are written out here, so that a changed constant fails a test.
const (
	wantBufferBytes = 64 << 20
	wantQueueBytes  = 32 << 20
	sevenMiB        = 7 << 20
)

// bulky is a live message of a little over n bytes.
func bulky(lg int, room string, n int) string {
	id := strconv.Itoa(lg)
	return `{"message_id":"` + id + `","log_id":"` + id + `","room_id":"` + room + `","from":{"user_id":"u"},"body":{"text":"` + strings.Repeat("x", n) + `"}}`
}

// bufferedBytes is the raw size of what every room's buffer holds.
func bufferedBytes(h *harness) int {
	n := 0
	synctest.Wait()
	onLoop(h, func(*loop) {
		for _, t := range h.s.st.tracks {
			if t.rec != nil {
				for _, b := range t.rec.buf {
					n += len(b.raw)
				}
			}
		}
	})
	return n
}

// Live records past the byte bound drop the buffer and restart the
// recovery as the count limit does (V-P-4): from the unchanged C, up to
// the greatest dropped record.
func TestRecoveryBufferBytesRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		for lg := 121; lg <= 129; lg++ {
			c.Notify("message", bulky(lg, "a", sevenMiB))
		}
		noRequest(t, c, "history") // 63 MiB: under the bound
		c.Notify("message", bulky(130, "a", sevenMiB))
		if n := bufferedBytes(h); n > wantBufferBytes {
			t.Fatalf("%d bytes buffered, want at most %d", n, wantBufferBytes)
		}
		again := c.Take("history", `{"room_id":"a","after":"101","before":"130"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 100 || phaseOf(h, "a") != PhaseRecovering {
			t.Fatalf("C %d, phase %v", tip.Hi, phaseOf(h, "a"))
		}
		c.Reply(again.ID, page("101", "130", false, "130", "1", m("130", "130", "a")))
		if tip := tipOf(t, h, "a"); tip.Hi != 130 || phaseOf(h, "a") != PhaseLive {
			t.Errorf("C %d, phase %v, want 130 live", tip.Hi, phaseOf(h, "a"))
		}
	})
}

// The bound is one for all the rooms of a session, and the room that
// holds the most gives way: a room with less keeps its buffer, also when
// its own record passed the bound.
func TestRecoveryBufferBytesAcrossRooms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1"), roomRec("b", "10", "1")), nil)
		c.Take("history", `{"room_id":"a","before":"10"}`)
		hb := c.Take("history", `{"room_id":"b","before":"10"}`)
		for lg := 11; lg <= 20; lg++ { // a: 42 MiB, then b: 28 MiB
			room := "a"
			if lg > 16 {
				room = "b"
			}
			c.Notify("message", bulky(lg, room, sevenMiB))
		}
		if n := bufferedBytes(h); n > wantBufferBytes {
			t.Fatalf("%d bytes buffered in all, want at most %d", n, wantBufferBytes)
		}
		c.Take("history", `{"room_id":"a","before":"16"}`)
		noRequest(t, c, "history") // b did not restart
		c.Reply(hb.ID, page("", "", false, "10", "1"))
		if tip := tipOf(t, h, "b"); tip.Hi != 20 || phaseOf(h, "b") != PhaseLive {
			t.Errorf("b: C %d, phase %v, want 20 live", tip.Hi, phaseOf(h, "b"))
		}
	})
}

// The reader waits, reading no more, while the frames queued for a busy
// loop pass the byte bound; none is lost, and their order stays.
func TestFrameQueueByteBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		busy, free := make(chan struct{}), make(chan struct{})
		var msgs chan any
		h.s.cmds <- func(l *loop) {
			msgs = l.msgs
			close(busy)
			<-free
		}
		<-busy
		const frames = 9
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			for i := range frames {
				c.Notify("message", bulky(101+i, "a", sevenMiB))
			}
		}()
		synctest.Wait()
		if n := len(msgs) * sevenMiB; n > wantQueueBytes {
			t.Errorf("%d bytes queued, want at most %d", n, wantQueueBytes)
		}
		close(free)
		<-sent
		var want []string
		for i := range frames {
			id := strconv.Itoa(101 + i)
			want = append(want, id+"@"+id)
		}
		if got := applied(h); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("applied %v, want %v", got, want)
		}
	})
}

// sized is a live message whose raw record is exactly size bytes.
func sized(lg int, room string, size int) string {
	return bulky(lg, room, size-len(bulky(lg, room, 0)))
}

// bulkyReaction is a live reactions record of a little over n bytes.
func bulkyReaction(lg int, room string, n int) string {
	id := strconv.Itoa(lg)
	return `{"log_id":"` + id + `","message_id":"1","room_id":"` + room + `","reactions":[{"from":{"user_id":"u"},"emojis":["` + strings.Repeat("x", n) + `"]}]}`
}

// send7 sends messages of a little over 7 MiB to room at log_ids from..to.
func send7(c *fakeserver.Conn, room string, from, to int) {
	for lg := from; lg <= to; lg++ {
		c.Notify("message", bulky(lg, room, sevenMiB))
	}
}

// checkCounted checks that the bytes counted are the bytes the buffers hold.
func checkCounted(t *testing.T, h *harness) {
	t.Helper()
	held := bufferedBytes(h)
	onLoop(h, func(*loop) {
		if n := h.s.st.buffered; n != held {
			t.Errorf("%d bytes counted, %d held", n, held)
		}
	})
}

// F1: the buffers take exactly BufferBytesMax and no more, and reactions
// records count as messages do.
func TestRecoveryBufferBytesBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101"}`)
		for lg := 121; lg <= 124; lg++ {
			c.Notify("message", sized(lg, "a", 8<<20))
		}
		for lg := 125; lg <= 127; lg++ {
			c.Notify("reactions", bulkyReaction(lg, "a", 8<<20-200))
		}
		synctest.Wait()
		c.Notify("message", sized(128, "a", wantBufferBytes-bufferedBytes(h)))
		noRequest(t, c, "history") // 64 MiB exactly
		if n := bufferedBytes(h); n != wantBufferBytes {
			t.Fatalf("%d bytes buffered", n)
		}
		c.Notify("reactions", bulkyReaction(129, "a", 1))
		c.Take("history", `{"room_id":"a","after":"101","before":"129"}`)
		checkCounted(t, h)
	})
}

// F2: of two buffers that hold the same, the lower room id gives way, also
// when a third room's record passed the bound.
func TestRecoveryBufferBytesTie(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "10", "1"), roomRec("b", "10", "1"), roomRec("c", "10", "1")), nil)
		for range 3 {
			c.Take("history", "")
		}
		for i := range 4 { // b first, so that arrival does not decide
			c.Notify("message", sized(11+i, "b", 8<<20))
		}
		for i := range 4 {
			c.Notify("message", sized(15+i, "a", 8<<20))
		}
		noRequest(t, c, "history")
		c.Notify("message", m("19", "19", "c"))
		c.Take("history", `{"room_id":"a","before":"18"}`)
		noRequest(t, c, "history")
		checkCounted(t, h)
	})
}

// F3, N65: a room waiting for a slot drops its buffer and asks once, when a
// slot is free, up to its dropped records.
func TestRecoveryBufferBytesPending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		var rooms []string
		for i := range Slots + 1 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		var held []fakeserver.Frame
		for range Slots {
			held = append(held, c.Take("history", ""))
		}
		send7(c, "r4", 11, 20)
		noRequest(t, c, "history")
		if n := bufferedBytes(h); n != 0 {
			t.Fatalf("%d bytes buffered", n)
		}
		c.Reply(held[0].ID, page("", "", false, "10", "1"))
		c.Take("history", `{"room_id":"r4","before":"20"}`)
		noRequest(t, c, "history")
		checkCounted(t, h)
	})
}

// F3, N65: a room in a short retry_after wait asks again after the wait,
// with a new id.
func TestRecoveryBufferBytesDuringWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		first := c.Take("history", `{"room_id":"a","after":"101","before":"120"}`)
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":3}}}`)
		send7(c, "a", 121, 130)
		noRequest(t, c, "history")
		checkCounted(t, h)
		time.Sleep(3 * time.Second)
		again := c.Take("history", `{"room_id":"a","after":"101","before":"130"}`)
		if again.ID == first.ID {
			t.Errorf("the restart reused id %s", again.ID)
		}
		noRequest(t, c, "history")
	})
}

// F3, N65: a room whose wait is over but has no slot, and a restarted room
// that waits for one again (the watched room took its slot), ask once.
func TestRecoveryBufferBytesQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		var rooms []string
		for i := range Slots + 2 {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		first := c.Take("history", `{"room_id":"r0"}`)
		var held []fakeserver.Frame
		for range Slots - 1 {
			held = append(held, c.Take("history", ""))
		}
		c.Send(`{"id":"` + first.ID + `","error":{"code":-32002,"message":"slow down","data":{"retry_after":1}}}`)
		r4 := c.Take("history", `{"room_id":"r4"}`)
		time.Sleep(time.Second)
		send7(c, "r0", 11, 20) // the wait is over: r0 waits for a slot
		noRequest(t, c, "history")
		c.Reply(held[0].ID, page("", "", false, "10", "1"))
		again := c.Take("history", `{"room_id":"r0","before":"20"}`)
		if again.ID == first.ID {
			t.Errorf("the restart reused id %s", again.ID)
		}
		noRequest(t, c, "history")
		// r5 is watched: it takes the slot r0 gives back.
		h.s.Watch("r5")
		synctest.Wait()
		send7(c, "r0", 21, 30)
		c.Take("history", `{"room_id":"r5"}`)
		noRequest(t, c, "history")
		send7(c, "r0", 31, 40) // overflows again, while queued
		noRequest(t, c, "history")
		c.Reply(r4.ID, page("", "", false, "10", "1"))
		c.Take("history", `{"room_id":"r0","before":"40"}`)
		c.Reply(held[1].ID, page("", "", false, "10", "1"))
		noRequest(t, c, "history")
		checkCounted(t, h)
	})
}

// F3, N65: a room joined while the server's wait holds it drops its buffer,
// and its recovery, when the wait ends, asks up to the dropped records.
func TestRecoveryBufferBytesHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := readTo100(t, nil)
		h.s.ReadRoom("r")
		waitReply(c, c.Take("history", `{"room_id":"r"}`).ID, 3)
		synctest.Wait()
		joinR(c, "120")
		send7(c, "r", 121, 130)
		noRequest(t, c, "history")
		if n := bufferedBytes(h); n != 0 {
			t.Fatalf("%d bytes buffered", n)
		}
		checkCounted(t, h)
		time.Sleep(3 * time.Second)
		c.Take("history", `{"room_id":"r","after":"101","before":"130"}`)
		noRequest(t, c, "history")
	})
}

// F3, N63: a room without a position that starts at its head pages from its
// least dropped record after an overflow by bytes.
func TestRecoveryBufferBytesAtHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(cfg *Config) { cfg.Start = StartAtHead })
		c := srv.Accept()
		var rooms []string
		for i := range Slots {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
		}
		connect(t, c, listing(rooms...), nil)
		noRequest(t, c, "history")
		c.Close()
		c = srv.Accept()
		rooms = rooms[:0]
		for i := range Slots {
			rooms = append(rooms, roomRec(fmt.Sprint("r", i), "20", "1"))
		}
		connect(t, c, listing(append(rooms, roomRec("r4", "10", "1"))...), nil)
		var held []fakeserver.Frame
		for range Slots {
			held = append(held, c.Take("history", ""))
		}
		send7(c, "r4", 11, 20)
		noRequest(t, c, "history")
		checkCounted(t, h)
		c.Reply(held[0].ID, page("", "", false, "20", "1"))
		c.Take("history", `{"room_id":"r4","after":"11","before":"20"}`)
	})
}

// F3: overflows by count and by bytes add up; the fourth fails the room,
// applies its buffer and keeps C, with no request on its own. A room record
// frame starts a recovery that counts from none.
func TestRecoveryBufferBytesFourthFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		c.Take("history", `{"room_id":"a","after":"101"}`)
		flood(h, c, "a", 121, 121+BufferMax)
		lg := 122 + BufferMax
		c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(lg-1)+`"}`)
		for range MaxRestarts - 1 {
			send7(c, "a", lg, lg+9)
			lg += 10
			c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(lg-1)+`"}`)
		}
		send7(c, "a", lg, lg+9)
		top := lg + 9
		rr := waitFor[RoomRecovery](h)
		if rr.Phase != PhaseFailed || rr.Reason != OverflowReason {
			t.Fatalf("event %+v", rr)
		}
		if tip := tipOf(t, h, "a"); tip.Hi != 100 {
			t.Errorf("C %d, want 100", tip.Hi)
		}
		noRequest(t, c, "history")
		checkCounted(t, h)
		if n := bufferedBytes(h); n != 0 {
			t.Errorf("%d bytes buffered", n)
		}
		onLoop(h, func(l *loop) {
			if _, ok := l.store.Message(store.LogID(top)); !ok {
				t.Errorf("message %d of the last buffer is not applied", top)
			}
		})
		c.Notify("room_update", `{"updated":[`+roomRec("a", strconv.Itoa(top), "1")+`]}`)
		c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(top)+`"}`)
		send7(c, "a", top+1, top+10)
		c.Take("history", `{"room_id":"a","after":"101","before":"`+strconv.Itoa(top+10)+`"}`)
	})
}

// F4: however a buffer ends, its bytes stop counting, and the next record
// is judged by what the buffers hold.
func TestRecoveryBufferBytesReleased(t *testing.T) {
	const two = `{"apron":11,"auth":["guest"],"capabilities":["history"]}`
	rooms := listing(roomRec("a", "120", "1"), roomRec("b", "120", "1"))
	for _, tc := range []struct {
		name string
		// end ends a's buffer, and returns the connection b buffers on.
		end func(t *testing.T, srv *fakeserver.Server, h *harness, c *fakeserver.Conn, ha, hb fakeserver.Frame) *fakeserver.Conn
		// gone: nothing buffers afterwards (no rooms).
		gone bool
	}{
		{name: "completed", end: func(_ *testing.T, _ *fakeserver.Server, _ *harness, c *fakeserver.Conn, ha, _ fakeserver.Frame) *fakeserver.Conn {
			c.Reply(ha.ID, page("", "", false, "120", "1"))
			return c
		}},
		{name: "failed", end: func(_ *testing.T, _ *fakeserver.Server, _ *harness, c *fakeserver.Conn, ha, _ fakeserver.Frame) *fakeserver.Conn {
			c.ReplyError(ha.ID, -32603, "no")
			return c
		}},
		{name: "left", end: func(_ *testing.T, _ *fakeserver.Server, _ *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
			return c
		}},
		{name: "closed", end: func(t *testing.T, srv *fakeserver.Server, _ *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			connect(t, c, rooms, nil)
			c.Take("history", `{"room_id":"a"}`)
			c.Take("history", `{"room_id":"b"}`)
			return c
		}},
		{name: "auth written after the records", end: func(t *testing.T, srv *fakeserver.Server, h *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			// a buffers before auth goes out: its grant comes to the loop
			// behind the frames queued with the server frame.
			c.Close()
			c = srv.Accept()
			synctest.Wait()
			_, msgs, free := holdLoop(h)
			c.SendServer(histServer)
			send7(c, "a", 130, 133)
			synctest.Wait()
			if len(msgs) != 5 {
				t.Fatalf("%d queued, want the server frame and 4 records", len(msgs))
			}
			free()
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
			c.Reply(c.Take("room_list", "").ID, rooms)
			c.Take("history", `{"room_id":"a"}`)
			c.Take("history", `{"room_id":"b"}`)
			return c
		}},
		{name: "held by a long wait at the listing", end: func(t *testing.T, srv *fakeserver.Server, h *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			c.Close()
			c = srv.Accept()
			c.SendServer(histServer)
			c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
			rl := c.Take("room_list", "")
			send7(c, "a", 130, 138)
			if n := bufferedBytes(h); n < 9*sevenMiB {
				t.Fatalf("%d bytes buffered before the listing", n)
			}
			// The wait is set by hand: no order of frames is known that
			// holds a room which buffers already.
			onLoop(h, func(l *loop) { l.armDelay("a", l.st.tracks["a"], time.Minute) })
			c.Reply(rl.ID, rooms)
			c.Take("history", `{"room_id":"b"}`)
			if p := phaseOf(h, "a"); p != PhaseFailed {
				t.Fatalf("a: phase %v, want failed", p)
			}
			return c
		}},
		{name: "identity change", end: func(_ *testing.T, _ *fakeserver.Server, _ *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			c.Reply(c.Take("room_list", "").ID, rooms)
			return c
		}},
		{name: "identity change without rooms", gone: true, end: func(_ *testing.T, _ *fakeserver.Server, _ *harness, c *fakeserver.Conn, _, _ fakeserver.Frame) *fakeserver.Conn {
			c.SendServer(two)
			c.Notify("user", `{"you":{"user_id":"bob"}}`)
			return c
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				connect(t, c, rooms, nil)
				ha := c.Take("history", `{"room_id":"a"}`)
				hb := c.Take("history", `{"room_id":"b"}`)
				send7(c, "a", 121, 129) // 63 MiB
				checkCounted(t, h)
				c = tc.end(t, srv, h, c, ha, hb)
				checkCounted(t, h)
				if n := bufferedBytes(h); n != 0 {
					t.Fatalf("%d bytes buffered", n)
				}
				if tc.gone {
					return
				}
				send7(c, "b", 131, 139)
				synctest.Wait()
				if n := bufferedBytes(h); n < 9*sevenMiB {
					t.Errorf("%d bytes buffered: b overflowed early", n)
				}
			})
		})
	}
}

// F4: a record under the bound visits no room to be judged, however many
// rooms there are.
func TestRecoveryBufferBytesNoWalk(t *testing.T) {
	for _, n := range []int{1, 50} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv := fakeserver.StartMem(t)
				h := start(t, srv, nil)
				c := srv.Accept()
				var rooms []string
				for i := range n {
					rooms = append(rooms, roomRec(fmt.Sprint("r", i), "10", "1"))
				}
				connect(t, c, listing(rooms...), nil)
				for i := range 20 {
					c.Notify("message", m(strconv.Itoa(11+i), strconv.Itoa(11+i), "r0"))
				}
				synctest.Wait()
				onLoop(h, func(*loop) {
					if w := h.s.st.bufferWalk; w != 0 {
						t.Errorf("%d rooms visited for 20 records", w)
					}
				})
			})
		})
	}
}

// F2, N66: a move into a buffering room that passes the bound applies to the
// room it left first, whose C reaches it.
func TestRecoveryBufferBytesMove(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, nil)
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), roomRec("b", "100", "1")), nil)
		c.Reply(c.Take("history", `{"room_id":"a"}`).ID, page("", "", false, "100", "1"))
		c.Take("history", `{"room_id":"b"}`)
		send7(c, "b", 101, 109)
		c.Notify("message", `{"message_id":"50","log_id":"110","room_id":"b","prev_room_id":"a","from":{"user_id":"u"},"body":{"text":"`+strings.Repeat("x", sevenMiB)+`"}}`)
		c.Take("history", `{"room_id":"b","before":"110"}`)
		if tip := tipOf(t, h, "a"); tip.Hi != 110 {
			t.Errorf("a: C %d, want 110", tip.Hi)
		}
		if got := applied(h); len(got) != 1 || got[0] != "50@110" {
			t.Errorf("applied %v", got)
		}
		checkCounted(t, h)
	})
}

// holdLoop keeps the loop in a command until the returned func is called,
// and returns the queue it holds.
func holdLoop(h *harness) (q *queueBytes, msgs chan any, free func()) {
	busy, release := make(chan struct{}), make(chan struct{})
	h.s.cmds <- func(l *loop) {
		q, msgs = l.queued, l.msgs
		close(busy)
		<-release
	}
	<-busy
	return q, msgs, func() { close(release) }
}

func heldBytes(q *queueBytes) int {
	synctest.Wait()
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.held
}

// appliedAndNotices is applied, with "notice:<length>" for each Notice, in
// the order of the events.
func appliedAndNotices(h *harness) []string {
	var out []string
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			switch e := e.(type) {
			case MessageApplied:
				out = append(out, e.Message.MessageID+"@"+e.Message.LogID)
			case Notice:
				out = append(out, fmt.Sprint("notice:", len(e.Text)))
			}
		default:
			return out
		}
	}
}

// F5: notifications, replies and errors together stay under the bound, and
// all of them reach the loop, in order: the reply ends the recovery, so the
// error behind it shows between the buffered records and the live ones.
func TestFrameQueueMixed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		c = reconnectAt120(t, srv, c)
		hr := c.Take("history", `{"room_id":"a"}`)
		q, _, free := holdLoop(h)
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			send7(c, "a", 121, 122)
			c.Reply(hr.ID, page("101", "120", false, "120", "1", bulky(110, "a", sevenMiB)))
			c.Send(`{"error":{"code":-32000,"message":"` + strings.Repeat("e", sevenMiB) + `"}}`)
			send7(c, "a", 123, 126)
		}()
		if n := heldBytes(q); n > wantQueueBytes || n < 4*sevenMiB {
			t.Errorf("%d bytes queued", n)
		}
		free()
		<-sent
		want := fmt.Sprintf("110@110 121@121 122@122 notice:%d 123@123 124@124 125@125 126@126", sevenMiB)
		if got := strings.Join(appliedAndNotices(h), " "); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
		if n := heldBytes(q); n != 0 {
			t.Errorf("%d bytes still counted", n)
		}
	})
}

// F6: every kept part of a frame counts: a large method, id, error message
// or error data.
func TestFrameQueueCountsEveryPart(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	for _, tc := range []struct{ name, frame string }{
		{"method", `{"method":"` + big + `","params":{}}`},
		{"id", `{"id":"` + big + `","method":"x","params":{}}`},
		{"params", `{"method":"x","params":{"a":"` + big + `"}}`},
		{"error message", `{"error":{"code":1,"message":"` + big + `"}}`},
		{"error data", `{"error":{"code":1,"data":"` + big + `"}}`},
		{"reply result", `{"id":"HR","result":{"a":"` + big + `"}}`},
		{"reply error message", `{"id":"HR","error":{"code":1,"message":"` + big + `"}}`},
		{"reply error data", `{"id":"HR","error":{"code":1,"data":"` + big + `"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				srv, h, c := liveAt100(t, nil)
				c = reconnectAt120(t, srv, c)
				hr := c.Take("history", `{"room_id":"a"}`)
				q, _, free := holdLoop(h)
				c.Send(strings.Replace(tc.frame, "HR", hr.ID, 1))
				if n := heldBytes(q); n < len(big) {
					t.Errorf("%d bytes counted, want %d or more", n, len(big))
				}
				free()
				if n := heldBytes(q); n != 0 {
					t.Errorf("%d bytes still counted", n)
				}
			})
		})
	}
}

// F7: while the reader waits for bytes, a timer's message still gets a
// place.
func TestFrameQueueOwnMessagesDoNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		busy, free := make(chan struct{}), make(chan struct{})
		var msgs chan any
		h.s.cmds <- func(l *loop) {
			msgs = l.msgs
			l.after(time.Second, "none")
			close(busy)
			<-free
		}
		<-busy
		go send7(c, "a", 101, 109)
		synctest.Wait()
		waiting := len(msgs)
		time.Sleep(time.Second)
		synctest.Wait()
		if len(msgs) != waiting+1 {
			t.Errorf("%d queued after %d: the timer's message waits", len(msgs), waiting)
		}
		close(free)
		if got := len(applied(h)); got != 9 {
			t.Errorf("applied %d", got)
		}
	})
}

// F8: a wait for bytes ends with the context, and nothing is queued.
func TestFrameQueueWaitEndsWithContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		q := newQueueBytes()
		ch := make(chan any, 4)
		hd := handler{ch: ch, done: ctx.Done(), queued: q}
		n := proto.Frame{Params: []byte(strings.Repeat("x", wantQueueBytes))}
		hd.Notification(n)
		returned := false
		go func() {
			hd.Notification(n)
			returned = true
		}()
		synctest.Wait()
		if returned {
			t.Fatal("did not wait")
		}
		cancel()
		synctest.Wait()
		if !returned || len(ch) != 1 {
			t.Errorf("returned %v, %d queued", returned, len(ch))
		}
	})
}

// F8: stopping a session whose reader waits for bytes returns, and leaves no
// goroutine (synctest fails the test on one).
func TestFrameQueueStopWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveAt100(t, nil)
		_, _, free := holdLoop(h)
		go send7(c, "a", 101, 105)
		synctest.Wait()
		h.cancel()
		free()
		h.runEnded()
	})
}

// F9: a frame waits for its bytes, then for a place; its bytes count while
// it waits for the place. A small frame that fits waits for a place only.
func TestFrameQueuePlacesAndBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newQueueBytes()
		ch := make(chan any, 256)
		hd := handler{ch: ch, done: t.Context().Done(), queued: q}
		small := proto.Frame{Params: []byte("{}")}
		for i := range 256 {
			if i%2 == 0 {
				hd.Notification(small)
			} else {
				hd.post(timeoutMsg{"none"})
			}
		}
		done := 0
		next := func(f proto.Frame) {
			go func() {
				hd.Notification(f)
				done++
			}()
			synctest.Wait()
		}
		take := func() {
			q.give(frameSize(<-ch))
			synctest.Wait()
		}
		next(small)
		if done != 0 || heldBytes(q) != 129*2 {
			t.Fatalf("done %d, %d counted", done, heldBytes(q))
		}
		take()
		if done != 1 {
			t.Fatalf("a small frame did not go in")
		}
		// One past the bound waits for bytes, then for a place.
		next(proto.Frame{Params: []byte(strings.Repeat("x", wantQueueBytes-100))})
		if done != 1 || heldBytes(q) >= wantQueueBytes-100 {
			t.Fatalf("done %d, %d counted", done, heldBytes(q))
		}
		for heldBytes(q) < wantQueueBytes-100 {
			// The session's own message takes each place before the bytes
			// come free.
			m := <-ch
			hd.post(timeoutMsg{"none"})
			q.give(frameSize(m))
		}
		if len(ch) != cap(ch) || done != 1 {
			t.Fatalf("done %d, %d queued: want its bytes counted and no place", done, len(ch))
		}
		take()
		if done != 2 {
			t.Fatalf("the large frame did not go in")
		}
	})
}

// F9: each connection starts with no bytes counted.
func TestFrameQueuePerConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, h, c := liveAt100(t, nil)
		old, _, free := holdLoop(h)
		go send7(c, "a", 101, 109)
		synctest.Wait()
		free()
		applied(h)
		c.Close()
		c = srv.Accept()
		connect(t, c, listing(roomRec("a", "120", "1")), nil)
		synctest.Wait()
		onLoop(h, func(l *loop) {
			if l.queued == old || l.queued.held != 0 {
				t.Errorf("the next connection counts %d bytes", l.queued.held)
			}
		})
	})
}
