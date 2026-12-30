package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// outShell is the rooms' shell (inputShell) signed in as Lars, with two
// messages in #general, the current room.
func outShell(o Options, w, h int) (*Shell, *outbox) {
	m, s := inputShell(o, w, h)
	m.goTo(roomRef{0, "general"})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
	v := viewOf(rec{id: at(4, 14, 21), from: "ada", name: "Ada", text: "deploy is done; anyone seeing errors?"},
		rec{id: at(4, 14, 25), from: "bob", name: "Bob", text: "all quiet on #ops"})
	v.RoomID = m.cur.id
	feed(m, serverMsg{0, v})
	return m, s
}

// post is an outbox entry of #general.
func post(key uint64, text string, st client.EntryState) client.OutboxEntry {
	return client.OutboxEntry{Key: key, Post: client.Post{RoomID: "general", Text: text, Format: "markdown"}, State: st}
}

// denied is a server's refusal of a post.
func denied(e client.OutboxEntry) client.OutboxEntry {
	e.State = client.Failed
	e.Failure = &client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: "posting needs membership"}}
	return e
}

// written marks e written at t.
func written(e client.OutboxEntry, t time.Time) client.OutboxEntry {
	e.Written, e.OpenWrite = t, e.State == client.Sending
	return e
}

// outboxOf is an OutboxChanged of server 0.
func outboxOf(e ...client.OutboxEntry) serverMsg {
	return serverMsg{0, client.OutboxChanged{Entries: e, Last: newestKey(e)}}
}

// newestKey is the newest key of e, as a session that made no later one says.
func newestKey(e []client.OutboxEntry) uint64 {
	var last uint64
	for _, o := range e {
		last = max(last, o.Key)
	}
	return last
}

// The mockup's set-ups, one per state of DESIGN §5.4 (decision 1A), at the
// mockup's sizes, in ASCII, and without color.
func TestOutboxGolden(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	held := func(e client.OutboxEntry) client.OutboxEntry { e.Held = true; return e }
	three := outboxOf(written(denied(post(1, "the deploy broke the login page", client.Sending)), now),
		held(post(2, "rolling back now", client.Queued)), held(post(3, "back in 10 min", client.Queued)))
	stalled := written(post(1, "rolling back now", client.Sending), now.Add(-30*time.Second))
	stalled.NoReply, stalled.Stalled = true, true
	rate := post(1, "rolling back now", client.Queued)
	rate.RetryAt = now.Add(75 * time.Second)
	other := func(e client.OutboxEntry) client.OutboxEntry {
		e.State, e.Failure = client.Failed, &client.Failure{Cause: client.OtherUser, MadeAs: "lars", Now: "guest-42"}
		return e
	}
	guest := serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-42"}, Previous: "lars", NewIdentity: true}}
	long := denied(post(1, "a message of two lines\nthe second one is longer than the first", client.Sending))
	long.Failure.Err = &proto.Error{Code: 4711, Message: "the room is archived and takes no new messages; ask an owner to restore it"}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		ev   []tea.Msg
		keys []string
	}{
		{"three100", Options{}, 100, 30, []tea.Msg{three}, nil},
		{"three72", Options{}, 72, 24, []tea.Msg{three}, nil},
		{"three44", Options{}, 44, 26, []tea.Msg{three}, nil},
		{"threeASCII", Options{ASCII: true}, 100, 30, []tea.Msg{three}, nil},
		{"threeNoColor", Options{NoColor: true}, 100, 30, []tea.Msg{three}, nil},
		{"offline", Options{}, 100, 30, []tea.Msg{serverMsg{0, client.StateChanged{State: client.Closed}},
			outboxOf(post(1, "is the server down for you too?", client.Queued), post(2, "retrying in a minute", client.Queued))}, nil},
		{"slow", Options{}, 100, 30, []tea.Msg{outboxOf(stalled, held(post(2, "back in 10 min", client.Queued)))}, nil},
		{"rate", Options{}, 100, 30, []tea.Msg{outboxOf(rate)}, nil},
		{"sent", Options{}, 100, 30, []tea.Msg{serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{
			{Key: 1, Post: client.Post{RoomID: "general", Text: "rolling back now", Format: "markdown"}, MessageID: "1796816000000", Resent: true}}}}}, nil},
		{"other", Options{}, 100, 30, []tea.Msg{guest, outboxOf(other(post(1, "rolling back now", client.Queued)),
			other(written(post(2, "back in 10 min", client.Queued), now)))}, nil},
		{"long72", Options{}, 72, 24, []tea.Msg{outboxOf(long)}, nil},
		{"select", Options{}, 100, 30, []tea.Msg{three}, []string{"up"}},
		{"selectHeld", Options{}, 100, 30, []tea.Msg{three}, []string{"up", "k", "k"}},
		{"selectASCII", Options{ASCII: true, NoColor: true}, 72, 24, []tea.Msg{three}, []string{"up", "k", "k"}},
		{"ctrlc", Options{}, 100, 30, []tea.Msg{outboxOf(written(post(1, "rolling back now", client.Sending), now), post(2, "back in 10 min", client.Queued))}, []string{"ctrl+c"}},
		{"ctrlc44", Options{}, 44, 26, []tea.Msg{outboxOf(written(post(1, "rolling back now", client.Sending), now), post(2, "back in 10 min", client.Queued))}, []string{"ctrl+c"}},
		{"ctrlc72", Options{}, 72, 24, []tea.Msg{outboxOf(written(post(1, "rolling back now", client.Sending), now), post(2, "back in 10 min", client.Queued))}, []string{"ctrl+c"}},
		{"ctrlcASCII", Options{ASCII: true}, 72, 24, []tea.Msg{outboxOf(written(post(1, "rolling back now", client.Sending), now), post(2, "back in 10 min", client.Queued))}, []string{"ctrl+c"}},
		{"ctrlcNoColor", Options{NoColor: true}, 72, 24, []tea.Msg{outboxOf(written(post(1, "rolling back now", client.Sending), now), post(2, "back in 10 min", client.Queued))}, []string{"ctrl+c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := outShell(tc.o, tc.w, tc.h)
			feed(m, tc.ev...)
			keys(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The status bar's count (decision 3A): every post in the outboxes of all
// servers, the failed ones in red after it, and `no reply` while one has
// waited 6 s for its answer (V-UX-12).
func TestOutboxCount(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	bar := func() string { return linePlain(m.status(100)) }
	if strings.Contains(bar(), "unsent") {
		t.Fatalf("empty outbox: %q", bar())
	}
	slow := post(3, "slow", client.Sending)
	slow.NoReply = true
	feed(m, outboxOf(denied(post(1, "a", client.Sending)), post(2, "b", client.Queued), slow),
		serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{{Key: 1, Post: client.Post{Text: "c"}}}}})
	if !strings.Contains(bar(), "live · Example Chat · 4 unsent · 1 failed · no reply") {
		t.Errorf("bar %q", bar())
	}
	var failed string
	for _, s := range m.countLine() {
		if s.st == stFailed {
			failed = s.text.String()
		}
	}
	if failed != "1 failed" {
		t.Errorf("in red: %q", failed)
	}
}

// A retry, d and e on the selected row (DESIGN §5.4 and the mockup's smaller
// choices): Enter retries a failed row, and the menu's retry acts on the head
// from a row held behind it; a post on its way has none; d discards at once and
// says so; e takes the text out of the outbox into the input, before the
// draft, and is not offered on a post written with no answer.
func TestOutboxKeys(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	ev := outboxOf(denied(post(1, "first", client.Sending)), client.OutboxEntry{Key: 2, Post: client.Post{RoomID: "general", Text: "second"}, Held: true},
		written(post(3, "third", client.Sending), now))
	// Another post of the room, in another queue state: the newest row is
	// post 3, sending.
	m, s := outShell(Options{}, 100, 30)
	feed(m, ev)
	keys(m, "up")
	pressRetry(m)
	if len(s.retries) != 0 {
		t.Errorf("R on a post on its way: %v", s.retries)
	}
	keys(m, "e")
	if len(s.discards) != 0 || len(m.draft) != 0 {
		t.Errorf("e on a written post: discards %v, draft %q", s.discards, string(m.draft))
	}
	if !strings.Contains(linePlain(m.status(100)), "d discard") || strings.Contains(linePlain(m.status(100)), "e edit") {
		t.Errorf("keys of a sending row: %q", linePlain(m.status(100)))
	}
	keys(m, "d")
	if !slices.Equal(s.discards, []uint64{3}) || m.notice == nil || m.notice.text.String() != "discarded; it may still be posted" {
		t.Fatalf("d on a written post: discards %v, notice %+v", s.discards, m.notice)
	}
	if m.top() != modeSelection || len(m.servers[0].outbox) != 2 {
		t.Errorf("after d: stack %s, outbox %d", badges(m), len(m.servers[0].outbox))
	}
	// The selection moved to the row above: the held one.
	pressRetry(m)
	if !slices.Equal(s.retries, []uint64{2}) {
		t.Errorf("R on the held row: %v", s.retries)
	}
	keys(m, "k")
	pressRetry(m)
	if !slices.Equal(s.retries, []uint64{2, 1}) {
		t.Errorf("R on the failed row: %v", s.retries)
	}
	keys(m, "d")
	if m.notice == nil || m.notice.text.String() != "discarded" {
		t.Errorf("d on a failed post: notice %+v", m.notice)
	}

	// e: before the draft, with a line break between; the input has the
	// keys, the cursor after the text that came back.
	m, s = outShell(Options{}, 100, 30)
	feed(m, ev)
	keys(m, typed("draft")...)
	keys(m, "esc", "k", "k", "e")
	if !slices.Equal(s.discards, []uint64{1}) || string(m.draft) != "first\ndraft" || m.pos() != 5 || m.top() != modeInput {
		t.Errorf("e: discards %v, draft %q at %d, stack %s", s.discards, string(m.draft), m.pos(), badges(m))
	}
}

// d, e and the retry are only for the outbox's rows: on a message they do nothing
// (e on your own message is M3's edit).
func TestOutboxKeysElsewhere(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, outboxOf(denied(post(1, "first", client.Sending))))
	keys(m, "up", "k", "d", "e")
	pressRetry(m)
	if len(s.discards)+len(s.retries) != 0 || m.top() != modeSelection {
		t.Errorf("on a message: discards %v, retries %v, stack %s", s.discards, s.retries, badges(m))
	}
}

// A post typed as //x comes back as //x, so Enter sends it again as a
// message, not as the command /x (found in the M2.3a code review); its
// text goes through sanitize.Block (S-M11).
func TestEditSlashPostBackEscaped(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, outboxOf(denied(post(1, "/shrug\x1b[2J\u202e", client.Sending))))
	keys(m, "up", "e")
	if d := string(m.draft); !strings.HasPrefix(d, "//shrug") || strings.ContainsAny(d, "\x1b\u202e") {
		t.Fatalf("draft %q, want //shrug and no control characters", d)
	}
	keys(m, "enter")
	if len(s.texts()) != 1 || !strings.HasPrefix(s.texts()[0], "/shrug") {
		t.Errorf("sent %q", s.texts())
	}
}

// V-UX-14: Up in an empty input selects the newest unsent post, also in a
// room opened at its divider.
func TestUpSelectsNewestPost(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "older", client.Queued), post(2, "newer", client.Queued)))
	m.pv.held = true
	m.paneOf(m.cur).divK = 0
	keys(m, "up")
	if o := m.selOut(); o == nil || o.e.Key != 2 {
		t.Fatalf("Up selected %+v", m.pv.sel)
	}
}

// The input's hint while a post of the room needs you (decision 2B):
// failed, or no reply for 30 s; not for one that only waits.
func TestOutboxInputHint(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	hint := func() bool {
		return strings.HasSuffix(strings.TrimSpace(linePlain(m.status(100))), "↑ retry or discard")
	}
	feed(m, outboxOf(post(1, "waits", client.Queued)))
	if hint() {
		t.Errorf("a queued post: %q", linePlain(m.status(100)))
	}
	stalled := post(1, "slow", client.Sending)
	stalled.Stalled = true
	feed(m, outboxOf(stalled))
	if !hint() {
		t.Errorf("a stalled post: %q", linePlain(m.status(100)))
	}
	feed(m, outboxOf(denied(post(1, "no", client.Sending))))
	if !hint() {
		t.Errorf("a failed post: %q", linePlain(m.status(100)))
	}
	keys(m, "ctrl+n") // another room: the count stays, the hint goes
	if hint() || !strings.Contains(linePlain(m.status(100)), "1 failed") {
		t.Errorf("another room: %q", linePlain(m.status(100)))
	}
}

// Ctrl+C with posts in the outbox asks in the status bar (decision 4A):
// n keeps them; y quits; a second Ctrl+C quits; with nothing unsent it
// quits at once. A paste question open before it comes back on no.
func TestCtrlCAsks(t *testing.T) {
	now := time.Date(2026, 12, 8, 14, 30, 0, 0, time.UTC)
	quits := func(cmd tea.Cmd) bool {
		if cmd == nil {
			return false
		}
		_, ok := cmd().(tea.QuitMsg)
		return ok
	}
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(written(post(1, "a", client.Sending), now), post(2, "b", client.Queued)), serverMsg{1, client.OutboxChanged{Entries: []client.OutboxEntry{{Key: 1}}}})
	if cmd := keys(m, "ctrl+c"); quits(cmd) || m.confirm == nil {
		t.Fatal("Ctrl+C did not ask")
	}
	if got, want := linePlain(m.status(100)), " WRITE  quit and drop 3 unsent, 1 may still post? y/N"; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "y yes · n no") || strings.Count(got, "unsent") != 1 {
		t.Errorf("status bar %q, want %q … y yes · n no, the count said once", got, want)
	}
	keys(m, "n")
	if m.confirm != nil || m.top() != modeInput || len(m.servers[0].outbox) != 2 {
		t.Errorf("n: confirm %v, stack %s", m.confirm, badges(m))
	}
	keys(m, "ctrl+c")
	if !quits(keys(m, "y")) {
		t.Error("y did not quit")
	}
	keys(m, "ctrl+c")
	if !quits(keys(m, "ctrl+c")) {
		t.Error("a second Ctrl+C did not quit")
	}
	// From a menu too (found in the M2.3a code review), and the menu's
	// keys wait.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)))
	m.menu = &muteMenu{items: []menuItem{{label: "Mute for 1 hour"}}}
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit {
		t.Fatal("Ctrl+C in a menu did not ask")
	}
	keys(m, "esc")
	if m.menu == nil || m.confirm != nil {
		t.Errorf("Esc: menu %v, confirm %v", m.menu, m.confirm)
	}
	// A paste question comes back.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)), tea.PasteMsg{Content: pasteOf(25)})
	keys(m, "ctrl+c")
	if m.confirm == nil || !m.confirm.quit {
		t.Fatal("Ctrl+C over a paste question did not ask")
	}
	keys(m, "n")
	if m.confirm == nil || m.confirm.paste == nil || m.top() != modeConfirm {
		t.Errorf("the paste question did not come back: %+v", m.confirm)
	}
	// Nothing unsent: it quits.
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued)), outboxOf())
	if !quits(keys(m, "ctrl+c")) {
		t.Error("nothing unsent: Ctrl+C did not quit")
	}
	// At 44 columns the keys go, then what may still post (askStatus).
	m, _ = outShell(Options{}, 44, 26)
	feed(m, outboxOf(written(post(1, "a", client.Sending), now), post(2, "b", client.Queued)))
	keys(m, "ctrl+c")
	if got := strings.TrimSpace(linePlain(m.status(44))); got != "WRITE  quit and drop 2 unsent? y/N" {
		t.Errorf("at 44 columns: %q", got)
	}
}

// N115: a post whose result came while the store lacked its message shows
// as sent until the message is in the room's view; one whose message the
// store held, or whose result named none, shows nothing.
func TestN115_SentRowUntilMessage(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	id := at(4, 14, 29)
	conf := func(held bool, msgID string) serverMsg {
		return serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: client.Post{RoomID: "general", Text: "rolling back now"}, MessageID: msgID, Held: held}}}}
	}
	feed(m, conf(true, "1796816000000"), conf(false, ""))
	if strings.Contains(plainScreen(m), "rolling back now") {
		t.Fatalf("held or without an id: a row\n%s", plainScreen(m))
	}
	feed(m, conf(false, strconv.FormatInt(id, 10)))
	if !strings.Contains(plainScreen(m), "Lars  sent · it shows here when the room reloads") {
		t.Fatalf("no sent row\n%s", plainScreen(m))
	}
	v := viewOf(rec{id: at(4, 14, 21), from: "ada", name: "Ada", text: "deploy is done; anyone seeing errors?"},
		rec{id: id, from: "lars", name: "Lars", text: "rolling back now"})
	v.RoomID = m.cur.id
	feed(m, serverMsg{0, v})
	if strings.Contains(plainScreen(m), "sent ·") || strings.Count(plainScreen(m), "rolling back now") != 1 {
		t.Errorf("after the message came\n%s", plainScreen(m))
	}
}

// The row's words for each cause (the mockup's smaller choices); a code
// this client does not know fails the row with the server's message
// (PLAN M2 item 30), which goes through sanitize.Line and is cut at 200
// characters.
func TestFailWords(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	for _, tc := range []struct {
		f       *client.Failure
		written bool
		want    string
	}{
		{nil, false, "failed"},
		{&client.Failure{Cause: client.TooLarge}, true, "failed: too large for the server"},
		{&client.Failure{Cause: client.RateLimited}, true, "failed: rate limited three times in a row"},
		{&client.Failure{Cause: client.Expired}, true, "may not have been sent: no answer before the connection dropped"},
		{&client.Failure{Cause: client.InvalidReply}, true, "may not have been sent: the server's answer was not understood"},
		{&client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: proto.CodeDenied, Message: "no\x1b[31m"}}, true, "failed: no (denied)"},
		{&client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: 4711, Message: "the room is archived"}}, true, "failed: the room is archived (error 4711)"},
		{&client.Failure{Cause: client.Rejected, Err: &proto.Error{Code: 4711, Message: strings.Repeat("x", 300)}}, true, "failed: " + strings.Repeat("x", 199) + "… (error 4711)"},
	} {
		e := client.OutboxEntry{State: client.Failed, Failure: tc.f}
		if tc.written {
			e.Written = time.Now()
		}
		if got := m.failWords(e); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.f, got, tc.want)
		}
	}
}

// N114: a post that was written under the old user_id, with no answer,
// may have been posted (N4); one never written was not. Either way the
// row says whether the account is the same; a retry sends it as the user signed
// in now.
func TestN114_OtherUserWrittenMayHaveBeenSent(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	for _, tc := range []struct {
		same, written bool
		want          string
	}{
		{false, false, "failed: signed in as another user"},
		{true, false, "failed: your account's user id changed"},
		{false, true, "may not have been sent: signed in as another user"},
		{true, true, "may not have been sent: your account's user id changed"},
	} {
		e := client.OutboxEntry{State: client.Failed, Failure: &client.Failure{Cause: client.OtherUser, SameAccount: tc.same}}
		if tc.written {
			e.Written = time.Now()
		}
		if got := m.failWords(e); got != tc.want {
			t.Errorf("same %v, written %v: %q, want %q", tc.same, tc.written, got, tc.want)
		}
	}
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "guest-42"}}})
	e := client.OutboxEntry{State: client.Failed, Failure: &client.Failure{Cause: client.OtherUser}}
	if o := m.outRowOf(0, e, m.clock()); !strings.HasPrefix(o.keys, "R send as @guest-42 · ") {
		t.Errorf("keys %q", o.keys)
	}
}

// N113: a retry_after wait counts down on its row, in seconds under a
// minute, then minutes and seconds, past ten minutes as a clock time; a retry
// is not offered while it runs. A post failed by its third retry_after keeps
// the wait: the retry is offered with when it will go.
func TestN113_RateLimitedRow(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	now := m.clock()
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{45 * time.Second, "in 45s"}, {1500 * time.Millisecond, "in 2s"}, {80 * time.Second, "in 1m 20s"}, {10 * time.Minute, "in 10m 00s"}, {22 * time.Minute, "at 14:52"},
	} {
		e := post(1, "x", client.Queued)
		e.RetryAt = now.Add(tc.d)
		o := m.outRowOf(0, e, now)
		if o.words != "rate limited — sending again "+tc.want || o.retry || o.keys != "d discard · e edit" {
			t.Errorf("%v: %q, retry %v, keys %q", tc.d, o.words, o.retry, o.keys)
		}
	}
	e := post(1, "x", client.Failed)
	e.Failure, e.RetryAt = &client.Failure{Cause: client.RateLimited}, now.Add(80*time.Second)
	if o := m.outRowOf(0, e, now); !o.retry || o.keys != "d discard · e edit · R in 1m 20s" {
		t.Errorf("failed, waiting: retry %v, keys %q", o.retry, o.keys)
	}
	// Past ten minutes, the clock time without "in" (untilWords).
	e.RetryAt = now.Add(22 * time.Minute)
	if o := m.outRowOf(0, e, now); o.keys != "d discard · e edit · R at 14:52" {
		t.Errorf("failed, waiting past ten minutes: keys %q", o.keys)
	}
	// The row counts down: a tick redraws it while the wait runs, also
	// in a room switched to.
	e = post(1, "x", client.Queued)
	e.RetryAt = now.Add(45 * time.Second)
	keys(m, "ctrl+n")
	if cmd := feed(m, outboxOf(e)); cmd != nil {
		t.Error("a tick for a room not in view")
	}
	if cmd := keys(m, "ctrl+p"); cmd == nil {
		t.Error("no tick in the room switched to")
	}
	step(m, 5*time.Second)
	feed(m, outTickMsg{})
	if !strings.Contains(plainScreen(m), "sending again in 40s") {
		t.Errorf("after 5 s:\n%s", plainScreen(m))
	}
}

// Where the rows go: a post to a room that is gone shows in its server's
// first room; a post without a room, on a server without rooms, in the
// server's placeholder pane.
func TestOutboxRowsPlace(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(client.OutboxEntry{Key: 1, Post: client.Post{RoomID: "gone", Text: "lost?"}}))
	first, _ := m.firstRoom(0)
	if got := m.postsAt(first); len(got) != 1 {
		t.Errorf("in the first room: %+v", got)
	}
	servers, ev := twoServers()
	m = NewShell(servers, Options{})
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	feed(m, ev...)
	feed(m, serverMsg{0, client.OutboxChanged{Entries: []client.OutboxEntry{{Key: 1, Post: client.Post{Text: "hello?"}}}}})
	if m.cur != (roomRef{0, ""}) || !strings.Contains(plainScreen(m), "hello?") {
		t.Errorf("cur %+v\n%s", m.cur, plainScreen(m))
	}
}

// The rows are yours: they never count as newer messages below a pane
// scrolled up.
func TestOutboxRowsNotNewer(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	keys(m, "up", "k")
	feed(m, outboxOf(post(1, "a", client.Queued)))
	if strings.Contains(plainScreen(m), "newer") {
		t.Errorf("a post counted as newer\n%s", plainScreen(m))
	}
}

// N4: a post whose failure may have posted it (no answer in 60 s, a reply
// that made no sense, a user change after the write) says so when e or d
// takes it, and after a retry its queued row says so too.
func TestN4_MayBePostedWarns(t *testing.T) {
	maybe := func(e client.OutboxEntry) client.OutboxEntry {
		e.State, e.MayBePosted = client.Failed, true
		e.Failure = &client.Failure{Cause: client.Expired}
		return e
	}
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(maybe(post(1, "first", client.Failed))))
	keys(m, "up", "e")
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "may have been posted") || string(m.draft) != "first" {
		t.Errorf("e: notice %+v, draft %q", m.notice, string(m.draft))
	}
	m, _ = outShell(Options{}, 100, 30)
	feed(m, outboxOf(maybe(post(1, "first", client.Failed))))
	keys(m, "up", "d")
	if m.notice == nil || m.notice.text.String() != "discarded; it may have been posted" {
		t.Errorf("d: notice %+v", m.notice)
	}
	m, _ = outShell(Options{}, 100, 30)
	q := post(1, "first", client.Queued)
	q.MayBePosted = true
	feed(m, outboxOf(q))
	if !strings.Contains(plainScreen(m), "queued — it may have been posted already") {
		t.Errorf("queued row:\n%s", plainScreen(m))
	}
}

// S2: an identity change's failure keeps its `send as @<user>` while the
// old user's retry_after wait runs: the wait was the old user's.
func TestOutboxOtherUserNotWaiting(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := post(1, "first", client.Failed)
	e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
	e.RetryAt = time.Now().Add(time.Minute)
	feed(m, outboxOf(e))
	keys(m, "up")
	if st := linePlain(m.status(100)); !strings.Contains(st, "Enter actions") || strings.Contains(st, "retry in") {
		t.Errorf("status %q", st)
	}
}

// sentConf is a post to room confirmed with message_id id, its message
// not in the store; user is who it was made as.
func sentConf(room, user string, id int64) serverMsg {
	return serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: 1, Post: client.Post{RoomID: room, Text: "rolling back now"},
		MessageID: strconv.FormatInt(id, 10), User: user}}}}
}

// N117: a confirmed post to the default room, or to a room gone since, has
// no sent row: no room's view would clear it.
func TestN117_NoSentRowWithoutRoom(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, sentConf("", "lars", at(4, 14, 29)), sentConf("gone", "lars", at(4, 14, 29)))
	for ref, p := range m.panes {
		if len(p.sent) > 0 {
			t.Errorf("a sent row in %v", ref)
		}
	}
	feed(m, sentConf("general", "lars", at(4, 14, 29)))
	if !strings.Contains(plainScreen(m), "sent ·") {
		t.Errorf("no sent row for the room\n%s", plainScreen(m))
	}
}

// A late confirmation for the user signed out since shows no sent row
// under the new user's name (found in the M2.3b2 spec review), and a sign-in
// as another account drops the previous one's (found in its code review).
func TestSentRowOfThisUserOnly(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, sentConf("general", "guest", at(4, 14, 29)))
	if strings.Contains(plainScreen(m), "rolling back now") {
		t.Errorf("the old user's post as a sent row\n%s", plainScreen(m))
	}
	feed(m, sentConf("general", "lars", at(4, 14, 29)))
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}, Previous: "lars", NewIdentity: true}})
	if strings.Contains(plainScreen(m), "rolling back now") {
		t.Errorf("Lars's sent row after the sign-in as Ada\n%s", plainScreen(m))
	}
}

// A sent row sorts where its message will (found in the code review): by
// its message_id, under the messages before it and over those after.
func TestSentRowWhereItsMessageGoes(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, sentConf("general", "lars", at(4, 14, 22)))
	sc := plainScreen(m)
	if i, j := strings.Index(sc, "rolling back now"), strings.Index(sc, "all quiet on #ops"); i < 0 || i > j {
		t.Errorf("the sent row is not before Bob's 14:25 message\n%s", sc)
	}
}

// A room still loading its first page shows its unsent posts, not only
// `loading…` (found in the code review): Up selects what you can see.
func TestOutboxRowsWhileLoading(t *testing.T) {
	m, _ := inputShell(Options{}, 100, 30)
	m.goTo(roomRef{0, "general"})
	feed(m, serverMsg{0, client.RoomView{RoomID: "general", Mode: store.Loading}})
	feed(m, outboxOf(post(1, "first", client.Queued)))
	if !strings.Contains(plainScreen(m), "first") {
		t.Errorf("no row while loading\n%s", plainScreen(m))
	}
}

// e on a post the client wrote since the row was drawn warns that it may
// still be posted (found in the code review).
func TestEditWrittenMeanwhileWarns(t *testing.T) {
	m, s := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "first", client.Queued)))
	s.states = map[uint64]client.EntryState{1: client.Sending} // written; no OutboxChanged yet
	keys(m, "up", "e")
	if m.notice == nil || !strings.Contains(m.notice.text.String(), "it may still be posted") || string(m.draft) != "first" {
		t.Errorf("notice %+v, draft %q", m.notice, string(m.draft))
	}
}

// Ctrl+C's question follows the outbox while open (found in the code
// review): its count changes, and with nothing left it closes.
func TestCtrlCQuestionFollowsOutbox(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, outboxOf(post(1, "a", client.Queued), post(2, "b", client.Queued)))
	keys(m, "ctrl+c")
	feed(m, outboxOf(post(2, "b", client.Queued)))
	if got := linePlain(m.status(100)); !strings.HasPrefix(got, " WRITE  quit and drop 1 unsent? y/N") {
		t.Errorf("status bar %q", got)
	}
	feed(m, outboxOf())
	if m.confirm != nil || m.top() != modeInput {
		t.Errorf("with nothing unsent: confirm %v, stack %s", m.confirm, badges(m))
	}
}

// Its own user back, a post failed as another user's waits out that
// user's retry_after again (found in the M2.3b2 fixups' re-check): the
// retry is `Enter retry in …`, not `R send as`.
func TestOutboxOwnUserBackWaits(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	e := post(1, "first", client.Failed)
	e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "lars"}
	e.RetryAt = time.Date(2026, 12, 8, 14, 31, 20, 0, time.UTC)
	feed(m, outboxOf(e))
	keys(m, "up")
	if st := linePlain(m.status(100)); strings.Contains(st, "R send as") || !strings.Contains(st, "Enter retry in 1m 20s") {
		t.Errorf("status %q", st)
	}
}

// twinView is #general's view with another author named as you are kept,
// after outShell (BACKLOG: your own pending and sent rows never tell your
// name apart from a twin's).
func twinView(m *Shell, names map[string]string, recs ...rec) serverMsg {
	v := viewOf(recs...)
	v.RoomID, v.Names = m.cur.id, names
	return serverMsg{0, v}
}

// ownPosts are a post still sending and one sent, of #general.
func ownPosts() serverMsg {
	return serverMsg{0, client.OutboxChanged{
		Entries:   []client.OutboxEntry{written(post(2, "back in 10 min", client.Sending), time.Now())},
		Confirmed: []client.Confirmed{{Key: 1, Post: client.Post{RoomID: "general", Text: "rolling back now"}, MessageID: strconv.FormatInt(at(4, 14, 29), 10), User: "lars"}},
	}}
}

// ownRows are the screen's lines of your pending and sent rows: those with
// the words "sent ·" or "sending", right of the sidebar, in the order
// drawn.
func ownRows(s string) []string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if strings.Contains(l, "sent ·") || strings.Contains(l, "sending") {
			_, r, _ := strings.Cut(l, "│")
			out = append(out, strings.TrimSpace(r))
		}
	}
	return out
}

// Your pending and sent rows are told apart from another author with your
// name, as your delivered messages are (§3.3.1, N86): both show
// "Lars (@lars)", none a bare "Lars".
func TestOutboxRowsToldApartFromTwin(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, twinView(m, nil,
		rec{id: at(4, 14, 22), from: "ada", name: "Ada", text: "deploy is done; anyone seeing errors?"},
		rec{id: at(4, 14, 26), from: "lars2", name: "Lars", text: "all quiet on #ops"}))
	feed(m, ownPosts())
	sc := plainScreen(m)
	if !strings.Contains(sc, "Lars (@lars2)  14:26") {
		t.Fatalf("the other Lars is not told apart\n%s", sc)
	}
	rows := ownRows(sc)
	if len(rows) != 2 {
		t.Fatalf("want a pending and a sent row, got %q\n%s", rows, sc)
	}
	for _, r := range rows {
		if !strings.HasPrefix(r, "Lars (@lars)  ") {
			t.Errorf("your row %q is not named Lars (@lars)\n%s", r, sc)
		}
	}
}

// N86: your pending and sent rows name you as the pane names your
// messages, by your kept name where the view has it, and count you under
// it: kept as "Lars B", they are "Lars B", not the signed-in "Lars" that
// the other author is kept as (the user's choice, 2026-12-18). That name is
// your user_id, so the other author's ID follows it.
func TestN86_OutboxRowsUnderKeptName(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, twinView(m, map[string]string{"lars": "Lars B", "x": "Lars"},
		rec{id: at(4, 14, 22), from: "lars", name: "Lars", text: "deploy is done; anyone seeing errors?"},
		rec{id: at(4, 14, 26), from: "x", name: "X", text: "all quiet on #ops"}))
	feed(m, ownPosts())
	sc := plainScreen(m)
	for _, want := range []string{"Lars B  14:22", "Lars (@x)  14:26"} {
		if !strings.Contains(sc, want) {
			t.Fatalf("no %q\n%s", want, sc)
		}
	}
	rows := ownRows(sc)
	if len(rows) != 2 {
		t.Fatalf("want a pending and a sent row, got %q\n%s", rows, sc)
	}
	for _, r := range rows {
		if !strings.HasPrefix(r, "Lars B  ") {
			t.Errorf("your row %q is not named Lars B\n%s", r, sc)
		}
	}
}

// A failed row of yours is told apart from a twin too (C2).
func TestOutboxFailedRowToldApartFromTwin(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	feed(m, twinView(m, nil,
		rec{id: at(4, 14, 26), from: "lars2", name: "Lars", text: "all quiet on #ops"}))
	feed(m, outboxOf(denied(post(1, "no way", client.Sending))))
	sc := plainScreen(m)
	found := false
	for l := range strings.SplitSeq(sc, "\n") {
		if _, r, ok := strings.Cut(l, "│"); ok && strings.Contains(r, "failed") {
			found = true
			if r = strings.TrimSpace(r); !strings.HasPrefix(r, "Lars (@lars)  ") {
				t.Errorf("failed row %q is not named Lars (@lars)\n%s", r, sc)
			}
		}
	}
	if !found {
		t.Fatalf("no failed row\n%s", sc)
	}
}

// With no user_id yet the row says "you"; a row made as another user is
// named by that user_id, whatever twin is in the room (F2, C3).
func TestOutboxRowNamesWithoutTwinRules(t *testing.T) {
	t.Run("no user_id", func(t *testing.T) {
		m, _ := inputShell(Options{}, 100, 30)
		m.goTo(roomRef{0, "general"})
		feed(m, outboxOf(post(1, "hello", client.Sending)))
		sc := plainScreen(m)
		if rows := ownRows(sc); len(rows) != 1 || !strings.HasPrefix(rows[0], "you  sending") {
			t.Errorf("want one pending row named you, got %q\n%s", rows, sc)
		}
	})
	t.Run("made as", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, twinView(m, nil,
			rec{id: at(4, 14, 26), from: "guest", name: "guest", text: "all quiet on #ops"},
			rec{id: at(4, 14, 27), from: "guest2", name: "guest", text: "twin"}))
		e := post(1, "mine", client.Failed)
		e.Failure = &client.Failure{Cause: client.OtherUser, MadeAs: "guest"}
		feed(m, outboxOf(e))
		sc := plainScreen(m)
		var rows []string
		for l := range strings.SplitSeq(sc, "\n") {
			if _, r, ok := strings.Cut(l, "│"); ok && strings.Contains(r, "failed") {
				rows = append(rows, strings.TrimSpace(r))
			}
		}
		// Its user_id alone, not your name: guest2 is also "guest".
		if len(rows) != 1 || !strings.HasPrefix(rows[0], "guest  failed") {
			t.Errorf("want one failed row named guest, got %q\n%s", rows, sc)
		}
	})
}

// A hostile kept name for you reaches your pending row clean (C5).
func TestOutboxKeptNameHostile(t *testing.T) {
	run := func(name string) *Shell {
		var u proto.User
		if err := proto.Unmarshal([]byte(`{"user_id":"lars","name":"`+hostile.JSON(name)+`MARK"}`), &u); err != nil {
			t.Fatal(err)
		}
		m, _ := outShell(Options{}, 100, 30)
		feed(m, twinView(m, map[string]string{"lars": u.Name.V},
			rec{id: at(4, 14, 26), from: "bob", name: "Bob", text: "all quiet on #ops"}))
		feed(m, outboxOf(written(post(1, "pending", client.Sending), time.Now())))
		return m
	}
	plain := screen(run(""))
	m := run(hostile.All)
	s := screen(m)
	if !strings.Contains(ansi.Strip(s), "MARK  sending") {
		t.Errorf("the pending row does not carry the kept name:\n%s", ansi.Strip(s))
	}
	hostile.Check(t, "kept name in an outbox row", s, hostile.Styles(plain))
}

// Cases outLines newly reaches through the pane's naming: a kept name
// cleared for you names your rows by your user_id, as your delivered
// headers; a pane with no view yet names them by the signed-in name.
func TestOutboxRowNamesNoKeptName(t *testing.T) {
	t.Run("cleared kept name", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, twinView(m, map[string]string{"lars": ""},
			rec{id: at(4, 14, 22), from: "lars", name: "Lars", text: "deploy is done; anyone seeing errors?"}))
		feed(m, ownPosts())
		sc := plainScreen(m)
		if !strings.Contains(sc, "lars  14:22") {
			t.Fatalf("your delivered header is not named lars\n%s", sc)
		}
		rows := ownRows(sc)
		if len(rows) != 2 {
			t.Fatalf("want a pending and a sent row, got %q\n%s", rows, sc)
		}
		for _, r := range rows {
			if !strings.HasPrefix(r, "lars  ") {
				t.Errorf("your row %q is not named lars\n%s", r, sc)
			}
		}
	})
	t.Run("no view", func(t *testing.T) {
		m, _ := inputShell(Options{}, 100, 30)
		m.goTo(roomRef{0, "general"})
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars", Name: proto.Some("Lars")}}})
		feed(m, outboxOf(post(1, "hello", client.Sending)))
		sc := plainScreen(m)
		if rows := ownRows(sc); len(rows) != 1 || !strings.HasPrefix(rows[0], "Lars  sending") {
			t.Errorf("want one pending row named Lars, got %q\n%s", rows, sc)
		}
	})
}

// N86: a post to a room no longer listed is drawn in the server's first
// room, and named by that pane's view and authors, as its other rows are
// (decided by the user, 2026-12-18): another Lars there tells you apart.
func TestN86_GoneRoomRowNamedByItsPane(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	first, _ := m.firstRoom(0)
	m.goTo(first)
	v := viewOf(rec{id: at(4, 14, 26), from: "lars2", name: "Lars", text: "all quiet"})
	v.RoomID = first.id
	feed(m, serverMsg{0, v})
	feed(m, outboxOf(written(client.OutboxEntry{Key: 1, Post: client.Post{RoomID: "gone", Text: "lost?", Format: "markdown"}, State: client.Sending}, time.Now())))
	sc := plainScreen(m)
	if !strings.Contains(sc, "Lars (@lars2)  14:26") {
		t.Fatalf("the other Lars is not told apart in %+v\n%s", first, sc)
	}
	rows := ownRows(sc)
	if len(rows) != 1 || !strings.HasPrefix(rows[0], "Lars (@lars)  sending") {
		t.Errorf("want one row named Lars (@lars), got %q\n%s", rows, sc)
	}
}

// A room keeps maxSent sent rows: one past it, the oldest goes and the
// newest stays (docs/DESIGN.md §4.6).
func TestSentRowsBounded(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	conf := func(n int) serverMsg {
		return serverMsg{0, client.OutboxChanged{Confirmed: []client.Confirmed{{Key: uint64(n), Post: client.Post{RoomID: "general", Text: fmt.Sprintf("post %d", n)}, MessageID: strconv.FormatInt(at(4, 14, 29)+int64(n), 10)}}}}
	}
	for n := 1; n <= maxSent+1; n++ {
		feed(m, conf(n))
	}
	sent := m.panes[m.cur].sent
	if len(sent) == 0 {
		t.Fatalf("no sent rows; want %d", maxSent)
	}
	if len(sent) != maxSent || sent[0].text != "post 2" || sent[maxSent-1].text != fmt.Sprintf("post %d", maxSent+1) {
		t.Errorf("%d sent rows, first %q; want %d, the oldest dropped", len(sent), sent[0].text, maxSent)
	}
}
