package client

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode"
)

// The ext:command_list request of slice M3.1c4 (docs/briefs/M3.1c4.md).

// listServer is a server frame with ext:command_list and command (N149).
const listServer = `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command","ext:command_list"]}`

// commandLists collects the CommandList events so far.
func commandLists(h *harness) []CommandList {
	var out []CommandList
	for {
		synctest.Wait()
		select {
		case e := <-h.events:
			if cl, ok := e.(CommandList); ok {
				out = append(out, cl)
			}
		default:
			return out
		}
	}
}

// C17 (B3, B6): the request is refused with no capability, or with only
// one of the two; sent live, it gets one event with the commands in the
// server's order, or the failure.
func TestCommandListRequest(t *testing.T) {
	t.Run("answer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveWithStatus(t, listServer, false)
			commandLists(h)
			n, ok := h.s.AskCommands()
			if !ok {
				t.Fatal("not queued")
			}
			f := c.Take("ext:command_list", `{}`)
			if got := commandLists(h); len(got) != 0 {
				t.Fatalf("before the answer: %+v", got)
			}
			c.Reply(f.ID, `{"commands":[{"name":"help","description":"List"},{"name":"embed-terminal","hint":"[<title>]"},{"name":"kick","hint":3}]}`)
			got := commandLists(h)
			if len(got) != 1 || got[0].Seq != n || got[0].NotSent != Sent || got[0].Bad || got[0].Err != nil {
				t.Fatalf("events %+v", got)
			}
			want := []ServerCommand{{"help", "", "List"}, {"embed-terminal", "[<title>]", ""}, {"kick", "", ""}}
			if len(got[0].Commands) != len(want) {
				t.Fatalf("commands %+v", got[0].Commands)
			}
			for i := range want {
				if got[0].Commands[i] != want[i] {
					t.Errorf("command %d: %+v, want %+v", i, got[0].Commands[i], want[i])
				}
			}
		})
	})
	for name, server := range map[string]string{
		"neither":        statusServer,
		"no command":     `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","ext:command_list"]}`,
		"no ext command": `{"apron":11,"auth":["guest"],"capabilities":["rooms","history","command"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveWithStatus(t, server, false)
				commandLists(h)
				n, _ := h.s.AskCommands()
				got := commandLists(h)
				if len(got) != 1 || got[0].Seq != n || got[0].NotSent != NoCommandList {
					t.Fatalf("events %+v", got)
				}
				if _, ok := c.TryTake("ext:command_list", `{}`); ok {
					t.Error("a request was sent")
				}
			})
		})
	}
	t.Run("not live", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveWithStatus(t, listServer, false)
			commandLists(h)
			c.Close()
			synctest.Wait()
			n, _ := h.s.AskCommands()
			// Between connections, or while connecting: refused, never sent.
			got := commandLists(h)
			if len(got) != 1 || got[0].Seq != n || got[0].NotSent != NotLive {
				t.Fatalf("events %+v", got)
			}
		})
	})
	t.Run("error", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			_, h, c := liveWithStatus(t, listServer, false)
			commandLists(h)
			h.s.AskCommands()
			f := c.Take("ext:command_list", `{}`)
			c.ReplyError(f.ID, 5, "denied")
			got := commandLists(h)
			if len(got) != 1 || got[0].Err == nil || got[0].Err.Code != 5 || got[0].Commands != nil {
				t.Fatalf("events %+v", got)
			}
		})
	})
	t.Run("bad result", func(t *testing.T) {
		for _, res := range []string{`{}`, `{"commands":null}`, `{"commands":"x"}`, `{"commands":{}}`} {
			synctest.Test(t, func(t *testing.T) {
				_, h, c := liveWithStatus(t, listServer, false)
				commandLists(h)
				h.s.AskCommands()
				f := c.Take("ext:command_list", `{}`)
				c.Reply(f.ID, res)
				got := commandLists(h)
				if len(got) != 1 || !got[0].Bad {
					t.Fatalf("%s: events %+v", res, got)
				}
			})
		}
	})
}

// C11 (B6): no reply within 30 s ends the wait with one NoAnswer, and a
// reply after it is dropped.
func TestCommandListTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, listServer, false)
		commandLists(h)
		n, _ := h.s.AskCommands()
		f := c.Take("ext:command_list", `{}`)
		time.Sleep(CommandListTimeout - time.Second)
		if got := commandLists(h); len(got) != 0 {
			t.Fatalf("early: %+v", got)
		}
		time.Sleep(time.Second)
		got := commandLists(h)
		if len(got) != 1 || !got[0].NoAnswer || got[0].Seq != n || got[0].Commands != nil {
			t.Fatalf("events %+v", got)
		}
		c.Reply(f.ID, `{"commands":[{"name":"help"}]}`)
		if got := commandLists(h); len(got) != 0 {
			t.Errorf("a reply after 30 s is dropped: %+v", got)
		}
		// Answered in time: the timer does nothing later.
		h.s.AskCommands()
		f = c.Take("ext:command_list", `{}`)
		c.Reply(f.ID, `{"commands":[]}`)
		if got := commandLists(h); len(got) != 1 || got[0].NoAnswer {
			t.Fatalf("events %+v", got)
		}
		time.Sleep(CommandListTimeout + time.Second)
		if got := commandLists(h); len(got) != 0 {
			t.Errorf("after the answer: %+v", got)
		}
	})
}

// C12 (B6): the connection lost while the request waits sends no event
// for it; the next connection's request is answered.
func TestCommandListLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, h, c := liveWithStatus(t, listServer, false)
		commandLists(h)
		h.s.AskCommands()
		c.Take("ext:command_list", `{}`)
		c.Close()
		time.Sleep(CommandListTimeout + time.Minute)
		for _, cl := range commandLists(h) {
			t.Errorf("event after the loss: %+v", cl)
		}
	})
}

// C3, C6: the entries kept have B2's shape; a bad entry is skipped.
func TestCommandListEntries(t *testing.T) {
	got, ok := parseCommandList(jsontext.Value(`{"commands":[
		{"name":"help"},{"name":""},{"name":"a  b"},{"name":"a\tb"},{"name":" a"},{"name":"a "},
		{"name":"help","description":"second"},1,null,"x",{"name":3},{"description":"no name"},
		{"name":"server title","hint":"[<text>]"},{"name":"ki\u200bck"}]}`))
	if !ok {
		t.Fatal("not a list")
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	if want := "help|server title|ki\u200bck"; strings.Join(names, "|") != want {
		t.Errorf("names %q, want %q", names, want)
	}
	if got[0].Description != "" {
		t.Errorf("a name listed twice keeps its first entry: %+v", got[0])
	}
}

// C6: no input panics, and every name kept is words of non-space
// characters joined by single spaces, once each.
func FuzzCommandList(f *testing.F) {
	for _, s := range []string{
		`{"commands":[{"name":"help"},{"name":"kick","hint":"@user","description":"Remove","group":"admin"}]}`,
		`{"commands":[{"name":"emoji add","hint":":<name>:","uses":["body.embeds"]},{"name":"server"},{"name":"server title"}]}`,
		`{"commands":[{"name":"help"},{"name":"help"},{"name":""},{"name":"a  b"},{"name":"a\tb"},{"name":" x"},{"name":"x "}]}`,
		`{"commands":[1,null,"x",[],{},{"name":3},{"name":null},{"name":["a"]}]}`,
		`{"commands":null}`, `{"commands":{}}`, `{}`, `[]`, `null`, `"x"`, `7`,
		`{"commands":[{"name":"ki\u200bck","hint":"\u001b]52;c;eA==\u0007","description":"\u202e"}]}`,
		`{"commands":[{"name":"a\u00a0b"},{"name":"a\u2028b"},{"name":"a\u3000b"}]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		out, ok := parseCommandList(b)
		if !ok && out != nil {
			t.Fatalf("not a list but %+v", out)
		}
		seen := map[string]bool{}
		for _, c := range out {
			if seen[c.Name] {
				t.Fatalf("%q twice", c.Name)
			}
			seen[c.Name] = true
			if c.Name == "" {
				t.Fatal("empty name")
			}
			for w := range strings.SplitSeq(c.Name, " ") {
				if w == "" || strings.IndexFunc(w, unicode.IsSpace) >= 0 {
					t.Fatalf("name %q breaks the shape rules", c.Name)
				}
			}
		}
	})
}
