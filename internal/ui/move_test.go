package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Move a message (slice M3.5a4, docs/briefs/M3.5a4.md): the menu's move, its
// picker, the moving row, the failure rows, and what shows once it is done.

// mvCall is one MoveMessage call.
type mvCall struct {
	base store.Message
	room string
}

// mvLog records the session's MoveMessage calls.
type mvLog struct {
	calls []mvCall
	order []string
	err   error
}

// mvShell is editShell with the move recorded in place of the session's.
func mvShell(o Options, w, h int, recs ...rec) (*Shell, *outbox, *mvLog) {
	m, s, _ := editShell(o, w, h, recs...)
	l := &mvLog{}
	m.moveSave = func(i int, base store.Message, room string) (uint64, error) {
		if l.err != nil {
			return 0, l.err
		}
		l.calls = append(l.calls, mvCall{base, room})
		l.order = append(l.order, "move")
		return uint64(100 + len(l.calls)), nil
	}
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		l.order = append(l.order, fmt.Sprint("discard ", key))
		return client.OutboxEntry{Key: key}, true // as DiscardSend, with its key
	}
	return m, s, l
}

// mvOf is a move of ada's message to #ops in the outbox.
func mvOf(key uint64, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: st,
		Save: &client.SaveInfo{Kind: client.SaveMove, Message: proto.LogID(adaRec.id), Room: "ops", From: "general"}}
}

// movePick chooses the message menu's `Move to another room` on the selected
// row (M4.1e3, B8); where the menu has no such row, or Enter would retry, it
// runs the action, so that its refusal is still pinned.
func movePick(m *Shell) {
	m.menuEnter = time.Time{} // as time passing: Enter opens a menu again
	if it := m.selItem(); it != nil && !m.retriesAtOnce(it) {
		keys(m, "enter")
		i := slices.IndexFunc(menuWords(m), func(w string) bool { return strings.HasPrefix(w, "Move to another room") })
		if i >= 0 {
			for range m.msgMenu.rows {
				keys(m, "up")
			}
			for range i {
				keys(m, "down")
			}
			keys(m, "enter")
			m.menuEnter = time.Time{}
			return
		}
		if m.msgMenu != nil {
			keys(m, "esc")
		}
	}
	m.notice = nil
	m.do(actMove, "", tea.KeyPressMsg{})
}

// moveOnAda selects ada's message and chooses its move.
func moveOnAda(m *Shell) {
	keys(m, "up", "k")
	movePick(m)
}

// pickOps types the query and presses Enter in the picker.
func pickOps(m *Shell) { keys(m, append(typed("ops"), "enter")...) }

// C1, C4 (B3): the move opens `Move to` over the message's server's rooms and
// threads but its own; typing filters, Up/Down move the ▶, Esc and Ctrl+K
// close it saying nothing and calling nothing.
func TestMovePicker(t *testing.T) {
	for _, w := range []int{100, 44} {
		m, _, l := mvShell(Options{}, w, 24)
		moveOnAda(m)
		if !m.picking() {
			t.Fatalf("width %d: not picking, note %q", w, noteText(m))
		}
		scr := plainScreen(m)
		for _, want := range []string{"Move to", "ops", "deploy friday", "random", "design-reviews", "ada, bob"} {
			if !strings.Contains(scr, want) {
				t.Errorf("width %d: no %q:\n%s", w, want, scr)
			}
		}
		for _, no := range []string{"Go to", "not joined", "general\n"} {
			if strings.Contains(scr, no) {
				t.Errorf("width %d: has %q:\n%s", w, no, scr)
			}
		}
		for _, mt := range m.matches() {
			if mt.row.ref == (roomRef{0, "general"}) || mt.row.ref.srv != 0 || mt.listed {
				t.Errorf("width %d: stop %+v", w, mt.row.ref)
			}
		}
		checkGrid(t, m, w, 24)
		if len(l.calls) != 0 {
			t.Error("a call")
		}
	}
	m, _, l := mvShell(Options{}, 100, 30)
	moveOnAda(m)
	keys(m, typed("rand")...)
	if ms := m.matches(); len(ms) != 1 || ms[0].row.ref.id != "random" || !strings.Contains(plainScreen(m), "Move to rand") {
		t.Errorf("filtered: %d stops", len(ms))
	}
	keys(m, "z", "z")
	if !strings.Contains(plainScreen(m), "no room matches randzz") {
		t.Errorf("no match:\n%s", plainScreen(m))
	}
	keys(m, "esc")
	if m.top() != modeSelection || m.picking() || noteText(m) != "" || len(l.calls) != 0 {
		t.Errorf("esc: mode %v, note %q", m.top(), noteText(m))
	}
	moveOnAda(m)
	first := m.matches()[0].row.ref
	keys(m, "down")
	if m.matches()[m.selIndex(m.matches())].row.ref == first {
		t.Error("down did not move the ▶")
	}
	keys(m, "ctrl+p", "ctrl+n", "up")
	keys(m, "ctrl+k")
	if m.top() != modeSelection || noteText(m) != "" || len(l.calls) != 0 {
		t.Errorf("ctrl+k: mode %v, note %q", m.top(), noteText(m))
	}
	// A new Ctrl+K is the ordinary switcher, with the room.
	keys(m, "ctrl+k")
	if m.picking() || !strings.Contains(plainScreen(m), "Go to") {
		t.Error("the switcher is not the ordinary one")
	}
}

// C2, C3 (B1): each refusal in its order, with its words, changing
// nothing; a live embed, someone else's message and an EDIT mode on
// another message open the picker.
func TestMoveRefusals(t *testing.T) {
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	embed := func(kind string) rec {
		r := adaRec
		r.id = at(4, 14, 22)
		r.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": kind}}}}
		return r
	}
	mayDel := failed(delOf(1, client.Failed), client.Expired)
	mayDel.MayBePosted = true
	for _, tc := range []struct {
		name string
		recs []rec
		sel  []string
		prep func(m *Shell)
		want string // "" for the picker that opens
	}{
		{"unsent post", nil, []string{"up"}, func(m *Shell) { feed(m, outboxOf(post(1, "waiting", client.Queued))) }, "not sent — d discards it"},
		{"save row", nil, []string{"up", "k"}, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }, "not sent — d discards it"},
		{"tombstone", []rec{gone, bobRec}, []string{"up", "k"}, nil, "can't move a deleted message"},
		{"not connected yet", nil, []string{"up", "k"}, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "not connected yet"},
		{"no edit", nil, []string{"up", "k"}, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow moving"},
		{"being edited", nil, []string{"up", "k"}, func(m *Shell) { m.edit = &editDraft{base: store.Message{ID: proto.LogID(adaRec.id)}} }, "finish or Esc the edit first"},
		{"pending edit", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }, "still saving your edit"},
		{"pending delete", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(delOf(1, client.Queued))) }, "still deleting this message"},
		{"pending move", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(mvOf(1, client.Queued))) }, "still moving this message"},
		{"may be deleted", nil, []string{"up", "k", "k"}, func(m *Shell) { feed(m, outboxOf(mayDel)) }, "may be deleted already — d on the row under it discards the delete"},
		{"no other room", nil, []string{"up", "k"}, func(m *Shell) {
			feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}}}})
		}, "no other room to move to"},
		{"append", []rec{embed("append"), bobRec}, []string{"up", "k"}, nil, ""},
		{"terminal", []rec{embed("terminal"), bobRec}, []string{"up", "k"}, nil, ""},
		{"someone else's", nil, []string{"up"}, nil, ""},
		{"edit on another", nil, []string{"up", "k"}, func(m *Shell) { m.edit = &editDraft{base: store.Message{ID: proto.LogID(bobRec.id)}} }, ""},
		{"failed edit", nil, []string{"up", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Rejected)))
		}, ""},
		{"failed delete", nil, []string{"up", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(failed(delOf(1, client.Failed), client.Rejected)))
		}, ""},
		{"failed move", nil, []string{"up", "k", "k"}, func(m *Shell) {
			feed(m, outboxOf(failed(mvOf(1, client.Failed), client.Rejected)))
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := mvShell(Options{}, 100, 30, tc.recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, tc.sel...)
			movePick(m)
			if tc.want == "" {
				if !m.picking() {
					t.Fatalf("no picker; note %q", noteText(m))
				}
				return
			}
			if m.picking() || m.top() != modeSelection || noteText(m) != tc.want || len(l.calls) != 0 || len(m.draft) != 0 {
				t.Errorf("picking %v, mode %v, note %q", m.picking(), m.top(), noteText(m))
			}
		})
	}
}

// C2 (B1): on a notice and on a gap, older and failure row the move does
// nothing and says nothing; on a sent row and a command's row too. The
// unread divider is no row the selection lands on (it is drawn as part of
// the first unread message's lines, partDivider), so a move can never act on
// it.
func TestMoveNothingOnOtherRows(t *testing.T) {
	m, _, _ := mvShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up")
	if it := m.selItem(); it == nil || !it.notice {
		t.Fatalf("notice: selected %+v", it)
	}
	movePick(m)
	if m.picking() || m.top() != modeSelection || noteText(m) != "" {
		t.Errorf("notice: picking %v, mode %v, note %q", m.picking(), m.top(), noteText(m))
	}
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _, _ := mvShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if selKind(m) != k {
			t.Fatalf("row %v: selected %v", k, selKind(m))
		}
		movePick(m)
		if m.picking() || m.top() != modeSelection || noteText(m) != "" {
			t.Errorf("row %v: picking %v, mode %v, note %q", k, m.picking(), m.top(), noteText(m))
		}
	}
	for _, tc := range []struct {
		name string
		ev   tea.Msg
		sent bool
	}{
		{"sent row", serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1,
			Post: client.Post{RoomID: "general", Text: "sent words"}, MessageID: strconv.FormatInt(at(4, 14, 40), 10)}}}}, true},
		{"command row", outboxOf(command(1, "/kick @bob", client.Queued)), false},
	} {
		m, _, l := mvShell(Options{}, 100, 30)
		feed(m, tc.ev)
		keys(m, "up")
		if it := m.selItem(); it == nil || it.out == nil || it.out.sent != tc.sent {
			t.Fatalf("%s: selected %+v", tc.name, it)
		}
		movePick(m)
		if m.picking() || noteText(m) != "" || len(l.calls) != 0 {
			t.Errorf("%s: picking %v, note %q", tc.name, m.picking(), noteText(m))
		}
	}
}

// C5 (B4, B5): Enter calls MoveMessage with the message the move was
// chosen on and the chosen room's ID, after the view has moved; the failed move
// of the message is discarded first, a failed edit stays.
func TestMoveEnter(t *testing.T) {
	m, _, l := mvShell(Options{}, 100, 30)
	moveOnAda(m)
	m.cur = roomRef{0, "random"} // the view moved meanwhile
	pickOps(m)
	if len(l.calls) != 1 || l.calls[0].base.ID != proto.LogID(adaRec.id) || l.calls[0].room != "ops" || m.picking() || noteText(m) != "" {
		t.Fatalf("calls %+v, note %q", l.calls, noteText(m))
	}
	if n := m.servers[0].saveMoves[101]; n != m.fullName(sideRow{ref: roomRef{0, "ops"}}).String() {
		t.Errorf("name %q", n)
	}
	// The ▶ on a thread moves it to the thread's ID.
	m, _, l = mvShell(Options{}, 100, 30)
	moveOnAda(m)
	keys(m, append(typed("deploy"), "enter")...)
	if len(l.calls) != 1 || l.calls[0].room != "o1" {
		t.Errorf("thread: calls %+v", l.calls)
	}
	// B5.
	var s *outbox
	m, s, l = mvShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(mvOf(5, client.Failed), client.Rejected), failed(saveOf(6, "x", client.Failed), client.Rejected)))
	keys(m, "up")
	for m.selItem() != nil && m.selItem().out == nil && m.selItem().row.Msg.ID != proto.LogID(adaRec.id) || m.selItem() != nil && m.selItem().out != nil {
		keys(m, "k")
	}
	movePick(m)
	pickOps(m)
	if !slices.Equal(s.discards, []uint64{5}) || !slices.Equal(l.order, []string{"discard 5", "move"}) {
		t.Errorf("discards %v, order %v", s.discards, l.order)
	}
	// An error from the call is said.
	m, _, l = mvShell(Options{}, 100, 30)
	l.err = fmt.Errorf("boom")
	moveOnAda(m)
	pickOps(m)
	if noteText(m) != "! not moved: boom" {
		t.Errorf("note %q", noteText(m))
	}
}

// C6 (B4): each re-check at Enter, with its words and nothing sent; a
// chosen room gone from the list moves the ▶ to the first room.
func TestMoveRechecks(t *testing.T) {
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		prep func(m *Shell)
		want string
	}{
		{"tombstone now", func(m *Shell) { feed(m, replyView(m, gone, bobRec)) }, "can't move a deleted message"},
		{"another account", func(m *Shell) { m.panes[m.cur].view.You = "carol" }, "nothing sent: you are signed in as another account now"},
		{"edit gone", func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow moving"},
		{"signed out", func(m *Shell) { m.moveSave = nil; m.servers[0].session = nil }, "Example Chat is not signed in: nothing moved"},
		{"signed out, session kept", func(m *Shell) { m.servers[0].signedOut = true }, "Example Chat is not signed in: nothing moved"},
		{"closed", func(m *Shell) { m.servers[0].state = client.Closed }, "Example Chat is not signed in: nothing moved"},
		{"tombstone and another account", func(m *Shell) {
			feed(m, replyView(m, gone, bobRec))
			m.panes[m.cur].view.You = "carol"
		}, "can't move a deleted message"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := mvShell(Options{}, 100, 30)
			moveOnAda(m)
			tc.prep(m)
			pickOps(m)
			got := strings.TrimPrefix(noteText(m), "! ")
			if got != tc.want || len(l.calls) != 0 {
				t.Errorf("note %q, calls %d", noteText(m), len(l.calls))
			}
		})
	}
	m, _, l := mvShell(Options{}, 100, 30)
	moveOnAda(m)
	keys(m, "down", "down", "down", "down", "down")
	chosen, _ := m.switchChosen(m.matches())
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
		{ID: "general", Title: "general", Tracked: true}, {ID: "ops", Title: "ops", Tracked: true}}}})
	keys(m, "enter")
	if !m.picking() || len(l.calls) != 0 {
		t.Fatalf("picking %v, calls %d", m.picking(), len(l.calls))
	}
	if got, _ := m.switchChosen(m.matches()); got.ref.id != "ops" || got == chosen {
		t.Errorf("▶ on %+v", got)
	}
}

// C7 (B6): a pending move draws `moving to #ops…` under the message,
// `(offline)` while queued and not live, with d discard; d discards it;
// the selection stays on the message; the name is the one chosen.
func TestMoveMovingRow(t *testing.T) {
	m, s, _ := mvShell(Options{}, 100, 30)
	moveOnAda(m)
	pickOps(m)
	feed(m, outboxOf(mvOf(101, client.Queued)))
	rows := strings.Split(plainScreen(m), "\n")
	at := -1
	for i, r := range rows {
		if strings.Contains(r, adaRec.text) {
			at = i
		}
	}
	name := m.servers[0].saveMoves[101]
	if at < 0 || !strings.Contains(rows[at+1], "moving to "+name+"…") || strings.Contains(rows[at+1], "offline") || name == "" {
		t.Errorf("name %q, rows:\n%s", name, plainScreen(m))
	}
	if it := m.selItem(); it == nil || it.row.Msg.ID != proto.LogID(adaRec.id) {
		t.Errorf("selection %+v", it)
	}
	// Renamed later: the row keeps the name chosen.
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "general", Title: "general", Tracked: true}, {ID: "ops", Title: "renamed", Tracked: true}}}})
	if !strings.Contains(plainScreen(m), "moving to "+name+"…") {
		t.Errorf("renamed:\n%s", plainScreen(m))
	}
	m.servers[0].state = client.Backoff
	feed(m, outboxOf(mvOf(101, client.Queued)))
	if !strings.Contains(plainScreen(m), "moving to "+name+"… (offline)") {
		t.Errorf("offline:\n%s", plainScreen(m))
	}
	feed(m, outboxOf(mvOf(101, client.Sending)))
	if strings.Contains(plainScreen(m), "offline") {
		t.Errorf("sending:\n%s", plainScreen(m))
	}
	keys(m, "j", "k", "k")
	o := m.selOut()
	if o == nil {
		keys(m, "j")
		o = m.selOut()
	}
	if o == nil || o.keys != "d discard" || o.edit || o.retry {
		t.Fatalf("selected %+v", o)
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{101}) {
		t.Errorf("discards %v", s.discards)
	}
}

// moveRow is the status keys and words of the selected row of entry e
// drawn under ada's message.
func moveRowOf(t *testing.T, m *Shell, e client.OutboxEntry) *outRow {
	t.Helper()
	feed(m, outboxOf(e))
	keys(m, "up")
	for range 4 {
		if o := m.selOut(); o != nil {
			return o
		}
		keys(m, "k")
	}
	t.Fatal("no row selected")
	return nil
}

// C8, C9 (B7): the failure rows, by cause.
func TestMoveFailureRows(t *testing.T) {
	denied := failed(mvOf(1, client.Failed), client.Rejected)
	denied.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "only the author may move it"}
	may := failed(mvOf(1, client.Failed), client.NoEdit)
	may.MayBePosted = true
	otherUser := failed(mvOf(1, client.Failed), client.OtherUser)
	otherUser.Failure.MadeAs = "carol"
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		words string
		keys  string
	}{
		{"changed", failed(mvOf(1, client.Failed), client.Changed), "failed: deleted meanwhile", "d discard"},
		{"noedit", failed(mvOf(1, client.Failed), client.NoEdit), "failed: this server doesn't allow moving now", "d discard"},
		{"noedit may", may, "failed: this server doesn't allow moving now; it may have moved already", "d discard"},
		{"unavailable", failed(mvOf(1, client.Failed), client.Unavailable), "failed: the message is no longer loaded", "d discard"},
		{"denied", denied, "failed: only the author may move it (denied)", "R retry · d discard"},
		{"other user", otherUser, "failed: signed in as another user", "d discard"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := mvShell(Options{}, 160, 30)
			o := moveRowOf(t, m, tc.e)
			if !strings.Contains(o.words, tc.words) || o.keys != tc.keys || o.edit || o.under != true {
				t.Errorf("words %q, keys %q, edit %v", o.words, o.keys, o.edit)
			}
			if strings.Contains(o.keys, "e ") {
				t.Errorf("offers e: %q", o.keys)
			}
		})
	}
	// C9: a failed move made as another user takes the retry from its queue's
	// failed and held rows until it is discarded.
	p := failed(post(2, "my words", client.Failed), client.OtherUser)
	p.Failure.MadeAs = "carol"
	held := post(4, "behind", client.Queued)
	held.Held = true
	sv := failed(saveOf(3, "new words", client.Failed), client.Rejected)
	sv.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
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
			m, _, _ := mvShell(Options{}, 160, 30)
			feed(m, outboxOf(otherUser, sv, p, held))
			for _, e := range m.servers[0].outbox {
				if e.Key == tc.key {
					if o := m.outRowOf(0, e, m.clock()); o.retry || o.keys != tc.keys {
						if e.Save != nil {
							o = m.saveRowOf(0, e, m.clock(), o)
						}
						if o.retry || o.keys != tc.keys {
							t.Errorf("row %d: retry %v, keys %q", tc.key, o.retry, o.keys)
						}
					}
				}
			}
			if !m.retryBlocked(0, m.servers[0].outbox[1]) {
				t.Error("not blocked")
			}
			// Discarded, its entry leaves the outbox: the retry is back.
			feed(m, outboxOf(sv, p, held))
			for _, e := range m.servers[0].outbox {
				if m.retryBlocked(0, e) {
					t.Errorf("row %d still blocked once the move is discarded", e.Key)
				}
			}
		})
	}
}

// C10 (B8): a move whose message the view lacks has its row at the
// bottom with the message's text dim and d discard only.
func TestMoveWithoutMessage(t *testing.T) {
	m, s, _ := mvShell(Options{}, 100, 30, bobRec)
	m.servers[0].saveBases = map[uint64]store.Message{1: {ID: proto.LogID(adaRec.id), Raw: []byte(adaRec.json())}}
	m.servers[0].saveMoves = map[uint64]string{1: "#ops"}
	feed(m, outboxOf(mvOf(1, client.Queued)))
	scr := plainScreen(m)
	if !strings.Contains(scr, adaRec.text) || !strings.Contains(scr, "moving to #ops…") {
		t.Errorf("no row:\n%s", scr)
	}
	keys(m, "up")
	o := m.selOut()
	if o == nil || o.under || o.keys != "d discard" || o.edit {
		t.Fatalf("selected %+v", o)
	}
	keys(m, "e")
	if m.editing() || len(m.draft) != 0 {
		t.Errorf("e: editing %v", m.editing())
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("discards %v", s.discards)
	}
	// A failed one: d discard only.
	m, _, _ = mvShell(Options{}, 100, 30, bobRec)
	feed(m, outboxOf(failed(mvOf(1, client.Failed), client.Rejected)))
	keys(m, "up")
	if o := m.selOut(); o == nil || o.keys != "d discard" || o.retry || o.edit {
		t.Errorf("failed: selected %+v", o)
	}
}

// C11 (S-M11): a hostile room title drawn in the picker, in `moving to …`
// and in `moved to …` puts nothing unsafe on screen; the marker after it
// is drawn.
func TestMoveHostile(t *testing.T) {
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		var f struct {
			Text string `json:"text"`
		}
		if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(h)+`MARK"}`), &f); err != nil {
			t.Fatal(err)
		}
		scene := func(title, stage string) *Shell {
			m, _, _ := mvShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{
				{ID: "general", Title: "general", Tracked: true}, {ID: "ops", Title: title, Tracked: true}}}})
			moveOnAda(m)
			if stage == "picker" {
				return m
			}
			keys(m, "enter")
			feed(m, outboxOf(mvOf(101, client.Queued)))
			if stage == "moved" {
				feed(m, replyView(m, bobRec), outboxOf())
			}
			return m
		}
		for _, stage := range []string{"picker", "moving", "moved"} {
			m := scene(f.Text, stage)
			if !strings.Contains(plainScreen(m), "MARK") {
				t.Errorf("%s: no marker for %q:\n%s", stage, h, plainScreen(m))
			}
			hostile.Check(t, stage, screen(m), hostile.Styles(screen(scene("plain", stage))))
			checkGrid(t, m, 100, 30)
		}
	}
}

// moved runs a move to #ops to its end: the entry leaves the outbox.
func movedShell(t *testing.T, recs ...rec) *Shell {
	t.Helper()
	m, _, _ := mvShell(Options{}, 100, 30, recs...)
	keys(m, "up", "k")
	movePick(m)
	pickOps(m)
	feed(m, outboxOf(mvOf(101, client.Sending)))
	return m
}

// C12 (B9): done, the message leaves the view, the ▶ goes to the nearest
// newer row, and the bar says `moved to #ops`, dim.
func TestMoveDone(t *testing.T) {
	m := movedShell(t)
	name := m.servers[0].saveMoves[101]
	feed(m, replyView(m, bobRec), outboxOf())
	if noteText(m) != "moved to "+name || m.notice.st != stFaint {
		t.Errorf("note %q, style %v", noteText(m), m.notice.st)
	}
	if it := m.selItem(); it == nil || it.row.Msg.ID != proto.LogID(bobRec.id) {
		t.Errorf("selected %+v", it)
	}
	if strings.Contains(plainScreen(m), adaRec.text) || len(m.movedWait) != 0 {
		t.Errorf("still shown:\n%s", plainScreen(m))
	}
	// The newest message moved: the ▶ goes to the nearest older.
	m, _, _ = mvShell(Options{}, 100, 30)
	keys(m, "up")
	movePick(m)
	pickOps(m)
	feed(m, outboxOf(func() client.OutboxEntry {
		e := mvOf(101, client.Sending)
		e.Save.Message = proto.LogID(bobRec.id)
		return e
	}()))
	feed(m, replyView(m, adaRec), outboxOf())
	if it := m.selItem(); it == nil || it.row.Msg.ID != proto.LogID(adaRec.id) || !strings.HasPrefix(noteText(m), "moved to ") {
		t.Errorf("selected %+v, note %q", it, noteText(m))
	}
	// The snapshot comes after the answer: the bar says it when the view
	// loses the message, at the tick.
	m = movedShell(t)
	feed(m, outboxOf())
	if strings.HasPrefix(noteText(m), "moved") || len(m.movedWait) != 1 {
		t.Fatalf("early: note %q, wait %d", noteText(m), len(m.movedWait))
	}
	feed(m, replyView(m, bobRec), movedTick{})
	if noteText(m) != "moved to "+name || len(m.movedWait) != 0 {
		t.Errorf("late: note %q", noteText(m))
	}
	// A failed move whose entry then leaves the outbox (as d discards
	// it) is not done.
	m = movedShell(t)
	feed(m, outboxOf(failed(mvOf(101, client.Failed), client.Rejected)))
	feed(m, outboxOf())
	if noteText(m) != "" || len(m.movedWait) != 0 {
		t.Errorf("failed: note %q", noteText(m))
	}
}

// C12 (B9, B10): the server answered and kept the message where it was:
// the bar warns.
func TestN176_KeptInRoomWarns(t *testing.T) {
	m := movedShell(t)
	feed(m, outboxOf())
	feed(m, movedTick{at: m.movedWait[0].due})
	want := "not moved: the server kept the message in " + m.fullName(sideRow{ref: roomRef{0, "general"}}).String()
	if noteText(m) != want || m.notice.st != stWarn || len(m.movedWait) != 0 {
		t.Errorf("note %q, want %q", noteText(m), want)
	}
	if !strings.Contains(plainScreen(m), adaRec.text) {
		t.Error("the message is gone from the view")
	}
}

// C13 (B11; UX-N-c; M4.1e3, B10): the message menu has its move only where
// the focused room's server lists edit; the selection hint has no `M`.
func TestMoveHelpGating(t *testing.T) {
	// The menu's row is gated (M4.1e3, B10: the help has none).
	lists := func(m *Shell) bool {
		keys(m, "up", "enter")
		defer func() { keys(m, "esc", "esc") }()
		return slices.ContainsFunc(menuWords(m), func(w string) bool { return strings.HasPrefix(w, "Move to another room") })
	}
	m, _, _ := mvShell(Options{}, 100, 30)
	if !lists(m) {
		t.Error("not listed with edit")
	}
	m.servers[0].caps = []string{"rooms"}
	if lists(m) {
		t.Error("listed without edit")
	}
	m, _, _ = mvShell(Options{}, 100, 30)
	keys(m, "up", "k")
	if strings.Contains(lastRow(m), "M move") || strings.Contains(lastRow(m), "M mov") {
		t.Errorf("status %q", lastRow(m))
	}
}

// C14: the move's save is a write in the gate table. That nothing is
// moved while the server is signed out or ended is TestMoveRechecks';
// TestGateWalk and TestGateStubHooks walk the row.
func TestMoveGateRow(t *testing.T) {
	if gateClassOf[gaMoveSave] != gcWrite {
		t.Error("gaMoveSave is not a write")
	}
}

// C1, C7, C8 (item 12): the goldens: the picker at 100 and 44 columns,
// the moving row, a failed move's row.
func TestMoveGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		run  func(m *Shell)
	}{
		{"picker100", Options{}, 100, 30, moveOnAda},
		{"picker44", Options{}, 44, 24, moveOnAda},
		{"picker100ascii", Options{ASCII: true, NoColor: true}, 100, 30, moveOnAda},
		{"moving100", Options{}, 100, 30, func(m *Shell) {
			moveOnAda(m)
			pickOps(m)
			feed(m, outboxOf(mvOf(101, client.Queued)))
		}},
		{"moving44", Options{}, 44, 24, func(m *Shell) {
			moveOnAda(m)
			pickOps(m)
			feed(m, outboxOf(mvOf(101, client.Sending)))
		}},
		{"failed100", Options{}, 100, 30, func(m *Shell) {
			e := failed(mvOf(1, client.Failed), client.Rejected)
			e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "only the author may move it"}
			feed(m, outboxOf(e))
			keys(m, "up", "k")
		}},
		{"failed44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(failed(mvOf(1, client.Failed), client.NoEdit))) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := mvShell(tc.o, tc.w, tc.h)
			tc.run(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// N175 (M3.5a4, B2): a move is tried on anyone's message; the server decides,
// and its refusal ends the move, said in a box, with no row left.
func TestN175_MoveLeftToServer(t *testing.T) {
	m, _, l := mvShell(Options{}, 100, 30)
	keys(m, "up") // bob's message, the newest
	movePick(m)
	if !m.picking() {
		t.Fatalf("no picker; note %q", noteText(m))
	}
	pickOps(m)
	if len(l.calls) != 1 || l.calls[0].base.ID != proto.LogID(bobRec.id) {
		t.Errorf("calls %+v", l.calls)
	}
	mv := mvOf(101, client.Sending)
	mv.Save.Message = proto.LogID(bobRec.id)
	feed(m, outboxOf(mv))
	if !strings.Contains(plainScreen(m), "moving to #ops") {
		t.Fatalf("no waiting row:\n%s", plainScreen(m))
	}
	denied := failed(mv, client.Rejected)
	denied.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "only the author may move it"}
	feed(m, endedMsg(denied))
	got := refusals(m)
	if len(got) != 1 || !strings.HasPrefix(got[0], "not moved to #ops|") || !strings.HasSuffix(got[0], ": only the author may move it") {
		t.Errorf("boxes %q", got)
	}
	if p := plainScreen(m); strings.Contains(p, "moving to") || strings.Contains(p, "failed:") || strings.Contains(p, "unsent") {
		t.Errorf("a row is left:\n%s", p)
	}
}

// The picker under a question (found in the code review): Ctrl+C's quit
// question over the picker keeps it drawn as the picker, `Move to`, not
// the ordinary switcher.
func TestMovePickerUnderQuestion(t *testing.T) {
	m, _, _ := mvShell(Options{}, 100, 30)
	moveOnAda(m)
	feed(m, outboxOf(failed(post(2, "my words", client.Failed), client.Rejected)))
	keys(m, "ctrl+c")
	if !m.asking() {
		t.Fatalf("no question; mode %v", m.top())
	}
	scr := plainScreen(m)
	if !strings.Contains(scr, "Move to") || strings.Contains(scr, "Go to") || strings.Contains(scr, "not joined") {
		t.Errorf("not the picker under the question:\n%s", scr)
	}
	keys(m, "n")
	if !m.picking() {
		t.Errorf("no picker after n; mode %v", m.top())
	}
}

// Each done move waits its own grace (found in the code review): the tick
// of an earlier move does not settle a later one, and a warning is not
// hidden by a later `moved to` (found in the code review).
func TestMoveGraceEach(t *testing.T) {
	t0 := paneNow
	now := t0
	m, _, _ := mvShell(Options{}, 100, 30)
	m.now = func() time.Time { return now }
	mvBob := mvOf(102, client.Sending)
	mvBob.Save.Message = proto.LogID(bobRec.id)
	feed(m, outboxOf(mvOf(101, client.Sending), mvBob))
	feed(m, outboxOf(mvBob)) // ada's is done; its snapshot has not come
	if len(m.movedWait) != 1 {
		t.Fatalf("wait %d", len(m.movedWait))
	}
	first := m.movedWait[0].due
	now = t0.Add(1900 * time.Millisecond)
	feed(m, outboxOf()) // bob's is done too
	feed(m, movedTick{at: first})
	if len(m.movedWait) != 1 || m.movedWait[0].id != proto.LogID(bobRec.id) {
		t.Fatalf("bob's settled early: wait %+v", m.movedWait)
	}
	if !strings.HasPrefix(noteText(m), "not moved: ") {
		t.Errorf("note %q", noteText(m))
	}
	// Both at once: the warning stands, not the `moved to`.
	m, _, _ = mvShell(Options{}, 100, 30)
	feed(m, outboxOf(mvOf(101, client.Sending), mvBob))
	feed(m, outboxOf())
	feed(m, replyView(m, adaRec))
	feed(m, movedTick{at: m.movedWait[0].due})
	if !strings.HasPrefix(noteText(m), "not moved: ") || len(m.movedWait) != 0 {
		t.Errorf("both: note %q", noteText(m))
	}
}

// A done move whose room is no longer the watched one (found in the spec
// review): its pane keeps the view it had, so the bar cannot tell whether
// the message left, and says `moved to`, never N176's warning.
func TestMoveDoneAfterLeaving(t *testing.T) {
	m := movedShell(t)
	name := m.servers[0].saveMoves[101]
	keys(m, "esc", "ctrl+k")
	keys(m, append(typed("random"), "enter")...)
	if m.cur.id != "random" {
		t.Fatalf("in %q", m.cur.id)
	}
	feed(m, outboxOf())
	if noteText(m) != "moved to "+name || len(m.movedWait) != 0 {
		t.Errorf("note %q, wait %d", noteText(m), len(m.movedWait))
	}
}

// A move done while its room is watched, whose grace ends after you
// switched rooms, says `moved to` at its tick, not N176's warning (found
// in the re-check: the unwatched case reached from a waiting note).
func TestMoveDoneThenLeaving(t *testing.T) {
	m := movedShell(t)
	name := m.servers[0].saveMoves[101]
	feed(m, outboxOf())
	if len(m.movedWait) != 1 {
		t.Fatalf("wait %d", len(m.movedWait))
	}
	due := m.movedWait[0].due
	keys(m, "esc", "ctrl+k")
	keys(m, append(typed("random"), "enter")...)
	if m.cur.id != "random" {
		t.Fatalf("in %q", m.cur.id)
	}
	feed(m, movedTick{at: due})
	if noteText(m) != "moved to "+name || m.notice.st != stFaint || len(m.movedWait) != 0 {
		t.Errorf("note %q, wait %d", noteText(m), len(m.movedWait))
	}
}

// A failed move of the message is discarded by `y` as a failed edit or
// delete is (found in the code review): the delete is not held behind it.
func TestMoveFailedDiscardedByDelete(t *testing.T) {
	m, s, l := delShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(mvOf(1, client.Failed), client.Rejected)))
	keys(m, "up")
	for m.selItem() != nil && (m.selItem().out != nil || m.selItem().row.Msg.ID != proto.LogID(adaRec.id)) {
		keys(m, "k")
	}
	keys(m, "d", "y")
	if !slices.Equal(l.order, []string{"discard 1", "delete"}) || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("order %v, note %q", l.order, noteText(m))
	}
}

// A pending move discarded with d is not done when an event the session
// sent before the discard brings it back and the next one lacks it: no
// `not moved` warning and no `moved to` (found in the second code
// review).
func TestMoveDiscardStaleEvent(t *testing.T) {
	m := movedShell(t)
	keys(m, "j")
	if m.selOut() == nil {
		keys(m, "j")
	}
	if o := m.selOut(); o == nil || o.e.Key != 101 {
		t.Fatalf("selected %+v", o)
	}
	step(m, discardWait) // the row came to the selection by itself
	keys(m, "d")
	feed(m, outboxOf(mvOf(101, client.Sending)), outboxOf())
	if len(m.movedWait) != 0 {
		t.Fatalf("waiting %+v", m.movedWait)
	}
	feed(m, movedTick{at: m.clock().Add(movedGrace)})
	if n := noteText(m); strings.HasPrefix(n, "not moved") || strings.HasPrefix(n, "moved to") {
		t.Errorf("note %q", n)
	}
	if len(m.servers[0].discarded) != 0 {
		t.Errorf("discarded kept %v", m.servers[0].discarded)
	}
}
