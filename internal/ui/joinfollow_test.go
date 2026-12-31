package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// The follow of /join (slice M3.1d4; brief docs/briefs/M3.1d4.md): the
// room a /join joined opens once it is a row, unless the user edited the
// draft or moved first.

var labRoom = client.Room{ID: "lab", Title: "Lab"}

// joinQueuedShell has "/join lab" typed, queued and listed in the outbox.
func joinQueuedShell(t *testing.T) (*Shell, *joinRec) {
	t.Helper()
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	if len(rec.rooms) != 1 || m.jf == nil || !m.jf.keyed {
		t.Fatalf("joins %v, follow %+v", rec.rooms, m.jf)
	}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
	return m, rec
}

// opened asserts the view is on #Lab with no text in the bar and no note
// or follow left.
func opened(t *testing.T, m *Shell) {
	t.Helper()
	if m.cur != (roomRef{0, "lab"}) || m.notice != nil || m.jf != nil || len(m.servers[0].cmds) != 0 {
		t.Errorf("view %v, bar %q, follow %+v, notes %v", m.cur, noteText(m), m.jf, m.servers[0].cmds)
	}
}

// C1, C7 (B4, B6, B10): the row comes, then the answer; or the answer
// first, with no row; the room opens with no text. The user's choice:
// active_room (moved) and chosen.
func TestJoinFollowOpens(t *testing.T) {
	m, _ := joinQueuedShell(t)
	feed(m, roomsPut(0, labRoom))
	if m.cur != (roomRef{0, "lab"}) || !m.moved || !m.chosen {
		t.Errorf("view %v, moved %v, chosen %v", m.cur, m.moved, m.chosen)
	}
	if m.notice != nil {
		t.Errorf("the bar says %q before the answer", noteText(m))
	}
	feed(m, joinEnd(401, "lab", nil), outboxOf())
	opened(t, m)
	if m.active != (roomRef{0, "lab"}) {
		t.Errorf("active_room %v", m.active)
	}

	m, _ = joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", nil), outboxOf())
	if m.cur != (roomRef{0, "general"}) || m.notice != nil || m.jf == nil || !m.jf.replied {
		t.Fatalf("view %v, bar %q, follow %+v", m.cur, noteText(m), m.jf)
	}
	feed(m, roomsPut(0, labRoom))
	opened(t, m)
}

// C7 (B6): selection mode stays on through the open.
func TestJoinFollowKeepsMode(t *testing.T) {
	m, _ := joinQueuedShell(t)
	m.enterSelect()
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil))
	if m.cur != (roomRef{0, "lab"}) || m.top() != modeSelection {
		t.Errorf("view %v, mode %v", m.cur, m.top())
	}
}

// C2 (B1): the follow starts at Enter, so it covers the lookup too: an
// edit while `looking for` waits means no open; typing nothing means one.
func TestJoinFollowStartsAtEnter(t *testing.T) {
	zed := client.NotJoinedRoom{ID: "zid", Title: "Zed", Members: -1}
	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	if m.jf == nil || noteText(m) != "looking for #zed"+m.glyphs().ell {
		t.Fatalf("follow %+v, bar %q", m.jf, noteText(m))
	}
	keys(m, typed(" ok")...)
	if m.jf != nil {
		t.Fatalf("an edit leaves the follow: %+v", m.jf)
	}
	feed(m, listing(0, zed), outboxOf(joinEntry(401, "zid", client.Queued)), roomsPut(0, client.Room{ID: "zid", Title: "Zed"}), joinEnd(401, "zid", nil), outboxOf())
	if len(rec.rooms) != 1 || m.cur != (roomRef{0, "general"}) || noteText(m) != "joined #Zed" {
		t.Errorf("joins %v, view %v, bar %q", rec.rooms, m.cur, noteText(m))
	}

	m, _, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	keys(m, "enter") // the same line again: waits once, the follow stays
	if m.jf == nil {
		t.Fatal("Enter again ended the follow")
	}
	feed(m, listing(0, zed), outboxOf(joinEntry(401, "zid", client.Queued)), roomsPut(0, client.Room{ID: "zid", Title: "Zed"}), joinEnd(401, "zid", nil))
	if m.cur != (roomRef{0, "zid"}) || m.notice != nil {
		t.Errorf("view %v, bar %q", m.cur, noteText(m))
	}
	// A move while it looks.
	m, _, _ = joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join zed")
	askBegins(m)
	m.goTo(roomRef{0, "ops"})
	if m.jf != nil {
		t.Errorf("a move leaves the follow: %+v", m.jf)
	}
}

// C16 (B11): a line that waited for the listing and finds the room among
// the joined ones moves the view only while its follow lasts; after an
// edit or a move the bar says `already in #Ops`, dim, and the view stays;
// an older line ending so does not end the newest /join's follow.
func TestJoinFollowAlreadyInAfterWait(t *testing.T) {
	ops := client.Room{ID: "late", Title: "Late"}
	wait := func() *Shell {
		m, _, _ := joinShell(Options{}, 100, 30)
		joinLineRun(m, "/join late")
		askBegins(m)
		if noteText(m) != "looking for #late"+m.glyphs().ell {
			t.Fatalf("bar %q", noteText(m))
		}
		return m
	}
	stays := func(name string, m *Shell) {
		t.Helper()
		feed(m, roomsPut(0, ops), listing(0))
		if m.cur != (roomRef{0, "general"}) || noteText(m) != "already in #Late" || m.notice.st != stFaint {
			t.Errorf("%s: view %v, bar %q (%v)", name, m.cur, noteText(m), m.notice.st)
		}
	}
	m := wait()
	keys(m, typed(" ok")...)
	stays("edit", m)
	m = wait()
	m.goTo(roomRef{0, "ops"})
	m.cur = roomRef{0, "general"} // as if the user came back
	stays("move", m)

	m = wait()
	feed(m, roomsPut(0, ops), listing(0))
	if m.cur != (roomRef{0, "late"}) || noteText(m) != "already in #Late" {
		t.Errorf("the follow lasts: view %v, bar %q", m.cur, noteText(m))
	}

	// An older line that ends so, not moving, leaves the newest /join's
	// follow as it is.
	m = wait()
	old := m.jf
	joinLineRun(m, "/join zed")
	askBegins(m)
	newest := m.jf
	if newest == old || newest == nil {
		t.Fatalf("follows %p %p", old, newest)
	}
	feed(m, roomsPut(0, ops), listing(0))
	if m.jf != nil && m.jf != newest {
		t.Errorf("the follow changed")
	}
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("view %v", m.cur)
	}
}

// B6, B11: a line that waited and finds its room among the joined ones, at
// the list, at Live or at a drop, opens it as your choice, as a followed
// room opens: it is in view, so it is read with no key first.
func TestJoinAlreadyInAfterWaitIsChosen(t *testing.T) {
	for _, tc := range joinSettles {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := joinShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.StateChanged{State: tc.typed}})
			joinLineRun(m, "/join late")
			if tc.typed == client.Live {
				askBegins(m)
			}
			feed(m, roomsPut(0, client.Room{ID: "late", Title: "Late"}), tc.settle)
			if m.cur != (roomRef{0, "late"}) || !m.chosen || !m.inView() {
				t.Errorf("view %v, chosen %v, in view %v", m.cur, m.chosen, m.inView())
			}
		})
	}
}

// alreadyInUnder is a shell whose /join late waited, typed in the state typed,
// and ended in `already in` at settle with what open opened on top: the
// follow lasts, and the view has not moved.
func alreadyInUnder(t *testing.T, typed client.State, settle serverMsg, open func(m *Shell)) *Shell {
	t.Helper()
	m, _, _ := joinShell(Options{}, 100, 30)
	feed(m, serverMsg{0, client.StateChanged{State: typed}})
	joinLineRun(m, "/join late")
	if typed == client.Live {
		askBegins(m)
	}
	open(m)
	if m.viewMayMove() {
		t.Fatal("nothing open")
	}
	feed(m, roomsPut(0, client.Room{ID: "late", Title: "Late"}), settle)
	if m.cur != (roomRef{0, "general"}) || m.viewMayMove() || noteText(m) != "already in #Late" || len(m.servers[0].joins) != 0 || m.jf == nil {
		t.Fatalf("settled: view %v, mode %v, bar %q, waits %v, follow %+v", m.cur, m.top(), noteText(m), m.servers[0].joins, m.jf)
	}
	return m
}

// joinSettles are the ways a waiting /join line ends in `already in`: the
// state it is typed in and the event that settles it.
var joinSettles = []struct {
	name   string
	typed  client.State
	settle serverMsg
}{
	{"the list", client.Live, listing(0)},
	{"Live", client.Listing, serverMsg{0, client.StateChanged{State: client.Live}}},
	{"a drop", client.Listing, serverMsg{0, client.StateChanged{State: client.Backoff}}},
}

// fix-join-before-live-listing, F5: a waiting line that ends in `already in`
// under a question, a menu or an overlay moves the view once that closes, as
// your choice. A paste question keeps its paste, which any answer puts in the
// draft: that is an edit, so the view stays.
func TestJoinAlreadyInWaitsForOverlay(t *testing.T) {
	paste := func(m *Shell) { feed(m, tea.PasteMsg{Content: pasteOf(30)}) }
	for _, tc := range joinSettles {
		for _, o := range []struct {
			name  string
			open  func(m *Shell)
			close string
			moves bool
		}{
			{"paste, y", paste, "y", false},
			{"paste, n", paste, "n", false},
			{"question, n", func(m *Shell) {
				m.ask(&confirmState{question: "really? y/N", short: "really? y/N", no: func() tea.Cmd { return nil }})
			}, "n", true},
			{"help", func(m *Shell) { keys(m, "f1") }, "esc", true},
			{"menu", func(m *Shell) { m.menu = &muteMenu{title: line{glyph("Menu", stBold)}} }, "esc", true},
		} {
			t.Run(tc.name+", "+o.name, func(t *testing.T) {
				m := alreadyInUnder(t, tc.typed, tc.settle, o.open)
				if strings.HasPrefix(o.name, "paste") && (m.confirm == nil || m.confirm.paste == nil) {
					t.Fatalf("the paste is gone: %+v", m.confirm)
				}
				keys(m, o.close)
				if !m.viewMayMove() || m.jf != nil {
					t.Fatalf("mode %v, follow %+v", m.top(), m.jf)
				}
				if !o.moves {
					if m.cur != (roomRef{0, "general"}) || !strings.Contains(string(m.draft), pasteOf(30)) {
						t.Errorf("view %v, draft %q", m.cur, string(m.draft))
					}
					return
				}
				if m.cur != (roomRef{0, "late"}) || !m.chosen || !m.inView() || len(m.draft) != 0 {
					t.Errorf("view %v, chosen %v, in view %v, draft %q", m.cur, m.chosen, m.inView(), string(m.draft))
				}
			})
		}
	}
}

// fix-join-before-live-listing, F5: what comes while that move waits: a drop
// and a reconnect keep it while the room stays a row; the room leaving ends
// it, also when it comes back; a sign-out ends it. A join's answer for a
// write to the room says nothing, as its room opens.
func TestJoinAlreadyInMoveWaits(t *testing.T) {
	state := func(st client.State) tea.Msg { return serverMsg{0, client.StateChanged{State: st}} }
	late := client.Room{ID: "late", Title: "Late"}
	for _, tc := range []struct {
		name  string
		then  []tea.Msg
		moves bool
	}{
		{"a reconnect", []tea.Msg{state(client.Backoff), state(client.Connecting), state(client.Listing), state(client.Live)}, true},
		{"a drop", []tea.Msg{state(client.Backoff)}, true},
		{"a write's join answered", []tea.Msg{joinEnd(0, "late", nil)}, true},
		{"the room left", []tea.Msg{roomsLeave(0, "late")}, false},
		{"the room left and came back", []tea.Msg{roomsLeave(0, "late"), roomsPut(0, late)}, false},
		{"a reconnect without the room", []tea.Msg{state(client.Backoff), state(client.Listing), roomsLeave(0, "late"), state(client.Live)}, false},
		{"signed out", []tea.Msg{state(client.SignedOut)}, false},
	} {
		for _, settle := range joinSettles {
			t.Run(tc.name+", "+settle.name, func(t *testing.T) {
				m := alreadyInUnder(t, settle.typed, settle.settle, func(m *Shell) { keys(m, "f1") })
				feed(m, tc.then...)
				if m.cur == (roomRef{0, "late"}) || (m.jf != nil) != tc.moves {
					t.Fatalf("under help: view %v, follow %+v", m.cur, m.jf)
				}
				if tc.moves && noteText(m) != "already in #Late" {
					t.Errorf("bar %q", noteText(m))
				}
				keys(m, "esc")
				if (m.cur == roomRef{0, "late"}) != tc.moves || m.jf != nil {
					t.Errorf("view %v, follow %+v", m.cur, m.jf)
				}
			})
		}
	}
}

// The move of a waiting /join line at a drop ends the sign-in follow, as any
// move to another room does (B8 of M2.3f), though the drop itself keeps it.
func TestJoinAlreadyInAtDropEndsSignInFollow(t *testing.T) {
	m := addedShell(t)
	feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
	joinLineRun(m, "/join late")
	feed(m, roomsPut(0, client.Room{ID: "late", Title: "Late"}))
	if !m.following || len(m.servers[0].joins) != 1 {
		t.Fatalf("before the drop: following %v, waits %v", m.following, m.servers[0].joins)
	}
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	if m.cur != (roomRef{0, "late"}) || m.following {
		t.Errorf("view %v, following %v", m.cur, m.following)
	}
}

// C3 (B2, B10): an edit before the row: no open, `joined #Lab` at the
// answer, whether the row came before it or after.
func TestJoinFollowEditEnds(t *testing.T) {
	for _, rowFirst := range []bool{true, false} {
		m, _ := joinQueuedShell(t)
		keys(m, "x")
		if rowFirst {
			feed(m, roomsPut(0, labRoom))
		}
		feed(m, joinEnd(401, "lab", nil))
		if !rowFirst {
			feed(m, roomsPut(0, labRoom))
		}
		if m.cur != (roomRef{0, "general"}) || noteText(m) != "joined #Lab" {
			t.Errorf("rowFirst %v: view %v, bar %q", rowFirst, m.cur, noteText(m))
		}
	}
}

// C4 (B3): each move ends the follow; scrolling, selection mode, help and
// goTo to the room in view do not, nor opening the switcher or the sidebar
// cursor and leaving it without moving (B5: the open waits under them,
// TestJoinFollowWaitsForOverlay).
func TestJoinFollowMoves(t *testing.T) {
	moves := map[string]func(m *Shell){
		"next room":       func(m *Shell) { keys(m, "ctrl+n") },
		"previous":        func(m *Shell) { keys(m, "ctrl+p") },
		"number":          func(m *Shell) { keys(m, "alt+2") },
		"goTo another":    func(m *Shell) { m.goTo(roomRef{0, "ops"}) },
		"switcher":        func(m *Shell) { keys(m, "ctrl+k", "down", "enter") },
		"sidebar cursor":  func(m *Shell) { keys(m, "esc", "h", "j", "enter") },
		"sidebar tap":     func(m *Shell) { tapSideText(t, m, "ops") },
		"tap from cursor": func(m *Shell) { keys(m, "esc", "h"); tapSideText(t, m, "ops") },
	}
	for name, move := range moves {
		m, _ := joinQueuedShell(t)
		move(m)
		if m.jf != nil || m.cur == (roomRef{0, "general"}) {
			t.Errorf("%s: view %v, the follow lasts: %v", name, m.cur, m.jf != nil)
		}
	}
	stays := map[string]func(m *Shell){
		"room in view":    func(m *Shell) { m.goTo(m.cur) },
		"selection mode":  func(m *Shell) { keys(m, "esc") },
		"scrolling":       func(m *Shell) { keys(m, "esc"); m.wheel(actScrollUp) },
		"help":            func(m *Shell) { keys(m, "f1", "esc") },
		"help from sel":   func(m *Shell) { keys(m, "esc", "?", "esc") },
		"switcher closed": func(m *Shell) { keys(m, "ctrl+k", "esc") },
		"cursor closed":   func(m *Shell) { keys(m, "esc", "h", "j", "esc") },
		"tap room in view": func(m *Shell) {
			tapSideText(t, m, "general")
		},
	}
	for name, stay := range stays {
		m, _ := joinQueuedShell(t)
		stay(m)
		if m.jf == nil || m.cur != (roomRef{0, "general"}) {
			t.Errorf("%s: view %v, the follow ended: %v", name, m.cur, m.jf == nil)
		}
	}
	// Leaving or opening the sidebar cursor with no move: /join's follow
	// lasts, /add-server's ends (B8 of M2.3f).
	cursorStays := map[string]func(m *Shell){
		"wheel from cursor": func(m *Shell) { keys(m, "esc", "h"); feed(m, wheelAt(tea.MouseWheelUp, m.width-1, 2)) },
		"heading tap":       func(m *Shell) { tapSideText(t, m, "Example Chat") },
		"pane tap from cursor": func(m *Shell) {
			keys(m, "esc", "h")
			tapText(t, m, "all quiet")
		},
	}
	for name, stay := range cursorStays {
		m, _ := joinQueuedShell(t)
		m.following = true
		stay(m)
		if m.jf == nil || m.following || m.cur != (roomRef{0, "general"}) {
			t.Errorf("%s: view %v, join follow ended %v, add-server follow lasts %v", name, m.cur, m.jf == nil, m.following)
		}
	}
	// Another /join that ends in `already in` is a move.
	m, _ := joinQueuedShell(t)
	joinLineRun(m, "/join ops")
	if m.jf != nil || m.cur != (roomRef{0, "ops"}) {
		t.Errorf("view %v, follow %+v", m.cur, m.jf)
	}
	// One that ends in `already in` the room in view is no move, but it
	// has no join to follow.
	m, _ = joinQueuedShell(t)
	joinLineRun(m, "/join general")
	if m.jf != nil || m.cur != (roomRef{0, "general"}) {
		t.Errorf("view %v, follow %+v", m.cur, m.jf)
	}
}

// C5 (B4): a row there already when the answer comes opens at once; a
// thread's ID opens its thread row.
func TestJoinFollowRowThere(t *testing.T) {
	m, _ := joinQueuedShell(t)
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf())
	opened(t, m)

	m, _, rec := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join th1")
	askBegins(m)
	feed(m, listing(0), outboxOf())
	if len(rec.rooms) != 1 {
		t.Fatalf("joins %v", rec.rooms)
	}
	feed(m, outboxOf(joinEntry(401, "th1", client.Queued)), roomsPut(0, client.Room{ID: "th1", Title: "thread", Parent: "ops"}))
	if m.cur != (roomRef{0, "th1"}) || m.order[m.index(m.cur)].thread != true {
		t.Errorf("view %v", m.cur)
	}
}

// C6 (B5): under an overlay, a popup or a question the room opens after
// it closes; the answer shows nothing meanwhile, and a later outbox
// snapshot, which no longer lists the answered join, keeps the follow.
func TestJoinFollowWaitsForOverlay(t *testing.T) {
	for _, tc := range []struct {
		name        string
		open, close func(m *Shell)
	}{
		{"help", func(m *Shell) { keys(m, "f1") }, func(m *Shell) { keys(m, "esc") }},
		{"switcher", func(m *Shell) { keys(m, "ctrl+k") }, func(m *Shell) { keys(m, "esc") }},
		{"sidebar cursor", func(m *Shell) { keys(m, "esc", "h", "j") }, func(m *Shell) { keys(m, "esc") }},
		{"question", func(m *Shell) {
			m.ask(&confirmState{question: "really? y/N", short: "really? y/N", no: func() tea.Cmd { return nil }})
		}, func(m *Shell) { keys(m, "n") }},
		{"popup", func(m *Shell) { m.menu = &muteMenu{title: line{glyph("Menu", stBold)}} }, func(m *Shell) { keys(m, "esc") }},
	} {
		for _, rowFirst := range []bool{true, false} {
			m, _ := joinQueuedShell(t)
			tc.open(m)
			if (m.top() == modeInput || m.top() == modeSelection) && m.menu == nil {
				t.Fatalf("%s: nothing open: %v", tc.name, m.top())
			}
			if rowFirst {
				feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil))
			} else {
				feed(m, joinEnd(401, "lab", nil), roomsPut(0, labRoom))
			}
			// Another post's snapshot: the join is gone from it.
			feed(m, outboxOf(post(402, "hi", client.Queued)), outboxOf())
			if m.cur != (roomRef{0, "general"}) || m.jf == nil || m.notice != nil {
				t.Fatalf("%s, rowFirst %v: view %v, follow %+v, bar %q", tc.name, rowFirst, m.cur, m.jf, noteText(m))
			}
			tc.close(m)
			if m.top() != modeInput && m.top() != modeSelection || m.menu != nil {
				t.Fatalf("%s: still open: %v", tc.name, m.top())
			}
			if m.cur != (roomRef{0, "lab"}) || m.notice != nil || m.jf != nil {
				t.Errorf("%s, rowFirst %v: view %v, bar %q, follow %+v", tc.name, rowFirst, m.cur, noteText(m), m.jf)
			}
		}
	}

	m, _ := joinQueuedShell(t)
	keys(m, "ctrl+c") // the quit question: one is unsent
	if m.top() != modeConfirm {
		t.Fatalf("mode %v", m.top())
	}
	feed(m, roomsPut(0, labRoom))
	if m.cur != (roomRef{0, "general"}) {
		t.Fatalf("view %v under the question", m.cur)
	}
	keys(m, "n")
	if m.cur != (roomRef{0, "lab"}) {
		t.Errorf("view %v after the question", m.cur)
	}
}

// N156 (B4, B8, B10): the spec does not say whether room_update joined
// comes before or with the join's answer: either order opens the room, and
// the bar says no `joined`.
func TestN156_EitherOrderOpens(t *testing.T) {
	for _, tc := range []struct {
		name string
		msgs []tea.Msg
	}{
		{"row, then answer", []tea.Msg{roomsPut(0, labRoom), joinEnd(401, "lab", nil), outboxOf()}},
		{"answer, then row", []tea.Msg{joinEnd(401, "lab", nil), outboxOf(), roomsPut(0, labRoom)}},
	} {
		m, _ := joinQueuedShell(t)
		feed(m, tc.msgs...)
		opened(t, m)
		if strings.Contains(noteText(m), "joined") {
			t.Errorf("%s: bar %q", tc.name, noteText(m))
		}
	}
}

// C8 (B7): two /joins: both are sent, only the newest opens.
func TestJoinFollowNewest(t *testing.T) {
	m, _, rec := joinShell(Options{}, 100, 30)
	feed(m, listing(0, client.NotJoinedRoom{ID: "lab", Title: "Lab", Members: -1}, client.NotJoinedRoom{ID: "dev", Title: "Dev", Members: -1}))
	joinLineRun(m, "/join lab")
	joinLineRun(m, "/join dev")
	if len(rec.rooms) != 2 {
		t.Fatalf("joins %v", rec.rooms)
	}
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued), joinEntry(402, "dev", client.Queued)),
		roomsPut(0, labRoom, client.Room{ID: "dev", Title: "Dev"}),
		joinEnd(401, "lab", nil), joinEnd(402, "dev", nil), outboxOf())
	if m.cur != (roomRef{0, "dev"}) || noteText(m) != "joined #Lab" {
		t.Errorf("view %v, bar %q", m.cur, noteText(m))
	}
}

// C9 (B8): a reconnect before the join is written keeps the follow; a
// disconnect after the answer, with no row, ends it.
func TestJoinFollowReconnect(t *testing.T) {
	m, _ := joinQueuedShell(t)
	feed(m, serverMsg{0, client.StateChanged{State: client.Connecting}}, serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf == nil {
		t.Fatal("a reconnect before the write ended the follow")
	}
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil))
	opened(t, m)

	m, _ = joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", nil), serverMsg{0, client.StateChanged{State: client.Connecting}}, serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf != nil {
		t.Fatal("a disconnect after the answer left the follow")
	}
	feed(m, roomsPut(0, labRoom))
	if m.cur != (roomRef{0, "general"}) || m.notice != nil {
		t.Errorf("view %v, bar %q", m.cur, noteText(m))
	}

	// Under help, the answered follow waits for the overlay; a disconnect
	// ends it when the row is missing then, whatever the order of answer
	// and row before.
	drop := []tea.Msg{serverMsg{0, client.StateChanged{State: client.Connecting}}, serverMsg{0, client.StateChanged{State: client.Live}}}
	for _, tc := range []struct {
		name   string
		before []tea.Msg
		opens  bool
	}{
		{"answer, then row", []tea.Msg{joinEnd(401, "lab", nil), roomsPut(0, labRoom)}, true},
		{"row, then answer", []tea.Msg{roomsPut(0, labRoom), joinEnd(401, "lab", nil)}, true},
		{"row, answer, row gone", []tea.Msg{roomsPut(0, labRoom), joinEnd(401, "lab", nil), roomsLeave(0, "lab")}, false},
	} {
		m, _ := joinQueuedShell(t)
		keys(m, "f1")
		feed(m, tc.before...)
		feed(m, drop...)
		if (m.jf != nil) != tc.opens {
			t.Errorf("%s: the follow lasts: %v", tc.name, m.jf != nil)
		}
		feed(m, roomsPut(0, labRoom))
		keys(m, "esc")
		if got := m.cur == (roomRef{0, "lab"}); got != tc.opens {
			t.Errorf("%s: view %v", tc.name, m.cur)
		}
	}

	// A relist on a connection that stays up (Listing, then Live: a server
	// frame that adds rooms or history) is no end of the connection
	// (B8): the answered follow lasts (found by the second code review).
	m, _ = joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", nil), serverMsg{0, client.StateChanged{State: client.Listing}}, serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf == nil {
		t.Fatal("a relist on a live connection ended the follow")
	}
	feed(m, roomsPut(0, labRoom))
	opened(t, m)

	// The state a real disconnect sends is Backoff, with a Delay: the same
	// end as Connecting when the row is missing.
	m, _ = joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", nil), serverMsg{0, client.StateChanged{State: client.Backoff, Delay: time.Second}}, serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf != nil {
		t.Fatal("a Backoff after the answer, with no row, left the follow")
	}

	// A follow kept at a disconnect for its row (under help) ends when the
	// room list after the reconnect no longer has the row (B8; found by
	// the second code review).
	m, _ = joinQueuedShell(t)
	keys(m, "f1")
	feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil), serverMsg{0, client.StateChanged{State: client.Connecting}}, roomsLeave(0, "lab"), serverMsg{0, client.StateChanged{State: client.Live}})
	if m.jf != nil {
		t.Error("a follow whose row the reconnect dropped lasts")
	}
	feed(m, roomsPut(0, labRoom))
	keys(m, "esc")
	if m.cur != (roomRef{0, "general"}) {
		t.Errorf("view %v", m.cur)
	}
}

// C10 (B9): each of these ends the follow, with only its d3 text.
func TestJoinFollowEnds(t *testing.T) {
	failed := joinEntry(401, "lab", client.Failed)
	failed.Failure = &client.Failure{Cause: client.RateLimited}
	cases := map[string][]any{
		"signed out":     {serverMsg{0, client.StateChanged{State: client.SignedOut}}},
		"closed":         {serverMsg{0, client.StateChanged{State: client.Closed}}},
		"another user":   {serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "other"}, Previous: "lars"}}},
		"another signin": {serverMsg{0, client.SignedIn{You: proto.User{UserID: "other"}, Previous: "lars"}}},
		"no rooms":       {serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "x"}}}},
		"error":          {joinEnd(401, "lab", &proto.Error{Code: proto.CodeDenied, Message: "You are banned"})},
		"failed":         {outboxOf(failed)},
		"discarded":      {outboxOf()},
	}
	for name, evs := range cases {
		m, _ := joinQueuedShell(t)
		endsCase(t, m, name, evs)
	}
	// A failure in the first snapshot that lists the join (snapshots
	// coalesce): the failure path ends the follow.
	m, _, _ := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	endsCase(t, m, "failed at once", []any{outboxOf(failed)})
	if got := refusals(m); len(got) != 1 || !strings.HasPrefix(got[0], "not joined: #Lab||") || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
}

// endsCase feeds evs, then the room's row, and checks that the follow had
// ended and the view stayed.
func endsCase(t *testing.T, m *Shell, name string, evs []any) {
	t.Helper()
	for _, ev := range evs {
		feed(m, ev.(serverMsg))
	}
	was := m.cur
	if m.jf != nil {
		t.Errorf("%s: the follow lasts", name)
	}
	feed(m, roomsPut(0, labRoom))
	if m.cur != was {
		t.Errorf("%s: the view moved to %v", name, m.cur)
	}
}

// C11 (B10): the answer while the follow lasts shows no `joined`, then or
// later; an error always shows.
func TestJoinFollowSaysNothing(t *testing.T) {
	m, _ := joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", nil))
	keys(m, "x") // the follow ends after the answer
	feed(m, roomsPut(0, labRoom))
	if m.cur != (roomRef{0, "general"}) || m.notice != nil {
		t.Errorf("view %v, bar %q", m.cur, noteText(m))
	}
	m, _ = joinQueuedShell(t)
	feed(m, joinEnd(401, "lab", &proto.Error{Code: proto.CodeDenied, Message: "You are banned"}))
	if got := refusals(m); !slices.Equal(got, []string{"not joined: #Lab||Example Chat: You are banned"}) || m.notice != nil {
		t.Errorf("boxes %q, bar %q", got, noteText(m))
	}
}
