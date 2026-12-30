package ui

import (
	"maps"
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

// Edit your message (slice M3.5a2, docs/briefs/M3.5a2.md): `e`, the EDIT
// mode, its bar and badge, the save's rows.

// editCall is one call of the session's EditMessage.
type editCall struct {
	base     store.Message
	text     string
	mentions []string
}

type editLog struct {
	calls []editCall
	err   error
}

// editShell is replyShell for the view's you (ada), whose server lists
// edit, with the save recorded in place of the session's.
func editShell(o Options, w, h int, recs ...rec) (*Shell, *outbox, *editLog) {
	m, s := outShell(o, w, h)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command", "edit"}}}})
	if len(recs) == 0 {
		recs = []rec{adaRec, bobRec}
	}
	feed(m, replyView(m, recs...))
	l := &editLog{}
	m.editSave = func(i int, base store.Message, text string, mentions *[]string) (uint64, error) {
		if l.err != nil {
			return 0, l.err
		}
		c := editCall{base: base, text: text}
		if mentions != nil {
			c.mentions = slices.Clone(*mentions)
			if c.mentions == nil {
				c.mentions = []string{}
			}
		}
		l.calls = append(l.calls, c)
		return uint64(len(l.calls)), nil
	}
	return m, s, l
}

// editOnAda selects ada's message (the older of the two) and presses e.
func editOnAda(m *Shell) { keys(m, "up", "k", "e") }

// C1 (B4; UX-4): `e` on your message: the input holds its text, the badge
// is EDIT, the bar is above the input, the hint says Enter save.
func TestEditStarts(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, typed("half a thought")...)
	keys(m, "esc")
	editOnAda(m)
	if m.top() != modeInput || !m.editing() || string(m.draft) != adaRec.text {
		t.Fatalf("mode %v, editing %v, draft %q", m.top(), m.editing(), string(m.draft))
	}
	rows := strings.Split(plainScreen(m), "\n")
	n := len(rows)
	if !strings.Contains(rows[n-1], " EDIT ") || !strings.Contains(rows[n-1], "Enter save · Esc cancel") {
		t.Errorf("status %q", rows[n-1])
	}
	if got := barRow(m); got != "✎ editing your message (Esc cancels)" {
		t.Errorf("bar %q", got)
	}
	if !strings.HasPrefix(rows[n-2], "› "+adaRec.text) || !strings.Contains(rows[n-3], "(Esc cancels)") || !strings.Contains(rows[n-4], "─") {
		t.Errorf("bar not between the rule and the input:\n%s", plainScreen(m))
	}
	checkGrid(t, m, 100, 30)
	// Esc: the draft is back, the input in WRITE.
	keys(m, "esc")
	if m.editing() || string(m.draft) != "half a thought" || barRow(m) != "" || m.top() != modeInput {
		t.Errorf("after Esc: editing %v, draft %q, bar %q", m.editing(), string(m.draft), barRow(m))
	}
	if st := lastRow(m); !strings.Contains(st, " WRITE ") {
		t.Errorf("status %q", st)
	}
}

// C1 (B4): in ASCII mode the bar has no mark.
func TestEditBarASCII(t *testing.T) {
	m, _, _ := editShell(Options{ASCII: true, NoColor: true}, 100, 30)
	editOnAda(m)
	if got := barRow(m); got != "editing your message (Esc cancels)" {
		t.Errorf("bar %q", got)
	}
	m, _, _ = editShell(Options{}, 30, 24)
	editOnAda(m)
	if got := barRow(m); !strings.HasSuffix(got, "(Esc cancels)") || ansi.StringWidth(got) > 30 {
		t.Errorf("narrow bar %q", got)
	}
}

// C2 (B3; S-M11): the text loaded is the source, and has no bidi control or
// escape; the status bar says that characters were removed (F2 of
// fix-edit-load-keeps-tabs).
func TestEditLoadsSource(t *testing.T) {
	md := rec{id: at(4, 14, 22), from: "ada", name: "Ada", markdown: true, text: "a **bold** word and `code`"}
	m, _, _ := editShell(Options{}, 100, 30, md, bobRec)
	editOnAda(m)
	if string(m.draft) != md.text {
		t.Errorf("markdown: draft %q", string(m.draft))
	}
	h := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "x\u202ey\x1b[31mz\u200fw"}
	m, _, _ = editShell(Options{}, 100, 30, h, bobRec)
	editOnAda(m)
	for _, r := range m.draft {
		if r == 0x202e || r == 0x1b || r == 0x200f || r < ' ' && r != '\n' {
			t.Errorf("draft %q holds %U", string(m.draft), r)
		}
	}
	if !m.editing() || noteText(m) != "hidden characters removed" {
		t.Errorf("editing %v, note %q", m.editing(), noteText(m))
	}
}

// C3 (B3): a text longer than the input holds is refused.
func TestEditTooLong(t *testing.T) {
	long := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: strings.Repeat("a", maxDraft+1)}
	m, _, _ := editShell(Options{}, 100, 30, long, bobRec)
	editOnAda(m)
	if m.editing() || m.top() != modeSelection || noteText(m) != "too long to edit here" {
		t.Errorf("editing %v, mode %v, note %q", m.editing(), m.top(), noteText(m))
	}
}

// C4 (B1): each refusal, in its order, with its words, changing nothing.
func TestEditRefusals(t *testing.T) {
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	embed := func(kind string) rec {
		r := adaRec
		r.id = at(4, 14, 22)
		r.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": kind}}}}
		return r
	}
	for _, tc := range []struct {
		name string
		recs []rec
		sel  []string
		prep func(m *Shell)
		want string // "" for an edit that opens
	}{
		{"tombstone", []rec{gone, bobRec}, []string{"up", "k"}, nil, "can't edit a deleted message"},
		{"someone else's", []rec{adaRec, bobRec}, []string{"up"}, nil, "can't edit someone else's message"},
		{"not connected yet", []rec{adaRec, bobRec}, []string{"up", "k"}, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "not connected yet"},
		{"no edit", []rec{adaRec, bobRec}, []string{"up", "k"}, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow editing"},
		{"append", []rec{embed("append"), bobRec}, []string{"up", "k"}, nil, "still streaming; edit when it ends"},
		{"terminal", []rec{embed("terminal"), bobRec}, []string{"up", "k"}, nil, "still streaming; edit when it ends"},
		{"upload", []rec{embed("upload"), bobRec}, []string{"up", "k"}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, l := editShell(Options{}, 100, 30, tc.recs...)
			if tc.prep != nil {
				tc.prep(m)
			}
			keys(m, tc.sel...)
			keys(m, typed("e")...)
			if tc.want == "" {
				if !m.editing() {
					t.Fatalf("no edit; note %q", noteText(m))
				}
				return
			}
			if m.editing() || m.top() != modeSelection || noteText(m) != tc.want || len(m.draft) != 0 || len(l.calls) != 0 {
				t.Errorf("editing %v, mode %v, note %q, draft %q", m.editing(), m.top(), noteText(m), string(m.draft))
			}
		})
	}
	// A server with the capability but a tombstone and someone else's
	// message: the first match wins.
	other := bobRec
	other.log, other.extra = at(4, 14, 41), map[string]any{"deleted": true}
	m, _, _ := editShell(Options{}, 100, 30, adaRec, other)
	keys(m, "up", "e")
	if noteText(m) != "can't edit a deleted message" {
		t.Errorf("note %q", noteText(m))
	}
}

// C4 (B1): on a notice, a state row and a divider `e` does nothing; on an
// unsent post it edits and resends as before.
func TestEditWhereRows(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up", "e")
	if m.editing() || m.top() != modeSelection || noteText(m) != "" {
		t.Errorf("notice: editing %v, mode %v, note %q", m.editing(), m.top(), noteText(m))
	}
	m, _, _ = editShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "up", "e")
	if m.editing() || string(m.draft) != "waiting" || m.top() != modeInput {
		t.Errorf("unsent: editing %v, draft %q, mode %v", m.editing(), string(m.draft), m.top())
	}
}

// saveOf is a pending or failed edit of ada's message.
func saveOf(key uint64, text string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Method: proto.MethodMessage, State: st,
		Save: &client.SaveInfo{Kind: client.SaveEdit, Message: proto.LogID(adaRec.id), Text: text, From: "general"}}
}

func failed(e client.OutboxEntry, c client.FailCause) client.OutboxEntry {
	e.State, e.Failure = client.Failed, &client.Failure{Cause: c}
	return e
}

// C5 (B2): `e` with a save pending says so; with a failed one it acts as
// the row's `e edit again`.
func TestEditPendingAndFailed(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	keys(m, "up", "k", "k", "e") // the save's row is under ada's message
	if m.editing() || noteText(m) != "still saving your edit" {
		t.Errorf("pending: editing %v, note %q", m.editing(), noteText(m))
	}
	m, s, _ := editShell(Options{}, 100, 30)
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return saveOf(key, "my failed words", client.Failed), true
	}
	feed(m, outboxOf(failed(saveOf(1, "my failed words", client.Failed), client.Rejected)))
	keys(m, "up", "k", "k", "e")
	if !m.editing() || string(m.draft) != "my failed words" || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("failed: editing %v, draft %q, discards %v", m.editing(), string(m.draft), s.discards)
	}
	// Changed meanwhile: the message's current text.
	m, s, _ = editShell(Options{}, 100, 30)
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return client.OutboxEntry{}, true
	}
	feed(m, outboxOf(failed(saveOf(1, "my failed words", client.Failed), client.Changed)))
	keys(m, "up", "k", "k", "e")
	if !m.editing() || string(m.draft) != adaRec.text || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("changed: editing %v, draft %q, discards %v", m.editing(), string(m.draft), s.discards)
	}
}

// C6 (B5, B6; UX-4): Esc with the completion popup open closes the popup
// first; the next Esc cancels the edit and brings the draft and its reply
// back.
func TestEditEscape(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("a draft")...)
	reply := m.reply
	keys(m, "shift+up", "k", "e")
	if !m.editing() || m.reply != nil || barRow(m) != "✎ editing your message (Esc cancels)" {
		t.Fatalf("editing %v, reply %v, bar %q", m.editing(), m.reply, barRow(m))
	}
	keys(m, typed(" #")...)
	keys(m, "tab")
	if !m.compShown() {
		t.Fatal("no popup")
	}
	keys(m, "esc")
	if m.compShown() || !m.editing() {
		t.Errorf("first Esc: popup %v, editing %v", m.compShown(), m.editing())
	}
	keys(m, "esc")
	if m.editing() || m.reply != reply || string(m.draft) != "a draft" || m.top() != modeInput {
		t.Errorf("second Esc: editing %v, reply %v, draft %q", m.editing(), m.reply, string(m.draft))
	}
	if got := barRow(m); !strings.Contains(got, "reply to Bob") {
		t.Errorf("bar %q", got)
	}
}

// C7 (B5): the edit stays with its room's draft across a switch away and
// back; the other room's draft is no edit; leaving the room keeps the edit
// and the draft set aside (M4.1a2, B13: a leave takes away its own line
// only).
func TestEditPerRoom(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, typed("aside")...)
	keys(m, "esc", "k", "e")
	keys(m, typed("!")...)
	keys(m, "ctrl+n")
	if m.cur.id == "general" {
		t.Fatal("did not switch")
	}
	if m.editing() || barRow(m) != "" || len(m.draft) != 0 {
		t.Errorf("other room: editing %v, bar %q, draft %q", m.editing(), barRow(m), string(m.draft))
	}
	if st := lastRow(m); !strings.Contains(st, " WRITE ") {
		t.Errorf("status %q", st)
	}
	keys(m, "ctrl+p")
	if m.cur.id != "general" || !m.editing() || string(m.draft) != adaRec.text+"!" {
		t.Fatalf("back: room %q, editing %v, draft %q", m.cur.id, m.editing(), string(m.draft))
	}
	keys(m, "esc")
	if string(m.draft) != "aside" {
		t.Errorf("after Esc: draft %q", string(m.draft))
	}
	// Leaving: the parked draft stays, edit and draft set aside with it.
	keys(m, "esc", "k", "e")
	keys(m, "ctrl+n")
	if d, ok := m.drafts[roomRef{0, "general"}]; !ok || d.edit == nil || string(d.edit.aside.text.draft) != "aside" {
		t.Fatalf("parked %+v", d)
	}
	m.leaveAccepted(roomRef{0, "general"}, "/leave")
	if d, ok := m.drafts[roomRef{0, "general"}]; !ok || d.edit == nil || string(d.edit.aside.text.draft) != "aside" {
		t.Errorf("after leaving, parked %+v", d)
	}
	// The room of the current edit gone: no edit is parked (the draft set
	// aside is: TestEditRoomGoneParksDraft).
	m, _, _ = editShell(Options{}, 100, 30)
	editOnAda(m)
	feed(m, roomsLeave(0, "general"))
	m.swapDraft()
	for ref, d := range m.drafts {
		if d.edit != nil {
			t.Errorf("edit parked in %v", ref)
		}
	}
	if m.edit != nil {
		t.Error("the edit stays in the input")
	}
}

// C8 (B7): Enter on the loaded text leaves the mode and sends nothing;
// with no text it says why and keeps the mode.
func TestEditUnchangedAndEmpty(t *testing.T) {
	m, _, l := editShell(Options{}, 100, 30)
	keys(m, typed("kept")...)
	keys(m, "esc", "k", "e", "enter")
	if m.editing() || len(l.calls) != 0 || string(m.draft) != "kept" {
		t.Errorf("unchanged: editing %v, calls %v, draft %q", m.editing(), l.calls, string(m.draft))
	}
	m, _, l = editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "enter")
	if !m.editing() || len(l.calls) != 0 || noteText(m) != "empty — d on the message deletes it" {
		t.Errorf("empty: editing %v, calls %v, note %q", m.editing(), l.calls, noteText(m))
	}
	// The phone's 44 columns show the hint whole when the bar holds
	// nothing else.
	m, _, _ = editShell(Options{}, 44, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "enter")
	rows := strings.Split(plainScreen(m), "\n")
	if got := strings.TrimSpace(rows[len(rows)-1]); got != "EDIT  empty — d on the message deletes it" {
		t.Errorf("status bar at 44 columns: %q", got)
	}
	m, _, _ = editShell(Options{ASCII: true}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "enter")
	if noteText(m) != "empty - d on the message deletes it" {
		t.Errorf("ascii: note %q", noteText(m))
	}
}

// What the empty hint names: `d` in selection mode asks once Esc has
// ended the edit; with the edit still open (Up) it says to end it.
func TestEditEmptyHintNamesD(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "enter", "up", "k", "d")
	if m.top() != modeSelection || noteText(m) != "finish or Esc the edit first" {
		t.Errorf("edit open: mode %v, note %q", m.top(), noteText(m))
	}
	m, _, _ = editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "enter", "esc", "esc", "k", "d")
	if s := plainScreen(m); m.editing() || !strings.Contains(s, "Delete this message? y/N") {
		t.Errorf("edit ended: editing %v\n%s", m.editing(), s)
	}
}

// C9 (B8, B5): Enter saves with the shown snapshot as the base, the new
// text and the mentions of the new text; the draft and its reply come
// back; the text is not in the input history.
func TestEditSaves(t *testing.T) {
	m, _, l := editShell(Options{}, 100, 30)
	withMembers(m, "bob", "ada")
	keys(m, "up", "r")
	keys(m, typed("aside")...)
	keys(m, "shift+up", "k", "e")
	reply := m.reply
	if reply != nil {
		t.Fatal("reply not set aside")
	}
	keys(m, "ctrl+u")
	keys(m, typed("hi @bob again")...)
	keys(m, "enter")
	if len(l.calls) != 1 {
		t.Fatalf("calls %+v", l.calls)
	}
	c := l.calls[0]
	if c.base.ID != proto.LogID(adaRec.id) || c.base.Log != proto.LogID(adaRec.id) || c.text != "hi @bob again" || !slices.Equal(c.mentions, []string{"bob"}) {
		t.Errorf("call %+v", c)
	}
	if m.editing() || string(m.draft) != "aside" || m.reply == nil || m.reply.id != proto.LogID(bobRec.id) || m.top() != modeInput {
		t.Errorf("after: editing %v, draft %q, reply %v", m.editing(), string(m.draft), m.reply)
	}
	for _, k := range m.history.keys(func(histKey) bool { return true }) {
		for _, h := range m.history.list(k) {
			if strings.Contains(h, "again") {
				t.Errorf("history holds %q", h)
			}
		}
	}
	// No mention: an empty list, which removes them.
	m, _, l = editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, typed("!")...)
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].mentions == nil || len(l.calls[0].mentions) != 0 {
		t.Errorf("calls %+v", l.calls)
	}
	// A refusal keeps the mode.
	m, _, l = editShell(Options{}, 100, 30)
	l.err = client.ErrNoBase
	editOnAda(m)
	keys(m, typed("!")...)
	keys(m, "enter")
	if !m.editing() || !strings.HasPrefix(noteText(m), "! not saved") {
		t.Errorf("editing %v, note %q", m.editing(), noteText(m))
	}
}

// C10 (B9): in EDIT a / line is text.
func TestEditSlashIsText(t *testing.T) {
	m, _, l := editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u")
	keys(m, typed("/help")...)
	if m.compShown() {
		t.Error("the / popup is open")
	}
	if _, _, ok := m.compState(); ok {
		t.Error("the / word is a completion")
	}
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != "/help" {
		t.Fatalf("calls %+v", l.calls)
	}
	m, _, l = editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u")
	keys(m, typed("//x")...)
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != "//x" {
		t.Errorf("calls %+v", l.calls)
	}
	// A line with a break and a command's first line runs nothing.
	m, s, _ := editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u")
	keys(m, typed("/quit")...)
	keys(m, "ctrl+j")
	if len(s.cmds) != 0 || m.top() != modeInput {
		t.Errorf("a command ran: %v", s.cmds)
	}
	// @ completion works.
	m, _, _ = editShell(Options{}, 100, 30)
	withMembers(m, "bob")
	editOnAda(m)
	keys(m, "ctrl+u")
	keys(m, typed("@b")...)
	keys(m, "tab")
	if !m.compShown() {
		t.Error("no @ popup")
	}
}

// C10 (B9): Ctrl+R's choice replaces the edit's text.
func TestEditHistory(t *testing.T) {
	m, _, l := editShell(Options{}, 100, 30)
	keys(m, typed("an earlier line")...)
	keys(m, "enter")
	editOnAda(m)
	keys(m, "ctrl+r", "enter")
	if !m.editing() || string(m.draft) != "an earlier line" {
		t.Fatalf("editing %v, draft %q", m.editing(), string(m.draft))
	}
	keys(m, "enter")
	if len(l.calls) != 1 || l.calls[0].text != "an earlier line" {
		t.Errorf("calls %+v", l.calls)
	}
}

// C11 (B10): a pending save draws a dim row under the message, with the
// server's text kept; offline it says so.
func TestEditSavingRow(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	s := plainScreen(m)
	rows := strings.Split(s, "\n")
	at := -1
	for i, r := range rows {
		if strings.Contains(r, adaRec.text) {
			at = i
		}
	}
	if at < 0 || !strings.Contains(rows[at+1], "saving…") || strings.Contains(s, "new words") {
		t.Errorf("rows:\n%s", s)
	}
	m.servers[0].state = client.Backoff
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	if !strings.Contains(plainScreen(m), "saving… (offline)") {
		t.Errorf("offline:\n%s", plainScreen(m))
	}
	// Selected: its keys are d discard, and d discards it.
	m, s2, _ := editShell(Options{}, 100, 30)
	feed(m, outboxOf(saveOf(1, "new words", client.Sending)))
	keys(m, "up", "k")
	if o := m.selOut(); o == nil || o.keys != "d discard" {
		t.Fatalf("selected %+v", o)
	}
	keys(m, "d")
	if !slices.Equal(s2.discards, []uint64{1}) {
		t.Errorf("discards %v", s2.discards)
	}
}

// C12 (B11): the failure rows and keys.
func TestEditFailureRows(t *testing.T) {
	deleted := adaRec
	deleted.log, deleted.extra = at(4, 14, 40), map[string]any{"deleted": true}
	flaky := failed(saveOf(1, "x", client.Failed), client.Rejected)
	flaky.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
	may := failed(saveOf(1, "x", client.Failed), client.NoEdit)
	may.MayBePosted = true
	for _, tc := range []struct {
		name  string
		e     client.OutboxEntry
		recs  []rec
		words string
		keys  string
	}{
		{"changed", failed(saveOf(1, "x", client.Failed), client.Changed), nil, "failed: changed meanwhile — e edit again · d discard", "e edit again · d discard"},
		{"deleted", failed(saveOf(1, "x", client.Failed), client.Changed), []rec{deleted, bobRec}, "failed: deleted meanwhile", "d discard"},
		{"noedit", failed(saveOf(1, "x", client.Failed), client.NoEdit), nil, "failed: this server doesn't allow editing now", "d discard"},
		{"noedit may", may, nil, "failed: this server doesn't allow editing now; it may have saved already", "d discard"},
		{"unavailable", failed(saveOf(1, "x", client.Failed), client.Unavailable), nil, "failed: the message is no longer loaded", "d discard"},
		{"rejected", flaky, nil, "failed: no (denied)", "R retry · d discard · e edit again"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := editShell(Options{}, 100, 30, tc.recs...)
			feed(m, outboxOf(tc.e))
			if !strings.Contains(plainScreen(m), tc.words) {
				t.Errorf("no row %q:\n%s", tc.words, plainScreen(m))
			}
			keys(m, "up", "k")
			o := m.selOut()
			if o == nil || o.keys != tc.keys {
				t.Fatalf("selected %+v", o)
			}
			if !strings.Contains(lastRow(m), barKeys(tc.keys, tc.e)) {
				t.Errorf("status %q", lastRow(m))
			}
		})
	}
	// `e edit again` discards the failed save first and opens on the text
	// B11 names; Enter retries the other causes.
	m, s, _ := editShell(Options{}, 100, 30)
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return client.OutboxEntry{}, true
	}
	feed(m, outboxOf(flaky))
	keys(m, "up", "k", "e")
	if !m.editing() || string(m.draft) != "x" || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("editing %v, draft %q, discards %v", m.editing(), string(m.draft), s.discards)
	}
	m, s, _ = editShell(Options{}, 100, 30)
	m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	feed(m, outboxOf(flaky))
	keys(m, "up", "k", "enter")
	if !slices.Equal(s.retries, []uint64{1}) {
		t.Errorf("retries %v", s.retries)
	}
	m, s, _ = editShell(Options{}, 100, 30)
	m.retrySend = func(i int, key uint64, _ client.RetryFor) bool { s.retries = append(s.retries, key); return true }
	feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.NoEdit)))
	keys(m, "up", "k", "enter")
	if len(s.retries) != 0 {
		t.Errorf("R retried a NoEdit: %v", s.retries)
	}
}

// C13 (B12): a save whose message the view lacks has its row at the
// bottom, the edit's text dim; `e` puts the text in the input, `d` discards.
func TestEditSaveWithoutMessage(t *testing.T) {
	shell := func() (*Shell, *outbox) {
		m, s, _ := editShell(Options{}, 100, 30, bobRec)
		m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
			s.discards = append(s.discards, key)
			return client.OutboxEntry{}, true
		}
		return m, s
	}
	m, s := shell()
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	scr := plainScreen(m)
	if !strings.Contains(scr, "new words") || !strings.Contains(scr, "queued") && !strings.Contains(scr, "saving…") {
		t.Errorf("no row:\n%s", scr)
	}
	keys(m, "up")
	o := m.selOut()
	if o == nil || o.under || o.keys != "d discard · e edit" {
		t.Fatalf("selected %+v", o)
	}
	// A pending one: `e` puts its text into the input.
	keys(m, "e")
	if m.editing() || string(m.draft) != "new words" || m.top() != modeInput || !slices.Equal(s.discards, []uint64{1}) {
		t.Errorf("pending: editing %v, draft %q, mode %v, discards %v", m.editing(), string(m.draft), m.top(), s.discards)
	}
	// Unavailable (the session no longer holds the message) and a server
	// error: `e` keeps the text too.
	for _, c := range []client.FailCause{client.Unavailable, client.Rejected} {
		m, s := shell()
		feed(m, outboxOf(failed(saveOf(1, "new words", client.Failed), c)))
		keys(m, "up")
		if o := m.selOut(); o == nil || !o.edit || !strings.Contains(o.keys, "e edit") {
			t.Fatalf("cause %v: selected %+v", c, o)
		}
		keys(m, "e")
		if m.editing() || string(m.draft) != "new words" || m.top() != modeInput || !slices.Equal(s.discards, []uint64{1}) {
			t.Errorf("cause %v: editing %v, draft %q, mode %v, discards %v", c, m.editing(), string(m.draft), m.top(), s.discards)
		}
	}
	// A save text starting with / is a message's: it goes back as //.
	m, _ = shell()
	feed(m, outboxOf(saveOf(1, "/x is a path", client.Queued)))
	keys(m, "up", "e")
	if string(m.draft) != "//x is a path" {
		t.Errorf("slash: draft %q", string(m.draft))
	}
}

// C14 (B13): a save counts as unsent, and in the quit question.
func TestEditSaveCountsUnsent(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	if n, _, _, _ := m.unsent(); n != 1 {
		t.Errorf("unsent %d", n)
	}
	if !strings.Contains(plainScreen(m), "1 unsent") {
		t.Errorf("no count:\n%s", plainScreen(m))
	}
	keys(m, "ctrl+c")
	if m.confirm == nil || !strings.Contains(m.confirm.question, "quit and drop 1 unsent") {
		t.Errorf("question %+v", m.confirm)
	}
}

// C15 (B14; UX-N-c): the help lists "Edit unsent message" always and "Edit
// your message" only while the focused room's server lists edit.
func TestEditHelpGating(t *testing.T) {
	names := func(m *Shell) []string {
		var out []string
		for _, l := range m.helpRows(80) {
			if s := ansi.Strip(l.styled(true, true)); strings.Contains(s, "Edit unsent message") || strings.Contains(s, "Edit your message") {
				out = append(out, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "e")))
			}
		}
		return out
	}
	m, _, _ := editShell(Options{}, 100, 30)
	if got := names(m); !slices.Equal(got, []string{"Edit unsent message", "Edit your message"}) {
		t.Errorf("with edit: %q", got)
	}
	m.servers[0].caps = []string{"rooms"}
	if got := names(m); !slices.Equal(got, []string{"Edit unsent message"}) {
		t.Errorf("without edit: %q", got)
	}
	m.servers[0].hasStatusKnown = false
	m.servers[0].caps = nil
	if got := names(m); !slices.Equal(got, []string{"Edit unsent message"}) {
		t.Errorf("before a server frame: %q", got)
	}
	var all []string
	for _, g := range helpGroups() {
		for _, e := range g.entries {
			if (e.name == "Edit unsent message" || e.name == "Edit your message") && e.keys[0].key == "e" {
				all = append(all, e.name)
			}
		}
	}
	if !slices.Equal(all, []string{"Edit unsent message", "Edit your message"}) {
		t.Errorf("all: %q", all)
	}
}

// C16 (B15): the selection hint on a message has no `e edit`.
func TestEditNoHint(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, "up", "k")
	if strings.Contains(lastRow(m), "e edit") {
		t.Errorf("status %q", lastRow(m))
	}
}

// C17 (S-M11): a hostile message text loaded by `e` puts nothing unsafe in
// the input or on the screen; the marker after it is drawn.
func TestEditHostile(t *testing.T) {
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		var f struct {
			Text string `json:"text"`
		}
		if err := proto.Unmarshal([]byte(`{"text":"`+hostile.JSON(h)+`MARK"}`), &f); err != nil {
			t.Fatal(err)
		}
		r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: f.Text}
		m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
		editOnAda(m)
		if !m.editing() {
			t.Fatalf("no edit for %q", h)
		}
		if !strings.Contains(string(m.draft), "MARK") {
			t.Errorf("marker lost: %q", string(m.draft))
		}
		s := screen(m)
		if !strings.Contains(ansi.Strip(s), "MARK") {
			t.Errorf("no marker on screen:\n%s", ansi.Strip(s))
		}
		// The note (F2) is drawn in the warning style: the baseline has it.
		plain := screen(func() *Shell {
			m, _, _ := editShell(Options{}, 100, 30)
			editOnAda(m)
			m.say("hidden characters removed", stWarn)
			return m
		}())
		hostile.Check(t, "edit", s, hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
	}
}

// C18 (item 12; UX-4; B4): the goldens: the EDIT bar and badge at 100 and
// 44 columns, without color and in ASCII mode; the saving row; the changed
// meanwhile row.
func TestEditGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		run  func(m *Shell)
	}{
		{"bar100", Options{}, 100, 30, editOnAda},
		{"bar44", Options{}, 44, 24, editOnAda},
		{"bar100nocolor", Options{NoColor: true}, 100, 30, editOnAda},
		{"bar44nocolor", Options{NoColor: true}, 44, 24, editOnAda},
		{"bar100ascii", Options{ASCII: true, NoColor: true}, 100, 30, editOnAda},
		{"bar44ascii", Options{ASCII: true, NoColor: true}, 44, 24, editOnAda},
		{"saving100", Options{}, 100, 30, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Queued))) }},
		{"saving44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Sending))) }},
		{"savingascii", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { feed(m, outboxOf(saveOf(1, "new words", client.Sending))) }},
		{"changed100", Options{}, 100, 30, func(m *Shell) {
			feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Changed)))
			keys(m, "up", "k")
		}},
		{"changed44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Changed))) }},
		{"changedascii", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Changed))) }},
		{"bottom100", Options{}, 100, 30, func(m *Shell) {
			feed(m, replyView(m, bobRec))
			feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := editShell(tc.o, tc.w, tc.h)
			tc.run(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C4 (B1): on the view's state rows (gap, older, failure) `e` does nothing
// and says nothing. The "new messages" divider is drawn above an item and
// is no row the selection reaches (TestReplyWhereRows).
func TestEditStateRows(t *testing.T) {
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _, l := editShell(Options{}, 100, 30, adaRec)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if selKind(m) != k {
			t.Fatalf("kind %v: selected %v", k, selKind(m))
		}
		keys(m, "e")
		if m.editing() || m.top() != modeSelection || noteText(m) != "" || len(l.calls) != 0 {
			t.Errorf("kind %v: editing %v, mode %v, note %q", k, m.editing(), m.top(), noteText(m))
		}
	}
}

// Fix of the M3.5a2 spec review (§4.8.6): a terminal embed stays in the
// message with its kept output once the output ends; only one without
// output (waiting for its writer, or live at its url) refuses `e`.
func TestEditTerminalEnded(t *testing.T) {
	term := func(f map[string]any) rec {
		r := adaRec
		r.id = at(4, 14, 22)
		e := map[string]any{"embed_id": "embed_1", "kind": "terminal"}
		for k, v := range f {
			e[k] = v
		}
		r.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{e}}}
		return r
	}
	for _, tc := range []struct {
		name string
		f    map[string]any
		want bool // the edit opens
	}{
		{"waiting", nil, false},
		{"live", map[string]any{"url": "https://chat.example/t/p3Wn9d"}, false},
		{"ended", map[string]any{"output": "ok\r\n"}, true},
		{"ended empty", map[string]any{"output": ""}, true},
		// Spec 4.8.6: live while it has its url, output or not (the
		// second code review).
		{"url and output", map[string]any{"url": "https://chat.example/t/p3Wn9d", "output": "ok\r\n"}, false},
	} {
		m, _, _ := editShell(Options{}, 100, 30, term(tc.f), bobRec)
		editOnAda(m)
		if m.editing() != tc.want {
			t.Errorf("%s: editing %v, note %q", tc.name, m.editing(), noteText(m))
		}
	}
}

// Fix of the M3.5a2 code review: `e edit again` on a failed save puts your
// failed text back; Enter with it as it is saves it (B11), by the row's
// key and by `e` on the message (B2).
func TestEditAgainSavesUnchanged(t *testing.T) {
	for _, sel := range [][]string{{"up", "k", "e"}, {"up", "k", "k", "e"}} {
		m, s, l := editShell(Options{}, 100, 30)
		m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
			s.discards = append(s.discards, key)
			return client.OutboxEntry{}, true
		}
		e := failed(saveOf(1, "my failed words", client.Failed), client.Rejected)
		e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
		feed(m, outboxOf(e))
		keys(m, sel...)
		if !m.editing() || string(m.draft) != "my failed words" {
			t.Fatalf("%v: editing %v, draft %q", sel, m.editing(), string(m.draft))
		}
		keys(m, "enter")
		if len(l.calls) != 1 || l.calls[0].text != "my failed words" {
			t.Errorf("%v: calls %+v", sel, l.calls)
		}
	}
}

// Fix of the M3.5a2 code and spec reviews (B1): `e edit again` on a failed
// save is refused as `e` on the message is, before the save is discarded.
func TestEditAgainRefused(t *testing.T) {
	live := adaRec
	live.id = at(4, 14, 22) // outShell's view parsed at(4, 14, 21) already
	live.extra = map[string]any{"body": map[string]any{"text": adaRec.text, "embeds": []any{map[string]any{"embed_id": "embed_1", "kind": "append"}}}}
	gone := adaRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	for _, tc := range []struct {
		name string
		recs []rec
		prep func(m *Shell)
		want string
	}{
		{"streaming", []rec{live, bobRec}, nil, "still streaming; edit when it ends"},
		{"no edit", nil, func(m *Shell) { m.servers[0].caps = []string{"rooms"} }, "this server doesn't allow editing"},
		{"not connected", nil, func(m *Shell) { m.servers[0].hasStatusKnown = false }, "not connected yet"},
		{"tombstone", []rec{gone, bobRec}, nil, "can't edit a deleted message"},
	} {
		m, s, _ := editShell(Options{}, 100, 30, tc.recs...)
		m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
			s.discards = append(s.discards, key)
			return client.OutboxEntry{}, true
		}
		e := failed(saveOf(1, "x", client.Failed), client.Rejected)
		e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
		if len(tc.recs) > 0 {
			e.Save.Message = proto.LogID(tc.recs[0].id)
		}
		feed(m, outboxOf(e))
		keys(m, "up", "k")
		if o := m.selOut(); o == nil || !o.edit || o.under != true {
			t.Fatalf("%s: selected %+v", tc.name, o)
		}
		if tc.prep != nil {
			tc.prep(m)
		}
		keys(m, "e")
		if m.editing() || noteText(m) != tc.want || len(s.discards) != 0 {
			t.Errorf("%s: editing %v, note %q, discards %v", tc.name, m.editing(), noteText(m), s.discards)
		}
	}
	// Made as another user: someone else's message now.
	m, s, _ := editShell(Options{}, 100, 30)
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return client.OutboxEntry{}, true
	}
	cy := rec{id: at(4, 14, 22), from: "cy", name: "Cy", text: "mine before"}
	feed(m, replyView(m, cy, bobRec))
	e := failed(saveOf(1, "x", client.Failed), client.OtherUser)
	e.Failure.MadeAs, e.Save.Message = "cy", proto.LogID(cy.id)
	feed(m, outboxOf(e))
	// The row offers no `e` (TestEditOtherUserRowNoEdit); `e` on the
	// message, which would act as it, is refused.
	keys(m, "up", "k", "k", "e")
	if m.editing() || noteText(m) != "can't edit someone else's message" || len(s.discards) != 0 {
		t.Errorf("other user: editing %v, note %q, discards %v", m.editing(), noteText(m), s.discards)
	}
}

// Fix of the M3.5a2 code review (nit): `e edit again` on a save the server
// may have saved says so.
func TestEditAgainMayHaveSaved(t *testing.T) {
	m, s, _ := editShell(Options{}, 100, 30)
	e := failed(saveOf(1, "x", client.Failed), client.Expired)
	e.MayBePosted = true
	m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
		s.discards = append(s.discards, key)
		return e, true
	}
	feed(m, outboxOf(e))
	keys(m, "up", "k", "e")
	if !m.editing() || noteText(m) != "it may have saved: check the message before saving again" {
		t.Errorf("editing %v, note %q", m.editing(), noteText(m))
	}
}

// Fix of the M3.5a2 code review (B5): the room of the current edit gone
// from the list (here the server's room list leaving it): the edit ends
// and the draft it set aside is parked, as a reply's is. Changes the edit
// held are not kept, and the status bar says so (the second code review);
// an unchanged edit ends with nothing said.
func TestEditRoomGoneParksDraft(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"", ""},
		{" and more", "your edit in general ended, not saved"},
	} {
		m, _, _ := editShell(Options{}, 100, 30)
		keys(m, typed("half a thought")...)
		keys(m, "esc")
		editOnAda(m)
		keys(m, typed(tc.typed)...)
		m.notice = nil
		feed(m, roomsLeave(0, "general"))
		m.swapDraft()
		if m.edit != nil {
			t.Errorf("%q: the edit stays in the input", tc.typed)
		}
		d, ok := m.drafts[roomRef{0, "general"}]
		if !ok || d.edit != nil || string(d.text.draft) != "half a thought" {
			t.Errorf("%q: parked %+v", tc.typed, d)
		}
		if got := noteText(m); got != tc.want {
			t.Errorf("%q: note %q", tc.typed, got)
		}
	}
}

// Fix of the M3.5a2 code review (B5, N6): text typed where there was no
// room, going with the view to a room with a parked edit, ends that edit
// and joins the draft it set aside; never the message's text.
func TestEditPlaceholderTextEndsParkedEdit(t *testing.T) {
	for _, editText := range []string{adaRec.text, ""} {
		m, _, _ := editShell(Options{}, 100, 30)
		gen := roomRef{0, "general"}
		m.drafts = map[roomRef]draftState{gen: {text: textOf([]rune(editText)), edit: &editDraft{loaded: adaRec.text, aside: draftState{text: textOf([]rune("aside"))}}}}
		m.draftAt, m.draft, m.edit = roomRef{0, ""}, []rune("hello"), nil
		m.swapDraft()
		if m.edit != nil || string(m.draft) != "aside\nhello" {
			t.Errorf("%q: edit %v, draft %q", editText, m.edit != nil, string(m.draft))
		}
		if _, ok := m.drafts[gen]; ok {
			t.Errorf("%q: still parked", editText)
		}
	}
}

// Fix of the M3.5a2 code review (B9, C10): in the EDIT mode a `/` line is
// message text for the mentions drawn and for the `@` popup too.
func TestEditSlashLineMentions(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "/kick @stranger @bob"}
	m, _, _ := editShell(Options{}, 100, 30, r, bobRec)
	withMembers(m, "bob", "ada")
	editOnAda(m)
	if sp := m.mentionSpans(m.draft); len(sp) != 1 || string(m.draft[sp[0].from:sp[0].to]) != "@bob" {
		t.Errorf("spans %+v of %q", sp, string(m.draft))
	}
	r.text = "/nick ok @bo"
	m, _, _ = editShell(Options{}, 100, 30, r, bobRec)
	editOnAda(m)
	if !m.personLine() {
		t.Error("no @ popup in an edit of a /nick line")
	}
}

// Fix of the M3.5a2 code review: a save drawn under its message is no row
// Up reaches first: Up selects the newest message, and the input has no
// `↑ retry or discard`.
func TestEditSaveUnderNotAtBottom(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	feed(m, outboxOf(failed(saveOf(1, "x", client.Failed), client.Changed)))
	if m.outAttention() {
		t.Error("attention for a save under its message")
	}
	keys(m, "up")
	if it := m.selItem(); it == nil || it.out != nil || it.userID != "bob" {
		t.Errorf("selected %+v", m.selItem())
	}
}

// Fix of the M3.5a2 code review (B10): the save's row comes right under
// its message, before a state row that follows it.
func TestEditSaveRowBeforeStateRow(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	v := viewOf(adaRec, bobRec)
	v.RoomID = m.cur.id
	v.Rows = slices.Insert(v.Rows, 1, client.ViewRow{Row: store.Row{Kind: store.RowGap}})
	feed(m, serverMsg{0, v})
	feed(m, outboxOf(saveOf(1, "new words", client.Queued)))
	rows := strings.Split(plainScreen(m), "\n")
	for i, r := range rows {
		if strings.Contains(r, adaRec.text) {
			if i+1 >= len(rows) || !strings.Contains(rows[i+1], "saving…") {
				t.Errorf("not under the message:\n%s", plainScreen(m))
			}
			return
		}
	}
	t.Errorf("no message:\n%s", plainScreen(m))
}

// Fix of the M3.5a2 code review (nit, B1): `e` and `r` with an edit open
// say why they do nothing.
func TestEditBusyKeys(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	editOnAda(m)
	keys(m, "ctrl+u", "up")
	if m.top() != modeSelection {
		t.Fatalf("mode %v", m.top())
	}
	keys(m, "e")
	if noteText(m) != "finish or Esc the edit first" {
		t.Errorf("e: note %q", noteText(m))
	}
	keys(m, "r")
	if noteText(m) != "finish or Esc the edit first" || m.reply != nil {
		t.Errorf("r: note %q", noteText(m))
	}
}

// Fix of the M3.5a2 code review (nit, B5): a /join line that runs while an
// edit set it aside does not come back after the edit.
func TestEditJoinLineAside(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	keys(m, typed("/join #ops")...)
	m.comp.closed = true // the / popup
	keys(m, "esc", "k", "e")
	m.joinAccepted(joinWait{ref: m.cur, text: "/join #ops"})
	if !m.editing() || string(m.draft) != adaRec.text {
		t.Fatalf("editing %v, draft %q", m.editing(), string(m.draft))
	}
	keys(m, "esc")
	if len(m.draft) != 0 {
		t.Errorf("draft %q", string(m.draft))
	}
}

// N174: an edit's mentions are those of its new text (B8): a user the
// snapshot listed whose token the text lacks is not in the save's list.
func TestN174_EditMentionsFromNewText(t *testing.T) {
	r := rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "ping @bob", mentions: []string{"bob", "cy"}}
	m, _, l := editShell(Options{}, 100, 30, r, bobRec)
	withMembers(m, "bob", "ada", "cy")
	editOnAda(m)
	keys(m, typed("!")...)
	keys(m, "enter")
	if len(l.calls) != 1 || !slices.Equal(l.calls[0].mentions, []string{"bob"}) {
		t.Errorf("calls %+v", l.calls)
	}
}

// Fix of the M3.5a2 re-check (B5): an /add-server line that ran is
// stripped from the draft an edit set aside, the current edit's or one
// parked in another room, and in the room a placeholder line went to; the
// edit's own text is kept.
func TestEditAddServerLineAside(t *testing.T) {
	const line = "/add-server chat.example.org"
	gen, ops, none := roomRef{0, "general"}, roomRef{0, "ops"}, roomRef{0, ""}
	// The current edit: a joined draft keeps its head.
	m, _, _ := editShell(Options{}, 100, 30)
	m.edit = &editDraft{loaded: adaRec.text, aside: draftState{text: textOf([]rune("keep\n" + line))}}
	m.draft = []rune("changed words")
	m.addDone(&addLine{text: line, at: m.draftAt}, -1, SignInOutcome{})
	if !m.editing() || string(m.edit.aside.text.draft) != "keep" || string(m.draft) != "changed words" {
		t.Errorf("current: editing %v, aside %q, draft %q", m.editing(), string(m.edit.aside.text.draft), string(m.draft))
	}
	// An edit parked in another room.
	m, _, _ = editShell(Options{}, 100, 30)
	m.drafts = map[roomRef]draftState{ops: {text: textOf([]rune("parked words")), edit: &editDraft{aside: draftState{text: textOf([]rune(line))}}}}
	m.addDone(&addLine{text: line, at: ops}, -1, SignInOutcome{})
	if d := m.drafts[ops]; d.edit == nil || len(d.edit.aside.text.draft) != 0 || string(d.text.draft) != "parked words" {
		t.Errorf("parked: %+v", d)
	}
	// Typed in a placeholder pane, gone with the view to a room whose
	// parked edit then set it aside: the second room tried.
	m, _, _ = editShell(Options{}, 100, 30)
	m.draftWent.from, m.draftWent.to = none, gen
	m.drafts = map[roomRef]draftState{gen: {text: textOf([]rune("parked words")), edit: &editDraft{aside: draftState{text: textOf([]rune("keep\n" + line))}}}}
	m.draftAt = ops
	m.addDone(&addLine{text: line, at: none}, -1, SignInOutcome{})
	if d := m.drafts[gen]; d.edit == nil || string(d.edit.aside.text.draft) != "keep" || string(d.text.draft) != "parked words" {
		t.Errorf("went: %+v", d)
	}
}

// Fix of the M3.5a2 re-check (B5): a /join line that runs while an edit
// parked in another room holds it aside does not come back after it.
func TestEditJoinLineAsideParked(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	ops := roomRef{0, "ops"}
	m.drafts = map[roomRef]draftState{ops: {text: textOf([]rune("parked words")), edit: &editDraft{aside: draftState{text: textOf([]rune("/join #x"))}}}}
	m.joinAccepted(joinWait{ref: ops, text: "/join #x"})
	if d := m.drafts[ops]; d.edit == nil || len(d.edit.aside.text.draft) != 0 || string(d.text.draft) != "parked words" {
		t.Errorf("parked: %+v", d)
	}
}

// Fix of the M3.5a2 re-check (B12, N4): `e` on a bottom save that may still
// be saved, or may have been, says so with the text back in the input; a
// stalled and a rate-limited one offer `e` too.
func TestEditSaveToDraftMayHave(t *testing.T) {
	for _, tc := range []struct {
		name string
		e    client.OutboxEntry
		keys string
		want string
	}{
		{"written", saveOf(1, "new words", client.Unconfirmed), "d discard · e edit",
			"back in the input; it may still be saved: check the message before saving again"},
		{"stalled", func() client.OutboxEntry {
			e := saveOf(1, "new words", client.Sending)
			e.Stalled = true
			return e
		}(), "R retry · d discard · e edit",
			"back in the input; it may still be saved: check the message before saving again"},
		{"rate limited", func() client.OutboxEntry {
			e := saveOf(1, "new words", client.Queued)
			e.RetryAt = time.Now().Add(time.Hour)
			return e
		}(), "d discard · e edit", ""},
		{"may have", func() client.OutboxEntry {
			e := failed(saveOf(1, "new words", client.Failed), client.Expired)
			e.MayBePosted = true
			return e
		}(), "", "back in the input; it may have saved: check the message before saving again"},
	} {
		m, s, _ := editShell(Options{}, 100, 30, bobRec)
		m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
			s.discards = append(s.discards, key)
			return tc.e, true
		}
		feed(m, outboxOf(tc.e))
		keys(m, "up")
		o := m.selOut()
		if o == nil || o.under || !o.edit || tc.keys != "" && o.keys != tc.keys {
			t.Fatalf("%s: selected %+v", tc.name, o)
		}
		keys(m, "e")
		if m.editing() || string(m.draft) != "new words" || !slices.Equal(s.discards, []uint64{1}) {
			t.Errorf("%s: editing %v, draft %q, discards %v", tc.name, m.editing(), string(m.draft), s.discards)
		}
		if got := noteText(m); tc.want != "" && got != tc.want {
			t.Errorf("%s: note %q", tc.name, got)
		}
	}
}

// Fix of the M3.5a2 re-check (B11, B1): a save made as another user, under
// its message, offers no `e edit again`, which only ever refuses there.
func TestEditOtherUserRowNoEdit(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	cy := rec{id: at(4, 14, 22), from: "cy", name: "Cy", text: "mine before"}
	feed(m, replyView(m, cy, bobRec))
	e := failed(saveOf(1, "x", client.Failed), client.OtherUser)
	e.Failure.MadeAs, e.Save.Message = "cy", proto.LogID(cy.id)
	feed(m, outboxOf(e))
	keys(m, "up", "k")
	o := m.selOut()
	if o == nil || !o.under || o.edit || strings.Contains(o.keys, "e edit") || !strings.Contains(o.keys, "R send as @") {
		t.Errorf("selected %+v", o)
	}
}

// Fix of the M3.5a2 re-check (B5): a parked edit with changes, ended by text
// typed where there was no room, says so; one without changes says nothing.
func TestEditPlaceholderEndSays(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"changed words", "your edit in #general ended, not saved"},
		{adaRec.text, ""},
	} {
		m, _, _ := editShell(Options{}, 100, 30)
		gen := roomRef{0, "general"}
		m.drafts = map[roomRef]draftState{gen: {text: textOf([]rune(tc.text)), edit: &editDraft{loaded: adaRec.text, aside: draftState{text: textOf([]rune("aside"))}}}}
		m.draftAt, m.draft, m.edit, m.notice = roomRef{0, ""}, []rune("hello"), nil, nil
		m.swapDraft()
		if got := noteText(m); got != tc.want {
			t.Errorf("%q: note %q", tc.text, got)
		}
	}
}

// Fix of the M3.5a2 second code review (B8, B11): `e edit again` on a
// failed save keeps the base your text was written against, so a change
// made on another device after the failure is still told as changed
// meanwhile; after a change meanwhile, the edit's base is the message as
// it is now. By the row's key and by `e` on the message (B2).
func TestEditAgainKeepsBase(t *testing.T) {
	phone := adaRec
	phone.log, phone.text = at(4, 14, 40), "words from the phone"
	for _, sel := range [][]string{{"up", "k", "e"}, {"up", "k", "k", "e"}} {
		for _, cause := range []client.FailCause{client.Rejected, client.Changed} {
			m, s, l := editShell(Options{}, 100, 30)
			m.discard = func(i int, key uint64) (client.OutboxEntry, bool) {
				s.discards = append(s.discards, key)
				return client.OutboxEntry{}, true
			}
			editOnAda(m)
			keys(m, typed(" and more")...)
			keys(m, "enter")
			if len(l.calls) != 1 {
				t.Fatalf("calls %+v", l.calls)
			}
			first := l.calls[0].base
			e := failed(saveOf(1, adaRec.text+" and more", client.Failed), cause)
			e.Failure.Err = &proto.Error{Code: proto.CodeDenied, Message: "no"}
			feed(m, outboxOf(e))
			feed(m, replyView(m, phone, bobRec))
			keys(m, sel...)
			if !m.editing() {
				t.Fatalf("%v %v: not editing, note %q", sel, cause, noteText(m))
			}
			keys(m, typed("!")...)
			keys(m, "enter")
			if len(l.calls) != 2 {
				t.Fatalf("%v %v: calls %+v", sel, cause, l.calls)
			}
			want := first.Log
			if cause == client.Changed {
				want = proto.LogID(phone.log)
			}
			if got := l.calls[1].base.Log; got != want || first.Log == proto.LogID(phone.log) {
				t.Errorf("%v %v: base log %v, want %v (first %v)", sel, cause, got, want, first.Log)
			}
		}
	}
}

// saveBaseKeys are server 0's save bases, by key.
func saveBaseKeys(m *Shell) []uint64 {
	return slices.Sorted(maps.Keys(m.servers[0].saveBases))
}

// Fix of the re-check of the M3.5a2 fixes: a save's base goes when its
// entry leaves the outbox, by an OutboxChanged without it or by dropOut;
// one the outbox has not shown yet survives an event sent before the
// save, and goes once a later entry shows the event came after it.
func TestEditSaveBasesPruned(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	s := &m.servers[0]
	s.saveBases = map[uint64]store.Message{1: {}, 2: {}, 3: {}}
	feed(m, outboxOf(saveOf(1, "a", client.Queued), saveOf(2, "b", client.Queued), saveOf(3, "c", client.Queued)))
	if got := saveBaseKeys(m); !slices.Equal(got, []uint64{1, 2, 3}) {
		t.Fatalf("all shown: bases %v", got)
	}
	feed(m, outboxOf(saveOf(2, "b", client.Queued), saveOf(3, "c", client.Queued)))
	if got := saveBaseKeys(m); !slices.Equal(got, []uint64{2, 3}) {
		t.Errorf("1 left the outbox: bases %v", got)
	}
	m.dropOut(0, 2)
	if got := saveBaseKeys(m); !slices.Equal(got, []uint64{3}) {
		t.Errorf("2 dropped: bases %v", got)
	}
	// 5 is saved; the next events were sent before it.
	s.saveBases[5] = store.Message{}
	feed(m, outboxOf(saveOf(3, "c", client.Queued), post(4, "older", client.Queued)))
	if got := saveBaseKeys(m); !slices.Equal(got, []uint64{3, 5}) {
		t.Errorf("an event before 5: bases %v", got)
	}
	feed(m, outboxOf())
	if got := saveBaseKeys(m); !slices.Equal(got, []uint64{5}) {
		t.Errorf("an empty event: bases %v", got)
	}
	// 5 came and went between two events: 6 says this one came after it.
	feed(m, outboxOf(post(6, "newer", client.Queued)))
	if got := saveBaseKeys(m); len(got) != 0 {
		t.Errorf("an event after 5: bases %v", got)
	}
}

// Fix of the re-check of the M3.5a2 fixes: the old user's save bases go
// with their outbox, at a sign-in as another user and when the new
// session cannot take the outbox over; the new session's keys start
// again, so a kept base would be taken for the new user's save's.
func TestEditSaveBasesDroppedWithTheOutbox(t *testing.T) {
	m, _, _ := editShell(Options{}, 100, 30)
	s := &m.servers[0]
	s.saveBases = map[uint64]store.Message{1: {}}
	s.homes = map[store.LogID]string{1: "ops"}
	s.session = ended(t, s.addr)
	next := ended(t, s.addr)
	m.dropOtherUsers(0, Server{Address: s.addr, Session: next}, SignInOutcome{User: &proto.User{UserID: "zed"}})
	if len(s.saveBases) != 0 {
		t.Errorf("another user: bases %v", saveBaseKeys(m))
	}
	if len(s.homes) != 0 {
		t.Errorf("another user: rooms %v", s.homes)
	}

	m, _, _ = editShell(Options{}, 100, 30)
	s = &m.servers[0]
	s.saveBases = map[uint64]store.Message{1: {}}
	s.homes = map[store.LogID]string{1: "ops"}
	s.session = ended(t, s.addr)
	next, err := client.New(client.Config{Address: s.addr})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.SetName("x"); err != nil {
		t.Fatal(err)
	}
	m.connect(0, Server{Address: s.addr, Session: next}) // Adopt after Send fails
	if !strings.Contains(noteText(m), "could not be kept") {
		t.Fatalf("Adopt did not fail: bar %q", noteText(m))
	}
	if len(s.saveBases) != 0 {
		t.Errorf("not taken over: bases %v", saveBaseKeys(m))
	}
	if len(s.homes) != 0 {
		t.Errorf("not taken over: rooms %v", s.homes)
	}
}

// Enter in the EDIT mode on a server that can take no write now (signed
// out with its session kept, or closed) saves nothing, as the delete's y
// says nothing deleted there.
func TestEditSaveSignedOut(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"signed out, session kept": func(m *Shell) { m.servers[0].signedOut = true },
		"closed":                   func(m *Shell) { m.servers[0].state = client.Closed },
	} {
		m, _, l := editShell(Options{}, 100, 30)
		editOnAda(m)
		keys(m, "ctrl+u")
		keys(m, typed("new words")...)
		set(m)
		keys(m, "enter")
		if len(l.calls) != 0 || !strings.Contains(noteText(m), "Example Chat is not signed in: nothing saved") {
			t.Errorf("%s: calls %+v, note %q", name, l.calls, noteText(m))
		}
	}
}
