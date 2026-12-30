package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/client"
)

// waitingStates are a /help of #Lab in each state that needs nothing from
// you, and needsYou in each that offers a retry for itself.
func waitingStates(now time.Time) (waiting, needsYou map[string]client.OutboxEntry) {
	of := func(st client.EntryState, mod func(*client.OutboxEntry)) client.OutboxEntry {
		e := command(0, "/help", st)
		e.Command.RoomID = "lab"
		if st != client.Queued {
			e = written(e, now)
		}
		if mod != nil {
			mod(&e)
		}
		return e
	}
	waiting = map[string]client.OutboxEntry{
		"queued":       of(client.Queued, nil),
		"sending":      of(client.Sending, nil),
		"no reply 6 s": of(client.Sending, func(e *client.OutboxEntry) { e.NoReply = true }),
		"unconfirmed":  of(client.Unconfirmed, nil),
		"rate limited": of(client.Queued, func(e *client.OutboxEntry) { e.RetryAt = now.Add(time.Minute) }),
		"held":         of(client.Queued, func(e *client.OutboxEntry) { e.Held = true }),
	}
	needsYou = map[string]client.OutboxEntry{
		"failed":  denied(of(client.Failed, nil)),
		"stalled": stalledAt(of(client.Sending, nil), now),
	}
	return waiting, needsYou
}

// helpFromOpen types /help in #Lab, open to read, and gives the outbox entry
// e the command's key.
func helpFromOpen(t *testing.T, m *Shell, e client.OutboxEntry) client.OutboxEntry {
	t.Helper()
	joinLineRun(m, "/help")
	if len(m.servers[0].cmds) != 1 {
		t.Fatalf("%d commands noted", len(m.servers[0].cmds))
	}
	for k, n := range m.servers[0].cmds {
		if !n.open {
			t.Fatal("not noted as sent from a room open to read")
		}
		e.Key = k
	}
	return e
}

// keysAt are the keys of the entries that show in ref's pane.
func keysAt(m *Shell, ref roomRef) []uint64 {
	var out []uint64
	for _, e := range m.postsAt(ref) {
		out = append(out, e.Key)
	}
	return out
}

// A command sent from a room open to read that was closed since has no row
// in another room while it waits for its answer; the bar still counts it.
func TestWaitingCommandOfClosedRoom(t *testing.T) {
	first := roomRef{0, "dm"}
	waiting, _ := waitingStates(time.Now())
	for name, e := range waiting {
		t.Run(name, func(t *testing.T) {
			m, _, _ := readingShell(t, Options{}, 100, 30)
			e := helpFromOpen(t, m, e)
			feed(m, outboxOf(e))
			if got := keysAt(m, labRef); !slices.Equal(got, []uint64{e.Key}) {
				t.Fatalf("in its own room: rows %v", got)
			}
			keys(m, "esc", "1")
			if m.cur != first || m.peek != nil {
				t.Fatalf("view %v, open room %v", m.cur, m.peek)
			}
			if got := keysAt(m, first); len(got) != 0 {
				t.Errorf("rows %v in %v\n%s", got, first, plainScreen(m))
			}
			if got := plainScreen(m); strings.Contains(got, "/help") || !strings.Contains(got, "1 unsent") {
				t.Errorf("screen:\n%s", got)
			}
			// The same once the room is open again: its row is there.
			openFirstNotJoined(m)
			if got := keysAt(m, labRef); m.cur != labRef || !slices.Equal(got, []uint64{e.Key}) {
				t.Errorf("open again: view %v, rows %v", m.cur, got)
			}
		})
	}
}

// With no room joined, the server's placeholder pane does not show it
// either.
func TestWaitingCommandOfClosedRoomNoRooms(t *testing.T) {
	placeholder := roomRef{0, ""}
	waiting, needsYou := waitingStates(time.Now())
	for name, e := range waiting {
		t.Run(name, func(t *testing.T) {
			for need, f := range needsYou {
				m, _, _ := readingShell(t, Options{}, 100, 30)
				e := helpFromOpen(t, m, e)
				feed(m, outboxOf(e))
				if got := keysAt(m, labRef); m.cur != labRef || !slices.Equal(got, []uint64{e.Key}) {
					t.Fatalf("in its own room: view %v, rows %v", m.cur, got)
				}
				leaveAll(m)
				m.dropPeek()
				if _, ok := m.firstRoom(0); ok || m.viewRoom(labRef) != nil {
					t.Fatalf("a room is left: %v", m.order)
				}
				if got := keysAt(m, placeholder); len(got) != 0 {
					t.Errorf("rows %v in the placeholder", got)
				}
				f.Key = e.Key
				feed(m, outboxOf(f))
				if got := keysAt(m, placeholder); !slices.Equal(got, []uint64{e.Key}) {
					t.Errorf("%s: rows %v in the placeholder", need, got)
				}
			}
		})
	}
}

// One that waits while its room closes, and only then fails or stalls, has
// its row come into the first room, where d and Enter reach it.
func TestCommandOfClosedRoomFailsLater(t *testing.T) {
	first := roomRef{0, "dm"}
	waiting, needsYou := waitingStates(time.Now())
	for name, f := range needsYou {
		for _, key := range []string{"d", "enter"} {
			t.Run(name+" "+key, func(t *testing.T) {
				m, s, _ := readingShell(t, Options{}, 100, 30)
				e := helpFromOpen(t, m, waiting["sending"])
				feed(m, outboxOf(e))
				keys(m, "esc", "1")
				if got := keysAt(m, first); m.cur != first || len(got) != 0 {
					t.Fatalf("waiting: view %v, rows %v", m.cur, got)
				}
				later := f
				later.Key = e.Key
				feed(m, outboxOf(later))
				if got := keysAt(m, first); !slices.Equal(got, []uint64{e.Key}) {
					t.Fatalf("rows %v\n%s", got, plainScreen(m))
				}
				keys(m, "G")
				step(m, discardWait) // the row came to the selection by itself
				if key == "enter" {
					pressRetry(m) // Enter, or the menu's row for it
				} else {
					keys(m, key)
				}
				got := s.discards
				if key == "enter" {
					got = s.retries
				}
				if !slices.Equal(got, []uint64{e.Key}) {
					t.Errorf("%s did not reach it: %v\n%s", key, got, plainScreen(m))
				}
			})
		}
	}
}

// One that failed, or had no reply for 30 s, keeps its row in the first
// room, so that Enter and d reach it.
func TestNeedyCommandOfClosedRoomShows(t *testing.T) {
	first := roomRef{0, "dm"}
	_, needsYou := waitingStates(time.Now())
	for name, e := range needsYou {
		t.Run(name, func(t *testing.T) {
			m, s, _ := readingShell(t, Options{}, 100, 30)
			e := helpFromOpen(t, m, e)
			feed(m, outboxOf(e))
			keys(m, "esc", "1")
			if got := keysAt(m, first); m.cur != first || !slices.Equal(got, []uint64{e.Key}) {
				t.Fatalf("view %v, rows %v", m.cur, got)
			}
			keys(m, "G")
			step(m, discardWait)
			keys(m, "d")
			if !slices.Contains(s.discards, e.Key) {
				t.Errorf("d did not reach it: discards %v\n%s", s.discards, plainScreen(m))
			}
		})
	}
}

// A post and a command of a joined room that is gone show in the first
// room while they wait, as before.
func TestWaitingEntryOfGoneRoomShows(t *testing.T) {
	for name, cmd := range map[string]bool{"post": false, "command": true} {
		t.Run(name, func(t *testing.T) {
			m, _ := outShell(Options{}, 100, 30)
			e := post(101, "hello", client.Sending)
			if cmd {
				e = command(101, "/kick @bob", client.Sending)
				m.noteCommand(0, 101, e.Command, true)
			}
			feed(m, outboxOf(written(e, m.clock())), roomsLeave(0, "general"))
			ref, ok := m.firstRoom(0)
			if !ok || ref.id == "general" {
				t.Fatalf("first room %v", ref)
			}
			if got := keysAt(m, ref); !slices.Equal(got, []uint64{101}) {
				t.Errorf("rows %v in %v", got, ref)
			}
		})
	}
}

// With its room closed, Enter on a command that needs you keeps its row,
// selected, through every later state; only its end takes it away.
func TestNeedyCommandOfClosedRoomKeepsRowAfterRetry(t *testing.T) {
	first := roomRef{0, "dm"}
	now := time.Now()
	waiting, needsYou := waitingStates(now)
	for name, e := range needsYou {
		t.Run(name, func(t *testing.T) {
			m, s, _ := readingShell(t, Options{}, 100, 30)
			e := helpFromOpen(t, m, e)
			feed(m, outboxOf(e))
			keys(m, "esc", "1")
			keys(m, "G")
			pressRetry(m)
			if !slices.Equal(s.retries, []uint64{e.Key}) {
				t.Fatalf("retries %v\n%s", s.retries, plainScreen(m))
			}
			for _, state := range []string{"sending", "rate limited", "unconfirmed", "queued"} {
				next := waiting[state]
				next.Key = e.Key
				feed(m, outboxOf(next))
				got := keysAt(m, first)
				o := m.selOut()
				if !slices.Equal(got, []uint64{e.Key}) || o == nil || o.e.Key != e.Key {
					t.Errorf("%s: rows %v, selected %v\n%s", state, got, o, plainScreen(m))
				}
			}
			again := needsYou["failed"]
			again.Key = e.Key
			feed(m, outboxOf(again))
			if got, o := keysAt(m, first), m.selOut(); !slices.Equal(got, []uint64{e.Key}) || o == nil || o.e.Key != e.Key {
				t.Errorf("failed again: rows %v, selected %v\n%s", got, o, plainScreen(m))
			}
			feed(m, serverMsg{0, client.OutboxChanged{Commands: []client.CommandDone{done(again, nil)}}})
			if got := keysAt(m, first); len(got) != 0 || m.selOut() != nil {
				t.Errorf("ended: rows %v\n%s", got, plainScreen(m))
			}
		})
	}
}

// With no row, the command still counts and Ctrl+C asks about it; its
// room joined shows it, and left again hides it.
func TestWaitingCommandOfClosedRoomCountedAndJoined(t *testing.T) {
	first := roomRef{0, "dm"}
	m, _, _ := readingShell(t, Options{}, 100, 30)
	waiting, _ := waitingStates(time.Now())
	e := helpFromOpen(t, m, waiting["sending"])
	feed(m, outboxOf(e))
	keys(m, "esc", "1")
	if keys(m, "ctrl+c"); m.confirm == nil || !strings.Contains(plainScreen(m), "drop 1 unsent") {
		t.Fatalf("Ctrl+C asked nothing:\n%s", plainScreen(m))
	}
	keys(m, "n")
	feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab"}))
	if got := keysAt(m, labRef); !slices.Equal(got, []uint64{e.Key}) {
		t.Errorf("joined: rows %v", got)
	}
	feed(m, roomsLeave(0, "lab"))
	if got, lab := keysAt(m, first), keysAt(m, labRef); len(got)+len(lab) != 0 {
		t.Errorf("left: rows %v and %v\n%s", got, lab, plainScreen(m))
	}
}
