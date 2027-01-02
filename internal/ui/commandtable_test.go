package ui

import (
	"slices"
	"strings"
	"testing"
)

// C1, C3 (M3.1b1 B1, B2; M3.1b2 B1, B14): each local command is found by
// its first word and reaches its row's run; a first word no row runs goes
// to the server as a command, and the draft clears.
func TestCommandTableRuns(t *testing.T) {
	for _, c := range []struct {
		word string
		act  action
	}{
		{"/read", actMarkRead}, {"/set", actSetReturn}, {"/mouse", actMouse},
		{"/reconnect", actReconnect}, {"/add-server", actAddServer},
		{"/keys", actHelp}, {"/help", actHelp}, {"/quit", actQuit},
		{"/nick", actNick}, {"/status", actStatus}, {"/mute", actMute}, {"/unmute", actMute},
		{"/join", actJoin}, {"/leave", actLeave}, {"/thread", actThread},
		{"/notify", actNotifyTest},
	} {
		r := commandRow(c.word)
		if r == nil || r.act != c.act || r.run == nil {
			t.Errorf("%s: row %+v", c.word, r)
		}
	}
	// No two rows with a run share a first word: commandRow would find
	// only the first.
	seen := map[string]action{}
	for _, r := range bindings {
		if r.run == nil {
			continue
		}
		for _, c := range r.commands {
			w, _, _ := strings.Cut(c, " ")
			if a, ok := seen[w]; ok && a != r.act {
				t.Errorf("%s: rows %v and %v", w, a, r.act)
			}
			seen[w] = r.act
		}
	}
	for _, w := range []string{"/motd", "/server", "/readx", "/"} {
		if commandRow(w) != nil {
			t.Errorf("%s has a row that runs", w)
		}
		m, s := outShell(Options{}, 100, 30)
		keys(m, typed(w)...)
		if m.compShown() {
			keys(m, "esc") // "/" lists every command: Enter would choose one (M3.1c1, B5)
		}
		keys(m, "enter")
		if !slices.Equal(s.cmdTexts(), []string{w}) || len(m.draft) != 0 || len(s.posts) != 0 {
			t.Errorf("%s: commands %q, draft %q, notice %+v", w, s.cmdTexts(), string(m.draft), m.notice)
		}
	}
}

// C4-C6 (B3, B4, B5): a local command with a line break inside is
// refused; a break or spaces at the end do not count; a first word no row
// runs keeps B2's warning.
func TestCommandLineBreakRefused(t *testing.T) {
	for _, line := range []string{
		"/read\nall", "/read all\nmore", "/set\nreturn lf", "/set return\nlf",
		"/mouse\n  off", "/reconnect\nnow", "/add-server\nchat2.example",
		"/read\n  all", "/mouse\nx\n",
		// U+2028 and U+2029 stay in a draft (cleanTyped) and Fields
		// splits on them: they break the line as \n does.
		"/read\u2028all", "/mouse\u2029off",
	} {
		m, s := outShell(Options{}, 100, 30)
		m.draft = []rune(line)
		keys(m, "enter")
		want := strings.Fields(line)[0] + " takes one line"
		if m.notice == nil || m.notice.text.String() != want || m.notice.st != stWarn {
			t.Errorf("%q: notice %+v, want %q", line, m.notice, want)
		}
		if string(m.draft) != line || len(m.historyHere()) != 0 || len(s.posts) != 0 || m.mouseOff || m.returnSet != 0 {
			t.Errorf("%q: draft %q, history %q, posts %q, mouseOff %v, return %v", line, string(m.draft), m.historyHere(), s.texts(), m.mouseOff, m.returnSet)
		}
	}
	// B4: a break or spaces at the end do not count, a no-break space
	// among them; the history saves the line without them.
	for _, line := range []string{"/mouse\n", "/mouse  \n  ", "/mouse \n\n", "/mouse\n\u00a0", "/mouse\u2028"} {
		m, _ := outShell(Options{}, 100, 30)
		m.draft = []rune(line)
		keys(m, "enter")
		if !m.mouseOff || len(m.draft) != 0 || !slices.Equal(m.historyHere(), []string{"/mouse"}) {
			t.Errorf("%q: mouseOff %v, draft %q, history %q", line, m.mouseOff, string(m.draft), m.historyHere())
		}
	}
	// B4 for each local command: a trailing break reaches its run, which
	// then answers as it does for the one line.
	for _, line := range []string{"/read\n ", "/read all\n ", "/set return lf\n ", "/reconnect\n ", "/add-server\n ", "/mouse x\n "} {
		one := strings.TrimRight(line, "\n ")
		m1, _ := outShell(Options{}, 100, 30)
		m1.draft = []rune(one)
		keys(m1, "enter")
		m2, _ := outShell(Options{}, 100, 30)
		m2.draft = []rune(line)
		keys(m2, "enter")
		n1, n2 := "", ""
		if m1.notice != nil {
			n1 = m1.notice.text.String()
		}
		if m2.notice != nil {
			n2 = m2.notice.text.String()
		}
		if n1 != n2 || strings.Contains(n2, "takes one line") || m1.returnSet != m2.returnSet || !slices.Equal(m1.historyHere(), m2.historyHere()) {
			t.Errorf("%q: notice %q, one line %q; history %q, one line %q", line, n2, n1, m2.historyHere(), m1.historyHere())
		}
	}
	// A first word no row runs goes to the server, line breaks kept
	// (M3.1b2, B4); a local /quit with a line break inside is refused.
	m, s := outShell(Options{}, 100, 30)
	m.draft = []rune("/motd\nnew\n ")
	keys(m, "enter")
	if !slices.Equal(s.cmdTexts(), []string{"/motd\nnew"}) || len(m.draft) != 0 {
		t.Errorf("/motd: commands %q, draft %q", s.cmdTexts(), string(m.draft))
	}
	m, s = outShell(Options{}, 100, 30)
	m.draft = []rune("/quit\nx")
	keys(m, "enter")
	if m.notice == nil || m.notice.text.String() != "/quit takes one line" || len(s.cmds) != 0 || string(m.draft) != "/quit\nx" {
		t.Errorf("/quit: notice %+v, draft %q", m.notice, string(m.draft))
	}
}

// Each command of a row with a run says its fallback (M3.7a1, B10): the
// table's words, and no other. That localRow and the `/` popup follow it is
// TestCompletionServerHiddenFollowsLocalRow's.
func TestCommandFallbackWalk(t *testing.T) {
	want := map[string]fallback{
		"/add-server": fallNone, "/keys": fallNone, "/mouse": fallNone, "/nick": fallNone,
		"/quit": fallNone, "/read": fallNone, "/reconnect": fallNone, "/refresh": fallNone,
		"/log": fallNone, "/prefs": fallNone, "/upload": fallNone, "/notify": fallNone, "/members": fallNone,
		"/create": fallRooms, "/create-private": fallRooms, "/invite": fallRooms, "/thread": fallRooms,
		"/join": fallRooms, "/leave": fallRooms, "/remove": fallRooms,
		"/rename": fallRooms, "/topic": fallRooms,
		"/mute": fallStatus, "/status": fallStatus, "/unmute": fallStatus,
		"/help": fallHelp, "/set": fallSet,
	}
	seen := map[string]bool{}
	for _, r := range bindings {
		if r.run == nil {
			if r.fallback != nil {
				t.Errorf("%s: a fallback with no run", r.name)
			}
			continue
		}
		words := map[string]bool{}
		for _, c := range r.commands {
			w, _, _ := strings.Cut(c, " ")
			words[w], seen[w] = true, true
			if got := r.fallback[w]; got == 0 || got != want[w] {
				t.Errorf("%s: fallback %d, want %d", w, got, want[w])
			}
		}
		for w := range r.fallback {
			if !words[w] {
				t.Errorf("%s: a fallback for %s, no command of the row", r.name, w)
			}
		}
	}
	if len(seen) != len(want) {
		t.Errorf("%d commands with a run, %d in the table", len(seen), len(want))
	}
}
