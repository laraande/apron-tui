package ui

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
)

// Enter on a link to a room not known (slice M3.10j2,
// docs/briefs/M3.10j2.md).

// linkAsks is what was asked of the sessions, and busy makes them refuse.
type linkAsks struct {
	refs []roomRef
	ns   []uint64
	busy bool
}

func (a *linkAsks) rooms() []roomRef { return slices.Clone(a.refs) }

// takesAsks stands in for the sessions' AskRoom.
func takesAsks(m *Shell) *linkAsks {
	a := &linkAsks{}
	m.askRoom = func(i int, room string, n uint64) bool {
		if a.busy {
			return false
		}
		a.refs, a.ns = append(a.refs, roomRef{i, room}), append(a.ns, n)
		return true
	}
	return a
}

var nopeRef = roomRef{0, "nope"}

const (
	nopeLink = "apron:?room=nope"
	askingIt = "asking about #nope…"
	cantIt   = "can't open #nope: "
)

// apronAskShell is the `o` view on the links dests in #general, a room of a live
// server with rooms, with what is asked and read taken.
func apronAskShell(t *testing.T, o Options, w, h int, dests ...string) (*Shell, *linkAsks) {
	t.Helper()
	m := apronOn(t, o, w, h, dests...)
	a := takesAsks(m)
	takesReads(m)
	noCalls(t, m)
	return m, a
}

// asking is apronAskShell after Enter: the ask runs.
func asking(t *testing.T, o Options, dests ...string) (*Shell, *linkAsks) {
	t.Helper()
	if len(dests) == 0 {
		dests = []string{nopeLink}
	}
	m, a := apronAskShell(t, o, 100, 30, dests...)
	silent(t, keys(m, "enter"))
	if len(a.refs) != 1 || m.roomAsk == nil {
		t.Fatalf("asked %v, bar %q", a.refs, noteText(m))
	}
	return m, a
}

// The events of an ask, of the room nope of server 0.

// named is the answer's room, told before its outcome.
func named(title string) serverMsg {
	return serverMsg{0, client.RoomsNamed{Teach: true, Rooms: []client.NamedRoom{{ID: "nope", Title: title}}}}
}

// outcome is the outcome of the latest ask made.
func outcome(a *linkAsks, o client.AskOutcome, mod ...func(*client.RoomAsked)) serverMsg {
	ev := client.RoomAsked{RoomID: "nope", Ask: a.ns[len(a.ns)-1], Outcome: o}
	for _, f := range mod {
		f(&ev)
	}
	return serverMsg{0, ev}
}

func refused(msg string, code int) func(*client.RoomAsked) {
	return func(ev *client.RoomAsked) { ev.Err = &proto.Error{Code: int64(code), Message: msg} }
}

func waits(d time.Duration) func(*client.RoomAsked) {
	return func(ev *client.RoomAsked) { ev.RetryIn = d }
}

// known is the answer: the room told, then the outcome.
func known(m *Shell, a *linkAsks) tea.Cmd {
	cmd := feed(m, named("Nope"))
	feed(m, outcome(a, client.AskKnown))
	return cmd
}

func joinedRow(m *Shell) {
	feed(m, roomsPut(0, client.Room{ID: "nope", Title: "Nope"}))
}

// unchanged fails unless the view is still there with the ask under way.
func unchanged(t *testing.T, m *Shell) {
	t.Helper()
	if m.top() != modeView || m.roomAsk == nil || !strings.Contains(lastRow(m), "asking about #nope") {
		t.Errorf("mode %v, asking %v, bar %q", m.top(), m.roomAsk != nil, lastRow(m))
	}
}

// openedAsked fails unless the view closed onto nope, open to read.
func openedAsked(t *testing.T, m *Shell) {
	t.Helper()
	if m.links != nil || m.top() != modeSelection || m.cur != nopeRef || !m.reading() || m.roomAsk != nil {
		t.Errorf("view %v, mode %v, room %v, reading %v (bar %q)", m.links != nil, m.top(), m.cur, m.reading(), lastRow(m))
	}
}

// askFailed fails unless the view stays with why in the warning color and nothing
// runs.
func askFailed(t *testing.T, m *Shell, text string) {
	t.Helper()
	if m.top() != modeView || m.roomAsk != nil || noteText(m) != text || m.notice.st != stWarn {
		t.Errorf("mode %v, asking %v, bar %q, want %q", m.top(), m.roomAsk != nil, noteText(m), text)
	}
}

// C1 (B2): one ask of the link's server, of a room and a thread, an Apron
// link and a `#room_id`; nothing is copied or joined.
func TestApronAsks(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		ref        roomRef
	}{
		{"an Apron link", "<apron:?room=nope>", nopeRef},
		{"a room_id", "#nope", nopeRef},
		{"a message in a room", "<apron:?room=nope&message=5>", nopeRef},
		{"a thread", "<apron:?room=t9>", roomRef{0, "t9"}},
		{"another server", "<apron:?server=wss://home.example/&room=nope>", roomRef{1, "nope"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			noCalls(t, m)
			m.servers[1].state, m.servers[1].hasRooms = client.Live, true
			asks := takesAsks(m)
			// A `#room_id` not known is listed by a view taken while its
			// room was a row, left since.
			if tc.text == "#nope" {
				joinedRow(m)
			}
			feed(m, replyView(m, mdRec(tc.text)))
			keys(m, "up", "o")
			if tc.text == "#nope" {
				delete(m.servers[0].rooms, "nope")
				m.reorder()
			}
			silent(t, keys(m, "enter"))
			if !slices.Equal(asks.rooms(), []roomRef{tc.ref}) || len(rec.rooms) != 0 || len(rec.reads) != 0 {
				t.Errorf("asked %v, joins %v, reads %v", asks.rooms(), rec.rooms, rec.reads)
			}
			if bar := lastRow(m); m.top() != modeView || !strings.Contains(bar, "asking about #"+tc.ref.id+"…") {
				t.Errorf("mode %v, bar %q", m.top(), bar)
			}
		})
	}
}

// C2 (B2): the answer closes the view and opens the room to read, one read
// asked; a thread under its room; a message the link names is selected.
func TestApronAskOpens(t *testing.T) {
	m, a := asking(t, Options{})
	var reads []roomRef
	m.askRead = func(i int, room string) bool { reads = append(reads, roomRef{i, room}); return true }
	silent(t, known(m, a))
	openedAsked(t, m)
	if !slices.Equal(reads, []roomRef{nopeRef}) || noteText(m) != "" {
		t.Errorf("reads %v, bar %q", reads, noteText(m))
	}

	// A thread under its room, when that is listed.
	m, a = asking(t, Options{})
	feed(m, serverMsg{0, client.RoomsNamed{Teach: true, Rooms: []client.NamedRoom{{ID: "nope", Title: "Plans", Parent: "general"}}}},
		outcome(a, client.AskKnown))
	openedAsked(t, m)
	if r := m.viewRoom(nopeRef); r == nil || r.parent != "general" {
		t.Errorf("room %+v", r)
	}

	// The message the link names is selected once it is read.
	m, a = asking(t, Options{}, fmt.Sprintf("apron:?room=nope&message=%d", heldID))
	known(m, a)
	v := viewOf(rec{id: heldID, from: "bob", name: "Bob", text: "beakers"}, rec{id: linkID, from: "bob", name: "Bob", text: "more"})
	v.RoomID = "nope"
	feed(m, serverMsg{0, v}, readingEv("nope", client.ReadUpToDate))
	if selID(m) != heldID || noteText(m) != "" {
		t.Errorf("selected %d, bar %q", selID(m), noteText(m))
	}
}

// C5 (B7, B8, B9, B10, B11): each row of the second table, asked and
// cancelled, in color and in ASCII.
func TestApronAskOutcomes(t *testing.T) {
	noAnswer := cantIt + "no answer · Enter tries again"
	unreadable := cantIt + "the server's answer can't be read · Enter tries again"
	unlisted := cantIt + "you are in it, but it is not listed yet"
	lost := cantIt + "the connection was lost"
	type ev = func(m *Shell, a *linkAsks)
	send := func(o client.AskOutcome, mod ...func(*client.RoomAsked)) ev {
		return func(m *Shell, a *linkAsks) { feed(m, outcome(a, o, mod...)) }
	}
	state := func(st client.State) ev {
		return func(m *Shell, _ *linkAsks) { feed(m, serverMsg{0, client.StateChanged{State: st}}) }
	}
	open := func(m *Shell, a *linkAsks) { known(m, a) }
	// During a reload nothing is shown yet: an ask goes on, and a cancelled
	// one stays silent.
	quiet := func(m *Shell, asked bool) {
		t.Helper()
		if m.top() != modeView || (m.roomAsk != nil) != asked || strings.Contains(noteText(m), "can't open") {
			t.Errorf("while loading: mode %v, asking %v, bar %q", m.top(), m.roomAsk != nil, noteText(m))
		}
	}
	const opens, gone, goes = "opens", "goes on", "goes"
	for _, tc := range []struct {
		name string
		ev   ev
		// asked is what the ask ends in; else is what a cancelled one does.
		asked string
	}{
		{"not joined", open, opens},
		{"joined, with a row", func(m *Shell, a *linkAsks) { joinedRow(m); feed(m, outcome(a, client.AskJoined)) }, goes},
		{"joined, no row", send(client.AskJoined), unlisted},
		{"lacks it", send(client.AskNotListed), cantIt + "the server doesn't list it"},
		{"can't be read", send(client.AskUnreadable), unreadable},
		{"a refusal", send(client.AskRefused, refused("Unknown room \"nope\"", -32602)), cantIt + "Unknown room \"nope\""},
		{"a refusal with no message", send(client.AskRefused, refused("", int(proto.CodeDenied))), cantIt + "denied"},
		{"a refusal with an unknown code", send(client.AskRefused, refused("", 7)), cantIt + "error 7"},
		{"a long refusal", send(client.AskRefused, refused(strings.Repeat("x", 1000), 7)),
			cantIt + strings.Repeat("x", serverTextMax-1) + "…"},
		{"retry_after", send(client.AskRefused, refused("slow", int(proto.CodeRetryAfter)), waits(30*time.Second)),
			"the server asks to wait 30s"},
		{"no reply", send(client.AskNoAnswer), noAnswer},
		{"no connection", send(client.AskLost), lost},
		{"known another way", func(m *Shell, _ *linkAsks) { feed(m, roomsListed(0, nj("nope", "Nope"))) }, opens},
		{"joined another way", func(m *Shell, _ *linkAsks) { joinedRow(m) }, goes},
		{"the server loads its rooms", state(client.Listing), gone},
		{"the answer while they load", func(m *Shell, a *linkAsks) {
			state(client.Listing)(m, a)
			asked := m.roomAsk != nil
			known(m, a)
			quiet(m, asked)
			state(client.Live)(m, a)
		}, opens},
		{"a refusal while they load", func(m *Shell, a *linkAsks) {
			state(client.Listing)(m, a)
			asked := m.roomAsk != nil
			send(client.AskNotListed)(m, a)
			quiet(m, asked)
			state(client.Live)(m, a)
		}, cantIt + "the server doesn't list it"},
		{"joined while they load", func(m *Shell, a *linkAsks) {
			state(client.Listing)(m, a)
			asked := m.roomAsk != nil
			send(client.AskJoined)(m, a)
			quiet(m, asked)
			state(client.Live)(m, a)
		}, unlisted},
		{"a row while they load", func(m *Shell, a *linkAsks) { state(client.Listing)(m, a); joinedRow(m) }, goes},
		{"a row while not connected", func(m *Shell, _ *linkAsks) { m.servers[0].state = client.Idle; joinedRow(m) }, goes},
		{"connection lost", state(client.Backoff), lost},
		{"session closed", state(client.Closed), lost},
		{"sign-out", state(client.SignedOut), cantIt + "Example Chat is not signed in"},
		{"another account", func(m *Shell, _ *linkAsks) {
			feed(m, serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		}, cantIt + "you are signed in as another account now"},
		{"another identity", func(m *Shell, _ *linkAsks) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}})
		}, cantIt + "you are signed in as another account now"},
		{"renamed", func(m *Shell, _ *linkAsks) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}})
		}, gone},
		{"no rooms", func(m *Shell, _ *linkAsks) { srvFrame(m, 0, "Example Chat") }, cantIt + "Example Chat has no rooms"},
		{"another ask's outcome", func(m *Shell, a *linkAsks) {
			feed(m, outcome(a, client.AskNotListed, func(ev *client.RoomAsked) { ev.Ask = 99 }))
		}, gone},
		{"a resize", func(m *Shell, _ *linkAsks) { feed(m, tea.WindowSizeMsg{Width: 10, Height: 3}) }, gone},
	} {
		for _, ascii := range []bool{false, true} {
			t.Run(fmt.Sprintf("asked: %s, ascii %v", tc.name, ascii), func(t *testing.T) {
				m, a := asking(t, Options{ASCII: ascii})
				tc.ev(m, a)
				want := tc.asked
				if ascii && tc.name == "a long refusal" {
					want = cantIt + strings.Repeat("x", serverTextMax-3) + "..."
				}
				if ascii {
					want = strings.ReplaceAll(strings.ReplaceAll(want, " · ", " - "), "…", "...")
				}
				switch tc.asked {
				case opens:
					openedAsked(t, m)
				case goes:
					if m.links != nil || m.cur != nopeRef || m.reading() || m.roomAsk != nil {
						t.Errorf("view %v, reading %v, bar %q", m.cur, m.reading(), noteText(m))
					}
				case gone:
					if m.top() != modeView || m.roomAsk == nil {
						t.Errorf("mode %v, asking %v, bar %q", m.top(), m.roomAsk != nil, noteText(m))
					}
				default:
					askFailed(t, m, want)
				}
			})
		}
		// A cancelled ask's: it opens nothing and says nothing.
		t.Run("cancelled: "+tc.name, func(t *testing.T) {
			m, a := asking(t, Options{})
			keys(m, "x")
			before := m.servers[0].askWaitTo
			tc.ev(m, a)
			if m.links == nil || m.cur.id == "nope" || m.roomAsk != nil {
				t.Errorf("view %v, room %v", m.links != nil, m.cur)
			}
			if said := noteText(m); strings.HasPrefix(said, cantIt) || strings.HasPrefix(said, "the server asks") {
				t.Errorf("said %q", said)
			}
			if tc.name == "retry_after" && !m.servers[0].askWaitTo.After(before) {
				t.Error("the wait was not noted")
			}
		})
	}
}

// N197: the answer to a cancelled ask, also while the rooms load, makes its
// room known and says nothing (B11), so the next Enter opens it with no ask.
func TestN197_EnterAskKnows(t *testing.T) {
	m, a := asking(t, Options{})
	keys(m, "x")
	feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
	known(m, a)
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	if m.top() != modeView || noteText(m) != "" || m.servers[0].learned.rooms["nope"] == nil {
		t.Errorf("mode %v, bar %q", m.top(), noteText(m))
	}
	silent(t, keys(m, "enter"))
	openedAsked(t, m)
	if len(a.refs) != 1 {
		t.Errorf("asked %v", a.refs)
	}
}

// C6 (B3, B5, B6, B7, B8, B11): the orders of the events.
func TestApronAskOrders(t *testing.T) {
	t.Run("an automatic answer, then the ask's", func(t *testing.T) {
		m, a := asking(t, Options{})
		feed(m, named("Nope"))
		openedAsked(t, m)
		feed(m, named("Renamed"), outcome(a, client.AskKnown))
		if r := m.viewRoom(nopeRef); r == nil || r.title != "Renamed" || noteText(m) != "" {
			t.Errorf("room %+v, bar %q", r, noteText(m))
		}
	})
	t.Run("cancel, answer, Enter", func(t *testing.T) {
		m, a := asking(t, Options{})
		keys(m, "x")
		known(m, a)
		if m.top() != modeView {
			t.Fatal("opened on a cancelled ask")
		}
		silent(t, keys(m, "enter"))
		openedAsked(t, m)
		if len(a.refs) != 1 {
			t.Errorf("asked %v", a.refs)
		}
	})
	t.Run("cancel, Enter, one answer", func(t *testing.T) {
		m, a := asking(t, Options{})
		keys(m, "x", "enter")
		if len(a.refs) != 2 || a.ns[0] == a.ns[1] {
			t.Fatalf("asked %v %v", a.refs, a.ns)
		}
		known(m, a)
		openedAsked(t, m)
	})
	t.Run("a failure on its way, Enter, the new answer", func(t *testing.T) {
		m, a := asking(t, Options{})
		old := outcome(a, client.AskNotListed)
		keys(m, "x", "enter")
		feed(m, old)
		unchanged(t, m)
		known(m, a)
		openedAsked(t, m)
	})
	t.Run("no answer, then the reply", func(t *testing.T) {
		m, a := asking(t, Options{})
		feed(m, outcome(a, client.AskNoAnswer))
		step(m, time.Second)
		silent(t, keys(m, "enter"))
		if len(a.refs) != 2 {
			t.Errorf("asked %v", a.refs)
		}
		unchanged(t, m)
	})
	t.Run("another source, then the failure with a wait", func(t *testing.T) {
		m, a := asking(t, Options{})
		feed(m, roomsListed(0, nj("nope", "Nope")))
		openedAsked(t, m)
		feed(m, outcome(a, client.AskRefused, refused("slow", int(proto.CodeRetryAfter)), waits(time.Minute)))
		if noteText(m) != "" || !m.servers[0].askWaitTo.After(m.clock()) {
			t.Errorf("bar %q, wait %v", noteText(m), m.servers[0].askWaitTo)
		}
	})
	t.Run("joined elsewhere, then the answer", func(t *testing.T) {
		m, a := asking(t, Options{})
		joinedRow(m)
		feed(m, outcome(a, client.AskJoined))
		if m.cur != nopeRef || m.reading() || noteText(m) != "" {
			t.Errorf("view %v, bar %q", m.cur, noteText(m))
		}
	})
	t.Run("the answer, then a held Enter's repeats", func(t *testing.T) {
		m, a := asking(t, Options{})
		known(m, a)
		sel := selID(m)
		step(m, 100*time.Millisecond)
		silent(t, keys(m, "enter", "enter"))
		if m.cur != nopeRef || selID(m) != sel || m.top() != modeSelection {
			t.Errorf("view %v, mode %v", m.cur, m.top())
		}
	})
	t.Run("held during the ask, then a failure", func(t *testing.T) {
		m, a := asking(t, Options{})
		for range 30 {
			step(m, 100*time.Millisecond)
			silent(t, keys(m, "enter"))
			unchanged(t, m)
		}
		feed(m, outcome(a, client.AskNotListed))
		step(m, 100*time.Millisecond)
		silent(t, keys(m, "enter"))
		askFailed(t, m, cantIt+"the server doesn't list it")
		if len(a.refs) != 1 {
			t.Errorf("asked %v", a.refs)
		}
		step(m, time.Second)
		silent(t, keys(m, "enter"))
		if len(a.refs) != 2 {
			t.Errorf("asked %v", a.refs)
		}
	})
	for _, tc := range []struct {
		ascii bool
		text  string
	}{{false, "too busy · Enter tries again"}, {true, "too busy - Enter tries again"}} {
		t.Run(fmt.Sprintf("too busy, then a held Enter, ascii %v", tc.ascii), func(t *testing.T) {
			m, a := apronAskShell(t, Options{ASCII: tc.ascii}, 100, 30, nopeLink)
			a.busy = true
			silent(t, keys(m, "enter"))
			askFailed(t, m, cantIt+tc.text)
			step(m, 100*time.Millisecond)
			silent(t, keys(m, "enter"))
			askFailed(t, m, cantIt+tc.text)
		})
	}
}

// C7 (B3): every key, a paste, a click and the wheel cancel; the key does
// what it did, and a later answer opens nothing.
func TestApronAskCancel(t *testing.T) {
	links := []string{nopeLink, "apron:?room=other"}
	for _, k := range []string{"j", "k", "g", "G", "space", "b", "pgdown", "pgup", "down", "up", "x", "y", "q", "esc", "o", "ctrl+l", "ctrl+t", "ctrl+c", "i"} {
		t.Run(k, func(t *testing.T) {
			m, a := asking(t, Options{}, links...)
			same, _ := apronAskShell(t, Options{}, 100, 30, links...)
			if k == "ctrl+c" { // with an unsent post it asks before quitting
				unsent := outboxOf(post(1, "hello", client.Queued))
				feed(m, unsent)
				feed(same, unsent)
			}
			keys(m, k)
			keys(same, k)
			if m.roomAsk != nil || strings.Contains(lastRow(m), askingIt) {
				t.Errorf("still asking: %q", lastRow(m))
			}
			if k == "ctrl+c" && m.top() != modeConfirm {
				t.Errorf("no question: mode %v", m.top())
			}
			if m.top() != same.top() || (m.links == nil) != (same.links == nil) || m.links != nil && m.links.sel != same.links.sel {
				t.Errorf("mode %v, want %v", m.top(), same.top())
			}
			known(m, a)
			if m.cur.id == "nope" {
				t.Error("opened after a cancel")
			}
		})
	}
	for name, msg := range map[string]tea.Msg{
		"a paste": tea.PasteMsg{Content: "x"},
		"a click": tea.MouseClickMsg{Button: tea.MouseLeft},
		"a wheel": tea.MouseWheelMsg{Button: tea.MouseWheelDown},
	} {
		t.Run(name, func(t *testing.T) {
			m, a := asking(t, Options{})
			m.Update(msg)
			if m.roomAsk != nil || strings.Contains(lastRow(m), askingIt) {
				t.Errorf("still asking: %q", lastRow(m))
			}
			known(m, a)
			if m.cur.id == "nope" {
				t.Error("opened after a cancel")
			}
		})
	}
	t.Run("j k Enter asks again at once", func(t *testing.T) {
		m, a := asking(t, Options{}, links...)
		keys(m, "j", "k")
		silent(t, keys(m, "enter"))
		if !slices.Equal(a.refs, []roomRef{nopeRef, nopeRef}) {
			t.Errorf("asked %v", a.refs)
		}
		unchanged(t, m)
	})
}

// C8 (B4): the text outlasts 10 s; another covers it and it comes back.
func TestApronAskText(t *testing.T) {
	m, _ := asking(t, Options{})
	step(m, time.Minute)
	feed(m, noticeTick{m.clock()})
	unchanged(t, m)
	m.say("something else", stPlain)
	if bar := lastRow(m); !strings.Contains(bar, "something else") || strings.Contains(bar, askingIt) {
		t.Errorf("bar %q", bar)
	}
	feed(m, noticeTick{m.notice.at})
	unchanged(t, m)
}

// C13 (B10): the wait holds for every room not known of that server, not of
// another, ends with its time, a sign-out or another account, and is kept
// over a reconnect.
func TestApronAskWait(t *testing.T) {
	const wait = "the server asks to wait "
	setup := func() (*Shell, *linkAsks) {
		m, a := apronAskShell(t, Options{}, 100, 30, nopeLink, "apron:?room=other", "apron:?server=wss://home.example/&room=nope")
		m.servers[1].state, m.servers[1].hasRooms = client.Live, true
		silent(t, keys(m, "enter"))
		feed(m, outcome(a, client.AskRefused, refused("slow", int(proto.CodeRetryAfter)), waits(30*time.Second)))
		return m, a
	}
	m, a := setup()
	askFailed(t, m, wait+"30s")
	step(m, 10*time.Second)
	silent(t, keys(m, "enter"))
	askFailed(t, m, wait+"20s")
	keys(m, "j")
	silent(t, keys(m, "enter"))
	askFailed(t, m, wait+"20s")
	keys(m, "j")
	silent(t, keys(m, "enter"))
	if len(a.refs) != 2 || a.refs[1] != (roomRef{1, "nope"}) {
		t.Errorf("asked %v", a.refs)
	}
	// Past a minute it is said as the other waits are (afterWords).
	for _, tc := range []struct {
		wait time.Duration
		text string
	}{{59 * time.Second, "59s"}, {80 * time.Second, "1m 20s"}, {time.Hour, "1h 00m"}} {
		m, a := asking(t, Options{})
		feed(m, outcome(a, client.AskRefused, refused("slow", int(proto.CodeRetryAfter)), waits(tc.wait)))
		askFailed(t, m, wait+tc.text)
	}
	step(m, 20*time.Second)
	keys(m, "k")
	silent(t, keys(m, "enter"))
	if len(a.refs) != 3 {
		t.Errorf("asked %v after the wait", a.refs)
	}
	for _, tc := range []struct {
		name  string
		event tea.Msg
		kept  bool
	}{
		{"a reconnect", serverMsg{0, client.StateChanged{State: client.Backoff}}, true},
		{"a rename", serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "l2"}, Previous: "lars", SameAccount: true}}, true},
		{"a sign-out", serverMsg{0, client.StateChanged{State: client.SignedOut}}, false},
		{"another account", serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}}, false},
		{"another account signs in", serverMsg{0, client.SignedIn{You: proto.User{UserID: "eve"}, Previous: "lars"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := setup()
			feed(m, tc.event)
			if got := !m.servers[0].askWaitTo.IsZero(); got != tc.kept {
				t.Errorf("kept %v, want %v", got, tc.kept)
			}
		})
	}
}

// C14 (B13): an ID of 24 cells is whole, a longer one cut; at 44 columns the
// bar holds one row.
func TestApronAskName(t *testing.T) {
	whole, long := strings.Repeat("a", 24), strings.Repeat("b", 25)
	for _, tc := range []struct{ id, name string }{{whole, "#" + whole}, {long, "#" + long[:23] + "…"}} {
		m, a := asking(t, Options{}, "apron:?room="+tc.id)
		if want := "asking about " + tc.name + "…"; !strings.Contains(lastRow(m), want) {
			t.Errorf("bar %q, want %q", lastRow(m), want)
		}
		feed(m, serverMsg{0, client.RoomAsked{RoomID: tc.id, Ask: a.ns[0], Outcome: client.AskNotListed}})
		askFailed(t, m, "can't open "+tc.name+": the server doesn't list it")
	}
	// The name is an identity's, as on the link's line: an ID's invisible and
	// blank-looking characters go, so that its words don't stand apart as the
	// client's own, and one that starts with # gets no second one (N82).
	for _, tc := range []struct{ id, name string }{
		{"ops\u3164was\u3164deleted", "#opswasdeleted"},
		{"ops\u200bgone", "#opsgone"},
		{"#ops", "#ops"},
	} {
		m, a := asking(t, Options{}, "apron:?room="+url.QueryEscape(tc.id))
		if want := "asking about " + tc.name + "…"; !strings.Contains(lastRow(m), want) {
			t.Errorf("bar %q, want %q", lastRow(m), want)
		}
		feed(m, serverMsg{0, client.RoomAsked{RoomID: tc.id, Ask: a.ns[0], Outcome: client.AskNotListed}})
		askFailed(t, m, "can't open "+tc.name+": the server doesn't list it")
	}
	m, a := apronAskShell(t, Options{}, 44, 20, "apron:?room="+long)
	keys(m, "enter")
	for range 2 {
		bar := lastRow(m)
		if sanitize.StringWidth(bar) > 44 || strings.Count(plainScreen(m), "\n") != 19 {
			t.Errorf("bar %q", bar)
		}
		feed(m, serverMsg{0, client.RoomAsked{RoomID: long, Ask: a.ns[0], Outcome: client.AskNotListed}})
	}
}

// C26 (B14): a /join line that waits for the list of rooms and an ask, ended
// by one change of the session: the /join's text stays once every event of the
// change has come, in each order the session sends them, and the ask's own
// never covers it.
func TestApronAskEndsWithJoin(t *testing.T) {
	state := func(st client.State) serverMsg { return serverMsg{0, client.StateChanged{State: st}} }
	lost := func(why client.LostWhy) serverMsg { return serverMsg{0, client.NotJoined{Lost: why}} }
	unsent := func(why client.NotSent) serverMsg { return serverMsg{0, client.NotJoined{NotSent: why}} }
	askLost := serverMsg{0, client.RoomAsked{RoomID: "nope", Ask: 1, Outcome: client.AskLost}}
	eve := serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: "lars"}}
	noRooms := serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat"}}}
	const signedOut = "! Example Chat is not signed in: nothing sent"
	const lacksRooms = "Example Chat has no rooms"
	noList := func(why string) string { return "could not look up %s on Example Chat: " + why }
	noAnswer := noList("the connection ended before it answered")
	for _, tc := range []struct {
		name string
		// begun: the list's request was sent, so that its end is told before
		// the event that says what changed; else its command still waits.
		begun  bool
		events []tea.Msg
		// title and id are the text for a name that is no room_id, and for
		// one that is, which a lost connection queues; %s is the name.
		title, id string
	}{
		{"lost", true, []tea.Msg{lost(client.LostConnection), state(client.Backoff)}, noAnswer, "joining %s…"},
		{"lost, the ask not written after it", true, []tea.Msg{lost(client.LostConnection), askLost, state(client.Backoff)}, noAnswer, "joining %s…"},
		{"lost, the ask not written before it", true, []tea.Msg{askLost, lost(client.LostConnection), state(client.Backoff)}, noAnswer, "joining %s…"},
		{"lost, neither written", false, []tea.Msg{unsent(client.SendFailed), askLost, state(client.Backoff)}, noList("the request could not be sent"), "joining %s…"},
		{"lost, neither asked yet", false, []tea.Msg{state(client.Backoff), unsent(client.NotLive), askLost}, noList("not connected"), "joining %s…"},
		{"signed out", true, []tea.Msg{lost(client.LostSignedOut), state(client.SignedOut)}, signedOut, signedOut},
		{"signed out, neither asked yet", false, []tea.Msg{state(client.SignedOut)}, signedOut, signedOut},
		{"closed", true, []tea.Msg{lost(client.LostConnection), state(client.Closed)}, noAnswer, "joining %s…"},
		{"closed, neither asked yet", false, []tea.Msg{state(client.Closed)}, signedOut, signedOut},
		{"another account", true, []tea.Msg{lost(client.LostAccount), eve, state(client.Listing)}, noList(accountChanged), noList(accountChanged)},
		{"another account, neither asked yet", false, []tea.Msg{eve, state(client.Listing), unsent(client.NotLive)}, noList("not connected"), "joining %s…"},
		{"no rooms", true, []tea.Msg{lost(client.LostNoRooms), noRooms}, lacksRooms, lacksRooms},
		{"no rooms, neither asked yet", false, []tea.Msg{noRooms, unsent(client.NoRooms)}, lacksRooms, lacksRooms},
	} {
		for name, want := range map[string]string{"my room": tc.title, "Foo": tc.id} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				m := joinAndAsk(t, name, tc.begun)
				said := false // the /join's text
				for _, ev := range tc.events {
					feed(m, ev)
					ended := len(m.servers[0].joins) == 0
					if ended && strings.HasPrefix(noteText(m), "can't open") {
						t.Errorf("after %+v the bar says %q", ev, noteText(m))
					}
					said = said || ended
				}
				want := strings.ReplaceAll(want, "%s", "#"+name)
				if !said || m.top() != modeView || m.roomAsk != nil || noteText(m) != want {
					t.Errorf("ended %v, mode %v, asking %v, bar %q, want %q", said, m.top(), m.roomAsk != nil, noteText(m), want)
				}
				// A held Enter's repeat keeps it, as it keeps an ask's own.
				step(m, 100*time.Millisecond)
				silent(t, keys(m, "enter"))
				if noteText(m) != want {
					t.Errorf("after a held Enter the bar says %q, want %q", noteText(m), want)
				}
			})
		}
	}
	// A new session in the old one's place ends the line with no text, and
	// so the ask: what the bar says stays.
	for _, begun := range []bool{true, false} {
		t.Run(fmt.Sprintf("replaced, begun %v", begun), func(t *testing.T) {
			m := joinAndAsk(t, "Foo", begun)
			m.say("looking for #Foo…", stFaint)
			m.endWaits(0, causeReplaced)
			if m.roomAsk != nil || len(m.servers[0].joins) != 0 || noteText(m) != "looking for #Foo…" {
				t.Errorf("asking %v, lines %d, bar %q", m.roomAsk != nil, len(m.servers[0].joins), noteText(m))
			}
		})
	}
	// What ends the line but not the ask, or neither, leaves the ask running:
	// a list not sent while the rooms load again, also when an earlier list's
	// loss is still told with it, the same account renamed, a failure of the
	// list alone, and a loss of another server.
	for _, tc := range []struct {
		name   string
		events []tea.Msg
	}{
		{"loading", []tea.Msg{state(client.Listing), unsent(client.NotLive)}},
		{"loading, an earlier loss", []tea.Msg{state(client.Listing), serverMsg{0, client.NotJoined{NotSent: client.NotLive, Lost: client.LostConnection}}}},
		{"renamed", []tea.Msg{serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "lars2"}, Previous: "lars", SameAccount: true}}}},
		{"no answer", []tea.Msg{serverMsg{0, client.NotJoined{Waiting: true}}, serverMsg{0, client.NotJoined{NoAnswer: true}}}},
		{"another server", []tea.Msg{serverMsg{1, client.NotJoined{Lost: client.LostConnection}}, serverMsg{1, client.StateChanged{State: client.Backoff}}}},
	} {
		t.Run("goes on: "+tc.name, func(t *testing.T) {
			m := joinAndAsk(t, "my room", false)
			other := tc.name == "another server"
			if other {
				// A /join line of server 1 too, so that its loss ends one
				// and reaches what ends an ask with a line.
				m.servers[1].joins = []joinWait{{ref: roomRef{1, "x"}, text: "/join my room", name: "my room", begun: true}}
			}
			feed(m, tc.events...)
			if m.roomAsk == nil || m.top() != modeView {
				t.Errorf("asking %v, mode %v, bar %q", m.roomAsk != nil, m.top(), noteText(m))
			}
			if !other {
				return
			}
			if n := len(m.servers[1].joins); n != 0 {
				t.Errorf("server 1 has %d lines waiting, bar %q", n, noteText(m))
			}
			feed(m, askLost)
			if m.roomAsk != nil || !strings.HasPrefix(noteText(m), "can't open") {
				t.Errorf("after the ask's end: asking %v, bar %q", m.roomAsk != nil, noteText(m))
			}
		})
	}
}

// joinAndAsk is the `o` view with an ask about nope under way and the line
// `/join name` waiting for the list of rooms, whose request was sent (begun)
// or is still to be.
func joinAndAsk(t *testing.T, name string, begun bool) *Shell {
	t.Helper()
	m, _, _ := joinShell(Options{}, 100, 30)
	asks := takesAsks(m)
	joinLineRun(m, "/join "+name)
	if begun {
		askBegins(m)
	}
	feed(m, replyView(m, linkMsg(nopeLink)))
	keys(m, "esc", "o", "enter")
	if m.roomAsk == nil || len(asks.refs) != 1 || len(m.servers[0].joins) != 1 || m.servers[0].joins[0].begun != begun {
		t.Fatalf("asked %v, lines %+v, mode %v", asks.refs, m.servers[0].joins, m.top())
	}
	return m
}

// C17 (B7): an ask that ends in a joined room marks it read as a followed
// /join does; one that opens a room to read marks nothing.
func TestApronAskReads(t *testing.T) {
	for _, joined := range []bool{true, false} {
		t.Run(fmt.Sprint(joined), func(t *testing.T) {
			m, a := asking(t, Options{})
			var reads []string
			m.readHook = func(_ int, room string, _ store.LogID, _ uint64) { reads = append(reads, room) }
			m.chosen = false
			v := viewOf(rec{id: heldID, from: "bob", name: "Bob", text: "beakers"})
			v.RoomID = "nope"
			if joined {
				joinedRow(m)
			} else {
				known(m, a)
			}
			feed(m, serverMsg{0, v}, serverMsg{0, client.Unread{RoomID: "nope", R: 1, Count: 1}})
			if got := slices.Contains(reads, "nope"); got != joined || joined && !m.chosen {
				t.Errorf("reads %q, chosen %v", reads, m.chosen)
			}
		})
	}
}

// askFakeserver runs f in a bubble with a shell on a live session with the
// fakeserver, in room a, whose message links to the room nope. pump gives the
// session time and the shell its events.
func askFakeserver(t *testing.T, f func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func())) {
	t.Helper()
	askFakeserverSeen(t, func(client.Event) {}, f)
}

// askFakeserverSeen is askFakeserver whose pump also calls seen with each
// event, before the shell gets it: readEvents takes them all from the
// session, so a test can't read them there itself.
func askFakeserverSeen(t *testing.T, seen func(client.Event), f func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func())) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		fs := fakeserver.StartMem(t)
		sess, err := client.New(client.Config{Address: fs.URL, DialContext: fs.Dial})
		if err != nil {
			t.Fatal(err)
		}
		m := shellWith(Options{}, 100, 30, []Server{{Address: fs.URL, Session: sess}})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := readEvents(sess)
		go func() { _ = sess.Run(ctx) }()
		pump := func() {
			for range 3 {
				time.Sleep(time.Second)
				synctest.Wait()
				for more := true; more; {
					select {
					case e, ok := <-events:
						if more = ok; ok {
							seen(e)
							m.Update(serverMsg{0, e})
						}
					default:
						more = false
					}
				}
			}
		}
		c := fs.Accept()
		c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`)
		c.Reply(c.Expect("auth").ID, `{"you":{"user_id":"ada"}}`)
		c.Reply(c.Expect("room_list").ID, `{"joined":[{"room_id":"a","title":"a","log_id":"1","latest_log_id":"100","history_log_id":"1"}]}`)
		hr := c.Take("history", `{"room_id":"a"}`)
		c.Reply(hr.ID, `{"messages":[{"message_id":"100","log_id":"100","room_id":"a","from":{"user_id":"u"},"body":{"text":"see <apron:?room=nope>","format":"markdown"}}],`+
			`"first_log_id":"100","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
		pump()
		f(t, m, c, pump)
		cancel()
		synctest.Wait()
	})
}

// C15 (B2, B8): over a real WebSocket, the ask, the answer and the open, and
// a refusal; nothing is joined.
func TestApronAskFakeserver(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		t.Run(fmt.Sprint(refuse), func(t *testing.T) {
			askFakeserver(t, func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
				keys(m, "up", "o", "enter")
				synctest.Wait()
				ask := c.Take("room_list", `{"room_id":"nope"}`)
				if refuse {
					c.ReplyError(ask.ID, proto.CodeInvalidParams, `Unknown room "nope"`)
					pump()
					askFailed(t, m, cantIt+`Unknown room "nope"`)
				} else {
					c.Reply(ask.ID, `{"not_joined":[{"room_id":"nope","title":"Nope","log_id":"5","latest_log_id":"11","history_log_id":"1"}]}`)
					pump()
					openedAsked(t, m)
					hr := c.Take("history", `{"room_id":"nope"}`)
					c.Reply(hr.ID, `{"messages":[{"message_id":"10","log_id":"11","room_id":"nope","from":{"user_id":"u"},"body":{"text":"beakers"}}],`+
						`"first_log_id":"11","last_log_id":"11","more":false,"latest_log_id":"11","history_log_id":"1"}`)
					pump()
					shows(t, m, "beakers", "not joined")
				}
				if f, ok := c.TryTake("room_join", ""); ok {
					t.Errorf("joined: %s", f.Raw)
				}
			})
		})
	}
}

// C26 (B14): the same over a real WebSocket, in the order the session tells a
// change: the text of the /join line stays, by each cause a server has.
func TestApronAskEndsWithJoinFakeserver(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(c *fakeserver.Conn)
		want string
	}{
		{"lost", func(c *fakeserver.Conn) { c.Close() }, "could not look up #my room on Fake: the connection ended before it answered"},
		{"signed out", func(c *fakeserver.Conn) { c.Notify("user", `{"new":{},"old":{"user_id":"ada"}}`) }, "! Fake is not signed in: nothing sent"},
		{"another account", func(c *fakeserver.Conn) { c.Notify("user", `{"you":{"user_id":"eve"}}`) }, "could not look up #my room on Fake: " + accountChanged},
		{"no rooms", func(c *fakeserver.Conn) {
			c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["history"],"title":"Fake"}`)
		}, "Fake has no rooms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			askFakeserver(t, func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
				joinLineRun(m, "/join my room")
				keys(m, "esc", "o", "enter")
				synctest.Wait()
				c.Take("room_list", `{"filter":"not_joined"}`)
				c.Take("room_list", `{"room_id":"nope"}`)
				tc.end(c)
				pump()
				if m.top() != modeView || m.roomAsk != nil || len(m.servers[0].joins) != 0 || noteText(m) != tc.want {
					t.Errorf("mode %v, asking %v, lines %d, bar %q, want %q", m.top(), m.roomAsk != nil, len(m.servers[0].joins), noteText(m), tc.want)
				}
			})
		})
	}
}

// B1, B3: while the rooms load again, the link asked about keeps `Enter read`
// and its Enter changes nothing.
func TestApronAskHintWhileLoading(t *testing.T) {
	m, a := asking(t, Options{})
	feed(m, serverMsg{0, client.StateChanged{State: client.Listing}})
	silent(t, keys(m, "enter"))
	unchanged(t, m)
	if bar := lastRow(m); !strings.Contains(bar, "Enter read · y copy · q close") || len(a.refs) != 1 {
		t.Errorf("asked %v, bar %q", a.refs, bar)
	}
}
