package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// What the shell hands the sessions of your own typing (slice M3.9b2,
// docs/briefs/M3.9b2.md). A handing is "srv:room" for a change to room's
// message draft and "srv:-" for a draft that ended.

// hookTyping records what m hands its sessions from here on, and gives
// what was handed since the last call.
func hookTyping(m *Shell) func() []string {
	var got []string
	m.setTyping = func(i int, room string) {
		if room == "" {
			room = "-"
		}
		got = append(got, fmt.Sprintf("%d:%s", i, room))
	}
	return func() []string {
		out := got
		got = nil
		return out
	}
}

func wantHanded(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: handed %q, want %q", what, got, want)
	}
}

// typingContexts are the three places a message is written: a new message,
// a reply and a thread.
func typingContexts() []struct {
	name, room string
	shell      func() (*Shell, *outbox)
} {
	return []struct {
		name, room string
		shell      func() (*Shell, *outbox)
	}{
		{"new message", "general", func() (*Shell, *outbox) { return outShell(Options{}, 100, 30) }},
		{"reply", "general", func() (*Shell, *outbox) {
			m, s := replyShell(Options{}, 100, 30)
			keys(m, "up", "r")
			return m, s
		}},
		{"thread", "o2", func() (*Shell, *outbox) {
			m, s := outShell(Options{}, 100, 30)
			goRoom(m, roomRef{0, "o2"})
			return m, s
		}},
	}
}

// C3, B1, B3, B4, B8, B9: the rows of the brief's input table that are the
// same for a new message, a reply and a thread; the others have a test
// each below.
func TestTypingSentInputs(t *testing.T) {
	for _, c := range typingContexts() {
		change, end := "0:"+c.room, "0:-"
		paste := func(m *Shell, s string) { feed(m, tea.PasteMsg{Content: s}) }
		long := strings.Repeat("x\n", 30)
		for _, tc := range []struct {
			name string
			run  func(m *Shell)
			want []string
		}{
			{"text", func(m *Shell) { keys(m, "h", "i") }, []string{change, change}},
			{"backspace", func(m *Shell) { keys(m, "h", "i", "backspace") }, []string{change, change, change}},
			{"ctrl+u to nothing", func(m *Shell) { keys(m, "h", "ctrl+u") }, []string{change, end}},
			{"ctrl+u of one line of two", func(m *Shell) { keys(m, "a", "ctrl+j", "b", "ctrl+u") },
				[]string{change, change, change, change}},
			{"line break", func(m *Shell) { keys(m, "a", "ctrl+j") }, []string{change, change}},
			{"white space only", func(m *Shell) { keys(m, "space") }, nil},
			{"cut to white space", func(m *Shell) { keys(m, "space", "a", "backspace") }, []string{change, end}},
			{"cursor keys", func(m *Shell) { keys(m, "a", "left", "right") }, []string{change}},
			{"slash then slash", func(m *Shell) { keys(m, "/", "/") }, []string{change}},
			{"slash in front", func(m *Shell) { keys(m, "a", "left", "/") }, []string{change, end}},
			{"completion", func(m *Shell) { keys(m, typed(":smil")...); keys(m, "enter") },
				[]string{change, change, change, change, change, change}},
			{"paste", func(m *Shell) { paste(m, "hi") }, []string{change}},
			{"paste of nothing", func(m *Shell) { paste(m, "\x1b") }, nil},
			{"paste that asks", func(m *Shell) { paste(m, long) }, nil},
			{"paste left out under a question", func(m *Shell) {
				paste(m, long)
				step(m, settleTime)
				paste(m, "hi")
				if m.notice == nil || m.notice.text.String() != "! a paste while asking was left out" {
					t.Errorf("notice %+v", m.notice)
				}
			}, nil},
			{"paste dropped with its room", func(m *Shell) {
				paste(m, long)
				feed(m, roomsLeave(0, c.room))
				if m.notice == nil || m.notice.text.String() != "paste dropped: its room is gone" {
					t.Errorf("notice %+v", m.notice)
				}
			}, nil},
			{"the draft's room goes", func(m *Shell) {
				keys(m, "a")
				feed(m, roomsLeave(0, c.room))
				if m.cur.id == c.room {
					t.Error("the room is still current")
				}
			}, []string{change, end}},
			{"a refused command put back", func(m *Shell) {
				cmd := client.Command{RoomID: c.room, Text: "/nick bo"}
				if m.reply != nil {
					cmd.ReplyTo = m.reply.id.String()
				}
				feed(m, doneMsg(client.CommandDone{Key: 9, Command: cmd, Err: &proto.Error{Code: proto.CodeDenied, Message: "no"}}))
				if string(m.draft) != "/nick bo" {
					t.Errorf("draft %q", string(m.draft))
				}
			}, nil},
			{"paste answered y", func(m *Shell) { paste(m, long); step(m, settleTime); keys(m, "y") }, []string{change}},
			{"paste answered n", func(m *Shell) { paste(m, long); step(m, settleTime); keys(m, "n") }, []string{change}},
			{"paste answered esc", func(m *Shell) { paste(m, long); step(m, settleTime); keys(m, "esc") }, []string{change}},
			{"paste answered enter", func(m *Shell) { paste(m, long); step(m, settleTime); keys(m, "enter") }, []string{change}},
			{"enter posts", func(m *Shell) { keys(m, "a", "enter") }, []string{change, end}},
			{"enter refused", func(m *Shell) {
				m.send = func(int, client.Post) (uint64, error) { return 0, fmt.Errorf("no") }
				keys(m, "a", "enter")
			}, []string{change}},
		} {
			t.Run(c.name+"/"+tc.name, func(t *testing.T) {
				m, _ := c.shell()
				got := hookTyping(m)
				tc.run(m)
				wantHanded(t, tc.name, got(), tc.want...)
			})
		}
	}
}

// C3, B4: a line recalled, a row put back and an edit, on their own rows.
func TestTypingSentInputsRecalledAndSetAside(t *testing.T) {
	change, end := "0:general", "0:-"
	t.Run("typed on a recalled message", func(t *testing.T) {
		m, _ := histShell(Options{})
		m.remember("good morning")
		got := hookTyping(m)
		keys(m, "ctrl+r", "enter")
		wantHanded(t, "recalled", got())
		keys(m, "!")
		wantHanded(t, "typed on it", got(), change)
	})
	t.Run("a pick in the history popup", func(t *testing.T) {
		m, _ := histShell(Options{})
		m.remember("good morning")
		got := hookTyping(m)
		keys(m, "ctrl+r", "enter")
		if string(m.draft) != "good morning" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "picked", got())
	})
	t.Run("a recalled command ends the draft", func(t *testing.T) {
		m, _ := histShell(Options{})
		m.remember("/nick x")
		got := hookTyping(m)
		keys(m, "a", "backspace", "a", "ctrl+r", "enter")
		if string(m.draft) != "/nick x" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "recalled", got(), change, end, change, end)
		keys(m, "ctrl+r", "esc")
		wantHanded(t, "the popup closed", got())
	})
	t.Run("e on an unsent row", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		feed(m, outboxOf(denied(post(1, "no", client.Sending))))
		got := hookTyping(m)
		keys(m, "up", "e")
		if string(m.draft) != "no" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "put back", got())
		keys(m, "!")
		wantHanded(t, "typed on it", got(), change)
	})
	t.Run("e on a message sets the draft aside", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		got := hookTyping(m)
		keys(m, "h", "esc", "k", "k", "e")
		if !m.editing() {
			t.Fatal("not editing")
		}
		wantHanded(t, "set aside", got(), change, end)
		keys(m, "x", "backspace")
		wantHanded(t, "in the edit", got())
		keys(m, "esc")
		wantHanded(t, "back", got())
		keys(m, "i")
		wantHanded(t, "after", got(), change)
	})
	t.Run("alt+key ends the edit and types", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		keys(m, "h", "esc", "k", "k", "e")
		got := hookTyping(m)
		keys(m, "alt+x")
		if string(m.draft) != "hx" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "alt+x", got(), change)
	})
}

// C4, B4: text that comes into the input without being written is no
// change.
func TestTypingSentNotWritten(t *testing.T) {
	t.Run("a room's kept draft", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		got := hookTyping(m)
		keys(m, "a")
		goRoom(m, roomRef{0, "random"})
		keys(m, "b")
		wantHanded(t, "another room", got(), "0:general", "0:-", "0:random")
		goRoom(m, roomRef{0, "general"})
		wantHanded(t, "back", got(), "0:-")
		goRoom(m, roomRef{0, "random"})
		wantHanded(t, "again", got(), "0:-")
		keys(m, "c")
		wantHanded(t, "typed", got(), "0:random")
	})
	t.Run("another server", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		got := hookTyping(m)
		keys(m, "a")
		goRoom(m, roomRef{1, "rm-4f2a91"})
		keys(m, "b")
		wantHanded(t, "server 1", got(), "0:general", "0:-", "1:rm-4f2a91")
	})
	t.Run("a draft that moves with the view", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		got := hookTyping(m)
		m.cur, m.draftAt = roomRef{0, ""}, roomRef{0, ""}
		m.draft, m.wrote = []rune("typed before"), true
		m.drafts = map[roomRef]draftState{{0, "random"}: {text: textOf([]rune("parked"))}}
		goRoom(m, roomRef{0, "random"})
		if string(m.draft) != "parked\ntyped before" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "moved", got())
	})
	t.Run("a thread's title ends", func(t *testing.T) {
		m, _ := replyShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command"}}}})
		got := hookTyping(m)
		keys(m, "h", "esc", "k", "t")
		if !m.titling() {
			t.Fatal("no title")
		}
		keys(m, "x")
		keys(m, "esc")
		wantHanded(t, "title", got(), "0:general", "0:-")
	})
}

// C5, B3, B8: a command, an edit, a title, a switcher or history query, a
// help filter and an address hand over nothing.
func TestTypingSentNotMessages(t *testing.T) {
	t.Run("a command", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		got := hookTyping(m)
		keys(m, typed("/nick bo")...)
		keys(m, "backspace", "ctrl+u")
		wantHanded(t, "command", got())
	})
	t.Run("a command chosen in the popup", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		got := hookTyping(m)
		keys(m, typed("/ni")...)
		keys(m, "tab", "enter")
		wantHanded(t, "command", got())
	})
	t.Run("a title", func(t *testing.T) {
		m, _ := replyShell(Options{}, 100, 30)
		feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "command"}}}})
		got := hookTyping(m)
		keys(m, "esc", "k", "t")
		if !m.titling() {
			t.Fatal("no title")
		}
		keys(m, "x", "backspace", "x")
		wantHanded(t, "title", got())
	})
	t.Run("an edit", func(t *testing.T) {
		m, _, _ := editShell(Options{}, 100, 30)
		got := hookTyping(m)
		editOnAda(m)
		keys(m, "x", "backspace", "enter")
		wantHanded(t, "edit", got())
	})
	t.Run("a switcher query, a history query, a help filter", func(t *testing.T) {
		m, _ := histShell(Options{})
		m.remember("good morning")
		got := hookTyping(m)
		keys(m, "ctrl+k", "o", "p", "esc")
		keys(m, "ctrl+r", "g", "esc")
		keys(m, "f1", "q", "esc", "esc")
		wantHanded(t, "queries", got())
	})
	t.Run("an address", func(t *testing.T) {
		m := NewShell(nil, Options{})
		feed(m, tea.WindowSizeMsg{Width: 80, Height: 20})
		got := hookTyping(m)
		keys(m, typed("chat.example")...)
		wantHanded(t, "address", got())
	})
}

// C11, B8: a mode, an overlay, a lost focus and idle leave the draft as it
// is, and so does a quit.
func TestTypingSentQuiet(t *testing.T) {
	m, _ := outShell(Options{}, 100, 30)
	got := hookTyping(m)
	keys(m, "a")
	wantHanded(t, "typed", got(), "0:general")
	keys(m, "esc", "i", "f1", "esc", "esc", "i", "ctrl+k", "esc")
	feed(m, tea.BlurMsg{}, tea.FocusMsg{}, attendTick{})
	wantHanded(t, "modes, overlays, focus", got())
	keys(m, "ctrl+c")
	wantHanded(t, "quit", got())
}

// C3, B3, B4: what an event and no key does to the input: an /add-server
// line taken out hands over nothing, and a command put back by `e` ends the
// draft.
func TestTypingSentInputsNoKey(t *testing.T) {
	t.Run("an /add-server line taken out", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		keys(m, "h", "ctrl+j")
		keys(m, typed("/add-server x")...)
		got := hookTyping(m)
		m.addDone(&addLine{at: m.cur, text: "/add-server x"}, -1, SignInOutcome{})
		feed(m, tea.WindowSizeMsg{Width: 100, Height: 30})
		if string(m.draft) != "h" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "taken out", got())
	})
	t.Run("e on a command row", func(t *testing.T) {
		m, _ := outShell(Options{}, 100, 30)
		e := denied(client.OutboxEntry{Key: 1, Method: proto.MethodCommand,
			Command: client.Command{RoomID: "general", Text: "/nick bo"}, State: client.Sending})
		feed(m, outboxOf(e))
		got := hookTyping(m)
		keys(m, "h", "esc", "e")
		if string(m.draft) != "/nick bo\nh" {
			t.Fatalf("draft %q", string(m.draft))
		}
		wantHanded(t, "put back", got(), "0:general", "0:-")
	})
}

// N192, B12: on a server without `rooms` with its own row current, a draft
// hands over nothing, though Enter posts it to the default room.
func TestN192_ServersOwnRowSendsNoTyping(t *testing.T) {
	servers := []Server{{Address: "wss://solo.example/", Session: &client.Session{}}}
	m := shellWith(Options{}, 100, 30, servers,
		serverMsg{0, client.StateChanged{State: client.Live}},
		serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Solo"}}},
		serverMsg{0, client.SignedIn{You: proto.User{UserID: "lars"}}})
	var posts []client.Post
	m.send = func(_ int, p client.Post) (uint64, error) {
		posts = append(posts, p)
		return uint64(len(posts)), nil
	}
	if m.cur != (roomRef{0, ""}) {
		t.Fatalf("current %+v, want the server's own row", m.cur)
	}
	got := hookTyping(m)
	keys(m, "h", "i")
	wantHanded(t, "written", got())
	keys(m, "ctrl+u")
	wantHanded(t, "cleared", got())
	keys(m, "h", "i", "enter")
	wantHanded(t, "posted", got())
	if len(posts) != 1 || posts[0].RoomID != "" || posts[0].Text != "hi" {
		t.Errorf("posted %+v, want hi to the default room", posts)
	}
}
