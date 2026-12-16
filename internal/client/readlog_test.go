package client

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// lockedBuf is a buffer the session's loop writes and the test reads.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// lines are the log's lines, decoded, in order.
func (l *lockedBuf) lines(t *testing.T) []map[string]any {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []map[string]any
	for _, s := range strings.Split(strings.TrimSpace(l.b.String()), "\n") {
		if s == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatalf("line %q: %v", s, err)
		}
		out = append(out, m)
	}
	return out
}

// find is the first line with msg whose fields hold every pair of want.
func find(lines []map[string]any, msg string, want map[string]any) map[string]any {
	for _, m := range lines {
		if m["msg"] != msg {
			continue
		}
		ok := true
		for k, v := range want {
			if m[k] != v {
				ok = false
				break
			}
		}
		if ok {
			return m
		}
	}
	return nil
}

// The read-state log (Config.ReadLog) says why each room's R is where it
// is: the listing with titles, heads and parents, the start of each R and
// why (a direct room's at its watermark), a message an unopened thread
// counts (one created after the start; an edit of an older message is read,
// fix-thread-edit-unread), the thread's R when it is opened, a
// read, and a room forgotten. It holds no message text and no user names.
func TestReadLogRecordsCursorDecisions(t *testing.T) {
	var buf lockedBuf
	thread := `{"room_id":"t1","log_id":"101","parent_room_id":"a","title":"Thread T","latest_log_id":"120","history_log_id":"1"}`
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.ReadLog = slog.New(slog.NewJSONHandler(&buf, nil)) })
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "100", "1"), thread), nil)
		ha := c.Take("history", `{"room_id":"a"}`)
		c.Reply(ha.ID, page("", "", false, "100", "1"))
		synctest.Wait()
		c.Notify("message", `{"message_id":"90","log_id":"131","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"SECRET-TEXT"}}`)
		unreads(h)
		// A message created after the start counts in the unopened thread.
		c.Notify("message", from("140", "t1", "bob"))
		unreads(h)
		// bob edits it while it is unread: counted again, marked an edit.
		c.Notify("message", `{"message_id":"140","log_id":"141","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"edited"}}`)
		unreads(h)
		h.s.Watch("t1")
		ht := c.Take("history", `{"room_id":"t1"}`)
		c.Reply(ht.ID, page("90", "131", false, "131", "1",
			`{"message_id":"90","log_id":"131","room_id":"t1","from":{"user_id":"bob"},"body":{"text":"SECRET-TEXT"}}`,
			from("110", "t1", "bob"), from("120", "t1", "bob")))
		unreads(h)
		h.s.Read("ada", "a", 100)
		c.Notify("message", from("150", "a", "bob"))
		unreads(h)
		h.s.Read("ada", "a", 150)
		unreads(h)
		c.Notify("room_update", `{"updated":[{"room_id":"t2","log_id":"160","parent_room_id":"a","title":"Thread 2","latest_log_id":"160","history_log_id":"1"}]}`)
		c.Notify("room_update", `{"left":[{"room_id":"a"}]}`)
		unreads(h)

		lines := buf.lines(t)
		for _, w := range []struct {
			msg  string
			want map[string]any
		}{
			{"listed", map[string]any{"room": "a", "title": "A", "latest": 100.0}},
			{"listed", map[string]any{"room": "t1", "title": "Thread T", "parent": "a", "latest": 120.0}},
			{"live", map[string]any{"reconnect": false}},
			{"r-set", map[string]any{"room": "a", "why": "first-recovery", "r": 100.0, "direct": false}},
			{"r-set", map[string]any{"room": "t1", "why": "direct-start", "r": 120.0, "direct": true}},
			{"counted", map[string]any{"room": "t1", "message_id": 140.0, "log_id": 140.0, "edit": false, "moved": false, "r": 120.0}},
			{"counted", map[string]any{"room": "t1", "message_id": 140.0, "log_id": 141.0, "edit": true, "moved": false, "r": 120.0}},
			{"r-set", map[string]any{"room": "t1", "why": "thread-opened", "direct": false, "failed": false}},
			{"listed", map[string]any{"room": "t2", "title": "Thread 2", "parent": "a"}},
			{"r-read", map[string]any{"room": "a", "from": 100.0, "to": 150.0}},
			{"r-forget", map[string]any{"room": "a", "why": "left"}},
		} {
			if find(lines, w.msg, w.want) == nil {
				t.Errorf("no %s line with %v", w.msg, w.want)
			}
		}
		buf.mu.Lock()
		all := buf.b.String()
		buf.mu.Unlock()
		if find(lines, "counted", map[string]any{"room": "t1", "message_id": 90.0}) != nil {
			t.Error("a counted line for message 90, an edit of a message from before the start")
		}
		for _, bad := range []string{"SECRET-TEXT", "bob", `"x"`} {
			if strings.Contains(all, bad) {
				t.Errorf("the log holds %q:\n%s", bad, all)
			}
		}
	})
}

// Without a read-state log nothing is written and nothing breaks: a
// sessionState built without one (tests, tail) notes nothing.
func TestReadLogNilWritesNothing(t *testing.T) {
	st := &sessionState{}
	st.note("r-set", "room", "a")
	st.noteListed("a")
	st.noteCounted("a", 1, 0)
	st.noteCleared("a", "overtaken")
}

// Found by the re-check: a room whose saved checkpoint the server's floor
// passed (history discarded, as after a restart that lost it, §4.3.5)
// logs room-cleared from the recovery itself.
func TestReadLogRoomClearedFromRecovery(t *testing.T) {
	var buf lockedBuf
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) {
			resumeCfg(map[string]map[string]proto.LogID{"ada": {"a": 100}})(c)
			c.ReadLog = slog.New(slog.NewJSONHandler(&buf, nil))
		})
		c := srv.Accept()
		connect(t, c, listing(roomRec("a", "200", "150")), nil)
		hr := c.Take("history", `{"room_id":"a","after":"150","before":"200"}`)
		c.Reply(hr.ID, page("150", "200", false, "200", "150", m("170", "170", "a")))
		drain(h)
		if find(buf.lines(t), "room-cleared", map[string]any{"room": "a", "why": "floor-past-checkpoint"}) == nil {
			t.Errorf("no room-cleared line: %v", buf.lines(t))
		}
	})
}

// Found by the spec review: a top-level room that counted live messages
// as a direct room and is tracked once history is gained (N96) logs its R
// as was-direct, not as a thread opened.
func TestReadLogWasDirect(t *testing.T) {
	var buf lockedBuf
	synctest.Test(t, func(t *testing.T) {
		srv := fakeserver.StartMem(t)
		h := start(t, srv, func(c *Config) { c.ReadLog = slog.New(slog.NewJSONHandler(&buf, nil)) })
		c := srv.Accept()
		signIn(t, c, roomsServer, `{"joined":[{"room_id":"a","title":"A"}]}`)
		h.waitState(Live)
		c.Notify("message", from("10", "a", "bob"))
		unreads(h)
		c.Close()
		h.nextBackoff()
		c = srv.Accept()
		c.SendServer(histServer)
		au := c.Expect("auth")
		c.Reply(au.ID, `{"you":{"user_id":"guest_1"}}`)
		rl := c.Take("room_list", "")
		c.Reply(rl.ID, listing(roomRec("a", "20", "1")))
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, page("10", "20", false, "20", "1", from("10", "a", "bob"), from("20", "a", "bob")))
		unreads(h)
		lines := buf.lines(t)
		if find(lines, "r-set", map[string]any{"room": "a", "why": "direct-start"}) == nil ||
			find(lines, "r-set", map[string]any{"room": "a", "why": "was-direct", "failed": false}) == nil {
			t.Errorf("no direct-start then was-direct r-set for a:\n%v", lines)
		}
	})
}

// Found by the spec review: the reasons a room's R goes or is cleared
// name the spec's case. A room_update's left (§4.2.3) and a full listing
// that no longer names a room (§4.2.1) differ; an account change starts
// each direct room again at 0 and says how many tracked rooms it forgot;
// a room whose history was discarded (§4.3.5) keeps R and says so.
func TestReadLogReasons(t *testing.T) {
	var buf lockedBuf
	st := &sessionState{store: store.New(store.Config{}), rlog: slog.New(slog.NewJSONHandler(&buf, nil))}
	st.reads = map[string]*readState{
		"l": {r: 5}, "n": {r: 6}, "c": {r: 7}, "t1": {r: 8}, "t2": {r: 9},
		"d": {direct: true, counted: map[store.LogID]forYou{}},
	}
	st.leftRead("l", "left")
	st.leftRead("n", "not-listed")
	st.noteCleared("c", "floor-past-checkpoint")
	st.resetReads()
	lines := buf.lines(t)
	for _, w := range []struct {
		msg  string
		want map[string]any
	}{
		{"r-forget", map[string]any{"room": "l", "why": "left"}},
		{"r-forget", map[string]any{"room": "n", "why": "not-listed"}},
		{"room-cleared", map[string]any{"room": "c", "why": "floor-past-checkpoint", "r": 7.0}},
		{"r-set", map[string]any{"room": "d", "why": "account-change", "r": 0.0, "direct": true}},
		{"r-forget", map[string]any{"room": "*", "why": "account-change", "tracked": 3.0}},
	} {
		if find(lines, w.msg, w.want) == nil {
			t.Errorf("no %s line with %v in %v", w.msg, w.want, lines)
		}
	}
}

// A ring's triggers are logged by name (found by the spec review: the
// bit mask needed bell.go to read).
func TestReadLogWhyNames(t *testing.T) {
	for w, want := range map[NotifyWhy]string{
		0: "", WhyMention: "mention", WhyMention | WhyJoined: "mention,joined",
		WhyReply | WhyPrivate: "reply,private", WhyMention | 1<<6: "mention,64",
	} {
		if got := whyNames(w); got != want {
			t.Errorf("whyNames(%d) = %q, want %q", w, got, want)
		}
	}
}

// A count again at another user_id logs one recounted line per room, not
// each counted message again (found by the spec review: on an account
// change the 1 MiB log would fill with lines it holds already).
func TestReadLogRecountOneLine(t *testing.T) {
	var buf lockedBuf
	st := &sessionState{store: store.New(store.Config{}), rlog: slog.New(slog.NewJSONHandler(&buf, nil))}
	st.store.ApplyMessage(jsontext.Value(from("10", "d", "bob")))
	rs := &readState{direct: true, counted: map[store.LogID]forYou{}}
	st.recount("d", rs, true)
	st.recount("d", rs, false)
	n := 0
	for _, l := range buf.lines(t) {
		if l["msg"] == "counted" {
			n++
		}
	}
	if n != 1 || rs.count != 1 {
		t.Errorf("counted lines %d, count %d; want 1 and 1", n, rs.count)
	}
}
