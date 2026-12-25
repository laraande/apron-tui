package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/client"
)

// The line above the status bar of the `o` view that says what Enter does
// on the selected link (docs/briefs/fix-links-enter-clue.md).

const (
	clueGoes   = " Enter goes to the room"
	clueReads  = " Enter opens it to read"
	clueOpens  = " Enter opens it in a browser"
	clueCopies = " Enter copies it"
)

// clueRow fails unless the row above the status bar is want, and no other
// row says what Enter does.
func clueRow(t *testing.T, m *Shell, want string) {
	t.Helper()
	rows := strings.Split(plainScreen(m), "\n")
	if got := strings.TrimRight(rows[len(rows)-2], " "); got != want {
		t.Errorf("the row above the bar is %q, want %q", got, want)
	}
	for i, r := range rows[:len(rows)-2] {
		if strings.Contains(r, "Enter ") {
			t.Errorf("row %d: %q", i, r)
		}
	}
}

// F1, F2: the words follow the selected link.
func TestLinksEnterClue(t *testing.T) {
	const web = "https://a.example/"
	t.Run("Apron links", func(t *testing.T) {
		m, _, _ := joinShell(Options{Browser: (&browser{}).option()}, 44, 30)
		takesAsks(m)
		feed(m, replyView(m, linkMsg("apron:?room=ops", "apron:?room=lab", "apron:?room=nope",
			"apron:?room=ops&token=x", "apron:?server=wss://other.example/ws&room=x", "apron:?user=bob",
			"http://link.apron.chat/#room=ops")))
		keys(m, "up", "o")
		for _, want := range []string{clueGoes, clueReads, clueReads, clueCopies, clueCopies, clueCopies, clueCopies} {
			clueRow(t, m, want)
			keys(m, "j")
		}
	})
	t.Run("the room open to read", func(t *testing.T) {
		m, _ := inLab(t, "apron:?room=lab")
		clueRow(t, m, clueGoes)
	})
	for _, tc := range []struct {
		name string
		o    Options
		want string
	}{
		{"no browser", Options{}, clueCopies},
		{"a local browser", Options{Browser: (&browser{}).option()}, clueOpens},
		{"$BROWSER", Options{EnvBrowser: (&envRuns{}).option()}, clueOpens},
		{"$BROWSER not supported", Options{EnvBrowser: &EnvBrowser{Unsupported: true}, Browser: (&browser{}).option()}, clueCopies},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := apronOn(t, tc.o, 100, 30, web, "https://chat.example@evil.example/", "mailto:ops@example.org")
			for _, want := range []string{tc.want, clueCopies, clueCopies} {
				clueRow(t, m, want)
				keys(m, "j")
			}
		})
	}
}

// F2, F3: the words follow what changes while the view is open, and stay
// while the server is asked and while it asked to wait.
func TestLinksEnterClueLive(t *testing.T) {
	m, a := asking(t, Options{})
	clueRow(t, m, clueReads)
	feed(m, outcome(a, client.AskRefused, refused("slow down", 429), waits(30*time.Second)))
	clueRow(t, m, clueReads)
	feed(m, serverMsg{0, client.StateChanged{State: client.Backoff}})
	clueRow(t, m, clueCopies)
	feed(m, serverMsg{0, client.StateChanged{State: client.Live}})
	clueRow(t, m, clueReads)
	joinedRow(m)
	clueRow(t, m, clueGoes)
}

// F1: the line is there at every size the view is drawn at, also under an
// address taller than the screen, and hides no row of the list.
func TestLinksEnterCluePlace(t *testing.T) {
	for _, size := range [][2]int{{minWidth, minHeight}, {44, 12}, {100, 30}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			var dests []string
			for i := range 40 {
				dests = append(dests, fmt.Sprintf("https://h%d.example/", i))
			}
			o := Options{Browser: (&browser{}).option()}
			m := apronOn(t, o, size[0], size[1], dests...)
			clueRow(t, m, clueOpens)
			keys(m, "G")
			clueRow(t, m, clueOpens)
			if s := plainScreen(m); !strings.Contains(s, "https://h39.example/") {
				t.Errorf("the last address is not on the screen:\n%s", s)
			}
			m = apronOn(t, o, size[0], size[1], "https://a.example/"+strings.Repeat("x", 4000))
			clueRow(t, m, clueOpens)
			keys(m, "space")
			clueRow(t, m, clueOpens)
		})
	}
}

// F1: on a phone the bar says only that the terminal is away; the line is
// there, and the first Enter does what it says.
func TestLinksEnterClueAway(t *testing.T) {
	m := apronOn(t, Options{}, 56, 14, "apron:?room=ops")
	feed(m, tea.BlurMsg{})
	step(m, defaultAwayAfter)
	feed(m, attendTick{})
	if bar := lastRow(m); !strings.Contains(bar, "away · any key") || strings.Contains(bar, "close") {
		t.Fatalf("bar %q", bar)
	}
	clueRow(t, m, clueGoes)
	went(t, m, keys(m, "enter"), nil, roomRef{0, "ops"})
}

// F2: a link that Enter only copies says so in every such state, for a room
// not known (apronStates) and for a known one not joined.
func TestLinksEnterClueOnlyCopied(t *testing.T) {
	for _, tc := range apronStates {
		t.Run(tc.name, func(t *testing.T) {
			m := apronOn(t, Options{Browser: (&browser{}).option()}, 100, 30, tc.dest)
			if tc.set != nil {
				tc.set(m)
			}
			clueRow(t, m, clueCopies)
		})
	}
	for name, set := range map[string]func(*Shell){
		"signed out": stateSet(client.SignedOut),
		"loading":    stateSet(client.Listing),
		"no rooms":   func(m *Shell) { m.servers[0].hasRooms = false },
	} {
		t.Run("known, "+name, func(t *testing.T) {
			m, _ := fromGeneral(t, "apron:?room=lab")
			clueRow(t, m, clueReads)
			set(m)
			clueRow(t, m, clueCopies)
		})
	}
}

// Code review 1: under a question Enter answers it, so the row is blank;
// the words are back, and no row of the list has moved, once it is answered.
func TestLinksEnterClueQuestion(t *testing.T) {
	m := apronOn(t, Options{}, 44, 12, "apron:?room=ops")
	clueRow(t, m, clueGoes)
	was := plainScreen(m)
	no := false
	m.ask(&confirmState{question: "quit with 1 unsent message? y/N", no: func() tea.Cmd { no = true; return nil }})
	clueRow(t, m, "")
	keys(m, "enter")
	if !no || m.asking() || m.top() != modeView {
		t.Fatalf("Enter did not answer the question: top %v", m.top())
	}
	clueRow(t, m, clueGoes)
	if got := plainScreen(m); got != was {
		t.Errorf("the screen changed:\n%s\nwas:\n%s", got, was)
	}
}
