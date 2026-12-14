package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/laraande/apron-tui/internal/client"
	"github.com/laraande/apron-tui/internal/proto"
)

// B5: Ctrl+Y works on the welcome screen and under a menu too (B5 names
// only VIEW, SERVER and a question as places where it does nothing), so
// the terminal's text selection can be had there; the welcome screen's
// address and the menu stay as they were. Found by the M2.4g code review
// (C4).
func TestMouseToggleWelcomeAndMenu(t *testing.T) {
	m := shellWith(Options{}, 72, 24, nil)
	keys(m, typed("chat.example")...)
	keys(m, "ctrl+y")
	if !m.welcome || !m.mouseOff || string(m.addr) != "chat.example" || m.View().MouseMode != tea.MouseModeNone {
		t.Errorf("welcome: off %v, address %q", m.mouseOff, string(m.addr))
	}
	keys(m, "ctrl+y")
	if m.mouseOff || m.View().MouseMode != tea.MouseModeCellMotion {
		t.Errorf("welcome: still off")
	}

	m = mouseShell(Options{}, 100, 24)
	feed(m, serverMsg{0, client.ServerChanged{Server: proto.Server{Title: "Example Chat", Capabilities: []string{"rooms", "history", "status"}}}})
	keys(m, "esc", "h", "m")
	mn := m.menu
	if mn == nil {
		t.Fatal("no menu")
	}
	keys(m, "ctrl+y")
	if !m.mouseOff || m.menu != mn || m.View().MouseMode != tea.MouseModeNone {
		t.Errorf("menu: off %v, menu %v", m.mouseOff, m.menu != nil)
	}
}

// B4: on the welcome screen too, Ctrl+Y says what it did in the status
// bar, and the notice goes at the next key, so it does not come back after
// a sign-in. Found by the M2.4g code review (C2).
func TestMouseToggleWelcomeSays(t *testing.T) {
	m := shellWith(Options{}, 72, 24, nil)
	keys(m, "ctrl+y")
	if s := plainScreen(m); !strings.Contains(s, "mouse off · Ctrl+Y turns it back on") {
		t.Fatalf("no notice:\n%s", s)
	}
	keys(m, "ctrl+y")
	if s := plainScreen(m); !strings.Contains(s, "mouse on") {
		t.Fatalf("no notice:\n%s", s)
	}
	keys(m, typed("c")...)
	if s := plainScreen(m); m.notice != nil || strings.Contains(s, "mouse on") || !strings.Contains(s, "no servers") {
		t.Errorf("notice stays:\n%s", s)
	}
}

// The screen states this slice adds, as goldens: the welcome screen with
// Ctrl+Y's notice in its status bar (B4), and the view a tap on the
// reactions opens, at who reacted (B3).
func TestMouseScreenGolden(t *testing.T) {
	t.Run("welcome-notice", func(t *testing.T) {
		m := shellWith(Options{}, 72, 24, nil)
		keys(m, "ctrl+y")
		checkGrid(t, m, 72, 24)
		golden.RequireEqual(t, screen(m))
	})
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
