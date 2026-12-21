package sanitize

import "testing"

// Load removes and adds nothing (the EDIT mode's load, brief
// fix-edit-load-keeps-tabs F1).
func TestLoad(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"tabs", "if x {\n\treturn\n}", "if x {\n\treturn\n}"},
		{"escape no mark", "a\x1b[31mb", "ab"},
		{"c1 escape", "a\u009b31mb", "ab"},
		{"bidi", "a\u202eb", "ab"},
		{"line ends", "a\r\nb\rc\u2028d\u2029e", "a\nb\nc\nd\ne"},
		{"control", "a\x01b\x7fc", "abc"},
		{"no base mark", "\u0301x", "\u0301x"},
		{"mark after escape", "a\x1b[0m\u0301", "a\u0301"},
		{"trailing space kept", "a  \n b ", "a  \n b "},
	} {
		if got := Load(c.in); got != c.want {
			t.Errorf("%s: Load(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}
