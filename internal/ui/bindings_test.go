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
// (docs/BACKLOG.md "Record the terminals again for i").
var assumedKeys = map[string]string{
	"i": "a plain ASCII letter, like j and k, which every recording delivers (the user's call, 2026-12-03)",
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
	for a := actSend; a <= actQuit; a++ {
		if !seen[a] {
			t.Errorf("action %d has no row", a)
		}
	}
}

// No key has two actions in one scope; a key in a narrower scope (input,
// selection) may shadow one that holds anywhere.
func TestBindingConflicts(t *testing.T) {
	type at struct {
		key string
		s   scope
	}
	owner := map[at]string{}
	for _, r := range bindings {
		for _, b := range r.keys {
			k := at{b.key, b.scope}
			if o, dup := owner[k]; dup && o != r.name {
				t.Errorf("%q in scope %d: %s and %s", b.key, b.scope, o, r.name)
			}
			owner[k] = r.name
		}
	}
}

func TestLookup(t *testing.T) {
	for _, tc := range []struct {
		key              string
		selecting, empty bool
		want             action
	}{
		{"esc", false, true, actSelect},
		{"esc", false, false, actSelect}, // the draft stays (§8.2)
		{"esc", true, true, actBack},
		{"up", false, true, actSelect},
		{"up", false, false, 0}, // input history: M2.3
		{"i", true, true, actBack},
		{"i", false, true, 0}, // types an i
		{"j", true, true, actScrollDown},
		{"j", false, true, 0},
		{"ctrl+u", false, true, actMembers},
		{"ctrl+u", false, false, 0}, // deletes the line: M2.3
		{"ctrl+c", true, false, actQuit},
		{"ctrl+k", false, false, actSwitcher},
		{"1", true, true, actRoomByNumber},
		{"1", false, true, 0},
		{"alt+1", false, false, actRoomByNumber},
		{"space", true, true, actPageDown},
		{"space", false, true, 0},
		{"backspace", false, false, actDeleteBack},
		{"ctrl+h", false, false, actDeleteBack},
		{"enter", false, false, actSend},
		{"enter", true, false, 0},
	} {
		if got := lookup(tc.key, tc.selecting, tc.empty); got != tc.want {
			t.Errorf("lookup(%q, selecting %v, empty %v) = %d, want %d", tc.key, tc.selecting, tc.empty, got, tc.want)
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
	want := []string{"Send", "Newline", "Room switcher", "Next room", "Previous room", "Room by number", "Member list",
		"Selection mode", "Back to the input", "Scroll the pane", "Help", "Reconnect now", "Mouse capture on/off",
		"Mark read past unloaded messages", "Input history", "Complete", "Delete backward", "Redraw", "Quit"}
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
