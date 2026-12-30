package ui

import (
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
)

// unreadEvs are the M2.2f mockup's rooms: #ops with two mentions, #design
// with unread messages, the DM with one; #random's recovery still runs
// (…), and a room of Home Lab mentions you with a lower bound.
func unreadEvs() []tea.Msg {
	return []tea.Msg{
		serverMsg{0, client.Unread{RoomID: "ops", R: 10, Count: 5, Mentions: 2}},
		serverMsg{0, client.Unread{RoomID: "design", R: 10, Count: 3}},
		serverMsg{0, client.Unread{RoomID: "dm", R: 10, Count: 1}},
		serverMsg{0, client.Unread{RoomID: "general", R: 10}},
		serverMsg{1, client.Unread{RoomID: "rm-4f2a91", Count: 2, Mentions: 1, Lower: true}},
	}
}

// TestUnreadMarksGolden pins the unread marks (the M2.2f mockup's
// decision 1A): ● or the mention count at the row's end, (1+) for a lower
// bound, … while not known, the name bold; the current room's mark in its
// reverse video; without a sidebar, "· 4 unread elsewhere (3)" in the
// header. At 100, 72, and 44 columns, in ASCII and without color.
func TestUnreadMarksGolden(t *testing.T) {
	servers, ev := roomServers()
	ev = append(ev, unreadEvs()...)
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"full", Options{}, 100, 22, nil},
		{"current", Options{}, 100, 22, []string{"ctrl+n"}}, // #ops, current
		{"narrow", Options{}, 72, 22, nil},
		{"phone", Options{}, 44, 22, nil},
		{"ascii", Options{ASCII: true}, 72, 22, nil},
		{"nocolor", Options{NoColor: true}, 72, 22, []string{"ctrl+n"}},
		{"switcher", Options{}, 100, 22, []string{"ctrl+k"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			// Not attended: the current room keeps its marks.
			feed(m, tea.BlurMsg{})
			keysNoInput(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// keysNoInput presses keys while keeping the terminal unattended: each
// key is input, so a FocusOut follows it.
func keysNoInput(m *Shell, names ...string) {
	for _, n := range names {
		keys(m, n)
		feed(m, tea.BlurMsg{})
	}
}

// unreadShell is #general (g) holding n messages one minute apart, R
// after message r (0: none read), its counts sent as the session would;
// the clock is *now.
func unreadShell(t *testing.T, w, h, n, r int, now *time.Time) (*Shell, []rec) {
	t.Helper()
	recs := make([]rec, n)
	for i := range recs {
		recs[i] = rec{id: at(0, 8, 0) + int64(i)*60_000, from: []string{"bob", "carol"}[i%2], text: "message " + string(rune('a'+i%26))}
	}
	*now = paneNow
	m := paneShell(Options{}, w, h, recs...)
	m.now = func() time.Time { return *now }
	var rid store.LogID
	if r > 0 {
		rid = store.LogID(recs[r-1].id)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: rid, Count: n - r}})
	return m, recs
}

func readOf(m *Shell, id string) readState { return m.roomOf(roomRef{0, id}).read }

// [UX-6, V-UX-6]: with no focus events and recent input, the room in
// view becomes read; after a FocusOut, or idle_after without input (fake
// clock), it does not, until a key.
func TestUX6_AttendedRule(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 5, 3, &now)
	newest := store.LogID(recs[4].id)
	keys(m, "a")
	if got := readOf(m, "g"); got.r != newest || got.unread != 0 {
		t.Fatalf("attended, the newest message in view: %+v, want read to %d", got, newest)
	}

	// A FocusOut: what comes is not read; "away" after away_after.
	feed(m, tea.BlurMsg{})
	more := append(recs, rec{id: at(0, 9, 0), from: "bob", text: "meanwhile"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: newest, Count: 1}})
	if got := readOf(m, "g"); got.r != newest || got.unread != 1 {
		t.Errorf("focus out: %+v, want not read", got)
	}
	if s := plainScreen(m); strings.Contains(s, "away") {
		t.Error("away shown before away_after")
	}
	now = now.Add(defaultAwayAfter)
	feed(m, attendTick{})
	if s := plainScreen(m); !strings.Contains(s, "away · not marking read · any key") {
		t.Errorf("no away after away_after:\n%s", s)
	}
	keys(m, "b")
	if got := readOf(m, "g"); got.r != store.LogID(at(0, 9, 0)) {
		t.Errorf("a key after focus out: %+v, want read", got)
	}

	// idle_after without input: not attended, with no focus event.
	now = now.Add(defaultIdleAfter)
	more = append(more, rec{id: at(0, 9, 1), from: "carol", text: "later on"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(at(0, 9, 0)), Count: 1}})
	if got := readOf(m, "g"); got.unread != 1 {
		t.Errorf("idle: %+v, want not read", got)
	}
	if s := plainScreen(m); !strings.Contains(s, "idle · not marking read · any key") {
		t.Errorf("no idle in the status bar:\n%s", s)
	}
	feed(m, tea.BlurMsg{}, tea.FocusMsg{}) // coming back to the window is input too
	if got := readOf(m, "g"); got.r != store.LogID(at(0, 9, 1)) || strings.Contains(plainScreen(m), "idle") {
		t.Errorf("after FocusIn: %+v", got)
	}
}

// The M2.2f mockup's decision 3: away_after and idle_after come from the
// options; marking read stops at once on FocusOut, though "away" waits.
func TestAwayAfterOption(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 1, &now)
	m.opts.AwayAfter, m.opts.IdleAfter = 2*time.Second, time.Minute
	keys(m, "a")
	feed(m, tea.BlurMsg{})
	if m.inView() {
		t.Error("in view right after a FocusOut")
	}
	now = now.Add(2 * time.Second)
	feed(m, attendTick{})
	if !strings.Contains(plainScreen(m), "away") {
		t.Error("no away after 2 s")
	}
	feed(m, tea.FocusMsg{})
	now = now.Add(time.Minute)
	if m.attended() {
		t.Error("attended after idle_after")
	}
}

// The M2.2f mockup's decision 4B: a room made current without a key (at
// start, or after the current room went) is not read until input.
func TestRoomMadeCurrentWithoutKeyNotRead(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 4, 2, &now)
	if got := readOf(m, "g"); got.unread != 2 {
		t.Fatalf("read at start, before a key: %+v", got)
	}
	keys(m, "x")
	if got := readOf(m, "g"); got.r != store.LogID(recs[3].id) {
		t.Fatalf("not read after a key: %+v", got)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: 1, Count: 1}})
	feed(m, roomsLeave(0, "g"))
	if m.cur.id != "o" || m.chosen {
		t.Fatalf("after #general left: current %q, chosen %v", m.cur.id, m.chosen)
	}
	st := store.New(store.Config{History: true})
	st.ApplyMessage([]byte(rec{id: at(0, 9, 0), room: "o", from: "bob", text: "hi"}.json()))
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	if got := readOf(m, "o"); got.r != 1 {
		t.Errorf("#ops read before a key: %+v", got)
	}
	// A FocusIn with no FocusOut before it is the terminal saying where
	// focus is as reporting starts, not a choice (found by the code review).
	feed(m, tea.FocusMsg{})
	if got := readOf(m, "o"); got.r != 1 {
		t.Errorf("#ops read after a lone FocusIn: %+v", got)
	}
	feed(m, tea.BlurMsg{}, tea.FocusMsg{})
	if got := readOf(m, "o"); got.r == 1 {
		t.Errorf("#ops not read after coming back: %+v", got)
	}
}

// N97: as the web client does, a room is read only when its newest
// message is drawn, and then up to it: reading through the middle moves
// nothing. [V-UX-5]: an unread room opens with the divider in the upper
// third of its pane, the input keeping the keys; Esc selects the first
// unread message.
func TestN97_ReadOnlyWhenNewestDrawn(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 60, 20, &now)
	keys(m, "x")
	if got := readOf(m, "g"); got.r != store.LogID(recs[19].id) {
		t.Fatalf("read while the newest message is not drawn: %+v", got)
	}
	if b := badges(m); b != "WRITE" {
		t.Errorf("opened in %s", b)
	}
	_, n := m.paneSize()
	rows := strings.Split(plainScreen(m), "\n")
	div := -1
	for i, r := range rows[:n] {
		if strings.HasSuffix(strings.TrimRight(r, " "), "new messages") {
			div = i
		}
	}
	if div < 0 || div > n/3 {
		t.Fatalf("divider at row %d of %d, want in the upper third:\n%s", div, n, strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[div+1], "bob") && !strings.Contains(rows[div+1], "carol") {
		t.Errorf("no header under the divider: %q", rows[div+1])
	}
	keys(m, "esc")
	if items := m.items(); m.pv.sel != items[m.panes[m.cur].divK].key {
		t.Error("Esc did not select the first unread message")
	}
	keys(m, "j", "j", "j")
	if got := readOf(m, "g"); got.r != store.LogID(recs[19].id) {
		t.Errorf("read in the middle: %+v", got)
	}
	keys(m, "G")
	if got := readOf(m, "g"); got.r != store.LogID(recs[59].id) {
		t.Errorf("the newest drawn, not read: %+v", got)
	}
	if p := m.panes[m.cur]; !p.hasDiv || p.div != store.LogID(recs[19].id) {
		t.Error("the divider moved while in the room")
	}
}

// ownRowsRoom is a room of messages of heights lines, one minute apart,
// message k a reply to the first one (reply), or of the author above it, with
// no author line (grouped); other is how many rows it has above its text.
func ownRowsRoom(k int, reply, grouped bool, heights ...int) (recs []rec, other int) {
	recs, _ = pageRoom(heights)
	for i := range recs {
		recs[i].id = at(0, 8, 0) + int64(i)*60_000
	}
	if reply {
		recs[k].extra = map[string]any{"reply_to": map[string]any{"message_id": strconv.FormatInt(recs[0].id, 10)}}
	}
	if grouped {
		recs[k].from = recs[k-1].from
	}
	return recs, b2i(!grouped) + b2i(reply)
}

// ownRowsCases are the messages whose rows ownRowsRoom makes.
var ownRowsCases = []struct {
	name           string
	reply, grouped bool
}{
	{"a message", false, false},
	{"a reply", true, false},
	{"a reply with no author line", true, true},
}

// rowsInView is how many rows of item k, the last one in view, are drawn.
func rowsInView(m *Shell, k int) int {
	w, n := m.paneSize()
	c := m.viewLayout(w, n)
	return m.paneTop(c, n) + n - c.first[k]
}

// N97: the author line of the newest message alone does not count as the
// message drawn, nor does a reply's quoted line, another person's text; one
// more row of it does. So in selection mode, where Space can leave those lines
// alone on the pane's last rows, and from the input, where the divider's place
// can.
func TestN97_AuthorLineAloneNotRead(t *testing.T) {
	for _, mode := range []struct {
		name string
		// The Unread, read up to the first message, comes after the keys
		// before, and then the key last.
		last   string
		before []string
	}{
		{"selection", "space", []string{"esc", "g"}},
		{"input", "x", nil},
	} {
		for _, tc := range ownRowsCases {
			t.Run(mode.name+", "+tc.name, func(t *testing.T) {
				seen := map[int]bool{}
				other := 0
				for h := 1; h < 40; h++ {
					var recs []rec
					recs, other = ownRowsRoom(2, tc.reply, tc.grouped, 1, h, 40)
					m := paneShell(Options{}, 72, 16, recs...)
					keys(m, mode.before...)
					feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[0].id), Count: 2}})
					keys(m, mode.last)
					rows := rowsInView(m, 2)
					if rows < 0 || rows > other+1 || m.pv.bottom {
						continue
					}
					seen[rows] = true
					read := readOf(m, "g").r == store.LogID(recs[2].id)
					if want := rows > other; read != want {
						t.Errorf("%d rows of the newest message in view: read %v, want %v:\n%s", rows, read, want, plainScreen(m))
					}
				}
				if len(seen) != other+2 {
					t.Errorf("rows in view tried: %v, want 0 to %d", seen, other+1)
				}
			})
		}
	}
}

// N97: in a pane of one row the author line of the newest message counts as
// the message drawn, and so does a reply's quoted line.
func TestN97_OneRowPaneAuthorLineCounts(t *testing.T) {
	for _, tc := range []struct {
		name, row string
		press     []string
	}{
		{"author line", "bob", []string{"j"}},
		{"quoted line", "↪", []string{"j", "space"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recs, _ := ownRowsRoom(2, true, false, 1, 1, 9)
			m := paneShell(Options{}, 72, 4, recs...)
			keys(m, "esc", "r", "shift+up", "g", "j")
			keys(m, tc.press...)
			if _, n := m.paneSize(); n != 1 || !strings.Contains(shownRows(m)[0], tc.row) {
				t.Fatalf("a pane of %d rows, want one with %q:\n%s", n, tc.row, plainScreen(m))
			}
			newest := store.LogID(recs[2].id)
			feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[1].id), Count: 1}})
			if got := readOf(m, "g"); got.r != newest {
				t.Errorf("not read: %+v\n%s", got, plainScreen(m))
			}
		})
	}
}

// N99, N97: a message that an edit made mention you is not read by its author
// line and quoted line alone either, and the bell still rings for it.
func TestN99_EditedMentionAuthorLineAloneNotRead(t *testing.T) {
	for _, tc := range ownRowsCases {
		t.Run(tc.name, func(t *testing.T) {
			seen := map[int]bool{}
			other := 0
			for h := 1; h < 40; h++ {
				var recs []rec
				recs, other = ownRowsRoom(2, tc.reply, tc.grouped, 1, h, 40, 1)
				m := paneShell(Options{}, 72, 16, recs...)
				newest, edited := store.LogID(recs[3].id), store.LogID(recs[2].id)
				feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: newest}})
				keys(m, "esc", "g", "space")
				rows := rowsInView(m, 2)
				if rows < 0 || rows > other+1 {
					continue
				}
				seen[rows] = true
				if got, want := m.editedOffScreen(edited), rows <= other; got != want {
					t.Errorf("%d rows in view: the bell takes it as off screen %v, want %v", rows, got, want)
				}
				feed(m, serverMsg{0, client.Unread{RoomID: "g", R: newest, Saved: newest, Count: 1, Mentions: 1, Edited: edited, EditedMentions: 1}})
				if got, want := readOf(m, "g").edited == 0, rows > other; got != want {
					t.Errorf("%d rows in view: read %v, want %v:\n%s", rows, got, want, plainScreen(m))
				}
			}
			if len(seen) != other+2 {
				t.Errorf("rows in view tried: %v, want 0 to %d", seen, other+1)
			}
		})
	}
}

// An open room with nothing unread opens at the bottom, without a divider;
// one whose newest messages fit opens at the bottom too, divider shown.
func TestOpenWithoutUnread(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 60, 60, &now)
	if m.pv.held || !m.pv.bottom || strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("all read: held %v, bottom %v", m.pv.held, m.pv.bottom)
	}
	m, _ = unreadShell(t, 100, 24, 60, 58, &now)
	if m.pv.held || !strings.Contains(plainScreen(m), "new messages") {
		t.Errorf("two unread: held %v", m.pv.held)
	}
}

// The divider shows only with a message not from you after it, and stays
// where it was opened; coming back after messages arrived moves it to R,
// and coming back after none keeps it (the M2.2f mockup's decision 3A).
func TestDividerPlacement(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 30, 4, 4, &now)
	keys(m, "x")
	own := append(recs, rec{id: at(0, 9, 0), from: "ada", text: "mine"})
	feed(m, serverMsg{0, viewOf(own...)})
	if strings.Contains(plainScreen(m), "new messages") {
		t.Error("a divider above your own message")
	}
	p := m.panes[m.cur]
	at0 := p.div
	// Away, a message comes; back, the divider moves to R.
	feed(m, tea.BlurMsg{})
	more := append(own, rec{id: at(0, 9, 1), from: "bob", text: "came while away"})
	feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(at(0, 9, 0)), Count: 1}})
	feed(m, tea.FocusMsg{})
	if p.div != store.LogID(at(0, 9, 0)) {
		t.Errorf("divider at %d after coming back, want %d (was %d)", p.div, at(0, 9, 0), at0)
	}
	if !strings.Contains(plainScreen(m), "new messages") {
		t.Error("no divider above what came while away")
	}
	// Away and back with nothing new: it stays.
	feed(m, tea.BlurMsg{}, tea.FocusMsg{})
	if p.div != store.LogID(at(0, 9, 0)) {
		t.Errorf("divider moved with nothing new: %d", p.div)
	}
}

// TestDividerGolden pins the divider (the M2.2f mockup's decision 2A): a
// heavy red rule, "new messages" at the right; ASCII ===; without color.
func TestDividerGolden(t *testing.T) {
	for _, tc := range []struct {
		name string
		o    Options
		w    int
	}{
		{"full", Options{}, 100},
		{"phone", Options{}, 44},
		{"ascii", Options{ASCII: true}, 72},
		{"nocolor", Options{NoColor: true}, 72},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var now time.Time
			m, _ := unreadShell(t, tc.w, 20, 12, 8, &now)
			m.opts = tc.o
			feed(m, tea.WindowSizeMsg{Width: tc.w, Height: 20})
			checkGrid(t, m, tc.w, 20)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// The session's counts for an older R than one read since are dropped:
// R never moves back.
func TestUnreadEventNeverMovesBack(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 3, 1, &now)
	keys(m, "x")
	feed(m, serverMsg{0, client.Unread{RoomID: "g", R: store.LogID(recs[0].id), Count: 2}})
	if got := readOf(m, "g"); got.r != store.LogID(recs[2].id) || got.unread != 0 {
		t.Errorf("an older Unread moved R back: %+v", got)
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "nope", Count: 3}}) // not a room: ignored
	// The session's R started again (a restart on another log, the room
	// left, another account): taken even though it is lower.
	// Out of focus, so that the pane does not read it again at once.
	feed(m, tea.BlurMsg{}, serverMsg{0, client.Unread{RoomID: "g", R: 0, Count: 3, Reset: true}})
	if got := readOf(m, "g"); got.r != 0 || got.unread != 3 {
		t.Errorf("a Reset was not taken: %+v", got)
	}
}

// The attended timer: Init starts it at idle_after; input does not add a
// tick, a FocusOut adds one for away_after, sooner.
func TestAttendTimer(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 1, &now)
	if m.attendTimer() != nil {
		t.Error("a tick before Init")
	}
	if m.Init() == nil || !m.tickAt.Equal(now.Add(defaultIdleAfter)) {
		t.Fatalf("Init: tick at %v", m.tickAt)
	}
	now = now.Add(time.Second)
	if cmd := keys(m, "x"); cmd != nil {
		t.Error("a key added a tick")
	}
	if feed(m, tea.BlurMsg{}) == nil || !m.tickAt.Equal(now.Add(defaultAwayAfter)) {
		t.Errorf("FocusOut: tick at %v", m.tickAt)
	}
	feed(m, attendTick{at: m.tickAt})
	if m.tickAt.IsZero() == false && !m.tickAt.After(now) {
		t.Errorf("a stale tick stays: %v", m.tickAt)
	}
	// M3.9a: with focus out it also wakes at idle_after since the last
	// input, once away_after has passed.
	blurred := now
	now = now.Add(defaultAwayAfter)
	feed(m, attendTick{at: m.tickAt})
	if want := blurred.Add(defaultIdleAfter); !m.tickAt.Equal(want) {
		t.Errorf("after away: tick at %v, want %v", m.tickAt, want)
	}
}

// The status bar's words while not attended fit a phone: shorter forms
// first, in the warning style.
func TestAwayStatusFits(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 44, 20, 3, 1, &now)
	feed(m, tea.BlurMsg{})
	now = now.Add(defaultAwayAfter)
	feed(m, attendTick{})
	rows := strings.Split(m.View().Content, "\n")
	last := ansi.Strip(rows[len(rows)-1])
	if !strings.Contains(last, "away") {
		t.Errorf("status %q", last)
	}
	checkGrid(t, m, 44, 20)
}

// Opened from selection mode (a number key there), an unread room selects
// its first unread message, the divider in the upper third, and is not
// read (found by the hand check: the newest was selected, and read).
func TestOpenInSelectionMode(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 3, 3, &now)
	big := make([]rec, 60)
	for i := range big {
		big[i] = rec{id: at(0, 7, 0) + int64(i)*1000, room: "o", from: "bob", text: "ops"}
	}
	st := store.New(store.Config{History: true})
	for _, r := range big {
		st.ApplyMessage([]byte(r.json()))
	}
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(big[19].id), Count: 40}})
	keys(m, "esc", "2")
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	if m.cur.id != "o" || badges(m) != "WRITE>MESSAGES" {
		t.Fatalf("current %q, %s", m.cur.id, badges(m))
	}
	if got := readOf(m, "o"); got.r != store.LogID(big[19].id) {
		t.Errorf("read on opening: %+v", got)
	}
	if items := m.items(); m.pv.sel != items[m.panes[m.cur].divK].key {
		t.Error("the first unread message is not selected")
	}
	_, n := m.paneSize()
	rows := strings.Split(plainScreen(m), "\n")
	div := -1
	for i, r := range rows[:n] {
		if strings.HasSuffix(strings.TrimRight(r, " "), "new messages") {
			div = i
		}
	}
	if div < 0 || div > n/3 {
		t.Errorf("divider at row %d of %d", div, n)
	}
	_ = recs
}

// No room is read while the switcher or help covers the pane: under 60
// columns they cover all of it (found by the code review).
func TestNotReadUnderOverlay(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 50, 24, 3, 1, &now)
	keys(m, "x")
	if got := readOf(m, "g"); got.r != store.LogID(recs[2].id) {
		t.Fatalf("not read after a key: %+v", got)
	}
	more := recs
	for i, open := range []func(){
		func() { feed(m, key("ctrl+k")) },
		func() { feed(m, tea.KeyPressMsg{Code: tea.KeyF1}) },
	} {
		open()
		r := readOf(m, "g").r
		more = append(more, rec{id: at(0, 9, 30+i), from: "carol", text: "under the overlay"})
		feed(m, serverMsg{0, viewOf(more...)}, serverMsg{0, client.Unread{RoomID: "g", R: r, Count: 1}})
		if got := readOf(m, "g"); got.unread != 1 {
			t.Errorf("read under an overlay (%v): %+v", m.top(), got)
		}
		feed(m, key("esc"))
		if got := readOf(m, "g"); got.unread != 0 {
			t.Errorf("not read once the overlay closed: %+v", got)
		}
	}
}

// Under 60 columns the header gives up the server's title before the
// unread count is cut (found by the code review).
func TestHeaderTitleGivesWayFirst(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 30, 24, 3, 1, &now)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: 1, Count: 1, Mentions: 1}})
	var b strings.Builder
	for _, sg := range m.header(30) {
		b.WriteString(sg.text.String())
	}
	if got := b.String(); !strings.HasSuffix(got, "#general · 1 unread (1)") {
		t.Errorf("header %q", got)
	}
}

// N98: a lower bound with nothing unread held draws no mark; an unread
// room without mentions draws ● with no +; mentions draw (2+).
func TestN98_LowerWithNothingUnreadHasNoMark(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	for _, tc := range []struct {
		ev   client.Unread
		want string
	}{
		{client.Unread{RoomID: "o", R: 1, Lower: true}, ""},
		{client.Unread{RoomID: "o", R: 1, Count: 2, Lower: true}, m.glyphs().dot},
		{client.Unread{RoomID: "o", R: 1, Count: 2, Mentions: 2, Lower: true}, "(2+)"},
	} {
		feed(m, serverMsg{0, tc.ev})
		mk, ok := m.markOnly(m.roomOf(roomRef{0, "o"}), false)
		if got := mk.text.String(); ok != (tc.want != "") || got != tc.want {
			t.Errorf("%+v: mark %q, %v; want %q", tc.ev, got, ok, tc.want)
		}
	}
}

// TestThreadChangedGolden pins the changed mark of a thread that is not
// open (slice M3.1a, B6): ◦ at the row's end, faint, the name not bold; ~
// in ASCII; in the switcher's rows too. A thread with an unread count
// keeps its ●, and a mention its count: ◦ shows only when the row has no
// other mark.
func TestThreadChangedGolden(t *testing.T) {
	servers, ev := roomServers()
	ev = append(ev,
		roomsMark(0, "o1", true),
		roomsMark(0, "o2", true),
		serverMsg{0, client.Unread{RoomID: "o2", R: 10, Count: 2}},
	)
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		keys []string
	}{
		{"full", Options{}, 100, 22, nil},
		{"ascii", Options{ASCII: true}, 72, 22, nil},
		{"nocolor", Options{NoColor: true}, 72, 22, nil},
		{"switcher", Options{}, 100, 22, []string{"ctrl+k"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := shellWith(tc.o, tc.w, tc.h, servers, ev...)
			feed(m, tea.BlurMsg{})
			keysNoInput(m, tc.keys...)
			checkGrid(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// M3.1a B6: the mark's rules in the row's decision: ◦ (ASCII ~) only with
// no other mark, faint (the current row's style on the current row), not
// a bold name, not counted as unread elsewhere; it goes with a RoomMarks
// without it, and stays across a rebuilt row (an update).
func TestThreadChangedMark(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{}, 100, 22, servers, ev...)
	r := m.roomOf(roomRef{0, "o1"})
	if _, ok := m.markOnly(r, false); ok {
		t.Fatal("a mark before any news")
	}
	feed(m, roomsMark(0, "o1", true))
	mk, ok := m.markOnly(r, false)
	if !ok || mk.text.String() != "◦" || mk.st != stFaint {
		t.Errorf("mark %q %v faint %v", mk.text.String(), ok, mk.st == stFaint)
	}
	if mk, _ = m.markOnly(r, true); mk.st != stCurrent {
		t.Errorf("current row style %v", mk.st)
	}
	if r.unreadName() {
		t.Error("the name is bold")
	}
	if n, men := m.elsewhere(); n != 0 || men != 0 {
		t.Errorf("elsewhere counts it: %d, %d", n, men)
	}
	asc := shellWith(Options{ASCII: true}, 100, 22, servers, ev...)
	feed(asc, roomsMark(0, "o1", true))
	if mk, _ := asc.markOnly(asc.roomOf(roomRef{0, "o1"}), false); mk.text.String() != "~" {
		t.Errorf("ASCII mark %q", mk.text.String())
	}
	// Another mark wins.
	feed(m, serverMsg{0, client.Unread{RoomID: "o1", R: 1, Count: 1}})
	if mk, _ := m.markOnly(m.roomOf(roomRef{0, "o1"}), false); mk.text.String() != m.glyphs().dot {
		t.Errorf("with unread: %q", mk.text.String())
	}
	// A row rebuilt by an update (a new title) keeps it.
	feed(m, roomsPut(0, client.Room{ID: "o1", Title: "deploy monday", Parent: "ops"}))
	if r := m.roomOf(roomRef{0, "o1"}); r.title != "deploy monday" || !r.changed {
		t.Errorf("updated row: title %q, mark %v", r.title, r.changed)
	}
	feed(m, roomsMark(0, "o1", false))
	if m.roomOf(roomRef{0, "o1"}).changed {
		t.Error("the mark stays after a RoomMarks without it")
	}
}

// M3.1a B6, C8: the changed mark rings no bell and is not counted in the
// Rex status record.
func TestThreadChangedRingsNothing(t *testing.T) {
	servers, ev := roomServers()
	m := shellWith(Options{Bell: true}, 100, 22, servers, ev...)
	feed(m, tea.BlurMsg{})
	feed(m, roomsMark(0, "o1", true))
	if m.ring || m.rang != 0 {
		t.Error("the mark rang the bell")
	}
	if c := m.statusCounts(); c != (statusCounts{}) {
		t.Errorf("the status record counts it: %v", c)
	}
}

// M3.1a B3: a mark the previous session sent goes when the session forgets
// the account's state (another user), or a new session takes over (the
// same user too): a new session's RoomList holds only the marks it set,
// and none until it has rooms (found by the code reviews).
func TestThreadChangedGoesWithSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, m *Shell)
	}{
		{"signed in as another user", func(t *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "bob"}, Previous: "ada"}})
		}},
		{"identity of another account", func(t *testing.T, m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "bob"}, Previous: "ada"}})
		}},
		{"sign-in after sign-out as another user", func(t *testing.T, m *Shell) {
			s := &m.servers[0]
			s.session, s.youID = ended(t, s.addr), "bob"
			m.dropOtherUsers(0, Server{Address: s.addr, Session: ended(t, s.addr)}, SignInOutcome{User: ada()})
		}},
		{"sign-in again as the same user", func(t *testing.T, m *Shell) {
			// The new session sends no false for a mark it does not set
			// (found by the second code review).
			s := &m.servers[0]
			s.session, s.youID = ended(t, s.addr), "ada"
			next, err := client.New(client.Config{Address: s.addr})
			if err != nil {
				t.Fatal(err)
			}
			srv := Server{Address: s.addr, Session: next}
			if m.dropOtherUsers(0, srv, SignInOutcome{User: ada()}) != "" {
				t.Fatal("the same user dropped")
			}
			m.connect(0, srv)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers, ev := roomServers()
			m := shellWith(Options{}, 100, 22, servers, ev...)
			feed(m, roomsMark(0, "o1", true))
			if r := m.roomOf(roomRef{0, "o1"}); r == nil || !r.changed {
				t.Fatal("no mark to start with")
			}
			tc.do(t, m)
			if r := m.roomOf(roomRef{0, "o1"}); r == nil || r.changed {
				t.Error("the mark stayed with the new session")
			}
		})
	}
}
