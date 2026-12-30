package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/laraande/apron-tui/internal/client"
)

// /refresh (slice M4.1e1, docs/briefs/M4.1e1.md).

const onlyNotJoined = "only in a room not joined"

// refreshShell is readingShell with #Lab's view and no read asked yet.
func refreshShell(t *testing.T) (*Shell, *outbox, *joinRec) {
	t.Helper()
	m, s, rec := readingShell(t, Options{}, 100, 30)
	feed(m, labView("beakers"))
	rec.reads = nil
	m.notice = nil
	return m, s, rec
}

// took reports whether line was taken: gone from the input and saved in
// its history. A refused line does neither.
func took(t *testing.T, m *Shell, line string, want bool) {
	t.Helper()
	draft, history := line, []string(nil)
	if want {
		draft, history = "", []string{line}
	}
	if string(m.draft) != draft || !slices.Equal(m.historyHere(), history) {
		t.Errorf("draft %q, history %q; taken: want %v", string(m.draft), m.historyHere(), want)
	}
}

// refreshed runs /refresh and checks its words, the reads asked and the
// line.
func refreshed(t *testing.T, m *Shell, rec *joinRec, note string, reads int, taken bool) {
	t.Helper()
	before := len(rec.reads)
	joinLineRun(m, "/refresh")
	if noteText(m) != note || len(rec.reads)-before != reads {
		t.Errorf("bar %q, %d reads; want %q, %d", noteText(m), len(rec.reads)-before, note, reads)
	}
	took(t, m, "/refresh", taken)
}

// ends feeds the end of a read and checks what the bar says.
func ends(t *testing.T, m *Shell, ev serverMsg, note string) {
	t.Helper()
	m.notice = nil
	feed(m, ev)
	if noteText(m) != note {
		t.Errorf("at the end: %q, want %q", noteText(m), note)
	}
}

// C10 (B6): /refresh asks a read of the room open to read and says so,
// then that nothing is new; a new message shows; from the room list it
// reads the room in view, whatever is under the cursor; a draft it was typed
// over is back after it.
func TestRefreshCommand(t *testing.T) {
	m, s, asked := refreshShell(t)
	newer := rec{id: at(4, 16, 0), from: "bob", name: "Bob", text: "a newer one"}
	refreshed(t, m, asked, readingAgain, 1, true)
	ends(t, m, labReading, "")
	ends(t, m, labRead, "nothing new")

	m.history = inputHistory{}
	refreshed(t, m, asked, readingAgain, 1, true)
	feed(m, labReading, labRecs("apron:?room=ops", newer), readingEv("lab", client.ReadUpToDate, func(r *client.RoomReading) { r.Newer = true }))
	if noteText(m) != "" || !strings.Contains(plainScreen(m), "a newer one") {
		t.Errorf("bar %q:\n%s", noteText(m), plainScreen(m))
	}

	// From the room list, another row under the cursor, the draft kept.
	m.draft = []rune("half a line")
	m.setPos(len(m.draft))
	keys(m, "esc", "left", "g")
	if m.cursor == labRef {
		t.Fatal("the cursor is on the room in view")
	}
	asked.reads = nil
	keys(m, "/")
	keys(m, typed("refresh")...)
	keys(m, "enter")
	if !slices.Equal(asked.reads, []roomRef{labRef}) || m.cur != labRef || noteText(m) != readingAgain || string(m.draft) != "half a line" {
		t.Errorf("reads %v, view %v, bar %q, draft %q", asked.reads, m.cur, noteText(m), string(m.draft))
	}
	if len(s.posts)+len(s.cmds) != 0 {
		t.Errorf("sent %q", s.cmdTexts())
	}
}

// followLab follows a link in #Lab to a message of it that the view lacks.
func followLab(t *testing.T, m *Shell) {
	t.Helper()
	feed(m, labRecs(labLink("999")))
	keys(m, "up", "o", "enter")
	if m.msgWait == nil {
		t.Fatalf("no wait for the message:\n%s", plainScreen(m))
	}
}

// C11 (B8, B9): every state of the brief's first table. end is the end of
// the read and says what it says.
func TestRefreshStates(t *testing.T) {
	state := func(ev ...serverMsg) func(*Shell, *joinRec) {
		return func(m *Shell, _ *joinRec) {
			for _, e := range ev {
				feed(m, e)
			}
		}
	}
	// link: a link naming a message is followed, and asks a read or finds
	// the one ev started.
	link := func(ev ...serverMsg) func(*Shell, *joinRec) {
		return func(m *Shell, rec *joinRec) {
			state(ev...)(m, rec)
			followLab(t, m)
			if !m.peek.running || !m.peek.quiet {
				t.Fatalf("no read of the link's: %+v", m.peek)
			}
			keys(m, "i")
		}
	}
	busy := func(ev ...serverMsg) func(*Shell, *joinRec) {
		return func(m *Shell, rec *joinRec) {
			state(ev...)(m, rec)
			rec.noRead = true
		}
	}
	const cantRead = "can't read #Lab: broken · /refresh tries again"
	for name, tc := range map[string]struct {
		set   func(*Shell, *joinRec)
		note  string
		reads int
		taken bool
		ev    serverMsg
		end   string
	}{
		"no read running":      {state(), readingAgain, 1, true, labRead, "nothing new"},
		"no read, then fails":  {state(), readingAgain, 1, true, labFailed, cantRead},
		"asked by /refresh":    {func(m *Shell, _ *joinRec) { refresh(m); feed(m, labReading) }, readingAgain, 0, true, labRead, "nothing new"},
		"asked by nobody":      {state(labReading), readingAgain, 0, true, labRead, "nothing new"},
		"nobody, then fails":   {state(labReading), readingAgain, 0, true, labFailed, cantRead},
		"asked by a link":      {link(), readingAgain, 0, true, labRead, ""},
		"found by a link":      {link(labReading), readingAgain, 0, true, labRead, ""},
		"the server said wait": {state(labReading, labWaits), "#Lab: the server asks to wait 5s", 0, false, labRead, ""},
		"not available":        {state(labNot), unavailableText, 0, false, labRead, ""},
		"busy":                 {busy(), busyText, 1, false, labRead, ""},
		"reconnecting":         {state(labLost), "reads again once connected", 1, true, labRead, ""},
		"reconnecting, busy":   {busy(labLost), busyText, 1, false, labRead, ""},
		"ended":                {state(serverMsg{0, client.StateChanged{State: client.Closed}}), "! Example Chat is not signed in: nothing sent", 0, false, labRead, ""},
		"signed out":           {state(serverMsg{0, client.StateChanged{State: client.SignedOut}}), onlyNotJoined, 0, false, labRead, ""},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, rec := refreshShell(t)
			tc.set(m, rec)
			m.notice = nil
			m.history = inputHistory{}
			m.draft = nil
			refreshed(t, m, rec, tc.note, tc.reads, tc.taken)
			ends(t, m, tc.ev, tc.end)
		})
	}

	// A reply open in the input stays, its text gone.
	m, _, rec := refreshShell(t)
	keys(m, "esc", "r")
	reply := m.reply
	if reply == nil {
		t.Fatal("no reply")
	}
	refreshed(t, m, rec, readingAgain, 1, true)
	if m.reply != reply {
		t.Errorf("reply %+v", m.reply)
	}
}

// C12 (B9): the menu's row on a read that nobody asked by key still says
// nothing.
func TestRefreshLeavesRSilent(t *testing.T) {
	m, _, rec := refreshShell(t)
	feed(m, labReading)
	m.notice = nil
	keys(m, "esc", "enter")
	choose(t, m, "Read the room again")
	if noteText(m) != "" || len(rec.reads) != 0 {
		t.Errorf("bar %q, reads %v", noteText(m), rec.reads)
	}
	ends(t, m, labRead, "")
}

// C13 (B7): where no room is open to read, and with a word or a line after
// it.
func TestRefreshRefused(t *testing.T) {
	for name, set := range map[string]func(m *Shell){
		"a joined room": func(*Shell) {},
		"reconnecting":  func(m *Shell) { feed(m, labLost) },
		"a server's row": func(m *Shell) {
			keys(m, "esc", "left", "g", "enter", "i")
		},
		"signed out": func(m *Shell) { feed(m, serverMsg{0, client.StateChanged{State: client.SignedOut}}) },
		"no room":    func(m *Shell) { leaveAll(m) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, rec := joinShell(Options{}, 100, 30)
			set(m)
			m.draft = nil
			refreshed(t, m, rec, onlyNotJoined, 0, false)
			if m.notice.st != stWarn {
				t.Error("not in the warning color")
			}
		})
	}
	for line, want := range map[string]string{
		"/refresh now":  "/refresh takes nothing after it",
		"/refresh\nnow": "/refresh takes one line",
		"/refresh\n ":   "",
	} {
		for _, reading := range []bool{false, true} {
			m, _, rec := joinShell(Options{}, 100, 30)
			if reading {
				m, _, rec = refreshShell(t)
			}
			m.notice, rec.reads = nil, nil
			joinLineRun(m, line)
			note := want
			if want == "" { // spaces and line breaks at the end do not count
				note = onlyNotJoined
				if reading {
					note = readingAgain
				}
			}
			if noteText(m) != note || len(rec.reads) != 0 && want != "" {
				t.Errorf("%q, reading %v: bar %q, reads %v", line, reading, noteText(m), rec.reads)
			}
			if want != "" && string(m.draft) != line {
				t.Errorf("%q: draft %q", line, string(m.draft))
			}
		}
	}
}

// C14: the brief's second table, what can come in between.
func TestRefreshOrders(t *testing.T) {
	t.Run("twice at once", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		refreshed(t, m, rec, readingAgain, 1, true)
		feed(m, labReading)
		joinLineRun(m, "/refresh")
		if noteText(m) != readingAgain || len(rec.reads) != 1 {
			t.Errorf("bar %q, reads %v", noteText(m), rec.reads)
		}
		ends(t, m, labRead, "nothing new")
	})
	t.Run("joined with its row before Enter", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true}))
		m.notice = nil
		refreshed(t, m, rec, onlyNotJoined, 0, false)
	})
	t.Run("join sent, no row", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		joinLineRun(m, "/join")
		feed(m, outboxOf(joinEntry(401, "lab", client.Queued)))
		m.history = inputHistory{}
		if !m.reading() {
			t.Fatal("not open to read")
		}
		refreshed(t, m, rec, readingAgain, 1, true)
	})
	t.Run("join confirmed, no row", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		joinLineRun(m, "/join")
		feed(m, joinEnd(401, "lab", nil))
		m.history = inputHistory{}
		if !m.reading() {
			t.Fatal("not open to read")
		}
		refreshed(t, m, rec, readingAgain, 1, true)
	})
	t.Run("a link followed while it runs", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		refreshed(t, m, rec, readingAgain, 1, true)
		feed(m, labReading)
		followLab(t, m)
		keys(m, "i") // ends the wait for the message
		m.notice = nil
		feed(m, labRead)
		if noteText(m) != "" {
			t.Errorf("at the end: %q", noteText(m))
		}
	})
	t.Run("a link's read runs", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		feed(m, labReading)
		followLab(t, m)
		// Typing the line ends the wait, as any key but Enter on the failure
		// row (M4.1e3, B14).
		keys(m, "i")
		m.draft, m.notice = nil, nil
		rec.reads = nil
		joinLineRun(m, "/refresh")
		if noteText(m) != readingAgain || len(rec.reads) != 0 || m.msgWait != nil {
			t.Errorf("bar %q, reads %v, waiting %v", noteText(m), rec.reads, m.msgWait != nil)
		}
		ends(t, m, labRead, "")
	})
	for name, leave := range map[string]func(m *Shell){
		"joined while it runs": func(m *Shell) { feed(m, roomsPut(0, client.Room{ID: "lab", Title: "Lab", Tracked: true})) },
		"left while it runs":   func(m *Shell) { m.goTo(roomRef{0, "general"}); feed(m, attendTick{}) },
	} {
		t.Run(name, func(t *testing.T) {
			m, _, rec := refreshShell(t)
			refreshed(t, m, rec, readingAgain, 1, true)
			feed(m, labReading)
			leave(m)
			ends(t, m, labRead, "")
		})
	}
	t.Run("the connection drops while it runs", func(t *testing.T) {
		m, _, rec := refreshShell(t)
		refreshed(t, m, rec, readingAgain, 1, true)
		feed(m, labReading, labLost, labLive)
		ends(t, m, labRead, "")
	})
	t.Run("an unsent row selected", func(t *testing.T) {
		m, s, rec := refreshShell(t)
		feed(m, outboxOf(skPost(client.Failed, nil)("lab")))
		keys(m, "esc")
		if o := m.selOut(); o == nil || o.sent {
			t.Fatalf("no unsent row selected:\n%s", plainScreen(m))
		}
		keys(m, "/")
		keys(m, typed("refresh")...)
		keys(m, "enter")
		if noteText(m) != readingAgain || len(rec.reads) != 1 || len(s.posts)+len(s.cmds) != 0 {
			t.Errorf("bar %q, reads %v", noteText(m), rec.reads)
		}
	})
}

// C16 (B11; N116): /refresh is local in every room and state, never sent,
// and a server's command of that name is not listed.
func TestN116_RefreshIsLocal(t *testing.T) {
	for _, st := range []client.State{client.Live, client.Backoff, client.Closed, client.SignedOut} {
		for _, reading := range []bool{false, true} {
			for _, line := range []string{"/refresh", "/refresh now"} {
				m, s, _ := joinShell(Options{}, 100, 30)
				if reading {
					m, s, _ = refreshShell(t)
				}
				feed(m, serverMsg{0, client.StateChanged{State: st}})
				joinLineRun(m, line)
				if len(s.posts)+len(s.cmds) != 0 {
					t.Errorf("%v, reading %v, %q: sent %q %q", st, reading, line, s.texts(), s.cmdTexts())
				}
			}
		}
	}
	// Nor where the server lists a command of that name.
	for _, reading := range []bool{false, true} {
		m, s, _ := cmdShell(Options{}, 100, 30)
		if reading {
			m, s, _ = refreshShell(t)
			m.askCmds = func(int) (uint64, bool) { return 1, true }
			srvFrame(m, 0, "Example Chat", cmdCaps...)
		}
		keys(m, "/")
		answer(m, 0, 1, sc("refresh", "", "the server's own"), sc("other", "", ""))
		rows := commandRows(m)
		n := 0
		for _, r := range rows {
			if r == "/refresh" {
				n++
			}
		}
		if n != 1 || !slices.Contains(rows, "/other") {
			t.Errorf("reading %v: rows %q", reading, rows)
		}
		for _, line := range []string{"/refresh", "/refresh now"} {
			joinLineRun(m, line)
			if len(s.posts)+len(s.cmds) != 0 {
				t.Errorf("listed, reading %v, %q: sent %q %q", reading, line, s.texts(), s.cmdTexts())
			}
		}
	}
}
