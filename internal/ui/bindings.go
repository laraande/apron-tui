package ui

// The binding table of docs/DESIGN.md §8.3 (decision 9, UX-3): every action
// has at least one binding that every terminal delivers ("always"), from
// the legacy-safe set: Ctrl+letter, Enter, Tab, Esc, the arrow keys, plain
// keys in selection mode, and slash commands. Bindings that need Alt,
// Shift+Enter, function keys, or PgUp/PgDn are extras. TestBindingTable
// walks it; the shell looks keys up in it.

// action is something a key or a command does.
type action uint8

const (
	actSend action = iota + 1
	actNewline
	actSwitcher
	actNextRoom
	actPrevRoom
	actRoomByNumber
	actMembers
	actSelect // enter selection mode
	actBack   // leave selection mode for the input (docs/DESIGN.md §8.2)
	actScrollUp
	actScrollDown
	actTop
	actBottom
	actPageDown
	actPageUp
	actHelp
	actReconnect
	actMouse
	actMarkRead
	actHistory
	actComplete
	actDeleteBack
	actRedraw
	actQuit
)

// scope is where a key has its binding.
type scope uint8

const (
	anywhere    scope = iota
	inInput           // the input has the keys
	emptyInput        // the input has the keys and holds no text
	inSelection       // selection mode
)

// binding is one key of an action.
type binding struct {
	key   string // as tea.Key.String() names it: "ctrl+k", "esc", "j", "G"
	scope scope
	extra bool // only where the terminal reports it (§8.3, right column)
}

// row is one action of the table.
type row struct {
	act      action
	name     string // the design table's row; the help shows it
	keys     []binding
	commands []string // slash commands; each always arrives
	wheel    bool     // the mouse wheel does it too (optional, D2)
	// works marks an action the shell handles now. Only such an action's
	// keys do anything, and only such an action is listed in the help
	// (CLAUDE.md; TestHelpListsWorkingBindings): the slice that wires an
	// action up sets it.
	works bool
	help  string // the help's name for it, when not name
}

// commandsWork reports whether slash commands can be typed yet; they come
// with the input in M2.3, and until then the help lists none.
const commandsWork = false

// rowOf is the table's row of a; nil for none.
func rowOf(a action) *row {
	for i := range bindings {
		if bindings[i].act == a {
			return &bindings[i]
		}
	}
	return nil
}

func always(key string, s scope) binding { return binding{key: key, scope: s} }
func extra(key string, s scope) binding  { return binding{key: key, scope: s, extra: true} }

// digits are the room numbers: 1–9 in selection mode, Alt+1–Alt+9 extra.
func digits() []binding {
	var b []binding
	for d := '1'; d <= '9'; d++ {
		b = append(b, always(string(d), inSelection))
	}
	for d := '1'; d <= '9'; d++ {
		b = append(b, extra("alt+"+string(d), anywhere))
	}
	return b
}

// bindings is the table. The order is the design's.
var bindings = []row{
	{act: actSend, name: "Send", keys: []binding{always("enter", inInput)}},
	{act: actNewline, name: "Newline", keys: []binding{always("ctrl+j", inInput), extra("alt+enter", inInput), extra("shift+enter", inInput)}},
	{act: actSwitcher, name: "Room switcher", keys: []binding{always("ctrl+k", anywhere)}, works: true},
	{act: actNextRoom, name: "Next room", keys: []binding{always("ctrl+n", anywhere)}, works: true},
	{act: actPrevRoom, name: "Previous room", keys: []binding{always("ctrl+p", anywhere)}, works: true},
	{act: actRoomByNumber, name: "Room by number", keys: digits(), works: true},
	// Ctrl+U deletes the line when the input holds text (M2.3).
	{act: actMembers, name: "Member list", keys: []binding{always("ctrl+u", emptyInput)}, commands: []string{"/members"}},
	{act: actSelect, name: "Selection mode", keys: []binding{always("esc", inInput), always("up", emptyInput)}, works: true},
	{act: actBack, name: "Back to the input", keys: []binding{always("esc", inSelection), always("i", inSelection)}, works: true},
	// The pane's keys (slice M2.2d); the wheel comes with the mouse (M2.4).
	{act: actScrollUp, name: "Scroll the pane", keys: []binding{always("k", inSelection), always("up", inSelection), extra("shift+up", anywhere)}, wheel: true, works: true, help: "Older message"},
	{act: actScrollDown, name: "Scroll the pane", keys: []binding{always("j", inSelection), always("down", inSelection), extra("shift+down", anywhere)}, wheel: true, works: true, help: "Newer message"},
	{act: actTop, name: "Scroll the pane", keys: []binding{always("g", inSelection)}, works: true, help: "Oldest message"},
	{act: actBottom, name: "Scroll the pane", keys: []binding{always("G", inSelection)}, works: true, help: "Newest message"},
	{act: actPageDown, name: "Scroll the pane", keys: []binding{always("space", inSelection), extra("pgdown", anywhere)}, works: true, help: "Page down"},
	{act: actPageUp, name: "Scroll the pane", keys: []binding{always("b", inSelection), extra("pgup", anywhere)}, works: true, help: "Page up"},
	{act: actHelp, name: "Help", keys: []binding{always("?", inSelection), extra("f1", anywhere)}, commands: []string{"/keys"}, works: true, help: "This help"},
	{act: actReconnect, name: "Reconnect now", keys: []binding{always("ctrl+t", anywhere)}, commands: []string{"/reconnect"}, works: true},
	{act: actMouse, name: "Mouse capture on/off", keys: []binding{always("ctrl+y", anywhere)}, commands: []string{"/mouse"}},
	// m acts on a gap row only (M2.4).
	{act: actMarkRead, name: "Mark read past unloaded messages", keys: []binding{always("m", inSelection)}, commands: []string{"/read", "/read all"}},
	{act: actHistory, name: "Input history", keys: []binding{always("ctrl+r", inInput), extra("alt+up", inInput), extra("alt+down", inInput)}},
	{act: actComplete, name: "Complete", keys: []binding{always("tab", inInput)}},
	{act: actDeleteBack, name: "Delete backward", keys: []binding{always("backspace", inInput), always("ctrl+h", inInput)}, works: true},
	{act: actRedraw, name: "Redraw", keys: []binding{always("ctrl+l", anywhere)}, works: true, help: "Redraw the screen"},
	{act: actQuit, name: "Quit", keys: []binding{always("ctrl+c", anywhere)}, commands: []string{"/quit"}, works: true},
}

// lookupAnywhere is the action of key where it works anywhere; 0 for none.
func lookupAnywhere(key string) action {
	for _, r := range bindings {
		for _, b := range r.keys {
			if b.key == key && b.scope == anywhere {
				return r.act
			}
		}
	}
	return 0
}

// lookup returns the action of key in the given state, or 0. A binding of a
// narrower scope wins over one that holds anywhere.
func lookup(key string, selecting, empty bool) action {
	var found action
	for _, r := range bindings {
		for _, b := range r.keys {
			if b.key != key {
				continue
			}
			switch b.scope {
			case inInput:
				if selecting {
					continue
				}
			case emptyInput:
				if selecting || !empty {
					continue
				}
			case inSelection:
				if !selecting {
					continue
				}
			case anywhere:
				if found == 0 {
					found = r.act
				}
				continue
			}
			return r.act
		}
	}
	return found
}
