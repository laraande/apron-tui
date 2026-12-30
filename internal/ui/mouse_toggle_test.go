package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// M4.1d1, B17, B19: Ctrl+Y does nothing on the welcome screen, which asks
// for no mouse and keeps its address, nor under a menu.
func TestMouseToggleWelcomeAndMenu(t *testing.T) {
	m := shellWith(Options{}, 72, 24, nil)
	keys(m, typed("chat.example")...)
	keys(m, "ctrl+y")
	if !m.welcome || m.mouseOff || string(m.addr) != "chat.example" || m.View().MouseMode != tea.MouseModeNone || m.notice != nil {
		t.Errorf("welcome: off %v, address %q", m.mouseOff, string(m.addr))
	}

	m = mouseShell(Options{}, 100, 24)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}}}})
	keys(m, "esc", "h", "m")
	mn := m.menu
	if mn == nil {
		t.Fatal("no menu")
	}
	keys(m, "ctrl+y")
	if m.mouseOff || m.menu != mn || m.View().MouseMode != tea.MouseModeCellMotion {
		t.Errorf("menu: off %v, menu %v", m.mouseOff, m.menu != nil)
	}
}

// The screen state this slice adds, as a golden: the view a tap on the
// reactions opens, at who reacted (B3).
func TestMouseScreenGolden(t *testing.T) {
	t.Run("view-who", func(t *testing.T) {
		m := paneShell(Options{}, 72, 10, reactedRecs(30, 60)...)
		tapText(t, m, "👍")
		if m.top() != modeView {
			t.Fatalf("top %v", m.top())
		}
		checkGrid(t, m, 72, 10)
		golden.RequireEqual(t, screen(m))
	})
}
