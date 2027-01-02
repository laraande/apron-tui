package ui

import (
	"fmt"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// What ends each wait of the UI, as the code does it
// (docs/briefs/fix-session-state-ends.md): every wait against every
// cause, sent through the shell as the session sends it.

// endsEvents are the ways a session's change reaches the waits of server
// i. The first six are the causes; "syncing" (a relist on a connection
// that stays up) is none, and only the command list's ask ends on it.
var endsEvents = []struct {
	name string
	run  func(m *Shell, i int)
}{
	{"idle", endsState(client.Idle)},
	{"connecting", endsState(client.Connecting)},
	{"backoff", endsState(client.Backoff)},
	{"signed out", endsState(client.SignedOut)},
	{"closed", endsState(client.Closed)},
	{"another sign-in", func(m *Shell, i int) {
		feed(m, serverMsg{i, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: m.servers[i].acct.id}})
	}},
	{"another identity", func(m *Shell, i int) {
		feed(m, serverMsg{i, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: m.servers[i].acct.id}})
	}},
	{"renamed", func(m *Shell, i int) {
		feed(m, serverMsg{i, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: m.servers[i].acct.id, SameAccount: true}})
	}},
	{"replaced", func(m *Shell, i int) {
		// As after an end: with no old session there is no outbox to take
		// over, whose failure would say so in the bar.
		m.servers[i].session = nil
		m.connect(i, Server{Address: m.servers[i].addr, Session: &client.Session{}})
		m.Update(nil)
	}},
	{"syncing", endsState(client.Listing)},
}

func endsState(st client.State) func(*Shell, int) {
	return func(m *Shell, i int) { feed(m, serverMsg{i, client.StateChanged{State: st}}) }
}

// endsWait is a wait of server i under way, and what is left of it.
type endsWait struct {
	wait  string // its name in the shell's list of waits
	name  string // the case
	i     int
	start func(t *testing.T) *Shell
	left  func(m *Shell) string
	want  map[string]string // by the event's name; every event has one
}

// endsWant is a want of the same text for each event, less the ones in but.
func endsWant(all string, but map[string]string) map[string]string {
	w := map[string]string{}
	for _, e := range endsEvents {
		w[e.name] = all
		if s, ok := but[e.name]; ok {
			w[e.name] = s
		}
	}
	return w
}

func endsWaits() []endsWait {
	joins := func(m *Shell) string {
		return fmt.Sprintf("lines %d, queued %d, bar %q", len(m.servers[0].joins), len(m.servers[0].cmds), noteText(m))
	}
	line := func(st client.State, text string, asked bool) func(*testing.T) *Shell {
		return func(t *testing.T) *Shell {
			m, _, _ := joinShell(Options{}, 100, 30)
			feed(m, serverMsg{0, client.StateChanged{State: st}})
			joinLineRun(m, text)
			if asked {
				askBegins(m)
			}
			if len(m.servers[0].joins) != 1 || m.servers[0].joins[0].forLive == asked {
				t.Fatalf("no line waits: %+v", m.servers[0].joins)
			}
			return m
		}
	}
	unbegun := func(t *testing.T) *Shell {
		m, _, _ := joinShell(Options{}, 100, 30)
		joinLineRun(m, "/join Qux")
		if w := m.servers[0].joins; len(w) != 1 || w[0].forLive || w[0].begun {
			t.Fatalf("no line waits so: %+v", w)
		}
		return m
	}
	follow := func(m *Shell) string { return fmt.Sprintf("follow %v, bar %q", m.jf != nil, noteText(m)) }
	checks := func(m *Shell) string { return fmt.Sprintf("checks %d", len(m.createChecks)) }
	list := func(m *Shell) string {
		return fmt.Sprintf("ask %d, list %v", m.servers[0].cl.ask, m.servers[0].cl.have)
	}
	asks := func(m *Shell) string {
		return fmt.Sprintf("status %v, mutes %d, bar %q", m.servers[0].askingStatus, len(m.servers[0].askingFor), noteText(m))
	}
	added := func(m *Shell) string { return fmt.Sprintf("following %v", m.following) }
	held := func(m *Shell) string {
		return fmt.Sprintf("roomless %v, rooms %d", m.servers[0].roomlessHeld, len(m.servers[0].roomHeld))
	}
	ask := func(m *Shell) string { return fmt.Sprintf("asking %v, bar %q", m.roomAsk != nil, noteText(m)) }
	gone := func(why string) string { return fmt.Sprintf("asking false, bar %q", "can't open #nope: "+why) }
	return []endsWait{
		// M4.4a3, B11: the member list.
		{"member list", "the list open", 0, func(t *testing.T) *Shell {
			m, _, _ := joinShell(Options{}, 100, 30)
			hookMembers(m)
			m.membersLine("/members", []string{"/members"})
			if !m.membersOpen() {
				t.Fatalf("not open: %q", noteText(m))
			}
			return m
		}, func(m *Shell) string { return fmt.Sprintf("open %v", m.membersOpen()) }, endsWant("open true", map[string]string{
			"signed out": "open false",
			"closed":     "open false",
			"replaced":   "open false",
		})},
		{"room ask", "ask about a room", 0, func(t *testing.T) *Shell {
			m, _, _ := joinShell(Options{}, 100, 30)
			takesAsks(m)
			feed(m, replyView(m, linkMsg("apron:?room=nope")))
			keys(m, "up", "o", "enter")
			if m.roomAsk == nil {
				t.Fatal("no ask")
			}
			return m
		}, ask, endsWant(`asking true, bar ""`, map[string]string{
			"idle":             gone("the connection was lost"),
			"connecting":       gone("the connection was lost"),
			"backoff":          gone("the connection was lost"),
			"closed":           gone("the connection was lost"),
			"replaced":         gone("the connection was lost"),
			"signed out":       gone("Example Chat is not signed in"),
			"another sign-in":  gone(accountChanged),
			"another identity": gone(accountChanged),
		})},
		{"/join lines", "join line for Live, an ID", 0, line(client.Listing, "/join Qux", false), joins, endsWant(`lines 1, queued 0, bar "looking for #Qux…"`, map[string]string{
			"idle":             `lines 0, queued 1, bar "joining #Qux…"`,
			"connecting":       `lines 0, queued 1, bar "joining #Qux…"`,
			"backoff":          `lines 0, queued 1, bar "joining #Qux…"`,
			"signed out":       `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"closed":           `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"another sign-in":  `lines 0, queued 0, bar "could not look up #Qux on Example Chat: you are signed in as another account now"`,
			"another identity": `lines 0, queued 0, bar "could not look up #Qux on Example Chat: you are signed in as another account now"`,
			"replaced":         `lines 0, queued 0, bar "looking for #Qux…"`,
		})},
		{"/join lines", "join line for Live, a name", 0, line(client.Listing, "/join my room", false), joins, endsWant(`lines 1, queued 0, bar "looking for #my room…"`, map[string]string{
			"idle":             `lines 0, queued 0, bar "could not look up #my room on Example Chat: the connection ended before it answered"`,
			"connecting":       `lines 0, queued 0, bar "could not look up #my room on Example Chat: the connection ended before it answered"`,
			"backoff":          `lines 0, queued 0, bar "could not look up #my room on Example Chat: the connection ended before it answered"`,
			"signed out":       `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"closed":           `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"another sign-in":  `lines 0, queued 0, bar "could not look up #my room on Example Chat: you are signed in as another account now"`,
			"another identity": `lines 0, queued 0, bar "could not look up #my room on Example Chat: you are signed in as another account now"`,
			"replaced":         `lines 0, queued 0, bar "looking for #my room…"`,
		})},
		{"/join lines", "join line asked", 0, line(client.Live, "/join Qux", true), joins, endsWant(`lines 1, queued 0, bar "looking for #Qux…"`, map[string]string{
			"signed out": `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"closed":     `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"replaced":   `lines 0, queued 0, bar "looking for #Qux…"`,
		})},
		{"/join lines", "join line asked, wait not begun", 0, unbegun, joins, endsWant(`lines 1, queued 0, bar "looking for #Qux…"`, map[string]string{
			"signed out": `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"closed":     `lines 0, queued 0, bar "! Example Chat is not signed in: nothing sent"`,
			"replaced":   `lines 0, queued 0, bar "looking for #Qux…"`,
		})},
		{"join follow", "join follow, not answered", 0, func(t *testing.T) *Shell {
			m, _ := joinQueuedShell(t)
			return m
		}, follow, endsWant(`follow true, bar "joining #Lab…"`, map[string]string{
			"signed out":       `follow false, bar "joining #Lab…"`,
			"closed":           `follow false, bar "joining #Lab…"`,
			"another sign-in":  `follow false, bar "joining #Lab…"`,
			"another identity": `follow false, bar "joining #Lab…"`,
			"renamed":          `follow false, bar "joining #Lab…"`,
			"replaced":         `follow false, bar "joining #Lab…"`,
		})},
		{"join follow", "join follow, answered, no row", 0, func(t *testing.T) *Shell {
			m, _ := joinQueuedShell(t)
			feed(m, joinEnd(401, "lab", nil))
			return m
		}, follow, endsWant(`follow false, bar ""`, map[string]string{
			"syncing": `follow true, bar ""`,
		})},
		{"join follow", "join follow, answered, its row there", 0, func(t *testing.T) *Shell {
			m, _ := joinQueuedShell(t)
			keys(m, "f1")
			feed(m, roomsPut(0, labRoom), joinEnd(401, "lab", nil))
			return m
		}, follow, endsWant(`follow true, bar ""`, map[string]string{
			"signed out":       `follow false, bar ""`,
			"closed":           `follow false, bar ""`,
			"another sign-in":  `follow false, bar ""`,
			"another identity": `follow false, bar ""`,
			"renamed":          `follow false, bar ""`,
			"replaced":         `follow false, bar ""`,
		})},
		{"join follow", "create follow, answered, no row", 0, func(t *testing.T) *Shell {
			m, _, _ := createQueued(t, "/create vault", false)
			feed(m, createEnd(501, "vault", nil), outboxOf())
			return m
		}, follow, endsWant(`follow false, bar "created #vault"`, map[string]string{
			"syncing": `follow true, bar ""`,
		})},
		{"create checks", "create check", 0, func(t *testing.T) *Shell {
			m, _, _ := createQueued(t, "/create-private vault", true)
			feed(m, createEnd(501, "vault", nil), outboxOf())
			if len(m.createChecks) != 1 {
				t.Fatalf("checks %v", m.createChecks)
			}
			return m
		}, checks, endsWant(`checks 0`, map[string]string{
			"syncing": `checks 1`,
		})},
		{"upload look", "upload look under way", 0, uploadLooking, func(m *Shell) string {
			return fmt.Sprintf("looking %v", m.look != nil)
		}, endsWant(`looking true`, map[string]string{
			// The room goes with the sign-out: as at a change (B6, B14).
			"signed out": "looking false",
		})},
		{"command list", "command list asked", 0, func(*testing.T) *Shell {
			m, _, _ := cmdShell(Options{}, 100, 30)
			keys(m, "/")
			return m
		}, list, endsWant(`ask 0, list false`, map[string]string{
			"replaced": `ask 1, list false`,
		})},
		{"command list", "command list answered", 0, func(*testing.T) *Shell {
			m, _, _ := cmdShell(Options{}, 100, 30)
			keys(m, "/")
			answer(m, 0, 1, answerList...)
			return m
		}, list, endsWant(`ask 0, list true`, map[string]string{
			"signed out":       `ask 0, list false`,
			"another sign-in":  `ask 0, list false`,
			"another identity": `ask 0, list false`,
			"renamed":          `ask 0, list false`,
			"replaced":         `ask 2, list true`,
		})},
		{"status and mute asks", "status asked", 0, func(*testing.T) *Shell {
			m, _, _ := localShell(true)
			enterLine(m, "/status dnd")
			return m
		}, asks, endsWant(`status true, mutes 0, bar "setting your status on Example Chat…"`, map[string]string{
			"signed out": `status false, mutes 0, bar ""`,
			"closed":     `status false, mutes 0, bar ""`,
		})},
		{"status and mute asks", "mute asked", 0, func(*testing.T) *Shell {
			m, _, _ := localShell(true)
			enterLine(m, "/mute 5m")
			return m
		}, asks, endsWant(`status false, mutes 1, bar "muting #general on Example Chat…"`, map[string]string{
			"signed out": `status false, mutes 0, bar ""`,
			"closed":     `status false, mutes 0, bar ""`,
		})},
		{"sign-in follow", "sign-in follow", 2, addedShell, added, endsWant(`following true`, map[string]string{
			"signed out": `following false`,
			"closed":     `following false`,
		})},
		{"sign-in follow", "sign-in follow, due under help", 2, func(t *testing.T) *Shell {
			m := addedShell(t)
			keys(m, "f1")
			feed(m, newRooms()...)
			if !m.following || !m.followDue {
				t.Fatal("no move is due")
			}
			return m
		}, added, endsWant(`following true`, map[string]string{
			"signed out": `following false`,
			"closed":     `following false`,
		})},
		{"late answers", "late answers", 0, func(t *testing.T) *Shell {
			m, s := outShell(Options{}, 100, 30)
			discardKick(t, m, s, 101)
			m.servers[0].roomlessHeld = true
			return m
		}, held, endsWant(`roomless false, rooms 0`, map[string]string{
			"another sign-in":  `roomless true, rooms 1`, // its connection's end dropped them before
			"another identity": `roomless true, rooms 1`,
			"renamed":          `roomless true, rooms 1`,
			"syncing":          `roomless true, rooms 1`,
		})},
	}
}

// TestSessionEndsWaits pins what each cause leaves of each wait. It
// passes before the waits have one list and after.
func TestSessionEndsWaits(t *testing.T) {
	for _, w := range endsWaits() {
		for _, e := range endsEvents {
			t.Run(w.name+"/"+e.name, func(t *testing.T) {
				m := w.start(t)
				before := w.left(m)
				if before != w.want["syncing"] && w.wait != "command list" {
					t.Fatalf("at the start: %s", before)
				}
				e.run(m, w.i)
				if got := w.left(m); got != w.want[e.name] {
					t.Errorf("%s\nwant %s", got, w.want[e.name])
				}
			})
		}
	}
}

// The same causes on another server leave each wait as it is.
func TestSessionEndsOtherServersWaits(t *testing.T) {
	for _, w := range endsWaits() {
		for _, e := range endsEvents {
			t.Run(w.name+"/"+e.name, func(t *testing.T) {
				m := w.start(t)
				before := w.left(m)
				e.run(m, 1)
				if got := w.left(m); got != before {
					t.Errorf("%s\nwant %s", got, before)
				}
			})
		}
	}
}

// Waits that meet in one end: which stays, and whose text the bar keeps.
func TestSessionEndsTogether(t *testing.T) {
	state := func(i int, st client.State) serverMsg { return serverMsg{i, client.StateChanged{State: st}} }
	t.Run("an open whose line never queued ends with the line", func(t *testing.T) {
		m, _, _ := joinShell(Options{}, 100, 30)
		feed(m, state(0, client.Listing))
		joinLineRun(m, "/join my room")
		if m.jf == nil {
			t.Fatal("no follow")
		}
		feed(m, state(0, client.Backoff))
		if m.jf != nil {
			t.Error("the follow lasts")
		}
	})
	t.Run("a valid ID is not queued on a frame without rooms", func(t *testing.T) {
		m, _, rec := joinShell(Options{}, 100, 30)
		feed(m, state(0, client.Listing))
		joinLineRun(m, "/join Qux")
		srvFrame(m, 0, "Example Chat")
		if len(m.servers[0].joins) != 1 {
			t.Fatalf("the frame ended the line: %q", noteText(m))
		}
		feed(m, state(0, client.Backoff))
		if want := "Example Chat has no rooms"; noteText(m) != want || len(rec.rooms) != 0 {
			t.Errorf("joins %v, bar %q, want %q", rec.rooms, noteText(m), want)
		}
	})
	t.Run("a notice for two servers goes with one, the other's mark stays", func(t *testing.T) {
		m, _, _ := localShell(true)
		m.servers[0].askingFor = map[string]bool{"": true}
		m.servers[1].askingFor = map[string]bool{"": true}
		m.say("pausing", stPlain)
		m.notice.asks = []roomRef{{0, ""}, {1, ""}}
		feed(m, state(0, client.SignedOut))
		if m.notice != nil || m.servers[0].asking("") || !m.servers[1].asking("") {
			t.Errorf("bar %q, marks %v %v", noteText(m), m.servers[0].askingFor, m.servers[1].askingFor)
		}
	})
	t.Run("created comes after the lines' text", func(t *testing.T) {
		m, _, _ := createQueued(t, "/create vault", false)
		m.servers[0].joins = []joinWait{{ref: m.cur, text: "/join foo", name: "foo"}}
		feed(m, createEnd(501, "vault", nil), outboxOf(), state(0, client.SignedOut))
		if len(m.servers[0].joins) != 0 || noteText(m) != "created #vault" {
			t.Errorf("lines %d, bar %q", len(m.servers[0].joins), noteText(m))
		}
	})
}
