package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// Apron links in the links view (slice M3.10a3, docs/briefs/M3.10a3.md).
// linksOn's shell has #general in view on chat.example (Example Chat),
// which has #ops, its threads o1 and o2, and more; home.example (Home
// Lab) has no `rooms` capability and rooms known from messages.

// linkMsg is a message holding links to each of dests.
func linkMsg(dests ...string) rec {
	var b strings.Builder
	for _, d := range dests {
		fmt.Fprintf(&b, "[l](<%s>) ", d)
	}
	return mdRec(b.String())
}

// apronOn is the view on a message with those links.
func apronOn(t *testing.T, o Options, w, h int, dests ...string) *Shell {
	t.Helper()
	return linksOn(t, o, w, h, linkMsg(dests...))
}

// noCalls fails the test if anything is asked of a session.
func noCalls(t *testing.T, m *Shell) {
	t.Helper()
	m.joinRoom = func(int, string) (uint64, error) { t.Error("a join"); return 0, nil }
	m.send = func(int, client.Post) (uint64, error) { t.Error("a send"); return 0, nil }
	m.sendCmd = func(int, client.Command) (uint64, error) { t.Error("a command"); return 0, nil }
	m.start = func(int, *client.Session) { t.Error("a dial") }
	m.writeMember = func(int, string, string, bool) (uint64, error) { t.Error("a member write"); return 0, nil }
}

// went fails unless the view closed onto room ref in MESSAGES and nothing
// was written or opened.
func went(t *testing.T, m *Shell, cmd tea.Cmd, b *browser, ref roomRef) {
	t.Helper()
	silent(t, cmd)
	if m.links != nil || m.top() != modeSelection || m.cur != ref || m.signing {
		t.Errorf("view %v, mode %v, room %v, want %v", m.links != nil, m.top(), m.cur, ref)
	}
	if b != nil && len(b.got) != 0 {
		t.Errorf("opened %q", b.got)
	}
}

// C1 (B1).
func TestApronLinkGoes(t *testing.T) {
	for _, tc := range []struct{ name, dest, room string }{
		{"apron form, no server", "apron:?room=ops", "ops"},
		{"https form", "https://link.apron.chat/#server=wss://chat.example/&room=ops", "ops"},
		{"a thread", "apron:?room=o1", "o1"},
	} {
		for _, st := range []client.State{client.Live, client.Backoff} {
			t.Run(tc.name+" "+st.String(), func(t *testing.T) {
				b := &browser{}
				m := apronOn(t, Options{Browser: b.option()}, 100, 30, tc.dest)
				noCalls(t, m)
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				went(t, m, keys(m, "enter"), b, roomRef{0, tc.room})
			})
		}
	}
}

// C2 (B1, B5): addresses are compared as addr.Normalize gives them.
func TestApronLinkGoesToAnotherServer(t *testing.T) {
	m := apronOn(t, Options{}, 100, 30, "apron:?server=wss://home.example/&room=rm-4f2a91")
	went(t, m, keys(m, "enter"), nil, roomRef{1, "rm-4f2a91"})

	// From the other server, written otherwise.
	m = apronOn(t, Options{}, 100, 30, "apron:?server=WSS%3A%2F%2FCHAT.Example%3A443%2F&room=ops")
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})

	// A query that differs is another server.
	m = apronOn(t, Options{}, 100, 30, "apron:?server=wss://chat.example/%3Fx=1&room=ops")
	copies(t, keys(m, "enter"), "apron:?server=wss://chat.example/%3Fx=1&room=ops")
	if want := "copied; not one of your servers: /add-server chat.example?…"; noteText(m) != want || m.top() != modeView {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}

// The address shown and given to `/add-server` is the link's server's own:
// typed after the command it normalizes to it again. `/ws/` and `/ws` are
// two servers, so a last / goes only when it is the whole path (B2, B6).
func TestApronAddress(t *testing.T) {
	g := (&Shell{}).glyphs()
	for _, tc := range []struct{ addr, want string }{
		{"wss://other.example/", "other.example"},
		{"wss://other.example/ws", "other.example/ws"},
		{"wss://other.example/ws/", "other.example/ws/"},
		{"wss://other.example//", "other.example//"},
		{"wss://other.example/a://", "other.example/a://"},
		{"wss://other.example:8443/", "other.example:8443"},
		{"wss://[::1]:8443/", "[::1]:8443"},
		{"ws://other.example/", "ws://other.example"},
		{"ws://other.example/ws/", "ws://other.example/ws/"},
	} {
		got := apronAddress(tc.addr, g)
		if got != tc.want {
			t.Errorf("%s: %q, want %q", tc.addr, got, tc.want)
		}
		if n, err := addr.Normalize(got); err != nil || n != tc.addr {
			t.Errorf("%s: %q is %q, %v", tc.addr, got, n, err)
		}
	}
	for addr, want := range map[string]string{
		"wss://other.example/?k=s3cret":    "other.example?…",
		"wss://other.example/ws/?k=s3cret": "other.example/ws/?…",
	} {
		if got := apronAddress(addr, g); got != want {
			t.Errorf("%s: %q, want %q", addr, got, want)
		}
	}
}

// C3 (B1, B5).
func TestApronLinkToRoomInView(t *testing.T) {
	m := apronOn(t, Options{}, 100, 30, "apron:?room=general")
	went(t, m, keys(m, "enter"), nil, roomRef{0, "general"})
	if noteText(m) != "already in #general" || m.notice.st != stPlain {
		t.Errorf("bar %q", noteText(m))
	}
}

func TestApronLinkEndsFollows(t *testing.T) {
	for _, dest := range []string{"apron:?room=general", "apron:?room=random"} {
		for _, follow := range []string{"join", "add-server"} {
			t.Run(follow+" "+dest, func(t *testing.T) {
				m := apronOn(t, Options{}, 100, 30, dest)
				switch follow {
				case "join":
					m.jf = &joinFollow{srv: 0, room: "ops", key: 7, keyed: true, replied: true}
				case "add-server":
					m.follow, m.following, m.followDue = 1, true, true
				}
				feed(m, attendTick{}) // the view holds the move
				keys(m, "enter")
				want := roomRef{0, strings.TrimPrefix(dest, "apron:?room=")}
				feed(m, attendTick{})
				if m.cur != want || m.jf != nil || m.following {
					t.Errorf("in %v, want %v; join %v, following %v", m.cur, want, m.jf != nil, m.following)
				}
			})
		}
	}
}

func TestApronLinkKeepsItsServer(t *testing.T) {
	m := apronOn(t, Options{}, 100, 30, "apron:?room=ops")
	// The room in view goes, and a room of the other server is in view.
	delete(m.servers[0].rooms, "general")
	m.reorder()
	m.cur = roomRef{1, "rm-4f2a91"}
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
}

// apronStates sets up a row of B6's table.
var apronStates = []struct {
	name  string
	dest  string
	set   func(m *Shell)
	text  string
	short string // "" for the same text, cut
	lead  string // the heading's dim part
}{
	{"token", "apron:?room=ops&token=abc", nil,
		"an invite or sign-in link is not followed here", "not followed: an invite or sign-in link", "invite or sign-in link"},
	{"no room", "apron:?server=wss://chat.example/", nil, "that link names no room", "", "names no room"},
	{"unreadable", "apron:?room=ops&x=%zz", nil, "that link can't be read", "", "can't be read"},
	{"not listed", "apron:?server=wss://chat.example/ws&room=ops", nil,
		"not one of your servers: /add-server chat.example/ws", "not one of your servers", "chat.example/ws, not one of your servers"},
	{"not listed, ws", "apron:?server=ws://other.example/&room=ops", nil,
		"not one of your servers: /add-server ws://other.example", "not one of your servers", "ws://other.example, not one of your servers"},
	{"not listed, a last /", "apron:?server=wss://other.example/ws/&room=ops", nil,
		"not one of your servers: /add-server other.example/ws/", "not one of your servers", "other.example/ws/, not one of your servers"},
	{"signed out", "apron:?room=nope", func(m *Shell) { m.servers[0].state = client.SignedOut },
		"Example Chat is not signed in", "", "#nope"},
	{"signed out flag", "apron:?room=nope", func(m *Shell) { m.servers[0].signedOut = true },
		"Example Chat is not signed in", "", "#nope"},
	{"awaiting the server", "apron:?room=nope", stateSet(client.AwaitServer), "Example Chat is still loading its rooms", "", "#nope"},
	{"signing in", "apron:?room=nope", stateSet(client.SigningIn), "Example Chat is still loading its rooms", "", "#nope"},
	{"listing", "apron:?room=nope", stateSet(client.Listing), "Example Chat is still loading its rooms", "", "#nope"},
	{"idle", "apron:?room=nope", stateSet(client.Idle), "Example Chat is not connected", "", "#nope"},
	{"connecting", "apron:?room=nope", stateSet(client.Connecting), "Example Chat is not connected", "", "#nope"},
	{"closed", "apron:?room=nope", stateSet(client.Closed), "Example Chat is not connected", "", "#nope"},
	{"reconnecting", "apron:?room=nope", stateSet(client.Backoff), "Example Chat is not connected", "", "#nope"},
	{"no rooms", "apron:?room=nope", func(m *Shell) { m.servers[0].hasRooms = false },
		"Example Chat has no rooms", "", "#nope"},
	// A known room is opened to read when its server is live (M3.10j1, B1),
	// so its title is met on a link still copied.
	{"a known room, not connected", "apron:?room=r9&message=5", func(m *Shell) {
		feed(m, serverMsg{0, client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "r9", Title: "releases"}}}})
		m.servers[0].state = client.Backoff
	}, "Example Chat is not connected", "", "not joined · #releases, a message"},
	{"a token, a known room not joined", "apron:?room=r9&token=abc", func(m *Shell) {
		feed(m, serverMsg{0, client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "r9", Title: "releases"}}}})
	}, "an invite or sign-in link is not followed here", "not followed: an invite or sign-in link", "invite or sign-in link"},
	// A room not known is asked about when its server is live with rooms
	// (M3.10j2, B2; TestApronLinkOnlyCopied's asks).
	{"no rooms, another server", "apron:?server=wss://home.example/&room=nope", nil,
		"Home Lab has no rooms", "", "#nope in Home Lab"},
	{"no rooms, no room in view", "apron:?room=nope", func(m *Shell) { m.cur, m.servers[0].hasRooms = roomRef{}, false },
		"Example Chat has no rooms", "", "#nope"},
}

func stateSet(st client.State) func(*Shell) {
	return func(m *Shell) { m.servers[0].state = st }
}

// C4 (B2, B6): every row, at 100 and 44 columns.
func TestApronLinkOnlyCopied(t *testing.T) {
	seen := map[client.State]bool{client.Live: true, client.SignedOut: true}
	for _, st := range []client.State{client.Idle, client.Connecting, client.AwaitServer, client.SigningIn,
		client.Listing, client.Closed, client.Backoff} {
		seen[st] = true
	}
	for st := client.Idle; st <= client.Backoff; st++ {
		if !seen[st] {
			t.Errorf("no row for state %v", st)
		}
	}
	for _, tc := range apronStates {
		for _, w := range []int{100, 44} {
			t.Run(fmt.Sprintf("%s %d", tc.name, w), func(t *testing.T) {
				b := &browser{}
				m := apronOn(t, Options{Browser: b.option()}, w, 30, tc.dest)
				noCalls(t, m)
				if tc.set != nil {
					tc.set(m)
				}
				copies(t, keys(m, "enter"), tc.dest)
				if len(b.got) != 0 {
					t.Errorf("opened %q", b.got)
				}
				full := "copied; " + tc.text
				if noteText(m) != full || m.notice.st != stWarn || m.top() != modeView || m.signing {
					t.Fatalf("bar %q (mode %v), want %q", noteText(m), m.top(), full)
				}
				short := full
				if tc.short != "" {
					short = "copied; " + tc.short
					if got := m.notice.short.String(); got != short {
						t.Errorf("short %q, want %q", got, short)
					}
				}
				bar := lastRow(m)
				switch {
				case w == 100 && !strings.Contains(bar, full):
					t.Errorf("bar at 100: %q, want %q", bar, full)
				case w == 44 && sanitize.StringWidth(full) <= 30 && !strings.Contains(bar, full):
					t.Errorf("bar at 44: %q, want %q", bar, full)
				case w == 44 && !strings.Contains(bar, short[:20]):
					t.Errorf("bar at 44: %q, want the start of %q", bar, short)
				}
			})
		}
	}
}

// apronAsks are the rows of M3.10j2's first table that don't copy: what
// Enter asks and says of a room not known on a live server with rooms
// (B2, B5, B10).
var apronAsks = []struct {
	name  string
	dest  string
	set   func(m *Shell)
	asked []roomRef
	bar   string // "" for the asking notice
}{
	{"here", "apron:?room=nope", nil, []roomRef{{0, "nope"}}, ""},
	{"another server", "apron:?server=wss://home.example/&room=nope", func(m *Shell) {
		m.servers[1].state, m.servers[1].hasRooms = client.Live, true
	}, []roomRef{{1, "nope"}}, ""},
	{"no room in view", "apron:?room=nope", func(m *Shell) { m.cur = roomRef{} }, []roomRef{{0, "nope"}}, ""},
	{"a wait", "apron:?room=nope", func(m *Shell) { m.servers[0].askWaitTo = m.clock().Add(30 * time.Second) },
		nil, "the server asks to wait 30s"},
	{"a wait that is over", "apron:?room=nope", func(m *Shell) { m.servers[0].askWaitTo = m.clock() },
		[]roomRef{{0, "nope"}}, ""},
	{"an ID over 4096 bytes", "apron:?room=" + strings.Repeat("a", client.MaxRoomAskID+1), nil,
		nil, "can't open #aaaaaaaaaaaaaaaaaaaaaaa…: its ID is too long"},
	{"an ID of 4096 bytes", "apron:?room=" + strings.Repeat("a", client.MaxRoomAskID), nil,
		[]roomRef{{0, strings.Repeat("a", client.MaxRoomAskID)}}, ""},
}

func TestApronLinkOnlyCopiedAsks(t *testing.T) {
	for _, tc := range apronAsks {
		t.Run(tc.name, func(t *testing.T) {
			b := &browser{}
			m := apronOn(t, Options{Browser: b.option()}, 100, 30, tc.dest)
			noCalls(t, m)
			asked := takesAsks(m)
			if tc.set != nil {
				tc.set(m)
			}
			silent(t, keys(m, "enter"))
			if !slices.Equal(asked.rooms(), tc.asked) || len(b.got) != 0 || m.top() != modeView {
				t.Errorf("asked %v, opened %q, mode %v", asked.rooms(), b.got, m.top())
			}
			switch bar := lastRow(m); {
			case tc.bar == "" && (noteText(m) != "" || !strings.Contains(bar, "asking about #")):
				t.Errorf("bar %q, note %q", bar, noteText(m))
			case tc.bar != "" && (noteText(m) != tc.bar || m.notice.st != stWarn || !strings.Contains(bar, tc.bar)):
				t.Errorf("bar %q, want %q", bar, tc.bar)
			}
		})
	}
}

func TestApronLinkHeadings(t *testing.T) {
	for _, tc := range apronStates {
		if tc.name == "no rooms, no room in view" {
			continue // no message to open the view on
		}
		t.Run(tc.name, func(t *testing.T) {
			m, _ := copyShell(Options{}, 200, 30, linkMsg(tc.dest))
			keys(m, "up")
			if tc.set != nil {
				tc.set(m)
			}
			keys(m, "o")
			if m.links == nil {
				t.Fatalf("no view:\n%s", plainScreen(m))
			}
			plainScreen(m)
			head, _ := linkText(t, m, 0)
			if got, want := strings.Join(head, ""), "Apron link · "+tc.lead; got != want {
				t.Errorf("heading %q, want %q", got, want)
			}
		})
	}
}

// C5 (B3): a token comes before every other rule, and is in no notice.
func TestApronLinkWithToken(t *testing.T) {
	const why = "copied; an invite or sign-in link is not followed here"
	for _, dest := range []string{
		"apron:?room=ops&token=s3cret",
		"apron:?token=&room=ops",
		"apron:?room=ops&token=s3cret&token=",
		"apron:?room=ops&room=ops&tok%65n=s3cret",
		"apron:?token=s3cret",
		"apron:?server=nope&token=s3cret&x=%zz",
		"https://link.apron.chat/#server=wss://chat.example/&room=ops&token=s3cret",
	} {
		t.Run(dest, func(t *testing.T) {
			b := &browser{}
			m := apronOn(t, Options{Browser: b.option()}, 100, 30, dest)
			noCalls(t, m)
			copies(t, keys(m, "enter"), dest)
			if len(b.got) != 0 {
				t.Errorf("opened %q", b.got)
			}
			if noteText(m) != why || m.top() != modeView || strings.Contains(noteText(m)+m.notice.short.String(), "s3cret") {
				t.Errorf("bar %q, mode %v", noteText(m), m.top())
			}
			for _, sv := range m.servers {
				for _, l := range sv.log.entries {
					if strings.Contains(fmt.Sprint(l), "s3cret") {
						t.Errorf("logged %v", l)
					}
				}
			}
		})
	}
}

// N193 (B4; A.4): the forms of A.4 are followed, also with capitals in
// scheme and host; every other address on the host stays only copied.
func TestN193_OnlyTheSpecFormIsFollowed(t *testing.T) {
	for _, dest := range []string{
		"https://link.apron.chat/#room=ops",
		"https://link.apron.chat#room=ops",
		"HTTPS://Link.Apron.Chat/#room=ops",
		"apron:?room=ops",
		"APRON:?room=ops",
	} {
		b := &browser{}
		m := apronOn(t, Options{Browser: b.option()}, 100, 30, dest)
		if head, _ := linkText(t, m, 0); !strings.HasPrefix(head[0], "Apron link · #ops") {
			t.Errorf("%q: heading %q", dest, head)
		}
		went(t, m, keys(m, "enter"), b, roomRef{0, "ops"})
	}
	for _, tc := range []struct{ dest, head string }{
		{"http://link.apron.chat/#room=ops", "link.apron.chat"},
		{"https://link.apron.chat:443/#room=ops", "link.apron.chat:443"},
		{"https://u@link.apron.chat/#room=ops", "link.apron.chat [suspicious link]"},
		{"https://link.apron.chat./#room=ops", "link.apron.chat."},
		{"https://link.apron.chat/p#room=ops", "link.apron.chat"},
		{"https://link.apron.chat/?q=1#room=ops", "link.apron.chat"},
		{"https://link.apron.chat/?#room=ops", "link.apron.chat"},
		{"https://link.apron.chat/", "link.apron.chat"},
	} {
		b := &browser{}
		m := apronOn(t, Options{Browser: b.option()}, 100, 30, tc.dest)
		if head, _ := linkText(t, m, 0); strings.Join(head, "") != tc.head {
			t.Errorf("%q: heading %q, want %q", tc.dest, head, tc.head)
		}
		cmd := keys(m, "enter")
		if _, ok := payloadOf(t, cmd); !ok || m.top() != modeView || len(b.got) != 0 {
			t.Errorf("%q: copied %v, mode %v, opened %q", tc.dest, ok, m.top(), b.got)
		}
	}
}

// An address that only reads as an Apron link once its host is shown in ASCII
// (a fullwidth l, U+FF4C) is not followed, as no text-only address with a
// host of that kind was before; the ASCII one beside it is
// (fix-unopenable-url-host, F5).
func TestApronLinkChangedHostNotFollowed(t *testing.T) {
	const alike, plain = "&#27;[31mhttps://\uff4cink.apron.chat/#room=ops", "https://link.apron.chat/#room=ops"
	b := &browser{}
	m := apronOn(t, Options{Browser: b.option()}, 100, 30, alike)
	if head, _ := linkText(t, m, 0); strings.Contains(strings.Join(head, ""), "Apron link") {
		t.Errorf("heading %q", head)
	}
	if got := listed(m); !slices.Equal(got, []string{plain}) {
		t.Errorf("listed %q", got)
	}
	if _, ok := payloadOf(t, keys(m, "enter")); !ok || m.top() != modeView || len(b.got) != 0 {
		t.Errorf("copied %v, mode %v, opened %q", ok, m.top(), b.got)
	}
	for _, dests := range [][]string{{alike, plain}, {"&#27;[31m" + plain}, {alike, "&#27;[31m" + plain}} {
		m = apronOn(t, Options{Browser: b.option()}, 100, 30, dests...)
		if len(m.links.list) != 1 {
			t.Errorf("%q: %d rows", dests, len(m.links.list))
		}
		went(t, m, keys(m, "enter"), b, roomRef{0, "ops"})
	}
}

// An Apron link in running text with its scheme and host in capitals is
// followed; so is one that is the label of a link whose destination only shows
// the same, in one row (fix-unopenable-url-host, F5, F8, C15, C18).
func TestApronLinkCapitalsAndLabel(t *testing.T) {
	const plain = "https://link.apron.chat/#room=ops"
	for _, text := range []string{
		"see HTTPS://Link.Apron.Chat/#room=ops",
		"[" + plain + "](&#27;[31mhttps://\uff4cink.apron.chat/#room=ops)",
	} {
		b := &browser{}
		m := linksOn(t, Options{Browser: b.option()}, 100, 30, mdRec(text))
		if got := listed(m); !slices.Equal(got, []string{plain}) {
			t.Errorf("%q: listed %q", text, got)
		}
		went(t, m, keys(m, "enter"), b, roomRef{0, "ops"})
	}
}

// N195 (B5): which keys count, and which links can't be read; a `room`
// that is no room_id (§2.4) or holds the blank U+2800 can't either: its
// author's words, blanks between them, would be shown as a room's name. One
// without blanks is still a name.
func TestN195_UnreadableLinkIsNotFollowed(t *testing.T) {
	read := func(q string) apronKeys {
		k, ok := readApron("apron:?" + q)
		if !ok {
			t.Fatalf("%q: not read", q)
		}
		return k
	}
	for _, q := range []string{
		"room=ops&x=%zz", "room=%zz", "room=ops;x=1", "room=ops&%zz=1", "room=ops&server=",
		"room=ops&server=chat.example", "room=ops&server=https://chat.example/",
		"room=ops&server=wss://u@chat.example/", "room=ops&server=%zz",
		"room=ops&server=nope&server=wss://chat.example/",
		"room=a+b", "room=a%20b", "room=%ff", "room=%09x", "room=x%0A", "room=%C2%A0", "room=a%1Bb", "room=+", "room=a+b&room=ops",
		"room=a%E2%A0%80b", "room=%E2%A0%80", "room=a%E2%A0%80b&room=ops",
	} {
		if k := read(q); !k.bad || k.noRoom {
			t.Errorf("%q: %+v, want unreadable", q, k)
		}
	}
	k := read("room=a&room=b&server=wss://one.example/&server=wss://two.example/&message=1&message=2&state=%41&x=y")
	if k.room != "a" || k.server != "wss://one.example/" || k.message != "1" || k.bad || k.noRoom || k.token {
		t.Errorf("first values: %+v", k)
	}
	if k := read("room=ops&message=a+b%20c&&=&y"); k.message != "a b c" || k.bad {
		t.Errorf("spaces: %+v", k)
	}
	m := apronOn(t, Options{}, 100, 30, "apron:?room=ops&server=nope&server=wss://chat.example/")
	copies(t, keys(m, "enter"), "apron:?room=ops&server=nope&server=wss://chat.example/")
	if noteText(m) != "copied; that link can't be read" {
		t.Errorf("bar %q", noteText(m))
	}
	// A second `room` is not looked at, and an empty one is none (B7).
	if k := read("room=ops&room=a+b"); k.room != "ops" || k.bad {
		t.Errorf("a second room: %+v", k)
	}
	if k := read("room="); !k.noRoom || k.bad {
		t.Errorf("an empty room: %+v", k)
	}
	// Of what §2.4 allows, only U+2800 is refused: an emoji's variation
	// selector and a name without blanks are read.
	for q, room := range map[string]string{
		"room=%E2%98%82%EF%B8%8F":  "\u2602\ufe0f",
		"room=ops_on_Example_Chat": "ops_on_Example_Chat",
	} {
		if k := read(q); k.room != room || k.bad {
			t.Errorf("%q: %+v, want room %q", q, k, room)
		}
	}
	for _, says := range []string{
		"apron:?room=ops+on+Example+Chat:+/add-server+evil.example",
		"apron:?room=ops%E2%A0%80on%E2%A0%80Example%E2%A0%80Chat:%E2%A0%80/add-server%E2%A0%80evil.example",
		"apron:?room=a%E2%A0%80b",
	} {
		m = apronOn(t, Options{}, 100, 30, says)
		if head, _ := linkText(t, m, 0); strings.Join(head, "") != "Apron link · can't be read" {
			t.Errorf("%s: heading %q", says, head)
		}
		copies(t, keys(m, "enter"), says)
		if noteText(m) != "copied; that link can't be read" {
			t.Errorf("%s: bar %q", says, noteText(m))
		}
	}
}

// C8 (B3, B5): any address: no panic, the same reading from the address as
// drawn, and a token is never followed.
func FuzzReadApron(f *testing.F) {
	for _, s := range []string{
		"apron:?room=ops", "apron:?server=wss://chat.example/ws&room=é&token=",
		"https://link.apron.chat/#room=1&message=2", "https://link.apron.chat#%zz;", "apron:?tok%65n=1",
		"https://LINK.APRON.CHAT/#room=a%26token", "apron:?room=\U0001F1FA\U0001F1F8 x", "x", "",
		"apron:?server=wss://chat.example/ws/&room=r", "apron:?room=a+b",
		"apron:?room=a%E2%A0%80b",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if !utf8.ValidString(raw) {
			t.Skip()
		}
		l := sanitize.URL(raw)
		m := &Shell{}
		drawn := m.addressOf(l).String()
		k, ok := readApron(l.Text().String())
		k2, ok2 := readApron(drawn)
		if ok != ok2 || k != k2 {
			t.Fatalf("%q: %+v %v, drawn %q: %+v %v", raw, k, ok, drawn, k2, ok2)
		}
		if k.room != "" && !k.bad && (!proto.ValidOpaqueID(k.room) || strings.ContainsRune(k.room, '\u2800')) {
			t.Fatalf("%q: read with the room %q", raw, k.room)
		}
		if k.server != "" && !strings.Contains(k.server, "?") {
			a := apronAddress(k.server, m.glyphs())
			if n, err := addr.Normalize(a); err != nil || n != k.server {
				t.Fatalf("%q: server %q shown as %q, which is %q, %v", raw, k.server, a, n, err)
			}
		}
		if k.token {
			if where, _ := (&Shell{}).apronWhere(k, 0); where != apronToken {
				t.Fatalf("%q: a token link leads to %d", raw, where)
			}
		}
	})
}

// C8: the reading allocates in proportion to the pairs.
func TestApronReadWork(t *testing.T) {
	per := func(n int) float64 {
		a := "apron:?" + strings.Repeat("room=%41&", n)
		return testing.AllocsPerRun(10, func() { readApron(a) }) / float64(n)
	}
	if small, large := per(100), per(10_000); large > small*1.5+1 {
		t.Errorf("allocations per pair: %v then %v", small, large)
	}
}

// C9 (B7).
func TestApronLinkNamesNoRoom(t *testing.T) {
	m := apronOn(t, Options{}, 100, 30, "apron:?room=ops&user=ada")
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
	for _, q := range []string{"user=ada", "server=wss://chat.example/", "message=5", "room=", "room=&room=ops"} {
		m := apronOn(t, Options{}, 100, 30, "apron:?"+q)
		copies(t, keys(m, "enter"), "apron:?"+q)
		if noteText(m) != "copied; that link names no room" || m.top() != modeView {
			t.Errorf("%q: bar %q", q, noteText(m))
		}
	}
}

// apronFive are a room you are in, one with a message, a server not
// listed, an invite and an unreadable link.
var apronFive = []string{
	"apron:?room=ops", "apron:?server=wss://chat.example/&room=ops&message=1724803200042",
	"apron:?server=wss://other.example/ws&room=general", "https://link.apron.chat/#room=ops&token=abc",
	"apron:?room=ops&x=%zz",
}

// C10 (B8).
func TestApronLinkGolden(t *testing.T) {
	for _, w := range []int{100, 44} {
		for name, o := range map[string]Options{"color": {}, "nocolor": {NoColor: true}, "ascii": {ASCII: true}} {
			t.Run(fmt.Sprintf("%s%d", name, w), func(t *testing.T) {
				m := apronOn(t, o, w, 24, apronFive...)
				checkGrid(t, m, w, 24)
				golden.RequireEqual(t, screen(m))
			})
		}
	}
}

// A file's name comes after where the link leads, where there is room.
func TestApronLinkFileName(t *testing.T) {
	for w, want := range map[int]string{100: "Apron link · #ops · notes-of-the-meeting.txt", 30: "Apron link · #ops · notes-of-…"} {
		m := linksOn(t, Options{}, w, 30, embedRec("", file("notes-of-the-meeting.txt", "apron:?room=ops")))
		if head, _ := linkText(t, m, 0); strings.TrimSpace(head[0]) != want {
			t.Errorf("%d: %q, want %q", w, head, want)
		}
	}
}

// C11 (B1, B8).
func TestApronLinkHint(t *testing.T) {
	const goes, stays = "Enter go · y copy · q close", "Enter copy · q close"
	m := apronOn(t, Options{}, 100, 30, "apron:?room=ops")
	head, _ := linkText(t, m, 0)
	if bar := lastRow(m); !strings.Contains(bar, goes) {
		t.Fatalf("bar %q", bar)
	}
	// Left while the view is open, on a server not connected: a live one
	// would be asked about it (M3.10j2, B2).
	ops := m.servers[0].rooms["ops"]
	m.servers[0].state = client.Backoff
	delete(m.servers[0].rooms, "ops")
	m.reorder()
	if bar := lastRow(m); !strings.Contains(bar, stays) {
		t.Errorf("bar %q", bar)
	}
	if now, _ := linkText(t, m, 0); !slices.Equal(now, head) {
		t.Errorf("heading %q, was %q", now, head)
	}
	copies(t, keys(m, "enter"), "apron:?room=ops")
	// Joined within the second: that Enter does nothing, the next goes.
	m.servers[0].rooms["ops"], m.servers[0].state = ops, client.Live
	m.reorder()
	silent(t, keys(m, "enter"))
	if m.top() != modeView {
		t.Fatal("went on a held Enter")
	}
	step(m, time.Second)
	if bar := lastRow(m); !strings.Contains(bar, goes) {
		t.Errorf("bar %q", bar)
	}
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
}

// waitShell is a shell of paneShell's after Enter on an Apron link, and
// its clock.
type waitShell struct {
	m   *Shell
	now time.Time
}

func msgID(k int) int64 { return at(0, 8, 0) + int64(k)*60_000 }

func manyRecs(n int) []rec {
	recs := make([]rec, n)
	for i := range recs {
		recs[i] = rec{id: msgID(i), from: []string{"bob", "carol"}[i%2], text: fmt.Sprintf("message %d", i)}
	}
	return recs
}

// opsView is #ops's view with recs.
func waitOps(i int, recs ...rec) serverMsg {
	v := viewOf(recs...)
	v.RoomID = "o"
	return serverMsg{i, v}
}

// opsFailed is the room list with #ops's recovery failed.
func opsFailed() serverMsg {
	return serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "g", Title: "general"}},
		{Room: client.Room{ID: "o", Title: "ops", Tracked: true}, Failed: true},
	}}}
}

func opsList(ready bool) serverMsg {
	return serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
		{Room: client.Room{ID: "g", Title: "general"}},
		{Room: client.Room{ID: "o", Title: "ops", Tracked: true}, Ready: ready},
	}}}
}

// waitOn presses o and Enter on a link to #ops's message k, the newest
// message of #general; before are what came before the Enter.
func waitOn(t *testing.T, w, h int, link string, before ...tea.Msg) *waitShell {
	t.Helper()
	ws := &waitShell{now: paneNow}
	ws.m = paneShell(Options{}, w, h, linkMsg(link))
	ws.m.now = func() time.Time { return ws.now }
	feed(ws.m, before...)
	keys(ws.m, "up", "o", "enter")
	return ws
}

func toOps(k int) string { return fmt.Sprintf("apron:?room=o&message=%d", msgID(k)) }

func (ws *waitShell) sel() store.LogID {
	if it := ws.m.selItem(); it != nil {
		return it.key.id
	}
	return 0
}

// C12 (B9).
func TestApronLinkSelectsHeldMessage(t *testing.T) {
	recs := manyRecs(40)
	for _, tc := range []struct {
		name   string
		unread int
		k      int
	}{
		{"nothing unread", 0, 3},
		{"unread below", 30, 3},
		{"unread, the target below them", 30, 20},
		{"newest", 0, 39},
		{"newest, unread above it", 30, 39},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// #ops holds its view from before.
			ws := waitOn(t, 100, 20, toOps(tc.k), opsList(true), waitOps(0, recs...),
				serverMsg{0, client.Unread{RoomID: "o", R: store.LogID(msgID(39 - tc.unread)), Count: tc.unread}})
			m := ws.m
			if m.cur != (roomRef{0, "o"}) || ws.sel() != store.LogID(msgID(tc.k)) || noteText(m) != "" {
				t.Fatalf("in %v, selected %d, bar %q\n%s", m.cur, ws.sel(), noteText(m), plainScreen(m))
			}
			if !strings.Contains(plainScreen(m), fmt.Sprintf("message %d", tc.k)) {
				t.Errorf("not in view:\n%s", plainScreen(m))
			}
			if tc.unread > 0 && tc.k < 10 && readOf(m, "o").r != store.LogID(msgID(39-tc.unread)) {
				t.Errorf("read to %d", readOf(m, "o").r)
			}
			// The newest drawn, the whole room is read, as in any room.
			if tc.k == 39 && readOf(m, "o").r != store.LogID(msgID(39)) {
				t.Errorf("read to %d, want the newest", readOf(m, "o").r)
			}
			// What the room held when it was entered is no news.
			if strings.Contains(plainScreen(m), "newer message") {
				t.Errorf("a newer row:\n%s", plainScreen(m))
			}
		})
	}
}

// C12: in the room already in view.
func TestApronLinkSelectsInRoomInView(t *testing.T) {
	recs := manyRecs(40)
	ws := &waitShell{now: paneNow}
	ws.m = paneShell(Options{}, 100, 20, append(recs, linkMsg(fmt.Sprintf("apron:?room=g&message=%d", msgID(3))))...)
	m := ws.m
	keys(m, "up", "o", "enter")
	if ws.sel() != store.LogID(msgID(3)) || noteText(m) != "" || !strings.Contains(plainScreen(m), "message 3") {
		t.Errorf("selected %d, bar %q\n%s", ws.sel(), noteText(m), plainScreen(m))
	}
}

// Messages that came below a pane scrolled up were never on screen: a link
// to an older message of that room keeps them counted.
func TestApronLinkKeepsNewerRow(t *testing.T) {
	recs := manyRecs(43)
	recs[10] = linkMsg(fmt.Sprintf("apron:?room=g&message=%d", msgID(3)))
	recs[10].id = msgID(10)
	m := paneShell(Options{}, 100, 20, recs[:40]...)
	keys(m, "up")
	for m.selItem().key.id != store.LogID(msgID(10)) {
		keys(m, "k")
	}
	feed(m, serverMsg{0, viewOf(recs...)})
	const row = "3 newer messages"
	if !strings.Contains(plainScreen(m), row) {
		t.Fatalf("no newer row:\n%s", plainScreen(m))
	}
	keys(m, "o", "enter")
	if it := m.selItem(); it == nil || it.key.id != store.LogID(msgID(3)) {
		t.Errorf("selected %+v", it)
	}
	if !strings.Contains(plainScreen(m), row) {
		t.Errorf("the newer row went:\n%s", plainScreen(m))
	}
}

// C15 (B10).
func TestApronLinkNoSuchMessageID(t *testing.T) {
	for _, id := range []string{"abc", "0", "9007199254740992"} {
		ws := waitOn(t, 100, 20, "apron:?room=o&message="+id, opsList(true))
		if ws.m.cur.id != "o" || noteText(ws.m) != notLoaded || ws.m.notice.st != stWarn || ws.m.msgWait != nil {
			t.Errorf("%s: in %v, bar %q, waiting %v", id, ws.m.cur, noteText(ws.m), ws.m.msgWait != nil)
		}
	}
}

// waitStates are the two waiting states of the brief's table: nothing
// said, and not loaded said. Each is #ops in view, lacking message 5.
func waitStates(t *testing.T) map[string]func() *waitShell {
	recs := manyRecs(5)
	return map[string]func() *waitShell{
		"nothing said": func() *waitShell {
			// Not caught up: its view came, but it is not ready.
			ws := waitOn(t, 100, 20, toOps(5), opsList(false))
			feed(ws.m, waitOps(0, recs...))
			if ws.m.msgWait == nil || noteText(ws.m) != "" {
				t.Fatalf("waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
			}
			return ws
		},
		"said": func() *waitShell {
			ws := waitOn(t, 100, 20, toOps(5), opsList(false))
			feed(ws.m, waitOps(0, recs...), opsList(true))
			if ws.m.msgWait == nil || noteText(ws.m) != notLoaded {
				t.Fatalf("waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
			}
			return ws
		},
	}
}

// C14 (B10, B11): each state against each input.
func TestApronLinkWaitTable(t *testing.T) {
	with := waitOps(0, manyRecs(9)...)
	without := waitOps(0, manyRecs(5)...)
	for name, state := range waitStates(t) {
		said := name == "said"
		bar := map[bool]string{true: notLoaded}[said]
		check := func(t *testing.T, ws *waitShell, waiting bool, note string) {
			t.Helper()
			if got := ws.m.msgWait != nil; got != waiting || noteText(ws.m) != note {
				t.Errorf("waiting %v, bar %q; want %v, %q", got, noteText(ws.m), waiting, note)
			}
		}
		selects := func(t *testing.T, ws *waitShell) {
			t.Helper()
			feed(ws.m, with)
			if ws.sel() != store.LogID(msgID(5)) {
				t.Errorf("selected %d", ws.sel())
			}
		}
		t.Run(name+"/a view with the message", func(t *testing.T) {
			ws := state()
			selects(t, ws)
			check(t, ws, false, "")
			was := ws.sel()
			keys(ws.m, "k")
			feed(ws.m, with) // the same view twice changes nothing
			if ws.sel() == was {
				t.Errorf("selected again")
			}
		})
		t.Run(name+"/a view without it", func(t *testing.T) {
			ws := state()
			ws.m.notice = nil
			feed(ws.m, without, opsList(true))
			if said {
				check(t, ws, true, "") // not said again
			} else {
				check(t, ws, true, notLoaded)
			}
		})
		t.Run(name+"/the room list says failed", func(t *testing.T) {
			ws := state()
			ws.m.notice = nil
			feed(ws.m, opsFailed())
			if said {
				check(t, ws, true, "") // not said again
			} else {
				check(t, ws, true, notLoaded)
			}
			selects(t, ws)
		})
		t.Run(name+"/the server is down, then live", func(t *testing.T) {
			ws := state()
			feed(ws.m, serverMsg{0, client.StateChanged{State: client.Backoff}})
			check(t, ws, true, notLoaded)
			ws.m.notice = nil
			feed(ws.m, serverMsg{0, client.StateChanged{State: client.Live}})
			check(t, ws, true, "")
			selects(t, ws)
		})
		t.Run(name+"/a relist on a live connection", func(t *testing.T) {
			ws := state()
			feed(ws.m, serverMsg{0, client.StateChanged{State: client.Listing}})
			check(t, ws, true, bar)
		})
		// A sign-out takes the server's rooms with it; the room kept is
		// another account's, below, and one before its RoomList came.
		t.Run(name+"/signed out, the room gone", func(t *testing.T) {
			ws := state()
			feed(ws.m, serverMsg{0, client.RoomList{}}, serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if ws.m.msgWait != nil || noteText(ws.m) == notLoaded {
				t.Errorf("waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
			}
		})
		t.Run(name+"/signed out, the room kept", func(t *testing.T) {
			ws := state()
			// Without the session's RoomList (feed), which drops them.
			ws.m.Update(serverMsg{0, client.StateChanged{State: client.SignedOut}})
			if ws.m.roomOf(roomRef{0, "o"}) == nil {
				t.Fatal("the room went")
			}
			check(t, ws, true, notLoaded)
		})
		t.Run(name+"/another account, the room kept", func(t *testing.T) {
			ws := state()
			feed(ws.m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}}})
			check(t, ws, true, bar)
		})
		t.Run(name+"/room left", func(t *testing.T) {
			ws := state()
			feed(ws.m, serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{{Room: client.Room{ID: "g", Title: "general"}}}}})
			if ws.m.msgWait != nil || noteText(ws.m) == notLoaded {
				t.Errorf("waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
			}
		})
		for input, msg := range map[string]tea.Msg{
			"a key": key("k"), "a paste": tea.PasteMsg{Content: "x"},
			"a click": tea.MouseClickMsg{X: 50, Y: 1, Button: tea.MouseLeft},
			"a wheel": tea.MouseWheelMsg{X: 50, Y: 1, Button: tea.MouseWheelUp},
		} {
			t.Run(name+"/"+input, func(t *testing.T) {
				ws := state()
				feed(ws.m, msg)
				if ws.m.msgWait != nil || noteText(ws.m) == notLoaded {
					t.Errorf("waiting %v, bar %q", ws.m.msgWait != nil, noteText(ws.m))
				}
				was := ws.sel()
				feed(ws.m, with)
				if ws.sel() == store.LogID(msgID(5)) && was != store.LogID(msgID(5)) {
					t.Errorf("selected after %s", input)
				}
			})
		}
		t.Run(name+"/held Enter and the \\n of \\r\\n", func(t *testing.T) {
			ws := state()
			ws.now = ws.now.Add(100 * time.Millisecond)
			keys(ws.m, "enter")
			keys(ws.m, "ctrl+j")
			check(t, ws, true, bar)
		})
		t.Run(name+"/a resize and a focus change", func(t *testing.T) {
			ws := state()
			feed(ws.m, tea.WindowSizeMsg{Width: 80, Height: 18}, tea.BlurMsg{}, tea.FocusMsg{})
			check(t, ws, true, bar)
		})
		t.Run(name+"/too small, then larger", func(t *testing.T) {
			ws := state()
			ws.m.notice = nil
			feed(ws.m, tea.WindowSizeMsg{Width: 10, Height: 3}, with)
			check(t, ws, true, "")
			feed(ws.m, tea.WindowSizeMsg{Width: 100, Height: 20})
			if ws.sel() != store.LogID(msgID(5)) || ws.m.msgWait != nil {
				t.Errorf("selected %d, waiting %v", ws.sel(), ws.m.msgWait != nil)
			}
		})
		t.Run(name+"/too small, nothing said", func(t *testing.T) {
			ws := state()
			ws.m.notice = nil
			feed(ws.m, tea.WindowSizeMsg{Width: 10, Height: 3}, opsList(true), serverMsg{0, client.StateChanged{State: client.Backoff}})
			check(t, ws, true, "")
		})
		t.Run(name+"/another notice", func(t *testing.T) {
			ws := state()
			ws.m.say("something else", stPlain)
			feed(ws.m, without, opsList(true))
			if ws.m.msgWait == nil {
				t.Fatal("the wait ended")
			}
			// Unsaid yet, the text replaces the notice; said, it stays.
			want := notLoaded
			if said {
				want = "something else"
			}
			if noteText(ws.m) != want {
				t.Errorf("bar %q, want %q", noteText(ws.m), want)
			}
			ws.m.say("something else", stPlain)
			selects(t, ws)
			check(t, ws, false, "something else")
		})
		t.Run(name+"/the text's 10 s end", func(t *testing.T) {
			ws := state()
			if said {
				feed(ws.m, noticeTick{ws.m.notice.at})
			}
			ws.now = ws.now.Add(time.Minute)
			feed(ws.m, without)
			check(t, ws, true, "")
			selects(t, ws)
		})
	}
}

// C14: the orders of events after Enter.
func TestApronLinkWaitOrders(t *testing.T) {
	with := waitOps(0, manyRecs(9)...)
	t.Run("the first view has it", func(t *testing.T) {
		ws := waitOn(t, 100, 20, toOps(5), opsList(false))
		feed(ws.m, with)
		if ws.sel() != store.LogID(msgID(5)) || noteText(ws.m) != "" {
			t.Errorf("selected %d, bar %q", ws.sel(), noteText(ws.m))
		}
	})
	t.Run("a thread not opened before", func(t *testing.T) {
		list := func(tracked, ready bool) serverMsg {
			return serverMsg{0, client.RoomList{Listed: true, Rooms: []client.RoomRow{
				{Room: client.Room{ID: "g", Title: "general"}},
				{Room: client.Room{ID: "o", Title: "ops", Tracked: tracked}, Ready: ready},
			}}}
		}
		ws := waitOn(t, 100, 20, toOps(5), list(false, false))
		feed(ws.m, list(true, false), waitOps(0), list(true, true), with)
		if ws.sel() != store.LogID(msgID(5)) || noteText(ws.m) != "" {
			t.Errorf("selected %d, bar %q", ws.sel(), noteText(ws.m))
		}
	})
	t.Run("never", func(t *testing.T) {
		ws := waitOn(t, 100, 20, toOps(5), opsList(false))
		feed(ws.m, waitOps(0, manyRecs(5)...), opsList(true))
		if noteText(ws.m) != notLoaded {
			t.Errorf("bar %q", noteText(ws.m))
		}
		ws.m.notice = nil
		feed(ws.m, waitOps(0, manyRecs(5)...), opsList(true))
		if noteText(ws.m) != "" {
			t.Errorf("said twice: %q", noteText(ws.m))
		}
	})
	t.Run("in view and caught up", func(t *testing.T) {
		m := paneShell(Options{}, 100, 20, linkMsg(fmt.Sprintf("apron:?room=g&message=%d", msgID(5))))
		keys(m, "up", "o", "enter")
		if noteText(m) != notLoaded {
			t.Errorf("bar %q", noteText(m))
		}
	})
	t.Run("after the user's key", func(t *testing.T) {
		ws := waitOn(t, 100, 20, toOps(5), opsList(false))
		keys(ws.m, "k")
		feed(ws.m, with)
		if ws.sel() == store.LogID(msgID(5)) {
			t.Error("selected")
		}
	})
	t.Run("Enter, another key, Enter", func(t *testing.T) {
		ws := waitOn(t, 100, 20, toOps(5), opsList(false))
		keys(ws.m, "k", "enter")
		if !ws.m.goEnter.IsZero() {
			t.Error("the hold did not end")
		}
	})
}

// C13 (B9, B10): over a real WebSocket, a thread not opened before.
func TestApronLinkThreadFakeserver(t *testing.T) {
	for _, tc := range []struct {
		name, message, bar string
		sel                store.LogID
	}{
		// Neither the first unread message nor the newest, which a switch
		// selects by itself.
		{"there", "10", "", 10},
		{"not in the history", "8", notLoaded, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
				said := 0
				pump := func() {
					for range 3 {
						time.Sleep(time.Second)
						synctest.Wait()
						for more := true; more; {
							select {
							case e := <-events:
								before := m.notice
								m.Update(serverMsg{0, e})
								if m.notice != before && noteText(m) == notLoaded {
									said++
								}
							default:
								more = false
							}
						}
					}
				}
				c := fs.Accept()
				c.SendServer(`{"apron":11,"auth":["guest"],"capabilities":["rooms","history"],"title":"Fake"}`)
				a := c.Expect("auth")
				c.Reply(a.ID, `{"you":{"user_id":"ada"}}`)
				rl := c.Expect("room_list")
				c.Reply(rl.ID, `{"joined":[{"room_id":"a","title":"a","log_id":"1","latest_log_id":"100","history_log_id":"1"},`+
					`{"room_id":"t","log_id":"5","title":"t","parent_room_id":"a","latest_log_id":"11","history_log_id":"1"}]}`)
				link := `[l](<apron:?room=t&message=` + tc.message + `>)`
				hr := c.Take("history", `{"room_id":"a"}`)
				c.Reply(hr.ID, `{"messages":[{"message_id":"100","log_id":"100","room_id":"a","from":{"user_id":"u"},"body":{"text":"`+link+
					`","format":"markdown"}}],"first_log_id":"100","last_log_id":"100","more":false,"latest_log_id":"100","history_log_id":"1"}`)
				pump()
				keys(m, "up", "o", "enter")
				if m.cur.id != "t" {
					t.Fatalf("in %v:\n%s", m.cur, plainScreen(m))
				}
				synctest.Wait()
				hr = c.Take("history", `{"room_id":"t"}`)
				c.Reply(hr.ID, `{"messages":[{"message_id":"9","log_id":"9","room_id":"t","from":{"user_id":"u"},"body":{"text":"the first unread"}},`+
					`{"message_id":"10","log_id":"10","room_id":"t","from":{"user_id":"u"},"body":{"text":"the target"}},`+
					`{"message_id":"11","log_id":"11","room_id":"t","from":{"user_id":"u"},"body":{"text":"the newest"}}],`+
					`"first_log_id":"9","last_log_id":"11","more":false,"latest_log_id":"11","history_log_id":"1"}`)
				pump()
				if noteText(m) != tc.bar {
					t.Errorf("bar %q, want %q", noteText(m), tc.bar)
				}
				it := m.selItem()
				if it == nil || tc.sel != 0 && it.key.id != tc.sel || tc.sel == 0 && it.key.id == 10 {
					t.Errorf("selected %+v:\n%s", it, plainScreen(m))
				}
				if tc.bar != "" && said != 1 {
					t.Errorf("said %d times", said)
				}
			})
		})
	}
}

// C16 (B11, B12).
func TestApronLinkHeldEnter(t *testing.T) {
	long := strings.Repeat("folded\n", 40)
	for _, tc := range []struct{ name, room string }{{"another room", "o"}, {"the room in view", "g"}} {
		t.Run(tc.name, func(t *testing.T) {
			now := paneNow
			fresh := func() *Shell {
				now = paneNow
				dest := "apron:?room=" + tc.room
				link := linkMsg(dest)
				if tc.room == "g" {
					// The link's own message is the folded one.
					link.text += "\n" + long
				}
				m := paneShell(Options{}, 100, 20, link)
				m.now = func() time.Time { return now }
				feed(m, opsList(true), waitOps(0, rec{id: at(4, 14, 31), from: "bob", text: long}))
				keys(m, "up", "o")
				return m
			}
			folded := func(m *Shell) bool { return !m.foldBack.ok && strings.Contains(plainScreen(m), "more lines") }
			m := fresh()
			asks := 0
			m.loadPage = func(int, loadAsk) { asks++ }
			for range 5 {
				now = now.Add(100 * time.Millisecond)
				keys(m, "enter")
				keys(m, "ctrl+j") // the \n of \r\n
			}
			if m.cur.id != tc.room || m.top() != modeSelection || !folded(m) || asks != 0 {
				t.Fatalf("in %v, mode %v, folded %v:\n%s", m.cur, m.top(), folded(m), plainScreen(m))
			}
			// The \n of \r\n keeps the bar's text.
			m.say("kept", stPlain)
			keys(m, "enter")
			keys(m, "ctrl+j")
			if noteText(m) != "kept" || !folded(m) {
				t.Errorf("bar %q, folded %v", noteText(m), folded(m))
			}
			now = now.Add(time.Second)
			keys(m, "enter", "enter") // M4.1e2: the menu, then Unfold
			if folded(m) {
				t.Errorf("an Enter a second later:\n%s", plainScreen(m))
			}
			m = fresh()
			keys(m, "enter", "k", "j", "enter", "enter")
			if folded(m) {
				t.Errorf("an Enter after k and j:\n%s", plainScreen(m))
			}
		})
	}
}

// C17 (S-L9, B6, B8).
func TestApronLinkHostile(t *testing.T) {
	enc := func(h string) string {
		var b strings.Builder
		for i := range len(h) {
			fmt.Fprintf(&b, "%%%02X", h[i])
		}
		return b.String()
	}
	// hostile.All is no room_id, so its link can't be read (N195). This one
	// §2.4 allows, and its name is drawn.
	const validID = hostile.Bidi + "\u200b\u200d\u2060\ufeff"
	if !proto.ValidOpaqueID(validID+"QQ") || proto.ValidOpaqueID(hostile.All+"QQ") {
		t.Fatal("the room cases are not the two they name")
	}
	const validRoom = "room, a valid ID"
	const validElsewhere = "room, a valid ID, another server"
	valid := func(h string) string {
		if h == hostile.All {
			return validID
		}
		return h
	}
	cases := []struct {
		name string
		dest func(h string) string
	}{
		{"room", func(h string) string { return "apron:?room=" + enc(h) + "QQ" }},
		{validRoom, func(h string) string { return "apron:?room=" + enc(valid(h)) + "QQ" }},
		{validElsewhere, func(h string) string {
			return "apron:?server=wss://home.example/&room=" + enc(valid(h)) + "QQ"
		}},
		{"server", func(h string) string { return "apron:?server=wss://x.example/" + enc(h) + "QQ&room=r" }},
		{"message", func(h string) string { return "apron:?room=ops&message=" + enc(h) + "QQ" }},
		{"titles", func(string) string { return "apron:?room=nope" }},
		{"sidebar title", func(string) string { return "apron:?room=ops" }},
		{"other server", func(string) string { return "apron:?server=wss://home.example/&room=nope" }},
	}
	for _, tc := range cases {
		for _, w := range []int{100, 30} {
			t.Run(fmt.Sprintf("%s %d", tc.name, w), func(t *testing.T) {
				// The view and the Enters, with h in every place: each
				// screen is given to see.
				opened := 0
				run := func(h string, see func(m *Shell)) {
					m := apronOn(t, Options{}, w, 30, tc.dest(h))
					takesAsks(m)
					takesReads(m)
					m.servers[0].title = h + "QQ"
					m.servers[1].title = h + "QQ"
					feed(m, serverMsg{0, client.NotJoined{Rooms: []client.NotJoinedRoom{{ID: "nope", Title: h + "QQ nj"}}}})
					m.servers[0].rooms["ops"].title = h + "QQ"
					if tc.name == validElsewhere {
						m.servers[1].state, m.servers[1].hasRooms = client.Live, true
					}
					keys(m, "q", "o")
					see(m)
					keys(m, "enter")
					see(m)
					if a := m.roomAsk; a != nil { // the ask's failure (M3.10j2, B8)
						feed(m, serverMsg{a.ref.srv, client.RoomAsked{RoomID: a.ref.id, Ask: a.n,
							Outcome: client.AskRefused, Err: &proto.Error{Code: -32001, Message: h + "QQ why"}}})
						see(m)
					}
					for _, st := range []client.State{client.SignedOut, client.Listing, client.Backoff, client.Live} {
						if m.links == nil {
							break
						}
						step(m, time.Minute)
						m.servers[0].state = st
						keys(m, "enter")
						see(m)
					}
					if a := m.roomAsk; a != nil { // and the open (M3.10j2, B2)
						feed(m, serverMsg{a.ref.srv, client.RoomsNamed{Teach: true, Rooms: []client.NamedRoom{{ID: a.ref.id, Title: h + "QQopen"}}}})
						if m.links != nil {
							t.Error("not opened")
						}
						opened++
						see(m)
						// The marker after the title: in the sidebar's row, or
						// in the header of a window too narrow for one.
						if !strings.Contains(plainScreen(m), "QQopen") {
							t.Errorf("no marker after the opened room's title:\n%s", plainScreen(m))
						}
					}
				}
				// The styles drawn from plain text in the same places.
				allowed := hostile.Styles("")
				run("p", func(m *Shell) {
					for sgr := range hostile.Styles(m.View().Content) {
						allowed[sgr] = true
					}
				})
				inBar := 0
				run(hostile.All, func(m *Shell) {
					hostile.Check(t, tc.name, m.View().Content, allowed)
					if tc.name == validRoom && m.links != nil {
						head, _ := linkText(t, m, 0)
						if got := strings.Join(head, ""); got != "Apron link · #QQ" && !strings.HasPrefix(got, "Apron link · not joined · #QQ") {
							t.Errorf("heading %q", head)
						}
					}
					if tc.name == validElsewhere && m.links != nil {
						head, _ := linkText(t, m, 0)
						if !strings.HasPrefix(strings.Join(head, ""), "Apron link · #QQ in ") {
							t.Errorf("heading %q", head)
						}
					}
					if said := noteText(m); strings.HasPrefix(said, "can't open #") {
						inBar++
						// The ID's own characters gone and its marker left, then the
						// message's (B13).
						if valid := tc.name == validRoom || tc.name == validElsewhere; valid && !strings.HasPrefix(said, "can't open #QQ: ") {
							t.Errorf("the room in the bar: %q", said)
						}
						if !strings.Contains(said, "QQ why") || w == 100 && !strings.Contains(lastRow(m), said) {
							t.Errorf("bar %q, drawn %q", said, lastRow(m))
						}
					}
					// The marker after each hostile string is drawn, in the
					// address, which is whole, or with a title.
					var joined strings.Builder
					for _, row := range strings.Split(plainScreen(m), "\n") {
						joined.WriteString(strings.TrimRight(row, " "))
					}
					// A title is cut where the row ends (M3.10g, B6): a narrow one
					// may lose its marker.
					if m.links != nil && !(tc.name == "titles" && w == 30) && !strings.Contains(joined.String(), "QQ") {
						t.Errorf("no marker:\n%s", plainScreen(m))
					}
				})
				if (tc.name == validRoom || tc.name == validElsewhere) && inBar == 0 {
					t.Error("the ask's failure was not said")
				}
				if (tc.name == validRoom || tc.name == validElsewhere) && opened != 2 { // plain and hostile
					t.Errorf("the asked room opened %d times, want 2", opened)
				}
			})
		}
	}
}

// C18 (B8): links are read once at open; a draw or a key reads none and
// looks up at most the selected one, for the hint and for the line above
// the bar (fix-links-enter-clue).
func TestApronLinkWork(t *testing.T) {
	var b strings.Builder
	n := 0
	for b.Len() < 256<<10 {
		fmt.Fprintf(&b, "https://link.apron.chat/#server=wss://chat.example/&room=r%d ", n)
		n++
	}
	m := linksOn(t, Options{}, 100, 30, rec{id: at(4, 14, 30), from: "bob", text: b.String()})
	if len(m.links.list) == 0 || m.apronReads != len(m.links.list) {
		t.Fatalf("%d links, %d reads", len(m.links.list), m.apronReads)
	}
	reads := m.apronReads
	for _, k := range []string{"j", "G", "k", "g", "space"} {
		looks := m.apronLookups
		keys(m, k)
		plainScreen(m)
		if m.apronReads != reads || m.apronLookups-looks > 2 {
			t.Fatalf("%s: %d reads, %d lookups", k, m.apronReads-reads, m.apronLookups-looks)
		}
	}
}
