package ui

import (
	"fmt"
	"slices"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// C6 (M4.1e1, B3, docs/briefs/M4.1e1.md): choosing a menu's item, by its
// number or by Enter, runs that item's step and closes the menu.
func TestMenuItemRunsItsStep(t *testing.T) {
	for n := range 3 {
		for _, way := range [][]string{{strconv.Itoa(n + 1)}, append(slices.Repeat([]string{"j"}, n), "enter")} {
			m, _ := outShell(Options{}, 100, 30)
			var ran []int
			var items []menuItem
			for i := range 3 {
				items = append(items, menuItem{label: "item", run: func() tea.Cmd {
					ran = append(ran, i)
					if m.menu != nil {
						t.Error("the menu is open while its step runs")
					}
					return nil
				}})
			}
			m.menu = &muteMenu{title: line{glyph("Menu", stBold)}, items: items}
			keys(m, way...)
			if !slices.Equal(ran, []int{n}) || m.menu != nil {
				t.Errorf("%v: ran %v, menu open %v", way, ran, m.menu != nil)
			}
		}
	}
}

// C6 (B3): the mute, pause and status menus send by Enter what they send by
// number.
func TestMenusByEnterAndNumber(t *testing.T) {
	menus := map[string]func() (*Shell, func() string){
		"mute": func() (*Shell, func() string) {
			m, got := muteShell(Options{}, 100, 30, false)
			keys(m, "esc", "left", "m")
			return m, func() string { return fmt.Sprint(*got) }
		},
		"pause": func() (*Shell, func() string) {
			m, got := muteShell(Options{}, 100, 30, false)
			keys(m, "f2", "p")
			return m, func() string { return fmt.Sprint(*got) }
		},
		"status": func() (*Shell, func() string) {
			m, got := youShell(Options{}, 100, 30, false)
			keys(m, "esc", "left", "g", "s")
			return m, func() string { return fmt.Sprint(*got) }
		},
	}
	for name, open := range menus {
		m, _ := open()
		if m.menu == nil {
			t.Fatalf("%s: no menu", name)
		}
		for n := range len(m.menu.items) {
			byNumber, sentByNumber := open()
			byNumber.menu.sel = 0
			keys(byNumber, strconv.Itoa(n+1))
			byEnter, sentByEnter := open()
			byEnter.menu.sel = n
			keys(byEnter, "enter")
			if sentByNumber() != sentByEnter() || byNumber.menu != nil || byEnter.menu != nil || noteText(byNumber) != noteText(byEnter) {
				t.Errorf("%s item %d: number %q %q, Enter %q %q", name, n+1,
					sentByNumber(), noteText(byNumber), sentByEnter(), noteText(byEnter))
			}
			if sentByNumber() == "[]" && name != "status" {
				t.Errorf("%s item %d: nothing sent", name, n+1)
			}
		}
	}
}
