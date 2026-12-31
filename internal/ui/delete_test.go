package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Delete your message (slice M3.5a3, docs/briefs/M3.5a3.md): `d`, its
// confirm, the deleting row, the failure rows, and up_edits_last.

// delLog records the session's DeleteMessage calls, and the order of them
// and of discards.
type delLog struct {
	calls []store.Message
	order []string
	err   error
}

// delShell is editShell with the delete recorded in place of the session's.
func delShell(o Options, w, h int, recs ...rec) (*Shell, *outbox, *delLog) {
	m, s, _ := editShell(o, w, h, recs...)
	l := &delLog{}
	m.deleteSave = func(i int, base store.Message) (uint64, error) {
		if l.err != nil {
			return 0, l.err
		}
		l.calls = append(l.calls, base)
		l.order = append(l.order, "delete")
		return uint64(100 + len(l.calls)), nil
	}
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		l.order = append(l.order, fmt.Sprint("discard ", key))
		return client.OutboxEntry{}, true
	}
	return m, s, l
}

// delOf is a delete of ada's message in the outbox.
func delOf(key uint64, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: st,
		Save: &client.SaveInfo{Kind: client.SaveDelete, Message: proto.LogID(adaRec.id), From: "general"}}
}

// deleteOnAda selects ada's message (the older of the two) and presses d.
func deleteOnAda(m *Shell) { keys(m, "up", "k", "d") }

// C1 (B3): `d` on your message asks in the status bar, the same words at
// 100 and 44 columns.
func TestDeleteAsks(t *testing.T) {
	for _, w := range []int{100, 44} {
		m, _, l := delShell(Options{}, w, 24)
		deleteOnAda(m)
		if m.confirm == nil || m.confirm.question != "Delete this message? y/N" || m.confirm.short != "" || !m.confirm.anyNo || m.top() != modeConfirm {
			t.Fatalf("width %d: confirm %+v, mode %v", w, m.confirm, m.top())
		}
		if !strings.Contains(lastRow(m), "Delete this message? y/N") || len(l.calls) != 0 {
			t.Errorf("width %d: status %q, calls %d", w, lastRow(m), len(l.calls))
		}
		checkGrid(t, m, w, 24)
	}
}

// C2, C3 (B1): each refusal in its order, with its words, changing nothing;
// a live embed and an EDIT mode on another message refuse nothing.
func TestDeleteRefusals(t *testing.T) {
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	embed := func(kind string) rec {
		r := adaRec
		r.id = at(4, 14, 22) // a new message: the shell holds ada's own already
		r.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": kind}}}}
		return r
	}
	for _, tc := range []struct {
		name string
		recs []rec
		sel  []string
		prep func(m *Shell)
		want string // "" for a confirm that opens
	}{
		{"unsent post", nil, []string{"up"}, func(m *Shell) { feed(m, outboxOf(post(1, "waiting", client.Queued))) }, "discarded"},       // M4.1a1, B11
		{"save row", nil, []string{"up", "k"}, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }, "discarded"}, // M4.1a1, B11
		{"tombstone", []rec{gone, bobRec}, []string{"up", "k"}, nil, "already deleted"},
		{"someone else's", nil, []string{"up"}, nil, "can't delete someone else's message"},
		{"tombstone before someone else's", []rec{adaRec, func() rec { r := bobRec; r.log, r.extra = at(4, 14, 41), map[string]any{"deleted": true}; return r }()}, []string{"up"}, nil, "already deleted"},
		{"not connected yet", nil, []string{"up", "k"}, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "not connected yet"},
		{"no edit", nil, []string{"up", "k"}, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow deleting"},
		{"being edited", nil, []string{"up", "k"}, func(m *Shell) { m.edit = &editDraft{base: store.Message{ID: proto.LogID(adaRec.id)}} }, "finish or Esc the edit first"},
		{"pending edit", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }, "still saving your edit"},
		{"pending delete", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Queued))) }, "still deleting this message"},
		{"pending edit and delete", nil, []string{"up", "k", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(delOf(1, client.Queued), saveOf(2, "new words", client.Queued)))
		}, "still saving your edit"},
		{"append", []rec{embed("append"), bobRec}, []string{"up", "k"}, nil, ""},
		{"terminal", []rec{embed("terminal"), bobRec}, []string{"up", "k"}, nil, ""},
		{"edit on another", nil, []string{"up", "k"}, func(m *Shell) { m.edit = &editDraft{base: store.Message{ID: proto.LogID(bobRec.id)}} }, ""},
		{"failed edit", nil, []string{"up", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Rejected)))
		}, ""},
		{"failed delete", nil, []string{"up", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(failed(delOf(1, client.Failed), client.Rejected)))
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := delShell(Options{}, 100, 30, tc.recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, tc.sel...)
			keys(m, "d")
			if tc.want == "" {
				if m.confirm == nil || m.top() != modeConfirm {
					t.Fatalf("no confirm; note %q", noteText(m))
				}
				return
			}
			if m.confirm != nil || m.top() != modeSelection || noteText(m) != tc.want || len(l.calls) != 0 || len(m.draft) != 0 {
				t.Errorf("confirm %v, mode %v, note %q", m.confirm != nil, m.top(), noteText(m))
			}
		})
	}
}

// C2 (B1): on a notice and on a gap, older and failure row `d` does
// nothing and says nothing. The unread divider is no row the selection
// lands on (item.selectable: it is drawn as part of the first unread
// message's lines, partDivider), so `d` can never act on it.
func TestDeleteNothingOnOtherRows(t *testing.T) {
	m, _, _ := delShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up", "d")
	if m.confirm != nil || m.top() != modeSelection || noteText(m) != "" {
		t.Errorf("notice: confirm %v, mode %v, note %q", m.confirm != nil, m.top(), noteText(m))
	}
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _, _ := delShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k", "d")
		if m.confirm != nil || noteText(m) != "" {
			t.Errorf("row %v: confirm %v, note %q", k, m.confirm != nil, noteText(m))
		}
	}
}

// C4 (B3): any key but y says `not deleted` and calls nothing; the
// selection stays.
func TestDeleteAnyKeyCancels(t *testing.T) {
	for _, k := range []string{"n", "N", "x", "esc", "enter", "j", "space", "ctrl+c"} {
		m, _, l := delShell(Options{}, 100, 30)
		deleteOnAda(m)
		keys(m, k)
		if m.confirm != nil || m.top() != modeSelection || noteText(m) != "not deleted" || len(l.calls) != 0 {
			t.Errorf("%q: confirm %v, mode %v, note %q, calls %d", k, m.confirm != nil, m.top(), noteText(m), len(l.calls))
		}
	}
}

// B4: `y` while connecting or reconnecting queues the delete, as the gate
// table's row for a write allows: one call, no refusal.
func TestDeleteBetweenConnections(t *testing.T) {
	for _, st := range []client.State{client.Backoff, client.Connecting} {
		t.Run(st.String(), func(t *testing.T) {
			m, _, l := delShell(Options{}, 100, 30)
			deleteOnAda(m)
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			keys(m, "y")
			if len(l.calls) != 1 || l.calls[0].ID != proto.LogID(adaRec.id) {
				t.Errorf("delete in %s: calls %+v", st, l.calls)
			}
			if n := noticeText(m); n != "" {
				t.Errorf("delete in %s said %q", st, n)
			}
			if n := noteText(m); n != "" {
				t.Errorf("delete in %s noted %q", st, n)
			}
		})
	}
}

// C5 (B2, B4): `y` calls DeleteMessage with the message asked about after
// the view moved; a failed save of it is discarded first.
func TestDeleteYes(t *testing.T) {
	m, _, l := delShell(Options{}, 100, 30)
	deleteOnAda(m)
	// The view moves on: the room's newest message changes meanwhile.
	feed(m, replyView(m, adaRec, bobRec, rec{id: at(4, 14, 30), from: "bob", name: "Bob", text: "late"}))
	keys(m, "y")
	if len(l.calls) != 1 || l.calls[0].ID != proto.LogID(adaRec.id) || m.confirm != nil || m.top() != modeSelection {
		t.Fatalf("calls %+v, confirm %v, mode %v", l.calls, m.confirm != nil, m.top())
	}
	if noteText(m) != "" {
		t.Errorf("note %q", noteText(m))
	}
	// The room switched by then: the message asked about is still the one.
	m, _, l = delShell(Options{}, 100, 30)
	deleteOnAda(m)
	m.goTo(roomRef{0, "ops"})
	keys(m, "y")
	if len(l.calls) != 1 || l.calls[0].ID != proto.LogID(adaRec.id) {
		t.Errorf("after a switch: calls %+v", l.calls)
	}
	// A failed edit and a failed delete go first, in the order made.
	m, s, l := delShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Rejected), failed(delOf(2, client.Failed), client.Rejected)))
	keys(m, "up", "k", "k", "k", "d", "y")
	if !slices.Equal(l.order, []string{"discard 1", "discard 2", "delete"}) || !slices.Equal(s.discards, []uint64{1, 2}) {
		t.Errorf("order %v", l.order)
	}
	// An error from the call is said.
	m, _, l = delShell(Options{}, 100, 30)
	l.err = fmt.Errorf("boom")
	deleteOnAda(m)
	keys(m, "y")
	if noteText(m) != "! not deleted: boom" {
		t.Errorf("note %q", noteText(m))
	}
}

// C6 (B4): each re-check at `y`, in order, with its words and nothing sent.
func TestDeleteRechecks(t *testing.T) {
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		prep func(m *Shell)
		want string
	}{
		{"tombstone now", func(m *Shell) { feed(m, replyView(m, gone, bobRec)) }, "already deleted"},
		{"another account", func(m *Shell) { m.panes[m.cur].view.You = "carol" }, "nothing sent: you are signed in as another account now"},
		{"edit gone", func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow deleting"},
		{"signed out", func(m *Shell) { m.deleteSave = nil; m.servers[0].session = nil }, "Example Chat is not signed in: nothing deleted"},
		// A rejected token keeps the session, signed out (the gate table).
		{"signed out, session kept", func(m *Shell) { m.servers[0].signedOut = true }, "Example Chat is not signed in: nothing deleted"},
		{"closed", func(m *Shell) { m.servers[0].state = client.Closed }, "Example Chat is not signed in: nothing deleted"},
		{"tombstone and another account", func(m *Shell) {
			feed(m, replyView(m, gone, bobRec))
			m.panes[m.cur].view.You = "carol"
		}, "already deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := delShell(Options{}, 100, 30)
			deleteOnAda(m)
			tc.prep(m)
			keys(m, "y")
			got := strings.TrimPrefix(noteText(m), "! ")
			if got != tc.want || len(l.calls) != 0 {
				t.Errorf("note %q, calls %d", noteText(m), len(l.calls))
			}
		})
	}
}

// C7 (B5): a pending delete draws `deleting…` under the message,
// `deleting… (offline)` when queued while not live, with d discard; d
// discards it; the selection stays on the message.
func TestDeleteDeletingRow(t *testing.T) {
	m, s, _ := delShell(Options{}, 100, 30)
	deleteOnAda(m)
	keys(m, "y")
	feed(m, outboxOf(delOf(101, client.Queued)))
	rows := strings.Split(plainScreen(m), "\n")
	at := -1
	for i, r := range rows {
		if strings.Contains(r, adaRec.text) {
			at = i
		}
	}
	if at < 0 || !strings.Contains(rows[at+1], "deleting…") || strings.Contains(rows[at+1], "offline") {
		t.Errorf("rows:\n%s", plainScreen(m))
	}
	if it := m.selItem(); it == nil || it.row.Msg.ID != proto.LogID(adaRec.id) {
		t.Errorf("selection %+v", it)
	}
	m.servers[0].state = client.Backoff
	feed(m, outboxOf(delOf(101, client.Queued)))
	if !strings.Contains(plainScreen(m), "deleting… (offline)") {
		t.Errorf("offline:\n%s", plainScreen(m))
	}
	// Written: no offline word.
	feed(m, outboxOf(delOf(101, client.Sending)))
	if strings.Contains(plainScreen(m), "offline") || !strings.Contains(plainScreen(m), "deleting…") {
		t.Errorf("sending:\n%s", plainScreen(m))
	}
	keys(m, "j", "k") // the row under ada's message
	keys(m, "k")
	o := m.selOut()
	if o == nil {
		keys(m, "j")
		o = m.selOut()
	}
	if o == nil || o.keys != "d discard" || o.edit {
		t.Fatalf("selected %+v", o)
	}
	step(m, discardWait) // the row came to the selection by itself
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Errorf("discards %v", s.discards)
	}
}

// C8 (B6): the failure rows, by cause.
func TestDeleteFailureRows(t *testing.T) {
	flaky := failed(delOf(1, client.Failed), client.Rejected)
	flaky.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	may := failed(delOf(1, client.Failed), client.NoEdit)
	may.MayBePosted = true
	otherUser := failed(delOf(1, client.Failed), client.OtherUser)
	otherUser.Failure.MadeAs = "carol"
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		words string
		keys  string
	}{
		{"noedit", failed(delOf(1, client.Failed), client.NoEdit), "failed: this server doesn't allow deleting now", "d discard"},
		{"noedit may", may, "failed: this server doesn't allow deleting now; it may have deleted already", "d discard"},
		{"unavailable", failed(delOf(1, client.Failed), client.Unavailable), "failed: the message is no longer loaded", "d discard"},
		{"rejected", flaky, "failed: no (denied)", "R retry · d discard"},
		{"too large", failed(delOf(1, client.Failed), client.TooLarge), "failed: too large for the server", "R retry · d discard"},
		// Made as another user: a retry would delete it as you now, which a
		// delete can't take back (B4's re-check refuses the same).
		{"other user", otherUser, "failed: signed in as another user", "d discard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := delShell(Options{}, 160, 30)
			feed(m, outboxOf(tc.e))
			if !strings.Contains(plainScreen(m), tc.words) {
				t.Errorf("no row %q:\n%s", tc.words, plainScreen(m))
			}
			keys(m, "up", "k")
			o := m.selOut()
			if o == nil || o.keys != tc.keys || o.edit {
				t.Fatalf("selected %+v", o)
			}
			if !strings.Contains(lastRow(m), barKeys(tc.keys, tc.e)) || strings.Contains(lastRow(m), "e edit") {
				t.Errorf("status %q", lastRow(m))
			}
		})
	}
	// Enter retries a server error, and not a NoEdit.
	m, s, _ := delShell(Options{}, 100, 30)
	m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	feed(m, outboxOf(flaky))
	keys(m, "up", "k", "enter", "e")
	if !slices.Equal(s.retries, []uint64{1}) || m.editing() {
		t.Errorf("retries %v, editing %v", s.retries, m.editing())
	}
	m, s, _ = delShell(Options{}, 100, 30)
	m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	feed(m, outboxOf(failed(delOf(1, client.Failed), client.NoEdit)))
	keys(m, "up", "k", "enter")
	if len(s.retries) != 0 {
		t.Errorf("R retried a NoEdit: %v", s.retries)
	}
	// A delete is never changed meanwhile: a row of a change that cannot
	// happen still offers no e.
	m, _, _ = delShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(delOf(1, client.Failed), client.Changed)))
	keys(m, "up", "k")
	if o := m.selOut(); o == nil || o.edit || strings.Contains(o.keys, "e edit") {
		t.Errorf("selected %+v", o)
	}
}

// B6, B5: the rows of a delete that waits: failed with a retry_after, a
// pending one rate limited, a stalled one. None offers e.
func TestDeleteWaitingRows(t *testing.T) {
	for _, tc := range []struct {
		name  string
		e     func(m *Shell) client.OutboxEntry
		words string
		keys  string
	}{
		{"failed, retry after", func(m *Shell) client.OutboxEntry {
			e := failed(delOf(1, client.Failed), client.Rejected)
			e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
			e.RetryAt = m.clock().Add(time.Hour)
			return e
		}, "failed: no (denied)", "d discard · R "},
		{"rate limited", func(m *Shell) client.OutboxEntry {
			e := delOf(1, client.Queued)
			e.RetryAt = m.clock().Add(time.Hour)
			return e
		}, "rate limited — sending again ", "d discard"},
		{"stalled", func(m *Shell) client.OutboxEntry {
			e := delOf(1, client.Sending)
			e.Stalled = true
			return e
		}, "deleting: no reply yet", "R retry · d discard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := delShell(Options{}, 160, 30)
			feed(m, outboxOf(tc.e(m)))
			if !strings.Contains(plainScreen(m), tc.words) {
				t.Errorf("no row %q:\n%s", tc.words, plainScreen(m))
			}
			keys(m, "up", "k")
			o := m.selOut()
			if o == nil || !strings.HasPrefix(o.keys, tc.keys) || o.edit || strings.Contains(o.keys, "e edit") {
				t.Fatalf("selected %+v", o)
			}
		})
	}
}

// `e` on a message being deleted refuses, as `d` on one being edited does
// (B1's mirror): an edit queued behind the delete could only fail, or save
// over the tombstone of one whose answer was lost (N171).
func TestDeleteBlocksEdit(t *testing.T) {
	m, _, _ := delShell(Options{}, 100, 30)
	feed(m, outboxOf(delOf(1, client.Sending)))
	keys(m, "up", "k", "k", "e")
	if m.editing() || noteText(m) != "still deleting this message" {
		t.Errorf("pending: editing %v, note %q", m.editing(), noteText(m))
	}
	// Up with up_edits_last falls back to selection mode, silently (B10).
	m, _, _ = delShell(Options{UpEditsLast: true}, 100, 30)
	feed(m, outboxOf(delOf(1, client.Queued)))
	note := noteText(m)
	keys(m, "up")
	if m.editing() || m.top() != modeSelection || noteText(m) != note {
		t.Errorf("up: editing %v, mode %v, note %q", m.editing(), m.top(), noteText(m))
	}
	// A failed delete is no pending one: `e` edits.
	m, _, _ = delShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(delOf(1, client.Failed), client.Rejected)))
	keys(m, "up", "k", "k", "e")
	if !m.editing() {
		t.Errorf("failed: not editing, note %q", noteText(m))
	}
	// A failed delete that may have been written (its answer lost) may
	// have deleted the message: `e` refuses until the delete is discarded,
	// so as not to save over a tombstone the client never got (N171, B11).
	for _, c := range []client.FailCause{client.Expired, client.InvalidReply, client.OtherUser} {
		e := failed(delOf(1, client.Failed), c)
		e.MayBePosted = true
		m, _, _ = delShell(Options{}, 100, 30)
		feed(m, outboxOf(e))
		keys(m, "up", "k", "k", "e")
		if m.editing() || noteText(m) != "may be deleted already — d on the row under it discards the delete" {
			t.Errorf("%v, may have deleted: editing %v, note %q", c, m.editing(), noteText(m))
		}
	}
	// The same refusal on a failed save's `e edit again`, before the save
	// is discarded; and Up with up_edits_last falls back to selection mode
	// silently, as for a pending delete.
	may := failed(delOf(1, client.Failed), client.Expired)
	may.MayBePosted = true
	m, s, _ := delShell(Options{}, 100, 30)
	feed(m, outboxOf(may, failed(saveOf(2, "x", client.Failed), client.Rejected)))
	keys(m, "up")
	for i := 0; i < 5; i++ {
		if o := m.selOut(); o != nil && o.edit {
			break
		}
		keys(m, "k")
	}
	if o := m.selOut(); o == nil || !o.edit {
		t.Fatalf("edit again: selected %+v", o)
	}
	keys(m, "e")
	if m.editing() || noteText(m) != "may be deleted already — d on the row under it discards the delete" || len(s.discards) != 0 {
		t.Errorf("edit again: editing %v, note %q, discards %v", m.editing(), noteText(m), s.discards)
	}
	m, _, _ = delShell(Options{UpEditsLast: true}, 100, 30)
	feed(m, outboxOf(may))
	note = noteText(m)
	keys(m, "up")
	if m.editing() || m.top() != modeSelection || noteText(m) != note {
		t.Errorf("up, may have deleted: editing %v, mode %v, note %q", m.editing(), m.top(), noteText(m))
	}
}

// up_edits_last: Up passes over a reaction, pending or failed, as over a
// save, and edits your newest message (found by the M3.6a2 code review: a
// reaction's row stopped it).
func TestUpEditsLastPastReaction(t *testing.T) {
	for _, e := range []client.OutboxEntry{
		reactEntry(1, client.Queued, []string{"👍"}, nil),
		failed(reactEntry(1, client.Failed, []string{"👍"}, nil), client.Rejected),
	} {
		m, _, _ := delShell(Options{UpEditsLast: true}, 100, 30)
		feed(m, outboxOf(e))
		keys(m, "up")
		if !m.editing() || m.edit.base.ID != proto.LogID(adaRec.id) {
			t.Errorf("state %v: editing %v, mode %v", e.State, m.editing(), m.top())
		}
	}
}

// C9 (B7): a delete whose message the view lacks has its row at the
// bottom with the message's text dim, and d discard only.
func TestDeleteWithoutMessage(t *testing.T) {
	m, s, _ := delShell(Options{}, 100, 30, bobRec)
	m.servers[0].saveBases = map[uint64]store.Message{1: {ID: proto.LogID(adaRec.id), Raw: []byte(adaRec.json())}}
	feed(m, outboxOf(delOf(1, client.Queued)))
	scr := plainScreen(m)
	if !strings.Contains(scr, adaRec.text) || !strings.Contains(scr, "deleting…") {
		t.Errorf("no row:\n%s", scr)
	}
	keys(m, "up")
	o := m.selOut()
	if o == nil || o.under || o.keys != "d discard" || o.edit {
		t.Fatalf("selected %+v", o)
	}
	keys(m, "e")
	if m.editing() || len(m.draft) != 0 || m.top() != modeSelection {
		t.Errorf("e: editing %v, draft %q", m.editing(), string(m.draft))
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("discards %v", s.discards)
	}
	// Queued under the message, then the view no longer holds it: the row
	// moves to the bottom with the message's text (review finding).
	m, _, _ = delShell(Options{}, 100, 30)
	deleteOnAda(m)
	keys(m, "y")
	feed(m, outboxOf(delOf(101, client.Queued)))
	feed(m, replyView(m, bobRec))
	if scr := plainScreen(m); !strings.Contains(scr, adaRec.text) || !strings.Contains(scr, "deleting…") {
		t.Errorf("moved to the bottom:\n%s", scr)
	}
	// And back under it: one row, no text of its own.
	feed(m, replyView(m, adaRec, bobRec))
	if scr := plainScreen(m); strings.Count(scr, adaRec.text) != 1 || !strings.Contains(scr, "deleting…") {
		t.Errorf("back under it:\n%s", scr)
	}
	// A failed one and a stalled one: d discard only (B7), no retry, no e.
	m, _, _ = delShell(Options{}, 100, 30, bobRec)
	feed(m, outboxOf(failed(delOf(1, client.Failed), client.Rejected)))
	keys(m, "up")
	if o := m.selOut(); o == nil || o.keys != "d discard" || o.retry || o.edit {
		t.Errorf("failed: selected %+v", o)
	}
	m, _, _ = delShell(Options{}, 100, 30, bobRec)
	st := delOf(1, client.Sending)
	st.Stalled = true
	feed(m, outboxOf(st))
	keys(m, "up")
	if o := m.selOut(); o == nil || o.keys != "d discard" || o.retry || o.edit || o.words != "deleting: no reply yet" {
		t.Errorf("stalled: selected %+v", o)
	}
}

// C10 (S-M11): a hostile message text drawn dim in B7's bottom row puts
// nothing unsafe on the screen; the marker after it is drawn.
func TestDeleteHostile(t *testing.T) {
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		var f struct {
			Text string `json:"text"`
		}
		if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(h)+`MARK"}`), &f); err != nil {
			t.Fatal(err)
		}
		r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: f.Text}
		show := func(r rec) *Shell {
			m, _, _ := delShell(Options{}, 100, 30, bobRec)
			m.servers[0].saveBases = map[uint64]store.Message{1: {ID: proto.LogID(r.id), Raw: []byte(r.json())}}
			e := delOf(1, client.Queued)
			e.Save.Message = proto.LogID(r.id)
			feed(m, outboxOf(e))
			return m
		}
		m := show(r)
		s := screen(m)
		if !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker on screen for %q:\n%s", h, ansi.Strip(s))
		}
		hostile.Check(t, "delete", s, hostile.Styles(screen(show(rec{id: r.id, from: "ada", name: "Ada", text: "plain"}))))
		checkGrid(t, m, 100, 30)
	}
}

// C11 (B8; UX-N-c): the help lists "Delete your message" only while the
// focused room's server lists edit, and never before its first server
// frame; the selection hint has no `d`.
func TestDeleteHelpGating(t *testing.T) {
	lists := func(m *Shell) bool {
		for _, l := range m.helpRows(80) {
			if strings.Contains(ansi.Strip(l.styled(true, true)), "Delete your message") {
				return true
			}
		}
		return false
	}
	m, _, _ := delShell(Options{}, 100, 30)
	if !lists(m) {
		t.Error("not listed with edit")
	}
	m.servers[0].caps = []string{"rooms"}
	if lists(m) {
		t.Error("listed without edit")
	}
	m.servers[0].hasStatusKnown = false
	m.servers[0].caps = nil
	if lists(m) {
		t.Error("listed before a server frame")
	}
	m, _, _ = delShell(Options{}, 100, 30)
	keys(m, "up", "k")
	if strings.Contains(lastRow(m), "d delete") || strings.Contains(lastRow(m), "d del") {
		t.Errorf("status %q", lastRow(m))
	}
}

// C1, C7, C8 (item 12): the goldens: the confirm at 100 and 44 columns,
// the deleting row, a failed delete's row.
func TestDeleteGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		run  func(m *Shell)
	}{
		{"confirm100", Options{}, 100, 30, deleteOnAda},
		{"confirm44", Options{}, 44, 24, deleteOnAda},
		{"confirm100ascii", Options{ASCII: true, NoColor: true}, 100, 30, deleteOnAda},
		{"deleting100", Options{}, 100, 30, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Queued))) }},
		{"deleting44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Sending))) }},
		{"deletingascii", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Queued))) }},
		{"failed100", Options{}, 100, 30, func(m *Shell) {
			feed(m, outboxOf(failed(delOf(1, client.Failed), client.NoEdit)))
			keys(m, "up", "k")
		}},
		{"failed44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(failed(delOf(1, client.Failed), client.NoEdit))) }},
		{"failedrejected100", Options{}, 100, 30, func(m *Shell) {
			e := failed(delOf(1, client.Failed), client.Rejected)
			e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
			feed(m, outboxOf(e))
			keys(m, "up", "k")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := delShell(tc.o, tc.w, tc.h)
			tc.run(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// A retry on any failed or held row of the queue of a failed delete made as
// another user would send that delete again as you (RetrySend sends every
// failed entry of the queue): no row of the queue offers one meanwhile.
func TestDeleteOtherUserBlocksRetry(t *testing.T) {
	del := failed(delOf(1, client.Failed), client.OtherUser)
	del.Failure.MadeAs = "carol"
	p := failed(post(2, "my words", client.Failed), client.OtherUser)
	p.Failure.MadeAs = "carol"
	sv := failed(saveOf(3, "new words", client.Failed), client.Rejected)
	sv.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	held := post(4, "behind", client.Queued)
	held.Held = true
	for _, tc := range []struct {
		name string
		key  uint64
		keys string
	}{
		{"post", 2, "d discard · e edit"},
		{"held post", 4, "d discard · e edit"},
		{"save", 3, "d discard · e edit again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, _ := delShell(Options{}, 160, 30)
			m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
			feed(m, outboxOf(del, sv, p, held))
			keys(m, "up")
			for range 10 {
				if o := m.selOut(); o != nil && o.e.Key == tc.key {
					break
				}
				keys(m, "k")
			}
			o := m.selOut()
			if o == nil || o.e.Key != tc.key || o.retry || o.keys != tc.keys {
				t.Fatalf("selected %+v", o)
			}
			keys(m, "enter")
			if len(s.retries) != 0 {
				t.Errorf("R retried %v", s.retries)
			}
		})
	}
	// An edit that holds nothing is retried alone, whatever another user's
	// delete says (F4); its row offers its keys (F3).
	t.Run("free save", func(t *testing.T) {
		free := sv
		free.HoldsNothing = true
		m, s, _ := delShell(Options{}, 160, 30)
		m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
		feed(m, outboxOf(del, free))
		keys(m, "up")
		for range 10 {
			if o := m.selOut(); o != nil && o.e.Key == 3 {
				break
			}
			keys(m, "k")
		}
		o := m.selOut()
		if o == nil || !o.retry || !strings.Contains(o.keys, "e edit again") || !strings.Contains(o.keys, "d discard") {
			t.Fatalf("selected %+v", o)
		}
		if m.retryBlocked(0, o.e) {
			t.Error("blocked")
		}
	})
	// Once that delete is discarded, the retry comes back.
	m, s, _ := delShell(Options{}, 160, 30)
	m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	feed(m, outboxOf(sv, p))
	keys(m, "up")
	pressRetry(m)
	if !slices.Equal(s.retries, []uint64{2}) {
		t.Errorf("without the delete: retries %v", s.retries)
	}
}

// N175 (B15): spec 4.4 does not say whose messages a client may save; the
// interim answer is your own only. `e` and `d` on someone else's message
// refuse with their words and call nothing; any other case is left to the
// server's `denied`.
func TestN175_OwnMessagesOnly(t *testing.T) {
	m, _, el := editShell(Options{}, 100, 30)
	keys(m, "up", "e") // bob's message, the newest
	if m.editing() || noteText(m) != "can't edit someone else's message" || len(el.calls) != 0 {
		t.Errorf("e: editing %v, note %q, calls %d", m.editing(), noteText(m), len(el.calls))
	}
	m, _, dl := delShell(Options{}, 100, 30)
	keys(m, "up", "d")
	if m.confirm != nil || noteText(m) != "can't delete someone else's message" || len(dl.calls) != 0 {
		t.Errorf("d: confirm %+v, note %q, calls %d", m.confirm, noteText(m), len(dl.calls))
	}
	keys(m, "y")
	if len(dl.calls) != 0 {
		t.Errorf("d then y: calls %d", len(dl.calls))
	}
}
