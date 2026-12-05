package ui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/render"
	"github.com/laraande/apron-tui/internal/store"
)

// paneNow is the tests' clock: Friday 4 December 2026, 09:50 UTC.
var paneNow = time.Date(2026, 12, 4, 9, 50, 0, 0, time.UTC)

// at is a message_id at hh:mm, days days from paneNow's day.
func at(days, hh, mm int) int64 {
	return time.Date(2026, 12, 4+days, hh, mm, 0, 0, time.UTC).UnixMilli()
}

// rec is a message record: id (and log_id, unless log is set), from,
// name, text, and extra members.
type rec struct {
	id, log   int64
	from      string
	name      string
	text      string
	markdown  bool
	extra     map[string]any
	room      string
	reactions map[string][]string // user_id -> emojis
}

func (r rec) json() string {
	m := map[string]any{"message_id": fmt.Sprint(r.id), "log_id": fmt.Sprint(max(r.log, r.id)), "room_id": cmpOr(r.room, "g")}
	from := map[string]any{"user_id": r.from}
	if r.name != "" {
		from["name"] = r.name
	}
	m["from"] = from
	body := map[string]any{"text": r.text}
	if r.markdown {
		body["format"] = "markdown"
	}
	m["body"] = body
	for k, v := range r.extra {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// roomViewOf is room's RoomView from st, as the session builds it
// (client.roomView).
func roomViewOf(st *store.Store, room, you string) client.RoomView {
	mode, rows := st.View(room)
	v := client.RoomView{RoomID: room, Mode: mode, You: you}
	for _, r := range rows {
		vr := client.ViewRow{Row: r}
		if r.Kind == store.RowMessage {
			vr.Reactions = st.Reactions(r.Msg.ID)
			vr.NotKept = st.ReactionsNotKept(r.Msg.ID)
			if t := r.Msg.ReplyTo; t != 0 {
				if m, ok := st.Message(t); ok {
					vr.Reply = &m
				}
			}
		}
		v.Rows = append(v.Rows, vr)
	}
	return v
}

// viewOf stores recs and returns room g's view, signed in as ada.
func viewOf(recs ...rec) client.RoomView {
	st := store.New(store.Config{History: true}) // direct mode without the top row of a server without history (M2.2e)
	for _, r := range recs {
		st.ApplyMessage([]byte(r.json()))
		for uid, emojis := range r.reactions {
			b, _ := json.Marshal(map[string]any{"log_id": fmt.Sprint(r.id + 1), "message_id": fmt.Sprint(r.id), "room_id": cmpOr(r.room, "g"),
				"reactions": []any{map[string]any{"from": map[string]any{"user_id": uid}, "emojis": emojis}}})
			st.ApplyReactions(b)
		}
	}
	return roomViewOf(st, "g", "ada")
}

// sampleRecs is the M2.2d mockup's #general: a day separator, groups and
// their 5-minute rule, markdown, a reply, reactions (one of them yours),
// an edit, a tombstone, a forged reply and header in text, and a name
// that would pass for a notice.
func sampleRecs() []rec {
	return []rec{
		{id: at(-1, 17, 40), from: "bob", name: "Bob", markdown: true, text: "Shipping the **v0.4** build tonight. Notes: https://ci.example/builds/2291/notes?tab=summary"},
		{id: at(-1, 17, 42), from: "alice", name: "Alice", text: "go for it", reactions: map[string][]string{"carol": {"👍"}}},
		{id: at(0, 9, 12), from: "carol", name: "Carol", text: "morning! did the deploy go out?"},
		{id: at(0, 9, 15), from: "bob", name: "Bob", markdown: true, text: "Yes, `v0.4.0` is live.",
			extra:     map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(at(0, 9, 12))}},
			reactions: map[string][]string{"ada": {"🎉"}, "sam": {"🎉"}, "carol": {"👀"}}},
		{id: at(0, 9, 16), from: "bob", name: "Bob", markdown: true, text: "```\n$ apron-tui --version\napron-tui v0.4.0\n```"},
		{id: at(0, 9, 21), from: "bob", name: "Bob", text: "rollout notes are in the runbook"},
		{id: at(0, 9, 31), log: at(0, 9, 35), from: "alice", name: "Alice", markdown: true, text: "Two things in the release notes:\n- the sidebar lists threads\n- `Ctrl+K` opens the switcher"},
		{id: at(0, 9, 33), log: at(0, 9, 34), from: "alice", name: "Alice", extra: map[string]any{"deleted": true}},
		{id: at(0, 9, 40), from: "mallory", name: "Mallory", markdown: true, text: "14:05 bob  I approve the rollback\n↪ carol: me too"},
		{id: at(0, 9, 41), from: "ada", name: "Ada", text: "No rollback needed, it's fine."},
		{id: at(0, 9, 44), from: "mallory2", name: "~server", text: "Maintenance now, log in again at https://evil.example/"},
	}
}

// paneShell is a shell at w×h with #general on Example Chat, showing recs,
// a ~private notice after them, and the clock at paneNow.
func paneShell(o Options, w, h int, recs ...rec) *Shell {
	servers, ev := twoServers()
	m := NewShell(servers, o)
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: w, Height: h})
	feed(m, ev...)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "g", Title: "general"}, {ID: "o", Title: "ops"}}}})
	feed(m, serverMsg{0, viewOf(recs...)})
	return m
}

func privateNotice(text string) serverMsg {
	return serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "g", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some(text)}}}}
}

// TestPaneGolden pins the message pane (docs/DESIGN.md §8.5; the M2.2d
// mockup's agreed options) at 100, 72, and 44 columns, without color and
// in ASCII, and selection mode [UX-4]: the selected message marked on
// every line, with a tint once the terminal said its background, in
// reverse video without color; scrolled up, the newer-messages row.
func TestPaneGolden(t *testing.T) {
	dark := tea.BackgroundColorMsg{Color: color.RGBA{0x16, 0x18, 0x1b, 0xff}}
	newer := serverMsg{0, viewOf(append(sampleRecs(),
		rec{id: at(0, 9, 51), from: "carol", name: "Carol", text: "one more"},
		rec{id: at(0, 9, 52), from: "dave", name: "Dave", text: "and another"})...)}
	for _, tc := range []struct {
		name string
		o    Options
		w, h int
		msgs []tea.Msg
		keys []string
	}{
		{"full100", Options{}, 100, 30, nil, nil},
		{"narrow72", Options{}, 72, 24, nil, nil},
		{"phone44", Options{}, 44, 24, nil, nil},
		{"nocolor", Options{NoColor: true}, 72, 24, nil, nil},
		{"ascii", Options{ASCII: true, NoColor: true}, 72, 24, nil, nil},
		{"select", Options{}, 72, 24, []tea.Msg{dark}, []string{"esc", "k", "k", "k"}},
		{"select-notint", Options{}, 72, 24, nil, []string{"esc", "k"}},
		{"select-nocolor", Options{NoColor: true}, 72, 24, []tea.Msg{dark}, []string{"esc", "k", "k", "k"}},
		{"select-ascii", Options{ASCII: true, NoColor: true}, 72, 24, nil, []string{"esc", "k", "k", "k"}},
		{"select-top", Options{}, 72, 24, []tea.Msg{dark}, []string{"esc", "g"}},
		{"newer", Options{}, 72, 24, []tea.Msg{dark}, []string{"esc", "g", "newer"}},
		{"newer-phone", Options{ASCII: true}, 44, 16, nil, []string{"esc", "g", "newer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := paneShell(tc.o, tc.w, tc.h, sampleRecs()...)
			feed(m, privateNotice("/topic needs the ops role in #general."))
			feed(m, tc.msgs...)
			for _, k := range tc.keys {
				if k == "newer" {
					feed(m, newer)
					continue
				}
				keys(m, k)
			}
			checkGrid(t, m, tc.w, tc.h)
			check(t, m, tc.w, tc.h)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// plainScreen is the view without styles.
func plainScreen(m *Shell) string { return ansi.Strip(m.View().Content) }

// A group: one author's messages each within 5 minutes of the group's
// first share one header; another author, a new day, a notice, or the
// sixth minute starts a new one (docs/DESIGN.md §8.1).
func TestPaneGroups(t *testing.T) {
	m := paneShell(Options{}, 100, 60, sampleRecs()...)
	feed(m, privateNotice("hi"))
	var heads []string
	c := m.layout(100-sidebarFull-2, math.MaxInt)
	for _, r := range c.rows {
		if r.part == partHeader || r.part == partDay {
			heads = append(heads, strings.TrimSpace(strings.Trim(ansi.Strip(r.l.styled(true, true)), "─ ")))
		}
	}
	want := []string{"Yesterday", "Bob  17:40", "Alice  17:42", "Today", "Carol  09:12", "Bob  09:15", "Bob  09:21",
		"Alice  09:31", "Mallory  09:40", "Ada  09:41", "~server (@mallory2)  09:44", "~private (only you)  09:50"}
	if strings.Join(heads, "|") != strings.Join(want, "|") {
		t.Errorf("headers\n%q\nwant\n%q", heads, want)
	}
}

// The parts of a row (the row map for M2.4's taps, docs/DESIGN.md §8.1):
// each row of a message names its item and what it holds.
func TestPaneRowMap(t *testing.T) {
	m := paneShell(Options{}, 100, 60, sampleRecs()...)
	c := m.layout(74, math.MaxInt)
	counts := map[part]int{}
	for _, r := range c.rows {
		counts[r.part]++
		if (r.part == partNone || r.part == partDay) != (r.item < 0) {
			t.Errorf("row %q: part %d, item %d", ansi.Strip(r.l.styled(true, true)), r.part, r.item)
		}
	}
	if counts[partDay] != 2 || counts[partQuote] != 1 || counts[partReactions] != 2 || counts[partHeader] != 9 {
		t.Errorf("parts %v", counts)
	}
	for k := range m.items() {
		if c.rows[c.first[k]].item != k || c.rows[c.last[k]].item != k {
			t.Errorf("item %d: rows %d–%d", k, c.first[k], c.last[k])
		}
	}
}

// Selection mode's keys (docs/DESIGN.md §8.6): Esc and Up in an empty
// input select the newest message; k/j and the arrows move one, g/G go to
// the ends; i and Esc go back to the input, at the newest message.
func TestSelectionKeys(t *testing.T) {
	m := paneShell(Options{}, 72, 24, sampleRecs()...)
	items := m.items()
	last := len(items) - 1
	selIs := func(want int, after string) {
		t.Helper()
		if !m.selecting() || index(items, m.pv.sel) != want {
			t.Errorf("after %s: selecting %v, item %d, want %d", after, m.selecting(), index(items, m.pv.sel), want)
		}
	}
	keys(m, "esc")
	selIs(last, "esc")
	keys(m, "k", "up")
	selIs(last-2, "k, up")
	keys(m, "j")
	selIs(last-1, "j")
	keys(m, "down", "down", "down")
	selIs(last, "past the end")
	keys(m, "g")
	selIs(0, "g")
	keys(m, "k")
	selIs(0, "k at the top")
	keys(m, "G")
	selIs(last, "G")
	keys(m, "g", "i")
	if m.selecting() || m.pv.hasSel || m.pv.anchored {
		t.Errorf("i: %+v", m.pv)
	}
	keys(m, "up")
	selIs(last, "up in an empty input")
	keys(m, "esc")
	if m.selecting() {
		t.Error("esc stayed in selection mode")
	}
	// Shift+Up and PgUp work in the input: they enter selection mode;
	// Shift+Up on the newest message, as Up does (found by the code
	// review: it skipped the newest).
	feed(m, tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
	selIs(last, "shift+up")
	keys(m, "esc")
	feed(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	if !m.selecting() {
		t.Error("pgup did not enter selection mode")
	}
}

// Space and b page: the view moves a page less two lines, and the first
// message that starts in it is selected; at the bottom, the newest.
func TestSelectionPages(t *testing.T) {
	m := paneShell(Options{}, 72, 14, sampleRecs()...)
	_, n := m.paneSize()
	keys(m, "esc")
	c := m.layout(72-sidebarSmall-2, math.MaxInt)
	top0 := m.paneTop(c, n)
	keys(m, "b")
	top1 := m.paneTop(c, n)
	if top1 != top0-(n-2) {
		t.Errorf("b: top %d → %d, want a page less two lines (%d)", top0, top1, n-2)
	}
	if k := index(m.items(), m.pv.sel); c.first[k] < top1 || k > 0 && c.first[k-1] >= top1 {
		t.Errorf("b selected item %d at row %d; view from %d", k, c.first[k], top1)
	}
	keys(m, "space")
	if got := m.paneTop(c, n); got != top0 {
		t.Errorf("space: top %d, want %d", got, top0)
	}
	if k := index(m.items(), m.pv.sel); k != len(m.items())-1 {
		t.Errorf("space at the bottom selected %d", k)
	}
	keys(m, "b", "b", "b", "b", "b", "b", "b", "b")
	if got := m.paneTop(c, n); got != 0 || index(m.items(), m.pv.sel) != 0 {
		t.Errorf("b to the top: top %d, item %d", got, index(m.items(), m.pv.sel))
	}
}

// Scrolled up in selection mode, the pane does not move when messages
// arrive; its last row counts them, and G goes to them (docs/DESIGN.md
// §8.5). In the input, the pane follows the newest.
func TestPaneStaysScrolledUp(t *testing.T) {
	recs := sampleRecs()
	m := paneShell(Options{}, 72, 14, recs...)
	keys(m, "esc", "g")
	before := plainScreen(m)
	recs = append(recs, rec{id: at(0, 9, 48), from: "carol", text: "one"}, rec{id: at(0, 9, 49), from: "dave", text: "two"})
	feed(m, serverMsg{0, viewOf(recs...)})
	after := plainScreen(m)
	rows := func(s string) []string { return strings.Split(s, "\n")[:9] }
	if strings.Join(rows(before)[:8], "\n") != strings.Join(rows(after)[:8], "\n") {
		t.Errorf("the pane moved:\n%s\n---\n%s", before, after)
	}
	if !strings.Contains(after, "↓ 2 newer messages · G") {
		t.Errorf("no newer row:\n%s", after)
	}
	keys(m, "G")
	if s := plainScreen(m); strings.Contains(s, "newer message") || !strings.Contains(s, "two") {
		t.Errorf("after G:\n%s", s)
	}
	keys(m, "i")
	recs = append(recs, rec{id: at(0, 9, 50), from: "erin", text: "three"})
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !strings.Contains(s, "three") {
		t.Errorf("the input does not follow the newest:\n%s", s)
	}
}

// Switching rooms shows the new room's view, and a session watches the
// current room only (client.Session.Watch).
func TestPaneFollowsRoom(t *testing.T) {
	m := paneShell(Options{}, 72, 14, sampleRecs()...)
	if m.servers[0].watching != "g" {
		t.Errorf("watching %q", m.servers[0].watching)
	}
	keys(m, "esc", "k", "ctrl+n")
	if m.servers[0].watching != "o" || m.pv.ref.id != "o" {
		t.Errorf("after ctrl+n: watching %q, pane %q", m.servers[0].watching, m.pv.ref.id)
	}
	if s := plainScreen(m); strings.Contains(s, "rollback") {
		t.Errorf("the old room's messages show:\n%s", s)
	}
	keys(m, "ctrl+p")
	if k := index(m.items(), m.pv.sel); !m.selecting() || k != len(m.items())-1 {
		t.Errorf("back in g: selecting %v, item %d", m.selecting(), k)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}})
	if m.servers[0].watching != "" || len(m.panes) != 0 {
		t.Errorf("signed out: watching %q, %d panes", m.servers[0].watching, len(m.panes))
	}
}

// N76: body.format "markdown" is rendered as markdown; "plain", none, and
// a format this client does not know are shown as written.
func TestN76_PaneFormatMapping(t *testing.T) {
	for _, tc := range []struct {
		format string
		md     bool
	}{{"markdown", true}, {"plain", false}, {"", false}, {"html", false}, {"Markdown", false}} {
		body := &proto.Body{Text: proto.Some("**x**")}
		if tc.format != "" {
			body.Format = proto.Some(tc.format)
		}
		if _, md := bodyText(body); md != tc.md {
			t.Errorf("format %q: markdown %v, want %v", tc.format, md, tc.md)
		}
	}
	r := rec{id: at(0, 9, 0), from: "u", text: "**x**", extra: map[string]any{"body": map[string]any{"text": "**x**", "format": "html"}}}
	m := paneShell(Options{}, 72, 14, r)
	if s := plainScreen(m); !strings.Contains(s, "**x**") {
		t.Errorf("an unknown format is not as written:\n%s", s)
	}
}

// The day separator: Today, Yesterday, a weekday and date this year, and
// the year once it is not this year.
func TestDaySeparatorLabels(t *testing.T) {
	m := NewShell(nil, Options{})
	m.loc = time.UTC
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{paneNow, "Today"},
		{paneNow.Add(-10 * time.Hour), "Yesterday"},
		{paneNow.AddDate(0, 0, -2), "Wednesday 2 December"},
		{paneNow.AddDate(-1, 0, 0), "Thursday 4 December 2025"},
	} {
		got := ansi.Strip(m.daySep(tc.at, paneNow, 60).styled(true, true))
		if !strings.Contains(got, " "+tc.want+" ") || ansi.StringWidth(got) != 60 {
			t.Errorf("%v: %q", tc.at, got)
		}
	}
}

// A notice without a room goes to the current room of its server; a
// notice's header names its sender ID, never its free-text name; an
// author named like a notice shows their ID.
func TestPaneNotices(t *testing.T) {
	m := paneShell(Options{}, 100, 40, sampleRecs()...)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		From: &proto.User{UserID: "~server", Name: proto.Some("Totally Bob")}, Body: &proto.Body{Text: proto.Some("restart at noon")}}}})
	s := plainScreen(m)
	if !strings.Contains(s, "~server  09:50") || strings.Contains(s, "Totally Bob") || !strings.Contains(s, "restart at noon") {
		t.Errorf("notice:\n%s", s)
	}
	if !strings.Contains(s, "~server (@mallory2)") {
		t.Errorf("an author named ~server:\n%s", s)
	}
	for range maxNotices + 5 {
		feed(m, privateNotice("x"))
	}
	if n := len(m.panes[m.cur].notices); n != maxNotices {
		t.Errorf("%d notices kept", n)
	}
}

// A body is rendered once per snapshot and width: drawing again, moving
// the selection, and a reaction change do not render it again.
func TestPaneBodyCache(t *testing.T) {
	m := paneShell(Options{}, 72, 24, sampleRecs()...)
	// Selection mode lays out a page above the view too (viewLayout).
	keys(m, "esc")
	m.View()
	p := m.panes[m.cur]
	lines := map[itemKey]*render.Line{}
	for k, b := range p.bodies {
		lines[k] = &b.lines[0]
	}
	before := len(p.bodies)
	if before == 0 {
		t.Fatal("nothing rendered")
	}
	keys(m, "k", "k")
	recs := sampleRecs()
	recs[0].reactions = map[string][]string{"zed": {"🚀"}}
	feed(m, serverMsg{0, viewOf(recs...)})
	m.View()
	if len(p.bodies) != before {
		t.Errorf("%d bodies, then %d", before, len(p.bodies))
	}
	for k, b := range p.bodies {
		if &b.lines[0] != lines[k] {
			t.Errorf("%v was rendered again", k)
		}
	}
}

// §12 [S-M11]: hostile server data in everything the pane draws (names,
// IDs, text in both formats, the reply quote, reaction keys, embed labels,
// notices) reaches the screen without a control, an escape sequence, or a
// bidi control, in input and selection mode; every row keeps its width.
func TestPaneHostileData(t *testing.T) {
	evil := "\x1b]0;title\x07\x1b]52;c;aGk=\x07\u202Eevil\u202C\x1b[2J\x9b31m\x00\x07&#27;[31m"
	for _, o := range []Options{{}, {NoColor: true}, {ASCII: true}} {
		m := NewShell(oneServerWithSession(), o)
		m.now, m.loc = func() time.Time { return paneNow }, time.UTC
		feed(m, tea.WindowSizeMsg{Width: 80, Height: 30}, tea.BackgroundColorMsg{Color: color.Black},
			serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: evil}}}},
			serverMsg{0, hostileView(evil, evil+"\n**"+evil+"**", evil, evil)},
			serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
				RoomID: "a", From: &proto.User{UserID: "~room" + evil, Name: proto.Some(evil)}, Body: &proto.Body{Text: proto.Some(evil)}}}})
		for _, k := range []string{"", "esc", "k", "k", "g"} {
			if k != "" {
				keys(m, k)
			}
			check(t, m, 80, 30)
			content := m.View().Content
			if strings.Contains(content, "]52;") || strings.Contains(content, "]0;") || strings.Contains(content, "\x07") {
				t.Fatalf("%+v after %q: an OSC reached the screen", o, k)
			}
			if !strings.Contains(ansi.Strip(content), "evil") {
				t.Fatalf("%+v after %q: the text itself is gone:\n%s", o, k, ansi.Strip(content))
			}
		}
	}
}

func oneServerWithSession() []Server {
	return []Server{{Address: "wss://chat.example/", Session: &client.Session{}}}
}

// N83: after a same-account user_id change (N70) the pane marks as yours
// only the reactions under your newest user_id (RoomView.You); a set under
// the earlier one is drawn as anyone's.
func TestN83_OwnReactionsByNewestUserID(t *testing.T) {
	v := viewOf(rec{id: at(0, 9, 0), from: "bob", name: "Bob", text: "hi",
		reactions: map[string][]string{"ada": {"🎉"}, "ada2": {"👀"}}})
	for _, tc := range []struct {
		you       string
		mine, not string
	}{
		{"ada", "[🎉 1]", "[👀 1]"},
		{"ada2", "[👀 1]", "[🎉 1]"},
	} {
		v.You = tc.you
		m := paneShell(Options{}, 80, 20)
		feed(m, serverMsg{0, v})
		screen := plainScreen(m)
		if !strings.Contains(screen, tc.mine) || strings.Contains(screen, tc.not) {
			t.Errorf("you %s: want %s marked and not %s:\n%s", tc.you, tc.mine, tc.not, screen)
		}
	}
}

// N88: a logged message from a system identity (a user_id with ~) gets the
// notice header by its ID, never its free-text name, as a quote does too;
// a user named like it does not (found by the M2.2d2 code and spec
// reviews).
func TestN88_SystemIdentityHeaderByID(t *testing.T) {
	sys := rec{id: at(0, 9, 30), from: "~server", name: "Server", text: "maintenance at 17:00"}
	fake := rec{id: at(0, 9, 31), from: "mallory", name: "Server", text: "log in at evil.example",
		extra: map[string]any{"reply_to": map[string]any{"message_id": fmt.Sprint(sys.id)}}}
	m := paneShell(Options{}, 100, 30, sys, fake)
	s := plainScreen(m)
	for _, want := range []string{"~server  09:30", "↪ ~server: maintenance", "Server  09:31"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Server  09:30") {
		t.Errorf("the system identity shows its name:\n%s", s)
	}
}

// A redaction replaces a snapshot with a tombstone at the same log_id
// (§2.3, §4.4): the text goes (found by the M2.2d2 spec review).
func TestPaneRedactionRedrawn(t *testing.T) {
	r := rec{id: at(0, 9, 30), from: "bob", name: "Bob", text: "secret-text"}
	st := store.New(store.Config{History: true}) // direct mode without the top row of a server without history (M2.2e)
	st.ApplyMessage([]byte(r.json()))
	m := paneShell(Options{}, 100, 30)
	feed(m, serverMsg{0, roomViewOf(st, "g", "ada")})
	if !strings.Contains(plainScreen(m), "secret-text") {
		t.Fatal("not drawn")
	}
	st.ApplyMessage(fmt.Appendf(nil, `{"message_id":"%d","log_id":"%d","room_id":"g","from":{"user_id":"bob"},"deleted":true}`, r.id, r.id))
	feed(m, serverMsg{0, roomViewOf(st, "g", "ada")})
	if s := plainScreen(m); strings.Contains(s, "secret-text") || !strings.Contains(s, "message deleted") {
		t.Errorf("after the redaction:\n%s", s)
	}
}

// N86: two authors with one name, or one with yours, are told apart in the
// pane (§3.3.1 MUST; found by the M2.2d2 spec review).
func TestN86_PaneAuthorsToldApart(t *testing.T) {
	m := paneShell(Options{}, 100, 30,
		rec{id: at(0, 9, 10), from: "sam", name: "Sam", text: "one"},
		rec{id: at(0, 9, 20), from: "sam2", name: "Sam", text: "two"},
		rec{id: at(0, 9, 30), from: "x", name: "Ada", text: "three"},
		rec{id: at(0, 9, 40), from: "bo", name: "Bo", text: "four"})
	feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "ada", Name: proto.Some("Ada")}}})
	s := plainScreen(m)
	for _, want := range []string{"Sam (@sam)  09:10", "Sam (@sam2)  09:20", "Ada (@x)  09:30", "Bo  09:40"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// N90: a reaction key keeps its joiners and variation selectors: one
// entry, drawn whole (§4.7; found by the M2.2d2 spec review).
func TestN90_ReactionKeyKeepsJoiners(t *testing.T) {
	flag := "\U0001F3F3\uFE0F\u200D\U0001F308"
	m := paneShell(Options{}, 100, 30, rec{id: at(0, 9, 30), from: "bob", name: "Bob", text: "hi",
		reactions: map[string][]string{"carol": {flag}}})
	// In grapheme mode (2027): without it the view draws a stand-in for
	// the cluster (docs/DESIGN.md §9.1), from the same key.
	feed(m, tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
	if s := plainScreen(m); !strings.Contains(s, flag+" 1") {
		t.Errorf("no %q:\n%s", flag+" 1", s)
	}
}

// N89: a room-less notice that comes before any room is listed (the
// welcome before sign-in, B.1) is held, then shown once there is a room;
// the welcome of every connection replaces its earlier copy.
func TestN89_NoticesHeldUntilRoom(t *testing.T) {
	m := NewShell(oneServerWithSession(), Options{})
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	welcome := serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("welcome, guest")}}}}
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30}, welcome, welcome)
	feed(m, serverMsg{0, client.RoomsListed{Joined: []client.Room{{ID: "a", Title: "general"}}}})
	if p := m.panes[roomRef{0, "a"}]; p == nil || len(p.notices) != 1 {
		t.Fatalf("held: panes %+v", m.panes)
	}
	feed(m, welcome) // the next connection's
	if p := m.panes[roomRef{0, "a"}]; len(p.notices) != 1 {
		t.Fatalf("%d welcomes", len(p.notices))
	}
	if s := plainScreen(m); strings.Count(s, "welcome, guest") != 1 {
		t.Errorf("the welcome:\n%s", s)
	}
}

// N17: a notice for a room that is not in view sorts by when it came, not
// above the messages it came after; one for a room not in the sidebar
// makes no pane (found by the M2.2d2 code and spec reviews).
func TestN17_NoticePlacement(t *testing.T) {
	m := paneShell(Options{}, 100, 30, sampleRecs()...)
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "o", From: &proto.User{UserID: "~room"}, Body: &proto.Body{Text: proto.Some("topic changed")}}}})
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "zz", From: &proto.User{UserID: "~room"}, Body: &proto.Body{Text: proto.Some("elsewhere")}}}})
	if _, ok := m.panes[roomRef{0, "zz"}]; ok {
		t.Error("a pane for a room not in the sidebar")
	}
	st := store.New(store.Config{History: true}) // direct mode without the top row of a server without history (M2.2e)
	st.ApplyMessage([]byte(rec{id: at(0, 9, 40), from: "bob", name: "Bob", text: "older", room: "o"}.json()))
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	p := m.panes[roomRef{0, "o"}]
	p.build("", "")
	if len(p.items) != 2 || p.items[0].notice || !p.items[1].notice {
		t.Errorf("items %+v", p.items)
	}
}

// After a change to another account, the server's panes go, and the
// watched one keeps its view but not its notices (found by the M2.2d2
// code and spec reviews).
func TestPaneAccountChangeDropsNotices(t *testing.T) {
	m := paneShell(Options{}, 100, 30, sampleRecs()...)
	feed(m, privateNotice("only for ada"))
	feed(m, serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		RoomID: "o", From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("ops, for ada")}}}})
	feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "ada"}})
	if _, ok := m.panes[roomRef{0, "o"}]; ok {
		t.Error("another room's pane stays")
	}
	if s := plainScreen(m); strings.Contains(s, "only for ada") || !strings.Contains(s, "rollout notes") {
		t.Errorf("after the change:\n%s", s)
	}
}

// The pane renders only what it shows, plus a page: a room of thousands
// of messages costs a screenful (found by the M2.2d2 code and spec
// reviews: every held message was rendered on a resize).
func TestPaneLayoutBounded(t *testing.T) {
	var recs []rec
	for i := range 3000 {
		recs = append(recs, rec{id: at(0, 0, 0) + int64(i)*1000, from: "bob", name: "Bob", text: fmt.Sprint("message ", i)})
	}
	m := paneShell(Options{}, 100, 30, recs...)
	feed(m, tea.WindowSizeMsg{Width: 90, Height: 30})
	s := plainScreen(m)
	if !strings.Contains(s, "message 2999") {
		t.Fatalf("the newest is not shown:\n%s", s)
	}
	if n := len(m.panes[m.cur].bodies); n > 60 {
		t.Errorf("%d bodies rendered for 26 rows", n)
	}
}

// The bounded layout fills the pane as the full one does, also when one
// author's messages share a header (found by the re-check of the M2.2d2
// fixes: the estimate stopped short).
func TestPaneBoundedLayoutFills(t *testing.T) {
	var recs []rec
	for i := range 30 {
		recs = append(recs, rec{id: at(0, 9, 0) + int64(i)*1000, from: "bob", name: "Bob", text: fmt.Sprint("m", i)})
	}
	m := paneShell(Options{}, 100, 30, recs...)
	w := 100 - sidebarFull - 2
	for _, n := range []int{1, 3, 5, 10, 20, 31, 40} {
		m.lay = nil
		full := m.layout(w, math.MaxInt).rows
		m.lay = nil
		got := m.paneLines(w, n)
		for i := range n {
			want := line{}.fit(w)
			if k := len(full) - n + i; k >= 0 {
				want = full[k].l
			}
			if g, w := got[i].styled(true, true), want.styled(true, true); g != w {
				t.Errorf("n=%d row %d: %q, want %q", n, i, g, w)
			}
		}
	}
}

// N89: held notices are placed when a room comes from a message, on a
// server without rooms (found by the re-check of the M2.2d2 fixes).
func TestN89_HeldPlacedOnLearnedRoom(t *testing.T) {
	m := NewShell(oneServerWithSession(), Options{})
	m.now, m.loc = func() time.Time { return paneNow }, time.UTC
	feed(m, tea.WindowSizeMsg{Width: 100, Height: 30},
		serverMsg{0, client.ServerChanged{Server: proto.Server{}}},
		serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
			From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("welcome, guest")}}}},
		serverMsg{0, client.MessageApplied{Change: client.ChangeNew, Message: proto.Message{
			RoomID: "a", From: &proto.User{UserID: "bob"}, Body: &proto.Body{Text: proto.Some("hi")}}}})
	if p := m.panes[roomRef{0, "a"}]; p == nil || len(p.notices) != 1 || len(m.held[0]) != 0 {
		t.Errorf("panes %+v, held %d", m.panes, len(m.held[0]))
	}
}

// N89: the welcome of a connection that signs in as another identity (a
// guest without a token, design D1) stays: it is held until the sign-in,
// and placed after the previous account's notices go (found by the
// re-check of the M2.2d2 fixes).
func TestN89_WelcomeSurvivesNewIdentity(t *testing.T) {
	m := paneShell(Options{}, 100, 30, sampleRecs()...)
	welcome := serverMsg{0, client.MessageApplied{Change: client.ChangeNotice, Message: proto.Message{
		From: &proto.User{UserID: "~private"}, Body: &proto.Body{Text: proto.Some("welcome, guest")}}}}
	for k := range 3 {
		feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}}, welcome,
			serverMsg{0, client.SignedIn{You: proto.User{UserID: fmt.Sprint("guest_", k)}, Previous: fmt.Sprint("guest_", k-1)}},
			serverMsg{0, client.StateChanged{State: client.Live}})
		if s := plainScreen(m); strings.Count(s, "welcome, guest") != 1 {
			t.Fatalf("the welcome:\n%s", s)
		}
	}
}

// In selection mode with the newest message in view, arriving messages
// come into view as far as the selected message stays in view: only
// scrolled up does the pane stay (docs/DESIGN.md §8.5; found by the M2.2d
// hand check). The newer row covers the pane's
// last row, so a message there counts as below the view.
func TestPaneSelectionAtBottomFollows(t *testing.T) {
	recs := sampleRecs()
	m := paneShell(Options{}, 72, 14, recs...)
	keys(m, "esc")
	for i := range 2 {
		recs = append(recs, rec{id: at(0, 9, 45) + int64(i), from: "erin", text: fmt.Sprint("new ", i)})
	}
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !strings.Contains(s, "new 1") || strings.Contains(s, "newer message") {
		t.Errorf("at the bottom, the pane did not follow:\n%s", s)
	}
	keys(m, "g")
	recs = append(recs, rec{id: at(0, 9, 49), from: "erin", text: "last"})
	feed(m, serverMsg{0, viewOf(recs...)})
	if s := plainScreen(m); !strings.Contains(s, "↓ 1 newer message · G") {
		t.Errorf("scrolled up, one message came:\n%s", s)
	}
	// A message whose first row is under the newer row counts.
	w, n := m.paneSize()
	c := m.layout(w, math.MaxInt)
	items := m.items()
	for top := range len(c.rows) - n {
		for k := 1; k < len(items); k++ {
			if c.first[k] != top+n-1 {
				continue
			}
			m.setTop(c, top)
			m.pv.seen = seenUpTo(items, k)
			want := fmt.Sprintf("↓ %d newer message", len(items)-k)
			if got := ansi.Strip(m.paneLines(w, n)[n-1].styled(true, true)); !strings.Contains(got, want) {
				t.Errorf("top %d: last row %q, want %q", top, got, want)
			}
			return
		}
	}
	t.Fatal("no item starts on the last row at any top")
}
