package ui

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/sanitize"
	"github.com/laraande/apron-tui/internal/store"
)

// The status bar's typing part (slice M3.9b1, docs/briefs/M3.9b1.md).

// typist is a typist named name; with no name, the client kept or was sent
// none.
func typist(uid, name string) client.Typist { return client.Typist{UserID: uid, Name: name} }

// typingNow is the session's Typing event of the room in view.
func typingNow(m *Shell, who ...client.Typist) {
	feed(m, serverMsg{m.cur.srv, client.Typing{RoomID: m.cur.id, Who: who}})
}

// typingShell is outShell in #general, with an empty people index.
func typingShell(o Options, w, h int) *Shell {
	m, _ := outShell(o, w, h)
	publish(m, generalIndex())
	return m
}

var (
	tAda   = typist("ada", "Ada")
	tBob   = typist("bob", "Bob")
	tCarol = typist("carol", "Carol")
	tDave  = typist("dave", "Dave")
)

// barText is the status bar at w columns, without styles.
func barText(m *Shell, w int) string { return linePlain(m.status(w)) }

// C1, UX-N-d, B5: one, two and more typists, in order, and a name cut to
// 16 cells.
func TestTypingWords(t *testing.T) {
	long := typist("bj", "Bartholomew-James Featherstonehaugh")
	for _, tc := range []struct {
		name string
		o    Options
		who  []client.Typist
		want string
	}{
		{"one", Options{}, []client.Typist{tAda}, "Ada is typing…"},
		{"two", Options{}, []client.Typist{tAda, tBob}, "Ada and Bob are typing…"},
		{"order", Options{}, []client.Typist{tBob, tAda}, "Bob and Ada are typing…"},
		{"three", Options{}, []client.Typist{tAda, tBob, tCarol}, "3 people are typing…"},
		{"fifty", Options{}, fifty(), "50 people are typing…"},
		{"long", Options{}, []client.Typist{long}, "Bartholomew-Jam… is typing…"},
		{"long two", Options{}, []client.Typist{long, tBob}, "Bartholomew-Jam… and Bob are typing…"},
		{"wide", Options{}, []client.Typist{typist("j", "日本語日本語日本語日本語")}, "日本語日本語日… is typing…"},
		{"ascii", Options{ASCII: true}, []client.Typist{tAda}, "Ada is typing..."},
		{"ascii long", Options{ASCII: true}, []client.Typist{long}, "Bartholomew-J... is typing..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := typingShell(tc.o, 140, 20)
			typingNow(m, tc.who...)
			if got := barText(m, 140); !strings.Contains(got, m.glyphs().sep+tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
	m := typingShell(Options{}, 140, 20)
	typingNow(m, tAda)
	typingNow(m)
	if got := barText(m, 140); strings.Contains(got, "typing") {
		t.Errorf("nobody: %q", got)
	}
}

func fifty() []client.Typist {
	out := make([]client.Typist, 50)
	for i := range out {
		out[i] = typist("u"+strings.Repeat("x", i), "")
	}
	return out
}

// C2, B2: the ID in place of a shared, missing or role-like name, marked
// where message text marks it; a changed name and a rebuilt index are
// followed.
func TestTypingNames(t *testing.T) {
	index := []client.Person{{UserID: "alice", Name: "Alice"}, {UserID: "mallory", Name: "Alice"}, {UserID: "bo", Name: "Bo"}, {UserID: "аlice", Name: "Cyr"}, {UserID: "cs", Name: "Carl Smith"}}
	for _, tc := range []struct {
		name string
		who  []client.Typist
		want string
	}{
		{"shared in the index", []client.Typist{typist("mallory", "Alice")}, "@mallory is typing"},
		{"a name the index does not keep", []client.Typist{typist("zed", "Bo")}, "@zed is typing"},
		{"its own name", []client.Typist{typist("bo", "Bo")}, "Bo is typing"},
		{"its own new name", []client.Typist{typist("bo", "Beau")}, "Beau is typing"},
		{"its new name, another's", []client.Typist{typist("bo", "Alice")}, "@bo is typing"},
		{"shared among the typists", []client.Typist{typist("x1", "Sam"), typist("x2", "sam")}, "@x1 and @x2 are typing"},
		{"a name that is another typist's ID", []client.Typist{typist("x1", "x2"), typist("x2", "")}, "@x1 and @x2 are typing"},
		{"empty", []client.Typist{typist("x1", "")}, "@x1 is typing"},
		{"nothing visible", []client.Typist{typist("x1", "\u200b \u200b")}, "@x1 is typing"},
		{"tilde", []client.Typist{typist("x1", "~server")}, "@x1 is typing"},
		{"at", []client.Typist{typist("x1", "@admin")}, "@x1 is typing"},
		{"hash", []client.Typist{typist("x1", "#ops")}, "@x1 is typing"},
		{"a long ID", []client.Typist{typist("abcdefghijklmnopqrstuvwxyz", "")}, "@abcdefghijklmn… is typing"},
		{"a look-alike ID", []client.Typist{typist("alice", "")}, "@alice [≈] is typing"},
		{"an ID with removed characters", []client.Typist{typist("ev\u202eil", "")}, "@evil [≈] is typing"},
		{"a name that is a named typist's ID", []client.Typist{typist("x1", "x2"), typist("x2", "Eve")}, "@x1 and Eve are typing"},
		{"a name that is an indexed user's ID", []client.Typist{typist("x1", "cs")}, "@x1 is typing"},
		{"a name that is its own ID", []client.Typist{typist("bo", "bo")}, "bo is typing"},
		{"a name that is its own ID, not in the index", []client.Typist{typist("x1", "x1")}, "x1 is typing"},
		// Whom the pane tells apart: Bob wrote there, Lars is you.
		{"a pane author's", []client.Typist{typist("x1", "Bob")}, "@x1 is typing"},
		{"your name", []client.Typist{typist("x1", "Lars")}, "@x1 is typing"},
		{"the pane's author", []client.Typist{tBob}, "Bob is typing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(index...))
			m.View() // builds the pane
			typingNow(m, tc.who...)
			if got := barText(m, 140); !strings.Contains(got, m.glyphs().sep+tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
	// An ID that looks like another's is marked with the typist not in the
	// index too; one in the index is marked as message text marks it.
	const cyr = "\u0430lice" // a Cyrillic а
	alice := client.Person{UserID: "alice", Name: "Alice"}
	for _, tc := range []struct {
		name  string
		index []client.Person
		who   []client.Typist
		want  string
	}{
		{"like an indexed user's", []client.Person{alice}, []client.Typist{typist(cyr, "Alice")}, "@" + cyr + " [≈] is typing"},
		{"by case only", []client.Person{alice}, []client.Typist{typist("Alice", "")}, "@Alice [≈] is typing"},
		{"like the other typist's", nil, []client.Typist{typist("alice", ""), typist(cyr, "")}, "@alice [≈] and @" + cyr + " [≈] are typing"},
		{"like the other typist's, one named", nil, []client.Typist{typist("alice", "Al"), typist(cyr, "")}, "Al and @" + cyr + " [≈] are typing"},
		{"the indexed one of two", []client.Person{alice}, []client.Typist{typist("alice", ""), typist(cyr, "")}, "@alice and @" + cyr + " [≈] are typing"},
		{"a name of its own", []client.Person{alice}, []client.Typist{typist(cyr, "Cyr")}, "Cyr is typing"},
		{"the only one of the index", []client.Person{alice}, []client.Typist{typist("alice", "")}, "@alice is typing"},
		{"like nobody's", []client.Person{alice}, []client.Typist{typist("x1", ""), typist("x2", "")}, "@x1 and @x2 are typing"},
	} {
		t.Run("an ID "+tc.name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(tc.index...))
			typingNow(m, tc.who...)
			if got := barText(m, 140); !strings.Contains(got, m.glyphs().sep+tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("the pane's authors followed", func(t *testing.T) {
		m := typingShell(Options{}, 140, 20)
		view := func(recs ...rec) {
			v := viewOf(recs...)
			v.RoomID = m.cur.id
			feed(m, serverMsg{0, v})
		}
		want := func(s string) {
			t.Helper()
			if got := statusBar(m); !strings.Contains(got, " · "+s+" is typing") {
				t.Errorf("bar %q, want %q", got, s)
			}
		}
		typingNow(m, typist("u1", "Sam"))
		want("Sam")
		view(rec{id: at(0, 9, 1), from: "u1", name: "Sam", text: "one"})
		want("Sam") // its own
		view(rec{id: at(0, 9, 2), from: "u2", name: "Sam", text: "one"})
		want("@u1")
		forms := m.typingForms()
		view(rec{id: at(0, 9, 2), from: "u2", name: "Sam", text: "one"}, rec{id: at(0, 9, 5), from: "u2", name: "Sam", text: "two"})
		want("@u1")
		if again := m.typingForms(); &again[0] != &forms[0] {
			t.Error("the same authors: the names were cleaned again")
		}
		view(rec{id: at(0, 9, 3), from: "u3", name: "Eve", text: "one"})
		want("Sam")
		// The other room's authors don't count, nor the last room's.
		view(rec{id: at(0, 9, 2), from: "u2", name: "Sam", text: "one"})
		want("@u1")
		m.goTo(roomRef{0, "ops"})
		m.watchCurrent()
		typingNow(m, typist("u1", "Sam"))
		want("Sam")
	})
	t.Run("followed", func(t *testing.T) {
		m := typingShell(Options{}, 140, 20)
		want := func(s string) {
			t.Helper()
			if got := barText(m, 140); !strings.Contains(got, s+" is typing") {
				t.Errorf("bar %q, want %q", got, s)
			}
		}
		typingNow(m, typist("u1", "Sam"))
		want("Sam")
		publish(m, generalIndex(client.Person{UserID: "u2", Name: "Sam"}))
		indexed(m)
		want("@u1")
		publish(m, generalIndex(client.Person{UserID: "u2", Name: "Other"}))
		indexed(m)
		want("Sam")
		typingNow(m, typist("u1", "Samuel")) // the kept name changed
		want("Samuel")
		typingNow(m, typist("u1", "")) // a later notification has none
		want("@u1")
	})
}

// N187, B2: a name another user has too gives way to the ID alone, where
// §3.3.1 has `Name (@user_id)`.
func TestN187_SharedNameShownByID(t *testing.T) {
	for name, tc := range map[string]struct {
		who  []client.Typist
		want string
	}{
		"in the people index": {[]client.Typist{typist("mallory", "Alice")}, " · @mallory is typing…"},
		"among the typists":   {[]client.Typist{typist("x1", "Sam"), typist("x2", "sam")}, " · @x1 and @x2 are typing…"},
		"in the pane":         {[]client.Typist{typist("x1", "Bob")}, " · @x1 is typing…"},
	} {
		t.Run(name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(client.Person{UserID: "alice", Name: "Alice"}, client.Person{UserID: "mallory", Name: "Alice"}))
			m.View() // builds the pane
			typingNow(m, tc.who...)
			if got := barText(m, 140); !strings.Contains(got, tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
}

// N187: a typist's own messages under an earlier user_id, while the pane
// holds them, count as another author with the name (accepted by the user,
// 2026-12-22; docs/BACKLOG.md), though the index holds the new ID alone.
func TestN187_OwnEarlierIDInThePaneShownByID(t *testing.T) {
	for name, tc := range map[string]struct{ from, want string }{
		"under the earlier ID": {"guest_1234", " · @ada is typing…"},
		"under the new ID":     {"ada", " · Ada is typing…"},
		"none of theirs":       {"", " · Ada is typing…"},
	} {
		t.Run(name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(client.Person{UserID: "ada", Name: "Ada"}))
			recs := []rec{{id: at(0, 9, 0), from: "bob", name: "Bob", text: "one"}}
			names := map[string]string{"bob": "Bob"}
			if tc.from != "" {
				recs = append(recs, rec{id: at(0, 9, 5), from: tc.from, name: "Ada", text: "two"})
				names[tc.from] = "Ada"
			}
			v := viewOf(recs...)
			v.RoomID, v.You, v.Names = m.cur.id, "lars", names
			feed(m, serverMsg{0, v})
			typingNow(m, tAda)
			if got := statusBar(m); !strings.Contains(got, tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
}

// C10, B8: after a move of the view no frame draws the last room's
// typists; a view that moves away and back before the session answers
// shows the room's own; a thread's show in the thread only.
func TestTypingFollowsView(t *testing.T) {
	m := typingShell(Options{}, 120, 20)
	general := m.cur
	typingNow(m, tAda)
	other := roomRef{}
	for _, r := range m.order {
		if r.ref.srv == 0 && r.ref != general {
			other = r.ref
			break
		}
	}
	move := func(ref roomRef) {
		m.goTo(ref)
		m.watchCurrent() // as Update does after the key that moved
	}
	drawn := func() string {
		s := statusBar(m)
		if i := strings.Index(s, "typing"); i < 0 {
			return ""
		}
		for _, n := range []string{"Ada", "Bob"} {
			if strings.Contains(s, n+" is typing") {
				return n
			}
		}
		return s
	}
	move(other)
	if got := drawn(); got != "" {
		t.Errorf("another room draws %q", got)
	}
	// What the session sent before it saw the move.
	feed(m, serverMsg{0, client.Typing{RoomID: general.id, Who: []client.Typist{tAda}}})
	if got := drawn(); got != "" {
		t.Errorf("a late event of the last room draws %q", got)
	}
	typingNow(m, tBob) // the new room's, at its watch
	if got := drawn(); got != "Bob" {
		t.Errorf("the new room draws %q", got)
	}
	move(general)
	if got := drawn(); got != "" {
		t.Errorf("back, before the answer: %q", got)
	}
	// The answers of both moves, in order: the other room's, then its own.
	feed(m, serverMsg{0, client.Typing{RoomID: other.id, Who: []client.Typist{tBob}}})
	if got := drawn(); got != "" {
		t.Errorf("the other room's answer draws %q", got)
	}
	typingNow(m, tAda)
	if got := drawn(); got != "Ada" {
		t.Errorf("its own: %q", got)
	}
	// A thread is a room of its own.
	move(roomRef{0, "ops"})
	typingNow(m, tAda)
	move(roomRef{0, "o1"}) // a thread of ops
	if m.cur.id != "o1" {
		t.Fatalf("at %v", m.cur)
	}
	if got := drawn(); got != "" {
		t.Errorf("the thread draws the room's %q", got)
	}
	typingNow(m, tBob)
	if got := drawn(); got != "Bob" {
		t.Errorf("the thread draws %q", got)
	}
}

// C11, B9: drawn where the pane is on screen, in no overlay, under no
// question.
func TestTypingModes(t *testing.T) {
	press := func(names ...string) func(*Shell) { return func(m *Shell) { keys(m, names...) } }
	push := func(md mode) func(*Shell) { return func(m *Shell) { m.push(md) } }
	for _, tc := range []struct {
		name  string
		setup func(*Shell)
		drawn bool
	}{
		{"insert", func(*Shell) {}, true},
		{"select", press("esc"), true},
		{"rooms", press("esc", "left"), true},
		{"react", push(modeReact), true},
		{"a menu", func(m *Shell) { m.menu = &muteMenu{} }, true},
		{"completion", press("/"), true},
		{"not attended", func(m *Shell) {
			feed(m, tea.BlurMsg{})
			at := m.clock()
			m.now = func() time.Time { return at.Add(time.Hour) }
		}, true},
		{"help", press("f1"), false},
		{"preferences", push(modePrefs), false},
		{"switcher", press("ctrl+k"), false},
		{"history", push(modeHistory), false},
		{"server panel", press("f3"), false},
		{"view", push(modeView), false},
		{"a question", func(m *Shell) {
			m.confirm = &confirmState{question: "Quit? y/N"}
			m.push(modeConfirm)
		}, false},
		{"welcome", func(m *Shell) { m.welcome = true }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			typingNow(m, tAda)
			tc.setup(m)
			// Over an overlay, the bar under a question keeps the badge.
			if got := barText(m, 200); strings.Contains(got, "typing") != tc.drawn {
				t.Errorf("drawn %v: %q", !tc.drawn, got)
			}
		})
	}
	for k, md := range typingModes {
		t.Run("in "+md.name, func(t *testing.T) {
			m := typingModeShell(t, Options{}, k)
			typingNow(m, tAda)
			if got := barText(m, 200); !strings.Contains(got, "Ada is typing…") {
				t.Errorf("bar %q", got)
			}
		})
	}
	t.Run("the room in view, not the cursor's", func(t *testing.T) {
		m := typingShell(Options{}, 140, 20)
		typingNow(m, tAda)
		keys(m, "esc", "left", "j")
		if m.cursor == m.cur || m.top() != modeRooms {
			t.Fatalf("cursor %+v, view %+v", m.cursor, m.cur)
		}
		if got := barText(m, 200); !strings.Contains(got, "Ada is typing…") {
			t.Errorf("bar %q", got)
		}
	})
}

// checkTyping fails t unless the bar with typists, with, is the bar
// without them, without, but for the part, which stands where without had
// spaces; it returns the part.
func checkTyping(t *testing.T, w int, without, with string, forms []string, sep string) string {
	t.Helper()
	if got := ansi.StringWidth(with); got != w {
		t.Fatalf("%d columns: %d cells: %q", w, got, with)
	}
	if with == without {
		return ""
	}
	for _, f := range forms {
		part := sep + f
		i := strings.Index(with, part)
		if i < 0 {
			continue
		}
		k, pw := ansi.StringWidth(with[:i]), ansi.StringWidth(part)
		if ansi.Cut(with, 0, k) != ansi.Cut(without, 0, k) ||
			ansi.Cut(with, k+pw, w) != ansi.Cut(without, k+pw, w) ||
			ansi.Cut(without, k, k+pw) != strings.Repeat(" ", pw) {
			t.Fatalf("%d columns:\n%q\n%q", w, without, with)
		}
		return f
	}
	t.Fatalf("%d columns: no form in\n%q\n%q", w, without, with)
	return ""
}

// typingModes puts typingModeShell's shell in each mode that draws typing
// (B9); badge is how its bar then starts.
var typingModes = []struct {
	name  string
	badge string
	setup func(*Shell)
}{
	{"insert", "INSERT", func(*Shell) {}},
	{"select", "SELECT", func(m *Shell) { keys(m, "esc") }},
	{"rooms", "ROOMS", func(m *Shell) { keys(m, "esc", "left") }},
	{"react", "REACT", func(m *Shell) { m.push(modeReact) }},
	{"reply", "REPLY", func(m *Shell) { keys(m, "up", "r") }},
	{"edit", "EDIT", func(m *Shell) { keys(m, "up", "k", "e") }},
	{"titled", "THREAD", func(m *Shell) { keys(m, "up", "t") }},
	{"completion", "INSERT", func(m *Shell) { keys(m, "/") }},
	{"a menu", "INSERT", func(m *Shell) { m.menu = &muteMenu{} }},
}

// typingModeShell is a shell with its own message to edit, in mode k of
// typingModes.
func typingModeShell(t *testing.T, o Options, k int) *Shell {
	t.Helper()
	m, _, _ := editShell(o, 140, 20)
	publish(m, generalIndex())
	md := typingModes[k]
	md.setup(m)
	if got := barText(m, 200); !strings.HasPrefix(got, " "+md.badge+" ") {
		t.Fatalf("%s: bar %q", md.name, got)
	}
	return m
}

// typingHeldShell is a shell whose room is held back at a gap (N120), so
// that its bar has the held hint.
func typingHeldShell() *Shell {
	m := heldShell(140, 40, gapView(true, nil), store.LogID(gapRecs()[1].id), 2)
	publish(m, generalIndex())
	return m
}

// pauseShell pauses the notifications, which the bar says.
func pauseShell(m *Shell) {
	m.servers[0].hasStatus = true
	feed(m, serverMsg{0, client.Quiet{On: true, Paused: true, Until: m.clock().Add(time.Hour)}})
}

// barSides is the bar's left side and its key hint ("" for none), as m
// draws them without typing.
func barSides(m *Shell, bar string) (left, hint string) {
	for _, note := range []bool{false, true} {
		hints, _ := m.statusHints(m.top(), note)
		for _, h := range hints {
			h = sanitize.Line(h).String()
			if len(h) > len(hint) && strings.HasSuffix(bar, "  "+h) {
				hint = h
			}
		}
	}
	return strings.TrimRight(strings.TrimSuffix(bar, hint), " "), hint
}

// C12, B10: at every width and in every mode, over random states of the
// bar, the typing part changes nothing else, takes the longest form that
// fits beside the hint drawn, and is not drawn where a part, hint or
// notice of the left side is not as a bar with room for all has it.
func TestTypingFitProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 1))
	words := []string{"connection", "refused", "日本語の理由", "x", strings.Repeat("y", 40), "🙂🙂", "é"}
	text := func() string {
		var b strings.Builder
		for range 1 + r.IntN(5) {
			b.WriteString(words[r.IntN(len(words))] + " ")
		}
		return strings.TrimSpace(b.String())
	}
	drawn := map[string]int{}
	for range 3000 {
		o := Options{ASCII: r.IntN(4) == 0}
		var m *Shell
		mode := "held"
		if k := r.IntN(len(typingModes) + 1); k < len(typingModes) {
			m, mode = typingModeShell(t, o, k), typingModes[k].name
		} else {
			m = typingHeldShell()
			if r.IntN(2) == 0 {
				keys(m, "esc")
			}
		}
		switch r.IntN(6) {
		case 0:
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Brief: text(), Delay: time.Duration(r.IntN(100)) * time.Second}})
		case 1: // reconnected, with its reason
			feed(m, serverMsg{0, client.StateChanged{State: client.Backoff, Brief: text()}}, serverMsg{0, client.StateChanged{State: client.Live}})
		case 2:
			m.notice = &barNotice{text: sanitize.Line(text()), short: sanitize.Line("short"), st: stWarn}
		case 3: // a server's notice without a room
			m.servers[0].latest = &barNote{text: sanitize.Line(text()), at: m.clock()}
		}
		if r.IntN(3) == 0 {
			pauseShell(m)
		}
		who := [][]client.Typist{{tAda}, {tAda, tBob}, {tAda, tBob, tCarol, tDave}}[r.IntN(3)]
		w := 1 + r.IntN(200)
		without := barText(m, w)
		left, hint := barSides(m, without)
		whole, _ := barSides(m, barText(m, 450)) // nothing cut or dropped
		typingNow(m, who...)
		with := barText(m, w)
		sep := m.glyphs().sep
		want := ""
		var forms []string
		for _, f := range m.typingForms() {
			forms = append(forms, f.String())
		}
		if len(forms) != 3 {
			t.Fatalf("%s: forms %q", mode, forms)
		}
		if left == whole {
			room := w - ansi.StringWidth(left+sep)
			if hint != "" {
				room -= 2 + ansi.StringWidth(hint)
			}
			for _, f := range forms {
				if ansi.StringWidth(f) <= room {
					want = f
					break
				}
			}
		}
		if part := checkTyping(t, w, without, with, forms, sep); part != want {
			t.Fatalf("%s, %d columns: typing %q, want %q:\n%q\n%q\nwhole %q", mode, w, part, want, without, with, whole)
		}
		if want != "" {
			drawn[mode]++
			drawn[want]++
		} else {
			drawn["none"]++
		}
	}
	for _, md := range typingModes {
		if drawn[md.name] == 0 {
			t.Errorf("never drawn in %s", md.name)
		}
	}
	if drawn["held"] == 0 || drawn["none"] == 0 || len(drawn) < len(typingModes)+2+6 {
		t.Errorf("the property saw too few forms: %v", drawn)
	}
}

// B10: what is shortened or dropped leaves no room for typing.
func TestTypingNotBesideACutBar(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(*Shell)
		w     int
		drawn bool
	}{
		"a whole notice": {func(m *Shell) { m.notice = &barNotice{text: sanitize.Line("done"), st: stFaint} }, 100, true},
		"a short notice": {func(m *Shell) {
			m.notice = &barNotice{text: sanitize.Line(strings.Repeat("long ", 20)), short: sanitize.Line("ok"), st: stFaint}
		}, 80, false},
		"a cut notice": {func(m *Shell) {
			m.notice = &barNotice{text: sanitize.Line(strings.Repeat("long ", 20)), st: stFaint}
		}, 80, false},
		"a server's notice that fits": {func(m *Shell) {
			m.servers[0].latest = &barNote{text: sanitize.Line("restart soon"), at: m.clock()}
		}, 120, true},
		"a server's notice fitted out": {func(m *Shell) {
			m.servers[0].latest = &barNote{text: sanitize.Line("restart soon"), at: m.clock()}
		}, 44, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			tc.setup(m)
			typingNow(m, tAda)
			if got := barText(m, tc.w); strings.Contains(got, "typing") != tc.drawn {
				t.Errorf("drawn %v at %d: %q", !tc.drawn, tc.w, got)
			}
		})
	}
}

// B10, N120: beside the held hint in its long form only.
func TestTypingBesideHeldHint(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(*Shell)
		w     int
		hint  string
		drawn bool
	}{
		"long":                   {func(*Shell) {}, 140, heldLong, true},
		"long beside a pause":    {pauseShell, 140, heldLong, true},
		"short under 60 columns": {func(*Shell) {}, 59, heldShort, false},
		"short beside a pause":   {pauseShell, 80, heldShort, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := typingHeldShell()
			tc.setup(m)
			typingNow(m, tAda)
			got := barText(m, tc.w)
			if !strings.Contains(got, tc.hint) {
				t.Fatalf("no %q: %q", tc.hint, got)
			}
			if strings.Contains(got, "typing") != tc.drawn {
				t.Errorf("drawn %v at %d: %q", !tc.drawn, tc.w, got)
			}
		})
	}
}

// C14, B11: typing is no input and no news to the UI: an unattended shell
// stays idle, and is handed nothing new; nothing rings, counts or is
// logged, and a pane scrolled up stays where it is.
func TestTypingIsNoNewsToShell(t *testing.T) {
	var now time.Time
	m, _ := unreadShell(t, 100, 12, 40, 20, &now)
	m.opts.Bell = true
	publish(m, generalIndex())
	got := hookIdle(m)
	keys(m, "esc", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "k")
	idleTicked(m, &now)
	if h := *got; len(h) == 0 || !h[len(h)-1].idle {
		t.Fatalf("not idle: %+v", h)
	}
	typingAt := func(who ...client.Typist) string {
		typingNow(m, who...)
		rows := strings.Split(plainScreen(m), "\n")
		return strings.Join(rows[:len(rows)-1], "\n") // all but the status bar
	}
	screen := typingAt()
	handed, read, input, logged, rang := len(*got), readOf(m, "g"), m.lastInput, m.servers[0].log.next, m.rang
	if m.pv.bottom {
		t.Fatal("not scrolled up")
	}
	for _, who := range [][]client.Typist{{tAda}, {tAda, tBob}, nil} {
		now = now.Add(time.Second)
		if after := typingAt(who...); after != screen {
			t.Errorf("%v moved the screen:\n%s\nwas\n%s", who, after, screen)
		}
		if want := len(who) > 0; strings.Contains(barText(m, 200), "typing…") != want {
			t.Errorf("%v: drawn %v", who, !want)
		}
	}
	if len(*got) != handed || !m.lastInput.Equal(input) || m.attended() {
		t.Errorf("idle ended: handed %+v, input %v, was %v", (*got)[handed:], m.lastInput, input)
	}
	if m.rang != rang || m.ring {
		t.Error("it rang")
	}
	if after := readOf(m, "g"); after != read {
		t.Errorf("read %+v, was %+v", after, read)
	}
	if n := m.servers[0].log.next; n != logged {
		t.Errorf("%d log lines", n-logged)
	}
}

// The typists' names are cleaned once for each event and people index, not
// at each draw: a hostile name makes no key slow.
func TestTypingFormsKept(t *testing.T) {
	m := typingShell(Options{}, 140, 20)
	typingNow(m, tAda)
	first := m.typingForms()
	if again := m.typingForms(); &again[0] != &first[0] {
		t.Error("worked out again with nothing changed")
	}
	for _, tc := range []struct {
		name   string
		change func()
		want   string
	}{
		{"an index", func() { publish(m, generalIndex(client.Person{UserID: "a2", Name: "Ada"})) }, "@ada is typing…"},
		{"an event", func() { typingNow(m, tBob) }, "Bob is typing…"},
		{"ASCII", func() { m.opts.ASCII = true }, "Bob is typing..."},
	} {
		tc.change()
		if got := m.typingForms()[0].String(); got != tc.want {
			t.Errorf("after %s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// C13: the bar with one, two and four typists, as the mockup draws it.
func TestTypingGolden(t *testing.T) {
	for _, o := range []struct {
		name string
		o    Options
	}{{"unicode", Options{NoColor: true}}, {"ascii", Options{ASCII: true, NoColor: true}}} {
		t.Run(o.name, func(t *testing.T) {
			var out strings.Builder
			for _, w := range []int{44, 72, 100} {
				m := typingShell(o.o, w, 20)
				for _, who := range [][]client.Typist{{tAda}, {tAda, tBob}, {tAda, tBob, tCarol, tDave}} {
					typingNow(m, who...)
					out.WriteString(statusBar(m) + "|\n")
				}
			}
			golden.RequireEqual(t, []byte(out.String()))
		})
	}
}

// C15, S-M11: hostile names and IDs reach the bar clean.
func TestTypingHostile(t *testing.T) {
	hostile := []string{"\x1b]0;title\x07x", "\x1b[31mred", "a\u202eb", "\x00\x01\x7f\u009b1m", "n\nl\rr\tt", "\ufeff", strings.Repeat("é", 500), "\x1b]52;c;aGk=\x07"}
	for _, s := range hostile {
		m := typingShell(Options{}, 100, 20)
		for _, who := range [][]client.Typist{{typist("u1", s)}, {typist(s, "")}, {typist(s, s), typist("v"+s, s)}} {
			typingNow(m, who...)
			for _, w := range []int{30, 44, 100} {
				got := barText(m, w)
				if i := strings.IndexFunc(got, func(r rune) bool { return unicode.IsControl(r) || r == '\u202e' || r == '\ufeff' }); i >= 0 {
					t.Fatalf("%q at %d: %q", s, w, got)
				}
				if n := ansi.StringWidth(got); n != w {
					t.Fatalf("%q at %d: %d cells: %q", s, w, n, got)
				}
			}
			checkGrid(t, m, 100, 20)
		}
	}

}

// N86, N187: a typist named as the user_id of an author only the pane
// knows is shown by the ID; that author, and a typist whose name is their
// own ID, are shown by the name.
func TestN86_TypistNamedAsAnAuthorsID(t *testing.T) {
	for name, tc := range map[string]struct {
		who  client.Typist
		want string
	}{
		"another's ID": {typist("mallory", "alice"), " · @mallory is typing…"},
		"the owner":    {typist("alice", "Alice Smith"), " · Alice Smith is typing…"},
		"their own ID": {typist("bo", "Bo"), " · Bo is typing…"},
	} {
		t.Run(name, func(t *testing.T) {
			m := typingShell(Options{}, 140, 20)
			publish(m, generalIndex(client.Person{UserID: "mallory", Name: "alice"}))
			v := viewOf(rec{id: at(0, 9, 0), from: "alice", name: "Alice Smith", text: "one"},
				rec{id: at(0, 9, 5), from: "bo", name: "Bo", text: "two"})
			v.RoomID, v.You = m.cur.id, "lars"
			feed(m, serverMsg{0, v})
			typingNow(m, tc.who)
			if got := statusBar(m); !strings.Contains(got, tc.want) {
				t.Errorf("bar %q, want %q", got, tc.want)
			}
		})
	}
}
