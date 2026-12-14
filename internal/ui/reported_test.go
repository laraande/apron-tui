package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// panicky panics in whichever call names it.
type panicky struct{ in string }

func (p panicky) Init() tea.Cmd {
	if p.in == "init" {
		panic("init")
	}
	return nil
}

func (p panicky) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if p.in == "update" {
		panic("update")
	}
	return p, tea.Batch(func() tea.Msg { panic("cmd") }, func() tea.Msg { return "ok" })
}

func (p panicky) View() tea.View {
	if p.in == "view" {
		panic("view")
	}
	return tea.NewView("")
}

// recovered runs f and returns what it panicked with.
func recovered(f func()) (got any) {
	defer func() { got = recover() }()
	f()
	return nil
}

// TestReportedPanicsAgain: the wrapper passes every panic on unchanged, so
// Bubble Tea's recovery (and the terminal's restore) is as without it. The
// report itself is internal/telemetry's (telemetry_test.go).
func TestReportedPanicsAgain(t *testing.T) {
	for _, tc := range []struct {
		in string
		f  func(reported)
	}{
		{"init", func(r reported) { r.Init() }},
		{"update", func(r reported) { r.Update(nil) }},
		{"view", func(r reported) { r.View() }},
	} {
		r := reported{panicky{tc.in}}
		if got := recovered(func() { tc.f(r) }); got != tc.in {
			t.Errorf("%s: recovered %v", tc.in, got)
		}
	}
	m, cmd := reported{panicky{}}.Update(nil)
	if _, ok := m.(reported); !ok {
		t.Fatalf("Update returned %T, not the wrapper", m)
	}
	b, ok := cmd().(tea.BatchMsg)
	if !ok || len(b) != 2 {
		t.Fatalf("the batch came back as %T", cmd())
	}
	if got := recovered(func() { b[0]() }); got != "cmd" {
		t.Errorf("a batch's command: recovered %v", got)
	}
	if got := b[1](); got != "ok" {
		t.Errorf("a batch's command returned %v", got)
	}
	if reportedCmd(nil) != nil {
		t.Error("a nil command came back as a command")
	}
}
