package ui

import (
	"testing"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// A reaction's pick and a move's Enter go only as who pressed the key: a
// view that only catches up with the user_id the server had given by then
// is no change, and any other change of either refuses. The question before
// a join has the same cases in TestAskJoinChanges.
func TestSameWriter(t *testing.T) {
	renamed := func(was, now string) func(m *Shell) {
		return func(m *Shell) {
			feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: now}, Previous: was, SameAccount: true}})
		}
	}
	other := func(m *Shell) {
		feed(m, serverMsg{0, client.IdentityChanged{You: proto.User{UserID: "eve"}, Previous: m.servers[0].youID}})
	}
	view := func(you string) func(m *Shell) { return func(m *Shell) { m.panes[m.cur].view.You = you } }
	server := func(you string) func(m *Shell) { return func(m *Shell) { m.servers[0].youID = you } }
	do := func(fs ...func(m *Shell)) func(m *Shell) {
		return func(m *Shell) {
			for _, f := range fs {
				f(m)
			}
		}
	}
	nothing := do()
	behind := renamed("lars", "lars2")
	for name, tc := range map[string]struct {
		first, then func(m *Shell) // before the key that opens the picker, and while it is open
		sent        bool
	}{
		"nothing":             {nothing, nothing, true},
		"view behind":         {behind, nothing, true},
		"view catches up":     {behind, view("lars2"), true},
		"view to a third":     {behind, view("eve"), false},
		"behind, new again":   {behind, renamed("lars2", "lars3"), false},
		"both new again":      {behind, do(renamed("lars2", "lars3"), view("lars3")), false},
		"behind, and back":    {behind, renamed("lars2", "lars"), false},
		"renamed meanwhile":   {nothing, do(behind, view("lars2")), false},
		"the view's":          {nothing, view("eve"), false},
		"the server's":        {nothing, other, false},
		"both another":        {nothing, do(other, view("eve")), false},
		"unknown, the view's": {server(""), view("eve"), false},
		"unknown, then set":   {server(""), server("lars"), true},
		"unknown, then other": {server(""), server("eve"), false},
		"both gone":           {nothing, do(server(""), view("")), false},
	} {
		check := func(t *testing.T, m *Shell, calls func() int, open, pick func()) {
			t.Helper()
			m.servers[0].youID = "lars"
			view("lars")(m)
			tc.first(m)
			open()
			tc.then(m)
			pick()
			want, n := otherAccount, 0
			if tc.sent {
				want, n = "", 1
			}
			if noteText(m) != want || calls() != n {
				t.Errorf("bar %q, sent %d; want %q, %d", noteText(m), calls(), want, n)
			}
		}
		t.Run("react/"+name, func(t *testing.T) {
			m, _, l := reactShell(Options{}, 100, 24, nil)
			check(t, m, func() int { return len(l.calls) }, func() { keys(m, "up", "+") }, func() { keys(m, "2") })
		})
		t.Run("move/"+name, func(t *testing.T) {
			m, _, l := mvShell(Options{}, 100, 30)
			check(t, m, func() int { return len(l.calls) }, func() { moveOnAda(m) }, func() { pickOps(m) })
		})
	}
}

// A delete's y is stricter: a view that only catches up refuses too, as `d`
// pressed again would, the message being by the old user_id.
func TestDeleteSameWriter(t *testing.T) {
	server := func(you string) func(m *Shell) { return func(m *Shell) { m.servers[0].youID = you } }
	view := func(you string) func(m *Shell) { return func(m *Shell) { m.panes[m.cur].view.You = you } }
	nothing := func(*Shell) {}
	for name, tc := range map[string]struct {
		first, then func(m *Shell) // before `d`, and while it asks
		sent        bool
	}{
		"nothing":            {nothing, nothing, true},
		"view behind":        {server("new"), nothing, true},
		"view catches up":    {server("new"), view("new"), false},
		"the view's":         {nothing, view("eve"), false},
		"the server's":       {nothing, server("eve"), false},
		"behind, new again":  {server("new"), server("newer"), false},
		"unknown, then set":  {server(""), func(m *Shell) { m.servers[0].youID = m.youIn(m.cur) }, true},
		"unknown, then else": {server(""), server("eve"), false},
	} {
		t.Run(name, func(t *testing.T) {
			m, _, l := delShell(Options{}, 100, 30)
			m.servers[0].youID = m.youIn(m.cur)
			tc.first(m)
			deleteOnAda(m)
			if !m.asking() {
				t.Fatalf("not asked: %q", noteText(m))
			}
			tc.then(m)
			keys(m, "y")
			want, n := otherAccount, 0
			if tc.sent {
				want, n = "", 1
			}
			if noteText(m) != want || len(l.calls) != n {
				t.Errorf("bar %q, sent %d; want %q, %d", noteText(m), len(l.calls), want, n)
			}
		})
	}
}
