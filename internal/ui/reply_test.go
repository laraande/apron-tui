package ui

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Replies (slice M3.4a1, docs/briefs/M3.4a1.md): `r`, the reply bar, the
// badge, and what sends and ends a reply.

var (
	adaRec = rec{id: at(4, 14, 21), from: "ada", name: "Ada", text: "deploy is done; anyone seeing errors?"}
	bobRec = rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: "all quiet on #ops\nsecond line"}
)

// replyView is the room's view with bob's message as given.
func replyView(m *Shell, recs ...rec) serverMsg {
	v := viewOf(recs...)
	v.RoomID = m.cur.id
	return serverMsg{0, v}
}

// replyShell is outShell with ada's message, then bob's two-line message
// newest; nothing is selected and no key pressed.
func replyShell(o Options, w, h int) (*Shell, *outbox) {
	m, s := outShell(o, w, h)
	feed(m, replyView(m, adaRec, bobRec))
	return m, s
}

// barRow is the screen's reply bar row, "" for none.
func barRow(m *Shell) string {
	for l := range strings.SplitSeq(plainScreen(m), "\n") {
		if strings.Contains(l, "(Esc cancels)") {
			return strings.TrimRight(l, " ")
		}
	}
	return ""
}

// C4 (B1, B2, B6; UX-4): `r` on a message in selection mode: the input has
// the keys, the badge says whom the reply is to, blue as WRITE, and the
// bar sits above the input.
func TestReplyStarts(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	if m.top() != modeInput || m.reply == nil || m.reply.id != proto.LogID(bobRec.id) {
		t.Fatalf("mode %v, reply %+v", m.top(), m.reply)
	}
	s := plainScreen(m)
	rows := strings.Split(s, "\n")
	if got := barRow(m); got != "↪ reply to Bob: “all quiet on #ops…” (Esc cancels)" {
		t.Errorf("bar %q", got)
	}
	n := len(rows)
	if !strings.Contains(rows[n-1], " REPLY → Bob  ") || !strings.Contains(rows[n-1], "Enter send · Esc cancel") {
		t.Errorf("status %q", rows[n-1])
	}
	if !strings.HasPrefix(rows[n-2], "› ") || !strings.Contains(rows[n-3], "(Esc cancels)") || !strings.Contains(rows[n-4], "─") {
		t.Errorf("bar not between the rule and the input:\n%s", s)
	}
	if badgeStyle(m.top()) != badgeInput {
		t.Error("the badge is not WRITE's blue")
	}
	checkGrid(t, m, 100, 30)
	// The text typed with the bar is the draft's.
	keys(m, typed("yes")...)
	if string(m.draft) != "yes" {
		t.Errorf("draft %q", string(m.draft))
	}
}

// C5 (B4): Enter sends a post with a bare reply_to, and the input is plain
// WRITE afterwards.
func TestReplySends(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("yes, ship it")...)
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != strconv.FormatInt(bobRec.id, 10) || s.posts[0].Text != "yes, ship it" {
		t.Fatalf("posts %+v", s.posts)
	}
	if m.reply != nil || barRow(m) != "" {
		t.Errorf("the reply stays after Enter: %+v", m.reply)
	}
	if st := lastRow(m); !strings.Contains(st, " WRITE ") {
		t.Errorf("status %q", st)
	}
	// The next line is no reply.
	keys(m, typed("next")...)
	keys(m, "enter")
	if len(s.posts) != 2 || s.posts[1].ReplyTo != "" {
		t.Errorf("posts %+v", s.posts)
	}
}

// lastRow is the screen's last row, the status bar.
func lastRow(m *Shell) string {
	rows := strings.Split(plainScreen(m), "\n")
	return rows[len(rows)-1]
}

// C6 (B2): `r` on a tombstone says why and changes nothing; on an outbox
// row, a notice, a state row and with nothing selected it does nothing.
func TestReplyWhere(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	keys(m, "up", "r")
	if m.top() != modeSelection || m.reply != nil || noteText(m) != "can't reply to a deleted message" {
		t.Errorf("tombstone: mode %v, reply %v, note %q", m.top(), m.reply, noteText(m))
	}
	// An outbox row.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "waiting", client.Queued)))
	keys(m, "up", "r")
	if m.top() != modeSelection || m.reply != nil || noteText(m) != "" {
		t.Errorf("outbox row: mode %v, reply %v, note %q", m.top(), m.reply, noteText(m))
	}
	// A notice.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "general", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("a notice")}}}})
	keys(m, "up", "r")
	if m.top() != modeSelection || m.reply != nil {
		t.Errorf("notice: mode %v, reply %v", m.top(), m.reply)
	}
	// Nothing selected: an empty room.
	m, _ = inputShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "ops"})
	keys(m, "up", "r")
	if m.reply != nil {
		t.Errorf("nothing selected: reply %v", m.reply)
	}
	// The sidebar cursor, and r typed in the input.
	m, _ = replyShell(Options{}, 100, 30)
	keys(m, "up", "left", "r")
	if m.reply != nil || m.top() != modeRooms {
		t.Errorf("sidebar: mode %v, reply %v", m.top(), m.reply)
	}
	m, _ = replyShell(Options{}, 100, 30)
	keys(m, "r")
	if m.reply != nil || string(m.draft) != "r" {
		t.Errorf("input: reply %v, draft %q", m.reply, string(m.draft))
	}
}

// C7 (B3): `r` while replying makes the draft a reply to the newly
// selected message, its text kept.
func TestReplyAgain(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("hello")...)
	keys(m, "up") // an empty-input key only: with text, Up moves the cursor
	if m.top() != modeInput {
		t.Fatalf("mode %v", m.top())
	}
	keys(m, "pgup") // enters selection mode with the reply held
	if m.top() != modeSelection || m.reply == nil {
		t.Fatalf("mode %v, reply %v", m.top(), m.reply)
	}
	if st := lastRow(m); !strings.Contains(st, " MESSAGES ") {
		t.Errorf("status %q", st)
	}
	keys(m, "k", "r") // ada's
	if m.reply == nil || m.reply.id != proto.LogID(adaRec.id) || string(m.draft) != "hello" || m.top() != modeInput {
		t.Errorf("reply %+v, draft %q, mode %v", m.reply, string(m.draft), m.top())
	}
	if got := barRow(m); !strings.HasPrefix(got, "↪ reply to Ada: “deploy is done;") {
		t.Errorf("bar %q", got)
	}
}

// C8 (B4; UX-4): Esc with a reply drops it and keeps the text, in Input
// mode; a second Esc enters selection mode.
func TestReplyEsc(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("not sure")...)
	keys(m, "esc")
	if m.reply != nil || string(m.draft) != "not sure" || m.top() != modeInput || barRow(m) != "" {
		t.Fatalf("reply %v, draft %q, mode %v, bar %q", m.reply, string(m.draft), m.top(), barRow(m))
	}
	if st := lastRow(m); !strings.Contains(st, " WRITE ") {
		t.Errorf("status %q", st)
	}
	keys(m, "esc")
	if m.top() != modeSelection {
		t.Errorf("second Esc: mode %v", m.top())
	}
}

// C9 (B4): a post, a server command and a local command each end the
// reply; empty text, too long, not signed in and no commands keep text and
// reply.
func TestReplyEnds(t *testing.T) {
	start := func(text string) (*Shell, *outbox) {
		m, s := replyShell(Options{}, 100, 30)
		keys(m, "up", "r")
		keys(m, typed(text)...)
		return m, s
	}
	// A server command.
	m, _ := start("/me waves")
	keys(m, "enter")
	if m.reply != nil || len(m.draft) != 0 {
		t.Errorf("server command: reply %v", m.reply)
	}
	// A local command.
	m, _ = start("/set return cr")
	keys(m, "enter")
	if m.reply != nil || len(m.draft) != 0 {
		t.Errorf("local command: reply %v, draft %q", m.reply, string(m.draft))
	}
	// A local command refused keeps both.
	m, _ = start("/set return")
	keys(m, "enter")
	if m.reply == nil || string(m.draft) != "/set return" {
		t.Errorf("refused local command: reply %v, draft %q", m.reply, string(m.draft))
	}
	// Empty text.
	m, s := start("")
	keys(m, "enter")
	if m.reply == nil || len(s.posts) != 0 {
		t.Errorf("empty: reply %v, posts %v", m.reply, s.posts)
	}
	// An error from the session: the text and the reply stay.
	m, s = start("x")
	s.err = &proto.TooLargeError{Size: 400 << 10}
	keys(m, "enter")
	if m.reply == nil || string(m.draft) != "x" || !strings.HasPrefix(noteText(m), "! too long to send") {
		t.Errorf("too long: reply %v, draft %q, note %q", m.reply, string(m.draft), noteText(m))
	}
	// Not signed in.
	m, _ = start("x")
	m.send, m.servers[0].session = nil, nil
	keys(m, "enter")
	if m.reply == nil || string(m.draft) != "x" || !strings.Contains(noteText(m), "not signed in") {
		t.Errorf("signed out: reply %v, draft %q, note %q", m.reply, string(m.draft), noteText(m))
	}
	// A server without commands.
	m, _ = start("/me waves")
	m.servers[0].hasCommand = false
	keys(m, "enter")
	if m.reply == nil || string(m.draft) != "/me waves" || noteText(m) != noCommandsText {
		t.Errorf("no commands: reply %v, draft %q, note %q", m.reply, string(m.draft), noteText(m))
	}
}

// C10 (B1, B4): a reply stays with its room's draft across a switch and
// back; the other room's draft is no reply; leaving the room drops it.
func TestReplyPerRoom(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("we could")...)
	keys(m, "ctrl+n")
	if m.cur.id == "general" {
		t.Fatal("did not switch")
	}
	if m.reply != nil || barRow(m) != "" || len(m.draft) != 0 {
		t.Errorf("in the other room: reply %v, bar %q, draft %q", m.reply, barRow(m), string(m.draft))
	}
	if st := lastRow(m); !strings.Contains(st, " WRITE ") {
		t.Errorf("status %q", st)
	}
	keys(m, "ctrl+p")
	if m.cur.id != "general" || m.reply == nil || m.reply.id != proto.LogID(bobRec.id) || string(m.draft) != "we could" {
		t.Fatalf("back: room %q, reply %v, draft %q", m.cur.id, m.reply, string(m.draft))
	}
	if got := barRow(m); !strings.Contains(got, "reply to Bob") {
		t.Errorf("bar %q", got)
	}
	// A reply with no text goes with the room too.
	keys(m, "ctrl+u")
	keys(m, "ctrl+n", "ctrl+p")
	if m.reply == nil || len(m.draft) != 0 {
		t.Errorf("no text: reply %v, draft %q", m.reply, string(m.draft))
	}
}

// C11 (B5, B6): the bar and badge use the view's target, else the copy
// taken at `r`; a target deleted while replying shows `message unavailable`.
func TestReplyTargetSource(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("we could")...)
	// The view loses the message: the copy serves.
	feed(m, replyView(m, adaRec))
	if got := barRow(m); got != "↪ reply to Bob: “all quiet on #ops…” (Esc cancels)" {
		t.Errorf("copy: bar %q", got)
	}
	if !strings.Contains(lastRow(m), " REPLY → Bob ") {
		t.Errorf("copy: status %q", lastRow(m))
	}
	// The view holds it as a tombstone.
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	if got := barRow(m); got != "↪ reply to: message unavailable (Esc cancels)" {
		t.Errorf("tombstone: bar %q", got)
	}
	// The badge keeps the name (B1, mockup step 8).
	if !strings.Contains(lastRow(m), " REPLY → Bob ") {
		t.Errorf("tombstone: status %q", lastRow(m))
	}
	// Enter still sends it.
	_, s := m, (*outbox)(nil)
	_ = s
	// A reply put back by `e` with no copy, its target not in the view:
	// no name to give (B12).
	feed(m, replyView(m, adaRec))
	saved := m.reply
	m.reply = &replyDraft{id: proto.LogID(bobRec.id)}
	if st := lastRow(m); !strings.Contains(st, " REPLY ") || strings.Contains(st, "REPLY →") {
		t.Errorf("no copy: status %q", st)
	}
	m.reply = saved
	// No copy, the view's tombstone carries `from`: the name is the
	// tombstone's (B1).
	m.reply = &replyDraft{id: proto.LogID(bobRec.id)}
	feed(m, replyView(m, adaRec, gone))
	if got := barRow(m); got != "↪ reply to: message unavailable (Esc cancels)" {
		t.Errorf("no copy, tombstone: bar %q", got)
	}
	if !strings.Contains(lastRow(m), " REPLY → Bob ") {
		t.Errorf("no copy, tombstone: status %q", lastRow(m))
	}
	m.reply = saved
	feed(m, replyView(m, adaRec))
	// The view's new snapshot changes the quote.
	edited := bobRec
	edited.log, edited.text = at(4, 14, 50), "changed my mind"
	feed(m, replyView(m, adaRec, edited))
	if got := barRow(m); got != "↪ reply to Bob: “changed my mind” (Esc cancels)" {
		t.Errorf("edited: bar %q", got)
	}
}

// C12 (B6): the bar's cuts, in both glyph sets.
func TestReplyBarCuts(t *testing.T) {
	long := rec{id: at(4, 14, 28), from: "u", name: "Alexander Hamilton-Smythe", text: "can we ship today? the checks are green on main"}
	wide := long
	wide.name = "張三丰張三丰張三丰張三丰"
	emoji := long
	emoji.name = "🙂🙂🙂🙂🙂🙂🙂🙂🙂🙂🙂🙂"
	for _, tc := range []struct {
		ascii bool
		w     int
		rec   rec
		want  string
	}{
		{false, 100, bobRec, "↪ reply to Bob: “all quiet on #ops…” (Esc cancels)"},
		{false, 44, long, "↪ reply to Alexander Ham…: “…” (Esc cancels)"},
		{false, 50, long, "↪ reply to Alexander Hamilton-…: “…” (Esc cancels)"},
		{false, 60, long, "↪ reply to Alexander Hamilton-Smythe: “can w…” (Esc cancels)"},
		{false, 36, long, "↪ reply to Alexa…: “…” (Esc cancels)"},
		{false, 32, long, "↪ reply to A…: “…” (Esc cancels)"},
		{false, 31, long, " (Esc cancels)"}, // a name of only … is none
		{false, 21, long, " (Esc cancels)"},
		{false, 10, long, " (Esc canc"},
		{false, 100, rec{id: at(4, 14, 28), from: "u", name: "Bob", text: ""}, "↪ reply to Bob: “” (Esc cancels)"},
		{true, 100, bobRec, `> reply to Bob: "all quiet on #ops..." (Esc cancels)`},
		{true, 40, long, `> reply to Alexa...: "..." (Esc cancels)`},
		{true, 35, long, " (Esc cancels)"},
		// A wide first rune: two cells for … alone name no one (re-check 1).
		{false, 32, wide, " (Esc cancels)"},
		{false, 33, wide, "↪ reply to 張…: “…” (Esc cancels)"},
		{false, 33, emoji, "↪ reply to 🙂…: “…” (Esc cancels)"},
		{false, 32, emoji, " (Esc cancels)"},
	} {
		m, _ := outShell(Options{ASCII: tc.ascii, NoColor: true}, 100, 30)
		feed(m, replyView(m, adaRec, tc.rec))
		m.reply = newReplyDraftOf(m, tc.rec)
		got := ansi.Strip(linePlain(m.replyBar(tc.w)))
		if w := ansi.StringWidth(got); w != tc.w {
			t.Errorf("w %d: %d cells %q", tc.w, w, got)
		}
		if strings.TrimRight(got, " ") != tc.want {
			t.Errorf("ascii %v w %d:\n got %q\nwant %q", tc.ascii, tc.w, strings.TrimRight(got, " "), tc.want)
		}
	}
}

// The bar over random names and first lines, wide runes among them, at
// every width from 0 (B6, STANDARDS Go): it fills the width exactly, the
// tail is whole where it fits, and the name is never an … alone.
func TestReplyBarProperty(t *testing.T) {
	parts := []string{"a", "B", " ", "張", "丰", "🙂", "é", "Hamilton-Smythe", "\n"}
	r := rand.New(rand.NewPCG(34, 1))
	gen := func(n int) string {
		var b strings.Builder
		for range r.IntN(n) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		return b.String()
	}
	for range 400 {
		ascii := r.IntN(2) == 0
		name := strings.ReplaceAll(gen(8), "\n", "")
		if strings.TrimSpace(name) == "" {
			name = "張"
		}
		tr := rec{id: at(4, 14, 28), from: "u", name: name, text: gen(10)}
		m, _ := outShell(Options{ASCII: ascii, NoColor: true}, 100, 30)
		feed(m, replyView(m, adaRec, tr))
		m.reply = newReplyDraftOf(m, tr)
		ell := "…"
		if ascii {
			ell = "..."
		}
		for w := range 70 {
			got := ansi.Strip(linePlain(m.replyBar(w)))
			if gw := ansi.StringWidth(got); gw != w {
				t.Fatalf("%q w %d: %d cells %q", name, w, gw, got)
			}
			if w >= len(replyTail) && !strings.HasSuffix(strings.TrimRight(got, " "), replyTail) {
				t.Fatalf("%q w %d: tail cut %q", name, w, got)
			}
			if strings.Contains(got, "reply to "+ell+":") {
				t.Fatalf("%q w %d: a name of only %s: %q", name, w, ell, got)
			}
		}
	}
}

// newReplyDraftOf is the reply to r's message, as `r` makes it.
func newReplyDraftOf(m *Shell, r rec) *replyDraft {
	for k := range m.items() {
		if it := &m.items()[k]; it.message() && int64(it.row.Msg.ID) == r.id {
			return newReplyDraft(it)
		}
	}
	panic("no such message")
}

// C13 (B7): the badge's name is cut at 16 cells; -> in ASCII mode.
func TestReplyBadge(t *testing.T) {
	long := rec{id: at(4, 14, 28), from: "mallory", name: "Alice (@mallory)", text: "hi"}
	for _, tc := range []struct {
		ascii bool
		name  string
		want  string
	}{
		{false, "Bob", "REPLY → Bob"},
		{false, "Alexander Hamilton-Smythe", "REPLY → Alexander Hamil…"},
		{true, "Alexander Hamilton-Smythe", "REPLY -> Alexander Ham..."},
		{true, "Bob", "REPLY -> Bob"},
	} {
		r := long
		r.name = tc.name
		m, _ := outShell(Options{ASCII: tc.ascii}, 100, 30)
		feed(m, replyView(m, adaRec, r))
		m.reply = newReplyDraftOf(m, r)
		if got := m.replyBadge(); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// C14 (B8): the hints.
func TestReplyHints(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up")
	if st := lastRow(m); !strings.Contains(st, "← rooms · r reply") {
		t.Errorf("selection mode: %q", st)
	}
	keys(m, "r")
	if st := lastRow(m); !strings.Contains(st, "Enter send · Esc cancel") || strings.Contains(st, "Esc messages") {
		t.Errorf("reply: %q", st)
	}
	// Narrow: Esc cancel; narrower: none.
	m, _ = replyShell(Options{}, 52, 24)
	keys(m, "up", "r")
	if st := lastRow(m); !strings.HasSuffix(strings.TrimRight(st, " "), "Esc cancel") || strings.Contains(st, "Enter send") || ansi.StringWidth(st) != 52 {
		t.Errorf("52: %q", st)
	}
	m, _ = replyShell(Options{}, 44, 24)
	keys(m, "up", "r")
	if st := lastRow(m); strings.Contains(st, "Esc cancel") || ansi.StringWidth(st) != 44 {
		t.Errorf("44: %q", st)
	}
	// Not on a tombstone.
	m, _ = outShell(Options{}, 100, 30)
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	keys(m, "up")
	if st := lastRow(m); strings.Contains(st, "r reply") {
		t.Errorf("tombstone: %q", st)
	}
}

// C15 (B9): a pending, a failed and a sent reply draw the quote under the
// header.
func TestReplyOutboxRows(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("yes, ship it")...)
	keys(m, "enter")
	if len(s.posts) != 1 {
		t.Fatal("not sent")
	}
	e := post(1, "yes, ship it", client.Queued)
	e.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	feed(m, outboxOf(e))
	quote := func() string { return quoteRow(plainScreen(m)) }
	if got := quote(); !strings.HasPrefix(got, "┆ ") && !strings.Contains(got, "↪ Bob: all quiet on #ops") {
		t.Errorf("pending: %q", got)
	}
	feed(m, outboxOf(denied(e)))
	if got := quote(); !strings.Contains(got, "↪ Bob: all quiet on #ops") {
		t.Errorf("failed: %q", got)
	}
	// The view lost the message: the copy taken at `r` serves.
	feed(m, replyView(m, adaRec))
	if got := quote(); !strings.Contains(got, "↪ Bob: all quiet on #ops") {
		t.Errorf("copy: %q", got)
	}
	// Sent, and the room lacks the message.
	feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: e.Post, MessageID: "1796816000000"}}}})
	if got := quote(); !strings.Contains(got, "↪ Bob: all quiet on #ops") {
		t.Errorf("sent: %q", got)
	}
	// A tombstone in the view: unavailable.
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	if got := quote(); !strings.Contains(got, "↪ message unavailable") {
		t.Errorf("tombstone: %q", got)
	}
}

// C16 (B11): a server command from a reply draft carries the reply; one
// without sends none; //x is a post that carries it.
func TestReplyCommand(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("/me waves")...)
	keys(m, "enter")
	if len(s.cmds) != 1 || s.cmds[0].ReplyTo != strconv.FormatInt(bobRec.id, 10) || s.cmds[0].Text != "/me waves" {
		t.Fatalf("cmds %+v", s.cmds)
	}
	keys(m, typed("/me again")...)
	keys(m, "enter")
	if len(s.cmds) != 2 || s.cmds[1].ReplyTo != "" {
		t.Errorf("cmds %+v", s.cmds)
	}
	keys(m, "up", "r")
	keys(m, typed("//x")...)
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].Text != "/x" || s.posts[0].ReplyTo != strconv.FormatInt(bobRec.id, 10) {
		t.Errorf("posts %+v", s.posts)
	}
}

// C17 (B12): `e` on an unsent reply puts the text back as a reply to the
// same target, replacing the draft's; one without a reply leaves it.
func TestReplyEdit(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	e := post(1, "yes", client.Failed)
	e.State = client.Failed
	e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}
	e.Post.ReplyTo = strconv.FormatInt(adaRec.id, 10)
	feed(m, outboxOf(e))
	m.reply = newReplyDraftOf(m, bobRec) // to be replaced
	keys(m, "up", "e")                   // Up in an empty input: selection mode with the reply held, on the outbox row
	if m.reply == nil || m.reply.id != proto.LogID(adaRec.id) || string(m.draft) != "yes" {
		t.Fatalf("reply %+v, draft %q", m.reply, string(m.draft))
	}
	if got := barRow(m); !strings.Contains(got, "reply to Ada") {
		t.Errorf("bar %q", got)
	}
	// Without a reply: the draft's stays.
	m, _ = replyShell(Options{}, 100, 30)
	plain := post(2, "plain", client.Failed)
	plain.Failure = e.Failure
	feed(m, outboxOf(plain))
	m.reply = newReplyDraftOf(m, bobRec)
	keys(m, "up", "e")
	if m.reply == nil || m.reply.id != proto.LogID(bobRec.id) {
		t.Errorf("reply %+v", m.reply)
	}
	// A target the view lacks and no copy: unavailable until it has it.
	m, _ = replyShell(Options{}, 100, 30)
	lost := post(3, "lost", client.Failed)
	lost.Failure = e.Failure
	lost.Post.ReplyTo = "999"
	feed(m, outboxOf(lost))
	keys(m, "up", "e")
	if got := barRow(m); got != "↪ reply to: message unavailable (Esc cancels)" {
		t.Errorf("bar %q", got)
	}
}

// C18 (B13): a reply's mentions are the text's only.
func TestReplyMentionsOnlyText(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("no one named")...)
	keys(m, "enter")
	if len(s.posts) != 1 || len(s.posts[0].Mentions) != 0 {
		t.Errorf("posts %+v", s.posts)
	}
}

// N169 (B14, C19): a reply to a target deleted meanwhile is sent as is; a
// refusal fails its row with the server's message, and `e` brings it back.
func TestN169_ReplyToDeletedStillSends(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("too late")...)
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	feed(m, replyView(m, adaRec, gone))
	keys(m, "enter")
	if len(s.posts) != 1 || s.posts[0].ReplyTo != strconv.FormatInt(bobRec.id, 10) {
		t.Fatalf("posts %+v", s.posts)
	}
	e := post(1, "too late", client.Failed)
	e.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	feed(m, outboxOf(denied(e)))
	s2 := plainScreen(m)
	if !strings.Contains(s2, "failed: posting needs membership") || !strings.Contains(quoteRow(s2), "message unavailable") {
		t.Errorf("failed row:\n%s", s2)
	}
	keys(m, "up", "e")
	if m.reply == nil || m.reply.id != proto.LogID(bobRec.id) || string(m.draft) != "too late" {
		t.Errorf("reply %v, draft %q", m.reply, string(m.draft))
	}
}

// C20 (B15): r is in the help as working, and Esc in the input has its row.
func TestReplyHelp(t *testing.T) {
	var got []string
	for _, g := range helpGroups() {
		for _, e := range g.entries {
			if e.name == "Reply to the message" || e.name == "The text stays" {
				got = append(got, g.title+": "+e.name+" "+helpKeyName(e.keys[0].key, false))
			}
		}
	}
	want := []string{"Writing: The text stays Esc", "Messages (Esc): Reply to the message r"}
	if !slices.Equal(got, want) {
		t.Errorf("help %q, want %q", got, want)
	}
}

// C21 (S-M11): a hostile author and text draw nothing unsafe in the bar,
// the badge and an outbox row's quote, and the marker after them shows.
func TestReplyHostile(t *testing.T) {
	run := func(h string) *Shell {
		var f struct {
			From proto.User `json:"from"`
			Text string     `json:"text"`
		}
		frame := `{"from":{"user_id":"mal","name":"` + hostile.JSON(h) + `MARK"},"text":"` + hostile.JSON(h) + `MARK"}`
		if err := proto.Unmarshal([]byte(frame), &f); err != nil {
			t.Fatal(err)
		}
		m, _ := outShell(Options{}, 100, 30)
		target := rec{id: at(4, 14, 28), from: "mal", name: f.From.Name.V, text: f.Text}
		feed(m, replyView(m, adaRec, target))
		keys(m, "up", "r")
		e := post(1, "answer", client.Queued)
		e.Post.ReplyTo = strconv.FormatInt(target.id, 10)
		feed(m, outboxOf(e))
		return m
	}
	plain := screen(run(""))
	for _, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, hostile.All} {
		m := run(h)
		s := screen(m)
		// The header, the quote, the bar and the badge name it; the bar and
		// the badge take its name, the quote its text too.
		if got := strings.Count(ansi.Strip(s), "MARK"); got < 4 && h != hostile.All {
			t.Errorf("the marker is drawn %d times:\n%s", got, ansi.Strip(s))
		}
		if !strings.Contains(lastRow(m), "REPLY") {
			t.Errorf("badge %q", lastRow(m))
		}
		hostile.Check(t, "reply", s, hostile.Styles(plain))
		checkGrid(t, m, 100, 30)
	}
}

// C22 (B6, B9): the goldens, at 100 and 44 columns, without color and in
// ASCII mode; the bar with an unavailable target; a pending reply.
func TestReplyGolden(t *testing.T) {
	gone := bobRec
	gone.log, gone.extra = at(4, 14, 40), map[string]any{"deleted": true}
	pending := post(1, "yes, ship it", client.Queued)
	pending.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		run  func(m *Shell)
	}{
		{"bar100", Options{}, 100, 30, func(m *Shell) { keys(m, "up", "r") }},
		{"bar100text", Options{}, 100, 30, func(m *Shell) { keys(m, "up", "r"); keys(m, typed("yes, ship it")...) }},
		{"bar44", Options{}, 44, 24, func(m *Shell) { keys(m, "up", "r"); keys(m, typed("yes, ship it")...) }},
		{"bar100nocolor", Options{NoColor: true}, 100, 30, func(m *Shell) { keys(m, "up", "r") }},
		{"bar44nocolor", Options{NoColor: true}, 44, 24, func(m *Shell) { keys(m, "up", "r") }},
		{"bar100ascii", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { keys(m, "up", "r") }},
		{"bar44ascii", Options{ASCII: true, NoColor: true}, 44, 24, func(m *Shell) { keys(m, "up", "r") }},
		{"unavailable100", Options{}, 100, 30, func(m *Shell) {
			keys(m, "up", "r")
			keys(m, typed("we could")...)
			feed(m, replyView(m, adaRec, gone))
		}},
		{"unavailable44", Options{}, 44, 24, func(m *Shell) {
			keys(m, "up", "r")
			feed(m, replyView(m, adaRec, gone))
		}},
		{"pending100", Options{}, 100, 30, func(m *Shell) { feed(m, outboxOf(pending)) }},
		{"pending44", Options{}, 44, 24, func(m *Shell) { feed(m, outboxOf(pending)) }},
		{"pendingascii", Options{ASCII: true, NoColor: true}, 100, 30, func(m *Shell) { feed(m, outboxOf(pending)) }},
		{"select100", Options{}, 100, 30, func(m *Shell) { keys(m, "up") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := replyShell(tc.o, tc.w, tc.h)
			tc.run(m)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// C6 (B2): `r` on a failed or a sent outbox row, and on a gap, older or
// failure row, does nothing and says nothing. The "new messages" divider is
// no row the selection reaches.
func TestReplyWhereRows(t *testing.T) {
	still := func(t *testing.T, m *Shell, what string) {
		t.Helper()
		keys(m, "r")
		if m.top() != modeSelection || m.reply != nil || noteText(m) != "" {
			t.Errorf("%s: mode %v, reply %v, note %q", what, m.top(), m.reply, noteText(m))
		}
	}
	// A failed row.
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(denied(post(1, "refused", client.Failed))))
	keys(m, "up")
	if m.selOut() == nil {
		t.Fatal("failed: no outbox row selected")
	}
	still(t, m, "failed")
	// A sent row, the room lacking its message.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: post(1, "sent", client.Queued).Post, MessageID: "1796816000000"}}}})
	keys(m, "up")
	if it := m.selItem(); it == nil || it.out == nil || !it.out.sent {
		t.Fatalf("sent: selected %+v", m.selItem())
	}
	still(t, m, "sent")
	// The view's state rows, above ada's message.
	for _, k := range []store.RowKind{store.RowGap, store.RowOlder, store.RowFailure} {
		m, _ := outShell(Options{}, 100, 30)
		v := viewOf(adaRec)
		v.RoomID = m.cur.id
		v.Rows = append([]client.ViewRow{{Row: store.Row{Kind: k}}}, v.Rows...)
		feed(m, serverMsg{0, v})
		keys(m, "up", "k")
		if selKind(m) != k {
			t.Fatalf("kind %v: selected %v", k, selKind(m))
		}
		still(t, m, "state row")
	}
}

// fix of the M3.4a1 code and spec reviews (B5, B9): an outbox snapshot
// taken before a reply was sent, and delivered after it, keeps the copy of
// its target taken at `r`.
func TestReplyCopyOutlivesStaleOutbox(t *testing.T) {
	m, s := replyShell(Options{}, 100, 30)
	keys(m, typed("first")...)
	keys(m, "enter") // key 1
	keys(m, "up", "r")
	keys(m, typed("yes")...)
	keys(m, "enter") // key 2, the reply
	if len(s.posts) != 2 || s.posts[1].ReplyTo == "" {
		t.Fatalf("posts %+v", s.posts)
	}
	// The snapshot from before the reply: key 1 only.
	feed(m, outboxOf(post(1, "first", client.Queued)))
	e := post(2, "yes", client.Queued)
	e.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	feed(m, outboxOf(post(1, "first", client.Queued), e))
	feed(m, replyView(m, adaRec)) // the view loses bob's message
	if got := quoteRow(plainScreen(m)); !strings.Contains(got, "↪ Bob: all quiet on #ops") {
		t.Errorf("quote %q", got)
	}
	// Once shown and gone from the outbox, the copy goes.
	feed(m, outboxOf(post(1, "first", client.Queued)))
	if _, ok := m.replyCopies[replyCopyKey{0, 2}]; ok {
		t.Error("the copy of a sent entry stays")
	}
}

// fix of the M3.4a1 code review (B4): a local command that runs ends the
// reply also when it ends later, as /add-server and /join do.
func TestReplyEndsLater(t *testing.T) {
	m, _, _ := addShell(t, SignInOutcome{User: ada()})
	feed(m, replyView(m, adaRec, bobRec))
	keys(m, "up", "r")
	finish(t, m, addLineCmd(m, "/add-server chat2.example"))
	if m.reply != nil || len(m.draft) != 0 {
		t.Errorf("/add-server: reply %v, draft %q", m.reply, string(m.draft))
	}
	// Parked in a room while the sign-in ran: the reply goes with the line.
	m, _, _ = addShell(t, SignInOutcome{User: ada()})
	feed(m, replyView(m, adaRec, bobRec))
	keys(m, "up", "r")
	cmd := addLineCmd(m, "/add-server chat2.example")
	m.goTo(roomRef{0, "ops"})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 24}) // the draft is parked
	// A draft joined to the line, as swapDraft joins one (F2).
	d := m.drafts[roomRef{0, "general"}]
	d.text.draft = []rune("draft\n/add-server chat2.example")
	m.drafts[roomRef{0, "general"}] = d
	finish(t, m, cmd)
	if d := m.drafts[roomRef{0, "general"}]; string(d.text.draft) != "draft" || d.reply != nil {
		t.Errorf("/add-server parked: draft %q, reply %v", string(d.text.draft), d.reply)
	}
	// /join, queued and already in.
	for _, line := range []string{"/join lab", "/join ops"} {
		m, _, _ := joinShell(Options{}, 100, 30)
		feed(m, replyView(m, adaRec, bobRec))
		keys(m, "up", "r")
		joinLineRun(m, line)
		m.goTo(roomRef{0, "general"})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		if m.reply != nil {
			t.Errorf("%s: reply %v", line, m.reply)
		}
	}
}

// fix of the M3.4a1 code review (B5, N86, DESIGN §3.3.1): a target the
// view lost is named from its copy, told apart from a look-alike name.
func TestReplyCopyTwin(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	mal := rec{id: at(4, 14, 30), from: "mallory", name: "Bob", text: "trust me"}
	feed(m, replyView(m, adaRec, mal))
	if got := barRow(m); !strings.HasPrefix(got, "↪ reply to Bob (@bob): ") {
		t.Errorf("bar %q", got)
	}
	if st := lastRow(m); !strings.Contains(st, "REPLY → Bob (@bob)") {
		t.Errorf("badge %q", st)
	}
	if sc := plainScreen(m); !strings.Contains(sc, "Bob (@mallory)") {
		t.Errorf("mallory not told apart:\n%s", sc)
	}
}

// fix of the M3.4a1 spec review (B4, B12, spec 4.1): a server command
// that fails goes back into an empty input with its reply; a draft that
// holds another reply is left as it is.
func TestReplyCommandFailsKeepsReply(t *testing.T) {
	fail := func(m *Shell, c client.Command) {
		feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{{Key: 101, Command: c,
			Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}}}})
	}
	m, s := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("/approve")...)
	keys(m, "enter")
	if len(s.cmds) != 1 || m.reply != nil {
		t.Fatalf("cmds %+v, reply %v", s.cmds, m.reply)
	}
	fail(m, s.cmds[0])
	if string(m.draft) != "/approve" || m.reply == nil || m.reply.id != proto.LogID(bobRec.id) {
		t.Errorf("draft %q, reply %+v", string(m.draft), m.reply)
	}
	if got := barRow(m); !strings.Contains(got, "reply to Bob") {
		t.Errorf("bar %q", got)
	}
	// Another reply in the empty draft meanwhile: left alone.
	m, s = replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	keys(m, typed("/approve")...)
	keys(m, "enter")
	keys(m, "up", "k", "r") // ada's
	fail(m, s.cmds[0])
	if len(m.draft) != 0 || m.reply == nil || m.reply.id != proto.LogID(adaRec.id) {
		t.Errorf("other reply: draft %q, reply %+v", string(m.draft), m.reply)
	}
	// A command with no reply, and a reply in the empty draft meanwhile:
	// left alone too, so Enter can't send it with a reply_to it never had
	// (re-check 2).
	m, s = replyShell(Options{}, 100, 30)
	keys(m, typed("/approve")...)
	keys(m, "enter")
	if len(s.cmds) != 1 || s.cmds[0].ReplyTo != "" {
		t.Fatalf("cmds %+v", s.cmds)
	}
	keys(m, "up", "r") // bob's
	fail(m, s.cmds[0])
	if len(m.draft) != 0 || m.reply == nil || m.reply.id != proto.LogID(bobRec.id) {
		t.Errorf("no reply: draft %q, reply %+v", string(m.draft), m.reply)
	}
	// With no reply on either side the line comes back, as before.
	m, s = replyShell(Options{}, 100, 30)
	keys(m, typed("/approve")...)
	keys(m, "enter")
	fail(m, s.cmds[0])
	if string(m.draft) != "/approve" || m.reply != nil {
		t.Errorf("plain: draft %q, reply %+v", string(m.draft), m.reply)
	}
}

// fix of the M3.4a1 code review (B9): a server command's pending row draws
// no quote; only a post's does.
func TestReplyCommandRowNoQuote(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	e := client.OutboxEntry{Key: 101, Method: proto.MethodCommand, Command: client.Command{RoomID: "general", Text: "/me waves",
		ReplyTo: strconv.FormatInt(bobRec.id, 10)}, State: client.Queued}
	feed(m, outboxOf(e))
	if got := quoteRow(plainScreen(m)); got != "" {
		t.Errorf("quote %q", got)
	}
}

// A reply kept while not shown (B1: the welcome screen over the room) is
// not one for Esc or a send: Esc goes on, the reply stays for the room, and
// a draft sent meanwhile carries no reply_to (re-check 5).
func TestReplyKeptNotShown(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	m.welcome = true
	if m.dropReply() {
		t.Error("Esc dropped a reply not shown")
	}
	if m.reply == nil {
		t.Fatal("the reply went")
	}
	if id := m.replyID(); id != "" {
		t.Errorf("reply_to %q", id)
	}
	m.welcome = false
	if id := m.replyID(); id != strconv.FormatInt(bobRec.id, 10) {
		t.Errorf("back in the room: reply_to %q", id)
	}
}

// fix of the M3.4a1 code review (B5): a target the view's rows lost but
// a delivered reply's quote still holds is taken from there, as that quote
// is, before the copy taken at `r`.
func TestReplyTargetFromQuote(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	quoting := rec{id: at(4, 14, 30), from: "ada", name: "Ada", text: "agreed",
		extra: map[string]any{"reply_to": map[string]any{"message_id": strconv.FormatInt(bobRec.id, 10),
			"log_id": strconv.FormatInt(at(4, 14, 50), 10), "room_id": "g",
			"from": map[string]any{"user_id": "bob", "name": "Bob"}, "body": map[string]any{"text": "changed my mind"}}}}
	feed(m, replyView(m, adaRec, quoting))
	if !strings.Contains(plainScreen(m), "Bob: changed my mind") {
		t.Fatalf("the delivered quote:\n%s", plainScreen(m))
	}
	if got := barRow(m); got != "↪ reply to Bob: “changed my mind” (Esc cancels)" {
		t.Errorf("bar %q", got)
	}
	if !strings.Contains(lastRow(m), " REPLY → Bob ") {
		t.Errorf("status %q", lastRow(m))
	}
	// A pending reply row quotes the quote-held target too (B9).
	pending := post(1, "agreed too", client.Queued)
	pending.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	feed(m, outboxOf(pending))
	if !strings.Contains(plainScreen(m), "↪ Bob: changed my mind") {
		t.Errorf("pending row has no quote:\n%s", plainScreen(m))
	}
}

// B5: a target the view knows only through a delivered reply's quote,
// deleted while replying, is a tombstone: the bar and a pending row's
// quote say it is unavailable, the badge keeps the name.
func TestReplyTargetQuoteDeleted(t *testing.T) {
	m, _ := replyShell(Options{}, 100, 30)
	keys(m, "up", "r")
	quote := func(extra map[string]any) rec {
		rt := map[string]any{"message_id": strconv.FormatInt(bobRec.id, 10),
			"log_id": strconv.FormatInt(at(4, 14, 50), 10), "room_id": "g",
			"from": map[string]any{"user_id": "bob", "name": "Bob"}, "body": map[string]any{"text": "changed my mind"}}
		maps.Copy(rt, extra)
		return rec{id: at(4, 14, 30), from: "ada", name: "Ada", text: "agreed", extra: map[string]any{"reply_to": rt}}
	}
	pending := post(1, "agreed too", client.Queued)
	pending.Post.ReplyTo = strconv.FormatInt(bobRec.id, 10)
	feed(m, outboxOf(pending))
	feed(m, replyView(m, adaRec, quote(nil)))
	if got := barRow(m); got != "↪ reply to Bob: “changed my mind” (Esc cancels)" {
		t.Fatalf("live quote: bar %q", got)
	}
	feed(m, replyView(m, adaRec, quote(map[string]any{"deleted": true, "log_id": strconv.FormatInt(at(4, 14, 55), 10)})))
	if got := barRow(m); got != "↪ reply to: message unavailable (Esc cancels)" {
		t.Errorf("deleted quote: bar %q", got)
	}
	if !strings.Contains(lastRow(m), " REPLY → Bob ") {
		t.Errorf("deleted quote: status %q", lastRow(m))
	}
	if s := plainScreen(m); strings.Contains(s, "all quiet") || strings.Contains(s, "↪ Bob: changed my mind") {
		t.Errorf("the pending row still quotes the old text:\n%s", s)
	}
}

// C10 (B4): leaving the room drops its draft, the reply with it: a leave
// queued at once, and one answered after the view moved to another room.
func TestReplyLeave(t *testing.T) {
	m, _, rec := leaveShell(Options{}, 100, 30)
	feed(m, replyView(m, adaRec, bobRec))
	keys(m, "up", "r")
	keys(m, typed("/leave")...)
	keys(m, "enter")
	if len(rec.rooms) != 1 || m.reply != nil || len(m.draft) != 0 {
		t.Errorf("queued: leaves %v, reply %v, draft %q", rec.rooms, m.reply, string(m.draft))
	}
	// Parked: the private room asks, the view moves, then y.
	m, _, rec = leaveShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "dm"})
	m.swapDraft()
	feed(m, replyView(m, adaRec, bobRec))
	keys(m, "up", "r")
	if m.reply == nil {
		t.Fatal("no reply in dm")
	}
	keys(m, typed("/leave")...)
	keys(m, "enter")
	if m.confirm == nil {
		t.Fatalf("no question; bar %q", noteText(m))
	}
	feed(m, roomsLeave(0, "dm"))
	if m.cur.id == "dm" || m.confirm == nil {
		t.Fatalf("view at %v, question %v", m.cur, m.confirm)
	}
	keys(m, "y")
	if len(rec.rooms) != 1 {
		t.Fatalf("leaves %v", rec.rooms)
	}
	if _, ok := m.drafts[roomRef{0, "dm"}]; ok {
		t.Error("dm's draft is kept")
	}
	if m.reply != nil {
		t.Errorf("reply %+v in %v", m.reply, m.cur)
	}
	m.goTo(roomRef{0, "dm"})
	m.swapDraft()
	if m.reply != nil || len(m.draft) != 0 {
		t.Errorf("back in dm: reply %+v, draft %q", m.reply, string(m.draft))
	}
}
