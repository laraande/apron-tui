package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/notify"
	"github.com/laraande/apron-tui/internal/store"
)

// rawOf finds the tea.Raw output in what cmd yields.
func rawOf(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	switch msg := cmd().(type) {
	case tea.RawMsg:
		s, _ := msg.Msg.(string)
		return s
	case tea.BatchMsg:
		var out string
		for _, c := range msg {
			out += rawOf(c)
		}
		return out
	}
	return ""
}

func ring(room string) serverMsg {
	return serverMsg{0, client.Notify{RoomID: room, Why: client.WhyMention | client.WhyJoined}}
}

// docs/DESIGN.md §8.11 [UX-25]: a Notify rings the bell, unless its room
// is in view; at most once a room in 10 s, once a second overall.
func TestBell(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.Bell = true
	keys(m, "x") // #general in view
	if got := rawOf(feed(m, ring("o"))); got != notify.Bell {
		t.Errorf("another room: %q, want the bell", got)
	}
	now = now.Add(2 * time.Second)
	if feed(m, ring("o")); m.rang != 1 {
		t.Errorf("rang %d times: once a room in 10 s", m.rang)
	}
	if feed(m, ring("g")); m.rang != 1 {
		t.Error("the room in view rang")
	}
	if feed(m, ring("d")); m.rang != 2 {
		t.Errorf("rang %d times, want another room's", m.rang)
	}
	now = now.Add(500 * time.Millisecond)
	if feed(m, ring("e")); m.rang != 2 {
		t.Error("two rings within a second")
	}
	now = now.Add(10 * time.Second)
	if feed(m, ring("o")); m.rang != 3 {
		t.Error("no ring after 10 s")
	}
}

// [UX-6, V-UX-6]: while the terminal is not attended no room is in view,
// and the room on screen rings too, until a key.
func TestBellRingsForRoomOnScreenWhenAway(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.Bell = true
	keys(m, "x")
	feed(m, tea.BlurMsg{})
	if feed(m, ring("g")); m.rang != 1 {
		t.Error("focus out: the room on screen did not ring")
	}
	keys(m, "y")
	now = now.Add(time.Minute)
	if feed(m, ring("g")); m.rang != 1 {
		t.Error("back: the room in view rang")
	}
	now = now.Add(defaultIdleAfter)
	if feed(m, ring("g")); m.rang != 2 {
		t.Error("idle: the room on screen did not ring")
	}
}

// notify = [] turns the bell off.
func TestBellOff(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	if got := rawOf(feed(m, ring("o"))); got != "" || m.rang != 0 {
		t.Errorf("the bell rang while off: %q", got)
	}
}

// A note about the configuration shows once, in the first room.
func TestConfigNote(t *testing.T) {
	m := paneShell(Options{Note: "osc9 in notify comes in a later version"}, 100, 24, rec{id: at(0, 8, 0), from: "bob", text: "hi"})
	if s := plainScreen(m); strings.Count(s, "osc9 in notify comes in a later version") != 1 {
		t.Errorf("note:\n%s", s)
	}
}

// N99 (the user's decision for M2.2f2): a room whose read message an edit
// made mention you opens at that message, and it is read once drawn; R
// stays.
func TestN99_EditedMentionOpensAndReads(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	big := make([]rec, 60)
	for i := range big {
		big[i] = rec{id: at(0, 7, 0) + int64(i)*1000, room: "o", from: "bob", text: "ops " + string(rune('a'+i%26))}
	}
	st := store.New(store.Config{History: true})
	for _, r := range big {
		st.ApplyMessage([]byte(r.json()))
	}
	r := store.LogID(big[59].id)
	edited := store.LogID(big[10].id)
	feed(m, serverMsg{0, client.Unread{RoomID: "o", R: r, Count: 1, Mentions: 1, Edited: edited}})
	keys(m, "esc", "2")
	feed(m, serverMsg{0, roomViewOf(st, "o", "ada")})
	if m.cur.id != "o" {
		t.Fatalf("current %q", m.cur.id)
	}
	if items := m.items(); m.pv.sel != items[messageAt(items, edited)].key {
		t.Error("the edited message is not selected")
	}
	if got := readOf(m, "o"); got.edited != 0 || got.r != r {
		t.Errorf("drawn, attended: %+v, want read at R", got)
	}
}

// config.toml's notify_about (the user's decision for M2.2f2, as the web
// client's "Notify me about"): by default mentions, replies, and private
// rooms ring, not every message of a joined room; a muted room lets only
// mentions through.
func TestBellNotifyAbout(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.Bell = true
	keys(m, "x")
	plain := func(room string, muted bool) serverMsg {
		return serverMsg{0, client.Notify{RoomID: room, Why: client.WhyJoined, Muted: muted}}
	}
	step := func(name string, msg serverMsg, want int) {
		t.Helper()
		now = now.Add(time.Minute)
		if feed(m, msg); m.rang != want {
			t.Errorf("%s: rang %d, want %d", name, m.rang, want)
		}
	}
	step("a plain message, by default", plain("o", false), 0)
	step("a private room", serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyPrivate | client.WhyJoined}}, 1)
	step("a reply", serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyReply}}, 2)
	step("a muted private room", serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyPrivate | client.WhyJoined, Muted: true}}, 2)
	step("a mention in a muted room", serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyMention | client.WhyJoined, Muted: true}}, 3)
	m.opts.NotifyAbout = client.WhyJoined
	step("joined chosen", plain("o", false), 4)
	step("joined chosen, muted", plain("o", true), 4)
	step("joined chosen, a mention only", serverMsg{0, client.Notify{RoomID: "o", Why: client.WhyMention}}, 4)
}

// The user's decision in the M2.2f2 review: an edit that mentions you in
// the room in view rings when that message is not on screen.
func TestBellEditedOffScreenInView(t *testing.T) {
	var now time.Time
	m, recs := unreadShell(t, 100, 24, 3, 3, &now)
	m.opts.Bell = true
	keys(m, "x")
	on := store.LogID(recs[2].id)
	if feed(m, serverMsg{0, client.Notify{RoomID: "g", Why: client.WhyMention, Edited: on}}); m.rang != 0 {
		t.Error("an edited message on screen rang")
	}
	now = now.Add(time.Minute)
	if feed(m, serverMsg{0, client.Notify{RoomID: "g", Why: client.WhyMention, Edited: 12345}}); m.rang != 1 {
		t.Error("an edited message off screen did not ring")
	}
}
