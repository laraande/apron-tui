package ui

import (
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
)

// The status bar of a /create whose reply was lost, at a desktop's width
// and a phone's: the words that it may be done come first, and the line is
// cut at its end, nothing wrapped.
func TestLostReplyGolden(t *testing.T) {
	for _, w := range []int{80, 44} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			m, _, _ := createQueued(t, "/create vault", false)
			feed(m, tea.WindowSizeMsg{Width: w, Height: 10},
				outboxOf(failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.Expired}, true)))
			checkGrid(t, m, w, 10)
			golden.RequireEqual(t, screen(m))
		})
	}
}

// A join and a leave have no `it may have …` for a lost reply: doing one
// again does no harm.
func TestLostReplyJoinLeaveUnchanged(t *testing.T) {
	expired := client.Failure{Cause: client.Expired}
	m, _, _ := joinShell(Options{}, 100, 30)
	joinLineRun(m, "/join lab")
	feed(m, outboxOf(joinEntry(401, "lab", client.Queued)),
		outboxOf(failedWith(joinEntry(401, "lab", client.Failed), expired, true)))
	want := "/join #Lab failed: may not have been sent: no answer before the connection dropped; it is in the input history"
	if noteText(m) != want {
		t.Errorf("join: bar %q, want %q", noteText(m), want)
	}
	m, _, _ = leaveShell(Options{}, 100, 30)
	enterLine(m, "/leave")
	feed(m, outboxOf(leaveEntry(301, "general", client.Queued)),
		outboxOf(failedWith(leaveEntry(301, "general", client.Failed), expired, true)))
	want = "/leave #general failed: may not have been sent: no answer before the connection dropped; it is in the input history"
	if noteText(m) != want {
		t.Errorf("leave: bar %q, want %q", noteText(m), want)
	}
}

// A lost reply for a line the history did not save: the words, and no
// `it is in the input history`.
func TestLostReplyUnsaved(t *testing.T) {
	m, _, _ := createQueued(t, "/create vault", false)
	n := m.servers[0].cmds[501]
	n.unsaved = true
	m.servers[0].cmds[501] = n
	feed(m, outboxOf(failedWith(createEntry(501, "vault", false, client.Failed), client.Failure{Cause: client.Expired}, true)))
	want := "/create #vault failed: it may have been created already: no answer before the connection dropped"
	if noteText(m) != want {
		t.Errorf("bar %q, want %q", noteText(m), want)
	}
}
