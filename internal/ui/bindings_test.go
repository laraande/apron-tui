package ui

import (
	"slices"
	"strings"
	"testing"
)

// requiredKeys is every key the recording script requires of every
// terminal (docs/TERMINALS.md): the keys of its required stepKey steps and
// each character of its required stepText steps.
func requiredKeys() map[string]bool {
	req := map[string]bool{}
	for _, s := range keySteps {
		if !s.required {
			continue
		}
		switch s.kind {
		case stepKey:
			for _, k := range s.want {
				req[k] = true
			}
		case stepText:
			for _, r := range s.want[0] {
				req[string(r)] = true
			}
		}
	}
	return req
}

// assumedKeys always arrive by assumption, not yet by a recording: each
// is a step of the script that is not required yet, with why. Remove an
// entry once the terminals are recorded again with its step required
// (docs/BACKLOG.md "Record the terminals again for i, h, l, ,, p, s, S and M").
var assumedKeys = map[string]string{
	"i":      "a plain ASCII letter, like j and k, which every recording delivers (the user's call, 2026-12-03)",
	"h":      "a plain ASCII letter, like j and k (the sidebar cursor, M2.2d4)",
	"l":      "a plain ASCII letter, like j and k (the sidebar cursor, M2.2d4)",
	",":      "plain ASCII punctuation, like ? and /, which every recording delivers (the Preferences, M2.2h1)",
	"p":      "a plain ASCII letter, like j and k (the pause in the Preferences, M2.2h3)",
	"s":      "a plain ASCII letter, like j and k (your status on a server's heading, M2.2h5)",
	"S":      "a plain ASCII letter, like R, which every recording delivers (the server panel, M2.4e1)",
	"M":      "a plain ASCII letter, like R, which every recording delivers (the move's picker, M3.5a4)",
	"L":      "a plain ASCII letter, like R, which every recording delivers (copying a link, M3.10b)",
	"ctrl+o": "a Ctrl+letter, like Ctrl+K, which every recording delivers (the room switcher, M4.1a1)",
	"n":      "a plain ASCII letter, like j and k (the next unread room, M4.1a1)",
	"c":      "a plain ASCII letter, like y, which every recording delivers (copying, M4.1a1)",
}

// TestBindingTable is the test of decision 9 (UX-3, docs/DESIGN.md §8.3):
// every action has a binding that every terminal delivers, and every such
// key is a required step of the recording script, so the two lists cannot
// drift.
func TestBindingTable(t *testing.T) {
	req := requiredKeys()
	seen := map[action]bool{}
	for _, r := range bindings {
		if seen[r.act] {
			t.Errorf("action %d (%s) has two rows", r.act, r.name)
		}
		seen[r.act] = true
		hasAlways := len(r.commands) > 0
		for _, b := range r.keys {
			if b.extra {
				continue
			}
			hasAlways = true
			if _, ok := assumedKeys[b.key]; ok {
				continue
			}
			if !req[b.key] {
				t.Errorf("%s: %q always arrives, but the recording script does not require it (internal/ui/terminals.go keySteps)", r.name, b.key)
			}
		}
		if !hasAlways {
			t.Errorf("%s has only extras: it needs a key that always arrives or a slash command", r.name)
		}
		for _, c := range r.commands {
			if !strings.HasPrefix(c, "/") {
				t.Errorf("%s: command %q does not start with /", r.name, c)
			}
		}
	}
	for k := range assumedKeys {
		if req[k] {
			t.Errorf("%q is required by the recording script now: remove it from assumedKeys", k)
		}
		if !inScript(k) {
			t.Errorf("%q is assumed, but no step of the recording script asks for it", k)
		}
	}
	for a := actSend; a <= actSetReturn; a++ {
		if !seen[a] {
			t.Errorf("action %d has no row", a)
		}
	}
}

// No key has two actions in one scope; a key in a narrower scope (input,
// selection) may shadow one that holds anywhere. Keyed by action, as rows
// share a name ("Sidebar cursor", the code review).
func TestBindingConflicts(t *testing.T) {
	type at struct {
		key string
		s   scope
	}
	owner := map[at]action{}
	for _, r := range bindings {
		for _, b := range r.keys {
			k := at{b.key, b.scope}
			if o, dup := owner[k]; dup && o != r.act {
				t.Errorf("%q in scope %d: %s and %s", b.key, b.scope, rowOf(o).name, r.name)
			}
			owner[k] = r.act
		}
	}
}

func TestLookup(t *testing.T) {
	const in, sel, rooms = modeInput, modeSelection, modeRooms
	for _, tc := range []struct {
		key   string
		md    mode
		empty bool
		want  action
	}{
		{"esc", in, true, actSelect},
		{"esc", in, false, actSelect}, // the draft stays (§8.2)
		{"esc", sel, true, actBack},
		{"up", in, true, actSelect},
		{"up", in, false, actLineUp}, // the line above (M2.3a)
		{"i", sel, true, actBack},
		{"i", in, true, 0}, // types an i
		{"j", sel, true, actScrollDown},
		{"j", in, true, 0},
		{"ctrl+u", in, true, actMembers},
		{"ctrl+u", in, false, actDeleteLine}, // deletes the line (M2.3a)
		{"ctrl+c", sel, false, actQuit},
		{"ctrl+k", in, false, actSwitcher},
		{"1", sel, true, actRoomByNumber},
		{"1", in, true, 0},
		{"alt+1", in, false, actRoomByNumber},
		{"space", sel, true, actPageDown},
		{"space", in, true, 0},
		{"backspace", in, false, actDeleteBack},
		{"ctrl+h", in, false, actDeleteBack},
		{"enter", in, false, actSend},
		{"enter", sel, false, actLoad}, // a gap or older row (M2.4a2)
		// The sidebar cursor (M2.2d4): Left and h enter it from selection
		// mode only; in it, its own keys win.
		{"left", sel, true, actRooms},
		{"h", sel, true, actRooms},
		{"left", in, true, actLeft}, // moves in the input (M2.3a)
		{"h", in, true, 0},          // types an h
		{"j", rooms, true, actCursorDown},
		{"down", rooms, true, actCursorDown},
		{"k", rooms, true, actCursorUp},
		{"up", rooms, true, actCursorUp},
		{"g", rooms, true, actCursorFirst},
		{"G", rooms, true, actCursorLast},
		{"enter", rooms, true, actCursorGo},
		{"right", rooms, true, actCursorBack},
		{"l", rooms, true, actCursorBack},
		{"esc", rooms, true, actBack},
		{"i", rooms, true, actBack},
		{"3", rooms, true, actRoomByNumber},
		{"?", rooms, true, actHelp},
		{"space", rooms, true, 0},
		{"left", rooms, true, 0},
		{"ctrl+n", rooms, true, actNextRoom},
		{"shift+up", rooms, true, actScrollUp}, // an extra that holds anywhere: the shell scrolls the pane in ROOMS too
		{"R", sel, true, actRetry},
		{"R", rooms, true, 0},
		{"R", in, true, 0},
	} {
		if got := lookup(tc.key, tc.md, tc.empty); got != tc.want {
			t.Errorf("lookup(%q, %s, empty %v) = %d, want %d", tc.key, tc.md.badge(), tc.empty, got, tc.want)
		}
	}
}

// The design table's rows, in order, so the table cannot lose one.
func TestBindingRowsAsDesigned(t *testing.T) {
	var names []string
	for _, r := range bindings {
		if len(names) == 0 || names[len(names)-1] != r.name {
			names = append(names, r.name)
		}
	}
	want := []string{"Send", "Newline", "Room switcher", "Next room", "Previous room", "Next unread room", "Room by number", "Member list",
		"Selection mode", "Back to the input", "Commands, keeping your draft", "Scroll the pane", "Sidebar cursor", "Retry", "Delete", "Discard", "Edit and resend", "Move", "Thread from a message", "React", "Help", "Preferences", "Edit config.toml", "Reload config.toml", "Pause notifications", "Mute a room", "Your status", "Server panel", "Reply", "Cancel the reply", "Copy", "Copy a link", "View", "Links", "Image previews", "Your name", "Join a room", "Make a room", "Make a private room", "Start a thread", "Leave the room", "Rename the room", "Set the topic", "Add someone", "Remove someone", "Reconnect now", "Read again", "Mouse capture on/off",
		"Load the gap or earlier messages; fold or unfold a long message", "Mark read past unloaded messages", "Input history", "Complete", "Delete backward", "Edit the input", "Return key", "Add a server", "Redraw", "Quit"}
	if !slices.Equal(names, want) {
		t.Errorf("rows:\n got %q\nwant %q", names, want)
	}
}

// inScript reports whether any step of the recording script, required or
// not, asks for key.
func inScript(key string) bool {
	for _, s := range keySteps {
		switch s.kind {
		case stepKey:
			if slices.Contains(s.want, key) {
				return true
			}
		case stepText:
			if strings.Contains(s.want[0], key) && len([]rune(key)) == 1 {
				return true
			}
		}
	}
	return false
}
