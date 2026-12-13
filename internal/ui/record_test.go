package ui

import (
	"bytes"
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/laraande/apron-tui/internal/client"
)

// statusShell is unreadShell with the record on, after the terminal
// answered the query.
func statusShell(t *testing.T, now *time.Time) *Shell {
	t.Helper()
	m, _ := unreadShell(t, 100, 24, 3, 3, now)
	m.opts.Status = true
	m.Init()
	feed(m, tea.ProgramStatusSupportMsg{})
	return m
}

// shownRecord is the record the view holds, "" for none, "clear" for a
// clear, else its message.
func shownRecord(t *testing.T, m *Shell) string {
	t.Helper()
	ps := m.View().ProgramStatus
	switch {
	case ps == nil:
		return ""
	case ps.ID != StatusID:
		t.Fatalf("record %+v: want id %s", ps, StatusID)
	case ps.State == tea.ProgramStateClear:
		return "clear"
	case ps.State != tea.ProgramStateDone || ps.App != "apron-tui":
		t.Fatalf("record %+v: want done, app apron-tui", ps)
	}
	return ps.Message
}

func unread(room string, count, mentions, replies int) serverMsg {
	return serverMsg{0, client.Unread{RoomID: room, Count: count, Mentions: mentions, Replies: replies, Reset: true}}
}

func roomScope(room string, private, joined, muted bool) serverMsg {
	return serverMsg{0, client.RoomScope{RoomID: room, Private: private, Joined: joined, Muted: muted}}
}

// docs/DESIGN.md §8.11, the M2.2f4 mockup: nothing is shown until the
// terminal answers; then a clear for what a killed run left, and a done
// record of counts in fixed words once something for you is unread.
func TestStatusRecord(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.Status = true
	m.Init()
	if got := shownRecord(t, m); got != "" {
		t.Errorf("before the answer: %q", got)
	}
	feed(m, tea.ProgramStatusSupportMsg{})
	if got := shownRecord(t, m); got != "clear" {
		t.Errorf("answered: %q, want a clear first", got)
	}
	feed(m, roomScope("o", false, true, false), unread("o", 3, 2, 1))
	if got := shownRecord(t, m); got != "2 mentions · 1 reply" {
		t.Errorf("record %q", got)
	}
	now = now.Add(statusEvery)
	feed(m, unread("o", 0, 0, 0))
	if got := shownRecord(t, m); got != "clear" {
		t.Errorf("read: %q, want a clear", got)
	}
}

// A terminal that answers another query first (tmux, Ghostty), or not at
// all, gets no record in that run.
func TestStatusNotAnswered(t *testing.T) {
	for _, first := range []tea.Msg{uv.PrimaryDeviceAttributesEvent{62, 22}, statusWaitMsg{1}} {
		var now time.Time
		m, _ := unreadShell(t, 100, 24, 3, 3, &now)
		m.opts.Status = true
		m.Init()
		feed(m, first, tea.ProgramStatusSupportMsg{}, roomScope("o", false, true, false), unread("o", 1, 1, 0))
		if got := shownRecord(t, m); got != "" || m.record.answer != statusNo {
			t.Errorf("%T first: record %q", first, got)
		}
	}
	// notify without "status": no query, no record.
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	if cmd := m.statusQuery(); cmd != nil {
		t.Error("queried with status off")
	}
	feed(m, tea.ProgramStatusSupportMsg{}, roomScope("o", false, true, false), unread("o", 1, 1, 0))
	if got := shownRecord(t, m); got != "" {
		t.Errorf("status off: record %q", got)
	}
}

// What counts is what rings the bell under notify_about, each message
// once; a muted room counts its mentions; a silenced server nothing.
func TestStatusCounts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		about client.NotifyWhy
		msgs  []tea.Msg
		want  string
	}{
		{"a joined room", 0, []tea.Msg{roomScope("o", false, true, false), unread("o", 5, 1, 1)}, "1 mention · 1 reply"},
		{"a private room", 0, []tea.Msg{roomScope("o", true, true, false), unread("o", 5, 1, 1)}, "1 mention · 1 reply · 3 private messages"},
		{"joined chosen", client.WhyJoined | client.WhyMention, []tea.Msg{roomScope("o", false, true, false), unread("o", 5, 1, 1)}, "1 mention · 4 messages"},
		{"replies not chosen, private", client.WhyMention | client.WhyPrivate, []tea.Msg{roomScope("o", true, true, false), unread("o", 5, 1, 1)}, "1 mention · 4 private messages"},
		{"muted", 0, []tea.Msg{roomScope("o", true, true, true), unread("o", 5, 1, 1)}, "1 mention"},
		{"two rooms", 0, []tea.Msg{roomScope("o", true, true, false), unread("o", 1, 0, 0), roomScope("g", false, true, false), unread("g", 2, 2, 0)}, "2 mentions · 1 private message"},
		{"dnd", 0, []tea.Msg{roomScope("o", true, true, false), unread("o", 5, 1, 1), serverMsg{0, client.Quiet{On: true, DND: true}}}, "clear"},
		{"counts unknown", 0, []tea.Msg{roomScope("d", true, true, false), unread("d", 5, 1, 1)}, "clear"},
	} {
		var now time.Time
		m := statusShell(t, &now)
		m.opts.NotifyAbout = tc.about
		feed(m, tc.msgs...)
		now = now.Add(statusEvery) // past what the rate rule held back
		feed(m, statusTick{at: now})
		if got := shownRecord(t, m); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A timed mute or quiet ends with no event: the shell wakes then.
func TestStatusTimedMuteEnds(t *testing.T) {
	var now time.Time
	m := statusShell(t, &now)
	end := now.Add(time.Minute)
	feed(m, serverMsg{0, client.RoomScope{RoomID: "o", Joined: true, Private: true, Muted: true, MutedUntil: end}})
	feed(m, unread("o", 2, 0, 0))
	if got := shownRecord(t, m); got != "clear" {
		t.Errorf("muted: %q", got)
	}
	if m.record.tickAt != end {
		t.Errorf("tick at %v, want the mute's end %v", m.record.tickAt, end)
	}
	now = end
	feed(m, statusTick{at: end})
	if got := shownRecord(t, m); got != "2 private messages" {
		t.Errorf("mute ended: %q", got)
	}
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true, Until: now.Add(time.Hour)}})
	if got := shownRecord(t, m); got != "clear" {
		t.Errorf("quiet: %q", got)
	}
	now = now.Add(time.Hour)
	feed(m, statusTick{at: now})
	if got := shownRecord(t, m); got != "2 private messages" {
		t.Errorf("quiet ended: %q", got)
	}
}

// At most one report a second, the last always; fewer at once.
func TestStatusRate(t *testing.T) {
	var now time.Time
	m := statusShell(t, &now)
	feed(m, roomScope("o", true, true, false), unread("o", 1, 0, 0))
	if got := shownRecord(t, m); got != "1 private message" {
		t.Fatalf("first: %q", got)
	}
	now = now.Add(300 * time.Millisecond)
	feed(m, unread("o", 2, 0, 0))
	now = now.Add(300 * time.Millisecond)
	feed(m, unread("o", 3, 0, 0))
	if got := shownRecord(t, m); got != "1 private message" {
		t.Errorf("within a second: %q, want the first kept", got)
	}
	due := m.record.tickAt
	if want := now.Add(400 * time.Millisecond); due != want {
		t.Errorf("tick at %v, want %v", due, want)
	}
	now = due
	feed(m, statusTick{at: due})
	if got := shownRecord(t, m); got != "3 private messages" {
		t.Errorf("held back: %q, want the last", got)
	}
	now = now.Add(100 * time.Millisecond)
	feed(m, unread("o", 1, 0, 0))
	if got := shownRecord(t, m); got != "1 private message" {
		t.Errorf("fewer: %q, want at once", got)
	}
}

func TestStatusWords(t *testing.T) {
	for _, tc := range []struct {
		c    statusCounts
		want string
	}{
		{statusCounts{}, ""},
		{statusCounts{mentions: 1}, "1 mention"},
		{statusCounts{mentions: 2, replies: 1, private: 1}, "2 mentions · 1 reply · 1 private message"},
		{statusCounts{replies: 2, private: 3, other: 1}, "2 replies · 3 private messages · 1 message"},
	} {
		if got := tc.c.String(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.c, got, tc.want)
		}
	}
}

// syncWriter is a writer the test reads after RunShell returned.
type syncWriter struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// A fake terminal: RunShell queries it; one that answers gets its record
// cleared at exit, also when the caller ends the UI (a signal); one that
// answers only the device attributes gets nothing.
func TestRunShellStatus(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		clear       bool
	}{
		{"answers", "\x1b]7501;?:states=idle,working,done,blocked,error\x1b\\\x1b[?62;22c", true},
		{"does not answer", "\x1b[?62;22c", false},
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		out := &syncWriter{}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- RunShell(ctx, r, out, nil, Options{Status: true}) }()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(out.String(), "\x1b]7501;?") && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if s := out.String(); !strings.Contains(s, "\x1b]7501;?") || !strings.Contains(s, "\x1b[c") {
			t.Fatalf("%s: the query was not written: %q", tc.name, s)
		}
		if _, err := w.WriteString(tc.reply); err != nil {
			t.Fatal(err)
		}
		if tc.clear {
			// The answer is in once the view writes its first clear (found
			// by the code review: a fixed sleep was flaky under -race).
			for strings.Count(out.String(), ClearStatus) == 0 && time.Now().Before(deadline.Add(5*time.Second)) {
				time.Sleep(10 * time.Millisecond)
			}
		} else {
			time.Sleep(200 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("RunShell: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("RunShell did not return")
		}
		w.Close()
		r.Close()
		if got := strings.Count(out.String(), ClearStatus) == 2 && strings.HasSuffix(out.String(), ClearStatus); got != tc.clear {
			t.Errorf("%s: cleared at exit %v, want %v; wrote %q", tc.name, got, tc.clear, out.String())
		}
	}
}

// FuzzStatusReply feeds the shell what the terminal sends at start as
// Bubble Tea's decoder reads it (terminal input: untrusted bytes), and
// checks the record: shown only when the query's answer came before the
// device attributes, its id and app fixed, its message fixed words, and
// nothing of the input in what reaches the terminal.
func FuzzStatusReply(f *testing.F) {
	for _, s := range []string{
		"\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\\x1b[?62;22c",
		"\x1b]7501;?\x07",
		"\x1b[?62;22c\x1b]7501;?\x1b\\",
		"\x1b]7501;state=done:msg=aGk=\x1b\\",
		"\x1b]7501;?:states=working\x1b\\",
		"x\x1b]7501;\x1b\\",
	} {
		f.Add([]byte(s), uint8(2))
	}
	f.Fuzz(func(t *testing.T, in []byte, n uint8) {
		var now time.Time
		m, _ := unreadShell(t, 100, 24, 3, 3, &now)
		m.opts.Status = true
		m.Init()
		var d uv.EventDecoder
		want := statusAsking
		for len(in) > 0 {
			k, ev := d.Decode(in)
			if k <= 0 {
				break
			}
			in = in[k:]
			switch ev.(type) {
			case uv.ProgramStatusSupportEvent:
				if want == statusAsking {
					want = statusYes
				}
				feed(m, tea.ProgramStatusSupportMsg{})
			case uv.PrimaryDeviceAttributesEvent:
				if want == statusAsking {
					want = statusNo
				}
				feed(m, ev)
			}
		}
		feed(m, roomScope("o", true, true, false), unread("o", int(n), int(n)/2, 0))
		if m.record.answer != want {
			t.Fatalf("answer %v, want %v", m.record.answer, want)
		}
		ps := m.View().ProgramStatus
		if (ps != nil) != (want == statusYes) {
			t.Fatalf("record %+v with answer %v", ps, want)
		}
		if ps == nil {
			return
		}
		if ps.ID != StatusID || ps.State == tea.ProgramStateDone && ps.App != "apron-tui" {
			t.Fatalf("record %+v", ps)
		}
		for _, r := range ps.Message {
			if !strings.ContainsRune("0123456789 ·abcdegilmnoprstvy", r) {
				t.Fatalf("message %q: not fixed words", ps.Message)
			}
		}
	})
}

// The scopes of rooms that went are dropped (found by the code review).
func TestStatusScopesPruned(t *testing.T) {
	var now time.Time
	m := statusShell(t, &now)
	feed(m, roomScope("o", true, true, true))
	feed(m, serverMsg{0, client.RoomsUpdated{Left: []string{"o"}}})
	if _, ok := m.servers[0].scopes["o"]; ok {
		t.Error("the scope of a room left is kept")
	}
}

// N99: a read message an edit made mention you counts as a mention only:
// with mentions not chosen it counts nowhere, as it does not ring (found
// by the spec review), while a new message of a private room counts.
func TestN99_EditedMentionCountsAsMentionOnly(t *testing.T) {
	var now time.Time
	m := statusShell(t, &now)
	m.opts.NotifyAbout = client.WhyPrivate
	feed(m, roomScope("o", true, true, false),
		serverMsg{0, client.Unread{RoomID: "o", Count: 2, Mentions: 2, EditedMentions: 1, Reset: true}})
	if got := shownRecord(t, m); got != "1 private message" {
		t.Errorf("record %q, want the new message only", got)
	}
}
