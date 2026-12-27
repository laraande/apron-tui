package ui

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// The window title's unread count (docs/DESIGN.md §8.1; slice M3.11a,
// docs/briefs/M3.11a.md).

// windowTitleShell is unreadShell with title_unread on and no record: room g is
// in view and read, room o has nothing.
func windowTitleShell(t *testing.T, now *time.Time) *Shell {
	t.Helper()
	m, _ := unreadShell(t, 100, 24, 3, 3, now)
	m.opts.TitleUnread = true
	m.Init()
	return m
}

func title(m *Shell) string { return m.View().WindowTitle }

// titleOf is the title that says n.
func titleOf(n int) string {
	if n == 0 {
		return "apron-tui"
	}
	return "apron-tui (" + strconv.Itoa(n) + ")"
}

func wantTitle(t *testing.T, m *Shell, n int, when string) {
	t.Helper()
	if got := title(m); got != titleOf(n) {
		t.Errorf("%s: title %q, want %q", when, got, titleOf(n))
	}
}

// secondServer lists rooms g and o on the second server.
func secondServer(m *Shell) {
	feed(m, serverMsg{1, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "lab"}, {ID: "o", Title: "den"}}}})
}

func unreadOn(i int, room string, count, mentions, replies int) serverMsg {
	return serverMsg{i, client.Unread{RoomID: room, Count: count, Mentions: mentions, Replies: replies, Reset: true}}
}

func scopeOn(i int, room string, private, joined bool) serverMsg {
	return serverMsg{i, client.RoomScope{RoomID: room, Private: private, Joined: joined}}
}

// C1 (B1): mentions, replies and private messages on two servers give their
// sum, each message once; with joined in notify_about, joined rooms'
// messages count too.
func TestTitleUnreadTwoServers(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	secondServer(m)
	feed(m, scopeOn(0, "o", true, true), unreadOn(0, "o", 5, 2, 1),
		scopeOn(1, "g", false, true), unreadOn(1, "g", 4, 1, 1),
		scopeOn(1, "o", true, true), unreadOn(1, "o", 2, 0, 0))
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	// 5 (server 0) + 2 (the joined room's mention and reply) + 2.
	wantTitle(t, m, 9, "default notify_about")

	m.opts.NotifyAbout = DefaultNotifyAbout | client.WhyJoined
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	wantTitle(t, m, 11, "joined chosen")
}

// C2 (B1): for random rooms, scopes and notify_about values, the settled
// title says the sum of statusCounts.
func TestTitleUnreadIsRecordSum(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	secondServer(m)
	r := rand.New(rand.NewPCG(1, 2))
	b := func() bool { return r.IntN(2) == 0 }
	seen := map[int]bool{}
	for range 500 {
		i, room := r.IntN(2), []string{"g", "o"}[r.IntN(2)]
		if i == 0 {
			room = "o" // g of the first server is in view
		}
		switch r.IntN(4) {
		case 0:
			n := r.IntN(9)
			men := r.IntN(n + 1)
			feed(m, serverMsg{i, client.Unread{RoomID: room, Count: n, Mentions: men, Replies: r.IntN(n - men + 1),
				EditedMentions: r.IntN(men + 1), Lower: b(), Reset: true}})
		case 1:
			feed(m, serverMsg{i, client.RoomScope{RoomID: room, Private: b(), Joined: b(), Muted: b()}})
		case 2:
			m.opts.NotifyAbout = client.NotifyWhy(r.IntN(16))
		case 3:
			q := r.IntN(4) == 0
			feed(m, serverMsg{i, client.Quiet{On: q, DND: q && b()}})
		}
		now = now.Add(statusEvery)
		feed(m, statusTick{at: now})
		c := m.statusCounts()
		n := c.mentions + c.replies + c.private + c.other
		seen[n] = true
		wantTitle(t, m, n, "settled")
		if t.Failed() {
			t.FailNow()
		}
	}
	if len(seen) < 5 {
		t.Errorf("only %d different counts were tried", len(seen))
	}
}

// C3 (B2, B4): a muted room counts only mentions, a paused server and one
// on dnd nothing, and a timed mute or pause that ends changes the title at
// the tick, with no record.
func TestTitleUnreadMutes(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	feed(m, serverMsg{0, client.RoomScope{RoomID: "o", Private: true, Joined: true, Muted: true}}, unread("o", 5, 1, 1))
	wantTitle(t, m, 1, "muted room")
	now = now.Add(statusEvery)
	feed(m, roomScope("o", true, true, false))
	wantTitle(t, m, 5, "unmuted")
	feed(m, serverMsg{0, client.Quiet{On: true, DND: true}})
	wantTitle(t, m, 0, "dnd")
	now = now.Add(statusEvery)
	feed(m, serverMsg{0, client.Quiet{}})
	wantTitle(t, m, 5, "dnd off")

	end := now.Add(time.Minute)
	feed(m, serverMsg{0, client.RoomScope{RoomID: "o", Private: true, Joined: true, Muted: true, MutedUntil: end}})
	wantTitle(t, m, 1, "timed mute")
	if m.record.answer != statusNo || m.record.tickAt != end {
		t.Fatalf("answer %v, tick at %v; want no record and a tick at %v", m.record.answer, m.record.tickAt, end)
	}
	now = end
	feed(m, statusTick{at: end})
	wantTitle(t, m, 5, "mute ended")

	now = now.Add(statusEvery)
	end = now.Add(time.Hour)
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true, Until: end}})
	wantTitle(t, m, 0, "paused")
	if m.record.tickAt != end {
		t.Fatalf("tick at %v, want the pause's end %v", m.record.tickAt, end)
	}
	now = end
	feed(m, statusTick{at: end})
	wantTitle(t, m, 5, "pause ended")
}

// C4 (B3): the number stays while you look at apron-tui, in the room,
// help, the Preferences and the switcher, and goes when read; at zero, and
// on the welcome screen, the title is plain.
func TestTitleUnreadStaysUntilRead(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	wantTitle(t, m, 0, "nothing unread")
	feed(m, roomScope("o", true, true, false), unread("o", 2, 0, 0))
	for _, step := range []struct {
		keys []string
		top  mode
	}{{[]string{"esc"}, modeSelection}, {[]string{"?"}, modeHelp}, {[]string{"esc", "f2"}, modePrefs},
		{[]string{"esc", "ctrl+k"}, modeSwitch}, {[]string{"esc", "esc"}, modeInput}} {
		keys(m, step.keys...)
		if m.top() != step.top {
			t.Fatalf("%v: mode %s", step.keys, badges(m))
		}
		now = now.Add(statusEvery)
		wantTitle(t, m, 2, badges(m))
	}
	keys(m, "ctrl+n")
	if m.cur.id != "o" {
		t.Fatalf("current %q, want o", m.cur.id)
	}
	// The room is open and unread: the terminal is not attended.
	feed(m, tea.BlurMsg{}, unread("o", 3, 0, 0))
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	wantTitle(t, m, 3, "open and unread")
	feed(m, unread("o", 0, 0, 0))
	wantTitle(t, m, 0, "read")

	w := shellWith(Options{TitleUnread: true}, 80, 20, nil)
	wantTitle(t, w, 0, "welcome")
}

// C5 (B4): the title counts with notify = [], while the terminal has not
// answered, and after it answered no.
func TestTitleUnreadNeedsNoRecord(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status bool
		answer []tea.Msg
		want   statusAnswer
	}{
		{"notify = []", false, nil, statusNo},
		{"not answered", true, nil, statusAsking},
		{"answered no", true, []tea.Msg{uv.PrimaryDeviceAttributesEvent{62, 22}}, statusNo},
		{"no answer in time", true, []tea.Msg{statusWaitMsg{1}}, statusNo},
	} {
		var now time.Time
		m, _ := unreadShell(t, 100, 24, 3, 3, &now)
		m.opts.TitleUnread, m.opts.Status = true, tc.status
		m.Init()
		feed(m, tc.answer...)
		feed(m, roomScope("o", true, true, false), unread("o", 2, 1, 0))
		wantTitle(t, m, 2, tc.name)
		if m.record.answer != tc.want {
			t.Errorf("%s: answer %v", tc.name, m.record.answer)
		}
	}
}

// C6 (B5): the plain number, with no 99+ and no + for a lower bound.
func TestTitleUnreadPlainNumber(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	feed(m, roomScope("o", true, true, false),
		serverMsg{0, client.Unread{RoomID: "o", Count: 1234, Lower: true, Reset: true}})
	if got := title(m); got != "apron-tui (1234)" {
		t.Errorf("title %q", got)
	}
}

// C10 (B8): with the setting off the title is plain, whatever is unread.
func TestTitleUnreadOff(t *testing.T) {
	var now time.Time
	m := statusShell(t, &now)
	feed(m, roomScope("o", true, true, false), unread("o", 7, 2, 1))
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	wantTitle(t, m, 0, "off")
}

// C7 (B6): at most one rise a second, the last always; a fall at once.
func TestTitleUnreadRate(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	start := now
	at := func(d time.Duration) { now = start.Add(d * time.Millisecond) }
	count := func(n int) { feed(m, unread("o", n, 0, 0)) }
	feed(m, roomScope("o", true, true, false))
	count(2)
	wantTitle(t, m, 2, "first")

	at(300)
	count(3)
	wantTitle(t, m, 2, "a second rise within a second")
	due := m.record.tickAt
	if want := start.Add(time.Second); due != want {
		t.Fatalf("tick at %v, want %v", due, want)
	}
	at(600)
	count(4)
	wantTitle(t, m, 2, "two held")
	if m.record.tickAt != due {
		t.Errorf("the time due moved to %v", m.record.tickAt)
	}
	now = due
	feed(m, statusTick{at: due})
	wantTitle(t, m, 4, "the newest at the tick")

	at(1100)
	count(1)
	wantTitle(t, m, 1, "a fall at once")

	// A fall starts a new second.
	at(1500)
	count(5)
	wantTitle(t, m, 1, "a rise after a fall")
	due = m.record.tickAt
	if want := start.Add(2100 * time.Millisecond); due != want {
		t.Fatalf("tick at %v, want %v", due, want)
	}
	// Held, and it falls to the shown one: nothing held.
	at(1600)
	count(1)
	now = due
	feed(m, statusTick{at: due})
	wantTitle(t, m, 1, "held fell to the shown one")
	if m.winTitle.at != start.Add(1100*time.Millisecond) {
		t.Errorf("the time of the last change moved to %v", m.winTitle.at)
	}

	// Held, and it falls below the shown one, or to another one above it.
	at(3000)
	count(3)
	at(3100)
	count(6)
	count(5)
	wantTitle(t, m, 3, "held, a lower one above shown")
	count(1)
	wantTitle(t, m, 1, "held, below shown")

	// A stale tick, and one with nothing held, change nothing.
	before := m.winTitle
	for _, d := range []time.Duration{3200, 9000} {
		at(d)
		feed(m, statusTick{at: start})
		if m.winTitle != before {
			t.Errorf("a stale tick: %+v, want %+v", m.winTitle, before)
		}
	}
}

// C8 (B6): the record and the title each keep their own time.
func TestTitleUnreadAndRecordKeepTheirOwnTime(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.TitleUnread, m.opts.Status = true, true
	m.Init()
	start := now
	at := func(d time.Duration) { now = start.Add(d * time.Millisecond) }
	feed(m, roomScope("o", true, true, false), unread("o", 1, 0, 0))
	wantTitle(t, m, 1, "before the answer")
	at(900)
	feed(m, tea.ProgramStatusSupportMsg{}) // the clear for a killed run
	feed(m, statusTick{at: now})
	if got := shownRecord(t, m); got != "1 private message" {
		t.Fatalf("answered: %q", got)
	}
	// The record's report at 900 does not hold the title back.
	at(1000)
	feed(m, unread("o", 2, 0, 0))
	wantTitle(t, m, 2, "after the record's report")
	if got := shownRecord(t, m); got != "1 private message" {
		t.Errorf("record %q, want it held", got)
	}
	at(1900)
	feed(m, statusTick{at: m.record.tickAt})
	if got := shownRecord(t, m); got != "2 private messages" {
		t.Errorf("record %q, want the last", got)
	}
	// The title's change does not hold the record back: the sum falls
	// while the record's parts move, so only the title shows at once.
	at(5000)
	feed(m, unread("o", 3, 0, 0))
	at(6500)
	feed(m, unread("o", 3, 1, 0)) // the parts change, the sum does not
	at(7000)
	feed(m, unread("o", 2, 2, 0))
	wantTitle(t, m, 2, "fewer")
	if got := shownRecord(t, m); got != "1 mention · 2 private messages" {
		t.Errorf("record %q, want it held", got)
	}
	at(7500)
	feed(m, statusTick{at: m.record.tickAt})
	if got := shownRecord(t, m); got != "2 mentions" {
		t.Errorf("record %q, want the last", got)
	}
}

// C9 (B1): a sign-out, another user signing in and a room that goes leave
// the title with what statusCounts returns.
func TestTitleUnreadFollowsTheCounts(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   []tea.Msg
	}{
		{"signed out", []tea.Msg{serverMsg{0, client.StateChanged{State: client.SignedOut}}}},
		{"another user", []tea.Msg{serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "ada"}},
			serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}}}}}},
		{"a room goes", []tea.Msg{roomsLeave(0, "o")}},
		{"a lost connection", []tea.Msg{serverMsg{0, client.StateChanged{State: client.Backoff}}}},
	} {
		var now time.Time
		m := windowTitleShell(t, &now)
		feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada"}}},
			roomScope("o", true, true, false), unread("o", 3, 0, 0))
		wantTitle(t, m, 3, tc.name+": before")
		now = now.Add(statusEvery)
		feed(m, tc.do...)
		c := m.statusCounts()
		wantTitle(t, m, c.mentions+c.replies+c.private+c.other, tc.name)
		if tc.name == "a room goes" && title(m) != "apron-tui" {
			t.Errorf("%s: title %q", tc.name, title(m))
		}
	}
}

// C11 (B8): a reload that turns the setting on shows the count at once; one
// that turns it off gives the plain title at once; one that changes
// notify_about is paced as any change.
func TestTitleUnreadReload(t *testing.T) {
	on := false
	var about client.NotifyWhy
	next := func() PrefsReload {
		p, o := samplePrefs()
		v := on
		p.TitleUnread, o.TitleUnread, o.NotifyAbout, o.Prefs = &v, on, about, p
		return PrefsReload{Opts: o}
	}
	m := prefsShell(reloadable(next), 100, 60)
	now := paneNow
	// No Init: run would wait out the ticks.
	m.now = func() time.Time { return now }
	feed(m, roomScope("o", true, true, false), unread("o", 2, 0, 0))
	keys(m, "f2")
	reload := func(v bool) {
		t.Helper()
		on = v
		run(m, keys(m, "r"))
		if m.opts.TitleUnread != v {
			t.Fatalf("title_unread is %v, want %v", m.opts.TitleUnread, v)
		}
	}
	reload(true)
	wantTitle(t, m, 2, "turned on")
	if !slices.Contains(m.prefsApplied, "title_unread") {
		t.Errorf("not marked as changed: %q", m.prefsApplied)
	}
	// Turning it on is no change: the next higher count shows at once.
	feed(m, unread("o", 3, 0, 0))
	wantTitle(t, m, 3, "the first rise after turning on")

	feed(m, unread("o", 4, 0, 0))
	wantTitle(t, m, 3, "held")
	reload(false)
	wantTitle(t, m, 0, "turned off with a count held")
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	wantTitle(t, m, 0, "the held count is dropped")

	feed(m, unread("o", 5, 0, 0))
	reload(true)
	wantTitle(t, m, 5, "on again")
	feed(m, unread("o", 6, 0, 0))
	reload(false)
	reload(true)
	wantTitle(t, m, 6, "on again within a second of a change")

	reload(false)
	feed(m, unread("o", 0, 0, 0))
	reload(true)
	wantTitle(t, m, 0, "turned on at zero")
	feed(m, unread("o", 1, 1, 0))
	wantTitle(t, m, 1, "the next message")

	// A new notify_about within a second of a change is held.
	feed(m, roomScope("r", false, true, false), unread("r", 4, 0, 0))
	now = now.Add(300 * time.Millisecond)
	about = DefaultNotifyAbout | client.WhyJoined
	run(m, keys(m, "r"))
	now = now.Add(100 * time.Millisecond)
	wantTitle(t, m, 1, "notify_about changed within a second")
	now = now.Add(statusEvery)
	feed(m, statusTick{at: now})
	wantTitle(t, m, 5, "once due")
}

// C15 (B9, S-M11): no server string reaches the title.
func TestTitleUnreadHostile(t *testing.T) {
	var now time.Time
	m := windowTitleShell(t, &now)
	feed(m,
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: hostile.All}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some(hostile.All)}}},
		serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: hostile.All}, {ID: "o", Title: hostile.All}}}},
		serverMsg{0, viewOf(rec{id: at(0, 9, 0), from: hostile.All, name: hostile.All, text: hostile.All})},
		roomScope("o", true, true, false))
	plain := regexp.MustCompile(`^apron-tui( \([0-9]+\))?$`)
	for _, n := range []int{0, 1, 4000} {
		now = now.Add(statusEvery)
		feed(m, unread("o", n, 0, 0))
		if got := title(m); !plain.MatchString(got) || got != titleOf(n) {
			t.Errorf("%d unread: title %q", n, got)
		}
	}
}

// C16 (B6): an update walks the rooms at most once with the record and the
// title on, and never with both off.
func TestTitleUnreadWalksRoomsOnce(t *testing.T) {
	for _, tc := range []struct {
		status, title bool
		want          int
	}{{true, true, 1}, {true, false, 1}, {false, true, 1}, {false, false, 0}} {
		var now time.Time
		m, _ := unreadShell(t, 100, 24, 3, 3, &now)
		m.opts.Status, m.opts.TitleUnread = tc.status, tc.title
		m.Init()
		feed(m, tea.ProgramStatusSupportMsg{})
		for _, msg := range []tea.Msg{roomScope("o", true, true, false), unread("o", 2, 0, 0), statusTick{at: now}} {
			before := m.record.walks
			feed(m, msg)
			if got := m.record.walks - before; got != tc.want {
				t.Errorf("status %v, title %v, %T: %d walks, want %d", tc.status, tc.title, msg, got, tc.want)
			}
		}
	}
}
