package ui

import (
	"slices"
	"testing"
)

// /log opens the server panel (slice M3.10b, docs/briefs/M3.10b.md).

// C8, C9 (B8, B9, B10; N116): /log opens the panel here, and is never sent.
func TestN116_LogIsLocal(t *testing.T) {
	for _, caps := range [][]string{{"rooms", "history", "command", "status"}, {"history"}, {"command"}, nil} {
		m, s := outShell(Options{}, 100, 30)
		srvFrame(m, 0, "Example Chat", caps...)
		keys(m, typed("/log")...)
		keys(m, "enter")
		if m.top() != modeServer || m.panelSrv != m.cur.srv || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/log"}) {
			t.Fatalf("%q: mode %v, draft %q, history %q, note %q", caps, badges(m), string(m.draft), m.historyHere(), noteText(m))
		}
		if len(s.cmds)+len(s.posts) != 0 {
			t.Errorf("%q: sent %+v", caps, s)
		}
		keys(m, "esc")
		if badges(m) != "INSERT" {
			t.Errorf("%q: after Esc %s", caps, badges(m))
		}
	}
	// The current room's server, not the first.
	m, s := outShell(Options{}, 100, 30)
	m.goTo(roomRef{1, "rm-4f2a91"})
	srvFrame(m, 1, "Home Lab", "rooms", "history", "command")
	keys(m, typed("/log")...)
	keys(m, "enter")
	if m.top() != modeServer || m.cur.srv != 1 || m.panelSrv != 1 || len(s.cmds)+len(s.posts) != 0 {
		t.Errorf("on the second server: mode %v, in %+v, panel of %d, sent %+v", badges(m), m.cur, m.panelSrv, s)
	}
	for _, line := range []string{"/log x", "/log\nx"} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(line)
		keys(m, "enter")
		if m.top() != modeInput || string(m.draft) != line || len(s.cmds)+len(s.posts) != 0 || m.notice == nil || len(m.historyHere()) != 0 {
			t.Errorf("%q: mode %v, draft %q, note %q", line, badges(m), string(m.draft), noteText(m))
		}
		if line == "/log x" && noteText(m) != "/log takes nothing after it" {
			t.Errorf("note %q", noteText(m))
		}
	}
	for _, line := range []string{"/server", "/server title x"} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(line)
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{line}) || m.top() != modeInput {
			t.Errorf("%q: commands %q, mode %s", line, s.cmdTexts(), badges(m))
		}
	}
	m, s = outShell(Options{}, 100, 30)
	m.draft = []rune("//log")
	keys(m, "enter")
	if len(s.cmds) != 0 || len(s.posts) != 1 || m.top() != modeInput {
		t.Errorf("//log: cmds %v, posts %+v", s.cmdTexts(), s.posts)
	}
}
