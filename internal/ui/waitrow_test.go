package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
)

// heldEntry is e, waiting behind its queue's head.
func heldEntry(e client.OutboxEntry) client.OutboxEntry {
	e.State, e.Held = client.Queued, true
	return e
}

// noAnswer is e, written 30 s ago with no reply.
func noAnswer(e client.OutboxEntry) client.OutboxEntry {
	e.State, e.NoReply, e.Stalled = client.Sending, true, true
	return e
}

// threadOf is a new thread titled title, made from #general.
func threadOf(key uint64, title string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodRoomSet, State: st, Room: "general", Create: true,
		Fields: client.RoomFields{Title: &title}}
}

// holdShell is mvShell with what the shell keeps of each entry it made: a
// save's message and destination, and a thread's note.
func holdShell(w, h int, es ...client.OutboxEntry) (*Shell, *outbox) {
	m, s, _ := mvShell(Options{}, w, h)
	v := &m.servers[0]
	v.state = client.Live
	v.saveBases, v.saveMoves, v.cmds = map[uint64]store.Message{}, map[uint64]string{}, map[uint64]cmdNote{}
	for _, e := range es {
		switch {
		case e.Save != nil:
			v.saveBases[e.Key] = store.Message{ID: e.Save.Message}
			v.saveMoves[e.Key] = "#ops"
		case e.Create:
			v.cmds[e.Key] = cmdNote{create: true, thread: true}
		}
	}
	feed(m, outboxOf(es...))
	return m, s
}

// lineWith is the screen's first row that has s, and whether one has.
func lineWith(m *Shell, s string) (int, bool) {
	i := slices.IndexFunc(strings.Split(plainScreen(m), "\n"), func(l string) bool { return strings.Contains(l, s) })
	return i, i >= 0
}

// Steps 8 to 10 of docs/mockups/refusal-notice.html: what waits behind a
// message, a move or another write says so, and names it.
func TestWaitingRowsNameTheHolder(t *testing.T) {
	refused := denied(post(1, "the deploy broke the login page", client.Failed))
	for _, tc := range []struct {
		name   string
		holder client.OutboxEntry
		waits  client.OutboxEntry
		want   string
	}{
		{"a move behind a refused message", refused, mvOf(2, client.Queued), "moving to #ops: waiting for your unsent message"},
		{"an edit behind it", refused, saveOf(2, "new words", client.Queued), "saving: waiting for your unsent message"},
		{"a deletion behind it", refused, delOf(2, client.Queued), "deleting: waiting for your unsent message"},
		{"a reaction behind it", refused, reactEntry(2, client.Queued, []string{"👍"}, nil), "waiting for your unsent message"},
		{"a deletion behind a move", noAnswer(mvOf(1, client.Sending)), delOf(2, client.Queued), "deleting: waiting for the move to #ops"},
		{"a message behind a move", noAnswer(mvOf(1, client.Sending)), post(2, "later", client.Queued), "waiting for the move to #ops"},
		{"a message behind an edit", noAnswer(saveOf(1, "new words", client.Sending)), post(2, "later", client.Queued), "waiting for an edit"},
		{"a message behind a deletion", noAnswer(delOf(1, client.Sending)), post(2, "later", client.Queued), "waiting for a deletion"},
		{"a message behind a reaction", noAnswer(reactEntry(1, client.Sending, []string{"👍"}, nil)), post(2, "later", client.Queued), "waiting for a reaction"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := holdShell(100, 30, tc.holder, heldEntry(tc.waits))
			if _, ok := lineWith(m, tc.want); !ok {
				t.Errorf("no row %q:\n%s", tc.want, plainScreen(m))
			}
		})
	}
}

// Step 10: a move, an edit and a deletion with no reply say which they are.
func TestNoReplyRowSaysWhat(t *testing.T) {
	for _, tc := range []struct {
		e    client.OutboxEntry
		want string
	}{
		{mvOf(1, client.Sending), "moving to #ops: no reply yet"},
		{saveOf(1, "new words", client.Sending), "saving: no reply yet"},
		{delOf(1, client.Sending), "deleting: no reply yet"},
	} {
		m, _ := holdShell(100, 30, noAnswer(tc.e))
		if _, ok := lineWith(m, tc.want); !ok {
			t.Errorf("no row %q:\n%s", tc.want, plainScreen(m))
		}
	}
}

// Steps 8 and 10: a new thread that waits has a row at the room's bottom,
// with a blank row above, which d discards, and which goes once the thread is made.
func TestWaitingThreadHasARow(t *testing.T) {
	refused := denied(post(1, "the deploy broke the login page", client.Failed))
	thread := heldEntry(threadOf(2, "pager rota", client.Queued))
	m, s := holdShell(100, 30, refused, thread)
	above, _ := lineWith(m, "the deploy broke the login page")
	head, ok := lineWith(m, "waiting for the message above")
	text, ok2 := lineWith(m, "↳ new thread: pager rota")
	if !ok || !ok2 || head != above+2 || text != head+1 {
		t.Fatalf("no row of the thread under the message:\n%s", plainScreen(m))
	}
	selectKey(t, m, 2)
	if o := m.selOut(); o.keys != "d discard" || o.retry || o.edit {
		t.Errorf("the row offers %q, retry %t, edit %t", o.keys, o.retry, o.edit)
	}
	m.discard = func(_ int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return thread, true
	}
	keys(m, "d")
	if _, ok := lineWith(m, "new thread: pager rota"); ok || !slices.Equal(s.discards, []uint64{2}) {
		t.Errorf("discards %v:\n%s", s.discards, plainScreen(m))
	}

	m, _ = holdShell(100, 30, noAnswer(mvOf(1, client.Sending)), thread)
	if _, ok := lineWith(m, "waiting for the move to #ops"); !ok {
		t.Errorf("behind a move:\n%s", plainScreen(m))
	}
	feed(m, outboxOf(threadOf(2, "pager rota", client.Sending)))
	if _, ok := lineWith(m, "new thread: pager rota"); !ok {
		t.Errorf("the row went before the thread was made:\n%s", plainScreen(m))
	}
	feed(m, outboxOf())
	if _, ok := lineWith(m, "new thread: pager rota"); ok {
		t.Errorf("the row stayed:\n%s", plainScreen(m))
	}
}
