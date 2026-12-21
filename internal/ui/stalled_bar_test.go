package ui

import (
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// C4 (F2): the status bar with the stalled line at 100 columns and at 44,
// where it is cut with the ellipsis.
func TestStalledBarGolden(t *testing.T) {
	for _, w := range []int{100, 44} {
		t.Run(strconv.Itoa(w), func(t *testing.T) {
			m, _ := outShell(Options{}, w, 30)
			e := nickEntry(201, "Ada", client.Sending)
			feed(m, outboxOf(written(e, m.clock())), outboxOf(stalledAt(e, m.clock())))
			golden.RequireEqual(t, []byte(statusBar(m)+"\n"))
		})
	}
}

// C12 (F2, F3): hostile text in a stalled command and in a name write
// reaches the bar and the log only through sanitize.
func TestStalledHostile(t *testing.T) {
	hostile := "\x1b]0;pwn\x07\u202eevil\u009b31m"
	m, _ := outShell(Options{}, 100, 30)
	c := client.Command{Text: "/x " + hostile}
	e := client.OutboxEntry{Key: 401, Method: proto.MethodCommand, Command: c, State: client.Sending}
	m.noteCommand(0, 401, c, true)
	feed(m, outboxOf(stalledAt(e, m.clock())))
	cmdBar := noteText(m) // the command's bar, before the name write's replaces it
	n := nickEntry(402, "Ada"+hostile, client.Sending)
	feed(m, outboxOf(stalledAt(n, m.clock())))
	texts := append(cmdEntries(m), cmdBar, noteText(m))
	for _, s := range texts {
		for _, r := range s {
			if r < 0x20 || r >= 0x7f && r < 0xa0 || r >= 0x202a && r <= 0x202e {
				t.Errorf("control %U in %q", r, s)
			}
		}
	}
	for _, s := range texts {
		if !strings.Contains(s, "dropped, no reply in 30 s") {
			t.Errorf("not dropped: %q", s)
		}
	}
}
