package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// C19 (slice M3.10l, B9): terminal_links loads unset, true and false, and
// refuses another type.
func TestLoadTerminalLinks(t *testing.T) {
	for _, tc := range []struct {
		file, want, err string
	}{
		{"", "unset", ""},
		{"terminal_links = true\n", "true", ""},
		{"terminal_links = false\n", "false", ""},
		{"terminal_links = \"no\"\n", "", "terminal_links must be true or false"},
	} {
		dir := cfgDir(t)
		write(t, filepath.Join(dir, ConfigFile), tc.file, 0o600)
		c, err := LoadSettings(dir)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: error %v", tc.file, err)
			}
			continue
		}
		got := "unset"
		if c.TerminalLinks != nil {
			got = map[bool]string{true: "true", false: "false"}[*c.TerminalLinks]
		}
		if err != nil || got != tc.want || len(c.Unknown) != 0 {
			t.Errorf("%q: %s, %v, unknown %v", tc.file, got, err, c.Unknown)
		}
	}
}
