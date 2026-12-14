package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/laraande/apron-tui/internal/telemetry"
)

// reported runs a model with each of its calls, and each command it
// returns, under telemetry.Recover: a panic there is reported (when the
// user turned crash reports on) and panics again, so Bubble Tea still
// restores the terminal and Run returns tea.ErrProgramPanic, as without
// it. Bubble Tea's own recovery prints the stack but has no hook to send
// it anywhere, which is why the report is made here.
type reported struct{ tea.Model }

func (r reported) Init() tea.Cmd {
	defer telemetry.Recover("ui.init")
	return reportedCmd(r.Model.Init())
}

func (r reported) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer telemetry.Recover("ui.update")
	m, cmd := r.Model.Update(msg)
	return reported{m}, reportedCmd(cmd)
}

func (r reported) View() tea.View {
	defer telemetry.Recover("ui.view")
	return r.Model.View()
}

// reportedCmd runs cmd under telemetry.Recover, and the commands of a
// batch it returns too. A sequence's commands are Bubble Tea's own type
// and run without it.
func reportedCmd(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		defer telemetry.Recover("ui.cmd")
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			out := make(tea.BatchMsg, len(b))
			for i, c := range b {
				out[i] = reportedCmd(c)
			}
			return out
		}
		return msg
	}
}
