package client

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// The read cursor the session sends (slice M3.8a2, docs/briefs/M3.8a2.md;
// §4.6).

const sendServer = `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history","activity","status"],"status":["dnd","invisible"]}`

// sent is the cursors written since the last call, as room:id, after the
// loop has run. Every frame holds room_id and a string read_message_id,
// and nothing else.
func (x *actSession) sent(t *testing.T) []string {
	t.Helper()
	synctest.Wait()
	var out []string
	for _, f := range x.c.Notifications(proto.MethodActivity) {
		var p map[string]any
		unmarshalT(t, f.Params, &p)
		room, _ := p["room_id"].(string)
		id, ok := p["read_message_id"].(string)
		if len(p) != 2 || !ok || room == "" {
			t.Errorf("activity params: %s", f.Params)
		}
		out = append(out, room+":"+id)
	}
	return out
}

func (x *actSession) wantSent(t *testing.T, want ...string) {
	t.Helper()
	if got := x.sent(t); !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}

// view is the UI's Read of room up to id.
func (x *actSession) view(t *testing.T, room string, id store.LogID) {
	t.Helper()
	unreads(x.h)
	x.h.read("ada", room, id)
	synctest.Wait()
}

// markRoomRead is /read in room.
func (x *actSession) markRoomRead(t *testing.T, room string) {
	t.Helper()
	unreads(x.h)
	x.h.mark(MarkAsk{Room: room})
	synctest.Wait()
}

func (x *actSession) markAll(t *testing.T) {
	t.Helper()
	unreads(x.h)
	x.h.mark(MarkAsk{All: true})
	synctest.Wait()
}

// post brings bob's message id in room.
func (x *actSession) post(id, room string) {
	x.c.Notify("message", from(id, room, "bob"))
	synctest.Wait()
}

// serverCursor is the server's cursor for ada.
func (x *actSession) serverCursor(room, id string) {
	cursor(x.c, room, id)
	synctest.Wait()
}

// tick lets d pass.
func tick(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

// status is a user notification that sets your chosen status.
func (x *actSession) status(v string) {
	x.c.Notify("user", `{"you":{"user_id":"ada","status":"`+v+`"}}`)
	synctest.Wait()
}

// ask is SetStatus, and returns the request.
func (x *actSession) ask(v string) string {
	x.h.s.SetStatus(v)
	synctest.Wait()
	return x.c.Take("me", "").ID
}

func (x *actSession) answerStatus(id, v string) {
	x.c.Reply(id, `{"you":{"user_id":"ada","status":"`+v+`"}}`)
	synctest.Wait()
}

// sendConnect plays a connection whose server frame is server, up to the
// listing's reply.
func sendConnect(t *testing.T, x *actSession, server, list string) {
	t.Helper()
	x.c.SendServer(server)
	a := x.c.Expect("auth")
	x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
	rl := x.c.Take("room_list", "")
	x.c.Reply(rl.ID, list)
	synctest.Wait()
}

// sendStart is a session that saves, with the saved cursors reads, against
// server; no history is answered.
func sendStart(t *testing.T, reads map[string]store.LogID, server, list string, mut ...func(*Config)) actSession {
	t.Helper()
	x := actSession{saved: &memSaved{reads: map[string]map[string]store.LogID{"ada": reads}}, log: &lockedBuf{}}
	x.srv = fakeserver.StartMem(t)
	x.h = start(t, x.srv, func(c *Config) {
		tokenSaved(x.saved, x.log)(c)
		for _, f := range mut {
			f(c)
		}
	})
	x.c = x.srv.Accept()
	sendConnect(t, &x, server, list)
	return x
}

// sendLive is sendStart with room a recovered: messages 80, 100 and 120 of
// bob, all read (R 120, assumed: nothing is sent for it).
func sendLive(t *testing.T, server string) actSession {
	t.Helper()
	x := sendStart(t, nil, server, listing(roomRec("a", "120", "1")))
	pageA120(x.c)
	unreads(x.h)
	return x
}

// drop loses the connection; again connects, and answers no history.
func (x *actSession) drop(t *testing.T) {
	t.Helper()
	x.c.Close()
	synctest.Wait()
}

func (x *actSession) again(t *testing.T, server, list string) {
	t.Helper()
	x.c = x.srv.Accept()
	sendConnect(t, x, server, list)
}

// emptyHistory answers each history request waiting with an empty last
// page, so that the room completes with what it holds.
func (x *actSession) emptyHistory(t *testing.T, head string) {
	t.Helper()
	for {
		synctest.Wait()
		hr, ok := x.c.TryTake("history", "")
		if !ok {
			return
		}
		x.c.Reply(hr.ID, `{"more":false,"latest_log_id":"`+head+`","history_log_id":"1"}`)
	}
}

// failA reconnects, and fails room a's recovery.
func (x *actSession) failA(t *testing.T, head string) {
	t.Helper()
	x.drop(t)
	x.again(t, sendServer, listing(roomRec("a", head, "1")))
	hr := x.c.Take("history", `{"room_id":"a"}`)
	x.c.ReplyError(hr.ID, -32603, "db down")
	synctest.Wait()
}

func (x *actSession) retryA(t *testing.T, head string) {
	t.Helper()
	x.c.Notify("room_update", `{"updated":[`+roomRec("a", head, "1")+`]}`)
	x.emptyHistory(t, head)
}

// reasons are the cursor-not-sent lines' reasons, in order.
func (x *actSession) reasons(t *testing.T) []string {
	t.Helper()
	synctest.Wait()
	var out []string
	for _, l := range x.log.lines(t) {
		if l["msg"] == "cursor-not-sent" {
			out = append(out, l["reason"].(string))
		}
	}
	return out
}

func bubble(t *testing.T, name string, f func(t *testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, f) })
}

// C1: a read by viewing, /read, /read all and the menu's mark each send the
// cursor.
func TestCursorSent(t *testing.T) {
	bubble(t, "view", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
	})
	// The menu's mark is the same MarkRead as /read.
	bubble(t, "read", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:130")
	})
	bubble(t, "read all", func(t *testing.T) {
		x := sendStart(t, nil, sendServer, listing(roomRec("a", "120", "1"), roomRec("b", "300", "1")))
		pageA120(x.c)
		hr := x.c.Take("history", `{"room_id":"b"}`)
		x.c.Reply(hr.ID, page("300", "300", false, "300", "1", from("300", "b", "bob")))
		x.markAll(t)
		x.wantSent(t, "a:120", "b:300")
	})
}

// C2: a position the client assumed is not sent.
func TestCursorAssumedNotSent(t *testing.T) {
	bubble(t, "start with no saved cursor, a room not opened", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.wantSent(t)
	})
	bubble(t, "a direct room's watermark, and your own post", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T","latest_log_id":"200"}]}`)
		x.c.Notify("message", from("210", "t", "bob"))
		x.c.Notify("message", from("220", "a", "ada"))
		x.wantSent(t)
	})
	// N128 moves R to your own post; that is an assumption too.
	for name, server := range map[string]string{"an older saved cursor": "", "an older cursor of the server": "80"} {
		bubble(t, "your own post seen only in history, "+name, func(t *testing.T) {
			reads := map[string]store.LogID{"a": 80}
			if server != "" {
				reads = nil
			}
			x := sendStart(t, reads, sendServer, listing(roomRec("a", "120", "1")))
			if server != "" {
				x.serverCursor("a", server)
			}
			hr := x.c.Take("history", `{"room_id":"a"}`)
			x.c.Reply(hr.ID, page("80", "120", false, "120", "1", from("80", "a", "bob"), from("100", "a", "ada"), from("120", "a", "bob")))
			x.want(t, "a", 100, 1)
			tick(time.Minute)
			x.wantSent(t)
		})
	}
	bubble(t, "a room not joined", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		epoch := x.h.epoch("a")
		x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
		synctest.Wait()
		x.h.s.Read("ada", "a", 130, epoch)
		x.wantSent(t)
	})
}

// C3: the first read at once, the newest after a second; in all rooms at
// most 20 a second, the room in view first, then by room id (B2).
func TestCursorPace(t *testing.T) {
	bubble(t, "one room", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.post("140", "a")
		x.post("150", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.view(t, "a", 140)
		x.view(t, "a", 150)
		tick(cursorEvery - time.Millisecond)
		x.wantSent(t)
		tick(time.Millisecond)
		x.wantSent(t, "a:150")
		tick(time.Minute)
		x.wantSent(t)
		x.post("160", "a")
		x.view(t, "a", 160)
		x.wantSent(t, "a:160")
	})
	bubble(t, "many rooms", func(t *testing.T) {
		x := actDirect(t, 100)
		var rest []string
		for i := range 30 {
			room := "r" + strconv.Itoa(10+i)
			x.post(strconv.Itoa(1000+i), room)
			if room != "r35" {
				rest = append(rest, room+":"+strconv.Itoa(1000+i))
			}
		}
		x.h.s.Watch("r35")
		x.markAll(t)
		x.wantSent(t, append([]string{"r35:1025"}, rest[:cursorBurst-1]...)...)
		tick(cursorEvery - time.Millisecond)
		x.wantSent(t)
		tick(time.Millisecond)
		x.wantSent(t, rest[cursorBurst-1:]...)
	})
}

// B2: the room in view goes first; one with no unsent read adds nothing.
func TestCursorViewFirst(t *testing.T) {
	for view, want := range map[string]string{"": "a b c", "a": "a b c", "c": "c a b", "z": "a b c"} {
		if got := strings.Join(viewFirst([]string{"a", "b", "c"}, view), " "); got != want {
			t.Errorf("view %q: %s, want %s", view, got, want)
		}
	}
}

// C4: the capability and server.ext.settings.read_cursors (B3).
func TestCursorSettings(t *testing.T) {
	frame := func(caps, ext string) string {
		s := `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"` + caps + `]`
		if ext != "" {
			s += `,"ext":` + ext
		}
		return s + `}`
	}
	const act, both = `,"activity"`, `,"activity","ext:settings"`
	const off = `{"settings":{"read_cursors":false}}`
	for _, tc := range []struct {
		name, server string
		sends        bool
	}{
		{"no activity", frame("", ""), false},
		{"off", frame(both, off), false},
		{"off without ext:settings", frame(act, off), true},
		{"true", frame(both, `{"settings":{"read_cursors":true}}`), true},
		{"a string", frame(both, `{"settings":{"read_cursors":"false"}}`), true},
		{"settings not an object", frame(both, `{"settings":[false]}`), true},
		{"ext not an object", frame(both, `false`), true},
		{"missing", frame(both, `{}`), true},
	} {
		bubble(t, tc.name, func(t *testing.T) {
			x := sendLive(t, tc.server)
			x.post("130", "a")
			x.view(t, "a", 130)
			if tc.sends {
				x.wantSent(t, "a:130")
				return
			}
			x.wantSent(t)
			x.c.SendServer(frame(act, ""))
			x.wantSent(t, "a:130") // a later frame allows it
		})
	}
}

// B3: the settings are read once per server frame, not each turn a read
// waits: server.ext may be large.
func TestCursorSettingsReadOncePerFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		on := `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history","activity","ext:settings"]}`
		x := sendLive(t, on)
		x.post("130", "a")
		// Changed under the loop, with no frame: a turn that read ext would
		// hold the read.
		onLoop(x.h, func(l *loop) { l.server.Ext = []byte(`{"settings":{"read_cursors":false}}`) })
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
	})
}

// C5: invisible, shown or asked for (B4).
func TestCursorInvisible(t *testing.T) {
	read := func(t *testing.T, x *actSession, id string) {
		x.post(id, "a")
		n, _ := strconv.Atoi(id)
		x.view(t, "a", store.LogID(n))
	}
	bubble(t, "status", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.status("invisible")
		read(t, &x, "130")
		x.markRoomRead(t, "a")
		x.wantSent(t)
		read(t, &x, "140") // a newer read: it goes, once
		x.status("online")
		x.wantSent(t, "a:140")
		tick(time.Minute)
		x.wantSent(t)
	})
	bubble(t, "asked, refused", func(t *testing.T) {
		x := sendLive(t, sendServer)
		id := x.ask(StatusInvisible)
		read(t, &x, "130")
		x.wantSent(t)
		x.c.ReplyError(id, -32602, "no")
		x.wantSent(t, "a:130")
	})
	bubble(t, "asked, accepted, then online", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.answerStatus(x.ask(StatusInvisible), "invisible")
		read(t, &x, "130")
		x.wantSent(t)
		id := x.ask(StatusOnline)
		x.wantSent(t) // still invisible until the answer
		x.answerStatus(id, "online")
		x.wantSent(t, "a:130")
	})
	bubble(t, "not answered in time, then another", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.ask(StatusInvisible)
		read(t, &x, "130")
		tick(MuteTimeout + time.Second)
		x.wantSent(t)
		x.answerStatus(x.ask(StatusOnline), "online")
		x.wantSent(t, "a:130")
	})
	bubble(t, "answered late", func(t *testing.T) {
		x := sendLive(t, sendServer)
		id := x.ask(StatusInvisible)
		read(t, &x, "130")
		tick(MuteTimeout + time.Second)
		x.wantSent(t)
		x.answerStatus(id, "invisible")
		x.wantSent(t)
		x.status("dnd")
		x.wantSent(t, "a:130")
	})
	bubble(t, "a reply without a status", func(t *testing.T) {
		x := sendLive(t, sendServer)
		id := x.ask(StatusInvisible)
		read(t, &x, "130")
		x.c.Reply(id, `{"you":{"user_id":"ada"}}`)
		x.wantSent(t, "a:130") // the status held, none, decides
	})
	bubble(t, "the connection ends", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.ask(StatusInvisible)
		read(t, &x, "130")
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "130", "1")))
		x.wantSent(t, "a:130")
	})
}

// N185: while invisible no cursor is sent, /read included.
func TestN185_InvisibleSendsNoCursor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.status("invisible")
		x.post("130", "a")
		x.view(t, "a", 130)
		x.markRoomRead(t, "a")
		x.markAll(t)
		tick(time.Minute)
		x.wantSent(t)
		x.status("online")
		x.wantSent(t, "a:130")
	})
}

// C6: a room whose history failed to load (B5).
func TestN122_FailedReadSentOnRecovery(t *testing.T) {
	bubble(t, "a view is held until the recovery", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.failA(t, "150")
		x.view(t, "a", 130)
		x.wantSent(t)
		x.retryA(t, "150")
		x.wantSent(t, "a:130")
	})
	bubble(t, "read goes at once and takes the held one", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.failA(t, "150")
		x.view(t, "a", 130)
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:130")
		tick(time.Minute)
		x.retryA(t, "150")
		x.wantSent(t)
	})
	bubble(t, "history lost", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.failA(t, "150")
		x.c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["rooms","activity"]}`)
		x.view(t, "a", 130)
		tick(time.Minute)
		x.wantSent(t)
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:130")
	})
	bubble(t, "after a restart the saved cursor waits for the load", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		x.serverCursor("a", "80")
		x.wantSent(t)
		hr := x.c.Take("history", `{"room_id":"a"}`)
		x.c.ReplyError(hr.ID, -32603, "db down")
		x.wantSent(t)
		x.c.Notify("room_update", `{"updated":[`+roomRec("a", "120", "1")+`]}`)
		x.c.Take("history", `{"room_id":"a"}`)
		x.wantSent(t)
	})
	bubble(t, "after a restart the saved cursor goes at the load", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		x.serverCursor("a", "80")
		x.wantSent(t)
		pageA120(x.c)
		x.wantSent(t, "a:120")
	})
}

// C7: read offline, sent after the reconnect; sent before, sent again only
// where the server reports an older cursor (B6).
func TestCursorAfterReconnect(t *testing.T) {
	bubble(t, "offline", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		x.drop(t)
		x.h.read("ada", "a", 130)
		x.again(t, sendServer, listing(roomRec("a", "130", "1")))
		x.wantSent(t, "a:130")
		x.serverCursor("a", "100")
		tick(time.Minute)
		x.wantSent(t)
	})
	bubble(t, "offline, the server newer", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		x.drop(t)
		x.h.read("ada", "a", 130)
		synctest.Wait()
		x.c = x.srv.Accept()
		x.c.SendServer(sendServer)
		a := x.c.Expect("auth")
		x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
		rl := x.c.Take("room_list", "")
		cursor(x.c, "a", "140") // before Live
		x.c.Reply(rl.ID, listing(roomRec("a", "140", "1")))
		x.wantSent(t)
	})
	for _, tc := range []struct {
		name, cursor string
		want         []string
	}{
		{"an older cursor", "100", []string{"a:130"}},
		{"no cursor", "", nil},
		{"the cursor taken", "130", nil},
	} {
		bubble(t, "sent, "+tc.name, func(t *testing.T) {
			x := sendLive(t, sendServer)
			x.post("130", "a")
			x.view(t, "a", 130)
			x.wantSent(t, "a:130")
			x.drop(t)
			x.again(t, sendServer, listing(roomRec("a", "130", "1")))
			x.emptyHistory(t, "130")
			if tc.cursor != "" {
				x.serverCursor("a", tc.cursor)
			}
			tick(time.Minute)
			x.wantSent(t, tc.want...)
		})
	}
	bubble(t, "a failed write", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		epoch := x.h.epoch("a")
		onLoop(x.h, func(l *loop) {
			_ = l.conn.Close()
			x.h.s.st.applyRead(readKey{"ada", "a"}, readAsk{130, epoch})
			l.cursorStep()
		})
		x.again(t, sendServer, listing(roomRec("a", "130", "1")))
		x.wantSent(t, "a:130")
		if got := x.reasons(t); !slices.Contains(got, "write-failed") {
			t.Errorf("reasons %v", got)
		}
	})
}

// C8: after a restart the saved cursor is sent only where the server
// reports an older one; a quit does not wait (B6, B12).
func TestCursorAfterRestart(t *testing.T) {
	for _, tc := range []struct {
		name, cursor string
		want         []string
	}{
		{"older", "80", []string{"a:120"}},
		{"the same", "120", nil},
		{"newer", "200", nil},
		{"none", "", nil},
	} {
		bubble(t, tc.name, func(t *testing.T) {
			x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
			if tc.cursor != "" {
				x.serverCursor("a", tc.cursor)
			}
			pageA120(x.c)
			x.wantSent(t, tc.want...)
		})
	}
	bubble(t, "none, then a newer read", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		pageA120(x.c)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
	})
	bubble(t, "none, then /read", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		pageA120(x.c)
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:120")
	})
	bubble(t, "a quit, then the next session", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.post("140", "a")
		x.view(t, "a", 140) // waits for its second
		x.h.cancel()
		x.h.runEnded()
		x.wantSent(t)
		if got := x.reasons(t); !slices.Contains(got, "quit") {
			t.Errorf("reasons %v", got)
		}
		// The same saved positions: a next start, or a sign-in again.
		h := start(t, x.srv, tokenSaved(x.saved, x.log))
		x.h, x.c = h, x.srv.Accept()
		sendConnect(t, &x, sendServer, listing(roomRec("a", "140", "1")))
		x.serverCursor("a", "130")
		hr := x.c.Take("history", `{"room_id":"a"}`)
		x.c.Reply(hr.ID, page("80", "140", false, "140", "1", from("120", "a", "bob"), from("130", "a", "bob"), from("140", "a", "bob")))
		x.wantSent(t, "a:140")
	})
}

// C9: the orders of events of the brief's table that the other tests do not
// hold.
func TestCursorSendOrders(t *testing.T) {
	setup := func(t *testing.T) actSession {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.post("140", "a")
		return x
	}
	bubble(t, "a read and its echo", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 140)
		x.serverCursor("a", "140")
		tick(time.Minute)
		x.wantSent(t, "a:140")
	})
	bubble(t, "no echo", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 140)
		tick(time.Hour)
		x.wantSent(t, "a:140")
	})
	bubble(t, "an older cursor twice, and after each send", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		pageA120(x.c)
		for range 2 {
			x.serverCursor("a", "80")
		}
		tick(time.Minute)
		x.serverCursor("a", "80")
		tick(time.Minute)
		x.wantSent(t, "a:120")
	})
	bubble(t, "another client's older cursor after a send", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 140)
		x.wantSent(t, "a:140")
		tick(time.Minute)
		x.serverCursor("a", "130")
		x.wantSent(t)
	})
	bubble(t, "waiting for its second, then the log starts over", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 130)
		x.view(t, "a", 140)
		x.wantSent(t, "a:130")
		onLoop(x.h, func(*loop) { x.h.s.st.restartRead("a") })
		tick(time.Minute)
		x.wantSent(t)
	})
	bubble(t, "left and joined again, an older cursor", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 140)
		x.wantSent(t, "a:140")
		x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
		synctest.Wait()
		x.c.Notify("room_update", `{"joined":[`+roomRec("a", "140", "1")+`]}`)
		x.emptyHistory(t, "140")
		x.serverCursor("a", "100")
		tick(time.Minute)
		x.wantSent(t, "a:140")
	})
	bubble(t, "another account reads the same message", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 140)
		x.wantSent(t, "a:140")
		x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "140", "1")))
		x.emptyHistory(t, "140")
		unreads(x.h)
		x.h.read("eve", "a", 140)
		tick(time.Minute)
		x.wantSent(t, "a:140")
	})
	bubble(t, "a cursor sent, retry_after, a newer read", func(t *testing.T) {
		x := setup(t)
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		synctest.Wait()
		x.view(t, "a", 140)
		tick(29 * time.Second)
		x.wantSent(t)
		tick(time.Second)
		x.wantSent(t, "a:140")
	})
}

// C9: in any order of reads, cursors, reconnects and status changes, the
// ids sent for a room on one connection only grow, none is at or below the
// server's cursor known then, and each is a message read here or a cursor
// the server sent before.
func TestCursorSendProperty(t *testing.T) {
	for seed := range uint64(20) {
		bubble(t, strconv.FormatUint(seed, 10), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 1))
			x := sendLive(t, sendServer)
			ids := []int{80, 100, 120}
			newest := 120
			valid := map[string]bool{}
			var server, last int // the server's cursor; the last sent on this connection
			head := func() string { return strconv.Itoa(newest) }
			check := func(step string) {
				for _, s := range x.sent(t) {
					id, _ := strconv.Atoi(s[len("a:"):])
					if id <= last || id <= server || !valid[s] {
						t.Fatalf("%s: sent %s (last %d, server %d, valid %v)", step, s, last, server, valid[s])
					}
					last = id
				}
			}
			for i := range 60 {
				step := "step " + strconv.Itoa(i)
				switch r.IntN(7) {
				case 0:
					newest += 10
					ids = append(ids, newest)
					x.post(head(), "a")
				case 1:
					unreads(x.h)
					valid["a:"+head()] = true
					x.h.read("ada", "a", store.LogID(newest))
				case 2:
					valid["a:"+head()] = true
					x.markRoomRead(t, "a")
				case 3:
					c := ids[r.IntN(len(ids))]
					valid["a:"+strconv.Itoa(c)] = true
					check(step)
					server = c
					x.serverCursor("a", strconv.Itoa(c))
				case 4:
					check(step)
					x.drop(t)
					last = 0
					x.again(t, sendServer, listing(roomRec("a", head(), "1")))
					x.emptyHistory(t, head())
				case 5:
					x.status([]string{"invisible", "online"}[r.IntN(2)])
				case 6:
					tick(time.Duration(r.IntN(1500)) * time.Millisecond)
				}
				check(step)
			}
		})
	}
}

// C9, B7: the same for a thread not opened at the start, whose saved
// position, 205, names no message: that id apart, which goes at most once
// on a connection, the ids sent only grow. Once opened, what is newest is
// sent for it.
func TestCursorSendPropertyThread(t *testing.T) {
	const ghost = 205
	for seed := range uint64(40) {
		bubble(t, strconv.FormatUint(seed, 10), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 2))
			head := strconv.Itoa(ghost)
			list := listing(roomRec("a", "120", "1"), tRec(head))
			x := sendStart(t, map[string]store.LogID{"t": ghost}, sendServer, list)
			pageA120(x.c)
			ids := []int{50}
			newest, server, last, ghosts, opened := 0, 0, 0, 0, false
			check := func(step string) {
				for _, s := range x.sent(t) {
					if !strings.HasPrefix(s, "t:") {
						continue
					}
					id, _ := strconv.Atoi(s[len("t:"):])
					if id == ghost {
						if ghosts++; ghosts > 1 || server >= ghost {
							t.Fatalf("%s: sent %s, %d times (server %d)", step, s, ghosts, server)
						}
						continue
					}
					if id <= last || id <= server || !slices.Contains(ids, id) {
						t.Fatalf("%s: sent %s (last %d, server %d, held %v)", step, s, last, server, ids)
					}
					last = id
				}
			}
			for i := range 60 {
				step := "step " + strconv.Itoa(i)
				switch r.IntN(8) {
				case 0:
					if newest < 200 {
						newest = max(newest+10, 100)
						ids = append(ids, newest)
						x.post(strconv.Itoa(newest), "t")
					}
				case 1:
					if opened && newest > 0 {
						unreads(x.h)
						x.h.read("ada", "t", store.LogID(newest))
					}
				case 2:
					x.markAll(t)
				case 3:
					check(step)
					server = ids[r.IntN(len(ids))]
					x.serverCursor("t", strconv.Itoa(server))
				case 4:
					check(step)
					x.drop(t)
					last, ghosts = 0, 0
					x.again(t, sendServer, list)
					x.emptyHistory(t, head)
				case 5:
					x.status([]string{"invisible", "online"}[r.IntN(2)])
				case 6:
					tick(time.Duration(r.IntN(1500)) * time.Millisecond)
				case 7:
					opened = true
					x.h.s.Watch("t")
					x.emptyHistory(t, head)
				}
				check(step)
			}
			// At the end, read for real: the server is told.
			x.h.s.Watch("t")
			x.emptyHistory(t, head)
			x.status("online")
			newest = max(newest+1, 100)
			ids = append(ids, newest)
			x.post(strconv.Itoa(newest), "t")
			x.view(t, "t", store.LogID(newest))
			tick(2 * time.Second)
			check("end")
			if last != newest {
				t.Errorf("last sent %d, want %d", last, newest)
			}
		})
	}
}

// C10: /read and /read all with nothing unread send and save the newest
// message held, not an R past it (B8).
func TestCursorMarkNothingUnread(t *testing.T) {
	for name, all := range map[string]bool{"read": false, "read all": true} {
		bubble(t, name, func(t *testing.T) {
			x := sendStart(t, nil, sendServer, listing(roomRec("a", "125", "1")))
			pageA120(x.c)
			x.emptyHistory(t, "125")
			x.want(t, "a", 125, 0) // R is a head that is no message
			unreads(x.h)
			x.h.mark(MarkAsk{Room: "a", All: all})
			x.wantSent(t, "a:120")
			if got := x.savedRead("a"); got != 120 {
				t.Errorf("saved %d", got)
			}
			mk := waitFor[Marked](x.h)
			if len(mk.Rooms) != 0 || len(mk.Cleared) != 0 {
				t.Errorf("marked %+v, want nothing unread", mk)
			}
		})
	}
}

// C11: /read all sends nothing for a thread not opened that holds no
// message, and sends one that does (B8).
func TestCursorMarkAllThreads(t *testing.T) {
	saved := func(c *Config) {
		c.Saved.(*memSaved).cps = map[string]map[string]store.LogID{"ada": {"t": 100}}
	}
	bubble(t, "none held", func(t *testing.T) {
		x := sendStart(t, nil, sendServer, listing(roomRec("a", "120", "1"), tRec("200")), saved)
		pageA120(x.c)
		x.markAll(t)
		x.wantSent(t, "a:120")
	})
	bubble(t, "one held", func(t *testing.T) {
		x := sendStart(t, nil, sendServer, listing(roomRec("a", "120", "1"), tRec("200")), saved)
		pageA120(x.c)
		x.post("210", "t")
		x.markAll(t)
		x.wantSent(t, "a:120", "t:210")
	})
	// A thread holding only an older message, moved in or from before the
	// first Live, is sent up to it; what the mark covers is saved, so that
	// it opens as read, with no divider below.
	moved := `{"message_id":"50","log_id":"115","room_id":"t","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	open := func(t *testing.T, x *actSession) {
		t.Helper()
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.Reply(hr.ID, page("50", "200", false, "200", "1", moved, from("118", "t", "bob"), from("200", "t", "bob")))
		x.want(t, "t", 200, 0)
		if u := unreads(x.h)["t"]; u.Saved != 200 {
			t.Errorf("saved %d told, want 200", u.Saved)
		}
	}
	for _, echo := range []bool{false, true} {
		name := map[bool]string{false: "", true: ", echoed"}[echo]
		bubble(t, "an older one held, with an R"+name, func(t *testing.T) {
			x := sendStart(t, nil, sendServer, listing(roomRec("a", "120", "1"), tRec("200")), saved)
			hr := x.c.Take("history", `{"room_id":"a"}`)
			x.c.Reply(hr.ID, page("100", "120", false, "120", "1", from("100", "a", "bob"), moved))
			x.want(t, "t", 200, 0)
			for range 2 {
				x.markAll(t)
			}
			x.wantSent(t, "a:100", "t:50")
			if echo {
				x.serverCursor("t", "50")
			}
			open(t, &x)
		})
		bubble(t, "an older one held, with no R"+name, func(t *testing.T) {
			x := actSession{saved: &memSaved{}, log: &lockedBuf{}}
			x.srv = fakeserver.StartMem(t)
			x.h = start(t, x.srv, func(c *Config) { tokenSaved(x.saved, x.log)(c); saved(c) })
			x.c = x.srv.Accept()
			x.c.SendServer(sendServer)
			a := x.c.Expect("auth")
			x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
			rl := x.c.Take("room_list", "")
			x.c.Notify("message", moved) // before the first Live: starts no R
			x.c.Reply(rl.ID, listing(roomRec("a", "120", "1"), tRec("200")))
			pageA120(x.c)
			if _, _, ok := x.state("t"); ok {
				t.Fatal("t has an R")
			}
			x.markAll(t)
			x.wantSent(t, "a:120", "t:50")
			if echo {
				x.serverCursor("t", "50")
			}
			open(t, &x)
		})
	}
}

// markedThread is a session whose thread t, not opened, holds nothing or
// only the older message 50, with an R or not, and has news up to 200.
func markedThread(t *testing.T, before store.LogID, withR, held bool) actSession {
	t.Helper()
	const moved = `{"message_id":"50","log_id":"115","room_id":"t","prev_room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`
	x := actSession{saved: &memSaved{cps: map[string]map[string]store.LogID{"ada": {"t": 100}}}, log: &lockedBuf{}}
	if before > 0 {
		x.saved.reads = map[string]map[string]store.LogID{"ada": {"t": before}}
	}
	x.srv = fakeserver.StartMem(t)
	x.h = start(t, x.srv, tokenSaved(x.saved, x.log))
	x.c = x.srv.Accept()
	x.c.SendServer(sendServer)
	a := x.c.Expect("auth")
	x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
	rl := x.c.Take("room_list", "")
	if held && !withR {
		x.c.Notify("message", moved) // before the first Live: starts no R
	}
	x.c.Reply(rl.ID, listing(roomRec("a", "120", "1"), tRec("200")))
	pageA120(x.c)
	if withR {
		x.c.Notify("message", moved)
		if !held {
			x.c.Notify("message", `{"message_id":"50","log_id":"116","prev_log_id":"115","prev_room_id":"t","room_id":"a","from":{"user_id":"bob"},"body":{"text":"moved"}}`)
		}
	}
	synctest.Wait()
	onLoop(x.h, func(*loop) {
		st := x.h.s.st
		if (st.reads["t"] != nil) != withR || (st.store.Newest("t") > 0) != held {
			t.Fatalf("R %v, newest held %d", st.reads["t"], st.store.Newest("t"))
		}
	})
	return x
}

// openThread opens t, whose history is ids, all of bob.
func (x *actSession) openThread(t *testing.T, head string, ids ...string) {
	t.Helper()
	x.h.s.Watch("t")
	hr := x.c.Take("history", `{"room_id":"t"}`)
	var recs []string
	for _, id := range ids {
		recs = append(recs, from(id, "t", "bob"))
	}
	x.c.Reply(hr.ID, page(ids[0], head, false, head, "1", recs...))
}

// C11: a thread not opened and marked read opens as read after a restart;
// a message after the mark is unread. The position saved goes only after
// the restart, where the server is behind (B8).
func TestCursorMarkedThreadAfterRestart(t *testing.T) {
	for _, withR := range []bool{false, true} {
		for _, held := range []bool{false, true} {
			for _, before := range []store.LogID{0, 40} {
				for _, cursor := range []string{"", "50"} {
					for _, later := range []bool{false, true} {
						name := fmt.Sprintf("R %v, held %v, saved %d, server %q, later %v", withR, held, before, cursor, later)
						bubble(t, name, func(t *testing.T) {
							x := markedThread(t, before, withR, held)
							x.markAll(t)
							want := []string{"a:120"}
							if held {
								want = append(want, "t:50")
							}
							x.wantSent(t, want...)
							if got := x.savedRead("t"); got != 200 {
								t.Errorf("saved %d, want what the mark covers", got)
							}
							if cursor != "" {
								x.serverCursor("t", cursor)
								tick(time.Minute)
								x.wantSent(t)
							}
							x.h.cancel()
							x.h.runEnded()

							x.h = start(t, x.srv, tokenSaved(x.saved, x.log))
							x.c = x.srv.Accept()
							head, ids, n := "200", []string{"50", "150", "200"}, 0
							if later {
								head, ids, n = "210", append(ids, "210"), 1
							}
							sendConnect(t, &x, sendServer, listing(roomRec("a", "120", "1"), tRec(head)))
							want = nil
							if cursor != "" {
								x.serverCursor("t", cursor)
								want = []string{"t:200"}
							}
							pageA120(x.c)
							x.wantSent(t, want...)
							x.openThread(t, head, ids...)
							x.want(t, "t", 200, n)
						})
					}
				}
			}
		}
	}
}

// C11: in the same run the position a mark only covered is never sent: a
// server that reports an older cursor gets what was read here, or what was
// saved before the mark (B6, B8).
func TestCursorMarkedThreadServerBehind(t *testing.T) {
	for _, tc := range []struct {
		name         string
		before       store.LogID
		held         bool
		cursor, want string
	}{
		{"none held", 0, false, "30", ""},
		{"one held", 0, true, "30", "t:50"},
		{"one held, a newer one saved before", 150, true, "100", "t:150"},
		{"none held, one saved before", 150, false, "100", "t:150"},
	} {
		for _, withR := range []bool{false, true} {
			bubble(t, fmt.Sprintf("%s, R %v", tc.name, withR), func(t *testing.T) {
				x := markedThread(t, tc.before, withR, tc.held)
				for range 2 {
					x.markAll(t)
				}
				x.sent(t)
				x.drop(t)
				x.again(t, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
				x.emptyHistory(t, "120")
				x.serverCursor("t", tc.cursor)
				tick(time.Minute)
				var want []string
				if tc.want != "" {
					want = []string{tc.want}
				}
				x.wantSent(t, want...)
				// Read for real, it goes.
				x.openThread(t, "200", "50", "150", "200")
				x.want(t, "t", 200, 0)
				x.view(t, "t", 200)
				tick(time.Minute)
				x.wantSent(t, "t:200")
			})
		}
	}
}

// The position a mark covered counts as read once the server had it: you
// read up to it elsewhere (B6).
func TestCursorMarkedThreadReadElsewhere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := markedThread(t, 0, false, true)
		x.markAll(t)
		x.serverCursor("t", "200")
		x.wantSent(t, "a:120", "t:50")
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
		x.serverCursor("t", "100")
		x.wantSent(t, "t:200")
	})
}

// refusedThread is a session after a restart: a mark saved 200 of thread
// t, not opened, whose server's cursor is 50, so 200 was sent as it is.
func refusedThread(t *testing.T) actSession {
	t.Helper()
	x := sendStart(t, map[string]store.LogID{"t": 200}, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
	pageA120(x.c)
	x.serverCursor("t", "50")
	x.wantSent(t, "t:200")
	tick(2 * time.Second)
	return x
}

// watchT opens t; its history request waits for loadT.
func (x *actSession) watchT(t *testing.T) {
	t.Helper()
	x.h.s.Watch("t")
	synctest.Wait()
}

func (x *actSession) loadT(t *testing.T, ids ...string) {
	t.Helper()
	x.openThread(t, "200", ids...)
	synctest.Wait()
}

// C11, B7: a saved position that names no message (a reaction or a join),
// sent as it is while the thread is not opened, does not count as sent once
// the thread has loaded and its newest message lies below it.
func TestCursorSentNamesNoMessage(t *testing.T) {
	again := func(t *testing.T, x *actSession) {
		t.Helper()
		for range 3 {
			x.serverCursor("t", "50")
			tick(time.Minute)
		}
		x.wantSent(t) // no loop
	}
	bubble(t, "opened and read", func(t *testing.T) {
		x := refusedThread(t)
		x.loadT(t, "50", "150")
		x.wantSent(t)
		x.view(t, "t", 150)
		x.wantSent(t, "t:150")
		again(t, &x)
	})
	bubble(t, "opened and marked", func(t *testing.T) {
		x := refusedThread(t)
		x.loadT(t, "50", "150")
		x.markRoomRead(t, "t")
		x.wantSent(t, "t:150")
		again(t, &x)
	})
	bubble(t, "opened, the server reports the older one again", func(t *testing.T) {
		x := refusedThread(t)
		x.loadT(t, "50", "150")
		x.serverCursor("t", "50")
		x.wantSent(t, "t:150")
		again(t, &x)
		x.view(t, "t", 150)
		tick(time.Minute)
		x.wantSent(t)
	})
	bubble(t, "the server took it", func(t *testing.T) {
		x := refusedThread(t)
		x.serverCursor("t", "200")
		x.loadT(t, "50", "150")
		x.view(t, "t", 150)
		tick(time.Minute)
		x.wantSent(t)
		x.serverCursor("t", "50") // another client's, later
		tick(time.Minute)
		x.wantSent(t)
	})
	bubble(t, "it is a message", func(t *testing.T) {
		x := refusedThread(t)
		x.loadT(t, "50", "150", "200")
		x.view(t, "t", 200)
		x.markRoomRead(t, "t")
		tick(time.Minute)
		x.wantSent(t)
		again(t, &x)
	})
	// Read while the thread loads: from a message that came live.
	for name, real := range map[string]bool{"no message": false, "a message": true} {
		for how, read := range map[string]func(t *testing.T, x *actSession){
			"viewed": func(t *testing.T, x *actSession) { x.view(t, "t", 150) },
			"marked": func(t *testing.T, x *actSession) { x.markRoomRead(t, "t") },
		} {
			bubble(t, how+" while loading, it is "+name, func(t *testing.T) {
				x := refusedThread(t)
				x.post("150", "t")
				x.watchT(t)
				read(t, &x)
				tick(2 * time.Second)
				x.wantSent(t)
				if got := x.reasons(t); slices.Contains(got, "already-there") {
					t.Errorf("reasons %v before it is decided", got)
				}
				if real {
					x.loadT(t, "50", "150", "200")
					x.wantSent(t)
					return
				}
				x.loadT(t, "50", "150")
				x.wantSent(t, "t:150")
				again(t, &x)
			})
		}
	}
	bubble(t, "marked before it is opened", func(t *testing.T) {
		x := refusedThread(t)
		x.post("150", "t")
		x.markAll(t)
		tick(2 * time.Second)
		x.wantSent(t, "a:120")
		x.loadT(t, "50", "150")
		x.wantSent(t, "t:150")
		again(t, &x)
	})
	// The mark waits together with the saved position, which takes it along
	// only when it turns out a message.
	bubble(t, "marked, and sent after it", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"t": 200}, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
		pageA120(x.c)
		x.post("150", "t")
		x.status("invisible")
		x.markAll(t)
		x.serverCursor("t", "50")
		x.status("online")
		tick(2 * time.Second)
		x.wantSent(t, "a:120", "t:200")
		x.loadT(t, "50", "150")
		x.view(t, "t", 150)
		x.wantSent(t, "t:150")
	})
	bubble(t, "a failed load", func(t *testing.T) {
		x := refusedThread(t)
		x.post("150", "t")
		x.h.s.Watch("t")
		hr := x.c.Take("history", `{"room_id":"t"}`)
		x.c.ReplyError(hr.ID, -32603, "db down")
		x.view(t, "t", 150)
		x.markRoomRead(t, "t")
		tick(2 * time.Second)
		x.wantSent(t)
		x.c.Notify("room_update", `{"updated":[`+tRec("200")+`]}`)
		x.loadT(t, "50", "150")
		x.wantSent(t, "t:150")
	})
	bubble(t, "a reconnect after the correction", func(t *testing.T) {
		x := refusedThread(t)
		x.loadT(t, "50", "150")
		x.view(t, "t", 150)
		x.wantSent(t, "t:150")
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
		x.emptyHistory(t, "200")
		x.wantSent(t)
		x.serverCursor("t", "50") // it lost it
		tick(2 * time.Second)
		x.wantSent(t, "t:150")
		again(t, &x)
	})
	// Not opened before the reconnect: 200 goes once on each connection,
	// and is still not counted after it.
	for name, behind := range map[string]bool{"": false, ", the server behind": true} {
		bubble(t, "a reconnect before it is opened"+name, func(t *testing.T) {
			x := refusedThread(t)
			x.drop(t)
			x.again(t, sendServer, listing(roomRec("a", "120", "1"), tRec("200")))
			x.emptyHistory(t, "120")
			if behind {
				x.serverCursor("t", "50")
				x.wantSent(t, "t:200")
				again(t, &x)
			}
			tick(2 * time.Second)
			x.loadT(t, "50", "150")
			x.view(t, "t", 150)
			x.wantSent(t, "t:150")
		})
	}
}

// movedAway is message id as moved from room a to b at log lg.
func movedAway(id, lg string) string {
	return `{"message_id":"` + id + `","log_id":"` + lg + `","prev_log_id":"` + id + `","prev_room_id":"a","room_id":"b","from":{"user_id":"bob"},"body":{"text":"x"}}`
}

// C12: the id sent is a message of the room (B9).
func TestCursorMovedMessage(t *testing.T) {
	bubble(t, "moved: the newest below it", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.status("invisible")
		x.post("130", "a")
		x.view(t, "a", 130)
		x.post("140", "a")
		x.c.Notify("message", movedAway("130", "150"))
		x.status("online")
		x.wantSent(t, "a:120")
	})
	bubble(t, "moved: nothing below", func(t *testing.T) {
		x := sendStart(t, nil, sendServer, listing(roomRec("a", "100", "1")))
		x.emptyHistory(t, "100")
		x.status("invisible")
		x.post("130", "a")
		x.view(t, "a", 130)
		x.c.Notify("message", movedAway("130", "150"))
		x.status("online")
		x.wantSent(t)
		if got := x.reasons(t); !slices.Contains(got, "moved-away") {
			t.Errorf("reasons %v", got)
		}
	})
	bubble(t, "a saved id above every message held", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 500}, sendServer, listing(roomRec("a", "120", "1")))
		x.serverCursor("a", "80")
		pageA120(x.c)
		x.wantSent(t, "a:120")
	})
	// A thread not opened may hold only older messages: what was read goes
	// as it is.
	bubble(t, "a saved id above every message held of a thread not opened", func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"t": 500}, sendServer, listing(roomRec("a", "120", "1"), tRec("500")))
		pageA120(x.c)
		x.c.Notify("message", `{"message_id":"100","log_id":"510","prev_log_id":"100","prev_room_id":"a","room_id":"t","from":{"user_id":"bob"},"body":{"text":"x"}}`)
		x.serverCursor("t", "300")
		x.wantSent(t, "t:500")
	})
	// §4.6: a read never goes below one sent on an earlier connection.
	bubble(t, "the message read moved, then /read after a reconnect", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.c.Notify("message", movedAway("130", "150"))
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "150", "1")))
		x.emptyHistory(t, "150")
		x.markRoomRead(t, "a")
		tick(time.Minute)
		x.wantSent(t)
		x.serverCursor("a", "100") // it lost the one sent: B6, B9
		x.wantSent(t, "a:120")
	})
	// B6: the server lost what was sent, and the message read moved away:
	// the newest below it goes, also when a mark or a view waits with it.
	for name, read := range map[string]func(t *testing.T, x *actSession){
		"a mark": func(t *testing.T, x *actSession) { x.markRoomRead(t, "a") },
		"a view": func(t *testing.T, x *actSession) {
			x.post("140", "a")
			x.view(t, "a", 140)
			x.c.Notify("message", movedAway("140", "145"))
		},
	} {
		bubble(t, "the server behind, with "+name+" waiting", func(t *testing.T) {
			x := sendLive(t, sendServer)
			x.post("130", "a")
			x.view(t, "a", 130)
			x.wantSent(t, "a:130")
			x.drop(t)
			x.again(t, sendServer, listing(roomRec("a", "130", "1")))
			x.emptyHistory(t, "130")
			x.status("invisible")
			read(t, &x)
			x.c.Notify("message", movedAway("130", "150"))
			x.serverCursor("a", "100")
			x.wantSent(t)
			x.status("online")
			tick(time.Minute)
			x.wantSent(t, "a:120")
		})
	}
	// B5: while the room has not loaded, or failed to, the saved cursor may
	// not go: the mark waiting with it is stopped by what was sent before
	// (§4.6), and the saved one stays and goes once the room has loaded.
	for name, fail := range map[string]bool{"loading": false, "failed": true} {
		bubble(t, "the server behind, with a mark waiting, the room "+name, func(t *testing.T) {
			x := sendLive(t, sendServer)
			x.post("130", "a")
			x.view(t, "a", 130)
			x.wantSent(t, "a:130")
			x.drop(t)
			x.again(t, sendServer, listing(roomRec("a", "130", "1")))
			x.emptyHistory(t, "130")
			x.status("invisible")
			x.markRoomRead(t, "a")
			x.c.Notify("message", movedAway("130", "140"))
			x.drop(t)
			x.c = x.srv.Accept()
			x.c.SendServer(sendServer)
			a := x.c.Expect("auth")
			x.c.Reply(a.ID, `{"you":{"user_id":"ada","status":"invisible"},"token":"t1"}`)
			rl := x.c.Take("room_list", "")
			x.c.Reply(rl.ID, listing(roomRec("a", "150", "1")))
			if fail {
				hr := x.c.Take("history", `{"room_id":"a"}`)
				x.c.ReplyError(hr.ID, -32603, "db down")
			}
			x.serverCursor("a", "100")
			onLoop(x.h, func(*loop) {
				if c := x.h.s.st.send.rooms["a"]; c.mark != 130 || c.behind != 130 {
					t.Errorf("waiting: %+v", *c)
				}
			})
			x.status("online")
			tick(2 * time.Second) // the history request still waits
			x.wantSent(t)
			if fail {
				x.retryA(t, "150")
			} else {
				x.emptyHistory(t, "150")
			}
			x.wantSent(t, "a:120")
		})
	}
	// B9: on a server where no history loads a room, what is held is all
	// there is: an id above it goes as the newest held.
	for name, server := range map[string]string{
		"without history": `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","activity"]}`,
		"without rooms":   `{"apron":11,"auth":["token","guest"],"capabilities":["history","activity"]}`,
	} {
		bubble(t, "a saved id above every message held, a server "+name, func(t *testing.T) {
			x := actSession{saved: &memSaved{reads: map[string]map[string]store.LogID{"ada": {"a": 500}}}, log: &lockedBuf{}}
			x.srv = fakeserver.StartMem(t)
			x.h = start(t, x.srv, tokenSaved(x.saved, x.log))
			x.c = x.srv.Accept()
			x.c.SendServer(server)
			a := x.c.Expect("auth")
			x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
			if name == "without history" {
				rl := x.c.Take("room_list", "")
				x.c.Reply(rl.ID, listing(roomRec("a", "0", "1")))
			}
			x.post("130", "a")
			x.serverCursor("a", "100")
			x.wantSent(t, "a:130")
		})
	}
	bubble(t, "an edited mention under an R that is no message", func(t *testing.T) {
		x := sendStart(t, nil, sendServer, listing(roomRec("a", "125", "1")))
		pageA120(x.c)
		x.emptyHistory(t, "125")
		x.c.Notify("message", `{"message_id":"100","log_id":"130","prev_log_id":"100","room_id":"a","from":{"user_id":"bob"},"body":{"text":"x","mentions":["ada"]}}`)
		synctest.Wait()
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:120")
		if got := x.savedRead("a"); got != 120 {
			t.Errorf("saved %d, want the message, not R", got)
		}
	})
}

// C13: nothing goes within an id-less retry_after (B10).
func TestCursorRetryAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		synctest.Wait()
		x.view(t, "a", 130)
		tick(29 * time.Second)
		x.wantSent(t)
		tick(time.Second)
		x.wantSent(t, "a:130")
	})
}

// C14: the other cells of the brief's table.
func TestCursorSendStates(t *testing.T) {
	bubble(t, "recovering after a reconnect: a view goes", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "150", "1")))
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
	})
	bubble(t, "recovering: the server's older cursor waits", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "150", "1")))
		x.serverCursor("a", "100")
		x.wantSent(t)
		x.emptyHistory(t, "150")
		x.wantSent(t, "a:130")
	})
	bubble(t, "signed in, not live", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		x.drop(t)
		x.c = x.srv.Accept()
		x.c.SendServer(sendServer)
		a := x.c.Expect("auth")
		x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
		rl := x.c.Take("room_list", "")
		x.h.read("ada", "a", 130)
		x.wantSent(t)
		x.c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		x.wantSent(t, "a:130")
	})
	// Each way an unsent read is forgotten, held as invisible.
	for name, forget := range map[string]func(t *testing.T, x *actSession){
		"left": func(t *testing.T, x *actSession) {
			x.c.Notify("room_update", `{"left":[{"room_id":"a","log_id":"200"}]}`)
		},
		"not listed": func(t *testing.T, x *actSession) {
			x.drop(t)
			x.again(t, sendServer, listing())
		},
		"log started over": func(t *testing.T, x *actSession) {
			onLoop(x.h, func(*loop) { x.h.s.st.restartRead("a") })
		},
		"another account": func(t *testing.T, x *actSession) {
			x.c.Notify("user", `{"you":{"user_id":"eve"}}`)
		},
		"dropped": func(t *testing.T, x *actSession) {
			onLoop(x.h, func(*loop) { x.h.s.st.dropRead("a") })
		},
	} {
		bubble(t, "forgotten: "+name, func(t *testing.T) {
			x := sendLive(t, sendServer)
			x.status("invisible")
			x.post("130", "a")
			x.view(t, "a", 130)
			forget(t, &x)
			synctest.Wait()
			onLoop(x.h, func(*loop) {
				if c := x.h.s.st.send.rooms["a"]; c != nil && c.newest() != 0 {
					t.Errorf("kept %+v", *c)
				}
			})
			x.status("online")
			x.wantSent(t)
		})
	}
	bubble(t, "two states: invisible and a retry_after", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.status("invisible")
		x.post("130", "a")
		x.view(t, "a", 130)
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":30}}}`)
		x.status("online")
		x.wantSent(t)
		x.status("invisible")
		tick(time.Minute)
		x.wantSent(t)
		x.status("online")
		x.wantSent(t, "a:130")
	})
	bubble(t, "a new user_id of the same account", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.status("invisible")
		x.post("130", "a")
		x.view(t, "a", 130)
		x.c.Notify("user", `{"new":{"user_id":"ada2","status":"online"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		x.emptyHistory(t, "130")
		x.c.Notify("user", `{"you":{"user_id":"ada2","status":"online"}}`)
		synctest.Wait()
		x.wantSent(t, "a:130")
	})
	// B11: as a reconnect: the server may not have it for the new user_id.
	bubble(t, "a new user_id, what was sent before it, an older cursor", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		x.view(t, "a", 130)
		x.wantSent(t, "a:130")
		x.c.Notify("user", `{"new":{"user_id":"ada2"},"old":{"user_id":"ada"}}`)
		synctest.Wait()
		rl := x.c.Take("room_list", "")
		x.c.Reply(rl.ID, listing(roomRec("a", "130", "1")))
		x.emptyHistory(t, "130")
		x.wantSent(t)
		x.c.Notify("activity", `{"room_id":"a","from":{"user_id":"ada2"},"read_message_id":"100"}`)
		tick(time.Minute)
		x.wantSent(t, "a:130")
	})
	// A server that gains rooms lists them: until then none is joined, and
	// what is unsent stays, a read made meanwhile too.
	for name, during := range map[string]bool{"before": false, "while it lists": true} {
		bubble(t, "rooms gained, a read "+name, func(t *testing.T) {
			x := actDirect(t, 100)
			x.post("130", "a")
			x.view(t, "a", 130)
			x.wantSent(t, "a:130")
			x.post("140", "a")
			if !during {
				x.view(t, "a", 140) // waits for its second
			}
			x.c.SendServer(`{"apron":11,"auth":["token","guest"],"capabilities":["activity","rooms"]}`)
			rl := x.c.Take("room_list", "")
			if during {
				x.view(t, "a", 140)
			}
			tick(2 * time.Second)
			x.wantSent(t)
			x.c.Reply(rl.ID, listing(roomRec("a", "140", "1")))
			x.wantSent(t, "a:140")
		})
	}
	bubble(t, "a thread marked while it loads", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.c.Notify("room_update", `{"joined":[{"room_id":"t","log_id":"151","parent_room_id":"a","title":"T","latest_log_id":"200","history_log_id":"1"}]}`)
		x.post("210", "t")
		x.h.s.Watch("t")
		x.c.Take("history", `{"room_id":"t"}`)
		x.markRoomRead(t, "t")
		x.wantSent(t, "t:210")
	})
	// B7: a cursor dropped at a restarted log is not one the server is
	// known to have.
	bubble(t, "a server cursor dropped at a restarted log", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.drop(t)
		x.again(t, sendServer, listing(roomRec("a", "50", "1")))
		hr := x.c.Take("history", `{"room_id":"a","before":"50"}`)
		x.serverCursor("a", "900") // may be the old log's: dropped
		x.c.Reply(hr.ID, page("30", "50", false, "50", "1", from("30", "a", "bob"), from("50", "a", "bob")))
		x.markRoomRead(t, "a")
		x.wantSent(t, "a:50")
	})
}

// C15: what is kept stays within the rooms the store holds (B11).
func TestCursorSendBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actDirect(t, 4)
		for i := range 20 {
			room := "r" + strconv.Itoa(10+i)
			x.post(strconv.Itoa(1000+i), room)
			x.view(t, room, store.LogID(1000+i))
		}
		x.sent(t)
		onLoop(x.h, func(*loop) {
			st := x.h.s.st
			if n := len(st.send.rooms); n > 4 {
				t.Errorf("%d rooms kept", n)
			}
			for room := range st.send.pending {
				if _, ok := st.send.rooms[room]; !ok {
					t.Errorf("%s pending and not kept", room)
				}
			}
		})
	})
}

// C14, C15: a room the store evicts takes its unsent read along (B11).
func TestCursorSendEvicted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		x := actDirectOn(t, activityStatusServer, 4)
		x.status("invisible")
		for i := range 20 {
			room := "r" + strconv.Itoa(10+i)
			x.post(strconv.Itoa(1000+i), room)
			x.view(t, room, store.LogID(1000+i))
		}
		var want []string
		onLoop(x.h, func(*loop) {
			st := x.h.s.st
			for i := range 20 {
				room := "r" + strconv.Itoa(10+i)
				if _, ok := st.store.Room(room); ok {
					want = append(want, room+":"+strconv.Itoa(1000+i))
				} else if st.send.pending[room] || st.send.rooms[room] != nil {
					t.Errorf("%s evicted, its read kept", room)
				}
			}
		})
		if len(want) == 0 || len(want) > 4 {
			t.Fatalf("rooms held: %v", want)
		}
		x.status("online")
		x.wantSent(t, want...)
	})
}

// While the same block lasts, a turn does not walk the unsent rooms again.
func TestCursorBlockedTurnWalksNothing(t *testing.T) {
	st, room, _ := wmState()
	st.noRooms = true
	s := &Session{}
	for i := range 5000 {
		id := "r" + strconv.Itoa(i)
		room(id, "")
		st.cursorRead(id, 100, cursorMark)
	}
	s.sendCursors(st, nil)
	if n := testing.AllocsPerRun(10, func() { s.sendCursors(st, nil) }); n != 0 {
		t.Errorf("%v allocations in a turn with nothing new", n)
	}
	st.cursorRead("r7", 200, cursorView)
	s.sendCursors(st, nil)
	if c := st.send.rooms["r7"]; c.id != 200 || c.why != "not-live" {
		t.Errorf("a new read has no line: %+v", *c)
	}
}

// C16: on a server without history, and on one without rooms, a read is
// sent (B13).
func TestCursorDirectServer(t *testing.T) {
	for name, server := range map[string]string{
		"without history": `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","activity"]}`,
		"without rooms":   `{"apron":11,"auth":["token","guest"],"capabilities":["history","activity"]}`,
	} {
		bubble(t, name, func(t *testing.T) {
			x := actSession{saved: &memSaved{}, log: &lockedBuf{}}
			x.srv = fakeserver.StartMem(t)
			x.h = start(t, x.srv, tokenSaved(x.saved, x.log))
			x.c = x.srv.Accept()
			x.c.SendServer(server)
			a := x.c.Expect("auth")
			x.c.Reply(a.ID, `{"you":{"user_id":"ada"},"token":"t1"}`)
			if name == "without history" {
				rl := x.c.Take("room_list", "")
				x.c.Reply(rl.ID, listing(roomRec("a", "0", "1")))
			}
			x.post("130", "a")
			x.view(t, "a", 130)
			x.wantSent(t, "a:130")
		})
	}
}

// C17: reads.log says what was sent and why not, one line per held read
// (B14).
func TestCursorSendLog(t *testing.T) {
	lines := func(t *testing.T, x *actSession) (out []string) {
		synctest.Wait()
		for _, l := range x.log.lines(t) {
			msg := l["msg"].(string)
			if msg != "cursor-sent" && msg != "cursor-not-sent" {
				continue
			}
			for k := range l {
				if !slices.Contains([]string{"time", "level", "msg", "room", "id", "why", "reason"}, k) {
					t.Errorf("field %q in %v", k, l)
				}
			}
			why, _ := l["why"].(string)
			reason, _ := l["reason"].(string)
			out = append(out, msg+" "+l["room"].(string)+" "+strconv.Itoa(int(l["id"].(float64)))+" "+why+reason)
		}
		return out
	}
	synctest.Test(t, func(t *testing.T) {
		x := sendStart(t, map[string]store.LogID{"a": 120}, sendServer, listing(roomRec("a", "120", "1")))
		x.serverCursor("a", "80")
		pageA120(x.c)
		x.post("130", "a")
		x.view(t, "a", 130) // waits for its second: no line
		tick(time.Minute)
		x.status("invisible")
		x.post("140", "a")
		x.view(t, "a", 140)
		for range 3 {
			x.post("150", "b") // turns pass
		}
		x.status("online")
		tick(time.Minute)
		x.post("160", "a")
		x.markRoomRead(t, "a")
		tick(time.Minute)
		x.markRoomRead(t, "a")
		want := []string{
			"cursor-sent a 120 behind",
			"cursor-sent a 130 view",
			"cursor-not-sent a 140 invisible",
			"cursor-sent a 140 view",
			"cursor-sent a 160 mark",
			"cursor-not-sent a 160 already-there",
		}
		if got := lines(t, &x); !slices.Equal(got, want) {
			t.Errorf("lines:\n%q\nwant\n%q", got, want)
		}
	})
	for _, tc := range []struct{ reason, server string }{
		{"no-activity", `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history"]}`},
		{"read-cursors-off", `{"apron":11,"auth":["token","guest"],"capabilities":["rooms","history","activity","ext:settings"],"ext":{"settings":{"read_cursors":false}}}`},
	} {
		bubble(t, tc.reason, func(t *testing.T) {
			x := sendLive(t, tc.server)
			x.post("130", "a")
			x.view(t, "a", 130)
			x.post("131", "b")
			if got := x.reasons(t); !slices.Equal(got, []string{tc.reason}) {
				t.Errorf("reasons %v", got)
			}
		})
	}
	bubble(t, "not-live, failed-room, retry-after", func(t *testing.T) {
		x := sendLive(t, sendServer)
		x.post("130", "a")
		unreads(x.h)
		x.drop(t)
		x.h.read("ada", "a", 130)
		synctest.Wait()
		x.again(t, sendServer, listing(roomRec("a", "150", "1")))
		x.wantSent(t, "a:130")
		x.post("140", "a")
		x.failA(t, "150")
		x.view(t, "a", 140)
		x.c.Send(`{"error":{"code":-32002,"message":"slow","data":{"retry_after":5}}}`)
		x.post("170", "a")
		x.view(t, "a", 170)
		// A line per held read: 140 waits for the retry_after too, then 170.
		want := []string{"not-live", "failed-room", "retry-after", "retry-after"}
		if got := x.reasons(t); !slices.Equal(got, want) {
			t.Errorf("reasons %v, want %v", got, want)
		}
	})
}
